import React, {useState, useEffect, useRef, useCallback} from 'react';
import {usePersistedState} from '../hooks';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import Modal from '../components/Modal';
import SSHTerminal from '../components/SSHTerminal';
import CommandBlacklistPanel from '../components/CommandBlacklistPanel';
import TagInput from '../components/TagInput';
import {loadConfig, getFlaskApiBase, getCmdbApiBase} from '../config';
import NoPermissionPage from '../components/NoPermissionPage';
import {getStoredAuthToken} from '../api';


export default function HostList() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [hosts, setHosts] = useState([]);
    const [apiBase, setApiBase] = useState('');
    const [cmdbBase, setCmdbBase] = useState('');
    const [loading, setLoading] = useState(true);
    const [noPermission, setNoPermission] = useState(null);
    const [showModal, setShowModal] = useState(false);
    const [page, setPage] = usePersistedState('hostListPage', 1);
    const [totalPages, setTotalPages] = useState(1);
    const [total, setTotal] = useState(0);
    const [perPage, setPerPage] = usePersistedState('hostListPerPage', 10);
    const [editingHost, setEditingHost] = useState(null);
    const [inspectTasks, setInspectTasks] = useState({});
    const [sshHost, setSshHost] = useState(null);
    const [sshOpen, setSshOpen] = useState(false);
    const [searchQuery, setSearchQuery] = useState('');
    const [allHosts, setAllHosts] = useState(null);
    const [canViewBlacklist, setCanViewBlacklist] = useState(false);
    const [canSSH, setCanSSH] = useState(true); // 默认放行，待 check-permission 返回后再收紧（与后端 /ws/ssh 的 host:ssh 校验一致）
    const [blacklistOpen, setBlacklistOpen] = useState(false);
    const [viewMode, setViewMode] = useState(() => localStorage.getItem('hostViewMode') || 'card');
    const handleViewMode = (mode) => {
        setViewMode(mode);
        localStorage.setItem('hostViewMode', mode);
    };
    const displayHosts = searchQuery ? (allHosts || hosts) : hosts;
    const filteredHosts = Array.isArray(displayHosts) ? displayHosts.filter(h => {
        if (h.host_type !== 'linux' && h.host_type !== 'windows') return false;
        if (!searchQuery) return true;
        return h.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
            (h.ip_address && h.ip_address.toLowerCase().includes(searchQuery.toLowerCase()));
    }) : [];
    const [formData, setFormData] = useState({
        name: '',
        host_type: 'linux',
        ip_address: '',
        port: '22',
        username: '',
        auth_type: 'password',
        password: '',
        private_key: '',
        tags: ''
    });

    useEffect(() => {
        loadConfig().then(() => {
            setApiBase(getFlaskApiBase());
            setCmdbBase(getCmdbApiBase());
        });
    }, []);

    useEffect(() => {
        if (!cmdbBase) return;
        (async () => {
            try {
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=host&resource_id=*&permission=host:read`, {
                    headers: getAuthHeaders(),
                });
                if (res.ok) {
                    const data = await res.json();
                    if (!data.allowed) {
                        setNoPermission(true);
                        setLoading(false);
                        return;
                    }
                }
            } catch (_) {}
        })();
    }, [cmdbBase]);

    useEffect(() => {
        if (!cmdbBase) return;
        (async () => {
            try {
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=platform-config&resource_id=command_blacklist&permission=command-blacklist:read`, {                    headers: getAuthHeaders(),
                });
                if (res.ok) {
                    const data = await res.json();
                    setCanViewBlacklist(!!data.allowed);
                } else {
                    setCanViewBlacklist(false);
                }
            } catch (_) {
                setCanViewBlacklist(false);
            }
        })();
    }, [cmdbBase]);

    useEffect(() => {
        if (!cmdbBase) return;
        (async () => {
            try {
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=host&resource_id=*&permission=host:ssh`, {
                    headers: getAuthHeaders(),
                });
                if (res.ok) {
                    const data = await res.json();
                    setCanSSH(!!data.allowed);
                }
            } catch (_) {}
        })();
    }, [cmdbBase]);

    useEffect(() => {
        if (!cmdbBase) return;
        fetchHosts(page, perPage);
    }, [cmdbBase]);

    const fetchAllHosts = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const firstResp = await fetch(`${cmdbBase}/api/hosts?page=1&per_page=200&host_type=linux,windows`, {headers: getAuthHeaders()});
            if (!firstResp.ok) return;
            const firstData = await firstResp.json();
            if (!firstData || !Array.isArray(firstData.hosts)) return;
            let all = [...firstData.hosts];
            const totalPages = firstData.pages || 1;
            if (totalPages > 1) {
                const pages = [];
                for (let p = 2; p <= totalPages; p++) {
                    pages.push(p);
                }
                const results = await Promise.all(pages.map(p =>
                    fetch(`${cmdbBase}/api/hosts?page=${p}&per_page=200&host_type=linux,windows`, {headers: getAuthHeaders()})
                        .then(r => r.ok ? r.json() : null)
                ));
                results.forEach(r => {
                    if (r && Array.isArray(r.hosts)) all.push(...r.hosts);
                });
            }
            setAllHosts(all);
        } catch (_) {}
    }, [cmdbBase]);

    useEffect(() => {
        if (searchQuery) {
            fetchAllHosts();
        } else {
            setAllHosts(null);
        }
    }, [searchQuery, fetchAllHosts]);

    const fetchInspectTasks = useCallback(async () => {
        if (!apiBase) return;
        try {
            const resp = await fetch(`${apiBase}/api/inspect-tasks`, {headers: getAuthHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                const taskMap = {};
                (data.tasks || []).forEach(t => {
                    if (!taskMap[t.host_id] || new Date(t.created_at) > new Date(taskMap[t.host_id].created_at)) {
                        taskMap[t.host_id] = t;
                    }
                });
                setInspectTasks(taskMap);
            }
        } catch (_) {}
    }, [apiBase]);

    useEffect(() => {
        if (!apiBase) return;
        fetchInspectTasks();
        const interval = setInterval(fetchInspectTasks, 5000);
        return () => clearInterval(interval);
    }, [apiBase, fetchInspectTasks]);

    const getAuthHeaders = () => {
        const token = getStoredAuthToken();
        return token ? {'Authorization': `Bearer ${token}`} : {};
    };

    const fetchHosts = async (p = 1, pp) => {
        const pp_ = pp !== undefined ? pp : perPage;
        try {
            setLoading(true);
            const response = await fetch(`${cmdbBase}/api/hosts?page=${p}&per_page=${pp_}&host_type=linux,windows`, {headers: getAuthHeaders()});
            if (response.status === 403) {
                setNoPermission(true);
                return;
            }
            if (response.ok) {
                setNoPermission(false);
                const data = await response.json();
                if (data && Array.isArray(data.hosts)) {
                    setHosts(data.hosts);
                    setTotal(data.total);
                    setTotalPages(data.pages);
                    setPage(data.page);
                }
            }
        } catch (err) {
            console.error('获取主机列表失败:', err);
        } finally {
            setLoading(false);
        }
    };

    const PWD_PLACEHOLDER = '••••••••';

    const handleOpenModal = (host = null) => {
        if (host) {
            setEditingHost(host);
            setFormData({
                name: host.name,
                host_type: host.host_type || 'linux',
                ip_address: host.ip_address,
                port: String(host.port || 22),
                username: host.username,
                auth_type: host.auth_type,
                password: host.has_password ? PWD_PLACEHOLDER : '',
                private_key: host.has_private_key ? PWD_PLACEHOLDER : '',
                key_passphrase: host.has_key_passphrase ? PWD_PLACEHOLDER : '',
                tags: host.tags || ''
            });
        } else {
            setEditingHost(null);
            setFormData({
                name: '',
                host_type: 'linux',
                ip_address: '',
                port: '22',
                username: '',
                auth_type: 'password',
                password: '',
                private_key: '',
                key_passphrase: '',
                tags: ''
            });
        }
        setShowModal(true);
    };

    const handleCloseModal = () => {
        setShowModal(false);
        setEditingHost(null);
    };

    const handleSubmit = async (e) => {
        e.preventDefault();
        try {
            const url = editingHost
                ? `${cmdbBase}/api/hosts/${editingHost.id}`
                : `${cmdbBase}/api/hosts`;
            const method = editingHost ? 'PUT' : 'POST';

            const body = {...formData};
            body.port = parseInt(body.port) || 22;
            if (editingHost) {
                if (body.password === PWD_PLACEHOLDER) body.password = '';
                if (body.private_key === PWD_PLACEHOLDER) body.private_key = '';
                if (body.key_passphrase === PWD_PLACEHOLDER) body.key_passphrase = '';
            }

            const response = await fetch(url, {
                method,
                headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
                body: JSON.stringify(body)
            });

            if (response.ok) {
                handleCloseModal();
                if (editingHost) {
                    const updated = await response.json();
                    const hostData = updated.host || updated;
                    setHosts(prev => {
                        const idx = prev.findIndex(h => h.id === editingHost.id);
                        if (idx === -1) return prev;
                        const next = [...prev];
                        next[idx] = {...next[idx], ...hostData};
                        return next;
                    });
                } else {
                    fetchHosts(page, perPage);
                }
            } else {
                const data = await response.json();
                alert(data.error || '操作失败');
            }
        } catch (err) {
            console.error('保存主机失败:', err);
            alert('保存失败');
        }
    };

    const handleDelete = async (e, hostId) => {
        e.preventDefault();
        e.stopPropagation();
        if (!confirm('确定要删除这个主机吗？')) return;
        try {
            const response = await fetch(`${cmdbBase}/api/hosts/${hostId}`, {
                method: 'DELETE',
                headers: getAuthHeaders(),
            });
            if (response.ok) {
                fetchHosts(page, perPage);
            }
        } catch (err) {
            console.error('删除主机失败:', err);
        }
    };

    const handleInspect = async (host) => {
        if (!apiBase) return;
        if (!window.confirm(`确定要对 ${host.name} (${host.ip_address}) 执行AI巡检吗？`)) return;
        try {
            const resp = await fetch(`${apiBase}/api/hosts/${host.id}/inspect`, {
                method: 'POST',
                headers: getAuthHeaders(),
            });
            if (resp.status === 403) {
                const err = await resp.json().catch(() => ({error: '无权限执行AI巡检'}));
                alert(`⚠️ 权限不足: ${err.error || '无权限执行AI巡检'}`);
                return;
            }
            if (!resp.ok) {
                const err = await resp.json().catch(() => ({error: '巡检启动失败'}));
                alert(err.error);
                return;
            }
            const data = await resp.json();
            setInspectTasks(prev => ({
                ...prev,
                [host.id]: {host_id: host.id, host_name: host.name, host_ip: host.ip_address, status: 'running', id: data.task_id}
            }));
        } catch (err) {
            alert(`巡检启动失败: ${err.message}`);
        }
    };

    const handleCancelInspect = async (host, e) => {
        e?.stopPropagation();
        if (!window.confirm(`确定要取消对 ${host.name} (${host.ip_address}) 的AI巡检吗？`)) return;
        try {
            const resp = await fetch(`${apiBase}/api/hosts/${host.id}/inspect/cancel`, {
                method: 'POST',
                headers: getAuthHeaders(),
            });
            if (resp.ok) {
                setInspectTasks(prev => ({
                    ...prev,
                    [host.id]: {...prev[host.id], status: 'cancelled'}
                }));
            } else {
                const err = await resp.json().catch(() => ({error: '取消失败'}));
                alert(err.error);
            }
        } catch (err) {
            alert(`取消失败: ${err.message}`);
        }
    };

    const handleForceCompleteInspect = async (host, e) => {
        e?.stopPropagation();
        if (!window.confirm(`强制将 ${host.name} 的巡检任务标记为已完成？`)) return;
        const taskId = inspectTasks[host.id]?.id;
        if (!taskId) {
            setInspectTasks(prev => ({...prev, [host.id]: undefined}));
            return;
        }
        try {
            await fetch(`${cmdbBase}/api/inspect-tasks/${taskId}`, {
                method: 'PATCH',
                headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
                body: JSON.stringify({status: 'failed', error: '手动强制完成'}),
            });
        } catch (_) {}
        setInspectTasks(prev => ({...prev, [host.id]: undefined}));
    };

    const viewInspectResult = (task) => {
        if (task.status === 'running') return;
        navigate(`/tasks/history?tab=inspect`);
    };

    const handleOpenSSH = (host) => {
        if (!canSSH) {
            window.alert('您没有 SSH 连接权限（host:ssh），请联系管理员分配。');
            return;
        }
        if (!window.confirm(`确定要 SSH 登录到 ${host.name} (${host.ip_address}) 吗？`)) {
            return;
        }
        setSshHost(host);
        setSshOpen(true);
    };

    const closeSSH = () => {
        if (!window.confirm('确定要断开 SSH 连接吗？')) {
            return;
        }
        setSshOpen(false);
        setSshHost(null);
    };

    const handleLogout = async () => {
        await logout();
        navigate('/login', {replace: true});
    };

    if (!user) return <Navigate to="/login" replace/>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="主机管理"
                    subtitle="管理远程主机连接"
                    brandIcon="bi bi-laptop"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat host-list-page">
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
                title="主机管理"
                subtitle="管理远程主机连接"
                brandIcon="bi bi-laptop"
                message="您没有访问主机管理的权限，请联系管理员"
                returnPath="/chat"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="主机管理"
                subtitle="管理远程主机连接"
                brandIcon="bi bi-laptop"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />

            <div className="app-content wrap-flat host-list-page">
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    padding: '20px 20px 8px 20px',
                    flex: 1,
                    minHeight: 0,
                    overflow: 'hidden',
                    display: 'flex',
                    flexDirection: 'column',
                }}>
                <div className="host-sticky-header" style={{background: 'transparent'}}>
                    <div className="host-filters">
                        <div className="host-search-box">
                            <span className="search-icon">
                                <i className="bi bi-search"></i>
                            </span>
                            <input
                                type="text"
                                placeholder="搜索主机..."
                                value={searchQuery}
                                onChange={e => setSearchQuery(e.target.value)}
                                className="host-search-input"
                            />
                        </div>

                        <button className="btn btn-default" onClick={() => handleOpenModal()}>
                            <i className="bi bi-plus-circle"></i> 新建主机
                        </button>

                        {canViewBlacklist && (
                            <button className="btn btn-default" onClick={() => setBlacklistOpen(true)}>
                                <i className="bi bi-x-circle"></i> 命令黑名单
                            </button>
                        )}

                        <div className="view-toggle">
                            <button className={`view-toggle-btn ${viewMode === 'list' ? 'active' : ''}`} onClick={() => handleViewMode('list')} title="列表展示">
                                <i className="bi bi-list-ul"/>
                            </button>
                            <button className={`view-toggle-btn ${viewMode === 'card' ? 'active' : ''}`} onClick={() => handleViewMode('card')} title="卡片展示">
                                <i className="bi bi-grid-3x3-gap-fill"/>
                            </button>
                        </div>
                    </div>
                </div>

                <div className="host-scroll-content">
                {loading ? (
                    <div className="loading-container">
                        <div className="loading-spinner"></div>
                        <p>加载中...</p>
                    </div>
                ) : hosts.length === 0 ? (
                    <div className="empty-state">
                        <div className="empty-icon">🖥️</div>
                        <h3>暂无主机</h3>
                        <p>点击上方按钮添加第一个主机</p>
                    </div>
                ) : filteredHosts.length === 0 ? (
                    <div className="empty-state">
                        <div className="empty-icon">🔍</div>
                        <h3>未找到匹配的主机</h3>
                        <p>尝试使用其他关键词搜索</p>
                    </div>
                ) : viewMode === 'card' ? (
                    <div className="inspection-card-grid">
                        {filteredHosts.map((host, index) => (
                            <div key={host.id} className="inspection-card" style={{animationDelay: `${0.04 * index}s`}}>
                                <div className="inspection-card-header">
                                    <div className="inspection-card-icon">
                                        <i className="bi bi-laptop" style={{fontSize: 22}}/>
                                    </div>
                                    <div className="inspection-card-info">
                                        <div className="inspection-card-name">{host.name}</div>
                                        <div className="inspection-card-meta">
                                            <span className="host-item-badge badge-ssh" style={{fontSize: 10, padding: '1px 6px'}}>{host.ip_address}</span>
                                            <span className="host-item-badge" style={{fontSize: 10, padding: '1px 6px', background: host.host_type === 'windows' ? 'rgba(59, 130, 246, 0.1)' : host.host_type === 'other' ? 'rgba(245, 158, 11, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: host.host_type === 'windows' ? '#3b82f6' : host.host_type === 'other' ? '#f59e0b' : 'rgb(34, 197, 94)', borderRadius: 4}}>
                                                {host.host_type === 'windows' ? 'Windows' : host.host_type === 'other' ? '其他设备' : 'Linux'}
                                            </span>
                                            <span className="host-item-badge" style={{fontSize: 10, padding: '1px 6px', background: 'rgba(239, 68, 68, 0.12)', color: '#ef4444', borderRadius: 4}}>
                                                {host.auth_type === 'password' ? '密码' : '密钥'}
                                            </span>
                                        </div>
                                    </div>
                                </div>
                                <div className="inspection-card-body">
                                    <div className="inspection-card-detail" style={{
                                        overflow: 'hidden',
                                        display: '-webkit-box',
                                        WebkitLineClamp: 3,
                                        WebkitBoxOrient: 'vertical',
                                        lineHeight: 1.5,
                                        maxHeight: '4.5em',
                                        cursor: 'pointer',
                                    }}>
                                    </div>
                                    <div className="inspection-card-detail">
                                        <i className="bi bi-person" style={{marginRight: 4, fontSize: 11}}/>
                                        {host.username || '—'} · 端口 {host.port}
                                    </div>
                                    <div style={{display: 'flex', gap: 4, marginTop: 4, flexWrap: 'wrap'}}>
                                        {host.tags && host.tags.split(',').map((tag, i) => (
                                            <span key={i} className="host-item-badge badge-amber" style={{fontSize: 10, padding: '1px 6px'}}>
                                                {tag.trim()}
                                            </span>
                                        ))}
                                    </div>
                                </div>
                                <div className="inspection-card-actions" onClick={e => e.stopPropagation()} style={{flexWrap: 'nowrap', gap: 2, justifyContent: 'space-between'}}>
                                    <button className="btn" onClick={() => handleOpenSSH(host)} title="AI SSH" style={{fontSize: 11, padding: '3px 5px', background: 'none', color: 'var(--text)', whiteSpace: 'nowrap'}}>
                                        <i className="bi bi-terminal" style={{color: 'rgb(16, 185, 129)'}}/> WebSSH
                                    </button>
                                    {inspectTasks[host.id]?.status === 'running' ? (
                                        <>
                                            <span title="巡检中" style={{display: 'inline-flex', alignItems: 'center', gap: 4, fontSize: 11, color: '#d97706', whiteSpace: 'nowrap'}}>
                                                <i className="bi bi-arrow-repeat spin"/> 巡检中
                                            </span>
                                            <button className="btn" onClick={(e) => handleCancelInspect(host, e)} title="取消巡检" style={{fontSize: 11, padding: '3px 5px', background: 'none', color: '#d97706'}}>
                                                <i className="bi bi-stop-fill"/>
                                            </button>
                                            <button className="btn" onClick={(e) => handleForceCompleteInspect(host, e)} title="强制清除" style={{fontSize: 11, padding: '3px 5px', background: 'none', color: '#6b7280'}}>
                                                <i className="bi bi-x-circle-fill"/>
                                            </button>
                                        </>
                                    ) : (
                                        <button className="btn" onClick={() => handleInspect(host)} title="AI巡检" style={{fontSize: 11, padding: '3px 5px', background: 'none', color: 'var(--text)', whiteSpace: 'nowrap'}}>
                                            <i className="bi bi-send-check-fill" style={{color: 'rgb(59, 130, 246)'}}/> AI巡检
                                        </button>
                                    )}
                                    <button className="btn" onClick={() => handleOpenModal(host)} title="编辑"
                                        style={{fontSize: 11, padding: '3px 5px', background: 'none', color: 'var(--text)', whiteSpace: 'nowrap'}}>
                                        <i className="bi bi-pencil-fill" style={{color: 'rgb(107, 114, 128)'}}/> 编辑
                                    </button>
                                    <button className="btn" onClick={(e) => handleDelete(e, host.id)} title="删除" style={{fontSize: 11, padding: '3px 5px', background: 'none', color: '#ef4444', whiteSpace: 'nowrap'}}>
                                        <i className="bi bi-trash-fill"/> 删除
                                    </button>
                                </div>
                            </div>
                        ))}
                    </div>
                ) : (
                    <div className="host-list-container">
                        <div className="host-card-list">
                            {filteredHosts.map((host, index) => (
                                <div key={host.id} className="host-item" style={{animationDelay: `${0.04 * index}s`}}>
                                    <div className="host-item-row-top">
                                        <span className="host-item-name">
                                            <i className="bi bi-laptop" style={{marginRight: 6, fontSize: 13}}/>
                                            {host.name}
                                        </span>
                                        <span className="host-item-badge badge-ssh">{host.ip_address}</span>
                                        {host.tags && host.tags.split(',').map((tag, i) => (
                                            <span key={i} className="host-item-badge badge-amber" style={{marginRight: 4}}>
                                                {tag.trim()}
                                            </span>
                                        ))}
                                        <span className="host-item-badge" style={{background: 'rgba(239, 68, 68, 0.12)', color: '#ef4444', borderRadius: 4}}>
                                            {host.auth_type === 'password' ? '密码' : '密钥'}
                                        </span>
                                        <span className="host-item-badge" style={{fontSize: 10, background: host.host_type === 'windows' ? '#dbeafe' : host.host_type === 'other' ? '#fef3c7' : 'rgba(34, 197, 94, 0.1)', color: host.host_type === 'windows' ? '#2563eb' : host.host_type === 'other' ? '#d97706' : 'rgb(34, 197, 94)', borderRadius: 4}}>
                                            {host.host_type === 'windows' ? 'Windows' : host.host_type === 'other' ? '其他设备' : 'Linux'}
                                        </span>
                                        {inspectTasks[host.id]?.status === 'running' ? (
                                            <span className="host-item-badge badge-yellow">
                                                <i className="bi bi-arrow-repeat spin"/> 巡检中
                                            </span>
                                        ) : null}
                                    </div>
                                    <div className="host-item-row-bottom">
                                        <div className="host-item-meta">
                                            <div className="host-item-meta-cell">
                                                <span className="meta-label">用户名</span>
                                                <span className="meta-val">{host.username || '—'}</span>
                                            </div>
                                            <div className="host-item-meta-cell">
                                                <span className="meta-label">端口</span>
                                                <span className="meta-val">{host.port}</span>
                                            </div>
                                        </div>
                                        <div className="host-item-actions" onClick={e => e.stopPropagation()}>
                                            <button className="btn-icon" onClick={() => handleOpenSSH(host)} title="AI SSH" style={{color: 'rgb(16, 185, 129)'}}>
                                                <i className="bi bi-terminal"/> WebSSH
                                            </button>
                                            {inspectTasks[host.id]?.status === 'running' ? (
                                                <>
                                                    <button className="btn-icon" onClick={(e) => handleCancelInspect(host, e)} title="取消巡检" style={{color: '#d97706'}}>
                                                        <i className="bi bi-stop-fill"/> 取消巡检
                                                    </button>
                                                    <button className="btn-icon" onClick={(e) => handleForceCompleteInspect(host, e)} title="强制清除" style={{color: '#6b7280'}}>
                                                        <i className="bi bi-x-circle-fill"/> 强制清除
                                                    </button>
                                                </>
                                            ) : (
                                                <button className="btn-icon" onClick={() => handleInspect(host)} title="AI巡检" style={{color: 'rgb(59, 130, 246)'}}>
                                                    <i className="bi bi-send-check-fill"/> AI巡检
                                                </button>
                                            )}
                                            <button className="btn-icon" onClick={() => handleOpenModal(host)} title="编辑">
                                                <i className="bi bi-pencil-fill"/> 编辑
                                            </button>
                                            <button className="btn-icon btn-danger" onClick={(e) => handleDelete(e, host.id)} title="删除">
                                                <i className="bi bi-trash-fill"/> 删除
                                            </button>
                                        </div>
                                    </div>
                                </div>
                            ))}
                        </div>
                    </div>
                )}
                </div>

                {hosts.length > 0 && (
                    <div className="pagination host-fixed-pagination">
                        <span className="pagination-info">第 {page}/{totalPages} 页，共 {total} 条</span>
                        <select className="pagination-size-select"
                                value={perPage}
                                onChange={(e) => {
                                    const v = Number(e.target.value);
                                    setPerPage(v);
                                    fetchHosts(1, v);
                                }}>
                            <option value={10}>10 条</option>
                            <option value={20}>20 条</option>
                            <option value={50}>50 条</option>
                            <option value={100}>100 条</option>
                        </select>
                        <div>
                            <button className="btn-sm" disabled={page <= 1}
                                    onClick={() => fetchHosts(page - 1, perPage)}>上一页
                            </button>
                            <button className="btn-sm" style={{marginLeft: 8}}
                                    disabled={page >= totalPages}
                                    onClick={() => fetchHosts(page + 1, perPage)}>下一页
                            </button>
                        </div>
                    </div>
                )}
                </div>

                {sshOpen && (
                    <div className="inspect-drawer-overlay">
                        <div className="inspect-drawer" onClick={(e) => e.stopPropagation()}
                             style={{width: 800}}>
                            <div className="inspect-drawer-header">
                                <h3>AI SSH — {sshHost?.name}</h3>
                                <span style={{fontSize: 12, color: 'var(--text-3)', marginLeft: 8}}>
                                    {sshHost?.ip_address}:{sshHost?.port}
                                </span>
                                <button className="inspect-drawer-close" onClick={closeSSH}>✕</button>
                            </div>
                            <div className="inspect-drawer-body" style={{padding: 0, height: 'calc(100vh - 120px)'}}>
                                {sshHost && (
                                    <SSHTerminal host={sshHost} apiBase={apiBase} onClose={closeSSH} user={user}/>
                                )}
                            </div>
                        </div>
                    </div>
                )}

                <Modal
                    open={showModal}
                    title={editingHost ? '编辑主机' : '添加主机'}
                    onClose={handleCloseModal}
                    width={760}
                    closeOnOverlay={false}
                    icon={<i className="bi bi-laptop"/>}
                >
                    <form onSubmit={handleSubmit} className="modal-form">
                        <div className="form-row">
                            <div className="form-group">
                                <label>主机名称 <span style={{color: '#ef4444'}}>*</span></label>
                                <input
                                    type="text"
                                    value={formData.name}
                                    onChange={(e) => setFormData({...formData, name: e.target.value})}
                                    placeholder="例如：生产服务器"
                                    required
                                />
                            </div>
                            <div className="form-group">
                                <label>主机类型</label>
                                <select
                                    value={formData.host_type}
                                    onChange={(e) => setFormData({...formData, host_type: e.target.value})}
                                >
                                    <option value="linux">Linux</option>
                                    <option value="windows">Windows</option>
                                    <option value="other">其他设备</option>
                                </select>
                            </div>
                        </div>
                        <div className="form-row">
                            <div className="form-group">
                                <label>IP地址 <span style={{color: '#ef4444'}}>*</span></label>
                                <input
                                    type="text"
                                    value={formData.ip_address}
                                    onChange={(e) => setFormData({...formData, ip_address: e.target.value})}
                                    placeholder="192.168.1.100"
                                    required
                                />
                            </div>
                            <div className="form-group">
                                <label>端口</label>
                                <input
                                    type="number"
                                    value={formData.port}
                                    onChange={(e) => setFormData({...formData, port: e.target.value})}
                                    placeholder="22"
                                />
                            </div>
                        </div>
                        <div className="form-row">
                            <div className="form-group">
                                <label>用户名 <span style={{color: '#ef4444'}}>*</span></label>
                                <input
                                    type="text"
                                    value={formData.username}
                                    onChange={(e) => setFormData({...formData, username: e.target.value})}
                                    placeholder="root"
                                    required
                                />
                            </div>
                            <div className="form-group">
                                <label>认证方式</label>
                                <select
                                    value={formData.auth_type}
                                    onChange={(e) => setFormData({...formData, auth_type: e.target.value})}
                                >
                                    <option value="password">密码认证</option>
                                    <option value="key">密钥认证</option>
                                </select>
                            </div>
                        </div>
                        {formData.auth_type === 'key' && (
                            <div className="form-group">
                                <label>私钥内容</label>
                                <textarea
                                    value={formData.private_key}
                                    onChange={(e) => setFormData({...formData, private_key: e.target.value})}
                                    placeholder="-----BEGIN RSA PRIVATE KEY-----"
                                    rows={4}
                                />
                            </div>
                        )}
                        <div className="form-row">
                            {formData.auth_type === 'password' ? (
                                <div className="form-group">
                                    <label>密码</label>
                                    <input
                                        type="password"
                                        value={formData.password}
                                        onChange={(e) => setFormData({...formData, password: e.target.value})}
                                        placeholder={editingHost ? '留空则不修改' : '请输入密码'}
                                    />
                                </div>
                            ) : (
                                <div className="form-group">
                                    <label>私钥密码短语（可选）</label>
                                    <input
                                        type="password"
                                        value={formData.key_passphrase || ''}
                                        onChange={(e) => setFormData({...formData, key_passphrase: e.target.value})}
                                        placeholder="如果私钥有密码短语请在此输入"
                                    />
                                </div>
                            )}
                            <div className="form-group">
                                <label>标签</label>
                                <TagInput
                                    value={formData.tags}
                                    onChange={(val) => setFormData({...formData, tags: val})}
                                    placeholder="输入标签后按回车"
                                    fetchTags={async () => {
                                        try {
                                            const res = await fetch(`${cmdbBase}/api/hosts/tags`, {
                                                headers: getAuthHeaders()
                                            });
                                            const data = await res.json();
                                            return data.tags || [];
                                        } catch (e) {
                                            return [];
                                        }
                                    }}
                                />
                            </div>
                        </div>
                        <div className="modal-actions">
                            <button type="button" className="btn" onClick={handleCloseModal}>
                                取消
                            </button>
                            <button type="submit" className="btn btn-default">
                                <i className="bi bi-pencil-square"></i>
                                {editingHost ? '保存修改' : '添加主机'}
                            </button>
                        </div>
                    </form>
                </Modal>

                <Modal
                    open={blacklistOpen}
                    onClose={() => setBlacklistOpen(false)}
                    width={760}
                    closeOnOverlay={false}
                >
                    {blacklistOpen && <CommandBlacklistPanel embedded/>}
                </Modal>
            </div>
        </div>
    );
}
