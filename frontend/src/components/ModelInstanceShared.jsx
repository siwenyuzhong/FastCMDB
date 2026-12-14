import {useEffect, useMemo, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import * as XLSX from 'xlsx-js-style';
import {api, uploadModelFieldFile} from '../api';
import feishuIcon from '../img/feishu.png';
import dingtalkIcon from '../img/dingding.png';

// 模型数据页面的共享工具函数与字段控件组件（从 ModelInstanceList.jsx 拆分而来）。

export function AlertNotifyTypeIcon({type, size = 13}) {
    if (type === 'internal_message' || type === 'internal-message') return <i className="bi bi-megaphone-fill" style={{fontSize: size}}/>;
    if (type === 'email') return <i className="bi bi-envelope" style={{fontSize: size, color: '#3b82f6'}}/>;
    if (type === 'wechat') return <i className="bi bi-wechat" style={{fontSize: size, color: '#22c55e'}}/>;
    if (type === 'feishu') return <img src={feishuIcon} alt="飞书" style={{width: size, height: size}}/>;
    if (type === 'dingtalk') return <img src={dingtalkIcon} alt="钉钉" style={{width: size, height: size}}/>;
    return <i className="bi bi-plug" style={{fontSize: size, color: 'var(--text-3)'}}/>;
}

export let globalImportProgress = null;
export const globalImportListeners = new Set();

export function setGlobalImportProgress(progress) {
    globalImportProgress = progress;
    globalImportListeners.forEach(fn => fn(progress));
}

export function useGlobalImportProgress() {
    const [progress, setProgress] = useState(globalImportProgress);
    useEffect(() => {
        globalImportListeners.add(setProgress);
        return () => {
            globalImportListeners.delete(setProgress);
        };
    }, []);
    return progress;
}

export function formatDateTime(value) {
    if (!value) return '—';

    const normalizedValue = String(value).includes('T')
        ? String(value)
        : String(value).replace(' ', 'T');
    const date = new Date(normalizedValue);

    if (Number.isNaN(date.getTime())) {
        return String(value);
    }

    const y = date.getFullYear();
    const m = String(date.getMonth() + 1).padStart(2, '0');
    const d = String(date.getDate()).padStart(2, '0');
    const h = String(date.getHours()).padStart(2, '0');
    const min = String(date.getMinutes()).padStart(2, '0');
    const s = String(date.getSeconds()).padStart(2, '0');
    return `${y}-${m}-${d} ${h}:${min}:${s}`;
}

export function getFieldTypeLabel(type, field) {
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
        case 'file':
            return '文件';
        default:
            return type || '未定义';
    }
}

export function formatFileSize(bytes) {
    const size = Number(bytes);
    if (!Number.isFinite(size) || size <= 0) return '';
    if (size < 1024) return `${size} B`;
    if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
    return `${(size / 1024 / 1024).toFixed(1)} MB`;
}

// 按文件后缀给出图标与配色，覆盖常见文档、表格、图片、代码与脚本类型。
const FILE_ICON_MAP = {
    doc: ['bi-file-earmark-word', '#2b579a'],
    docx: ['bi-filetype-docx', '#2b579a'],
    rtf: ['bi-file-earmark-word', '#2b579a'],
    odt: ['bi-filetype-doc', '#2b579a'],
    md: ['bi-filetype-md', '#083fa1'],
    markdown: ['bi-filetype-md', '#083fa1'],
    mdx: ['bi-filetype-mdx', '#083fa1'],
    ppt: ['bi-filetype-ppt', '#d24726'],
    pptx: ['bi-filetype-pptx', '#d24726'],
    odp: ['bi-file-earmark-slides', '#d24726'],
    xls: ['bi-filetype-xls', '#217346'],
    xlsx: ['bi-filetype-xlsx', '#217346'],
    ods: ['bi-filetype-xls', '#217346'],
    csv: ['bi-filetype-csv', '#217346'],
    tsv: ['bi-filetype-csv', '#217346'],
    pdf: ['bi-filetype-pdf', '#d93025'],
    jpg: ['bi-filetype-jpg', '#c2410c'],
    jpeg: ['bi-filetype-jpg', '#c2410c'],
    png: ['bi-filetype-png', '#7c3aed'],
    ico: ['bi-file-earmark-image', '#0891b2'],
    gif: ['bi-filetype-gif', '#db2777'],
    bmp: ['bi-filetype-bmp', '#0891b2'],
    svg: ['bi-filetype-svg', '#f59e0b'],
    webp: ['bi-file-earmark-image', '#7c3aed'],
    heic: ['bi-filetype-heic', '#7c3aed'],
    tif: ['bi-filetype-tiff', '#0891b2'],
    tiff: ['bi-filetype-tiff', '#0891b2'],
    py: ['bi-filetype-py', '#3776ab'],
    java: ['bi-filetype-java', '#e76f00'],
    class: ['bi-file-earmark-binary', '#e76f00'],
    jar: ['bi-file-earmark-zip', '#e76f00'],
    lic: ['bi-file-earmark-lock', '#6b7280'],
    license: ['bi-file-earmark-lock', '#6b7280'],
    licence: ['bi-file-earmark-lock', '#6b7280'],
    sh: ['bi-filetype-sh', '#4eaa25'],
    bash: ['bi-filetype-sh', '#4eaa25'],
    zsh: ['bi-filetype-sh', '#4eaa25'],
    ksh: ['bi-filetype-sh', '#4eaa25'],
    fish: ['bi-filetype-sh', '#4eaa25'],
    shell: ['bi-filetype-sh', '#4eaa25'],
    command: ['bi-terminal', '#4eaa25'],
    bat: ['bi-terminal', '#4eaa25'],
    cmd: ['bi-terminal', '#4eaa25'],
    ps1: ['bi-terminal', '#5391fe'],
    js: ['bi-filetype-js', '#ca8a04'],
    mjs: ['bi-filetype-js', '#ca8a04'],
    cjs: ['bi-filetype-js', '#ca8a04'],
    jsx: ['bi-filetype-jsx', '#61dafb'],
    ts: ['bi-filetype-tsx', '#3178c6'],
    tsx: ['bi-filetype-tsx', '#3178c6'],
    go: ['bi-file-earmark-code', '#00add8'],
    rb: ['bi-filetype-rb', '#cc342d'],
    php: ['bi-filetype-php', '#777bb4'],
    sql: ['bi-filetype-sql', '#336791'],
    json: ['bi-filetype-json', '#6b7280'],
    xml: ['bi-filetype-xml', '#f97316'],
    yml: ['bi-filetype-yml', '#cb171e'],
    yaml: ['bi-filetype-yml', '#cb171e'],
    html: ['bi-filetype-html', '#e34f26'],
    htm: ['bi-filetype-html', '#e34f26'],
    css: ['bi-filetype-css', '#1572b6'],
    scss: ['bi-filetype-scss', '#c6538c'],
    sass: ['bi-filetype-sass', '#c6538c'],
    txt: ['bi-file-earmark-text', '#6b7280'],
    log: ['bi-file-earmark-text', '#6b7280'],
    zip: ['bi-file-earmark-zip', '#f59e0b'],
    rar: ['bi-file-earmark-zip', '#f59e0b'],
    '7z': ['bi-file-earmark-zip', '#f59e0b'],
    tar: ['bi-file-earmark-zip', '#f59e0b'],
    gz: ['bi-file-earmark-zip', '#f59e0b'],
    bz2: ['bi-file-earmark-zip', '#f59e0b'],
    key: ['bi-file-earmark-lock', '#ca8a04'],
    pem: ['bi-file-earmark-lock', '#ca8a04'],
    crt: ['bi-file-earmark-lock', '#ca8a04'],
    cer: ['bi-file-earmark-lock', '#ca8a04'],
    pfx: ['bi-file-earmark-lock', '#ca8a04'],
};

