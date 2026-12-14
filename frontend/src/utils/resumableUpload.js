// 大文件分片续传上传（前端侧）。
//
// 关键点一：浏览器刷新后 <input type=file> 的 File 引用会丢失，普通 fetch 也会随页面卸载而中断。
// 这里把用户选中的 File 连同会话信息持久化到 IndexedDB（File/Blob 可被结构化克隆），
// 再把文件切成固定大小的分片逐块上传；服务端按 upload_id 暂存每片，任意节点可续传。
// 刷新/重开后，只要凭 IndexedDB 里的会话即可自动“继续没传完的部分”。
//
// 关键点二：网关（Nginx client_max_body_size）对单个请求体有大小限制，一次性 POST 100MB+ 会被
// 直接挡成 413。分片后每个请求只有 DEFAULT_CHUNK_SIZE 大小，彻底绕开该限制。
//
// 目前有两个使用方：Agent 安装包（store=sessions）与工具库三方依赖（store=dep_sessions），
// 各自的对象存储桶分开，互不干扰。

import {getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';

const DB_NAME = 'cmdb-agent-upload';
const DB_VERSION = 2;
const STORE_AGENT = 'sessions';
const STORE_DEP = 'dep_sessions';

export const DEFAULT_CHUNK_SIZE = 8 * 1024 * 1024; // 8MB

function openDB() {
    return new Promise((resolve, reject) => {
        const req = indexedDB.open(DB_NAME, DB_VERSION);
        req.onupgradeneeded = () => {
            const db = req.result;
            for (const store of [STORE_AGENT, STORE_DEP]) {
                if (!db.objectStoreNames.contains(store)) {
                    db.createObjectStore(store, {keyPath: 'upload_id'});
                }
            }
        };
        // 其他标签页仍持有旧版本连接时会阻塞升级，明确报错而不是让上传一直卡住
        req.onblocked = () => reject(new Error('浏览器索引数据库被其他页面占用，请关闭其他标签页后重试'));
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => reject(req.error);
    });
}

async function tx(store, mode, fn) {
    const db = await openDB();
    return new Promise((resolve, reject) => {
        const t = db.transaction(store, mode);
        const objStore = t.objectStore(store);
        let out;
        const req = fn(objStore);
        t.oncomplete = () => resolve(out !== undefined ? out : req && req.result);
        t.onerror = () => reject(t.error);
        t.onabort = () => reject(t.error);
    });
}

function getByKey(store, uploadId) {
    return new Promise((resolve, reject) => {
        openDB().then(db => {
            const t = db.transaction(store, 'readonly');
            const req = t.objectStore(store).get(uploadId);
            req.onsuccess = () => resolve(req.result || null);
            req.onerror = () => reject(req.error);
        }).catch(reject);
    });
}

function getAll(store) {
    return new Promise((resolve, reject) => {
        openDB().then(db => {
            const t = db.transaction(store, 'readonly');
            const req = t.objectStore(store).getAll();
            req.onsuccess = () => resolve(req.result || []);
            req.onerror = () => reject(req.error);
        }).catch(reject);
    });
}

// ---- Agent 安装包会话（保持既有导出签名不变）----
export function saveSession(session) {
    return tx(STORE_AGENT, 'readwrite', store => store.put(session));
}

export function getSession(uploadId) {
    return getByKey(STORE_AGENT, uploadId);
}

export function listSessions() {
    return getAll(STORE_AGENT);
}

export function removeSession(uploadId) {
    return tx(STORE_AGENT, 'readwrite', store => store.delete(uploadId));
}

// ---- 工具库三方依赖会话 ----
export function saveDepSession(session) {
    return tx(STORE_DEP, 'readwrite', store => store.put(session));
}

export function getDepSession(uploadId) {
    return getByKey(STORE_DEP, uploadId);
}

export function listDepSessions() {
    return getAll(STORE_DEP);
}

export function removeDepSession(uploadId) {
    return tx(STORE_DEP, 'readwrite', store => store.delete(uploadId));
}

function apiBase() {
    return (getCmdbApiBase() || '').replace(/\/$/, '');
}

function authHeaders(extra = {}) {
    const t = getStoredAuthToken();
    return {...(t ? {Authorization: `Bearer ${t}`} : {}), ...extra};
}

async function postJSON(url, body, signal) {
    const resp = await fetch(url, {
        method: 'POST',
        headers: authHeaders({'Content-Type': 'application/json'}),
        body: JSON.stringify(body),
        signal,
    });
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok || data.error) throw new Error(data.error || `请求失败 (HTTP ${resp.status})`);
    return data;
}

