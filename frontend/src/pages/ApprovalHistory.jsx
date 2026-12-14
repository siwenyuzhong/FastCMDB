import React, {useCallback, useEffect, useState} from 'react';
import {useNavigate} from 'react-router-dom';
import {api} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';

function formatDateTime(value) {
    if (!value) return '—';
    const s = String(value).includes('T') ? String(value) : String(value).replace(' ', 'T');
    const d = new Date(s);
    if (isNaN(d.getTime())) return String(value);
    return `${d.getFullYear()}-${String(d.getMonth()+1).padStart(2,'0')}-${String(d.getDate()).padStart(2,'0')} ${String(d.getHours()).padStart(2,'0')}:${String(d.getMinutes()).padStart(2,'0')}:${String(d.getSeconds()).padStart(2,'0')}`;
}

const STATUS_MAP_LIGHT = {
    pending: {label: '待审批', color: '#b45309', bg: '#fef3c7'},
    approved: {label: '已通过', color: '#047857', bg: '#d1fae5'},
    rejected: {label: '已拒绝', color: '#dc2626', bg: '#fee2e2'},
};

const STATUS_MAP_DARK = {
    pending: {label: '待审批', color: '#fbbf24', bg: 'rgba(251,191,36,0.15)'},
    approved: {label: '已通过', color: '#34d399', bg: 'rgba(52,211,153,0.15)'},
    rejected: {label: '已拒绝', color: '#f87171', bg: 'rgba(248,113,113,0.15)'},
};

