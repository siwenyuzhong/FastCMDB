import React, {useState, useEffect, useRef} from 'react';
import {Navigate, useSearchParams} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import {api as apiModule, getStoredAuthToken} from '../api';
import {API_BASE} from '../constants';
import pythonIcon from '../img/python.png';
import shellIcon from '../img/shell.png';
import windowsIcon from '../img/windows.svg';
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
    if (type === 'python' || type === 'py') return pythonIcon;
    if (type === 'powershell' || type === 'ps1' || type === 'bat' || type === 'cmd') return windowsIcon;
    return shellIcon;
};

const localDatetimeStr = (d = new Date()) => {
    const pad = n => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
};
import NoPermissionPage from '../components/NoPermissionPage';

function getAuthHeaders() {
    const token = getStoredAuthToken();
    return token ? {
        Authorization: `Bearer ${token}`,
        'Content-Type': 'application/json'
    } : {'Content-Type': 'application/json'};
}

const NODE_WIDTH = 200;
const NODE_HEIGHT = 64;

function isUpstreamNode(targetId, candidateId, conns) {
    // BFS backwards from targetId following connections to find all ancestors
    const visited = new Set();
    const queue = [targetId];
    while (queue.length > 0) {
        const current = queue.shift();
        for (const c of conns) {
            if (c.to === current && !visited.has(c.from)) {
                visited.add(c.from);
                queue.push(c.from);
            }
        }
    }
    return visited.has(candidateId);
}