// putChunk 用 XHR 发送单个分片。fetch 没有 upload 侧的进度事件，8MB 一片在慢网络下会让
// 进度条「一格一格跳」；XHR 的 upload.onprogress 能提供分片内部的实时字节数。
// 返回 {status, data}，网络层失败/取消才 reject，HTTP 业务错误交给调用方判定。
function putChunk(url, buf, signal, onBytes) {
    return new Promise((resolve, reject) => {
        if (signal && signal.aborted) {
            reject(new DOMException('已取消', 'AbortError'));
            return;
        }
        const xhr = new XMLHttpRequest();
        xhr.open('POST', url, true);
        const headers = authHeaders({'Content-Type': 'application/octet-stream'});
        for (const [k, v] of Object.entries(headers)) xhr.setRequestHeader(k, v);

        const onAbort = () => xhr.abort();
        const clean = () => {
            if (signal) signal.removeEventListener('abort', onAbort);
        };
        if (signal) signal.addEventListener('abort', onAbort, {once: true});

        xhr.upload.onprogress = (e) => {
            if (e.lengthComputable && onBytes) onBytes(Math.min(buf.byteLength, e.loaded));
        };
        xhr.onload = () => {
            clean();
            let data = {};
            try { data = JSON.parse(xhr.responseText || '{}'); } catch (_) { /* 网关返回 HTML 等非 JSON 内容 */ }
            resolve({status: xhr.status, data});
        };
        xhr.onerror = () => { clean(); reject(new Error('网络中断或服务器无响应')); };
        xhr.ontimeout = () => { clean(); reject(new Error('上传超时')); };
        xhr.onabort = () => { clean(); reject(new DOMException('已取消', 'AbortError')); };
        xhr.send(buf);
    });
}

// runChunkedUpload 执行（或恢复）一次分片上传。
//   opts: {
//     file, chunkSize, initUrl, initBody, chunkUrl(uploadId, seq), completeUrl(uploadId),
//     sessionExtra, saveSession, removeSession, signal,
//     onProgress(doneBytes, totalBytes), onChunk(done, total)
//   }
// 返回服务端 complete 接口的响应。
async function runChunkedUpload(opts) {
    const {
        file, chunkSize = DEFAULT_CHUNK_SIZE, initUrl, initBody, chunkUrl, completeUrl,
        sessionExtra = {}, saveSession: persist, removeSession: unpersist,
        signal, onProgress, onChunk,
    } = opts;

    // 1) 初始化 / 恢复会话
    const initData = await postJSON(initUrl, {
        ...initBody,
        size: file.size,
        chunk_size: chunkSize,
    }, signal);
    const sessId = initData.upload_id;
    const cs = initData.chunk_size || chunkSize;
    const totalChunks = initData.total_chunks || Math.max(1, Math.ceil(file.size / cs));
    const received = new Set(initData.received || []);

    // 2) 持久化会话，刷新后可凭此续传
    const extra = typeof sessionExtra === 'function' ? sessionExtra(initData) : sessionExtra;
    if (persist) {
        await persist({
            upload_id: sessId,
            fileName: file.name,
            fileSize: file.size,
            chunk_size: cs,
            total_chunks: totalChunks,
            created_at: Date.now(),
            ...extra,
            file,
        });
    }

    // 3) 逐块上传缺失分片
    // 起始已传字节按「已收分片的真实大小」累加：末片通常不足一个整片，直接用
    // received.size * cs 会让续传的进度条起点超过 100%，速率/剩余时间也随之失真。
    const chunkBytes = (i) => Math.max(0, Math.min(cs, file.size - i * cs));
    let doneBytes = 0;
    for (const i of received) doneBytes += chunkBytes(i);
    doneBytes = Math.min(file.size, doneBytes);
    onProgress && onProgress(doneBytes, file.size);
    for (let i = 0; i < totalChunks; i++) {
        if (signal && signal.aborted) throw new DOMException('已取消', 'AbortError');
        if (received.has(i)) continue;
        const start = i * cs;
        const blob = file.slice(start, Math.min(start + cs, file.size));
        const buf = await blob.arrayBuffer();
        let res;
        try {
            res = await putChunk(chunkUrl(sessId, i), buf, signal, (loaded) => {
                onProgress && onProgress(Math.min(file.size, doneBytes + loaded), file.size);
            });
        } catch (e) {
            if (e && e.name === 'AbortError') throw e;
            throw new Error(`分片 ${i + 1}/${totalChunks} 上传失败: ${e.message}`);
        }
        const {status, data} = res;
        if (status < 200 || status >= 300 || data.error) {
            throw new Error(data.error || `分片 ${i + 1}/${totalChunks} 上传失败 (HTTP ${status})`);
        }
        doneBytes = Math.min(file.size, doneBytes + buf.byteLength);
        onChunk && onChunk(i + 1, totalChunks);
        onProgress && onProgress(doneBytes, file.size);
    }
    onProgress && onProgress(file.size, file.size);

    // 4) 完成拼装入库
    const finData = await (async () => {
        const resp = await fetch(completeUrl(sessId), {method: 'POST', headers: authHeaders(), signal});
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok || data.error) throw new Error(data.error || `完成上传失败 (HTTP ${resp.status})`);
        return data;
    })();

    // 5) 成功后清除本地会话
    if (unpersist) await unpersist(sessId).catch(() => {});
    return finData;
}

