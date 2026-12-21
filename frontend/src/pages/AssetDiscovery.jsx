import React, {useState, useEffect, useCallback, useRef} from 'react';
import {Navigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import {api as apiModule, getStoredAuthToken} from '../api';
import {getMonitorApiBase, getCmdbApiBase} from '../config';
import pythonLogo from '../img/python.png';
import shellLogo from '../img/shell.png';
import windowsLogo from '../img/windows.svg';
import NoPermissionPage from '../components/NoPermissionPage';
import {useToast} from '../components/Toast';
import ModelDataPicker from '../components/ModelDataPicker';

// 绑定模型数据源的参数值可能是 JSON 数组字符串（批量选择），展示时转成更易读文本。
function formatBoundParamValue(raw) {
  if (raw === null || raw === undefined) return {text: '', count: 0};
  const text = String(raw).trim();
  if (!text) return {text: '', count: 0};
  if (text.startsWith('[')) {
    try {
      const parsed = JSON.parse(text);
      if (Array.isArray(parsed)) {
        const values = parsed.map(v => String(v));
        return {text: values.join(', '), count: values.length};
      }
    } catch (_) {}
  }
  return {text, count: 1};
}

const scriptLogo = (type) => {
    if (type === 'python' || type === 'py') return pythonLogo;
    if (type === 'powershell' || type === 'ps1' || type === 'bat' || type === 'cmd') return windowsLogo;
    return shellLogo;
};

const scriptTypeLabel = (type) => {
    if (type === 'python' || type === 'py') return 'Python';
    if (type === 'powershell' || type === 'ps1') return 'PowerShell';
    if (type === 'bat' || type === 'cmd') return 'Batch';
    return 'Shell';
};

const RUNNING_KEY = 'assetDiscoveryRunning';

function getAuthHeaders() {
  const token = getStoredAuthToken();
  return token ? {Authorization: `Bearer ${token}`, 'Content-Type': 'application/json'} : {'Content-Type': 'application/json'};
}

const ASSET_TYPES = [];

function loadRunningIds() {
  try { return new Set(JSON.parse(localStorage.getItem(RUNNING_KEY) || '[]')); } catch { return new Set(); }
}

function saveRunningIds(ids) {
  localStorage.setItem(RUNNING_KEY, JSON.stringify([...ids]));
}

function api(path) { return getMonitorApiBase() + path; }

function DiscoveryDrawer({discovery, scripts, models, onSave, onClose, canSchedule}) {
  const toast = useToast();
  const [name, setName] = useState(discovery?.name || '');
  const [scriptId, setScriptId] = useState('');
  const [modelConfigType, setModelConfigType] = useState(discovery?.model_config_type || 'json');
  const defaultJsonExample = JSON.stringify([
    {
      model_id: 'TEST',
      name: '测试模型',
      description: '模型描述',
      category: '测试',
      fields: [
        {name: 'name', label: '名称', type: 'string', unique: true, description: ''},
        {name: 'age', label: '年龄', type: 'number', description: ''},
        {name: 'birth', label: '出生时间', type: 'date', description: ''},
        {name: 'sex', label: '性别', type: 'enum', enum_options: ['男', '女'], description: ''},
        {name: 'other', label: '其他信息', type: 'json', description: ''},
        {name: 'hobbies', label: '兴趣爱好', type: 'array', description: ''},
        {name: 'classes', label: '课程', type: 'struct', description: ''},
      ],
    },
  ], null, 2);
  const [jsonSchema, setJsonSchema] = useState(defaultJsonExample);
  const [modelId, setModelId] = useState('');
  const [tags, setTags] = useState(discovery?.tags || '');
  const [schedule, setSchedule] = useState(discovery?.schedule || '');
  const [shardId, setShardId] = useState(String(discovery?.shard_id ?? 0));
  const [autoRecognizing, setAutoRecognizing] = useState(false);
  const [rawDebugOutput, setRawDebugOutput] = useState('');
  const [paramValues, setParamValues] = useState({});
  const [discoveryMethod, setDiscoveryMethod] = useState('local');
  const [hosts, setHosts] = useState([]);
  const [selectedHostIds, setSelectedHostIds] = useState([]);
  const [hostsLoading, setHostsLoading] = useState(true);
  const [showHostPicker, setShowHostPicker] = useState(false);
  const [searchText, setSearchText] = useState('');
  const pickerRef = useRef(null);
  const [agents, setAgents] = useState([]);
  const [agentsLoading, setAgentsLoading] = useState(false);
  const [selectedAgentIds, setSelectedAgentIds] = useState([]);
  const [showAgentPicker, setShowAgentPicker] = useState(false);
  const [agentSearchText, setAgentSearchText] = useState('');
  const agentPickerRef = useRef(null);

  useEffect(() => {
    if (discovery) {
      setName(discovery.name || '');
      setTags(discovery.tags || '');
      setSchedule(discovery.schedule || '');
      setShardId(String(discovery.shard_id ?? 0));
      setModelConfigType(discovery.model_config_type || 'json');
      try {
        const dsc = JSON.parse(discovery.data_source_config || '{}');
        setScriptId(dsc.script_id || '');
        if (dsc.param_values) setParamValues(dsc.param_values);
        if (dsc.discovery_method) setDiscoveryMethod(dsc.discovery_method);
        if (dsc.host_ids) setSelectedHostIds(dsc.host_ids);
        if (dsc.agent_ids) setSelectedAgentIds(dsc.agent_ids);
      } catch { setScriptId(''); }
      try {
        const mc = JSON.parse(discovery.model_config || '{}');
        if (discovery.model_config_type === 'json') {
          setJsonSchema(JSON.stringify(mc.schema || mc, null, 2));
        } else {
          setModelId(mc.model_id || '');
        }
      } catch { setJsonSchema(''); setModelId(''); }
    }
  }, [discovery]);

  useEffect(() => {
    (async () => {
      setHostsLoading(true);
      try {
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        const allHosts = [];
        let page = 1;
        while (true) {
          const res = await fetch(`${getCmdbApiBase()}/api/hosts?page=${page}&per_page=50&host_type=linux,windows`, {headers});
          if (!res.ok) break;
          const data = await res.json();
          const items = data.hosts || [];
          allHosts.push(...items);
          if (items.length < 50) break;
          page++;
        }
        setHosts(allHosts);
      } catch (err) {
        console.error('加载主机列表失败', err);
      } finally {
        setHostsLoading(false);
      }
    })();
  }, []);

  useEffect(() => {
    (async () => {
      setAgentsLoading(true);
      try {
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        const r = await fetch(`${getCmdbApiBase()}/api/agents`, {headers});
        if (r.ok) {
          const data = await r.json();
          setAgents(data.agents || []);
        }
      } catch (err) {
        console.error('加载Agent列表失败', err);
      } finally {
        setAgentsLoading(false);
      }
    })();
  }, []);

  const handleSave = () => {
    if (!name.trim()) { alert('请填写发现名称'); return; }
    if (!scriptId) { alert('请选择脚本'); return; }
    for (const p of selectedScriptParams) {
      if (p.password_id) continue;
      if (p.required && !String(paramValues[p.id] || '').trim()) {
        const bound = p.model_definition_id && p.display_field;
        alert(`参数「${p.name || p.id}」为必填项，请${bound ? '从模型数据中选择' : '填写'}后再保存`);
        return;
      }
    }
    const shardNum = shardId === '' ? 0 : Number(shardId);
    if (!Number.isInteger(shardNum) || shardNum < 0 || shardNum > 127) {
      toast.error('分片编号需为 0~127 之间的整数');
      return;
    }
    let dataSourceConfig = {script_id: scriptId, param_values: paramValues, discovery_method: discoveryMethod};
    if (discoveryMethod === 'remote') {
      dataSourceConfig.host_ids = selectedHostIds;
    }
    if (discoveryMethod === 'agent') {
      dataSourceConfig.agent_ids = selectedAgentIds;
    }
    let modelConfig = {};
    if (modelConfigType === 'json') {
      try { modelConfig = {schema: JSON.parse(jsonSchema)}; } catch { modelConfig = {schema_text: jsonSchema}; }
    } else {
      modelConfig = {model_id: modelId};
    }
    onSave({
      name: name.trim(),
      tags: tags.trim(),
      data_source_type: 'script',
      data_source_config: JSON.stringify(dataSourceConfig),
      model_config_type: modelConfigType,
      model_config: JSON.stringify(modelConfig),
      schedule: schedule,
      shard_id: shardNum,
    });
  };

  const selectedScript = scripts.find(s => s.id === scriptId);
  const selectedScriptParams = (() => { try { return JSON.parse(selectedScript?.input_params || '[]'); } catch { return []; } })();
  const canSave = name.trim() && !!scriptId;

  const hostMap = {};
  hosts.forEach(h => { hostMap[h.id] = h; });
  const filteredHosts = hosts.filter(h =>
    h.name.toLowerCase().includes(searchText.toLowerCase()) ||
    (h.ip_address && h.ip_address.toLowerCase().includes(searchText.toLowerCase())) ||
    (h.tags && h.tags.toLowerCase().includes(searchText.toLowerCase()))
  );

  const toggleHost = (id) => {
    setSelectedHostIds(prev =>
      prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]
    );
  };

  const selectAll = () => {
    if (selectedHostIds.length === hosts.length) {
      setSelectedHostIds([]);
    } else {
      setSelectedHostIds(hosts.map(h => h.id));
    }
  };

  const removeHost = (id) => {
    setSelectedHostIds(prev => prev.filter(x => x !== id));
  };

  const agentMap = {};
  agents.forEach(a => { const aid = a.agent_id || a.id; agentMap[aid] = a; });
  const onlineAgents = agents.filter(a => a.status === 'online');
  const filteredAgents = agents.filter(a => {
    const aid = a.agent_id || a.id;
    const q = agentSearchText.toLowerCase();
    return (a.hostname && a.hostname.toLowerCase().includes(q)) ||
      (a.ip && a.ip.toLowerCase().includes(q)) ||
      (a.os && a.os.toLowerCase().includes(q));
  });
  const toggleAgent = (id) => {
    setSelectedAgentIds(prev =>
      prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]
    );
  };
  const selectAllAgents = () => {
    if (selectedAgentIds.length === onlineAgents.length) {
      setSelectedAgentIds([]);
    } else {
      setSelectedAgentIds(onlineAgents.map(a => a.agent_id || a.id));
    }
  };
  const removeAgent = (id) => {
    setSelectedAgentIds(prev => prev.filter(x => x !== id));
  };

  useEffect(() => {
    if (!selectedScript) return;
    const init = {};
    selectedScriptParams.forEach(p => { init[p.id] = p.default_value || ''; });
    setParamValues(prev => {
      const changed = Object.keys(init).some(k => !(k in prev)) || Object.keys(prev).some(k => !(k in init));
      return changed ? init : prev;
    });
  }, [scriptId, selectedScript]);

  useEffect(() => {
    const handleClickOutside = (e) => {
      if (pickerRef.current && !pickerRef.current.contains(e.target)) {
        setShowHostPicker(false);
      }
    };
    if (showHostPicker) {
      document.addEventListener('mousedown', handleClickOutside);
    }
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, [showHostPicker]);

  useEffect(() => {
    const handleClickOutside = (e) => {
      if (agentPickerRef.current && !agentPickerRef.current.contains(e.target)) {
        setShowAgentPicker(false);
      }
    };
    if (showAgentPicker) {
      document.addEventListener('mousedown', handleClickOutside);
    }
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, [showAgentPicker]);

  return (
    <div className="inspect-drawer-overlay">
      <div className="inspect-drawer" style={{width: 640}}>
        <div className="inspect-drawer-header">
          <h3>{discovery ? '编辑资产发现' : '新建资产发现'}</h3>
          <button className="inspect-drawer-close" onClick={onClose}>✕</button>
        </div>
        <div className="inspect-drawer-body">
          {/* 基本信息 */}
          <div style={{marginBottom: 24}}>
            <h4 style={{margin: '0 0 12px', fontSize: 14, fontWeight: 600, color: 'var(--text)'}}>
              <i className="bi bi-info-circle" style={{marginRight: 6}}/>基本信息
            </h4>
            <div>
              <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>发现名称<span style={{color: '#ef4444', marginLeft: 4}}>*</span></label>
              <input value={name} onChange={e => setName(e.target.value)}
                placeholder="例如：生产环境 CMDB 资产发现"
                style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)',
                  background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box'}} />
            </div>
          </div>

          {/* 标签 */}
          <div style={{marginBottom: 24}}>
            <h4 style={{margin: '0 0 12px', fontSize: 14, fontWeight: 600, color: 'var(--text)'}}>
              <i className="bi bi-tag" style={{marginRight: 6}}/>标签
            </h4>
            <div>
              <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>标签（多个标签用逗号分隔）</label>
              <input value={tags} onChange={e => setTags(e.target.value)}
                placeholder="例如：生产环境, CMDB, 核心资产"
                style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)',
                  background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box'}} />
              {tags && (
                <div style={{display: 'flex', flexWrap: 'wrap', gap: 4, marginTop: 6}}>
                  {tags.split(',').map((t, i) => {
                    const tag = t.trim();
                    if (!tag) return null;
                    const colors = ['#22c55e','#3b82f6','#eab308','#a855f7','#ef4444','#ec4899','#14b8a6'];
                    return <span key={i} style={{fontSize: 11, padding: '2px 8px', borderRadius: 4,
                      background: colors[i % colors.length] + '22', color: colors[i % colors.length]}}>{tag}</span>;
                  })}
                </div>
              )}
            </div>
          </div>

          {/* 数据源配置 */}
          <div style={{marginBottom: 24}}>
            <h4 style={{margin: '0 0 12px', fontSize: 14, fontWeight: 600, color: 'var(--text)'}}>
              <i className="bi bi-database" style={{marginRight: 6}}/>数据源配置
            </h4>
            <div>
              <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>选择工具<span style={{color: '#ef4444', marginLeft: 4}}>*</span></label>
              <div className="remote-debug-picker-list" style={{maxHeight: 240, borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface)'}}>
                {scripts.length === 0 ? (
                  <div style={{padding: 24, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                    <i className="bi bi-inbox" style={{display: 'block', fontSize: 20, marginBottom: 4}}/>
                    暂无可用脚本
                  </div>
                ) : scripts.map(s => (
                  <div key={s.id} onClick={() => setScriptId(s.id)} style={{
                    display: 'flex', alignItems: 'center', gap: 8, padding: '8px 10px', borderRadius: 6, cursor: 'pointer',
                    background: scriptId === s.id ? 'rgba(34,197,94,0.08)' : 'transparent',
                  }}>
                    <div style={{width: 14, height: 14, borderRadius: '50%', flexShrink: 0,
                      border: scriptId === s.id ? '5px solid #22c55e' : '1.5px solid var(--text-3)',
                      transition: 'border 0.1s'}}/>
                    <img src={scriptLogo(s.type)}
                      style={{width: 16, height: 16, flexShrink: 0}} alt={s.type}/>
                    <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>
                      {s.name}
                    </span>
                    <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, flexShrink: 0,
                      background: 'rgba(59,130,246,0.12)', color: 'rgb(59, 130, 246)'}}>{s.category || '工具'}</span>
                    <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, flexShrink: 0,
                      background: 'rgba(217,119,6,0.12)', color: 'rgb(217, 119, 6)'}}>{s.type}</span>
                    {s.description && (
                      <span style={{fontSize: 11, color: 'var(--text-3)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: 1}}>
                        {s.description}
                      </span>
                    )}
                    <a href={`/scripts/${s.id}`} target="_blank" rel="noopener noreferrer"
                       onClick={e => e.stopPropagation()}
                       title="查看脚本详情"
                       style={{marginLeft: 'auto', fontSize: 12, color: 'var(--accent)', textDecoration: 'none', padding: '2px 6px', borderRadius: 4, flexShrink: 0, display: 'inline-flex', alignItems: 'center', gap: 4}}>
                      <i className="bi bi-box-arrow-up-right"/>
                    </a>
                  </div>
                ))}
              </div>
            </div>

            {selectedScript && selectedScriptParams.length > 0 && (
              <div style={{marginTop: 12, padding: '12px', background: 'var(--surface-2)', borderRadius: 8, border: '1px solid var(--border-2)'}}>
                <div style={{fontSize: 13, fontWeight: 600, marginBottom: 10, color: 'var(--text)'}}>
                  <i className="bi bi-sliders" style={{marginRight: 4}}/>脚本参数
                </div>
                <div style={{maxHeight: selectedScriptParams.length > 4 ? '200px' : 'none', overflowY: selectedScriptParams.length > 4 ? 'auto' : 'visible'}}>
                {selectedScriptParams.map(p => (
                  <div key={p.id} className="form-group" style={{marginBottom: 10}}>
                    <label style={{fontSize: 12}}>
                      {p.name || p.id}{p.required && !p.password_id ? <span style={{color: '#ef4444', marginLeft: 2}}>*</span> : null}
                      {p.model_definition_id && p.display_field && (
                        <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 8, marginLeft: 6,
                          background: 'rgba(148,163,184,0.22)', color: 'var(--text-2)', fontWeight: 500}}>
                          <i className="bi bi-database" style={{marginRight: 3}}/>模型数据
                        </span>
                      )}
                    </label>
                    {p.password_id ? (
                      <div style={{
                        display: 'flex', alignItems: 'center', gap: 6, padding: '7px 10px',
                        borderRadius: 6, border: '1px dashed var(--border-2)',
                        background: 'var(--surface-2)', color: 'var(--text-2)', fontSize: 13,
                      }}>
                        <i className="bi bi-key-fill" style={{color: '#ef4444'}}/>
                        已绑定密码「{p.password_name || p.password_id}」，执行时由服务端解密注入
                      </div>
                    ) : p.model_definition_id && p.display_field ? (
                      <>
                        <div style={{
                          display: 'flex', alignItems: 'center', gap: 8, width: '100%', padding: '7px 10px', borderRadius: 6,
                          border: '1px solid var(--border-2)', background: 'var(--surface-2)',
                          color: paramValues[p.id] ? 'var(--text)' : 'var(--text-3)',
                          fontSize: 13, boxSizing: 'border-box', minHeight: 34,
                        }}>
                          <i className="bi bi-lock" style={{fontSize: 12, color: 'var(--text-3)', flexShrink: 0}}/>
                          <span style={{flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                            {(() => {
                              const bound = formatBoundParamValue(paramValues[p.id]);
                              if (!bound.text) return '请从模型数据中选择';
                              if (p.secret) return '••••••••';
                              return bound.count > 1 ? `已选 ${bound.count} 项：${bound.text}` : bound.text;
                            })()}
                          </span>
                          {paramValues[p.id] && (
                            <button type="button" onClick={() => setParamValues(prev => ({...prev, [p.id]: ''}))}
                              title="清除已选值"
                              style={{border: 'none', background: 'none', cursor: 'pointer', color: 'var(--text-3)', padding: 0, display: 'inline-flex'}}>
                              <i className="bi bi-x-circle" style={{fontSize: 13}}/>
                            </button>
                          )}
                        </div>
                        <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 4}}>
                          该参数已绑定模型数据源，仅支持从模型数据中选择，不能手动输入；可批量选择多条，选中 1 条传纯文本，多条传 JSON 数组。
                        </div>
                        <ModelDataPicker
                          modelDefinitionId={p.model_definition_id}
                          displayField={p.display_field}
                          modelName={p.model_name}
                          displayFieldLabel={p.display_field_label}
                          value={paramValues[p.id] || ''}
                          onChange={v => setParamValues(prev => ({...prev, [p.id]: v}))}
                        />
                      </>
                    ) : (
                      <input type={p.secret ? "password" : "text"} value={paramValues[p.id] || ''}
                        onChange={e => setParamValues(prev => ({...prev, [p.id]: e.target.value}))}
                        placeholder={`请输入${p.name || p.id}`}
                        style={{width: '100%', padding: '7px 10px', borderRadius: 6, border: '1px solid var(--border-2)',
                          background: 'var(--surface)', color: 'var(--text)', fontSize: 13, boxSizing: 'border-box'}} />
                    )}
                  </div>
                ))}
              </div>
            </div>
            )}
          </div>

          {/* 模型配置 */}
          <div style={{marginBottom: 24}}>
            <h4 style={{margin: '0 0 12px', fontSize: 14, fontWeight: 600, color: 'var(--text)'}}>
              <i className="bi bi-diagram-3" style={{marginRight: 6}}/>数据入库配置
            </h4>
            <div style={{display: 'flex', gap: 6, marginBottom: 12}}>
              <span onClick={() => setModelConfigType('json')}
                className="script-item-badge"
                style={{cursor: 'pointer', fontSize: 12, padding: '4px 14px', borderRadius: 6,
                  background: 'var(--surface-3)',
                  color: modelConfigType === 'json' ? 'var(--text)' : 'var(--text-2)',
                  border: '1px solid transparent', boxShadow: modelConfigType === 'json' ? 'inset 0 -2px 0 #1d4ed8' : 'none', userSelect: 'none'}}>
                <i className="bi bi-braces" style={{marginRight: 4}}/> JSON 定义模型
              </span>
              <span onClick={() => setModelConfigType('existing')}
                className="script-item-badge"
                style={{cursor: 'pointer', fontSize: 12, padding: '4px 14px', borderRadius: 6,
                  background: 'var(--surface-3)',
                  color: modelConfigType === 'existing' ? 'var(--text)' : 'var(--text-2)',
                  border: '1px solid transparent', boxShadow: modelConfigType === 'existing' ? 'inset 0 -2px 0 #1d4ed8' : 'none', userSelect: 'none'}}>
                <i className="bi bi-card-list" style={{marginRight: 4}}/> 选择已有模型
              </span>
            </div>

            {modelConfigType === 'json' ? (
              <div>
                <div style={{marginBottom: 12}}>
                  <button className="btn btn-sm"
                    onClick={async () => {
                      if (autoRecognizing) return;
                      if (!scriptId) { alert('请先选择一个脚本'); return; }
                      setAutoRecognizing(true);
                      const script = scripts.find(s => s.id === scriptId);
                      try {
                        const resp = await fetch(api('/api/inspection/asset-finds/auto-recognize'), {
                          method: 'POST',
                          headers: getAuthHeaders(),
                          body: JSON.stringify({
                            script_id: scriptId,
                            script_name: script?.name || '',
                            script_description: script?.description || '',
                          }),
                        });
                        const data = await resp.json();
                        if (data.error) { alert('识别失败: ' + data.error); return; }
                        if (data.schema) {
                          setJsonSchema(data.schema);
                          setRawDebugOutput(data.raw_output || '');
                          setModelConfigType('json');
                        }
                      } catch (e) {
                        alert('请求失败: ' + e.message);
                      } finally {
                        setAutoRecognizing(false);
                      }
                    }}
                    style={{padding: '6px 16px', borderRadius: 6, fontSize: 13, ...(autoRecognizing ? {cursor: 'not-allowed'} : {})}}>
                    {autoRecognizing ? (
                      <><span style={{display: 'inline-block', width: 16, height: 16, border: '2px solid #eab308', borderTopColor: 'transparent', borderRadius: '50%', animation: 'spin 0.8s linear infinite', verticalAlign: 'middle', marginRight: 6}}/> 正在识别中</>
                    ) : (
                      <><i className="bi bi-robot" style={{marginRight: 4}}/> 自动识别接口参数</>
                    )}
                  </button>
                </div>
                {rawDebugOutput && (
                  <div style={{marginBottom: 10}}>
                    <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>
                      脚本调试输出（只读）
                    </label>
                    <textarea value={rawDebugOutput} readOnly
                      rows={10}
                      style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)',
                        background: 'var(--bg-2)', color: 'var(--text-3)', fontSize: 12, boxSizing: 'border-box',
                        fontFamily: 'monospace', resize: 'vertical', cursor: 'default'}} />
                  </div>
                )}
                <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>
                  JSON Schema / 示例数据
                  <span style={{marginLeft: 8, fontSize: 11, color: 'var(--text-3)'}}>
                    (执行时会自动创建或更新模型)
                  </span>
                </label>
                <textarea value={jsonSchema} onChange={e => setJsonSchema(e.target.value)}
                  rows={12}
                  style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)',
                    background: 'var(--surface)', color: 'var(--text)', fontSize: 13, boxSizing: 'border-box',
                    fontFamily: 'monospace', resize: 'vertical'}} />
              </div>
            ) : (
              <div>
                <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-3)'}}>选择模型</label>
                <div style={{position: 'relative'}}>
                  <select value={modelId} onChange={e => setModelId(e.target.value)}
                    style={{width: '100%', padding: '8px 12px', paddingRight: 32, borderRadius: 6,
                      border: '1px solid var(--border-2)', background: 'var(--surface)',
                      color: 'var(--text)', fontSize: 14, cursor: 'pointer', outline: 'none',
                      appearance: 'none', WebkitAppearance: 'none', MozAppearance: 'none',
                      transition: 'border-color 0.2s, box-shadow 0.2s'}}
                    onFocus={e => { e.target.style.borderColor = 'var(--accent)'; e.target.style.boxShadow = '0 0 0 2px rgba(34,197,94,0.15)'; }}
                    onBlur={e => { e.target.style.borderColor = 'var(--border-2)'; e.target.style.boxShadow = 'none'; }}>
                    <option value="">-- 请选择模型 --</option>
                    {models.map(m => (
                      <option key={m.id} value={m.model_id}>{m.name} ({m.model_id})</option>
                    ))}
                  </select>
                  <span style={{position: 'absolute', right: 10, top: '50%', transform: 'translateY(-50%)',
                    fontSize: 12, color: 'var(--text-3)', pointerEvents: 'none'}}>
                    <i className="bi bi-chevron-down"/>
                  </span>
                </div>
                <p style={{margin: '4px 0 0', fontSize: 12, color: 'var(--text-3)'}}>
                  <i className="bi bi-info-circle" style={{marginRight: 4}}/>
                  选择已有模型，发现的数据将映射到该模型字段
                </p>
              </div>
            )}
            </div>

          {/* 调度配置 */}
          <div style={{marginBottom: 24}}>
            <h4 style={{margin: '0 0 12px', fontSize: 14, fontWeight: 600, color: 'var(--text)'}}>
              <i className="bi bi-clock" style={{marginRight: 6}}/>调度配置
            </h4>
              <div>
              <div style={{display: 'flex', gap: 6, marginBottom: 8}}>
                <span onClick={() => canSchedule && setSchedule('')}
                  className="script-item-badge"
                  style={{cursor: canSchedule ? 'pointer' : 'not-allowed', fontSize: 12, padding: '3px 12px',
                    background: 'var(--surface-3)',
                    color: !schedule ? 'var(--text)' : 'var(--text-2)',
                    border: '1px solid transparent', boxShadow: !schedule ? 'inset 0 -2px 0 #1d4ed8' : 'none', userSelect: 'none', opacity: canSchedule ? 1 : 0.5}}>手动执行</span>
                <span onClick={() => { if (!schedule && canSchedule) setSchedule('*/5 * * * *'); }}
                  className="script-item-badge"
                  style={{cursor: canSchedule ? 'pointer' : 'not-allowed', fontSize: 12, padding: '3px 12px',
                    background: 'var(--surface-3)',
                    color: schedule ? 'var(--text)' : 'var(--text-2)',
                    border: '1px solid transparent', boxShadow: schedule ? 'inset 0 -2px 0 #1d4ed8' : 'none', userSelect: 'none', opacity: canSchedule ? 1 : 0.5}}>周期执行</span>
              </div>
              {schedule && (
                <div>
                  <input value={schedule} onChange={e => canSchedule && setSchedule(e.target.value)}
                    readOnly={!canSchedule}
                    placeholder={canSchedule ? "Cron 表达式，如 */5 * * * *（每5分钟）" : "无定时任务权限"}
                    style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)',
                      background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box', fontFamily: 'monospace', marginBottom: 6}} />
                  <div style={{display: 'flex', flexWrap: 'wrap', gap: 4}}>
                    {[
                      {label: '每5分钟', value: '*/5 * * * *'},
                      {label: '每30分钟', value: '*/30 * * * *'},
                      {label: '每小时', value: '0 * * * *'},
                      {label: '每天0点', value: '0 0 * * *'},
                      {label: '每天8点', value: '0 8 * * *'},
                      {label: '每周一8点', value: '0 8 * * 1'},
                    ].map(p => (
                      <button key={p.value} type="button"
                        onClick={() => canSchedule && setSchedule(p.value)}
                        disabled={!canSchedule}
                        style={{
                          fontSize: 11, padding: '2px 8px', border: '1px solid var(--border-2)', boxShadow: schedule === p.value ? 'inset 0 -2px 0 #1d4ed8' : 'none', borderRadius: 4, cursor: canSchedule ? 'pointer' : 'not-allowed',
                          background: 'transparent',
                          color: schedule === p.value ? 'var(--text)' : 'var(--text-2)',
                          opacity: canSchedule ? 1 : 0.5,
                        }}>{p.label}</button>
                    ))}
                  </div>
                </div>
              )}
              <div style={{marginTop: 12}}>
                <label style={{display: 'block', fontSize: 12, fontWeight: 600, color: 'var(--text-2)', marginBottom: 4}}>
                  <i className="bi bi-pie-chart" style={{marginRight: 6}}/>分片编号 (任务将分配到对应的服务器分片执行 (0~127)，多机部署时按 shard_id 分流)
                </label>
                <input type="number" min={0} max={127} value={shardId}
                  onChange={e => {
                    const raw = e.target.value;
                    setShardId(raw);
                    if (raw !== '') {
                      const n = Number(raw);
                      if (!Number.isInteger(n) || n < 0 || n > 127) toast.error('分片编号需为 0~127 之间的整数');
                    }
                  }}
                  style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)',
                    background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box'}} />
              </div>
            </div>
          </div>

          {/* 发现方式 */}
          <div style={{marginBottom: 24}}>
            <h4 style={{margin: '0 0 12px', fontSize: 14, fontWeight: 600, color: 'var(--text)'}}>
              <i className="bi bi-hdd-network" style={{marginRight: 6}}/>发现方式
            </h4>
            <div style={{display: 'flex', gap: 6, marginBottom: 12}}>
              <span onClick={() => setDiscoveryMethod('local')}
                className="script-item-badge"
                style={{cursor: 'pointer', fontSize: 12, padding: '3px 12px',
                  background: 'var(--surface-3)',
                  color: discoveryMethod === 'local' ? 'var(--text)' : 'var(--text-2)',
                  border: '1px solid transparent', boxShadow: discoveryMethod === 'local' ? 'inset 0 -2px 0 #1d4ed8' : 'none', userSelect: 'none'}}>
                <i className="bi bi-laptop" style={{marginRight: 4}}/>本地发现
              </span>
              <span onClick={() => setDiscoveryMethod('remote')}
                className="script-item-badge"
                style={{cursor: 'pointer', fontSize: 12, padding: '3px 12px',
                  background: 'var(--surface-3)',
                  color: discoveryMethod === 'remote' ? 'var(--text)' : 'var(--text-2)',
                  border: '1px solid transparent', boxShadow: discoveryMethod === 'remote' ? 'inset 0 -2px 0 #1d4ed8' : 'none', userSelect: 'none'}}>
                <i className="bi bi-send" style={{marginRight: 4}}/>远程发现
              </span>
              <span onClick={() => setDiscoveryMethod('agent')}
                className="script-item-badge"
                style={{cursor: 'pointer', fontSize: 12, padding: '3px 12px',
                  background: 'var(--surface-3)',
                  color: discoveryMethod === 'agent' ? 'var(--text)' : 'var(--text-2)',
                  border: '1px solid transparent', boxShadow: discoveryMethod === 'agent' ? 'inset 0 -2px 0 #1d4ed8' : 'none', userSelect: 'none'}}>
                <i className="bi bi-cpu" style={{marginRight: 4}}/>Agent发现
              </span>
            </div>

            {discoveryMethod === 'remote' && (
              <div>
                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                  <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text-2)'}}>
                    <i className="bi bi-laptop-fill" style={{marginRight: 6}}/>
                    选择目标主机
                  </span>
                  <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                    已选 {selectedHostIds.length}/{hosts.length}
                  </span>
                </div>

                <div ref={pickerRef} style={{position: 'relative'}}>
                  <div className="remote-debug-select-box" onClick={() => setShowHostPicker(!showHostPicker)}>
                    {selectedHostIds.length === 0 ? (
                      <span className="remote-debug-select-placeholder">
                        {hostsLoading ? '加载中...' : '点击选择主机'}
                      </span>
                    ) : (
                      <div style={{display: 'flex', flexWrap: 'wrap', gap: 4}}>
                        {selectedHostIds.map(id => {
                          const h = hostMap[id];
                          if (!h) return null;
                          return (
                            <span key={h.id} className="remote-debug-select-tag">
                              <i className="bi bi-laptop-fill" style={{marginRight: 3, fontSize: 11}}/>
                              {h.name}
                              <span style={{fontSize: 10, opacity: 0.6, marginLeft: 3}}>({h.ip_address})</span>
                              <i className="bi bi-x remote-debug-select-tag-remove"
                                 onMouseDown={(e) => { e.stopPropagation(); removeHost(h.id); }}/>
                            </span>
                          );
                        })}
                      </div>
                    )}
                    <i className="bi bi-chevron-down" style={{fontSize: 12, color: 'var(--text-3)', flexShrink: 0, marginLeft: 8}}/>
                  </div>

                  {showHostPicker && (
                    <div className="remote-debug-picker-dropdown">
                      <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                        <div className="remote-debug-picker-search">
                          <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                          <input type="text" placeholder="搜索主机名称/IP..." value={searchText}
                            onChange={e => setSearchText(e.target.value)} autoFocus/>
                        </div>
                      </div>
                      <div style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border-2)', fontSize: 12}}>
                        <label style={{display: 'flex', alignItems: 'center', gap: 4, cursor: 'pointer', color: 'var(--text-2)'}}>
                          <input type="checkbox" checked={hosts.length > 0 && selectedHostIds.length === hosts.length}
                            onChange={selectAll}/>
                          全选
                        </label>
                      </div>
                      <div className="remote-debug-picker-list">
                        {hostsLoading ? (
                          <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                            <i className="bi bi-arrow-repeat spin"/> 加载中...
                          </div>
                        ) : filteredHosts.length === 0 ? (
                          <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                            无匹配主机
                          </div>
                        ) : filteredHosts.map(host => (
                          <label key={host.id}
                            className={`remote-debug-picker-item ${selectedHostIds.includes(host.id) ? 'selected' : ''}`}>
                            <input type="checkbox" checked={selectedHostIds.includes(host.id)}
                              onChange={() => toggleHost(host.id)}/>
                            <i className="bi bi-laptop-fill" style={{fontSize: 13, color: 'var(--text-2)'}}/>
                            <div style={{flex: 1, minWidth: 0}}>
                              <div style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                {host.name}
                              </div>
                              <div style={{fontSize: 11, color: 'var(--text-3)'}}>
                                {host.ip_address}:{host.port}
                                <span style={{marginLeft: 8}}>{host.username}</span>
                              </div>
                            </div>
                            <div style={{display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap'}}>
                              {host.tags && host.tags.split(',').map((t, i) => (
                                <span key={i} style={{fontSize: 9, padding: '1px 4px', borderRadius: 3, background: 'rgba(245,158,11,0.15)', color: '#d97706'}}>
                                  {t.trim()}
                                </span>
                              ))}
                              <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4,
                                background: 'rgba(107,114,128,0.12)', color: '#6b7280'}}>
                                {host.auth_type === 'password' ? '密码' : '密钥'}
                              </span>
                            </div>
                          </label>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              </div>
            )}

            {discoveryMethod === 'agent' && (
              <div>
                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                  <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text-2)'}}>
                    <i className="bi bi-cpu" style={{marginRight: 6}}/>
                    选择目标Agent
                  </span>
                  <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                    已选 {selectedAgentIds.length}/{agents.length}
                  </span>
                </div>

                <div ref={agentPickerRef} style={{position: 'relative'}}>
                  <div className="remote-debug-select-box" onClick={() => setShowAgentPicker(!showAgentPicker)}>
                    {selectedAgentIds.length === 0 ? (
                      <span className="remote-debug-select-placeholder">
                        {agentsLoading ? '加载中...' : '点击选择Agent'}
                      </span>
                    ) : (
                      <div style={{display: 'flex', flexWrap: 'wrap', gap: 4}}>
                        {selectedAgentIds.map(aid => {
                          const a = agentMap[aid];
                          if (!a) return null;
                          return (
                            <span key={aid} className="remote-debug-select-tag">
                              <i className="bi bi-cpu" style={{marginRight: 3, fontSize: 11}}/>
                              {a.hostname || aid.slice(0, 8)}
                              <span style={{fontSize: 10, opacity: 0.6, marginLeft: 3}}>({a.ip})</span>
                              <i className="bi bi-x remote-debug-select-tag-remove"
                                 onMouseDown={(e) => { e.stopPropagation(); removeAgent(aid); }}/>
                            </span>
                          );
                        })}
                      </div>
                    )}
                    <i className="bi bi-chevron-down" style={{fontSize: 12, color: 'var(--text-3)', flexShrink: 0, marginLeft: 8}}/>
                  </div>

                  {showAgentPicker && (
                    <div className="remote-debug-picker-dropdown">
                      <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                        <div className="remote-debug-picker-search">
                          <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                          <input type="text" placeholder="搜索Agent..." value={agentSearchText}
                            onChange={e => setAgentSearchText(e.target.value)} autoFocus/>
                        </div>
                      </div>
                      <div style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border-2)', fontSize: 12}}>
                        <label style={{display: 'flex', alignItems: 'center', gap: 4, cursor: 'pointer', color: 'var(--text-2)'}}>
                          <input type="checkbox" checked={onlineAgents.length > 0 && selectedAgentIds.length === onlineAgents.length}
                            onChange={selectAllAgents}/>
                          全选
                        </label>
                      </div>
                      <div className="remote-debug-picker-list">
                        {agentsLoading ? (
                          <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                            <i className="bi bi-arrow-repeat spin"/> 加载中...
                          </div>
                        ) : filteredAgents.length === 0 ? (
                          <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                            无匹配Agent
                          </div>
                        ) : filteredAgents.map(a => {
                          const aid = a.agent_id || a.id;
                          const isOnline = a.status === 'online';
                          return (
                            <label key={aid}
                              className={`remote-debug-picker-item ${selectedAgentIds.includes(aid) ? 'selected' : ''}`}
                              style={{opacity: isOnline ? 1 : 0.5, cursor: isOnline ? 'pointer' : 'not-allowed'}}>
                              <input type="checkbox" checked={selectedAgentIds.includes(aid)}
                                disabled={!isOnline} onChange={() => toggleAgent(aid)}/>
                              <i className="bi bi-cpu" style={{fontSize: 13, color: isOnline ? 'var(--text-2)' : 'var(--text-3)'}}/>
                              <div style={{flex: 1, minWidth: 0}}>
                                <div style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                  {a.hostname || '未命名'}
                                </div>
                                <div style={{fontSize: 11, color: 'var(--text-3)'}}>
                                  {a.ip}<span style={{marginLeft: 8}}>{a.os} {a.os_version}</span>
                                </div>
                              </div>
                              <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, background: isOnline ? 'rgba(34,197,94,0.15)' : 'rgba(107,114,128,0.12)', color: isOnline ? '#22c55e' : '#6b7280'}}>
                                {isOnline ? '在线' : '离线'}
                              </span>
                            </label>
                          );
                        })}
                      </div>
                    </div>
                  )}
                </div>
              </div>
            )}
          </div>

          {/* 底部按钮 */}
          <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8, paddingTop: 16, borderTop: '1px solid var(--border)'}}>
            <button className="btn" onClick={onClose}>取消</button>
            <button className="btn" onClick={handleSave}>
              {discovery ? '保存' : '创建'}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function AssetDiscovery() {
  const {theme, toggleTheme} = useTheme();
  const {user, logout} = useAuth();
  const [noPermission, setNoPermission] = useState(false);
  const [canCreate, setCanCreate] = useState(false);
  const [canUpdate, setCanUpdate] = useState(false);
  const [canDelete, setCanDelete] = useState(false);
  const [canSchedule, setCanSchedule] = useState(false);
  const [discoveries, setDiscoveries] = useState([]);
  const [loading, setLoading] = useState(true);
  const [showDrawer, setShowDrawer] = useState(false);
  const [editing, setEditing] = useState(null);
  const [search, setSearch] = useState('');
  const [filterType, setFilterType] = useState('');
  const [viewMode, setViewMode] = useState(() => localStorage.getItem('assetDiscoveryViewMode') || 'list');
  const [currentPage, setCurrentPage] = useState(1);
  const [scripts, setScripts] = useState([]);
  const [models, setModels] = useState([]);
  const [pageSize, setPageSize] = useState(() => {
    const saved = Number(localStorage.getItem('assetDiscoveryPageSize'));
    return [5, 10, 20, 50, 100].includes(saved) ? saved : 10;
  });
  const [runningTaskIds, setRunningTaskIds] = useState(() => loadRunningIds());
  const [detailAssetFindId, setDetailAssetFindId] = useState(null);
  const [detailRecords, setDetailRecords] = useState([]);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailPage, setDetailPage] = useState(1);
  const [detailPageSize, setDetailPageSize] = useState(5);
  const [detailTotal, setDetailTotal] = useState(0);
  const [detailTotalPages, setDetailTotalPages] = useState(1);
  const [expandedSteps, setExpandedSteps] = useState(new Set());

  const toggleStepExpand = (recId, stepIdx) => {
    setExpandedSteps(prev => {
      const key = `${recId}-${stepIdx}`;
      const next = new Set(prev);
      if (next.has(key)) {
        next.delete(key);
      } else {
        next.add(key);
      }
      return next;
    });
  };

  const cmdbApi = (path) => getCmdbApiBase() + path;

  const loadData = useCallback(async () => {
    try {
      const res = await fetch(api('/api/inspection/asset-finds?per_page=10000&all=1'), {headers: getAuthHeaders()});
      if (res.ok) {
        const d = await res.json();
        const items = d.items || [];
        setDiscoveries(items);

        setRunningTaskIds(prev => {
          if (prev.size === 0) return prev;
          const next = new Set(prev);
          for (const item of items) {
            if (item.status !== 'running') next.delete(item.id);
          }
          return next;
        });

        return items;
      }
    } catch (e) { console.error('load asset finds:', e); }
  }, []);

  useEffect(() => {
    saveRunningIds(runningTaskIds);
  }, [runningTaskIds]);

  const loadScripts = useCallback(async () => {
    try {
      const res = await fetch(getCmdbApiBase() + '/api/scripts?page=1&per_page=1000', {headers: getAuthHeaders()});
      if (res.ok) {
        const d = await res.json();
        const all = Array.isArray(d) ? d : (d.items || []);
        setScripts(all.filter(s => s.category === '资产发现'));
      }
    } catch (e) { console.error('load scripts:', e); }
  }, []);

  const loadModels = useCallback(async () => {
    try {
      const res = await fetch(getCmdbApiBase() + '/api/models', {headers: getAuthHeaders()});
      if (res.ok) {
        const d = await res.json();
        setModels(Array.isArray(d) ? d : (d.items || []));
      }
    } catch (e) { console.error('load models:', e); }
  }, []);

  useEffect(() => {
    (async () => {
      try {
        const cmdbBase = getCmdbApiBase();
        const headers = getAuthHeaders();
        const [readRes, createRes, updateRes, deleteRes, scheduleRes] = await Promise.all([
          fetch(cmdbBase + '/api/check-permission?resource_type=asset-discovery&resource_id=*&permission=asset-discovery:read', {headers}),
          fetch(cmdbBase + '/api/check-permission?resource_type=asset-discovery&resource_id=*&permission=asset-discovery:create', {headers}),
          fetch(cmdbBase + '/api/check-permission?resource_type=asset-discovery&resource_id=*&permission=asset-discovery:update', {headers}),
          fetch(cmdbBase + '/api/check-permission?resource_type=asset-discovery&resource_id=*&permission=asset-discovery:delete', {headers}),
          fetch(cmdbBase + '/api/check-permission?resource_type=asset-discovery&resource_id=*&permission=asset-discovery:schedule', {headers}),
        ]);
        for (const r of [readRes, createRes, updateRes, deleteRes, scheduleRes]) {
        }
        const [readData, createData, updateData, deleteData, scheduleData] = await Promise.all([
          readRes.json(), createRes.json(), updateRes.json(), deleteRes.json(), scheduleRes.json()
        ]);
        if (!readData.allowed) {
          setNoPermission(true);
          setLoading(false);
          return;
        }
        setCanCreate(createData.allowed);
        setCanUpdate(updateData.allowed);
        setCanDelete(deleteData.allowed);
        setCanSchedule(scheduleData.allowed);
      } catch (_) {}
    })();
  }, []);

  useEffect(() => {
    if (noPermission) return;
    Promise.all([loadData(), loadScripts(), loadModels()]).finally(() => setLoading(false));
  }, [loadData, loadScripts, noPermission]);

  useEffect(() => {
    if (runningTaskIds.size === 0) return;
    const timer = setInterval(() => loadData(), 2000);
    return () => clearInterval(timer);
  }, [runningTaskIds, loadData]);

  const handleViewMode = (mode) => {
    setViewMode(mode);
    localStorage.setItem('assetDiscoveryViewMode', mode);
  };

  const handleLogout = () => { logout(); };

  const handleCreate = () => {
    setEditing(null);
    loadScripts();
    loadModels();
    setShowDrawer(true);
  };

  const handleEdit = (d) => {
    setEditing(d);
    loadScripts();
    loadModels();
    setShowDrawer(true);
  };

  const handleDelete = async (id) => {
    if (!window.confirm('确定删除该资产发现配置？')) return;
    try {
      await fetch(api(`/api/inspection/asset-finds/${id}`), {method: 'DELETE', headers: getAuthHeaders()});
      await loadData();
    } catch (e) { console.error('delete:', e); }
  };

  const handleSave = async (data) => {
    try {
      const url = editing
        ? api(`/api/inspection/asset-finds/${editing.id}`)
        : api('/api/inspection/asset-finds');
      const method = editing ? 'PUT' : 'POST';
      const payload = {...data, created_by: user?.username || ''};
      await fetch(url, {method, headers: getAuthHeaders(), body: JSON.stringify(payload)});
      setShowDrawer(false);
      setEditing(null);
      await loadData();
    } catch (e) { console.error('save:', e); }
  };

  const loadDetailRecords = useCallback(async (id, p, ps) => {
    setDetailLoading(true);
    try {
      const page = p || detailPage;
      const pageSize = ps || detailPageSize;
      const data = await apiModule.listAssetFindRecords(id, page, pageSize);
      setDetailRecords(data.items || []);
      setDetailTotal(data.total || 0);
      setDetailTotalPages(data.total_pages || 1);
      setDetailPage(data.page || 1);
    } catch (e) { console.error('load detail records:', e); }
    setDetailLoading(false);
  }, [detailPageSize]);

  // Auto-refresh detail records when there are running executions
  useEffect(() => {
    const hasRunning = detailRecords.some(r => r.status === 'running');
    if (!detailAssetFindId || !hasRunning) return;
    const interval = setInterval(() => {
      loadDetailRecords(detailAssetFindId);
    }, 2000);
    return () => clearInterval(interval);
  }, [detailAssetFindId, detailRecords]);

  const handleShowDetail = (id) => {
    setDetailAssetFindId(id);
    setDetailPage(1);
    Promise.resolve().then(() => loadDetailRecords(id, 1));
  };

  const handleRun = async (id) => {
    if (!window.confirm('确定立即执行该资产发现？')) return;
    setDiscoveries(prev => prev.map(d => d.id === id ? {...d, status: 'running'} : d));
    const nextIds = new Set(runningTaskIds);
    nextIds.add(id);
    saveRunningIds(nextIds);
    setRunningTaskIds(nextIds);
    try {
      await fetch(api(`/api/inspection/asset-finds/${id}/run`), {method: 'POST', headers: getAuthHeaders()});
      loadData();
      if (detailAssetFindId === id) {
        loadDetailRecords(id, 1);
      }
    } catch (e) { console.error('run:', e); }
  };

  const handleToggleEnabled = async (d) => {
    try {
      await fetch(api(`/api/inspection/asset-finds/${d.id}`), {
        method: 'PUT',
        headers: getAuthHeaders(),
        body: JSON.stringify({...d, enabled: !d.enabled}),
      });
      await loadData();
    } catch (e) { console.error('toggle:', e); }
  };

  const filtered = discoveries.filter(d => {
    if (search && !d.name.toLowerCase().includes(search.toLowerCase())) return false;
    if (filterType && d.asset_type !== filterType) return false;
    return true;
  });

  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const paginated = filtered.slice((currentPage - 1) * pageSize, currentPage * pageSize);

  if (!user) return <Navigate to="/login" replace />;
  if (noPermission) return <NoPermissionPage message="您没有访问资产发现的权限，请联系管理员" onLogout={handleLogout} />;

  return (
    <div className="app-shell app-shell-page">
      <AppSidebar
        title="资产发现"
        subtitle="发现与管理资产"
        brandIcon="bi bi-hourglass-split"
        theme={theme}
        onToggleTheme={toggleTheme}
        username={user?.username}
        onLogout={handleLogout}
      />
      <div className="app-content wrap-flat script-list-page">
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
              <div className="script-sticky-header" style={{background: 'transparent'}}>
              <div className="script-filters" style={{padding:'0', display:'flex', gap:8, alignItems:'center'}}>
                {/* 搜索框用 flex 布局排布图标：.script-search-box 的 padding-left(12px) + .search-icon 的
                    margin-right(8px) 已经把文字推到合适位置，不要再给 input 加 paddingLeft，否则图标与文字之间会叠出近 40px 的空档 */}
                <div className="script-search-box">
                  <span className="search-icon"><i className="bi bi-search"/></span>
                  <input type="text" placeholder="搜索资产发现..." value={search}
                    onChange={e => { setSearch(e.target.value); setCurrentPage(1); }} className="script-search-input"/>
                </div>

                 <button className="btn btn-default" onClick={handleCreate} disabled={!canCreate} style={{opacity: canCreate ? 1 : 0.5}}>
                  <i className="bi bi-plus-circle"/> 新建发现
                </button>

                <div className="view-toggle">
                <button className={`view-toggle-btn ${viewMode === 'list' ? 'active' : ''}`}
                  onClick={() => handleViewMode('list')} title="列表展示">
                  <i className="bi bi-list-ul"/>
                </button>
                <button className={`view-toggle-btn ${viewMode === 'card' ? 'active' : ''}`}
                  onClick={() => handleViewMode('card')} title="卡片展示">
                  <i className="bi bi-grid-3x3-gap-fill"/>
                </button>
              </div>
            </div>
            </div>
            <div className="script-scroll-content">
              {loading ? (
                <div className="loading-container">
                  <div className="loading-spinner"></div>
                  <p>加载中...</p>
                </div>
              ) : filtered.length === 0 ? (
                !search ? (
                  <div className="empty-state">
                    <div className="empty-icon">🔍</div>
                    <h3>暂无资产发现配置</h3>
                    <p>点击上方按钮创建第一个资产发现</p>
                  </div>
                ) : (
                  <div className="empty-state">
                    <div className="empty-icon">🔍</div>
                    <h3>未找到匹配的资产发现</h3>
                    <p>尝试使用其他关键词搜索</p>
                  </div>
                )) : viewMode === 'card' ? (
                <div className="inspection-card-grid">
                  {paginated.map((d, index) => (
                    <div key={d.id} className="inspection-card" style={{animationDelay: `${0.04 * index}s`, cursor: 'pointer'}} onClick={() => handleShowDetail(d.id)}>
                      <div className="inspection-card-header">
                        <div className="inspection-card-icon">
                          <i className={ASSET_TYPES.find(t => t.key === d.data_source_type)?.icon || 'bi bi-hourglass-split'}
                            style={{fontSize: 22}}/>
                        </div>
                        <div className="inspection-card-info">
                          <div className="inspection-card-name">{d.name}</div>
                        </div>
                      </div>
                      <div className="inspection-card-body" style={{gap: 6}}>
                        <div className="inspection-card-detail" style={{fontSize: 11, color: 'var(--text-3)'}}>
                          <span className="script-item-badge badge-yellow" style={{fontSize: 10, padding: '1px 6px'}}>
                            {d.data_source_type === 'api' ? 'API' : (() => { try { const cfg = JSON.parse(d.data_source_config); const s = scripts.find(s => s.id === cfg.script_id); return s ? scriptTypeLabel(s.type) : '脚本'; } catch { return '脚本'; } })()}
                          </span>
                          <span className="script-item-badge badge-amber" style={{fontSize: 10, padding: '1px 6px', marginLeft: 6}}>
                            {d.model_config_type === 'json' ? '自定义模型' : (() => { try { const mc = JSON.parse(d.model_config); const m = models.find(m => m.model_id === mc.model_id); return m ? `已有模型·${m.name}` : '已有模型'; } catch { return '已有模型'; } })()}
                          </span>
                          {d.tags && d.tags.split(',').map((t, i) => {
                            const tag = t.trim();
                            if (!tag) return null;
                            const colors = ['#22c55e','#3b82f6','#eab308','#a855f7','#ef4444','#ec4899','#14b8a6'];
                            return <span key={i} style={{fontSize: 10, padding: '1px 6px', borderRadius: 3, marginLeft: 4,
                              background: colors[i % colors.length] + '22', color: colors[i % colors.length]}}>{tag}</span>;
                          })}
                        </div>
                        <div className="inspection-card-detail" style={{fontSize: 11, color: 'var(--text-3)'}}>
                          {d.created_by && <><i className="bi bi-person" style={{marginRight: 4}}/>{d.created_by}</>}
                          <span style={{marginLeft: 12}}><i className="bi bi-clock" style={{marginRight: 4}}/>{d.created_at}</span>
                        </div>
                        <div style={{display: 'flex', gap: 4, marginTop: 4}}>
                          <span className="script-item-badge" style={{fontSize: 10, padding: '1px 6px', background: d.schedule ? 'rgba(16,185,129,0.12)' : 'rgba(245,158,11,0.12)', color: d.schedule ? '#10b981' : '#d97706'}}>{d.schedule ? `周期执行 · ${d.schedule}` : '手动执行'}</span>
                          {d.status === 'running' ? (
                            <span className="script-item-badge badge-yellow">
                              <span className="spinner-ring" style={{marginRight:2}}/> 执行中
                            </span>
                          ) : d.status === 'success' ? (
                            <span className="script-item-badge badge-green">成功</span>
                          ) : d.status === 'failed' ? (
                            <span className="script-item-badge badge-red">失败</span>
                          ) : (
                            <span className="script-item-badge" style={{background: 'var(--surface-3)', color: 'var(--text-3)'}}>待执行</span>
                          )}
                          <span style={{fontSize: 11, color: 'var(--text-3)'}}>
                            {d.schedule && d.enabled !== false && <><i className="bi bi-clock" style={{marginRight: 2}}/>下次: {d.next_run_at || '计算中...'}</>}
                          </span>
                        </div>
                      </div>
                      <div className="inspection-card-actions" onClick={e => e.stopPropagation()}>
                        <button className="btn" onClick={() => handleRun(d.id)} title="立即执行"
                          disabled={d.status === 'running'}
                          style={{fontSize: 12, padding: '4px 8px', background: 'none', gap: 2, color: d.status === 'running' ? 'rgb(217, 119, 6)' : 'var(--text)', opacity: d.status === 'running' ? 1 : undefined}}>
                          {d.status === 'running' ? <><i className="bi bi-arrow-repeat spin"/>执行中</> : <><i className="bi bi-play-fill" style={{color: 'rgb(34, 197, 94)'}}/>执行</>}
                        </button>
                        {d.schedule && (
                          <div onClick={e => { e.stopPropagation(); canSchedule && handleToggleEnabled(d); }}
                            style={{width: 28, height: 16, borderRadius: 8, cursor: canSchedule ? 'pointer' : 'not-allowed', position: 'relative', flexShrink: 0,
                              background: d.enabled !== false ? '#22c55e' : '#d1d5db', transition: 'background 0.2s', opacity: canSchedule ? 1 : 0.5}}>
                            <div style={{width: 12, height: 12, borderRadius: '50%', background: '#fff',
                              position: 'absolute', top: 2, left: d.enabled !== false ? 14 : 2,
                              transition: 'left 0.2s', boxShadow: '0 1px 2px rgba(0,0,0,0.2)'}}/>
                          </div>
                        )}
                        <button className="btn" onClick={() => handleEdit(d)} title="编辑"
                          disabled={!canUpdate}
                          style={{fontSize: 12, padding: '4px 8px', background: 'none', color: 'var(--text)'}}>
                          <i className="bi bi-pencil" style={{color: 'rgb(107, 114, 128)'}}/> 编辑
                        </button>
                        <button className="btn" onClick={() => handleDelete(d.id)} title="删除"
                          disabled={!canDelete}
                          style={{fontSize: 12, padding: '4px 8px', background: 'none', color: '#ef4444'}}>
                          <i className="bi bi-trash-fill"/> 删除
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
              ) : (
                <div className="script-list-container">
                  <div className="script-card-list">
                    {paginated.map((d, index) => (
                      <div key={d.id} className="script-item" style={{animationDelay: `${0.04 * index}s`, cursor: 'pointer'}} onClick={() => handleShowDetail(d.id)}>
                        <div className="script-item-row-top">
                          <span className="script-item-name">
                            <i className={ASSET_TYPES.find(t => t.key === d.data_source_type)?.icon || 'bi bi-zoom-in'}
                              style={{fontSize: 16, verticalAlign: 'middle', marginRight: 6}}/>
                            {d.name}
                          </span>
                          <span className="script-item-badge badge-yellow">
                            {d.data_source_type === 'api' ? 'API' : (() => { try { const cfg = JSON.parse(d.data_source_config); const s = scripts.find(s => s.id === cfg.script_id); return s ? scriptTypeLabel(s.type) : '脚本'; } catch { return '脚本'; } })()}
                          </span>
                          <span className="script-item-badge badge-amber">
                            {d.model_config_type === 'json' ? '自定义模型' : (() => { try { const mc = JSON.parse(d.model_config); const m = models.find(m => m.model_id === mc.model_id); return m ? `已有模型·${m.name}` : '已有模型'; } catch { return '已有模型'; } })()}
                          </span>
                          {d.tags && d.tags.split(',').map((t, i) => {
                            const tag = t.trim();
                            if (!tag) return null;
                            const colors = ['#22c55e','#3b82f6','#eab308','#a855f7','#ef4444','#ec4899','#14b8a6'];
                            return <span key={i} style={{fontSize: 10, padding: '1px 6px', borderRadius: 3, marginLeft: 4,
                              background: colors[i % colors.length] + '22', color: colors[i % colors.length]}}>{tag}</span>;
                          })}
                        </div>
                        <div className="script-item-row-bottom">
                          <span className="script-item-desc" style={{display: 'flex', alignItems: 'center', gap: 6}}>
                            <span className="script-item-badge" style={{fontSize: 10, padding: '1px 8px', background: d.schedule ? 'rgba(16,185,129,0.12)' : 'rgba(245,158,11,0.12)', color: d.schedule ? '#10b981' : '#d97706'}}>{d.schedule ? `周期执行 · ${d.schedule}` : '手动执行'}</span>
                            {d.status === 'running' ? (
                              <span className="script-item-badge badge-yellow">
                                <span className="spinner-ring" style={{marginRight:2}}/> 执行中
                              </span>
                            ) : d.status === 'success' ? (
                              <span className="script-item-badge badge-green">成功</span>
                            ) : d.status === 'failed' ? (
                              <span className="script-item-badge badge-red">失败</span>
                            ) : (
                              <span className="script-item-badge" style={{background: 'var(--surface-3)', color: 'var(--text-3)'}}>待执行</span>
                            )}
                            <span style={{fontSize: 11, color: 'var(--text-3)', whiteSpace: 'nowrap'}}>
{d.schedule && d.enabled !== false && <><i className="bi bi-clock" style={{marginRight: 2}}/>下次: {d.next_run_at || '计算中...'}</>}
                              {d.created_by && <><i className="bi bi-person" style={{marginLeft: 8, marginRight: 2}}/>{d.created_by}</>}
                              <i className="bi bi-clock" style={{marginLeft: 8, marginRight: 2}}/>{d.created_at}
                            </span>
                          </span>
                          <div className="script-item-meta">
                            <div className="script-item-meta-cell script-item-actions">
                              <button className="btn-sm ts" style={{fontSize: 12, color: d.status === 'running' ? 'rgb(217, 119, 6)' : undefined, opacity: d.status === 'running' ? 1 : undefined}}
                                onClick={e => { e.stopPropagation(); handleRun(d.id); }} disabled={d.status === 'running'}>
                                {d.status === 'running' ? <><i className="bi bi-arrow-repeat spin" style={{marginRight: 2}}/> 执行中</> : '▶ 执行'}
                              </button>
                              {d.schedule && (
                                <div onClick={e => { e.stopPropagation(); canSchedule && handleToggleEnabled(d); }}
                                  style={{width: 28, height: 16, borderRadius: 8, cursor: canSchedule ? 'pointer' : 'not-allowed', position: 'relative', flexShrink: 0, marginLeft: 4,
                                    background: d.enabled !== false ? '#22c55e' : '#d1d5db', transition: 'background 0.2s', opacity: canSchedule ? 1 : 0.5}}>
                                  <div style={{width: 12, height: 12, borderRadius: '50%', background: '#fff',
                                    position: 'absolute', top: 2, left: d.enabled !== false ? 14 : 2,
                                    transition: 'left 0.2s', boxShadow: '0 1px 2px rgba(0,0,0,0.2)'}}/>
                                </div>
                              )}
                              <button className="btn-icon" style={{fontSize: 12, marginLeft: 4, opacity: canUpdate ? 1 : 0.5}}
                                onClick={e => { e.stopPropagation(); handleEdit(d); }} disabled={!canUpdate}>
                                <i className="bi bi-pencil"/>
                              </button>
                              <button className="btn-icon" style={{fontSize: 12, marginLeft: 4, opacity: canDelete ? 1 : 0.5}}
                                onClick={e => { e.stopPropagation(); handleDelete(d.id); }} disabled={!canDelete}>
                                <i className="bi bi-trash"/>
                              </button>
                            </div>
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
            {filtered.length > 0 && (
              <div className="pagination script-fixed-pagination">
                <span className="pagination-info">共 {filtered.length} 条，第 {currentPage}/{totalPages} 页</span>
                <select value={pageSize}
                  onChange={e => { const v = Number(e.target.value); setCurrentPage(1); setPageSize(v); localStorage.setItem('assetDiscoveryPageSize', String(v)); }}>
                  <option value={5}>5 条</option>
                  <option value={10}>10 条</option>
                  <option value={20}>20 条</option>
                  <option value={50}>50 条</option>
                  <option value={100}>100 条</option>
                </select>
                <div>
                  <button className="btn-sm" disabled={currentPage <= 1}
                    onClick={() => setCurrentPage(p => p - 1)}>上一页</button>
                  <button className="btn-sm" style={{marginLeft: 8}}
                    disabled={currentPage >= totalPages}
                    onClick={() => setCurrentPage(p => p + 1)}>下一页</button>
                </div>
              </div>
            )}
        </div>
      </div>

      {showDrawer && (
        <DiscoveryDrawer
          discovery={editing}
          scripts={scripts}
          models={models}
          onSave={handleSave}
          onClose={() => { setShowDrawer(false); setEditing(null); }}
          canSchedule={canSchedule}
        />
      )}

      {detailAssetFindId && (
        <div className="inspect-drawer-overlay">
          <div className="inspect-drawer" style={{width: 720}} onClick={e => e.stopPropagation()}>
            <div className="inspect-drawer-header">
              <h3>执行记录</h3>
              <button className="inspect-drawer-close" onClick={() => setDetailAssetFindId(null)}>✕</button>
            </div>
            <div className="inspect-drawer-body">
              {detailLoading ? (
                <div className="loading-container"><div className="loading-spinner"/><p>加载中...</p></div>
              ) : detailRecords.length === 0 ? (
                <div className="empty-state">
                  <div className="empty-icon"><i className="bi bi-clock-history"/></div>
                  <h3>暂无执行记录</h3>
                  <p>点击"立即执行"开始资产发现</p>
                </div>
              ) : (
                <div style={{display: 'flex', flexDirection: 'column', gap: 16}}>
                  {detailRecords.map(rec => {
                    const steps = rec.steps_result || [];
                    return (
                      <div key={rec.id} className="policy-template-card" style={{padding: 14}}>
                        <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 10}}>
                          <div style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                            <span className={`task-status-chip ${rec.status === 'success' || rec.status === 'completed' ? 'enabled' : rec.status === 'failed' ? 'disabled' : 'running'}`}>
                              {rec.status === 'success' || rec.status === 'completed' ? '成功' : rec.status === 'failed' ? '失败' : '运行中'}
                            </span>
                            <span style={{fontSize: 12, color: 'var(--text-3)'}}>{rec.started_at}</span>
                            <span style={{fontSize: 12, color: 'var(--text-3)'}}>{rec.duration_ms > 0 ? `${(rec.duration_ms / 1000).toFixed(1)}s` : ''}</span>
                          </div>
                          <span className="script-item-badge" style={{fontSize: 10}}>{rec.source_type === 'scheduler' ? '周期执行' : '手动执行'}</span>
                        </div>

                        <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                          {steps.length > 0 ? steps.map(s => {
                            const stepKey = `${rec.id}-${s.step}`;
                            const isExpanded = expandedSteps.has(stepKey);
                            let displayMsg = s.message || '';
                            let hostResults = null;
                            if (s.message) {
                              try {
                                const parsed = JSON.parse(s.message);
                                if (parsed && parsed.summary) {
                                  displayMsg = parsed.summary;
                                  hostResults = parsed.host_results;
                                }
                              } catch {}
                            }
                            const hasDetails = hostResults && hostResults.length > 0;
                            return (
                              <div key={s.step}>
                                <div onClick={() => hasDetails && toggleStepExpand(rec.id, s.step)} style={{
                                  display: 'flex', alignItems: 'flex-start', gap: 10,
                                  padding: '8px 10px', borderRadius: 6,
                                  cursor: hasDetails ? 'pointer' : 'default',
                                  background: s.status === 'success' ? 'rgba(34,197,94,0.06)' : s.status === 'failed' ? 'rgba(239,68,68,0.06)' : 'rgba(107,114,128,0.06)',
                                  border: `1px solid ${s.status === 'success' ? 'rgba(34,197,94,0.2)' : s.status === 'failed' ? 'rgba(239,68,68,0.2)' : 'rgba(107,114,128,0.2)'}`,
                                }}>
                                  <div style={{
                                    width: 20, height: 20, borderRadius: '50%', flexShrink: 0,
                                    display: 'flex', alignItems: 'center', justifyContent: 'center',
                                    fontSize: 11, fontWeight: 700,
                                    background: s.status === 'success' ? 'rgba(34,197,94,0.15)' : s.status === 'failed' ? 'rgba(239,68,68,0.15)' : 'rgba(107,114,128,0.15)',
                                    color: s.status === 'success' ? '#22c55e' : s.status === 'failed' ? '#ef4444' : '#6b7280',
                                  }}>{s.step}</div>
                                  <div style={{flex: 1, minWidth: 0}}>
                                    <div style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', marginBottom: 2}}>
                                      {s.name}
                                      {hasDetails && <i className={`bi bi-chevron-${isExpanded ? 'up' : 'down'}`} style={{marginLeft: 6, fontSize: 10, color: 'var(--text-3)'}}/>}
                                    </div>
                                    <div style={{fontSize: 12, color: 'var(--text-2)', wordBreak: 'break-all'}}>{displayMsg}</div>
                                  </div>
                                  <span className={`script-item-badge ${s.status === 'success' ? 'badge-green' : s.status === 'failed' ? 'badge-red' : ''}`}
                                    style={{flexShrink: 0, fontSize: 10, opacity: s.status === 'skipped' ? 0.5 : 1}}>
                                    {s.status === 'success' ? '✓ 成功' : s.status === 'failed' ? '✗ 失败' : s.status === 'skipped' ? '— 跳过' : '...'}
                                  </span>
                                </div>
                                {isExpanded && hasDetails && (
                                  <div style={{marginTop: 6, marginLeft: 30, display: 'flex', flexDirection: 'column', gap: 6}}>
                                    {hostResults.map((hr, idx) => (
                                      <div key={idx} style={{
                                        padding: '8px 10px', borderRadius: 6, fontSize: 12,
                                        background: hr.status === 'completed' ? 'rgba(34,197,94,0.04)' : 'rgba(239,68,68,0.04)',
                                        border: `1px solid ${hr.status === 'completed' ? 'rgba(34,197,94,0.15)' : 'rgba(239,68,68,0.15)'}`,
                                      }}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 4}}>
                                          <i className="bi bi-laptop-fill" style={{fontSize: 12}}/>
                                          <span style={{fontWeight: 600}}>{hr.host_name || hr.host_id}</span>
                                          {hr.host_ip && <span style={{color: 'var(--text-3)'}}>({hr.host_ip})</span>}
                                          <span className={`script-item-badge ${hr.status === 'completed' ? 'badge-green' : 'badge-red'}`}
                                            style={{fontSize: 9, padding: '1px 6px'}}>
                                            {hr.status === 'completed' ? '成功' : '失败'}
                                          </span>
                                        </div>
                                        {hr.output && (
                                          <pre style={{margin: '4px 0', fontSize: 11, color: 'var(--text-2)', maxHeight: 100, overflow: 'auto',
                                            background: 'var(--surface)', padding: 6, borderRadius: 4, whiteSpace: 'pre-wrap', wordBreak: 'break-all'}}>{hr.output}</pre>
                                        )}
                                        {hr.error && (
                                          <div style={{margin: '4px 0', color: '#ef4444', fontSize: 11}}>
                                            <i className="bi bi-x-circle" style={{marginRight: 4}}/>{hr.error}
                                          </div>
                                        )}
                                        {hr.return_code !== 0 && (
                                          <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 2}}>返回码: {hr.return_code}</div>
                                        )}
                                      </div>
                                    ))}
                                  </div>
                                )}
                              </div>
                            );
                          }) : (
                            <div style={{fontSize: 12, color: 'var(--text-3)', padding: '8px 0'}}>暂无详细步骤信息</div>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
            <div className="inspect-drawer-footer">
              <div className="pagination" style={{margin: 0}}>
                <span className="pagination-info">共 {detailTotal} 条，第 {detailPage}/{detailTotalPages} 页</span>
                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                  <select className="form-select form-select-sm" style={{fontSize: 12, height: 28}}
                    value={detailPageSize} onChange={e => { const v = parseInt(e.target.value); setDetailPageSize(v); loadDetailRecords(detailAssetFindId, 1, v); }}>
                    <option value={5}>5条</option>
                    <option value={10}>10条</option>
                    <option value={20}>20条</option>
                    <option value={50}>50条</option>
                  </select>
                  <button className="btn-sm" disabled={detailPage <= 1}
                    onClick={() => loadDetailRecords(detailAssetFindId, detailPage - 1, detailPageSize)}>上一页</button>
                  <button className="btn-sm" style={{marginLeft: 4}} disabled={detailPage >= detailTotalPages}
                    onClick={() => loadDetailRecords(detailAssetFindId, detailPage + 1, detailPageSize)}>下一页</button>
                </div>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
