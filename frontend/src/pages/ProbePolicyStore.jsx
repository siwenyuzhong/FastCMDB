import React, {useState, useEffect} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import {getStoredAuthToken} from '../api';

const EMPTY_SSH_PYTHON = {
    name: '',
    description: '',
    probe_type: 'ssh_python',
    script: `#!/usr/bin/env python3
# 后端通过Go远程连接执行此脚本，脚本只需编写业务逻辑
# 输入：通过环境变量传入 TARGET_HOST, TARGET_PORT, TARGET_USER
# 输出：直接 print 结果即可，映射规则会根据 key 匹配获取值

import os
import subprocess
import json

def run_cmd(cmd):
    try:
        return subprocess.getoutput(cmd).strip()
    except:
        return ""

def main():
    # 输出 JSON 格式，key 与"主机监控字段"中的字段名对应
    result = {
        "hostname": run_cmd("hostname"),
        "os_version": run_cmd("cat /etc/os-release | grep PRETTY_NAME | cut -d'\"' -f2"),
        "kernel": run_cmd("uname -r"),
        "cpu_cores": run_cmd("nproc"),
        "cpu_load": run_cmd("cat /proc/loadavg"),
        "memory": run_cmd("free -h | awk '/^Mem:/{print $2,$3,$4,$7}'"),
        "disk": run_cmd("df -h / | awk 'NR==2{print $2,$3,$4,$5}'"),
        "uptime": run_cmd("uptime -p"),
    }
    # 直接打印 JSON，映射规则会按 key 提取值
    print(json.dumps(result))

if __name__ == "__main__":
    main()
`,
};

const EMPTY_SSH_SHELL = {
    name: '',
    description: '',
    probe_type: 'ssh_shell',
    script: `#!/bin/bash
# 后端通过Go远程连接执行此脚本，脚本只需编写业务逻辑
# 输入：通过环境变量传入 TARGET_HOST, TARGET_PORT, TARGET_USER
# 输出格式：echo "key" = 值，映射规则会根据 key 匹配获取值

echo "hostname" = $(hostname)
echo "os_version" = $(cat /etc/os-release | grep PRETTY_NAME | cut -d'"' -f2)
echo "kernel" = $(uname -r)
echo "cpu_cores" = $(nproc)
echo "cpu_load" = $(cat /proc/loadavg)
echo "memory" = $(free -h | awk '/^Mem:/{print $2,$3,$4,$7}')
echo "disk" = $(df -h / | awk 'NR==2{print $2,$3,$4,$5}')
echo "uptime" = $(uptime -p)
`,
};

const EMPTY_SNMP = {
    name: '',
    description: '',
    probe_type: 'snmp',
    os_type: 'linux',
    oids: [],
};