// uploadResumable 上传 Agent 安装包（或恢复既有会话）。
//   meta: {os, arch, version}（可空，服务端会尝试按文件名解析 os/arch）
//   opts: {uploadId?, signal?, onProgress(doneBytes,totalBytes), onChunk(i,total)}
export async function uploadResumable(file, meta = {}, opts = {}) {
    const {uploadId = null, signal, onProgress, onChunk} = opts;
    const base = apiBase();
    return runChunkedUpload({
        file,
        chunkSize: DEFAULT_CHUNK_SIZE,
        signal,
        onProgress,
        onChunk,
        initUrl: `${base}/api/agents/binary/upload/init`,
        initBody: {
            filename: file.name,
            os: meta.os || '',
            arch: meta.arch || '',
            version: (meta.version || '').trim(),
            upload_id: uploadId || '',
        },
        chunkUrl: (id, seq) =>
            `${base}/api/agents/binary/upload/chunk?upload_id=${encodeURIComponent(id)}&seq=${seq}`,
        completeUrl: id =>
            `${base}/api/agents/binary/upload/complete?upload_id=${encodeURIComponent(id)}`,
        sessionExtra: d => ({os: d.os, arch: d.arch, version: d.version}),
        saveSession,
        removeSession,
    });
}

// uploadScriptDepResumable 以分片方式上传一个工具三方依赖包（大文件不受网关请求体限制）。
//   opts: {uploadId?, signal?, onProgress(doneBytes,totalBytes)}
// 返回后端 complete 的响应：{success, deps, bytes}，与单请求上传接口形状一致。
export async function uploadScriptDepResumable(scriptId, file, opts = {}) {
    const {uploadId = null, signal, onProgress} = opts;
    const base = apiBase();
    return runChunkedUpload({
        file,
        chunkSize: DEFAULT_CHUNK_SIZE,
        signal,
        onProgress,
        initUrl: `${base}/api/scripts/${encodeURIComponent(scriptId)}/deps/upload/init`,
        initBody: {filename: file.name, upload_id: uploadId || ''},
        chunkUrl: (id, seq) =>
            `${base}/api/scripts/${encodeURIComponent(scriptId)}/deps/upload/chunk?upload_id=${encodeURIComponent(id)}&seq=${seq}`,
        completeUrl: id =>
            `${base}/api/scripts/${encodeURIComponent(scriptId)}/deps/upload/complete?upload_id=${encodeURIComponent(id)}`,
        sessionExtra: {scriptId},
        saveSession: saveDepSession,
        removeSession: removeDepSession,
    });
}

// getScriptDepUploadStatus 查询服务端已收到的分片（跨设备/清缓存后按 upload_id 恢复时用）。
export async function getScriptDepUploadStatus(scriptId, uploadId) {
    const base = apiBase();
    const resp = await fetch(
        `${base}/api/scripts/${encodeURIComponent(scriptId)}/deps/upload/status?upload_id=${encodeURIComponent(uploadId)}`,
        {headers: authHeaders()},
    );
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok || data.error) throw new Error(data.error || `查询上传进度失败 (HTTP ${resp.status})`);
    return data;
}

// abortUpload 通知服务端放弃 Agent 安装包会话并清理本地记录。
export async function abortUpload(uploadId) {
    try {
        await fetch(`${apiBase()}/api/agents/binary/upload/abort?upload_id=${encodeURIComponent(uploadId)}`,
            {method: 'POST', headers: authHeaders()});
    } catch { /* 网络失败也照常清本地 */ }
    await removeSession(uploadId).catch(() => {});
}

// abortScriptDepUpload 通知服务端放弃依赖包会话并清理本地记录。
export async function abortScriptDepUpload(scriptId, uploadId) {
    try {
        await fetch(
            `${apiBase()}/api/scripts/${encodeURIComponent(scriptId)}/deps/upload/abort?upload_id=${encodeURIComponent(uploadId)}`,
            {method: 'POST', headers: authHeaders()});
    } catch { /* 网络失败也照常清本地 */ }
    await removeDepSession(uploadId).catch(() => {});
}