export function getFileIconInfo(name) {
    const base = String(name || '').trim().toLowerCase().replace(/\\/g, '/').split('/').pop() || '';
    if (!base) return {icon: 'bi-file-earmark-arrow-down', color: 'var(--accent, #4f7cff)'};
    const dot = base.lastIndexOf('.');
    const ext = dot > 0 ? base.slice(dot + 1) : '';
    const matched = FILE_ICON_MAP[ext];
    if (matched) return {icon: matched[0], color: matched[1]};
    if (['dockerfile', 'makefile', 'jenkinsfile', 'license', 'licence', 'notice'].includes(base)) {
        return {icon: 'bi-file-earmark-code', color: '#6b7280'};
    }
    return {icon: 'bi-file-earmark-arrow-down', color: 'var(--accent, #4f7cff)'};
}

// 文件字段值兼容对象、JSON 字符串、纯 URL/文件名等历史写法。
export function parseFileFieldValue(value) {
    if (value === undefined || value === null || value === '') return null;
    let raw = value;
    if (typeof raw === 'string') {
        const text = raw.trim();
        if (!text) return null;
        if (text.startsWith('{') || text.startsWith('[')) {
            try {
                raw = JSON.parse(text);
            } catch {
                return {id: '', name: text, size: 0, url: ''};
            }
        } else if (/^(https?:\/\/|\/api\/)/i.test(text)) {
            const clean = text.split('?')[0];
            return {
                id: '',
                name: decodeURIComponent(clean.split('/').pop() || '已上传文件'),
                size: 0,
                url: text,
            };
        } else {
            return {id: '', name: text, size: 0, url: ''};
        }
    }
    if (typeof raw !== 'object' || Array.isArray(raw)) return null;
    const id = raw.id || raw.file_id || raw.fileId || '';
    const url = raw.url || raw.download_url || '';
    let name = raw.name || raw.filename || raw.file_name || '';
    if (!name && url) {
        try {
            name = decodeURIComponent(String(url).split('?')[0].split('/').pop() || '');
        } catch {
            name = '';
        }
    }
    const size = Number(raw.size || raw.file_size || 0);
    return {
        id: String(id || ''),
        name: name || '已上传文件',
        size: Number.isFinite(size) ? size : 0,
        url: String(url || ''),
    };
}

export async function downloadModelFile(value) {
    const file = parseFileFieldValue(value);
    if (!file) throw new Error('文件不存在');
    if (file.id) {
        await api.downloadModelFieldFile(file.id, file.name);
        return;
    }
    if (file.url) {
        window.open(file.url, '_blank', 'noopener,noreferrer');
        return;
    }
    throw new Error('文件缺少下载地址');
}

export function FileFieldValue({value, style}) {
    const file = parseFileFieldValue(value);
    if (!file) {
        return <span style={{color: 'var(--text-3)', ...style}}>—</span>;
    }
    const canDownload = Boolean(file.id || file.url);
    const iconInfo = getFileIconInfo(file.name);
    return (
        <button
            type="button"
            title={canDownload ? `点击下载 ${file.name}` : file.name}
            onClick={(event) => {
                event.stopPropagation();
                if (!canDownload) return;
                if (!window.confirm(`确定要下载文件「${file.name}」吗？`)) return;
                downloadModelFile(file).catch((error) => {
                    alert(`下载文件失败：${error?.message || error}`);
                });
            }}
            style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 6,
                maxWidth: '100%',
                padding: '3px 9px',
                border: '1px solid var(--border-2)',
                borderRadius: 6,
                background: 'var(--surface-2)',
                color: canDownload ? 'var(--text)' : 'var(--text-2)',
                cursor: canDownload ? 'pointer' : 'default',
                fontSize: 12,
                lineHeight: 1.5,
                ...style,
            }}
        >
            <i className={`bi ${iconInfo.icon}`}
               style={{flexShrink: 0, color: iconInfo.color, fontSize: 15}}/>
            <span style={{
                maxWidth: 260,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
            }}>{file.name}</span>
            {file.size > 0 && (
                <span style={{color: 'var(--text-3)', flexShrink: 0}}>{formatFileSize(file.size)}</span>
            )}
        </button>
    );
}

