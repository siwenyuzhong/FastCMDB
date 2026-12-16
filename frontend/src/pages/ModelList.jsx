import React, {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {Navigate, useNavigate, useSearchParams} from 'react-router-dom';
import {api, getStoredAuthToken} from '../api';
import {getCmdbApiBase} from '../config';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import Modal from '../components/Modal';
import NoPermissionPage from '../components/NoPermissionPage';
import {
    buildRelationAnchor,
    exportFieldForPortability,
    exportModelMetaForPortability,
    normalizeImportedModelMeta,
    normalizeImportedRelationRefs,
    toArrayValue
} from '../modelPortability';
import feishuIcon from '../img/feishu.png';
import dingtalkIcon from '../img/dingding.png';

const NOTIFY_TYPE_LABELS = {
    internal_message: '站内信',
    email: '邮件',
    wechat: '企业微信',
    feishu: '飞书',
    dingtalk: '钉钉',
    webhook: 'Webhook',
};

function NotifyTypeIcon({type, size = 14}) {
    if (type === 'internal_message' || type === 'internal-message') return <i className="bi bi-megaphone-fill" style={{fontSize: size}}/>;
    if (type === 'email') return <i className="bi bi-envelope" style={{fontSize: size, color: '#3b82f6'}}/>;
    if (type === 'wechat') return <i className="bi bi-wechat" style={{fontSize: size, color: '#22c55e'}}/>;
    if (type === 'feishu') return <img src={feishuIcon} alt="飞书" style={{width: size, height: size}}/>;
    if (type === 'dingtalk') return <img src={dingtalkIcon} alt="钉钉" style={{width: size, height: size}}/>;
    return <i className="bi bi-plug" style={{fontSize: size, color: 'var(--text-3)'}}/>;
}

function SearchableSelect({value, options, onChange, placeholder = '请选择...', emptyLabel = '清除选择', disabled = false, width, portal = false}) {
    const [open, setOpen] = useState(false);
    const [searchText, setSearchText] = useState('');
    const searchInputRef = useRef(null);
    const ref = useRef(null);
    const panelRef = useRef(null);
    const [panelStyle, setPanelStyle] = useState(null);

    // portal 模式：面板渲染到 body 上（fixed 定位），可完整浮出弹窗/滚动容器之上，不被裁切
    const updatePanelPos = useCallback(() => {
        if (!ref.current) return;
        const rect = ref.current.getBoundingClientRect();
        const spaceBelow = window.innerHeight - rect.bottom - 12;
        const spaceAbove = rect.top - 12;
        const openUp = spaceBelow < 160 && spaceAbove > spaceBelow;
        setPanelStyle({
            position: 'fixed',
            left: rect.left,
            width: rect.width,
            top: openUp ? undefined : rect.bottom + 4,
            bottom: openUp ? window.innerHeight - rect.top + 4 : undefined,
            maxHeight: Math.max(160, Math.min(260, openUp ? spaceAbove : spaceBelow)),
            zIndex: 2000,
        });
    }, []);

    useEffect(() => {
        if (!open) return;
        setSearchText('');
        const timer = setTimeout(() => searchInputRef.current && searchInputRef.current.focus(), 50);
        if (portal) updatePanelPos();
        const handleClickOutside = (e) => {
            if (ref.current && ref.current.contains(e.target)) return;
            if (panelRef.current && panelRef.current.contains(e.target)) return;
            setOpen(false);
        };
        document.addEventListener('mousedown', handleClickOutside);
        const reposition = () => updatePanelPos();
        if (portal) {
            window.addEventListener('scroll', reposition, true);
            window.addEventListener('resize', reposition);
        }
        return () => {
            clearTimeout(timer);
            document.removeEventListener('mousedown', handleClickOutside);
            if (portal) {
                window.removeEventListener('scroll', reposition, true);
                window.removeEventListener('resize', reposition);
            }
        };
    }, [open, portal, updatePanelPos]);

    const selectedOption = options.find((o) => String(o.value) === String(value));
    const displayText = selectedOption ? selectedOption.label : '';

    const filteredOptions = useMemo(() => {
        if (!searchText.trim()) return options;
        const q = searchText.trim().toLowerCase();
        return options.filter((o) =>
            o.label.toLowerCase().includes(q) || String(o.value).toLowerCase().includes(q)
        );
    }, [options, searchText]);

    const panel = (
        <div ref={portal ? panelRef : undefined}
             className="idc-source-search-panel"
             style={portal ? panelStyle : undefined}>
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
                {emptyLabel}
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
    );

    return (
        <div className="idc-source-search" ref={ref} style={width ? {width, minWidth: width} : undefined}>
            <div
                className={`idc-source-search-trigger${disabled ? ' is-disabled' : ''}`}
                onClick={() => {
                    if (!disabled) setOpen((prev) => !prev);
                }}
                title={displayText || undefined}
            >
                <span
                    className={displayText ? 'idc-source-search-text' : 'idc-source-search-text is-placeholder'}>
                    {displayText || placeholder}
                </span>
                <span className="idc-source-search-arrow">{open ? '▲' : '▼'}</span>
            </div>
            {open && !disabled && (portal ? createPortal(panel, document.body) : panel)}
        </div>
    );
}

const FIELD_TYPES = [
    {value: 'string', label: '字符串'},
    {value: 'number', label: '数字'},
    {value: 'float', label: '浮点数'},
    {value: 'ip', label: 'IP地址'},
    {value: 'boolean', label: '布尔值'},
    {value: 'date', label: '日期'},
    {value: 'datetime', label: '日期时间'},
    {value: 'text', label: '长文本'},
    {value: 'json', label: 'JSON'},
    {value: 'struct', label: '结构体'},
    {value: 'array', label: '数组'},
    {value: 'enum', label: '枚举'},
    {value: 'relation', label: '关联关系'},
    {value: 'password', label: '密码'},
    {value: 'file', label: '文件'},
];

const IP_SUBTYPES = [
    {value: 'ipv4', label: 'IPv4'},
    {value: 'ipv6', label: 'IPv6'},
];

const RELATION_TYPES = [
    {value: 'oneToOne', label: '一对一', desc: 'A 与 B 一一对应，外键放在任一方；对方已绑定则不可重复占用。'},
    {
        value: 'oneToMany',
        label: '一对多',
        desc: 'A 可关联多条 B；外键放在「多」方 B 上，每个 B 只能归属一个 A（目标独占）。若 B 已被其它 A 占用，将报错拒绝，需先解绑再关联。'
    },
    {value: 'manyToOne', label: '多对一', desc: '多条 A 关联同一条 B；每条 A 只能选定一个 B，但不同 A 可共享同一条 B（A 端单选）。'},
    {value: 'manyToMany', label: '多对多', desc: 'A 与 B 互相可多选；通常不强制外键字段，由反向关系承载。'},
];

const RELATION_TYPE_VALUES = RELATION_TYPES.map((item) => item.value);

const DEFAULT_BADGE_COLOR = '#6b7280';

function normalizeBadgeColor(color) {
    if (typeof color === 'string' && /^#[0-9a-fA-F]{6}$/.test(color)) {
        return color;
    }
    return DEFAULT_BADGE_COLOR;
}

function ColorChip({value, onSelect, onClear, title}) {
    const color = normalizeBadgeColor(value);
    return (
        <span style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: '6px',
            padding: '3px 10px 3px 8px',
            borderRadius: '8px',
            background: 'var(--surface-2)',
            color: 'var(--text-2)',
            border: '1px solid var(--border)',
            fontSize: 12,
            fontWeight: 500,
        }}>
            <span style={{
                width: 18,
                height: 18,
                borderRadius: '50%',
                background: color,
                border: '1px solid rgba(127, 127, 127, 0.35)',
                boxShadow: 'inset 0 1px 2px rgba(0, 0, 0, 0.12)',
                overflow: 'hidden',
                flexShrink: 0,
            }}>
                <input
                    type="color"
                    title={title || '点击修改颜色'}
                    value={color}
                    onChange={(e) => onSelect(e.target.value)}
                    style={{
                        width: 18,
                        height: 18,
                        padding: 0,
                        border: 'none',
                        borderRadius: '50%',
                        cursor: 'pointer',
                        background: 'none',
                        flexShrink: 0,
                        opacity: 0,
                    }}
                />
            </span>
            <span title="当前颜色">{color}</span>
            {onClear && (
                <button
                    type="button"
                    title="清除颜色"
                    onClick={onClear}
                    style={{
                        background: 'none',
                        border: 'none',
                        cursor: 'pointer',
                        padding: '0 2px',
                        fontSize: '13px',
                        color: 'var(--text-3)',
                        lineHeight: 1,
                    }}
                >
                    ×
                </button>
            )}
        </span>
    );
}

const normalizeRelationType = (value) => {
    switch (value) {
        case 'one_to_one': return 'oneToOne';
        case 'one_to_many': return 'oneToMany';
        case 'many_to_one': return 'manyToOne';
        case 'many_to_many': return 'manyToMany';
        default: return value;
    }
};

function isMultiRelationType(value) {
    const t = normalizeRelationType(value);
    return t === 'oneToMany' || t === 'manyToMany';
}

function getFieldTypeLabel(type) {
    const item = FIELD_TYPES.find((f) => f.value === type);
    return item ? item.label : (type || '未知');
}

function getFkOwnerSide(relationType) {
    switch (normalizeRelationType(relationType)) {
        case 'oneToOne':
            return 'single';
        case 'oneToMany':
            return 'many';
        case 'manyToOne':
            return 'one';
        case 'manyToMany':
            return 'none';
        default:
            return 'single';
    }
}

const VALUE_SCRIPT_TEMPLATE = `def transform(value):
    value = str(value)
    # TODO: 在这里编写业务逻辑处理
    after_handle = value  # 处理后的值（默认原样返回）
    return after_handle`;

function createEmptyField() {
    return {
        id: `field_${Date.now()}_${Math.random().toString(36).substring(2, 9)}`,
        name: '',
        label: '',
        type: 'string',
        ip_version: 'ipv4',
        required: false,
        unique: false,
        default_value: '',
        description: '',
        enum_options: [],
        display_transform: '',
        display_unit: '',
        display_avatar: false,
        badge_style: false,
        badge_color: '',
        badge_text_color: '',
        value_script: '',
        value_script_lang: '',
        field_alert: {
            enabled: false,
            notify_config_ids: [],
            template: '',
        },
        ref_model: {
            model_id: '',
            field_name: '',
        },
        relation: {
            model_id: '',
            relation_type: 'oneToOne',
            foreign_key: '',
            display_field: '',
            local_display_field: '',
            match_rules: [],
            match_mode: 'and',
            auto_generated: false,
            source_model_id: '',
            source_model_name: '',
            source_field_id: '',
            source_field_name: '',
        },
    };
}

const SYSTEM_FIELD_CONFIGS = [
    {
        id: 'system-status',
        name: 'status',
        label: '数据状态',
        type: 'boolean',
        required: true,
        unique: false,
        default_value: true,
        description: '系统默认字段，数据入库时默认有效。',
        enum_options: [],
        relation: null,
    },
    {
        id: 'system-createTime',
        name: 'createTime',
        label: '创建时间',
        type: 'datetime',
        required: false,
        unique: false,
        default_value: '',
        description: '系统默认字段，入库时自动写入，不可修改。',
        enum_options: [],
        relation: null,
    },
    {
        id: 'system-updated_at',
        name: 'updated_at',
        label: '更新时间',
        type: 'datetime',
        required: false,
        unique: false,
        default_value: '',
        description: '系统字段，数据变更时自动更新。',
        enum_options: [],
        relation: null,
    },
    {
        id: 'system-creator',
        name: 'creator',
        label: '创建人',
        type: 'string',
        required: false,
        unique: false,
        default_value: '',
        description: '系统默认字段，自动记录当前登录用户。',
        enum_options: [],
        relation: null,
    },
    {
        id: 'system-maintainer',
        name: 'maintainer',
        label: '维护人',
        type: 'string',
        required: false,
        unique: false,
        default_value: '',
        description: '系统字段，创建时记录创建人，修改数据时自动更新为当前用户。',
        enum_options: [],
        relation: null,
    },
];

function isSystemField(field) {
    return ['status', 'createTime', 'creator', 'updated_at', 'maintainer'].includes(String(field?.name || '').trim());
}

const systemFieldOrder = Object.fromEntries(
    SYSTEM_FIELD_CONFIGS.map((c, i) => [c.name, i])
);

function sortSystemFields(fields) {
    return [...fields].sort((a, b) => {
        const ai = systemFieldOrder[a.name] ?? 999;
        const bi = systemFieldOrder[b.name] ?? 999;
        return ai - bi;
    });
}

const VALIDITY_DEFAULT = {
    validity_enabled: true,
    validity_rule_id: '',
    validity_rule_name: '',
    validity_days: '1',
    validity_hours: '0',
    validity_minutes: '0',
    validity_cron: '*/30 * * * *',
    validity_shard_id: '0',
};

const AUTO_MATCH_CRON_DEFAULT = '0 */2 * * *';

const EMPTY_FORM = {
    id: '',
    model_id: '',
    name: '',
    description: '',
    category: '',
    category_l1: '',
    category_l3: '',
    fields: [createEmptyField()],
    approval_enabled: false,
    approver_ids: [],
    is_hidden: false,
    auto_match_enabled: false,
    auto_match_cron: AUTO_MATCH_CRON_DEFAULT,
    auto_match_last_run_at: null,
    auto_match_last_status: '',
    auto_match_last_error: '',
    null_alert: false,
    null_alert_fields: [],
    null_alert_mode: 'repeat',
    null_alert_interval_hours: 24,
    notify_config_ids: [],
    inherited_from: [],
    ...VALIDITY_DEFAULT,
};

function formatDateTime(value) {
    if (!value) return '—';

    const normalizedValue = String(value).includes('T')
        ? String(value)
        : String(value).replace(' ', 'T');
    const date = new Date(normalizedValue);

    if (Number.isNaN(date.getTime())) {
        return String(value);
    }

    return date.toLocaleString('zh-CN');
}

function getTypeLabel(type, field) {
    if (type === 'ip') {
        const sub = field?.ip_version || (typeof field === 'string' ? '' : '');
        if (sub === 'ipv6') return 'IP地址 (IPv6)';
        return 'IP地址 (IPv4)';
    }
    return FIELD_TYPES.find((item) => item.value === type)?.label || type;
}

const ENUM_COLORS = [
    '#6366f1', '#22c55e', '#ef4444', '#f59e0b', '#3b82f6',
    '#ec4899', '#14b8a6', '#8b5cf6', '#f97316', '#06b6d4',
    '#84cc16', '#d946ef', '#0ea5e9', '#eab308',
];

function normalizeEnumOption(opt) {
    if (typeof opt === 'string') return {value: opt, color: ENUM_COLORS[0]};
    return {value: opt.value, color: opt.color || ENUM_COLORS[0]};
}

function getRelationTypeLabel(type) {
    return RELATION_TYPES.find((item) => item.value === type)?.label || type;
}

function getRelationTypeDesc(type) {
    return RELATION_TYPES.find((item) => item.value === type)?.desc || '';
}

function getFkHint(relationType, side) {
    const owner = getFkOwnerSide(relationType);
    if (owner === 'none') {
        return '多对多关系无需显式外键字段。';
    }
    if (side === 'source') {
        if (owner === 'single') {
            return '一对一关系：当前字段即为外键，请在「外键字段」中填写本字段名（如本字段名即 customer_id）。';
        }
        if (owner === 'many') {
            return '当前 A 是一对多的「一」方：外键会落在 B（多）方，自动由对端反向字段承载，请填写对端 B 侧的外键字段名。';
        }
        if (owner === 'one') {
            return '当前 A 是多对一的「多」方：外键就放在 A 自身，请在「外键字段」中填写本字段名。';
        }
    } else {
        if (owner === 'single') {
            return '对方一对一时：本反向字段为外键。';
        }
        if (owner === 'many') {
            return '对方一对多时：外键放在「多」方，即本字段；请填写本反向字段名。';
        }
        if (owner === 'one') {
            return '对方多对一时：外键放在「单」方，由源关系承载；本字段可仅作展示用。';
        }
    }
    return '';
}

function createEmptyFieldAlert(fa) {
    return {
        enabled: Boolean(fa?.enabled),
        notify_config_ids: Array.isArray(fa?.notify_config_ids) ? fa.notify_config_ids : [],
        template: fa?.template || '',
        repeat_enabled: Boolean(fa?.repeat_enabled),
        repeat_interval: fa?.repeat_interval ?? 1,
        repeat_unit: fa?.repeat_unit || 'day',
        repeat_times: fa?.repeat_times ?? 1,
    };
}

// 可作为空值告警监控的字段：排除系统字段（入库自动维护、理论无空值）、内置字段、必填字段及空名称字段。
// 编辑模型与导入模型共用同一口径，避免两处对「哪些字段能告警」判断不一致。
function nullAlertSelectableFields(fields) {
    return (fields || []).filter(f => {
        if (!String(f.name || '').trim()) return false;
        if (isSystemField(f)) return false;
        if (f.is_builtin) return false;
        if (['id', 'model_id', 'created_at', 'updated_at', 'created_by', 'updated_by'].includes(f.name)) return false;
        if (f.required || f.validation?.required) return false;
        return true;
    });
}

// 模型级属性控件（隐藏模型 + 空值告警）：单条导入表单与批量导入卡片共用。
// meta 需含 is_hidden / null_alert / null_alert_fields / null_alert_mode /
// null_alert_interval_hours / notify_config_ids；onChange(patch) 回写整块。
// 通知方式必须在这里能选：跨环境的渠道 id 无法随导出文件带过来，
// 而开启空值告警时后端强制要求至少一个通知配置，否则导入会直接失败。
function ModelMetaFields({meta, fields, notifyOptions, onChange, compact = false}) {
    const m = meta || {};
    const selectable = nullAlertSelectableFields(fields);
    const pickedFields = Array.isArray(m.null_alert_fields) ? m.null_alert_fields : [];
    const pickedNotify = Array.isArray(m.notify_config_ids) ? m.notify_config_ids.map(String) : [];
    const toggleIn = (list, v) => (list.includes(v) ? list.filter(x => x !== v) : [...list, v]);
    const rowStyle = {display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap'};
    const chipStyle = (on) => ({
        padding: '3px 9px',
        borderRadius: 12,
        border: `1px solid ${on ? '#1d4ed8' : 'var(--border-2)'}`,
        background: on ? 'rgba(29,78,216,0.12)' : 'transparent',
        color: on ? '#1d4ed8' : 'var(--text-2)',
        fontSize: 12,
        cursor: 'pointer',
        userSelect: 'none',
    });
    const selectStyle = {
        padding: '6px 8px',
        border: '1px solid var(--border-2)',
        borderRadius: 6,
        background: 'var(--surface)',
        color: 'var(--text)',
        fontSize: 12,
        fontFamily: 'inherit',
    };
    return (
        <div style={{display: 'flex', flexDirection: 'column', gap: compact ? 8 : 12}}>
            <div style={rowStyle}>
                <label style={{display: 'flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer'}}>
                    <input type="checkbox" checked={Boolean(m.is_hidden)}
                           onChange={e => onChange({is_hidden: e.target.checked})}/>
                    隐藏模型
                </label>
                <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                    {m.is_hidden ? '导入后在隐藏模型入口可见' : '导入后在模型列表正常显示'}
                </span>
            </div>

            <div style={rowStyle}>
                <label style={{display: 'flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer'}}>
                    <input type="checkbox" checked={Boolean(m.null_alert)}
                           disabled={selectable.length === 0}
                           onChange={e => onChange({
                               null_alert: e.target.checked,
                               null_alert_fields: e.target.checked ? pickedFields : [],
                           })}/>
                    空值告警
                </label>
                <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                    {Boolean(m.null_alert)
                        ? '已开启：录入或巡检时监控字段为空即告警'
                        : (selectable.length === 0 ? '无可用告警字段（需非必填的自定义字段）' : '未开启')}
                </span>
            </div>

            {Boolean(m.null_alert) && (
                <>
                    <div>
                        <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 6}}>告警字段（必选至少一个）</div>
                        <div style={{display: 'flex', flexWrap: 'wrap', gap: 6}}>
                            {selectable.map(f => {
                                const on = pickedFields.includes(f.name);
                                return (
                                    <span key={f.name} style={chipStyle(on)}
                                          onClick={() => onChange({null_alert_fields: toggleIn(pickedFields, f.name)})}>
                                        {f.label || f.name}
                                    </span>
                                );
                            })}
                        </div>
                    </div>
                    <div style={rowStyle}>
                        <select style={selectStyle} value={m.null_alert_mode === 'single' ? 'single' : 'repeat'}
                                onChange={e => onChange({null_alert_mode: e.target.value})}>
                            <option value="repeat">重复告警</option>
                            <option value="single">单次告警</option>
                        </select>
                        {(m.null_alert_mode !== 'single') && (
                            <>
                                <span style={{fontSize: 12, color: 'var(--text-3)'}}>间隔</span>
                                <input type="number" min={1} style={{...selectStyle, width: 76}}
                                       value={m.null_alert_interval_hours || 24}
                                       onChange={e => onChange({null_alert_interval_hours: Math.max(1, parseInt(e.target.value, 10) || 1)})}/>
                                <span style={{fontSize: 12, color: 'var(--text-3)'}}>小时</span>
                            </>
                        )}
                    </div>
                    <div>
                        <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 6}}>
                            通知方式（必选至少一个，跨环境不会随文件带入）
                        </div>
                        <div style={{display: 'flex', flexWrap: 'wrap', gap: 6}}>
                            {(notifyOptions || []).map(o => {
                                const on = pickedNotify.includes(String(o.id));
                                return (
                                    <span key={o.id} style={chipStyle(on)}
                                          onClick={() => onChange({notify_config_ids: toggleIn(pickedNotify, String(o.id))})}>
                                        {o.name}{o.typeName ? `（${o.typeName}）` : ''}
                                    </span>
                                );
                            })}
                            {(notifyOptions || []).length === 0 && (
                                <span style={{fontSize: 12, color: '#ef4444'}}>当前环境没有可用通知渠道，请先到通知配置中创建</span>
                            )}
                        </div>
                    </div>
                </>
            )}
        </div>
    );
}

function normalizeFieldForSubmit(field) {
    const next = {
        id: field.id,
        name: field.name.trim(),
        label: field.label.trim(),
        type: field.type,
        required: Boolean(field.required),
        unique: Boolean(field.unique),
        default_value: field.default_value,
        description: field.description.trim(),
        enum_options: field.enum_options || [],
    };

    if (field.type === 'ip') {
        next.ip_version = field.ip_version === 'ipv6' ? 'ipv6' : 'ipv4';
    }

    if ((field.type === 'number' || field.type === 'float') && field.display_transform) {
        next.display_transform = field.display_transform;
    }
    if ((field.type === 'number' || field.type === 'float') && field.display_unit) {
        next.display_unit = field.display_unit;
    }
    if (field.display_avatar) {
        next.display_avatar = true;
    }
    if (field.badge_style) {
        next.badge_style = true;
        next.badge_color = field.badge_color || DEFAULT_BADGE_COLOR;
        next.badge_text_color = field.badge_text_color || '#1f2937';
    }
    if ((field.value_script || '').trim()) {
        next.value_script = field.value_script;
        next.value_script_lang = field.value_script_lang === 'python2' ? 'python2' : 'python3';
    }
    if (field.ref_model && field.ref_model.model_id && field.ref_model.field_name) {
        next.ref_model = {
            model_id: String(field.ref_model.model_id || '').trim(),
            field_name: String(field.ref_model.field_name || '').trim(),
        };
    }

    if ((field.type === 'date' || field.type === 'datetime') && field.field_alert?.enabled) {
        next.field_alert = createEmptyFieldAlert(field.field_alert);
        next.field_alert.enabled = true;
    }

    if (field.type === 'relation') {
        let fk = (field.relation?.foreign_key || '').trim();
        if (!fk && !field.relation?.auto_generated && field.name) {
            fk = field.name + '_id';
        }
        next.relation = {
            model_id: field.relation?.model_id || '',
            relation_type: field.relation?.relation_type || 'oneToOne',
            foreign_key: fk,
            display_field: (field.relation?.display_field || '').trim(),
            local_display_field: (field.relation?.local_display_field || '').trim(),
            match_rules: (field.relation?.match_rules || []).filter((r) => r.source_field && r.target_field),
            match_mode: field.relation?.match_mode || 'and',
            auto_generated: Boolean(field.relation?.auto_generated),
            source_model_id: field.relation?.source_model_id || '',
            source_model_name: field.relation?.source_model_name || '',
            source_field_id: field.relation?.source_field_id || '',
            source_field_name: field.relation?.source_field_name || '',
        };
    }

    return next;
}

// 将导入 JSON 中的字段归一化为表单字段结构（单个 / 批量导入共用）
function normalizeImportFields(fields) {
    const list = Array.isArray(fields) ? fields : [];
    return list.map((f, i) => ({
        id: `field-${Date.now()}-${i}`,
        name: f.name || '',
        label: f.label || '',
        type: f.type || 'string',
        required: Boolean(f.required),
        unique: Boolean(f.unique),
        default_value: f.default_value || '',
        description: f.description || '',
        enum_options: Array.isArray(f.options) ? f.options.map(opt => normalizeEnumOption(opt)) : (Array.isArray(f.enum_options) ? f.enum_options.map(opt => normalizeEnumOption(opt)) : []),
        display_transform: f.display_transform || '',
        display_unit: f.display_unit || '',
        display_avatar: Boolean(f.display_avatar),
        badge_style: Boolean(f.badge_style),
        badge_color: f.badge_color || '',
        badge_text_color: f.badge_text_color || '',
        value_script: f.value_script || '',
        value_script_lang: f.value_script_lang || '',
        field_alert: createEmptyFieldAlert(f.field_alert),
        relation: f.relation ? {
            model_id: f.relation.model_id || '',
            relation_type: f.relation.relation_type || 'oneToOne',
            foreign_key: f.relation.foreign_key || '',
            display_field: f.relation.display_field || '',
            local_display_field: f.relation.local_display_field || '',
            match_rules: Array.isArray(f.relation.match_rules) ? f.relation.match_rules : [],
            match_mode: f.relation.match_mode || 'and',
            auto_generated: Boolean(f.relation.auto_generated),
            source_model_id: f.relation.source_model_id || '',
            source_model_name: f.relation.source_model_name || '',
            source_field_id: f.relation.source_field_id || '',
            source_field_name: f.relation.source_field_name || '',
        } : {
            model_id: '',
            relation_type: 'oneToOne',
            foreign_key: '',
            display_field: '',
            local_display_field: '',
            match_rules: [],
            match_mode: 'and',
            auto_generated: false,
            source_model_id: '',
            source_model_name: '',
            source_field_id: '',
            source_field_name: '',
        },
    }));
}

// 批量导入模型的执行状态
const IMPORT_BATCH_STATUS = {
    pending: {label: '待导入', color: 'var(--text-3)'},
    creating: {label: '创建中', color: '#3b82f6'},
    created_deferred: {label: '已创建，待回填关联字段', color: '#f59e0b'},
    backfilling: {label: '回填关联字段中', color: '#3b82f6'},
    success: {label: '成功', color: '#22c55e'},
    updating: {label: '覆盖更新中', color: '#3b82f6'},
    updated: {label: '覆盖更新成功', color: '#22c55e'},
    failed: {label: '失败', color: '#ef4444'},
    backfill_failed: {label: '已创建，回填字段失败', color: '#ef4444'},
};

function createFormFromModel(model) {
    let approverIds = [];
    if (model.approver_ids) {
        try {
            approverIds = typeof model.approver_ids === 'string' ? JSON.parse(model.approver_ids) : model.approver_ids;
        } catch {
            approverIds = [];
        }
    }
    return {
        ...VALIDITY_DEFAULT,
        id: model.id,
        model_id: model.model_id || '',
        name: model.name || '',
        description: model.description || '',
        category: model.category || '',
        category_l1: model.category_l1 || '',
        category_l3: model.category_l3 || '',
        approval_enabled: Boolean(model.approval_enabled),
        approver_ids: approverIds,
        is_hidden: Boolean(model.is_hidden),
        auto_match_enabled: Boolean(model.auto_match_enabled),
        auto_match_cron: model.auto_match_cron === undefined || model.auto_match_cron === null
            ? AUTO_MATCH_CRON_DEFAULT
            : model.auto_match_cron,
        auto_match_last_run_at: model.auto_match_last_run_at || null,
        auto_match_last_status: model.auto_match_last_status || '',
        auto_match_last_error: model.auto_match_last_error || '',
        null_alert: Boolean(model.null_alert),
        null_alert_fields: Array.isArray(model.null_alert_fields)
            ? model.null_alert_fields
            : (typeof model.null_alert_fields === 'string' ? (() => { try { return JSON.parse(model.null_alert_fields) || []; } catch { return []; } })() : []),
        null_alert_mode: model.null_alert_mode || 'repeat',
        null_alert_interval_hours: typeof model.null_alert_interval_hours === 'number' && model.null_alert_interval_hours >= 1 ? model.null_alert_interval_hours : 24,
        notify_config_ids: Array.isArray(model.notify_config_ids)
            ? model.notify_config_ids
            : (typeof model.notify_config_ids === 'string' ? (() => { try { return JSON.parse(model.notify_config_ids) || []; } catch { return []; } })() : []),
        inherited_from: Array.isArray(model.inherited_from)
            ? model.inherited_from
            : (typeof model.inherited_from === 'string' ? (() => { try { return JSON.parse(model.inherited_from) || []; } catch { return []; } })() : []),
        fields: (model.fields || []).length > 0
            ? model.fields.map((field) => ({
                ...createEmptyField(),
                ...field,
                enum_options: field.enum_options || [],
                display_transform: field.display_transform || '',
                display_unit: field.display_unit || '',
                display_avatar: Boolean(field.display_avatar),
                badge_style: Boolean(field.badge_style),
                badge_color: field.badge_color || '',
                badge_text_color: field.badge_text_color || '',
                value_script: field.value_script || '',
                value_script_lang: field.value_script_lang || '',
                field_alert: createEmptyFieldAlert(field.field_alert),
                ref_model: {
                    model_id: field.ref_model?.model_id || '',
                    field_name: field.ref_model?.field_name || '',
                },
relation: {
                model_id: field.relation?.model_id || '',
                relation_type: field.relation?.relation_type || 'oneToOne',
                foreign_key: field.relation?.foreign_key || '',
                display_field: field.relation?.display_field || '',
                local_display_field: field.relation?.local_display_field || '',
                match_rules: field.relation?.match_rules || [],
                match_mode: field.relation?.match_mode || 'and',
                auto_generated: Boolean(field.relation?.auto_generated),
                source_model_id: field.relation?.source_model_id || '',
                source_model_name: field.relation?.source_model_name || '',
                source_field_id: field.relation?.source_field_id || '',
                source_field_name: field.relation?.source_field_name || '',
            },
            }))
            : [createEmptyField()],
    };
}

// 模型继承：把源模型的一个字段复制成当前表单可用的新字段（换独立 id，保留定义）
function cloneInheritedField(field, index) {
    const base = createEmptyField();
    return {
        ...base,
        id: `field-inherit-${Date.now()}-${index}`,
        name: String(field.name || '').trim(),
        label: field.label || '',
        type: field.type || 'string',
        ip_version: field.ip_version === 'ipv6' ? 'ipv6' : 'ipv4',
        required: Boolean(field.required),
        unique: Boolean(field.unique),
        default_value: field.default_value ?? '',
        description: field.description || '',
        enum_options: Array.isArray(field.enum_options)
            ? field.enum_options.map(opt => normalizeEnumOption(opt))
            : (Array.isArray(field.options) ? field.options.map(opt => normalizeEnumOption(opt)) : []),
        display_transform: field.display_transform || '',
        display_unit: field.display_unit || '',
        display_avatar: Boolean(field.display_avatar),
        badge_style: Boolean(field.badge_style),
        badge_color: field.badge_color || '',
        badge_text_color: field.badge_text_color || '',
        value_script: field.value_script || '',
        value_script_lang: field.value_script_lang || '',
        field_alert: createEmptyFieldAlert(field.field_alert),
        ref_model: {
            model_id: field.ref_model?.model_id || '',
            field_name: field.ref_model?.field_name || '',
        },
        relation: field.relation
            ? {...base.relation, ...field.relation, auto_generated: false}
            : base.relation,
        inherited_from_model_id: field.model_id || '',
    };
}

// 解析模型的字段列表（兼容 fields 为 JSON 字符串的情况），并过滤出可继承的字段：
// 排除系统内置字段、无名字段、以及由源模型托管的自动反向关联字段
function getInheritableFields(fields) {
    let list = fields;
    if (typeof list === 'string') {
        try { list = JSON.parse(list); } catch { list = []; }
    }
    if (!Array.isArray(list)) return [];
    return list.filter((f) => {
        if (!f || !String(f.name || '').trim()) return false;
        if (isSystemField(f)) return false;
        if (f.type === 'relation' && f.relation?.auto_generated) return false;
        return true;
    });
}

export default function ModelList() {
    const navigate = useNavigate();
    const [searchParams, setSearchParams] = useSearchParams();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [noPermission, setNoPermission] = useState(null);
    const [models, setModels] = useState([]);
    const [submitting, setSubmitting] = useState(false);
    // 正在解除的关联关系字段（反向关系字段走后端「双向解除」接口，需要区分处理中的那一个）
    const [detachingRelationKey, setDetachingRelationKey] = useState('');
    const [editingModelId, setEditingModelId] = useState('');
    const [selectedModel, setSelectedModel] = useState(null);
    const pendingModelRef = useRef(null);
    const navListRef = useRef(null);
    const savedScrollRef = useRef(0);
    const initialUrlProcessed = useRef(false);
    const [form, setForm] = useState(EMPTY_FORM);
    const [errorMessage, setErrorMessage] = useState('');
    const [deleteAlert, setDeleteAlert] = useState({open: false, message: ''});
    const [isEditorVisible, setIsEditorVisible] = useState(false);
    const [isFieldModalOpen, setIsFieldModalOpen] = useState(false);
    const [editingFieldId, setEditingFieldId] = useState('');
    const [fieldDraft, setFieldDraft] = useState(createEmptyField());
    const [enumInputValue, setEnumInputValue] = useState('');
    const [fieldAlertNotifyOpen, setFieldAlertNotifyOpen] = useState(false);
    const fieldAlertNotifyWrapRef = useRef(null);
    const [fieldAlertTesting, setFieldAlertTesting] = useState(false);
    const [fieldAlertTestResult, setFieldAlertTestResult] = useState(null);
    const [valueScriptTest, setValueScriptTest] = useState({value: '', running: false, result: null, error: ''});
    const [autoMatching, setAutoMatching] = useState(false);
    const autoMatchTimerRef = useRef(null);
    const autoMatchWatchedRef = useRef(null); // 正在跟踪的自动匹配后台任务 {id, name}
    // 「自动匹配关联」弹窗：立即执行 + 执行历史两个 tab
    const [autoMatchOpen, setAutoMatchOpen] = useState(false);
    const [autoMatchTab, setAutoMatchTab] = useState('run');
    const [autoMatchStatus, setAutoMatchStatus] = useState(null);
    const [autoMatchRuns, setAutoMatchRuns] = useState({items: [], total: 0, page: 1, total_pages: 1});
    const [autoMatchRunsLoading, setAutoMatchRunsLoading] = useState(false);
    const [autoMatchRunsPage, setAutoMatchRunsPage] = useState(1);
    const selectedModelRef = useRef(null);
    selectedModelRef.current = selectedModel;

    // 查询自动匹配后台任务状态（服务端任务独立运行，页面刷新不会中断）
    const queryAutoMatchStatus = async (modelId) => {
        const token = getStoredAuthToken();
        if (!token) return null;
        try {
            const res = await fetch(`/api/model-instances/meta/auto-match/status?model_id=${encodeURIComponent(modelId || '')}`, {
                headers: {Authorization: `Bearer ${token}`}
            });
            if (!res.ok) return null;
            return await res.json().catch(() => null);
        } catch {
            return null;
        }
    };

    const stopAutoMatchPolling = () => {
        if (autoMatchTimerRef.current) {
            clearInterval(autoMatchTimerRef.current);
            autoMatchTimerRef.current = null;
        }
    };

    // 弹出自动匹配任务的最终结果
    const showAutoMatchResult = (name, data) => {
        if (data?.status === 'done') {
            const matched = data.matched || 0;
            alert(matched > 0
                ? `模型「${name}」自动匹配完成：新增关联 ${matched} 条`
                : `模型「${name}」自动匹配完成：未发现可匹配的关联`);
        } else if (data?.status === 'error') {
            alert(`模型「${name}」自动匹配失败：${data.error || '未知错误'}`);
        }
    };

    const startAutoMatchPolling = () => {
        stopAutoMatchPolling();
        autoMatchTimerRef.current = setInterval(async () => {
            const watched = autoMatchWatchedRef.current;
            if (!watched) {
                stopAutoMatchPolling();
                return;
            }
            const data = await queryAutoMatchStatus(watched.id === '__all__' ? '' : watched.id);
            if (!data) return;
            if (data.status === 'running') {
                setAutoMatching(watched.id === (selectedModelRef.current?.id || '__all__'));
                return;
            }
            // 任务已结束：清除跟踪状态并提示结果
            autoMatchWatchedRef.current = null;
            stopAutoMatchPolling();
            if (watched.id === (selectedModelRef.current?.id || '__all__')) {
                setAutoMatching(false);
            }
            // 弹窗开着时刷新「执行历史」，用户点完执行不用手动刷新就看得见这条留痕
            if (autoMatchOpen && watched.id === (selectedModelRef.current?.id || '')) {
                queryAutoMatchStatus(watched.id).then((d) => d && setAutoMatchStatus(d));
                loadAutoMatchRuns(1, watched.id);
            }
            if (data.result_ready) {
                showAutoMatchResult(watched.name, data);
            }
        }, 2000);
    };

    // 启动当前模型的自动匹配后台任务
    const startAutoMatch = async () => {
        if (!selectedModel?.id) {
            alert('请先选择一个模型');
            return;
        }
        const modelId = selectedModel.id;
        const modelName = selectedModel.name || '';
        // 已有任务在运行时点击：恢复跟踪并提示
        const cur = await queryAutoMatchStatus(modelId);
        if (cur?.status === 'running') {
            autoMatchWatchedRef.current = {id: modelId, name: modelName};
            setAutoMatching(true);
            startAutoMatchPolling();
            alert('该模型的自动匹配任务正在进行中，将继续跟踪进度');
            return;
        }
        if (!window.confirm(`将根据模型「${modelName}」配置的关系匹配规则自动扫描并建立关联。\n任务在服务器后台运行，刷新页面不会中断，是否继续？`)) return;
        const token = getStoredAuthToken();
        if (!token) {
            alert('未登录或登录已失效');
            return;
        }
        setAutoMatching(true);
        try {
            const res = await fetch('/api/model-instances/meta/auto-match', {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json',
                    Authorization: `Bearer ${token}`
                },
                body: JSON.stringify({model_id: modelId})
            });
            const text = await res.text();
            let data;
            try {
                data = JSON.parse(text);
            } catch {
                data = {};
            }
            if (!res.ok) {
                setAutoMatching(false);
                alert(data.error || `自动匹配启动失败 (${res.status})`);
                return;
            }
            autoMatchWatchedRef.current = {id: modelId, name: modelName};
            startAutoMatchPolling();
        } catch (e) {
            setAutoMatching(false);
            alert('请求失败: ' + e.message);
        }
    };

    // ---- 「自动匹配关联」弹窗：执行历史 ----
    const loadAutoMatchRuns = useCallback(async (page = 1, modelId = selectedModelRef.current?.id || '') => {
        const token = getStoredAuthToken();
        if (!token) return;
        setAutoMatchRunsLoading(true);
        try {
            const res = await fetch(`/api/model-instances/meta/auto-match/runs?page=${page}&page_size=20&model_id=${encodeURIComponent(modelId)}`, {
                headers: {Authorization: `Bearer ${token}`}
            });
            if (!res.ok) throw new Error(`加载失败 (${res.status})`);
            const data = await res.json();
            setAutoMatchRuns({
                items: data.items || [],
                total: data.total || 0,
                page: data.page || 1,
                total_pages: data.total_pages || 1,
            });
            setAutoMatchRunsPage(data.page || 1);
        } catch (_) {
            setAutoMatchRuns({items: [], total: 0, page: 1, total_pages: 1});
        } finally {
            setAutoMatchRunsLoading(false);
        }
    }, []);

    const openAutoMatchModal = () => {
        setAutoMatchOpen(true);
        setAutoMatchTab('run');
        setAutoMatchStatus(null);
        setAutoMatchRuns({items: [], total: 0, page: 1, total_pages: 1});
        const modelId = selectedModelRef.current?.id || '';
        if (modelId) {
            queryAutoMatchStatus(modelId).then((d) => setAutoMatchStatus(d));
        }
        loadAutoMatchRuns(1, modelId);
    };

    const closeAutoMatchModal = () => {
        setAutoMatchOpen(false);
    };

    // 弹窗在打开期间轮询：任务跑完自动刷新历史，并把状态显示补上
    useEffect(() => {
        if (!autoMatchOpen) return undefined;
        const modelId = selectedModel?.id || '';
        if (!modelId) return undefined;
        let disposed = false;
        const timer = setInterval(async () => {
            const data = await queryAutoMatchStatus(modelId);
            if (disposed || !data) return;
            setAutoMatchStatus(data);
            if (data.status !== 'running') {
                loadAutoMatchRuns(autoMatchRunsPage, modelId);
            }
        }, 3000);
        return () => {
            disposed = true;
            clearInterval(timer);
        };
    }, [autoMatchOpen, selectedModel?.id, autoMatchRunsPage, loadAutoMatchRuns]);

    // 切换/加载模型时：若该模型有正在运行的自动匹配任务（含刷新页面后），恢复"匹配中"状态并继续跟踪；
    // 若任务在页面刷新期间已完成，则补弹一次结果提示
    useEffect(() => {
        const modelId = selectedModel?.id;
        if (!modelId) return undefined;
        const modelName = selectedModel?.name || '';
        let cancelled = false;
        (async () => {
            let data = null;
            for (let i = 0; i < 3 && !cancelled; i++) {
                data = await queryAutoMatchStatus(modelId);
                if (data) break;
                await new Promise((r) => setTimeout(r, 1500));
            }
            if (cancelled || !data) return;
            if (data.status === 'running') {
                autoMatchWatchedRef.current = {id: modelId, name: modelName};
                setAutoMatching(true);
                startAutoMatchPolling();
            } else if (data.result_ready) {
                // 任务在页面不可见期间完成：补弹结果
                showAutoMatchResult(modelName, data);
                if (!autoMatchWatchedRef.current) {
                    setAutoMatching(false);
                }
            } else if (!autoMatchWatchedRef.current) {
                setAutoMatching(false);
            }
        })();
        return () => {
            cancelled = true;
        };
    }, [selectedModel?.id]);

    useEffect(() => stopAutoMatchPolling, []);
    const [modelSearchQuery, setModelSearchQuery] = useState('');
    const [categoryDropdownOpen, setCategoryDropdownOpen] = useState(false);
    const [categoryL1DropdownOpen, setCategoryL1DropdownOpen] = useState(false);
    const [fieldSearchQuery, setFieldSearchQuery] = useState('');
    const [fieldRelationFilter, setFieldRelationFilter] = useState(false);
    const [usersList, setUsersList] = useState([]);
    const [approverDropdownOpen, setApproverDropdownOpen] = useState(false);
    const [modelNotifyOpen, setModelNotifyOpen] = useState(false);
    const modelNotifyWrapRef = useRef(null);
    const [modelNullAlertFieldsOpen, setModelNullAlertFieldsOpen] = useState(false);
    const modelNullAlertFieldsWrapRef = useRef(null);
    // 可作为空值告警监控的字段：排除系统字段（入库自动维护、理论无空值）、内置字段、必填字段及空名称字段
    const nullAlertAvailableFields = nullAlertSelectableFields(form.fields);
    const [modelNullAlertTesting, setModelNullAlertTesting] = useState(false);
    const [modelNullAlertTestResult, setModelNullAlertTestResult] = useState(null);
    const [copyModalOpen, setCopyModalOpen] = useState(false);
    const [copyForm, setCopyForm] = useState({
        model_id: '',
        name: '',
        description: '',
        category: '',
        category_l1: '',
        category_l3: '',
        approval_enabled: false,
        approver_ids: [],
        is_hidden: false,
        auto_match_enabled: false,
        auto_match_cron: AUTO_MATCH_CRON_DEFAULT,
        null_alert: false,
        null_alert_fields: [],
        null_alert_mode: 'repeat',
        null_alert_interval_hours: 24,
        notify_config_ids: [],
        validity_enabled: false,
        validity_days: '1',
        validity_hours: '0',
        validity_minutes: '0',
        validity_cron: '*/30 * * * *',
        validity_shard_id: '0',
    });
    const [copySubmitting, setCopySubmitting] = useState(false);
    // 模型继承：支持从多个模型选择字段继承到当前模型定义（要求共享同名唯一字段作为数据拼接键）
    const [inheritModalOpen, setInheritModalOpen] = useState(false);
    const [inheritSourceIds, setInheritSourceIds] = useState([]);
    const [inheritFieldsCache, setInheritFieldsCache] = useState({}); // 模型 id -> 可继承字段列表
    const [inheritSelected, setInheritSelected] = useState([]);
    // 数据继承计划：确认继承时记下「每个来源模型要取的字段与拼接键」，模型保存成功后合并导入
    const [inheritDataPlans, setInheritDataPlans] = useState([]);
    const [copyCategoryDropdownOpen, setCopyCategoryDropdownOpen] = useState(false);
    const [copyCategoryL1DropdownOpen, setCopyCategoryL1DropdownOpen] = useState(false);
    const [categoryL3DropdownOpen, setCategoryL3DropdownOpen] = useState(false);
    const [copyCategoryL3DropdownOpen, setCopyCategoryL3DropdownOpen] = useState(false);
    const approverWrapRef = useRef(null);
    const copyApproverInputRef = useRef(null);
    const [copyApproverDropdownPos, setCopyApproverDropdownPos] = useState({top: 0, left: 0, width: 0});
    const categoryWrapRef = useRef(null);
    const categoryL1WrapRef = useRef(null);
    const categoryL3WrapRef = useRef(null);
    const copyCategoryWrapRef = useRef(null);
    const copyCategoryL1WrapRef = useRef(null);
    const copyCategoryL3WrapRef = useRef(null);
    const [collapsedGroups, setCollapsedGroups] = useState(() => {
        const saved = localStorage.getItem('modelListCollapsedGroups');
        return saved ? JSON.parse(saved) : {};
    });
    const [showHiddenModelsModal, setShowHiddenModelsModal] = useState(false);
    const [hiddenModelSearchQuery, setHiddenModelSearchQuery] = useState('');
    const [categoryOrderModalOpen, setCategoryOrderModalOpen] = useState(false);
    const [categoryOrderList, setCategoryOrderList] = useState([]);
    const [savingCategoryOrder, setSavingCategoryOrder] = useState(false);
    const [customCategoryOrder, setCustomCategoryOrder] = useState([]);
    const [importModalOpen, setImportModalOpen] = useState(false);
    const [importData, setImportData] = useState(null);
    const [importFileName, setImportFileName] = useState('');
    const [importDragging, setImportDragging] = useState(false);
    const [importSubmitting, setImportSubmitting] = useState(false);
    const [importError, setImportError] = useState('');
    const [importNote, setImportNote] = useState('');
    const [importBatchItems, setImportBatchItems] = useState(null);
    const [importTab, setImportTab] = useState('single');
    const [importForm, setImportForm] = useState({
        model_id: '',
        name: '',
        description: '',
        category_l1: '',
        category: '',
        category_l3: '',
        is_hidden: false,
        null_alert: false,
        null_alert_fields: [],
        null_alert_mode: 'repeat',
        null_alert_interval_hours: 24,
        fields: [],
    });
    useEffect(() => {
        localStorage.setItem('modelListCollapsedGroups', JSON.stringify(collapsedGroups));
    }, [collapsedGroups]);

    // 通知配置（供字段告警选择告警方式）
    const [notifyConfigs, setNotifyConfigs] = useState([]);
    useEffect(() => {
        api.listNotificationConfigs()
            .then((items) => setNotifyConfigs(Array.isArray(items) ? items : []))
            .catch(() => setNotifyConfigs([]));
    }, []);

    const flattenedNotificationChannels = useMemo(() => {
        const list = [
            {
                id: 'internal_message',
                name: '站内信（广播通知）',
                type: 'internal_message',
                typeName: '站内信',
                enabled: true,
            }
        ];
        (notifyConfigs || []).forEach((cfg) => {
            if (cfg.config?.items && Array.isArray(cfg.config.items) && cfg.config.items.length > 0) {
                cfg.config.items.forEach((item) => {
                    list.push({
                        id: `${cfg.config_type}:${item.id}`,
                        name: item.name || cfg.name,
                        type: cfg.config_type,
                        typeName: NOTIFY_TYPE_LABELS[cfg.config_type] || cfg.config_type,
                        enabled: Boolean(cfg.enabled && item.enabled !== false),
                    });
                });
            } else {
                list.push({
                    id: cfg.id,
                    name: cfg.name,
                    type: cfg.config_type,
                    typeName: NOTIFY_TYPE_LABELS[cfg.config_type] || cfg.config_type,
                    enabled: Boolean(cfg.enabled),
                });
            }
        });
        return list;
    }, [notifyConfigs]);


    const MODEL_NAV_SCROLL_KEY = 'modelListNavScrollTop';
    const MODEL_SELECTED_KEY = 'modelListSelectedModelId';
    useEffect(() => {
        if (models.length > 0) {
            const raf = requestAnimationFrame(() => {
                if (navListRef.current) {
                    try {
                        const saved = localStorage.getItem(MODEL_NAV_SCROLL_KEY);
                        if (saved) {
                            navListRef.current.scrollTop = parseInt(saved, 10) || 0;
                        } else {
                            const active = navListRef.current.querySelector('.model-nav-item.active');
                            if (active) active.scrollIntoView({block: 'nearest'});
                        }
                    } catch {
                    }
                }
            });
            return () => cancelAnimationFrame(raf);
        }
    }, [models]);
    useEffect(() => {
        const el = navListRef.current;
        if (!el) return;
        const handler = () => {
            try {
                localStorage.setItem(MODEL_NAV_SCROLL_KEY, String(el.scrollTop));
            } catch {
            }
        };
        el.addEventListener('scroll', handler, {passive: true});
        return () => el.removeEventListener('scroll', handler);
    }, []);
    useEffect(() => {
        const handleBeforeUnload = () => {
            if (navListRef.current) {
                try {
                    localStorage.setItem(MODEL_NAV_SCROLL_KEY, String(navListRef.current.scrollTop));
                } catch {
                }
            }
        };
        window.addEventListener('beforeunload', handleBeforeUnload);
        return () => window.removeEventListener('beforeunload', handleBeforeUnload);
    }, []);
    useEffect(() => {
        if (selectedModel) {
            try {
                localStorage.setItem(MODEL_SELECTED_KEY, selectedModel.id);
            } catch {
            }
        }
    }, [selectedModel]);
    const saveNavScroll = useCallback(() => {
        if (navListRef.current) {
            try {
                localStorage.setItem(MODEL_NAV_SCROLL_KEY, String(navListRef.current.scrollTop));
            } catch {
            }
        }
    }, []);

    const visibleModels = useMemo(() => {
        return models.filter((m) => !m.is_hidden);
    }, [models]);

    const hiddenModels = useMemo(() => {
        return models.filter((m) => Boolean(m.is_hidden));
    }, [models]);

    const filteredModels = useMemo(() => {
        const q = modelSearchQuery.trim().toLowerCase();
        if (!q) return visibleModels;
        return visibleModels.filter((m) =>
            m.name.toLowerCase().includes(q) ||
            (m.model_id || '').toLowerCase().includes(q)
        );
    }, [visibleModels, modelSearchQuery]);

    const filteredHiddenModels = useMemo(() => {
        const q = hiddenModelSearchQuery.trim().toLowerCase();
        if (!q) return hiddenModels;
        return hiddenModels.filter((m) =>
            m.name.toLowerCase().includes(q) ||
            (m.model_id || '').toLowerCase().includes(q)
        );
    }, [hiddenModels, hiddenModelSearchQuery]);

    const availableRelationModels = useMemo(() => {
        return models.filter((item) => item.id !== editingModelId);
    }, [models, editingModelId]);

    const orderedFormFields = useMemo(() => {
        const standardFields = form.fields.filter((field) => !isSystemField(field));
        const systemFields = form.fields.filter((field) => isSystemField(field));
        return [...standardFields, ...systemFields];
    }, [form.fields]);

    const loadData = useCallback(async () => {
        try {
            setErrorMessage('');
            const [result, savedOrder] = await Promise.all([
                api.listModels({per_page: 10000}),
                api.getModelCategoryOrder().catch(() => [])
            ]);
            const data = result.items || result;
            setNoPermission(false);
            setModels(data);
            if (Array.isArray(savedOrder)) {
                setCustomCategoryOrder(savedOrder);
            }
            const vis = data.filter((item) => !item.is_hidden);
            const savedId = localStorage.getItem(MODEL_SELECTED_KEY);
            const savedModel = savedId ? data.find((item) => item.id === savedId) : null;
            setSelectedModel((prev) => {
                if (prev) return data.find((item) => item.id === prev.id) || null;
                return savedModel || (vis.length > 0 ? vis[0] : (data.length > 0 ? data[0] : null));
            });
        } catch (error) {
            console.error(error);
            const msg = error.message || '';
            if (msg.includes('无权限') || msg.includes('权限不足') || msg.includes('403')) {
                setNoPermission(true);
                return;
            }
            setModels([]);
            setErrorMessage(msg || '加载模型定义失败');
        }
    }, []);

    useEffect(() => {
        loadData();
    }, [loadData]);

    useEffect(() => {
        api.listUsers().then((users) => {
            setUsersList(Array.isArray(users) ? users.filter(u => !u.is_disabled) : []);
        }).catch(() => {
        });
    }, []);

    useEffect(() => {
        if (initialUrlProcessed.current) return;
        const editId = searchParams.get('edit');
        const viewId = searchParams.get('id') || searchParams.get('model_id') || searchParams.get('modelId');
        const isCreate = searchParams.get('create');
        if (!editId && !viewId && !isCreate) return;
        if ((editId || viewId) && models.length === 0) return;
        initialUrlProcessed.current = true;
        if (editId) {
            const model = models.find((m) => m.id === editId || m.model_id === editId);
            if (model) {
                setSelectedModel(model);
                openEditModal(model);
            }
        } else if (viewId) {
            const model = models.find((m) => m.id === viewId || m.model_id === viewId);
            if (model) {
                setSelectedModel(model);
            }
        } else if (isCreate) {
            openCreateModal();
        }
    }, [searchParams, models]);

    useEffect(() => {
        if (!isEditorVisible) {
            requestAnimationFrame(() => {
                if (navListRef.current) {
                    navListRef.current.scrollTop = savedScrollRef.current;
                }
            });
        }
    }, [isEditorVisible]);

    useEffect(() => {
        const handleClick = (e) => {
            if (categoryWrapRef.current && !categoryWrapRef.current.contains(e.target)) {
                setCategoryDropdownOpen(false);
            }
            if (categoryL1WrapRef.current && !categoryL1WrapRef.current.contains(e.target)) {
                setCategoryL1DropdownOpen(false);
            }
            if (categoryL3WrapRef.current && !categoryL3WrapRef.current.contains(e.target)) {
                setCategoryL3DropdownOpen(false);
            }
            if (copyCategoryWrapRef.current && !copyCategoryWrapRef.current.contains(e.target)) {
                setCopyCategoryDropdownOpen(false);
            }
            if (copyCategoryL1WrapRef.current && !copyCategoryL1WrapRef.current.contains(e.target)) {
                setCopyCategoryL1DropdownOpen(false);
            }
            if (copyCategoryL3WrapRef.current && !copyCategoryL3WrapRef.current.contains(e.target)) {
                setCopyCategoryL3DropdownOpen(false);
            }
            if (approverWrapRef.current && !approverWrapRef.current.contains(e.target)) {
                setApproverDropdownOpen(false);
            }
            if (fieldAlertNotifyWrapRef.current && !fieldAlertNotifyWrapRef.current.contains(e.target)) {
                setFieldAlertNotifyOpen(false);
            }
            if (modelNotifyWrapRef.current && !modelNotifyWrapRef.current.contains(e.target)) {
                setModelNotifyOpen(false);
            }
            if (modelNullAlertFieldsWrapRef.current && !modelNullAlertFieldsWrapRef.current.contains(e.target)) {
                setModelNullAlertFieldsOpen(false);
            }
        };
        document.addEventListener('mousedown', handleClick);
        return () => document.removeEventListener('mousedown', handleClick);
    }, []);

    const closeFieldModal = useCallback(() => {
        setIsFieldModalOpen(false);
        setEditingFieldId('');
        setFieldDraft(createEmptyField());
        setEnumInputValue('');
        setFieldAlertNotifyOpen(false);
    }, []);

    const resetForm = useCallback(() => {
        setForm({
            ...EMPTY_FORM,
            fields: [createEmptyField()],
        });
        setEditingModelId('');
        setSubmitting(false);
        setIsEditorVisible(false);
        if (pendingModelRef.current) {
            setSelectedModel(pendingModelRef.current);
            pendingModelRef.current = null;
        }
        closeFieldModal();
        setModelNotifyOpen(false);
        setModelNullAlertFieldsOpen(false);
        setSearchParams({});
        setInheritDataPlans([]);
    }, [closeFieldModal, setSearchParams]);

    const openCreateModal = () => {
        setForm({
            ...EMPTY_FORM,
            fields: [createEmptyField(), ...SYSTEM_FIELD_CONFIGS.map((field) => ({...field}))],
        });
        setEditingModelId('');
        setIsEditorVisible(true);
        setSelectedModel(null);
        setErrorMessage('');
        closeFieldModal();
        setModelNotifyOpen(false);
        setModelNullAlertFieldsOpen(false);
        setSearchParams({create: '1'});
        setInheritDataPlans([]);
    };

    const openEditModal = (model) => {
        if (navListRef.current) {
            savedScrollRef.current = navListRef.current.scrollTop;
        }
        setForm(createFormFromModel(model));
        pendingModelRef.current = model;
        // 异步加载该模型已有时效规则并回填；无规则时保持默认（开启 + 名称默认值）
        (async () => {
            try {
                const rule = await fetchValidityRuleByModel([model.id, model.model_id]);
                if (!rule) {
                    setForm((prev) => (prev.id !== model.id ? prev : {
                        ...prev,
                        validity_rule_name: `${(model.name || '').trim()}数据有效性规则`,
                    }));
                    return;
                }
                let cfg = rule.validation_config;
                if (typeof cfg === 'string') { try { cfg = JSON.parse(cfg); } catch { cfg = {}; } }
                cfg = cfg || {};
                setForm((prev) => (prev.id !== model.id ? prev : {
                    ...prev,
                    validity_enabled: rule.enabled !== false,
                    validity_rule_id: rule.id,
                    validity_rule_name: rule.name || '',
                    validity_days: String(cfg.days ?? 1),
                    validity_hours: String(cfg.hours ?? 0),
                    validity_minutes: String(cfg.minutes ?? 0),
                    validity_cron: rule.cron_expr || '',
                    validity_shard_id: String(rule.shard_id ?? 0),
                }));
            } catch { /* 忽略回填失败 */ }
        })();
        setSelectedModel(null);
        setEditingModelId(model.id);
        setIsEditorVisible(true);
        setErrorMessage('');
        closeFieldModal();
        setModelNotifyOpen(false);
        setModelNullAlertFieldsOpen(false);
        setSearchParams({edit: model.id});
        setInheritDataPlans([]);
    };

    const openCopyModal = (model) => {
        const baseID = (model.model_id || '').trim();
        const existingIDs = new Set(models.map((m) => m.model_id));
        let copyID = baseID ? `${baseID}_copy` : '';
        let n = 2;
        while (copyID && existingIDs.has(copyID)) {
            copyID = `${baseID}_copy${n}`;
            n++;
        }
        setCopyForm({
            model_id: copyID,
            name: model.name + ' 副本',
            description: model.description || '',
            category: model.category || '',
            category_l1: model.category_l1 || '',
            category_l3: model.category_l3 || '',
            approval_enabled: Boolean(model.approval_enabled),
            approver_ids: [],
            is_hidden: Boolean(model.is_hidden),
            auto_match_enabled: Boolean(model.auto_match_enabled),
            auto_match_cron: model.auto_match_cron || AUTO_MATCH_CRON_DEFAULT,
            null_alert: Boolean(model.null_alert),
            null_alert_fields: Array.isArray(model.null_alert_fields)
                ? [...model.null_alert_fields]
                : (typeof model.null_alert_fields === 'string' ? (() => { try { return JSON.parse(model.null_alert_fields) || []; } catch { return []; } })() : []),
            null_alert_mode: model.null_alert_mode || 'repeat',
            null_alert_interval_hours: typeof model.null_alert_interval_hours === 'number' && model.null_alert_interval_hours >= 1 ? model.null_alert_interval_hours : 24,
            notify_config_ids: Array.isArray(model.notify_config_ids)
                ? [...model.notify_config_ids]
                : (typeof model.notify_config_ids === 'string' ? (() => { try { return JSON.parse(model.notify_config_ids) || []; } catch { return []; } })() : []),
            validity_enabled: false,
            validity_days: VALIDITY_DEFAULT.validity_days,
            validity_hours: VALIDITY_DEFAULT.validity_hours,
            validity_minutes: VALIDITY_DEFAULT.validity_minutes,
            validity_cron: VALIDITY_DEFAULT.validity_cron,
            validity_shard_id: VALIDITY_DEFAULT.validity_shard_id,
        });
        // 异步继承源模型的时效配置：若源模型已有时效规则，则默认开启并沿用其参数
        fetchValidityRuleByModel([model.id, model.model_id]).then((rule) => {
            if (!rule) return;
            let cfg = rule.validation_config;
            if (typeof cfg === 'string') { try { cfg = JSON.parse(cfg); } catch { cfg = {}; } }
            cfg = cfg || {};
            setCopyForm((prev) => ({
                ...prev,
                validity_enabled: rule.enabled !== false,
                validity_days: String(cfg.days ?? 1),
                validity_hours: String(cfg.hours ?? 0),
                validity_minutes: String(cfg.minutes ?? 0),
                validity_cron: rule.cron_expr || VALIDITY_DEFAULT.validity_cron,
                validity_shard_id: String(rule.shard_id ?? 0),
            }));
        }).catch(() => {});
        setCopyModalOpen(true);
    };

    const handleCopySubmit = async () => {
        if (!selectedModel) return;
        if (!copyForm.model_id.trim()) {
            alert('模型 ID 不能为空');
            return;
        }
        if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(copyForm.model_id.trim())) {
            alert('模型 ID 只能包含字母、数字和下划线，且不能以数字开头');
            return;
        }
        if (!copyForm.name.trim()) {
            alert('模型名称不能为空');
            return;
        }
        if (!copyForm.category_l1.trim()) {
            alert('一级分类不能为空');
            return;
        }
        if (copyForm.approval_enabled && copyForm.approver_ids.length === 0) {
            alert('开启入库审批后，请至少选择一位审批人');
            return;
        }
        if (copyForm.null_alert && (!copyForm.notify_config_ids || copyForm.notify_config_ids.length === 0)) {
            alert('开启空值告警后，必须选择至少一种通知方式');
            return;
        }
        if (copyForm.null_alert && (!copyForm.null_alert_fields || copyForm.null_alert_fields.length === 0)) {
            alert('开启空值告警后，请至少选择一个需要告警的字段');
            return;
        }
        setCopySubmitting(true);
        try {
            const copyResp = await api.copyModel(selectedModel.id, {
                model_id: copyForm.model_id.trim(),
                name: copyForm.name.trim(),
                description: copyForm.description.trim(),
                category: copyForm.category.trim(),
                category_l1: copyForm.category_l1.trim(),
                category_l3: copyForm.category_l3.trim(),
                approval_enabled: copyForm.approval_enabled,
                approver_ids: copyForm.approver_ids,
                is_hidden: copyForm.is_hidden,
                auto_match_enabled: copyForm.auto_match_enabled,
                auto_match_cron: copyForm.auto_match_cron,
                null_alert: copyForm.null_alert,
                null_alert_fields: copyForm.null_alert_fields,
                null_alert_mode: copyForm.null_alert_mode || 'repeat',
                null_alert_interval_hours: parseInt(copyForm.null_alert_interval_hours, 10) || 24,
                notify_config_ids: copyForm.notify_config_ids,
            });
            // 开启时效配置时，为副本模型创建默认有效性规则（与新建模型流程一致）
            if (copyForm.validity_enabled && copyResp && copyResp.id) {
                const vResp = await fetch(`${getCmdbApiBase()}/api/data-validity/rules`, {
                    method: 'POST',
                    headers: getValidityHeaders(),
                    body: JSON.stringify({
                        name: `${copyForm.name.trim() || '新模型'}数据有效性规则`,
                        model_id: copyResp.id,
                        model_name: copyForm.name.trim(),
                        check_field: 'updated_at',
                        validation_type: 'recent',
                        validation_config: {
                            days: parseInt(copyForm.validity_days, 10) || 0,
                            hours: parseInt(copyForm.validity_hours, 10) || 0,
                            minutes: parseInt(copyForm.validity_minutes, 10) || 0,
                        },
                        cron_expr: (copyForm.validity_cron || '').trim(),
                        shard_id: parseInt(copyForm.validity_shard_id, 10) || 0,
                    }),
                });
                if (!vResp.ok) {
                    const e = await vResp.json().catch(() => ({}));
                    throw new Error(e.error || '创建时效规则失败');
                }
            }
            setCopyModalOpen(false);
            await loadData();
        } catch (error) {
            if ((error.message || '').includes('模型 ID 已存在')) {
                setCopyModalOpen(false);
                await loadData();
            } else {
                alert(error.message || '复制模型失败');
                // 时效规则创建失败时副本模型可能已生成，刷新列表避免视图不同步
                await loadData();
            }
        } finally {
            setCopySubmitting(false);
        }
    };

    const updateField = (fieldId, updater) => {
        setForm((prev) => ({
            ...prev,
            fields: prev.fields.map((field) => {
                if (field.id !== fieldId) return field;
                return typeof updater === 'function' ? updater(field) : {...field, ...updater};
            }),
        }));
    };

    const openCreateFieldModal = () => {
        setEditingFieldId('');
        setFieldDraft(createEmptyField());
        setFieldAlertTestResult(null);
        setIsFieldModalOpen(true);
    };

    const openInheritModal = () => {
        setInheritSourceIds([]);
        setInheritFieldsCache({});
        setInheritSelected([]);
        setInheritModalOpen(true);
    };

    // 可选作继承来源的模型：排除当前正在编辑的模型自身、排除已加入的模型
    const inheritSourceOptions = useMemo(() => {
        return models
            .filter((m) => m.id !== editingModelId && !inheritSourceIds.includes(m.id))
            .map((m) => ({value: m.id, label: `${m.name}（${m.model_id}）`}));
    }, [models, editingModelId, inheritSourceIds]);

    // 每个来源模型的可继承字段（fields 由列表接口带回，缺失时兜底请求详情）
    const inheritModelInfos = useMemo(() => {
        return inheritSourceIds.map((id) => {
            const model = models.find((m) => m.id === id || m.model_id === id);
            return {id, model, fields: inheritFieldsCache[id] || []};
        });
    }, [inheritSourceIds, inheritFieldsCache, models]);

    // 继承键：所有所选模型都存在的同名唯一字段；同名但类型不一致视为冲突
    const inheritCommonUniques = useMemo(() => {
        if (inheritModelInfos.length === 0) return [];
        const defsByName = new Map();
        inheritModelInfos.forEach(({fields}) => {
            const names = new Set();
            fields.forEach((f) => {
                const n = String(f.name || '').trim();
                if (f.unique && n && !names.has(n)) {
                    names.add(n);
                    if (!defsByName.has(n)) defsByName.set(n, []);
                    defsByName.get(n).push(f);
                }
            });
        });
        return [...defsByName.entries()]
            .filter(([, defs]) => defs.length === inheritModelInfos.length)
            .map(([name, defs]) => ({
                name,
                field: defs[0],
                typeConflict: defs.some((d) => (d.type || 'string') !== (defs[0].type || 'string')),
            }));
    }, [inheritModelInfos]);

    // 字段合并视图：跨模型同名字段合并为一行（继承后是同一列，数据按继承键拼接）
    const inheritRows = useMemo(() => {
        const map = new Map();
        inheritModelInfos.forEach(({id, model}) => {
            (inheritFieldsCache[id] || []).forEach((f) => {
                const name = String(f.name || '').trim();
                if (!name) return;
                if (!map.has(name)) map.set(name, {name, defs: [], sources: [], requiredCount: 0});
                const row = map.get(name);
                row.defs.push(f);
                row.sources.push(model?.name || id);
                if (f.required) row.requiredCount += 1;
            });
        });
        const commonNames = new Set(inheritCommonUniques.map((u) => u.name));
        return [...map.values()].map((row) => {
            const baseType = row.defs[0]?.type || 'string';
            return {
                ...row,
                isCommonUnique: commonNames.has(row.name),
                typeConflict: row.defs.some((d) => (d.type || 'string') !== baseType),
                uniqueNotCommon: !commonNames.has(row.name) && row.defs.some((d) => d.unique),
            };
        });
    }, [inheritModelInfos, inheritFieldsCache, inheritCommonUniques]);

    // 阻断性问题：不满足则无法保证多模型数据可按同一唯一键拼接
    const inheritErrors = useMemo(() => {
        const errs = [];
        if (inheritModelInfos.length === 0) return errs;
        const modelsNoUnique = inheritModelInfos.filter((mi) => !mi.fields.some((f) => f.unique));
        modelsNoUnique.forEach(({model}) => errs.push(
            `模型「${model?.name || ''}」没有唯一字段，其数据无法与其他模型按唯一键拼接（请先在该模型中定义唯一字段）`
        ));
        if (modelsNoUnique.length === 0 && inheritCommonUniques.length === 0) {
            errs.push('所选模型之间没有共同的唯一字段（字段同名才会被视为同一数据键），无法把多个模型的数据拼接进新模型');
        }
        inheritCommonUniques.filter((u) => u.typeConflict).forEach((u) => errs.push(
            `继承键「${u.name}」在各来源模型中的字段类型不一致，无法作为同一列拼接数据`
        ));
        inheritRows.filter((r) => !r.isCommonUnique && r.typeConflict && inheritSelected.includes(r.name)).forEach((r) => errs.push(
            `字段「${r.name}」在模型 ${r.sources.join('、')} 中类型不一致，请取消勾选或调整源模型定义`
        ));
        const commonNameSet = new Set(inheritCommonUniques.map((u) => u.name));
        form.fields.filter((f) => f.unique)
            .map((f) => String(f.name || '').trim())
            .filter((n) => n && !commonNameSet.has(n))
            .forEach((n) => errs.push(
                `当前模型已有唯一字段「${n}」，与继承键（${[...commonNameSet].join('、') || '无'}）不一致，多模型数据无法共用同一主键`
            ));
        return errs;
    }, [inheritModelInfos, inheritCommonUniques, inheritRows, inheritSelected, form.fields]);

    // 非阻断提示
    const inheritHints = useMemo(() => {
        const hints = [];
        if (inheritRows.some((r) => r.uniqueNotCommon && inheritSelected.includes(r.name))) {
            hints.push('非共有的唯一字段继承后会自动降级为普通字段（若保留唯一约束，其他模型的数据会因缺列而冲突）');
        }
        if (inheritRows.some((r) => r.defs.length > 1 && r.requiredCount > 0 && r.requiredCount < r.defs.length)) {
            hints.push('同名字段仅在全部来源模型中都是必填时，继承后才保留必填属性');
        }
        return hints;
    }, [inheritRows, inheritSelected]);

    const addInheritSource = async (id) => {
        if (!id || inheritSourceIds.includes(id)) return;
        let list = inheritFieldsCache[id];
        if (!list) {
            const src = models.find((m) => m.id === id || m.model_id === id);
            let fields = src?.fields;
            if (fields === undefined || fields === null) {
                try {
                    const detail = await api.getModel(id);
                    fields = detail?.fields;
                } catch {
                    fields = [];
                }
            }
            list = getInheritableFields(fields);
            setInheritFieldsCache((prev) => ({...prev, [id]: list}));
        }
        setInheritSourceIds((prev) => (prev.includes(id) ? prev : [...prev, id]));
        // 默认全选新模型的字段（继承键在确认时仍会强制并入）
        setInheritSelected((prev) => [...new Set([...prev, ...list.map((f) => String(f.name).trim())])]);
    };

    const removeInheritSource = (id) => {
        const remaining = inheritSourceIds.filter((x) => x !== id);
        setInheritSourceIds(remaining);
        const validNames = new Set();
        remaining.forEach((rid) => (inheritFieldsCache[rid] || []).forEach((f) => validNames.add(String(f.name).trim())));
        setInheritSelected((prev) => prev.filter((n) => validNames.has(n)));
    };

    const toggleInheritField = (name, checked) => {
        setInheritSelected((prev) => (checked
            ? [...new Set([...prev, name])]
            : prev.filter((k) => k !== name)));
    };

    const setAllOptionalInheritFields = (checked) => {
        const locked = inheritRows.filter((r) => r.isCommonUnique).map((r) => r.name);
        const optional = checked
            ? inheritRows.filter((r) => !r.isCommonUnique && !r.typeConflict).map((r) => r.name)
            : [];
        setInheritSelected([...new Set([...locked, ...optional])]);
    };

    const inheritCheckedCount = useMemo(
        () => new Set([...inheritSelected, ...inheritCommonUniques.map((u) => u.name)]).size,
        [inheritSelected, inheritCommonUniques]
    );

    // 同一来源模型的计划只保留最新一份（重复确认继承时覆盖）
    const mergeInheritPlans = (prev, incoming) => {
        const byId = new Map(prev.map((p) => [p.sourceDefId, p]));
        incoming.forEach((p) => byId.set(p.sourceDefId, p));
        return [...byId.values()];
    };

    // 数据继承的核心执行：读全部来源模型实例 -> 按继承键（共同唯一字段）并集拼接 -> 批量导入目标模型。
    // 更新按目标模型的唯一键匹配，重复执行等价于增量同步，不会重复建数据。
    const runInheritDataImport = async (targetDefId, plans, targetFieldNames) => {
        const normVal = (v) => (v === undefined || v === null ? '' : String(v).trim());
        const rowMap = new Map(); // 继承键拼接值 -> 合并后的数据行
        const sourceErrors = [];
        for (const plan of plans) {
            let items = [];
            try {
                const res = await api.exportModelInstances({model_definition_id: plan.sourceDefId});
                items = res.items || [];
            } catch (e) {
                sourceErrors.push(`读取「${plan.sourceName}」的数据失败：${e.message || e}`);
                continue;
            }
            items.forEach((inst) => {
                let data = inst?.data;
                if (typeof data === 'string') {
                    try { data = JSON.parse(data); } catch { data = null; }
                }
                if (!data || typeof data !== 'object') return;
                const keyParts = plan.keyFields.map((k) => normVal(data[k]));
                if (keyParts.some((p) => !p)) return; // 缺继承键的行无法拼接，跳过
                const key = keyParts.join('\u0000');
                if (!rowMap.has(key)) rowMap.set(key, {});
                const row = rowMap.get(key);
                plan.fieldNames.forEach((fname) => {
                    if (!targetFieldNames.has(fname)) return;
                    const v = data[fname];
                    if (v === undefined || v === null || v === '') return;
                    // 排在前面的来源优先，后面的来源只补空字段
                    if (row[fname] === undefined) row[fname] = v;
                });
            });
        }
        const rows = [...rowMap.values()];
        if (rows.length === 0) return {merged: 0, successCount: 0, updateCount: 0, failCount: 0, warnCount: 0, sourceErrors};
        const result = await api.batchImportInstances({
            model_definition_id: targetDefId,
            items: rows,
            update_by_unique: true,
        });
        return {
            merged: rows.length,
            successCount: result.successCount || 0,
            updateCount: result.updateCount || 0,
            failCount: result.failCount || 0,
            warnCount: result.warnCount || (Array.isArray(result.warnings) ? result.warnings.length : 0),
            sourceErrors,
        };
    };

    const handleInheritConfirm = () => {
        if (inheritErrors.length > 0) {
            alert(`无法继承，请先解决以下问题：\n${inheritErrors.map((e, i) => `${i + 1}. ${e}`).join('\n')}`);
            return;
        }
        const lockedNames = new Set(inheritCommonUniques.map((u) => u.name));
        const keys = new Set([...inheritSelected, ...lockedNames]);
        const chosenRows = inheritRows.filter((r) => keys.has(r.name));
        if (chosenRows.length === 0) {
            alert('请至少选择一个要继承的字段');
            return;
        }
        // 记录数据继承计划：保存模型后按继承键合并导入各来源模型的数据
        const planInfos = inheritModelInfos.map((mi) => {
            const sourceNames = new Set((mi.fields || []).map((f) => String(f.name || '').trim()).filter(Boolean));
            return {
                sourceDefId: mi.id,
                sourceModelId: mi.model?.model_id || '',
                sourceName: mi.model?.name || mi.model?.model_id || mi.id,
                keyFields: [...lockedNames],
                fieldNames: [...keys].filter((n) => sourceNames.has(n)),
            };
        });
        setInheritDataPlans((prev) => mergeInheritPlans(prev, planInfos));
        // 持久化到模型配置，便于展示徽章和后续一键同步
        setForm((prev) => ({...prev, inherited_from: mergeInheritPlans(prev.inherited_from || [], planInfos)}));
        const existingNames = new Set(
            form.fields.map((f) => String(f.name || '').trim()).filter(Boolean)
        );
        const added = [];
        const skipped = [];
        const demoted = [];
        chosenRows.forEach((row, i) => {
            if (existingNames.has(row.name)) {
                skipped.push(row.name);
                return;
            }
            existingNames.add(row.name);
            // 同名字段合并为一列：以唯一定义优先，否则取第一个来源的定义
            const baseDef = row.defs.find((d) => d.unique) || row.defs[0];
            const isUniqueKey = lockedNames.has(row.name);
            if (!isUniqueKey && row.defs.some((d) => d.unique)) demoted.push(row.name);
            added.push(cloneInheritedField({
                ...baseDef,
                unique: isUniqueKey,
                // 必填合并策略：所有来源都必填才保持必填，避免其他模型的数据无法入库
                required: row.defs.every((d) => d.required),
            }, i));
        });
        if (added.length === 0) {
            // 字段全部重名也允许确认：保存模型后仍会按继承键重新合并导入来源数据
            setInheritModalOpen(false);
            alert(`所选字段与当前模型全部重名${skipped.length ? `（跳过：${skipped.join('、')}）` : ''}，字段未新增；点击「保存」后将按继承键重新合并导入来源模型的数据`);
            return;
        }
        setForm((prev) => {
            // 去掉新建时的空白占位字段，把继承字段追加在自定义字段之后、系统字段由排序自动置底
            const kept = prev.fields.filter((f) => String(f.name || '').trim());
            return {...prev, fields: [...kept, ...added]};
        });
        setInheritModalOpen(false);
        const notes = [`已继承 ${added.length} 个字段`];
        if (skipped.length > 0) notes.push(`${skipped.length} 个字段因与当前模型重名被跳过：${skipped.join('、')}`);
        if (demoted.length > 0) notes.push(`非共有唯一字段已降级为普通字段：${demoted.join('、')}`);
        notes.push('点击「保存」后将自动合并导入来源模型的数据');
        alert(notes.join('；'));
    };

    const openEditFieldModal = (field) => {
        setEditingFieldId(field.id);
        setFieldAlertTestResult(null);
        // 关联模型下拉的选项值是模型主键 uuid；导入的模型可能存的是业务 model_id 字符串，
        // 这里双键(id/model_id)解析成 uuid 回填；解析不到则原样保留（下拉留空，用户重选）
        const resolveRefToUuid = (v) => {
            if (!v) return v;
            const m = models.find(mm => mm.id === v || mm.model_id === v);
            return m ? m.id : v;
        };
        setFieldDraft({
            ...createEmptyField(),
            ...field,
            enum_options: field.enum_options || [],
            display_transform: field.display_transform || '',
            display_unit: field.display_unit || '',
            display_avatar: Boolean(field.display_avatar),
            badge_style: Boolean(field.badge_style),
            badge_color: field.badge_color || '',
            badge_text_color: field.badge_text_color || '',
            value_script: field.value_script || '',
            value_script_lang: field.value_script_lang || '',
            field_alert: createEmptyFieldAlert(field.field_alert),
            ref_model: {
                model_id: resolveRefToUuid(field.ref_model?.model_id || ''),
                field_name: field.ref_model?.field_name || '',
            },
            relation: {
                model_id: resolveRefToUuid(field.relation?.model_id || ''),
                relation_type: field.relation?.relation_type || 'oneToOne',
                foreign_key: field.relation?.foreign_key || '',
                display_field: field.relation?.display_field || '',
                local_display_field: field.relation?.local_display_field || '',
                match_rules: field.relation?.match_rules || [],
                match_mode: field.relation?.match_mode || 'and',
                auto_generated: Boolean(field.relation?.auto_generated),
                source_model_id: resolveRefToUuid(field.relation?.source_model_id || ''),
                source_model_name: field.relation?.source_model_name || '',
                source_field_id: field.relation?.source_field_id || '',
                source_field_name: field.relation?.source_field_name || '',
            },
        });
        setIsFieldModalOpen(true);
    };

    const removeField = (fieldId) => {
        setForm((prev) => {
            if (prev.fields.length === 1) return prev;
            return {
                ...prev,
                fields: prev.fields.filter((field) => field.id !== fieldId),
            };
        });
    };

    // 反向关联字段（relation.auto_generated）由源模型托管，单纯从前端字段列表里删掉不管用：
    // 源模型下次保存时又会把它重新生成。所以这里走后端「双向解除」接口：
    // 第一次调用只取影响面预览（会连带删掉哪些字段、还剩多少关联数据），
    // 关系下仍有数据时后端直接拦截并提示先清理数据；无数据或只是历史遗留的反向字段才让删。
    const detachRelationField = async (field) => {
        const fieldKey = field.id || field.name;
        if (!editingModelId) {
            alert('模型尚未保存，无法解除关联关系，请先保存模型后再操作');
            return;
        }
        setDetachingRelationKey(fieldKey);
        try {
            const preview = await api.detachModelRelationField(editingModelId, {field_id: fieldKey});
            if (preview?.blocked) {
                alert(preview.message || '该关联关系下仍有数据，请先清理实例中的关联数据后再删除关系');
                return;
            }
            const confirmed = window.confirm(
                preview?.message || `确定删除关联关系字段「${field.label || field.name}」吗？该操作不可恢复。`
            );
            if (!confirmed) return;

            const res = await api.detachModelRelationField(editingModelId, {field_id: fieldKey, confirmed: true});
            // 后端已经改完库，这里把当前编辑态里的该字段也摘掉，避免随后保存又把旧定义写回去
            setForm((prev) => ({
                ...prev,
                fields: prev.fields.filter((item) => (item.id || item.name) !== fieldKey),
            }));
            alert(res?.message || '关联关系已解除');
            await loadData();
        } catch (error) {
            console.error(error);
            alert(error.message || '解除关联关系失败');
        } finally {
            setDetachingRelationKey('');
        }
    };

    const moveField = (fieldId, direction) => {
        setForm((prev) => {
            const idx = prev.fields.findIndex((f) => f.id === fieldId);
            if (idx === -1) return prev;
            if (direction === -idx) {
                const field = prev.fields[idx];
                const fields = prev.fields.filter((_, i) => i !== idx);
                fields.unshift(field);
                return {...prev, fields};
            }
            const target = idx + direction;
            if (target < 0 || target >= prev.fields.length) return prev;
            const fields = [...prev.fields];
            [fields[idx], fields[target]] = [fields[target], fields[idx]];
            return {...prev, fields};
        });
    };

    const updateFieldDraft = (updater) => {
        setFieldDraft((prev) => (typeof updater === 'function' ? updater(prev) : {...prev, ...updater}));
    };

    const addEnumOption = () => {
        const trimmed = enumInputValue.trim();
        if (!trimmed) return;
        setFieldDraft((prev) => {
            const currentOptions = prev.enum_options || [];
            if (currentOptions.some((opt) => normalizeEnumOption(opt).value === trimmed)) return prev;
            const color = '#6b7280';
            return {
                ...prev,
                enum_options: [...currentOptions, {value: trimmed, color}],
            };
        });
        setEnumInputValue('');
    };

    const removeEnumOption = (optionToRemove) => {
        setFieldDraft((prev) => ({
            ...prev,
            enum_options: (prev.enum_options || []).filter((option) => normalizeEnumOption(option).value !== optionToRemove),
        }));
    };

    const runValueScriptTest = async () => {
        const script = (fieldDraft.value_script || '').trim();
        if (!script) {
            setValueScriptTest({value: valueScriptTest.value, running: false, result: null, error: '请先填写脚本'});
            return;
        }
        setValueScriptTest((prev) => ({...prev, running: true, error: '', result: null}));
        try {
            const res = await api.testDisplayScript({
                lang: fieldDraft.value_script_lang === 'python2' ? 'python2' : 'python3',
                script,
                value: valueScriptTest.value,
            });
            setValueScriptTest((prev) => ({
                ...prev,
                running: false,
                result: res?.result ?? null,
                error: res?.note || '',
            }));
        } catch (error) {
            setValueScriptTest((prev) => ({...prev, running: false, error: error.message || '执行失败'}));
        }
    };

    const handleTestFieldAlert = async () => {
        const alertCfg = fieldDraft.field_alert;
        if (!alertCfg?.enabled) return;
        if (!alertCfg.notify_config_ids || alertCfg.notify_config_ids.length === 0) return;

        setFieldAlertTesting(true);
        setFieldAlertTestResult(null);
        try {
            const res = await api.testFieldAlert({
                notify_config_ids: alertCfg.notify_config_ids,
                template: alertCfg.template || '',
                model_name: form.name || form.model_id || '示例模型',
                field_label: fieldDraft.label || fieldDraft.name || '示例字段',
                field_name: fieldDraft.name || 'alert_field',
            });
            setFieldAlertTestResult({
                success: Boolean(res?.success),
                rendered_template: res?.preview || res?.rendered_template || '',
                results: (res?.results || []).map((r) => ({
                    channel_name: r.name || r.channel_name || '通知渠道',
                    config_type: r.config_type,
                    success: r.status === 'success' || Boolean(r.success),
                    error: r.error || (r.status === 'failed' ? '发送失败' : ''),
                })),
            });
        } catch (error) {
            setFieldAlertTestResult({
                success: false,
                rendered_template: '',
                results: [{channel_name: '测试请求', error: error.message || '请求失败', success: false}],
            });
        } finally {
            setFieldAlertTesting(false);
        }
    };

    const handleTestModelNullAlert = async () => {
        if (!form.null_alert) return;
        if (!form.notify_config_ids || form.notify_config_ids.length === 0) {
            alert('请先选择至少一种通知方式');
            return;
        }
        if (!form.null_alert_fields || form.null_alert_fields.length === 0) {
            alert('请先选择至少一个告警字段');
            return;
        }

        setModelNullAlertTesting(true);
        setModelNullAlertTestResult(null);

        const fieldLabels = (form.null_alert_fields || []).map(fn => {
            const f = (form.fields || []).find(x => (x.name || '').trim() === fn);
            return f ? (f.label || f.name) : fn;
        }).join('、');

        try {
            const res = await api.testFieldAlert({
                notify_config_ids: form.notify_config_ids,
                template: `【CMDB 空值告警测试】模型「{{model_name}}」中的必填字段 [${fieldLabels}] 检测到空值，请尽快完善！`,
                model_name: form.name || form.model_id || '示例模型',
                field_label: fieldLabels || '示例字段',
                field_name: (form.null_alert_fields || []).join(', '),
            });
            setModelNullAlertTestResult({
                success: Boolean(res?.success),
                rendered_template: res?.preview || res?.rendered_template || '',
                results: (res?.results || []).map((r) => ({
                    channel_name: r.name || r.channel_name || '通知渠道',
                    config_type: r.config_type,
                    success: r.status === 'success' || Boolean(r.success),
                    error: r.error || (r.status === 'failed' ? '发送失败' : ''),
                })),
            });
        } catch (error) {
            setModelNullAlertTestResult({
                success: false,
                rendered_template: '',
                results: [{channel_name: '测试请求', error: error.message || '请求失败', success: false}],
            });
        } finally {
            setModelNullAlertTesting(false);
        }
    };

    const saveFieldDraft = () => {
        const trimmedName = (fieldDraft.name || '').replace(/[\u00A0\u1680\u2000-\u200F\u202F\u205F\u2060-\u2064\u2066-\u2069\uFEFF\u00AD]/g, '').trim();
        const trimmedLabel = fieldDraft.label.trim();
        const nextDraft = {
            ...fieldDraft,
            name: trimmedName,
            label: trimmedLabel,
            ip_version: fieldDraft.type === 'ip' ? (fieldDraft.ip_version === 'ipv6' ? 'ipv6' : 'ipv4') : undefined,
            description: fieldDraft.description.trim(),
            default_value: fieldDraft.default_value,
            field_alert: (fieldDraft.type === 'date' || fieldDraft.type === 'datetime')
                ? createEmptyFieldAlert(fieldDraft.field_alert)
                : {enabled: false, notify_config_ids: [], template: ''},
            ref_model: fieldDraft.ref_model && fieldDraft.ref_model.model_id && fieldDraft.ref_model.field_name
                ? {
                    model_id: String(fieldDraft.ref_model.model_id).trim(),
                    field_name: String(fieldDraft.ref_model.field_name).trim(),
                }
                : {
                    model_id: '',
                    field_name: '',
                },
            relation: fieldDraft.type === 'relation'
                ? {
                    model_id: fieldDraft.relation?.model_id || '',
                    relation_type: fieldDraft.relation?.relation_type || 'oneToOne',
                    foreign_key: (fieldDraft.relation?.foreign_key || '').trim(),
                    display_field: (fieldDraft.relation?.display_field || '').trim(),
                    local_display_field: (fieldDraft.relation?.local_display_field || '').trim(),
                    match_rules: (fieldDraft.relation?.match_rules || []).filter((r) => r.source_field && r.target_field),
                    match_mode: fieldDraft.relation?.match_mode || 'and',
                    auto_generated: Boolean(fieldDraft.relation?.auto_generated),
                    source_model_id: fieldDraft.relation?.source_model_id || '',
                    source_model_name: fieldDraft.relation?.source_model_name || '',
                    source_field_id: fieldDraft.relation?.source_field_id || '',
                    source_field_name: fieldDraft.relation?.source_field_name || '',
                }
                : {
                    model_id: '',
                    relation_type: 'oneToOne',
                    foreign_key: '',
                    display_field: '',
                    local_display_field: '',
                    auto_generated: false,
                    source_model_id: fieldDraft.relation?.source_model_id || '',
                    source_model_name: fieldDraft.relation?.source_model_name || '',
                    source_field_id: fieldDraft.relation?.source_field_id || '',
                    source_field_name: fieldDraft.relation?.source_field_name || '',
                },
        };

        if (!trimmedName) {
            alert('字段名不能为空');
            return;
        }

        if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(trimmedName)) {
            alert('字段名只能包含字母、数字和下划线，且不能以数字开头');
            return;
        }

        if (nextDraft.type === 'relation' && !nextDraft.relation.model_id) {
            alert('关系字段必须选择关联模型');
            return;
        }

        if (nextDraft.type === 'relation') {
            const relType = normalizeRelationType(nextDraft.relation.relation_type);
            if (!RELATION_TYPE_VALUES.includes(relType)) {
                alert(`关系类型「${relType}」不受支持`);
                return;
            }
            nextDraft.relation.relation_type = relType;
        }

        if (nextDraft.field_alert?.enabled && (nextDraft.field_alert.notify_config_ids || []).length === 0) {
            alert('开启字段告警后，请至少选择一个通知配置');
            return;
        }

        if (nextDraft.field_alert?.enabled && nextDraft.field_alert.repeat_enabled) {
            const repeatInterval = Number(nextDraft.field_alert.repeat_interval);
            const repeatTimes = Number(nextDraft.field_alert.repeat_times);
            const repeatUnit = nextDraft.field_alert.repeat_unit;
            if (!repeatInterval || repeatInterval < 1) {
                alert('开启间隔重复发送后，重复发送的间隔至少配置 1');
                return;
            }
            if (repeatUnit !== 'hour' && repeatUnit !== 'day') {
                alert('重复发送的单位仅支持「小时」或「天」');
                return;
            }
            if (!repeatTimes || repeatTimes < 1) {
                alert('开启间隔重复发送后，重复发送的次数至少配置 1 次（加上首次至少共提醒 2 次）');
                return;
            }
            if (repeatTimes > 100) {
                alert('重复发送的次数最多 100 次');
                return;
            }
        }

        const duplicateField = form.fields.find((field) => field.name === trimmedName && field.id !== editingFieldId);
        if (duplicateField) {
            alert(`字段名称 ${trimmedName} 已存在`);
            return;
        }

        setForm((prev) => {
            if (editingFieldId) {
                return {
                    ...prev,
                    fields: prev.fields.map((field) => (field.id === editingFieldId ? nextDraft : field)),
                };
            }

            return {
                ...prev,
                fields: [...prev.fields, nextDraft],
            };
        });

        setErrorMessage('');
        closeFieldModal();
    };

    const getValidityHeaders = () => ({
        'Content-Type': 'application/json',
        ...(getStoredAuthToken() ? {Authorization: `Bearer ${getStoredAuthToken()}`} : {}),
    });

    // 查找某模型对应的时效规则（rule.model_id 存的是模型 uuid id，兼容旧的 model_id 字符串）
    const fetchValidityRuleByModel = async (modelIds) => {
        const base = getCmdbApiBase();
        const resp = await fetch(`${base}/api/data-validity/rules?per_page=999`, {headers: getValidityHeaders()});
        if (!resp.ok) return null;
        const data = await resp.json();
        const items = data.items || [];
        const ids = (modelIds || []).filter(Boolean).map(String);
        return items.find((r) => ids.includes(String(r.model_id))) || null;
    };

    // 保存模型后同步时效规则：复用时效管理（data-validity）后端 API，调度器按 shard_id 分片并发执行
    const syncValidityRule = async (modelUuid, modelIdStr, modelName) => {
        if (!modelUuid) return;
        const base = getCmdbApiBase();
        const existing = await fetchValidityRuleByModel([modelUuid, modelIdStr]);
        if (!form.validity_enabled) {
            if (existing && existing.enabled !== false) {
                await fetch(`${base}/api/data-validity/rules/${existing.id}/toggle`, {
                    method: 'PATCH', headers: getValidityHeaders(), body: JSON.stringify({enabled: false}),
                });
            }
            return;
        }
        const rulePayload = {
            name: (form.validity_rule_name || '').trim() || `${modelName}数据有效性规则`,
            model_id: modelUuid,
            model_name: modelName,
            check_field: 'updated_at',
            validation_type: 'recent',
            validation_config: {
                days: parseInt(form.validity_days, 10) || 0,
                hours: parseInt(form.validity_hours, 10) || 0,
                minutes: parseInt(form.validity_minutes, 10) || 0,
            },
            cron_expr: (form.validity_cron || '').trim(),
            shard_id: parseInt(form.validity_shard_id, 10) || 0,
        };
        if (existing) {
            // 规则参数只允许在时效管理页面修改：这里不覆盖表单配置，仅用最新规则值同步模型显示名，避免旧快照回写
            let cfg = existing.validation_config;
            if (typeof cfg === 'string') { try { cfg = JSON.parse(cfg); } catch { cfg = {}; } }
            const putPayload = {
                name: existing.name || `${modelName}数据有效性规则`,
                model_id: existing.model_id || modelUuid,
                model_name: modelName,
                check_field: existing.check_field || 'updated_at',
                validation_type: existing.validation_type || 'recent',
                validation_config: cfg || {},
                cron_expr: existing.cron_expr || '',
                shard_id: existing.shard_id ?? 0,
            };
            const resp = await fetch(`${base}/api/data-validity/rules/${existing.id}`, {
                method: 'PUT', headers: getValidityHeaders(), body: JSON.stringify(putPayload),
            });
            if (!resp.ok) {
                const e = await resp.json().catch(() => ({}));
                throw new Error(e.error || '更新时效规则失败');
            }
            if (existing.enabled === false) {
                await fetch(`${base}/api/data-validity/rules/${existing.id}/toggle`, {
                    method: 'PATCH', headers: getValidityHeaders(), body: JSON.stringify({enabled: true}),
                });
            }
        } else {
            const resp = await fetch(`${base}/api/data-validity/rules`, {
                method: 'POST', headers: getValidityHeaders(), body: JSON.stringify(rulePayload),
            });
            if (!resp.ok) {
                const e = await resp.json().catch(() => ({}));
                throw new Error(e.error || '创建时效规则失败');
            }
        }
    };

    const handleSubmit = async () => {
        const payload = {
            model_id: form.model_id.trim(),
            name: form.name.trim(),
            description: form.description.trim(),
            category: form.category.trim(),
            category_l1: form.category_l1.trim(),
            category_l3: form.category_l3.trim(),
            approval_enabled: form.approval_enabled,
            approver_ids: form.approver_ids,
            is_hidden: form.is_hidden,
            auto_match_enabled: form.auto_match_enabled,
            auto_match_cron: form.auto_match_cron.trim(),
            null_alert: form.null_alert,
            null_alert_fields: form.null_alert_fields,
            null_alert_mode: form.null_alert_mode || 'repeat',
            null_alert_interval_hours: parseInt(form.null_alert_interval_hours, 10) || 24,
            notify_config_ids: form.notify_config_ids,
            inherited_from: form.inherited_from || [],
            fields: form.fields.map(normalizeFieldForSubmit),
        };

        if (!payload.model_id) {
            alert('模型 ID 不能为空');
            return;
        }

        if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(payload.model_id)) {
            alert('模型 ID 只能包含字母、数字和下划线，且不能以数字开头');
            return;
        }

        if (!payload.name) {
            alert('模型名称不能为空');
            return;
        }

        if (!payload.category_l1) {
            alert('一级分类不能为空');
            return;
        }

        if (payload.fields.length === 0) {
            alert('至少需要定义一个字段');
            return;
        }

        if (payload.auto_match_cron) {
            const parts = payload.auto_match_cron.split(/\s+/);
            if (parts.length !== 5 && parts.length !== 6) {
                alert('自动匹配 Cron 表达式需为 5 段（分 时 日 月 星期）或 6 段，留空则不自动调度');
                return;
            }
        }

        if (payload.approval_enabled && payload.approver_ids.length === 0) {
            alert('开启入库审批后，请至少选择一位审批人');
            return;
        }

        if (payload.null_alert && (!payload.notify_config_ids || payload.notify_config_ids.length === 0)) {
            alert('开启空值告警后，必须选择至少一种通知方式');
            return;
        }

        if (payload.null_alert && (!payload.null_alert_fields || payload.null_alert_fields.length === 0)) {
            alert('开启空值告警后，请至少选择一个需要告警的字段');
            return;
        }

        setSubmitting(true);

        try {
            let modelUuid = editingModelId;
            if (editingModelId) {
                await api.updateModel(editingModelId, payload);
            } else {
                await api.createModel(payload);
                // 创建接口不返回模型 uuid，重新拉取列表按 model_id 定位，时效规则需要以 uuid 作为 model_id
                const list = await api.listModels({per_page: 10000}).catch(() => null);
                const created = (list?.items || list || []).find((m) => m.model_id === payload.model_id);
                modelUuid = created?.id || '';
            }

            // 数据继承：模型结构已保存，把来源模型的数据按继承键（共同唯一字段）合并导入本模型
            if (inheritDataPlans.length > 0) {
                const parts = [];
                try {
                    if (!modelUuid) {
                        parts.push('未定位到保存后的模型，数据未导入');
                    } else {
                        const targetNames = new Set(payload.fields.map((f) => String(f.name || '').trim()).filter(Boolean));
                        const imp = await runInheritDataImport(modelUuid, inheritDataPlans, targetNames);
                        imp.sourceErrors.forEach((e) => parts.push(e));
                        if (imp.merged === 0) {
                            parts.push('来源模型暂无带继承键的数据');
                        } else {
                            const seg = [`拼接 ${imp.merged} 行：新增 ${imp.successCount} 条，更新 ${imp.updateCount} 条`];
                            if (imp.failCount > 0) seg.push(`失败 ${imp.failCount} 条`);
                            if (imp.warnCount > 0) seg.push(`关联留空 ${imp.warnCount} 条`);
                            parts.push(seg.join('、'));
                        }
                    }
                } catch (ie) {
                    parts.push(`导入失败：${ie.message || ie}`);
                }
                setInheritDataPlans([]);
                alert(`模型已保存；数据继承：${parts.join('；') || '完成'}`);
            }

            try {
                await syncValidityRule(modelUuid, payload.model_id, payload.name);
            } catch (ve) {
                console.error(ve);
                alert(`模型已保存，但时效配置同步失败：${ve.message || ve}`);
            }

            resetForm();
            await loadData();
        } catch (error) {
            console.error(error);
            alert(error.message || '保存模型失败');
        } finally {
            setSubmitting(false);
        }
    };

    const handleDelete = async (modelId, modelName) => {
        const msg = `确定删除模型「${modelName || ''}」吗？`;
        if (!window.confirm(msg)) return;
        try {
            setErrorMessage('');
            setDeleteAlert({open: false, message: ''});
            await api.deleteModel(modelId);
            if (pendingModelRef.current?.id === modelId) {
                pendingModelRef.current = null;
            }
            setSelectedModel((prev) => (prev?.id === modelId ? null : prev));
            if (editingModelId === modelId) {
                resetForm();
            }
            await loadData();
        } catch (error) {
            console.error(error);
            setDeleteAlert({open: true, message: error.message || '删除模型失败'});
        }
    };

    const handleLogout = async () => {
        await logout();
        navigate('/login', {replace: true});
    };

    const [syncingInherited, setSyncingInherited] = useState(false);
    const handleSyncInheritedData = async () => {
        if (!selectedModel?.id) return;
        const plans = Array.isArray(selectedModel.inherited_from) ? selectedModel.inherited_from : [];
        if (plans.length === 0) {
            alert('当前模型没有继承配置，请先在编辑页执行“模型继承”并保存');
            return;
        }
        if (syncingInherited) return;
        const nameList = plans.map(p => p.sourceName || p.sourceModelId || p.sourceDefId).join('、');
        if (!window.confirm(`将按继承规则从来源模型同步数据：\n${nameList}\n\n按继承键并集拼接，已存在按唯一键更新，不会重复创建。是否继续？`)) return;
        setSyncingInherited(true);
        try {
            const targetNames = new Set((selectedModel.fields || []).map(f => String(f.name || '').trim()).filter(Boolean));
            const imp = await runInheritDataImport(selectedModel.id, plans, targetNames);
            const parts = [];
            imp.sourceErrors.forEach((e) => parts.push(e));
            if (imp.merged === 0) parts.push('来源模型暂无带继承键的数据');
            else {
                const seg = [`拼接 ${imp.merged} 行：新增 ${imp.successCount} 条，更新 ${imp.updateCount} 条`];
                if (imp.failCount > 0) seg.push(`失败 ${imp.failCount} 条`);
                if (imp.warnCount > 0) seg.push(`关联留空 ${imp.warnCount} 条`);
                parts.push(seg.join('、'));
            }
            alert(`数据继承同步完成：${parts.join('；') || '完成'}`);
        } catch (e) {
            console.error(e);
            alert(e.message || '同步继承数据失败');
        } finally {
            setSyncingInherited(false);
        }
    };

    const handleImportFile = (file) => {
        setImportNote('');
        if (!file.name.endsWith('.json') && file.type !== 'application/json') {
            setImportError('请选择 JSON 格式的文件');
            return;
        }
        const reader = new FileReader();
        reader.onload = (e) => {
            try {
                const data = JSON.parse(e.target.result);
                if (!data || typeof data !== 'object') {
                    setImportError('文件内容不是有效的 JSON 对象');
                    return;
                }
                const normalizedFields = normalizeImportFields(data.fields);

                const existingModelIDs = new Set(models.map(m => m.model_id));
                let modelId = data.model_id || '';
                if (existingModelIDs.has(modelId)) {
                    const baseId = modelId;
                    let candidate = `${baseId}_import`;
                    let n = 2;
                    while (existingModelIDs.has(candidate)) {
                        candidate = `${baseId}_import${n}`;
                        n++;
                    }
                    modelId = candidate;
                }

                // 关系引用归一化：文件内自引用(源环境uuid)映射到改名后的模型；其余按当前环境双键解析
                const uuidToModelID = new Map();
                if (data.id && modelId) uuidToModelID.set(String(data.id), modelId);
                const anchor = buildRelationAnchor(models.map(m => ({modelId: m.model_id, fields: m.fields})));
                const {fields: relFixedFields, droppedInverses} = normalizeImportedRelationRefs(normalizedFields, models, uuidToModelID, null, anchor);
                setImportNote(droppedInverses.length > 0
                    ? `已剔除 ${droppedInverses.length} 个反向托管字段（${droppedInverses.map(f => f.label || f.name).join('、')}）：其对端模型不在当前环境，正向关联创建/更新时系统会自动重建`
                    : '');

                setImportData(data);
                setImportFileName(file.name);
                const importedMeta = normalizeImportedModelMeta(data);
                setImportForm({
                    model_id: modelId,
                    name: data.name || '',
                    description: data.description || '',
                    category_l1: data.category_l1 || '',
                    category: data.category || '',
                    category_l3: data.category_l3 || '',
                    ...importedMeta,
                    fields: relFixedFields,
                });
                setImportError('');
            } catch (err) {
                setImportError('JSON 解析失败：' + err.message);
            }
        };
        reader.readAsText(file);
    };

    const handleImportSubmit = async () => {
        if (!importForm.model_id.trim()) {
            setImportError('模型 ID 不能为空');
            return;
        }
        if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(importForm.model_id.trim())) {
            setImportError('模型 ID 只能包含字母、数字和下划线，且不能以数字开头');
            return;
        }
        if (!importForm.name.trim()) {
            setImportError('模型名称不能为空');
            return;
        }
        if (!importForm.category_l1.trim()) {
            setImportError('一级分类不能为空');
            return;
        }
        if (importForm.fields.length === 0) {
            setImportError('至少需要包含一个字段');
            return;
        }
        if (importForm.null_alert && (importForm.null_alert_fields || []).length === 0) {
            setImportError('已开启空值告警，请至少选择一个告警字段');
            return;
        }
        if (importForm.null_alert && (importForm.notify_config_ids || []).length === 0) {
            setImportError('已开启空值告警，请至少选择一个通知方式');
            return;
        }

        setImportSubmitting(true);
        try {
            const payload = {
                model_id: importForm.model_id.trim(),
                name: importForm.name.trim(),
                description: importForm.description.trim(),
                category: importForm.category.trim(),
                category_l1: importForm.category_l1.trim(),
                category_l3: importForm.category_l3.trim(),
                // 模型级属性：只提交导出文件里出现过的键（老文件无此字段时不擅自覆盖默认值）
                ...normalizeImportedModelMeta({...importData, ...importForm}),
                // 通知方式属于目标环境本地选择，不随文件导入，由表单里手动挑选
                ...(importForm.null_alert ? {notify_config_ids: importForm.notify_config_ids || []} : {}),
                approval_enabled: false,
                approver_ids: [],
                // 兜底：关联模型不存在时不阻断导入，保留软引用，目标模型导入后自动生效
                allow_missing_relation: true,
                fields: importForm.fields.map(normalizeFieldForSubmit),
            };
            await api.createModel(payload);
            setImportModalOpen(false);
            setImportData(null);
            setImportFileName('');
            setImportForm({
                model_id: '',
                name: '',
                description: '',
                category_l1: '',
                category: '',
                category_l3: '',
                is_hidden: false,
                null_alert: false,
                null_alert_fields: [],
                null_alert_mode: 'repeat',
                null_alert_interval_hours: 24,
                fields: []
            });
            setImportError('');
            setImportNote('');
            await loadData();
        } catch (error) {
            const msg = error.message || '';
            if (msg.includes('模型 ID 已存在')) {
                setImportError('模型 ID 已存在，请修改后重新导入');
            } else if (msg.includes('模型名称已存在')) {
                setImportError('模型名称已存在，请修改后重新导入');
            } else {
                setImportError(msg || '导入失败，请重试');
            }
        } finally {
            setImportSubmitting(false);
        }
    };

    // 重置导入弹窗的全部状态
    const resetImportState = () => {
        setImportModalOpen(false);
        setImportTab('single');
        setImportData(null);
        setImportFileName('');
        setImportError('');
        setImportNote('');
        setImportBatchItems(null);
        setImportForm({
            model_id: '',
            name: '',
            description: '',
            category_l1: '',
            category: '',
            category_l3: '',
            is_hidden: false,
            null_alert: false,
            null_alert_fields: [],
            null_alert_mode: 'repeat',
            null_alert_interval_hours: 24,
            fields: []
        });
    };

    // 导入入口：单文件走原预览表单流程；多文件走批量导入（自动按关联依赖排序）
    const handleImportFiles = async (fileList) => {
        const files = Array.from(fileList || []);
        const jsonFiles = files.filter(f => f.name.endsWith('.json') || f.type === 'application/json');
        if (jsonFiles.length === 0) {
            if (files.length > 0) setImportError('请选择 JSON 格式的文件');
            return;
        }
        if (importTab === 'single' && jsonFiles.length > 1) {
            setImportError('单模型导入一次只能选择一个 JSON 文件，请切换到「多模型导入」');
            return;
        }
        if (importTab === 'multi' && jsonFiles.length === 1) {
            // 多模型 tab 也支持只选一个文件，走同一套批量关系处理流程
        }
        if (importTab === 'single' && jsonFiles.length === 1) {
            setImportBatchItems(null);
            handleImportFile(jsonFiles[0]);
            return;
        }
        setImportError('');
        setImportData(null);
        setImportFileName('');

        const items = [];
        for (let i = 0; i < jsonFiles.length; i++) {
            const file = jsonFiles[i];
            const item = {
                key: `batch-${Date.now()}-${i}`,
                fileName: file.name,
                sourceUuid: '',
                fields: [],
                inverseCount: 0,
                deferredFields: [],
                warnMissing: [],
                mode: 'create',
                status: 'pending',
                error: '',
                modelMeta: {},
                notifyConfigIDs: [],
                payload: {
                    model_id: '',
                    name: '',
                    description: '',
                    category: '',
                    category_l1: '',
                    category_l3: '',
                    approval_enabled: false,
                    approver_ids: [],
                },
            };
            try {
                const text = await file.text();
                const data = JSON.parse(text);
                if (!data || typeof data !== 'object') throw new Error('文件内容不是有效的 JSON 对象');
                if (!Array.isArray(data.fields)) throw new Error('文件中不包含 fields 字段列表');
                const allFields = normalizeImportFields(data.fields);
                item.sourceUuid = data.id ? String(data.id) : '';
                item.fields = allFields;
                // 模型级属性：按文件内容归一，源文件未包含的键不出现在 payload 中，
                // 这样覆盖更新走 update 时不会把目标环境已有的配置重置掉
                item.modelMeta = normalizeImportedModelMeta(data);
                item.payload = {
                    model_id: (data.model_id || '').trim(),
                    name: (data.name || '').trim(),
                    description: data.description || '',
                    category: data.category || '',
                    category_l1: data.category_l1 || '',
                    category_l3: data.category_l3 || '',
                    approval_enabled: false,
                    approver_ids: [],
                };
            } catch (err) {
                item.status = 'failed';
                item.error = '解析失败：' + (err?.message || err);
            }
            items.push(item);
        }

        // 静态预检：格式、必填、ID/名称冲突、关联目标是否存在
        const existingModelIDs = new Set(models.map(m => m.model_id).filter(Boolean));
        const existingNames = new Set(models.map(m => m.name).filter(Boolean));
        const knownTargets = new Set();
        models.forEach(m => {
            if (m.model_id) knownTargets.add(m.model_id);
            if (m.id) knownTargets.add(m.id);
        });
        const batchIds = new Set(items.map(it => it.payload.model_id));
        // 关系引用归一化：
        // - 用各文件顶层 id(源环境主键 uuid) 建立 uuid→model_id 映射，修复旧导出文件的 uuid 引用
        // - 源模型在批次内的反向托管字段剔除（sync 自动重建）；指向环境已有模型的归一化引用
        const uuidToModelID = new Map();
        items.forEach(it => {
            if (it.sourceUuid && it.payload.model_id) uuidToModelID.set(it.sourceUuid, it.payload.model_id);
        });
        const nameToModelID = new Map();
        items.forEach(it => {
            if (it.payload.name && it.payload.model_id) nameToModelID.set(it.payload.name, it.payload.model_id);
        });
        // 反向锚点：环境已有模型 + 本批次模型（未归一化的原始字段），用于解析旧文件的悬空 uuid
        const anchor = buildRelationAnchor([
            ...models.map(m => ({modelId: m.model_id, fields: m.fields})),
            ...items.map(it => ({modelId: it.payload.model_id, fields: it.fields})),
        ]);
        items.forEach(it => {
            if (it.fields.length > 0) {
                const res = normalizeImportedRelationRefs(it.fields, models, uuidToModelID, nameToModelID, anchor);
                it.fields = res.fields;
                it.inverseCount = res.droppedInverses.length;
            }
        });
        const idCount = new Map();
        const nameCount = new Map();
        items.forEach(it => {
            if (it.payload.model_id) idCount.set(it.payload.model_id, (idCount.get(it.payload.model_id) || 0) + 1);
            if (it.payload.name) nameCount.set(it.payload.name, (nameCount.get(it.payload.name) || 0) + 1);
        });
        items.forEach(it => {
            if (it.status === 'failed') return;
            const problems = [];
            const warnings = [];
            const {model_id: mid, name: nm, category_l1: c1} = it.payload;
            if (!mid) problems.push('模型 ID 不能为空');
            else if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(mid)) problems.push('模型 ID 只能包含字母、数字和下划线，且不能以数字开头');
            if (!nm) problems.push('模型名称不能为空');
            if (!c1) problems.push('一级分类不能为空');
            if (it.fields.length === 0) problems.push('没有可导入的字段（均为系统托管的反向字段）');
            if (mid && existingModelIDs.has(mid)) {
                // 模型已存在：批量导入走覆盖更新（PUT），而不是创建
                it.mode = 'update';
            }
            if (nm && existingNames.has(nm)) {
                const owner = models.find(m => m.name === nm);
                if (!(it.mode === 'update' && owner && owner.model_id === mid)) problems.push(`模型名称「${nm}」已被其他模型占用`);
            }
            if (mid && idCount.get(mid) > 1) problems.push('模型 ID 与本批次其他文件冲突');
            if (nm && nameCount.get(nm) > 1) problems.push('模型名称与本批次其他文件冲突');
            it.fields.forEach(f => {
                if (f.type !== 'relation') return;
                const t = (f.relation?.model_id || '').trim();
                if (!t) {
                    problems.push(`关联字段「${f.label || f.name}」未配置关联模型`);
                } else if (!knownTargets.has(t) && !batchIds.has(t)) {
                    // 兜底：目标模型暂不存在不影响模型创建，保留软引用并提示
                    if (!warnings.includes(t)) warnings.push(t);
                }
            });
            it.warnMissing = warnings;
            if (problems.length > 0) {
                it.status = 'failed';
                it.error = problems.join('；');
            }
        });
        setImportBatchItems(items);
    };

    // 执行批量导入：动态拓扑排序；循环依赖走两阶段（先剔除未就绪关联字段创建，全部建完后回填）；
    // 兜底：指向批次外且不存在模型的关联字段保留软引用直接入库；已存在的模型覆盖更新（再导入一遍即可补上关系）
    const runBatchImport = async () => {
        if (!importBatchItems || importSubmitting) return;
        const items = importBatchItems.map(it => ({...it}));
        if (!items.some(it => it.status === 'pending')) {
            setImportError('没有待导入的模型（请先处理失败项，或重新选择文件）');
            return;
        }
        // 空值告警的后端硬约束：必须选了告警字段与通知方式，否则该模型整个创建失败。
        // 在开跑前拦下，比让它跑完在结果里报 400 更省事。
        const invalidAlert = items.filter(it => it.status === 'pending' && it.modelMeta?.null_alert
            && ((it.modelMeta.null_alert_fields || []).length === 0 || (it.notifyConfigIDs || []).length === 0));
        if (invalidAlert.length > 0) {
            setImportError(`${invalidAlert.map(it => it.payload.name || it.payload.model_id).join('、')} 开启了空值告警但未选全「告警字段」和「通知方式」，请展开该模型的设置补齐`);
            return;
        }
        setImportSubmitting(true);
        setImportError('');
        const persist = () => setImportBatchItems(items.map(it => ({...it})));

        const createdKeys = new Set();
        models.forEach(m => {
            if (m.model_id) createdKeys.add(m.model_id);
            if (m.id) createdKeys.add(m.id);
        });
        const batchIds = new Set(items.map(it => it.payload.model_id));

        // 找出该模型指向本批次内（含自关联）尚未创建的模型；这些关联字段需要先延期
        const missingDeps = (it) => {
            const miss = new Set();
            it.fields.forEach(f => {
                if (f.type !== 'relation') return;
                const t = (f.relation?.model_id || '').trim();
                if (t && batchIds.has(t) && !createdKeys.has(t)) miss.add(t);
            });
            return miss;
        };

        const queue = items.filter(it => it.status === 'pending');
        while (queue.length > 0) {
            // 覆盖更新的模型不需要等待批次内依赖（兜底标志允许软引用），可优先处理
            let idx = queue.findIndex(it => it.mode === 'update' || missingDeps(it).size === 0);
            let deferred = null;
            if (idx === -1) {
                // 剩余模型全部存在依赖死锁（循环关联或依赖了失败的模型）：取第一个，延期其无法解析的关联字段
                idx = 0;
                deferred = missingDeps(queue[0]);
            }
            const it = queue[idx];
            const isUpdate = it.mode === 'update';
            it.status = isUpdate ? 'updating' : 'creating';
            it.deferredFields = [];
            persist();

            let createFields = it.fields;
            if (!isUpdate && deferred && deferred.size > 0) {
                createFields = it.fields.filter(f => !(f.type === 'relation' && deferred.has((f.relation?.model_id || ''))));
                it.deferredFields = it.fields.filter(f => f.type === 'relation' && deferred.has((f.relation?.model_id || '')));
            }

            if (!isUpdate && createFields.length === 0) {
                queue.splice(idx, 1);
                it.status = 'failed';
                it.error = '所有字段都是指向未创建模型的关联字段，无法创建';
                persist();
                continue;
            }

            try {
                if (isUpdate) {
                    await api.updateModel(it.payload.model_id, {
                        ...(it.modelMeta || {}),
                        ...(it.modelMeta?.null_alert ? {notify_config_ids: it.notifyConfigIDs || []} : {}),
                        fields: it.fields.map(normalizeFieldForSubmit),
                        allow_missing_relation: true,
                    });
                } else {
                    await api.createModel({
                        ...it.payload,
                        ...(it.modelMeta || {}),
                        ...(it.modelMeta?.null_alert ? {notify_config_ids: it.notifyConfigIDs || []} : {}),
                        fields: createFields.map(normalizeFieldForSubmit),
                        allow_missing_relation: true,
                    });
                    createdKeys.add(it.payload.model_id);
                }
                queue.splice(idx, 1);
                it.status = isUpdate ? 'updated' : ((deferred && deferred.size > 0) ? 'created_deferred' : 'success');
            } catch (e) {
                queue.splice(idx, 1);
                it.status = 'failed';
                it.error = (isUpdate ? '覆盖更新失败：' : '创建失败：') + (e?.message || '未知错误');
            }
            persist();
        }

        // 第二阶段：回填延期的关联字段（此时目标模型都已创建，会同步建立反向字段）
        for (const it of items) {
            if (it.status !== 'created_deferred') continue;
            it.status = 'backfilling';
            persist();
            try {
                await api.updateModel(it.payload.model_id, {fields: it.fields.map(normalizeFieldForSubmit), allow_missing_relation: true});
                it.status = 'success';
                it.deferredFields = [];
            } catch (e) {
                it.status = 'backfill_failed';
                it.error = '回填关联字段失败：' + (e?.message || '') + '，可稍后编辑模型手动补回';
            }
            persist();
        }

        await loadData();
        setImportSubmitting(false);
        if (items.every(it => it.status === 'success' || it.status === 'updated')) {
            resetImportState();
        }
    };

    if (!user) return <Navigate to="/login" replace/>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="模型配置"
                    subtitle="自定义模型字段与关系"
                    brandIcon="bi bi-pencil-square"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat workflow-list-page task-page model-page">
                    <div className="loading-container">
                        <div className="loading-spinner"></div>
                        <p>加载中...</p>
                    </div>
                </div>
            </div>
        );
    }
    if (noPermission) return <NoPermissionPage message="您没有访问模型配置的权限，请联系管理员"
                                               onLogout={handleLogout}/>;

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="模型配置"
                subtitle="自定义模型字段与关系"
                brandIcon="bi bi-pencil-square"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />

            <div className="app-content wrap-flat workflow-list-page task-page model-page">
                {isEditorVisible && (
                    <div className="page-hero-card model-editor-panel">
                        {errorMessage && (
                            <div className="task-error-banner">{errorMessage}</div>
                        )}
                        <div className="model-editor-header">
                            <div>
                                <h3>{editingModelId ? '编辑模型定义' : '新建模型定义'}</h3>
                                <p>定义模型基础信息</p>
                            </div>
                            <div className="task-card-actions model-editor-actions">
                                <button className="btn" onClick={resetForm} disabled={submitting}>取消</button>
                                <button className="btn btn-default" onClick={handleSubmit} disabled={submitting}>
                                    <i className="bi bi-pencil-square"></i>
                                    {submitting ? '保存中...' : '保存模型'}
                                </button>
                            </div>
                        </div>

                        <div className="model-editor-body">
                            <div className="model-editor-main">
                                <div className="form-row">
                                    <div className="form-group">
                                        <label>模型 ID <span style={{color: '#ef4444'}}>*</span></label>
                                        <input
                                            autoFocus
                                            value={form.model_id}
                                            onChange={(event) => setForm((prev) => ({
                                                ...prev,
                                                model_id: event.target.value
                                            }))}
                                            placeholder="例如：customer"
                                            readOnly={!!form.id}
                                            style={form.id ? {
                                                backgroundColor: 'var(--surface-2)',
                                                cursor: 'not-allowed',
                                                opacity: 0.7
                                            } : {}}
                                        />
                                        <div
                                            className="form-hint">{form.id ? '模型 ID 创建后不可更改。' : '仅支持字母、数字、下划线，且不能以数字开头。'}</div>
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group">
                                        <label>模型名称 <span style={{color: '#ef4444'}}>*</span></label>
                                        <input
                                            value={form.name}
                                            onChange={(event) => setForm((prev) => {
                                                const next = {...prev, name: event.target.value};
                                                const autoName = prev.name.trim() ? `${prev.name.trim()}数据有效性规则` : '';
                                                if (prev.validity_enabled && (!prev.validity_rule_name || prev.validity_rule_name === autoName)) {
                                                    next.validity_rule_name = event.target.value.trim() ? `${event.target.value.trim()}数据有效性规则` : '';
                                                }
                                                return next;
                                            })}
                                            placeholder="例如：客户"
                                        />
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group" ref={categoryL1WrapRef}>
                                        <label>一级分类 <span style={{color: '#ef4444'}}>*</span></label>
                                        <div className="category-input-wrap">
                                            <input
                                                value={form.category_l1}
                                                onChange={(event) => setForm((prev) => ({
                                                    ...prev,
                                                    category_l1: event.target.value
                                                }))}
                                                onFocus={() => setCategoryL1DropdownOpen(true)}
                                                placeholder="例如：基础设施"
                                            />
                                            {categoryL1DropdownOpen && (
                                                <div className="category-input-dropdown">
                                                    {[...new Set(models.map((m) => m.category_l1).filter(Boolean))].length === 0 ? (
                                                        <div className="category-input-option" style={{
                                                            color: 'var(--text-3)',
                                                            cursor: 'default'
                                                        }}>暂无分类</div>
                                                    ) : (
                                                        [...new Set(models.map((m) => m.category_l1).filter(Boolean))].map((cat) => (
                                                            <div
                                                                key={cat}
                                                                className="category-input-option"
                                                                onClick={() => {
                                                                    setForm((prev) => ({...prev, category_l1: cat}));
                                                                    setCategoryL1DropdownOpen(false);
                                                                }}
                                                            >
                                                                {cat}
                                                            </div>
                                                        ))
                                                    )}
                                                </div>
                                            )}
                                        </div>
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group" ref={categoryWrapRef}>
                                        <label>二级分类</label>
                                        <div className="category-input-wrap">
                                            <input
                                                value={form.category}
                                                onChange={(event) => setForm((prev) => ({
                                                    ...prev,
                                                    category: event.target.value
                                                }))}
                                                onFocus={() => setCategoryDropdownOpen(true)}
                                                placeholder="例如：业务数据"
                                            />
                                            {categoryDropdownOpen && (
                                                <div className="category-input-dropdown">
                                                    {[...new Set(models.map((m) => m.category).filter(Boolean))].length === 0 ? (
                                                        <div className="category-input-option" style={{
                                                            color: 'var(--text-3)',
                                                            cursor: 'default'
                                                        }}>暂无分类</div>
                                                    ) : (
                                                        [...new Set(models.map((m) => m.category).filter(Boolean))].map((cat) => (
                                                            <div
                                                                key={cat}
                                                                className="category-input-option"
                                                                onClick={() => {
                                                                    setForm((prev) => ({...prev, category: cat}));
                                                                    setCategoryDropdownOpen(false);
                                                                }}
                                                            >
                                                                {cat}
                                                            </div>
                                                        ))
                                                    )}
                                                </div>
                                            )}
                                        </div>
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group" ref={categoryL3WrapRef}>
                                        <label>三级分类</label>
                                        <div className="category-input-wrap">
                                            <input
                                                value={form.category_l3}
                                                onChange={(event) => setForm((prev) => ({
                                                    ...prev,
                                                    category_l3: event.target.value
                                                }))}
                                                onFocus={() => setCategoryL3DropdownOpen(true)}
                                                placeholder="例如：主机资产"
                                            />
                                            {categoryL3DropdownOpen && (
                                                <div className="category-input-dropdown">
                                                    {[...new Set(models.map((m) => m.category_l3).filter(Boolean))].length === 0 ? (
                                                        <div className="category-input-option" style={{
                                                            color: 'var(--text-3)',
                                                            cursor: 'default'
                                                        }}>暂无分类</div>
                                                    ) : (
                                                        [...new Set(models.map((m) => m.category_l3).filter(Boolean))].map((cat) => (
                                                            <div
                                                                key={cat}
                                                                className="category-input-option"
                                                                onClick={() => {
                                                                    setForm((prev) => ({...prev, category_l3: cat}));
                                                                    setCategoryL3DropdownOpen(false);
                                                                }}
                                                            >
                                                                {cat}
                                                            </div>
                                                        ))
                                                    )}
                                                </div>
                                            )}
                                        </div>
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group">
                                        <label>模型描述</label>
                                        <textarea
                                            value={form.description}
                                            onChange={(event) => setForm((prev) => ({
                                                ...prev,
                                                description: event.target.value
                                            }))}
                                            placeholder="# 描述这个模型的业务用途..."
                                            rows={3}
                                        />
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group">
                                        <label>入库审批</label>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 12}}>
                                            <label className="switch">
                                                <input type="checkbox" checked={form.approval_enabled}
                                                       onChange={e => setForm(prev => ({
                                                           ...prev,
                                                           approval_enabled: e.target.checked,
                                                           approver_ids: e.target.checked ? prev.approver_ids : []
                                                       }))}/>
                                                <span className="slider round"></span>
                                            </label>
                                            <span style={{fontSize: 13, color: 'var(--text-3)'}}>
                                                    {form.approval_enabled ? '已开启' : '未开启'}
                                                </span>
                                        </div>
                                        {form.approval_enabled && (
                                            <div style={{marginTop: 8}} ref={approverWrapRef}
                                                 className="category-input-wrap">
                                                <label style={{
                                                    fontSize: 12,
                                                    color: 'var(--text-3)',
                                                    marginBottom: 4,
                                                    display: 'block'
                                                }}>审批人（可多选）</label>
                                                <input
                                                    value={form.approver_ids.length > 0 ? `已选择 ${form.approver_ids.length} 人` : ''}
                                                    onFocus={() => setApproverDropdownOpen(true)}
                                                    placeholder="点击选择审批人"
                                                    readOnly
                                                    style={{
                                                        cursor: 'pointer',
                                                        background: 'var(--surface-2)',
                                                        padding: '8px 10px',
                                                        border: '1px solid var(--border-2)',
                                                        borderRadius: 6,
                                                        color: 'var(--text)',
                                                        fontSize: 13,
                                                        fontFamily: 'inherit',
                                                        width: '100%'
                                                    }}
                                                />
                                                {form.approver_ids.length > 0 && (
                                                    <div style={{
                                                        display: 'flex',
                                                        flexWrap: 'wrap',
                                                        gap: 4,
                                                        marginTop: 4
                                                    }}>
                                                        {form.approver_ids.map(uid => {
                                                            const u = usersList.find(x => x.id === uid);
                                                            return u ? (
                                                                <span key={uid} style={{
                                                                    display: 'inline-flex',
                                                                    alignItems: 'center',
                                                                    gap: 4,
                                                                    padding: '2px 8px',
                                                                    borderRadius: 4,
                                                                    background: 'var(--accent-bg, #e8f0fe)',
                                                                    fontSize: 12
                                                                }}>
                                                                        {u.username}
                                                                    <span style={{cursor: 'pointer', fontWeight: 700}}
                                                                          onClick={() => setForm(prev => ({
                                                                              ...prev,
                                                                              approver_ids: prev.approver_ids.filter(x => x !== uid)
                                                                          }))}>×</span>
                                                                    </span>
                                                            ) : null;
                                                        })}
                                                    </div>
                                                )}
                                                {approverDropdownOpen && (
                                                    <div style={{
                                                        position: 'absolute',
                                                        top: '100%',
                                                        left: 0,
                                                        right: 0,
                                                        zIndex: 100,
                                                        maxHeight: 200,
                                                        overflowY: 'auto',
                                                        background: 'var(--surface)',
                                                        border: '1px solid var(--border-2)',
                                                        borderRadius: 8,
                                                        marginTop: 4,
                                                        boxShadow: '0 8px 24px rgba(0, 0, 0, 0.3)'
                                                    }}>
                                                        {usersList.length === 0 ? (
                                                            <div style={{
                                                                padding: '8px 12px',
                                                                fontSize: 13,
                                                                color: 'var(--text-3)',
                                                                cursor: 'default'
                                                            }}>暂无用户</div>
                                                        ) : (
                                                            usersList.map(u => (
                                                                <div key={u.id}
                                                                     onClick={() => {
                                                                         setForm(prev => ({
                                                                             ...prev,
                                                                             approver_ids: prev.approver_ids.includes(u.id)
                                                                                 ? prev.approver_ids.filter(x => x !== u.id)
                                                                                 : [...prev.approver_ids, u.id]
                                                                         }));
                                                                     }}
                                                                     style={{
                                                                         display: 'flex',
                                                                         alignItems: 'center',
                                                                         padding: '8px 12px',
                                                                         fontSize: 13,
                                                                         color: 'var(--text)',
                                                                         cursor: 'pointer',
                                                                         whiteSpace: 'nowrap',
                                                                         transition: 'background 0.15s ease'
                                                                     }}
                                                                     onMouseEnter={(e) => e.currentTarget.style.background = 'var(--accent-bg)'}
                                                                     onMouseLeave={(e) => e.currentTarget.style.background = 'transparent'}>
                                                                    <input type="checkbox"
                                                                           checked={form.approver_ids.includes(u.id)}
                                                                           readOnly style={{
                                                                        margin: 0,
                                                                        padding: 0,
                                                                        flexShrink: 0,
                                                                        width: 14,
                                                                        height: 14
                                                                    }}/>
                                                                    <span style={{marginLeft: 4}}>{u.username}</span>
                                                                </div>
                                                            ))
                                                        )}
                                                    </div>
                                                )}
                                            </div>
                                        )}
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group">
                                        <label>隐藏模型</label>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 12}}>
                                            <label className="switch">
                                                <input type="checkbox" checked={form.is_hidden}
                                                       onChange={e => setForm(prev => ({
                                                           ...prev,
                                                           is_hidden: e.target.checked
                                                       }))}/>
                                                <span className="slider round"></span>
                                            </label>
                                            <span style={{fontSize: 13, color: 'var(--text-3)'}}>
                                                {form.is_hidden ? '已隐藏' : '显示'}
                                            </span>
                                        </div>
                                        <div className="form-hint" style={{marginTop: 6}}>开启后，该模型不在模型配置和模型数据的模型列表中显示，仅可通过隐藏模型入口查看。</div>
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group">
                                        <label>自动匹配关联</label>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 12}}>
                                            <label className="switch">
                                                <input type="checkbox" checked={form.auto_match_enabled}
                                                       onChange={e => setForm(prev => ({
                                                           ...prev,
                                                           auto_match_enabled: e.target.checked
                                                       }))}/>
                                                <span className="slider round"></span>
                                            </label>
                                            <span style={{fontSize: 13, color: 'var(--text-3)'}}>
                                                {form.auto_match_enabled ? '已开启' : '未开启'}
                                            </span>
                                        </div>
                                        <div className="form-hint" style={{marginTop: 6}}>开启后，系统周期性执行该模型配置的关联关系，自动为符合匹配规则的数据建立关联。</div>
                                        {form.auto_match_enabled && (
                                            <div style={{marginTop: 10, maxWidth: 420}}>
                                                <label style={{fontSize: 13, color: 'var(--text-3)', marginBottom: 6, display: 'block'}}>Cron 表达式（留空则不自动调度）</label>
                                                <input
                                                    value={form.auto_match_cron}
                                                    onChange={e => setForm(prev => ({...prev, auto_match_cron: e.target.value}))}
                                                    placeholder="0 */2 * * *"
                                                />
                                                <div className="form-hint" style={{marginTop: 4}}>默认 <code>0 */2 * * *</code>，即每 2 小时执行一次；格式为「分 时 日 月 星期」。</div>
                                            </div>
                                        )}
                                        {form.auto_match_last_run_at && (
                                            <div className="form-hint" style={{marginTop: 6}}>
                                                上次执行：{formatDateTime(form.auto_match_last_run_at)}
                                                {form.auto_match_last_status === 'completed' ? ' · 成功' : ''}
                                                {form.auto_match_last_status === 'failed' ? ' · 失败' : ''}
                                                {form.auto_match_last_error ? ` · ${form.auto_match_last_error}` : ''}
                                            </div>
                                        )}
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group">
                                        <label>空值告警</label>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 12}}>
                                            <label className="switch" title={nullAlertAvailableFields.length === 0 && !form.null_alert ? '请先定义可告警的模型字段（非必填/非系统字段）' : undefined}>
                                                <input type="checkbox" checked={form.null_alert}
                                                       disabled={nullAlertAvailableFields.length === 0 && !form.null_alert}
                                                       onChange={e => setForm(prev => ({
                                                           ...prev,
                                                           null_alert: e.target.checked,
                                                           notify_config_ids: e.target.checked ? prev.notify_config_ids : [],
                                                           null_alert_fields: e.target.checked ? prev.null_alert_fields : []
                                                       }))}/>
                                                <span className="slider round"></span>
                                            </label>
                                            <span style={{fontSize: 13, color: 'var(--text-3)'}}>
                                                {form.null_alert ? '已开启' : (nullAlertAvailableFields.length === 0 ? '未开启（暂无可告警字段）' : '未开启')}
                                            </span>
                                        </div>
                                        <div className="form-hint" style={{marginTop: 6}}>开启后，模型数据录入或巡检时，若所选监控字段未填写内容将发送告警通知。{nullAlertAvailableFields.length === 0 && !form.null_alert ? '当前模型暂无可告警字段（需先定义至少一个非必填、非系统字段），开关已禁用。' : ''}</div>
                                        {form.null_alert && (
                                            <>
                                                 <div style={{marginTop: 10, position: 'relative'}} ref={modelNullAlertFieldsWrapRef}>
                                                    <label style={{fontSize: 13, color: 'var(--text-2)', marginBottom: 6, display: 'block'}}>
                                                        告警字段选择（非必填/非系统字段） <span style={{color: '#ef4444'}}>*</span>
                                                    </label>
                                                    <div
                                                        style={{
                                                            minHeight: 38,
                                                            border: form.null_alert_fields && form.null_alert_fields.length > 0 ? '1px solid var(--border)' : '1px solid #ef4444',
                                                            borderRadius: 8,
                                                            padding: '4px 8px',
                                                            cursor: 'pointer',
                                                            display: 'flex',
                                                            flexWrap: 'wrap',
                                                            gap: 6,
                                                            alignItems: 'center',
                                                            background: 'var(--bg-2)'
                                                        }}
                                                        onClick={() => setModelNullAlertFieldsOpen(prev => !prev)}
                                                    >
                                                        {(!form.null_alert_fields || form.null_alert_fields.length === 0) && (
                                                            <span style={{fontSize: 13, color: 'var(--text-3)', padding: '2px 4px'}}>请选择需要告警的字段（必选）</span>
                                                        )}
                                                        {Array.isArray(form.null_alert_fields) && form.null_alert_fields.map(fName => {
                                                            const fieldObj = (form.fields || []).find(f => (f.name || f.field_name) === fName);
                                                            const displayName = fieldObj ? `${fieldObj.label || fieldObj.name} (${fieldObj.name})` : fName;
                                                            return (
                                                                <span key={fName} style={{
                                                                    display: 'inline-flex',
                                                                    alignItems: 'center',
                                                                    gap: 4,
                                                                    padding: '2px 8px',
                                                                    borderRadius: 4,
                                                                    background: 'var(--surface-3)',
                                                                    fontSize: 12,
                                                                    color: 'var(--text)'
                                                                }}>
                                                                    <span>{displayName}</span>
                                                                    <span
                                                                        style={{cursor: 'pointer', marginLeft: 4, color: 'var(--text-3)'}}
                                                                        onClick={(e) => {
                                                                            e.stopPropagation();
                                                                            setForm(prev => ({
                                                                                ...prev,
                                                                                null_alert_fields: (prev.null_alert_fields || []).filter(x => x !== fName)
                                                                            }));
                                                                        }}
                                                                    >×</span>
                                                                </span>
                                                            );
                                                        })}
                                                    </div>
                                                    {modelNullAlertFieldsOpen && (
                                                        <div style={{
                                                            position: 'absolute',
                                                            top: '100%',
                                                            left: 0,
                                                            right: 0,
                                                            maxHeight: 220,
                                                            overflowY: 'auto',
                                                            background: 'var(--surface)',
                                                            border: '1px solid var(--border-2)',
                                                            borderRadius: 8,
                                                            marginTop: 4,
                                                            boxShadow: '0 8px 24px rgba(0, 0, 0, 0.25)',
                                                            zIndex: 100
                                                        }}>
                                                            {(() => {
                                                                const availableFields = nullAlertAvailableFields;
                                                                if (availableFields.length === 0) {
                                                                    return (
                                                                        <div style={{padding: '8px 12px', fontSize: 13, color: 'var(--text-3)'}}>
                                                                            当前模型暂无符合条件的自定义非必填字段
                                                                        </div>
                                                                    );
                                                                }
                                                                return availableFields.map(f => {
                                                                    const fName = f.name;
                                                                    const isChecked = Array.isArray(form.null_alert_fields) && form.null_alert_fields.includes(fName);
                                                                    return (
                                                                        <div
                                                                            key={fName}
                                                                            onClick={() => {
                                                                                setForm(prev => {
                                                                                    const cur = Array.isArray(prev.null_alert_fields) ? prev.null_alert_fields : [];
                                                                                    const next = cur.includes(fName)
                                                                                        ? cur.filter(x => x !== fName)
                                                                                        : [...cur, fName];
                                                                                    return { ...prev, null_alert_fields: next };
                                                                                });
                                                                            }}
                                                                            style={{
                                                                                display: 'flex',
                                                                                alignItems: 'center',
                                                                                padding: '8px 12px',
                                                                                fontSize: 13,
                                                                                color: 'var(--text)',
                                                                                cursor: 'pointer',
                                                                                transition: 'background 0.15s ease'
                                                                            }}
                                                                            onMouseEnter={(e) => e.currentTarget.style.background = 'var(--accent-bg)'}
                                                                            onMouseLeave={(e) => e.currentTarget.style.background = 'transparent'}
                                                                        >
                                                                            <input
                                                                                type="checkbox"
                                                                                checked={isChecked}
                                                                                readOnly
                                                                                style={{margin: 0, padding: 0, flexShrink: 0, width: 14, height: 14}}
                                                                            />
                                                                            <div style={{marginLeft: 8, display: 'flex', alignItems: 'center', gap: 6}}>
                                                                                <span>{f.label || f.name}</span>
                                                                                <span style={{fontSize: 12, color: 'var(--text-3)'}}>({f.name})</span>
                                                                            </div>
                                                                        </div>
                                                                    );
                                                                });
                                                            })()}
                                                        </div>
                                                    )}
                                                </div>

                                                 <div style={{marginTop: 10}}>
                                                    <label style={{fontSize: 13, color: 'var(--text-2)', marginBottom: 6, display: 'block'}}>
                                                        告警模式
                                                    </label>
                                                    <div style={{display: 'flex', gap: 16, alignItems: 'center'}}>
                                                        <label style={{display: 'inline-flex', flexDirection: 'row', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer', color: 'var(--text)', margin: 0, textTransform: 'none', letterSpacing: 'normal', fontWeight: 'normal'}}>
                                                            <input
                                                                type="radio"
                                                                name="null_alert_mode"
                                                                value="repeat"
                                                                checked={form.null_alert_mode !== 'single'}
                                                                onChange={() => setForm(prev => ({ ...prev, null_alert_mode: 'repeat' }))}
                                                                style={{width: 'auto', margin: 0, flexShrink: 0, cursor: 'pointer'}}
                                                            />
                                                            <span>重复告警</span>
                                                        </label>
                                                        <label style={{display: 'inline-flex', flexDirection: 'row', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer', color: 'var(--text)', margin: 0, textTransform: 'none', letterSpacing: 'normal', fontWeight: 'normal'}}>
                                                            <input
                                                                type="radio"
                                                                name="null_alert_mode"
                                                                value="single"
                                                                checked={form.null_alert_mode === 'single'}
                                                                onChange={() => setForm(prev => ({ ...prev, null_alert_mode: 'single' }))}
                                                                style={{width: 'auto', margin: 0, flexShrink: 0, cursor: 'pointer'}}
                                                            />
                                                            <span>单次告警</span>
                                                        </label>
                                                    </div>
                                                </div>

                                                {form.null_alert_mode !== 'single' && (
                                                    <div style={{marginTop: 10}}>
                                                        <label style={{fontSize: 13, color: 'var(--text-2)', marginBottom: 6, display: 'block'}}>
                                                            告警频率（小时）
                                                        </label>
                                                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                            <span style={{fontSize: 13, color: 'var(--text-2)'}}>每隔</span>
                                                            <input
                                                                type="number"
                                                                min="1"
                                                                step="1"
                                                                value={form.null_alert_interval_hours || ''}
                                                                onChange={e => {
                                                                    const val = parseInt(e.target.value, 10);
                                                                    setForm(prev => ({
                                                                        ...prev,
                                                                        null_alert_interval_hours: isNaN(val) || val < 1 ? '' : val
                                                                    }));
                                                                }}
                                                                placeholder="24"
                                                                style={{
                                                                    width: 100,
                                                                    padding: '6px 10px',
                                                                    borderRadius: 6,
                                                                    border: '1px solid var(--border)',
                                                                    background: 'var(--bg-2)',
                                                                    color: 'var(--text)',
                                                                    fontSize: 13
                                                                }}
                                                            />
                                                            <span style={{fontSize: 13, color: 'var(--text-2)'}}>小时提醒一次</span>
                                                        </div>
                                                        <div className="form-hint" style={{marginTop: 4, fontSize: 12, color: 'var(--text-3)'}}>
                                                            若数据持续存在空值，系统将按照设定的间隔小时数发送提醒通知（默认 24 小时）。
                                                        </div>
                                                    </div>
                                                )}

                                                <div style={{marginTop: 10, position: 'relative'}} ref={modelNotifyWrapRef}>
                                                    <label style={{fontSize: 13, color: 'var(--text-2)', marginBottom: 6, display: 'block'}}>
                                                        通知方式 <span style={{color: '#ef4444'}}>*</span>
                                                    </label>
                                                <div
                                                    style={{
                                                        minHeight: 38,
                                                        border: form.notify_config_ids && form.notify_config_ids.length > 0 ? '1px solid var(--border)' : '1px solid #ef4444',
                                                        borderRadius: 8,
                                                        padding: '4px 8px',
                                                        cursor: 'pointer',
                                                        display: 'flex',
                                                        flexWrap: 'wrap',
                                                        gap: 6,
                                                        alignItems: 'center',
                                                        background: 'var(--bg-2)'
                                                    }}
                                                    onClick={() => setModelNotifyOpen(prev => !prev)}
                                                >
                                                    {(!form.notify_config_ids || form.notify_config_ids.length === 0) && (
                                                        <span style={{fontSize: 13, color: 'var(--text-3)', padding: '2px 4px'}}>请选择通知方式（必选）</span>
                                                    )}
                                                    {Array.isArray(form.notify_config_ids) && form.notify_config_ids.map(cid => {
                                                        const conf = flattenedNotificationChannels.find(c => String(c.id) === String(cid)) || notifyConfigs.find(c => String(c.id) === String(cid));
                                                        return (
                                                            <span key={cid} style={{
                                                                display: 'inline-flex',
                                                                alignItems: 'center',
                                                                gap: 4,
                                                                padding: '2px 8px',
                                                                borderRadius: 4,
                                                                background: 'var(--surface-3)',
                                                                fontSize: 12,
                                                                color: 'var(--text)'
                                                            }}>
                                                                <NotifyTypeIcon type={conf?.type || conf?.config_type || 'webhook'} size={12}/>
                                                                <span>{conf ? (conf.name || conf.config_name) : cid}</span>
                                                                <span
                                                                    style={{cursor: 'pointer', marginLeft: 4, color: 'var(--text-3)'}}
                                                                    onClick={(e) => {
                                                                        e.stopPropagation();
                                                                        setForm(prev => ({
                                                                            ...prev,
                                                                            notify_config_ids: prev.notify_config_ids.filter(x => String(x) !== String(cid))
                                                                        }));
                                                                    }}
                                                                >×</span>
                                                            </span>
                                                        );
                                                    })}
                                                </div>
                                                {modelNotifyOpen && (
                                                    <div style={{
                                                        position: 'absolute',
                                                        top: '100%',
                                                        left: 0,
                                                        right: 0,
                                                        maxHeight: 220,
                                                        overflowY: 'auto',
                                                        background: 'var(--surface)',
                                                        border: '1px solid var(--border-2)',
                                                        borderRadius: 8,
                                                        marginTop: 4,
                                                        boxShadow: '0 8px 24px rgba(0, 0, 0, 0.25)',
                                                        zIndex: 100
                                                    }}>
                                                        {(() => {
                                                            const channels = flattenedNotificationChannels.filter(c => c.enabled !== false);
                                                            if (channels.length === 0) {
                                                                return (
                                                                    <div style={{padding: '8px 12px', fontSize: 13, color: 'var(--text-3)', textAlign: 'center'}}>
                                                                        暂无已启用的通知配置
                                                                    </div>
                                                                );
                                                            }
                                                            return channels.map(ch => {
                                                                const cid = String(ch.id);
                                                                const isChecked = Array.isArray(form.notify_config_ids) && form.notify_config_ids.map(String).includes(cid);
                                                                return (
                                                                    <div
                                                                        key={ch.id}
                                                                        onClick={() => {
                                                                            setForm(prev => {
                                                                                const cur = Array.isArray(prev.notify_config_ids) ? prev.notify_config_ids.map(String) : [];
                                                                                const next = cur.includes(cid)
                                                                                    ? cur.filter(x => x !== cid)
                                                                                    : [...cur, cid];
                                                                                return { ...prev, notify_config_ids: next };
                                                                            });
                                                                        }}
                                                                        style={{
                                                                            display: 'flex',
                                                                            alignItems: 'center',
                                                                            gap: 6,
                                                                            padding: '8px 12px',
                                                                            fontSize: 13,
                                                                            color: 'var(--text)',
                                                                            cursor: 'pointer',
                                                                            whiteSpace: 'nowrap',
                                                                            transition: 'background 0.15s ease'
                                                                        }}
                                                                        onMouseEnter={(e) => e.currentTarget.style.background = 'var(--accent-bg)'}
                                                                        onMouseLeave={(e) => e.currentTarget.style.background = 'transparent'}
                                                                    >
                                                                        <input
                                                                            type="checkbox"
                                                                            checked={isChecked}
                                                                            readOnly
                                                                            style={{margin: 0, flexShrink: 0, width: 14, height: 14}}
                                                                        />
                                                                        <NotifyTypeIcon type={ch.type} size={15}/>
                                                                        <span>{ch.name}</span>
                                                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>（{ch.typeName || ch.type}）</span>
                                                                    </div>
                                                                );
                                                            });
                                                        })()}
                                                    </div>
                                                )}
                                                 </div>

                                                <div style={{
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    justifyContent: 'space-between',
                                                    marginTop: 10,
                                                    gap: 10
                                                }}>
                                                    <button
                                                        type="button"
                                                        className="btn btn-default btn-sm"
                                                        disabled={!form.null_alert || !form.notify_config_ids?.length || !form.null_alert_fields?.length || modelNullAlertTesting}
                                                        onClick={handleTestModelNullAlert}
                                                        style={{
                                                            display: 'inline-flex',
                                                            alignItems: 'center',
                                                            gap: 5,
                                                            opacity: (!form.null_alert || !form.notify_config_ids?.length || !form.null_alert_fields?.length) ? 0.5 : 1,
                                                            cursor: (!form.null_alert || !form.notify_config_ids?.length || !form.null_alert_fields?.length) ? 'not-allowed' : 'pointer'
                                                        }}
                                                    >
                                                        <i className={modelNullAlertTesting ? 'bi bi-arrow-repeat spin' : 'bi bi-send'}/>
                                                        {modelNullAlertTesting ? '正在发送测试...' : '调试通知'}
                                                    </button>
                                                    <span style={{
                                                        fontSize: 12,
                                                        color: 'var(--text-3)',
                                                        textAlign: 'right'
                                                    }}>
                                                        {(!form.null_alert || !form.null_alert_fields?.length || !form.notify_config_ids?.length)
                                                            ? '请先配置告警字段和通知方式'
                                                            : '将向选中的渠道发送测试提醒'}
                                                    </span>
                                                </div>

                                                {modelNullAlertTestResult && (
                                                    <div style={{
                                                        marginTop: 10,
                                                        padding: 10,
                                                        borderRadius: 8,
                                                        background: 'var(--surface-2, rgba(128,128,128,0.04))',
                                                        border: `1px solid ${modelNullAlertTestResult.success ? 'var(--border-2)' : 'rgba(239, 68, 68, 0.3)'}`,
                                                        fontSize: 12,
                                                        display: 'flex',
                                                        flexDirection: 'column',
                                                        gap: 6
                                                    }}>
                                                        <div style={{
                                                            display: 'flex',
                                                            alignItems: 'center',
                                                            justifyContent: 'space-between',
                                                            borderBottom: '1px solid var(--border)',
                                                            paddingBottom: 6
                                                        }}>
                                                            <strong style={{
                                                                color: modelNullAlertTestResult.success ? '#10b981' : '#ef4444',
                                                                display: 'flex',
                                                                alignItems: 'center',
                                                                gap: 5
                                                            }}>
                                                                <i className={modelNullAlertTestResult.success ? 'bi bi-check-circle-fill' : 'bi bi-exclamation-octagon-fill'}/>
                                                                {modelNullAlertTestResult.success ? '测试发送完成' : '部分/全部渠道发送失败'}
                                                            </strong>
                                                            <span style={{
                                                                fontSize: 11,
                                                                color: 'var(--text-3)'
                                                            }}>推送结果</span>
                                                        </div>
                                                        <div style={{
                                                            display: 'flex',
                                                            flexDirection: 'column',
                                                            gap: 4,
                                                            marginTop: 2
                                                        }}>
                                                            {modelNullAlertTestResult.results.map((r, i) => (
                                                                <div key={i} style={{
                                                                    display: 'flex',
                                                                    alignItems: 'center',
                                                                    justifyContent: 'space-between',
                                                                    padding: '2px 0'
                                                                }}>
                                                                    <span style={{
                                                                        display: 'flex',
                                                                        alignItems: 'center',
                                                                        gap: 5
                                                                    }}>
                                                                        <NotifyTypeIcon type={r.config_type} size={13}/>
                                                                        <span>{r.channel_name}</span>
                                                                    </span>
                                                                    <span style={{
                                                                        color: r.success ? '#10b981' : '#ef4444',
                                                                        fontSize: 11
                                                                    }}>
                                                                        {r.success ? '发送成功' : (r.error || '失败')}
                                                                    </span>
                                                                </div>
                                                            ))}
                                                        </div>
                                                    </div>
                                                )}
                                            </>
                                        )}
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group">
                                        <label>时效配置</label>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 12}}>
                                            <label className="switch">
                                                <input type="checkbox" checked={form.validity_enabled}
                                                       onChange={e => setForm(prev => ({
                                                           ...prev,
                                                           validity_enabled: e.target.checked,
                                                           validity_rule_name: e.target.checked && !prev.validity_rule_name.trim() && prev.name.trim()
                                                               ? `${prev.name.trim()}数据有效性规则`
                                                               : prev.validity_rule_name
                                                       }))}/>
                                                <span className="slider round"></span>
                                            </label>
                                            <span style={{fontSize: 13, color: 'var(--text-3)'}}>
                                                {form.validity_enabled ? '已开启' : '未开启'}
                                            </span>
                                        </div>
                                        {form.validity_enabled && (
                                            <div style={{marginTop: 10, padding: 12, border: '1px solid var(--border)', borderRadius: 8, background: 'var(--bg-2)', display: 'flex', flexDirection: 'column', gap: 10}}>
                                                <div style={{fontSize: 12, color: 'var(--text-3)', display: 'flex', alignItems: 'center', gap: 6}}>
                                                    <i className="bi bi-lock-fill"/>
                                                    规则由系统默认生成，如需修改请前往「时效管理」页面
                                                </div>
                                                <div>
                                                    <label style={{fontSize: 13, color: 'var(--text-3)', marginBottom: 6, display: 'block'}}>规则名称</label>
                                                    <input
                                                        value={form.validity_rule_name || (form.name.trim() ? `${form.name.trim()}数据有效性规则` : '')}
                                                        disabled
                                                        style={{opacity: 0.7, cursor: 'not-allowed', background: 'var(--surface-3)', color: 'var(--text-2)'}}
                                                        placeholder={`${form.name.trim() || '模型名称'}数据有效性规则`}
                                                    />
                                                </div>
                                                <div>
                                                    <label style={{fontSize: 13, color: 'var(--text-3)', marginBottom: 6, display: 'block'}}>校验字段</label>
                                                    <div style={{padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface-3)', color: 'var(--text-3)', fontSize: 13, display: 'flex', alignItems: 'center', gap: 6, opacity: 0.7}}>
                                                        <i className="bi bi-lock" style={{fontSize: 12}}/>
                                                        更新时间 (updated_at) — 系统固定字段
                                                    </div>
                                                </div>
                                                <div>
                                                    <label style={{fontSize: 13, color: 'var(--text-3)', marginBottom: 6, display: 'block'}}>数据过期时间（超过以下时间未更新视为无效）</label>
                                                    <div style={{display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap'}}>
                                                        <div>
                                                            <input type="number" value={form.validity_days} disabled style={{width: 62, opacity: 0.7, cursor: 'not-allowed', background: 'var(--surface-3)', color: 'var(--text-2)'}}/>
                                                            <span style={{marginLeft: 2, fontSize: 12, color: 'var(--text-3)'}}>天</span>
                                                        </div>
                                                        <div>
                                                            <input type="number" value={form.validity_hours} disabled style={{width: 62, opacity: 0.7, cursor: 'not-allowed', background: 'var(--surface-3)', color: 'var(--text-2)'}}/>
                                                            <span style={{marginLeft: 2, fontSize: 12, color: 'var(--text-3)'}}>时</span>
                                                        </div>
                                                        <div>
                                                            <input type="number" value={form.validity_minutes} disabled style={{width: 62, opacity: 0.7, cursor: 'not-allowed', background: 'var(--surface-3)', color: 'var(--text-2)'}}/>
                                                            <span style={{marginLeft: 2, fontSize: 12, color: 'var(--text-3)'}}>分</span>
                                                        </div>
                                                    </div>
                                                </div>
                                                <div>
                                                    <label style={{fontSize: 13, color: 'var(--text-3)', marginBottom: 6, display: 'block'}}>Cron 表达式（留空则不自动调度）</label>
                                                    <input value={form.validity_cron} disabled placeholder="例如：*/30 * * * *" style={{opacity: 0.7, cursor: 'not-allowed', background: 'var(--surface-3)', color: 'var(--text-2)'}}/>
                                                </div>
                                                <div>
                                                    <label style={{fontSize: 13, color: 'var(--text-3)', marginBottom: 6, display: 'block'}}>分片编号 (shard_id)</label>
                                                    <input type="number" value={form.validity_shard_id} disabled style={{width: 100, opacity: 0.7, cursor: 'not-allowed', background: 'var(--surface-3)', color: 'var(--text-2)'}}/>
                                                    <div className="form-hint" style={{marginTop: 4}}>任务将分配到对应的服务器分片执行 (0~127)，多机部署时按 shard_id 分流</div>
                                                </div>
                                                <div>
                                                    <button type="button" className="btn btn-sm btn-default"
                                                            style={{fontSize: 12, padding: '4px 10px'}}
                                                            onClick={() => navigate('/platform-config/data-validity')}>
                                                        <i className="bi bi-box-arrow-up-right" style={{marginRight: 4}}/>前往时效管理修改
                                                    </button>
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                </div>
                            </div>

                            <div className="model-editor-side">
                                <div className="model-field-section-header">
                                    <div className="model-field-section-title">字段定义</div>
                                    <input
                                        className="model-field-search-input"
                                        type="text"
                                        value={fieldSearchQuery}
                                        onChange={(e) => setFieldSearchQuery(e.target.value)}
                                        placeholder="搜索字段..."
                                    />
                                    <button
                                        className="btn btn-sm btn-default"
                                        onClick={openInheritModal}
                                        type="button"
                                        title="从一个或多个已有模型继承字段定义（要求共享唯一字段作为继承键）"
                                        style={{marginRight: 4}}
                                    >
                                        <i className="bi bi-diagram-3" style={{marginRight: 4}}/>模型继承
                                    </button>
                                    <button className="btn btn-sm btn-primary" onClick={openCreateFieldModal}
                                            type="button">+ 添加字段
                                    </button>
                                    <button
                                        type="button"
                                        className={`btn btn-sm ${fieldRelationFilter ? 'btn-primary' : ''}`}
                                        onClick={() => setFieldRelationFilter((v) => !v)}
                                        title={fieldRelationFilter ? '显示全部字段' : '仅显示关系字段'}
                                        style={{marginLeft: 4}}
                                    >
                                        <i className="bi bi-funnel" style={{marginRight: 4}}/>
                                        {fieldRelationFilter ? '全部字段' : '关系字段'}
                                    </button>
                                </div>
                                <div id="model-side-field-list" className="model-inline-field-list">
                                    {(() => {
                                        const query = fieldSearchQuery.toLowerCase().trim();
                                        let filteredFields = query
                                            ? orderedFormFields.filter(f =>
                                                (f.label || '').toLowerCase().includes(query) ||
                                                (f.name || '').toLowerCase().includes(query) ||
                                                (f.description || '').toLowerCase().includes(query)
                                            )
                                            : orderedFormFields;
                                        if (fieldRelationFilter) {
                                            filteredFields = filteredFields.filter(f => f.type === 'relation');
                                        }
                                        const hasNoFields = orderedFormFields.length === 0;
                                        const hasSearchNoResults = query && filteredFields.length === 0;
                                        const hasFilterNoResults = fieldRelationFilter && !query && filteredFields.length === 0 && orderedFormFields.length > 0;
                                        if (hasNoFields) {
                                            return <div
                                                className="model-detail-empty">当前模型暂无字段定义，请先添加字段。</div>;
                                        }
                                        if (hasSearchNoResults || hasFilterNoResults) {
                                            return <div className="model-detail-empty">未找到匹配的字段。</div>;
                                        }
                                        const standardFields = filteredFields.filter(f => !isSystemField(f));
                                        const systemFields = sortSystemFields(filteredFields.filter(f => isSystemField(f)));
                                        return <>
                                            {standardFields.map((field, index) => {
                                                const isAutoGenerated = Boolean(field.relation?.auto_generated);
                                                const isBuiltInField = false;
                                                const relatedModelName = models.find((item) => item.id === field.relation?.model_id || item.model_id === field.relation?.model_id)?.name;
                                                const sourceModelName = field.relation?.source_model_name
                                                    || models.find((item) => item.id === field.relation?.source_model_id || item.model_id === field.relation?.source_model_id)?.name
                                                    || '—';
                                                const refModelObj = field.ref_model?.model_id ? models.find((m) => m.id === field.ref_model?.model_id || m.model_id === field.ref_model?.model_id) : null;
                                                const refModelName = refModelObj?.name || field.ref_model?.model_id;
                                                const refFieldName = field.ref_model?.field_name ? (refModelObj?.fields?.find((f) => f.name === field.ref_model.field_name)?.label || field.ref_model.field_name) : '';

                                                return (
                                                    <div key={field.id}
                                                         className="model-form-field-card model-inline-field-card">
                                                        <div className="model-form-field-card-header">
                                                            <div>
                                                                <div style={{
                                                                    display: 'flex',
                                                                    alignItems: 'center',
                                                                    gap: 6
                                                                }}>
                                                                    <strong>{field.label || field.name || `字段 ${index + 1}`}</strong>
                                                                     {field.field_alert?.enabled && (
                                                                         <>
                                                                             <span style={{
                                                                                 fontSize: 11,
                                                                                 color: 'var(--text-3)'
                                                                             }}>·</span>
                                                                             <span
                                                                                 className="model-field-flag-tag tag-alert"
                                                                                 style={{
                                                                                     display: 'inline-flex',
                                                                                     alignItems: 'center',
                                                                                     gap: 3
                                                                                 }}>
                                                                                   <i className="bi bi-bell-fill"
                                                                                      style={{fontSize: 9}}/>
                                                                                   已开启字段告警
                                                                               </span>
                                                                         </>
                                                                     )}
                                                                     {Boolean(form.null_alert && (form.null_alert_fields || []).includes(field.name)) && (
                                                                         <>
                                                                             <span style={{
                                                                                 fontSize: 11,
                                                                                 color: 'var(--text-3)'
                                                                             }}>·</span>
                                                                             <span
                                                                                 className="model-field-flag-tag tag-null-alert"
                                                                                 style={{
                                                                                     display: 'inline-flex',
                                                                                     alignItems: 'center',
                                                                                     gap: 3
                                                                                 }}>
                                                                                   <i className="bi bi-bell-fill"
                                                                                      style={{fontSize: 9}}/>
                                                                                   已开启空值告警
                                                                               </span>
                                                                         </>
                                                                     )}
                                                                </div>
                                                                <div
                                                                    className="task-card-workflow">字段名：{field.name || '未填写'}</div>
                                                            </div>
                                                            <div className="model-detail-field-tags">
                                                                    <span
                                                                        className={`model-field-chip-type chip-type-${field.type}`}>{getTypeLabel(field.type, field)}</span>
                                                                {field.type === 'relation' && (
                                                                    <span
                                                                        className="model-field-chip-flag">{getRelationTypeLabel(field.relation?.relation_type)}</span>
                                                                )}
                                                                {field.ref_model?.model_id && field.ref_model?.field_name && (
                                                                    <span
                                                                        className="model-field-chip-flag chip-flag-ref">
                                                                                    引用：{refModelName} · {refFieldName}
                                                                                </span>
                                                                )}
                                                                {field.required && <span
                                                                    className="model-field-chip-flag chip-flag-red">必填</span>}
                                                                {field.unique && <span
                                                                    className="model-field-chip-flag chip-flag-red">唯一</span>}
                                                                {isAutoGenerated && <span
                                                                    className="model-field-chip-flag"
                                                                    title="由源模型的关系字段自动生成，可通过「删除关联」双向解除">自动生成</span>}
                                                            </div>
                                                        </div>

                                                        <div className="model-detail-field-grid">
                                                            <div><span
                                                                className="model-detail-field-label">显示名</span><strong>{field.label || '—'}</strong>
                                                            </div>
                                                            <div><span
                                                                className="model-detail-field-label">默认值</span><strong>{field.default_value || '—'}</strong>
                                                            </div>
                                                            {field.ref_model?.model_id && field.ref_model?.field_name && (
                                                                <div>
                                                                    <span
                                                                        className="model-detail-field-label">引用字段</span>
                                                                    <strong>
                                                                        <span>{refModelName} · {refFieldName}</span>
                                                                    </strong>
                                                                </div>
                                                            )}
                                                            {(field.type === 'number' || field.type === 'float') && (field.display_transform || field.display_unit) && (
                                                                <div><span
                                                                    className="model-detail-field-label">展示处理</span><strong>{field.display_transform || '—'}{field.display_unit ? ` ${field.display_unit}` : ''}</strong>
                                                                </div>
                                                            )}
                                                            {field.display_avatar && (
                                                                <div><span
                                                                    className="model-detail-field-label">头像样式</span><strong style={{color: 'rgb(239, 68, 68)'}}>已开启</strong>
                                                                </div>
                                                            )}
                                                            {field.badge_style && (
                                                                <div>
                                                                    <span
                                                                        className="model-detail-field-label">徽章样式</span>
                                                                    <div style={{
                                                                        display: 'flex',
                                                                        alignItems: 'center',
                                                                        justifyContent: 'space-between',
                                                                        gap: 8,
                                                                        marginTop: 2
                                                                    }}>
                                                                        <strong style={{color: 'rgb(239, 68, 68)'}}>已开启</strong>
                                                                        {(field.badge_color && /^#[0-9a-fA-F]{6}$/.test(field.badge_color)) && (
                                                                            <span className="instance-cell-text" style={{
                                                                                display: 'inline-flex',
                                                                                alignItems: 'center',
                                                                                padding: '0 6px',
                                                                                borderRadius: 4,
                                                                                fontSize: 10,
                                                                                fontWeight: 500,
                                                                                height: 16,
                                                                                width: 'fit-content',
                                                                                flexShrink: 0,
                                                                                color: field.badge_text_color && /^#[0-9a-fA-F]{6}$/.test(field.badge_text_color) ? field.badge_text_color : 'var(--text-2)',
                                                                                background: field.badge_color,
                                                                                border: '1px solid ' + field.badge_color,
                                                                            }}>示例</span>
                                                                        )}
                                                                    </div>
                                                                </div>
                                                            )}
                                                            <div><span
                                                                className="model-detail-field-label">字段说明</span><strong>{field.description || '—'}</strong>
                                                            </div>
                                                            <div><span
                                                                className="model-detail-field-label">关系目标</span><strong>{field.type === 'relation' ? (relatedModelName || field.relation?.model_id || '—') : '—'}</strong>
                                                            </div>
                                                            {field.type === 'relation' && (field.relation?.match_rules || []).length > 0 && (
                                                                <div style={{
                                                                    gridColumn: '1 / -1'
                                                                }}>
                                                                    <span
                                                                        className="model-detail-field-label">匹配规则 <span
                                                                        style={{
                                                                            fontSize: 10,
                                                                            color: 'var(--text-3)',
                                                                            fontWeight: 400
                                                                        }}>({field.relation?.match_mode === 'or' ? '任一满足' : '全部满足'})</span></span>
                                                                    <div style={{
                                                                        display: 'flex',
                                                                        flexDirection: 'column',
                                                                        gap: 3,
                                                                        marginTop: 4
                                                                    }}>
                                                                        {field.relation.match_rules.map((rule, idx) => (
                                                                            <span key={idx}
                                                                                  style={{
                                                                                      fontSize: 12,
                                                                                      color: 'var(--text-2)'
                                                                                  }}>
                                                                                <code style={{
                                                                                    fontSize: 10,
                                                                                    padding: '1px 4px',
                                                                                    borderRadius: 3,
                                                                                    border: '1px solid var(--border-2)'
                                                                                }}>{rule.source_field}</code>
                                                                                {' '}{(rule.operator === 'in' ? 'in' : rule.operator === 'contains' ? '包含' : rule.operator === 'contained_by' ? '被包含' : '=')}{' '}
                                                                                <code style={{
                                                                                    fontSize: 10,
                                                                                    padding: '1px 4px',
                                                                                    borderRadius: 3,
                                                                                    border: '1px solid var(--border-2)'
                                                                                }}>{rule.target_field}</code>
                                                                            </span>
                                                                        ))}
                                                                    </div>
                                                                </div>
                                                            )}
                                                            {isAutoGenerated && field.relation?.source_field_name && (
                                                                <div><span
                                                                    className="model-detail-field-label">源关系</span><strong>{sourceModelName} · {field.relation.source_field_name}</strong>
                                                                </div>
                                                            )}
                                                            {field.type === 'enum' && field.enum_options && field.enum_options.length > 0 && (
                                                                <div>
                                                                    <span
                                                                        className="model-detail-field-label">枚举选项</span>
                                                                    <div style={{
                                                                        display: 'flex',
                                                                        flexWrap: 'wrap',
                                                                        gap: 4,
                                                                        marginTop: 4
                                                                    }}>
                                                                        {field.enum_options.map((opt) => {
                                                                            const {
                                                                                value,
                                                                                color
                                                                            } = normalizeEnumOption(opt);
                                                                            return (
                                                                                <span key={value} style={{
                                                                                    display: 'inline-block',
                                                                                    padding: '1px 8px',
                                                                                    borderRadius: 999,
                                                                                    fontSize: 11,
                                                                                    fontWeight: 500,
                                                                                    background: color + '18',
                                                                                    color: color,
                                                                                    border: '1px solid ' + color + '30',
                                                                                }}>{value}</span>
                                                                            );
                                                                        })}
                                                                    </div>
                                                                </div>
                                                            )}
                                                        </div>

                                                        <div className="task-card-actions">
                                                            <div style={{display: 'flex', gap: 4, marginRight: 'auto'}}>
                                                                <button className="btn btn-sm" type="button"
                                                                        style={{padding: '2px 8px', fontSize: 13}}
                                                                        onClick={() => moveField(field.id, -1)}
                                                                        disabled={form.fields.findIndex(f => f.id === field.id) === 0}>
                                                                    <i className="bi bi-chevron-up"/>
                                                                </button>
                                                                <button className="btn btn-sm" type="button"
                                                                        style={{padding: '2px 8px', fontSize: 13}}
                                                                        onClick={() => moveField(field.id, 1)}
                                                                        disabled={form.fields.findIndex(f => f.id === field.id) === form.fields.length - 1}>
                                                                    <i className="bi bi-chevron-down"/>
                                                                </button>
                                                                <button className="btn btn-sm" type="button"
                                                                        title="移至顶部"
                                                                        style={{padding: '2px 8px', fontSize: 13}}
                                                                        onClick={() => moveField(field.id, -form.fields.findIndex(f => f.id === field.id))}>
                                                                    <i className="bi bi-chevron-bar-up"/>
                                                                </button>
                                                            </div>
                                                            <button className="btn" type="button"
                                                                    onClick={() => openEditFieldModal(field)}>
                                                                <i className="bi bi-pencil-square"></i> 编辑
                                                            </button>
                                                            {!isAutoGenerated && (
                                                                <button className="btn btn-danger" type="button"
                                                                        onClick={() => removeField(field.id)}
                                                                        disabled={form.fields.length === 1}>
                                                                    <i className="bi bi-trash-fill"/> 删除
                                                                </button>
                                                            )}
                                                            {isAutoGenerated && (
                                                                <button className="btn btn-danger" type="button"
                                                                        title="删除该关联关系：会同时删除源模型中的正向关系字段；若关系下仍有数据会先提示清理"
                                                                        onClick={() => detachRelationField(field)}
                                                                        disabled={Boolean(detachingRelationKey) || submitting}>
                                                                    <i className="bi bi-link-45deg"/>
                                                                    {detachingRelationKey === (field.id || field.name) ? ' 处理中…' : ' 删除关联'}
                                                                </button>
                                                            )}
                                                        </div>
                                                    </div>
                                                );
                                            })}

                                            {systemFields.length > 0 && (
                                                <div style={{
                                                    marginTop: 24, marginBottom: 12, padding: '8px 12px',
                                                    background: 'var(--surface-3)', borderRadius: 6,
                                                    fontSize: 13, fontWeight: 600, color: 'var(--text-2)',
                                                    display: 'flex', alignItems: 'center', gap: 6,
                                                }}>
                                                    <i className="bi bi-gear"/> 系统字段
                                                </div>
                                            )}

                                            {systemFields.map((field) => {
                                                const relatedModelName = models.find((item) => item.id === field.relation?.model_id || item.model_id === field.relation?.model_id)?.name;

                                                return (
                                                    <div key={field.id}
                                                         className="model-form-field-card model-inline-field-card"
                                                         style={{opacity: 0.7}}>
                                                        <div className="model-form-field-card-header">
                                                            <div>
                                                                <strong>{field.label || field.name}</strong>
                                                                <div
                                                                    className="task-card-workflow">字段名：{field.name || '未填写'}</div>
                                                            </div>
                                                            <div className="model-detail-field-tags">
                                                                    <span
                                                                        className={`model-field-chip-type chip-type-${field.type}`}>{getTypeLabel(field.type, field)}</span>
                                                                <span
                                                                    className="model-field-chip-flag chip-flag-muted">系统字段</span>
                                                            </div>
                                                        </div>

                                                        <div className="model-detail-field-grid">
                                                            <div><span
                                                                className="model-detail-field-label">显示名</span><strong>{field.label || '—'}</strong>
                                                            </div>
                                                            <div><span
                                                                className="model-detail-field-label">默认值</span><strong>{field.default_value || '—'}</strong>
                                                            </div>
                                                            <div><span
                                                                className="model-detail-field-label">字段说明</span><strong>{field.description || '—'}</strong>
                                                            </div>
                                                            <div><span
                                                                className="model-detail-field-label">关系目标</span><strong>—</strong>
                                                            </div>
                                                        </div>

                                                        <div className="task-card-actions">
                                                            <span style={{
                                                                fontSize: 12,
                                                                color: 'var(--text-3)'
                                                            }}>系统内置，不可编辑</span>
                                                        </div>
                                                    </div>
                                                );
                                            })}
                                        </>;
                                    })()}
                                </div>
                            </div>
                        </div>

                    </div>
                )}

                {!isEditorVisible && (
                    <div className="model-split-layout">
                        <div className="model-nav-panel">
                            <div className="model-nav-header">
                                <h3>模型</h3>
                                <span className="model-count">{filteredModels.length}</span>
                                <button className="btn btn-default" onClick={() => {
                                    const allL1 = Array.from(new Set(models.map(m => m.category_l1?.trim() || '未分类')));
                                    const initialOrder = [...(customCategoryOrder || [])];
                                    allL1.forEach(l1 => {
                                        if (!initialOrder.includes(l1)) initialOrder.push(l1);
                                    });
                                    setCategoryOrderList(initialOrder.filter(l1 => allL1.includes(l1)));
                                    setCategoryOrderModalOpen(true);
                                }} style={{marginLeft: 'auto', padding: '2px 8px', fontSize: 13}}
                                        title="配置一级分类排序">
                                    <i className="bi bi-arrow-down-up"></i> 排序
                                </button>
                                <button className="btn btn-default" onClick={() => setImportModalOpen(true)}
                                        style={{padding: '2px 10px', fontSize: 13}}>
                                    <i className="bi bi-upload"></i> 导入
                                </button>
                            </div>
                            <div className="model-nav-list" ref={navListRef}>
                                {filteredModels.length === 0 ? (
                                    <div
                                        className="model-nav-empty">{modelSearchQuery ? '未匹配到模型' : '暂无模型'}</div>
                                ) : (
                                    (() => {
                                        const l1Groups = {};
                                        filteredModels.forEach((m) => {
                                            const l1 = m.category_l1?.trim() || '未分类';
                                            if (!l1Groups[l1]) l1Groups[l1] = [];
                                            l1Groups[l1].push(m);
                                        });
                                        const sortedL1Entries = Object.entries(l1Groups).sort(([a], [b]) => {
                                            const idxA = customCategoryOrder.indexOf(a);
                                            const idxB = customCategoryOrder.indexOf(b);
                                            if (idxA !== -1 && idxB !== -1) return idxA - idxB;
                                            if (idxA !== -1) return -1;
                                            if (idxB !== -1) return 1;
                                            return a.localeCompare(b, 'zh-CN');
                                        });
                                        return sortedL1Entries.map(([l1, l1Items]) => {
                                            const subGroups = {};
                                            const directItems = [];
                                            l1Items.forEach((m) => {
                                                const l2 = m.category?.trim();
                                                if (!l2) {
                                                    directItems.push(m);
                                                    return;
                                                }
                                                if (!subGroups[l2]) subGroups[l2] = [];
                                                subGroups[l2].push(m);
                                            });
                                            const l1Key = 'l1|' + l1;
                                            return (
                                                <div key={l1Key} className="model-nav-group">
                                                    <div className="model-nav-group-title ziti"
                                                         onClick={() => setCollapsedGroups(prev => ({
                                                             ...prev,
                                                             [l1Key]: !prev[l1Key]
                                                         }))} style={{cursor: 'pointer'}}>
                                                        <span
                                                            className="tree-expand-icon">{collapsedGroups[l1Key] ? '▶' : '▼'}</span>
                                                        {l1}
                                                    </div>
                                                    {!collapsedGroups[l1Key] && (
                                                        <>
                                                            {directItems.map((model) => (
                                                                <div
                                                                    key={model.id}
                                                                    className={`model-nav-item${selectedModel?.id === model.id ? ' active' : ''}`}
                                                                    style={{paddingLeft: 40}}
                                                                    onClick={() => {
                                                                        saveNavScroll();
                                                                        setSelectedModel(model);
                                                                    }}
                                                                >
                                                                    <div className="model-nav-item-name" style={{display:'flex',alignItems:'center',gap:6,minWidth:0}}>
                                                                        <span style={{overflow:'hidden',textOverflow:'ellipsis',whiteSpace:'nowrap'}}>{model.name}</span>
                                                                        {Array.isArray(model.inherited_from) && model.inherited_from.length > 0 && (
                                                                            <span title={`继承自：${model.inherited_from.map(p=>p.sourceName||p.sourceModelId||p.sourceDefId).join('、')}`} style={{flex:'0 0 auto',fontSize:8,padding:'0 2px',borderRadius:2,border:'1px solid #ef4444',color:'#ef4444',lineHeight:'11px',fontWeight:400}}>继承</span>
                                                                        )}
                                                                    </div>
                                                                </div>
                                                            ))}
                                                            {Object.entries(subGroups).map(([l2, items]) => {
                                                                const l3Groups = {};
                                                                const l2DirectItems = [];
                                                                items.forEach((m) => {
                                                                    const l3 = m.category_l3?.trim();
                                                                    if (!l3) {
                                                                        l2DirectItems.push(m);
                                                                        return;
                                                                    }
                                                                    if (!l3Groups[l3]) l3Groups[l3] = [];
                                                                    l3Groups[l3].push(m);
                                                                });
                                                                const l2Key = l1Key + '|' + l2;
                                                                return (
                                                                    <div key={l2Key}>
                                                                        <div className="model-nav-group-title ziti"
                                                                             onClick={() => setCollapsedGroups(prev => ({
                                                                                 ...prev,
                                                                                 [l2Key]: !prev[l2Key]
                                                                             }))} style={{
                                                                            cursor: 'pointer',
                                                                            fontSize: 12,
                                                                            color: 'var(--text-3)',
                                                                            padding: '3px 12px 3px 40px',
                                                                            background: 'transparent',
                                                                            textTransform: 'none',
                                                                            fontWeight: 500
                                                                        }}>
                                                                            <span className="tree-expand-icon" style={{
                                                                                marginRight: 4,
                                                                                fontSize: 10
                                                                            }}>{collapsedGroups[l2Key] ? '▶' : '▼'}</span>
                                                                            {l2}
                                                                        </div>
                                                                        {!collapsedGroups[l2Key] && (
                                                                            <>
                                                                                {l2DirectItems.map((model) => (
                                                                                    <div
                                                                                        key={model.id}
                                                                                        className={`model-nav-item${selectedModel?.id === model.id ? ' active' : ''}`}
                                                                                        style={{paddingLeft: 58}}
                                                                                        onClick={() => {
                                                                                            saveNavScroll();
                                                                                            setSelectedModel(model);
                                                                                        }}
                                                                                    >
                                                                                        <div className="model-nav-item-name" style={{display:'flex',alignItems:'center',gap:6,minWidth:0}}>
                                                                            <span style={{overflow:'hidden',textOverflow:'ellipsis',whiteSpace:'nowrap'}}>{model.name}</span>
                                                                            {Array.isArray(model.inherited_from) && model.inherited_from.length > 0 && (
                                                                                <span title={`继承自：${model.inherited_from.map(p=>p.sourceName||p.sourceModelId||p.sourceDefId).join('、')}`} style={{flex:'0 0 auto',fontSize:8,padding:'0 2px',borderRadius:2,border:'1px solid #ef4444',color:'#ef4444',lineHeight:'11px',fontWeight:400}}>继承</span>
                                                                            )}
                                                                        </div>
                                                                                    </div>
                                                                                ))}
                                                                                {Object.entries(l3Groups).map(([l3, l3Items]) => {
                                                                                    const l3Key = l2Key + '|' + l3;
                                                                                    return (
                                                                                        <div key={l3Key}>
                                                                                            <div
                                                                                                className="model-nav-group-title ziti"
                                                                                                onClick={() => setCollapsedGroups(prev => ({
                                                                                                    ...prev,
                                                                                                    [l3Key]: !prev[l3Key]
                                                                                                }))} style={{
                                                                                                cursor: 'pointer',
                                                                                                fontSize: 12,
                                                                                                color: 'var(--text-3)',
                                                                                                padding: '3px 12px 3px 58px',
                                                                                                background: 'transparent',
                                                                                                textTransform: 'none',
                                                                                                fontWeight: 500
                                                                                            }}>
                                                                                                <span
                                                                                                    className="tree-expand-icon"
                                                                                                    style={{
                                                                                                        marginRight: 4,
                                                                                                        fontSize: 10
                                                                                                    }}>{collapsedGroups[l3Key] ? '▶' : '▼'}</span>
                                                                                                {l3}
                                                                                            </div>
                                                                                            {!collapsedGroups[l3Key] && l3Items.map((model) => (
                                                                                                <div
                                                                                                    key={model.id}
                                                                                                    className={`model-nav-item${selectedModel?.id === model.id ? ' active' : ''}`}
                                                                                                    style={{paddingLeft: 94}}
                                                                                                    onClick={() => {
                                                                                                        saveNavScroll();
                                                                                                        setSelectedModel(model);
                                                                                                    }}
                                                                                                >
                                                                                                    <div className="model-nav-item-name" style={{display:'flex',alignItems:'center',gap:6,minWidth:0}}>
                                                                                                        <span style={{overflow:'hidden',textOverflow:'ellipsis',whiteSpace:'nowrap'}}>{model.name}</span>
                                                                                                        {Array.isArray(model.inherited_from) && model.inherited_from.length > 0 && (
                                                                                                            <span title={`继承自：${model.inherited_from.map(p=>p.sourceName||p.sourceModelId||p.sourceDefId).join('、')}`} style={{flex:'0 0 auto',fontSize:8,padding:'0 2px',borderRadius:2,border:'1px solid #ef4444',color:'#ef4444',lineHeight:'11px',fontWeight:400}}>继承</span>
                                                                                                        )}
                                                                                                    </div>
                                                                                                </div>
                                                                                            ))}
                                                                                        </div>
                                                                                    );
                                                                                })}
                                                                            </>
                                                                        )}
                                                                    </div>
                                                                );
                                                            })}
                                                        </>
                                                    )}
                                                </div>
                                            );
                                        });
                                    })()
                                )}
                            </div>
                            <div className="model-nav-search">
                                <input
                                    type="text"
                                    placeholder="搜索模型..."
                                    value={modelSearchQuery}
                                    onChange={(e) => setModelSearchQuery(e.target.value)}
                                />
                            </div>
                        </div>
                        <div className="model-content-panel model-config-content-panel">
                            {!selectedModel ? (
                                <div className="empty-state">
                                    <div className="empty-icon"><i className="bi bi-card-list"/></div>
                                    <p>请选择或新建一个模型查看详情</p>
                                    <div style={{marginTop: 16, display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 8}}>
                                        <button className="btn btn-default" onClick={openCreateModal} style={{background: 'none'}}>
                                            <i className="bi bi-plus-circle"></i> 新建模型
                                        </button>
                                        <span style={{color: 'var(--text-3)'}}>或</span>
                                        <button className="btn btn-default" onClick={() => setShowHiddenModelsModal(true)} style={{background: 'none'}}>
                                            <i className="bi bi-eye-slash"></i> 查看隐藏模型
                                        </button>
                                    </div>
                                </div>
                            ) : (
                                <>
                                    <div className="model-detail-info-panel">
                                        <div className="model-detail-summary">
                                            <div className="model-detail-header-row">
                                                <div className="model-detail-header-title" style={{display: 'flex', alignItems: 'center', gap: 10}}>
                                                    <h2>{selectedModel.name}</h2>
                                                </div>
                                                <div className="model-detail-right-group">
                                                    <div className="model-editor-actions">
                                                        <button className="btn btn-default"
                                                                onClick={openCreateModal}>
                                                            <i className="bi bi-plus-circle"></i>
                                                            新建模型
                                                        </button>

                                                        <button className="btn"
                                                                onClick={() => openEditModal(selectedModel)}
                                                                type="button">
                                                            <i className="bi bi-pencil-square"></i>
                                                            编辑
                                                        </button>

                                                        <button className="btn"
                                                                onClick={() => openCopyModal(selectedModel)}
                                                                type="button">
                                                            <i className="bi bi-clipboard-plus"></i>
                                                            复制
                                                        </button>

                                                        <button className="btn"
                                                                onClick={() => {
                                                                    if (!window.confirm(`将导出模型「${selectedModel.name || ''}」的配置信息为 JSON 文件，是否继续？`)) return;
                                                                    const fields = (selectedModel.fields || []).filter(f => !isSystemField(f));
                                                                    const exportData = {
                                                                        name: selectedModel.name,
                                                                        model_id: selectedModel.model_id || selectedModel.id,
                                                                        // 源环境主键 uuid：批量导入时可据此把旧导出文件中的 uuid 引用重映射到批次内模型
                                                                        id: selectedModel.id || '',
                                                                        description: selectedModel.description || '',
                                                                        category_l1: selectedModel.category_l1 || '',
                                                                        category: selectedModel.category || '',
                                                                        category_l3: selectedModel.category_l3 || '',
                                                                        // 模型级属性（隐藏、空值告警）见 exportModelMetaForPortability，与字段清单同文件维护
                                                                        ...exportModelMetaForPortability(selectedModel),
                                                                        // 字段属性清单见 exportFieldForPortability（frontend/src/modelPortability.js）：
                                                                        // 它同时是「导出模型」不丢属性的唯一来源，改字段结构时先改那里。
                                                                        fields: fields.map(f => exportFieldForPortability(f, models)),
                                                                    };
                                                                    const blob = new Blob([JSON.stringify(exportData, null, 2)], {type: 'application/json'});
                                                                    const url = URL.createObjectURL(blob);
                                                                    const a = document.createElement('a');
                                                                    a.href = url;
                                                                    a.download = `${selectedModel.name || 'model'}.json`;
                                                                    a.click();
                                                                    URL.revokeObjectURL(url);
                                                                }}
                                                                type="button">
                                                            <i className="bi bi-download"></i>
                                                            导出模型
                                                        </button>

                                                        {Array.isArray(selectedModel.inherited_from) && selectedModel.inherited_from.length > 0 && (
                                                            <button className="btn"
                                                                    title={`按继承规则同步数据（来源：${selectedModel.inherited_from.map(p=>p.sourceName||p.sourceModelId||p.sourceDefId).join('、')}）`}
                                                                    onClick={handleSyncInheritedData}
                                                                    disabled={syncingInherited}
                                                                    type="button">
                                                                {syncingInherited
                                                                    ? <i className="bi bi-arrow-repeat spin"></i>
                                                                    : <i className="bi bi-arrow-repeat"></i>}
                                                                {syncingInherited ? '同步中' : '同步继承数据'}
                                                            </button>
                                                        )}

                                                        <button className="btn"
                                                                title={`仅根据模型「${selectedModel?.name || ''}」配置的关系匹配规则进行自动匹配；任务在服务器后台运行，刷新页面不会中断`}
                                                                onClick={openAutoMatchModal}>
                                                            {autoMatching
                                                                ? <i className="bi bi-arrow-repeat spin"></i>
                                                                : <i className="bi bi-diagram-3"></i>}
                                                            {autoMatching ? '匹配中' : '匹配关联'}
                                                        </button>

                                                        <button className="btn"
                                                                onClick={() => {
                                                                    setHiddenModelSearchQuery('');
                                                                    setShowHiddenModelsModal(true);
                                                                }}
                                                                type="button"
                                                                title={`查看隐藏模型 (${hiddenModels.length})`}>
                                                            <i className="bi bi-eye-slash"></i>
                                                            隐藏模型
                                                        </button>

                                                        <button className="btn btn-danger"
                                                                onClick={() => handleDelete(selectedModel.id, selectedModel.name)}
                                                                type="button">
                                                            <i className="bi bi-trash-fill"/>
                                                            删除
                                                        </button>

                                                    </div>
                                                </div>
                                            </div>
                                            <div className="model-detail-id-row">
                                                模型 ID：{selectedModel.model_id || selectedModel.id}
                                                {selectedModel.is_hidden && (
                                                    <span className="badge" style={{
                                                        fontSize: 10,
                                                        padding: '1px 6px',
                                                        borderRadius: 4,
                                                        display: 'inline-flex',
                                                        alignItems: 'center',
                                                        color: 'var(--red)',
                                                        border: '1px solid var(--red)',
                                                        background: 'none',
                                                        marginLeft: 8
                                                    }}>
                                                        隐藏模型
                                                    </span>
                                                )}
                                            </div>
                                            {selectedModel.description && (
                                                <div className="model-detail-desc-box">
                                                    <span className="model-detail-summary-label">描述</span>
                                                    <p>{selectedModel.description}</p>
                                                </div>
                                            )}
                                        </div>
                                    </div>
                                    <div className="model-detail-fields-panel">
                                        <div className="model-detail-section-header">
                                            <div>
                                                <div className="model-field-section-title">字段详情</div>
                                                <div className="form-hint">当前模型的全部字段定义</div>
                                            </div>
                                            <div style={{display: 'flex', gap: 16, alignItems: 'center'}}>
                                                <div className="model-detail-summary-item">
                                                    <span className="model-detail-summary-label">字段数</span>
                                                    <strong>{selectedModel.fields?.length || 0}</strong>
                                                </div>
                                                <div className="model-detail-summary-item">
                                                    <span className="model-detail-summary-label">更新时间</span>
                                                    <strong>{formatDateTime(selectedModel.updated_at)}</strong>
                                                </div>
                                            </div>
                                        </div>
                                        {(selectedModel.fields || []).length === 0 ? (
                                            <div className="model-detail-empty">当前模型暂无字段定义。</div>
                                        ) : (
                                            <div className="model-field-grid-2col">
                                                {(() => {
                                                    const allFields = selectedModel.fields || [];
                                                    const standardFields = allFields.filter(f => !isSystemField(f));
                                                    const systemFields = sortSystemFields(allFields.filter(f => isSystemField(f)));
                                                    return <>
                                                        {standardFields.map((field, index) => {
                                                            const isAutoGen = Boolean(field.relation?.auto_generated);
                                                            const relatedModelName = models.find((item) => item.id === field.relation?.model_id || item.model_id === field.relation?.model_id)?.name || field.relation?.model_id || '—';
                                                            const sourceModelName = field.relation?.source_model_name
                                                                || models.find((item) => item.id === field.relation?.source_model_id || item.model_id === field.relation?.source_model_id)?.name
                                                                || '—';
                                                            const refModelObj = field.ref_model?.model_id ? models.find((m) => m.id === field.ref_model?.model_id || m.model_id === field.ref_model?.model_id) : null;
                                                            const refModelName = refModelObj?.name || field.ref_model?.model_id;
                                                            const refFieldName = field.ref_model?.field_name ? (refModelObj?.fields?.find((f) => f.name === field.ref_model.field_name)?.label || field.ref_model.field_name) : '';
                                                            return (
                                                                <div key={field.id || `${field.name}-${index}`}
                                                                     className="model-field-card">
                                                                    <div className="model-field-card-header">
                                                                        <div className="model-field-card-title">
                                                                            <span
                                                                                className="model-field-card-name">{field.label || field.name || `字段 ${index + 1}`}</span>
                                                                            <code
                                                                                className="model-field-card-key">{field.name || '—'}</code>
                                                                        </div>
                                                                        <div className="model-field-card-tags">
                                                                                <span
                                                                                    className={`model-field-type-tag type-${field.type}`}>{getTypeLabel(field.type, field)}</span>
                                                                            {field.type === 'relation' && (
                                                                                <span
                                                                                    className="model-field-flag-tag tag-relation-type">{getRelationTypeLabel(field.relation?.relation_type)}</span>
                                                                            )}
                                                                            {field.ref_model?.model_id && field.ref_model?.field_name && (
                                                                                <span
                                                                                    className="model-field-flag-tag tag-ref">
                                                                                   引用：{refModelName} · {refFieldName}
                                                                               </span>
                                                                            )}
                                                                            {field.required && <span
                                                                                className="model-field-flag-tag tag-required">必填</span>}
                                                                            {field.unique && <span
                                                                                className="model-field-flag-tag tag-unique">唯一</span>}
                                                                            {field.field_alert?.enabled && (
                                                                                <span
                                                                                    className="model-field-flag-tag tag-alert"
                                                                                    style={{
                                                                                        display: 'inline-flex',
                                                                                        alignItems: 'center',
                                                                                        gap: 3
                                                                                    }}>
                                                                                  <i className="bi bi-bell-fill"
                                                                                     style={{fontSize: 9}}/>
                                                                                  已开启字段告警
                                                                              </span>
                                                                            )}
                                                                            {Boolean(selectedModel?.null_alert && (selectedModel.null_alert_fields || []).includes(field.name)) && (
                                                                                <span
                                                                                    className="model-field-flag-tag tag-null-alert"
                                                                                    style={{
                                                                                        display: 'inline-flex',
                                                                                        alignItems: 'center',
                                                                                        gap: 3
                                                                                    }}>
                                                                                  <i className="bi bi-bell-fill"
                                                                                     style={{fontSize: 9}}/>
                                                                                  已开启空值告警
                                                                              </span>
                                                                            )}
                                                                            {isAutoGen && <span
                                                                                className="model-field-flag-tag"
                                                                                title="由源模型的关系字段自动生成，进入模型编辑后可用「删除关联」双向解除">自动生成</span>}
                                                                        </div>
                                                                    </div>
                                                                    <div className="model-field-card-body">
                                                                        <div className="model-field-card-meta">
                                                                            {field.description && (
                                                                                <div className="model-field-meta-row">
                                                                                    <span
                                                                                        className="model-field-meta-label">说明</span>
                                                                                    <span
                                                                                        className="model-field-meta-value">{field.description}</span>
                                                                                </div>
                                                                            )}
                                                                            {field.default_value ? (
                                                                                <div className="model-field-meta-row">
                                                                                    <span
                                                                                        className="model-field-meta-label">默认值</span>
                                                                                    <span
                                                                                        className="model-field-meta-value">{field.default_value}</span>
                                                                                </div>
                                                                            ) : null}
                                                                            {field.ref_model?.model_id && field.ref_model?.field_name && (
                                                                                <div className="model-field-meta-row">
                                                                                    <span
                                                                                        className="model-field-meta-label">引用字段</span>
                                                                                    <span
                                                                                        className="model-field-meta-value">
                                                                                      {refModelName} · {refFieldName}
                                                                                  </span>
                                                                                </div>
                                                                            )}
                                                                            {(field.type === 'number' || field.type === 'float') && (field.display_transform || field.display_unit) && (
                                                                                <div className="model-field-meta-row">
                                                                                    <span
                                                                                        className="model-field-meta-label">展示处理</span>
                                                                                    <span
                                                                                        className="model-field-meta-value">{field.display_transform || '—'}{field.display_unit ? ` ${field.display_unit}` : ''}</span>
                                                                                </div>
                                                                            )}
                                                                            {field.value_script && (
                                                                                <div className="model-field-meta-row">
                                                                                    <span
                                                                                        className="model-field-meta-label">数据脚本</span>
                                                                                    <span
                                                                                        className="model-field-meta-value">
                                                                                    {field.value_script_lang === 'python2' ? 'Python 2 脚本' : 'Python 3 脚本'}
                                                                                </span>
                                                                                </div>
                                                                            )}
                                                                            {field.display_avatar && (
                                                                                <div className="model-field-meta-row">
                                                                                    <span
                                                                                        className="model-field-meta-label">头像样式</span>
                                                                                    <span
                                                                                        className="model-field-meta-value"
                                                                                        style={{color: 'rgb(239, 68, 68)'}}>已开启</span>
                                                                                </div>
                                                                            )}
                                                            {Boolean(form.null_alert && (form.null_alert_fields || []).includes(field.name)) && (
                                                                <div>
                                                                    <span
                                                                        className="model-detail-field-label">空值告警</span>
                                                                    <div style={{
                                                                        display: 'flex',
                                                                        alignItems: 'center',
                                                                        justifyContent: 'space-between',
                                                                        gap: 8,
                                                                        marginTop: 2
                                                                    }}>
                                                                        <strong style={{color: 'rgb(239, 68, 68)'}}>已开启</strong>
                                                                    </div>
                                                                </div>
                                                            )}
                                                            {field.badge_style && (
                                                                                <div className="model-field-meta-row">
                                                                                    <span
                                                                                        className="model-field-meta-label">徽章样式</span>
                                                                                    <span
                                                                                        className="model-field-meta-value"
                                                                                        style={{color: 'rgb(239, 68, 68)'}}>已开启</span>
                                                                                </div>
                                                                            )}
                                                                            {field.field_alert?.enabled && (
                                                                                <div className="model-field-meta-row" style={{alignItems: 'flex-start'}}>
                                                                                    <span
                                                                                        className="model-field-meta-label" style={{lineHeight: '18px'}}>字段告警</span>
                                                                                    <span
                                                                                        className="model-field-meta-value"
                                                                                        style={{
                                                                                            color: 'rgb(239, 68, 68)',
                                                                                            fontSize: 11,
                                                                                            lineHeight: '18px',
                                                                                            display: 'inline',
                                                                                            whiteSpace: 'normal',
                                                                                            wordBreak: 'break-all'
                                                                                        }}>
                                                                                    <span>已开启提醒</span>
                                                                                        {(() => {
                                                                                            const names = (field.field_alert.notify_config_ids || []).map(cid => {
                                                                                                const found = flattenedNotificationChannels.find(ch => ch.id === cid);
                                                                                                return found ? found.name : cid;
                                                                                            }).filter(Boolean);
                                                                                            return names.length > 0 ? (
                                                                                                <span style={{
                                                                                                    fontSize: 11,
                                                                                                    color: 'var(--text-3)',
                                                                                                    marginLeft: 4
                                                                                                }}>（{names.join('、')}）</span>
                                                                                            ) : null;
                                                                                        })()}
                                                                                </span>
                                                                                </div>
                                                                            )}
                                                                            {Boolean(selectedModel?.null_alert && (selectedModel.null_alert_fields || []).includes(field.name)) && (
                                                                                <div className="model-field-meta-row" style={{alignItems: 'flex-start'}}>
                                                                                    <span
                                                                                        className="model-field-meta-label" style={{lineHeight: '18px'}}>空值告警</span>
                                                                                    <span
                                                                                        className="model-field-meta-value"
                                                                                        style={{
                                                                                            color: '#f97316',
                                                                                            fontSize: 11,
                                                                                            lineHeight: '18px',
                                                                                            display: 'inline',
                                                                                            whiteSpace: 'normal',
                                                                                            wordBreak: 'break-all'
                                                                                        }}>
                                                                                    <span>已开启提醒</span>
                                                                                        {(() => {
                                                                                            const names = (selectedModel.notify_config_ids || []).map(cid => {
                                                                                                const found = flattenedNotificationChannels.find(ch => ch.id === cid);
                                                                                                return found ? found.name : cid;
                                                                                            }).filter(Boolean);
                                                                                            return names.length > 0 ? (
                                                                                                <span style={{
                                                                                                    fontSize: 11,
                                                                                                    color: 'var(--text-3)',
                                                                                                    marginLeft: 4
                                                                                                }}>（{names.join('、')}）</span>
                                                                                            ) : null;
                                                                                        })()}
                                                                                </span>
                                                                                </div>
                                                                            )}
                                                                            {field.type !== 'relation' ? null : (
                                                                                <>
                                                                                    <div
                                                                                        className="model-field-meta-row">
                                                                                        <span
                                                                                            className="model-field-meta-label">关系目标</span>
                                                                                        <span
                                                                                            className="model-field-meta-value">{relatedModelName}</span>
                                                                                    </div>
                                                                                    <div
                                                                                        className="model-field-meta-row">
                                                                                        <span
                                                                                            className="model-field-meta-label">关系类型</span>
                                                                                        <span
                                                                                            className="model-field-meta-value">{getRelationTypeLabel(field.relation?.relation_type)}</span>
                                                                                    </div>
                                                                                    {(field.relation?.match_rules || []).length > 0 && (
                                                                                        <div
                                                                                            className="model-field-meta-row"
                                                                                            style={{
                                                                                                flexDirection: 'column',
                                                                                                alignItems: 'flex-start',
                                                                                                gap: 4
                                                                                            }}>
                                                                                            <span
                                                                                                className="model-field-meta-label">匹配规则 <span
                                                                                                style={{
                                                                                                    fontSize: 10,
                                                                                                    color: 'var(--text-3)',
                                                                                                    fontWeight: 400
                                                                                                }}>({field.relation?.match_mode === 'or' ? '任一满足' : '全部满足'})</span></span>
                                                                                            <div style={{
                                                                                                display: 'flex',
                                                                                                flexDirection: 'column',
                                                                                                gap: 3
                                                                                            }}>
                                                                                                {field.relation.match_rules.map((rule, idx) => (
                                                                                                    <span key={idx}
                                                                                                          style={{
                                                                                                              fontSize: 12,
                                                                                                              color: 'var(--text-2)'
                                                                                                          }}>
                                                                                                    <code style={{
                                                                                                        fontSize: 10,
                                                                                                        padding: '1px 4px',
                                                                                                        borderRadius: 3,
                                                                                                        border: '1px solid var(--border-2)'
                                                                                                    }}>{rule.source_field}</code>
                                                                                                        {' '}{(rule.operator === 'in' ? 'in' : rule.operator === 'contains' ? '包含' : rule.operator === 'contained_by' ? '被包含' : '=')}{' '}
                                                                                                        <code style={{
                                                                                                            fontSize: 10,
                                                                                                            padding: '1px 4px',
                                                                                                            borderRadius: 3,
                                                                                                            border: '1px solid var(--border-2)'
                                                                                                        }}>{rule.target_field}</code>
                                                                                                </span>
                                                                                                ))}
                                                                                            </div>
                                                                                        </div>
                                                                                    )}
                                                                                </>
                                                                            )}
                                                                            {isAutoGen && field.relation?.source_field_name && (
                                                                                <div className="model-field-meta-row">
                                                                                    <span
                                                                                        className="model-field-meta-label">源关系</span>
                                                                                    <span
                                                                                        className="model-field-meta-value">{sourceModelName} · {field.relation.source_field_name}</span>
                                                                                </div>
                                                                            )}
                                                                        </div>
                                                                        {field.type === 'enum' && field.enum_options && field.enum_options.length > 0 && (
                                                                            <div className="model-field-card-enum">
                                                                                <span
                                                                                    className="model-field-meta-label">枚举选项</span>
                                                                                <div className="model-field-enum-list">
                                                                                    {field.enum_options.map((opt) => {
                                                                                        const {
                                                                                            value,
                                                                                            color
                                                                                        } = normalizeEnumOption(opt);
                                                                                        return (
                                                                                            <span key={value}
                                                                                                  className="model-field-enum-chip"
                                                                                                  style={{
                                                                                                      background: color + '18',
                                                                                                      color: color,
                                                                                                      border: '1px solid ' + color + '30',
                                                                                                  }}>{value}</span>
                                                                                        );
                                                                                    })}
                                                                                </div>
                                                                            </div>
                                                                        )}
                                                                    </div>
                                                                </div>
                                                            );
                                                        })}

                                                        {systemFields.length > 0 && (
                                                            <div className="model-field-section-divider">
                                                                <span className="model-field-section-divider-line"/>
                                                                <span className="model-field-section-divider-label"><i
                                                                    className="bi bi-gear"/> 系统字段</span>
                                                                <span className="model-field-section-divider-line"/>
                                                            </div>
                                                        )}

                                                        {systemFields.map((field) => (
                                                            <div key={field.id || field.name}
                                                                 className="model-field-card model-field-card-system">
                                                                <div className="model-field-card-header">
                                                                    <div className="model-field-card-title">
                                                                        <span
                                                                            className="model-field-card-name">{field.label || field.name}</span>
                                                                        <code
                                                                            className="model-field-card-key">{field.name || '—'}</code>
                                                                    </div>
                                                                    <div className="model-field-card-tags">
                                                                            <span
                                                                                className={`model-field-type-tag type-${field.type}`}>{getTypeLabel(field.type, field)}</span>
                                                                        <span
                                                                            className="model-field-flag-tag tag-system">系统字段</span>
                                                                    </div>
                                                                </div>
                                                                <div className="model-field-card-body">
                                                                    <div className="model-field-card-meta">
                                                                        {field.description && (
                                                                            <div className="model-field-meta-row">
                                                                                <span
                                                                                    className="model-field-meta-label">说明</span>
                                                                                <span
                                                                                    className="model-field-meta-value">{field.description}</span>
                                                                            </div>
                                                                        )}
                                                                        {field.default_value && (
                                                                            <div className="model-field-meta-row">
                                                                                <span
                                                                                    className="model-field-meta-label">默认值</span>
                                                                                <span
                                                                                    className="model-field-meta-value">{field.default_value}</span>
                                                                            </div>
                                                                        )}
                                                                    </div>
                                                                </div>
                                                            </div>
                                                        ))}
                                                    </>;
                                                })()}
                                            </div>
                                        )}
                                    </div>
                                </>
                            )}
                        </div>
                    </div>
                )}

                {isFieldModalOpen && (
                    <div className="modal-overlay">
                        <div className="modal-box model-modal model-field-modal"
                             onClick={(event) => event.stopPropagation()}>
                            <div className="modal-accent"/>
                            <div className="modal-header">
                                <div className="modal-title-group">
                                    <span className="modal-icon"><i className="bi bi-pencil-square"/></span>
                                    <h3 className="modal-title">{editingFieldId ? '编辑字段' : '添加字段'}</h3>
                                </div>
                                <button className="modal-close" onClick={closeFieldModal}>✕</button>
                            </div>

                            <div className="modal-body">
                                <div className="form-row">
                                    <div className="form-group">
                                        <label>字段名</label>
                                        <input
                                            autoFocus
                                            value={fieldDraft.name}
                                            onChange={(event) => updateFieldDraft({name: event.target.value.replace(/[\u00A0\u1680\u2000-\u200F\u202F\u205F\u2060-\u2064\u2066-\u2069\uFEFF\u00AD]/g, '')})}
                                            placeholder="例如：email"
                                        />
                                    </div>
                                    <div className="form-group">
                                        <label>显示名</label>
                                        <input
                                            value={fieldDraft.label}
                                            onChange={(event) => updateFieldDraft({label: event.target.value})}
                                            placeholder="例如：邮箱"
                                        />
                                    </div>
                                </div>

                                <div className="form-row">
                                    <div className="form-group">
                                        <label>字段类型</label>
                                        <select
                                            value={fieldDraft.type}
                                            onChange={(event) => updateFieldDraft((prev) => ({
                                                ...prev,
                                                type: event.target.value,
                                                unique: event.target.value === 'file' ? false : prev.unique,
                                                ip_version: event.target.value === 'ip' ? (prev.ip_version || 'ipv4') : prev.ip_version,
                                                enum_options: event.target.value === 'enum' ? (prev.enum_options || []) : prev.enum_options,
                                                relation: event.target.value === 'relation'
                                                    ? {
                                                        ...(prev.relation || {}),
                                                        model_id: prev.relation?.model_id || '',
                                                        relation_type: prev.relation?.relation_type || 'oneToOne',
                                                        foreign_key: prev.relation?.foreign_key || '',
                                                        display_field: prev.relation?.display_field || '',
                                                        local_display_field: prev.relation?.local_display_field || '',
                                                        auto_generated: Boolean(prev.relation?.auto_generated),
                                                    }
                                                    : {
                                                        ...(prev.relation || {}),
                                                        model_id: '',
                                                        relation_type: 'oneToOne',
                                                        foreign_key: '',
                                                        display_field: '',
                                                        local_display_field: '',
                                                        auto_generated: Boolean(prev.relation?.auto_generated),
                                                    },
                                            }))}
                                        >
                                            {FIELD_TYPES.map((item) => (
                                                <option key={item.value} value={item.value}>{item.label}</option>
                                            ))}
                                        </select>
                                    </div>
                                    {fieldDraft.type === 'ip' ? (
                                        <div className="form-group">
                                            <label>IP类型</label>
                                            <select
                                                value={fieldDraft.ip_version || 'ipv4'}
                                                onChange={(event) => updateFieldDraft({ip_version: event.target.value})}
                                            >
                                                {IP_SUBTYPES.map((item) => (
                                                    <option key={item.value} value={item.value}>{item.label}</option>
                                                ))}
                                            </select>
                                        </div>
                                    ) : fieldDraft.type === 'file' ? null : (
                                        <div className="form-group">
                                            <label>默认值</label>
                                            <input
                                                value={fieldDraft.default_value}
                                                onChange={(event) => updateFieldDraft({default_value: event.target.value})}
                                                placeholder="可选"
                                            />
                                        </div>
                                    )}
                                </div>
                                {fieldDraft.type === 'ip' && (
                                    <div className="form-row">
                                        <div className="form-group">
                                            <label>默认值</label>
                                            <input
                                                value={fieldDraft.default_value}
                                                onChange={(event) => updateFieldDraft({default_value: event.target.value})}
                                                placeholder={fieldDraft.ip_version === 'ipv6' ? '可选，例如 2001:db8::1' : '可选，例如 192.168.1.1'}
                                            />
                                        </div>
                                    </div>
                                )}

                                {(fieldDraft.type === 'number' || fieldDraft.type === 'float') && (
                                    <div className="form-row">
                                        <div className="form-group">
                                            <label>字段内容显示规则 <span style={{
                                                fontSize: 11,
                                                color: 'var(--text-3)',
                                                fontWeight: 400
                                            }}>（可选）</span></label>
                                            <input
                                                value={fieldDraft.display_transform || ''}
                                                onChange={(event) => updateFieldDraft({display_transform: event.target.value})}
                                                placeholder="例如：/ 1024、* 100、+ 10"
                                            />
                                            <div className="form-hint">
                                                设置展示时的运算规则，原始数据不变，仅影响显示。
                                                <br/>支持：+ - * / 运算，如 <code>/1024</code> <code>*100</code>
                                                <code>+10</code> <code>-5</code>，可组合如 <code>/1024/1024</code>
                                            </div>
                                        </div>
                                        <div className="form-group">
                                            <label>字段内容显示单位 <span style={{
                                                fontSize: 11,
                                                color: 'var(--text-3)',
                                                fontWeight: 400
                                            }}>（可选）</span></label>
                                            <input
                                                value={fieldDraft.display_unit || ''}
                                                onChange={(event) => updateFieldDraft({display_unit: event.target.value})}
                                                placeholder="例如：GB、MB、Hz"
                                            />
                                            <div className="form-hint">设置展示时追加的单位后缀。例如配置 GB，值 8192 经
                                                /1024 后显示为 8 GB。
                                            </div>
                                        </div>
                                    </div>
                                )}

                                <div className="form-group">
                                    <label>数据处理脚本（Python）<span style={{
                                        fontSize: 11,
                                        color: 'var(--text-3)',
                                        fontWeight: 400
                                    }}>（可选，写入时转换字段值）</span></label>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                        <select
                                            value={fieldDraft.value_script_lang || ''}
                                            onChange={(event) => {
                                                const lang = event.target.value;
                                                updateFieldDraft((prev) => ({
                                                    ...prev,
                                                    value_script_lang: lang,
                                                    value_script: lang && !(prev.value_script || '').trim()
                                                        ? VALUE_SCRIPT_TEMPLATE
                                                        : prev.value_script,
                                                }));
                                            }}
                                            style={{width: 160}}
                                        >
                                            <option value="">不启用</option>
                                            <option value="python3">Python 3</option>
                                            <option value="python2">Python 2</option>
                                        </select>
                                    </div>
                                    {fieldDraft.value_script_lang ? (
                                        <>
                                            <textarea
                                                className="value-script-textarea"
                                                value={fieldDraft.value_script || ''}
                                                onChange={(event) => updateFieldDraft({value_script: event.target.value})}
                                                rows={7}
                                                spellCheck={false}
                                                placeholder={'# 定义 transform(value)，返回处理后的值\n# 例如原始值 "12U" 只保留数字：\ndef transform(value):\n    s = str(value)\n    return s.split("U")[0] if s.endswith("U") else s'}
                                                style={{
                                                    marginTop: 8,
                                                    fontFamily: 'SFMono-Regular, Menlo, Consolas, monospace',
                                                    fontSize: 12,
                                                    lineHeight: 1.5,
                                                    whiteSpace: 'pre',
                                                    resize: 'vertical'
                                                }}
                                            />
                                            <div className="form-hint" style={{marginTop: 6}}>
                                                脚本需定义 <code>transform(value)</code> 固定方法，并返回处理后的值。数据创建/更新/导入时执行，<strong>处理结果直接入库</strong>，接口与页面均返回处理后的值；脚本异常时保留原始值。
                                            </div>
                                            <div style={{
                                                display: 'flex',
                                                alignItems: 'stretch',
                                                gap: 8,
                                                marginTop: 8,
                                                flexWrap: 'wrap'
                                            }}>
                                                <input
                                                    value={valueScriptTest.value}
                                                    onChange={(event) => setValueScriptTest((prev) => ({
                                                        ...prev,
                                                        value: event.target.value
                                                    }))}
                                                    placeholder="输入测试值，如 12GB"
                                                    style={{flex: '1 1 140px', maxWidth: 220}}
                                                />
                                                <button
                                                    type="button"
                                                    className="btn btn-sm"
                                                    onClick={runValueScriptTest}
                                                    disabled={valueScriptTest.running || !(fieldDraft.value_script || '').trim() || valueScriptTest.value === ''}
                                                    style={{
                                                        display: 'inline-flex',
                                                        alignItems: 'center',
                                                        justifyContent: 'center'
                                                    }}
                                                >
                                                    <i className="bi bi-play-fill"></i> {valueScriptTest.running ? '运行中…' : '测试'}
                                                </button>
                                                {valueScriptTest.result !== null && !valueScriptTest.error && (
                                                    <span style={{fontSize: 12, color: 'var(--green, #22c55e)'}}>
                                                        输出：<strong>{String(valueScriptTest.result)}</strong>
                                                    </span>
                                                )}
                                                {valueScriptTest.error && (
                                                    <span style={{
                                                        fontSize: 12,
                                                        color: 'var(--red, #ef4444)'
                                                    }}>{valueScriptTest.error}</span>
                                                )}
                                            </div>
                                        </>
                                    ) : (
                                        <div className="form-hint">启用后，该字段的值在保存时先用脚本加工再入库，例如把
                                            “12U” 存为 “12”。未配置则原样存储。</div>
                                    )}
                                </div>

                                {fieldDraft.type === 'enum' && (
                                    <div className="form-group">
                                        <label>枚举选项</label>
                                        <div style={{display: 'flex', gap: '8px', marginBottom: '8px'}}>
                                            <input
                                                value={enumInputValue}
                                                onChange={(e) => setEnumInputValue(e.target.value)}
                                                placeholder="输入枚举选项"
                                                onKeyDown={(e) => {
                                                    if (e.key === 'Enter') {
                                                        e.preventDefault();
                                                        addEnumOption();
                                                    }
                                                }}
                                            />
                                            <button
                                                type="button"
                                                className="btn btn-sm"
                                                onClick={addEnumOption}
                                            >
                                                添加
                                            </button>
                                        </div>
                                        {(fieldDraft.enum_options || []).length > 0 && (
                                            <div style={{display: 'flex', flexWrap: 'wrap', gap: '8px'}}>
                                                {fieldDraft.enum_options.map((option, idx) => {
                                                    const {value, color} = normalizeEnumOption(option);
                                                    return (
                                                        <span
                                                            key={value}
                                                            style={{
                                                                display: 'inline-flex',
                                                                alignItems: 'center',
                                                                gap: '4px',
                                                                padding: '2px 10px 2px 6px',
                                                                borderRadius: '999px',
                                                                background: color + '18',
                                                                color: color,
                                                                border: '1px solid ' + color + '30',
                                                                fontSize: 12,
                                                                fontWeight: 500,
                                                            }}
                                                        >
                                                            <input
                                                                type="color"
                                                                value={color}
                                                                onChange={(e) => {
                                                                    setFieldDraft((prev) => ({
                                                                        ...prev,
                                                                        enum_options: (prev.enum_options || []).map((opt, i) =>
                                                                            i === idx ? {
                                                                                value,
                                                                                color: e.target.value
                                                                            } : opt
                                                                        ),
                                                                    }));
                                                                }}
                                                                style={{
                                                                    width: 16, height: 16, padding: 0, border: 'none',
                                                                    borderRadius: '50%', cursor: 'pointer',
                                                                    background: 'none', flexShrink: 0,
                                                                }}
                                                                title="点击修改颜色"
                                                            />
                                                            {value}
                                                            <button
                                                                type="button"
                                                                onClick={() => removeEnumOption(value)}
                                                                style={{
                                                                    background: 'none',
                                                                    border: 'none',
                                                                    cursor: 'pointer',
                                                                    padding: '0 2px',
                                                                    fontSize: '13px',
                                                                    color: color,
                                                                    opacity: 0.6,
                                                                    lineHeight: 1,
                                                                }}
                                                            >
                                                                ×
                                                            </button>
                                                        </span>
                                                    );
                                                })}
                                            </div>
                                        )}
                                        <div className="form-hint">输入枚举选项后点击添加或按回车键。</div>
                                    </div>
                                )}

                                {(fieldDraft.type === 'date' || fieldDraft.type === 'datetime') && (
                                    <div className="form-group">
                                        <label className="toggle-switch" style={{
                                            display: 'inline-flex',
                                            alignItems: 'center',
                                            gap: 8,
                                            marginBottom: 0,
                                            fontWeight: 400,
                                            textTransform: 'none',
                                            letterSpacing: 'normal'
                                        }}>
                                            <input
                                                type="checkbox"
                                                checked={Boolean(fieldDraft.field_alert?.enabled)}
                                                onChange={(event) => updateFieldDraft((prev) => ({
                                                    ...prev,
                                                    field_alert: {
                                                        ...createEmptyFieldAlert(prev.field_alert),
                                                        enabled: event.target.checked
                                                    },
                                                }))}
                                            />
                                            <span className="toggle-track"></span>
                                            <span className="toggle-label">开启字段告警</span>
                                            <span style={{
                                                fontSize: 11,
                                                color: 'var(--text-3)',
                                                fontWeight: 400
                                            }}>（到期按所选方式发送提醒）</span>
                                        </label>
                                        {fieldDraft.field_alert?.enabled && (
                                            <>
                                                <div className="form-hint" style={{marginBottom: 8}}>
                                                    开启后，在「模型数据」新建/编辑该字段时可设置告警触发时间（提前 N 天 或
                                                    指定具体日期/日期时间）。
                                                </div>
                                                <div style={{marginBottom: 10}}>
                                                    <label>告警方式（通知配置）</label>
                                                    {notifyConfigs.filter((c) => c.enabled).length === 0 ? (
                                                        <div
                                                            className="form-hint">暂无启用的通知配置，请先到「通知配置」页面创建并启用。</div>
                                                    ) : (
                                                        <div ref={fieldAlertNotifyWrapRef}
                                                             style={{position: 'relative'}}>
                                                            <div
                                                                onClick={() => setFieldAlertNotifyOpen((open) => !open)}
                                                                style={{
                                                                    display: 'flex',
                                                                    flexWrap: 'wrap',
                                                                    alignItems: 'center',
                                                                    gap: 4,
                                                                    minHeight: 34,
                                                                    padding: '5px 28px 5px 8px',
                                                                    border: `1px solid ${fieldAlertNotifyOpen ? 'var(--accent, #4f7cff)' : 'var(--border-2)'}`,
                                                                    borderRadius: 6,
                                                                    cursor: 'pointer',
                                                                    background: 'var(--surface-2)',
                                                                }}
                                                            >
                                                                {(fieldDraft.field_alert?.notify_config_ids || []).length === 0 ? (
                                                                    <span style={{
                                                                        fontSize: 12,
                                                                        color: 'var(--text-3)'
                                                                    }}>点击选择告警方式</span>
                                                                ) : (
                                                                    (fieldDraft.field_alert.notify_config_ids || []).map((cid) => {
                                                                        const ch = flattenedNotificationChannels.find((c) => c.id === cid) || notifyConfigs.find((c) => c.id === cid || c.config_type === cid);
                                                                        const name = ch?.name || cid;
                                                                        const type = ch?.type || ch?.config_type || (cid.includes(':') ? cid.split(':')[0] : cid);
                                                                        return (
                                                                            <span key={cid} style={{
                                                                                display: 'inline-flex',
                                                                                alignItems: 'center',
                                                                                gap: 5,
                                                                                padding: '2px 8px',
                                                                                borderRadius: 12,
                                                                                fontSize: 12,
                                                                                background: 'var(--accent-bg, rgba(79,124,255,0.12))',
                                                                            }}>
                                                                                <NotifyTypeIcon type={type} size={13}/>
                                                                                {name}
                                                                                <span
                                                                                    style={{
                                                                                        cursor: 'pointer',
                                                                                        fontWeight: 700,
                                                                                        lineHeight: 1
                                                                                    }}
                                                                                    onClick={(event) => {
                                                                                        event.stopPropagation();
                                                                                        updateFieldDraft((prev) => ({
                                                                                            ...prev,
                                                                                            field_alert: {
                                                                                                ...createEmptyFieldAlert(prev.field_alert),
                                                                                                notify_config_ids: prev.field_alert.notify_config_ids.filter((x) => x !== cid),
                                                                                            },
                                                                                        }));
                                                                                    }}
                                                                                >×</span>
                                                                            </span>
                                                                        );
                                                                    })
                                                                )}
                                                                <i className="bi bi-chevron-down" style={{
                                                                    position: 'absolute',
                                                                    right: 9,
                                                                    top: '50%',
                                                                    transform: 'translateY(-50%)',
                                                                    fontSize: 11,
                                                                    color: 'var(--text-3)',
                                                                    pointerEvents: 'none'
                                                                }}/>
                                                            </div>
                                                            {fieldAlertNotifyOpen && (
                                                                <div style={{
                                                                    position: 'absolute',
                                                                    top: '100%',
                                                                    left: 0,
                                                                    right: 0,
                                                                    zIndex: 100,
                                                                    maxHeight: 220,
                                                                    overflowY: 'auto',
                                                                    marginTop: 4,
                                                                    background: 'var(--surface)',
                                                                    border: '1px solid var(--border-2)',
                                                                    borderRadius: 8,
                                                                    boxShadow: '0 8px 24px rgba(0, 0, 0, 0.25)',
                                                                }}>
                                                                    {(() => {
                                                                        const channels = [
                                                                            {
                                                                                id: 'internal_message',
                                                                                name: '站内信（广播通知）',
                                                                                type: 'internal_message',
                                                                                typeName: '站内信',
                                                                            }
                                                                        ];
                                                                        notifyConfigs.filter((c) => c.enabled).forEach((cfg) => {
                                                                            if (cfg.config?.items && Array.isArray(cfg.config.items) && cfg.config.items.length > 0) {
                                                                                cfg.config.items.forEach((item) => {
                                                                                    if (item.enabled !== false) {
                                                                                        channels.push({
                                                                                            id: `${cfg.config_type}:${item.id}`,
                                                                                            name: item.name || cfg.name,
                                                                                            type: cfg.config_type,
                                                                                            typeName: NOTIFY_TYPE_LABELS[cfg.config_type] || cfg.config_type,
                                                                                        });
                                                                                    }
                                                                                });
                                                                            } else {
                                                                                channels.push({
                                                                                    id: cfg.id,
                                                                                    name: cfg.name,
                                                                                    type: cfg.config_type,
                                                                                    typeName: NOTIFY_TYPE_LABELS[cfg.config_type] || cfg.config_type,
                                                                                });
                                                                            }
                                                                        });

                                                                        if (channels.length === 0) {
                                                                            return (
                                                                                <div style={{
                                                                                    padding: '10px 12px',
                                                                                    fontSize: 12,
                                                                                    color: 'var(--text-3)',
                                                                                    textAlign: 'center'
                                                                                }}>
                                                                                    暂无已启用的通知配置
                                                                                </div>
                                                                            );
                                                                        }

                                                                        return channels.map((ch) => {
                                                                            const checked = (fieldDraft.field_alert.notify_config_ids || []).includes(ch.id);
                                                                            return (
                                                                                <div
                                                                                    key={ch.id}
                                                                                    onClick={() => updateFieldDraft((prev) => {
                                                                                        const ids = new Set(prev.field_alert?.notify_config_ids || []);
                                                                                        if (ids.has(ch.id)) {
                                                                                            ids.delete(ch.id);
                                                                                        } else {
                                                                                            ids.add(ch.id);
                                                                                        }
                                                                                        return {
                                                                                            ...prev,
                                                                                            field_alert: {
                                                                                                ...createEmptyFieldAlert(prev.field_alert),
                                                                                                notify_config_ids: Array.from(ids)
                                                                                            },
                                                                                        };
                                                                                    })}
                                                                                    style={{
                                                                                        display: 'flex',
                                                                                        alignItems: 'center',
                                                                                        gap: 6,
                                                                                        padding: '8px 12px',
                                                                                        fontSize: 13,
                                                                                        color: 'var(--text)',
                                                                                        cursor: 'pointer',
                                                                                        whiteSpace: 'nowrap',
                                                                                        transition: 'background 0.15s ease'
                                                                                    }}
                                                                                    onMouseEnter={(e) => e.currentTarget.style.background = 'var(--accent-bg)'}
                                                                                    onMouseLeave={(e) => e.currentTarget.style.background = 'transparent'}
                                                                                >
                                                                                    <input type="checkbox"
                                                                                           checked={checked} readOnly
                                                                                           style={{
                                                                                               margin: 0,
                                                                                               flexShrink: 0,
                                                                                               width: 14,
                                                                                               height: 14
                                                                                           }}/>
                                                                                    <NotifyTypeIcon type={ch.type}
                                                                                                    size={15}/>
                                                                                    <span>{ch.name}</span>
                                                                                    <span style={{
                                                                                        fontSize: 11,
                                                                                        color: 'var(--text-3)'
                                                                                    }}>（{ch.typeName}）</span>
                                                                                </div>
                                                                             );
                                                                        });
                                                                    })()}
                                                    </div>
                                                )}
                                            </div>
                                        )}
                                    </div>
                                                <div style={{
                                                    marginTop: 10,
                                                    display: 'flex',
                                                    flexDirection: 'column',
                                                    gap: 6,
                                                }}>
                                                    <label style={{
                                                        margin: 0,
                                                        display: 'flex',
                                                        alignItems: 'center',
                                                        gap: 6,
                                                        cursor: 'pointer'
                                                    }}>
                                                        <input
                                                            type="checkbox"
                                                            checked={Boolean(fieldDraft.field_alert?.repeat_enabled)}
                                                            onChange={(event) => updateFieldDraft((prev) => ({
                                                                ...prev,
                                                                field_alert: {
                                                                    ...createEmptyFieldAlert(prev.field_alert),
                                                                    repeat_enabled: event.target.checked
                                                                },
                                                            }))}
                                                            style={{width: 'auto', margin: 0, flexShrink: 0}}
                                                        />
                                                        <span
                                                            style={{fontWeight: 500}}>间隔重复发送</span>
                                                        <span style={{
                                                            fontSize: 11,
                                                            color: 'var(--text-3)',
                                                            fontWeight: 400
                                                        }}>（首次触发后按间隔周期再次提醒）</span>
                                                    </label>
                                                    {fieldDraft.field_alert?.repeat_enabled && (
                                                        <div style={{
                                                            display: 'flex',
                                                            alignItems: 'center',
                                                            gap: 8,
                                                            flexWrap: 'wrap'
                                                        }}>
                                                            <label style={{fontSize: 12, margin: 0, whiteSpace: 'nowrap', display: 'inline-flex', alignItems: 'center'}}>每
                                                                <input
                                                                    type="text"
                                                                    inputMode="numeric"
                                                                    value={fieldDraft.field_alert?.repeat_interval ?? 1}
                                                                    onChange={(event) => {
                                                                        const v = event.target.value.replace(/\D/g, '');
                                                                        updateFieldDraft((prev) => ({
                                                                            ...prev,
                                                                            field_alert: {
                                                                                ...createEmptyFieldAlert(prev.field_alert),
                                                                                repeat_interval: v
                                                                            },
                                                                        }));
                                                                    }}
                                                                    style={{
                                                                        width: 60,
                                                                        margin: '0 4px',
                                                                        padding: '3px 6px',
                                                                        height: 28,
                                                                        boxSizing: 'border-box',
                                                                        border: '1px solid var(--border-2)',
                                                                        borderRadius: 6,
                                                                        background: 'var(--surface)'
                                                                    }}
                                                                />
                                                                <select
                                                                    value={fieldDraft.field_alert?.repeat_unit || 'day'}
                                                                    onChange={(event) => updateFieldDraft((prev) => ({
                                                                        ...prev,
                                                                        field_alert: {
                                                                            ...createEmptyFieldAlert(prev.field_alert),
                                                                            repeat_unit: event.target.value
                                                                        },
                                                                    }))}
                                                                    style={{
                                                                        marginLeft: 4,
                                                                        height: 28,
                                                                        padding: '0 6px',
                                                                        boxSizing: 'border-box',
                                                                        border: '1px solid var(--border-2)',
                                                                        borderRadius: 6,
                                                                        background: 'var(--surface)'
                                                                    }}
                                                                >
                                                                    <option value="hour">小时</option>
                                                                    <option value="day">天</option>
                                                                </select>
                                                                <span style={{
                                                                    margin: '0 8px',
                                                                    fontSize: 12,
                                                                    whiteSpace: 'nowrap'
                                                                }}>重复后再次提醒，加上首次共提醒</span>
                                                                <input
                                                                    type="text"
                                                                    inputMode="numeric"
                                                                    value={fieldDraft.field_alert?.repeat_times ?? 1}
                                                                    onChange={(event) => {
                                                                        const v = event.target.value.replace(/\D/g, '');
                                                                        updateFieldDraft((prev) => ({
                                                                            ...prev,
                                                                            field_alert: {
                                                                                ...createEmptyFieldAlert(prev.field_alert),
                                                                                repeat_times: v
                                                                            },
                                                                        }));
                                                                    }}
                                                                    style={{
                                                                        width: 60,
                                                                        margin: '0 4px',
                                                                        padding: '3px 6px',
                                                                        border: '1px solid var(--border-2)',
                                                                        borderRadius: 6,
                                                                        background: 'var(--surface)'
                                                                    }}
                                                                />
                                                                <span style={{
                                                                    fontSize: 12,
                                                                    whiteSpace: 'nowrap'
                                                                }}>次</span>
                                                            </label>
                                                            <span style={{
                                                                fontSize: 11,
                                                                color: 'var(--text-3)',
                                                                flexBasis: '100%'
                                                            }}>
                                                                {(() => {
                                                                    const ti = Number(fieldDraft.field_alert?.repeat_times);
                                                                    const iv = Number(fieldDraft.field_alert?.repeat_interval);
                                                                    if (!ti || ti < 1) {
                                                                        return <span style={{color: '#ef4444'}}>重复发送次数至少配置 1 次（加上首次至少共提醒 2 次）</span>;
                                                                    }
                                                                    if (!iv || iv < 1) {
                                                                        return <span style={{color: '#ef4444'}}>重复间隔至少配置 1{fieldDraft.field_alert?.repeat_unit === 'hour' ? ' 小时' : ' 天'}</span>;
                                                                    }
                                                                    return `首次提醒后，每隔 ${iv} ${fieldDraft.field_alert?.repeat_unit === 'hour' ? '小时' : '天'} 再提醒 ${ti} 次（共 ${ti + 1} 次）`;
                                                                })()}
                                                            </span>
                                                        </div>
                                                    )}
                                                </div>
                                                <label style={{marginTop: 14}}>通知模板 <span style={{
                                                    fontSize: 11,
                                                    color: 'var(--text-3)',
                                                    fontWeight: 400
                                                }}>（可选，留空使用默认模板）</span></label>
                                                <textarea
                                                    className="model-description-textarea"
                                                    rows={3}
                                                    value={fieldDraft.field_alert.template || ''}
                                                    onChange={(event) => {
                                                        setFieldAlertTestResult(null);
                                                        updateFieldDraft((prev) => ({
                                                            ...prev,
                                                            field_alert: {
                                                                ...createEmptyFieldAlert(prev.field_alert),
                                                                template: event.target.value
                                                            },
                                                        }));
                                                    }}
                                                    placeholder={'支持变量：{{model_name}}、{{instance_name}}、{{field_label}}、{{field_name}}、{{field_value}}、{{alert_time}}'}
                                                />

                                                <div style={{
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    justifyContent: 'space-between',
                                                    marginTop: 8,
                                                    gap: 10
                                                }}>
                                                    <button
                                                        type="button"
                                                        className="btn btn-default btn-sm"
                                                        disabled={!fieldDraft.field_alert?.enabled || !fieldDraft.field_alert?.notify_config_ids?.length || fieldAlertTesting}
                                                        onClick={handleTestFieldAlert}
                                                        style={{
                                                            display: 'inline-flex',
                                                            alignItems: 'center',
                                                            gap: 5,
                                                            opacity: (!fieldDraft.field_alert?.enabled || !fieldDraft.field_alert?.notify_config_ids?.length) ? 0.5 : 1,
                                                            cursor: (!fieldDraft.field_alert?.enabled || !fieldDraft.field_alert?.notify_config_ids?.length) ? 'not-allowed' : 'pointer'
                                                        }}
                                                    >
                                                        <i className={fieldAlertTesting ? 'bi bi-arrow-repeat spin' : 'bi bi-send'}/>
                                                        {fieldAlertTesting ? '正在发送测试...' : '测试告警通知'}
                                                    </button>
                                                    <span style={{
                                                        fontSize: 12,
                                                        color: 'var(--text-3)',
                                                        textAlign: 'right'
                                                    }}>
                                                        {(!fieldDraft.field_alert?.enabled || !fieldDraft.field_alert?.notify_config_ids?.length)
                                                            ? '请先开启告警并选择告警方式后再进行测试'
                                                            : '将向选中的通知渠道发送一条包含示例数据的测试提醒'}
                                                    </span>
                                                </div>

                                                {fieldAlertTestResult && (
                                                    <div style={{
                                                        marginTop: 10,
                                                        padding: 10,
                                                        borderRadius: 8,
                                                        background: 'var(--surface-2, rgba(128,128,128,0.04))',
                                                        border: `1px solid ${fieldAlertTestResult.success ? 'var(--border-2)' : 'rgba(239, 68, 68, 0.3)'}`,
                                                        fontSize: 12,
                                                        display: 'flex',
                                                        flexDirection: 'column',
                                                        gap: 6
                                                    }}>
                                                        <div style={{
                                                            display: 'flex',
                                                            alignItems: 'center',
                                                            justifyContent: 'space-between',
                                                            borderBottom: '1px solid var(--border)',
                                                            paddingBottom: 6
                                                        }}>
                                                            <strong style={{
                                                                color: fieldAlertTestResult.success ? '#10b981' : '#ef4444',
                                                                display: 'flex',
                                                                alignItems: 'center',
                                                                gap: 5
                                                            }}>
                                                                <i className={fieldAlertTestResult.success ? 'bi bi-check-circle-fill' : 'bi bi-exclamation-octagon-fill'}/>
                                                                {fieldAlertTestResult.success ? '测试发送完成' : '部分/全部渠道发送失败'}
                                                            </strong>
                                                            <span style={{
                                                                fontSize: 11,
                                                                color: 'var(--text-3)'
                                                            }}>渲染预览与渠道推送结果</span>
                                                        </div>
                                                        {fieldAlertTestResult.rendered_template && (
                                                            <div>
                                                                <div style={{
                                                                    color: 'var(--text-3)',
                                                                    marginBottom: 2
                                                                }}>渲染文本预览：
                                                                </div>
                                                                <div style={{
                                                                    background: 'var(--surface-1)',
                                                                    padding: '6px 8px',
                                                                    borderRadius: 4,
                                                                    whiteSpace: 'pre-wrap',
                                                                    color: 'var(--text-1)',
                                                                    border: '1px solid var(--border)'
                                                                }}>
                                                                    {fieldAlertTestResult.rendered_template}
                                                                </div>
                                                            </div>
                                                        )}
                                                        <div style={{
                                                            display: 'flex',
                                                            flexDirection: 'column',
                                                            gap: 4,
                                                            marginTop: 2
                                                        }}>
                                                            {fieldAlertTestResult.results.map((res, i) => (
                                                                <div key={i} style={{
                                                                    display: 'flex',
                                                                    alignItems: 'center',
                                                                    justifyContent: 'space-between',
                                                                    padding: '4px 8px',
                                                                    borderRadius: 4,
                                                                    background: res.success ? 'rgba(16, 185, 129, 0.08)' : 'rgba(239, 68, 68, 0.08)',
                                                                    color: res.success ? '#10b981' : '#ef4444',
                                                                }}>
                                                                    <span
                                                                        style={{fontWeight: 500}}>{res.channel_name || '通知渠道'}</span>
                                                                    <span>{res.success ? '发送成功 ✓' : `失败: ${res.error}`}</span>
                                                                </div>
                                                            ))}
                                                        </div>
                                                    </div>
                                                )}
                                            </>
                                        )}
                                    </div>
                                )}

                                <div className="form-group">
                                    <label>字段说明</label>
                                    <textarea
                                        className="model-description-textarea"
                                        value={fieldDraft.description}
                                        onChange={(event) => updateFieldDraft({description: event.target.value})}
                                        placeholder="# 补充字段语义或约束说明..."
                                        rows={2}
                                    />
                                </div>

                                {fieldDraft.type !== 'relation' && (
                                    <div className="model-ref-panel">
                                        <div style={{
                                            fontWeight: 600,
                                            fontSize: 13,
                                            color: 'var(--text-1)',
                                            marginBottom: 4
                                        }}>
                                            <i className="bi bi-link-45deg" style={{marginRight: 4, color: '#10b981'}}/>
                                            引用其他模型字段（可选）
                                        </div>
                                        <div className="form-hint" style={{marginBottom: 10}}>
                                            配置后在「模型数据」中新增/编辑该字段时，可直接下拉选择该模型字段的值进行快速绑定。
                                        </div>
                                        {(() => {
                                            const targetModel = models.find((m) => m.id === fieldDraft.ref_model?.model_id);
                                            const refFields = (targetModel?.fields || []).filter(
                                                (f) => !f.name.startsWith('_') && f.type !== 'relation' && f.type !== 'json' && f.type !== 'struct' && f.type !== 'array'
                                            );
                                            return (
                                                <div className="form-row">
                                                    <div className="form-group">
                                                        <label>引用模型</label>
                                                        <SearchableSelect
                                                            width={240}
                                                            placeholder="选择引用模型"
                                                            emptyLabel="不引用其他模型（自主输入）"
                                                            value={fieldDraft.ref_model?.model_id || ''}
                                                            options={availableRelationModels.map((item) => ({
                                                                value: item.id,
                                                                label: `${item.name}（${item.model_id || item.id}）`,
                                                            }))}
                                                            onChange={(selectedModelId) => {
                                                                updateFieldDraft((prev) => ({
                                                                    ...prev,
                                                                    ref_model: {
                                                                        model_id: selectedModelId,
                                                                        field_name: '',
                                                                    },
                                                                }));
                                                            }}
                                                        />
                                                    </div>
                                                    <div className="form-group">
                                                        <label>引用字段</label>
                                                        <SearchableSelect
                                                            width={240}
                                                            placeholder="选择字段"
                                                            emptyLabel="请选择字段"
                                                            disabled={!fieldDraft.ref_model?.model_id}
                                                            value={fieldDraft.ref_model?.field_name || ''}
                                                            options={refFields.map((f) => ({
                                                                value: f.name,
                                                                label: `${f.label || f.name}（${f.name} · ${getFieldTypeLabel(f.type)}）`,
                                                            }))}
                                                            onChange={(selectedFieldName) => {
                                                                updateFieldDraft((prev) => ({
                                                                    ...prev,
                                                                    ref_model: {
                                                                        ...(prev.ref_model || {}),
                                                                        field_name: selectedFieldName,
                                                                    },
                                                                }));
                                                            }}
                                                        />
                                                    </div>
                                                </div>
                                            );
                                        })()}
                                    </div>
                                )}

                                <div className="model-checkbox-grid">
                                    <label className="model-checkbox-item">
                                        <span className="model-checkbox-head">
                                            <input
                                                type="checkbox"
                                                checked={fieldDraft.required}
                                                onChange={(event) => updateFieldDraft({required: event.target.checked})}
                                            />
                                            <span>必填</span>
                                        </span>
                                    </label>
                                    <label className="model-checkbox-item">
                                        <span className="model-checkbox-head">
                                            <input
                                                type="checkbox"
                                                checked={fieldDraft.unique}
                                                onChange={(event) => updateFieldDraft({unique: event.target.checked})}
                                                disabled={fieldDraft.type === 'file'}
                                            />
                                            <span>唯一</span>
                                        </span>
                                        <span className="model-checkbox-desc">多个唯一字段将组成联合唯一键</span>
                                    </label>
                                    <label className="model-checkbox-item">
                                        <span className="model-checkbox-head">
                                            <input
                                                type="checkbox"
                                                checked={fieldDraft.display_avatar || false}
                                                onChange={(event) => updateFieldDraft({display_avatar: event.target.checked})}
                                            />
                                            <span>头像样式</span>
                                        </span>
                                        <span className="model-checkbox-desc">开启后以「头像 + 名称」样式展示，适用于人员类字段</span>
                                    </label>
                                    <label className="model-checkbox-item">
                                        <span className="model-checkbox-head">
                                            <input
                                                type="checkbox"
                                                checked={fieldDraft.badge_style || false}
                                                onChange={(event) => updateFieldDraft({
                                                    badge_style: event.target.checked,
                                                    ...(event.target.checked ? {} : {badge_color: '', badge_text_color: ''}),
                                                })}
                                            />
                                            <span>徽章样式</span>
                                        </span>
                                        <span className="model-checkbox-desc">开启后该字段内容在模型数据中将以徽章样式展示</span>
                                    </label>
                                </div>

                                {fieldDraft.badge_style && (
                                    <div style={{marginTop: 12, display: 'flex', alignItems: 'center', gap: 20, flexWrap: 'wrap'}}>
                                        <span style={{display: 'inline-flex', alignItems: 'center', gap: 8}}>
                                            <label style={{fontSize: 13, color: 'var(--text-2)', fontWeight: 500, margin: 0}}>徽章颜色（背景 + 边线）</label>
                                            <ColorChip
                                                title="点击修改背景 + 边线颜色"
                                                value={fieldDraft.badge_color}
                                                onSelect={(val) => updateFieldDraft({badge_color: val})}
                                                onClear={() => updateFieldDraft({badge_color: ''})}
                                            />
                                        </span>
                                        <span style={{display: 'inline-flex', alignItems: 'center', gap: 8}}>
                                            <label style={{fontSize: 13, color: 'var(--text-2)', fontWeight: 500, margin: 0}}>字体颜色</label>
                                            <ColorChip
                                                title="点击修改字体颜色"
                                                value={fieldDraft.badge_text_color || '#1f2937'}
                                                onSelect={(val) => updateFieldDraft({badge_text_color: val})}
                                                onClear={() => updateFieldDraft({badge_text_color: ''})}
                                            />
                                        </span>
                                        <span style={{display: 'inline-flex', alignItems: 'center', gap: 6}}>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>预览：</span>
                                            <span style={{
                                                display: 'inline-flex',
                                                alignItems: 'center',
                                                padding: '1px 10px',
                                                borderRadius: 6,
                                                fontSize: 12,
                                                fontWeight: 500,
                                                border: '1px solid ' + normalizeBadgeColor(fieldDraft.badge_color),
                                                background: normalizeBadgeColor(fieldDraft.badge_color),
                                                color: normalizeBadgeColor(fieldDraft.badge_text_color || '#1f2937'),
                                            }}>示例</span>
                                        </span>
                                    </div>
                                )}


                                {fieldDraft.type === 'relation' && (
                                    <div className="model-relation-panel">
                                        {fieldDraft.relation?.auto_generated && (
                                            <div
                                                className="form-hint">该关系字段由对端模型自动生成，关联模型不可改，但其他配置仍可调整。
                                            </div>
                                        )}

                                        <div className="form-row">
                                            <div className="form-group">
                                                <label>关联模型</label>
                                                <SearchableSelect
                                                    width={220}
                                                    placeholder="请选择模型"
                                                    emptyLabel="请选择模型"
                                                    disabled={Boolean(fieldDraft.relation?.auto_generated)}
                                                    value={fieldDraft.relation?.model_id || ''}
                                                    options={availableRelationModels.map((item) => ({
                                                        value: item.id,
                                                        label: `${item.name}（${item.model_id || item.id}）`,
                                                    }))}
                                                    onChange={(modelId) => updateFieldDraft((prev) => ({
                                                        ...prev,
                                                        relation: {
                                                            ...(prev.relation || {}),
                                                            model_id: modelId,
                                                        },
                                                    }))}
                                                />
                                            </div>
                                            <div className="form-group">
                                                <label>关系类型</label>
                                                <select
                                                    value={fieldDraft.relation?.relation_type || 'oneToOne'}
                                                    onChange={(event) => updateFieldDraft((prev) => ({
                                                        ...prev,
                                                        relation: {
                                                            ...(prev.relation || {}),
                                                            relation_type: event.target.value,
                                                        },
                                                    }))}
                                                >
                                                    {RELATION_TYPES.map((item) => (
                                                        <option key={item.value}
                                                                value={item.value}>{item.label}</option>
                                                    ))}
                                                </select>
                                                <div className="form-hint">
                                                    {getRelationTypeDesc(fieldDraft.relation?.relation_type)}
                                                </div>
                                            </div>
                                        </div>

                                        <div className="form-row">
                                            <div className="form-group">
                                                <label>本端展示字段</label>
                                                {(() => {
                                                    const localFields = (form.fields || []).filter((f) => f.type !== 'relation' && !isSystemField(f) && f.name);
                                                    return (
                                                        <SearchableSelect
                                                            width={220}
                                                            placeholder="自动回退"
                                                            emptyLabel="自动回退"
                                                            disabled={isSystemField(fieldDraft) || false}
                                                            value={fieldDraft.relation?.local_display_field || ''}
                                                            options={localFields.map((f) => ({
                                                                value: f.name,
                                                                label: f.label || f.name,
                                                            }))}
                                                            onChange={(fieldName) => updateFieldDraft((prev) => ({
                                                                ...prev,
                                                                relation: {
                                                                    ...(prev.relation || {}),
                                                                    local_display_field: fieldName,
                                                                },
                                                            }))}
                                                        />
                                                    );
                                                })()}
                                                <div
                                                    className="form-hint">选择当前模型中用于展示的字段，仅作反向关系字段的展示用。留空则自动回退。
                                                </div>
                                            </div>
                                            <div className="form-group">
                                                <label>对端展示字段</label>
                                                {(() => {
                                                    const targetModel = models.find((m) => m.id === fieldDraft.relation?.model_id || m.model_id === fieldDraft.relation?.model_id);
                                                    const targetFields = (targetModel?.fields || []).filter((f) => f.type !== 'relation' && !isSystemField(f));
                                                    return (
                                                        <SearchableSelect
                                                            width={220}
                                                            placeholder="自动回退"
                                                            emptyLabel="自动回退"
                                                            disabled={!fieldDraft.relation?.model_id}
                                                            value={fieldDraft.relation?.display_field || ''}
                                                            options={targetFields.map((f) => ({
                                                                value: f.name,
                                                                label: f.label || f.name,
                                                            }))}
                                                            onChange={(fieldName) => updateFieldDraft((prev) => ({
                                                                ...prev,
                                                                relation: {
                                                                    ...(prev.relation || {}),
                                                                    display_field: fieldName,
                                                                },
                                                            }))}
                                                        />
                                                    );
                                                })()}
                                                <div
                                                    className="form-hint">选择关联模型中用于展示的字段，留空则自动回退。
                                                </div>
                                            </div>
                                            <div className="form-group" style={{flex: 1.5}}>
                                                <label>关系规则映射 <span style={{
                                                    fontSize: 11,
                                                    color: 'var(--text-3)',
                                                    fontWeight: 400
                                                }}>（可选）</span></label>
                                                {(() => {
                                                    const sourceFields = (form.fields || []).filter((f) => f.type !== 'relation' && !isSystemField(f) && f.name);
                                                    const targetModel = models.find((m) => m.id === fieldDraft.relation?.model_id || m.model_id === fieldDraft.relation?.model_id);
                                                    const targetFields = (targetModel?.fields || []).filter((f) => f.type !== 'relation' && !isSystemField(f));
                                                    const matchRules = fieldDraft.relation?.match_rules || [];
                                                    return (
                                                        <div style={{display: 'flex', flexDirection: 'column', gap: 6}}>
                                                            <div style={{
                                                                display: 'flex',
                                                                alignItems: 'center',
                                                                gap: 8,
                                                                marginBottom: 2
                                                            }}>
                                                                <span style={{
                                                                    fontSize: 12,
                                                                    color: 'var(--text-3)'
                                                                }}>匹配模式：</span>
                                                                <select
                                                                    value={fieldDraft.relation?.match_mode || 'and'}
                                                                    onChange={(e) => updateFieldDraft((prev) => ({
                                                                        ...prev,
                                                                        relation: {
                                                                            ...(prev.relation || {}),
                                                                            match_mode: e.target.value
                                                                        }
                                                                    }))}
                                                                    style={{
                                                                        fontSize: 12,
                                                                        padding: '2px 6px',
                                                                        borderRadius: 4,
                                                                        width: 130
                                                                    }}
                                                                >
                                                                    <option value="and">全部满足（AND）</option>
                                                                    <option value="or">任一满足（OR）</option>
                                                                </select>
                                                            </div>
                                                            {matchRules.map((rule, idx) => (
                                                                <div key={idx} style={{
                                                                    display: 'flex',
                                                                    alignItems: 'center',
                                                                    gap: 6
                                                                }}>
                                                                    <select
                                                                        value={rule.source_field || ''}
                                                                        onChange={(e) => {
                                                                            const next = [...matchRules];
                                                                            next[idx] = {
                                                                                ...next[idx],
                                                                                source_field: e.target.value
                                                                            };
                                                                            updateFieldDraft((prev) => ({
                                                                                ...prev,
                                                                                relation: {
                                                                                    ...(prev.relation || {}),
                                                                                    match_rules: next
                                                                                }
                                                                            }));
                                                                        }}
                                                                        style={{flex: 1, fontSize: 12}}
                                                                    >
                                                                        <option value="">本端字段</option>
                                                                        {sourceFields.map((f) => (
                                                                            <option key={f.name}
                                                                                    value={f.name}>{f.label || f.name}</option>
                                                                        ))}
                                                                    </select>
                                                                    <select
                                                                        value={rule.operator || 'eq'}
                                                                        onChange={(e) => {
                                                                            const next = [...matchRules];
                                                                            next[idx] = {
                                                                                ...next[idx],
                                                                                operator: e.target.value
                                                                            };
                                                                            updateFieldDraft((prev) => ({
                                                                                ...prev,
                                                                                relation: {
                                                                                    ...(prev.relation || {}),
                                                                                    match_rules: next
                                                                                }
                                                                            }));
                                                                        }}
                                                                        style={{
                                                                            fontSize: 12,
                                                                            padding: '2px 4px',
                                                                            borderRadius: 4,
                                                                            width: 76
                                                                        }}
                                                                    >
                                                                        <option value="eq">=</option>
                                                                        <option value="in">in</option>
                                                                        <option value="contains">包含</option>
                                                                        <option value="contained_by">被包含</option>
                                                                    </select>
                                                                    <select
                                                                        value={rule.target_field || ''}
                                                                        onChange={(e) => {
                                                                            const next = [...matchRules];
                                                                            next[idx] = {
                                                                                ...next[idx],
                                                                                target_field: e.target.value
                                                                            };
                                                                            updateFieldDraft((prev) => ({
                                                                                ...prev,
                                                                                relation: {
                                                                                    ...(prev.relation || {}),
                                                                                    match_rules: next
                                                                                }
                                                                            }));
                                                                        }}
                                                                        style={{flex: 1, fontSize: 12}}
                                                                    >
                                                                        <option value="">对端字段</option>
                                                                        {targetFields.map((f) => (
                                                                            <option key={f.name}
                                                                                    value={f.name}>{f.label || f.name}</option>
                                                                        ))}
                                                                    </select>
                                                                    <button
                                                                        type="button"
                                                                        onClick={() => {
                                                                            const next = matchRules.filter((_, i) => i !== idx);
                                                                            updateFieldDraft((prev) => ({
                                                                                ...prev,
                                                                                relation: {
                                                                                    ...(prev.relation || {}),
                                                                                    match_rules: next
                                                                                }
                                                                            }));
                                                                        }}
                                                                        style={{
                                                                            background: 'none',
                                                                            border: 'none',
                                                                            color: 'var(--text-3)',
                                                                            cursor: 'pointer',
                                                                            fontSize: 14,
                                                                            padding: '2px 4px'
                                                                        }}
                                                                        title="删除规则"
                                                                    >✕
                                                                    </button>
                                                                </div>
                                                            ))}
                                                            <button
                                                                type="button"
                                                                onClick={() => {
                                                                        const next = [...matchRules, {
                                                                            source_field: '',
                                                                            target_field: '',
                                                                            operator: 'eq'
                                                                        }];
                                                                    updateFieldDraft((prev) => ({
                                                                        ...prev,
                                                                        relation: {
                                                                            ...(prev.relation || {}),
                                                                            match_rules: next
                                                                        }
                                                                    }));
                                                                }}
                                                                style={{
                                                                    background: 'none',
                                                                    border: '1px dashed var(--border-2)',
                                                                    borderRadius: 6,
                                                                    padding: '4px 10px',
                                                                    color: 'var(--text-3)',
                                                                    cursor: 'pointer',
                                                                    fontSize: 12,
                                                                    textAlign: 'center'
                                                                }}
                                                            >+ 添加规则
                                                            </button>
                                                        </div>
                                                    );
                                                })()}
                                                <div
                                                    className="form-hint">配置本端字段与对端字段映射，系统自动匹配建立关联。
                                                </div>
                                            </div>
                                        </div>
                                    </div>
                                )}
                            </div>

                            <div className="modal-footer">
                                <button className="btn" onClick={closeFieldModal}>取消</button>
                                <button className="btn btn-default" onClick={saveFieldDraft}>
                                    <i className="bi bi-pencil-square"></i>
                                    保存字段
                                </button>
                            </div>
                        </div>
                    </div>
                )}

                <Modal
                    open={deleteAlert.open}
                    onClose={() => setDeleteAlert({open: false, message: ''})}
                    title="删除失败"
                    type="error"
                    footer={
                        <button className="btn btn-default"
                                onClick={() => setDeleteAlert({open: false, message: ''})}>
                            确定
                        </button>
                    }
                >
                    <p>{deleteAlert.message}</p>
                </Modal>

                <Modal
                    open={inheritModalOpen}
                    onClose={() => setInheritModalOpen(false)}
                    title="模型继承"
                    width={720}
                    icon={<i className="bi bi-diagram-3"/>}
                    footer={
                        <>
                            <button className="btn" onClick={() => setInheritModalOpen(false)}>取消</button>
                            <button className="btn btn-default" onClick={handleInheritConfirm}
                                    disabled={inheritSourceIds.length === 0 || inheritRows.length === 0 || inheritErrors.length > 0}>
                                <i className="bi bi-box-arrow-in-down"></i>
                                确认继承{inheritSourceIds.length > 0 ? `（${inheritCheckedCount}）` : ''}
                            </button>
                        </>
                    }
                >
                    <div className="model-inherit-modal">
                    <p style={{fontSize: 13, color: 'var(--text-2)', marginBottom: 12, lineHeight: 1.6}}>
                        可选择一个或多个模型继承字段定义，继承后可继续自由添加/修改自定义字段。
                        继承模型即继承其数据：多模型数据要按同一唯一键拼接（该字段同名、同类型，且各模型中的取值一致），
                        因此所有所选模型必须存在<span style={{color: '#ef4444', fontWeight: 600}}> 共同的唯一字段 </span>
                        作为继承键，继承键强制继承、不可取消；其余字段可自由选择。
                    </p>
                    <div style={{marginBottom: 12}}>
                        <label style={{display: 'block', fontSize: 13, color: 'var(--text-2)', marginBottom: 6}}>
                            继承来源模型 <span style={{fontSize: 12, color: 'var(--text-3)'}}>（可多选）</span>
                        </label>
                        {inheritSourceIds.length > 0 && (
                            <div style={{display: 'flex', flexWrap: 'wrap', gap: 6, marginBottom: 8}}>
                                {inheritModelInfos.map(({id, model}) => (
                                    <span key={id} style={{
                                        display: 'inline-flex', alignItems: 'center', gap: 6,
                                        padding: '3px 8px', borderRadius: 6, fontSize: 12,
                                        background: 'var(--surface-2)', border: '1px solid var(--border)'
                                    }}>
                                        {model?.name || id}
                                        <i className="bi bi-x-circle-fill"
                                           style={{cursor: 'pointer', color: 'var(--text-3)', fontSize: 12}}
                                           title="移除该来源模型"
                                           onClick={() => removeInheritSource(id)}/>
                                    </span>
                                ))}
                            </div>
                        )}
                        <SearchableSelect
                            value=""
                            options={inheritSourceOptions}
                            onChange={addInheritSource}
                            placeholder="点击添加要继承的模型..."
                            emptyLabel="点击添加要继承的模型..."
                            portal
                        />
                        {inheritCommonUniques.length > 0 && (
                            <div style={{marginTop: 8, fontSize: 12, color: 'var(--text-2)'}}>
                                <i className="bi bi-key-fill" style={{color: '#ef4444', marginRight: 4}}/>
                                继承键（各模型共同的唯一字段）：
                                {inheritCommonUniques.map((u) => (
                                    <span key={u.name}
                                          style={{marginLeft: 6, color: '#ef4444', fontWeight: 600}}>{u.name}</span>
                                ))}
                            </div>
                        )}
                    </div>
                    {inheritErrors.length > 0 && (
                        <div style={{
                            padding: '10px 12px', marginBottom: 12, borderRadius: 8, fontSize: 12.5, lineHeight: 1.7,
                            background: 'rgba(239, 68, 68, 0.08)', border: '1px solid rgba(239, 68, 68, 0.35)', color: '#ef4444'
                        }}>
                            <div style={{fontWeight: 600, marginBottom: 2}}>
                                <i className="bi bi-exclamation-triangle-fill" style={{marginRight: 4}}/>无法满足多模型数据拼接：
                            </div>
                            {inheritErrors.map((e, i) => <div key={i}>{i + 1}. {e}</div>)}
                        </div>
                    )}
                    {inheritHints.length > 0 && (
                        <div style={{
                            padding: '8px 12px', marginBottom: 12, borderRadius: 8, fontSize: 12, lineHeight: 1.7,
                            background: 'rgba(245, 158, 11, 0.08)', border: '1px solid rgba(245, 158, 11, 0.35)', color: '#b45309'
                        }}>
                            {inheritHints.map((h, i) => <div key={i}>· {h}</div>)}
                        </div>
                    )}
                    {inheritSourceIds.length === 0 && (
                        <div className="model-detail-empty"
                             style={{padding: '24px 0', textAlign: 'center', color: 'var(--text-3)', fontSize: 13}}>
                            请先添加要继承的模型。
                        </div>
                    )}
                    {inheritSourceIds.length > 0 && inheritRows.length === 0 && (
                        <div className="model-detail-empty"
                             style={{padding: '24px 0', textAlign: 'center', color: 'var(--text-3)', fontSize: 13}}>
                            所选模型暂无可继承的字段定义。
                        </div>
                    )}
                    {inheritSourceIds.length > 0 && inheritRows.length > 0 && (() => {
                        const currentFieldNames = new Set(form.fields.map((f) => String(f.name || '').trim()).filter(Boolean));
                        return (
                            <div>
                                <div style={{
                                    display: 'flex', alignItems: 'center', gap: 8,
                                    padding: '8px 0', borderTop: '1px solid var(--border)', borderBottom: '1px solid var(--border)'
                                }}>
                                    <span style={{fontSize: 13, fontWeight: 600}}>字段列表</span>
                                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                        已选 {inheritCheckedCount}/{inheritRows.length} 个
                                        {inheritCommonUniques.length > 0 && `（含继承键 ${inheritCommonUniques.length} 个必选）`}
                                    </span>
                                    <div style={{marginLeft: 'auto', display: 'flex', gap: 6}}>
                                        <button type="button" className="btn btn-sm btn-default"
                                                style={{fontSize: 12, padding: '2px 8px'}}
                                                onClick={() => setAllOptionalInheritFields(true)}>全选
                                        </button>
                                        <button type="button" className="btn btn-sm btn-default"
                                                style={{fontSize: 12, padding: '2px 8px'}}
                                                onClick={() => setAllOptionalInheritFields(false)}>仅继承键
                                        </button>
                                    </div>
                                </div>
                                <div style={{maxHeight: 360, overflowY: 'auto'}}>
                                    {inheritRows.map((row) => {
                                        const checked = row.isCommonUnique || inheritSelected.includes(row.name);
                                        const isDuplicate = currentFieldNames.has(row.name);
                                        const blocked = row.typeConflict && !row.isCommonUnique;
                                        return (
                                            <label key={row.name} style={{
                                                display: 'flex', alignItems: 'center', gap: 8,
                                                padding: '8px 4px', borderBottom: '1px solid var(--border)',
                                                cursor: row.isCommonUnique ? 'not-allowed' : 'pointer', fontSize: 13,
                                                background: blocked && checked ? 'rgba(239, 68, 68, 0.06)' : undefined
                                            }}>
                                                <input
                                                    type="checkbox"
                                                    checked={checked}
                                                    disabled={row.isCommonUnique}
                                                    onChange={(e) => toggleInheritField(row.name, e.target.checked)}
                                                />
                                                <span style={{fontWeight: 600}}>{row.defs[0]?.label || row.name}</span>
                                                <span style={{color: 'var(--text-3)', fontSize: 12}}>{row.name}</span>
                                                <span style={{color: 'var(--text-3)', fontSize: 12}}>
                                                    {getTypeLabel(row.defs[0]?.type, row.defs[0])}
                                                </span>
                                                {row.sources.length > 1 && (
                                                    <span style={{
                                                        fontSize: 11, color: '#6366f1', whiteSpace: 'nowrap'
                                                    }} title={`来自模型：${row.sources.join('、')}，继承后合并为同一字段`}>
                                                        <i className="bi bi-collection" style={{marginRight: 2}}/>
                                                        共享×{row.sources.length}
                                                    </span>
                                                )}
                                                <div style={{marginLeft: 'auto', display: 'flex', gap: 4, alignItems: 'center'}}>
                                                    {isDuplicate && (
                                                        <span style={{fontSize: 11, color: '#f59e0b'}} title="与当前模型已有字段重名，继承时将跳过">重名·跳过</span>
                                                    )}
                                                    {blocked && (
                                                        <span style={{fontSize: 11, color: '#ef4444'}} title="同名字段在不同来源模型中类型不一致，无法合并为一列，请取消勾选或调整源模型">类型冲突</span>
                                                    )}
                                                    {row.requiredCount > 0 && (
                                                        <span className="model-field-flag-tag"
                                                              title={row.requiredCount === row.defs.length ? '必填' : `仅 ${row.requiredCount}/${row.defs.length} 个来源模型必填，继承后为选填`}>
                                                            必填
                                                        </span>
                                                    )}
                                                    {row.isCommonUnique && (
                                                        <span className="model-field-flag-tag tag-unique"
                                                              title="各来源模型共同的唯一字段，多模型数据按此字段（取值）拼接，必须继承">继承键 · 必继承</span>
                                                    )}
                                                    {row.uniqueNotCommon && (
                                                        <span className="model-field-flag-tag"
                                                              title="仅部分模型中为唯一字段，继承后自动降级为普通字段">唯一（非共有）· 降级</span>
                                                    )}
                                                </div>
                                            </label>
                                        );
                                    })}
                                </div>
                            </div>
                        );
                    })()}
                    </div>
                </Modal>

                <Modal
                    open={copyModalOpen}
                    onClose={() => setCopyModalOpen(false)}
                    title="复制模型"
                    width={700}
                    footer={
                        <>
                            <button className="btn" onClick={() => setCopyModalOpen(false)}
                                    disabled={copySubmitting}>取消
                            </button>
                            <button className="btn btn-default" onClick={handleCopySubmit} disabled={copySubmitting}>
                                <i className="bi bi-clipboard-plus"></i>
                                {copySubmitting ? '复制中...' : '确认复制'}
                            </button>
                        </>
                    }
                >
                    <p style={{fontSize: 13, color: 'var(--text-2)', marginBottom: 16}}>
                        将复制模型「{selectedModel?.name || ''}」的所有字段定义，请填写新模型的基础信息。
                    </p>
                    <div style={{display: 'flex', alignItems: 'center', gap: 12, marginBottom: 12}}>
                        <label style={{minWidth: 90, textAlign: 'right', whiteSpace: 'nowrap', fontSize: 13}}>模型
                            ID <span style={{color: '#ef4444'}}>*</span></label>
                        <input
                            style={{
                                flex: 1,
                                padding: '8px 10px',
                                border: '1px solid var(--border-2)',
                                borderRadius: 6,
                                background: 'var(--surface)',
                                color: 'var(--text)',
                                fontSize: 13,
                                fontFamily: 'inherit'
                            }}
                            value={copyForm.model_id}
                            onChange={(e) => setCopyForm((prev) => ({...prev, model_id: e.target.value}))}
                            placeholder="例如：customer_copy"
                        />
                    </div>
                    <div className="form-hint"
                         style={{marginLeft: 102, marginBottom: 12}}>仅支持字母、数字、下划线，且不能以数字开头。
                    </div>
                    <div style={{display: 'flex', alignItems: 'center', gap: 12, marginBottom: 12}}>
                        <label style={{
                            minWidth: 90,
                            textAlign: 'right',
                            whiteSpace: 'nowrap',
                            fontSize: 13
                        }}>模型名称 <span style={{color: '#ef4444'}}>*</span></label>
                        <input
                            style={{
                                flex: 1,
                                padding: '8px 10px',
                                border: '1px solid var(--border-2)',
                                borderRadius: 6,
                                background: 'var(--surface)',
                                color: 'var(--text)',
                                fontSize: 13,
                                fontFamily: 'inherit'
                            }}
                            value={copyForm.name}
                            onChange={(e) => setCopyForm((prev) => ({...prev, name: e.target.value}))}
                            placeholder="例如：客户副本"
                        />
                    </div>
                    <div style={{display: 'flex', alignItems: 'center', gap: 12, marginBottom: 12}}
                         ref={copyCategoryL1WrapRef}>
                        <label style={{
                            minWidth: 90,
                            textAlign: 'right',
                            whiteSpace: 'nowrap',
                            fontSize: 13
                        }}>一级分类 <span style={{color: '#ef4444'}}>*</span></label>
                        <div style={{flex: 1}}>
                            <div className="category-input-wrap">
                                <input
                                    style={{
                                        width: '100%',
                                        boxSizing: 'border-box',
                                        padding: '8px 10px',
                                        border: '1px solid var(--border-2)',
                                        borderRadius: 6,
                                        background: 'var(--surface)',
                                        color: 'var(--text)',
                                        fontSize: 13,
                                        fontFamily: 'inherit'
                                    }}
                                    value={copyForm.category_l1}
                                    onChange={(e) => setCopyForm((prev) => ({...prev, category_l1: e.target.value}))}
                                    onFocus={() => setCopyCategoryL1DropdownOpen(true)}
                                    placeholder="例如：基础设施"
                                />
                                {copyCategoryL1DropdownOpen && (
                                    <div className="category-input-dropdown">
                                        {[...new Set(models.map((m) => m.category_l1).filter(Boolean))].length === 0 ? (
                                            <div className="category-input-option"
                                                 style={{color: 'var(--text-3)', cursor: 'default'}}>暂无分类</div>
                                        ) : (
                                            [...new Set(models.map((m) => m.category_l1).filter(Boolean))].map((cat) => (
                                                <div
                                                    key={cat}
                                                    className="category-input-option"
                                                    onClick={() => {
                                                        setCopyForm((prev) => ({...prev, category_l1: cat}));
                                                        setCopyCategoryL1DropdownOpen(false);
                                                    }}
                                                >
                                                    {cat}
                                                </div>
                                            ))
                                        )}
                                    </div>
                                )}
                            </div>
                        </div>
                    </div>
                    <div style={{display: 'flex', alignItems: 'center', gap: 12, marginBottom: 12}}
                         ref={copyCategoryWrapRef}>
                        <label style={{
                            minWidth: 90,
                            textAlign: 'right',
                            whiteSpace: 'nowrap',
                            fontSize: 13
                        }}>二级分类</label>
                        <div style={{flex: 1}}>
                            <div className="category-input-wrap">
                                <input
                                    style={{
                                        width: '100%',
                                        boxSizing: 'border-box',
                                        padding: '8px 10px',
                                        border: '1px solid var(--border-2)',
                                        borderRadius: 6,
                                        background: 'var(--surface)',
                                        color: 'var(--text)',
                                        fontSize: 13,
                                        fontFamily: 'inherit'
                                    }}
                                    value={copyForm.category}
                                    onChange={(e) => setCopyForm((prev) => ({...prev, category: e.target.value}))}
                                    onFocus={() => setCopyCategoryDropdownOpen(true)}
                                    placeholder="例如：网络设备"
                                />
                                {copyCategoryDropdownOpen && (
                                    <div className="category-input-dropdown">
                                        {[...new Set(models.map((m) => m.category).filter(Boolean))].length === 0 ? (
                                            <div className="category-input-option"
                                                 style={{color: 'var(--text-3)', cursor: 'default'}}>暂无分类</div>
                                        ) : (
                                            [...new Set(models.map((m) => m.category).filter(Boolean))].map((cat) => (
                                                <div
                                                    key={cat}
                                                    className="category-input-option"
                                                    onClick={() => {
                                                        setCopyForm((prev) => ({...prev, category: cat}));
                                                        setCopyCategoryDropdownOpen(false);
                                                    }}
                                                >
                                                    {cat}
                                                </div>
                                            ))
                                        )}
                                    </div>
                                )}
                            </div>
                        </div>
                    </div>
                    <div style={{display: 'flex', alignItems: 'center', gap: 12, marginBottom: 12}}
                         ref={copyCategoryL3WrapRef}>
                        <label style={{
                            minWidth: 90,
                            textAlign: 'right',
                            whiteSpace: 'nowrap',
                            fontSize: 13
                        }}>三级分类</label>
                        <div style={{flex: 1}}>
                            <div className="category-input-wrap">
                                <input
                                    style={{
                                        width: '100%',
                                        boxSizing: 'border-box',
                                        padding: '8px 10px',
                                        border: '1px solid var(--border-2)',
                                        borderRadius: 6,
                                        background: 'var(--surface)',
                                        color: 'var(--text)',
                                        fontSize: 13,
                                        fontFamily: 'inherit'
                                    }}
                                    value={copyForm.category_l3}
                                    onChange={(e) => setCopyForm((prev) => ({...prev, category_l3: e.target.value}))}
                                    onFocus={() => setCopyCategoryL3DropdownOpen(true)}
                                    placeholder="例如：主机资产"
                                />
                                {copyCategoryL3DropdownOpen && (
                                    <div className="category-input-dropdown">
                                        {[...new Set(models.map((m) => m.category_l3).filter(Boolean))].length === 0 ? (
                                            <div className="category-input-option"
                                                 style={{color: 'var(--text-3)', cursor: 'default'}}>暂无分类</div>
                                        ) : (
                                            [...new Set(models.map((m) => m.category_l3).filter(Boolean))].map((cat) => (
                                                <div
                                                    key={cat}
                                                    className="category-input-option"
                                                    onClick={() => {
                                                        setCopyForm((prev) => ({...prev, category_l3: cat}));
                                                        setCopyCategoryL3DropdownOpen(false);
                                                    }}
                                                >
                                                    {cat}
                                                </div>
                                            ))
                                        )}
                                    </div>
                                )}
                            </div>
                        </div>
                    </div>
                    <div style={{display: 'flex', gap: 12, marginBottom: 12}}>
                        <label style={{
                            minWidth: 90,
                            textAlign: 'right',
                            whiteSpace: 'nowrap',
                            marginTop: 6,
                            fontSize: 13
                        }}>描述</label>
                        <textarea
                            style={{
                                flex: 1,
                                padding: '8px 10px',
                                border: '1px solid var(--border-2)',
                                borderRadius: 6,
                                background: 'var(--surface)',
                                color: 'var(--text)',
                                fontSize: 13,
                                fontFamily: 'inherit',
                                resize: 'vertical',
                                minHeight: 60
                            }}
                            value={copyForm.description}
                            onChange={(e) => setCopyForm((prev) => ({...prev, description: e.target.value}))}
                            placeholder="模型用途说明"
                            rows={3}
                        />
                    </div>
                    <div style={{display: 'flex', alignItems: 'center', gap: 12}}>
                        <label style={{minWidth: 90, textAlign: 'right'}}></label>
                        <label className="toggle-switch">
                            <input
                                type="checkbox"
                                checked={copyForm.approval_enabled}
                                onChange={(e) => setCopyForm((prev) => ({
                                    ...prev,
                                    approval_enabled: e.target.checked,
                                    approver_ids: e.target.checked ? prev.approver_ids : []
                                }))}
                            />
                            <span className="toggle-track"></span>
                            <span className="toggle-label">开启入库审批</span>
                        </label>
                    </div>
                    <div className="form-hint"
                         style={{marginLeft: 102, fontSize: 12}}>开启后，数据入库需要审批人审核通过方可入库。
                    </div>
                    <div style={{display: 'flex', alignItems: 'center', gap: 12, marginTop: 12}}>
                        <label style={{minWidth: 90, textAlign: 'right'}}></label>
                        <label className="toggle-switch">
                            <input
                                type="checkbox"
                                checked={copyForm.is_hidden}
                                onChange={(e) => setCopyForm((prev) => ({
                                    ...prev,
                                    is_hidden: e.target.checked
                                }))}
                            />
                            <span className="toggle-track"></span>
                            <span className="toggle-label">隐藏模型</span>
                        </label>
                    </div>
                    <div className="form-hint"
                         style={{marginLeft: 102, fontSize: 12}}>开启后，该模型不在模型配置和模型数据的模型列表中显示。
                    </div>
                    {copyForm.approval_enabled && (
                        <div style={{marginTop: 12, marginLeft: 102}} ref={approverWrapRef}
                             className="category-input-wrap">
                            <label style={{
                                fontSize: 12,
                                color: 'var(--text-3)',
                                marginBottom: 4,
                                display: 'block'
                            }}>审批人（可多选）</label>
                            <input
                                ref={copyApproverInputRef}
                                value={copyForm.approver_ids.length > 0 ? `已选择 ${copyForm.approver_ids.length} 人` : ''}
                                onFocus={() => {
                                    if (copyApproverInputRef.current) {
                                        const rect = copyApproverInputRef.current.getBoundingClientRect();
                                        setCopyApproverDropdownPos({
                                            top: rect.bottom + 4,
                                            left: rect.left,
                                            width: rect.width
                                        });
                                    }
                                    setApproverDropdownOpen(true);
                                }}
                                placeholder="点击选择审批人"
                                readOnly
                                style={{
                                    cursor: 'pointer',
                                    background: 'var(--surface-2)',
                                    padding: '8px 10px',
                                    border: '1px solid var(--border-2)',
                                    borderRadius: 6,
                                    color: 'var(--text)',
                                    fontSize: 13,
                                    fontFamily: 'inherit',
                                    width: '100%'
                                }}
                            />
                            {copyForm.approver_ids.length > 0 && (
                                <div style={{display: 'flex', flexWrap: 'wrap', gap: 4, marginTop: 4}}>
                                    {copyForm.approver_ids.map(uid => {
                                        const u = usersList.find(x => x.id === uid);
                                        return u ? (
                                            <span key={uid} style={{
                                                display: 'inline-flex',
                                                alignItems: 'center',
                                                gap: 4,
                                                padding: '2px 8px',
                                                borderRadius: 4,
                                                background: 'var(--accent-bg, #e8f0fe)',
                                                fontSize: 12
                                            }}>
                                                {u.username}
                                                <span style={{cursor: 'pointer', fontWeight: 700}}
                                                      onClick={() => setCopyForm(prev => ({
                                                          ...prev,
                                                          approver_ids: prev.approver_ids.filter(x => x !== uid)
                                                      }))}>×</span>
                                            </span>
                                        ) : null;
                                    })}
                                </div>
                            )}
                            {approverDropdownOpen && (
                                <div onMouseDown={(e) => e.stopPropagation()} style={{
                                    position: 'fixed',
                                    top: copyApproverDropdownPos.top,
                                    left: copyApproverDropdownPos.left,
                                    width: copyApproverDropdownPos.width,
                                    zIndex: 9999,
                                    maxHeight: 200,
                                    overflowY: 'auto',
                                    background: 'var(--surface)',
                                    border: '1px solid var(--border-2)',
                                    borderRadius: 8,
                                    boxShadow: '0 8px 24px rgba(0, 0, 0, 0.3)'
                                }}>
                                    {usersList.length === 0 ? (
                                        <div style={{
                                            padding: '8px 12px',
                                            fontSize: 14,
                                            color: 'var(--text-3)',
                                            cursor: 'default'
                                        }}>暂无用户</div>
                                    ) : (
                                        usersList.map(u => (
                                            <div key={u.id}
                                                 onClick={() => {
                                                     setCopyForm(prev => ({
                                                         ...prev,
                                                         approver_ids: prev.approver_ids.includes(u.id)
                                                             ? prev.approver_ids.filter(x => x !== u.id)
                                                             : [...prev.approver_ids, u.id]
                                                     }));
                                                 }}
                                                 style={{
                                                     display: 'flex',
                                                     alignItems: 'center',
                                                     padding: '8px 12px',
                                                     fontSize: 13,
                                                     color: 'var(--text)',
                                                     cursor: 'pointer',
                                                     transition: 'background 0.15s ease'
                                                 }}
                                                 onMouseEnter={(e) => e.currentTarget.style.background = 'var(--accent-bg)'}
                                                 onMouseLeave={(e) => e.currentTarget.style.background = 'transparent'}>
                                                <input type="checkbox" checked={copyForm.approver_ids.includes(u.id)}
                                                       readOnly style={{
                                                    margin: 0,
                                                    padding: 0,
                                                    flexShrink: 0,
                                                    width: 14,
                                                    height: 14
                                                }}/>
                                                <span style={{marginLeft: 4}}>{u.username}</span>
                                            </div>
                                        ))
                                    )}
                                </div>
                            )}
                        </div>
                    )}
                    <div style={{display: 'flex', alignItems: 'center', gap: 12, marginTop: 12}}>
                        <label style={{minWidth: 90, textAlign: 'right'}}></label>
                        <label className="toggle-switch">
                            <input
                                type="checkbox"
                                checked={copyForm.auto_match_enabled}
                                onChange={(e) => setCopyForm((prev) => ({
                                    ...prev,
                                    auto_match_enabled: e.target.checked
                                }))}
                            />
                            <span className="toggle-track"></span>
                            <span className="toggle-label">自动匹配关联</span>
                        </label>
                    </div>
                    <div className="form-hint"
                         style={{marginLeft: 102, fontSize: 12}}>开启后，系统周期性执行该模型配置的关联关系，自动为符合匹配规则的数据建立关联。
                    </div>
                    {copyForm.auto_match_enabled && (
                        <div style={{marginTop: 10, marginLeft: 102, maxWidth: 420}}>
                            <label style={{
                                fontSize: 12,
                                color: 'var(--text-3)',
                                marginBottom: 4,
                                display: 'block'
                            }}>Cron 表达式（留空则不自动调度）</label>
                            <input
                                value={copyForm.auto_match_cron}
                                onChange={(e) => setCopyForm((prev) => ({...prev, auto_match_cron: e.target.value}))}
                                placeholder="0 */2 * * *"
                                style={{
                                    width: '100%',
                                    padding: '8px 10px',
                                    border: '1px solid var(--border-2)',
                                    borderRadius: 6,
                                    background: 'var(--surface-2)',
                                    color: 'var(--text)',
                                    fontSize: 13,
                                    fontFamily: 'inherit'
                                }}
                            />
                            <div className="form-hint" style={{
                                marginTop: 4,
                                fontSize: 12
                            }}>默认 <code>0 */2 * * *</code>，即每 2 小时执行一次；格式为「分 时 日 月 星期」。</div>
                        </div>
                    )}
                    {(() => {
                        // 可告警字段口径与新建模型弹窗一致：排除系统/内置/必填字段
                        const availableFields = ((selectedModel && selectedModel.fields) || []).filter(f => {
                            if (!String(f.name || '').trim()) return false;
                            if (isSystemField(f)) return false;
                            if (f.is_builtin) return false;
                            if (['id', 'model_id', 'created_at', 'updated_at', 'created_by', 'updated_by'].includes(f.name)) return false;
                            if (f.required || f.validation?.required) return false;
                            return true;
                        });
                        const chipStyle = (checked) => ({
                            display: 'inline-flex',
                            alignItems: 'center',
                            gap: 4,
                            padding: '2px 8px',
                            borderRadius: 4,
                            fontSize: 12,
                            cursor: 'pointer',
                            border: '1px solid ' + (checked ? 'var(--accent)' : 'var(--border)'),
                            background: checked ? 'var(--accent-bg, #e8f0fe)' : 'var(--surface-2)',
                            color: checked ? 'var(--accent)' : 'var(--text-2)'
                        });
                        return (
                            <>
                                <div style={{display: 'flex', alignItems: 'center', gap: 12, marginTop: 12}}>
                                    <label style={{minWidth: 90, textAlign: 'right'}}></label>
                                    <label className="toggle-switch"
                                           title={availableFields.length === 0 && !copyForm.null_alert ? '源模型暂无可告警字段（非必填/非系统字段）' : undefined}>
                                        <input
                                            type="checkbox"
                                            checked={copyForm.null_alert}
                                            disabled={availableFields.length === 0 && !copyForm.null_alert}
                                            onChange={(e) => setCopyForm((prev) => ({
                                                ...prev,
                                                null_alert: e.target.checked,
                                                notify_config_ids: e.target.checked ? prev.notify_config_ids : [],
                                                null_alert_fields: e.target.checked ? prev.null_alert_fields : []
                                            }))}
                                        />
                                        <span className="toggle-track"></span>
                                        <span className="toggle-label">空值告警</span>
                                    </label>
                                </div>
                                <div className="form-hint"
                                     style={{marginLeft: 102, fontSize: 12}}>开启后，模型数据录入或巡检时，若所选监控字段未填写内容将发送告警通知。
                                </div>
                                {copyForm.null_alert && (
                                    <div style={{
                                        marginTop: 10,
                                        marginLeft: 102,
                                        display: 'flex',
                                        flexDirection: 'column',
                                        gap: 10
                                    }}>
                                        <div>
                                            <label style={{
                                                fontSize: 12,
                                                color: 'var(--text-3)',
                                                marginBottom: 4,
                                                display: 'block'
                                            }}>告警字段（必选）</label>
                                            <div style={{
                                                maxHeight: 120,
                                                overflowY: 'auto',
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 6,
                                                padding: '6px 8px',
                                                display: 'flex',
                                                flexWrap: 'wrap',
                                                gap: 6
                                            }}>
                                                {availableFields.length === 0 ? (
                                                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>暂无可告警字段</span>
                                                ) : availableFields.map(f => {
                                                    const checked = (copyForm.null_alert_fields || []).includes(f.name);
                                                    return (
                                                        <span key={f.name} style={chipStyle(checked)}
                                                              onClick={() => setCopyForm(prev => {
                                                                  const cur = Array.isArray(prev.null_alert_fields) ? prev.null_alert_fields : [];
                                                                  return {
                                                                      ...prev,
                                                                      null_alert_fields: cur.includes(f.name) ? cur.filter(x => x !== f.name) : [...cur, f.name]
                                                                  };
                                                              })}>
                                                            {f.label || f.name}
                                                        </span>
                                                    );
                                                })}
                                            </div>
                                        </div>
                                        <div>
                                            <label style={{
                                                fontSize: 12,
                                                color: 'var(--text-3)',
                                                marginBottom: 4,
                                                display: 'block'
                                            }}>通知方式（必选）</label>
                                            <div style={{
                                                maxHeight: 120,
                                                overflowY: 'auto',
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 6,
                                                padding: '6px 8px',
                                                display: 'flex',
                                                flexWrap: 'wrap',
                                                gap: 6
                                            }}>
                                                {(flattenedNotificationChannels || []).length === 0 ? (
                                                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>暂无通知配置</span>
                                                ) : flattenedNotificationChannels.map(c => {
                                                    const checked = (copyForm.notify_config_ids || []).some(id => String(id) === String(c.id));
                                                    return (
                                                        <span key={c.id} style={chipStyle(checked)}
                                                              onClick={() => setCopyForm(prev => {
                                                                  const cur = Array.isArray(prev.notify_config_ids) ? prev.notify_config_ids : [];
                                                                  return {
                                                                      ...prev,
                                                                      notify_config_ids: cur.some(id => String(id) === String(c.id))
                                                                          ? cur.filter(id => String(id) !== String(c.id))
                                                                          : [...cur, c.id]
                                                                  };
                                                              })}>
                                                            <NotifyTypeIcon type={c.type || c.config_type || 'webhook'} size={12}/>
                                                            {c.name || c.config_name}
                                                        </span>
                                                    );
                                                })}
                                            </div>
                                        </div>
                                        <div>
                                            <label style={{
                                                fontSize: 12,
                                                color: 'var(--text-3)',
                                                marginBottom: 4,
                                                display: 'block'
                                            }}>告警模式</label>
                                            <div style={{display: 'flex', gap: 16, alignItems: 'center', flexWrap: 'wrap'}}>
                                                <label style={{
                                                    display: 'inline-flex',
                                                    alignItems: 'center',
                                                    gap: 6,
                                                    fontSize: 13,
                                                    cursor: 'pointer',
                                                    color: 'var(--text)',
                                                    margin: 0,
                                                    textTransform: 'none',
                                                    letterSpacing: 'normal',
                                                    fontWeight: 'normal'
                                                }}>
                                                    <input type="radio" name="copy_null_alert_mode" value="repeat"
                                                           checked={copyForm.null_alert_mode !== 'single'}
                                                           onChange={() => setCopyForm(prev => ({...prev, null_alert_mode: 'repeat'}))}
                                                           style={{width: 'auto', margin: 0, flexShrink: 0, cursor: 'pointer'}}/>
                                                    <span>重复告警</span>
                                                </label>
                                                <label style={{
                                                    display: 'inline-flex',
                                                    alignItems: 'center',
                                                    gap: 6,
                                                    fontSize: 13,
                                                    cursor: 'pointer',
                                                    color: 'var(--text)',
                                                    margin: 0,
                                                    textTransform: 'none',
                                                    letterSpacing: 'normal',
                                                    fontWeight: 'normal'
                                                }}>
                                                    <input type="radio" name="copy_null_alert_mode" value="single"
                                                           checked={copyForm.null_alert_mode === 'single'}
                                                           onChange={() => setCopyForm(prev => ({...prev, null_alert_mode: 'single'}))}
                                                           style={{width: 'auto', margin: 0, flexShrink: 0, cursor: 'pointer'}}/>
                                                    <span>单次告警</span>
                                                </label>
                                                {copyForm.null_alert_mode !== 'single' && (
                                                    <span style={{
                                                        display: 'inline-flex',
                                                        alignItems: 'center',
                                                        gap: 6,
                                                        fontSize: 13,
                                                        color: 'var(--text-2)'
                                                    }}>
                                                        每隔
                                                        <input type="number" min="1" step="1"
                                                               value={copyForm.null_alert_interval_hours || ''}
                                                               placeholder="24"
                                                               onChange={e => {
                                                                   const val = parseInt(e.target.value, 10);
                                                                   setCopyForm(prev => ({
                                                                       ...prev,
                                                                       null_alert_interval_hours: isNaN(val) || val < 1 ? '' : val
                                                                   }));
                                                               }}
                                                               style={{
                                                                   width: 70,
                                                                   padding: '4px 8px',
                                                                   borderRadius: 6,
                                                                   border: '1px solid var(--border)',
                                                                   background: 'var(--surface-2)',
                                                                   color: 'var(--text)',
                                                                   fontSize: 13
                                                               }}/>
                                                        小时提醒一次
                                                    </span>
                                                )}
                                            </div>
                                        </div>
                                    </div>
                                )}
                            </>
                        );
                    })()}
                    <div style={{display: 'flex', alignItems: 'center', gap: 12, marginTop: 12}}>
                        <label style={{minWidth: 90, textAlign: 'right'}}></label>
                        <label className="toggle-switch">
                            <input
                                type="checkbox"
                                checked={copyForm.validity_enabled}
                                onChange={(e) => setCopyForm((prev) => ({
                                    ...prev,
                                    validity_enabled: e.target.checked
                                }))}
                            />
                            <span className="toggle-track"></span>
                            <span className="toggle-label">时效配置</span>
                        </label>
                    </div>
                    <div className="form-hint"
                         style={{marginLeft: 102, fontSize: 12}}>开启后，副本模型将生成默认数据有效性规则（校验字段 updated_at），如需修改请前往「时效管理」页面。
                    </div>
                    {copyForm.validity_enabled && (
                        <div style={{
                            marginTop: 10,
                            marginLeft: 102,
                            padding: 12,
                            border: '1px solid var(--border)',
                            borderRadius: 8,
                            background: 'var(--bg-2)',
                            display: 'flex',
                            flexDirection: 'column',
                            gap: 8,
                            fontSize: 13,
                            color: 'var(--text-2)'
                        }}>
                            <div style={{fontSize: 12, color: 'var(--text-3)', display: 'flex', alignItems: 'center', gap: 6}}>
                                <i className="bi bi-lock-fill"/>
                                规则由系统默认生成，如需修改请前往「时效管理」页面
                            </div>
                            <div>规则名称：{copyForm.name.trim() ? `${copyForm.name.trim()}数据有效性规则` : '模型名称数据有效性规则'}</div>
                            <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                <i className="bi bi-lock" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                校验字段：更新时间 (updated_at) — 系统固定字段
                            </div>
                            <div style={{fontSize: 12, color: 'var(--text-3)', display: 'flex', gap: 14, flexWrap: 'wrap'}}>
                                <span>超过 {copyForm.validity_days || 0} 天 {copyForm.validity_hours || 0} 小时 {copyForm.validity_minutes || 0} 分钟未更新视为无效</span>
                                <span>检查频率：{copyForm.validity_cron || '—'}</span>
                                <span>分片：{copyForm.validity_shard_id || '0'}</span>
                            </div>
                        </div>
                    )}
                </Modal>

                {importModalOpen && (
                    <Modal open={importModalOpen} onClose={() => resetImportState()} title="导入模型" width={860}>
                        <div style={{display: 'flex', gap: 8, marginBottom: 16, borderBottom: '1px solid var(--border-2)', padding: '4px 0'}}>
                            <button className="btn" onClick={() => { setImportTab('single'); setImportBatchItems(null); setImportData(null); setImportFileName(''); setImportError(''); }}
                                    style={importTab === 'single' ? {color: 'var(--text)', boxShadow: 'inset 0 -2px 0 #1d4ed8'} : {}}>
                                <i className="bi bi-file-earmark-code"/> 单模型导入
                            </button>
                            <button className="btn" onClick={() => { setImportTab('multi'); setImportData(null); setImportBatchItems(null); setImportError(''); }}
                                    style={importTab === 'multi' ? {color: 'var(--text)', boxShadow: 'inset 0 -2px 0 #1d4ed8'} : {}}>
                                <i className="bi bi-collection"/> 多模型导入
                            </button>
                        </div>
                        <div style={{padding: '0 0 16px'}}>
                            {!importData && !importBatchItems ? (
                                <div
                                    onDragOver={(e) => {
                                        e.preventDefault();
                                        e.stopPropagation();
                                        setImportDragging(true);
                                    }}
                                    onDragLeave={(e) => {
                                        e.preventDefault();
                                        e.stopPropagation();
                                        setImportDragging(false);
                                    }}
                                    onDrop={(e) => {
                                        e.preventDefault();
                                        e.stopPropagation();
                                        setImportDragging(false);
                                        handleImportFiles(e.dataTransfer.files);
                                    }}
                                    onClick={() => {
                                        const input = document.createElement('input');
                                        input.type = 'file';
                                        input.multiple = importTab === 'multi';
                                        input.accept = '.json,application/json';
                                        input.onchange = (e) => {
                                            handleImportFiles(e.target.files);
                                        };
                                        input.click();
                                    }}
                                    style={{
                                        border: `2px dashed ${importDragging ? 'var(--accent)' : 'var(--border-2)'}`,
                                        borderRadius: 8,
                                        padding: '40px 20px',
                                        textAlign: 'center',
                                        cursor: 'pointer',
                                        background: importDragging ? 'var(--accent-bg)' : 'var(--surface-2)',
                                        transition: 'all 0.2s ease',
                                    }}
                                >
                                    <i className="bi bi-cloud-arrow-up" style={{
                                        fontSize: 36,
                                        color: 'var(--text-3)',
                                        display: 'block',
                                        marginBottom: 12
                                    }}></i>
                                    <div style={{fontSize: 14, color: 'var(--text-2)', marginBottom: 4}}>
                                        {importTab === 'single' ? '点击或拖入单个 JSON 模型文件' : '点击或拖入多个 JSON 模型文件'}
                                    </div>
                                    <div style={{fontSize: 12, color: 'var(--text-3)'}}>
                                        {importTab === 'single'
                                            ? '支持 .json 格式的模型配置文件；导入前可核对并修改模型信息，关联模型不存在时保留软引用。'
                                            : '支持同时选择多个模型 JSON 文件；自动解析模型间关联并按依赖排序导入，循环依赖两阶段回填，关联模型缺失不阻断（软引用兜底）。'}
                                    </div>

                                </div>
                            ) : importBatchItems ? (
                                <div>
                                    <div style={{
                                        marginBottom: 12,
                                        padding: '8px 12px',
                                        background: 'var(--accent-bg)',
                                        border: '1px solid var(--border-2)',
                                        borderRadius: 6,
                                        fontSize: 12,
                                        color: 'var(--text-2)',
                                        lineHeight: 1.6
                                    }}>
                                        共 {importBatchItems.length} 个模型：按关联依赖自动排序创建；循环依赖两阶段处理（先创建、建完后回填关联字段）；模型已存在时自动覆盖更新；关联模型缺失不阻断导入（保留软引用，目标模型导入后自动生效）。
                                    </div>
                                    {importError && (
                                        <div style={{
                                            marginBottom: 12,
                                            padding: '8px 12px',
                                            background: 'rgba(239, 68, 68, 0.1)',
                                            border: '1px solid rgba(239, 68, 68, 0.3)',
                                            borderRadius: 6,
                                            color: '#ef4444',
                                            fontSize: 13
                                        }}>
                                            {importError}
                                        </div>
                                    )}
                                    <div style={{
                                        display: 'flex',
                                        flexDirection: 'column',
                                        gap: 8,
                                        maxHeight: 380,
                                        overflowY: 'auto'
                                    }}>
                                        {importBatchItems.map((it) => {
                                            const st = IMPORT_BATCH_STATUS[it.status] || IMPORT_BATCH_STATUS.pending;
                                            return (
                                                <div key={it.key} style={{
                                                    border: '1px solid var(--border-2)',
                                                    borderRadius: 6,
                                                    padding: '8px 12px',
                                                    background: 'var(--surface-2)'
                                                }}>
                                                    <div style={{display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap'}}>
                                                        <span style={{
                                                            fontSize: 13,
                                                            fontWeight: 600,
                                                            color: 'var(--text)'
                                                        }}>{it.payload.name || '—'}</span>
                                                        <span style={{
                                                            fontSize: 12,
                                                            fontFamily: 'monospace',
                                                            color: 'var(--text-3)'
                                                        }}>{it.payload.model_id || ''}</span>
                                                        {it.mode === 'update' && (
                                                            <span style={{
                                                                fontSize: 11,
                                                                padding: '1px 6px',
                                                                borderRadius: 4,
                                                                background: 'rgba(59,130,246,0.15)',
                                                                color: '#3b82f6'
                                                            }}>已存在，将覆盖更新</span>
                                                        )}
                                                        <span style={{
                                                            marginLeft: 'auto',
                                                            fontSize: 12,
                                                            fontWeight: 600,
                                                            color: st.color,
                                                            whiteSpace: 'nowrap'
                                                        }}>{st.label}</span>
                                                    </div>
                                                    <div style={{
                                                        marginTop: 4,
                                                        fontSize: 12,
                                                        color: 'var(--text-3)',
                                                        wordBreak: 'break-all'
                                                    }}>
                                                        {it.fileName} · {it.fields.length} 个字段
                                                        {it.inverseCount > 0 ? ` · 已剔除 ${it.inverseCount} 个反向托管字段` : ''}
                                                        {it.deferredFields.length > 0 ? ` · 延期字段：${it.deferredFields.map(f => f.label || f.name).join('、')}` : ''}
                                                    </div>
                                                    {it.warnMissing?.length > 0 && (
                                                        <div style={{
                                                            marginTop: 4,
                                                            fontSize: 12,
                                                            color: '#f59e0b'
                                                        }}>
                                                            关联模型暂不存在：{it.warnMissing.join('、')}（已按软引用保留，待目标模型导入后自动生效）
                                                        </div>
                                                    )}
                                                    {it.error && (
                                                        <div style={{
                                                            marginTop: 4,
                                                            fontSize: 12,
                                                            color: '#ef4444'
                                                        }}>{it.error}</div>
                                                    )}
                                                    {it.status === 'pending' && (
                                                        <details style={{marginTop: 6}}>
                                                            <summary style={{
                                                                fontSize: 12,
                                                                color: 'var(--text-3)',
                                                                cursor: 'pointer',
                                                                userSelect: 'none'
                                                            }}>
                                                                模型设置：{it.modelMeta?.is_hidden ? '隐藏' : '显示'}
                                                                {it.modelMeta?.null_alert
                                                                    ? ` · 空值告警 ${(it.modelMeta.null_alert_fields || []).length} 个字段`
                                                                    : ' · 无空值告警'}
                                                            </summary>
                                                            <div style={{marginTop: 8}}>
                                                                <ModelMetaFields
                                                                    compact
                                                                    meta={{...(it.modelMeta || {}), notify_config_ids: it.notifyConfigIDs || []}}
                                                                    fields={it.fields}
                                                                    notifyOptions={flattenedNotificationChannels}
                                                                    onChange={(patch) => {
                                                                        const {notify_config_ids, ...metaPatch} = patch;
                                                                        setImportBatchItems(prev => (prev || []).map(x => x.key === it.key
                                                                            ? {
                                                                                ...x,
                                                                                modelMeta: {...(x.modelMeta || {}), ...metaPatch},
                                                                                notifyConfigIDs: notify_config_ids !== undefined
                                                                                    ? notify_config_ids
                                                                                    : (x.notifyConfigIDs || []),
                                                                            }
                                                                            : x));
                                                                    }}
                                                                />
                                                            </div>
                                                        </details>
                                                    )}
                                                </div>
                                            );
                                        })}
                                    </div>
                                    {!importSubmitting && (
                                        <div style={{marginTop: 12, textAlign: 'right'}}>
                                            <button className="btn"
                                                    style={{padding: '2px 8px', fontSize: 12}}
                                                    onClick={() => {
                                                        setImportBatchItems(null);
                                                        setImportError('');
                                                    }}>重新选择
                                            </button>
                                        </div>
                                    )}
                                </div>
                            ) : (
                                <div>
                                    <div style={{
                                        display: 'flex',
                                        alignItems: 'center',
                                        gap: 8,
                                        marginBottom: 16,
                                        padding: '8px 12px',
                                        background: 'var(--surface-2)',
                                        borderRadius: 6
                                    }}>
                                        <i className="bi bi-filetype-json"
                                           style={{fontSize: 18, color: 'var(--accent)'}}></i>
                                        <span style={{fontSize: 13, color: 'var(--text)'}}>{importFileName}</span>
                                        <button className="btn btn-danger"
                                                style={{marginLeft: 'auto', padding: '2px 8px', fontSize: 12}}
                                                onClick={() => {
                                                    setImportData(null);
                                                    setImportFileName('');
                                                    setImportNote('');
                                                    setImportForm({
                                                        model_id: '',
                                                        name: '',
                                                        description: '',
                                                        category_l1: '',
                                                        category: '',
                                                        category_l3: '',
                                                        fields: []
                                                    });
                                                }}>移除
                                        </button>
                                    </div>

                                    {importNote && (
                                        <div style={{
                                            marginBottom: 12,
                                            padding: '8px 12px',
                                            background: 'rgba(59,130,246,0.08)',
                                            border: '1px solid rgba(59,130,246,0.3)',
                                            borderRadius: 6,
                                            color: '#3b82f6',
                                            fontSize: 12,
                                            lineHeight: 1.6
                                        }}>
                                            {importNote}
                                        </div>
                                    )}

                                    {importError && (
                                        <div style={{
                                            marginBottom: 12,
                                            padding: '8px 12px',
                                            background: 'rgba(239, 68, 68, 0.1)',
                                            border: '1px solid rgba(239, 68, 68, 0.3)',
                                            borderRadius: 6,
                                            color: '#ef4444',
                                            fontSize: 13
                                        }}>
                                            {importError}
                                        </div>
                                    )}

                                    <div style={{display: 'flex', gap: 12, marginBottom: 12}}>
                                        <label style={{
                                            minWidth: 90,
                                            textAlign: 'right',
                                            whiteSpace: 'nowrap',
                                            marginTop: 6,
                                            fontSize: 13,
                                            fontWeight: 600
                                        }}>模型 ID *</label>
                                        <input
                                            value={importForm.model_id}
                                            onChange={(e) => setImportForm(prev => ({
                                                ...prev,
                                                model_id: e.target.value
                                            }))}
                                            placeholder="唯一标识，如 server_info"
                                            style={{
                                                flex: 1,
                                                padding: '8px 10px',
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 6,
                                                background: 'var(--surface)',
                                                color: 'var(--text)',
                                                fontSize: 13,
                                                fontFamily: 'monospace'
                                            }}
                                        />
                                    </div>

                                    <div style={{display: 'flex', gap: 12, marginBottom: 12}}>
                                        <label style={{
                                            minWidth: 90,
                                            textAlign: 'right',
                                            whiteSpace: 'nowrap',
                                            marginTop: 6,
                                            fontSize: 13,
                                            fontWeight: 600
                                        }}>模型名称 *</label>
                                        <input
                                            value={importForm.name}
                                            onChange={(e) => setImportForm(prev => ({...prev, name: e.target.value}))}
                                            placeholder="如：服务器信息"
                                            style={{
                                                flex: 1,
                                                padding: '8px 10px',
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 6,
                                                background: 'var(--surface)',
                                                color: 'var(--text)',
                                                fontSize: 13,
                                                fontFamily: 'inherit'
                                            }}
                                        />
                                    </div>

                                    <div style={{display: 'flex', gap: 12, marginBottom: 12}}>
                                        <label style={{
                                            minWidth: 90,
                                            textAlign: 'right',
                                            whiteSpace: 'nowrap',
                                            marginTop: 6,
                                            fontSize: 13,
                                            fontWeight: 600
                                        }}>一级分类 <span style={{color: '#ef4444'}}>*</span></label>
                                        <input
                                            value={importForm.category_l1}
                                            onChange={(e) => setImportForm(prev => ({
                                                ...prev,
                                                category_l1: e.target.value
                                            }))}
                                            placeholder="例如：基础设施"
                                            style={{
                                                flex: 1,
                                                padding: '8px 10px',
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 6,
                                                background: 'var(--surface)',
                                                color: 'var(--text)',
                                                fontSize: 13,
                                                fontFamily: 'inherit'
                                            }}
                                        />
                                    </div>

                                    <div style={{display: 'flex', gap: 12, marginBottom: 12}}>
                                        <label style={{
                                            minWidth: 90,
                                            textAlign: 'right',
                                            whiteSpace: 'nowrap',
                                            marginTop: 6,
                                            fontSize: 13,
                                            fontWeight: 600
                                        }}>二级分类</label>
                                        <input
                                            value={importForm.category}
                                            onChange={(e) => setImportForm(prev => ({
                                                ...prev,
                                                category: e.target.value
                                            }))}
                                            placeholder="例如：业务数据（可为空）"
                                            style={{
                                                flex: 1,
                                                padding: '8px 10px',
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 6,
                                                background: 'var(--surface)',
                                                color: 'var(--text)',
                                                fontSize: 13,
                                                fontFamily: 'inherit'
                                            }}
                                        />
                                    </div>

                                    <div style={{display: 'flex', gap: 12, marginBottom: 12}}>
                                        <label style={{
                                            minWidth: 90,
                                            textAlign: 'right',
                                            whiteSpace: 'nowrap',
                                            marginTop: 6,
                                            fontSize: 13,
                                            fontWeight: 600
                                        }}>三级分类</label>
                                        <input
                                            value={importForm.category_l3}
                                            onChange={(e) => setImportForm(prev => ({
                                                ...prev,
                                                category_l3: e.target.value
                                            }))}
                                            placeholder="例如：主机资产（可为空）"
                                            style={{
                                                flex: 1,
                                                padding: '8px 10px',
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 6,
                                                background: 'var(--surface)',
                                                color: 'var(--text)',
                                                fontSize: 13,
                                                fontFamily: 'inherit'
                                            }}
                                        />
                                    </div>

                                    <div style={{display: 'flex', gap: 12, marginBottom: 12}}>
                                        <label style={{
                                            minWidth: 90,
                                            textAlign: 'right',
                                            whiteSpace: 'nowrap',
                                            marginTop: 6,
                                            fontSize: 13,
                                            fontWeight: 600
                                        }}>描述</label>
                                        <textarea
                                            value={importForm.description}
                                            onChange={(e) => setImportForm(prev => ({
                                                ...prev,
                                                description: e.target.value
                                            }))}
                                            placeholder="模型用途说明"
                                            rows={2}
                                            style={{
                                                flex: 1,
                                                padding: '8px 10px',
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 6,
                                                background: 'var(--surface)',
                                                color: 'var(--text)',
                                                fontSize: 13,
                                                fontFamily: 'inherit',
                                                resize: 'vertical'
                                            }}
                                        />
                                    </div>

                                    <div style={{marginBottom: 12}}>
                                        <div style={{
                                            fontSize: 13,
                                            fontWeight: 600,
                                            marginBottom: 8,
                                            color: 'var(--text)'
                                        }}>
                                            模型设置
                                        </div>
                                        <ModelMetaFields
                                            meta={importForm}
                                            fields={importForm.fields}
                                            notifyOptions={flattenedNotificationChannels}
                                            onChange={(patch) => setImportForm(prev => ({...prev, ...patch}))}
                                        />
                                    </div>

                                    <div style={{marginBottom: 12}}>
                                        <div style={{
                                            fontSize: 13,
                                            fontWeight: 600,
                                            marginBottom: 8,
                                            color: 'var(--text)'
                                        }}>
                                            字段预览
                                            <span style={{
                                                fontWeight: 400,
                                                color: 'var(--text-3)',
                                                marginLeft: 8
                                            }}>({importForm.fields.length} 个字段)</span>
                                        </div>
                                        <div style={{
                                            maxHeight: 240,
                                            overflowY: 'auto',
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 6
                                        }}>
                                            <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 12}}>
                                                <thead>
                                                <tr style={{background: 'var(--surface-2)'}}>
                                                    <th style={{
                                                        padding: '6px 8px',
                                                        textAlign: 'left',
                                                        borderBottom: '1px solid var(--border-2)',
                                                        fontWeight: 600
                                                    }}>字段名
                                                    </th>
                                                    <th style={{
                                                        padding: '6px 8px',
                                                        textAlign: 'left',
                                                        borderBottom: '1px solid var(--border-2)',
                                                        fontWeight: 600
                                                    }}>显示名
                                                    </th>
                                                    <th style={{
                                                        padding: '6px 8px',
                                                        textAlign: 'left',
                                                        borderBottom: '1px solid var(--border-2)',
                                                        fontWeight: 600
                                                    }}>类型
                                                    </th>
                                                    <th style={{
                                                        padding: '6px 8px',
                                                        textAlign: 'center',
                                                        borderBottom: '1px solid var(--border-2)',
                                                        fontWeight: 600
                                                    }}>必填
                                                    </th>
                                                    <th style={{
                                                        padding: '6px 8px',
                                                        textAlign: 'center',
                                                        borderBottom: '1px solid var(--border-2)',
                                                        fontWeight: 600
                                                    }}>唯一
                                                    </th>
                                                </tr>
                                                </thead>
                                                <tbody>
                                                {importForm.fields.map((f, i) => (
                                                    <tr key={i} style={{borderBottom: '1px solid var(--border)'}}>
                                                        <td style={{
                                                            padding: '6px 8px',
                                                            fontFamily: 'monospace'
                                                        }}>{f.name || '—'}</td>
                                                        <td style={{padding: '6px 8px'}}>{f.label || '—'}</td>
                                                        <td style={{padding: '6px 8px'}}>{getTypeLabel(f.type, f)}</td>
                                                        <td style={{
                                                            padding: '6px 8px',
                                                            textAlign: 'center',
                                                            color: f.required ? '#ef4444' : undefined
                                                        }}>{f.required ? '✓' : ''}</td>
                                                        <td style={{
                                                            padding: '6px 8px',
                                                            textAlign: 'center',
                                                            color: f.unique ? '#ef4444' : undefined
                                                        }}>{f.unique ? '✓' : ''}</td>
                                                    </tr>
                                                ))}
                                                </tbody>
                                            </table>
                                        </div>
                                    </div>
                                </div>
                            )}
                        </div>
                        {(importData || importBatchItems) && (
                            <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8}}>
                                <button className="btn" onClick={() => {
                                    if (importBatchItems) {
                                        setImportBatchItems(null);
                                        setImportError('');
                                    } else {
                                        setImportData(null);
                                        setImportFileName('');
                                        setImportNote('');
                                        setImportForm({
                                            model_id: '',
                                            name: '',
                                            description: '',
                                            category_l1: '',
                                            category: '',
                                            category_l3: '',
                                            is_hidden: false,
                                            null_alert: false,
                                            null_alert_fields: [],
                                            null_alert_mode: 'repeat',
                                            null_alert_interval_hours: 24,
                                            fields: []
                                        });
                                        setImportError('');
                                    }
                                }}>取消
                                </button>
                                <button className="btn btn-default"
                                        onClick={() => importBatchItems ? runBatchImport() : handleImportSubmit()}
                                        disabled={importSubmitting || (importBatchItems ? !importBatchItems.some(it => it.status === 'pending') : false)}>
                                    {importSubmitting
                                        ? '导入中...'
                                        : (importBatchItems
                                            ? `确认导入（${importBatchItems.filter(it => it.status === 'pending').length} 个模型）`
                                            : '确认导入')}
                                </button>
                            </div>
                        )}
                    </Modal>
                )}

                {autoMatchOpen && (
                    <Modal open={autoMatchOpen} onClose={closeAutoMatchModal}
                           width={860}
                           icon={<i className="bi bi-diagram-3"/>}
                           title={`自动匹配关联 · ${selectedModel?.name || ''}`}>
                        <div style={{display: 'flex', flexDirection: 'column', height: '62vh'}}>
                            <div className="tab-bar auto-match-tab-bar" style={{marginBottom: 12, display: 'flex', gap: 4, flexShrink: 0}}>
                                <button className={`tab${autoMatchTab === 'run' ? ' active' : ''}`}
                                        onClick={() => setAutoMatchTab('run')}>执行
                                </button>
                                <button className={`tab${autoMatchTab === 'history' ? ' active' : ''}`}
                                        onClick={() => {
                                            setAutoMatchTab('history');
                                            loadAutoMatchRuns(autoMatchRunsPage, selectedModel?.id || '');
                                        }}>执行历史
                                </button>
                            </div>

                            {!selectedModel?.id ? (
                                <div className="empty-state">
                                    <div className="empty-icon"><i className="bi bi-card-list"></i></div>
                                    <p>请先在左侧选择一个模型</p>
                                </div>
                            ) : autoMatchTab === 'run' ? (
                                <div style={{flex: 1, minHeight: 0, overflow: 'auto'}}>
                                    <div style={{padding: '14px 16px', borderRadius: 8, background: 'var(--surface-2)',
                                        border: '1px solid var(--border)', fontSize: 13, lineHeight: 1.8, marginBottom: 16}}>
                                        <div>仅根据模型「{selectedModel?.name || ''}」配置的关系匹配规则扫描实例，自动建立关联。</div>
                                        <div style={{color: 'var(--text-2)'}}>
                                            任务在服务器后台运行，刷新页面不会中断；每次执行都会记入「执行历史」。
                                        </div>
                                    </div>
                                    <button className="btn"
                                            style={{background: 'var(--surface-3)'}}
                                            disabled={autoMatching}
                                            onClick={() => startAutoMatch()}>
                                        {autoMatching
                                            ? <><i className="bi bi-arrow-repeat spin"></i> 匹配中</>
                                            : <><i className="bi bi-play-circle"></i> 立即执行匹配</>}
                                    </button>
                                    {autoMatchStatus && (
                                        <div style={{marginTop: 16, fontSize: 13}}>
                                            <div className="inspect-section-label">当前任务状态</div>
                                            <div style={{display: 'flex', gap: 24, flexWrap: 'wrap', padding: '10px 14px', borderRadius: 8,
                                                background: 'var(--surface-2)', border: '1px solid var(--border)'}}>
                                                {[
                                                    ['状态', autoMatchStatus.status === 'running' ? '运行中'
                                                        : autoMatchStatus.status === 'done' ? '完成'
                                                            : autoMatchStatus.status === 'error' ? '失败' : '空闲',
                                                        autoMatchStatus.status === 'error' ? 'var(--red)'
                                                            : autoMatchStatus.status === 'done' ? 'var(--success)' : undefined],
                                                    ['新增关联', autoMatchStatus.matched ?? '—'],
                                                    ['已存在', autoMatchStatus.already_matched ?? '—'],
                                                    ['开始时间', autoMatchStatus.started_at ? new Date(autoMatchStatus.started_at).toLocaleString('zh-CN') : '—'],
                                                    ['结束时间', (autoMatchStatus.finished_at && autoMatchStatus.status !== 'running')
                                                        ? new Date(autoMatchStatus.finished_at).toLocaleString('zh-CN') : '—'],
                                                ].map(([label, value, color]) => (
                                                    <div key={label} style={{display: 'flex', flexDirection: 'column', gap: 2}}>
                                                        <span style={{fontSize: 11, color: 'var(--text-2)'}}>{label}</span>
                                                        <span style={{fontSize: 14, fontWeight: 600, color: color || 'var(--text)'}}>{value}</span>
                                                    </div>
                                                ))}
                                            </div>
                                            {autoMatchStatus.status === 'error' && autoMatchStatus.error && (
                                                <div className="task-last-error" style={{marginTop: 12}}>
                                                    错误信息：{autoMatchStatus.error}
                                                </div>
                                            )}
                                            <div style={{marginTop: 12, color: 'var(--text-2)', fontSize: 12}}>
                                                任务结束后可到「执行历史」查看每次执行的明细。
                                            </div>
                                        </div>
                                    )}
                                </div>
                            ) : (
                                <div style={{flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column'}}>
                                    <div style={{display: 'flex', alignItems: 'center', gap: 12, marginBottom: 10, flexShrink: 0}}>
                                        <span style={{fontSize: 13, color: 'var(--text-2)'}}>共 {autoMatchRuns.total} 条</span>
                                        <button className="btn-sm" onClick={() => loadAutoMatchRuns(autoMatchRunsPage, selectedModel?.id || '')}>
                                            <i className="bi bi-arrow-clockwise"></i> 刷新
                                        </button>
                                        {autoMatchRunsLoading && <span style={{fontSize: 12, color: 'var(--text-2)'}}>加载中...</span>}
                                    </div>
                                    <div style={{flex: 1, minHeight: 0, overflow: 'auto', border: '1px solid var(--border)', borderRadius: 6}}>
                                        {autoMatchRuns.items.length === 0 && !autoMatchRunsLoading ? (
                                            <div style={{padding: 24, textAlign: 'center', fontSize: 13, color: 'var(--text-2)'}}>
                                                暂无执行记录
                                            </div>
                                        ) : (
                                            <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 12}}>
                                                <thead>
                                                <tr style={{position: 'sticky', top: 0, background: 'var(--surface-2)'}}>
                                                    {['开始时间', '模型', '触发方式', '状态', '新增关联', '已存在', '操作人', '备注'].map((h) => (
                                                        <th key={h} style={{textAlign: 'left', padding: '6px 10px', fontWeight: 500, color: 'var(--text-2)', whiteSpace: 'nowrap'}}>{h}</th>
                                                    ))}
                                                </tr>
                                                </thead>
                                                <tbody>
                                                {autoMatchRuns.items.map((runId) => (
                                                    <tr key={runId.id} style={{borderTop: '1px solid var(--border)'}}>
                                                        <td style={{padding: '6px 10px', whiteSpace: 'nowrap'}}>{runId.started_at || '—'}</td>
                                                        <td style={{padding: '6px 10px', maxWidth: 160, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}
                                                            title={runId.model_setting_id}>{runId.model_name || '—'}</td>
                                                        <td style={{padding: '6px 10px'}}>
                                                            <span className={`auth-badge ${runId.trigger === 'schedule' ? 'workflow' : 'script'}`} style={{fontSize: 12}}>
                                                                {runId.trigger === 'schedule' ? '定时调度' : '手动触发'}
                                                            </span>
                                                        </td>
                                                        <td style={{padding: '6px 10px'}}>
                                                            <span className={`task-status-chip ${runId.status === 'done' ? 'enabled' : runId.status === 'error' ? 'disabled' : 'pending'}`}>
                                                                {runId.status === 'done' ? '完成' : runId.status === 'error' ? '失败' : runId.status === 'running' ? '运行中' : runId.status}
                                                            </span>
                                                        </td>
                                                        <td style={{padding: '6px 10px', color: runId.matched > 0 ? 'var(--success)' : 'var(--text-2)'}}>{runId.matched}</td>
                                                        <td style={{padding: '6px 10px', color: 'var(--text-2)'}}>{runId.already_matched}</td>
                                                        <td style={{padding: '6px 10px'}}>{runId.operator || '—'}</td>
                                                        <td style={{padding: '6px 10px', maxWidth: 200, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', color: runId.error ? 'var(--red)' : 'var(--text-2)'}}
                                                            title={runId.error || runId.finished_at || ''}>
                                                            {runId.error || (runId.finished_at ? `结束于 ${runId.finished_at}` : '—')}
                                                        </td>
                                                    </tr>
                                                ))}
                                                </tbody>
                                            </table>
                                        )}
                                    </div>
                                    {autoMatchRuns.total_pages > 1 && (
                                        <div className="pagination" style={{marginTop: 10, flexShrink: 0}}>
                                            <span className="pagination-info">第 {autoMatchRuns.page}/{autoMatchRuns.total_pages} 页</span>
                                            <div>
                                                <button className="btn-sm" disabled={autoMatchRuns.page <= 1}
                                                        onClick={() => loadAutoMatchRuns(autoMatchRuns.page - 1, selectedModel?.id || '')}>上一页
                                                </button>
                                                <button className="btn-sm" style={{marginLeft: 8}} disabled={autoMatchRuns.page >= autoMatchRuns.total_pages}
                                                        onClick={() => loadAutoMatchRuns(autoMatchRuns.page + 1, selectedModel?.id || '')}>下一页
                                                </button>
                                            </div>
                                        </div>
                                    )}
                                </div>
                            )}
                        </div>
                    </Modal>
                )}

                {showHiddenModelsModal && (
                    <Modal open={showHiddenModelsModal} onClose={() => setShowHiddenModelsModal(false)}
                           width={680}
                           icon={<i className="bi bi-eye-slash" />}
                           title={`隐藏模型列表 (${hiddenModels.length})`}>
                        <div style={{display: 'flex', flexDirection: 'column', gap: 16}}>
                            <div className="hidden-modal-search-wrap">
                                <i className="bi bi-search hidden-modal-search-icon" />
                                <input
                                    type="text"
                                    className="hidden-modal-search-input"
                                    placeholder="搜索隐藏模型..."
                                    value={hiddenModelSearchQuery}
                                    onChange={(e) => setHiddenModelSearchQuery(e.target.value)}
                                />
                                {hiddenModelSearchQuery && (
                                    <i
                                        className="bi bi-x-circle-fill hidden-modal-search-clear"
                                        onClick={() => setHiddenModelSearchQuery('')}
                                    />
                                )}
                            </div>
                            <div style={{
                                maxHeight: 400,
                                overflowY: 'auto',
                                border: '1px solid var(--border-2)',
                                borderRadius: 6,
                                padding: '4px 0'
                            }}>
                                {filteredHiddenModels.length === 0 ? (
                                    <div style={{
                                        padding: '24px',
                                        textAlign: 'center',
                                        color: 'var(--text-3)'
                                    }}>
                                        {hiddenModelSearchQuery ? '未找到匹配的隐藏模型' : '暂无隐藏模型'}
                                    </div>
                                ) : (
                                    filteredHiddenModels.map((m) => (
                                        <div key={m.id} style={{
                                            display: 'flex',
                                            alignItems: 'center',
                                            justifyContent: 'space-between',
                                            padding: '10px 14px',
                                            borderBottom: '1px solid var(--border)',
                                            background: 'var(--surface)'
                                        }}>
                                            <div style={{display: 'flex', flexDirection: 'column', gap: 2}}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <span style={{fontWeight: 600, fontSize: 14}}>{m.name}</span>
                                                    <span style={{
                                                        fontSize: 12,
                                                        color: 'var(--text-3)',
                                                        fontFamily: 'monospace'
                                                    }}>({m.model_id || m.id})</span>
                                                    <span className="badge" style={{
                                                        fontSize: 10,
                                                        padding: '1px 6px',
                                                        borderRadius: 4,
                                                        display: 'inline-flex',
                                                        alignItems: 'center',
                                                        color: 'var(--red)',
                                                        border: '1px solid var(--red)',
                                                        background: 'transparent'
                                                    }}>
                                                        隐藏模型
                                                    </span>
                                                </div>
                                                <div style={{fontSize: 12, color: 'var(--text-3)'}}>
                                                    分类: {[m.category_l1, m.category, m.category_l3].filter(Boolean).join(' / ') || '未分类'}
                                                </div>
                                            </div>
                                            <div style={{display: 'flex', gap: 8}}>
                                                <button
                                                    className="btn btn-default"
                                                    style={{padding: '4px 10px', fontSize: 12}}
                                                    onClick={() => {
                                                        setShowHiddenModelsModal(false);
                                                        setSelectedModel(m);
                                                    }}
                                                >
                                                    <i className="bi bi-eye"></i> 查看详情
                                                </button>
                                                <button
                                                    className="btn btn-default"
                                                    style={{padding: '4px 10px', fontSize: 12}}
                                                    onClick={() => {
                                                        setShowHiddenModelsModal(false);
                                                        openEditModal(m);
                                                    }}
                                                >
                                                    <i className="bi bi-pencil"></i> 编辑
                                                </button>
                                            </div>
                                        </div>
                                    ))
                                )}
                            </div>
                            <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8, marginTop: 4}}>
                                <button className="btn btn-default" onClick={() => setShowHiddenModelsModal(false)}>关闭</button>
                            </div>
                        </div>
                    </Modal>
                )}

                {categoryOrderModalOpen && (
                    <Modal open={categoryOrderModalOpen} onClose={() => setCategoryOrderModalOpen(false)}
                           title="一级分类排序配置" width={520}>
                        <div style={{display: 'flex', flexDirection: 'column', gap: 12}}>
                            <div style={{fontSize: 13, color: 'var(--text-2)'}}>
                                点击上下箭头可调整一级分类在模型导航栏及模型数据列表中的显示顺序：
                            </div>
                            <div style={{
                                maxHeight: 360,
                                overflowY: 'auto',
                                border: '1px solid var(--border-2)',
                                borderRadius: 6,
                                padding: '4px 0'
                            }}>
                                {categoryOrderList.length === 0 ? (
                                    <div style={{
                                        padding: '16px',
                                        textAlign: 'center',
                                        color: 'var(--text-3)'
                                    }}>暂无可排序分类</div>
                                ) : (
                                    categoryOrderList.map((cat, idx) => (
                                        <div key={cat} style={{
                                            display: 'flex',
                                            alignItems: 'center',
                                            justifyContent: 'space-between',
                                            padding: '8px 12px',
                                            borderBottom: idx === categoryOrderList.length - 1 ? 'none' : '1px solid var(--border)',
                                            background: idx % 2 === 0 ? 'var(--surface)' : 'var(--surface-2)'
                                        }}>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                <span style={{
                                                    color: 'var(--text-3)',
                                                    fontSize: 12,
                                                    minWidth: 20
                                                }}>{idx + 1}.</span>
                                                <span style={{fontWeight: 500, fontSize: 13}}>{cat}</span>
                                            </div>
                                            <div style={{display: 'flex', gap: 4}}>
                                                <button
                                                    className="btn btn-default"
                                                    disabled={idx === 0}
                                                    onClick={() => {
                                                        const next = [...categoryOrderList];
                                                        const temp = next[idx - 1];
                                                        next[idx - 1] = next[idx];
                                                        next[idx] = temp;
                                                        setCategoryOrderList(next);
                                                    }}
                                                    style={{padding: '2px 8px', fontSize: 12}}
                                                    title="上移"
                                                >
                                                    <i className="bi bi-arrow-up"></i>
                                                </button>
                                                <button
                                                    className="btn btn-default"
                                                    disabled={idx === categoryOrderList.length - 1}
                                                    onClick={() => {
                                                        const next = [...categoryOrderList];
                                                        const temp = next[idx + 1];
                                                        next[idx + 1] = next[idx];
                                                        next[idx] = temp;
                                                        setCategoryOrderList(next);
                                                    }}
                                                    style={{padding: '2px 8px', fontSize: 12}}
                                                    title="下移"
                                                >
                                                    <i className="bi bi-arrow-down"></i>
                                                </button>
                                            </div>
                                        </div>
                                    ))
                                )}
                            </div>
                            <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8, marginTop: 8}}>
                                <button className="btn" onClick={() => setCategoryOrderModalOpen(false)}>取消</button>
                                <button
                                    className="btn btn-default"
                                    disabled={savingCategoryOrder}
                                    onClick={async () => {
                                        setSavingCategoryOrder(true);
                                        try {
                                            await api.saveModelCategoryOrder(categoryOrderList);
                                            setCustomCategoryOrder(categoryOrderList);
                                            setCategoryOrderModalOpen(false);
                                        } catch (err) {
                                            alert('保存排序失败: ' + (err.message || err));
                                        } finally {
                                            setSavingCategoryOrder(false);
                                        }
                                    }}
                                >
                                    {savingCategoryOrder ? '保存中...' : '保存排序'}
                                </button>
                            </div>
                        </div>
                    </Modal>
                )}
            </div>
        </div>
    );
}
