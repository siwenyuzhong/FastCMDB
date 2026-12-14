import React, {useState, useEffect, useRef} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import {getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';

function Surveillance() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [permissions, setPermissions] = useState({read: null});
    const [stats, setStats] = useState(null);
    const [scenes, setScenes] = useState([]);
    const [alerts, setAlerts] = useState([]);
    const [activeScene, setActiveScene] = useState(null);
    const [targets, setTargets] = useState([]);
    const [middleware, setMiddleware] = useState([]);
    const [probes, setProbes] = useState([]);
    const [processes, setProcesses] = useState([]);
    const [trendData, setTrendData] = useState(null);
    const [resources, setResources] = useState([]);
    const chartRef = useRef(null);
    const canvasRef = useRef(null);

    // 增加设备弹窗相关状态
    const [showAddDeviceModal, setShowAddDeviceModal] = useState(false);
    const [hostTypes, setHostTypes] = useState([]);
    const [selectedHostType, setSelectedHostType] = useState('');
    const [newDevice, setNewDevice] = useState({
        name: '',
        ip_address: '',
        port: 22,
        username: '',
        description: ''
    });

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {Authorization: `Bearer ${t}`} : {};
    };

    // Check permissions
    useEffect(() => {
        const cmdbBase = getCmdbApiBase();
        const checkPerms = async () => {
            try {
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=surveillance&resource_id=*&permission=surveillance:read`, {headers: authHeaders()});
                const data = await res.json();
                setPermissions({read: data.allowed});
            } catch (e) {
                console.error('权限检查失败', e);
            }
        };
        checkPerms();
    }, []);

    useEffect(() => {
        if (permissions.read) {
            // 独立获取每个接口，先完成先显示
            fetch('/api/surveillance/overview', {headers: authHeaders()}).then(r => r.ok ? r.json() : null).then(setStats).catch(() => {
            });
            fetch('/api/surveillance/scenes', {headers: authHeaders()}).then(r => r.ok ? r.json() : []).then(d => setScenes(Array.isArray(d) ? d : [])).catch(() => {
            });
            fetch('/api/surveillance/alerts', {headers: authHeaders()}).then(r => r.ok ? r.json() : []).then(d => setAlerts(Array.isArray(d) ? d : [])).catch(() => {
            });
            fetch('/api/surveillance/trend', {headers: authHeaders()}).then(r => r.ok ? r.json() : null).then(setTrendData).catch(() => {
            });
            fetch('/api/surveillance/resources', {headers: authHeaders()}).then(r => r.ok ? r.json() : []).then(d => setResources(Array.isArray(d) ? d : [])).catch(() => {
            });
            fetch('/api/surveillance/middleware', {headers: authHeaders()}).then(r => r.ok ? r.json() : []).then(d => setMiddleware(Array.isArray(d) ? d : [])).catch(() => {
            });
            fetch('/api/surveillance/probes', {headers: authHeaders()}).then(r => r.ok ? r.json() : []).then(d => setProbes(Array.isArray(d) ? d : [])).catch(() => {
            });
            fetch('/api/surveillance/processes', {headers: authHeaders()}).then(r => r.ok ? r.json() : []).then(d => setProcesses(Array.isArray(d) ? d : [])).catch(() => {
            });
        }
    }, [permissions.read]);

    // 获取设备类型列表
    const fetchHostTypes = async () => {
        try {
            const res = await fetch('/api/surveillance/host-types', {headers: authHeaders()});
            const data = await res.json();
            setHostTypes(data || []);
        } catch (err) {
            console.error('Failed to load host types:', err);
            setHostTypes([{type: 'linux', count: 0}, {type: 'windows', count: 0}]);
        }
    };

    // 打开增加设备弹窗
    const handleOpenAddDevice = () => {
        fetchHostTypes();
        setShowAddDeviceModal(true);
    };

    // 关闭增加设备弹窗
    const handleCloseAddDevice = () => {
        setShowAddDeviceModal(false);
        setSelectedHostType('');
        setNewDevice({name: '', ip_address: '', port: 22, username: '', description: ''});
    };

    // 提交增加设备
    const handleSubmitAddDevice = async () => {
        if (!selectedHostType || !newDevice.name || !newDevice.ip_address) {
            alert('请填写必要信息');
            return;
        }

        try {
            const res = await fetch('/api/surveillance/host-monitor/hosts', {
                method: 'POST',
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify({
                    ...newDevice,
                    host_type: selectedHostType,
                    auth_type: 'password'
                })
            });
            if (res.ok) {
                handleCloseAddDevice();
                // 刷新页面数据
                window.location.reload();
            } else {
                alert('添加设备失败');
            }
        } catch (err) {
            console.error('Failed to add device:', err);
            alert('添加设备失败');
        }
    };

    useEffect(() => {
        if (trendData && canvasRef.current) {
            drawChart();
        }
    }, [trendData]);

    const drawChart = () => {
        const canvas = canvasRef.current;
        if (!canvas) return;
        const ctx = canvas.getContext('2d');
        const dpr = window.devicePixelRatio || 1;
        const rect = canvas.parentElement.getBoundingClientRect();

        canvas.width = rect.width * dpr;
        canvas.height = rect.height * dpr;
        canvas.style.width = rect.width + 'px';
        canvas.style.height = rect.height + 'px';
        ctx.scale(dpr, dpr);

        const w = rect.width;
        const h = rect.height;
        const pad = {top: 20, right: 20, bottom: 30, left: 46};
        const cw = w - pad.left - pad.right;
        const ch = h - pad.top - pad.bottom;

        ctx.clearRect(0, 0, w, h);

        // Grid
        ctx.strokeStyle = theme === 'dark' ? '#1e2738' : '#e5e7eb';
        ctx.lineWidth = 0.5;
        for (let i = 0; i <= 4; i++) {
            const y = pad.top + (ch / 4) * i;
            ctx.beginPath();
            ctx.moveTo(pad.left, y);
            ctx.lineTo(w - pad.right, y);
            ctx.stroke();

            ctx.fillStyle = theme === 'dark' ? '#4a5568' : '#9ca3af';
            ctx.font = '10px monospace';
            ctx.textAlign = 'right';
            ctx.fillText((100 - 25 * i) + '%', pad.left - 8, y + 3);
        }

        // Time labels
        ctx.fillStyle = theme === 'dark' ? '#4a5568' : '#9ca3af';
        ctx.textAlign = 'center';
        const labels = ['-6h', '-5h', '-4h', '-3h', '-2h', '-1h', '现在'];
        labels.forEach((l, i) => {
            const x = pad.left + (cw / (labels.length - 1)) * i;
            ctx.fillText(l, x, h - 8);
        });

        const drawArea = (data, color, alphaColor) => {
            const points = data.length;
            const step = cw / (points - 1);

            ctx.beginPath();
            ctx.moveTo(pad.left, pad.top + ch);
            data.forEach((v, i) => {
                const x = pad.left + step * i;
                const y = pad.top + ch - (v / 100) * ch;
                if (i === 0) ctx.lineTo(x, y);
                else {
                    const px = pad.left + step * (i - 1);
                    const py = pad.top + ch - (data[i - 1] / 100) * ch;
                    const cx = (px + x) / 2;
                    ctx.bezierCurveTo(cx, py, cx, y, x, y);
                }
            });
            ctx.lineTo(pad.left + cw, pad.top + ch);
            ctx.closePath();
            const grad = ctx.createLinearGradient(0, pad.top, 0, pad.top + ch);
            grad.addColorStop(0, alphaColor);
            grad.addColorStop(1, 'transparent');
            ctx.fillStyle = grad;
            ctx.fill();

            ctx.beginPath();
            data.forEach((v, i) => {
                const x = pad.left + step * i;
                const y = pad.top + ch - (v / 100) * ch;
                if (i === 0) ctx.moveTo(x, y);
                else {
                    const px = pad.left + step * (i - 1);
                    const py = pad.top + ch - (data[i - 1] / 100) * ch;
                    const cx = (px + x) / 2;
                    ctx.bezierCurveTo(cx, py, cx, y, x, y);
                }
            });
            ctx.strokeStyle = color;
            ctx.lineWidth = 2;
            ctx.stroke();
        };

        if (trendData?.mem) drawArea(trendData.mem, '#7c4dff', 'rgba(124,77,255,0.08)');
        if (trendData?.cpu) drawArea(trendData.cpu, '#00e5ff', 'rgba(0,229,255,0.1)');
    };

    const handleSceneClick = (scene) => {
        setActiveScene(scene);
        fetch(`/api/surveillance/targets/${scene.id}`, {headers: authHeaders()})
            .then(r => r.json())
            .then(data => setTargets(data))
            .catch(err => console.error('Failed to load targets:', err));
    };

    const getStatusColor = (status) => {
        switch (status) {
            case 'online':
            case 'ok':
            case 'up':
                return 'var(--green)';
            case 'warning':
            case 'slow':
                return 'var(--orange)';
            case 'critical':
            case 'error':
            case 'down':
                return 'var(--red)';
            default:
                return 'var(--text-3)';
        }
    };

    const getStatusBg = (status) => {
        switch (status) {
            case 'online':
            case 'ok':
            case 'up':
                return 'rgba(0,230,118,0.12)';
            case 'warning':
            case 'slow':
                return 'rgba(255,145,0,0.12)';
            case 'critical':
            case 'error':
            case 'down':
                return 'rgba(255,23,68,0.12)';
            default:
                return 'rgba(100,116,139,0.12)';
        }
    };

    if (permissions.read === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="监控管理"
                    subtitle="全栈监控平台"
                    brandIcon="bi bi-activity"
                    onNavigate={navigate}
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={logout}
                />
                <div className="app-content surveillance-page">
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
                title="监控管理"
                subtitle="全栈监控平台"
                brandIcon="bi bi-activity"
                featureName="监控管理"
                message="您没有访问监控管理的权限，请联系管理员"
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
                title="监控管理"
                subtitle="全栈监控平台"
                brandIcon="bi bi-activity"
                onNavigate={navigate}
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={logout}
            />

            <div className="app-content surveillance-page">
                {/* Stats Row */}
                {stats && (
                    <div style={{display: 'grid', gridTemplateColumns: 'repeat(5, 1fr)', gap: 16, marginBottom: 24}}>
                        <StatCard
                            label="设备在线"
                            value={stats.onlineDevices}
                            suffix={`/ ${stats.totalDevices} 总计`}
                            color="var(--green)"
                            icon="bi-check-circle"
                            extraInfo={
                                <>
                                    <span style={{color: 'var(--green)'}}>在线: {stats.onlineDevices}</span>
                                    <span style={{color: 'var(--text-3)'}}>|</span>
                                    <span style={{color: 'var(--red)'}}>离线: {stats.offlineDevices}</span>
                                </>
                            }
                        />
                        <StatCard
                            label="策略数量"
                            value={stats.policies}
                            color="var(--accent)"
                            icon="bi-list-check"
                        />
                        <StatCard
                            label="网页拨测"
                            value={stats.webProbes}
                            color="var(--orange)"
                            icon="bi-globe"
                        />
                        <StatCard
                            label="告警事件"
                            value={stats.alertEvents}
                            color="#38bdf8"
                            icon="bi-exclamation-triangle"
                        />
                        <StatCard
                            label="巡检任务"
                            value={stats.inspectionTasks}
                            color="#94a3b8"
                            icon="bi-clipboard-check"
                        />
                    </div>
                )}

                {/* Middle Row */}
                <div style={{display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 16, marginBottom: 24}}>
                    {/* Scenes Grid */}
                    <div style={{
                        background: 'var(--surface)',
                        border: '1px solid var(--border)',
                        borderRadius: 12,
                        overflow: 'hidden'
                    }}>
                        <div style={{
                            padding: '14px 20px',
                            borderBottom: '1px solid var(--border)',
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'space-between'
                        }}>
                            <span style={{fontSize: 13, fontWeight: 500, color: 'var(--text)'}}>设备监控</span>
                        </div>
                        <div style={{
                            padding: 16,
                            display: 'grid',
                            gridTemplateColumns: `repeat(${Math.min(scenes.length, 3)}, 1fr)`,
                            gap: 12,
                            maxHeight: 300,
                            overflowY: 'auto'
                        }}>
                            {scenes.map(scene => (
                                <div key={scene.id}
                                     onClick={() => handleSceneClick(scene)}
                                     style={{
                                         padding: 16,
                                         background: activeScene?.id === scene.id ? 'var(--accent-dim)' : 'var(--surface-2)',
                                         border: `1px solid ${activeScene?.id === scene.id ? 'var(--accent)' : 'var(--border-2)'}`,
                                         borderRadius: 10,
                                         cursor: 'pointer',
                                         transition: 'all 0.2s',
                                     }}>
                                    <div style={{
                                        display: 'flex',
                                        alignItems: 'center',
                                        justifyContent: 'space-between',
                                        marginBottom: 8
                                    }}>
                                        <i className={`bi ${scene.icon}`}
                                           style={{fontSize: 20, color: getStatusColor(scene.status)}}/>
                                        <span style={{
                                            fontSize: 10,
                                            padding: '2px 6px',
                                            borderRadius: 10,
                                            background: scene.alertCount > 0 ? 'var(--red-dim)' : 'var(--surface)',
                                            color: scene.alertCount > 0 ? 'var(--red)' : 'var(--text-3)'
                                        }}>
                                            {scene.alertCount}
                                        </span>
                                    </div>
                                    <div style={{
                                        fontSize: 13,
                                        fontWeight: 500,
                                        color: 'var(--text)',
                                        marginBottom: 4
                                    }}>{scene.name}</div>
                                    <div style={{fontSize: 11, color: 'var(--text-3)'}}>{scene.count} 台设备</div>
                                </div>
                            ))}
                        </div>
                    </div>

                    {/* Alerts */}
                    <div style={{
                        background: 'var(--surface)',
                        border: '1px solid var(--border)',
                        borderRadius: 12,
                        overflow: 'hidden'
                    }}>
                        <div style={{
                            padding: '14px 20px',
                            borderBottom: '1px solid var(--border)',
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'space-between'
                        }}>
                            <span style={{fontSize: 13, fontWeight: 500, color: 'var(--text)'}}>最新告警</span>
                        </div>
                        <div style={{maxHeight: 316, overflowY: 'auto'}}>
                            {alerts.map(alert => (
                                <div key={alert.id} style={{
                                    display: 'flex', alignItems: 'flex-start', padding: '12px 20px',
                                    borderBottom: '1px solid var(--border)', gap: 12, cursor: 'pointer',
                                    transition: 'background 0.15s',
                                }}>
                                    <span style={{
                                        width: 8, height: 8, borderRadius: '50%', marginTop: 5, flexShrink: 0,
                                        background: alert.level === 'critical' ? 'var(--red)' : alert.level === 'warning' ? 'var(--orange)' : 'var(--accent)',
                                        boxShadow: alert.level === 'critical' ? '0 0 8px rgba(255,23,68,0.5)' : 'none',
                                    }}/>
                                    <div style={{flex: 1, minWidth: 0}}>
                                        <div style={{
                                            fontSize: 12,
                                            color: 'var(--text)',
                                            fontWeight: 500,
                                            marginBottom: 3,
                                            whiteSpace: 'nowrap',
                                            overflow: 'hidden',
                                            textOverflow: 'ellipsis'
                                        }}>
                                            {alert.message}
                                        </div>
                                        <div style={{
                                            fontSize: 11,
                                            color: 'var(--text-3)',
                                            whiteSpace: 'nowrap',
                                            overflow: 'hidden',
                                            textOverflow: 'ellipsis'
                                        }}>
                                            {alert.value === 'pending' ? '未恢复' : '已恢复'} / {alert.threshold}
                                        </div>
                                    </div>
                                    <span style={{fontSize: 10, color: 'var(--text-3)', flexShrink: 0, marginTop: 2}}>
                                        {formatTime(alert.createdAt)}
                                    </span>
                                </div>
                            ))}
                        </div>
                    </div>
                </div>

                {/* Bottom Row */}
                <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: 16, marginBottom: 24}}>
                    {/* Middleware */}
                    <div style={{
                        background: 'var(--surface)',
                        border: '1px solid var(--border)',
                        borderRadius: 12,
                        overflow: 'hidden'
                    }}>
                        <div style={{padding: '14px 20px', borderBottom: '1px solid var(--border)'}}>
                            <span style={{fontSize: 13, fontWeight: 500, color: 'var(--text)'}}>进程内存 Top 5</span>
                        </div>
                        <div>
                            {middleware.map((svc, i) => (
                                <div key={i} style={{
                                    display: 'flex', alignItems: 'center', padding: '10px 20px',
                                    borderBottom: '1px solid var(--border)', gap: 12, cursor: 'pointer',
                                }}>
                                    <div style={{
                                        width: 32, height: 32, borderRadius: 8,
                                        display: 'flex', alignItems: 'center', justifyContent: 'center',
                                        fontSize: 14, fontWeight: 600, flexShrink: 0,
                                        background: getStatusBg(svc.status), color: getStatusColor(svc.status),
                                    }}>
                                        {(svc.icon || svc.name.charAt(0)).toUpperCase()}
                                    </div>
                                    <div style={{flex: 1, minWidth: 0}}>
                                        <div style={{
                                            fontSize: 12,
                                            color: 'var(--text)',
                                            fontWeight: 500,
                                            overflow: 'hidden',
                                            textOverflow: 'ellipsis',
                                            whiteSpace: 'nowrap',
                                        }} title={svc.name}>{svc.name}</div>
                                        <div style={{fontSize: 10, color: 'var(--text-3)'}}>{svc.type}</div>
                                    </div>
                                    <span style={{
                                        fontSize: 11,
                                        color: 'var(--text-3)',
                                        fontFamily: 'monospace',
                                        flexShrink: 0
                                    }}>
                                        {svc.uptime}
                                    </span>
                                </div>
                            ))}
                        </div>
                    </div>

                    {/* Process Top 5 */}
                    <div style={{
                        background: 'var(--surface)',
                        border: '1px solid var(--border)',
                        borderRadius: 12,
                        overflow: 'hidden'
                    }}>
                        <div style={{padding: '14px 20px', borderBottom: '1px solid var(--border)'}}>
                            <span style={{fontSize: 13, fontWeight: 500, color: 'var(--text)'}}>进程 Top 5 · CPU</span>
                        </div>
                        <div>
                            {processes.map((proc, i) => (
                                <div key={i} style={{
                                    display: 'flex', alignItems: 'center', padding: '10px 20px',
                                    borderBottom: '1px solid var(--border)', gap: 12, cursor: 'pointer',
                                }}>
                                    <span style={{
                                        width: 100,
                                        fontSize: 12,
                                        color: 'var(--text-2)',
                                        flexShrink: 0,
                                        overflow: 'hidden',
                                        textOverflow: 'ellipsis',
                                        whiteSpace: 'nowrap',
                                    }} title={proc.name}>
                                        {proc.name}
                                    </span>
                                    <div style={{
                                        flex: 1,
                                        height: 8,
                                        background: 'var(--surface-3)',
                                        borderRadius: 4,
                                        overflow: 'hidden'
                                    }}>
                                        <div style={{
                                            height: '100%', borderRadius: 4,
                                            width: `${proc.cpu}%`,
                                            background: proc.status === 'warn' ? 'linear-gradient(90deg, var(--orange), #ffc107)' : 'linear-gradient(90deg, var(--green), #00c853)',
                                        }}/>
                                    </div>
                                    <span style={{
                                        fontSize: 12,
                                        fontFamily: 'monospace',
                                        fontWeight: 500,
                                        width: 50,
                                        textAlign: 'right',
                                        flexShrink: 0,
                                        color: proc.status === 'warn' ? 'var(--orange)' : 'var(--green)',
                                    }}>
                                        {proc.cpu}%
                                    </span>
                                </div>
                            ))}
                        </div>
                    </div>

                    {/* Probe */}
                    <div style={{
                        background: 'var(--surface)',
                        border: '1px solid var(--border)',
                        borderRadius: 12,
                        overflow: 'hidden'
                    }}>
                        <div style={{
                            padding: '14px 20px',
                            borderBottom: '1px solid var(--border)',
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'space-between'
                        }}>
                            <span style={{fontSize: 13, fontWeight: 500, color: 'var(--text)'}}>网页拨测</span>
                        </div>
                        <div>
                            {probes.slice(0, 4).map((probe, i) => (
                                <div key={i} style={{
                                    display: 'flex', alignItems: 'center', padding: '10px 20px',
                                    borderBottom: '1px solid var(--border)', gap: 12, cursor: 'pointer',
                                }}>
                                    <span style={{
                                        width: 6, height: 6, borderRadius: '50%', flexShrink: 0,
                                        background: probe.status === 'up' ? 'var(--green)' : probe.status === 'slow' ? 'var(--orange)' : 'var(--red)',
                                        boxShadow: probe.status === 'down' ? '0 0 6px rgba(255,23,68,0.5)' : 'none',
                                    }}/>
                                    <div style={{flex: 1, minWidth: 0}}>
                                        <div style={{
                                            fontSize: 11,
                                            fontFamily: 'monospace',
                                            color: 'var(--accent)',
                                            whiteSpace: 'nowrap',
                                            overflow: 'hidden',
                                            textOverflow: 'ellipsis'
                                        }}>
                                            {probe.url}
                                        </div>
                                    </div>
                                    <span style={{
                                        fontSize: 12, fontFamily: 'monospace',
                                        color: probe.status === 'up' ? 'var(--green)' : probe.status === 'slow' ? 'var(--orange)' : 'var(--red)',
                                    }}>
                                        {probe.latency}
                                    </span>
                                </div>
                            ))}
                        </div>
                    </div>
                </div>

                {/* Targets Table (when scene is selected) */}
                {activeScene && targets.length > 0 && (
                    <div style={{
                        background: 'var(--surface)',
                        border: '1px solid var(--border)',
                        borderRadius: 12,
                        overflow: 'hidden',
                        marginBottom: 24
                    }}>
                        <div style={{
                            padding: '14px 20px',
                            borderBottom: '1px solid var(--border)',
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'space-between'
                        }}>
                            <span style={{fontSize: 13, fontWeight: 500, color: 'var(--text)'}}>
                                {activeScene.name} · 设备列表
                            </span>
                            <button onClick={() => {
                                setActiveScene(null);
                                setTargets([]);
                            }}
                                    style={{
                                        fontSize: 11,
                                        border: '1px solid var(--border)',
                                        background: 'var(--surface-2)',
                                        color: 'var(--text-2)',
                                        borderRadius: 6,
                                        padding: '4px 12px',
                                        cursor: 'pointer'
                                    }}>
                                关闭
                            </button>
                        </div>
                        <table style={{width: '100%', borderCollapse: 'collapse'}}>
                            <thead>
                            <tr style={{borderBottom: '2px solid var(--border)'}}>
                                <th style={{
                                    padding: '10px 20px',
                                    textAlign: 'left',
                                    fontSize: 10,
                                    fontWeight: 500,
                                    color: 'var(--text-3)',
                                    textTransform: 'uppercase',
                                    letterSpacing: '0.5px',
                                    fontFamily: 'monospace'
                                }}>名称
                                </th>
                                <th style={{
                                    padding: '10px 20px',
                                    textAlign: 'left',
                                    fontSize: 10,
                                    fontWeight: 500,
                                    color: 'var(--text-3)',
                                    textTransform: 'uppercase',
                                    letterSpacing: '0.5px',
                                    fontFamily: 'monospace'
                                }}>IP
                                </th>
                                <th style={{
                                    padding: '10px 20px',
                                    textAlign: 'left',
                                    fontSize: 10,
                                    fontWeight: 500,
                                    color: 'var(--text-3)',
                                    textTransform: 'uppercase',
                                    letterSpacing: '0.5px',
                                    fontFamily: 'monospace'
                                }}>类型
                                </th>
                                <th style={{
                                    padding: '10px 20px',
                                    textAlign: 'left',
                                    fontSize: 10,
                                    fontWeight: 500,
                                    color: 'var(--text-3)',
                                    textTransform: 'uppercase',
                                    letterSpacing: '0.5px',
                                    fontFamily: 'monospace'
                                }}>状态
                                </th>
                                <th style={{
                                    padding: '10px 20px',
                                    textAlign: 'left',
                                    fontSize: 10,
                                    fontWeight: 500,
                                    color: 'var(--text-3)',
                                    textTransform: 'uppercase',
                                    letterSpacing: '0.5px',
                                    fontFamily: 'monospace'
                                }}>CPU
                                </th>
                                <th style={{
                                    padding: '10px 20px',
                                    textAlign: 'left',
                                    fontSize: 10,
                                    fontWeight: 500,
                                    color: 'var(--text-3)',
                                    textTransform: 'uppercase',
                                    letterSpacing: '0.5px',
                                    fontFamily: 'monospace'
                                }}>内存
                                </th>
                            </tr>
                            </thead>
                            <tbody>
                            {targets.map(target => (
                                <tr key={target.id} style={{borderBottom: '1px solid var(--border)'}}>
                                    <td style={{
                                        padding: '11px 20px',
                                        fontSize: 12,
                                        fontWeight: 500,
                                        color: 'var(--text)'
                                    }}>{target.name}</td>
                                    <td style={{
                                        padding: '11px 20px',
                                        fontSize: 12,
                                        fontFamily: 'monospace',
                                        color: 'var(--text-2)'
                                    }}>{target.ip}</td>
                                    <td style={{
                                        padding: '11px 20px',
                                        fontSize: 12,
                                        color: 'var(--text-2)'
                                    }}>{target.type}</td>
                                    <td style={{padding: '11px 20px'}}>
                                            <span style={{
                                                display: 'inline-flex', alignItems: 'center', gap: 6,
                                                fontSize: 12, fontFamily: 'monospace',
                                                color: getStatusColor(target.status),
                                            }}>
                                                <span style={{
                                                    width: 6, height: 6, borderRadius: '50%',
                                                    background: getStatusColor(target.status),
                                                }}/>
                                                {target.status === 'online' ? '在线' : target.status === 'warning' ? '告警' : '离线'}
                                            </span>
                                    </td>
                                    <td style={{
                                        padding: '11px 20px',
                                        fontSize: 12,
                                        fontFamily: 'monospace',
                                        color: 'var(--text)'
                                    }}>{target.metrics?.cpu}%
                                    </td>
                                    <td style={{
                                        padding: '11px 20px',
                                        fontSize: 12,
                                        fontFamily: 'monospace',
                                        color: 'var(--text)'
                                    }}>{target.metrics?.memory}%
                                    </td>
                                </tr>
                            ))}
                            </tbody>
                        </table>
                    </div>
                )}
            </div>

            {/* 增加设备弹窗 */}
            {showAddDeviceModal && (
                <div style={{
                    position: 'fixed', top: 0, left: 0, right: 0, bottom: 0,
                    background: 'rgba(0, 0, 0, 0.5)', display: 'flex', alignItems: 'center', justifyContent: 'center',
                    zIndex: 1000
                }}>
                    <div style={{
                        background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12,
                        width: 480, maxHeight: '80vh', overflow: 'auto'
                    }}>
                        <div style={{
                            padding: '16px 20px',
                            borderBottom: '1px solid var(--border)',
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'space-between'
                        }}>
                            <span style={{fontSize: 15, fontWeight: 500, color: 'var(--text)'}}>增加设备</span>
                            <button onClick={handleCloseAddDevice} style={{
                                background: 'none',
                                border: 'none',
                                color: 'var(--text-3)',
                                cursor: 'pointer',
                                fontSize: 18
                            }}>
                                <i className="bi bi-x-lg"></i>
                            </button>
                        </div>
                        <div style={{padding: 20}}>
                            {/* 设备类型选择 */}
                            <div style={{marginBottom: 16}}>
                                <label
                                    style={{display: 'block', fontSize: 12, color: 'var(--text-2)', marginBottom: 6}}>设备类型
                                    *</label>
                                <select
                                    value={selectedHostType}
                                    onChange={(e) => setSelectedHostType(e.target.value)}
                                    style={{
                                        width: '100%',
                                        padding: '8px 12px',
                                        borderRadius: 6,
                                        border: '1px solid var(--border)',
                                        background: 'var(--surface-2)',
                                        color: 'var(--text)',
                                        fontSize: 13,
                                        marginBottom: 8
                                    }}>
                                    <option value="">请选择设备类型</option>
                                    {hostTypes.map(ht => (
                                        <option key={ht.type} value={ht.type}>{ht.type} ({ht.count}台)</option>
                                    ))}
                                </select>
                            </div>

                            {/* 设备名称 */}
                            <div style={{marginBottom: 16}}>
                                <label
                                    style={{display: 'block', fontSize: 12, color: 'var(--text-2)', marginBottom: 6}}>设备名称
                                    *</label>
                                <input
                                    type="text"
                                    value={newDevice.name}
                                    onChange={(e) => setNewDevice({...newDevice, name: e.target.value})}
                                    placeholder="请输入设备名称"
                                    style={{
                                        width: '100%',
                                        padding: '8px 12px',
                                        borderRadius: 6,
                                        border: '1px solid var(--border)',
                                        background: 'var(--surface-2)',
                                        color: 'var(--text)',
                                        fontSize: 13
                                    }}
                                />
                            </div>

                            {/* IP地址 */}
                            <div style={{marginBottom: 16}}>
                                <label
                                    style={{display: 'block', fontSize: 12, color: 'var(--text-2)', marginBottom: 6}}>IP地址
                                    *</label>
                                <input
                                    type="text"
                                    value={newDevice.ip_address}
                                    onChange={(e) => setNewDevice({...newDevice, ip_address: e.target.value})}
                                    placeholder="请输入IP地址"
                                    style={{
                                        width: '100%',
                                        padding: '8px 12px',
                                        borderRadius: 6,
                                        border: '1px solid var(--border)',
                                        background: 'var(--surface-2)',
                                        color: 'var(--text)',
                                        fontSize: 13
                                    }}
                                />
                            </div>

                            {/* 端口 */}
                            <div style={{marginBottom: 16}}>
                                <label style={{
                                    display: 'block',
                                    fontSize: 12,
                                    color: 'var(--text-2)',
                                    marginBottom: 6
                                }}>端口</label>
                                <input
                                    type="number"
                                    value={newDevice.port}
                                    onChange={(e) => setNewDevice({...newDevice, port: parseInt(e.target.value) || 22})}
                                    style={{
                                        width: '100%',
                                        padding: '8px 12px',
                                        borderRadius: 6,
                                        border: '1px solid var(--border)',
                                        background: 'var(--surface-2)',
                                        color: 'var(--text)',
                                        fontSize: 13
                                    }}
                                />
                            </div>

                            {/* 用户名 */}
                            <div style={{marginBottom: 16}}>
                                <label style={{
                                    display: 'block',
                                    fontSize: 12,
                                    color: 'var(--text-2)',
                                    marginBottom: 6
                                }}>用户名</label>
                                <input
                                    type="text"
                                    value={newDevice.username}
                                    onChange={(e) => setNewDevice({...newDevice, username: e.target.value})}
                                    placeholder="请输入用户名"
                                    style={{
                                        width: '100%',
                                        padding: '8px 12px',
                                        borderRadius: 6,
                                        border: '1px solid var(--border)',
                                        background: 'var(--surface-2)',
                                        color: 'var(--text)',
                                        fontSize: 13
                                    }}
                                />
                            </div>

                            {/* 描述 */}
                            <div style={{marginBottom: 20}}>
                                <label style={{
                                    display: 'block',
                                    fontSize: 12,
                                    color: 'var(--text-2)',
                                    marginBottom: 6
                                }}>描述</label>
                                <textarea
                                    value={newDevice.description}
                                    onChange={(e) => setNewDevice({...newDevice, description: e.target.value})}
                                    placeholder="请输入设备描述"
                                    rows={3}
                                    style={{
                                        width: '100%',
                                        padding: '8px 12px',
                                        borderRadius: 6,
                                        border: '1px solid var(--border)',
                                        background: 'var(--surface-2)',
                                        color: 'var(--text)',
                                        fontSize: 13,
                                        resize: 'vertical'
                                    }}
                                />
                            </div>

                            {/* 按钮 */}
                            <div style={{display: 'flex', gap: 12, justifyContent: 'flex-end'}}>
                                <button
                                    onClick={handleCloseAddDevice}
                                    style={{
                                        padding: '8px 16px',
                                        borderRadius: 6,
                                        border: '1px solid var(--border)',
                                        background: 'var(--surface-2)',
                                        color: 'var(--text-2)',
                                        cursor: 'pointer',
                                        fontSize: 13
                                    }}>
                                    取消
                                </button>
                                <button
                                    onClick={handleSubmitAddDevice}
                                    style={{
                                        padding: '8px 16px', borderRadius: 6, border: 'none',
                                        background: 'var(--accent)', color: '#fff', cursor: 'pointer', fontSize: 13
                                    }}>
                                    确定
                                </button>
                            </div>
                        </div>
                    </div>
                </div>
            )}

            <style>{`
                @keyframes pulse {
                    0%, 100% { opacity: 1; }
                    50% { opacity: 0.4; }
                }
            `}</style>
        </div>
    );
}

function StatCard({label, value, suffix, change, changeType, subtitle, color, icon, extraInfo}) {
    return (
        <div style={{
            background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12,
            padding: '18px 20px', position: 'relative', overflow: 'hidden',
        }}>
            <div style={{
                position: 'absolute',
                top: 0,
                left: 0,
                right: 0,
                height: 2,
                background: `linear-gradient(90deg, ${color}, transparent)`
            }}/>
            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 12}}>
                <span style={{fontSize: 12, color: 'var(--text-2)'}}>{label}</span>
                <div style={{
                    width: 32, height: 32, borderRadius: 8,
                    display: 'flex', alignItems: 'center', justifyContent: 'center', fontSize: 16,
                    background: `${color}1a`, color: color,
                }}>
                    <i className={`bi ${icon}`}/>
                </div>
            </div>
            <div style={{
                fontSize: 28,
                fontFamily: 'monospace',
                fontWeight: 500,
                color: 'var(--text)',
                lineHeight: 1,
                marginBottom: 6
            }}>
                {value}
            </div>
            <div style={{display: 'flex', alignItems: 'center', gap: 6, fontSize: 11}}>
                {change && (
                    <span style={{
                        fontFamily: 'monospace', fontWeight: 500,
                        color: changeType === 'up' ? 'var(--red)' : changeType === 'down' ? 'var(--green)' : 'var(--text-3)',
                        display: 'flex', alignItems: 'center', gap: 3,
                    }}>
                        {changeType === 'up' ? '↑' : changeType === 'down' ? '↓' : ''} {change}
                    </span>
                )}
                {suffix && <span style={{color: 'var(--text-3)'}}>{suffix}</span>}
                {subtitle && !suffix && <span style={{color: 'var(--text-3)'}}>{subtitle}</span>}
            </div>
            {extraInfo && (
                <div style={{
                    display: 'flex',
                    alignItems: 'center',
                    gap: 8,
                    fontSize: 11,
                    marginTop: 8,
                    paddingTop: 8,
                    borderTop: '1px solid var(--border)'
                }}>
                    {extraInfo}
                </div>
            )}
        </div>
    );
}

function formatTime(dateStr) {
    const date = new Date(dateStr);
    const now = new Date();
    const diff = Math.floor((now - date) / 1000 / 60);
    if (diff < 1) return '刚刚';
    if (diff < 60) return `${diff} 分钟前`;
    if (diff < 1440) return `${Math.floor(diff / 60)} 小时前`;
    return `${Math.floor(diff / 1440)} 天前`;
}

export default Surveillance;
