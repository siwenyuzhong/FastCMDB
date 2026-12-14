import React, {useCallback, useEffect, useState} from 'react';
import {usePersistedState} from '../hooks';
import {useNavigate, useSearchParams} from 'react-router-dom';
import {api, getStoredAuthToken} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {loadConfig, getCmdbApiBase} from '../config';
import {NODE_TYPES} from '../constants';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import Modal from '../components/Modal';

function getNodeInfo(type) {
    const cfg = NODE_TYPES[type];
    return cfg || {icon: '?', color: '#64748b', label: type};
}

function formatOutput(output) {
    if (output === null || output === undefined) return 'null';
    if (typeof output === 'string') return output;
    try {
        return JSON.stringify(output, null, 2);
    } catch {
        return String(output);
    }
}

function formatDateTime(value) {
    if (!value) return '—';
    return new Date(value).toLocaleString('zh-CN');
}

function prettyJson(value) {
    try {
        if (value === null || value === undefined) return '';
        if (typeof value === 'string') return value;
        return JSON.stringify(value, null, 2);
    } catch {
        return String(value || '');
    }
}

function durationText(ms) {
    if (!ms || ms <= 0) return '—';
    if (ms < 1000) return `${ms}ms`;
    if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`;
    return `${Math.floor(ms / 60000)}m ${Math.floor((ms % 60000) / 1000)}s`;
}

// CMDB 入库/检查任务的类型名与说明；执行详情顶部展示，避免只看到一个内部标识符
const CMDB_JOB_META = {
    data_compliance_check: {label: '数据合规性检查', hint: '按模型字段定义逐条校验实例数据，列出每个实例的无效字段'},
    batch_create_instances: {label: '批量新增实例', hint: '批量写入模型实例，失败条目按序号列出'},
    batch_create_instances_by_model: {label: '按模型批量导入', hint: '批量写入模型实例，失败条目按序号列出'},
};

const cmdbJobLabel = (type) => CMDB_JOB_META[type]?.label || type || '—';

// async_jobs.errors 是 JSONB，按条目渲染：数据合规检查的汇总/失效实例与批量入库的 index/message 混在一起
function CmdbJobErrors({errors}) {
    const list = Array.isArray(errors) ? errors : [];
    if (list.length === 0) return null;
    return (
        <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
            {list.map((item, i) => (
                <div key={i} style={{
                    padding: '10px 12px',
                    borderRadius: 6,
                    border: '1px solid var(--border-2)',
                    background: 'var(--surface-2)',
                    fontSize: 12,
                    lineHeight: 1.6,
                }}>
                    {item.kind === 'summary' ? (
                        <div style={{display: 'flex', flexWrap: 'wrap', gap: '6px 18px'}}>
                            <span><b>检查实例</b> {item.checked ?? '—'}</span>
                            <span><b>无效字段</b> <span style={{color: (item.invalid_count || 0) > 0 ? 'var(--red)' : 'var(--success)'}}>{item.invalid_count ?? 0}</span></span>
                            <span><b>涉及实例</b> {item.invalid_instances ?? 0}</span>
                            {item.message && <span style={{color: 'var(--red)'}}><b>中断原因</b> {item.message}</span>}
                        </div>
                    ) : item.kind === 'invalid_instance' ? (
                        <div>
                            <div style={{display: 'flex', justifyContent: 'space-between', gap: 12}}>
                                <span style={{fontWeight: 600}}>{item.instance_name || item.instance_id}</span>
                                <span style={{color: 'var(--red)', whiteSpace: 'nowrap'}}>{item.invalid_fields} 个字段无效</span>
                            </div>
                            {(item.fields || []).length > 0 && (
                                <div style={{color: 'var(--text-2)', marginTop: 4, wordBreak: 'break-word'}}>
                                    {item.fields.join('、')}
                                </div>
                            )}
                        </div>
                    ) : (
                        <div style={{display: 'flex', gap: 12}}>
                            {item.index !== undefined && (
                                <span style={{color: 'var(--text-3)', whiteSpace: 'nowrap'}}>第 {item.index} 条</span>
                            )}
                            <span style={{wordBreak: 'break-word'}}>{item.message || JSON.stringify(item)}</span>
                        </div>
                    )}
                </div>
            ))}
        </div>
    );
}

function cmdbDuration(createdAt, completedAt) {
    if (!createdAt || !completedAt) return '—';
    if (createdAt === completedAt) return '<1s';
    const ms = new Date(completedAt.replace(' ', 'T')) - new Date(createdAt.replace(' ', 'T'));
    return durationText(ms);
}

export default function TaskHistory() {
    const navigate = useNavigate();    const [searchParams] = useSearchParams();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [activeTab, setActiveTab] = usePersistedState('taskHistoryTab', 'inspect');

    useEffect(() => {
        const tabParam = searchParams.get('tab');
        if (tabParam) {
            setActiveTab(tabParam);
        }
    }, [searchParams, setActiveTab]);

    // SSH执行历史 tab 已移除；纠正历史遗留的持久化/URL 状态
    useEffect(() => {
        if (activeTab === 'ssh') setActiveTab('inspect');
    }, [activeTab, setActiveTab]);
    const [executions, setExecutions] = useState([]);
    const [loading, setLoading] = useState(true);
    const [noPermission, setNoPermission] = useState(null);
    const [errorMessage, setErrorMessage] = useState('');
    const [page, setPage] = usePersistedState('taskHistoryPage', 1);
    const [totalPages, setTotalPages] = useState(1);
    const [total, setTotal] = useState(0);
    const [viewDetail, setViewDetail] = useState(null);
    const [pageSize, setPageSize] = usePersistedState('taskHistoryPageSize', 10);
    const [cmdbBase, setCmdbBase] = useState('');
    // CMDB 入库历史的任务详情按需拉取：列表接口只给汇总数字，合规检查的逐条明细在详情接口里。
    const [cmdbDetail, setCmdbDetail] = useState(null);
    const [cmdbDetailLoading, setCmdbDetailLoading] = useState(false);
    const [selectedIds, setSelectedIds] = useState([]);
    const [deleting, setDeleting] = useState(false);
    const [canBatchDelete, setCanBatchDelete] = useState(false);

    const loadExecutions = useCallback(async (p, ps, silent) => {
        const ps_ = ps !== undefined ? ps : pageSize;
        if (!silent) setLoading(true);
        try {
            if (activeTab === 'inspect') {
                const data = await api.listInspectionHistory(p, ps_);
                setExecutions(data.records.map(r => ({...r, task_name: r.host_name, type: '巡检', ref_name: r.host_ip})));
                setTotal(data.total);
                setTotalPages(data.total_pages);
                setPage(data.page);
            } else if (activeTab === 'inspection-periodic') {
                const data = await api.listInspectionPeriodicRecords(p, ps_);
                const records = (data.items || []).map(r => ({
                    id: r.id,
                    task_name: r.task_name,
                    type: '巡检中心',
                    ref_name: r.schedule || '—',
                    started_at: r.started_at,
                    status: r.status,
                    duration_ms: r.duration_ms,
                    error_msg: r.error_msg,
                    run_id: r.run_id,
                    task_id: r.task_id,
                    source_type: r.source_type,
                }));
                setExecutions(records);
                setTotal(data.total);
                setTotalPages(data.total_pages);
                setPage(data.page);
            } else if (activeTab === 'ssh') {
                const data = await api.listSshHistory(p, ps_);
                setExecutions(data.records.map(r => ({...r, task_name: r.host_name, type: 'SSH', ref_name: r.host_ip, started_at: r.executed_at})));
                setTotal(data.total);
                setTotalPages(data.pages);
                setPage(data.page);
            } else if (activeTab === 'cmdb') {
                const data = await api.listAsyncJobs(p, ps_);
                setExecutions(data.records);
                setTotal(data.total);
                setTotalPages(data.total_pages);
                setPage(data.page);
            } else if (activeTab === 'asset-discovery') {
                const data = await api.listAssetDiscoveryRecords(p, ps_);
                const records = (data.items || []).map(r => ({
                    id: r.id,
                    task_name: r.asset_find_name,
                    type: '资产发现',
                    ref_name: r.source_type === 'scheduler' ? '周期执行' : '手动执行',
                    started_at: r.started_at,
                    status: r.status,
                    duration_ms: r.duration_ms,
                    error_msg: r.error_msg,
                    output: r.script_output,
                    run_id: r.run_id,
                    asset_find_id: r.asset_find_id,
                }));
                setExecutions(records);
                setTotal(data.total);
                setTotalPages(data.total_pages);
                setPage(data.page);
            } else {
                const data = await api.listAllTaskExecutions(p, ps_);
                setExecutions(data.executions);
                setTotal(data.total);
                setTotalPages(data.total_pages);
                setPage(data.page);
            }
            setErrorMessage('');
            setNoPermission(false);
        } catch (error) {
            console.error(error);
            setExecutions([]);
            if (error.message && error.message.includes('无权限')) {
                setNoPermission(true);
            } else {
                setNoPermission(false);
                setErrorMessage(error.message || '加载失败');
            }
        } finally {
            setLoading(false);
        }
    }, [activeTab, pageSize]);

    useEffect(() => {
        loadConfig().then(() => setCmdbBase(getCmdbApiBase()));
    }, []);

    // 没有删除权限时不展示批量删除入口，避免点了才报错
    useEffect(() => {
        api.checkPermission('task-history', '*', 'task-history:delete')
            .then(r => setCanBatchDelete(!!(r && r.allowed)))
            .catch(() => setCanBatchDelete(false));
    }, []);

    // 列表刷新后剔除已经不在当前页的选中项
    useEffect(() => {
        setSelectedIds(prev => prev.length ? prev.filter(id => executions.some(e => e.id === id)) : prev);
    }, [executions]);

    const checkTabPermission = useCallback(async (tab) => {
        if (!cmdbBase) return true;
        const permMap = {
            ssh: { type: 'ssh-history', code: 'ssh-history:read', label: 'SSH执行历史' },
            inspect: { type: 'inspection', code: 'inspection:use', label: '主机巡检历史' },
        };
        const perm = permMap[tab];
        if (!perm) {
            return true;
        }
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        try {
            const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=${perm.type}&resource_id=*&permission=${perm.code}`, { headers });
            if (res.ok) {
                const data = await res.json();
                if (!data.allowed) {
                    setNoPermission(true);
                    setLoading(false);
                    return false;
                }
                // 有权限时不提前置 false，保持 loading，待数据加载成功后再决定，避免无权限页先闪现内容
            }
        } catch (_) {}
        return true;
    }, [cmdbBase]);

    useEffect(() => {
        (async () => {
            if (!await checkTabPermission(activeTab)) return;
            loadExecutions(page);
        })();
    }, [activeTab, cmdbBase, page, checkTabPermission]);

    // Poll for status changes while any execution is running
    useEffect(() => {
        const hasRunning = executions.some(e => e.status === 'running');
        const isAssetDiscovery = activeTab === 'asset-discovery';
        if (!hasRunning && !isAssetDiscovery) return;
        const interval = setInterval(() => {
            loadExecutions(page, undefined, true);
        }, 2000);
        return () => clearInterval(interval);
    }, [executions, activeTab, page]);

    const switchTab = (tab) => {
        setActiveTab(tab);
        setViewDetail(null);
        setCmdbDetail(null);
        setSelectedIds([]);
        setPage(1);
    };

    const openDetail = (exec) => {
        setViewDetail(exec.id);
        if (activeTab !== 'cmdb') return;
        setCmdbDetail(null);
        setCmdbDetailLoading(true);
        api.getAsyncJob(exec.id)
            .then((data) => setCmdbDetail(data))
            .catch(() => setCmdbDetail(null))
            .finally(() => setCmdbDetailLoading(false));
    };

    const closeDetail = () => {
        setViewDetail(null);
        setCmdbDetail(null);
        setCmdbDetailLoading(false);
    };

    const handleLogout = async () => {
        await logout();
        navigate('/login', {replace: true});
    };

    const downloadReport = (exec) => {
        const hostName = exec.task_name || exec.host_name || '未知主机';
        const hostIp = exec.ref_name || exec.host_ip || '—';
        const time = formatDateTime(exec.started_at);
        const timeFile = (exec.started_at || '').replace(/[T:]/g, '-').slice(0, 19);
        const inspector = user?.username || '未知';
        const statusText = exec.status === 'completed' || exec.status === 'success' ? '成功' : exec.status === 'failed' ? '失败' : exec.status || '未知';
        const statusColor = exec.status === 'completed' || exec.status === 'success' ? '#22c55e' : '#ef4444';

        const outputLines = exec.output?.lines
            ? exec.output.lines.filter(l => l.type === 'output' || l.type === 'info' || l.type === 'error').map(l => escHtml(l.text)).join('<br>')
            : '';

        const analysisText = escHtml(exec.analysis || exec.output?.analysis_text || '');

        function escHtml(s) {
            return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
        }

        const html = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<title>巡检报告 - ${escHtml(hostName)}</title>
<style>
  body { font-family: -apple-system, 'Segoe UI', Roboto, sans-serif; max-width: 960px; margin: 40px auto; padding: 0 24px; color: #1e293b; background: #f8fafc; }
  h1 { text-align: center; color: #0f172a; font-size: 24px; margin-bottom: 4px; }
  .subtitle { text-align: center; color: #64748b; font-size: 13px; margin-bottom: 32px; }
  .meta-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 12px; margin-bottom: 28px; }
  .meta-item { background: #fff; border-radius: 10px; padding: 14px 18px; border: 1px solid #e2e8f0; }
  .meta-label { font-size: 11px; text-transform: uppercase; color: #94a3b8; letter-spacing: 0.5px; margin-bottom: 4px; }
  .meta-value { font-size: 15px; font-weight: 600; }
  .status-badge { display: inline-block; padding: 2px 10px; border-radius: 20px; font-size: 13px; font-weight: 600; color: #fff; }
  .section { background: #fff; border-radius: 12px; border: 1px solid #e2e8f0; margin-bottom: 20px; overflow: hidden; }
  .section-title { padding: 14px 20px; font-size: 15px; font-weight: 700; background: #f1f5f9; border-bottom: 1px solid #e2e8f0; }
  .section-body { padding: 16px 20px; font-size: 13px; line-height: 1.7; }
  .section-body pre { margin: 0; white-space: pre-wrap; font-family: 'SF Mono', 'Fira Code', monospace; font-size: 12px; }
  .footer { text-align: center; color: #94a3b8; font-size: 12px; margin-top: 32px; padding-top: 16px; border-top: 1px solid #e2e8f0; }
  .error-text { color: #ef4444; }
</style>
</head>
<body>
  <h1>【${escHtml(hostName)}】巡检报告</h1>
  <div class="subtitle">由平台自动生成</div>

  <div class="meta-grid">
    <div class="meta-item">
      <div class="meta-label">主机名称</div>
      <div class="meta-value">${escHtml(hostName)}</div>
    </div>
    <div class="meta-item">
      <div class="meta-label">主机 IP</div>
      <div class="meta-value">${escHtml(hostIp)}</div>
    </div>
    <div class="meta-item">
      <div class="meta-label">巡检时间</div>
      <div class="meta-value">${escHtml(time)}</div>
    </div>
    <div class="meta-item">
      <div class="meta-label">巡检人</div>
      <div class="meta-value">${escHtml(inspector)}</div>
    </div>
    <div class="meta-item">
      <div class="meta-label">状态</div>
      <div class="meta-value"><span class="status-badge" style="background:${statusColor}">${escHtml(statusText)}</span></div>
    </div>
    <div class="meta-item">
      <div class="meta-label">耗时</div>
      <div class="meta-value">${escHtml(durationText(exec.duration_ms))}</div>
    </div>
  </div>

  ${outputLines ? `
  <div class="section">
    <div class="section-title">📋 原始输出</div>
    <div class="section-body"><pre>${outputLines}</pre></div>
  </div>` : ''}

  ${analysisText ? `
  <div class="section">
    <div class="section-title">🤖 AI 分析结论</div>
    <div class="section-body"><pre>${analysisText}</pre></div>
  </div>` : ''}

  ${exec.error ? `
  <div class="section">
    <div class="section-title" style="color:#ef4444">⚠️ 错误信息</div>
    <div class="section-body error-text">${escHtml(exec.error)}</div>
  </div>` : ''}

  <div class="footer">巡检系统 · ${escHtml(time)}</div>
</body>
</html>`;

        const blob = new Blob([html], {type: 'text/html;charset=utf-8'});
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = `巡检报告_${hostName}_${hostIp}_${timeFile}.html`;
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        URL.revokeObjectURL(url);
    };

    // 各 tab 的记录都存放在 CMDB 自有库中，均开放批量删除
    const batchDeleteFn = activeTab === 'inspect' ? api.batchDeleteInspectionHistory
        : activeTab === 'cmdb' ? api.batchDeleteAsyncJobs
            : activeTab === 'ssh' ? api.batchDeleteSshHistory
                : activeTab === 'inspection-periodic' ? api.batchDeleteInspectionPeriodicRecords
                    : activeTab === 'asset-discovery' ? api.batchDeleteAssetDiscoveryRecords
                        : activeTab === 'task' ? api.batchDeleteTaskExecutions : null;
    const batchDeleteLabel = activeTab === 'inspect' ? '巡检记录'
        : activeTab === 'cmdb' ? '入库记录' : activeTab === 'ssh' ? 'SSH 执行记录'
            : activeTab === 'inspection-periodic' ? '巡检中心任务记录'
                : activeTab === 'asset-discovery' ? '资产发现执行记录'
                    : activeTab === 'task' ? '定时任务执行记录' : '记录';
    // 运行中/处理中的记录不允许勾选（与后端 status <> 'running' 保护保持一致）
    const isRowLocked = (e) => e.status === 'running' || e.status === 'processing';
    const deletableIds = executions.filter(e => !isRowLocked(e)).map(e => e.id);
    const showCheckbox = canBatchDelete && !!batchDeleteFn;
    const allSelected = showCheckbox && deletableIds.length > 0 && deletableIds.every(id => selectedIds.includes(id));

    const toggleSelectAll = () => {
        setSelectedIds(allSelected ? [] : deletableIds);
    };
    const toggleSelect = (id) => {
        setSelectedIds(prev => prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]);
    };

    const handleBatchDelete = async () => {
        if (!batchDeleteFn || selectedIds.length === 0 || deleting) return;
        if (!window.confirm(`确定删除选中的 ${selectedIds.length} 条${batchDeleteLabel}吗？此操作不可恢复。`)) return;
        setDeleting(true);
        try {
            const res = await batchDeleteFn(selectedIds);
            const deletedCount = (res && res.deleted) || selectedIds.length;
            setSelectedIds([]);
            // 当前页可能被删空，回退到仍然存在的最后一页
            const maxPage = Math.max(1, Math.ceil(Math.max(0, total - deletedCount) / pageSize));
            const target = Math.min(page, maxPage);
            if (target !== page) {
                setPage(target);
            } else {
                await loadExecutions(target);
            }
        } catch (error) {
            alert(`删除失败：${error.message || error}`);
        } finally {
            setDeleting(false);
        }
    };

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="任务历史"
                    subtitle="查看定时任务执行记录"
                    brandIcon="bi bi-files"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat workflow-list-page list-page-view">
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
                title="任务历史"
                subtitle="查看定时任务执行记录"
                brandIcon="bi bi-files"
                message="您没有访问任务历史的权限，请联系管理员"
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
                title="任务历史"
                subtitle="查看定时任务执行记录"
                brandIcon="bi bi-files"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />

            <div className="app-content wrap-flat workflow-list-page list-page-view">
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    padding: '20px 20px 8px 20px',
                    flex: 1,
                    minHeight: 0,
                    overflow: 'hidden',
                    display: 'flex',
                    flexDirection: 'column',
                }}>
                <div className="workflow-sticky-header" style={{background: 'transparent'}}>
                    <div className="tab-bar" style={{marginBottom: 0, display: 'flex', gap: 4, flex: 1, minWidth: 0}}>
                        <button className={`tab${activeTab === 'inspect' ? ' active' : ''}`}
                                onClick={() => switchTab('inspect')}>主机巡检历史
                        </button>
                        <button className={`tab${activeTab === 'cmdb' ? ' active' : ''}`}
                                onClick={() => switchTab('cmdb')}>CMDB入库历史
                        </button>
                        <button className={`tab${activeTab === 'inspection-periodic' ? ' active' : ''}`}
                                onClick={() => switchTab('inspection-periodic')}>巡检中心任务历史
                        </button>
                        <button className={`tab${activeTab === 'asset-discovery' ? ' active' : ''}`}
                                onClick={() => switchTab('asset-discovery')}>资产发现执行历史
                        </button>
                        {canBatchDelete && (
                            <>
                                <div style={{flex: 1}}/>
                                <button
                                    className="btn"
                                    onClick={handleBatchDelete}
                                    disabled={!showCheckbox || selectedIds.length === 0 || deleting}
                                    title={showCheckbox ? '' : '该记录来源不支持批量删除'}
                                    style={{
                                        padding: '4px 12px', fontSize: 12, height: 30, borderRadius: 6,
                                        cursor: 'pointer', background: 'transparent',
                                        border: '1px solid #ef4444', color: '#ef4444', whiteSpace: 'nowrap',
                                        opacity: (!showCheckbox || selectedIds.length === 0 || deleting) ? 0.5 : 1,
                                    }}
                                >
                                    <i className="bi bi-trash"/> {deleting ? '删除中...' : `批量删除${selectedIds.length ? ` (${selectedIds.length})` : ''}`}
                                </button>
                            </>
                        )}
                    </div>
                </div>

                <div className="list-scroll-content">

                {errorMessage && (
                    <div style={{padding: '10px 14px', marginBottom: 12, borderRadius: 8, background: 'rgba(239,68,68,0.1)', border: '1px solid rgba(239,68,68,0.2)', color: '#ef4444', fontSize: 13}}>
                        <i className="bi bi-exclamation-triangle" style={{marginRight: 6}}/>{errorMessage}
                    </div>
                )}
                {loading ? (
                    <div className="loading-container">
                        <div className="loading-spinner"></div>
                        <p>加载中...</p>
                    </div>
                ) : executions.length === 0 ? (
                    <div className="empty-state">
                        <div className="empty-icon"><i className="bi bi-card-list"></i></div>
                        <p>{activeTab === 'inspect' ? '暂无主机巡检记录' : activeTab === 'inspection-periodic' ? '暂无巡检中心任务记录' : activeTab === 'ssh' ? '暂无 SSH 执行记录' : activeTab === 'cmdb' ? '暂无入库记录' : activeTab === 'asset-discovery' ? '暂无资产发现执行记录' : '暂无执行记录'}</p>
                    </div>
                ) : (
                    <div className="table-container">
                        <table className="data-table">
                            <thead>
                            <tr>
                                {showCheckbox && (
                                    <th style={{width: 40, textAlign: 'center'}}>
                                        <input
                                            type="checkbox"
                                            checked={allSelected}
                                            onChange={toggleSelectAll}
                                            disabled={loading || deletableIds.length === 0}
                                            title="全选本页（运行中的记录除外）"
                                        />
                                    </th>
                                )}
                                <th style={{width: 48, textAlign: 'center'}}>#</th>
                                {activeTab === 'cmdb' ? (
                                    <>
                                        <th>用户名</th>
                                        <th>任务类型</th>
                                        <th>模型</th>
                                        <th>总数</th>
                                        <th>成功</th>
                                        <th>失败</th>
                                        <th>创建时间</th>
                                        <th>状态</th>
                                        <th>操作</th>
                                    </>
                                ) : (
                                    <>
                                        <th>{activeTab === 'inspect' ? '主机名称' : activeTab === 'ssh' ? '主机名称' : activeTab === 'inspection-periodic' ? '任务名称' : activeTab === 'asset-discovery' ? '发现名称' : '任务名称'}</th>
                                        <th>类型</th>
                                        <th>{activeTab === 'inspect' ? '主机IP' : activeTab === 'ssh' ? '主机IP' : activeTab === 'inspection-periodic' ? '周期策略' : activeTab === 'asset-discovery' ? '执行方式' : '关联资源'}</th>
                                        {activeTab !== 'inspect' && activeTab !== 'inspection-periodic' && activeTab !== 'asset-discovery' && <th>执行者</th>}
                                        <th>{activeTab === 'ssh' ? '执行时间' : '开始时间'}</th>
                                        <th>状态</th>
                                        <th>耗时</th>
                                        <th>结果</th>
                                        {activeTab === 'inspect' && <th>报告下载</th>}
                                    </>
                                )}
                            </tr>
                            </thead>
                            <tbody>
                            {executions.map((exec, index) => {
                                const taskName = activeTab === 'task' ? (exec.ref_name || exec.task_name || '—') : (exec.task_name || '—');
                                const resourceName = activeTab === 'task' ? (exec.resource_name || '—') : (exec.ref_name || '—');
                                const executorName = activeTab === 'task' ? (exec.username || '—') : (activeTab === 'ssh' ? (exec.platform_user || '—') : '—');
                                return (
                                <tr key={exec.id}>
                                    {showCheckbox && (
                                        <td style={{textAlign: 'center'}}>
                                            <input
                                                type="checkbox"
                                                checked={selectedIds.includes(exec.id)}
                                                onChange={() => toggleSelect(exec.id)}
                                                disabled={isRowLocked(exec)}
                                                title={isRowLocked(exec) ? '运行中的记录不可删除' : undefined}
                                            />
                                        </td>
                                    )}
                                    <td style={{textAlign: 'center', color: 'var(--text-2)', fontSize: 13}}>{(page - 1) * pageSize + index + 1}</td>
                                    {activeTab === 'cmdb' ? (
                                        <>
                                            <td style={{fontSize: 12}}>{exec.username || '—'}</td>
                                            <td><span className="auth-badge script" style={{fontSize: 12}}>{exec.type}</span></td>
                                            <td style={{fontSize: 12, maxWidth: 160, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}} title={exec.model_id || ''}>{exec.model_name || '模型已删除'}</td>
                                            <td>{exec.total_count ?? '—'}</td>
                                            <td style={{color: 'var(--success)'}}>{exec.success_count ?? '—'}</td>
                                            <td style={{color: exec.fail_count > 0 ? 'var(--red)' : ''}}>{exec.fail_count ?? '—'}</td>
                                            <td>{formatDateTime(exec.created_at)}</td>
                                            <td>
                                                <span className={`task-status-chip ${exec.status === 'completed' ? 'enabled' : exec.status === 'failed' ? 'disabled' : exec.status === 'processing' ? 'pending' : ''}`}>
                                                    {exec.status === 'completed' ? '完成' : exec.status === 'failed' ? '失败' : exec.status === 'processing' ? '处理中' : exec.status === 'pending' ? '等待中' : exec.status || '—'}
                                                </span>
                                            </td>
                                            <td>
                                                 <button className="btn-icon"
                                                         onClick={() => openDetail(exec)}
                                                         title="详情">
                                                     <i className="bi bi-camera-video"></i>
                                                 </button>
                                             </td>
                                        </>
                                    ) : (
                                        <>
                                        <td><span style={{fontSize: 12, cursor: 'pointer'}} onClick={() => openDetail(exec)}>{taskName}</span></td>
                                        <td><span className={`auth-badge${exec.type === 'script' ? ' script' : exec.type === 'orchestration' ? ' orchestration' : exec.type === '巡检' || exec.type === '巡检中心' ? ' inspect' : exec.type === 'SSH' ? ' ssh' : exec.type === '资产发现' ? ' discover' : ' workflow'}`}>{exec.type === 'script' ? '工具库' : exec.type === 'orchestration' ? '工具编排' : exec.type === '巡检' ? '巡检' : exec.type === '巡检中心' ? '巡检中心' : exec.type === 'SSH' ? 'SSH' : exec.type === '资产发现' ? '资产发现' : 'AI工作流'}</span></td>
                                        <td style={{fontSize: 12}}>{resourceName}</td>
                                        {activeTab !== 'inspect' && activeTab !== 'inspection-periodic' && activeTab !== 'asset-discovery' && <td>{executorName}</td>}
                                        <td>{formatDateTime(exec.started_at)}</td>
                                        <td>
                                            {activeTab === 'ssh' ? (
                                                <span className="task-status-chip enabled">已执行</span>
                                            ) : exec.status === 'running' ? (
                                                <span className="task-status-chip running">
                                                    <i className="bi bi-arrow-repeat spin" style={{marginRight: 4, fontSize: 11}}/> 运行中
                                                </span>
                                            ) : (
                                                <span className={`task-status-chip ${(exec.status === 'completed' || exec.status === 'success') ? 'enabled' : exec.status === 'failed' ? 'disabled' : exec.status === 'cancelled' ? 'cancelled' : ''}`}>
                                                    {exec.status === 'completed' || exec.status === 'success' ? '成功' : exec.status === 'failed' ? '失败' : exec.status === 'cancelled' ? '已取消' : exec.status || '未知'}
                                                </span>
                                            )}
                                        </td>
                                        <td>{activeTab === 'ssh' ? '—' : durationText(exec.duration_ms)}</td>
                                        <td>
                                             <button className="btn-icon"
                                                     onClick={() => openDetail(exec)}
                                                     title="详情">
                                                 <i className="bi bi-camera-video"></i>
                                             </button>
                                         </td>
                                        {activeTab === 'inspect' && (
                                            <td>
                                                <button className="btn-sm" onClick={() => downloadReport(exec)}
                                                        style={{
                                                            padding: '1px 8px', fontSize: 11, lineHeight: '18px',
                                                            borderRadius: 4, whiteSpace: 'nowrap',
                                                        }}>下载HTML报告</button>
                                            </td>
                                        )}
                                        </>
                                    )}
                                </tr>
                            );
                            })}
                            </tbody>
                        </table>
                    </div>
                )}

                {viewDetail && (
                    <Modal open={!!viewDetail} onClose={closeDetail} width={760} title="执行详情" closable={true}>
                        {(() => {
                            const exec = executions.find((e) => e.id === viewDetail);
                            if (!exec) return null;
                            return (
                                <div style={{height: '60vh', display: 'flex', flexDirection: 'column'}}>
                                    {(activeTab === 'inspect' || activeTab === 'ssh') && exec.task_name && (
                                        <div className="task-detail-host-badge" style={{marginBottom: 16, flexShrink: 0}}>
                                            {exec.task_name} ({exec.ref_name})
                                        </div>
                                    )}
                                    {activeTab === 'cmdb' && (
                                        <div className="task-detail-host-badge" style={{marginBottom: 16, flexShrink: 0}}>
                                            {exec.type} ({exec.username || '—'})
                                        </div>
                                    )}
                                    {activeTab === 'inspection-periodic' && (
                                        <div className="task-detail-host-badge" style={{marginBottom: 16, flexShrink: 0}}>
                                            {exec.task_name}（周期策略: {exec.ref_name}）
                                        </div>
                                    )}
                                    {activeTab === 'asset-discovery' && (
                                        <div className="task-detail-host-badge" style={{marginBottom: 16, flexShrink: 0}}>
                                            {exec.task_name}（{exec.ref_name}）
                                        </div>
                                    )}

                                    {exec.error && (
                                        <div className="task-last-error" style={{marginBottom: 12, flexShrink: 0}}>
                                            错误信息：{exec.error}
                                        </div>
                                    )}
                                    {activeTab === 'inspection-periodic' && exec.error_msg && (
                                        <div className="task-last-error" style={{marginBottom: 12, flexShrink: 0}}>
                                            错误信息：{exec.error_msg}
                                        </div>
                                    )}
                                    {activeTab === 'asset-discovery' && exec.error_msg && (
                                        <div className="task-last-error" style={{marginBottom: 12, flexShrink: 0}}>
                                            错误信息：{exec.error_msg}
                                        </div>
                                    )}
                                    {activeTab === 'asset-discovery' && exec.output && (
                                        <div style={{marginBottom: 12, flexShrink: 0}}>
                                            <div className="inspect-section-label">脚本输出</div>
                                            <pre className="task-history-pre" style={{maxHeight: 'none', background: 'var(--surface-2)', padding: 12, borderRadius: 6, fontSize: 13}}>
                                                {exec.output}
                                            </pre>
                                        </div>
                                    )}
                                    {activeTab === 'ssh' && exec.command && (
                                        <div style={{marginBottom: 12, flexShrink: 0}}>
                                            <div className="inspect-section-label">执行命令</div>
                                            <pre className="task-history-pre" style={{maxHeight: 'none', background: 'var(--surface-2)', padding: 12, borderRadius: 6, fontSize: 13}}>
                                                {exec.command}
                                            </pre>
                                        </div>
                                    )}
                                    {activeTab === 'cmdb' && (() => {
                                        // 详情接口的结论优先：列表里的 success_count/fail_count 在旧版本里被写成了
                                        // 负数或翻倍（例如 309 条实例写成 -309/618），明细表才是可信来源。
                                        const detail = cmdbDetail && cmdbDetail.id === exec.id ? cmdbDetail : null;
                                        const sum = detail?.compliance_summary;
                                        const results = detail?.compliance_results || [];
                                        const errors = detail ? detail.errors : exec.errors;
                                        const checked = sum ? sum.checked : exec.total_count;
                                        const invalid = sum ? sum.invalid : exec.fail_count;
                                        const valid = sum ? sum.valid : (exec.total_count != null ? Math.max(exec.total_count - (exec.fail_count || 0), 0) : null);
                                        const statCell = (label, value, color) => (
                                            <div key={label} style={{display: 'flex', flexDirection: 'column', gap: 2}}>
                                                <span style={{fontSize: 11, color: 'var(--text-2)'}}>{label}</span>
                                                <span style={{fontSize: 16, fontWeight: 600, color: color || 'var(--text)'}}>{value ?? '—'}</span>
                                            </div>
                                        );
                                        return (
                                            <>
                                                <div style={{marginBottom: 12, flexShrink: 0, display: 'flex', gap: 28, padding: '10px 14px',
                                                    borderRadius: 8, background: 'var(--surface-2)', border: '1px solid var(--border)'}}>
                                                    {statCell('检查实例', checked)}
                                                    {statCell('有效', valid, 'var(--success)')}
                                                    {statCell('无效', invalid, invalid > 0 ? 'var(--red)' : undefined)}
                                                    {sum && statCell('涉及实例', sum.invalid_instances, sum.invalid_instances > 0 ? 'var(--red)' : undefined)}
                                                    {statCell('开始时间', formatDateTime(exec.created_at))}
                                                    {statCell('结束时间', formatDateTime(exec.completed_at))}
                                                    {statCell('耗时', cmdbDuration(exec.created_at, exec.completed_at))}
                                                </div>

                                                {cmdbDetailLoading && (
                                                    <div style={{marginBottom: 12, flexShrink: 0, fontSize: 13, color: 'var(--text-2)'}}>
                                                        正在加载执行明细...
                                                    </div>
                                                )}

                                                {errors && errors.length > 0 && (
                                                    <div style={{marginBottom: 12, flexShrink: 0}}>
                                                        <div className="inspect-section-label">错误列表</div>
                                                        <pre className="task-history-pre" style={{maxHeight: 'none', background: 'var(--surface-2)', padding: 12, borderRadius: 6, fontSize: 12}}>
                                                            {prettyJson(errors)}
                                                        </pre>
                                                    </div>
                                                )}

                                                {detail && results.length > 0 && (
                                                    <div style={{flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column'}}>
                                                        <div className="inspect-section-label">
                                                            无效字段明细
                                                            <span style={{fontWeight: 400, marginLeft: 8}}>
                                                                显示 {results.length} / {sum?.invalid || results.length} 条
                                                            </span>
                                                        </div>
                                                        <div style={{flex: 1, minHeight: 0, overflow: 'auto', border: '1px solid var(--border)', borderRadius: 6}}>
                                                            <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 12}}>
                                                                <thead>
                                                                <tr style={{position: 'sticky', top: 0, background: 'var(--surface-2)'}}>
                                                                    <th style={{textAlign: 'left', padding: '6px 10px', fontWeight: 500, color: 'var(--text-2)'}}>实例名称</th>
                                                                    <th style={{textAlign: 'left', padding: '6px 10px', fontWeight: 500, color: 'var(--text-2)'}}>字段</th>
                                                                    <th style={{textAlign: 'left', padding: '6px 10px', fontWeight: 500, color: 'var(--text-2)'}}>期望</th>
                                                                    <th style={{textAlign: 'left', padding: '6px 10px', fontWeight: 500, color: 'var(--text-2)'}}>实际值</th>
                                                                    <th style={{textAlign: 'left', padding: '6px 10px', fontWeight: 500, color: 'var(--text-2)'}}>结果</th>
                                                                </tr>
                                                                </thead>
                                                                <tbody>
                                                                {results.map((r) => (
                                                                    <tr key={r.id} style={{borderTop: '1px solid var(--border)'}}>
                                                                        <td style={{padding: '6px 10px', maxWidth: 180, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}
                                                                            title={r.instance_name}>{r.instance_name || r.instance_id || '—'}</td>
                                                                        <td style={{padding: '6px 10px'}}>{r.field_label || r.field_name}</td>
                                                                        <td style={{padding: '6px 10px', color: 'var(--text-2)'}}>{r.expected || '—'}</td>
                                                                        <td style={{padding: '6px 10px', maxWidth: 220, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', color: 'var(--red)'}}
                                                                            title={r.actual}>{r.actual || '—'}</td>
                                                                        <td style={{padding: '6px 10px'}}>
                                                                            <span className={`task-status-chip ${r.status === 'invalid' ? 'disabled' : 'enabled'}`}>
                                                                                {r.status === 'invalid' ? '无效' : '有效'}
                                                                            </span>
                                                                        </td>
                                                                    </tr>
                                                                ))}
                                                                </tbody>
                                                            </table>
                                                        </div>
                                                    </div>
                                                )}

                                                {detail && results.length === 0 && !cmdbDetailLoading && (
                                                    <div style={{flexShrink: 0, fontSize: 13, color: 'var(--text-2)'}}>
                                                        本次检查没有记录到无效字段，也没有更多执行明细。
                                                    </div>
                                                )}
                                            </>
                                        );
                                    })()}
                                    {activeTab === 'cmdb' && exec.error && (
                                        <div className="task-last-error" style={{marginBottom: 12, flexShrink: 0}}>
                                            错误信息：{exec.error}
                                        </div>
                                    )}
                                    {activeTab === 'cmdb' && !cmdbDetail && exec.errors && exec.errors.length > 0 && (
                                        <div style={{marginBottom: 12, flexShrink: 0}}>
                                            <div className="inspect-section-label">错误列表</div>
                                             <pre className="task-history-pre" style={{maxHeight: 'none', background: 'var(--surface-2)', padding: 12, borderRadius: 6, fontSize: 12}}>
                                                 {prettyJson(exec.errors)}
                                             </pre>
                                        </div>
                                    )}
                                    {exec.output?.lines && (
                                        <div style={{marginBottom: (exec.analysis || exec.output?.analysis_text) ? 12 : 0, flexShrink: 0}}>
                                            <div className="inspect-section-label">原始输出</div>
                                            <pre className="task-history-pre" style={{maxHeight: 'none', background: 'var(--surface-2)', padding: 12, borderRadius: 6, fontSize: 12}}>
                                                {exec.output.lines.filter(l => l.type === 'output' || l.type === 'info' || l.type === 'error').map((l, i) => l.text).join('\n')}
                                            </pre>
                                        </div>
                                    )}
                                    {(exec.analysis || exec.output?.analysis_text) && (
                                        <div style={{flexShrink: 0}}>
                                            <div className="inspect-section-label">🤖AI结论分析</div>
                                            <pre className="task-history-pre" style={{maxHeight: 'none', background: 'var(--surface-1)', padding: 12, borderRadius: 6, border: '1px solid var(--border)', fontSize: 13, lineHeight: 1.6}}>
                                                {exec.analysis || exec.output?.analysis_text}
                                            </pre>
                                        </div>
                                    )}
                                    {activeTab !== 'cmdb' && !exec.output?.lines && !exec.analysis && !exec.output?.analysis_text && exec.node_results && Object.keys(exec.node_results).length > 0 && (
                                        <div style={{flex: 1, minHeight: 0, overflow: 'auto'}}>
                                            <div className="inspect-section-label" style={{marginBottom: 8}}>节点执行详情</div>
                                            <div style={{display: 'flex', flexDirection: 'column', gap: 12}}>
                                                {Object.entries(exec.node_results).sort(([, a], [, b]) => {
                                                    const order = {start: 0, end: 9};
                                                    return (order[a.type] ?? 5) - (order[b.type] ?? 5);
                                                }).map(([nodeId, nodeResult]) => {
                                                    const nodeInfo = getNodeInfo(nodeResult.type || 'unknown');
                                                    const nodeName = nodeResult.label || nodeResult.nodeName || nodeId;
                                                    return (
                                                        <div key={nodeId} className="node-result-item">
                                                            <div className="node-result-header">
                                                                <span className="node-result-icon" style={{color: nodeInfo.color}}>{nodeInfo.icon}</span>
                                                                <span className="node-result-name">{nodeName}</span>
                                                                <span className="node-result-type">{nodeResult.type || nodeId.split('-')[0]}</span>
                                                            </div>
                                                            {nodeResult.output !== undefined && (
                                                                <pre className="node-result-output">{formatOutput(nodeResult.output)}</pre>
                                                            )}
                                                            {nodeResult.error && (
                                                                <pre className="node-result-error">{nodeResult.error}</pre>
                                                            )}
                                                        </div>
                                                    );
                                                })}
                                            </div>
                                        </div>
                                    )}
                                    {activeTab !== 'cmdb' && !exec.output?.lines && !exec.analysis && !exec.output?.analysis_text && !(exec.node_results && Object.keys(exec.node_results).length > 0) && (
                                        <div className="model-detail-field-grid" style={{flex: 1, minHeight: 0, gridTemplateColumns: '1fr 2fr', gridTemplateRows: '1fr'}}>
                                            <div style={{display: 'flex', flexDirection: 'column', background: 'var(--surface-2)', borderColor: 'var(--border)', overflow: 'hidden'}}>
                                                <span className="model-detail-field-label" style={{flexShrink: 0}}>输入参数</span>
                                                <pre className="task-history-pre" style={{flex: 1, minHeight: 0, overflow: 'auto', maxHeight: 'none', background: 'var(--surface-2)', color: 'var(--text)', border: 'none', margin: 0}}>{prettyJson(exec.input)}</pre>
                                            </div>
                                            <div style={{display: 'flex', flexDirection: 'column', background: 'var(--surface-2)', borderColor: 'var(--border)', overflow: 'hidden'}}>
                                                <span className="model-detail-field-label" style={{flexShrink: 0}}>输出结果</span>
                                                <pre className="task-history-pre" style={{flex: 1, minHeight: 0, overflow: 'auto', maxHeight: 'none', background: 'var(--surface-2)', color: 'var(--text)', border: 'none', margin: 0}}>{prettyJson(exec.output)}</pre>
                                            </div>
                                        </div>
                                    )}
                                </div>
                            );
                        })()}
                    </Modal>
                )}

                </div>

                {executions.length > 0 && (
                    <div className="pagination">
                        <span className="pagination-info">共 {total} 条，第 {page}/{totalPages} 页</span>
                        <select className="pagination-size-select"
                                value={pageSize}
                                onChange={(e) => { const v = Number(e.target.value); setPageSize(v); loadExecutions(1, v); }}>
                            <option value={10}>10 条</option>
                            <option value={20}>20 条</option>
                            <option value={50}>50 条</option>
                            <option value={100}>100 条</option>
                        </select>
                        <div>
                            <button className="btn-sm" disabled={page <= 1}
                                    onClick={() => loadExecutions(page - 1)}>上一页
                            </button>
                            <button className="btn-sm" style={{marginLeft: 8}} disabled={page >= totalPages}
                                    onClick={() => loadExecutions(page + 1)}>下一页
                            </button>
                        </div>
                    </div>
                )}
                </div>
            </div>
        </div>
    );
}
