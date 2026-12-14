import React, {useState, useEffect} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {loadConfig, getMonitorApiBase, getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';
import AppSidebar from '../components/AppSidebar';
import Modal from '../components/Modal';
import CodeEditor from '../components/CodeEditor';

let _apiBase = '';
loadConfig().then(() => { _apiBase = getMonitorApiBase(); });
function api(path) { return _apiBase + path; }

const TOOL_ICONS = {
  linux_inspection: 'bi bi-cpu',
  ssh_perf_check: 'bi bi-terminal',
};

const TOOL_LABELS = {
  linux_inspection: 'Linux 全功能巡检',
  ssh_perf_check: 'SSH 性能快速检测',
};

export default function InspectionSuiteStore() {
  const navigate = useNavigate();
  const {theme, toggleTheme} = useTheme();
  const {user, logout} = useAuth();
  const [tools, setTools] = useState([]);
  const [suites, setSuites] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);

  const [showModal, setShowModal] = useState(false);
  const [editingSuite, setEditingSuite] = useState(null);
  const [formName, setFormName] = useState('');
  const [formDesc, setFormDesc] = useState('');
  const [formTool, setFormTool] = useState('linux_inspection');
  const [formModules, setFormModules] = useState([]);
  const [saving, setSaving] = useState(false);

  const [hosts, setHosts] = useState([]);
  const [loadingHosts, setLoadingHosts] = useState(false);
  const [showHostPicker, setShowHostPicker] = useState(false);
  const [selectedHostIds, setSelectedHostIds] = useState(new Set());
  const [hostSearchText, setHostSearchText] = useState('');
  const [formTargets, setFormTargets] = useState('[]');

  const [searchText, setSearchText] = useState('');
  const [deleteTarget, setDeleteTarget] = useState(null);
  const [deleting, setDeleting] = useState(false);

  const [scriptTool, setScriptTool] = useState(null);
  const [scriptContent, setScriptContent] = useState('');
  const [scriptName, setScriptName] = useState('');
  const [loadingScript, setLoadingScript] = useState(false);
  const [savingScript, setSavingScript] = useState(false);

  const getAuthHeaders = () => {
    const token = getStoredAuthToken();
    return token ? {'Authorization': `Bearer ${token}`} : {};
  };

  const fetchTools = async () => {
    try {
      const res = await fetch(api('/api/inspection/tools'), {headers: getAuthHeaders()});
      if (res.ok) {
        const data = await res.json();
        setTools(data);
      }
    } catch (_) {}
  };

  const fetchSuites = async () => {
    try {
      const res = await fetch(api('/api/inspection/suites'), {headers: getAuthHeaders()});
      if (res.ok) {
        const data = await res.json();
        setSuites(data);
      }
    } catch (_) {}
  };

  const fetchHosts = async () => {
    setLoadingHosts(true);
    try {
      const cmdbBase = getCmdbApiBase();
      const allHosts = [];
      const firstRes = await fetch(`${cmdbBase}/api/hosts?per_page=50&page=1&host_type=linux,windows`, {headers: getAuthHeaders()});
      if (!firstRes.ok) { setLoadingHosts(false); return; }
      const firstData = await firstRes.json();
      allHosts.push(...(firstData.hosts || []));
      const totalPages = firstData.pages || 1;
      for (let p = 2; p <= totalPages; p++) {
        const res = await fetch(`${cmdbBase}/api/hosts?per_page=50&page=${p}&host_type=linux,windows`, {headers: getAuthHeaders()});
        if (res.ok) {
          const data = await res.json();
          allHosts.push(...(data.hosts || []));
        }
      }
      setHosts(allHosts);
    } catch (_) {}
    setLoadingHosts(false);
  };

  useEffect(() => {
    Promise.all([fetchTools(), fetchSuites()]).finally(() => setLoading(false));
  }, []);

  const openNewSuite = (toolType) => {
    setEditingSuite(null);
    setFormName('');
    setFormDesc('');
    setFormTool(toolType);
    setFormModules(toolType === 'ssh_perf_check' ? ['all'] : []);
    setFormTargets('[]');
    setSelectedHostIds(new Set());
    setShowModal(true);
  };

  const openEditSuite = (suite) => {
    setEditingSuite(suite.is_builtin ? null : suite);
    setFormName(suite.is_builtin ? suite.name + ' (副本)' : suite.name);
    setFormDesc(suite.description);
    setFormTool(suite.tool_type);
    setFormModules(suite.modules === 'all'
      ? (tools.find(t => t.type === suite.tool_type)?.modules.map(m => m.name) || [])
      : suite.modules.split(','));
    setFormTargets(suite.targets || '[]');
    const targets = JSON.parse(suite.targets || '[]');
    setSelectedHostIds(new Set(targets.map(t => t.host_id).filter(Boolean)));
    setShowModal(true);
  };

  const toggleModule = (name) => {
    if (formTool === 'ssh_perf_check') return;
    setFormModules(prev =>
      prev.includes(name) ? prev.filter(m => m !== name) : [...prev, name]
    );
  };

  const selectAllModules = (toolType) => {
    const tool = tools.find(t => t.type === toolType);
    if (tool) {
      setFormModules(tool.modules.map(m => m.name));
    }
  };

  const openHostPicker = () => {
    fetchHosts();
    setSelectedHostIds(new Set());
    setHostSearchText('');
    setShowHostPicker(true);
  };

  const toggleHost = (id) => {
    setSelectedHostIds(prev => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const confirmHosts = async () => {
    const selected = hosts.filter(h => selectedHostIds.has(h.id));
    if (selected.length === 0) return;
    const cmdbBase = getCmdbApiBase();
    const targets = [];
    for (const host of selected) {
      const target = {host_id: host.id, host: host.ip_address, port: host.port, user: host.username, auth_type: host.auth_type, name: host.name};
      try {
        const credRes = await fetch(`${cmdbBase}/api/hosts/${host.id}/credentials`, {headers: getAuthHeaders()});
        if (credRes.ok) {
          const cred = await credRes.json();
          if (host.auth_type === 'key' && cred.private_key) {
            target.key_file = cred.private_key;
            if (cred.key_passphrase) target.key_passphrase = cred.key_passphrase;
          } else if (cred.password) {
            target.password = cred.password;
          }
        }
      } catch (_) {}
      targets.push(target);
    }
    const masked = targets.map(t => {
      const m = {...t};
      if (m.password) m.password = '******';
      if (m.key_file) m.key_file = '******';
      return m;
    });
    setFormTargets(JSON.stringify(masked, null, 2));
    setShowHostPicker(false);
  };

  const filteredHosts = hosts.filter(h =>
    h.name?.toLowerCase().includes(hostSearchText.toLowerCase()) ||
    h.ip_address?.toLowerCase().includes(hostSearchText.toLowerCase())
  );

  const handleSave = async () => {
    if (!formName.trim()) {
      setError('请输入套件名称');
      return;
    }
    setSaving(true);
    try {
      const modulesStr = formModules.length === 0 || (formModules.length === tools.find(t => t.type === formTool)?.modules.length)
        ? 'all' : formModules.join(',');
      const body = {
        name: formName.trim(),
        description: formDesc.trim(),
        tool_type: formTool,
        modules: modulesStr,
        targets: '[]',
      };
      const url = editingSuite
        ? api(`/api/inspection/suites/${editingSuite.id}`)
        : api('/api/inspection/suites');
      const method = editingSuite ? 'PUT' : 'POST';
      const res = await fetch(url, {
        method,
        headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
        body: JSON.stringify(body),
      });
      if (!res.ok) {
        if (res.status === 403) {
          const data = await res.json().catch(() => ({}));
          alert(data.error || '无权限执行此操作');
          return;
        }
        const data = await res.json().catch(() => ({}));
        throw new Error(data.error || '保存失败');
      }
      setShowModal(false);
      fetchSuites();
    } catch (err) {
      setError(err.message);
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (suite) => {
    setDeleteTarget(suite);
  };

  const confirmDelete = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      const res = await fetch(api(`/api/inspection/suites/${deleteTarget.id}`), {
        method: 'DELETE',
        headers: getAuthHeaders(),
      });
      if (!res.ok) {
        if (res.status === 403) {
          const data = await res.json().catch(() => ({}));
          alert(data.error || '无权限执行此操作');
          return;
        }
        throw new Error('删除失败');
      }
      setDeleteTarget(null);
      fetchSuites();
    } catch (err) {
      setError(err.message);
    } finally {
      setDeleting(false);
    }
  };

  const openScriptViewer = async (tool) => {
    setScriptTool(tool);
    setScriptContent('');
    setLoadingScript(true);
    try {
      const res = await fetch(api(`/api/inspection/tools/${tool.type}/script`), {headers: getAuthHeaders()});
      if (res.ok) {
        const data = await res.json();
        setScriptName(data.name);
        setScriptContent(data.content);
      } else if (res.status === 403) {
        const data = await res.json().catch(() => ({}));
        alert(data.error || '无权限执行此操作');
      } else {
        setError('获取模版失败');
      }
    } catch (_) {
      setError('获取模版失败');
    }
    setLoadingScript(false);
  };

  const saveScript = async () => {
    if (!scriptTool) return;
    setSavingScript(true);
    try {
      const res = await fetch(api(`/api/inspection/tools/${scriptTool.type}/script`), {
        method: 'PUT',
        headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
        body: JSON.stringify({content: scriptContent}),
      });
      if (res.ok) {
        setScriptTool(null);
      } else if (res.status === 403) {
        const data = await res.json().catch(() => ({}));
        alert(data.error || '无权限执行此操作');
      } else {
        setError('保存模版失败');
      }
    } catch (_) {
      setError('保存模版失败');
    }
    setSavingScript(false);
  };

  const getSuiteCommand = (suite) => {
    if (suite.tool_type === 'ssh_perf_check') {
      return `python ssh_perf_check.py <host> <port> <user> <password>`;
    }
    return `python linux_inspection.py --host <HOST> --user <USER> --password <PASS> --check ${suite.modules}`;
  };

  const getToolModules = (toolType) => {
    return tools.find(t => t.type === toolType)?.modules || [];
  };

  const getTargetHosts = (targetsJson) => {
    try {
      return JSON.parse(targetsJson || '[]');
    } catch { return []; }
  };

  if (loading) {
    return (
      <div className="app-shell app-shell-page">
        <AppSidebar title="巡检套件商店" subtitle="管理和配置巡检套件" brandIcon="bi bi-shop"
          theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout} />
        <div className="app-content host-list-page"><div className="loading-container"><div className="loading-spinner"/><p>加载中...</p></div></div>
      </div>
    );
  }

  return (
    <div className="app-shell app-shell-page">
      <AppSidebar title="巡检套件商店" subtitle="管理和配置巡检套件" brandIcon="bi bi-shop"
        theme={theme} onToggleTheme={toggleTheme} username={user?.username} onLogout={logout}
        actions={<button className="btn app-sidebar-action-btn" onClick={() => navigate('/inspection')}>← 返回巡检中心</button>} />

      <div className="app-content host-list-page">
        <div className="suite-store-page">
        {error && <div className="error-message"><span>⚠️ {error}</span><button onClick={() => setError(null)}>✕</button></div>}

        <div className="suite-store-columns">
          {/* Built-in Tools — left */}
          <div className="suite-col-left">
            <div className="suite-section">
              <h2><i className="bi bi-tools"/> 巡检模版</h2>
              <p className="suite-section-desc">选择对应模版并勾选检查模块，绑定目标机器，保存为自定义巡检套件</p>
              <div className="tool-grid">
                {tools.map(tool => (
                  <div key={tool.type} className="tool-card">
                    <div className="tool-card-header">
                      <i className={TOOL_ICONS[tool.type] || 'bi bi-gear'}/>
                      <div>
                        <h3>{tool.name}</h3>
                      </div>
                    </div>
                    <p className="tool-card-desc">{tool.description}</p>
                    <div className="tool-modules-list">
                      {tool.modules.map(m => (
                        <span key={m.name} className="tool-module-tag" title={m.description}>
                          {m.label}
                        </span>
                      ))}
                    </div>
                    <div className="tool-card-actions">

                      <button onClick={() => openNewSuite(tool.type)} style={{flex: 1, background: 'transparent', border: 'none', cursor: 'pointer', padding: '8px 12px', borderRadius: 6, fontSize: 13, color: 'var(--text)', display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 4}}>
                        <i className="bi bi-plus-circle"/> 配置套件
                      </button>

                      <button onClick={() => openScriptViewer(tool)} style={{flex: 1, background: 'transparent', border: 'none', cursor: 'pointer', padding: '8px 12px', borderRadius: 6, fontSize: 13, color: 'var(--text)', display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 4}}>
                        <i className="bi bi-file-text"/> 查看模版
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          </div>

          {/* Saved Suites — right */}
          <div className="suite-col-right">
            <div className="suite-section">
              <h2><i className="bi bi-collection"/> 套件列表 <span style={{fontSize: 13, fontWeight: 400, color: 'var(--text-3)'}}>共 {suites.length} 个</span></h2>
              <div style={{padding: '8px 0'}}>
                <input type="text" placeholder="搜索套件名称..." value={searchText}
                  onChange={e => setSearchText(e.target.value)}
                  style={{width: '100%', padding: '6px 10px', fontSize: 13, borderRadius: 6,
                    border: '1px solid var(--border-2)', background: 'var(--surface)', color: 'var(--text)'}}/>
              </div>
              {(() => {
                const filtered = suites.filter(s => !searchText || s.name.toLowerCase().includes(searchText.toLowerCase()));
                if (filtered.length === 0) return (
                  <div className="empty-state" style={{padding: 40}}>
                    <p>{searchText ? '无匹配的套件' : '暂无保存的套件'}</p>
                  </div>
                );
                return (
                  <div className="suite-list">
                    {filtered.map(suite => {
                    const targets = getTargetHosts(suite.targets);
                    return (
                      <div key={suite.id} className={`suite-item ${suite.is_builtin ? 'builtin' : ''}`}>
                        <div className="suite-item-icon">
                          <i className={TOOL_ICONS[suite.tool_type] || 'bi bi-gear'}/>
                        </div>
                        <div className="suite-item-header">
                          <h4>{suite.name}</h4>
                          <span className="suite-tool-badge" style={suite.tool_type === 'linux_inspection' ? {background: 'linear-gradient(135deg, rgba(249,115,22,0.12), rgba(234,88,12,0.12))', borderColor: 'rgba(249,115,22,0.3)', color: '#f97316'} : {}}>
                            {TOOL_LABELS[suite.tool_type] || suite.tool_type}
                          </span>
                        </div>
                        {suite.description && <p className="suite-item-desc">{suite.description}</p>}
                        <div className="suite-item-meta">
                          <code className="suite-command">{getSuiteCommand(suite)}</code>
                        </div>
                        <div className="suite-item-modules">
                          {suite.modules === 'all'
                            ? <span className="tool-module-tag">全量模块</span>
                            : suite.modules.split(',').map(m => {
                                const tool = tools.find(t => t.type === suite.tool_type);
                                const mod = tool?.modules.find(mm => mm.name === m);
                                return <span key={m} className="tool-module-tag">{mod?.label || m}</span>;
                              })
                          }
                        </div>
                        {targets.length > 0 && (
                          <div className="suite-item-targets">
                            <span className="suite-targets-label"><i className="bi bi-laptop"/> 目标机器：</span>
                            {targets.map((t, i) => (
                              <span key={i} className="target-host-tag">{t.name || t.host}</span>
                            ))}
                          </div>
                        )}
                        <div className="suite-item-actions">
                          {suite.is_builtin ? (
                            <span className="builtin-badge" style={{fontSize: 12, color: 'var(--text-3)'}}><i className="bi bi-lock"/> 内置套件</span>
                          ) : (
                            <>
                              <button className="btn btn-sm" onClick={() => openEditSuite(suite)} title="编辑"><i className="bi bi-pencil"/> 编辑</button>
                              <button className="btn btn-sm btn-danger" style={{color: '#ef4444'}} onClick={() => handleDelete(suite)} title="删除"><i className="bi bi-trash"/> 删除</button>
                            </>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              );
              })()}
            </div>
          </div>
        </div>
      </div>
    </div>

      {/* Config Modal */}
      <Modal open={showModal} onClose={() => setShowModal(false)} width={760}
        icon={<i className="bi bi-gear"/>}>
        <div className="suite-modal">
          <h2>{editingSuite ? '编辑套件' : '配置新套件'}</h2>

          <div className="form-group">
            <label>套件名称</label>
            <input type="text" className="form-input" value={formName}
              onChange={e => setFormName(e.target.value)} placeholder="例如: 每日基础巡检"/>
          </div>
          <div className="form-group">
            <label>描述（可选）</label>
            <input type="text" className="form-input" value={formDesc}
              onChange={e => setFormDesc(e.target.value)} placeholder="描述这个套件的用途"/>
          </div>
          <div className="form-group">
            <label>巡检工具</label>
            <select className="form-input" value={formTool} onChange={e => {
              const newTool = e.target.value;
              setFormTool(newTool);
              setFormModules(newTool === 'ssh_perf_check' ? ['all'] : []);
            }} style={{appearance: 'auto', height: 42}}>
              {tools.map(t => <option key={t.type} value={t.type}>{t.name}</option>)}
            </select>
          </div>

          <div className="form-group">
            <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8}}>
              <label style={{margin: 0}}>检查模块</label>
              {formTool !== 'ssh_perf_check' && (
                <button className="btn btn-small" onClick={() => selectAllModules(formTool)}>全选</button>
              )}
            </div>
            <div className="module-checkbox-grid">
              {getToolModules(formTool).map(m => (
                <label key={m.name} className="module-checkbox-item" title={m.description}>
                  <input type="checkbox" checked={formModules.includes(m.name)}
                    onChange={() => toggleModule(m.name)}
                    disabled={formTool === 'ssh_perf_check'}/>
                  <span>{m.label}</span>
                </label>
              ))}
            </div>
          </div>

          <div className="form-group">
            <label>执行命令预览</label>
            <div className="suite-preview-command">
              <code>
                {formTool === 'ssh_perf_check'
                  ? 'python3 ssh_perf_check.py <host> <port> <user> <password>'
                  : `python3 linux_inspection.py --host <HOST> --user <USER> --password <PASS> --check ${formModules.length === 0 || formModules.length === getToolModules(formTool).length ? 'all' : formModules.join(',')}`
                }
              </code>
            </div>
          </div>

          <div className="modal-actions">
            <button className="btn btn-default" onClick={() => setShowModal(false)}>取消</button>
            <button className="btn btn-default" onClick={handleSave} disabled={saving}>
              {saving ? '保存中...' : '保存套件'}
            </button>
          </div>
        </div>
      </Modal>

      {/* Delete Confirm Modal */}
      <Modal open={!!deleteTarget} onClose={() => setDeleteTarget(null)} width={400}>
        <div style={{padding: 8}}>
          <h3 style={{fontSize: 16, fontWeight: 600, marginBottom: 12}}>确认删除</h3>
          <p style={{fontSize: 14, color: 'var(--text-2)', marginBottom: 20}}>
            确定要删除套件「<strong>{deleteTarget?.name}</strong>」吗？此操作不可恢复。
          </p>
          <div className="modal-actions">
            <button className="btn btn-default" onClick={() => setDeleteTarget(null)}>取消</button>
            <button className="btn btn-danger" onClick={confirmDelete} disabled={deleting}>
              {deleting ? '删除中...' : '确认删除'}
            </button>
          </div>
        </div>
      </Modal>

      {/* Script Editor Modal */}
      <Modal open={!!scriptTool} onClose={() => setScriptTool(null)} width={900}
        footer={
          <div className="modal-actions">
            <button className="btn btn-default" onClick={() => setScriptTool(null)}>取消</button>
            <button className="btn btn-default" onClick={saveScript} disabled={savingScript || loadingScript}>
              {savingScript ? '保存中...' : '保存模版'}
            </button>
          </div>
        }>
        <div className="script-editor-modal">
          <h2><i className="bi bi-file-text"/> 编辑模版 — {scriptName}</h2>
          <div className="form-group">
            <label>模版内容</label>
            {loadingScript ? (
              <div className="loading-container" style={{padding: 40}}>
                <div className="loading-spinner"/><p>加载中...</p>
              </div>
            ) : (
              <div className="script-editor-wrap">
                <div className="code-editor-header">
                  <span className="code-editor-lang python"><i className="bi bi-filetype-py"/> Python</span>
                </div>
                <div className="code-editor-body" style={{flex: 1}}>
                  <CodeEditor
                    value={scriptContent}
                    onChange={e => setScriptContent(e.target.value)}
                    type="python"
                    placeholder="# -*- coding: UTF-8 -*-\n"
                  />
                </div>
              </div>
            )}
          </div>
        </div>
      </Modal>
    </div>
  );
}
