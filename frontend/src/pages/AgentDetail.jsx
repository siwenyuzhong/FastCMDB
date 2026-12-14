import React, {useState, useEffect, useCallback, useMemo, useRef} from 'react';
import {useNavigate, useParams} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getStoredAuthToken} from '../api';
import AppSidebar from '../components/AppSidebar';
import MonitorDataDrawer from '../components/MonitorDataDrawer';
import {useToast} from '../components/Toast';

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

const FIELD_ICON = {
    cpu_count: 'bi-cpu',
    cpu_vendor: 'bi-cpu',
    hostname: 'bi-pc-display',
    os: 'bi-laptop',
    os_version: 'bi-tag',
    kernel_version: 'bi-box-seam',
    arch: 'bi-cpu',
    mac_address: 'bi-ethernet',
    memory_total: 'bi-memory',
    memory_used: 'bi-memory',
    memory_free: 'bi-memory',
    disk_total: 'bi-device-hdd',
    disk_used: 'bi-device-hdd',
    disk_free: 'bi-hdd',
    network_rx_bytes: 'bi-arrow-down',
    network_tx_bytes: 'bi-arrow-up',
    network_interfaces: 'bi-arrow-down-up',
};

function formatBytes(bytes) {
    if (!bytes || bytes === 0) return '0 B';
    const k = 1024;
    const sizes = ['B', 'KB', 'MB', 'GB', 'TB'];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i];
}

function getDataValue(data, key) {
    if (!data || !key) return null;
    if (data[key] !== undefined && data[key] !== null) return data[key];
    const suffix = '_' + key;
    for (const k of Object.keys(data)) {
        if (k.endsWith(suffix)) {
            const v = data[k];
            if (v !== undefined && v !== null) return v;
        }
    }
    return null;
}

function formatFieldValue(value, unit) {
    if (value === null || value === undefined) return '-';
    if (unit === 'bytes') return formatBytes(Number(value));
    if (unit === '%') return Number(value).toFixed(1) + '%';
    if (unit === 'cores') return value + ' 核';
    return String(value);
}

// 信息卡片分类：把散落在 fields 中的 info 字段按指标域拆成独立卡片展示
const INFO_CATEGORIES = [
    {key: 'system', name: '系统信息', icon: 'bi-info-circle'},
    {key: 'memory', name: '内存', icon: 'bi-memory'},
    {key: 'disk', name: '磁盘', icon: 'bi-device-hdd'},
    {key: 'network', name: '网络', icon: 'bi-diagram-3'},
];

// 内置系统信息字段：直接内置于前端，保证即使目标机 fields.json 未更新也能展示。
// 渲染时以 latestData 中实际存在的值为准。
const BUILTIN_SYSTEM_FIELDS = [
    {key: 'hostname', name: '主机名'},
    {key: 'os', name: '操作系统'},
    {key: 'os_version', name: '操作系统版本'},
    {key: 'kernel_version', name: '内核版本'},
    {key: 'arch', name: '系统架构'},
    {key: 'cpu_count', name: 'CPU核心数', unit: 'cores'},
    {key: 'cpu_vendor', name: 'CPU厂商'},
    {key: 'mac_address', name: 'MAC地址'},
];
const BUILTIN_SYSTEM_KEYS = new Set(BUILTIN_SYSTEM_FIELDS.map(f => f.key));

// categorizeField 优先使用 fields.json 中声明的 category，
// 兼容未携带 category 的历史数据时按 key 前缀推断。
function categorizeField(field) {
    if (field && field.category) return field.category;
    const key = (field && field.key) || '';
    if (key.startsWith('cpu') || key.startsWith('load')) return 'cpu';
    if (key.startsWith('memory')) return 'memory';
    if (key.startsWith('disk')) return 'disk';
    if (key.startsWith('network')) return 'network';
    return 'system';
}

// isCustomField 判断字段是否为“用户自行注册”字段：凡是不属于内置采集器产出的 key，
// 一律视为用户自定义（与当前是否有值无关，避免值为空时误并入内置卡片）。
const BUILTIN_INFO_KEYS = new Set([
    'cpu_count', 'cpu_vendor',
    'memory_total', 'memory_used', 'memory_free',
    'disk_partitions', 'disk_total', 'disk_used', 'disk_free',
    'network_rx_bytes', 'network_tx_bytes', 'network_interfaces',
    'hostname', 'os', 'os_version', 'kernel_version', 'arch', 'mac_address',
]);

function isCustomField(field) {
    const key = field && field.key;
    if (!key) return false;
    return !BUILTIN_INFO_KEYS.has(key);
}

function usageBarColor(percent) {
    if (percent >= 70) return '#ef4444';
    if (percent >= 50) return '#f59e0b';
    return '#10b981';
}

// SystemInfoTiles 以网格卡片形式渲染某一分类下的 info 字段（一行两个）
function SystemInfoTiles({fields, latestData}) {
    return (
        <div className="system-info-grid">
            {fields.map(f => {
                const display = formatFieldValue(getDataValue(latestData, f.key), f.unit);
                return (
                    <div key={f.key} className="system-info-item">
                        <div className="system-info-icon">
                            <i className={`bi ${FIELD_ICON[f.key] || 'bi-info-circle'}`}/>
                        </div>
                        <div className="system-info-content">
                            <span className="system-info-label">{f.name}</span>
                            <span className="system-info-value" title={String(display)}>{display}</span>
                        </div>
                    </div>
                );
            })}
        </div>
    );
}

