import React, {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {Navigate, useNavigate} from 'react-router-dom';
import {api, getStoredAuthToken} from '../api';
import {usePersistedState} from '../hooks';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getAiGraphApiBase, getCmdbApiBase} from '../config';
import AppSidebar from '../components/AppSidebar';
import IdcRackView from './IdcRackView';
import NoPermissionPage from '../components/NoPermissionPage';

const TABS = [
    {key: 'datacenters', label: '数据中心', icon: 'bi bi-building'},
    {key: 'racks', label: '机柜', icon: 'bi bi-layers'},
    {key: 'machines', label: '物理资产', icon: 'bi bi-cpu'},
    {key: 'fields_map', label: '物理资产属性', icon: 'bi bi-list-columns'},
];

const DC_COLUMNS = ['名称', '机房号', '地址', '备注', '值班电话', '地域', '楼号'];
const RACK_COLUMNS = ['名称', '状态', '机柜U数', '备注', '机柜编号', '可用U位', '机柜类型', '所属机房'];
const MACHINE_COLUMNS = [
    '名称', '设备类型', '区域', '环境', '状态', '管理IP', '带外IP', '品牌',
    '设备型号', '设备大类', '规格', '负责人', '供应商', '来源',
    '系统版本', '序列号', '资产编号',
    '维保开始日期', '维保结束日期', '起始U位', '占用U数', '所属机柜',
    'CPU名称', 'CPU型号', 'CPU频率', '物理核心数', '逻辑核心数', '内存大小(GB)',
    'Agent',
];

const DC_FIELDS = ['name', 'room_number', 'address', 'remark', 'duty_phone', 'region', 'building'];
const RACK_FIELDS = ['name', 'status', 'rack_u_count', 'remark', 'rack_number', 'available_u', 'rack_type', 'idc_name'];
const MACHINE_FIELDS = [
    'name', 'server_type', 'region', 'environment', 'status', 'management_ip', 'out_of_band_ip',
    'brand', 'server_model', 'device_category', 'specification', 'responsible_person', 'supplier', 'source',
    'os_version', 'serial_number', 'asset_number',
    'warranty_start', 'warranty_end', 'start_u_position', 'occupied_u_count', 'rack_name',
    'cpu_name', 'cpu_model', 'cpu_frequency', 'physical_cores', 'logical_cores', 'memory_size_gb',
    'agent_id',
];

const DC_HEADER_MAP = {
    '名称': 'name', '机房号': 'room_number', '地址': 'address', '备注': 'remark',
    '值班电话': 'duty_phone', '地域': 'region', '楼号': 'building',
};

const RACK_HEADER_MAP = {
    '名称': 'name', '状态': 'status', '机柜U数': 'rack_u_count', '备注': 'remark',
    '机柜编号': 'rack_number', '可用U位': 'available_u', '机柜类型': 'rack_type', '所属机房': 'idc_name',
};

const MACHINE_HEADER_MAP = {
    '名称': 'name', '设备类型': 'server_type', '区域': 'region', '环境': 'environment',
    '状态': 'status', '管理IP': 'management_ip', '带外IP': 'out_of_band_ip', '品牌': 'brand',
    '设备型号': 'server_model', '设备大类': 'device_category', '规格': 'specification',
    '负责人': 'responsible_person', '供应商': 'supplier', '来源': 'source',
    '系统版本': 'os_version',
    '序列号': 'serial_number', '资产编号': 'asset_number', '维保开始日期': 'warranty_start',
    '维保结束日期': 'warranty_end', '起始U位': 'start_u_position', '占用U数': 'occupied_u_count',
    '所属机柜': 'rack_name', 'CPU信息': 'cpu_info',
    'CPU名称': 'cpu_name', 'CPU型号': 'cpu_model', 'CPU频率': 'cpu_frequency',
    '物理核心数': 'physical_cores', '逻辑核心数': 'logical_cores', '内存大小(GB)': 'memory_size_gb',
    'Agent': 'agent_id',
};

function mapExcelRow(row, headerMap) {
    const entry = {};
    for (const [chKey, enKey] of Object.entries(headerMap)) {
        if (chKey in row) {
            entry[enKey] = row[chKey];
        }
    }
    return entry;
}

function parseCpuInfo(val) {
    if (!val) return {};
    const s = String(val);
    const parts = s.split(/\s+/).filter(Boolean);
    return {
        cpu_name: parts[0] || '',
        cpu_model: parts[1] || '',
        cpu_frequency: parts[2] || '',
        physical_cores: parts[3] || '',
        logical_cores: parts[4] || '',
    };
}

function toVal(v) {
    if (v === null || v === undefined) return '';
    if (v === true || v === 'true') return '有效';
    if (v === false || v === 'false') return '无效';
    if (Array.isArray(v)) return v.map(x => (x && typeof x === 'object' ? JSON.stringify(x) : String(x))).join('、');
    if (typeof v === 'object') {
        try {
            return JSON.stringify(v);
        } catch {
            return String(v);
        }
    }
    return String(v);
}

const MODEL_SOURCE_LEVELS = [
    {key: 'datacenters', label: '数据中心', icon: 'bi bi-building'},
    {key: 'racks', label: '机柜', icon: 'bi bi-layers'},
    {key: 'machines', label: '物理资产', icon: 'bi bi-cpu'},
];

const MODEL_SOURCE_ROLES = {
    datacenters: [
        {key: 'name', label: '名称', hint: '数据中心显示名，机柜通过它关联'},
    ],
    racks: [
        {key: 'idc_name', label: '所属数据中心', hint: '填数据中心的「名称」值'},
        {key: 'name', label: '机柜名称', hint: '设备通过它关联到机柜'},
        {key: 'rack_u_count', label: '机柜U数', hint: '机柜视图总U数（每层一格），缺省42'},
    ],
    machines: [
        {key: 'rack_name', label: '所属机柜', hint: '填机柜的「名称」值'},
        {key: 'start_u_position', label: '起始U位', hint: '机柜内起始U位，缺省1'},
        {key: 'occupied_u_count', label: '占用U数', hint: '机柜内占用U数（高度），缺省1'},
        {key: 'status', label: '状态', hint: '驱动机柜闪灯（在线/告警/离线）'},
        {key: 'name', label: '设备名称', hint: '面板标签显示'},
    ],
};

const MODEL_SOURCE_STORAGE_KEY = 'idc_model_source';
const MODEL_SOURCE_SYSTEM_FIELDS = ['createTime', 'updated_at', 'creator', 'created_at', 'status', 'maintainer'];

// 每层「必要字段」：多模型动态绑定后，模型必须提供这些语义字段，否则 3D 机柜渲染/层级关联会失效。
// critical：缺失时高亮告警；advisory：缺失时仅提示。
const MODEL_SOURCE_REQUIRED = {
    datacenters: [
        {key: 'name', label: '名称', level: 'critical'},
    ],
    racks: [
        {key: 'idc_name', label: '所属数据中心', level: 'critical'},
        {key: 'name', label: '机柜名称', level: 'critical'},
        {key: 'rack_u_count', label: '机柜U数', level: 'advisory'},
    ],
    machines: [
        {key: 'rack_name', label: '所属机柜', level: 'critical'},
        {key: 'name', label: '设备名称', level: 'critical'},
        {key: 'start_u_position', label: '起始U位', level: 'critical'},
        {key: 'occupied_u_count', label: '占用U位', level: 'critical'},
        {key: 'status', label: '状态', level: 'advisory'},
    ],
};

// 把旧的单模型结构 {modelId, fields} 归一化为多模型结构 {modelIds, fields, perModelFields}。
// 归一化后 modelIds 永远是该层数据源的 source of truth。
function normalizeLevelSource(entry) {
    if (!entry) return null;
    const legacyId = entry.modelId || entry.id || '';
    const ids = Array.isArray(entry.modelIds) && entry.modelIds.length
        ? entry.modelIds.filter(Boolean)
        : (legacyId ? [legacyId] : []);
    if (ids.length === 0) return null;
    const perModelFields = entry.perModelFields && typeof entry.perModelFields === 'object'
        ? entry.perModelFields : {};
    // 旧的单层 fields 作为没有独立 per-model 映射时的兜底
    const legacyFields = entry.fields && typeof entry.fields === 'object' ? entry.fields : {};
    const norm = {...entry, modelIds: ids};
    // 对没有 per-model fields 的模型，用旧 fields 兜底，保证升级后字段映射不丢失
    ids.forEach(mid => {
        if (!perModelFields[mid] || Object.keys(perModelFields[mid] || {}).length === 0) {
            perModelFields[mid] = {...legacyFields};
        }
    });
    norm.perModelFields = perModelFields;
    // 兼容旧读取点：modelId 保留为第一个模型
    norm.modelId = ids[0];
    return norm;
}

function normalizeModelSource(source) {
    const out = {};
    ['datacenters', 'racks', 'machines'].forEach(level => {
        out[level] = normalizeLevelSource(source && source[level]);
    });
    return out;
}

function levelModelIds(entry) {
    if (!entry) return [];
    if (Array.isArray(entry.modelIds) && entry.modelIds.length) return entry.modelIds.filter(Boolean);
    return entry.modelId ? [entry.modelId] : [];
}

function levelFieldsForModel(entry, modelId) {
    if (!entry) return {};
    const per = entry.perModelFields && entry.perModelFields[modelId];
    if (per && Object.keys(per).length) return per;
    if (!entry.modelId || String(entry.modelId) === String(modelId)) return entry.fields || {};
    return {};
}

const RACK_POSITIONS_STORAGE_KEY = 'idc_rack_positions';

function readRackPositions() {
    try {
        const raw = localStorage.getItem(RACK_POSITIONS_STORAGE_KEY);
        return raw ? JSON.parse(raw) : {};
    } catch {
        return {};
    }
}

function writeRackPositions(positions) {
    try {
        localStorage.setItem(RACK_POSITIONS_STORAGE_KEY, JSON.stringify(positions || {}));
    } catch {
    }
}

function getRackPositionKey(rack) {
    if (!rack) return '';
    if (rack.id !== undefined && rack.id !== null && rack.id !== '') {
        return String(rack.id);
    }
    return (rack.idc_name || '') + ':::' + (rack.name || '');
}

function getRackNamePositionKey(rack) {
    if (!rack) return '';
    return (rack.idc_name || '') + ':::' + (rack.name || '');
}

function getRackPositionVal(rack, positionsMap) {
    if (!rack || !positionsMap) return '';
    const idKey = rack.id !== undefined && rack.id !== null ? String(rack.id) : '';
    const nameKey = (rack.idc_name || '') + ':::' + (rack.name || '');
    if (idKey && positionsMap[idKey] !== undefined && positionsMap[idKey] !== null && positionsMap[idKey] !== '') {
        return positionsMap[idKey];
    }
    if (positionsMap[nameKey] !== undefined && positionsMap[nameKey] !== null && positionsMap[nameKey] !== '') {
        return positionsMap[nameKey];
    }
    if (rack.position !== undefined && rack.position !== null && rack.position !== '') {
        return rack.position;
    }
    return '';
}

function readModelSource() {
    try {
        const raw = localStorage.getItem(MODEL_SOURCE_STORAGE_KEY);
        if (raw) return normalizeModelSource(JSON.parse(raw));
    } catch {
    }
    return {datacenters: null, racks: null, machines: null};
}

function writeModelSource(source) {
    try {
        localStorage.setItem(MODEL_SOURCE_STORAGE_KEY, JSON.stringify(source));
    } catch {
    }
}

function isModelSourceField(name) {
    return MODEL_SOURCE_SYSTEM_FIELDS.includes(String(name || '').trim());
}

function autoDetectFieldMap(modelDef, level) {
    const fields = ((modelDef && modelDef.fields) || []).filter(f => f && f.name && f.type !== 'relation');
    const norm = (s) => String(s || '').trim().toLowerCase();
    const usable = fields.filter(f => !isModelSourceField(f.name));
    // 状态语义字段不应是系统布尔「数据状态」，避免误映射导致 3D 灯全灰
    const nonBoolStatus = usable.filter(f => !(f.type === 'boolean' && norm(f.name).includes('status')));
    const findByNames = (pool, names) => {
        for (const n of names) {
            const hit = pool.find(f => norm(f.name) === norm(n));
            if (hit) return hit.name;
        }
        for (const n of names) {
            const hit = pool.find(f => norm(f.name).includes(norm(n)));
            if (hit) return hit.name;
        }
        return '';
    };
    const findByLabels = (pool, kws) => {
        for (const kw of kws) {
            const hit = pool.find(f => String(f.label || '').includes(kw));
            if (hit) return hit.name;
        }
        return '';
    };
    const detect = (names, labels, pool) => {
        const p = pool || usable;
        return findByNames(p, names) || findByLabels(p, labels) || findByNames(usable, names) || findByLabels(usable, labels);
    };
    const map = {};
    if (level === 'datacenters') {
        map.name = detect(['name', 'datacenter_name', 'dc_name'], ['名称']);
    } else if (level === 'racks') {
        map.idc_name = detect(['idc_name', 'dc_name', 'datacenter_name'], ['所属机房', '所属数据中心', '机房']);
        map.name = detect(['name', 'rack_name'], ['机柜名称', '名称']);
        map.rack_u_count = detect(['rack_u_count', 'u_count', 'total_u'], ['U数', 'U位']);
    } else if (level === 'machines') {
        const enumStatus = nonBoolStatus.find(f => f.type === 'enum'
            && (norm(f.name).includes('status') || String(f.label || '').includes('状态')));
        map.rack_name = detect(['rack_name', 'cabinet_name'], ['所属机柜', '机柜']);
        map.start_u_position = detect(['start_u_position', 'start_u', 'begin_u'], ['起始U']);
        map.occupied_u_count = detect(['occupied_u_count', 'u_count'], ['占用U']);
        map.status = enumStatus ? enumStatus.name
            : detect(['status', 'device_status', 'run_status', 'state'], ['状态', '运行状态', '设备状态'], nonBoolStatus);
        map.name = detect(['name', 'device_name', 'hostname'], ['设备名称', '名称', '主机名']);
    }
    return map;
}

const STATUS_TEXT_ONLINE_RE = /在线|运行|正常|启用|开机|online|running|active/i;
const STATUS_TEXT_OFFLINE_RE = /离线|故障|停机|停用|关机|下线|异常|offline|down|error|fail/i;
const STATUS_TOKEN_RE = /^(在线|在线中|离线|下线|运行|运行中|待机|正常|异常|启用|停用|停机|故障|维修|维护|警告|告警|预警|有效|无效|报废|online|offline|running|standby|active|inactive|disabled|error|warning)$/i;

function looksLikeStatusText(v) {
    const s = String(v ?? '').trim();
    if (!s || s === 'true' || s === 'false') return false;
    return STATUS_TEXT_ONLINE_RE.test(s) || STATUS_TEXT_OFFLINE_RE.test(s);
}

function findStatusFallback(dataObj) {
    const usableEntries = Object.entries(dataObj || {}).filter(([k, v]) =>
        k !== 'status'
        && !isModelSourceField(k)
        && v !== null && v !== undefined
        && typeof v !== 'boolean'
    );
    const byKey = usableEntries.find(([k, v]) => /status|state/i.test(k) && looksLikeStatusText(v));
    if (byKey) return byKey[1];
    const byValue = usableEntries.find(([, v]) => looksLikeStatusText(v));
    if (byValue) return byValue[1];
    return null;
}

function adaptModelInstances(items, mapping, modelId) {
    const fieldMap = (mapping && mapping.fields) || {};
    return (items || []).map((it) => {
        const d = it.data || {};
        const adapted = {...d, id: it.id, _raw: d, data: d, _modelId: modelId || (mapping && mapping.modelId) || it.model_definition_id};
        Object.entries(fieldMap).forEach(([role, fieldName]) => {
            if (fieldName && d[fieldName] !== undefined && d[fieldName] !== null) {
                adapted[role] = d[fieldName];
            }
        });
        const st = adapted.status;
        if (st === undefined || st === null || st === '' || typeof st === 'boolean') {
            const fallback = findStatusFallback(d);
            if (fallback !== null) {
                adapted.status = fallback;
            }
        }
        return adapted;
    });
}

function idcStatusBadgeClass(v) {
    const s = toVal(v);
    if (s === '有效') return 'green';
    if (s === '无效') return 'red';
    if (/在线|运行|正常|启用|online|running|active|ok/i.test(s)) return 'green';
    if (/警告|告警|维护|warn/i.test(s)) return 'yellow';
    if (/离线|故障|停用|停机|下线|offline|down|error|fail/i.test(s)) return 'red';
    return '';
}

function systemStatusText(v) {
    if (v === true || v === 'true') return '有效';
    if (v === false || v === 'false') return '无效';
    const s = String(v ?? '').trim();
    if (!s) return '';
    if (STATUS_TEXT_ONLINE_RE.test(s)) return '有效';
    if (STATUS_TEXT_OFFLINE_RE.test(s)) return '无效';
    return s;
}

function formatDisplayText(value, maxLength = 40) {
    if (value === null || value === undefined || value === '') return '—';
    if (typeof value === 'boolean') return value ? '是' : '否';
    if (Array.isArray(value)) {
        if (value.length === 0) return '—';
        return value.map((item) => formatDisplayText(item, maxLength)).join(', ');
    }
    if (typeof value === 'object') {
        const text = JSON.stringify(value);
        return text.length > maxLength ? `${text.slice(0, maxLength)}...` : text;
    }
    const text = String(value);
    return text.length > maxLength ? `${text.slice(0, maxLength)}...` : text;
}

function getRelationOptionLabel(field, option) {
    if (!option) return '—';
    const displayField = String(field?.relation?.display_field || '').trim();
    if (displayField) {
        const displayValue = option.data?.[displayField];
        if (displayValue !== undefined && displayValue !== null && displayValue !== '') {
            return formatDisplayText(displayValue, 80);
        }
    }
    if (option.label !== undefined && option.label !== null && option.label !== '') {
        return formatDisplayText(option.label, 80);
    }
    if (option.value !== undefined && option.value !== null && option.value !== '') {
        return formatDisplayText(option.value, 80);
    }
    return '—';
}

function isStatusField(field) {
    if (!field) return false;
    if (field.badge_style) return true;
    if (field.type === 'boolean') return true;
    const name = String(field.name || '').toLowerCase();
    const label = String(field.label || '').toLowerCase();
    return name.includes('status') || label.includes('状态');
}

function getDisplayValue(field, value, relationOptionsMap = {}, instance, maxLengthOverride) {
    const maxLength = maxLengthOverride || 40;
    // 自动生成的反向关系（如机柜「所属机房」）自身存储值可能为空/过期，
    // 必须先按目标实例正向字段反查，不能走下面的空值短路（与模型数据页行为一致）
    if (field.type === 'relation' && field.relation?.auto_generated && instance) {
        const targetModelId = field.relation.model_id;
        const sourceFieldName = field.relation.source_field_name;
        const options = relationOptionsMap[`${field.name}_${targetModelId}`] || relationOptionsMap[targetModelId] || [];
        const relatedOptions = options.filter((opt) => {
            const relValue = opt.data?.[sourceFieldName];
            if (Array.isArray(relValue)) return relValue.includes(instance.id);
            return relValue === instance.id;
        });
        if (relatedOptions.length === 0) return '—';
        const labels = relatedOptions.map((opt) => getRelationOptionLabel(field, opt)).filter(Boolean);
        return labels.join('、') || '—';
    }
    if (value === null || value === undefined || value === '') return '—';
    if (field.type === 'relation') {
        const relationTargetModelId = field.relation?.model_id || '';
        const relationOptions = relationOptionsMap[`${field.name}_${relationTargetModelId}`] || relationOptionsMap[relationTargetModelId] || [];
        const optionMap = new Map(relationOptions.map((option) => [option.value, option]));
        const values = Array.isArray(value) ? value : [value];
        const labels = values.map((item) => {
            const option = optionMap.get(item);
            if (!option) return formatDisplayText(item, 80);
            return getRelationOptionLabel(field, option);
        }).filter((item) => item && item !== '—');
        return labels.join('、') || '—';
    }
    if (field.type === 'enum' && Array.isArray(field.enum_options)) {
        const valStr = String(value);
        const opt = field.enum_options.find((o) => {
            const norm = normalizeEnumOption(o);
            return norm.value === valStr;
        });
        if (opt) {
            const norm = normalizeEnumOption(opt);
            return norm.label || norm.value;
        }
    }
    return formatDisplayText(value, maxLength);
}

function getAvatarText(value) {
    const text = String(value || '').trim();
    if (!text) return 'NA';
    return Array.from(text)[0].toUpperCase();
}

function getAvatarColor(seed) {
    const palettes = [
        'orange',
        'purple',
        'green',
        'cyan',
        'pink',
        'red',
        'yellow',
        'blue',
    ];
    const text = String(seed || 'default');
    let total = 0;
    for (let index = 0; index < text.length; index += 1) {
        total += text.charCodeAt(index);
    }
    return palettes[total % palettes.length];
}

function getRelationFullText(field, value, relationOptionsMap = {}, instance) {
    if (field.type === 'relation' && field.relation?.auto_generated && instance) {
        const targetModelId = field.relation.model_id;
        const sourceFieldName = field.relation.source_field_name;
        const options = relationOptionsMap[`${field.name}_${targetModelId}`] || relationOptionsMap[targetModelId] || [];
        const relatedOptions = options.filter((opt) => {
            const relValue = opt.data?.[sourceFieldName];
            if (Array.isArray(relValue)) return relValue.includes(instance.id);
            return relValue === instance.id;
        });
        if (relatedOptions.length === 0) return '';
        return relatedOptions.map((opt) => getRelationOptionLabel(field, opt)).filter(Boolean).join('、');
    }
    if (field.type === 'relation') {
        const relationTargetModelId = field.relation?.model_id || '';
        const relationOptions = relationOptionsMap[`${field.name}_${relationTargetModelId}`] || relationOptionsMap[relationTargetModelId] || [];
        const optionMap = new Map(relationOptions.map((option) => [option.value, option]));
        const values = Array.isArray(value) ? value : [value];
        const labels = values.map((item) => {
            const option = optionMap.get(item);
            if (!option) return formatDisplayText(item, 80);
            return getRelationOptionLabel(field, option);
        }).filter((item) => item && item !== '—');
        return labels.join('、');
    }
    return '';
}

function renderCellContent(field, value, instanceId, relationOptionsMap = {}, onExpandJson, instance, onRelationClick) {
    const displayValue = getDisplayValue(field, value, relationOptionsMap, instance);
    const fullDisplayValue = getDisplayValue(field, value, relationOptionsMap, instance, 9999);

    const enumColorMatch = field.type === 'enum' && value != null && value !== '' && (field.enum_options || []).length > 0
        ? (() => {
            const opt = field.enum_options.find((o) => normalizeEnumOption(o).value === String(value));
            return normalizeEnumOption(opt || value).color;
        })()
        : null;

    if (enumColorMatch) {
        return (
            <span className="instance-cell-text" title={fullDisplayValue} style={{
                display: 'inline-flex', alignItems: 'center', gap: 4,
                padding: '1px 8px', borderRadius: 999,
                fontSize: 12, fontWeight: 500,
                background: enumColorMatch + '18', color: enumColorMatch,
                border: '1px solid ' + enumColorMatch + '30',
            }}>
                <span style={{width: 7, height: 7, borderRadius: '50%', background: enumColorMatch, flexShrink: 0}}/>
                {displayValue}
            </span>
        );
    }

    if (field.type === 'relation') {
        const isAutoGen = !!field.relation?.auto_generated;
        let ids = [];
        let optionLabels = [];
        if (isAutoGen && instance) {
            const targetModelId = field.relation.model_id;
            const sourceFieldName = field.relation.source_field_name;
            const options = relationOptionsMap[`${field.name}_${targetModelId}`] || relationOptionsMap[targetModelId] || [];
            const matched = options.filter((opt) => {
                const relValue = opt.data?.[sourceFieldName];
                if (Array.isArray(relValue)) return relValue.includes(instance.id);
                return relValue === instance.id;
            });
            ids = matched.map((opt) => opt.value);
            optionLabels = matched.map((opt) => ({
                id: opt.value,
                label: getRelationOptionLabel(field, opt),
                data: opt.data || {}
            }));
        } else {
            ids = Array.isArray(value) ? value : (value ? [value] : []);
            const opts = relationOptionsMap[`${field.name}_${field.relation?.model_id}`] || relationOptionsMap[field.relation?.model_id] || [];
            optionLabels = ids.map((id) => {
                const opt = opts.find((o) => o.value === id);
                return {id, label: opt ? getRelationOptionLabel(field, opt) : id, data: opt?.data || {}};
            });
        }
        const avatarColor = getAvatarColor(displayValue);
        if (ids.length > 1) {
            const firstLabel = optionLabels[0]?.label || displayValue;
            return (
                <div className="instance-person-cell" style={{cursor: onRelationClick ? 'pointer' : 'default', gap: 6, minWidth: 0, maxWidth: '100%'}}
                     onClick={(e) => {
                         if (!onRelationClick) return;
                         e.stopPropagation();
                         onRelationClick(field, ids[0], optionLabels);
                     }}>
                    <span
                        className={`instance-avatar avatar-${avatarColor}`}>{String(firstLabel || '').charAt(0).toUpperCase()}</span>
                    <span className="instance-person-text" title={displayValue}>{firstLabel}</span>
                    <span style={{
                        fontSize: 10,
                        color: '#fff',
                        background: 'var(--accent)',
                        borderRadius: 999,
                        padding: '1px 6px',
                        fontWeight: 600,
                        flexShrink: 0
                    }}>+{ids.length - 1}</span>
                </div>
            );
        }
        const clickValue = ids[0];
        if (onRelationClick && clickValue) {
            return (
                <div className="instance-person-cell" style={{cursor: 'pointer'}}
                     title={getRelationFullText(field, value, relationOptionsMap, instance) || displayValue}
                     onClick={(e) => {
                         e.stopPropagation();
                         onRelationClick(field, clickValue);
                     }}>
                    <span
                        className={`instance-avatar avatar-${avatarColor}`}>{String(displayValue || '').charAt(0).toUpperCase()}</span>
                    <span className="instance-person-text">{displayValue}</span>
                </div>
            );
        }
        if (displayValue !== '—') {
            return (
                <div className="instance-person-cell">
                    <span
                        className={`instance-avatar avatar-${avatarColor}`}>{String(displayValue || '').charAt(0).toUpperCase()}</span>
                    <span className="instance-person-text"
                          title={getRelationFullText(field, value, relationOptionsMap, instance) || displayValue}>{displayValue}</span>
                </div>
            );
        }
    }

    if (isStatusField(field) && value) {
        const badgeClass = getBadgeClassName(displayValue);
        return (
            <span className={`instance-badge ${badgeClass}`} title={fullDisplayValue}>
                {displayValue}
            </span>
        );
    }

    return <span className="instance-cell-text" title={fullDisplayValue}>{displayValue}</span>;
}

