import React, {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {useNavigate} from 'react-router-dom';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import Modal from '../components/Modal';
import {useAuth} from '../AuthContext';
import {useTheme} from '../ThemeContext';
import {api, getStoredAuthToken} from '../api';
import {API_BASE} from '../constants';
import {getCmdbApiBase} from '../config';

function formatDateTime(value) {
    if (!value) return '—';
    const date = new Date(value);
    if (isNaN(date.getTime())) return String(value);
    const pad = (n) => String(n).padStart(2, '0');
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

function authHeaders() {
    const token = getStoredAuthToken();
    return token ? {Authorization: `Bearer ${token}`} : {};
}

const ENUM_COLORS = [
    '#6366f1', '#22c55e', '#ef4444', '#f59e0b', '#3b82f6',
    '#ec4899', '#14b8a6', '#8b5cf6', '#f97316', '#06b6d4',
    '#84cc16', '#d946ef', '#0ea5e9', '#eab308',
];

function normalizeEnumOption(opt) {
    if (!opt) return {value: '', label: '', color: ENUM_COLORS[0]};
    if (typeof opt === 'string') return {value: opt, label: opt, color: ENUM_COLORS[0]};
    return {
        value: String(opt.value ?? opt.label ?? ''),
        label: String(opt.label ?? opt.value ?? ''),
        color: opt.color || ENUM_COLORS[0]
    };
}

function isStatusField(field) {
    return field?.name === 'status';
}

function getFieldTypeLabel(type, field) {
    switch (type) {
        case 'string':
            return '字符串';
        case 'number':
            return '数字';
        case 'boolean':
            return '布尔值';
        case 'date':
            return '日期';
        case 'datetime':
            return '日期时间';
        case 'text':
            return '长文本';
        case 'json':
            return 'JSON';
        case 'struct':
            return '结构体';
        case 'array':
            return '数组';
        case 'enum':
            return '枚举';
        case 'float':
            return '浮点数';
        case 'relation':
            return '关联关系';
        case 'password':
            return '密码';
        case 'ip':
            return field?.ip_version === 'ipv6' ? 'IP地址 (IPv6)' : 'IP地址 (IPv4)';
        default:
            return type || '未定义';
    }
}

function isMultiRelationField(field) {
    const relationType = String(field?.relation?.relation_type || '').trim();
    return relationType === 'one_to_many'
        || relationType === 'many_to_many'
        || relationType === 'oneToMany'
        || relationType === 'manyToMany';
}

function isSystemReadonlyField(field) {
    return field?.name === 'createTime' || field?.name === 'creator' || field?.name === 'updated_at' || field?.name === 'created_at' || field?.name === 'maintainer';
}

const IPV4_REGEX = /^((25[0-5]|2[0-4]\d|1\d{2}|[1-9]\d|[1-9]|0)\.){3}(25[0-5]|2[0-4]\d|1\d{2}|[1-9]\d|[1-9]|0)$/;

const DT_PAD = (n) => String(n).padStart(2, '0');

function parseDateTimeValue(val) {
    if (!val) return null;
    const m = String(val).trim().replace('T', ' ').match(/^(\d{4})-(\d{1,2})-(\d{1,2})(?: (\d{1,2}):(\d{1,2})(?::(\d{1,2})))?/);
    if (!m) return null;
    return {
        year: +m[1], month: +m[2], day: +m[3],
        hour: m[4] ? +m[4] : 0,
        minute: m[5] ? +m[5] : 0,
        second: m[6] ? +m[6] : 0,
    };
}

function buildDateTimeValue(sel, isDateTime) {
    const dateStr = `${sel.year}-${DT_PAD(sel.month)}-${DT_PAD(sel.day)}`;
    return isDateTime
        ? `${dateStr} ${DT_PAD(sel.hour)}:${DT_PAD(sel.minute)}:${DT_PAD(sel.second ?? 0)}`
        : dateStr;
}

function formatDisplayText(value, maxLength = 40) {
    if (value === undefined || value === null || value === '') {
        return '—';
    }
    if (Array.isArray(value)) {
        if (value.length === 0) return '—';
        const text = value.join('、');
        return text.length > Math.max(maxLength, 80) ? `${text.slice(0, Math.max(maxLength, 80))}...` : text;
    }
    const text = typeof value === 'string' ? value : String(value);
    return text.length > maxLength ? `${text.slice(0, maxLength)}...` : text;
}

function applyNumericTransform(value, transform, unit) {
    if (value === undefined || value === null || value === '') return '—';
    const num = Number(value);
    if (Number.isNaN(num)) return String(value);

    let displayValue = num;
    if (transform && typeof transform === 'string' && transform.trim()) {
        const tokens = transform.trim().split(/\s+/);
        let current = num;
        let i = 0;
        while (i < tokens.length) {
            const token = tokens[i];
            const opMatch = token.match(/^([+\-*/])(\d+.*)$/);
            if (opMatch) {
                const op = opMatch[1];
                const operand = parseFloat(opMatch[2]);
                if (!Number.isNaN(operand)) {
                    if (op === '*') current = current * operand;
                    else if (op === '/') current = operand !== 0 ? current / operand : current;
                    else if (op === '+') current = current + operand;
                    else if (op === '-') current = current - operand;
                }
                i++;
            } else if ((token === '+' || token === '-' || token === '*' || token === '/') && i + 1 < tokens.length) {
                const operand = parseFloat(tokens[i + 1]);
                if (!Number.isNaN(operand)) {
                    if (token === '*') current = current * operand;
                    else if (token === '/') current = operand !== 0 ? current / operand : current;
                    else if (token === '+') current = current + operand;
                    else if (token === '-') current = current - operand;
                }
                i += 2;
            } else {
                i++;
            }
        }
        displayValue = current;
    }

    const formatted = Number.isInteger(displayValue) ? String(displayValue) : parseFloat(displayValue.toFixed(6)).toString();
    return unit ? `${formatted} ${unit}` : formatted;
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

function getAvatarText(value) {
    const text = String(value || '').trim();
    if (!text) return 'NA';
    return Array.from(text)[0].toUpperCase();
}

function getDisplayValue(field, value, maxLengthOverride) {
    if (!field) return '—';
    if (value === undefined || value === null) return '—';

    if (field.name === 'updated_at' || field.name === 'created_at' || field.name === 'createTime' || field.name === 'createtime' || field.name === 'create_time') {
        return formatDateTime(value);
    }

    if (field.type === 'boolean') {
        if (isStatusField(field)) {
            return value ? '有效' : '无效';
        }
        return value ? '是' : '否';
    }

    if (field.type === 'json' || field.type === 'struct' || field.type === 'array') {
        return formatDisplayText(typeof value === 'object' ? JSON.stringify(value) : String(value), 80);
    }

    if (field.type === 'password') {
        return value ? '••••••' : '—';
    }

    if ((field.type === 'number' || field.type === 'float') && (field.display_transform || field.display_unit)) {
        return applyNumericTransform(value, field.display_transform, field.display_unit);
    }

    if (field.type === 'datetime') {
        if (value === undefined || value === null || value === '') return '—';
        return formatDateTime(value);
    }

    if (field.type === 'date') {
        if (value === undefined || value === null || value === '') return '—';
        return String(value).slice(0, 10);
    }

    return formatDisplayText(value, maxLengthOverride != null ? maxLengthOverride : (Array.isArray(value) ? 80 : 40));
}

function getInstanceFieldValue(instance, field) {
    if (field?.name === 'updated_at') {
        return instance?.updated_at;
    }
    if (field?.name === 'created_at') {
        return instance?.created_at;
    }
    return instance?.data?.[field?.name];
}

function getRelationOptionLabel(field, option) {
    const displayFieldName = String(field?.relation?.display_field || '').trim();
    const displayValue = displayFieldName ? option?.data?.[displayFieldName] : undefined;

    if (displayValue !== undefined && displayValue !== null && displayValue !== '') {
        return formatDisplayText(displayValue, 80);
    }

    return formatDisplayText(option?.label || option?.value || '', 80);
}

function getRelationDisplayValue(field, value, relationOptionsMap = {}, instance) {
    if (!field) return '—';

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
        if (labels.length <= 3) return labels.join('、');
        return labels.slice(0, 2).join('、') + ` 等${labels.length}项`;
    }

    if (value === undefined || value === null) return '—';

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
        if (labels.length === 0) return '—';
        if (labels.length <= 3) return labels.join('、');
        return labels.slice(0, 2).join('、') + ` 等${labels.length}项`;
    }

    return getDisplayValue(field, value);
}

function getTableCellDisplayValue(field, value, relationOptionsMap = {}, instance, maxLengthOverride) {
    if (!field) return '—';
    if (field.type === 'relation') {
        return getRelationDisplayValue(field, value, relationOptionsMap, instance);
    }
    return getDisplayValue(field, value, maxLengthOverride);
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

function getColumnType(field) {
    if (field.badge_style) return 'badge';
    if (field.type === 'boolean') return 'status';
    if (field.type === 'number' || field.type === 'float') return 'badge';
    if (field.display_avatar) return 'person';
    if (field.type === 'relation') return 'text';

    const name = String(field.name || '').toLowerCase();
    const label = String(field.label || '').toLowerCase();
    const combined = `${name} ${label}`;
    if (combined.includes('状态')) return 'status';
    if (combined.includes('级别') || combined.includes('等级') || combined.includes('类型') || combined.includes('分类')) return 'badge';
    return 'text';
}

function normalizeBadgeColor(color) {
    if (typeof color === 'string' && /^#[0-9a-fA-F]{6}$/.test(color)) {
        return color;
    }
    return '#6b7280';
}

function getBadgeClassName(value) {
    const text = String(value || '').toLowerCase();
    if (text.includes('高') || text.includes('p0') || text.includes('critical') || text.includes('严重')) {
        return 'is-danger';
    }
    if (text.includes('中') || text.includes('p1') || text.includes('warning')) {
        return 'is-warning';
    }
    if (text.includes('低') || text.includes('p2') || text.includes('success') || text.includes('正常')) {
        return 'is-success';
    }
    if (text.includes('devops') || text.includes('技术') || text.includes('平台')) {
        return 'is-cyan';
    }
    if (text.includes('业务') || text.includes('产品')) {
        return 'is-purple';
    }
    return 'is-default';
}

function renderFieldTypeChip(field, theme) {
    const typeColorMap = {
        string: '#2563eb',
        number: '#EE82EE',
        float: '#0891b2',
        boolean: '#f87171',
        date: '#fbbf24',
        datetime: '#fbbf24',
        text: '#00d4ff',
        json: '#4ade80',
        struct: '#4ade80',
        array: theme === 'dark' ? '#a78bfa' : '#483D8B',
        enum: '#FF8C00',
        relation: '#7c3aed',
        password: '#87CEFA',
        ip: '#C71585',
    };
    const typeLabelMap = {
        string: '字符串',
        number: '数字',
        float: '浮点数',
        boolean: '布尔',
        date: '日期',
        datetime: '日期时间',
        text: '长文本',
        json: 'JSON',
        struct: '结构体',
        array: '数组',
        enum: '枚举',
        password: '密码',
        ip: field.ip_version === 'ipv6' ? 'IP地址 (IPv6)' : 'IP地址 (IPv4)',
        relation: `关联关系 (${field.relation?.relation_type === 'oneToMany' || field.relation?.relation_type === 'one_to_many' ? '一对多'
            : field.relation?.relation_type === 'manyToOne' || field.relation?.relation_type === 'many_to_one' ? '多对一'
                : field.relation?.relation_type === 'manyToMany' || field.relation?.relation_type === 'many_to_many' ? '多对多' : '一对一'})`,
    };
    const label = field.type === 'relation' ? typeLabelMap.relation : (typeLabelMap[field.type] || '字符串');
    const color = typeColorMap[field.type] || '#60a5fa';
    return (
        <span style={{
            fontSize: 10,
            color,
            marginLeft: 'auto',
            padding: '1px 6px',
            borderRadius: 3
        }}>
            {label}
        </span>
    );
}

function renderFieldHeaderView(field, theme, fieldAlertTasks = null, onHistoryClick = null) {
    const hasAlert = fieldAlertTasks && fieldAlertTasks.length > 0;
    const alertTask = hasAlert ? fieldAlertTasks[0] : null;
    const triggerText = alertTask
        ? (alertTask.trigger_type === 'days'
            ? `提前 ${alertTask.days} 天`
            : `指定时间 ${String(alertTask.alert_time || '').slice(0, 16).replace('T', ' ')}`)
        : '';
    return (
        <div style={{display: 'flex', alignItems: 'center', gap: 5, marginBottom: 5}}>
            <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text)'}}>{field.label || field.name}</span>
            <code style={{
                fontSize: 10,
                color: 'var(--text-3)',
                padding: '1px 4px',
                borderRadius: 3,
                border: '1px solid var(--border-2)'
            }}>{field.name}</code>
            {hasAlert && (
                <span
                    title={`该字段已配置到期提醒（${triggerText}）`}
                    style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        fontSize: 10,
                        width: 18,
                        height: 18,
                        borderRadius: '50%',
                        background: 'rgba(239, 68, 68, 0.12)',
                        color: 'rgb(239, 68, 68)',
                        flexShrink: 0
                    }}
                >
                    <i className="bi bi-bell-fill"
                       style={{fontSize: 9}}/>
                </span>
            )}
            {hasAlert && onHistoryClick && (
                <button
                    type="button"
                    onClick={(e) => {
                        e.stopPropagation();
                        onHistoryClick(field, fieldAlertTasks);
                    }}
                    style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        width: 18,
                        height: 18,
                        borderRadius: '50%',
                        border: 'none',
                        background: 'rgba(79, 124, 255, 0.12)',
                        color: 'var(--accent, #4f7cff)',
                        cursor: 'pointer',
                        lineHeight: 1,
                        padding: 0,
                        flexShrink: 0,
                    }}
                    title="查看该字段的告警执行记录与历史"
                >
                    <i className="bi bi-clock-history"
                       style={{fontSize: 9}}/>
                </button>
            )}
            {field.required && <span style={{fontSize: 9, color: '#ef4444'}}>*必填</span>}
            {field.unique && <span style={{
                fontSize: 9,
                color: '#ef4444',
                background: 'rgba(239,68,68,0.1)',
                padding: '1px 5px',
                borderRadius: 3
            }}>唯一</span>}
            {renderFieldTypeChip(field, theme)}
        </div>
    );
}

function instanceHasFieldAlert(item, field) {
    if (!item || !field) return false;
    return Array.isArray(item.field_alert_fields) && item.field_alert_fields.includes(field.name);
}

function renderFieldAlertIcon(field, item) {
    return (
        <span
            title={`字段「${field.label || field.name}」已配置字段告警`}
            style={{
                display: 'inline',
                whiteSpace: 'nowrap',
                color: '#ef4444',
                marginLeft: 4,
                fontSize: 12,
                flexShrink: 0
            }}
        >
            (<i className="bi bi-bell-fill" style={{fontSize: 12}}/>)
        </span>
    );
}