// DiskPartitionTable 将 disk_partitions 列表渲染为 df -h 风格的磁盘分区表，遍历服务器所有磁盘
function DiskPartitionTable({partitions}) {
    return (
        <div className="disk-table-wrap">
            <table className="disk-table">
                <thead>
                <tr>
                    <th>文件系统</th>
                    <th>挂载点</th>
                    <th>容量</th>
                    <th>已用</th>
                    <th>可用</th>
                    <th>使用率</th>
                </tr>
                </thead>
                <tbody>
                {(partitions || []).map((p, i) => {
                    const pct = Number(p.usage_percent) || 0;
                    return (
                        <tr key={i}>
                            <td className="disk-cell-mono" title={p.filesystem}>{p.filesystem}</td>
                            <td className="disk-cell-mono" title={p.mountpoint}>{p.mountpoint}</td>
                            <td>{formatBytes(Number(p.size))}</td>
                            <td>{formatBytes(Number(p.used))}</td>
                            <td>{formatBytes(Number(p.free))}</td>
                            <td>
                                <div className="disk-usage-cell">
                                    <span className="disk-usage-bar">
                                        <span className="disk-usage-fill" style={{width: Math.min(100, pct) + '%', background: usageBarColor(pct)}}/>
                                    </span>
                                    <span className="disk-usage-text">{pct.toFixed(0)}%</span>
                                </div>
                            </td>
                        </tr>
                    );
                })}
                </tbody>
            </table>
        </div>
    );
}

// 图表点数上限：超过则按时间桶降采样（按分钟起，逐级放大）
const CHART_MAX_POINTS = 600;

// downsample 将时间有序点按 bucketMs 分桶聚合：数值字段取均值、非数值取末值、alive 取最小(有离线即离线)。
function downsample(points, bucketMs, timeOpts) {
    const buckets = [];
    let cur = null;
    for (const p of points) {
        const t = new Date(p.timestamp).getTime();
        const key = Math.floor(t / bucketMs);
        if (!cur || cur.key !== key) {
            cur = { key, lastT: t, alive: p.alive, sums: {}, counts: {}, raw: {} };
            buckets.push(cur);
        }
        cur.lastT = t;
        cur.alive = Math.min(cur.alive, p.alive);
        const data = p._data || {};
        for (const k of Object.keys(data)) {
            const v = data[k];
            let num = null;
            if (typeof v === 'number' && isFinite(v)) num = v;
            else if (typeof v === 'string' && v.trim() !== '' && !isNaN(Number(v))) num = Number(v);
            if (num !== null) { cur.sums[k] = (cur.sums[k] || 0) + num; cur.counts[k] = (cur.counts[k] || 0) + 1; }
            else { cur.raw[k] = v; }
        }
    }
    return buckets.map(c => {
        const d = {};
        for (const k of Object.keys(c.counts)) d[k] = c.sums[k] / c.counts[k];
        for (const k of Object.keys(c.raw)) if (!(k in d)) d[k] = c.raw[k];
        return {
            time: new Date(c.lastT).toLocaleString('zh-CN', timeOpts),
            timestamp: new Date(c.lastT).toISOString(),
            alive: c.alive,
            _data: d,
        };
    });
}

