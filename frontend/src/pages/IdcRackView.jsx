import React, {memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState} from 'react';

const U_DEFAULT = 42;

// 稳定的空默认值：解构时直接写 [] / {} 会在每次渲染生成新引用，
// 导致 buildRackData 的 useMemo 在任意 state 更新后全部重算（开门/返回卡顿的根因）
const EMPTY_LIST = [];
const EMPTY_OBJ = {};

const MACHINE_LABELS = {
    name: '名称', server_type: '服务器类型', region: '区域', environment: '环境',
    status: '状态', management_ip: '管理IP', out_of_band_ip: '带外IP', brand: '品牌',
    server_model: '服务器型号', os_version: '系统版本',
    serial_number: '序列号', asset_number: '资产编号', warranty_start: '维保开始日期',
    warranty_end: '维保结束日期', start_u_position: '起始U位', occupied_u_count: '占用U数',
    rack_name: '所属机柜', cpu_name: 'CPU名称', cpu_model: 'CPU型号',
    cpu_frequency: 'CPU频率', physical_cores: '物理核心数', logical_cores: '逻辑核心数',
    memory_size_gb: '内存大小(GB)',
};

const STATUS_TEXT = {g: '在线', a: '告警', r: '离线', off: '未知'};

// 名称旁在用圆点的悬浮文案：在线/告警视为在用，离线/未知视为未在用
const IN_USE_TEXT = {g: '在用 · 在线', a: '在用 · 告警', r: '未在用 · 离线', off: '未在用 · 未知'};

const D3_STATUS_ONLINE_RE = /在线|运行|正常|启用|开机|online|running|active/i;
const D3_STATUS_OFFLINE_RE = /离线|故障|停机|停用|关机|下线|异常|offline|down|error/i;

function classifyServerStatus(value) {
    const s = String(value || '').trim().toLowerCase();
    if (!s) return 'off';
    if (/在线|运行|正常|启用|开机|在线中|online|running|active/.test(s)) return 'g';
    if (/警告|告警|预警|维护|warning|warn/.test(s)) return 'a';
    if (/离线|故障|停机|停用|关机|下线|异常|offline|down|error|fail/.test(s)) return 'r';
    return 'off';
}

function getServerStatus(machine) {
    return classifyServerStatus(machine && machine.status);
}

/* ───────── 端口状态识别 ─────────
   交换机端口用 state=UP/DOWN，防火墙端口用 link=true/false 或 status 布尔。
   统一归一为 up / down / unknown，驱动「绿色闪烁 / 红色常亮」。 */
function getPortUp(port) {
    const d = (port && port.data) || port || {};
    if (d.state !== undefined && d.state !== null && String(d.state).trim() !== '') {
        const s = String(d.state).trim().toLowerCase();
        if (s === 'up' || s === 'online' || s === '启用' || s === '开启') return true;
        if (s === 'down' || s === 'offline' || s === '停用' || s === '关闭') return false;
    }
    if (d.link !== undefined && d.link !== null && String(d.link).trim() !== '') {
        const s = String(d.link).trim().toLowerCase();
        if (s === 'true' || s === '1' || s === 'up' || s === 'yes') return true;
        if (s === 'false' || s === '0' || s === 'down' || s === 'no') return false;
    }
    if (typeof d.status === 'boolean') return d.status;
    if (typeof d.status === 'string') {
        const s = d.status.trim().toLowerCase();
        if (s === 'true' || s === '1') return true;
        if (s === 'false' || s === '0') return false;
    }
    return null;
}

// 端口在实例中的展示名：优先 name，其次常见别名字段
function getPortName(port) {
    const d = (port && port.data) || port || {};
    for (const k of ['name', 'port_name', 'label', 'interface', 'display_name']) {
        if (d[k] !== undefined && d[k] !== null && String(d[k]).trim() !== '') return String(d[k]);
    }
    return port?.id ? '端口 ' + String(port.id).slice(0, 8) : '端口';
}

/* ───────── 设备类型识别 ─────────
   返回 server / switch / router / firewall / waf / wlc / sec / storage / patch 之一。
   模型映射模式（物理资产绑定模型）下按字段优先级逐个匹配：
   「设备类型」→「规格」→「设备型号」，命中即返回；
   都未命中再兜底拼接内置字段与名称做关键词启发式匹配。 */
const DEVICE_KIND_PATTERNS = [
    ['patch',   /配线架|理线架|patch\s*panel|patchpanel|配线|跳线架/i],
    ['wlc',     /无线控制器|无线控制|wireless\s*controller|\bwlc\b|ap管理|无线网|ac管理|无线\s*ac\b|无线\s*ap\b|无线接入/i],
    ['waf',     /\bwaf\b|web应用防火墙|应用防火墙|应用防护|网页防护/i],
    ['firewall',/防火墙|firewall|utm|安全网关|下一代防火墙|ngfw/i],
    ['sec',     /安全设备|上网行为|日志审计|运维审计|堡垒机|\bvpn\b|态势感知|入侵检测|\bips\b|\bids\b|终端安全|数据防泄漏|\bdlp\b|负载均衡|应用交付|\badc\b|\bslb\b|安全/i],
    ['router',  /路由器|router|三层交换|核心路由|边界路由/i],
    ['switch',  /交换机|switch|以太网交换|光纤交换|汇聚交换|接入交换|核心交换/i],
    ['storage', /存储|storage|磁盘阵列|san|nas|集中存储|阵列柜|磁带库/i],
    ['server',  /服务器|server|刀片|机架式|塔式|物理机|虚拟机|主机|cpu|至强|poweredge|proliant/i],
];

function matchDeviceKind(text) {
    if (!text) return null;
    for (const [kind, re] of DEVICE_KIND_PATTERNS) {
        if (re.test(String(text))) return kind;
    }
    return null;
}

// 在模型字段里按标签找第一个含指定关键词的字段值（如「设备类型」）
function modelFieldValue(modelFields, machine, ...labelKeys) {
    if (!modelFields || !modelFields.length) return '';
    for (const lb of labelKeys) {
        const f = modelFields.find(x => String(x.label || x.key || '').includes(lb));
        if (f) {
            const v = machine[f.key];
            if (v !== undefined && v !== null && String(v).trim() !== '') return String(v);
        }
    }
    return '';
}

function classifyDeviceKind(machine, modelFields) {
    if (!machine) return 'server';
    // 优先级 1：模型「设备类型」字段；2：「规格」；3：「设备型号」
    for (const v of [
        modelFieldValue(modelFields, machine, '设备类型'),
        modelFieldValue(modelFields, machine, '规格'),
        modelFieldValue(modelFields, machine, '设备型号', '型号'),
    ]) {
        const k = matchDeviceKind(v);
        if (k) return k;
    }
    // 兜底：内置字段 + 品牌 + 名称拼接匹配（自由文本无枚举时的启发式）
    const text = [machine.device_category, machine.server_type, machine.server_model,
        machine.brand, machine.name].filter(Boolean).map(v => String(v)).join(' ');
    return matchDeviceKind(text) || 'server';
}

function parsePositiveInt(v, fallback) {
    const n = parseInt(v, 10);
    return Number.isFinite(n) && n > 0 ? n : fallback;
}

function readLS(key, fallback) {
    try {
        const v = localStorage.getItem(key);
        return v === null || v === '' ? fallback : v;
    } catch {
        return fallback;
    }
}

function writeLS(key, val) {
    try {
        localStorage.setItem(key, val);
    } catch {
    }
}

/* 读取 JSON 序列化的存档值并统一成字符串，便于与名称/ID 直接比较 */
function readLSJson(key) {
    try {
        const v = localStorage.getItem(key);
        if (v === null || v === '') return '';
        const parsed = JSON.parse(v);
        return parsed === null || parsed === undefined ? '' : String(parsed);
    } catch {
        return '';
    }
}

function buildRackData(racks, machines, rackPositions = {}, modelFields = null) {
    // 按配置的位置序号升序排列，未配置位置的机柜保持原始顺序
    const getPosNum = (rack) => {
        if (!rack) return Infinity;
        const idKey = rack.id !== undefined && rack.id !== null ? String(rack.id) : '';
        const nameKey = (rack.idc_name || '') + ':::' + (rack.name || '');
        const numVal = (v) => {
            if (v !== undefined && v !== null && v !== '') {
                const n = Number(v);
                if (!isNaN(n) && isFinite(n)) return n;
            }
            return null;
        };
        return numVal(rackPositions[nameKey])
            ?? numVal(idKey ? rackPositions[idKey] : null)
            ?? numVal(rackPositions[rack.name || ''])
            ?? numVal(rack.position)
            ?? Infinity;
    };

    const sorted = [...racks]
        .map((rack, origIdx) => ({rack, origIdx, posNum: getPosNum(rack)}))
        .sort((a, b) => (a.posNum !== b.posNum ? a.posNum - b.posNum : a.origIdx - b.origIdx));

    return sorted.map(({rack, posNum}) => {
        const rackMachines = machines.filter(m =>
            String(m.rack_name || '').trim() === String(rack.name || '').trim()
        );
        const totalU = parsePositiveInt(rack.rack_u_count, U_DEFAULT);
        // U 位裁剪：越界的设备按机柜总 U 数截断，避免渲染溢出
        const slots = rackMachines.map(m => {
            const startU = Math.min(Math.max(parsePositiveInt(m.start_u_position, 1), 1), totalU);
            const count = Math.min(parsePositiveInt(m.occupied_u_count, 1), totalU - startU + 1);
            return {machine: m, startU, count, kind: classifyDeviceKind(m, modelFields)};
        }).sort((a, b) => a.startU - b.startU);

        const occupied = new Set();
        slots.forEach(s => {
            for (let i = 0; i < s.count; i++) occupied.add(s.startU + i);
        });

        return {
            ...rack,
            slots,
            totalU,
            posNum,
            usedU: occupied.size,
            freeU: totalU - occupied.size,
            usage: totalU ? occupied.size / totalU : 0,
            totalMachines: rackMachines.length,
            online: rackMachines.filter(m => getServerStatus(m) === 'g').length,
            warning: rackMachines.filter(m => getServerStatus(m) === 'a').length,
            offline: rackMachines.filter(m => getServerStatus(m) === 'r').length,
        };
    });
}

/* ───────────────────────── 设备详情侧栏（双击字段可编辑） ───────────────────────── */

// 枚举选项兼容字符串或 {value,label} 两种写法
function normalizeD3EnumOption(opt) {
    if (opt && typeof opt === 'object') {
        const value = opt.value !== undefined && opt.value !== null ? String(opt.value) : String(opt.label ?? '');
        const label = opt.label !== undefined && opt.label !== null ? String(opt.label) : value;
        return {value, label};
    }
    const s = String(opt ?? '');
    return {value: s, label: s};
}

const D3_NUM_TYPES = new Set(['number', 'integer', 'int', 'float']);

function d3ToInputValue(raw) {
    if (raw === null || raw === undefined) return '';
    if (typeof raw === 'boolean') return String(raw);
    return String(raw);
}

// 内置（非模型）模式下按字段名推断编辑器类型
function d3BuiltinType(key) {
    if (['start_u_position', 'occupied_u_count', 'physical_cores', 'logical_cores', 'memory_size_gb'].includes(key)) return 'number';
    if (['warranty_start', 'warranty_end'].includes(key)) return 'date';
    return 'text';
}