function renderCellContent(field, value, instanceId, relationOptionsMap = {}, instance, onRelationClick, onExpandJson) {
    if (!field) return '—';

    const displayValue = getTableCellDisplayValue(field, value, relationOptionsMap, instance);
    const fullDisplayValue = field.type === 'relation'
        ? (getRelationFullText(field, value, relationOptionsMap, instance) || displayValue)
        : getTableCellDisplayValue(field, value, relationOptionsMap, instance, 9999);
    const columnType = getColumnType(field);
    const isJsonOrStruct = field.type === 'json' || field.type === 'struct' || field.type === 'array';
    const isExpandable = isJsonOrStruct || field.type === 'text';

    const enumColorMatch = field.type === 'enum' && value != null && value !== '' && (field.enum_options || []).length > 0
        ? (() => {
            const enumOption = normalizeEnumOption(field.enum_options.find(o => normalizeEnumOption(o).value === String(value)));
            return enumOption && typeof enumOption === 'object' ? (enumOption.color || ENUM_COLORS[0]) : ENUM_COLORS[0];
        })()
        : null;

    if (enumColorMatch) {
        return (
            <span
                className="instance-cell-text"
                title={fullDisplayValue}
                style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 5,
                    padding: '2px 8px',
                    borderRadius: 999,
                    fontSize: 12,
                    fontWeight: 500,
                    background: `${enumColorMatch}18`,
                    color: enumColorMatch,
                    border: `1px solid ${enumColorMatch}35`,
                    whiteSpace: 'nowrap'
                }}
            >
                <span style={{width: 6, height: 6, borderRadius: '50%', background: enumColorMatch}}/>
                {displayValue}
            </span>
        );
    }

    if ((columnType === 'person' || field.type === 'relation') && displayValue && displayValue !== '—') {
        const isClickableRelation = field.type === 'relation' && onRelationClick;
        const avatarColor = getAvatarColor(displayValue);
        if (isClickableRelation) {
            let ids = [];
            let optionLabels = [];
            const targetModelId = field.relation?.model_id || '';
            const relationOptions = relationOptionsMap[`${field.name}_${targetModelId}`] || relationOptionsMap[targetModelId] || [];
            if (field.relation?.auto_generated && instance) {
                const sourceFieldName = field.relation.source_field_name;
                const matched = relationOptions.filter((opt) => {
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
                optionLabels = ids.map((id) => {
                    const opt = relationOptions.find((o) => o.value === id);
                    return {id, label: opt ? getRelationOptionLabel(field, opt) : id, data: opt?.data || {}};
                });
            }
            if (ids.length === 1) {
                return (
                    <div className="instance-person-cell" style={{cursor: 'pointer', minWidth: 0, maxWidth: '100%'}} onClick={(e) => {
                        e.stopPropagation();
                        onRelationClick(field, ids[0]);
                    }}>
                        <span className={`instance-avatar avatar-${avatarColor}`} style={{width: 22, height: 22, fontSize: 10, flexShrink: 0}}>{getAvatarText(displayValue)}</span>
                        <span className="instance-person-text" style={{fontSize: 12, minWidth: 0, flexShrink: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}} title={displayValue}>{displayValue}</span>
                    </div>
                );
            }
            if (ids.length > 1) {
                const firstLabel = optionLabels[0]?.label || ids[0];
                return (
                    <div className="instance-person-cell"
                         style={{cursor: 'pointer', display: 'inline-flex', alignItems: 'center', gap: 6, minWidth: 0, maxWidth: '100%'}}
                         onClick={(e) => {
                             e.stopPropagation();
                             onRelationClick(field, ids[0], optionLabels);
                         }}>
                        <span className={`instance-avatar avatar-${avatarColor}`}
                              style={{width: 22, height: 22, fontSize: 10, flexShrink: 0}}>{getAvatarText(firstLabel)}</span>
                        <span style={{
                            fontSize: 12,
                            color: 'var(--text)',
                            minWidth: 0,
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                            flexShrink: 1
                        }} title={displayValue}>{firstLabel}</span>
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
        }
        let avatarText = displayValue;
        if (field.type === 'relation') {
            const relationOptions = relationOptionsMap[`${field.name}_${field.relation?.model_id || ''}`] || relationOptionsMap[field.relation?.model_id || ''] || [];
            const optionMap = new Map(relationOptions.map(option => [option.value, option]));
            if (Array.isArray(value) && value.length > 0) {
                const firstOption = optionMap.get(value[0]);
                if (firstOption) {
                    avatarText = getRelationOptionLabel(field, firstOption);
                }
            }
        }
        if (Array.isArray(value) && value.length > 1) {
            return (
                <div className="instance-person-cell" title={fullDisplayValue} style={{minWidth: 0, maxWidth: '100%'}}>
                    <span className={`instance-avatar avatar-${avatarColor}`} style={{width: 22, height: 22, fontSize: 10, flexShrink: 0}}>
                        {getAvatarText(avatarText)}
                    </span>
                    <span style={{minWidth: 0, maxWidth: 220, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontSize: 12, flexShrink: 1}} title={fullDisplayValue}>
                        {avatarText}
                    </span>
                    <span style={{
                        fontSize: 10,
                        color: '#fff',
                        background: 'var(--accent)',
                        borderRadius: 999,
                        padding: '1px 6px',
                        fontWeight: 600,
                        flexShrink: 0
                    }}>+{value.length - 1}</span>
                </div>
            );
        }
        return (
            <div className="instance-person-cell" title={fullDisplayValue}>
                <span className={`instance-avatar avatar-${avatarColor}`} style={{width: 22, height: 22, fontSize: 10}}>{getAvatarText(avatarText)}</span>
                <span className="instance-person-text" style={{fontSize: 12}} title={fullDisplayValue}>{avatarText}</span>
            </div>
        );
    }

    if (columnType === 'status' && (isStatusField(field) || field.type === 'boolean')) {
        const isInvalid = isStatusField(field) && !value;
        const isOffline = isInvalid || displayValue === '—' || displayValue === '否';
        return (
            <span className={`instance-status-dot ${isOffline ? 'is-offline' : 'is-online'}`}>
                <span className="instance-status-dot-core"/>
                <span title={String(value ?? '')}
                      style={{whiteSpace: 'nowrap', ...(isInvalid ? {color: '#ef4444', fontWeight: 500} : {})}}>
                    {displayValue}
                </span>
            </span>
        );
    }

    if (columnType === 'badge' && displayValue && displayValue !== '—') {
        if (field.badge_style) {
            const badgeColor = normalizeBadgeColor(field.badge_color);
            const textColor = normalizeBadgeColor(field.badge_text_color || '#1f2937');
            return (
                <span
                    className="instance-cell-text"
                    title={fullDisplayValue}
                    style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        padding: '2px 10px',
                        borderRadius: 6,
                        fontSize: 12,
                        fontWeight: 500,
                        whiteSpace: 'nowrap',
                        maxWidth: '100%',
                        color: textColor,
                        background: badgeColor,
                        border: '1px solid ' + badgeColor,
                    }}
                >
                    {displayValue}
                </span>
            );
        }
        const badgeClass = getBadgeClassName(displayValue);
        return (
            <span className={`instance-table-badge ${badgeClass}`}>
                {displayValue}
            </span>
        );
    }

    if (field.type === 'ip' && displayValue && displayValue !== '—') {
        return <span title={displayValue}>{displayValue}</span>;
    }

    if (isExpandable && onExpandJson && value != null && value !== '' && !(Array.isArray(value) && value.length === 0)) {
        return (
            <span className="instance-cell-json">
                <span className="instance-json-truncated">{displayValue}</span>
                <button className="btn btn-link btn-xs" onClick={(e) => { e.stopPropagation(); onExpandJson(field, value); }}>展开</button>
            </span>
        );
    }

    if (displayValue === '—') {
        return <span className="instance-cell-text" style={{color: 'var(--text-3)'}}>—</span>;
    }

    return <span className="instance-cell-text" title={fullDisplayValue}>{displayValue}</span>;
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

function VcModelConfigModal({show, onClose, models, selectedModelIds, onSave}) {
    const [checkedIds, setCheckedIds] = useState([]);
    const [searchQuery, setSearchQuery] = useState('');

    useEffect(() => {
        if (show) {
            setCheckedIds((selectedModelIds || []).map(id => String(id)));
        }
    }, [selectedModelIds, show]);

    if (!show) return null;

    const filtered = (models || []).filter(m => {
        const q = searchQuery.toLowerCase().trim();
        if (!q) return true;
        if (q === '隐藏' || q === '隐藏模型') return Boolean(m.is_hidden);
        return (m.name || '').toLowerCase().includes(q) ||
            (m.model_id || String(m.id) || '').toLowerCase().includes(q) ||
            (m.category_l1 || '').toLowerCase().includes(q) ||
            (m.category || '').toLowerCase().includes(q) ||
            (m.category_l3 || '').toLowerCase().includes(q) ||
            (m.description || '').toLowerCase().includes(q);
    });

    const toggleCheck = (id) => {
        const strId = String(id);
        setCheckedIds(prev => {
            if (prev.includes(strId)) {
                return prev.filter(x => x !== strId);
            } else {
                return [...prev, strId];
            }
        });
    };

    const handleSelectAll = () => {
        const allFilteredIds = filtered.map(m => String(m.id));
        setCheckedIds(prev => {
            const set = new Set([...prev, ...allFilteredIds]);
            return Array.from(set);
        });
    };

    const handleDeselectAll = () => {
        if (searchQuery.trim()) {
            const filteredSet = new Set(filtered.map(m => String(m.id)));
            setCheckedIds(prev => prev.filter(id => !filteredSet.has(id)));
        } else {
            setCheckedIds([]);
        }
    };

    const handleSave = () => {
        onSave(checkedIds);
        onClose();
    };

    return (
        <Modal open={show} onClose={onClose} width={680} icon={<i className="bi bi-sliders"/>} title="配置显示模型">
            <div style={{display: 'flex', flexDirection: 'column', gap: 14}}>
                <div style={{fontSize: 13, color: 'var(--text-3)'}}>
                    从全部模型（包括常规模型和隐藏模型）中选择需要展示在「VC管理」中的模型。每个选中的模型都会作为一个独立 Tab 呈现数据。
                </div>
                <div style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                    <div className="hidden-modal-search-wrap" style={{flex: 1, margin: 0}}>
                        <i className="bi bi-search hidden-modal-search-icon" />
                        <input
                            type="text"
                            className="hidden-modal-search-input"
                            placeholder="搜索模型名称、ID 或分类..."
                            value={searchQuery}
                            onChange={(e) => setSearchQuery(e.target.value)}
                        />
                        {searchQuery && (
                            <i
                                className="bi bi-x-circle-fill hidden-modal-search-clear"
                                onClick={() => setSearchQuery('')}
                            />
                        )}
                    </div>
                    <button
                        type="button"
                        className="btn btn-default"
                        style={{fontSize: 12, padding: '4px 10px', height: 32}}
                        onClick={handleSelectAll}
                    >
                        全选
                    </button>
                    <button
                        type="button"
                        className="btn btn-default"
                        style={{fontSize: 12, padding: '4px 10px', height: 32}}
                        onClick={handleDeselectAll}
                    >
                        清空
                    </button>
                </div>
                <div style={{
                    maxHeight: 380,
                    overflowY: 'auto',
                    border: '1px solid var(--border-2)',
                    borderRadius: 8,
                    padding: '6px 0',
                    background: 'var(--surface)'
                }}>
                    {filtered.length === 0 ? (
                        <div style={{padding: 24, textAlign: 'center', color: 'var(--text-3)'}}>
                            没有匹配的模型
                        </div>
                    ) : (
                        filtered.map(m => {
                            const isChecked = checkedIds.includes(String(m.id));
                            return (
                                <div
                                    key={m.id}
                                    onClick={() => toggleCheck(m.id)}
                                    style={{
                                        display: 'flex',
                                        alignItems: 'center',
                                        justifyContent: 'space-between',
                                        padding: '10px 14px',
                                        cursor: 'pointer',
                                        borderBottom: '1px solid var(--border)',
                                        background: isChecked ? 'rgba(99, 102, 241, 0.08)' : 'transparent',
                                        transition: 'background 0.15s'
                                    }}
                                >
                                    <div style={{display: 'flex', alignItems: 'center', gap: 12}}>
                                        <input
                                            type="checkbox"
                                            checked={isChecked}
                                            onChange={(e) => {
                                                e.stopPropagation();
                                                toggleCheck(m.id);
                                            }}
                                            onClick={(e) => e.stopPropagation()}
                                            style={{cursor: 'pointer'}}
                                        />
                                        <div>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                <span style={{fontWeight: 600, fontSize: 14}}>{m.name}</span>
                                                <span style={{fontSize: 12, color: 'var(--text-3)', fontFamily: 'monospace'}}>
                                                    ({m.model_id || m.id})
                                                </span>
                                                {m.is_hidden && (
                                                    <span style={{
                                                        fontSize: 11,
                                                        color: '#ef4444',
                                                        border: '1px solid rgba(239, 68, 68, 0.45)',
                                                        borderRadius: 4,
                                                        padding: '1px 5px',
                                                        lineHeight: '14px',
                                                        fontWeight: 500
                                                    }}>隐藏模型</span>
                                                )}
                                            </div>
                                            <div style={{fontSize: 12, color: 'var(--text-3)', marginTop: 2}}>
                                                分类: {[m.category_l1, m.category, m.category_l3].filter(Boolean).join(' / ') || '默认分类'}
                                                {m.description ? ` · ${m.description}` : ''}
                                            </div>
                                        </div>
                                    </div>
                                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                        {(m.fields || []).length} 个字段
                                    </span>
                                </div>
                            );
                        })
                    )}
                </div>
                <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 4}}>
                    <span style={{fontSize: 13, color: 'var(--text-2)'}}>
                        已选 <strong>{checkedIds.length}</strong> 个模型
                    </span>
                    <div style={{display: 'flex', gap: 8}}>
                        <button className="btn btn-default" onClick={onClose}>取消</button>
                        <button className="btn btn-default" onClick={handleSave}>保存配置</button>
                    </div>
                </div>
            </div>
        </Modal>
    );
}

