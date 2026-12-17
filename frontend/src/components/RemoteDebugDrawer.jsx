import React, {useState, useEffect, useRef, useCallback} from 'react';
import {getStoredAuthToken} from '../api';
import {getFlaskApiBase, getCmdbApiBase, loadConfig} from '../config';
import CodeBlockViewer from './CodeBlockViewer';
import ModelDataPicker from './ModelDataPicker';

const STATUS_LABELS = {
    pending: '等待中',
    running: '执行中',
    completed: '已完成',
    failed: '失败',
    cancelled: '已取消',
};

// 后端调试执行的统一超时时间（秒），来自配置文件 EXEC_TIMEOUT.script_debug_sec。
// 这里保留 300 秒作为拿不到后端配置时的兜底；正常情况由 /api/debug-timeout 返回值决定，
// 再加 30 秒余量作为轮询兜底，避免把超时改大后页面提前提示「任务长时间未响应」。
const DEFAULT_DEBUG_TIMEOUT_SEC = 300;
const POLL_WATCHDOG_MARGIN_MS = 30 * 1000;
const POLL_WATCHDOG_MS = (DEFAULT_DEBUG_TIMEOUT_SEC + 30) * 1000;

// 绑定模型数据源的参数可能存 JSON 数组字符串（批量选择），展示时转成更易读的文本。
function formatBoundParamValue(raw) {
    if (raw === null || raw === undefined) return {text: '', count: 0};
    const text = String(raw).trim();
    if (!text) return {text: '', count: 0};
    if (text.startsWith('[')) {
        try {
            const parsed = JSON.parse(text);
            if (Array.isArray(parsed)) {
                const values = parsed.map(v => String(v));
                return {text: values.join(', '), count: values.length};
            }
        } catch (_) {
            // 不是合法 JSON 时按普通文本处理。
        }
    }
    return {text, count: 1};
}

