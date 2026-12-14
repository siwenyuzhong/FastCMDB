import React, {useState, useEffect} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getStoredAuthToken} from '../api';
import {loadConfig, getCmdbApiBase} from '../config';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';

function apiGet(path) {
    const token = getStoredAuthToken();
    const base = getCmdbApiBase();
    return fetch(`${base}${path}`, {
        headers: token ? {Authorization: `Bearer ${token}`} : {},
    }).then(r => {
        if (!r.ok) throw new Error(r.statusText);
        return r.json();
    });
}

function apiPost(path, body) {
    const token = getStoredAuthToken();
    const base = getCmdbApiBase();
    return fetch(`${base}${path}`, {
        method: 'POST',
        headers: {'Content-Type': 'application/json', ...(token ? {Authorization: `Bearer ${token}`} : {})},
        body: JSON.stringify(body),
    }).then(r => {
        if (!r.ok) throw new Error(r.statusText);
        return r.json();
    });
}

function apiPut(path, body) {
    const token = getStoredAuthToken();
    const base = getCmdbApiBase();
    return fetch(`${base}${path}`, {
        method: 'PUT',
        headers: {'Content-Type': 'application/json', ...(token ? {Authorization: `Bearer ${token}`} : {})},
        body: JSON.stringify(body),
    }).then(r => {
        if (!r.ok) throw new Error(r.statusText);
        return r.json();
    });
}

function apiDelete(path) {
    const token = getStoredAuthToken();
    const base = getCmdbApiBase();
    return fetch(`${base}${path}`, {
        method: 'DELETE',
        headers: token ? {Authorization: `Bearer ${token}`} : {},
    }).then(r => {
        if (!r.ok) throw new Error(r.statusText);
        return r.json();
    });
}

