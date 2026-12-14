import React, {useState, useEffect, useRef} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getStoredAuthToken} from '../api';
import AppSidebar from '../components/AppSidebar';

const DEFAULT_YUM_CONFIG = `[lx_cmdb]
name=lx_cmdb
baseurl=http://mirrors.aliyun.com/centos/
enabled=1
gpgcheck=0`;

export default function SnmpInstall() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();

    const [hosts, setHosts] = useState([]);
    const [selectedHosts, setSelectedHosts] = useState([]);
    const [agents, setAgents] = useState([]);
    const [selectedAgents, setSelectedAgents] = useState([]);
    const [targetTab, setTargetTab] = useState('hosts');
    const [agentSearch, setAgentSearch] = useState('');
    const [yumSources, setYumSources] = useState([]);
    const [selectedYumId, setSelectedYumId] = useState('centos7');
    const [yumConfig, setYumConfig] = useState(DEFAULT_YUM_CONFIG);
    const [osVersion, setOsVersion] = useState('centos7');
    const [installing, setInstalling] = useState(false);
    const [installId, setInstallId] = useState(null);
    const [hostLogs, setHostLogs] = useState([]);
    const [records, setRecords] = useState([]);
    const [showHistory, setShowHistory] = useState(false);
    const [viewingRecord, setViewingRecord] = useState(null);
    const [viewingLogs, setViewingLogs] = useState([]);
    const [showYumForm, setShowYumForm] = useState(false);
    const [editingYum, setEditingYum] = useState(null);
    const [hostSearch, setHostSearch] = useState('');
    const [yumForm, setYumForm] = useState({name: '', os_version: 'centos7', content: '', enabled: true});
    const logPollRef = useRef(null);

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {Authorization: `Bearer ${t}`} : {};
    };

    useEffect(() => {
        fetchHosts();
        fetchAgents();
        fetchRecords();
        fetchYumSources();
        // 恢复正在进行的安装任务
        resumeRunningInstall();
    }, []);

    const resumeRunningInstall = async () => {
        try {
            const r = await fetch('/api/surveillance/snmp-installs', {headers: authHeaders()});
            const d = await r.json();
            const running = (d.items || []).find(i => i.status === 'running');
            if (running) {
                setInstallId(running.id);
                setInstalling(true);
            }
        } catch (e) { console.error(e); }
    };

    useEffect(() => {
        if (installId) {
            logPollRef.current = setInterval(() => {
                fetchInstallLogs(installId);
            }, 2000);
        }
        return () => {
            if (logPollRef.current) clearInterval(logPollRef.current);
        };
    }, [installId]);

    const fetchHosts = async () => {
        try {
            const r = await fetch('/api/surveillance/host-monitor/hosts', {headers: authHeaders()});
            const d = await r.json();
            setHosts(d.items || d || []);
        } catch (e) { console.error(e); }
    };

    const fetchAgents = async () => {
        try {
            const r = await fetch('/api/agents', {headers: authHeaders()});
            const d = await r.json();
            setAgents(d.agents || []);
        } catch (e) { console.error(e); }
    };

    const fetchRecords = async () => {
        try {
            const r = await fetch('/api/surveillance/snmp-installs', {headers: authHeaders()});
            const d = await r.json();
            setRecords(d.items || []);
        } catch (e) { console.error(e); }
    };

    const fetchYumSources = async () => {
        try {
            const r = await fetch('/api/surveillance/snmp-yum-sources', {headers: authHeaders()});
            const d = await r.json();
            setYumSources(d.items || []);
            // 默认选中第一个
            if (d.items && d.items.length > 0) {
                const def = d.items.find(s => s.id === selectedYumId) || d.items[0];
                setSelectedYumId(def.id);
                setYumConfig(def.content);
                setOsVersion(def.os_version);
            }
        } catch (e) { console.error(e); }
    };

    const fetchInstallLogs = async (id) => {
        try {
            const r = await fetch(`/api/surveillance/snmp-installs/${id}/logs`, {headers: authHeaders()});
            const d = await r.json();
            setHostLogs(d.items || []);
            // 检查是否全部完成
            const items = d.items || [];
            if (items.length > 0 && items.every(l => l.status === 'completed' || l.status === 'failed')) {
                clearInterval(logPollRef.current);
                setInstalling(false);
                fetchRecords();
            }
        } catch (e) { console.error(e); }
    };

    const fetchViewingLogs = async (id) => {
        try {
            const r = await fetch(`/api/surveillance/snmp-installs/${id}/logs`, {headers: authHeaders()});
            const d = await r.json();
            setViewingLogs(d.items || []);
        } catch (e) { console.error(e); }
    };

    const handleYumPreset = (id) => {
        const src = yumSources.find(s => s.id === id);
        if (src) {
            setSelectedYumId(id);
            setYumConfig(src.content);
            setOsVersion(src.os_version);
        }
    };

    const handleSaveYum = async () => {
        if (!yumForm.name || !yumForm.content) { alert('名称和内容不能为空'); return; }
        try {
            const url = editingYum ? `/api/surveillance/snmp-yum-sources/${editingYum.id}` : '/api/surveillance/snmp-yum-sources';
            const method = editingYum ? 'PUT' : 'POST';
            await fetch(url, {
                method,
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify(yumForm),
            });
            setShowYumForm(false);
            setEditingYum(null);
            setYumForm({name: '', os_version: 'centos7', content: '', enabled: true});
            fetchYumSources();
        } catch (e) { alert('保存失败'); }
    };

    const handleDeleteYum = async (id) => {
        if (!window.confirm('确定删除此yum源？')) return;
        await fetch(`/api/surveillance/snmp-yum-sources/${id}`, {method: 'DELETE', headers: authHeaders()});
        fetchYumSources();
    };

    const handleEditYum = (src) => {
        setEditingYum(src);
        setYumForm({name: src.name, os_version: src.os_version, content: src.content, enabled: src.enabled});
        setShowYumForm(true);
    };

    const toggleHost = (id) => {
        setSelectedHosts(prev => prev.includes(id) ? prev.filter(h => h !== id) : [...prev, id]);
    };

    const toggleAllHosts = () => {
        if (selectedHosts.length === hosts.length) {
            setSelectedHosts([]);
        } else {
            setSelectedHosts(hosts.map(h => h.id));
        }
    };

    const toggleAgent = (id) => {
        setSelectedAgents(prev => prev.includes(id) ? prev.filter(a => a !== id) : [...prev, id]);
    };

    const toggleAllAgents = () => {
        const onlineAgents = agents.filter(a => a.status === 'online' && (!agentSearch || a.hostname?.toLowerCase().includes(agentSearch.toLowerCase()) || a.ip?.toLowerCase().includes(agentSearch.toLowerCase())));
        if (selectedAgents.length === onlineAgents.length) {
            setSelectedAgents([]);
        } else {
            setSelectedAgents(onlineAgents.map(a => a.id));
        }
    };

    const handleInstall = async () => {
        if (selectedHosts.length === 0 && selectedAgents.length === 0) { alert('请选择至少一台主机或Agent'); return; }
        const total = selectedHosts.length + selectedAgents.length;
        if (!window.confirm(`确定要对 ${total} 台目标执行 SNMP 安装吗？`)) return;
        setInstalling(true);
        setHostLogs([]);
        try {
            const r = await fetch('/api/surveillance/snmp-installs', {
                method: 'POST',
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify({host_ids: selectedHosts, agent_ids: selectedAgents, yum_config: yumConfig, os_version: osVersion}),
            });
            const d = await r.json();
            if (r.ok && d.id) {
                setInstallId(d.id);
            } else {
                alert(d.error || '安装失败');
                setInstalling(false);
            }
        } catch (e) {
            alert('安装失败: ' + e.message);
            setInstalling(false);
        }
    };

    const viewRecord = async (rec) => {
        setViewingRecord(rec);
        await fetchViewingLogs(rec.id);
    };

    const statusColor = (s) => {
        if (s === 'completed') return '#10b981';
        if (s === 'failed') return '#ef4444';
        if (s === 'running') return '#f59e0b';
        return 'var(--text-3)';
    };

    const statusLabel = (s) => {
        if (s === 'completed') return '成功';
        if (s === 'failed') return '失败';
        if (s === 'running') return '安装中';
        return '等待中';
    };

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar title="策略管理" subtitle="管理探测策略配置" brandIcon="bi bi-list-check" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
            <div className="app-content" style={{padding: '46px 24px 12px 24px', overflow: 'auto', marginLeft: 6, background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12}}>
                <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: '16px 20px'}}>
                    <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16, position: 'sticky', top: 0, zIndex: 10, background: 'var(--surface)', padding: '12px 0', margin: '0 -20px 16px', paddingLeft: 20, paddingRight: 20}}>
                        <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                            <button onClick={() => navigate('/probe-policy/store')} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 18}}>
                                <i className="bi bi-arrow-left"/>
                            </button>
                            <h2 style={{margin: 0, fontSize: 18, fontWeight: 600}}>SNMP 批量安装（仅支持Linux）</h2>
                        </div>
                        <div style={{display: 'flex', gap: 8}}>
                            <button onClick={() => {setShowHistory(!showHistory); setViewingRecord(null);}} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}>
                                <i className="bi bi-clock-history" style={{marginRight: 6}}/>安装记录
                            </button>
                        </div>
                    </div>

                    {showHistory ? (
                        <div>
                            {viewingRecord ? (
                                <div>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 16}}>
                                        <button onClick={() => setViewingRecord(null)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 16}}>
                                            <i className="bi bi-arrow-left"/>
                                        </button>
                                        <h3 style={{margin: 0, fontSize: 15, fontWeight: 600}}>安装详情 - {viewingRecord.id.slice(0, 8)}</h3>
                                        <span style={{fontSize: 12, color: statusColor(viewingRecord.status), fontWeight: 500}}>{statusLabel(viewingRecord.status)}</span>
                                    </div>
                                    <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 12}}>
                                        主机: {(viewingRecord.host_names || []).join(', ')} | 时间: {new Date(viewingRecord.created_at).toLocaleString()}
                                    </div>
                                    <div style={{display: 'flex', flexDirection: 'column', gap: 12}}>
                                        {viewingLogs.map(log => (
                                            <div key={log.id} style={{border: '1px solid var(--border)', borderRadius: 8, padding: 12}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8}}>
                                                    <span style={{fontWeight: 600, fontSize: 13}}>{log.host_name}</span>
                                                    <span style={{fontSize: 11, color: 'var(--text-3)'}}>({log.host_ip})</span>
                                                    <span style={{fontSize: 11, color: statusColor(log.status), fontWeight: 500}}>{statusLabel(log.status)}</span>
                                                </div>
                                                {log.error_msg && <div style={{fontSize: 12, color: '#ef4444', marginBottom: 4}}>{log.error_msg}</div>}
                                                <pre style={{margin: 0, fontSize: 11, color: 'var(--text-2)', background: 'var(--surface-2)', padding: 8, borderRadius: 4, maxHeight: 200, overflow: 'auto', whiteSpace: 'pre-wrap', wordBreak: 'break-all'}}>{log.output || '暂无输出'}</pre>
                                            </div>
                                        ))}
                                    </div>
                                </div>
                            ) : (
                                <div>
                                    <h3 style={{margin: '0 0 12px', fontSize: 15, fontWeight: 600}}>安装记录</h3>
                                    {records.length === 0 ? (
                                        <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>暂无安装记录</div>
                                    ) : (
                                        <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                                            {records.map(rec => (
                                                <div key={rec.id} onClick={() => viewRecord(rec)} style={{border: '1px solid var(--border)', borderRadius: 8, padding: '12px 16px', cursor: 'pointer', display: 'flex', alignItems: 'center', justifyContent: 'space-between'}}>
                                                    <div>
                                                        <div style={{fontSize: 13, fontWeight: 500}}>{(rec.host_names || []).join(', ') || rec.id.slice(0, 8)}</div>
                                                        <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 2}}>{new Date(rec.created_at).toLocaleString()} | {(rec.host_ips || []).length} 台主机</div>
                                                    </div>
                                                    <span style={{fontSize: 12, color: statusColor(rec.status), fontWeight: 500}}>{statusLabel(rec.status)}</span>
                                                </div>
                                            ))}
                                        </div>
                                    )}
                                </div>
                            )}
                        </div>
                    ) : installing ? (
                        <div>
                            <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 16}}>
                                <div style={{width: 8, height: 8, borderRadius: '50%', background: '#f59e0b', animation: 'pulse 1.5s infinite'}}/>
                                <h3 style={{margin: 0, fontSize: 15, fontWeight: 600}}>安装进行中...</h3>
                            </div>
                            <div style={{display: 'flex', flexDirection: 'column', gap: 12}}>
                                {hostLogs.map(log => (
                                    <div key={log.id} style={{border: '1px solid var(--border)', borderRadius: 8, padding: 12}}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8}}>
                                            <span style={{fontWeight: 600, fontSize: 13}}>{log.host_name}</span>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>({log.host_ip})</span>
                                            <span style={{fontSize: 11, color: statusColor(log.status), fontWeight: 500}}>{statusLabel(log.status)}</span>
                                        </div>
                                        {log.error_msg && <div style={{fontSize: 12, color: '#ef4444', marginBottom: 4}}>{log.error_msg}</div>}
                                        <pre style={{margin: 0, fontSize: 11, color: 'var(--text-2)', background: 'var(--surface-2)', padding: 8, borderRadius: 4, maxHeight: 200, overflow: 'auto', whiteSpace: 'pre-wrap', wordBreak: 'break-all'}}>{log.output || '等待中...'}</pre>
                                    </div>
                                ))}
                            </div>
                        </div>
                    ) : (
                        <div style={{display: 'flex', gap: 20}}>
                            {/* 左侧：Yum源配置 */}
                            <div style={{flex: 1, minWidth: 0}}>
                                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 12}}>
                                    <h3 style={{fontSize: 14, fontWeight: 600, margin: 0, color: 'var(--text-2)', display: 'flex', alignItems: 'center', gap: 6}}>
                                        <i className="bi bi-gear"/>Yum 源配置
                                    </h3>
                                    <button onClick={() => {setEditingYum(null); setYumForm({name: '', os_version: 'centos7', content: DEFAULT_YUM_CONFIG, enabled: true}); setShowYumForm(true);}} style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11}}>
                                        <i className="bi bi-plus" style={{marginRight: 4}}/>新增
                                    </button>
                                </div>
                                <div style={{display: 'flex', flexDirection: 'column', gap: 6, marginBottom: 12, maxHeight: 216, overflowY: 'auto'}}>
                                    {yumSources.map(src => (
                                        <div key={src.id} onClick={() => handleYumPreset(src.id)} style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '8px 12px', border: '1px solid ' + (selectedYumId === src.id ? 'rgba(59,130,246,0.5)' : 'var(--border)'), borderRadius: 6, cursor: 'pointer', background: selectedYumId === src.id ? 'rgba(59,130,246,0.06)' : 'transparent'}}>
                                            <div>
                                                <span style={{fontSize: 13, fontWeight: 500}}>{src.name}</span>
                                                {src.is_default && <span style={{fontSize: 10, marginLeft: 6, padding: '1px 5px', background: 'var(--surface-2)', borderRadius: 3, color: 'var(--text-3)'}}>默认</span>}
                                                {src.enabled && <span style={{fontSize: 10, marginLeft: 6, padding: '1px 5px', background: 'rgba(16,185,129,0.1)', borderRadius: 3, color: '#10b981', fontWeight: 500}}>可用</span>}
                                                {!src.enabled && <span style={{fontSize: 10, marginLeft: 6, padding: '1px 5px', background: 'rgba(239,68,68,0.1)', borderRadius: 3, color: '#ef4444', fontWeight: 500}}>不可用</span>}
                                            </div>
                                            <div style={{display: 'flex', gap: 4}}>
                                                <button onClick={(e) => {e.stopPropagation(); handleEditYum(src);}} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 12}}><i className="bi bi-pencil"/></button>
                                                {!src.is_default && <button onClick={(e) => {e.stopPropagation(); handleDeleteYum(src.id);}} style={{background: 'none', border: 'none', color: '#ef4444', cursor: 'pointer', fontSize: 12}}><i className="bi bi-trash"/></button>}
                                            </div>
                                        </div>
                                    ))}
                                </div>
                                <textarea value={yumConfig} readOnly style={{width: '100%', height: 170, fontFamily: 'monospace', fontSize: 12, padding: 10, border: '1px solid var(--border)', borderRadius: 6, background: 'var(--surface-2)', color: 'var(--text-1)', resize: 'vertical', cursor: 'default'}}/>
                                <div style={{marginTop: 12, padding: 10, background: 'var(--surface-2)', borderRadius: 6, fontSize: 12, color: 'var(--text-3)'}}>
                                    <div style={{fontWeight: 600, marginBottom: 4}}>安装步骤:</div>
                                    <div>1. 配置【前端定义的 Yum 源】/etc/yum.repos.d/lx_cmdb.repo</div>
                                    <div>2.安装【安装SNMP服务】yum install net-snmp net-snmp-utils -y</div>
                                    <div>3.修改配置【/etc/snmp/snmpd.conf】 添加
                                        rocommunity lx_cmdb / rouser cmdb_v3 到 snmpd.conf</div>
                                    <div>4.启动服务【service/systemctl】根据系统版本启动 snmpd 服务 (CentOS 6: service, 7/8/9: systemctl)</div>
                                </div>
                            </div>

                            {/* 右侧：选择目标 */}
                            <div style={{flex: 1, minWidth: 0}}>
                                {/* Tab 切换 */}
                                <div style={{display: 'flex', gap: 0, marginBottom: 12, borderBottom: '2px solid var(--border)'}}>
                                    <button onClick={() => setTargetTab('hosts')} style={{padding: '8px 16px', background: 'none', border: 'none', borderBottom: targetTab === 'hosts' ? '2px solid #1d4ed8' : '2px solid transparent', cursor: 'pointer', fontSize: 13, fontWeight: targetTab === 'hosts' ? 600 : 400, color: targetTab === 'hosts' ? 'var(--text)' : 'var(--text-2)', marginBottom: -2}}>
                                        <i className="bi bi-pc-display" style={{marginRight: 4}}/>主机 ({selectedHosts.length})
                                    </button>
                                    <button onClick={() => setTargetTab('agents')} style={{padding: '8px 16px', background: 'none', border: 'none', borderBottom: targetTab === 'agents' ? '2px solid #1d4ed8' : '2px solid transparent', cursor: 'pointer', fontSize: 13, fontWeight: targetTab === 'agents' ? 600 : 400, color: targetTab === 'agents' ? 'var(--text)' : 'var(--text-2)', marginBottom: -2}}>
                                        <i className="bi bi-hdd-network" style={{marginRight: 4}}/>Agent ({selectedAgents.length})
                                    </button>
                                </div>

                                {/* 主机选择 */}
                                {targetTab === 'hosts' && (
                                    <>
                                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                                            <div style={{fontSize: 12, color: 'var(--text-3)'}}>已选 {selectedHosts.length}/{hosts.length}</div>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                <input value={hostSearch} onChange={e => setHostSearch(e.target.value)} placeholder="搜索主机..." style={{width: 120, padding: '4px 8px', border: '1px solid var(--border)', borderRadius: 4, fontSize: 11, background: 'var(--surface-2)', color: 'var(--text-1)'}}/>
                                                <button onClick={toggleAllHosts} style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11, whiteSpace: 'nowrap'}}>
                                                    {selectedHosts.length === hosts.length ? '取消全选' : '全选'}
                                                </button>
                                            </div>
                                        </div>
                                        <div style={{maxHeight: 440, overflowY: 'auto', border: '1px solid var(--border)', borderRadius: 8}}>
                                            {hosts.length === 0 ? (
                                                <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>暂无主机</div>
                                            ) : (
                                                hosts.filter(h => !hostSearch || h.name?.toLowerCase().includes(hostSearch.toLowerCase()) || h.ip_address?.toLowerCase().includes(hostSearch.toLowerCase())).map(h => (
                                                    <div key={h.id} onClick={() => toggleHost(h.id)} style={{display: 'flex', alignItems: 'center', gap: 10, padding: '8px 12px', borderBottom: '1px solid var(--border)', cursor: 'pointer', background: selectedHosts.includes(h.id) ? 'rgba(99,102,241,0.06)' : 'transparent'}}>
                                                        <input type="checkbox" checked={selectedHosts.includes(h.id)} readOnly style={{cursor: 'pointer'}}/>
                                                        <div style={{flex: 1, minWidth: 0}}>
                                                            <div style={{fontSize: 13, fontWeight: 500, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>{h.name}</div>
                                                            <div style={{fontSize: 11, color: 'var(--text-3)'}}>{h.ip_address}</div>
                                                        </div>
                                                        <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 3, background: h.status === 'online' ? 'rgba(16,185,129,0.1)' : 'rgba(239,68,68,0.1)', color: h.status === 'online' ? '#10b981' : '#ef4444'}}>{h.status === 'online' ? '在线' : '离线'}</span>
                                                    </div>
                                                ))
                                            )}
                                        </div>
                                    </>
                                )}

                                {/* Agent选择 */}
                                {targetTab === 'agents' && (
                                    <>
                                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                                            <div style={{fontSize: 12, color: 'var(--text-3)'}}>已选 {selectedAgents.length}/{agents.filter(a => a.status === 'online').length} (仅在线)</div>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                <input value={agentSearch} onChange={e => setAgentSearch(e.target.value)} placeholder="搜索Agent..." style={{width: 120, padding: '4px 8px', border: '1px solid var(--border)', borderRadius: 4, fontSize: 11, background: 'var(--surface-2)', color: 'var(--text-1)'}}/>
                                                <button onClick={toggleAllAgents} style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11, whiteSpace: 'nowrap'}}>
                                                    {selectedAgents.length === agents.filter(a => a.status === 'online').length ? '取消全选' : '全选'}
                                                </button>
                                            </div>
                                        </div>
                                        <div style={{maxHeight: 440, overflowY: 'auto', border: '1px solid var(--border)', borderRadius: 8}}>
                                            {agents.length === 0 ? (
                                                <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>暂无Agent</div>
                                            ) : (
                                                agents.filter(a => !agentSearch || a.hostname?.toLowerCase().includes(agentSearch.toLowerCase()) || a.ip?.toLowerCase().includes(agentSearch.toLowerCase())).map(a => (
                                                    <div key={a.id} onClick={() => a.status === 'online' && toggleAgent(a.id)} style={{display: 'flex', alignItems: 'center', gap: 10, padding: '8px 12px', borderBottom: '1px solid var(--border)', cursor: a.status === 'online' ? 'pointer' : 'not-allowed', background: selectedAgents.includes(a.id) ? 'rgba(99,102,241,0.06)' : 'transparent', opacity: a.status === 'online' ? 1 : 0.5}}>
                                                        <input type="checkbox" checked={selectedAgents.includes(a.id)} disabled={a.status !== 'online'} readOnly style={{cursor: a.status === 'online' ? 'pointer' : 'not-allowed'}}/>
                                                        <div style={{flex: 1, minWidth: 0}}>
                                                            <div style={{fontSize: 13, fontWeight: 500, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>{a.hostname}</div>
                                                            <div style={{fontSize: 11, color: 'var(--text-3)'}}>{a.ip} · {a.os} {a.arch}</div>
                                                        </div>
                                                        <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 3, background: a.status === 'online' ? 'rgba(16,185,129,0.1)' : 'rgba(239,68,68,0.1)', color: a.status === 'online' ? '#10b981' : '#ef4444'}}>{a.status === 'online' ? '在线' : '离线'}</span>
                                                    </div>
                                                ))
                                            )}
                                        </div>
                                    </>
                                )}

                                <button onClick={handleInstall} disabled={selectedHosts.length === 0 && selectedAgents.length === 0} style={{width: '100%', marginTop: 12, padding: '10px 0', background: 'transparent', color: (selectedHosts.length === 0 && selectedAgents.length === 0) ? 'var(--text-3)' : 'var(--text-1)', border: '1px solid var(--border)', borderRadius: 6, cursor: (selectedHosts.length === 0 && selectedAgents.length === 0) ? 'not-allowed' : 'pointer', fontSize: 13, fontWeight: 600}}>
                                    <i className="bi bi-download" style={{marginRight: 6}}/>开始安装 ({selectedHosts.length + selectedAgents.length} 台)
                                </button>
                            </div>
                        </div>
                    )}
                </div>
            </div>

            {showYumForm && (
                <div style={{position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.4)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}} onClick={() => setShowYumForm(false)}>
                    <div style={{background: 'var(--surface)', borderRadius: 12, padding: 20, width: 500, maxHeight: '80vh', overflow: 'auto'}} onClick={e => e.stopPropagation()}>
                        <h3 style={{margin: '0 0 16px', fontSize: 15, fontWeight: 600}}>{editingYum ? '编辑' : '新增'} Yum 源</h3>
                        <div style={{marginBottom: 12}}>
                            <label style={{fontSize: 12, color: 'var(--text-3)', display: 'block', marginBottom: 4}}>名称</label>
                            <input value={yumForm.name} onChange={e => setYumForm({...yumForm, name: e.target.value})} style={{width: '100%', padding: '8px 10px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text-1)'}}/>
                        </div>
                        <div style={{marginBottom: 12}}>
                            <label style={{fontSize: 12, color: 'var(--text-3)', display: 'block', marginBottom: 4}}>OS 版本</label>
                            <div style={{display: 'flex', gap: 6, marginBottom: 6}}>
                                {[
                                    {id: 'centos6', label: 'CentOS 6', base: 'http://mirrors.aliyun.com/centos/6/os/x86_64/'},
                                    {id: 'centos7', label: 'CentOS 7', base: 'http://mirrors.aliyun.com/centos/7/os/x86_64/'},
                                    {id: 'centos8', label: 'CentOS 8', base: 'http://mirrors.aliyun.com/centos/8/BaseOS/x86_64/'},
                                ].map(v => (
                                    <button key={v.id} onClick={() => setYumForm({...yumForm, os_version: v.id, content: `[lx_cmdb]\nname=lx_cmdb\nbaseurl=${v.base}\nenabled=1\ngpgcheck=0`})} style={{padding: '5px 12px', background: yumForm.os_version === v.id ? 'var(--accent)' : 'transparent', color: yumForm.os_version === v.id ? '#fff' : 'var(--text-2)', border: '1px solid ' + (yumForm.os_version === v.id ? 'var(--accent)' : 'var(--border)'), borderRadius: 5, cursor: 'pointer', fontSize: 12}}>
                                        {v.label}
                                    </button>
                                ))}
                            </div>
                            <input value={yumForm.os_version} onChange={e => setYumForm({...yumForm, os_version: e.target.value})} placeholder="如 centos6.9、rhel7 等自定义版本" style={{width: '100%', padding: '8px 10px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text-1)'}}/>
                        </div>
                        <div style={{marginBottom: 16}}>
                            <label style={{fontSize: 12, color: 'var(--text-3)', display: 'block', marginBottom: 4}}>Yum 配置内容</label>
                            <textarea value={yumForm.content} onChange={e => setYumForm({...yumForm, content: e.target.value})} style={{width: '100%', height: 120, fontFamily: 'monospace', fontSize: 12, padding: 10, border: '1px solid var(--border)', borderRadius: 6, background: 'var(--surface-2)', color: 'var(--text-1)', resize: 'vertical'}}/>
                        </div>
                        <div style={{marginBottom: 16, display: 'flex', alignItems: 'center', gap: 10}}>
                            <label style={{fontSize: 12, color: 'var(--text-3)'}}>是否可用</label>
                            <div onClick={() => setYumForm({...yumForm, enabled: !yumForm.enabled})} style={{width: 36, height: 20, borderRadius: 10, background: yumForm.enabled ? '#10b981' : 'var(--border)', cursor: 'pointer', position: 'relative', transition: 'background 0.2s'}}>
                                <div style={{width: 16, height: 16, borderRadius: '50%', background: '#fff', position: 'absolute', top: 2, left: yumForm.enabled ? 18 : 2, transition: 'left 0.2s', boxShadow: '0 1px 3px rgba(0,0,0,0.2)'}}/>
                            </div>
                            <span style={{fontSize: 12, color: yumForm.enabled ? '#10b981' : 'var(--text-3)', fontWeight: 500}}>{yumForm.enabled ? '可用' : '不可用'}</span>
                        </div>
                        <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8}}>
                            <button onClick={() => setShowYumForm(false)} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13}}>取消</button>
                            <button onClick={handleSaveYum} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}>保存</button>
                        </div>
                    </div>
                </div>
            )}

            <style>{`@keyframes pulse { 0%, 100% { opacity: 1; } 50% { opacity: 0.4; } }`}</style>
        </div>
    );
}