export default function RemoteDebugDrawer({script, onClose, width = 720}) {
    const [debugMode, setDebugMode] = useState('local');
    const [hosts, setHosts] = useState([]);
    const [agents, setAgents] = useState([]);
    const [selectedIds, setSelectedIds] = useState([]);
    const [selectedAgentIds, setSelectedAgentIds] = useState([]);
    const [hostsLoading, setHostsLoading] = useState(true);
    const [agentsLoading, setAgentsLoading] = useState(true);
    const [taskId, setTaskId] = useState(null);
    const [taskData, setTaskData] = useState(null);
    const [activeTab, setActiveTab] = useState(null);
    const [executing, setExecuting] = useState(false);
    const [dispatched, setDispatched] = useState(false);
    const [error, setError] = useState('');
    const [cancelNotice, setCancelNotice] = useState('');
    const [apiBase, setApiBase] = useState('');
    const [cmdbBase, setCmdbBase] = useState('');
    const [showHostPicker, setShowHostPicker] = useState(false);
    const [showAgentPicker, setShowAgentPicker] = useState(false);
    const [searchText, setSearchText] = useState('');
    const [agentSearchText, setAgentSearchText] = useState('');
    const pickerRef = useRef(null);
    const agentPickerRef = useRef(null);
    const inputParams = (() => { try { return JSON.parse(script.input_params || '[]'); } catch { return []; } })();
    const outputParams = (() => { try { return JSON.parse(script.output_params || '[]'); } catch { return []; } })();
    const [paramValues, setParamValues] = useState(() => {
        const init = {};
        inputParams.forEach(p => { init[p.id] = p.default_value || ''; });
        return init;
    });
    const pollRef = useRef(null);
    const userSelectedTabRef = useRef(false);
    const startedAtRef = useRef(0);
    const cancelRefreshRef = useRef([]);
    // 轮询兜底窗口：默认按 300 秒超时算，拿到后端配置的真实超时后换成真实值 + 余量
    const watchdogMsRef = useRef(POLL_WATCHDOG_MS);

    const [localResult, setLocalResult] = useState(null);

    useEffect(() => {
        loadConfig().then(() => {
            setApiBase(getFlaskApiBase());
            setCmdbBase(getCmdbApiBase());
        });
    }, []);

    useEffect(() => {
        if (!cmdbBase) return;
        (async () => {
            setHostsLoading(true);
            try {
                const token = getStoredAuthToken();
                const headers = token ? {Authorization: `Bearer ${token}`} : {};
                const allHosts = [];
                let page = 1;
                while (true) {
                    const res = await fetch(`${cmdbBase}/api/hosts?page=${page}&per_page=50&host_type=linux,windows`, {headers});
                    if (!res.ok) break;
                    const data = await res.json();
                    const items = data.hosts || [];
                    allHosts.push(...items);
                    if (items.length < 50 || (data.pages && page >= data.pages)) break;
                    page++;
                }
                setHosts(allHosts);
            } catch (err) {
                console.error('加载主机列表失败', err);
            } finally {
                setHostsLoading(false);
            }
        })();
    }, [cmdbBase]);

    useEffect(() => {
        if (!apiBase) return;
        (async () => {
            setAgentsLoading(true);
            try {
                const token = getStoredAuthToken();
                const headers = token ? {Authorization: `Bearer ${token}`} : {};
                const res = await fetch(`${apiBase}/api/agents`, {headers});
                if (res.ok) {
                    const data = await res.json();
                    setAgents(data.agents || []);
                }
            } catch (err) {
                console.error('加载Agent列表失败', err);
            } finally {
                setAgentsLoading(false);
            }
        })();
    }, [apiBase]);

    // 执行超时已改为配置文件可控（EXEC_TIMEOUT.script_debug_sec），前端不能再写死：
    // 打开抽屉时向后端取当前生效值，据此换算轮询兜底窗口。取不到就沿用默认 300 秒。
    useEffect(() => {
        if (!apiBase) return;
        (async () => {
            try {
                const token = getStoredAuthToken();
                const headers = token ? {Authorization: `Bearer ${token}`} : {};
                const res = await fetch(`${apiBase}/api/debug-timeout`, {headers});
                if (!res.ok) return;
                const data = await res.json();
                const sec = Number(data.timeout_sec);
                if (sec > 0) {
                    watchdogMsRef.current = sec * 1000 + POLL_WATCHDOG_MARGIN_MS;
                }
            } catch (err) {
                console.error('加载调试超时配置失败', err);
            }
        })();
    }, [apiBase]);

    const hostMap = {};
    hosts.forEach(h => { hostMap[h.id] = h; });

    const filteredHosts = hosts.filter(h =>
        h.name.toLowerCase().includes(searchText.toLowerCase()) ||
        (h.ip_address && h.ip_address.toLowerCase().includes(searchText.toLowerCase())) ||
        (h.tags && h.tags.toLowerCase().includes(searchText.toLowerCase()))
    );

    const agentMap = {};
    agents.forEach(a => { agentMap[a.agent_id || a.id] = a; });

    const filteredAgents = agents.filter(a =>
        a.hostname.toLowerCase().includes(agentSearchText.toLowerCase()) ||
        (a.ip && a.ip.toLowerCase().includes(agentSearchText.toLowerCase())) ||
        (a.os && a.os.toLowerCase().includes(agentSearchText.toLowerCase()))
    );

    const onlineAgents = filteredAgents.filter(a => a.status === 'online');

    const toggleHost = (id) => {
        setSelectedIds(prev =>
            prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]
        );
    };

    const toggleAgent = (id) => {
        setSelectedAgentIds(prev =>
            prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]
        );
    };

    const selectAll = () => {
        if (selectedIds.length === hosts.length) {
            setSelectedIds([]);
        } else {
            setSelectedIds(hosts.map(h => h.id));
        }
    };

    const selectAllAgents = () => {
        if (selectedAgentIds.length === onlineAgents.length) {
            setSelectedAgentIds([]);
        } else {
            setSelectedAgentIds(onlineAgents.map(a => a.agent_id || a.id));
        }
    };

    const removeHost = (id) => {
        setSelectedIds(prev => prev.filter(x => x !== id));
    };

    const removeAgent = (id) => {
        setSelectedAgentIds(prev => prev.filter(x => x !== id));
    };

    useEffect(() => {
        const handleClickOutside = (e) => {
            if (pickerRef.current && !pickerRef.current.contains(e.target)) {
                setShowHostPicker(false);
            }
        };
        if (showHostPicker) {
            document.addEventListener('mousedown', handleClickOutside);
        }
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, [showHostPicker]);

    useEffect(() => {
        const handleClickOutside = (e) => {
            if (agentPickerRef.current && !agentPickerRef.current.contains(e.target)) {
                setShowAgentPicker(false);
            }
        };
        if (showAgentPicker) {
            document.addEventListener('mousedown', handleClickOutside);
        }
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, [showAgentPicker]);

    const selectedHosts = selectedIds.map(id => hostMap[id]).filter(Boolean);
    const selectedAgents = selectedAgentIds.map(id => agentMap[id]).filter(Boolean);

    const validateRequired = () => {
        for (const p of inputParams) {
            if (p.password_id) continue;
            if (p.required && !paramValues[p.id]?.trim()) {
                const bound = p.model_definition_id && p.display_field;
                alert(`参数「${p.name || p.id}」为必填项，请${bound ? '从模型数据中选择' : '填写'}后再执行`);
                return false;
            }
        }
        return true;
    };

    // 轮询兜底：任务超过后端超时时间仍未返回时停止等待，恢复按钮并提示用户
    const checkWatchdog = useCallback(() => {
        if (!startedAtRef.current) return false;
        if (Date.now() - startedAtRef.current <= watchdogMsRef.current) return false;
        if (pollRef.current) {
            clearInterval(pollRef.current);
            pollRef.current = null;
        }
        setExecuting(false);
        setDispatched(false);
        setError(`任务长时间未响应（已超过 ${Math.round(watchdogMsRef.current / 1000)} 秒），已停止等待，请到「调试历史」中查看最终结果`);
        return true;
    }, []);

    const handleLocalExecute = async () => {
        if (executing) return;
        if (!validateRequired()) return;
        setExecuting(true);
        startedAtRef.current = Date.now();
        setError('');
        setCancelNotice('');
        clearCancelRefresh();
        setLocalResult(null);
        setTaskId(null);
        try {
            const token = getStoredAuthToken();
            const headers = token ? {Authorization: `Bearer ${token}`} : {};
            const res = await fetch(`${apiBase}/api/debug-script`, {
                method: 'POST',
                headers: {...headers, 'Content-Type': 'application/json'},
                body: JSON.stringify({
                    script_type: script.type,
                    script_name: script.name,
                    content: script.content,
                    script_id: script.id,
                    param_values: paramValues,
                }),
            });
            const data = await res.json();
            if (data.task_id) {
                setTaskId(data.task_id);
                startLocalPolling(data.task_id);
            } else {
                setError(data.error || '启动失败');
                setExecuting(false);
            }
        } catch (err) {
            setError(err.message);
            setExecuting(false);
        }
    };

    const handleAgentExecute = async () => {
        if (selectedAgentIds.length === 0) return;
        if (!validateRequired()) { setExecuting(false); return; }
        setExecuting(true);
        startedAtRef.current = Date.now();
        setDispatched(false);
        setError('');
        setCancelNotice('');
        clearCancelRefresh();
        setTaskData(null);
        setTaskId(null);
        setActiveTab(null);
        try {
            const token = getStoredAuthToken();
            const headers = token ? {Authorization: `Bearer ${token}`} : {};
            const res = await fetch(`${apiBase}/api/agent-debug-tasks`, {
                method: 'POST',
                headers: {...headers, 'Content-Type': 'application/json'},
                body: JSON.stringify({
                    script_id: script.id,
                    script_name: script.name,
                    script_type: script.type,
                    content: script.content,
                    agent_ids: selectedAgentIds,
                    param_values: paramValues,
                }),
            });
            const data = await res.json();
            if (data.id) {
                setDispatched(true);
                setTaskId(data.id);
                startAgentPolling(data.id);
            } else {
                setError(data.error || '启动失败');
                setExecuting(false);
            }
        } catch (err) {
            setError(err.message);
            setExecuting(false);
        }
    };

    const startAgentPolling = useCallback((id) => {
        if (pollRef.current) clearInterval(pollRef.current);
        userSelectedTabRef.current = false;
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        pollRef.current = setInterval(async () => {
            if (checkWatchdog()) return;
            try {
                const res = await fetch(`${apiBase}/api/agent-debug-tasks/${id}`, {headers});
                if (res.ok) {
                    const data = await res.json();
                    setTaskData(data);
                    if (data.agent_results && data.agent_results.length > 0 && !userSelectedTabRef.current) {
                        setActiveTab(data.agent_results[0].agent_id);
                    }
                    if (data.status !== 'running') {
                        clearInterval(pollRef.current);
                        pollRef.current = null;
                        setExecuting(false);
                        setDispatched(false);
                    }
                }
            } catch (_) {}
        }, 500);
    }, [apiBase, checkWatchdog]);

    const debugUrl = useCallback((mode, id) => {
        if (mode === 'local') return `${apiBase}/api/debug-script/${id}`;
        if (mode === 'agent') return `${apiBase}/api/agent-debug-tasks/${id}`;
        return `${apiBase}/api/remote-debug/${id}`;
    }, [apiBase]);

    const clearCancelRefresh = useCallback(() => {
        cancelRefreshRef.current.forEach(clearTimeout);
        cancelRefreshRef.current = [];
    }, []);

    // 取消后补拉一次任务记录：本地进程/SSH会话/Agent 终止需要一点时间，
    // 拉到的终态里包含取消前已产生的输出。
    const refreshAfterCancel = useCallback(async (mode, id) => {
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        try {
            const res = await fetch(debugUrl(mode, id), {headers});
            if (!res.ok) return;
            const data = await res.json();
            if (mode === 'local') setLocalResult(data);
            else setTaskData(data);
        } catch (_) {}
    }, [debugUrl]);

    const handleCancel = useCallback(async () => {
        if (!taskId) return;
        clearCancelRefresh();
        if (pollRef.current) {
            clearInterval(pollRef.current);
            pollRef.current = null;
        }
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        setError('');
        try {
            const res = await fetch(debugUrl(debugMode, taskId), {method: 'DELETE', headers});
            const data = await res.json().catch(() => ({}));
            if (res.ok) {
                setCancelNotice(debugMode === 'local' ? '已取消执行' : '已取消，正在终止远端执行...');
            } else {
                setError(data.error || '取消失败');
                setCancelNotice('');
            }
        } catch (err) {
            setError(`取消请求失败: ${err.message}`);
            setCancelNotice('');
        }
        setExecuting(false);
        setDispatched(false);
        startedAtRef.current = 0;
        [1200, 4500].forEach(delay => {
            cancelRefreshRef.current.push(setTimeout(() => {
                refreshAfterCancel(debugMode, taskId);
            }, delay));
        });
    }, [taskId, debugMode, debugUrl, clearCancelRefresh, refreshAfterCancel]);

    const startLocalPolling = useCallback((id) => {
        if (pollRef.current) clearInterval(pollRef.current);
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        pollRef.current = setInterval(async () => {
            if (checkWatchdog()) return;
            try {
                const r = await fetch(`${apiBase}/api/debug-script/${id}`, { headers });
                const result = await r.json();
                if (result.done) {
                    clearInterval(pollRef.current);
                    pollRef.current = null;
                    setLocalResult(result);
                    setExecuting(false);
                }
            } catch (_) {
                clearInterval(pollRef.current);
                pollRef.current = null;
                setError('轮询结果失败');
                setExecuting(false);
            }
        }, 500);
    }, [apiBase, checkWatchdog]);

    const handleRemoteExecute = async () => {
        if (selectedIds.length === 0) return;
        if (!validateRequired()) { setExecuting(false); return; }
        setExecuting(true);
        startedAtRef.current = Date.now();
        setDispatched(false);
        setError('');
        setCancelNotice('');
        clearCancelRefresh();
        setTaskData(null);
        setTaskId(null);
        setActiveTab(null);
        try {
            const token = getStoredAuthToken();
            const headers = token ? {Authorization: `Bearer ${token}`} : {};
            const res = await fetch(`${apiBase}/api/remote-debug/execute`, {
                method: 'POST',
                headers: {...headers, 'Content-Type': 'application/json'},
                body: JSON.stringify({
                    type: script.type,
                    content: script.content,
                    name: script.name,
                    script_id: script.id,
                    host_ids: selectedIds,
                    param_values: paramValues,
                }),
            });
            const data = await res.json();
            if (data.task_id) {
                setDispatched(true);
                setTaskId(data.task_id);
                startRemotePolling(data.task_id);
            } else {
                setError(data.error || '启动失败');
                setExecuting(false);
            }
        } catch (err) {
            setError(err.message);
            setExecuting(false);
        }
    };

    const startRemotePolling = useCallback((id) => {
        if (pollRef.current) clearInterval(pollRef.current);
        userSelectedTabRef.current = false;
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        pollRef.current = setInterval(async () => {
            if (checkWatchdog()) return;
            try {
                const res = await fetch(`${apiBase}/api/remote-debug/${id}`, {headers});
                if (res.ok) {
                    const data = await res.json();
                    setTaskData(data);
                    if (data.host_results && data.host_results.length > 0 && !userSelectedTabRef.current) {
                        setActiveTab(data.host_results[0].host_id);
                    }
                    if (data.status !== 'running') {
                        clearInterval(pollRef.current);
                        pollRef.current = null;
                        setExecuting(false);
                        setDispatched(false);
                    }
                }
            } catch (_) {}
        }, 500);
    }, [apiBase, checkWatchdog]);

    useEffect(() => {
        return () => {
            if (pollRef.current) clearInterval(pollRef.current);
            cancelRefreshRef.current.forEach(clearTimeout);
            cancelRefreshRef.current = [];
        };
    }, []);

    const currentHostResults = taskData?.host_results || [];
    const activeResult = currentHostResults.find(r => r.host_id === activeTab);

    const switchMode = (mode) => {
        setDebugMode(mode);
        setError('');
        setCancelNotice('');
        if (pollRef.current) {
            clearInterval(pollRef.current);
            pollRef.current = null;
        }
        cancelRefreshRef.current.forEach(clearTimeout);
        cancelRefreshRef.current = [];
        setTaskId(null);
        setTaskData(null);
        setLocalResult(null);
        setExecuting(false);
        setDispatched(false);
        setSelectedAgentIds([]);
        startedAtRef.current = 0;
    };

    return (
        <div className="inspect-drawer-overlay">
            <div className="inspect-drawer" style={{width, maxWidth: '94vw'}}>
                <div className="inspect-drawer-header">
                    <h3><i className="bi bi-bug"/> 调试 — {script.name}</h3>
                    <button className="inspect-drawer-close" onClick={onClose}>✕</button>
                </div>

                <div style={{display: 'flex', borderBottom: '1px solid var(--border-2)', flexShrink: 0}}>
                    <button className={`tab ${debugMode === 'local' ? 'active' : ''}`}
                            style={{flex: 1, padding: '10px 0', fontSize: 14, fontWeight: 600, border: 'none', cursor: 'pointer',
                                background: debugMode === 'local' ? 'var(--surface)' : 'transparent',
                                color: debugMode === 'local' ? 'var(--text)' : 'var(--text-3)',
                                borderBottom: debugMode === 'local' ? '2px solid #1e3a8a' : '2px solid transparent'}}
                            onClick={() => switchMode('local')}>
                        <i className="bi bi-laptop" style={{marginRight: 4}}/> 本地执行
                    </button>
                    <button className={`tab ${debugMode === 'remote' ? 'active' : ''}`}
                            style={{flex: 1, padding: '10px 0', fontSize: 14, fontWeight: 600, border: 'none', cursor: 'pointer',
                                background: debugMode === 'remote' ? 'var(--surface)' : 'transparent',
                                color: debugMode === 'remote' ? 'var(--text)' : 'var(--text-3)',
                                borderBottom: debugMode === 'remote' ? '2px solid #1e3a8a' : '2px solid transparent'}}
                            onClick={() => switchMode('remote')}>
                        <i className="bi bi-send" style={{marginRight: 4}}/> 远程执行
                    </button>
                    <button className={`tab ${debugMode === 'agent' ? 'active' : ''}`}
                            style={{flex: 1, padding: '10px 0', fontSize: 14, fontWeight: 600, border: 'none', cursor: 'pointer',
                                background: debugMode === 'agent' ? 'var(--surface)' : 'transparent',
                                color: debugMode === 'agent' ? 'var(--text)' : 'var(--text-3)',
                                borderBottom: debugMode === 'agent' ? '2px solid #1e3a8a' : '2px solid transparent'}}
                            onClick={() => switchMode('agent')}>
                        <i className="bi bi-cpu" style={{marginRight: 4}}/> Agent执行
                    </button>
                </div>

                <div className="inspect-drawer-body" style={{padding: 0, height: 'calc(100vh - 120px)', display: 'flex', flexDirection: 'column'}}>
                    <div style={{padding: '16px 20px 0', flexShrink: 0}}>
                        {debugMode === 'remote' && (
                            <>
                                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                                    <span style={{fontSize: 14, fontWeight: 700, color: 'var(--text-2)'}}>
                                        <i className="bi bi-laptop-fill" style={{marginRight: 6}}/>
                                        选择目标主机
                                    </span>
                                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                        已选 {selectedIds.length}/{hosts.length}
                                    </span>
                                </div>

                                <div ref={pickerRef} style={{position: 'relative'}}>
                                    <div className="remote-debug-select-box" onClick={() => setShowHostPicker(!showHostPicker)}>
                                        {selectedHosts.length === 0 ? (
                                            <span className="remote-debug-select-placeholder">
                                                {hostsLoading ? '加载中...' : '点击选择主机'}
                                            </span>
                                        ) : (
                                            <div style={{display: 'flex', flexWrap: 'wrap', gap: 4}}>
                                                {selectedHosts.map(h => (
                                                    <span key={h.id} className="remote-debug-select-tag">
                                                        <i className="bi bi-laptop-fill" style={{marginRight: 3, fontSize: 11}}/>
                                                        {h.name}
                                                        <span style={{fontSize: 10, opacity: 0.6, marginLeft: 3}}>({h.ip_address})</span>
                                                        {h.tags && h.tags.split(',').map((t, i) => (
                                                            <span key={i} style={{fontSize: 9, padding: '1px 4px', borderRadius: 3, background: 'rgba(245,158,11,0.15)', color: '#d97706', marginLeft: 3}}>
                                                                {t.trim()}
                                                            </span>
                                                        ))}
                                                        <i className="bi bi-x remote-debug-select-tag-remove"
                                                           onMouseDown={(e) => { e.stopPropagation(); removeHost(h.id); }}/>
                                                    </span>
                                                ))}
                                            </div>
                                        )}
                                        <i className="bi bi-chevron-down" style={{fontSize: 12, color: 'var(--text-3)', flexShrink: 0, marginLeft: 8}}/>
                                    </div>

                                    {showHostPicker && (
                                        <div className="remote-debug-picker-dropdown">
                                            <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                                                <div className="remote-debug-picker-search">
                                                    <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                                    <input
                                                        type="text"
                                                        placeholder="搜索主机名称/IP..."
                                                        value={searchText}
                                                        onChange={e => setSearchText(e.target.value)}
                                                        autoFocus
                                                    />
                                                </div>
                                            </div>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border-2)', fontSize: 12}}>
                                                <label style={{display: 'flex', alignItems: 'center', gap: 4, cursor: 'pointer', color: 'var(--text-2)'}}>
                                                    <input type="checkbox" checked={hosts.length > 0 && selectedIds.length === hosts.length}
                                                           onChange={selectAll}/>
                                                    全选
                                                </label>
                                            </div>
                                            <div className="remote-debug-picker-list">
                                                {hostsLoading ? (
                                                    <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                                                        <i className="bi bi-arrow-repeat spin"/> 加载中...
                                                    </div>
                                                ) : filteredHosts.length === 0 ? (
                                                    <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                                                        无匹配主机
                                                    </div>
                                                ) : filteredHosts.map(host => (
                                                    <label key={host.id}
                                                           className={`remote-debug-picker-item ${selectedIds.includes(host.id) ? 'selected' : ''}`}>
                                                        <input
                                                            type="checkbox"
                                                            checked={selectedIds.includes(host.id)}
                                                            onChange={() => toggleHost(host.id)}
                                                        />
                                                        <i className="bi bi-laptop-fill" style={{fontSize: 13, color: 'var(--text-2)'}}/>
                                                        <div style={{flex: 1, minWidth: 0}}>
                                                            <div style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                                                {host.name}
                                                            </div>
                                                            <div style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                                {host.ip_address}:{host.port}
                                                                <span style={{marginLeft: 8}}>{host.username}</span>
                                                            </div>
                                                        </div>
                                                        <div style={{display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap'}}>
                                                            {host.tags && host.tags.split(',').map((t, i) => (
                                                                <span key={i} style={{fontSize: 9, padding: '1px 4px', borderRadius: 3, background: 'rgba(245,158,11,0.15)', color: '#d97706'}}>
                                                                    {t.trim()}
                                                                </span>
                                                            ))}
                                                            <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4,
                                                                background: 'rgba(107,114,128,0.12)',
                                                                color: '#6b7280'}}>
                                                                {host.auth_type === 'password' ? '密码' : '密钥'}
                                                            </span>
                                                        </div>
                                                    </label>
                                                ))}
                                            </div>
                                        </div>
                                    )}
                                </div>
                            </>
                        )}

                        {debugMode === 'agent' && (
                            <>
                                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                                    <span style={{fontSize: 14, fontWeight: 700, color: 'var(--text-2)'}}>
                                        <i className="bi bi-cpu" style={{marginRight: 6}}/>
                                        选择目标Agent
                                    </span>
                                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                        已选 {selectedAgentIds.length}/{onlineAgents.length} 在线
                                    </span>
                                </div>

                                <div ref={agentPickerRef} style={{position: 'relative'}}>
                                    <div className="remote-debug-select-box" onClick={() => setShowAgentPicker(!showAgentPicker)}>
                                        {selectedAgents.length === 0 ? (
                                            <span className="remote-debug-select-placeholder">
                                                {agentsLoading ? '加载中...' : '点击选择Agent'}
                                            </span>
                                        ) : (
                                            <div style={{display: 'flex', flexWrap: 'wrap', gap: 4}}>
                                                {selectedAgents.map(a => (
                                                    <span key={a.agent_id || a.id} className="remote-debug-select-tag">
                                                        <i className="bi bi-cpu" style={{marginRight: 3, fontSize: 11}}/>
                                                        {a.hostname || a.agent_id?.slice(0, 8)}
                                                        <span style={{fontSize: 10, opacity: 0.6, marginLeft: 3}}>({a.ip})</span>
                                                        <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 3, background: a.status === 'online' ? 'rgba(34,197,94,0.15)' : 'rgba(107,114,128,0.15)', color: a.status === 'online' ? '#22c55e' : '#6b7280', marginLeft: 3}}>
                                                            {a.status === 'online' ? '在线' : '离线'}
                                                        </span>
                                                        <i className="bi bi-x remote-debug-select-tag-remove"
                                                           onMouseDown={(e) => { e.stopPropagation(); removeAgent(a.agent_id || a.id); }}/>
                                                    </span>
                                                ))}
                                            </div>
                                        )}
                                        <i className="bi bi-chevron-down" style={{fontSize: 12, color: 'var(--text-3)', flexShrink: 0, marginLeft: 8}}/>
                                    </div>

                                    {showAgentPicker && (
                                        <div className="remote-debug-picker-dropdown">
                                            <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                                                <div className="remote-debug-picker-search">
                                                    <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                                    <input
                                                        type="text"
                                                        placeholder="搜索Agent名称/IP..."
                                                        value={agentSearchText}
                                                        onChange={e => setAgentSearchText(e.target.value)}
                                                        autoFocus
                                                    />
                                                </div>
                                            </div>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border-2)', fontSize: 12}}>
                                                <label style={{display: 'flex', alignItems: 'center', gap: 4, cursor: 'pointer', color: 'var(--text-2)'}}>
                                                    <input type="checkbox"
                                                           checked={onlineAgents.length > 0 && selectedAgentIds.length === onlineAgents.length}
                                                           onChange={selectAllAgents}/>
                                                    全选
                                                </label>
                                            </div>
                                            <div className="remote-debug-picker-list">
                                                {agentsLoading ? (
                                                    <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                                                        <i className="bi bi-arrow-repeat spin"/> 加载中...
                                                    </div>
                                                ) : filteredAgents.length === 0 ? (
                                                    <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                                                        无匹配Agent
                                                    </div>
                                                ) : filteredAgents.map(a => {
                                                    const aid = a.agent_id || a.id;
                                                    const isOnline = a.status === 'online';
                                                    return (
                                                        <label key={aid}
                                                               className={`remote-debug-picker-item ${selectedAgentIds.includes(aid) ? 'selected' : ''}`}
                                                               style={{opacity: isOnline ? 1 : 0.5}}>
                                                            <input
                                                                type="checkbox"
                                                                checked={selectedAgentIds.includes(aid)}
                                                                onChange={() => isOnline && toggleAgent(aid)}
                                                                disabled={!isOnline}
                                                            />
                                                            <i className="bi bi-cpu" style={{fontSize: 13, color: isOnline ? 'var(--text-2)' : 'var(--text-3)'}}/>
                                                            <div style={{flex: 1, minWidth: 0}}>
                                                                <div style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                                                    {a.hostname || '未命名'}
                                                                </div>
                                                                <div style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                                    {a.ip}
                                                                    <span style={{marginLeft: 8}}>{a.os} {a.os_version}</span>
                                                                </div>
                                                            </div>
                                                            <div style={{display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap'}}>
                                                                <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4,
                                                                    background: isOnline ? 'rgba(34,197,94,0.15)' : 'rgba(107,114,128,0.12)',
                                                                    color: isOnline ? '#22c55e' : '#6b7280'}}>
                                                                    {a.status === 'online' ? '在线' : '离线'}
                                                                </span>
                                                                <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4,
                                                                    background: 'rgba(99,102,241,0.12)', color: '#818cf8'}}>
                                                                    v{a.agent_version || '?'}
                                                                </span>
                                                            </div>
                                                        </label>
                                                    );
                                                })}
                                            </div>
                                        </div>
                                    )}
                                </div>
                            </>
                        )}

                        {inputParams.length > 0 && (
                            <div style={{marginTop: 12, padding: '12px', background: 'var(--surface-2)', borderRadius: 8, border: '1px solid var(--border-2)'}}>
                                <div style={{fontSize: 13, fontWeight: 600, marginBottom: 10, color: 'var(--text)'}}>
                                    <i className="bi bi-sliders" style={{marginRight: 4}}/>参数设置
                                </div>
                                <div style={{maxHeight: inputParams.length > 4 ? '200px' : 'none', overflowY: inputParams.length > 4 ? 'auto' : 'visible'}}>
                                    {inputParams.map(p => (
                                        <div key={p.id} className="form-group" style={{marginBottom: 10}}>
                                            <label style={{fontSize: 12}}>
                                                {p.name || p.id}{p.required ? <span style={{color: '#ef4444', marginLeft: 4}}>·(必填)</span> : null}
                                                {p.password_id && (
                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 8, marginLeft: 6,
                                                        background: 'rgba(34,197,94,0.16)', color: '#16a34a', fontWeight: 500}}>
                                                        <i className="bi bi-key" style={{marginRight: 3}}/>密码管理
                                                    </span>
                                                )}
                                                {p.model_definition_id && p.display_field && (
                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 8, marginLeft: 6,
                                                        background: 'rgba(148,163,184,0.22)', color: 'var(--text-2)', fontWeight: 500}}>
                                                        <i className="bi bi-database" style={{marginRight: 3}}/>模型数据
                                                    </span>
                                                )}
                                            </label>
                                            {p.password_id ? (
                                                <div style={{
                                                    display: 'flex', alignItems: 'center', gap: 8,
                                                    width: '100%', padding: '7px 10px', borderRadius: 6,
                                                    border: '1px solid var(--border-2)', background: 'var(--surface-2)',
                                                    color: 'var(--text-3)', fontSize: 13, boxSizing: 'border-box', minHeight: 34,
                                                }}>
                                                    <i className="bi bi-shield-lock" style={{fontSize: 12, color: '#16a34a', flexShrink: 0}}/>
                                                    <span style={{flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                                        已绑定密码「{p.password_name || p.password_id}」，执行时由服务端解密注入
                                                    </span>
                                                </div>
                                            ) : p.model_definition_id && p.display_field ? (
                                                <>
                                                    <div style={{
                                                        display: 'flex', alignItems: 'center', gap: 8,
                                                        width: '100%', padding: '7px 10px', borderRadius: 6,
                                                        border: '1px solid var(--border-2)', background: 'var(--surface-2)',
                                                        color: paramValues[p.id] ? 'var(--text)' : 'var(--text-3)',
                                                        fontSize: 13, boxSizing: 'border-box', minHeight: 34,
                                                    }}>
                                                        <i className="bi bi-lock" style={{fontSize: 12, color: 'var(--text-3)', flexShrink: 0}}/>
                                                        <span style={{flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                                            {(() => {
                                                                const bound = formatBoundParamValue(paramValues[p.id]);
                                                                if (!bound.text) return '请从模型数据中选择';
                                                                if (p.secret) return '••••••••';
                                                                return bound.count > 1 ? `已选 ${bound.count} 项：${bound.text}` : bound.text;
                                                            })()}
                                                        </span>
                                                        {paramValues[p.id] && (
                                                            <button type="button"
                                                                onClick={() => setParamValues(prev => ({...prev, [p.id]: ''}))}
                                                                title="清除已选值"
                                                                style={{border: 'none', background: 'none', cursor: 'pointer', color: 'var(--text-3)', padding: 0, display: 'inline-flex'}}>
                                                                <i className="bi bi-x-circle" style={{fontSize: 13}}/>
                                                            </button>
                                                        )}
                                                    </div>
                                                    <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 4}}>
                                                        该参数已绑定模型数据源，仅支持从模型数据中选择，不能手动输入；可批量选择多条，选中 1 条传纯文本，多条传 JSON 数组。
                                                    </div>
                                                    <ModelDataPicker
                                                        modelDefinitionId={p.model_definition_id}
                                                        displayField={p.display_field}
                                                        modelName={p.model_name}
                                                        displayFieldLabel={p.display_field_label}
                                                        value={paramValues[p.id] || ''}
                                                        onChange={v => setParamValues(prev => ({...prev, [p.id]: v}))}
                                                    />
                                                </>
                                            ) : (
                                                <input type={p.secret ? "password" : "text"} value={paramValues[p.id] || ''}
                                                    onChange={e => setParamValues(prev => ({...prev, [p.id]: e.target.value}))}
                                                    placeholder={`请输入${p.name || p.id}`}
                                                    style={{width: '100%', padding: '7px 10px', borderRadius: 6, border: '1px solid var(--border-2)',
                                                        background: 'var(--surface)', color: 'var(--text)', fontSize: 13, boxSizing: 'border-box'}} />
                                            )}
                                        </div>
                                    ))}
                                </div>
                            </div>
                        )}
                    </div>

                    <div style={{padding: '12px 20px', borderBottom: '1px solid var(--border-2)', flexShrink: 0}}>
                        {error && (
                            <div style={{marginBottom: 8}}>
                                <CodeBlockViewer label="调试提示:" tone="error" compact maxHeight={200} text={error} />
                            </div>
                        )}
                        {cancelNotice && !error && (
                            <div style={{marginBottom: 8, fontSize: 12, color: '#f59e0b', padding: '6px 10px', background: 'rgba(245,158,11,0.1)', borderRadius: 6}}>
                                <i className="bi bi-stop-circle" style={{marginRight: 6}}/>{cancelNotice}
                            </div>
                        )}
                        <div style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                            {debugMode === 'local' ? (
                                <>
                                    {executing && (
                                        <button className="btn btn-default" onClick={handleCancel}
                                                style={{border: '1px solid #ef4444', color: '#ef4444', fontSize: 15, padding: '7px 18px'}}>
                                            <i className="bi bi-stop-fill"/> 取消
                                        </button>
                                    )}
                                    <button className="btn btn-default" onClick={() => {
                                            if (executing) return;
                                            if (!confirm(`确定要执行本地调试「${script.name}」吗？`)) return;
                                            handleLocalExecute();
                                        }}
                                            disabled={executing}
                                            style={{border: '1px solid var(--border-2)', fontSize: 15, padding: '7px 18px'}}>
                                        {executing ? (
                                            <><i className="bi bi-arrow-repeat spin"/> 执行中...</>
                                        ) : (
                                            <><i className="bi bi-play-fill"/> 执行</>
                                        )}
                                    </button>
                                </>
                            ) : debugMode === 'agent' ? (
                                <>
                                    {(executing || dispatched) && (
                                        <button className="btn btn-default" onClick={handleCancel}
                                                style={{border: '1px solid #ef4444', color: '#ef4444', fontSize: 15, padding: '7px 18px'}}>
                                            <i className="bi bi-stop-fill"/> 取消
                                        </button>
                                    )}
                                    <button className="btn btn-default" onClick={() => {
                                            if (!confirm(`确定要向 ${selectedAgentIds.length} 个Agent下发调试「${script.name}」吗？`)) return;
                                            handleAgentExecute();
                                        }}
                                        disabled={executing || dispatched || selectedAgentIds.length === 0}
                                        style={{border: '1px solid var(--border-2)', fontSize: 15, padding: '7px 18px'}}>
                                        {dispatched ? (
                                            <><i className="bi bi-check-circle-fill" style={{color: '#22c55e'}}/> 已下发</>
                                        ) : executing ? (
                                            <><i className="bi bi-arrow-repeat spin"/> 下发中...</>
                                        ) : (
                                            <><i className="bi bi-play-fill"/> 执行</>
                                        )}
                                    </button>
                                </>
                            ) : (
                                <>
                                    {(executing || dispatched) && (
                                        <button className="btn btn-default" onClick={handleCancel}
                                                style={{border: '1px solid #ef4444', color: '#ef4444', fontSize: 15, padding: '7px 18px'}}>
                                            <i className="bi bi-stop-fill"/> 取消
                                        </button>
                                    )}
                                    <button className="btn btn-default" onClick={() => {
                                            if (!confirm(`确定要向 ${selectedIds.length} 台主机下发远程调试「${script.name}」吗？`)) return;
                                            handleRemoteExecute();
                                        }}
                                        disabled={executing || dispatched || selectedIds.length === 0}
                                        style={{border: '1px solid var(--border-2)', fontSize: 15, padding: '7px 18px'}}>
                                        {dispatched ? (
                                            <><i className="bi bi-check-circle-fill" style={{color: '#22c55e'}}/> 已下发</>
                                        ) : executing ? (
                                            <><i className="bi bi-arrow-repeat spin"/> 下发中...</>
                                        ) : (
                                            <><i className="bi bi-play-fill"/> 执行</>
                                        )}
                                    </button>
                                </>
                            )}
                        </div>
                    </div>

                    {debugMode === 'local' && localResult && (
                        <div style={{flex: 1, overflowY: 'auto', padding: '16px 20px'}}>
                            <div style={{display: 'flex', alignItems: 'center', gap: 12, marginBottom: 12}}>
                                <span style={{fontSize: 13, fontWeight: 700}}>本地执行结果</span>
                                <span className="exec-status"
                                      style={{fontSize: 11, padding: '3px 8px', borderRadius: 4, fontWeight: 600,
                                              background: localResult.status === 'cancelled' ? 'rgba(245,158,11,0.12)'
                                                  : (localResult.return_code === 0 ? 'rgba(34,197,94,0.12)' : 'rgba(239,68,68,0.12)'),
                                              color: localResult.status === 'cancelled' ? '#f59e0b'
                                                  : (localResult.return_code === 0 ? '#22c55e' : '#ef4444')}}>
                                    {localResult.status === 'cancelled' ? '已取消' : (localResult.return_code === 0 ? '通过' : '失败')}
                                </span>
                            </div>
                            {(() => {
                                let parsedOutput = null;
                                if (localResult.output) {
                                    try { parsedOutput = JSON.parse(localResult.output); } catch (_) {}
                                }
                                if (parsedOutput && typeof parsedOutput === 'object' && outputParams.length > 0) {
                                    return (
                                        <div style={{marginBottom: 12}}>
                                            {outputParams.map(op => (
                                                <CodeBlockViewer
                                                    key={op.id}
                                                    label={`输出: ${op.name || op.id}`}
                                                    compact
                                                    style={{marginBottom: 8}}
                                                    text={parsedOutput[op.id] !== undefined ? (typeof parsedOutput[op.id] === 'object' ? JSON.stringify(parsedOutput[op.id], null, 2) : String(parsedOutput[op.id])) : '—'}
                                                />
                                            ))}
                                        </div>
                                    );
                                }
                                return (
                                    <>
                                        {localResult.output && (
                                            <div style={{marginBottom: 12}}>
                                                <CodeBlockViewer label="输出:" text={localResult.output} maxHeight={300} />
                                            </div>
                                        )}
                                    </>
                                );
                            })()}
                            {localResult.error && (
                                <CodeBlockViewer label="错误:" tone="error" text={localResult.error} maxHeight={300} />
                            )}
                            {localResult.return_code !== null && localResult.return_code !== undefined && (
                                <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 8}}>
                                    返回码: {localResult.return_code}
                                </div>
                            )}
                        </div>
                    )}

                    {debugMode === 'local' && !localResult && executing && (
                        <div style={{flex: 1, display: 'flex', alignItems: 'center', justifyContent: 'center'}}>
                            <div style={{textAlign: 'center', color: 'var(--text-3)'}}>
                                <i className="bi bi-arrow-repeat spin" style={{fontSize: 24, display: 'block', marginBottom: 12}}/>
                                正在执行...
                            </div>
                        </div>
                    )}

                    {debugMode === 'remote' && taskData && (
                        <div style={{flex: 1, display: 'flex', flexDirection: 'column', minHeight: 0}}>
                            <div style={{padding: '10px 20px', borderBottom: '1px solid var(--border-2)', flexShrink: 0}}>
                                <div className="exec-tabs" style={{display: 'flex', gap: 4, flexWrap: 'wrap'}}>
                                    {currentHostResults.map(r => {
                                        const host = hostMap[r.host_id] || {};
                                        return (
                                            <button key={r.host_id}
                                                    className={`tab ${activeTab === r.host_id ? 'active' : ''}`}
                                                    onClick={() => { userSelectedTabRef.current = true; setActiveTab(r.host_id); }}
                                                    style={{display: 'flex', alignItems: 'center', gap: 6, padding: '6px 10px'}}>
                                                {r.status === 'running' && <i className="bi bi-arrow-repeat spin" style={{fontSize: 10}}/>}
                                                {r.status === 'completed' && <i className="bi bi-check-circle-fill" style={{fontSize: 10, color: '#22c55e'}}/>}
                                                {r.status === 'failed' && <i className="bi bi-x-circle-fill" style={{fontSize: 10, color: '#ef4444'}}/>}
                                                {r.status === 'pending' && <i className="bi bi-circle" style={{fontSize: 10, color: 'var(--text-3)'}}/>}
                                                {r.status === 'cancelled' && <i className="bi bi-stop-circle" style={{fontSize: 10, color: '#f59e0b'}}/>}
                                                {host.name || r.host_id.slice(0, 8)}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', padding: '16px 20px'}}>
                                {activeResult ? (
                                    <div>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 12, marginBottom: 12}}>
                                            <span style={{fontSize: 13, fontWeight: 700}}>
                                                {hostMap[activeResult.host_id]?.name || activeResult.host_name || activeResult.host_id}
                                            </span>
                                            {activeResult.host_ip && (
                                                <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                                    {activeResult.host_ip}
                                                </span>
                                            )}
                                            <span className={`exec-status ${activeResult.status}`}
                                                  style={{fontSize: 11, padding: '3px 8px', borderRadius: 4, fontWeight: 600,
                                                          ...(activeResult.status === 'cancelled'
                                                              ? {background: 'rgba(245,158,11,0.12)', color: '#f59e0b'} : {})}}>
                                                {activeResult.status === 'running' && <i className="bi bi-arrow-repeat spin" style={{marginRight: 4}}/>}
                                                {activeResult.status === 'cancelled' && <i className="bi bi-stop-circle" style={{marginRight: 4}}/>}
                                                {STATUS_LABELS[activeResult.status] || activeResult.status}
                                            </span>
                                        </div>
                                        {(activeResult.output || activeResult.error) ? (
                                            <div>
                                                {(() => {
                                                    let parsedOutput = null;
                                                    if (activeResult.output) {
                                                        try { parsedOutput = JSON.parse(activeResult.output); } catch (_) {}
                                                    }
                                                    if (parsedOutput && typeof parsedOutput === 'object' && outputParams.length > 0) {
                                                        return (
                                                            <div style={{marginBottom: 12}}>
                                                                {outputParams.map(op => (
                                                                    <CodeBlockViewer
                                                                        key={op.id}
                                                                        label={`输出: ${op.name || op.id}`}
                                                                        compact
                                                                        style={{marginBottom: 8}}
                                                                        text={parsedOutput[op.id] !== undefined ? (typeof parsedOutput[op.id] === 'object' ? JSON.stringify(parsedOutput[op.id], null, 2) : String(parsedOutput[op.id])) : '—'}
                                                                    />
                                                                ))}
                                                                {(() => {
                                                                    const extraKeys = Object.keys(parsedOutput).filter(k => !outputParams.find(op => op.id === k));
                                                                    if (extraKeys.length > 0) {
                                                                        return (
                                                                            <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 4}}>
                                                                                其他字段: {extraKeys.join(', ')}
                                                                            </div>
                                                                        );
                                                                    }
                                                                    return null;
                                                                })()}
                                                            </div>
                                                        );
                                                    }
                                                    return (
                                                        <>
                                                            {activeResult.output && (
                                                                <div style={{marginBottom: 12}}>
                                                                    <CodeBlockViewer label="输出:" text={activeResult.output} maxHeight={300} />
                                                                </div>
                                                            )}
                                                        </>
                                                    );
                                                })()}
                                                {activeResult.error && (
                                                    <CodeBlockViewer label="错误:" tone="error" text={activeResult.error} maxHeight={300} />
                                                )}
                                                {activeResult.return_code !== null && activeResult.return_code !== undefined && (
                                                    <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 8}}>
                                                        返回码: {activeResult.return_code}
                                                    </div>
                                                )}
                                            </div>
                                        ) : (
                                            <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                                {activeResult.status === 'pending' && <span><i className="bi bi-hourglass-split"/> 等待执行...</span>}
                                                {activeResult.status === 'running' && <span><i className="bi bi-arrow-repeat spin"/> 正在执行...</span>}
                                                {activeResult.status === 'completed' && <span><i className="bi bi-check-circle"/> 执行完成，无输出</span>}
                                                {activeResult.status === 'failed' && <span><i className="bi bi-x-circle"/> 执行失败</span>}
                                                {activeResult.status === 'cancelled' && <span><i className="bi bi-stop-circle"/> 已取消执行</span>}
                                            </div>
                                        )}
                                    </div>
                                ) : currentHostResults.length > 0 ? (
                                    <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                        请选择一个主机标签查看执行结果
                                    </div>
                                ) : null}
                            </div>
                        </div>
                    )}

                    {debugMode === 'agent' && taskData && (
                        <div style={{flex: 1, display: 'flex', flexDirection: 'column', minHeight: 0}}>
                            <div style={{padding: '10px 20px', borderBottom: '1px solid var(--border-2)', flexShrink: 0}}>
                                <div className="exec-tabs" style={{display: 'flex', gap: 4, flexWrap: 'wrap'}}>
                                    {(taskData.agent_results || []).map(r => {
                                        const agent = agentMap[r.agent_id] || {};
                                        return (
                                            <button key={r.agent_id}
                                                    className={`tab ${activeTab === r.agent_id ? 'active' : ''}`}
                                                    onClick={() => { userSelectedTabRef.current = true; setActiveTab(r.agent_id); }}
                                                    style={{display: 'flex', alignItems: 'center', gap: 6, padding: '6px 10px'}}>
                                                {r.status === 'running' && <i className="bi bi-arrow-repeat spin" style={{fontSize: 10}}/>}
                                                {r.status === 'completed' && <i className="bi bi-check-circle-fill" style={{fontSize: 10, color: '#22c55e'}}/>}
                                                {r.status === 'failed' && <i className="bi bi-x-circle-fill" style={{fontSize: 10, color: '#ef4444'}}/>}
                                                {r.status === 'pending' && <i className="bi bi-circle" style={{fontSize: 10, color: 'var(--text-3)'}}/>}
                                                {r.status === 'cancelled' && <i className="bi bi-stop-circle" style={{fontSize: 10, color: '#f59e0b'}}/>}
                                                {agent.hostname || r.agent_name || r.agent_id.slice(0, 8)}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', padding: '16px 20px'}}>
                                {(() => {
                                    const currentAgentResults = taskData.agent_results || [];
                                    const activeAgentResult = currentAgentResults.find(r => r.agent_id === activeTab);
                                    if (activeAgentResult) {
                                        const agent = agentMap[activeAgentResult.agent_id] || {};
                                        return (
                                            <div>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 12, marginBottom: 12}}>
                                                    <span style={{fontSize: 13, fontWeight: 700}}>
                                                        {agent.hostname || activeAgentResult.agent_name || activeAgentResult.agent_id}
                                                    </span>
                                                    {activeAgentResult.agent_ip && (
                                                        <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                                            {activeAgentResult.agent_ip}
                                                        </span>
                                                    )}
                                                    <span className={`exec-status ${activeAgentResult.status}`}
                                                          style={{fontSize: 11, padding: '3px 8px', borderRadius: 4, fontWeight: 600,
                                                                  ...(activeAgentResult.status === 'cancelled'
                                                                      ? {background: 'rgba(245,158,11,0.12)', color: '#f59e0b'} : {})}}>
                                                        {activeAgentResult.status === 'running' && <i className="bi bi-arrow-repeat spin" style={{marginRight: 4}}/>}
                                                        {STATUS_LABELS[activeAgentResult.status] || activeAgentResult.status}
                                                    </span>
                                                    {activeAgentResult.duration_ms > 0 && (
                                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                            {(activeAgentResult.duration_ms / 1000).toFixed(1)}s
                                                        </span>
                                                    )}
                                                </div>
                                                {(activeAgentResult.output || activeAgentResult.error) ? (
                                                    <div>
                                                        {activeAgentResult.output && (
                                                            <div style={{marginBottom: 12}}>
                                                                <CodeBlockViewer label="输出:" text={activeAgentResult.output} maxHeight={300} />
                                                            </div>
                                                        )}
                                                        {activeAgentResult.error && (
                                                            <CodeBlockViewer label="错误:" tone="error" text={activeAgentResult.error} maxHeight={300} />
                                                        )}
                                                        {activeAgentResult.return_code !== null && activeAgentResult.return_code !== undefined && (
                                                            <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 8}}>
                                                                返回码: {activeAgentResult.return_code}
                                                            </div>
                                                        )}
                                                    </div>
                                                ) : (
                                                    <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                                        {activeAgentResult.status === 'pending' && <span><i className="bi bi-hourglass-split"/> 等待执行...</span>}
                                                        {activeAgentResult.status === 'running' && <span><i className="bi bi-arrow-repeat spin"/> 正在执行...</span>}
                                                        {activeAgentResult.status === 'completed' && <span><i className="bi bi-check-circle"/> 执行完成，无输出</span>}
                                                        {activeAgentResult.status === 'failed' && <span><i className="bi bi-x-circle"/> 执行失败</span>}
                                                        {activeAgentResult.status === 'cancelled' && <span><i className="bi bi-stop-circle"/> 已取消执行</span>}
                                                    </div>
                                                )}
                                            </div>
                                        );
                                    }
                                    if (currentAgentResults.length > 0) {
                                        return (
                                            <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                                请选择一个Agent标签查看执行结果
                                            </div>
                                        );
                                    }
                                    return null;
                                })()}
                            </div>
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
}
