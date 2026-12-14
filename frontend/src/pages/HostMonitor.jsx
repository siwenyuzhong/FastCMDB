import React, {useState, useEffect} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {usePersistedState} from '../hooks';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import {getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';

export default function HostMonitor() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [loading, setLoading] = useState(true);
    const [permissions, setPermissions] = useState({read: null, create: false, update: false, delete: false});
    const [filter, setFilter] = useState('');
    const [selectedHosts, setSelectedHosts] = useState([]);
    const [probeTemplates, setProbeTemplates] = useState([]);
    const [selectedTemplate, setSelectedTemplate] = useState('');
    const [showTemplateForm, setShowTemplateForm] = useState(false);
    const [runningTasks, setRunningTasks] = useState({});
    const [probeResults, setProbeResults] = useState([]);
    const [collapseTemplates, setCollapseTemplates] = useState(false);
    const [probeHistory, setProbeHistory] = useState([]);
    const [showHistory, setShowHistory] = useState(false);
    const [historyPage, setHistoryPage] = useState(1);
    const [historyPageSize, setHistoryPageSize] = useState(5);
    const [toast, setToast] = useState(null);
    const showToast = (msg, type = 'success') => { setToast({msg, type}); setTimeout(() => setToast(null), 2500); };
    const [templateForm, setTemplateForm] = useState({name: '', probe_type: 'ssh', port: 22, timeout: 5, snmp_version: 'v2c', community: '', snmp_user: '', snmp_auth_pwd: '', snmp_enc_pwd: '', host_ids: [], periodic: false, interval_min: '5'});
    const [editingTemplate, setEditingTemplate] = useState(null);
    const [testingSnmp, setTestingSnmp] = useState(false);
    const [testResult, setTestResult] = useState(null);

    const [page, setPage] = usePersistedState('hostMonitorPage', 1);
    const [pageSize, setPageSize] = usePersistedState('hostMonitorPageSize', 10);
    const [allHosts, setAllHosts] = useState([]);
    const [showDeviceForm, setShowDeviceForm] = useState(false);
    const [editingDevice, setEditingDevice] = useState(null);
    const [deviceForm, setDeviceForm] = useState({name: '', host_type: 'linux', customType: '', ip_address: '', port: '22', username: '', auth_type: 'password', password: '', private_key: '', tags: ''});

    const authHeaders = () => { const t = getStoredAuthToken(); return t ? {Authorization: `Bearer ${t}`} : {}; };

    // Check permissions
    useEffect(() => {
        const cmdbBase = getCmdbApiBase();
        const token = localStorage.getItem('promptflow_auth_token');
        const headers = token ? { Authorization: `Bearer ${token}` } : {};
        const checkPerms = async () => {
            try {
                const results = await Promise.all([
                    fetch(`${cmdbBase}/api/check-permission?resource_type=host-monitor&resource_id=*&permission=host-monitor:read`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=host-monitor&resource_id=*&permission=host-monitor:create`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=host-monitor&resource_id=*&permission=host-monitor:update`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=host-monitor&resource_id=*&permission=host-monitor:delete`, {headers}).then(r => r.json()),
                ]);
                setPermissions({
                    read: results[0].allowed,
                    create: results[1].allowed,
                    update: results[2].allowed,
                    delete: results[3].allowed,
                });
            } catch (e) {
                console.error('权限检查失败', e);
            }
        };
        checkPerms();
    }, []);

    useEffect(() => {
        if (permissions.read) {
            fetchHosts();
            fetchProbeTemplates();
            fetchProbeHistory();
            fetchRunningTasks();
        }
    }, [permissions.read]);

    const filteredHosts = allHosts.filter(host => {
        if (!filter) return true;
        const s = filter.toLowerCase();
        return host.name.toLowerCase().includes(s) || host.ip_address.toLowerCase().includes(s) || (host.tags && host.tags.toLowerCase().includes(s));
    });
    const hosts = filteredHosts.slice((page - 1) * pageSize, page * pageSize);
    const totalPages = Math.ceil(filteredHosts.length / pageSize);
    const stats = {total: allHosts.length, online: allHosts.filter(h => h.status === 'online').length, warning: allHosts.filter(h => h.status === 'warning').length, offline: allHosts.filter(h => h.status === 'offline' || h.status === 'critical').length};

    const fetchHosts = async () => { try { setLoading(true); const r = await fetch('/api/surveillance/host-monitor/hosts', {headers: authHeaders()}); const d = await r.json(); setAllHosts(d.items || []); } catch(e) { console.error(e); } finally { setLoading(false); } };
    const fetchProbeTemplates = async () => { try { const r = await fetch('/api/surveillance/host-monitor/probe-templates', {headers: authHeaders()}); const d = await r.json(); setProbeTemplates(d.items || []); } catch(e) { console.error(e); } };
    const fetchProbeHistory = async () => { try { const r = await fetch('/api/surveillance/host-monitor/probe-history', {headers: authHeaders()}); const d = await r.json(); setProbeHistory(d.items || []); } catch(e) { console.error(e); } };

    useEffect(() => { fetchHosts(); fetchProbeTemplates(); fetchProbeHistory(); fetchRunningTasks(); }, []);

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

    useEffect(() => {
        const hasRunning = Object.values(runningTasks).some(v => v);
        if (!hasRunning) return;
        const timer = setInterval(fetchRunningTasks, 3000);
        return () => clearInterval(timer);
    }, [runningTasks]);

    const handleCreateTemplate = async () => {
        try {
            const url = editingTemplate ? `/api/surveillance/host-monitor/probe-templates/${editingTemplate.id}` : '/api/surveillance/host-monitor/probe-templates';
            const method = editingTemplate ? 'PUT' : 'POST';
            const submitData = {...templateForm, interval_min: parseInt(templateForm.interval_min) || 5, port: parseInt(templateForm.port) || 22};
            const res = await fetch(url, { method, headers: {...authHeaders(), 'Content-Type': 'application/json'}, body: JSON.stringify(submitData) });
            if (!res.ok) throw new Error('Failed');
            setShowTemplateForm(false);
            setEditingTemplate(null);
            setTemplateForm({name: '', probe_type: 'ssh', port: 22, timeout: 5, snmp_version: 'v2c', community: '', snmp_user: '', snmp_auth_pwd: '', snmp_enc_pwd: '', host_ids: [], periodic: false, interval_min: '5'});
            fetchProbeTemplates();
        } catch(e) { alert('保存失败: ' + e.message); }
    };

    const handleEditTemplate = (tmpl) => {
        setEditingTemplate(tmpl);
        setTemplateForm({name: tmpl.name, probe_type: tmpl.probe_type, port: tmpl.port, timeout: tmpl.timeout, snmp_version: tmpl.snmp_version || 'v2c', community: tmpl.community || '', snmp_user: tmpl.snmp_user || '', snmp_auth_pwd: tmpl.snmp_auth_pwd || '', snmp_enc_pwd: tmpl.snmp_enc_pwd || '', host_ids: tmpl.host_ids || [], periodic: tmpl.periodic || false, interval_min: String(tmpl.interval_min || 5)});
        setTestResult(null);
        setShowTemplateForm(true);
    };

    const handleDeleteTemplate = async (id) => {
        if (!confirm('确定删除？')) return;
        try { await fetch(`/api/surveillance/host-monitor/probe-templates/${id}`, {method: 'DELETE', headers: authHeaders()}); fetchProbeTemplates(); } catch(e) { alert('删除失败'); }
    };

    const handleProbe = async (hostIds = [], templateId = null) => {
        const tmplId = templateId || selectedTemplate;
        if (!tmplId) { alert('请先选择探测策略'); return; }
        if (runningTasks[tmplId]) return;
        try {
            await fetch('/api/surveillance/host-monitor/probe', { method: 'POST', headers: {...authHeaders(), 'Content-Type': 'application/json'}, body: JSON.stringify({template_id: tmplId, host_ids: hostIds}) });
            showToast('探测任务已下发');
            fetchRunningTasks();
            fetchHosts();
            fetchProbeHistory();
        } catch(e) { showToast('探测任务提交失败', 'error'); }
    };

    const handleTestSnmp = async () => {
        const host = allHosts.find(h => templateForm.host_ids.includes(h.id));
        if (!host) { alert('请先选择一台主机'); return; }
        try {
            setTestingSnmp(true); setTestResult(null);
            const res = await fetch('/api/surveillance/host-monitor/test-snmp', { method: 'POST', headers: {...authHeaders(), 'Content-Type': 'application/json'}, body: JSON.stringify({ target: host.ip_address, port: templateForm.port, version: templateForm.snmp_version, community: templateForm.community, username: templateForm.snmp_user, auth_pwd: templateForm.snmp_auth_pwd, enc_pwd: templateForm.snmp_enc_pwd }) });
            setTestResult(await res.json());
        } catch(e) { setTestResult({success: false, error: e.message}); } finally { setTestingSnmp(false); }
    };



    const toggleHostSelection = (id) => setSelectedHosts(prev => prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]);
    const toggleSelectAll = () => setSelectedHosts(prev => prev.length === hosts.length ? [] : hosts.map(h => h.id));
    const toggleTemplateHost = (id) => setTemplateForm(prev => ({...prev, host_ids: prev.host_ids.includes(id) ? prev.host_ids.filter(x => x !== id) : [...prev.host_ids, id]}));
    const toggleAllTemplateHosts = () => setTemplateForm(prev => ({...prev, host_ids: prev.host_ids.length === allHosts.length ? [] : allHosts.map(h => h.id)}));

    const resetDeviceForm = () => {
        setDeviceForm({name: '', host_type: 'linux', customType: '', ip_address: '', port: '22', username: '', auth_type: 'password', password: '', private_key: '', tags: ''});
        setEditingDevice(null);
    };

    const handleCreateDevice = async () => {
        try {
            const url = editingDevice ? `/api/surveillance/host-monitor/hosts/${editingDevice.id}` : '/api/surveillance/host-monitor/hosts';
            const method = editingDevice ? 'PUT' : 'POST';
            // 处理自定义类型
            const submitData = {...deviceForm};
            submitData.port = parseInt(submitData.port) || 22;
            if (submitData.host_type === 'custom') {
                submitData.host_type = submitData.customType;
            }
            delete submitData.customType;
            const res = await fetch(url, {method, headers: {...authHeaders(), 'Content-Type': 'application/json'}, body: JSON.stringify(submitData)});
            if (!res.ok) {
                const err = await res.json();
                throw new Error(err.error || '保存失败');
            }
            setShowDeviceForm(false);
            resetDeviceForm();
            fetchHosts();
        } catch(e) { alert('保存失败: ' + e.message); }
    };

    const handleDeleteDevice = async (id) => {
        if (!confirm('确定删除该设备？')) return;
        try {
            const res = await fetch(`/api/surveillance/host-monitor/hosts/${id}`, {method: 'DELETE', headers: authHeaders()});
            if (!res.ok) throw new Error('删除失败');
            fetchHosts();
        } catch(e) { alert('删除失败: ' + e.message); }
    };

    const handleEditDevice = (host) => {
        setEditingDevice(host);
        const isCustomType = host.host_type && !['linux', 'windows', 'other'].includes(host.host_type);
        setDeviceForm({
            name: host.name, 
            host_type: isCustomType ? 'custom' : (host.host_type || 'linux'), 
            customType: isCustomType ? host.host_type : '',
            ip_address: host.ip_address, 
            port: String(host.port || 22), 
            username: host.username || '', 
            auth_type: host.auth_type || 'password', 
            password: host.password || '', 
            private_key: host.private_key || '', 
            tags: host.tags || ''
        });
        setShowDeviceForm(true);
    };

    const getStatusColor = (s) => s === 'online' ? 'var(--green)' : s === 'warning' ? 'var(--orange)' : 'var(--red)';
    const getStatusText = (s) => s === 'online' ? '在线' : s === 'warning' ? '告警' : s === 'offline' ? '离线' : s === 'unknown' ? '未知' : '未知';

    if (permissions.read === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar title="设备监控" subtitle="实时监控所有设备状态" brandIcon="bi bi-pc-display" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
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
                title="设备监控"
                subtitle="实时监控所有设备状态"
                brandIcon="bi bi-pc-display"
                featureName="设备监控"
                message="您没有访问设备监控的权限，请联系管理员"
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
            <AppSidebar title="设备监控" subtitle="实时监控所有设备状态" brandIcon="bi bi-pc-display" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
            <div className="app-content wrap-flat common-page-wrap" style={{display: 'flex', flexDirection: 'column', height: '100vh', overflow: 'hidden'}}>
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
                <div style={{flex: '0 0 auto', overflowY: 'auto', marginBottom: 16}}>
                    <div style={{display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 16, marginBottom: 16}}>
                        <StatCard title="设备总数" value={stats.total} color="var(--accent)" icon="bi-pc-display"/>
                        <StatCard title="在线" value={stats.online} color="var(--green)" icon="bi-check-circle"/>
                        <StatCard title="告警" value={stats.warning} color="var(--orange)" icon="bi-exclamation-triangle"/>
                        <StatCard title="离线/异常" value={stats.offline} color="var(--red)" icon="bi-x-circle"/>
                    </div>
                    {probeResults.length > 0 && (
                        <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: 16, marginBottom: 16, maxHeight: 200, overflowY: 'auto'}}>
                            <h3 style={{margin: '0 0 10px', fontSize: 13, fontWeight: 600}}><i className="bi bi-clipboard-check" style={{marginRight: 6}}/>探测结果</h3>
                            <div style={{display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(250px, 1fr))', gap: 8}}>
                                {probeResults.map((r, i) => (
                                    <div key={i} style={{padding: '10px 12px', background: r.status === 'online' ? 'rgba(34,197,94,0.1)' : 'rgba(239,68,68,0.1)', border: `1px solid ${r.status === 'online' ? 'rgba(34,197,94,0.3)' : 'rgba(239,68,68,0.3)'}`, borderRadius: 6}}>
                                        <div style={{display: 'flex', justifyContent: 'space-between', marginBottom: 4}}>
                                            <span style={{fontWeight: 500, fontSize: 12}}>{r.host_name}</span>
                                            <span style={{padding: '1px 6px', borderRadius: 3, fontSize: 10, background: r.status === 'online' ? 'var(--green)' : 'var(--red)', color: '#fff'}}>{r.status === 'online' ? '在线' : '离线'}</span>
                                        </div>
                                        <div style={{fontSize: 10, color: 'var(--text-3)'}}>{r.ip}:{r.port} · {r.latency}ms</div>
                                        {r.error && <div style={{fontSize: 10, color: 'var(--red)', marginTop: 2}}>{r.error}</div>}
                                    </div>
                                ))}
                                </div>
                            </div>
                        )}
                    </div>
                    <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 12, flexShrink: 0}}>
                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                            <input type="text" value={filter} onChange={(e) => {setFilter(e.target.value); setPage(1);}} placeholder="搜索设备名称、IP、标签..." style={{width: 240, padding: '6px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, background: 'var(--surface)', color: 'var(--text)', outline: 'none'}}/>
                        </div>
                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                            <button onClick={() => {resetDeviceForm(); setShowDeviceForm(true);}} style={{padding: '6px 14px', background: 'transparent', color: 'var(--text)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 12, display: 'flex', alignItems: 'center', gap: 4}}>
                                <i className="bi bi-plus-lg"/>增加设备
                            </button>
                            <button onClick={fetchHosts} style={{padding: '6px 14px', background: 'var(--surface-2)', color: 'var(--text)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 12, display: 'flex', alignItems: 'center', gap: 4}}>
                                <i className="bi bi-arrow-clockwise"/>刷新
                            </button>
                        </div>
                    </div>
                    <div style={{flex: 1, overflow: 'hidden', minHeight: 0, display: 'flex', flexDirection: 'column'}}>
                        {loading ? <div style={{padding: 30, textAlign: 'center', color: 'var(--text-3)'}}>加载中...</div> : hosts.length === 0 ? <div className="empty-state"><div className="empty-icon"><i className="bi bi-pc-display"/></div><p>{allHosts.length === 0 ? '暂无设备' : '未匹配到设备'}</p></div> : (() => {
                            // 收集所有映射字段，保留field_label
                            const fieldMap = new Map();
                            (hosts || []).forEach(h => {
                                (h.mapping_fields || []).forEach(f => {
                                    if (!fieldMap.has(f.field)) {
                                        fieldMap.set(f.field, { field: f.field, label: f.field_label || f.field });
                                    }
                                });
                            });
                            const allMappingFields = [...fieldMap.values()];
                            return (
                            <div style={{flex: 1, overflow: 'auto', minHeight: 0}}>
                            <table style={{borderCollapse: 'collapse', ...(allMappingFields.length > 0 ? {minWidth: Math.max(1000, 700 + allMappingFields.length * 140)} : {width: '100%'})}}>
                                <colgroup>
                                    <col style={{width: 220}}/>
                                    <col style={{width: 70}}/>
                                    <col style={{width: 80}}/>
                                    <col style={{width: 140}}/>
                                    <col style={{width: 55}}/>
                                    <col style={{width: 80}}/>
                                    <col style={{width: 300}}/>
                                    {allMappingFields.map(() => <col key={Math.random()} style={{width: 140}}/>)}
                                    <col/>
                                </colgroup>
                                <thead style={{position: 'sticky', top: 0, zIndex: 10}}>
                                    <tr style={{background: 'var(--surface-2)', borderBottom: '1px solid var(--border)'}}>
                                        <th style={{padding: '8px 12px', textAlign: 'left', fontSize: 10, color: 'var(--text-3)', fontWeight: 500, position: 'sticky', left: 0, background: 'var(--surface-2)', zIndex: 11, whiteSpace: 'nowrap'}}>名称</th>
                                        <th style={{padding: '8px 12px', textAlign: 'left', fontSize: 10, color: 'var(--text-3)', fontWeight: 500, background: 'var(--surface-2)', whiteSpace: 'nowrap'}}>状态</th>
                                        <th style={{padding: '8px 12px', textAlign: 'left', fontSize: 10, color: 'var(--text-3)', fontWeight: 500, background: 'var(--surface-2)', whiteSpace: 'nowrap'}}>类型</th>
                                        <th style={{padding: '8px 12px', textAlign: 'left', fontSize: 10, color: 'var(--text-3)', fontWeight: 500, background: 'var(--surface-2)', whiteSpace: 'nowrap'}}>IP</th>
                                        <th style={{padding: '8px 12px', textAlign: 'left', fontSize: 10, color: 'var(--text-3)', fontWeight: 500, background: 'var(--surface-2)', whiteSpace: 'nowrap'}}>端口</th>
                                        <th style={{padding: '8px 12px', textAlign: 'left', fontSize: 10, color: 'var(--text-3)', fontWeight: 500, background: 'var(--surface-2)', whiteSpace: 'nowrap'}}>用户</th>
                                        <th style={{padding: '8px 12px', textAlign: 'left', fontSize: 10, color: 'var(--text-3)', fontWeight: 500, background: 'var(--surface-2)', whiteSpace: 'nowrap'}}>标签</th>
                                        {allMappingFields.map(f => (
                                            <th key={f.field} style={{padding: '8px 12px', textAlign: 'left', fontSize: 10, color: 'var(--text-3)', fontWeight: 500, background: 'var(--surface-2)', whiteSpace: 'nowrap'}}>{f.label}</th>
                                        ))}
                                        <th style={{padding: '8px 12px', textAlign: 'center', fontSize: 10, color: 'var(--text-3)', fontWeight: 500, position: 'sticky', right: 0, background: 'var(--surface-2)', zIndex: 11, boxShadow: '-2px 0 4px rgba(0,0,0,0.05)'}}>操作</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {hosts.map(host => {
                                        const fieldValues = {};
                                        (host.mapping_fields || []).forEach(f => { fieldValues[f.field] = f.value; });
                                        return (
                                        <tr key={host.id} style={{borderBottom: '1px solid var(--border)'}}>
                                            <td style={{padding: '8px 12px', fontWeight: 500, fontSize: 12, position: 'sticky', left: 0, background: 'var(--surface)', zIndex: 2, whiteSpace: 'nowrap'}}><span onClick={() => navigate(`/host-monitor/${host.id}`)} style={{cursor: 'pointer'}}>{host.name}</span></td>
                                            <td style={{padding: '8px 12px', whiteSpace: 'nowrap'}}><span style={{display: 'inline-flex', alignItems: 'center', gap: 4, color: getStatusColor(host.status), fontSize: 12}}><span style={{width: 6, height: 6, borderRadius: '50%', background: getStatusColor(host.status)}}/>{getStatusText(host.status)}</span></td>
                                            <td style={{padding: '8px 12px', whiteSpace: 'nowrap'}}><span style={{display: 'inline-block', padding: '1px 6px', borderRadius: 3, fontSize: 10, background: host.host_type === 'windows' ? 'rgba(59, 130, 246, 0.1)' : host.host_type === 'linux' ? 'rgba(34, 197, 94, 0.1)' : host.host_type === 'other' ? 'rgba(192, 132, 252, 0.1)' : 'rgba(245, 158, 11, 0.1)', color: host.host_type === 'windows' ? '#3b82f6' : host.host_type === 'linux' ? '#22c55e' : host.host_type === 'other' ? '#c084fc' : '#f59e0b'}}>{host.host_type === 'windows' ? 'Windows' : host.host_type === 'other' ? '其他' : host.host_type === 'linux' ? 'Linux' : host.host_type}</span></td>
                                            <td style={{padding: '8px 12px', fontFamily: 'monospace', fontSize: 11, whiteSpace: 'nowrap'}}>{host.ip_address}</td>
                                            <td style={{padding: '8px 12px', fontFamily: 'monospace', fontSize: 11, whiteSpace: 'nowrap'}}>{host.port}</td>
                                            <td style={{padding: '8px 12px', fontSize: 11, whiteSpace: 'nowrap'}}>{host.username}</td>
                                            <td style={{padding: '8px 12px', whiteSpace: 'nowrap'}}>{host.tags ? host.tags.split(',').map((t, i) => {const tag = t.trim(); const isProduction = tag.includes('生产'); return <span key={i} style={{display: 'inline-block', padding: '1px 6px', margin: '1px', borderRadius: 3, fontSize: 10, background: isProduction ? 'rgba(239, 68, 68, 0.1)' : 'rgba(245, 158, 11, 0.1)', color: isProduction ? '#ef4444' : '#f59e0b'}}>{tag}</span>;}) : '-'}</td>
                                            {allMappingFields.map(f => {
                                                const val = fieldValues[f.field];
                                                const displayVal = val && val.length > 30 ? val.slice(0, 30) + '...' : (val || '-');
                                                return (
                                                    <td key={f.field} style={{padding: '8px 12px', fontSize: 11, fontFamily: 'monospace', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}} title={val || ''}>
                                                        {displayVal}
                                                    </td>
                                                );
                                            })}
                                            <td style={{padding: '8px 12px', textAlign: 'center', whiteSpace: 'nowrap', position: 'sticky', right: 0, background: 'var(--surface)', zIndex: 2, boxShadow: '-2px 0 4px rgba(0,0,0,0.05)'}}>
                                                <button onClick={() => handleEditDevice(host)} title="编辑" style={{background: 'none', border: 'none', color: 'rgb(107, 114, 128)', cursor: 'pointer', padding: '2px 6px', fontSize: 13}}><i className="bi bi-pencil"/></button>
                                                <button onClick={() => handleDeleteDevice(host.id)} title="删除" style={{background: 'none', border: 'none', color: 'var(--red)', cursor: 'pointer', padding: '2px 6px', fontSize: 13}}><i className="bi bi-trash"/></button>
                                            </td>
                                        </tr>
                                        );
                                    })}
                                </tbody>
                            </table>
                            </div>
                            );
                        })()}
                    </div>
                    <div className="pagination host-fixed-pagination">
                        <span className="pagination-info">第 {page}/{totalPages} 页，共 {filteredHosts.length} 条</span>
                        <select className="pagination-size-select" value={pageSize} onChange={(e) => {setPageSize(Number(e.target.value)); setPage(1);}}>
                            <option value={10}>10 条</option>
                            <option value={20}>20 条</option>
                            <option value={50}>50 条</option>
                            <option value={100}>100 条</option>
                            <option value={500}>500 条</option>
                        </select>
                        <div>
                            <button className="btn-sm" disabled={page <= 1} onClick={() => setPage(p => p - 1)}>上一页</button>
                            <button className="btn-sm" style={{marginLeft: 8}} disabled={page >= totalPages} onClick={() => setPage(p => p + 1)}>下一页</button>
                        </div>
                    </div>
                </div>
            </div>

            {showHistory && (
                <div style={{position: 'fixed', top: 0, right: 0, bottom: 0, left: 0, zIndex: 1000, display: 'flex', overflow: 'hidden'}}>
                    <div onClick={() => setShowHistory(false)} style={{flex: 1, background: 'rgba(0,0,0,0.3)'}}></div>
                    <div style={{width: 500, background: 'var(--surface)', borderLeft: '1px solid var(--border)', display: 'flex', flexDirection: 'column', boxShadow: '-4px 0 20px rgba(0,0,0,0.15)', overflow: 'hidden'}}>
                        <div style={{padding: '16px 20px', borderBottom: '1px solid var(--border)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexShrink: 0}}>
                            <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}><i className="bi bi-clock-history" style={{marginRight: 8}}/>探测历史</h3>
                            <button onClick={() => setShowHistory(false)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 16}}><i className="bi bi-x-lg"/></button>
                        </div>
                        <div style={{flex: 1, overflowY: 'auto', padding: 16, minHeight: 0}}>
                            {probeHistory.length === 0 ? <div style={{color: 'var(--text-3)', fontSize: 13, padding: 40, textAlign: 'center'}}>暂无探测历史</div> : probeHistory.slice((historyPage - 1) * historyPageSize, historyPage * historyPageSize).map(record => (
                                <div key={record.id} style={{padding: '14px 16px', marginBottom: 12, background: 'var(--surface-2)', borderRadius: 8, border: '1px solid var(--border)'}}>
                                    <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                                            <span style={{fontWeight: 600, fontSize: 13}}>{record.template_name}</span>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>{new Date(record.created_at).toLocaleString('zh-CN')}</span>
                                        </div>
                                    </div>
                                    <div style={{display: 'flex', gap: 20, fontSize: 12, marginBottom: 10}}>
                                        <span>共 <strong>{record.total_hosts}</strong> 台</span>
                                        <span style={{color: 'var(--green)'}}>在线 <strong>{record.online_count}</strong></span>
                                        <span style={{color: 'var(--red)'}}>离线 <strong>{record.offline_count}</strong></span>
                                    </div>
                                </div>
                            ))}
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
                                <span style={{fontSize: 11, color: 'var(--text-3)', marginRight: 6}}>共{probeHistory.length}条 {historyPage}/{Math.max(1, Math.ceil(probeHistory.length / historyPageSize))}页</span>
                                <PaginationBtn onClick={() => setHistoryPage(1)} disabled={historyPage === 1}>首页</PaginationBtn>
                                <PaginationBtn onClick={() => setHistoryPage(p => Math.max(1, p - 1))} disabled={historyPage === 1}>上一页</PaginationBtn>
                                <PaginationBtn onClick={() => setHistoryPage(p => Math.min(Math.ceil(probeHistory.length / historyPageSize), p + 1))} disabled={historyPage >= Math.ceil(probeHistory.length / historyPageSize)}>下一页</PaginationBtn>
                                <PaginationBtn onClick={() => setHistoryPage(Math.ceil(probeHistory.length / historyPageSize))} disabled={historyPage >= Math.ceil(probeHistory.length / historyPageSize)}>末页</PaginationBtn>
                            </div>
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
                                <select value={templateForm.probe_type} onChange={(e) => setTemplateForm({...templateForm, probe_type: e.target.value, port: e.target.value === 'ssh' ? 22 : 161})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', cursor: 'pointer', appearance: 'none', backgroundImage: 'url("data:image/svg+xml,%3Csvg xmlns=\'http://www.w3.org/2000/svg\' width=\'12\' height=\'12\' viewBox=\'0 0 12 12\'%3E%3Cpath fill=\'%23666\' d=\'M6 8L1 3h10z\'/%3E%3C/svg%3E")', backgroundRepeat: 'no-repeat', backgroundPosition: 'right 10px center'}}>
                                    <option value="ssh">SSH - TCP端口检测</option>
                                    <option value="snmp">SNMP - UDP 161端口</option>
                                </select>
                            </div>
                            <div style={{marginBottom: 12}}>
                                <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>超时(秒)</label>
                                <input type="text" value={templateForm.timeout} onChange={(e) => {const v = e.target.value.replace(/\D/g, ''); setTemplateForm({...templateForm, timeout: v === '' ? '' : parseInt(v)});}} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                            </div>
                            {templateForm.probe_type === 'snmp' && (
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>SNMP版本</label>
                                    <select value={templateForm.snmp_version} onChange={(e) => setTemplateForm({...templateForm, snmp_version: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', cursor: 'pointer', appearance: 'none', backgroundImage: 'url("data:image/svg+xml,%3Csvg xmlns=\'http://www.w3.org/2000/svg\' width=\'12\' height=\'12\' viewBox=\'0 0 12 12\'%3E%3Cpath fill=\'%23666\' d=\'M6 8L1 3h10z\'/%3E%3C/svg%3E")', backgroundRepeat: 'no-repeat', backgroundPosition: 'right 10px center'}}>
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
                                            <input type="text" value={templateForm.snmp_user} onChange={(e) => setTemplateForm({...templateForm, snmp_user: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                            <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4, marginTop: 8}}>认证密码</label>
                                            <input type="password" value={templateForm.snmp_auth_pwd} onChange={(e) => setTemplateForm({...templateForm, snmp_auth_pwd: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                            <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4, marginTop: 8}}>加密密码</label>
                                            <input type="password" value={templateForm.snmp_enc_pwd} onChange={(e) => setTemplateForm({...templateForm, snmp_enc_pwd: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                        </div>
                                    )}
                                    <div style={{marginTop: 12}}>
                                        <button type="button" onClick={handleTestSnmp} disabled={testingSnmp || templateForm.host_ids.length === 0} style={{padding: '8px 16px', background: testingSnmp ? 'var(--text-3)' : 'var(--accent)', color: '#fff', border: 'none', borderRadius: 6, cursor: testingSnmp || templateForm.host_ids.length === 0 ? 'not-allowed' : 'pointer', fontSize: 12}}>
                                            {testingSnmp ? '测试中...' : '测试连通性'}
                                        </button>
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
                                <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>绑定主机 (不选则探测全部)</label>
                                <div style={{maxHeight: 150, overflow: 'auto', border: '1px solid var(--border)', borderRadius: 4, background: 'var(--surface-2)'}}>
                                    <label style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border)', cursor: 'pointer', fontSize: 11}}>
                                        <input type="checkbox" checked={templateForm.host_ids.length === allHosts.length && allHosts.length > 0} onChange={toggleAllTemplateHosts}/>
                                        <span>全选</span>
                                    </label>
                                    {allHosts.map(h => (
                                        <label key={h.id} style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border)', cursor: 'pointer', fontSize: 11}}>
                                            <input type="checkbox" checked={templateForm.host_ids.includes(h.id)} onChange={() => toggleTemplateHost(h.id)}/>
                                            <span style={{flex: 1}}>{h.name}</span>
                                            <span style={{padding: '1px 4px', borderRadius: 2, fontSize: 9, background: h.host_type === 'windows' ? '#dbeafe' : h.host_type === 'linux' ? '#22c55e1a' : h.host_type === 'other' ? '#e3effe' : '#fef3c7', color: h.host_type === 'windows' ? '#2563eb' : h.host_type === 'linux' ? 'rgb(34, 197, 94)' : h.host_type === 'other' ? 'rgb(192 132 252 / var(--tw-opacity, 1))' : 'rgb(245 158 11 / var(--tw-text-opacity, 1))'}}>{h.host_type === 'windows' ? 'Win' : h.host_type === 'other' || h.host_type === '交换机' ? h.host_type : 'Linux'}</span>
                                            <span style={{color: 'var(--text-3)', fontFamily: 'monospace', fontSize: 10}}>{h.ip_address}</span>
                                        </label>
                                    ))}
                                </div>
                                <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 4}}>已选择 {templateForm.host_ids.length} / {allHosts.length} 台主机</div>
                            </div>
                            <div style={{marginBottom: 12}}>
                                <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                                    <label style={{fontSize: 11, color: 'var(--text-3)', cursor: 'pointer', display: 'flex', alignItems: 'center', gap: 8}}>
                                        <div onClick={() => setTemplateForm({...templateForm, periodic: !templateForm.periodic})} style={{width: 36, height: 20, borderRadius: 10, background: templateForm.periodic ? 'var(--accent)' : 'var(--text-3)', position: 'relative', cursor: 'pointer', transition: 'background 0.2s'}}>
                                            <div style={{width: 16, height: 16, borderRadius: '50%', background: '#fff', position: 'absolute', top: 2, left: templateForm.periodic ? 18 : 2, transition: 'left 0.2s'}}></div>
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
                            <button onClick={handleCreateTemplate} disabled={!templateForm.name} style={{padding: '8px 16px', background: templateForm.name ? 'var(--accent)' : 'var(--text-3)', color: '#fff', border: 'none', borderRadius: 6, cursor: templateForm.name ? 'pointer' : 'not-allowed', fontSize: 13}}>{editingTemplate ? '保存' : '创建'}</button>
                        </div>
                    </div>
                </div>
            )}

            {showDeviceForm && (
                <div style={{position: 'fixed', top: 0, left: 0, right: 0, bottom: 0, background: 'rgba(0,0,0,0.5)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}}>
                    <div style={{background: 'var(--surface)', borderRadius: 12, padding: 20, width: 640, maxHeight: '80vh', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column'}}>
                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16}}>
                            <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}>{editingDevice ? '编辑设备' : '增加设备'}</h3>
                            <button onClick={() => {setShowDeviceForm(false); resetDeviceForm();}} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', padding: 4, fontSize: 16, lineHeight: 1}}><i className="bi bi-x-lg"/></button>
                        </div>
                        <div style={{flex: 1, overflow: 'auto'}}>
                            <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12, marginBottom: 12}}>
                                <div>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>设备名称 <span style={{color: 'var(--red)'}}>*</span></label>
                                    <input type="text" value={deviceForm.name} onChange={(e) => setDeviceForm({...deviceForm, name: e.target.value})} placeholder="如：Web服务器-01" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>设备类型</label>
                                    <select value={deviceForm.host_type} onChange={(e) => setDeviceForm({...deviceForm, host_type: e.target.value, port: e.target.value === 'windows' ? 3389 : 22})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', cursor: 'pointer', appearance: 'none', backgroundImage: 'url("data:image/svg+xml,%3Csvg xmlns=\'http://www.w3.org/2000/svg\' width=\'12\' height=\'12\' viewBox=\'0 0 12 12\'%3E%3Cpath fill=\'%23666\' d=\'M6 8L1 3h10z\'/%3E%3C/svg%3E")', backgroundRepeat: 'no-repeat', backgroundPosition: 'right 10px center'}}>
                                        <option value="linux">Linux</option>
                                        <option value="windows">Windows</option>
                                        <option value="other">其他设备</option>
                                        <option value="custom">自定义类型</option>
                                    </select>
                                </div>
                            </div>
                            {deviceForm.host_type === 'custom' && (
                                <div style={{marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>自定义类型名称 <span style={{color: 'var(--red)'}}>*</span></label>
                                    <input type="text" value={deviceForm.customType} onChange={(e) => setDeviceForm({...deviceForm, customType: e.target.value})} placeholder="如：路由器、交换机、打印机" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                            )}
                            <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12, marginBottom: 12}}>
                                <div>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>IP 地址 <span style={{color: 'var(--red)'}}>*</span></label>
                                    <input type="text" value={deviceForm.ip_address} onChange={(e) => setDeviceForm({...deviceForm, ip_address: e.target.value})} placeholder="如：192.168.1.100" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>端口</label>
                                    <input type="number" value={deviceForm.port} onChange={(e) => setDeviceForm({...deviceForm, port: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                            </div>
                            <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12, marginBottom: 12}}>
                                <div>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>SSH 用户名</label>
                                    <input type="text" value={deviceForm.username} onChange={(e) => setDeviceForm({...deviceForm, username: e.target.value})} placeholder="如：root" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                                <div>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>认证方式</label>
                                    <select value={deviceForm.auth_type} onChange={(e) => setDeviceForm({...deviceForm, auth_type: e.target.value})} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', cursor: 'pointer', appearance: 'none', backgroundImage: 'url("data:image/svg+xml,%3Csvg xmlns=\'http://www.w3.org/2000/svg\' width=\'12\' height=\'12\' viewBox=\'0 0 12 12\'%3E%3Cpath fill=\'%23666\' d=\'M6 8L1 3h10z\'/%3E%3C/svg%3E")', backgroundRepeat: 'no-repeat', backgroundPosition: 'right 10px center'}}>
                                        <option value="password">密码</option>
                                        <option value="key">密钥</option>
                                    </select>
                                </div>
                            </div>
                            <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12, marginBottom: 12}}>
                                {deviceForm.auth_type === 'password' ? (
                                    <div>
                                        <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>SSH 密码</label>
                                        {editingDevice && editingDevice.has_password && !deviceForm.password && (
                                            <div style={{fontSize: 11, color: 'var(--green)', marginBottom: 4}}><i className="bi bi-check-circle"/> 已设置密码（留空则保持不变）</div>
                                        )}
                                        <input type="password" value={deviceForm.password} onChange={(e) => setDeviceForm({...deviceForm, password: e.target.value})} placeholder={editingDevice && editingDevice.has_password ? "留空则保持不变" : "输入SSH密码"} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                    </div>
                                ) : (
                                    <div>
                                        <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>SSH 私钥</label>
                                        {editingDevice && editingDevice.has_private_key && !deviceForm.private_key && (
                                            <div style={{fontSize: 11, color: 'var(--green)', marginBottom: 4}}><i className="bi bi-check-circle"/> 已设置私钥（留空则保持不变）</div>
                                        )}
                                        <textarea value={deviceForm.private_key || ''} onChange={(e) => setDeviceForm({...deviceForm, private_key: e.target.value})} placeholder={editingDevice && editingDevice.has_private_key ? "留空则保持不变" : "粘贴SSH私钥内容"} rows={4} style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, fontFamily: 'monospace', background: 'var(--surface-2)', color: 'var(--text)', outline: 'none', resize: 'vertical'}}/>
                                    </div>
                                )}
                                <div>
                                    <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>标签（逗号分隔）</label>
                                    <input type="text" value={deviceForm.tags} onChange={(e) => setDeviceForm({...deviceForm, tags: e.target.value})} placeholder="如：生产,Web,核心" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                                </div>
                            </div>
                        </div>
                        <div style={{display: 'flex', gap: 10, justifyContent: 'flex-end', marginTop: 16, paddingTop: 16, borderTop: '1px solid var(--border)'}}>
                            <button onClick={() => {setShowDeviceForm(false); resetDeviceForm();}} style={{padding: '8px 16px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, color: 'var(--text)'}}>取消</button>
                            <button onClick={handleCreateDevice} disabled={!deviceForm.name || !deviceForm.ip_address || (deviceForm.host_type === 'custom' && !deviceForm.customType)} style={{padding: '8px 16px', background: 'transparent', color: deviceForm.name && deviceForm.ip_address && (deviceForm.host_type !== 'custom' || deviceForm.customType) ? 'var(--text)' : 'var(--text-3)', border: '1px solid var(--border)', borderRadius: 6, cursor: deviceForm.name && deviceForm.ip_address && (deviceForm.host_type !== 'custom' || deviceForm.customType) ? 'pointer' : 'not-allowed', fontSize: 13, display: 'flex', alignItems: 'center', gap: 4}}><i className={`bi ${editingDevice ? 'bi-check-lg' : 'bi-plus-lg'}`}/>{editingDevice ? '保存' : '创建'}</button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}

function StatCard({title, value, color, icon}) {
    return (<div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: 20}}><div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}><span style={{fontSize: 12, color: 'var(--text-3)'}}>{title}</span><i className={`bi ${icon}`} style={{fontSize: 18, color}}/></div><div style={{fontSize: 28, fontWeight: 600, color, fontFamily: 'monospace'}}>{value}</div></div>);
}

function PaginationBtn({children, onClick, disabled, active}) {
    return (<button onClick={onClick} disabled={disabled} style={{padding: '3px 8px', border: '1px solid var(--border)', borderRadius: 3, background: active ? 'var(--accent)' : 'var(--surface)', color: active ? '#fff' : disabled ? 'var(--text-3)' : 'var(--text)', cursor: disabled ? 'not-allowed' : 'pointer', fontSize: 11, minWidth: 28}}>{children}</button>);
}
