import React, {useState, useEffect, useCallback} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {api, getStoredAuthToken} from '../api';
import {loadConfig, getCmdbApiBase} from '../config';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import {useToast} from '../components/Toast';
import {FEEDBACK_TYPES} from '../constants';

const STATUS_LABEL = {new: '待处理', processing: '处理中', done: '已处理', closed: '已关闭'};
const STATUS_OPTIONS = [
    {value: 'new', label: '待处理'},
    {value: 'processing', label: '处理中'},
    {value: 'done', label: '已处理'},
    {value: 'closed', label: '已关闭'},
];
const STATUS_STYLE = {
    new: {color: '#f59e0b', bg: 'rgba(245,158,11,.14)', border: 'rgba(245,158,11,.45)'},        // 待处理 琥珀
    processing: {color: '#3b82f6', bg: 'rgba(59,130,246,.14)', border: 'rgba(59,130,246,.45)'},  // 处理中 蓝
    done: {color: '#10b981', bg: 'rgba(16,185,129,.14)', border: 'rgba(16,185,129,.45)'},        // 已处理 绿
    closed: {color: '#94a3b8', bg: 'rgba(148,163,184,.18)', border: 'rgba(148,163,184,.45)'},    // 已关闭 灰
};
const TYPE_STYLE = {
    'Bug':     {color: '#ef4444', bg: 'rgba(239,68,68,.12)', border: 'rgba(239,68,68,.40)'},      // 红
    '功能优化': {color: '#3b82f6', bg: 'rgba(59,130,246,.12)', border: 'rgba(59,130,246,.40)'},    // 蓝
    '功能缺陷': {color: '#f59e0b', bg: 'rgba(245,158,11,.14)', border: 'rgba(245,158,11,.45)'},    // 琥珀
    '新需求':   {color: '#8b5cf6', bg: 'rgba(139,92,246,.12)', border: 'rgba(139,92,246,.40)'},    // 紫
    '其他':     {color: '#64748b', bg: 'rgba(100,116,139,.14)', border: 'rgba(100,116,139,.40)'},  // 灰
};

