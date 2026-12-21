import React, {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {usePersistedState} from '../hooks';
import {Navigate, useNavigate} from 'react-router-dom';
import {api, getStoredAuthToken} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getCmdbApiBase} from '../config';
import AppSidebar from '../components/AppSidebar';
import pythonLogo from '../img/python.png';
import shellLogo from '../img/shell.png';
import windowsLogo from '../img/windows.svg';
import NoPermissionPage from '../components/NoPermissionPage';
import Modal from '../components/Modal';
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

const EMPTY_FORM = {
    taskType: 'script',
    workflow_id: '',
    script_id: '',
    script_version_id: '',
    name: '',
    cron_expr: '*/5 * * * *',
    inputText: '{}',
    enabled: true,
    shard_id: '0',
    target_hosts: [],
    exec_mode: 'local',
    target_agents: [],
};

function formatDateTime(value) {
    if (!value) return '—';
    return new Date(value).toLocaleString('zh-CN');
}

function prettyJson(value) {
    if (value === null || value === undefined) return '';
    if (typeof value === 'string') return value;
    return JSON.stringify(value, null, 2);
}

function durationText(ms) {
    if (!ms || ms <= 0) return '—';
    if (ms < 1000) return `${ms}ms`;
    if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`;
    return `${Math.floor(ms / 60000)}m ${Math.floor((ms % 60000) / 1000)}s`;
}

export default function TaskList() {
    const navigate = useNavigate();
    const toast = useToast();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [orchWorkflows, setOrchWorkflows] = useState([]);
    const [scripts, setScripts] = useState([]);
    const [tasks, setTasks] = useState([]);
    const [showModal, setShowModal] = useState(false);
    const [submitting, setSubmitting] = useState(false);
    const [runningTaskId, setRunningTaskId] = useState('');
    const [editingTaskId, setEditingTaskId] = useState('');
    const [form, setForm] = useState(EMPTY_FORM);
    const [noPermission, setNoPermission] = useState(null);
    const [versions, setVersions] = useState([]);
    const [versionsLoading, setVersionsLoading] = useState(false);
    const [paramValues, setParamValues] = useState({});
    const [showAllParams, setShowAllParams] = useState(false);
    const [scriptParams, setScriptParams] = useState([]);
    const [orchParams, setOrchParams] = useState([]);
    const [hosts, setHosts] = useState([]);
    const [showHostPicker, setShowHostPicker] = useState(false);
    const [searchText, setSearchText] = useState('');
    const [agents, setAgents] = useState([]);
    const [showAgentPicker, setShowAgentPicker] = useState(false);
    const [agentSearchText, setAgentSearchText] = useState('');
    const [agentsLoading, setAgentsLoading] = useState(false);
    const [showScriptDropdown, setShowScriptDropdown] = useState(false);
    const pickerRef = useRef(null);
    const agentPickerRef = useRef(null);
    const scriptPickerRef = useRef(null);
    const filteredHosts = hosts.filter(h =>
        h.name.toLowerCase().includes(searchText.toLowerCase()) ||
        (h.ip_address && h.ip_address.toLowerCase().includes(searchText.toLowerCase())) ||
        (h.tags && h.tags.toLowerCase().includes(searchText.toLowerCase()))
    );
    const filteredAgents = agents.filter(a =>
        a.hostname.toLowerCase().includes(agentSearchText.toLowerCase()) ||
        (a.ip && a.ip.toLowerCase().includes(agentSearchText.toLowerCase())) ||
        (a.os && a.os.toLowerCase().includes(agentSearchText.toLowerCase()))
    );
    const onlineAgents = filteredAgents.filter(a => a.status === 'online');
    const getAuthHeaders = () => {
        const token = getStoredAuthToken();
        return token ? {
            Authorization: `Bearer ${token}`,
            'Content-Type': 'application/json'
        } : {'Content-Type': 'application/json'};
    };
    const [currentPage, setCurrentPage] = usePersistedState('taskListPage', 1);
    const [pageSize, setPageSize] = usePersistedState('taskListPageSize', 10);
    const [searchQuery, setSearchQuery] = useState('');
    const [viewMode, setViewMode] = useState(() => localStorage.getItem('taskViewMode') || 'card');
    const [showTaskHistory, setShowTaskHistory] = useState(false);
    const [historyExecutions, setHistoryExecutions] = useState([]);
    const [historySearchQuery, setHistorySearchQuery] = useState('');
    const [historyPage, setHistoryPage] = useState(1);
    const [historyPageSize, setHistoryPageSize] = useState(10);
    const [historyTotal, setHistoryTotal] = useState(0);
    const [historyTotalPages, setHistoryTotalPages] = useState(1);
    const [historyLoading, setHistoryLoading] = useState(false);
    const [historyViewDetail, setHistoryViewDetail] = useState(null);
    const [historyDetailLoading, setHistoryDetailLoading] = useState(false);
    const [historyDetailData, setHistoryDetailData] = useState(null);
    const [historySelectedIds, setHistorySelectedIds] = useState([]);
    const [historyDeleting, setHistoryDeleting] = useState(false);
    const [canDeleteHistory, setCanDeleteHistory] = useState(false);

    // 没有删除权限时不展示批量删除入口，避免点了才报错
    useEffect(() => {
        api.checkPermission('task-history', '*', 'task-history:delete')
            .then(r => setCanDeleteHistory(!!(r && r.allowed)))
            .catch(() => setCanDeleteHistory(false));
    }, []);

    // 列表刷新后剔除已不在当前页（或已被删除）的选中项
    useEffect(() => {
        setHistorySelectedIds(prev => prev.length ? prev.filter(id => historyExecutions.some(e => e.id === id)) : prev);
    }, [historyExecutions]);

    // 运行中的记录后端会跳过删除，前端也不允许勾选
    const historyDeletableIds = historyExecutions.filter(e => e.status !== 'running').map(e => e.id);
    const historyAllSelected = canDeleteHistory && historyDeletableIds.length > 0
        && historyDeletableIds.every(id => historySelectedIds.includes(id));

    const toggleHistorySelectAll = () => {
        setHistorySelectedIds(historyAllSelected ? [] : historyDeletableIds);
    };

    const toggleHistorySelect = (id) => {
        setHistorySelectedIds(prev => prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]);
    };

    const handleBatchDeleteHistory = async () => {
        if (!canDeleteHistory || historySelectedIds.length === 0 || historyDeleting) return;
        if (!window.confirm(`确定删除选中的 ${historySelectedIds.length} 条执行记录吗？此操作不可恢复。`)) return;
        setHistoryDeleting(true);
        try {
            const res = await api.batchDeleteTaskExecutions(historySelectedIds);
            const deletedCount = (res && res.deleted) || historySelectedIds.length;
            setHistorySelectedIds([]);
            // 删除后当前页可能已超出范围（如整页被清空），回退到最后一页
            const maxPage = Math.max(1, Math.ceil(Math.max(0, historyTotal - deletedCount) / historyPageSize));
            const target = Math.min(historyPage, maxPage);
            if (target !== historyPage) {
                setHistoryPage(target);
            } else {
                await loadTaskExecutions(target);
            }
        } catch (error) {
            alert(`删除失败：${error.message || error}`);
        } finally {
            setHistoryDeleting(false);
        }
    };
    const handleViewMode = (mode) => {
        setViewMode(mode);
        localStorage.setItem('taskViewMode', mode);
    };
    const [scriptSelectOpen, setScriptSelectOpen] = useState(false);
    const scriptSelectRef = useRef(null);
    const [scriptSearch, setScriptSearch] = useState('');
    const [orchSearch, setOrchSearch] = useState('');
    const [orchDropdownOpen, setOrchDropdownOpen] = useState(false);
    const orchDropdownRef = useRef(null);
    const availableScripts = useMemo(() => scripts.filter(s => s.category !== '资产发现' && s.category !== '巡检工具'), [scripts]);
    const filteredScripts = useMemo(() => {
        const q = scriptSearch.trim().toLowerCase();
        if (!q) return availableScripts;
        return availableScripts.filter(s =>
            s.name.toLowerCase().includes(q) ||
            (s.description && s.description.toLowerCase().includes(q)) ||
            (s.type && s.type.toLowerCase().includes(q))
        );
    }, [availableScripts, scriptSearch]);

    const orchWorkflowOptions = useMemo(() => orchWorkflows.map((item) => ({
        id: item.id,
        label: item.name,
    })), [orchWorkflows]);

    const filteredOrchWorkflows = useMemo(() => {
        const q = orchSearch.trim().toLowerCase();
        if (!q) return orchWorkflowOptions;
        return orchWorkflowOptions.filter(item =>
            item.label.toLowerCase().includes(q)
        );
    }, [orchWorkflowOptions, orchSearch]);

    const scriptOptions = useMemo(() => scripts
        .filter(s => s.category !== '资产发现' && s.category !== '巡检工具')
        .map((item) => ({id: item.id, label: item.name, type: item.type})), [scripts]);

    const loadData = useCallback(async () => {
        try {
            let denied = false;
            const [orchResult, taskResult, scriptResult, runningExecsResult] = await Promise.allSettled([
                api.listOrchWorkflows(),
                api.listTasks(),
                api.listScripts(),
                api.listRunningExecutions(),
            ]);

            const isPermError = (r) => r.status === 'rejected' && r.reason?.message?.includes('无权限');

            if (orchResult.status === 'fulfilled') {
                setOrchWorkflows(orchResult.value);
            } else {
                setOrchWorkflows([]);
            }

            if (taskResult.status === 'fulfilled') {
                setTasks(taskResult.value);
            } else if (isPermError(taskResult)) {
                denied = true;
            } else {
                console.error(taskResult.reason);
                setTasks([]);
                alert(taskResult.reason?.message || '加载任务失败，请确认服务端已重启并加载最新任务接口');
            }

            if (scriptResult.status === 'fulfilled') {
                setScripts(scriptResult.value);
            } else if (isPermError(scriptResult)) {
                denied = true;
            } else {
                console.error(scriptResult.reason);
                setScripts([]);
            }

            if (denied) {
                setNoPermission(true);
                return;
            }
            setNoPermission(false);

            // Restore spinner for any task that still has a running execution
            if (runningExecsResult.status === 'fulfilled' && Array.isArray(runningExecsResult.value)) {
                runningExecsResult.value.forEach(item => {
                    if (item.task_id && item.id) {
                        setRunningTaskId(item.task_id);
                        pollExecution(item.id, item.task_id);
                    }
                });
            }
        } catch (error) {
            console.error(error);
            alert(error.message || '加载任务失败');
        }
    }, []);

    useEffect(() => {
        loadData();
    }, [loadData]);

    useEffect(() => {
        const handleClickOutside = (e) => {
            if (scriptSelectRef.current && !scriptSelectRef.current.contains(e.target)) {
                setScriptSelectOpen(false);
            }
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, []);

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

    useEffect(() => {
        const handleClickOutside = (e) => {
            if (scriptPickerRef.current && !scriptPickerRef.current.contains(e.target)) {
                setShowScriptDropdown(false);
            }
        };
        if (showScriptDropdown) {
            document.addEventListener('mousedown', handleClickOutside);
        }
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, [showScriptDropdown]);

    useEffect(() => {
        const handleClickOutside = (e) => {
            if (orchDropdownRef.current && !orchDropdownRef.current.contains(e.target)) {
                setOrchDropdownOpen(false);
            }
        };
        if (orchDropdownOpen) {
            document.addEventListener('mousedown', handleClickOutside);
        }
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, [orchDropdownOpen]);

    useEffect(() => {
        if (showModal && hosts.length === 0) {
            const cmdbBase = getCmdbApiBase();
            if (cmdbBase) {
                (async () => {
                    const allHosts = [];
                    let page = 1;
                    while (true) {
                        try {
                            const r = await fetch(`${cmdbBase}/api/hosts?page=${page}&per_page=50&host_type=linux,windows`, {headers: getAuthHeaders()});
                            if (!r.ok) break;
                            const data = await r.json();
                            const items = data.hosts || [];
                            allHosts.push(...items);
                            if (items.length < 50) break;
                            page++;
                        } catch { break; }
                    }
                    setHosts(allHosts);
                })();
            }
        }
    }, [showModal, hosts.length]);

    useEffect(() => {
        if (showModal && agents.length === 0) {
            const cmdbBase = getCmdbApiBase();
            if (cmdbBase) {
                (async () => {
                    setAgentsLoading(true);
                    try {
                        const r = await fetch(`${cmdbBase}/api/agents`, {headers: getAuthHeaders()});
                        if (r.ok) {
                            const data = await r.json();
                            setAgents(data.agents || []);
                        }
                    } catch { } finally { setAgentsLoading(false); }
                })();
            }
        }
    }, [showModal, agents.length]);

    const loadTaskExecutions = useCallback(async (p, ps, silent) => {
        const ps_ = ps !== undefined ? ps : historyPageSize;
        if (!silent) setHistoryLoading(true);
        try {
            const data = await api.listAllTaskExecutions(p, ps_, historySearchQuery);
            setHistoryExecutions(data.executions || []);
            setHistoryTotal(data.total || 0);
            setHistoryTotalPages(data.total_pages || 1);
            setHistoryPage(data.page || p);
        } catch (error) {
            console.error(error);
            setHistoryExecutions([]);
        } finally {
            setHistoryLoading(false);
        }
    }, [historyPageSize, historySearchQuery]);

    useEffect(() => {
        if (showTaskHistory) {
            loadTaskExecutions(historyPage);
        }
    }, [showTaskHistory, historyPage, loadTaskExecutions]);

    useEffect(() => {
        if (!showTaskHistory) return;
        const hasRunning = historyExecutions.some(e => e.status === 'running');
        if (!hasRunning) return;
        const interval = setInterval(() => {
            loadTaskExecutions(historyPage, undefined, true);
        }, 2000);
        return () => clearInterval(interval);
    }, [showTaskHistory, historyExecutions, historyPage, loadTaskExecutions]);

    useEffect(() => {
        if (!showTaskHistory || !historyViewDetail) return;
        (async () => {
            setHistoryDetailLoading(true);
            try {
                const data = await api.getTaskExecution(historyViewDetail);
                setHistoryDetailData(data);
            } catch (err) {
                console.error(err);
                setHistoryDetailData(null);
            } finally {
                setHistoryDetailLoading(false);
            }
        })();
    }, [showTaskHistory, historyViewDetail]);

    const resetForm = useCallback(() => {
        setForm(EMPTY_FORM);
        setEditingTaskId('');
        setShowModal(false);
        setVersions([]);
        setScriptParams([]);
        setParamValues({});
        setShowAllParams(false);
    }, []);

    const updateForm = (patch) => setForm((prev) => ({...prev, ...patch}));

    const openCreateModal = () => {
        setForm({...EMPTY_FORM});
        setEditingTaskId('');
        setShowModal(true);
        setScriptParams([]);
        setOrchParams([]);
        setParamValues({});
        setShowAllParams(false);
    };

    const openEditModal = (task) => {
        const taskType = task.type || 'workflow';
        setForm({
            taskType,
            workflow_id: task.workflow_id || '',
            script_id: task.script_id || '',
            script_version_id: task.script_version_id || '',
            name: task.name,
            cron_expr: task.cron_expr,
            inputText: prettyJson(task.input),
            enabled: Boolean(task.enabled),
            shard_id: String(task.shard_id ?? 0),
            target_hosts: task.target_hosts || [],
            exec_mode: task.exec_mode || 'local',
            target_agents: task.target_agents || [],
        });
        setEditingTaskId(task.id);
        setShowModal(true);
        if (taskType === 'script' && task.script_id) {
            loadVersions(task.script_id);
            const selectedScript = scripts.find(s => s.id === task.script_id);
            if (selectedScript) {
                let params = [];
                try {
                    params = JSON.parse(selectedScript.input_params || '[]');
                } catch {
                    params = [];
                }
                setScriptParams(params);
                setOrchParams([]);
                const init = {};
                params.forEach(p => {
                    init[p.id] = (task.input && task.input[p.id] !== undefined && task.input[p.id] !== null)
                        ? task.input[p.id] : (p.default_value || '');
                });
                setParamValues(init);
                setShowAllParams(false);
            } else {
                setScriptParams([]);
                setOrchParams([]);
                setParamValues({});
            }
        } else if (taskType === 'orchestration' && task.workflow_id) {
            loadOrchParams(task.workflow_id).then((loadedParams) => {
                setScriptParams([]);
                const init = {};
                (loadedParams || []).forEach(p => {
                    init[p.id] = (task.input && task.input[p.id] !== undefined && task.input[p.id] !== null)
                        ? task.input[p.id] : (p.default_value || '');
                });
                setParamValues(init);
                setShowAllParams(false);
            });
        } else {
            setScriptParams([]);
            setOrchParams([]);
            setParamValues({});
        }
    };

    const loadVersions = useCallback(async (scriptId) => {
        if (!scriptId) {
            setVersions([]);
            return;
        }
        setVersionsLoading(true);
        try {
            const data = await api.listScriptVersions(scriptId);
            setVersions(data || []);
        } catch {
            setVersions([]);
        } finally {
            setVersionsLoading(false);
        }
    }, []);

    const loadOrchParams = useCallback(async (workflowId) => {
        if (!workflowId) {
            setOrchParams([]);
            setParamValues({});
            return;
        }
        try {
            const wf = await api.getOrchWorkflow(workflowId);
            let nodes = [];
            try {
                nodes = JSON.parse(wf.nodes || '[]');
            } catch {
                nodes = [];
            }

            // 按节点收集工具绑定的脚本参数
            const taskNodes = nodes.filter(n => n.type === 'task' && n.data?.scriptId);
            const seenParamKeys = new Set();
            const params = [];
            for (const n of taskNodes) {
                const sid = n.data.scriptId;
                const nid = n.id;
                const nodeLabel = n.data?.label || '未命名节点';
                const nodeEnv = n.data?.env || {};
                const script = scripts.find(s => s.id === sid);
                if (!script) continue;
                let inputParams = [];
                try {
                    inputParams = JSON.parse(script.input_params || '[]');
                } catch {
                    inputParams = [];
                }
                for (const p of inputParams) {
                    const pid = p.id || p.name;
                    const envVal = nodeEnv[pid];
                    const paramId = `${nid}__${pid}`;
                    const dedupKey = `${nid}:${pid}`;
                    if (seenParamKeys.has(dedupKey)) continue;
                    seenParamKeys.add(dedupKey);
                    params.push({
                        id: paramId,
                        originalId: pid,
                        name: p.name || p.id,
                        type: p.type || 'string',
                        // 节点已预填值优先，否则回落脚本默认值；都没有则空串，保证参数始终展示且可修改
                        default_value: (envVal !== undefined && envVal !== null && String(envVal).trim() !== '')
                            ? String(envVal)
                            : (p.default_value || ''),
                        required: !!p.required,
                        secret: !!p.secret,
                        password_id: p.password_id || '',
                        password_name: p.password_name || '',
                        // 透传模型绑定信息，便于使用“从模型数据选择”组件
                        model_definition_id: p.model_definition_id || '',
                        model_name: p.model_name || '',
                        display_field: p.display_field || '',
                        display_field_label: p.display_field_label || '',
                        source: 'script',
                        nodeLabel,
                        scriptName: script.name,
                    });
                }
            }

            setOrchParams(params);
            setShowAllParams(false);
            return params;
        } catch {
            setOrchParams([]);
            setParamValues({});
            return [];
        }
    }, [scripts]);

    const handleRefChange = (refId) => {
        setForm((prev) => {
            const next = {...prev, workflow_id: '', script_id: '', script_version_id: ''};
            if (prev.taskType === 'script') {
                next.script_id = refId;
                if (!editingTaskId) {
                    const selected = scriptOptions.find((item) => item.id === refId);
                    next.name = selected ? `${selected.label} 定时任务` : prev.name;
                }
            } else if (prev.taskType === 'orchestration') {
                next.workflow_id = refId;
                if (!editingTaskId) {
                    const selected = orchWorkflowOptions.find((item) => item.id === refId);
                    next.name = selected ? `${selected.label} 定时任务` : prev.name;
                }
            } else {
                next.workflow_id = refId;
                if (!editingTaskId) {
                    const selected = workflowOptions.find((item) => item.id === refId);
                    next.name = selected ? `${selected.label} 定时任务` : prev.name;
                }
            }
            return next;
        });

        if (form.taskType === 'script' && refId) {
            loadVersions(refId);
            const selectedScript = scripts.find(s => s.id === refId);
            if (selectedScript) {
                let params = [];
                try {
                    params = JSON.parse(selectedScript.input_params || '[]');
                } catch {
                    params = [];
                }
                setScriptParams(params);
                const init = {};
                params.forEach(p => {
                    init[p.id] = p.default_value || '';
                });
                setParamValues(init);
                setShowAllParams(false);
            }
        } else if (form.taskType === 'orchestration' && refId) {
            loadOrchParams(refId).then((loadedParams) => {
                const init = {};
                (loadedParams || []).forEach(p => {
                    init[p.id] = p.default_value || '';
                });
                setParamValues(init);
            });
        } else {
            setScriptParams([]);
            setOrchParams([]);
            setParamValues({});
        }
    };

    const handleSubmit = async () => {
        let parsedInput = {};

        if (scriptParams.length > 0) {
            scriptParams.forEach(p => {
                const val = paramValues[p.id];
                if (val !== undefined && val !== '') {
                    parsedInput[p.id] = val;
                } else if (p.default_value) {
                    parsedInput[p.id] = p.default_value;
                } else {
                    parsedInput[p.id] = '';
                }
            });
            try {
                const extra = JSON.parse(form.inputText || '{}');
                if (extra && typeof extra === 'object' && !Array.isArray(extra)) {
                    Object.entries(extra).forEach(([k, v]) => {
                        if (!(k in parsedInput)) {
                            parsedInput[k] = v;
                        }
                    });
                }
            } catch {
                // ignore
            }
        } else if (orchParams.length > 0) {
            orchParams.forEach(p => {
                const key = p.id;
                let val = paramValues[p.id];
                if (val !== undefined && val !== '') {
                    if (p.type === 'number') {
                        parsedInput[key] = Number(val) || 0;
                    } else if (p.type === 'boolean') {
                        parsedInput[key] = val === 'true' || val === true;
                    } else {
                        parsedInput[key] = val;
                    }
                } else if (p.default_value) {
                    parsedInput[key] = p.default_value;
                } else {
                    parsedInput[key] = '';
                }
            });
        } else {
            try {
                parsedInput = JSON.parse(form.inputText || '{}');
            } catch (error) {
                alert('输入参数必须是合法 JSON');
                return;
            }

            if (!parsedInput || typeof parsedInput !== 'object' || Array.isArray(parsedInput)) {
                alert('输入参数必须是 JSON 对象');
                return;
            }
        }

        if (scriptParams.length > 0) {
            const names = scriptParams.filter(p => {
                if (!p.required || p.password_id) return false;
                const val = paramValues[p.id];
                return val === undefined || val === '' || val === null;
            }).map(p => `"${p.name || p.id}"`);
            if (names.length > 0) {
                alert(`请填写必填参数：${names.join('、')}`);
                return;
            }
        } else if (orchParams.length > 0) {
            const missing = orchParams.filter(p => {
                if (!p.required || p.password_id) return false;
                const val = paramValues[p.id];
                return val === undefined || val === '' || val === null;
            }).map(p => `"${p.name || p.id}"`);
            if (missing.length > 0) {
                alert(`请填写必填参数：${missing.join('、')}`);
                return;
            }
        }

        setSubmitting(true);
        try {
            const shardNum = form.shard_id === '' || form.shard_id == null ? 0 : Number(form.shard_id);
            if (!Number.isInteger(shardNum) || shardNum < 0 || shardNum > 127) {
                setSubmitting(false);
                toast.error('分片编号需为 0~127 之间的整数');
                return;
            }
            const payload = {
                type: form.taskType,
                name: form.name,
                cron_expr: form.cron_expr,
                input: parsedInput,
                enabled: form.enabled,
                shard_id: shardNum,
                exec_mode: form.exec_mode,
                target_hosts: form.target_hosts,
                target_agents: form.target_agents,
            };

            if (form.taskType === 'script') {
                payload.script_id = form.script_id;
                payload.script_version_id = form.script_version_id || '';
            } else {
                payload.workflow_id = form.workflow_id;
            }

            if (editingTaskId) {
                await api.updateTask(editingTaskId, payload);
                setTasks(prev => prev.map(t => t.id === editingTaskId ? {...t, ...payload} : t));
            } else {
                await api.createTask(payload);
                await loadData();
            }

            resetForm();
        } catch (error) {
            console.error(error);
            alert(error.message || '保存任务失败');
        } finally {
            setSubmitting(false);
        }
    };

    const handleDelete = async (taskId) => {
        if (!window.confirm('确定删除这个定时任务吗？')) return;
        try {
            await api.deleteTask(taskId);
            await loadData();
        } catch (error) {
            console.error(error);
            alert(error.message || '删除任务失败');
        }
    };

    const pollExecution = async (execId, taskId) => {
        for (let i = 0; i < 120; i++) {
            await new Promise(r => setTimeout(r, 1000));
            try {
                const exec = await api.getTaskExecution(execId);
                if (exec && exec.status !== 'running') {
                    setRunningTaskId(prev => prev === taskId ? '' : prev);
                    return true;
                }
            } catch {
                setRunningTaskId(prev => prev === taskId ? '' : prev);
                return false;
            }
        }
        return false;
    };

    const handleRunNow = async (taskId) => {
        if (!window.confirm('确定立即执行该定时任务吗？')) return;
        setRunningTaskId(taskId);
        try {
            const res = await api.runTask(taskId);
            const execIds = res.execution_ids || (res.execution_id ? [res.execution_id] : []);
            if (execIds.length > 0) {
                // Poll all executions, finish when all are done
                const done = await Promise.all(execIds.map(eid => pollExecution(eid, taskId)));
                await loadData();
                if (!done.every(Boolean)) {
                    setRunningTaskId(prev => prev === taskId ? '' : prev);
                }
            } else {
                alert('无法获取执行ID');
                setRunningTaskId('');
            }
        } catch (error) {
            console.error(error);
            alert(error.message || '手动执行任务失败');
            setRunningTaskId('');
        }
    };

    const handleToggleEnabled = async (task) => {
        const action = task.enabled ? '停用' : '启用';
        if (!window.confirm(`确认${action}定时任务「${task.name || task.id}」吗？${task.enabled ? '停用后该任务将不再按计划执行。' : ''}`)) return;
        try {
            const updated = await api.updateTask(task.id, {enabled: !task.enabled});
            setTasks(prev => prev.map(t => t.id === task.id ? {...t, ...(updated || {enabled: !task.enabled})} : t));
        } catch (error) {
            console.error(error);
            alert(error.message || '切换任务状态失败');
        }
    };

    const filteredTasks = tasks.filter(t =>
        t.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
        (t.type && t.type.toLowerCase().includes(searchQuery.toLowerCase())) ||
        (t.type === 'orchestration' && '工具编排'.includes(searchQuery)) ||
        (t.type === 'script' && '工具库'.includes(searchQuery)) ||
        (t.workflow_name && t.workflow_name.toLowerCase().includes(searchQuery.toLowerCase())) ||
        (t.script_name && t.script_name.toLowerCase().includes(searchQuery.toLowerCase())) ||
        (t.cron_expr && t.cron_expr.toLowerCase().includes(searchQuery.toLowerCase())) ||
        (t.username && t.username.toLowerCase().includes(searchQuery.toLowerCase()))
    );
    const totalPages = Math.max(1, Math.ceil(filteredTasks.length / pageSize));
    const paginatedTasks = filteredTasks.slice((currentPage - 1) * pageSize, currentPage * pageSize);

    const handleLogout = async () => {
        await logout();
        navigate('/login', {replace: true});
    };

    if (!user) return <Navigate to="/login" replace/>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="定时任务"
                    subtitle="定时任务配置"
                    brandIcon="bi bi-alarm"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat task-list-page">
                    <div className="loading-container">
                        <div className="loading-spinner"></div>
                        <p>加载中...</p>
                    </div>
                </div>
            </div>
        );
    }
    if (noPermission) return <NoPermissionPage message="您没有访问任务管理的权限，请联系管理员"
                                               onLogout={handleLogout}/>;

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="定时任务"
                subtitle="定时任务配置"
                brandIcon="bi bi-alarm"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />

            <div className="app-content wrap-flat task-list-page">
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
                <div className="task-sticky-header" style={{background: 'transparent'}}>
                    <div className={`task-filters${showTaskHistory ? ' task-filters-compact' : ''}`}>
                        {!showTaskHistory && (
                        <div className="task-search-box">
                            <span className="search-icon">
                                <i className="bi bi-search"></i>
                            </span>
                            <input
                                type="text"
                                placeholder="搜索定时任务..."
                                value={searchQuery}
                                onChange={e => {
                                    setSearchQuery(e.target.value);
                                    setCurrentPage(1);
                                }}
                                className="task-search-input"
                            />
                        </div>
                        )}

                        {!showTaskHistory && (
                        <button className="btn btn-default" onClick={() => openCreateModal()}>
                            <i className="bi bi-plus-circle"></i>
                            新建定时任务
                        </button>
                        )}
                        <button className="btn btn-default" onClick={() => { setShowTaskHistory(!showTaskHistory); setHistoryViewDetail(null); setHistoryDetailData(null); setHistorySelectedIds([]); }}
                                style={showTaskHistory ? {border: '1px solid var(--border-2)'} : undefined}>
                            {!showTaskHistory && <i className="bi bi-clock-history"></i>}
                            {showTaskHistory ? '返回' : '任务历史'}
                        </button>

                        {showTaskHistory && (
                        <div className="task-search-box">
                            <span className="search-icon">
                                <i className="bi bi-search"></i>
                            </span>
                            <input
                                type="text"
                                placeholder="搜索任务名称 / 资源 / 执行者 / 状态..."
                                value={historySearchQuery}
                                onChange={e => {
                                    setHistorySearchQuery(e.target.value);
                                    setHistoryPage(1);
                                }}
                                className="task-search-input"
                            />
                        </div>
                        )}

                        {showTaskHistory && canDeleteHistory && (
                            <button className="btn btn-default task-batch-delete-btn" onClick={handleBatchDeleteHistory}
                                    disabled={historySelectedIds.length === 0 || historyDeleting}
                                    title={historySelectedIds.length ? '删除选中的执行记录' : '请先勾选要删除的记录'}
                                    style={{
                                        padding: '4px 12px', fontSize: 12, height: 30, borderRadius: 6,
                                        cursor: 'pointer', background: 'transparent',
                                        border: '1px solid #ef4444', color: '#ef4444', whiteSpace: 'nowrap',
                                        opacity: (historySelectedIds.length === 0 || historyDeleting) ? 0.5 : 1,
                                    }}>
                                <i className="bi bi-trash"></i>
                                {historyDeleting ? '删除中...' : `批量删除${historySelectedIds.length ? ` (${historySelectedIds.length})` : ''}`}
                            </button>
                        )}

                        {!showTaskHistory && (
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
                        )}
                    </div>
                </div>

                {showTaskHistory ? (<>
                    <div className="task-scroll-content">
                        {historyLoading ? (
                            <div className="loading-container">
                                <div className="loading-spinner"></div>
                                <p>加载中...</p>
                            </div>
                        ) : historyExecutions.length === 0 ? (
                            <div className="empty-state">
                                <div className="empty-icon"><i className="bi bi-clock-history"></i></div>
                                <p>暂无定时任务执行记录</p>
                            </div>
                        ) : (
                            <div className="table-container">
                                <table className="data-table">
                                    <thead>
                                    <tr>
                                        {canDeleteHistory && (
                                            <th style={{width: 40, textAlign: 'center'}}>
                                                <input
                                                    type="checkbox"
                                                    checked={historyAllSelected}
                                                    onChange={toggleHistorySelectAll}
                                                    disabled={historyLoading || historyDeletableIds.length === 0}
                                                    title="全选本页（运行中的记录除外）"
                                                />
                                            </th>
                                        )}
                                        <th style={{width: 48, textAlign: 'center'}}>#</th>
                                        <th>任务名称</th>
                                        <th>关联资源</th>
                                        <th>执行者</th>
                                        <th>开始时间</th>
                                        <th>状态</th>
                                        <th>耗时</th>
                                        <th>结果</th>
                                    </tr>
                                    </thead>
                                    <tbody>
                                    {historyExecutions.map((exec, index) => (
                                        <tr key={exec.id}>
                                            {canDeleteHistory && (
                                                <td style={{textAlign: 'center'}}>
                                                    <input
                                                        type="checkbox"
                                                        checked={historySelectedIds.includes(exec.id)}
                                                        onChange={() => toggleHistorySelect(exec.id)}
                                                        disabled={exec.status === 'running'}
                                                        title={exec.status === 'running' ? '运行中的记录不可删除' : undefined}
                                                    />
                                                </td>
                                            )}
                                            <td style={{textAlign: 'center', color: 'var(--text-2)', fontSize: 13}}>{(historyPage - 1) * historyPageSize + index + 1}</td>
                                            <td><span style={{fontSize: 12, cursor: 'pointer'}} onClick={() => setHistoryViewDetail(exec.id)}>{exec.ref_name || exec.task_name || '—'}</span></td>
                                            <td style={{fontSize: 12}}>{exec.resource_name || '—'}</td>
                                            <td>{exec.username || '—'}</td>
                                            <td>{formatDateTime(exec.started_at)}</td>
                                            <td>
                                                {exec.status === 'running' ? (
                                                    <span className="task-status-chip running">
                                                        <i className="bi bi-arrow-repeat spin" style={{marginRight: 4, fontSize: 11}}/> 运行中
                                                    </span>
                                                ) : (
                                                    <span className={`task-status-chip ${(exec.status === 'completed' || exec.status === 'success') ? 'enabled' : exec.status === 'failed' ? 'disabled' : exec.status === 'cancelled' ? 'cancelled' : ''}`}>
                                                        {exec.status === 'completed' || exec.status === 'success' ? '成功' : exec.status === 'failed' ? '失败' : exec.status === 'cancelled' ? '已取消' : exec.status || '未知'}
                                                    </span>
                                                )}
                                            </td>
                                            <td>{durationText(exec.duration_ms)}</td>
                                            <td>
                                                <button className="btn-icon"
                                                        onClick={() => setHistoryViewDetail(exec.id)}
                                                        title="详情">
                                                    <i className="bi bi-camera-video"></i>
                                                </button>
                                            </td>
                                        </tr>
                                    ))}
                                    </tbody>
                                </table>
                            </div>
                        )}
                        </div>

                        {historyViewDetail && (
                            <Modal open={!!historyViewDetail} onClose={() => { setHistoryViewDetail(null); setHistoryDetailData(null); }} width={760} title="执行详情" closable={true}>
                                {historyDetailLoading ? (
                                    <div className="loading-container"><div className="loading-spinner"></div><p>加载中...</p></div>
                                ) : historyDetailData ? (
                                    <div style={{height: '60vh', display: 'flex', flexDirection: 'column'}}>
                                        {historyDetailData.ref_name && (
                                            <div className="task-detail-host-badge" style={{marginBottom: 16, flexShrink: 0}}>
                                                {historyDetailData.ref_name || historyDetailData.task_name}
                                                {historyDetailData.resource_name && <span>（{historyDetailData.resource_name}）</span>}
                                            </div>
                                        )}
                                        {historyDetailData.error && (
                                            <div className="task-last-error" style={{marginBottom: 12, flexShrink: 0}}>
                                                错误信息：{historyDetailData.error}
                                            </div>
                                        )}
                                        {historyDetailData.output?.lines ? (
                                            <div style={{flex: 1, minHeight: 0, overflow: 'auto'}}>
                                                <div className="inspect-section-label">原始输出</div>
                                                <pre className="task-history-pre" style={{maxHeight: 'none', background: 'var(--surface-2)', padding: 12, borderRadius: 6, fontSize: 12}}>
                                                    {historyDetailData.output.lines.filter(l => l.type === 'output' || l.type === 'info' || l.type === 'error').map(l => l.text).join('\n')}
                                                </pre>
                                                {(historyDetailData.analysis || historyDetailData.output?.analysis_text) && (
                                                    <>
                                                        <div className="inspect-section-label" style={{marginTop: 12}}>AI 结论分析</div>
                                                        <pre className="task-history-pre" style={{maxHeight: 'none', background: 'var(--surface-1)', padding: 12, borderRadius: 6, border: '1px solid var(--border)', fontSize: 13, lineHeight: 1.6}}>
                                                            {historyDetailData.analysis || historyDetailData.output?.analysis_text}
                                                        </pre>
                                                    </>
                                                )}
                                            </div>
                                        ) : (
                                            <div className="model-detail-field-grid" style={{flex: 1, minHeight: 0, gridTemplateColumns: '1fr 1fr', gridTemplateRows: '1fr'}}>
                                                <div style={{display: 'flex', flexDirection: 'column', background: 'var(--surface-2)', borderColor: 'var(--border)', overflow: 'hidden'}}>
                                                    <span className="model-detail-field-label" style={{flexShrink: 0}}>输入参数</span>
                                                    <pre className="task-history-pre" style={{flex: 1, minHeight: 0, overflow: 'auto', maxHeight: 'none', background: 'var(--surface-2)', color: 'var(--text)', border: 'none', margin: 0}}>{prettyJson(historyDetailData.input)}</pre>
                                                </div>
                                                <div style={{display: 'flex', flexDirection: 'column', background: 'var(--surface-2)', borderColor: 'var(--border)', overflow: 'hidden'}}>
                                                    <span className="model-detail-field-label" style={{flexShrink: 0}}>输出结果</span>
                                                    <pre className="task-history-pre" style={{flex: 1, minHeight: 0, overflow: 'auto', maxHeight: 'none', background: 'var(--surface-2)', color: 'var(--text)', border: 'none', margin: 0}}>{prettyJson(historyDetailData.output)}</pre>
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                ) : null}
                            </Modal>
                        )}

                        {historyExecutions.length > 0 && (
                            <div className="pagination task-fixed-pagination">
                                <span className="pagination-info">共 {historyTotal} 条，第 {historyPage}/{historyTotalPages} 页</span>
<select className="pagination-size-select" value={historyPageSize}
                                    onChange={(e) => { const v = Number(e.target.value); setHistoryPageSize(v); setHistoryPage(1); }}>
                                    <option value={10}>10 条</option>
                                    <option value={20}>20 条</option>
                                    <option value={50}>50 条</option>
                                    <option value={100}>100 条</option>
                                </select>
                                <div>
                                    <button className="btn-sm" disabled={historyPage <= 1}
                                            onClick={() => setHistoryPage(p => p - 1)}>上一页
                                    </button>
                                    <button className="btn-sm" style={{marginLeft: 8}} disabled={historyPage >= historyTotalPages}
                                            onClick={() => setHistoryPage(p => p + 1)}>下一页
                                    </button>
                                </div>
                            </div>
                        )}
                        </>
                ) : (
                <div className="task-scroll-content">
                    {tasks.length === 0 ? (
                        <div className="empty-state">
                            <div className="empty-icon"><i className="bi bi-card-list"/></div>
                            <h3>暂无定时任务</h3>
                            <p>点击上方按钮创建第一个定时任务</p>
                        </div>
                    ) : filteredTasks.length === 0 ? (
                        <div className="empty-state">
                            <div className="empty-icon"><i className="bi bi-search"></i></div>
                            <h3>未找到匹配的定时任务</h3>
                            <p>尝试使用其他关键词搜索</p>
                        </div>
                    ) : viewMode === 'card' ? (
                        <div className="inspection-card-grid">
                            {paginatedTasks.map((task, index) => (
                                <div key={task.id} className="inspection-card"
                                     style={{animationDelay: `${0.04 * index}s`}}>
                                    <div className="inspection-card-header">
                                        <div className="inspection-card-icon">
                                            <i className={task.type === 'script' ? 'bi bi-terminal' : task.type === 'orchestration' ? 'bi bi-diagram-3' : 'bi bi-menu-button-wide-fill'}
                                               style={{fontSize: 15}}/>
                                        </div>
                                        <div className="inspection-card-info">
                                            <div className="inspection-card-name" title={task.name}>{task.name}</div>
                                        </div>
                                    </div>
                                    <div className="inspection-card-body">
                                        <div className="inspection-card-detail" style={{
                                            overflow: 'hidden',
                                            textOverflow: 'ellipsis',
                                            whiteSpace: 'nowrap'
                                        }}>
                                            {task.type === 'script' ? (
                                                <><img src={scriptLogo(task.script_type)}
                                                       style={{
                                                           width: 14,
                                                           height: 14,
                                                           marginRight: 4,
                                                           verticalAlign: 'middle'
                                                       }} alt={task.script_type}/>
                                                    {task.script_name}
                                                    <span style={{
                                                        fontSize: 10,
                                                        padding: '1px 5px',
                                                        borderRadius: 3,
                                                        marginLeft: 6,
                                                        background: 'rgba(217,119,6,0.12)',
                                                        color: 'rgb(217, 119, 6)'
                                                    }}>{task.script_type}</span>
                                                </>
                                            ) : task.workflow_name}
                                        </div>
                                        <div className="inspection-card-detail"
                                             style={{display: 'flex', alignItems: 'center', gap: 12}}>
                                            <code className="task-item-cron">{task.cron_expr}</code>
                                            <span><i className="bi bi-clock" style={{
                                                marginRight: 4,
                                                fontSize: 11
                                            }}/>下次: {formatDateTime(task.next_run_at)}</span>
                                            {task.target_hosts && task.target_hosts.length > 0 && (
                                                <span style={{fontSize: 10, color: 'var(--accent)'}}>
                                                <i className="bi bi-hdd-network"
                                                   style={{marginRight: 3}}/>{task.target_hosts.length}台主机
                                            </span>
                                            )}
                                        </div>
                                        <div style={{display: 'flex', gap: 4, marginTop: 4, alignItems: 'center'}}>
                                        <span style={{fontSize: 11, color: 'var(--text-3)', marginRight: 4}}>
                                            <i className="bi bi-person" style={{marginRight: 3}}/>{task.username || '—'}
                                        </span>
                                            <span
                                                className={`task-item-badge ${task.type === 'script' ? 'badge-amber' : task.type === 'orchestration' ? 'badge-purple' : 'badge-blue'}`}
                                                style={{fontSize: 10, padding: '1px 6px'}}>
                                            {task.type === 'script' ? '工具库' : task.type === 'orchestration' ? '工具编排' : task.type}
                                        </span>
                                            <span
                                                className={`task-item-badge ${task.enabled ? 'badge-green' : 'badge-red'}`}
                                                style={{fontSize: 10, padding: '1px 6px'}}>
                                            {task.enabled ? '已启用' : '已停用'}
                                        </span>
                                        </div>
                                    </div>
                                    <div className="inspection-card-actions" onClick={e => e.stopPropagation()}>
                                         <button className="btn" onClick={() => handleRunNow(task.id)}
                                                disabled={runningTaskId === task.id}
                                                title={runningTaskId === task.id ? '执行中...' : '立即执行'}
                                                 style={{fontSize: 12, padding: '4px 8px', background: 'none', gap: 2, color: runningTaskId === task.id ? 'rgb(217, 119, 6)' : 'var(--text)', opacity: runningTaskId === task.id ? 1 : undefined}}>
                                             {runningTaskId === task.id ? <><i className="bi bi-arrow-repeat spin"/>执行中</> : <><i className="bi bi-play-fill" style={{color: 'rgb(34, 197, 94)'}}/>执行</>}
                                        </button>
                                        <label className="toggle-switch" onClick={e => e.stopPropagation()} style={{margin: '0 4px'}}>
                                            <input type="checkbox" checked={task.enabled}
                                                   onChange={() => handleToggleEnabled(task)}/>
                                            <span className="toggle-track"/>
                                        </label>
                                        <button className="btn" onClick={() => openEditModal(task)} title="编辑"
                                                style={{fontSize: 12, padding: '4px 8px', background: 'none', color: 'var(--text)'}}>
                                            <i className="bi bi-pencil-fill" style={{color: 'rgb(107, 114, 128)'}}/> 编辑
                                        </button>
                                        <button className="btn" onClick={() => handleDelete(task.id)} title="删除"
                                                style={{fontSize: 12, padding: '4px 8px', background: 'none', color: '#ef4444'}}>
                                            <i className="bi bi-trash-fill"/> 删除
                                        </button>
                                    </div>
                                </div>
                            ))}
                        </div>
                    ) : (
                        <div className="task-list-container">
                            <div className="task-card-list">
                                {paginatedTasks.map((task, index) => (
                                    <div key={task.id} className="task-item"
                                         style={{animationDelay: `${0.04 * index}s`}}>
                                        <div className="task-item-row-top">
                                            <span className="task-item-name" title={task.name}>{task.name}</span>
                                            <span
                                                className={`task-item-badge ${task.type === 'script' ? 'badge-amber' : task.type === 'orchestration' ? 'badge-purple' : 'badge-blue'}`}>
                                            {task.type === 'script' ? '工具库' : task.type === 'orchestration' ? '工具编排' : task.type}
                                        </span>
                                            <span
                                                className={`task-item-badge ${task.enabled ? 'badge-green' : 'badge-red'}`}>
                                            {task.enabled ? '已启用' : '已停用'}
                                        </span>
                                            <code className="task-item-cron">{task.cron_expr}</code>
                                            {task.target_hosts && task.target_hosts.length > 0 && (
                                                <span style={{fontSize: 10, color: 'var(--accent)', marginLeft: 8}}>
                                                <i className="bi bi-hdd-network"
                                                   style={{marginRight: 3}}/>{task.target_hosts.length}台主机
                                            </span>
                                            )}
                                        </div>
                                        <div className="task-item-row-bottom">
                                        <span className="task-item-desc">
                                            {task.type === 'script' ? (
                                                <><img src={scriptLogo(task.script_type)}
                                                       style={{
                                                           width: 14,
                                                           height: 14,
                                                           marginRight: 4,
                                                           verticalAlign: 'middle'
                                                       }} alt={task.script_type}/>
                                                    {task.script_name}
                                                    <span style={{
                                                        fontSize: 10,
                                                        padding: '1px 5px',
                                                        borderRadius: 3,
                                                        marginLeft: 6,
                                                        background: 'rgba(217,119,6,0.12)',
                                                        color: 'rgb(217, 119, 6)'
                                                    }}>{task.script_type}</span>
                                                </>
                                            ) : task.workflow_name}
                                        </span>
                                            <div className="task-item-meta">
                                                <div className="task-item-meta-cell">
                                                    <span className="meta-label">创建者</span>
                                                    <span className="meta-val">{task.username || '—'}</span>
                                                </div>
                                                <div className="task-item-meta-cell">
                                                    <span className="meta-label">下次执行</span>
                                                    <span className="meta-val">{formatDateTime(task.next_run_at)}</span>
                                                </div>
                                                <div className="task-item-meta-cell task-item-actions">
                                                    <button className="btn-icon" onClick={() => openEditModal(task)}
                                                            title="编辑">
                                                        <i className="bi bi-pencil-fill"/> 编辑
                                                    </button>
                                                     <button className="btn-icon" onClick={() => handleRunNow(task.id)}
                                                            disabled={runningTaskId === task.id}
                                                            title={runningTaskId === task.id ? '执行中...' : '立即执行'}
                                                             style={{color: runningTaskId === task.id ? 'rgb(217, 119, 6)' : 'rgb(34, 197, 94)'}}>
                                                         {runningTaskId === task.id ? <><i className="bi bi-arrow-repeat spin" style={{marginRight: 2}}/> 执行中</> : <><i className="bi bi-play-fill"/> 执行</>}
                                                    </button>
                                                    <label className="toggle-switch" onClick={e => e.stopPropagation()}>
                                                        <input type="checkbox" checked={task.enabled}
                                                               onChange={() => handleToggleEnabled(task)}/>
                                                        <span className="toggle-track"/>
                                                    </label>
                                                    <button className="btn-icon btn-danger"
                                                            onClick={() => handleDelete(task.id)} title="删除">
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
                )}

                {filteredTasks.length > 0 && !showTaskHistory && (
                    <div className="pagination task-fixed-pagination">
                        <span
                            className="pagination-info">共 {filteredTasks.length} 条，第 {currentPage}/{totalPages} 页</span>
                        <select className="pagination-size-select"
                                value={pageSize}
                                onChange={(e) => setPageSize(Number(e.target.value))}>
                            <option value={10}>10 条</option>
                            <option value={20}>20 条</option>
                            <option value={50}>50 条</option>
                        </select>
                        <div>
                            <button className="btn-sm" disabled={currentPage <= 1}
                                    onClick={() => setCurrentPage(p => p - 1)}>上一页
                            </button>
                            <button className="btn-sm" style={{marginLeft: 8}}
                                    disabled={currentPage >= totalPages}
                                    onClick={() => setCurrentPage(p => p + 1)}>下一页
                            </button>
                        </div>
                    </div>
                )}
                </div>

                {showModal && (
                    <div className="modal-overlay">
                        <div className="modal-box task-modal">
                            <div className="modal-accent"/>
                            <div className="modal-header">
                                <div className="modal-title-group">
                                    <span className="modal-icon"><i className="bi bi-alarm"/></span>
                                    <h3 className="modal-title">{editingTaskId ? '编辑定时任务' : '新建定时任务'}</h3>
                                </div>
                                <button className="modal-close" onClick={resetForm}>✕</button>
                            </div>
                            <div className="modal-body">
                                <div className="form-group">
                                    <label>任务类型</label>
                                    <div className="task-type-toggle">
                                        <button
                                            type="button"
                                            className={`task-type-btn ${form.taskType === 'script' ? 'active' : ''}`}
                                            onClick={() => {
                                                setVersions([]);
                                                setScriptParams([]);
                                                setOrchParams([]);
                                                setParamValues({});
                                                updateForm({taskType: 'script', script_version_id: ''});
                                            }}
                                        >
                                            <i className="bi bi-terminal"></i> 工具库
                                        </button>
                                        <button
                                            type="button"
                                            className={`task-type-btn ${form.taskType === 'orchestration' ? 'active' : ''}`}
                                            onClick={() => {
                                                setVersions([]);
                                                setScriptParams([]);
                                                setOrchParams([]);
                                                setParamValues({});
                                                updateForm({taskType: 'orchestration', script_version_id: ''});
                                            }}
                                        >
                                            <i className="bi bi-diagram-3"></i> 工具编排
                                        </button>
                                    </div>
                                </div>

                                <div className="form-group">
                                    <label>{form.taskType === 'script' ? '关联脚本' : '关联工具编排'}</label>
                                    {form.taskType === 'script' ? (
                                        <div ref={scriptPickerRef} style={{position: 'relative'}}>
                                            <div onClick={() => { setShowScriptDropdown(!showScriptDropdown); setScriptSearch(''); }}
                                                style={{
                                                    width: '100%', padding: '8px 10px', borderRadius: 6,
                                                    border: '1px solid var(--border-2)', background: 'var(--surface)',
                                                    color: 'var(--text)', fontSize: 13, cursor: 'pointer',
                                                    display: 'flex', alignItems: 'center', gap: 8, userSelect: 'none'
                                                }}>
                                                {form.script_id ? (() => {
                                                    const s = scripts.find(x => x.id === form.script_id);
                                                    return s ? <>
                                                        <img src={scriptLogo(s.type)} style={{width: 18, height: 18, flexShrink: 0}} alt={s.type}/>
                                                        <span style={{flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>{s.name}</span>
                                                        <span style={{fontSize: 11, padding: '1px 6px', borderRadius: 4, background: 'var(--bg-muted)', color: 'var(--text-3)', textTransform: 'uppercase', flexShrink: 0}}>{scriptTypeLabel(s.type)}</span>
                                                    </> : <span style={{color: 'var(--text-3)'}}>请选择工具库工具</span>;
                                                })() : <span style={{color: 'var(--text-3)'}}>请选择工具库工具</span>}
                                                <i className="bi bi-chevron-down" style={{marginLeft: 'auto', fontSize: 12, color: 'var(--text-3)'}}/>
                                            </div>
                                            {form.script_id && scripts.some(x => x.id === form.script_id) && (
                                                <a href={`/scripts/${form.script_id}`} target="_blank" rel="noopener noreferrer"
                                                   onClick={e => e.stopPropagation()}
                                                   style={{display: 'inline-flex', alignItems: 'center', gap: 4, fontSize: 12, color: 'var(--accent)', marginTop: 6, cursor: 'pointer', textDecoration: 'none'}}>
                                                    <i className="bi bi-box-arrow-up-right"/> 查看脚本详情
                                                </a>
                                            )}
                                            {showScriptDropdown && (
                                                <div style={{
                                                    position: 'absolute', top: '100%', left: 0, right: 0, zIndex: 100,
                                                    marginTop: 4, borderRadius: 0, border: '1px solid var(--border-2)',
                                                    background: 'var(--bg-surface)', boxShadow: '0 8px 24px rgba(0,0,0,0.12)',
                                                    maxHeight: 220, overflowY: 'auto'
                                                }}>
                                                    <div className="task-script-search-sticky">
                                                        <div className="task-script-search-box">
                                                            <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                                            <input
                                                                type="text"
                                                                className="task-script-search-input"
                                                                placeholder="搜索工具..."
                                                                value={scriptSearch}
                                                                onChange={(e) => setScriptSearch(e.target.value)}
                                                                onClick={(e) => e.stopPropagation()}
                                                            />
                                                            {scriptSearch && (
                                                                <i className="bi bi-x-circle-fill" style={{fontSize: 12, color: 'var(--text-3)', cursor: 'pointer'}}
                                                                   onClick={(e) => { e.stopPropagation(); setScriptSearch(''); }}/>
                                                            )}
                                                        </div>
                                                    </div>
                                                    {filteredScripts.map(s => (
                                                        <div key={s.id} onClick={() => { handleRefChange(s.id); setShowScriptDropdown(false); setScriptSearch(''); }}
                                                            style={{
                                                                padding: '7px 10px', cursor: 'pointer', display: 'flex', alignItems: 'center', gap: 8,
                                                                borderBottom: '1px solid var(--border)', fontSize: 13,
                                                                background: form.script_id === s.id ? 'var(--accent-bg)' : 'transparent',
                                                                transition: 'background 0.1s'
                                                            }}
                                                            onMouseEnter={e => e.currentTarget.style.background = form.script_id === s.id ? 'var(--accent-bg)' : 'var(--bg-muted)'}
                                                            onMouseLeave={e => e.currentTarget.style.background = form.script_id === s.id ? 'var(--accent-bg)' : 'transparent'}>
                                                            <img src={scriptLogo(s.type)} style={{width: 20, height: 20, flexShrink: 0}} alt={s.type}/>
                                                            <div style={{flex: 1, minWidth: 0}}>
                                                                <div style={{fontWeight: 500, color: 'var(--text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>{s.name}</div>
                                                                <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 1}}>{s.description || s.type}</div>
                                                            </div>
                                                            <span style={{fontSize: 11, padding: '2px 8px', borderRadius: 4, background: 'var(--bg-muted)', color: 'var(--text-3)', textTransform: 'uppercase', flexShrink: 0}}>{scriptTypeLabel(s.type)}</span>
                                                        </div>
                                                    ))}
                                                    {filteredScripts.length === 0 && (
                                                        <div style={{padding: '10px', fontSize: 12, color: 'var(--text-3)', textAlign: 'center'}}>{scriptSearch ? '未找到匹配的工具' : '暂无可用工具'}</div>
                                                    )}
                                                </div>
                                            )}
                                        </div>
                                    ) : (
                                        <div ref={orchDropdownRef} style={{position: 'relative'}}>
                                            <div onClick={() => { setOrchDropdownOpen(!orchDropdownOpen); setOrchSearch(''); }}
                                                style={{
                                                    width: '100%', padding: '8px 10px', borderRadius: 6,
                                                    border: '1px solid var(--border-2)', background: 'var(--surface)',
                                                    color: 'var(--text)', fontSize: 13, cursor: 'pointer',
                                                    display: 'flex', alignItems: 'center', gap: 8, userSelect: 'none'
                                                }}>
                                                {form.workflow_id ? (() => {
                                                    const w = orchWorkflowOptions.find(x => x.id === form.workflow_id);
                                                    return w ? (
                                                        <span style={{flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                                            <i className="bi bi-diagram-3" style={{marginRight: 6, color: 'var(--accent)'}}/>{w.label}
                                                        </span>
                                                    ) : <span style={{color: 'var(--text-3)'}}>请选择工具编排</span>;
                                                })() : <span style={{color: 'var(--text-3)'}}>请选择工具编排</span>}
                                                <i className="bi bi-chevron-down" style={{marginLeft: 'auto', fontSize: 12, color: 'var(--text-3)'}}/>
                                            </div>
                                            {orchDropdownOpen && (
                                                <div style={{
                                                    position: 'absolute', top: '100%', left: 0, right: 0, zIndex: 100,
                                                    marginTop: 4, borderRadius: 0, border: '1px solid var(--border-2)',
                                                    background: 'var(--bg-surface)', boxShadow: '0 8px 24px rgba(0,0,0,0.12)',
                                                    maxHeight: 220, overflowY: 'auto'
                                                }}>
                                                    <div className="task-script-search-sticky">
                                                        <div className="task-script-search-box">
                                                            <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                                            <input
                                                                type="text"
                                                                className="task-script-search-input"
                                                                placeholder="搜索工具编排..."
                                                                value={orchSearch}
                                                                onChange={(e) => setOrchSearch(e.target.value)}
                                                                onClick={(e) => e.stopPropagation()}
                                                            />
                                                            {orchSearch && (
                                                                <i className="bi bi-x-circle-fill" style={{fontSize: 12, color: 'var(--text-3)', cursor: 'pointer'}}
                                                                   onClick={(e) => { e.stopPropagation(); setOrchSearch(''); }}/>
                                                            )}
                                                        </div>
                                                    </div>
                                                    {filteredOrchWorkflows.map(item => (
                                                        <div key={item.id} onClick={() => { handleRefChange(item.id); setOrchDropdownOpen(false); setOrchSearch(''); }}
                                                            style={{
                                                                padding: '7px 10px', cursor: 'pointer', display: 'flex', alignItems: 'center', gap: 8,
                                                                borderBottom: '1px solid var(--border)', fontSize: 13,
                                                                background: form.workflow_id === item.id ? 'var(--accent-bg)' : 'transparent',
                                                                transition: 'background 0.1s'
                                                            }}
                                                            onMouseEnter={e => e.currentTarget.style.background = form.workflow_id === item.id ? 'var(--accent-bg)' : 'var(--bg-muted)'}
                                                            onMouseLeave={e => e.currentTarget.style.background = form.workflow_id === item.id ? 'var(--accent-bg)' : 'transparent'}>
                                                            <i className="bi bi-diagram-3" style={{color: 'var(--accent)', fontSize: 15, flexShrink: 0}}/>
                                                            <div style={{flex: 1, minWidth: 0}}>
                                                                <div style={{fontWeight: 500, color: 'var(--text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>{item.label}</div>
                                                            </div>
                                                            <span style={{fontSize: 11, padding: '2px 8px', borderRadius: 4, background: 'var(--bg-muted)', color: 'var(--text-3)', textTransform: 'uppercase', flexShrink: 0}}>编排</span>
                                                        </div>
                                                    ))}
                                                    {filteredOrchWorkflows.length === 0 && (
                                                        <div style={{padding: '10px', fontSize: 12, color: 'var(--text-3)', textAlign: 'center'}}>{orchSearch ? '未找到匹配的编排' : '暂无可用编排'}</div>
                                                    )}
                                                </div>
                                            )}
                                        </div>
                                    )}
                                </div>

                                {form.taskType === 'script' && form.script_id && (
                                    <div className="form-group">
                                        <label>脚本版本（不选则默认最新）</label>
                                        <select value={form.script_version_id}
                                                onChange={(event) => updateForm({script_version_id: event.target.value})}>
                                            <option value="">最新版本（默认）</option>
                                            {versionsLoading ? (
                                                <option disabled>加载中...</option>
                                            ) : versions.length === 0 ? (
                                                <option disabled>暂无版本</option>
                                            ) : (
                                                versions.map((v) => (
                                                    <option key={v.id} value={v.id}>{v.version}</option>
                                                ))
                                            )}
                                        </select>
                                    </div>
                                )}

                                {form.taskType === 'script' && scriptParams.length > 0 && (
                                    <div className="form-group">
                                        <label>脚本参数</label>
                                        <div style={{
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 8,
                                            padding: '8px 12px',
                                            background: 'var(--surface-2)',
                                        }}>
                                            {scriptParams.slice(0, 3).map(p => (
                                                <div key={p.id} className="form-group" style={{marginBottom: 8}}>
                                                    <label style={{fontSize: 12}}>
                                                        {p.name || p.id}
                                                        {p.required ? <span
                                                            style={{color: '#ef4444', marginLeft: 2}}>*</span> : null}
                                                        {p.model_definition_id && p.display_field && (
                                                            <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 8, marginLeft: 6,
                                                                background: 'rgba(148,163,184,0.22)', color: 'var(--text-2)', fontWeight: 500}}>
                                                                <i className="bi bi-database" style={{marginRight: 3}}/>模型数据
                                                            </span>
                                                        )}
                                                    </label>
                                                    {p.password_id ? (
                                                        <div style={{fontSize: 12, color: 'var(--text-3)', padding: '6px 0'}}>
                                                            <i className="bi bi-shield-lock" style={{color: '#16a34a', marginRight: 4}}/>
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
                                                        <input
                                                            type={p.secret ? "password" : "text"}
                                                            value={paramValues[p.id] || ''}
                                                            onChange={e => setParamValues(prev => ({
                                                                ...prev,
                                                                [p.id]: e.target.value
                                                            }))}
                                                            placeholder={`请输入${p.name || p.id}`}
                                                        />
                                                    )}
                                                </div>
                                            ))}
                                            {scriptParams.length > 3 && (
                                                <>
                                                    {showAllParams && scriptParams.slice(3).map(p => (
                                                        <div key={p.id} className="form-group"
                                                             style={{marginBottom: 8}}>
                                                            <label style={{fontSize: 12}}>
                                                                {p.name || p.id}
                                                                {p.required ? <span style={{
                                                                    color: '#ef4444',
                                                                    marginLeft: 2
                                                                }}>*</span> : null}
                                                                {p.model_definition_id && p.display_field && (
                                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 8, marginLeft: 6,
                                                                        background: 'rgba(148,163,184,0.22)', color: 'var(--text-2)', fontWeight: 500}}>
                                                                        <i className="bi bi-database" style={{marginRight: 3}}/>模型数据
                                                                    </span>
                                                                )}
                                                            </label>
                                                            {p.password_id ? (
                                                                <div style={{fontSize: 12, color: 'var(--text-3)', padding: '6px 0'}}>
                                                                    <i className="bi bi-shield-lock" style={{color: '#16a34a', marginRight: 4}}/>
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
                                                                <input
                                                                    type={p.secret ? "password" : "text"}
                                                                    value={paramValues[p.id] || ''}
                                                                    onChange={e => setParamValues(prev => ({
                                                                        ...prev,
                                                                        [p.id]: e.target.value
                                                                    }))}
                                                                    placeholder={`请输入${p.name || p.id}`}
                                                                />
                                                            )}
                                                        </div>
                                                    ))}
                                                    <button
                                                        type="button"
                                                        onClick={() => setShowAllParams(!showAllParams)}
                                                        style={{
                                                            background: 'none',
                                                            border: 'none',
                                                            color: 'var(--accent)',
                                                            cursor: 'pointer',
                                                            fontSize: 12,
                                                            padding: '4px 0',
                                                            display: 'flex',
                                                            alignItems: 'center',
                                                            gap: 4,
                                                        }}
                                                    >
                                                        {showAllParams ? '收起' : `展开全部 (剩余 ${scriptParams.length - 3} 个)`}
                                                        <i className={`bi bi-chevron-${showAllParams ? 'up' : 'down'}`}
                                                           style={{fontSize: 10}}/>
                                                    </button>
                                                </>
                                            )}
                                        </div>
                                    </div>
                                )}
                                {form.taskType === 'orchestration' && orchParams.length > 0 && (() => {
                                    const grouped = {};
                                    orchParams.forEach(p => {
                                        const key = p.nodeLabel || '默认';
                                        if (!grouped[key]) grouped[key] = [];
                                        grouped[key].push(p);
                                    });
                                    const groupKeys = Object.keys(grouped);
                                    return (
                                        <div className="form-group">
                                            <label>流程参数</label>
                                            <div style={{
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 8,
                                                padding: '8px 12px',
                                                background: 'var(--surface-2)',
                                            }}>
                                                {groupKeys.map(gk => {
                                                    const items = grouped[gk];
                                                    return (
                                                        <div key={gk}
                                                             style={{marginBottom: groupKeys.length > 1 ? 10 : 0}}>
                                                            {groupKeys.length > 1 && (
                                                                <div style={{
                                                                    fontSize: 11,
                                                                    color: 'var(--text-3)',
                                                                    marginBottom: 4,
                                                                    fontWeight: 500
                                                                }}>
                                                                    <i className="bi bi-box-seam"
                                                                       style={{marginRight: 4, fontSize: 10}}/>
                                                                    {gk}
                                                                </div>
                                                            )}
                                                            {items.map(p => (
                                                                <div key={p.id} className="form-group"
                                                                     style={{marginBottom: 8}}>
                                                                    <label style={{fontSize: 12}}>
                                                                        {p.name || p.id}
                                                                        {p.required ? <span style={{
                                                                            color: '#ef4444',
                                                                            marginLeft: 2
                                                                        }}>*</span> : null}
                                                                        {p.secret ? <span style={{
                                                                            marginLeft: 4,
                                                                            fontSize: 11,
                                                                            color: 'var(--text-3)'
                                                                        }}>(密文)</span> : null}
                                                                        {p.model_definition_id && p.display_field && (
                                                                            <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 8, marginLeft: 6,
                                                                                background: 'rgba(148,163,184,0.22)', color: 'var(--text-2)', fontWeight: 500}}>
                                                                                <i className="bi bi-database" style={{marginRight: 3}}/>模型数据
                                                                            </span>
                                                                        )}
                                                                    </label>
                                                                    {p.password_id ? (
                                                                        <div style={{fontSize: 12, color: 'var(--text-3)', padding: '6px 0'}}>
                                                                            <i className="bi bi-shield-lock" style={{color: '#16a34a', marginRight: 4}}/>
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
                                                                        <input
                                                                            type={p.secret ? 'password' : p.type === 'number' ? 'number' : 'text'}
                                                                            value={paramValues[p.id] || ''}
                                                                            onChange={e => setParamValues(prev => ({
                                                                                ...prev,
                                                                                [p.id]: e.target.value
                                                                            }))}
                                                                            placeholder={`请输入${p.name || p.id}`}
                                                                        />
                                                                    )}
                                                                </div>
                                                            ))}
                                                        </div>
                                                    );
                                                })}
                                            </div>
                                        </div>
                                    );
                                })()}
                                {form.taskType === 'workflow' && (
                                    <div className="form-group">
                                        <label>输入参数 JSON</label>
                                        <textarea
                                            className="code-textarea task-json-input"
                                            value={form.inputText}
                                            onChange={(event) => updateForm({inputText: event.target.value})}
                                            rows={10}
                                            placeholder={"{\n  \"input_text\": \"hello\"\n}"}
                                        />
                                    </div>
                                )}

                                <div className="form-group">
                                    <label>任务名称</label>
                                    <input
                                        value={form.name}
                                        onChange={(event) => updateForm({name: event.target.value})}
                                        placeholder="例如：日报生成任务"
                                    />
                                </div>

                                <div className="form-group">
                                    <label>Cron 表达式：(分 时 日 月 星期，例如 0 9 * * 1-5 表示工作日 9:00 执行)</label>
                                    <input
                                        value={form.cron_expr}
                                        onChange={(event) => updateForm({cron_expr: event.target.value})}
                                        placeholder="*/5 * * * *"
                                    />
                                    <div className="form-hint">支持 <code>*</code>、<code>*/n</code>、区间和逗号组合。
                                    </div>
                                </div>

                                <div className="form-group">
                                    <label>分片编号（任务将分配到对应的服务器分片执行 (0~127)，多机部署时按 shard_id 分流）</label>
                                    <input
                                        type="number"
                                        min="0"
                                        max="127"
                                        value={form.shard_id}
                                        onChange={(event) => {
                                            const raw = event.target.value;
                                            updateForm({shard_id: raw});
                                            if (raw !== '') {
                                                const n = Number(raw);
                                                if (!Number.isInteger(n) || n < 0 || n > 127) toast.error('分片编号需为 0~127 之间的整数');
                                            }
                                        }}
                                    />
                                </div>

                                <div className="form-group">
                                    <label>执行方式</label>
                                    <div className="task-type-toggle" style={{marginBottom: 10}}>
                                        <button type="button" className={`task-type-btn ${form.exec_mode === 'local' ? 'active' : ''}`}
                                                onClick={() => updateForm({exec_mode: 'local', target_hosts: [], target_agents: []})}>
                                            <i className="bi bi-pc-display-horizontal"/> 本地执行
                                        </button>
                                        <button type="button" className={`task-type-btn ${form.exec_mode === 'remote' ? 'active' : ''}`}
                                                onClick={() => updateForm({exec_mode: 'remote'})}>
                                            <i className="bi bi-hdd-network"/> 远程执行
                                        </button>
                                        <button type="button" className={`task-type-btn ${form.exec_mode === 'agent' ? 'active' : ''}`}
                                                onClick={() => updateForm({exec_mode: 'agent', target_hosts: []})}>
                                            <i className="bi bi-cpu"/> Agent执行
                                        </button>
                                    </div>

                                    {form.exec_mode === 'local' && (
                                        <div style={{fontSize: 13, color: 'var(--text-3)', padding: '4px 0'}}>
                                            <i className="bi bi-info-circle" style={{marginRight: 4}}/>
                                            任务将在当前服务器本地执行。
                                        </div>
                                    )}

                                    {form.exec_mode === 'remote' && (
                                        <div ref={pickerRef} style={{position: 'relative'}}>
                                            <div className="remote-debug-select-box" onClick={() => { setShowHostPicker(!showHostPicker); setSearchText(''); }}>
                                                {form.target_hosts.length > 0 ? (
                                                    <div style={{display: 'flex', flexWrap: 'wrap', gap: 4}}>
                                                        {form.target_hosts.map(hid => {
                                                            const h = hosts.find(x => x.id === hid);
                                                            if (!h) return null;
                                                            return <span key={hid} className="remote-debug-select-tag">
                                                                <i className="bi bi-laptop-fill" style={{marginRight: 3, fontSize: 11}}/>
                                                                {h.name}
                                                                <span style={{fontSize: 10, opacity: 0.6, marginLeft: 3}}>({h.ip_address})</span>
                                                                {h.tags && h.tags.split(',').map((t, i) => (
                                                                    <span key={i} style={{fontSize: 9, padding: '1px 4px', borderRadius: 3, background: 'rgba(245,158,11,0.15)', color: '#d97706', marginLeft: 3}}>{t.trim()}</span>
                                                                ))}
                                                                <i className="bi bi-x remote-debug-select-tag-remove"
                                                                   onMouseDown={(e) => { e.stopPropagation(); updateForm({target_hosts: form.target_hosts.filter(x => x !== hid)}); }}/>
                                                            </span>;
                                                        })}
                                                    </div>
                                                ) : (
                                                    <span className="remote-debug-select-placeholder">选择目标主机...</span>
                                                )}
                                                <i className="bi bi-chevron-down" style={{fontSize: 12, color: 'var(--text-3)', flexShrink: 0, marginLeft: 8}}/>
                                            </div>
                                            {showHostPicker && (
                                                <div className="remote-debug-picker-dropdown">
                                                    <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                                                        <div className="remote-debug-picker-search">
                                                            <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                                            <input type="text" placeholder="搜索主机名称/IP..." value={searchText} onChange={e => setSearchText(e.target.value)} autoFocus/>
                                                        </div>
                                                    </div>
                                                    <div style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border-2)', fontSize: 12}}>
                                                        <label style={{display: 'flex', alignItems: 'center', gap: 4, cursor: 'pointer', color: 'var(--text-2)', whiteSpace: 'nowrap', textTransform: 'none', letterSpacing: 'normal'}}>
                                                            <input type="checkbox" checked={hosts.length > 0 && form.target_hosts.length === hosts.length}
                                                                   onChange={() => { form.target_hosts.length === hosts.length ? updateForm({target_hosts: []}) : updateForm({target_hosts: hosts.map(h => h.id)}); }}/>
                                                            全选
                                                        </label>
                                                    </div>
                                                    <div className="remote-debug-picker-list">
                                                        {hosts.length === 0 ? (
                                                            <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>暂无主机，请先在"主机管理"中添加</div>
                                                        ) : filteredHosts.length === 0 ? (
                                                            <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>无匹配主机</div>
                                                        ) : filteredHosts.map(h => (
                                                            <div key={h.id} className={`remote-debug-picker-item ${form.target_hosts.includes(h.id) ? 'selected' : ''}`}
                                                                 onClick={() => { const s = form.target_hosts.includes(h.id) ? form.target_hosts.filter(x => x !== h.id) : [...form.target_hosts, h.id]; updateForm({target_hosts: s}); }}>
                                                                <input type="checkbox" checked={form.target_hosts.includes(h.id)} onChange={() => {}}/>
                                                                <i className="bi bi-laptop-fill" style={{fontSize: 13, color: 'var(--text-2)'}}/>
                                                                <div style={{flex: 1, minWidth: 0}}>
                                                                    <div style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>{h.name}</div>
                                                                    <div style={{fontSize: 11, color: 'var(--text-3)'}}>{h.ip_address}:{h.port}<span style={{marginLeft: 8}}>{h.username}</span></div>
                                                                </div>
                                                                <div style={{display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap'}}>
                                                                    {h.tags && h.tags.split(',').map((t, i) => (<span key={i} style={{fontSize: 9, padding: '1px 4px', borderRadius: 3, background: 'rgba(245,158,11,0.15)', color: '#d97706'}}>{t.trim()}</span>))}
                                                                    <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, background: 'rgba(107,114,128,0.12)', color: '#6b7280'}}>{h.auth_type === 'password' ? '密码' : '密钥'}</span>
                                                                </div>
                                                            </div>
                                                        ))}
                                                    </div>
                                                </div>
                                            )}
                                            <div className="form-hint" style={{marginTop: 6}}>任务将通过 SSH 在目标主机上执行。</div>
                                        </div>
                                    )}

                                    {form.exec_mode === 'agent' && (
                                        <div ref={agentPickerRef} style={{position: 'relative'}}>
                                            <div className="remote-debug-select-box" onClick={() => { setShowAgentPicker(!showAgentPicker); setAgentSearchText(''); }}>
                                                {form.target_agents.length > 0 ? (
                                                    <div style={{display: 'flex', flexWrap: 'wrap', gap: 4}}>
                                                        {form.target_agents.map(aid => {
                                                            const a = agents.find(x => (x.agent_id || x.id) === aid);
                                                            if (!a) return null;
                                                            const tagOnline = a.status === 'online';
                                                            return <span key={aid} className="remote-debug-select-tag" style={{opacity: tagOnline ? 1 : 0.6}}>
                                                                <i className="bi bi-cpu" style={{marginRight: 3, fontSize: 11}}/>
                                                                {a.hostname || a.agent_id?.slice(0, 8)}
                                                                <span style={{fontSize: 10, opacity: 0.6, marginLeft: 3}}>({a.ip})</span>
                                                                <span style={{fontSize: 10, padding: '1px 5px', borderRadius: 4, marginLeft: 3, background: tagOnline ? 'rgba(34,197,94,0.15)' : 'rgba(107,114,128,0.12)', color: tagOnline ? '#22c55e' : '#6b7280'}}>{tagOnline ? '在线' : '离线'}</span>
                                                                <i className="bi bi-x remote-debug-select-tag-remove"
                                                                   onMouseDown={(e) => { e.stopPropagation(); updateForm({target_agents: form.target_agents.filter(x => x !== aid)}); }}/>
                                                            </span>;
                                                        })}
                                                    </div>
                                                ) : (
                                                    <span className="remote-debug-select-placeholder">选择目标Agent...</span>
                                                )}
                                                <i className="bi bi-chevron-down" style={{fontSize: 12, color: 'var(--text-3)', flexShrink: 0, marginLeft: 8}}/>
                                            </div>
                                            {showAgentPicker && (
                                                <div className="remote-debug-picker-dropdown">
                                                    <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                                                        <div className="remote-debug-picker-search">
                                                            <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                                            <input type="text" placeholder="搜索Agent..." value={agentSearchText} onChange={e => setAgentSearchText(e.target.value)} autoFocus/>
                                                        </div>
                                                    </div>
                                                    <div style={{display: 'flex', alignItems: 'center', gap: 8, padding: '6px 10px', borderBottom: '1px solid var(--border-2)', fontSize: 12}}>
                                                        <label style={{display: 'flex', alignItems: 'center', gap: 4, cursor: 'pointer', color: 'var(--text-2)', whiteSpace: 'nowrap', textTransform: 'none', letterSpacing: 'normal'}}>
                                                            <input type="checkbox" checked={onlineAgents.length > 0 && form.target_agents.length === onlineAgents.length}
                                                                   onChange={() => { form.target_agents.length === onlineAgents.length ? updateForm({target_agents: []}) : updateForm({target_agents: onlineAgents.map(a => a.agent_id || a.id)}); }}/>
                                                            全选
                                                        </label>
                                                    </div>
                                                    <div className="remote-debug-picker-list">
                                                        {agentsLoading ? (
                                                            <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}><i className="bi bi-arrow-repeat spin"/> 加载中...</div>
                                                        ) : filteredAgents.length === 0 ? (
                                                            <div style={{padding: 16, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>无匹配Agent</div>
                                                        ) : filteredAgents.map(a => {
                                                            const aid = a.agent_id || a.id;
                                                            const isOnline = a.status === 'online';
                                                            return (
                                                                <div key={aid} className={`remote-debug-picker-item ${form.target_agents.includes(aid) ? 'selected' : ''}`}
                                                                     style={{opacity: isOnline ? 1 : 0.5, cursor: isOnline ? 'pointer' : 'not-allowed'}}
                                                                     onClick={() => { if (!isOnline) return; const s = form.target_agents.includes(aid) ? form.target_agents.filter(x => x !== aid) : [...form.target_agents, aid]; updateForm({target_agents: s}); }}>
                                                                    <input type="checkbox" checked={form.target_agents.includes(aid)} disabled={!isOnline} onChange={() => {}}/>
                                                                    <i className="bi bi-cpu" style={{fontSize: 13, color: isOnline ? 'var(--text-2)' : 'var(--text-3)'}}/>
                                                                    <div style={{flex: 1, minWidth: 0}}>
                                                                        <div style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>{a.hostname || '未命名'}</div>
                                                                        <div style={{fontSize: 11, color: 'var(--text-3)'}}>{a.ip}<span style={{marginLeft: 8}}>{a.os} {a.os_version}</span></div>
                                                                    </div>
                                                                    <div style={{display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap'}}>
                                                                        <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, background: isOnline ? 'rgba(34,197,94,0.15)' : 'rgba(107,114,128,0.12)', color: isOnline ? '#22c55e' : '#6b7280'}}>{isOnline ? '在线' : '离线'}</span>
                                                                    </div>
                                                                </div>
                                                            );
                                                        })}
                                                    </div>
                                                </div>
                                            )}
                                            <div className="form-hint" style={{marginTop: 6}}>任务将通过 Agent 在目标主机上执行。</div>
                                        </div>
                                    )}
                                </div>
                                <label className="task-switch-row">
                                    <input
                                        type="checkbox"
                                        checked={form.enabled}
                                        onChange={(event) => updateForm({enabled: event.target.checked})}
                                    />
                                    <span>创建后立即启用</span>
                                </label>
                            </div>
                            <div className="modal-footer">
                                <button className="btn" onClick={resetForm}>取消</button>
                                <button className="btn btn-default" onClick={handleSubmit} disabled={submitting}>
                                    <i className="bi bi-pencil-square"></i>
                                    {submitting ? '保存中...' : '保存'}
                                </button>
                            </div>
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
}
