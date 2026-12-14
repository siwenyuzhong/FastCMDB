import React, {useMemo, useRef, useState, useEffect} from 'react';

// 画布中模型卡片的固定尺寸（连线的锚点依赖这两个值）
const NODE_W = 100;
const NODE_H = 160;
const CANVAS_W = 2400;
const CANVAS_H = 1600;

export const OPERATORS = [
    {value: 'eq', label: '等于'},
    {value: 'ne', label: '不等于'},
    {value: 'contains', label: '包含'},
    {value: 'not_contains', label: '不包含'},
    {value: 'gt', label: '大于'},
    {value: 'ge', label: '大于等于'},
    {value: 'lt', label: '小于'},
    {value: 'le', label: '小于等于'},
];

const OP_LABELS = OPERATORS.reduce((acc, o) => ({...acc, [o.value]: o.label}), {});

const RELATION_TYPE_LABELS = {
    oneToOne: '一对一',
    oneToMany: '一对多',
    manyToOne: '多对一',
    manyToMany: '多对多',
};

const FIELD_TYPE_LABELS = {
    string: '字符串',
    number: '数字',
    float: '浮点数',
    boolean: '布尔值',
    date: '日期',
    datetime: '日期时间',
    text: '长文本',
    json: 'JSON',
    struct: '结构体',
    array: '数组',
    enum: '枚举',
    relation: '关联',
    password: '密码',
};

const SYS_FIELDS = ['status', 'createTime', 'creator'];

// 连线相关的可重置字段；节点筛选条件（filters）与连线无关，不要放进来
function relBase() {
    return {
        relation_field: '',
        relation_field_name: '',
        relation_type: '',
        relation_target_field: '',
        conditions: [],
        condition_logic: 'and',
    };
}

// 条件是否完整可执行：本端字段已选
const condValid = (c) => !!c && !!c.field;
const edgeConfigured = (n) => !!n && n.conditions && n.conditions.length > 0 && n.conditions.every(condValid);

// 筛选条件是否完整：字段已选且常量值非空
const filterValid = (f) => !!f && !!f.field && f.value !== '' && f.value != null;

// 兼容旧数据 / 后端返回：节点筛选条件标准化
function normalizeFilters(n) {
    if (!n || !Array.isArray(n.filters)) return [];
    return n.filters.map(f => ({
        field: f.field || '',
        field_label: f.field_label || f.field || '',
        operator: f.operator || 'eq',
        value: f.value != null ? String(f.value) : '',
    }));
}

function normalizeConditions(n) {
    if (n.conditions && n.conditions.length > 0) {
        return n.conditions.map(c => ({
            field: c.field || '',
            field_label: c.field_label || c.field || '',
            operator: c.operator || 'eq',
            target_field: c.target_field || '',
            target_label: c.target_label || '',
        }));
    }
    // 旧数据：单字段等值关联迁移为一条条件
    if (n.relation_field) {
        return [{
            field: n.relation_field,
            field_label: n.relation_field_name || n.relation_field,
            operator: 'eq',
            target_field: n.relation_target_field || '',
            target_label: '',
        }];
    }
    return [];
}

// 后端线性链路 -> 画布图结构（无坐标时自动横向排布）
export function chainToGraph(chain) {
    const nodes = (chain || [])
        .filter(n => n.model_id)
        .map((n, i) => ({
            key: `gn_${Date.now().toString(36)}_${i}_${Math.round(Math.random() * 1e4)}`,
            model_id: n.model_id,
            model_name: n.model_name || '',
            relation_field: n.relation_field || '',
            relation_field_name: n.relation_field_name || '',
            relation_type: n.relation_type || '',
            relation_target_field: n.relation_target_field || '',
            conditions: normalizeConditions(n),
            condition_logic: n.condition_logic === 'or' ? 'or' : 'and',
            filters: normalizeFilters(n),
            filter_logic: n.filter_logic === 'or' ? 'or' : 'and',
            x: n.x || 60 + i * (NODE_W + 150),
            y: n.y || 140,
        }));
    const edges = [];
    for (let i = 0; i < nodes.length - 1; i++) {
        edges.push({from: nodes[i].key, to: nodes[i + 1].key});
    }
    return {nodes, edges};
}

// 画布图结构 -> 后端线性链路（保存前校验 + 展平，兼容镜像旧单字段关联）
export function flattenGraph(g) {
    const nodes = g.nodes || [];
    if (nodes.length === 0) return {error: '请在画布中拖入模型，构建查询链路'};
    const outMap = {}, inMap = {};
    (g.edges || []).forEach(e => { outMap[e.from] = e.to; inMap[e.to] = e.from; });
    const roots = nodes.filter(n => !inMap[n.key]);
    if (roots.length === 0) return {error: '链路中存在环路，请检查连线'};
    if (roots.length > 1) return {error: `只能有一个起始模型，当前有 ${roots.length} 个未串联的模型，请依次连线`};
    const byKey = {};
    nodes.forEach(n => byKey[n.key] = n);
    const order = [];
    let cur = roots[0].key, guard = 0;
    while (cur) {
        const n = byKey[cur];
        if (!n || guard++ > nodes.length) return {error: '链路结构异常：存在环路或悬空连线'};
        order.push(n);
        cur = outMap[cur];
    }
    if (order.length !== nodes.length) {
        const missing = nodes.filter(n => !order.includes(n)).map(n => n.model_name || n.model_id).join('、');
        return {error: `模型「${missing}」尚未串联进链路，请依次拖动连线`};
    }
    for (let i = 0; i < order.length - 1; i++) {
        const n = order[i], t = order[i + 1];
        if (!edgeConfigured(n)) {
            return {error: `请配置「${n.model_name}」到「${t.model_name}」的关联条件（点击连线或节点，在右侧配置）`};
        }
    }
    const chain = order.map((n, i) => {
        const hasNext = i < order.length - 1;
        const conds = hasNext ? (n.conditions || []).filter(condValid) : [];
        const first = conds[0];
        return {
            model_id: n.model_id,
            model_name: n.model_name,
            // 兼容旧客户端：以第一条条件镜像单字段等值关联
            relation_field: first ? first.field : '',
            relation_field_name: first ? (first.field_label || first.field) : '',
            relation_type: hasNext ? (n.relation_type || '') : '',
            relation_target_field: first ? (first.target_field || '') : '',
            conditions: conds,
            condition_logic: n.condition_logic === 'or' ? 'or' : 'and',
            // 节点筛选条件对所有节点生效（含终点）
            filters: (n.filters || []).filter(filterValid),
            filter_logic: n.filter_logic === 'or' ? 'or' : 'and',
            x: n.x,
            y: n.y,
        };
    });
    return {chain};
}

const labelStyle = {fontSize: 12, color: 'var(--text-3)', marginBottom: 4, display: 'block'};


