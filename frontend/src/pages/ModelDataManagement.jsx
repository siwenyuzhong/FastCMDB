import React, {useCallback, useEffect, useRef, useState} from 'react';
import {useNavigate} from 'react-router-dom';
import {api, getStoredAuthToken} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {loadConfig, getCmdbApiBase} from '../config';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';

const DELETE_ALL_JOBS_KEY = 'modelDataMgmtDeleteAllJobs';

export default function ModelDataManagement() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const [cmdbBase, setCmdbBase] = useState('');
    const [models, setModels] = useState([]);
    const [loading, setLoading] = useState(true);
    const [noPermission, setNoPermission] = useState(null);
    const [instanceCounts, setInstanceCounts] = useState({});
    const [deleteCounts, setDeleteCounts] = useState({});
    const [deleting, setDeleting] = useState({});
    const [canDelete, setCanDelete] = useState(false);
    const [currentPage, setCurrentPage] = useState(1);
    const [pageSize, setPageSize] = useState(() => {
        const saved = Number(localStorage.getItem('modelDataMgmtPageSize'));
        return [10, 20, 50, 100].includes(saved) ? saved : 10;
    });
    const [totalModels, setTotalModels] = useState(0);
    const [searchQuery, setSearchQuery] = useState('');
    const [toast, setToast] = useState(null);
    // 「全部删除」提交到服务端异步任务后，任务 id 存 localStorage：
    // 页面刷新/重新进入时据此继续轮询，按钮也继续显示「删除中」。
    const deleteJobMapRef = useRef({});
    const deletePollTimerRef = useRef(null);
    // refreshCounts 每次渲染都会重建，用 ref 取最新的那份，避免轮询定时器因此反复重建。
    const refreshCountsRef = useRef(null);

    const showToast = useCallback((msg, type = 'success') => {
        setToast({msg, type});
        setTimeout(() => setToast(null), type === 'error' ? 5000 : 3000);
    }, []);

    const readDeleteJobs = () => {
        try {
            return JSON.parse(localStorage.getItem(DELETE_ALL_JOBS_KEY) || '{}') || {};
        } catch {
            return {};
        }
    };

    const saveDeleteJobs = (map) => {
        deleteJobMapRef.current = map;
        try {
            if (Object.keys(map).length === 0) {
                localStorage.removeItem(DELETE_ALL_JOBS_KEY);
            } else {
                localStorage.setItem(DELETE_ALL_JOBS_KEY, JSON.stringify(map));
            }
        } catch { /* ignore */ }
        setDeleting(prev => {
            const next = {...prev};
            for (const k of Object.keys(map)) next[k] = true;
            return next;
        });
    };

    // 任务结束后放开按钮，同时压掉逐条删除的「删除中」标记。
    const clearDeleting = (modelID) => {
        setDeleting(prev => ({...prev, [modelID]: false}));
    };

    // 轮询所有未完成的「全部删除」任务，完成后逐个落地并刷新计数。
    const pollDeleteJobs = useCallback(async () => {
        const map = deleteJobMapRef.current;
        const entries = Object.entries(map);
        if (entries.length === 0) return;
        const next = {...map};
        let changed = false;
        for (const [modelID, job] of entries) {
            try {
                const status = await api.getAsyncJobStatus(job.job_id);
                if (status?.status === 'pending' || status?.status === 'processing') {
                    setDeleting(prev => ({...prev, [modelID]: true}));
                    continue;
                }
                delete next[modelID];
                changed = true;
                const succeeded = Number.isFinite(status?.success_count) ? status.success_count : (job.count || 0);
                const failed = Number.isFinite(status?.fail_count) ? status.fail_count : (status?.errors?.length || 0);
                const name = job.model_name || '模型';
                if (status?.status === 'failed') {
                    showToast(`「${name}」删除任务失败，已删除 ${succeeded} 条，请重试`, 'error');
                } else {
                    showToast(failed > 0
                        ? `「${name}」删除完成：成功 ${succeeded} 条，失败 ${failed} 条`
                        : `「${name}」删除完成：共删除 ${succeeded} 条`, failed > 0 ? 'error' : 'success');
                }
            } catch (err) {
                // 任务不存在（比如已被清理）时不再无限轮询，避免按钮永久卡在「删除中」。
                if (/不存在/.test(err?.message || '')) {
                    delete next[modelID];
                    changed = true;
                } else {
                    console.error(err);
                }
            }
        }
        if (changed) {
            saveDeleteJobs(next);
            refreshCountsRef.current?.();
        }
    }, [showToast]);

    useEffect(() => {
        const saved = readDeleteJobs();
        if (Object.keys(saved).length > 0) {
            saveDeleteJobs(saved);
            pollDeleteJobs();
        }
        deletePollTimerRef.current = setInterval(pollDeleteJobs, 2000);
        return () => {
            if (deletePollTimerRef.current) clearInterval(deletePollTimerRef.current);
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    useEffect(() => {
        loadConfig().then(() => {
            const base = getCmdbApiBase();
            setCmdbBase(base);
            const token = getStoredAuthToken();
            const headers = token ? {Authorization: `Bearer ${token}`} : {};
            (async () => {
                const readRes = await fetch(`${base}/api/check-permission?resource_type=model-instance&resource_id=*&permission=model-instance:read`, {headers});
                const readData = await readRes.json();
                if (!readData.allowed) {
                    setNoPermission(true);
                    return;
                }
                setNoPermission(false);
            })();
            fetch(`${base}/api/check-permission?resource_type=model-instance&resource_id=*&permission=model-instance:delete`, {headers})
                .then(r => r.json()).then(data => setCanDelete(data.allowed))
                .catch(() => setCanDelete(false));
        });
    }, []);

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {'Authorization': `Bearer ${t}`} : {};
    };

    const fetchModels = useCallback(async (page = currentPage, size = pageSize, search = searchQuery) => {
        if (!cmdbBase) return;
        setLoading(true);
        try {
            const result = await api.listModels({page, per_page: size, search});
            const data = result.items || result;
            const total = result.total || data.length;
            setModels(data);
            setTotalModels(total);
            await refreshCounts(data);
        } catch (err) {
            console.error('获取模型列表失败:', err);
        } finally {
            setLoading(false);
        }
    }, [cmdbBase, currentPage, pageSize, searchQuery]);

    const refreshCounts = async (modelList) => {
        const list = modelList || models;
        const counts = {};
        for (const m of list) {
            try {
                const resp = await api.listModelInstances({model_definition_id: m.id, per_page: 1});
                counts[m.id] = resp?.total || 0;
            } catch {
                counts[m.id] = 0;
            }
        }
        setInstanceCounts(counts);
    };
    refreshCountsRef.current = refreshCounts;

    useEffect(() => {
        if (cmdbBase) fetchModels(currentPage, pageSize, searchQuery);
    }, [cmdbBase, currentPage, pageSize, searchQuery]);

    const handleDeleteCount = async (modelId, modelName) => {
        if (!canDelete) {
            setNoPermission(true);
            return;
        }
        const count = parseInt(deleteCounts[modelId], 10);
        if (!count || count < 1) {
            showToast('请输入要删除的数量', 'error');
            return;
        }
        if (!confirm(`确定要删除「${modelName}」最新的 ${count} 条数据吗？`)) return;

        setDeleting(prev => ({...prev, [modelId]: true}));
        try {
            const resp = await api.listModelInstances({model_definition_id: modelId, per_page: count});
            const ids = (resp?.items || []).map(item => item.id);
            if (ids.length === 0) {
                showToast('没有可删除的数据', 'error');
                return;
            }
            const result = await api.batchDeleteModelInstances(ids);
            const jobID = result?.job_id;
            if (!jobID) return;
            setDeleting(prev => ({...prev, [modelId]: true}));
            showToast(`批量删除任务已提交：${ids.length} 条数据`);
            // 后台异步删除：轮询 job 状态，完成后再刷新计数；期间页面保持可操作。
            let timer = null;
            let elapsed = 0;
            timer = setInterval(async () => {
                elapsed += 2000;
                try {
                    const job = await api.getAsyncJobStatus(jobID);
                    if (job?.status === 'pending' || job?.status === 'processing') {
                        if (elapsed >= 10 * 60 * 1000) {
                            clearInterval(timer);
                            clearDeleting(modelId);
                            showToast('删除任务仍在后台执行，请稍后刷新查看结果', 'error');
                        }
                        return;
                    }
                    clearInterval(timer);
                    clearDeleting(modelId);
                    const succeeded = Number.isFinite(job?.success_count) ? job.success_count : ids.length;
                    const failed = Number.isFinite(job?.fail_count) ? job.fail_count : (job?.errors?.length || 0);
                    showToast(`删除完成：成功 ${succeeded} 条，失败 ${failed} 条`, failed > 0 ? 'error' : 'success');
                    refreshCounts();
                } catch (err) {
                    console.error(err);
                }
            }, 2000);
        } catch (err) {
            showToast('删除失败: ' + (err.message || err), 'error');
        } finally {
            clearDeleting(modelId);
        }
    };

    const handleDeleteAll = async (modelId, modelName) => {
        if (!canDelete) {
            setNoPermission(true);
            return;
        }
        if (!confirm(`确定要一键删除「${modelName}」的全部数据吗？此操作不可恢复！`)) return;

        // 后端只登记异步任务就返回，删除在服务端逐条执行：
        // 刷新/离开页面不会中断，页面只负责轮询进度。
        setDeleting(prev => ({...prev, [modelId]: true}));
        try {
            const result = await api.deleteAllModelInstances(modelId);
            const jobID = result?.job_id;
            if (!jobID) throw new Error(result?.message || '删除任务提交失败');
            const count = Number.isFinite(result?.total_count) ? result.total_count : 0;
            saveDeleteJobs({...deleteJobMapRef.current, [modelId]: {job_id: jobID, count, model_name: modelName}});
            showToast(result?.message || `「${modelName}」删除任务已提交，共 ${count} 条数据`);
            pollDeleteJobs();
        } catch (err) {
            clearDeleting(modelId);
            showToast('删除任务提交失败: ' + (err.message || err), 'error');
        }
    };

    const handleLogout = async () => {
        await logout();
    };

    const styles = {
        wrapper: {
            background: 'var(--surface)',
            border: '1px solid var(--border-2)',
            borderRadius: 12,
            padding: '28px 28px 8px 28px',
            flex: 1,
            minHeight: 0,
            overflow: 'hidden',
            display: 'flex',
            flexDirection: 'column',
        },
        tableWrapper: {
            flex: 1,
            overflowY: 'auto',
        },
        title: {
            fontSize: 18,
            fontWeight: 600,
            display: 'flex',
            alignItems: 'center',
            gap: 8,
            margin: 0,
        },
        table: {
            width: '100%',
            borderCollapse: 'collapse',
        },
        th: {
            textAlign: 'left',
            padding: '10px 12px',
            fontSize: 13,
            fontWeight: 600,
            color: 'var(--text-2)',
            borderBottom: '1px solid var(--border-2)',
        },
        td: {
            padding: '10px 12px',
            fontSize: 14,
            borderBottom: '1px solid var(--border-2)',
            verticalAlign: 'middle',
        },
        input: {
            width: 80,
            padding: '6px 10px',
            borderRadius: 6,
            border: '1px solid var(--border-2)',
            background: 'var(--surface-2)',
            color: 'var(--text)',
            fontSize: 14,
        },
        btn: {
            padding: '6px 14px',
            borderRadius: 6,
            fontSize: 13,
            cursor: 'pointer',
            border: 'none',
            transition: 'all 0.2s',
        },
        btnDanger: {
            background: '#ef4444',
            color: '#fff',
        },
        btnOutline: {
            background: 'transparent',
            border: '1px solid var(--border-2)',
            color: 'var(--text)',
        },
        loading: {
            padding: 40,
            textAlign: 'center',
            color: 'var(--text-3)',
        },
    };

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="模型数据管理"
                    subtitle="模型数据管理"
                    brandIcon="bi bi-database"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
            <div className="app-content wrap-flat workflow-list-page task-page model-instance-page">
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
                title="模型数据管理"
                subtitle="模型数据管理"
                brandIcon="bi bi-database"
                message="您没有访问模型数据管理的权限，请联系管理员"
                returnPath="/platform-config"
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
                title="模型数据管理"
                subtitle="模型数据管理"
                brandIcon="bi bi-database"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content wrap-flat workflow-list-page task-page model-instance-page" style={{display: 'flex', flexDirection: 'column', overflow: 'hidden'}}>
                <div style={styles.wrapper}>
                    <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 20}}>
                        <h3 style={{margin: 0, flexShrink: 0}}>
                            <i className="bi bi-database" style={{marginRight: 8}}/> 模型数据管理
                        </h3>
                        <div className="host-search-box" style={{height: 32, width: 180, padding: '0 10px'}}>
                            <span className="search-icon" style={{fontSize: 13, marginRight: 6}}>
                                <i className="bi bi-search"></i>
                            </span>
                            <input
                                type="text"
                                placeholder="搜索模型..."
                                value={searchQuery}
                                onChange={e => {
                                    setSearchQuery(e.target.value);
                                    setCurrentPage(1);
                                }}
                                className="host-search-input"
                                style={{padding: '4px 0', fontSize: 13}}
                            />
                        </div>
                    </div>
                    {loading ? (
                        <div style={styles.loading}>加载中...</div>
                    ) : models.length === 0 ? (
                        <div className="empty-state">
                            <div className="empty-icon"><i className="bi bi-database"/></div>
                            <p>{searchQuery ? '未匹配到模型' : '暂无模型'}</p>
                        </div>
                    ) : (
                        <>
                            <div style={{flex: 1, overflow: 'auto', minHeight: 0}}>
                                <div className="model-data-management-cards-grid" style={{
                                    gap: 16,
                                    padding: '4px 0',
                                }}>
                                {models.map((model) => (
                                <div key={model.id}
                                    onMouseEnter={e => { e.currentTarget.style.borderColor = 'rgb(59 130 246 / .5)'; e.currentTarget.style.transform = 'translateY(-2px)'; }}
                                    onMouseLeave={e => { e.currentTarget.style.borderColor = 'var(--border-2)'; e.currentTarget.style.transform = 'none'; }}
                                    style={{
                                    background: 'var(--surface-2)',
                                    border: '1px solid var(--border-2)',
                                    borderRadius: 10,
                                    padding: '16px 18px',
                                    display: 'flex',
                                    flexDirection: 'column',
                                    gap: 12,
                                    cursor: 'pointer',
                                    transition: 'all 0.2s',
                                }}>
                                    <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center'}}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap'}}>
                                            <strong style={{fontSize: 14}} title={model.name}>
                                                {model.name.length > 20 ? model.name.slice(0, 20) + '...' : model.name}
                                            </strong>
                                            <span style={{
                                                display: 'inline-flex',
                                                alignItems: 'center',
                                                gap: 4,
                                            }}>
                                                <span style={{
                                                    display: 'inline-block',
                                                    padding: '1px 8px',
                                                    borderRadius: 10,
                                                    background: 'rgba(239,68,68,0.15)',
                                                    color: '#ef4444',
                                                    fontSize: 12,
                                                    fontWeight: 600,
                                                }}>
                                                    {instanceCounts[model.id] ?? '...'}
                                                </span>
                                                <span style={{fontSize: 12, color: 'var(--text)'}}>条数据</span>
                                            </span>
                                        </div>
                                    </div>
                                    <div style={{fontSize: 12, color: 'var(--text-2)', lineHeight: 1.6}}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                            <i className="bi bi-box" style={{fontSize: 11, color: 'var(--text-3)'}}/>
                                            <span>模型ID: <span style={{background: 'transparent', color: '#FF8C00', padding: '1px 8px', borderRadius: 10, fontSize: 11, fontWeight: 600, border: '1px solid #FF8C00'}} title={model.model_id}>{model.model_id}</span></span>
                                        </div>
                                    </div>
                                    <div style={{display: 'flex', gap: 4, borderTop: '1px solid var(--border-2)', paddingTop: 10, marginTop: 'auto', flexWrap: 'wrap', alignItems: 'center'}}>
                                        <input
                                            type="number"
                                            min="0"
                                            max={instanceCounts[model.id] || 0}
                                            value={deleteCounts[model.id] || ''}
                                            onChange={e => setDeleteCounts(prev => ({...prev, [model.id]: e.target.value}))}
                                            placeholder="数量"
                                            style={{
                                                width: 60,
                                                padding: '4px 8px',
                                                borderRadius: 6,
                                                border: '1px solid var(--border-2)',
                                                background: 'var(--surface)',
                                                color: 'var(--text)',
                                                fontSize: 12,
                                            }}
                                        />
                                        <button className="btn"
                                            style={{
                                                fontSize: 12, padding: '4px 8px', background: 'transparent',
                                                minWidth: 0, whiteSpace: 'nowrap',
                                            }}
                                            onClick={() => handleDeleteCount(model.id, model.name)}
                                            disabled={deleting[model.id] || !canDelete}
                                        >
                                            {deleting[model.id] ? '删除中...' : '删除'}
                                        </button>
                                        <button className="btn"
                                            style={{
                                                fontSize: 12, padding: '4px 8px', background: 'transparent',
                                                minWidth: 0, overflow: 'hidden', whiteSpace: 'nowrap',
                                                color: '#ef4444',
                                                marginLeft: 'auto',
                                            }}
                                            onClick={() => handleDeleteAll(model.id, model.name)}
                                            disabled={deleting[model.id] || !canDelete || (instanceCounts[model.id] || 0) === 0}
                                        >
                                            <i className="bi bi-trash3"/>
                                            {deleting[model.id] ? '删除中...' : '全部'}
                                        </button>
                                    </div>
                                </div>
                            ))}
                                </div>
                            </div>
                            {/* 分页导航 */}
                            <div className="pagination host-fixed-pagination">
                                <span className="pagination-info">第 {currentPage}/{Math.ceil(totalModels / pageSize) || 1} 页，共 {totalModels} 条</span>
                                <select className="pagination-size-select"
                                        value={pageSize}
                                        onChange={(e) => {
                                            const v = Number(e.target.value);
                                            setPageSize(v);
                                            localStorage.setItem('modelDataMgmtPageSize', String(v));
                                            setCurrentPage(1);
                                        }}>
                                    <option value={10}>10 条</option>
                                    <option value={20}>20 条</option>
                                    <option value={50}>50 条</option>
                                    <option value={100}>100 条</option>
                                </select>
                                <div>
                                    <button className="btn-sm" disabled={currentPage <= 1}
                                            onClick={() => setCurrentPage(currentPage - 1)}>上一页
                                    </button>
                                    <button className="btn-sm" style={{marginLeft: 8}}
                                            disabled={currentPage >= Math.ceil(totalModels / pageSize)}
                                            onClick={() => setCurrentPage(currentPage + 1)}>下一页
                                    </button>
                                </div>
                            </div>
                        </>
                    )}
                </div>
            </div>
            {toast && (
                <div style={{
                    position: 'fixed',
                    top: 20,
                    left: '50%',
                    transform: 'translateX(-50%)',
                    zIndex: 9999,
                    padding: '10px 24px',
                    borderRadius: 8,
                    fontSize: 13,
                    fontWeight: 500,
                    color: '#fff',
                    background: toast.type === 'error' ? '#ef4444' : '#22c55e',
                    boxShadow: '0 4px 12px rgba(0,0,0,0.15)'
                }}>
                    {toast.type === 'error' ?
                        <i className="bi bi-exclamation-circle" style={{marginRight: 6}}/> :
                        <i className="bi bi-check-circle" style={{marginRight: 6}}/>}{toast.msg}
                </div>
            )}
        </div>
    );
}