export default function InternalMessageManagement() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const [messages, setMessages] = useState([]);
    const [loading, setLoading] = useState(true);
    const [showCreate, setShowCreate] = useState(false);
    const [title, setTitle] = useState('');
    const [content, setContent] = useState('');
    const [fontColor, setFontColor] = useState('');
    const [submitting, setSubmitting] = useState(false);
    const [noPermission, setNoPermission] = useState(null);
    const [canCreate, setCanCreate] = useState(false);
    const [canUpdate, setCanUpdate] = useState(false);
    const [canDelete, setCanDelete] = useState(false);

    const loadMessages = () => {
        setLoading(true);
        apiGet('/api/internal-messages').then(data => {
            setMessages(data.items || []);
        }).catch(() => {
        }).finally(() => setLoading(false));
    };

    useEffect(() => {
        loadConfig().then(() => {
            const cmdbBase = getCmdbApiBase();
            const token = getStoredAuthToken();
            const headers = token ? {Authorization: `Bearer ${token}`} : {};
            (async () => {
                try {
                    const [readRes, createRes, updateRes, delRes] = await Promise.all([
                        fetch(`${cmdbBase}/api/check-permission?resource_type=internal-message&resource_id=*&permission=internal-message:read`, {headers}),
                        fetch(`${cmdbBase}/api/check-permission?resource_type=internal-message&resource_id=*&permission=internal-message:create`, {headers}),
                        fetch(`${cmdbBase}/api/check-permission?resource_type=internal-message&resource_id=*&permission=internal-message:update`, {headers}),
                        fetch(`${cmdbBase}/api/check-permission?resource_type=internal-message&resource_id=*&permission=internal-message:delete`, {headers}),
                    ]);
                    for (const r of [readRes, createRes, updateRes, delRes]) {
                    }
                    const [read, create, update, del] = await Promise.all([
                        readRes.json(), createRes.json(), updateRes.json(), delRes.json()
                    ]);
                    if (!read.allowed) {
                        setNoPermission(true);
                        return;
                    }
                    setNoPermission(false);
                    setCanCreate(create.allowed);
                    setCanUpdate(update.allowed);
                    setCanDelete(del.allowed);
                    loadMessages();
                } catch { setNoPermission(true); }
            })();
        });
    }, []);

    const handleCreate = async () => {
        if (!title.trim() || !content.trim()) return;
        setSubmitting(true);
        try {
            await apiPost('/api/internal-messages', {
                title: title.trim(),
                content: content.trim(),
                font_color: fontColor
            });
            setTitle('');
            setContent('');
            setFontColor('');
            setShowCreate(false);
            loadMessages();
        } catch (err) {
            alert('创建失败: ' + err.message);
        } finally {
            setSubmitting(false);
        }
    };

    const handleToggle = async (msg) => {
        const newStatus = msg.status === 'active' ? 'inactive' : 'active';
        try {
            await apiPut(`/api/internal-messages/${msg.id}`, {status: newStatus});
            loadMessages();
        } catch (err) {
            alert('操作失败: ' + err.message);
        }
    };

    const handleDelete = async (msg) => {
        if (!confirm(`确定删除「${msg.title}」？`)) return;
        try {
            await apiDelete(`/api/internal-messages/${msg.id}`);
            loadMessages();
        } catch (err) {
            alert('删除失败: ' + err.message);
        }
    };

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="站内信管理"
                    subtitle="管理站内通知消息"
                    brandIcon="bi bi-envelope-paper"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={() => {
                        logout();
                        navigate('/login');
                    }}
                />
                <div className="app-content wrap-flat idc-page-wrap">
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
                title="站内信管理"
                subtitle="管理站内通知消息"
                brandIcon="bi bi-envelope-paper"
                message="您没有访问站内信管理的权限，请联系管理员"
                returnPath="/platform-config"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={() => {
                    logout();
                    navigate('/login');
                }}
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="站内信管理"
                subtitle="管理站内通知消息"
                brandIcon="bi bi-envelope-paper"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={() => {
                    logout();
                    navigate('/login');
                }}
            />
            <div className="app-content wrap-flat idc-page-wrap">
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    flex: 1,
                    minHeight: 0,
                    overflow: 'hidden',
                    display: 'flex',
                    flexDirection: 'column',
                }}>
                <div className="idc-page">
                    <div className="idc-header">
                        <div className="idc-header-left">
                            <h1><i className="bi bi-envelope-paper"/> 站内信管理</h1>
                            <p style={{margin: '0px', color: 'var(--text-3)', fontSize: '14px'}}>管理站内通知消息，激活的消息将在顶部导航栏展示</p>
                        </div>
                        <div className="idc-header-right">
                            <button className="idc-btn idc-btn-primary" onClick={() => setShowCreate(true)}
                                    disabled={!canCreate} style={{opacity: canCreate ? 1 : 0.5}}>
                                <i className="bi bi-plus-lg"/> 新建消息
                            </button>
                        </div>
                    </div>

                    {showCreate && (
                        <div className="idc-modal-overlay" onClick={() => setShowCreate(false)} style={{zIndex: 2000}}>
                            <div className="idc-modal" onClick={e => e.stopPropagation()} style={{maxWidth: 520}}>
                                <div className="idc-modal-header">
                                    <h3><i className="bi bi-pencil-square"/> 新建站内信</h3>
                                    <button className="idc-btn idc-btn-ghost" onClick={() => setShowCreate(false)}><i
                                        className="bi bi-x-lg"/></button>
                                </div>
                                <div className="idc-modal-body">
                                    <div className="idc-form-group">
                                        <label>标题</label>
                                        <input type="text" value={title} onChange={e => setTitle(e.target.value)}
                                               placeholder="通知标题"/>
                                    </div>
                                    <div className="idc-form-group">
                                        <label>内容</label>
                                        <textarea rows={4} value={content} onChange={e => setContent(e.target.value)}
                                                  placeholder="通知内容" className="idc-textarea"/>
                                    </div>
                                    <div className="idc-form-group">
                                        <label>字体颜色</label>
                                        <div style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                                            <input type="color" value={fontColor || '#ffffff'}
                                                   onChange={e => setFontColor(e.target.value)} style={{
                                                width: 40,
                                                height: 36,
                                                padding: 2,
                                                border: '1px solid var(--border)',
                                                borderRadius: 6,
                                                background: 'var(--bg)',
                                                cursor: 'pointer'
                                            }}/>
                                            <input type="text" value={fontColor}
                                                   onChange={e => setFontColor(e.target.value)}
                                                   placeholder="#ffffff 或留空使用默认颜色" style={{flex: 1}}/>
                                            {fontColor && <button className="idc-btn idc-btn-ghost"
                                                                  onClick={() => setFontColor('')} title="清除颜色"><i
                                                className="bi bi-x"/></button>}
                                        </div>
                                    </div>
                                </div>
                                <div className="idc-modal-footer">
                                    <button className="idc-btn" onClick={() => setShowCreate(false)}>取消</button>
                                    <button className="idc-btn idc-btn-primary" onClick={handleCreate}
                                            disabled={submitting || !title.trim() || !content.trim()}>
                                        {submitting ? '创建中...' : '创建'}
                                    </button>
                                </div>
                            </div>
                        </div>
                    )}

                    <div style={{
                        marginTop: 4,
                    }}>
                        <div style={{
                            maxHeight: 'calc(100vh - 120px)',
                            overflowY: 'auto',
                            padding: 16,
                        }}>
                            <div className="internal-messages-cards-grid">
                                {loading ? (
                                    <div style={{
                                        gridColumn: '1 / -1',
                                        textAlign: 'center',
                                        padding: 40,
                                        color: 'var(--text-3)',
                                    }}>
                                        <i className="bi bi-arrow-repeat spin"/> 加载中...
                                    </div>
                                ) : messages.length === 0 ? (
                                    <div style={{gridColumn: '1 / -1'}}>
                                        <div className="empty-state">
                                            <div className="empty-icon">
                                                <svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 32 32">
                                                    <path d="M0 0h32v32H0z" fill="none" />
                                                    <path fill="currentColor" d="m30 28.6l-2.8-2.8c.5-.8.8-1.8.8-2.8c0-2.8-2.2-5-5-5s-5 2.2-5 5s2.2 5 5 5c1 0 2-.3 2.8-.8l2.8 2.8zM20 23c0-1.7 1.3-3 3-3s3 1.3 3 3s-1.3 3-3 3s-3-1.3-3-3M8 16h10v2H8zm0-6h12v2H8z" />
                                                    <path fill="currentColor" d="m14 27.7l-5.2-2.8C5.8 23.4 4 20.3 4 17V4h20v11h2V4c0-1.1-.9-2-2-2H4c-1.1 0-2 .9-2 2v13c0 4.1 2.2 7.8 5.8 9.7L14 30z" />
                                                </svg>
                                            </div>
                                            <h3>暂无站内信</h3>
                                            <p>点击上方按钮创建第一条站内信</p>
                                        </div>
                                    </div>
                                ) : messages.map((m) => (
                                    <div key={m.id}
                                        onMouseEnter={e => { e.currentTarget.style.borderColor = 'rgb(59 130 246 / .5)'; }}
                                        onMouseLeave={e => { e.currentTarget.style.borderColor = 'var(--border-2)'; }}
                                        style={{
                                        border: '1px solid var(--border-2)',
                                        borderRadius: 10,
                                        overflow: 'hidden',
                                        cursor: 'pointer',
                                        transition: 'border-color 0.2s',
                                    }}>
                                        <div style={{padding: '14px 16px'}}>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8}}>
                                                <span style={{
                                                    fontWeight: 600,
                                                    fontSize: 15,
                                                    color: 'var(--text)',
                                                    maxWidth: 200,
                                                    overflow: 'hidden',
                                                    textOverflow: 'ellipsis',
                                                    whiteSpace: 'nowrap',
                                                    cursor: 'default',
                                                }} title={m.title}>{m.title.length > 20 ? m.title.slice(0, 20) + '...' : m.title}</span>
                                                <span className={`msg-status ${m.status}`} style={{fontSize: 11}}>
                                                    {m.status === 'active' ? '激活' : '停用'}
                                                </span>
                                            </div>
                                            <div style={{
                                                fontSize: 13,
                                                color: 'var(--text-2)',
                                                lineHeight: 1.5,
                                                marginBottom: 8,
                                                overflow: 'hidden',
                                                textOverflow: 'ellipsis',
                                                whiteSpace: 'nowrap',
                                                cursor: 'default',
                                            }} title={m.content}>{m.content.length > 20 ? m.content.slice(0, 20) + '...' : m.content}</div>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 12, fontSize: 12, color: 'var(--text-3)', flexWrap: 'wrap'}}>
                                                {m.font_color && (
                                                    <span style={{display: 'flex', alignItems: 'center', gap: 4}}>
                                                        <span style={{
                                                            display: 'inline-block',
                                                            width: 14,
                                                            height: 14,
                                                            borderRadius: 3,
                                                            background: m.font_color,
                                                            border: '1px solid var(--border-2)',
                                                        }}/>
                                                        颜色
                                                    </span>
                                                )}
                                                <span><i className="bi bi-person" style={{marginRight: 4}}/>{m.created_by}</span>
                                                <span><i className="bi bi-clock" style={{marginRight: 4}}/>{m.created_at}</span>
                                            </div>
                                        </div>
                                        <div style={{height: 1, background: 'var(--border-2)'}}/>
                                        <div style={{padding: '10px 16px', display: 'flex', alignItems: 'center', gap: 8}}>
                                            <button style={{
                                                padding: '4px 12px',
                                                borderRadius: 6,
                                                border: 'none',
                                                background: 'var(--surface)',
                                                color: 'var(--text-2)',
                                                cursor: 'pointer',
                                                fontSize: 13,
                                                display: 'inline-flex',
                                                alignItems: 'center',
                                                gap: 4,
                                                opacity: canUpdate ? 1 : 0.5,
                                            }} onClick={() => handleToggle(m)}
                                               disabled={!canUpdate}>
                                                <i className={`bi ${m.status === 'active' ? 'bi-pause-fill' : 'bi-play-fill'}`} style={{color: 'rgb(34, 197, 94)'}}/>
                                                {m.status === 'active' ? '停用' : '激活'}
                                            </button>
                                            <button style={{
                                                padding: '4px 12px',
                                                borderRadius: 6,
                                                border: 'none',
                                                background: 'var(--surface)',
                                                color: '#ef4444',
                                                cursor: 'pointer',
                                                fontSize: 13,
                                                display: 'inline-flex',
                                                alignItems: 'center',
                                                gap: 4,
                                                marginLeft: 'auto',
                                                opacity: canDelete ? 1 : 0.5,
                                            }} onClick={() => handleDelete(m)}
                                               disabled={!canDelete}>
                                                <i className="bi bi-trash3"/> 删除
                                            </button>
                                        </div>
                                    </div>
                                ))}
                            </div>
                        </div>
                    </div>
                </div>
                </div>
            </div>
        </div>
    );
}