function VcInstanceDetailDrawer({show, onClose, model, item, instance, onEdit, models}) {
    const navigate = useNavigate();
    const {theme} = useTheme();
    const targetItem = item || instance;
    const allModels = models || [];

    const [relationOptionsMap, setRelationOptionsMap] = useState({});
    const [inverseRelations, setInverseRelations] = useState([]);
    const [relationLoading, setRelationLoading] = useState(false);
    const [inverseLoading, setInverseLoading] = useState(false);
    const [relationDetail, setRelationDetail] = useState(null);
    const [detailFieldAlerts, setDetailFieldAlerts] = useState([]);
    const [alertHistoryModal, setAlertHistoryModal] = useState({open: false, field: null, tasks: []});
    const [notificationConfigs, setNotificationConfigs] = useState([]);

    useEffect(() => {
        if (!show || !targetItem || !model) return;
        let ignore = false;

        setInverseLoading(true);
        api.getVcInverseRelations(targetItem.id).then((res) => {
            if (!ignore) {
                setInverseRelations(res?.relations || []);
                setInverseLoading(false);
            }
        }).catch(() => {
            if (!ignore) {
                setInverseRelations([]);
                setInverseLoading(false);
            }
        });

        api.getVcFieldAlerts(targetItem.id).then((res) => {
            if (!ignore) setDetailFieldAlerts(res.items || []);
        }).catch(() => {
            if (!ignore) setDetailFieldAlerts([]);
        });

        api.listNotificationConfigs().then((res) => {
            if (!ignore) setNotificationConfigs(Array.isArray(res) ? res : (res?.items || []));
        }).catch(() => {
            if (!ignore) setNotificationConfigs([]);
        });

        const relationFields = (model.fields || []).filter((f) => f && f.relation?.model_id);
        if (relationFields.length === 0) {
            setRelationOptionsMap({});
            setRelationLoading(false);
        } else {
            setRelationLoading(true);
            Promise.allSettled(relationFields.map(async (field) => {
                const response = await api.vcRelationOptions(field.relation.model_id, model?.id, field.name, targetItem.id || '');
                return [`${field.name}_${field.relation.model_id}`, response.options || []];
            })).then((results) => {
                if (ignore) return;
                const resolved = {};
                for (const r of results) {
                    if (r.status === 'fulfilled') resolved[r.value[0]] = r.value[1];
                }
                setRelationOptionsMap(resolved);
                setRelationLoading(false);
            });
        }

        return () => {
            ignore = true;
        };
    }, [show, targetItem, model]);

    useEffect(() => {
        if (!show) {
            setRelationDetail(null);
            setAlertHistoryModal({open: false, field: null, tasks: []});
            setDetailFieldAlerts([]);
        }
    }, [show, targetItem]);

    if (!show || !targetItem || !model) return null;

    const data = targetItem.data || {};
    const allFields = (model.fields || []).filter(f => f && f.name);
    const systemFieldNames = new Set(['status', 'createtime', 'create_time', 'creator', 'updated_at', 'created_at', 'maintainer']);
    const businessFields = allFields.filter(f => !systemFieldNames.has(f.name.toLowerCase()));
    const detailFields = businessFields.filter(f => f.type !== 'relation' || !f.relation?.auto_generated);

    const primaryField = businessFields.find(f => f.required && f.unique) || businessFields.find(f => f.unique) || businessFields.find(f => f.required) || businessFields[0];
    const primaryVal = primaryField ? getRelationDisplayValue(primaryField, getInstanceFieldValue(targetItem, primaryField), relationOptionsMap, targetItem) : null;

    const renderFieldValue = (field, srcInstance) => {
        const value = getInstanceFieldValue(srcInstance, field);
        const displayValue = getRelationDisplayValue(field, value, relationOptionsMap, srcInstance);
        const isJson = field.type === 'json' || field.type === 'struct' || field.type === 'array';
        const isEmpty = value === undefined || value === null || value === '' || (Array.isArray(value) && value.length === 0);

        if (field.type === 'boolean') {
            return (
                <span style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    padding: '2px 8px',
                    borderRadius: 4,
                    fontSize: 12,
                    background: value ? 'rgba(34,197,94,0.12)' : 'rgba(239,68,68,0.12)',
                    color: value ? '#22c55e' : '#ef4444',
                }}>{isStatusField(field) ? (value ? '有效' : '无效') : (value ? '是' : '否')}</span>
            );
        }

        if ((isJson || field.type === 'text') && !isEmpty) {
            return (
                <div style={{position: 'relative'}}>
                    {isJson ? (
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
                            maxHeight: 180,
                            overflowY: 'auto'
                        }}>{typeof value === 'string' ? value : JSON.stringify(value, null, 2)}</pre>
                    ) : (
                        <div style={{
                            fontSize: 12,
                            lineHeight: 1.5,
                            whiteSpace: 'pre-wrap',
                            wordBreak: 'break-all',
                            background: 'rgba(128,128,128,0.1)',
                            padding: '8px 10px',
                            borderRadius: 4,
                            maxHeight: 180,
                            overflowY: 'auto'
                        }}>{String(value)}</div>
                    )}
                    <button
                        id={`copy-btn-${field.name}`}
                        onClick={() => {
                            const text = typeof value === 'string' ? value : JSON.stringify(value, null, 2);
                            navigator.clipboard.writeText(text).then(() => {
                                const btn = document.getElementById(`copy-btn-${field.name}`);
                                if (btn) {
                                    btn.innerHTML = '<i class="bi bi-check"/> 已复制';
                                    setTimeout(() => {
                                        btn.innerHTML = '<i class="bi bi-clipboard"/> 复制';
                                    }, 1500);
                                }
                            });
                        }}
                        style={{
                            position: 'absolute',
                            top: 6,
                            right: 6,
                            padding: '4px 8px',
                            fontSize: 11,
                            background: 'rgba(255,255,255,0.1)',
                            border: '1px solid rgba(255,255,255,0.2)',
                            borderRadius: 4,
                            color: '#fff',
                            cursor: 'pointer',
                            display: 'flex',
                            alignItems: 'center',
                            gap: 4
                        }}
                    >
                        <i className="bi bi-clipboard"/> 复制
                    </button>
                </div>
            );
        }

        if (field.type === 'enum' && value && (field.enum_options || []).length > 0) {
            const opt = (field.enum_options || []).find((o) => normalizeEnumOption(o).value === String(value));
            const {color} = normalizeEnumOption(opt || value);
            return (
                <span style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 4,
                    padding: '1px 10px',
                    borderRadius: 999,
                    fontSize: 12,
                    fontWeight: 500,
                    background: color + '18',
                    color: color,
                    border: '1px solid ' + color + '30',
                }}>
                    <span style={{width: 8, height: 8, borderRadius: '50%', background: color, flexShrink: 0}}/>
                    {displayValue}
                </span>
            );
        }

        return <span>{displayValue}</span>;
    };

    const renderFieldCard = (field) => {
        const isJson = field.type === 'json' || field.type === 'struct' || field.type === 'array';
        const isWide = isJson;
        const fieldTasks = detailFieldAlerts.filter((t) => t.field_name === field.name);
        return (
            <div key={field.id || field.name} style={{
                gridColumn: isWide ? '1 / -1' : undefined,
                background: 'rgba(128,128,128,0.08)',
                borderRadius: 8,
                padding: '10px 14px',
            }}>
                {renderFieldHeaderView(field, theme, fieldTasks, (f, tasks) => setAlertHistoryModal({open: true, field: f, tasks}))}
                <div style={{fontSize: 13, color: 'var(--text-2)', wordBreak: 'break-all'}}>
                    {renderFieldValue(field, targetItem)}
                </div>
            </div>
        );
    };

    const relationFields = businessFields.filter(f => f.type === 'relation' && !f.relation?.auto_generated);
    const hasForwardRelations = relationFields.length > 0;
    const hasInverseRelations = inverseRelations.length > 0;

    return (
        <>
            <div className="inspect-drawer-overlay" onClick={onClose}>
                <div className="inspect-drawer" style={{width: 720}} onClick={(e) => e.stopPropagation()}>
                    <div className="inspect-drawer-header">
                        <h3>
                            <i className="bi bi-card-list" style={{marginRight: 8}}/>
                            {primaryVal ? String(primaryVal) : (targetItem.id || '实例详情')}
                        </h3>
                        <button className="inspect-drawer-close" onClick={onClose}>✕</button>
                    </div>

                    <div className="inspect-drawer-body" style={{padding: '0 24px 24px'}}>
                        <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '0 20px'}}>
                            <div style={{padding: '10px 0', borderBottom: '1px solid var(--border-2)'}}>
                                <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 3}}>ID</div>
                                <div style={{
                                    fontSize: 13,
                                    wordBreak: 'break-all',
                                    color: 'var(--text-2)'
                                }}>{targetItem.id}</div>
                            </div>
                            <div style={{padding: '10px 0', borderBottom: '1px solid var(--border-2)'}}>
                                <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 3}}>数据状态</div>
                                <div style={{fontSize: 13, color: 'var(--text-2)'}}>
                                    {data.status ? (
                                        <span style={{
                                            display: 'inline-flex',
                                            alignItems: 'center',
                                            padding: '2px 8px',
                                            borderRadius: 4,
                                            fontSize: 12,
                                            background: 'rgba(34,197,94,0.12)',
                                            color: '#22c55e'
                                        }}>有效</span>
                                    ) : (
                                        <span style={{
                                            display: 'inline-flex',
                                            alignItems: 'center',
                                            padding: '2px 8px',
                                            borderRadius: 4,
                                            fontSize: 12,
                                            background: 'rgba(239,68,68,0.12)',
                                            color: '#ef4444'
                                        }}>无效</span>
                                    )}
                                </div>
                            </div>
                            <div style={{padding: '10px 0', borderBottom: '1px solid var(--border-2)'}}>
                                <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 3}}>创建者</div>
                                <div style={{
                                    fontSize: 13,
                                    color: 'var(--text-2)'
                                }}>{targetItem.username || targetItem.creator || data.creator || '—'}</div>
                            </div>
                            {(targetItem.created_at || data.createTime || data.createtime || data.create_time) && (
                                <div style={{padding: '10px 0', borderBottom: '1px solid var(--border-2)'}}>
                                    <div style={{
                                        fontSize: 11,
                                        color: 'var(--text-3)',
                                        marginBottom: 3
                                    }}>创建时间</div>
                                    <div style={{
                                        fontSize: 13,
                                        color: 'var(--text-2)'
                                    }}>{formatDateTime(targetItem.created_at || data.createTime || data.createtime || data.create_time)}</div>
                                </div>
                            )}
                            {(targetItem.updated_at || data.updated_at || data.updatetime) && (
                                <div style={{padding: '10px 0', borderBottom: '1px solid var(--border-2)'}}>
                                    <div style={{
                                        fontSize: 11,
                                        color: 'var(--text-3)',
                                        marginBottom: 3
                                    }}>更新时间</div>
                                    <div style={{
                                        fontSize: 13,
                                        color: 'var(--text-2)'
                                    }}>{formatDateTime(targetItem.updated_at || data.updated_at || data.updatetime)}</div>
                                </div>
                            )}
                            <div style={{padding: '10px 0', borderBottom: '1px solid var(--border-2)'}}>
                                <div style={{
                                    fontSize: 11,
                                    color: 'var(--text-3)',
                                    marginBottom: 3
                                }}>维护人</div>
                                <div style={{
                                    fontSize: 13,
                                    color: 'var(--text-2)'
                                }}>{data.maintainer || '—'}</div>
                            </div>
                        </div>

                        <div style={{margin: '16px 0', borderTop: '1px solid var(--border-2)'}}/>

                        <div style={{
                            marginBottom: 10,
                            fontSize: 13,
                            fontWeight: 600,
                            color: 'var(--text)',
                            display: 'flex',
                            alignItems: 'center',
                            gap: 6
                        }}>
                            <i className="bi bi-card-list" style={{fontSize: 14}}/> 字段数据
                        </div>

                        <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10}}>
                            {detailFields.length === 0 ? (
                                <div style={{
                                    gridColumn: '1 / -1',
                                    padding: '24px 0',
                                    textAlign: 'center',
                                    color: 'var(--text-3)',
                                    fontSize: 13
                                }}>
                                    暂无业务字段
                                </div>
                            ) : (
                                detailFields.map((field) => renderFieldCard(field))
                            )}
                        </div>

                        {(hasForwardRelations || hasInverseRelations) && (
                            <div style={{marginTop: 0}}>
                                <div style={{margin: '16px 0', borderTop: '1px solid var(--border-2)'}}/>
                                <div style={{
                                    marginBottom: 10,
                                    fontSize: 13,
                                    fontWeight: 600,
                                    color: 'var(--text)',
                                    display: 'flex',
                                    alignItems: 'center',
                                    gap: 6
                                }}>
                                    <i className="bi bi-diagram-3" style={{fontSize: 14}}/> 关联关系
                                </div>
                                {hasForwardRelations && relationFields.length > 0 && (
                                    <div style={{marginBottom: 16}}>
                                        <div style={{
                                            fontSize: 12,
                                            color: 'var(--text-3)',
                                            marginBottom: 6
                                        }}>正向关联（本实例引用的关联数据）
                                        </div>
                                        {relationLoading ? (
                                            <div style={{fontSize: 12, color: 'var(--text-3)', padding: '8px 0'}}>正在加载关联数据...</div>
                                        ) : (
                                            <div style={{
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 8,
                                                overflow: 'hidden'
                                            }}>
                                                <div style={{maxHeight: 240, overflowY: 'auto'}}>
                                                    <table style={{
                                                        width: '100%',
                                                        borderCollapse: 'collapse',
                                                        fontSize: 12
                                                    }}>
                                                        <thead style={{
                                                            position: 'sticky',
                                                            top: 0,
                                                            zIndex: 1
                                                        }}>
                                                        <tr style={{background: 'rgba(128,128,128,0.08)'}}>
                                                            <th style={{
                                                                padding: '8px 12px',
                                                                textAlign: 'left',
                                                                fontWeight: 600,
                                                                color: 'var(--text)',
                                                                borderBottom: '1px solid var(--border-2)'
                                                            }}>字段
                                                            </th>
                                                            <th style={{
                                                                padding: '8px 12px',
                                                                textAlign: 'left',
                                                                fontWeight: 600,
                                                                color: 'var(--text)',
                                                                borderBottom: '1px solid var(--border-2)'
                                                            }}>关系类型
                                                            </th>
                                                            <th style={{
                                                                padding: '8px 12px',
                                                                textAlign: 'left',
                                                                fontWeight: 600,
                                                                color: 'var(--text)',
                                                                borderBottom: '1px solid var(--border-2)'
                                                            }}>关联数据
                                                            </th>
                                                        </tr>
                                                        </thead>
                                                        <tbody>
                                                        {relationFields.map((field) => {
                                                            const value = getInstanceFieldValue(targetItem, field);
                                                            const displayValue = getRelationDisplayValue(field, value, relationOptionsMap, targetItem);
                                                            const relType = field.relation?.relation_type === 'oneToMany' || field.relation?.relation_type === 'one_to_many' ? '一对多'
                                                                : field.relation?.relation_type === 'manyToOne' || field.relation?.relation_type === 'many_to_one' ? '多对一'
                                                                    : field.relation?.relation_type === 'manyToMany' || field.relation?.relation_type === 'many_to_many' ? '多对多'
                                                                        : '一对一';
                                                            return (
                                                                <tr key={field.id || field.name}>
                                                                    <td style={{
                                                                        padding: '8px 12px',
                                                                        borderBottom: '1px solid var(--border-2)',
                                                                        color: 'var(--text-2)'
                                                                    }}>
                                                                        <span
                                                                            style={{fontWeight: 500}}>{field.label || field.name}</span>
                                                                        <code style={{
                                                                            fontSize: 10,
                                                                            color: 'var(--text-3)',
                                                                            marginLeft: 4,
                                                                            padding: '1px 3px',
                                                                            borderRadius: 3,
                                                                            border: '1px solid var(--border-2)'
                                                                        }}>{field.name}</code>
                                                                    </td>
                                                                    <td style={{
                                                                        padding: '8px 12px',
                                                                        borderBottom: '1px solid var(--border-2)'
                                                                    }}>
                                                                        <span style={{
                                                                            fontSize: 10,
                                                                            color: 'var(--accent)',
                                                                            padding: '1px 6px',
                                                                            borderRadius: 3,
                                                                            background: 'rgba(99,102,241,0.1)'
                                                                        }}>{relType}</span>
                                                                    </td>
                                                                    <td style={{
                                                                        padding: '8px 12px',
                                                                        borderBottom: '1px solid var(--border-2)',
                                                                        color: 'var(--text-2)',
                                                                        maxWidth: 300
                                                                    }}>
                                                                        {displayValue === '—' ? (
                                                                            <span
                                                                                style={{color: 'var(--text-3)'}}>未关联</span>
                                                                        ) : field.relation?.model_id ? (() => {
                                                                            const ids = Array.isArray(value) ? value : (value ? [value] : []);
                                                                            const opts = relationOptionsMap[`${field.name}_${field.relation.model_id}`] || relationOptionsMap[field.relation.model_id] || [];
                                                                            const optionLabels = ids.map((id) => {
                                                                                const opt = opts.find((o) => o.value === id);
                                                                                return {
                                                                                    id,
                                                                                    label: opt ? getRelationOptionLabel(field, opt) : id,
                                                                                    data: opt?.data || {}
                                                                                };
                                                                            });
                                                                            if (optionLabels.length === 0) {
                                                                                return <span>{displayValue}</span>;
                                                                            }
                                                                            const first = optionLabels[0];
                                                                            const avatarColor = getAvatarColor(first.label);
                                                                            const targetModel = allModels.find((m) => String(m.id) === String(field.relation?.model_id)) || null;
                                                                            const openRelation = (e) => {
                                                                                e.stopPropagation();
                                                                                setRelationDetail({
                                                                                    instance: null,
                                                                                    targetModel,
                                                                                    fieldName: field.label || field.name,
                                                                                    optionLabels
                                                                                });
                                                                            };
                                                                            if (optionLabels.length === 1) {
                                                                                return (
                                                                                    <div
                                                                                        className="instance-person-cell"
                                                                                        style={{cursor: 'pointer'}}
                                                                                        onClick={openRelation}>
                                                                                        <span
                                                                                            className={`instance-avatar avatar-${avatarColor}`}
                                                                                            style={{
                                                                                                width: 22,
                                                                                                height: 22,
                                                                                                fontSize: 10
                                                                                            }}>{getAvatarText(first.label)}</span>
                                                                                        <span style={{
                                                                                            fontSize: 12,
                                                                                            color: 'var(--accent)'
                                                                                        }}>{first.label}</span>
                                                                                    </div>
                                                                                );
                                                                            }
                                                                            return (
                                                                                <div
                                                                                    className="instance-person-cell"
                                                                                    style={{
                                                                                        cursor: 'pointer',
                                                                                        display: 'inline-flex',
                                                                                        alignItems: 'center',
                                                                                        gap: 4
                                                                                    }} onClick={openRelation}>
                                                                                    <span
                                                                                        className={`instance-avatar avatar-${avatarColor}`}
                                                                                        style={{
                                                                                            width: 22,
                                                                                            height: 22,
                                                                                            fontSize: 10
                                                                                        }}>{getAvatarText(first.label)}</span>
                                                                                    <span style={{
                                                                                        fontSize: 12,
                                                                                        color: 'var(--accent)'
                                                                                    }}>{first.label}</span>
                                                                                    <span style={{
                                                                                        fontSize: 10,
                                                                                        color: '#fff',
                                                                                        background: 'var(--accent)',
                                                                                        borderRadius: 999,
                                                                                        padding: '1px 6px',
                                                                                        fontWeight: 600
                                                                                    }}>+{optionLabels.length - 1}</span>
                                                                                </div>
                                                                            );
                                                                        })() : displayValue}
                                                                    </td>
                                                                </tr>
                                                            );
                                                        })}
                                                        </tbody>
                                                    </table>
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                )}
                                {hasInverseRelations && (
                                    <div>
                                        <div style={{
                                            fontSize: 12,
                                            color: 'var(--text-3)',
                                            marginBottom: 6
                                        }}>反向关联（其他模型引用本实例的数据）
                                        </div>
                                        {inverseLoading ? (
                                            <div style={{fontSize: 12, color: 'var(--text-3)', padding: '8px 0'}}>正在加载关联数据...</div>
                                        ) : (
                                            <div style={{
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 8,
                                                overflow: 'hidden'
                                            }}>
                                                <div style={{maxHeight: 240, overflowY: 'auto'}}>
                                                    <table style={{
                                                        width: '100%',
                                                        borderCollapse: 'collapse',
                                                        fontSize: 12
                                                    }}>
                                                        <thead style={{
                                                            position: 'sticky',
                                                            top: 0,
                                                            zIndex: 1
                                                        }}>
                                                        <tr style={{background: 'rgba(128,128,128,0.08)'}}>
                                                            <th style={{
                                                                padding: '8px 12px',
                                                                textAlign: 'left',
                                                                fontWeight: 600,
                                                                color: 'var(--text)',
                                                                borderBottom: '1px solid var(--border-2)'
                                                            }}>来源模型
                                                            </th>
                                                            <th style={{
                                                                padding: '8px 12px',
                                                                textAlign: 'left',
                                                                fontWeight: 600,
                                                                color: 'var(--text)',
                                                                borderBottom: '1px solid var(--border-2)'
                                                            }}>关联字段
                                                            </th>
                                                            <th style={{
                                                                padding: '8px 12px',
                                                                textAlign: 'left',
                                                                fontWeight: 600,
                                                                color: 'var(--text)',
                                                                borderBottom: '1px solid var(--border-2)'
                                                            }}>关联实例
                                                            </th>
                                                        </tr>
                                                        </thead>
                                                        <tbody>
                                                        {inverseRelations.map((rel, idx) => (
                                                            <tr key={idx}>
                                                                <td style={{
                                                                    padding: '8px 12px',
                                                                    borderBottom: '1px solid var(--border-2)',
                                                                    color: 'var(--text-2)'
                                                                }}>
                                                                    {rel.source_model_id ? (
                                                                        <span
                                                                            style={{
                                                                                color: 'var(--accent)',
                                                                                cursor: 'pointer',
                                                                                fontWeight: 500
                                                                            }}
                                                                            onClick={() => {
                                                                                onClose();
                                                                                navigate(`/model-instances?modelDefinitionId=${rel.source_model_id}`);
                                                                            }}
                                                                        >
                                                                        {rel.source_model_name}
                                                                    </span>
                                                                    ) : (
                                                                        <span
                                                                            style={{fontWeight: 500}}>{rel.source_model_name}</span>
                                                                    )}
                                                                </td>
                                                                <td style={{
                                                                    padding: '8px 12px',
                                                                    borderBottom: '1px solid var(--border-2)',
                                                                    color: 'var(--text-2)'
                                                                }}>
                                                                    {rel.source_field_label || rel.source_field_name}
                                                                </td>
                                                                <td style={{
                                                                    padding: '8px 12px',
                                                                    borderBottom: '1px solid var(--border-2)',
                                                                    color: 'var(--text-2)',
                                                                    maxWidth: 300,
                                                                    overflow: 'hidden',
                                                                    textOverflow: 'ellipsis',
                                                                    whiteSpace: 'nowrap'
                                                                }}
                                                                    title={rel.source_instance_label || ''}>
                                                                    {rel.source_instance_id ? (
                                                                        <span
                                                                            style={{
                                                                                color: 'var(--accent)',
                                                                                cursor: 'pointer'
                                                                            }}
                                                                            onClick={() => {
                                                                                onClose();
                                                                                navigate(`/model-instances?modelDefinitionId=${rel.source_model_id}`);
                                                                            }}
                                                                        >
                                                                        {rel.source_instance_label || '—'}
                                                                    </span>
                                                                    ) : (
                                                                        rel.source_instance_label || '—'
                                                                    )}
                                                                </td>
                                                            </tr>
                                                        ))}
                                                        </tbody>
                                                    </table>
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                )}
                            </div>
                        )}
                    </div>
                </div>
            </div>

            <VcRelationDetailDrawer relationDetail={relationDetail} setRelationDetail={setRelationDetail} relationOptionsMap={relationOptionsMap} />

            <Modal
                open={alertHistoryModal.open}
                onClose={() => setAlertHistoryModal({open: false, field: null, tasks: []})}
                title={`告警执行历史 - ${alertHistoryModal.field?.label || alertHistoryModal.field?.name || ''}`}
                size="large"
                footer={
                    <button
                        type="button"
                        className="btn btn-default"
                        onClick={() => setAlertHistoryModal({open: false, field: null, tasks: []})}
                    >
                        关闭
                    </button>
                }
            >
                {(!alertHistoryModal.tasks || alertHistoryModal.tasks.length === 0) ? (
                    <div style={{padding: '36px 0', textAlign: 'center', color: 'var(--text-3)'}}>
                        <i className="bi bi-bell-slash"
                           style={{fontSize: 32, display: 'block', marginBottom: 8, opacity: 0.5}}></i>
                        暂无该字段的告警执行记录
                    </div>
                ) : (
                    <div style={{
                        maxHeight: '60vh',
                        overflowY: 'auto',
                        display: 'flex',
                        flexDirection: 'column',
                        gap: 12,
                        paddingRight: 4
                    }}>
                        {alertHistoryModal.tasks.map((task) => {
                            const statusConfig = {
                                sent: {
                                    label: '已发送',
                                    bg: 'rgba(34, 197, 94, 0.12)',
                                    color: '#22c55e',
                                    icon: 'bi-check-circle-fill'
                                },
                                failed: {
                                    label: '发送失败',
                                    bg: 'rgba(239, 68, 68, 0.12)',
                                    color: '#ef4444',
                                    icon: 'bi-x-circle-fill'
                                },
                                pending: {
                                    label: '等待触发',
                                    bg: 'rgba(59, 130, 246, 0.12)',
                                    color: '#3b82f6',
                                    icon: 'bi-clock-history'
                                },
                            }[task.status] || {
                                label: task.status || '未知',
                                bg: 'rgba(128, 128, 128, 0.12)',
                                color: 'var(--text-3)',
                                icon: 'bi-info-circle'
                            };

                            let notifyNames = [];
                            if (task.notify_config_ids && Array.isArray(task.notify_config_ids)) {
                                const flattened = [
                                    {
                                        id: 'internal_message',
                                        name: '站内信（广播通知）',
                                    }
                                ];
                                (notificationConfigs || []).forEach((c) => {
                                    const hasItems = c?.config?.items && Array.isArray(c.config.items) && c.config.items.length > 0;
                                    if (hasItems) {
                                        c.config.items.forEach((item) => {
                                            flattened.push({
                                                id: `${c.config_type}:${item.id}`,
                                                legacyId: c.id,
                                                name: item.name || c.name || c.config_type,
                                            });
                                        });
                                    } else {
                                        flattened.push({
                                            id: c.id,
                                            legacyId: c.id,
                                            name: c.name || c.config_type,
                                        });
                                    }
                                });
                                notifyNames = task.notify_config_ids.map((cid) => {
                                    const found = flattened.find((f) => f.id === cid || f.legacyId === cid)
                                        || flattened.find((f) => f.id === `internal_message:${cid}` || f.id === `internal-message:${cid}`);
                                    return found ? found.name : cid;
                                });
                            }

                            return (
                                <div
                                    key={task.id}
                                    style={{
                                        border: '1px solid var(--border-2)',
                                        borderRadius: 8,
                                        background: 'var(--surface-2, rgba(128,128,128,0.04))',
                                        padding: '12px 14px',
                                        fontSize: 13,
                                        display: 'flex',
                                        flexDirection: 'column',
                                        gap: 8,
                                    }}
                                >
                                    <div style={{
                                        display: 'flex',
                                        alignItems: 'center',
                                        justifyContent: 'space-between',
                                        flexWrap: 'wrap',
                                        gap: 6
                                    }}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                        <span
                                            style={{
                                                display: 'inline-flex',
                                                alignItems: 'center',
                                                gap: 4,
                                                padding: '2px 8px',
                                                borderRadius: 12,
                                                fontSize: 12,
                                                fontWeight: 500,
                                                background: statusConfig.bg,
                                                color: statusConfig.color,
                                            }}
                                        >
                                            <i className={`bi ${statusConfig.icon}`}></i>
                                            {statusConfig.label}
                                        </span>
                                            {task.alert_time && (
                                                <span style={{color: 'var(--text-2)', fontSize: 12}}>
                                                计划触发时间：<strong>{task.alert_time}</strong>
                                            </span>
                                            )}
                                        </div>
                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>
                                        创建于：{task.created_at || '—'}
                                    </span>
                                    </div>

                                    <div style={{
                                        display: 'grid',
                                        gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))',
                                        gap: 8,
                                        fontSize: 12,
                                        background: 'var(--surface-1)',
                                        padding: '8px 10px',
                                        borderRadius: 6,
                                        border: '1px solid var(--border)'
                                    }}>
                                        <div>
                                            <span style={{color: 'var(--text-3)'}}>字段值：</span>
                                            <span style={{color: 'var(--text)'}}>{task.field_value || '—'}</span>
                                        </div>
                                        <div>
                                            <span style={{color: 'var(--text-3)'}}>重试次数：</span>
                                            <span style={{color: 'var(--text)'}}>{task.attempts ?? 0} 次</span>
                                        </div>
                                        {notifyNames.length > 0 && (
                                            <div style={{
                                                gridColumn: '1 / -1',
                                                display: 'flex',
                                                alignItems: 'center',
                                                gap: 4,
                                                flexWrap: 'wrap'
                                            }}>
                                                <span style={{color: 'var(--text-3)'}}>通知方式：</span>
                                                {notifyNames.map((n, i) => (
                                                    <span key={i} style={{
                                                        padding: '1px 6px',
                                                        borderRadius: 4,
                                                        background: 'var(--accent-bg, rgba(79,124,255,0.1))',
                                                        color: 'var(--accent, #4f7cff)',
                                                        fontSize: 11
                                                    }}>
                                                    {n}
                                                </span>
                                                ))}
                                            </div>
                                        )}
                                    </div>

                                    {task.last_error && (
                                        <div
                                            style={{
                                                fontSize: 12,
                                                color: '#ef4444',
                                                background: 'rgba(239, 68, 68, 0.08)',
                                                padding: '8px 10px',
                                                borderRadius: 6,
                                                border: '1px solid rgba(239, 68, 68, 0.2)',
                                                wordBreak: 'break-all',
                                            }}
                                        >
                                            <i className="bi bi-exclamation-octagon-fill" style={{marginRight: 6}}></i>
                                            <strong>失败原因：</strong>{task.last_error}
                                        </div>
                                    )}
                                </div>
                            );
                        })}
                    </div>
                )}
            </Modal>
        </>
    );
}