// 模型「文件」类型字段的编辑控件：选择文件后立即上传，表单里保存 {id,name,size,url}。
export function ModelFileFieldInput({modelId, field, value, onChange, disabled = false}) {
    const file = parseFileFieldValue(value);
    const inputRef = useRef(null);
    const [uploading, setUploading] = useState(false);
    const [error, setError] = useState('');

    const handlePick = async (event) => {
        const picked = event.target.files?.[0];
        event.target.value = '';
        if (!picked) return;
        if (!modelId) {
            setError('缺少模型定义 ID，无法上传');
            return;
        }
        if (picked.size > 50 * 1024 * 1024) {
            setError('文件大小不能超过 50MB');
            return;
        }
        setError('');
        setUploading(true);
        try {
            const res = await uploadModelFieldFile({
                modelDefinitionId: modelId,
                fieldName: field.name,
                file: picked,
            });
            onChange({
                id: res?.id || res?.file_id || '',
                name: res?.name || picked.name,
                size: Number(res?.size || picked.size || 0),
                url: res?.url || '',
            });
        } catch (err) {
            setError(err?.message || '上传失败');
        } finally {
            setUploading(false);
        }
    };

    return (
        <div style={{display: 'flex', flexDirection: 'column', gap: 6}}>
            <div style={{display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap'}}>
                <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={() => inputRef.current?.click()}
                    disabled={disabled || uploading}
                >
                    <i className={`bi ${uploading ? 'bi-arrow-repeat' : 'bi-upload'}`}
                       style={{marginRight: 4}}/>
                    {uploading ? '上传中...' : (file ? '重新上传' : '选择文件')}
                </button>
                {file && (
                    <>
                        <FileFieldValue value={file}/>
                        <button
                            type="button"
                            className="btn btn-link btn-xs"
                            style={{color: '#ef4444'}}
                            onClick={() => {
                                setError('');
                                onChange(null);
                            }}
                            disabled={disabled || uploading}
                        >
                            移除
                        </button>
                    </>
                )}
                <input
                    ref={inputRef}
                    type="file"
                    style={{display: 'none'}}
                    onChange={handlePick}
                    disabled={disabled || uploading}
                />
            </div>
            <div className="form-hint" style={{margin: 0}}>
                单个文件不超过 50MB{field.description ? ` · ${field.description}` : ''}
            </div>
            {error && (
                <div style={{color: '#ef4444', fontSize: 12}}>{error}</div>
            )}
        </div>
    );
}

export const ENUM_COLORS = [
    '#6366f1', '#22c55e', '#ef4444', '#f59e0b', '#3b82f6',
    '#ec4899', '#14b8a6', '#8b5cf6', '#f97316', '#06b6d4',
    '#84cc16', '#d946ef', '#0ea5e9', '#eab308',
];

export function normalizeEnumOption(opt) {
    if (typeof opt === 'string') return {value: opt, color: ENUM_COLORS[0]};
    return {value: opt.value, color: opt.color || ENUM_COLORS[0]};
}

export function isMultiRelationField(field) {
    const relationType = String(field?.relation?.relation_type || '').trim();
    return relationType === 'one_to_many'
        || relationType === 'many_to_many'
        || relationType === 'oneToMany'
        || relationType === 'manyToMany';
}

export function isSystemReadonlyField(field) {
    return field?.name === 'createTime' || field?.name === 'creator' || field?.name === 'updated_at' || field?.name === 'created_at' || field?.name === 'maintainer';
}

export const IPV4_REGEX = /^((25[0-5]|2[0-4]\d|1\d{2}|[1-9]\d|[1-9]|0)\.){3}(25[0-5]|2[0-4]\d|1\d{2}|[1-9]\d|[1-9]|0)$/;

export function isStatusField(field) {
    return field?.name === 'status';
}

export function getModelStyle(name) {
    let hash = 0;
    const s = name || '';
    for (let i = 0; i < s.length; i++) {
        hash = ((hash << 5) - hash) + s.charCodeAt(i);
        hash |= 0;
    }
    const hue = Math.abs(hash) % 360;
    const dark = window.matchMedia?.('(prefers-color-scheme: dark)').matches;
    if (dark) {
        return {
            background: `hsl(${hue}, 25%, 15%)`,
            border: `2px solid hsl(${hue}, 45%, 45%)`,
            color: `hsl(${hue}, 15%, 88%)`,
        };
    }
    return {
        background: `hsl(${hue}, 55%, 91%)`,
        border: `2px solid hsl(${hue}, 55%, 60%)`,
        color: `hsl(${hue}, 30%, 20%)`,
    };
}

export function relTypeLabel(type) {
    switch (type) {
        case 'one_to_one':
        case 'oneToOne':
            return '一对一';
        case 'one_to_many':
        case 'oneToMany':
            return '一对多';
        case 'many_to_one':
        case 'manyToOne':
            return '多对一';
        case 'many_to_many':
        case 'manyToMany':
            return '多对多';
        default:
            return type;
    }
}

export function getInitialValue(field, currentUser = '') {
    if (isStatusField(field)) {
        return true;
    }

    if (field?.name === 'createTime') {
        return '';
    }

    if (field?.name === 'creator') {
        return currentUser || '';
    }

    if (field.default_value !== undefined && field.default_value !== null && field.default_value !== '') {
        if (field.type === 'boolean') {
            return Boolean(field.default_value);
        }
        if (field.type === 'relation' && isMultiRelationField(field)) {
            return Array.isArray(field.default_value)
                ? field.default_value
                : String(field.default_value)
                    .split(',')
                    .map((item) => item.trim())
                    .filter(Boolean);
        }
        return field.default_value;
    }

    switch (field.type) {
        case 'boolean':
            return false;
        case 'json':
            return '{}';
        case 'array':
        case 'struct':
            return '[]';
        case 'relation':
            return isMultiRelationField(field) ? [] : '';
        default:
            return '';
    }
}

export function createFormFromModel(model, data = {}, currentUser = '', instance = null) {
    const fields = Array.isArray(model?.fields) ? model.fields : [];
    const form = fields.reduce((acc, field) => {
        const rawValue = data[field.name];

        if (rawValue === undefined || rawValue === null) {
            acc[field.name] = getInitialValue(field, currentUser);
            return acc;
        }

        if (field.type === 'json' || field.type === 'struct' || field.type === 'array') {
            acc[field.name] = typeof rawValue === 'string' ? rawValue : JSON.stringify(rawValue, null, 2);
            return acc;
        }

        if (field.type === 'boolean') {
            acc[field.name] = Boolean(rawValue);
            return acc;
        }

        if (field.type === 'relation') {
            acc[field.name] = isMultiRelationField(field)
                ? (Array.isArray(rawValue) ? rawValue : rawValue ? [rawValue] : [])
                : (rawValue ?? '');
            return acc;
        }

        acc[field.name] = rawValue;
        return acc;
    }, {});

    if (instance) {
        form.updated_at = instance.updated_at || '';
        form.created_at = instance.created_at || '';
    }

    return form;
}

export function buildPayloadFromForm(model, form) {
    const fields = Array.isArray(model?.fields) ? model.fields : [];
    const data = {};

    for (const field of fields) {
        // 数据状态为系统字段：编辑保存由后端统一重新标记为“有效”，前端不再回填/提交旧值。
        if (isStatusField(field)) {
            continue;
        }

        const value = form[field.name];

        switch (field.type) {
            case 'number':
            case 'float':
                data[field.name] = value === '' ? '' : Number(value);
                break;
            case 'boolean':
                if (isStatusField(field) && value === undefined) {
                    data[field.name] = true;
                    break;
                }
                data[field.name] = Boolean(value);
                break;
            case 'json': {
                const text = String(value || '').trim();
                data[field.name] = text ? JSON.parse(text) : {};
                break;
            }
            case 'array':
            case 'struct': {
                const text = String(value || '').trim();
                data[field.name] = text ? JSON.parse(text) : [];
                break;
            }
            case 'relation':
                data[field.name] = isMultiRelationField(field)
                    ? (Array.isArray(value) ? value : value ? [value] : [])
                    : (value || '');
                break;
            case 'date':
                data[field.name] = value ? String(value).slice(0, 10) : '';
                break;
            case 'datetime': {
                if (!value) {
                    data[field.name] = '';
                    break;
                }
                let text = String(value).trim().replace('T', ' ');
                if (/^\d{4}-\d{2}-\d{2}$/.test(text)) {
                    text += ' 00:00:00';
                } else if (/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/.test(text)) {
                    text += ':00';
                }
                data[field.name] = text;
                break;
            }
            default:
                data[field.name] = value;
                break;
        }
    }

    return data;
}

export function formatDisplayText(value, maxLength = 40) {
    if (value === undefined || value === null || value === '') {
        return '—';
    }

    if (Array.isArray(value)) {
        if (value.length === 0) {
            return '—';
        }
        const text = value.join('、');
        return text.length > Math.max(maxLength, 80) ? `${text.slice(0, Math.max(maxLength, 80))}...` : text;
    }

    const text = typeof value === 'string' ? value : String(value);
    return text.length > maxLength ? `${text.slice(0, maxLength)}...` : text;
}

export function getRelationOptionLabel(field, option) {
    const displayFieldName = String(field?.relation?.display_field || '').trim();
    const displayValue = displayFieldName ? option?.data?.[displayFieldName] : undefined;

    if (displayValue !== undefined && displayValue !== null && displayValue !== '') {
        return formatDisplayText(displayValue, 80);
    }

    return formatDisplayText(option?.label || option?.value || '', 80);
}

export function serializeStructuredValue(value) {
    if (value === undefined || value === null) return '';
    const renderEntry = (k, v) => `${k}: ${(v === '' || v === null || v === undefined) ? '-' : v}`;
    if (Array.isArray(value)) {
        return value.map(item => {
            if (item !== null && typeof item === 'object') {
                return Object.entries(item).map(([k, v]) => renderEntry(k, v)).join('\n');
            }
            return String(item);
        }).join('\n\n');
    }
    if (typeof value === 'object') {
        return Object.entries(value).map(([k, v]) => renderEntry(k, v)).join('\n');
    }
    return String(value);
}

export function parseStructuredValue(raw, fieldType) {
    if (raw === '' || raw === null || raw === undefined) {
        return fieldType === 'array' ? [] : {};
    }
    if (typeof raw !== 'string') return raw;
    const str = raw.trim();
    if (str === '') return fieldType === 'array' ? [] : {};
    if (str.startsWith('[') || str.startsWith('{')) {
        try {
            return JSON.parse(str);
        } catch {
            // fall through to friendly format
        }
    }
    const parseGroup = (block) => {
        const obj = {};
        block.split(/\n+/).forEach(line => {
            const idx = line.indexOf(':');
            if (idx === -1) return;
            const k = line.slice(0, idx).trim();
            let v = line.slice(idx + 1).trim();
            if (v === '-') v = '';
            if (k) obj[k] = v;
        });
        return obj;
    };
    if (fieldType === 'array') {
        return str.split(/\n\s*\n/).map(block => {
            const t = block.trim();
            if (!t) return null;
            if (t.includes(':')) return parseGroup(t);
            return t;
        }).filter(Boolean);
    }
    const blocks = str.split(/\n\s*\n/).map(b => b.trim()).filter(Boolean);
    const parsed = blocks.map(parseGroup);
    if (parsed.length === 1) return parsed[0];
    return parsed;
}

export function formatExcelDateCode(serial, isDateTime = false) {
    try {
        if (typeof XLSX !== 'undefined' && XLSX.SSF && XLSX.SSF.parse_date_code) {
            const parsed = XLSX.SSF.parse_date_code(serial);
            if (parsed && parsed.y && parsed.m && parsed.d) {
                const y = String(parsed.y).padStart(4, '0');
                const m = String(parsed.m).padStart(2, '0');
                const d = String(parsed.d).padStart(2, '0');
                if (isDateTime) {
                    const H = String(parsed.H || 0).padStart(2, '0');
                    const M = String(parsed.M || 0).padStart(2, '0');
                    const S = String(Math.floor(parsed.S || 0)).padStart(2, '0');
                    return `${y}-${m}-${d} ${H}:${M}:${S}`;
                }
                return `${y}-${m}-${d}`;
            }
        }
    } catch (e) {
    }
    return serial;
}

export function parseAndFormatAnyDate(val, isDateTime = false) {
    if (val === undefined || val === null || val === '') return '';
    if (val instanceof Date) {
        if (Number.isNaN(val.getTime())) return '';
        const y = String(val.getFullYear()).padStart(4, '0');
        const m = String(val.getMonth() + 1).padStart(2, '0');
        const d = String(val.getDate()).padStart(2, '0');
        if (isDateTime) {
            const h = String(val.getHours()).padStart(2, '0');
            const min = String(val.getMinutes()).padStart(2, '0');
            const s = String(val.getSeconds()).padStart(2, '0');
            return `${y}-${m}-${d} ${h}:${min}:${s}`;
        }
        return `${y}-${m}-${d}`;
    }

    const str = String(val).trim();
    if (!str) return '';

    // 1. Excel serial number (e.g. 45099, 45661, 44564)
    if (/^\d+(\.\d+)?$/.test(str) && !str.includes('-') && !str.includes('/')) {
        const num = Number(str);
        if (num >= 1000 && num <= 100000) {
            return formatExcelDateCode(num, isDateTime);
        }
    }

    // 2. YYYY/MM/DD or YYYY-MM-DD or YYYY.MM.DD (e.g. 2023/6/22, 2023-06-22, 2023/06/22 00:00:00)
    let m = str.match(/^(\d{4})[\/\.-](\d{1,2})[\/\.-](\d{1,2})(?:[\sT]+(\d{1,2}):(\d{1,2})(?::(\d{1,2}))?)?/);
    if (m) {
        const yyyy = m[1];
        const mm = String(Number(m[2])).padStart(2, '0');
        const dd = String(Number(m[3])).padStart(2, '0');
        if (isDateTime) {
            const hh = m[4] ? String(Number(m[4])).padStart(2, '0') : '00';
            const min = m[5] ? String(Number(m[5])).padStart(2, '0') : '00';
            const ss = m[6] ? String(Number(m[6])).padStart(2, '0') : '00';
            return `${yyyy}-${mm}-${dd} ${hh}:${min}:${ss}`;
        }
        return `${yyyy}-${mm}-${dd}`;
    }

    // 3. M/D/YY or MM/DD/YYYY or M/D/YYYY (e.g. 6/22/23, 7/2/24, 1/4/25, 06/22/2023)
    m = str.match(/^(\d{1,2})[\/\.-](\d{1,2})[\/\.-](\d{2,4})(?:[\sT]+(\d{1,2}):(\d{1,2})(?::(\d{1,2}))?)?/);
    if (m) {
        let yyyy = m[3];
        if (yyyy.length === 2) {
            const yNum = Number(yyyy);
            yyyy = String(yNum < 70 ? 2000 + yNum : 1900 + yNum);
        }
        const mm = String(Number(m[1])).padStart(2, '0');
        const dd = String(Number(m[2])).padStart(2, '0');
        if (isDateTime) {
            const hh = m[4] ? String(Number(m[4])).padStart(2, '0') : '00';
            const min = m[5] ? String(Number(m[5])).padStart(2, '0') : '00';
            const ss = m[6] ? String(Number(m[6])).padStart(2, '0') : '00';
            return `${yyyy}-${mm}-${dd} ${hh}:${min}:${ss}`;
        }
        return `${yyyy}-${mm}-${dd}`;
    }

    // 4. ISO or other parsable standard date string
    const d = new Date(str);
    if (!Number.isNaN(d.getTime())) {
        const yyyy = String(d.getFullYear()).padStart(4, '0');
        const mm = String(d.getMonth() + 1).padStart(2, '0');
        const dd = String(d.getDate()).padStart(2, '0');
        if (isDateTime) {
            const hh = String(d.getHours()).padStart(2, '0');
            const min = String(d.getMinutes()).padStart(2, '0');
            const ss = String(d.getSeconds()).padStart(2, '0');
            return `${yyyy}-${mm}-${dd} ${hh}:${min}:${ss}`;
        }
        return `${yyyy}-${mm}-${dd}`;
    }

    return str;
}

export function normalizeExcelCellDate(cell, headerName = '', fieldType = '') {
    if (!cell) return cell;

    const isDateTimeType = fieldType === 'datetime';
    const isDateType = fieldType === 'date';
    // 只有当模型字段明确是 date 或 datetime，或者未指定类型但表头含有日期/时间时才进行转换
    // 如果模型字段明确是 string / text，按用户配置以 YYYY-MM-DD 格式导入日期
    const looksLikeDateTime = isDateTimeType;
    const looksLikeDate = isDateType || isDateTimeType || /(?:日期|时间|date|time)/i.test(headerName);

    if (looksLikeDate) {
        let valToFormat = cell.v;
        if (typeof cell.v === 'number') {
            valToFormat = cell.v;
        } else if (cell.w !== undefined && cell.w !== null && cell.w !== '') {
            valToFormat = cell.w;
        }
        const formatted = parseAndFormatAnyDate(valToFormat, looksLikeDateTime);
        if (formatted) {
            cell.t = 's';
            cell.v = formatted;
            cell.w = formatted;
            return cell;
        }
    }

    return cell;
}

export function normalizeExcelDateValue(raw, isDateTime = false) {
    return parseAndFormatAnyDate(raw, isDateTime);
}

export function applyNumericTransform(value, transform, unit) {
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

export function getDisplayValue(field, value, relationOptionsMap = {}, instance, maxLengthOverride) {
    if (!field) return '—';

    if (field.type === 'relation' && field.relation?.auto_generated && instance) {
        const targetModelId = field.relation.model_id;
        const options = relationOptionsMap[`${field.name}_${targetModelId}`] || relationOptionsMap[targetModelId] || [];
        const optionMap = new Map(options.map((option) => [option.value, option]));

        // 反向字段自身就存了「对端实例 ID」：直接按它解析展示值，这才是用户填的那一侧。
        // 旧逻辑只按「对端正向字段里是否包含当前记录」反查，一旦对端还没镜像过来
        // （或对端选项没加载）就显示成 —，看起来像值丢了。
        const ownValues = (Array.isArray(value) ? value : [value]).filter((v) => v !== undefined && v !== null && v !== '');
        if (ownValues.length > 0) {
            const ownLabels = ownValues
                .map((item) => {
                    const option = optionMap.get(item);
                    // 选项未加载时占位，不先闪一串内部 ID。
                    return option ? getRelationOptionLabel(field, option) : '…';
                })
                .filter((item) => item && item !== '—');
            if (ownLabels.length > 0) {
                if (ownLabels.length <= 3) return ownLabels.join('、');
                return ownLabels.slice(0, 2).join('、') + ` 等${ownLabels.length}项`;
            }
        }

        // 历史数据可能只写在对端正向字段里（镜像失败/导入场景），回退到反查。
        const sourceFieldName = field.relation.source_field_name;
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
            // 选项尚未加载完（切模型/首次进入列表）时不要回退成内部 ID：
            // 那会让一行数据先闪一串 uuid 再变成显示名。统一占位为「…」。
            if (!option) return item === undefined || item === null || item === '' ? '' : '…';
            return getRelationOptionLabel(field, option);
        }).filter((item) => item && item !== '—');
        if (labels.length === 0) return '—';
        if (labels.length <= 3) return labels.join('、');
        return labels.slice(0, 2).join('、') + ` 等${labels.length}项`;
    }

    if (field.name === 'updated_at' || field.name === 'created_at') {
        return formatDateTime(value);
    }

    if (field.type === 'boolean') {
        if (isStatusField(field)) {
            return value ? '有效' : '无效';
        }
        return value ? '是' : '否';
    }

    if (field.type === 'json' || field.type === 'struct' || field.type === 'array') {
        return formatDisplayText(JSON.stringify(value), 80);
    }

    if (field.type === 'password') {
        return value ? '••••••' : '—';
    }

    if (field.type === 'file') {
        const file = parseFileFieldValue(value);
        return file ? file.name : '—';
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

export function getInstanceFieldValue(instance, field) {
    if (field?.name === 'updated_at') {
        return instance?.updated_at;
    }

    if (field?.name === 'created_at') {
        return instance?.created_at;
    }

    return instance?.data?.[field?.name];
}

export function getAvatarText(value) {
    const text = String(value || '').trim();
    if (!text) return 'NA';
    return Array.from(text)[0].toUpperCase();
}

export function getAvatarColor(seed) {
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

export function normalizeBadgeColor(color) {
    if (typeof color === 'string' && /^#[0-9a-fA-F]{6}$/.test(color)) {
        return color;
    }
    return '#6b7280';
}

export function getBadgeClassName(value) {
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

export function getColumnType(field) {
    if (field.type === 'file') return 'text';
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

export function getRelationFullText(field, value, relationOptionsMap = {}, instance) {
    if (field.type === 'relation' && field.relation?.auto_generated && instance) {
        const targetModelId = field.relation.model_id;
        const options = relationOptionsMap[`${field.name}_${targetModelId}`] || relationOptionsMap[targetModelId] || [];
        const optionMap = new Map(options.map((option) => [option.value, option]));

        // 与 getDisplayValue 一致：反向字段先按自身存的值解析（那是用户真正填的一侧），
        // 只有自身没值时再回退到对端正向字段的反查。
        const ownValues = (Array.isArray(value) ? value : [value]).filter((v) => v !== undefined && v !== null && v !== '');
        if (ownValues.length > 0) {
            const ownLabels = ownValues.map((item) => {
                const option = optionMap.get(item);
                // 这个是悬浮完整文本：选项未加载时返回空串，让调用方回退到
                // 已修正的 displayValue，而不是暴露内部 ID。
                return option ? getRelationOptionLabel(field, option) : '';
            }).filter(Boolean);
            if (ownLabels.length > 0) return ownLabels.join('、');
        }

        const sourceFieldName = field.relation.source_field_name;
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
            // 悬浮完整文本：选项未加载时返回空串，由调用方回退到 displayValue。
            if (!option) return '';
            return getRelationOptionLabel(field, option);
        }).filter((item) => item && item !== '—');
        return labels.join('、');
    }
    return '';
}

export function instanceHasFieldAlert(instance, field) {
    if (!instance || !field) return false;
    return Array.isArray(instance.field_alert_fields) && instance.field_alert_fields.includes(field.name);
}

export function renderFieldAlertIcon(field, instance) {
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

export function isFieldNullAlert(model, field) {
    if (!model || !model.null_alert || !field) return false;
    const alertFields = Array.isArray(model.null_alert_fields)
        ? model.null_alert_fields
        : (typeof model.null_alert_fields === 'string' ? (() => { try { return JSON.parse(model.null_alert_fields) || []; } catch { return []; } })() : []);
    return alertFields.includes(field.name);
}

export function renderFieldNullAlertIcon(field) {
    return (
        <span
            title={`字段「${field.label || field.name}」已配置空值告警`}
            style={{
                display: 'inline',
                whiteSpace: 'nowrap',
                color: 'rgb(249, 115, 22)',
                marginLeft: 4,
                fontSize: 12,
                flexShrink: 0
            }}
        >
            (<i className="bi bi-bell-fill" style={{fontSize: 12}}/>)
        </span>
    );
}

export function renderCellContent(field, value, instanceId, relationOptionsMap = {}, onExpandJson, instance, onRelationClick) {
    if (field.type === 'file') {
        return <FileFieldValue value={value}/>;
    }
    const displayValue = getDisplayValue(field, value, relationOptionsMap, instance);
    const fullDisplayValue = getDisplayValue(field, value, relationOptionsMap, instance, 9999);
    const columnType = getColumnType(field);
    const isJsonOrStruct = field.type === 'json' || field.type === 'struct' || field.type === 'array';
    const isExpandable = isJsonOrStruct || field.type === 'text';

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

    if (columnType === 'person' && displayValue !== '—') {
        const avatarColor = getAvatarColor(displayValue);
        if (field.type === 'relation' && onRelationClick) {
            const isAutoGen = !!field.relation?.auto_generated;
            let ids = [];
            let optionLabels = [];
            if (isAutoGen && instance) {
                const targetModelId = field.relation.model_id;
                const sourceFieldName = field.relation.source_field_name;
                const options = relationOptionsMap[`${field.name}_${targetModelId}`] || relationOptionsMap[targetModelId] || [];
                // 优先用反向字段自身存的值（用户从这一侧填的那份），与 getDisplayValue 保持一致
                const ownIds = (Array.isArray(value) ? value : (value ? [value] : []))
                    .filter((v) => v !== undefined && v !== null && v !== '');
                if (ownIds.length > 0) {
                    ids = ownIds;
                    optionLabels = ownIds.map((id) => {
                        const opt = options.find((o) => o.value === id);
                        return {id, label: opt ? getRelationOptionLabel(field, opt) : '…', data: opt?.data || {}};
                    });
                } else {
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
                }
            } else {
                ids = Array.isArray(value) ? value : (value ? [value] : []);
                const opts = relationOptionsMap[`${field.name}_${field.relation?.model_id}`] || relationOptionsMap[field.relation?.model_id] || [];
                optionLabels = ids.map((id) => {
                    const opt = opts.find((o) => o.value === id);
                    return {id, label: opt ? getRelationOptionLabel(field, opt) : '…', data: opt?.data || {}};
                });
            }
            if (ids.length === 1) {
                return (
                    <div className="instance-person-cell" style={{cursor: 'pointer'}} onClick={(e) => {
                        e.stopPropagation();
                        onRelationClick(field, ids[0]);
                    }}>
                        <span className={`instance-avatar avatar-${avatarColor}`}>{getAvatarText(displayValue)}</span>
                        <span className="instance-person-text" style={{color: 'var(--accent)'}}
                              title={displayValue}>{displayValue}</span>
                    </div>
                );
            }
            if (ids.length > 1) {
                const firstLabel = optionLabels[0]?.label || '…';
                return (
                    <div className="instance-person-cell"
                         style={{cursor: 'pointer', display: 'inline-flex', alignItems: 'center', gap: 6, minWidth: 0, maxWidth: '100%'}}
                         onClick={(e) => {
                             e.stopPropagation();
                             onRelationClick(field, ids[0], optionLabels);
                         }}>
                        <span className={`instance-avatar avatar-${avatarColor}`}
                              style={{width: 22, height: 22, fontSize: 10}}>{getAvatarText(firstLabel)}</span>
                        <span style={{fontSize: 12, color: 'var(--text)', minWidth: 0, flex: '0 1 auto', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}} title={displayValue}>{firstLabel}</span>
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
        return (
            <div className="instance-person-cell">
                <span className={`instance-avatar avatar-${avatarColor}`}>{getAvatarText(displayValue)}</span>
                <span className="instance-person-text" title={displayValue}>{displayValue}</span>
            </div>
        );
    }

    if (columnType === 'status') {
        const isInvalid = isStatusField(field) && !value;
        return (
            <span
                className={`instance-status-dot ${isInvalid || displayValue === '—' || displayValue === '否' ? 'is-offline' : 'is-online'}`}>
                <span className="instance-status-dot-core"/>
                <span title={String(value ?? '')}
                      style={{whiteSpace: 'nowrap', ...(isInvalid ? {color: '#ef4444', fontWeight: 500} : {})}}>
                    {displayValue}
                </span>
            </span>
        );
    }

    if (columnType === 'badge') {
        if (field.badge_style) {
            const badgeColor = normalizeBadgeColor(field.badge_color);
            const textColor = normalizeBadgeColor(field.badge_text_color || '#1f2937');
            return (
                <span className="instance-cell-text" title={fullDisplayValue} style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    padding: '1px 10px',
                    borderRadius: 6,
                    fontSize: 12,
                    fontWeight: 500,
                    whiteSpace: 'nowrap',
                    maxWidth: '100%',
                    color: textColor,
                    background: badgeColor,
                    border: '1px solid ' + badgeColor,
                }}>
                    {displayValue}
                </span>
            );
        }
        const badgeClass = getBadgeClassName(displayValue);
        return (
            <span className={`instance-table-badge ${badgeClass}`} title={displayValue}
                  style={{whiteSpace: 'nowrap'}}>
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
                <button className="btn btn-link btn-xs" onClick={() => onExpandJson(field, value)}>展开</button>
            </span>
        );
    }

    if (field.type === 'relation' && displayValue !== '—' && onRelationClick) {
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
                return {id, label: opt ? getRelationOptionLabel(field, opt) : '…', data: opt?.data || {}};
            });
        }
        const avatarColor = getAvatarColor(displayValue);
        if (ids.length > 1) {
            const firstLabel = optionLabels[0]?.label || displayValue;
            return (
                <div className="instance-person-cell" style={{cursor: 'pointer', minWidth: 0, maxWidth: '100%'}}
                     onClick={(e) => {
                         e.stopPropagation();
                         onRelationClick(field, ids[0], optionLabels);
                     }}>
                    <span
                        className={`instance-avatar avatar-${avatarColor}`}>{String(firstLabel || '').charAt(0).toUpperCase()}</span>
                    <span className="instance-person-text" style={{minWidth: 0, flex: '0 1 auto'}} title={displayValue}>{firstLabel}</span>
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

    if (field.type === 'relation' && displayValue !== '—') {
        const avatarColor = getAvatarColor(displayValue);
        return (
            <div className="instance-person-cell">
                <span
                    className={`instance-avatar avatar-${avatarColor}`}>{String(displayValue || '').charAt(0).toUpperCase()}</span>
                <span className="instance-person-text"
                      title={getRelationFullText(field, value, relationOptionsMap, instance) || displayValue}>{displayValue}</span>
            </div>
        );
    }

    if (field.ref_model?.model_id && displayValue !== '—') {
        const avatarColor = getAvatarColor(displayValue);
        const avatarChar = getAvatarText(displayValue);
        if (onRelationClick) {
            return (
                <div
                    className="instance-person-cell"
                    style={{cursor: 'pointer'}}
                    title={`${fullDisplayValue} (点击跳转至 ${field.ref_model.model_name || field.ref_model.model_id} 模型数据)`}
                    onClick={(e) => {
                        e.stopPropagation();
                        onRelationClick(field, value, null, true);
                    }}
                >
                    <span className={`instance-avatar avatar-${avatarColor}`}>{avatarChar}</span>
                    <span className="instance-person-text">
                        {displayValue}
                    </span>
                </div>
            );
        }
        return (
            <div className="instance-person-cell" title={fullDisplayValue}>
                <span className={`instance-avatar avatar-${avatarColor}`}>{avatarChar}</span>
                <span className="instance-person-text">{displayValue}</span>
            </div>
        );
    }

    return (
        <span className="instance-cell-text" title={fullDisplayValue}>
            {displayValue}
        </span>
    );
}

export const DT_PAD = (n) => String(n).padStart(2, '0');

export function parseDateTimeValue(val) {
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

export function buildDateTimeValue(sel, isDateTime) {
    const dateStr = `${sel.year}-${DT_PAD(sel.month)}-${DT_PAD(sel.day)}`;
    return isDateTime
        ? `${dateStr} ${DT_PAD(sel.hour)}:${DT_PAD(sel.minute)}:${DT_PAD(sel.second ?? 0)}`
        : dateStr;
}

export function DateTimePicker({type = 'date', value, onChange, disabled, placeholder}) {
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
                        {isDateTime && (
                            <span className="dt-picker-ok" onClick={() => setOpen(false)}>完成</span>
                        )}
                    </div>
                </div>
            )}
        </div>
    );
}

export function FilterFieldSearchSelect({value, options, onChange, placeholder = '-- 选择字段 --'}) {
    const [open, setOpen] = useState(false);
    const [searchText, setSearchText] = useState('');
    const [panelPos, setPanelPos] = useState({top: 0, left: 0, width: 220});
    const searchInputRef = useRef(null);
    const triggerRef = useRef(null);
    const panelRef = useRef(null);

    const updatePanelPos = () => {
        if (!triggerRef.current) return;
        const rect = triggerRef.current.getBoundingClientRect();
        const spaceBelow = window.innerHeight - rect.bottom;
        const panelHeight = 240;
        const top = spaceBelow < panelHeight && rect.top > panelHeight
            ? rect.top - panelHeight - 4
            : rect.bottom + 4;
        setPanelPos({
            top: Math.max(8, top),
            left: Math.max(8, Math.min(rect.left, window.innerWidth - 240)),
            width: Math.max(rect.width, 220)
        });
    };

    const handleToggle = () => {
        if (!open) {
            updatePanelPos();
            setOpen(true);
        } else {
            setOpen(false);
        }
    };

    useEffect(() => {
        if (!open) return;
        setSearchText('');
        const timer = setTimeout(() => searchInputRef.current && searchInputRef.current.focus(), 50);
        const handleScrollOrResize = () => updatePanelPos();
        const handleClickOutside = (e) => {
            if (
                triggerRef.current && !triggerRef.current.contains(e.target) &&
                panelRef.current && !panelRef.current.contains(e.target)
            ) {
                setOpen(false);
            }
        };
        document.addEventListener('mousedown', handleClickOutside);
        window.addEventListener('scroll', handleScrollOrResize, true);
        window.addEventListener('resize', handleScrollOrResize);
        return () => {
            clearTimeout(timer);
            document.removeEventListener('mousedown', handleClickOutside);
            window.removeEventListener('scroll', handleScrollOrResize, true);
            window.removeEventListener('resize', handleScrollOrResize);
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
        <div className="relation-dropdown-wrap" style={{flex: '1.4', minWidth: 140}}>
            <div
                ref={triggerRef}
                className={`relation-dropdown-trigger${open ? ' is-open' : ''}`}
                style={{minHeight: 30, height: 30, padding: '4px 8px', fontSize: 12}}
                onClick={handleToggle}
                title={displayText || undefined}
            >
                <span className={`relation-dropdown-trigger-text${displayText ? '' : ' is-placeholder'}`}>
                    {displayText || placeholder}
                </span>
                <span className="relation-dropdown-arrow">{open ? '▲' : '▼'}</span>
            </div>
            {open && createPortal(
                <div
                    ref={panelRef}
                    className="relation-dropdown-panel"
                    style={{
                        position: 'fixed',
                        top: panelPos.top,
                        left: panelPos.left,
                        width: panelPos.width,
                        maxHeight: 240,
                        zIndex: 100010,
                        boxShadow: '0 8px 24px rgba(0,0,0,0.25)'
                    }}
                >
                    <div className="relation-dropdown-search-wrap" style={{padding: '4px 6px'}}>
                        <input
                            ref={searchInputRef}
                            className="relation-dropdown-search"
                            type="text"
                            placeholder="输入字段搜索"
                            value={searchText}
                            onChange={(e) => setSearchText(e.target.value)}
                            onClick={(e) => e.stopPropagation()}
                            onKeyDown={(e) => e.stopPropagation()}
                            style={{padding: '4px 8px', fontSize: 12}}
                        />
                    </div>
                    <div
                        className="relation-dropdown-option is-clear"
                        style={{padding: '4px 8px', fontSize: 12}}
                        onClick={() => {
                            onChange('');
                            setOpen(false);
                        }}
                    >
                        -- 清空选择 --
                    </div>
                    {filteredOptions.length === 0 && (
                        <div className="relation-dropdown-option"
                             style={{color: 'var(--text-3)', cursor: 'default', padding: '4px 8px', fontSize: 12}}>
                            无匹配字段
                        </div>
                    )}
                    {filteredOptions.map((option) => (
                        <div
                            key={option.value}
                            className={`relation-dropdown-option${String(option.value) === String(value) ? ' is-checked' : ''}`}
                            style={{padding: '4px 8px', fontSize: 12}}
                            onClick={() => {
                                onChange(option.value);
                                setOpen(false);
                            }}
                            title={option.label}
                        >
                            {option.label}
                        </div>
                    ))}
                </div>,
                document.body
            )}
        </div>
    );
}

export function RefModelSearchSelect({value, options, onChange, disabled, loading, placeholder}) {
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

export function RelationSingleDropdown({value, options, field, onChange, disabled, loading}) {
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

export function RelationMultiDropdown({value, options, field, onChange, disabled, loading}) {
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

export function EnumColumnFilter({field, value, onChange}) {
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
