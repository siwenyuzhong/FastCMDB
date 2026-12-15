import React, {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {Navigate, useLocation, useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';
import AppSidebar from '../components/AppSidebar';
import Modal from '../components/Modal';

// ─── 常量与样式 ───────────────────────────────────────────────────────────────

const cardsGridStyle = {
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fill, minmax(280px, 1fr))',
    gap: 16,
};

// 页面内容统一包裹容器（参照主机管理页：单层边线卡片，内部整体滚动）
const pagePanelStyle = {
    background: 'var(--surface)',
    border: '1px solid var(--border-2)',
    borderRadius: 12,
    flex: 1,
    minHeight: 0,
    overflowY: 'auto',
    display: 'flex',
    flexDirection: 'column',
};

const inputStyle = {
    width: '100%',
    padding: '8px 10px',
    borderRadius: 6,
    border: '1px solid var(--border-2)',
    background: 'var(--surface-2)',
    color: 'var(--text)',
    fontSize: 13,
    fontFamily: 'inherit',
    lineHeight: '1.35',
    boxSizing: 'border-box',
};

const selectStyle = {
    ...inputStyle,
    appearance: 'none',
    WebkitAppearance: 'none',
    MozAppearance: 'none',
    cursor: 'pointer',
    paddingRight: 30,
    backgroundImage: "url(\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 16 16' fill='%236e6e82'%3E%3Cpath d='M4 6l4 4 4-4'/%3E%3C/svg%3E\")",
    backgroundRepeat: 'no-repeat',
    backgroundPosition: 'right 10px center',
};

const tableStyle = {
    width: '100%',
    borderCollapse: 'collapse',
    fontSize: 13,
};

const thStyle = {
    textAlign: 'left',
    padding: '8px 10px',
    borderBottom: '1px solid var(--border-2)',
    color: 'var(--text-3)',
    fontWeight: 500,
    whiteSpace: 'nowrap',
};

const tdStyle = {
    padding: '8px 10px',
    borderBottom: '1px solid var(--border-1, var(--border-2))',
    verticalAlign: 'middle',
};

const STATUS_META = {
    pending: {label: '待审批', color: '#f59e0b'},
    approved: {label: '待执行', color: '#3b82f6'},
    executing: {label: '执行中', color: '#3b82f6'},
    success: {label: '执行成功', color: '#22c55e'},
    failed: {label: '执行失败', color: '#ef4444'},
    rejected: {label: '已驳回', color: '#9ca3af'},
    cancelled: {label: '已撤回', color: '#9ca3af'},
};

const LOG_ACTION_LABEL = {
    created: '提交申请',
    feishu_sent: '飞书通知已发送',
    feishu_failed: '飞书通知发送失败',
    feishu_skipped: '跳过飞书通知',
    feishu_warn: '飞书配置提示',
    approved: '审批通过',
    rejected: '审批驳回',
    cancelled: '申请人撤回',
    executing: '开始自动执行',
    execute_success: '自动执行成功',
    execute_failed: '自动执行失败',
    retried: '发起重试',
};

// 留痕时间线动作图标
const LOG_ACTION_ICON = {
    created: {icon: 'bi bi-pencil-square', color: '#6366f1'},
    feishu_sent: {icon: 'bi bi-chat-left-check', color: '#22c55e'},
    feishu_failed: {icon: 'bi bi-chat-left-x', color: '#ef4444'},
    feishu_skipped: {icon: 'bi bi-chat-left-dots', color: '#9ca3af'},
    feishu_warn: {icon: 'bi bi-chat-left-exclamation', color: '#f59e0b'},
    approved: {icon: 'bi bi-patch-check', color: '#22c55e'},
    rejected: {icon: 'bi bi-x-octagon', color: '#ef4444'},
    cancelled: {icon: 'bi bi-slash-circle', color: '#9ca3af'},
    executing: {icon: 'bi bi-arrow-repeat', color: '#3b82f6'},
    execute_success: {icon: 'bi bi-check2-circle', color: '#22c55e'},
    execute_failed: {icon: 'bi bi-exclamation-triangle', color: '#ef4444'},
    retried: {icon: 'bi bi-bootstrap-reboot', color: '#3b82f6'},
};

function Field({label, required, children}) {
    return (
        <label style={{display: 'flex', flexDirection: 'column', gap: 6}}>
            <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                {label}{required && <span style={{color: '#ef4444'}}> *</span>}
            </span>
            {children}
        </label>
    );
}

function StatusBadge({status}) {
    const meta = STATUS_META[status] || {label: status || '-', color: 'var(--text-3)'};
    return (
        <span style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: 5,
            padding: '2px 9px',
            borderRadius: 999,
            fontSize: 12,
            color: meta.color,
            border: `1px solid ${meta.color}55`,
            background: `${meta.color}14`,
            whiteSpace: 'nowrap',
        }}>
            <span style={{width: 6, height: 6, borderRadius: '50%', background: meta.color}}/>
            {meta.label}
        </span>
    );
}

// 从 FortiGate 原始快照中提取可读字段（下划线字段为服务端规范化值）
function snapVal(policy, underscoreKey, rawKeys) {
    if (!policy) return '';
    if (policy[underscoreKey]) return String(policy[underscoreKey]);
    for (const k of rawKeys || []) {
        const v = policy[k];
        if (typeof v === 'string' && v) return v;
        if (Array.isArray(v)) {
            const parts = v.map(i => (i && (i.subnet || i.name)) || '').filter(Boolean);
            if (parts.length) return parts.join(', ');
        }
    }
    if (policy._source_snapshot) return snapVal(policy._source_snapshot, underscoreKey, rawKeys);
    return '';
}

function policySummary(p) {
    // p 可能是 FortiGate 列表接口（下划线规范化字段）或工单快照（FortiGate 原始字段）
    return {
        seq: p.seq_num ?? p['seq-num'] ?? '',
        status: p.status ?? '',
        source: p.source || snapVal(p, '_source', ['src']),
        destination: p.destination || snapVal(p, '_destination', ['dst']),
        gateway: p.gateway || snapVal(p, '_gateway', ['gateway']),
        outputDevice: p.output_device || snapVal(p, '_output_device', ['output-device']),
        comments: p.comments || snapVal(p, '_comments', ['comments']),
    };
}

