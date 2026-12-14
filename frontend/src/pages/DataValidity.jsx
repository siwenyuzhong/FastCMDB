import React, {useState, useEffect, useCallback, useMemo} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import {useToast} from '../components/Toast';

function RuleForm({rule, models, onSave, onCancel}) {
    const toast = useToast();
    const [name, setName] = useState(rule?.name || '');
    const [modelId, setModelId] = useState(rule?.model_id || '');
    const [modelName, setModelName] = useState(rule?.model_name || '');
    const [cronExpr, setCronExpr] = useState(rule?.cron_expr || '');
    const [expireDays, setExpireDays] = useState(String(rule?.validation_config?.days ?? 7));
    const [expireHours, setExpireHours] = useState(String(rule?.validation_config?.hours ?? 0));
    const [expireMinutes, setExpireMinutes] = useState(String(rule?.validation_config?.minutes ?? 0));
    const [shardId, setShardId] = useState(String(rule?.shard_id ?? 0));
    const cmdbBase = getCmdbApiBase();
    const token = getStoredAuthToken();
    const authHeaders = useMemo(() => token ? {Authorization: `Bearer ${token}`} : {}, [token]);

    const selectedModel = models.find(m => m.id === modelId || m.model_id === modelId);

    const handleSave = () => {
        if (!name.trim() || !modelId) return;
        const shardNum = shardId === '' ? 0 : Number(shardId);
        if (!Number.isInteger(shardNum) || shardNum < 0 || shardNum > 127) {
            toast.error('分片编号需为 0~127 之间的整数');
            return;
        }
        onSave({
            name: name.trim(),
            model_id: modelId,
            model_name: modelName || selectedModel?.name || '',
            check_field: 'updated_at',
            validation_type: 'recent',
            validation_config: {
                days: parseInt(expireDays) || 0,
                hours: parseInt(expireHours) || 0,
                minutes: parseInt(expireMinutes) || 0
            },
            cron_expr: cronExpr,
            shard_id: shardNum,
        });
    };

    return (
        <div style={{
            background: 'var(--surface-2)',
            border: '1px solid var(--border-2)',
            borderRadius: 10,
            padding: 24,
            marginBottom: 20,
        }}>
            <h4 style={{margin: '0 0 16px'}}>{rule ? '编辑规则' : '新建规则'}</h4>

            <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 16, marginBottom: 16}}>
                <div>
                    <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>规则名称<span style={{color: '#ef4444', marginLeft: 4}}>*</span></label>
                    <input value={name} onChange={e => setName(e.target.value)}
                           placeholder="例如：服务器数据有效性校验"
                           style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box'}}/>
                </div>
                <div>
                    <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>选择模型<span style={{color: '#ef4444', marginLeft: 4}}>*</span></label>
                    <select value={modelId} onChange={e => {
                        const m = models.find(mi => mi.id === e.target.value || mi.model_id === e.target.value);
                        setModelId(e.target.value);
                        setModelName(m?.name || '');
                    }}
                            style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box', lineHeight: '20px', appearance: 'none', WebkitAppearance: 'none'}}>
                        <option value="">-- 请选择模型 --</option>
                        {models.map(m => (
                            <option key={m.id || m.model_id} value={m.id || m.model_id}>
                                {m.name} ({m.model_id || m.id})
                            </option>
                        ))}
                    </select>
                </div>
            </div>

            <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 16, marginBottom: 16}}>
                <div>
                    <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>校验字段</label>
                    <div style={{padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface-3)', color: 'var(--text-2)', fontSize: 14, display: 'flex', alignItems: 'center', gap: 6}}>
                        <i className="bi bi-lock" style={{fontSize: 12}}/>
                        更新时间 (updated_at) — 系统固定字段
                    </div>
                </div>
                <div>
                    <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>数据过期时间（超过以下时间未更新视为无效）</label>
                    <div style={{display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap'}}>
                        <div>
                            <input type="number" value={expireDays} min={0} onChange={e => setExpireDays(e.target.value)}
                                   style={{width: 62, padding: '8px 10px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface)', color: 'var(--text)', fontSize: 14}}/>
                            <span style={{marginLeft: 2, fontSize: 13, color: 'var(--text-3)'}}>天</span>
                        </div>
                        <div>
                            <input type="number" value={expireHours} min={0} max={23} onChange={e => setExpireHours(e.target.value)}
                                   style={{width: 62, padding: '8px 10px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface)', color: 'var(--text)', fontSize: 14}}/>
                            <span style={{marginLeft: 2, fontSize: 13, color: 'var(--text-3)'}}>时</span>
                        </div>
                        <div>
                            <input type="number" value={expireMinutes} min={0} max={59} onChange={e => setExpireMinutes(e.target.value)}
                                   style={{width: 62, padding: '8px 10px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface)', color: 'var(--text)', fontSize: 14}}/>
                            <span style={{marginLeft: 2, fontSize: 13, color: 'var(--text-3)'}}>分</span>
                        </div>
                    </div>
                </div>
            </div>

            <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 16, marginBottom: 16}}>
                <div>
                    <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>Cron 表达式 (留空则不自动调度)</label>
                    <input value={cronExpr} onChange={e => setCronExpr(e.target.value)}
                           placeholder="例如：*/30 * * * * 或 0 9 * * 1-5"
                           style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box'}}/>
                </div>
                <div>
                    <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>分片编号（任务将分配到对应的服务器分片执行 (0~127)，多机部署时按 shard_id 分流）
                    </label>
                    <div style={{display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap'}}>
                        <input type="number" min={0} max={127} value={shardId} onChange={e => {
                               const raw = e.target.value;
                               setShardId(raw);
                               if (raw !== '') {
                                   const n = Number(raw);
                                   if (!Number.isInteger(n) || n < 0 || n > 127) toast.error('分片编号需为 0~127 之间的整数');
                               }
                           }}
                               style={{width: 100, padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface)', color: 'var(--text)', fontSize: 14}}/>
                    </div>
                </div>
            </div>

            <div style={{display: 'flex', gap: 8}}>
                <button className="btn btn-default" onClick={handleSave}>
                    <i className="bi bi-check-circle"/> 保存
                </button>
                <button className="btn" onClick={onCancel}>
                    <i className="bi bi-x-circle"/> 取消
                </button>
            </div>
        </div>
    );
}

function ResultsPanel({ruleId, cmdbBase, authHeaders}) {
    const [results, setResults] = useState([]);
    const [showModal, setShowModal] = useState(false);
    const [loading, setLoading] = useState(false);
    const [page, setPage] = useState(1);
    const [total, setTotal] = useState(0);
    const perPage = 10;

    const fetchResults = (p) => {
        setLoading(true);
        fetch(`${cmdbBase}/api/data-validity/results?rule_id=${ruleId}&page=${p}&per_page=${perPage}`, {headers: authHeaders})
            .then(r => r.json())
            .then(d => {
                setResults(d.items || []);
                setTotal(d.total || 0);
                setPage(p);
            })
            .catch(() => {
            })
            .finally(() => setLoading(false));
    };

    const openModal = () => {
        setShowModal(true);
        fetchResults(1);
    };

    const totalPages = Math.max(1, Math.ceil(total / perPage));

    return (
        <div style={{marginTop: 12}}>
            <button className="btn" onClick={openModal}
                    style={{fontSize: 13, display: 'flex', alignItems: 'center', gap: 4}}>
                <i className="bi bi-clock-history"/> 检查记录
            </button>

            {showModal && (
                <div className="modal-overlay" onClick={() => setShowModal(false)}>
                    <div className="modal-box" style={{maxWidth: 640}} onClick={e => e.stopPropagation()}>
                        <div className="modal-accent" style={{background: 'transparent'}}/>
                        <div className="modal-header">
                            <div className="modal-title-group">
                                <span className="modal-icon"><i className="bi bi-card-checklist"/></span>
                                <div>
                                    <h3 className="modal-title">检查记录</h3>
                                    <div className="modal-subtitle">共 {total} 条记录</div>
                                </div>
                            </div>
                            <button className="modal-close" onClick={() => setShowModal(false)}>✕</button>
                        </div>
                        <div className="modal-body" style={{maxHeight: '60vh', overflowY: 'auto'}}>
                            {loading ? (
                                <div style={{padding: 24, textAlign: 'center', color: 'var(--text-3)'}}>加载中...</div>
                            ) : results.length === 0 ? (
                                <div style={{
                                    padding: 24,
                                    textAlign: 'center',
                                    color: 'var(--text-3)'
                                }}>暂无检查记录</div>
                            ) : (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 6}}>
                                    {results.map(r => (
                                        <div key={r.id} style={{
                                            padding: '10px 14px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', fontSize: 13,
                                            display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                                        }}>
                                            <div>
                                                <span
                                                    style={{color: 'var(--text-3)'}}>{r.checked_at?.slice(0, 19)?.replace('T', ' ')}</span>
                                                <span style={{margin: '0 8px', color: 'var(--text-3)'}}>|</span>
                                                <span>共 {r.total_count} 条, </span>
                                                <span style={{color: '#22c55e'}}>有效 {r.valid_count}</span>
                                                <span style={{margin: '0 4px'}}>/</span>
                                                <span
                                                    style={{color: r.invalid_count > 0 ? '#ef4444' : 'var(--text-3)'}}>
                          无效 {r.invalid_count}
                        </span>
                                                <span style={{
                                                    marginLeft: 8,
                                                    color: 'var(--text-3)'
                                                }}>({r.duration_ms}ms)</span>
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            )}
                        </div>
                        {totalPages > 1 && (
                            <div style={{
                                display: 'flex', justifyContent: 'center', alignItems: 'center', gap: 12,
                                padding: '12px 24px', borderTop: '1px solid var(--border-2)',
                            }}>
                                <button className="btn" disabled={page <= 1} onClick={() => fetchResults(page - 1)}
                                        style={{fontSize: 13}}>
                                    <i className="bi bi-chevron-left"/> 上一页
                                </button>
                                <span style={{fontSize: 13, color: 'var(--text-3)'}}>{page} / {totalPages}</span>
                                <button className="btn" disabled={page >= totalPages}
                                        onClick={() => fetchResults(page + 1)}
                                        style={{fontSize: 13}}>
                                    下一页 <i className="bi bi-chevron-right"/>
                                </button>
                            </div>
                        )}
                    </div>
                </div>
            )}
        </div>
    );
}

export default function DataValidity() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const cmdbBase = getCmdbApiBase();
    const token = getStoredAuthToken();
    const authHeaders = useMemo(() => token ? {Authorization: `Bearer ${token}`} : {}, [token]);

    const [rules, setRules] = useState([]);
    const [models, setModels] = useState([]);
    const [loading, setLoading] = useState(true);
    const [showForm, setShowForm] = useState(false);
    const [editRule, setEditRule] = useState(null);
    const [noPermission, setNoPermission] = useState(null);
    const [triggering, setTriggering] = useState(null);
    const [runningChecks, setRunningChecks] = useState({});
    const [searchTerm, setSearchTerm] = useState('');
    const [listPage, setListPage] = useState(1);
    const [listPageSize, setListPageSize] = useState(() => {
        const saved = parseInt(localStorage.getItem('dataValidityPageSize'), 10);
        return [10, 20, 50, 100].includes(saved) ? saved : 10;
    });
    const [historyRuleId, setHistoryRuleId] = useState(null);
    const [historyResults, setHistoryResults] = useState([]);
    const [historyTotal, setHistoryTotal] = useState(0);
    const [historyLoading, setHistoryLoading] = useState(false);
    const [historyPage, setHistoryPage] = useState(1);
    const historyPerPage = 10;

    const [sidebarCollapsed, setSidebarCollapsed] = useState(() =>
        localStorage.getItem('sidebarCollapsed') === 'true' ||
        document.body.classList.contains('sidebar-collapsed') ||
        document.body.classList.contains('nav-launchpad'));
    useEffect(() => {
        const sync = () => setSidebarCollapsed(
            localStorage.getItem('sidebarCollapsed') === 'true' ||
            document.body.classList.contains('sidebar-collapsed') ||
            document.body.classList.contains('nav-launchpad'));
        sync();
        const observer = new MutationObserver(sync);
        observer.observe(document.body, {attributes: true, attributeFilter: ['class']});
        window.addEventListener('storage', sync);
        return () => {
            observer.disconnect();
            window.removeEventListener('storage', sync);
        };
    }, []);

    const fetchModels = useCallback(async () => {
        try {
            const resp = await fetch(`${cmdbBase}/api/model-instances/meta/model-definitions?per_page=999`, {headers: authHeaders});
            if (resp.ok) {
                const data = await resp.json();
                setModels(data.items || []);
            }
        } catch {
        }
    }, [cmdbBase, authHeaders]);

    const fetchRules = useCallback(async () => {
        try {
            const resp = await fetch(`${cmdbBase}/api/data-validity/rules?per_page=999`, {headers: authHeaders});
            if (resp.ok) {
                const data = await resp.json();
                setRules(data.items || []);
            }
        } catch (err) {
            console.error('获取规则失败:', err);
        } finally {
            setLoading(false);
        }
    }, [cmdbBase, authHeaders]);

    useEffect(() => {
        let cancelled = false;
        (async () => {
            try {
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=data-validity&resource_id=*&permission=data-validity:read`, {headers: authHeaders});
                if (res.ok) {
                    const data = await res.json();
                    if (!data.allowed) {
                        if (!cancelled) setNoPermission(true);
                        return;
                    }
                    if (!cancelled) setNoPermission(false);
                }
            } catch (_) {
                if (!cancelled) setNoPermission(true);
                return;
            }
            if (!cancelled) {
                fetchModels();
                fetchRules();
            }
        })();
        return () => {
            cancelled = true;
        };
    }, [cmdbBase, authHeaders, fetchModels, fetchRules]);

    const handleSave = async (ruleData) => {
        try {
            if (editRule) {
                const resp = await fetch(`${cmdbBase}/api/data-validity/rules/${editRule.id}`, {
                    method: 'PUT',
                    headers: {'Content-Type': 'application/json', ...authHeaders},
                    body: JSON.stringify(ruleData),
                });
                if (!resp.ok) {
                    const e = await resp.json();
                    alert(e.error || '更新失败');
                    return;
                }
            } else {
                const resp = await fetch(`${cmdbBase}/api/data-validity/rules`, {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json', ...authHeaders},
                    body: JSON.stringify(ruleData),
                });
                if (!resp.ok) {
                    const e = await resp.json();
                    alert(e.error || '创建失败');
                    return;
                }
            }
            setShowForm(false);
            setEditRule(null);
            fetchRules();
        } catch (err) {
            alert('保存失败: ' + err.message);
        }
    };

    const handleDelete = async (ruleId) => {
        if (!confirm('确定删除此规则？')) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/data-validity/rules/${ruleId}`, {
                method: 'DELETE', headers: authHeaders,
            });
            if (!resp.ok) {
                const e = await resp.json();
                alert(e.error || '删除失败');
                return;
            }
            fetchRules();
        } catch (err) {
            alert('删除失败: ' + err.message);
        }
    };

    const handleToggle = async (rule, enabled) => {
        const action = enabled ? '启用' : '停用';
        if (!window.confirm(`确认${action}时效规则「${rule?.name || rule?.id || ''}」吗？`)) return;
        try {
            await fetch(`${cmdbBase}/api/data-validity/rules/${rule.id}/toggle`, {
                method: 'PATCH',
                headers: {'Content-Type': 'application/json', ...authHeaders},
                body: JSON.stringify({enabled}),
            });
            fetchRules();
        } catch (err) {
            alert('操作失败: ' + err.message);
        }
    };

    const pollResult = useCallback(async (resultId, ruleId) => {
        const maxAttempts = 300;
        for (let i = 0; i < maxAttempts; i++) {
            await new Promise(r => setTimeout(r, 2000));
            try {
                const resp = await fetch(`${cmdbBase}/api/data-validity/result/${resultId}`, {headers: authHeaders});
                if (!resp.ok) break;
                const data = await resp.json();
                if (data.status !== 'running') {
                    setRunningChecks(prev => {
                        const next = {...prev};
                        delete next[ruleId];
                        return next;
                    });
                    setTriggering(null);
                    fetchRules();
                    return;
                }
            } catch {
                break;
            }
        }
        setRunningChecks(prev => {
            const next = {...prev};
            delete next[ruleId];
            return next;
        });
        setTriggering(null);
        fetchRules();
    }, [cmdbBase, authHeaders, fetchRules]);

    const handleTrigger = async (ruleId) => {
        if (!confirm('确定要执行此规则的检查吗？')) return;
        setTriggering(ruleId);
        try {
            const resp = await fetch(`${cmdbBase}/api/data-validity/rules/${ruleId}/trigger`, {
                method: 'POST', headers: authHeaders,
            });
            if (!resp.ok) {
                const e = await resp.json();
                alert(e.error || '触发失败');
                return;
            }
            const data = await resp.json();
            if (data.result_id) {
                setRunningChecks(prev => ({...prev, [ruleId]: data.result_id}));
                pollResult(data.result_id, ruleId);
            }
            fetchRules();
        } catch (err) {
            setTriggering(null);
            alert('触发失败: ' + err.message);
        }
    };

    const openHistory = async (ruleId, page = 1) => {
        setHistoryRuleId(ruleId);
        setHistoryPage(page);
        setHistoryLoading(true);
        try {
            const resp = await fetch(`${cmdbBase}/api/data-validity/results?rule_id=${ruleId}&page=${page}&per_page=${historyPerPage}`, {headers: authHeaders});
            if (resp.ok) {
                const data = await resp.json();
                setHistoryResults(data.items || []);
                setHistoryTotal(data.total || 0);
            }
        } catch {
        }
        setHistoryLoading(false);
    };

    // On page load, detect running checks from results
    useEffect(() => {
        if (rules.length === 0) return;
        const checkRunning = async () => {
            const newRunning = {};
            for (const rule of rules) {
                try {
                    const resp = await fetch(`${cmdbBase}/api/data-validity/results?rule_id=${rule.id}&per_page=1`, {headers: authHeaders});
                    if (!resp.ok) continue;
                    const data = await resp.json();
                    const latest = data.items?.[0];
                    if (latest && latest.status === 'running') {
                        newRunning[rule.id] = latest.id;
                        pollResult(latest.id, rule.id);
                    }
                } catch {
                }
            }
            setRunningChecks(newRunning);
        };
        checkRunning();
    }, [rules, cmdbBase, authHeaders, pollResult]);

    const handleLogout = async () => {
        await logout();
    };

    if (!user) return <div style={{padding: 40, textAlign: 'center', color: 'var(--text-3)'}}>请先登录</div>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="数据有效性"
                    subtitle="维护模型数据有效性"
                    brandIcon="bi bi-check2-square"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat workflow-list-page task-page model-instance-page"
                     style={{display: 'flex', flexDirection: 'column', overflow: 'hidden'}}>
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
                title="数据有效性"
                subtitle="维护模型数据有效性"
                brandIcon="bi bi-check2-square"
                message="您没有访问数据有效性维护的权限，请联系管理员"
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
                title="数据有效性"
                subtitle="维护模型数据有效性"
                brandIcon="bi bi-check2-square"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content wrap-flat workflow-list-page task-page model-instance-page"
                 style={{display: 'flex', flexDirection: 'column', overflow: 'hidden'}}>
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    padding: '28px 28px 8px 28px',
                    flex: 1,
                    minHeight: 0,
                    overflow: 'hidden',
                    display: 'flex',
                    flexDirection: 'column',
                }}>
                    <div style={{display: 'flex', alignItems: 'center', marginBottom: 20}}>
                        <h3 style={{margin: 0, flexShrink: 0}}>数据有效性规则</h3>
                        <div style={{flex: 1}}/>
                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                            <div className="form-group" style={{
                                position: 'relative',
                                margin: 0,
                                display: 'inline-flex',
                                flexDirection: 'row',
                                alignItems: 'center',
                                width: 240
                            }}>
                                <i className="bi bi-search" style={{
                                    position: 'absolute', left: 10, top: '50%', transform: 'translateY(-50%)',
                                    color: 'var(--text-2)', fontSize: 13, pointerEvents: 'none', zIndex: 1
                                }}/>
                                <input value={searchTerm} onChange={e => {
                                    setSearchTerm(e.target.value);
                                    setListPage(1);
                                }}
                                       placeholder="搜索规则名称..."
                                       style={{width: '100%', paddingLeft: 30, height: 34}}
                                />
                            </div>
                            <button className="idc-btn idc-btn-primary" onClick={() => {
                                setShowForm(true);
                                setEditRule(null);
                            }}>
                                <i className="bi bi-plus-circle"/> 新建规则
                            </button>
                            {showForm && (
                                <button className="idc-btn" onClick={() => {
                                    setShowForm(false);
                                    setEditRule(null);
                                }}>
                                    返回
                                </button>
                            )}
                        </div>
                    </div>

                    {showForm && (
                        <RuleForm
                            rule={editRule}
                            models={models}
                            onSave={handleSave}
                            onCancel={() => {
                                setShowForm(false);
                                setEditRule(null);
                            }}
                        />
                    )}

                    {loading ? (
                        <div style={{padding: 40, textAlign: 'center', color: 'var(--text-3)'}}>加载中...</div>
                    ) : rules.length === 0 ? (
                        !showForm && (
                        <div className="empty-state">
                            <div className="empty-icon">
                                <svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 32 32">
                                    <path d="M0 0h32v32H0z" fill="none" />
                                    <path fill="currentColor" d="m30 28.6l-2.8-2.8c.5-.8.8-1.8.8-2.8c0-2.8-2.2-5-5-5s-5 2.2-5 5s2.2 5 5 5c1 0 2-.3 2.8-.8l2.8 2.8zM20 23c0-1.7 1.3-3 3-3s3 1.3 3 3s-1.3 3-3 3s-3-1.3-3-3M8 16h10v2H8zm0-6h12v2H8z" />
                                    <path fill="currentColor" d="m14 27.7l-5.2-2.8C5.8 23.4 4 20.3 4 17V4h20v11h2V4c0-1.1-.9-2-2-2H4c-1.1 0-2 .9-2 2v13c0 4.1 2.2 7.8 5.8 9.7L14 30z" />
                                </svg>
                            </div>
                            <h3>暂无数据有效性规则</h3>
                            <p>点击上方按钮创建第一个数据有效性规则</p>
                        </div>
                        )
                    ) : showForm ? null : (() => {
                        const filtered = rules.filter(r => !searchTerm || r.name.toLowerCase().includes(searchTerm.toLowerCase()));
                        const listTotalPages = Math.max(1, Math.ceil(filtered.length / listPageSize));
                        const safeListPage = Math.min(listPage, listTotalPages);
                        const pagedRules = filtered.slice((safeListPage - 1) * listPageSize, safeListPage * listPageSize);
                        return (<>
                            <div style={{flex: 1, overflow: 'auto', minHeight: 0}}>
                                <div style={{
                                    display: 'grid',
                                    gridTemplateColumns: `repeat(${sidebarCollapsed ? 5 : 4}, 1fr)`,
                                    gap: 16,
                                    padding: '4px 0'
                                }}>
                                    {pagedRules.map(rule => (
                                        <div key={rule.id}
                                             onMouseEnter={e => {
                                                 e.currentTarget.style.borderColor = 'rgb(59 130 246 / .5)';
                                                 e.currentTarget.style.transform = 'translateY(-2px)';
                                             }}
                                             onMouseLeave={e => {
                                                 e.currentTarget.style.borderColor = 'var(--border-2)';
                                                 e.currentTarget.style.transform = 'none';
                                             }}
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
                                            <div style={{
                                                display: 'flex',
                                                justifyContent: 'space-between',
                                                alignItems: 'center'
                                            }}>
                                                <div style={{
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 6,
                                                    flexWrap: 'wrap'
                                                }}>
                                                    <strong style={{fontSize: 14}}>{rule.name}</strong>
                                                    <span style={{
                                                        fontSize: 11, padding: '2px 6px', borderRadius: 4,
                                                        background: rule.enabled ? 'rgba(134,239,172,0.2)' : 'rgba(239, 68, 68, 0.1)',
                                                        color: rule.enabled ? (theme === 'dark' ? 'rgb(134 239 172 / var(--tw-text-opacity, 1))' : 'rgb(21 128 61 / var(--tw-text-opacity, 1))') : '#ef4444',
                                                    }}>
                            {rule.enabled ? '已启用' : '已停用'}
                          </span>
                                                    {(runningChecks[rule.id] || rule.last_status === 'running') && (
                                                        <span style={{
                                                            fontSize: 11, padding: '2px 6px', borderRadius: 4,
                                                             background: '#fef9c3', color: '#d97706',
                                                        }}>
                              <i className="bi bi-arrow-repeat spin"/> 检查中
                            </span>
                                                    )}
                                                    {rule.last_run_at && rule.last_status !== 'running' && (
                                                        <span style={{
                                                            fontSize: 11, padding: '2px 6px', borderRadius: 4,
                                                            background: rule.last_status === 'completed' ? 'rgba(134,239,172,0.2)' : '#fef2f2',
                                                            color: rule.last_status === 'completed' ? (theme === 'dark' ? 'rgb(134 239 172 / var(--tw-text-opacity, 1))' : 'rgb(21 128 61 / var(--tw-text-opacity, 1))') : '#ef4444',
                                                        }}>
                              {rule.last_status === 'completed' ? '上次成功' : '上次失败'}
                            </span>
                                                    )}
                                                    <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                        <span style={{
                                                            background: 'transparent',
                                                            color: '#FF8C00',
                                                            padding: '1px 8px',
                                                            borderRadius: 10,
                                                            fontSize: 10,
                                                            fontWeight: 600,
                                                            border: '1px solid #FF8C00'
                                                        }}>{rule.model_name || rule.model_id}</span>
                                                    </div>
                                                </div>
                                            </div>

                                            <div style={{fontSize: 12, color: 'var(--text-2)', lineHeight: 1.6}}>
                                                <div style={{
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 6,
                                                    color: 'var(--text-3)',
                                                    flexWrap: 'wrap'
                                                }}>
                                                    <i className="bi bi-clock" style={{fontSize: 11}}/>
                                                    <span style={{whiteSpace: 'nowrap', flex: '1 1 auto'}}>过期: {rule.validation_config?.days || 0}天{rule.validation_config?.hours || 0}小时{rule.validation_config?.minutes || 0}分钟</span>
                                                    {rule.cron_expr && (
                                                        <span style={{whiteSpace: 'nowrap'}}>
                               <code style={{
                                   background: 'var(--surface-3)',
                                   padding: '1px 4px',
                                   borderRadius: 3,
                                   fontSize: 11,
                                   whiteSpace: 'nowrap'
                               }}>{rule.cron_expr}</code>
                             </span>
                                                    )}
                                                </div>
                                                {rule.last_run_at && (
                                                    <div style={{
                                                        display: 'flex',
                                                        alignItems: 'center',
                                                        gap: 6,
                                                        color: 'var(--text-3)',
                                                        marginTop: 2
                                                    }}>
                                                        <i className="bi bi-calendar3" style={{fontSize: 11}}/>
                                                        <span style={{whiteSpace: 'nowrap'}}>{rule.last_run_at?.slice(0, 19)?.replace('T', ' ')}</span>
                                                    </div>
                                                )}
                                            </div>

                                             {/* 操作按钮区：单行 7 等分栅格
                                                 主操作（执行 / 启用·停用）各占 2 份，工具操作（检查记录 / 编辑 / 删除）各占 1 份；
                                                 所有按钮共用同一栅格单位，宽度规整、单行排列，按钮文字完整显示 */}
                                             <div style={{
                                                 display: 'grid',
                                                 gridTemplateColumns: 'repeat(7, minmax(0, 1fr))',
                                                 gap: 4,
                                                 borderTop: '1px solid var(--border-2)',
                                                 paddingTop: 10,
                                                 marginTop: 'auto'
                                             }}>
                                                 <button className="btn" onClick={() => handleTrigger(rule.id)}
                                                         disabled={triggering === rule.id || runningChecks[rule.id]}
                                                         title={(triggering === rule.id || runningChecks[rule.id]) ? '执行中...' : '立即执行'}
                                                         style={{
                                                             fontSize: 12,
                                                             padding: '4px 4px',
                                                             background: 'transparent',
                                                             gap: 3,
                                                             gridColumn: 'span 2',
                                                             width: '100%',
                                                             minWidth: 0,
                                                             justifyContent: 'center',
                                                             whiteSpace: 'nowrap',
                                                             color: (triggering === rule.id || runningChecks[rule.id]) ? 'rgb(217, 119, 6)' : 'var(--text)',
                                                             opacity: (triggering === rule.id || runningChecks[rule.id]) ? 1 : undefined
                                                         }}>
                                                     {(triggering === rule.id || runningChecks[rule.id]) ? (
                                                         <><i className="bi bi-arrow-repeat spin" style={{flexShrink: 0, fontSize: 11}}/>执行</>
                                                     ) : (
                                                         <><i className="bi bi-play-fill" style={{flexShrink: 0, fontSize: 11, color: 'rgb(34, 197, 94)'}}/>执行</>
                                                     )}
                                                 </button>

                                                 <button className="btn"
                                                         onClick={() => handleToggle(rule, !rule.enabled)}
                                                         title={rule.enabled ? '停用规则' : '启用规则'}
                                                         style={{
                                                             fontSize: 12,
                                                             padding: '4px 4px',
                                                             background: 'transparent',
                                                             gap: 3,
                                                             gridColumn: 'span 2',
                                                             width: '100%',
                                                             minWidth: 0,
                                                             justifyContent: 'center',
                                                             whiteSpace: 'nowrap',
                                                             color: rule.enabled ? 'rgb(34, 197, 94)' : 'var(--text)'
                                                         }}>
                                                     <i className={`bi bi-toggle-${rule.enabled ? 'on' : 'off'}`} style={{flexShrink: 0, fontSize: 11}}/>
                                                     {rule.enabled ? '停用' : '启用'}
                                                 </button>

                                                 <button className="btn" onClick={() => openHistory(rule.id)}
                                                         title="检查记录"
                                                         style={{
                                                             fontSize: 12,
                                                             padding: '4px 4px',
                                                             background: 'transparent',
                                                             width: '100%',
                                                             minWidth: 0,
                                                             justifyContent: 'center'
                                                         }}>
                                                     <i className="bi bi-clock-history"/>
                                                 </button>

                                                 <button className="btn" onClick={() => {
                                                     setEditRule(rule);
                                                     setShowForm(true);
                                                 }}
                                                         title="编辑规则"
                                                         style={{
                                                             fontSize: 12,
                                                             padding: '4px 4px',
                                                             background: 'transparent',
                                                             width: '100%',
                                                             minWidth: 0,
                                                             justifyContent: 'center'
                                                         }}>
                                                     <i className="bi bi-pencil"/>
                                                 </button>

                                                 <button className="btn" onClick={() => handleDelete(rule.id)}
                                                         title="删除规则"
                                                         style={{
                                                             fontSize: 12,
                                                             padding: '4px 4px',
                                                             background: 'transparent',
                                                             width: '100%',
                                                             minWidth: 0,
                                                             justifyContent: 'center',
                                                             color: '#ef4444'
                                                         }}>
                                                     <i className="bi bi-trash"/>
                                                 </button>
                                             </div>
                                        </div>
                                    ))}
                                </div>
                            </div>
                            {filtered.length > 0 && (
                                <div className="pagination host-fixed-pagination" style={{flexShrink: 0}}>
                                    <span
                                        className="pagination-info">第 {safeListPage}/{listTotalPages} 页，共 {filtered.length} 条</span>
                                    <select className="pagination-size-select" value={listPageSize}
                                            onChange={e => {
                                                const size = Number(e.target.value);
                                                setListPageSize(size);
                                                setListPage(1);
                                                localStorage.setItem('dataValidityPageSize', String(size));
                                            }}>
                                        <option value="10">10 条</option>
                                        <option value="20">20 条</option>
                                        <option value="50">50 条</option>
                                        <option value="100">100 条</option>
                                    </select>
                                    <div>
                                        <button className="btn-sm" disabled={safeListPage <= 1}
                                                onClick={() => setListPage(p => p - 1)}>上一页
                                        </button>
                                        <button className="btn-sm" style={{marginLeft: 8}}
                                                disabled={safeListPage >= listTotalPages}
                                                onClick={() => setListPage(p => p + 1)}>下一页
                                        </button>
                                    </div>
                                </div>
                            )}
                        </>);
                    })()}
                </div>
            </div>

            {historyRuleId && (
                <div className="modal-overlay" onClick={() => setHistoryRuleId(null)}>
                    <div className="modal-box" style={{maxWidth: 900}} onClick={e => e.stopPropagation()}>
                        <div className="modal-accent" style={{background: 'transparent'}}/>
                        <div className="modal-header">
                            <div className="modal-title-group">
                                <span className="modal-icon"><i className="bi bi-card-checklist"/></span>
                                <div>
                                    <h3 className="modal-title">检查记录</h3>
                                    <div className="modal-subtitle">共 {historyTotal} 条记录</div>
                                </div>
                            </div>
                            <button className="modal-close" onClick={() => setHistoryRuleId(null)}>✕</button>
                        </div>
                        <div className="modal-body" style={{maxHeight: '60vh', overflowY: 'auto'}}>
                            {historyLoading ? (
                                <div style={{padding: 24, textAlign: 'center', color: 'var(--text-3)'}}>加载中...</div>
                            ) : historyResults.length === 0 ? (
                                <div style={{
                                    padding: 24,
                                    textAlign: 'center',
                                    color: 'var(--text-3)'
                                }}>暂无检查记录</div>
                            ) : (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 6}}>
                                    {historyResults.map(r => (
                                        <div key={r.id} style={{
                                            padding: '10px 14px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', fontSize: 13,
                                            display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                                        }}>
                                            <div>
                                                <span
                                                    style={{color: 'var(--text-3)'}}>{r.checked_at?.slice(0, 19)?.replace('T', ' ')}</span>
                                                <span style={{margin: '0 8px', color: 'var(--text-3)'}}>|</span>
                                                <span>共 {r.total_count} 条, </span>
                                                <span style={{color: '#22c55e'}}>有效 {r.valid_count}</span>
                                                <span style={{margin: '0 4px'}}>/</span>
                                                <span
                                                    style={{color: r.invalid_count > 0 ? '#ef4444' : 'var(--text-3)'}}>
                          无效 {r.invalid_count}
                        </span>
                                                <span style={{
                                                    marginLeft: 8,
                                                    color: 'var(--text-3)'
                                                }}>({r.duration_ms}ms)</span>
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            )}
                        </div>
                        <div className="modal-footer" style={{justifyContent: 'space-between'}}>
                            <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                <span className="pagination-info">
                  第 {historyPage}/{Math.max(1, Math.ceil(historyTotal / historyPerPage))} 页，共 {historyTotal} 条
                </span>
                                <select value={historyPerPage}
                                        onChange={e => openHistory(historyRuleId, 1)} style={{
                                    padding: '4px 8px',
                                    borderRadius: 4,
                                    border: '1px solid var(--border-2)',
                                    background: 'var(--surface)',
                                    color: 'var(--text)',
                                    fontSize: 13
                                }}>
                                    <option value="10">10 条</option>
                                    <option value="20">20 条</option>
                                    <option value="50">50 条</option>
                                </select>
                            </div>
                            <div style={{display: 'flex', gap: 8}}>
                                <button className="btn-sm" disabled={historyPage <= 1}
                                        onClick={() => openHistory(historyRuleId, historyPage - 1)}>上一页
                                </button>
                                <button className="btn-sm"
                                        disabled={historyPage >= Math.max(1, Math.ceil(historyTotal / historyPerPage))}
                                        onClick={() => openHistory(historyRuleId, historyPage + 1)}>下一页
                                </button>
                                <button className="btn" onClick={() => setHistoryRuleId(null)}
                                        style={{marginLeft: 8}}>关闭
                                </button>
                            </div>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