export default function ProbePolicyStore() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();

    const [policies, setPolicies] = useState([]);
    const [presets, setPresets] = useState([]);
    const [loading, setLoading] = useState(true);
    const [showForm, setShowForm] = useState(false);
    const [editingPolicy, setEditingPolicy] = useState(null);
    const [form, setForm] = useState({...EMPTY_SSH_PYTHON});
    const [saving, setSaving] = useState(false);
    const [viewingPreset, setViewingPreset] = useState(null);
    const [cloningPreset, setCloningPreset] = useState(null);
    const [selectedOids, setSelectedOids] = useState([]);
    const [expandedSsh, setExpandedSsh] = useState(true);
    const [expandedSnmp, setExpandedSnmp] = useState(true);
    const [showCustomOidForm, setShowCustomOidForm] = useState(false);
    const [customOidForm, setCustomOidForm] = useState({oid: '', name: '', description: '', os_type: 'linux'});
    const [customOids, setCustomOids] = useState([]);

    const authHeaders = () => { const t = getStoredAuthToken(); return t ? {Authorization: `Bearer ${t}`} : {}; };

    useEffect(() => { fetchPolicies(); fetchPresets(); fetchCustomOids(); }, []);

    const fetchPolicies = async () => {
        setLoading(true);
        try {
            const r = await fetch('/api/surveillance/sys-probe-policies?preset=false', {headers: authHeaders()});
            const d = await r.json();
            setPolicies(d.items || []);
        } catch (e) { console.error(e); }
        finally { setLoading(false); }
    };

    const fetchPresets = async () => {
        try {
            const r = await fetch('/api/surveillance/sys-probe-policies/presets', {headers: authHeaders()});
            const d = await r.json();
            setPresets(d.items || []);
        } catch (e) { console.error(e); }
    };

    const fetchCustomOids = async () => {
        try {
            const r = await fetch('/api/surveillance/sys-probe-custom-oids', {headers: authHeaders()});
            const d = await r.json();
            setCustomOids(d.items || []);
        } catch (e) { console.error(e); }
    };

    const handleCreate = () => {
        setEditingPolicy(null);
        setCloningPreset(null);
        setForm({...EMPTY_SSH_PYTHON});
        setSelectedOids([]);
        setShowForm(true);
    };

    const handleClonePreset = (preset) => {
        setCloningPreset(preset);
        const mergedOids = getMergedOids(preset.os_type || 'linux');
        setSelectedOids([]);
        setForm({
            name: preset.name + ' (副本)',
            description: preset.description || '',
            probe_type: preset.probe_type || 'snmp',
            script: preset.script || '',
            os_type: preset.os_type || 'linux',
            oids: mergedOids,
        });
        setShowForm(true);
    };

    const toggleOid = (oid) => {
        setSelectedOids(prev => 
            prev.includes(oid) ? prev.filter(o => o !== oid) : [...prev, oid]
        );
    };

    const handleEdit = (policy) => {
        setEditingPolicy(policy);
        setCloningPreset(null);
        if (policy.probe_type === 'ssh_python' || policy.probe_type === 'ssh_shell' || policy.probe_type === 'ssh') {
            setForm({
                name: policy.name,
                description: policy.description || '',
                probe_type: policy.probe_type === 'ssh' ? 'ssh_shell' : policy.probe_type,
                script: policy.script || '',
            });
            setSelectedOids([]);
        } else {
            const mergedOids = getMergedOids(policy.os_type || 'linux');
            // Add policy OIDs that might not be in mergedOids (custom templates)
            const policyOids = (policy.oids || []).map(o => ({...o, isPreset: false}));
            const allOids = [...mergedOids];
            policyOids.forEach(po => {
                if (!allOids.some(o => o.oid === po.oid)) {
                    allOids.push(po);
                }
            });
            setForm({
                name: policy.name,
                description: policy.description || '',
                probe_type: 'snmp',
                os_type: policy.os_type || 'linux',
                oids: allOids,
            });
            // Restore saved OIDs
            const savedOids = (policy.oids && policy.oids.length > 0) ? policy.oids.map(o => o.oid) : [];
            setSelectedOids(savedOids);
        }
        setShowForm(true);
    };

    const handleDelete = async (id) => {
        if (!window.confirm('确定要删除此策略吗？')) return;
        try {
            await fetch(`/api/surveillance/sys-probe-policies/${id}`, {method: 'DELETE', headers: authHeaders()});
            fetchPolicies();
        } catch (e) { alert('删除失败'); }
    };

    const handleSave = async () => {
        if (!form.name) { alert('请输入策略名称'); return; }
        setSaving(true);
        try {
            const body = {
                name: form.name,
                description: form.description,
                probe_type: form.probe_type,
            };
            if (form.probe_type === 'ssh' || form.probe_type === 'ssh_python' || form.probe_type === 'ssh_shell') {
                body.script = form.script;
            } else {
                body.os_type = form.os_type;
                body.oids = selectedOids.length > 0 ? (form.oids || []).filter(o => selectedOids.includes(o.oid)).map(({isPreset, ...rest}) => rest) : [];
            }
            const url = editingPolicy
                ? `/api/surveillance/sys-probe-policies/${editingPolicy.id}`
                : '/api/surveillance/sys-probe-policies';
            const method = editingPolicy ? 'PUT' : 'POST';
            const r = await fetch(url, {
                method,
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify(body),
            });
            if (r.ok) {
                setShowForm(false);
                setEditingPolicy(null);
                setCloningPreset(null);
                fetchPolicies();
            } else {
                const err = await r.json();
                alert(err.error || '保存失败');
            }
        } catch (e) { alert('保存失败'); }
        finally { setSaving(false); }
    };

    const addOid = () => {
        setForm({...form, oids: [...form.oids, {oid: '', name: '', description: ''}]});
    };

    const updateOid = (index, field, value) => {
        const newOids = [...form.oids];
        newOids[index] = {...newOids[index], [field]: value};
        setForm({...form, oids: newOids});
    };

    const removeOid = (index) => {
        setForm({...form, oids: form.oids.filter((_, i) => i !== index)});
    };

    const addCustomOid = async () => {
        if (!customOidForm.oid || !customOidForm.name) { alert('请填写OID和名称'); return; }
        try {
            const r = await fetch('/api/surveillance/sys-probe-custom-oids', {
                method: 'POST',
                headers: {...authHeaders(), 'Content-Type': 'application/json'},
                body: JSON.stringify(customOidForm),
            });
            if (r.ok) {
                await fetchCustomOids();
                setCustomOidForm({oid: '', name: '', description: '', os_type: form.os_type || 'linux'});
                setShowCustomOidForm(false);
            } else {
                alert('保存失败');
            }
        } catch (e) { alert('保存失败'); }
    };

    const removeCustomOid = async (id) => {
        if (!window.confirm('确定删除此自定义OID？')) return;
        try {
            await fetch(`/api/surveillance/sys-probe-custom-oids/${id}`, {method: 'DELETE', headers: authHeaders()});
            await fetchCustomOids();
        } catch (e) { alert('删除失败'); }
    };

    const sshPolicies = policies.filter(p => p.probe_type === 'ssh' || p.probe_type === 'ssh_shell' || p.probe_type === 'ssh_python');
    const snmpPolicies = policies.filter(p => p.probe_type === 'snmp');
    const linuxPresets = presets.filter(p => p.os_type === 'linux');
    const windowsPresets = presets.filter(p => p.os_type === 'windows');

    // 合并系统内置OID和自定义OID
    const getMergedOids = (osType) => {
        const presetOids = (presets.find(p => p.os_type === osType)?.oids || []).map(o => ({...o, isPreset: true}));
        const customOidsForOs = customOids.filter(c => c.os_type === osType).map(c => ({
            oid: c.oid,
            name: c.name,
            description: c.description,
            os_type: c.os_type,
            isPreset: false,
            id: c.id
        }));
        return [...presetOids, ...customOidsForOs];
    };

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar title="策略管理" subtitle="管理探测策略配置" brandIcon="bi bi-list-check" onNavigate={navigate} theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}/>
            <div className="app-content" style={{padding: '46px 24px 12px 24px', overflow: 'auto', marginLeft: 6, background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12}}>
                <div style={{background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: '16px 20px'}}>
                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16, position: 'sticky', top: 0, zIndex: 10, background: 'var(--surface)', padding: '12px 0', margin: '0 -20px 16px', paddingLeft: 20, paddingRight: 20}}>
                    <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                        <button onClick={() => navigate('/probe-policy')} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 18}}>
                            <i className="bi bi-arrow-left"/>
                        </button>
                        <h2 style={{margin: 0, fontSize: 18, fontWeight: 600}}>策略商店</h2>
                    </div>
                    <div style={{display: 'flex', gap: 8}}>
                        <button onClick={() => navigate('/snmp-install')} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}>
                            <i className="bi bi-hdd-network" style={{marginRight: 6}}/>SNMP安装
                        </button>
                        <button onClick={handleCreate} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}>
                            <i className="bi bi-plus-circle" style={{marginRight: 6}}/>新建模版
                        </button>
                        <button onClick={() => setShowCustomOidForm(true)} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, fontWeight: 500}}>
                            <i className="bi bi-plus-circle" style={{marginRight: 6}}/>新建OIDs
                        </button>
                    </div>
                </div>

                {loading ? (
                    <div style={{textAlign: 'center', padding: 60, color: 'var(--text-3)'}}>加载中...</div>
                ) : (
                    <div style={{display: 'flex', gap: 20}}>
                        {/* 左侧：系统预置模版 */}
                        <div style={{flex: 1, minWidth: 0, background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: '16px 20px', maxHeight: 'calc(100vh - 160px)', overflowY: 'auto'}}>
                            <h3 style={{fontSize: 14, fontWeight: 600, margin: '0 0 12px', color: 'var(--text-2)', display: 'flex', alignItems: 'center', gap: 6}}>
                                <i className="bi bi-box-seam" style={{color: 'var(--accent)'}}/>系统预置模版 ({presets.length})
                            </h3>
                            {presets.length === 0 ? (
                                <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)', background: 'var(--surface-2)', borderRadius: 8, border: '1px dashed var(--border)'}}>
                                    <i className="bi bi-inbox" style={{fontSize: 32, display: 'block', marginBottom: 8}}/>
                                    暂无预置模版
                                </div>
                            ) : (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                                    {presets.map(p => (
                                        <div key={p.id} style={{padding: '12px 14px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 8}}>
                                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 4}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <span style={{fontWeight: 600, fontSize: 12}}>{p.name}</span>
                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 3, background: p.os_type === 'windows' ? 'rgba(59, 130, 246, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: p.os_type === 'windows' ? '#3b82f6' : '#22c55e'}}>{p.os_type === 'windows' ? 'Windows' : 'Linux'}</span>
                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 3, background: 'rgba(245, 158, 11, 0.1)', color: '#f59e0b'}}>预置</span>
                                                </div>
                                                <div style={{display: 'flex', gap: 6}}>
                                                    <button onClick={() => handleClonePreset(p)} style={{padding: '3px 8px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 10}}>
                                                        <i className="bi bi-plus"/> 使用
                                                    </button>
                                                    <button onClick={() => setViewingPreset(p)} style={{padding: '3px 8px', background: 'none', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 10, color: 'var(--text-2)'}}>
                                                        <i className="bi bi-eye"/> 查看
                                                    </button>
                                                </div>
                                            </div>
                                            <div style={{fontSize: 11, color: 'var(--text-3)'}}>{p.description}</div>
                                            <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 2}}>{(p.oids || []).length} 个OID</div>
                                        </div>
                                    ))}
                                </div>
                            )}
                        </div>

                        {/* 右侧：用户创建的模版 */}
                        <div style={{flex: 1, minWidth: 0, background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 12, padding: '16px 20px', maxHeight: 'calc(100vh - 160px)', overflowY: 'auto'}}>
                            {policies.length === 0 && presets.length === 0 && (
                                <div style={{textAlign: 'center', padding: 60, color: 'var(--text-3)'}}>
                                    <i className="bi bi-inbox" style={{fontSize: 48, display: 'block', marginBottom: 12}}/>
                                    暂无模版，点击上方按钮创建
                                </div>
                            )}

                            {/* SSH 探测模版 */}
                            <div style={{marginBottom: 20}}>
                                <div onClick={(e) => {e.stopPropagation(); setExpandedSsh(!expandedSsh);}} style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', cursor: 'pointer', padding: '8px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 8}}>
                                    <h3 style={{fontSize: 14, fontWeight: 600, margin: 0, color: 'var(--text-2)', display: 'flex', alignItems: 'center', gap: 6}}>
                                        <i className="bi bi-terminal" style={{color: 'var(--green)'}}/>SSH 探测模版 ({sshPolicies.length})
                                    </h3>
                                    <i className={`bi bi-chevron-${expandedSsh ? 'up' : 'down'}`} style={{fontSize: 12, color: 'var(--text-3)', transition: 'transform 0.2s'}}/>
                                </div>
                                <div style={{marginTop: 8, display: 'flex', flexDirection: 'column', gap: 8, maxHeight: expandedSsh ? '2000px' : '0', overflow: 'hidden', transition: 'max-height 0.3s ease', opacity: expandedSsh ? 1 : 0}}>
                                    {sshPolicies.length === 0 ? (
                                        <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)', fontSize: 11}}>暂无SSH模版</div>
                                    ) : sshPolicies.map(p => (
                                        <div key={p.id} style={{padding: '12px 14px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 8, display: 'flex', alignItems: 'center', justifyContent: 'space-between'}}>
                                            <div style={{flex: 1, minWidth: 0}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 4}}>
                                                    <span style={{fontWeight: 600, fontSize: 12}}>{p.name}</span>
                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 3, background: p.probe_type === 'ssh_python' ? 'rgba(245, 158, 11, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: p.probe_type === 'ssh_python' ? 'rgb(245, 158, 11)' : '#22c55e'}}>{p.probe_type === 'ssh_python' ? 'SSH · Python' : 'SSH · Shell'}</span>
                                                </div>
                                                <div style={{fontSize: 11, color: 'var(--text-3)'}}>{p.description || '自定义脚本探测'}</div>
                                                <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 2}}>
                                                    脚本 {Math.round((p.script || '').length / 1024 * 10) / 10}KB · {new Date(p.created_at).toLocaleDateString('zh-CN')}
                                                </div>
                                            </div>
                                            <div style={{display: 'flex', gap: 6}}>
                                                <button onClick={() => handleEdit(p)} style={{padding: '4px 10px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11, color: 'var(--text-2)'}}>
                                                    <i className="bi bi-pencil"/> 编辑
                                                </button>
                                                <button onClick={() => handleDelete(p.id)} style={{padding: '4px 10px', background: 'none', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11, color: 'var(--red)'}}>
                                                    <i className="bi bi-trash"/> 删除
                                                </button>
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            </div>

                            {/* SNMP 探测模版 */}
                            <div>
                                <div onClick={(e) => {e.stopPropagation(); setExpandedSnmp(!expandedSnmp);}} style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', cursor: 'pointer', padding: '8px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 8}}>
                                    <h3 style={{fontSize: 14, fontWeight: 600, margin: 0, color: 'var(--text-2)', display: 'flex', alignItems: 'center', gap: 6}}>
                                        <i className="bi bi-hdd-network" style={{color: 'var(--accent)'}}/>SNMP 探测模版 ({snmpPolicies.length})
                                    </h3>
                                    <i className={`bi bi-chevron-${expandedSnmp ? 'up' : 'down'}`} style={{fontSize: 12, color: 'var(--text-3)', transition: 'transform 0.2s'}}/>
                                </div>
                                <div style={{marginTop: 8, display: 'flex', flexDirection: 'column', gap: 8, maxHeight: expandedSnmp ? '2000px' : '0', overflow: 'hidden', transition: 'max-height 0.3s ease', opacity: expandedSnmp ? 1 : 0}}>
                                    {snmpPolicies.length === 0 ? (
                                        <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)', fontSize: 11}}>暂无SNMP模版</div>
                                    ) : snmpPolicies.map(p => (
                                        <div key={p.id} style={{padding: '12px 14px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 8, display: 'flex', alignItems: 'center', justifyContent: 'space-between'}}>
                                            <div style={{flex: 1, minWidth: 0}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 4}}>
                                                    <span style={{fontWeight: 600, fontSize: 12}}>{p.name}</span>
                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 3, background: p.os_type === 'windows' ? 'rgba(59, 130, 246, 0.1)' : 'rgba(34, 197, 94, 0.1)', color: p.os_type === 'windows' ? 'rgb(59, 130, 246)' : '#22c55e'}}>SNMP · {p.os_type === 'windows' ? 'Windows' : 'Linux'}</span>
                                                </div>
                                                <div style={{fontSize: 11, color: 'var(--text-3)'}}>{p.description || '自定义OID探测'}</div>
                                                <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 2}}>
                                                    {(p.oids || []).length} 个OID · {new Date(p.created_at).toLocaleDateString('zh-CN')}
                                                </div>
                                            </div>
                                            <div style={{display: 'flex', gap: 6}}>
                                                <button onClick={() => handleEdit(p)} style={{padding: '4px 10px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11, color: 'var(--text-2)'}}>
                                                    <i className="bi bi-pencil"/> 编辑
                                                </button>
                                                <button onClick={() => handleDelete(p.id)} style={{padding: '4px 10px', background: 'none', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11, color: 'var(--red)'}}>
                                                    <i className="bi bi-trash"/> 删除
                                                </button>
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            </div>
                        </div>
                    </div>
                )}
                </div>
            </div>

            {showForm && (
                <div style={{position: 'fixed', top: 0, right: 0, bottom: 0, left: 0, zIndex: 1000, display: 'flex', overflow: 'hidden'}}>
                    <div onClick={() => setShowForm(false)} style={{flex: 1, background: 'rgba(0,0,0,0.3)'}}/>
                    <div style={{width: 700, background: 'var(--surface)', borderLeft: '1px solid var(--border)', display: 'flex', flexDirection: 'column', boxShadow: '-4px 0 20px rgba(0,0,0,0.15)', overflow: 'hidden'}}>
                        <div style={{padding: '16px 20px', borderBottom: '1px solid var(--border)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexShrink: 0}}>
                            <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}>{editingPolicy ? '编辑策略' : '新建模版'}</h3>
                            <button onClick={() => setShowForm(false)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 16}}><i className="bi bi-x-lg"/></button>
                        </div>
                        <div style={{flex: 1, overflowY: 'auto', padding: 20}}>
                            <div style={{marginBottom: 14}}>
                                <label style={{display: 'block', fontSize: 12, color: 'var(--text-2)', marginBottom: 4}}>策略名称 *</label>
                                <input type="text" value={form.name} onChange={e => setForm({...form, name: e.target.value})} placeholder="如：Linux系统信息采集" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                            </div>
                            <div style={{marginBottom: 14}}>
                                <label style={{display: 'block', fontSize: 12, color: 'var(--text-2)', marginBottom: 4}}>描述</label>
                                <input type="text" value={form.description} onChange={e => setForm({...form, description: e.target.value})} placeholder="策略用途描述" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 13, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                            </div>
                            <div style={{marginBottom: 14}}>
                                <label style={{display: 'block', fontSize: 12, color: 'var(--text-2)', marginBottom: 4}}>探测类型</label>
                                <div style={{display: 'flex', gap: 10, flexWrap: 'wrap'}}>
                                    {!cloningPreset && (
                                        <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: form.probe_type === 'ssh_python' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: form.probe_type === 'ssh_python' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: 'var(--surface-2)', fontSize: 12}}>
                                            <input type="radio" name="probe_type" value="ssh_python" checked={form.probe_type === 'ssh_python'} onChange={() => setForm({...form, probe_type: 'ssh_python', script: EMPTY_SSH_PYTHON.script})} style={{display: 'none'}}/>
                                            <i className="bi bi-terminal" style={{color: form.probe_type === 'ssh_python' ? 'var(--green)' : 'var(--text-3)'}}/>
                                            SSH (Python脚本)
                                        </label>
                                    )}
                                    {!cloningPreset && (
                                        <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: form.probe_type === 'ssh_shell' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: form.probe_type === 'ssh_shell' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: 'var(--surface-2)', fontSize: 12}}>
                                            <input type="radio" name="probe_type" value="ssh_shell" checked={form.probe_type === 'ssh_shell'} onChange={() => setForm({...form, probe_type: 'ssh_shell', script: EMPTY_SSH_SHELL.script})} style={{display: 'none'}}/>
                                            <i className="bi bi-terminal" style={{color: form.probe_type === 'ssh_shell' ? 'var(--green)' : 'var(--text-3)'}}/>
                                            SSH (Shell脚本)
                                        </label>
                                    )}
                                    <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: form.probe_type === 'snmp' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: form.probe_type === 'snmp' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: 'var(--surface-2)', fontSize: 12}}>
                                        <input type="radio" name="probe_type" value="snmp" checked={form.probe_type === 'snmp'} onChange={() => setForm({...form, probe_type: 'snmp', oids: form.oids && form.oids.length > 0 ? form.oids : EMPTY_SNMP.oids})} style={{display: 'none'}}/>
                                        <i className="bi bi-hdd-network" style={{color: form.probe_type === 'snmp' ? 'var(--green)' : 'var(--text-3)'}}/>
                                        SNMP (OID探测)
                                    </label>
                                </div>
                            </div>

                            {(form.probe_type === 'ssh_python' || form.probe_type === 'ssh_shell') ? (
                                <div style={{marginBottom: 14}}>
                                    <label style={{display: 'block', fontSize: 12, color: 'var(--text-2)', marginBottom: 4}}>
                                        {form.probe_type === 'ssh_python' ? 'Python' : 'Shell'} 探测脚本
                                        <span style={{fontSize: 10, color: 'var(--text-3)', marginLeft: 8}}>后端通过Go远程连接执行，脚本只需编写业务逻辑</span>
                                    </label>
                                    <textarea value={form.script || ''} onChange={e => setForm({...form, script: e.target.value})} style={{width: '100%', minHeight: 360, padding: '12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, fontFamily: 'monospace', lineHeight: 1.6, background: '#1e1e1e', color: '#d4d4d4', outline: 'none', resize: 'vertical', tabSize: 4}} spellCheck="false"/>
                                </div>
                            ) : (
                                <>
                                    <div style={{marginBottom: 14}}>
                                        <label style={{display: 'block', fontSize: 12, color: 'var(--text-2)', marginBottom: 4}}>操作系统类型</label>
                                        <div style={{display: 'flex', gap: 10}}>
                                            <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: form.os_type === 'linux' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: form.os_type === 'linux' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: form.os_type === 'linux' ? 'rgba(34,197,94,0.1)' : 'var(--surface-2)', fontSize: 12}}>
                                                <input type="radio" name="os_type" value="linux" checked={form.os_type === 'linux'} onChange={() => setForm({...form, os_type: 'linux', oids: getMergedOids('linux')})} style={{display: 'none'}}/>
                                                <i className="bi bi-terminal" style={{color: form.os_type === 'linux' ? 'var(--green)' : 'var(--text-3)'}}/>
                                                Linux
                                            </label>
                                            <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: form.os_type === 'windows' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: form.os_type === 'windows' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: form.os_type === 'windows' ? 'rgba(37,99,235,0.1)' : 'var(--surface-2)', fontSize: 12}}>
                                                <input type="radio" name="os_type" value="windows" checked={form.os_type === 'windows'} onChange={() => setForm({...form, os_type: 'windows', oids: getMergedOids('windows')})} style={{display: 'none'}}/>
                                                <i className="bi bi-microsoft" style={{color: form.os_type === 'windows' ? '#2563eb' : 'var(--text-3)'}}/>
                                                Windows
                                            </label>
                                        </div>
                                    </div>
                                    <div style={{marginBottom: 14}}>
                                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8, position: 'sticky', top: 0, background: 'var(--surface)', zIndex: 1, padding: '4px 0'}}>
                                            <label style={{fontSize: 12, color: 'var(--text-2)'}}>
                                                OID列表 ({selectedOids.length}/{getMergedOids(form.os_type).length})
                                            </label>
                                            <div style={{display: 'flex', gap: 6}}>
                                                <button onClick={() => {
                                                    const allOids = getMergedOids(form.os_type).map(o => o.oid);
                                                    setSelectedOids(selectedOids.length === allOids.length ? [] : allOids);
                                                }} style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11}}>
                                                    {selectedOids.length === getMergedOids(form.os_type).length ? '取消全选' : '全选'}
                                                </button>
                                                <button onClick={() => {setCustomOidForm({...customOidForm, os_type: form.os_type || 'linux'}); setShowCustomOidForm(true);}} style={{padding: '4px 10px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 11}}>
                                                    <i className="bi bi-plus" style={{marginRight: 4}}/>添加OID
                                                </button>
                                            </div>
                                        </div>
                                        {getMergedOids(form.os_type).length === 0 ? (
                                            <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)', fontSize: 11}}>暂无OID，请选择OS类型或添加自定义OID</div>
                                        ) : (
                                            <div style={{display: 'flex', flexDirection: 'column', gap: 4, maxHeight: 300, overflowY: 'auto', padding: '8px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6}}>
                                                {getMergedOids(form.os_type).map((item, idx) => (
                                                    <div key={idx} style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 8px', fontSize: 11, background: selectedOids.includes(item.oid) ? 'rgba(var(--accent-rgb,99,102,241),0.1)' : 'transparent', borderRadius: 4, borderBottom: idx < getMergedOids(form.os_type).length - 1 ? '1px solid var(--border)' : 'none'}}>
                                                        <input type="checkbox" checked={selectedOids.includes(item.oid)} onChange={() => toggleOid(item.oid)} style={{accentColor: 'var(--accent)'}}/>
                                                        <code style={{fontFamily: 'monospace', fontSize: 10, color: 'var(--accent)', background: 'rgba(var(--accent-rgb,99,102,241),0.1)', padding: '1px 4px', borderRadius: 2}}>{item.oid}</code>
                                                        <span style={{fontWeight: 500}}>{item.name}</span>
                                                        <span style={{fontSize: 10, color: 'var(--text-3)', flex: 1}}>{item.description}</span>
                                                        {!item.isPreset && <span style={{fontSize: 9, padding: '1px 4px', borderRadius: 2, background: '#fef3c7', color: '#d97706'}}>自定义</span>}
                                                        {!item.isPreset && <button onClick={() => removeCustomOid(item.id)} style={{background: 'none', border: 'none', color: 'var(--red)', cursor: 'pointer', fontSize: 12}}><i className="bi bi-trash"/></button>}
                                                    </div>
                                                ))}
                                            </div>
                                        )}
                                    </div>
                                </>
                            )}
                        </div>
                        <div style={{padding: '14px 20px', borderTop: '1px solid var(--border)', display: 'flex', justifyContent: 'flex-end', gap: 10, flexShrink: 0}}>
                            <button onClick={() => {setShowForm(false); setCloningPreset(null);}} style={{padding: '8px 16px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, color: 'var(--text)'}}>取消</button>
                            <button onClick={handleSave} disabled={saving || !form.name} style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: form.name ? 'pointer' : 'not-allowed', fontSize: 13}}>
                                <i className="bi bi-check-lg"/> {saving ? '保存中...' : '保存'}
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {viewingPreset && (
                <div style={{position: 'fixed', top: 0, right: 0, bottom: 0, left: 0, zIndex: 1000, display: 'flex', overflow: 'hidden'}}>
                    <div onClick={() => setViewingPreset(null)} style={{flex: 1, background: 'rgba(0,0,0,0.3)'}}/>
                    <div style={{width: 600, background: 'var(--surface)', borderLeft: '1px solid var(--border)', display: 'flex', flexDirection: 'column', boxShadow: '-4px 0 20px rgba(0,0,0,0.15)', overflow: 'hidden'}}>
                        <div style={{padding: '16px 20px', borderBottom: '1px solid var(--border)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexShrink: 0}}>
                            <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}>{viewingPreset.name}</h3>
                            <button onClick={() => setViewingPreset(null)} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 16}}><i className="bi bi-x-lg"/></button>
                        </div>
                        <div style={{flex: 1, overflowY: 'auto', padding: 20}}>
                            <div style={{marginBottom: 16}}>
                                <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8}}>
                                    <span style={{fontSize: 10, padding: '2px 8px', borderRadius: 3, background: viewingPreset.os_type === 'windows' ? '#dbeafe' : '#dcfce7', color: viewingPreset.os_type === 'windows' ? '#2563eb' : '#16a34a', fontWeight: 500}}>
                                        {viewingPreset.os_type === 'windows' ? 'Windows' : 'Linux'}
                                    </span>
                                    <span style={{fontSize: 10, padding: '2px 8px', borderRadius: 3, background: 'var(--surface-2)', color: 'var(--text-3)'}}>SNMP</span>
                                </div>
                                <div style={{fontSize: 12, color: 'var(--text-2)', marginBottom: 4}}>{viewingPreset.description}</div>
                                <div style={{fontSize: 11, color: 'var(--text-3)'}}>{(viewingPreset.oids || []).length} 个OID</div>
                            </div>
                            <div style={{fontSize: 12, fontWeight: 600, color: 'var(--text-2)', marginBottom: 8}}>OID 列表</div>
                            <div style={{display: 'flex', flexDirection: 'column', gap: 6}}>
                                {(viewingPreset.oids || []).map((item, idx) => (
                                    <div key={idx} style={{padding: '10px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6}}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 4}}>
                                            <code style={{fontSize: 11, fontFamily: 'monospace', color: 'var(--accent)', background: 'rgba(var(--accent-rgb,99,102,241),0.1)', padding: '1px 6px', borderRadius: 3}}>{item.oid}</code>
                                            <span style={{fontSize: 12, fontWeight: 500}}>{item.name}</span>
                                        </div>
                                        <div style={{fontSize: 11, color: 'var(--text-3)'}}>{item.description}</div>
                                    </div>
                                ))}
                            </div>
                        </div>
                        <div style={{padding: '14px 20px', borderTop: '1px solid var(--border)', display: 'flex', justifyContent: 'flex-end', flexShrink: 0}}>
                            <button onClick={() => setViewingPreset(null)} style={{padding: '8px 16px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13, color: 'var(--text)'}}>关闭</button>
                        </div>
                    </div>
                </div>
            )}

            {showCustomOidForm && (
                <div style={{position: 'fixed', top: 0, left: 0, right: 0, bottom: 0, background: 'rgba(0,0,0,0.5)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000}}>
                    <div style={{background: 'var(--surface)', borderRadius: 12, padding: 20, width: 400, border: '1px solid var(--border)'}}>
                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16}}>
                            <h3 style={{margin: 0, fontSize: 14, fontWeight: 600}}>新建自定义OID</h3>
                            <button onClick={() => {setShowCustomOidForm(false); setCustomOidForm({oid: '', name: '', description: '', os_type: form.os_type || 'linux'});}} style={{background: 'none', border: 'none', color: 'var(--text-3)', cursor: 'pointer', fontSize: 16}}><i className="bi bi-x-lg"/></button>
                        </div>
                        <div style={{marginBottom: 12}}>
                            <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>操作系统类型 *</label>
                            <div style={{display: 'flex', gap: 10}}>
                                <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: customOidForm.os_type === 'linux' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: customOidForm.os_type === 'linux' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: customOidForm.os_type === 'linux' ? 'rgba(34,197,94,0.1)' : 'var(--surface-2)', fontSize: 12}}>
                                    <input type="radio" name="custom_oid_os_type" value="linux" checked={customOidForm.os_type === 'linux'} onChange={() => setCustomOidForm({...customOidForm, os_type: 'linux'})} style={{display: 'none'}}/>
                                    <i className="bi bi-terminal" style={{color: customOidForm.os_type === 'linux' ? 'var(--green)' : 'var(--text-3)'}}/>
                                    Linux
                                </label>
                                <label style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 16px', border: '1px solid var(--border)', boxShadow: customOidForm.os_type === 'windows' ? 'inset 0 -2px 0 #1d4ed8' : 'none', color: customOidForm.os_type === 'windows' ? 'var(--text)' : 'var(--text-2)', borderRadius: 6, cursor: 'pointer', background: customOidForm.os_type === 'windows' ? 'rgba(37,99,235,0.1)' : 'var(--surface-2)', fontSize: 12}}>
                                    <input type="radio" name="custom_oid_os_type" value="windows" checked={customOidForm.os_type === 'windows'} onChange={() => setCustomOidForm({...customOidForm, os_type: 'windows'})} style={{display: 'none'}}/>
                                    <i className="bi bi-microsoft" style={{color: customOidForm.os_type === 'windows' ? '#2563eb' : 'var(--text-3)'}}/>
                                    Windows
                                </label>
                            </div>
                        </div>
                        <div style={{marginBottom: 12}}>
                            <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>OID标识 *</label>
                            <input type="text" value={customOidForm.oid} onChange={e => setCustomOidForm({...customOidForm, oid: e.target.value})} placeholder="如：1.3.6.1.2.1.1.1.0" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, fontFamily: 'monospace', background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                        </div>
                        <div style={{marginBottom: 12}}>
                            <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>名称 *</label>
                            <input type="text" value={customOidForm.name} onChange={e => setCustomOidForm({...customOidForm, name: e.target.value})} placeholder="如：系统描述" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                        </div>
                        <div style={{marginBottom: 16}}>
                            <label style={{display: 'block', fontSize: 11, color: 'var(--text-3)', marginBottom: 4}}>描述</label>
                            <input type="text" value={customOidForm.description} onChange={e => setCustomOidForm({...customOidForm, description: e.target.value})} placeholder="用途描述" style={{width: '100%', padding: '8px 12px', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12, background: 'var(--surface-2)', color: 'var(--text)', outline: 'none'}}/>
                        </div>
                        <div style={{display: 'flex', gap: 8, justifyContent: 'flex-end'}}>
                            <button onClick={() => {setShowCustomOidForm(false); setCustomOidForm({oid: '', name: '', description: '', os_type: form.os_type || 'linux'});}} style={{padding: '6px 12px', background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 4, cursor: 'pointer', fontSize: 12, color: 'var(--text)'}}>取消</button>
                            <button onClick={addCustomOid} style={{padding: '6px 12px', background: 'transparent', color: 'inherit', border: '1px solid #ccc', borderRadius: 4, cursor: 'pointer', fontSize: 12}}><i className="bi bi-check-lg" style={{marginRight: 4}}/>添加</button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