function VcRelationDetailDrawer({relationDetail, setRelationDetail, relationOptionsMap}) {
    const navigate = useNavigate();
    const {theme} = useTheme();
    const relOptions = relationOptionsMap || {};
    if (!relationDetail) return null;
    return (
                <div className="inspect-drawer-overlay" onClick={() => setRelationDetail(null)}>
                    <div className="inspect-drawer" style={{width: 720}}
                         onClick={(e) => e.stopPropagation()}>
                        <div className="inspect-drawer-header">
                            <h3>
                                <i className="bi bi-link-45deg"/>
                                {relationDetail.instance ? ` ${relationDetail.fieldName} — 关联实例详情` : ` ${relationDetail.fieldName} — 关联列表（${relationDetail.optionLabels?.length || 0} 项）`}
                                {relationDetail.instance && relationDetail.targetModel?.id && (
                                    <button style={{
                                        marginLeft: 8,
                                        display: 'inline-flex',
                                        alignItems: 'center',
                                        gap: 3,
                                        padding: '2px 8px',
                                        borderRadius: 5,
                                        border: '1px solid var(--border-2)',
                                        background: 'var(--bg-1)',
                                        color: 'var(--accent)',
                                        fontSize: 11,
                                        cursor: 'pointer',
                                        fontWeight: 500
                                    }} onClick={() => {
                                        setRelationDetail(null);
                                        navigate(`/model-instances?modelDefinitionId=${relationDetail.targetModel.id}`);
                                    }}>
                                        <i className="bi bi-box-arrow-up-right"
                                           style={{fontSize: 10}}/> 跳转模型
                                    </button>
                                )}
                            </h3>
                            <button className="inspect-drawer-close"
                                    onClick={() => setRelationDetail(null)}>✕
                            </button>
                        </div>
                        <div className="inspect-drawer-body" style={{padding: '0 24px 24px'}}>
                            {relationDetail.instance ? (
                                <div>
                                    {relationDetail.optionLabels && (
                                        <div style={{marginBottom: 12}}>
                                            <button style={{
                                                display: 'inline-flex',
                                                alignItems: 'center',
                                                gap: 4,
                                                padding: '4px 10px',
                                                borderRadius: 6,
                                                border: '1px solid var(--border-2)',
                                                background: 'var(--bg-1)',
                                                color: 'var(--text)',
                                                fontSize: 12,
                                                cursor: 'pointer'
                                            }}
                                                    onClick={() => setRelationDetail({
                                                        instance: null,
                                                        targetModel: relationDetail.targetModel,
                                                        fieldName: relationDetail.fieldName,
                                                        optionLabels: relationDetail.optionLabels
                                                    })}>
                                                <i className="bi bi-arrow-left"
                                                   style={{fontSize: 11}}/> 返回列表
                                            </button>
                                        </div>
                                    )}
                                    <div style={{
                                        display: 'grid',
                                        gridTemplateColumns: '1fr 1fr',
                                        gap: '0 20px'
                                    }}>
                                        <div style={{
                                            padding: '10px 0',
                                            borderBottom: '1px solid var(--border-2)'
                                        }}>
                                            <div style={{
                                                fontSize: 11,
                                                color: 'var(--text-3)',
                                                marginBottom: 3
                                            }}>关联的模型名称(模型ID)
                                            </div>
                                            <div style={{
                                                fontSize: 13,
                                                wordBreak: 'break-all',
                                                color: 'var(--text-2)'
                                            }}>{relationDetail.targetModel?.name || '—'}({relationDetail.targetModel?.model_id || relationDetail.targetModel?.id || '—'})
                                            </div>
                                        </div>
                                        <div style={{
                                            padding: '10px 0',
                                            borderBottom: '1px solid var(--border-2)'
                                        }}>
                                            <div style={{
                                                fontSize: 11,
                                                color: 'var(--text-3)',
                                                marginBottom: 3
                                            }}>ID
                                            </div>
                                            <div style={{
                                                fontSize: 13,
                                                wordBreak: 'break-all',
                                                color: 'var(--text-2)'
                                            }}>{relationDetail.instance.id}</div>
                                        </div>
                                        <div style={{
                                            padding: '10px 0',
                                            borderBottom: '1px solid var(--border-2)'
                                        }}>
                                            <div style={{
                                                fontSize: 11,
                                                color: 'var(--text-3)',
                                                marginBottom: 3
                                            }}>数据状态
                                            </div>
                                            <div style={{fontSize: 13, color: 'var(--text-2)'}}>
                                                {relationDetail.instance.data?.status ? (
                                                    <span style={{
                                                        display: 'inline-flex',
                                                        alignItems: 'center',
                                                        padding: '2px 8px',
                                                        borderRadius: 4,
                                                        fontSize: 12,
                                                        background: 'rgba(34,197,94,0.12)',
                                                        color: '#22c55e'
                                                    }}>有效</span>
                                                ) : (
                                                    <span style={{
                                                        display: 'inline-flex',
                                                        alignItems: 'center',
                                                        padding: '2px 8px',
                                                        borderRadius: 4,
                                                        fontSize: 12,
                                                        background: 'rgba(239,68,68,0.12)',
                                                        color: '#ef4444'
                                                    }}>无效</span>
                                                )}
                                            </div>
                                        </div>
                                        <div style={{
                                            padding: '10px 0',
                                            borderBottom: '1px solid var(--border-2)'
                                        }}>
                                            <div style={{
                                                fontSize: 11,
                                                color: 'var(--text-3)',
                                                marginBottom: 3
                                            }}>创建者
                                            </div>
                                            <div style={{
                                                fontSize: 13,
                                                color: 'var(--text-2)'
                                            }}>{relationDetail.instance.username || '—'}</div>
                                        </div>
                                        {relationDetail.instance.created_at && (
                                            <div style={{
                                                padding: '10px 0',
                                                borderBottom: '1px solid var(--border-2)'
                                            }}>
                                                <div style={{
                                                    fontSize: 11,
                                                    color: 'var(--text-3)',
                                                    marginBottom: 3
                                                }}>创建时间
                                                </div>
                                                <div style={{
                                                    fontSize: 13,
                                                    color: 'var(--text-2)'
                                                }}>{formatDateTime(relationDetail.instance.created_at)}</div>
                                            </div>
                                        )}
                                        {relationDetail.instance.updated_at && (
                                            <div style={{
                                                padding: '10px 0',
                                                borderBottom: '1px solid var(--border-2)'
                                            }}>
                                                <div style={{
                                                    fontSize: 11,
                                                    color: 'var(--text-3)',
                                                    marginBottom: 3
                                                }}>更新时间
                                                </div>
                                                <div style={{
                                                    fontSize: 13,
                                                    color: 'var(--text-2)'
                                                }}>{formatDateTime(relationDetail.instance.updated_at)}</div>
                                            </div>
                                        )}
                                    </div>
                                    <div
                                        style={{margin: '16px 0', borderTop: '1px solid var(--border-2)'}}/>
                                    <div style={{
                                        marginBottom: 10,
                                        fontSize: 13,
                                        fontWeight: 600,
                                        color: 'var(--text)',
                                        display: 'flex',
                                        alignItems: 'center',
                                        gap: 6
                                    }}>
                                        <i className="bi bi-card-list" style={{fontSize: 14}}/> 字段数据
                                    </div>
                                    <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10}}>
                                        {(relationDetail.targetModel?.fields || []).filter(f => !['status', 'createTime', 'creator', 'updated_at'].includes(f.name) && (f.type !== 'relation' || !f.relation?.auto_generated)).map((field) => {
                                            const value = getInstanceFieldValue(relationDetail.instance, field);
                                            const displayValue = getRelationDisplayValue(field, value, relOptions, relationDetail.instance);
                                            const isJson = field.type === 'json' || field.type === 'struct' || field.type === 'array';
                                            const isBoolean = field.type === 'boolean';
                                            const isWide = isJson;
                                            return (
                                                <div key={field.id || field.name} style={{
                                                    gridColumn: isWide ? '1 / -1' : undefined,
                                                    background: 'rgba(128,128,128,0.08)',
                                                    borderRadius: 8,
                                                    padding: '10px 14px',
                                                }}>
{renderFieldHeaderView(field, theme)}
                                                    <div style={{
                                                        fontSize: 13,
                                                        color: 'var(--text-2)',
                                                        wordBreak: 'break-all'
                                                    }}>
                                                        {isBoolean ? (
                                                            <span style={{
                                                                display: 'inline-flex',
                                                                alignItems: 'center',
                                                                padding: '2px 8px',
                                                                borderRadius: 4,
                                                                fontSize: 12,
                                                                background: value ? 'rgba(34,197,94,0.12)' : 'rgba(239,68,68,0.12)',
                                                                color: value ? '#22c55e' : '#ef4444',
                                                            }}>{value ? '有效' : '无效'}</span>
                                                        ) : isJson ? (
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
                                                                maxHeight: 180,
                                                                overflowY: 'auto'
                                                            }}>{typeof value === 'string' ? value : JSON.stringify(value, null, 2)}</pre>
                                                        ) : (
                                                            displayValue ||
                                                            <span style={{color: 'var(--text-3)'}}>—</span>
                                                        )}
                                                    </div>
                                                </div>
                                            );
                                        })}
                                    </div>
                                </div>
                            ) : relationDetail.optionLabels ? (
                                <div>
                                    {(() => {
                                        const targetFields = relationDetail.targetModel?.fields || [];
                                        const keyFields = targetFields.filter(f => f.type !== 'relation' && !['status', 'createTime', 'creator', 'updated_at'].includes(f.name) && (f.required || f.unique || f.name === 'name' || f.name === 'label' || f.name === 'display_name')).slice(0, 4);
                                        return relationDetail.optionLabels.map((item, idx) => {
                                            const c = getAvatarColor(`${relationDetail.fieldName}-${item.label}-${item.id}`);
                                            return (
                                                <div key={item.id || idx}
                                                     style={{
                                                         display: 'flex',
                                                         alignItems: 'center',
                                                         gap: 10,
                                                         padding: '10px 12px',
                                                         borderRadius: 8,
                                                         cursor: 'pointer',
                                                         border: '1px solid var(--border-2)',
                                                         marginBottom: 8,
                                                         transition: 'background 0.15s'
                                                     }}
                                                     onMouseEnter={(e) => e.currentTarget.style.background = 'rgba(128,128,128,0.06)'}
                                                     onMouseLeave={(e) => e.currentTarget.style.background = ''}
                                                     onClick={async () => {
                                                         try {
                                                             const inst = await api.getVcInstance(item.id);
                                                             setRelationDetail({
                                                                 instance: inst,
                                                                 targetModel: relationDetail.targetModel,
                                                                 fieldName: relationDetail.fieldName,
                                                                 optionLabels: relationDetail.optionLabels
                                                             });
                                                         } catch (e) {
                                                             alert('加载实例失败: ' + (e.message || e));
                                                         }
                                                     }}>
                                                    <span className={`instance-avatar avatar-${c}`} style={{
                                                        width: 30,
                                                        height: 30,
                                                        fontSize: 12
                                                    }}>{getAvatarText(item.label)}</span>
                                                    <div style={{flex: 1, minWidth: 0}}>
                                                        <div style={{
                                                            fontSize: 13,
                                                            fontWeight: 500,
                                                            color: 'var(--text)',
                                                            overflow: 'hidden',
                                                            textOverflow: 'ellipsis',
                                                            whiteSpace: 'nowrap'
                                                        }} title={item.label}>{item.label}</div>
                                                        <div style={{
                                                            fontSize: 11,
                                                            color: 'var(--text-3)',
                                                            display: 'flex',
                                                            gap: 8,
                                                            flexWrap: 'wrap',
                                                            marginTop: 2
                                                        }}>
                                                            {keyFields.map(f => {
                                                                const v = item.data?.[f.name];
                                                                if (v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0)) return null;
                                                                const text = Array.isArray(v) ? v.join('、') : String(v);
                                                                return (
                                                                    <span key={f.name} style={{
                                                                        display: 'inline-flex',
                                                                        alignItems: 'center',
                                                                        gap: 2
                                                                    }}>
                                                                            <span
                                                                                style={{color: 'var(--text-4)'}}>{f.label || f.name}:</span>
                                                                            <span
                                                                                style={{color: 'var(--text-2)'}}>{text.length > 30 ? text.slice(0, 30) + '…' : text}</span>
                                                                    </span>
                                                                );
                                                            })}
                                                        </div>
                                                    </div>
                                                    <i className="bi bi-chevron-right"
                                                       style={{color: 'var(--text-3)', fontSize: 12}}/>
                                                </div>
                                            );
                                        });
                                    })()}
                                </div>
                            ) : null}
                        </div>
                    </div>
                </div>
    );
}