export default function ModelChainEditor({models, graph, onChange, meta, onPreview, fitSignal}) {
    const latest = useRef({models, graph, onChange});
    latest.current = {models, graph, onChange};
    const mutate = (fn) => {
        const {graph: g, onChange: cb} = latest.current;
        cb(fn(g));
    };

    const scrollRef = useRef(null);
    const contentRef = useRef(null);
    const relSecRef = useRef(null);   // 右面板「关联条件」区块，用于点击连线标识后滚动定位
    const keySeq = useRef(0);
    const genKey = () => `gn_${Date.now().toString(36)}_${keySeq.current++}`;

    const [search, setSearch] = useState('');
    const [selection, setSelection] = useState(null); // {type: 'node' | 'edge', key: 节点key}
    const [tempLink, setTempLink] = useState(null);    // {fromKey, x, y}
    const [filterDlg, setFilterDlg] = useState(null);  // 双击卡片：正在配置筛选条件的节点key
    const [centerTick, setCenterTick] = useState(0);    // 自增触发“视口居中到节点”，在状态提交后执行

    useEffect(() => {
        if (selection && !graph.nodes.some(n => n.key === selection.key)) setSelection(null);
    }, [graph, selection]);

    // 打开视图后（fitSignal 变化）把视口滚动到节点包围盒中心，
    // 避免保存时节点位于画布中部、打开时视口停在左上角而“看不到任何内容”
    useEffect(() => {
        if (fitSignal == null) return;
        setCenterTick(t => t + 1);
    }, [fitSignal]);

    const modelById = (id) => models.find(m => m.id === id || m.model_id === id);

    const filterFields = (modelId) => {
        const m = modelById(modelId);
        if (!m || !m.fields) return [];
        return m.fields.filter(f => !SYS_FIELDS.includes(String(f.name || '').trim()));
    };

    const outgoing = useMemo(() => {
        const map = {};
        graph.edges.forEach(e => map[e.from] = e.to);
        return map;
    }, [graph]);

    const incoming = useMemo(() => {
        const map = {};
        graph.edges.forEach(e => map[e.to] = e.from);
        return map;
    }, [graph]);

    const byKey = useMemo(() => {
        const map = {};
        graph.nodes.forEach(n => map[n.key] = n);
        return map;
    }, [graph]);

    const filteredModels = useMemo(() => {
        const q = search.trim().toLowerCase();
        if (!q) return models;
        return models.filter(m =>
            (m.name || '').toLowerCase().includes(q) || (m.model_id || '').toLowerCase().includes(q));
    }, [models, search]);

    // 画布尺寸随节点位置动态扩展，长链路对齐排布后不会被裁掉
    const contentW = useMemo(() => {
        const maxX = graph.nodes.reduce((m, n) => Math.max(m, (n.x || 0) + NODE_W), 0);
        return Math.max(CANVAS_W, maxX + 120);
    }, [graph.nodes]);
    const contentH = useMemo(() => {
        const maxY = graph.nodes.reduce((m, n) => Math.max(m, (n.y || 0) + NODE_H), 0);
        return Math.max(CANVAS_H, maxY + 120);
    }, [graph.nodes]);

    // ---------- 坐标换算 ----------
    const canvasPoint = (ev) => {
        const r = contentRef.current.getBoundingClientRect();
        return {x: ev.clientX - r.left, y: ev.clientY - r.top};
    };

    // ---------- 节点拖动 ----------
    // 拖拽期间只写本地 livePos（避免每帧同步父组件重渲染整页），抬起时一次性提交
    const liveRef = useRef({});
    const [livePos, setLivePos] = useState(null); // {key: {x, y}}

    const eff = (n) => (livePos && livePos[n.key]) || {x: n.x, y: n.y};

    const startNodeMove = (e, node) => {
        if (e.button !== 0) return;
        e.stopPropagation();
        const sx = e.clientX, sy = e.clientY, ox = node.x, oy = node.y;
        const key = node.key;
        let moved = false;
        const onMove = (ev) => {
            const dx = ev.clientX - sx, dy = ev.clientY - sy;
            if (!moved && Math.hypot(dx, dy) > 4) moved = true;
            if (!moved) return;
            const nx = Math.max(4, Math.min(contentW - NODE_W - 4, ox + dx));
            const ny = Math.max(4, Math.min(contentH - NODE_H - 4, oy + dy));
            liveRef.current[key] = {x: nx, y: ny};
            setLivePos(p => ({...(p || {}), [key]: {x: nx, y: ny}}));
        };
        const onUp = () => {
            window.removeEventListener('mousemove', onMove);
            window.removeEventListener('mouseup', onUp);
            const p = liveRef.current[key];
            delete liveRef.current[key];
            if (moved && p) {
                setLivePos(null);
                mutateNode(key, n => ({...n, x: p.x, y: p.y}));
            } else if (!moved) {
                setSelection({type: 'node', key});
            }
        };
        window.addEventListener('mousemove', onMove);
        window.addEventListener('mouseup', onUp);
    };

    // ---------- 画布空白处拖动平移 ----------
    const handleCanvasMouseDown = (e) => {
        if (e.button !== 0) return;
        setSelection(null);
        const sc = scrollRef.current;
        // 仅背景（滚动容器 / 内容层）触发平移；卡片、连线圆点等会阻止冒泡
        if (!sc || (e.target !== sc && e.target !== contentRef.current)) return;
        e.preventDefault();
        const sx = e.clientX, sy = e.clientY, sl = sc.scrollLeft, st = sc.scrollTop;
        let panning = false;
        const onMove = (ev) => {
            const dx = ev.clientX - sx, dy = ev.clientY - sy;
            if (!panning && Math.hypot(dx, dy) > 2) panning = true;
            if (!panning) return;
            sc.scrollLeft = sl - dx;
            sc.scrollTop = st - dy;
        };
        const onUp = () => {
            window.removeEventListener('mousemove', onMove);
            window.removeEventListener('mouseup', onUp);
        };
        window.addEventListener('mousemove', onMove);
        window.addEventListener('mouseup', onUp);
    };

    // 把视口滚动到所有节点的包围盒中心（需在状态提交后调用）
    const centerViewOnNodes = () => {
        const sc = scrollRef.current;
        const ns = latest.current.graph.nodes;
        if (!sc || !ns.length) return;
        const xs = ns.map(n => n.x), ys = ns.map(n => n.y);
        const cx = (Math.min(...xs) + Math.max(...xs) + NODE_W) / 2;
        const cy = (Math.min(...ys) + Math.max(...ys) + NODE_H) / 2;
        sc.scrollLeft = Math.max(0, cx - sc.clientWidth / 2);
        sc.scrollTop = Math.max(0, cy - sc.clientHeight / 2);
    };

    // 居中滚动必须在 React 完成 DOM 提交（新坐标 + 画布尺寸）之后执行，
    // 否则会按旧几何范围被钳制；effect 天然在提交后运行，再做一帧兜底。
    useEffect(() => {
        if (!centerTick) return;
        centerViewOnNodes();
        requestAnimationFrame(() => centerViewOnNodes());
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [centerTick]);

    // ---------- 连线拖动 ----------
    const startLink = (e, node) => {
        if (e.button !== 0) return;
        e.preventDefault();
        e.stopPropagation();
        const p0 = {x: node.x + NODE_W, y: node.y + NODE_H / 2};
        setTempLink({fromKey: node.key, x: p0.x, y: p0.y});
        const onMove = (ev) => {
            const p = canvasPoint(ev);
            setTempLink(t => t ? {...t, x: p.x, y: p.y} : t);
        };
        const onUp = (ev) => {
            window.removeEventListener('mousemove', onMove);
            window.removeEventListener('mouseup', onUp);
            const p = canvasPoint(ev);
            setTempLink(null);
            const g = latest.current.graph;
            const target = g.nodes.find(n =>
                n.key !== node.key &&
                p.x >= n.x - 12 && p.x <= n.x + NODE_W + 12 &&
                p.y >= n.y - 12 && p.y <= n.y + NODE_H + 12);
            if (target) completeLink(node.key, target.key);
        };
        window.addEventListener('mousemove', onMove);
        window.addEventListener('mouseup', onUp);
    };

    const completeLink = (fromKey, toKey) => {
        const g = latest.current.graph;
        if (fromKey === toKey) return;
        if (g.edges.some(e => e.from === fromKey)) {
            alert('一个模型只能有一条向外的连线，请先删除已有连线');
            return;
        }
        if (g.edges.some(e => e.to === toKey)) {
            alert('目标模型已被其他模型串联，每个模型只能有一个上游');
            return;
        }
        // 环路检查：从目标沿已有连线出发不应能回到源节点
        const outMap = {};
        g.edges.forEach(e => outMap[e.from] = e.to);
        let cur = toKey, guard = 0;
        while (outMap[cur]) {
            cur = outMap[cur];
            if (cur === fromKey) {
                alert('模型链路需保持线性串联，不能形成环');
                return;
            }
            if (guard++ > g.nodes.length) break;
        }
        mutate(prev => ({
            nodes: prev.nodes.map(n => n.key === fromKey
                ? {...n, ...relBase(), conditions: [{field: '', field_label: '', operator: 'eq', target_field: '', target_label: ''}]}
                : n),
            edges: [...prev.edges, {from: fromKey, to: toKey}],
        }));
        setSelection({type: 'edge', key: fromKey});
    };

    const deleteEdge = (fromKey) => {
        mutate(g => ({
            nodes: g.nodes.map(n => n.key === fromKey ? {...n, ...relBase()} : n),
            edges: g.edges.filter(e => e.from !== fromKey),
        }));
    };

    const deleteNode = (key) => {
        const g = latest.current.graph;
        const inFrom = g.edges.find(e => e.to === key)?.from;
        mutate(prev => ({
            nodes: prev.nodes.filter(n => n.key !== key).map(n => n.key === inFrom ? {...n, ...relBase()} : n),
            edges: prev.edges.filter(e => e.from !== key && e.to !== key),
        }));
        setSelection(null);
    };

    // 点击卡片底部「→ 模型」：选中这条连线，并把右面板滚动到关联条件配置区
    const openEdgeConfig = (fromKey) => {
        setSelection({type: 'edge', key: fromKey});
        requestAnimationFrame(() => requestAnimationFrame(() => {
            relSecRef.current && relSecRef.current.scrollIntoView({behavior: 'smooth', block: 'nearest'});
        }));
    };

    // ---------- 关联条件增删改 ----------
    const mutateNode = (nodeKey, fn) => {
        mutate(g => ({...g, nodes: g.nodes.map(n => n.key === nodeKey ? fn(n) : n)}));
    };

    const updateCondition = (nodeKey, index, patch) => {
        mutateNode(nodeKey, n => ({
            ...n,
            conditions: (n.conditions || []).map((c, i) => i === index ? {...c, ...patch} : c),
        }));
    };

    const addCondition = (nodeKey) => {
        mutateNode(nodeKey, n => ({
            ...n,
            conditions: [...(n.conditions || []), {field: '', field_label: '', operator: 'eq', target_field: '', target_label: ''}],
        }));
    };

    const removeCondition = (nodeKey, index) => {
        mutateNode(nodeKey, n => ({
            ...n,
            conditions: (n.conditions || []).filter((_, i) => i !== index),
        }));
    };

    const setLogic = (nodeKey, logic) => {
        mutateNode(nodeKey, n => ({...n, condition_logic: logic}));
    };

    // ---------- 模型库拖入 / 双击添加 ----------
    const placeNode = (m, x, y) => {
        const g = latest.current.graph;
        let nx = Math.max(8, x), ny = Math.max(8, y);
        while (g.nodes.some(n => Math.abs(n.x - nx) < 26 && Math.abs(n.y - ny) < 26)) {
            nx += 28;
            ny += 28;
        }
        mutate(prev => ({
            ...prev,
            nodes: [...prev.nodes, {key: genKey(), model_id: m.id, model_name: m.name, x: nx, y: ny, filters: [], filter_logic: 'and', ...relBase()}],
        }));
    };

    const handleDrop = (e) => {
        e.preventDefault();
        const id = e.dataTransfer.getData('text/plain');
        const m = modelById(id);
        if (!m) return;
        const p = canvasPoint(e);
        placeNode(m, p.x - NODE_W / 2, p.y - NODE_H / 2);
    };

    const addAtCenter = (m) => {
        const sc = scrollRef.current;
        const x = sc ? sc.scrollLeft + sc.clientWidth / 2 : 240;
        const y = sc ? sc.scrollTop + sc.clientHeight / 2 : 160;
        placeNode(m, x - NODE_W / 2, y - NODE_H / 2);
    };

    // ---------- 一键整理布局（等间距直线排布 + 居中显示） ----------
    const autoLayout = () => {
        const g0 = latest.current.graph;
        if (!g0.nodes.length) return;
        const outMap = {}, inSet = {};
        g0.edges.forEach(e => { outMap[e.from] = e.to; inSet[e.to] = true; });
        const keyMap = {};
        g0.nodes.forEach(n => keyMap[n.key] = n);
        const order = [];
        g0.nodes.filter(n => !inSet[n.key]).forEach(root => {
            let cur = root.key;
            while (cur && !order.some(o => o.key === cur)) {
                order.push(keyMap[cur]);
                cur = outMap[cur];
            }
        });
        g0.nodes.forEach(n => { if (!order.includes(n)) order.push(n); });

        // 统一间距：按整条链路中最长的连线标签计算，保证每条连线等长、
        // 标签完整落在空隙内不压卡片（与渲染处的 labelW 公式保持一致）
        let gap = 0;
        for (let i = 0; i < order.length - 1; i++) {
            const label = edgeSummary(order[i], order[i + 1]);
            gap = Math.max(gap, Math.max(56, label.length * 12 + 14) + 40);
        }
        gap = Math.min(360, Math.max(160, gap));
        const step = NODE_W + gap;
        const totalW = (order.length - 1) * step + NODE_W;
        const xStart = Math.max(40, (CANVAS_W - totalW) / 2);
        const yPos = Math.max(40, (CANVAS_H - NODE_H) / 2);
        mutate(g => ({
            ...g,
            nodes: g.nodes.map(n => {
                const idx = order.findIndex(o => o.key === n.key);
                return idx < 0 ? n : {...n, x: xStart + idx * step, y: yPos};
            }),
        }));
        // 等状态提交、画布尺寸扩展完成后再居中，避免滚动被钳制导致“偏了”
        setCenterTick(t => t + 1);
    };

    const clearCanvas = () => {
        if (!graph.nodes.length) return;
        if (!window.confirm('确定清空画布上的所有模型和连线吗？')) return;
        mutate(() => ({nodes: [], edges: []}));
        setSelection(null);
    };

    // ---------- 状态栏：当前链路顺序 ----------
    const nodeShortName = (n) => n ? (n.model_name || n.model_id) : '?';

    const chainOrder = useMemo(() => {
        const roots = graph.nodes.filter(n => !incoming[n.key]);
        if (graph.nodes.length > 0 && roots.length !== 1) return null;
        if (roots.length === 0) return [];
        const order = [];
        let cur = roots[0], guard = 0;
        while (cur) {
            if (guard++ > graph.nodes.length) return null;
            order.push(nodeShortName(cur));
            cur = byKey[outgoing[cur.key]] || null;
        }
        return order.length === graph.nodes.length ? order : null;
    }, [graph, incoming, outgoing, byKey]);

    const fieldLabelOf = (modelId, field) => {
        if (!field) return field;
        const m = modelById(modelId);
        const f = m && (m.fields || []).find(x => x.name === field);
        return f ? (f.label || f.name) : field;
    };

    const edgeSummary = (n, targetNode) => {
        const conds = (n.conditions || []).filter(condValid);
        if (!conds.length) return '未配置关联';
        const logic = n.condition_logic === 'or' ? '任一' : '同时';
        if (conds.length === 1) {
            const c = conds[0];
            const tgt = c.target_field
                ? (c.target_label || (targetNode && fieldLabelOf(targetNode.model_id, c.target_field)) || c.target_field)
                : '实例ID';
            return `${c.field_label || c.field} ${OP_LABELS[c.operator] || ''} ${tgt}`;
        }
        return `${conds.length}个条件·${logic}满足`;
    };

    // ---------- 渲染：连线 ----------
    const edgeEls = graph.edges.map(edge => {
        const a = byKey[edge.from], b = byKey[edge.to];
        if (!a || !b) return null;
        const pa = eff(a), pb = eff(b);
        const p1 = {x: pa.x + NODE_W, y: pa.y + NODE_H / 2};
        const p2 = {x: pb.x, y: pb.y + NODE_H / 2};
        const dx = Math.max(50, Math.abs(p2.x - p1.x) / 2);
        const d = `M ${p1.x} ${p1.y} C ${p1.x + dx} ${p1.y}, ${p2.x - dx} ${p2.y}, ${p2.x} ${p2.y}`;
        const mid = {x: (p1.x + p2.x) / 2, y: (p1.y + p2.y) / 2};
        const selected = selection?.type === 'edge' && selection.key === edge.from;
        const configured = edgeConfigured(a);
        const label = edgeSummary(a, b);
        const color = configured ? (selected ? 'var(--text-2)' : 'rgba(100,116,139,0.8)') : '#f59e0b';
        const labelW = Math.max(56, label.length * 12 + 14);
        return (
            <g key={`edge_${edge.from}`}>
                {/* 加宽的透明命中区域，方便点击连线 */}
                <path
                    d={d}
                    fill="none"
                    stroke="transparent"
                    strokeWidth={16}
                    style={{pointerEvents: 'stroke', cursor: 'pointer'}}
                    onMouseDown={e => {
                        if (e.button !== 0) return;
                        e.stopPropagation();
                        setSelection({type: 'edge', key: edge.from});
                    }}
                />
                <path
                    d={d}
                    fill="none"
                    stroke={color}
                    strokeWidth={selected ? 2.5 : 2}
                    strokeDasharray={configured ? undefined : '6 4'}
                />
                <g style={{pointerEvents: 'none'}}>
                    <rect
                        x={mid.x - labelW / 2} y={mid.y - 10}
                        width={labelW} height={20} rx={4}
                        fill="var(--surface)" stroke={color} strokeWidth={1} opacity={0.92}
                    />
                    <text
                        x={mid.x} y={mid.y + 4}
                        textAnchor="middle" fontSize={11}
                        fill={configured ? 'var(--text-2)' : '#f59e0b'}
                    >{label}</text>
                </g>
            </g>
        );
    });

    const tempEdgeEl = (() => {
        if (!tempLink) return null;
        const a = byKey[tempLink.fromKey];
        if (!a) return null;
        const pa = eff(a);
        const p1 = {x: pa.x + NODE_W, y: pa.y + NODE_H / 2};
        const dx = Math.max(50, Math.abs(tempLink.x - p1.x) / 2);
        const d = `M ${p1.x} ${p1.y} C ${p1.x + dx} ${p1.y}, ${tempLink.x - dx} ${tempLink.y}, ${tempLink.x} ${tempLink.y}`;
        return <path d={d} fill="none" stroke="var(--text-2)" strokeWidth={2} strokeDasharray="6 4"/>;
    })();

    // ---------- 渲染：选中配置 ----------
    const selNode = selection ? byKey[selection.key] : null;
    const selTargetKey = selNode ? outgoing[selNode.key] : null;
    const selTargetNode = selTargetKey ? byKey[selTargetKey] : null;
    const selInKey = selNode ? incoming[selNode.key] : null;
    const selInNode = selInKey ? byKey[selInKey] : null;
    const selSrcFields = selNode ? filterFields(selNode.model_id) : [];
    const selTgtFields = selTargetNode ? filterFields(selTargetNode.model_id) : [];
    const selConds = selNode ? (selNode.conditions || []) : [];
    const selFilters = selNode ? (selNode.filters || []).filter(filterValid) : [];
    const selModelFields = selNode ? ((modelById(selNode.model_id) || {}).fields || []) : [];
    // 只有明确选中「连线」（点连线或卡片底部「→ 模型」）才展示两模型关联配置表单；
    // 单击卡片本体则只展示字段与筛选信息
    const showEdgeForm = selection?.type === 'edge' && !!selTargetNode;
    const filterSummary = (n) => {
        const fs = (n.filters || []).filter(filterValid);
        if (!fs.length) return '';
        const logic = n.filter_logic === 'or' ? '或' : '且';
        return fs.map(f => `${f.field_label || f.field} ${OP_LABELS[f.operator] || ''} ${f.value}`).join(` ${logic} `);
    };

    return (
        <div style={{flex: 1, display: 'flex', gap: 12, minWidth: 0, minHeight: 420}}>
            {/* 左栏：视图基础信息 + 模型库 */}
            <div style={{
                width: 244, flexShrink: 0,
                display: 'flex', flexDirection: 'column',
                border: '1px solid var(--border-2)', borderRadius: 8,
                background: 'var(--surface-2)', overflow: 'hidden',
            }}>
                {meta && (
                    <div style={{
                        padding: 10, borderBottom: '1px solid var(--border-2)',
                        display: 'flex', flexDirection: 'column', gap: 10, flexShrink: 0,
                    }}>{meta}</div>
                )}
                <div style={{padding: 10, borderBottom: '1px solid var(--border-2)', flexShrink: 0}}>
                    <div style={{fontSize: 13, fontWeight: 600, marginBottom: 8}}>
                        <i className="bi bi-boxes" style={{marginRight: 4}}/>模型库
                    </div>
                    <input
                        type="text"
                        placeholder="搜索模型..."
                        value={search}
                        onChange={e => setSearch(e.target.value)}
                        className="mce-control"
                    />
                </div>
                <div style={{flex: 1, overflowY: 'auto', padding: 8, display: 'flex', flexDirection: 'column', gap: 6}}>
                    {filteredModels.length === 0 ? (
                        <div style={{padding: 16, textAlign: 'center', fontSize: 12, color: 'var(--text-3)'}}>
                            没有匹配的模型
                        </div>
                    ) : filteredModels.map(m => (
                        <div
                            key={m.id}
                            draggable
                            onDragStart={e => {
                                e.dataTransfer.setData('text/plain', m.id);
                                e.dataTransfer.effectAllowed = 'copy';
                            }}
                            onDoubleClick={() => addAtCenter(m)}
                            title="拖拽到右侧画布，或双击添加"
                            style={{
                                display: 'flex', alignItems: 'center', gap: 8,
                                padding: '8px 10px', borderRadius: 6,
                                border: '1px solid var(--border-2)',
                                background: 'var(--surface)',
                                cursor: 'grab', fontSize: 13,
                                userSelect: 'none',
                            }}
                        >
                            <i className="bi bi-box-seam" style={{color: 'var(--text-2)', flexShrink: 0}}/>
                            <div style={{minWidth: 0}}>
                                <div style={{
                                    overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
                                    fontWeight: 500,
                                }}>{m.name}</div>
                                <div style={{
                                    fontSize: 11, color: 'var(--text-3)',
                                    overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
                                }}>{m.model_id || m.id}</div>
                            </div>
                        </div>
                    ))}
                </div>
            </div>

            {/* 中间：画布 */}
            <div style={{
                flex: 1, minWidth: 0,
                display: 'flex', flexDirection: 'column',
                border: '1px solid var(--border-2)', borderRadius: 8,
                background: 'var(--surface)', overflow: 'hidden',
            }}>
                <div style={{
                    flexShrink: 0, padding: '6px 12px',
                    borderBottom: '1px solid var(--border-2)',
                    display: 'flex', alignItems: 'center', gap: 8,
                    fontSize: 12, color: 'var(--text-3)',
                }}>
                    <span>
                        <i className="bi bi-hand-index-thumb" style={{marginRight: 4}}/>
                        拖动卡片调整位置 · 空白处拖动平移画布 · 右侧圆点拖出连线 · 单击看字段 · 双击配筛选 · 「→ 模型」配关联
                    </span>
                    <div style={{flex: 1}}/>
                    <button className="btn btn-sm" onClick={autoLayout} title="按链路顺序整理节点位置，并居中显示">
                        <i className="bi bi-magic"/> 一键对齐
                    </button>
                    <button
                        className="btn btn-sm"
                        onClick={() => onPreview && onPreview()}
                        title="校验链路配置并按当前关联条件查询，预览实际结果"
                    >
                        <i className="bi bi-eye"/> 预览
                    </button>
                    <button className="btn btn-sm" onClick={clearCanvas} style={{color: '#ef4444'}}>
                        <i className="bi bi-eraser"/> 清空
                    </button>
                </div>

                <div
                    ref={scrollRef}
                    onDragOver={e => e.preventDefault()}
                    onDrop={handleDrop}
                    onMouseDown={handleCanvasMouseDown}
                    style={{
                        flex: 1, overflow: 'auto', position: 'relative', minHeight: 0,
                        background: 'var(--surface-2)',
                        // 禁用浏览器滚动锚定，避免几何变更后视口被自动补偿到错误位置
                        overflowAnchor: 'none',
                    }}
                >
                    <div
                        ref={contentRef}
                        style={{
                            position: 'relative',
                            width: contentW, height: contentH,
                            cursor: 'grab',
                            backgroundImage: 'radial-gradient(var(--border-2) 1px, transparent 1px)',
                            backgroundSize: '20px 20px',
                        }}
                    >
                        <svg
                            width={contentW} height={contentH}
                            style={{position: 'absolute', left: 0, top: 0, pointerEvents: 'none', overflow: 'visible'}}
                        >
                            {edgeEls}
                            {tempEdgeEl}
                        </svg>

                        {graph.nodes.map(n => {
                            const hasOut = !!outgoing[n.key];
                            const hasIn = !!incoming[n.key];
                            const configured = !hasOut || edgeConfigured(n);
                            const targetNode = hasOut ? byKey[outgoing[n.key]] : null;
                            const selected = selection?.type === 'node' && selection.key === n.key;
                            const edgeSelected = selection?.type === 'edge' && selection.key === n.key;
                            const isStart = !hasIn && graph.nodes.length > 1;
                            const nFilters = (n.filters || []).filter(filterValid);
                            const p = eff(n);
                            const cls = ['mce-node'];
                            if (isStart) cls.push('mce-node-start');
                            if (selected || edgeSelected) cls.push('mce-selected');
                            if (!configured) cls.push('mce-warn');
                            return (
                                <div
                                    key={n.key}
                                    className={cls.join(' ')}
                                    onMouseDown={e => startNodeMove(e, n)}
                                    onClick={e => e.stopPropagation()}
                                    onDoubleClick={e => { e.stopPropagation(); setFilterDlg(n.key); }}
                                    style={{left: p.x, top: p.y, width: NODE_W, height: NODE_H}}
                                >
                                    {/* 上游入口圆点 */}
                                    <div className={`mce-port mce-port-in${hasIn ? ' mce-port-active' : ''}`}/>
                                    {/* 下游出口圆点（拖出连线） */}
                                    <div
                                        className={`mce-port mce-port-out${hasOut ? ' mce-port-active' : ''}`}
                                        onMouseDown={e => startLink(e, n)}
                                        onClick={e => e.stopPropagation()}
                                        title="按住拖到目标模型上，建立关联连线"
                                    />
                                    {isStart && <span className="mce-node-badge">起点</span>}
                                    {nFilters.length > 0 && (
                                        <span className="mce-node-filter-badge" title={`筛选条件：${filterSummary(n)}`}>
                                            <i className="bi bi-funnel-fill"/> {nFilters.length}
                                        </span>
                                    )}
                                    <span
                                        className="mce-node-close"
                                        onClick={e => { e.stopPropagation(); deleteNode(n.key); }}
                                        onMouseDown={e => e.stopPropagation()}
                                        title="删除该模型"
                                    >
                                        <i className="bi bi-x-lg"/>
                                    </span>
                                    <div className="mce-node-icon">
                                        <i className="bi bi-box-seam"/>
                                    </div>
                                    <div className="mce-node-name" title={n.model_name || n.model_id}>
                                        {n.model_name || n.model_id}
                                    </div>
                                    <div className="mce-node-id" title={n.model_id || ''}>
                                        {n.model_id || '—'}
                                    </div>
                                    <div className="mce-node-foot">
                                        {hasOut ? (
                                            configured ? (
                                                <span
                                                    style={{color: 'var(--text-2)', cursor: 'pointer'}}
                                                    title={`${edgeSummary(n, targetNode)} → ${nodeShortName(targetNode)}\n点击配置两个模型之间的关联条件`}
                                                    onMouseDown={e => e.stopPropagation()}
                                                    onClick={e => { e.stopPropagation(); openEdgeConfig(n.key); }}
                                                >
                                                    <i className="bi bi-link-45deg"/> → {nodeShortName(targetNode)}
                                                </span>
                                            ) : (
                                                <span
                                                    style={{color: '#f59e0b', cursor: 'pointer'}}
                                                    title={`待配置关联条件 → ${nodeShortName(targetNode)}，点击进行配置`}
                                                    onMouseDown={e => e.stopPropagation()}
                                                    onClick={e => { e.stopPropagation(); openEdgeConfig(n.key); }}
                                                >
                                                    <i className="bi bi-exclamation-triangle"/> 待配置
                                                </span>
                                            )
                                        ) : hasIn ? (
                                            <span title="链路终点"><i className="bi bi-flag"/> 终点</span>
                                        ) : (
                                            <span title="拖右侧圆点连接下一模型"><i className="bi bi-plug"/> 待连接</span>
                                        )}
                                    </div>
                                </div>
                            );
                        })}
                    </div>

                    {graph.nodes.length === 0 && (
                        <div style={{
                            position: 'absolute', inset: 0,
                            display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center',
                            gap: 8, color: 'var(--text-3)', fontSize: 13, pointerEvents: 'none',
                        }}>
                            <i className="bi bi-diagram-3" style={{fontSize: 42, opacity: 0.4}}/>
                            <div>从左侧「模型库」拖拽模型到画布，开始编排查询链路</div>
                            <div style={{fontSize: 12}}>拖动卡片右侧圆点到另一张卡片，即可建立关联连线</div>
                        </div>
                    )}
                </div>

                <div style={{
                    flexShrink: 0, padding: '6px 12px',
                    borderTop: '1px solid var(--border-2)',
                    fontSize: 12, color: 'var(--text-3)',
                    display: 'flex', alignItems: 'center', gap: 12, overflow: 'hidden',
                }}>
                    <span>节点 {graph.nodes.length}</span>
                    <span>连线 {graph.edges.length}</span>
                    {chainOrder ? (
                        <span style={{color: 'var(--text-2)', fontWeight: 500, whiteSpace: 'nowrap'}} title="保存后将按此顺序生成查询链路">
                            链路：{chainOrder.join(' → ')}
                        </span>
                    ) : graph.nodes.length > 1 ? (
                        <span style={{color: '#f59e0b', whiteSpace: 'nowrap'}}>提示：需将所有模型连成一条从起点到终点的链路</span>
                    ) : null}
                </div>
            </div>

            {/* 右侧：条件配置面板 */}
            <div style={{
                width: 300, flexShrink: 0,
                border: '1px solid var(--border-2)', borderRadius: 8,
                background: 'var(--surface-2)',
                overflowY: 'auto', padding: 12,
                display: 'flex', flexDirection: 'column', gap: 12,
            }}>
                {!selNode ? (
                    <div style={{fontSize: 12, color: 'var(--text-3)', lineHeight: 1.8, padding: '4px 2px'}}>
                        <div style={{fontWeight: 600, fontSize: 13, color: 'var(--text-2)', marginBottom: 6}}>
                            <i className="bi bi-cursor" style={{marginRight: 4}}/>配置面板
                        </div>
                        · <b>单击卡片</b>：查看模型字段与筛选摘要；<b>点「→ 模型」或连线</b>：配置两模型关联条件<br/>
                        · <b>双击卡片</b>：弹窗配置本模型筛选条件（先过滤再关联）<br/>
                        · 关联条件支持任意两个字段比较：等于 / 不等于 / 包含 / 大于 等，可多个组合<br/>
                        · 拖动节点可调整位置，「一键对齐」按链路排序
                    </div>
                ) : (
                    <>
                        <div>
                            <div style={{display: 'flex', alignItems: 'center', gap: 6, marginBottom: 6}}>
                                <i className="bi bi-box-seam" style={{color: 'var(--text-2)'}}/>
                                <strong style={{fontSize: 14, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                    {nodeShortName(selNode)}
                                </strong>
                            </div>
                            <div style={{fontSize: 11, color: 'var(--text-3)'}}>{selNode.model_id}</div>
                            <div style={{display: 'flex', gap: 4, marginTop: 6, flexWrap: 'wrap'}}>
                                {!incoming[selNode.key] && <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, background: 'rgba(16,185,129,0.12)', color: '#10b981', border: '1px solid rgba(16,185,129,0.35)'}}>起点</span>}
                                {!outgoing[selNode.key] && <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, background: 'var(--surface)', color: 'var(--text-3)', border: '1px solid var(--border-2)'}}>终点</span>}
                                {selInNode && (
                                    <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, background: 'var(--surface)', color: 'var(--text-2)', border: '1px solid var(--border-2)'}}>
                                        上游：{nodeShortName(selInNode)}
                                    </span>
                                )}
                                {selNode.relation_type && (
                                    <span style={{fontSize: 10, padding: '2px 6px', borderRadius: 4, background: 'var(--surface)', color: 'var(--text-3)', border: '1px solid var(--border-2)'}}>
                                        {RELATION_TYPE_LABELS[selNode.relation_type] || selNode.relation_type}
                                    </span>
                                )}
                            </div>
                        </div>

                        {showEdgeForm ? (
                            <div
                                ref={relSecRef}
                                style={{
                                borderTop: '1px solid var(--border-2)', paddingTop: 10,
                                display: 'flex', flexDirection: 'column', gap: 10,
                            }}>
                                <div style={{fontSize: 12, fontWeight: 600}}>
                                    <i className="bi bi-link-45deg" style={{marginRight: 4}}/>
                                    关联条件：<span style={{color: 'var(--text-3)'}}>→ {nodeShortName(selTargetNode)}</span>
                                </div>

                                {/* 多条件组合逻辑 */}
                                {selConds.length > 1 && (
                                    <div style={{display: 'flex', gap: 6}}>
                                        {[{v: 'and', t: '同时满足 (AND)'}, {v: 'or', t: '命中即满足 (OR)'}].map(opt => (
                                            <button
                                                key={opt.v}
                                                className="btn btn-sm"
                                                onClick={() => setLogic(selNode.key, opt.v)}
                                                style={{
                                                    flex: 1, fontSize: 12, padding: '4px 6px',
                                                    background: (selNode.condition_logic || 'and') === opt.v ? 'var(--text)' : 'var(--surface)',
                                                    color: (selNode.condition_logic || 'and') === opt.v ? 'var(--surface)' : 'var(--text-2)',
                                                    border: `1px solid ${(selNode.condition_logic || 'and') === opt.v ? 'var(--text)' : 'var(--border-2)'}`,
                                                }}
                                            >{opt.t}</button>
                                        ))}
                                    </div>
                                )}

                                {/* 条件列表 */}
                                {selConds.map((c, idx) => {
                                    const prevLogicBadge = idx > 0
                                        ? ((selNode.condition_logic || 'and') === 'or' ? '或' : '且')
                                        : null;
                                    return (
                                        <div key={idx}>
                                            {prevLogicBadge && (
                                                <div style={{textAlign: 'center', fontSize: 11, color: 'var(--text-2)', fontWeight: 600, margin: '4px 0'}}>
                                                    {prevLogicBadge}
                                                </div>
                                            )}
                                            <div style={{
                                                border: '1px solid var(--border-2)', borderRadius: 8,
                                                padding: 10, background: 'var(--surface)',
                                                display: 'flex', flexDirection: 'column', gap: 6,
                                            }}>
                                                <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center'}}>
                                                    <span style={{fontSize: 11, color: 'var(--text-3)'}}>条件 {idx + 1}</span>
                                                    <span
                                                        onClick={() => removeCondition(selNode.key, idx)}
                                                        title="删除该条件"
                                                        style={{cursor: 'pointer', color: '#ef4444', fontSize: 12, padding: '0 2px'}}
                                                    >
                                                        <i className="bi bi-trash-fill"/>
                                                    </span>
                                                </div>
                                                <div>
                                                    <label style={labelStyle}>本端字段（{nodeShortName(selNode)}）</label>
                                                    <select
                                                        value={c.field}
                                                        onChange={e => {
                                                            const f = selSrcFields.find(x => x.name === e.target.value);
                                                            updateCondition(selNode.key, idx, {
                                                                field: e.target.value,
                                                                field_label: f ? (f.label || f.name) : e.target.value,
                                                            });
                                                        }}
                                                        className="mce-control"
                                                    >
                                                        <option value="">-- 选择本端字段 --</option>
                                                        {selSrcFields.map(f => (
                                                            <option key={f.name} value={f.name}>
                                                                {f.label || f.name} [{FIELD_TYPE_LABELS[f.type] || f.type}]（{f.name}）
                                                            </option>
                                                        ))}
                                                    </select>
                                                </div>
                                                <div>
                                                    <label style={labelStyle}>比较方式</label>
                                                    <select
                                                        value={c.operator || 'eq'}
                                                        onChange={e => updateCondition(selNode.key, idx, {operator: e.target.value})}
                                                        className="mce-control"
                                                    >
                                                        {OPERATORS.map(o => (
                                                            <option key={o.value} value={o.value}>{o.label}</option>
                                                        ))}
                                                    </select>
                                                </div>
                                                <div>
                                                    <label style={labelStyle}>对端字段（{nodeShortName(selTargetNode)}）</label>
                                                    <select
                                                        value={c.target_field || ''}
                                                        onChange={e => {
                                                            const f = selTgtFields.find(x => x.name === e.target.value);
                                                            updateCondition(selNode.key, idx, {
                                                                target_field: e.target.value,
                                                                target_label: f ? (f.label || f.name) : '',
                                                            });
                                                        }}
                                                        className="mce-control"
                                                    >
                                                        <option value="">-- 按实例 ID 匹配 --</option>
                                                        {selTgtFields.map(f => (
                                                            <option key={f.name} value={f.name}>
                                                                {f.label || f.name} [{FIELD_TYPE_LABELS[f.type] || f.type}]（{f.name}）
                                                            </option>
                                                        ))}
                                                    </select>
                                                </div>
                                            </div>
                                        </div>
                                    );
                                })}

                                <button
                                    className="btn btn-sm"
                                    onClick={() => addCondition(selNode.key)}
                                    style={{display: 'flex', alignItems: 'center', gap: 4, alignSelf: 'flex-start'}}
                                >
                                    <i className="bi bi-plus-circle"/> 添加条件
                                </button>

                                <button
                                    className="btn btn-sm"
                                    style={{color: '#ef4444', alignSelf: 'flex-start'}}
                                    onClick={() => deleteEdge(selNode.key)}
                                >
                                    <i className="bi bi-x-circle"/> 删除连线
                                </button>
                            </div>
                        ) : null}

                        {!showEdgeForm && !selTargetNode && (
                            <div style={{
                                borderTop: '1px solid var(--border-2)', paddingTop: 10,
                                fontSize: 12, color: 'var(--text-3)', lineHeight: 1.8,
                            }}>
                                该模型当前没有下游连线。<br/>
                                拖动卡片<b style={{color: 'var(--text-2)'}}>右侧圆点</b>到目标模型即可建立关联；若作为链路终点则无需配置。
                            </div>
                        )}

                        {!showEdgeForm && selTargetNode && (
                            <div style={{borderTop: '1px solid var(--border-2)', paddingTop: 10}}>
                                <div
                                    onClick={() => openEdgeConfig(selNode.key)}
                                    title="点击配置两个模型之间的关联条件"
                                    style={{
                                        display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer',
                                        fontSize: 11.5, padding: '6px 8px', borderRadius: 6,
                                        border: '1px solid var(--border-2)', background: 'var(--surface)',
                                    }}
                                >
                                    <i className="bi bi-link-45deg" style={{color: 'var(--text-2)', flexShrink: 0}}/>
                                    <span style={{minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', color: 'var(--text-2)'}} title={edgeSummary(selNode, selTargetNode)}>
                                        {edgeSummary(selNode, selTargetNode)}
                                    </span>
                                    <span style={{flex: 1}}/>
                                    <span style={{color: 'var(--text-2)', fontSize: 11, flexShrink: 0}}>
                                        关联配置 <i className="bi bi-chevron-right"/>
                                    </span>
                                </div>
                            </div>
                        )}

                        {!showEdgeForm && (
                            <>
                        {/* 节点筛选条件摘要 */}
                        <div style={{
                            borderTop: '1px solid var(--border-2)', paddingTop: 10,
                            display: 'flex', flexDirection: 'column', gap: 8,
                        }}>
                            <div style={{display: 'flex', alignItems: 'center'}}>
                                <div style={{fontSize: 12, fontWeight: 600}}>
                                    <i className="bi bi-funnel" style={{marginRight: 4}}/>筛选条件<span style={{color: 'var(--text-3)', fontWeight: 400}}>（本模型实例）</span>
                                </div>
                                <div style={{flex: 1}}/>
                                <button className="btn btn-sm" onClick={() => setFilterDlg(selNode.key)} style={{fontSize: 12}}>
                                    <i className="bi bi-sliders"/> 配置
                                </button>
                            </div>
                            {selFilters.length ? (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 4}}>
                                    {selFilters.map((f, idx) => (
                                        <div key={idx} style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                            {idx > 0 && (
                                                <span style={{fontSize: 10, color: 'var(--text-3)', fontWeight: 600, flexShrink: 0, width: 14, textAlign: 'center'}}>
                                                    {selNode.filter_logic === 'or' ? '或' : '且'}
                                                </span>
                                            )}
                                            <div style={{
                                                flex: 1, minWidth: 0, fontSize: 11, padding: '4px 8px', borderRadius: 6,
                                                background: 'rgba(245,158,11,0.08)', border: '1px solid rgba(245,158,11,0.3)', color: 'var(--text-2)',
                                                overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
                                            }} title={filterSummary(selNode)}>
                                                {f.field_label || f.field} {OP_LABELS[f.operator] || ''} {f.value}
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            ) : (
                                <div style={{fontSize: 11, color: 'var(--text-3)', lineHeight: 1.7}}>
                                    未配置：本模型全部有效实例参与关联。双击卡片可先过滤再关联。
                                </div>
                            )}
                        </div>

                        {/* 模型全部字段 */}
                        <div style={{
                            borderTop: '1px solid var(--border-2)', paddingTop: 10,
                            display: 'flex', flexDirection: 'column', gap: 6,
                        }}>
                            <div style={{fontSize: 12, fontWeight: 600}}>
                                <i className="bi bi-list-columns" style={{marginRight: 4}}/>模型字段
                                <span style={{color: 'var(--text-3)', fontWeight: 400}}>（{selModelFields.length}）</span>
                            </div>
                            <div style={{display: 'flex', flexDirection: 'column', gap: 4, maxHeight: 200, overflowY: 'auto'}}>
                                {selModelFields.map(f => (
                                    <div key={f.name} style={{
                                        display: 'flex', alignItems: 'center', gap: 6,
                                        fontSize: 11, padding: '4px 8px', borderRadius: 6,
                                        background: 'var(--surface)', border: '1px solid var(--border-2)',
                                    }}>
                                        <span style={{minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontWeight: 500}} title={f.label || f.name}>
                                            {f.label || f.name}
                                        </span>
                                        <span style={{
                                            color: 'var(--text-3)', flexShrink: 0, maxWidth: 96,
                                            overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
                                            fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
                                        }} title={f.name}>{f.name}</span>
                                        <span style={{flex: 1}}/>
                                        <span style={{fontSize: 10, color: 'var(--text-3)', flexShrink: 0}}>
                                            {FIELD_TYPE_LABELS[f.type] || f.type}
                                        </span>
                                    </div>
                                ))}
                                {!selModelFields.length && (
                                    <div style={{fontSize: 11, color: 'var(--text-3)'}}>该模型暂无字段定义</div>
                                )}
                            </div>
                        </div>
                            </>
                        )}

                        <div style={{borderTop: '1px solid var(--border-2)', paddingTop: 10, marginTop: 'auto'}}>
                            <button
                                className="btn btn-sm"
                                style={{color: '#fff', background: '#ef4444', border: 'none'}}
                                onClick={() => deleteNode(selNode.key)}
                            >
                                <i className="bi bi-trash-fill"/> 删除该模型节点
                            </button>
                        </div>
                    </>
                )}
            </div>

            {filterDlg && byKey[filterDlg] && (
                <NodeFilterDialog
                    key={filterDlg}
                    node={byKey[filterDlg]}
                    fields={((modelById(byKey[filterDlg].model_id) || {}).fields || [])}
                    onClose={() => setFilterDlg(null)}
                    onSave={(filters, logic) => {
                        mutateNode(filterDlg, n => ({...n, filters, filter_logic: logic}));
                        setFilterDlg(null);
                    }}
                />
            )}
        </div>
    );
}