export default function FeedbackList() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const toast = useToast();

    const [items, setItems] = useState([]);
    const [loading, setLoading] = useState(true);
    const [noPermission, setNoPermission] = useState(null);
    const [canDelete, setCanDelete] = useState(false);
    const [canUpdate, setCanUpdate] = useState(false);
    const [updating, setUpdating] = useState(false);

    const [keyword, setKeyword] = useState('');
    const [statusFilter, setStatusFilter] = useState('');
    const [typeFilter, setTypeFilter] = useState('');
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(() => {
        const saved = Number(localStorage.getItem('feedbackPageSize'));
        return [10, 20, 50, 100].includes(saved) ? saved : 20;
    });
    const [total, setTotal] = useState(0);
    const [detail, setDetail] = useState(null);

    const checkPerm = useCallback((permission) => {
        const base = getCmdbApiBase();
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        return fetch(`${base}/api/check-permission?resource_type=feedback&resource_id=*&permission=${permission}`, {headers})
            .then(r => r.json()).then(d => !!d.allowed).catch(() => false);
    }, []);

    const loadData = useCallback(async (p = page, kw = keyword, st = statusFilter, size = pageSize, tp = typeFilter) => {
        setLoading(true);
        try {
            const result = await api.listFeedbacks({page: p, per_page: size, keyword: kw.trim(), status: st, type: tp});
            setItems(result.items || []);
            setTotal(result.total || 0);
            setPage(result.page || p);
        } catch (e) {
            console.error(e);
        } finally {
            setLoading(false);
        }
    }, [page, keyword, statusFilter, typeFilter, pageSize]);

    useEffect(() => {
        loadConfig().then(async () => {
            const read = await checkPerm('feedback:read');
            if (!read) { setNoPermission(true); return; }
            setNoPermission(false);
            setCanDelete(await checkPerm('feedback:delete'));
            setCanUpdate(await checkPerm('feedback:update'));
            loadData(1, keyword, statusFilter, pageSize);
        });
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    const doSearch = () => loadData(1, keyword, statusFilter, pageSize, typeFilter);

    const changeStatus = async (fb, newStatus) => {
        if (!newStatus || newStatus === fb.status) return;
        setUpdating(true);
        try {
            await api.updateFeedback(fb.id, {status: newStatus});
            // optimistically reflect in the current list + open detail
            setItems(prev => prev.map(x => x.id === fb.id ? {...x, status: newStatus} : x));
            if (detail && detail.id === fb.id) setDetail(d => ({...d, status: newStatus}));
            toast.success(`状态已更新为「${STATUS_LABEL[newStatus] || newStatus}」`);
        } catch (e) {
            toast.error('状态更新失败：' + (e.message || e));
        } finally {
            setUpdating(false);
        }
    };

    const handleDelete = async (fb) => {
        if (!window.confirm(`确定删除反馈「${fb.title}」？`)) return;
        try {
            await api.deleteFeedback(fb.id);
            if (detail && detail.id === fb.id) setDetail(null);
            loadData(page, keyword, statusFilter, pageSize);
            toast.success('反馈已删除');
        } catch (e) {
            toast.error('删除失败：' + (e.message || e));
        }
    };

    const toImageSrc = (url) => {
        if (!url) return '';
        if (/^https?:\/\//i.test(url)) return url;
        const token = getStoredAuthToken();
        return url + (url.includes('?') ? '&' : '?') + 'token=' + encodeURIComponent(token);
    };

    const totalPages = Math.max(1, Math.ceil(total / pageSize));

    const shellProps = {
        title: '意见反馈', subtitle: '查看用户提交的意见反馈', brandIcon: 'bi bi-chat-square-text',
        theme, onToggleTheme: toggleTheme, username: user?.username,
        onLogout: () => { logout(); navigate('/login'); },
    };

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar {...shellProps} />
                <div className="app-content wrap-flat idc-page-wrap">
                    <div className="loading-container"><div className="loading-spinner"/><p>加载中...</p></div>
                </div>
            </div>
        );
    }
    if (noPermission) {
        return <NoPermissionPage {...shellProps} message="您没有查看意见反馈的权限，请联系管理员" returnPath="/"/>;
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar {...shellProps} />
            <div className="app-content wrap-flat idc-page-wrap">
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    flex: 1,
                    minHeight: 0,
                    overflow: 'hidden',
                    display: 'flex',
                    flexDirection: 'column',
                }}>
                <div className="idc-page">
                    <div className="idc-header">
                        <div className="idc-header-left">
                            <h1>意见反馈</h1>
                            <p style={{margin: 0, color: 'var(--text-3)', fontSize: 14}}>共 {total} 条反馈</p>
                        </div>
                        <div className="idc-header-right" style={{display: 'flex', gap: 10, alignItems: 'center'}}>
                            <input className="feedback-search" placeholder="搜索标题/内容/提交人"
                                   value={keyword}
                                   onChange={e => setKeyword(e.target.value)}
                                   onKeyDown={e => { if (e.key === 'Enter') doSearch(); }}/>
                            <select className="feedback-select" value={statusFilter}
                                    onChange={e => { setStatusFilter(e.target.value); loadData(1, keyword, e.target.value, pageSize, typeFilter); }}>
                                <option value="">全部状态</option>
                                <option value="new">待处理</option>
                                <option value="processing">处理中</option>
                                <option value="done">已处理</option>
                                <option value="closed">已关闭</option>
                            </select>
                            <select className="feedback-select" value={typeFilter}
                                    onChange={e => { setTypeFilter(e.target.value); loadData(1, keyword, statusFilter, pageSize, e.target.value); }}>
                                <option value="">全部类型</option>
                                {FEEDBACK_TYPES.map(t => <option key={t} value={t}>{t}</option>)}
                            </select>
                            <button className="idc-btn idc-btn-primary" onClick={doSearch}>
                                <i className="bi bi-search"/> 查询
                            </button>
                        </div>
                    </div>

                    <div style={{padding: 0, marginTop: -8, marginBottom: -12, display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0}}>
                        {loading ? (
                            <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                <i className="bi bi-arrow-repeat spin"/> 加载中...
                            </div>
                        ) : items.length === 0 ? (
                            <div className="empty-state">
                                <div className="empty-icon"><i className="bi bi-chat-square-text"/></div>
                                <p>暂无意见反馈</p>
                            </div>
                        ) : (
                            <>
                                <div className="idc-table-section" style={{flex: 1, minHeight: 0}}>
                                    <div className="idc-table-wrap">
                                        <table className="idc-table">
                                            <thead>
                                            <tr>
                                                <th style={{width: 48}}>#</th>
                                                <th style={{width: 90}}>状态</th>
                                                <th style={{width: 90}}>类型</th>
                                                <th style={{width: 180}}>标题</th>
                                                <th>反馈内容</th>
                                                <th style={{width: 90}}>提交人</th>
                                                <th style={{width: 150}}>开始时间</th>
                                                <th style={{width: 150}}>提交时间</th>
                                                <th style={{width: 70}}>图片</th>
                                                <th className="idc-th-actions" style={{width: 140}}>操作</th>
                                            </tr>
                                            </thead>
                                            <tbody>
                                            {items.map((fb, idx) => {
                                                const st = STATUS_STYLE[fb.status] || STATUS_STYLE.new;
                                                const ty = TYPE_STYLE[fb.type] || TYPE_STYLE['其他'];
                                                const typeLabel = fb.type || '其他';
                                                return (
                                                    <tr key={fb.id}>
                                                        <td>{(page - 1) * pageSize + idx + 1}</td>
                                                        <td>
                                                            <span style={{display: 'inline-block', padding: '2px 10px', borderRadius: 4, fontSize: 12, fontWeight: 600, color: st.color, background: st.bg, border: `1px solid ${st.border}`}}>
                                                                {STATUS_LABEL[fb.status] || fb.status || '待处理'}
                                                            </span>
                                                        </td>
                                                        <td>
                                                            <span className="fb-type-tag" style={{color: ty.color, background: ty.bg, borderColor: ty.border}} title={typeLabel}>{typeLabel}</span>
                                                        </td>
                                                        <td title={fb.title} style={{fontWeight: 500, color: 'var(--text)'}}>
                                                            <span className="fb-ellipsis">{fb.title}</span>
                                                        </td>
                                                        <td>
                                                            <span className="fb-ellipsis" title={fb.content}>{fb.content || '—'}</span>
                                                        </td>
                                                        <td title={fb.created_by}>{fb.created_by || '—'}</td>
                                                        <td>{fb.start_time || '—'}</td>
                                                        <td>{fb.created_at || '—'}</td>
                                                        <td>{(fb.images && fb.images.length) ? `${fb.images.length} 张` : '—'}</td>
                                                        <td className="idc-td-actions">
                                                            <div style={{display: 'flex', gap: 4, alignItems: 'center'}}>
                                                                {canUpdate && (
                                                                    <select className="fb-status-select"
                                                                            value={fb.status || 'new'}
                                                                            disabled={updating}
                                                                            style={{color: st.color, background: st.bg, borderColor: st.border, fontWeight: 600}}
                                                                            onChange={e => changeStatus(fb, e.target.value)}>
                                                                        {STATUS_OPTIONS.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
                                                                    </select>
                                                                )}
                                                                <button className="idc-btn idc-btn-sm" onClick={() => setDetail(fb)}>
                                                                    <i className="bi bi-eye"/> 查看
                                                                </button>
                                                                {canDelete && (
                                                                    <button className="idc-btn idc-btn-sm idc-btn-danger" onClick={() => handleDelete(fb)}>
                                                                        <i className="bi bi-trash"/>
                                                                    </button>
                                                                )}
                                                            </div>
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
                                        <select className="pagination-size-select" value={pageSize}
                                                onChange={e => {
                                                    const newSize = Number(e.target.value);
                                                    setPageSize(newSize);
                                                    localStorage.setItem('feedbackPageSize', String(newSize));
                                                    loadData(1, keyword, statusFilter, newSize);
                                                }}>
                                            <option value={10}>10</option>
                                            <option value={20}>20</option>
                                            <option value={50}>50</option>
                                            <option value={100}>100</option>
                                        </select>
                                        <span>条</span>
                                    </div>
                                    <button className="pagination-btn" disabled={page <= 1}
                                            onClick={() => loadData(page - 1, keyword, statusFilter, pageSize)}>
                                        <i className="bi bi-chevron-left"/> 上一页
                                    </button>
                                    <button className="pagination-btn" disabled={page >= totalPages}
                                            onClick={() => loadData(page + 1, keyword, statusFilter, pageSize)}>
                                        下一页 <i className="bi bi-chevron-right"/>
                                    </button>
                                </div>
                            </>
                        )}
                    </div>
                </div>
                </div>
            </div>

            {detail && (
                <div className="feedback-overlay" onMouseDown={(e) => { if (e.target === e.currentTarget) setDetail(null); }}>
                    <div className="feedback-modal" style={{width: 'min(640px, calc(100vw - 32px))'}}>
                        <div className="feedback-modal-header">
                            <span className="feedback-modal-title">反馈详情</span>
                            <button className="feedback-modal-close" onClick={() => setDetail(null)}><i className="bi bi-x-lg"/></button>
                        </div>
                        <div className="feedback-modal-body">
                            <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                                <h2 style={{margin: 0, fontSize: 18, color: 'var(--text)', flex: 1}}>{detail.title}</h2>
                                <span className={`feedback-badge st-${detail.status || 'new'}`}>
                                    {STATUS_LABEL[detail.status] || detail.status || '待处理'}
                                </span>
                            </div>
                            <div className="feedback-detail-grid">
                                <div className="fb-field fb-field-full">
                                    <div className="fb-field-label">反馈内容</div>
                                    <div className="fb-field-value fb-field-content">{detail.content}</div>
                                </div>
                                <div className="fb-field">
                                    <div className="fb-field-label">意见类型</div>
                                    <div className="fb-field-value">
                                        <span className="fb-type-tag"
                                              style={{color: (TYPE_STYLE[detail.type] || TYPE_STYLE['其他']).color, background: (TYPE_STYLE[detail.type] || TYPE_STYLE['其他']).bg, borderColor: (TYPE_STYLE[detail.type] || TYPE_STYLE['其他']).border}}>
                                            <i className="bi bi-tag"/> {detail.type || '其他'}
                                        </span>
                                    </div>
                                </div>
                                <div className="fb-field">
                                    <div className="fb-field-label">提交人</div>
                                    <div className="fb-field-value"><i className="bi bi-person"/> {detail.created_by}</div>
                                </div>
                                <div className="fb-field">
                                    <div className="fb-field-label">提交时间</div>
                                    <div className="fb-field-value"><i className="bi bi-clock"/> {detail.created_at}</div>
                                </div>
                                <div className="fb-field">
                                    <div className="fb-field-label">开始时间</div>
                                    <div className="fb-field-value"><i className="bi bi-calendar-event"/> {detail.start_time || '-'}</div>
                                </div>
                                <div className="fb-field">
                                    <div className="fb-field-label">反馈ID</div>
                                    <div className="fb-field-value fb-field-mono"><i className="bi bi-hash"/> {detail.id}</div>
                                </div>
                            </div>
                            {detail.images && detail.images.length > 0 && (
                                <div className="feedback-thumbs">
                                    {detail.images.map((img, i) => (
                                        <a className="feedback-thumb" key={i} href={toImageSrc(img.url)} target="_blank" rel="noreferrer"
                                           title={img.name}>
                                            <img src={toImageSrc(img.url)} alt={img.name}/>
                                        </a>
                                    ))}
                                </div>
                            )}
                        </div>
                        <div className="feedback-modal-footer">
                            <button type="button" className="btn feedback-ghost" onClick={() => setDetail(null)}>关闭</button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