function DateTimePicker({type = 'date', value, onChange, disabled, placeholder}) {
    const isDateTime = type === 'datetime';
    const [open, setOpen] = useState(false);
    const [view, setView] = useState({year: 2026, month: 1});
    const [sel, setSel] = useState(null);
    const ref = useRef(null);

    useEffect(() => {
        if (!open) return;
        const now = new Date();
        const parsed = parseDateTimeValue(value);
        setSel(parsed ? {...parsed} : null);
        setView({year: parsed ? parsed.year : now.getFullYear(), month: parsed ? parsed.month : now.getMonth() + 1});
        const handleClickOutside = (e) => {
            if (ref.current && !ref.current.contains(e.target)) setOpen(false);
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, [open]);

    if (disabled) {
        return (
            <div className="relation-dropdown-wrap">
                <div className="relation-dropdown-trigger is-disabled">
                    <span
                        className={`relation-dropdown-trigger-text${value ? '' : ' is-placeholder'}`}>{value || placeholder}</span>
                </div>
            </div>
        );
    }

    const parsedValue = parseDateTimeValue(value);
    const displayText = parsedValue ? buildDateTimeValue(parsedValue, isDateTime) : '';

    const commit = (next) => {
        setSel(next);
        onChange(buildDateTimeValue(next, isDateTime));
    };

    const pickDay = (year, month, day) => {
        const base = sel || {hour: 0, minute: 0, second: 0};
        const next = {...base, year, month, day};
        commit(next);
        if (!isDateTime) setOpen(false);
    };

    const cells = [];
    const firstDay = new Date(view.year, view.month - 1, 1).getDay();
    const daysInMonth = new Date(view.year, view.month, 0).getDate();
    const daysInPrev = new Date(view.year, view.month - 1, 0).getDate();
    for (let i = firstDay - 1; i >= 0; i--) cells.push({day: daysInPrev - i, out: true});
    for (let d = 1; d <= daysInMonth; d++) cells.push({day: d, out: false});
    while (cells.length % 7 !== 0) cells.push({
        day: cells.length % 7 === 0 ? 0 : cells.length - daysInMonth - firstDay + 1,
        out: true
    });
    while (cells.length < 42) cells.push({day: cells.length - daysInMonth - firstDay + 1, out: true});

    const today = new Date();
    const shiftMonth = (delta) => {
        let m = view.month + delta, y = view.year;
        if (m < 1) {
            m = 12;
            y--;
        }
        if (m > 12) {
            m = 1;
            y++;
        }
        setView({year: y, month: m});
    };

    return (
        <div className="relation-dropdown-wrap" ref={ref}>
            <div
                className={`relation-dropdown-trigger${open ? ' is-open' : ''}`}
                onClick={() => setOpen((prev) => !prev)}
            >
                <span
                    className={`relation-dropdown-trigger-text${displayText ? '' : ' is-placeholder'}`}>{displayText || placeholder}</span>
                <span className="relation-dropdown-arrow">{open ? '▲' : '▼'}</span>
            </div>
            {open && (
                <div className="relation-dropdown-panel dt-picker-panel">
                    <div className="dt-picker-header">
                        <span className="dt-picker-nav" onClick={() => shiftMonth(-1)}>‹</span>
                        <span className="dt-picker-title">{view.year} 年 {view.month} 月</span>
                        <span className="dt-picker-nav" onClick={() => shiftMonth(1)}>›</span>
                    </div>
                    <div className="dt-picker-week">
                        {['日', '一', '二', '三', '四', '五', '六'].map((w) => <span key={w}>{w}</span>)}
                    </div>
                    <div className="dt-picker-grid">
                        {cells.map((cell, idx) => {
                            const isSelected = sel && !cell.out && sel.year === view.year && sel.month === view.month && sel.day === cell.day;
                            const isToday = !cell.out && today.getFullYear() === view.year && today.getMonth() + 1 === view.month && today.getDate() === cell.day;
                            return (
                                <span
                                    key={idx}
                                    className={`dt-cell${cell.out ? ' is-out' : ''}${isSelected ? ' is-selected' : ''}${isToday ? ' is-today' : ''}`}
                                    onClick={() => {
                                        if (!cell.out) pickDay(view.year, view.month, cell.day);
                                    }}
                                >
                                    {cell.day}
                                </span>
                            );
                        })}
                    </div>
                    {isDateTime && (
                        <div className="dt-picker-time">
                            <select
                                value={sel ? sel.hour : 0}
                                onChange={(e) => {
                                    const hh = +e.target.value;
                                    if (sel) commit({...sel, hour: hh});
                                    else setSel({
                                        year: view.year,
                                        month: view.month,
                                        day: new Date().getDate(),
                                        hour: hh,
                                        minute: 0,
                                        second: 0
                                    });
                                }}
                            >
                                {Array.from({length: 24}, (_, h) => <option key={h} value={h}>{DT_PAD(h)} 时</option>)}
                            </select>
                            <span>:</span>
                            <select
                                value={sel ? sel.minute : 0}
                                onChange={(e) => {
                                    const mm = +e.target.value;
                                    if (sel) commit({...sel, minute: mm});
                                    else setSel({
                                        year: view.year,
                                        month: view.month,
                                        day: new Date().getDate(),
                                        hour: 0,
                                        minute: mm,
                                        second: 0
                                    });
                                }}
                            >
                                {Array.from({length: 60}, (_, m) => <option key={m} value={m}>{DT_PAD(m)} 分</option>)}
                            </select>
                            <span>:</span>
                            <select
                                value={sel ? (sel.second ?? 0) : 0}
                                onChange={(e) => {
                                    const ss = +e.target.value;
                                    if (sel) commit({...sel, second: ss});
                                    else setSel({
                                        year: view.year,
                                        month: view.month,
                                        day: new Date().getDate(),
                                        hour: 0,
                                        minute: 0,
                                        second: ss
                                    });
                                }}
                            >
                                {Array.from({length: 60}, (_, s) => <option key={s} value={s}>{DT_PAD(s)} 秒</option>)}
                            </select>
                        </div>
                    )}
                    <div className="dt-picker-footer">
                        <span
                            className="dt-picker-clear"
                            onClick={() => {
                                setSel(null);
                                onChange('');
                                setOpen(false);
                            }}
                        >清除</span>
                        <span className="dt-picker-done" onClick={() => setOpen(false)}>确定</span>
                    </div>
                </div>
            )}
        </div>
    );
}

function RefModelSearchSelect({value, options, onChange, disabled, loading, placeholder}) {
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
    const displayText = loading
        ? '加载中...'
        : selectedOption
            ? selectedOption.label
            : (value ? `${value} (当前值)` : '');

    const filteredOptions = useMemo(() => {
        if (!searchText.trim()) return options;
        const q = searchText.trim().toLowerCase();
        return options.filter((o) =>
            o.label.toLowerCase().includes(q) || String(o.value).toLowerCase().includes(q)
        );
    }, [options, searchText]);

    return (
        <div className="relation-dropdown-wrap" ref={ref}>
            <div
                className={`relation-dropdown-trigger${disabled ? ' is-disabled' : ''}${open ? ' is-open' : ''}`}
                onClick={() => {
                    if (!disabled) setOpen((prev) => !prev);
                }}
                title={displayText || undefined}
            >
                <span
                    className={`relation-dropdown-trigger-text${displayText ? '' : ' is-placeholder'}`}>{displayText || placeholder}</span>
                <span className="relation-dropdown-arrow">{open ? '▲' : '▼'}</span>
            </div>
            {open && (
                <div className="relation-dropdown-panel">
                    <div className="relation-dropdown-search-wrap">
                        <input
                            ref={searchInputRef}
                            className="relation-dropdown-search"
                            type="text"
                            placeholder="输入关键字搜索..."
                            value={searchText}
                            onChange={(e) => setSearchText(e.target.value)}
                            onClick={(e) => e.stopPropagation()}
                            onKeyDown={(e) => e.stopPropagation()}
                        />
                    </div>
                    <div
                        className="relation-dropdown-option is-clear"
                        onClick={() => {
                            onChange('');
                            setOpen(false);
                        }}
                    >
                        清除选择
                    </div>
                    {filteredOptions.length === 0 && (
                        <div className="relation-dropdown-option"
                             style={{color: 'var(--text-3)', cursor: 'default'}}>无匹配项</div>
                    )}
                    {filteredOptions.map((option) => (
                        <div
                            key={option.value}
                            className={`relation-dropdown-option${String(option.value) === String(value) ? ' is-checked' : ''}`}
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

function RelationSingleDropdown({value, options, field, onChange, disabled, loading}) {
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

    const formattedOptions = useMemo(() => {
        return options.map((option) => ({
            ...option,
            displayLabel: `${getRelationOptionLabel(field, option)}${option.bound ? ' (已被绑定)' : ''}`
        }));
    }, [options, field]);

    const selectedOption = formattedOptions.find((o) => String(o.value) === String(value));
    const displayText = loading
        ? '加载中...'
        : selectedOption
            ? selectedOption.displayLabel
            : (value ? `${value} (当前值)` : '----');

    const filteredOptions = useMemo(() => {
        if (!searchText.trim()) return formattedOptions;
        const q = searchText.trim().toLowerCase();
        return formattedOptions.filter((o) =>
            (o.displayLabel && o.displayLabel.toLowerCase().includes(q)) ||
            (o.label && String(o.label).toLowerCase().includes(q)) ||
            String(o.value).toLowerCase().includes(q)
        );
    }, [formattedOptions, searchText]);

    return (
        <div className="relation-dropdown-wrap" ref={ref}>
            <div
                className={`relation-dropdown-trigger${disabled ? ' is-disabled' : ''}${open ? ' is-open' : ''}`}
                onClick={() => {
                    if (!disabled) setOpen((prev) => !prev);
                }}
                title={displayText || undefined}
            >
                <span
                    className={`relation-dropdown-trigger-text${!value ? ' is-placeholder' : ''}`}>{displayText}</span>
                <span className="relation-dropdown-arrow">{open ? '▲' : '▼'}</span>
            </div>
            {open && (
                <div className="relation-dropdown-panel">
                    <div className="relation-dropdown-search-wrap">
                        <input
                            ref={searchInputRef}
                            className="relation-dropdown-search"
                            type="text"
                            placeholder="输入关键字搜索..."
                            value={searchText}
                            onChange={(e) => setSearchText(e.target.value)}
                            onClick={(e) => e.stopPropagation()}
                            onKeyDown={(e) => e.stopPropagation()}
                        />
                    </div>
                    <div
                        className={`relation-dropdown-option is-clear${!value ? ' is-checked' : ''}`}
                        onClick={() => {
                            onChange('');
                            setOpen(false);
                        }}
                    >
                        ---- (清除选择)
                    </div>
                    {filteredOptions.length === 0 && (
                        <div className="relation-dropdown-option"
                             style={{color: 'var(--text-3)', cursor: 'default'}}>无匹配项</div>
                    )}
                    {filteredOptions.map((option) => {
                        const isChecked = String(option.value) === String(value);
                        const isBound = option.bound && !isChecked;
                        return (
                            <div
                                key={option.value}
                                className={`relation-dropdown-option${isChecked ? ' is-checked' : ''}${isBound ? ' is-bound' : ''}`}
                                onClick={() => {
                                    if (isBound) return;
                                    onChange(option.value);
                                    setOpen(false);
                                }}
                                title={isBound ? '已被其他实例绑定，不可重复选择' : option.displayLabel}
                                style={isBound ? {cursor: 'not-allowed', opacity: 0.6} : undefined}
                            >
                                <span className="relation-dropdown-option-label">
                                    {option.displayLabel}
                                </span>
                            </div>
                        );
                    })}
                </div>
            )}
        </div>
    );
}

function RelationMultiDropdown({value, options, field, onChange, disabled, loading}) {
    const [open, setOpen] = useState(false);
    const [searchText, setSearchText] = useState('');
    const searchInputRef = useRef(null);
    const ref = useRef(null);

    useEffect(() => {
        if (!open) return;
        setSearchText('');
        setTimeout(() => searchInputRef.current && searchInputRef.current.focus(), 50);
        const handleClickOutside = (e) => {
            if (ref.current && !ref.current.contains(e.target)) {
                setOpen(false);
            }
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, [open]);

    const selectedSet = useMemo(() => new Set(Array.isArray(value) ? value : []), [value]);
    const selectedOptions = useMemo(
        () => options.filter((o) => selectedSet.has(o.value)),
        [options, selectedSet]
    );

    const displayText = selectedOptions.length === 0
        ? '请选择...'
        : selectedOptions.length <= 2
            ? selectedOptions.map((o) => o.label).join(', ')
            : `已选 ${selectedOptions.length} 项`;

    const filteredOptions = useMemo(() => {
        if (!searchText.trim()) return options;
        const q = searchText.trim().toLowerCase();
        return options.filter((o) => {
            if (o.label.toLowerCase().includes(q)) return true;
            if (String(o.value).toLowerCase().includes(q)) return true;
            if (o.data) {
                try {
                    const dataObj = typeof o.data === 'string' ? JSON.parse(o.data) : o.data;
                    if (typeof dataObj === 'object' && dataObj !== null) {
                        return Object.values(dataObj).some((v) => {
                            if (v === null || v === undefined) return false;
                            if (typeof v === 'object') return JSON.stringify(v).toLowerCase().includes(q);
                            return String(v).toLowerCase().includes(q);
                        });
                    }
                } catch {
                }
            }
            return false;
        });
    }, [options, searchText]);

    const toggleOption = (optValue) => {
        if (optValue === '----') {
            onChange([]);
            setOpen(false);
            return;
        }
        if (optValue === '____all') {
            const selectable = filteredOptions.filter((o) => !(o.bound && !selectedSet.has(o.value)));
            const selectableValues = selectable.map((o) => o.value);
            const allSelected = selectableValues.every((v) => selectedSet.has(v));
            if (allSelected) {
                const next = new Set(selectedSet);
                selectableValues.forEach((v) => next.delete(v));
                onChange(Array.from(next));
            } else {
                const next = new Set(selectedSet);
                selectableValues.forEach((v) => next.add(v));
                onChange(Array.from(next));
            }
            return;
        }
        const option = options.find((o) => o.value === optValue);
        if (option && option.bound && !selectedSet.has(optValue)) {
            return;
        }
        const next = new Set(selectedSet);
        if (next.has(optValue)) {
            next.delete(optValue);
        } else {
            next.add(optValue);
        }
        onChange(Array.from(next));
    };

    const selectableFiltered = useMemo(
        () => filteredOptions.filter((o) => !(o.bound && !selectedSet.has(o.value))),
        [filteredOptions, selectedSet]
    );
    const allFilteredSelected = selectableFiltered.length > 0 && selectableFiltered.every((o) => selectedSet.has(o.value));

    return (
        <div className="relation-dropdown-wrap" ref={ref}>
            <div
                className={`relation-dropdown-trigger${disabled ? ' is-disabled' : ''}${open ? ' is-open' : ''}`}
                onClick={() => {
                    if (!disabled) setOpen((prev) => !prev);
                }}
            >
                <span className="relation-dropdown-trigger-text">{loading ? '加载中...' : displayText}</span>
                <span className="relation-dropdown-arrow">{open ? '▲' : '▼'}</span>
            </div>
            {open && (
                <div className="relation-dropdown-panel">
                    {!loading && options.length > 3 && (
                        <div className="relation-dropdown-search-wrap">
                            <input
                                ref={searchInputRef}
                                className="relation-dropdown-search"
                                type="text"
                                placeholder="输入关键字搜索..."
                                value={searchText}
                                onChange={(e) => setSearchText(e.target.value)}
                                onClick={(e) => e.stopPropagation()}
                                onKeyDown={(e) => e.stopPropagation()}
                            />
                            {searchText && (
                                <span
                                    className="relation-dropdown-search-clear"
                                    onClick={(e) => {
                                        e.stopPropagation();
                                        setSearchText('');
                                        searchInputRef.current && searchInputRef.current.focus();
                                    }}
                                >
                                    ✕
                                </span>
                            )}
                        </div>
                    )}
                    {options.length === 0 && !loading && (
                        <div className="relation-dropdown-empty">暂无可选数据</div>
                    )}
                    {loading && <div className="relation-dropdown-empty">加载中...</div>}
                    {!loading && options.length > 0 && filteredOptions.length === 0 && (
                        <div className="relation-dropdown-empty">未匹配到结果</div>
                    )}
                    {searchText && filteredOptions.length > 0 && (
                        <div
                            className={`relation-dropdown-option is-select-all${allFilteredSelected ? ' is-checked' : ''}`}
                            onClick={(e) => {
                                e.stopPropagation();
                                toggleOption('____all');
                            }}
                        >
                            <span className="relation-dropdown-checkbox">{allFilteredSelected ? '✓' : ''}</span>
                            <span className="relation-dropdown-option-label">
                                全选匹配项 ({selectableFiltered.length})
                            </span>
                        </div>
                    )}
                    <div
                        className="relation-dropdown-option is-clear"
                        onClick={(e) => {
                            e.stopPropagation();
                            toggleOption('----');
                        }}
                    >
                        ----
                    </div>
                    {filteredOptions.map((option) => {
                        const checked = selectedSet.has(option.value);
                        const isBound = option.bound && !checked;
                        return (
                            <div
                                key={option.value}
                                className={`relation-dropdown-option${checked ? ' is-checked' : ''}${isBound ? ' is-bound' : ''}`}
                                onClick={(e) => {
                                    e.stopPropagation();
                                    toggleOption(option.value);
                                }}
                                title={isBound ? '已被其他实例占用，不可重复选择' : ''}
                            >
                                <span
                                    className="relation-dropdown-checkbox">{checked ? '✓' : (isBound ? '🔒' : '')}</span>
                                <span className="relation-dropdown-option-label">
                                    {option.label}
                                    {isBound ? <span className="relation-dropdown-bound-tag">已被占用</span> : null}
                                </span>
                            </div>
                        );
                    })}
                </div>
            )}
        </div>
    );
}

function VcInstanceEditModal({show, onClose, onSave, model, item, relationOptionsMap = {}}) {
    const [formData, setFormData] = useState({});
    const [saving, setSaving] = useState(false);
    const [errorMessage, setErrorMessage] = useState(null);
    const [loadingRelationFields, setLoadingRelationFields] = useState([]);
    const [refOptionsMap, setRefOptionsMap] = useState({});
    const [loadingRefFields, setLoadingRefFields] = useState([]);
    const [inverseRelations, setInverseRelations] = useState([]);
    const [inverseLoading, setInverseLoading] = useState(false);
    const [inverseCollapsed, setInverseCollapsed] = useState(false);
    const [fieldAlerts, setFieldAlerts] = useState({});

    useEffect(() => {
        if (!show) return;
        setErrorMessage(null);
        setRefOptionsMap({});
        setLoadingRefFields([]);
        setFieldAlerts({});
        if (item && item.data) {
            const copy = {...item.data};
            if (copy.updated_at === undefined && item.updated_at !== undefined) copy.updated_at = item.updated_at;
            if (copy.created_at === undefined && item.created_at !== undefined) copy.created_at = item.created_at;
            (model?.fields || []).forEach(f => {
                if ((f.type === 'json' || f.type === 'struct' || f.type === 'array') && typeof copy[f.name] === 'object' && copy[f.name] !== null) {
                    copy[f.name] = JSON.stringify(copy[f.name], null, 2);
                }
            });
            setFormData(copy);
        } else {
            const initial = {};
            (model?.fields || []).forEach(f => {
                if (f.name === 'status') {
                    initial[f.name] = true;
                } else if (f.type === 'boolean') {
                    initial[f.name] = f.default_value !== undefined ? Boolean(f.default_value) : false;
                } else if (f.type === 'json' || f.type === 'struct' || f.type === 'array') {
                    initial[f.name] = f.default_value !== undefined ? (typeof f.default_value === 'object' ? JSON.stringify(f.default_value, null, 2) : String(f.default_value)) : '';
                } else {
                    initial[f.name] = f.default_value !== undefined ? f.default_value : '';
                }
            });
            setFormData(initial);
        }
    }, [show, item, model]);

    useEffect(() => {
        if (!model) return;
        const refFields = (model.fields || []).filter(f => f.ref_model?.model_id && f.ref_model?.field_name);
        if (refFields.length === 0) return;
        let ignore = false;
        const load = async () => {
            const ids = refFields.map(f => String(f.ref_model.model_id));
            setLoadingRefFields(ids);
            const results = await Promise.allSettled(refFields.map(async (f) => {
                const key = `${f.name}_${f.ref_model.model_id}`;
                const opts = await api.vcRelationOptions(f.ref_model.model_id, model.id, '', '');
                return [key, opts?.options || []];
            }));
            if (ignore) return;
            const resolved = {};
            for (const r of results) {
                if (r.status === 'fulfilled') {
                    const [k, opts] = r.value;
                    resolved[k] = opts;
                }
            }
            setRefOptionsMap(resolved);
            setLoadingRefFields([]);
        };
        load();
        return () => { ignore = true; };
    }, [show, model]);

    useEffect(() => {
        if (!show || !item || !model) return;
        let ignore = false;
        setInverseLoading(true);
        setInverseRelations([]);
        api.getVcInverseRelations(item.id)
            .then((res) => {
                if (!ignore) setInverseRelations(res?.relations || []);
            })
            .catch(() => { if (!ignore) setInverseRelations([]); })
            .finally(() => { if (!ignore) setInverseLoading(false); });
        return () => { ignore = true; };
    }, [show, item, model]);

    useEffect(() => {
        if (!show || !item || !model) {
            setFieldAlerts({});
            return;
        }
        let ignore = false;
        api.getVcFieldAlerts(item.id)
            .then((res) => {
                if (ignore) return;
                const next = {};
                for (const alert of (res.items || [])) {
                    const f = (model?.fields || []).find((x) => x.name === alert.field_name);
                    if (!f || !f.field_alert?.enabled) continue;
                    if (alert.trigger_type === 'days') {
                        next[alert.field_name] = {
                            enabled: true,
                            trigger_type: 'days',
                            days: Number(alert.days) || 0,
                            value: '',
                            status: alert.status,
                            last_error: alert.last_error,
                            repeat_enabled: Boolean(alert.repeat_enabled),
                            repeat_interval: Number(alert.repeat_interval) || 1,
                            repeat_unit: alert.repeat_unit === 'hour' ? 'hour' : 'day',
                            repeat_times: Number(alert.repeat_times) || 1,
                        };
                    } else {
                        const raw = String(alert.alert_time || '').replace('T', ' ');
                        const val = f.type === 'date' ? raw.slice(0, 10) : raw.slice(0, 19);
                        next[alert.field_name] = {
                            enabled: true,
                            trigger_type: 'absolute',
                            days: 0,
                            value: val,
                            status: alert.status,
                            last_error: alert.last_error,
                            repeat_enabled: Boolean(alert.repeat_enabled),
                            repeat_interval: Number(alert.repeat_interval) || 1,
                            repeat_unit: alert.repeat_unit === 'hour' ? 'hour' : 'day',
                            repeat_times: Number(alert.repeat_times) || 1,
                        };
                    }
                }
                if (!ignore) setFieldAlerts(next);
            })
            .catch(() => { if (!ignore) setFieldAlerts({}); });
        return () => { ignore = true; };
    }, [show, item, model]);

    if (!show || !model) return null;

    const systemRank = (name) => {
        const n = String(name || '').toLowerCase();
        if (n === 'status') return 0;
        if (n === 'createtime' || n === 'create_time' || n === 'created_at') return 1;
        if (n === 'updated_at') return 2;
        if (n === 'creator') return 3;
        return -1;
    };
    const allFields = (model.fields || []).filter(f => f && f.name);
    const fields = [
        ...allFields.filter(f => systemRank(f.name) < 0),
        ...allFields.filter(f => systemRank(f.name) >= 0).sort((a, b) => systemRank(a.name) - systemRank(b.name)),
    ];

    const handleFieldChange = (field, value) => {
        setFormData((prev) => ({...prev, [field.name]: value}));
    };

    const handleFieldAlertChange = (fieldName, patch) => {
        setFieldAlerts((prev) => {
            const current = prev[fieldName] || {enabled: false, trigger_type: 'days', days: 1, value: '', repeat_enabled: false, repeat_interval: 1, repeat_unit: 'day', repeat_times: 1};
            return {...prev, [fieldName]: {...current, ...patch}};
        });
    };

    const buildFieldAlertsPayload = () => {
        const alerts = {};
        for (const field of fields) {
            if (field.type !== 'date' && field.type !== 'datetime') continue;
            if (!field.field_alert?.enabled) continue;
            const cfg = fieldAlerts[field.name];
            if (!cfg || !cfg.enabled) continue;
            if (cfg.trigger_type === 'absolute') {
                const val = String(cfg.value || '').trim();
                if (val) {
                    alerts[field.name] = {
                        trigger_type: 'absolute',
                        value: val,
                        ...buildRepeatPayload(cfg),
                    };
                }
            } else {
                alerts[field.name] = {
                    trigger_type: 'days',
                    days: Math.max(0, Number(cfg.days) || 0),
                    ...buildRepeatPayload(cfg),
                };
            }
        }
        return alerts;
    };

    const buildRepeatPayload = (cfg) => {
        if (!cfg?.repeat_enabled) return {};
        const interval = Math.max(1, Number(cfg.repeat_interval) || 0);
        const times = Math.min(100, Math.max(1, Number(cfg.repeat_times) || 0));
        if (interval <= 0 || times <= 0) return {};
        return {
            repeat_enabled: true,
            repeat_interval: interval,
            repeat_unit: cfg.repeat_unit === 'hour' ? 'hour' : 'day',
            repeat_times: times,
        };
    };

    const handleSubmit = async () => {
        setSaving(true);
        setErrorMessage(null);
        try {
            const submitData = {...formData};
            for (const f of fields) {
                if (isSystemReadonlyField(f)) {
                    delete submitData[f.name];
                    continue;
                }
                if (f.type === 'json' || f.type === 'struct' || f.type === 'array') {
                    const rawVal = submitData[f.name];
                    if (typeof rawVal === 'string' && rawVal.trim() !== '') {
                        try {
                            submitData[f.name] = JSON.parse(rawVal.trim());
                        } catch (parseErr) {
                            alert(`字段【${f.label || f.name}】格式错误，请输入有效的 JSON 格式内容`);
                            setSaving(false);
                            return;
                        }
                    }
                }
            }
            await onSave(submitData, item ? item.id : null, buildFieldAlertsPayload());
            if (!item) {
                alert('保存成功');
            }
            onClose();
        } catch (err) {
            setErrorMessage('保存失败: ' + (err.message || '未知错误'));
        } finally {
            setSaving(false);
        }
    };

    return (
        <div className="modal-overlay">
            <div className="modal-box model-instance-modal" onClick={(event) => event.stopPropagation()}>
                <div className="modal-accent"/>
                <div className="modal-header">
                    <div className="modal-title-group">
                        <span className="modal-icon"><i className="bi bi-card-list"/></span>
                        <div>
                            <h3 className="modal-title">{item ? '编辑模型实例' : '新建模型实例'}</h3>
                            <div className="modal-subtitle">当前模型：{model.name}</div>
                        </div>
                    </div>
                    <button className="modal-close" onClick={onClose}>✕</button>
                </div>

                {errorMessage && (
                    <div className="task-error-banner" style={{margin: '0 20px 12px'}}>{errorMessage}</div>
                )}

                <div className="modal-body model-instance-modal-body">
                    <div className="form-grid model-instance-form-grid">
                        {fields.map((field) => {
                            const relationTargetModelId = field.relation?.model_id || '';
                            const relationKey = `${field.name}_${relationTargetModelId}`;
                            const relationOptions = relationOptionsMap[relationKey] || relationOptionsMap[relationTargetModelId] || [];
                            const relationLoading = relationTargetModelId && loadingRelationFields.includes(relationTargetModelId);
                            const multiRelation = field.type === 'relation' && isMultiRelationField(field);

                            const isRelField = field.type === 'relation' && multiRelation;

                            return (
                                <div key={field.id || field.name}
                                     className={`form-group${isRelField ? ' form-group-wide' : ''}`}>
                                    <label>
                                        {field.label || field.name}
                                        <span
                                            className="form-hint-inline">{getFieldTypeLabel(field.type, field)}</span>
                                    </label>

                                    {field.type === 'text' && (
                                        <textarea
                                            value={formData[field.name] ?? ''}
                                            rows={4}
                                            onChange={(event) => handleFieldChange(field, event.target.value)}
                                            placeholder={field.description || `请输入${field.label || field.name}`}
                                        />
                                    )}

                                    {field.type === 'boolean' && (
                                        <label className="task-switch-row">
                                            <input
                                                type="checkbox"
                                                checked={Boolean(formData[field.name])}
                                                onChange={(event) => handleFieldChange(field, event.target.checked)}
                                                disabled={!item && isStatusField(field)}
                                            />
                                            <span>
                                        {isStatusField(field)
                                            ? (Boolean(formData[field.name]) ? '有效' : '无效')
                                            : (Boolean(formData[field.name]) ? '是' : '否')}
                                    </span>
                                        </label>
                                    )}

                                    {field.type === 'json' && (
                                        <textarea
                                            value={formData[field.name] ?? '{}'}
                                            rows={6}
                                            className="task-json-input"
                                            onChange={(event) => handleFieldChange(field, event.target.value)}
                                            placeholder="请输入合法 JSON 对象"
                                        />
                                    )}

                                    {field.type === 'number' && (
                                        <input
                                            type="number"
                                            value={formData[field.name] ?? ''}
                                            onChange={(event) => handleFieldChange(field, event.target.value === '' ? '' : Number(event.target.value))}
                                            placeholder={field.description || `请输入${field.label || field.name}`}
                                        />
                                    )}

                                    {field.type === 'float' && (
                                        <input
                                            type="number"
                                            step="any"
                                            value={formData[field.name] ?? ''}
                                            onChange={(event) => handleFieldChange(field, event.target.value)}
                                            placeholder={field.description || `请输入${field.label || field.name}`}
                                        />
                                    )}

                                    {field.type === 'password' && (
                                        <input
                                            type="password"
                                            value={formData[field.name] ?? ''}
                                            onChange={(event) => handleFieldChange(field, event.target.value)}
                                            placeholder={item ? '留空则保持不变' : (field.description || `请输入${field.label || field.name}`)}
                                            autoComplete="new-password"
                                        />
                                    )}

                                    {field.type === 'enum' && (
                                        <select
                                            value={formData[field.name] ?? ''}
                                            onChange={(event) => handleFieldChange(field, event.target.value)}
                                        >
                                            <option value="">请选择{field.label || field.name}</option>
                                            {(field.enum_options || []).map((option) => {
                                                const normalized = normalizeEnumOption(option);
                                                return (
                                                    <option key={normalized.value}
                                                            value={normalized.value}>{normalized.label}</option>
                                                );
                                            })}
                                        </select>
                                    )}
                                    {field.type === 'enum' && formData[field.name] && (
                                        <div style={{marginTop: 4}}>
                                            {(() => {
                                                const opt = (field.enum_options || []).find(
                                                    (o) => normalizeEnumOption(o).value === formData[field.name]
                                                );
                                                const {color} = normalizeEnumOption(opt || formData[field.name]);
                                                return (
                                                    <span style={{
                                                        display: 'inline-flex',
                                                        alignItems: 'center',
                                                        gap: 4,
                                                        padding: '1px 10px',
                                                        borderRadius: 999,
                                                        fontSize: 12,
                                                        fontWeight: 500,
                                                        background: color + '18',
                                                        color: color,
                                                        border: '1px solid ' + color + '30',
                                                    }}>
                                                <span style={{
                                                    width: 8, height: 8, borderRadius: '50%',
                                                    background: color, flexShrink: 0,
                                                }}/>
                                                        {formData[field.name]}
                                            </span>
                                                );
                                            })()}
                                        </div>
                                    )}

                                    {field.type === 'struct' && (
                                        <textarea
                                            value={formData[field.name] ?? '[]'}
                                            rows={6}
                                            className="task-json-input"
                                            onChange={(event) => handleFieldChange(field, event.target.value)}
                                            placeholder="请输入合法 JSON 数组"
                                        />
                                    )}

                                    {field.type === 'array' && (
                                        <textarea
                                            value={formData[field.name] ?? '[]'}
                                            rows={6}
                                            className="task-json-input"
                                            onChange={(event) => handleFieldChange(field, event.target.value)}
                                            placeholder='请输入 JSON 数组，如 ["item1", "item2"]'
                                        />
                                    )}

                                    {field.type === 'relation' && field.relation?.auto_generated && item && (
                                        <div className="model-instance-relation-input-wrap">
                                            <div className="form-hint" style={{marginBottom: 6}}>
                                                此字段由关联模型自动生成，在当前模型中只读展示。
                                            </div>
                                            {(() => {
                                                const relItems = inverseRelations.filter((r) => (field.relation.source_model_id ? r.source_model_id === field.relation.source_model_id : true) && r.source_field_name === field.relation.source_field_name);
                                                if (relItems.length === 0) {
                                                    return (
                                                        <div className="instance-primary-text-block"
                                                             style={{padding: '6px 0'}}>
                                                            <strong>—</strong>
                                                        </div>
                                                    );
                                                }
                                                return (
                                                    <div className="inverse-relation-list">
                                                        {relItems.map((r, idx) => (
                                                            <div key={idx}
                                                                 className="inverse-relation-item">
                                                                {r.source_instance_label}
                                                            </div>
                                                        ))}
                                                    </div>
                                                );
                                            })()}
                                        </div>
                                    )}

                                    {field.type === 'relation' && !field.relation?.auto_generated && (
                                        <div className="model-instance-relation-input-wrap">
                                            {multiRelation ? (
                                                <RelationMultiDropdown
                                                    value={Array.isArray(formData[field.name]) ? formData[field.name] : []}
                                                    options={relationOptions}
                                                    field={field}
                                                    onChange={(values) => handleFieldChange(field, values)}
                                                    disabled={relationLoading || !relationTargetModelId}
                                                    loading={relationLoading}
                                                />
                                            ) : (
                                                <RelationSingleDropdown
                                                    value={formData[field.name] ?? ''}
                                                    options={relationOptions}
                                                    field={field}
                                                    onChange={(val) => handleFieldChange(field, val)}
                                                    disabled={relationLoading || !relationTargetModelId}
                                                    loading={relationLoading}
                                                />
                                            )}
                                            <div className="form-hint model-instance-relation-hint">
                                                {relationLoading
                                                    ? '正在加载关联模型数据...'
                                                    : relationOptions.length > 0
                                                        ? `可选 ${relationOptions.length} 条关联数据`
                                                        : '暂无可绑定的关联数据'}
                                            </div>
                                        </div>
                                    )}

                                    {field.type === 'ip' && (
                                        <input
                                            type="text"
                                            value={formData[field.name] ?? ''}
                                            onChange={(event) => handleFieldChange(field, event.target.value)}
                                            placeholder={field.description || (field.ip_version === 'ipv6' ? `请输入${field.label || field.name}，如 2001:db8::1` : `请输入${field.label || field.name}，如 192.168.1.1`)}
                                        />
                                    )}

                                    {(field.type === 'string' || field.type === 'date' || field.type === 'datetime') && (
                                        field.ref_model?.model_id && field.ref_model?.field_name ? (
                                            <div className="model-instance-ref-wrapper">
                                                {(() => {
                                                    const refKey = `${field.name}_${field.ref_model.model_id}`;
                                                    const refOptions = refOptionsMap[refKey] || [];
                                                    const isRefLoading = loadingRefFields.includes(String(field.ref_model.model_id));
                                                    const currentVal = formData[field.name] ?? '';
                                                    return (
                                                        <>
                                                            <RefModelSearchSelect
                                                                value={currentVal}
                                                                options={refOptions}
                                                                onChange={(val) => handleFieldChange(field, val)}
                                                                disabled={isSystemReadonlyField(field) || isRefLoading}
                                                                loading={isRefLoading}
                                                                placeholder={isRefLoading ? '正在加载引用数据...' : '-- 请选择引用值 --'}
                                                            />
                                                            <div
                                                                className="form-hint model-instance-relation-hint">
                                                                {isRefLoading
                                                                    ? '正在获取目标模型数据...'
                                                                    : refOptions.length > 0
                                                                        ? `引用来源：${field.ref_model.model_name || field.ref_model.model_id} · ${field.ref_model.field_name} (可选 ${refOptions.length} 项)`
                                                                        : `引用来源：${field.ref_model.model_name || field.ref_model.model_id} (暂无可用数据)`}
                                                            </div>
                                                        </>
                                                    );
                                                })()}
                                            </div>
                                        ) : field.type === 'date' ? (
                                            <DateTimePicker
                                                type="date"
                                                value={formData[field.name] ?? ''}
                                                onChange={(val) => handleFieldChange(field, val)}
                                                disabled={isSystemReadonlyField(field)}
                                                placeholder={`请选择${field.label || field.name}`}
                                            />
                                        ) : field.type === 'datetime' && !isSystemReadonlyField(field) ? (
                                            <DateTimePicker
                                                type="datetime"
                                                value={formData[field.name] ?? ''}
                                                onChange={(val) => handleFieldChange(field, val)}
                                                placeholder={`请选择${field.label || field.name}`}
                                            />
                                        ) : (
                                            <input
                                                type="text"
                                                value={isSystemReadonlyField(field) ? formatDateTime(formData[field.name]) : (formData[field.name] ?? '')}
                                                onChange={(event) => handleFieldChange(field, event.target.value)}
                                                placeholder={field.description || `请输入${field.label || field.name}`}
                                                disabled={isSystemReadonlyField(field)}
                                            />
                                        )
                                    )}

                                    {field.field_alert?.enabled && (
                                        (() => {
                                            const cfg = fieldAlerts[field.name];
                                            const fieldValue = String(formData[field.name] ?? '').trim();
                                            const triggerType = cfg?.trigger_type || 'days';
                                            const parseDT = (s) => {
                                                const m = String(s).replace('T', ' ').match(/^(\d{4})-(\d{2})-(\d{2})(?: (\d{2}):(\d{2})(?::(\d{2}))?)?/);
                                                if (!m) return null;
                                                const d = new Date(+m[1], +m[2] - 1, +m[3], +(m[4] || 0), +(m[5] || 0), +(m[6] || 0));
                                                return Number.isNaN(d.getTime()) ? null : d;
                                            };
                                            const fmtDT = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}:${String(d.getSeconds()).padStart(2, '0')}`;
                                            let previewText = '';
                                            if (cfg?.enabled) {
                                                if (triggerType === 'days') {
                                                    const base = parseDT(fieldValue);
                                                    if (base && !isSystemReadonlyField(field)) {
                                                        previewText = `将触发于 ${fmtDT(new Date(base.getTime() - (Math.max(0, Number(cfg.days) || 0)) * 86400000))}`;
                                                    }
                                                } else {
                                                    const t = parseDT(cfg.value || '');
                                                    previewText = t ? `将触发于 ${fmtDT(t)}` : '请选择告警触发时间';
                                                }
                                            }
                                            return (
                                                <div style={{
                                                    marginTop: 6,
                                                    padding: '8px 10px',
                                                    borderRadius: 8,
                                                    border: '1px dashed var(--border-color, rgba(128,128,128,0.35))',
                                                    fontSize: 12,
                                                }}>
                                                    <label style={{
                                                        display: 'flex',
                                                        alignItems: 'center',
                                                        gap: 6,
                                                        cursor: 'pointer'
                                                    }}>
                                                        <input
                                                            type="checkbox"
                                                            checked={Boolean(cfg?.enabled)}
                                                            onChange={(event) => handleFieldAlertChange(field.name, {enabled: event.target.checked})}
                                                            style={{
                                                                width: 'auto',
                                                                margin: 0,
                                                                flexShrink: 0
                                                            }}
                                                        />
                                                        <i className="bi bi-bell"/>
                                                        到期提醒{field.field_alert.notify_config_ids?.length ? '' : '（模型未配置通知方式）'}
                                                    </label>
                                                    {cfg?.enabled && (
                                                        <div style={{
                                                            display: 'flex',
                                                            flexWrap: 'wrap',
                                                            gap: 8,
                                                            alignItems: 'center',
                                                            marginTop: 8
                                                        }}>
                                                            <select
                                                                value={triggerType}
                                                                onChange={(event) => handleFieldAlertChange(field.name, {trigger_type: event.target.value})}
                                                                style={{maxWidth: 140}}
                                                            >
                                                                <option value="days">提前</option>
                                                                <option value="absolute">指定时间
                                                                </option>
                                                            </select>
                                                            {triggerType === 'days' ? (
                                                                <>
                                                                    <input
                                                                        type="number"
                                                                        min="0"
                                                                        value={cfg.days ?? 1}
                                                                        disabled={isSystemReadonlyField(field)}
                                                                        onChange={(event) => handleFieldAlertChange(field.name, {days: Math.max(0, Number(event.target.value) || 0)})}
                                                                        style={{width: 76}}
                                                                    />
                                                                    <span>天提醒</span>
                                                                </>
                                                            ) : (
                                                                <DateTimePicker
                                                                    type={field.type === 'datetime' ? 'datetime' : 'date'}
                                                                    value={cfg.value || ''}
                                                                    onChange={(val) => handleFieldAlertChange(field.name, {value: val})}
                                                                    placeholder="选择告警时间"
                                                                />
                                                            )}
                                                        </div>
                                                    )}
                                                    {cfg?.enabled && (
                                                        <div style={{
                                                            display: 'flex',
                                                            flexWrap: 'wrap',
                                                            gap: 8,
                                                            alignItems: 'center',
                                                            marginTop: 8,
                                                            paddingTop: 8,
                                                            borderTop: '1px dashed var(--border-color, rgba(128,128,128,0.35))'
                                                        }}>
                                                            <label style={{
                                                                display: 'flex',
                                                                alignItems: 'center',
                                                                gap: 6,
                                                                cursor: 'pointer'
                                                            }}>
                                                                <input
                                                                    type="checkbox"
                                                                    checked={Boolean(cfg.repeat_enabled)}
                                                                    onChange={(event) => handleFieldAlertChange(field.name, {repeat_enabled: event.target.checked})}
                                                                    style={{
                                                                        width: 'auto',
                                                                        margin: 0,
                                                                        flexShrink: 0
                                                                    }}
                                                                />
                                                                <i className="bi bi-arrow-repeat"/>
                                                                间隔重复发送
                                                            </label>
                                                        </div>
                                                    )}
                                                    {cfg?.enabled && cfg.repeat_enabled && (
                                                        <div style={{
                                                            display: 'flex',
                                                            flexWrap: 'wrap',
                                                            gap: 8,
                                                            alignItems: 'center',
                                                            marginTop: 8
                                                        }}>
                                                            <span style={{fontSize: 12}}>每</span>
                                                            <input
                                                                type="text"
                                                                inputMode="numeric"
                                                                value={cfg.repeat_interval ?? 1}
                                                                onChange={(event) => handleFieldAlertChange(field.name, {repeat_interval: event.target.value.replace(/\D/g, '')})}
                                                                style={{width: 76, height: 28, boxSizing: 'border-box', padding: '0 6px', border: '1px solid var(--border-2)', borderRadius: 6}}
                                                            />
                                                            <select
                                                                value={cfg.repeat_unit || 'day'}
                                                                onChange={(event) => handleFieldAlertChange(field.name, {repeat_unit: event.target.value})}
                                                                style={{maxWidth: 120, height: 28, boxSizing: 'border-box', padding: '0 6px', border: '1px solid var(--border-2)', borderRadius: 6}}
                                                            >
                                                                <option value="hour">小时</option>
                                                                <option value="day">天</option>
                                                            </select>
                                                            <span style={{fontSize: 12}}>
                                                                再次提醒，共
                                                            </span>
<input
                                                                type="text"
                                                                inputMode="numeric"
                                                                value={cfg.repeat_times ?? 1}
                                                                onChange={(event) => handleFieldAlertChange(field.name, {repeat_times: event.target.value.replace(/\D/g, '')})}
                                                                style={{width: 76, height: 28, boxSizing: 'border-box', padding: '0 6px', border: '1px solid var(--border-2)', borderRadius: 6}}
                                                            />
                                                            <span style={{fontSize: 12}}>次</span>
                                                        </div>
                                                    )}
                                                    {cfg?.enabled && (
                                                        <div className="form-hint"
                                                             style={{marginTop: 4}}>
                                                            {!fieldValue || isSystemReadonlyField(field)
                                                                ? (triggerType === 'days' ? '填写该字段的值并保存后生效。' : '')
                                                                : previewText}
                                                            {cfg.status === 'failed' && (
                                                                <span style={{
                                                                    display: 'block',
                                                                    color: '#ef4444',
                                                                    marginTop: 2
                                                                }}>
                                                                    <i className="bi bi-exclamation-triangle-fill"
                                                                       style={{marginRight: 4}}/>
                                                                    上次提醒发送失败{cfg.last_error ? `：${cfg.last_error}` : ''}
                                                                </span>
                                                            )}
                                                            {cfg.status === 'sent' && (
                                                                <span style={{
                                                                    display: 'block',
                                                                    color: '#10b981',
                                                                    marginTop: 2
                                                                }}>
                                                                    <i className="bi bi-check-circle-fill"
                                                                       style={{marginRight: 4}}/>
                                                                    上次提醒已成功发送
                                                                </span>
                                                            )}
                                                        </div>
                                                    )}
                                                </div>
                                            );
                                        })()
                                    )}

                                    {isSystemReadonlyField(field) && (
                                        <div className="form-hint">
                                            {field.name === 'createTime' ? '创建时间由系统在首次入库时自动生成，后续不可修改。'
                                                : field.name === 'creator' ? '创建人由当前登录用户自动写入。'
                                                    : field.name === 'maintainer' ? '维护人由系统自动记录，创建时记录创建人，修改数据时更新为当前用户。'
                                                        : field.name === 'updated_at' ? '更新时间由系统在数据变更时自动更新。'
                                                            : '创建时间由系统在数据入库时自动生成。'}
                                        </div>
                                    )}

                                    {!item && isStatusField(field) && (
                                        <div
                                            className="form-hint">数据状态在新建入库时默认写入为“有效”。</div>
                                    )}

                                    <div
                                        className={field.required || field.unique ? 'form-hint-error' : 'form-hint'}>
                                        字段名：{field.name}
                                        {field.required ? ' · 必填' : ''}
                                        {field.unique ? ' · 唯一' : ''}
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                </div>

                {item && (
                    <div className="modal-section-inverse">
                        <div className="modal-section-title modal-section-title-toggle"
                             onClick={() => setInverseCollapsed((v) => !v)}>
                        <span>
                            <i className={`bi ${inverseCollapsed ? 'bi-chevron-right' : 'bi-chevron-down'}`}
                               style={{marginRight: 6, fontSize: 12}}/>
                            关联信息
                        </span>
                            <span className="modal-section-toggle-extra">
                            {inverseRelations.length > 0 && `${inverseRelations.length} 条`}
                                <i className={`bi ${inverseCollapsed ? 'bi-eye' : 'bi-eye-slash'}`}/>
                        </span>
                        </div>
                        {!inverseCollapsed && (
                            inverseLoading ? (
                                <div className="form-hint">正在加载关联数据...</div>
                            ) : inverseRelations.length === 0 ? (
                                <div className="form-hint">暂无其他模型的数据关联到此实例</div>
                            ) : (
                                <div className="inverse-relation-list">
                                    {inverseRelations.map((rel, idx) => (
                                        <div key={idx} className="inverse-relation-item">
                                            <span
                                                className="inverse-relation-model">{rel.source_model_name}</span>
                                            <span className="inverse-relation-sep">·</span>
                                            <span
                                                className="inverse-relation-field">{rel.source_field_label || rel.source_field_name}</span>
                                            <span className="inverse-relation-sep">→</span>
                                            <span
                                                className="inverse-relation-instance">{rel.source_instance_label}</span>
                                        </div>
                                    ))}
                                </div>
                            )
                        )}
                    </div>
                )}

                <div className="modal-footer">
                    <button className="btn" onClick={onClose} disabled={saving}>取消</button>
                    <button className="btn" onClick={handleSubmit} disabled={saving}>
                        <i className="bi bi-pencil-square"/> {saving ? '保存中...' : '保存实例'}
                    </button>
                </div>
            </div>
        </div>
    );
}

export default function VcManagement() {
    const {user, logout} = useAuth();
    const {theme, toggleTheme} = useTheme();
    const navigate = useNavigate();

    const [allModels, setAllModels] = useState([]);
    const [noPermission, setNoPermission] = useState(null);
    const [perms, setPerms] = useState({read: false, create: false, update: false, delete: false, export: false, relation: false, alert: false, config: false});
    const [selectedModelIds, setSelectedModelIds] = useState([]);
    const [activeTab, setActiveTab] = useState(() => localStorage.getItem('vc_management_active_tab') || '');
    const [loadingModels, setLoadingModels] = useState(true);

    const [instances, setInstances] = useState([]);
    const [loadingInstances, setLoadingInstances] = useState(false);
    const [modelCounts, setModelCounts] = useState({});

    const [search, setSearch] = useState('');
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(() => {
        const saved = parseInt(localStorage.getItem('vc_management_page_size'), 10);
        return Number.isFinite(saved) && saved > 0 ? saved : 15;
    });
    const [enumFilters, setEnumFilters] = useState({});
    const [selectedDisplayFieldNames, setSelectedDisplayFieldNames] = useState([]);
    const [showDisplayFieldPanel, setShowDisplayFieldPanel] = useState(false);

    const [selectedIds, setSelectedIds] = useState(new Set());
    const [relationOptionsMap, setRelationOptionsMap] = useState({});
    const [relationDetail, setRelationDetail] = useState(null);
    const [showConfigModal, setShowConfigModal] = useState(false);
    const [editItem, setEditItem] = useState(null);
    const [showEditModal, setShowEditModal] = useState(false);
    const [deletingSelected, setDeletingSelected] = useState(false);
    const [detailItem, setDetailItem] = useState(null);
    const [showDetailDrawer, setShowDetailDrawer] = useState(false);
    const [expandedJson, setExpandedJson] = useState(null);
    const [jsonCopied, setJsonCopied] = useState(false);

    // 实例权限分配
    const [showAuthModal, setShowAuthModal] = useState(false);
    const [authModalTargets, setAuthModalTargets] = useState([]);
    const [authUsers, setAuthUsers] = useState([]);
    const [authRoles, setAuthRoles] = useState([]);
    const [authGroups, setAuthGroups] = useState([]);
    const [authLoading, setAuthLoading] = useState(false);
    const [authForm, setAuthForm] = useState({
        subject_type: 'user',
        subject_id: '',
        permission_code: 'model-instance:read',
    });

    const openSingleAuthModal = (item) => {
        setAuthModalTargets([item]);
        setAuthForm(prev => ({...prev, subject_id: ''}));
        setShowAuthModal(true);
        loadAuthSubjects();
    };

    const openBatchAuthModal = () => {
        const targets = instances.filter(i => selectedIds.has(i.id));
        if (targets.length === 0) return;
        setAuthModalTargets(targets);
        setAuthForm(prev => ({...prev, subject_id: ''}));
        setShowAuthModal(true);
        loadAuthSubjects();
    };

    const loadAuthSubjects = async () => {
        try {
            const [uRes, rRes, gRes] = await Promise.all([
                api.listUsers().catch(() => []),
                api.listRoles().catch(() => []),
                api.listUserGroups().catch(() => []),
            ]);
            const uList = Array.isArray(uRes) ? uRes : (uRes?.users || uRes?.items || []);
            const rList = Array.isArray(rRes) ? rRes : (rRes?.roles || rRes?.items || []);
            const gList = Array.isArray(gRes) ? gRes : (gRes?.groups || gRes?.items || []);
            setAuthUsers(uList);
            setAuthRoles(rList);
            setAuthGroups(gList);
            if (authForm.subject_type === 'user' && uList.length > 0 && !authForm.subject_id) {
                setAuthForm(prev => ({...prev, subject_id: uList[0].id}));
            }
        } catch (e) {
            console.error('加载授权主体列表失败:', e);
        }
    };

    const handleSaveAuth = async () => {
        if (!authForm.subject_id) {
            alert('请选择授权主体');
            return;
        }
        if (!authModalTargets.length) {
            alert('未选择目标实例');
            return;
        }
        setAuthLoading(true);
        try {
            const payload = {
                resource_type: (selectedModelIds && selectedModelIds[0]) || 'vc',
                resource_ids: authModalTargets.map(t => t.id),
                user_id: authForm.subject_type === 'user' ? authForm.subject_id : '',
                role_id: authForm.subject_type === 'role' ? authForm.subject_id : '',
                group_id: authForm.subject_type === 'group' ? authForm.subject_id : '',
                permission_code: authForm.permission_code,
                effect: 'allow',
            };
            await api.batchCreateResourcePermissions(payload);
            alert(`成功为 ${authModalTargets.length} 条实例分配权限！`);
            setShowAuthModal(false);
        } catch (err) {
            alert('授权失败: ' + (err.message || '未知错误'));
        } finally {
            setAuthLoading(false);
        }
    };

    // 1. 初始化加载全部模型和配置
    const loadData = useCallback(async () => {
        setLoadingModels(true);
        try {
            const [modelsRec, savedModelIdsRes] = await Promise.all([
                api.vcModelDefinitions(),
                api.getSetting('vc_management_model_ids'),
            ]);
            const modelsList = modelsRec || [];
            setAllModels(modelsList);

            let ids = null;
            let localSaved = null;
            try {
                const ls = localStorage.getItem('vc_management_model_ids');
                if (ls) localSaved = JSON.parse(ls);
            } catch (e) {}

            if (Array.isArray(savedModelIdsRes)) {
                ids = savedModelIdsRes;
            } else if (Array.isArray(localSaved)) {
                ids = localSaved;
            }

            // 仅在从未配置过时执行默认智能匹配
            if (ids === null && modelsList.length > 0) {
                const vmRelated = modelsList.filter(m => {
                    const str = `${m.model_id} ${m.name} ${m.category_l1 || ''} ${m.category || ''}`.toUpperCase();
                    return str.includes('VMWARE') || str.includes('VCENTER') || str.includes('VC') || str.includes('虚拟');
                }).map(m => String(m.id));

                ids = vmRelated.length > 0 ? vmRelated : modelsList.slice(0, 3).map(m => String(m.id));
            } else if (!Array.isArray(ids)) {
                ids = [];
            } else {
                ids = ids.map(id => String(id));
            }

            if (Array.isArray(ids) && modelsList.length > 0) {
                const validIds = new Set(modelsList.map(m => String(m.id)));
                const cleaned = ids.filter(id => validIds.has(id));
                // 配置里可能残留已删除模型的 id：顺手回写清理后的列表，
                // 否则每次进页面都会拿陈旧 id 去请求 /api/vc/model-instances（后端 404 模型不存在）
                if (cleaned.length !== ids.length) {
                    try { localStorage.setItem('vc_management_model_ids', JSON.stringify(cleaned)); } catch (e) {}
                    api.saveSetting('vc_management_model_ids', cleaned).catch(() => {});
                }
                ids = cleaned;
            }

            setSelectedModelIds(ids);
            if (ids.length > 0) {
                setActiveTab(prev => (ids.includes(String(prev)) ? String(prev) : ids[0]));
            } else {
                setActiveTab('');
                try { localStorage.removeItem('vc_management_active_tab'); } catch (e) {}
            }
        } catch (e) {
            console.error('加载VC模型数据失败:', e);
        } finally {
            setLoadingModels(false);
        }
    }, []);

    useEffect(() => {
        loadData();
    }, [loadData]);

    useEffect(() => {
        const cmdbBase = getCmdbApiBase();
        const headers = authHeaders();
        const codes = [
            'vc:read', 'vc:create', 'vc:update', 'vc:delete',
            'vc:export', 'vc:relation', 'vc:alert', 'vc:config',
        ];
        Promise.all(codes.map(code =>
            fetch(`${cmdbBase}/api/check-permission?resource_type=vc&resource_id=*&permission=${code}`, {headers})
                .then(r => r.json())
                .then(d => [code, !!d.allowed])
        )).then(results => {
            let readAllowed = false;
            const newPerms = {};
            for (const [code, allowed] of results) {
                const actionKey = code.includes(':') ? code.split(':')[1] : code;
                newPerms[actionKey] = allowed;
                newPerms[code] = allowed;
                if (actionKey === 'read' || code === 'vc:read') readAllowed = allowed;
            }
            setPerms(prev => ({...prev, ...newPerms}));
            setNoPermission(!readAllowed);
        }).catch(() => setNoPermission(false));
    }, []);

    const activeModel = useMemo(() => {
        return allModels.find(m => String(m.id) === String(activeTab)) || null;
    }, [allModels, activeTab]);

    const activeModelTabs = useMemo(() => {
        return selectedModelIds.map(id => allModels.find(m => String(m.id) === String(id))).filter(Boolean);
    }, [selectedModelIds, allModels]);

    // 2. 加载当前 tab 对应的实例数据
    const fetchInstances = useCallback(async () => {
        if (!activeTab) {
            setInstances([]);
            return;
        }
        // activeTab 初始值取自 localStorage，对应模型可能已被删除；
        // 直接请求 /api/vc/model-instances 会被后端判为「模型不存在」返回 404。
        // 因此先等模型列表就绪并校验该模型仍然存在，再拉取实例；不存在时纠正到第一个可用模型。
        if (loadingModels) return;
        if (!allModels.some(m => String(m.id) === String(activeTab))) {
            const fallback = selectedModelIds.find(id => allModels.some(m => String(m.id) === String(id))) || '';
            try {
                if (fallback) localStorage.setItem('vc_management_active_tab', fallback);
                else localStorage.removeItem('vc_management_active_tab');
            } catch (e) {}
            setActiveTab(fallback);
            setInstances([]);
            return;
        }
        setLoadingInstances(true);
        try {
            const cmdbBase = getCmdbApiBase();
            const headers = authHeaders();
            const res = await fetch(`${cmdbBase}/api/vc/model-instances?model_definition_id=${activeTab}&per_page=1000`, {headers}).then(r => r.json());
            const items = res.items || [];
            setInstances(items);
            setModelCounts(prev => ({...prev, [activeTab]: items.length}));
        } catch (e) {
            console.error('加载模型实例失败:', e);
            setInstances([]);
        } finally {
            setLoadingInstances(false);
        }
    }, [activeTab, loadingModels, allModels, selectedModelIds]);

    useEffect(() => {
        fetchInstances();
    }, [fetchInstances]);

    // 预热获取所有选定 tab 的数量
    useEffect(() => {
        if (loadingModels || selectedModelIds.length === 0) return;
        const cmdbBase = getCmdbApiBase();
        const headers = authHeaders();
        const validIds = selectedModelIds.filter(id => allModels.some(m => String(m.id) === String(id)));
        validIds.forEach(mid => {
            fetch(`${cmdbBase}/api/vc/model-instances?model_definition_id=${mid}&per_page=1`, {headers})
                .then(r => r.json())
                .then(res => {
                    if (res && typeof res.total === 'number') {
                        setModelCounts(prev => ({...prev, [mid]: res.total}));
                    }
                })
                .catch(() => {});
        });
    }, [selectedModelIds, allModels, loadingModels]);

    const handleSaveConfig = async (newIds) => {
        const stringIds = (newIds || []).map(id => String(id));
        setSelectedModelIds(stringIds);
        try {
            localStorage.setItem('vc_management_model_ids', JSON.stringify(stringIds));
        } catch (e) {}
        try {
            await api.saveSetting('vc_management_model_ids', stringIds);
        } catch (e) {
            console.error('保存VC模型配置失败:', e);
        }
        if (stringIds.length > 0) {
            if (!stringIds.includes(String(activeTab))) {
                setActiveTab(stringIds[0]);
            }
        } else {
            setActiveTab('');
        }
    };

    // 过滤与分页
    const filteredInstances = useMemo(() => {
        let list = instances;
        const q = search.toLowerCase().trim();
        if (q) {
            list = list.filter(item => {
                const data = item.data || {};
                return Object.values(data).some(val =>
                    val !== undefined && val !== null && String(val).toLowerCase().includes(q)
                );
            });
        }
        Object.entries(enumFilters).forEach(([fieldName, filterVal]) => {
            if (!filterVal) return;
            list = list.filter(item => {
                const v = item.data?.[fieldName];
                return String(v) === String(filterVal);
            });
        });
        return list;
    }, [instances, search, enumFilters]);

    const totalPages = Math.max(1, Math.ceil(filteredInstances.length / pageSize));
    const paginatedInstances = useMemo(() => {
        const start = (page - 1) * pageSize;
        return filteredInstances.slice(start, start + pageSize);
    }, [filteredInstances, page, pageSize]);

    useEffect(() => {
        setPage(1);
        setSelectedIds(new Set());
        setEnumFilters({});
    }, [activeTab, search]);

    useEffect(() => {
        if (activeTab) {
            try { localStorage.setItem('vc_management_active_tab', activeTab); } catch (e) {}
        }
    }, [activeTab]);

    const handleSelectAll = (checked) => {
        if (checked) {
            setSelectedIds(new Set(paginatedInstances.map(i => i.id)));
        } else {
            setSelectedIds(new Set());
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

    const handleSaveInstance = async (formData, id, fieldAlertsPayload) => {
        if (!activeModel) return;
        const extra = fieldAlertsPayload ? {field_alerts: fieldAlertsPayload} : {};
        if (id) {
            await api.updateVcInstance(id, {model_definition_id: activeModel.id, data: formData, ...extra});
        } else {
            await api.createVcInstance({model_definition_id: activeModel.id, data: formData, ...extra});
        }
        await fetchInstances();
    };

    const handleDeleteInstance = async (id) => {
        if (!confirm('确定要删除这条数据吗？')) return;
        try {
            await api.deleteVcInstance(id);
            await fetchInstances();
        } catch (err) {
            alert('删除失败: ' + (err.message || '未知错误'));
        }
    };

    const handleRelationClick = async (field, value, optionLabels) => {
        if (!value) return;
        const targetModelId = field.relation?.model_id || '';
        const targetModel = allModels.find((m) => String(m.id) === String(targetModelId)) || null;
        if (optionLabels && optionLabels.length > 1) {
            setRelationDetail({instance: null, targetModel, fieldName: field.label || field.name, optionLabels});
            return;
        }
        try {
            const instance = await api.getVcInstance(value);
            setRelationDetail({instance, targetModel, fieldName: field.label || field.name, optionLabels: null});
        } catch (e) {
            alert('加载关联实例失败: ' + (e.message || e));
        }
    };

    const handleExpandJson = (field, value) => {
        setJsonCopied(false);
        setExpandedJson({field: field.label || field.name, value});
    };

    const handleCloseExpandJson = () => {
        setExpandedJson(null);
        setJsonCopied(false);
    };

    const handleBatchDelete = async () => {
        if (selectedIds.size === 0) return;
        if (!confirm(`确定要删除选中的 ${selectedIds.size} 条记录吗？`)) return;
        setDeletingSelected(true);
        try {
            await api.batchDeleteVcInstances(Array.from(selectedIds));
            setSelectedIds(new Set());
            await fetchInstances();
        } catch (err) {
            alert('批量删除失败: ' + (err.message || '未知错误'));
        } finally {
            setDeletingSelected(false);
        }
    };

    const handleExportExcel = async () => {
        if (!activeModel) return;
        if (!window.confirm(`将导出「${activeModel.name || 'VC'}」当前筛选结果（共 ${filteredInstances.length} 条）为 Excel 文件，是否继续？`)) return;
        const XLSX = await import('xlsx-js-style');
        const wb = XLSX.utils.book_new();

        const fields = columns;
        const headers = fields.map(f => (f.required || f.unique ? '*' : '') + (f.label || f.name));
        const rows = [
            headers,
            ...filteredInstances.map(item => {
                const d = item.data || {};
                return fields.map(f => {
                    const v = d[f.name];
                    if (v === undefined || v === null) return '';
                    if (f.type === 'boolean') return v ? '是' : '否';
                    return typeof v === 'object' ? JSON.stringify(v) : v;
                });
            })
        ];

        const ws = XLSX.utils.aoa_to_sheet(rows);
        ws['!cols'] = headers.map(h => ({wch: Math.max(String(h).length * 2, 16)}));
        for (let i = 0; i < headers.length; i++) {
            const ref = XLSX.utils.encode_cell({r: 0, c: i});
            if (ws[ref]) {
                ws[ref].s = {font: {bold: true, color: {rgb: 'FF0000'}}};
            }
        }
        XLSX.utils.book_append_sheet(wb, ws, 'Sheet1');
        XLSX.writeFile(wb, `${activeModel.name || 'VC管理数据'}.xlsx`);
    };

    const columns = useMemo(() => {
        if (!activeModel) return [];
        const allFields = (activeModel.fields || []).filter(f => f && f.name);
        const systemFieldNames = new Set(['status', 'createtime', 'create_time', 'creator', 'updated_at', 'created_at', 'maintainer']);
        const businessFields = allFields.filter(f => !systemFieldNames.has(f.name.toLowerCase()));
        const systemFields = allFields.filter(f => systemFieldNames.has(f.name.toLowerCase()));
        return [...businessFields, ...systemFields];
    }, [activeModel]);

    const visibleFields = useMemo(() => {
        if (!activeModel) return [];
        const allFields = (activeModel.fields || []).filter(f => f && f.name);
        const systemRank = (name) => {
            const n = String(name || '').toLowerCase();
            if (n === 'status') return 0;
            if (n === 'createtime' || n === 'create_time' || n === 'created_at') return 1;
            if (n === 'updated_at') return 2;
            if (n === 'creator') return 3;
            return -1;
        };
        const hasUpdatedAt = allFields.some(f => f.name === 'updated_at');
        const sysUpdatedAt = {
            id: 'system-updated_at',
            name: 'updated_at',
            label: '更新时间',
            type: 'datetime',
            required: false,
            unique: false,
        };
        const businessFields = allFields.filter(f => systemRank(f.name) < 0);
        const systemFields = allFields
            .filter(f => systemRank(f.name) >= 0)
            .sort((a, b) => systemRank(a.name) - systemRank(b.name));
        return [...businessFields, ...systemFields, ...(hasUpdatedAt ? [] : [sysUpdatedAt])];
    }, [activeModel]);

    const defaultDisplayFields = useMemo(() => {
        if (!activeModel) return columns;
        const statusField = visibleFields.find((field) => field.name === 'status') || null;
        const systemFieldNames = new Set(['status', 'createTime', 'creator', 'updated_at', 'created_at', 'maintainer']);
        const nonSystemFields = visibleFields.filter((field) => !systemFieldNames.has(field.name));
        const sortedNonSystemFields = [...nonSystemFields].sort((a, b) => {
            const aScore = (a.unique ? 2 : 0) + (a.required ? 1 : 0);
            const bScore = (b.unique ? 2 : 0) + (b.required ? 1 : 0);
            return bScore - aScore;
        });
        if (!statusField) {
            return sortedNonSystemFields.slice(0, 5);
        }
        return [statusField, ...sortedNonSystemFields.slice(0, 4)];
    }, [activeModel, visibleFields, columns]);

    const activeDisplayFields = useMemo(() => {
        const selectedFields = visibleFields.filter((field) => selectedDisplayFieldNames.includes(field.name));
        return selectedFields.length > 0 ? selectedFields : defaultDisplayFields;
    }, [selectedDisplayFieldNames, visibleFields, defaultDisplayFields]);

    const primaryFieldName = useMemo(() => {
        if (!activeModel) return null;
        const allFields = (activeModel.fields || []).filter(f => f && f.name);
        const systemFieldNames = new Set(['status', 'createtime', 'create_time', 'creator', 'updated_at', 'created_at', 'maintainer']);
        const businessFields = allFields.filter(f => !systemFieldNames.has(f.name.toLowerCase()));
        const pField = businessFields.find(f => f.required && f.unique) || businessFields.find(f => f.unique) || businessFields.find(f => f.required) || businessFields[0];
        return pField ? pField.name : null;
    }, [activeModel]);

    const handleToggleDisplayField = (fieldName) => {
        setSelectedDisplayFieldNames((prev) => {
            if (prev.includes(fieldName)) {
                if (prev.length === 1) return prev;
                return prev.filter((item) => item !== fieldName);
            }
            return [...prev, fieldName];
        });
    };

    const handleSelectAllDisplayFields = () => {
        setSelectedDisplayFieldNames(visibleFields.map((field) => field.name));
    };

    const handleResetDisplayFields = () => {
        setSelectedDisplayFieldNames(defaultDisplayFields.map((field) => field.name));
    };

    useEffect(() => {
        if (!activeModel) return;
        let all = {};
        try { all = localStorage.getItem('vc_management_display_fields') ? JSON.parse(localStorage.getItem('vc_management_display_fields')) : {}; } catch (e) { all = {}; }
        const savedFields = all[activeModel.id];
        if (Array.isArray(savedFields) && savedFields.length > 0) {
            setSelectedDisplayFieldNames(savedFields);
        } else {
            setSelectedDisplayFieldNames(defaultDisplayFields.map((field) => field.name));
        }
    }, [activeModel?.id]);

    useEffect(() => {
        if (!activeModel) return;
        let all = {};
        try { all = localStorage.getItem('vc_management_display_fields') ? JSON.parse(localStorage.getItem('vc_management_display_fields')) : {}; } catch (e) { all = {}; }
        all[activeModel.id] = selectedDisplayFieldNames;
        localStorage.setItem('vc_management_display_fields', JSON.stringify(all));
    }, [selectedDisplayFieldNames, activeModel?.id]);

    useEffect(() => {
        if (!showDisplayFieldPanel) return;
        const handleClickOutside = (e) => {
            if (e.target.closest && !e.target.closest('.model-instance-display-fields-panel') && !e.target.closest('.idc-btn')) {
                setShowDisplayFieldPanel(false);
            }
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, [showDisplayFieldPanel]);

    useEffect(() => {
        const relationFields = columns.filter(field => field.type === 'relation' && field.relation?.model_id);
        if (relationFields.length === 0) {
            setRelationOptionsMap({});
            return;
        }
        let ignore = false;
        const loadRelationOptions = async () => {
            const results = await Promise.allSettled(relationFields.map(async (field) => {
                const targetModelId = field.relation.model_id;
                const displayField = (field.relation?.display_field || '').trim();
                const response = await api.vcRelationOptions(targetModelId, activeModel?.id, field.name, '', displayField);
                return [`${field.name}_${targetModelId}`, response?.options || []];
            }));
            if (ignore) return;
            const resolved = {};
            for (const result of results) {
                if (result.status === 'fulfilled') {
                    const [key, options] = result.value;
                    resolved[key] = options;
                } else {
                    console.warn('VC关联模型选项加载失败:', result.reason);
                }
            }
            setRelationOptionsMap(resolved);
        };
        loadRelationOptions();
        return () => { ignore = true; };
    }, [columns, activeModel?.id]);

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="VC管理"
                    subtitle="vCenter / 虚拟化资产"
                    brandIcon="bi bi-cloud-arrow-up"
                    username={user?.username}
                    onLogout={logout}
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
                title="VC管理"
                subtitle="vCenter / 虚拟化资产"
                brandIcon="bi bi-cloud-arrow-up"
                featureName="VC管理"
                message="您没有访问VC管理的权限，请联系管理员"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={logout}
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="VC管理"
                subtitle="vCenter / 虚拟化资产"
                brandIcon="bi bi-cloud-arrow-up"
                username={user?.username}
                onLogout={logout}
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
                    {/* 顶部标题与操作栏 */}
                    <div className="idc-header">
                        <div className="idc-header-left">
                            <h1> VC管理</h1>
                            <p style={{margin: '0px', color: 'var(--text-3)', fontSize: '14px'}}>虚拟化资源管理</p>
                        </div>
                        <div className="idc-header-right">
                            <div className="idc-search" style={{marginRight: 0, height: 28, maxHeight: 28, boxSizing: 'border-box', borderRadius: 5, padding: '0 8px', display: 'inline-flex', alignItems: 'center', gap: '0.4rem'}}>
                                <i className="bi bi-search" style={{fontSize: '0.82rem'}}/>
                                <input
                                    type="text"
                                    placeholder="搜索当前列表数据..."
                                    value={search}
                                    onChange={(e) => setSearch(e.target.value)}
                                    style={{height: 24, lineHeight: '24px', fontSize: '0.82rem', padding: 0, margin: 0, border: 'none', outline: 'none', background: 'transparent'}}
                                />
                                {search && (
                                    <button
                                        className="idc-search-clear"
                                        onClick={() => setSearch('')}
                                        style={{background: 'none', border: 'none', cursor: 'pointer', color: 'var(--text-3)', padding: 0, display: 'flex', alignItems: 'center'}}
                                    >
                                        <i className="bi bi-x-circle-fill"/>
                                    </button>
                                )}
                            </div>
                            <button
                                className="idc-btn"
                                onClick={() => setShowConfigModal(true)}
                                title={perms.config ? '配置在此显示的 Tab 模型' : '没有配置权限'}
                                disabled={!perms.config}
                                style={!perms.config ? {opacity: 0.4, cursor: 'not-allowed'} : undefined}
                            >
                                <i className="bi bi-gear"/> 数据源
                            </button>
                            {activeModel && (
                                <>
                                    <div style={{position: 'relative'}}>
                                        <button
                                            className="idc-btn"
                                            onClick={() => setShowDisplayFieldPanel((prev) => !prev)}
                                            title="选择要展示的字段"
                                        >
                                            <i className="bi bi-columns-gap"/> 展示字段（{activeDisplayFields.length}/{visibleFields.length}）
                                        </button>
                                        {showDisplayFieldPanel && (
                                            <div className="model-instance-display-fields-panel"
                                                 style={{position: 'absolute', right: 0, top: '100%', zIndex: 50}}>
                                                <div className="model-instance-display-fields-actions">
                                                    <button className="btn btn-link model-instance-clear-btn"
                                                            type="button"
                                                            onClick={handleSelectAllDisplayFields}>
                                                        全选
                                                    </button>
                                                    <button className="btn btn-link model-instance-clear-btn"
                                                            type="button"
                                                            onClick={handleResetDisplayFields}>
                                                        显示默认字段
                                                    </button>
                                                </div>
                                                <div className="model-instance-display-fields-list">
                                                    {visibleFields.map((field) => {
                                                        const checked = selectedDisplayFieldNames.includes(field.name);
                                                        const isOnlyOneSelected = checked && selectedDisplayFieldNames.length === 1;
                                                        return (
                                                            <label key={field.id || field.name}
                                                                   className="model-instance-display-field-option">
                                                                <input
                                                                    type="checkbox"
                                                                    checked={checked}
                                                                    disabled={isOnlyOneSelected}
                                                                    onChange={() => handleToggleDisplayField(field.name)}
                                                                />
                                                                <span>{field.label || field.name}</span>
                                                            </label>
                                                        );
                                                    })}
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                    <button
                                        className="idc-btn idc-btn-primary"
                                        onClick={() => {
                                            setEditItem(null);
                                            setShowEditModal(true);
                                        }}
                                        disabled={!perms.create}
                                        style={!perms.create ? {opacity: 0.4, cursor: 'not-allowed'} : undefined}
                                        title={!perms.create ? '没有新增权限' : ''}
                                    >
                                        <i className="bi bi-plus-lg"/> 新增{activeModel.name}
                                    </button>
                                    <button
                                        className="idc-btn"
                                        onClick={handleExportExcel}
                                        title={perms.export ? '导出 Excel' : '没有导出权限'}
                                        disabled={!perms.export}
                                        style={!perms.export ? {opacity: 0.4, cursor: 'not-allowed'} : undefined}
                                    >
                                        <i className="bi bi-download"/> 导出
                                    </button>
                                </>
                            )}
                            {selectedIds.size > 0 && (
                                <>
                                    <button
                                        className="idc-btn"
                                        onClick={openBatchAuthModal}
                                        title="批量分配实例权限"
                                    >
                                        <i className="bi bi-shield-lock"/> 批量授权 ({selectedIds.size})
                                    </button>
                                    <button
                                        className="idc-btn idc-btn-danger"
                                        onClick={handleBatchDelete}
                                        disabled={deletingSelected || !perms.delete}
                                        style={!perms.delete ? {opacity: 0.4, cursor: 'not-allowed'} : undefined}
                                        title={!perms.delete ? '没有删除权限' : ''}
                                    >
                                        <i className="bi bi-trash"/> 批量删除 ({selectedIds.size})
                                    </button>
                                </>
                            )}
                        </div>
                    </div>

                    {/* 类似机房管理的 idc-tabs 栏 */}
                <div className="idc-tabs">
                    {activeModelTabs.map(m => {
                        const count = modelCounts[m.id] !== undefined ? modelCounts[m.id] : '—';
                        return (
                            <button
                                key={m.id}
                                className={`idc-tab ${activeTab === m.id ? 'active' : ''}`}
                                onClick={() => setActiveTab(m.id)}
                            >
                                <i className={`bi ${m.icon || 'bi-box'}`}/> {m.name}
                                <span className="idc-tab-count">{count}</span>
                            </button>
                        );
                    })}

                    <button
                        className="idc-tab"
                        style={{
                            border: '1px dashed var(--text-3)',
                            color: 'var(--text-3)',
                            padding: '0 12px',
                            height: 28,
                            lineHeight: '26px',
                            fontSize: 12,
                            borderRadius: 4,
                            margin: '0 4px',
                            alignSelf: 'center',
                            boxSizing: 'border-box'
                        }}
                        onClick={() => setShowConfigModal(true)}
                        title="添加或移除 Tab 模型"
                    >
                        <i className="bi bi-plus-circle"/> 自定义模型
                    </button>
                </div>

                {/* 数据表格面板 */}
                <div className="idc-main-area" style={{flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column'}}>
                    {loadingModels ? (
                        <div className="empty-state" style={{flex: 1}}>
                            <div className="empty-icon"><i className="bi bi-hourglass-split"/></div>
                            <p>正在加载模型配置...</p>
                        </div>
                    ) : !activeModel ? (
                        <div className="empty-state" style={{flex: 1}}>
                            <div className="empty-icon"><i className="bi bi-cloud-slash"/></div>
                            <p>尚未选择或配置任何展示模型</p>
                            <div style={{marginTop: 16}}>
                                <button className="btn btn-default" onClick={() => setShowConfigModal(true)} disabled={!perms.config}>
                                    <i className="bi bi-plus-circle"/> 立即配置模型
                                </button>
                            </div>
                        </div>
                    ) : loadingInstances ? (
                        <div className="empty-state" style={{flex: 1}}>
                            <div className="empty-icon"><i className="bi bi-hourglass-split"/></div>
                            <p>正在加载 {activeModel.name} 实例数据...</p>
                        </div>
                    ) : filteredInstances.length === 0 ? (
                        <div className="empty-state" style={{flex: 1}}>
                            <div className="empty-icon"><i className="bi bi-inbox"/></div>
                            <p>{search ? '未找到符合条件的数据' : `暂无 ${activeModel.name} 数据`}</p>
                            {!search && (
                                <div style={{marginTop: 16}}>
                                    <button
                                        className="btn btn-default"
                                        onClick={() => {
                                            setEditItem(null);
                                            setShowEditModal(true);
                                        }}
                                        disabled={!perms.create}
                                    >
                                        <i className="bi bi-plus-lg"/> 新增第一条数据
                                    </button>
                                </div>
                            )}
                        </div>
                    ) : (
                        <div className="idc-table-card" style={{display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0}}>
                            <div className="idc-table-wrap">
                                <table className="idc-table">
                                    <thead>
                                        <tr>
                                            <th style={{width: 36, textAlign: 'center'}}>
                                                <input
                                                    type="checkbox"
                                                    checked={
                                                        paginatedInstances.length > 0 &&
                                                        paginatedInstances.every(item => selectedIds.has(item.id))
                                                    }
                                                    onChange={(e) => handleSelectAll(e.target.checked)}
                                                />
                                            </th>
                                            {activeDisplayFields.map(col => (                                                <th key={col.name} style={{minWidth: 80}}>
                                                    <span className="instance-th-wrap">
                                                        <span>{col.label || col.name}</span>
                                                        {(col.type === 'enum' || (col.enum_options && col.enum_options.length > 0)) && (
                                                            <EnumColumnFilter
                                                                field={col}
                                                                value={enumFilters[col.name] || ''}
                                                                onChange={(val) => setEnumFilters({...enumFilters, [col.name]: val})}
                                                            />
                                                        )}
                                                    </span>
                                                </th>
                                            ))}
                                            <th className="idc-th-actions" style={{width: 140, textAlign: 'center'}}>操作</th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {paginatedInstances.map((item) => {
                                            const isSelected = selectedIds.has(item.id);
                                            const d = item.data || {};
                                            return (
                                                <tr key={item.id} className={isSelected ? 'is-selected' : ''}>
                                                    <td className="instance-col-checkbox">
                                                        <input
                                                            type="checkbox"
                                                            checked={isSelected}
                                                            onChange={() => handleToggleSelect(item.id)}
                                                        />
                                                    </td>
                                                    {activeDisplayFields.map((col, colIdx) => {
                                                        const val = getInstanceFieldValue(item, col);
                                                        const isSystem = ['status', 'createtime', 'create_time', 'creator', 'updated_at', 'created_at'].includes(col.name.toLowerCase());
                                                        if (primaryFieldName && col.name === primaryFieldName) {
                                                            const primaryText = getTableCellDisplayValue(col, val, relationOptionsMap, item);
                                                            return (
                                                                <td
                                                                    key={col.name}
                                                                    className="instance-col-primary"
                                                                    onClick={() => {
                                                                        setDetailItem(item);
                                                                        setShowDetailDrawer(true);
                                                                    }}
                                                                    style={{cursor: 'pointer'}}
                                                                    title="点击查看详情"
                                                                >
                                                                    <div className="instance-primary-cell">
                                                                        <div className="instance-primary-text-block">
                                                                            <div style={{
                                                                                display: 'inline-flex',
                                                                                alignItems: 'center',
                                                                                gap: 0,
                                                                                minWidth: 0,
                                                                                maxWidth: '100%'
                                                                            }}>
                                                                                <strong title={primaryText}>{primaryText}</strong>
                                                                                {instanceHasFieldAlert(item, col) && renderFieldAlertIcon(col, item)}
                                                                            </div>
                                                                        </div>
                                                                    </div>
                                                                </td>
                                                            );
                                                        }
                                                        const isClickable = !isSystem && (Boolean(col.required) || Boolean(col.unique) || colIdx === 0);
                                                        const cellContent = renderCellContent(col, val, item.id, relationOptionsMap, item, handleRelationClick, handleExpandJson);
                                                        return (
                                                            <td
                                                                key={col.name}
                                                                onClick={isClickable ? () => {
                                                                    setDetailItem(item);
                                                                    setShowDetailDrawer(true);
                                                                } : undefined}
                                                                style={isClickable ? {cursor: 'pointer'} : undefined}
                                                                title={isClickable ? '点击查看详情' : undefined}
                                                            >
                                                                <div style={{display: 'inline-flex', alignItems: 'center', gap: 4}}>
                                                                    {cellContent}
                                                                    {instanceHasFieldAlert(item, col) && renderFieldAlertIcon(col, item)}
                                                                </div>
                                                            </td>
                                                        );
                                                    })}
                                                    <td className="instance-col-actions">
                                                        <div className="instance-row-actions">
                                                            <button
                                                                className="idc-btn idc-btn-sm"
                                                                title={perms.update ? '编辑实例' : '没有编辑权限'}
                                                                onClick={() => {
                                                                    setEditItem(item);
                                                                    setShowEditModal(true);
                                                                }}
                                                                disabled={!perms.update}
                                                                style={!perms.update ? {opacity: 0.4, cursor: 'not-allowed'} : undefined}
                                                            >
                                                                <i className="bi bi-pencil-square"/>
                                                            </button>
                                                            <button
                                                                className="idc-btn idc-btn-sm"
                                                                title="分配权限"
                                                                onClick={() => openSingleAuthModal(item)}
                                                            >
                                                                <i className="bi bi-shield-lock" style={{color: 'rgb(99, 102, 241)'}}/>
                                                            </button>
                                                            <button
                                                                className="idc-btn idc-btn-sm"
                                                                title="实例拓扑"
                                                                onClick={() => navigate(`/model-relation-topology?instanceId=${item.id}&modelId=${activeModel?.id}`)}
                                                            >
                                                                <i className="bi bi-bounding-box"/>
                                                            </button>
                                                            <button
                                                                className="idc-btn idc-btn-sm idc-btn-danger"
                                                                title={perms.delete ? '删除实例' : '没有删除权限'}
                                                                onClick={() => handleDeleteInstance(item.id)}
                                                                disabled={!perms.delete}
                                                                style={!perms.delete ? {opacity: 0.4, cursor: 'not-allowed'} : undefined}
                                                            >
                                                                <i className="bi bi-trash"/>
                                                            </button>
                                                        </div>
                                                    </td>
                                                </tr>
                                            );
                                        })}
                                    </tbody>
                                </table>
                            </div>

                            {/* 分页条 */}
                            <div className="pagination idc-fixed-pagination">
                                <span className="pagination-info">共 {filteredInstances.length} 条，第 {page}/{totalPages} 页</span>
                                <div className="pagination-size-group">
                                    <span className="pagination-size-label">每页</span>
                                    <select
                                        className="pagination-size-select"
                                        value={pageSize}
                                        onChange={e => {
                                            const val = Number(e.target.value);
                                            localStorage.setItem('vc_management_page_size', String(val));
                                            setPageSize(val);
                                            setPage(1);
                                        }}
                                    >
                                        {[10, 15, 30, 50, 100].map(s => <option key={s} value={s}>{s}</option>)}
                                    </select>
                                    <span className="pagination-size-label">条</span>
                                </div>
                                <button className="pagination-btn" disabled={page <= 1}
                                        onClick={() => setPage(p => Math.max(1, p - 1))}>
                                    <i className="bi bi-chevron-left"/> 上一页
                                </button>
                                <button className="pagination-btn" disabled={page >= totalPages}
                                        onClick={() => setPage(p => Math.min(totalPages, p + 1))}>
                                    下一页 <i className="bi bi-chevron-right"/>
                                </button>
                            </div>
                        </div>
                    )}
                </div>
                </div>
            </div>

            {/* 模型选择配置弹窗 */}
            <VcModelConfigModal
                show={showConfigModal}
                onClose={() => setShowConfigModal(false)}
                models={allModels}
                selectedModelIds={selectedModelIds}
                onSave={handleSaveConfig}
            />

            {/* 新增 / 编辑模型实例弹窗 */}
            <VcInstanceEditModal
                show={showEditModal}
                onClose={() => setShowEditModal(false)}
                model={activeModel}
                item={editItem}
                onSave={handleSaveInstance}
                relationOptionsMap={relationOptionsMap}
            />

            {/* 实例详情抽屉 */}
            <VcInstanceDetailDrawer
                show={showDetailDrawer}
                onClose={() => {
                    setShowDetailDrawer(false);
                    setDetailItem(null);
                }}
                item={detailItem}
                instance={detailItem}
                model={activeModel}
                models={allModels}
                onEdit={(item) => {
                    setShowDetailDrawer(false);
                    setEditItem(item);
                    setShowEditModal(true);
                }}
            />

            {/* 关联实例详情抽屉 */}
            <VcRelationDetailDrawer
                relationDetail={relationDetail}
                setRelationDetail={setRelationDetail}
                relationOptionsMap={relationOptionsMap}
            />

            {/* 完整字段内容弹窗 */}
            {expandedJson && (
                <div className="modal-overlay" onClick={handleCloseExpandJson}>
                    <div className="modal-box json-expand-modal"
                         onClick={(event) => event.stopPropagation()}>
                        <div className="modal-accent"/>
                        <div className="modal-header">
                            <div className="modal-title-group">
                                <span className="modal-icon"><i className="bi bi-card-list"/></span>
                                <div>
                                    <h3 className="modal-title">{expandedJson.field}</h3>
                                    <div className="modal-subtitle">完整字段内容</div>
                                </div>
                            </div>
                            <button className="modal-close" onClick={handleCloseExpandJson}>✕</button>
                        </div>
                        <div className="modal-body json-expand-body">
                            <pre
                                className="json-expand-content">{typeof expandedJson.value === 'string' ? expandedJson.value : JSON.stringify(expandedJson.value, null, 2)}</pre>
                        </div>
                        <div className="modal-footer">
                            <button className="btn" onClick={() => {
                                const text = typeof expandedJson.value === 'string' ? expandedJson.value : JSON.stringify(expandedJson.value, null, 2);
                                navigator.clipboard.writeText(text).then(() => {
                                    setJsonCopied(true);
                                    setTimeout(() => setJsonCopied(false), 1500);
                                });
                            }}>{jsonCopied ? '已复制' :
                                <span><i className="bi bi-clipboard"/> 复制内容</span>}</button>
                            <button className="btn" onClick={handleCloseExpandJson}>关闭</button>
                        </div>
                    </div>
                </div>
            )}

            {/* 实例权限分配弹窗 */}
            {showAuthModal && (
                <div className="modal-overlay" onClick={() => setShowAuthModal(false)}>
                    <div className="modal-box modal-default" style={{maxWidth: 560}} onClick={e => e.stopPropagation()}>
                        <div className="modal-accent" />
                        <div className="modal-header">
                            <div className="modal-title-group">
                                <span className="modal-icon"><i className="bi bi-shield-lock" /></span>
                                <h3 className="modal-title">实例权限分配 ({authModalTargets.length} 条)</h3>
                            </div>
                            <button className="modal-close" onClick={() => setShowAuthModal(false)}>✕</button>
                        </div>
                        <div className="modal-body">
                            <div style={{minWidth: 420}}>
                                <div style={{marginBottom: 16, padding: '10px 14px', background: 'var(--surface-2)', border: '1px solid var(--border-2)', borderRadius: 8, fontSize: 13, color: 'var(--text-2)'}}>
                                    目标实例：<strong>{authModalTargets.map(t => t.name || t.id).slice(0, 3).join(', ')}{authModalTargets.length > 3 ? ` 等 ${authModalTargets.length} 条` : ''}</strong>
                                </div>
                                <div style={{marginBottom: 14}}>
                                    <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 8}}>主体类型</label>
                                    <div style={{display: 'flex', gap: 20, alignItems: 'center'}}>
                                        <label style={{display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer', margin: 0, textTransform: 'none', letterSpacing: 'normal'}}>
                                            <input
                                                type="radio"
                                                name="vc_auth_sub_type"
                                                checked={authForm.subject_type === 'user'}
                                                onChange={() => setAuthForm(prev => ({...prev, subject_type: 'user', subject_id: authUsers[0]?.id || ''}))}
                                                style={{width: 'auto', margin: 0}}
                                            />
                                            <span>用户</span>
                                        </label>
                                        <label style={{display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer', margin: 0, textTransform: 'none', letterSpacing: 'normal'}}>
                                            <input
                                                type="radio"
                                                name="vc_auth_sub_type"
                                                checked={authForm.subject_type === 'role'}
                                                onChange={() => setAuthForm(prev => ({...prev, subject_type: 'role', subject_id: authRoles[0]?.id || ''}))}
                                                style={{width: 'auto', margin: 0}}
                                            />
                                            <span>角色</span>
                                        </label>
                                        <label style={{display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer', margin: 0, textTransform: 'none', letterSpacing: 'normal'}}>
                                            <input
                                                type="radio"
                                                name="vc_auth_sub_type"
                                                checked={authForm.subject_type === 'group'}
                                                onChange={() => setAuthForm(prev => ({...prev, subject_type: 'group', subject_id: authGroups[0]?.id || ''}))}
                                                style={{width: 'auto', margin: 0}}
                                            />
                                            <span>用户组</span>
                                        </label>
                                    </div>
                                </div>

                                <div className="form-group" style={{marginBottom: 14}}>
                                    <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>选择主体</label>
                                    <select
                                        className="form-control"
                                        value={authForm.subject_id}
                                        onChange={e => setAuthForm(prev => ({...prev, subject_id: e.target.value}))}
                                        style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-color, #cbd5e1)'}}
                                    >
                                        <option value="">-- 请选择 --</option>
                                        {authForm.subject_type === 'user' && authUsers.map(u => (
                                            <option key={u.id} value={u.id}>{u.username}{u.display_name ? ` (${u.display_name})` : ''}</option>
                                        ))}
                                        {authForm.subject_type === 'role' && authRoles.map(r => (
                                            <option key={r.id} value={r.id}>{r.name}{r.description ? ` (${r.description})` : ''}</option>
                                        ))}
                                        {authForm.subject_type === 'group' && authGroups.map(g => (
                                            <option key={g.id} value={g.id}>{g.name}{g.description ? ` (${g.description})` : ''}</option>
                                        ))}
                                    </select>
                                </div>

                                <div className="form-group" style={{marginBottom: 20}}>
                                    <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>赋予权限</label>
                                    <select
                                        className="form-control"
                                        value={authForm.permission_code}
                                        onChange={e => setAuthForm(prev => ({...prev, permission_code: e.target.value}))}
                                        style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-color, #cbd5e1)'}}
                                    >
                                        <option value="model-instance:read">只读查看 (model-instance:read)</option>
                                        <option value="model-instance:update">可编辑/更新 (model-instance:update)</option>
                                        <option value="model-instance:delete">可删除 (model-instance:delete)</option>
                                    </select>
                                </div>

                                <div style={{display: 'flex', justifyContent: 'flex-end', gap: 10}}>
                                    <button className="btn btn-default" onClick={() => setShowAuthModal(false)}>取消</button>
                                    <button className="btn btn-default" onClick={handleSaveAuth} disabled={authLoading}>
                                        {authLoading ? '保存中...' : '确定授权'}
                                    </button>
                                </div>
                            </div>
                        </div>
                    </div>
                </div>
            )}
            </div>
        </div>
    );
}
