import React, {useState, useEffect, useCallback, useMemo, useRef} from 'react';
import {useNavigate, useSearchParams} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getStoredAuthToken} from '../api';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import {useToast} from '../components/Toast';
import {getCmdbApiBase, getAgentServerUrl, getAgentUrlCandidates, setAgentServerUrlOverride} from '../config';
import {copyText} from '../utils/clipboard';
import {uploadResumable, abortUpload, listSessions, removeSession} from '../utils/resumableUpload';

const PAGE_SIZE = 10;

// ModelPicker: 可搜索的模型下拉选择器（替代原生 select，适配大量模型）
function ModelPicker({models, value, onChange, placeholder = '— 请选择模型 —'}) {
    const [open, setOpen] = useState(false);
    const [query, setQuery] = useState('');
    const wrapRef = useRef(null);

    const selected = useMemo(
        () => models.find(m => m.id === value) || null,
        [models, value]
    );

    const filtered = useMemo(() => {
        const q = query.trim().toLowerCase();
        if (!q) return models;
        return models.filter(m =>
            (m.name || '').toLowerCase().includes(q) ||
            (m.model_id || '').toLowerCase().includes(q)
        );
    }, [models, query]);

    useEffect(() => {
        if (!open) return;
        const onDoc = (e) => { if (wrapRef.current && !wrapRef.current.contains(e.target)) setOpen(false); };
        document.addEventListener('mousedown', onDoc);
        return () => document.removeEventListener('mousedown', onDoc);
    }, [open]);

    return (
        <div ref={wrapRef} style={{position: 'relative', flex: 1, minWidth: 0}}>
            <button
                type="button"
                onClick={() => setOpen(o => !o)}
                style={{
                    width: '100%', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8,
                    padding: '7px 10px', fontSize: 13, textAlign: 'left', cursor: 'pointer',
                    border: '1px solid ' + (open ? 'var(--accent)' : 'var(--border)'),
                    borderRadius: 6, background: 'var(--surface-2)',
                    color: selected ? 'var(--text-1)' : 'var(--text-3)',
                    transition: 'border-color .15s, box-shadow .15s',
                    boxShadow: open ? '0 0 0 3px rgba(99,102,241,0.12)' : 'none',
                }}
            >
                <span style={{overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', display: 'flex', alignItems: 'baseline', gap: 6}}>
                    {selected ? (<>
                        <span style={{fontWeight: 500}}>{selected.name}</span>
                        {selected.model_id && <span style={{fontSize: 11, color: 'var(--text-3)'}}>{selected.model_id}</span>}
                    </>) : placeholder}
                </span>
                <i className={`bi ${open ? 'bi-chevron-up' : 'bi-chevron-down'}`} style={{fontSize: 12, color: 'var(--text-3)', flexShrink: 0}}/>
            </button>

            {open && (
                <div style={{
                    position: 'absolute', top: '100%', left: 0, right: 0, marginTop: 4, zIndex: 30,
                    background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 8,
                    boxShadow: '0 8px 24px rgba(0,0,0,0.18)', overflow: 'hidden',
                }}>
                    <div style={{padding: 8, borderBottom: '1px solid var(--border)'}}>
                        <div style={{display: 'flex', alignItems: 'center', gap: 6, padding: '5px 8px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6}}>
                            <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                            <input
                                autoFocus
                                value={query}
                                onChange={e => setQuery(e.target.value)}
                                placeholder="搜索模型名称 / model_id..."
                                style={{flex: 1, border: 'none', outline: 'none', background: 'transparent', color: 'var(--text-1)', fontSize: 13}}
                            />
                        </div>
                    </div>
                    <div style={{maxHeight: 260, overflowY: 'auto', padding: 4}}>
                        {filtered.length === 0 && (
                            <div style={{padding: '14px 10px', textAlign: 'center', fontSize: 12, color: 'var(--text-3)'}}>无匹配模型</div>
                        )}
                        {filtered.map(m => {
                            const active = m.id === value;
                            return (
                                <div
                                    key={m.id}
                                    onClick={() => { onChange(m.id); setOpen(false); setQuery(''); }}
                                    style={{
                                        display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8,
                                        padding: '8px 10px', borderRadius: 6, cursor: 'pointer', fontSize: 13,
                                        background: active ? 'rgba(99,102,241,0.1)' : 'transparent',
                                        color: active ? 'var(--accent)' : 'var(--text-1)',
                                    }}
                                    onMouseEnter={e => { if (!active) e.currentTarget.style.background = 'var(--surface-2)'; }}
                                    onMouseLeave={e => { if (!active) e.currentTarget.style.background = 'transparent'; }}
                                >
                                    <span style={{overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>{m.name}</span>
                                    <span style={{display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0}}>
                                        {m.model_id && <span style={{fontSize: 11, color: 'var(--text-3)'}}>{m.model_id}</span>}
                                        {active && <i className="bi bi-check-lg" style={{color: 'var(--accent)'}}/>}
                                    </span>
                                </div>
                            );
                        })}
                    </div>
                </div>
            )}
        </div>
    );
}

export default function AgentManagement() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const toast = useToast();

    const [agents, setAgents] = useState([]);
    const [loading, setLoading] = useState(true);
    const [search, setSearch] = useState('');
    const [statusFilter, setStatusFilter] = useState('all');
    const [showInstallModal, setShowInstallModal] = useState(false);
    const [installTarget, setInstallTarget] = useState(null);
    const [installArch, setInstallArch] = useState('amd64');
    const [installing, setInstalling] = useState(false);
    const [installProgress, setInstallProgress] = useState([]);
    const [stats, setStats] = useState({total: 0, online: 0, offline: 0});
    const [total, setTotal] = useState(0);
    const [debouncedSearch, setDebouncedSearch] = useState('');
    const [autoRefresh, setAutoRefresh] = useState(() => {
        return localStorage.getItem('agent_auto_refresh') !== 'false';
    });
    const [currentPage, setCurrentPage] = useState(1);
    const [perPage, setPerPage] = useState(() => Number(localStorage.getItem('agent_page_size')) || PAGE_SIZE);
    const [selectedAgents, setSelectedAgents] = useState(new Set());
    const [updating, setUpdating] = useState(false);
    const [batchUninstalling, setBatchUninstalling] = useState(false);
    const [showLogModal, setShowLogModal] = useState(false);

    // 卸载日志（顶部全局入口）
    const [showUninstallLogsModal, setShowUninstallLogsModal] = useState(false);
    const [uninstallLogs, setUninstallLogs] = useState([]);
    const [loadingUninstallLogs, setLoadingUninstallLogs] = useState(false);
    const [uninstallLogPage, setUninstallLogPage] = useState(1);
    const [uninstallLogTotal, setUninstallLogTotal] = useState(0);
    const [uninstallLogPageSize, setUninstallLogPageSize] = useState(10);

    // 模型采集脚本配置
    const [showModelModal, setShowModelModal] = useState(false);
    const [modelAgent, setModelAgent] = useState(null);
    const [modelScripts, setModelScripts] = useState([]);
    const [collectibleModels, setCollectibleModels] = useState([]);
    const [loadingModels, setLoadingModels] = useState(false);
    const [savingScript, setSavingScript] = useState(false);
    // 编辑器状态：editing = {model_definition_id, script_name, content, isNew}
    const [scriptEditor, setScriptEditor] = useState(null);
    const [noPermission, setNoPermission] = useState(null);

    const [searchParams] = useSearchParams();
    const deviceIdParam = searchParams.get('install_device');
    const serverBase = (getCmdbApiBase() || '').replace(/\/$/, '');
    // 安装/下载命令使用“对外可达地址”：默认由后端自动获取（当前访问地址），
    // 目标主机跨网段时可在此切换，选择结果只记在本机浏览器，服务端无需配置。
    const [agentBase, setAgentBase] = useState(() => getAgentServerUrl());
    const [agentUrlCandidates, setAgentUrlCandidates] = useState([]);
    const [agentUrlCustom, setAgentUrlCustom] = useState(false);
    const [customAgentUrl, setCustomAgentUrl] = useState('');
    const refreshAgentUrl = useCallback(() => {
        const candidates = getAgentUrlCandidates();
        const current = getAgentServerUrl();
        setAgentUrlCandidates(candidates);
        setAgentBase(current);
        setAgentUrlCustom(!candidates.some(c => c.url === current));
        setCustomAgentUrl(current);
    }, []);
    const applyAgentUrl = (val) => {
        if (val === '__custom__') {
            setAgentUrlCustom(true);
            setCustomAgentUrl(agentBase);
            return;
        }
        setAgentUrlCustom(false);
        setAgentBase(setAgentServerUrlOverride(val) || getAgentServerUrl());
    };
    const applyCustomAgentUrl = (val) => {
        setCustomAgentUrl(val || '');
        const u = (val || '').trim().replace(/\/$/, '');
        if (!u) return;
        setAgentBase(setAgentServerUrlOverride(u) || u);
    };
    // 配置文件下载：后端会把 cmdb.server_url 回填成请求方实际访问的地址（下载即用）
    const agentConfigUrl = `${agentBase}/api/agents/config${deviceIdParam ? '?device_id=' + encodeURIComponent(deviceIdParam) : ''}`;

    useEffect(() => {
        if (deviceIdParam) {
            setShowInstallModal(true);
        }
    }, [deviceIdParam]);
    // 弹窗打开时再取一次：此时后端 /api/config/runtime 已下发学习到的地址与候选
    useEffect(() => {
        if (showInstallModal) refreshAgentUrl();
    }, [showInstallModal, refreshAgentUrl]);
    const [logAgent, setLogAgent] = useState(null);
    const [updateLogs, setUpdateLogs] = useState([]);
    const [loadingLogs, setLoadingLogs] = useState(false);
    const [logPage, setLogPage] = useState(1);
    const [logTotal, setLogTotal] = useState(0);
    const [logPageSize, setLogPageSize] = useState(5);
    const [paginationLoading, setPaginationLoading] = useState(false);

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {Authorization: `Bearer ${t}`} : {};
    };

    // 安装包手动上传/下载（独立入口，与在线自动编译打包区分）
    const [showManualModal, setShowManualModal] = useState(false);
    const [uploadFile, setUploadFile] = useState(null);
    const [uploadOS, setUploadOS] = useState('');
    const [uploadArch, setUploadArch] = useState('');
    const [uploadVersion, setUploadVersion] = useState('');
    const [uploading, setUploading] = useState(false);
    const [uploadProgress, setUploadProgress] = useState(null); // {done,total,pct}
    const [resumeSessions, setResumeSessions] = useState([]);   // 检测到未完成的分片上传
    const uploadAbortRef = useRef(null);
    const [dist, setDist] = useState(null);
    const [dragOver, setDragOver] = useState(false);
    const [deletingBinary, setDeletingBinary] = useState('');
    const uploadFileRef = useRef(null);

    const fetchDistribution = useCallback(async () => {
        try {
            const r = await fetch(`${serverBase}/api/agents/distribution`, {headers: authHeaders()});
            if (r.ok) setDist(await r.json());
        } catch (e) { /* 静默失败，不影响弹窗使用 */ }
    }, [serverBase]);

    const scanResumeSessions = useCallback(async () => {
        try {
            const all = await listSessions();
            const alive = [];
            for (const s of all) {
                if (!s || !s.upload_id) continue;
                try {
                    const r = await fetch(`${serverBase}/api/agents/binary/upload/status?upload_id=${encodeURIComponent(s.upload_id)}`, {headers: authHeaders()});
                    const d = await r.json().catch(() => ({}));
                    if (r.ok && !d.error && d.status !== 'finalized') alive.push(s);
                    else await removeSession(s.upload_id); // 服务端已完成/过期：清理本地
                } catch {
                    alive.push(s); // 暂时连不上服务端，先保留，打开弹窗时可重试续传
                }
            }
            setResumeSessions(alive);
        } catch { /* ignore */ }
    }, [serverBase]);

    useEffect(() => {
        if (showManualModal) { fetchDistribution(); scanResumeSessions(); }
    }, [showManualModal, fetchDistribution, scanResumeSessions]);

    const manualPkgName = (os, arch) => {
        const o = os || 'linux', a = arch || 'amd64';
        return `cmdb-agent-${o}-${a}` + (o === 'windows' ? '.exe' : '');
    };

    const manualDownloadUrl = (os, arch) =>
        `${agentBase}/api/agents/download?os=${os || 'linux'}&arch=${arch || 'amd64'}`;

    const manualDownloadCmd = (os, arch) => {
        const o = os || 'linux';
        const out = o === 'windows' ? 'cmdb-agent.exe' : 'cmdb-agent';
        return `curl -sSL '${manualDownloadUrl(o, arch)}' -o ${out}`;
    };

    const downloadManualBinary = (os, arch) => {
        window.open(manualDownloadUrl(os, arch), '_blank');
    };

    const handleDeleteBinary = async (os, arch) => {
        const name = manualPkgName(os, arch);
        if (!window.confirm(`确定删除服务端安装包「${name}」吗？\n\n若服务端开启了在线编译，下次下载/自更新时可能重新生成该平台产物。`)) return;
        const key = `${os}-${arch}`;
        setDeletingBinary(key);
        try {
            const r = await fetch(`${serverBase}/api/agents/binary?os=${encodeURIComponent(os)}&arch=${encodeURIComponent(arch)}`, {
                method: 'DELETE',
                headers: authHeaders(),
            });
            const d = await r.json().catch(() => ({}));
            if (r.ok && !d.error) {
                toast.success(d.message || '已删除服务端安装包');
                fetchDistribution();
            } else {
                toast.error(d.error || '删除失败');
            }
        } catch (e) {
            toast.error('删除失败: ' + e.message);
        } finally {
            setDeletingBinary('');
        }
    };

    const agentInitCmd = 'mkdir -p ~/cmdb-agent/{configs,scripts} && cd ~/cmdb-agent';
    const agentStart = 'chmod +x ./cmdb-agent && ./cmdb-agent';


    const pickUploadFile = (f) => {
        setUploadFile(f || null);
        if (f) {
            const m = f.name.replace(/\.exe$/i, '').match(/^cmdb-agent-(linux|darwin|windows)-(amd64|arm64|386)$/i);
            setUploadOS(m ? m[1].toLowerCase() : '');
            setUploadArch(m ? m[2].toLowerCase() : '');
        } else {
            setUploadOS(''); setUploadArch('');
        }
    };

    const onUploadFileChange = (e) => pickUploadFile(e.target.files && e.target.files[0]);

    const clearUploadFile = () => {
        pickUploadFile(null);
        if (uploadFileRef.current) uploadFileRef.current.value = '';
    };

    const startResumableUpload = async (file, os, arch, version, uploadId) => {
        const ctrl = new AbortController();
        uploadAbortRef.current = ctrl;
        setUploading(true);
        setUploadProgress({done: 0, total: file.size, pct: 0});
        try {
            const d = await uploadResumable(file, {os, arch, version}, {
                uploadId,
                signal: ctrl.signal,
                onProgress: (done, total) => setUploadProgress({done, total, pct: total ? Math.floor(done * 100 / total) : 0}),
            });
            toast.success(d.message || '上传成功');
            clearUploadFile(); setUploadVersion('');
            fetchDistribution();
            scanResumeSessions();
        } catch (e) {
            if (e.name === 'AbortError') toast.info('已中断当前上传，下次打开可继续');
            else toast.error('上传失败: ' + e.message);
            scanResumeSessions();
        } finally {
            setUploading(false);
            setUploadProgress(null);
            uploadAbortRef.current = null;
        }
    };

    const handleUploadBinary = async () => {
        if (!uploadFile) { toast.error('请先选择要上传的 Agent 二进制文件'); return; }
        await startResumableUpload(uploadFile, uploadOS, uploadArch, uploadVersion.trim(), null);
    };

    const handleResumeUpload = async (sess) => {
        if (!sess || !sess.file) { toast.error('本地文件已失效，请重新选择上传'); await removeSession(sess.upload_id); scanResumeSessions(); return; }
        await startResumableUpload(sess.file, sess.os, sess.arch, sess.version, sess.upload_id);
    };

    const handleCancelUpload = () => { if (uploadAbortRef.current) uploadAbortRef.current.abort(); };

    const handleDiscardResume = async (sess) => {
        try { await abortUpload(sess.upload_id); toast.success('已放弃该上传'); }
        catch (e) { toast.error('操作失败: ' + e.message); }
        scanResumeSessions();
    };

    // 上传进行中提示刷新/关闭可安全恢复（分片续传，已传部分不丢），仅做温和提醒
    useEffect(() => {
        if (!uploading) return;
        const handleBeforeUnload = (e) => {
            e.preventDefault();
            e.returnValue = '';
            return '';
        };
        window.addEventListener('beforeunload', handleBeforeUnload);
        return () => window.removeEventListener('beforeunload', handleBeforeUnload);
    }, [uploading]);

    useEffect(() => {
        const base = getCmdbApiBase();
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        fetch(`${base}/api/check-permission?resource_type=agent&resource_id=*&permission=agent:read`, {headers})
            .then(r => r.json())
            .then(d => setNoPermission(!d.allowed))
            .catch(() => setNoPermission(false));
    }, []);

    const fetchAgents = useCallback(async () => {
        try {
            const params = new URLSearchParams({
                page: String(currentPage),
                per_page: String(perPage),
            });
            if (statusFilter && statusFilter !== 'all') params.set('status', statusFilter);
            if (debouncedSearch) params.set('search', debouncedSearch);
            const r = await fetch('/api/agents?' + params.toString(), {headers: authHeaders()});
            const d = await r.json();
            const items = d.agents || d.items || [];
            setAgents(Array.isArray(items) ? items : []);
            setTotal(d.total ?? (Array.isArray(items) ? items.length : 0));
            setStats({
                total: d.all_total ?? (Array.isArray(items) ? items.length : 0),
                online: d.online ?? items.filter(a => a.status === 'online').length,
                offline: d.offline ?? items.filter(a => a.status === 'offline').length,
            });
        } catch (e) {
            console.error('Failed to fetch agents:', e);
            setAgents([]);
        } finally {
            setLoading(false);
        }
    }, [currentPage, statusFilter, debouncedSearch, perPage]);

    useEffect(() => {
        fetchAgents();
    }, [fetchAgents]);

    useEffect(() => {
        if (!autoRefresh) return;
        const timer = setInterval(() => {
            if (document.visibilityState !== 'visible') return; // 页面不可见时暂停轮询
            fetchAgents();
        }, 10000);
        return () => clearInterval(timer);
    }, [autoRefresh, fetchAgents]);

    // 卸载进行中的实时轮询：不依赖“自动刷新”开关，检测到有 Agent 处于“卸载中”时高频刷新列表，
    // 直到该 Agent 记录被删除（轮询结果里不再有任何 pending_uninstall）后自动停止，避免空转。
    const [uninstallWatching, setUninstallWatching] = useState(false);
    const uninstallWatchStartRef = useRef(0);
    const startUninstallWatch = useCallback(() => {
        uninstallWatchStartRef.current = Date.now();
        setUninstallWatching(true);
    }, []);

    useEffect(() => {
        if (!uninstallWatching) return;
        const id = setInterval(() => {
            if (document.visibilityState === 'visible') fetchAgents();
            // 最长观察 3 分钟，防止指令始终未送达导致无限轮询
            if (Date.now() - uninstallWatchStartRef.current > 180000) setUninstallWatching(false);
        }, 2500);
        return () => clearInterval(id);
    }, [uninstallWatching, fetchAgents]);

    // 轮询结果中已无“卸载中”的 Agent 时，停止实时轮询
    useEffect(() => {
        if (uninstallWatching && !agents.some(a => a.pending_uninstall)) {
            setUninstallWatching(false);
        }
    }, [uninstallWatching, agents]);

    const toggleAutoRefresh = () => {
        const newValue = !autoRefresh;
        setAutoRefresh(newValue);
        localStorage.setItem('agent_auto_refresh', String(newValue));
    };

    const handleDeleteAgent = async (e, agent) => {
        e.stopPropagation();
        if (!window.confirm(`确定要删除Agent ${agent.agent_id || agent.id} 吗？`)) return;
        try {
            const r = await fetch(`/api/agents/${agent.id || agent.agent_id}`, {
                method: 'DELETE',
                headers: authHeaders(),
            });
            if (r.ok) {
                toast.success('Agent 已删除');
                fetchAgents();
            } else {
                const err = await r.json().catch(() => ({}));
                toast.error(err.error || '删除失败');
            }
        } catch (e) {
            toast.error('删除失败: ' + e.message);
        }
    };

    const handleUpdateAgent = async (e, agent) => {
        e.stopPropagation();
        if (!window.confirm(`确定要更新Agent ${agent.hostname || agent.agent_id} 吗？`)) return;
        try {
            const r = await fetch(`/api/agents/${agent.id || agent.agent_id}/update`, {
                method: 'POST',
                headers: authHeaders(),
            });
            const d = await r.json();
            if (r.ok) {
                toast.success(d.message || '更新指令已下发，等待Agent下次心跳时自动更新');
                fetchAgents();
            } else {
                toast.error(d.error || '更新失败');
            }
        } catch (e) {
            toast.error('更新失败: ' + e.message);
        }
    };

    const handleUninstallAgent = async (e, agent) => {
        e.stopPropagation();
        const label = agent.hostname || agent.agent_id;
        if (!window.confirm(
            `确定要卸载 Agent「${label}」吗？\n\n该操作会通知 Agent 停止进程并删除其安装目录，卸载后需重新安装才能恢复，且不可撤销。`
        )) return;
        try {
            const r = await fetch(`/api/agents/${agent.id || agent.agent_id}/uninstall`, {
                method: 'POST',
                headers: authHeaders(),
            });
            const d = await r.json();
            if (r.ok) {
                // 乐观置“卸载中”标记，卡片立即进入卸载中样式；随后以服务端 pending_uninstall 为准
                const key = agent.id || agent.agent_id;
                setAgents(prev => prev.map(a => (a.id === key || a.agent_id === key) ? {...a, pending_uninstall: true} : a));
                toast.success('卸载指令已下发，Agent 正在卸载');
                fetchAgents();
                startUninstallWatch();
            } else {
                toast.error(d.error || '卸载指令下发失败');
            }
        } catch (e) {
            toast.error('卸载失败: ' + e.message);
        }
    };

    const handleCancelUninstall = async (e, agent) => {
        e.stopPropagation();
        if (!window.confirm(`确定取消「${agent.hostname || agent.agent_id}」的卸载吗？将清除“卸载中”状态并恢复该 Agent。`)) return;
        try {
            const r = await fetch(`/api/agents/${agent.id || agent.agent_id}/uninstall/cancel`, {
                method: 'POST',
                headers: authHeaders(),
            });
            if (r.ok) {
                const key = agent.id || agent.agent_id;
                setAgents(prev => prev.map(a => (a.id === key || a.agent_id === key) ? {...a, pending_uninstall: false} : a));
                toast.success('已取消卸载');
                fetchAgents();
            } else {
                const d = await r.json().catch(() => ({}));
                toast.error(d.error || '取消卸载失败');
            }
        } catch (e) {
            toast.error('取消卸载失败: ' + e.message);
        }
    };

    const handleBatchUninstall = async () => {
        if (selectedAgents.size === 0) {
            toast.warn('请先选择要卸载的Agent');
            return;
        }
        if (!window.confirm(
            `确定要批量卸载选中的 ${selectedAgents.size} 个Agent吗？\n\n该操作会通知这些 Agent 停止进程并删除安装目录，不可撤销。`
        )) return;
        setBatchUninstalling(true);
        try {
            const r = await fetch('/api/agents/batch-uninstall', {
                method: 'POST',
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify({ids: Array.from(selectedAgents)}),
            });
            const d = await r.json();
            if (r.ok) {
                setAgents(prev => prev.map(a =>
                    selectedAgents.has(a.id) || selectedAgents.has(a.agent_id) ? {...a, pending_uninstall: true} : a));
                toast.success(d.message || `卸载指令已下发到 ${d.uninstalled ?? selectedAgents.size} 个Agent`);
                setSelectedAgents(new Set());
                fetchAgents();
                startUninstallWatch();
            } else {
                toast.error(d.error || '批量卸载失败');
            }
        } catch (e) {
            toast.error('批量卸载失败: ' + e.message);
        } finally {
            setBatchUninstalling(false);
        }
    };

    const fetchUninstallLogs = async (page, isInitial, pageSize) => {
        if (isInitial) {
            setLoadingUninstallLogs(true);
        } else {
            setPaginationLoading(true);
        }
        setUninstallLogPage(page);
        const size = pageSize || uninstallLogPageSize;
        try {
            const r = await fetch(`/api/agents/uninstall-logs?page=${page}&page_size=${size}`, {headers: authHeaders()});
            const d = await r.json();
            setUninstallLogs(d.logs || []);
            setUninstallLogTotal(d.total || 0);
        } catch (e) {
            console.error('Failed to fetch uninstall logs:', e);
            setUninstallLogs([]);
            setUninstallLogTotal(0);
        } finally {
            setLoadingUninstallLogs(false);
            setPaginationLoading(false);
        }
    };

    const handleShowUninstallLogs = async () => {
        setShowUninstallLogsModal(true);
        await fetchUninstallLogs(1, true);
    };

    const fetchLogs = async (agent, page, isInitial, pageSize) => {
        if (isInitial) {
            setLoadingLogs(true);
        } else {
            setPaginationLoading(true);
        }
        setLogPage(page);
        const size = pageSize || logPageSize;
        try {
            const r = await fetch(`/api/agents/${agent.id || agent.agent_id}/update-logs?page=${page}&page_size=${size}`, {headers: authHeaders()});
            const d = await r.json();
            setUpdateLogs(d.logs || []);
            setLogTotal(d.total || 0);
        } catch (e) {
            console.error('Failed to fetch logs:', e);
            setUpdateLogs([]);
            setLogTotal(0);
        } finally {
            setLoadingLogs(false);
            setPaginationLoading(false);
        }
    };

    const handleShowLogs = async (e, agent) => {
        e.stopPropagation();
        setLogAgent(agent);
        setShowLogModal(true);
        await fetchLogs(agent, 1, true);
    };

    // ===== 模型采集脚本配置 =====
    const agentIdKey = (agent) => agent.id || agent.agent_id;

    const fetchModelScripts = useCallback(async (agent) => {
        const r = await fetch(`/api/agents/${agentIdKey(agent)}/model-scripts`, {headers: authHeaders()});
        const d = await r.json();
        setModelScripts(d.scripts || []);
    }, []);

    const openModelModal = async (e, agent) => {
        e.stopPropagation();
        setModelAgent(agent);
        setShowModelModal(true);
        setScriptEditor(null);
        setLoadingModels(true);
        try {
            const [scriptsR, modelsR] = await Promise.all([
                fetch(`/api/agents/${agentIdKey(agent)}/model-scripts`, {headers: authHeaders()}),
                fetch(`/api/agents/${agentIdKey(agent)}/collectible-models`, {headers: authHeaders()}),
            ]);
            const sd = await scriptsR.json();
            const md = await modelsR.json();
            setModelScripts(sd.scripts || []);
            setCollectibleModels(md.models || []);
        } catch (err) {
            console.error('加载模型采集配置失败:', err);
        } finally {
            setLoadingModels(false);
        }
    };

    const onModelSelect = async (modelDefinitionId) => {
        if (!modelDefinitionId) { setScriptEditor(null); return; }
        try {
            const r = await fetch(`/api/agents/${agentIdKey(modelAgent)}/model-scripts/template?model_definition_id=${encodeURIComponent(modelDefinitionId)}`, {headers: authHeaders()});
            const d = await r.json();
            if (!r.ok) { toast.error(d.error || '生成模板失败'); return; }
            setScriptEditor({
                model_definition_id: d.model_definition_id,
                model_name: d.model_name,
                script_name: d.script_name,
                content: d.content,
                isNew: true,
            });
        } catch (e) {
            toast.error('生成模板失败: ' + e.message);
        }
    };

    const editExistingScript = (s) => {
        setScriptEditor({
            model_definition_id: s.model_definition_id,
            model_name: s.model_name,
            script_name: s.script_name,
            content: s.content,
            isNew: false,
        });
    };

    const saveScript = async () => {
        if (!scriptEditor || !scriptEditor.content?.trim()) { toast.warn('脚本内容不能为空'); return; }
        setSavingScript(true);
        try {
            const r = await fetch(`/api/agents/${agentIdKey(modelAgent)}/model-scripts`, {
                method: 'POST',
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify({model_definition_id: scriptEditor.model_definition_id, content: scriptEditor.content}),
            });
            const d = await r.json();
            if (!r.ok) { toast.error(d.error || '保存失败'); return; }
            toast.success(d.message || '已保存，Agent 将在下次心跳时下发到 models 目录');
            setScriptEditor(null);
            await fetchModelScripts(modelAgent);
        } catch (e) {
            toast.error('保存失败: ' + e.message);
        } finally {
            setSavingScript(false);
        }
    };

    const deleteScript = async (s) => {
        if (!window.confirm(`确定删除采集脚本 ${s.script_name} 吗？Agent 将在下次心跳移除该文件。`)) return;
        try {
            const r = await fetch(`/api/agents/${agentIdKey(modelAgent)}/model-scripts/${encodeURIComponent(s.script_name)}`, {
                method: 'DELETE',
                headers: authHeaders(),
            });
            if (!r.ok) { const e = await r.json().catch(() => ({})); toast.error(e.error || '删除失败'); return; }
            toast.success('已删除，Agent 将在下次心跳移除该文件');
            await fetchModelScripts(modelAgent);
            if (scriptEditor && scriptEditor.script_name === s.script_name) setScriptEditor(null);
        } catch (e) {
            toast.error('删除失败: ' + e.message);
        }
    };

    const handleBatchUpdate = async () => {
        if (selectedAgents.size === 0) {
            toast.warn('请先选择要更新的Agent');
            return;
        }
        if (!window.confirm(`确定要批量更新选中的 ${selectedAgents.size} 个Agent吗？`)) return;
        setUpdating(true);
        try {
            const r = await fetch('/api/agents/batch-update', {
                method: 'POST',
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify({ids: Array.from(selectedAgents)}),
            });
            const d = await r.json();
            if (r.ok) {
                toast.success(d.message || `已下发更新指令到 ${d.updated || selectedAgents.size} 个Agent`);
                setSelectedAgents(new Set());
                fetchAgents();
            } else {
                toast.error(d.error || '批量更新失败');
            }
        } catch (e) {
            toast.error('批量更新失败: ' + e.message);
        } finally {
            setUpdating(false);
        }
    };

    const toggleSelectAgent = (e, agentId) => {
        e.stopPropagation();
        setSelectedAgents(prev => {
            const next = new Set(prev);
            if (next.has(agentId)) {
                next.delete(agentId);
            } else {
                next.add(agentId);
            }
            return next;
        });
    };

    const toggleSelectAll = () => {
        const pageIds = agents.map(a => a.id || a.agent_id);
        if (pageIds.length === 0) return;
        const allChecked = pageIds.every(id => selectedAgents.has(id));
        setSelectedAgents(prev => {
            const next = new Set(prev);
            pageIds.forEach(id => allChecked ? next.delete(id) : next.add(id));
            return next;
        });
    };

    // 搜索防抖：输入停止 300ms 后再交给后端查询，避免每次按键都全量拉取
    useEffect(() => {
        const t = setTimeout(() => setDebouncedSearch((search || '').trim()), 300);
        return () => clearTimeout(t);
    }, [search]);

    const totalPages = Math.max(1, Math.ceil((total || 0) / perPage));

    // 当前页 agent（服务端已分页/过滤，直接渲染）
    const pageAgents = useMemo(() => agents, [agents]);

    useEffect(() => {
        setCurrentPage(1);
    }, [debouncedSearch, statusFilter, perPage]);

    // 删除/刷新后当前页可能越界，收敛回最后一页
    useEffect(() => {
        if (currentPage > totalPages) setCurrentPage(totalPages);
    }, [currentPage, totalPages]);

    // 记住每页数量偏好
    useEffect(() => {
        localStorage.setItem('agent_page_size', String(perPage));
    }, [perPage]);

    const statusColor = (status) => {
        if (status === 'online') return '#10b981';
        if (status === 'offline') return '#ef4444';
        return '#f59e0b';
    };

    const statusLabel = (status) => {
        if (status === 'online') return '在线';
        if (status === 'offline') return '离线';
        return status || '未知';
    };

    const formatTime = (time) => {
        if (!time) return '-';
        return new Date(time).toLocaleString('zh-CN', {
            year: 'numeric',
            month: '2-digit',
            day: '2-digit',
            hour: '2-digit',
            minute: '2-digit',
            second: '2-digit',
        });
    };

    const formatBytes = (bytes) => {
        if (!bytes || bytes === 0) return '0 B';
        const k = 1024;
        const sizes = ['B', 'KB', 'MB', 'GB', 'TB'];
        const i = Math.floor(Math.log(bytes) / Math.log(k));
        return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i];
    };

    const CopyButton = ({text}) => {
        const [copied, setCopied] = React.useState(false);

        const handleCopy = () => {
            copyText(text).then(() => {
                setCopied(true);
                setTimeout(() => setCopied(false), 1500);
            });
        };

        return (
            <button
                onClick={handleCopy}
                style={{
                    padding: '6px 10px',
                    background: copied ? 'rgba(16,185,129,0.1)' : 'var(--surface)',
                    border: '1px solid ' + (copied ? 'rgba(16,185,129,0.3)' : 'var(--border)'),
                    borderRadius: 4,
                    cursor: 'pointer',
                    fontSize: 11,
                    color: copied ? '#10b981' : 'var(--text-3)',
                    whiteSpace: 'nowrap',
                    transition: 'all 0.2s',
                }}
            >
                <i className={`bi ${copied ? 'bi-check-lg' : 'bi-clipboard'}`}/>
            </button>
        );
    };

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="Agent管理"
                    subtitle="管理平台Agent部署"
                    brandIcon="bi bi-hdd-network"
                    onNavigate={navigate}
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={logout}
                />
                <div className="app-content wrap-flat agent-management-page">
                    <div className="loading-container">
                        <div className="loading-spinner"></div>
                        <p>加载中...</p>
                    </div>
                </div>
            </div>
        );
    }

    if (noPermission) {
        return (
            <NoPermissionPage
                title="Agent管理"
                subtitle="管理平台Agent部署"
                brandIcon="bi bi-hdd-network"
                featureName="Agent管理"
                message="您没有访问Agent管理的权限，请联系管理员"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={logout}
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="Agent管理"
                subtitle="管理平台Agent部署"
                brandIcon="bi bi-hdd-network"
                onNavigate={navigate}
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={logout}
            />
            <div className="app-content wrap-flat agent-management-page">
                <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: '16px 20px', display: 'flex', flexDirection: 'column', flex: 1, overflow: 'hidden'}}>
                    {/* 头部 */}
                    <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 20, position: 'sticky', top: 0, zIndex: 10, background: 'var(--surface)', padding: '12px 0', margin: '0 -20px 16px', paddingLeft: 20, paddingRight: 20}}>
                        <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                            <h2 style={{margin: 0, fontSize: 18, fontWeight: 600}}>Agent 管理</h2>
                        </div>
                        <div style={{display: 'flex', gap: 8}}>
                            <button
                                onClick={toggleAutoRefresh}
                                style={{
                                    padding: '8px 16px',
                                    background: autoRefresh ? 'rgba(16,185,129,0.1)' : 'transparent',
                                    color: autoRefresh ? '#10b981' : 'var(--text-2)',
                                    border: '1px solid ' + (autoRefresh ? 'rgba(16,185,129,0.3)' : 'var(--border)'),
                                    borderRadius: 6,
                                    cursor: 'pointer',
                                    fontSize: 13,
                                    fontWeight: 500,
                                }}
                            >
                                <i className={`bi ${autoRefresh ? 'bi-pause-circle' : 'bi-play-circle'}`} style={{marginRight: 6}}/>
                                {autoRefresh ? '自动刷新中' : '开启自动刷新'}
                            </button>
                            <button
                                onClick={fetchAgents}
                                style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}
                            >
                                <i className="bi bi-arrow-clockwise" style={{marginRight: 6}}/>刷新
                            </button>
                            <button
                                onClick={() => setShowInstallModal(true)}
                                style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}
                            >
                                <i className="bi bi-plus-circle" style={{marginRight: 6}}/>安装Agent
                            </button>
                            <button
                                onClick={() => setShowManualModal(true)}
                                style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}
                            >
                                <i className="bi bi-box-seam" style={{marginRight: 6}}/>安装包上传/下载
                            </button>
                            <button
                                onClick={() => navigate('/agent-management/data-report')}
                                style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}
                            >
                                <i className="bi bi-journal-text" style={{marginRight: 6}}/>数据上报说明
                            </button>
                            <button
                                onClick={handleShowUninstallLogs}
                                style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}
                            >
                                <i className="bi bi-arrow-down-circle" style={{marginRight: 6}}/>卸载日志
                            </button>
                            {selectedAgents.size > 0 && (
                                <button
                                    onClick={handleBatchUpdate}
                                    disabled={updating}
                                    style={{padding: '8px 16px', background: '#3b82f6', color: '#fff', border: 'none', borderRadius: 6, cursor: updating ? 'not-allowed' : 'pointer', fontSize: 13, fontWeight: 500, opacity: updating ? 0.7 : 1}}
                                >
                                    <i className={`bi ${updating ? 'bi-hourglass-split' : 'bi-cloud-upload'}`} style={{marginRight: 6}}/>
                                    {updating ? '更新中...' : `更新选中 (${selectedAgents.size})`}
                                </button>
                            )}
                            {selectedAgents.size > 0 && (
                                <button
                                    onClick={handleBatchUninstall}
                                    disabled={batchUninstalling}
                                    style={{padding: '8px 16px', background: '#ef4444', color: '#fff', border: 'none', borderRadius: 6, cursor: batchUninstalling ? 'not-allowed' : 'pointer', fontSize: 13, fontWeight: 500, opacity: batchUninstalling ? 0.7 : 1}}
                                >
                                    <i className={`bi ${batchUninstalling ? 'bi-hourglass-split' : 'bi-trash'}`} style={{marginRight: 6}}/>
                                    {batchUninstalling ? '卸载中...' : `卸载选中 (${selectedAgents.size})`}
                                </button>
                            )}
                        </div>
                    </div>

                    {/* 统计 + 搜索过滤（合并到一行，为 Agent 列表留出更多空间） */}
                    <div style={{display: 'flex', alignItems: 'center', gap: 16, marginBottom: 12, flexWrap: 'wrap'}}>
                        {/* 合并后的统计块 */}
                        <div style={{display: 'flex', alignItems: 'center', gap: 18, background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 10, padding: '10px 18px', flexShrink: 0}}>
                            <div style={{display: 'flex', alignItems: 'baseline', gap: 6}}>
                                <i className="bi bi-hdd-network" style={{color: 'var(--text-3)', fontSize: 13}}/>
                                <span style={{fontSize: 12, color: 'var(--text-3)'}}>总数</span>
                                <span style={{fontSize: 20, fontWeight: 700, color: 'var(--text-1)'}}>{stats.total}</span>
                            </div>
                            <div style={{width: 1, height: 20, background: 'var(--border)'}}/>
                            <div style={{display: 'flex', alignItems: 'baseline', gap: 6}}>
                                <i className="bi bi-check-circle" style={{color: '#10b981', fontSize: 13}}/>
                                <span style={{fontSize: 12, color: 'var(--text-3)'}}>在线</span>
                                <span style={{fontSize: 20, fontWeight: 700, color: '#10b981'}}>{stats.online}</span>
                            </div>
                            <div style={{width: 1, height: 20, background: 'var(--border)'}}/>
                            <div style={{display: 'flex', alignItems: 'baseline', gap: 6}}>
                                <i className="bi bi-x-circle" style={{color: '#ef4444', fontSize: 13}}/>
                                <span style={{fontSize: 12, color: 'var(--text-3)'}}>离线</span>
                                <span style={{fontSize: 20, fontWeight: 700, color: '#ef4444'}}>{stats.offline}</span>
                            </div>
                        </div>
                        {/* 搜索和过滤 */}
                        <div style={{display: 'flex', alignItems: 'center', gap: 12, flex: 1, minWidth: 240, justifyContent: 'flex-end'}}>
                            <div style={{flex: 1, maxWidth: 320, minWidth: 160}}>
                                <input
                                    value={search}
                                    onChange={e => setSearch(e.target.value)}
                                    placeholder="搜索主机名、IP、Agent ID..."
                                    style={{
                                        width: '100%',
                                        padding: '8px 12px',
                                        border: '1px solid var(--border)',
                                        borderRadius: 6,
                                        fontSize: 13,
                                        background: 'var(--surface-2)',
                                        color: 'var(--text-1)',
                                    }}
                                />
                            </div>
                            <div style={{display: 'flex', gap: 6, flexShrink: 0}}>
                                {[
                                    {key: 'all', label: '全部'},
                                    {key: 'online', label: '在线'},
                                    {key: 'offline', label: '离线'},
                                ].map(f => (
                                    <button
                                        key={f.key}
                                        onClick={() => setStatusFilter(f.key)}
                                        style={{
                                            padding: '6px 12px',
                                            background: statusFilter === f.key ? 'var(--accent)' : 'transparent',
                                            color: statusFilter === f.key ? '#fff' : 'var(--text-2)',
                                            border: '1px solid ' + (statusFilter === f.key ? 'var(--accent)' : 'var(--border)'),
                                            borderRadius: 6,
                                            cursor: 'pointer',
                                            fontSize: 12,
                                            fontWeight: 500,
                                        }}
                                    >
                                        {f.label}
                                    </button>
                                ))}
                            </div>
                        </div>
                    </div>

                    {/* Agent 列表 */}
                    <div style={{flex: 1, overflow: 'auto', marginTop: 8}}>
                    {loading ? (
                        <div style={{textAlign: 'center', padding: 60, color: 'var(--text-3)'}}>
                            <i className="bi bi-arrow-clockwise" style={{fontSize: 24, animation: 'spin 1s linear infinite'}}/>
                            <div style={{marginTop: 12}}>加载中...</div>
                        </div>
                    ) : agents.length === 0 ? (
                        <div style={{textAlign: 'center', padding: 60, color: 'var(--text-3)'}}>
                            <i className="bi bi-hdd-network" style={{fontSize: 48, opacity: 0.3}}/>
                            <div style={{marginTop: 12}}>{(stats.total || total) === 0 ? '暂无Agent，请先安装' : '无匹配结果'}</div>
                            {(stats.total || total) === 0 && (
                                <button
                                    onClick={() => setShowInstallModal(true)}
                                    style={{marginTop: 16, padding: '10px 20px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}
                                >
                                    <i className="bi bi-plus-circle" style={{marginRight: 6}}/>立即安装Agent
                                </button>
                            )}
                        </div>
                    ) : (
                        <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                            {pageAgents.map(agent => {
                                const isUninstalling = !!agent.pending_uninstall;
                                return (
                                <div key={agent.id || agent.agent_id} onClick={() => !isUninstalling && navigate(`/agent-management/${agent.id || agent.agent_id}`)} style={{
                                    border: '1px solid ' + (isUninstalling ? 'rgba(239,68,68,0.4)' : 'var(--border)'),
                                    borderRadius: 10,
                                    padding: '14px 18px',
                                    background: isUninstalling ? 'rgba(239,68,68,0.04)' : 'var(--surface)',
                                    transition: 'all 0.2s',
                                    cursor: isUninstalling ? 'not-allowed' : 'pointer',
                                    opacity: isUninstalling ? 0.75 : 1,
                                }}>
                                    <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                                            <input
                                                type="checkbox"
                                                checked={selectedAgents.has(agent.id || agent.agent_id)}
                                                onChange={(e) => toggleSelectAgent(e, agent.id || agent.agent_id)}
                                                onClick={e => e.stopPropagation()}
                                                style={{cursor: 'pointer', width: 14, height: 14}}
                                            />
                                            <div style={{
                                                width: 10,
                                                height: 10,
                                                borderRadius: '50%',
                                                background: statusColor(agent.status),
                                                boxShadow: agent.status === 'online' ? '0 0 8px rgba(16,185,129,0.5)' : 'none',
                                            }}/>
                                            <div>
                                                <span style={{fontSize: 14, fontWeight: 600}}>{agent.hostname || '未知主机'}</span>
                                                <span style={{fontSize: 12, color: 'var(--text-3)', marginLeft: 8}}>{agent.ip || '-'}</span>
                                            </div>
                                            <span style={{
                                                fontSize: 11,
                                                padding: '2px 8px',
                                                borderRadius: 4,
                                                background: agent.status === 'online' ? 'rgba(16,185,129,0.1)' : 'rgba(239,68,68,0.1)',
                                                color: statusColor(agent.status),
                                                fontWeight: 500,
                                            }}>
                                                {statusLabel(agent.status)}
                                            </span>
                                            {agent.agent_version && (
                                                <span style={{
                                                    fontSize: 11,
                                                    padding: '2px 8px',
                                                    borderRadius: 4,
                                                    background: 'rgba(99,102,241,0.1)',
                                                    color: '#6366f1',
                                                    fontWeight: 500,
                                                }}>
                                                    v{agent.agent_version}
                                                </span>
                                            )}
                                            {agent.pending_update && (
                                                <span style={{
                                                    fontSize: 11,
                                                    padding: '2px 8px',
                                                    borderRadius: 4,
                                                    background: 'rgba(251,191,36,0.15)',
                                                    color: '#f59e0b',
                                                    fontWeight: 500,
                                                }}>
                                                    <i className="bi bi-hourglass-split" style={{marginRight: 3}}/>等待更新
                                                </span>
                                            )}
                                            {isUninstalling && (
                                                <span style={{
                                                    display: 'inline-flex',
                                                    alignItems: 'center',
                                                    fontSize: 11,
                                                    padding: '2px 8px',
                                                    borderRadius: 4,
                                                    background: 'rgba(239,68,68,0.12)',
                                                    color: '#ef4444',
                                                    fontWeight: 600,
                                                }}>
                                                    <i className="bi bi-arrow-repeat" style={{marginRight: 3, animation: 'spin 1s linear infinite'}}/>卸载中...
                                                </span>
                                            )}
                                        </div>
                                         <div style={{display: 'flex', gap: 6}}>
                                            <button
                                                onClick={(e) => openModelModal(e, agent)}
                                                title="配置采集模型"
                                                disabled={isUninstalling}
                                                style={{padding: '6px 10px', background: 'transparent', color: isUninstalling ? 'var(--text-3)' : '#8b5cf6', border: '1px solid ' + (isUninstalling ? 'var(--border)' : 'rgba(139,92,246,0.3)'), borderRadius: 4, cursor: isUninstalling ? 'not-allowed' : 'pointer', fontSize: 12, opacity: isUninstalling ? 0.5 : 1}}
                                            >
                                                <i className="bi bi-database-add"/>
                                            </button>
                                            <button
                                                onClick={(e) => handleUpdateAgent(e, agent)}
                                                title="更新Agent"
                                                disabled={agent.status !== 'online' || isUninstalling}
                                                style={{padding: '6px 10px', background: 'transparent', color: (agent.status === 'online' && !isUninstalling) ? '#3b82f6' : 'var(--text-3)', border: '1px solid ' + (agent.status === 'online' && !isUninstalling ? 'rgba(59,130,246,0.3)' : 'var(--border)'), borderRadius: 4, cursor: (agent.status === 'online' && !isUninstalling) ? 'pointer' : 'not-allowed', fontSize: 12, opacity: (agent.status === 'online' && !isUninstalling) ? 1 : 0.5}}
                                            >
                                                <i className="bi bi-cloud-upload"/>
                                            </button>
                                            <button
                                                onClick={(e) => handleShowLogs(e, agent)}
                                                title="更新日志"
                                                disabled={isUninstalling}
                                                style={{padding: '6px 10px', background: 'transparent', color: 'var(--text-3)', border: '1px solid var(--border)', borderRadius: 4, cursor: isUninstalling ? 'not-allowed' : 'pointer', fontSize: 12, opacity: isUninstalling ? 0.5 : 1}}
                                            >
                                                <i className="bi bi-journal-text"/>
                                            </button>
                                            <button
                                                onClick={(e) => isUninstalling ? handleCancelUninstall(e, agent) : handleUninstallAgent(e, agent)}
                                                title={isUninstalling ? '取消卸载' : '卸载Agent'}
                                                disabled={!isUninstalling && agent.status !== 'online'}
                                                style={{padding: '6px 10px', background: 'transparent', color: isUninstalling ? '#f59e0b' : ((agent.status === 'online') ? '#ef4444' : 'var(--text-3)'), border: '1px solid ' + (isUninstalling ? 'rgba(245,158,11,0.4)' : (agent.status === 'online' ? 'rgba(239,68,68,0.3)' : 'var(--border)')), borderRadius: 4, cursor: (!isUninstalling && agent.status !== 'online') ? 'not-allowed' : 'pointer', fontSize: 12, opacity: (!isUninstalling && agent.status !== 'online') ? 0.5 : 1}}
                                            >
                                                {isUninstalling
                                                    ? <i className="bi bi-arrow-repeat" style={{animation: 'spin 1s linear infinite'}}/>
                                                    : <svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24"><path d="M0 0h24v24H0z" fill="none" /><path fill="currentColor" d="M10 2.25a.75.75 0 0 0-.75.75v.75H5a.75.75 0 0 0 0 1.5h14a.75.75 0 0 0 0-1.5h-4.25V3a.75.75 0 0 0-.75-.75zm0 8.4a.75.75 0 0 1 .75.75v7a.75.75 0 0 1-1.5 0v-7a.75.75 0 0 1 .75-.75m4.75.75a.75.75 0 0 0-1.5 0v7a.75.75 0 0 0 1.5 0z" /><path fill="currentColor" fillRule="evenodd" d="M5.991 7.917a.75.75 0 0 1 .746-.667h10.526a.75.75 0 0 1 .746.667l.2 1.802c.363 3.265.363 6.56 0 9.826l-.02.177a2.85 2.85 0 0 1-2.44 2.51a27 27 0 0 1-7.498 0a2.85 2.85 0 0 1-2.44-2.51l-.02-.177a44.5 44.5 0 0 1 0-9.826zm1.417.833l-.126 1.134a43 43 0 0 0 0 9.495l.02.177a1.35 1.35 0 0 0 1.157 1.191c2.35.329 4.733.329 7.082 0a1.35 1.35 0 0 0 1.157-1.19l.02-.178c.35-3.155.35-6.34 0-9.495l-.126-1.134z" clipRule="evenodd" /></svg>}
                                            </button>
                                            <button
                                                onClick={(e) => handleDeleteAgent(e, agent)}
                                                title="从列表移除(不通知Agent)"
                                                disabled={isUninstalling}
                                                style={{padding: '6px 10px', background: 'transparent', color: 'var(--text-3)', border: '1px solid var(--border)', borderRadius: 4, cursor: isUninstalling ? 'not-allowed' : 'pointer', fontSize: 12, opacity: isUninstalling ? 0.5 : 1}}
                                            >
                                                <i className="bi bi-x-lg"/>
                                            </button>
                                        </div>
                                    </div>
                                    <div style={{display: 'flex', gap: 20, fontSize: 12, color: 'var(--text-3)'}}>
                                        <span>
                                            <i className="bi bi-tag" style={{marginRight: 4}}/>
                                            {agent.os || '-'} / {agent.arch || '-'}
                                        </span>
                                        <span>
                                            <i className="bi bi-code-slash" style={{marginRight: 4}}/>
                                            Agent {agent.agent_version || '-'}
                                        </span>
                                        <span>
                                            <i className="bi bi-fingerprint" style={{marginRight: 4}}/>
                                            {agent.agent_id ? agent.agent_id.slice(0, 16) + '...' : '-'}
                                        </span>
                                        <span>
                                            <i className="bi bi-clock" style={{marginRight: 4}}/>
                                            心跳: {formatTime(agent.last_heartbeat)}
                                        </span>
                                    </div>
                                </div>
                                );
                            })}
                        </div>
                    )}
                    </div>

                    {/* 分页 - 固定底部右边 */}
                    {total > 0 && (
                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 6, padding: '10px 0', borderTop: '1px solid var(--border)', flexShrink: 0, marginLeft: -20, marginRight: -20, marginBottom: -16}}>
                            <span style={{fontSize: 12, color: 'var(--text-3)', marginRight: 4}}>
                                共 {total} 条
                            </span>
                            <select
                                value={perPage}
                                onChange={e => setPerPage(Number(e.target.value) || PAGE_SIZE)}
                                style={{fontSize: 12, padding: '3px 6px', border: '1px solid var(--border)', borderRadius: 4, background: 'var(--surface)', color: 'var(--text-2)', cursor: 'pointer'}}
                            >
                                {[10, 20, 50, 100].map(n => <option key={n} value={n}>{n} 条/页</option>)}
                            </select>
                            {totalPages > 1 && (<>
                            <button
                                onClick={() => setCurrentPage(p => Math.max(1, p - 1))}
                                disabled={currentPage === 1}
                                style={{
                                    padding: '4px 8px',
                                    background: 'transparent',
                                    color: currentPage === 1 ? 'var(--text-3)' : 'var(--text-1)',
                                    border: '1px solid var(--border)',
                                    borderRadius: 4,
                                    cursor: currentPage === 1 ? 'not-allowed' : 'pointer',
                                    fontSize: 12,
                                    opacity: currentPage === 1 ? 0.5 : 1,
                                }}
                            >
                                <i className="bi bi-chevron-left"/>
                            </button>
                            {(() => {
                                // 页码窗口：最多显示 7 个页码，避免大列表渲染出上千个按钮
                                const win = [];
                                const radius = 2;
                                let start = Math.max(1, currentPage - radius);
                                let end = Math.min(totalPages, currentPage + radius);
                                if (start > 1) { win.push(1); if (start > 2) win.push('…'); }
                                for (let p = start; p <= end; p++) win.push(p);
                                if (end < totalPages) { if (end < totalPages - 1) win.push('…'); win.push(totalPages); }
                                return win.map((page, i) => (
                                    page === '…' ? (
                                        <span key={'e' + i} style={{fontSize: 12, color: 'var(--text-3)', minWidth: 20, textAlign: 'center'}}>…</span>
                                    ) : (
                                        <button
                                            key={page}
                                            onClick={() => setCurrentPage(page)}
                                            style={{
                                                padding: '4px 8px',
                                                background: currentPage === page ? 'var(--accent)' : 'transparent',
                                                color: currentPage === page ? '#fff' : 'var(--text-2)',
                                                border: '1px solid ' + (currentPage === page ? 'var(--accent)' : 'var(--border)'),
                                                borderRadius: 4,
                                                cursor: 'pointer',
                                                fontSize: 12,
                                                fontWeight: currentPage === page ? 600 : 400,
                                                minWidth: 28,
                                            }}
                                        >
                                            {page}
                                        </button>
                                    )
                                ));
                            })()}
                            <button
                                onClick={() => setCurrentPage(p => Math.min(totalPages, p + 1))}
                                disabled={currentPage === totalPages}
                                style={{
                                    padding: '4px 8px',
                                    background: 'transparent',
                                    color: currentPage === totalPages ? 'var(--text-3)' : 'var(--text-1)',
                                    border: '1px solid var(--border)',
                                    borderRadius: 4,
                                    cursor: currentPage === totalPages ? 'not-allowed' : 'pointer',
                                    fontSize: 12,
                                    opacity: currentPage === totalPages ? 0.5 : 1,
                                }}
                            >
                                <i className="bi bi-chevron-right"/>
                            </button>
                            <span style={{fontSize: 12, color: 'var(--text-3)', marginLeft: 4}}>
                                {currentPage}/{totalPages}页
                            </span>
                            </>)}
                        </div>
                    )}
                </div>
            </div>

            {/* 安装Agent弹窗 */}
            {showInstallModal && (
                <div style={{position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.4)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}} onClick={() => !installing && (setShowInstallModal(false), setInstallTarget(null), setInstallArch('amd64'), navigate('/agent-management', {replace: true}))}>
                    <div style={{position: 'relative', background: 'var(--surface)', borderRadius: 12, padding: 24, width: 600, maxHeight: '80vh', display: 'flex', flexDirection: 'column'}} onClick={e => e.stopPropagation()}>
                        <button
                            onClick={() => !installing && (setShowInstallModal(false), setInstallTarget(null), setInstallArch('amd64'), navigate('/agent-management', {replace: true}))}
                            disabled={installing}
                            title="关闭"
                            style={{position: 'absolute', top: 14, right: 14, width: 28, height: 28, display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'transparent', border: 'none', borderRadius: 6, cursor: installing ? 'not-allowed' : 'pointer', color: 'var(--text-3)', fontSize: 18, lineHeight: 1}}
                        >
                            <i className="bi bi-x-lg"/>
                        </button>
                        <h3 style={{margin: '0 0 16px', fontSize: 16, fontWeight: 600}}>
                            <i className="bi bi-download" style={{marginRight: 8}}/>安装 Agent
                        </h3>
                        <p style={{fontSize: 13, color: 'var(--text-2)', marginBottom: 16}}>
                            选择目标平台，按照指引安装Agent到目标主机。
                        </p>

                        {/* 平台选择 */}
                        <div style={{display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: 12, marginBottom: 20}}>
                            {[
                                {id: 'linux', name: 'Linux', icon: 'bi bi-terminal', desc: 'CentOS/Ubuntu/Debian'},
                                {id: 'darwin', name: 'macOS', icon: 'bi bi-apple', desc: 'Mac OS X'},
                                {id: 'windows', name: 'Windows', icon: 'bi bi-windows', desc: 'Windows Server'},
                            ].map(p => (
                                <div
                                    key={p.id}
                                    onClick={() => {setInstallTarget(p.id); if (p.id === 'darwin') setInstallArch('arm64'); else setInstallArch('amd64');}}
                                    style={{
                                        padding: '16px',
                                        border: '2px solid ' + (installTarget === p.id ? 'var(--accent)' : 'var(--border)'),
                                        borderRadius: 8,
                                        cursor: 'pointer',
                                        textAlign: 'center',
                                        background: installTarget === p.id ? 'rgba(99,102,241,0.06)' : 'transparent',
                                        transition: 'all 0.2s',
                                    }}
                                >
                                    <i className={p.icon} style={{fontSize: 28, color: installTarget === p.id ? 'var(--accent)' : 'var(--text-3)', marginBottom: 8, display: 'block'}}/>
                                    <div style={{fontSize: 14, fontWeight: 600, marginBottom: 4}}>{p.name}</div>
                                    <div style={{fontSize: 11, color: 'var(--text-3)'}}>{p.desc}</div>
                                </div>
                            ))}
                        </div>

                        {/* 架构选择 */}
                        <div style={{marginBottom: 20}}>
                            <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 8}}>选择目标架构:</div>
                            <div style={{display: 'flex', gap: 8}}>
                                {[{id: 'amd64', name: 'x86_64', desc: 'Intel/AMD'}, {id: 'arm64', name: 'ARM64', desc: 'Apple Silicon / aarch64'}].map(a => (
                                    <div
                                        key={a.id}
                                        onClick={() => setInstallArch(a.id)}
                                        style={{
                                            flex: 1,
                                            padding: '12px 16px',
                                            border: '2px solid ' + (installArch === a.id ? 'var(--accent)' : 'var(--border)'),
                                            borderRadius: 8,
                                            cursor: 'pointer',
                                            textAlign: 'center',
                                            background: installArch === a.id ? 'rgba(99,102,241,0.06)' : 'transparent',
                                            transition: 'all 0.2s',
                                        }}
                                    >
                                        <div style={{fontSize: 14, fontWeight: 600, marginBottom: 2, color: installArch === a.id ? 'var(--accent)' : 'var(--text-1)'}}>{a.name}</div>
                                        <div style={{fontSize: 11, color: 'var(--text-3)'}}>{a.desc}</div>
                                    </div>
                                ))}
                            </div>
                        </div>

                        {/* 可滚动区域：安装命令 + 说明 + 关闭按钮（平台选择保持固定） */}
                        <div style={{overflowY: 'auto', minHeight: 0, flex: 1}}>
                        {/* 打包产物命名（固定，与服务端一致） */}
                        {installTarget && (
                            <div style={{marginBottom: 20}}>
                                <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 8}}>
                                    服务端打包产物名称（Go 交叉编译请用此固定名，产物放入服务端 <code>AGENT_DIR</code> 目录后，前端即可按所选平台分发）:
                                </div>
                                {(() => {
                                    const pkgName = `cmdb-agent-${installTarget}-${installArch}` + (installTarget === 'windows' ? '.exe' : '');
                                    const versionName = pkgName + '.version';
                                    const goCmd = `cd cmdb-server/agent && GOOS=${installTarget} GOARCH=${installArch} go build -ldflags "-X main.version=$(cat VERSION)" -o ${pkgName} ./cmd/agent/ && echo "$(cat VERSION)" > ${versionName}`;
                                    return (
                                        <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                                            <div>
                                                <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>安装包名称（必须与此一致）</div>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <pre style={{flex: 1, margin: 0, padding: '8px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, fontFamily: 'monospace', whiteSpace: 'pre-wrap', wordBreak: 'break-all', color: 'var(--text-1)'}}>
                                                        {pkgName}
                                                    </pre>
                                                    <CopyButton text={pkgName}/>
                                                </div>
                                            </div>
                                            <div>
                                                <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>版本戳文件（内容与 VERSION 一致，用于避免重复编译）</div>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <pre style={{flex: 1, margin: 0, padding: '8px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, fontFamily: 'monospace', whiteSpace: 'pre-wrap', wordBreak: 'break-all', color: 'var(--text-1)'}}>
                                                        {versionName}
                                                    </pre>
                                                    <CopyButton text={versionName}/>
                                                </div>
                                            </div>
                                            <div>
                                                <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>一键生成固定名称的打包命令</div>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <pre style={{flex: 1, margin: 0, padding: '8px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, fontFamily: 'monospace', whiteSpace: 'pre-wrap', wordBreak: 'break-all', color: 'var(--text-1)'}}>
                                                        {goCmd}
                                                    </pre>
                                                    <CopyButton text={goCmd}/>
                                                </div>
                                            </div>
                                        </div>
                                    );
                                })()}
                            </div>
                        )}
                        {/* CMDB 服务地址：Agent 下载/回调用，后端自动获取，跨网段可手选 */}
                        {installTarget && (
                            <div style={{marginBottom: 20}}>
                                <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 8}}>
                                    CMDB 服务地址（Agent 下载与回调使用，须为目标主机可访问的地址）:
                                </div>
                                <div style={{display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap'}}>
                                    <select
                                        value={agentUrlCustom ? '__custom__' : agentBase}
                                        onChange={(e) => applyAgentUrl(e.target.value)}
                                        style={{
                                            flex: agentUrlCustom ? '0 0 auto' : 1,
                                            minWidth: 240,
                                            padding: '8px 10px',
                                            background: 'var(--surface-2)',
                                            border: '1px solid var(--border)',
                                            borderRadius: 6,
                                            color: 'var(--text-1)',
                                            fontSize: 12,
                                            cursor: 'pointer',
                                        }}
                                    >
                                        {agentUrlCandidates.map(c => (
                                            <option key={c.url} value={c.url}>{c.label}：{c.url}</option>
                                        ))}
                                        <option value="__custom__">自定义…</option>
                                    </select>
                                    {agentUrlCustom && (
                                        <>
                                            <input
                                                value={customAgentUrl}
                                                onChange={(e) => applyCustomAgentUrl(e.target.value)}
                                                placeholder="http://<CMDB对外地址>"
                                                style={{
                                                    flex: 1,
                                                    minWidth: 220,
                                                    padding: '8px 10px',
                                                    background: 'var(--surface-2)',
                                                    border: '1px solid var(--border)',
                                                    borderRadius: 6,
                                                    color: 'var(--text-1)',
                                                    fontSize: 12,
                                                    fontFamily: 'monospace',
                                                }}
                                            />
                                            <CopyButton text={agentBase}/>
                                        </>
                                    )}
                                </div>
                                <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 6}}>
                                    地址由后端按当前访问情况自动获取，切换结果只保存在本机浏览器，不需要改服务端配置。
                                </div>
                            </div>
                        )}

                        {/* 安装命令 */}
                        {installTarget && (
                            <div style={{marginBottom: 20}}>
                                <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 8}}>
                                    {installTarget === 'linux' ? '在目标Linux主机执行以下命令:' :
                                     installTarget === 'darwin' ? '在目标Mac主机执行以下命令:' :
                                     '下载Agent包并运行install.bat:'}
                                </div>
                                <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                                    {(installTarget === 'linux' || installTarget === 'darwin' ? [
                                        {cmd: 'mkdir -p ~/cmdb-agent/{configs,scripts} && cd ~/cmdb-agent', desc: '创建Agent目录'},
                                        {cmd: "curl -sSL '" + agentBase + "/api/agents/download?os=" + (installTarget === 'darwin' ? 'darwin' : 'linux') + "&arch=" + installArch + "' -o cmdb-agent", desc: '下载Agent二进制文件'},
                                        {cmd: "curl -sSL '" + agentConfigUrl + "' -o configs/agent.yaml", desc: '下载配置文件（server_url 已自动指向CMDB服务地址）'},
                                        {cmd: 'chmod +x cmdb-agent', desc: '赋予执行权限'},
                                        {cmd: './cmdb-agent -config ./configs/agent.yaml', desc: '启动Agent'},
                                    ] : [
                                        {cmd: 'New-Item -ItemType Directory -Force "$HOME\\cmdb-agent"', desc: '创建Agent目录'},
                                        {cmd: 'New-Item -ItemType Directory -Force "$HOME\\cmdb-agent\\configs","$HOME\\cmdb-agent\\scripts"', desc: '创建Agent配置目录'},
                                        {cmd: "curl -sSL '" + agentBase + "/api/agents/download?os=windows&arch=" + installArch + "' -o $HOME\\cmdb-agent\\cmdb-agent.exe", desc: '下载Agent二进制文件'},
                                        {cmd: "curl -sSL '" + agentConfigUrl + "' -o $HOME\\cmdb-agent\\configs\\agent.yaml", desc: '下载配置文件（server_url 已自动指向CMDB服务地址）'},
                                        {cmd: '.\\cmdb-agent.exe -config $HOME\\cmdb-agent\\configs\\agent.yaml', desc: '启动Agent'},
                                    ]).map((item, idx) => (
                                        <div key={idx} style={{position: 'relative'}}>
                                            <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>
                                                {idx + 1}. {item.desc}
                                            </div>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                <pre style={{
                                                    flex: 1,
                                                    margin: 0,
                                                    padding: '8px 12px',
                                                    background: 'var(--surface-2)',
                                                    border: '1px solid var(--border)',
                                                    borderRadius: 6,
                                                    fontSize: 12,
                                                    fontFamily: 'monospace',
                                                    whiteSpace: 'pre-wrap',
                                                    wordBreak: 'break-all',
                                                    color: 'var(--text-1)',
                                                }}>
                                                    {item.cmd}
                                                </pre>
                                                <CopyButton text={item.cmd}/>
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            </div>
                        )}

                        {/* 安装步骤说明 */}
                        <div style={{background: 'var(--surface-2)', borderRadius: 8, padding: 14, marginBottom: 16}}>
                            <div style={{fontSize: 13, fontWeight: 600, marginBottom: 8}}>安装说明</div>
                            <ol style={{margin: 0, paddingLeft: 18, fontSize: 12, color: 'var(--text-2)', lineHeight: 1.8}}>
                                <li>在目标主机下载Agent二进制文件和配置文件</li>
                                <li>按上方命令下载二进制与 <code>configs/agent.yaml</code>，其中 <code>server_url</code> 由服务端自动回填为所选的 CMDB 服务地址，无需手工修改</li>
                                <li>启动Agent，Agent会自动注册到CMDB平台</li>
                                <li>Agent启动后会定时上报心跳和系统指标数据</li>
                            </ol>
                        </div>

                        <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8}}>
                            <button
                                onClick={() => {setShowInstallModal(false); setInstallTarget(null); setInstallArch('amd64'); navigate('/agent-management', {replace: true});}}
                                disabled={installing}
                                style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13}}
                            >
                                关闭
                            </button>
                        </div>
                        </div>
                    </div>
                </div>
            )}

            {/* 安装包手动上传/下载弹窗 */}
            {showManualModal && (
                <div style={{position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.4)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}} onClick={() => !uploading && setShowManualModal(false)}>
                    <div style={{position: 'relative', background: 'var(--surface)', borderRadius: 12, padding: 24, width: 1080, maxWidth: '96vw', maxHeight: '80vh', display: 'flex', flexDirection: 'column'}} onClick={e => e.stopPropagation()}>
                        <button
                            onClick={() => !uploading && setShowManualModal(false)}
                            disabled={uploading}
                            title="关闭"
                            style={{position: 'absolute', top: 14, right: 14, width: 28, height: 28, display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'transparent', border: 'none', borderRadius: 6, cursor: uploading ? 'not-allowed' : 'pointer', color: 'var(--text-3)', fontSize: 18, lineHeight: 1}}
                        >
                            <i className="bi bi-x-lg"/>
                        </button>
                        <h3 style={{margin: '0 0 16px', fontSize: 16, fontWeight: 600}}>
                            <i className="bi bi-box-seam" style={{marginRight: 8}}/>安装包上传 / 下载
                            {dist && <span style={{marginLeft: 12, fontSize: 12, fontWeight: 400, color: 'var(--text-3)'}}>服务端当前版本 v{dist.latest_version}</span>}
                        </h3>
                        <p style={{fontSize: 13, color: 'var(--text-2)', marginBottom: 16, marginTop: 0}}>
                            本地打包好 Agent 安装包后可手动上传到服务端；安装主机时也可在此下载现成安装包离线部署。
                        </p>

                        <div style={{overflowY: 'auto', minHeight: 0, flex: 1}}>
                            <div style={{display: 'flex', alignItems: 'center', gap: 8, background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, padding: '8px 10px', marginBottom: 10}}>
                                <span style={{fontSize: 11, color: 'var(--text-3)', flexShrink: 0}}>
                                    <i className="bi bi-terminal" style={{marginRight: 6}}/>【步骤1】部署目录初始化:
                                </span>
                                <code style={{fontSize: 11, fontFamily: 'monospace', color: 'var(--text-1)', flex: 1, minWidth: 0, overflowX: 'auto', whiteSpace: 'nowrap'}}>{agentInitCmd}</code>
                                <CopyButton text={agentInitCmd}/>
                            </div>
                            {/* 安装包列表 */}
                            <div style={{marginBottom: 8}}>
                                <div style={{display: 'flex', alignItems: 'center', marginBottom: 10}}>
                                    <div style={{fontSize: 13, fontWeight: 600}}>
                                        <i className="bi bi-download" style={{marginRight: 6}}/>服务端安装包列表
                                    </div>
                                </div>
                                <div style={{display: 'flex', alignItems: 'center', gap: 8, background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, padding: '8px 10px', marginBottom: 10}}>
                                <span style={{fontSize: 11, color: 'var(--text-3)', flexShrink: 0}}>
                                    <i className="bi bi-terminal" style={{marginRight: 6}}/>【步骤2】下载安装包，点击下方的复制按钮，到目标机器上执行
                                </span>
                                </div>
                                {dist && (dist.platforms || []).length > 0 ? (
                                    <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 12}}>
                                        <thead>
                                            <tr style={{background: 'var(--surface)', color: 'var(--text-3)'}}>
                                                {['安装包', '平台', '版本', '大小', '状态', '下载命令', '操作'].map(h => (
                                                    <th key={h} style={{textAlign: 'left', padding: '8px 10px', fontWeight: 500, borderBottom: '1px solid var(--border)'}}>{h}</th>
                                                ))}
                                            </tr>
                                        </thead>
                                        <tbody>
                                            {[...(dist.platforms || [])].sort((a, b) => (a.os + a.arch).localeCompare(b.os + b.arch)).map(p => {
                                                const latest = p.version && p.version === dist.latest_version;
                                                return (
                                                    <tr key={`${p.os}-${p.arch}`}>
                                                        <td style={{padding: '8px 10px', borderBottom: '1px solid var(--border)', fontFamily: 'monospace', wordBreak: 'break-all'}}>{manualPkgName(p.os, p.arch)}</td>
                                                        <td style={{padding: '8px 10px', borderBottom: '1px solid var(--border)'}}>{({linux: 'Linux', darwin: 'macOS', windows: 'Windows'})[p.os] || p.os} ({p.arch})</td>
                                                        <td style={{padding: '8px 10px', borderBottom: '1px solid var(--border)'}}>v{p.version || '-'}</td>
                                                        <td style={{padding: '8px 10px', borderBottom: '1px solid var(--border)', color: 'var(--text-3)'}}>{Math.round((p.size || 0) / 1024 / 1024)} MB</td>
                                                        <td style={{padding: '8px 10px', borderBottom: '1px solid var(--border)'}}>
                                                            <span style={{padding: '1px 8px', borderRadius: 999, fontSize: 11, background: latest ? 'rgba(16,185,129,0.12)' : 'rgba(245,158,11,0.12)', color: latest ? '#10b981' : '#f59e0b'}}>
                                                                {latest ? '当前版本' : (p.version ? '非最新' : '版本未知')}
                                                            </span>
                                                        </td>
                                                        <td style={{padding: '8px 10px', borderBottom: '1px solid var(--border)'}}>
                                                            <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                                <code style={{fontSize: 11, color: 'var(--accent)', flex: 1, minWidth: 0, maxWidth: 320, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', display: 'block', lineHeight: 1.4}} title={manualDownloadCmd(p.os, p.arch)}>{manualDownloadCmd(p.os, p.arch)}</code>
                                                                <CopyButton text={manualDownloadCmd(p.os, p.arch)}/>
                                                            </div>
                                                        </td>
                                                         <td style={{padding: '8px 10px', borderBottom: '1px solid var(--border)'}}>
                                                            <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                                <button
                                                                    onClick={() => downloadManualBinary(p.os, p.arch)}
                                                                    title="下载"
                                                                    style={{display: 'inline-flex', alignItems: 'center', justifyContent: 'center', padding: '5px 8px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 5, cursor: 'pointer', fontSize: 14, lineHeight: 1}}
                                                                >
                                                                    <svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24"><path d="M0 0h24v24H0z" fill="none" /><path fill="currentColor" fillRule="evenodd" d="M5 16.25a.75.75 0 0 1 .75.75v2c0 .138.112.25.25.25h12a.25.25 0 0 0 .25-.25v-2a.75.75 0 0 1 1.5 0v2A1.75 1.75 0 0 1 18 20.75H6A1.75 1.75 0 0 1 4.25 19v-2a.75.75 0 0 1 .75-.75" clipRule="evenodd" /><path fill="currentColor" d="M10.738 3.75a.99.99 0 0 0-.988.906a37 37 0 0 0-.082 5.27q-.37.02-.74.047l-1.49.109a.76.76 0 0 0-.585 1.167a15.6 15.6 0 0 0 4.032 4.258l.597.429a.89.89 0 0 0 1.036 0l.597-.429a15.6 15.6 0 0 0 4.032-4.258a.76.76 0 0 0-.585-1.167l-1.49-.109a42 42 0 0 0-.74-.047a37 37 0 0 0-.081-5.27a.99.99 0 0 0-.989-.906z" /></svg>
                                                                </button>
                                                                <button
                                                                    onClick={() => handleDeleteBinary(p.os, p.arch)}
                                                                    disabled={deletingBinary === `${p.os}-${p.arch}`}
                                                                    title="删除"
                                                                    style={{display: 'inline-flex', alignItems: 'center', justifyContent: 'center', padding: '5px 8px', background: 'transparent', color: '#ef4444', border: '1px solid rgba(239,68,68,0.3)', borderRadius: 5, cursor: deletingBinary === `${p.os}-${p.arch}` ? 'not-allowed' : 'pointer', fontSize: 14, lineHeight: 1, opacity: deletingBinary === `${p.os}-${p.arch}` ? 0.6 : 1}}
                                                                >
                                                                    <svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24"><path d="M0 0h24v24H0z" fill="none" /><g fill="currentColor" fillRule="evenodd" clipRule="evenodd"><path d="M5.25 6.91A.75.75 0 0 1 6 6.16h12a.75.75 0 0 1 0 1.5H6a.75.75 0 0 1-.75-.75" /><path d="M11.333 4.75c-.69 0-1.25.56-1.25 1.25v.91h-1.5V6a2.75 2.75 0 0 1 2.75-2.75h1.334A2.75 2.75 0 0 1 15.417 6v.91h-1.5V6c0-.69-.56-1.25-1.25-1.25zM6 6.91L8 20h8l2-13.09zm6.5 3.636a.5.5 0 1 0-1 0v5.818a.5.5 0 1 0 1 0zm-3.224-.5a.476.476 0 0 1 .55.423l.666 5.818a.525.525 0 0 1-.435.576a.477.477 0 0 1-.549-.423l-.667-5.818a.525.525 0 0 1 .435-.575m5.883.576a.525.525 0 0 0-.435-.575a.476.476 0 0 0-.55.422l-.666 5.818a.525.525 0 0 0 .435.576a.476.476 0 0 0 .549-.423z" /></g></svg>
                                                                </button>
                                                            </div>
                                                        </td>
                                                    </tr>
                                                );
                                            })}
                                        </tbody>
                                    </table>
                                ) : (
                                    <div style={{fontSize: 12, color: 'var(--text-3)', padding: '14px 0', textAlign: 'center'}}>
                                        {dist && !dist.can_build
                                            ? '暂无已打包的安装包，且服务端无法在线编译，请在下方上传预编译包'
                                            : '暂无已打包的安装包，下载时服务端将自动在线编译，也可在下方上传预编译包'}
                                    </div>
                                )}
                                {dist && (dist.platforms || []).length > 0 && !dist.can_build && (
                                    <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 8}}>
                                        <i className="bi bi-info-circle" style={{marginRight: 6}}/>列表外的平台无法直接下载（服务端无 Go 工具链），可通过下方上传补充。
                                    </div>
                                )}
                            </div>

                            <div style={{display: 'flex', alignItems: 'center', gap: 8, background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, padding: '8px 10px', marginBottom: 10}}>
                                <span style={{fontSize: 11, color: 'var(--text-3)', flexShrink: 0}}>
                                    <i className="bi bi-terminal" style={{marginRight: 6}}/>【步骤3】启动Agent，后台启动可使用【nohup ./cmdb-agent &】：
                                </span>
                                <code style={{fontSize: 11, fontFamily: 'monospace', color: 'var(--text-1)', flex: 1, minWidth: 0, overflowX: 'auto', whiteSpace: 'nowrap'}}>{agentStart}</code>
                                <CopyButton text={agentStart}/>
                            </div>

                            <div style={{borderTop: '1px dashed var(--border)', margin: '16px 0'}}/>

                            {/* 检测到未完成的分片上传（刷新/关页后可在此续传） */}
                            {resumeSessions.length > 0 && !uploading && (
                                <div style={{background: 'rgba(245,158,11,0.08)', border: '1px solid rgba(245,158,11,0.35)', borderRadius: 8, padding: '10px 12px', marginBottom: 12}}>
                                    <div style={{fontSize: 12, fontWeight: 600, color: 'var(--text-2)', marginBottom: 6}}>
                                        <i className="bi bi-arrow-repeat" style={{marginRight: 6, color: '#f59e0b'}}/>检测到未完成的上传，可继续或放弃
                                    </div>
                                    {resumeSessions.map(s => (
                                        <div key={s.upload_id} style={{display: 'flex', alignItems: 'center', gap: 8, fontSize: 12, padding: '4px 0', flexWrap: 'wrap'}}>
                                            <i className="bi bi-file-earmark-binary" style={{color: 'var(--accent)'}}/>
                                            <span style={{fontFamily: 'monospace', wordBreak: 'break-all', flex: 1, minWidth: 120}}>{s.fileName}</span>
                                            <span style={{color: 'var(--text-3)'}}>{s.os}/{s.arch} · {Math.round((s.fileSize || 0) / 1024 / 1024 * 10) / 10} MB</span>
                                            <button onClick={() => handleResumeUpload(s)}
                                                style={{padding: '4px 10px', background: 'var(--accent)', color: '#fff', border: 'none', borderRadius: 5, cursor: 'pointer', fontSize: 12}}>继续上传</button>
                                            <button onClick={() => handleDiscardResume(s)}
                                                style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-3)', border: '1px solid var(--border)', borderRadius: 5, cursor: 'pointer', fontSize: 12}}>放弃</button>
                                        </div>
                                    ))}
                                </div>
                            )}

                            {/* 上传区 */}
                            <div style={{fontSize: 13, fontWeight: 600, marginBottom: 8}}>
                                <i className="bi bi-cloud-upload" style={{marginRight: 6}}/>上传本地预打包二进制
                            </div>
                            <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 8}}>
                                将本地打包好的二进制文件拖入下方区域（或点击选择），文件名形如 <code>cmdb-agent-linux-amd64</code> 可自动识别平台；上传成功后安装下载与 Agent 自动更新即使用该产物。
                            </div>
                            <div
                                onClick={() => uploadFileRef.current && uploadFileRef.current.click()}
                                onDragOver={e => {e.preventDefault(); e.stopPropagation(); if (!dragOver) setDragOver(true);}}
                                onDragLeave={e => {e.preventDefault(); e.stopPropagation(); setDragOver(false);}}
                                onDrop={e => {
                                    e.preventDefault(); e.stopPropagation(); setDragOver(false);
                                    const f = e.dataTransfer.files && e.dataTransfer.files[0];
                                    if (f) pickUploadFile(f);
                                }}
                                style={{
                                    border: '2px dashed ' + (dragOver ? 'var(--accent)' : 'var(--border)'),
                                    borderRadius: 8,
                                    padding: '18px 12px',
                                    textAlign: 'center',
                                    cursor: 'pointer',
                                    background: dragOver ? 'rgba(99,102,241,0.06)' : 'var(--surface)',
                                    transition: 'all 0.15s',
                                }}
                            >
                                {uploadFile ? (
                                    <div style={{fontSize: 12, color: 'var(--text-1)', display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 8, flexWrap: 'wrap'}}>
                                        <i className="bi bi-file-earmark-binary" style={{color: 'var(--accent)', fontSize: 16}}/>
                                        <span style={{fontFamily: 'monospace', wordBreak: 'break-all'}}>{uploadFile.name}</span>
                                        <span style={{color: 'var(--text-3)'}}>({Math.round(uploadFile.size / 1024 / 1024 * 10) / 10} MB)</span>
                                        <span
                                            onClick={e => {e.stopPropagation(); clearUploadFile();}}
                                            title="移除文件"
                                            style={{color: '#ef4444', cursor: 'pointer', padding: '0 4px', fontWeight: 600}}
                                        >×</span>
                                    </div>
                                ) : (
                                    <div style={{fontSize: 12, color: 'var(--text-3)'}}>
                                        <i className="bi bi-inbox" style={{fontSize: 20, display: 'block', marginBottom: 4, color: dragOver ? 'var(--accent)' : 'var(--text-3)'}}/>
                                        将文件拖入此处，或点击选择文件
                                    </div>
                                )}
                            </div>
                            <input
                                ref={uploadFileRef}
                                type="file"
                                onChange={onUploadFileChange}
                                style={{display: 'none'}}
                            />
                            <div style={{display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap', marginTop: 8}}>
                                <span style={{display: 'inline-flex', alignItems: 'center', gap: 6}}>
                                    <i className="bi bi-laptop" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                    <select value={uploadOS} onChange={e => setUploadOS(e.target.value)}
                                        style={{padding: '6px 8px', fontSize: 12, borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--text-1)', cursor: 'pointer', minWidth: 140, outline: 'none', height: 30, boxSizing: 'border-box', lineHeight: '16px'}}>
                                        <option value="">平台自动识别</option>
                                        <option value="linux">linux</option>
                                        <option value="darwin">darwin (macOS)</option>
                                        <option value="windows">windows</option>
                                    </select>
                                </span>
                                <span style={{display: 'inline-flex', alignItems: 'center', gap: 6}}>
                                    <i className="bi bi-cpu" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                    <select value={uploadArch} onChange={e => setUploadArch(e.target.value)}
                                        style={{padding: '6px 8px', fontSize: 12, borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--text-1)', cursor: 'pointer', minWidth: 140, outline: 'none', height: 30, boxSizing: 'border-box', lineHeight: '16px'}}>
                                        <option value="">架构自动识别</option>
                                        <option value="amd64">amd64</option>
                                        <option value="arm64">arm64</option>
                                        <option value="386">386</option>
                                    </select>
                                </span>
                                <input
                                    placeholder="版本号: 0.0.0 格式（可选，缺省沿用当前 VERSION）"
                                    value={uploadVersion}
                                    onChange={e => setUploadVersion(e.target.value)}
                                    style={{padding: '6px 8px', fontSize: 12, borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--text-1)', width: 200, height: 30, boxSizing: 'border-box', lineHeight: '16px'}}
                                />
                            </div>
                        </div>

                        {uploading && uploadProgress && (
                            <div style={{marginTop: 12}}>
                                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', fontSize: 12, color: 'var(--text-3)', marginBottom: 4}}>
                                    <span><i className="bi bi-arrow-repeat" style={{marginRight: 6, animation: 'spin 1s linear infinite'}}/>上传中 {uploadProgress.pct}%</span>
                                    <span>{(uploadProgress.done / 1024 / 1024).toFixed(1)} / {(uploadProgress.total / 1024 / 1024).toFixed(1)} MB</span>
                                </div>
                                <div style={{height: 6, borderRadius: 999, background: 'var(--surface-2)', overflow: 'hidden'}}>
                                    <div style={{height: '100%', width: uploadProgress.pct + '%', background: 'var(--accent)', transition: 'width 0.2s'}}/>
                                </div>
                                <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 6}}>
                                    <i className="bi bi-info-circle" style={{marginRight: 4}}/>刷新或关闭页面不会丢失进度，重新打开本弹窗即可从断点继续。
                                </div>
                            </div>
                        )}

                        <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8, marginTop: 16}}>
                            <button
                                onClick={() => setShowManualModal(false)}
                                disabled={uploading}
                                style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: uploading ? 'not-allowed' : 'pointer', fontSize: 13, opacity: uploading ? 0.5 : 1}}
                            >
                                关闭
                            </button>
                            {uploading && (
                                <button
                                    onClick={handleCancelUpload}
                                    style={{padding: '8px 16px', background: 'transparent', color: '#ef4444', border: '1px solid rgba(239,68,68,0.4)', borderRadius: 6, cursor: 'pointer', fontSize: 13}}
                                >
                                    <i className="bi bi-pause-circle" style={{marginRight: 6}}/>中断
                                </button>
                            )}
                            <button
                                onClick={handleUploadBinary}
                                disabled={uploading}
                                style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: uploading ? 'not-allowed' : 'pointer', fontSize: 13, opacity: uploading ? 0.5 : 1}}
                            >
                                <i className="bi bi-cloud-upload" style={{marginRight: 6}}/>{uploading ? '上传中...' : '上传'}
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {/* 配置采集模型弹窗 */}
            {showModelModal && (
                <div style={{position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.4)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}} onClick={() => !savingScript && (setShowModelModal(false), setScriptEditor(null))}>
                    <div style={{position: 'relative', background: 'var(--surface)', borderRadius: 12, padding: 24, width: 900, maxWidth: '94vw', height: '80vh', display: 'flex', flexDirection: 'column'}} onClick={e => e.stopPropagation()}>
                        <button
                            onClick={() => !savingScript && (setShowModelModal(false), setScriptEditor(null))}
                            disabled={savingScript}
                            title="关闭"
                            style={{position: 'absolute', top: 14, right: 14, width: 28, height: 28, display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'transparent', border: 'none', borderRadius: 6, cursor: savingScript ? 'not-allowed' : 'pointer', color: 'var(--text-3)', fontSize: 18, lineHeight: 1}}
                        >
                            <i className="bi bi-x-lg"/>
                        </button>
                        <h3 style={{margin: '0 0 4px', fontSize: 16, fontWeight: 600, paddingRight: 32}}>
                            <i className="bi bi-database-add" style={{marginRight: 8, color: '#8b5cf6'}}/>配置采集模型 - {modelAgent?.hostname || modelAgent?.agent_id}
                        </h3>
                        <p style={{margin: '0 0 16px', fontSize: 12, color: 'var(--text-3)'}}>
                            选择模型后会自动生成采集脚本模板（已初始化模型字段），编辑并保存后，Agent 会在下次心跳把脚本写入其 <code>models</code> 目录并自动开始采集入库。
                        </p>

                        {loadingModels ? (
                            <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                <i className="bi bi-arrow-clockwise" style={{fontSize: 20, animation: 'spin 1s linear infinite'}}/>
                                <div style={{marginTop: 8}}>加载中...</div>
                            </div>
                        ) : (
                            <div style={{display: 'flex', gap: 16, flex: 1, minHeight: 0}}>
                                {/* 左：已配置脚本 + 新增 */}
                                <div style={{width: 260, flexShrink: 0, display: 'flex', flexDirection: 'column', borderRight: '1px solid var(--border)', paddingRight: 14}}>
                                    <div style={{fontSize: 12, fontWeight: 600, color: 'var(--text-2)', marginBottom: 8}}>已配置脚本 ({modelScripts.length})</div>
                                    <div style={{display: 'flex', flexDirection: 'column', gap: 6, overflowY: 'auto', flex: 1, minHeight: 0, marginBottom: 12}}>
                                        {modelScripts.length === 0 && <div style={{fontSize: 12, color: 'var(--text-3)'}}>暂无，选择右侧模型新增</div>}
                                        {modelScripts.map(s => (
                                            <div key={s.id || s.script_name} onClick={() => editExistingScript(s)} style={{
                                                padding: '8px 10px', borderRadius: 6, cursor: 'pointer',
                                                border: '1px solid ' + (scriptEditor?.script_name === s.script_name ? 'var(--accent)' : 'var(--border)'),
                                                background: scriptEditor?.script_name === s.script_name ? 'rgba(99,102,241,0.06)' : 'var(--surface-2)',
                                            }}>
                                                <div style={{fontSize: 12, fontWeight: 600, wordBreak: 'break-all'}}>{s.script_name}</div>
                                                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginTop: 4}}>
                                                    <span style={{fontSize: 11, color: 'var(--text-3)'}}>{s.model_name || s.model_id}</span>
                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 4, background: s.synced ? 'rgba(16,185,129,0.12)' : 'rgba(245,158,11,0.12)', color: s.synced ? '#10b981' : '#f59e0b'}}>
                                                        {s.synced ? '已下发' : '待同步'}
                                                    </span>
                                                </div>
                                                <div style={{marginTop: 6, display: 'flex', gap: 6}}>
                                                    <button onClick={(e) => {e.stopPropagation(); deleteScript(s);}} style={{padding: '2px 8px', fontSize: 11, background: 'transparent', color: '#ef4444', border: '1px solid rgba(239,68,68,0.3)', borderRadius: 4, cursor: 'pointer'}}>删除</button>
                                                </div>
                                            </div>
                                        ))}
                                    </div>
                                </div>

                                {/* 右：模型选择 + 脚本编辑 */}
                                <div style={{flex: 1, display: 'flex', flexDirection: 'column', minWidth: 0}}>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 10}}>
                                        <span style={{fontSize: 12, color: 'var(--text-2)', flexShrink: 0}}>选择模型:</span>
                                        <ModelPicker
                                            models={collectibleModels}
                                            value={scriptEditor?.model_definition_id || ''}
                                            onChange={onModelSelect}
                                        />
                                    </div>

                                    {!scriptEditor ? (
                                        <div style={{flex: 1, display: 'flex', alignItems: 'center', justifyContent: 'center', border: '1px dashed var(--border)', borderRadius: 8, color: 'var(--text-3)', fontSize: 13}}>
                                            选择或点击左侧脚本以编辑采集内容
                                        </div>
                                    ) : (
                                        <>
                                            <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 6}}>
                                                脚本文件：<code>{scriptEditor.script_name}</code>
                                            </div>
                                            <textarea
                                                value={scriptEditor.content}
                                                onChange={e => setScriptEditor(prev => ({...prev, content: e.target.value}))}
                                                spellCheck={false}
                                                style={{flex: 1, minHeight: 320, resize: 'none', padding: 12, fontFamily: 'monospace', fontSize: 12, lineHeight: 1.5, border: '1px solid var(--border)', borderRadius: 8, background: 'var(--surface-2)', color: 'var(--text-1)', whiteSpace: 'pre', overflow: 'auto'}}
                                            />
                                        </>
                                    )}
                                </div>
                            </div>
                        )}

                        <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8, marginTop: 16, flexShrink: 0}}>
                            <button onClick={() => {setShowModelModal(false); setScriptEditor(null);}}
                                    style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13}}>关闭</button>
                            {scriptEditor && (
                                <button onClick={saveScript} disabled={savingScript}
                                        style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: savingScript ? 'not-allowed' : 'pointer', fontSize: 13, opacity: savingScript ? 0.7 : 1}}>
                                    <i className={`bi ${savingScript ? 'bi-hourglass-split' : 'bi-save'}`} style={{marginRight: 6}}/>{savingScript ? '保存中...' : '保存脚本'}
                                </button>
                            )}
                        </div>
                    </div>
                </div>
            )}

            {/* 卸载日志弹窗（全局） */}
            {showUninstallLogsModal && (
                <div style={{position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.4)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}} onClick={() => setShowUninstallLogsModal(false)}>
                    <div style={{position: 'relative', background: 'var(--surface)', borderRadius: 12, padding: 24, width: 720, maxWidth: '94vw', height: 560, display: 'flex', flexDirection: 'column'}} onClick={e => e.stopPropagation()}>
                        <button
                            onClick={() => setShowUninstallLogsModal(false)}
                            title="关闭"
                            style={{position: 'absolute', top: 14, right: 14, width: 28, height: 28, display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'transparent', border: 'none', borderRadius: 6, cursor: 'pointer', color: 'var(--text-3)', fontSize: 16, lineHeight: 1}}
                        >
                            <i className="bi bi-x-lg"/>
                        </button>
                        <h3 style={{margin: '0 0 16px', fontSize: 16, fontWeight: 600, flexShrink: 0, paddingRight: 32}}>
                            <i className="bi bi-arrow-down-circle" style={{marginRight: 8}}/>卸载日志
                            {uninstallLogTotal > 0 && <span style={{marginLeft: 8, fontSize: 12, fontWeight: 400, color: 'var(--text-3)'}}>共 {uninstallLogTotal} 条</span>}
                        </h3>
                        {loadingUninstallLogs ? (
                            <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)', flex: 1}}>
                                <i className="bi bi-arrow-clockwise" style={{fontSize: 20, animation: 'spin 1s linear infinite'}}/>
                                <div style={{marginTop: 8}}>加载中...</div>
                            </div>
                        ) : uninstallLogs.length === 0 ? (
                            <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)', flex: 1}}>
                                <i className="bi bi-journal" style={{fontSize: 32, opacity: 0.3}}/>
                                <div style={{marginTop: 8}}>暂无卸载记录</div>
                            </div>
                        ) : (
                            <div style={{display: 'flex', flexDirection: 'column', gap: 10, flex: 1, overflowY: 'auto', paddingRight: 4}}>
                                {uninstallLogs.map((log) => (
                                    <div key={log.id} style={{
                                        background: 'var(--surface-2)',
                                        border: '1px solid var(--border)',
                                        borderRadius: 8,
                                        padding: '12px 14px',
                                    }}>
                                        <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6}}>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8, minWidth: 0}}>
                                                <span style={{
                                                    fontSize: 11,
                                                    padding: '2px 8px',
                                                    borderRadius: 4,
                                                    background: log.status === 'completed' ? 'rgba(16,185,129,0.1)' :
                                                               log.status === 'failed' ? 'rgba(239,68,68,0.1)' :
                                                               log.status === 'triggered' ? 'rgba(59,130,246,0.1)' : 'rgba(245,158,11,0.1)',
                                                    color: log.status === 'completed' ? '#10b981' :
                                                           log.status === 'failed' ? '#ef4444' :
                                                           log.status === 'triggered' ? '#3b82f6' : '#f59e0b',
                                                    fontWeight: 500,
                                                    flexShrink: 0,
                                                }}>
                                                    {log.status === 'completed' ? '卸载成功' :
                                                     log.status === 'failed' ? '卸载失败' :
                                                     log.status === 'triggered' ? '指令已下发' : '等待中'}
                                                </span>
                                                <span style={{fontSize: 13, fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                                    {log.hostname || log.agent_id || '-'}
                                                </span>
                                                <span style={{fontSize: 11, color: 'var(--text-3)', flexShrink: 0}}>
                                                    {log.trigger_type === 'batch' ? '批量卸载' : '手动卸载'}
                                                </span>
                                            </div>
                                            <span style={{fontSize: 11, color: 'var(--text-3)', flexShrink: 0}}>
                                                {new Date(log.created_at).toLocaleString('zh-CN')}
                                            </span>
                                        </div>
                                        {log.message && (
                                            <div style={{fontSize: 12, color: 'var(--text-2)', marginTop: 4, wordBreak: 'break-all'}}>
                                                {log.message}
                                            </div>
                                        )}
                                    </div>
                                ))}
                            </div>
                        )}
                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginTop: 16}}>
                            {uninstallLogs.length > 0 ? (
                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                    <select value={uninstallLogPageSize} onChange={e => { const newSize = Number(e.target.value); setUninstallLogPageSize(newSize); fetchUninstallLogs(1, false, newSize); }}
                                            style={{fontSize: 12, padding: '6px 12px', height: 32, border: '1px solid var(--border)', borderRadius: 6, background: 'var(--surface)', color: 'var(--text-2)', cursor: 'pointer', lineHeight: 'normal', boxSizing: 'border-box'}}>
                                        <option value={10}>10条/页</option>
                                        <option value={20}>20条/页</option>
                                        <option value={50}>50条/页</option>
                                    </select>
                                    <button onClick={() => fetchUninstallLogs(uninstallLogPage - 1, false)}
                                            disabled={uninstallLogPage <= 1 || paginationLoading}
                                            style={{padding: '6px 12px', height: 32, background: 'transparent', color: uninstallLogPage <= 1 || paginationLoading ? 'var(--text-3)' : 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: uninstallLogPage <= 1 || paginationLoading ? 'not-allowed' : 'pointer', fontSize: 12, lineHeight: 'normal', boxSizing: 'border-box'}}>上一页</button>
                                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                        {paginationLoading ? '加载中...' : `${uninstallLogPage} / ${Math.ceil(uninstallLogTotal / uninstallLogPageSize) || 1}`}
                                    </span>
                                    <button onClick={() => fetchUninstallLogs(uninstallLogPage + 1, false)}
                                            disabled={uninstallLogPage >= Math.ceil(uninstallLogTotal / uninstallLogPageSize) || paginationLoading}
                                            style={{padding: '6px 12px', height: 32, background: 'transparent', color: uninstallLogPage >= Math.ceil(uninstallLogTotal / uninstallLogPageSize) || paginationLoading ? 'var(--text-3)' : 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: uninstallLogPage >= Math.ceil(uninstallLogTotal / uninstallLogPageSize) || paginationLoading ? 'not-allowed' : 'pointer', fontSize: 12, lineHeight: 'normal', boxSizing: 'border-box'}}>下一页</button>
                                </div>
                            ) : <div/>}
                            <button onClick={() => setShowUninstallLogsModal(false)}
                                    style={{padding: '6px 12px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 12, lineHeight: 'normal', boxSizing: 'border-box'}}>关闭</button>
                        </div>
                    </div>
                </div>
            )}

            {/* 更新日志弹窗 */}
            {showLogModal && (
                <div style={{position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.4)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}} onClick={() => setShowLogModal(false)}>
                    <div style={{background: 'var(--surface)', borderRadius: 12, padding: 24, width: 600, height: 520, display: 'flex', flexDirection: 'column'}} onClick={e => e.stopPropagation()}>
                        <h3 style={{margin: '0 0 16px', fontSize: 16, fontWeight: 600, flexShrink: 0}}>
                            <i className="bi bi-journal-text" style={{marginRight: 8}}/>更新日志 - {logAgent?.hostname || logAgent?.agent_id}
                        </h3>
                        {loadingLogs ? (
                            <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)', flex: 1}}>
                                <i className="bi bi-arrow-clockwise" style={{fontSize: 20, animation: 'spin 1s linear infinite'}}/>
                                <div style={{marginTop: 8}}>加载中...</div>
                            </div>
                        ) : updateLogs.length === 0 ? (
                            <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)', flex: 1}}>
                                <i className="bi bi-journal" style={{fontSize: 32, opacity: 0.3}}/>
                                <div style={{marginTop: 8}}>暂无更新记录</div>
                            </div>
                        ) : (
                            <div style={{display: 'flex', flexDirection: 'column', gap: 10, flex: 1, overflowY: 'auto', paddingRight: 4}}>
                                {updateLogs.map((log) => (
                                    <div key={log.id} style={{
                                        background: 'var(--surface-2)',
                                        border: '1px solid var(--border)',
                                        borderRadius: 8,
                                        padding: '12px 14px',
                                    }}>
                                        <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6}}>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                <span style={{
                                                    fontSize: 11,
                                                    padding: '2px 8px',
                                                    borderRadius: 4,
                                                    background: log.status === 'completed' ? 'rgba(16,185,129,0.1)' :
                                                               log.status === 'failed' ? 'rgba(239,68,68,0.1)' :
                                                               log.status === 'triggered' ? 'rgba(59,130,246,0.1)' : 'rgba(245,158,11,0.1)',
                                                    color: log.status === 'completed' ? '#10b981' :
                                                           log.status === 'failed' ? '#ef4444' :
                                                           log.status === 'triggered' ? '#3b82f6' : '#f59e0b',
                                                    fontWeight: 500,
                                                }}>
                                                    {log.status === 'completed' ? '已完成' :
                                                     log.status === 'failed' ? '失败' :
                                                     log.status === 'triggered' ? '已触发' : '等待中'}
                                                </span>
                                                <span style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                    {log.trigger_type === 'batch' ? '批量更新' : '手动更新'}
                                                </span>
                                            </div>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                {new Date(log.created_at).toLocaleString('zh-CN')}
                                            </span>
                                        </div>
                                        {log.message && (
                                            <div style={{fontSize: 12, color: 'var(--text-2)', marginTop: 4}}>
                                                {log.message}
                                            </div>
                                        )}
                                    </div>
                                ))}
                            </div>
                        )}
                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginTop: 16}}>
                            {updateLogs.length > 0 ? (
                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                    <select value={logPageSize} onChange={e => { const newSize = Number(e.target.value); setLogPageSize(newSize); fetchLogs(logAgent, 1, false, newSize); }}
                                            style={{fontSize: 12, padding: '6px 12px', height: 32, border: '1px solid var(--border)', borderRadius: 6, background: 'var(--surface)', color: 'var(--text-2)', cursor: 'pointer', lineHeight: 'normal', boxSizing: 'border-box'}}>
                                        <option value={5}>5条/页</option>
                                        <option value={10}>10条/页</option>
                                        <option value={20}>20条/页</option>
                                        <option value={50}>50条/页</option>
                                        <option value={100}>100条/页</option>
                                    </select>
                                    <button onClick={() => fetchLogs(logAgent, logPage - 1, false)}
                                            disabled={logPage <= 1 || paginationLoading}
                                            style={{padding: '6px 12px', height: 32, background: 'transparent', color: logPage <= 1 || paginationLoading ? 'var(--text-3)' : 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: logPage <= 1 || paginationLoading ? 'not-allowed' : 'pointer', fontSize: 12, lineHeight: 'normal', boxSizing: 'border-box'}}>上一页</button>
                                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                        {paginationLoading ? '加载中...' : `${logPage} / ${Math.ceil(logTotal / logPageSize) || 1}`}
                                    </span>
                                    <button onClick={() => fetchLogs(logAgent, logPage + 1, false)}
                                            disabled={logPage >= Math.ceil(logTotal / logPageSize) || paginationLoading}
                                            style={{padding: '6px 12px', height: 32, background: 'transparent', color: logPage >= Math.ceil(logTotal / logPageSize) || paginationLoading ? 'var(--text-3)' : 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: logPage >= Math.ceil(logTotal / logPageSize) || paginationLoading ? 'not-allowed' : 'pointer', fontSize: 12, lineHeight: 'normal', boxSizing: 'border-box'}}>下一页</button>
                                </div>
                            ) : <div/>}
                            <button onClick={() => setShowLogModal(false)}
                                    style={{padding: '6px 12px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 12, lineHeight: 'normal', boxSizing: 'border-box'}}>关闭</button>
                        </div>
                    </div>
                </div>
            )}

            <style>{`
                @keyframes spin { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }
            `}</style>
        </div>
    );
}
