import React, {useEffect, useState, useRef} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {api, getStoredAuthToken} from '../api';
import {useToast} from './Toast';
import {getCmdbApiBase, getBrandLogo, getBrandTitle, getNavigationbarStyle, getUserNavStyleCache, persistUserNavStyle} from '../config';
import LaunchPad from './LaunchPad';
import AboutPlatformModal from './AboutPlatformModal';
import {FEEDBACK_TYPES} from '../constants';

function formatTime(value) {
    if (!value) return '';
    const s = String(value).includes('T') ? String(value) : String(value).replace(' ', 'T');
    const d = new Date(s);
    if (isNaN(d.getTime())) return String(value);
    return `${d.getFullYear()}-${String(d.getMonth()+1).padStart(2,'0')}-${String(d.getDate()).padStart(2,'0')} ${String(d.getHours()).padStart(2,'0')}:${String(d.getMinutes()).padStart(2,'0')}:${String(d.getSeconds()).padStart(2,'0')}`;
}

export default function TopBar() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const [collapsed, setCollapsed] = useState(() => localStorage.getItem('sidebarCollapsed') === 'true');
    const [messages, setMessages] = useState([]);
    const [userNotifications, setUserNotifications] = useState([]);
    const [unreadCount, setUnreadCount] = useState(0);
    const [permMsg, setPermMsg] = useState(false);
    const [permNotif, setPermNotif] = useState(false);
    const [showNotif, setShowNotif] = useState(false);
    const [showUserMenu, setShowUserMenu] = useState(false);
    const [permFeedback, setPermFeedback] = useState(false);
    const [showFeedback, setShowFeedback] = useState(false);
    const [showLaunchpad, setShowLaunchpad] = useState(false);
    const [showAbout, setShowAbout] = useState(false);
    const notifRef = useRef(null);
    const userMenuRef = useRef(null);
    const dismissedIds = useRef(new Set());

    // 导航栏样式（sidebar/launchpad）：声明在引用它的 useEffect 之前
    const navStyle = getNavigationbarStyle();

    // launchpad 样式：给 body 打标记类，供 CSS 让内容区铺满整行并去掉卡片左右边线
    useEffect(() => {
        document.body.classList.toggle('nav-launchpad', navStyle === 'launchpad');
        return () => document.body.classList.remove('nav-launchpad');
    }, [navStyle]);

    // 个人导航样式：保存到服务端（users.nav_style）+ 本地缓存，重载后全局生效且只影响自己
    const myNavStylePref = getUserNavStyleCache();
    const setMyNavStyle = async (style) => {
        setShowUserMenu(false);
        try {
            await api.setMeNavStyle(style);
            persistUserNavStyle(style);
            location.reload();
        } catch (e) {
            alert('设置导航样式失败: ' + (e?.message || e));
        }
    };

    // Probe permissions once; only poll when the user is actually allowed.
    useEffect(() => {
        const base = getCmdbApiBase() || (window._env_ && window._env_.API_BASE) || '';
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        (async () => {
            try {
                const r = await fetch(`${base}/api/check-permission?resource_type=internal-message&resource_id=*&permission=internal-message:read`, {headers});
                const d = await r.json();
                setPermMsg(!!d.allowed);
            } catch { setPermMsg(false); }
        })();
        (async () => {
            try {
                const r = await fetch(`${base}/api/check-permission?resource_type=notification&resource_id=*&permission=notification:read`, {headers});
                const d = await r.json();
                setPermNotif(!!d.allowed);
            } catch { setPermNotif(false); }
        })();
        (async () => {
            try {
                const r = await fetch(`${base}/api/check-permission?resource_type=feedback&resource_id=*&permission=feedback:create`, {headers});
                const d = await r.json();
                setPermFeedback(!!d.allowed);
            } catch { setPermFeedback(false); }
        })();
    }, []);

    useEffect(() => {
        localStorage.setItem('sidebarCollapsed', collapsed);
        document.body.classList.toggle('sidebar-collapsed', collapsed);
    }, [collapsed]);

    // Poll active broadcast messages
    useEffect(() => {
        if (!permMsg) { setMessages([]); return; }
        const base = getCmdbApiBase() || (window._env_ && window._env_.API_BASE) || '';
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        const fetchMsg = async () => {
            try {
                const url = base ? `${base}/api/internal-messages/active` : '/api/internal-messages/active';
                const r = await fetch(url, {headers});
                if (r.ok) {
                    const data = await r.json();
                    const list = Array.isArray(data) ? data : (data?.items || []);
                    setMessages(list);
                }
            } catch (_) {}
        };
        fetchMsg();
        const timer = setInterval(fetchMsg, 10000);
        return () => clearInterval(timer);
    }, [permMsg]);

    // Poll user notifications (approval requests, etc.)
    useEffect(() => {
        if (!permNotif) { setUserNotifications([]); setUnreadCount(0); return; }
        const fetchNotifs = async () => {
            try {
                const result = await api.listUserNotifications();
                const items = (result?.items || []).filter(n => !dismissedIds.current.has(n.id));
                setUserNotifications(items);
                setUnreadCount(items.length);
            } catch (_) {}
        };
        fetchNotifs();
        const timer = setInterval(fetchNotifs, 10000);
        return () => clearInterval(timer);
    }, [permNotif]);

    // Close notification dropdown on outside click
    useEffect(() => {
        if (!showNotif) return;
        const handler = (e) => {
            if (notifRef.current && !notifRef.current.contains(e.target)) {
                setShowNotif(false);
            }
        };
        document.addEventListener('mousedown', handler);
        return () => document.removeEventListener('mousedown', handler);
    }, [showNotif]);

    // Close user dropdown on outside click
    useEffect(() => {
        if (!showUserMenu) return;
        const handler = (e) => {
            if (userMenuRef.current && !userMenuRef.current.contains(e.target)) {
                setShowUserMenu(false);
            }
        };
        document.addEventListener('mousedown', handler);
        return () => document.removeEventListener('mousedown', handler);
    }, [showUserMenu]);

    const handleNotifClick = async (notif) => {
        if (!notif.is_read) {
            try {
                await api.markNotificationRead(notif.id);
                setUnreadCount(prev => Math.max(0, prev - 1));
            } catch (_) {}
        }
        setUserNotifications(prev => prev.filter(n => n.id !== notif.id));
        dismissedIds.current.add(notif.id);
        if (notif.type === 'approval_request') {
            setShowNotif(false);
            navigate('/approval-history');
        }
    };

    const totalCount = messages.length + unreadCount;
    // 品牌 Logo / 标题都只认后端配置：没配置就不渲染（详见 config.js getBrandLogo / getBrandTitle）
    const brandLogo = getBrandLogo();
    const brandTitle = getBrandTitle();

    return (
        <div className="app-topbar">
            <div className="app-topbar-brand" onClick={() => navigate('/')}>
                {brandLogo?.type === 'image' && (
                    <img src={brandLogo.value} alt="Logo" className="app-topbar-logo"/>
                )}
                {brandLogo?.type === 'text' && (
                    <span className="app-topbar-logo-text">{brandLogo.value}</span>
                )}
                {brandTitle && <span className="app-topbar-title">{brandTitle}</span>}
                {navStyle === 'launchpad' && (
                    <button
                        type="button"
                        className="btn-icon app-topbar-btn app-topbar-launchpad-btn"
                        title="功能模块"
                        onClick={(e) => {
                            e.stopPropagation();
                            setShowLaunchpad(v => !v);
                        }}
                    >
                        <i className="bi bi-grid-3x3-gap-fill"/>
                    </button>
                )}
            </div>

            {permFeedback && (
                <button className="btn btn-icon app-topbar-btn feedback-btn" onClick={() => setShowFeedback(true)}
                        title="意见反馈">
                    <svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 64 64">
                        <path d="M0 0h64v64H0z" fill="none"/>
                        <path fill="currentColor"
                              d="M62 17.965C62 7.889 55.988 2 45.847 2c-6.894 0-28.425 7.188-32.666 8.626C6.052 12.564 2 18.785 2 27.087v15.966l27.353 4.66v13.146L37.61 62l5.951-5.702V43.882L62 32.789zM3.875 27.087c0-9.393 5.473-15.229 14.28-15.229c9.532 0 15.433 9.089 15.433 17.511v17.164L3.875 41.471zm27.353 32.139V48.033l4.235.721l.272-.164v11.259zm18.797-46.622l-10.567 4.003l.009 17.516l-2.56 1.26V8.017l13.125-4.51z"/>
                        <path fill="currentColor"
                              d="M9.606 31.002L8.22 22.939l-2.43-.327l-.088 10.003l1.557.211l.061-6.768q.003-.291.002-.818q-.002-.526.002-.812l1.428 8.597l1.624.22l1.588-8.19q-.003.285-.013.81q-.01.527-.013.816l-.059 6.768l1.556.209l.088-10.001l-2.403-.327zm7.748-6.832l-2.94 9.619l1.746.236l.559-1.983l2.944.396l.51 2.128l1.811.245l-2.739-10.384zm-.166 6.21l1.071-3.796l.975 4.072zm5.675 4.548l1.658.225l.088-10.003l-1.658-.223zm4.979-9.342l-1.67-.226l-.088 10.003l5.66.762l.016-1.798l-3.989-.538zm-11.375-4.708c1.261-.133 2.69-1.116 2.836-2.989l1.046-.482c1.132-.521.205-2.756-.926-2.233l-.675.312c-.539-.866-1.4-1.385-2.336-1.286c-.398.042-.833.206-1.128.335l-.022.01c-.195.087-.325.155-.325.155l.001.011c-.947.555-1.539 1.81-1.393 3.208c.186 1.784 1.494 3.107 2.922 2.959"/>
                    </svg>
                </button>
            )}

            <div className="topbar-notif" ref={notifRef}>
                <button className="btn-icon app-topbar-btn topbar-notif-btn" onClick={() => setShowNotif((v) => !v)}
                        title={totalCount > 0 ? `${totalCount} 条通知` : '通知'}>
                    <i className="bi bi-megaphone-fill"/>
                    {totalCount > 0 && <span className="topbar-notif-badge">{totalCount}</span>}
                </button>
                {showNotif && (
                    <div className="topbar-notif-dropdown">
                        <div className="topbar-notif-header">站内广播</div>
                        {messages.length === 0 && userNotifications.length === 0 ? (
                            <div className="topbar-notif-empty">暂无通知</div>
                        ) : (
                            <div className="topbar-notif-list">
                                {userNotifications.filter(n => n.type === 'approval_request').map((n) => (
                                    <div key={n.id} className="topbar-notif-item"
                                         style={{cursor: 'pointer', opacity: n.is_read ? 0.6 : 1}}
                                         onClick={() => handleNotifClick(n)}>
                                        <div className="topbar-notif-item-title" style={{color: 'var(--accent)'}}>
                                            <span style={{display: 'inline-flex', alignItems: 'center', gap: 2}}>
                                                {!n.is_read && <span style={{display: 'inline-block', width: 6, height: 6, borderRadius: '50%', background: '#ef4444', flexShrink: 0}}/>}
                                                {n.title}
                                            </span>
                                            <span className="topbar-notif-item-time">{formatTime(n.created_at)}</span>
                                        </div>
                                        <div className="topbar-notif-item-content">{n.content}</div>
                                    </div>
                                ))}
                                {messages.filter(m => !dismissedIds.current.has(`broadcast-${m.id || m.title}`)).map((m, i) => (
                                    <div key={`broadcast-${i}`} className="topbar-notif-item"
                                         style={{cursor: 'pointer'}}
                                         onClick={() => {
                                             dismissedIds.current.add(`broadcast-${m.id || m.title}`);
                                             setMessages(prev => prev.filter(msg => msg !== m));
                                         }}>
                                        <div className="topbar-notif-item-title" style={m.font_color ? {color: m.font_color} : {}}>
                                            {m.title || m.content}
                                            <span className="topbar-notif-item-time">{formatTime(m.created_at)}</span>
                                        </div>
                                        {m.title && m.content !== m.title && (
                                            <div className="topbar-notif-item-content">{m.content}</div>
                                        )}
                                    </div>
                                ))}
                            </div>
                        )}
                    </div>
                )}
            </div>

            <button className="btn btn-icon app-topbar-btn" onClick={toggleTheme}
                    title={theme === 'dark' ? '切换浅色' : '切换深色'}>
                <i className={`${theme === 'dark' ? 'bi bi-sun-fill' : 'bi bi-moon-fill'}`}/>
            </button>
            <div className="topbar-user-container" ref={userMenuRef}>
                <button
                    type="button"
                    className="app-topbar-user"
                    onClick={() => setShowUserMenu((v) => !v)}
                    title="用户菜单"
                >
                    <i className="bi bi-person-circle"/>
                    <span>{user?.username || '未登录'}</span>
                    <i className={`bi bi-chevron-down topbar-user-arrow ${showUserMenu ? 'open' : ''}`}/>
                </button>
                {showUserMenu && (
                    <div className="topbar-user-dropdown">
                        <div className="topbar-user-dropdown-menu">
                            <div style={{fontSize: 11, color: 'var(--text-3)', padding: '6px 14px 2px', fontWeight: 600}}>
                                <i className="bi bi-window-sidebar"/> 我的导航样式
                            </div>
                            <button
                                type="button"
                                className="topbar-user-dropdown-item"
                                onClick={() => setMyNavStyle('')}
                            >
                                <i className={`bi ${!myNavStylePref ? 'bi-check-circle-fill' : 'bi-circle'}`}
                                   style={!myNavStylePref ? {color: '#22c55e'} : undefined}/>
                                <span>跟随全局默认{!myNavStylePref ? `（${navStyle}）` : ''}</span>
                            </button>
                            <button
                                type="button"
                                className="topbar-user-dropdown-item"
                                onClick={() => setMyNavStyle('sidebar')}
                            >
                                <i className={`bi ${myNavStylePref === 'sidebar' ? 'bi-check-circle-fill' : 'bi-circle'}`}
                                   style={myNavStylePref === 'sidebar' ? {color: '#22c55e'} : undefined}/>
                                <span>sidebar · 左侧侧边栏</span>
                            </button>
                            <button
                                type="button"
                                className="topbar-user-dropdown-item"
                                onClick={() => setMyNavStyle('launchpad')}
                            >
                                <i className={`bi ${myNavStylePref === 'launchpad' ? 'bi-check-circle-fill' : 'bi-circle'}`}
                                   style={myNavStylePref === 'launchpad' ? {color: '#22c55e'} : undefined}/>
                                <span>launchpad · 顶栏宫格</span>
                            </button>
                            <div style={{borderTop: '1px solid var(--border-2)', margin: '4px 0'}}/>
                            <button
                                type="button"
                                className="topbar-user-dropdown-item"
                                onClick={() => {
                                    setShowUserMenu(false);
                                    navigate('/platform-config/module-management');
                                }}
                            >
                                <i className="bi bi-puzzle"/>
                                <span>模块管理</span>
                            </button>
                            <button
                                type="button"
                                className="topbar-user-dropdown-item"
                                onClick={() => {
                                    setShowUserMenu(false);
                                    navigate('/platform-config/nav-management');
                                }}
                            >
                                <i className="bi bi-list-ul"/>
                                <span>导航管理</span>
                            </button>
                            <button
                                type="button"
                                className="topbar-user-dropdown-item"
                                onClick={() => {
                                    setShowUserMenu(false);
                                    navigate('/platform-config/permissions');
                                }}
                            >
                                <i className="bi bi-shield-lock"/>
                                <span>权限管理</span>
                            </button>
                            <button
                                type="button"
                                className="topbar-user-dropdown-item"
                                onClick={() => {
                                    setShowUserMenu(false);
                                    navigate('/platform-config/system-config');
                                }}
                            >
                                <i className="bi bi-sliders2"/>
                                <span>配置管理</span>
                            </button>
                            <div style={{borderTop: '1px solid var(--border-2)', margin: '4px 0'}}/>
                            <button
                                type="button"
                                className="topbar-user-dropdown-item"
                                onClick={() => {
                                    setShowUserMenu(false);
                                    setShowAbout(true);
                                }}
                            >
                                <i className="bi bi-info-circle"/>
                                <span>关于平台</span>
                            </button>
                        </div>
                    </div>
                )}
            </div>
            <button className="btn btn-icon app-topbar-btn" onClick={() => logout()} title="退出登录">
                <i className="bi bi-box-arrow-right"/>
            </button>

            {showFeedback && <FeedbackModal onClose={() => setShowFeedback(false)}/>}
            {showLaunchpad && <LaunchPad onClose={() => setShowLaunchpad(false)}/>}
            {showAbout && <AboutPlatformModal onClose={() => setShowAbout(false)}/>}
        </div>
    );
}

