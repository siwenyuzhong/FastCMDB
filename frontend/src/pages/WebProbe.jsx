import React, {useState, useEffect, useRef, useCallback} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import {getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';
import NoPermissionPage from '../components/NoPermissionPage';
import feishuIcon from '../img/feishu.png';
import dingtalkIcon from '../img/dingding.png';

export default function WebProbe() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [loading, setLoading] = useState(true);
    const [permissions, setPermissions] = useState({read: null, create: false, update: false, delete: false, execute: false});
    const [probes, setProbes] = useState([]);
    const [showForm, setShowForm] = useState(false);
    const [editingProbe, setEditingProbe] = useState(null);
    const [form, setForm] = useState({name: '', url: '', method: 'GET', timeout: '10', keyword: '', expected_status: '200', interval: 0, auth_type: 'none', auth_user: '', auth_pass: '', auth_token: '', auth_header_name: '', auth_header_value: '', notification_channels: [], notify_on_success: false});
    const [customInterval, setCustomInterval] = useState('');
    const [runningProbe, setRunningProbe] = useState(null);
    const [showRecords, setShowRecords] = useState(null);
    const [records, setRecords] = useState([]);
    const [recordsLoading, setRecordsLoading] = useState(false);
    const [expandedRecords, setExpandedRecords] = useState({});
    const [recordsPage, setRecordsPage] = useState(1);
    const [recordsPerPage, setRecordsPerPage] = useState(10);
    const [search, setSearch] = useState('');
    const [probePage, setProbePage] = useState(1);
    const [probePageSize, setProbePageSize] = useState(() => {
        const saved = Number(localStorage.getItem('webProbePageSize'));
        return [10, 20, 50, 100].includes(saved) ? saved : 10;
    });
    const [chartRange, setChartRange] = useState('1d');
    const canvasRef = useRef(null);
    const [tooltip, setTooltip] = useState(null);
    const chartPointsRef = useRef([]);
    const CHART_RANGES = { '30m': 30*60*1000, '1h': 60*60*1000, '6h': 6*60*60*1000, '1d': 24*60*60*1000, '7d': 7*24*60*60*1000 };
    const [notificationConfigs, setNotificationConfigs] = useState([]);

    const authHeaders = () => { const t = getStoredAuthToken(); return t ? {Authorization: `Bearer ${t}`} : {}; };

    // Check permissions
    useEffect(() => {
        const cmdbBase = getCmdbApiBase();
        const token = localStorage.getItem('promptflow_auth_token');
        const headers = token ? { Authorization: `Bearer ${token}` } : {};
        const checkPerms = async () => {
            try {
                const results = await Promise.all([
                    fetch(`${cmdbBase}/api/check-permission?resource_type=web-probe&resource_id=*&permission=web-probe:read`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=web-probe&resource_id=*&permission=web-probe:create`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=web-probe&resource_id=*&permission=web-probe:update`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=web-probe&resource_id=*&permission=web-probe:delete`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=web-probe&resource_id=*&permission=web-probe:execute`, {headers}).then(r => r.json()),
                ]);
                setPermissions({
                    read: results[0].allowed,
                    create: results[1].allowed,
                    update: results[2].allowed,
                    delete: results[3].allowed,
                    execute: results[4].allowed,
                });
            } catch (e) {
                console.error('权限检查失败', e);
            }
        };
        checkPerms();
    }, []);

    useEffect(() => {
        if (permissions.read) {
            fetchProbes();
            fetchNotificationConfigs();
        }
    }, [permissions.read]);

    const fetchProbes = async () => {
        try {
            setLoading(true);
            const r = await fetch('/api/surveillance/web-probes', {headers: authHeaders()});
            const d = await r.json();
            setProbes(d.items || []);
        } catch(e) { console.error(e); }
        finally { setLoading(false); }
    };

    const fetchNotificationConfigs = async () => {
        try {
            const r = await fetch('/api/surveillance/notification-configs', {headers: authHeaders()});
            const d = await r.json();
            setNotificationConfigs(d.items || []);
        } catch(e) { console.error(e); }
    };

    const notificationTypeConfig = {
        email: {icon: 'bi bi-envelope', color: '#3b82f6'},
        wechat: {icon: 'bi bi-wechat', color: '#22c55e'},
        feishu: {iconElement: <img src={feishuIcon} alt="飞书" style={{width: 16, height: 16}}/>, color: '#3370FF'},
        webhook: {icon: 'bi bi-plug', color: '#8b5cf6'},
        dingtalk: {iconElement: <img src={dingtalkIcon} alt="钉钉" style={{width: 16, height: 16}}/>, color: '#0089FF'},
        sms: {icon: 'bi bi-phone', color: '#10b981'},
    };

    const renderNotificationChannels = () => {
        const allChannels = [];
        notificationConfigs.forEach(cfg => {
            if (cfg.config?.items) {
                cfg.config.items.forEach((item, idx) => {
                    if (item.enabled) {
                        const typeConfig = notificationTypeConfig[cfg.config_type] || {icon: 'bi bi-bell', color: '#6b7280'};
                        allChannels.push({
                            id: `${cfg.id}:${idx}`,
                            type: cfg.config_type,
                            name: item.name,
                            label: `${cfg.name} - ${item.name}`,
                            icon: typeConfig.icon,
                            iconElement: typeConfig.iconElement,
                            color: typeConfig.color
                        });
                    }
                });
            }
        });
        return allChannels;
    };

    const handleChannelToggle = (channelId) => {
        const channels = form.notification_channels || [];
        if (channels.includes(channelId)) {
            setForm({...form, notification_channels: channels.filter(c => c !== channelId)});
        } else {
            setForm({...form, notification_channels: [...channels, channelId]});
        }
    };

    useEffect(() => { fetchProbes(); fetchNotificationConfigs(); }, []);

    const handleCreate = async () => {
        try {
            const url = editingProbe ? `/api/surveillance/web-probes/${editingProbe.id}` : '/api/surveillance/web-probes';
            const method = editingProbe ? 'PUT' : 'POST';
            const submitData = {...form, timeout: parseInt(form.timeout) || 10, expected_status: parseInt(form.expected_status) || 200};
            if (submitData.interval === -1) {
                submitData.interval = (parseInt(customInterval) || 1) * 60;
            }
            submitData.periodic = submitData.interval > 0;
            const res = await fetch(url, {method, headers: {...authHeaders(), 'Content-Type': 'application/json'}, body: JSON.stringify(submitData)});
            if (!res.ok) {
                const err = await res.json();
                throw new Error(err.error || '保存失败');
            }
            setShowForm(false);
            setEditingProbe(null);
            setCustomInterval('');
            setForm({name: '', url: '', method: 'GET', timeout: '10', keyword: '', expected_status: '200', interval: 0, auth_type: 'none', auth_user: '', auth_pass: '', auth_token: '', auth_header_name: '', auth_header_value: '', notification_channels: [], notify_on_success: false});
            fetchProbes();
        } catch(e) { alert('保存失败: ' + e.message); }
    };

    const handleDelete = async (id) => {
        if (!confirm('确定删除该拨测？')) return;
        try {
            const res = await fetch(`/api/surveillance/web-probes/${id}`, {method: 'DELETE', headers: authHeaders()});
            if (!res.ok) throw new Error('删除失败');
            fetchProbes();
        } catch(e) { alert('删除失败: ' + e.message); }
    };

    const PRESET_INTERVALS = [0, 30, 60, 300, 600, 1800, 3600];

    const handleEdit = (probe) => {
        setEditingProbe(probe);
        const probeData = {...probe, timeout: String(probe.timeout || 10), expected_status: String(probe.expected_status || 200)};
        const isPreset = PRESET_INTERVALS.includes(probe.interval);
        if (!isPreset && probe.interval > 0) {
            setForm({...form, interval: -1, ...probeData});
            setCustomInterval(String(probe.interval / 60));
        } else {
            setForm({...form, interval: probe.interval, ...probe});
            setCustomInterval('');
        }
        setShowForm(true);
    };

    const handleRun = async (id) => {
        if (!confirm('确定立即执行该拨测任务？')) return;
        try {
            setRunningProbe(id);
            const res = await fetch(`/api/surveillance/web-probes/${id}/run`, {method: 'POST', headers: authHeaders()});
            if (!res.ok) throw new Error('拨测失败');
            fetchProbes();
        } catch(e) { alert('拨测失败: ' + e.message); }
        finally { setRunningProbe(null); }
    };

    const handleShowRecords = async (probe) => {
        setShowRecords(probe);
        setRecordsLoading(true);
        setRecordsPage(1);
        try {
            const r = await fetch(`/api/surveillance/web-probes/${probe.id}/records`, {headers: authHeaders()});
            const d = await r.json();
            setRecords(d.items || []);
        } catch(e) { console.error(e); }
        finally { setRecordsLoading(false); }
    };

    const drawChart = useCallback(() => {
        const canvas = canvasRef.current;
        if (!canvas || records.length === 0) return;
        const ctx = canvas.getContext('2d');
        const dpr = window.devicePixelRatio || 1;
        const rect = canvas.parentElement.getBoundingClientRect();
        canvas.width = rect.width * dpr;
        canvas.height = 200 * dpr;
        canvas.style.width = rect.width + 'px';
        canvas.style.height = '200px';
        ctx.scale(dpr, dpr);
        const w = rect.width, h = 200;
        const isDark = theme === 'dark';
        ctx.clearRect(0, 0, w, h);

        const now = Date.now();
        const rangeMs = CHART_RANGES[chartRange] || CHART_RANGES['1d'];
        const filtered = records.filter(r => new Date(r.created_at).getTime() > now - rangeMs).sort((a, b) => new Date(a.created_at) - new Date(b.created_at));
        if (filtered.length === 0) {
            ctx.fillStyle = isDark ? '#888' : '#999';
            ctx.font = '12px sans-serif';
            ctx.textAlign = 'center';
            ctx.fillText('该时间范围内暂无数据', w / 2, h / 2);
            return;
        }

        const padL = 55, padR = 15, padT = 20, padB = 30;
        const chartW = w - padL - padR, chartH = h - padT - padB;

        const ySteps = [0, 1];
        const yLabels = ['失败', '成功'];

        ctx.strokeStyle = isDark ? 'rgba(255,255,255,0.08)' : 'rgba(0,0,0,0.06)';
        ctx.lineWidth = 1;
        ySteps.forEach((v, i) => {
            const y = padT + chartH - (v * chartH);
            ctx.beginPath(); ctx.moveTo(padL, y); ctx.lineTo(padL + chartW, y); ctx.stroke();
            ctx.fillStyle = isDark ? '#aaa' : '#888';
            ctx.font = '10px sans-serif';
            ctx.textAlign = 'right';
            ctx.fillText(yLabels[i], padL - 6, y + 3);
        });

        ctx.strokeStyle = isDark ? 'rgba(255,255,255,0.08)' : 'rgba(0,0,0,0.06)';
        const xTicks = Math.min(8, filtered.length);
        for (let i = 0; i <= xTicks; i++) {
            const x = padL + (i / xTicks) * chartW;
            ctx.beginPath(); ctx.moveTo(x, padT); ctx.lineTo(x, padT + chartH); ctx.stroke();
        }

        const gradient = ctx.createLinearGradient(0, padT, 0, padT + chartH);
        gradient.addColorStop(0, 'rgba(34,197,94,0.25)');
        gradient.addColorStop(1, 'rgba(34,197,94,0)');
        ctx.beginPath();
        ctx.moveTo(padL, padT + chartH);
        filtered.forEach((r, i) => {
            const x = padL + (i / (filtered.length - 1 || 1)) * chartW;
            const y = padT + chartH - ((r.matched ? 1 : 0) * chartH);
            ctx.lineTo(x, y);
        });
        ctx.lineTo(padL + chartW, padT + chartH);
        ctx.closePath();
        ctx.fillStyle = gradient;
        ctx.fill();

        ctx.beginPath();
        ctx.strokeStyle = 'rgb(34,197,94)';
        ctx.lineWidth = 2;
        const points = [];
        filtered.forEach((r, i) => {
            const x = padL + (i / (filtered.length - 1 || 1)) * chartW;
            const y = padT + chartH - ((r.matched ? 1 : 0) * chartH);
            i === 0 ? ctx.moveTo(x, y) : ctx.lineTo(x, y);
            points.push({x, y, record: r});
        });
        ctx.stroke();
        chartPointsRef.current = points;

        filtered.forEach((r, i) => {
            const x = padL + (i / (filtered.length - 1 || 1)) * chartW;
            const y = padT + chartH - ((r.matched ? 1 : 0) * chartH);
            ctx.beginPath();
            ctx.arc(x, y, 2.5, 0, Math.PI * 2);
            ctx.fillStyle = r.matched ? 'rgb(34,197,94)' : 'rgb(239,68,68)';
            ctx.fill();
        });

        if (filtered.length > 1) {
            const first = filtered[0], last = filtered[filtered.length - 1];
            ctx.fillStyle = isDark ? '#aaa' : '#888';
            ctx.font = '9px sans-serif';
            ctx.textAlign = 'left';
            ctx.fillText(new Date(first.created_at).toLocaleString('zh-CN', {month:'numeric',day:'numeric',hour:'2-digit',minute:'2-digit'}), padL, h - 6);
            ctx.textAlign = 'right';
            ctx.fillText(new Date(last.created_at).toLocaleString('zh-CN', {month:'numeric',day:'numeric',hour:'2-digit',minute:'2-digit'}), w - padR, h - 6);
        }
    }, [records, chartRange, theme]);

    useEffect(() => {
        if (showRecords && !recordsLoading) {
            requestAnimationFrame(drawChart);
        }
    }, [showRecords, recordsLoading, records, chartRange, drawChart]);

    const getStatusColor = (status) => {
        if (status === 'success') return 'var(--green)';
        if (status === 'error' || status === 'mismatch' || status === 'keyword_mismatch') return 'var(--red)';
        return 'var(--text-3)';
    };

    const getStatusText = (status) => {
        if (status === 'success') return '正常';
        if (status === 'error') return '异常';
        if (status === 'mismatch') return '状态码不匹配';
        if (status === 'keyword_mismatch') return '关键字不匹配';
        return '未知';
    };

    if (permissions.read === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar title="网页拨测" subtitle="URL可用性监控" brandIcon="bi bi-globe" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
                <div className="app-content wrap-flat web-probe-page">
                    <div className="loading-container">
                        <div className="loading-spinner"></div>
                        <p>加载中...</p>
                    </div>
                </div>
            </div>
        );
    }

    if (!permissions.read) {
        return (
            <NoPermissionPage
                title="网页拨测"
                subtitle="URL可用性监控"
                brandIcon="bi bi-globe"
                featureName="网页拨测"
                message="您没有访问网页拨测的权限，请联系管理员"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={logout}
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar title="网页拨测" subtitle="URL可用性监控" brandIcon="bi bi-globe" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
            <div className="app-content wrap-flat web-probe-page">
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
                {/* 内圈不再画包围边线：外层 .web-probe-page 与本列 363 行的容器已经各有一圈边框，
                    这里再画一圈会出现三重边框，只保留顶部分割线（下一行 header 的 borderBottom） */}
                <div style={{flex: 1, display: 'flex', flexDirection: 'column', background: 'var(--surface)', borderRadius: 12, overflow: 'hidden'}}>
                    <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '12px 16px', borderBottom: '1px solid var(--border)', flexShrink: 0}}>
                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                            <span style={{fontSize: 13, color: 'var(--text-3)'}}>共 {probes.length} 个拨测</span>
                        </div>
                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                            <div style={{position: 'relative', display: 'flex', alignItems: 'center'}}>
                                <i className="bi bi-search" style={{position: 'absolute', left: 8, fontSize: 12, color: 'var(--text-3)'}}/>
                                <input
                                    type="text"
                                    placeholder="搜索拨测名称或URL..."
                                    value={search}
                                    onChange={(e) => {setSearch(e.target.value); setProbePage(1);}}
                                    style={{padding: '6px 12px 6px 28px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', width: 200}}
                                />
                            </div>
                            <button onClick={() => {setEditingProbe(null); setCustomInterval(''); setForm({name: '', url: '', method: 'GET', timeout: '10', keyword: '', expected_status: '200', interval: 0, auth_type: 'none', auth_user: '', auth_pass: '', auth_token: '', auth_header_name: '', auth_header_value: '', notification_channels: [], notify_on_success: false}); setShowForm(true);}} style={{padding: '6px 14px', background: 'transparent', color: 'var(--text)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 12, display: 'flex', alignItems: 'center', gap: 4}}>
                                <i className="bi bi-plus-lg"/>新建拨测
                            </button>
                            <button onClick={fetchProbes} style={{padding: '6px 14px', background: 'var(--surface-2)', color: 'var(--text)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 12, display: 'flex', alignItems: 'center', gap: 4}}>
                                <i className="bi bi-arrow-clockwise"/>刷新
                            </button>
                        </div>
                    </div>

                    <div style={{flex: 1, overflow: 'auto', minHeight: 0, padding: 16}}>
                    {loading ? (
                        <div style={{padding: 30, textAlign: 'center', color: 'var(--text-3)'}}>加载中...</div>
                    ) : probes.length === 0 ? (
                        <div className="empty-state">
                            <div className="empty-icon"><i className="bi bi-globe"/></div>
                            <p>暂无拨测任务</p>
                        </div>
                    ) : (() => {
                        const filtered = probes.filter(p =>
                            !search || p.name.toLowerCase().includes(search.toLowerCase()) || p.url.toLowerCase().includes(search.toLowerCase())
                        );
                        if (filtered.length === 0) {
                            return <div className="empty-state">
                                <div className="empty-icon"><i className="bi bi-globe"/></div>
                                <p>未找到匹配的拨测</p>
                            </div>;
                        }
                        const totalPages = Math.max(1, Math.ceil(filtered.length / probePageSize));
                        const safePage = Math.min(probePage, totalPages);
                        const pagedProbes = filtered.slice((safePage - 1) * probePageSize, safePage * probePageSize);
                        return (
                            <div className="web-probe-cards-grid">
                            {pagedProbes.map(probe => (
                                <div key={probe.id}
                                    onMouseEnter={e => { e.currentTarget.style.borderColor = 'rgb(59 130 246 / .5)'; }}
                                    onMouseLeave={e => { e.currentTarget.style.borderColor = 'var(--border)'; }}
                                     style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: 16, cursor: 'pointer', transition: 'border-color 0.2s', display: 'flex', flexDirection: 'column', height: '100%'}}>
                                    <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 12}}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flex: 1}}>
                                            <span style={{width: 8, height: 8, flexShrink: 0, borderRadius: '50%', background: getStatusColor(probe.status)}}/>
                                            <span className="web-probe-card-name" title={probe.name}>{probe.name}</span>
                                        </div>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0}}>
                                            <span style={{padding: '2px 8px', borderRadius: 4, fontSize: 10, background: probe.enabled ? 'rgba(34,197,94,0.1)' : 'rgba(107,114,128,0.1)', color: probe.enabled ? 'var(--green)' : 'var(--text-3)'}}>
                                                {probe.enabled ? '启用' : '禁用'}
                                            </span>
                                            {probe.enabled && probe.interval > 0 && (
                                                <span style={{padding: '2px 8px', borderRadius: 4, fontSize: 10, background: 'rgba(59,130,246,0.1)', color: 'rgb(59,130,246)'}}>
                                                    <i className="bi bi-clock" style={{marginRight: 2}}/>
                                                    {probe.interval < 60 ? `每${probe.interval}秒` : probe.interval < 3600 ? `每${probe.interval/60}分钟` : `每${probe.interval/3600}小时`}
                                                </span>
                                            )}
                                        </div>
                                    </div>
                                    <div className="web-probe-card-url" title={probe.url}>
                                        <i className="bi bi-link-45deg" style={{marginRight: 4}}/>{probe.url}
                                    </div>
                                    <div style={{display: 'flex', flexWrap: 'wrap', gap: '4px 14px', fontSize: 11, color: 'var(--text-3)', marginBottom: 12}}>
                                        <span><i className="bi bi-tag" style={{marginRight: 4}}/>{probe.method}</span>
                                        <span>状态码: {probe.last_status_code || '-'}</span>
                                        <span>延迟: {probe.last_latency ? probe.last_latency + 'ms' : '-'}</span>
                                    </div>
                                    {probe.last_check_at && (
                                        <div style={{fontSize: 10, color: 'var(--text-3)', marginBottom: 12}}>
                                            最后检查: {new Date(probe.last_check_at).toLocaleString('zh-CN')}
                                        </div>
                                    )}
                                    {probe.keyword && (
                                        <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 8}}>
                                            关键字: <code style={{background: 'var(--surface-2)', padding: '1px 4px', borderRadius: 3}}>{probe.keyword}</code>
                                        </div>
                                    )}
                                    <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', borderTop: '1px solid var(--border)', paddingTop: 12, marginTop: 'auto'}}>
                                        <button onClick={() => handleRun(probe.id)} disabled={runningProbe === probe.id} style={{padding: '6px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: runningProbe === probe.id ? 'not-allowed' : 'pointer', fontSize: 11, color: 'var(--text)'}}>
                                            {runningProbe === probe.id ? '拨测中...' : '立即拨测'}
                                        </button>
                                        <div style={{display: 'flex', gap: 6}}>
                                            <button onClick={() => handleShowRecords(probe)} style={{padding: '6px 10px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 11, color: 'var(--text)'}}>
                                                <i className="bi bi-clock-history"/>
                                            </button>
                                            <button onClick={() => handleEdit(probe)} style={{padding: '6px 10px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 11, color: 'var(--text)'}}>
                                                <i className="bi bi-pencil"/>
                                            </button>
                                            <button onClick={() => handleDelete(probe.id)} style={{padding: '6px 10px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 11, color: 'var(--red)'}}>
                                                <i className="bi bi-trash"/>
                                            </button>
                                        </div>
                                    </div>
                                </div>
                            ))}
                            </div>
                        );
                    })()}
                    </div>
                    {!loading && probes.length > 0 && (() => {
                        const filtered = probes.filter(p =>
                            !search || p.name.toLowerCase().includes(search.toLowerCase()) || p.url.toLowerCase().includes(search.toLowerCase())
                        );
                        if (filtered.length === 0) return null;
                        const totalPages = Math.max(1, Math.ceil(filtered.length / probePageSize));
                        const safePage = Math.min(probePage, totalPages);
                        return (
                            <div className="pagination host-fixed-pagination">
                                <span className="pagination-info">第 {safePage}/{totalPages} 页，共 {filtered.length} 条</span>
                                <select value={probePageSize} onChange={e => {const v = Number(e.target.value); setProbePageSize(v); localStorage.setItem('webProbePageSize', String(v)); setProbePage(1);}}>
                                    <option value={10}>10 条</option>
                                    <option value={20}>20 条</option>
                                    <option value={50}>50 条</option>
                                    <option value={100}>100 条</option>
                                </select>
                                <div>
                                    <button className="btn-sm" disabled={safePage <= 1} onClick={() => setProbePage(p => p - 1)}>上一页</button>
                                    <button className="btn-sm" style={{marginLeft: 8}} disabled={safePage >= totalPages} onClick={() => setProbePage(p => p + 1)}>下一页</button>
                                </div>
                            </div>
                        );
                    })()}
                </div>
                </div>

                {showForm && (
                    <div style={{position: 'fixed', top: 0, left: 0, right: 0, bottom: 0, background: 'rgba(0,0,0,0.5)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}}>
                        <div style={{background: 'var(--surface)', borderRadius: 12, padding: 20, width: 720, maxHeight: '80vh', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column'}}>
                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16}}>
                                <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}>{editingProbe ? '编辑拨测' : '新建拨测'}</h3>
                                <button onClick={() => {setShowForm(false); setEditingProbe(null);}} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', padding: 4, fontSize: 16}}><i className="bi bi-x-lg"/></button>
                            </div>
                            <div style={{flex: 1, overflow: 'auto'}}>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>名称 <span style={{color: 'var(--red)'}}>*</span></label>
                                    <input type="text" value={form.name} onChange={(e) => setForm({...form, name: e.target.value})} placeholder="如：官网首页" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>URL <span style={{color: 'var(--red)'}}>*</span></label>
                                    <input type="text" value={form.url} onChange={(e) => setForm({...form, url: e.target.value})} placeholder="https://example.com" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: 12, marginBottom: 12}}>
                                    <div>
                                        <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>请求方法</label>
                                        <select value={form.method} onChange={(e) => setForm({...form, method: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', cursor: 'pointer', appearance: 'none', backgroundImage: 'url("data:image/svg+xml,%3Csvg xmlns=\'http://www.w3.org/2000/svg\' width=\'12\' height=\'12\' viewBox=\'0 0 12 12\'%3E%3Cpath fill=\'%23666\' d=\'M6 8L1 3h10z\'/%3E%3C/svg%3E")', backgroundRepeat: 'no-repeat', backgroundPosition: 'right 10px center'}}>
                                            <option value="GET">GET</option>
                                            <option value="POST">POST</option>
                                            <option value="HEAD">HEAD</option>
                                        </select>
                                    </div>
                                    <div>
                                        <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>超时(秒)</label>
                                        <input type="number" value={form.timeout} onChange={(e) => setForm({...form, timeout: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                    </div>
                                    <div>
                                        <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>期望状态码</label>
                                        <input type="number" value={form.expected_status} onChange={(e) => setForm({...form, expected_status: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                    </div>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>关键字匹配（可选）</label>
                                    <input type="text" value={form.keyword} onChange={(e) => setForm({...form, keyword: e.target.value})} placeholder="返回内容包含此关键字则为正常" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>检测间隔</label>
                                    <div style={{display: 'flex', gap: 8}}>
                                        <select value={form.interval} onChange={(e) => {const val = parseInt(e.target.value); setForm({...form, interval: val}); if (val !== -1) setCustomInterval('');}} style={{flex: form.interval === -1 ? '0 0 40%' : '1', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', cursor: 'pointer', appearance: 'none', backgroundImage: 'url("data:image/svg+xml,%3Csvg xmlns=\'http://www.w3.org/2000/svg\' width=\'12\' height=\'12\' viewBox=\'0 0 12 12\'%3E%3Cpath fill=\'%23666\' d=\'M6 8L1 3h10z\'/%3E%3C/svg%3E")', backgroundRepeat: 'no-repeat', backgroundPosition: 'right 10px center'}}>
                                            <option value={0}>不定时执行（仅手动触发）</option>
                                            <option value={30}>每 30 秒</option>
                                            <option value={60}>每 1 分钟</option>
                                            <option value={300}>每 5 分钟</option>
                                            <option value={600}>每 10 分钟</option>
                                            <option value={1800}>每 30 分钟</option>
                                            <option value={3600}>每 1 小时</option>
                                            <option value={-1}>自定义...</option>
                                        </select>
                                        {form.interval === -1 && (
                                            <div style={{flex: '0 0 58%', display: 'flex', alignItems: 'center', gap: 4}}>
                                                <input type="number" min="1" value={customInterval} onChange={(e) => setCustomInterval(e.target.value)} placeholder="分钟" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                                <span style={{fontSize: 12, color: 'var(--text-3)', whiteSpace: 'nowrap'}}>分钟</span>
                                            </div>
                                        )}
                                    </div>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>认证方式</label>
                                    <select value={form.auth_type} onChange={(e) => setForm({...form, auth_type: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', cursor: 'pointer', appearance: 'none', backgroundImage: 'url("data:image/svg+xml,%3Csvg xmlns=\'http://www.w3.org/2000/svg\' width=\'12\' height=\'12\' viewBox=\'0 0 12 12\'%3E%3Cpath fill=\'%23666\' d=\'M6 8L1 3h10z\'/%3E%3C/svg%3E")', backgroundRepeat: 'no-repeat', backgroundPosition: 'right 10px center'}}>
                                        <option value="none">无认证</option>
                                        <option value="basic">Basic Auth</option>
                                        <option value="bearer">Bearer Token</option>
                                        <option value="api_key">API Key</option>
                                    </select>
                                </div>
                                {form.auth_type === 'basic' && (
                                    <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12, marginBottom: 12}}>
                                        <div>
                                            <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>用户名</label>
                                            <input type="text" value={form.auth_user} onChange={(e) => setForm({...form, auth_user: e.target.value})} placeholder="username" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                        </div>
                                        <div>
                                            <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>密码</label>
                                            <input type="password" value={form.auth_pass} onChange={(e) => setForm({...form, auth_pass: e.target.value})} placeholder="password" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                        </div>
                                    </div>
                                )}
                                {form.auth_type === 'bearer' && (
                                    <div style={{marginBottom: 12}}>
                                        <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>Token</label>
                                        <input type="password" value={form.auth_token} onChange={(e) => setForm({...form, auth_token: e.target.value})} placeholder="Bearer token" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                    </div>
                                )}
                                {form.auth_type === 'api_key' && (
                                    <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12, marginBottom: 12}}>
                                        <div>
                                            <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>Header 名称</label>
                                            <input type="text" value={form.auth_header_name} onChange={(e) => setForm({...form, auth_header_name: e.target.value})} placeholder="X-API-Key" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                        </div>
                                        <div>
                                            <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>Header 值</label>
                                            <input type="password" value={form.auth_header_value} onChange={(e) => setForm({...form, auth_header_value: e.target.value})} placeholder="your-api-key" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                        </div>
                                    </div>
                                )}
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>告警渠道</label>
                                    <div style={{
                                        display: 'flex',
                                        flexWrap: 'wrap',
                                        gap: 8,
                                        padding: '8px 12px',
                                        background: 'var(--surface-2)',
                                        borderRadius: 6,
                                        minHeight: 40
                                    }}>
                                        {renderNotificationChannels().length === 0 ? (
                                            <span style={{color: 'var(--text-3)', fontSize: 12}}>暂无可用渠道</span>
                                        ) : renderNotificationChannels().map(ch => (
                                            <label
                                                key={ch.id}
                                                style={{
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 6,
                                                    padding: '6px 12px',
                                                    background: (form.notification_channels || []).includes(ch.id) ? 'rgba(59, 130, 246, 0.15)' : 'var(--surface)',
                                                    border: `1px solid ${(form.notification_channels || []).includes(ch.id) ? '#3b82f6' : 'var(--border)'}`,
                                                    borderRadius: 6,
                                                    cursor: 'pointer',
                                                    fontSize: 12
                                                }}
                                            >
                                                <input
                                                    type="checkbox"
                                                    checked={(form.notification_channels || []).includes(ch.id)}
                                                    onChange={() => handleChannelToggle(ch.id)}
                                                    style={{display: 'none'}}
                                                />
                                                <i className={`bi bi-${(form.notification_channels || []).includes(ch.id) ? 'check-square-fill' : 'square'}`}
                                                   style={{color: (form.notification_channels || []).includes(ch.id) ? '#3b82f6' : 'var(--text-3)'}}/>
                                                {ch.iconElement ? (
                                                    <span style={{display: 'flex', alignItems: 'center'}}>{ch.iconElement}</span>
                                                ) : (
                                                    <i className={ch.icon} style={{color: ch.color, fontSize: 14}}/>
                                                )}
                                                {ch.name}
                                            </label>
                                        ))}
                                    </div>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer'}}>
                                        <input
                                            type="checkbox"
                                            checked={form.notify_on_success || false}
                                            onChange={(e) => setForm({...form, notify_on_success: e.target.checked})}
                                            style={{width: 14, height: 14, cursor: 'pointer'}}
                                        />
                                        <span style={{fontSize: 12, color: 'var(--text)'}}>成功时也发送通知</span>
                                    </label>
                                </div>
                            </div>
                            <div style={{display: 'flex', gap: 10, justifyContent: 'flex-end', marginTop: 16, paddingTop: 16, borderTop: '1px solid var(--border)'}}>
                                <button onClick={() => {setShowForm(false); setEditingProbe(null);}} style={{padding: '8px 16px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, color: 'var(--text)'}}>取消</button>
                                <button onClick={handleCreate} disabled={!form.name || !form.url} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text)', border: '1px solid var(--border)', borderRadius: 6, cursor: form.name && form.url ? 'pointer' : 'not-allowed', fontSize: 13, display: 'flex', alignItems: 'center', gap: 4}}><i className={`bi ${editingProbe ? 'bi-check-lg' : 'bi-plus-lg'}`}/>{editingProbe ? '保存' : '创建'}</button>
                            </div>
                        </div>
                    </div>
                )}

                {showRecords && (
                    <div style={{position: 'fixed', top: 0, right: 0, bottom: 0, left: 0, zIndex: 1000, display: 'flex', overflow: 'hidden'}}>
                        <div onClick={() => setShowRecords(null)} style={{flex: 1, background: 'rgba(0,0,0,0.3)'}}/>
                        <div style={{width: 500, background: 'var(--surface)', borderLeft: '1px solid var(--border)', display: 'flex', flexDirection: 'column', boxShadow: '-4px 0 20px rgba(0,0,0,0.15)', overflow: 'hidden'}}>
                            <div style={{padding: '16px 20px', borderBottom: '1px solid var(--border)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexShrink: 0}}>
                                <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}><i className="bi bi-clock-history" style={{marginRight: 8}}/>检测记录 - {showRecords.name}</h3>
                                <button onClick={() => setShowRecords(null)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 16}}><i className="bi bi-x-lg"/></button>
                            </div>
                            <div style={{position: 'sticky', top: 0, zIndex: 10, background: 'var(--surface)', padding: 16, paddingBottom: 8}}>
                                <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: 20}}>
                                    <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 12}}>
                                        <h3 style={{margin: 0, fontSize: 13, fontWeight: 600}}>
                                            <i className="bi bi-graph-up" style={{marginRight: 6}}/>拨测状态趋势
                                        </h3>
                                        <div style={{display: 'flex', gap: 4}}>
                                            {[
                                                {k:'30m', l:'30分钟'},{k:'1h', l:'1小时'},{k:'6h', l:'6小时'},{k:'1d', l:'1天'},{k:'7d', l:'7天'}
                                            ].map(({k, l}) => (
                                                <button key={k} onClick={() => setChartRange(k)}
                                                    style={{padding: '3px 8px', fontSize: 10, border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer',
                                                        background: chartRange === k ? 'var(--accent)' : 'var(--surface-2)',
                                                        color: chartRange === k ? '#fff' : 'var(--text)'}}>
                                                    {l}
                                                </button>
                                            ))}
                                        </div>
                                    </div>
                                    <div style={{background: 'var(--surface-2)', borderRadius: 8, padding: '12px 12px 20px', position: 'relative'}}>
                                        <canvas ref={canvasRef} style={{width: '100%', height: 200, cursor: 'crosshair'}}
                                            onMouseMove={(e) => {
                                                const canvas = canvasRef.current;
                                                if (!canvas || chartPointsRef.current.length === 0) return;
                                                const rect = canvas.getBoundingClientRect();
                                                const mx = e.clientX - rect.left;
                                                const my = e.clientY - rect.top;
                                                let closest = null, minDist = 20;
                                                chartPointsRef.current.forEach(p => {
                                                    const d = Math.sqrt((mx - p.x)**2 + (my - p.y)**2);
                                                    if (d < minDist) { minDist = d; closest = p; }
                                                });
                                                if (closest) {
                                                    setTooltip({x: e.clientX - rect.left, y: e.clientY - rect.top - 40, time: new Date(closest.record.created_at).toLocaleString('zh-CN'), status: closest.record.matched ? '成功' : '失败', code: closest.record.status_code});
                                                } else {
                                                    setTooltip(null);
                                                }
                                            }}
                                            onMouseLeave={() => setTooltip(null)}/>
                                        {tooltip && (
                                            <div style={{position: 'absolute', left: tooltip.x, top: tooltip.y, transform: 'translateX(-50%)', background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 6, padding: '6px 10px', fontSize: 11, whiteSpace: 'nowrap', pointerEvents: 'none', zIndex: 20, boxShadow: '0 2px 8px rgba(0,0,0,0.15)'}}>
                                                <div style={{color: 'var(--text-3)', marginBottom: 2}}>{tooltip.time}</div>
                                                <div style={{fontWeight: 600, color: tooltip.status === '成功' ? 'var(--green)' : 'var(--red)'}}>{tooltip.status} ({tooltip.code})</div>
                                            </div>
                                        )}
                                    </div>
                                </div>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', padding: 16, paddingTop: 8, minHeight: 0}}>
                                {recordsLoading ? (
                                    <div style={{padding: 30, textAlign: 'center', color: 'var(--text-3)'}}>加载中...</div>
                                ) : records.length === 0 ? (
                                    <div className="empty-state">
                                        <div className="empty-icon"><i className="bi bi-clipboard2-data"/></div>
                                        <p>暂无检测记录</p>
                                    </div>
                                ) : (
                                    records.slice((recordsPage - 1) * recordsPerPage, recordsPage * recordsPerPage).map(rec => {
                                        const isExpanded = expandedRecords[rec.id];
                                        return (
                                        <div key={rec.id} style={{padding: '12px 14px', marginBottom: 10, background: 'var(--surface-2)', borderRadius: 8, border: '1px solid var(--border)'}}>
                                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 6}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <span style={{width: 6, height: 6, borderRadius: '50%', background: rec.matched ? 'var(--green)' : 'var(--red)'}}/>
                                                    <span style={{fontSize: 12, fontWeight: 500}}>状态码: {rec.status_code}</span>
                                                    <span style={{fontSize: 11, color: 'var(--text-3)'}}>{rec.latency}ms</span>
                                                </div>
                                                <span style={{fontSize: 10, color: 'var(--text-3)'}}>{new Date(rec.created_at).toLocaleString('zh-CN')}</span>
                                            </div>
                                            {rec.error && <div style={{fontSize: 11, color: 'var(--red)', marginTop: 4}}>{rec.error}</div>}
                                            {rec.response && (
                                                <div onClick={() => setExpandedRecords(prev => ({...prev, [rec.id]: !prev[rec.id]}))} style={{fontSize: 10, color: 'var(--text-3)', marginTop: 4, maxHeight: isExpanded ? 400 : 60, overflow: 'auto', fontFamily: 'monospace', cursor: 'pointer', transition: 'max-height 0.2s', wordBreak: 'break-all', whiteSpace: 'pre-wrap'}} title={isExpanded ? '点击收起' : '点击展开'}>
                                                    {rec.response}
                                                </div>
                                            )}
                                        </div>
                                        );
                                    })
                                )}
                            </div>
                            {records.length > 0 && (
                                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, padding: '12px 20px', borderTop: '1px solid var(--border)', background: 'var(--surface)', flexShrink: 0}}>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                        <select className="web-probe-records-page-select" value={recordsPerPage} onChange={(e) => {setRecordsPerPage(Number(e.target.value)); setRecordsPage(1);}}>
                                            <option value={10}>10条/页</option>
                                            <option value={20}>20条/页</option>
                                            <option value={50}>50条/页</option>
                                            <option value={100}>100条/页</option>
                                        </select>
                                        <span style={{fontSize: 10, color: 'var(--text-3)'}}>共 {records.length} 条</span>
                                    </div>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                        <button onClick={() => setRecordsPage(p => Math.max(1, p - 1))} disabled={recordsPage === 1} style={{padding: '4px 8px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: recordsPage === 1 ? 'not-allowed' : 'pointer', fontSize: 11, color: recordsPage === 1 ? 'var(--text-3)' : 'var(--text)'}}>
                                            <i className="bi bi-chevron-left"/>
                                        </button>
                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>{recordsPage} / {Math.ceil(records.length / recordsPerPage) || 1}</span>
                                        <button onClick={() => setRecordsPage(p => Math.min(Math.ceil(records.length / recordsPerPage), p + 1))} disabled={recordsPage === Math.ceil(records.length / recordsPerPage) || records.length === 0} style={{padding: '4px 8px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: recordsPage === Math.ceil(records.length / recordsPerPage) || records.length === 0 ? 'not-allowed' : 'pointer', fontSize: 11, color: recordsPage === Math.ceil(records.length / recordsPerPage) || records.length === 0 ? 'var(--text-3)' : 'var(--text)'}}>
                                            <i className="bi bi-chevron-right"/>
                                        </button>
                                    </div>
                                </div>
                            )}
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
}