function MachineSidePanel({machine, customFieldDefs, modelFields, labelMap, onFieldSave, ports, portModels}) {
    const [editing, setEditing] = useState(null);
    const [draft, setDraft] = useState('');
    const [saving, setSaving] = useState(false);
    const [editError, setEditError] = useState('');
    const [openPortId, setOpenPortId] = useState(null);

    const machineKey = machine ? (machine.id ?? machine.name) : null;
    useEffect(() => {
        setEditing(null);
        setEditError('');
        setSaving(false);
        setOpenPortId(null);
    }, [machineKey]);

    if (!machine) {
        return (
            <div className="d3-sidepanel d3-sidepanel-empty">
                <i className="bi bi-hand-index-thumb" style={{fontSize: '2rem', color: '#334155', marginBottom: '0.5rem'}}/>
                <div style={{color: '#475569', fontSize: '0.85rem'}}>点击机柜中的设备查看详情</div>
            </div>
        );
    }

    const defs = customFieldDefs || [];
    const canEdit = typeof onFieldSave === 'function';

    const readRaw = (f) => (f.get ? f.get(machine) : machine[f.key]);

    const startEdit = (f) => {
        if (!canEdit || saving || editing === f.key) return;
        const raw = readRaw(f);
        if (raw !== null && raw !== undefined && typeof raw === 'object') {
            setEditError('「' + f.label + '」是多值字段，暂不支持在此编辑');
            return;
        }
        setEditError('');
        setDraft(d3ToInputValue(raw));
        setEditing(f.key);
    };

    const cancelEdit = () => {
        setEditing(null);
        setEditError('');
    };

    const commitEdit = async (f) => {
        if (saving) return;
        let value;
        if (f.type === 'boolean') value = draft === 'true';
        else if (D3_NUM_TYPES.has(f.type)) {
            if (draft === '') value = null;
            else {
                const n = Number(draft);
                if (!Number.isFinite(n)) {
                    setEditError('请输入有效数字');
                    return;
                }
                value = n;
            }
        } else value = draft;
        setSaving(true);
        setEditError('');
        try {
            await onFieldSave(machine, f.key, value, {custom: !!f.custom});
            setEditing(null);
        } catch (e) {
            setEditError(String(e?.message || e || '保存失败'));
        } finally {
            setSaving(false);
        }
    };

    // 统一渲染一个字段：默认展示值，双击后换成编辑控件
    const renderField = (f, displayNode, valueStyle) => {
        const editingNow = editing === f.key;
        let control = null;
        if (editingNow) {
            const opts = (f.options || []).map(normalizeD3EnumOption).filter(o => o.value !== '');
            const onKey = (e) => {
                if (e.key === 'Enter') {
                    e.preventDefault();
                    commitEdit(f);
                } else if (e.key === 'Escape') {
                    e.preventDefault();
                    cancelEdit();
                }
            };
            if (f.type === 'boolean') {
                control = (
                    <select autoFocus value={draft} onChange={e => setDraft(e.target.value)} onKeyDown={onKey}>
                        <option value="true">有效</option>
                        <option value="false">无效</option>
                    </select>
                );
            } else if (opts.length > 0) {
                const known = opts.some(o => o.value === draft);
                control = (
                    <select autoFocus value={known ? draft : ''} onChange={e => setDraft(e.target.value)} onKeyDown={onKey}>
                        <option value="">（空）</option>
                        {opts.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
                    </select>
                );
            } else {
                const inputType = D3_NUM_TYPES.has(f.type) ? 'number' : f.type === 'date' ? 'date' : 'text';
                control = (
                    <input autoFocus type={inputType} value={draft} placeholder={f.type === 'ip' ? '如 10.0.0.1' : ''}
                           onChange={e => setDraft(e.target.value)} onKeyDown={onKey}/>
                );
            }
        }
        return (
            <div key={f.key}
                 className={`d3-sp-field${canEdit && !editingNow ? ' d3-sp-field--editable' : ''}${editingNow ? ' d3-sp-field--editing' : ''}`}
                 onDoubleClick={canEdit ? () => startEdit(f) : undefined}
                 title={canEdit && !editingNow ? '双击编辑' : undefined}>
                <span className="d3-sp-label">{f.label}</span>
                {editingNow ? (
                    <span className="d3-sp-editor">
                        {control}
                        <button className="d3-sp-editor-btn" title="保存（Enter）" disabled={saving}
                                onClick={() => commitEdit(f)}>
                            <i className={`bi ${saving ? 'bi-arrow-repeat is-spin' : 'bi-check-lg'}`}/>
                        </button>
                        <button className="d3-sp-editor-btn" title="取消（Esc）" onClick={cancelEdit}>
                            <i className="bi bi-x-lg"/>
                        </button>
                    </span>
                ) : (
                    <span className="d3-sp-value" style={valueStyle || {}}>{displayNode}</span>
                )}
            </div>
        );
    };

    const editErrorNode = editError
        ? <div className="d3-sp-edit-error"><i className="bi bi-exclamation-triangle"/> {editError}</div>
        : null;

    const portList = Array.isArray(ports) ? ports : [];
    const activePort = openPortId ? portList.find(p => String(p.id) === String(openPortId)) : null;

    // 端口按物理序号排序，仿真真实交换机面板（千兆口在前，万兆上联口在后）
    const portSeq = (p) => {
        const n = getPortName(p);
        const m = n.match(/(\d+)\s*$/);
        return (/^xg/i.test(n) ? 1000 : 0) + (m ? parseInt(m[1], 10) : 0);
    };
    const orderedPorts = [...portList].sort((a, b) => portSeq(a) - portSeq(b));
    const upCount = portList.filter(p => getPortUp(p) === true).length;

    // 仿真设备端口区块：一块真实交换机前面板，端口可点击查看/编辑详情
    const portsSection = portList.length > 0 ? (
        <div className="d3-sp-ports">
            <div className="d3-sp-ports-head">
                <span><i className="bi bi-ethernet"/> 设备端口 <em>{portList.length}</em></span>
                <span className="d3-sp-ports-legend">
                    <i className="rv-port-led rv-port-led--up"/> UP {upCount}
                    <i className="rv-port-led rv-port-led--down"/> DOWN {portList.length - upCount}
                </span>
            </div>
            <div className="d3-sp-device">
                <div className="d3-sp-device-head">
                    <span className="d3-sp-device-ear"><i/><i/></span>
                    <span className="d3-sp-device-brand">{machine.server_model || machine.model || machine.brand || 'NETWORK SWITCH'}</span>
                    <span className="d3-sp-device-leds"><i/><i/><i/></span>
                    <span className="d3-sp-device-ear"><i/><i/></span>
                </div>
                <div className="d3-sp-device-ports">
                    {orderedPorts.map((p, i) => {
                        const up = getPortUp(p);
                        const cls = up === true ? 'up' : up === false ? 'down' : 'unknown';
                        const sel = String(openPortId) === String(p.id);
                        return (
                            <button key={p.id} type="button"
                                    className={`d3-sp-rj45 d3-sp-rj45--${cls}${sel ? ' selected' : ''}`}
                                    title={`${getPortName(p)} · ${up === true ? 'UP' : up === false ? 'DOWN' : '未知'}`}
                                    onClick={() => setOpenPortId(prev => String(prev) === String(p.id) ? null : p.id)}>
                                <span className="d3-sp-rj45-num">{i + 1}</span>
                                <span className="d3-sp-rj45-jack"><i/></span>
                                <span className="d3-sp-rj45-led"/>
                            </button>
                        );
                    })}
                </div>
            </div>
            <div className="d3-sp-device-foot"><i className="bi bi-info-circle"/> 点击任意端口查看完整信息</div>
        </div>
    ) : null;

    // 端口详情弹窗：点击端口后以浮层展示该端口模型的全部字段，不占用侧栏高度
    const portDetailNode = activePort ? (() => {
        const data = activePort.data || {};
        const meta = (portModels && portModels[activePort.model_id]) || {};
        const fields = Array.isArray(meta.fields) ? meta.fields : [];
        const up = getPortUp(activePort);
        // 端口字段值渲染：
        // 1) 布尔值统一显示为「有效/无效」，绿色/红色
        // 2) 状态类文本 UP/在线 → 绿色，DOWN/离线 → 红色
        const displayVal = (val) => {
            if (val === null || val === undefined || val === '') return '-';
            if (val === true || val === false || val === 'true' || val === 'false') {
                const b = val === true || val === 'true';
                return <span className={`d3-port-bool ${b ? 'd3-port-bool--true' : 'd3-port-bool--false'}`}>{b ? '有效' : '无效'}</span>;
            }
            if (typeof val === 'object') { try { return JSON.stringify(val); } catch { return String(val); } }
            const text = String(val);
            const s = text.trim();
            if (/^(up|online|启用|开启|在线|正常)$/i.test(s)) {
                return <span className="d3-port-bool d3-port-bool--true">{text}</span>;
            }
            if (/^(down|offline|停用|关闭|离线|异常)$/i.test(s)) {
                return <span className="d3-port-bool d3-port-bool--false">{text}</span>;
            }
            return text;
        };
        return (
            <div className="d3-port-modal-mask" onMouseDown={e => { if (e.target === e.currentTarget) setOpenPortId(null); }}>
                <div className="d3-port-modal" role="dialog" aria-modal="true" aria-label="端口详情"
                     tabIndex={-1} ref={el => { if (el) el.focus(); }}
                     onKeyDown={e => { if (e.key === 'Escape') setOpenPortId(null); }}>
                    <div className="d3-sp-port-detail-head">
                        <span><i className="bi bi-ethernet"/> {getPortName(activePort)}
                            <em className={up === true ? 'up' : up === false ? 'down' : 'unknown'}>
                                {up === true ? 'UP' : up === false ? 'DOWN' : '未知'}
                            </em>
                        </span>
                        <button type="button" title="关闭" onClick={() => setOpenPortId(null)}><i className="bi bi-x-lg"/></button>
                    </div>
                    <div className="d3-sp-port-detail-grid">
                        {fields.length > 0
                            ? fields.map(f => (
                                <div className="d3-sp-field" key={f.name}>
                                    <span className="d3-sp-label">{f.label || f.name}</span>
                                    <span className="d3-sp-value">{displayVal(data[f.name])}</span>
                                </div>
                            ))
                            : Object.entries(data).filter(([k]) => !k.startsWith('_')).map(([k, v]) => (
                                <div className="d3-sp-field" key={k}>
                                    <span className="d3-sp-label">{k}</span>
                                    <span className="d3-sp-value">{displayVal(v === null || v === undefined ? '-' : v)}</span>
                                </div>
                            ))}
                    </div>
                </div>
            </div>
        );
    })() : null;

    // 模型映射模式：按模型字段顺序展示真实数据，不再显示内置固定字段
    if (modelFields && modelFields.length > 0) {
        return (
            <div className="d3-sidepanel">
                <div className="d3-sidepanel-header">
                    <div className="d3-sidepanel-title">
                        <i className="bi bi-cpu" style={{color: '#00d4ff'}}/> {machine.name}
                    </div>
                    {canEdit && <div className="d3-sp-edit-hint"><i className="bi bi-pencil-square"/> 双击字段值即可编辑，保存后模型数据自动更新</div>}
                </div>
                <div className="d3-sidepanel-body">
                    {portsSection}
                    <div className="d3-sp-grid">
                        {modelFields.map(f => {
                            const raw = machine[f.key];
                            let display;
                            if (raw === true || raw === 'true') display = '有效';
                            else if (raw === false || raw === 'false') display = '无效';
                            else if (raw === null || raw === undefined || raw === '') display = '-';
                            else if (Array.isArray(raw)) display = raw.map(x => (x && typeof x === 'object' ? JSON.stringify(x) : String(x))).join('、') || '-';
                            else if (typeof raw === 'object') {
                                try {
                                    display = JSON.stringify(raw);
                                } catch {
                                    display = String(raw);
                                }
                            } else display = String(raw);
                            const s = display.trim();
                            let content = display;
                            let extraStyle = {};
                            if (f.type === 'ip' && display !== '-') {
                                content = (
                                    <span style={{display: 'inline-flex', alignItems: 'center', gap: 6}}>
                                        <i className="bi bi-globe2"/>
                                        {display}
                                    </span>
                                );
                            } else if (D3_STATUS_ONLINE_RE.test(s) && !D3_STATUS_OFFLINE_RE.test(s)) {
                                extraStyle = {color: '#16a34a', fontWeight: 600};
                            } else if (D3_STATUS_OFFLINE_RE.test(s)) {
                                extraStyle = {color: '#dc2626', fontWeight: 600};
                            }
                            return renderField(
                                {key: f.key, label: labelMap?.[f.key] || f.label, type: f.type, options: f.enumOptions || []},
                                content, extraStyle
                            );
                        })}
                    </div>
                    {editErrorNode}
                </div>
                {portDetailNode}
            </div>
        );
    }

    const fields = Object.keys(MACHINE_LABELS).map(k => ({
        key: k,
        label: labelMap?.[k] || MACHINE_LABELS[k],
        type: d3BuiltinType(k),
        options: [],
    }));
    const customFields = defs.map(d => ({
        key: d.field_key,
        label: labelMap?.[d.field_key] || d.field_label,
        type: 'text',
        options: [],
        custom: true,
        get: (m) => (m.custom_fields || {})[d.field_key],
    }));

    return (
        <div className="d3-sidepanel">
            <div className="d3-sidepanel-header">
                <div className="d3-sidepanel-title">
                    <i className="bi bi-cpu" style={{color: '#00d4ff'}}/> {machine.name}
                </div>
                {canEdit && <div className="d3-sp-edit-hint"><i className="bi bi-pencil-square"/> 双击字段值即可编辑，保存后模型数据自动更新</div>}
            </div>
            <div className="d3-sidepanel-body">
                {portsSection}
                <div className="d3-sp-grid">
                    {fields.map(f => {
                        const raw = machine[f.key];
                        const val = (raw === true || raw === 'true') ? '有效' : (raw === false || raw === 'false') ? '无效' : raw;
                        const display = val === null || val === undefined || val === '' ? '-' : String(val);
                        const statusColor = f.key === 'status'
                            ? (display === '在线' ? '#16a34a' : display === '离线' ? '#dc2626' : '')
                            : '';
                        const brandBadge = f.key === 'brand' && display !== '-';
                        const envBadge = f.key === 'environment'
                            ? (display === '生产' ? 'red' : display === '测试' ? 'yellow' : display === '开发' ? 'blue' : '')
                            : '';
                        let content = display;
                        if (brandBadge) content = <span className="d3-brand-badge">{display}</span>;
                        if (envBadge) content = <span className={`idc-badge no-bg ${envBadge}`}>{display}</span>;
                        return renderField(f, content, statusColor ? {color: statusColor, fontWeight: 600} : {});
                    })}
                    {customFields.map(f => {
                        const rawVal = readRaw(f);
                        const val = (rawVal === true || rawVal === 'true') ? '有效' : (rawVal === false || rawVal === 'false') ? '无效' : rawVal;
                        const display = val === null || val === undefined || val === '' ? '-' : String(val);
                        return renderField(f, display, {});
                    })}
                </div>
                {editErrorNode}
            </div>
            {portDetailNode}
        </div>
    );
}

/* ───────────────────────── 机柜内部 U 位渲染 ───────────────────────── */

function UnitLeds({status, seed, dense}) {
    const delay = `${((seed % 9) * 0.21).toFixed(2)}s`;
    return (
        <span className={`rv-leds${dense ? ' rv-leds--dense' : ''}`}>
            <i className={`rv-led rv-led--p ${status}`} style={{animationDelay: delay}}/>
            {status !== 'off' && (
                <i className={`rv-led rv-led--a ${status}`} style={{animationDelay: `${((seed % 5) * 0.13).toFixed(2)}s`}}/>
            )}
        </span>
    );
}

/* 真实端口窄带：机柜详情视角下每个设备只显示少量端口灯，避免 50+ 端口挤满机柜。
   绿色闪烁=UP（有真实数据），红色常亮=DOWN/未知不闪。每个灯 title 携带端口名。 */
function PortStrip({ports, max = 12}) {
    if (!ports || ports.length === 0) return null;
    const shown = ports.slice(0, max);
    return (
        <span className="rv-port-strip" title={`共 ${ports.length} 个端口（此处显示前 ${shown.length} 个，点击设备查看全部）`}>
            {shown.map((p, i) => {
                const up = getPortUp(p);
                const cls = up === true ? 'up' : up === false ? 'down' : 'unknown';
                return <i key={p.id || i} className={`rv-port-led rv-port-led--${cls}`}
                          style={{animationDelay: `${((i % 7) * 0.19).toFixed(2)}s`}}
                          title={`${getPortName(p)} · ${up === true ? 'UP' : up === false ? 'DOWN' : '未知'}`}/>;
            })}
        </span>
    );
}

/* 真实设备前面板：按类型还原 19 英寸机架设备的常见外观。
   mini=列表小柜：同款式但内部件降密度，适配 4~7px 的每 U 高度 */
function DeviceFace({kind, status, seed, machine, count, mini, ports}) {
    const on = status !== 'off' && status !== 'r';
    const rj45 = (key, extra = '') => (
        <i key={key} className={`rv-rj45 ${on && key % 3 !== 2 ? 'active' : ''} ${extra}`}/>
    );
    const bayLed = (key) => (
        <i key={key} className={`rv-bay-led ${on && key % 4 !== 3 ? 'active' : ''}`}/>
    );

    if (kind === 'switch') {
        // 交换机端口墙：机柜上只做示意，细节在右侧端口面板查看。
        // 详情页每排 8 口（1U 双排 / 2U+ 三排）：
        //   - 有关联端口数据时按真实 UP/DOWN 逐口着色（绿色=UP、红色=DOWN、灰=未知），
        //     栅格等距排列，不再叠加灯带，避免红绿端口重叠、被面板边线裁切；
        //   - 无端口数据时退回示意 RJ45 墙。列表小柜保持 12 口单排。
        const perRow = mini ? 12 : 8;
        const rows = mini ? 1 : (count >= 2 ? 3 : 2);
        const real = !mini && Array.isArray(ports) && ports.length > 0;
        return (
            <div className="rv-fp rv-fp--switch">
                <span className="rv-fp-ctrl"><UnitLeds status={status} seed={seed} dense/><i className="rv-console"/></span>
                {real ? (
                    <span className="rv-fp-ports rv-fp-ports--switch rv-fp-ports--real"
                          style={{gridTemplateColumns: `repeat(${perRow}, auto)`}}>
                        {ports.slice(0, rows * perRow).map((p, i) => {
                            const up = getPortUp(p);
                            const cls = up === true ? 'up' : up === false ? 'down' : 'unknown';
                            return <i key={p.id || i} className={`rv-pp rv-pp--${cls}`}
                                      title={`${getPortName(p)} · ${up === true ? 'UP' : up === false ? 'DOWN' : '未知'}`}/>;
                        })}
                    </span>
                ) : (
                    <span className="rv-fp-ports rv-fp-ports--switch"
                          style={{gridTemplateRows: `repeat(${rows}, 1fr)`}}>
                        {Array.from({length: rows * perRow}, (_, i) => rj45(i, 'sw'))}
                    </span>
                )}
                <span className="rv-fp-sfp">
                    {Array.from({length: mini ? 2 : 4}, (_, i) => <i key={i} className={`rv-sfp ${on ? 'active' : ''}`}/>)}
                </span>
            </div>
        );
    }
    if (kind === 'storage') {
        const drawers = mini ? 8 : Math.min(count * 4, 14);
        return (
            <div className="rv-fp rv-fp--storage">
                <span className="rv-fp-ctrl"><UnitLeds status={status} seed={seed} dense/></span>
                <span className="rv-fp-drawers">
                    {Array.from({length: drawers}, (_, i) => (
                        <i key={i} className={`rv-drawer ${on && i % 3 !== 2 ? 'active' : ''}`}>
                            <i className="rv-drawer-handle"/>{bayLed(i)}
                        </i>
                    ))}
                </span>
            </div>
        );
    }
    if (kind === 'patch') {
        return (
            <div className="rv-fp rv-fp--patch">
                {Array.from({length: mini ? 1 : 2}, (_, g) => (
                    <span className="rv-patch-grp" key={g}>
                        <i className="rv-patch-num">{g * 24 + 1}</i>
                        {Array.from({length: mini ? 10 : 12}, (_, i) => rj45(g * 12 + i, 'patch'))}
                    </span>
                ))}
            </div>
        );
    }
    if (kind === 'router' || kind === 'firewall') {
        return (
            <div className={`rv-fp rv-fp--net rv-fp--${kind}`}>
                <span className="rv-fp-ctrl"><UnitLeds status={status} seed={seed} dense/></span>
                <span className="rv-fp-ports rv-fp-ports--net">{Array.from({length: mini ? 3 : 5}, (_, i) => rj45(i))}</span>
                <span className="rv-net-module"><i/><i/></span>
            </div>
        );
    }
    if (kind === 'wlc') {
        // 无线控制器（AC）：控制台 + USB + 一排 GE 业务口 + SFP+ 上联
        return (
            <div className="rv-fp rv-fp--net rv-fp--wlc">
                <span className="rv-fp-ctrl"><UnitLeds status={status} seed={seed} dense/><i className="rv-console"/><i className="rv-usb"/></span>
                <span className="rv-fp-ports rv-fp-ports--net">{Array.from({length: mini ? 4 : 8}, (_, i) => rj45(i))}</span>
                <span className="rv-fp-sfp">
                    {Array.from({length: mini ? 1 : 2}, (_, i) => <i key={i} className={`rv-sfp ${on ? 'active' : ''}`}/>)}
                </span>
            </div>
        );
    }
    if (kind === 'waf') {
        // WAF：业务口组 + 红框 Bypass 失效直通对（断电自动短路保链路）
        return (
            <div className="rv-fp rv-fp--net rv-fp--waf">
                <span className="rv-fp-ctrl"><UnitLeds status={status} seed={seed} dense/><i className="rv-console"/></span>
                <span className="rv-fp-ports rv-fp-ports--net">{Array.from({length: mini ? 3 : 6}, (_, i) => rj45(i))}</span>
                <span className="rv-bypass">
                    {Array.from({length: mini ? 1 : 2}, (_, i) => <i key={i} className={`rv-rj45 bypass ${on && i % 2 === 0 ? 'active' : ''}`}/>)}
                </span>
            </div>
        );
    }
    if (kind === 'sec') {
        // 通用安全设备（堡垒机/审计/VPN/负载均衡等）：状态灯 + USB×2 + 少量业务口
        return (
            <div className="rv-fp rv-fp--net rv-fp--sec">
                <span className="rv-fp-ctrl"><UnitLeds status={status} seed={seed} dense/><i className="rv-usb"/><i className="rv-usb"/></span>
                <span className="rv-fp-ports rv-fp-ports--net">{Array.from({length: mini ? 2 : 4}, (_, i) => rj45(i))}</span>
                <span className="rv-net-module"><i/></span>
            </div>
        );
    }
    // server（默认）：电源键 + 硬盘托架阵列 + 网口/管理口
    const bayRows = mini ? 1 : Math.max(1, Math.min(count, 3));
    return (
        <div className="rv-fp rv-fp--server">
            <span className="rv-fp-ctrl">
                <i className={`rv-power-btn ${on ? 'on' : ''}`}/>
                <i className="rv-usb"/>
                <UnitLeds status={status} seed={seed} dense/>
                {!mini && machine && (
                    <i className="rv-fp-brand" title={machine.server_model || machine.name}>
                        {String(machine.server_model || machine.brand || '').slice(0, 12)}
                    </i>
                )}
            </span>
            <span className="rv-fp-bays">
                {Array.from({length: bayRows}, (_, r) => (
                    <span className="rv-bay-row" key={r}>
                        {Array.from({length: 6}, (_, c) => (
                            <i key={c} className={`rv-hdd ${on && (c + r) % 4 !== 3 ? 'active' : ''}`}>
                                {/* 同一托架位内上下两块高密度盘位，各带独立指示灯 */}
                                {Array.from({length: 2}, (_, s) => (
                                    <i key={s} className={`rv-hdd-slot${on && (c + r + s) % 4 !== 3 ? ' active' : ''}`}>
                                        {bayLed((c + r) * 2 + s)}
                                    </i>
                                ))}
                            </i>
                        ))}
                    </span>
                ))}
            </span>
            <span className="rv-fp-io">
                {Array.from({length: mini ? 1 : 2}, (_, i) => rj45(i))}
                <i className="rv-mgmt"/>
            </span>
        </div>
    );
}

/* 真实设备后面板：还原机架设备背部的电源模块（IEC 插座 + 风扇）、
   PCIe 扩展槽位、网络接口和散热栅格。设备是真 3D 盒子，
   从机柜另一侧（前后均开放）看过来时展示这一面。
   mini=列表小柜：同款式、内部件降密度 + 缩小件宽。 */
function DeviceBack({kind, status, seed, machine, count, mini}) {
    const on = status !== 'off' && status !== 'r';
    const fan = (key, size) => (
        <i key={key} className={`rv-bk-fan${on ? ' spin' : ''}`} style={{width: mini ? 4 : size, height: mini ? 4 : size}}/>
    );
    const psu = (key) => (
        <span key={key} className="rv-bk-psu">
            <i className="rv-bk-inlet"/>
            {fan('f', 9)}
            <i className={`rv-bk-psu-led ${on && key % 2 === 0 ? 'active' : ''}`}/>
        </span>
    );
    const portRow = (n, keyBase) => (
        <span className="rv-bk-ports" key={keyBase}>
            {Array.from({length: mini ? Math.min(n, 2) : n}, (_, i) => (
                <i key={i} className={`rv-bk-port ${on && (i + seed) % 4 !== 3 ? 'active' : ''}`}/>
            ))}
        </span>
    );

    if (kind === 'patch') {
        // 配线架背部：过线孔板
        return (
            <div className="rv-bk rv-bk--patch">
                {Array.from({length: mini ? 6 : 10}, (_, i) => <i key={i} className="rv-bk-grommet"/>)}
            </div>
        );
    }
    if (kind === 'switch') {
        return (
            <div className="rv-bk rv-bk--switch">
                {psu(0)}
                <span className="rv-bk-vents">{mini ? fan(1, 11) : <>{fan(1, 11)}{fan(2, 11)}</>}</span>
                {portRow(4, 'p')}
                <span className="rv-bk-mgmt"><i/><i/></span>
            </div>
        );
    }
    if (kind === 'router' || kind === 'firewall' || kind === 'wlc' || kind === 'waf' || kind === 'sec') {
        // 路由器/防火墙/WAF/无线控制器/安全设备通用背板：插卡模块 + 接口排 + 风扇 + 电源
        return (
            <div className={`rv-bk rv-bk--net rv-bk--${kind}`}>
                <span className="rv-bk-mods">
                    {Array.from({length: mini ? 2 : 3}, (_, i) => <i key={i} className={`rv-bk-mod ${on && i % 3 !== 2 ? 'active' : ''}`}/>)}
                </span>
                {portRow(4, 'p')}
                <span className="rv-bk-vents">{fan(1, 11)}</span>
                {psu(0)}
            </div>
        );
    }
    if (kind === 'storage') {
        // 存储柜背部：两块控制器模块（带抽手 + 接口）
        return (
            <div className="rv-bk rv-bk--storage">
                <span className="rv-bk-cntrl"><i className="rv-bk-cntrl-grip"/>{portRow(2, 'a')}<i className={`rv-bk-psu-led ${on ? 'active' : ''}`}/></span>
                <span className="rv-bk-cntrl"><i className="rv-bk-cntrl-grip"/>{portRow(2, 'b')}<i className={`rv-bk-psu-led ${on ? 'active' : ''}`}/></span>
                <span className="rv-bk-vents">{mini ? fan(1, 11) : <>{fan(1, 11)}{fan(2, 11)}</>}</span>
            </div>
        );
    }
    // server（默认）：双电源 + PCIe 槽位区 + 网卡口；1U 机型为单电源横置布局
    if (count === 1) {
        return (
            <div className="rv-bk rv-bk--server1">
                {psu(0)}
                <span className="rv-bk-slots">
                    {Array.from({length: mini ? 2 : 4}, (_, i) => <i key={i} className="rv-bk-slot"/>)}
                </span>
                {portRow(2, 'p')}
                <span className="rv-bk-vents">{fan(1, 9)}</span>
                <i className="rv-bk-tab" title={machine ? machine.name : ''}/>
            </div>
        );
    }
    return (
        <div className="rv-bk rv-bk--server">
            <span className="rv-bk-psus">{psu(0)}{psu(1)}</span>
            <span className="rv-bk-slots">
                {Array.from({length: mini ? 3 : 5}, (_, i) => <i key={i} className="rv-bk-slot"/>)}
                {portRow(2, 'p')}
            </span>
            <span className="rv-bk-vents">{fan(1, 11)}</span>
            <i className="rv-bk-tab" title={machine ? machine.name : ''}/>
        </div>
    );
}

function RackUnit({slot, uH, detail, interactive, selected, onMachineClick, index, ports}) {
    const {machine, startU, count, kind} = slot;
    const status = getServerStatus(machine);
    // 每个 U 位盒体上下各缩进一点，满配时相邻设备之间留出可见暗缝，不再糊成一片。
    // 间隙按 U 高取比例，避免列表小柜 uH 只有 4.2px 时被固定最小高度撑得互相重叠。
    const gap = Math.max(1, Math.min(detail ? 3.5 : 1.6, uH * 0.25));
    const height = Math.max(count * uH - gap, 2);
    const bottom = (startU - 1) * uH + gap / 2;
    const ip = machine.management_ip || machine.out_of_band_ip || '';
    return (
        <div
            className={`rv-unit rv-unit--${kind} rv-unit--${status}${interactive ? ' rv-unit--live' : ''}${selected ? ' rv-unit--sel' : ''}`}
            style={{bottom, height}}
            title={detail ? `${machine.name} · U${startU}-${startU + count - 1} · ${STATUS_TEXT[status]}${ip ? ' · ' + ip : ''}` : `${machine.name}（${STATUS_TEXT[status]}）`}
            onClick={interactive ? (e) => {
                e.stopPropagation();
                onMachineClick?.(machine);
            } : undefined}
        >
            {/* 机身厚度面：顶/底/左右/背，列表与详情同一完整实体盒 */}
            <span className="rv-dv rv-dv--top"/>
            <span className="rv-dv rv-dv--bottom"/>
            <span className="rv-dv rv-dv--left"/>
            <span className="rv-dv rv-dv--right"/>
            {/* 设备背面：接口细节，透过开放的机柜从另一侧可见 */}
            <span className="rv-dv rv-dv--back">
                <DeviceBack kind={kind} status={status} seed={index + startU} machine={machine} count={count} mini={!detail}/>
            </span>
            {/* 设备前面板：与详情页同款接口面板（列表小柜内部件降密度）；
                详情页交换机把关联端口直接渲染进端口墙（真实 UP/DOWN 着色） */}
            <DeviceFace kind={kind} status={status} seed={index + startU} machine={machine} count={count} mini={!detail}
                        ports={detail ? ports : null}/>
            {/* 真实端口窄带：仅详情页、仅有关联端口的非交换机设备显示（交换机已在端口墙内着色，避免叠加重叠） */}
            {detail && kind !== 'switch' && ports && ports.length > 0 && <PortStrip ports={ports} max={8}/>}
            {detail && (
                // 名称旁独立「在用」圆点：按设备状态字段判定（在线/告警=在用→绿色闪烁，
                // 离线/未知→红色常亮）；圆形+光晕呼吸，与面板上的方形端口闪烁灯在形态上区分
                <span className="rv-unit-name" title={`${machine.name} · ${IN_USE_TEXT[status]}`}>
                    <span className={`rv-usage-dot ${status === 'g' || status === 'a' ? 'rv-usage-dot--on' : 'rv-usage-dot--off'}`}/>
                    <span className="rv-unit-name-text">{machine.name}</span>
                </span>
            )}
        </div>
    );
}

function RackElevation({rack, uH, detail, interactive, selectedMachine, onMachineClick, portsByMachine}) {
    // 详情页在左侧导轨展示全部 U 位编号（含空位），字号随每 U 高度自适应防止重叠
    const railFont = Math.max(6, Math.min(9, uH - 3));
    const slots = rack.slots || [];
    const isEmpty = slots.length === 0;
    return (
        <div className={`rv-elev${detail ? ' rv-elev--detail' : ''}${isEmpty ? ' rv-elev--empty' : ''}`} style={{'--rv-u': `${uH}px`}}>
            {/* 19 英寸竖导轨只挂在前后开放框上，空 U 位完全通透，可直视柜内设备背部与对面机柜 */}
            {detail && (
                <div className="rv-elev-rail" style={{fontSize: railFont}}>
                    {Array.from({length: rack.totalU}, (_, i) => rack.totalU - i).map(u => (
                        <span key={u} className="rv-rail-num" style={{bottom: (u - 1) * uH}}>{u}</span>
                    ))}
                </div>
            )}
            {slots.map((s, i) => (
                <RackUnit
                    key={s.machine.id ?? `${s.machine.name}-${s.startU}-${i}`}
                    slot={s}
                    index={i}
                    uH={uH}
                    detail={detail}
                    interactive={interactive}
                    selected={!!selectedMachine && selectedMachine.id === s.machine.id}
                    onMachineClick={onMachineClick}
                    ports={(portsByMachine && portsByMachine[String(s.machine.id)]) || []}
                />
            ))}
            {isEmpty && detail && (
                <div className="rv-elev-empty">空机柜 · 无设备</div>
            )}
        </div>
    );
}

/* ───────────────────────── 机柜本体（开放框架：左右侧板 + 前后立柱导轨） ─────────────────────────
   真实机柜结构：实心侧板 + 顶底板 + 前后钢化玻璃门，保留四角立柱与 19 英寸安装导轨。
   玻璃门半透深色，站在任一面的空 U 位都能透视柜体，看到设备机身厚度、背面接口和对面机柜。 */

function RackBody({rack, uH, detail, interactive, selectedMachine, onMachineClick, frontOpen, backOpen, onFrontDoor, onBackDoor, portsByMachine}) {
    // 柜体高度由「铭牌 + 总 U 数 × 每 U 高度」推导，保证 U 位刻度精确对齐
    // 铭牌高度要容下柜名 + 用量胶囊（含内边距/描边），列表柜 16px 会溢出，取 20px
    const headH = detail ? 30 : 20;
    const h = headH + rack.totalU * uH + 6;
    return (
        <div className={`rv-cab${detail ? ' rv-cab--full' : ' rv-cab--mini'}`}
             style={{'--rv-h': `${h}px`, '--rv-head': `${headH}px`}}>
            {/* 左右实心侧板：机柜唯一的不透明大面（双面可见，看穿时能望见对面侧板内壁） */}
            <div className="rv-face rv-face--left"><i className="rv-side-panel"/></div>
            <div className="rv-face rv-face--right"><i className="rv-side-panel"/></div>
            <div className="rv-face rv-face--top">
                <span className="rv-top-fans"><i/><i/><i/></span>
            </div>
            <div className="rv-face rv-face--bottom"/>

            {/* 后开放框：理线盖板 + 立柱导轨 + 踢脚，中间通透；设备背板由 3D 盒子自然露出 */}
            <div className="rv-face rv-face--back">
                <div className="rv-back-head"/>
                <div className="rv-elev-ears rv-elev-ears--l"/>
                <div className="rv-elev-ears rv-elev-ears--r"/>
                <div className="rv-open-foot"/>
                {/* 背面 U 号刻度：与正面镜像对称（从柜后看在左侧），文字不出现镜像 */}
                {detail && (
                    <div className="rv-elev-rail rv-elev-rail--back"
                         style={{fontSize: Math.max(6, Math.min(9, uH - 3))}}>
                        {Array.from({length: rack.totalU}, (_, i) => rack.totalU - i).map(u => (
                            <span key={u} className="rv-rail-num" style={{bottom: (u - 1) * uH}}>{u}</span>
                        ))}
                    </div>
                )}
            </div>

            {/* 前开放框：铭牌 + 立柱导轨 + 踢脚 + 设备层 */}
            <div className="rv-face rv-face--front">
                <div className="rv-front-head">
                    <span className="rv-front-name" title={rack.name}>{rack.name}</span>
                    <span className={`rv-front-pill ${rack.online > 0 ? 'on' : ''}`}>
                        <i className="rv-led-dot"/>
                        {detail ? `${rack.totalMachines} 台` : `${rack.usedU}/${rack.totalU}U`}
                    </span>
                </div>
                <div className="rv-elev-ears rv-elev-ears--l"/>
                <div className="rv-elev-ears rv-elev-ears--r"/>
                <div className="rv-open-foot"/>
                <div className="rv-deck">
                    <RackElevation
                        rack={rack} uH={uH} detail={detail}
                        interactive={interactive}
                        selectedMachine={selectedMachine}
                        onMachineClick={onMachineClick}
                        portsByMachine={portsByMachine}
                    />
                </div>
            </div>

            {/* 钢化玻璃门：贴在前后框外表面 1px 处，磨砂半透；
                详情页点击门板或门把手即可独立开/关对应门（拖动旋转不会误触发）；
                列表小柜点击穿透，不影响命中柜内设备 */}
            <div className={`rv-glass rv-glass--front${frontOpen ? ' rv-glass--open' : ''}${detail ? ' rv-glass--live' : ''}`}
                 onClick={onFrontDoor}>
                {detail && <i className="rv-glass-handle" title={frontOpen ? '关上前面玻璃门' : '打开前面玻璃门'}
                               onClick={(e) => { e.stopPropagation(); onFrontDoor(); }}/>}
            </div>
            <div className={`rv-glass rv-glass--back${backOpen ? ' rv-glass--open' : ''}${detail ? ' rv-glass--live' : ''}`}
                 onClick={onBackDoor}>
                {detail && <i className="rv-glass-handle rv-glass-handle--back" title={backOpen ? '关上后面玻璃门' : '打开后面玻璃门'}
                              onClick={(e) => { e.stopPropagation(); onBackDoor(); }}/>}
            </div>
        </div>
    );
}

/* ───────────────────────── 机房 3D 场景 ───────────────────────── */

// 墙面宣传海报：消防/用电/通道/门禁，让三面墙在 3D 场景里有明确存在感
const WALL_POSTERS = {
    fire: {icon: 'bi-exclamation-triangle-fill', title: '注意火灾', sub: '严禁明火 · 禁止吸烟'},
    power: {icon: 'bi-lightning-charge-fill', title: '安全用电', sub: '禁止私拉乱接电源'},
    aisle: {icon: 'bi-x-circle-fill', title: '通道畅通', sub: '严禁堆放杂物'},
    access: {icon: 'bi-shield-lock-fill', title: '机房重地', sub: '闲人免进'},
};

function WallPoster({type, pos}) {
    const p = WALL_POSTERS[type];
    if (!p) return null;
    return (
        <div className={`rv-wall-poster rv-wall-poster--${type} rv-wall-poster--${pos}`}>
            <i className={`bi ${p.icon}`}/>
            <strong>{p.title}</strong>
            <span>{p.sub}</span>
        </div>
    );
}

const ROW_SIZE = {compact: 8, normal: 6, large: 4};
// 列表默认最多展示 50 台机柜，超出的行隐藏，点右侧排数才查看
const RACK_LIMIT = 50;
// 右侧排数导航直接露出 7 排，多余的折叠进下拉里，避免撑高页面
const ROWNAV_VISIBLE = 7;
// 机房场景物理参数（世界坐标，单位 px）：柜宽 / 柜深 / 每 U 高度 / 排内间距 / 排间通道宽
const ROOM_W = {compact: 112, normal: 128, large: 172};
const ROOM_D = {compact: 58, normal: 66, large: 92};
const ROOM_UH = {compact: 4.2, normal: 5.4, large: 7.2};
const ROOM_GAP = {compact: 10, normal: 14, large: 18};
const ROOM_AISLE = {compact: 170, normal: 200, large: 260};

// zoom 为用户的相对缩放；实际机位缩放 = fitZoom（按可见机柜自适应） × zoom
const DEFAULT_CAM = {yaw: -24, pitch: 36, zoom: 1};
// 机柜超过 RACK_LIMIT 台时的默认机位（按现场调好的视角固化：更大侧偏、更低机位、58% 缩放）
const DEFAULT_CAM_MANY = {yaw: -31.4, pitch: 11.9, zoom: 0.58};
// 点击排数聚焦时的机位：yaw 归零正对柜面；取消聚焦后恢复上面的列表默认机位
const FOCUS_CAM = {yaw: 0, pitch: 15, zoom: 1};

// 归一化到 (-180, 180]，拖动累计的 yaw 读数更易读
const normYaw = (v) => ((v % 360) + 540) % 360 - 180;

// 柜体高度 = 铭牌 + 总 U 数 × 每 U 高度（与 RackBody 的公式保持一致）
function cabHeight(totalU, uH) {
    return 20 + totalU * uH + 6;
}

// 把各排机柜按真实机房网格摆到房间地板上：排内沿 X 轴并排、排间沿 Z 轴留通道，
// 第 1 排离默认机位最近，向房间深处延伸。
// from/to 为当前要展示的排范围：地板/墙只按这一块收边，避免可见机柜前后留大片空白
function buildRoom(rows, density, from = 0, to = rows.length - 1) {
    const w = ROOM_W[density] || ROOM_W.normal;
    const d = ROOM_D[density] || ROOM_D.normal;
    const gap = ROOM_GAP[density] || ROOM_GAP.normal;
    const aisle = ROOM_AISLE[density] || ROOM_AISLE.normal;
    const uH = ROOM_UH[density] || ROOM_UH.normal;
    const R = rows.length;
    const worldRows = rows.map((row, r) => {
        const z = ((R - 1) / 2 - r) * aisle;
        return {
            z,
            racks: row.map((rack, c) => {
                const x = (c - (row.length - 1) / 2) * (w + gap);
                return {rack, x, left: x - w / 2, z, h: cabHeight(rack.totalU, uH)};
            }),
        };
    });
    const lo = Math.max(Math.min(from, R - 1), 0);
    const hi = Math.max(Math.min(to, R - 1), 0);
    const span = Math.max(hi - lo + 1, 1);
    const zc = R ? ((worldRows[lo].z + worldRows[hi].z) / 2) : 0;
    const maxN = rows.slice(lo, hi + 1).reduce((m, row) => Math.max(m, row.length), 1);
    return {
        worldRows, uH, zc,
        // 房间保底尺寸：机柜很少（甚至只剩 1 台）时地板仍保持一个完整机房的大小
        roomW: Math.max(1180, maxN * (w + gap) + 160),
        roomD: Math.max(660, span * aisle + 160),
        shadowW: w + 34,
        shadowD: d + 52,
    };
}

// 全屏开门只切 .rv-world 的 class；机柜本体 props 不变时跳过重渲染，
// 避免 9×42 个设备面板在每次开门时重新协调（实测这是开门长任务的主因）
const Rack3D = memo(function Rack3D({item, density, uH, shadowW, shadowD, dragMoved, onOpen}) {
    const {rack, left, z, h} = item;
    const w = ROOM_W[density] || ROOM_W.normal;
    return (
        <div
            className={`rv-rack3d rv-rack3d--${density}`}
            style={{transform: `translate3d(${left.toFixed(1)}px, ${-h}px, ${z.toFixed(1)}px)`}}
            role="button"
            tabIndex={0}
            onClick={() => {
                if (!dragMoved.current) onOpen(rack);
            }}
            onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    onOpen(rack);
                }
            }}
        >
            {/* 接触阴影收在机柜容器内：聚焦某排时随该排一起隐藏，不再残留黑影 */}
            <div
                className="rv-rack-shadow"
                aria-hidden="true"
                style={{
                    width: `${shadowW}px`,
                    height: `${shadowD}px`,
                    transform: `translate3d(${((w - shadowW) / 2).toFixed(1)}px, ${(h - shadowD / 2).toFixed(1)}px, 0px) rotateX(90deg) translateZ(1px)`,
                }}
            />
            {/* 列表柜的门由 .rv-world 上的 is-front-open / is-back-open 统一控制，
                避免切换全部门时触发所有机柜的 React 重渲染 */}
            <RackBody
                rack={rack}
                uH={uH}
                detail={false}
                interactive={false}
            />
        </div>
    );
});