function useApi(cmdbBase) {
    return useCallback(async (path, opts = {}) => {
        const token = getStoredAuthToken();
        const resp = await fetch(`${cmdbBase}/api${path}`, {
            ...opts,
            headers: {
                'Content-Type': 'application/json',
                ...(token ? {Authorization: `Bearer ${token}`} : {}),
                ...(opts.headers || {}),
            },
        });
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok) throw new Error(data.error || `请求失败 HTTP ${resp.status}`);
        return data;
    }, [cmdbBase]);
}

// ─── 申请工单弹窗 ─────────────────────────────────────────────────────────────

function ApplyModal({open, onClose, target, defaultApplicant, onSubmitted}) {
    // target: {policy: FortiGatePolicy, action: 'disable'|'enable', device: FirewallDevice}
    const [purpose, setPurpose] = useState('');
    const [priority, setPriority] = useState('普通');
    const [remark, setRemark] = useState('');
    const [error, setError] = useState('');
    const [submitting, setSubmitting] = useState(false);
    const [result, setResult] = useState(null);
    const api = useApi(useMemo(() => getCmdbApiBase(), []));

    useEffect(() => {
        if (!open) return;
        setPurpose('');
        setPriority('普通');
        setRemark('');
        setError('');
        setSubmitting(false);
        setResult(null);
    }, [open, target]);

    const summary = target?.policy ? policySummary(target.policy) : null;
    const actionName = target?.action === 'enable' ? '启用' : '禁用';

    const handleSubmit = async () => {
        if (!purpose.trim()) {
            setError('请填写申请事由');
            return;
        }
        setSubmitting(true);
        setError('');
        try {
            const data = await api('/ops-workorders', {
                method: 'POST',
                body: JSON.stringify({
                    category_key: 'firewall-policy-route',
                    action: target.action,
                    seq_num: target.policy.seq_num,
                    device_instance_id: target.device?.instance_id || '',
                    priority,
                    purpose: purpose.trim(),
                    remark: remark.trim(),
                    policy: target.policy,
                }),
            });
            setResult(data);
            onSubmitted?.();
        } catch (e) {
            setError(e.message);
        } finally {
            setSubmitting(false);
        }
    };

    const footer = result ? (
        <button className="idc-btn idc-btn-primary" onClick={onClose}>完成</button>
    ) : (
        <>
            <button className="btn" onClick={onClose} disabled={submitting}>取消</button>
            <button className="btn" onClick={handleSubmit} disabled={submitting}>
                <i className="bi bi-send"/> {submitting ? '提交中…' : '提交申请'}
            </button>
        </>
    );

    return (
        <Modal open={open} onClose={onClose} title={`防火墙策略路由${actionName}申请`} width={640} footer={footer}>
            {result ? (
                <div style={{padding: '20px 8px', textAlign: 'center'}}>
                    <div style={{fontSize: 36, marginBottom: 12}}>
                        <i className="bi bi-check-circle" style={{color: '#22c55e'}}/>
                    </div>
                    <h3 style={{margin: '0 0 8px', fontSize: 16}}>工单 {result.workorder?.order_no} 已创建</h3>
                    <p style={{margin: 0, color: 'var(--text-3)', fontSize: 13, lineHeight: 1.7}}>
                        系统正在向审批人发送飞书通知，发送结果记录在工单操作日志中。<br/>
                        审批人点击飞书卡片按钮回到本平台审批，通过后自动执行「{actionName}」操作。
                    </p>
                </div>
            ) : (
                <div>
                    {summary && (
                        <div style={{
                            padding: '10px 14px',
                            borderRadius: 8,
                            background: 'var(--surface-2)',
                            border: '1px solid var(--border-2)',
                            marginBottom: 14,
                            fontSize: 13,
                            lineHeight: 2,
                        }}>
                            <div style={{fontWeight: 600, marginBottom: 2}}>
                                <i className="bi bi-router"/> {target?.device?.name || '目标设备'}
                                {target?.device?.belong_net && (
                                    <span style={{fontWeight: 400, color: 'var(--text-3)', fontSize: 12, marginLeft: 8}}>
                                        {target.device.belong_net} · {target.device.base_url}
                                    </span>
                                )}
                            </div>
                            <div style={{fontWeight: 600, margin: '6px 0 2px'}}>
                                目标策略路由 seq={summary.seq}
                                <span style={{
                                    marginLeft: 8,
                                    fontSize: 12,
                                    color: summary.status === 'enable' ? '#22c55e' : '#9ca3af',
                                }}>当前 {summary.status === 'enable' ? '已启用' : '已禁用'}</span>
                            </div>
                            <div style={{color: 'var(--text-3)'}}>
                                源地址 {summary.source || '-'} ｜ 目的地址 {summary.destination || '-'}<br/>
                                下一跳网关 {summary.gateway || '-'} ｜ 出接口 {summary.outputDevice || '-'}
                                {summary.comments && <> ｜ 备注 {summary.comments}</>}
                            </div>
                        </div>
                    )}
                    <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '14px 16px'}}>
                        <Field label="申请人">
                            <input value={defaultApplicant || ''} readOnly style={{...inputStyle, opacity: 0.7}}/>
                        </Field>
                        <Field label="优先级">
                            <select value={priority} onChange={e => setPriority(e.target.value)} style={selectStyle}>
                                <option>普通</option>
                                <option>紧急</option>
                            </select>
                        </Field>
                        <div style={{gridColumn: '1 / -1'}}>
                            <Field label="申请事由" required>
                                <textarea value={purpose} onChange={e => setPurpose(e.target.value)} rows={3}
                                          placeholder={`请说明${actionName}该策略路由的业务原因，便于审批人判断`}
                                          style={{...inputStyle, resize: 'vertical'}}/>
                            </Field>
                        </div>
                        <div style={{gridColumn: '1 / -1'}}>
                            <Field label="备注">
                                <input value={remark} onChange={e => setRemark(e.target.value)}
                                       placeholder="补充说明（可选）" style={inputStyle}/>
                            </Field>
                        </div>
                    </div>
                    {error && (
                        <div style={{
                            marginTop: 12,
                            padding: '8px 12px',
                            borderRadius: 6,
                            background: 'rgba(239,68,68,0.1)',
                            color: '#ef4444',
                            fontSize: 12,
                        }}>{error}</div>
                    )}
                </div>
            )}
        </Modal>
    );
}

