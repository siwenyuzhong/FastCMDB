import React, {useState, useEffect, useRef} from 'react';
import {Navigate, useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {loadConfig, getFlaskApiBase, getCmdbApiBase, getMonitorApiBase} from '../config';
import {getStoredAuthToken} from '../api';
import AppSidebar from '../components/AppSidebar';
import Modal from '../components/Modal';
import {useToast} from '../components/Toast';
import pythonLogo from '../img/python.png';
import shellLogo from '../img/shell.png';
import windowsLogo from '../img/windows.svg';
import feishuIcon from '../img/feishu.png';
import dingtalkIcon from '../img/dingding.png';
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
import NoPermissionPage from '../components/NoPermissionPage';

let _apiBase = '';
loadConfig().then(() => { _apiBase = getMonitorApiBase(); });
function api(path) { return _apiBase + path; }

const TARGET_TYPES = [
  {key: 'ssh', label: 'SSH', icon: 'bi bi-terminal'},
  {key: 'winrm', label: 'WinRM', icon: 'bi bi-windows'},
  {key: 'agent', label: 'Agent', icon: 'bi bi-cpu'},
];

const NOTIFY_TYPES = [
  {key: 'email', label: '邮件', icon: <i className="bi bi-envelope" style={{color: '#3b82f6'}}/>, color: '#3b82f6'},
  {key: 'wechat', label: '企业微信', icon: <i className="bi bi-wechat" style={{color: '#22c55e'}}/>, color: '#22c55e'},
  {key: 'feishu', label: '飞书', icon: <img src={feishuIcon} alt="飞书" style={{width: 12, height: 12}}/>, color: '#3370FF'},
  {key: 'dingtalk', label: '钉钉', icon: <img src={dingtalkIcon} alt="钉钉" style={{width: 12, height: 12}}/>, color: '#0089FF'},
];
const typeMap = Object.fromEntries(NOTIFY_TYPES.map(t => [t.key, t]));

const DEFAULT_CHECKS = [
  {name: 'CPU 负载', command: 'uptime'},
  {name: '内存使用', command: 'free -h'},
  {name: '磁盘空间', command: 'df -h'},
  {name: '系统信息', command: 'uname -a'},
];

const statusMeta = {
  pending: {label: '待执行', cls: 'badge-gray'},
  running: {label: '执行中', cls: 'badge-yellow'},
  completed: {label: '已完成', cls: 'badge-green'},
  failed: {label: '失败', cls: 'badge-red'},
};

export default function InspectionCenter() {
  const navigate = useNavigate();
  const toast = useToast();
  const {theme, toggleTheme} = useTheme();
  const {user, logout} = useAuth();
  const [noPermission, setNoPermission] = useState(null);
  const [canCreate, setCanCreate] = useState(false);
  const [canUpdate, setCanUpdate] = useState(false);
  const [canDelete, setCanDelete] = useState(false);
  const [canExecute, setCanExecute] = useState(false);
  const [canSchedule, setCanSchedule] = useState(false);
  const [canDownloadReport, setCanDownloadReport] = useState(false);
  const [cmdbBase, setCmdbBase] = useState('');
  const [tasks, setTasks] = useState([]);
  const [loading, setLoading] = useState(true);
  const [showForm, setShowForm] = useState(false);
  const [detail, setDetail] = useState(null);
  const [editingTask, setEditingTask] = useState(null);
  const [activeResultTab, setActiveResultTab] = useState({});
  const [aiStates, setAiStates] = useState({});
  const [searchQuery, setSearchQuery] = useState('');
  const searchTimerRef = useRef(null);
  const [page, setPage] = useState(1);
  const [totalPages, setTotalPages] = useState(1);
  const [total, setTotal] = useState(0);
  const [perPage, setPerPage] = useState(() => {
    const saved = Number(localStorage.getItem('inspectionPerPage'));
    return [10, 20, 50, 100].includes(saved) ? saved : 20;
  });
  const [showHostPicker, setShowHostPicker] = useState(false);
  const [hosts, setHosts] = useState([]);
  const [selectedHostIds, setSelectedHostIds] = useState(new Set());
  const [loadingHosts, setLoadingHosts] = useState(false);
  const [hostSearchText, setHostSearchText] = useState('');
  const [agents, setAgents] = useState([]);
  const [agentsLoading, setAgentsLoading] = useState(false);
  const [selectedAgentIds, setSelectedAgentIds] = useState(new Set());
  const [showAgentPicker, setShowAgentPicker] = useState(false);
  const [agentSearchText, setAgentSearchText] = useState('');
  const [form, setForm] = useState({
    name: '', target_type: 'ssh', targets: '', config: JSON.stringify({checks: DEFAULT_CHECKS, timeout: 300}), report_template_id: '', schedule: 'manual', shard_id: 0,
  });
  const [reportTemplatesForTask, setReportTemplatesForTask] = useState([]);
  const [expandedDates, setExpandedDates] = useState({});
  const resolvedTargetsRef = useRef([]);
  const [showToolPicker, setShowToolPicker] = useState(false);
  const [tools, setTools] = useState([]);
  const [loadingTools, setLoadingTools] = useState(false);
  const [selectedToolIds, setSelectedToolIds] = useState(new Set());
  const [toolSearchText, setToolSearchText] = useState('');
  const [configTab, setConfigTab] = useState('manual');
  const [suites, setSuites] = useState([]);
  const [loadingSuites, setLoadingSuites] = useState(false);
  const [selectedSuiteId, setSelectedSuiteId] = useState(null);
  const [suiteSearchText, setSuiteSearchText] = useState('');
  const [extraParams, setExtraParams] = useState({mysql_credentials: [{host: '127.0.0.1', port: '3306', user: '', password: ''}], sql_query: ''});
  const [toolParams, setToolParams] = useState({});
  const [showRawConfig, setShowRawConfig] = useState(false);
  const [viewMode, setViewMode] = useState(() => localStorage.getItem('inspectionViewMode') || 'card');
  const handleViewMode = (mode) => {
    setViewMode(mode);
    localStorage.setItem('inspectionViewMode', mode);
  };
  const [showPolicy, setShowPolicy] = useState(false);
  const [allTemplates, setAllTemplates] = useState([]);
  const [policyTab, setPolicyTab] = useState('preset');
  const [editingTemplate, setEditingTemplate] = useState(null);
  const [templateForm, setTemplateForm] = useState({name: '', description: '', checks: [{name: '', command: ''}]});
  const [expandedTemplate, setExpandedTemplate] = useState(null);
  const [showReportModal, setShowReportModal] = useState(false);
  const [reportTemplates, setReportTemplates] = useState([]);
  const [editingReport, setEditingReport] = useState(null);
  const [reportForm, setReportForm] = useState({name: '', description: '', type: 'html', content: ''});
  const [renderTaskId, setRenderTaskId] = useState('');
  const [renderPreview, setRenderPreview] = useState('');
  const [showVarRef, setShowVarRef] = useState(false);
  const [notifyConfigs, setNotifyConfigs] = useState([]);
  const [selectedNotifyIds, setSelectedNotifyIds] = useState(new Set());

  useEffect(() => {
    loadConfig().then(() => {
      setCmdbBase(getCmdbApiBase());
    });
  }, []);

  useEffect(() => {
    if (!cmdbBase) return;
    (async () => {
      try {
        const headers = getAuthHeaders();
        const [readRes, createRes, updateRes, deleteRes, executeRes, scheduleRes, downloadRes] = await Promise.all([
          fetch(`${cmdbBase}/api/check-permission?resource_type=inspection-center&resource_id=*&permission=inspection-center:read`, {headers}),
          fetch(`${cmdbBase}/api/check-permission?resource_type=inspection-center&resource_id=*&permission=inspection-center:create`, {headers}),
          fetch(`${cmdbBase}/api/check-permission?resource_type=inspection-center&resource_id=*&permission=inspection-center:update`, {headers}),
          fetch(`${cmdbBase}/api/check-permission?resource_type=inspection-center&resource_id=*&permission=inspection-center:delete`, {headers}),
          fetch(`${cmdbBase}/api/check-permission?resource_type=inspection-center&resource_id=*&permission=inspection-center:execute`, {headers}),
          fetch(`${cmdbBase}/api/check-permission?resource_type=inspection-center&resource_id=*&permission=inspection-center:schedule`, {headers}),
          fetch(`${cmdbBase}/api/check-permission?resource_type=inspection-center&resource_id=*&permission=inspection-center:download-report`, {headers}),
        ]);
        for (const r of [readRes, createRes, updateRes, deleteRes, executeRes, scheduleRes, downloadRes]) {
        }
        const [readData, createData, updateData, deleteData, executeData, scheduleData, downloadData] = await Promise.all([
          readRes.json(), createRes.json(), updateRes.json(), deleteRes.json(), executeRes.json(), scheduleRes.json(), downloadRes.json()
        ]);
        if (!readData.allowed) {
          setNoPermission(true);
          setLoading(false);
          return;
        }
        setCanCreate(createData.allowed);
        setCanUpdate(updateData.allowed);
        setCanDelete(deleteData.allowed);
        setCanExecute(executeData.allowed);
        setCanSchedule(scheduleData.allowed);
        setCanDownloadReport(downloadData.allowed);
      } catch (_) {}
    })();
  }, [cmdbBase]);

  const fetchNotifyConfigs = async () => {
    try {
      const res = await fetch(api('/api/monitor/notification-configs'), {headers: getAuthHeaders()});
      if (res.ok) {
        const data = await res.json();
        setNotifyConfigs(data.items || []);
      }
    } catch (e) { console.error('load notify configs:', e); }
  };

  const openNewTemplate = () => {
    setEditingTemplate('new');
    setTemplateForm({name: '', description: '', checks: [{name: '', command: ''}]});
  };

  const openEditTemplate = (tpl) => {
    setEditingTemplate(tpl.id);
    setTemplateForm({name: tpl.name, description: tpl.description || '', checks: [...tpl.checks]});
  };

  const saveTemplate = async () => {
    const checks = templateForm.checks.filter(c => c.name || c.command);
    if (editingTemplate === 'new') {
      const res = await fetch(api('/api/inspection/templates'), {
        method: 'POST', headers: getAuthHeaders(),
        body: JSON.stringify({...templateForm, checks}),
      });
      if (res.ok) {
        const tpl = await res.json();
        setAllTemplates(prev => [tpl, ...prev]);
      }
    } else {
      const res = await fetch(api(`/api/inspection/templates/${editingTemplate}`), {
        method: 'PUT', headers: getAuthHeaders(),
        body: JSON.stringify({...templateForm, checks}),
      });
      if (res.ok) {
        const tpl = await res.json();
        setAllTemplates(prev => prev.map(t => t.id === editingTemplate ? tpl : t));
      }
    }
    setEditingTemplate(null);
  };

  const deleteTemplate = async (id) => {
    if (!window.confirm('确定删除此模板？')) return;
    const res = await fetch(api(`/api/inspection/templates/${id}`), {method: 'DELETE', headers: getAuthHeaders()});
    if (res.ok) setAllTemplates(prev => prev.filter(t => t.id !== id));
  };

  const loadReportTemplates = async () => {
    try {
      const res = await fetch(api('/api/inspection/report-templates'), {headers: getAuthHeaders()});
      if (res.ok) {
        const data = await res.json();
        setReportTemplates(data.templates || []);
      }
    } catch (e) {
      console.error('load report templates:', e);
    }
  };

  const openNewReport = () => {
    setEditingReport('new');
    setReportForm({name: '', description: '', type: 'html', content: ''});
  };

  const openEditReport = (tpl) => {
    setEditingReport(tpl.id);
    setReportForm({name: tpl.name, description: tpl.description || '', type: tpl.type || 'html', content: tpl.content || ''});
  };

  const saveReportTemplate = async () => {
    if (editingReport === 'new') {
      const res = await fetch(api('/api/inspection/report-templates'), {
        method: 'POST', headers: getAuthHeaders(),
        body: JSON.stringify(reportForm),
      });
      if (res.ok) {
        const tpl = await res.json();
        setReportTemplates(prev => [tpl, ...prev]);
      }
    } else {
      const res = await fetch(api(`/api/inspection/report-templates/${editingReport}`), {
        method: 'PUT', headers: getAuthHeaders(),
        body: JSON.stringify(reportForm),
      });
      if (res.ok) {
        const tpl = await res.json();
        setReportTemplates(prev => prev.map(t => t.id === editingReport ? tpl : t));
      }
    }
    setEditingReport(null);
  };

  const deleteReportTemplate = async (id) => {
    if (!window.confirm('确定删除此报告模板？')) return;
    const res = await fetch(api(`/api/inspection/report-templates/${id}`), {method: 'DELETE', headers: getAuthHeaders()});
    if (res.ok) setReportTemplates(prev => prev.filter(t => t.id !== id));
  };

  const previewRender = async (content, type) => {
    if (!renderTaskId) { alert('请先选择一个巡检任务作为变量来源'); return; }
    const win = window.open('', '_blank');
    if (!win) { alert('浏览器阻止了弹出窗口，请允许弹出窗口后重试'); return; }
    win.document.write('<html><head><title>加载中...</title></head><body style="display:flex;align-items:center;justify-content:center;height:100vh;font-family:sans-serif;color:#999;"><p>报告生成中...</p></body></html>');
    try {
      const res = await fetch(api('/api/inspection/report-templates/render'), {
        method: 'POST', headers: getAuthHeaders(),
        body: JSON.stringify({task_id: renderTaskId, content, type: type || ''}),
      });
      if (!res.ok) {
        const err = await res.json().catch(() => ({error: res.statusText}));
        win.document.open();
        win.document.write(`<html><body style="font-family:sans-serif;padding:40px;"><h2 style="color:#ef4444;">生成失败</h2><p>${err.error || '未知错误'}</p></body></html>`);
        win.document.close();
        return;
      }
      const html = await res.text();
      setRenderPreview(html);
      win.document.open();
      win.document.write(html);
      win.document.close();
    } catch (e) {
      win.document.open();
      win.document.write(`<html><body style="font-family:sans-serif;padding:40px;"><h2 style="color:#ef4444;">请求异常</h2><p>${e.message}</p></body></html>`);
      win.document.close();
    }
  };

  const generateReport = async (templateId) => {
    if (!renderTaskId) { alert('请先选择一个巡检任务作为变量来源'); return; }
    try {
      const res = await fetch(api('/api/inspection/report-templates/render'), {
        method: 'POST', headers: getAuthHeaders(),
        body: JSON.stringify({task_id: renderTaskId, template_id: templateId}),
      });
      if (!res.ok) {
        const err = await res.json().catch(() => ({error: res.statusText}));
        alert('生成报告失败: ' + (err.error || '未知错误'));
        return;
      }
      const html = await res.text();
      const blob = new Blob([html], {type: 'text/html;charset=utf-8'});
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `巡检报告_${renderTaskId.slice(0, 8)}.html`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
    } catch (e) {
      alert('生成报告异常: ' + e.message);
    }
  };

  const downloadResultReport = (r, format) => {
    if (!canDownloadReport) {
      alert('无权限下载巡检报告');
      return;
    }
    const escHtml = (s) => (s || '').replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
    const dateStr = (r.created_at || '').slice(0, 10).replace(/-/g, '');
    const title = `巡检报告_${(r.target || 'unknown').replace(/\./g, '_')}_${dateStr}`;
    const body = `
      <h1>${escHtml(r.target)} 巡检报告</h1>
      <div class="meta">状态: ${r.status} | 时间: ${r.created_at} | 执行人: ${r.executed_by || '-'}</div>
      <hr/>
      <h2>巡检输出</h2>
      <pre>${escHtml(r.output || r.error_msg || '无输出')}</pre>
      ${r.ai_analysis ? `<hr/><h2>AI分析结果</h2><pre>${escHtml(r.ai_analysis)}</pre>` : ''}
      ${r.ai_suggestion ? `<hr/><h2>AI修复建议</h2><pre>${escHtml(r.ai_suggestion)}</pre>` : ''}
    `;
    const html = `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><title>${title}</title>
<style>body{font-family:-apple-system,BlinkMacSystemFont,sans-serif;padding:20px;color:#333;max-width:960px;margin:0 auto}
h1{color:#1e293b;font-size:20px;border-bottom:2px solid #3b82f6;padding-bottom:8px}
.meta{font-size:13px;color:#64748b;margin:8px 0 16px}
h2{font-size:16px;color:#334155;margin:16px 0 8px}
pre{font-size:12px;background:#f1f5f9;padding:12px;border-radius:6px;overflow:auto;white-space:pre-wrap;word-break:break-all;line-height:1.5}
hr{border:none;border-top:1px solid #e2e8f0;margin:16px 0}
@media print{body{padding:10px}h1{font-size:16px}pre{font-size:10px}}</style></head><body>${body}</body></html>`;
    if (format === 'pdf') {
      Promise.all([
        import('jspdf'),
        import('html2canvas'),
      ]).then(([{default: jsPDF}, {default: html2canvas}]) => {
        const div = document.createElement('div');
        div.innerHTML = `<div style="font-family:-apple-system,BlinkMacSystemFont,sans-serif;padding:30px;color:#333;background:#fff;width:750px">
<h1 style="color:#1e293b;font-size:22px;border-bottom:2px solid #3b82f6;padding-bottom:10px">${escHtml(r.target)} 巡检报告</h1>
<div style="font-size:13px;color:#64748b;margin:10px 0 20px">状态: ${r.status} | 时间: ${r.created_at} | 执行人: ${r.executed_by || '-'}</div>
<hr style="border:none;border-top:1px solid #e2e8f0;margin:16px 0"/>
<h2 style="font-size:16px;color:#334155;margin:16px 0 8px">巡检输出</h2>
<pre style="font-size:12px;background:#f1f5f9;padding:16px;border-radius:6px;white-space:pre-wrap;word-break:break-all;line-height:1.6">${escHtml(r.output || r.error_msg || '无输出')}</pre>
${r.ai_analysis ? `<hr style="border:none;border-top:1px solid #e2e8f0;margin:16px 0"/><h2 style="font-size:16px;color:#334155;margin:16px 0 8px">AI分析结果</h2><pre style="font-size:12px;background:#f1f5f9;padding:16px;border-radius:6px;white-space:pre-wrap;word-break:break-all;line-height:1.6">${escHtml(r.ai_analysis)}</pre>` : ''}
${r.ai_suggestion ? `<hr style="border:none;border-top:1px solid #e2e8f0;margin:16px 0"/><h2 style="font-size:16px;color:#334155;margin:16px 0 8px">AI修复建议</h2><pre style="font-size:12px;background:#f1f5f9;padding:16px;border-radius:6px;white-space:pre-wrap;word-break:break-all;line-height:1.6">${escHtml(r.ai_suggestion)}</pre>` : ''}
</div>`;
        div.style.position = 'fixed'; div.style.left = '-9999px'; div.style.top = '0';
        document.body.appendChild(div);
        setTimeout(() => {
          html2canvas(div, {scale: 2, useCORS: true, logging: false, width: 810, backgroundColor: '#ffffff'}).then(canvas => {
            const imgData = canvas.toDataURL('image/jpeg', 0.95);
            const pdf = new jsPDF('p', 'mm', 'a4');
            const pdfW = pdf.internal.pageSize.getWidth();
            const pdfH = (canvas.height * pdfW) / canvas.width;
            let heightLeft = pdfH;
            let position = 0;
            const pageH = pdf.internal.pageSize.getHeight();
            pdf.addImage(imgData, 'JPEG', 0, position, pdfW, pdfH);
            heightLeft -= pageH;
            while (heightLeft > 0) {
              position = heightLeft - pdfH;
              pdf.addPage();
              pdf.addImage(imgData, 'JPEG', 0, position, pdfW, pdfH);
              heightLeft -= pageH;
            }
            pdf.save(title + '.pdf');
            document.body.removeChild(div);
          });
        }, 300);
      });
      return;
    }
    const mime = format === 'doc' ? 'application/msword' : 'text/html;charset=utf-8';
    const ext = format === 'doc' ? '.doc' : '.html';
    const blob = new Blob([html], {type: mime});
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = title + ext;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  };

  const applyTemplate = (tpl) => {
    const checks = (tpl.checks || []).map(c => ({name: c.name, command: c.command}));
    setForm({name: '', target_type: 'ssh', targets: '', config: JSON.stringify({checks, timeout: 300}, null, 2), schedule: 'manual', shard_id: 0});
    setEditingTask(null);
    setSelectedToolIds(new Set());
    setConfigTab('manual');
    setShowPolicy(false);
    setShowForm(true);
  };

  const addCheckRow = () => setTemplateForm(prev => ({...prev, checks: [...prev.checks, {name: '', command: ''}]}));
  const updateCheck = (i, field, value) => setTemplateForm(prev => {
    const checks = [...prev.checks];
    checks[i] = {...checks[i], [field]: value};
    return {...prev, checks};
  });
  const removeCheck = (i) => setTemplateForm(prev => ({...prev, checks: prev.checks.filter((_, idx) => idx !== i)}));

  const getAuthHeaders = () => {
    const token = getStoredAuthToken();
    return token ? {Authorization: `Bearer ${token}`, 'Content-Type': 'application/json'} : {'Content-Type': 'application/json'};
  };

  const fetchHosts = async () => {
    setLoadingHosts(true);
    try {
      const cmdbBase = getCmdbApiBase();
      const allHosts = [];
      const firstRes = await fetch(`${cmdbBase}/api/hosts?per_page=50&page=1&host_type=linux,windows`, {headers: getAuthHeaders()});
      if (!firstRes.ok) return;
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
    } catch (e) {
      console.error('fetch hosts:', e);
    } finally {
      setLoadingHosts(false);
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
      const target = {host: host.ip_address, port: host.port, user: host.username, auth_type: host.auth_type};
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
      } catch (e) { /* leave fields for user to fill */ }
      targets.push(target);
    }
    // store real targets for submission, display masked in JSON
    resolvedTargetsRef.current = targets;
    const masked = targets.map(t => {
      const m = {...t};
      if (m.password) m.password = '******';
      if (m.key_file) m.key_file = '******';
      return m;
    });
    setForm({...form, targets: JSON.stringify(masked, null, 2)});
    setShowHostPicker(false);
  };

  const filteredHosts = hosts.filter(h =>
    h.name.toLowerCase().includes(hostSearchText.toLowerCase()) ||
    h.ip_address.toLowerCase().includes(hostSearchText.toLowerCase())
  );

  const selectedHosts = hosts.filter(h => selectedHostIds.has(h.id));

  const fetchAgents = async () => {
    setAgentsLoading(true);
    try {
      const cmdbBase = getCmdbApiBase();
      const r = await fetch(`${cmdbBase}/api/agents`, {headers: getAuthHeaders()});
      if (r.ok) {
        const data = await r.json();
        setAgents(data.agents || []);
      }
    } catch { } finally { setAgentsLoading(false); }
  };

  const openAgentPicker = () => {
    fetchAgents();
    setSelectedAgentIds(new Set());
    setAgentSearchText('');
    setShowAgentPicker(true);
  };

  const toggleAgent = (id) => {
    setSelectedAgentIds(prev => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const confirmAgents = () => {
    const targets = Array.from(selectedAgentIds).map(aid => ({host: aid}));
    resolvedTargetsRef.current = targets;
    setForm({...form, targets: JSON.stringify(targets, null, 2)});
    setShowAgentPicker(false);
  };

  const onlineAgents = agents.filter(a => a.status === 'online');
  const filteredAgents = agents.filter(a => {
    const q = agentSearchText.toLowerCase();
    if (!q) return true;
    return (a.hostname || '').toLowerCase().includes(q) ||
      (a.ip || '').toLowerCase().includes(q) ||
      (a.os || '').toLowerCase().includes(q);
  });

  const fetchTools = async () => {
    setLoadingTools(true);
    try {
      const cmdbBase = getCmdbApiBase();
      const res = await fetch(`${cmdbBase}/api/scripts?per_page=10000`, {headers: getAuthHeaders()});
      if (res.ok) {
        const data = await res.json();
        const allTools = Array.isArray(data) ? data : (data.items || []);
        setTools(allTools.filter(t => t.category === '巡检工具' && !/linux_inspection|ssh_perf_check/.test(t.name)));
      }
    } catch (e) {
      console.error('fetch tools:', e);
    } finally {
      setLoadingTools(false);
    }
  };

  const openToolPicker = () => {
    fetchTools();
    setSelectedToolIds(new Set());
    setToolParams({});
    setToolSearchText('');
    setShowToolPicker(true);
  };

  const toggleTool = (id) => {
    setSelectedToolIds(prev => {
      const next = new Set(prev);
      if (next.has(id)) {
        next.delete(id);
        setToolParams(p => { const n = {...p}; delete n[id]; return n; });
      } else next.add(id);
      return next;
    });
  };

  const confirmTools = () => {
    const selected = tools.filter(t => selectedToolIds.has(t.id));
    const missing = [];
    for (const t of selected) {
      let params = [];
      try { params = JSON.parse(t.input_params || '[]'); } catch {}
      if (!Array.isArray(params)) continue;
      const values = toolParams[t.id] || {};
      for (const p of params) {
        if (!p.required || p.password_id) continue;
        const val = values[p.name] !== undefined ? values[p.name] : p.default;
        if (val === undefined || val === null || String(val).trim() === '') {
          missing.push({tool: t.name, param: p.name || p.description});
        }
      }
    }
    if (missing.length > 0) {
      alert(`以下工具的必填参数未填写：\n${missing.map(m => `  · ${m.tool} → ${m.param}`).join('\n')}`);
      return;
    }
    const config = buildToolConfig();
    setForm({...form, config});
    setConfigTab('manual');
  };

  const buildToolConfig = () => {
    const selected = tools.filter(t => selectedToolIds.has(t.id));
    const checks = [];
    for (const t of selected) {
      let command = t.content || '';
      const values = toolParams[t.id] || {};
      let params = [];
      try { params = JSON.parse(t.input_params || '[]'); } catch {}
      const paramLines = Array.isArray(params) ? params.filter(p => p.password_id || (values[p.name] !== undefined && values[p.name] !== '')).map(p => {
        const v = p.password_id
          ? `__FASTCMDB_PWD_${p.password_id}__`
          : (values[p.name] !== undefined ? values[p.name] : p.default);
        if (t.type === 'python') return `import os; os.environ[${JSON.stringify(p.name)}] = ${JSON.stringify(v)}`;
        return `export ${p.name}="${String(v).replace(/"/g, '\\"')}"`;
      }) : [];
      const paramBlock = paramLines.length > 0 ? paramLines.join('\n') + '\n' : '';
      if (t.type === 'python') {
        command = `python3 << 'SCRIPTEOF'\n${paramBlock}${command}\nSCRIPTEOF`;
      } else if (t.type === 'shell' || t.type === 'bash') {
        command = `bash << 'SCRIPTEOF'\n${paramBlock}${command}\nSCRIPTEOF`;
      }
      checks.push({name: t.name, command});
    }
    return JSON.stringify({checks, timeout: 300}, null, 2);
  };

  const filteredTools = tools.filter(t =>
    t.name.toLowerCase().includes(toolSearchText.toLowerCase()) ||
    (t.description || '').toLowerCase().includes(toolSearchText.toLowerCase())
  );

  const fetchSuites = async () => {
    setLoadingSuites(true);
    try {
      const res = await fetch(api('/api/inspection/suites'), {headers: getAuthHeaders()});
      if (res.ok) {
        const data = await res.json();
        setSuites(data);
      }
    } catch (_) {}
    setLoadingSuites(false);
  };

  const filteredSuites = suites.filter(s =>
    s.name.toLowerCase().includes(suiteSearchText.toLowerCase()) ||
    (s.description || '').toLowerCase().includes(suiteSearchText.toLowerCase())
  );

  const confirmSuite = () => {
    const suite = suites.find(s => s.id === selectedSuiteId);
    if (!suite) return;
    const cfg = {
      tool_type: suite.tool_type,
      modules: suite.modules,
      timeout: 300,
    };
    if (extraParams.mysql_credentials && extraParams.mysql_credentials.length > 0) {
      cfg.mysql_credentials = extraParams.mysql_credentials.map(c => ({
        host: c.host || '127.0.0.1',
        port: c.port || '3306',
        user: c.user || '',
        password: c.password || '',
      }));
    }
    if (extraParams.sql_query) cfg.sql_query = extraParams.sql_query;
    setForm({...form, config: JSON.stringify(cfg, null, 2)});
    setShowRawConfig(false);
    setConfigTab('manual');
  };

  const loadTasks = async (p, pp, sq) => {
    const p_ = p || page;
    const pp_ = pp || perPage;
    const sq_ = sq !== undefined ? sq : searchQuery;
    try {
      setLoading(true);
      const params = new URLSearchParams({page: p_, per_page: pp_});
      if (sq_) params.set('q', sq_);
      const res = await fetch(api(`/api/inspection/tasks?${params}`), {headers: getAuthHeaders()});
      if (res.status === 403) {
        setNoPermission(true);
        return;
      }
      if (res.ok) {
        setNoPermission(false);
        const data = await res.json();
        setTasks(data.items || []);
        setTotal(data.total || 0);
        setTotalPages(data.pages || 1);
        setPage(data.page || 1);
      }
    } catch (e) {
      console.error('load tasks:', e);
    } finally {
      setLoading(false);
    }
  };

  const loadTemplates = async () => {
    try {
      const res = await fetch(api('/api/inspection/templates'), {headers: getAuthHeaders()});
      if (res.ok) {
        const data = await res.json();
        setAllTemplates(data.templates || []);
      }
    } catch (e) {
      console.error('load templates:', e);
    }
  };

  useEffect(() => { loadTasks(); loadTemplates(); loadReportTemplates(); }, []);

  // Handle deep linking from notification messages
  useEffect(() => {
    if (!loading) {
      const params = new URLSearchParams(window.location.search);
      const taskId = params.get('task_id');
      if (taskId) {
        viewDetail(taskId);
      }
    }
  }, [loading]);

  const editTask = (task) => {
    setEditingTask(task);
    // extract settings from config
    let reportTemplateId = '';
    let notifyIds = new Set();
    try {
      const cfg = JSON.parse(task.config);
      if (cfg.report_template_id) reportTemplateId = cfg.report_template_id;
      if (Array.isArray(cfg.notify_configs)) {
        // Backward compatibility: convert old identifiers to new configId:idx format
        const resolvedIds = cfg.notify_configs.map(id => {
          if (id.includes(':')) return id; // Already new format
          // Try matching by name
          const matchByName = notifyConfigs.find(nc => nc.name === id);
          if (matchByName) return matchByName.id;
          // Try matching by config_type (old format: "email", "wechat", etc.)
          const matchByType = notifyConfigs.find(nc => nc.config_type === id);
          if (matchByType) return matchByType.id;
          return id; // Fallback: keep original
        });
        notifyIds = new Set(resolvedIds);
      }
    } catch (e) { /* ignore */ }
    // mask credentials in the displayed JSON, store real values for submission
    let resolved = [];
    let displayTargets = task.targets;
    try {
      const parsed = JSON.parse(task.targets);
      if (Array.isArray(parsed)) {
        resolved = parsed;
        displayTargets = JSON.stringify(parsed.map(t => {
          const m = {...t};
          if (m.password) m.password = '******';
          if (m.key_file) m.key_file = '******';
          return m;
        }), null, 2);
      }
    } catch (e) { /* keep raw */ }
    resolvedTargetsRef.current = resolved;
    if (task.target_type === 'agent') {
      const agentIds = new Set(resolved.map(t => t.host).filter(Boolean));
      setSelectedAgentIds(agentIds);
    } else {
      setSelectedAgentIds(new Set());
    }
    setForm({
      name: task.name,
      target_type: task.target_type,
      targets: displayTargets,
      config: task.config,
      report_template_id: reportTemplateId,
      schedule: task.schedule || 'manual',
      shard_id: task.shard_id || 0,
    });
    setSelectedToolIds(new Set());
    setSelectedNotifyIds(notifyIds);
    setConfigTab('manual');
    setShowForm(true);
    fetchNotifyConfigs();
  };

  const saveTask = async () => {
    try {
      // embed report_template_id into config JSON
      let configObj;
      try { configObj = JSON.parse(form.config); } catch (e) { configObj = {checks: [], timeout: 300}; }
      if (form.report_template_id) {
        configObj.report_template_id = form.report_template_id;
      } else {
        delete configObj.report_template_id;
      }
      if (selectedNotifyIds.size > 0) {
        configObj.notify_configs = Array.from(selectedNotifyIds);
      } else {
        delete configObj.notify_configs;
      }
      const finalConfig = JSON.stringify(configObj, null, 2);
      // resolve masked credentials if targets came from host picker
      let targetsStr = form.targets;
      if (targetsStr.includes('******') && resolvedTargetsRef.current.length > 0) {
        const masked = JSON.parse(targetsStr);
        const resolved = resolvedTargetsRef.current;
        targetsStr = JSON.stringify(masked.map((m, i) => {
          const r = resolved[i] || {};
          const t = {...m};
          if (t.password === '******' && r.password) t.password = r.password;
          if (t.key_file === '******' && r.key_file) t.key_file = r.key_file;
          return t;
        }), null, 2);
      }
      const shardNum = form.shard_id === '' || form.shard_id == null ? 0 : Number(form.shard_id);
      if (!Number.isInteger(shardNum) || shardNum < 0 || shardNum > 127) {
        toast.error('分片编号需为 0~127 之间的整数');
        return;
      }
      const isEdit = !!editingTask;
      const res = await fetch(isEdit ? api(`/api/inspection/tasks/${editingTask.id}`) : api('/api/inspection/tasks'), {
        method: isEdit ? 'PUT' : 'POST',
        headers: getAuthHeaders(),
        body: JSON.stringify({...form, shard_id: shardNum, config: finalConfig, targets: targetsStr, created_by: user?.username || ''}),
      });
      if (res.ok) {
        const updated = await res.json();
        setShowForm(false);
        setEditingTask(null);
        setForm({name: '', target_type: 'ssh', targets: '', config: JSON.stringify({checks: DEFAULT_CHECKS, timeout: 300}), report_template_id: '', schedule: 'manual', shard_id: 0});
        if (isEdit) {
          const taskData = updated.task || updated;
          setTasks(prev => {
            const idx = prev.findIndex(t => t.id === editingTask.id);
            if (idx === -1) return prev;
            const next = [...prev];
            next[idx] = {...next[idx], ...taskData};
            return next;
          });
        } else {
          loadTasks(1);
        }
      }
    } catch (e) {
      console.error('save task:', e);
    }
  };

  const deleteTask = async (id) => {
    if (!window.confirm('确定删除此巡检任务？')) return;
    try {
      await fetch(api(`/api/inspection/tasks/${id}`), {method: 'DELETE', headers: getAuthHeaders()});
      loadTasks(page > 1 && tasks.length <= 1 ? page - 1 : page);
    } catch (e) {
      console.error('delete task:', e);
    }
  };

  const toggleTaskEnabled = async (task) => {
    const isPeriodic = task.schedule && task.schedule !== 'manual';
    if (!isPeriodic) return;
    const newEnabled = !(task.enabled !== false);
    const action = newEnabled ? '启用' : '停用';
    if (!window.confirm(`确认${action}巡检任务「${task.name || task.id}」的周期执行吗？${newEnabled ? '' : '停用后该任务将不再按计划自动执行。'}`)) return;
    // optimistically update UI
    setTasks(prev => prev.map(t => t.id === task.id ? {...t, enabled: newEnabled} : t));
    try {
      await fetch(api(`/api/inspection/tasks/${task.id}/toggle`), {
        method: 'POST',
        headers: getAuthHeaders(),
        body: JSON.stringify({enabled: newEnabled}),
      });
      // re-fetch to get updated next_run_at
      fetch(api(`/api/inspection/tasks/${task.id}`), {headers: getAuthHeaders()})
        .then(r => r.ok && r.json())
        .then(data => {
          if (data && data.task) {
            setTasks(prev => prev.map(t => t.id === task.id ? data.task : t));
          }
        });
    } catch (e) {
      console.error('toggle task:', e);
      // revert on error
      setTasks(prev => prev.map(t => t.id === task.id ? {...t, enabled: !newEnabled} : t));
    }
  };

  const runTask = async (id, name) => {
    if (!window.confirm(`确定执行巡检任务「${name || id}」？`)) return;
    try {
      await fetch(api(`/api/inspection/tasks/${id}/run`), {
        method: 'POST',
        headers: getAuthHeaders(),
        body: JSON.stringify({executed_by: user?.username || ''}),
      });
      setTasks(prev => prev.map(t => t.id === id ? {...t, status: 'running'} : t));
      // poll until task finishes
      const poll = setInterval(async () => {
        try {
          const res = await fetch(api(`/api/inspection/tasks/${id}`), {headers: getAuthHeaders()});
          if (res.ok) {
            const data = await res.json();
            if (data && data.task && data.task.status !== 'running') {
              setTasks(prev => prev.map(t => t.id === id ? data.task : t));
              clearInterval(poll);
            }
          }
        } catch (e) { /* ignore */ }
      }, 3000);
    } catch (e) {
      console.error('run task:', e);
    }
  };

  const viewDetail = async (id) => {
    try {
      const res = await fetch(api(`/api/inspection/tasks/${id}`), {headers: getAuthHeaders()});
      if (res.ok) {
        const data = await res.json();
        setDetail(data);
        window.history.replaceState(null, '', `?task_id=${id}`);
      }
    } catch (e) {
      console.error('view detail:', e);
    }
  };

  const targetTypeLabel = (key) => {
    const t = TARGET_TYPES.find(x => x.key === key);
    return t ? t.label : key;
  };

  const handleLogout = async () => {
    await logout();
  };

  const badgeCls = (status) => statusMeta[status]?.cls || 'badge-gray';
  const badgeLabel = (status) => statusMeta[status]?.label || status;

  if (detail) {
    return (
      <div className="app-shell app-shell-page">
        <AppSidebar
          title="巡检中心"
          subtitle="多任务并发巡检"
          brandIcon="bi bi-shield-check"
          theme={theme}
          onToggleTheme={toggleTheme}
          username={user?.username}
          onLogout={handleLogout}
        />
        <div className="app-content host-list-page">
          <div className="host-sticky-header">
            <div className="host-filters">
              <button className="btn" onClick={() => { setDetail(null); window.history.replaceState(null, '', window.location.pathname); }}>
                返回
              </button>
            </div>
            <div style={{padding: '4px 16px 8px'}}>
              <h3 style={{margin: '0 0 8px'}}>{detail.task.name}</h3>
              <div style={{display: 'flex', gap: 12, fontSize: 13, color: 'var(--text-2)'}}>
                <span>类型: {targetTypeLabel(detail.task.target_type)}</span>
                <span>状态: <span className={`host-item-badge ${badgeCls(detail.task.status)}`}>{badgeLabel(detail.task.status)}</span></span>
                <span>创建: {detail.task.created_at}</span>
              </div>
            </div>
          </div>
          <div className="host-scroll-content">
            <div className="host-list-container">
              <div style={{padding: 16}}>

                {(!detail.runs || detail.runs.length === 0) ? (
                  <div className="empty-state">
                    <div className="empty-icon"><i className="bi bi-card-list" style={{fontSize: 32}}/></div>
                    <h3>暂无巡检结果</h3>
                    <p>点击「执行巡检」开始</p>
                  </div>
                ) : (() => {
                  const groups = {};
                  detail.runs.forEach(run => {
                    const dateStr = run.results[0]?.created_at?.substring(0, 10) || 'unknown';
                    if (!groups[dateStr]) groups[dateStr] = [];
                    groups[dateStr].push(run);
                  });
                  const sortedDates = Object.keys(groups).sort((a, b) => b.localeCompare(a));
                  return (
                    <div style={{display: 'flex', flexDirection: 'column', gap: 4}}>
                      {sortedDates.map(date => {
                        const isExpanded = expandedDates[date] !== undefined ? expandedDates[date] : false;
                        return (
                          <div key={date}>
                            <div onClick={() => setExpandedDates(prev => ({...prev, [date]: !prev[date]}))}
                              style={{
                                cursor: 'pointer', fontSize: 13, fontWeight: 600, color: 'var(--text-2)',
                                padding: '6px 0', borderBottom: '1px solid var(--border-2)',
                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                              }}>
                              <span>
                                <i className={`bi ${isExpanded ? 'bi-chevron-down' : 'bi-chevron-right'}`} style={{marginRight: 6}}/>
                                {date}
                                <span style={{fontSize: 12, color: 'var(--text-3)', marginLeft: 8, fontWeight: 400}}>
                                  {groups[date].length} 次执行
                                </span>
                              </span>
                            </div>
                            {isExpanded && (
                              <div style={{display: 'flex', flexDirection: 'column', gap: 16, marginTop: 8, marginBottom: 16}}>
                                {groups[date].map((run, ri) => (
                                  <div key={run.run_id || ri}>
                                    <div style={{fontSize: 13, fontWeight: 600, color: 'var(--text-2)', marginBottom: 8, padding: '4px 0', borderBottom: '1px solid var(--border-2)'}}>
                                      <i className="bi bi-clock-history" style={{marginRight: 6}}/>
                                      第 {groups[date].length - ri} 次执行
                                      {run.results[0]?.created_at && (
                                        <span style={{fontSize: 12, color: 'var(--text-3)', marginLeft: 8, fontWeight: 400}}>
                                          {run.results[0].created_at}{run.results[0]?.executed_by ? ` · ${run.results[0].executed_by}` : ''}
                                        </span>
                                          )}
                                    </div>
                                    <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                                      {run.results.map(r => (
                            <div key={r.id} className="host-item" style={{
                              borderLeft: `4px solid ${r.status === 'success' ? '#22c55e' : '#ef4444'}`,
                            }}>
                              <div className="host-item-row-top">
                                <span className="host-item-name">
                                  <i className="bi bi-hdd-stack" style={{marginRight: 6}}/>{r.target}
                                </span>
                                <span className={`host-item-badge ${r.status === 'success' ? 'badge-green' : 'badge-red'}`}>
                                  {r.status === 'success' ? '成功' : '失败'}
                                </span>
                              </div>
                              <div style={{display: 'flex', gap: 0, borderBottom: '1px solid var(--border)', marginTop: 4}}>
                                {[
                                  {label: '显示结果', icon: null},
                                  {label: 'AI分析结果', icon: 'bi bi-robot'},
                                  {label: 'AI修复建议', icon: 'bi bi-lightbulb'},
                                  {label: '报告下载', icon: 'bi bi-download'},
                                ].map((tab, ti) => {
                                  const isActive = (activeResultTab[r.id] || 0) === ti;
                                  const tabColor = r.status === 'success' ? '#10b981' : '#ef4444';
                                  return (
                                  <button key={ti} onClick={() => setActiveResultTab(prev => ({...prev, [r.id]: ti}))}
                                    style={{
                                      fontSize: 11, padding: '4px 10px', border: 'none', cursor: 'pointer',
                                      background: isActive ? tabColor : 'transparent',
                                      color: isActive ? '#fff' : 'var(--text-2)',
                                      borderRadius: '4px 4px 0 0', transition: 'all 0.15s ease',
                                    }}>
                                    {tab.icon && <i className={tab.icon} style={{marginRight: 4}}/>}
                                    {tab.label}
                                  </button>
                                  );
                                })}
                              </div>
                              <div className="host-item-row-bottom">
                                {(activeResultTab[r.id] || 0) === 0 ? (
                                  <pre style={{
                                    fontSize: 12, background: 'var(--bg)', padding: 12, borderRadius: 8,
                                    maxHeight: 200, overflow: 'auto', whiteSpace: 'pre-wrap', wordBreak: 'break-all',
                                    margin: 0, flex: 1, color: 'var(--text-2)',
                                  }}>{r.output || r.error_msg || '无输出'}</pre>
                                ) : (activeResultTab[r.id] || 0) === 3 ? (
                                  <div style={{padding: 12, textAlign: 'center'}}>
                                    <div style={{fontSize: 13, color: 'var(--text-3)', marginBottom: 12}}>选择格式下载当前巡检报告</div>
                                    <div style={{display: 'flex', gap: 10, justifyContent: 'center'}}>
                                      <button className="btn btn-sm" onClick={() => downloadResultReport(r, 'html')}
                                        style={{fontSize: 12, border: '1px solid var(--border-2)', padding: '6px 16px'}}>
                                        <i className="bi bi-filetype-html" style={{marginRight: 4}}/>HTML
                                      </button>
                                      <button className="btn btn-sm" onClick={() => downloadResultReport(r, 'doc')}
                                        style={{fontSize: 12, border: '1px solid var(--border-2)', padding: '6px 16px'}}>
                                        <i className="bi bi-file-word" style={{marginRight: 4}}/>Word
                                      </button>
                                      <button className="btn btn-sm" onClick={() => downloadResultReport(r, 'pdf')}
                                        style={{fontSize: 12, border: '1px solid var(--border-2)', padding: '6px 16px'}}>
                                        <i className="bi bi-file-pdf" style={{marginRight: 4}}/>PDF
                                      </button>
                                    </div>
                                  </div>
                                ) : (() => {
                                  const isAnalysis = (activeResultTab[r.id] || 0) === 1;
                                  const stateKey = `${r.id}-${isAnalysis ? 'analysis' : 'suggestion'}`;
                                  const aiState = aiStates[stateKey];
                                  const storedContent = isAnalysis ? r.ai_analysis : r.ai_suggestion;
                                  const handleClick = async () => {
                                    setAiStates(prev => ({...prev, [stateKey]: {loading: true, error: ''}}));
                                    try {
                                      const endpoint = isAnalysis ? 'analyze' : 'suggest';
                                      const res = await fetch(api(`/api/inspection/results/${r.id}/${endpoint}`), {
                                        method: 'POST', headers: getAuthHeaders(),
                                      });
                                      const data = await res.json();
                                      if (!res.ok) {
                                        if (res.status === 403) {
                                          alert(data.error || '无权限执行此操作');
                                          setAiStates(prev => ({...prev, [stateKey]: {loading: false, error: ''}}));
                                          return;
                                        }
                                        setAiStates(prev => ({...prev, [stateKey]: {loading: false, error: data.error || '请求失败'}}));
                                        return;
                                      }
                                      setAiStates(prev => ({...prev, [stateKey]: {loading: false, error: '', done: true}}));
                                      // update local detail data to show stored content immediately
                                      setDetail(prev => {
                                        if (!prev) return prev;
                                        const updated = {...prev};
                                        updated.runs = updated.runs.map(run => ({
                                          ...run,
                                          results: run.results.map(rr => rr.id === r.id ? {
                                            ...rr,
                                            ai_analysis: isAnalysis ? (data.analysis || rr.ai_analysis) : rr.ai_analysis,
                                            ai_suggestion: !isAnalysis ? (data.suggestion || rr.ai_suggestion) : rr.ai_suggestion,
                                          } : rr),
                                        }));
                                        return updated;
                                      });
                                    } catch (e) {
                                      setAiStates(prev => ({...prev, [stateKey]: {loading: false, error: e.message}}));
                                    }
                                  };
                                  if (storedContent) {
                                    const hasProblems = r.status === 'failed';
                                    return (
                                      <pre style={{
                                        fontSize: 12, background: 'var(--bg)', padding: 12, borderRadius: 8,
                                        maxHeight: 200, overflow: 'auto', whiteSpace: 'pre-wrap', wordBreak: 'break-all',
                                        margin: 0, flex: 1,
                                        color: isAnalysis && hasProblems ? '#eab308' : 'var(--text-2)',
                                      }}>{storedContent}</pre>
                                    );
                                  }
                                  if (aiState?.loading) {
                                    return (
                                      <div style={{padding: 12, fontSize: 13, color: 'var(--text-3)', textAlign: 'center'}}>
                                        <div style={{
                                          width: 18, height: 18, border: '2px solid var(--border-2)',
                                          borderTopColor: 'var(--text-3)', borderRadius: '50%',
                                          animation: 'spin 0.8s linear infinite',
                                          margin: '0 auto 6px',
                                        }}/>
                                        AI {isAnalysis ? '分析' : '修复建议'}生成中...
                                      </div>
                                    );
                                  }
                                  if (aiState?.error) {
                                    return (
                                      <div style={{padding: 12, fontSize: 13, textAlign: 'center'}}>
                                        <div style={{color: '#ef4444', marginBottom: 8}}><i className="bi bi-exclamation-triangle-fill"/> {aiState.error}</div>
                                        <button className="btn btn-sm" onClick={handleClick} style={{fontSize: 12}}>重试</button>
                                      </div>
                                    );
                                  }
                                  return (
                                    <div style={{padding: 12, fontSize: 13, color: 'var(--text-3)', textAlign: 'center'}}>
                                      <i className={isAnalysis ? 'bi bi-robot' : 'bi bi-lightbulb'} style={{fontSize: 20, display: 'block', marginBottom: 6, opacity: 0.4}}/>
                                      <button className="btn btn-sm" onClick={handleClick} style={{fontSize: 12, marginTop: 4, border: '1px solid var(--border-2)'}}>
                                        开启{isAnalysis ? 'AI分析' : 'AI修复建议'}
                                      </button>
                                    </div>
                                  );
                                })()}
                              </div>
                              <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 4}}>{r.created_at}{r.executed_by ? ` · ${r.executed_by}` : ''}</div>
                            </div>
                          ))}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )})()}
              </div>
            </div>
          </div>
        </div>
      </div>
    );
  }

  if (!user) return <Navigate to="/login" replace/>;
  if (noPermission === null) {
    return (
      <div className="app-shell app-shell-page">
        <AppSidebar
          title="巡检中心"
          subtitle="多任务并发巡检"
          brandIcon="bi bi-shield-check"
          theme={theme}
          onToggleTheme={toggleTheme}
          username={user?.username}
          onLogout={handleLogout}
        />
        <div className="app-content host-list-page wrap-flat">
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
        title="巡检中心"
        subtitle="系统巡检与健康检查"
        brandIcon="bi bi-shield-check"
        message="您没有访问巡检中心的权限，请联系管理员"
        returnPath="/chat"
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
        title="巡检中心"
        subtitle="多任务并发巡检"
        brandIcon="bi bi-shield-check"
        theme={theme}
        onToggleTheme={toggleTheme}
        username={user?.username}
        onLogout={handleLogout}
      />

      <div className="app-content host-list-page wrap-flat">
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
        <div className="host-sticky-header" style={{background: 'transparent'}}>
          <div className="host-filters">
            <div className="host-search-box">
              <span className="search-icon">
                <i className="bi bi-search"/>
              </span>
                <input
                  type="text"
                  placeholder="搜索巡检任务..."
                  value={searchQuery}
                  onChange={e => {
                    const v = e.target.value;
                    setSearchQuery(v);
                    if (searchTimerRef.current) clearTimeout(searchTimerRef.current);
                    searchTimerRef.current = setTimeout(() => loadTasks(1, perPage, v), 300);
                  }}
                  className="host-search-input"
                />
            </div>
            <button className="btn btn-default" onClick={() => { setEditingTask(null); setForm({name: '', target_type: 'ssh', targets: '', config: JSON.stringify({checks: DEFAULT_CHECKS, timeout: 300}), report_template_id: '', schedule: 'manual', shard_id: 0}); setSelectedToolIds(new Set()); setSelectedNotifyIds(new Set()); setConfigTab('manual'); setShowForm(true); fetchNotifyConfigs(); }} disabled={!canCreate} style={{opacity: canCreate ? 1 : 0.5}}>
              <i className="bi bi-plus-circle"/> 新建巡检
            </button>
            <button className="btn" onClick={() => { setPolicyTab('preset'); setEditingTemplate(null); setShowPolicy(true); }}>
              <i className="bi bi-sliders"/> 策略配置
            </button>
            <button className="btn" onClick={() => { setEditingReport(null); loadReportTemplates(); setShowReportModal(true); }}>
              <i className="bi bi-file-text"/> 报告模版配置
            </button>
            <button className="btn" onClick={() => navigate('/inspection/suite-store')}>
              <i className="bi bi-shop"/> 巡检套件商店
            </button>
            <div className="view-toggle">
              <button className={`view-toggle-btn ${viewMode === 'list' ? 'active' : ''}`} onClick={() => handleViewMode('list')} title="列表展示">
                <i className="bi bi-list-ul"/>
              </button>
              <button className={`view-toggle-btn ${viewMode === 'card' ? 'active' : ''}`} onClick={() => handleViewMode('card')} title="卡片展示">
                <i className="bi bi-grid-3x3-gap-fill"/>
              </button>
            </div>
          </div>
        </div>

        <div className="host-scroll-content">
          {loading ? (
            <div className="loading-container">
              <div className="loading-spinner"/>
              <p>加载中...</p>
            </div>
          ) : tasks.length === 0 ? (
            <div className="empty-state">
              <div className="empty-icon"><i className="bi bi-shield-check"></i></div>
              <h3>暂无巡检任务</h3>
              <p>点击上方按钮创建第一个巡检任务</p>
            </div>
          ) : tasks.length === 0 ? (
            <div className="empty-state">
              <div className="empty-icon">🔍</div>
              <h3>未找到匹配的任务</h3>
              <p>尝试使用其他关键词搜索</p>
            </div>
          ) : viewMode === 'card' ? (
            <div className="inspection-card-grid inspection-center-grid">
              {tasks.map((task, index) => (
                <div key={task.id} className="inspection-card" style={{animationDelay: `${0.04 * index}s`}}
                  onClick={() => viewDetail(task.id)}>
                  <div className="inspection-card-header">
                    <div className="inspection-card-icon">
                      <i className={`bi ${TARGET_TYPES.find(t => t.key === task.target_type)?.icon || 'bi-shield-check'}`}/>
                    </div>
                    <div className="inspection-card-info">
                      <div className="inspection-card-name">{task.name}</div>
                      <div className="inspection-card-meta">
                        <span className={`host-item-badge badge-blue`}>{targetTypeLabel(task.target_type)}</span>
                        <span className={`host-item-badge ${badgeCls(task.status)}`}>{badgeLabel(task.status)}</span>
                        <span className="host-item-badge" style={{background: !task.schedule || task.schedule === 'manual' ? 'rgba(245,158,11,0.15)' : 'rgba(16,185,129,0.12)', color: !task.schedule || task.schedule === 'manual' ? '#d97706' : '#10b981'}}>
                          {!task.schedule || task.schedule === 'manual' ? '手动执行' : '周期执行'}
                        </span>
                      </div>
                    </div>
                  </div>
                  <div className="inspection-card-body">
                    {/* 人员、时间、执行频率、下次执行各占一行（缺值时人员行用占位符保持卡片等高） */}
                    <div className="inspection-card-detail">
                      <i className="bi bi-person" style={{marginRight: 4, fontSize: 11}}/>{task.created_by || '—'}
                    </div>
                    <div className="inspection-card-detail">
                      <i className="bi bi-clock-history" style={{marginRight: 4, fontSize: 11}}/>{task.created_at}
                    </div>
                    {/* 周期任务比手动任务多出「执行频率 / 下次执行」两行；用固定高度容器预留这两行空间，
                        使手动卡与周期卡内容区等高、底部操作按钮对齐（与工具编排卡片固定高度同一处理方式） */}
                    <div style={{display: 'flex', flexDirection: 'column', gap: 4, height: '31px', overflow: 'hidden'}}>
                      {task.schedule && task.schedule !== 'manual' && (
                        <div className="inspection-card-detail">
                          <i className="bi bi-gear" style={{marginRight: 4, fontSize: 11}}/>执行频率：{task.schedule}
                        </div>
                      )}
                      {task.schedule && task.schedule !== 'manual' && task.next_run_at && (
                        <div className="inspection-card-detail">
                          <i className="bi bi-clock" style={{marginRight: 4, fontSize: 11}}/>下次: {task.next_run_at}
                        </div>
                      )}
                    </div>
                    <div className="inspection-card-actions" onClick={e => e.stopPropagation()}>

                      <button className="btn" onClick={() => runTask(task.id, task.name)}
                        disabled={task.status === 'running' || !canExecute} title="执行巡检"
                        style={{fontSize: 11, padding: '2px 6px', background: 'none', gap: 2, color: task.status === 'running' ? 'rgb(217, 119, 6)' : 'var(--text)', opacity: task.status === 'running' ? 1 : !canExecute ? 0.5 : 1}}>
                         {task.status === 'running' ? <><i className="bi bi-arrow-repeat spin"/>执行中</> : <><i className="bi bi-play-fill" style={{color: 'rgb(34, 197, 94)'}}/>执行</>}
                             </button>
                      {task.schedule && task.schedule !== 'manual' && (
                        <div style={{display: 'flex', alignItems: 'center', padding: '0 4px'}}>
                          <div onClick={e => { e.stopPropagation(); canSchedule && toggleTaskEnabled(task); }}
                            style={{
                              width: 28, height: 16, borderRadius: 8, cursor: canSchedule ? 'pointer' : 'not-allowed', position: 'relative', flexShrink: 0,
                              background: task.enabled !== false ? '#22c55e' : '#d1d5db', transition: 'background 0.2s', opacity: canSchedule ? 1 : 0.5,
                            }}>
                            <div style={{
                              width: 12, height: 12, borderRadius: '50%', background: '#fff',
                              position: 'absolute', top: 2, left: task.enabled !== false ? 14 : 2,
                              transition: 'left 0.2s', boxShadow: '0 1px 2px rgba(0,0,0,0.2)',
                            }}/>
                          </div>
                        </div>
                      )}

                      <button className="btn" onClick={() => editTask(task)} title="编辑"
                        disabled={!canUpdate}
                        style={{fontSize: 11, padding: '2px 6px', background: 'none', color: 'var(--text)', opacity: canUpdate ? 1 : 0.5}}>
                        <i className="bi bi-pencil-fill" style={{color: 'rgb(107, 114, 128)'}}/> 编辑
                      </button>

                      <button className="btn" onClick={() => deleteTask(task.id)} title="删除"
                        disabled={!canDelete}
                        style={{fontSize: 11, padding: '2px 6px', background: 'none', color: '#ef4444', opacity: canDelete ? 1 : 0.5}}>
                        <i className="bi bi-trash-fill"/> 删除
                      </button>
                    </div>
                  </div>
               </div>
             ))}
           </div>
         ) : (
             <div className="host-list-container">
               <div className="host-card-list">
                 {tasks.map((task, index) => (
                   <div key={task.id} className="host-item" style={{animationDelay: `${0.04 * index}s`, cursor: 'pointer'}}
                     onClick={() => viewDetail(task.id)}>
                     <div className="host-item-row-top">
                       <span className="host-item-name">
                         <i className={`bi ${TARGET_TYPES.find(t => t.key === task.target_type)?.icon || 'bi-shield-check'}`}
                           style={{marginRight: 6}}/>
                         {task.name}
                       </span>
                       <span className={`host-item-badge badge-blue`}>{targetTypeLabel(task.target_type)}</span>
                       <span className={`host-item-badge ${badgeCls(task.status)}`}>{badgeLabel(task.status)}</span>
                     </div>
                     <div className="host-item-row-bottom">
                       <span className="host-item-desc">{task.created_at}{task.created_by ? ` · ${task.created_by}` : ''}
                          <span style={{fontSize: 10, padding: '1px 7px', borderRadius: 4, background: !task.schedule || task.schedule === 'manual' ? 'rgba(245,158,11,0.15)' : 'rgba(16,185,129,0.12)', color: !task.schedule || task.schedule === 'manual' ? '#d97706' : '#10b981', fontWeight: 500, marginLeft: 8, verticalAlign: 'middle'}}>
                            {!task.schedule || task.schedule === 'manual' ? '手动执行' : '周期执行'}
                          </span>
                         {task.schedule && task.schedule !== 'manual' && (
                           <span style={{fontSize: 10, color: 'var(--text-3)', marginLeft: 8, verticalAlign: 'middle'}}>
                             <i className="bi bi-gear" style={{marginRight: 4, fontSize: 11}}/> {task.schedule}
                           </span>
                         )}
                         {task.schedule && task.schedule !== 'manual' && task.next_run_at && (
                           <span style={{fontSize: 10, color: 'var(--text-3)', marginLeft: 8, verticalAlign: 'middle'}}>
                             <i className="bi bi-clock" style={{marginRight: 4, fontSize: 11}}/> 下次: {task.next_run_at}
                           </span>
                         )}
                       </span>
                       <div className="host-item-meta">
                         <div className="host-item-meta-cell host-item-actions" onClick={e => e.stopPropagation()}>
                           {task.schedule && task.schedule !== 'manual' && (
                             <div onClick={e => { e.stopPropagation(); canSchedule && toggleTaskEnabled(task); }}
                               style={{
                                 width: 26, height: 14, borderRadius: 7, cursor: canSchedule ? 'pointer' : 'not-allowed', position: 'relative', flexShrink: 0,
                                 display: 'inline-flex', verticalAlign: 'middle', marginRight: 6,
                                 background: task.enabled !== false ? '#22c55e' : '#d1d5db', transition: 'background 0.2s', opacity: canSchedule ? 1 : 0.5,
                               }}>
                               <div style={{
                                 width: 10, height: 10, borderRadius: '50%', background: '#fff',
                                 position: 'absolute', top: 2, left: task.enabled !== false ? 14 : 2,
                                 transition: 'left 0.2s', boxShadow: '0 1px 2px rgba(0,0,0,0.2)',
                               }}/>
                             </div>
                           )}

                            <button className="btn-icon" onClick={() => runTask(task.id, task.name)}
                               disabled={task.status === 'running' || !canExecute} title="执行巡检"
                                 style={{gap: 2, color: task.status === 'running' ? 'rgb(217, 119, 6)' : 'var(--text)', opacity: task.status === 'running' ? 1 : !canExecute ? 0.5 : 1}}>
                          {task.status === 'running' ? <><i className="bi bi-arrow-repeat spin"/>执行中</> : <><i className="bi bi-play-fill" style={{color: 'rgb(34, 197, 94)'}}/>执行</>}
                             </button>

                            <button className="btn-icon" onClick={() => editTask(task)} title="编辑"
                              disabled={!canUpdate}
                              style={{opacity: canUpdate ? 1 : 0.5}}>
                              <i className="bi bi-pencil"/> 编辑
                            </button>

                           <button className="btn-icon btn-danger" onClick={() => deleteTask(task.id)} title="删除"
                             disabled={!canDelete}
                             style={{opacity: canDelete ? 1 : 0.5}}>
                             <i className="bi bi-trash-fill"/> 删除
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
        {total > 0 && (
          <div className="pagination host-fixed-pagination">
            <span className="pagination-info">第 {page}/{totalPages} 页，共 {total} 条</span>
            <select value={perPage} onChange={(e) => {
              const v = Number(e.target.value);
              setPerPage(v);
              localStorage.setItem('inspectionPerPage', String(v));
              loadTasks(1, v);
            }}>
              <option value={10}>10 条</option>
              <option value={20}>20 条</option>
              <option value={50}>50 条</option>
              <option value={100}>100 条</option>
            </select>
            <div>
              <button className="btn-sm" disabled={page <= 1}
                onClick={() => loadTasks(page - 1, perPage)}>上一页</button>
              <button className="btn-sm" style={{marginLeft: 8}}
                disabled={page >= totalPages}
                onClick={() => loadTasks(page + 1, perPage)}>下一页</button>
            </div>
          </div>
        )}
        </div>

        <Modal
          open={showForm}
          title={editingTask ? '编辑巡检任务' : '新建巡检任务'}
          onClose={() => { setShowForm(false); setEditingTask(null); }}
          width={680}
          closeOnOverlay={false}
          icon={<i className="bi bi-shield-check"/>}
        >
          <div className="modal-form">
            <div className="form-group">
              <label>任务名称 *</label>
              <input type="text" value={form.name}
                onChange={e => setForm({...form, name: e.target.value})}
                placeholder="例如: 生产环境巡检" required/>
            </div>
            <div className="form-group">
              <label>目标类型</label>
              <div style={{display: 'flex', gap: 8}}>
                {TARGET_TYPES.map(t => (
                  <button key={t.key} className="btn"
                    onClick={() => { setForm({...form, target_type: t.key}); setShowHostPicker(false); }}
                    style={form.target_type === t.key ? {color: 'var(--text)', boxShadow: 'inset 0 -2px 0 #1d4ed8'} : {}}>
                    <i className={t.icon} style={{marginRight: 4}}/>{t.label}
                  </button>
                ))}
              </div>
            </div>
            <div className="form-group">
              <label>
                目标主机 (JSON)
                {(form.target_type === 'ssh' || form.target_type === 'winrm') && (
                  <button type="button" className="btn btn-sm" style={{marginLeft: 8, fontSize: 12}} onClick={openHostPicker}>
                    <i className="bi bi-list-ul"/> 选择巡检对象
                  </button>
                )}
                {form.target_type === 'agent' && (
                  <button type="button" className="btn btn-sm" style={{marginLeft: 8, fontSize: 12}} onClick={openAgentPicker}>
                    <i className="bi bi-cpu"/> 选择Agent
                  </button>
                )}
              </label>
              {showHostPicker && (
                <div className="remote-debug-picker-dropdown" style={{position: 'static', borderRadius: 10, marginBottom: 8, boxShadow: 'none', border: '1px solid var(--border-2)'}}>
                  <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                    <div className="remote-debug-picker-search">
                      <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                      <input type="text" placeholder="搜索主机名称/IP..." value={hostSearchText}
                        onChange={e => setHostSearchText(e.target.value)} autoFocus/>
                    </div>
                  </div>
                  <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '6px 10px', borderBottom: '1px solid var(--border-2)', fontSize: 12}}>
                    <span style={{color: 'var(--text-3)'}}>已选 {selectedHostIds.size} 台</span>
                    <div style={{display: 'flex', gap: 6}}>
                      <button className="btn btn-sm" onClick={confirmHosts} disabled={selectedHostIds.size === 0}
                        style={{fontSize: 12, padding: '3px 10px'}}>确认选择</button>
                      <button className="btn btn-sm" onClick={() => setShowHostPicker(false)}
                        style={{fontSize: 12, padding: '3px 10px'}}>取消</button>
                    </div>
                  </div>
                  <div onClick={() => {
                    const allSelected = filteredHosts.every(h => selectedHostIds.has(h.id));
                    const next = new Set(selectedHostIds);
                    filteredHosts.forEach(h => allSelected ? next.delete(h.id) : next.add(h.id));
                    setSelectedHostIds(next);
                  }} style={{
                    display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px',
                    borderBottom: '1px solid var(--border-2)', cursor: 'pointer',
                  }}>
                    <input type="checkbox" checked={filteredHosts.length > 0 && filteredHosts.every(h => selectedHostIds.has(h.id))}
                      readOnly style={{cursor: 'pointer', margin: 0, accentColor: '#22c55e', width: 14, height: 14}}/>
                    <span style={{fontSize: 13, color: 'var(--text-2)'}}>全选</span>
                  </div>
                  <div className="remote-debug-picker-list">
                    {loadingHosts ? (
                      <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                        <i className="bi bi-arrow-repeat spin"/> 加载中...
                      </div>
                    ) : filteredHosts.length === 0 ? (
                      <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>无匹配主机</div>
                    ) : filteredHosts.map(host => (
                      <div key={host.id} onClick={() => toggleHost(host.id)} style={{
                        display: 'flex', alignItems: 'center', gap: 8, padding: '8px 10px',
                        borderRadius: 6, cursor: 'pointer', overflow: 'hidden', flexWrap: 'nowrap',
                        background: selectedHostIds.has(host.id) ? 'rgba(34,197,94,0.08)' : 'transparent',
                      }}>
                        <input type="checkbox" checked={selectedHostIds.has(host.id)}
                          readOnly style={{cursor: 'pointer', margin: 0, accentColor: '#22c55e', width: 14, height: 14, flexShrink: 0}}/>
                        <i className="bi bi-laptop-fill" style={{fontSize: 13, color: 'var(--text-2)', flexShrink: 0}}/>
                        <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', flexShrink: 1}}>
                          {host.name}
                        </span>
                        <span style={{fontSize: 11, color: 'var(--text-3)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', flex: '1 1 0', minWidth: 0}}>
                          {host.ip_address}:{host.port} / {host.username}
                        </span>
                        <span style={{display: 'flex', alignItems: 'center', gap: 4, flexShrink: 0, whiteSpace: 'nowrap'}}>
                          {host.tags && host.tags.split(',').map((t, i) => (
                            <span key={i} style={{fontSize: 9, padding: '1px 4px', borderRadius: 3,
                              background: 'rgba(245,158,11,0.15)', color: '#d97706'}}>
                              {t.trim()}
                            </span>
                          ))}
                          <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4,
                            background: 'rgba(107,114,128,0.12)', color: '#6b7280'}}>
                            {host.auth_type === 'key' ? '密钥' : '密码'}
                          </span>
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              )}
              {showAgentPicker && (
                <div className="remote-debug-picker-dropdown" style={{position: 'static', borderRadius: 10, marginBottom: 8, boxShadow: 'none', border: '1px solid var(--border-2)'}}>
                  <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                    <div className="remote-debug-picker-search">
                      <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                      <input type="text" placeholder="搜索Agent..." value={agentSearchText}
                        onChange={e => setAgentSearchText(e.target.value)} autoFocus/>
                    </div>
                  </div>
                  <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '6px 10px', borderBottom: '1px solid var(--border-2)', fontSize: 12}}>
                    <span style={{color: 'var(--text-3)'}}>已选 {selectedAgentIds.size} 个Agent</span>
                    <div style={{display: 'flex', gap: 6}}>
                      <button className="btn btn-sm" onClick={confirmAgents} disabled={selectedAgentIds.size === 0}
                        style={{fontSize: 12, padding: '3px 10px'}}>确认选择</button>
                      <button className="btn btn-sm" onClick={() => setShowAgentPicker(false)}
                        style={{fontSize: 12, padding: '3px 10px'}}>取消</button>
                    </div>
                  </div>
                  <div onClick={() => {
                    const allSelected = filteredAgents.every(a => selectedAgentIds.has(a.agent_id || a.id));
                    const next = new Set(selectedAgentIds);
                    filteredAgents.forEach(a => { const aid = a.agent_id || a.id; allSelected ? next.delete(aid) : next.add(aid); });
                    setSelectedAgentIds(next);
                  }} style={{
                    display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px',
                    borderBottom: '1px solid var(--border-2)', cursor: 'pointer',
                  }}>
                    <input type="checkbox" checked={filteredAgents.length > 0 && filteredAgents.every(a => selectedAgentIds.has(a.agent_id || a.id))}
                      readOnly style={{cursor: 'pointer', margin: 0, accentColor: '#22c55e', width: 14, height: 14}}/>
                    <span style={{fontSize: 13, color: 'var(--text-2)'}}>全选</span>
                  </div>
                  <div className="remote-debug-picker-list">
                    {agentsLoading ? (
                      <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                        <i className="bi bi-arrow-repeat spin"/> 加载中...
                      </div>
                    ) : filteredAgents.length === 0 ? (
                      <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>无匹配Agent</div>
                    ) : filteredAgents.map(a => {
                      const aid = a.agent_id || a.id;
                      const isOnline = a.status === 'online';
                      return (
                        <div key={aid} onClick={() => { if (!isOnline) return; toggleAgent(aid); }} style={{
                          display: 'flex', alignItems: 'center', gap: 8, padding: '8px 10px',
                          borderRadius: 6, cursor: isOnline ? 'pointer' : 'not-allowed', overflow: 'hidden', flexWrap: 'nowrap',
                          opacity: isOnline ? 1 : 0.5,
                          background: selectedAgentIds.has(aid) ? 'rgba(34,197,94,0.08)' : 'transparent',
                        }}>
                          <input type="checkbox" checked={selectedAgentIds.has(aid)} readOnly
                            style={{cursor: 'pointer', margin: 0, accentColor: '#22c55e', width: 14, height: 14, flexShrink: 0}}/>
                          <i className="bi bi-cpu" style={{fontSize: 13, color: isOnline ? 'var(--text-2)' : 'var(--text-3)', flexShrink: 0}}/>
                          <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', flexShrink: 1}}>
                            {a.hostname || '未命名'}
                          </span>
                          <span style={{fontSize: 11, color: 'var(--text-3)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', flex: '1 1 0', minWidth: 0}}>
                            {a.ip}
                          </span>
                          <span style={{display: 'flex', alignItems: 'center', gap: 4, flexShrink: 0, whiteSpace: 'nowrap'}}>
                            {a.tags && a.tags.split(',').map((t, i) => (
                              <span key={i} style={{fontSize: 9, padding: '1px 4px', borderRadius: 3,
                                background: 'rgba(245,158,11,0.15)', color: '#d97706'}}>
                                {t.trim()}
                              </span>
                            ))}
                            <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4,
                              background: isOnline ? 'rgba(34,197,94,0.15)' : 'rgba(107,114,128,0.12)', color: isOnline ? '#22c55e' : '#6b7280'}}>
                              {isOnline ? '在线' : '离线'}
                            </span>
                          </span>
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}
              <textarea value={form.targets} onChange={e => setForm({...form, targets: e.target.value})}
                rows={4} style={{fontFamily: 'monospace', fontSize: 12, width: '100%', height: 200, overflow: 'auto'}}
                placeholder={form.target_type === 'ssh' ? `[\n  {"host":"192.168.1.100","port":22,"user":"root","key_file":"/root/.ssh/id_rsa"}\n]` :
                  form.target_type === 'winrm' ? `[\n  {"host":"192.168.1.200","port":5986,"user":"administrator","password":"xxx"}\n]` :
                  form.target_type === 'agent' ? `[\n  {"host":"<agent_id>"}\n]` :
                  `[\n  {"host":"my-cluster","kubeconfig":"/root/.kube/config"}\n]`}/>
            </div>
            <div className="form-group">
              <label>报告模板 (可选)</label>
              <div style={{position: 'relative'}}>
                <select value={form.report_template_id} onChange={e => setForm({...form, report_template_id: e.target.value})}
                  style={{
                    fontSize: 12, padding: '7px 28px 7px 10px', width: '100%',
                    border: '1px solid var(--border-2)', borderRadius: 6,
                    background: 'var(--surface-1)', color: 'var(--text)',
                    appearance: 'none', WebkitAppearance: 'none', cursor: 'pointer',
                    outline: 'none',
                    fontFamily: 'inherit',
                  }}>
                  <option value="">不绑定报告模板</option>
                  {reportTemplates.map(t => <option key={t.id} value={t.id}>{t.name}</option>)}
                </select>
                <i className="bi bi-chevron-down" style={{
                  position: 'absolute', right: 10, top: '50%', transform: 'translateY(-50%)',
                  fontSize: 11, color: 'var(--text-3)', pointerEvents: 'none',
                }}/>
              </div>
            </div>
            <div className="form-group">
              <label>巡检项配置</label>
              <div style={{display: 'flex', gap: 0, marginBottom: 8}}>
                <button onClick={() => setConfigTab('manual')}
                  style={{
                    fontSize: 12, padding: '5px 14px', border: '1px solid var(--border-2)', cursor: 'pointer',
                    background: 'transparent', boxShadow: configTab === 'manual' ? 'inset 0 -2px 0 #1d4ed8' : 'none',
                    color: configTab === 'manual' ? 'var(--text)' : 'var(--text-2)',
                    borderRadius: '6px 0 0 0',
                  }}>配置</button>
                <button onClick={() => { setConfigTab('tool'); fetchTools(); setToolSearchText(''); }}
                  style={{
                    fontSize: 12, padding: '5px 14px', border: '1px solid var(--border-2)', cursor: 'pointer',
                    background: 'transparent', boxShadow: configTab === 'tool' ? 'inset 0 -2px 0 #1d4ed8' : 'none',
                    color: configTab === 'tool' ? 'var(--text)' : 'var(--text-2)',
                    borderRadius: 0,
                  }}><i className="bi bi-tools" style={{marginRight: 4}}/>工具库选择</button>
                <button onClick={() => { setConfigTab('suite'); fetchSuites(); setSelectedSuiteId(null); setSuiteSearchText(''); setExtraParams({mysql_host: '127.0.0.1', mysql_port: '3306', mysql_user: '', mysql_password: '', sql_query: ''}); }}
                  style={{
                    fontSize: 12, padding: '5px 14px', border: '1px solid var(--border-2)', cursor: 'pointer',
                    background: 'transparent', boxShadow: configTab === 'suite' ? 'inset 0 -2px 0 #1d4ed8' : 'none',
                    color: configTab === 'suite' ? 'var(--text)' : 'var(--text-2)',
                    borderRadius: '0 6px 6px 0',
                  }}><i className="bi bi-collection" style={{marginRight: 4}}/>巡检套件选择</button>
              </div>
              {configTab === 'manual' ? (
                showRawConfig ? (
                  <>
                    <textarea value={form.config}
                      onChange={e => setForm({...form, config: e.target.value})}
                      rows={6} style={{fontFamily: 'monospace', fontSize: 12, width: '100%', height: 200, overflow: 'auto'}}
                      placeholder='{"checks":[{"name":"CPU","command":"uptime"},{"name":"内存","command":"free -h"}],"timeout":300}'/>
                    <div style={{marginTop: 4, textAlign: 'right'}}>
                      <a href="#" onClick={e => { e.preventDefault(); setShowRawConfig(false); }} style={{fontSize: 12, color: 'var(--text-3)'}}>隐藏敏感字段</a>
                    </div>
                  </>
                ) : (() => {
                  const maskSensitive = (obj) => {
                    if (Array.isArray(obj)) return obj.map(maskSensitive);
                    if (obj && typeof obj === 'object') {
                      const next = {};
                      for (const [k, v] of Object.entries(obj)) {
                        if (k === 'command' && typeof v === 'string') {
                          next[k] = v.replace(/(export\s+)([\w\u4e00-\u9fa5]+)(=")([^"]*?)(")/gi, (match, prefix, envName, eqStart, envValue, eqEnd) => {
                            if (/pass|密码|secret|token|auth/i.test(envName)) {
                              return prefix + envName + eqStart + '******' + eqEnd;
                            }
                            return match;
                          });
                        } else if (/api_key|apikey|secret|pass|token|auth/i.test(k) && typeof v === 'string') {
                          next[k] = v.length > 6 ? v.slice(0, 4) + '****' + v.slice(-2) : '****';
                        } else {
                          next[k] = maskSensitive(v);
                        }
                      }
                      return next;
                    }
                    return obj;
                  };
                  let masked = form.config;
                  try {
                    masked = JSON.stringify(maskSensitive(JSON.parse(form.config)), null, 2);
                  } catch (e) {}
                  return (
                    <>
                      <pre style={{fontFamily: 'monospace', fontSize: 12, width: '100%', height: 200, overflow: 'auto', margin: 0, padding: 8, background: 'var(--bg-2)', border: '1px solid var(--border-2)', borderRadius: 4, whiteSpace: 'pre-wrap', wordBreak: 'break-all'}}>{masked}</pre>
                      <div style={{marginTop: 4, textAlign: 'right'}}>
                        <a href="#" onClick={e => { e.preventDefault(); setShowRawConfig(true); }} style={{fontSize: 12, color: 'var(--accent)'}}>显示原始值并编辑</a>
                      </div>
                    </>
                  );
                })()
              ) : configTab === 'tool' ? (
                <div className="remote-debug-picker-dropdown" style={{position: 'static', borderRadius: 10, boxShadow: 'none', border: '1px solid var(--border-2)'}}>
                  <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                    <div className="remote-debug-picker-search">
                      <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                      <input type="text" placeholder="搜索工具名称..." value={toolSearchText}
                        onChange={e => setToolSearchText(e.target.value)}/>
                    </div>
                  </div>
                  <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '6px 10px', borderBottom: '1px solid var(--border-2)', fontSize: 12}}>
                    <span style={{color: 'var(--text-3)'}}>已选 {selectedToolIds.size} 个</span>
                    <div style={{display: 'flex', gap: 6}}>
                      <button className="btn btn-sm" onClick={confirmTools} disabled={selectedToolIds.size === 0}
                        style={{fontSize: 12, padding: '3px 10px'}}>添加至配置</button>
                    </div>
                  </div>
                  <div onClick={() => {
                    const allSelected = filteredTools.every(t => selectedToolIds.has(t.id));
                    const next = new Set(selectedToolIds);
                    filteredTools.forEach(t => allSelected ? next.delete(t.id) : next.add(t.id));
                    setSelectedToolIds(next);
                  }} style={{
                    display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px',
                    borderBottom: '1px solid var(--border-2)', cursor: 'pointer',
                  }}>
                    <input type="checkbox" checked={filteredTools.length > 0 && filteredTools.every(t => selectedToolIds.has(t.id))}
                      readOnly style={{cursor: 'pointer', margin: 0, accentColor: '#22c55e', width: 14, height: 14}}/>
                    <span style={{fontSize: 13, color: 'var(--text-2)'}}>全选</span>
                  </div>
                  <div className="remote-debug-picker-list" style={{maxHeight: 220}}>
                    {loadingTools ? (
                      <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                        <i className="bi bi-arrow-repeat spin"/> 加载中...
                      </div>
                    ) : filteredTools.length === 0 ? (
                      <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>无匹配工具</div>
                    ) : filteredTools.map(tool => (
                      <div key={tool.id}>
                        <div onClick={() => toggleTool(tool.id)} style={{
                          display: 'flex', alignItems: 'center', gap: 8, padding: '8px 10px',
                          borderRadius: 6, cursor: 'pointer',
                          background: selectedToolIds.has(tool.id) ? 'rgba(34,197,94,0.08)' : 'transparent',
                        }}>
                          <input type="checkbox" checked={selectedToolIds.has(tool.id)}
                            readOnly style={{cursor: 'pointer', margin: 0, accentColor: '#22c55e', width: 14, height: 14, flexShrink: 0}}/>
                          <img src={scriptLogo(tool.type)}
                            style={{width: 16, height: 16, flexShrink: 0}} alt={tool.type}/>
                          <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>
                            {tool.name}
                          </span>
                          <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, flexShrink: 0,
                            background: 'rgba(217,119,6,0.12)', color: 'rgb(217, 119, 6)'}}>{tool.type}</span>
                          {tool.description && (
                            <span style={{fontSize: 11, color: 'var(--text-3)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: 1}}>
                              {tool.description}
                            </span>
                          )}
                        </div>
                        {selectedToolIds.has(tool.id) && (() => {
                          let params = [];
                          try { params = JSON.parse(tool.input_params || '[]'); } catch {}
                          if (!Array.isArray(params) || params.length === 0) return null;
                          const values = toolParams[tool.id] || {};
                          return (
                            <div style={{padding: '4px 10px 8px 36px', display: 'flex', flexDirection: 'column', gap: 6, borderBottom: '1px solid var(--border-2)'}}>
                              {params.map(p => {
                                const boundModel = p.model_definition_id && p.display_field;
                                const currentVal = values[p.name] !== undefined ? values[p.name] : (p.default !== undefined ? p.default : '');
                                return (
                                <div key={p.name} style={{display: 'flex', alignItems: boundModel ? 'flex-start' : 'center', gap: 6}}>
                                  <span style={{fontSize: 12, color: 'var(--text-2)', whiteSpace: 'nowrap', minWidth: 60, paddingTop: boundModel ? 4 : 0}}>
                                    {p.label || p.name}
                                    {boundModel && (
                                      <span style={{display: 'block', fontSize: 10, color: 'var(--text-3)', marginTop: 2}}>
                                        <i className="bi bi-database" style={{marginRight: 2}}/>模型数据
                                      </span>
                                    )}
                                  </span>
                                  {p.password_id ? (
                                    <span style={{flex: 1, fontSize: 12, color: 'var(--text-3)'}}>
                                      <i className="bi bi-key-fill" style={{color: '#ef4444', marginRight: 4}}/>
                                      已绑定密码「{p.password_name || p.password_id}」，执行时由服务端解密注入
                                    </span>
                                  ) : boundModel ? (
                                    <div style={{flex: 1, minWidth: 0}} onClick={e => e.stopPropagation()}>
                                      <div style={{
                                        display: 'flex', alignItems: 'center', gap: 6, width: '100%', padding: '4px 8px', borderRadius: 4,
                                        border: '1px solid var(--border-2)', background: 'var(--surface-2)',
                                        color: currentVal ? 'var(--text)' : 'var(--text-3)', fontSize: 12, boxSizing: 'border-box', minHeight: 28,
                                      }}>
                                        <i className="bi bi-lock" style={{fontSize: 11, color: 'var(--text-3)', flexShrink: 0}}/>
                                        <span style={{flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                          {(() => {
                                            const bound = formatBoundParamValue(currentVal);
                                            if (!bound.text) return '请从模型数据中选择';
                                            if (p.secret) return '••••••••';
                                            return bound.count > 1 ? `已选 ${bound.count} 项：${bound.text}` : bound.text;
                                          })()}
                                        </span>
                                        {currentVal && (
                                          <button type="button"
                                            onClick={() => setToolParams(prev => ({...prev, [tool.id]: {...(prev[tool.id] || {}), [p.name]: ''}}))}
                                            title="清除已选值"
                                            style={{border: 'none', background: 'none', cursor: 'pointer', color: 'var(--text-3)', padding: 0, display: 'inline-flex'}}>
                                            <i className="bi bi-x-circle" style={{fontSize: 12}}/>
                                          </button>
                                        )}
                                      </div>
                                      <ModelDataPicker
                                        modelDefinitionId={p.model_definition_id}
                                        displayField={p.display_field}
                                        modelName={p.model_name}
                                        displayFieldLabel={p.display_field_label}
                                        value={currentVal || ''}
                                        onChange={v => setToolParams(prev => ({...prev, [tool.id]: {...(prev[tool.id] || {}), [p.name]: v}}))}
                                      />
                                    </div>
                                  ) : (
                                    <input type={p.type === 'password' ? 'password' : 'text'}
                                      placeholder={p.description || p.name}
                                      value={currentVal}
                                      onChange={e => {
                                        const v = e.target.value;
                                        setToolParams(prev => ({...prev, [tool.id]: {...(prev[tool.id] || {}), [p.name]: v}}));
                                      }}
                                      onClick={e => e.stopPropagation()}
                                      style={{flex: 1, fontSize: 12, padding: '3px 6px', border: '1px solid var(--border-2)', borderRadius: 4, background: 'transparent', color: 'var(--text)'}}/>
                                  )}
                                  {p.required && !p.password_id && <span style={{fontSize: 11, color: '#ef4444', paddingTop: boundModel ? 6 : 0}}>*</span>}
                                </div>
                              ); })}
                            </div>
                          );
                        })()}
                      </div>
                    ))}
                  </div>
                </div>
              ) : (
                <div className="remote-debug-picker-dropdown" style={{position: 'static', borderRadius: 10, boxShadow: 'none', border: '1px solid var(--border-2)'}}>
                  <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                    <div className="remote-debug-picker-search">
                      <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                      <input type="text" placeholder="搜索套件名称..." value={suiteSearchText}
                        onChange={e => setSuiteSearchText(e.target.value)}/>
                    </div>
                  </div>
                  <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '6px 10px', borderBottom: '1px solid var(--border-2)', fontSize: 12}}>
                    <span style={{color: 'var(--text-3)'}}>{selectedSuiteId ? '已选择 1 个套件' : '未选择'} · 共 {suites.length} 个套件</span>
                    <div style={{display: 'flex', gap: 6}}>
                      <button className="btn btn-sm" onClick={confirmSuite} disabled={!selectedSuiteId}
                        style={{fontSize: 12, padding: '3px 10px'}}>应用至配置</button>
                    </div>
                  </div>
                  <div className="remote-debug-picker-list" style={{maxHeight: 220}}>
                    {loadingSuites ? (
                      <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                        <i className="bi bi-arrow-repeat spin"/> 加载中...
                      </div>
                    ) : filteredSuites.length === 0 ? (
                      <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>无匹配套件</div>
                    ) : filteredSuites.map(suite => (
                      <div key={suite.id} onClick={() => setSelectedSuiteId(suite.id)} style={{
                        display: 'flex', alignItems: 'center', gap: 8, padding: '8px 10px',
                        borderRadius: 6, cursor: 'pointer',
                        background: selectedSuiteId === suite.id ? 'rgba(34,197,94,0.08)' : 'transparent',
                      }}>
                        <input type="radio" checked={selectedSuiteId === suite.id}
                          readOnly style={{cursor: 'pointer', margin: 0, accentColor: '#22c55e', width: 14, height: 14, flexShrink: 0}}/>
                        <i className="bi bi-collection" style={{fontSize: 14, color: 'var(--text-2)', flexShrink: 0}}/>
                        <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>
                          {suite.name}
                        </span>
                        <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, flexShrink: 0,
                          background: 'rgba(99,102,241,0.12)', color: 'var(--accent)'}}>
                          {suite.tool_type === 'linux_inspection' ? '全功能巡检' : '性能检测'}
                        </span>
                        {suite.description && (
                          <span style={{fontSize: 11, color: 'var(--text-3)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: 1}}>
                            {suite.description}
                          </span>
                        )}
                      </div>
                    ))}
                  </div>
                  {(() => {
                    const suite = suites.find(s => s.id === selectedSuiteId);
                    if (!suite) return null;
                    const modules = (suite.modules || '').split(',');
                    const needsDB = modules.some(m => /^(mysql_deep|db_)/.test(m));
                    if (!needsDB) return null;
                    const needsSQL = modules.some(m => m === 'db_sql');
                    const creds = extraParams.mysql_credentials || [];
                    const updateCred = (i, field, val) => {
                      const next = [...creds];
                      next[i] = {...next[i], [field]: val};
                      setExtraParams({...extraParams, mysql_credentials: next});
                    };
                    const addCred = () => setExtraParams({...extraParams, mysql_credentials: [...creds, {host: '127.0.0.1', port: '3306', user: '', password: ''}]});
                    const removeCred = (i) => setExtraParams({...extraParams, mysql_credentials: creds.filter((_, idx) => idx !== i)});
                    return (
                      <div style={{padding: '8px 10px', borderTop: '1px solid var(--border-2)', fontSize: 12}}>
                        <div style={{display: 'flex', alignItems: 'center', gap: 6, marginBottom: 8, color: '#d97706'}}>
                          <i className="bi bi-database"/><span>该套件包含数据库模块，请填写连接参数</span>
                        </div>
                        {creds.map((c, i) => (
                          <div key={i} style={{marginBottom: 8, border: '1px solid var(--border-2)', borderRadius: 6, padding: 8}}>
                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 6}}>
                              <span style={{color: 'var(--text-2)', fontWeight: 600}}>MySQL #{i + 1}</span>
                              {creds.length > 1 && (
                                <button onClick={() => removeCred(i)} style={{background: 'none', border: 'none', color: '#ef4444', cursor: 'pointer', fontSize: 12}}>
                                  <i className="bi bi-trash"/> 移除
                                </button>
                              )}
                            </div>
                            <div style={{display: 'flex', gap: 8, marginBottom: 6}}>
                              <input type="text" placeholder="主机 (默认 127.0.0.1)"
                                value={c.host}
                                onChange={e => updateCred(i, 'host', e.target.value)}
                                style={{fontSize: 12, padding: '5px 8px', width: '33%'}}/>
                              <input type="text" placeholder="端口 (默认 3306)"
                                value={c.port}
                                onChange={e => updateCred(i, 'port', e.target.value)}
                                style={{fontSize: 12, padding: '5px 8px', width: '20%'}}/>
                              <input type="text" placeholder="用户名 (默认 root)"
                                value={c.user}
                                onChange={e => updateCred(i, 'user', e.target.value)}
                                style={{fontSize: 12, padding: '5px 8px', width: '47%'}}/>
                            </div>
                            <input type="password" placeholder="密码"
                              value={c.password}
                              onChange={e => updateCred(i, 'password', e.target.value)}
                              style={{fontSize: 12, padding: '5px 8px', width: '100%'}}/>
                          </div>
                        ))}
                        <button onClick={addCred} style={{background: 'transparent', border: '1px dashed var(--border-2)', borderRadius: 4, color: 'var(--text-2)', cursor: 'pointer', fontSize: 12, padding: '4px 12px', width: '100%'}}>
                          <i className="bi bi-plus-lg"/> 添加一组 MySQL 凭证
                        </button>
                        {needsSQL && (
                          <textarea placeholder="待审核的 SQL 语句（仅 db_sql 模块需要）"
                            value={extraParams.sql_query}
                            onChange={e => setExtraParams({...extraParams, sql_query: e.target.value})}
                            rows={2} style={{fontSize: 12, padding: '5px 8px', width: '100%', fontFamily: 'monospace', marginTop: 6}}/>
                        )}
                      </div>
                    );
                  })()}
                </div>
              )}
            </div>
            <div className="form-group">
              <label><i className="bi bi-clock" style={{marginRight: 6, color: 'var(--accent)'}}/>执行频率</label>
              <div style={{display: 'flex', gap: 0, marginBottom: 8}}>
                <button onClick={() => setForm({...form, schedule: 'manual'})}
                  style={{
                    fontSize: 12, padding: '5px 14px', border: '1px solid var(--border-2)', cursor: 'pointer',
                    background: 'transparent', boxShadow: form.schedule === 'manual' ? 'inset 0 -2px 0 #1d4ed8' : 'none',
                    color: form.schedule === 'manual' ? 'var(--text)' : 'var(--text-2)',
                    borderRadius: '6px 0 0 6px',
                  }}>手动执行</button>
                <button onClick={() => setForm({...form, schedule: '*/5 * * * *'})}
                  style={{
                    fontSize: 12, padding: '5px 14px', border: '1px solid var(--border-2)', cursor: 'pointer',
                    background: 'transparent', boxShadow: form.schedule !== 'manual' ? 'inset 0 -2px 0 #1d4ed8' : 'none',
                    color: form.schedule !== 'manual' ? 'var(--text)' : 'var(--text-2)',
                    borderRadius: '0 6px 6px 0',
                  }}>周期执行</button>
              </div>
              {form.schedule !== 'manual' && (
                <div>
                  <input value={form.schedule}
                    onChange={e => setForm({...form, schedule: e.target.value})}
                    placeholder="Cron 表达式，如 */5 * * * *（每5分钟）"
                    style={{fontFamily: 'monospace', fontSize: 12, width: '100%', marginBottom: 6}}/>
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
                        onClick={() => setForm({...form, schedule: p.value})}
                        style={{
                          fontSize: 11, padding: '2px 8px', border: '1px solid var(--border-2)', boxShadow: form.schedule === p.value ? 'inset 0 -2px 0 #1d4ed8' : 'none', borderRadius: 4, cursor: 'pointer',
                          background: 'transparent',
                          color: form.schedule === p.value ? 'var(--text)' : 'var(--text-2)',
                        }}>{p.label}</button>
                    ))}
                  </div>
                </div>
              )}
            </div>
            <div className="form-group">
              <label><i className="bi bi-pie-chart" style={{marginRight: 6, color: 'var(--accent)'}}/>分片编号 (任务将分配到对应的服务器分片执行 (0~127)，多机部署时按 shard_id 分流)</label>
              <input type="number" min={0} max={127} value={form.shard_id ?? ''}
                onChange={e => {
                  const raw = e.target.value;
                  setForm({...form, shard_id: raw});
                  if (raw !== '') {
                    const n = Number(raw);
                    if (!Number.isInteger(n) || n < 0 || n > 127) toast.error('分片编号需为 0~127 之间的整数');
                  }
                }}/>
            </div>
              <div className="form-group">
                <label><i className="bi bi-bell" style={{marginRight: 6, color: 'var(--accent)'}}/>告警通知</label>
                {notifyConfigs.length === 0 ? (
                  <div style={{fontSize: 12, color: 'var(--text-3)', padding: '4px 0'}}>
                    暂无可用的通知配置，请先在「平台配置 → 通知配置」中添加
                  </div>
                ) : (
                  <div style={{border: '1px solid var(--border-2)', borderRadius: 6, padding: '8px 10px'}}>
                    {(() => {
                      const grouped = {};
                      for (const c of notifyConfigs) {
                        if (!grouped[c.config_type]) grouped[c.config_type] = [];
                        grouped[c.config_type].push(c);
                      }
                      const els = [];
                      let idx = 0;
                      for (const [type, cfgs] of Object.entries(grouped)) {
                        const t = typeMap[type];
                        els.push(
                          <div key={type} style={idx++ < Object.keys(grouped).length - 1 ? {marginBottom: 8} : {}}>
                            <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 6, display: 'flex', alignItems: 'center', gap: 6}}>
                              {t && <span style={{display: 'flex', alignItems: 'center'}}>{t.icon}</span>}
                              {t ? t.label : type}
                            </div>
                            <div style={{display: 'flex', gap: 6, overflowX: 'auto', whiteSpace: 'nowrap', paddingBottom: 2}}>
                              {cfgs.map(cfg => {
                                const active = selectedNotifyIds.has(cfg.id);
                                const color = t ? t.color : '#6366f1';
                                return (
                                  <label key={cfg.id} style={{
                                    display: 'inline-flex', alignItems: 'center', gap: 6,
                                    padding: '4px 10px', borderRadius: 6, cursor: 'pointer', flexShrink: 0,
                                    border: `1px solid ${active ? color : 'var(--border-2)'}`,
                                    background: active ? color + '15' : 'transparent',
                                    fontSize: 12, userSelect: 'none',
                                  }}>
                                    <input type="checkbox" checked={active}
                                      onChange={() => {
                                        const next = new Set(selectedNotifyIds);
                                        active ? next.delete(cfg.id) : next.add(cfg.id);
                                        setSelectedNotifyIds(next);
                                      }}
                                      style={{margin: 0, width: 12, height: 12, accentColor: color}}/>
                                    {cfg.name}
                                  </label>
                                );
                              })}
                            </div>
                          </div>
                        );
                      }
                      return els;
                    })()}
                  </div>
                )}
              </div>
            <div className="modal-actions">
              <button type="button" className="btn" onClick={() => { setShowForm(false); setEditingTask(null); }}>取消</button>
              <button type="button" className="btn btn-default" onClick={saveTask} disabled={!form.name}>
                <i className="bi bi-pencil-square"/> {editingTask ? '保存' : '创建'}
              </button>
            </div>
          </div>
        </Modal>

        {showPolicy && (
          <div className="modal-overlay">
            <div className="modal-box" style={{maxWidth: 860, maxHeight: 'calc(100vh - 40px)'}} onClick={e => e.stopPropagation()}>
              <div className="modal-accent"/>
              <div className="modal-header">
                <div className="modal-title-group">
                  <span className="modal-icon"><i className="bi bi-sliders"/></span>
                  <h3 className="modal-title">{editingTemplate ? '编辑模板' : '巡检策略模板'}</h3>
                </div>
                {!editingTemplate && (
                  <button className="modal-close" onClick={() => setShowPolicy(false)}>✕</button>
                )}
              </div>
              <div className="modal-body" style={{padding: 0, maxHeight: 'calc(100vh - 160px)', overflow: 'hidden', display: 'flex', flexDirection: 'column'}}>
                {editingTemplate ? (
                  <div style={{padding: 20, overflow: 'auto', flex: 1}}>
                    <div className="form-group">
                      <label>模板名称</label>
                      <input value={templateForm.name} onChange={e => setTemplateForm({...templateForm, name: e.target.value})}
                        placeholder="例如：生产环境基础巡检"/>
                    </div>
                    <div className="form-group">
                      <label>描述</label>
                      <textarea value={templateForm.description} onChange={e => setTemplateForm({...templateForm, description: e.target.value})}
                        rows={2} placeholder="模板用途说明"/>
                    </div>
                    <div className="form-group">
                      <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8}}>
                        <label style={{margin: 0}}>巡检项</label>
                        <button type="button" className="btn btn-sm" onClick={addCheckRow}>
                          <i className="bi bi-plus-circle"/> 添加
                        </button>
                      </div>
                      <div style={{display: 'flex', flexDirection: 'column', gap: 6}}>
                        {templateForm.checks.map((check, i) => (
                          <div key={i} style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                            <span style={{fontSize: 11, color: 'var(--text-3)', width: 20, flexShrink: 0}}>{i + 1}</span>
                            <input value={check.name} onChange={e => updateCheck(i, 'name', e.target.value)}
                              placeholder="项名称" style={{width: '30%', padding: '6px 8px', fontSize: 12}}/>
                            <input value={check.command} onChange={e => updateCheck(i, 'command', e.target.value)}
                              placeholder="执行命令" style={{flex: 1, padding: '6px 8px', fontSize: 12, fontFamily: 'monospace'}}/>
                            <button className="btn-icon btn-danger" onClick={() => removeCheck(i)} title="删除"
                              style={{flexShrink: 0}}><i className="bi bi-x"/></button>
                          </div>
                        ))}
                      </div>
                    </div>
                    <div className="modal-actions" style={{marginTop: 16}}>
                      <button className="btn" onClick={() => setEditingTemplate(null)}>取消</button>
                      <button className="btn btn-default" onClick={saveTemplate} disabled={!templateForm.name}>
                        <i className="bi bi-check"/> 保存模板
                      </button>
                    </div>
                  </div>
                ) : (
                  <div style={{display: 'flex', flex: 1, overflow: 'hidden'}}>
                    <div style={{width: 180, flexShrink: 0, borderRight: '1px solid var(--border)', padding: '12px 0'}}>
                      <button className={`policy-tab ${policyTab === 'preset' ? 'active' : ''}`}
                        onClick={() => setPolicyTab('preset')}>
                        <i className="bi bi-bookmark-fill"/> 预置模板
                      </button>
                      <button className={`policy-tab ${policyTab === 'custom' ? 'active' : ''}`}
                        onClick={() => setPolicyTab('custom')}>
                        <i className="bi bi-pencil-fill"/> 自定义模板
                      </button>
                    </div>
                      <div style={{flex: 1, overflow: 'auto', padding: 16, minHeight: 320}}>
                      {policyTab === 'preset' ? (
                        <div style={{display: 'flex', flexDirection: 'column', gap: 10}}>
                          <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 4}}>
                            基于基础模板快速创建巡检任务，支持模板继承扩展
                          </div>
                          {allTemplates.filter(t => t.category === 'preset').map(tpl => (
                            <div key={tpl.id} className="policy-template-card" onClick={() => setExpandedTemplate(expandedTemplate === tpl.id ? null : tpl.id)}>
                              <div className="policy-template-header">
                                <span className="policy-template-icon"><i className={tpl.icon}/></span>
                                <div style={{flex: 1, minWidth: 0}}>
                                  <div className="policy-template-name">{tpl.name}</div>
                                  <div className="policy-template-desc">{tpl.description}</div>
                                </div>
                                <span className="policy-template-badge">预置</span>
                              </div>
                              {expandedTemplate === tpl.id && (
                                <div className="policy-template-body">
                                  <div style={{display: 'flex', flexDirection: 'column', gap: 4, marginBottom: 10}}>
                                    {tpl.checks.map((c, i) => (
                                      <div key={i} className="policy-check-item">
                                        <code className="policy-check-name">{c.name}</code>
                                        <span className="policy-check-cmd">{c.command}</span>
                                      </div>
                                    ))}
                                  </div>
                                  <button className="btn btn-sm btn-default" onClick={() => applyTemplate(tpl)}>
                                    <i className="bi bi-plus-circle"/> 使用此模板创建任务
                                  </button>
                                </div>
                              )}
                  </div>
                ))}
              </div>
            ) : (
                        <div style={{display: 'flex', flexDirection: 'column', gap: 10}}>
                          <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 4, flexShrink: 0}}>
                            <span style={{fontSize: 12, color: 'var(--text-3)'}}>自定义巡检模板，可继承预置模板扩展</span>
                            <button className="btn btn-sm btn-default" onClick={openNewTemplate} disabled={!canCreate} style={{opacity: canCreate ? 1 : 0.5}}>
                              <i className="bi bi-plus-circle"/> 新建模板
                            </button>
                          </div>
                          {allTemplates.filter(t => t.category === 'custom').length === 0 ? (
                            <div className="empty-state" style={{padding: 24}}>
                              <div className="empty-icon"><i className="bi bi-file-earmark-plus"/></div>
                              <h3>暂无自定义模板</h3>
                              <p>创建您的第一个巡检模板</p>
                            </div>
                          ) : (
                            <div style={{maxHeight: 280, overflow: 'auto', display: 'flex', flexDirection: 'column', gap: 10}}>
                              <div style={{display: 'flex', flexDirection: 'column', gap: 10}}>
                            {allTemplates.filter(t => t.category === 'custom').map(tpl => (
                            <div key={tpl.id} className="policy-template-card" onClick={() => setExpandedTemplate(expandedTemplate === tpl.id ? null : tpl.id)}>
                              <div className="policy-template-header">
                                <span className="policy-template-icon"><i className="bi bi-file-code"/></span>
                                <div style={{flex: 1, minWidth: 0}}>
                                  <div className="policy-template-name">{tpl.name}</div>
                                  <div className="policy-template-desc">{tpl.description || '无描述'}</div>
                                </div>
                                <div style={{display: 'flex', gap: 4, flexShrink: 0}}>
                                  <button className="btn-icon" onClick={e => { e.stopPropagation(); applyTemplate(tpl); }} title="使用模板"
                                    disabled={!canCreate}
                                    style={{opacity: canCreate ? 1 : 0.5}}>
                                    <i className="bi bi-plus-circle" style={{color: canCreate ? 'var(--green)' : 'var(--text-3)'}}/>
                                  </button>
                                  <button className="btn-icon" onClick={e => { e.stopPropagation(); openEditTemplate(tpl); }} title="编辑"
                                    disabled={!canUpdate}
                                    style={{opacity: canUpdate ? 1 : 0.5}}>
                                    <i className="bi bi-pencil"/> 编辑
                                  </button>
                                  <button className="btn-icon btn-danger" onClick={e => { e.stopPropagation(); deleteTemplate(tpl.id); }} title="删除"
                                    disabled={!canDelete}
                                    style={{opacity: canDelete ? 1 : 0.5}}>
                                    <i className="bi bi-trash-fill"/> 删除
                                  </button>
                                </div>
                              </div>
                              {expandedTemplate === tpl.id && (
                                <div className="policy-template-body">
                                  <div style={{display: 'flex', flexDirection: 'column', gap: 4}}>
                                    {tpl.checks.map((c, i) => (
                                      <div key={i} className="policy-check-item">
                                        <code className="policy-check-name">{c.name}</code>
                                        <span className="policy-check-cmd">{c.command}</span>
                                      </div>
                                    ))}
                                  </div>
                                </div>
                              )}
                            </div>
                          ))}
                              </div>
                            </div>
                      )}
                    </div>
                  )}
                </div>
              </div>
            )}
            </div>
          </div>
          </div>
        )}

    {showReportModal && (
      <div className="modal-overlay">
        <div className="modal-box" style={{maxWidth: 860, maxHeight: 'calc(100vh - 40px)'}} onClick={e => e.stopPropagation()}>
          <div className="modal-accent"/>
          <div className="modal-header">
            <div className="modal-title-group">
              <span className="modal-icon"><i className="bi bi-file-text"/></span>
              <h3 className="modal-title">{editingReport ? '编辑报告模板' : '报告模板配置'}</h3>
            </div>
            <button className="modal-close" onClick={() => { setEditingReport(null); setShowReportModal(false); }}>✕</button>
          </div>
          <div className="modal-body" style={{padding: 0, maxHeight: 'calc(100vh - 160px)', overflow: 'hidden', display: 'flex', flexDirection: 'column'}}>
            {editingReport ? (
              <div style={{padding: 20, overflow: 'auto', flex: 1}}>
                <div className="form-group">
                  <label>模板名称</label>
                  <input value={reportForm.name} onChange={e => setReportForm({...reportForm, name: e.target.value})}
                    placeholder="例如：标准HTML报告"/>
                </div>
                <div className="form-group">
                  <label>描述</label>
                  <textarea value={reportForm.description} onChange={e => setReportForm({...reportForm, description: e.target.value})}
                    rows={2} placeholder="模板用途说明"/>
                </div>
                <div className="form-group">
                  <label>模板类型</label>
                  <div style={{display: 'flex', gap: 8}}>
                    {[{key: 'html', label: 'HTML', icon: 'bi bi-code-slash'}, {key: 'custom', label: '自定义', icon: 'bi bi-file-earmark-code'}].map(t => (
                      <button key={t.key} className="btn"
                        onClick={() => setReportForm({...reportForm, type: t.key})}
                        style={reportForm.type === t.key ? {color: 'var(--text)', boxShadow: 'inset 0 -2px 0 #1d4ed8'} : {}}>
                        <i className={t.icon} style={{marginRight: 4}}/>{t.label}
                      </button>
                    ))}
                  </div>
                </div>
                <div className="form-group">
                  <label style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center'}}>
                    <span>模板内容</span>
                    <button className="btn btn-sm" onClick={() => setShowVarRef(prev => !prev)}
                      style={{fontSize: 11, padding: '2px 10px'}}>
                      <i className="bi bi-info-circle"/> 可用变量
                    </button>
                  </label>
                  {showVarRef && (
                    <div style={{marginBottom: 10, border: '1px solid var(--border-2)', borderRadius: 8, padding: 12, fontSize: 12, background: 'var(--surface-2)', maxHeight: 200, overflow: 'auto'}}>
                      <div style={{fontWeight: 600, marginBottom: 8, color: 'var(--text-2)'}}>内置变量参考</div>
                      <table style={{width: '100%', borderCollapse: 'collapse'}}>
                        <thead>
                          <tr style={{borderBottom: '1px solid var(--border)', fontSize: 11, color: 'var(--text-3)'}}>
                            <th style={{textAlign: 'left', padding: '4px 6px'}}>变量名</th>
                            <th style={{textAlign: 'left', padding: '4px 6px'}}>说明</th>
                            <th style={{textAlign: 'left', padding: '4px 6px'}}>类型</th>
                          </tr>
                        </thead>
                        <tbody>
                          {[
                            ['{{ title }}', '报告标题', '文本'],
                            ['{{ task_name }}', '任务名称', '文本'],
                            ['{{ host_name }}', '主机名', '文本'],
                            ['{{ host_ip }}', '主机 IP', '文本'],
                            ['{{ target_type }}', '目标类型', '文本'],
                            ['{{ created_by }}', '创建人', '文本'],
                            ['{{ created_at }}', '创建时间', '文本'],
                            ['{{ inspector }}', '执行人', '文本'],
                            ['{{ check_time }}', '执行时间', '文本'],
                            ['{{ status }}', '原始状态', '文本'],
                            ['{{ status_text }}', '状态文本', '文本'],
                            ['{{ status_color }}', '状态颜色', '文本'],
                            ['{{ generated_at }}', '当前时间', '文本'],
                            ['{{ date }}', '当前日期', '文本'],
                            ['{{ time }}', '当前时间', '文本'],
                            ['{{ year }}', '当前年份', '文本'],
                            ['{{ check_items }}', '巡检项 HTML', 'HTML'],
                            ['{{ checks }}', '巡检项 JSON', 'JSON'],
                            ['{{ targets }}', '目标列表 JSON', 'JSON'],
                            ['{{ kpi_strip }}', 'KPI 指标条 HTML', 'HTML'],
                            ['{{ findings }}', 'AI 发现 HTML', 'HTML'],
                            ['{{ recommendations }}', '修复建议 HTML', 'HTML'],
                            ['{{ ai_analysis }}', 'AI 分析 HTML', 'HTML'],
                          ].map(([name, desc, typ]) => (
                            <tr key={name} style={{borderBottom: '1px solid var(--border-2)'}}>
                              <td style={{padding: '3px 6px', fontFamily: "'DM Mono', monospace", fontSize: 11, color: 'var(--accent)', whiteSpace: 'nowrap'}}>{name}</td>
                              <td style={{padding: '3px 6px', color: 'var(--text-2)'}}>{desc}</td>
                              <td style={{padding: '3px 6px', fontSize: 10}}>
                                <span style={{background: typ === 'HTML' ? 'rgba(16,185,129,0.12)' : typ === 'JSON' ? 'rgba(245,158,11,0.12)' : 'rgba(107,114,128,0.12)', color: typ === 'HTML' ? '#10b981' : typ === 'JSON' ? '#d97706' : '#6b7280', padding: '1px 6px', borderRadius: 4}}>{typ}</span>
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                  <textarea value={reportForm.content} onChange={e => setReportForm({...reportForm, content: e.target.value})}
                    rows={18} style={{fontFamily: "'JetBrains Mono', monospace", fontSize: 12, width: '100%', tabSize: 2}}
                    placeholder={reportForm.type === 'html' ? '<!DOCTYPE html>\n<html>\n...' : '自定义模板内容'}/>
                </div>
                <div className="modal-actions" style={{marginTop: 16}}>
                  <button className="btn" onClick={() => setEditingReport(null)}>取消</button>
                  <button className="btn" onClick={() => previewRender(reportForm.content, reportForm.type)} disabled={!renderTaskId}>
                    <i className="bi bi-eye"/> 预览
                  </button>
                  <button className="btn btn-default" onClick={saveReportTemplate} disabled={!reportForm.name}>
                    <i className="bi bi-check"/> 保存
                  </button>
                </div>
              </div>
            ) : (
              <div style={{padding: 16, overflow: 'auto', flex: 1}}>
                <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12, gap: 12}}>
                  <div style={{display: 'flex', alignItems: 'center', gap: 8, flex: 1}}>
                    <span style={{fontSize: 12, color: 'var(--text-3)', whiteSpace: 'nowrap'}}>变量来源:</span>
                    <select value={renderTaskId} onChange={e => setRenderTaskId(e.target.value)}
                      style={{fontSize: 12, padding: '4px 8px', maxWidth: 240, background: 'var(--surface-2)', color: 'var(--text)', border: '1px solid var(--border-2)', borderRadius: 6, outline: 'none'}}>
                      <option value="">选择巡检任务...</option>
                      {tasks.map(t => <option key={t.id} value={t.id}>{t.name}</option>)}
                    </select>
                  </div>
                  <button className="btn btn-sm btn-default" onClick={openNewReport} disabled={!canCreate} style={{opacity: canCreate ? 1 : 0.5}}>
                    <i className="bi bi-plus-circle"/> 新建模板
                  </button>
                </div>
                {reportTemplates.length === 0 ? (
                  <div className="empty-state" style={{padding: 40}}>
                    <div className="empty-icon"><i className="bi bi-file-earmark-plus"/></div>
                    <h3>暂无报告模板</h3>
                    <p>创建您的第一个报告模板</p>
                  </div>
                ) : (
                  <div style={{display: 'flex', flexDirection: 'column', gap: 10}}>
                    {reportTemplates.map(tpl => (
                      <div key={tpl.id} className="policy-template-card" onClick={() => setExpandedTemplate(expandedTemplate === tpl.id ? null : tpl.id)}>
                        <div className="policy-template-header">
                          <span className="policy-template-icon">
                            <i className={tpl.type === 'html' ? 'bi bi-code-slash' : 'bi bi-file-earmark-code'}/>
                          </span>
                          <div style={{flex: 1, minWidth: 0}}>
                            <div className="policy-template-name">{tpl.name}</div>
                            <div className="policy-template-desc">{tpl.description || '无描述'}</div>
                          </div>
                          <span className="policy-template-badge" style={{background: 'rgba(59,130,246,0.12)', color: '#3b82f6'}}>
                            {tpl.type === 'html' ? 'HTML' : '自定义'}
                          </span>
                          <div style={{display: 'flex', gap: 4, flexShrink: 0, marginLeft: 8}}>
                            <button className="btn-icon" onClick={e => { e.stopPropagation(); generateReport(tpl.id); }} title="生成报告"
                              style={{color: canCreate ? 'var(--green)' : 'var(--text-3)', opacity: canCreate ? 1 : 0.5}} disabled={!renderTaskId || !canCreate}>
                              <i className="bi bi-download"/>
                            </button>
                            <button className="btn-icon" onClick={e => { e.stopPropagation(); openEditReport(tpl); }} title="编辑"
                              disabled={!canUpdate}
                              style={{opacity: canUpdate ? 1 : 0.5}}>
                              <i className="bi bi-pencil"/>
                            </button>
                            <button className="btn-icon btn-danger" onClick={e => { e.stopPropagation(); deleteReportTemplate(tpl.id); }} title="删除"
                              disabled={!canDelete}
                              style={{opacity: canDelete ? 1 : 0.5}}>
                              <i className="bi bi-trash-fill"/>
                            </button>
                          </div>
                        </div>
                        {expandedTemplate === tpl.id && (
                          <div className="policy-template-body">
                            <pre style={{fontSize: 11, fontFamily: "'JetBrains Mono', monospace", background: 'var(--surface-2)', padding: 12, borderRadius: 8, maxHeight: 400, overflow: 'auto', whiteSpace: 'pre-wrap', wordBreak: 'break-all', marginBottom: 10}}>
                              {tpl.content || ''}
                            </pre>
                            <button className="btn btn-sm" onClick={e => { e.stopPropagation(); previewRender(tpl.content, tpl.type); }} disabled={!renderTaskId}>
                              <i className="bi bi-eye"/> 预览
                            </button>
                          </div>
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
    )}
      </div>
    </div>
  );
}