const FEEDBACK_ACCEPT = ['.jpg', '.jpeg', '.png', '.gif', '.bmp', '.webp'];
const FEEDBACK_MAX_SIZE = 10 * 1024 * 1024;

// local "YYYY-MM-DDTHH:mm" for datetime-local default value
function nowLocalDatetime() {
    const d = new Date();
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function FeedbackModal({onClose}) {
    const navigate = useNavigate();
    const toast = useToast();
    const [title, setTitle] = useState('');
    const [fbType, setFbType] = useState(FEEDBACK_TYPES[0]);
    const [content, setContent] = useState('');
    const [startTime, setStartTime] = useState(() => nowLocalDatetime());
    const [images, setImages] = useState([]); // File[]
    const [previews, setPreviews] = useState([]); // {file, url}
    const [submitting, setSubmitting] = useState(false);
    const [testing, setTesting] = useState(false);
    const [dragOver, setDragOver] = useState(false);
    const fileInputRef = useRef(null);

    useEffect(() => {
        return () => {
            previews.forEach(p => p.url && URL.revokeObjectURL(p.url));
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    const handleFiles = (fileList) => {
        const picked = Array.from(fileList || []);
        const next = [...images];
        const nextPreviews = [...previews];
        for (const f of picked) {
            const lower = f.name.toLowerCase();
            if (!FEEDBACK_ACCEPT.some(ext => lower.endsWith(ext))) {
                toast.warn(`仅支持 jpg/png/gif/bmp/webp 图片: ${f.name}`);
                continue;
            }
            if (f.size > FEEDBACK_MAX_SIZE) {
                toast.warn(`图片不能超过 10MB: ${f.name}`);
                continue;
            }
            next.push(f);
            nextPreviews.push({file: f, url: URL.createObjectURL(f)});
        }
        setImages(next);
        setPreviews(nextPreviews);
    };

    const removeImage = (idx) => {
        if (previews[idx]?.url) URL.revokeObjectURL(previews[idx].url);
        setImages(prev => prev.filter((_, i) => i !== idx));
        setPreviews(prev => prev.filter((_, i) => i !== idx));
    };

    const resetForm = () => {
        previews.forEach(p => p.url && URL.revokeObjectURL(p.url));
        setTitle('');
        setFbType(FEEDBACK_TYPES[0]);
        setContent('');
        setStartTime(nowLocalDatetime());
        setImages([]);
        setPreviews([]);
    };

    const submit = async () => {
        if (!title.trim()) { toast.warn('请填写反馈标题'); return; }
        if (!content.trim()) { toast.warn('请填写反馈内容'); return; }
        setSubmitting(true);
        try {
            const fd = new FormData();
            fd.append('title', title.trim());
            fd.append('type', fbType);
            fd.append('content', content.trim());
            if (startTime && !isNaN(new Date(startTime).getTime())) fd.append('start_time', startTime);
            images.forEach(f => fd.append('images', f, f.name));
            await api.createFeedback(fd);
            resetForm();
            toast.success('意见反馈提交成功，已通过飞书发送');
        } catch (e) {
            toast.error('反馈提交失败：' + (e.message || '未知错误'));
        } finally {
            setSubmitting(false);
        }
    };

    const testSend = async () => {
        setTesting(true);
        try {
            const d = await api.testFeedbackSend({});
            if (d.success) {
                toast.success('测试发送成功，请到飞书查收');
            } else {
                const first = (d.results && d.results[0]) || {};
                const msg = d.error || first.error ||
                    (first.feishu_code ? `飞书返回 code=${first.feishu_code} msg=${first.feishu_msg}` : '发送失败');
                toast.error(`测试发送失败（类型=${d.receive_id_type} 接收=${d.receive_id || '(空)'}）：${msg}`);
            }
        } catch (e) {
            toast.error('测试发送请求失败：' + (e.message || e));
        } finally {
            setTesting(false);
        }
    };

    return (
        <div className="feedback-overlay" onMouseDown={(e) => { if (e.target === e.currentTarget) onClose(); }}>
            <div className="feedback-modal">
                <div className="feedback-modal-header">
                    <span className="feedback-modal-title">意见反馈
                        <button type="button" className="feedback-modal-list-entry"
                                onClick={() => { onClose(); navigate('/feedback'); }}>
                            <i className="bi bi-list-ul"/> 反馈列表
                        </button>
                    </span>
                    <button type="button" className="feedback-modal-close" onClick={onClose}><i className="bi bi-x-lg"/></button>
                </div>
                <div className="feedback-modal-body">
                    <label className="feedback-field">
                        <span className="feedback-label">反馈标题 <em>*</em></span>
                        <input className="feedback-input" value={title} maxLength={100}
                               placeholder="请输入反馈标题" onChange={(e) => setTitle(e.target.value)}/>
                    </label>
                    <label className="feedback-field">
                        <span className="feedback-label">意见类型 <em>*</em></span>
                        <select className="feedback-input" value={fbType} onChange={(e) => setFbType(e.target.value)}>
                            {FEEDBACK_TYPES.map(t => <option key={t} value={t}>{t}</option>)}
                        </select>
                    </label>
                    <label className="feedback-field">
                        <span className="feedback-label">反馈内容 <em>*</em></span>
                        <textarea className="feedback-textarea" rows={5} value={content}
                                  placeholder="请描述您的意见或建议" onChange={(e) => setContent(e.target.value)}/>
                    </label>
                    <label className="feedback-field">
                        <span className="feedback-label">开始时间</span>
                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                            <input type="datetime-local" className="feedback-input" value={startTime}
                                   style={{flex: 1}} onChange={(e) => setStartTime(e.target.value)}/>
                        </div>
                    </label>
                    <div className="feedback-field">
                        <span className="feedback-label">上传图片</span>
                        <div
                            className={`feedback-drop${dragOver ? ' dragging' : ''}`}
                            onClick={() => fileInputRef.current?.click()}
                            onDragEnter={(e) => { e.preventDefault(); e.stopPropagation(); setDragOver(true); }}
                            onDragOver={(e) => { e.preventDefault(); e.stopPropagation(); if (!dragOver) setDragOver(true); }}
                            onDragLeave={(e) => { e.preventDefault(); e.stopPropagation(); setDragOver(false); }}
                            onDrop={(e) => {
                                e.preventDefault(); e.stopPropagation(); setDragOver(false);
                                const dt = e.dataTransfer;
                                const files = dt?.files ? Array.from(dt.files) : [];
                                if (files.length) handleFiles(files);
                            }}
                        >
                            <i className="bi bi-cloud-arrow-up feedback-drop-icon"/>
                            <div className="feedback-upload">
                                <span className="feedback-upload-hint">点击选择 或 拖拽图片到此区域 · 支持 jpg/png/gif/bmp/webp，单张 ≤ 10MB</span>
                            </div>
                        </div>
                        <input ref={fileInputRef} type="file" accept={FEEDBACK_ACCEPT.join(',')} multiple
                               style={{display: 'none'}}
                               onChange={(e) => { handleFiles(e.target.files); e.target.value = ''; }}/>
                        {previews.length > 0 && (
                            <div className="feedback-thumbs">
                                {previews.map((p, i) => (
                                    <div className="feedback-thumb" key={i}>
                                        <img src={p.url} alt={p.file.name}/>
                                        <button type="button" className="feedback-thumb-del"
                                                onClick={() => removeImage(i)}><i className="bi bi-x"/></button>
                                    </div>
                                ))}
                            </div>
                        )}
                    </div>
                </div>
                <div className="feedback-modal-footer">
                    <button type="button" className="btn feedback-test" onClick={testSend} disabled={testing}
                            style={{marginRight: 'auto'}} title="向配置的飞书接收方同步发送一条测试卡片，便于排查配置">
                        {testing ? '发送中…' : <><i className="bi bi-send"/> 测试发送</>}
                    </button>
                    <button type="button" className="btn feedback-cancel" onClick={onClose} disabled={submitting}>取消</button>
                    <button type="button" className="btn feedback-submit" onClick={submit} disabled={submitting}>
                        {submitting ? '提交中…' : '提交'}
                    </button>
                </div>
            </div>
        </div>
    );
}