// ─── 工单详情 / 审批弹窗 ──────────────────────────────────────────────────────

function DetailModal({open, onClose, orderId, onChanged}) {
    const api = useApi(useMemo(() => getCmdbApiBase(), []));
    const [detail, setDetail] = useState(null);
    const [error, setError] = useState('');
    const [loading, setLoading] = useState(false);
    const [comment, setComment] = useState('');
    const [busy, setBusy] = useState('');

    const fetchDetail = useCallback(async () => {
        if (!orderId) return;
        setLoading(true);
        setError('');
        try {
            const data = await api(`/ops-workorders/${orderId}`);
            setDetail(data);
        } catch (e) {
            setError(e.message);
            setDetail(null);
        } finally {
            setLoading(false);
        }
    }, [api, orderId]);

    useEffect(() => {
        if (open && orderId) {
            setComment('');
            fetchDetail();
        }
    }, [open, orderId, fetchDetail]);

    // 工单处于「待执行/执行中」时自动轮询；检测到转入终态时通知父组件刷新列表与策略表
    const liveStatus = detail?.workorder?.status;
    const onChangedRef = useRef(onChanged);
    useEffect(() => { onChangedRef.current = onChanged; });
    const wasLiveRef = useRef(false);
    useEffect(() => {
        if (!open || !orderId) { wasLiveRef.current = false; return; }
        const live = liveStatus === 'approved' || liveStatus === 'executing';
        // 上一轮还在执行中、本轮已是终态 → 主动刷一次，无需手动刷新页面
        if (wasLiveRef.current && !live && detail) onChangedRef.current?.();
        wasLiveRef.current = live;
        if (!live) return;
        const timer = setInterval(fetchDetail, 2500);
        return () => clearInterval(timer);
    }, [open, orderId, liveStatus, detail, fetchDetail]);

    const act = async (path, body, key) => {
        setBusy(key);
        setError('');
        try {
            await api(path, {method: 'POST', body: JSON.stringify(body || {})});
            await fetchDetail();
            onChanged?.();
        } catch (e) {
            setError(e.message);
        } finally {
            setBusy('');
        }
    };

    const o = detail?.workorder;
    const snap = o?.policy_snapshot;
    const summary = snap ? policySummary(snap) : null;
    const actionName = o?.action === 'enable' ? '启用' : '禁用';

    const footer = o ? (
        <div style={{display: 'flex', gap: 8, alignItems: 'center', width: '100%'}}>
            {detail.can_cancel && (
                <button className="btn" disabled={busy === 'cancel'}
                        onClick={() => act(`/ops-workorders/${o.id}/cancel`, {}, 'cancel')}>
                    <i className="bi bi-slash-circle"/> 撤回工单
                </button>
            )}
            {detail.can_retry && (
                <button className="btn" disabled={busy === 'retry'}
                        onClick={() => act(`/ops-workorders/${o.id}/retry`, {}, 'retry')}>
                    <i className="bi bi-bootstrap-reboot"/> 重新执行
                </button>
            )}
            {detail.can_approve && (
                <>
                    <button className="btn" disabled={busy === 'reject'}
                            style={{color: '#ef4444', borderColor: '#ef444455'}}
                            onClick={() => act(`/ops-workorders/${o.id}/review`, {decision: 'reject', comment}, 'reject')}>
                        <i className="bi bi-x-circle"/> 驳回
                    </button>
                    <button className="idc-btn idc-btn-primary" disabled={busy === 'approve'}
                            onClick={() => act(`/ops-workorders/${o.id}/review`, {decision: 'approve', comment}, 'approve')}>
                        <i className="bi bi-check-circle"/> {busy === 'approve' ? '处理中…' : '通过并执行'}
                    </button>
                </>
            )}
            <div style={{flex: 1}}/>
            <button className="btn" onClick={onClose}>关闭</button>
        </div>
    ) : null;

    return (
        <Modal open={open} onClose={onClose}
               title={o ? `工单 ${o.order_no}` : '工单详情'}
               width={720} footer={footer}>
            {loading && !detail && <div className="loading-container"><div className="loading-spinner"/></div>}
            {error && !detail && (
                <div style={{color: '#ef4444', fontSize: 13, padding: 12}}>{error}</div>
            )}
            {o && (
                <div>
                    <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '10px 20px', fontSize: 13}}>
                        {[
                            ['状态', <StatusBadge status={o.status}/>],
                            ['操作类型', `${actionName}防火墙策略路由`],
                            ['申请人', o.applicant],
                            ['优先级', o.priority],
                            ['防火墙设备', `${o.device_name || '-'}${o.device_url ? `（${o.device_url}）` : ''}`],
                            ['提交时间', o.created_at],
                        ].map(([k, v], i) => (
                            <div key={i} style={{display: 'flex', gap: 8, minWidth: 0}}>
                                <span style={{color: 'var(--text-3)', flexShrink: 0, width: 70}}>{k}</span>
                                <span style={{overflow: 'hidden', textOverflow: 'ellipsis'}}>{v}</span>
                            </div>
                        ))}
                        <div style={{display: 'flex', gap: 8, gridColumn: '1 / -1'}}>
                            <span style={{color: 'var(--text-3)', flexShrink: 0, width: 70}}>申请事由</span>
                            <span>{o.purpose}</span>
                        </div>
                        {o.remark && (
                            <div style={{display: 'flex', gap: 8, gridColumn: '1 / -1'}}>
                                <span style={{color: 'var(--text-3)', flexShrink: 0, width: 70}}>备注</span>
                                <span>{o.remark}</span>
                            </div>
                        )}
                    </div>

                    {summary && summary.seq !== '' && (
                        <div style={{
                            marginTop: 14,
                            padding: '10px 14px',
                            borderRadius: 8,
                            background: 'var(--surface-2)',
                            border: '1px solid var(--border-2)',
                            fontSize: 12.5,
                            color: 'var(--text-3)',
                            lineHeight: 1.9,
                        }}>
                            <div style={{fontWeight: 600, color: 'var(--text)'}}>申请时的策略路由快照</div>
                            源地址 {summary.source || '-'} ｜ 目的 {summary.destination || '-'} ｜
                            网关 {summary.gateway || '-'} ｜ 出接口 {summary.outputDevice || '-'} ｜
                            提交时状态 {summary.status === 'enable' ? '已启用' : summary.status === 'disable' ? '已禁用' : summary.status || '-'}
                        </div>
                    )}

                    {o.execute_result && (
                        <div style={{
                            marginTop: 10,
                            padding: '8px 12px',
                            borderRadius: 6,
                            fontSize: 12.5,
                            background: o.status === 'failed' ? 'rgba(239,68,68,0.08)' : 'rgba(34,197,94,0.08)',
                            color: o.status === 'failed' ? '#ef4444' : '#22c55e',
                        }}>
                            执行结果：{o.execute_result}
                        </div>
                    )}

                    {detail.can_approve && (
                        <div style={{marginTop: 14}}>
                            <Field label="审批意见（驳回时必填）">
                                <input value={comment} onChange={e => setComment(e.target.value)}
                                       placeholder="填写审批意见（可选）" style={inputStyle}/>
                            </Field>
                        </div>
                    )}
                    {o.review_note && o.reviewed_by && (
                        <div style={{marginTop: 10, fontSize: 12.5, color: 'var(--text-3)'}}>
                            <i className="bi bi-person-check"/> {o.reviewed_by} 于 {o.reviewed_at} 处理：{o.review_note}
                        </div>
                    )}

                    <div style={{marginTop: 16}}>
                        <div style={{fontSize: 13, fontWeight: 600, marginBottom: 10}}>
                            <i className="bi bi-clock-history"/> 操作留痕
                        </div>
                        <div style={{display: 'flex', flexDirection: 'column', gap: 0}}>
                            {(detail.logs || []).map((l, i, arr) => {
                                const meta = LOG_ACTION_ICON[l.action] || {icon: 'bi bi-dot', color: 'var(--text-3)'};
                                return (
                                    <div key={l.id} style={{display: 'flex', gap: 10, fontSize: 12.5, position: 'relative'}}>
                                        <div style={{
                                            display: 'flex', flexDirection: 'column', alignItems: 'center', width: 18,
                                        }}>
                                            <i className={meta.icon} style={{color: meta.color, fontSize: 14, lineHeight: '18px'}}/>
                                            {i < arr.length - 1 && <div style={{flex: 1, width: 1, background: 'var(--border-2)'}}/>}
                                        </div>
                                        <div style={{paddingBottom: 12, minWidth: 0, flex: 1}}>
                                            <div>
                                                <span style={{fontWeight: 600, color: meta.color}}>
                                                    {LOG_ACTION_LABEL[l.action] || l.action}
                                                </span>
                                                <span style={{color: 'var(--text-3)', marginLeft: 8}}>
                                                    {l.operator || '系统'} · {l.created_at}
                                                </span>
                                            </div>
                                            {l.detail && (
                                                <div style={{color: 'var(--text-3)', marginTop: 2, wordBreak: 'break-all'}}>
                                                    {l.detail}
                                                </div>
                                            )}
                                        </div>
                                    </div>
                                );
                            })}
                            {(detail.logs || []).length === 0 && (
                                <div style={{color: 'var(--text-3)', fontSize: 12.5}}>暂无操作记录</div>
                            )}
                        </div>
                    </div>
                </div>
            )}
        </Modal>
    );
}