const IDC_TAB_LABELS = {
    datacenters: '数据中心',
    racks: '机柜',
    machines: '物理资产',
};

function formatIdcDateTime(value) {
    if (!value) return '—';
    const d = new Date(value);
    if (Number.isNaN(d.getTime())) return String(value);
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

// 取得字段关联的数据项（与表格 renderCellContent 的解析保持一致）
function getIdcRelationItems(field, value, instance, relationOptionsMap = {}) {
    if (!field || field.type !== 'relation') return [];
    const targetModelId = field.relation?.model_id || '';
    const options = relationOptionsMap[`${field.name}_${targetModelId}`] || relationOptionsMap[targetModelId] || [];
    if (field.relation?.auto_generated && instance) {
        const sourceFieldName = field.relation.source_field_name;
        return options.filter((opt) => {
            const relValue = opt.data?.[sourceFieldName];
            if (Array.isArray(relValue)) return relValue.includes(instance.id);
            return relValue === instance.id;
        }).map((opt) => ({
            id: opt.value,
            label: getRelationOptionLabel(field, opt),
            data: opt.data || {},
        }));
    }
    const ids = Array.isArray(value) ? value : (value ? [value] : []);
    return ids.map((id) => {
        const opt = options.find((o) => o.value === id);
        return {
            id,
            label: opt ? getRelationOptionLabel(field, opt) : formatDisplayText(id, 80),
            data: opt?.data || {},
        };
    });
}

function getIdcFieldValue(item, field, customFieldKeys) {
    if (!item || !field) return undefined;
    if (customFieldKeys?.includes(field.name)) {
        return (item.custom_fields || {})[field.name];
    }
    if (item[field.name] !== undefined) return item[field.name];
    return item.data?.[field.name];
}

// 详情/关联抽屉中统一的字段值渲染（含关联字段、状态、枚举、JSON 等）
function renderIdcFieldValue(field, value, instance, relationOptionsMap, onOpenRelation) {
    const displayValue = getDisplayValue(field, value, relationOptionsMap, instance, 10000);

    if (field.type === 'relation') {
        const items = getIdcRelationItems(field, value, instance, relationOptionsMap);
        if (items.length === 0) {
            return <span style={{color: 'var(--text-3)'}}>未关联</span>;
        }
        // 与模型数据页一致：只展示第一个关联项，其余用 +N 收起，点击后查看完整关联列表
        const first = items[0];
        const color = getAvatarColor(first.label);
        return (
            <div
                className="instance-person-cell"
                style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 6,
                    minWidth: 0,
                    cursor: onOpenRelation ? 'pointer' : 'default',
                }}
                title={items.map((rel) => rel.label).join('、')}
                onClick={(e) => {
                    if (!onOpenRelation) return;
                    e.stopPropagation();
                    onOpenRelation(field, first, items);
                }}
            >
                <span className={`instance-avatar avatar-${color}`}
                      style={{width: 22, height: 22, fontSize: 10, flexShrink: 0}}>
                    {getAvatarText(first.label)}
                </span>
                <span style={{
                    fontSize: 12,
                    color: 'var(--accent)',
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                    whiteSpace: 'nowrap',
                    maxWidth: 220,
                }}>{first.label}</span>
                {items.length > 1 && (
                    <span style={{
                        fontSize: 10,
                        color: '#fff',
                        background: 'var(--accent)',
                        borderRadius: 999,
                        padding: '1px 6px',
                        fontWeight: 600,
                        flexShrink: 0,
                    }}>+{items.length - 1}</span>
                )}
            </div>
        );
    }

    if (field.type === 'boolean') {
        const truthy = value === true || value === 'true' || value === 1 || value === '1';
        return (
            <span style={{
                display: 'inline-flex',
                alignItems: 'center',
                padding: '2px 8px',
                borderRadius: 4,
                fontSize: 12,
                background: truthy ? 'rgba(34,197,94,0.12)' : 'rgba(239,68,68,0.12)',
                color: truthy ? '#22c55e' : '#ef4444',
            }}>{isStatusField(field) ? (truthy ? '有效' : '无效') : (truthy ? '是' : '否')}</span>
        );
    }

    const isStructured = ['json', 'struct', 'array'].includes(field.type);
    const hasStructuredValue = value != null && value !== '' && !(Array.isArray(value) && value.length === 0);
    if (isStructured && hasStructuredValue) {
        return (
            <pre style={{
                margin: 0,
                fontSize: 11,
                lineHeight: 1.5,
                whiteSpace: 'pre-wrap',
                wordBreak: 'break-all',
                background: '#0d1117',
                color: '#e6edf3',
                padding: '8px 10px',
                borderRadius: 4,
                maxHeight: 200,
                overflowY: 'auto',
            }}>{typeof value === 'string' ? value : JSON.stringify(value, null, 2)}</pre>
        );
    }

    if (field.type === 'enum' && value != null && value !== '' && (field.enum_options || []).length > 0) {
        const opt = field.enum_options.find((o) => normalizeEnumOption(o).value === String(value));
        const norm = normalizeEnumOption(opt || value);
        return (
            <span style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 4,
                padding: '1px 10px',
                borderRadius: 999,
                fontSize: 12,
                fontWeight: 500,
                background: norm.color + '18',
                color: norm.color,
                border: '1px solid ' + norm.color + '30',
            }}>
                <span style={{
                    width: 7,
                    height: 7,
                    borderRadius: '50%',
                    background: norm.color,
                    flexShrink: 0,
                }}/>
                {norm.label || norm.value}
            </span>
        );
    }

    if (isStatusField(field) && displayValue && displayValue !== '—') {
        return <span className={`idc-badge ${idcStatusBadgeClass(displayValue)}`}>{displayValue}</span>;
    }

    if (field.type === 'text') {
        return (
            <div style={{
                fontSize: 12,
                lineHeight: 1.5,
                whiteSpace: 'pre-wrap',
                wordBreak: 'break-all',
                background: 'rgba(128,128,128,0.1)',
                padding: '8px 10px',
                borderRadius: 4,
                maxHeight: 200,
                overflowY: 'auto',
            }}>{displayValue}</div>
        );
    }

    return (
        <span style={{
            fontSize: 13,
            color: 'var(--text-2)',
            wordBreak: 'break-all',
        }}>{displayValue}</span>
    );
}

function DetailInfoCell({label, children, span}) {
    return (
        <div style={{
            padding: '10px 0',
            borderBottom: '1px solid var(--border-2)',
            gridColumn: span ? '1 / -1' : undefined,
        }}>
            <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 3}}>{label}</div>
            <div style={{fontSize: 13, color: 'var(--text-2)', wordBreak: 'break-all'}}>{children}</div>
        </div>
    );
}