// ---------- 节点筛选条件配置弹窗（双击模型卡片打开） ----------
function NodeFilterDialog({node, fields, onClose, onSave}) {
    const [draft, setDraft] = useState(() => ({
        filters: normalizeFilters(node),
        logic: node.filter_logic === 'or' ? 'or' : 'and',
    }));

    const upd = (i, patch) => setDraft(d => ({
        ...d,
        filters: d.filters.map((f, idx) => idx === i ? {...f, ...patch} : f),
    }));
    const addRow = () => setDraft(d => ({...d, filters: [...d.filters, {field: '', field_label: '', operator: 'eq', value: ''}]}));
    const rmRow = (i) => setDraft(d => ({...d, filters: d.filters.filter((_, idx) => idx !== i)}));

    const validCount = draft.filters.filter(filterValid).length;

    return (
        <div
            onMouseDown={onClose}
            style={{
                position: 'fixed', inset: 0, zIndex: 10001,
                background: 'rgba(15, 23, 42, 0.45)',
                display: 'flex', alignItems: 'center', justifyContent: 'center',
            }}
        >
            <div
                onMouseDown={e => e.stopPropagation()}
                style={{
                    width: 480, maxWidth: '92vw', maxHeight: '78vh',
                    display: 'flex', flexDirection: 'column',
                    background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12,
                    boxShadow: '0 24px 64px rgba(0, 0, 0, 0.28)',
                }}
            >
                <div style={{
                    padding: '12px 16px', borderBottom: '1px solid var(--border-2)',
                    display: 'flex', alignItems: 'center', gap: 8, flexShrink: 0,
                }}>
                    <i className="bi bi-funnel-fill" style={{color: '#f59e0b'}}/>
                    <strong style={{fontSize: 14, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                        筛选条件 · {node.model_name || node.model_id}
                    </strong>
                    <div style={{flex: 1}}/>
                    <span onClick={onClose} title="关闭" style={{cursor: 'pointer', color: 'var(--text-3)', padding: '2px 6px', fontSize: 16}}>
                        <i className="bi bi-x-lg"/>
                    </span>
                </div>

                <div style={{padding: 14, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 10, minHeight: 0}}>
                    <div style={{
                        fontSize: 11.5, color: 'var(--text-3)', lineHeight: 1.7,
                        padding: '8px 10px', borderRadius: 8,
                        background: 'var(--surface-2)', border: '1px solid var(--border-2)',
                    }}>
                        查询时会先用下面的条件（字段 与 常量值 比较）过滤本模型实例，命中的实例再参与链路关联。
                        注：仅「数据状态」为有效的实例参与查询。
                    </div>

                    {draft.filters.length > 1 && (
                        <div style={{display: 'flex', gap: 6}}>
                            {[{v: 'and', t: '同时满足 (AND)'}, {v: 'or', t: '命中即满足 (OR)'}].map(opt => (
                                <button
                                    key={opt.v}
                                    className="btn btn-sm"
                                    onClick={() => setDraft(d => ({...d, logic: opt.v}))}
                                    style={{
                                        flex: 1, fontSize: 12, padding: '4px 6px',
                                        background: draft.logic === opt.v ? 'var(--text)' : 'var(--surface)',
                                        color: draft.logic === opt.v ? 'var(--surface)' : 'var(--text-2)',
                                        border: `1px solid ${draft.logic === opt.v ? 'var(--text)' : 'var(--border-2)'}`,
                                    }}
                                >{opt.t}</button>
                            ))}
                        </div>
                    )}

                    {draft.filters.map((f, idx) => {
                        const fdef = fields.find(x => x.name === f.field);
                        return (
                            <div key={idx} style={{
                                border: '1px solid var(--border-2)', borderRadius: 8, padding: 10,
                                background: 'var(--surface)', display: 'flex', flexDirection: 'column', gap: 6,
                            }}>
                                <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center'}}>
                                    <span style={{fontSize: 11, color: 'var(--text-3)'}}>
                                        {idx === 0 ? '条件 1' : `${draft.logic === 'or' ? '或' : '且'} 条件 ${idx + 1}`}
                                    </span>
                                    <span
                                        onClick={() => rmRow(idx)}
                                        title="删除该条件"
                                        style={{cursor: 'pointer', color: '#ef4444', fontSize: 12, padding: '0 2px'}}
                                    >
                                        <i className="bi bi-trash-fill"/>
                                    </span>
                                </div>
                                <div>
                                    <label style={labelStyle}>字段</label>
                                    <select
                                        value={f.field}
                                        className="mce-control"
                                        onChange={e => {
                                            const nf = fields.find(x => x.name === e.target.value);
                                            upd(idx, {field: e.target.value, field_label: nf ? (nf.label || nf.name) : e.target.value});
                                        }}
                                    >
                                        <option value="">-- 选择字段 --</option>
                                        {fields.map(fd => (
                                            <option key={fd.name} value={fd.name}>
                                                {fd.label || fd.name} [{FIELD_TYPE_LABELS[fd.type] || fd.type}]（{fd.name}）
                                            </option>
                                        ))}
                                    </select>
                                </div>
                                <div style={{display: 'flex', gap: 8}}>
                                    <div style={{width: 132, flexShrink: 0}}>
                                        <label style={labelStyle}>比较方式</label>
                                        <select
                                            value={f.operator || 'eq'}
                                            className="mce-control"
                                            onChange={e => upd(idx, {operator: e.target.value})}
                                        >
                                            {OPERATORS.map(o => (
                                                <option key={o.value} value={o.value}>{o.label}</option>
                                            ))}
                                        </select>
                                    </div>
                                    <div style={{flex: 1, minWidth: 0}}>
                                        <label style={labelStyle}>值（常量）</label>
                                        <input
                                            type="text"
                                            className="mce-control"
                                            value={f.value}
                                            placeholder={fdef && fdef.type === 'boolean' ? 'true / false' : '输入要匹配的值'}
                                            onChange={e => upd(idx, {value: e.target.value})}
                                        />
                                    </div>
                                </div>
                            </div>
                        );
                    })}

                    <button
                        className="btn btn-sm"
                        onClick={addRow}
                        style={{display: 'flex', alignItems: 'center', gap: 4, alignSelf: 'flex-start'}}
                    >
                        <i className="bi bi-plus-circle"/> 添加筛选条件
                    </button>
                </div>

                <div style={{
                    padding: '12px 14px', borderTop: '1px solid var(--border-2)',
                    display: 'flex', alignItems: 'center', gap: 8, flexShrink: 0,
                }}>
                    {draft.filters.length > validCount && (
                        <span style={{fontSize: 11, color: '#f59e0b'}}>
                            <i className="bi bi-exclamation-triangle" style={{marginRight: 4}}/>
                            未填完整的行保存时会被忽略
                        </span>
                    )}
                    <div style={{flex: 1}}/>
                    <button className="btn btn-sm" onClick={onClose}>取消</button>
                    <button
                        className="btn btn-sm btn-primary"
                        onClick={() => onSave(draft.filters.filter(filterValid), draft.logic)}
                    >
                        保存筛选（{validCount}）
                    </button>
                </div>
            </div>
        </div>
    );
}
