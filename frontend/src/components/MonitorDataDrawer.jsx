import React, {useEffect, useMemo, useState} from 'react';
import {LineChart, Line, XAxis, YAxis, CartesianGrid, Tooltip, Legend, ResponsiveContainer, ReferenceLine} from 'recharts';

const TIME_RANGES = [
    {key: '30m', label: '30分钟', minutes: 30},
    {key: '1h', label: '1小时', minutes: 60},
    {key: '6h', label: '6小时', minutes: 360},
    {key: '12h', label: '12小时', minutes: 720},
    {key: '1d', label: '1天', minutes: 1440},
    {key: '3d', label: '3天', minutes: 4320},
    {key: '7d', label: '7天', minutes: 10080},
    {key: '14d', label: '14天', minutes: 20160},
    {key: '30d', label: '30天', minutes: 43200},
];

const OVERVIEW_MINUTES = 30;

const CHART_COLORS = ['#3b82f6', '#8b5cf6', '#10b981', '#f59e0b', '#ef4444', '#ec4899', '#06b6d4', '#84cc16', '#f97316', '#a855f7'];

const GROUP_META = {
    cpu_memory: {icon: 'bi-cpu', name: 'CPU / 内存'},
    disk: {icon: 'bi-device-hdd', name: '磁盘'},
    load: {icon: 'bi-graph-up', name: 'CPU 负载'},
};

function ThresholdLineShape({points, threshold, normalColor, dangerColor, fieldKey}) {
    if (!points || points.length < 2) return null;
    return (
        <g>
            {points.map((p, i) => {
                if (i === 0) return null;
                const raw = p.payload?._data || {};
                const val = raw[fieldKey] !== undefined ? Number(raw[fieldKey]) : 0;
                const stroke = val > threshold ? dangerColor : normalColor;
                return (
                    <line key={i} x1={points[i - 1].x} y1={points[i - 1].y} x2={p.x} y2={p.y}
                          stroke={stroke} strokeWidth={2} strokeLinecap="round"/>
                );
            })}
        </g>
    );
}

function AliveLineShape_(props) {
    const {points} = props;
    if (!points || points.length < 2) return null;
    return (
        <g>
            {points.map((p, i) => {
                if (i === 0) return null;
                const prev = points[i - 1];
                const alive = p.payload?.alive ?? 1;
                return (
                    <line key={i} x1={prev.x} y1={prev.y} x2={p.x} y2={p.y}
                          stroke={alive === 1 ? '#10b981' : '#ef4444'} strokeWidth={2} strokeLinecap="round"/>
                );
            })}
        </g>
    );
}

const FIELD_THRESHOLDS = {
    disk_usage_percent: 70,
    cpu_usage_percent: 50,
    memory_usage_percent: 50,
};

function getDataValue(data, key) {
    if (!data || !key) return 0;
    if (data[key] !== undefined && data[key] !== null) return data[key];
    const suffix = '_' + key;
    for (const k of Object.keys(data)) {
        if (k.endsWith(suffix)) {
            const v = data[k];
            if (v !== undefined && v !== null) return v;
        }
    }
    return 0;
}

const pad2 = (n) => String(n).padStart(2, '0');