/* ───────────────────────── 机柜详情 ───────────────────────── */

function RackDetail({rack, selectedMachine, onMachineClick, onClearSelection, onImmersive, portsByMachine}) {
    const [rot, setRot] = useState({x: 0, y: -14});
    const [view, setView] = useState('front');
    const [scale, setScale] = useState(0.76);
    // 前后玻璃门各自独立开合
    const [frontOpen, setFrontOpen] = useState(false);
    const [backOpen, setBackOpen] = useState(false);
    // 拖动中关掉柜体的 transform 过渡，避免每次 mousemove 都被 0.2s 动画插值造成跟手延迟/抖动
    const [dragging, setDragging] = useState(false);
    const dragRef = useRef({on: false, x: 0, y: 0, moved: false});

    useEffect(() => {
        setRot({x: 0, y: -14});
        setView('front');
        setScale(0.76);
        setFrontOpen(false);
        setBackOpen(false);
    }, [rack.id ?? rack.name]);

    useEffect(() => {
        const move = (e) => {
            if (!dragRef.current.on) return;
            const cx = e.clientX ?? (e.touches?.[0]?.clientX ?? 0);
            const cy = e.clientY ?? (e.touches?.[0]?.clientY ?? 0);
            const dx = cx - dragRef.current.x;
            const dy = cy - dragRef.current.y;
            if (dx || dy) {
                dragRef.current.moved = true;
                setRot(prev => ({
                    x: Math.max(-32, Math.min(24, prev.x - dy * 0.35)),
                    y: prev.y + dx * 0.45,
                }));
                dragRef.current.x = cx;
                dragRef.current.y = cy;
            }
        };
        const end = () => {
            dragRef.current.on = false;
            setDragging(false);
        };
        window.addEventListener('mousemove', move);
        window.addEventListener('mouseup', end);
        window.addEventListener('touchmove', move, {passive: true});
        window.addEventListener('touchend', end);
        return () => {
            window.removeEventListener('mousemove', move);
            window.removeEventListener('mouseup', end);
            window.removeEventListener('touchmove', move);
            window.removeEventListener('touchend', end);
        };
    }, []);

    const uH = Math.max(4, Math.min(18, Math.floor(620 / Math.max(rack.totalU, 1))));

    return (
        <div
            className="rv-stage"
            onMouseDown={(e) => {
                if (e.button !== 0) return;
                if (e.target.closest('.rv-unit--live') || e.target.closest('.rv-dock')) return;
                setView('');
                // 点击机柜/空白/玻璃门等「设备以外」的区域，取消设备选中，侧栏回到未选中态
                onClearSelection?.();
                dragRef.current = {on: true, x: e.clientX, y: e.clientY, moved: false};
                setDragging(true);
            }}
            onTouchStart={(e) => {
                if (e.target.closest('.rv-unit--live') || e.target.closest('.rv-dock')) return;
                setView('');
                onClearSelection?.();
                dragRef.current = {on: true, x: e.touches[0].clientX, y: e.touches[0].clientY, moved: false};
                setDragging(true);
            }}
            onWheel={(e) => {
                setScale(prev => Math.max(0.6, Math.min(1.6, prev - e.deltaY * 0.0015)));
            }}
        >
            <div className="rv-stage-grid"/>
            <div className="rv-stage-halo"/>
            <div className="rv-cab-wrap" style={{transform: `translateX(30px) scale(${scale})`}}>
                <div className={`rv-cab-3d${dragging ? ' rv-dragging' : ''}`}
                     style={{transform: `rotateX(${rot.x}deg) rotateY(${rot.y}deg)`}}>
                    <RackBody
                        rack={rack}
                        uH={uH}
                        detail
                        interactive
                        selectedMachine={selectedMachine}
                        onMachineClick={onMachineClick}
                        frontOpen={frontOpen}
                        backOpen={backOpen}
                        onFrontDoor={() => { if (!dragRef.current.moved) setFrontOpen(v => !v); }}
                        onBackDoor={() => { if (!dragRef.current.moved) setBackOpen(v => !v); }}
                        portsByMachine={portsByMachine}
                    />
                    <div className="rv-cab-shadow"/>
                    <div className="rv-cab-lightspill"/>
                </div>
            </div>

            <div className="rv-dock">
                <button className={`rv-dock-btn ${view === 'front' ? 'active' : ''}`}
                        title="机柜前视图：设备前面板"
                        onClick={() => {
                            setView('front');
                            setRot({x: 0, y: -14});
                        }}>
                    <i className="bi bi-front"/> 前视
                </button>
                <button className={`rv-dock-btn ${view === 'back' ? 'active' : ''}`}
                        title="机柜后视图：透过开放框架看设备背面（电源/风扇/接口）"
                        onClick={() => {
                            setView('back');
                            setRot({x: 0, y: 180});
                        }}>
                    <i className="bi bi-back"/> 后视
                </button>
                <button className={`rv-dock-btn ${view === 'side' ? 'active' : ''}`}
                        title="侧向 45° 透视：一眼看穿机柜前后"
                        onClick={() => {
                            setView('side');
                            setRot({x: 0, y: -75});
                        }}>
                    <i className="bi bi-box"/> 侧透
                </button>
                <button className={`rv-dock-btn ${frontOpen ? 'active' : ''}`}
                        title={frontOpen ? '关上前面玻璃门' : '打开前面玻璃门'}
                        onClick={() => setFrontOpen(v => !v)}>
                    <i className={`bi ${frontOpen ? 'bi-door-closed' : 'bi-door-open'}`}/> 前门
                </button>
                <button className={`rv-dock-btn ${backOpen ? 'active' : ''}`}
                        title={backOpen ? '关上后面玻璃门' : '打开后面玻璃门'}
                        onClick={() => setBackOpen(v => !v)}>
                    <i className={`bi ${backOpen ? 'bi-door-closed' : 'bi-door-open'}`}/> 后门
                </button>
                <button className="rv-dock-btn" onClick={() => {
                    setView('front');
                    setRot({x: 0, y: -14});
                    setScale(0.76);
                }}>
                    <i className="bi bi-arrow-clockwise"/> 复位视角
                </button>
                <button className="rv-dock-btn" title="沉浸模式：隐藏所有按钮与文字（Esc 退出）"
                        onClick={onImmersive}>
                    <i className="bi bi-fullscreen"/> 沉浸模式
                </button>
                <div className="rv-dock-zoom">
                    <button onClick={() => setScale(v => Math.max(0.6, v - 0.12))}>−</button>
                    <span>{Math.round(scale * 100)}%</span>
                    <button onClick={() => setScale(v => Math.min(1.6, v + 0.12))}>+</button>
                </div>
            </div>

            <div className="rv-hint-bar">
                前后为钢化玻璃门 · 「前门」「后门」可分别打开 · 点击设备查看详情
            </div>
        </div>
    );
}

