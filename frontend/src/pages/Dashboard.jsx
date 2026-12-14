import React, {useCallback, useEffect, useMemo, useState} from 'react';
import {Navigate, useNavigate} from 'react-router-dom';
import {getStoredAuthToken} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import {getFlaskApiBase, getCmdbApiBase, getMonitorApiBase} from '../config';
import NoPermissionPage from '../components/NoPermissionPage';

export default function Dashboard() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [models, setModels] = useState([]);
    const [tasks, setTasks] = useState([]);
    const [instanceCount, setInstanceCount] = useState(0);
    const [modelDefs, setModelDefs] = useState([]);
    const [modelCounts, setModelCounts] = useState({});
    const [scripts, setScripts] = useState([]);
    const [hostCount, setHostCount] = useState(0);
    const [noPermission, setNoPermission] = useState(null);
    const [errorMessage, setErrorMessage] = useState('');
    const [orchWorkflows, setOrchWorkflows] = useState([]);
    const [assetFinds, setAssetFinds] = useState([]);
    const [agentCount, setAgentCount] = useState(0);
    const [systemOverview, setSystemOverview] = useState(null);
    const [modelDataValidity, setModelDataValidity] = useState(null);
    const [validityPollCount, setValidityPollCount] = useState(0);

    // 后端改为「立即返回缓存 + 后台扫描」，故 status=running 时轮询取最新结果
    const loadModelDataValidity = useCallback(async () => {
        try {
            const token = getStoredAuthToken();
            const res = await fetch(`${getCmdbApiBase()}/api/dashboard/model-data-validity`, {
                headers: token ? {'Authorization': `Bearer ${token}`} : {},
            });
            if (!res.ok) return null;
            const data = await res.json();
            setModelDataValidity(data || null);
            return data;
        } catch {
            return null;
        }
    }, []);

    useEffect(() => {
        if (modelDataValidity?.status !== 'running') return undefined;
        if (validityPollCount >= 10) return undefined;
        const timer = setTimeout(() => {
            setValidityPollCount(c => c + 1);
            loadModelDataValidity();
        }, 2000);
        return () => clearTimeout(timer);
    }, [modelDataValidity, validityPollCount, loadModelDataValidity]);

    useEffect(() => {
        const loadDashboard = async () => {
            try {
                const cmdbBase = getCmdbApiBase();
                const res = await fetch(
                    `${cmdbBase}/api/check-permission?resource_type=dashboard&resource_id=*&permission=dashboard:read`,
                    {headers: getStoredAuthToken() ? {'Authorization': `Bearer ${getStoredAuthToken()}`} : {}},
                );
                if (res.ok) {
                    const data = await res.json();
                    if (!data.allowed) {
                        setNoPermission(true);
                        return;
                    }
                }
                setNoPermission(false);
            } catch {
                setNoPermission(false);
            }
            setErrorMessage('');
            const authHeaders = getStoredAuthToken() ? {'Authorization': `Bearer ${getStoredAuthToken()}`} : {};
            const cmdbBase = getCmdbApiBase();
            const silentFetch = (url) => fetch(url, {headers: authHeaders}).then(r => r.ok ? r.json().catch(() => null) : null);
            const fetchAll = async (baseUrl) => {
                const perPage = 1000;
                const sep = baseUrl.includes('?') ? '&' : '?';
                const first = await silentFetch(`${baseUrl}${sep}per_page=${perPage}&page=1`);
                if (!first) return [];
                const items = [...(first.items || first || [])];
                const total = first.total || items.length;
                const pages = Math.ceil(total / perPage);
                if (pages > 1) {
                    const rest = await Promise.all(
                        Array.from({length: pages - 1}, (_, i) =>
                            silentFetch(`${baseUrl}${sep}per_page=${perPage}&page=${i + 2}`).then(r => r ? (r.items || r || []) : [])
                        )
                    );
                    rest.forEach(pageItems => items.push(...pageItems));
                }
                return items;
            };

            const run = (promise, onDone) => {
                Promise.resolve(promise)
                    .then(onDone)
                    .catch(e => {
                        console.error(e);
                        setErrorMessage('加载看板数据失败，请重试');
                    });
            };

            run(silentFetch(`${cmdbBase}/api/dashboard/system-overview`), d => setSystemOverview(d || null));
            run(fetchAll(`${cmdbBase}/api/models`), d => setModels(Array.isArray(d) ? d : []));
            run(fetchAll(`${cmdbBase}/api/tasks`), d => setTasks(Array.isArray(d) ? d : []));
            run(fetchAll(`${cmdbBase}/api/scripts`), d => setScripts(Array.isArray(d) ? d : []));
            run(silentFetch(`${cmdbBase}/api/model-definitions`).then(r => Array.isArray(r) ? r : []), d => setModelDefs(Array.isArray(d) ? d : []));
            run(silentFetch(`${cmdbBase}/api/orchestration/workflows?per_page=100000&page=1`).then(r => r ? (r.items || r || []) : []), d => setOrchWorkflows(Array.isArray(d) ? d : []));
            run(silentFetch(`${cmdbBase}/api/inspection/asset-finds?per_page=10000&all=1&page=1`).then(r => r ? (r.items || r.data || r || []) : []), d => setAssetFinds(Array.isArray(d) ? d : []));
            run(silentFetch(`${cmdbBase}/api/agents`), d => {
                if (!d) return;
                const agentList = Array.isArray(d) ? d : (d.items || d.agents || []);
                setAgentCount(d.total != null ? d.total : agentList.length);
            });
            run(silentFetch(`${cmdbBase}/api/hosts?per_page=1&page=1`), d => {
                if (!d) return;
                const hostItems = d.items || (Array.isArray(d) ? d : []);
                setHostCount(d.total != null ? d.total : hostItems.length);
            });
            run(loadModelDataValidity(), d => setModelDataValidity(d || null));
            run(silentFetch(`${cmdbBase}/api/model-instances/count`), d => {
                if (d && typeof d === 'object') {
                    setInstanceCount(d.total || 0);
                    setModelCounts(d.counts || {});
                }
            });
        };
        loadDashboard();
    }, []);

    const metrics = useMemo(() => {
        const totalModels = models.length;
        const totalInstances = instanceCount;
        const totalTasks = tasks.length;
        const totalScripts = scripts.length;
        const totalHosts = hostCount;
        const totalAgents = agentCount;
        const totalOrchWorkflows = orchWorkflows.length;
        const totalAssetFinds = assetFinds.length;
        return {
            modelCount: totalModels,
            instanceCount: totalInstances,
            agentCount: totalAgents,
            taskCount: totalTasks,
            scriptCount: totalScripts,
            hostCount: totalHosts,
            orchWorkflowCount: totalOrchWorkflows,
            assetFindCount: totalAssetFinds,
        };
    }, [models, instanceCount, agentCount, tasks, scripts, hostCount, orchWorkflows, assetFinds]);

    const categoryDistribution = useMemo(() => {
        const dist = {};
        models.forEach(m => {
            const cat = (m.category_l1 || m.categoryL1 || m.category_level1 || '').trim() || '未分类';
            dist[cat] = (dist[cat] || 0) + 1;
        });
        return dist;
    }, [models]);

    const sortedCategories = useMemo(() => {
        return Object.entries(categoryDistribution)
            .sort((a, b) => b[1] - a[1]);
    }, [categoryDistribution]);

    const totalCategoryModels = Object.values(categoryDistribution).reduce((sum, val) => sum + val, 0);

    const sortedModelDefCounts = useMemo(() => {
        const sourceList = modelDefs.length > 0 ? modelDefs : models;
        return sourceList
            .map(md => {
                const id = md.id;
                const modelId = md.model_id || md.modelId || md.id;
                const name = md.name || md.model_name || modelId || id;
                const count = modelCounts[id] != null ? modelCounts[id] : (modelCounts[modelId] || 0);
                return {
                    id: id,
                    model_id: modelId,
                    name: name,
                    count: count,
                };
            })
            .filter(item => item.count > 0)
            .sort((a, b) => b.count - a.count)
            .slice(0, 10);
    }, [modelDefs, models, modelCounts]);

    const validityStats = useMemo(() => {
        const total = modelDataValidity?.total || 0;
        const valid = modelDataValidity?.valid || 0;
        const invalid = modelDataValidity?.invalid || 0;
        const unmarked = modelDataValidity?.unmarked || 0;
        return {
            total,
            valid,
            invalid,
            unmarked,
            modelCount: modelDataValidity?.model_count || 0,
            rate: total > 0 ? Math.round((valid / total) * 1000) / 10 : 0,
        };
    }, [modelDataValidity]);

    const validityModels = useMemo(() => {
        const list = Array.isArray(modelDataValidity?.models) ? modelDataValidity.models : [];
        return list.map(item => ({...item, name: item.name || item.model_id || '未命名模型'}));
    }, [modelDataValidity]);

    const primaryColor = theme === 'dark' ? '#38bdf8' : '#0284c7';
    const accentColor = theme === 'dark' ? '#a78bfa' : '#7c3aed';
    const successColor = theme === 'dark' ? '#4ade80' : '#16a34a';
    const warningColor = theme === 'dark' ? '#fbbf24' : '#d97706';
    const roseColor = theme === 'dark' ? '#fb7185' : '#e11d48';

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar/>
                <div className="app-content dashboard-page">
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
                title="工作看板"
                subtitle="工作看板权限"
                message="您没有访问工作看板的权限，请联系管理员分配 dashboard:read 权限。"
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar/>
            <div className="app-content dashboard-page">
                {errorMessage && (
                    <div style={{
                        padding: '12px 16px',
                        background: 'rgba(239, 68, 68, 0.1)',
                        border: '1px solid rgba(239, 68, 68, 0.3)',
                        borderRadius: 8,
                        color: '#ef4444',
                        marginBottom: 16,
                        display: 'flex',
                        alignItems: 'center',
                        gap: 8,
                        fontSize: 14,
                    }}>
                        <i className="bi bi-exclamation-triangle"></i>
                        <span>{errorMessage}</span>
                    </div>
                )}

                {/* 核心指标卡片 */}
                <div className="dashboard-stat-grid">
                    <div className="dashboard-stat-card" onClick={() => navigate('/models')}
                         style={{cursor: 'pointer'}}>
                        <div className="dashboard-stat-icon"
                             style={{background: 'rgba(56, 189, 248, 0.15)', color: primaryColor}}>
                            <i className="bi bi-box-seam"></i>
                        </div>
                        <div className="dashboard-stat-info">
                            <div className="dashboard-stat-label">模型总数</div>
                            <div className="dashboard-stat-value">{metrics.modelCount}</div>
                        </div>
                    </div>

                    <div className="dashboard-stat-card" onClick={() => navigate('/model-instances')}
                         style={{cursor: 'pointer'}}>
                        <div className="dashboard-stat-icon"
                             style={{background: 'rgba(74, 222, 128, 0.15)', color: successColor}}>
                            <i className="bi bi-layers"></i>
                        </div>
                        <div className="dashboard-stat-info">
                            <div className="dashboard-stat-label">配置项总数</div>
                            <div className="dashboard-stat-value">{metrics.instanceCount}</div>
                        </div>
                    </div>

                    <div className="dashboard-stat-card" onClick={() => navigate('/agent-management')}
                         style={{cursor: 'pointer'}}>
                        <div className="dashboard-stat-icon"
                             style={{background: 'rgba(14, 165, 233, 0.15)', color: '#0ea5e9'}}>
                            <i className="bi bi-cpu"></i>
                        </div>
                        <div className="dashboard-stat-info">
                            <div className="dashboard-stat-label">Agent数量</div>
                            <div className="dashboard-stat-value">{metrics.agentCount}</div>
                        </div>
                    </div>

                    <div className="dashboard-stat-card" onClick={() => navigate('/hosts')}
                         style={{cursor: 'pointer'}}>
                        <div className="dashboard-stat-icon"
                             style={{background: 'rgba(251, 191, 36, 0.15)', color: warningColor}}>
                            <i className="bi bi-hdd-network"></i>
                        </div>
                        <div className="dashboard-stat-info">
                            <div className="dashboard-stat-label">主机纳管</div>
                            <div className="dashboard-stat-value">{metrics.hostCount}</div>
                        </div>
                    </div>

                    <div className="dashboard-stat-card" onClick={() => navigate('/scripts')}
                         style={{cursor: 'pointer'}}>
                        <div className="dashboard-stat-icon"
                             style={{background: 'rgba(167, 139, 250, 0.15)', color: accentColor}}>
                            <i className="bi bi-file-earmark-code"></i>
                        </div>
                        <div className="dashboard-stat-info">
                            <div className="dashboard-stat-label">工具脚本</div>
                            <div className="dashboard-stat-value">{metrics.scriptCount}</div>
                        </div>
                    </div>

                    <div className="dashboard-stat-card" onClick={() => navigate('/orchestration')}
                         style={{cursor: 'pointer'}}>
                        <div className="dashboard-stat-icon"
                             style={{background: 'rgba(56, 189, 248, 0.15)', color: primaryColor}}>
                            <i className="bi bi-diagram-3"></i>
                        </div>
                        <div className="dashboard-stat-info">
                            <div className="dashboard-stat-label">工具编排</div>
                            <div className="dashboard-stat-value">{metrics.orchWorkflowCount}</div>
                        </div>
                    </div>

                    <div className="dashboard-stat-card" onClick={() => navigate('/tasks')}
                         style={{cursor: 'pointer'}}>
                        <div className="dashboard-stat-icon"
                             style={{background: 'rgba(251, 191, 36, 0.15)', color: warningColor}}>
                            <i className="bi bi-clock-history"></i>
                        </div>
                        <div className="dashboard-stat-info">
                            <div className="dashboard-stat-label">定时任务</div>
                            <div className="dashboard-stat-value">{metrics.taskCount}</div>
                        </div>
                    </div>

                    <div className="dashboard-stat-card" onClick={() => navigate('/asset-discovery')}
                         style={{cursor: 'pointer'}}>
                        <div className="dashboard-stat-icon"
                             style={{background: 'rgba(74, 222, 128, 0.15)', color: successColor}}>
                            <i className="bi bi-hourglass-split"></i>
                        </div>
                        <div className="dashboard-stat-info">
                            <div className="dashboard-stat-label">资产发现</div>
                            <div className="dashboard-stat-value">{metrics.assetFindCount}</div>
                        </div>
                    </div>
                </div>

                {/* 详情卡片区域 */}
                <div className="dashboard-content-grid">
                    {/* 左侧：模型分类分布 */}
                    <div className="dashboard-card">
                        <div className="dashboard-card-header">
                            <h2 className="dashboard-card-title">
                                <i className="bi bi-pie-chart" style={{marginRight: 8, color: primaryColor}}></i>
                                模型分类分布
                            </h2>
                            <span className="dashboard-card-badge">{Object.keys(categoryDistribution).length} 个分类</span>
                        </div>
                        <div className="dashboard-card-body">
                            {Object.keys(categoryDistribution).length === 0 ? (
                                <div className="dashboard-empty">暂无分类数据</div>
                            ) : (
                                <div className="dashboard-category-list">
                                    {sortedCategories.map(([category, count]) => {
                                        const percent = totalCategoryModels > 0
                                            ? Math.round((count / totalCategoryModels) * 100)
                                            : 0;
                                        return (
                                            <div key={category} className="dashboard-category-item">
                                                <div className="dashboard-category-header">
                                                    <span className="dashboard-category-name">{category}</span>
                                                    <span className="dashboard-category-count">
                                                        {count} 个 ({percent}%)
                                                    </span>
                                                </div>
                                                <div className="dashboard-category-bar">
                                                    <div
                                                        className="dashboard-category-bar-fill"
                                                        style={{
                                                            width: `${percent}%`,
                                                            background: primaryColor,
                                                        }}
                                                    ></div>
                                                </div>
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                        </div>
                    </div>

                    {/* 右侧：配置项数量 Top 10 */}
                    <div className="dashboard-card">
                        <div className="dashboard-card-header">
                            <h2 className="dashboard-card-title">
                                <i className="bi bi-bar-chart-line" style={{marginRight: 8, color: accentColor}}></i>
                                配置项 Top 10 模型
                            </h2>
                            <span className="dashboard-card-badge">实例排行</span>
                        </div>
                        <div className="dashboard-card-body">
                            {sortedModelDefCounts.length === 0 ? (
                                <div className="dashboard-empty">暂无实例数据</div>
                            ) : (
                                <div className="dashboard-top-list">
                                    {sortedModelDefCounts.map((item, index) => {
                                        const maxCount = sortedModelDefCounts[0]?.count || 1;
                                        const percent = Math.round((item.count / maxCount) * 100);
                                        return (
                                            <div key={item.id} className="dashboard-top-item"
                                                 onClick={() => navigate(`/model-instances?model_id=${item.id}`)}
                                                 style={{cursor: 'pointer'}}>
                                                <div className="dashboard-top-rank">
                                                    <span className={`dashboard-rank-badge rank-${index + 1}`}>
                                                        {index + 1}
                                                    </span>
                                                </div>
                                                <div className="dashboard-top-info">
                                                    <div className="dashboard-top-header">
                                                        <span className="dashboard-top-name">{item.name}</span>
                                                        <span className="dashboard-top-count">{item.count} 实例</span>
                                                    </div>
                                                    <div className="dashboard-top-bar">
                                                        <div
                                                            className="dashboard-top-bar-fill"
                                                            style={{
                                                                width: `${percent}%`,
                                                                background: index < 3 ? accentColor : 'var(--text-3)',
                                                            }}
                                                        ></div>
                                                    </div>
                                                </div>
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                        </div>
                    </div>
                </div>

                {/* 模型数据有效性（直接统计模型实例的有效/无效数据） */}
                <div className="dashboard-card">
                    <div className="dashboard-card-header">
                        <h2 className="dashboard-card-title">
                            <i className="bi bi-clipboard-check" style={{marginRight: 8, color: successColor}}></i>
                            模型数据有效性
                        </h2>
                        <span className="dashboard-card-badge">
                            {validityStats.modelCount} 个模型
                            {modelDataValidity?.status === 'running' && (
                                <span className="dashboard-validity-refreshing">
                                    <i className="bi bi-arrow-repeat" style={{marginRight: 3}}></i>统计中
                                </span>
                            )}
                        </span>
                    </div>
                    <div className="dashboard-card-body">
                        {validityStats.total === 0 ? (
                            <div className="dashboard-empty">
                                {modelDataValidity?.status === 'running'
                                    ? '模型数据正在后台统计，请稍候…'
                                    : (modelDataValidity?.status === 'error'
                                        ? `统计失败：${modelDataValidity.error || '未知错误'}`
                                        : '暂无可统计的模型实例数据')}
                            </div>
                        ) : (
                            <div className="dashboard-validity-wrap">
                                <div className="dashboard-validity-summary">
                                    <div className="dashboard-validity-stat">
                                        <span className="dashboard-validity-stat-label">有效数据</span>
                                        <span className="dashboard-validity-stat-value" style={{color: successColor}}>
                                            {validityStats.valid}
                                        </span>
                                    </div>
                                    <div className="dashboard-validity-stat">
                                        <span className="dashboard-validity-stat-label">无效数据</span>
                                        <span className="dashboard-validity-stat-value" style={{color: roseColor}}>
                                            {validityStats.invalid}
                                        </span>
                                    </div>
                                    <div className="dashboard-validity-stat">
                                        <span className="dashboard-validity-stat-label">未标记</span>
                                        <span className="dashboard-validity-stat-value">
                                            {validityStats.unmarked}
                                        </span>
                                    </div>
                                    <div className="dashboard-validity-stat">
                                        <span className="dashboard-validity-stat-label">有效率</span>
                                        <span className="dashboard-validity-stat-value" style={{color: primaryColor}}>
                                            {validityStats.rate}%
                                        </span>
                                    </div>
                                </div>

                                {validityModels.length > 0 && (
                                    <div className="dashboard-validity-list">
                                        {validityModels.map(item => (
                                                <div key={item.model_definition_id || item.model_id}
                                                     className="dashboard-validity-card"
                                                     title={`状态字段：${item.status_field}`}
                                                     onClick={() => navigate(`/model-instances?model_id=${item.model_definition_id}`)}>
                                                    <div className="dashboard-validity-card-head">
                                                        <span className="dashboard-validity-card-name">{item.name}</span>
                                                        <span className="dashboard-validity-card-total">{item.total} 实例</span>
                                                    </div>
                                                    <div className="dashboard-validity-card-figures">
                                                        <span className="dashboard-validity-card-figure" style={{color: successColor}}>
                                                            <b>{item.valid}</b>
                                                            <i>有效</i>
                                                        </span>
                                                        <span className="dashboard-validity-card-figure" style={{color: roseColor}}>
                                                            <b>{item.invalid}</b>
                                                            <i>无效</i>
                                                        </span>
                                                    </div>
                                                </div>
                                        ))}
                                    </div>
                                )}
                            </div>
                        )}
                    </div>
                </div>

                {/* 底部快捷操作与平台状态 */}
                <div className="dashboard-bottom-grid">
                    <div className="dashboard-card">
                        <div className="dashboard-card-header">
                            <h2 className="dashboard-card-title">
                                <i className="bi bi-lightning-charge" style={{marginRight: 8, color: warningColor}}></i>
                                快捷入口
                            </h2>
                        </div>
                        <div className="dashboard-card-body">
                            <div className="dashboard-quick-actions">
                                <button className="dashboard-quick-btn" onClick={() => navigate('/')}>
                                    <i className="bi bi-search"></i>
                                    <span>首页</span>
                                </button>
                                <button className="dashboard-quick-btn" onClick={() => navigate('/chat')}>
                                    <i className="bi bi-robot"></i>
                                    <span>查询助手</span>
                                </button>
                                <button className="dashboard-quick-btn" onClick={() => navigate('/models')}>
                                    <i className="bi bi-plus-circle"></i>
                                    <span>模型管理</span>
                                </button>
                                <button className="dashboard-quick-btn" onClick={() => navigate('/model-instances')}>
                                    <i className="bi bi-layers"></i>
                                    <span>模型数据</span>
                                </button>
                                <button className="dashboard-quick-btn" onClick={() => navigate('/hosts')}>
                                    <i className="bi bi-hdd-network"></i>
                                    <span>主机纳管</span>
                                </button>
                                <button className="dashboard-quick-btn" onClick={() => navigate('/scripts')}>
                                    <i className="bi bi-file-earmark-code"></i>
                                    <span>工具库</span>
                                </button>
                                <button className="dashboard-quick-btn" onClick={() => navigate('/orchestration')}>
                                    <i className="bi bi-diagram-3"></i>
                                    <span>工具编排</span>
                                </button>
                                <button className="dashboard-quick-btn" onClick={() => navigate('/tasks')}>
                                    <i className="bi bi-clock-history"></i>
                                    <span>任务管理</span>
                                </button>
                                <button className="dashboard-quick-btn" onClick={() => navigate('/platform-config/permissions')}>
                                    <i className="bi bi-shield-lock"></i>
                                    <span>权限管理</span>
                                </button>
                            </div>
                        </div>
                    </div>

                    <div className="dashboard-card">
                        <div className="dashboard-card-header">
                            <h2 className="dashboard-card-title">
                                <i className="bi bi-shield-check" style={{marginRight: 8, color: successColor}}></i>
                                系统运行概览
                            </h2>
                        </div>
                        <div className="dashboard-card-body">
                            <div className="dashboard-summary-list">
                                <div className="dashboard-summary-item">
                                    <span className="summary-label">部署环境</span>
                                    <span className="summary-value highlight">
                                        {systemOverview?.cmdb_env || 'Test'}
                                    </span>
                                </div>
                                <div className="dashboard-summary-item">
                                    <span className="summary-label">运行环境</span>
                                    <span className="summary-value" title={`${systemOverview?.os || ''} | ${systemOverview?.cpu_cores || 0} 核 | ${systemOverview?.total_mem_gb || 0} GB`}>
                                        {systemOverview ? `${systemOverview.os} (${systemOverview.cpu_cores}核 / ${systemOverview.total_mem_gb}GB)` : 'Linux / AMD64'}
                                    </span>
                                </div>
                                <div className="dashboard-summary-item">
                                    <span className="summary-label">PostgreSQL 状态</span>
                                    <span className="summary-value" style={{display: 'flex', alignItems: 'center', gap: 6, color: (systemOverview?.pg_status === 'healthy' || systemOverview?.postgres?.status === 'healthy') ? successColor : '#ef4444'}}>
                                        <i className={`bi bi-${(systemOverview?.pg_status === 'healthy' || systemOverview?.postgres?.status === 'healthy') ? 'check-circle-fill' : 'exclamation-triangle-fill'}`} style={{fontSize: 13}}></i>
                                        {(systemOverview?.pg_status === 'healthy' || systemOverview?.postgres?.status === 'healthy') ? '运行正常' : '连接异常'}
                                    </span>
                                </div>
                                <div className="dashboard-summary-item">
                                    <span className="summary-label">Redis 状态</span>
                                    <span className="summary-value" style={{
                                        display: 'flex',
                                        alignItems: 'center',
                                        gap: 6,
                                        color: (systemOverview?.redis_status === 'healthy' || systemOverview?.redis?.status === 'healthy') 
                                            ? successColor 
                                            : ((systemOverview?.redis_status === 'unconfigured' || systemOverview?.redis?.status === 'unconfigured') ? 'var(--text-3)' : '#ef4444')
                                    }}>
                                        <i className={`bi bi-${(systemOverview?.redis_status === 'healthy' || systemOverview?.redis?.status === 'healthy') ? 'check-circle-fill' : ((systemOverview?.redis_status === 'unconfigured' || systemOverview?.redis?.status === 'unconfigured') ? 'dash-circle' : 'exclamation-triangle-fill')}`} style={{fontSize: 13}}></i>
                                        {(systemOverview?.redis_status === 'healthy' || systemOverview?.redis?.status === 'healthy') ? '运行正常' : ((systemOverview?.redis_status === 'unconfigured' || systemOverview?.redis?.status === 'unconfigured') ? '未配置' : '连接异常')}
                                    </span>
                                </div>
                            </div>
                        </div>
                    </div>
                </div>
            </div>
        </div>
    );
}