// 依据“所选时间范围”生成真正的时间刻度轴（数值时间轴），
// 这样切换 30分钟 / 7天 等区间时 X 轴会按时间跨度重新缩放，视觉上产生明确变化。
function buildTimeAxis(data, rangeMinutes, textColor) {
    const times = (data || []).map(d => new Date(d.timestamp).getTime()).filter(t => !Number.isNaN(t));
    const end = times.length ? Math.max(...times) : Date.now();
    const start = end - Math.max(1, rangeMinutes) * 60000;
    const span = end - start;
    const fmt = (t) => {
        const d = new Date(t);
        if (span >= 2 * 86400000) return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
        if (span >= 86400000) return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
        return `${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
    };
    const n = 4;
    const ticks = [];
    for (let i = 0; i <= n; i++) ticks.push(Math.round(start + (span * i) / n));
    return {
        type: 'number',
        dataKey: 'ts',
        domain: [start, end],
        ticks,
        tickFormatter: fmt,
        allowDataOverflow: true,
        tick: {fontSize: 11, fill: textColor},
    };
}

function withTs(data) {
    return (data || []).map(d => ({...d, ts: new Date(d.timestamp).getTime()}));
}

function groupChartFields(fields) {
    const groups = {};
    (fields || []).forEach(f => {
        if (f.type === 'chart' && f.group) {
            if (!groups[f.group]) {
                groups[f.group] = {group: f.group, fields: []};
            }
            groups[f.group].fields.push(f);
        }
    });
    return Object.values(groups);
}

export default function MonitorDataDrawer({
    open,
    onClose,
    chartData,
    dataLoading,
    timeRange,
    setTimeRange,
    setIsIncremental,
    isIncremental,
    theme,
    fields,
}) {
    const [modalChart, setModalChart] = useState(null);

    const gridColor = useMemo(() => theme === 'dark' ? '#374151' : '#e5e7eb', [theme]);
    const textColor = useMemo(() => theme === 'dark' ? '#9ca3af' : '#6b7280', [theme]);

    const chartGroups = useMemo(() => groupChartFields(fields), [fields]);

    // 抽屉正文固定展示最近 30 分钟概览，与弹窗里选择的时间范围解耦
    const overviewData = useMemo(() => {
        if (!chartData || chartData.length === 0) return [];
        const lastTs = new Date(chartData[chartData.length - 1].timestamp).getTime();
        const start = lastTs - OVERVIEW_MINUTES * 60 * 1000;
        return chartData.filter(d => d.timestamp && new Date(d.timestamp).getTime() >= start);
    }, [chartData]);

    useEffect(() => {
        if (!open) setModalChart(null);
    }, [open]);

    if (!open) return null;

    const handleTimeRangeChange = (key) => {
        setTimeRange(key);
        setIsIncremental(false);
    };

    const currentRange = TIME_RANGES.find(r => r.key === timeRange);
    const modalRangeMinutes = currentRange?.minutes || OVERVIEW_MINUTES;
    const overviewRangeLabel = TIME_RANGES.find(r => r.minutes === OVERVIEW_MINUTES)?.label || `${OVERVIEW_MINUTES}分钟`;

    const tooltipLabelFormatter = (label, payload) =>
        payload?.[0]?.payload?.timestamp ? new Date(payload[0].payload.timestamp).toLocaleString('zh-CN') : label;
    const tooltipContentStyle = {
        background: theme === 'dark' ? '#1f2937' : '#ffffff',
        border: '1px solid ' + gridColor,
        borderRadius: 6,
        fontSize: 12,
    };

    const renderAliveChart = (data, height, rangeMinutes) => (
        <ResponsiveContainer width="100%" height={height}>
            <LineChart data={withTs(data)}>
                <CartesianGrid strokeDasharray="3 3" stroke={gridColor}/>
                <XAxis {...buildTimeAxis(data, rangeMinutes, textColor)}/>
                <YAxis domain={[0, 1]} ticks={[0, 1]} tickFormatter={(v) => v === 1 ? '在线' : '离线'} tick={{fontSize: 11, fill: textColor}}/>
                <Tooltip formatter={(value) => [value === 1 ? '在线 (1)' : '离线 (0)', '状态']} labelFormatter={tooltipLabelFormatter} contentStyle={tooltipContentStyle}/>
                <Line isAnimationActive={!isIncremental} type="linear" dataKey="alive" name="存活状态" stroke="transparent" strokeWidth={2} dot={false} shape={<AliveLineShape_/>}/>
            </LineChart>
        </ResponsiveContainer>
    );

    const renderGroupChart = (g, data, height, rangeMinutes) => {
        const isLoad = g.group === 'load';
        const latestData = data[data.length - 1]?._data || {};
        const cpuCores = Number(latestData['cpu_count']) || 0;
        const loadThreshold = cpuCores > 0 ? parseFloat((cpuCores * 0.7).toFixed(1)) : null;
        const allThresholds = g.fields.map(f => isLoad ? loadThreshold : (FIELD_THRESHOLDS[f.key] || null)).filter(t => t != null && t > 0);
        const maxThreshold = allThresholds.length ? Math.max(...allThresholds) : 0;
        // 让 Y 轴域始终覆盖阈值线，否则数据远低于阈值时（如磁盘使用率仅 20% 而阈值 70%），
        // 阈值虚线会因超出自动域而被裁剪掉，看不到。
        const yAxisDomain = maxThreshold > 0
            ? [0, (dataMax) => Math.max(Number(dataMax) || 0, Math.ceil(maxThreshold * 1.1))]
            : [0, 'auto'];
        return (
        <ResponsiveContainer width="100%" height={height}>
            <LineChart data={withTs(data)}>
                <CartesianGrid strokeDasharray="3 3" stroke={gridColor}/>
                <XAxis {...buildTimeAxis(data, rangeMinutes, textColor)}/>
                <YAxis domain={yAxisDomain} allowDataOverflow={false} tick={{fontSize: 11, fill: textColor}}/>
                <Tooltip labelFormatter={tooltipLabelFormatter} contentStyle={tooltipContentStyle}/>
                <Legend wrapperStyle={{fontSize: 12, color: textColor}}/>
                {(() => {
                    return (
                        <>
                            {maxThreshold > 0 && <ReferenceLine y={maxThreshold} stroke="#ef4444" strokeDasharray="4 4" strokeWidth={1} label={{value: '阈值', position: 'insideTopRight', fill: '#ef4444', fontSize: 11}}/>}
                            {g.fields.map((f, fi) => {
                                const color = CHART_COLORS[fi % CHART_COLORS.length];
                                const threshold = isLoad ? loadThreshold : (FIELD_THRESHOLDS[f.key] || null);
                                return (
                                    <Line key={f.key} isAnimationActive={!isIncremental} type="monotone"
                                          dataKey={(point) => getDataValue(point._data, f.key)}
                                          name={f.name}
                                          stroke={color}
                                          strokeWidth={2} dot={false}
                                          shape={threshold ? <ThresholdLineShape threshold={threshold} normalColor={color} dangerColor="#ef4444" fieldKey={f.key}/> : undefined}/>
                                );
                            })}
                        </>
                    );
                })()}
            </LineChart>
        </ResponsiveContainer>
    );
    };

    const thresholdNote = (groupKey, data) => {
        if (groupKey === 'cpu_memory') return <span style={{fontSize: 10, color: '#ef4444', marginLeft: 4}}>阈值:(&gt;50%)</span>;
        if (groupKey === 'disk') return <span style={{fontSize: 10, color: '#ef4444', marginLeft: 4}}>阈值:(&gt;70%)</span>;
        if (groupKey === 'load') {
            const latestData = data[data.length - 1]?._data || {};
            const cpuCores = Number(latestData['cpu_count']) || 0;
            const loadThreshold = cpuCores > 0 ? parseFloat((cpuCores * 0.7).toFixed(1)) : null;
            if (loadThreshold) return <span style={{fontSize: 10, color: '#ef4444', marginLeft: 4}}>阈值:(&gt;{loadThreshold} {cpuCores}核×0.7)</span>;
        }
        return null;
    };

    const ExpandButton = ({onClick, label}) => (
        <button className="md-chart-expand-btn" onClick={onClick} title={label || '查看大图'} aria-label={label || '查看大图'}>
            <i className="bi bi-arrows-fullscreen"/>
        </button>
    );

    const modalTitle = (() => {
        if (!modalChart) return '';
        if (modalChart.type === 'alive') return 'Agent 存活率';
        const g = chartGroups.find(x => x.group === modalChart.groupKey);
        const meta = (g && GROUP_META[g.group]) || {name: modalChart.groupKey};
        return meta.name;
    })();
    const modalIcon = (() => {
        if (!modalChart) return '';
        if (modalChart.type === 'alive') return 'bi-heart-pulse';
        const g = chartGroups.find(x => x.group === modalChart.groupKey);
        return (g && GROUP_META[g.group]?.icon) || 'bi-graph-up';
    })();

    return (
        <div className="inspect-drawer-overlay">
            <div className="inspect-drawer" style={{width: 680}}>
                <div className="inspect-drawer-header">
                    <h3><i className="bi bi-graph-up" style={{marginRight: 8}}/>监控数据</h3>
                    <button className="inspect-drawer-close" onClick={onClose}>✕</button>
                </div>

                <div className="inspect-drawer-body" style={{padding: '16px 20px'}}>
                    <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 12, display: 'flex', alignItems: 'center', gap: 6}}>
                        <i className="bi bi-clock"/>
                        默认显示最近{overviewRangeLabel}数据，共 {overviewData.length} 条 · 点击右上角
                        <i className="bi bi-arrows-fullscreen" style={{fontSize: 11}}/>
                        可查看大图并切换时间范围
                    </div>

                    {dataLoading ? (
                        <div style={{textAlign: 'center', padding: 30, color: 'var(--text-3)'}}>
                            <i className="bi bi-arrow-clockwise" style={{fontSize: 20, animation: 'spin 1s linear infinite'}}/>
                            <div style={{marginTop: 8, fontSize: 12}}>加载中...</div>
                        </div>
                    ) : chartData.length === 0 ? (
                        <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)', background: 'var(--surface-2)', borderRadius: 10}}>
                            <i className="bi bi-inbox" style={{fontSize: 32, opacity: 0.3}}/>
                            <div style={{marginTop: 8}}>暂无监控数据</div>
                            <div style={{marginTop: 12, fontSize: 12, lineHeight: 1.7}}>
                                需要在 CMDB服务端 config.yaml 配置中开启数据上报，如何开启？
                                <div className="md-cfg-tip" style={{position: 'relative', display: 'inline-block', marginTop: 4}}>
                                    <style>{`.md-cfg-tip{cursor:help;} .md-cfg-tip .md-cfg-tip-pop{display:none;} .md-cfg-tip:hover .md-cfg-tip-pop{display:block;}`}</style>
                                    <span style={{color: 'var(--accent)', fontSize: 12, display: 'inline-flex', alignItems: 'center', gap: 4}}>
                                        <svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24" style={{display: 'block'}}>
                                            <path d="M0 0h24v24H0z" fill="none" />
                                            <path fill="currentColor" d="M9 20h6v2H9zm-.83-4.95c.41.62.62 1.36.72 1.95H8v2h8v-2h-.89c.11-.59.31-1.33.72-1.95c.36-.54.76-1.01 1.14-1.46c1-1.18 2.03-2.39 2.03-4.6c0-3.86-3.14-7-7-7s-7 3.14-7 7c0 2.21 1.03 3.42 2.02 4.58c.39.45.78.92 1.15 1.47ZM12 4c2.76 0 5 2.24 5 5c0 1.47-.62 2.2-1.55 3.3c-.4.47-.85 1-1.28 1.64c-.68 1.03-.97 2.23-1.09 3.06h-2.17c-.12-.83-.4-2.03-1.08-3.05c-.43-.65-.89-1.19-1.29-1.66C7.61 11.2 7 10.48 7 9c0-2.76 2.24-5 5-5" />
                                        </svg>
                                        <span>查看配置</span>
                                    </span>
                                    <span className="md-cfg-tip-pop" style={{position: 'absolute', left: '50%', bottom: 'calc(100% + 8px)', transform: 'translateX(-50%)', zIndex: 10, background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 6, padding: '10px 12px', boxShadow: '0 6px 20px rgba(0,0,0,0.15)', textAlign: 'left', whiteSpace: 'nowrap'}}>
                                        <pre style={{margin: 0, fontSize: 12, color: 'var(--text-2)', lineHeight: 1.6, fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace'}}>
{`Agent:
  data_report: true`}
                                        </pre>
                                    </span>
                                </div>
                            </div>
                        </div>
                    ) : (
                        <div style={{display: 'flex', flexDirection: 'column', gap: 20}}>
                            {/* Agent 存活率 */}
                            <div className="md-chart-card" style={{background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 10, padding: 16}}>
                                <h4 style={{margin: '0 0 12px 0', fontSize: 13, fontWeight: 600, color: 'var(--text-2)', paddingRight: 30}}>
                                    <i className="bi bi-heart-pulse" style={{marginRight: 6}}/>Agent 存活率
                                </h4>
                                <ExpandButton onClick={() => setModalChart({type: 'alive'})}/>
                                {renderAliveChart(overviewData, 150, OVERVIEW_MINUTES)}
                                <div style={{display: 'flex', gap: 16, justifyContent: 'center', marginTop: 4, fontSize: 11, color: textColor}}>
                                    <span><span style={{display: 'inline-block', width: 12, height: 3, background: '#10b981', borderRadius: 2, marginRight: 4, verticalAlign: 'middle'}}/>在线 (1)</span>
                                    <span><span style={{display: 'inline-block', width: 12, height: 3, background: '#ef4444', borderRadius: 2, marginRight: 4, verticalAlign: 'middle'}}/>离线 (0)</span>
                                </div>
                            </div>

                            {/* 动态图表 - 按 group 分组渲染 */}
                            {chartGroups.map((g) => {
                                const meta = GROUP_META[g.group] || {icon: 'bi-graph-up', name: g.group};
                                const height = g.fields.length <= 2 ? 200 : 250;
                                return (
                                    <div key={g.group} className="md-chart-card" style={{background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 10, padding: 16}}>
                                        <h4 style={{margin: '0 0 12px 0', fontSize: 13, fontWeight: 600, color: 'var(--text-2)', paddingRight: 30}}>
                                            <i className={`bi ${meta.icon}`} style={{marginRight: 6}}/>{meta.name}
                                            {thresholdNote(g.group, overviewData)}
                                        </h4>
                                        <ExpandButton onClick={() => setModalChart({type: 'group', groupKey: g.group})}/>
                                        {renderGroupChart(g, overviewData, height, OVERVIEW_MINUTES)}
                                    </div>
                                );
                            })}
                        </div>
                    )}
                </div>
            </div>

            {/* 大图弹窗 */}
            {modalChart && (() => {
                const modalGroup = modalChart.type === 'group' ? chartGroups.find(x => x.group === modalChart.groupKey) : null;
                if (modalChart.type === 'group' && !modalGroup) return null;
                return (
                    <div className="md-chart-modal-overlay" onClick={() => setModalChart(null)}>
                        <div className="md-chart-modal" onClick={e => e.stopPropagation()}>
                            <div className="md-chart-modal-header">
                                <h4 style={{margin: 0, fontSize: 15, fontWeight: 600, color: 'var(--text)'}}>
                                    <i className={`bi ${modalIcon}`} style={{marginRight: 6}}/>{modalTitle}
                                    {modalChart.type === 'group' && thresholdNote(modalGroup.group, chartData)}
                                </h4>
                                <button className="inspect-drawer-close" onClick={() => setModalChart(null)}>✕</button>
                            </div>
                            <div className="md-chart-modal-body">
                                <div style={{display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', marginBottom: 12}}>
                                    <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text-2)', marginRight: 8}}>
                                        <i className="bi bi-clock" style={{marginRight: 4}}/>时间范围
                                    </span>
                                    {TIME_RANGES.map(r => (
                                        <button key={r.key} onClick={() => handleTimeRangeChange(r.key)} style={{
                                            padding: '5px 10px',
                                            background: timeRange === r.key ? 'var(--accent)' : 'transparent',
                                            color: timeRange === r.key ? '#fff' : 'var(--text-2)',
                                            border: '1px solid ' + (timeRange === r.key ? 'var(--accent)' : 'var(--border)'),
                                            borderRadius: 4,
                                            cursor: 'pointer',
                                            fontSize: 11,
                                            fontWeight: 500,
                                        }}>
                                            {r.label}
                                        </button>
                                    ))}
                                </div>

                                <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 12}}>
                                    显示 {chartData.length} 条数据{currentRange && ` (最近${currentRange.label})`}
                                </div>

                                {dataLoading ? (
                                    <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                        <i className="bi bi-arrow-clockwise" style={{fontSize: 20, animation: 'spin 1s linear infinite'}}/>
                                        <div style={{marginTop: 8, fontSize: 12}}>加载中...</div>
                                    </div>
                                ) : chartData.length === 0 ? (
                                    <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                        <i className="bi bi-inbox" style={{fontSize: 32, opacity: 0.3}}/>
                                        <div style={{marginTop: 8}}>暂无监控数据</div>
                                    </div>
                                ) : modalChart.type === 'alive' ? (
                                    <>
                                        {renderAliveChart(chartData, 420, modalRangeMinutes)}
                                        <div style={{display: 'flex', gap: 16, justifyContent: 'center', marginTop: 8, fontSize: 12, color: textColor}}>
                                            <span><span style={{display: 'inline-block', width: 14, height: 3, background: '#10b981', borderRadius: 2, marginRight: 4, verticalAlign: 'middle'}}/>在线 (1)</span>
                                            <span><span style={{display: 'inline-block', width: 14, height: 3, background: '#ef4444', borderRadius: 2, marginRight: 4, verticalAlign: 'middle'}}/>离线 (0)</span>
                                        </div>
                                    </>
                                ) : (
                                    renderGroupChart(modalGroup, chartData, 440, modalRangeMinutes)
                                )}
                            </div>
                        </div>
                    </div>
                );
            })()}

            <style>{`
                .md-chart-card{position:relative;}
                .md-chart-expand-btn{
                    position:absolute;top:12px;right:12px;width:28px;height:28px;
                    display:inline-flex;align-items:center;justify-content:center;
                    background:var(--surface);border:1px solid var(--border);border-radius:6px;
                    color:var(--text-2);cursor:pointer;font-size:13px;
                    opacity:.55;transition:opacity .15s,background .15s,color .15s,border-color .15s;
                }
                .md-chart-card:hover .md-chart-expand-btn{opacity:1;}
                .md-chart-expand-btn:hover{background:var(--accent);color:#fff;border-color:var(--accent);}
                .md-chart-modal-overlay{
                    position:fixed;inset:0;z-index:2000;background:rgba(0,0,0,.45);
                    display:flex;align-items:center;justify-content:center;padding:24px;
                    animation:mdChartModalIn .18s ease-out;
                }
                @keyframes mdChartModalIn{from{opacity:0;transform:scale(.98);}to{opacity:1;transform:scale(1);}}
                .md-chart-modal{
                    width:92%;max-width:980px;max-height:88vh;display:flex;flex-direction:column;
                    background:var(--surface);border:1px solid var(--border);border-radius:12px;
                    box-shadow:0 20px 60px rgba(0,0,0,.3);overflow:hidden;
                }
                .md-chart-modal-header{
                    display:flex;align-items:center;justify-content:space-between;
                    padding:16px 20px;border-bottom:1px solid var(--border);flex-shrink:0;
                }
                .md-chart-modal-body{padding:18px 20px;overflow-y:auto;}
            `}</style>
        </div>
    );
}
