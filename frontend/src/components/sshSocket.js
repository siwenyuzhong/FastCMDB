// createSSHShell 提供一个与 socket.io-client 用法相似的极简适配层，
// 底层改用浏览器原生 WebSocket 连接到 Go 后端的 /ws/ssh 端点。
//
// 通信帧格式：JSON {event, data}
//  - 输入(前端->后端) ssh_data:  { b64: base64(utf8(按键字符串)) }
//  - 输出(后端->前端) ssh_output: { b64: base64(bytes) } -> 转成 Uint8Array 交给 xterm
export function createSSHShell(apiBase, token) {
    const httpBase = (apiBase || '').replace(/\/+$/, '');
    const wsBase = httpBase.replace(/^http/, 'ws');
    const url = `${wsBase}/ws/ssh?token=${encodeURIComponent(token || '')}`;

    const ws = new WebSocket(url);
    ws.binaryType = 'arraybuffer';

    const handlers = {};

    const fire = (event, ...args) => {
        const list = handlers[event];
        if (list) list.forEach((h) => {
            try { h(...args); } catch (e) { console.error('[ssh-socket] handler error', e); }
        });
    };

    const bytesToB64 = (str) => btoa(unescape(encodeURIComponent(str)));
    const b64ToBytes = (b64) => {
        const bin = atob(b64);
        const len = bin.length;
        const out = new Uint8Array(len);
        for (let i = 0; i < len; i++) out[i] = bin.charCodeAt(i);
        return out;
    };

    ws.onopen = () => fire('connect');
    ws.onclose = () => fire('disconnect');
    ws.onerror = () => fire('connect_error');
    ws.onmessage = (ev) => {
        let msg;
        try { msg = JSON.parse(ev.data); } catch { return; }
        let payload = msg.data;
        if (msg.event === 'ssh_output' && payload && typeof payload.b64 === 'string') {
            payload = { data: b64ToBytes(payload.b64) };
        }
        fire(msg.event, payload);
    };

    return {
        on(event, cb) {
            (handlers[event] = handlers[event] || []).push(cb);
            return this;
        },
        emit(event, payload) {
            if (ws.readyState !== WebSocket.OPEN) return;
            let out = payload;
            if (event === 'ssh_data') {
                const s = payload && payload.data != null ? payload.data : payload;
                out = { b64: bytesToB64(String(s == null ? '' : s)) };
            }
            try { ws.send(JSON.stringify({ event, data: out })); } catch (e) { console.error('[ssh-socket] send error', e); }
        },
        disconnect() {
            try { ws.close(); } catch { /* noop */ }
        },
    };
}
