import React, {useState, useEffect, useCallback} from 'react';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import {getMonitorApiBase, getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';
import NoPermissionPage from '../components/NoPermissionPage';
import feishuIcon from '../img/feishu.png';
import dingtalkIcon from '../img/dingding.png';

export default function MetricRuleList() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [loading, setLoading] = useState(true);
    const [permissions, setPermissions] = useState({read: null, create: false, update: false, delete: false, execute: false});
    const [rules, setRules] = useState([]);
    const [rulesTotal, setRulesTotal] = useState(0);
    const [rulesPage, setRulesPage] = useState(1);
    const [rulesPageSize, setRulesPageSize] = useState(10);
    const [hosts, setHosts] = useState([]);
    const [hostGroups, setHostGroups] = useState([]);
    const [notificationConfigs, setNotificationConfigs] = useState([]);
    const [monitorFields, setMonitorFields] = useState([]);
    const [showForm, setShowForm] = useState(false);
    const [editingRule, setEditingRule] = useState(null);
    const [testing, setTesting] = useState(null);
    const [testResult, setTestResult] = useState(null);
    const [monitorBase, setMonitorBase] = useState('');
    const [cmdbBase, setCmdbBase] = useState('');
    // 设备组管理相关状态
    const [showGroupModal, setShowGroupModal] = useState(false);
    const [editingGroup, setEditingGroup] = useState(null);
    const [groupForm, setGroupForm] = useState({name: '', description: '', host_ids: []});
    // 设备组主机列表弹窗
    const [showGroupHostsModal, setShowGroupHostsModal] = useState(false);
    const [groupHostsRule, setGroupHostsRule] = useState(null);
    const [groupHostsPage, setGroupHostsPage] = useState(1);
    const [groupHostsPageSize, setGroupHostsPageSize] = useState(5);
    // 告警历史相关状态
    const [historyDrawerOpen, setHistoryDrawerOpen] = useState(false);
    const [historyRule, setHistoryRule] = useState(null);
    const [historyList, setHistoryList] = useState([]);
    const [historyTotal, setHistoryTotal] = useState(0);
    const [historyLoading, setHistoryLoading] = useState(false);
    const [historyPage, setHistoryPage] = useState(1);
    const [historyPageSize, setHistoryPageSize] = useState(10);
    const [ruleSearch, setRuleSearch] = useState('');
    // 字段预览 + 清洗规则相关状态
    const [fieldPreview, setFieldPreview] = useState(null);
    const [showCleanRule, setShowCleanRule] = useState(false);
    const [cleanPreviewResult, setCleanPreviewResult] = useState(null);
    const [cleanTestLoading, setCleanTestLoading] = useState(false);

    // Check permissions
    useEffect(() => {
        const checkPerms = async () => {
            try {
                const results = await Promise.all([
                    fetch(`${cmdbBase}/api/check-permission?resource_type=metric-rules&resource_id=*&permission=metric-rules:read`, {headers: authHeaders()}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=metric-rules&resource_id=*&permission=metric-rules:create`, {headers: authHeaders()}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=metric-rules&resource_id=*&permission=metric-rules:update`, {headers: authHeaders()}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=metric-rules&resource_id=*&permission=metric-rules:delete`, {headers: authHeaders()}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=metric-rules&resource_id=*&permission=metric-rules:execute`, {headers: authHeaders()}).then(r => r.json()),
                ]);
                setPermissions({
                    read: results[0].allowed,
                    create: results[1].allowed,
                    update: results[2].allowed,
                    delete: results[3].allowed,
                    execute: results[4].allowed,
                });
            } catch (e) {
                console.error('权限检查失败', e);
            }
        };
        if (cmdbBase) {
            checkPerms();
        }
    }, [cmdbBase]);

    useEffect(() => {
        if (monitorBase && permissions.read) {
            fetchRules();
            fetchHosts();
            fetchHostGroups();
            fetchNotificationConfigs();
            fetchMonitorFields();
        }
    }, [monitorBase, permissions.read]);

    const defaultCleanRule = [
        '# 示例: 从 "40G 16G 25G 39%" 中提取第一个数字',
        'import re, os',
        'raw = os.environ.get("RAW_VALUE", "")',
        'nums = re.findall(r"\\d+", raw)',
        'print(nums[0] if nums else "")',
    ].join('\n');

    const [form, setForm] = useState({
        name: '',
        host_id: '',
        host_name: '',
        host_ip: '',
        host_group_id: '',
        field: '',
        operator: 'gte',
        threshold: '',
        clean_rule: defaultCleanRule,
        check_interval: 300,
        notification_channels: [],
        enabled: true,
        repeat_notify: false
    });

    const thStyle = {
        padding: '12px 16px',
        textAlign: 'left',
        fontSize: 12,
        fontWeight: 600,
        color: 'var(--text-3)',
        borderBottom: '1px solid var(--border)'
    };

    const tdStyle = {
        padding: '12px 16px',
        fontSize: 13,
        color: 'var(--text)'
    };

    const operators = [
        {value: 'gte', label: '大于等于 (gte)'},
        {value: 'lte', label: '小于等于 (lte)'},
        {value: 'eq', label: '等于 (eq)'},
        {value: 'neq', label: '不等于 (neq)'},
        {value: 'in', label: '在范围内 (in)'},
        {value: 'not_in', label: '不在范围内 (not_in)'},
        {value: 'not_empty', label: '不为空 (not_empty)'}
    ];

    const intervalOptions = [
        {value: 30, label: '30秒'},
        {value: 60, label: '1分钟'},
        {value: 300, label: '5分钟'},
        {value: 600, label: '10分钟'},
        {value: 900, label: '15分钟'},
        {value: 1800, label: '30分钟'},
        {value: 3600, label: '1小时'}
    ];

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {'Authorization': `Bearer ${t}`} : {};
    };

    useEffect(() => {
        setMonitorBase(getMonitorApiBase());
        setCmdbBase(getCmdbApiBase());
    }, []);

    useEffect(() => {
        if (monitorBase) {
            fetchRules();
            fetchHosts();
            fetchMonitorFields();
        }
        if (cmdbBase) {
            fetchNotificationConfigs();
        }
    }, [monitorBase, cmdbBase]);

    const fetchRules = async (page = 1, pageSize = rulesPageSize) => {
        try {
            setLoading(true);
            const offset = (page - 1) * pageSize;
            const r = await fetch(`${monitorBase}/api/surveillance/metric-rules?limit=${pageSize}&offset=${offset}`, {
                headers: authHeaders()
            });
            const d = await r.json();
            setRules(d.items || []);
            setRulesTotal(d.total || 0);
            setRulesPage(page);
        } catch (e) {
            console.error('获取指标规则失败:', e);
        } finally {
            setLoading(false);
        }
    };

    const handleRulesPageSizeChange = (newSize) => {
        setRulesPageSize(newSize);
        setRulesPage(1);
        fetchRules(1, newSize);
    };

    const fetchHosts = async () => {
        try {
            const r = await fetch(`${monitorBase}/api/surveillance/host-monitor/hosts`, {
                headers: authHeaders()
            });
            const d = await r.json();
            setHosts(d.items || []);
        } catch (e) {
            console.error('获取设备列表失败:', e);
        }
    };

    const fetchHostGroups = async () => {
        try {
            const r = await fetch(`${monitorBase}/api/surveillance/host-groups`, {
                headers: authHeaders()
            });
            const d = await r.json();
            setHostGroups(d.items || []);
        } catch (e) {
            console.error('获取设备组列表失败:', e);
        }
    };

    const fetchMonitorFields = async () => {
        try {
            const r = await fetch(`${monitorBase}/api/surveillance/hosts-monitor/fields`, {
                headers: authHeaders()
            });
            const d = await r.json();
            setMonitorFields(d.items || []);
        } catch (e) {
            console.error('获取监控字段失败:', e);
        }
    };

    const fetchNotificationConfigs = async () => {
        try {
            const r = await fetch(`${cmdbBase}/api/notification-configs`, {
                headers: authHeaders()
            });
            if (r.ok) {
                const d = await r.json();
                setNotificationConfigs(d.items || []);
            }
        } catch (e) {
            console.error('获取通知配置失败:', e);
        }
    };

    const fetchFieldPreview = async (hostId, field) => {
        if (!hostId || !field) {
            setFieldPreview(null);
            return;
        }
        try {
            const r = await fetch(`${monitorBase}/api/surveillance/metric-rules/preview-field?host_id=${encodeURIComponent(hostId)}&field=${encodeURIComponent(field)}`, {
                headers: authHeaders()
            });
            const d = await r.json();
            setFieldPreview(d.value ? d : null);
        } catch (e) {
            console.error('获取字段预览失败:', e);
            setFieldPreview(null);
        }
    };

    const handleTestCleanRule = async () => {
        if (!form.clean_rule || !fieldPreview?.value) return;
        setCleanTestLoading(true);
        try {
            const r = await fetch(`${monitorBase}/api/surveillance/metric-rules/test-clean-rule`, {
                method: 'POST',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({raw_value: fieldPreview.value, script: form.clean_rule})
            });
            const d = await r.json();
            if (d.error) {
                setCleanPreviewResult({error: d.error});
            } else {
                let compareResult = null;
                if (form.operator && form.threshold) {
                    const cleaned = parseFloat(d.cleaned_value);
                    const thr = parseFloat(form.threshold);
                    if (!isNaN(cleaned) && !isNaN(thr)) {
                        switch (form.operator) {
                            case 'gte': compareResult = cleaned >= thr; break;
                            case 'lte': compareResult = cleaned <= thr; break;
                            case 'eq': compareResult = cleaned === thr; break;
                            case 'neq': compareResult = cleaned !== thr; break;
                            case 'in': {
                                const m = form.threshold.match(/^\[(.+),(.+)\]$/);
                                if (m) { compareResult = cleaned >= parseFloat(m[1]) && cleaned <= parseFloat(m[2]); }
                                break;
                            }
                            case 'not_in': {
                                const m = form.threshold.match(/^\[(.+),(.+)\]$/);
                                if (m) { compareResult = cleaned < parseFloat(m[1]) || cleaned > parseFloat(m[2]); }
                                break;
                            }
                            case 'not_empty': compareResult = d.cleaned_value !== ''; break;
                            default: compareResult = null;
                        }
                    } else if (form.operator === 'not_empty') {
                        compareResult = d.cleaned_value !== '';
                    }
                }
                setCleanPreviewResult({value: d.cleaned_value, alarmed: compareResult});
            }
        } catch (e) {
            setCleanPreviewResult({error: '请求失败'});
        } finally {
            setCleanTestLoading(false);
        }
    };

    const fetchHistory = async (rule, page = 1, pageSize = historyPageSize) => {
        if (!rule) return;
        try {
            setHistoryLoading(true);
            const offset = (page - 1) * pageSize;
            const r = await fetch(`${monitorBase}/api/surveillance/metric-rules/${rule.id}/histories?limit=${pageSize}&offset=${offset}`, {
                headers: authHeaders()
            });
            const d = await r.json();
            setHistoryList(d.items || []);
            setHistoryTotal(d.total || 0);
            setHistoryPage(page);
        } catch (e) {
            console.error('获取告警历史失败:', e);
        } finally {
            setHistoryLoading(false);
        }
    };

    const openHistoryDrawer = (rule) => {
        setHistoryRule(rule);
        setHistoryDrawerOpen(true);
        setHistoryPage(1);
        fetchHistory(rule, 1, historyPageSize);
    };

    const closeHistoryDrawer = () => {
        setHistoryDrawerOpen(false);
        setHistoryRule(null);
        setHistoryList([]);
        setHistoryTotal(0);
        setHistoryPage(1);
    };

    const handlePageSizeChange = (newSize) => {
        setHistoryPageSize(newSize);
        setHistoryPage(1);
        fetchHistory(historyRule, 1, newSize);
    };

    const handleHostChange = (hostId) => {
        const host = hosts.find(h => h.id === hostId);
        setForm({...form, host_id: hostId, host_name: host ? host.name : '', host_ip: host ? host.ip_address : ''});
        if (hostId && form.field) {
            fetchFieldPreview(hostId, form.field);
        } else {
            setFieldPreview(null);
        }
    };

    const handleChannelToggle = (channelId) => {
        const channels = form.notification_channels || [];
        if (channels.includes(channelId)) {
            setForm({...form, notification_channels: channels.filter(c => c !== channelId)});
        } else {
            setForm({...form, notification_channels: [...channels, channelId]});
        }
    };

    const handleSubmit = async () => {
        if (!form.name || !form.field || !form.operator) {
            alert('请填写必填字段');
            return;
        }
        if (!form.host_id && !form.host_group_id) {
            alert('请选择单个设备或设备组');
            return;
        }

        try {
            const url = editingRule
                ? `${monitorBase}/api/surveillance/metric-rules/${editingRule.id}`
                : `${monitorBase}/api/surveillance/metric-rules`;
            const method = editingRule ? 'PUT' : 'POST';

            const r = await fetch(url, {
                method,
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify(form)
            });

            if (r.ok) {
                setShowForm(false);
                setEditingRule(null);
                resetForm();
                fetchRules();
            } else {
                const d = await r.json();
                alert(d.error || '操作失败');
            }
        } catch (e) {
            console.error('提交失败:', e);
            alert('提交失败');
        }
    };

    const handleEdit = (rule) => {
        setForm({
            name: rule.name,
            host_id: rule.host_id,
            host_name: rule.host_name,
            host_ip: rule.host_ip || '',
            host_group_id: rule.host_group_id || '',
            field: rule.field,
            operator: rule.operator,
            threshold: rule.threshold,
            clean_rule: rule.clean_rule || '',
            check_interval: rule.check_interval,
            notification_channels: rule.notification_channels || [],
            enabled: rule.enabled,
            repeat_notify: rule.repeat_notify || false
        });
        setEditingRule(rule);
        setShowForm(true);
        setShowCleanRule(!!rule.clean_rule);
        setCleanPreviewResult(null);
        const previewHostId = rule.host_id || (rule.host_group_id ? (hostGroups.find(g => g.id === rule.host_group_id)?.host_ids?.[0]) : null);
        if (previewHostId && rule.field) {
            fetchFieldPreview(previewHostId, rule.field);
        }
    };

    const handleDelete = async (id) => {
        if (!confirm('确定删除该指标规则？')) return;
        try {
            const r = await fetch(`${monitorBase}/api/surveillance/metric-rules/${id}`, {
                method: 'DELETE',
                headers: authHeaders()
            });
            if (r.ok) {
                fetchRules();
            }
        } catch (e) {
            console.error('删除失败:', e);
        }
    };

    const handleTest = async (rule) => {
        try {
            setTesting(rule.id);
            setTestResult(null);
            const body = {};
            if (editingRule && editingRule.id === rule.id && showForm) {
                body.clean_rule = form.clean_rule || undefined;
                body.operator = form.operator || undefined;
                body.threshold = form.threshold || undefined;
            }
            const r = await fetch(`${monitorBase}/api/surveillance/metric-rules/${rule.id}/test`, {
                method: 'POST',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify(body)
            });
            const d = await r.json();
            setTestResult({ruleId: rule.id, ...d});
            setTimeout(() => setTestResult(null), 3000);
            fetchRules();
        } catch (e) {
            console.error('测试失败:', e);
        } finally {
            setTesting(null);
        }
    };

    const handleToggle = async (rule) => {
        try {
            const r = await fetch(`${monitorBase}/api/surveillance/metric-rules/${rule.id}`, {
                method: 'PUT',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({enabled: !rule.enabled})
            });
            if (r.ok) {
                fetchRules();
            }
        } catch (e) {
            console.error('切换状态失败:', e);
        }
    };

    const resetForm = () => {
        setForm({
            name: '',
            host_id: '',
            host_name: '',
            host_ip: '',
            host_group_id: '',
            field: '',
            operator: 'gte',
            threshold: '',
            clean_rule: defaultCleanRule,
            check_interval: 300,
            notification_channels: [],
            enabled: true,
            repeat_notify: false
        });
        setFieldPreview(null);
        setShowCleanRule(false);
        setCleanPreviewResult(null);
    };

    // 设备组管理函数
    const handleSaveGroup = async () => {
        if (!groupForm.name.trim()) {
            alert('请输入组名');
            return;
        }
        try {
            const url = editingGroup ? `${monitorBase}/api/surveillance/host-groups/${editingGroup.id}` : `${monitorBase}/api/surveillance/host-groups`;
            const method = editingGroup ? 'PUT' : 'POST';
            const r = await fetch(url, {
                method,
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify(groupForm)
            });
            if (!r.ok) {
                const err = await r.json();
                throw new Error(err.error || '保存失败');
            }
            setShowGroupModal(false);
            setEditingGroup(null);
            setGroupForm({name: '', description: '', host_ids: []});
            fetchHostGroups();
        } catch (e) {
            alert('保存失败: ' + e.message);
        }
    };

    const handleDeleteGroup = async (id) => {
        if (!confirm('确定删除该设备组？')) return;
        try {
            await fetch(`${monitorBase}/api/surveillance/host-groups/${id}`, {
                method: 'DELETE',
                headers: authHeaders()
            });
            fetchHostGroups();
        } catch (e) {
            alert('删除失败');
        }
    };

    const handleEditGroup = (group) => {
        setEditingGroup(group);
        setGroupForm({name: group.name, description: group.description || '', host_ids: group.host_ids || []});
        setShowGroupModal(true);
    };

    const toggleGroupHost = (hostId) => {
        setGroupForm(prev => ({
            ...prev,
            host_ids: prev.host_ids.includes(hostId)
                ? prev.host_ids.filter(id => id !== hostId)
                : [...prev.host_ids, hostId]
        }));
    };

    const getOperatorLabel = (op) => {
        return operators.find(o => o.value === op)?.label || op;
    };

    const getStatusBadge = (status) => {
        const styles = {
            normal: {background: 'rgba(16, 185, 129, 0.12)', color: '#10b981'},
            alarming: {background: 'rgba(239, 68, 68, 0.12)', color: '#ef4444'},
            unknown: {background: 'rgba(107, 114, 128, 0.12)', color: '#6b7280'}
        };
        const labels = {normal: '正常', alarming: '告警中', unknown: '未知'};
        return (
            <span style={{
                display: 'inline-block',
                padding: '2px 8px',
                borderRadius: 99,
                fontSize: 11,
                fontWeight: 500,
                ...styles[status] || styles.unknown
            }}>
                {labels[status] || status}
            </span>
        );
    };

    const notificationTypeConfig = {
        email: {icon: 'bi bi-envelope', color: '#3b82f6'},
        wechat: {icon: 'bi bi-wechat', color: '#22c55e'},
        feishu: {iconElement: <img src={feishuIcon} alt="飞书" style={{width: 16, height: 16}}/>, color: '#3370FF'},
        webhook: {icon: 'bi bi-plug', color: '#8b5cf6'},
        dingtalk: {iconElement: <img src={dingtalkIcon} alt="钉钉" style={{width: 16, height: 16}}/>, color: '#0089FF'},
        sms: {icon: 'bi bi-phone', color: '#10b981'},
    };

    const renderNotificationChannels = () => {
        const allChannels = [];
        notificationConfigs.forEach(cfg => {
            if (cfg.config?.items) {
                cfg.config.items.forEach((item, idx) => {
                    if (item.enabled) {
                        const typeConfig = notificationTypeConfig[cfg.config_type] || {icon: 'bi bi-bell', color: '#6b7280'};
                        allChannels.push({
                            type: cfg.config_type,
                            id: `${cfg.id}:${idx}`,
                            configId: cfg.id,
                            itemIndex: idx,
                            name: item.name,
                            label: `${cfg.name} - ${item.name}`,
                            icon: typeConfig.icon,
                            iconElement: typeConfig.iconElement,
                            color: typeConfig.color
                        });
                    }
                });
            }
        });
        return allChannels;
    };

    const resolveChannelName = (channelId) => {
        if (!channelId || !channelId.includes(':')) return channelId;
        const [configId, idxStr] = channelId.split(':');
        const idx = parseInt(idxStr, 10);
        const cfg = notificationConfigs.find(c => c.id === configId);
        if (cfg && cfg.config?.items?.[idx]) {
            return cfg.config.items[idx].name;
        }
        return channelId;
    };

    if (permissions.read === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar title="指标告警" subtitle="配置设备字段告警规则" brandIcon="bi bi-speedometer" onNavigate={()=>{}} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
                <div className="app-content wrap-flat metric-rule-page">
                    <div className="loading-container">
                        <div className="loading-spinner"></div>
                        <p>加载中...</p>
                    </div>
                </div>
            </div>
        );
    }

    if (!permissions.read) {
        return (
            <NoPermissionPage
                title="指标告警"
                subtitle="配置设备字段告警规则"
                brandIcon="bi bi-speedometer"
                featureName="指标告警"
                message="您没有访问指标告警的权限，请联系管理员"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={logout}
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar title="指标告警" subtitle="配置设备字段告警规则" brandIcon="bi bi-speedometer" onNavigate={()=>{}} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
            <div className="app-content wrap-flat metric-rule-page">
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
                <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: 24, flexShrink: 0}}>
                        <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center'}}>
                        <div>
                            <h1 style={{margin: 0, fontSize: 20, fontWeight: 600, color: 'var(--text)'}}>
                                <i className="bi bi-speedometer" style={{marginRight: 8}}/>指标告警
                            </h1>
                            <p style={{margin: '4px 0 0', fontSize: 13, color: 'var(--text-3)'}}>
                                配置设备字段的告警规则，当不满足条件时发送通知
                            </p>
                        </div>
                        <div style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                            <input type="text" placeholder="搜索规则名称..." value={ruleSearch} onChange={e => { setRuleSearch(e.target.value); }}
                                   style={{padding: '6px 10px', fontSize: 13, borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--text)', outline: 'none', width: 180}}/>
                            <button
                                onClick={() => {setEditingGroup(null); setGroupForm({name: '', description: '', host_ids: []}); setShowGroupModal(true);}}
                                style={{
                                    padding: '6px 14px',
                                    background: 'transparent',
                                    color: 'var(--text-2)',
                                    border: '1px solid var(--border)',
                                    borderRadius: 6,
                                    cursor: 'pointer',
                                    fontSize: 12,
                                    fontWeight: 500,
                                    display: 'flex',
                                    alignItems: 'center',
                                    gap: 6
                                }}
                            >
                                <i className="bi bi-collection"/>新建设备组
                            </button>
                            <button
                                onClick={() => {resetForm(); setEditingRule(null); setShowForm(true);}}
                                style={{
                                    padding: '6px 14px',
                                    background: 'transparent',
                                    color: 'var(--text-2)',
                                    border: '1px solid var(--border)',
                                    borderRadius: 6,
                                    cursor: 'pointer',
                                    fontSize: 12,
                                    fontWeight: 500,
                                    display: 'flex',
                                    alignItems: 'center',
                                    gap: 6
                                }}
                            >
                                <i className="bi bi-plus-lg"/>新增告警规则
                            </button>
                        </div>
                    </div>
                </div>
                <div style={{flex: 1, display: 'flex', flexDirection: 'column', minHeight: 0, marginTop: 12}}>

                    {/* 规则列表 */}
                    <div style={{
                        background: 'var(--surface)',
                        border: '1px solid var(--border)',
                        borderRadius: 12,
                        overflow: 'hidden',
                        display: 'flex',
                        flexDirection: 'column',
                        flex: 1,
                        minHeight: 0
                    }}>
                        <div style={{overflow: 'auto', flex: 1, minHeight: 0}}>
                            <table style={{width: '100%', borderCollapse: 'collapse', minWidth: 1000}}>
                                <thead style={{position: 'sticky', top: 0, zIndex: 10}}>
                                    <tr style={{background: 'var(--surface-2)'}}>
                                        <th style={thStyle}>规则名称</th>
                                        <th style={thStyle}>设备/设备组</th>
                                        <th style={thStyle}>监控字段</th>
                                        <th style={thStyle}>条件</th>
                                        <th style={thStyle}>检查间隔</th>
                                        <th style={thStyle}>告警渠道</th>
                                        <th style={thStyle}>重复发送</th>
                                        <th style={thStyle}>状态</th>
                                        <th style={thStyle}>上次检查</th>
                                        <th style={{...thStyle, textAlign: 'center'}}>操作</th>
                                    </tr>
                                </thead>
                                <tbody>
                                {(() => {
                                    const q = ruleSearch.toLowerCase();
                                    const filteredRules = !q ? rules : rules.filter(r => (r.name && r.name.toLowerCase().includes(q)));
                                    return filteredRules.length === 0 ? (
                                        <tr>
                                            <td colSpan={10} style={{padding: 0}}>
                                                <div className="empty-state">
                                                    <div className="empty-icon"><i className="bi bi-speedometer"/></div>
                                                    <p>{ruleSearch ? '未找到匹配的规则' : '暂无指标规则'}</p>
                                                </div>
                                            </td>
                                        </tr>
                                    ) : filteredRules.map(rule => (
                                    <tr key={rule.id} style={{borderBottom: '1px solid var(--border)'}}>
                                        <td style={tdStyle}>
                                            <div style={{fontWeight: 500, color: 'var(--text)'}}>{rule.name}</div>
                                        </td>
                                        <td style={tdStyle}>
                                            <div style={{fontSize: 12, color: 'var(--text-2)'}}>
                                                {rule.host_group_id ? (
                                                    <div
                                                        onClick={() => { setGroupHostsRule(rule); setShowGroupHostsModal(true); }}
                                                        style={{cursor: 'pointer', color: '#8b5cf6', textDecoration: 'underline', textDecorationStyle: 'dotted', textUnderlineOffset: 3}}
                                                        title="点击查看设备组主机列表"
                                                    >
                                                        <i className="bi bi-collection" style={{marginRight: 4}}/>
                                                        {rule.host_group_name || '设备组'}
                                                    </div>
                                                ) : (
                                                    <div>{rule.host_name}{rule.host_ip ? ` (${rule.host_ip})` : ''}</div>
                                                )}
                                            </div>
                                        </td>
                                        <td style={tdStyle}>
                                            <span style={{
                                                display: 'inline-block',
                                                padding: '2px 8px',
                                                background: 'rgba(59, 130, 246, 0.1)',
                                                borderRadius: 4,
                                                fontSize: 12,
                                                color: 'rgb(59, 130, 246)'
                                            }}>
                                                {rule.field}
                                            </span>
                                        </td>
                                        <td style={tdStyle}>
                                            <div style={{fontSize: 12, color: 'var(--text-2)'}}>
                                                <div>{getOperatorLabel(rule.operator)}</div>
                                                {rule.operator !== 'not_empty' && (
                                                    <div style={{color: 'var(--text-3)', fontSize: 11}}>
                                                        {rule.operator === 'in' || rule.operator === 'not_in'
                                                            ? `[${rule.threshold}]`
                                                            : rule.threshold}
                                                    </div>
                                                )}
                                            </div>
                                        </td>
                                        <td style={tdStyle}>
                                            <span style={{fontSize: 12, color: 'var(--text-2)'}}>
                                                {intervalOptions.find(i => i.value === rule.check_interval)?.label || `${rule.check_interval}秒`}
                                            </span>
                                        </td>
                                        <td style={tdStyle}>
                                            <div style={{display: 'flex', flexWrap: 'wrap', gap: 4}}>
                                                {(rule.notification_channels || []).map(ch => (
                                                    <span key={ch} style={{
                                                        display: 'inline-block',
                                                        padding: '1px 6px',
                                                        background: 'rgba(245, 158, 11, 0.12)',
                                                        color: 'rgb(245, 158, 11)',
                                                        borderRadius: 4,
                                                        fontSize: 10
                                                    }}>
                                                        {resolveChannelName(ch)}
                                                    </span>
                                                ))}
                                            </div>
                                        </td>
                                        <td style={tdStyle}>
                                            <span style={{
                                                display: 'inline-block',
                                                padding: '2px 8px',
                                                borderRadius: 99,
                                                fontSize: 11,
                                                fontWeight: 500,
                                                background: rule.repeat_notify ? 'rgba(59, 130, 246, 0.12)' : 'rgba(107, 114, 128, 0.12)',
                                                color: rule.repeat_notify ? '#3b82f6' : '#6b7280'
                                            }}>
                                                {rule.repeat_notify ? '重复' : '单次'}
                                            </span>
                                        </td>
                                        <td style={tdStyle}>
                                            {getStatusBadge(rule.last_status)}
                                        </td>
                                        <td style={tdStyle}>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                {rule.last_check_at
                                                    ? new Date(rule.last_check_at).toLocaleString()
                                                    : '未检查'}
                                            </span>
                                        </td>
                                        <td style={{...tdStyle, textAlign: 'center'}}>
                                            <div style={{display: 'flex', gap: 6, justifyContent: 'center'}}>
                                                <button
                                                    onClick={() => openHistoryDrawer(rule)}
                                                    style={{...actionBtnStyle, color: 'var(--text-2)'}}
                                                    title="查看历史"
                                                >
                                                    <i className="bi bi-clock-history"/>
                                                </button>
                                                <button
                                                    onClick={() => handleTest(rule)}
                                                    disabled={testing === rule.id}
                                                    style={{...actionBtnStyle, color: 'rgb(34, 197, 94)'}}
                                                    title="测试"
                                                >
                                                    {testing === rule.id ? '...' : <i className="bi bi-play-circle"/>}
                                                </button>
                                                <button
                                                    onClick={() => handleToggle(rule)}
                                                    style={{...actionBtnStyle, color: rule.enabled ? '#10b981' : '#6b7280'}}
                                                    title={rule.enabled ? '禁用' : '启用'}
                                                >
                                                    <i className={`bi bi-${rule.enabled ? 'toggle2-on' : 'toggle2-off'}`} style={{fontSize: 18}}/>
                                                </button>
                                                <button
                                                    onClick={() => handleEdit(rule)}
                                                    style={{...actionBtnStyle, color: 'rgb(107, 114, 128)'}}
                                                    title="编辑"
                                                >
                                                    <i className="bi bi-pencil"/>
                                                </button>
                                                <button
                                                    onClick={() => handleDelete(rule.id)}
                                                    style={{...actionBtnStyle, color: '#ef4444'}}
                                                    title="删除"
                                                >
                                                    <i className="bi bi-trash"/>
                                                </button>
                                            </div>
                                        </td>
                                    </tr>
                                ))
                            })()}
                            </tbody>
                        </table>
                        </div>
                        {rulesTotal > 0 && (
                            <div className="pagination host-fixed-pagination">
                                <span className="pagination-info">第 {rulesPage}/{Math.ceil(rulesTotal / rulesPageSize) || 1} 页，共 {rulesTotal} 条</span>
                                <select value={rulesPageSize} onChange={e => handleRulesPageSizeChange(parseInt(e.target.value))}>
                                    <option value={10}>10 条</option>
                                    <option value={20}>20 条</option>
                                    <option value={50}>50 条</option>
                                    <option value={100}>100 条</option>
                                    <option value={500}>500 条</option>
                                </select>
                                <div>
                                    <button className="btn-sm" disabled={rulesPage <= 1 || loading} onClick={() => fetchRules(rulesPage - 1)}>上一页</button>
                                    <button className="btn-sm" style={{marginLeft: 8}} disabled={rulesPage >= Math.ceil(rulesTotal / rulesPageSize) || loading} onClick={() => fetchRules(rulesPage + 1)}>下一页</button>
                                </div>
                            </div>
                        )}
                    </div>

                    {/* 测试结果 */}
                    {testResult && (
                        <div style={{
                            marginTop: 16,
                            padding: 16,
                            background: testResult.is_group
                                ? (testResult.alarmed_count > 0 ? 'rgba(239, 68, 68, 0.08)' : 'rgba(16, 185, 129, 0.08)')
                                : (testResult.alarmed ? 'rgba(239, 68, 68, 0.08)' : 'rgba(16, 185, 129, 0.08)'),
                            border: `1px solid ${testResult.is_group
                                ? (testResult.alarmed_count > 0 ? 'rgba(239, 68, 68, 0.2)' : 'rgba(16, 185, 129, 0.2)')
                                : (testResult.alarmed ? 'rgba(239, 68, 68, 0.2)' : 'rgba(16, 185, 129, 0.2)')}`,
                            borderRadius: 8
                        }}>
                            <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: testResult.is_group ? 12 : 0}}>
                                <div>
                                    <strong>测试结果：</strong>
                                    <span style={{marginLeft: 8}}>{testResult.message}</span>
                                </div>
                                <button
                                    onClick={() => setTestResult(null)}
                                    style={{background: 'none', border: 'none', cursor: 'pointer', color: 'var(--text-3)'}}
                                >
                                    <i className="bi bi-x-lg"/>
                                </button>
                            </div>
                            {testResult.is_group && testResult.hosts && (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 6}}>
                                    {testResult.hosts.map((h, idx) => (
                                        <div key={idx} style={{
                                            display: 'flex', alignItems: 'center', gap: 10,
                                            padding: '6px 10px', borderRadius: 6,
                                            background: h.alarmed ? 'rgba(239, 68, 68, 0.06)' : h.status === 'unknown' ? 'rgba(107, 114, 128, 0.06)' : 'rgba(16, 185, 129, 0.06)',
                                            border: `1px solid ${h.alarmed ? 'rgba(239, 68, 68, 0.15)' : h.status === 'unknown' ? 'rgba(107, 114, 128, 0.15)' : 'rgba(16, 185, 129, 0.15)'}`,
                                            fontSize: 12
                                        }}>
                                            <span style={{
                                                display: 'inline-block', width: 6, height: 6, borderRadius: '50%',
                                                background: h.alarmed ? '#ef4444' : h.status === 'unknown' ? '#6b7280' : '#10b981',
                                                flexShrink: 0
                                            }}/>
                                            <span style={{fontWeight: 500, color: 'var(--text)', minWidth: 80}}>{h.host_name}</span>
                                            <span style={{color: 'var(--text-3)'}}>({h.host_ip})</span>
                                            {h.error ? (
                                                <span style={{color: '#ef4444'}}>{h.error}</span>
                                            ) : (
                                                <>
                                                    <span style={{color: 'var(--text-3)'}}>值:</span>
                                                    <span style={{color: 'var(--text)', fontFamily: 'monospace'}}>{h.current_value}</span>
                                                    {h.original_value && h.original_value !== h.current_value && (
                                                        <span style={{color: 'var(--text-3)', fontSize: 11}}>(原始: {h.original_value})</span>
                                                    )}
                                                    <span style={{
                                                        padding: '1px 6px', borderRadius: 4, fontSize: 11,
                                                        background: h.alarmed ? 'rgba(239,68,68,0.12)' : 'rgba(16,185,129,0.12)',
                                                        color: h.alarmed ? '#ef4444' : '#10b981'
                                                    }}>
                                                        {h.alarmed ? '告警' : '正常'}
                                                    </span>
                                                </>
                                            )}
                                        </div>
                                    ))}
                                </div>
                            )}
                        </div>
                    )}
                </div>
                </div>
            </div>

            {/* 告警历史抽屉 */}
            {historyDrawerOpen && (
                <div className="inspect-drawer-overlay" onClick={closeHistoryDrawer}>
                    <div className="inspect-drawer" style={{width: 560, display: 'flex', flexDirection: 'column'}} onClick={e => e.stopPropagation()}>
                        <div className="inspect-drawer-header">
                            <h3 style={{margin: 0, fontSize: 16, fontWeight: 600}}>
                                告警历史
                            </h3>
                            <button className="inspect-drawer-close" onClick={closeHistoryDrawer}>
                                <i className="bi bi-x-lg"/>
                            </button>
                        </div>
                        <div className="inspect-drawer-body" style={{flex: 1, overflow: 'auto'}}>
                            {historyList.length === 0 && !historyLoading ? (
                                <div style={{padding: 40, textAlign: 'center', color: 'var(--text-3)'}}>
                                    暂无历史记录
                                </div>
                            ) : (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 12}}>
                                    {historyList.map(item => (
                                        <div key={item.id} style={{
                                            padding: 16,
                                            background: 'var(--surface-2)',
                                            borderRadius: 8,
                                            border: '1px solid var(--border)'
                                        }}>
                                            <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <span style={{
                                                        display: 'inline-block',
                                                        padding: '2px 8px',
                                                        borderRadius: 4,
                                                        fontSize: 11,
                                                        fontWeight: 500,
                                                        background: item.status === 'alarming' ? 'rgba(239, 68, 68, 0.12)' : item.status === 'normal' ? 'rgba(16, 185, 129, 0.12)' : 'rgba(107, 114, 128, 0.12)',
                                                        color: item.status === 'alarming' ? '#ef4444' : item.status === 'normal' ? '#10b981' : '#6b7280'
                                                    }}>
                                                        {item.status === 'alarming' ? '告警' : item.status === 'normal' ? '正常' : '未知'}
                                                    </span>
                                                    {item.alert_sent && (
                                                        <span style={{
                                                            display: 'inline-block',
                                                            padding: '2px 8px',
                                                            borderRadius: 4,
                                                            fontSize: 11,
                                                            background: 'rgba(59, 130, 246, 0.12)',
                                                            color: '#3b82f6'
                                                        }}>
                                                            已发送通知
                                                        </span>
                                                    )}
                                                </div>
                                                <span style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                    {new Date(item.checked_at).toLocaleString()}
                                                </span>
                                            </div>
                                            <div style={{display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 12, fontSize: 12}}>
                                                <div>
                                                    <div style={{color: 'var(--text-3)', marginBottom: 2}}>设备</div>
                                                    <div style={{color: 'var(--text)'}}>{item.host_name}{item.host_ip ? ` (${item.host_ip})` : ''}</div>
                                                </div>
                                                <div>
                                                    <div style={{color: 'var(--text-3)', marginBottom: 2}}>监控字段</div>
                                                    <div style={{color: 'rgb(59, 130, 246)'}}>{item.field}</div>
                                                </div>
                                                <div>
                                                    <div style={{color: 'var(--text-3)', marginBottom: 2}}>当前值</div>
                                                    <div style={{color: item.status === 'alarming' ? '#ef4444' : 'var(--text)', fontWeight: item.status === 'alarming' ? 500 : 400}}>
                                                        {item.current_value || '-'}
                                                    </div>
                                                </div>
                                                <div>
                                                    <div style={{color: 'var(--text-3)', marginBottom: 2}}>条件</div>
                                                    <div style={{color: 'var(--text)'}}>{getOperatorLabel(item.operator)} {item.threshold}</div>
                                                </div>
                                            </div>
                                            {item.error_message && (
                                                <div style={{marginTop: 8, padding: '8px 12px', background: 'rgba(239, 68, 68, 0.08)', borderRadius: 4, fontSize: 12, color: '#ef4444'}}>
                                                    {item.error_message}
                                                </div>
                                            )}
                                        </div>
                                    ))}
                                </div>
                            )}
                            {historyLoading && (
                                <div style={{padding: 20, textAlign: 'center', color: 'var(--text-3)'}}>
                                    加载中...
                                </div>
                            )}
                        </div>
                        {historyTotal > 0 && (
                            <div className="pagination host-fixed-pagination">
                                <span className="pagination-info">第 {historyPage}/{Math.ceil(historyTotal / historyPageSize) || 1} 页，共 {historyTotal} 条</span>
                                <select value={historyPageSize} onChange={e => handlePageSizeChange(parseInt(e.target.value))}>
                                    <option value={10}>10 条</option>
                                    <option value={20}>20 条</option>
                                    <option value={50}>50 条</option>
                                    <option value={100}>100 条</option>
                                </select>
                                <div>
                                    <button className="btn-sm" disabled={historyPage <= 1 || historyLoading} onClick={() => fetchHistory(historyRule, historyPage - 1)}>上一页</button>
                                    <button className="btn-sm" style={{marginLeft: 8}} disabled={historyPage >= Math.ceil(historyTotal / historyPageSize) || historyLoading} onClick={() => fetchHistory(historyRule, historyPage + 1)}>下一页</button>
                                </div>
                            </div>
                        )}
                    </div>
                </div>
            )}

            {/* 新增/编辑表单弹窗 */}
            {showForm && (
                <div style={modalOverlayStyle}>
                    <div style={modalStyle}>
                        <div style={modalHeaderStyle}>
                            <h3 style={{margin: 0, fontSize: 16, fontWeight: 600}}>
                                {editingRule ? '编辑指标告警规则' : '新增指标告警规则'}
                            </h3>
                            <button
                                onClick={() => {setShowForm(false); setEditingRule(null);}}
                                style={{background: 'none', border: 'none', cursor: 'pointer', color: 'var(--text-3)'}}
                            >
                                <i className="bi bi-x-lg"/>
                            </button>
                        </div>
                        <div style={modalBodyStyle}>
                            <div style={formGroupStyle}>
                                <label style={labelStyle}>规则名称 <span style={{color: '#ef4444'}}>*</span></label>
                                <input
                                    type="text"
                                    value={form.name}
                                    onChange={e => setForm({...form, name: e.target.value})}
                                    placeholder="如：CPU使用率告警"
                                    style={inputStyle}
                                />
                            </div>
                            <div style={formGroupStyle}>
                                <label style={labelStyle}>选择单个设备或设备组 <span style={{color: '#ef4444'}}>*</span></label>
                                <div style={{display: 'flex', gap: 12}}>
                                    <div style={{flex: 1}}>
                                        <label style={{...labelStyle, fontSize: 12, color: 'var(--text-3)'}}>单个设备</label>
                                        <select
                                            value={form.host_id}
                                            onChange={e => {
                                                const newHostId = e.target.value;
                                                setForm({
                                                    ...form,
                                                    host_id: newHostId,
                                                    host_name: hosts.find(h => h.id === newHostId)?.name || '',
                                                    host_ip: hosts.find(h => h.id === newHostId)?.ip_address || '',
                                                    host_group_id: newHostId ? '' : form.host_group_id
                                                });
                                                if (newHostId && form.field) {
                                                    fetchFieldPreview(newHostId, form.field);
                                                } else {
                                                    setFieldPreview(null);
                                                }
                                            }}
                                            style={selectStyle}
                                            disabled={!!form.host_group_id}
                                        >
                                            <option value="">请选择设备</option>
                                            {hosts.map(h => (
                                                <option key={h.id} value={h.id}>{h.name} ({h.ip_address})</option>
                                            ))}
                                        </select>
                                    </div>
                                    <div style={{flex: 1}}>
                                        <label style={{...labelStyle, fontSize: 12, color: 'var(--text-3)'}}>设备组（批量）</label>
                                        <select
                                            value={form.host_group_id}
                                            onChange={e => {
                                                const groupId = e.target.value;
                                                setForm({
                                                    ...form,
                                                    host_group_id: groupId,
                                                    host_id: groupId ? '' : form.host_id,
                                                    host_name: '',
                                                    host_ip: ''
                                                });
                                                if (groupId && form.field) {
                                                    const group = hostGroups.find(g => g.id === groupId);
                                                    const firstHostId = group?.host_ids?.[0];
                                                    if (firstHostId) {
                                                        fetchFieldPreview(firstHostId, form.field);
                                                    }
                                                } else {
                                                    setFieldPreview(null);
                                                }
                                            }}
                                            style={selectStyle}
                                            disabled={!!form.host_id}
                                        >
                                            <option value="">请选择设备组</option>
                                            {hostGroups.map(g => (
                                                <option key={g.id} value={g.id}>{g.name} ({g.host_ids?.length || 0}台设备)</option>
                                            ))}
                                        </select>
                                    </div>
                                </div>
                                {form.host_group_id && (
                                    <div style={{marginTop: 8, padding: '8px 12px', background: 'rgba(59, 130, 246, 0.1)', borderRadius: 6, fontSize: 12, color: '#3b82f6'}}>
                                        <i className="bi bi-info-circle" style={{marginRight: 4}}/>
                                        设备组内每台设备会独立进行阈值检查，各自查询探测值并配合清洗规则进行对比，任一台触发告警都会发送通知
                                    </div>
                                )}
                            </div>
                            <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 16}}>
                                <div style={formGroupStyle}>
                                    <label style={labelStyle}>监控字段 <span style={{color: '#ef4444'}}>*</span></label>
                                    <select
                                        value={form.field}
                                        onChange={e => {
                                            setForm({...form, field: e.target.value});
                                            setCleanPreviewResult(null);
                                            const hostId = form.host_id || (form.host_group_id ? (hostGroups.find(g => g.id === form.host_group_id)?.host_ids?.[0]) : null);
                                            if (hostId && e.target.value) {
                                                fetchFieldPreview(hostId, e.target.value);
                                            } else {
                                                setFieldPreview(null);
                                            }
                                        }}
                                        style={selectStyle}
                                    >
                                        <option value="">请选择字段</option>
                                        {monitorFields.map(f => (
                                            <option key={f.field_name} value={f.field_name}>{f.field_label || f.field_name}</option>
                                        ))}
                                    </select>
                                </div>
                                <div style={formGroupStyle}>
                                    <label style={labelStyle}>
                                        最新探测值（预览）
                                        {form.host_group_id && <span style={{fontSize: 11, color: 'var(--text-3)', fontWeight: 400}}> - 仅取组内第一台设备参考</span>}
                                    </label>
                                    <input
                                        type="text"
                                        value={fieldPreview?.value || ''}
                                        readOnly
                                        placeholder={(form.host_id || form.host_group_id) ? (form.field ? '加载中...' : '请先选择字段') : '请先选择设备'}
                                        style={{...inputStyle, background: 'var(--surface-2)', cursor: 'not-allowed', color: fieldPreview?.value ? 'var(--text)' : 'var(--text-3)'}}
                                    />
                                    {fieldPreview?.created_at && (
                                        <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 2}}>
                                            更新于 {new Date(fieldPreview.created_at).toLocaleString()}
                                        </div>
                                    )}
                                    {form.host_group_id && (
                                        <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 2}}>
                                            <i className="bi bi-info-circle" style={{marginRight: 2}}/>
                                            此值仅供预览参考，实际告警会对组内每台设备独立检查
                                        </div>
                                    )}
                                </div>
                            </div>
                            <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 16}}>
                                <div style={formGroupStyle}>
                                    <label style={labelStyle}>比较运算符 <span style={{color: '#ef4444'}}>*</span></label>
                                    <select
                                        value={form.operator}
                                        onChange={e => setForm({...form, operator: e.target.value})}
                                        style={selectStyle}
                                    >
                                        {operators.map(op => (
                                            <option key={op.value} value={op.value}>{op.label}</option>
                                        ))}
                                    </select>
                                </div>
                                <div style={formGroupStyle}>
                                    <label style={labelStyle}>
                                        {form.operator === 'in' || form.operator === 'not_in' ? '范围值 (格式: [5,10])' : form.operator !== 'not_empty' ? '阈值' : '检查间隔'}
                                    </label>
                                    {form.operator !== 'not_empty' ? (
                                        <input
                                            type="text"
                                            value={form.threshold}
                                            onChange={e => setForm({...form, threshold: e.target.value})}
                                            placeholder={form.operator === 'in' || form.operator === 'not_in' ? '[5,10]' : '请输入阈值'}
                                            style={inputStyle}
                                        />
                                    ) : (
                                        <select
                                            value={form.check_interval}
                                            onChange={e => setForm({...form, check_interval: parseInt(e.target.value)})}
                                            style={selectStyle}
                                        >
                                            {intervalOptions.map(opt => (
                                                <option key={opt.value} value={opt.value}>{opt.label}</option>
                                            ))}
                                        </select>
                                    )}
                                </div>
                            </div>
                            {form.operator !== 'not_empty' && (
                                <div style={formGroupStyle}>
                                    <label style={labelStyle}>检查间隔</label>
                                    <select
                                        value={form.check_interval}
                                        onChange={e => setForm({...form, check_interval: parseInt(e.target.value)})}
                                        style={selectStyle}
                                    >
                                        {intervalOptions.map(opt => (
                                            <option key={opt.value} value={opt.value}>{opt.label}</option>
                                        ))}
                                    </select>
                                </div>
                            )}
                            {form.operator !== 'not_empty' && (
                                <div style={formGroupStyle}>
                                    <div
                                        style={{display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer', userSelect: 'none'}}
                                        onClick={() => setShowCleanRule(!showCleanRule)}
                                    >
                                        <i className={`bi bi-chevron-${showCleanRule ? 'down' : 'right'}`} style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                        <label style={{...labelStyle, margin: 0, cursor: 'pointer'}}>阈值清洗规则（Python3）</label>
                                        {form.clean_rule && <span style={{fontSize: 11, color: '#10b981', background: 'rgba(16,185,129,0.1)', padding: '2px 8px', borderRadius: 10}}>已配置</span>}
                                    </div>
                                    {showCleanRule && (
                                        <div style={{marginTop: 8}}>
                                            <p style={{fontSize: 12, color: 'var(--text-3)', margin: '0 0 8px', lineHeight: 1.6}}>
                                                通过 Python3 脚本将原始值转换为可比较的数值。脚本通过环境变量 <code style={{background: 'var(--surface-2)', padding: '1px 4px', borderRadius: 3}}>RAW_VALUE</code> 获取原始值，<code style={{background: 'var(--surface-2)', padding: '1px 4px', borderRadius: 3}}>print()</code> 输出清洗后的结果。
                                            </p>
                                            {fieldPreview?.value && form.clean_rule && (
                                                <div style={{background: 'var(--surface-2)', padding: '8px 12px', borderRadius: 6, fontSize: 12, marginBottom: 8, display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap'}}>
                                                    <span>原始值: <code style={{background: 'var(--bg)', padding: '1px 4px', borderRadius: 3}}>{fieldPreview.value}</code></span>
                                                    <i className="bi bi-arrow-right" style={{color: 'var(--text-3)'}}/>
                                                    <span>清洗后: <code style={{background: 'var(--bg)', padding: '1px 4px', borderRadius: 3, color: cleanPreviewResult?.error ? '#ef4444' : '#10b981'}}>
                                                        {cleanPreviewResult?.error ? cleanPreviewResult.error : (cleanPreviewResult?.value || '...')}
                                                    </code></span>
                                                    {cleanPreviewResult?.alarmed !== null && cleanPreviewResult?.alarmed !== undefined && (
                                                        <span style={{marginLeft: 'auto', fontWeight: 600, color: cleanPreviewResult.alarmed ? '#ef4444' : '#10b981'}}>
                                                            {cleanPreviewResult.alarmed ? '⚠ 将触发告警' : '✓ 不会告警'}
                                                        </span>
                                                    )}
                                                </div>
                                            )}
                                            <textarea
                                                value={form.clean_rule}
                                                onChange={e => {
                                                    setForm({...form, clean_rule: e.target.value});
                                                    setCleanPreviewResult(null);
                                                }}
                                                style={{width: '100%', minHeight: 120, fontFamily: 'monospace', fontSize: 13, padding: '8px 12px', background: 'rgb(30, 30, 30)', color: '#d4d4d4', border: '1px solid var(--border)', borderRadius: 6, resize: 'vertical', boxSizing: 'border-box'}}
                                            />
                                            <div style={{marginTop: 6}}>
                                                <button
                                                    type="button"
                                                    onClick={handleTestCleanRule}
                                                    disabled={cleanTestLoading || !fieldPreview?.value || !form.clean_rule}
                                                    style={{padding: '4px 12px', fontSize: 12, background: 'var(--surface-2)', color: 'var(--text)', border: '1px solid var(--border)', borderRadius: 4, cursor: cleanTestLoading ? 'wait' : 'pointer', opacity: (!fieldPreview?.value || !form.clean_rule) ? 0.5 : 1}}
                                                >
                                                    {cleanTestLoading ? '测试中...' : '测试清洗'}
                                                </button>
                                            </div>
                                        </div>
                                    )}
                                </div>
                            )}
                            <div style={formGroupStyle}>
                                <label style={labelStyle}>告警渠道</label>
                                <div style={{
                                    display: 'flex',
                                    flexWrap: 'wrap',
                                    gap: 8,
                                    padding: '8px 12px',
                                    background: 'var(--surface-2)',
                                    borderRadius: 6,
                                    minHeight: 40
                                }}>
                                    {renderNotificationChannels().length === 0 ? (
                                        <span style={{color: 'var(--text-3)', fontSize: 12}}>暂无可用渠道</span>
                                    ) : renderNotificationChannels().map(ch => (
                                        <label
                                            key={ch.id}
                                            style={{
                                                display: 'flex',
                                                alignItems: 'center',
                                                gap: 6,
                                                padding: '6px 12px',
                                                background: form.notification_channels.includes(ch.id) ? 'rgba(59, 130, 246, 0.15)' : 'var(--surface)',
                                                border: `1px solid ${form.notification_channels.includes(ch.id) ? '#3b82f6' : 'var(--border)'}`,
                                                borderRadius: 6,
                                                cursor: 'pointer',
                                                fontSize: 12
                                            }}
                                        >
                                            <input
                                                type="checkbox"
                                                checked={form.notification_channels.includes(ch.id)}
                                                onChange={() => handleChannelToggle(ch.id)}
                                                style={{display: 'none'}}
                                            />
                                            <i className={`bi bi-${form.notification_channels.includes(ch.id) ? 'check-square-fill' : 'square'}`}
                                               style={{color: form.notification_channels.includes(ch.id) ? '#3b82f6' : 'var(--text-3)'}}/>
                                            {ch.iconElement ? (
                                                <span style={{display: 'flex', alignItems: 'center'}}>{ch.iconElement}</span>
                                            ) : (
                                                <i className={ch.icon} style={{color: ch.color, fontSize: 14}}/>
                                            )}
                                            {ch.name}
                                        </label>
                                    ))}
                                </div>
                            </div>
                            <div style={formGroupStyle}>
                                <label style={{...labelStyle, display: 'flex', alignItems: 'center', gap: 8}}>
                                    重复发送告警
                                    <span style={{fontSize: 11, color: 'var(--text-3)', fontWeight: 400}}>
                                        (开启后每次检测到告警都会发送通知)
                                    </span>
                                </label>
                                <div style={{display: 'flex', alignItems: 'center', gap: 12}}>
                                    <div
                                        onClick={() => setForm({...form, repeat_notify: !form.repeat_notify})}
                                        style={{
                                            width: 44,
                                            height: 24,
                                            borderRadius: 12,
                                            background: form.repeat_notify ? '#3b82f6' : 'var(--surface-3)',
                                            cursor: 'pointer',
                                            position: 'relative',
                                            transition: 'background 0.2s'
                                        }}
                                    >
                                        <div style={{
                                            width: 20,
                                            height: 20,
                                            borderRadius: '50%',
                                            background: '#fff',
                                            position: 'absolute',
                                            top: 2,
                                            left: form.repeat_notify ? 22 : 2,
                                            transition: 'left 0.2s',
                                            boxShadow: '0 1px 3px rgba(0,0,0,0.2)'
                                        }}/>
                                    </div>
                                    <span style={{fontSize: 13, color: 'var(--text-2)'}}>
                                        {form.repeat_notify ? '已开启' : '已关闭'}
                                    </span>
                                </div>
                            </div>
                        </div>
                        <div style={modalFooterStyle}>
                            <button
                                onClick={() => {setShowForm(false); setEditingRule(null);}}
                                style={cancelBtnStyle}
                            >
                                取消
                            </button>
                            <button
                                onClick={handleSubmit}
                                style={confirmBtnStyle}
                            >
                                <i className="bi bi-check-lg"/>{editingRule ? '保存' : '创建'}
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {/* 设备组主机列表弹窗 */}
            {showGroupHostsModal && groupHostsRule && (
                <div style={modalOverlayStyle} onClick={() => { setShowGroupHostsModal(false); setGroupHostsRule(null); setGroupHostsPage(1); }}>
                    <div style={{...modalStyle, maxWidth: 800, display: 'flex', flexDirection: 'column', maxHeight: '80vh'}} onClick={e => e.stopPropagation()}>
                        {/* 固定标题 */}
                        <div style={{...modalHeaderStyle, flexShrink: 0}}>
                            <h3 style={{margin: 0, fontSize: 16, fontWeight: 600}}>
                                <i className="bi bi-collection" style={{marginRight: 8, color: '#8b5cf6'}}/>
                                {groupHostsRule.host_group_name || '设备组'} - 主机列表
                            </h3>
                            <button
                                onClick={() => { setShowGroupHostsModal(false); setGroupHostsRule(null); setGroupHostsPage(1); }}
                                style={{background: 'none', border: 'none', cursor: 'pointer', color: 'var(--text-3)'}}
                            >
                                <i className="bi bi-x-lg"/>
                            </button>
                        </div>
                        {/* 可滚动的主机列表区域 */}
                        <div style={{flex: 1, overflow: 'auto', padding: 16}}>
                            {(() => {
                                const group = hostGroups.find(g => g.id === groupHostsRule.host_group_id);
                                const hostIds = group?.host_ids || [];
                                const groupHosts = hostIds.map(hid => hosts.find(h => h.id === hid)).filter(Boolean);
                                if (groupHosts.length === 0) {
                                    return (
                                        <div style={{padding: 30, textAlign: 'center', color: 'var(--text-3)', fontSize: 13}}>
                                            该设备组内暂无设备
                                        </div>
                                    );
                                }
                                const totalPages = Math.ceil(groupHosts.length / groupHostsPageSize);
                                const pagedHosts = groupHosts.slice((groupHostsPage - 1) * groupHostsPageSize, groupHostsPage * groupHostsPageSize);
                                return (
                                    <div style={{display: 'flex', flexDirection: 'column', gap: 6}}>
                                        {pagedHosts.map(h => (
                                            <div key={h.id} style={{
                                                display: 'flex', alignItems: 'center', gap: 12,
                                                padding: '8px 12px', borderRadius: 6,
                                                background: 'var(--surface-2)', border: '1px solid var(--border)',
                                                fontSize: 13
                                            }}>
                                                <i className="bi bi-pc-display" style={{color: 'var(--text-3)', fontSize: 16}}/>
                                                <div style={{flex: 1, minWidth: 0}}>
                                                    <div style={{fontWeight: 500, color: 'var(--text)'}}>{h.name}</div>
                                                    <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 2}}>{h.ip_address}</div>
                                                </div>
                                                <span style={{
                                                    padding: '2px 8px', borderRadius: 4, fontSize: 11,
                                                    background: h.status === 'online' ? 'rgba(16,185,129,0.12)' : 'rgba(239,68,68,0.12)',
                                                    color: h.status === 'online' ? '#10b981' : '#ef4444'
                                                }}>
                                                    {h.status === 'online' ? '在线' : '离线'}
                                                </span>
                                            </div>
                                        ))}
                                    </div>
                                );
                            })()}
                        </div>
                        {/* 固定底部分页栏 */}
                        {(() => {
                            const group = hostGroups.find(g => g.id === groupHostsRule.host_group_id);
                            const hostIds = group?.host_ids || [];
                            const groupHosts = hostIds.map(hid => hosts.find(h => h.id === hid)).filter(Boolean);
                            if (groupHosts.length === 0) return null;
                            const totalPages = Math.ceil(groupHosts.length / groupHostsPageSize);
                            return (
                                <div style={{flexShrink: 0, borderTop: '1px solid var(--border)', padding: '12px 16px', display: 'flex', alignItems: 'center', justifyContent: 'space-between', background: 'var(--surface)'}}>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>每页</span>
                                        <select value={groupHostsPageSize} onChange={e => {setGroupHostsPageSize(Number(e.target.value)); setGroupHostsPage(1);}} style={{padding: '2px 4px', border: '1px solid var(--border)', borderRadius: 3, fontSize: 11, background: 'var(--surface-2)', color: 'var(--text)'}}>
                                            <option value={5}>5</option><option value={10}>10</option><option value={20}>20</option><option value={50}>50</option><option value={100}>100</option><option value={500}>500</option>
                                        </select>
                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>条</span>
                                    </div>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 4}}>
                                        <span style={{fontSize: 11, color: 'var(--text-3)', marginRight: 6}}>共{groupHosts.length}台 {groupHostsPage}/{totalPages}</span>
                                        <button onClick={() => setGroupHostsPage(1)} disabled={groupHostsPage === 1} style={{padding: '2px 6px', fontSize: 11, background: 'none', border: '1px solid var(--border)', borderRadius: 3, cursor: groupHostsPage === 1 ? 'not-allowed' : 'pointer', color: 'var(--text-2)', opacity: groupHostsPage === 1 ? 0.5 : 1}}>首页</button>
                                        <button onClick={() => setGroupHostsPage(p => Math.max(1, p - 1))} disabled={groupHostsPage === 1} style={{padding: '2px 6px', fontSize: 11, background: 'none', border: '1px solid var(--border)', borderRadius: 3, cursor: groupHostsPage === 1 ? 'not-allowed' : 'pointer', color: 'var(--text-2)', opacity: groupHostsPage === 1 ? 0.5 : 1}}>上一页</button>
                                        <button onClick={() => setGroupHostsPage(p => Math.min(totalPages, p + 1))} disabled={groupHostsPage >= totalPages} style={{padding: '2px 6px', fontSize: 11, background: 'none', border: '1px solid var(--border)', borderRadius: 3, cursor: groupHostsPage >= totalPages ? 'not-allowed' : 'pointer', color: 'var(--text-2)', opacity: groupHostsPage >= totalPages ? 0.5 : 1}}>下一页</button>
                                        <button onClick={() => setGroupHostsPage(totalPages)} disabled={groupHostsPage >= totalPages} style={{padding: '2px 6px', fontSize: 11, background: 'none', border: '1px solid var(--border)', borderRadius: 3, cursor: groupHostsPage >= totalPages ? 'not-allowed' : 'pointer', color: 'var(--text-2)', opacity: groupHostsPage >= totalPages ? 0.5 : 1}}>末页</button>
                                    </div>
                                </div>
                            );
                        })()}
                        {/* 固定底部按钮 */}
                        <div style={{...modalFooterStyle, flexShrink: 0}}>
                            <button
                                onClick={() => { setShowGroupHostsModal(false); setGroupHostsRule(null); setGroupHostsPage(1); }}
                                style={cancelBtnStyle}
                            >
                                关闭
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {/* 设备组管理弹窗 */}
            {showGroupModal && (
                <div style={modalOverlayStyle}>
                    <div style={{...modalStyle, maxWidth: 900}}>
                        <div style={modalHeaderStyle}>
                            <h3 style={{margin: 0, fontSize: 16, fontWeight: 600}}>
                                {editingGroup ? '编辑设备组' : '新建设备组'}
                            </h3>
                            <button onClick={() => setShowGroupModal(false)} style={{background: 'none', border: 'none', fontSize: 20, cursor: 'pointer', color: 'var(--text-3)'}}>
                                <i className="bi bi-x-lg"/>
                            </button>
                        </div>
                        <div style={modalBodyStyle}>
                            <div style={{display: 'flex', gap: 24}}>
                                {/* 左侧：表单 */}
                                <div style={{flex: 1, minWidth: 0}}>
                                    <div style={formGroupStyle}>
                                        <label style={labelStyle}>组名 *</label>
                                        <input
                                            type="text"
                                            value={groupForm.name}
                                            onChange={e => setGroupForm({...groupForm, name: e.target.value})}
                                            placeholder="请输入设备组名称"
                                            style={inputStyle}
                                        />
                                    </div>
                                    <div style={formGroupStyle}>
                                        <label style={labelStyle}>描述</label>
                                        <input
                                            type="text"
                                            value={groupForm.description}
                                            onChange={e => setGroupForm({...groupForm, description: e.target.value})}
                                            placeholder="设备组描述（可选）"
                                            style={inputStyle}
                                        />
                                    </div>
                                    <div style={formGroupStyle}>
                                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                                            <label style={labelStyle}>选择设备</label>
                                            <label style={{display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer', fontSize: 12, color: 'var(--text-2)'}}>
                                                <input
                                                    type="checkbox"
                                                    checked={hosts.length > 0 && groupForm.host_ids.length === hosts.length}
                                                    onChange={() => {
                                                        if (groupForm.host_ids.length === hosts.length) {
                                                            setGroupForm({...groupForm, host_ids: []});
                                                        } else {
                                                            setGroupForm({...groupForm, host_ids: hosts.map(h => h.id)});
                                                        }
                                                    }}
                                                    style={{cursor: 'pointer'}}
                                                />
                                                全选
                                            </label>
                                        </div>
                                        <div style={{maxHeight: 200, overflow: 'auto', border: '1px solid var(--border)', borderRadius: 6, padding: 8}}>
                                            {hosts.length === 0 ? (
                                                <div style={{padding: 20, textAlign: 'center', color: 'var(--text-3)', fontSize: 13}}>暂无设备</div>
                                            ) : (
                                                hosts.map(host => (
                                                    <label key={host.id} style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 8px', cursor: 'pointer', borderRadius: 4, background: groupForm.host_ids.includes(host.id) ? 'rgba(59, 130, 246, 0.1)' : 'transparent'}}>
                                                        <input
                                                            type="checkbox"
                                                            checked={groupForm.host_ids.includes(host.id)}
                                                            onChange={() => toggleGroupHost(host.id)}
                                                            style={{cursor: 'pointer'}}
                                                        />
                                                        <span style={{fontSize: 13, color: 'var(--text)'}}>{host.name}</span>
                                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>({host.ip_address})</span>
                                                    </label>
                                                ))
                                            )}
                                        </div>
                                        <div style={{marginTop: 8, fontSize: 12, color: 'var(--text-3)'}}>
                                            已选择 {groupForm.host_ids.length} / {hosts.length} 台设备
                                        </div>
                                    </div>
                                </div>
                                {/* 右侧：已有设备组列表 */}
                                <div style={{width: 320, flexShrink: 0, borderLeft: '1px solid var(--border)', paddingLeft: 24}}>
                                    <div style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', marginBottom: 12, display: 'flex', alignItems: 'center', gap: 6}}>
                                        <i className="bi bi-collection" style={{fontSize: 14}}/>已有设备组
                                        <span style={{fontSize: 11, color: 'var(--text-3)', fontWeight: 400}}>({hostGroups.length})</span>
                                    </div>
                                    {hostGroups.length === 0 ? (
                                        <div style={{padding: 30, textAlign: 'center', color: 'var(--text-3)', fontSize: 13, border: '1px dashed var(--border)', borderRadius: 6}}>暂无设备组</div>
                                    ) : (
                                        <div style={{display: 'flex', flexDirection: 'column', gap: 8, maxHeight: 340, overflowY: 'auto'}}>
                                            {hostGroups.map(group => (
                                                <div key={group.id} style={{
                                                    padding: '10px 12px',
                                                    border: editingGroup?.id === group.id ? '1px solid #3b82f6' : '1px solid var(--border)',
                                                    borderRadius: 8,
                                                    background: editingGroup?.id === group.id ? 'rgba(59, 130, 246, 0.06)' : 'var(--surface-2)',
                                                }}>
                                                    <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', marginBottom: 4}}>
                                                        <div style={{fontWeight: 500, fontSize: 13, color: 'var(--text)'}}>{group.name}</div>
                                                        <div style={{display: 'flex', gap: 4}}>
                                                            <button
                                                                onClick={() => handleEditGroup(group)}
                                                                title="编辑"
                                                                style={{background: 'none', border: 'none', cursor: 'pointer', color: '#3b82f6', fontSize: 13, padding: '2px 4px', borderRadius: 4}}
                                                            >
                                                                <i className="bi bi-pencil"/>
                                                            </button>
                                                            <button
                                                                onClick={() => handleDeleteGroup(group.id)}
                                                                title="删除"
                                                                style={{background: 'none', border: 'none', cursor: 'pointer', color: '#ef4444', fontSize: 13, padding: '2px 4px', borderRadius: 4}}
                                                            >
                                                                <i className="bi bi-trash"/>
                                                            </button>
                                                        </div>
                                                    </div>
                                                    {group.description && (
                                                        <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>{group.description}</div>
                                                    )}
                                                    <div style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                        {group.host_ids?.length || 0} 台设备
                                                    </div>
                                                </div>
                                            ))}
                                        </div>
                                    )}
                                </div>
                            </div>
                        </div>
                        <div style={modalFooterStyle}>
                            <button onClick={() => setShowGroupModal(false)} style={cancelBtnStyle}>取消</button>
                            <button onClick={handleSaveGroup} style={confirmBtnStyle}>
                                <i className="bi bi-check-lg"/>{editingGroup ? '保存' : '创建'}
                            </button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}

const actionBtnStyle = {
    background: 'none',
    border: 'none',
    cursor: 'pointer',
    fontSize: 14,
    padding: 4,
    borderRadius: 4,
    transition: 'background 0.2s'
};

const modalOverlayStyle = {
    position: 'fixed',
    top: 0,
    left: 0,
    right: 0,
    bottom: 0,
    background: 'rgba(0, 0, 0, 0.5)',
    display: 'flex',
    justifyContent: 'center',
    alignItems: 'center',
    zIndex: 1000
};

const modalStyle = {
    background: 'var(--surface)',
    borderRadius: 12,
    width: '90%',
    maxWidth: 750,
    maxHeight: '90vh',
    overflow: 'auto',
    boxShadow: '0 20px 60px rgba(0, 0, 0, 0.3)'
};

const modalHeaderStyle = {
    display: 'flex',
    justifyContent: 'space-between',
    alignItems: 'center',
    padding: '16px 20px',
    borderBottom: '1px solid var(--border)'
};

const modalBodyStyle = {
    padding: 20
};

const modalFooterStyle = {
    display: 'flex',
    justifyContent: 'flex-end',
    gap: 12,
    padding: '16px 20px',
    borderTop: '1px solid var(--border)'
};

const formGroupStyle = {
    marginBottom: 16
};

const labelStyle = {
    display: 'block',
    marginBottom: 6,
    fontSize: 13,
    fontWeight: 500,
    color: 'var(--text)'
};

const inputStyle = {
    width: '100%',
    padding: '8px 12px',
    border: '1px solid var(--border)',
    borderRadius: 6,
    background: 'var(--surface-2)',
    color: 'var(--text)',
    fontSize: 13,
    outline: 'none',
    boxSizing: 'border-box'
};

const selectStyle = {
    width: '100%',
    padding: '8px 12px',
    border: '1px solid var(--border)',
    borderRadius: 6,
    background: 'var(--surface-2)',
    color: 'var(--text)',
    fontSize: 13,
    outline: 'none',
    boxSizing: 'border-box',
    cursor: 'pointer',
    appearance: 'none',
    backgroundImage: `url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 12 12'%3E%3Cpath fill='%236b7280' d='M6 8L1 3h10z'/%3E%3C/svg%3E")`,
    backgroundRepeat: 'no-repeat',
    backgroundPosition: 'right 10px center',
    paddingRight: 30
};

const cancelBtnStyle = {
    padding: '8px 16px',
    background: 'var(--surface-2)',
    color: 'var(--text)',
    border: '1px solid var(--border)',
    borderRadius: 6,
    cursor: 'pointer',
    fontSize: 13
};

const confirmBtnStyle = {
    padding: '8px 16px',
    background: 'transparent',
    color: 'var(--text)',
    border: '1px solid var(--border)',
    borderRadius: 6,
    cursor: 'pointer',
    fontSize: 13,
    fontWeight: 500,
    display: 'flex',
    alignItems: 'center',
    gap: 6
};