/* ───────────────────────── 主视图 ───────────────────────── */

const FILTERS = [
    {key: 'all', label: '全部'},
    {key: 'online', label: '有在线'},
    {key: 'warn', label: '有告警'},
    {key: 'err', label: '有离线'},
    {key: 'empty', label: '空机柜'},
];

export default function IdcRackView({
    racks = EMPTY_LIST, machines = EMPTY_LIST, datacenters = EMPTY_LIST,
    rackPositions = EMPTY_OBJ, dataLoading = false,
    onClose, customFieldDefs, machineModelFields, labelMap, onMachineFieldSave, onGetRelatedPorts,
}) {
    // 选中态以「机柜名 / 设备 ID」为准，而不是对象引用：既能从 localStorage 同步初始化，
    // 又能在数据到达的那次渲染直接命中详情，避免先闪列表再跳详情
    const [selectedRackName, setSelectedRackName] = useState(() => readLSJson('idc_3d_rack'));
    const [selectedMachineId, setSelectedMachineId] = useState(() => readLSJson('idc_3d_machine'));
    const [query, setQuery] = useState('');
    const [filter, setFilter] = useState('all');
    const [sortBy, setSortBy] = useState('position');
    const [density, setDensity] = useState(() => readLS('idc_rack_density', 'normal'));
    // 列表里所有机柜的玻璃门统一开合：前门、后门各自独立（「一键开前门 / 后门」按钮）
    const [allFrontOpen, setAllFrontOpen] = useState(false);
    const [allBackOpen, setAllBackOpen] = useState(false);
    // 沉浸模式：只留 3D 机房画面，隐藏所有操作栏/按钮/说明文字
    const [immersive, setImmersive] = useState(false);
    // 聚焦的排索引（右侧排数导航）；null = 全部排一起显示
    const [focusedRow, setFocusedRow] = useState(null);
    // 超出 7 排时的下拉面板开关
    const [rowMenuOpen, setRowMenuOpen] = useState(false);

    const rackData = useMemo(
        () => buildRackData(racks, machines, rackPositions, machineModelFields),
        [racks, machines, rackPositions, machineModelFields]);
    // 机柜总数是否超过默认展示上限：决定进列表时套用哪套默认机位
    const manyRacks = rackData.length > RACK_LIMIT;
    const homeCam = manyRacks ? DEFAULT_CAM_MANY : DEFAULT_CAM;

    // 机房场景机位：yaw 水平旋转 / pitch 俯仰 / zoom 缩放
    // 初值直接取 homeCam：数据就绪的那一帧就是固化机位，避免先画一帧错误机位再跳（肉眼可见的“机柜错位一下”）
    const [cam, setCam] = useState(homeCam);
    const [smooth, setSmooth] = useState(false);
    const [dragging, setDragging] = useState(false);
    // 场景可视区实测尺寸（px）：驱动按可见机柜包围盒自适应机位
    const [sceneSize, setSceneSize] = useState({w: 0, h: 0});
    // 机位 HUD 的「已复制」反馈
    const [hudCopied, setHudCopied] = useState(false);
    const hudTimer = useRef(0);
    const dragMoved = useRef(false);
    const dragRef = useRef({on: false, x: 0, y: 0, sx: 0, sy: 0});
    const sceneRef = useRef(null);
    const smoothTimer = useRef(0);

    const selectedRack = useMemo(
        () => rackData.find(r => String(r.name) === selectedRackName) || null,
        [rackData, selectedRackName]
    );
    const selectedMachine = useMemo(() => {
        if (!selectedRack || !selectedMachineId) return null;
        return selectedRack.slots?.find(s => String(s.machine.id) === selectedMachineId)?.machine || null;
    }, [selectedRack, selectedMachineId]);

    // 关联端口：进入机柜详情时按设备批量拉取，供机柜面板窄带与侧栏完整列表共用。
    // 只拉当前机柜的设备，避免整机房几十上百台设备一次性请求。
    const [portsByMachine, setPortsByMachine] = useState({});
    const [portModels, setPortModels] = useState({});
    const rackMachinesKey = useMemo(
        () => (selectedRack?.slots || []).map(s => s.machine.id).filter(Boolean).join(','),
        [selectedRack]
    );
    useEffect(() => {
        if (!selectedRack || typeof onGetRelatedPorts !== 'function') return;
        const ids = (selectedRack.slots || []).map(s => s.machine?.id).filter(Boolean);
        if (ids.length === 0) return;
        let alive = true;
        // 控制并发，避免一台机柜 40+ 设备同时打满请求
        const queue = [...ids];
        const next = async () => {
            const id = queue.shift();
            if (!id) return;
            try {
                const res = await onGetRelatedPorts(id);
                if (!alive) return;
                const ports = Array.isArray(res?.ports) ? res.ports : [];
                if (ports.length > 0) {
                    setPortsByMachine(prev => ({...prev, [String(id)]: ports}));
                }
                if (res?.models) setPortModels(prev => ({...prev, ...res.models}));
            } catch (e) {
                // 单台设备取端口失败不影响其余设备
            }
            await next();
        };
        Promise.all(Array.from({length: Math.min(4, ids.length)}, () => next()));
        return () => { alive = false; };
    }, [rackMachinesKey, onGetRelatedPorts, selectedRack]);

    // 机房数据还在路上：列表分支先占位，别闪出「该机房暂无机柜」和工具条
    const listPending = dataLoading && rackData.length === 0;
    // 带存档的刷新会直接进详情，文案区分开，避免先看到「加载中」再跳详情页
    const restoringPending = listPending && !!selectedRackName;

    const openRack = useCallback((rack) => {
        setSelectedRackName(String(rack?.name ?? ''));
        setSelectedMachineId('');
    }, []);
    const selectMachine = useCallback((machine) => {
        const id = machine?.id;
        setSelectedMachineId(id === undefined || id === null ? '' : String(id));
    }, []);
    const clearMachineSelection = useCallback(() => setSelectedMachineId(''), []);
    const backToList = useCallback(() => {
        setSelectedRackName('');
        setSelectedMachineId('');
    }, []);

    const visibleRacks = useMemo(() => {
        const q = query.trim().toLowerCase();
        let list = rackData.filter(r => {
            if (filter === 'online' && !(r.online > 0)) return false;
            if (filter === 'warn' && !(r.warning > 0)) return false;
            if (filter === 'err' && !(r.offline > 0)) return false;
            if (filter === 'empty' && !(r.totalMachines === 0)) return false;
            if (!q) return true;
            if (String(r.name || '').toLowerCase().includes(q)) return true;
            if (String(r.rack_number || '').toLowerCase().includes(q)) return true;
            if (String(r.rack_type || '').toLowerCase().includes(q)) return true;
            return (r.slots || []).some(s =>
                String(s.machine.name || '').toLowerCase().includes(q)
                || String(s.machine.management_ip || '').toLowerCase().includes(q)
                || String(s.machine.out_of_band_ip || '').toLowerCase().includes(q)
            );
        });
        if (sortBy === 'usage') list = [...list].sort((a, b) => b.usage - a.usage || a.name.localeCompare(b.name));
        else if (sortBy === 'name') list = [...list].sort((a, b) => String(a.name).localeCompare(String(b.name)));
        else if (sortBy === 'devices') list = [...list].sort((a, b) => b.totalMachines - a.totalMachines);
        return list;
    }, [rackData, query, filter, sortBy]);

    const totals = useMemo(() => rackData.reduce((acc, r) => {
        acc.machines += r.totalMachines;
        acc.online += r.online;
        acc.warning += r.warning;
        acc.offline += r.offline;
        acc.usedU += r.usedU;
        acc.totalU += r.totalU;
        return acc;
    }, {machines: 0, online: 0, warning: 0, offline: 0, usedU: 0, totalU: 0}), [rackData]);

    // 顶栏统计：进了机柜详情就只看这台机柜，列表态才是整个机房的汇总
    const topStats = useMemo(() => (selectedRack ? {
        machines: selectedRack.totalMachines,
        online: selectedRack.online,
        warning: selectedRack.warning,
        offline: selectedRack.offline,
        usedU: selectedRack.usedU,
        totalU: selectedRack.totalU,
    } : totals), [selectedRack, totals]);

    // 按密度分排：每排沿房间 Z 轴排成一列（见 buildRoom）
    const rackRows = useMemo(() => {
        const size = ROW_SIZE[density] || ROW_SIZE.normal;
        const out = [];
        for (let i = 0; i < visibleRacks.length; i += size) {
            out.push(visibleRacks.slice(i, i + size));
        }
        return out;
    }, [visibleRacks, density]);

    // 聚焦排有效性兜底（筛选/密度变化导致排数减少时自动失效）
    const activeRow = focusedRow !== null && focusedRow < rackRows.length ? focusedRow : null;
    // 默认视图最多展示 RACK_LIMIT 台机柜：只渲染包含前 50 台的排，其余排需聚焦排数后才显示
    const rowsWithinLimit = useMemo(() => {
        let n = 0;
        let count = 0;
        for (const row of rackRows) {
            if (n >= RACK_LIMIT) break;
            n += row.length;
            count++;
        }
        return count;
    }, [rackRows]);
    // 可见排里实际包含的机柜台数（按「排」取整，可能略多于 50）
    const racksShown = useMemo(
        () => rackRows.slice(0, rowsWithinLimit).reduce((n, row) => n + row.length, 0),
        [rackRows, rowsWithinLimit]
    );
    const hiddenRows = activeRow === null ? Math.max(rackRows.length - rowsWithinLimit, 0) : 0;
    // 机房场景布局：机柜世界坐标保持稳定，地板/墙只围绕「当前可见的机柜块」收边并居中，
    // 既避免默认视图近端大片空白，也让机位旋转围绕可见块自身（focusZ = 块中心）
    const room = useMemo(() => buildRoom(
        rackRows, density,
        activeRow === null ? 0 : activeRow,
        activeRow === null ? rowsWithinLimit - 1 : activeRow,
    ), [rackRows, density, activeRow, rowsWithinLimit]);
    const focusZ = room.zc;

    // 自适应机位：按当前可见机柜的包围盒（经默认视角投影）缩放到刚好放得下
    const fitZoom = useMemo(() => {
        // 超过上限的默认视图直接采用固化机位（fit=1，缩放读数即 58%）；聚焦某排时仍自适应
        if (manyRacks && activeRow === null) return 1;
        if (!sceneSize.w || !sceneSize.h || rackRows.length === 0) return 1;
        const w = ROOM_W[density] || ROOM_W.normal;
        const d = ROOM_D[density] || ROOM_D.normal;
        const gap = ROOM_GAP[density] || ROOM_GAP.normal;
        const aisle = ROOM_AISLE[density] || ROOM_AISLE.normal;
        const uH = ROOM_UH[density] || ROOM_UH.normal;
        const rows = activeRow === null
            ? rackRows.slice(0, rowsWithinLimit)
            : [rackRows[activeRow] || []];
        const maxN = rows.reduce((m, row) => Math.max(m, row.length), 1);
        const halfX = ((maxN - 1) * (w + gap)) / 2 + w / 2;
        const halfZ = ((rows.length - 1) * aisle) / 2 + d / 2;
        const maxU = rows.reduce((m, row) => row.reduce((mm, r) => Math.max(mm, r.totalU), m), U_DEFAULT);
        const cabH = 16 + maxU * uH + 6;
        const ry = Math.abs(DEFAULT_CAM.yaw) * Math.PI / 180;
        const rp = DEFAULT_CAM.pitch * Math.PI / 180;
        // 默认机位下包围盒的屏幕投影尺寸（透视会放大近端，留出安全系数）
        const projW = 2 * (halfX * Math.cos(ry) + halfZ * Math.sin(ry));
        const projH = 2 * halfZ * Math.sin(rp) + cabH * Math.cos(rp);
        const fit = Math.min(sceneSize.w * 0.9 / projW, sceneSize.h * 0.72 / projH);
        // 只在放不下时缩小；不超过原默认机位（1.0 = 旧的 0.95 观感）
        return Math.max(0.4, Math.min(1, fit));
    }, [sceneSize, rackRows, activeRow, rowsWithinLimit, density, manyRacks]);
    const pulseSmooth = () => {
        setSmooth(true);
        clearTimeout(smoothTimer.current);
        smoothTimer.current = window.setTimeout(() => setSmooth(false), 700);
    };
    const focusRow = (ri) => {
        pulseSmooth();
        if (activeRow === ri) {
            // 取消聚焦：机柜转回列表默认视角
            setFocusedRow(null);
            setCam(homeCam);
            return;
        }
        setFocusedRow(ri);
        // 聚焦单排：转正机位（yaw 归零、柜面正对镜头），缩放单排仍按包围盒自适应
        setCam(FOCUS_CAM);
    };

    // 点击导航以外的区域时收起「更多排数」下拉
    useEffect(() => {
        if (!rowMenuOpen) return undefined;
        const onDown = (e) => {
            if (!(e.target instanceof Element && e.target.closest('.rv-rownav-more'))) setRowMenuOpen(false);
        };
        window.addEventListener('mousedown', onDown);
        return () => window.removeEventListener('mousedown', onDown);
    }, [rowMenuOpen]);

    // 存档即选中态：选中项变化直接同步到 localStorage，返回/关闭时清档
    useEffect(() => {
        try {
            if (selectedRackName) {
                localStorage.setItem('idc_3d_rack', JSON.stringify(selectedRackName));
                if (selectedMachineId) localStorage.setItem('idc_3d_machine', JSON.stringify(selectedMachineId));
                else localStorage.removeItem('idc_3d_machine');
            } else {
                localStorage.removeItem('idc_3d_rack');
                localStorage.removeItem('idc_3d_machine');
            }
        } catch {
        }
    }, [selectedRackName, selectedMachineId]);

    // 数据到位后存档里的机柜已不存在（改名/删除/切了机房）：丢弃存档，正常显示列表
    useEffect(() => {
        if (!dataLoading && selectedRackName && !selectedRack) backToList();
    }, [dataLoading, selectedRackName, selectedRack, backToList]);

    useEffect(() => writeLS('idc_rack_density', density), [density]);

    // 场景尺寸测量：自适应缩放依赖可视区实际宽高（列表场景挂载 / 窗口变化时刷新）
    useLayoutEffect(() => {
        const el = sceneRef.current;
        if (!el) return undefined;
        // 尺寸没变就返回同一个对象，避免 ResizeObserver 与布局互相触发造成更新死循环
        const measure = () => {
            const w = el.clientWidth;
            const h = el.clientHeight;
            setSceneSize(prev => (prev.w === w && prev.h === h ? prev : {w, h}));
        };
        measure();
        const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(measure) : null;
        if (ro) ro.observe(el);
        else window.addEventListener('resize', measure);
        return () => {
            if (ro) ro.disconnect();
            else window.removeEventListener('resize', measure);
        };
    }, [selectedRackName, listPending]);

    // 复位/进入列表时的默认机位：聚焦某排回正视机位，列表态按机柜总数选预设
    const resetCam = useCallback(() => {
        pulseSmooth();
        setCam(activeRow !== null ? FOCUS_CAM : homeCam);
    }, [activeRow, homeCam]);

    // 数据到达（或切换机房）导致机柜总数跨越 50 台阈值时，把机位切到对应预设；
    // 用 LayoutEffect 在浏览器绘制前同步修正，避免先闪一帧错误机位（看起来像机柜错位）。
    // 阈值不变时不会触发，不打扰用户手动调整的视角
    useLayoutEffect(() => {
        // 聚焦某排时保持正视机位，不被列表默认机位覆盖
        if (focusedRow === null) setCam(homeCam);
    }, [homeCam, focusedRow]);

    // 一键放大/缩小：步进调整用户缩放档，带平滑过渡
    const zoomBy = (delta) => {
        pulseSmooth();
        setCam(c => ({...c, zoom: Math.max(0.45, Math.min(2.4, c.zoom + delta))}));
    };

    // 场景拖拽：横向转 yaw、纵向调俯仰；拖过阈值则抑制机柜点击
    useEffect(() => {
        const move = (e) => {
            const d = dragRef.current;
            if (!d.on) return;
            const dx = e.clientX - d.x;
            const dy = e.clientY - d.y;
            if (Math.abs(e.clientX - d.sx) + Math.abs(e.clientY - d.sy) > 5) dragMoved.current = true;
            setCam(c => ({
                ...c,
                yaw: c.yaw + dx * 0.35,
                // 上拖低头（仰视）、下拖抬头（俯视），与真实机房巡视习惯一致
                pitch: Math.max(8, Math.min(80, c.pitch + dy * 0.28)),
            }));
            d.x = e.clientX;
            d.y = e.clientY;
        };
        const end = () => {
            if (!dragRef.current.on) return;
            dragRef.current.on = false;
            setDragging(false);
        };
        window.addEventListener('mousemove', move);
        window.addEventListener('mouseup', end);
        return () => {
            window.removeEventListener('mousemove', move);
            window.removeEventListener('mouseup', end);
        };
    }, []);

    // 滚轮：默认旋转视角，Shift 调俯仰，Ctrl/⌘ 缩放
    useEffect(() => {
        const el = sceneRef.current;
        if (!el || selectedRack) return undefined;
        const onWheel = (e) => {
            if (e.target instanceof Element && e.target.closest('.rv-camhud')) return;
            e.preventDefault();
            if (e.ctrlKey || e.metaKey) {
                setCam(c => ({...c, zoom: Math.max(0.45, Math.min(2.4, c.zoom * (1 - e.deltaY * 0.0016)))}));
            } else if (e.shiftKey) {
                setCam(c => ({...c, pitch: Math.max(8, Math.min(80, c.pitch + e.deltaY * 0.12))}));
            } else {
                setCam(c => ({...c, yaw: c.yaw + e.deltaY * 0.18 + e.deltaX * 0.18}));
            }
        };
        el.addEventListener('wheel', onWheel, {passive: false});
        return () => el.removeEventListener('wheel', onWheel);
    }, [selectedRack]);

    const onSceneMouseDown = (e) => {
        if (e.button !== 0 || (e.target instanceof Element && e.target.closest('.rv-scene-hint, .rv-camhud'))) return;
        dragRef.current = {on: true, x: e.clientX, y: e.clientY, sx: e.clientX, sy: e.clientY};
        dragMoved.current = false;
        setDragging(true);
    };

    useEffect(() => {
        const onKey = (e) => {
            if (e.key !== 'Escape') return;
            if (immersive) { setImmersive(false); return; }
            if (selectedRack) backToList();
            else onClose?.();
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, [selectedRack, backToList, onClose, immersive]);

    const dcName = datacenters[0]?.name || '数据中心';
    // 实际机位缩放 = 自适应 fit × 用户滚轮缩放
    const viewZoom = cam.zoom * fitZoom;

    // 点击 HUD 复制当前机位参数：调好角度后可直接记下来（可粘回 DEFAULT_CAM 等场景）
    const copyCamHud = () => {
        const text = JSON.stringify({
            yaw: Number(normYaw(cam.yaw).toFixed(1)),
            pitch: Number(cam.pitch.toFixed(1)),
            zoom: Number(cam.zoom.toFixed(2)),
            focusZ: Number(focusZ.toFixed(0)),
            row: activeRow === null ? null : activeRow + 1,
        });
        try {
            navigator.clipboard?.writeText(text);
        } catch { /* 剪贴板不可用时忽略 */ }
        setHudCopied(true);
        clearTimeout(hudTimer.current);
        hudTimer.current = window.setTimeout(() => setHudCopied(false), 1400);
    };

    return (
        <div className={`rv-root${immersive ? ' is-immersive' : ''}`}>
            <header className="rv-topbar">
                <div className="rv-topbar-left">
                    <span className="rv-logo"><i className="bi bi-hdd-rack"/></span>
                    <div className="rv-heading">
                        <div className="rv-title">{dcName}</div>
                        <div className="rv-subtitle">
                            {selectedRack
                                ? <>机柜列表 <i className="bi bi-chevron-right"/> {selectedRack.name}</>
                                : <>机柜列表 · 点击机柜查看内部设备</>}
                        </div>
                    </div>
                </div>

                <div className="rv-topbar-stats" title={selectedRack ? `${selectedRack.name} 的用量` : `${dcName} 的用量`}>
                    {selectedRack ? null : (
                        <div className="rv-stat">
                            <span className="rv-stat-k">机柜</span>
                            <span className="rv-stat-v">{rackData.length}</span>
                        </div>
                    )}
                    <div className="rv-stat">
                        <span className="rv-stat-k">设备</span>
                        <span className="rv-stat-v">{topStats.machines}</span>
                    </div>
                    <div className="rv-stat">
                        <span className="rv-stat-k"><i className="rv-dot g"/>在线</span>
                        <span className="rv-stat-v green">{topStats.online}</span>
                    </div>
                    <div className="rv-stat">
                        <span className="rv-stat-k"><i className="rv-dot a"/>告警</span>
                        <span className="rv-stat-v amber">{topStats.warning}</span>
                    </div>
                    <div className="rv-stat">
                        <span className="rv-stat-k"><i className="rv-dot r"/>离线</span>
                        <span className="rv-stat-v red">{topStats.offline}</span>
                    </div>
                    <div className="rv-stat rv-stat--wide">
                        <span className="rv-stat-k">U 位使用</span>
                        <span className="rv-stat-v">
                            {topStats.usedU}/{topStats.totalU}U
                            <em className="rv-stat-bar"><i style={{width: `${topStats.totalU ? Math.round(topStats.usedU / topStats.totalU * 100) : 0}%`}}/></em>
                        </span>
                    </div>
                </div>

                <div className="rv-topbar-actions">
                    {selectedRack ? (
                        <button className="rv-back" onClick={backToList}>
                            <i className="bi bi-chevron-left"/> 返回机柜列表
                        </button>
                    ) : null}
                    <button className="rv-close" onClick={onClose} title="关闭（Esc）">
                        <i className="bi bi-x-lg"/>
                    </button>
                </div>
            </header>

            <div className="rv-content">
            {selectedRack ? (
                <div className="rv-detail">
                    <div className="rv-detail-main">
                        <RackDetail
                            key={selectedRack.id ?? selectedRack.name}
                            rack={selectedRack}
                            selectedMachine={selectedMachine}
                            onMachineClick={selectMachine}
                            onClearSelection={clearMachineSelection}
                            onImmersive={() => setImmersive(true)}
                            portsByMachine={portsByMachine}
                        />
                    </div>
                    <aside className="rv-detail-side">
                        <div className="rv-side-head">
                            <div className="rv-side-rack">
                                <i className="bi bi-box-seam"/> {selectedRack.name}
                            </div>
                            <div className="rv-side-meta">
                                <span>{selectedRack.totalU}U</span>
                                <span>已用 {selectedRack.usedU}U</span>
                                <span>空闲 {selectedRack.freeU}U</span>
                                {selectedRack.rack_number ? <span>{selectedRack.rack_number}</span> : null}
                                {selectedRack.rack_type ? <span>{selectedRack.rack_type}</span> : null}
                            </div>
                            {selectedRack.status ? (
                                <div className="rv-side-status">机柜状态：{String(selectedRack.status)}</div>
                            ) : null}
                        </div>
                        <div className="rv-side-body">
                            <MachineSidePanel
                                machine={selectedMachine}
                                customFieldDefs={customFieldDefs}
                                modelFields={machineModelFields}
                                labelMap={labelMap}
                                onFieldSave={onMachineFieldSave}
                                ports={selectedMachine ? (portsByMachine[String(selectedMachine.id)] || []) : []}
                                portModels={portModels}
                            />
                        </div>
                    </aside>
                </div>
            ) : null}

            {listPending ? (
                <main className="rv-scene">
                    <div className="rv-empty">
                        <i className="bi bi-arrow-repeat is-spin"/>
                        <div>{restoringPending ? '正在恢复上次浏览的机柜…' : '正在加载机柜数据…'}</div>
                    </div>
                </main>
            ) : (
                <div className="rv-list-layer">
                    <div className="rv-toolbar">
                        <div className="rv-search">
                            <i className="bi bi-search"/>
                            <input
                                value={query}
                                onChange={e => setQuery(e.target.value)}
                                placeholder="搜索机柜 / 编号 / 设备名 / IP"
                            />
                            {query && (
                                <button className="rv-search-clear" onClick={() => setQuery('')} title="清空">
                                    <i className="bi bi-x"/>
                                </button>
                            )}
                        </div>
                        <div className="rv-chips">
                            {FILTERS.map(f => {
                                const n = f.key === 'all' ? rackData.length : visibleCountFor(rackData, f.key);
                                return (
                                    <button key={f.key}
                                            className={`rv-chip ${filter === f.key ? 'active' : ''}`}
                                            onClick={() => setFilter(f.key)}>
                                        {f.label}<em>{n}</em>
                                    </button>
                                );
                            })}
                        </div>
                        <div className="rv-tools">
                            <label className="rv-field">
                                <span>排序</span>
                                <select value={sortBy} onChange={e => setSortBy(e.target.value)}>
                                    <option value="position">位置序号</option>
                                    <option value="name">名称</option>
                                    <option value="usage">U 位使用率</option>
                                    <option value="devices">设备数量</option>
                                </select>
                            </label>
                            <label className="rv-field">
                                <span>密度</span>
                                <select value={density} onChange={e => setDensity(e.target.value)}>
                                    <option value="compact">紧凑</option>
                                    <option value="normal">标准</option>
                                    <option value="large">大图</option>
                                </select>
                            </label>
                            <button className={`rv-toggle${allFrontOpen ? ' active' : ''}`}
                                    title={allFrontOpen ? '关上所有机柜的前玻璃门' : '打开所有机柜的前玻璃门'}
                                    onClick={() => setAllFrontOpen(v => !v)}>
                                <i className={`bi ${allFrontOpen ? 'bi-door-closed' : 'bi-door-open'}`}/>
                                {allFrontOpen ? '关前门' : '开前门'}
                            </button>
                            <button className={`rv-toggle${allBackOpen ? ' active' : ''}`}
                                    title={allBackOpen ? '关上所有机柜的后玻璃门' : '打开所有机柜的后玻璃门'}
                                    onClick={() => setAllBackOpen(v => !v)}>
                                <i className={`bi ${allBackOpen ? 'bi-door-closed' : 'bi-door-open'}`}/>
                                {allBackOpen ? '关后门' : '开后门'}
                            </button>
                            <button className="rv-toggle rv-toggle--immersive"
                                    title="沉浸模式：隐藏所有按钮与文字，只留机房画面（Esc 退出）"
                                    onClick={() => setImmersive(true)}>
                                <i className="bi bi-fullscreen"/>
                                沉浸模式
                            </button>
                        </div>
                    </div>

                    <main
                        className={`rv-scene${dragging ? ' is-dragging' : ''}`}
                        ref={sceneRef}
                        onMouseDown={onSceneMouseDown}
                        onDoubleClick={resetCam}
                    >
                        {visibleRacks.length === 0 ? (
                            <div className="rv-empty">
                                <i className="bi bi-inbox"/>
                                <div>{rackData.length === 0 ? '该机房暂无机柜' : '没有匹配的机柜，试试更换筛选条件'}</div>
                            </div>
                        ) : (
                            <div
                                className={`rv-world${smooth ? ' is-smooth' : ''}${allFrontOpen ? ' is-front-open' : ''}${allBackOpen ? ' is-back-open' : ''}`}
                                style={{
                                    transform: `rotateX(${-cam.pitch}deg) rotateY(${cam.yaw}deg) scale3d(${viewZoom}, ${viewZoom}, ${viewZoom}) translate3d(0px, 0px, ${(-focusZ).toFixed(1)}px)`,
                                    '--rv-room-w': `${room.roomW}px`,
                                    '--rv-room-d': `${room.roomD}px`,
                                    '--rv-room-zc': `${room.zc.toFixed(1)}px`,
                                }}
                            >
                                {/* 房间外壳：地板与三面墙（法线朝内，转到背面时自动透明），随可见机柜块一起收边居中 */}
                                <div className="rv-room-shell">
                                    <div className="rv-room-floor"/>
                                    <div className="rv-room-wall rv-room-wall--back">
                                        <div className="rv-wall-banner">机房重地 · 严禁烟火</div>
                                        <WallPoster type="fire" pos="left"/>
                                        <WallPoster type="power" pos="right"/>
                                    </div>
                                    <div className="rv-room-wall rv-room-wall--left">
                                        <WallPoster type="aisle" pos="mid"/>
                                    </div>
                                    <div className="rv-room-wall rv-room-wall--right">
                                        <WallPoster type="access" pos="mid"/>
                                    </div>
                                    {/* 正面墙：法线朝内，默认前视时被背面剔除而不挡住机柜；
                                        当视角转到机房背后时接替后墙出现，保证任意角度都有墙+地板围合 */}
                                    <div className="rv-room-wall rv-room-wall--front"/>
                                </div>
                                {room.worldRows.map((wr, ri) => {
                                    // 默认视图只渲染含前 50 台机柜的排；聚焦某排时仅渲染该排
                                    if (activeRow === null ? ri >= rowsWithinLimit : ri !== activeRow) return null;
                                    return wr.racks.map((item) => (
                                        <Rack3D
                                            key={item.rack.id ?? item.rack.name}
                                            item={item}
                                            density={density}
                                            uH={room.uH}
                                            shadowW={room.shadowW}
                                            shadowD={room.shadowD}
                                            dragMoved={dragMoved}
                                            onOpen={openRack}
                                        />
                                    ));
                                })}
                            </div>
                        )}

                        {/* 实时机位参数：拖动/滚轮时即刻反馈角度，点击复制便于记录理想视角 */}
                        <div
                            className="rv-camhud"
                            title="实时机位参数 · 点击复制 JSON"
                            onMouseDown={(e) => e.stopPropagation()}
                            onClick={copyCamHud}
                        >
                            <span><b>偏航</b>{normYaw(cam.yaw).toFixed(1)}°</span>
                            <span><b>俯仰</b>{cam.pitch.toFixed(1)}°</span>
                            <span><b>缩放</b>×{viewZoom.toFixed(2)}</span>
                            <span><b>纵深</b>{focusZ.toFixed(0)}</span>
                            {activeRow !== null && <span><b>排</b>{activeRow + 1}</span>}
                            <span className={`rv-camhud-copy${hudCopied ? ' is-ok' : ''}`}>
                                <i className={`bi ${hudCopied ? 'bi-clipboard-check' : 'bi-clipboard'}`}/>
                            </span>
                        </div>
                    </main>

                    {rackRows.length > 1 && (
                        <nav className="rv-rownav" aria-label="排导航">
                            <span className="rv-rownav-cap">排</span>
                            {rackRows.slice(0, ROWNAV_VISIBLE).map((row, ri) => (
                                <button
                                    key={ri}
                                    type="button"
                                    className={`rv-rownav-btn${activeRow === ri ? ' is-active' : ''}`}
                                    title={`第 ${ri + 1} 排 · ${row.length} 台机柜${activeRow === ri ? '（点击恢复全部显示）' : ''}`}
                                    onClick={() => focusRow(ri)}
                                >
                                    {ri + 1}
                                </button>
                            ))}
                            {rackRows.length > ROWNAV_VISIBLE && (
                                <div className="rv-rownav-more">
                                    {rowMenuOpen && (
                                        <div className="rv-rownav-menu" role="menu" aria-label="更多排数">
                                            {rackRows.slice(ROWNAV_VISIBLE).map((row, i) => {
                                                const ri = ROWNAV_VISIBLE + i;
                                                return (
                                                    <button
                                                        key={ri}
                                                        type="button"
                                                        role="menuitem"
                                                        className={`rv-rownav-btn${activeRow === ri ? ' is-active' : ''}`}
                                                        title={`第 ${ri + 1} 排 · ${row.length} 台机柜${activeRow === ri ? '（点击恢复全部显示）' : ''}`}
                                                        onClick={() => {
                                                            focusRow(ri);
                                                            setRowMenuOpen(false);
                                                        }}
                                                    >
                                                        {ri + 1}
                                                    </button>
                                                );
                                            })}
                                        </div>
                                    )}
                                    <button
                                        type="button"
                                        className={`rv-rownav-btn rv-rownav-more-btn${rowMenuOpen ? ' is-open' : ''}${activeRow !== null && activeRow >= ROWNAV_VISIBLE ? ' is-active' : ''}`}
                                        title={`展开其余 ${rackRows.length - ROWNAV_VISIBLE} 排（共 ${rackRows.length} 排）`}
                                        aria-expanded={rowMenuOpen}
                                        onClick={() => setRowMenuOpen(v => !v)}
                                    >
                                        {activeRow !== null && activeRow >= ROWNAV_VISIBLE
                                            ? activeRow + 1
                                            : <i className="bi bi-chevron-down"/>}
                                    </button>
                                </div>
                            )}
                        </nav>
                    )}

                    <footer className="rv-legend">
                        <div className="rv-scene-hint">
                            <span><i className="bi bi-arrow-left-right"/>滚轮旋转视角</span>
                            <span><i className="bi bi-arrows-move"/>按住拖拽调俯仰</span>
                            <span><i className="bi bi-zoom-in"/>Ctrl+滚轮缩放</span>
                            <div className="rv-zoom-ctl">
                                <button type="button" onClick={() => zoomBy(-0.15)} title="缩小一档">
                                    <i className="bi bi-dash-lg"/>
                                </button>
                                <em>{Math.round(viewZoom * 100)}%</em>
                                <button type="button" onClick={() => zoomBy(0.15)} title="放大一档">
                                    <i className="bi bi-plus-lg"/>
                                </button>
                            </div>
                            <button type="button" onClick={resetCam}>
                                <i className="bi bi-arrow-counterclockwise"/>复位视角
                            </button>
                        </div>
                        <span className="rv-legend-sep"/>
                        <span><i className="rv-dot g"/>在线闪灯</span>
                        <span><i className="rv-dot a"/>告警</span>
                        <span><i className="rv-dot r"/>离线/故障</span>
                        <span><i className="rv-dot off"/>未上电</span>
                        <span className="rv-legend-sep"/>
                        <span>机柜左右为实心侧板，前后为钢化玻璃门，可透视柜内设备与对面机柜</span>
                        <span className="rv-legend-sep"/>
                        <span>
                            {activeRow !== null
                                ? `当前只看第 ${activeRow + 1} 排，再次点击该排数恢复`
                                : hiddenRows > 0
                                    ? `默认只展示前 ${racksShown} 台机柜（共 ${visibleRacks.length} 台），其余 ${hiddenRows} 排点击右侧排数查看`
                                    : '点击右侧排数只看该排机柜'}
                        </span>
                    </footer>
                </div>
            )}
            </div>

            {/* 沉浸模式下只保留一个极淡的悬浮退出入口（鼠标移到右上角才浮现），另可按 Esc 退出 */}
            {immersive && (
                <button className="rv-immersive-exit"
                        title="退出沉浸模式（Esc）"
                        onClick={() => setImmersive(false)}>
                    <i className="bi bi-fullscreen-exit"/>
                </button>
            )}
        </div>
    );
}

function visibleCountFor(rackData, key) {
    if (key === 'online') return rackData.filter(r => r.online > 0).length;
    if (key === 'warn') return rackData.filter(r => r.warning > 0).length;
    if (key === 'err') return rackData.filter(r => r.offline > 0).length;
    if (key === 'empty') return rackData.filter(r => r.totalMachines === 0).length;
    return rackData.length;
}