// ─── 分类页面：防火墙策略路由工单 ─────────────────────────────────────────────

function FirewallPolicyRoutePage({cmdbBase, current, user}) {
    const api = useApi(cmdbBase);
    const location = useLocation();
    const navigate = useNavigate();

    const [policies, setPolicies] = useState(null);
    const [policiesError, setPoliciesError] = useState('');
    const [policiesLoading, setPoliciesLoading] = useState(false);
    const [orders, setOrders] = useState([]);
    const [ordersLoading, setOrdersLoading] = useState(false);
    const [statusFilter, setStatusFilter] = useState('');
    const [applyTarget, setApplyTarget] = useState(null);
    const [detailId, setDetailId] = useState(null);
    const [cfgStatus, setCfgStatus] = useState(null);
    const [devices, setDevices] = useState([]);
    const [device, setDevice] = useState('');
    const [testResult, setTestResult] = useState(null);
    const [testing, setTesting] = useState(false);

    // 飞书卡片跳转链接：/ops-workorder/firewall-policy-route?order=<工单ID>
    const orderParam = useMemo(() => new URLSearchParams(location.search).get('order'), [location.search]);
    useEffect(() => {
        if (orderParam) {
            setDetailId(orderParam);
            navigate(location.pathname, {replace: true});
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [orderParam]);

    const currentDevice = useMemo(
        () => devices.find(d => (d.instance_id || '__fallback__') === device) || null,
        [devices, device],
    );

    // 请求序号 + AbortController：切换设备后，在途的旧设备请求立即作废，
    // 其迟到返回的错误/结果一律丢弃，不再覆盖新设备的展示。
    const policySeq = useRef(0);
    const policyAbort = useRef(null);
    const bootQueried = useRef(false);

    const cancelPolicyFetch = useCallback(() => {
        policySeq.current += 1;
        if (policyAbort.current) {
            policyAbort.current.abort();
            policyAbort.current = null;
        }
    }, []);

    const fetchPolicies = useCallback(async (deviceId) => {
        cancelPolicyFetch();          // 作废在途请求
        const seq = policySeq.current;
        if (!deviceId) {
            setPolicies(null);
            setPoliciesError('');
            setPoliciesLoading(false);
            return;
        }
        setPoliciesLoading(true);
        setPoliciesError('');
        const ctrl = new AbortController();
        policyAbort.current = ctrl;
        try {
            const qs = deviceId === '__fallback__' ? '' : `?device=${encodeURIComponent(deviceId)}`;
            const data = await api(`/fortigate/policies${qs}`, {signal: ctrl.signal});
            if (seq !== policySeq.current) return;   // 已被更新的查询取代
            setPolicies(data.items || []);
        } catch (e) {
            if (seq !== policySeq.current || e?.name === 'AbortError') return;
            setPolicies([]);
            setPoliciesError(e.message);
        } finally {
            if (seq === policySeq.current) setPoliciesLoading(false);
            if (policyAbort.current === ctrl) policyAbort.current = null;
        }
    }, [api, cancelPolicyFetch]);

    const fetchOrders = useCallback(async () => {
        setOrdersLoading(true);
        try {
            const qs = statusFilter ? `&status=${statusFilter}` : '';
            const data = await api(`/ops-workorders?category_key=${current.key}&page=1&per_page=50${qs}`);
            setOrders(data.items || []);
        } catch (e) {
            console.error('fetch ops workorders:', e);
        } finally {
            setOrdersLoading(false);
        }
    }, [api, current.key, statusFilter]);

    // 审批通过后执行在服务端异步进行（页面刷新不会中断任务）；
    // 列表里存在「待执行/执行中」工单时静默轮询，自动刷出终态，无需手动刷新页面。
    const hasLiveOrder = useMemo(
        () => (orders || []).some(o => o.status === 'approved' || o.status === 'executing'),
        [orders],
    );
    const refreshOrdersSilent = useCallback(async () => {
        try {
            const qs = statusFilter ? `&status=${statusFilter}` : '';
            const data = await api(`/ops-workorders?category_key=${current.key}&page=1&per_page=50${qs}`);
            setOrders(data.items || []);
        } catch { /* 轮询失败忽略，等下一轮 */ }
    }, [api, current.key, statusFilter]);
    useEffect(() => {
        if (!hasLiveOrder) return;
        const timer = setInterval(refreshOrdersSilent, 3000);
        return () => clearInterval(timer);
    }, [hasLiveOrder, refreshOrdersSilent]);

    const fetchCfgStatus = useCallback(async () => {
        try {
            const data = await api('/ops-workorders/config-status');
            setCfgStatus(data);
            const ds = (data.firewall_devices || []).map(d => ({
                ...d,
                key: d.instance_id || '__fallback__',
            }));
            setDevices(ds);
            setDevice(prev => {
                if (prev && ds.some(d => d.key === prev)) return prev;
                const withOwnToken = ds.find(d => d.ready && d.token_source === 'instance');
                const firstReady = withOwnToken || ds.find(d => d.ready);
                return firstReady ? firstReady.key : (ds[0]?.key || '');
            });
        } catch {
            // 无权限或后端异常时不阻塞页面
        }
    }, [api]);

    useEffect(() => {
        fetchOrders();
        fetchCfgStatus();
    }, [fetchOrders, fetchCfgStatus]);

    // 仅首次进入自动查询一次；此后切换设备清空结果，由「查询策略路由」按钮手动触发，
    // 避免不可达设备在切过来时占住 15s 超时导致页面一直出不来结果。
    useEffect(() => {
        if (!bootQueried.current && device) {
            bootQueried.current = true;
            fetchPolicies(device);
        }
    }, [device, fetchPolicies]);

    const handleDeviceChange = (key) => {
        if (key === device) return;
        setDevice(key);
        cancelPolicyFetch();          // 丢弃在途旧请求
        setPolicies(null);
        setPoliciesError('');
        setPoliciesLoading(false);
    };

    const testFeishu = async () => {
        setTesting(true);
        setTestResult(null);
        try {
            const data = await api('/ops-workorders/test-feishu', {method: 'POST', body: '{}'});
            setTestResult(data.results || []);
        } catch (e) {
            setTestResult([{success: false, error: e.message}]);
        } finally {
            setTesting(false);
            fetchCfgStatus();
        }
    };

    const readyDevices = devices.filter(d => d.ready);
    const missingCfg = cfgStatus && (!cfgStatus.fortigate_configured || !cfgStatus.feishu_app_configured || !cfgStatus.feishu_approvers?.length || !cfgStatus.cmdb_base_url);

    return (
        <div className="idc-page" style={{overflow: 'visible'}}>
            <div className="idc-header" style={{display: 'flex', alignItems: 'center', gap: 12}}>
                <div className="idc-header-left">
                    <h1 style={{margin: 0, whiteSpace: 'nowrap'}}>
                        <i className={current.icon || 'bi bi-router'}/> {current.name}
                    </h1>
                </div>
                <div style={{flex: 1}}/>
                <button className="idc-btn" onClick={() => navigate('/ops-workorder')}>
                    返回
                </button>
                <button className="idc-btn" onClick={() => {
                    fetchPolicies(device);
                    fetchOrders();
                }}>
                    <i className="bi bi-arrow-repeat"/> 刷新
                </button>
                <button className="idc-btn" onClick={testFeishu} disabled={testing}
                        title="按当前配置向审批人发送一张测试卡片，用于验证飞书通知链路">
                    <i className="bi bi-send"/> {testing ? '发送中…' : '测试飞书通知'}
                </button>
            </div>
            {/* 配置状态提示条（紧跟标题，不再显示分类描述） */}
            {cfgStatus && (
                <div style={{
                    marginTop: 14,
                    padding: '10px 14px',
                    borderRadius: 8,
                    fontSize: 12.5,
                    lineHeight: 1.9,
                    border: `1px solid ${missingCfg ? 'rgba(245,158,11,0.4)' : 'rgba(34,197,94,0.35)'}`,
                    background: missingCfg ? 'rgba(245,158,11,0.07)' : 'rgba(34,197,94,0.07)',
                }}>
                    <div>
                        <i className={`bi ${cfgStatus.firewall_model_found ? 'bi-check-circle' : 'bi-info-circle'}`}
                           style={{color: cfgStatus.firewall_model_found ? '#22c55e' : '#6b7280'}}/>
                        {' '}防火墙模型：{cfgStatus.firewall_model_name || '未找到（使用配置兜底设备）'}（{devices.length} 台 / 可操作 {readyDevices.length} 台）
                        <i className={`bi ${cfgStatus.feishu_app_configured ? 'bi-check-circle' : 'bi-exclamation-circle'}`}
                           style={{color: cfgStatus.feishu_app_configured ? '#22c55e' : '#f59e0b', marginLeft: 14}}/> 飞书应用凭证
                        <i className={`bi ${cfgStatus.feishu_approvers?.length ? 'bi-check-circle' : 'bi-exclamation-circle'}`}
                           style={{color: cfgStatus.feishu_approvers?.length ? '#22c55e' : '#f59e0b', marginLeft: 14}}/> 审批人飞书 ID（{cfgStatus.feishu_approvers?.length || 0} 个）
                        <i className={`bi ${cfgStatus.cmdb_base_url ? 'bi-check-circle' : 'bi-exclamation-circle'}`}
                           style={{color: cfgStatus.cmdb_base_url ? '#22c55e' : '#f59e0b', marginLeft: 14}}/> CMDB 跳转地址
                    </div>
                    {missingCfg && (
                        <div style={{color: 'var(--text-3)', marginTop: 2}}>
                            部分配置未填写，工单仍可提交，但相应环节（路由查询 / 飞书通知）会被跳过并留痕。
                            请到 <a href="/platform-config/system-config" style={{color: 'var(--accent)'}}>配置管理</a>
                            完善「飞书配置」与「运维工单」两项配置。
                        </div>
                    )}
                    <details style={{marginTop: 6, color: 'var(--text-3)'}}>
                        <summary style={{cursor: 'pointer', userSelect: 'none', color: 'var(--text-2)'}}>
                            <i className="bi bi-question-circle"/> 防火墙模型字段说明（策略路由查询依赖）
                        </summary>
                        <div style={{marginTop: 6, lineHeight: 1.8, paddingLeft: 2}}>
                            <div>在「模型数据 - 防火墙」模型中为每台设备维护以下字段，系统会自动读取用于查询策略路由：</div>
                            <div>• <b>管理地址</b>（二选一）：字段名可用 <code>API地址</code> / <code>api_base_url</code> / <code>访问地址</code>（填写完整地址，如 <code>https://10.x.x.x:8443</code>）；或填写 <code>管理IP</code>（可选配合 <code>管理端口</code>、<code>协议</code>）。</div>
                            <div>• <b>认证Token</b>（必填才能查询）：字段名可用 <code>认证Token</code> / <code>token</code> / <code>api_token</code>。</div>
                            <div>• <b>可选</b>：<code>代理</code>（api_proxy/proxy）、<code>VDOM</code>、<code>厂商</code>（需包含 FortiGate 才可操作）、<code>设备名称</code>、<code>所属网络</code>。</div>
                            <div style={{marginTop: 4}}>未在实例中填写 Token 时，可在「配置管理 - 运维工单」中配置全局兜底 Token（仅作为缺省，不会下发到前端）。</div>
                        </div>
                    </details>
                    {testResult && (
                        <div style={{marginTop: 6, color: 'var(--text-3)'}}>
                            测试结果：{testResult.map((t, i) => (
                                <span key={i} style={{marginRight: 12}}>
                                    <i className={`bi ${t.success ? 'bi-check-circle' : 'bi-x-circle'}`}
                                       style={{color: t.success ? '#22c55e' : '#ef4444'}}/>
                                    {' '}{t.receive_id || '目标'}{t.success ? ' 发送成功' : ` 失败：${t.error || t.feishu_msg || JSON.stringify(t)}`.slice(0, 120)}
                                </span>
                            ))}
                        </div>
                    )}
                </div>
            )}

            {/* 防火墙策略路由查询 */}
            <div style={{marginTop: 18, display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap'}}>
                <h2 style={{margin: 0, fontSize: 14}}>
                    <i className="bi bi-diagram-3"/> 防火墙策略路由查询
                </h2>
                <select value={device} onChange={e => handleDeviceChange(e.target.value)} style={{...selectStyle, width: 300}}>
                    {devices.length === 0 && <option value="">无设备（请先在模型数据维护防火墙）</option>}
                    {devices.map(d => (
                        <option key={d.key} value={d.key} disabled={!d.supported}>
                            {d.name}{d.belong_net ? ` · ${d.belong_net}` : ''}{d.ip ? ` (${d.ip})` : ''}
                            {!d.supported ? ' · 暂不支持' : !d.has_token ? ' · 缺Token' : ''}
                        </option>
                    ))}
                </select>
                <button className="idc-btn" onClick={() => fetchPolicies(device)}
                        disabled={policiesLoading || !device || !currentDevice?.base_url}
                        title={currentDevice?.ready ? '查询所选设备的策略路由' : '该设备缺少地址或Token，无法查询'}>
                    <i className={`bi ${policiesLoading ? 'bi-hourglass-split' : 'bi-search'}`}/>
                    {' '}{policiesLoading ? '查询中…' : '查询策略路由'}
                </button>
                {currentDevice && (
                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                        <i className="bi bi-hdd-network"/> {currentDevice.base_url || '未解析到管理地址'}
                        {currentDevice.provider && ` · ${currentDevice.provider}`}
                        {currentDevice.token_source === 'fallback' && ' · Token来自全局兜底'}
                    </span>
                )}
                <div style={{flex: 1}}/>
                {policiesLoading && <div className="loading-spinner" style={{width: 16, height: 16}}/>}
            </div>
            {policiesError && (
                <div style={{
                    marginTop: 10,
                    padding: '10px 14px',
                    borderRadius: 8,
                    fontSize: 12.5,
                    lineHeight: 1.8,
                    background: 'rgba(239,68,68,0.08)',
                    color: '#ef4444',
                }}>
                    <i className="bi bi-exclamation-triangle"/> {policiesError}
                </div>
            )}
            {!policiesError && (
                <div style={{marginTop: 10, overflowX: 'auto', border: '1px solid var(--border-2)', borderRadius: 10}}>
                    <table style={tableStyle}>
                        <thead>
                        <tr>
                            {['序号', '状态', '动作', '源地址', '目的地址', '下一跳网关', '出接口', '备注', '操作'].map(h => (
                                <th key={h} style={thStyle}>{h}</th>
                            ))}
                        </tr>
                        </thead>
                        <tbody>
                        {(policies || []).map(p => (
                            <tr key={p.seq_num}>
                                <td style={tdStyle}>{p.seq_num}</td>
                                <td style={tdStyle}>
                                    <span style={{color: p.status === 'enable' ? '#22c55e' : '#9ca3af'}}>
                                        <i className={`bi ${p.status === 'enable' ? 'bi-toggle-on' : 'bi-toggle-off'}`}/>
                                        {' '}{p.status === 'enable' ? '启用' : '禁用'}
                                    </span>
                                </td>
                                <td style={tdStyle}>{p.action}</td>
                                <td style={tdStyle}>{p.source || '-'}</td>
                                <td style={tdStyle}>{p.destination || '-'}</td>
                                <td style={tdStyle}>{p.gateway || '-'}</td>
                                <td style={tdStyle}>{p.output_device || '-'}</td>
                                <td style={{...tdStyle, maxWidth: 160, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}
                                    title={p.comments}>{p.comments || '-'}</td>
                                <td style={tdStyle}>
                                    {p.status === 'enable' ? (
                                        <button className="btn" style={{fontSize: 12, padding: '3px 10px', color: '#ef4444'}}
                                                disabled={!currentDevice?.ready}
                                                onClick={() => setApplyTarget({policy: p, action: 'disable', device: currentDevice})}>
                                            <i className="bi bi-slash-circle"/> 申请禁用
                                        </button>
                                    ) : (
                                        <button className="btn" style={{fontSize: 12, padding: '3px 10px', color: '#22c55e'}}
                                                disabled={!currentDevice?.ready}
                                                onClick={() => setApplyTarget({policy: p, action: 'enable', device: currentDevice})}>
                                            <i className="bi bi-play-circle"/> 申请启用
                                        </button>
                                    )}
                                </td>
                            </tr>
                        ))}
                        {policies !== null && policies.length === 0 && !policiesLoading && (
                            <tr>
                                <td colSpan={9} style={{...tdStyle, textAlign: 'center', color: 'var(--text-3)', padding: 24}}>
                                    暂无策略路由数据
                                </td>
                            </tr>
                        )}
                        {policies === null && !policiesError && (
                            <tr>
                                <td colSpan={9} style={{...tdStyle, textAlign: 'center', color: 'var(--text-3)', padding: 24}}>
                                    {policiesLoading ? '正在查询防火墙…' : '已切换设备，点击「查询策略路由」加载该设备的数据'}
                                </td>
                            </tr>
                        )}
                        </tbody>
                    </table>
                </div>
            )}

            {/* 工单列表 */}
            <div style={{marginTop: 24, display: 'flex', alignItems: 'center', gap: 10}}>
                <h2 style={{margin: 0, fontSize: 14}}>
                    <i className="bi bi-list-check"/> 我的工单 / 待处理工单
                </h2>
                <div style={{flex: 1}}/>
                <select value={statusFilter} onChange={e => setStatusFilter(e.target.value)}
                        style={{...selectStyle, width: 140}}>
                    <option value="">全部状态</option>
                    {Object.entries(STATUS_META).map(([k, v]) => (
                        <option key={k} value={k}>{v.label}</option>
                    ))}
                </select>
                {ordersLoading && <div className="loading-spinner" style={{width: 16, height: 16}}/>}
            </div>
            <div style={{marginTop: 10, overflowX: 'auto', border: '1px solid var(--border-2)', borderRadius: 10}}>
                <table style={tableStyle}>
                    <thead>
                    <tr>
                        {['工单号', '操作', '目标路由', '设备', '申请人', '优先级', '申请事由', '状态', '提交时间', ''].map(h => (
                            <th key={h} style={thStyle}>{h}</th>
                        ))}
                    </tr>
                    </thead>
                    <tbody>
                    {orders.map(order => (
                        <tr key={order.id} onClick={() => setDetailId(order.id)}
                            style={{cursor: 'pointer'}}>
                            <td style={tdStyle}>{order.order_no}</td>
                            <td style={tdStyle}>
                                <span style={{color: order.action === 'disable' ? '#ef4444' : '#22c55e'}}>
                                    {order.action === 'disable' ? '禁用' : '启用'}
                                </span>
                            </td>
                            <td style={tdStyle}>seq={order.seq_num}</td>
                            <td style={{...tdStyle, maxWidth: 140, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}
                                title={order.device_name}>{order.device_name || '-'}</td>
                            <td style={tdStyle}>{order.applicant}</td>
                            <td style={tdStyle}>{order.priority}</td>
                            <td style={{...tdStyle, maxWidth: 200, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}
                                title={order.purpose}>{order.purpose}</td>
                            <td style={tdStyle} onClick={e => e.stopPropagation()}>
                                <span onClick={() => setDetailId(order.id)}>
                                    <StatusBadge status={order.status}/>
                                </span>
                            </td>
                            <td style={{...tdStyle, whiteSpace: 'nowrap'}}>{String(order.created_at).slice(0, 19)}</td>
                            <td style={tdStyle}>
                                <button className="btn" style={{fontSize: 12, padding: '3px 10px'}}
                                        onClick={e => {
                                            e.stopPropagation();
                                            setDetailId(order.id);
                                        }}>
                                    <i className="bi bi-eye"/> 查看
                                </button>
                            </td>
                        </tr>
                    ))}
                    {orders.length === 0 && !ordersLoading && (
                        <tr>
                            <td colSpan={10} style={{...tdStyle, textAlign: 'center', color: 'var(--text-3)', padding: 24}}>
                                暂无工单，点击上方策略路由的「申请禁用 / 申请启用」发起申请
                            </td>
                        </tr>
                    )}
                    </tbody>
                </table>
            </div>

            <ApplyModal
                open={!!applyTarget}
                onClose={() => setApplyTarget(null)}
                target={applyTarget}
                defaultApplicant={user?.username}
                onSubmitted={() => {
                    fetchOrders();
                }}
            />
            <DetailModal
                open={!!detailId}
                orderId={detailId}
                onClose={() => setDetailId(null)}
                onChanged={() => {
                    fetchOrders();
                    fetchPolicies(device);
                }}
            />
        </div>
    );
}

// ─── 页面入口 ─────────────────────────────────────────────────────────────────

export default function OpsWorkOrder() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const location = useLocation();
    // 路由：/ops-workorder（分类卡片）与 /ops-workorder/:categoryKey（二级页面），
    // 二级路径由 App.jsx 里的通配路由复用本组件。
    const categoryKey = (location.pathname.split('/ops-workorder/')[1] || '').split('/')[0] || null;

    const [cmdbBase, setCmdbBase] = useState('');
    const [categories, setCategories] = useState(null);

    useEffect(() => {
        setCmdbBase(getCmdbApiBase());
    }, []);

    const fetchCategories = useCallback(async () => {
        if (!cmdbBase) return;
        const token = getStoredAuthToken();
        try {
            const resp = await fetch(`${cmdbBase}/api/ops-workorders/categories`, {
                headers: token ? {Authorization: `Bearer ${token}`} : {},
            });
            const data = resp.ok ? await resp.json() : null;
            setCategories(data?.items || []);
        } catch (e) {
            console.error('fetch ops workorder categories:', e);
            setCategories([]);
        }
    }, [cmdbBase]);

    useEffect(() => {
        fetchCategories();
    }, [fetchCategories]);

    const current = useMemo(
        () => (categories || []).find(c => c.key === categoryKey) || null,
        [categories, categoryKey],
    );

    const handleLogout = async () => {
        await logout();
    };

    if (!user) return <Navigate to="/login" replace/>;

    const shellProps = {
        title: '运维工单',
        subtitle: '提交与跟踪运维操作申请',
        brandIcon: 'bi bi-clipboard2-check',
        theme,
        onToggleTheme: toggleTheme,
        username: user?.username,
        onLogout: handleLogout,
    };

    // 二级页面：某个分类下的工单
    if (categoryKey) {
        if (categories === null) {
            return (
                <div className="app-shell app-shell-page">
                    <AppSidebar {...shellProps}/>
                    <div className="app-content wrap-flat idc-page-wrap">
                        <div style={pagePanelStyle}>
                            <div className="loading-container">
                                <div className="loading-spinner"/>
                            </div>
                        </div>
                    </div>
                </div>
            );
        }
        if (!current) {
            return (
                <div className="app-shell app-shell-page">
                    <AppSidebar {...shellProps}/>
                    <div className="app-content wrap-flat idc-page-wrap">
                        <div style={pagePanelStyle}>
                            <div className="idc-page" style={{overflow: 'visible'}}>
                            <div className="idc-header">
                                <div className="idc-header-left">
                                    <h1 style={{margin: 0}}>
                                        <i className="bi bi-exclamation-circle"/> 分类不存在
                                    </h1>
                                </div>
                            </div>
                            <p style={{color: 'var(--text-3)'}}>该工单分类已被删除或链接有误。</p>
                            <button className="idc-btn" onClick={() => navigate('/ops-workorder')}>
                                <i className="bi bi-arrow-left"/> 返回工单分类
                            </button>
                        </div>
                        </div>
                    </div>
                </div>
            );
        }
        if (current.key === 'firewall-policy-route') {
            return (
                <div className="app-shell app-shell-page">
                    <AppSidebar {...shellProps}/>
                    <div className="app-content wrap-flat idc-page-wrap">
                        <div style={pagePanelStyle}>
                            <FirewallPolicyRoutePage cmdbBase={cmdbBase} current={current} user={user}/>
                        </div>
                    </div>
                </div>
            );
        }
        // 未来新增分类时，可在下方补充对应的分类页面组件
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar {...shellProps}/>
                <div className="app-content wrap-flat idc-page-wrap">
                    <div style={pagePanelStyle}>
                    <div className="idc-page" style={{overflow: 'visible'}}>
                        <div className="idc-header">
                            <div className="idc-header-left">
                                <h1 style={{margin: 0}}>
                                    <i className={current.icon || 'bi bi-folder'}/> {current.name}
                                </h1>
                            </div>
                            <div style={{flex: 1}}/>
                            <button className="idc-btn" onClick={() => navigate('/ops-workorder')}>
                                返回
                            </button>
                        </div>
                        <div style={{
                            marginTop: 20,
                            padding: '48px 24px',
                            textAlign: 'center',
                            border: '1px dashed var(--border-2)',
                            borderRadius: 10,
                            color: 'var(--text-3)',
                            fontSize: 13,
                        }}>
                            <div style={{fontSize: 32, marginBottom: 10}}>
                                <i className="bi bi-cone-striped"/>
                            </div>
                            该分类暂未开放在线工单，请通过「防火墙策略路由操作」分类申请
                        </div>
                    </div>
                    </div>
                </div>
            </div>
        );
    }

    // 一级页面：工单分类卡片
    return (
        <div className="app-shell app-shell-page">
            <AppSidebar {...shellProps}/>
            <div className="app-content wrap-flat idc-page-wrap">
                <div style={pagePanelStyle}>
                    <div className="idc-page" style={{overflow: 'visible'}}>
                    <div className="idc-header">
                        <div className="idc-header-left" style={{display: 'flex', alignItems: 'center', gap: 12}}>
                            <h1 style={{margin: 0, whiteSpace: 'nowrap'}}>
                                <i className="bi bi-clipboard2-check"/> 运维工单
                            </h1>
                            <div className="idc-stats" style={{fontSize: 10}}>
                                <span className="idc-stat">选择工单分类发起申请</span>
                            </div>
                        </div>
                    </div>

                    <div style={{...cardsGridStyle, marginTop: 16}}>
                        {categories === null && (
                            <div className="loading-container"><div className="loading-spinner"/></div>
                        )}
                        {categories && categories.length === 0 && (
                            <div style={{color: 'var(--text-3)', fontSize: 13, padding: 24}}>暂无工单分类</div>
                        )}
                        {(categories || []).map(cat => (
                            <div
                                key={cat.id}
                                onClick={() => navigate(`/ops-workorder/${cat.key}`)}
                                style={{
                                    background: 'var(--surface-2)',
                                    border: '1px solid var(--border-2)',
                                    borderRadius: 10,
                                    padding: 24,
                                    cursor: 'pointer',
                                    transition: 'all 0.2s',
                                    minHeight: 180,
                                    display: 'flex',
                                    flexDirection: 'column',
                                }}
                                onMouseEnter={e => {
                                    e.currentTarget.style.borderColor = 'var(--accent)';
                                    e.currentTarget.style.transform = 'translateY(-2px)';
                                }}
                                onMouseLeave={e => {
                                    e.currentTarget.style.borderColor = 'var(--border-2)';
                                    e.currentTarget.style.transform = 'none';
                                }}
                            >
                                <div style={{fontSize: 32, marginBottom: 12}}>
                                    <i className={cat.icon || 'bi bi-folder'}/>
                                </div>
                                <h3 style={{margin: '0 0 6px', fontSize: 14}}>{cat.name}</h3>
                                <p style={{
                                    margin: 0,
                                    fontSize: 13,
                                    color: 'var(--text-3)',
                                    lineHeight: 1.5,
                                    flex: 1,
                                }}>{cat.description}</p>
                                <div style={{marginTop: 12, fontSize: 12, color: 'var(--accent)'}}>
                                    进入分类 <i className="bi bi-arrow-right"/>
                                </div>
                            </div>
                        ))}
                    </div>
                </div>
                </div>
            </div>
        </div>
    );
}
