import React, {useState, useEffect} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import {getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';

export default function ProbePolicyList() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const authHeaders = () => { const t = getStoredAuthToken(); return t ? {Authorization: `Bearer ${t}`} : {}; };
    const [loading, setLoading] = useState(true);
    const [permissions, setPermissions] = useState({read: null, create: false, update: false, delete: false, execute: false});
    const [probeTemplates, setProbeTemplates] = useState([]);
    const [showTemplateForm, setShowTemplateForm] = useState(false);
    const [templateForm, setTemplateForm] = useState({
        name: '', probe_type: 'ssh', port: 22, timeout: 5,
        snmp_version: 'v2c', community: '', snmp_user: '', snmp_auth_pwd: '', snmp_enc_pwd: '',
        host_ids: [], periodic: false, interval_min: '5'
    });
    const [editingTemplate, setEditingTemplate] = useState(null);
    const [allHosts, setAllHosts] = useState([]);
    const [testingSnmp, setTestingSnmp] = useState(false);
    const [testResult, setTestResult] = useState(null);
    const [runningTasks, setRunningTasks] = useState({});
    const [showHistory, setShowHistory] = useState(false);
    const [probeHistory, setProbeHistory] = useState([]);
    const [optimisticProbe, setOptimisticProbe] = useState(null);
    const [historyPage, setHistoryPage] = useState(1);
    const [historyPageSize, setHistoryPageSize] = useState(5);
    const [collapseTemplates, setCollapseTemplates] = useState(false);
    const [templateSearch, setTemplateSearch] = useState('');
    const [templatePage, setTemplatePage] = useState(1);
    const [templatePageSize, setTemplatePageSize] = useState(10);
    const [collapseSysProbe, setCollapseSysProbe] = useState(false);
    const [sysTaskSearch, setSysTaskSearch] = useState('');
    const [showSysProbeModal, setShowSysProbeModal] = useState(false);
    const [sysProbePresets, setSysProbePresets] = useState([]);
    const [sysProbeForm, setSysProbeForm] = useState({name: '', probe_type: 'ssh', timeout: 5, host_ids: [], periodic: false, interval_min: '5', selected_preset: null, snmp_version: 'v2c', community: 'public', snmp_user: '', snmp_auth_pwd: '', snmp_enc_pwd: '', mapping_rule_id: ''});
    const [showSysProbeHistory, setShowSysProbeHistory] = useState(false);
    const [sysProbeHistory, setSysProbeHistory] = useState([]);
    const [sysHistoryPage, setSysHistoryPage] = useState(1);
    const [sysHistoryPageSize, setSysHistoryPageSize] = useState(5);
    const [expandedHistory, setExpandedHistory] = useState({});
    const [sysProbeTasks, setSysProbeTasks] = useState([]);
    const [sysProbeRunning, setSysProbeRunning] = useState({});
    const [sysTaskPage, setSysTaskPage] = useState(1);
    const [sysTaskPageSize, setSysTaskPageSize] = useState(10);
    const [showMappingRules, setShowMappingRules] = useState(false);
    const [mappingRules, setMappingRules] = useState([]);
    const [editMappingRule, setEditMappingRule] = useState(null);
    const [showMappingRuleForm, setShowMappingRuleForm] = useState(false);
    const [mappingRuleForm, setMappingRuleForm] = useState({name: '', field: '', field_label: '', pattern: '', script: '', description: '', probe_type: 'snmp', enabled: true});
    const [hostsMonitorFields, setHostsMonitorFields] = useState([]);
    const [editField, setEditField] = useState(null);
    const [fieldForm, setFieldForm] = useState({field_name: '', field_label: '', field_type: 'text', description: '', is_required: false});
    const [mappingTab, setMappingTab] = useState('rules');
    const [toast, setToast] = useState(null);
    const showToast = (msg, type = 'success') => { setToast({msg, type}); setTimeout(() => setToast(null), 2500); };

    // Check permissions
    useEffect(() => {
        const cmdbBase = getCmdbApiBase();
        const token = localStorage.getItem('promptflow_auth_token');
        const headers = token ? { Authorization: `Bearer ${token}` } : {};
        const checkPerms = async () => {
            try {
                const results = await Promise.all([
                    fetch(`${cmdbBase}/api/check-permission?resource_type=probe-policy&resource_id=*&permission=probe-policy:read`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=probe-policy&resource_id=*&permission=probe-policy:create`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=probe-policy&resource_id=*&permission=probe-policy:update`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=probe-policy&resource_id=*&permission=probe-policy:delete`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=probe-policy&resource_id=*&permission=probe-policy:execute`, {headers}).then(r => r.json()),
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
        checkPerms();
    }, []);

    useEffect(() => {
        if (permissions.read) {
            fetchProbeTemplates();
            fetchHosts();
            fetchProbeHistory();
            fetchRunningTasks();
            fetchSysProbeTasks();
            fetchSysProbeRunning();
        }
    }, [permissions.read]);

    // Periodically check running state
    useEffect(() => {
        const hasRunning = Object.values(runningTasks).some(v => v);
        if (!hasRunning) return;
        const timer = setInterval(() => {
            fetchRunningTasks();
            fetchProbeHistory();
        }, 3000);
        return () => clearInterval(timer);
    }, [runningTasks]);

    // 当探测任务结束（runningTasks中不再标记为运行中）时，清除乐观记录
    useEffect(() => {
        if (!optimisticProbe) return;
        if (!runningTasks[optimisticProbe.template_id]) {
            // 延迟清除，等最后一次轮询拿到真实数据
            const timer = setTimeout(() => setOptimisticProbe(null), 3500);
            return () => clearTimeout(timer);
        }
    }, [runningTasks, optimisticProbe]);

    useEffect(() => {
        const hasRunning = Object.values(sysProbeRunning).some(v => v);
        if (!hasRunning) return;
        const timer = setInterval(() => {
            fetchSysProbeRunning();
            fetchSysProbeHistory();
        }, 3000);
        return () => clearInterval(timer);
    }, [sysProbeRunning]);

    const fetchRunningTasks = async () => {
        try {
            const r = await fetch('/api/surveillance/host-monitor/probe-task/running', {headers: authHeaders()});
            const d = await r.json();
            if (d.template_id && d.status === 'running') {
                setRunningTasks(prev => ({...prev, [d.template_id]: true}));
            } else {
                setRunningTasks({});
            }
        } catch(e) { console.error(e); }
    };

    const fetchProbeTemplates = async () => {
        try {
            setLoading(true);
            const r = await fetch('/api/surveillance/host-monitor/probe-templates', {headers: authHeaders()});
            const d = await r.json();
            setProbeTemplates(d.items || []);
        } catch(e) { console.error(e); } finally { setLoading(false); }
    };

    const fetchHosts = async () => {
        try {
            const r = await fetch('/api/surveillance/host-monitor/hosts', {headers: authHeaders()});
            const d = await r.json();
            setAllHosts(d.items || []);
        } catch(e) { console.error(e); }
    };

    const fetchProbeHistory = async () => {
        try {
            const r = await fetch('/api/surveillance/host-monitor/probe-history', {headers: authHeaders()});
            const d = await r.json();
            setProbeHistory(d.items || []);
        } catch(e) { console.error(e); }
    };

    const fetchSysProbePresets = async () => {
        try {
            const r = await fetch('/api/surveillance/sys-probe-policies?preset=false', {headers: authHeaders()});
            const d = await r.json();
            setSysProbePresets(d.items || []);
        } catch(e) { console.error(e); }
    };

    const fetchSysProbeHistory = async () => {
        try {
            const r = await fetch('/api/surveillance/sys-probe-history', {headers: authHeaders()});
            const d = await r.json();
            setSysProbeHistory(d.items || []);
        } catch(e) { console.error(e); }
    };

    const fetchSysProbeTasks = async () => {
        try {
            const r = await fetch('/api/surveillance/sys-probe-tasks', {headers: authHeaders()});
            const d = await r.json();
            setSysProbeTasks(d.items || []);
        } catch(e) { console.error(e); }
    };

    const fetchSysProbeRunning = async () => {
        try {
            const r = await fetch('/api/surveillance/sys-probe-history', {headers: authHeaders()});
            const d = await r.json();
            const history = d.items || [];
            const running = {};
            history.forEach(h => {
                if (h.status === 'running' && h.policy_id) {
                    running[h.policy_id] = true;
                }
            });
            setSysProbeRunning(running);
        } catch(e) { console.error(e); }
    };

    const fetchMappingRules = async () => {
        try {
            const r = await fetch('/api/surveillance/sys-probe-mapping-rules', {headers: authHeaders()});
            const d = await r.json();
            setMappingRules(d.items || []);
        } catch(e) { console.error(e); }
    };

    const handleSaveMappingRule = async () => {
        if (!mappingRuleForm.name || !mappingRuleForm.field) { alert('请填写完整信息'); return; }
        try {
            const url = editMappingRule ? `/api/surveillance/sys-probe-mapping-rules/${editMappingRule.id}` : '/api/surveillance/sys-probe-mapping-rules';
            const method = editMappingRule ? 'PUT' : 'POST';
            const r = await fetch(url, {
                method,
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify(mappingRuleForm),
            });
            if (r.ok) {
                fetchMappingRules();
                setEditMappingRule(null);
                setMappingRuleForm({name: '', field: '', field_label: '', pattern: '', script: '', description: '', probe_type: 'snmp', enabled: true});
            }
        } catch(e) { alert('保存失败'); }
    };

    const handleDeleteMappingRule = async (id) => {
        if (!confirm('确定删除？')) return;
        try {
            await fetch(`/api/surveillance/sys-probe-mapping-rules/${id}`, {method: 'DELETE', headers: authHeaders()});
            fetchMappingRules();
        } catch(e) { alert('删除失败'); }
    };

    const fetchHostsMonitorFields = async () => {
        try {
            const r = await fetch('/api/surveillance/hosts-monitor/fields', {headers: authHeaders()});
            const d = await r.json();
            setHostsMonitorFields(d.items || []);
        } catch(e) { console.error(e); }
    };

    const handleSaveField = async () => {
        if (!fieldForm.field_name) { alert('请填写字段ID'); return; }
        try {
            const url = editField ? `/api/surveillance/hosts-monitor/fields/${editField.id}` : '/api/surveillance/hosts-monitor/fields';
            const method = editField ? 'PUT' : 'POST';
            const r = await fetch(url, {
                method,
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify(fieldForm),
            });
            if (r.ok) {
                fetchHostsMonitorFields();
                setEditField(null);
                setFieldForm({field_name: '', field_label: '', field_type: 'text', description: '', is_required: false});
            }
        } catch(e) { alert('保存失败'); }
    };

    const handleDeleteField = async (id) => {
        if (!confirm('确定删除此字段？相关数据也会被清除')) return;
        try {
            await fetch(`/api/surveillance/hosts-monitor/fields/${id}`, {method: 'DELETE', headers: authHeaders()});
            fetchHostsMonitorFields();
        } catch(e) { alert('删除失败'); }
    };

    const handleSysProbe = async (taskId) => {
        if (!confirm('确定立即执行探测？')) return;
        try {
            const r = await fetch(`/api/surveillance/sys-probe-tasks/${taskId}/run`, {method: 'POST', headers: authHeaders()});
            if (r.ok) {
                showToast('探测任务已下发');
                fetchSysProbeHistory();
            } else {
                const err = await r.json();
                showToast(err.error || '探测任务提交失败', 'error');
            }
        } catch(e) {
            showToast('探测任务提交失败: ' + e.message, 'error');
        }
    };

    const handleEditSysProbe = (task) => {
        const probeType = (task.probe_type === 'ssh_python' || task.probe_type === 'ssh_shell') ? 'ssh' : task.probe_type;
        setSysProbeForm({
            name: task.name,
            probe_type: probeType,
            timeout: task.timeout,
            host_ids: task.host_ids || [],
            periodic: task.periodic,
            interval_min: String(task.interval_min || 5),
            selected_preset: {id: task.template_id, name: task.template_name, os_type: task.os_type, probe_type: task.probe_type},
            snmp_version: task.snmp_version || 'v2c',
            community: task.community || 'public',
            snmp_user: task.snmp_user || '',
            snmp_auth_pwd: task.snmp_auth_pwd || '',
            snmp_enc_pwd: task.snmp_enc_pwd || '',
            mapping_rule_id: task.mapping_rule_id || '',
            editing_id: task.id,
        });
        fetchSysProbePresets();
        fetchMappingRules();
        setShowSysProbeModal(true);
    };

    const handleDeleteSysProbe = async (id) => {
        if (!confirm('确定删除？')) return;
        try {
            await fetch(`/api/surveillance/sys-probe-tasks/${id}`, {method: 'DELETE', headers: authHeaders()});
            fetchSysProbeTasks();
        } catch(e) { alert('删除失败'); }
    };

    const handleCreateSysProbe = async () => {
        if (!sysProbeForm.name || !sysProbeForm.selected_preset) return;
        try {
            const body = {
                name: sysProbeForm.name,
                probe_type: sysProbeForm.selected_preset.probe_type || sysProbeForm.probe_type,
                os_type: sysProbeForm.selected_preset.os_type,
                template_id: sysProbeForm.selected_preset.id,
                template_name: sysProbeForm.selected_preset.name,
                timeout: sysProbeForm.timeout,
                host_ids: sysProbeForm.host_ids,
                periodic: sysProbeForm.periodic,
                interval_min: parseInt(sysProbeForm.interval_min) || 5,
                mapping_rule_id: sysProbeForm.mapping_rule_id || '',
            };
            if (body.probe_type === 'snmp') {
                body.snmp_version = sysProbeForm.snmp_version;
                body.community = sysProbeForm.community;
                body.snmp_user = sysProbeForm.snmp_user;
                body.snmp_auth_pwd = sysProbeForm.snmp_auth_pwd;
                body.snmp_enc_pwd = sysProbeForm.snmp_enc_pwd;
            }
            const isEdit = sysProbeForm.editing_id;
            const url = isEdit ? `/api/surveillance/sys-probe-tasks/${sysProbeForm.editing_id}` : '/api/surveillance/sys-probe-tasks';
            const method = isEdit ? 'PUT' : 'POST';
            const r = await fetch(url, {
                method,
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify(body),
            });
            if (r.ok) {
                setShowSysProbeModal(false);
                setSysProbeForm(prev => ({...prev, editing_id: null}));
                fetchSysProbeTasks();
            } else {
                const err = await r.json();
                alert(err.error || '操作失败');
            }
        } catch(e) {
            alert('操作失败: ' + e.message);
        }
    };

    const handleProbe = async (templateId) => {
        if (runningTasks[templateId]) return;
        if (!confirm('确定立即执行探测？')) return;
        try {
            const r = await fetch('/api/surveillance/host-monitor/probe', { method: 'POST', headers: {...authHeaders(), 'Content-Type': 'application/json'}, body: JSON.stringify({template_id: templateId, host_ids: []}) });
            if (r.ok) {
                const tmpl = probeTemplates.find(t => t.id === templateId);
                const hostCount = tmpl?.host_ids?.length || 0;
                // 设置乐观记录到独立state，不影响probeHistory
                setOptimisticProbe({
                    id: 'ph_optimistic_' + Date.now(),
                    template_id: templateId,
                    template_name: tmpl?.name || templateId,
                    status: 'running',
                    total_hosts: hostCount,
                    online_count: 0,
                    offline_count: 0,
                    results: [],
                    created_at: new Date().toISOString(),
                });
                setRunningTasks(prev => ({...prev, [templateId]: true}));
                showToast('探测任务已下发');
            }
        } catch(e) { showToast('探测任务提交失败', 'error'); }
    };

    const handleCreateTemplate = async () => {
        try {
            const url = editingTemplate ? `/api/surveillance/host-monitor/probe-templates/${editingTemplate.id}` : '/api/surveillance/host-monitor/probe-templates';
            const method = editingTemplate ? 'PUT' : 'POST';
            const submitData = {...templateForm, interval_min: parseInt(templateForm.interval_min) || 5, port: parseInt(templateForm.port) || 22};
            const res = await fetch(url, { method, headers: {...authHeaders(), 'Content-Type': 'application/json'}, body: JSON.stringify(submitData) });
            if (!res.ok) throw new Error('Failed');
            setShowTemplateForm(false);
            setEditingTemplate(null);
            resetForm();
            fetchProbeTemplates();
        } catch(e) { alert('保存失败: ' + e.message); }
    };

    const resetForm = () => {
        setTemplateForm({
            name: '', probe_type: 'ssh', port: 22, timeout: 5,
            snmp_version: 'v2c', community: '', snmp_user: '', snmp_auth_pwd: '', snmp_enc_pwd: '',
            host_ids: [], periodic: false, interval_min: '5'
        });
    };

    const handleEditTemplate = (tmpl) => {
        setEditingTemplate(tmpl);
        setTemplateForm({
            name: tmpl.name, probe_type: tmpl.probe_type, port: tmpl.port, timeout: tmpl.timeout,
            snmp_version: tmpl.snmp_version || 'v2c', community: tmpl.community || '',
            snmp_user: tmpl.snmp_user || '', snmp_auth_pwd: tmpl.snmp_auth_pwd || '',
            snmp_enc_pwd: tmpl.snmp_enc_pwd || '', host_ids: tmpl.host_ids || [],
            periodic: tmpl.periodic || false, interval_min: String(tmpl.interval_min || 5)
        });
        setTestResult(null);
        setShowTemplateForm(true);
    };

    const handleDeleteTemplate = async (id) => {
        if (!confirm('确定删除？')) return;
        try { await fetch(`/api/surveillance/host-monitor/probe-templates/${id}`, {method: 'DELETE', headers: authHeaders()}); fetchProbeTemplates(); } catch(e) { alert('删除失败'); }
    };

    const handleTestSnmp = async () => {
        const host = allHosts.find(h => templateForm.host_ids.includes(h.id));
        if (!host) { alert('请先选择一台设备'); return; }
        try {
            setTestingSnmp(true); setTestResult(null);
            const res = await fetch('/api/surveillance/host-monitor/test-snmp', { method: 'POST', headers: {...authHeaders(), 'Content-Type': 'application/json'}, body: JSON.stringify({ target: host.ip_address, port: templateForm.port, version: templateForm.snmp_version, community: templateForm.community, username: templateForm.snmp_user, auth_pwd: templateForm.snmp_auth_pwd, enc_pwd: templateForm.snmp_enc_pwd }) });
            setTestResult(await res.json());
        } catch(e) { setTestResult({success: false, error: e.message}); } finally { setTestingSnmp(false); }
    };

    const toggleTemplateHost = (id) => setTemplateForm(prev => ({...prev, host_ids: prev.host_ids.includes(id) ? prev.host_ids.filter(x => x !== id) : [...prev.host_ids, id]}));
    const toggleAllTemplateHosts = () => setTemplateForm(prev => ({...prev, host_ids: prev.host_ids.length === allHosts.length ? [] : allHosts.map(h => h.id)}));

    if (permissions.read === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar title="策略管理" subtitle="管理探测策略配置" brandIcon="bi bi-list-check" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
                <div className="app-content wrap-flat common-page-wrap">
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
                title="策略管理"
                subtitle="管理探测策略配置"
                brandIcon="bi bi-list-check"
                featureName="策略管理"
                message="您没有访问策略管理的权限，请联系管理员"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={logout}
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            {toast && (
                <div style={{position: 'fixed', top: 20, left: '50%', transform: 'translateX(-50%)', zIndex: 9999, padding: '10px 24px', borderRadius: 8, fontSize: 13, fontWeight: 500, color: '#fff', background: toast.type === 'error' ? '#ef4444' : '#22c55e', boxShadow: '0 4px 12px rgba(0,0,0,0.15)'}}>
                    {toast.type === 'error' ? <i className="bi bi-exclamation-circle" style={{marginRight: 6}}/> : <i className="bi bi-check-circle" style={{marginRight: 6}}/>}{toast.msg}
                </div>
            )}
            <AppSidebar title="策略管理" subtitle="管理探测策略配置" brandIcon="bi bi-list-check" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
            <div className="app-content wrap-flat common-page-wrap">
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    padding: '16px 16px 0 16px',
                    flex: 1,
                    minHeight: 0,
                    overflow: 'auto',
                    display: 'flex',
                    flexDirection: 'column',
                }}>
                <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, marginBottom: 16}}>
                    <div onClick={() => setCollapseTemplates(!collapseTemplates)} style={{padding: '12px 16px', display: 'flex', alignItems: 'center', justifyContent: 'space-between', cursor: 'pointer', borderBottom: collapseTemplates ? 'none' : '1px solid var(--border)'}}>
                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                            <i className={`bi bi-chevron-${collapseTemplates ? 'right' : 'down'}`} style={{fontSize: 12, color: 'var(--text-3)'}}/>
                            <h3 style={{margin: 0, fontSize: 13, fontWeight: 600}}>设备存活性探测策略</h3>
                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>({probeTemplates.length})</span>
                        </div>
                        {!collapseTemplates && (
                            <div style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                                <input type="text" placeholder="搜索策略名称..." value={templateSearch} onChange={e => { setTemplateSearch(e.target.value); setTemplatePage(1); }}
                                       onClick={e => e.stopPropagation()} style={{padding: '4px 8px', fontSize: 12, borderRadius: 4, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--text)', outline: 'none', width: 160}}/>
                                <button onClick={(e) => {e.stopPropagation(); if (!showHistory) fetchProbeHistory(); setShowHistory(!showHistory);}} style={{padding: '4px 10px', background: showHistory ? 'var(--surface-2)' : 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11}}>
                                    <i className="bi bi-clock-history"/> 探测历史
                                </button>
                                <button onClick={(e) => {e.stopPropagation(); resetForm(); setEditingTemplate(null); setShowTemplateForm(true);}} style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11}}>
                                    <i className="bi bi-plus"/> 新建策略
                                </button>
                            </div>
                        )}
                    </div>
                    {!collapseTemplates && (
                        <div style={{padding: '12px 16px'}}>
                            {loading ? (
                                <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)'}}>加载中...</div>
                            ) : probeTemplates.length === 0 ? (
                                <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)'}}>暂无探测策略</div>
                            ) : (() => {
                                const q = templateSearch.toLowerCase();
                                const filtered = !q ? probeTemplates : probeTemplates.filter(t => t.name && t.name.toLowerCase().includes(q));
                                return filtered.length === 0 ? (
                                    <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)'}}>未找到匹配的策略</div>
                                ) : (<>
                                    <div style={{display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(200px, 1fr))', gap: 8}}>
                                        {filtered.slice((templatePage - 1) * templatePageSize, templatePage * templatePageSize).map(tmpl => (
                                            <div key={tmpl.id}
                                                onMouseEnter={e => { e.currentTarget.style.borderColor = 'rgb(59 130 246 / .5)'; }}
                                                onMouseLeave={e => { e.currentTarget.style.borderColor = 'var(--border)'; }}
                                                style={{padding: '8px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', transition: 'border-color 0.2s'}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                    <span title={tmpl.name} style={{fontWeight: 500, fontSize: 12, maxWidth: '8em', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', display: 'inline-block'}}>{tmpl.name}</span>
                                                    <button onClick={() => handleEditTemplate(tmpl)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', padding: 2, marginLeft: 'auto'}}><i className="bi bi-pencil" style={{fontSize: 10}}/></button>
                                                    <button onClick={() => handleDeleteTemplate(tmpl.id)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', padding: 2}}><i className="bi bi-x"/></button>
                                                </div>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 4, marginTop: 4}}>
                                                    <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 2, background: tmpl.probe_type === 'snmp' ? 'rgba(37, 99, 235, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: tmpl.probe_type === 'snmp' ? 'rgb(37, 99, 235)' : 'rgb(34, 197, 94)'}}>{tmpl.probe_type.toUpperCase()}</span>
                                                </div>
                                                <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 2}}>
                                                    {tmpl.port}端口 · {tmpl.timeout}s超时
                                                    {tmpl.periodic && <span style={{color: '#d97706', marginLeft: 6, fontWeight: 500}}><i className="bi bi-arrow-repeat" style={{fontSize: 9}}/> 每{tmpl.interval_min}分钟</span>}
                                                </div>
                                                <div style={{fontSize: 10, color: 'var(--accent)', marginTop: 2}}>绑定 {(tmpl.host_ids?.length || 0)} 台设备</div>
                                                <button onClick={() => handleProbe(tmpl.id)} style={{marginTop: 6, padding: '3px 8px', fontSize: 10, fontWeight: 500, background: 'var(--surface)', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer'}}>
                                                    <i className="bi bi-play-circle" style={{fontSize: 9}}/> 立即探测
                                                </button>
                                            </div>
                                        ))}
                                    </div>
                                    {filtered.length > templatePageSize && (
                                        <div style={{marginTop: 10, display: 'flex', alignItems: 'center', justifyContent: 'space-between'}}>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                <span style={{fontSize: 11, color: 'var(--text-3)'}}>每页</span>
                                                <select value={templatePageSize} onChange={(e) => {setTemplatePageSize(Number(e.target.value)); setTemplatePage(1);}} style={{padding: '2px 4px', border: '1px solid var(--border)', borderRadius: 3, fontSize: 11, background: 'var(--surface)', color: 'var(--text)'}}>
                                                    <option value={5}>5</option><option value={10}>10</option><option value={20}>20</option><option value={50}>50</option>
                                                </select>
                                                <span style={{fontSize: 11, color: 'var(--text-3)'}}>条</span>
                                            </div>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 4}}>
                                                <span style={{fontSize: 11, color: 'var(--text-3)', marginRight: 6}}>共{filtered.length}条 {templatePage}/{Math.max(1, Math.ceil(filtered.length / templatePageSize))}页</span>
                                                <PaginationBtn onClick={() => setTemplatePage(1)} disabled={templatePage === 1}>首页</PaginationBtn>
                                                <PaginationBtn onClick={() => setTemplatePage(p => Math.max(1, p - 1))} disabled={templatePage === 1}>上一页</PaginationBtn>
                                                <PaginationBtn onClick={() => setTemplatePage(p => Math.min(Math.ceil(filtered.length / templatePageSize), p + 1))} disabled={templatePage >= Math.ceil(filtered.length / templatePageSize)}>下一页</PaginationBtn>
                                                <PaginationBtn onClick={() => setTemplatePage(Math.ceil(filtered.length / templatePageSize))} disabled={templatePage >= Math.ceil(filtered.length / templatePageSize)}>末页</PaginationBtn>
                                            </div>
                                        </div>
                                    )}
                                </>)})()
                            }
                        </div>
                    )}
                </div>

                <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, marginBottom: 16}}>
                    <div onClick={() => setCollapseSysProbe(!collapseSysProbe)} style={{padding: '12px 16px', display: 'flex', alignItems: 'center', justifyContent: 'space-between', cursor: 'pointer', borderBottom: collapseSysProbe ? 'none' : '1px solid var(--border)'}}>
                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                            <i className={`bi bi-chevron-${collapseSysProbe ? 'right' : 'down'}`} style={{fontSize: 12, color: 'var(--text-3)'}}/>
                            <h3 style={{margin: 0, fontSize: 13, fontWeight: 600}}>自定义探测策略</h3>
                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>({sysProbeTasks.length})</span>
                        </div>
                        {!collapseSysProbe && (
                            <div style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                                <input type="text" placeholder="搜索策略名称..." value={sysTaskSearch} onChange={e => { setSysTaskSearch(e.target.value); setSysTaskPage(1); }}
                                       onClick={e => e.stopPropagation()} style={{padding: '4px 8px', fontSize: 12, borderRadius: 4, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--text)', outline: 'none', width: 160}}/>
                                <button onClick={(e) => {e.stopPropagation(); fetchMappingRules(); fetchHostsMonitorFields(); setShowMappingRules(true);}} style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11}}>
                                    <i className="bi bi-diagram-3"/> 探测映射规则
                                </button>

                                <button onClick={(e) => {e.stopPropagation(); navigate('/probe-policy/store');}} style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11}}>
                                    <i className="bi bi-shop"/> 策略商店
                                </button>

                                <button onClick={(e) => {e.stopPropagation(); fetchSysProbeHistory(); setShowSysProbeHistory(true);}} style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11}}>
                                    <i className="bi bi-clock-history"/> 探测历史
                                </button>

                                <button onClick={(e) => {e.stopPropagation(); setSysProbeForm({name: '', probe_type: 'ssh', timeout: 5, host_ids: [], periodic: false, interval_min: '5', selected_preset: null, snmp_version: 'v2c', community: 'public', snmp_user: '', snmp_auth_pwd: '', snmp_enc_pwd: '', mapping_rule_id: ''}); fetchSysProbePresets(); fetchMappingRules(); setShowSysProbeModal(true);}} style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11}}>
                                    <i className="bi bi-plus"/> 新建策略
                                </button>
                            </div>
                        )}
                    </div>
                    {!collapseSysProbe && (
                        <div style={{padding: '12px 16px'}}>
                            {(() => {
                                const q = sysTaskSearch.toLowerCase();
                                const filtered = !q ? sysProbeTasks : sysProbeTasks.filter(t => t.name && t.name.toLowerCase().includes(q));
                                const totalPages = Math.max(1, Math.ceil(filtered.length / sysTaskPageSize));
                                return filtered.length === 0 ? (
                                    <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)'}}>{q ? '未找到匹配的策略' : '暂无探测策略'}</div>
                                ) : (<>
                                    <div style={{display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(200px, 1fr))', gap: 8}}>
                                        {filtered.slice((sysTaskPage - 1) * sysTaskPageSize, sysTaskPage * sysTaskPageSize).map(task => (
                                        <div key={task.id}
                                            onMouseEnter={e => { e.currentTarget.style.borderColor = 'rgb(59 130 246 / .5)'; }}
                                            onMouseLeave={e => { e.currentTarget.style.borderColor = 'var(--border)'; }}
                                            style={{padding: '8px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', transition: 'border-color 0.2s'}}>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                <span title={task.name} style={{fontWeight: 500, fontSize: 12, maxWidth: '8em', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', display: 'inline-block'}}>{task.name}</span>
                                                <button onClick={() => handleEditSysProbe(task)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', padding: 2, marginLeft: 'auto'}}><i className="bi bi-pencil" style={{fontSize: 10}}/></button>
                                                <button onClick={() => handleDeleteSysProbe(task.id)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', padding: 2}}><i className="bi bi-x"/></button>
                                            </div>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 4, marginTop: 4}}>
                                                <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 2, background: task.probe_type === 'ssh_python' ? 'rgba(245, 158, 11, 0.1)' : task.probe_type === 'ssh_shell' ? 'rgba(34, 197, 94, 0.1)' : 'rgba(37, 99, 235, 0.1)', color: task.probe_type === 'ssh_python' ? 'rgb(245, 158, 11)' : task.probe_type === 'ssh_shell' ? 'rgb(34, 197, 94)' : 'rgb(37, 99, 235)'}}>{task.probe_type.toUpperCase()}</span>
                                                <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 2, background: task.os_type === 'windows' ? 'rgba(37, 99, 235, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: task.os_type === 'windows' ? 'rgb(37, 99, 235)' : 'rgb(34, 197, 94)'}}>{task.os_type === 'windows' ? 'Win' : 'Linux'}</span>
                                            </div>
                                            <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 2}}>
                                                模版: {task.template_name} · {task.timeout}s超时
                                                {task.periodic && <span style={{color: '#d97706', marginLeft: 4, fontWeight: 500}}><i className="bi bi-arrow-repeat" style={{fontSize: 9}}/> 每{task.interval_min}分钟</span>}
                                            </div>
                                            <div style={{fontSize: 10, color: 'var(--accent)', marginTop: 2}}>绑定 {(task.host_ids?.length || 0)} 台设备</div>
                                            {task.mapping_rule_id && (
                                                <div style={{fontSize: 10, color: '#6366f1', marginTop: 2}}>
                                                    <i className="bi bi-diagram-3" style={{fontSize: 9, marginRight: 2}}/>
                                                    已关联映射规则
                                                </div>
                                            )}
                                            <button onClick={() => handleSysProbe(task.id)} style={{marginTop: 6, padding: '3px 8px', fontSize: 10, fontWeight: 500, background: 'var(--surface)', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer'}}>
                                                <i className="bi bi-play-circle" style={{fontSize: 9}}/> 立即探测
                                            </button>
                                        </div>
                                        ))}
                                    </div>
                                    {filtered.length > sysTaskPageSize && (
                                        <div style={{marginTop: 10, display: 'flex', alignItems: 'center', justifyContent: 'space-between'}}>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                <span style={{fontSize: 11, color: 'var(--text-3)'}}>每页</span>
                                                <select value={sysTaskPageSize} onChange={(e) => {setSysTaskPageSize(Number(e.target.value)); setSysTaskPage(1);}} style={{padding: '2px 4px', border: '1px solid var(--border)', borderRadius: 3, fontSize: 11, background: 'var(--surface)', color: 'var(--text)'}}>
                                                    <option value={5}>5</option><option value={10}>10</option><option value={20}>20</option><option value={50}>50</option>
                                                </select>
                                                <span style={{fontSize: 11, color: 'var(--text-3)'}}>条</span>
                                            </div>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 4}}>
                                                <span style={{fontSize: 11, color: 'var(--text-3)', marginRight: 6}}>共{filtered.length}条 {sysTaskPage}/{totalPages}页</span>
                                                <PaginationBtn onClick={() => setSysTaskPage(1)} disabled={sysTaskPage === 1}>首页</PaginationBtn>
                                                <PaginationBtn onClick={() => setSysTaskPage(p => Math.max(1, p - 1))} disabled={sysTaskPage === 1}>上一页</PaginationBtn>
                                                <PaginationBtn onClick={() => setSysTaskPage(p => Math.min(totalPages, p + 1))} disabled={sysTaskPage >= totalPages}>下一页</PaginationBtn>
                                                <PaginationBtn onClick={() => setSysTaskPage(totalPages)} disabled={sysTaskPage >= totalPages}>末页</PaginationBtn>
                                            </div>
                                        </div>
                                    )}
                                </>)
                            })()}
                        </div>
                    )}
                </div>
                </div>

                {showHistory && (
                    <div style={{position: 'fixed', top: 0, right: 0, bottom: 0, left: 0, zIndex: 1000, display: 'flex', overflow: 'hidden'}}>
                        <div onClick={() => setShowHistory(false)} style={{flex: 1, background: 'rgba(0,0,0,0.3)'}}/>
                        <div style={{width: 500, background: 'var(--surface)', borderLeft: '1px solid var(--border)', display: 'flex', flexDirection: 'column', boxShadow: '-4px 0 20px rgba(0,0,0,0.15)', overflow: 'hidden'}}>
                            <div style={{padding: '16px 20px', borderBottom: '1px solid var(--border)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexShrink: 0}}>
                                <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}><i className="bi bi-clock-history" style={{marginRight: 8}}/>探测历史</h3>
                                <button onClick={() => setShowHistory(false)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 16}}><i className="bi bi-x-lg"/></button>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', padding: 16, minHeight: 0}}>
                                {probeHistory.length === 0 && !optimisticProbe ? <div style={{color: 'var(--text-3)', fontSize: 13, padding: 40, textAlign: 'center'}}>暂无探测历史</div> : (() => {
                                    // 将乐观记录放在最前面
                                    const displayList = optimisticProbe ? [optimisticProbe, ...probeHistory] : probeHistory;
                                    return displayList.slice((historyPage - 1) * historyPageSize, historyPage * historyPageSize).map(record => {
                                    const isExpanded = expandedHistory[record.id];
                                    let results = [];
                                    try { results = typeof record.results === 'string' ? JSON.parse(record.results) : (record.results || []); } catch(e) {}
                                    return (
                                    <div key={record.id} style={{padding: '14px 16px', marginBottom: 12, background: 'var(--surface-2)', borderRadius: 8, border: '1px solid var(--border)'}}>
                                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                                                <span style={{fontWeight: 600, fontSize: 13}}>{record.template_name}</span>
                                                <span style={{fontSize: 9, padding: '1px 6px', borderRadius: 3, background: record.status === 'running' ? 'rgba(34, 197, 94, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: record.status === 'running' ? 'var(--green)' : '#22c55e'}}>
                                                    {record.status === 'running' ? '运行中' : '完成'}
                                                </span>
                                                <span style={{fontSize: 11, color: 'var(--text-3)'}}>{new Date(record.created_at).toLocaleString('zh-CN')}</span>
                                            </div>
                                        </div>
                                        <div style={{display: 'flex', gap: 20, fontSize: 12, marginBottom: results.length > 0 ? 8 : 0}}>
                                            <span>共 <strong>{record.total_hosts}</strong> 台</span>
                                            <span style={{color: 'var(--green)'}}>在线 <strong>{record.online_count}</strong></span>
                                            <span style={{color: 'var(--red)'}}>离线 <strong>{record.offline_count}</strong></span>
                                        </div>
                                        {results.length > 0 && (
                                            <>
                                                <button onClick={() => setExpandedHistory(prev => ({...prev, [record.id]: !prev[record.id]}))} style={{display: 'flex', alignItems: 'center', gap: 4, padding: '4px 8px', background: 'none', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 10, color: 'var(--text-2)'}}>
                                                    <i className={`bi bi-chevron-${isExpanded ? 'down' : 'right'}`}/> 设备详情 ({results.length})
                                                </button>
                                                {isExpanded && (
                                                    <div style={{marginTop: 8, display: 'flex', flexDirection: 'column', gap: 6}}>
                                                        {results.map((r, idx) => (
                                                            <div key={idx} style={{padding: '8px 10px', background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 11}}>
                                                                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 4}}>
                                                                    <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                                        <span style={{fontWeight: 500}}>{r.host_name || r.ip}</span>
                                                                        <span style={{fontSize: 9, fontFamily: 'monospace', color: 'var(--text-3)'}}>{r.ip}:{r.port}</span>
                                                                    </div>
                                                                    <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                                        <span style={{fontSize: 9, color: 'var(--text-3)'}}>{r.latency}ms</span>
                                                                        <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 2, background: r.status === 'online' ? '#dcfce7' : '#fee2e2', color: r.status === 'online' ? '#16a34a' : '#dc2626'}}>
                                                                            {r.status === 'online' ? '在线' : '离线'}
                                                                        </span>
                                                                    </div>
                                                                </div>
                                                                {r.error && (
                                                                    <div style={{fontSize: 9, color: 'var(--red)', marginTop: 2}}>{r.error}</div>
                                                                )}
                                                            </div>
                                                        ))}
                                                    </div>
                                    )}
                                </>
                            )}
                        </div>
                                    );
                                });
                            })()}
                            </div>
                            <div style={{padding: '10px 16px', borderTop: '1px solid var(--border)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexShrink: 0, background: 'var(--surface-2)'}}>
                                <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                    <span style={{fontSize: 11, color: 'var(--text-3)'}}>每页</span>
                                    <select value={historyPageSize} onChange={(e) => {setHistoryPageSize(Number(e.target.value)); setHistoryPage(1);}} style={{padding: '2px 4px', border: '1px solid var(--border)', borderRadius: 3, fontSize: 11, background: 'var(--surface)', color: 'var(--text)'}}>
                                        <option value={5}>5</option><option value={10}>10</option><option value={20}>20</option><option value={50}>50</option><option value={100}>100</option>
                                    </select>
                                    <span style={{fontSize: 11, color: 'var(--text-3)'}}>条</span>
                                </div>
                                <div style={{display: 'flex', alignItems: 'center', gap: 4}}>
                                    <span style={{fontSize: 11, color: 'var(--text-3)', marginRight: 6}}>共{(optimisticProbe ? probeHistory.length + 1 : probeHistory.length)}条 {historyPage}/{Math.max(1, Math.ceil((optimisticProbe ? probeHistory.length + 1 : probeHistory.length) / historyPageSize))}页</span>
                                    <PaginationBtn onClick={() => setHistoryPage(1)} disabled={historyPage === 1}>首页</PaginationBtn>
                                    <PaginationBtn onClick={() => setHistoryPage(p => Math.max(1, p - 1))} disabled={historyPage === 1}>上一页</PaginationBtn>
                                    <PaginationBtn onClick={() => setHistoryPage(p => Math.min(Math.ceil((optimisticProbe ? probeHistory.length + 1 : probeHistory.length) / historyPageSize), p + 1))} disabled={historyPage >= Math.ceil((optimisticProbe ? probeHistory.length + 1 : probeHistory.length) / historyPageSize)}>下一页</PaginationBtn>
                                    <PaginationBtn onClick={() => setHistoryPage(Math.ceil((optimisticProbe ? probeHistory.length + 1 : probeHistory.length) / historyPageSize))} disabled={historyPage >= Math.ceil((optimisticProbe ? probeHistory.length + 1 : probeHistory.length) / historyPageSize)}>末页</PaginationBtn>
                                </div>
                            </div>
                        </div>
                    </div>
                )}

                {showSysProbeModal && (
                    <div style={{position: 'fixed', top: 0, left: 0, right: 0, bottom: 0, background: 'rgba(0,0,0,0.5)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}}>
                        <div style={{background: 'var(--surface)', borderRadius: 12, padding: 20, width: 720, maxHeight: '85vh', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column'}}>
                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16}}>
                                <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}>{sysProbeForm.editing_id ? '编辑' : '新建'}自定义探测策略</h3>
                                <button onClick={() => setShowSysProbeModal(false)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', padding: 4, fontSize: 16, lineHeight: 1}}><i className="bi bi-x-lg"/></button>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto'}}>
                                <div style={{marginBottom: 14}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>策略名称 *</label>
                                    <input type="text" value={sysProbeForm.name} onChange={e => setSysProbeForm({...sysProbeForm, name: e.target.value})} placeholder="如：Linux系统信息采集" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div style={{marginBottom: 14}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>探测方式</label>
                                    <div style={{display: 'flex', gap: 10}}>
                                        <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: sysProbeForm.probe_type === 'ssh' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: sysProbeForm.probe_type === 'ssh' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: sysProbeForm.probe_type === 'ssh' ? 'rgba(34,197,94,0.1)' : 'var(--surface-2)', fontSize: 12}}>
                                            <input type="radio" name="sys_probe_type" value="ssh" checked={sysProbeForm.probe_type === 'ssh'} onChange={() => setSysProbeForm({...sysProbeForm, probe_type: 'ssh', selected_preset: null})} style={{display: 'none'}}/>
                                            <i className="bi bi-terminal" style={{color: sysProbeForm.probe_type === 'ssh' ? 'var(--green)' : 'var(--text-3)'}}/>
                                            SSH
                                        </label>
                                        <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: sysProbeForm.probe_type === 'snmp' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: sysProbeForm.probe_type === 'snmp' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: sysProbeForm.probe_type === 'snmp' ? 'rgba(37,99,235,0.1)' : 'var(--surface-2)', fontSize: 12}}>
                                            <input type="radio" name="sys_probe_type" value="snmp" checked={sysProbeForm.probe_type === 'snmp'} onChange={() => setSysProbeForm({...sysProbeForm, probe_type: 'snmp', selected_preset: null})} style={{display: 'none'}}/>
                                            <i className="bi bi-hdd-network" style={{color: sysProbeForm.probe_type === 'snmp' ? '#2563eb' : 'var(--text-3)'}}/>
                                            SNMP
                                        </label>
                                    </div>
                                </div>
                                {sysProbeForm.probe_type === 'snmp' && (
                                    <div style={{marginBottom: 14}}>
                                        <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>SNMP 版本</label>
                                        <div style={{display: 'flex', gap: 10, marginBottom: 10}}>
                                            <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: sysProbeForm.snmp_version === 'v2c' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: sysProbeForm.snmp_version === 'v2c' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: 'var(--surface-2)', fontSize: 12}}>
                                                <input type="radio" name="snmp_version" value="v2c" checked={sysProbeForm.snmp_version === 'v2c'} onChange={() => setSysProbeForm({...sysProbeForm, snmp_version: 'v2c'})} style={{display: 'none'}}/>
                                                SNMPv2c
                                            </label>
                                            <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: sysProbeForm.snmp_version === 'v3' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: sysProbeForm.snmp_version === 'v3' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: 'var(--surface-2)', fontSize: 12}}>
                                                <input type="radio" name="snmp_version" value="v3" checked={sysProbeForm.snmp_version === 'v3'} onChange={() => setSysProbeForm({...sysProbeForm, snmp_version: 'v3'})} style={{display: 'none'}}/>
                                                SNMPv3
                                            </label>
                                        </div>
                                        {sysProbeForm.snmp_version === 'v2c' ? (
                                            <div>
                                                <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>团体字 (Community)</label>
                                                <input type="text" value={sysProbeForm.community} onChange={e => setSysProbeForm({...sysProbeForm, community: e.target.value})} placeholder="public" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                            </div>
                                        ) : (
                                            <div style={{display: 'flex', flexDirection: 'column', gap: 10}}>
                                                <div>
                                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>用户名</label>
                                                    <input type="text" value={sysProbeForm.snmp_user} onChange={e => setSysProbeForm({...sysProbeForm, snmp_user: e.target.value})} placeholder="SNMPv3用户名" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                                </div>
                                                <div>
                                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>认证密码</label>
                                                    <input type="password" value={sysProbeForm.snmp_auth_pwd} onChange={e => setSysProbeForm({...sysProbeForm, snmp_auth_pwd: e.target.value})} placeholder="认证密码" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                                </div>
                                                <div>
                                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>加密密码</label>
                                                    <input type="password" value={sysProbeForm.snmp_enc_pwd} onChange={e => setSysProbeForm({...sysProbeForm, snmp_enc_pwd: e.target.value})} placeholder="加密密码" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                )}
                                <div style={{marginBottom: 14}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>选择模版</label>
                                    <div style={{maxHeight: 180, overflowY: 'auto', border: '1px solid var(--border)', borderRadius: 6, background: 'var(--surface-2)'}}>
                                        {sysProbePresets.filter(p => p.probe_type === sysProbeForm.probe_type || (sysProbeForm.probe_type === 'ssh' && (p.probe_type === 'ssh' || p.probe_type === 'ssh_shell' || p.probe_type === 'ssh_python'))).length === 0 ? (
                                            <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)', fontSize: 11}}>暂无{sysProbeForm.probe_type === 'ssh' ? 'SSH' : 'SNMP'}模版</div>
                                        ) : (
                                            sysProbePresets.filter(p => p.probe_type === sysProbeForm.probe_type || (sysProbeForm.probe_type === 'ssh' && (p.probe_type === 'ssh' || p.probe_type === 'ssh_shell' || p.probe_type === 'ssh_python'))).map(p => (
                                                <label key={p.id} style={{display: 'flex', alignItems: 'flex-start', gap: 8, padding: '8px 12px', borderBottom: '1px solid var(--border)', cursor: 'pointer', background: String(sysProbeForm.selected_preset?.id) === String(p.id) ? 'rgba(var(--accent-rgb,99,102,241),0.08)' : 'transparent', transition: 'background 0.15s'}}
                                                    onMouseEnter={e => {if(String(sysProbeForm.selected_preset?.id) !== String(p.id)) e.currentTarget.style.background = 'var(--surface)';}}
                                                    onMouseLeave={e => {if(String(sysProbeForm.selected_preset?.id) !== String(p.id)) e.currentTarget.style.background = String(sysProbeForm.selected_preset?.id) === String(p.id) ? 'rgba(var(--accent-rgb,99,102,241),0.08)' : 'transparent';}}>
                                                    <input type="radio" name="sys_probe_preset" checked={String(sysProbeForm.selected_preset?.id) === String(p.id)} onChange={() => setSysProbeForm({...sysProbeForm, selected_preset: p})} style={{marginTop: 2, accentColor: 'var(--accent)'}}/>
                                                    <div style={{flex: 1, minWidth: 0}}>
                                                        <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                            <span style={{fontSize: 11, fontWeight: 500}}>{p.name}</span>
                                                            <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 2, background: p.os_type === 'windows' ? 'rgba(59, 130, 246, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: p.os_type === 'windows' ? '#3b82f6' : '#22c55e'}}>{p.os_type === 'windows' ? 'Windows' : 'Linux'}</span>
                                                            <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 2, background: p.probe_type === 'snmp' ? 'rgba(34, 197, 94, 0.1)' : p.probe_type === 'ssh_python' ? 'rgba(245, 158, 11, 0.1)' : 'rgba(239, 68, 68, 0.1)', color: p.probe_type === 'snmp' ? '#22c55e' : p.probe_type === 'ssh_python' ? '#f59e0b' : '#ef4444'}}>{p.probe_type === 'snmp' ? 'SNMP' : p.probe_type === 'ssh_python' ? 'Python' : 'Shell'}</span>
                                                        </div>
                                                        <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 2}}>{p.description || ((p.oids || []).length + ' 个OID')}</div>
                                                    </div>
                                                </label>
                                            ))
                                        )}
                                    </div>
                                </div>
                                <div style={{marginBottom: 14}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>超时(秒)</label>
                                    <input type="number" min="1" value={sysProbeForm.timeout} onChange={e => setSysProbeForm({...sysProbeForm, timeout: parseInt(e.target.value) || 5})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div style={{marginBottom: 14}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>绑定设备 (不选则探测全部)</label>
                                    <div style={{maxHeight: 120, overflow: 'auto', border: '1px solid var(--border)', borderRadius: 6, background: 'var(--surface-2)'}}>
                                        <label style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border)', cursor: 'pointer', fontSize: 11}}>
                                            <input type="checkbox" checked={sysProbeForm.host_ids.length === allHosts.length && allHosts.length > 0} onChange={() => setSysProbeForm({...sysProbeForm, host_ids: sysProbeForm.host_ids.length === allHosts.length ? [] : allHosts.map(h => h.id)})}/>
                                            <span>全选</span>
                                        </label>
                                        {allHosts.map(h => (
                                            <label key={h.id} style={{display: 'flex', alignItems: 'center', gap: 8, padding: '5px 10px', borderBottom: '1px solid var(--border)', cursor: 'pointer', fontSize: 11}}>
                                                <input type="checkbox" checked={sysProbeForm.host_ids.includes(h.id)} onChange={() => setSysProbeForm({...sysProbeForm, host_ids: sysProbeForm.host_ids.includes(h.id) ? sysProbeForm.host_ids.filter(x => x !== h.id) : [...sysProbeForm.host_ids, h.id]})}/>
                                                <span style={{flex: 1}}>{h.name}</span>
                                                <span style={{color: 'var(--text-3)', fontFamily: 'monospace', fontSize: 10}}>{h.ip_address}</span>
                                            </label>
                                        ))}
                                    </div>
                                    <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 4}}>已选择 {sysProbeForm.host_ids.length} / {allHosts.length} 台</div>
                                </div>
                                <div style={{marginBottom: 14}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>映射规则(不选择映射规则，数据不会入库，设备监控则看不到对应探测字段)</label>
                                    <div style={{maxHeight: 120, overflow: 'auto', border: '1px solid var(--border)', borderRadius: 6, background: 'var(--surface-2)'}}>
                                        <label style={{display: 'flex', alignItems: 'center', gap: 8, padding: '5px 10px', borderBottom: '1px solid var(--border)', cursor: 'pointer', fontSize: 11}}>
                                            <input type="radio" name="mapping_rule" checked={!sysProbeForm.mapping_rule_id} onChange={() => setSysProbeForm({...sysProbeForm, mapping_rule_id: ''})}/>
                                            <span>不使用映射规则</span>
                                        </label>
                                        {mappingRules.map(rule => (
                                            <label key={rule.id} style={{display: 'flex', alignItems: 'center', gap: 8, padding: '5px 10px', borderBottom: '1px solid var(--border)', cursor: 'pointer', fontSize: 11}}>
                                                <input type="radio" name="mapping_rule" checked={sysProbeForm.mapping_rule_id === rule.id} onChange={() => setSysProbeForm({...sysProbeForm, mapping_rule_id: rule.id})}/>
                                                <span style={{flex: 1}}>{rule.name}</span>
                                                <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 2, background: 'rgba(59, 130, 246, 0.1)', color: '#3b82f6'}}>{rule.field}</span>
                                            </label>
                                        ))}
                                        {mappingRules.length === 0 && (
                                            <div style={{textAlign: 'center', padding: 12, color: 'var(--text-3)', fontSize: 11}}>暂无映射规则</div>
                                        )}
                                    </div>
                                    <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 4}}>选择映射规则后探测结果将按字段自动映射</div>
                                </div>
                                <div style={{marginBottom: 14}}>
                                    <label style={{display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer', fontSize: 12}}>
                                        <div onClick={() => setSysProbeForm({...sysProbeForm, periodic: !sysProbeForm.periodic})} style={{width: 36, height: 20, borderRadius: 10, background: sysProbeForm.periodic ? 'var(--accent)' : 'var(--text-3)', position: 'relative', cursor: 'pointer', transition: 'background 0.2s', flexShrink: 0}}>
                                            <div style={{width: 16, height: 16, borderRadius: '50%', background: '#fff', position: 'absolute', top: 2, left: sysProbeForm.periodic ? 18 : 2, transition: 'left 0.2s'}}/>
                                        </div>
                                        周期执行
                                    </label>
                                    {sysProbeForm.periodic && (
                                        <div style={{marginTop: 8, display: 'flex', alignItems: 'center', gap: 8}}>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>每隔</span>
                                            <input type="number" min="1" value={sysProbeForm.interval_min} onChange={e => setSysProbeForm({...sysProbeForm, interval_min: e.target.value})} style={{width: 60, padding: '4px 8px', border: '1px solid var(--border)', borderRadius: 4, fontSize: 11, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>分钟执行一次</span>
                                        </div>
                                    )}
                                </div>
                            </div>
                            <div style={{display: 'flex', justifyContent: 'flex-end', gap: 10, marginTop: 12, paddingTop: 12, borderTop: '1px solid var(--border)'}}>
                                <button onClick={() => setShowSysProbeModal(false)} style={{padding: '8px 16px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, color: 'var(--text)'}}>取消</button>
                                <button onClick={handleCreateSysProbe} disabled={!sysProbeForm.name || !sysProbeForm.selected_preset} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: sysProbeForm.name && sysProbeForm.selected_preset ? 'pointer' : 'not-allowed', fontSize: 13}}>
                                    <i className="bi bi-check-lg"/> {sysProbeForm.editing_id ? '保存' : '创建'}
                                </button>
                            </div>
                        </div>
                    </div>
                )}

                {showSysProbeHistory && (
                    <div style={{position: 'fixed', top: 0, right: 0, bottom: 0, left: 0, zIndex: 1000, display: 'flex', overflow: 'hidden'}}>
                        <div onClick={() => setShowSysProbeHistory(false)} style={{flex: 1, background: 'rgba(0,0,0,0.3)'}}/>
                        <div style={{width: 560, background: 'var(--surface)', borderLeft: '1px solid var(--border)', display: 'flex', flexDirection: 'column', boxShadow: '-4px 0 20px rgba(0,0,0,0.15)', overflow: 'hidden'}}>
                            <div style={{padding: '16px 20px', borderBottom: '1px solid var(--border)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexShrink: 0}}>
                                <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}><i className="bi bi-clock-history" style={{marginRight: 8}}/>探测历史</h3>
                                <button onClick={() => setShowSysProbeHistory(false)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 16}}><i className="bi bi-x-lg"/></button>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', padding: 16, minHeight: 0}}>
                                {sysProbeHistory.length === 0 ? (
                                    <div style={{color: 'var(--text-3)', fontSize: 13, padding: 40, textAlign: 'center'}}>暂无探测历史</div>
                                ) : (
                                    sysProbeHistory.slice((sysHistoryPage - 1) * sysHistoryPageSize, sysHistoryPage * sysHistoryPageSize).map(record => {
                                        const isExpanded = expandedHistory[record.id];
                                        let results = {};
                                        try { results = typeof record.results === 'string' ? JSON.parse(record.results) : (record.results || {}); } catch(e) {}
                                        const resultKeys = Object.keys(results);
                                        return (
                                        <div key={record.id} style={{padding: '14px 16px', marginBottom: 12, background: 'var(--surface-2)', borderRadius: 8, border: '1px solid var(--border)'}}>
                                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <span style={{fontWeight: 600, fontSize: 13}}>{record.policy_name}</span>
                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 3, background: record.status === 'success' ? 'rgba(34, 197, 94, 0.1)' : record.status === 'failed' ? 'rgba(239, 68, 68, 0.1)' : record.status === 'partial' ? 'rgba(245, 158, 11, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: record.status === 'success' ? '#22c55e' : record.status === 'failed' ? '#ef4444' : record.status === 'partial' ? '#f59e0b' : 'var(--green)'}}>
                                                        {record.status === 'success' ? '成功' : record.status === 'failed' ? '失败' : record.status === 'partial' ? '部分成功' : '运行中'}
                                                    </span>
                                                </div>
                                                <span style={{fontSize: 10, color: 'var(--text-3)'}}>{new Date(record.created_at).toLocaleString('zh-CN')}</span>
                                            </div>
                                            <div style={{display: 'flex', gap: 16, fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>
                                                <span>探测方式: {record.probe_type?.toUpperCase()}</span>
                                                <span>OS: {record.os_type === 'windows' ? 'Windows' : 'Linux'}</span>
                                            </div>
                                            <div style={{display: 'flex', gap: 16, fontSize: 11, marginBottom: resultKeys.length > 0 ? 8 : 0}}>
                                                <span>共 <strong>{record.total_hosts}</strong> 台</span>
                                                <span style={{color: 'var(--green)'}}>成功 {record.success_count}</span>
                                                <span style={{color: 'var(--red)'}}>失败 {record.failed_count}</span>
                                            </div>
                                            {record.error && (
                                                <div style={{marginBottom: 8, fontSize: 10, color: 'var(--red)', padding: '6px 8px', background: 'rgba(239,68,68,0.1)', borderRadius: 4}}>
                                                    {record.error}
                                                </div>
                                            )}
                                            {resultKeys.length > 0 && (
                                                <>
                                                    <button onClick={() => setExpandedHistory(prev => ({...prev, [record.id]: !prev[record.id]}))} style={{display: 'flex', alignItems: 'center', gap: 4, padding: '4px 8px', background: 'none', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 10, color: 'var(--text-2)'}}>
                                                        <i className={`bi bi-chevron-${isExpanded ? 'down' : 'right'}`}/> 执行记录 ({resultKeys.length})
                                                    </button>
                                                    {isExpanded && (
                                                        <div style={{marginTop: 8, display: 'flex', flexDirection: 'column', gap: 6}}>
                                                            {resultKeys.map(key => {
                                                                const r = results[key];
                                                                return (
                                                                    <div key={key} style={{padding: '8px 10px', background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 11}}>
                                                                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 4}}>
                                                                            <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                                                <span style={{fontWeight: 500}}>{r.host_name || r.ip}</span>
                                                                                <span style={{fontSize: 9, fontFamily: 'monospace', color: 'var(--text-3)'}}>{r.ip}</span>
                                                                            </div>
                                                                            <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                                                                <span style={{fontSize: 9, color: 'var(--text-3)'}}>{r.latency}ms</span>
                                                                                <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 2, background: r.status === 'success' ? '#dcfce7' : '#fee2e2', color: r.status === 'success' ? '#16a34a' : '#dc2626'}}>
                                                                                    {r.status === 'success' ? '成功' : '失败'}
                                                                                </span>
                                                                            </div>
                                                                        </div>
                                                                        {r.result && (
                                                                            <pre style={{margin: 0, padding: '6px 8px', background: '#1e1e1e', color: '#d4d4d4', borderRadius: 4, fontSize: 10, fontFamily: 'monospace', lineHeight: 1.4, maxHeight: 120, overflow: 'auto', whiteSpace: 'pre-wrap'}}>{r.result}</pre>
                                                                        )}
                                                                        {r.error && (
                                                                            <div style={{marginTop: 4, fontSize: 10, color: 'var(--red)'}}>{r.error}</div>
                                                                        )}
                                                                    </div>
                                                                );
                                                            })}
                                                        </div>
                                    )}
                                </>
                            )}
                        </div>
                                        );
                                    })
                                )}
                            </div>
                            {sysProbeHistory.length > 0 && (
                                <div style={{padding: '10px 16px', borderTop: '1px solid var(--border)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexShrink: 0, background: 'var(--surface-2)'}}>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>每页</span>
                                        <select value={sysHistoryPageSize} onChange={(e) => {setSysHistoryPageSize(Number(e.target.value)); setSysHistoryPage(1);}} style={{padding: '2px 4px', border: '1px solid var(--border)', borderRadius: 3, fontSize: 11, background: 'var(--surface)', color: 'var(--text)'}}>
                                            <option value={5}>5</option><option value={10}>10</option><option value={20}>20</option><option value={50}>50</option><option value={100}>100</option>
                                        </select>
                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>条</span>
                                    </div>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 4}}>
                                        <span style={{fontSize: 11, color: 'var(--text-3)', marginRight: 6}}>共{sysProbeHistory.length}条 {sysHistoryPage}/{Math.max(1, Math.ceil(sysProbeHistory.length / sysHistoryPageSize))}页</span>
                                        <PaginationBtn onClick={() => setSysHistoryPage(1)} disabled={sysHistoryPage === 1}>首页</PaginationBtn>
                                        <PaginationBtn onClick={() => setSysHistoryPage(p => Math.max(1, p - 1))} disabled={sysHistoryPage === 1}>上一页</PaginationBtn>
                                        <PaginationBtn onClick={() => setSysHistoryPage(p => Math.min(Math.ceil(sysProbeHistory.length / sysHistoryPageSize), p + 1))} disabled={sysHistoryPage >= Math.ceil(sysProbeHistory.length / sysHistoryPageSize)}>下一页</PaginationBtn>
                                        <PaginationBtn onClick={() => setSysHistoryPage(Math.ceil(sysProbeHistory.length / sysHistoryPageSize))} disabled={sysHistoryPage >= Math.ceil(sysProbeHistory.length / sysHistoryPageSize)}>末页</PaginationBtn>
                                    </div>
                                </div>
                            )}
                        </div>
                    </div>
                )}

                {showMappingRules && (
                    <div style={{position: 'fixed', top: 0, right: 0, bottom: 0, left: 0, zIndex: 1000, display: 'flex', overflow: 'hidden'}}>
                        <div onClick={() => setShowMappingRules(false)} style={{flex: 1, background: 'rgba(0,0,0,0.3)'}}/>
                        <div style={{width: 650, background: 'var(--surface)', borderLeft: '1px solid var(--border)', display: 'flex', flexDirection: 'column', boxShadow: '-4px 0 20px rgba(0,0,0,0.15)', overflow: 'hidden'}}>
                            <div style={{padding: '16px 20px', borderBottom: '1px solid var(--border)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexShrink: 0}}>
                                <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}><i className="bi bi-diagram-3" style={{marginRight: 8}}/>探测映射规则</h3>
                                <button onClick={() => setShowMappingRules(false)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 16}}><i className="bi bi-x-lg"/></button>
                            </div>
                            <div style={{display: 'flex', borderBottom: '1px solid var(--border)', flexShrink: 0}}>
                                <button onClick={() => {setMappingTab('rules'); fetchMappingRules();}} style={{flex: 1, padding: '10px 16px', background: 'transparent', border: 'none', borderBottom: mappingTab === 'rules' ? '2px solid #1d4ed8' : '2px solid transparent', cursor: 'pointer', fontSize: 12, fontWeight: mappingTab === 'rules' ? 600 : 400, color: mappingTab === 'rules' ? 'var(--text)' : 'var(--text-3)'}}>
                                    <i className="bi bi-list-ul" style={{marginRight: 6}}/>映射规则
                                </button>
                                <button onClick={() => {setMappingTab('fields'); fetchHostsMonitorFields();}} style={{flex: 1, padding: '10px 16px', background: 'transparent', border: 'none', borderBottom: mappingTab === 'fields' ? '2px solid #1d4ed8' : '2px solid transparent', cursor: 'pointer', fontSize: 12, fontWeight: mappingTab === 'fields' ? 600 : 400, color: mappingTab === 'fields' ? 'var(--text)' : 'var(--text-3)'}}>
                                    <i className="bi bi-table" style={{marginRight: 6}}/>设备监控字段
                                </button>
                            </div>
                            <div style={{flex: 1, overflow: 'hidden', display: 'flex', flexDirection: 'column'}}>
                                {mappingTab === 'rules' ? (
                                    <>
                                        <div style={{padding: 16, paddingBottom: 8}}>
                                            <div style={{display: 'flex', justifyContent: 'flex-end', marginBottom: 12}}>
                                                <button onClick={() => {setEditMappingRule(null); setMappingRuleForm({name: '', field: '', field_label: '', pattern: '', script: `# 示例：SNMP获取CPU核心数\n# 环境变量 RAW_RESULT 是JSON数组: [{"oid":"xxx","value":"yyy"}, ...]\n# 输出格式：field = value（每行一个）\n\nimport os\nimport json\n\nraw_result = os.environ.get('RAW_RESULT', '[]')\nresults = json.loads(raw_result)\n\n# 返回值数量 = CPU核心数\ncpu_core = len(results)\nprint(f"cpu_core = {cpu_core}")`, description: '', probe_type: 'snmp', enabled: true}); setShowMappingRuleForm(true);}} style={{padding: '6px 12px', background: 'transparent', color: 'inherit', border: '1px solid #ccc', borderRadius: 4, cursor: 'pointer', fontSize: 11}}>
                                                    <i className="bi bi-plus" style={{marginRight: 4}}/>新建映射规则
                                                </button>
                                            </div>
                                            <div style={{fontSize: 12, fontWeight: 600, position: 'sticky', top: 0, background: 'var(--surface)', padding: '4px 0', zIndex: 1}}>已配置规则 ({mappingRules.length})</div>
                                        </div>
                                        <div style={{flex: 1, overflowY: 'auto', padding: '0 16px 16px'}}>
                                            {mappingRules.length === 0 ? (
                                                <div style={{textAlign: 'center', padding: 30, color: 'var(--text-3)', fontSize: 11}}>暂无映射规则</div>
                                            ) : (
                                                <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                                                    {mappingRules.map(rule => (
                                                        <div key={rule.id} style={{padding: '10px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, opacity: rule.enabled === false ? 0.5 : 1}}>
                                                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 4}}>
                                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                                    <span style={{fontWeight: 500, fontSize: 12}}>{rule.name}</span>
                                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 3, background: 'rgba(59, 130, 246, 0.1)', color: '#3b82f6'}}>{rule.field}</span>
                                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 3, background: rule.enabled === false ? 'rgba(239, 68, 68, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: rule.enabled === false ? '#ef4444' : '#22c55e'}}>{rule.enabled === false ? '已禁用' : '已启用'}</span>
                                                                </div>
                                                                <div style={{display: 'flex', gap: 6}}>
                                                                    <button onClick={async () => {await fetch(`/api/surveillance/sys-probe-mapping-rules/${rule.id}`, {method: 'PUT', headers: {...authHeaders(), 'Content-Type': 'application/json'}, body: JSON.stringify({...rule, field_label: rule.field_label || '', enabled: rule.enabled === false})}); fetchMappingRules();}} title={rule.enabled === false ? '启用' : '禁用'} style={{background: 'none', border: 'none', color: rule.enabled === false ? 'var(--green)' : 'var(--text-3)', cursor: 'pointer', fontSize: 10}}><i className={`bi bi-${rule.enabled === false ? 'play-circle' : 'pause-circle'}`}/></button>
                                                                    <button onClick={() => {setEditMappingRule(rule); setMappingRuleForm({name: rule.name, field: rule.field, field_label: rule.field_label || '', pattern: rule.pattern, script: rule.script || '', description: rule.description, probe_type: rule.probe_type || 'snmp', enabled: rule.enabled !== false}); setShowMappingRuleForm(true);}} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 10}}><i className="bi bi-pencil"/></button>
                                                                    <button onClick={() => handleDeleteMappingRule(rule.id)} style={{background: 'none', border: 'none', color: 'var(--red)', cursor: 'pointer', fontSize: 10}}><i className="bi bi-trash"/></button>
                                                                </div>
                                                            </div>
                                                            <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 2}}>{rule.description || '无描述'}</div>
                                                            <div style={{fontSize: 10, fontFamily: 'monospace', color: 'var(--accent)', background: 'rgba(var(--accent-rgb,99,102,241),0.1)', padding: '2px 6px', borderRadius: 3, display: 'inline-block'}}>{rule.pattern || '无模式'}</div>
                                                        </div>
                                                    ))}
                                                </div>
                                            )}
                                        </div>
                                    </>
                                ) : (
                                    <>
                                        <div style={{padding: 16, paddingBottom: 8}}>
                                            <div style={{marginBottom: 12, padding: 12, background: 'var(--surface-2)', borderRadius: 8, border: '1px solid var(--border)'}}>
                                                <div style={{fontSize: 12, fontWeight: 600, marginBottom: 8}}>{editField ? '编辑字段' : '新建字段'}</div>
                                                <div style={{marginBottom: 10}}>
                                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>字段ID *</label>
                                                    <input type="text" value={fieldForm.field_name} onChange={e => setFieldForm({...fieldForm, field_name: e.target.value})} placeholder="如：os_version" style={{width: '100%', padding: '6px 10px', border: '1px solid var(--border)', borderRadius: 4, fontSize: 12, fontFamily: 'monospace', background: 'var(--surface)', color: 'var(--text)', outline: 'none'}}/>
                                                </div>
                                                <div style={{marginBottom: 10}}>
                                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>字段名称</label>
                                                    <input type="text" value={fieldForm.field_label} onChange={e => setFieldForm({...fieldForm, field_label: e.target.value})} placeholder="如：操作系统版本" style={{width: '100%', padding: '6px 10px', border: '1px solid var(--border)', borderRadius: 4, fontSize: 12, background: 'var(--surface)', color: 'var(--text)', outline: 'none'}}/>
                                                </div>
                                                <div style={{marginBottom: 10}}>
                                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>字段类型</label>
                                                    <select value={fieldForm.field_type} onChange={e => setFieldForm({...fieldForm, field_type: e.target.value})} style={{width: '100%', padding: '6px 10px', border: '1px solid var(--border)', borderRadius: 4, fontSize: 12, background: 'var(--surface)', color: 'var(--text)'}}>
                                                        <option value="text">文本 (text)</option>
                                                        <option value="number">数字 (number)</option>
                                                        <option value="date">日期 (date)</option>
                                                        <option value="json">JSON</option>
                                                    </select>
                                                </div>
                                                <div style={{marginBottom: 10}}>
                                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>描述</label>
                                                    <input type="text" value={fieldForm.description} onChange={e => setFieldForm({...fieldForm, description: e.target.value})} placeholder="字段用途描述" style={{width: '100%', padding: '6px 10px', border: '1px solid var(--border)', borderRadius: 4, fontSize: 12, background: 'var(--surface)', color: 'var(--text)', outline: 'none'}}/>
                                                </div>
                                                <div style={{marginBottom: 10, display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <input type="checkbox" checked={fieldForm.is_required} onChange={e => setFieldForm({...fieldForm, is_required: e.target.checked})} style={{accentColor: 'var(--accent)'}}/>
                                                    <label style={{fontSize: 11, color: 'var(--text-3)'}}>必填字段</label>
                                                </div>
                                                <div style={{display: 'flex', gap: 8, justifyContent: 'flex-end'}}>
                                                    {editField && <button onClick={() => {setEditField(null); setFieldForm({field_name: '', field_label: '', field_type: 'text', description: '', is_required: false});}} style={{padding: '6px 12px', background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11, color: 'var(--text)'}}>取消</button>}
                                                    <button onClick={handleSaveField} style={{padding: '6px 12px', background: 'transparent', color: 'inherit', border: '1px solid #ccc', borderRadius: 4, cursor: 'pointer', fontSize: 11}}><i className="bi bi-check-lg" style={{marginRight: 4}}/>{editField ? '保存' : '添加'}</button>
                                                </div>
                                            </div>
                                            <div style={{fontSize: 12, fontWeight: 600, position: 'sticky', top: 0, background: 'var(--surface)', padding: '4px 0', zIndex: 1}}>已配置字段 ({hostsMonitorFields.length})</div>
                                        </div>
                                        <div style={{flex: 1, overflowY: 'auto', padding: '0 16px 16px'}}>
                                            {hostsMonitorFields.length === 0 ? (
                                                <div style={{textAlign: 'center', padding: 30, color: 'var(--text-3)', fontSize: 11}}>暂无自定义字段</div>
                                            ) : (
                                                <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                                                    {hostsMonitorFields.map(field => (
                                                        <div key={field.id} style={{padding: '10px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6}}>
                                                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between'}}>
                                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                                    <code style={{fontSize: 11, fontFamily: 'monospace', color: 'rgb(59, 130, 246)', background: 'rgba(59, 130, 246, 0.1)', padding: '2px 6px', borderRadius: 3}}>{field.field_name}</code>
                                                                    {field.field_label && <span style={{fontSize: 11, color: 'var(--text)'}}>{field.field_label}</span>}
                                                                    <span style={{fontSize: 10, padding: '1px 4px', borderRadius: 2, background: 'var(--surface)', color: 'var(--text-3)'}}>{field.field_type}</span>
                                                                    {field.is_required && <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 2, background: '#fee2e2', color: '#dc2626'}}>必填</span>}
                                                                </div>
                                                                <div style={{display: 'flex', gap: 6}}>
                                                                    <button onClick={() => {setEditField(field); setFieldForm({field_name: field.field_name, field_label: field.field_label || '', field_type: field.field_type, description: field.description, is_required: field.is_required});}} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 10}}><i className="bi bi-pencil"/></button>
                                                                    <button onClick={() => handleDeleteField(field.id)} style={{background: 'none', border: 'none', color: 'var(--red)', cursor: 'pointer', fontSize: 10}}><i className="bi bi-trash"/></button>
                                                                </div>
                                                            </div>
                                                            {field.description && <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 4}}>{field.description}</div>}
                                                        </div>
                                                    ))}
                                                </div>
                                            )}
                                        </div>
                                </>)}
                            </div>
                        </div>
                    </div>
                )}

                {showMappingRuleForm && (
                    <div style={{position: 'fixed', top: 0, left: 0, right: 0, bottom: 0, background: 'rgba(0,0,0,0.5)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1001}}>
                        <div style={{background: 'var(--surface)', borderRadius: 12, padding: 20, width: 650, maxHeight: '85vh', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column'}}>
                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16}}>
                                <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}>{editMappingRule ? '编辑映射规则' : '新建映射规则'}</h3>
                                <button onClick={() => {setShowMappingRuleForm(false); setEditMappingRule(null);}} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', padding: 4, fontSize: 16, lineHeight: 1}}><i className="bi bi-x-lg"/></button>
                            </div>
                            <div style={{flex: 1, overflow: 'auto'}}>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-2)', marginBottom: 4}}>规则名称 *</label>
                                    <input type="text" value={mappingRuleForm.name} onChange={e => setMappingRuleForm({...mappingRuleForm, name: e.target.value})} placeholder="如：系统描述映射" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-2)', marginBottom: 4}}>匹配字段 *</label>
                                    <select value={mappingRuleForm.field} onChange={e => {const fieldName = e.target.value; const selectedField = hostsMonitorFields.find(f => f.field_name === fieldName); setMappingRuleForm({...mappingRuleForm, field: fieldName, field_label: selectedField?.field_label || fieldName, pattern: mappingRuleForm.probe_type !== 'snmp' ? fieldName : mappingRuleForm.pattern});}} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', cursor: 'pointer', appearance: 'none', backgroundImage: `url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' fill='%23666' viewBox='0 0 16 16'%3E%3Cpath d='M1.646 4.646a.5.5 0 0 1 .708 0L8 10.293l5.646-5.647a.5.5 0 0 1 .708.708l-6 6a.5.5 0 0 1-.708 0l-6-6a.5.5 0 0 1 0-.708z'/%3E%3C/svg%3E")`, backgroundRepeat: 'no-repeat', backgroundPosition: 'right 10px center'}}>
                                        <option value="">选择字段</option>
                                        {hostsMonitorFields.map(f => (
                                            <option key={f.id} value={f.field_name}>{f.field_label || f.field_name} ({f.field_name})</option>
                                        ))}
                                        {hostsMonitorFields.length === 0 && <option value="" disabled>请先在"设备监控字段"中添加字段</option>}
                                    </select>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-2)', marginBottom: 4}}>字段显示名称</label>
                                    <input type="text" value={mappingRuleForm.field_label} onChange={e => setMappingRuleForm({...mappingRuleForm, field_label: e.target.value})} placeholder="如：操作系统版本" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                    <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 4}}>选中字段后自动填充，可手动修改</div>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-2)', marginBottom: 4}}>描述</label>
                                    <input type="text" value={mappingRuleForm.description} onChange={e => setMappingRuleForm({...mappingRuleForm, description: e.target.value})} placeholder="规则用途描述" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div style={{marginBottom: 12, display: 'flex', alignItems: 'center', gap: 8}}>
                                    <label style={{fontSize: 11, color: 'var(--text-2)'}}>启用状态</label>
                                    <button type="button" onClick={() => setMappingRuleForm({...mappingRuleForm, enabled: !mappingRuleForm.enabled})} style={{padding: '4px 12px', borderRadius: 4, border: '1px solid var(--border)', background: mappingRuleForm.enabled ? 'rgba(34, 197, 94, 0.1)' : 'rgba(239, 68, 68, 0.1)', color: mappingRuleForm.enabled ? '#22c55e' : '#ef4444', cursor: 'pointer', fontSize: 11}}>
                                        {mappingRuleForm.enabled ? '已启用' : '已禁用'}
                                    </button>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-2)', marginBottom: 4}}>处理脚本 (Python3)</label>
                                    <textarea
                                        value={mappingRuleForm.script}
                                        onChange={e => setMappingRuleForm({...mappingRuleForm, script: e.target.value})}
                                        rows={14}
                                        style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, background: 'rgb(30, 30, 30)', color: '#e0e0e0', outline: 'none', fontFamily: "'Monaco', 'Menlo', 'Ubuntu Mono', monospace", resize: 'vertical', lineHeight: 1.5, tabSize: 4}}
                                    />
                                    <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 4}}>
                                        环境变量 RAW_RESULT 包含原始探测结果（JSON数组格式），脚本输出格式：field = value（每行一个）
                                    </div>
                                </div>
                            </div>
                            <div style={{display: 'flex', gap: 8, justifyContent: 'flex-end', marginTop: 16, paddingTop: 12, borderTop: '1px solid var(--border)'}}>
                                <button onClick={() => {setShowMappingRuleForm(false); setEditMappingRule(null);}} style={{padding: '6px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11, color: 'var(--text)'}}>取消</button>
                                <button onClick={() => {handleSaveMappingRule(); setShowMappingRuleForm(false);}} style={{padding: '6px 12px', background: 'transparent', color: 'inherit', border: '1px solid #ccc', borderRadius: 4, cursor: 'pointer', fontSize: 11}}><i className="bi bi-check-lg" style={{marginRight: 4}}/>{editMappingRule ? '保存' : '添加'}</button>
                            </div>
                        </div>
                    </div>
                )}

                {showTemplateForm && (
                    <div style={{position: 'fixed', top: 0, left: 0, right: 0, bottom: 0, background: 'rgba(0,0,0,0.5)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}}>
                        <div style={{background: 'var(--surface)', borderRadius: 12, padding: 20, width: 700, maxHeight: '80vh', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column'}}>
                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16}}>
                                <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}>{editingTemplate ? '编辑探测策略' : '新建探测策略'}</h3>
                                <button onClick={() => {setShowTemplateForm(false); setEditingTemplate(null);}} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', padding: 4, fontSize: 16, lineHeight: 1}}><i className="bi bi-x-lg"/></button>
                            </div>
                            <div style={{flex: 1, overflow: 'auto'}}>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>策略名称</label>
                                    <input type="text" value={templateForm.name} onChange={(e) => setTemplateForm({...templateForm, name: e.target.value})} placeholder="如：SSH探测策略" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>探测方式</label>
                                    <select value={templateForm.probe_type} onChange={(e) => setTemplateForm({...templateForm, probe_type: e.target.value, port: e.target.value === 'ssh' ? 22 : 161})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', cursor: 'pointer', appearance: 'none'}}>
                                        <option value="ssh">SSH - 端口检测</option>
                                        <option value="snmp">SNMP - 协议探测</option>
                                    </select>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>超时(秒)</label>
                                    <input type="text" value={templateForm.timeout} onChange={(e) => {const v = e.target.value.replace(/\D/g, ''); setTemplateForm({...templateForm, timeout: v === '' ? '' : parseInt(v)});}} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                {templateForm.probe_type === 'snmp' && (
                                    <div style={{marginBottom: 12}}>
                                        <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>SNMP版本</label>
                                        <select value={templateForm.snmp_version} onChange={(e) => setTemplateForm({...templateForm, snmp_version: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', cursor: 'pointer', appearance: 'none'}}>
                                            <option value="v2c">SNMPv2c</option>
                                            <option value="v3">SNMPv3</option>
                                        </select>
                                        {templateForm.snmp_version === 'v2c' ? (
                                            <div style={{marginTop: 8}}>
                                                <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>团体字 (Community)</label>
                                                <input type="text" value={templateForm.community} onChange={(e) => setTemplateForm({...templateForm, community: e.target.value})} placeholder="如：public" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                            </div>
                                        ) : (
                                            <div style={{marginTop: 8}}>
                                                <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>用户名</label>
                                                <input type="text" placeholder="SNMP用户名" value={templateForm.snmp_user} onChange={(e) => setTemplateForm({...templateForm, snmp_user: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                                <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4, marginTop: 8}}>认证密码</label>
                                                <input type="password" placeholder="SNMP认证密码" value={templateForm.snmp_auth_pwd} onChange={(e) => setTemplateForm({...templateForm, snmp_auth_pwd: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                                <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4, marginTop: 8}}>加密密码</label>
                                                <input type="password" placeholder="SNMP加密密码" value={templateForm.snmp_enc_pwd} onChange={(e) => setTemplateForm({...templateForm, snmp_enc_pwd: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                            </div>
                                        )}
                                        <div style={{marginTop: 12, display: 'flex', alignItems: 'center', gap: 8}}>
                                            <button type="button" onClick={() => { if (confirm('确定要测试连通性吗？')) handleTestSnmp(); }} disabled={testingSnmp || templateForm.host_ids.length === 0} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text)', border: '1px solid var(--border)', borderRadius: 6, cursor: testingSnmp || templateForm.host_ids.length === 0 ? 'not-allowed' : 'pointer', fontSize: 12}}>
                                                {testingSnmp ? '测试中...' : '测试连通性'}
                                            </button>
                                            {templateForm.host_ids.length === 0 && <span style={{fontSize: 11, color: 'var(--text-3)'}}>请先选择至少一个设备</span>}
                                        </div>
                                        {testResult && (
                                            <div style={{marginTop: 12, padding: '12px 16px', borderRadius: 8, fontSize: 12, background: testResult.success ? 'rgba(34,197,94,0.1)' : 'rgba(239,68,68,0.1)', border: '1px solid rgba(100,100,100,0.3)'}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 4}}>
                                                    <span style={{color: testResult.success ? 'var(--green)' : 'var(--red)', fontWeight: 500}}>{testResult.success ? '连接成功' : '连接失败'}</span>
                                                    <span style={{color: 'var(--text-3)'}}>{testResult.latency}ms</span>
                                                </div>
                                                <div style={{color: 'var(--red)', fontSize: 11}}>{testResult.error || ''}</div>
                                                <div style={{color: 'var(--text-3)', fontSize: 11, marginTop: 4}}>{testResult.sysDescr || ''}</div>
                                            </div>
                                        )}
                                    </div>
                                )}
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>绑定设备 (不选则探测全部)</label>
                                    <div style={{maxHeight: 150, overflow: 'auto', border: '1px solid var(--border)', borderRadius: 4, background: 'var(--surface-2)'}}>
                                        <label style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border)', cursor: 'pointer', fontSize: 11}}>
                                            <input type="checkbox" checked={templateForm.host_ids.length === allHosts.length && allHosts.length > 0} onChange={toggleAllTemplateHosts}/>
                                            <span>全选</span>
                                        </label>
                                        {allHosts.map(h => (
                                            <label key={h.id} style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border)', cursor: 'pointer', fontSize: 11}}>
                                                <input type="checkbox" checked={templateForm.host_ids.includes(h.id)} onChange={() => toggleTemplateHost(h.id)}/>
                                                <span style={{flex: 1}}>{h.name}</span>
                                                <span style={{color: 'var(--text-3)', fontFamily: 'monospace', fontSize: 10}}>{h.ip_address}</span>
                                            </label>
                                        ))}
                                    </div>
                                    <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 4}}>已选择 {templateForm.host_ids.length} / {allHosts.length} 台设备</div>
                                </div>
                                <div style={{marginBottom: 12}}>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                                        <label style={{fontSize: 11, color: 'var(--text-3)', cursor: 'pointer', display: 'flex', alignItems: 'center', gap: 8}}>
                                            <div onClick={() => setTemplateForm({...templateForm, periodic: !templateForm.periodic})} style={{width: 36, height: 20, borderRadius: 10, background: templateForm.periodic ? 'var(--accent)' : 'var(--text-3)', position: 'relative', cursor: 'pointer', transition: 'background 0.2s'}}>
                                                <div style={{width: 16, height: 16, borderRadius: '50%', background: '#fff', position: 'absolute', top: 2, left: templateForm.periodic ? 18 : 2, transition: 'left 0.2s'}}/>
                                            </div>
                                            是否周期执行
                                        </label>
                                    </div>
                                    {templateForm.periodic && (
                                        <div style={{marginTop: 8, display: 'flex', alignItems: 'center', gap: 8}}>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>每隔</span>
                                            <input type="number" min="1" value={templateForm.interval_min} onChange={(e) => setTemplateForm({...templateForm, interval_min: e.target.value})} style={{width: 60, padding: '4px 8px', border: '1px solid var(--border)', borderRadius: 4, fontSize: 11, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>分钟执行一次</span>
                                        </div>
                                    )}
                                </div>
                            </div>
                            <div style={{display: 'flex', gap: 10, justifyContent: 'flex-end', marginTop: 16, paddingTop: 16, borderTop: '1px solid var(--border)'}}>
                                <button onClick={() => {setShowTemplateForm(false); setEditingTemplate(null);}} style={{padding: '8px 16px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, color: 'var(--text)'}}>取消</button>
                                <button onClick={handleCreateTemplate} disabled={!templateForm.name} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: templateForm.name ? 'pointer' : 'not-allowed', fontSize: 13}}><i className="bi bi-check-lg"/> {editingTemplate ? '保存' : '创建'}</button>
                            </div>
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
}

function PaginationBtn({children, onClick, disabled, active}) {
    return (<button onClick={onClick} disabled={disabled} style={{padding: '3px 8px', border: '1px solid var(--border)', borderRadius: 3, background: active ? 'var(--accent)' : 'var(--surface)', color: active ? '#fff' : disabled ? 'var(--text-3)' : 'var(--text)', cursor: disabled ? 'not-allowed' : 'pointer', fontSize: 11, minWidth: 28}}>{children}</button>);
}
