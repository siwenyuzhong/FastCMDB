import React, {useState, useEffect, useRef} from 'react';
import {useNavigate, useParams} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import {getStoredAuthToken} from '../api';

function HostDetail() {
    const navigate = useNavigate();
    const {id} = useParams();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [host, setHost] = useState(null);
    const [probeHistory, setProbeHistory] = useState([]);
    const [loading, setLoading] = useState(true);
    const [timeRange, setTimeRange] = useState(60);
    const [historyPage, setHistoryPage] = useState(1);
    const [historyPageSize, setHistoryPageSize] = useState(5);

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {Authorization: `Bearer ${t}`} : {};
    };

    useEffect(() => {
        fetchHostDetail();
        fetchProbeHistory();
    }, [id]);

    const fetchHostDetail = async () => {
        try {
            const res = await fetch('/api/surveillance/host-monitor/hosts', {headers: authHeaders()});
            if (!res.ok) throw new Error('Failed to fetch hosts');
            const data = await res.json();
            const found = data.items?.find(h => h.id === id);
            setHost(found || null);
        } catch (err) {
            console.error('Failed to load host:', err);
        } finally {
            setLoading(false);
        }
    };

    const fetchProbeHistory = async () => {
        try {
            const res = await fetch(`/api/surveillance/host-monitor/host/${id}/probe-history`, {headers: authHeaders()});
            if (!res.ok) throw new Error('Failed to fetch history');
            const data = await res.json();
            setProbeHistory(data.items || []);
        } catch (err) {
            console.error('Failed to load history:', err);
        }
    };

    const getStatusColor = (status) => {
        switch(status) {
            case 'online': return 'var(--green)';
            case 'warning': return 'var(--orange)';
            case 'offline': case 'critical': return 'var(--red)';
            default: return 'var(--text-3)';
        }
    };

    const getStatusText = (status) => {
        switch(status) {
            case 'online': return '在线';
            case 'warning': return '告警';
            case 'offline': return '离线';
            case 'critical': return '异常';
            case 'unknown': return '未知';
            default: return '未知';
        }
    };

    if (loading) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="主机监控"
                    subtitle="主机详情"
                    brandIcon="bi bi-pc-display"
                    onNavigate={navigate}
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={logout}
                />
                <div className="app-content" style={{padding: '46px 12px 12px 12px', display: 'flex', alignItems: 'center', justifyContent: 'center'}}>
                    <div style={{color: 'var(--text-3)'}}>加载中...</div>
                </div>
            </div>
        );
    }

    if (!host) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="主机监控"
                    subtitle="主机详情"
                    brandIcon="bi bi-pc-display"
                    onNavigate={navigate}
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={logout}
                />
                <div className="app-content" style={{padding: '46px 12px 12px 12px', display: 'flex', alignItems: 'center', justifyContent: 'center'}}>
                    <div style={{color: 'var(--text-3)'}}>主机不存在</div>
                </div>
            </div>
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="主机监控"
                subtitle="主机详情"
                brandIcon="bi bi-pc-display"
                onNavigate={navigate}
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={logout}
            />
            <div className="app-content" style={{padding: '46px 24px 12px 24px', overflow: 'auto', marginLeft: 6, background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12}}>
                <div style={{marginBottom: 16}}>
                    <button onClick={() => navigate('/host-monitor')} style={{
                        display: 'inline-flex', alignItems: 'center', gap: 4, padding: '6px 12px',
                        background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 6,
                        cursor: 'pointer', fontSize: 12, color: 'var(--text)',
                        transition: 'all 0.2s',
                    }}
                    onMouseEnter={(e) => {e.target.style.background = 'var(--surface-2)'; e.target.style.borderColor = 'var(--accent)';}}
                    onMouseLeave={(e) => {e.target.style.background = 'var(--surface)'; e.target.style.borderColor = 'var(--border)';}}
                    >
                        <i className="bi bi-arrow-left" style={{fontSize: 12}}/> 返回
                    </button>
                </div>

                {/* 主机信息卡片 */}
                <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: 20, marginBottom: 20}}>
                    <div style={{display: 'flex', alignItems: 'center', gap: 16, marginBottom: 16}}>
                        <div style={{
                            width: 48, height: 48, borderRadius: 12,
                            background: getStatusColor(host.status) + '20',
                            display: 'flex', alignItems: 'center', justifyContent: 'center',
                        }}>
                            <i className="bi bi-pc-display" style={{fontSize: 24, color: getStatusColor(host.status)}}/>
                        </div>
                        <div>
                            <h2 style={{margin: 0, fontSize: 18, fontWeight: 600}}>{host.name}</h2>
                            <span style={{fontSize: 12, color: 'var(--text-3)'}}>{host.ip_address}:{host.port}</span>
                        </div>
                        <span style={{
                            marginLeft: 'auto', padding: '4px 12px', borderRadius: 20,
                            background: getStatusColor(host.status) + '20',
                            color: getStatusColor(host.status), fontSize: 12, fontWeight: 500,
                        }}>
                            {getStatusText(host.status)}
                        </span>
                    </div>
                    <div style={{display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 12}}>
                        <div style={{padding: '12px 16px', background: 'var(--surface-2)', borderRadius: 8}}>
                            <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>IP 地址</div>
                            <div style={{fontSize: 13, fontFamily: 'monospace'}}>{host.ip_address}</div>
                        </div>
                        <div style={{padding: '12px 16px', background: 'var(--surface-2)', borderRadius: 8}}>
                            <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>端口</div>
                            <div style={{fontSize: 13, fontFamily: 'monospace'}}>{host.port}</div>
                        </div>
                        <div style={{padding: '12px 16px', background: 'var(--surface-2)', borderRadius: 8}}>
                            <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>用户名</div>
                            <div style={{fontSize: 13}}>{host.username}</div>
                        </div>
                        <div style={{padding: '12px 16px', background: 'var(--surface-2)', borderRadius: 8}}>
                            <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>认证方式</div>
                            <div style={{fontSize: 13}}>{host.auth_type}</div>
                        </div>
                    </div>
                    {host.tags && (
                        <div style={{marginTop: 12}}>
                            <span style={{fontSize: 11, color: 'var(--text-3)', marginRight: 8}}>标签:</span>
                            {host.tags.split(',').map((tag, i) => (
                                <span key={i} className="host-item-badge badge-amber">{tag.trim()}</span>
                            ))}
                        </div>
                    )}
                </div>

                {/* 关联字段信息 */}
                {host.mapping_fields && host.mapping_fields.length > 0 && (
                    <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: 20, marginBottom: 20}}>
                        <h3 style={{margin: '0 0 16px', fontSize: 14, fontWeight: 600}}>
                            <i className="bi bi-diagram-3" style={{marginRight: 8}}/>关联字段信息
                        </h3>
                        <div style={{display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(280px, 1fr))', gap: 12}}>
                            {host.mapping_fields.map((field, idx) => (
                                <div key={idx} style={{padding: '12px 16px', background: 'var(--surface-2)', borderRadius: 8, border: '1px solid var(--border)'}}>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8}}>
                                        <span style={{fontSize: 12, fontWeight: 600, color: 'var(--text)'}}>{field.field_label || field.field}</span>
                                        <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 3, background: field.probe_type === 'snmp' ? 'rgba(37, 99, 235, 0.1)' : field.probe_type === 'ssh_python' ? 'rgba(245, 158, 11, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: field.probe_type === 'snmp' ? '#2563eb' : field.probe_type === 'ssh_python' ? 'rgb(245, 158, 11)' : 'rgb(34, 197, 94)'}}>{field.probe_type?.toUpperCase()}</span>
                                        {field.updated_at && (
                                            <>
                                                <span style={{fontSize: 10, color: 'var(--text-3)'}}>·</span>
                                                <span style={{fontSize: 10, color: 'var(--text-3)'}}>{new Date(field.updated_at).toLocaleString('zh-CN')}</span>
                                            </>
                                        )}
                                    </div>
                                    <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>
                                        <span style={{marginRight: 8}}>字段:</span>
                                        <code style={{fontFamily: 'monospace', color: 'var(--accent)'}}>{field.field}</code>
                                    </div>
                                    <div style={{fontSize: 13, fontFamily: 'monospace', color: field.value ? 'var(--text)' : 'var(--text-3)', whiteSpace: 'pre-wrap', wordBreak: 'break-word'}}>
                                        {field.value || '暂无数据'}
                                    </div>
                                </div>
                            ))}
                        </div>
                    </div>
                )}

                {/* 存活探测折线图 */}
                <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: 20, marginBottom: 20}}>
                    <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16}}>
                        <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}>
                            <i className="bi bi-graph-up" style={{marginRight: 8}}/>存活探测趋势
                        </h3>
                        <div style={{display: 'flex', gap: 4}}>
                            {[30, 60, 360, 1440, 10080].map(min => (
                                <button key={min} onClick={() => setTimeRange(min)} style={{
                                    padding: '4px 10px', fontSize: 11, border: '1px solid var(--border)',
                                    borderRadius: 4, cursor: 'pointer',
                                    background: timeRange === min ? 'var(--accent)' : 'var(--surface-2)',
                                    color: timeRange === min ? '#fff' : 'var(--text)',
                                }}>
                                    {min < 60 ? `${min}分钟` : min < 1440 ? `${min / 60}小时` : `${min / 1440}天`}
                                </button>
                            ))}
                        </div>
                    </div>
                    <div style={{background: 'var(--surface-2)', borderRadius: 8, padding: '16px 16px 24px 16px'}}>
                        {probeHistory.length === 0 ? (
                            <div style={{color: 'var(--text-3)', fontSize: 13, padding: 40, textAlign: 'center'}}>
                                暂无探测记录
                            </div>
                        ) : (
                            <ProbeLineChart data={probeHistory} timeRange={timeRange}/>
                        )}
                    </div>
                </div>

                {/* 探测记录列表 */}
                <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: 20, display: 'flex', flexDirection: 'column'}}>
                    <h3 style={{margin: '0 0 16px', fontSize: 14, fontWeight: 600, flexShrink: 0}}>
                        <i className="bi bi-clock-history" style={{marginRight: 8}}/>探测记录
                    </h3>
                    {probeHistory.length === 0 ? (
                        <div style={{color: 'var(--text-3)', fontSize: 13, padding: 40, textAlign: 'center'}}>
                            暂无探测记录
                        </div>
                    ) : (
                        <>
                            <div style={{maxHeight: 400, overflowY: 'auto', minHeight: 0}}>
                                <div style={{display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(280px, 1fr))', gap: 12}}>
                                    {probeHistory.slice((historyPage - 1) * historyPageSize, historyPage * historyPageSize).map((record) => (
                                        <div key={record.id} style={{
                                            padding: '14px 16px', background: 'var(--surface-2)',
                                            borderRadius: 8, border: '1px solid var(--border)',
                                        }}>
                                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <span style={{
                                                        width: 10, height: 10, borderRadius: '50%',
                                                        background: record.status === 'online' ? 'var(--green)' : 'var(--red)',
                                                    }}/>
                                                    <span style={{fontSize: 13, fontWeight: 500}}>{record.template_name}</span>
                                                </div>
                                            </div>
                                            <div style={{fontSize: 12, color: record.status === 'online' ? 'var(--green)' : 'var(--red)', marginBottom: 4}}>
                                                {record.status === 'online' ? '在线' : '离线'}
                                            </div>
                                            <div style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                {new Date(record.checked_at).toLocaleString('zh-CN')}
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            </div>
                            <div style={{padding: '10px 0', borderTop: '1px solid var(--border)', marginTop: 16, display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexShrink: 0}}>
                                <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                    <span style={{fontSize: 11, color: 'var(--text-3)'}}>每页</span>
                                    <select value={historyPageSize} onChange={(e) => {setHistoryPageSize(Number(e.target.value)); setHistoryPage(1);}} style={{padding: '2px 4px', border: '1px solid var(--border)', borderRadius: 3, fontSize: 11, background: 'var(--surface)', color: 'var(--text)'}}>
                                        <option value={5}>5</option><option value={10}>10</option><option value={20}>20</option><option value={50}>50</option><option value={100}>100</option>
                                    </select>
                                    <span style={{fontSize: 11, color: 'var(--text-3)'}}>条</span>
                                </div>
                                <div style={{display: 'flex', alignItems: 'center', gap: 4}}>
                                    <span style={{fontSize: 11, color: 'var(--text-3)', marginRight: 6}}>共{probeHistory.length}条 {historyPage}/{Math.max(1, Math.ceil(probeHistory.length / historyPageSize))}页</span>
                                    <PaginationBtn onClick={() => setHistoryPage(1)} disabled={historyPage === 1}>首页</PaginationBtn>
                                    <PaginationBtn onClick={() => setHistoryPage(p => Math.max(1, p - 1))} disabled={historyPage === 1}>上一页</PaginationBtn>
                                    <PaginationBtn onClick={() => setHistoryPage(p => Math.min(Math.ceil(probeHistory.length / historyPageSize), p + 1))} disabled={historyPage >= Math.ceil(probeHistory.length / historyPageSize)}>下一页</PaginationBtn>
                                    <PaginationBtn onClick={() => setHistoryPage(Math.ceil(probeHistory.length / historyPageSize))} disabled={historyPage >= Math.ceil(probeHistory.length / historyPageSize)}>末页</PaginationBtn>
                                </div>
                            </div>
                        </>
                    )}
                </div>
            </div>
        </div>
    );
}

function ProbeLineChart({data, timeRange = 60}) {
    const canvasRef = React.useRef(null);
    const [tooltip, setTooltip] = React.useState(null);
    const chartPointsRef = React.useRef([]);
    
    // 根据时间范围过滤数据
    const filteredData = React.useMemo(() => {
        if (!data || data.length === 0) return [];
        const now = new Date();
        const cutoff = new Date(now.getTime() - timeRange * 60 * 1000);
        return data.filter(d => new Date(d.checked_at) >= cutoff);
    }, [data, timeRange]);
    
    React.useEffect(() => {
        if (!canvasRef.current || filteredData.length === 0) return;
        
        const canvas = canvasRef.current;
        const ctx = canvas.getContext('2d');
        const dpr = window.devicePixelRatio || 1;
        
        const rect = canvas.parentElement.getBoundingClientRect();
        canvas.width = rect.width * dpr;
        canvas.height = 200 * dpr;
        canvas.style.width = rect.width + 'px';
        canvas.style.height = '200px';
        ctx.scale(dpr, dpr);
        
        const w = rect.width;
        const h = 200;
        const padding = {top: 20, right: 60, bottom: 40, left: 50};
        const chartW = w - padding.left - padding.right;
        const chartH = h - padding.top - padding.bottom;
        
        ctx.clearRect(0, 0, w, h);
        
        // 绘制网格背景
        ctx.strokeStyle = 'rgba(0,0,0,0.15)';
        ctx.lineWidth = 0.5;
        const gridSize = 20;
        for (let x = padding.left; x <= padding.left + chartW; x += gridSize) {
            ctx.beginPath();
            ctx.moveTo(x, padding.top);
            ctx.lineTo(x, padding.top + chartH);
            ctx.stroke();
        }
        for (let y = padding.top; y <= padding.top + chartH; y += gridSize) {
            ctx.beginPath();
            ctx.moveTo(padding.left, y);
            ctx.lineTo(padding.left + chartW, y);
            ctx.stroke();
        }
        
        const sortedData = [...filteredData].sort((a, b) => new Date(a.checked_at) - new Date(b.checked_at));
        
        if (sortedData.length === 0) return;
        
        // 基于实际时间计算X轴范围
        const now = new Date();
        const timeStart = new Date(now.getTime() - timeRange * 60 * 1000);
        const timeEnd = now;
        const timeSpan = timeEnd.getTime() - timeStart.getTime();
        
        // 将时间转换为X坐标
        const timeToX = (time) => {
            const t = new Date(time).getTime();
            const ratio = Math.max(0, Math.min(1, (t - timeStart.getTime()) / timeSpan));
            return padding.left + ratio * chartW;
        };
        
        // 绘制Y轴网格线和标签
        ctx.strokeStyle = '#2a2a3a';
        ctx.lineWidth = 0.5;
        ctx.fillStyle = '#888';
        ctx.font = '11px monospace';
        ctx.textAlign = 'right';
        
        for (let i = 0; i <= 1; i++) {
            const y = padding.top + chartH - (i * chartH);
            ctx.beginPath();
            ctx.setLineDash([4, 4]);
            ctx.moveTo(padding.left, y);
            ctx.lineTo(w - padding.right, y);
            ctx.stroke();
            ctx.setLineDash([]);
            ctx.fillText(i === 1 ? '在线' : '离线', padding.left - 8, y + 4);
        }
        
        // 绘制X轴和Y轴实线
        ctx.strokeStyle = '#555';
        ctx.lineWidth = 1.5;
        // Y轴
        ctx.beginPath();
        ctx.moveTo(padding.left, padding.top);
        ctx.lineTo(padding.left, padding.top + chartH);
        ctx.stroke();
        // X轴
        ctx.beginPath();
        ctx.moveTo(padding.left, padding.top + chartH);
        ctx.lineTo(padding.left + chartW, padding.top + chartH);
        ctx.stroke();
        
        // Y轴标题
        ctx.save();
        ctx.fillStyle = '#888';
        ctx.font = '11px sans-serif';
        ctx.textAlign = 'center';
        ctx.translate(12, padding.top + chartH / 2);
        ctx.rotate(-Math.PI / 2);
        ctx.fillText('状态', 0, 0);
        ctx.restore();
        
        // X轴标题
        ctx.fillStyle = '#888';
        ctx.font = '11px sans-serif';
        ctx.textAlign = 'center';
        ctx.fillText('时间', padding.left + chartW / 2, h - 2);
        
        // 绘制折线（根据状态分段变色）
        const points = [];
        if (sortedData.length > 1) {
            for (let i = 1; i < sortedData.length; i++) {
                const x1 = timeToX(sortedData[i - 1].checked_at);
                const y1 = padding.top + chartH - (sortedData[i - 1].status === 'online' ? 1 : 0) * chartH;
                const x2 = timeToX(sortedData[i].checked_at);
                const y2 = padding.top + chartH - (sortedData[i].status === 'online' ? 1 : 0) * chartH;
                
                ctx.beginPath();
                ctx.strokeStyle = sortedData[i].status === 'online' ? '#00e676' : '#ff1744';
                ctx.lineWidth = 2;
                ctx.moveTo(x1, y1);
                ctx.lineTo(x2, y2);
                ctx.stroke();
            }
        }
        
        // 绘制数据点
        sortedData.forEach((point) => {
            const x = timeToX(point.checked_at);
            const y = padding.top + chartH - (point.status === 'online' ? 1 : 0) * chartH;
            points.push({x, y, record: point});
            
            ctx.beginPath();
            ctx.arc(x, y, 5, 0, Math.PI * 2);
            ctx.fillStyle = point.status === 'online' ? '#00e676' : '#ff1744';
            ctx.fill();
            ctx.strokeStyle = '#fff';
            ctx.lineWidth = 2;
            ctx.stroke();
        });
        chartPointsRef.current = points;
        
        // 绘制X轴时间标签（均匀分布）
        ctx.fillStyle = '#888';
        ctx.font = '10px monospace';
        ctx.textAlign = 'center';
        
        const labelCount = 8;
        for (let i = 0; i < labelCount; i++) {
            const ratio = i / (labelCount - 1);
            const x = padding.left + ratio * chartW;
            const time = new Date(timeStart.getTime() + ratio * timeSpan);
            const label = `${time.getMonth()+1}/${time.getDate()} ${time.getHours()}:${String(time.getMinutes()).padStart(2, '0')}`;
            
            // 绘制刻度线
            ctx.strokeStyle = '#555';
            ctx.lineWidth = 1;
            ctx.beginPath();
            ctx.moveTo(x, padding.top + chartH);
            ctx.lineTo(x, padding.top + chartH + 5);
            ctx.stroke();
            
            ctx.fillText(label, x, h - 12);
        }
        
    }, [filteredData, timeRange]);
    
    if (!filteredData || filteredData.length === 0) {
        return <div style={{color: 'var(--text-3)', fontSize: 12, padding: 20, textAlign: 'center'}}>暂无探测数据</div>;
    }
    
    return (
        <div style={{position: 'relative'}}>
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
                        setTooltip({x: e.clientX - rect.left, y: e.clientY - rect.top - 40, time: new Date(closest.record.checked_at).toLocaleString('zh-CN'), status: closest.record.status === 'online' ? '在线' : '离线'});
                    } else {
                        setTooltip(null);
                    }
                }}
                onMouseLeave={() => setTooltip(null)}/>
            {tooltip && (
                <div style={{position: 'absolute', left: tooltip.x, top: tooltip.y, transform: 'translateX(-50%)', background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 6, padding: '6px 10px', fontSize: 11, whiteSpace: 'nowrap', pointerEvents: 'none', zIndex: 20, boxShadow: '0 2px 8px rgba(0,0,0,0.15)'}}>
                    <div style={{color: 'var(--text-3)', marginBottom: 2}}>{tooltip.time}</div>
                    <div style={{fontWeight: 600, color: tooltip.status === '在线' ? 'var(--green)' : 'var(--red)'}}>{tooltip.status}</div>
                </div>
            )}
        </div>
    );
}

function PaginationBtn({children, onClick, disabled, active}) {
    return (<button onClick={onClick} disabled={disabled} style={{padding: '3px 8px', border: '1px solid var(--border)', borderRadius: 3, background: active ? 'var(--accent)' : 'var(--surface)', color: active ? '#fff' : disabled ? 'var(--text-3)' : 'var(--text)', cursor: disabled ? 'not-allowed' : 'pointer', fontSize: 11, minWidth: 28}}>{children}</button>);
}

export default HostDetail;