export default function ApprovalHistory() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [approvals, setApprovals] = useState([]);
    const [loading, setLoading] = useState(false);
    const [statusFilter, setStatusFilter] = useState('');
    const [page, setPage] = useState(1);
    const [total, setTotal] = useState(0);
    const [editingApproval, setEditingApproval] = useState(null);
    const [approvalEditData, setApprovalEditData] = useState('');
    const [viewingData, setViewingData] = useState(null);
    const [pageSize, setPageSize] = useState(() => {
        const saved = Number(localStorage.getItem('approvalHistoryPageSize'));
        return [5, 10, 20, 50, 100].includes(saved) ? saved : 20;
    });
    const [models, setModels] = useState([]);
    const [selectedModelId, setSelectedModelId] = useState('');
    const [modelSearchOpen, setModelSearchOpen] = useState(false);
    const [modelSearchKeyword, setModelSearchKeyword] = useState('');
    const modelSelectRef = React.useRef(null);
    const [noPermission, setNoPermission] = useState(null);
    const [selectedIds, setSelectedIds] = useState([]);
    const [deleting, setDeleting] = useState(false);
    const [canBatchDelete, setCanBatchDelete] = useState(false);

    useEffect(() => {
        const handleClickOutside = (e) => {
            if (modelSelectRef.current && !modelSelectRef.current.contains(e.target)) {
                setModelSearchOpen(false);
            }
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, []);

    const handleLogout = useCallback(() => { logout(); }, [logout]);

    useEffect(() => {
        api.listModels({per_page: 10000}).then(r => setModels(r.items || [])).catch(() => {});
    }, []);

    const loadData = useCallback(async (p = 1, status = '', size = pageSize, modelId = selectedModelId) => {
        setLoading(true);
        try {
            const params = {page: p, per_page: size};
            if (status) params.status = status;
            if (modelId) params.model_definition_id = modelId;
            const result = await api.listApprovals(params);
            setNoPermission(false);
            setApprovals(result.items || []);
            setSelectedIds([]);
            setTotal(result.total || 0);
            setPage(p);
        } catch (error) {
            console.error(error);
            if (error?.response?.status === 403 || (error.message && error.message.includes('无权限'))) {
                setNoPermission(true);
            } else {
                alert(error.message || '加载审批记录失败');
            }
        } finally {
            setLoading(false);
        }
    }, [pageSize, selectedModelId]);

    useEffect(() => {
        loadData(1, statusFilter);
    }, [statusFilter, loadData]);

    // 没有删除权限时不展示批量删除入口，避免点了才报错
    useEffect(() => {
        api.checkPermission('approval', '*', 'approval:delete')
            .then(r => setCanBatchDelete(!!(r && r.allowed)))
            .catch(() => setCanBatchDelete(false));
    }, []);

    const allSelected = approvals.length > 0 && approvals.every(a => selectedIds.includes(a.id));
    const toggleSelectAll = () => {
        setSelectedIds(allSelected ? [] : approvals.map(a => a.id));
    };
    const toggleSelect = (id) => {
        setSelectedIds(prev => prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]);
    };

    const handleBatchDelete = async () => {
        if (selectedIds.length === 0 || deleting) return;
        if (!window.confirm(`确定删除选中的 ${selectedIds.length} 条审批记录吗？此操作不可恢复。`)) return;
        setDeleting(true);
        try {
            await api.batchDeleteApprovals(selectedIds);
            setSelectedIds([]);
            await loadData(page, statusFilter, pageSize);
        } catch (error) {
            alert(`删除失败：${error.message || error}`);
        } finally {
            setDeleting(false);
        }
    };

    const handleApprove = async (approvalId) => {
        if (!window.confirm('确定审批通过？数据将直接入库。')) return;
        try {
            await api.approveInstance(approvalId);
            loadData(page, statusFilter, pageSize);
        } catch (error) {
            alert(error.message || '审批失败');
        }
    };

    const handleRejectApproval = async (approvalId) => {
        if (!window.confirm('确定拒绝此条数据？')) return;
        try {
            await api.updateApproval(approvalId, {data: {}, status: 'rejected'});
            loadData(page, statusFilter, pageSize);
        } catch (error) {
            alert(error.message || '操作失败');
        }
    };

    const handleEditApproval = async (approval) => {
        setEditingApproval(approval);
        try {
            const data = typeof approval.data === 'string' ? JSON.parse(approval.data) : approval.data;
            setApprovalEditData(JSON.stringify(data, null, 2));
        } catch {
            setApprovalEditData('{}');
        }
    };

    const handleSaveApprovalEdit = async () => {
        if (!editingApproval) return;
        try {
            const data = JSON.parse(approvalEditData);
            await api.updateApproval(editingApproval.id, {data});
            alert('保存成功');
            setEditingApproval(null);
            loadData(page, statusFilter, pageSize);
        } catch (error) {
            alert(error.message || '保存失败');
        }
    };

    const statusMap = theme === 'dark' ? STATUS_MAP_DARK : STATUS_MAP_LIGHT;
    const totalPages = Math.max(1, Math.ceil(total / pageSize));

    if (noPermission) {
        return (
            <NoPermissionPage
                title="入库审批"
                subtitle="查看审批记录"
                brandIcon="bi bi-clipboard-check"
                featureName="入库审批"
                message="您没有访问入库审批的权限，请联系管理员"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
        );
    }

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="入库审批记录"
                    subtitle="查看审批数据"
                    brandIcon="bi bi-clipboard-check"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat">
                    <div className="loading-container">
                        <div className="loading-spinner"></div>
                        <p>加载中...</p>
                    </div>
                </div>
            </div>
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="入库审批记录"
                subtitle="查看审批数据"
                brandIcon="bi bi-clipboard-check"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content wrap-flat" style={{overflow: 'hidden'}}>
                <div style={{background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12, overflow: 'hidden', display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0}}>
                    <div style={{flexShrink: 0, display: 'flex', alignItems: 'center', padding: '10px 20px', gap: 16, borderBottom: '1px solid var(--border-2)'}}>
                        <h2 style={{margin: 0, fontSize: 15, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8}}>
                            <i className="bi bi-clipboard-check"></i> 入库审批记录
                        </h2>
                        <div style={{flex: 1}}></div>
                        <div ref={modelSelectRef} style={{position: 'relative'}}>
                            <div
                                onClick={() => setModelSearchOpen(prev => !prev)}
                                style={{
                                    padding: '4px 10px',
                                    fontSize: 12,
                                    height: 28,
                                    minWidth: 120,
                                    maxWidth: 180,
                                    border: '1px solid var(--border-2)',
                                    borderRadius: 6,
                                    background: 'var(--surface-2)',
                                    color: 'var(--text)',
                                    display: 'flex',
                                    alignItems: 'center',
                                    justifyContent: 'space-between',
                                    cursor: 'pointer',
                                    userSelect: 'none',
                                    boxSizing: 'border-box',
                                    gap: 6
                                }}
                            >
                                <span style={{overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                    {selectedModelId ? (models.find(m => m.id === selectedModelId)?.name || '未知模型') : '全部模型'}
                                </span>
                                <i className={`bi bi-chevron-${modelSearchOpen ? 'up' : 'down'}`} style={{fontSize: 10, color: 'var(--text-3)'}}/>
                            </div>
                            {modelSearchOpen && (
                                <div style={{
                                    position: 'absolute',
                                    top: '100%',
                                    left: 0,
                                    marginTop: 4,
                                    width: 240,
                                    background: 'var(--surface)',
                                    border: '1px solid var(--border-2)',
                                    borderRadius: 8,
                                    boxShadow: '0 10px 28px rgba(0,0,0,0.18)',
                                    zIndex: 1000,
                                    padding: 8,
                                    display: 'flex',
                                    flexDirection: 'column',
                                    gap: 8
                                }}>
                                    <div style={{position: 'relative', display: 'flex', alignItems: 'center'}}>
                                        <i className="bi bi-search" style={{position: 'absolute', left: 8, fontSize: 11, color: 'var(--text-3)'}}/>
                                        <input
                                            type="text"
                                            autoFocus
                                            placeholder="搜索模型..."
                                            value={modelSearchKeyword}
                                            onChange={e => setModelSearchKeyword(e.target.value)}
                                            style={{
                                                width: '100%',
                                                padding: '6px 8px 6px 26px',
                                                fontSize: 12,
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 6,
                                                background: 'var(--surface-2)',
                                                color: 'var(--text)',
                                                outline: 'none',
                                                boxSizing: 'border-box'
                                            }}
                                        />
                                    </div>
                                    <div style={{maxHeight: 240, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 4, paddingRight: 2}}>
                                        <div
                                            onClick={() => {
                                                setSelectedModelId('');
                                                setModelSearchOpen(false);
                                                setModelSearchKeyword('');
                                                setPage(1);
                                            }}
                                            style={{
                                                padding: '7px 10px',
                                                fontSize: 12,
                                                borderRadius: 6,
                                                cursor: 'pointer',
                                                color: !selectedModelId ? 'var(--primary)' : 'var(--text)',
                                                background: !selectedModelId ? 'rgba(59, 130, 246, 0.1)' : 'transparent',
                                                fontWeight: !selectedModelId ? 600 : 400,
                                                display: 'flex',
                                                alignItems: 'center',
                                                justifyContent: 'space-between',
                                                transition: 'background 0.15s'
                                            }}
                                            onMouseEnter={e => { if (selectedModelId) e.currentTarget.style.background = 'var(--surface-2)'; }}
                                            onMouseLeave={e => { if (selectedModelId) e.currentTarget.style.background = 'transparent'; }}
                                        >
                                            <span>全部模型</span>
                                            {!selectedModelId && <i className="bi bi-check2" style={{color: 'var(--primary)'}}/>}
                                        </div>
                                        {models
                                            .filter(m => (m.name || '').toLowerCase().includes(modelSearchKeyword.toLowerCase()) || (m.key || '').toLowerCase().includes(modelSearchKeyword.toLowerCase()))
                                            .map(m => {
                                                const isSelected = selectedModelId === m.id;
                                                return (
                                                    <div
                                                        key={m.id}
                                                        onClick={() => {
                                                            setSelectedModelId(m.id);
                                                            setModelSearchOpen(false);
                                                            setModelSearchKeyword('');
                                                            setPage(1);
                                                        }}
                                                        style={{
                                                            padding: '7px 10px',
                                                            fontSize: 12,
                                                            borderRadius: 6,
                                                            cursor: 'pointer',
                                                            color: isSelected ? 'var(--primary)' : 'var(--text)',
                                                            background: isSelected ? 'rgba(59, 130, 246, 0.1)' : 'transparent',
                                                            fontWeight: isSelected ? 600 : 400,
                                                            display: 'flex',
                                                            alignItems: 'center',
                                                            justifyContent: 'space-between',
                                                            transition: 'background 0.15s'
                                                        }}
                                                        onMouseEnter={e => { if (!isSelected) e.currentTarget.style.background = 'var(--surface-2)'; }}
                                                        onMouseLeave={e => { if (!isSelected) e.currentTarget.style.background = 'transparent'; }}
                                                        title={m.name}
                                                    >
                                                        <span style={{overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                                            {m.name}
                                                        </span>
                                                        {isSelected && <i className="bi bi-check2" style={{color: 'var(--primary)', flexShrink: 0, marginLeft: 6}}/>}
                                                    </div>
                                                );
                                            })}
                                    </div>
                                </div>
                            )}
                        </div>
                        <span style={{fontSize: 12, color: 'var(--text-3)'}}>共 {total} 条</span>
                        <select
                            value={statusFilter}
                            onChange={e => { setStatusFilter(e.target.value); setPage(1); }}
                            style={{padding: '4px 10px', fontSize: 12, height: 28, border: '1px solid var(--border-2)', borderRadius: 6, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', boxSizing: 'border-box'}}
                        >
                            <option value="">全部状态</option>
                            <option value="approved">已通过</option>
                            <option value="rejected">已拒绝</option>
                            <option value="pending">待审批</option>
                        </select>
                        {canBatchDelete && (
                            <button
                                className="btn"
                                onClick={handleBatchDelete}
                                disabled={selectedIds.length === 0 || deleting}
                                style={{
                                    padding: '4px 12px', fontSize: 12, height: 28, borderRadius: 6, cursor: 'pointer',
                                    background: 'transparent', border: '1px solid #ef4444', color: '#ef4444',
                                    opacity: selectedIds.length === 0 || deleting ? 0.5 : 1, whiteSpace: 'nowrap',
                                }}
                            >
                                <i className="bi bi-trash"/> {deleting ? '删除中...' : `批量删除${selectedIds.length ? ` (${selectedIds.length})` : ''}`}
                            </button>
                        )}
                    </div>
                    <div style={{padding: 20, display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0}}>
                        {loading ? (
                            <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>加载中...</div>
                        ) : approvals.length === 0 ? (
                            <div className="empty-state">
                                <div className="empty-icon"><i className="bi bi-clipboard-check"/></div>
                                <p>{statusFilter ? '暂无该状态的审批记录' : '暂无审批记录'}</p>
                            </div>
                        ) : (
                            <>
                                <div className="idc-table-section" style={{flex: 1, minHeight: 0}}>
                                    <div className="idc-table-wrap">
                                        <table className="idc-table">
                                            <thead>
                                                <tr>
                                                    {canBatchDelete && (
                                                        <th style={{width: 36, textAlign: 'center'}}>
                                                            <input
                                                                type="checkbox"
                                                                checked={allSelected}
                                                                onChange={toggleSelectAll}
                                                                disabled={loading || approvals.length === 0}
                                                                title="全选本页"
                                                            />
                                                        </th>
                                                    )}
                                                    <th style={{width: 36}}>#</th>
                                                    <th style={{width: 100}}>状态</th>
                                                    <th style={{width: 140}}>模型</th>
                                                    <th style={{width: 120}}>提交人</th>
                                                    <th>数据内容</th>
                                                    <th style={{width: 160}}>提交时间</th>
                                                    <th style={{width: 160}}>审批时间</th>
                                                    <th style={{width: 100}}>审批人</th>
                                                    <th className="idc-th-actions" style={{width: 200}}>操作</th>
                                                </tr>
                                            </thead>
                                            <tbody>
                                                {approvals.map((a, idx) => {
                                                    const st = statusMap[a.status] || statusMap.pending;
                                                    return (
                                                        <tr key={a.id}>
                                                            {canBatchDelete && (
                                                                <td style={{textAlign: 'center'}}>
                                                                    <input
                                                                        type="checkbox"
                                                                        checked={selectedIds.includes(a.id)}
                                                                        onChange={() => toggleSelect(a.id)}
                                                                    />
                                                                </td>
                                                            )}
                                                            <td>{(page - 1) * pageSize + idx + 1}</td>
                                                            <td>
                                                                <span style={{display: 'inline-block', padding: '2px 10px', borderRadius: 4, fontSize: 12, fontWeight: 500, color: st.color, background: st.bg}}>
                                                                    {st.label}
                                                                </span>
                                                            </td>
                                                            <td title={a.model_name || ''}>{a.model_name || '—'}</td>
                                                            <td title={a.username || ''}>{a.username || '—'}</td>
                                                            <td>
                                                                <button className="idc-btn idc-btn-sm" onClick={() => setViewingData(a)}>
                                                                    <i className="bi bi-eye"></i> 查看
                                                                </button>
                                                            </td>
                                                            <td>{formatDateTime(a.created_at)}</td>
                                                            <td>{a.reviewed_at ? formatDateTime(a.reviewed_at) : '—'}</td>
                                                            <td>{a.reviewed_by || '—'}</td>
                                                            <td className="idc-td-actions">
                                                                {a.status === 'pending' && (
                                                                    <div style={{display: 'flex', gap: 4}}>
                                                                        <button className="idc-btn idc-btn-sm" style={{background: '#10b981', color: '#fff', borderColor: '#10b981'}} onClick={() => handleApprove(a.id)}>
                                                                            <i className="bi bi-check-lg"></i> 通过
                                                                        </button>
                                                                        <button className="idc-btn idc-btn-sm" onClick={() => handleEditApproval(a)}>
                                                                            <i className="bi bi-pencil"></i> 编辑
                                                                        </button>
                                                                        <button className="idc-btn idc-btn-sm idc-btn-danger" onClick={() => handleRejectApproval(a.id)}>
                                                                            <i className="bi bi-trash"></i> 拒绝
                                                                        </button>
                                                                    </div>
                                                                )}
                                                                {a.status === 'approved' && (
                                                                    <span style={{fontSize: 12, color: '#9ca3af'}}>
                                                                        已入库
                                                                    </span>
                                                                )}
                                                                {a.status === 'rejected' && (
                                                                    <span style={{fontSize: 12, color: '#9ca3af'}}>
                                                                        已拒绝
                                                                    </span>
                                                                )}
                                                            </td>
                                                        </tr>
                                                    );
                                                })}
                                            </tbody>
                                        </table>
                                    </div>
                                </div>
                                <div className="idc-fixed-pagination">
                                    <div className="pagination-info">共 {total} 条，第 {page} / {totalPages} 页</div>
                                    <div className="pagination-size-group">
                                        <span>每页</span>
                                        <select
                                            className="pagination-size-select"
                                            value={pageSize}
                                            onChange={e => {
                                                const newSize = Number(e.target.value);
                                                setPageSize(newSize);
                                                localStorage.setItem('approvalHistoryPageSize', String(newSize));
                                                setPage(1);
                                                loadData(1, statusFilter, newSize);
                                            }}
                                        >
                                            <option value={5}>5</option>
                                            <option value={10}>10</option>
                                            <option value={20}>20</option>
                                            <option value={50}>50</option>
                                            <option value={100}>100</option>
                                        </select>
                                        <span>条</span>
                                    </div>
                                    <button className="pagination-btn" disabled={page <= 1} onClick={() => loadData(page - 1, statusFilter, pageSize)}>
                                        <i className="bi bi-chevron-left"></i> 上一页
                                    </button>
                                    <button className="pagination-btn" disabled={page >= totalPages} onClick={() => loadData(page + 1, statusFilter, pageSize)}>
                                        下一页 <i className="bi bi-chevron-right"></i>
                                    </button>
                                </div>
                            </>
                        )}
                    </div>
                </div>
            </div>
            {editingApproval && (
                <div className="modal-overlay" onClick={() => setEditingApproval(null)}>
                    <div className="modal-box" onClick={e => e.stopPropagation()} style={{width: 600, maxWidth: '90vw'}}>
                        <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '12px 20px', borderBottom: '1px solid var(--border)'}}>
                            <strong>编辑待审批数据</strong>
                            <button className="btn-icon" onClick={() => setEditingApproval(null)}><i className="bi bi-x-lg"></i></button>
                        </div>
                        <div style={{padding: 16}}>
                            <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 8}}>模型：{editingApproval.model_name} · 提交人：{editingApproval.username}</div>
                            <textarea
                                value={approvalEditData}
                                onChange={e => setApprovalEditData(e.target.value)}
                                style={{width: '100%', minHeight: 300, fontFamily: 'monospace', fontSize: 12, padding: 10, borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface-2)', color: 'var(--text)', resize: 'vertical', boxSizing: 'border-box'}}
                            />
                        </div>
                        <div style={{padding: '12px 20px', borderTop: '1px solid var(--border)', display: 'flex', justifyContent: 'flex-end', gap: 8}}>
                            <button className="btn btn-sm btn-default" onClick={() => setEditingApproval(null)}>取消</button>
                            <button className="btn btn-sm btn-primary" onClick={handleSaveApprovalEdit}>保存</button>
                        </div>
                    </div>
                </div>
            )}
            {viewingData && (
                <div className="modal-overlay" onClick={() => setViewingData(null)}>
                    <div className="modal-box" onClick={e => e.stopPropagation()} style={{width: 600, maxWidth: '90vw'}}>
                        <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '12px 20px', borderBottom: '1px solid var(--border)'}}>
                            <strong>数据内容</strong>
                            <button className="btn-icon" onClick={() => setViewingData(null)}><i className="bi bi-x-lg"></i></button>
                        </div>
                        <div style={{padding: 16}}>
                            <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 8}}>模型：{viewingData.model_name} · 提交人：{viewingData.username}</div>
                            <pre style={{margin: 0, fontSize: 12, lineHeight: 1.6, whiteSpace: 'pre-wrap', wordBreak: 'break-all', background: 'var(--surface-2)', padding: 12, borderRadius: 6, border: '1px solid var(--border)', maxHeight: 400, overflow: 'auto', fontFamily: 'monospace'}}>
                                {(() => {
                                    try {
                                        const d = typeof viewingData.data === 'string' ? JSON.parse(viewingData.data) : viewingData.data;
                                        return JSON.stringify(d, null, 2);
                                    } catch {
                                        return String(viewingData.data);
                                    }
                                })()}
                            </pre>
                        </div>
                        <div style={{padding: '12px 20px', borderTop: '1px solid var(--border)', display: 'flex', justifyContent: 'flex-end'}}>
                            <button className="btn btn-sm btn-default" onClick={() => setViewingData(null)}>关闭</button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