export default function AgentDetail() {
    const navigate = useNavigate();
    const {id} = useParams();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();

    const [agent, setAgent] = useState(null);
    const [agentData, setAgentData] = useState([]);
    const [latestData, setLatestData] = useState(null); // 独立于监控历史的“最新快照”，用于详情页当前值展示
    const [fields, setFields] = useState([]);
    const agentDataRef = useRef([]);
    const [loading, setLoading] = useState(true);
    const [dataLoading, setDataLoading] = useState(true);
    const [fieldsLoading, setFieldsLoading] = useState(true);
    const [autoRefresh, setAutoRefresh] = useState(() => {
        return localStorage.getItem('agent_detail_auto_refresh') !== 'false';
    });
    const [timeRange, setTimeRange] = useState(() => {
        return localStorage.getItem('agent_detail_time_range') || '30m';
    });
    const [isIncremental, setIsIncremental] = useState(false);
    const [drawerOpen, setDrawerOpen] = useState(false);
    const [cleaning, setCleaning] = useState(false);
    const toast = useToast();

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {Authorization: `Bearer ${t}`} : {};
    };

    const fetchAgent = useCallback(async () => {
        try {
            const r = await fetch(`/api/agents/${id}`, {headers: authHeaders()});
            if (!r.ok) {
                navigate('/agent-management');
                return;
            }
            const d = await r.json();
            setAgent(d);
        } catch (e) {
            console.error('Failed to fetch agent:', e);
            navigate('/agent-management');
        } finally {
            setLoading(false);
        }
    }, [id, navigate]);

    const fetchFields = useCallback(async () => {
        try {
            const r = await fetch(`/api/agents/${id}/fields`, {headers: authHeaders()});
            if (r.ok) {
                const d = await r.json();
                setFields(d.fields || []);
            }
        } catch (e) {
            console.error('Failed to fetch fields:', e);
        } finally {
            setFieldsLoading(false);
        }
    }, [id]);

    // 拉取“最新快照”：始终来自 agent_data_latest，独立于监控历史上传开关，
    // 保证即使关闭了监控数据上传，详情页的系统信息/内存/磁盘/网络/注册字段仍能显示当前值。
    const fetchLatestData = useCallback(async () => {
        try {
            const r = await fetch(`/api/agents/${id}/data/latest`, {headers: authHeaders()});
            if (r.ok) {
                const d = await r.json();
                setLatestData(d.data || null);
            } else {
                setLatestData(null);
            }
        } catch (e) {
            console.error('Failed to fetch latest data:', e);
        }
    }, [id]);

    const fetchAgentData = useCallback(async (incremental = false, minutes) => {
        const MAX_POINTS = 2000; // 累积点数上限，防止页面长时间挂着无界增长
        try {
            let url;
            if (minutes) {
                url = `/api/agents/${id}/data?limit=${MAX_POINTS}&minutes=${minutes}`;
            } else if (incremental && agentDataRef.current.length > 0) {
                const lastTime = agentDataRef.current[0]?.created_at;
                url = `/api/agents/${id}/data?limit=500` + (lastTime ? `&since=${encodeURIComponent(lastTime)}` : '');
            } else {
                url = `/api/agents/${id}/data?limit=500`;
            }

            const r = await fetch(url, {headers: authHeaders()});
            const d = await r.json();
            const newReports = d.reports || [];

            if (incremental && agentDataRef.current.length > 0 && newReports.length > 0) {
                const existing = new Set(agentDataRef.current.map(r => r.created_at));
                const unique = newReports.filter(r => !existing.has(r.created_at));
                if (unique.length === 0) return;
                const merged = [...unique.reverse(), ...agentDataRef.current];
                const capped = merged.length > MAX_POINTS ? merged.slice(0, MAX_POINTS) : merged;
                agentDataRef.current = capped;
                setAgentData(capped);
            } else if (newReports.length > 0) {
                const capped = newReports.length > MAX_POINTS ? newReports.slice(0, MAX_POINTS) : newReports;
                agentDataRef.current = capped;
                setAgentData(capped);
            }
        } catch (e) {
            console.error('Failed to fetch agent data:', e);
            if (!incremental) {
                agentDataRef.current = [];
                setAgentData([]);
            }
        } finally {
            setDataLoading(false);
        }
    }, [id]);

    useEffect(() => {
        fetchAgent();
        fetchFields();
        fetchLatestData();
        agentDataRef.current = [];
        setAgentData([]);
        const range = TIME_RANGES.find(r => r.key === timeRange);
        fetchAgentData(false, range ? range.minutes : undefined);
    }, [fetchAgent, fetchFields, fetchAgentData, fetchLatestData]); // eslint-disable-line react-hooks/exhaustive-deps

    useEffect(() => {
        if (!drawerOpen) return;
        const range = TIME_RANGES.find(r => r.key === timeRange);
        if (range) {
            fetchAgentData(false, range.minutes);
        }
    }, [timeRange, drawerOpen]); // eslint-disable-line react-hooks/exhaustive-deps

    // 自动刷新：每10秒增量拉取最新数据，每5分钟全量同步一次
    useEffect(() => {
        if (!autoRefresh) return;
        let syncCount = 0;
        const timer = setInterval(() => {
            fetchAgent();
            fetchLatestData();
            syncCount++;
            if (syncCount >= 30) {
                syncCount = 0;
                const range = TIME_RANGES.find(r => r.key === timeRange);
                fetchAgentData(false, range ? range.minutes : undefined);
            } else {
                fetchAgentData(true);
            }
        }, 10000);
        return () => clearInterval(timer);
    }, [autoRefresh, fetchAgent, fetchAgentData, fetchLatestData, timeRange]);

    const toggleAutoRefresh = () => {
        const newValue = !autoRefresh;
        setAutoRefresh(newValue);
        localStorage.setItem('agent_detail_auto_refresh', String(newValue));
        toast.success(newValue ? '已开启自动刷新' : '已切换为手动模式');
    };

    const handleCleanupOldData = async () => {
        if (cleaning) return;
        if (!window.confirm('确定要清理该 Agent 30 天之前的监控数据吗？此操作不可恢复。')) return;
        setCleaning(true);
        try {
            const r = await fetch(`/api/agents/${id}/data/cleanup?days=30`, {method: 'DELETE', headers: authHeaders()});
            const d = await r.json().catch(() => ({}));
            if (!r.ok) {
                toast.error(d.error || '清理失败');
                return;
            }
            toast.success(d.message || '清理完成');
            agentDataRef.current = [];
            fetchAgentData(false, 43200);
        } catch (e) {
            toast.error('清理失败: ' + e.message);
        } finally {
            setCleaning(false);
        }
    };

    const handleRefresh = async () => {
        try {
            await Promise.all([fetchAgent(), fetchAgentData(), fetchLatestData()]);
            toast.success('已刷新最新数据');
        } catch (e) {
            toast.error('刷新失败: ' + e.message);
        }
    };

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

    const filteredData = useMemo(() => {
        if (!drawerOpen || !agentData || agentData.length === 0) return [];
        const now = new Date();
        const range = TIME_RANGES.find(r => r.key === timeRange);
        if (!range) return agentData;
        const startTime = new Date(now.getTime() - range.minutes * 60 * 1000);
        return agentData.filter(r => new Date(r.created_at) >= startTime);
    }, [agentData, timeRange, drawerOpen]);

    const chartData = useMemo(() => {
        if (!drawerOpen || filteredData.length === 0) return [];
        const dataSpansDays = (() => {
            const times = filteredData.map(r => new Date(r.created_at).getTime());
            return Math.max(...times) - Math.min(...times) > 86400000;
        })();
        const timeOpts = dataSpansDays
            ? {month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit'}
            : {hour: '2-digit', minute: '2-digit'};
        const sorted = filteredData.map(r => ({
            time: new Date(r.created_at).toLocaleString('zh-CN', timeOpts),
            timestamp: r.created_at,
            alive: 1,
            _data: r.data || {},
        })).reverse();

        if (sorted.length === 0) return [];

        // 点数超限时按时间桶降采样，桶宽从 1 分钟起逐级放大到结果点数 <= CHART_MAX_POINTS
        let working = sorted;
        let gapMs = 3 * 60 * 1000;
        if (sorted.length > CHART_MAX_POINTS) {
            const t0 = new Date(sorted[0].timestamp).getTime();
            const t1 = new Date(sorted[sorted.length - 1].timestamp).getTime();
            const span = Math.max(1, t1 - t0);
            const candidates = [60000, 300000, 900000, 1800000, 3600000, 21600000, 86400000]; // 1m/5m/15m/30m/1h/6h/1d
            let bucketMs = candidates[candidates.length - 1];
            for (const c of candidates) { if (span / c <= CHART_MAX_POINTS) { bucketMs = c; break; } }
            working = downsample(sorted, bucketMs, timeOpts);
            gapMs = Math.max(gapMs, bucketMs * 1.5); // 避免把正常桶间隔误判成离线
        }

        const GAP_MS = gapMs;
        const result = [];
        for (let i = 0; i < working.length; i++) {
            if (i > 0) {
                const prev = new Date(working[i - 1].timestamp).getTime();
                const curr = new Date(working[i].timestamp).getTime();
                if (curr - prev > GAP_MS) {
                    const prevDate = new Date(prev);
                    prevDate.setSeconds(prevDate.getSeconds() + 10);
                    result.push({
                        time: new Date(prevDate).toLocaleString('zh-CN', timeOpts),
                        timestamp: prevDate.toISOString(),
                        alive: 0,
                        _data: {},
                    });
                    const currDate = new Date(curr);
                    currDate.setSeconds(currDate.getSeconds() - 10);
                    result.push({
                        time: new Date(currDate).toLocaleString('zh-CN', timeOpts),
                        timestamp: currDate.toISOString(),
                        alive: 0,
                        _data: {},
                    });
                }
            }
            result.push(working[i]);
        }
        return result;
    }, [filteredData]);

    const infoFields = useMemo(() => fields.filter(f => f.type === 'info'), [fields]);

    const {infoByCategory, customFields} = useMemo(() => {
        const map = {};
        INFO_CATEGORIES.forEach(c => { map[c.key] = []; });
        const custom = [];
        infoFields.forEach(f => {
            // 用户自行注册的字段单独归类，不混入内置指标卡片
            if (isCustomField(f)) {
                custom.push(f);
                return;
            }
            const cat = categorizeField(f);
            (map[cat] || map.system).push(f);
        });
        return {infoByCategory: map, customFields: custom};
    }, [infoFields]);

    const diskPartitions = useMemo(() => {
        const v = latestData ? getDataValue(latestData, 'disk_partitions') : null;
        if (!Array.isArray(v)) return [];
        // 过滤非真实磁盘的占位/伪解析行：
        // - macOS 的 `map auto_home` / `map -hosts` 自动挂载占位（filesystem 为 "map"）
        // - Filesystem 列含空格导致列错位、挂载点被解析成以百分比开头的畸形行
        return v.filter(p => {
            if (!p) return false;
            if (p.filesystem === 'map') return false;
            if (typeof p.mountpoint === 'string' && /^\d+(\.\d+)?%\s/.test(p.mountpoint)) return false;
            return true;
        });
    }, [latestData]);

    // 系统信息卡片 = 内置字段(取 latestData 中实际有值的) + fields.json 中额外注册的 system 字段
    const systemTiles = useMemo(() => {
        const builtin = BUILTIN_SYSTEM_FIELDS.filter(f => {
            const v = latestData ? getDataValue(latestData, f.key) : null;
            return v !== null && v !== undefined && v !== '';
        });
        const custom = (infoByCategory.system || []).filter(f => !BUILTIN_SYSTEM_KEYS.has(f.key));
        return [...builtin, ...custom];
    }, [latestData, infoByCategory]);

    if (loading) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar title="Agent管理" subtitle="Agent详情" brandIcon="bi bi-hdd-network" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
                <div className="app-content" style={{padding: '46px 24px 12px 24px', overflow: 'auto', marginLeft: 6, background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12}}>
                    <div style={{textAlign: 'center', padding: 60, color: 'var(--text-3)'}}>
                        <i className="bi bi-arrow-clockwise" style={{fontSize: 24, animation: 'spin 1s linear infinite'}}/>
                        <div style={{marginTop: 12}}>加载中...</div>
                    </div>
                </div>
            </div>
        );
    }

    if (!agent) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar title="Agent管理" subtitle="Agent详情" brandIcon="bi bi-hdd-network" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
                <div className="app-content" style={{padding: '46px 24px 12px 24px', overflow: 'auto', marginLeft: 6, background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12}}>
                    <div style={{textAlign: 'center', padding: 60, color: 'var(--text-3)'}}>
                        <i className="bi bi-exclamation-circle" style={{fontSize: 48, opacity: 0.3}}/>
                        <div style={{marginTop: 12}}>Agent不存在</div>
                        <button onClick={() => navigate('/agent-management')} style={{marginTop: 16, padding: '8px 16px', background: 'var(--accent)', color: '#fff', border: 'none', borderRadius: 6, cursor: 'pointer', fontSize: 13}}>
                            返回列表
                        </button>
                    </div>
                </div>
            </div>
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar title="Agent管理" subtitle="Agent详情" brandIcon="bi bi-hdd-network" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
            <div className="app-content" style={{padding: '46px 24px 12px 24px', overflow: 'auto', marginLeft: 6, background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12}}>
                {/* Agent Hero Header */}
                <div className="agent-hero">
                    <div className="agent-hero-bg"/>
                    <div className="agent-hero-content">
                        <div className="agent-hero-left">
                            <button onClick={() => navigate('/agent-management')} className="agent-back-btn">
                                <i className="bi bi-arrow-left"/>
                            </button>
                            <div className="agent-hero-info">
                                <div className="agent-hero-name">
                                    <h1>{agent.hostname || '未知主机'}</h1>
                                    <div className="agent-hero-badges">
                                        <span className={`agent-status-badge ${agent.status === 'online' ? 'online' : agent.status === 'offline' ? 'offline' : 'unknown'}`}>
                                            <span className="status-dot"/>
                                            {statusLabel(agent.status)}
                                        </span>
                                        {agent.agent_version && (
                                            <span className="agent-version-badge">
                                                v{agent.agent_version}
                                            </span>
                                        )}
                                    </div>
                                </div>
                                <div className="agent-hero-meta">
                                    <span className="meta-item">
                                        <i className="bi bi-hdd-network"/>
                                        {agent.ip || '-'}
                                    </span>
                                    <span className="meta-item">
                                        <i className="bi bi-tag"/>
                                        {agent.os || '-'} {agent.os_version || ''}
                                    </span>
                                    <span className="meta-item">
                                        <i className="bi bi-cpu"/>
                                        {agent.arch || '-'}
                                    </span>
                                </div>
                            </div>
                        </div>
                        <div className="agent-hero-actions">
                            <button onClick={toggleAutoRefresh} className={`action-btn ${autoRefresh ? 'active' : ''}`}>
                                <i className={`bi ${autoRefresh ? 'bi-pause-circle' : 'bi-play-circle'}`}/>
                                <span>{autoRefresh ? '自动刷新' : '手动模式'}</span>
                            </button>
                            <button onClick={handleRefresh} className="action-btn">
                                <i className="bi bi-arrow-clockwise"/>
                                <span>刷新</span>
                            </button>
                            <button onClick={() => setDrawerOpen(true)} className={`action-btn monitor ${drawerOpen ? 'active' : ''}`}>
                                <i className="bi bi-graph-up"/>
                                <span>监控数据</span>
                            </button>
                            <button onClick={handleCleanupOldData} disabled={cleaning} className="action-btn" style={{opacity: cleaning ? 0.6 : 1, cursor: cleaning ? 'not-allowed' : 'pointer'}}>
                                <i className={`bi ${cleaning ? 'bi-hourglass-split' : 'bi-trash'}`}/>
                                <span>{cleaning ? '清理中...' : '数据清理'}</span>
                            </button>
                        </div>
                    </div>
                </div>

                {/* Main Content Grid */}
                <div className="agent-detail-grid">
                    {/* Left Column - Agent Information */}
                    <div className="agent-detail-left">
                        {/* Agent Identity Card */}
                        <div className="detail-card">
                            <div className="detail-card-header">
                                <div className="detail-card-icon">
                                    <i className="bi bi-fingerprint"/>
                                </div>
                                <h3>Agent 标识</h3>
                            </div>
                            <div className="detail-card-body">
                                <div className="info-row">
                                    <span className="info-label">Agent ID</span>
                                    <span className="info-value mono">{agent.agent_id || '-'}</span>
                                </div>
                                <div className="info-row">
                                    <span className="info-label">主机名</span>
                                    <span className="info-value">{agent.hostname || '-'}</span>
                                </div>
                                <div className="info-row">
                                    <span className="info-label">IP 地址</span>
                                    <span className="info-value">{agent.ip || '-'}</span>
                                </div>
                                <div className="info-row">
                                    <span className="info-label">最后心跳</span>
                                    <span className="info-value">{formatTime(agent.last_heartbeat)}</span>
                                </div>
                            </div>
                        </div>

                        {/* Split metric cards: 系统信息 / 内存 / 磁盘 / 网络 */}
                        {latestData && INFO_CATEGORIES.map(cat => {
                            const isSystem = cat.key === 'system';
                            const tiles = isSystem ? systemTiles : (infoByCategory[cat.key] || []);
                            const isDisk = cat.key === 'disk';
                            const hasPartitions = isDisk && diskPartitions.length > 0;
                            if (!hasPartitions && tiles.length === 0) return null;
                            return (
                                <div className="detail-card" key={cat.key}>
                                    <div className="detail-card-header">
                                        <div className="detail-card-icon">
                                            <i className={`bi ${cat.icon}`}/>
                                        </div>
                                        <h3>{cat.name}</h3>
                                        {hasPartitions && <span className="disk-count-badge">{diskPartitions.length} 个分区</span>}
                                        <span className="detail-card-badge">最新数据</span>
                                    </div>
                                    <div className="detail-card-body">
                                        {hasPartitions ? (
                                            <DiskPartitionTable partitions={diskPartitions}/>
                                        ) : (
                                            <SystemInfoTiles fields={tiles} latestData={latestData}/>
                                        )}
                                    </div>
                                </div>
                             );
                         })}

                        {/* 用户自行注册的脚本采集字段：单独卡片，置于左列底部 */}
                        {customFields.length > 0 && (
                            <div className="detail-card">
                                <div className="detail-card-header">
                                    <div className="detail-card-icon">
                                        <i className="bi bi-tags"/>
                                    </div>
                                    <h3>用户注册字段</h3>
                                    <span className="detail-card-badge">最新数据</span>
                                </div>
                                <div className="detail-card-body">
                                    <SystemInfoTiles fields={customFields} latestData={latestData}/>
                                </div>
                            </div>
                        )}
                    </div>

                    {/* Right Column - Quick Stats & Actions */}
                    <div className="agent-detail-right">
                        {/* Quick Stats Card */}
                        <div className="detail-card stats-card">
                            <div className="detail-card-header">
                                <div className="detail-card-icon">
                                    <i className="bi bi-speedometer2"/>
                                </div>
                                <h3>快速状态</h3>
                            </div>
                            <div className="detail-card-body">
                                <div className="quick-stats-grid">
                                    <div className="quick-stat-item">
                                        <div className="quick-stat-icon" style={{background: agent.status === 'offline' ? 'rgba(239,68,68,0.1)' : 'rgba(16,185,129,0.1)', color: agent.status === 'offline' ? '#ef4444' : '#10b981'}}>
                                            <i className="bi bi-circle-fill"/>
                                        </div>
                                        <div className="quick-stat-info">
                                            <span className="quick-stat-label">运行状态</span>
                                            <span className="quick-stat-value" style={{color: agent.status === 'offline' ? '#ef4444' : undefined}}>{statusLabel(agent.status)}</span>
                                        </div>
                                    </div>
                                    <div className="quick-stat-item">
                                        <div className="quick-stat-icon info">
                                            <i className="bi bi-clock"/>
                                        </div>
                                        <div className="quick-stat-info">
                                            <span className="quick-stat-label">最后心跳</span>
                                            <span className="quick-stat-value">{formatTime(agent.last_heartbeat)}</span>
                                        </div>
                                    </div>
                                    <div className="quick-stat-item">
                                        <div className="quick-stat-icon accent">
                                            <i className="bi bi-hdd-network"/>
                                        </div>
                                        <div className="quick-stat-info">
                                            <span className="quick-stat-label">网络连接</span>
                                            <span className="quick-stat-value">{agent.ip || '-'}</span>
                                        </div>
                                    </div>
                                </div>
                            </div>
                        </div>

                        {/* System Details Card */}
                        <div className="detail-card">
                            <div className="detail-card-header">
                                <div className="detail-card-icon">
                                    <i className="bi bi-gear"/>
                                </div>
                                <h3>系统详情</h3>
                            </div>
                            <div className="detail-card-body">
                                <div className="info-row">
                                    <span className="info-label">操作系统</span>
                                    <span className="info-value">{agent.os || '-'} {agent.os_version || ''}</span>
                                </div>
                                <div className="info-row">
                                    <span className="info-label">系统架构</span>
                                    <span className="info-value">{agent.arch || '-'}</span>
                                </div>
                                <div className="info-row">
                                    <span className="info-label">Agent 版本</span>
                                    <span className="info-value">{agent.agent_version || '-'}</span>
                                </div>
                            </div>
                        </div>

                        {/* Quick Actions Card */}
                        <div className="detail-card actions-card">
                            <div className="detail-card-header">
                                <div className="detail-card-icon">
                                    <i className="bi bi-lightning"/>
                                </div>
                                <h3>快捷操作</h3>
                            </div>
                            <div className="detail-card-body">
                                <div className="quick-actions-grid">
                                    <button className="quick-action-btn" onClick={() => setDrawerOpen(true)}>
                                        <i className="bi bi-graph-up"/>
                                        <span>查看监控</span>
                                    </button>
                                    <button className="quick-action-btn" onClick={() => {fetchAgent(); fetchAgentData();}}>
                                        <i className="bi bi-arrow-clockwise"/>
                                        <span>刷新数据</span>
                                    </button>
                                </div>
                            </div>
                        </div>
                    </div>
                </div>

                <MonitorDataDrawer
                    open={drawerOpen}
                    onClose={() => setDrawerOpen(false)}
                    chartData={chartData}
                    dataLoading={dataLoading || fieldsLoading}
                    timeRange={timeRange}
                    setTimeRange={setTimeRange}
                    setIsIncremental={setIsIncremental}
                    isIncremental={isIncremental}
                    theme={theme}
                    fields={fields}
                />
            </div>

            <style>{`
                @keyframes spin { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }
                
                /* Agent Hero Header */
                .agent-hero {
                    position: sticky;
                    top: 0;
                    z-index: 100;
                    background: linear-gradient(135deg, rgba(99, 102, 241, 0.08), rgba(139, 92, 246, 0.06));
                    border: 1px solid var(--border);
                    border-radius: 16px;
                    padding: 28px 32px;
                    margin-bottom: 20px;
                    overflow: hidden;
                    backdrop-filter: blur(12px);
                    -webkit-backdrop-filter: blur(12px);
                    min-height: 120px;
                }
                
                .agent-hero-bg {
                    position: absolute;
                    top: 0;
                    right: 0;
                    width: 300px;
                    height: 100%;
                    background: radial-gradient(circle at top right, rgba(99, 102, 241, 0.1), transparent 70%);
                    pointer-events: none;
                }
                
                .agent-hero-content {
                    position: relative;
                    display: flex;
                    align-items: flex-start;
                    justify-content: space-between;
                    gap: 20px;
                }
                
                .agent-hero-left {
                    display: flex;
                    align-items: flex-start;
                    gap: 16px;
                    flex: 1;
                }
                
                .agent-back-btn {
                    width: 40px;
                    height: 40px;
                    display: flex;
                    align-items: center;
                    justify-content: center;
                    background: var(--surface);
                    border: 1px solid var(--border);
                    border-radius: 10px;
                    color: var(--text-2);
                    cursor: pointer;
                    transition: all 0.2s;
                    flex-shrink: 0;
                }
                
                .agent-back-btn:hover {
                    background: var(--surface-2);
                    color: var(--text);
                    transform: translateX(-2px);
                }
                
                .agent-hero-info {
                    flex: 1;
                }
                
                .agent-hero-name {
                    display: flex;
                    align-items: center;
                    gap: 12px;
                    margin-bottom: 12px;
                }
                
                .agent-hero-name h1 {
                    margin: 0;
                    font-size: 24px;
                    font-weight: 700;
                    color: var(--text);
                    letter-spacing: -0.02em;
                }
                
                .agent-hero-badges {
                    display: flex;
                    gap: 8px;
                }
                
                .agent-status-badge {
                    display: inline-flex;
                    align-items: center;
                    gap: 6px;
                    padding: 6px 12px;
                    border-radius: 20px;
                    font-size: 12px;
                    font-weight: 600;
                    background: rgba(16, 185, 129, 0.1);
                    color: #10b981;
                    border: 1px solid rgba(16, 185, 129, 0.2);
                }
                
                .agent-status-badge .status-dot {
                    width: 8px;
                    height: 8px;
                    border-radius: 50%;
                    background: currentColor;
                    animation: pulse 2s infinite;
                }
                
                .agent-status-badge.offline {
                    background: rgba(239, 68, 68, 0.1);
                    color: #ef4444;
                    border-color: rgba(239, 68, 68, 0.2);
                }
                
                .agent-status-badge.unknown {
                    background: rgba(245, 158, 11, 0.1);
                    color: #f59e0b;
                    border-color: rgba(245, 158, 11, 0.2);
                }
                
                @keyframes pulse {
                    0%, 100% { opacity: 1; }
                    50% { opacity: 0.5; }
                }
                
                .agent-version-badge {
                    display: inline-flex;
                    align-items: center;
                    padding: 6px 12px;
                    border-radius: 20px;
                    font-size: 12px;
                    font-weight: 600;
                    background: rgba(99, 102, 241, 0.1);
                    color: #6366f1;
                    border: 1px solid rgba(99, 102, 241, 0.2);
                    font-family: 'DM Mono', monospace;
                }
                
                .agent-hero-meta {
                    display: flex;
                    flex-wrap: wrap;
                    gap: 16px;
                }
                
                .meta-item {
                    display: inline-flex;
                    align-items: center;
                    gap: 6px;
                    font-size: 13px;
                    color: var(--text-2);
                }
                
                .meta-item i {
                    font-size: 14px;
                    color: var(--text-3);
                }
                
                .agent-hero-actions {
                    display: flex;
                    gap: 8px;
                    flex-shrink: 0;
                }
                
                .action-btn {
                    display: inline-flex;
                    align-items: center;
                    gap: 8px;
                    padding: 10px 16px;
                    background: var(--surface);
                    border: 1px solid var(--border);
                    border-radius: 10px;
                    color: var(--text-2);
                    font-size: 13px;
                    font-weight: 500;
                    cursor: pointer;
                    transition: all 0.2s;
                }
                
                .action-btn:hover {
                    background: var(--surface-2);
                    border-color: var(--border-2);
                    color: var(--text);
                }
                
                .action-btn.active {
                    background: rgba(16, 185, 129, 0.1);
                    border-color: rgba(16, 185, 129, 0.3);
                    color: #10b981;
                }
                
                .action-btn.primary {
                    background: rgba(99, 102, 241, 0.1);
                    border-color: rgba(99, 102, 241, 0.2);
                    color: #6366f1;
                }
                
                .action-btn.primary:hover {
                    background: rgba(99, 102, 241, 0.15);
                    border-color: rgba(99, 102, 241, 0.3);
                }
                
                .action-btn.primary.active {
                    background: rgba(99, 102, 241, 0.2);
                    border-color: rgba(99, 102, 241, 0.4);
                }
                
                .action-btn.monitor {
                    background: rgba(245, 158, 11, 0.1);
                    border-color: rgba(245, 158, 11, 0.25);
                    color: #f59e0b;
                }
                
                .action-btn.monitor:hover {
                    background: rgba(245, 158, 11, 0.15);
                    border-color: rgba(245, 158, 11, 0.35);
                }
                
                .action-btn.monitor.active {
                    background: rgba(245, 158, 11, 0.2);
                    border-color: rgba(245, 158, 11, 0.45);
                }
                
                /* Main Content Grid */
                .agent-detail-grid {
                    display: grid;
                    grid-template-columns: 1fr 380px;
                    gap: 20px;
                }
                
                .agent-detail-left,
                .agent-detail-right {
                    display: flex;
                    flex-direction: column;
                    gap: 16px;
                    min-width: 0;
                }
                
                /* Detail Cards */
                .detail-card {
                    background: var(--surface);
                    border: 1px solid var(--border);
                    border-radius: 14px;
                    overflow: hidden;
                    min-width: 0;
                    transition: all 0.25s;
                }
                
                .detail-card:hover {
                    border-color: var(--border-2);
                    box-shadow: 0 4px 24px rgba(0, 0, 0, 0.1);
                }
                
                .detail-card-header {
                    display: flex;
                    align-items: center;
                    gap: 12px;
                    padding: 16px 20px;
                    border-bottom: 1px solid var(--border);
                    background: rgba(148, 163, 184, 0.04);
                }
                
                .detail-card-icon {
                    width: 36px;
                    height: 36px;
                    display: flex;
                    align-items: center;
                    justify-content: center;
                    background: rgba(99, 102, 241, 0.1);
                    border-radius: 10px;
                    color: #6366f1;
                    font-size: 16px;
                }
                
                .detail-card-header h3 {
                    margin: 0;
                    font-size: 15px;
                    font-weight: 600;
                    color: var(--text);
                    flex: 1;
                }
                
                .detail-card-badge {
                    padding: 4px 10px;
                    background: rgba(16, 185, 129, 0.1);
                    color: #10b981;
                    border-radius: 12px;
                    font-size: 11px;
                    font-weight: 600;
                }
                
                .detail-card-body {
                    padding: 20px;
                }
                
                /* Info Rows */
                .info-row {
                    display: flex;
                    justify-content: space-between;
                    align-items: center;
                    padding: 12px 0;
                    border-bottom: 1px solid rgba(148, 163, 184, 0.1);
                }
                
                .info-row:last-child {
                    border-bottom: none;
                    padding-bottom: 0;
                }
                
                .info-row:first-child {
                    padding-top: 0;
                }
                
                .info-label {
                    font-size: 13px;
                    color: var(--text-3);
                    font-weight: 500;
                }
                
                .info-value {
                    font-size: 13px;
                    color: var(--text);
                    font-weight: 600;
                    text-align: right;
                }
                
                .info-value.mono {
                    font-family: 'DM Mono', monospace;
                    font-size: 12px;
                    white-space: nowrap;
                    overflow: visible;
                }
                
                /* System Info Grid */
                .system-info-grid {
                    display: grid;
                    grid-template-columns: repeat(2, 1fr);
                    gap: 12px;
                }
                
                .system-info-item {
                    display: flex;
                    align-items: center;
                    gap: 12px;
                    padding: 14px;
                    background: rgba(148, 163, 184, 0.06);
                    border-radius: 12px;
                    transition: all 0.2s;
                }
                
                .system-info-item:hover {
                    background: rgba(148, 163, 184, 0.1);
                    transform: translateY(-1px);
                }
                
                .system-info-icon {
                    width: 40px;
                    height: 40px;
                    display: flex;
                    align-items: center;
                    justify-content: center;
                    background: rgba(148, 163, 184, 0.1);
                    border-radius: 10px;
                    color: var(--text-3);
                    font-size: 18px;
                    flex-shrink: 0;
                }
                
                .system-info-content {
                    flex: 1;
                    min-width: 0;
                }
                
                .system-info-label {
                    display: block;
                    font-size: 11px;
                    color: var(--text-3);
                    margin-bottom: 4px;
                    text-transform: uppercase;
                    letter-spacing: 0.05em;
                }
                
                .system-info-value {
                    display: block;
                    font-size: 16px;
                    font-weight: 700;
                    color: var(--text);
                    letter-spacing: -0.02em;
                    overflow-wrap: anywhere;
                    word-break: break-word;
                }

                /* Disk Partition Table (df -h style) */
                .disk-count-badge {
                    padding: 4px 10px;
                    background: rgba(99, 102, 241, 0.1);
                    color: #6366f1;
                    border-radius: 12px;
                    font-size: 11px;
                    font-weight: 600;
                    margin-left: auto;
                }

                .disk-table-wrap {
                    width: 100%;
                    overflow-x: auto;
                    border: 1px solid var(--border);
                    border-radius: 12px;
                    -webkit-overflow-scrolling: touch;
                }

                .disk-table {
                    width: max-content;
                    min-width: 100%;
                    border-collapse: collapse;
                    font-size: 12.5px;
                }

                .disk-table thead th {
                    text-align: left;
                    font-size: 11px;
                    font-weight: 600;
                    color: var(--text-3);
                    text-transform: uppercase;
                    letter-spacing: 0.04em;
                    padding: 10px 12px;
                    background: rgba(148, 163, 184, 0.08);
                    border-bottom: 1px solid var(--border);
                    white-space: nowrap;
                }

                .disk-table tbody td {
                    padding: 10px 12px;
                    color: var(--text-2);
                    border-bottom: 1px solid rgba(148, 163, 184, 0.1);
                    white-space: nowrap;
                }

                .disk-table tbody tr:last-child td {
                    border-bottom: none;
                }

                .disk-table tbody tr:hover td {
                    background: rgba(148, 163, 184, 0.06);
                }

                .disk-cell-mono {
                    font-family: 'DM Mono', monospace;
                    font-size: 12px;
                    color: var(--text);
                    max-width: 360px;
                    overflow: hidden;
                    text-overflow: ellipsis;
                    white-space: nowrap;
                }

                .disk-usage-cell {
                    display: flex;
                    align-items: center;
                    gap: 8px;
                    min-width: 96px;
                }

                .disk-usage-bar {
                    position: relative;
                    flex: 1;
                    height: 6px;
                    background: rgba(148, 163, 184, 0.2);
                    border-radius: 4px;
                    overflow: hidden;
                }

                .disk-usage-fill {
                    display: block;
                    height: 100%;
                    border-radius: 4px;
                    transition: width 0.3s ease;
                }

                .disk-usage-text {
                    font-size: 12px;
                    font-weight: 600;
                    color: var(--text);
                    width: 34px;
                    text-align: right;
                    flex-shrink: 0;
                }
                
                /* Quick Stats */
                .quick-stats-grid {
                    display: flex;
                    flex-direction: column;
                    gap: 12px;
                }
                
                .quick-stat-item {
                    display: flex;
                    align-items: center;
                    gap: 14px;
                    padding: 16px;
                    background: rgba(148, 163, 184, 0.06);
                    border-radius: 12px;
                    transition: all 0.2s;
                }
                
                .quick-stat-item:hover {
                    background: rgba(148, 163, 184, 0.1);
                }
                
                .quick-stat-icon {
                    width: 44px;
                    height: 44px;
                    display: flex;
                    align-items: center;
                    justify-content: center;
                    border-radius: 12px;
                    font-size: 18px;
                    flex-shrink: 0;
                }
                
                .quick-stat-icon.online {
                    background: rgba(16, 185, 129, 0.1);
                    color: #10b981;
                }
                
                .quick-stat-icon.info {
                    background: rgba(148, 163, 184, 0.1);
                    color: var(--text-3);
                }
                
                .quick-stat-icon.accent {
                    background: rgba(148, 163, 184, 0.1);
                    color: var(--text-3);
                }
                
                .quick-stat-info {
                    flex: 1;
                }
                
                .quick-stat-label {
                    display: block;
                    font-size: 12px;
                    color: var(--text-3);
                    margin-bottom: 4px;
                }
                
                .quick-stat-value {
                    display: block;
                    font-size: 15px;
                    font-weight: 600;
                    color: var(--text);
                }
                
                /* Quick Actions */
                .quick-actions-grid {
                    display: grid;
                    grid-template-columns: 1fr 1fr;
                    gap: 12px;
                }
                
                .quick-action-btn {
                    display: flex;
                    flex-direction: column;
                    align-items: center;
                    gap: 8px;
                    padding: 20px 16px;
                    background: rgba(148, 163, 184, 0.06);
                    border: 1px solid var(--border);
                    border-radius: 12px;
                    color: var(--text-2);
                    font-size: 13px;
                    font-weight: 500;
                    cursor: pointer;
                    transition: all 0.2s;
                }
                
                .quick-action-btn:hover {
                    background: rgba(99, 102, 241, 0.1);
                    border-color: rgba(99, 102, 241, 0.3);
                    color: #6366f1;
                    transform: translateY(-2px);
                }
                
                .quick-action-btn i {
                    font-size: 24px;
                }
                
                /* Responsive */
                @media (max-width: 1200px) {
                    .agent-detail-grid {
                        grid-template-columns: 1fr;
                    }
                    
                    .agent-hero-content {
                        flex-direction: column;
                    }
                    
                    .agent-hero-actions {
                        width: 100%;
                        justify-content: flex-start;
                    }
                }
                
                @media (max-width: 768px) {
                    .agent-hero {
                        padding: 20px;
                    }
                    
                    .agent-hero-name {
                        flex-direction: column;
                        align-items: flex-start;
                        gap: 8px;
                    }
                    
                    .agent-hero-meta {
                        flex-direction: column;
                        gap: 8px;
                    }
                    
                    .system-info-grid {
                        grid-template-columns: 1fr;
                    }
                    
                    .quick-actions-grid {
                        grid-template-columns: 1fr;
                    }
                }
            `}</style>
        </div>
    );
}
