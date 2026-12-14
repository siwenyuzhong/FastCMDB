import React, {useCallback, useEffect, useState} from 'react';
import {api, getStoredAuthToken} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {loadConfig, getCmdbApiBase} from '../config';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import ChangeContentList from '../components/ChangeContentList';

const SOURCE_LABEL = {
    manual: '手动操作',
    import: '批量导入',
    approval: '审批入库',
    auto_match: '自动匹配',
    relation_cascade: '关系级联',
    reference_cleanup: '引用清理',
    delete_all: '整模型删除',
    batch: '异步批量',
};

const ACTION_LABEL = {create: '创建', update: '更新', delete: '删除'};
const ACTION_COLOR = {create: '#16a34a', update: 'linear-gradient(135deg, #60a5fa, #3b82f6)', delete: '#ef4444'};

// 单个变更项的取值可能是几百个 IP 拼起来的超长字符串，自动表格布局会按 max-content 把「变更内容」
// 这一列拉到几千像素宽（其他列不换行就更挤），所以给内容一个上限宽度，小屏时按视口收窄。
const CHANGE_CONTENT_MAX_WIDTH = 'min(760px, 46vw)';

export default function InstanceChangeAudit() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [cmdbBase, setCmdbBase] = useState('');
    const [noPermission, setNoPermission] = useState(null);

    const [models, setModels] = useState([]);
    const [filters, setFilters] = useState({
        model_definition_id: '', source: '', action: '', days: '30', keyword: '', exclude_cascade: false,
    });
    const [applied, setApplied] = useState({...filters});
    const [items, setItems] = useState([]);
    const [total, setTotal] = useState(0);
    const [page, setPage] = useState(1);
    const [perPage, setPerPage] = useState(() => {
        const saved = Number(localStorage.getItem('changeAuditPerPage'));
        return [20, 50, 100, 200, 500].includes(saved) ? saved : 20;
    });
    const [loading, setLoading] = useState(false);
    const [selectedIds, setSelectedIds] = useState([]);
    const [deleting, setDeleting] = useState(false);
    // 与入库审批页一致：没有 instance-changes:delete 权限点时不渲染批量删除入口，避免点了才吃 403
    const [canBatchDelete, setCanBatchDelete] = useState(false);

    const setFilter = (key, val) => setFilters(prev => ({...prev, [key]: val}));

    useEffect(() => {
        loadConfig().then(() => {
            const base = getCmdbApiBase();
            setCmdbBase(base);
            const token = getStoredAuthToken();
            const headers = token ? {Authorization: `Bearer ${token}`} : {};
            (async () => {
                const res = await fetch(`${base}/api/check-permission?resource_type=instance-changes&resource_id=*&permission=instance-changes:read`, {headers});
                const data = await res.json();
                if (!data.allowed) { setNoPermission(true); return; }
                setNoPermission(false);
            })().catch(() => setNoPermission(true));
            api.listModels({per_page: 1000, page: 1})
                .then(r => setModels(r.items || r || []))
                .catch(() => setModels([]));
        });
    }, []);

    // 删除权限点探测：后端 main.go 用 WithPermission(..., "instance-changes:delete") 兜底，
    // 这里只是把入口提前收起来。权限点在 handlers_permissions.go 的 SeedDefaultPermissions 里注册，
    // 新增/调整权限点后需要后端重启一次才会写入 permissions 表。
    useEffect(() => {
        api.checkPermission('instance-changes', '*', 'instance-changes:delete')
            .then(r => setCanBatchDelete(!!(r && r.allowed)))
            .catch(() => setCanBatchDelete(false));
    }, []);

    const load = useCallback(async () => {
        if (noPermission) return;
        setLoading(true);
        try {
            const res = await api.listModelInstanceChanges({
                model_definition_id: applied.model_definition_id,
                source: applied.source,
                action: applied.action,
                days: parseInt(applied.days, 10) > 0 ? parseInt(applied.days, 10) : 0,
                keyword: applied.keyword,
                exclude_cascade: applied.exclude_cascade,
                page, per_page: perPage,
            });
            setItems(res.items || []);
            setTotal(res.total || 0);
            setSelectedIds([]);
        } catch (e) {
            console.error(e);
            setItems([]);
            setTotal(0);
        } finally {
            setLoading(false);
        }
    }, [noPermission, applied, page, perPage]);

    useEffect(() => { load(); }, [load]);

    const handleSearch = () => {
        setPage(1);
        setApplied({...filters});
    };
    const handleReset = () => {
        const empty = {model_definition_id: '', source: '', action: '', days: '30', keyword: '', exclude_cascade: false};
        setFilters(empty);
        setApplied(empty);
        setPage(1);
    };

    const allSelected = items.length > 0 && items.every(c => selectedIds.includes(c.id));
    const toggleSelectAll = () => {
        if (allSelected) setSelectedIds([]);
        else setSelectedIds(items.map(c => c.id));
    };
    const toggleSelect = (id) => {
        setSelectedIds(prev => prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]);
    };

    const handleBatchDelete = async () => {
        if (selectedIds.length === 0 || deleting) return;
        if (!window.confirm(`确定删除选中的 ${selectedIds.length} 条变更记录吗？此操作不可恢复。`)) return;
        setDeleting(true);
        try {
            await api.batchDeleteModelInstanceChanges(selectedIds);
            setSelectedIds([]);
            await load();
        } catch (e) {
            alert(`删除失败：${e.message || e}`);
        } finally {
            setDeleting(false);
        }
    };

    const handleLogout = async () => { await logout(); };

    const totalPages = Math.ceil(total / perPage) || 1;

    const styles = {
        select: {
            padding: '6px 10px', borderRadius: 6, border: '1px solid var(--border-2)',
            background: 'var(--surface-2)', color: 'var(--text)', fontSize: 13, height: 34,
        },
        input: {
            padding: '6px 10px', borderRadius: 6, border: '1px solid var(--border-2)',
            background: 'var(--surface-2)', color: 'var(--text)', fontSize: 13, height: 34,
        },
        btn: {
            padding: '6px 14px', borderRadius: 6, fontSize: 13, cursor: 'pointer',
            border: 'none', height: 34, transition: 'all 0.2s',
        },
        th: {
            textAlign: 'left', padding: '10px 12px', fontSize: 13, fontWeight: 600,
            color: 'var(--text-2)', borderBottom: '1px solid var(--border-2)', whiteSpace: 'nowrap',
        },
        td: {
            padding: '10px 12px', fontSize: 13, borderBottom: '1px solid var(--border-2)', verticalAlign: 'top',
        },
    };

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar title="变更审计" subtitle="变更审计" brandIcon="bi bi-clock-history"
                            theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={handleLogout}/>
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
                title="变更审计" subtitle="变更审计" brandIcon="bi bi-clock-history"
                message="您没有查看模型数据变更审计的权限，请联系管理员"
                returnPath="/platform-config"
                theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={handleLogout}
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar title="变更审计" subtitle="变更审计" brandIcon="bi bi-clock-history"
                        theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={handleLogout}/>
            <div className="app-content wrap-flat workflow-list-page task-page model-instance-page"
                 style={{display: 'flex', flexDirection: 'column', overflow: 'hidden'}}>
                <div style={{
                    background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12,
                    padding: '20px 24px 8px', flex: 1, minHeight: 0, overflow: 'hidden',
                    display: 'flex', flexDirection: 'column',
                }}>
                    {/* 筛选栏 */}
                    <div style={{display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 10, marginBottom: 12}}>
                        <select style={styles.select} value={filters.model_definition_id}
                                onChange={e => setFilter('model_definition_id', e.target.value)}>
                            <option value="">全部模型</option>
                            {models.map(m => <option key={m.id} value={m.id}>{m.name}</option>)}
                        </select>
                        <select style={styles.select} value={filters.action} onChange={e => setFilter('action', e.target.value)}>
                            <option value="">全部动作</option>
                            <option value="create">创建</option>
                            <option value="update">更新</option>
                            <option value="delete">删除</option>
                        </select>
                        <select style={styles.select} value={filters.source} onChange={e => setFilter('source', e.target.value)}>
                            <option value="">全部来源</option>
                            {Object.entries(SOURCE_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                        </select>
                        <select style={styles.select} value={filters.days} onChange={e => setFilter('days', e.target.value)}>
                            <option value="">全部时间</option>
                            <option value="1">最近 1 天</option>
                            <option value="7">最近 7 天</option>
                            <option value="30">最近 30 天</option>
                            <option value="90">最近 90 天</option>
                        </select>
                        <input style={{...styles.input, width: 180}} placeholder="搜索实例/模型/操作人"
                               value={filters.keyword} onChange={e => setFilter('keyword', e.target.value)}
                               onKeyDown={e => { if (e.key === 'Enter') handleSearch(); }}/>
                        <label style={{display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 13, color: 'var(--text-2)', cursor: 'pointer'}}>
                            <input type="checkbox" checked={filters.exclude_cascade}
                                   onChange={e => setFilter('exclude_cascade', e.target.checked)}/>
                            隐藏级联
                        </label>
                        <button className="btn" style={{...styles.btn, background: 'transparent', border: '1px solid var(--border-2)', color: 'var(--text)'}}
                                onClick={handleSearch}><i className="bi bi-search"/> 查询</button>
                        <button className="btn" style={{...styles.btn, background: 'transparent', border: '1px solid var(--border-2)', color: 'var(--text)'}}
                                onClick={handleReset}>重置</button>
                        {canBatchDelete && (
                        <button className="btn" style={{
                            padding: '4px 12px', fontSize: 12, height: 30, borderRadius: 6,
                            cursor: 'pointer', whiteSpace: 'nowrap',
                            background: 'transparent', border: '1px solid #ef4444', color: '#ef4444',
                            opacity: selectedIds.length === 0 ? 0.5 : 1, marginLeft: 'auto',
                        }}
                                onClick={handleBatchDelete} disabled={selectedIds.length === 0 || deleting}>
                            <i className="bi bi-trash"/> {deleting ? '删除中...' : `批量删除${selectedIds.length ? ` (${selectedIds.length})` : ''}`}
                        </button>
                        )}
                    </div>

                    {/* 列表 */}
                    <div style={{flex: 1, overflow: 'auto', minHeight: 0, border: '1px solid var(--border-2)', borderRadius: 8}}>
                        <table style={{width: '100%', borderCollapse: 'collapse'}}>
                            <thead>
                            <tr style={{position: 'sticky', top: 0, background: 'var(--surface-2)', zIndex: 1}}>
                                {canBatchDelete && (
                                <th style={{...styles.th, width: 36}}>
                                    <input type="checkbox" checked={allSelected} onChange={toggleSelectAll} disabled={loading || items.length === 0}/>
                                </th>
                                )}
                                <th style={styles.th}>时间</th>
                                <th style={styles.th}>动作</th>
                                <th style={styles.th}>模型</th>
                                <th style={styles.th}>实例</th>
                                <th style={styles.th}>操作人</th>
                                <th style={styles.th}>来源</th>
                                <th style={styles.th}>变更内容</th>
                            </tr>
                            </thead>
                            <tbody>
                            {loading ? (
                                <tr><td colSpan={canBatchDelete ? 8 : 7} style={{...styles.td, textAlign: 'center', padding: 30, color: 'var(--text-3)'}}>加载中...</td></tr>
                            ) : items.length === 0 ? (
                                <tr><td colSpan={canBatchDelete ? 8 : 7} style={{...styles.td, textAlign: 'center', padding: 30, color: 'var(--text-3)'}}>暂无变更记录</td></tr>
                            ) : items.map((c) => {
                                return (
                                    <tr key={c.id}>
                                        {canBatchDelete && (
                                        <td style={{...styles.td, width: 36}}>
                                            <input type="checkbox" checked={selectedIds.includes(c.id)} onChange={() => toggleSelect(c.id)}/>
                                        </td>
                                        )}
                                        <td style={{...styles.td, whiteSpace: 'nowrap', color: 'var(--text-2)'}}>{c.created_at}</td>
                                        <td style={{...styles.td, whiteSpace: 'nowrap'}}>
                                            <span style={{
                                                fontSize: 11, fontWeight: 600, color: '#fff', borderRadius: 4,
                                                padding: '1px 8px', background: ACTION_COLOR[c.action] || 'var(--text-3)',
                                                // 「变更内容」列很宽时会把本列挤窄，中文默认可以在字之间折行，
                                                // 「删除」「更新」会被拆成两行，这里强制不换行。
                                                display: 'inline-block', whiteSpace: 'nowrap',
                                            }}>{ACTION_LABEL[c.action] || c.action}</span>
                                        </td>
                                        <td style={{...styles.td, color: 'var(--text-2)'}}>{c.model_name || '—'}</td>
                                        <td style={styles.td} title={c.instance_id}>
                                            {c.instance_name || <span style={{color: 'var(--text-3)'}}>{(c.instance_id || '').slice(0, 8)}</span>}
                                        </td>
                                        <td style={{...styles.td, whiteSpace: 'nowrap'}}>{c.username || c.user_id || '系统'}</td>
                                        <td style={{...styles.td, whiteSpace: 'nowrap', color: 'var(--text-3)'}}>{SOURCE_LABEL[c.source] || c.source || '手动操作'}</td>
                                        <td style={{...styles.td, minWidth: 0}}>
                                            <ChangeContentList
                                                action={c.action}
                                                changes={c.changes}
                                                maxWidth={CHANGE_CONTENT_MAX_WIDTH}
                                            />
                                        </td>
                                    </tr>
                                );
                            })}
                            </tbody>
                        </table>
                    </div>

                    {/* 分页 */}
                    <div className="pagination idc-fixed-pagination">
                        <span className="pagination-info">共 {total} 条，第 {page}/{totalPages} 页</span>
                        <div className="pagination-size-group">
                            <span className="pagination-size-label">每页</span>
                            <select
                                className="pagination-size-select"
                                value={perPage}
                                onChange={e => {
                                    const v = Number(e.target.value);
                                    setPerPage(v);
                                    localStorage.setItem('changeAuditPerPage', String(v));
                                    setPage(1);
                                }}
                            >
                                {[20, 50, 100, 200, 500].map(s => <option key={s} value={s}>{s}</option>)}
                            </select>
                            <span className="pagination-size-label">条</span>
                        </div>
                        <button className="pagination-btn" disabled={page <= 1}
                                onClick={() => setPage(p => Math.max(1, p - 1))}>
                            <i className="bi bi-chevron-left"/> 上一页
                        </button>
                        <button className="pagination-btn" disabled={page >= totalPages}
                                onClick={() => setPage(p => Math.min(totalPages, p + 1))}>
                            下一页 <i className="bi bi-chevron-right"/>
                        </button>
                    </div>
                </div>
            </div>
        </div>
    );
}