export default function ToolOrchestration() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout: authLogout} = useAuth();

    const [searchParams, setSearchParams] = useSearchParams();
    const editId = searchParams.get('edit');

    const [workflows, setWorkflows] = useState([]);
    const [scripts, setScripts] = useState([]);
    const [loading, setLoading] = useState(true);
    const [showForm, setShowForm] = useState(false);
    const [form, setForm] = useState({name: '', description: ''});
    const [editingWf, setEditingWf] = useState(null);
    const [currentPage, setCurrentPage] = useState(1);
    const [pageSize, setPageSize] = useState(() => {
        const saved = Number(localStorage.getItem('toolOrchestrationPageSize'));
        return [10, 20, 50, 100].includes(saved) ? saved : 10;
    });
    const [searchQuery, setSearchQuery] = useState('');
    const [runningWfIds, setRunningWfIds] = useState(() => new Set());
    const cardPollRefs = useRef({});

    const [nodes, setNodes] = useState([]);
    const [connections, setConnections] = useState([]);
    const [selectedNodeId, setSelectedNodeId] = useState(null);
    const [dragging, setDragging] = useState(null);
    const [connecting, setConnecting] = useState(null);
    const [showBindModal, setShowBindModal] = useState(false);
    const [bindNodeId, setBindNodeId] = useState(null);
    const [bindNodeName, setBindNodeName] = useState('');
    const [bindScriptId, setBindScriptId] = useState('');
    const [bindEnv, setBindEnv] = useState({});
    const [showConditionModal, setShowConditionModal] = useState(false);
    const [conditionNodeId, setConditionNodeId] = useState(null);
    const [conditionExpr, setConditionExpr] = useState('');
    const [conditionSourceNode, setConditionSourceNode] = useState('');
    const [conditionField, setConditionField] = useState('');
    const [conditionOperator, setConditionOperator] = useState('>');
    const [conditionCompareValue, setConditionCompareValue] = useState('');
    const [conditionDirect, setConditionDirect] = useState(false);
    const [showScriptDropdown, setShowScriptDropdown] = useState(false);
    const [showRefPopup, setShowRefPopup] = useState(false);
    const [refParamId, setRefParamId] = useState(null);
    const [scale, setScale] = useState(1);
    const [saved, setSaved] = useState(false);
    const [conditionTrueTarget, setConditionTrueTarget] = useState('');
    const [conditionFalseTarget, setConditionFalseTarget] = useState('');
    const [showTimerModal, setShowTimerModal] = useState(false);
    const [timerNodeId, setTimerNodeId] = useState(null);
    const [timerTargetTime, setTimerTargetTime] = useState('');
    const [timerMode, setTimerMode] = useState('datetime');
    const [timerDuration, setTimerDuration] = useState('5');
    const [showExecHistory, setShowExecHistory] = useState(false);
    const [executions, setExecutions] = useState([]);
    const [executing, setExecuting] = useState(false);
    const [showMissingParams, setShowMissingParams] = useState(false);
    const [missingParams, setMissingParams] = useState([]);
    const [nodeStatuses, setNodeStatuses] = useState({});
    const [nodeBranches, setNodeBranches] = useState({});
    const [nodeLogs, setNodeLogs] = useState({});
    const [currentExecId, setCurrentExecId] = useState(null);
    const [viewingExecId, setViewingExecId] = useState(null);
    const [noPermission, setNoPermission] = useState(null);
    const [showLoopModal, setShowLoopModal] = useState(false);
    const [loopNodeId, setLoopNodeId] = useState(null);
    const [loopCount, setLoopCount] = useState(3);
    const [loopTarget, setLoopTarget] = useState('');
    const [loopBackTo, setLoopBackTo] = useState('');

    const canvasRef = useRef(null);
    const pollRef = useRef(null);
    const timerSnapshotRef = useRef(null);
    const [panOffset, setPanOffset] = useState({x: 0, y: 0});
    const panStart = useRef(null);

    useEffect(() => {
        loadData();
    }, []);

    async function loadData() {
        setLoading(true);
        let denied = false;
        try {
            const [wfs, scrs] = await Promise.all([
                apiModule.listOrchWorkflows().catch(err => {
                    if (err?.message?.includes('无权限')) { denied = true; setNoPermission(true); return []; }
                    return [];
                }),
                apiModule.listScripts().catch(() => []),
            ]);
            if (!denied) setNoPermission(false);
            setWorkflows(wfs);
            setScripts(scrs);
        } catch {
        }
        setLoading(false);
    }

    useEffect(() => {
        if (editId && workflows.length > 0) {
            const wf = workflows.find(w => w.id === editId);
            if (wf) {
                (async () => {
                    await openEditor(wf);
                })();
            }
        }
    }, [editId, workflows]);

    useEffect(() => {
        function handleClickOutside() { setShowScriptDropdown(false); setShowRefPopup(false); }
        document.addEventListener('click', handleClickOutside);
        return () => document.removeEventListener('click', handleClickOutside);
    }, []);

    useEffect(() => {
        return () => {
            Object.values(cardPollRefs.current).forEach(t => t && clearInterval(t));
            cardPollRefs.current = {};
        };
    }, []);

    useEffect(() => {
        if (!editingWf?.id) return;
        localStorage.setItem('orch_view_' + editingWf.id, JSON.stringify({pan: panOffset, scale}));
    }, [panOffset, scale]);

    async function openEditor(wf) {
        const fresh = await apiModule.getOrchWorkflow(wf.id).catch(() => wf);
        const data = fresh || wf;
        setEditingWf(data);
        setForm({name: data.name, description: data.description});
        try {
            const raw = data.nodes || '[]';
            setNodes(typeof raw === 'string' ? JSON.parse(raw) : raw);
        } catch {
            setNodes([]);
        }
        try {
            const raw = data.connections || '[]';
            setConnections(typeof raw === 'string' ? JSON.parse(raw) : raw);
        } catch {
            setConnections([]);
        }
        setShowForm(true);

        // Restore canvas view state from localStorage
        const saved = localStorage.getItem('orch_view_' + data.id);
        if (saved) {
            try {
                const vs = JSON.parse(saved);
                setPanOffset(vs.pan || {x: 0, y: 0});
                setScale(vs.scale || 1);
            } catch {}
        } else {
            setPanOffset({x: 0, y: 0});
            setScale(1);
        }

        // Resume monitoring if there's a running execution
        fetch(API_BASE + `/orchestration/workflows/${data.id}/executions`, {headers: getAuthHeaders()}).then(r => r.ok ? r.json() : null).then(res => {
            const items = res?.items || [];
            const running = items.find(e => e.status === 'running');
            if (running) {
                setCurrentExecId(running.id);
                setExecuting(true);
                setNodeStatuses(JSON.parse(running.node_states || '{}'));
                setNodeLogs(JSON.parse(running.node_logs || '{}'));
                setNodeBranches(JSON.parse(running.node_branches || '{}'));
                pollExecution(running.id);
            }
        });
    }

    function closeEditor() {
        setShowForm(false);
        setEditingWf(null);
        setNodes([]);
        setConnections([]);
        setSelectedNodeId(null);
        setShowBindModal(false);
        setBindNodeName('');
        setShowConditionModal(false);
        setConditionNodeId(null);
        setShowTimerModal(false);
        setTimerNodeId(null);
        timerSnapshotRef.current = null;
        setShowExecHistory(false);
        setExecutions([]);
        setNodeStatuses({});
        setNodeLogs({});
        setCurrentExecId(null);
        setViewingExecId(null);
        if (pollRef.current) clearInterval(pollRef.current);
        setSearchParams({}, {replace: true});
    }

    function initDefaultNodes() {
        return [
            {id: 'start', type: 'start', x: 60, y: 200, data: {label: '开始'}},
            {id: 'end', type: 'end', x: 620, y: 200, data: {label: '结束'}},
        ];
    }

    function validateConnections() {
        if (connecting) {
            alert('请先完成连线操作，或取消当前连线');
            return false;
        }
        const nodeIds = new Set(nodes.map(n => n.id));
        for (const conn of connections) {
            if (!nodeIds.has(conn.from) || !nodeIds.has(conn.to)) {
                alert('存在无效连线，请检查后重试');
                return false;
            }
        }
        if (connections.length === 0) {
            alert('流程未闭合：请连接开始节点与结束节点');
            return false;
        }
        const hasStartOut = connections.some(c => c.from === 'start');
        const hasEndIn = connections.some(c => c.to === 'end');
        if (!hasStartOut || !hasEndIn) {
            alert('流程未闭合：开始节点和结束节点必须接入流程');
            return false;
        }
        // Check every node can reach end
        const childMap = {};
        for (const conn of connections) {
            if (!childMap[conn.from]) childMap[conn.from] = [];
            childMap[conn.from].push(conn.to);
        }
        const canReachEnd = (startId) => {
            const visited = new Set();
            const queue = [startId];
            while (queue.length > 0) {
                const cur = queue.shift();
                if (cur === 'end') return true;
                if (visited.has(cur)) continue;
                visited.add(cur);
                for (const next of (childMap[cur] || [])) {
                    queue.push(next);
                }
            }
            return false;
        };
        const unreachable = [];
        for (const n of nodes) {
            if (n.id === 'start' || n.id === 'end') continue;
            if (!canReachEnd(n.id)) {
                unreachable.push(n.data?.label || n.id);
            }
        }
        if (unreachable.length > 0) {
            alert('以下节点未连接到结束节点，无法保存：\n' + unreachable.join('\n'));
            return false;
        }
        return true;
    }

    async function handleCreate() {
        if (!validateConnections()) return;
        const body = {
            name: form.name || '未命名流程',
            description: form.description,
            nodes: JSON.stringify(nodes),
            connections: JSON.stringify(connections),
            created_by: user?.username || ''
        };
        const res = await fetch(API_BASE + '/orchestration/workflows', {
            method: 'POST',
            headers: getAuthHeaders(),
            body: JSON.stringify(body)
        });
        if (!res.ok) return alert('创建失败');
        const created = await res.json();
        setSaved(true);
        setTimeout(() => setSaved(false), 1000);
        await loadData();
        setSearchParams({edit: created.id}, {replace: true});
        setEditingWf(created);
    }

    async function handleSave() {
        if (!editingWf) return;
        if (!validateConnections()) return;
        const body = {
            name: form.name || '未命名流程',
            description: form.description,
            nodes: JSON.stringify(nodes),
            connections: JSON.stringify(connections)
        };
        const res = await fetch(API_BASE + `/orchestration/workflows/${editingWf.id}`, {
            method: 'PUT',
            headers: getAuthHeaders(),
            body: JSON.stringify(body)
        });
        if (!res.ok) return alert('保存失败');
        const updated = await res.json();
        setSaved(true);
        setTimeout(() => setSaved(false), 1000);
        await loadData();
        setEditingWf(updated);
    }

    async function handleDelete(id) {
        if (!window.confirm('确定删除该编排？')) return;
        await fetch(API_BASE + `/orchestration/workflows/${id}`, {method: 'DELETE', headers: getAuthHeaders()});
        if (editingWf?.id === id) closeEditor();
        await loadData();
    }

    async function handleRunFromCard(wf) {
        if (runningWfIds.has(wf.id)) return;
        // 与编辑页执行保持一致：有必填参数未填写时，先提示补全，避免直接失败。
        let wfNodes = [];
        try { wfNodes = JSON.parse(wf.nodes || '[]'); } catch {}
        const missing = validateParamsForNodes(wfNodes);
        if (missing.length > 0) {
            // 直接打开编辑器并弹出补参框（避免 openEditor 内部重置 showMissingParams 造成不弹出）
            setEditingWf(wf);
            setForm({name: wf.name || '', description: wf.description || ''});
            setNodes(wfNodes);
            try { setConnections(JSON.parse(wf.connections || '[]')); } catch { setConnections([]); }
            setSearchParams({edit: wf.id}, {replace: true});
            setSelectedNodeId(null);
            setNodeStatuses({});
            setNodeLogs({});
            setNodeBranches({});
            setViewingExecId(null);
            setShowExecHistory(false);
            loadExecutions(wf.id);
            setMissingParams(missing);
            setShowMissingParams(true);
            return;
        }
        if (!window.confirm(`确定立即执行「${wf.name}」？`)) return;
        try {
            const res = await fetch(API_BASE + `/orchestration/workflows/${wf.id}/executions`, {
                method: 'POST',
                headers: getAuthHeaders(),
            });
            if (!res.ok) {
                const err = await res.json().catch(() => ({}));
                alert('执行失败: ' + (err.error || res.statusText));
                return;
            }
            const exec = await res.json();
            setRunningWfIds(prev => { const n = new Set(prev); n.add(wf.id); return n; });
            const markDone = () => {
                if (cardPollRefs.current[wf.id]) { clearInterval(cardPollRefs.current[wf.id]); delete cardPollRefs.current[wf.id]; }
                setRunningWfIds(prev => { const n = new Set(prev); n.delete(wf.id); return n; });
            };
            cardPollRefs.current[wf.id] = setInterval(async () => {
                try {
                    const r = await fetch(API_BASE + `/orchestration/executions/${exec.id}`, {headers: getAuthHeaders()});
                    if (!r.ok) { markDone(); return; }
                    const e = await r.json();
                    if (e.status !== 'running') markDone();
                } catch { markDone(); }
            }, 1000);
        } catch (e) {
            alert('执行失败: ' + e.message);
        }
    }

    function handleCanvasDrop(e) {
        e.preventDefault();
        const rect = canvasRef.current.getBoundingClientRect();
        const x = e.clientX - rect.left - panOffset.x;
        const y = e.clientY - rect.top - panOffset.y;
        const id = 'node_' + Date.now();
        const nodeType = e.dataTransfer.getData('nodeType') || 'task';
        const label = nodeType === 'condition' ? '条件判断' : nodeType === 'timer' ? '定时器' : nodeType === 'parallel' ? '并行网关' : nodeType === 'loop' ? '循环节点' : '工具节点';
        const newNode = {id, type: nodeType, x, y, data: {label, scriptId: '', env: {}}};
        setNodes(prev => [...prev, newNode]);
    }

    function handleCanvasDragOver(e) {
        e.preventDefault();
    }

    function handleNodeMouseDown(e, nodeId) {
        if (e.button !== 0) return;
        const startX = e.clientX;
        const startY = e.clientY;
        const node = nodes.find(n => n.id === nodeId);
        if (!node) return;
        const origX = node.x;
        const origY = node.y;

        function onMove(ev) {
            const dx = ev.clientX - startX;
            const dy = ev.clientY - startY;
            setNodes(prev => prev.map(n => n.id === nodeId ? {...n, x: origX + dx, y: origY + dy} : n));
        }

        function onUp() {
            document.removeEventListener('mousemove', onMove);
            document.removeEventListener('mouseup', onUp);
        }

        document.addEventListener('mousemove', onMove);
        document.addEventListener('mouseup', onUp);
    }

    function handlePortMouseDown(e, nodeId, portType) {
        e.stopPropagation();
        if (portType !== 'output') return;
        const fromId = nodeId;
        setConnecting({from: nodeId, startX: e.clientX, startY: e.clientY});

        function onMove(ev) {
            setConnecting(prev => prev ? {...prev, currentX: ev.clientX, currentY: ev.clientY} : null);
        }

        function onUp(ev) {
            document.removeEventListener('mousemove', onMove);
            document.removeEventListener('mouseup', onUp);
            const el = document.elementFromPoint(ev.clientX, ev.clientY);
            const portEl = el?.closest?.('[data-port-id]') || el;
            const portId = portEl?.getAttribute?.('data-port-id');
            if (portId && portId.startsWith('input_')) {
                const targetId = portId.replace('input_', '');
                if (targetId !== fromId) {
                    setConnections(prev => [...prev.filter(c => !(c.from === fromId && c.to === targetId)), {
                        from: fromId,
                        to: targetId
                    }]);
                }
            }
            setConnecting(null);
        }

        document.addEventListener('mousemove', onMove);
        document.addEventListener('mouseup', onUp);
    }

    function handleNodeClick(e, nodeId) {
        e.stopPropagation();
        setSelectedNodeId(nodeId);
    }

    function handleNodeDoubleClick(nodeId) {
        const node = nodes.find(n => n.id === nodeId);
        if (node?.type === 'task') {
            setBindNodeId(nodeId);
            setBindNodeName(node.data?.scriptId ? (node.data?.label || '工具节点') : '');
            setBindScriptId(node.data?.scriptId || '');
            setBindEnv(node.data?.env || {});
            setShowBindModal(true);
        } else if (node?.type === 'condition') {
            setConditionNodeId(nodeId);
            setConditionExpr(node.data?.condition || '');
            setConditionSourceNode(node.data?.conditionSourceNode || '');
            setConditionField(node.data?.conditionField || '');
            setConditionOperator(node.data?.conditionOperator || '>');
            setConditionCompareValue(node.data?.conditionCompareValue || '');
            setConditionDirect(node.data?.conditionDirect || false);
            setConditionTrueTarget(node.data?.trueTarget || '');
            setConditionFalseTarget(node.data?.falseTarget || '');
            setShowConditionModal(true);
        } else if (node?.type === 'timer') {
            const initMode = node.data?.timerMode || 'datetime';
            const initTime = node.data?.targetTime || localDatetimeStr(new Date(Date.now() + 60 * 1000));
            const initDuration = node.data?.duration != null ? String(node.data.duration) : '5';
            timerSnapshotRef.current = {nodeId, timerMode: initMode, targetTime: initTime, duration: initDuration, origData: node.data};
            setTimerNodeId(nodeId);
            setTimerMode(initMode);
            setTimerTargetTime(initTime);
            setTimerDuration(initDuration);
            setShowTimerModal(true);
        } else if (node?.type === 'loop') {
            setLoopNodeId(nodeId);
            setLoopCount(node.data?.loopCount || 3);
            setLoopTarget(node.data?.loopTarget || '');
            setLoopBackTo(node.data?.loopBackTo || '');
            setShowLoopModal(true);
        }
    }

    function handleCanvasClick() {
        setSelectedNodeId(null);
    }

    function handleCanvasMouseDown(e) {
        if (e.target.closest('.flow-node') || e.target.closest('.flow-svg')) return;
        panStart.current = {x: e.clientX - panOffset.x, y: e.clientY - panOffset.y};
        function onMove(ev) {
            setPanOffset({x: ev.clientX - panStart.current.x, y: ev.clientY - panStart.current.y});
        }
        function onUp() {
            document.removeEventListener('mousemove', onMove);
            document.removeEventListener('mouseup', onUp);
            panStart.current = null;
        }
        document.addEventListener('mousemove', onMove);
        document.addEventListener('mouseup', onUp);
    }

    function handleBindSave() {
        setNodes(prev => prev.map(n => {
            if (n.id !== bindNodeId) return n;
            const script = scripts.find(s => s.id === bindScriptId);
            return {...n, data: {label: bindNodeName || script?.name || '工具节点', scriptId: bindScriptId, env: bindEnv}};
        }));
        setShowBindModal(false);
        setBindNodeId(null);
    }

    function handleConditionSave() {
        const expr = conditionDirect
            ? `{{${conditionSourceNode}}}`
            : `{{${conditionSourceNode}${conditionField ? '.' + conditionField : ''}}} ${conditionOperator} ${conditionCompareValue}`;
        setConditionExpr(expr);
        setNodes(prev => prev.map(n => {
            if (n.id !== conditionNodeId) return n;
            const trueNode = prev.find(x => x.id === conditionTrueTarget);
            const falseNode = prev.find(x => x.id === conditionFalseTarget);
            return {...n, data: {
                label: '条件判断',
                condition: expr,
                conditionSourceNode,
                conditionField,
                conditionOperator,
                conditionCompareValue,
                conditionDirect,
                trueTarget: conditionTrueTarget,
                falseTarget: conditionFalseTarget,
                trueLabel: trueNode?.data?.label || trueNode?.id || '',
                falseLabel: falseNode?.data?.label || falseNode?.id || ''
            }};
        }));
        setShowConditionModal(false);
        setConditionNodeId(null);
    }

    useEffect(() => {
        if (!showTimerModal || !timerNodeId) return;
        // datetime 模式下 targetTime 不允许为空，兜底填当前时间+1min（用户没主动输入也能跑）
        const effectiveTime = timerMode === 'datetime' && !timerTargetTime
            ? localDatetimeStr(new Date(Date.now() + 60 * 1000))
            : timerTargetTime;
        if (timerMode === 'datetime' && !timerTargetTime) {
            setTimerTargetTime(effectiveTime);
        }
        setNodes(prev => prev.map(n => {
            if (n.id !== timerNodeId) return n;
            return {...n, data: {...n.data, label: n.data?.label || '定时器', timerMode, targetTime: effectiveTime, duration: Number(timerDuration) || 5}};
        }));
    }, [showTimerModal, timerNodeId, timerMode, timerTargetTime, timerDuration]);

    function handleTimerSave() {
        // 实时同步 useEffect 已经把 timerMode/targetTime/duration 写入节点，这里只需关闭弹窗
        setShowTimerModal(false);
        setTimerNodeId(null);
        timerSnapshotRef.current = null;
    }

    function handleTimerCancel() {
        const snap = timerSnapshotRef.current;
        const nid = timerNodeId;
        if (snap && nid) {
            setNodes(prev => prev.map(n => {
                if (n.id !== nid) return n;
                return {...n, data: snap.origData};
            }));
        }
        setShowTimerModal(false);
        setTimerNodeId(null);
        timerSnapshotRef.current = null;
    }

    function handleLoopSave() {
        setNodes(prev => prev.map(n => {
            if (n.id !== loopNodeId) return n;
            return {...n, data: {...n.data, label: n.data?.label || '循环节点', loopCount, loopTarget, loopBackTo}};
        }));
        if (loopBackTo && loopNodeId) {
            const existing = connections.find(c => c.from === loopNodeId && c.to === loopBackTo);
            if (!existing) {
                setConnections(prev => [...prev, {from: loopNodeId, to: loopBackTo}]);
            }
        }
        setShowLoopModal(false);
        setLoopNodeId(null);
    }

    function handleDeleteNode(nodeId) {
        if (nodeId === 'start' || nodeId === 'end') return;
        setNodes(prev => prev.filter(n => n.id !== nodeId));
        setConnections(prev => prev.filter(c => c.from !== nodeId && c.to !== nodeId));
        if (selectedNodeId === nodeId) setSelectedNodeId(null);
    }

    function validateParamsForNodes(targetNodes) {
        const missing = [];
        for (const n of (targetNodes || [])) {
            if (n.type !== 'task' || !n.data?.scriptId) continue;
            const script = scripts.find(s => s.id === n.data.scriptId);
            if (!script) continue;
            let params = [];
            try { params = JSON.parse(script.input_params || '[]'); } catch {}
            // 预计算每个参数的 pKey（与绑定弹窗一致），用于识别空/重复 id 的歧义键。
            const keys = params.map((p, idx) => p.id || p.name || `__idx_${idx}`);
            const env = n.data?.env || {};
            params.forEach((p, idx) => {
                if (p.password_id) return; // 密码由服务端注入，不在此填写
                const pKey = keys[idx];
                let val = env[pKey];
                // 向后兼容旧数据：仅在键不歧义时回退到 id/name（避免空 id '' 误命中导致漏提示）
                if (val === undefined) {
                    const ambiguousId = !p.id || keys.filter(k => k === p.id).length > 1;
                    const ambiguousName = !p.name || keys.filter(k => k === p.name).length > 1;
                    if (!ambiguousId && env[p.id] !== undefined) val = env[p.id];
                    else if (!ambiguousName && env[p.name] !== undefined) val = env[p.name];
                    else val = '';
                }
                const strVal = String(val ?? '');
                missing.push({
                    nodeId: n.id,
                    nodeLabel: n.data.label || n.id,
                    scriptName: script.name,
                    paramId: pKey, // 写回时使用与绑定弹窗一致的键
                    paramName: p.name || p.id || `参数${idx + 1}`,
                    required: !!p.required,
                    currentValue: strVal,
                });
            });
        }
        return missing;
    }

    function validateParams() {
        return validateParamsForNodes(nodes);
    }

    async function saveAndExecute(nodeOverrides) {
        const finalNodes = nodeOverrides || nodes;
        if (!editingWf) return;
        await fetch(API_BASE + `/orchestration/workflows/${editingWf.id}`, {
            method: 'PUT',
            headers: getAuthHeaders(),
            body: JSON.stringify({
                name: form.name || '未命名流程',
                description: form.description,
                nodes: JSON.stringify(finalNodes),
                connections: JSON.stringify(connections)
            })
        });
        setExecuting(true);
        setNodeStatuses({});
        setNodeLogs({});
        setNodeBranches({});
        setViewingExecId(null);
        setShowExecHistory(true);
        const res = await fetch(API_BASE + `/orchestration/workflows/${editingWf.id}/executions`, {
            method: 'POST',
            headers: getAuthHeaders()
        });
        if (!res.ok) {
            alert('执行失败');
            setExecuting(false);
            return;
        }
        const exec = await res.json();
        setCurrentExecId(exec.id);
        setNodeStatuses(JSON.parse(exec.node_states || '{}'));
        setNodeLogs(JSON.parse(exec.node_logs || '{}'));
        setNodeBranches(JSON.parse(exec.node_branches || '{}'));
        pollExecution(exec.id);
    }

    async function handleExecute() {
        if (!editingWf) return;
        if (!confirm('确定运行此流程？')) return;
        const missing = validateParams();
        if (missing.length > 0) {
            setMissingParams(missing);
            setShowMissingParams(true);
            return;
        }
        saveAndExecute();
    }

    function pollExecution(execId) {
        if (pollRef.current) clearInterval(pollRef.current);
        pollRef.current = setInterval(async () => {
            try {
                const res = await fetch(API_BASE + `/orchestration/executions/${execId}`, {headers: getAuthHeaders()});
                if (!res.ok) {
                    clearInterval(pollRef.current);
                    setExecuting(false);
                    return;
                }
                const exec = await res.json();
                try {
                    exec.node_states && setNodeStatuses(JSON.parse(exec.node_states));
                } catch(e) { /* ignore parse error */ }
                try {
                    exec.node_logs && setNodeLogs(JSON.parse(exec.node_logs));
                } catch(e) { /* ignore parse error */ }
                try {
                    exec.node_branches && setNodeBranches(JSON.parse(exec.node_branches));
                } catch(e) { /* ignore parse error */ }
                if (exec.status !== 'running') {
                    clearInterval(pollRef.current);
                    setExecuting(false);
                    loadExecutions();
                }
            } catch(e) {
                // network error, retry on next interval
            }
        }, 500);
    }

    async function cancelExecution(execId) {
        if (!confirm('确定取消此执行？')) return;
        const res = await fetch(API_BASE + `/orchestration/executions/${execId}/cancel`, {
            method: 'POST',
            headers: getAuthHeaders()
        });
        if (!res.ok) return alert('取消失败');
        await loadExecutions();
        if (currentExecId === execId) {
            if (pollRef.current) clearInterval(pollRef.current);
            setExecuting(false);
            setCurrentExecId(null);
            setNodeStatuses({});
            setNodeLogs({});
        }
    }

    function viewExecution(exec) {
        if (pollRef.current) clearInterval(pollRef.current);
        setViewingExecId(exec.id);
        setCurrentExecId(null);
        setExecuting(false);
        setNodeStatuses(JSON.parse(exec.node_states || '{}'));
        setNodeLogs(JSON.parse(exec.node_logs || '{}'));
        setNodeBranches(JSON.parse(exec.node_branches || '{}'));
    }

    async function loadExecutions() {
        if (!editingWf) return;
        const res = await fetch(API_BASE + `/orchestration/workflows/${editingWf.id}/executions`, {headers: getAuthHeaders()});
        if (!res.ok) return;
        const data = await res.json();
        setExecutions(data.items || []);
    }

    useEffect(() => {
        if (showExecHistory && editingWf) loadExecutions();
    }, [showExecHistory, editingWf]);

    function formatDuration(start, end) {
        const ms = new Date(end) - new Date(start);
        if (ms < 1000) return ms + 'ms';
        if (ms < 60000) return (ms / 1000).toFixed(1) + 's';
        return Math.floor(ms / 60000) + 'm ' + Math.floor((ms % 60000) / 1000) + 's';
    }

    function getNodeColor(type, status) {
        if (status === 'running') return '#eab308';
        if (status === 'success') return '#22c55e';
        if (status === 'error') return '#ef4444';
        if (status === 'cancelled') return '#6b7280';
        if (type === 'start') return '#22c55e';
        if (type === 'end') return '#ef4444';
        if (type === 'condition') return '#a855f7';
        if (type === 'timer') return '#f59e0b';
        if (type === 'parallel') return '#06b6d4';
        if (type === 'loop') return '#4ade80';
        return '#3b82f6';
    }

    const selectedNode = nodes.find(n => n.id === selectedNodeId);
    const selectedScript = scripts.find(s => s.id === selectedNode?.data?.scriptId);
    const filteredWorkflows = workflows.filter(wf => 
        !searchQuery || 
        wf.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
        (wf.description && wf.description.toLowerCase().includes(searchQuery.toLowerCase()))
    );
    const totalPages = Math.max(1, Math.ceil(filteredWorkflows.length / pageSize));
    const paginatedWorkflows = filteredWorkflows.slice((currentPage - 1) * pageSize, currentPage * pageSize);

    if (!user) return <Navigate to="/login" replace/>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="工具编排"
                    subtitle="工具库编排"
                    brandIcon="bi bi-diagram-3"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={authLogout}
                />
                <div className="app-content wrap-flat script-list-page">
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
                title="工具编排"
                subtitle="管理API工具"
                brandIcon="bi bi-tools"
                message="您没有访问工具编排的权限，请联系管理员"
                returnPath="/chat"
                theme={theme}
                onToggleTheme={() => toggleTheme()}
                username={user?.username}
                onLogout={authLogout}
            />
        );
    }
    return (
        <div className="app-shell">
            <AppSidebar title="工具编排" subtitle="工具库编排" brandIcon="bi bi-diagram-3"
                        username={user?.username} onLogout={authLogout}
                        theme={theme} onToggleTheme={() => toggleTheme()}/>
            <div className="app-content wrap-flat script-list-page"
                 style={{overflow: 'hidden', display: 'flex', flexDirection: 'column'}}>
                {!showForm ? (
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
                            <div className="script-filters">
                                <div className="form-group" style={{margin: 0, display: 'inline-flex', flexDirection: 'row', alignItems: 'center', position: 'relative'}}>
                                    <i className="bi bi-search" style={{position: 'absolute', left: 12, color: 'var(--text-2)', fontSize: 13, pointerEvents: 'none', zIndex: 1}}/>
                                    <input
                                        type="text"
                                        placeholder="搜索编排..."
                                        value={searchQuery}
                                        onChange={(e) => {setSearchQuery(e.target.value); setCurrentPage(1);}}
                                        style={{width: 200, paddingLeft: 30}}
                                    />
                                </div>
                                <button className="btn btn-default" onClick={() => {
                                    setForm({name: '', description: ''});
                                    setEditingWf(null);
                                    setShowForm(true);
                                    setNodes(initDefaultNodes());
                                    setConnections([]);
                                }}>
                                    <i className="bi bi-plus-circle"/> 新建编排
                                </button>
                            </div>
                        </div>
                        <div className="script-scroll-content">
                            {filteredWorkflows.length === 0 ? (
                                <div className="empty-state">
                                    <div className="empty-icon"><i className="bi bi-diagram-3"></i></div>
                                    <h3>{searchQuery ? '未找到匹配的编排' : '暂无编排流程'}</h3>
                                    <p>{searchQuery ? '尝试使用其他关键词搜索' : '点击上方按钮创建第一个编排'}</p>
                                </div>
                            ) : (
                                <div style={{padding: '0 0 20px'}}>
                                    <div className="inspection-card-grid">
                                        {paginatedWorkflows.map((wf, index) => (
                                            <div key={wf.id} className="inspection-card"
                                                 style={{cursor: 'pointer', animationDelay: `${0.04 * index}s`}}
                                                 onClick={() => setSearchParams({edit: wf.id}, {replace: true})}>
                                                <div className="inspection-card-header">
                                                    <div className="inspection-card-icon">
                                                        <i className="bi bi-diagram-3"/>
                                                    </div>
                                                    <div className="inspection-card-info">
                                                        <div className="inspection-card-name">{wf.name}</div>
                                                    </div>
                                                </div>
                                                <div className="inspection-card-body">
                                                    <div className="inspection-card-detail orch-desc" style={{
                                                        overflow: 'hidden',
                                                        display: '-webkit-box',
                                                        WebkitLineClamp: 2,
                                                        WebkitBoxOrient: 'vertical',
                                                        lineHeight: 1.5,
                                                        height: '3em',
                                                    }}>
                                                        {wf.description || <span className="orch-desc-empty">暂无描述 · 可在编排页顶部补充</span>}
                                                    </div>
                                                    <div className="inspection-card-detail" style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                        {wf.created_by && <><i className="bi bi-person" style={{marginRight: 4}}/>{wf.created_by}<span style={{marginLeft: 12}}/></>}
                                                        <i className="bi bi-clock" style={{marginRight: 4}}/>{new Date(wf.updated_at || wf.created_at).toLocaleString('zh-CN')}
                                                    </div>
                                                </div>
                                                <div className="inspection-card-actions" onClick={e => e.stopPropagation()}>
                                                    <button className="btn" onClick={() => handleRunFromCard(wf)} title="立即执行"
                                                        disabled={runningWfIds.has(wf.id)}
                                                        style={{fontSize: 12, padding: '4px 8px', background: 'transparent', gap: 2, color: runningWfIds.has(wf.id) ? 'rgb(217, 119, 6)' : 'var(--text)', opacity: runningWfIds.has(wf.id) ? 1 : undefined}}>
                                                        {runningWfIds.has(wf.id)
                                                            ? <><i className="bi bi-arrow-repeat spin"/>执行中</>
                                                            : <><i className="bi bi-play-fill" style={{color: 'rgb(34, 197, 94)'}}/>执行</>}
                                                    </button>
                                                    <button className="btn" onClick={() => setSearchParams({edit: wf.id}, {replace: true})}
                                                        style={{fontSize: 12, padding: '4px 8px', background: 'transparent'}}>
                                                        <i className="bi bi-pencil"/> 编辑
                                                    </button>
                                                    <button className="btn" onClick={() => handleDelete(wf.id)}
                                                        style={{fontSize: 12, padding: '4px 8px', background: 'transparent', color: '#ef4444'}}>
                                                        <i className="bi bi-trash-fill"/> 删除
                                                    </button>
                                                </div>
                                            </div>
                                        ))}
                                    </div>
                                </div>
                            )}
                        </div>
                        {filteredWorkflows.length > 0 && (
                            <div className="pagination workflow-fixed-pagination">
                                <span className="pagination-info">共 {filteredWorkflows.length} 条，第 {currentPage}/{totalPages} 页</span>
                                <select className="pagination-size-select"
                                        value={pageSize}
                                        onChange={(e) => { const v = Number(e.target.value); setPageSize(v); localStorage.setItem('toolOrchestrationPageSize', String(v)); setCurrentPage(1); }}>
                                    <option value={10}>10 条</option>
                                    <option value={20}>20 条</option>
                                    <option value={50}>50 条</option>
                                    <option value={100}>100 条</option>
                                </select>
                                <div>
                                    <button className="btn-sm" disabled={currentPage <= 1}
                                            onClick={() => setCurrentPage(p => p - 1)}>上一页</button>
                                    <button className="btn-sm" style={{marginLeft: 8}} disabled={currentPage >= totalPages}
                                            onClick={() => setCurrentPage(p => p + 1)}>下一页</button>
                                </div>
                            </div>
                        )}
                    </div>
                ) : (
                    <div className="flow-editor">
                        {/* Topbar */}
                        <header className="flow-topbar">
                            <div className="ft-left">
                                <h1>
                                    <span style={{color:'var(--text-3)',fontWeight:400,fontSize:12,marginLeft:4}}>工具编排</span>
                                </h1>
                                <span className="ft-divider"/>
                                <input
                                    className="ft-name-input"
                                    type="text"
                                    value={form.name}
                                    onChange={e => setForm({...form, name: e.target.value})}
                                    placeholder="流程名称"
                                    maxLength={100}
                                />
                                <label className="ft-desc-field" title="流程描述会展示在编排列表卡片上，也可用于搜索">
                                    <i className="bi bi-text-left"/>
                                    <input
                                        type="text"
                                        value={form.description || ''}
                                        onChange={e => setForm({...form, description: e.target.value})}
                                        placeholder="添加流程描述"
                                        maxLength={500}
                                    />
                                </label>
                            </div>
                            <div className="ft-right">
                                {editingWf && (
                                    <>
                                        <button className="btn" onClick={handleExecute} disabled={executing} style={executing ? {color: 'rgb(217, 119, 6)', opacity: 1} : {color: 'var(--text)'}}>
                                            <i className={`bi ${executing ? 'bi-arrow-repeat spin' : 'bi-play-fill'}`} style={{color: executing ? 'rgb(217, 119, 6)' : 'rgb(34, 197, 94)'}}/> {executing ? '运行中' : '运行流程'}
                                        </button>
                                        <button className="btn" onClick={() => setShowExecHistory(!showExecHistory)}><i className="bi bi-clock-history"/> 记录</button>
                                    </>
                                )}
                                <button className="btn" onClick={editingWf ? handleSave : handleCreate}><i className="bi bi-check-lg"/>{saved ? '已保存' : (editingWf ? '保存' : '创建')}</button>
                                <button className="btn" onClick={closeEditor}>返回</button>
                            </div>
                        </header>
                        {/* Sidebar */}
                        <aside className="flow-sidebar">
                            <div className="fs-title">流程控制</div>
                            {[
                                {type:'task', label:'工具节点', icon:'bi-tools', desc:'绑定工具库脚本'},
                                {type:'condition', label:'条件判断', icon:'bi-diagram-3', desc:'分支条件判断'},
                                {type:'timer', label:'定时器', icon:'bi-clock-history', desc:'等待指定时间后继续'},
                                {type:'parallel', label:'并行网关', icon:'bi-shuffle', desc:'并行执行多个分支'},
                                {type:'loop', label:'循环节点', icon:'bi-arrow-repeat', desc:'循环执行指定次数'}
                            ].map(item => (
                                <div key={item.type} className={`flow-template${item.type === 'condition' ? ' condition-card' : item.type === 'task' ? ' task-card' : item.type === 'timer' ? ' timer-card' : item.type === 'parallel' ? ' parallel-card' : item.type === 'loop' ? ' loop-card' : ''}`} draggable
                                    onDragStart={e => e.dataTransfer.setData('nodeType', item.type)}>
                                    <div className={`ft-icon ${item.type}`}><i className={`bi ${item.icon}`}/></div>
                                    <div className="ft-content">
                                        <div className="ft-name">{item.label}</div>
                                        <div className="ft-desc">{item.desc}</div>
                                    </div>
                                    <div className="ft-drag"><i className="bi bi-grip-vertical"/></div>
                                </div>
                            ))}
                        </aside>
                        {/* Canvas */}
                        <div className="flow-canvas-wrap" ref={canvasRef}
                            onDrop={handleCanvasDrop} onDragOver={handleCanvasDragOver}
                            onClick={handleCanvasClick} onMouseDown={handleCanvasMouseDown}>
                            <div className="flow-canvas" style={{transform: `translate(${panOffset.x}px, ${panOffset.y}px) scale(${scale})`, transformOrigin: '0 0'}}>
                                <svg className="flow-svg" width="4000" height="4000">
                                    <defs>
                                        <pattern id="flow-grid" width="20" height="20" patternUnits="userSpaceOnUse">
                                            <path d="M 20 0 L 0 0 0 20" fill="none" stroke="var(--canvas-grid)" strokeWidth="0.3" opacity="0.3"/>
                                        </pattern>
                                        <pattern id="flow-grid-lg" width="100" height="100" patternUnits="userSpaceOnUse">
                                            <rect width="100" height="100" fill="url(#flow-grid)"/>
                                            <path d="M 100 0 L 0 0 0 100" fill="none" stroke="var(--canvas-grid-lg)" strokeWidth="0.5" opacity="0.25"/>
                                        </pattern>
                                    </defs>
                                    <rect x="-2000" y="-2000" width="8000" height="8000" fill="url(#flow-grid-lg)"/>
                                    {connections.map((conn, i) => {
                                        const from = nodes.find(n => n.id === conn.from);
                                        const to = nodes.find(n => n.id === conn.to);
                                        if (!from || !to) return null;
                                        const isLoopBack = from.type === 'loop' && conn.to === from.data?.loopBackTo;
                                        let x1, y1, x2, y2, midX;
                                        if (isLoopBack) {
                                            x1 = from.x + NODE_WIDTH / 2;
                                            y1 = from.y + NODE_HEIGHT;
                                            x2 = to.x + NODE_WIDTH / 2;
                                            y2 = to.y;
                                            midX = (x1 + x2) / 2;
                                        } else {
                                            x1 = from.x + NODE_WIDTH;
                                            y1 = from.y + NODE_HEIGHT / 2;
                                            x2 = to.x;
                                            y2 = to.y + NODE_HEIGHT / 2;
                                            midX = (x1 + x2) / 2;
                                        }
                                        return (
                                            <g key={i}>
                                                {(() => {
                                                    const fromStatus = nodeStatuses[conn.from];
                                                    const branchTarget = nodeBranches[conn.from];
                                                    let lineColor = 'var(--canvas-connection)';
                                                    if (fromStatus === 'success') {
                                                        lineColor = branchTarget ? (branchTarget === conn.to ? '#22c55e' : 'var(--canvas-connection)') : '#22c55e';
                                                    } else if (fromStatus === 'error') {
                                                        lineColor = '#ef4444';
                                                    }
                                                    const fromNode = nodes.find(n => n.id === conn.from);
                                                    let branchLabel = '';
                                                    if (fromNode?.type === 'condition') {
                                                        if (conn.to === fromNode.data?.trueTarget) branchLabel = 'true';
                                                        else if (conn.to === fromNode.data?.falseTarget) branchLabel = 'false';
                                                    }
                                                    if (isLoopBack) branchLabel = '循环';
                                                    return (
                                                        <>
                                                            {isLoopBack ? (
                                                                <path d={`M${x1},${y1} C${x1},${y1 + 60} ${x2},${y2 - 60} ${x2},${y2}`}
                                                                      fill="none" stroke="#4ade80" strokeWidth="2" strokeDasharray="6,3"
                                                                      className="connection-line"
                                                                      onClick={(e) => { e.stopPropagation(); if (confirm('删除此连接？')) { const newConns = connections.filter((_, idx) => idx !== i); setConnections(newConns); } }}/>
                                                            ) : (
                                                                <path d={`M${x1},${y1} C${midX},${y1} ${midX},${y2} ${x2},${y2}`}
                                                                      fill="none" stroke={lineColor} strokeWidth="2.5"
                                                                      className="connection-line"
                                                                      onClick={(e) => { e.stopPropagation(); if (confirm('删除此连接？')) { const newConns = connections.filter((_, idx) => idx !== i); setConnections(newConns); } }}/>
                                                            )}
                                                            {!isLoopBack && <polygon points={`${x2},${y2} ${x2-4},${y2-8} ${x2-4},${y2+8}`}
                                                                     fill={lineColor}/>}
                                                            {branchLabel && (
                                                                <g>
                                                                    <rect x={midX - 14} y={(y1 + y2) / 2 - 8}
                                                                          width={28} height={16} rx={8}
                                                                          fill={lineColor === 'var(--canvas-connection)' ? '#94a3b8' : lineColor}/>
                                                                    <text x={midX} y={(y1 + y2) / 2 + 4}
                                                                          textAnchor="middle"
                                                                          fill="#fff" fontSize="10" fontWeight="700"
                                                                          className="connection-label">
                                                                        {branchLabel}
                                                                    </text>
                                                                </g>
                                                            )}
                                                        </>
                                                    );
                                                })()}
                                            </g>
                                        );
                                    })}
                                    {connecting && (() => {
                                        const r = canvasRef.current?.getBoundingClientRect();
                                        const ox = panOffset.x, oy = panOffset.y, s = scale;
                                        return (
                                            <line x1={(connecting.startX - r.left - ox) / s}
                                                  y1={(connecting.startY - r.top - oy) / s}
                                                  x2={((connecting.currentX || connecting.startX) - r.left - ox) / s}
                                                  y2={((connecting.currentY || connecting.startY) - r.top - oy) / s}
                                                  stroke="var(--canvas-connection-active)" strokeWidth="2.5" strokeDasharray="6 4"
                                                  pointerEvents="none"/>
                                        );
                                    })()}
                                </svg>
                                {nodes.map(node => {
                                    const status = nodeStatuses[node.id];
                                    const color = getNodeColor(node.type, status);
                                    const isSelected = selectedNodeId === node.id;
                                    return (
                                         <div key={node.id}
                                             className={`flow-node type-${node.type}${isSelected ? ' selected' : ''}`}
                                             onMouseDown={e => handleNodeMouseDown(e, node.id)}
                                             onClick={e => handleNodeClick(e, node.id)}
                                             onDoubleClick={() => handleNodeDoubleClick(node.id)}
                                             style={{left: node.x, top: node.y}}>
                                            <div className="fn-header" style={{background: `${color}15`}}>
                                                <div className="fn-left">
                                                     <div className="fn-icon" style={{background: color}}>
                                                         {node.type === 'start' ? '▶' : node.type === 'end' ? '⏹' : node.type === 'condition' ? <i className="bi bi-diagram-3" style={{fontSize:14,color:'#fff'}}/> : node.type === 'timer' ? <i className="bi bi-clock-history" style={{fontSize:14,color:'#fff'}}/> : node.type === 'parallel' ? <i className="bi bi-shuffle" style={{fontSize:14,color:'#fff'}}/> : node.type === 'loop' ? <i className="bi bi-arrow-repeat" style={{fontSize:14,color:'#fff'}}/> : <i className="bi bi-tools" style={{fontSize:14,color:'#fff'}}/>}
                                                    </div>
                                                     <span className="fn-title">{node.type === 'start' ? '开始' : node.type === 'end' ? '结束' : node.type === 'condition' ? '条件判断' : node.type === 'timer' ? (node.data?.label || '定时器') : node.type === 'parallel' ? '并行网关' : node.type === 'loop' ? '循环节点' : node.data?.label || '工具节点'}</span>
                                                </div>
                                                <div className="fn-actions">
                                                    {node.type !== 'start' && node.type !== 'end' && (
                                                        <button className="fn-btn" title="删除" onClick={e => { e.stopPropagation(); if (confirm(`确定删除节点「${node.data?.label || node.id}」？`)) handleDeleteNode(node.id); }}>×</button>
                                                    )}
                                                </div>
                                            </div>
                                            <div className="fn-body">
                                                {(node.type === 'task' || node.type === 'condition' || node.type === 'timer' || node.type === 'end' || node.type === 'parallel' || node.type === 'loop') && (
                                                    <div data-port-id={`input_${node.id}`} title="输入"
                                                         style={{
                                                             position: 'absolute', left: -7, top: NODE_HEIGHT / 2 - 7,
                                                             width: 14, height: 14, borderRadius: '50%',
                                                             border: '2.5px solid ' + color,
                                                             background: '#fff', cursor: 'crosshair', zIndex: 20,
                                                             display: 'flex', alignItems: 'center', justifyContent: 'center'
                                                         }}>
                                                        <div style={{width: 4, height: 4, borderRadius: '50%', background: color}}/>
                                                    </div>
                                                )}
                                                {(node.type === 'start' || node.type === 'task' || node.type === 'condition' || node.type === 'timer' || node.type === 'parallel' || node.type === 'loop') && (
                                                    <div data-port-id={`output_${node.id}`} title="输出"
                                                         onMouseDown={e => handlePortMouseDown(e, node.id, 'output')}
                                                         style={{
                                                             position: 'absolute', right: -7, top: NODE_HEIGHT / 2 - 7,
                                                             width: 14, height: 14, borderRadius: '50%',
                                                             border: '2.5px solid ' + color,
                                                             background: '#fff', cursor: 'crosshair', zIndex: 20,
                                                             display: 'flex', alignItems: 'center', justifyContent: 'center'
                                                         }}>
                                                        <div style={{width: 4, height: 4, borderRadius: '50%', background: color}}/>
                                                    </div>
                                                )}
                                            </div>
                                            <div onClick={e => { e.stopPropagation(); navigator.clipboard.writeText(node.id).then(() => { const el = e.currentTarget; el.textContent = '✓ 已复制'; setTimeout(() => el.textContent = 'ID: ' + node.id, 1500); }); }} style={{fontSize:10,color:'var(--text-3)',padding:'2px 10px 4px',textAlign:'center',borderTop:'1px solid var(--border)',opacity:0.6,cursor:'pointer',userSelect:'none'}} title="点击复制节点ID">
                                                ID: {node.id}
                                            </div>
                                            {node.type === 'task' && (
                                                <div className={`fn-indicator ${node.data?.scriptId ? 'has-script' : ''}`}>
                                                    {node.data?.scriptId ? `● ${scripts.find(s => s.id === node.data.scriptId)?.name || '脚本已绑定'}` : '○ 未绑定脚本'}
                                                </div>
                                            )}
                                            {node.type === 'condition' && (
                                                <div className={`fn-indicator ${node.data?.condition ? 'has-script' : ''}`}>
                                                    {node.data?.condition
                                                        ? `● ${node.data.trueLabel || '?'} / ${node.data.falseLabel || '?'}`
                                                        : '○ 未配置条件'}
                                                </div>
                                            )}
                                            {node.type === 'loop' && (
                                                <div className="fn-indicator" style={{color:'var(--text-3)'}}>
                                                    {node.data?.loopCount ? `● 循环 ${node.data.loopCount} 次` : '○ 未配置循环'}
                                                </div>
                                            )}
                                            {node.type === 'parallel' && (
                                                <div className="fn-indicator" style={{color:'var(--text-3)'}}>
                                                    ● 并行执行
                                                </div>
                                            )}
                                            {status === 'running' && (
                                                <div style={{position:'absolute',top:-8,right:-8,width:16,height:16,borderRadius:'50%',background:'#eab308',display:'flex',alignItems:'center',justifyContent:'center',boxShadow:'0 0 6px rgba(168,85,247,0.6)'}}>
                                                    <span style={{color:'#fff',fontSize:10}}><i className="bi bi-arrow-repeat spin"/></span>
                                                </div>
                                            )}
                                            {status === 'success' && (
                                                <div style={{position:'absolute',top:-8,right:-8,width:16,height:16,borderRadius:'50%',background:'#22c55e',display:'flex',alignItems:'center',justifyContent:'center',boxShadow:'0 0 6px rgba(34,197,94,0.6)'}}>
                                                    <span style={{color:'#fff',fontSize:10}}>✓</span>
                                                </div>
                                            )}
                                            {status === 'error' && (
                                                <div style={{position:'absolute',top:-8,right:-8,width:16,height:16,borderRadius:'50%',background:'#ef4444',display:'flex',alignItems:'center',justifyContent:'center',boxShadow:'0 0 6px rgba(239,68,68,0.6)'}}>
                                                    <span style={{color:'#fff',fontSize:10}}>✕</span>
                                                </div>
                                            )}
                                        </div>
                                    );
                                })}
                            </div>
                            <div className="flow-zoom">
                                <button className="z-btn" onClick={() => setScale(s => Math.max(0.25, s - 0.1))}>−</button>
                                <button className="z-btn z-label">{Math.round(scale * 100)}%</button>
                                <button className="z-btn" onClick={() => setScale(s => Math.min(3, s + 0.1))}>+</button>
                            </div>
                            {showExecHistory && (
                                <div style={{position:'absolute',top:0,right:0,width:320,height:'100%',zIndex:60,background:'var(--bg-surface)',borderLeft:'1px solid var(--border)',overflowY:'auto',padding:16}}>
                                    <h4 style={{margin:'0 0 12px',fontSize:14,fontWeight:600,color:'var(--text)'}}>
                                        <i className="bi bi-clock-history" style={{marginRight:6}}/>执行历史
                                    </h4>
                                    {executions.length === 0 ? (
                                        <div style={{textAlign:'center',padding:20,fontSize:13,color:'var(--text-3)'}}>暂无执行记录</div>
                                    ) : (
                                        executions.map(exec => {
                                            const expanded = viewingExecId === exec.id;
                                            return (
                                            <div key={exec.id} style={{marginBottom:10,borderRadius:8,border:'1px solid var(--border-2)',fontSize:12,overflow:'hidden'}}>
                                                <div onClick={() => {
                                                    if (expanded) {
                                                        setViewingExecId(null);
                                                        setNodeStatuses({});
                                                        setNodeLogs({});
                                                        setNodeBranches({});
                                                    } else {
                                                        viewExecution(exec);
                                                    }
                                                }}
                                                     style={{display:'flex',alignItems:'center',gap:6,padding:10,cursor:'pointer',...(expanded?{background:'color-mix(in srgb, var(--accent) 10%, transparent)'}:{})}}>
                                                    <i className={`bi ${expanded ? 'bi-chevron-down' : 'bi-chevron-right'}`} style={{color:'var(--text-3)',fontSize:10}}/>
                                                    <span style={{width:8,height:8,borderRadius:'50%',display:'inline-block',flexShrink:0,background:exec.status==='success'?'#22c55e':exec.status==='failed'?'#ef4444':exec.status==='running'?'#eab308':exec.status==='cancelled'?'#6b7280':'#d1d5db'}}/>
                                                    <span style={{fontWeight:600,color:'var(--text)'}}>{exec.status === 'running' ? '运行中' : exec.status === 'success' ? '成功' : exec.status === 'failed' ? '失败' : exec.status === 'cancelled' ? '已取消' : exec.status}</span>
                                                    <span style={{color:'var(--text-3)',fontSize:11}}>{new Date(exec.created_at).toLocaleString()}</span>
                                                    <span style={{marginLeft:'auto',color:'var(--text-3)',fontSize:11,display:'flex',alignItems:'center',gap:6}}>
                                                        {exec.status === 'running' ? <><span>运行中…</span><button className="btn" style={{fontSize:11,padding:'2px 8px',color:'#ef4444',borderColor:'#ef4444'}} onClick={e => {e.stopPropagation();cancelExecution(exec.id);}}>取消</button></> : exec.finished_at ? formatDuration(exec.created_at, exec.finished_at) : ''}
                                                    </span>
                                                </div>
                                                {expanded && (() => {
                                                    const states = JSON.parse(exec.node_states || '{}');
                                                    const logs = JSON.parse(exec.node_logs || '{}');
                                                    const snapshots = JSON.parse(exec.node_snapshots || '{}');
                                                    return (
                                                    <div style={{padding:'0 10px 10px',borderTop:'1px solid var(--border-2)'}}>
                                                        <div style={{fontSize:11,fontWeight:600,color:'var(--text-2)',padding:'8px 0 6px'}}>
                                                            <i className="bi bi-diagram-3" style={{marginRight:4}}/>执行结果
                                                            {exec.finished_at && <span style={{marginLeft:8,fontWeight:400,color:'var(--text-3)'}}>完成: {new Date(exec.finished_at).toLocaleString()}</span>}
                                                        </div>
                                                        {(() => {
                                                            const ids = Object.keys(states).sort((a, b) => {
                                                                if (a === 'start') return -1;
                                                                if (b === 'start') return 1;
                                                                if (a === 'end') return 1;
                                                                if (b === 'end') return -1;
                                                                return a < b ? -1 : 1;
                                                            });
                                                            return ids.map(nid => {
                                                                const snap = snapshots[nid] || {};
                                                                const live = nodes.find(n => n.id === nid);
                                                                const name = snap.label || live?.data?.label || nid;
                                                                return (
                                                                <div key={nid} style={{display:'flex',alignItems:'center',gap:6,marginBottom:3,fontSize:11}}>
                                                                    <span style={{width:6,height:6,borderRadius:'50%',background:getNodeColor(snap.type || live?.type || 'task',states[nid]),display:'inline-block',flexShrink:0}}/>
                                                                    <span style={{color:'var(--text)'}}>{name}</span>
                                                                    <span style={{marginLeft:'auto',color:'var(--text-3)'}}>{states[nid] || 'pending'}</span>
                                                                </div>
                                                                );
                                                            });
                                                        })()}
                                                        {Object.entries(logs).filter(([nid,v])=> v && nid !== '__outputs__').map(([nid,log]) => {
                                                            const snap = snapshots[nid] || {};
                                                            const live = nodes.find(n => n.id === nid);
                                                            const name = snap.label || live?.data?.label || nid;
                                                            return (
                                                            <div key={nid} style={{marginTop:4,padding:5,borderRadius:4,background:'var(--surface)',fontSize:10,color:'var(--text-3)',maxHeight:50,overflow:'auto'}}>
                                                                <strong>{name}:</strong> <pre style={{margin:0,whiteSpace:'pre-wrap',fontSize:10}}>{log}</pre>
                                                            </div>
                                                            );
                                                        })}
                                                    </div>
                                                    );
                                                })()}
                                            </div>
                                            );
                                        })
                                    )}
                                </div>
                            )}
                        </div>

                    </div>
                )}

                {/* Bind script drawer */}
                {showBindModal && (
                    <div style={{
                        position: 'fixed', inset: 0, zIndex: 1000,
                        background: 'rgba(0,0,0,0.25)', backdropFilter: 'blur(4px)',
                        display: 'flex', justifyContent: 'flex-end'
                    }} onClick={() => setShowBindModal(false)}>
                        <div style={{
                            width: 420, height: '100%', background: 'var(--bg-surface)',
                            borderLeft: '1px solid var(--border)',
                            boxShadow: '-4px 0 24px rgba(0,0,0,0.1)',
                            display: 'flex', flexDirection: 'column',
                            animation: 'slideInRight 0.2s ease'
                        }} onClick={e => e.stopPropagation()}>
                            <div style={{
                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                padding: '16px 20px', borderBottom: '1px solid var(--border)'
                            }}>
                                <h3 style={{margin: 0, fontSize: 15, fontWeight: 700, color: 'var(--text)'}}>
                                    <i className="bi bi-tools" style={{marginRight: 8, color: 'var(--accent)'}}/>绑定工具
                                </h3>
                                <button className="btn-icon" onClick={() => setShowBindModal(false)} style={{fontSize: 18}}>×</button>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', padding: '20px'}}>
                                <div className="form-group">
                                    <label>节点名称</label>
                                    <input type="text" value={bindNodeName}
                                        onChange={e => setBindNodeName(e.target.value)}
                                        placeholder="输入节点名称"
                                        style={{
                                            width: '100%', padding: '8px 10px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', background: 'var(--surface)',
                                            color: 'var(--text)', fontSize: 13
                                        }}/>
                                </div>
                                <div className="form-group" style={{marginTop: 12}}>
                                    <label>选择工具</label>
                                    <div style={{position:'relative'}}>
                                        <div onClick={e => {e.stopPropagation();setShowScriptDropdown(!showScriptDropdown);}}
                                            style={{
                                                width:'100%',padding:'8px 10px',borderRadius:6,
                                                border:'1px solid var(--border-2)',background:'var(--surface)',
                                                color:'var(--text)',fontSize:13,cursor:'pointer',
                                                display:'flex',alignItems:'center',gap:8,
                                                userSelect:'none'
                                            }}>
                                            {bindScriptId ? (() => {
                                                const s = scripts.find(x => x.id === bindScriptId);
                                                return s ? <>
                                                    <img src={scriptLogo(s.type)}
                                                         style={{width:18,height:18,flexShrink:0}} alt={s.type}/>
                                                    <span style={{flex:1}}>{s.name}</span>
                                                    <span style={{fontSize:11,padding:'1px 6px',borderRadius:4,background:'var(--bg-muted)',color:'var(--text-3)',textTransform:'uppercase'}}>{s.type}</span>
                                                </> : <span style={{color:'var(--text-3)'}}>-- 请选择 --</span>;
                                            })() : <span style={{color:'var(--text-3)'}}>-- 请选择 --</span>}
                                            <i className="bi bi-chevron-down" style={{marginLeft:'auto',fontSize:12,color:'var(--text-3)'}}/>
                                        </div>
                                        {showScriptDropdown && (
                                            <div style={{
                                                position:'absolute',top:'100%',left:0,right:0,zIndex:100,
                                                marginTop:4,borderRadius:8,border:'1px solid var(--border-2)',
                                                background:'var(--bg-surface)',boxShadow:'0 8px 24px rgba(0,0,0,0.12)',
                                                maxHeight:280,overflowY:'auto'
                                            }}>
                                                <div onClick={e => {e.stopPropagation();setBindScriptId('');setShowScriptDropdown(false);}}
                                                    style={{
                                                        padding:'10px 12px',cursor:'pointer',fontSize:13,color:'var(--text-3)',
                                                        borderBottom:'1px solid var(--border)'
                                                    }}>
                                                    不选择
                                                </div>
                                                {scripts.map(s => (
                                                    <div key={s.id} onClick={e => {e.stopPropagation();setBindScriptId(s.id);if (!bindNodeName) setBindNodeName(s.name);setShowScriptDropdown(false);}}
                                                        style={{
                                                            padding:'10px 12px',cursor:'pointer',display:'flex',alignItems:'center',gap:8,
                                                            borderBottom:'1px solid var(--border)',fontSize:13,
                                                            background: bindScriptId === s.id ? 'var(--accent-bg)' : 'transparent',
                                                            transition:'background 0.1s'
                                                        }}
                                                        onMouseEnter={e => e.currentTarget.style.background = bindScriptId === s.id ? 'var(--accent-bg)' : 'var(--bg-muted)'}
                                                        onMouseLeave={e => e.currentTarget.style.background = bindScriptId === s.id ? 'var(--accent-bg)' : 'transparent'}>
                                                        <img src={scriptLogo(s.type)}
                                                             style={{width:20,height:20,flexShrink:0}} alt={s.type}/>
                                                        <div style={{flex:1,minWidth:0}}>
                                                            <div style={{fontWeight:500,color:'var(--text)',overflow:'hidden',textOverflow:'ellipsis',whiteSpace:'nowrap'}}>{s.name}</div>
                                                            <div style={{fontSize:11,color:'var(--text-3)',marginTop:1}}>{s.description || s.type}</div>
                                                        </div>
                                                        <span style={{fontSize:11,padding:'2px 8px',borderRadius:4,background:'var(--bg-muted)',color:'var(--text-3)',textTransform:'uppercase',flexShrink:0}}>{s.type}</span>
                                                    </div>
                                                ))}
                                            </div>
                                        )}
                                    </div>
                                </div>
                                {bindScriptId && (() => {
                                    const script = scripts.find(s => s.id === bindScriptId);
                                    let params = [];
                                    try { params = JSON.parse(script?.input_params || '[]'); } catch {}
                                    return params.map((p, idx) => {
                                        // 参数唯一键：优先 id，兼容历史脚本 id 为空/重复的情况，避免多个参数绑定到同一属性。
                                        const pKey = p.id || p.name || `__idx_${idx}`;
                                        return (
                                        <div key={pKey} className="form-group" style={{marginTop: 8}}>
                                            <label>{p.name || p.id} {p.required && <span style={{color: '#ef4444'}}>*</span>}
                                                {p.secret && <span style={{marginLeft:4,fontSize:11,color:'var(--text-3)'}}>(密文)</span>}
                                                {p.model_definition_id && p.display_field && (
                                                    <span style={{marginLeft:6,fontSize:10,padding:'1px 6px',borderRadius:8,background:'rgba(148,163,184,0.22)',color:'var(--text-2)',fontWeight:500}}>
                                                        <i className="bi bi-database" style={{marginRight:3}}/>模型数据
                                                    </span>
                                                )}
                                            </label>
                                            {p.password_id ? (
                                                <div style={{fontSize:12,color:'var(--text-3)',padding:'6px 0'}}>
                                                    <i className="bi bi-shield-lock" style={{color:'#16a34a',marginRight:4}}/>
                                                    已绑定密码「{p.password_name || p.password_id}」，执行时由服务端解密注入
                                                </div>
                                            ) : p.model_definition_id && p.display_field ? (
                                                <div>
                                                    <div style={{display:'flex',alignItems:'center',gap:8,width:'100%',padding:'7px 10px',borderRadius:6,border:'1px solid var(--border-2)',background:'var(--surface-2)',color:bindEnv[pKey] ? 'var(--text)' : 'var(--text-3)',fontSize:13,boxSizing:'border-box',minHeight:34}}>
                                                        <i className="bi bi-lock" style={{fontSize:12,color:'var(--text-3)',flexShrink:0}}/>
                                                        <span style={{flex:1,minWidth:0,overflow:'hidden',textOverflow:'ellipsis',whiteSpace:'nowrap'}}>
                                                            {(() => {
                                                                const bound = formatBoundParamValue(bindEnv[pKey]);
                                                                if (!bound.text) return '请从模型数据中选择';
                                                                if (p.secret) return '••••••••';
                                                                return bound.count > 1 ? `已选 ${bound.count} 项：${bound.text}` : bound.text;
                                                            })()}
                                                        </span>
                                                        {bindEnv[pKey] && (
                                                            <button type="button" onClick={() => setBindEnv(prev => ({...prev, [pKey]: ''}))} title="清除已选值"
                                                                style={{border:'none',background:'none',cursor:'pointer',color:'var(--text-3)',padding:0,display:'inline-flex'}}>
                                                                <i className="bi bi-x-circle" style={{fontSize:13}}/>
                                                            </button>
                                                        )}
                                                    </div>
                                                    <div style={{fontSize:11,color:'var(--text-3)',marginTop:4,marginBottom:6}}>
                                                        该参数已绑定模型数据源，仅支持从模型数据中选择；可批量选择多条，选中 1 条传纯文本，多条传 JSON 数组。
                                                    </div>
                                                    <ModelDataPicker
                                                        modelDefinitionId={p.model_definition_id}
                                                        displayField={p.display_field}
                                                        modelName={p.model_name}
                                                        displayFieldLabel={p.display_field_label}
                                                        value={bindEnv[pKey] || ''}
                                                        onChange={v => setBindEnv(prev => ({...prev, [pKey]: v}))}
                                                    />
                                                </div>
                                            ) : (
                                            <div style={{display: 'flex', gap: 6, alignItems: 'center'}}>
                                                <input type={p.secret ? 'password' : 'text'}
                                                       value={bindEnv[pKey] || ''}
                                                       onChange={e => setBindEnv(prev => ({...prev, [pKey]: e.target.value}))}
                                                       placeholder={p.default_value || `输入${p.name || p.id}`}
                                                       style={{flex:1,padding:'7px 10px',borderRadius:6,border:'1px solid var(--border-2)',background:'var(--surface)',color:'var(--text)',fontSize:13}}/>
                                                <span style={{position:'relative',fontSize:11,color:'var(--text-3)',cursor:'pointer'}} title="引用上游节点出参">
                                                    <i className="bi bi-link-45deg" onClick={e => {e.stopPropagation();setRefParamId(pKey);setShowRefPopup(prev => !prev);}}/>
                                                    {showRefPopup && refParamId === pKey && (
                                                        <div style={{
                                                            position:'absolute',right:0,bottom:'100%',zIndex:110,
                                                            marginBottom:4,width:260,
                                                            borderRadius:8,border:'1px solid var(--border-2)',
                                                            background:'var(--bg-surface)',boxShadow:'0 8px 24px rgba(0,0,0,0.12)',
                                                            maxHeight:240,overflowY:'auto',fontSize:12
                                                        }} onClick={e => e.stopPropagation()}>
                                                            <div style={{padding:'8px 10px',fontWeight:600,color:'var(--text)',borderBottom:'1px solid var(--border)',fontSize:11,textTransform:'uppercase',letterSpacing:'0.5px'}}>当前节点可选上游输出</div>
                                                            {nodes.filter(n =>
                                                                n.id !== bindNodeId && n.type !== 'start' &&
                                                                isUpstreamNode(bindNodeId, n.id, connections)
                                                            ).map(n => {
                                                                const script = n.data?.scriptId ? scripts.find(s => s.id === n.data.scriptId) : null;
                                                                let outputParams = [];
                                                                if (script) try { outputParams = JSON.parse(script.output_params || '[]'); } catch {}
                                                                const clickFull = () => { setBindEnv(prev => { const next = {}; for (let k in prev) next[k] = prev[k]; next[pKey] = '{{' + n.id + '}}'; return next; }); setShowRefPopup(false); };
                                                                return (
                                                                    <div key={n.id} style={{borderBottom:'1px solid var(--border)'}}>
                                                                        <div style={{padding:'8px 10px',fontWeight:500,color:'var(--text)',display:'flex',alignItems:'center',gap:6}}>
                                                                            <img src={scriptLogo(script?.type)}
                                                                                 style={{width:14,height:14}} alt=""/>
                                                                            {n.data?.label || n.id}
                                                                        </div>
                                                                        {outputParams.map(op => {
                                                                            const clickParam = () => { setBindEnv(prev => { const next = {}; for (let k in prev) next[k] = prev[k]; next[pKey] = '{{' + n.id + '.' + op.id + '}}'; return next; }); setShowRefPopup(false); };
                                                                            return (
                                                                            <div key={op.id} onClick={clickParam}
                                                                                style={{padding:'6px 10px 6px 28px',cursor:'pointer',color:'var(--accent)',transition:'background 0.1s'}}
                                                                                onMouseEnter={e => e.currentTarget.style.background = 'var(--bg-muted)'}
                                                                                onMouseLeave={e => e.currentTarget.style.background = 'transparent'}>
                                                                                <code style={{fontSize:12}}>{n.id}.{op.id}</code>
                                                                                <span style={{marginLeft:6,color:'var(--text-3)'}}>{op.name || op.id}</span>
                                                                            </div>
                                                                            );
                                                                        })}
                                                                        <div onClick={clickFull}
                                                                            style={{padding:'6px 10px 6px 28px',cursor:'pointer',color:'var(--text-3)',transition:'background 0.1s'}}
                                                                            onMouseEnter={e => e.currentTarget.style.background = 'var(--bg-muted)'}
                                                                            onMouseLeave={e => e.currentTarget.style.background = 'transparent'}>
                                                                            <code style={{fontSize:12}}>{n.id}</code>
                                                                            <span style={{marginLeft:6}}>完整输出</span>
                                                                        </div>
                                                                    </div>
                                                                );
                                                            })}
                                                            {!nodes.some(n => n.id !== bindNodeId && n.type !== 'start' && isUpstreamNode(bindNodeId, n.id, connections)) && (
                                                                <div style={{padding:'16px 10px',textAlign:'center',color:'var(--text-3)'}}>暂无可引用的上游节点</div>
                                                            )}
                                                        </div>
                                                    )}
                                                </span>
                                            </div>
                                            )}
                                        </div>
                                    ); });
                                })()}
                            </div>
                            <div style={{
                                display: 'flex', justifyContent: 'flex-end', gap: 8,
                                padding: '16px 20px', borderTop: '1px solid var(--border)'
                            }}>
                                <button className="btn" onClick={() => setShowBindModal(false)}>取消</button>
                                <button className="btn" onClick={handleBindSave}><i className="bi bi-check-lg"/> 保存</button>
                            </div>
                        </div>
                    </div>
                )}

                {/* Condition config drawer */}
                {showConditionModal && (
                    <div style={{
                        position: 'fixed', inset: 0, zIndex: 1000,
                        background: 'rgba(0,0,0,0.25)', backdropFilter: 'blur(4px)',
                        display: 'flex', justifyContent: 'flex-end'
                    }} onClick={() => setShowConditionModal(false)}>
                        <div style={{
                            width: 420, height: '100%', background: 'var(--bg-surface)',
                            borderLeft: '1px solid var(--border)',
                            boxShadow: '-4px 0 24px rgba(0,0,0,0.1)',
                            display: 'flex', flexDirection: 'column',
                            animation: 'slideInRight 0.2s ease'
                        }} onClick={e => e.stopPropagation()}>
                            <div style={{
                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                padding: '16px 20px', borderBottom: '1px solid var(--border)'
                            }}>
                                <h3 style={{margin: 0, fontSize: 15, fontWeight: 700, color: 'var(--text)'}}>
                                    <i className="bi bi-question-lg" style={{marginRight: 8, color: '#f59e0b'}}/>条件判断
                                </h3>
                                <button className="btn-icon" onClick={() => setShowConditionModal(false)} style={{fontSize: 18}}>×</button>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', padding: '20px'}}>
                                <div className="form-group">
                                    <label>条件来源节点</label>
                                    <select value={conditionSourceNode}
                                        onChange={e => setConditionSourceNode(e.target.value)}
                                        style={{
                                            width: '100%', padding: '8px 10px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', background: 'var(--surface)',
                                            color: 'var(--text)', fontSize: 13
                                        }}>
                                        <option value="">-- 请选择来源节点 --</option>
                                        {nodes.filter(n =>
                                            n.id !== conditionNodeId &&
                                            isUpstreamNode(conditionNodeId, n.id, connections)
                                        ).map(n => (
                                            <option key={n.id} value={n.id}>{n.data?.label || n.id}</option>
                                        ))}
                                    </select>
                                </div>
                                <div style={{marginTop:8,padding:'10px 12px',borderRadius:6,background:'var(--bg-muted)'}}>
                                    <label style={{display:'flex',gap:6,alignItems:'center',cursor:'pointer',fontSize:13,fontWeight:500,color:'var(--text)'}}>
                                        <input type="checkbox" checked={conditionDirect}
                                            onChange={e => setConditionDirect(e.target.checked)}/>
                                        直接判断节点输出（真/假）
                                    </label>
                                </div>
                                {!conditionDirect && (
                                    <>
                                        <div className="form-group" style={{marginTop:8}}>
                                            <label>字段 {conditionSourceNode && (() => {
                                                const srcNode = nodes.find(n => n.id === conditionSourceNode);
                                                const srcScript = srcNode?.data?.scriptId ? scripts.find(s => s.id === srcNode.data.scriptId) : null;
                                                return srcScript ? <span style={{fontWeight:400,fontSize:11,color:'var(--text-3)',marginLeft:6}}>({srcScript.name})</span> : null;
                                            })()}</label>
                                            {conditionSourceNode && (() => {
                                                const srcNode = nodes.find(n => n.id === conditionSourceNode);
                                                const srcScript = srcNode?.data?.scriptId ? scripts.find(s => s.id === srcNode.data.scriptId) : null;
                                                let outputParams = [];
                                                if (srcScript) {
                                                    try { outputParams = JSON.parse(srcScript.output_params || '[]'); } catch {}
                                                }
                                                return outputParams.length > 0 ? (
                                                    <select value={conditionField}
                                                        onChange={e => setConditionField(e.target.value)}
                                                        style={{
                                                            width:'100%',padding:'8px 10px',borderRadius:6,
                                                            border:'1px solid var(--border-2)',background:'var(--surface)',
                                                            color:'var(--text)',fontSize:13
                                                        }}>
                                                        <option value="">-- 选择输出参数 --</option>
                                                        {outputParams.map(p => (
                                                            <option key={p.id} value={p.id}>{p.name || p.id}</option>
                                                        ))}
                                                    </select>
                                                ) : (
                                                    <input value={conditionField}
                                                        onChange={e => setConditionField(e.target.value)}
                                                        placeholder="例如: value, status, code"
                                                        style={{
                                                            width:'100%',padding:'8px 10px',borderRadius:6,
                                                            border:'1px solid var(--border-2)',background:'var(--surface)',
                                                            color:'var(--text)',fontSize:13
                                                        }}/>
                                                );
                                            })()}
                                            {!conditionSourceNode && (
                                                <input value={conditionField}
                                                    onChange={e => setConditionField(e.target.value)}
                                                    placeholder="例如: value, status, code"
                                                    style={{
                                                        width:'100%',padding:'8px 10px',borderRadius:6,
                                                        border:'1px solid var(--border-2)',background:'var(--surface)',
                                                        color:'var(--text)',fontSize:13
                                                    }}/>
                                            )}
                                        </div>
                                        <div style={{display:'flex',gap:8,marginTop:8}}>
                                            <div className="form-group" style={{flex:'0 0 80px'}}>
                                                <label>运算符</label>
                                                <select value={conditionOperator}
                                                    onChange={e => setConditionOperator(e.target.value)}
                                                    style={{
                                                        width:'100%',padding:'8px 6px',borderRadius:6,
                                                        border:'1px solid var(--border-2)',background:'var(--surface)',
                                                        color:'var(--text)',fontSize:13,fontWeight:700,textAlign:'center',
                                                        cursor:'pointer',appearance:'none',WebkitAppearance:'none',
                                                        MozAppearance:'none',
                                                        backgroundImage:`url("data:image/svg+xml,%3csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'%3e%3cpath fill='none' stroke='%236b7280' stroke-linecap='round' stroke-linejoin='round' stroke-width='2' d='M2 5l6 6 6-6'/%3e%3c/svg%3e")`,
                                                        backgroundRepeat:'no-repeat',backgroundPosition:'right 6px center',backgroundSize:'12px'
                                                    }}>
                                                    <option value=">">&gt;</option>
                                                    <option value="<">&lt;</option>
                                                    <option value=">=">&gt;=</option>
                                                    <option value="<=">&lt;=</option>
                                                    <option value="==">==</option>
                                                    <option value="!=">!=</option>
                                                </select>
                                            </div>
                                            <div className="form-group" style={{flex:1}}>
                                                <label>比较值</label>
                                                <input value={conditionCompareValue}
                                                    onChange={e => setConditionCompareValue(e.target.value)}
                                                    placeholder="输入比较值"
                                                    style={{
                                                        width:'100%',padding:'8px 10px',borderRadius:6,
                                                        border:'1px solid var(--border-2)',background:'var(--surface)',
                                                        color:'var(--text)',fontSize:13
                                                    }}/>
                                            </div>
                                        </div>
                                    </>
                                )}
                                <div style={{marginTop:10,padding:'8px 12px',borderRadius:6,background:'var(--bg-muted)',fontSize:12,fontFamily:'monospace',color:'var(--text-secondary)'}}>
                                    生成表达式: {conditionDirect
                                        ? `{{${conditionSourceNode || '?'}}}`
                                        : `{{${conditionSourceNode || '?'}${conditionField ? '.' + conditionField : ''}}} ${conditionOperator} ${conditionCompareValue || '?'}`
                                    }
                                </div>
                                <div className="form-group" style={{marginTop: 16}}>
                                    <label>条件满足 (True) → 执行节点</label>
                                    <select value={conditionTrueTarget}
                                        onChange={e => setConditionTrueTarget(e.target.value)}
                                        style={{
                                            width: '100%', padding: '8px 10px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', background: 'var(--surface)',
                                            color: 'var(--text)', fontSize: 13
                                        }}>
                                        <option value="">-- 请选择节点 --</option>
                                        {nodes.filter(n => n.id !== conditionNodeId && n.type !== 'start' && n.type !== 'end').map(n => (
                                            <option key={n.id} value={n.id}>{n.data?.label || n.id}</option>
                                        ))}
                                    </select>
                                </div>
                                <div className="form-group" style={{marginTop: 12}}>
                                    <label>条件不满足 (False) → 执行节点</label>
                                    <select value={conditionFalseTarget}
                                        onChange={e => setConditionFalseTarget(e.target.value)}
                                        style={{
                                            width: '100%', padding: '8px 10px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', background: 'var(--surface)',
                                            color: 'var(--text)', fontSize: 13
                                        }}>
                                        <option value="">-- 请选择节点 --</option>
                                        {nodes.filter(n => n.id !== conditionNodeId && n.type !== 'start' && n.type !== 'end').map(n => (
                                            <option key={n.id} value={n.id}>{n.data?.label || n.id}</option>
                                        ))}
                                    </select>
                                </div>
                            </div>
                            <div style={{
                                display: 'flex', justifyContent: 'flex-end', gap: 8,
                                padding: '16px 20px', borderTop: '1px solid var(--border)'
                            }}>
                                <button className="btn" onClick={() => setShowConditionModal(false)}>取消</button>
                                <button className="btn" onClick={handleConditionSave}><i className="bi bi-check-lg"/> 保存</button>
                            </div>
                        </div>
                    </div>
                )}
                {showTimerModal && (
                    <div style={{
                        position: 'fixed', inset: 0, zIndex: 1000,
                        background: 'rgba(0,0,0,0.25)', backdropFilter: 'blur(4px)',
                        display: 'flex', justifyContent: 'flex-end'
                    }} onClick={handleTimerSave}>
                        <div style={{
                            width: 420, height: '100%', background: 'var(--bg-surface)',
                            borderLeft: '1px solid var(--border)',
                            boxShadow: '-4px 0 24px rgba(0,0,0,0.1)',
                            display: 'flex', flexDirection: 'column',
                            animation: 'slideInRight 0.2s ease'
                        }} onClick={e => e.stopPropagation()}>
                            <div style={{
                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                padding: '16px 20px', borderBottom: '1px solid var(--border)'
                            }}>
                                <h3 style={{margin: 0, fontSize: 15, fontWeight: 700, color: 'var(--text)'}}>
                                    <i className="bi bi-clock" style={{marginRight: 8, color: '#06b6d4'}}/>定时器
                                </h3>
                                <button className="btn-icon" onClick={handleTimerSave} style={{fontSize: 18}}>×</button>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', padding: '20px'}}>
                                <div style={{display:'flex',gap:0,marginBottom:16,borderRadius:6,border:'1px solid var(--border-2)',overflow:'hidden'}}>
                                    <div onClick={() => { setTimerMode('datetime'); if (!timerTargetTime) setTimerTargetTime(localDatetimeStr(new Date(Date.now() + 60 * 1000))); }}
                                         style={{flex:1,textAlign:'center',padding:'8px 0',fontSize:12,cursor:'pointer',background:timerMode==='datetime'?'var(--accent)':'transparent',color:timerMode==='datetime'?'#fff':'var(--text-2)',fontWeight:timerMode==='datetime'?600:400}}>
                                        日期执行
                                    </div>
                                    <div onClick={() => setTimerMode('interval')}
                                         style={{flex:1,textAlign:'center',padding:'8px 0',fontSize:12,cursor:'pointer',background:timerMode==='interval'?'var(--accent)':'transparent',color:timerMode==='interval'?'#fff':'var(--text-2)',fontWeight:timerMode==='interval'?600:400}}>
                                        间隔执行
                                    </div>
                                </div>
                                {timerMode === 'datetime' ? (
                                <div className="form-group">
                                    <label>执行时间</label>
                                    <input type="datetime-local" value={timerTargetTime}
                                        min={localDatetimeStr()}
                                        onChange={e => setTimerTargetTime(e.target.value)}
                                        style={{
                                            width: '100%', padding: '8px 10px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', background: 'var(--surface)',
                                            color: 'var(--text)', fontSize: 13
                                        }}/>
                                    <div style={{marginTop:6,fontSize:11,color:'var(--text-3)'}}>
                                        流程运行到此节点后，将等待到指定时间再继续执行
                                    </div>
                                </div>
                                ) : (
                                <div className="form-group">
                                    <label>等待时间（秒）</label>
                                    <input type="number" min="1" max="86400" value={timerDuration}
                                        onChange={e => setTimerDuration(e.target.value)}
                                        style={{
                                            width: '100%', padding: '8px 10px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', background: 'var(--surface)',
                                            color: 'var(--text)', fontSize: 13
                                        }}/>
                                    <div style={{marginTop:6,fontSize:11,color:'var(--text-3)'}}>
                                        流程运行到此节点后，将等待指定秒数再继续执行（最大 86400 秒 = 24 小时）
                                    </div>
                                </div>
                                )}
                            </div>
                            <div style={{
                                display: 'flex', justifyContent: 'flex-end', gap: 8,
                                padding: '16px 20px', borderTop: '1px solid var(--border)'
                            }}>
                                <button className="btn" onClick={handleTimerCancel}>取消</button>
                                <button className="btn" onClick={handleTimerSave}><i className="bi bi-check-lg"/> 保存</button>
                            </div>
                        </div>
                    </div>
                )}

                {showLoopModal && (
                    <div style={{
                        position: 'fixed', inset: 0, zIndex: 1000,
                        background: 'rgba(0,0,0,0.25)', backdropFilter: 'blur(4px)',
                        display: 'flex', justifyContent: 'flex-end'
                    }} onClick={() => setShowLoopModal(false)}>
                        <div style={{
                            width: 420, height: '100%', background: 'var(--bg-surface)',
                            borderLeft: '1px solid var(--border)',
                            boxShadow: '-4px 0 24px rgba(0,0,0,0.1)',
                            display: 'flex', flexDirection: 'column',
                            animation: 'slideInRight 0.2s ease'
                        }} onClick={e => e.stopPropagation()}>
                            <div style={{
                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                padding: '16px 20px', borderBottom: '1px solid var(--border)'
                            }}>
                                <h3 style={{margin: 0, fontSize: 15, fontWeight: 700, color: 'var(--text)'}}>
                                    <i className="bi bi-arrow-repeat" style={{marginRight: 8, color: '#4ade80'}}/>循环节点
                                </h3>
                                <button className="btn-icon" onClick={() => setShowLoopModal(false)} style={{fontSize: 18}}>×</button>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', padding: '20px'}}>
                                <div className="form-group">
                                    <label>循环次数</label>
                                    <input type="number" min="1" max="100" value={loopCount}
                                        onChange={e => setLoopCount(Math.max(1, Math.min(100, Number(e.target.value) || 1)))}
                                        style={{
                                            width: '100%', padding: '8px 10px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', background: 'var(--surface)',
                                            color: 'var(--text)', fontSize: 13
                                        }}/>
                                    <div style={{marginTop:6,fontSize:11,color:'var(--text-3)'}}>
                                        指定循环执行的次数（1-100）
                                    </div>
                                </div>
                                <div className="form-group" style={{marginTop:16}}>
                                    <label>循环体 → 执行节点</label>
                                    <select value={loopTarget}
                                        onChange={e => setLoopTarget(e.target.value)}
                                        style={{
                                            width: '100%', padding: '8px 10px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', background: 'var(--surface)',
                                            color: 'var(--text)', fontSize: 13
                                        }}>
                                        <option value="">-- 请选择循环体节点 --</option>
                                        {nodes.filter(n => n.id !== loopNodeId && n.type !== 'start' && n.type !== 'end').map(n => (
                                            <option key={n.id} value={n.id}>{n.data?.label || n.id}</option>
                                        ))}
                                    </select>
                                </div>
                                <div className="form-group" style={{marginTop:16}}>
                                    <label>循环完成后 → 回到节点</label>
                                    <select value={loopBackTo}
                                        onChange={e => setLoopBackTo(e.target.value)}
                                        style={{
                                            width: '100%', padding: '8px 10px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', background: 'var(--surface)',
                                            color: 'var(--text)', fontSize: 13
                                        }}>
                                        <option value="">-- 不回到任何节点 --</option>
                                        {nodes.filter(n => n.id !== loopNodeId && n.type !== 'start' && n.type !== 'end').map(n => (
                                            <option key={n.id} value={n.id}>{n.data?.label || n.id}</option>
                                        ))}
                                    </select>
                                    <div style={{marginTop:6,fontSize:11,color:'var(--text-3)'}}>
                                        循环结束后将自动创建连线到该节点（形成闭环）
                                    </div>
                                </div>
                            </div>
                            <div style={{
                                display: 'flex', justifyContent: 'flex-end', gap: 8,
                                padding: '16px 20px', borderTop: '1px solid var(--border)'
                            }}>
                                <button className="btn" onClick={() => setShowLoopModal(false)}>取消</button>
                                <button className="btn" onClick={handleLoopSave}><i className="bi bi-check-lg"/> 保存</button>
                            </div>
                        </div>
                    </div>
                )}

                {showMissingParams && (
                    <div style={{
                        position: 'fixed', inset: 0, zIndex: 1100,
                        background: 'rgba(0,0,0,0.35)', backdropFilter: 'blur(4px)',
                        display: 'flex', alignItems: 'center', justifyContent: 'center'
                    }} onClick={() => setShowMissingParams(false)}>
                        <div style={{
                            width: 520, maxHeight: '70vh', background: 'var(--bg-surface)',
                            borderRadius: 12, boxShadow: '0 12px 48px rgba(0,0,0,0.2)',
                            display: 'flex', flexDirection: 'column',
                        }} onClick={e => e.stopPropagation()}>
                            <div style={{
                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                padding: '16px 20px', borderBottom: '1px solid var(--border)',
                            }}>
                                <h3 style={{margin: 0, fontSize: 15, fontWeight: 700, color: 'var(--text)'}}>
                                    <i className="bi bi-exclamation-triangle" style={{marginRight: 8, color: '#d97706'}}/>
                                    执行前确认参数
                                </h3>
                                <button className="btn-icon" onClick={() => setShowMissingParams(false)} style={{fontSize: 18}}>×</button>
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', padding: '16px 20px'}}>
                                {missingParams.map((mp, idx) => (
                                    <div key={idx} style={{
                                        marginBottom: 12, padding: 12, borderRadius: 8,
                                        background: 'var(--surface)', border: '1px solid var(--border-2)',
                                    }}>
                                        <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 6}}>
                                            <span style={{fontWeight: 600, color: 'var(--text)'}}>{mp.nodeLabel}</span>
                                            <span style={{margin: '0 6px'}}>/</span>
                                            <span>{mp.scriptName}</span>
                                        </div>
                                        <label style={{fontSize: 13, fontWeight: 500, color: 'var(--text)'}}>
                                            {mp.paramName}
                                            {mp.required ? <span style={{color: '#ef4444', marginLeft: 4}}>*</span> : <span style={{color: 'var(--text-3)', marginLeft: 6, fontSize: 12, fontWeight: 400}}>（选填）</span>}
                                        </label>
                                        <input type="text" value={mp.currentValue}
                                               onChange={e => {
                                                   const next = [...missingParams];
                                                   next[idx] = {...next[idx], currentValue: e.target.value};
                                                   setMissingParams(next);
                                               }}
                                               placeholder={mp.required ? `请输入${mp.paramName}` : `可选，输入${mp.paramName}`}
                                               style={{width:'100%',marginTop:4,padding:'7px 10px',borderRadius:6,border:'1px solid var(--border-2)',background:'var(--surface)',color:'var(--text)',fontSize:13,boxSizing:'border-box'}}/>
                                    </div>
                                ))}
                            </div>
                            <div style={{
                                display: 'flex', justifyContent: 'flex-end', gap: 8,
                                padding: '16px 20px', borderTop: '1px solid var(--border)',
                            }}>
                                <button className="btn" onClick={() => setShowMissingParams(false)}>取消</button>
                                <button className="btn btn-default" onClick={() => {
                                    const missingRequired = missingParams.filter(mp => mp.required && !String(mp.currentValue || '').trim());
                                    if (missingRequired.length > 0) {
                                        alert('请填写所有必填参数：' + missingRequired.map(m => m.paramName).join('、'));
                                        return;
                                    }
                                    setNodes(prev => {
                                        const updated = prev.map(n => {
                                            const mps = missingParams.filter(mp => mp.nodeId === n.id);
                                            if (mps.length === 0) return n;
                                            const env = {...n.data.env};
                                            mps.forEach(mp => { env[mp.paramId] = mp.currentValue; });
                                            return {...n, data: {...n.data, env}};
                                        });
                                        setShowMissingParams(false);
                                        setTimeout(() => saveAndExecute(updated), 50);
                                        return updated;
                                    });
                                }}>
                                    <i className="bi bi-play-fill"/> 继续执行
                                </button>
                            </div>
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
}