function IdcDetailDrawer({
    item,
    tab,
    isModelTab,
    modelDef,
    detailFields,
    customFieldKeys,
    relationOptionsMap,
    inverseRelations,
    inverseLoading,
    builtinRelations,
    agentsMap,
    agentsList,
    agent,
    onClose,
    onOpenRelation,
    onOpenRelated,
    onOpenBuiltinRelationGroup,
    onNavigateInverse,
    onNavigateAgent,
}) {
    if (!item) return null;

    const typeLabel = IDC_TAB_LABELS[tab] || '详情';
    const typeIcon = TABS.find((t) => t.key === tab)?.icon || 'bi bi-card-list';
    const nameField = (detailFields || []).find((f) => f.name === 'name') || (detailFields || [])[0];
    const nameVal = nameField ? getDisplayValue(nameField, getIdcFieldValue(item, nameField, customFieldKeys), relationOptionsMap, item, 80) : '';
    const title = nameVal && nameVal !== '—' ? nameVal : String(item.id ?? '—');

    const fieldDefs = (detailFields || []).filter((f) => f && f.name && !(f.type === 'relation' && f.relation?.auto_generated));
    const forwardRelations = isModelTab
        ? (modelDef?.fields || []).filter((f) => f && f.name && f.type === 'relation' && !f.relation?.auto_generated)
        : [];
    const hasModelRelations = forwardRelations.length > 0 || inverseRelations.length > 0 || inverseLoading;
    const hasBuiltinRelations = !isModelTab && (builtinRelations || []).length > 0;
    const relationTypeText = (field) => {
        const t = field.relation?.relation_type;
        if (t === 'oneToMany' || t === 'one_to_many') return '一对多';
        if (t === 'manyToOne' || t === 'many_to_one') return '多对一';
        if (t === 'manyToMany' || t === 'many_to_many') return '多对多';
        return '一对一';
    };

    const renderAgent = (value) => {
        const agent = value ? (agentsMap?.[value] || (agentsList || []).find((a) => a.agent_id === value)) : null;
        if (!agent) return <span style={{color: 'var(--text-3)'}}>未安装</span>;
        const online = agent.status === 'online';
        return (
            <span
                style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 6,
                    color: online ? '#10b981' : '#ef4444',
                    cursor: onNavigateAgent ? 'pointer' : 'default',
                }}
                onClick={(e) => {
                    if (!onNavigateAgent) return;
                    e.stopPropagation();
                    onNavigateAgent(agent);
                }}
            >
                <span style={{
                    display: 'inline-block',
                    width: 8,
                    height: 8,
                    borderRadius: '50%',
                    background: online ? '#10b981' : '#ef4444',
                }}/>
                {agent.hostname || agent.agent_id?.slice(0, 8)}
            </span>
        );
    };

    return (
        <div className="inspect-drawer-overlay" style={{zIndex: 1200}} onClick={onClose}>
            <div className="inspect-drawer" style={{width: 720}} onClick={(e) => e.stopPropagation()}>
                <div className="inspect-drawer-header">
                    <h3 style={{display: 'flex', alignItems: 'center', gap: 8, minWidth: 0}}>
                        <i className={typeIcon} style={{flexShrink: 0}}/>
                        <span style={{
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                        }} title={title}>{title}</span>
                        <span style={{
                            fontSize: 11,
                            fontWeight: 500,
                            color: 'var(--accent)',
                            background: 'rgba(99,102,241,0.12)',
                            padding: '2px 8px',
                            borderRadius: 999,
                            flexShrink: 0,
                        }}>{typeLabel}</span>
                    </h3>
                    <button className="inspect-drawer-close" onClick={onClose}>✕</button>
                </div>
                <div className="inspect-drawer-body" style={{padding: '0 24px 24px'}}>
                    <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '0 20px'}}>
                        <DetailInfoCell label="ID">
                            <span style={{fontFamily: 'monospace', fontSize: 12}}>{item.id ?? '—'}</span>
                        </DetailInfoCell>
                        {isModelTab ? (
                            <>
                                <DetailInfoCell label="数据状态">
                                    {item.data?.status ? (
                                        <span style={{
                                            display: 'inline-flex',
                                            alignItems: 'center',
                                            padding: '2px 8px',
                                            borderRadius: 4,
                                            fontSize: 12,
                                            background: 'rgba(34,197,94,0.12)',
                                            color: '#22c55e',
                                        }}>有效</span>
                                    ) : (
                                        <span style={{
                                            display: 'inline-flex',
                                            alignItems: 'center',
                                            padding: '2px 8px',
                                            borderRadius: 4,
                                            fontSize: 12,
                                            background: 'rgba(239,68,68,0.12)',
                                            color: '#ef4444',
                                        }}>无效</span>
                                    )}
                                </DetailInfoCell>
                                <DetailInfoCell label="创建者">{item.username || item.creator || '—'}</DetailInfoCell>
                                {item.created_at && (
                                    <DetailInfoCell label="创建时间">{formatIdcDateTime(item.created_at)}</DetailInfoCell>
                                )}
                                {item.updated_at && (
                                    <DetailInfoCell label="更新时间">{formatIdcDateTime(item.updated_at)}</DetailInfoCell>
                                )}
                                <DetailInfoCell label="维护人">{item.data?.maintainer || '—'}</DetailInfoCell>
                                {tab === 'machines' && (
                                    <DetailInfoCell label="Agent">{renderAgent(agent?.agent_id)}</DetailInfoCell>
                                )}
                            </>
                        ) : (
                            <DetailInfoCell label="记录类型">{typeLabel}</DetailInfoCell>
                        )}
                    </div>

                    <div style={{margin: '16px 0', borderTop: '1px solid var(--border-2)'}}/>
                    <div style={{
                        marginBottom: 10,
                        fontSize: 13,
                        fontWeight: 600,
                        color: 'var(--text)',
                        display: 'flex',
                        alignItems: 'center',
                        gap: 6,
                    }}>
                        <i className="bi bi-card-list" style={{fontSize: 14}}/> 字段数据
                    </div>

                    {fieldDefs.length === 0 ? (
                        <div style={{fontSize: 13, color: 'var(--text-3)'}}>暂无字段数据</div>
                    ) : (
                        <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10}}>
                            {fieldDefs.map((field) => {
                                const value = getIdcFieldValue(item, field, customFieldKeys);
                                const isWide = ['json', 'struct', 'array', 'text'].includes(field.type);
                                return (
                                    <div key={field.id || field.name} style={{
                                        gridColumn: isWide ? '1 / -1' : undefined,
                                        background: 'rgba(128,128,128,0.08)',
                                        borderRadius: 8,
                                        padding: '10px 14px',
                                    }}>
                                        <div style={{
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 5,
                                            marginBottom: 5,
                                        }}>
                                            <span style={{
                                                fontSize: 13,
                                                fontWeight: 600,
                                                color: 'var(--text)',
                                            }}>{field.label || field.name}</span>
                                            <code style={{
                                                fontSize: 10,
                                                color: 'var(--text-3)',
                                                padding: '1px 4px',
                                                borderRadius: 3,
                                                border: '1px solid var(--border-2)',
                                            }}>{field.name}</code>
                                        </div>
                                        <div>
                                            {!isModelTab && field.name === 'agent_id'
                                                ? renderAgent(value)
                                                : renderIdcFieldValue(field, value, item, relationOptionsMap, onOpenRelation)}
                                        </div>
                                    </div>
                                );
                            })}
                        </div>
                    )}

                    {isModelTab && hasModelRelations && (
                        <div>
                            <div style={{margin: '16px 0', borderTop: '1px solid var(--border-2)'}}/>
                            <div style={{
                                marginBottom: 10,
                                fontSize: 13,
                                fontWeight: 600,
                                color: 'var(--text)',
                                display: 'flex',
                                alignItems: 'center',
                                gap: 6,
                            }}>
                                <i className="bi bi-diagram-3" style={{fontSize: 14}}/> 关联关系
                            </div>
                            {forwardRelations.length > 0 && (
                                <div style={{marginBottom: 16}}>
                                    <div style={{
                                        fontSize: 12,
                                        color: 'var(--text-3)',
                                        marginBottom: 6,
                                    }}>正向关联（本实例引用的关联数据）
                                    </div>
                                    <div style={{
                                        border: '1px solid var(--border-2)',
                                        borderRadius: 8,
                                        overflow: 'hidden',
                                    }}>
                                        <div style={{maxHeight: 240, overflowY: 'auto'}}>
                                            <table style={{
                                                width: '100%',
                                                borderCollapse: 'collapse',
                                                fontSize: 12,
                                            }}>
                                                <thead>
                                                <tr style={{background: 'rgba(128,128,128,0.08)'}}>
                                                    <th style={{
                                                        padding: '8px 12px',
                                                        textAlign: 'left',
                                                        fontWeight: 600,
                                                        color: 'var(--text)',
                                                        borderBottom: '1px solid var(--border-2)',
                                                    }}>字段
                                                    </th>
                                                    <th style={{
                                                        padding: '8px 12px',
                                                        textAlign: 'left',
                                                        fontWeight: 600,
                                                        color: 'var(--text)',
                                                        borderBottom: '1px solid var(--border-2)',
                                                    }}>关系类型
                                                    </th>
                                                    <th style={{
                                                        padding: '8px 12px',
                                                        textAlign: 'left',
                                                        fontWeight: 600,
                                                        color: 'var(--text)',
                                                        borderBottom: '1px solid var(--border-2)',
                                                    }}>关联数据
                                                    </th>
                                                </tr>
                                                </thead>
                                                <tbody>
                                                {forwardRelations.map((field) => {
                                                    const value = getIdcFieldValue(item, field, customFieldKeys);
                                                    return (
                                                        <tr key={field.id || field.name}>
                                                            <td style={{
                                                                padding: '8px 12px',
                                                                borderBottom: '1px solid var(--border-2)',
                                                                color: 'var(--text-2)',
                                                            }}>
                                                                <span style={{fontWeight: 500}}>{field.label || field.name}</span>
                                                                <code style={{
                                                                    fontSize: 10,
                                                                    color: 'var(--text-3)',
                                                                    marginLeft: 4,
                                                                    padding: '1px 3px',
                                                                    borderRadius: 3,
                                                                    border: '1px solid var(--border-2)',
                                                                }}>{field.name}</code>
                                                            </td>
                                                            <td style={{
                                                                padding: '8px 12px',
                                                                borderBottom: '1px solid var(--border-2)',
                                                            }}>
                                                                <span style={{
                                                                    fontSize: 10,
                                                                    color: 'var(--accent)',
                                                                    padding: '1px 6px',
                                                                    borderRadius: 3,
                                                                    background: 'rgba(99,102,241,0.1)',
                                                                }}>{relationTypeText(field)}</span>
                                                            </td>
                                                            <td style={{
                                                                padding: '8px 12px',
                                                                borderBottom: '1px solid var(--border-2)',
                                                                color: 'var(--text-2)',
                                                                maxWidth: 300,
                                                            }}>
                                                                {renderIdcFieldValue(field, value, item, relationOptionsMap, onOpenRelation)}
                                                            </td>
                                                        </tr>
                                                    );
                                                })}
                                                </tbody>
                                            </table>
                                        </div>
                                    </div>
                                </div>
                            )}
                            {(inverseLoading || inverseRelations.length > 0) && (
                                <div>
                                    <div style={{
                                        fontSize: 12,
                                        color: 'var(--text-3)',
                                        marginBottom: 6,
                                    }}>反向关联（其他模型引用本实例的数据）
                                    </div>
                                    <div style={{
                                        border: '1px solid var(--border-2)',
                                        borderRadius: 8,
                                        overflow: 'hidden',
                                    }}>
                                        <div style={{maxHeight: 240, overflowY: 'auto'}}>
                                            {inverseLoading ? (
                                                <div style={{
                                                    padding: '14px 12px',
                                                    fontSize: 12,
                                                    color: 'var(--text-3)',
                                                }}><i className="bi bi-arrow-repeat spin"/> 加载中...</div>
                                            ) : (
                                                <table style={{
                                                    width: '100%',
                                                    borderCollapse: 'collapse',
                                                    fontSize: 12,
                                                }}>
                                                    <thead>
                                                    <tr style={{background: 'rgba(128,128,128,0.08)'}}>
                                                        <th style={inverseThStyle}>来源模型</th>
                                                        <th style={inverseThStyle}>关联字段</th>
                                                        <th style={inverseThStyle}>关联实例</th>
                                                    </tr>
                                                    </thead>
                                                    <tbody>
                                                    {inverseRelations.map((rel, idx) => (
                                                        <tr key={`${rel.source_instance_id || idx}-${idx}`}>
                                                            <td style={inverseTdStyle}>
                                                                <span
                                                                    style={{
                                                                        color: 'var(--accent)',
                                                                        cursor: 'pointer',
                                                                        fontWeight: 500,
                                                                    }}
                                                                    onClick={() => onNavigateInverse?.(rel)}
                                                                >{rel.source_model_name || '—'}</span>
                                                            </td>
                                                            <td style={inverseTdStyle}>
                                                                {rel.source_field_label || rel.source_field_name || '—'}
                                                            </td>
                                                            <td style={{
                                                                ...inverseTdStyle,
                                                                maxWidth: 300,
                                                                overflow: 'hidden',
                                                                textOverflow: 'ellipsis',
                                                                whiteSpace: 'nowrap',
                                                            }}>
                                                                {rel.source_instance_id ? (
                                                                    <span
                                                                        style={{
                                                                            color: 'var(--accent)',
                                                                            cursor: 'pointer',
                                                                        }}
                                                                        title={rel.source_instance_label || ''}
                                                                        onClick={() => onNavigateInverse?.(rel)}
                                                                    >{rel.source_instance_label || '—'}</span>
                                                                ) : (rel.source_instance_label || '—')}
                                                            </td>
                                                        </tr>
                                                    ))}
                                                    </tbody>
                                                </table>
                                            )}
                                        </div>
                                    </div>
                                </div>
                            )}
                        </div>
                    )}

                    {hasBuiltinRelations && (
                        <div>
                            <div style={{margin: '16px 0', borderTop: '1px solid var(--border-2)'}}/>
                            <div style={{
                                marginBottom: 10,
                                fontSize: 13,
                                fontWeight: 600,
                                color: 'var(--text)',
                                display: 'flex',
                                alignItems: 'center',
                                gap: 6,
                            }}>
                                <i className="bi bi-diagram-3" style={{fontSize: 14}}/> 关联关系
                            </div>
                            {builtinRelations.map((group) => (
                                <div key={group.key} style={{marginBottom: 14}}>
                                    <div style={{
                                        fontSize: 12,
                                        color: 'var(--text-3)',
                                        marginBottom: 6,
                                    }}>{group.label}（{group.items.length}）
                                    </div>
                                    {group.items.length === 0 ? (
                                        <div style={{
                                            fontSize: 12,
                                            color: 'var(--text-3)',
                                            padding: '8px 12px',
                                            border: '1px dashed var(--border-2)',
                                            borderRadius: 8,
                                        }}>未关联</div>
                                    ) : (() => {
                                        const first = group.items[0];
                                        const label = first.name || first.id || '—';
                                        const color = getAvatarColor(label);
                                        return (
                                            <span
                                                className="instance-person-cell"
                                                style={{
                                                    display: 'inline-flex',
                                                    alignItems: 'center',
                                                    gap: 6,
                                                    cursor: onOpenRelated ? 'pointer' : 'default',
                                                    background: 'rgba(128,128,128,0.08)',
                                                    borderRadius: 999,
                                                    padding: '4px 10px 4px 4px',
                                                    maxWidth: '100%',
                                                    minWidth: 0,
                                                }}
                                                title={group.items.map((it) => it.name || it.id || '—').join('、')}
                                                onClick={(e) => {
                                                    if (!onOpenRelated) return;
                                                    e.stopPropagation();
                                                    if (group.items.length > 1) {
                                                        onOpenBuiltinRelationGroup?.(group);
                                                    } else {
                                                        onOpenRelated(group.tab, first);
                                                    }
                                                }}
                                            >
                                                <span className={`instance-avatar avatar-${color}`}
                                                      style={{width: 22, height: 22, fontSize: 10, flexShrink: 0}}>
                                                    {getAvatarText(label)}
                                                </span>
                                                <span style={{
                                                    fontSize: 12,
                                                    color: 'var(--accent)',
                                                    overflow: 'hidden',
                                                    textOverflow: 'ellipsis',
                                                    whiteSpace: 'nowrap',
                                                    maxWidth: 220,
                                                }}>{label}</span>
                                                {group.items.length > 1 && (
                                                    <span style={{
                                                        fontSize: 10,
                                                        color: '#fff',
                                                        background: 'var(--accent)',
                                                        borderRadius: 999,
                                                        padding: '1px 6px',
                                                        fontWeight: 600,
                                                        flexShrink: 0,
                                                    }}>+{group.items.length - 1}</span>
                                                )}
                                            </span>
                                        );
                                    })()}
                                </div>
                            ))}
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
}

const inverseThStyle = {
    padding: '8px 12px',
    textAlign: 'left',
    fontWeight: 600,
    color: 'var(--text)',
    borderBottom: '1px solid var(--border-2)',
};

const inverseTdStyle = {
    padding: '8px 12px',
    borderBottom: '1px solid var(--border-2)',
    color: 'var(--text-2)',
};

function IdcRelationDrawer({detail, relationOptionsMap, onClose, onBack, onSelect, onSelectBuiltin, onNavigateModel}) {
    if (!detail) return null;
    const {instance, targetModel, fieldName, optionLabels, builtin} = detail;
    const modelFields = (targetModel?.fields || []).filter((f) => f && f.name
        && !['status', 'createTime', 'creator', 'updated_at', 'maintainer'].includes(f.name)
        && !(f.type === 'relation' && f.relation?.auto_generated));
    const targetModelKey = targetModel?.id || targetModel?.model_id || '';
    const title = instance
        ? `${fieldName} — 关联实例详情`
        : `${fieldName} — 关联列表（${optionLabels?.length || 0} 项）`;

    return (
        <div className="inspect-drawer-overlay" style={{zIndex: 1300}} onClick={onClose}>
            <div className="inspect-drawer" style={{width: 720}} onClick={(e) => e.stopPropagation()}>
                <div className="inspect-drawer-header">
                    <h3 style={{display: 'flex', alignItems: 'center', gap: 8, minWidth: 0}}>
                        {instance && optionLabels?.length > 1 && (
                            <button
                                onClick={onBack}
                                title="返回关联列表"
                                style={{
                                    border: 'none',
                                    background: 'transparent',
                                    color: 'var(--text-2)',
                                    cursor: 'pointer',
                                    padding: '2px 4px',
                                    flexShrink: 0,
                                }}
                            ><i className="bi bi-arrow-left"/></button>
                        )}
                        <i className="bi bi-diagram-3" style={{flexShrink: 0}}/>
                        <span style={{
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                        }} title={title}>{title}</span>
                    </h3>
                    <button className="inspect-drawer-close" onClick={onClose}>✕</button>
                </div>
                <div className="inspect-drawer-body" style={{padding: '0 24px 24px'}}>
                    {instance ? (
                        <>
                            <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '0 20px'}}>
                                <DetailInfoCell label="所属模型">
                                    {targetModelKey ? (
                                        <span
                                            style={{color: 'var(--accent)', cursor: 'pointer', fontWeight: 500}}
                                            onClick={() => onNavigateModel?.(targetModelKey)}
                                        >{targetModel?.name || '—'}({targetModel?.model_id || targetModelKey})</span>
                                    ) : '—'}
                                </DetailInfoCell>
                                <DetailInfoCell label="ID">
                                    <span style={{fontFamily: 'monospace', fontSize: 12}}>{instance.id}</span>
                                </DetailInfoCell>
                                <DetailInfoCell label="数据状态">
                                    {instance.data?.status ? (
                                        <span style={{
                                            display: 'inline-flex',
                                            padding: '2px 8px',
                                            borderRadius: 4,
                                            fontSize: 12,
                                            background: 'rgba(34,197,94,0.12)',
                                            color: '#22c55e',
                                        }}>有效</span>
                                    ) : (
                                        <span style={{
                                            display: 'inline-flex',
                                            padding: '2px 8px',
                                            borderRadius: 4,
                                            fontSize: 12,
                                            background: 'rgba(239,68,68,0.12)',
                                            color: '#ef4444',
                                        }}>无效</span>
                                    )}
                                </DetailInfoCell>
                                <DetailInfoCell label="创建者">{instance.username || instance.creator || '—'}</DetailInfoCell>
                                {instance.created_at && (
                                    <DetailInfoCell label="创建时间">{formatIdcDateTime(instance.created_at)}</DetailInfoCell>
                                )}
                                {instance.updated_at && (
                                    <DetailInfoCell label="更新时间">{formatIdcDateTime(instance.updated_at)}</DetailInfoCell>
                                )}
                                <DetailInfoCell label="维护人">{instance.data?.maintainer || '—'}</DetailInfoCell>
                            </div>
                            <div style={{margin: '16px 0', borderTop: '1px solid var(--border-2)'}}/>
                            <div style={{
                                marginBottom: 10,
                                fontSize: 13,
                                fontWeight: 600,
                                color: 'var(--text)',
                                display: 'flex',
                                alignItems: 'center',
                                gap: 6,
                            }}>
                                <i className="bi bi-card-list" style={{fontSize: 14}}/> 字段数据
                            </div>
                            {modelFields.length === 0 ? (
                                <div style={{fontSize: 13, color: 'var(--text-3)'}}>暂无字段数据</div>
                            ) : (
                                <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10}}>
                                    {modelFields.map((field) => {
                                        const value = instance.data?.[field.name] !== undefined
                                            ? instance.data[field.name]
                                            : instance[field.name];
                                        const isWide = ['json', 'struct', 'array', 'text'].includes(field.type);
                                        return (
                                            <div key={field.id || field.name} style={{
                                                gridColumn: isWide ? '1 / -1' : undefined,
                                                background: 'rgba(128,128,128,0.08)',
                                                borderRadius: 8,
                                                padding: '10px 14px',
                                            }}>
                                                <div style={{
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 5,
                                                    marginBottom: 5,
                                                }}>
                                                    <span style={{
                                                        fontSize: 13,
                                                        fontWeight: 600,
                                                        color: 'var(--text)',
                                                    }}>{field.label || field.name}</span>
                                                    <code style={{
                                                        fontSize: 10,
                                                        color: 'var(--text-3)',
                                                        padding: '1px 4px',
                                                        borderRadius: 3,
                                                        border: '1px solid var(--border-2)',
                                                    }}>{field.name}</code>
                                                </div>
                                                <div>
                                                    {renderIdcFieldValue(field, value, instance, relationOptionsMap, null)}
                                                </div>
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                        </>
                    ) : (
                        <>
                            {(optionLabels || []).length === 0 ? (
                                <div style={{
                                    padding: '20px 0',
                                    fontSize: 13,
                                    color: 'var(--text-3)',
                                    textAlign: 'center',
                                }}>暂无关联数据</div>
                            ) : (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 8, paddingTop: 12}}>
                                    {(optionLabels || []).map((rel) => {
                                        const color = getAvatarColor(rel.label);
                                        const ipVal = rel.data?.ip || rel.data?.management_ip || rel.data?.manage_ip || '';
                                        return (
                                            <div
                                                key={rel.id}
                                                style={{
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 10,
                                                    padding: '10px 12px',
                                                    border: '1px solid var(--border-2)',
                                                    borderRadius: 8,
                                                    cursor: 'pointer',
                                                }}
                                                onClick={() => (builtin ? onSelectBuiltin?.(rel) : onSelect?.(rel))}
                                            >
                                                <span className={`instance-avatar avatar-${color}`}
                                                      style={{width: 30, height: 30, fontSize: 12}}>
                                                    {getAvatarText(rel.label)}
                                                </span>
                                                <div style={{flex: 1, minWidth: 0}}>
                                                    <div style={{
                                                        fontSize: 13,
                                                        color: 'var(--text)',
                                                        fontWeight: 500,
                                                        overflow: 'hidden',
                                                        textOverflow: 'ellipsis',
                                                        whiteSpace: 'nowrap',
                                                    }}>{rel.label || rel.id}</div>
                                                    {ipVal && (
                                                        <div style={{
                                                            fontSize: 11,
                                                            color: 'var(--text-3)',
                                                            marginTop: 2,
                                                        }}>{ipVal}</div>
                                                    )}
                                                </div>
                                                <i className="bi bi-chevron-right"
                                                   style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                        </>
                    )}
                </div>
            </div>
        </div>
    );
}

function apiBase() {
    return getAiGraphApiBase();
}

function authHeaders() {
    const t = getStoredAuthToken();
    return t ? {Authorization: `Bearer ${t}`} : {};
}

// 统一把非 2xx 响应翻译成中文提示：后端给了 error 就直接用（后端已把数据库错误脱敏）；
// 拿不到 error 时（代理/网关返回 HTML、后端未就绪等）给出可行动的说明，而不是裸的 "HTTP 500"
async function apiErrorMessage(resp) {
    const err = await resp.json().catch(() => null);
    if (err && typeof err.error === 'string' && err.error.trim()) return err.error;
    if (resp.status === 401) return '登录已失效，请重新登录后再试';
    if (resp.status === 403) return '没有权限执行此操作';
    if (resp.status === 404) return '接口不存在，请确认后端已更新到新版本';
    if (resp.status >= 500) return '后端服务未正常响应，请确认 cmdb-server 已重启后再试';
    return `请求失败（HTTP ${resp.status}）`;
}

async function apiGet(path) {
    const base = apiBase();
    const resp = await fetch(`${base}/api/graph${path}`, {headers: authHeaders()});
    if (!resp.ok) {
        throw new Error(await apiErrorMessage(resp));
    }
    return resp.json();
}

async function apiPost(path, body) {
    const base = apiBase();
    const resp = await fetch(`${base}/api/graph${path}`, {
        method: 'POST',
        headers: {'Content-Type': 'application/json', ...authHeaders()},
        body: JSON.stringify(body),
    });
    if (!resp.ok) {
        throw new Error(await apiErrorMessage(resp));
    }
    return resp.json();
}

async function apiPut(path, body) {
    const base = apiBase();
    const resp = await fetch(`${base}/api/graph${path}`, {
        method: 'PUT',
        headers: {'Content-Type': 'application/json', ...authHeaders()},
        body: JSON.stringify(body),
    });
    if (!resp.ok) {
        throw new Error(await apiErrorMessage(resp));
    }
    return resp.json();
}

async function apiDelete(path) {
    const base = apiBase();
    const resp = await fetch(`${base}/api/graph${path}`, {
        method: 'DELETE',
        headers: authHeaders(),
    });
    if (!resp.ok) {
        throw new Error(await apiErrorMessage(resp));
    }
    return resp.json();
}

function EnumColumnFilter({field, value, onChange}) {
    const [open, setOpen] = useState(false);
    const [panelPos, setPanelPos] = useState({top: 0, left: 0});
    const ref = useRef(null);
    const iconRef = useRef(null);

    useEffect(() => {
        if (!open) return;
        const handleClickOutside = (e) => {
            if (ref.current && !ref.current.contains(e.target) && !(e.target.closest && e.target.closest('.enum-col-filter-panel'))) {
                setOpen(false);
            }
        };
        const handleScrollOrResize = () => setOpen(false);
        document.addEventListener('mousedown', handleClickOutside);
        document.addEventListener('scroll', handleScrollOrResize, true);
        window.addEventListener('resize', handleScrollOrResize);
        return () => {
            document.removeEventListener('mousedown', handleClickOutside);
            document.removeEventListener('scroll', handleScrollOrResize, true);
            window.removeEventListener('resize', handleScrollOrResize);
        };
    }, [open]);

    const options = useMemo(
        () => (field.enum_options || [])
            .map((o) => normalizeEnumOption(o))
            .filter((o) => o.value !== '' && o.value !== null && o.value !== undefined),
        [field]
    );

    const handleToggle = () => {
        if (!open && iconRef.current) {
            const rect = iconRef.current.getBoundingClientRect();
            const left = Math.max(8, Math.min(rect.left, window.innerWidth - 170));
            const estHeight = Math.min(264, 38 + 29 * (options.length + 1));
            let top = rect.bottom + 6;
            if (top + estHeight > window.innerHeight - 8) {
                top = Math.max(8, rect.top - estHeight - 6);
            }
            setPanelPos({top, left});
        }
        setOpen((prev) => !prev);
    };

    const handleSelect = (val) => {
        onChange(val);
        setOpen(false);
    };

    return (
        <span className="enum-col-filter" ref={ref}>
            <span
                ref={iconRef}
                className={`enum-col-filter-icon${value ? ' is-active' : ''}`}
                title={value ? `筛选：${value}` : '筛选'}
                onClick={(e) => {
                    e.stopPropagation();
                    handleToggle();
                }}
            >
                <i className="bi bi-funnel-fill"/>
            </span>
            {open && createPortal(
                <div className="enum-col-filter-panel"
                     style={{position: 'fixed', top: panelPos.top, left: panelPos.left}}>
                    <div className="enum-col-filter-header">{field.label || field.name}</div>
                    <div
                        className={`enum-col-filter-option${!value ? ' is-active' : ''}`}
                        onClick={() => handleSelect('')}
                    >
                        <span className="enum-col-filter-check">{!value ? '✓' : ''}</span>
                        <span>全部</span>
                    </div>
                    {options.map((opt) => (
                        <div
                            key={opt.value}
                            className={`enum-col-filter-option${value === opt.value ? ' is-active' : ''}`}
                            onClick={() => handleSelect(opt.value)}
                        >
                            <span className="enum-col-filter-check">{value === opt.value ? '✓' : ''}</span>
                            <span className="enum-col-filter-dot" style={{background: opt.color}}/>
                            <span>{opt.value}</span>
                        </div>
                    ))}
                </div>,
                document.body
            )}
        </span>
    );
}

function DataTable({
                       columns,
                       fields,
                       items,
                       onEdit,
                       onDelete,
                       renderers,
                       customColumns,
                       customFields,
                       onManageColumns,
                       onReorderColumns,
                       selectedIds,
                       onToggleSelect,
                       onSelectAll,
                       rowIdKey,
                       onBatchDelete,
                       deletingSelected,
                       extraActions,
                       displayColumns,
                       originalColumns,
                       onHeaderRename,
                       readOnly,
                       enumFields,
                       enumFilters,
                       onEnumFilterChange,
                       onRowClick,
                   }) {
    const allColumns = displayColumns || [...columns, ...(customColumns || [])];
    const allOriginalColumns = originalColumns || allColumns;
    const allFields = [...fields, ...(customFields || [])];
    const showCheckbox = !!selectedIds && !readOnly;
    const rowActionsVisible = !readOnly;
    const allSelected = items.length > 0 && items.every(item => selectedIds.has(item[rowIdKey || 'id']));
    const colSpan = allColumns.length + 1 + (showCheckbox ? 1 : 0);
    const [editingHeaderIdx, setEditingHeaderIdx] = useState(null);
    const [editingHeaderValue, setEditingHeaderValue] = useState('');
    const editInputRef = useRef(null);

    useEffect(() => {
        if (editingHeaderIdx !== null && editInputRef.current) {
            editInputRef.current.focus();
            editInputRef.current.select();
        }
    }, [editingHeaderIdx]);

    const handleHeaderDoubleClick = (idx) => {
        if (!onHeaderRename) return;
        setEditingHeaderIdx(idx);
        setEditingHeaderValue(allColumns[idx]);
    };

    const handleHeaderRenameSave = () => {
        if (editingHeaderIdx === null) return;
        const original = allOriginalColumns[editingHeaderIdx];
        const currentDisplay = allColumns[editingHeaderIdx];
        const val = editingHeaderValue.trim();
        if (val && val !== currentDisplay && onHeaderRename) {
            onHeaderRename(original, val);
        }
        setEditingHeaderIdx(null);
    };

    const handleHeaderRenameKeyDown = (e) => {
        if (e.key === 'Enter') {
            handleHeaderRenameSave();
        } else if (e.key === 'Escape') {
            setEditingHeaderIdx(null);
        }
    };
    return (
        <div className="idc-table-wrap">
            {rowActionsVisible && onBatchDelete && selectedIds?.size > 0 && (
                <div className="idc-batch-bar">
                    <span>已选择 {selectedIds.size} 项</span>
                    <button className="idc-btn idc-btn-xs idc-btn-danger" onClick={onBatchDelete}
                            disabled={deletingSelected}>
                        <i className="bi bi-trash"/> {deletingSelected ? '删除中...' : `删除选中 (${selectedIds.size})`}
                    </button>
                </div>
            )}
            <table className="idc-table">
                <thead>
                <tr>
                    {showCheckbox && (
                        <th style={{width: 36}}>
                            <input type="checkbox" checked={allSelected}
                                   onChange={e => onSelectAll(e.target.checked)}/>
                        </th>
                    )}
                    {allColumns.map((c, i) => {
                        const fld = allFields[i];
                        const enumDef = (enumFields || []).find(ef => ef && fld && ef.name === fld && (ef.enum_options || []).length > 0);
                        return (
                            <th key={i}
                                onDoubleClick={() => handleHeaderDoubleClick(i)}
                                title={onHeaderRename ? '双击重命名' : undefined}
                                style={onHeaderRename ? {
                                    cursor: 'pointer',
                                    userSelect: 'none',
                                    minWidth: 80
                                } : undefined}>
                                {editingHeaderIdx === i ? (
                                    <input
                                        ref={editInputRef}
                                        type="text"
                                        value={editingHeaderValue}
                                        onChange={e => setEditingHeaderValue(e.target.value)}
                                        onBlur={handleHeaderRenameSave}
                                        onKeyDown={handleHeaderRenameKeyDown}
                                        style={{
                                            width: '100%',
                                            minWidth: 120,
                                            padding: '4px 6px',
                                            border: '1px solid var(--accent)',
                                            borderRadius: 3,
                                            background: 'var(--bg)',
                                            color: 'var(--text)',
                                            fontSize: 12,
                                            outline: 'none',
                                            boxSizing: 'border-box',
                                            margin: 0,
                                        }}
                                    />
                                ) : (
                                    <span className="instance-th-wrap">
                                    <span>{c}</span>
                                        {enumDef && onEnumFilterChange && (
                                            <EnumColumnFilter
                                                field={enumDef}
                                                value={(enumFilters || {})[enumDef.name] || ''}
                                                onChange={(val) => onEnumFilterChange(enumDef.name, val)}
                                            />
                                        )}
                                </span>
                                )}
                            </th>
                        );
                    })}
                    <th className="idc-th-actions" style={{width: 280}}>
                        <div style={{display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 4}}>
                            操作
                            <button className="idc-btn idc-btn-xs" onClick={onManageColumns} title="管理表头"
                                    disabled={readOnly}>
                                <i className="bi bi-gear"/>
                            </button>
                            <button className="idc-btn idc-btn-xs" onClick={onReorderColumns} title="调整列顺序"
                                    disabled={readOnly}>
                                <i className="bi bi-arrow-up-down"/> 排序
                            </button>
                        </div>
                    </th>
                </tr>
                </thead>
                <tbody>
                {items.length === 0 ? (
                    <tr>
                        <td colSpan={colSpan} className="idc-empty">暂无数据</td>
                    </tr>
                ) : items.map((item, idx) => {
                    if (!item) return null;
                    const id = item[rowIdKey || 'id'];
                    return (
                        <tr key={id ?? idx}
                            className={selectedIds?.has(id) ? 'selected' : ''}
                            style={onRowClick ? {cursor: 'pointer'} : undefined}
                            onClick={(e) => {
                                if (!onRowClick) return;
                                // 避免点击复选框、操作按钮、链接、输入框时同时打开详情
                                if (e.target.closest('button, a, input, select, textarea, label')) return;
                                onRowClick(item);
                            }}>
                            {showCheckbox && (
                                <td style={{textAlign: 'center'}}>
                                    <input type="checkbox" checked={selectedIds.has(id)}
                                           onChange={() => onToggleSelect(id)}/>
                                </td>
                            )}
                            {allFields.map((f, i) => {
                                const val = customFields?.includes(f) ? (item.custom_fields || {})[f] : item[f];
                                return (
                                    <td key={i} title={toVal(val)}>
                                        {renderers?.[f] ? renderers[f](val, item) : toVal(val)}
                                    </td>
                                );
                            })}
                            <td className="idc-td-actions">
                                <button className="idc-btn idc-btn-sm" onClick={() => onEdit(item)}
                                        disabled={!rowActionsVisible}
                                        title={rowActionsVisible ? undefined : '模型数据请在「模型数据」页面维护'}>
                                    <i className="bi bi-pencil-square"/>
                                </button>
                                {extraActions?.map((action, ai) => {
                                    const label = typeof action.label === 'function' ? action.label(item) : action.label;
                                    const className = typeof action.className === 'function' ? action.className(item) : (action.className || '');
                                    const disabled = typeof action.disabled === 'function' ? action.disabled(item) : action.disabled;
                                    const icon = typeof action.icon === 'function' ? action.icon(item) : action.icon;
                                    return (
                                        <button key={ai} className={"idc-btn idc-btn-sm " + className}
                                                disabled={disabled} onClick={() => action.onClick(item)}>
                                            {icon && <i className={icon}/>} {label}
                                        </button>
                                    );
                                })}
                                <button className="idc-btn idc-btn-sm idc-btn-danger" onClick={() => onDelete(item)}
                                        disabled={!rowActionsVisible}
                                        title={rowActionsVisible ? undefined : '模型数据请在「模型数据」页面维护'}>
                                    <i className="bi bi-trash"/>
                                </button>
                            </td>
                        </tr>
                    );
                })}
                </tbody>
            </table>
        </div>
    );
}

function DropdownPortal({items, position, className}) {
    const style = {top: position.top};
    if (position.right !== undefined) {
        style.right = position.right;
    } else {
        style.left = position.left;
    }
    return createPortal(
        <div className={`idc-dropdown-portal ${className || ''}`} style={style}>
            {items.map((item, i) => (
                <button key={i} onClick={item.onClick}>
                    {item.icon && <i className={item.icon} style={{marginRight: 6}}/>}
                    {item.label}
                    {item.count !== undefined && <span className="idc-dp-count">{item.count}</span>}
                </button>
            ))}
        </div>,
        document.body
    );
}

function ImportModal({show, onClose, onImport, onImportWithCustom, headerLabels}) {
    const fileInputRef = useRef(null);
    const [importing, setImporting] = useState(false);
    const [importDragging, setImportDragging] = useState(false);

    function buildDynamicHeaderMap(baseMap, labels) {
        if (!labels || Object.keys(labels).length === 0) return baseMap;
        const dynamic = {};
        for (const [original, fieldKey] of Object.entries(baseMap)) {
            const display = labels[original] || original;
            dynamic[display] = fieldKey;
            dynamic[original] = fieldKey;
        }
        return dynamic;
    }

    function detectType(filename) {
        const name = filename.toLowerCase();
        if (name.includes('idcrack') || name.includes('rack') || name.includes('机柜')) return 'racks';
        if (name.includes('idc') && !name.includes('rack')) return 'datacenters';
        if (name.includes('physicalmachine') || name.includes('machine') || name.includes('物理资产') || name.includes('server')) return 'machines';
        return null;
    }

    async function loadCustomDefsForType(type) {
        try {
            const data = await apiGet(`/idc/custom-field-defs?type=${type}`);
            const map = {};
            (data.items || []).forEach(d => {
                map[d.field_label] = d.field_key;
            });
            return map;
        } catch {
            return {};
        }
    }

    const processFiles = async (files) => {
        if (!files || files.length === 0) return;

        setImporting(true);
        try {
            const XLSX = await import('xlsx-js-style');
            const result = {datacenters: [], racks: [], machines: []};
            const customHeaderMap = {datacenters: {}, racks: {}, machines: {}};

            for (const file of files) {
                const type = detectType(file.name);
                if (!type) {
                    console.warn('跳过无法识别类型的文件:', file.name);
                    continue;
                }

                const headerMap = type === 'datacenters' ? buildDynamicHeaderMap(DC_HEADER_MAP, headerLabels)
                    : type === 'racks' ? buildDynamicHeaderMap(RACK_HEADER_MAP, headerLabels)
                        : buildDynamicHeaderMap(MACHINE_HEADER_MAP, headerLabels);

                if (Object.keys(customHeaderMap[type]).length === 0) {
                    customHeaderMap[type] = await loadCustomDefsForType(type);
                }

                const data = await file.arrayBuffer();
                const workbook = XLSX.read(data, {type: 'array'});

                for (const sheetName of workbook.SheetNames) {
                    const sheet = workbook.Sheets[sheetName];
                    const jsonData = XLSX.utils.sheet_to_json(sheet, {defval: ''});

                    const mapped = jsonData.map(row => {
                        const entry = mapExcelRow(row, headerMap);
                        if (type === 'machines') {
                            if (entry.cpu_info && !entry.cpu_name) {
                                const cpu = parseCpuInfo(entry.cpu_info);
                                Object.assign(entry, cpu);
                            }
                            delete entry.cpu_info;
                        }
                        const customEntry = {};
                        for (const [ch, key] of Object.entries(customHeaderMap[type])) {
                            if (ch in row) customEntry[key] = row[ch];
                        }
                        if (Object.keys(customEntry).length > 0) {
                            entry.custom_fields = customEntry;
                        }
                        return entry;
                    }).filter(r => r.name);

                    result[type].push(...mapped);
                }
            }

            if (onImportWithCustom) {
                await onImportWithCustom(result, customHeaderMap);
            } else {
                await onImport(result);
            }
            onClose();
        } catch (err) {
            alert('导入失败: ' + err.message);
        } finally {
            setImporting(false);
            if (fileInputRef.current) fileInputRef.current.value = '';
        }
    };

    const handleFileChange = (e) => processFiles(e.target.files);

    const handleImportDrop = (e) => {
        e.preventDefault();
        e.stopPropagation();
        setImportDragging(false);
        if (importing) return;
        processFiles(e.dataTransfer?.files);
    };

    if (!show) return null;

    return (
        <div className="idc-modal-overlay">
            <div className="idc-modal" style={{maxWidth: 720}}>
                <div className="idc-modal-header">
                    <h3><i className="bi bi-upload"/> 导入数据</h3>
                    <button className="idc-btn idc-btn-ghost" onClick={onClose}><i className="bi bi-x-lg"/></button>
                </div>
                <div className="idc-modal-body">
                    <p>支持导入以下文件名对应的 Excel 文件：</p>
                    <ul>
                        <li><strong>IDC.xlsx</strong> → 数据中心</li>
                        <li><strong>IDCRACK.xlsx</strong> / 机柜 → 机柜数据</li>
                        <li><strong>PHYSICALMACHINE.xlsx</strong> → 物理资产</li>
                    </ul>
                    <p className="idc-hint">中文列名会自动映射，无需额外配置。</p>
                    <div
                        className={`idc-import-zone${importDragging ? ' dragging' : ''}${importing ? ' importing' : ''}`}
                        onClick={() => { if (!importing) fileInputRef.current?.click(); }}
                        onDragOver={(e) => { e.preventDefault(); e.stopPropagation(); if (!importing) setImportDragging(true); }}
                        onDragEnter={(e) => { e.preventDefault(); e.stopPropagation(); if (!importing) setImportDragging(true); }}
                        onDragLeave={(e) => { e.preventDefault(); e.stopPropagation(); setImportDragging(false); }}
                        onDrop={handleImportDrop}
                    >
                        <input
                            ref={fileInputRef}
                            type="file"
                            accept=".xlsx,.xls"
                            multiple
                            onChange={handleFileChange}
                            disabled={importing}
                            style={{display: 'none'}}
                            id="idc-file-input"
                        />
                        <i className="bi bi-cloud-arrow-up idc-import-icon"/>
                        <div className="idc-import-primary">
                            {importing ? <><i className="bi bi-arrow-repeat spin"/> 导入中...</> : '点击或拖入 Excel 文件'}
                        </div>
                        <div className="idc-import-secondary">支持 .xlsx / .xls 格式，可同时选择多个文件</div>
                    </div>
                </div>
            </div>
        </div>
    );
}

function ColumnManagerModal({show, onClose, defs, entityType, onRefresh, baseColumns, headerLabels, onHeaderRename}) {
    const [newLabel, setNewLabel] = useState('');
    const [newKey, setNewKey] = useState('');
    const [adding, setAdding] = useState(false);
    const [showAll, setShowAll] = useState(false);
    const [editingId, setEditingId] = useState(null);
    const [editingLabel, setEditingLabel] = useState('');
    const [editingKey, setEditingKey] = useState('');
    const [savingEdit, setSavingEdit] = useState(false);
    const [editingBaseIdx, setEditingBaseIdx] = useState(null);
    const [editingBaseLabel, setEditingBaseLabel] = useState('');
    const MAX_VISIBLE = 4;

    const handleAdd = async () => {
        const label = newLabel.trim();
        if (!label) return;
        setAdding(true);
        try {
            const payload = {type: entityType, field_label: label};
            const key = newKey.trim();
            if (key) payload.field_key = key;
            await apiPost('/idc/custom-field-defs', payload);
            setNewLabel('');
            setNewKey('');
            await onRefresh();
        } catch (err) {
            alert('添加失败: ' + err.message);
        } finally {
            setAdding(false);
        }
    };

    const handleDelete = async (def) => {
        if (!confirm(`确定要删除表头「${def.field_label}」吗？`)) return;
        try {
            await apiDelete(`/idc/custom-field-defs/${def.id}`);
            await onRefresh();
        } catch (err) {
            alert('删除失败: ' + err.message);
        }
    };

    const handleEditStart = (def) => {
        setEditingId(def.id);
        setEditingLabel(def.field_label);
        setEditingKey(def.field_key || '');
    };

    const handleEditSave = async () => {
        const label = editingLabel.trim();
        if (!label) return;
        setSavingEdit(true);
        try {
            const payload = {field_label: label};
            const key = editingKey.trim();
            if (key) payload.field_key = key;
            await apiPut(`/idc/custom-field-defs/${editingId}`, payload);
            setEditingId(null);
            await onRefresh();
        } catch (err) {
            alert('修改失败: ' + err.message);
        } finally {
            setSavingEdit(false);
        }
    };

    const handleEditCancel = () => {
        setEditingId(null);
    };

    if (!show) return null;

    const visibleDefs = showAll ? defs : defs.slice(0, MAX_VISIBLE);

    return (
        <div className="idc-modal-overlay" onClick={onClose}>
            <div className="idc-modal" onClick={e => e.stopPropagation()}>
                <div className="idc-modal-header">
                    <h3><i className="bi bi-table"/> 管理表头</h3>
                    <button className="idc-btn idc-btn-ghost" onClick={onClose}><i className="bi bi-x-lg"/></button>
                </div>
                <div className="idc-modal-body">
                    <div className="idc-form-grid"
                         style={{gridTemplateColumns: '1fr 1fr auto', marginBottom: 16, alignItems: 'end'}}>
                        <div className="idc-form-group" style={{margin: 0}}>
                            <label style={{fontSize: 11, marginBottom: 2}}>表头名称</label>
                            <input
                                type="text"
                                value={newLabel}
                                onChange={e => setNewLabel(e.target.value)}
                                placeholder="例: 硬盘容量"
                                onKeyDown={e => e.key === 'Enter' && handleAdd()}
                                style={{padding: '6px 8px', height: 34, boxSizing: 'border-box'}}
                            />
                        </div>
                        <div className="idc-form-group" style={{margin: 0}}>
                            <label style={{fontSize: 11, marginBottom: 2}}>字段名（可选）</label>
                            <input
                                type="text"
                                value={newKey}
                                onChange={e => setNewKey(e.target.value)}
                                placeholder="留空自动生成"
                                onKeyDown={e => e.key === 'Enter' && handleAdd()}
                                style={{padding: '6px 8px', fontFamily: 'monospace', fontSize: 12, height: 34, boxSizing: 'border-box'}}
                            />
                        </div>
                        <button className="idc-btn idc-btn-primary" onClick={handleAdd}
                                disabled={adding || !newLabel.trim()} style={{height: 34}}>
                            {adding ? '添加中...' : '添加'}
                        </button>
                    </div>
                    {defs.length === 0 ? (
                        <p className="idc-hint"
                           style={{textAlign: 'center', padding: 20}}>暂无自定义表头，请输入名称后添加</p>
                    ) : (
                        <table className="idc-table" style={{marginTop: 8}}>
                            <thead>
                            <tr>
                                <th style={{width: 40}}>#</th>
                                <th>表头名称</th>
                                <th>字段名</th>
                                <th style={{width: 100}}>操作</th>
                            </tr>
                            </thead>
                            <tbody>
                            {visibleDefs.map((d, i) => (
                                <tr key={d.id}>
                                    <td>{i + 1}</td>
                                    <td>
                                        {editingId === d.id ? (
                                            <input
                                                type="text"
                                                value={editingLabel}
                                                onChange={e => setEditingLabel(e.target.value)}
                                                onKeyDown={e => e.key === 'Enter' && handleEditSave()}
                                                style={{
                                                    width: '100%',
                                                    padding: '4px 6px',
                                                    border: '1px solid var(--accent)',
                                                    borderRadius: 4,
                                                    background: 'var(--bg)',
                                                    color: 'var(--text)',
                                                    fontSize: 12,
                                                    outline: 'none',
                                                    boxSizing: 'border-box'
                                                }}
                                                autoFocus
                                            />
                                        ) : (
                                            d.field_label
                                        )}
                                    </td>
                                    <td style={{fontFamily: 'monospace', fontSize: 12, color: 'var(--text-3)'}}>
                                        {editingId === d.id ? (
                                            <input
                                                type="text"
                                                value={editingKey}
                                                onChange={e => setEditingKey(e.target.value)}
                                                onKeyDown={e => e.key === 'Enter' && handleEditSave()}
                                                style={{
                                                    width: '100%',
                                                    padding: '4px 6px',
                                                    border: '1px solid var(--accent)',
                                                    borderRadius: 4,
                                                    background: 'var(--bg)',
                                                    color: 'var(--text)',
                                                    fontSize: 12,
                                                    outline: 'none',
                                                    boxSizing: 'border-box',
                                                    fontFamily: 'monospace'
                                                }}
                                            />
                                        ) : (
                                            d.field_key
                                        )}
                                    </td>
                                    <td>
                                        {editingId === d.id ? (
                                            <div style={{display: 'flex', gap: 2}}>
                                                <button className="idc-btn idc-btn-sm idc-btn-primary"
                                                        onClick={handleEditSave}
                                                        disabled={savingEdit || !editingLabel.trim()}
                                                        style={{fontSize: 11, padding: '3px 8px'}}>
                                                    {savingEdit ? '...' : <i className="bi bi-check"/>}
                                                </button>
                                                <button className="idc-btn idc-btn-sm" onClick={handleEditCancel}
                                                        style={{fontSize: 11, padding: '3px 8px'}}>
                                                    <i className="bi bi-x"/>
                                                </button>
                                            </div>
                                        ) : (
                                            <div style={{display: 'flex', gap: 2}}>
                                                <button className="idc-btn idc-btn-sm"
                                                        onClick={() => handleEditStart(d)}>
                                                    <i className="bi bi-pencil"/>
                                                </button>
                                                <button className="idc-btn idc-btn-sm idc-btn-danger"
                                                        onClick={() => handleDelete(d)}>
                                                    <i className="bi bi-trash"/>
                                                </button>
                                            </div>
                                        )}
                                    </td>
                                </tr>
                            ))}
                            </tbody>
                        </table>
                    )}
                    {defs.length > MAX_VISIBLE && (
                        <div style={{textAlign: 'center', marginTop: 8}}>
                            <button className="idc-btn idc-btn-ghost" onClick={() => setShowAll(!showAll)}>
                                <i className={`bi bi-chevron-${showAll ? 'up' : 'down'}`}/>
                                {showAll ? ' 收起' : ` 展开全部 (${defs.length})`}
                            </button>
                        </div>
                    )}
                    {baseColumns && baseColumns.length > 0 && (
                        <div style={{marginTop: 16}}>
                            <div style={{
                                fontSize: 12,
                                fontWeight: 600,
                                color: 'var(--text-2)',
                                marginBottom: 8,
                                display: 'flex',
                                alignItems: 'center',
                                gap: 6
                            }}>
                                <i className="bi bi-lock" style={{fontSize: 11}}/>
                                内置列（双击表格表头或点击编辑图标重命名）
                            </div>
                            <table className="idc-table">
                                <thead>
                                <tr>
                                    <th style={{width: 40}}>#</th>
                                    <th>当前名称</th>
                                    <th style={{width: 100}}>操作</th>
                                </tr>
                                </thead>
                                <tbody>
                                {baseColumns.map((col, i) => {
                                    const displayLabel = headerLabels?.[col] || col;
                                    const isRenamed = !!headerLabels?.[col];
                                    return (
                                        <tr key={i}>
                                            <td>{i + 1}</td>
                                            <td>
                                                {editingBaseIdx === i ? (
                                                    <input
                                                        type="text"
                                                        value={editingBaseLabel}
                                                        onChange={e => setEditingBaseLabel(e.target.value)}
                                                        onKeyDown={e => {
                                                            if (e.key === 'Enter') {
                                                                const val = editingBaseLabel.trim();
                                                                if (val && val !== displayLabel && onHeaderRename) onHeaderRename(col, val);
                                                                setEditingBaseIdx(null);
                                                            } else if (e.key === 'Escape') {
                                                                setEditingBaseIdx(null);
                                                            }
                                                        }}
                                                        onBlur={() => {
                                                            const val = editingBaseLabel.trim();
                                                            if (val && val !== displayLabel && onHeaderRename) onHeaderRename(col, val);
                                                            setEditingBaseIdx(null);
                                                        }}
                                                        style={{
                                                            width: '100%',
                                                            padding: '4px 6px',
                                                            border: '1px solid var(--accent)',
                                                            borderRadius: 4,
                                                            background: 'var(--bg)',
                                                            color: 'var(--text)',
                                                            fontSize: 12,
                                                            outline: 'none',
                                                            boxSizing: 'border-box'
                                                        }}
                                                        autoFocus
                                                    />
                                                ) : (
                                                    <span>
                                                        {isRenamed ? (
                                                            <span style={{color: 'var(--accent)'}}>{displayLabel}</span>
                                                        ) : displayLabel}
                                                        {isRenamed && <span style={{
                                                            fontSize: 11,
                                                            color: 'var(--text-3)',
                                                            marginLeft: 6
                                                        }}>(原: {col})</span>}
                                                    </span>
                                                )}
                                            </td>
                                            <td>
                                                <div style={{display: 'flex', gap: 2}}>
                                                    <button className="idc-btn idc-btn-sm" onClick={() => {
                                                        setEditingBaseIdx(i);
                                                        setEditingBaseLabel(displayLabel);
                                                    }}>
                                                        <i className="bi bi-pencil"/>
                                                    </button>
                                                    {isRenamed && (
                                                        <button className="idc-btn idc-btn-sm idc-btn-danger"
                                                                onClick={() => onHeaderRename(col, col)}>
                                                            <i className="bi bi-arrow-counterclockwise"/>
                                                        </button>
                                                    )}
                                                </div>
                                            </td>
                                        </tr>
                                    );
                                })}
                                </tbody>
                            </table>
                        </div>
                    )}
                </div>
                <div className="idc-modal-footer">
                    <button className="idc-btn" onClick={onClose}>关闭</button>
                </div>
            </div>
        </div>
    );
}

function ColumnReorderModal({show, onClose, columns, onSave}) {
    const [items, setItems] = useState([]);
    useEffect(() => {
        if (show) setItems([...columns]);
    }, [show, columns]);
    if (!show) return null;
    const move = (idx, dir) => {
        const next = [...items];
        const target = idx + dir;
        if (target < 0 || target >= next.length) return;
        [next[idx], next[target]] = [next[target], next[idx]];
        setItems(next);
    };
    return createPortal(
        <div className="idc-modal-overlay">
            <div className="idc-modal" style={{maxWidth: 500}}>
                <div className="idc-modal-header">
                    <h3><i className="bi bi-arrow-up-down"/> 调整列顺序</h3>
                    <button className="idc-btn idc-btn-ghost" onClick={onClose}><i className="bi bi-x-lg"/></button>
                </div>
                <div className="idc-modal-body" style={{maxHeight: 400, overflowY: 'auto'}}>
                    {items.length === 0 && <div className="idc-empty">暂无字段</div>}
                    {items.map((label, i) => (
                        <div key={label} style={{
                            display: 'flex',
                            alignItems: 'center',
                            gap: 8,
                            padding: '6px 0',
                            borderBottom: '1px solid var(--border)'
                        }}>
                            <span style={{color: 'var(--text-3)', fontSize: 12, minWidth: 24}}>{i + 1}</span>
                            <span style={{flex: 1, fontSize: 13}}>{label}</span>
                            <button className="idc-btn idc-btn-xs" disabled={i === 0} onClick={() => move(i, -1)}><i
                                className="bi bi-chevron-up"/></button>
                            <button className="idc-btn idc-btn-xs" disabled={i === items.length - 1}
                                    onClick={() => move(i, 1)}><i className="bi bi-chevron-down"/></button>
                        </div>
                    ))}
                </div>
                <div className="idc-modal-footer">
                    <button className="idc-btn" onClick={onClose}>取消</button>
                    <button className="idc-btn idc-btn-primary" onClick={() => {
                        onSave(items);
                        onClose();
                    }}>
                        <i className="bi bi-check-lg" style={{marginRight: 4}}/> 保存
                    </button>
                </div>
            </div>
        </div>,
        document.body
    );
}

const defaultItem = (type) => {
    if (type === 'datacenters') return {
        name: '',
        room_number: '',
        address: '',
        remark: '',
        duty_phone: '',
        region: '',
        building: '',
        custom_fields: {},
    };
    if (type === 'racks') return {
        name: '',
        status: '启用',
        rack_u_count: 42,
        remark: '',
        rack_number: '',
        available_u: 42,
        rack_type: '普通柜',
        idc_name: '',
        custom_fields: {},
    };
    return {
        name: '', server_type: '', region: '', environment: '', status: '', management_ip: '',
        out_of_band_ip: '', brand: '', server_model: '', os_version: '',
        serial_number: '', asset_number: '', warranty_start: '', warranty_end: '',
        start_u_position: '', occupied_u_count: '', rack_name: '',
        cpu_name: '', cpu_model: '', cpu_frequency: '', physical_cores: '', logical_cores: '', memory_size_gb: '',
        custom_fields: {},
    };
};

function AgentSelect({value, agents, onChange}) {
    const [open, setOpen] = useState(false);
    const [filter, setFilter] = useState('');
    const ref = useRef(null);

    useEffect(() => {
        if (!open) return;
        setFilter('');
        const handler = (e) => {
            if (ref.current && !ref.current.contains(e.target)) setOpen(false);
        };
        setTimeout(() => document.addEventListener('click', handler), 0);
        return () => document.removeEventListener('click', handler);
    }, [open]);

    const selected = agents.find(a => a.agent_id === value);
    const filtered = agents.filter(a =>
        (a.hostname || '').toLowerCase().includes(filter.toLowerCase()) ||
        (a.agent_id || '').toLowerCase().includes(filter.toLowerCase())
    );
    return (
        <div ref={ref} style={{position: 'relative', width: '100%'}}>
            <div onClick={() => setOpen(!open)}
                 style={{
                     display: 'flex',
                     alignItems: 'center',
                     gap: 6,
                     width: '100%',
                     padding: '6px 8px',
                     border: '1px solid var(--border)',
                     borderRadius: 6,
                     background: 'var(--bg)',
                     fontSize: 13,
                     cursor: 'pointer',
                     boxSizing: 'border-box'
                 }}>
                {selected ? (
                    <span style={{
                        color: selected.status === 'online' ? '#10b981' : '#ef4444',
                        display: 'flex',
                        alignItems: 'center',
                        gap: 6
                    }}>
                        <span style={{
                            display: 'inline-block',
                            width: 8,
                            height: 8,
                            borderRadius: '50%',
                            background: selected.status === 'online' ? '#10b981' : '#ef4444'
                        }}/>
                        {selected.hostname || selected.agent_id?.slice(0, 8)}
                    </span>
                ) : (
                    <span style={{color: 'var(--text-3)'}}>(未关联)</span>
                )}
                <span style={{marginLeft: 'auto', color: 'var(--text-3)'}}>▾</span>
            </div>
            {open && (
                <div style={{
                    position: 'absolute',
                    top: '100%',
                    left: 0,
                    right: 0,
                    zIndex: 1000,
                    background: 'var(--bg)',
                    border: '1px solid var(--border)',
                    borderRadius: 6,
                    marginTop: 2,
                    boxShadow: '0 4px 12px rgba(0,0,0,0.15)'
                }}>
                    <input
                        autoFocus
                        placeholder="搜索 Agent..."
                        value={filter}
                        onChange={e => setFilter(e.target.value)}
                        onClick={e => e.stopPropagation()}
                        style={{
                            width: '100%',
                            padding: '6px 10px',
                            border: 'none',
                            borderBottom: '1px solid var(--border)',
                            outline: 'none',
                            fontSize: 13,
                            background: 'var(--bg)',
                            color: 'var(--text)',
                            boxSizing: 'border-box'
                        }}
                    />
                    <div style={{maxHeight: 200, overflowY: 'auto'}}>
                        <div onClick={() => {
                            onChange('');
                            setOpen(false);
                        }}
                             style={{padding: '6px 10px', cursor: 'pointer', fontSize: 13, color: 'var(--text-3)'}}>
                            (未关联)
                        </div>
                        {filtered.map(a => (
                            <div key={a.agent_id} onClick={() => {
                                onChange(a.agent_id);
                                setOpen(false);
                            }}
                                 style={{
                                     display: 'flex',
                                     alignItems: 'center',
                                     gap: 6,
                                     padding: '6px 10px',
                                     cursor: 'pointer',
                                     fontSize: 13,
                                     color: a.status === 'online' ? '#10b981' : '#ef4444',
                                     background: a.agent_id === value ? 'var(--hover-bg, rgba(128,128,128,0.1))' : 'transparent'
                                 }}>
                                <span style={{
                                    display: 'inline-block',
                                    width: 8,
                                    height: 8,
                                    borderRadius: '50%',
                                    background: a.status === 'online' ? '#10b981' : '#ef4444'
                                }}/>
                                {a.hostname || a.agent_id?.slice(0, 8)}
                            </div>
                        ))}
                        {filtered.length === 0 && (
                            <div style={{padding: '6px 10px', fontSize: 12, color: 'var(--text-3)'}}>无匹配 Agent</div>
                        )}
                    </div>
                </div>
            )}
        </div>
    );
}

function IpSelect({value, options, onChange, placeholder}) {
    const [open, setOpen] = useState(false);
    const [input, setInput] = useState(value || '');
    const ref = useRef(null);

    useEffect(() => {
        setInput(value || '');
    }, [value]);

    useEffect(() => {
        if (!open) return;
        const handler = (e) => {
            if (ref.current && !ref.current.contains(e.target)) setOpen(false);
        };
        setTimeout(() => document.addEventListener('click', handler), 0);
        return () => document.removeEventListener('click', handler);
    }, [open]);

    const keyword = (input || '').trim().toLowerCase();
    const filtered = options.filter(ip =>
        !keyword || ip.toLowerCase().includes(keyword)
    );

    return (
        <div ref={ref} style={{position: 'relative', width: '100%'}}>
            <div style={{position: 'relative', width: '100%'}}>
                <input
                    type="text"
                    value={input}
                    placeholder={placeholder}
                    onChange={e => {
                        setInput(e.target.value);
                        onChange(e.target.value);
                    }}
                    onFocus={() => setOpen(true)}
                    style={{width: '100%', paddingRight: 26, boxSizing: 'border-box'}}
                />
                <span
                    onClick={() => setOpen(!open)}
                    style={{
                        position: 'absolute',
                        right: 8,
                        top: '50%',
                        transform: 'translateY(-50%)',
                        cursor: 'pointer',
                        color: 'var(--text-3)',
                        fontSize: 12
                    }}
                >▾</span>
            </div>
            {open && (
                <div style={{
                    position: 'absolute',
                    top: '100%',
                    left: 0,
                    right: 0,
                    zIndex: 1000,
                    background: 'var(--bg)',
                    border: '1px solid var(--border)',
                    borderRadius: 6,
                    marginTop: 2,
                    boxShadow: '0 4px 12px rgba(0,0,0,0.15)',
                    maxHeight: 220,
                    overflowY: 'auto'
                }}>
                    {filtered.length === 0 ? (
                        <div style={{
                            padding: '6px 10px',
                            fontSize: 12,
                            color: 'var(--text-3)'
                        }}>所选模型中暂无匹配的值</div>
                    ) : (
                        filtered.map(ip => (
                            <div key={ip}
                                 onClick={() => {
                                     onChange(ip);
                                     setInput(ip);
                                     setOpen(false);
                                 }}
                                 style={{
                                     padding: '6px 10px',
                                     cursor: 'pointer',
                                     fontSize: 13,
                                     background: ip === value ? 'var(--hover-bg, rgba(128,128,128,0.1))' : 'transparent'
                                 }}>
                                {ip}
                            </div>
                        ))
                    )}
                </div>
            )}
        </div>
    );
}

function getModelFields(models, modelId) {
    const model = (models || []).find(m => m.id === modelId);
    if (!model || !Array.isArray(model.fields)) return [];
    return model.fields.filter(f => f && f.name && f.type !== 'relation' && !String(f.name).startsWith('_relation_'));
}

function pickDefaultField(models, modelId) {
    const fs = getModelFields(models, modelId);
    if (fs.length === 0) return '';
    const norm = s => String(s || '').toLowerCase();
    const preferred = ['ip', 'name', 'hostname', 'label', 'title', 'address'];
    for (const p of preferred) {
        const hit = fs.find(f => norm(f.name) === p || norm(f.label) === p);
        if (hit) return hit.name;
    }
    const ipLike = fs.find(f => norm(f.name).includes('ip') || norm(f.label).includes('ip') || norm(f.label).includes('地址'));
    if (ipLike) return ipLike.name;
    return fs[0].name;
}

const ENUM_TAG_COLORS = ['#6366f1', '#22c55e', '#ef4444', '#f59e0b', '#3b82f6'];

function normalizeEnumOption(opt) {
    if (opt && typeof opt === 'object') return {value: String(opt.value ?? ''), color: opt.color || ENUM_TAG_COLORS[0]};
    return {value: String(opt ?? ''), color: ENUM_TAG_COLORS[0]};
}

function InstanceFormModal({show, onClose, onSave, item, modelDef, modelOptions, selectedModelId, onModelChange}) {
    const [form, setForm] = useState({});
    const [saving, setSaving] = useState(false);
    const canPickModel = !item && Array.isArray(modelOptions) && modelOptions.length > 1;

    useEffect(() => {
        if (!show) return;
        if (item) {
            const raw = {...((item._raw) || {})};
            ((modelDef && modelDef.fields) || []).forEach(f => {
                if (!f || f.type !== 'boolean' || !f.name) return;
                const v = raw[f.name];
                if (typeof v === 'string' && v.trim()) {
                    raw[f.name] = STATUS_TEXT_ONLINE_RE.test(v.trim());
                }
            });
            setForm(raw);
            return;
        }
        const base = {};
        ((modelDef && modelDef.fields) || []).forEach(f => {
            if (!f || !f.name || isModelSourceField(f.name)) return;
            if (f.type === 'boolean') base[f.name] = f.default_value === true || f.default_value === 'true';
            else base[f.name] = f.default_value !== undefined && f.default_value !== null ? f.default_value : '';
        });
        setForm(base);
    }, [show, item, modelDef]);

    if (!show || !modelDef) return null;

    const editableFields = (modelDef.fields || []).filter(f => f && f.name && !isModelSourceField(f.name));

    const buildData = () => {
        const out = {};
        editableFields.forEach(f => {
            let v = form[f.name];
            if (v === undefined) v = '';
            if (f.type === 'number' || f.type === 'float') {
                out[f.name] = v === '' ? '' : Number(v);
            } else if (f.type === 'boolean') {
                out[f.name] = v === true || v === 'true';
            } else if (['json', 'struct', 'array'].includes(f.type)) {
                if (typeof v === 'string' && v.trim()) {
                    try {
                        out[f.name] = JSON.parse(v);
                    } catch {
                        out[f.name] = v;
                    }
                } else if (typeof v === 'string') {
                    out[f.name] = f.type === 'json' ? {} : [];
                } else {
                    out[f.name] = v;
                }
            } else {
                out[f.name] = v;
            }
        });
        return out;
    };

    const handleSave = async () => {
        setSaving(true);
        try {
            const targetMid = item
                ? (item._modelId || item.model_definition_id || modelDef?.id)
                : (selectedModelId || modelDef?.id);
            await onSave(buildData(), item ? item.id : '', targetMid);
            onClose();
        } catch (err) {
            alert('保存失败: ' + err.message);
        } finally {
            setSaving(false);
        }
    };

    const renderControl = (f) => {
        const val = form[f.name];
        const set = (nv) => setForm(prev => ({...prev, [f.name]: nv}));
        switch (f.type) {
            case 'text':
                return (
                    <textarea rows={4} value={toVal(val)} onChange={e => set(e.target.value)}
                              placeholder={`请输入${f.label || f.name}`}/>
                );
            case 'json':
            case 'struct':
            case 'array':
                return (
                    <textarea rows={4}
                              value={typeof val === 'string' ? val : JSON.stringify(val ?? (f.type === 'json' ? {} : []), null, 2)}
                              onChange={e => set(e.target.value)}
                              placeholder={f.type === 'array' ? '请输入 JSON 数组，如 ["item1"]' : '请输入合法 JSON'}
                              style={{fontFamily: 'monospace'}}/>
                );
            case 'number':
                return <input type="number" value={toVal(val)} onChange={e => set(e.target.value)}
                              placeholder={`请输入${f.label || f.name}`}/>;
            case 'float':
                return <input type="number" step="any" value={toVal(val)} onChange={e => set(e.target.value)}
                              placeholder={`请输入${f.label || f.name}`}/>;
            case 'boolean':
                return (
                    <div className="idc-select-wrap">
                        <select className="idc-select" value={val === true || val === 'true' ? 'true' : 'false'}
                                onChange={e => set(e.target.value === 'true')}>
                            <option value="true">有效</option>
                            <option value="false">无效</option>
                        </select>
                    </div>
                );
            case 'enum': {
                const opts = (f.enum_options || []).map(o => normalizeEnumOption(o)).filter(o => o.value !== '');
                return (
                    <div className="idc-select-wrap">
                        <select className="idc-select" value={toVal(val)}
                                onChange={e => set(e.target.value)}>
                            <option value="">请选择{f.label || f.name}</option>
                            {opts.map(o => <option key={o.value} value={o.value}>{o.value}</option>)}
                        </select>
                    </div>
                );
            }
            case 'relation':
                return (
                    <input type="text" value={toVal(val)} onChange={e => set(e.target.value)}
                           placeholder="关联字段（存关联实例ID）"/>
                );
            default:
                return <input type="text" value={toVal(val)} onChange={e => set(e.target.value)}
                              placeholder={`请输入${f.label || f.name}`}/>;
        }
    };

    return (
        <div className="idc-modal-overlay">
            <div className="idc-modal idc-modal-lg">
                <div className="idc-modal-header">
                    <h3><i className="bi bi-pencil-square"/> {item ? '编辑' : '新增'}「{modelDef.name}」数据</h3>
                    <button className="idc-btn idc-btn-ghost" onClick={onClose}><i className="bi bi-x-lg"/></button>
                </div>
                <div className="idc-modal-body">
                    {canPickModel && (
                        <div className="idc-form-group" style={{marginBottom: 14}}>
                            <label className="idc-label-row"><span>归属模型</span></label>
                            <select className="idc-select" value={selectedModelId || ''}
                                    onChange={e => onModelChange && onModelChange(e.target.value)}>
                                {modelOptions.map(m => (
                                    <option key={m.id} value={m.id}>{m.name}</option>
                                ))}
                            </select>
                        </div>
                    )}
                    <div className="idc-form-grid">
                        {editableFields.map((f) => (
                            <div key={f.name} className="idc-form-group">
                                <label className="idc-label-row">
                                    <span>{f.label || f.name}</span>
                                    <span className="idc-label-hint">{f.name}</span>
                                </label>
                                {renderControl(f)}
                            </div>
                        ))}
                    </div>
                </div>
                <div className="idc-modal-footer">
                    <button className="idc-btn" onClick={onClose}>取消</button>
                    <button className="idc-btn idc-btn-primary" onClick={handleSave} disabled={saving}>
                        <i className={`bi ${saving ? 'bi-hourglass-split' : 'bi-check-lg'}`}
                           style={{marginRight: 4}}/>{saving ? '保存中...' : '保存'}
                    </button>
                </div>
            </div>
        </div>
    );
}

function SearchableModelSelect({value, options, onChange, placeholder = '请选择模型'}) {
    const [open, setOpen] = useState(false);
    const [searchText, setSearchText] = useState('');
    const searchInputRef = useRef(null);
    const ref = useRef(null);

    useEffect(() => {
        if (!open) return;
        setSearchText('');
        const timer = setTimeout(() => searchInputRef.current && searchInputRef.current.focus(), 50);
        const handleClickOutside = (e) => {
            if (ref.current && !ref.current.contains(e.target)) {
                setOpen(false);
            }
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => {
            clearTimeout(timer);
            document.removeEventListener('mousedown', handleClickOutside);
        };
    }, [open]);

    const selectedOption = options.find((o) => String(o.value) === String(value));
    const displayText = selectedOption ? selectedOption.label : '';

    const filteredOptions = useMemo(() => {
        if (!searchText.trim()) return options;
        const q = searchText.trim().toLowerCase();
        return options.filter((o) =>
            o.label.toLowerCase().includes(q) || String(o.value).toLowerCase().includes(q)
        );
    }, [options, searchText]);

    return (
        <div className="idc-source-search" ref={ref}>
            <div
                className="idc-source-search-trigger"
                onClick={() => setOpen((prev) => !prev)}
                title={displayText || undefined}
            >
                <span
                    className={displayText ? 'idc-source-search-text' : 'idc-source-search-text is-placeholder'}>
                    {displayText || placeholder}
                </span>
                <span className="idc-source-search-arrow">{open ? '▲' : '▼'}</span>
            </div>
            {open && (
                <div className="idc-source-search-panel">
                    <div className="idc-source-search-input-wrap">
                        <input
                            ref={searchInputRef}
                            className="idc-source-search-input"
                            type="text"
                            placeholder="输入关键字搜索..."
                            value={searchText}
                            onChange={(e) => setSearchText(e.target.value)}
                            onClick={(e) => e.stopPropagation()}
                            onKeyDown={(e) => e.stopPropagation()}
                        />
                    </div>
                    <div
                        className="idc-source-search-option is-clear"
                        onClick={() => {
                            onChange('');
                            setOpen(false);
                        }}
                    >
                        使用内置机房数据
                    </div>
                    {filteredOptions.length === 0 && (
                        <div className="idc-source-search-option"
                             style={{color: 'var(--text-3)', cursor: 'default'}}>无匹配项</div>
                    )}
                    {filteredOptions.map((option) => (
                        <div
                            key={option.value}
                            className={`idc-source-search-option${String(option.value) === String(value) ? ' is-checked' : ''}`}
                            onClick={() => {
                                onChange(option.value);
                                setOpen(false);
                            }}
                            title={option.label}
                        >
                            {option.label}
                        </div>
                    ))}
                </div>
            )}
        </div>
    );
}

function MultiModelSelect({values, options, onChange, placeholder = '选择模型（可多选）'}) {
    const [open, setOpen] = useState(false);
    const [searchText, setSearchText] = useState('');
    const searchInputRef = useRef(null);
    const ref = useRef(null);

    useEffect(() => {
        if (!open) return;
        setSearchText('');
        const timer = setTimeout(() => searchInputRef.current && searchInputRef.current.focus(), 50);
        const handleClickOutside = (e) => {
            if (ref.current && !ref.current.contains(e.target)) setOpen(false);
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => {
            clearTimeout(timer);
            document.removeEventListener('mousedown', handleClickOutside);
        };
    }, [open]);

    const selected = Array.isArray(values) ? values : [];
    const selectedLabels = selected.map(v => options.find(o => String(o.value) === String(v))?.label).filter(Boolean);
    const displayText = selectedLabels.join('、');

    const filteredOptions = useMemo(() => {
        if (!searchText.trim()) return options;
        const q = searchText.trim().toLowerCase();
        return options.filter(o => o.label.toLowerCase().includes(q) || String(o.value).toLowerCase().includes(q));
    }, [options, searchText]);

    const toggle = (value) => {
        const exists = selected.some(v => String(v) === String(value));
        onChange(exists ? selected.filter(v => String(v) !== String(value)) : [...selected, value]);
    };

    return (
        <div className="idc-source-search" ref={ref}>
            <div className="idc-source-search-trigger" onClick={() => setOpen(prev => !prev)} title={displayText || undefined}>
                <span className={displayText ? 'idc-source-search-text' : 'idc-source-search-text is-placeholder'}>
                    {displayText || placeholder}
                </span>
                <span className="idc-source-search-arrow">{open ? '▲' : '▼'}</span>
            </div>
            {open && (
                <div className="idc-source-search-panel">
                    <div className="idc-source-search-input-wrap">
                        <input
                            ref={searchInputRef}
                            className="idc-source-search-input"
                            type="text"
                            placeholder="输入关键字搜索..."
                            value={searchText}
                            onChange={e => setSearchText(e.target.value)}
                            onClick={e => e.stopPropagation()}
                            onKeyDown={e => e.stopPropagation()}
                        />
                    </div>
                    <div className="idc-source-search-option is-clear" onClick={() => { onChange([]); }}>
                        使用内置机房数据（清空模型）
                    </div>
                    {filteredOptions.length === 0 && (
                        <div className="idc-source-search-option" style={{color: 'var(--text-3)', cursor: 'default'}}>无匹配项</div>
                    )}
                    {filteredOptions.map(option => (
                        <div
                            key={option.value}
                            className={`idc-source-search-option${selected.some(v => String(v) === String(option.value)) ? ' is-checked' : ''}`}
                            onClick={() => toggle(option.value)}
                            title={option.label}
                        >
                            {option.label}
                        </div>
                    ))}
                </div>
            )}
        </div>
    );
}

function ModelSourceModal({show, onClose, models, source, onApply}) {    const [draft, setDraft] = useState(source);

    useEffect(() => {
        if (show) setDraft(normalizeModelSource(JSON.parse(JSON.stringify(source || {}))));
    }, [show, source]);

    if (!show) return null;

    const usableModels = (models || []).filter(m => m && m.id && Array.isArray(m.fields));

    const getEntry = (level) => draft[level] || null;

    // 设置某层绑定的模型 ID 列表；每个模型保留自己的字段映射（新增用自动探测，移除则丢弃）
    const setLevelModels = (level, ids) => {
        setDraft(prev => {
            const next = {...prev};
            if (!ids || ids.length === 0) {
                next[level] = null;
                return next;
            }
            const old = normalizeLevelSource(prev[level]) || {};
            const oldPer = old.perModelFields || {};
            const perModelFields = {};
            ids.forEach(mid => {
                if (oldPer[mid] && Object.keys(oldPer[mid]).length) {
                    perModelFields[mid] = {...oldPer[mid]};
                } else {
                    const modelDef = usableModels.find(m => m.id === mid);
                    perModelFields[mid] = autoDetectFieldMap(modelDef, level);
                }
            });
            next[level] = {
                modelIds: [...ids],
                // 兼容字段：modelId/fields 指向第一个模型
                modelId: ids[0],
                fields: perModelFields[ids[0]] || {},
                perModelFields,
            };
            return next;
        });
    };

    // 设置某层某个模型下某语义角色的实际字段名
    const setRoleField = (level, modelId, role, fieldName) => {
        setDraft(prev => {
            const entry = normalizeLevelSource(prev[level]) || {modelIds: [], perModelFields: {}};
            const per = {...(entry.perModelFields || {})};
            per[modelId] = {...(per[modelId] || {}), [role]: fieldName};
            const nextEntry = {...entry, modelIds: entry.modelIds, perModelFields: per};
            if (entry.modelId === modelId) {
                nextEntry.fields = per[modelId];
            }
            return {...prev, [level]: nextEntry};
        });
    };

    const resetLevel = (level) => setDraft(prev => ({...prev, [level]: null}));

    const handleSave = () => {
        onApply(draft);
        onClose();
    };

    return (
        <div className="idc-modal-overlay">
            <div className="idc-modal idc-modal-lg">
                <div className="idc-modal-header">
                    <h3><i className="bi bi-diagram-2"/> 数据源配置</h3>
                    <button className="idc-btn idc-btn-ghost" onClick={onClose}><i className="bi bi-x-lg"/></button>
                </div>
                <div className="idc-modal-body">
                    <p style={{margin: '0 0 12px', fontSize: 12, color: 'var(--text-3)'}}>
                        每层可绑定多个模型，表头将累加显示所选模型的全部字段；数据来自这些模型的实例，无需再单独维护物理资产表。
                        必要字段缺失会影响层级关联与 3D 机柜渲染，请为每个模型补齐映射。未绑定模型的层级使用内置机房数据。
                    </p>
                    {MODEL_SOURCE_LEVELS.map(level => {
                        const entry = getEntry(level.key);
                        const roles = MODEL_SOURCE_ROLES[level.key] || [];
                        const required = MODEL_SOURCE_REQUIRED[level.key] || [];
                        const ids = levelModelIds(entry);
                        const modelDefsForLevel = ids.map(mid => usableModels.find(m => m.id === mid)).filter(Boolean);
                        // 表头累加：按选中顺序拼接各模型字段（按 name 去重）
                        const seen = new Set();
                        const headerFields = [];
                        modelDefsForLevel.forEach(def => {
                            ((def.fields || []).filter(f => f && f.name)).forEach(f => {
                                if (!seen.has(f.name)) { seen.add(f.name); headerFields.push(f); }
                            });
                        });
                        return (
                            <div key={level.key} className="idc-source-block">
                                <div className="idc-source-head">
                                    <i className={level.icon}/>
                                    <strong>{level.label}</strong>
                                    <MultiModelSelect
                                        values={ids}
                                        options={usableModels.map(m => ({value: m.id, label: `${m.name}（${m.model_id || m.id}）`}))}
                                        onChange={next => setLevelModels(level.key, next)}
                                    />
                                    {ids.length > 0 && (
                                        <button className="idc-btn idc-btn-ghost" title="重置该层为内置数据"
                                                onClick={() => resetLevel(level.key)}
                                                style={{marginLeft: 4, fontSize: 12}}>
                                            <i className="bi bi-arrow-counterclockwise"/> 重置为内置数据
                                        </button>
                                    )}
                                </div>

                                {modelDefsForLevel.map(def => {
                                    const fieldsForModel = levelFieldsForModel(entry, def.id);
                                    const mappedFields = new Set(Object.values(fieldsForModel).filter(Boolean));
                                    const criticalMiss = required.filter(r => r.level === 'critical' && !fieldsForModel[r.key]);
                                    const advisoryMiss = required.filter(r => r.level === 'advisory' && !fieldsForModel[r.key]);
                                    return (
                                        <div key={def.id} className="idc-source-model">
                                            <div className="idc-source-model-title">
                                                <i className="bi bi-box-seam"/> {def.name}
                                                <span className="idc-label-hint">{def.model_id || def.id}</span>
                                            </div>
                                            <div className="idc-source-fields">
                                                {roles.map(role => {
                                                    const requiredDef = required.find(r => r.key === role.key);
                                                    const isMissing = requiredDef && requiredDef.level === 'critical' && !fieldsForModel[role.key];
                                                    const isDup = role.key !== 'name'
                                                        && fieldsForModel[role.key]
                                                        && fieldsForModel[role.key] === fieldsForModel.name;
                                                    return (
                                                        <div key={role.key} className="idc-source-field">
                                                            <label title={role.hint}>
                                                                {role.label}
                                                                {requiredDef && <span style={{color: 'var(--danger, #ef4444)'}}> *</span>}
                                                                <span className="idc-label-hint">{role.hint}</span>
                                                            </label>
                                                            <select
                                                                className={`idc-select${isMissing ? ' is-invalid' : ''}`}
                                                                value={fieldsForModel[role.key] || ''}
                                                                onChange={e => setRoleField(level.key, def.id, role.key, e.target.value)}
                                                            >
                                                                <option value="">未映射</option>
                                                                {(def.fields || [])
                                                                    .filter(f => f && f.name && !isModelSourceField(f.name))
                                                                    .map(f => (
                                                                        <option key={f.name} value={f.name}>
                                                                            {f.label || f.name}{mappedFields.has(f.name) && !isDup ? ' ✓' : ''}
                                                                        </option>
                                                                    ))}
                                                            </select>
                                                        </div>
                                                    );
                                                })}
                                            </div>
                                            {criticalMiss.length > 0 && (
                                                <div className="idc-source-warn">
                                                    <i className="bi bi-exclamation-triangle-fill"/>
                                                    必要字段未映射：{criticalMiss.map(m => m.label).join('、')}（无法建立层级关联 / 3D 机柜无法渲染）
                                                </div>
                                            )}
                                            {advisoryMiss.length > 0 && (
                                                <div className="idc-source-hint">
                                                    <i className="bi bi-info-circle"/>
                                                    建议映射：{advisoryMiss.map(m => m.label).join('、')}（未映射时 3D 视图使用默认值或显示灰色）
                                                </div>
                                            )}
                                        </div>
                                    );
                                })}

                                {modelDefsForLevel.length > 0 && (
                                    <div className="idc-source-hint" style={{marginTop: 6}}>
                                        <i className="bi bi-list-columns"/>
                                        累加表头（{headerFields.length}）：{headerFields.map(f => f.label || f.name).join(' | ') || '无字段'}
                                    </div>
                                )}
                            </div>
                        );
                    })}
                </div>
                <div className="idc-modal-footer">
                    <button className="idc-btn" onClick={onClose}>取消</button>
                    <button className="idc-btn"
                            onClick={() => setDraft({datacenters: null, racks: null, machines: null})}>全部重置为内置数据
                    </button>
                    <button className="idc-btn idc-btn-primary" onClick={handleSave}>
                        <i className="bi bi-check-lg" style={{marginRight: 0}}/>应用
                    </button>

                </div>
            </div>
        </div>
    );
}

function EditModal({
                       show,
                       onClose,
                       onSave,
                       item,
                       type,
                       customFieldDefs,
                       agentsList,
                       datacenters,
                       racksList,
                       ipOptions,
                       models,
                       defaultIpModelId
                   }) {
    const [form, setForm] = useState(defaultItem(type));
    const [saving, setSaving] = useState(false);
    const [mgmtModelId, setMgmtModelId] = useState('');
    const [oobModelId, setOobModelId] = useState('');
    const [mgmtField, setMgmtField] = useState('');
    const [oobField, setOobField] = useState('');
    const [mgmtOptions, setMgmtOptions] = useState([]);
    const [oobOptions, setOobOptions] = useState([]);

    const fetchModelValues = async (modelId, fieldName) => {
        if (!modelId || !fieldName) return [];
        try {
            const cmdbBase = getCmdbApiBase();
            const headers = authHeaders();
            const res = await fetch(`${cmdbBase}/api/model-instances?model_definition_id=${modelId}&per_page=1000`, {headers}).then(r => r.json());
            const items = res.items || [];
            return Array.from(new Set(items.map(it => {
                const v = it && it.data && it.data[fieldName];
                return (v === undefined || v === null) ? '' : String(v);
            }).filter(Boolean)));
        } catch (err) {
            console.error('加载模型实例失败:', err);
            return [];
        }
    };

    const handleIpModelChange = (which, mid) => {
        if (which === 'management_ip') {
            setMgmtModelId(mid);
            setMgmtField(mid ? pickDefaultField(models, mid) : '');
        } else {
            setOobModelId(mid);
            setOobField(mid ? pickDefaultField(models, mid) : '');
        }
    };

    useEffect(() => {
        if (!show) return;
        const init = defaultIpModelId || '';
        setMgmtModelId(init);
        setOobModelId(init);
        setMgmtField(init ? pickDefaultField(models, init) : '');
        setOobField(init ? pickDefaultField(models, init) : '');
        setMgmtOptions([]);
        setOobOptions([]);
    }, [show, defaultIpModelId]);

    useEffect(() => {
        let cancelled = false;
        fetchModelValues(mgmtModelId, mgmtField).then(v => {
            if (!cancelled) setMgmtOptions(v);
        });
        return () => {
            cancelled = true;
        };
    }, [show, mgmtModelId, mgmtField]);

    useEffect(() => {
        let cancelled = false;
        fetchModelValues(oobModelId, oobField).then(v => {
            if (!cancelled) setOobOptions(v);
        });
        return () => {
            cancelled = true;
        };
    }, [show, oobModelId, oobField]);

    useEffect(() => {
        const base = defaultItem(type);
        if (item) {
            const merged = {...base, ...item};
            if (typeof merged.custom_fields === 'string') {
                try {
                    merged.custom_fields = JSON.parse(merged.custom_fields);
                } catch {
                    merged.custom_fields = {};
                }
            }
            if (!merged.custom_fields || typeof merged.custom_fields !== 'object') merged.custom_fields = {};
            setForm(merged);
        } else {
            setForm(base);
        }
    }, [item, type]);

    if (!show) return null;

    const fields = type === 'datacenters' ? DC_FIELDS : type === 'racks' ? RACK_FIELDS : MACHINE_FIELDS;
    const labels = type === 'datacenters' ? DC_COLUMNS : type === 'racks' ? RACK_COLUMNS : MACHINE_COLUMNS;
    const defs = customFieldDefs || [];

    const handleSave = async () => {
        setSaving(true);
        try {
            const merged = {...form};
            merged.custom_fields = {...(form.custom_fields || {})};
            if (mgmtModelId) merged.custom_fields['_manage_ip_model_id'] = mgmtModelId;
            else delete merged.custom_fields['_manage_ip_model_id'];
            if (oobModelId) merged.custom_fields['_oob_ip_model_id'] = oobModelId;
            else delete merged.custom_fields['_oob_ip_model_id'];
            await onSave(merged, item?.id);
            onClose();
        } catch (err) {
            alert('保存失败: ' + err.message);
        } finally {
            setSaving(false);
        }
    };

    const setCustomField = (key, value) => {
        setForm({...form, custom_fields: {...(form.custom_fields || {}), [key]: value}});
    };

    return (
        <div className="idc-modal-overlay">
            <div className="idc-modal idc-modal-lg">
                <div className="idc-modal-header">
                    <h3><i className="bi bi-pencil-square"/> {item ? '编辑' : '新增'} {
                        type === 'datacenters' ? '数据中心' : type === 'racks' ? '机柜' : '物理资产'
                    }</h3>
                    <button className="idc-btn idc-btn-ghost" onClick={onClose}><i className="bi bi-x-lg"/></button>
                </div>
                <div className="idc-modal-body">
                    <div className="idc-form-grid">
                        {fields.map((f, i) => {
                            const ft = form.field_update_times?.[f];
                            const isIpField = (f === 'management_ip' || f === 'out_of_band_ip') && type === 'machines';
                            const mappedModelId = f === 'management_ip' ? mgmtModelId : oobModelId;
                            const mappedField = f === 'management_ip' ? mgmtField : oobField;
                            return (
                                <div key={f} className="idc-form-group">
                                    <label className="idc-label-row">
                                        <span>{labels[i]}</span>
                                        {isIpField ? (
                                            <span className="idc-label-hint">选择映射模型</span>
                                        ) : null}
                                        {isIpField ? (
                                            <select
                                                className="idc-model-mini"
                                                value={mappedModelId}
                                                onChange={e => handleIpModelChange(f, e.target.value)}
                                                title="映射的模型（值来源）"
                                            >
                                                <option value="">手动输入</option>
                                                {(models || []).map(m => (
                                                    <option key={m.id} value={m.id} title={m.model_id}>{m.name}</option>
                                                ))}
                                            </select>
                                        ) : null}
                                        {isIpField ? (
                                            <span className="idc-label-hint">映射模型字段</span>
                                        ) : null}
                                        {isIpField ? (
                                            <select
                                                className="idc-model-mini"
                                                value={mappedField}
                                                onChange={e => {
                                                    if (f === 'management_ip') setMgmtField(e.target.value);
                                                    else setOobField(e.target.value);
                                                }}
                                                title="该模型下取值字段"
                                            >
                                                <option value="">选字段</option>
                                                {getModelFields(models, mappedModelId).map(fld => (
                                                    <option key={fld.name}
                                                            value={fld.name}>{fld.label || fld.name}</option>
                                                ))}
                                            </select>
                                        ) : null}
                                    </label>
                                    {f === 'agent_id' ? (
                                        <AgentSelect
                                            value={toVal(form[f])}
                                            agents={agentsList}
                                            onChange={v => setForm({...form, [f]: v})}
                                        />
                                    ) : f === 'idc_name' && type === 'racks' ? (
                                        <div className="idc-select-wrap">
                                            <select
                                                value={toVal(form[f])}
                                                onChange={e => setForm({...form, [f]: e.target.value})}
                                                className="idc-select"
                                            >
                                                <option value="">请选择所属机房</option>
                                                {(datacenters || []).map(dc => (
                                                    <option key={dc.id} value={dc.name}>{dc.name}</option>
                                                ))}
                                            </select>
                                        </div>
                                    ) : f === 'rack_name' && type === 'machines' ? (
                                        <div className="idc-select-wrap">
                                            <select
                                                value={toVal(form[f])}
                                                onChange={e => setForm({...form, [f]: e.target.value})}
                                                className="idc-select"
                                            >
                                                <option value="">请选择所属机柜</option>
                                                {(racksList || []).map(r => (
                                                    <option key={r.id} value={r.name}>{r.name}</option>
                                                ))}
                                            </select>
                                        </div>
                                    ) : isIpField ? (
                                        <IpSelect
                                            value={toVal(form[f])}
                                            options={f === 'management_ip' ? mgmtOptions : oobOptions}
                                            onChange={v => setForm({...form, [f]: v})}
                                            placeholder={`请输入${labels[i]}`}
                                        />
                                    ) : (
                                        <input
                                            type="text"
                                            value={toVal(form[f])}
                                            onChange={e => setForm({...form, [f]: e.target.value})}
                                            placeholder={`请输入${labels[i]}`}
                                        />
                                    )}
                                    {ft && <div className="idc-field-time"><i
                                        className="bi bi-clock"/> {ft.slice(0, 19).replace('T', ' ')}</div>}
                                </div>
                            );
                        })}
                        {defs.map(d => {
                            const ft = form.field_update_times?.[d.field_key];
                            return (
                                <div key={d.field_key} className="idc-form-group">
                                    <label>{d.field_label}</label>
                                    <input
                                        type="text"
                                        value={toVal((form.custom_fields || {})[d.field_key])}
                                        onChange={e => setCustomField(d.field_key, e.target.value)}
                                        placeholder={`请输入${d.field_label}`}
                                    />
                                    {ft && <div className="idc-field-time"><i
                                        className="bi bi-clock"/> {ft.slice(0, 19).replace('T', ' ')}</div>}
                                </div>
                            );
                        })}
                    </div>
                </div>
                <div className="idc-modal-footer">
                    <button className="idc-btn" onClick={onClose}>取消</button>
                    <button className="idc-btn idc-btn-primary" onClick={handleSave} disabled={saving}>
                        <i className={`bi ${saving ? 'bi-hourglass-split' : 'bi-check-lg'}`}
                           style={{marginRight: 4}}/>{saving ? '保存中...' : '保存'}
                    </button>
                </div>
            </div>
        </div>
    );
}

export default function IdcManagement() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const [noPermission, setNoPermission] = useState(null);
    const [activeTab, setActiveTab] = useState(() => {
        try {
            return localStorage.getItem('idc_active_tab') || 'datacenters';
        } catch {
            return 'datacenters';
        }
    });
    const [data, setData] = useState({datacenters: [], racks: [], machines: []});
    const [loading, setLoading] = useState(true);
    const [perms, setPerms] = useState({export: false, import: false, view3d: false});
    const [showImport, setShowImport] = useState(false);
    const [editItem, setEditItem] = useState(null);
    const [showEdit, setShowEdit] = useState(false);
    const [show3D, setShow3D] = useState(() => {
        try {
            return !!localStorage.getItem('idc_3d_show');
        } catch {
            return false;
        }
    });
    const [selectedDc3D, setSelectedDc3D] = useState(() => {
        try {
            return localStorage.getItem('idc_3d_dc') || null;
        } catch {
            return null;
        }
    });
    const selectedDcRoom = useMemo(() => {
        return selectedDc3D;
    }, [selectedDc3D]);
    const matchDcRack = useCallback((r) => {
        const dc = data.datacenters.find(d => d.name === selectedDc3D);
        if (!dc) return false;
        return r.idc_name === dc.name || (dc.room_number && r.idc_name === dc.room_number);
    }, [data.datacenters, selectedDc3D]);

    const [openDropdown, setOpenDropdown] = useState(null);
    const [dropdownPos, setDropdownPos] = useState({left: 0, top: 0});
    const exportBtnRef = useRef(null);
    const templateBtnRef = useRef(null);
    const view3dBtnRef = useRef(null);
    const [stats, setStats] = useState({datacenters: 0, racks: 0, machines: 0});
    const [search, setSearch] = useState('');
    const [page, setPage] = useState(1);
    const [enumFilters, setEnumFilters] = useState({});
    const [pageSize, setPageSize] = usePersistedState('idc_page_size', 10);
    const [customFieldDefs, setCustomFieldDefs] = useState([]);
    const [showColumnManager, setShowColumnManager] = useState(false);
    const [showColumnReorder, setShowColumnReorder] = useState(false);
    const [columnOrder, setColumnOrder] = useState(() => {
        try {
            return JSON.parse(localStorage.getItem('idc_column_order') || '{}');
        } catch {
            return {};
        }
    });
    const [selectedIds, setSelectedIds] = useState(new Set());
    const [deletingSelected, setDeletingSelected] = useState(false);
    const [agentsMap, setAgentsMap] = useState({});
    const [agentsList, setAgentsList] = useState([]);
    const [ipOptions, setIpOptions] = useState([]);
    const [ipModelId, setIpModelId] = useState('');
    const [ipToModelIdMap, setIpToModelIdMap] = useState({});
    const [allModels, setAllModels] = useState([]);
    const [headerLabels, setHeaderLabels] = useState({});
    const [modelSource, setModelSource] = useState(() => readModelSource());
    const [rackPositions, setRackPositions] = useState(() => readRackPositions());
    const [positionModalRack, setPositionModalRack] = useState(null);
    const [positionModalInput, setPositionModalInput] = useState('');
    const [positionModalError, setPositionModalError] = useState('');
    const [savingPosition, setSavingPosition] = useState(false);
    const [newModelId, setNewModelId] = useState('');
    const [showModelSource, setShowModelSource] = useState(false);
    const [modelDefs, setModelDefs] = useState([]);
    const [relationOptionsMap, setRelationOptionsMap] = useState({});
    const [instanceDisplayMap, setInstanceDisplayMap] = useState({});
    // 详情抽屉：点击列表行展开当前记录详情（与模型数据页面一致）
    const [detailItem, setDetailItem] = useState(null);
    const [detailInverseRelations, setDetailInverseRelations] = useState([]);
    const [detailInverseLoading, setDetailInverseLoading] = useState(false);
    // 关联抽屉：点击关联字段展开关联实例列表/详情
    const [relationDetail, setRelationDetail] = useState(null);

    const loadColumnLabels = useCallback(async (entityType) => {
        try {
            const res = await apiGet(`/idc/column-labels?type=${entityType}`);
            const items = res.items || [];
            const labels = {};
            items.forEach(item => {
                if (item.custom_label && item.custom_label !== item.original_label) {
                    labels[item.original_label] = item.custom_label;
                }
            });
            setHeaderLabels(labels);
        } catch (err) {
            console.error('Failed to load column labels:', err);
        }
    }, []);

    const saveColumnLabel = useCallback(async (entityType, originalLabel, customLabel) => {
        try {
            await apiPut('/idc/column-labels', {
                entity_type: entityType,
                original_label: originalLabel,
                custom_label: customLabel,
            });
        } catch (err) {
            console.error('Failed to save column label:', err);
            alert('保存失败: ' + err.message);
        }
    }, []);

    useEffect(() => {
        if (!openDropdown) return;
        const handleClick = (e) => {
            if (e.target.closest('.idc-dropdown-portal')) return;
            setOpenDropdown(null);
        };
        const id = setTimeout(() => document.addEventListener('click', handleClick), 0);
        return () => {
            clearTimeout(id);
            document.removeEventListener('click', handleClick);
        };
    }, [openDropdown]);

    const fetchData = useCallback(async (appliedMs) => {
        setLoading(true);
        try {
            let ms = appliedMs || readModelSource();
            // 数据源映射以后端为准（跨浏览器共享），localStorage 仅作缓存/离线兜底
            // appliedMs：刚在弹窗里应用的新映射，跳过服务端回读，避免读到旧值把新映射覆盖回去
            if (!appliedMs) {
                try {
                    const res = await apiGet('/idc/settings/model_source');
                    const v = res?.value;
                    if (v && typeof v === 'object') {
                        ms = normalizeModelSource({...ms, ...v});
                        writeModelSource(ms);
                    } else if (['datacenters', 'racks', 'machines'].some(k => levelModelIds(ms[k]).length)) {
                        // 后端还没有配置：把本地已有的映射上传入库
                        apiPut('/idc/settings/model_source', {value: ms}).catch(() => {
                        });
                    }
                } catch (_) {
                }
            }
            setModelSource(ms);

            // 加载机柜位置序号配置
            try {
                const posRes = await apiGet('/idc/settings/rack_positions');
                const pv = posRes?.value;
                if (pv && typeof pv === 'object') {
                    setRackPositions(pv);
                    writeRackPositions(pv);
                } else {
                    const localPos = readRackPositions();
                    if (Object.keys(localPos).length > 0) {
                        setRackPositions(localPos);
                        apiPut('/idc/settings/rack_positions', {value: localPos}).catch(() => {});
                    }
                }
            } catch (_) {
                setRackPositions(readRackPositions());
            }
            const usedModelIds = Array.from(new Set(
                ['datacenters', 'racks', 'machines'].flatMap(k => levelModelIds(ms[k]))
            ));
            const [dcRes, rackRes, machRes, statsRes, agentsRes, modelList] = await Promise.all([
                levelModelIds(ms.datacenters).length ? Promise.resolve(null) : apiGet('/idc/datacenters'),
                levelModelIds(ms.racks).length ? Promise.resolve(null) : apiGet('/idc/racks'),
                levelModelIds(ms.machines).length ? Promise.resolve(null) : apiGet('/idc/machines'),
                apiGet('/idc/stats').catch(() => ({})),
                fetch(`${getCmdbApiBase()}/api/agents`, {headers: authHeaders()}).then(r => r.json()).catch(() => ({agents: []})),
                usedModelIds.length > 0
                    ? api.listModelInstanceModels({per_page: 1000}).catch(() => [])
                    : Promise.resolve([]),
            ]);
            const instancesByModel = {};
            await Promise.all(usedModelIds.map(async (mid) => {
                try {
                    const res = await api.listModelInstances({
                        model_definition_id: mid,
                        keyword: '',
                        page: 1,
                        per_page: 1000,
                    });
                    instancesByModel[mid] = res.items || [];
                } catch (err) {
                    console.error('加载模型实例失败:', err);
                    instancesByModel[mid] = [];
                }
            }));
            const levelItems = (level) => {
                const mapping = ms[level];
                const ids = levelModelIds(mapping);
                if (ids.length === 0) return null;
                // 多模型：每个模型各自按其字段映射适配后拼接，实例携带 _modelId 供编辑/删除路由
                const merged = [];
                ids.forEach(mid => {
                    const instances = instancesByModel[mid];
                    if (!instances) return;
                    const fieldMap = levelFieldsForModel(mapping, mid);
                    merged.push(...adaptModelInstances(instances, {fields: fieldMap}, mid));
                });
                return merged;
            };
            const dcList = levelItems('datacenters') ?? (dcRes?.items || []);
            const rackList = levelItems('racks') ?? (rackRes?.items || []);
            const machList = levelItems('machines') ?? (machRes?.items || []);
            setData({datacenters: dcList, racks: rackList, machines: machList});
            setStats({
                datacenters: levelModelIds(ms.datacenters).length ? dcList.length : (statsRes.datacenters || 0),
                racks: levelModelIds(ms.racks).length ? rackList.length : (statsRes.racks || 0),
                machines: levelModelIds(ms.machines).length ? machList.length : (statsRes.machines || 0),
            });
            setModelDefs(modelList || []);
            const amap = {};
            (agentsRes.agents || []).forEach(a => {
                amap[a.agent_id] = a;
            });
            setAgentsMap(amap);
            setAgentsList(agentsRes.agents || []);
            const idMap = {};
            Object.values(instancesByModel).forEach(instances => {
                (instances || []).forEach(inst => {
                    if (!inst || !inst.id) return;
                    const d = inst.data || {};
                    const modelDef = (modelList || []).find(m => m.id === inst.model_definition_id);
                    const fields = modelDef?.fields || [];
                    let displayVal = '';
                    const nameField = fields.find(f => f.name === 'name' || f.name === 'label' || f.name === 'display_name');
                    if (nameField && d[nameField.name]) {
                        displayVal = String(d[nameField.name]);
                    } else {
                        const ipField = fields.find(f => f.type === 'ip' || f.name === 'ip' || /(^|_)ip$/i.test(f.name));
                        if (ipField && d[ipField.name]) {
                            displayVal = String(d[ipField.name]);
                        } else {
                            const primaryField = fields.find(f => f.primary || f.unique || f.required);
                            if (primaryField && d[primaryField.name]) {
                                displayVal = String(d[primaryField.name]);
                            }
                        }
                    }
                    if (!displayVal && inst.id) {
                        displayVal = String(inst.id).slice(0, 12);
                    }
                    idMap[inst.id] = displayVal;
                });
            });
            setInstanceDisplayMap(idMap);
        } catch (err) {
            console.error('获取数据失败:', err);
        } finally {
            setLoading(false);
        }
    }, []);

    useEffect(() => {
        (async () => {
            const cmdbBase = getCmdbApiBase();
            if (!cmdbBase) return;
            const token = getStoredAuthToken();
            const headers = token ? {Authorization: `Bearer ${token}`} : {};
            try {
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=idc&resource_id=*&permission=idc:read`, {headers});
                const data = await res.json();
                if (!data.allowed) {
                    setNoPermission(true);
                    setLoading(false);
                    return;
                }
                setNoPermission(false);
                const permChecks = await Promise.allSettled([
                    fetch(`${cmdbBase}/api/check-permission?resource_type=idc&resource_id=*&permission=idc:export`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=idc&resource_id=*&permission=idc:create`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=idc&resource_id=*&permission=idc:view-3d`, {headers}).then(r => r.json()),
                ]);
                setPerms({
                    export: permChecks[0].status === 'fulfilled' && permChecks[0].value.allowed,
                    import: permChecks[1].status === 'fulfilled' && permChecks[1].value.allowed,
                    view3d: permChecks[2].status === 'fulfilled' && permChecks[2].value.allowed,
                });
            } catch (_) {
            }
            fetchData();
        })();
    }, [fetchData]);
    useEffect(() => {
        if (noPermission !== false) return;
        const entityType = activeTab === 'fields_map' ? 'machines' : activeTab;
        if (entityType) {
            loadColumnLabels(entityType);
        }
    }, [activeTab, loadColumnLabels, noPermission]);
    useEffect(() => {
        try {
            localStorage.setItem('idc_3d_show', show3D ? '1' : '');
        } catch {
        }
    }, [show3D]);
    useEffect(() => {
        try {
            localStorage.setItem('idc_3d_dc', selectedDc3D || '');
        } catch {
        }
    }, [selectedDc3D]);
    useEffect(() => {
        try {
            localStorage.setItem('idc_active_tab', activeTab);
        } catch {
        }
    }, [activeTab]);

    const loadCustomFieldDefs = useCallback(async () => {
        try {
            const entityType = activeTab === 'fields_map' ? 'machines' : activeTab;
            const res = await apiGet(`/idc/custom-field-defs?type=${entityType}`);
            setCustomFieldDefs(res.items || []);
        } catch (err) {
            console.error('Failed to load custom field defs:', err);
            setCustomFieldDefs([]);
        }
    }, [activeTab]);

    useEffect(() => {
        if (noPermission !== false) return;
        loadCustomFieldDefs();
    }, [loadCustomFieldDefs, noPermission]);

    const loadIpOptions = useCallback(async () => {
        try {
            const cmdbBase = getCmdbApiBase();
            if (!cmdbBase) return;
            const headers = authHeaders();
            const modelRes = await fetch(`${cmdbBase}/api/models?per_page=1000`, {headers}).then(r => r.ok ? r.json() : null).catch(() => null);
            const models = Array.isArray(modelRes) ? modelRes : (Array.isArray(modelRes?.items) ? modelRes.items : []);
            setAllModels(models);
            setModelDefs(prev => (Array.isArray(prev) && prev.length > 0) ? prev : (Array.isArray(models) ? models : []));
            const ipModel = models.find(m => m.model_id === 'IPAddress' || m.model_id === 'IP');
            if (!ipModel) {
                setIpOptions([]);
                setIpModelId('');
            } else {
                setIpModelId(ipModel.id);
            }
        } catch (err) {
            console.error('加载 IP 模型元数据失败:', err);
            setIpOptions([]);
        }
    }, []);

    useEffect(() => {
        if (noPermission !== false) return;
        loadIpOptions();
    }, [loadIpOptions, noPermission]);

    const isModelTab = activeTab !== 'fields_map' && levelModelIds(modelSource[activeTab]).length > 0;
    const activeModelMapping = isModelTab ? modelSource[activeTab] : null;
    const activeModelIds = useMemo(() => levelModelIds(activeModelMapping), [activeModelMapping]);

    const activeModelSourceList = useMemo(() => {
        const list = (Array.isArray(modelDefs) && modelDefs.length > 0) ? modelDefs : (Array.isArray(allModels) ? allModels : []);
        return activeModelIds.map(mid => list.find(m => m.id === mid || m.model_id === mid)).filter(Boolean);
    }, [activeModelIds, modelDefs, allModels]);

    // 兼容原单模型读取点：默认仍指向第一个模型（详情抽屉等处会按记录 _modelId 再精确取）
    const activeModelDef = activeModelSourceList[0] || null;

    // 按记录所属模型取模型定义（多模型时每条记录字段/编辑都以其自身模型为准）
    const getModelDefForItem = useCallback((item) => {
        const mid = item && (item._modelId || item.model_definition_id);
        if (mid) {
            const found = activeModelSourceList.find(m => m.id === mid || m.model_id === mid);
            if (found) return found;
        }
        return activeModelDef || null;
    }, [activeModelSourceList, activeModelDef]);

    const getFieldsMetaForItem = useCallback((item) => {
        const mid = item && (item._modelId || item.model_definition_id);
        const def = getModelDefForItem(item);
        return {def, mapping: mid ? {...(activeModelMapping || {}), fields: levelFieldsForModel(activeModelMapping, mid)} : activeModelMapping};
    }, [activeModelMapping, getModelDefForItem]);

    // 可编辑/可关联的业务字段：多模型时按 modelIds 顺序累加去重（排除内置系统字段）。
    const modelFields = useMemo(() => {
        const seen = new Set();
        const out = [];
        activeModelSourceList.forEach(def => {
            ((def.fields || []).filter(f => f && f.name && !isModelSourceField(f.name))).forEach(f => {
                if (!seen.has(f.name)) { seen.add(f.name); out.push(f); }
            });
        });
        return out;
    }, [activeModelSourceList]);

    // 数据列表要展示模型实例的完整字段，包括内置系统字段（数据状态、创建时间、创建人、维护人、更新时间）。
    // 多模型时表头按 modelIds 顺序累加所有模型字段并去重（按 name）。
    const modelDisplayFields = useMemo(() => {
        const seen = new Set();
        const out = [];
        activeModelSourceList.forEach(def => {
            ((def.fields || []).filter(f => f && f.name)).forEach(f => {
                if (!seen.has(f.name)) { seen.add(f.name); out.push(f); }
            });
        });
        return out;
    }, [activeModelSourceList]);

    useEffect(() => {
        const relationFields = modelFields.filter(f => f && f.name && f.relation?.model_id);
        if (relationFields.length === 0 || activeModelIds.length === 0) {
            setRelationOptionsMap({});
            return;
        }
        let ignore = false;
        const load = async () => {
            const results = await Promise.allSettled(relationFields.map(async (field) => {
                const targetModelId = field.relation.model_id;
                const displayField = (field.relation?.display_field || '').trim();
                // 关联字段可能属于不同模型，用第一个模型作为源；多源精确关联由详情抽屉按记录处理
                const res = await api.listModelInstanceRelationOptions(targetModelId, activeModelIds[0], field.name, '', displayField);
                return [
                    [`${field.name}_${targetModelId}`, res.options || []],
                    [targetModelId, res.options || []]
                ];
            }));
            if (ignore) return;
            const resolved = {};
            for (const r of results) {
                if (r.status === 'fulfilled') {
                    for (const [key, options] of r.value) {
                        resolved[key] = options;
                    }
                }
            }
            setRelationOptionsMap(resolved);
        };
        load();
        return () => { ignore = true; };
    }, [modelFields, activeModelIds]);

    // 模型映射的数据列表展示模型全部字段（含内置系统字段）；物理资产在最后追加虚拟 Agent 列（按 IP 匹配在线状态）
    const modelBaseFields = activeTab === 'machines'
        ? [...modelDisplayFields.map(f => f.name), 'agent']
        : modelDisplayFields.map(f => f.name);
    const modelBaseColumns = activeTab === 'machines'
        ? [...modelDisplayFields.map(f => f.label || f.name), 'Agent']
        : modelDisplayFields.map(f => f.label || f.name);
    const baseFields = isModelTab
        ? modelBaseFields
        : activeTab === 'datacenters' ? DC_FIELDS : activeTab === 'racks' ? RACK_FIELDS : MACHINE_FIELDS;
    const baseColumns = isModelTab
        ? modelBaseColumns
        : activeTab === 'datacenters' ? DC_COLUMNS : activeTab === 'racks' ? RACK_COLUMNS : MACHINE_COLUMNS;
    const allCustomLabels = isModelTab ? [] : customFieldDefs.map(d => d.field_label);
    const allCustomKeys = isModelTab ? [] : customFieldDefs.map(d => d.field_key);
    const allFields = [...baseFields, ...allCustomKeys];
    const allColumns = [...baseColumns, ...allCustomLabels];
    const savedOrder = columnOrder[activeTab];
    const currentFields = savedOrder && savedOrder.length === allFields.length
        ? savedOrder.map(label => {
            const idx = allColumns.indexOf(label);
            return idx >= 0 ? allFields[idx] : '';
        }).filter(Boolean)
        : allFields;
    const currentColumns = savedOrder && savedOrder.length === allColumns.length
        ? savedOrder
        : allColumns;
    const displayColumns = currentColumns.map(c => headerLabels[c] || c);
    const currentItems = data[activeTab] || [];
    const anyLevelMapped = ['datacenters', 'racks', 'machines'].some(k => levelModelIds(modelSource[k]).length > 0);

    // 详情抽屉字段：模型映射页直接使用模型字段，内置表使用当前列（含自定义字段）
    const detailFieldDefs = isModelTab
        ? modelFields
        : currentFields.map((fieldName, idx) => ({
            name: fieldName,
            label: displayColumns[idx] || fieldName,
            type: 'string',
        }));

    // 内置表按名称推导出的层级关联（机柜 ↔ 机房 ↔ 物理资产）
    const builtinDetailRelations = (() => {
        if (isModelTab || !detailItem) return [];
        if (activeTab === 'datacenters') {
            const racks = (data.racks || []).filter(r => r.idc_name
                && (r.idc_name === detailItem.name || r.idc_name === detailItem.room_number));
            const rackNames = new Set(racks.map(r => r.name));
            const machines = (data.machines || []).filter(m => m.rack_name && rackNames.has(m.rack_name));
            return [
                {key: 'racks', label: '包含机柜', tab: 'racks', items: racks},
                {key: 'machines', label: '包含物理资产', tab: 'machines', items: machines},
            ];
        }
        if (activeTab === 'racks') {
            const dc = (data.datacenters || []).find(d => d.name === detailItem.idc_name || d.room_number === detailItem.idc_name);
            const machines = (data.machines || []).filter(m => m.rack_name === detailItem.name);
            return [
                {key: 'dc', label: '所属机房', tab: 'datacenters', items: dc ? [dc] : []},
                {key: 'machines', label: '包含物理资产', tab: 'machines', items: machines},
            ];
        }
        if (activeTab === 'machines') {
            const rack = (data.racks || []).find(r => r.name === detailItem.rack_name);
            const dc = rack
                ? (data.datacenters || []).find(d => d.name === rack.idc_name || d.room_number === rack.idc_name)
                : null;
            return [
                {key: 'rack', label: '所属机柜', tab: 'racks', items: rack ? [rack] : []},
                {key: 'dc', label: '所属机房', tab: 'datacenters', items: dc ? [dc] : []},
            ];
        }
        return [];
    })();

    const handleOpenDetail = useCallback((item) => {
        setRelationDetail(null);
        setDetailItem(item);
    }, []);

    const handleIdcRelationClick = useCallback(async (field, value, optionLabels) => {
        if (!value) return;
        const targetModelId = field.relation?.model_id || '';
        const modelList = (Array.isArray(modelDefs) && modelDefs.length > 0) ? modelDefs : (Array.isArray(allModels) ? allModels : []);
        const targetModel = modelList.find(m => m.id === targetModelId || m.model_id === targetModelId) || null;
        if (optionLabels && optionLabels.length > 1) {
            setRelationDetail({
                instance: null,
                targetModel,
                targetModelId,
                fieldName: field.label || field.name,
                optionLabels,
            });
            return;
        }
        try {
            const instance = await api.getModelInstance(value);
            setRelationDetail({
                instance,
                targetModel,
                targetModelId,
                fieldName: field.label || field.name,
                optionLabels: optionLabels || null,
            });
        } catch (err) {
            alert('加载关联实例失败: ' + (err.message || err));
        }
    }, [modelDefs, allModels]);

    const handleOpenRelationFromItem = useCallback((field, rel, items) => {
        handleIdcRelationClick(field, rel?.id, items);
    }, [handleIdcRelationClick]);

    const handleSelectRelationInstance = useCallback(async (rel) => {
        if (!rel?.id) return;
        try {
            const instance = await api.getModelInstance(rel.id);
            setRelationDetail(prev => (prev ? {...prev, instance} : prev));
        } catch (err) {
            alert('加载关联实例失败: ' + (err.message || err));
        }
    }, []);

    const handleOpenRelatedRecord = useCallback((targetTab, relatedItem) => {
        setActiveTab(targetTab);
        setPage(1);
        setSearch('');
        setEnumFilters({});
        setRelationDetail(null);
        setDetailItem(relatedItem);
    }, []);

    // 内置表关联项过多时收起为「首个 +N」，点击展开完整关联列表
    const handleOpenBuiltinRelationGroup = useCallback((group) => {
        if (!group?.items?.length) return;
        setRelationDetail({
            builtin: true,
            tab: group.tab,
            instance: null,
            targetModel: null,
            fieldName: group.label,
            optionLabels: group.items.map((it) => ({
                id: it.id ?? it.name,
                label: it.name || it.id || '—',
                data: it,
            })),
        });
    }, []);

    const handleNavigateInverse = useCallback((rel) => {
        if (!rel?.source_model_id) return;
        setDetailItem(null);
        navigate(`/model-instances?modelDefinitionId=${rel.source_model_id}`);
    }, [navigate]);

    const handleNavigateModel = useCallback((modelId) => {
        if (!modelId) return;
        setRelationDetail(null);
        setDetailItem(null);
        navigate(`/model-instances?modelDefinitionId=${modelId}`);
    }, [navigate]);

    const handleNavigateAgent = useCallback((agent) => {
        if (agent?.agent_id) {
            navigate(`/agent-management/${agent.agent_id}`);
        }
    }, [navigate]);

    useEffect(() => {
        if (!detailItem?.id || !isModelTab) {
            setDetailInverseRelations([]);
            setDetailInverseLoading(false);
            return;
        }
        let ignore = false;
        setDetailInverseLoading(true);
        api.getInverseRelations(detailItem.id).then((res) => {
            if (!ignore) {
                setDetailInverseRelations(res?.relations || []);
                setDetailInverseLoading(false);
            }
        }).catch(() => {
            if (!ignore) {
                setDetailInverseRelations([]);
                setDetailInverseLoading(false);
            }
        });
        return () => { ignore = true; };
    }, [detailItem?.id, isModelTab]);

    useEffect(() => {
        if (anyLevelMapped && activeTab === 'fields_map') {
            setActiveTab('machines');
        }
    }, [anyLevelMapped, activeTab]);

    const renderIpBadge = (ip, label, onClick) => (
        onClick ? (
            <a
                href="#"
                onClick={(e) => { e.preventDefault(); onClick(e); }}
                style={{color: 'var(--link, #3b82f6)', textDecoration: 'none', cursor: 'pointer'}}
            >
                {ip}
            </a>
        ) : (
            <span>{ip}</span>
        )
    );

    const renderIpLink = (v, label, nav, item, customFieldKey, fallbackModelId) => {
        const val = toVal(v);
        if (!val) {
            return <span style={{color: 'var(--text-3)'}}>—</span>;
        }
        const persisted = (item?.custom_fields && item.custom_fields[customFieldKey]) || item?.[customFieldKey];
        const mappedModelId = persisted || fallbackModelId || ipToModelIdMap[val] || '';
        const onClick = mappedModelId
            ? (e) => {
                e.stopPropagation();
                nav(`/model-instances?modelDefinitionId=${mappedModelId}`);
            }
            : null;
        return renderIpBadge(val, label, onClick);
    };

    const handleHeaderRename = useCallback((originalLabel, newLabel) => {
        setHeaderLabels(prev => {
            const next = {...prev};
            if (newLabel === originalLabel) {
                delete next[originalLabel];
            } else {
                next[originalLabel] = newLabel;
            }
            return next;
        });
        const entityType = activeTab === 'fields_map' ? 'machines' : activeTab;
        saveColumnLabel(entityType, originalLabel, newLabel);
    }, [activeTab, saveColumnLabel]);

    // 打开机柜位置序号修改弹窗
    const handleOpenPositionModal = useCallback((rack) => {
        setPositionModalRack(rack);
        const currentPos = getRackPositionVal(rack, rackPositions);
        setPositionModalInput(currentPos !== '' && currentPos !== undefined && currentPos !== null ? String(currentPos) : '');
        setPositionModalError('');
    }, [rackPositions]);

    // 保存机柜位置序号
    const handleSaveRackPosition = useCallback(async () => {
        if (!positionModalRack) return;
        const rawVal = String(positionModalInput || '').trim();
        
        // 验证：如果是空，表示清除；如果非空，必须是正整数
        let parsedNum = null;
        if (rawVal !== '') {
            const n = parseInt(rawVal, 10);
            if (isNaN(n) || n <= 0 || String(n) !== rawVal) {
                setPositionModalError('位置序号必须是大于0的正整数');
                return;
            }
            parsedNum = n;
        }

        const currentRackId = positionModalRack.id !== undefined && positionModalRack.id !== null ? String(positionModalRack.id) : '';
        const currentRackNameKey = getRackNamePositionKey(positionModalRack);
        const currentIdc = positionModalRack.idc_name || '';

        // 验证：同一个机房内位置序号不能重复
        if (parsedNum !== null) {
            const conflictRack = (data.racks || []).find(r => {
                const rId = r.id !== undefined && r.id !== null ? String(r.id) : '';
                const rNameKey = getRackNamePositionKey(r);
                if (rId && currentRackId && rId === currentRackId) return false;
                if (rNameKey === currentRackNameKey) return false;

                const rIdc = r.idc_name || '';
                if (rIdc !== currentIdc) return false;

                const pos = getRackPositionVal(r, rackPositions);
                return Number(pos) === parsedNum;
            });

            if (conflictRack) {
                setPositionModalError(`位置序号 ${parsedNum} 在机房「${currentIdc || '默认'}」中已被机柜「${conflictRack.name || conflictRack.id}」占用，同一个机房机柜位置不能重复`);
                return;
            }
        }

        setSavingPosition(true);
        try {
            const nextPositions = {...rackPositions};
            const idKey = currentRackId;
            const nameKey = currentRackNameKey;

            if (parsedNum === null) {
                if (idKey) delete nextPositions[idKey];
                if (nameKey) delete nextPositions[nameKey];
            } else {
                if (idKey) nextPositions[idKey] = parsedNum;
                if (nameKey) nextPositions[nameKey] = parsedNum;
            }

            setRackPositions(nextPositions);
            writeRackPositions(nextPositions);
            await apiPut('/idc/settings/rack_positions', {value: nextPositions});

            setPositionModalRack(null);
            setPositionModalInput('');
            setPositionModalError('');
        } catch (err) {
            console.error('保存机柜位置失败:', err);
            setPositionModalError('保存失败: ' + (err.message || '网络错误'));
        } finally {
            setSavingPosition(false);
        }
    }, [positionModalRack, positionModalInput, rackPositions, data.racks]);

    // 按 agent_id 或 IP 匹配实例对应的 Agent
    const findAgentForInstance = useCallback((item) => {
        if (!item) return null;
        if (item.agent_id) {
            const byId = agentsMap[item.agent_id] || agentsList.find(a => a.agent_id === item.agent_id);
            if (byId) return byId;
        }
        const ips = [item.manage_ip, item.business_ip, item.ip]
            .map(s => String(s || '').trim())
            .filter(Boolean);
        if (ips.length === 0) return null;
        return agentsList.find(a => ips.includes(String(a.ip || '').trim())) || null;
    }, [agentsMap, agentsList]);

    const renderAgentCell = (agent) => {
        if (!agent) {
            return <span style={{color: 'var(--text-3)', fontSize: 12}}>未安装</span>;
        }
        const online = agent.status === 'online';
        return (
            <span style={{
                display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13,
                color: online ? '#10b981' : '#ef4444', cursor: 'pointer', textDecoration: 'none'
            }}
                  onClick={(e) => {
                      e.stopPropagation();
                      navigate(`/agent-management/${agent.agent_id}`);
                  }}>
                <span style={{
                    display: 'inline-block', width: 8, height: 8, borderRadius: '50%',
                    background: online ? '#10b981' : '#ef4444'
                }}/>
                {agent.hostname || agent.agent_id?.slice(0, 8)}
            </span>
        );
    };

    const cellRenderers = useMemo(() => {
        if (isModelTab) {
            const renderers = {};
            // 多模型：每个模型映射的业务「状态」字段都要着色（按字段去重）
            const mappedStatuses = new Set();
            activeModelIds.forEach(mid => {
                const s = levelFieldsForModel(activeModelMapping, mid)?.status;
                if (s && s !== 'status') mappedStatuses.add(s);
            });
            // 「数据状态」是模型内置系统字段：优先取实例原始 data，避免数据源映射把状态列覆盖成业务状态值
            renderers['status'] = (v, item) => {
                const raw = item && item.data && item.data.status !== undefined ? item.data.status : v;
                const t = systemStatusText(raw);
                if (!t) return '';
                return <span className={`idc-badge ${t === '有效' ? 'green' : 'red'}`}>{t}</span>;
            };
            mappedStatuses.forEach(mappedStatus => {
                renderers[mappedStatus] =
                    (v) => <span className={`idc-badge ${idcStatusBadgeClass(v)}`}>{toVal(v)}</span>;
            });
            // 内置系统时间字段统一格式化，避免直接展示 ISO 时间戳
            modelDisplayFields.forEach(f => {
                if (!f || !f.name || f.type !== 'datetime' || renderers[f.name]) return;
                renderers[f.name] = (v, item) => {
                    const raw = item && item.data && item.data[f.name] !== undefined
                        ? item.data[f.name]
                        : (item && item[f.name] !== undefined ? item[f.name] : v);
                    const text = formatIdcDateTime(raw);
                    return text === '—' ? '' : text;
                };
            });
            // 关联类型字段解析显示值 - 与模型数据页面一致（优先处理并支持点击跳转对应模型）
            modelFields.forEach(f => {
                const isRelation = f.type === 'relation' || (f.relation && f.relation.model_id);
                if (isRelation && f.relation?.model_id) {
                    renderers[f.name] = (v, item) => {
                        const val = (item && item[f.name] !== undefined) ? item[f.name] : v;
                        return renderCellContent(
                            f,
                            val,
                            item?.id,
                            relationOptionsMap,
                            undefined,
                            item,
                            (field, targetInstanceId, optionLabels) => {
                                handleIdcRelationClick(field, targetInstanceId, optionLabels);
                            }
                        );
                    };
                }
            });
            // 其余枚举/状态类字段（如机柜「启用/停用」）自动着色
            modelFields.forEach(f => {
                if (!f || !f.name || renderers[f.name]) return;
                renderers[f.name] = (v, item) => {
                    const s = toVal(v).trim();
                    if (!s) return '';
                    if (!STATUS_TOKEN_RE.test(s)) return s;
                    return <span className={`idc-badge ${idcStatusBadgeClass(s)}`}>{s}</span>;
                };
            });
            // 为所有尚未有渲染器的字段添加通用UUID解析（处理关联字段但没有relation属性的情况）
            modelFields.forEach(f => {
                if (!f || !f.name || renderers[f.name]) return;
                renderers[f.name] = (v) => {
                    const s = toVal(v);
                    if (!s) return '';
                    if (/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(s)) {
                        if (instanceDisplayMap[s]) return instanceDisplayMap[s];
                        for (const [, opts] of Object.entries(relationOptionsMap)) {
                            const optionMap = new Map(opts.map(o => [o.value, o]));
                            const opt = optionMap.get(s);
                            if (opt) {
                                const displayFieldName = String(opt.data && Object.keys(opt.data).find(k => /name|label|ip/i.test(k)) || '').trim();
                                const dv = displayFieldName ? opt.data?.[displayFieldName] : undefined;
                                if (dv !== undefined && dv !== null && dv !== '') return String(dv);
                                return opt.label || opt.value || s.slice(0, 20);
                            }
                        }
                        return s.slice(0, 12) + '...';
                    }
                    if (!STATUS_TOKEN_RE.test(s)) return s;
                    return <span className={`idc-badge ${idcStatusBadgeClass(s)}`}>{s}</span>;
                };
            });
            // IP 类型字段使用与内置数据一致的 IP 徽章样式
            modelFields.forEach(f => {
                if (!f || !f.name || renderers[f.name]) return;
                const isIp = f.type === 'ip' || (f.type !== 'relation' && /(^|_)ip$/i.test(f.name));
                if (isIp) {
                    renderers[f.name] = (v, item) => renderIpLink(v, 'IPv4', navigate, item, `_${f.name}_model_id`, item?._modelId || activeModelIds[0]);
                }
            });
            if (activeTab === 'machines') {
                renderers['agent'] = (v, item) => renderAgentCell(findAgentForInstance(item));
            }
            return renderers;
        }
        if (activeTab === 'racks') {
            return {
                status: (v) => <span className={`idc-badge ${toVal(v) === '启用' ? 'green' : ''}`}>{toVal(v)}</span>,
            };
        }
        if (activeTab === 'machines') {
            return {
                environment: (v) => {
                    const val = toVal(v);
                    const cls = val === '生产' ? 'red' : val === '测试' ? 'yellow' : val === '开发' ? 'blue' : '';
                    return <span className={`idc-badge no-bg ${cls}`}>{val}</span>;
                },
                status: (v) => <span className={`idc-badge ${toVal(v) === '在线' ? 'green' : 'red'}`}>{toVal(v)}</span>,
                management_ip: (v, item) => renderIpLink(v, 'IPv4', navigate, item, '_manage_ip_model_id'),
                out_of_band_ip: (v, item) => renderIpLink(v, 'IPv4', navigate, item, '_oob_ip_model_id'),
                agent_id: (v) => renderAgentCell(v ? (agentsMap[v] || agentsList.find(a => a.agent_id === v)) : null),
            };
        }
        return {};
    }, [activeTab, agentsMap, agentsList, navigate, ipModelId, ipToModelIdMap, isModelTab, activeModelMapping, activeModelIds, modelFields, modelDisplayFields, relationOptionsMap, instanceDisplayMap, handleIdcRelationClick]);

    const filteredItems = useMemo(() => {
        let arr = currentItems;
        if (search) {
            arr = arr.filter(item =>
                currentFields.some(f => toVal(item[f]).toLowerCase().includes(search.toLowerCase()))
            );
        }
        const activeEnum = Object.entries(enumFilters).filter(([, v]) => v);
        if (activeEnum.length > 0) {
            arr = arr.filter(item =>
                activeEnum.every(([k, v]) => toVal(item[k]).trim() === v)
            );
        }
        return arr;
    }, [currentItems, search, currentFields, enumFilters]);

    const handleEnumFilterChange = useCallback((fieldName, val) => {
        setEnumFilters(prev => ({...prev, [fieldName]: val}));
        setPage(1);
    }, []);

    const enumFieldDefs = useMemo(() => (
        isModelTab
            ? (modelFields || []).filter(f => f && f.type === 'enum' && (f.enum_options || []).length > 0)
            : []
    ), [isModelTab, modelFields]);

    useEffect(() => {
        setEnumFilters({});
    }, [activeTab]);

    const paginatedItems = activeTab === 'machines' || activeTab === 'racks' || activeTab === 'datacenters'
        ? filteredItems.slice((page - 1) * pageSize, page * pageSize)
        : filteredItems;
    const totalPages = Math.max(1, Math.ceil(filteredItems.length / pageSize));

    useEffect(() => {
        if (page > totalPages) setPage(1);
    }, [page, totalPages]);

    const handleEdit = (item) => {
        setEditItem(item);
        setNewModelId(item?._modelId || item?.model_definition_id || activeModelIds[0] || '');
        setShowEdit(true);
    };

    const handleNew = () => {
        setEditItem(null);
        setNewModelId(activeModelIds[0] || '');
        setShowEdit(true);
    };

    const handleSave = async (form, id, targetModelId) => {
        if (isModelTab) {
            if (id) {
                // 更新：按记录自身所属模型，避免把记录写到别的模型下
                const mid = targetModelId || editItem?._modelId || activeModelIds[0];
                await api.updateModelInstance(id, {model_definition_id: mid, data: form});
            } else {
                const mid = targetModelId || newModelId || activeModelIds[0];
                await api.createModelInstance({model_definition_id: mid, data: form});
            }
            await fetchData();
            return;
        }
        const path = `/idc/${activeTab}`;
        if (id) {
            await apiPut(`${path}/${id}`, form);
        } else {
            await apiPost(path, form);
        }

        if (activeTab === 'machines' && id) {
            const oldAgentId = editItem?.agent_id;
            const newAgentId = form.agent_id;
            const cmdbBase = getCmdbApiBase();
            const headers = authHeaders();
            if (oldAgentId && oldAgentId !== newAgentId) {
                await fetch(`${cmdbBase}/api/agents/bind-device`, {
                    method: 'POST',
                    headers: {...headers, 'Content-Type': 'application/json'},
                    body: JSON.stringify({agent_id: oldAgentId, device_id: null}),
                }).catch(() => {
                });
            }
            if (newAgentId) {
                await fetch(`${cmdbBase}/api/agents/bind-device`, {
                    method: 'POST',
                    headers: {...headers, 'Content-Type': 'application/json'},
                    body: JSON.stringify({agent_id: newAgentId, device_id: id}),
                }).catch(() => {
                });
            }
        }

        await fetchData();
    };

    // 3D 机柜详情侧栏双击编辑：直接写回设备所在的模型实例 / 内置表，
    // 保存后 fetchData 重新拉取，U 位、状态等系统字段与 3D 视图同步更新
    const handle3DMachineFieldSave = useCallback(async (machine, key, value, meta = {}) => {
        if (!machine || machine.id === undefined || machine.id === null) {
            throw new Error('记录缺少 ID，无法保存');
        }
        // 多模型：按记录自身所属模型路由，缺省回退到 machines 层第一个模型
        const machinesModelId = machine?._modelId
            || levelModelIds(modelSource?.machines)[0]
            || null;
        if (machinesModelId) {
            // 模型实例 PUT 是全量 data 校验，需带原有字段做底再覆盖被编辑字段
            const raw = machine._raw || machine.data || {};
            await api.updateModelInstance(machine.id, {
                model_definition_id: machinesModelId,
                data: {...raw, [key]: value},
            });
        } else {
            // 内置表 PUT 为整行更新，同样要提交完整行
            const {id, _raw, data, ...row} = machine;
            const body = meta.custom
                ? {...row, custom_fields: {...(row.custom_fields || {}), [key]: value}}
                : {...row, [key]: value};
            await apiPut(`/idc/machines/${id}`, body);
        }
        await fetchData();
    }, [modelSource, fetchData]);

    const handleDelete = async (item) => {
        // 单条删除先确认，与批量删除保持一致；带记录名避免误删
        const tabLabel = TABS.find(t => t.key === activeTab)?.label || '该记录';
        if (!confirm(`确定要删除${tabLabel}「${item?.name || item?.id}」吗？此操作不可恢复。`)) return;
        try {
            if (isModelTab) {
                await api.deleteModelInstance(item.id);
            } else {
                await apiDelete(`/idc/${activeTab}/${item.id}`);
            }
            await fetchData();
        } catch (err) {
            if (err.message && (err.message.includes('无权限') || err.message.includes('权限不足'))) {
                alert('⚠️ 权限不足，无法执行删除操作，请联系管理员');
            } else {
                alert('删除失败：' + (err.message || '未知错误'));
            }
        }
    };

    const handleToggleSelect = (id) => {
        setSelectedIds(prev => {
            const next = new Set(prev);
            if (next.has(id)) next.delete(id);
            else next.add(id);
            return next;
        });
    };

    const handleSelectAll = (checked) => {
        if (checked) {
            setSelectedIds(new Set(paginatedItems.map(item => item.id)));
        } else {
            setSelectedIds(new Set());
        }
    };

    const handleBatchDelete = async () => {
        if (selectedIds.size === 0) return;
        if (!confirm(`确定要删除选中的 ${selectedIds.size} 项吗？`)) return;
        setDeletingSelected(true);
        let success = 0, fail = 0;
        if (isModelTab) {
            const ids = Array.from(selectedIds);
            try {
                const result = await api.batchDeleteModelInstances(ids);
                if (result?.job_id) {
                    // 异步删除：立即释放页面，后台任务继续；完成状态由「异步任务」页面统一查看。
                    success = ids.length;
                } else {
                    fail = ids.length;
                }
            } catch (err) {
                fail = ids.length;
            }
        } else {
            for (const id of selectedIds) {
                try {
                    await apiDelete(`/idc/${activeTab}/${id}`);
                    success++;
                } catch (err) {
                    fail++;
                }
            }
        }
        setDeletingSelected(false);
        setSelectedIds(new Set());
        await fetchData();
    };

    useEffect(() => {
        setSelectedIds(new Set());
    }, [activeTab]);

    const handleImport = async (importData) => {
        const result = await apiPost('/idc/import', importData);
        alert(`导入完成！\n数据中心: ${result.datacenters} 条\n机柜: ${result.racks} 条\n物理资产: ${result.machines} 条`);
        await fetchData();
    };

    const handleImportWithCustom = async (importData, customHeaderMap) => {
        const merged = {datacenters: [], racks: [], machines: []};
        const builtInFieldKeys = new Set([
            ...Object.values(DC_HEADER_MAP),
            ...Object.values(RACK_HEADER_MAP),
            ...Object.values(MACHINE_HEADER_MAP),
        ]);
        for (const type of ['datacenters', 'racks', 'machines']) {
            merged[type] = (importData[type] || []).map(item => {
                const entry = {...item};
                const customFields = {};
                for (const [ch, key] of Object.entries(customHeaderMap[type] || {})) {
                    if (ch in item && !builtInFieldKeys.has(key)) {
                        customFields[key] = item[ch];
                    }
                }
                if (Object.keys(customFields).length > 0) {
                    entry.custom_fields = customFields;
                }
                return entry;
            });
        }
        const result = await apiPost('/idc/import', merged);
        alert(`导入完成！\n数据中心: ${result.datacenters} 条\n机柜: ${result.racks} 条\n物理资产: ${result.machines} 条`);
        await fetchData();
    };

    const fetchColumnLabels = async (entityType) => {
        try {
            const res = await apiGet(`/idc/column-labels?type=${entityType}`);
            const items = res.items || [];
            const labels = {};
            items.forEach(item => {
                if (item.custom_label && item.custom_label !== item.original_label) {
                    labels[item.original_label] = item.custom_label;
                }
            });
            return labels;
        } catch (e) {
            console.warn('加载自定义表头失败:', e);
            return {};
        }
    };

    const handleExportTemplate = async (type) => {
        const tabLabel = (TABS.find(t => t.key === type) || {}).label || type;
        if (!window.confirm(`将下载「${tabLabel}」导入模板（仅表头，不含数据），是否继续？`)) return;
        const XLSX = await import('xlsx-js-style');
        const wb = XLSX.utils.book_new();
        let headers, filename;

        const labels = await fetchColumnLabels(type);
        if (type === 'datacenters') {
            headers = [...DC_COLUMNS.map(c => labels[c] || c)];
            filename = 'IDC.xlsx';
        } else if (type === 'racks') {
            headers = [...RACK_COLUMNS.map(c => labels[c] || c)];
            filename = 'IDCRACK.xlsx';
        } else {
            headers = [...MACHINE_COLUMNS.map(c => labels[c] || c)];
            filename = 'PHYSICALMACHINE.xlsx';
        }

        try {
            const res = await apiGet(`/idc/custom-field-defs?type=${type}`);
            const defs = res.items || [];
            defs.forEach(d => {
                if (!headers.includes(d.field_label)) headers.push(d.field_label);
            });
        } catch (e) {
            console.warn('导出自定义表头失败:', e);
        }

        const ws_data = [headers];
        const ws = XLSX.utils.aoa_to_sheet(ws_data);

        const colWidths = headers.map(h => ({wch: Math.max(h.length * 2, 16)}));
        ws['!cols'] = colWidths;

        for (let i = 0; i < headers.length; i++) {
            const ref = XLSX.utils.encode_cell({r: 0, c: i});
            if (ws[ref]) {
                ws[ref].s = {font: {bold: true, color: {rgb: 'FF0000'}}};
            }
        }

        XLSX.utils.book_append_sheet(wb, ws, 'sheet1');
        XLSX.writeFile(wb, filename);
    };

    const handleExport = async (type) => {
        const tabLabel = (TABS.find(t => t.key === type) || {}).label || type;
        if (!window.confirm(`将导出「${tabLabel}」数据（共 ${(data[type] || []).length} 条）为 Excel 文件，是否继续？`)) return;
        const XLSX = await import('xlsx-js-style');
        const wb = XLSX.utils.book_new();
        let headers, filename, items, headerMap;

        if (levelModelIds(modelSource[type]).length) {
            // 多模型：导出表头与数据列表一致，按绑定顺序累加全部模型字段（含内置系统字段）
            const seenF = new Set();
            const flds = [];
            levelModelIds(modelSource[type]).forEach(mid => {
                const def = (modelDefs || []).find(m => m.id === mid);
                ((def && def.fields) || []).filter(f => f && f.name).forEach(f => {
                    if (!seenF.has(f.name)) { seenF.add(f.name); flds.push(f); }
                });
            });
            const exportHeaders = flds.map(f => f.label || f.name);
            const exportItems = (data[type] || []).map(it => it._raw || it);
            const rows = [
                exportHeaders,
                ...exportItems.map(it => flds.map(f => {
                    const v = it[f.name];
                    if (v === undefined || v === null || v === '') return '';
                    if (f.name === 'status') return systemStatusText(v);
                    if (f.type === 'datetime') return formatIdcDateTime(v);
                    if (v === true || v === 'true') return '有效';
                    if (v === false || v === 'false') return '无效';
                    return typeof v === 'object' ? JSON.stringify(v) : v;
                })),
            ];
            const ws = XLSX.utils.aoa_to_sheet(rows);
            ws['!cols'] = exportHeaders.map(h => ({wch: Math.max(String(h).length * 2, 16)}));
            for (let i = 0; i < exportHeaders.length; i++) {
                const ref = XLSX.utils.encode_cell({r: 0, c: i});
                if (ws[ref]) {
                    ws[ref].s = {font: {bold: true, color: {rgb: 'FF0000'}}};
                }
            }
            XLSX.utils.book_append_sheet(wb, ws, 'sheet1');
            XLSX.writeFile(wb, `${type}.xlsx`);
            return;
        }

        const labels = await fetchColumnLabels(type);
        if (type === 'datacenters') {
            headers = [...DC_COLUMNS.map(c => labels[c] || c)];
            headerMap = {};
            DC_COLUMNS.forEach((col) => {
                const displayLabel = labels[col] || col;
                if (displayLabel) headerMap[displayLabel] = DC_HEADER_MAP[col];
            });
            filename = 'IDC.xlsx';
            items = data.datacenters || [];
        } else if (type === 'racks') {
            headers = [...RACK_COLUMNS.map(c => labels[c] || c)];
            headerMap = {};
            RACK_COLUMNS.forEach((col) => {
                const displayLabel = labels[col] || col;
                if (displayLabel) headerMap[displayLabel] = RACK_HEADER_MAP[col];
            });
            filename = 'IDCRACK.xlsx';
            items = data.racks || [];
        } else {
            headers = [...MACHINE_COLUMNS.map(c => labels[c] || c)];
            headerMap = {};
            MACHINE_COLUMNS.forEach((col) => {
                const displayLabel = labels[col] || col;
                if (displayLabel) headerMap[displayLabel] = MACHINE_HEADER_MAP[col];
            });
            filename = 'PHYSICALMACHINE.xlsx';
            items = data.machines || [];
        }

        try {
            const res = await apiGet(`/idc/custom-field-defs?type=${type}`);
            const defs = res.items || [];
            defs.forEach(d => {
                if (!headers.includes(d.field_label)) headers.push(d.field_label);
            });
        } catch (e) {
            console.warn('导出自定义表头失败:', e);
        }

        const rows = [headers];

        for (const item of items) {
            const row = headers.map(h => {
                if (h in headerMap) return item[headerMap[h]] ?? '';
                return (item.custom_fields && item.custom_fields[h]) ?? '-';
            });
            rows.push(row);
        }

        const ws = XLSX.utils.aoa_to_sheet(rows);

        const colWidths = headers.map(h => ({wch: Math.max(h.length * 2, 16)}));
        ws['!cols'] = colWidths;

        for (let i = 0; i < headers.length; i++) {
            const ref = XLSX.utils.encode_cell({r: 0, c: i});
            if (ws[ref]) {
                ws[ref].s = {font: {bold: true, color: {rgb: 'FF0000'}}};
            }
        }

        XLSX.utils.book_append_sheet(wb, ws, 'sheet1');
        XLSX.writeFile(wb, filename);
    };

    const handleLogout = async () => {
        await logout();
        navigate('/login', {replace: true});
    };

    if (!user) return <Navigate to="/login" replace/>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="机房管理"
                    subtitle="IDC 机房管理"
                    brandIcon="bi bi-houses"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat idc-page-wrap">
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
                title="机房管理"
                subtitle="管理机房与基础设施"
                brandIcon="bi bi-building"
                message="您没有查看机房管理的权限，请联系管理员"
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
                title="机房管理"
                subtitle="IDC 机房管理"
                theme={theme}
                brandIcon="bi bi-houses"
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content wrap-flat idc-page-wrap">
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    flex: 1,
                    minHeight: 0,
                    overflow: 'hidden',
                    display: 'flex',
                    flexDirection: 'column',
                }}>
                <div className="idc-page">
                    {/* Header */}
                    <div className="idc-header">
                        <div className="idc-header-left">
                            <h1> 机房管理</h1>
                            <div className="idc-stats">
                                <span className="idc-stat"><i className="bi bi-building"/> {stats.datacenters} 数据中心</span>
                                <span className="idc-stat"><i className="bi bi-layers"/> {stats.racks} 机柜</span>
                                <span className="idc-stat"><i
                                    className="bi bi-cpu"/> {stats.machines} 物理资产</span>
                            </div>
                        </div>
                        <div className="idc-header-right">
                            <button
                                className={`idc-btn ${anyLevelMapped ? 'idc-btn-3d' : 'idc-btn-secondary'}`}
                                onClick={() => setShowModelSource(true)}
                                title="为数据中心/机柜/物理资产选择模型数据源"
                            >
                                <i className="bi bi-diagram-2"/> 数据源{anyLevelMapped ? '·已映射' : ''}
                            </button>
                            {/* 新增按「当前 tab 自身」判断：只有物理资产映射了数据源时，
                                未映射的数据中心/机柜仍走原生 /idc 接口，应允许新增 */}
                            {!isModelTab && (
                                <button className="idc-btn idc-btn-primary" onClick={handleNew}
                                        disabled={activeTab === 'fields_map'}>
                                    <i className="bi bi-plus-lg"/> 新增
                                </button>
                            )}
                            {perms.import && !anyLevelMapped && (
                                <button className="idc-btn idc-btn-secondary" onClick={() => setShowImport(true)}>
                                    <i className="bi bi-upload"/> 导入
                                </button>
                            )}

                            {!anyLevelMapped && (
                                <div className="idc-export-group" ref={exportBtnRef}>
                                    <button className="idc-btn idc-btn-secondary" onClick={() => {
                                        setDropdownPos(exportBtnRef.current.getBoundingClientRect());
                                        setOpenDropdown(openDropdown === 'export' ? null : 'export');
                                    }}>
                                        <i className="bi bi-download"/> 导出数据
                                    </button>
                                </div>
                            )}

                            {perms.export && !anyLevelMapped && (
                                <>
                                    <div className="idc-export-group" ref={templateBtnRef}>
                                        <button className="idc-btn idc-btn-secondary" onClick={() => {
                                            setDropdownPos(templateBtnRef.current.getBoundingClientRect());
                                            setOpenDropdown(openDropdown === 'template' ? null : 'template');
                                        }}>
                                            <i className="bi bi-file-earmark-excel"/> 导出模板
                                        </button>
                                    </div>
                                </>
                            )}
                            {perms.view3d && (
                                data.datacenters.length > 1 ? (
                                    <div className="idc-export-group" ref={view3dBtnRef}>
                                        <button className="idc-btn idc-btn-3d" onClick={() => {
                                            setDropdownPos(view3dBtnRef.current.getBoundingClientRect());
                                            setOpenDropdown(openDropdown === '3d' ? null : '3d');
                                        }}>
                                            <i className="bi bi-hdd-rack"/> 3D机房
                                        </button>
                                    </div>
                                ) : (
                                    <button className="idc-btn idc-btn-3d" onClick={() => {
                                        setSelectedDc3D(data.datacenters[0]?.name || '');
                                        setShow3D(true);
                                    }}>
                                        <i className="bi bi-hdd-rack"/> 3D机房
                                    </button>
                                )
                            )}
                            <button
                                className="idc-btn idc-btn-3d"
                                title="导出当前页数据为 Excel"
                                onClick={() => handleExport(activeTab === 'fields_map' ? 'machines' : activeTab)}
                            >
                                <i className="bi bi-download"/> 导出
                            </button>
                        </div>
                    </div>

                    {/* Tabs（idc-tabs-thin：本页下划线单独调细为 1px，VC管理等其它页面仍是 2px） */}
                    <div className="idc-tabs idc-tabs-thin">
                        {TABS.filter(tab => !(anyLevelMapped && tab.key === 'fields_map')).map(tab => {
                            const count = stats[tab.key] || 0;
                            const boundNames = levelModelIds(modelSource[tab.key]).map(mid =>
                                (modelDefs || []).find(m => m.id === mid)?.name).filter(Boolean);
                            const tabLabel = boundNames.length
                                ? `${boundNames.join('/')}(${tab.label})`
                                : tab.label;
                            return (
                                <button
                                    key={tab.key}
                                    className={`idc-tab ${activeTab === tab.key ? 'active' : ''}`}
                                    onClick={() => {
                                        if (activeTab !== tab.key) {
                                            setDetailItem(null);
                                            setRelationDetail(null);
                                        }
                                        setActiveTab(tab.key);
                                    }}
                                    title={boundNames.length ? `数据源：模型「${boundNames.join('、')}」` : undefined}
                                >
                                    <i className={tab.icon}/> {tabLabel}
                                    {tab.key !== 'fields_map' && <span className="idc-tab-count">{count}</span>}
                                </button>
                            );
                        })}
                        <div className={`idc-search ${activeTab === 'fields_map' ? 'idc-search-disabled' : ''}`}
                             style={{marginLeft: 'auto'}}>
                            <i className="bi bi-search"/>
                            <input
                                type="text"
                                placeholder="搜索..."
                                value={search}
                                disabled={activeTab === 'fields_map'}
                                onChange={e => setSearch(e.target.value)}
                            />
                        </div>
                    </div>

                    {/* Table / Field Mapping */}
                    {activeTab === 'fields_map' ? (
                        <div className="idc-table-section">
                            <div className="idc-table-wrap">
                                {(() => {
                                    const machineDefs = customFieldDefs.filter(d => d.entity_type === 'machines');
                                    const allCols = [...MACHINE_COLUMNS, ...machineDefs.map(d => d.field_label)];
                                    const allFlds = [...MACHINE_FIELDS, ...machineDefs.map(d => d.field_key)];
                                    const displayCols = allCols.map(col => headerLabels[col] || col);
                                    const pairs = allCols.map((col, i) => ({
                                        col: displayCols[i],
                                        fld: allFlds[i],
                                        original: col
                                    }));
                                    const chunkSize = 3;
                                    const rows = [];
                                    for (let ri = 0; ri < Math.ceil(pairs.length / chunkSize); ri++) {
                                        rows.push(pairs.slice(ri * chunkSize, ri * chunkSize + chunkSize));
                                    }
                                    return (
                                        <table className="idc-table fields-map-table" style={{width: '100%'}}>
                                            <thead>
                                            <tr>
                                                {[0, 1, 2].map(i => (
                                                    <React.Fragment key={i}>
                                                        <th>中文表头</th>
                                                        <th style={{borderRight: i < 2 ? '1px solid var(--border)' : 'none'}}>字段名</th>
                                                    </React.Fragment>
                                                ))}
                                            </tr>
                                            </thead>
                                            <tbody>
                                            {rows.map((row, ri) => (
                                                <tr key={ri}>
                                                    {[0, 1, 2].map(i => {
                                                        const p = row[i];
                                                        return (
                                                            <React.Fragment key={i}>
                                                                <td style={{display: p ? '' : 'none'}}>
                                                                    {p?.col}
                                                                    {p?.original !== p?.col && <span style={{
                                                                        fontSize: 11,
                                                                        color: 'var(--text-3)',
                                                                        marginLeft: 4
                                                                    }}>(原: {p?.original})</span>}
                                                                </td>
                                                                <td style={{
                                                                    fontFamily: 'monospace',
                                                                    color: 'var(--text-3)',
                                                                    borderRight: i < 2 ? '1px solid var(--border)' : 'none',
                                                                    display: p ? '' : 'none'
                                                                }}>{p?.fld}</td>
                                                            </React.Fragment>
                                                        );
                                                    })}
                                                </tr>
                                            ))}
                                            </tbody>
                                        </table>
                                    );
                                })()}
                            </div>
                        </div>
                    ) : loading ? (
                        <div className="idc-loading"><i className="bi bi-arrow-repeat spin"/> 加载中...</div>
                    ) : (
                        <div className="idc-table-section">
                            <DataTable
                                columns={currentColumns}
                                fields={currentFields}
                                items={paginatedItems}
                                onEdit={handleEdit}
                                onDelete={handleDelete}
                                renderers={cellRenderers}
                                customColumns={customFieldDefs.map(d => d.field_label)}
                                customFields={customFieldDefs.map(d => d.field_key)}
                                onManageColumns={() => setShowColumnManager(true)}
                                onReorderColumns={() => setShowColumnReorder(true)}
                                selectedIds={selectedIds}
                                onToggleSelect={handleToggleSelect}
                                onSelectAll={handleSelectAll}
                                onBatchDelete={handleBatchDelete}
                                deletingSelected={deletingSelected}
                                displayColumns={displayColumns}
                                originalColumns={currentColumns}
                                onHeaderRename={isModelTab ? undefined : handleHeaderRename}
                                readOnly={isModelTab}
                                enumFields={enumFieldDefs}
                                enumFilters={enumFilters}
                                onEnumFilterChange={handleEnumFilterChange}
                                onRowClick={handleOpenDetail}
                                 extraActions={activeTab === 'machines' ? [{
                                     label: (item) => (!isModelTab && item.agent_id) ? '已安装' : '安装Agent',
                                     icon: (item) => (!isModelTab && item.agent_id) ? '' : 'bi bi-download',
                                     className: (item) => (!isModelTab && item.agent_id) ? 'idc-btn-installed' : 'idc-btn-primary',
                                     disabled: (item) => !isModelTab && !!item.agent_id,
                                     onClick: (item) => {
                                         if (isModelTab) {
                                             navigate('/agent-management');
                                         } else if (!item.agent_id) {
                                             navigate('/agent-management?install_device=' + item.id);
                                         }
                                     },
                                 }] : activeTab === 'racks' ? [{
                                    label: (item) => {
                                        const pos = getRackPositionVal(item, rackPositions);
                                        return (pos !== '' && pos !== undefined && pos !== null) ? `(#${pos})` : '位置';
                                    },
                                    icon: () => 'bi bi-geo-alt',
                                    className: (item) => {
                                        const pos = getRackPositionVal(item, rackPositions);
                                        return (pos !== '' && pos !== undefined && pos !== null) ? 'idc-btn-position-configured' : '';
                                    },
                                    onClick: (item) => {
                                         handleOpenPositionModal(item);
                                     },
                                 }] : undefined}
                            />
                            <div className="pagination idc-fixed-pagination">
                                    <span
                                        className="pagination-info">共 {filteredItems.length} 条，第 {page}/{totalPages} 页</span>
                                <div className="pagination-size-group">
                                    <span className="pagination-size-label">每页</span>
                                    <select
                                        className="pagination-size-select"
                                        value={pageSize}
                                        onChange={e => {
                                            setPageSize(Number(e.target.value));
                                            setPage(1);
                                        }}
                                    >
                                        {[10, 20, 50, 100, 500].map(s => <option key={s}
                                                                                 value={s}>{s}</option>)}
                                    </select>
                                    <span className="pagination-size-label">条</span>
                                </div>
                                <button className="pagination-btn" disabled={page <= 1}
                                        onClick={() => setPage(page - 1)}>
                                    <i className="bi bi-chevron-left"/> 上一页
                                </button>
                                <button className="pagination-btn" disabled={page >= totalPages}
                                        onClick={() => setPage(page + 1)}>
                                    下一页 <i className="bi bi-chevron-right"/>
                                </button>
                            </div>
                        </div>
                    )}
                </div>
                </div>
            </div>

            {show3D && selectedDc3D && (() => {
                // 多模型：3D 侧栏字段取 machines 层所有模型的并集（按 name 去重）
                const machinesModelList = levelModelIds(modelSource.machines).map(mid =>
                    (modelDefs || []).find(m => m.id === mid)).filter(Boolean);
                const machine3DFields = machinesModelList.length
                    ? (() => {
                        const seen = new Set();
                        const out = [];
                        machinesModelList.forEach(def => {
                            ((def.fields || []).filter(f => f && f.name && f.type !== 'relation' && !isModelSourceField(f.name))).forEach(f => {
                                if (!seen.has(f.name)) { seen.add(f.name); out.push({key: f.name, label: f.label || f.name, type: f.type, enumOptions: f.enum_options || []}); }
                            });
                        });
                        return out;
                    })()
                    : null;
                const d3LabelMap = {};
                if (machine3DFields) {
                    machine3DFields.forEach(f => {
                        const base = f.label || f.name;
                        d3LabelMap[f.key] = headerLabels[base] || base;
                    });
                } else {
                    MACHINE_FIELDS.forEach((k, i) => {
                        d3LabelMap[k] = headerLabels[MACHINE_COLUMNS[i]] || MACHINE_COLUMNS[i];
                    });
                    customFieldDefs.filter(d => d.entity_type === 'machines').forEach(d => {
                        d3LabelMap[d.field_key] = headerLabels[d.field_label] || d.field_label;
                    });
                }
                return (
                    <IdcRackView
                        racks={data.racks.filter(r => matchDcRack(r))}
                        machines={data.machines.filter(m => {
                            const rack = data.racks.find(r => r.name === m.rack_name);
                            return rack && matchDcRack(rack);
                        })}
                        datacenters={data.datacenters.filter(d => d.name === selectedDc3D)}
                        rackPositions={rackPositions}
                        dataLoading={loading}
                        customFieldDefs={!machine3DFields ? customFieldDefs.filter(d => d.entity_type === 'machines') : []}
                        machineModelFields={machine3DFields}
                        labelMap={d3LabelMap}
                        onMachineFieldSave={handle3DMachineFieldSave}
                        onGetRelatedPorts={api.getRelatedPorts}
                        onClose={() => {
                            setShow3D(false);
                            setSelectedDc3D(null);
                            try {
                                localStorage.removeItem('idc_3d_dc');
                                localStorage.removeItem('idc_3d_rack');
                                localStorage.removeItem('idc_3d_machine');
                            } catch {
                            }
                        }}
                    />
                );
            })()}
            {openDropdown === 'export' && (
                <DropdownPortal
                    items={[
                        {
                            label: 'IDC.xlsx（数据中心）', onClick: () => {
                                handleExport('datacenters');
                                setOpenDropdown(null);
                            }
                        },
                        {
                            label: 'IDCRACK.xlsx（机柜）', onClick: () => {
                                handleExport('racks');
                                setOpenDropdown(null);
                            }
                        },
                        {
                            label: 'PHYSICALMACHINE.xlsx（物理资产）', onClick: () => {
                                handleExport('machines');
                                setOpenDropdown(null);
                            }
                        },
                    ]}
                    position={{left: dropdownPos.left, top: dropdownPos.bottom + 4}}
                />
            )}
            {openDropdown === 'template' && (
                <DropdownPortal
                    items={[
                        {
                            label: 'IDC.xlsx（数据中心）', onClick: () => {
                                handleExportTemplate('datacenters');
                                setOpenDropdown(null);
                            }
                        },
                        {
                            label: 'IDCRACK.xlsx（机柜）', onClick: () => {
                                handleExportTemplate('racks');
                                setOpenDropdown(null);
                            }
                        },
                        {
                            label: 'PHYSICALMACHINE.xlsx（物理资产）', onClick: () => {
                                handleExportTemplate('machines');
                                setOpenDropdown(null);
                            }
                        },
                    ]}
                    position={{right: window.innerWidth - dropdownPos.right, top: dropdownPos.bottom + 4}}
                />
            )}
            {openDropdown === '3d' && (
                <DropdownPortal
                    className="idc-dropdown-3d"
                    items={data.datacenters.map(dc => {
                        const rackCount = data.racks.filter(r => r.idc_name === dc.name || (dc.room_number && r.idc_name === dc.room_number)).length;
                        return {
                            icon: 'bi bi-building',
                            label: dc.name,
                            count: rackCount,
                            onClick: () => {
                                setSelectedDc3D(dc.name);
                                setShow3D(true);
                                setOpenDropdown(null);
                            }
                        };
                    })}
                    position={{
                        right: window.innerWidth - (dropdownPos.left + dropdownPos.width),
                        top: dropdownPos.bottom + 4
                    }}
                />
            )}
            <ImportModal show={showImport} onClose={() => setShowImport(false)} onImport={handleImport}
                         onImportWithCustom={handleImportWithCustom} headerLabels={headerLabels}/>
            <ColumnManagerModal
                show={showColumnManager}
                onClose={() => setShowColumnManager(false)}
                defs={customFieldDefs}
                entityType={activeTab}
                onRefresh={loadCustomFieldDefs}
                baseColumns={baseColumns}
                headerLabels={headerLabels}
                onHeaderRename={handleHeaderRename}
            />
            <ColumnReorderModal
                show={showColumnReorder}
                onClose={() => setShowColumnReorder(false)}
                columns={currentColumns}
                onSave={(ordered) => {
                    const next = {...columnOrder, [activeTab]: ordered};
                    setColumnOrder(next);
                    localStorage.setItem('idc_column_order', JSON.stringify(next));
                }}
            />
            {isModelTab && activeModelDef ? (
                <InstanceFormModal
                    show={showEdit}
                    onClose={() => setShowEdit(false)}
                    onSave={handleSave}
                    item={editItem}
                    modelDef={editItem ? getModelDefForItem(editItem)
                        : (activeModelSourceList.find(m => m.id === newModelId || m.model_id === newModelId) || activeModelDef)}
                    modelOptions={activeModelSourceList.map(m => ({id: m.id, name: m.name}))}
                    selectedModelId={editItem ? (editItem._modelId || editItem.model_definition_id) : newModelId}
                    onModelChange={setNewModelId}
                />
            ) : (
                <EditModal
                    show={showEdit}
                    onClose={() => setShowEdit(false)}
                    onSave={handleSave}
                    item={editItem}
                    type={activeTab}
                    customFieldDefs={customFieldDefs}
                    agentsList={activeTab === 'machines' ? agentsList : []}
                    datacenters={data.datacenters}
                    racksList={data.racks}
                    ipOptions={activeTab === 'machines' ? ipOptions : []}
                    models={activeTab === 'machines' ? allModels : []}
                    defaultIpModelId={activeTab === 'machines' ? ipModelId : ''}
                />
            )}
            <ModelSourceModal
                show={showModelSource}
                onClose={() => setShowModelSource(false)}
                models={(modelDefs || []).length > 0 ? modelDefs : allModels}
                source={modelSource}
                onApply={async (next) => {
                    setModelSource(next);
                    writeModelSource(next);
                    try {
                        await apiPut('/idc/settings/model_source', {value: next});
                    } catch {
                        alert('映射已本地生效，但保存到服务器失败，换浏览器可能丢失');
                    }
                    fetchData(next);
                }}
            />
            {positionModalRack && (
                <div className="idc-modal-overlay" onClick={() => {
                    if (!savingPosition) {
                        setPositionModalRack(null);
                        setPositionModalError('');
                    }
                }}>
                    <div className="idc-modal" onClick={e => e.stopPropagation()} style={{maxWidth: 440}}>
                        <div className="idc-modal-header">
                            <h3 className="idc-modal-title">
                                <i className="bi bi-geo-alt" style={{marginRight: 6}}/>
                                设置机柜排列序号
                            </h3>
                            <button
                                className="idc-btn-icon"
                                onClick={() => {
                                    if (!savingPosition) {
                                        setPositionModalRack(null);
                                        setPositionModalError('');
                                    }
                                }}
                            >
                                <i className="bi bi-x-lg"/>
                            </button>
                        </div>
                        <div className="idc-modal-body">
                            <div style={{
                                padding: '10px 12px',
                                background: 'var(--surface-2, rgba(148, 163, 184, 0.08))',
                                border: '1px solid var(--border-2, var(--border))',
                                borderRadius: 6,
                                marginBottom: 16,
                                fontSize: 13,
                                color: 'var(--text-2)'
                            }}>
                                <div><strong style={{color: 'var(--text)'}}>机柜名称：</strong>{positionModalRack.name || positionModalRack.id || '—'}</div>
                                {positionModalRack.idc_name && (
                                    <div style={{marginTop: 4}}><strong style={{color: 'var(--text)'}}>所属机房：</strong>{positionModalRack.idc_name}</div>
                                )}
                            </div>
                            <div className="idc-form-group">
                                <label className="idc-form-label">
                                    位置序号 <span style={{color: '#ef4444'}}>*</span>
                                </label>
                                <input
                                    type="number"
                                    min="1"
                                    step="1"
                                    className="idc-input"
                                    placeholder="请输入正整数位置序号（例如：1, 2, 3...）"
                                    value={positionModalInput}
                                    onChange={e => {
                                        setPositionModalInput(e.target.value);
                                        setPositionModalError('');
                                    }}
                                    onKeyDown={e => {
                                        if (e.key === 'Enter') {
                                            handleSaveRackPosition();
                                        }
                                    }}
                                    autoFocus
                                />
                                <div style={{fontSize: 12, color: 'var(--text-3)', marginTop: 6, lineHeight: 1.5}}>
                                    用于机柜视图中机柜从左到右/按序排列。同一个机房内机柜位置序号不能重复。清空输入保存可取消已配置的序号。
                                </div>
                            </div>
                            {positionModalError && (
                                <div style={{
                                    marginTop: 12,
                                    padding: '8px 12px',
                                    background: 'rgba(239, 68, 68, 0.1)',
                                    color: '#ef4444',
                                    borderRadius: 6,
                                    fontSize: 13,
                                    display: 'flex',
                                    alignItems: 'center',
                                    gap: 6
                                }}>
                                    <i className="bi bi-exclamation-circle-fill"/>
                                    {positionModalError}
                                </div>
                            )}
                        </div>
                        <div className="idc-modal-footer">
                            <button
                                className="idc-btn"
                                type="button"
                                disabled={savingPosition}
                                onClick={() => {
                                    setPositionModalRack(null);
                                    setPositionModalError('');
                                }}
                            >
                                取消
                            </button>
                            <button
                                className="idc-btn idc-btn-primary"
                                type="button"
                                disabled={savingPosition}
                                onClick={handleSaveRackPosition}
                            >
                                {savingPosition ? <><i className="bi bi-arrow-repeat spin"/> 保存中...</> : '保存'}
                            </button>
                        </div>
                    </div>
                </div>
            )}
            <IdcDetailDrawer
                item={detailItem}
                tab={activeTab}
                isModelTab={isModelTab}
                modelDef={detailItem ? getModelDefForItem(detailItem) : activeModelDef}
                detailFields={detailFieldDefs}
                customFieldKeys={allCustomKeys}
                relationOptionsMap={relationOptionsMap}
                inverseRelations={detailInverseRelations}
                inverseLoading={detailInverseLoading}
                builtinRelations={builtinDetailRelations}
                agentsMap={agentsMap}
                agentsList={agentsList}
                agent={activeTab === 'machines' ? findAgentForInstance(detailItem) : null}
                onClose={() => {
                    setDetailItem(null);
                    setRelationDetail(null);
                }}
                onOpenRelation={handleOpenRelationFromItem}
                onOpenRelated={handleOpenRelatedRecord}
                onOpenBuiltinRelationGroup={handleOpenBuiltinRelationGroup}
                onNavigateInverse={handleNavigateInverse}
                onNavigateAgent={handleNavigateAgent}
            />
            <IdcRelationDrawer
                detail={relationDetail}
                relationOptionsMap={relationOptionsMap}
                onClose={() => setRelationDetail(null)}
                onBack={() => setRelationDetail(prev => (prev ? {...prev, instance: null} : prev))}
                onSelect={handleSelectRelationInstance}
                onSelectBuiltin={(rel) => {
                    const targetTab = relationDetail?.tab;
                    if (rel?.data && targetTab) {
                        handleOpenRelatedRecord(targetTab, rel.data);
                    } else {
                        setRelationDetail(null);
                    }
                }}
                onNavigateModel={handleNavigateModel}
            />
        </div>
    );
}
