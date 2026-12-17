import React, {useState, useEffect, useCallback, useMemo} from 'react';
import {Navigate, useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getCmdbApiBase, getNavigationbarStyle} from '../config';
import {getStoredAuthToken} from '../api';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';

// ─── 各配置项的表单定义 ────────────────────────────────────────────────────────
// shape:
//   string    配置值本身是 JSON 字符串（PYTHON_PATH / PYTHON2_PATH）
//   fields    配置值是 JSON 对象，按 fields 渲染表单（保存时与原始对象合并，保留未知字段）
//   ways      配置值是 {"ways": [...]}（NOTIFICATION）
const FORM_SCHEMAS = {
    THINK_MODEL: {
        icon: 'bi bi-robot',
        shape: 'fields',
        fields: [
            {name: 'base_url', label: '接口地址 (base_url)', type: 'text', required: true, placeholder: 'https://dashscope.aliyuncs.com/compatible-mode/v1'},
            {name: 'api_key', label: 'API Key', type: 'password', placeholder: 'sk-...'},
            {name: 'model', label: '模型名称 (model)', type: 'text', required: true, placeholder: 'qwen-plus'},
            {name: 'temperature', label: 'Temperature（0~2）', type: 'number', step: 0.1, placeholder: '0.5'},
            {name: 'max_tokens', label: 'Max Tokens', type: 'number', placeholder: '4096'},
        ],
    },
    LOGIN_PAGE: {
        icon: 'bi bi-window-sidebar',
        shape: 'fields',
        fields: [
            {name: 'brand_title', label: '登录页品牌标题', type: 'text', placeholder: 'CMDB平台'},
            {name: 'index_title', label: '系统标题（浏览器标签）', type: 'text', placeholder: 'CMDB平台'},
            {name: 'brand_subtitle', label: '品牌副标题', type: 'text', placeholder: 'CMDB平台'},
            {name: 'brand_badge', label: '品牌 Logo 路径', type: 'image', placeholder: './config/imgs/logo.jpg 或上传图片'},
            {name: 'brand_icon', label: '图标路径', type: 'image', placeholder: './config/imgs/logo.jpg 或上传图片'},
            {name: 'ai_avatar', label: 'AI 头像路径', type: 'image', placeholder: './config/imgs/ai.png 或上传图片'},
            {name: 'redirect_after_login', label: '登录后跳转路径', type: 'text', placeholder: '/'},
            {name: 'enable_registration', label: '开启注册功能', type: 'boolean'},
            {name: 'login_mode', label: '登录方式显示', type: 'select', options: [
                {value: 'all', label: 'all · 普通登录与方舟登录'},
                {value: 'common', label: 'common · 仅普通登录'},
                {value: 'ark', label: 'ark · 仅方舟登录'},
            ]},
        ],
    },
    ARK: {
        icon: 'bi bi-shield-lock',
        shape: 'fields',
        fields: [
            {name: 'enabled', label: '启用方舟登录', type: 'boolean'},
            {name: 'base_url', label: '方舟认证服务地址 (base_url)', type: 'text', placeholder: 'http://ark.example.com:8080'},
            {name: 'login_path', label: '账密认证接口路径 (login_path)', type: 'text', placeholder: 'login'},
            {name: 'timeout_sec', label: '请求超时（秒）', type: 'number', placeholder: '10'},
            {name: 'auto_create_user', label: '首次登录自动创建同名本地用户', type: 'boolean'},
            {name: 'default_email_domain', label: '默认邮箱域名（可选）', type: 'text', placeholder: 'example.com'},
        ],
    },
    NOTIFICATION: {
        icon: 'bi bi-bell',
        shape: 'ways',
        options: ['邮件通知', '企业微信', '飞书通知', '钉钉通知', 'Webhook'],
    },
    PYTHON_PATH: {
        icon: 'bi bi-filetype-py',
        shape: 'string',
        placeholder: 'python3 或 /usr/local/bin/python3.11',
    },
    PYTHON2_PATH: {
        icon: 'bi bi-filetype-py',
        shape: 'string',
        placeholder: 'python2 或完整路径',
    },
    FEISHU: {
        icon: 'bi bi-chat-dots',
        shape: 'fields',
        fields: [
            {name: 'app_id', label: 'App ID', type: 'text', placeholder: 'cli_xxx'},
            {name: 'app_secret', label: 'App Secret', type: 'password', placeholder: '自建应用凭证'},
            {name: 'receive_id_type', label: '接收方类型', type: 'select', options: [
                {value: 'chat_id', label: 'chat_id · 群聊'},
                {value: 'open_id', label: 'open_id · 用户'},
                {value: 'user_id', label: 'user_id · 用户'},
            ]},
            {name: 'receive_id', label: '接收方 ID（逗号分隔多个）', type: 'text', placeholder: 'oc_xxx,oc_yyy'},
        ],
    },
    OPS_WORKORDER: {
        icon: 'bi bi-clipboard2-check',
        shape: 'fields',
        fields: [
            {name: 'feishu_receive_id_type', label: '审批人接收方类型', type: 'select', options: [
                {value: 'open_id', label: 'open_id · 用户（推荐）'},
                {value: 'user_id', label: 'user_id · 用户'},
                {value: 'chat_id', label: 'chat_id · 审批群聊'},
            ]},
            {name: 'feishu_approver_ids', label: '审批人飞书 ID（逗号分隔多个）', type: 'text', placeholder: 'ou_xxxx 或 oc_xxxx（飞书开放平台-工具箱-通过手机号获取 ID）'},
            {name: 'cmdb_base_url', label: 'CMDB 访问地址（审批卡片跳转链接前缀）', type: 'text', placeholder: 'http://10.x.x.x:8080'},
            {name: 'cmdb_approver_usernames', label: 'CMDB 审批人用户名（逗号分隔，留空=仅管理员可审批）', type: 'text', placeholder: 'zhangsan,lisi'},
            {name: 'firewall_model_id', label: '防火墙模型（model_id 或模型ID，留空自动发现「防火墙」模型）', type: 'text', placeholder: 'FIREWALL'},
            {name: 'fortigate_token', label: '兜底 API Token（模型实例未配 token 字段时使用）', type: 'password', placeholder: '建议优先在模型实例上配置各设备专属 Token'},
            {name: 'fortigate_proxy', label: '兜底代理（模型实例未配代理时全局使用）', type: 'text', placeholder: 'http://127.0.0.1:7897，可留空'},
            {name: 'fortigate_base_url', label: '默认设备地址（仅防火墙模型不存在时兜底）', type: 'text', placeholder: 'http://10.105.16.209:8777'},
            {name: 'fortigate_name', label: '默认设备展示名', type: 'text', placeholder: 'FortiGate 测试环境'},
            {name: 'fortigate_timeout', label: '防火墙 API 超时（秒）', type: 'number', placeholder: '15'},
        ],
    },
};

const SOURCE_BADGES = {
    page: {label: '页面维护', color: '#10b981'},
    synced: {label: '存量(文件同步)', color: 'var(--text-3)'},
    empty: {label: '未配置', color: '#f59e0b'},
};

// 敏感字段在卡片摘要中脱敏展示（编辑弹窗仍显示真实值）
function maskSecret(s) {
    if (!s) return '';
    if (s.length <= 8) return '****';
    return s.slice(0, 4) + '****' + s.slice(-4);
}

function summarize(key, value) {
    if (value === null || value === undefined) return '未配置';
    switch (key) {
        case 'THINK_MODEL':
            return value.model ? `${value.model} @ ${value.base_url || '-'}` : '未配置';
        case 'LOGIN_PAGE':
            return [value.brand_title, value.index_title].filter(Boolean).join(' / ') || '默认品牌';
        case 'NOTIFICATION':
            return (value.ways && value.ways.length) ? value.ways.join('、') : '未启用任何通知方式';
        case 'ARK':
            return value.enabled
                ? `已启用 · ${value.base_url || '未填写认证服务地址'}`
                : '未启用';
        case 'PYTHON_PATH':
        case 'PYTHON2_PATH':
            return String(value);
        case 'FEISHU':
            return value.app_id ? `${value.app_id}（${value.receive_id_type || '-'}: ${value.receive_id || '-'}）` : '未配置';
        case 'OPS_WORKORDER': {
            if (!value || typeof value !== 'object') return '未配置';
            const fw = value.firewall_model_id ? `模型: ${value.firewall_model_id}` : '模型: 自动发现';
            return [
                value.feishu_approver_ids ? `审批人: ${value.feishu_approver_ids}` : '飞书审批人未配置',
                fw,
                value.cmdb_base_url ? `跳转: ${value.cmdb_base_url}` : '跳转地址未配置',
                value.fortigate_token ? '已配兜底Token' : '无兜底Token',
            ].join(' | ');
        }
        default:
            return JSON.stringify(value);
    }
}

// value → 表单 state
function toForm(key, value) {
    const schema = FORM_SCHEMAS[key];
    if (!schema) return {};
    if (schema.shape === 'string') {
        return {__str__: typeof value === 'string' ? value : ''};
    }
    if (schema.shape === 'ways') {
        return {__ways__: Array.isArray(value?.ways) ? value.ways : []};
    }
    const src = value && typeof value === 'object' ? value : {};
    const form = {};
    schema.fields.forEach(f => {
        if (f.type === 'boolean') form[f.name] = src[f.name] === true;
        else if (f.type === 'number') form[f.name] = src[f.name] === undefined || src[f.name] === null ? '' : String(src[f.name]);
        else form[f.name] = src[f.name] === undefined || src[f.name] === null ? '' : String(src[f.name]);
    });
    return form;
}

// 表单 state → value（fields 类型与原始对象合并，保留表单未覆盖的历史字段）
function fromForm(key, form, original) {
    const schema = FORM_SCHEMAS[key];
    if (schema.shape === 'string') return form.__str__ ?? '';
    if (schema.shape === 'ways') return {ways: form.__ways__ || []};
    const merged = (original && typeof original === 'object') ? {...original} : {};
    schema.fields.forEach(f => {
        const v = form[f.name];
        if (f.type === 'boolean') merged[f.name] = v === true;
        else if (f.type === 'number') merged[f.name] = v === '' || v === null ? undefined : Number(v);
        else merged[f.name] = typeof v === 'string' ? v.trim() : '';
    });
    Object.keys(merged).forEach(k => {
        if (merged[k] === undefined) delete merged[k];
    });
    return merged;
}

const inputStyle = {
    width: '100%', padding: '8px 12px', borderRadius: 6,
    border: '1px solid var(--border-2)', background: 'var(--surface-2)',
    color: 'var(--text)', fontSize: 14, boxSizing: 'border-box',
};
const labelStyle = {display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6};

// 品牌图片字段：手填路径 + 上传图片 + 预览。非图片路径（如 emoji/文字）仍可手填，仅不显示预览。
function BrandImageField({value, placeholder, uploading, onChange, onUpload}) {
    const inputRef = React.useRef(null);
    const raw = String(value || '').trim();
    const isImage = /\.(png|jpe?g|gif|svg|ico|webp|bmp)(\?.*)?$/i.test(raw);
    const previewSrc = raw.replace(/^\.\//, '/');
    return (
        <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
            <div style={{display: 'flex', gap: 8, alignItems: 'flex-start'}}>
                <div style={{
                    width: 56, height: 56, flexShrink: 0, borderRadius: 8,
                    border: '1px solid var(--border-2)', background: 'var(--bg-2)',
                    display: 'flex', alignItems: 'center', justifyContent: 'center', overflow: 'hidden',
                }}>
                    {isImage ? (
                        <img src={previewSrc} alt="预览" style={{width: '100%', height: '100%', objectFit: 'contain'}}
                             onError={e => { e.currentTarget.style.display = 'none'; }}/>
                    ) : (
                        <i className="bi bi-image" style={{fontSize: 22, color: 'var(--text-3)'}}/>
                    )}
                </div>
                <div style={{flex: 1, minWidth: 0}}>
                    <input value={raw} onChange={e => onChange(e.target.value)}
                           placeholder={placeholder} style={{...inputStyle, width: '100%'}}/>
                    <div style={{display: 'flex', alignItems: 'center', gap: 8, marginTop: 8}}>
                        <input ref={inputRef} type="file"
                               accept="image/png,image/jpeg,image/gif,image/svg+xml,image/x-icon,image/webp,image/bmp"
                               style={{display: 'none'}}
                               onChange={e => { const f = e.target.files?.[0]; if (f) onUpload(f); e.target.value = ''; }}/>
                        <button type="button" className="idc-btn"
                                disabled={uploading}
                                onClick={() => inputRef.current?.click()}>
                            <i className={`bi ${uploading ? 'bi-arrow-repeat spin' : 'bi-upload'}`}/>
                            {uploading ? '上传中...' : '上传图片'}
                        </button>
                        <span style={{fontSize: 12, color: 'var(--text-3)'}}>支持 png/jpg/gif/svg/ico/webp/bmp，≤10MB</span>
                    </div>
                </div>
            </div>
        </div>
    );
}

// 通用字段控件：账号/密码/数字/下拉/图片/布尔，供各配置表单复用。
function FieldControl({field: f, value, onChange, uploading, onUpload}) {
    if (f.type === 'boolean') {
        return (
            <label style={{display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, cursor: 'pointer'}}>
                <input type="checkbox" checked={value === true} onChange={e => onChange(e.target.checked)}/>
                {f.label}
            </label>
        );
    }
    return (
        <div>
            <label style={labelStyle}>{f.label}{f.required && <span style={{color: '#ef4444'}}> *</span>}</label>
            {f.type === 'image' ? (
                <BrandImageField
                    value={value || ''}
                    placeholder={f.placeholder || ''}
                    uploading={!!uploading}
                    onChange={onChange}
                    onUpload={onUpload}
                />
            ) : f.type === 'select' ? (
                <select value={value || ''} onChange={e => onChange(e.target.value)} className="syscfg-select">
                    <option value="">未设置</option>
                    {f.options.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
                </select>
            ) : (
                <input type={f.type === 'password' ? 'password' : (f.type === 'number' ? 'number' : 'text')}
                       step={f.step}
                       value={value ?? ''}
                       onChange={e => onChange(e.target.value)}
                       placeholder={f.placeholder || ''}
                       style={inputStyle}/>
            )}
        </div>
    );
}

export default function SystemConfigManagement() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const [cmdbBase, setCmdbBase] = useState('');
    const [items, setItems] = useState([]);
    const [loading, setLoading] = useState(true);
    const [noPermission, setNoPermission] = useState(null);
    const [canUpdate, setCanUpdate] = useState(false);
    const [editing, setEditing] = useState(null);   // {key, name, original, form}
    const [uploadingField, setUploadingField] = useState(null); // 正在上传的图片字段名
    const [saving, setSaving] = useState(false);
    const [notice, setNotice] = useState(null);     // {type: 'ok'|'err', text}
    // 导航模式决定卡片列数：launchpad 全宽显示 5 列；sidebar 有侧边栏占宽显示 4 列
    const navStyle = getNavigationbarStyle();

    useEffect(() => {
        setCmdbBase(getCmdbApiBase());
    }, []);

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {'Authorization': `Bearer ${t}`} : {};
    };

    const fetchItems = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/system-configs`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                setItems(data.items || []);
            }
        } catch (err) {
            console.error('fetch system configs:', err);
        }
    }, [cmdbBase]);

    useEffect(() => {
        if (cmdbBase) {
            setLoading(true);
            fetchItems().finally(() => setLoading(false));

            const token = getStoredAuthToken();
            const headers = token ? {Authorization: `Bearer ${token}`} : {};
            (async () => {
                try {
                    const [readRes, updateRes] = await Promise.all([
                        fetch(`${cmdbBase}/api/check-permission?resource_type=system-config&resource_id=*&permission=system-config:read`, {headers}),
                        fetch(`${cmdbBase}/api/check-permission?resource_type=system-config&resource_id=*&permission=system-config:update`, {headers}),
                    ]);
                    const [read, update] = await Promise.all([readRes.json(), updateRes.json()]);
                    setNoPermission(!read.allowed);
                    setCanUpdate(update.allowed);
                } catch {
                    setNoPermission(true);
                }
            })();
        }
    }, [cmdbBase, fetchItems]);

    const openEdit = (item) => {
        const schema = FORM_SCHEMAS[item.key];
        if (!schema) return;
        if (item.combo) {
            // Python 合并卡：一张表单同时维护 PYTHON_PATH / PYTHON2_PATH
            setEditing({
                key: item.key,
                combo: true,
                name: item.name,
                keys: item.sub.map(s => ({key: s.key, label: s.name, current: typeof s.value === 'string' ? s.value : ''})),
                form: Object.fromEntries(item.sub.map(s => [s.key, typeof s.value === 'string' ? s.value : ''])),
            });
            setNotice(null);
            return;
        }
        const arkItem = items.find(i => i.key === 'ARK');
        setEditing({
            key: item.key,
            name: item.name,
            original: item.value,
            form: toForm(item.key, item.value),
            // 登录方式选择方舟时，方舟登录配置同一张表单里维护（保存时先写 ARK 再写 LOGIN_PAGE）
            ...(item.key === 'LOGIN_PAGE' ? {
                arkOriginal: arkItem ? arkItem.value : null,
                arkForm: toForm('ARK', arkItem ? arkItem.value : null),
            } : {}),
        });
        setNotice(null);
    };

    const setField = (name, v) => setEditing(p => ({...p, form: {...p.form, [name]: v}}));
    const setArkField = (name, v) => setEditing(p => ({...p, arkForm: {...(p.arkForm || {}), [name]: v}}));

    // 上传品牌图片：成功后把返回的 URL 直接回填到对应字段（与手填路径等价）。
    const uploadBrandImage = async (field, file) => {
        if (!cmdbBase || !file) return;
        setUploadingField(field);
        setNotice(null);
        try {
            const form = new FormData();
            form.append('file', file, file.name);
            const resp = await fetch(`${cmdbBase}/api/brand-images/upload`, {
                method: 'POST',
                headers: authHeaders(),
                body: form,
            });
            const data = await resp.json().catch(() => ({}));
            if (!resp.ok || !data.url) {
                setNotice({type: 'err', text: data.error || '图片上传失败'});
                return;
            }
            setField(field, data.url);
            setNotice({type: 'ok', text: '图片已上传，记得点击「保存并生效」'});
        } catch (err) {
            setNotice({type: 'err', text: '图片上传失败: ' + err.message});
        } finally {
            setUploadingField(null);
        }
    };

    const toggleWay = (way) => setEditing(p => {
        const ways = p.form.__ways__ || [];
        return {...p, form: {...p.form, __ways__: ways.includes(way) ? ways.filter(x => x !== way) : [...ways, way]}};
    });

    // Python3 / Python2 解释器路径合并为一张「Python 解释器路径」卡片展示与编辑
    const displayItems = useMemo(() => {
        const byKey = {};
        items.forEach(i => { byKey[i.key] = i; });
        const rank = {empty: 0, synced: 1, page: 2};
        const out = [];
        items.forEach(item => {
            if (item.key === 'NAVIGATIONBAR_STYLE') return; // 不在配置管理页展示「导航栏样式」卡片（改由个人设置控制）
            if (item.key === 'ARK') return; // 方舟登录配置并入「登录页面品牌」表单，不再单独展示卡片
            if (item.key === 'PYTHON2_PATH') return; // 并入 PYTHON_PATH 卡片
            if (item.key === 'PYTHON_PATH' && byKey.PYTHON2_PATH) {
                const p2 = byKey.PYTHON2_PATH;
                out.push({
                    ...item,
                    name: 'Python 解释器路径',
                    description: '服务端执行脚本（工具/调试/编排/巡检/监控）使用的 python3、python2 解释器；保存后立即生效',
                    source: rank[item.source] >= rank[p2.source] ? item.source : p2.source,
                    updated_at: [item.updated_at, p2.updated_at].filter(Boolean).sort().pop() || '',
                    combo: true,
                    sub: [item, p2],
                });
                return;
            }
            out.push(item);
        });
        return out;
    }, [items]);

    const save = async () => {
        if (!editing) return;
        setSaving(true);
        setNotice(null);
        try {
            if (editing.combo) {
                // 只提交有变化且非空的键；留空 = 保持该项现状（清空请走「清空恢复默认」）
                const changed = editing.keys
                    .map(k => ({key: k.key, value: String(editing.form[k.key] || '').trim(), old: k.current}))
                    .filter(k => k.value && k.value !== k.old);
                if (!changed.length) {
                    setEditing(null);
                    return;
                }
                for (const c of changed) {
                    const resp = await fetch(`${cmdbBase}/api/system-configs/${c.key}`, {
                        method: 'PUT',
                        headers: {'Content-Type': 'application/json', ...authHeaders()},
                        body: JSON.stringify({value: c.value}),
                    });
                    const data = await resp.json().catch(() => ({}));
                    if (!resp.ok) {
                        setNotice({type: 'err', text: `${c.key} 保存失败: ${data.error || resp.status}`});
                        return;
                    }
                }
                setEditing(null);
                setNotice({type: 'ok', text: `「${editing.name}」已保存并即时生效，无需重启服务`});
                fetchItems();
                return;
            }
            // 登录方式里同时维护方舟配置：必须先保存 ARK，再保存 LOGIN_PAGE
            // （后端在 login_mode=ark 时要求方舟已启用，否则会拒绝保存）。
            if (editing.key === 'LOGIN_PAGE') {
                const mode = editing.form.login_mode || 'all';
                const needArk = mode === 'ark' || mode === 'all';
                if (mode === 'ark') {
                    const ark = editing.arkForm || {};
                    const baseURL = String(ark.base_url || '').trim();
                    if (ark.enabled !== true || !baseURL) {
                        setNotice({type: 'err', text: '选择「仅方舟登录」时必须勾选「启用方舟登录」并填写方舟认证服务地址'});
                        return;
                    }
                }
                if (needArk) {
                    const arkValue = fromForm('ARK', editing.arkForm || {}, editing.arkOriginal);
                    const arkResp = await fetch(`${cmdbBase}/api/system-configs/ARK`, {
                        method: 'PUT',
                        headers: {'Content-Type': 'application/json', ...authHeaders()},
                        body: JSON.stringify({value: arkValue}),
                    });
                    const arkData = await arkResp.json().catch(() => ({}));
                    if (!arkResp.ok) {
                        setNotice({type: 'err', text: '方舟登录配置保存失败: ' + (arkData.error || arkResp.status)});
                        return;
                    }
                }
            }
            const value = fromForm(editing.key, editing.form, editing.original);
            const resp = await fetch(`${cmdbBase}/api/system-configs/${editing.key}`, {
                method: 'PUT',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({value}),
            });
            const data = await resp.json().catch(() => ({}));
            if (!resp.ok) {
                setNotice({type: 'err', text: data.error || '保存失败'});
                return;
            }
            setEditing(null);
            setNotice({type: 'ok', text: `「${editing.name}」已保存并即时生效，无需重启服务`});
            fetchItems();
        } catch (err) {
            setNotice({type: 'err', text: '保存失败: ' + err.message});
        } finally {
            setSaving(false);
        }
    };

    const resetConfig = async (item) => {
        if (!confirm(`确定清空「${item.name}」吗？\n清空后该配置恢复系统内置默认值（AI/飞书类功能在未重新配置前不可用），并可在页面重新配置。`)) return;
        setNotice(null);
        try {
            const keys = item.combo ? item.sub.map(s => s.key) : [item.key];
            for (const k of keys) {
                const resp = await fetch(`${cmdbBase}/api/system-configs/${k}/reset`, {
                    method: 'POST',
                    headers: authHeaders(),
                });
                const data = await resp.json().catch(() => ({}));
                if (!resp.ok) {
                    setNotice({type: 'err', text: `${k} 清空失败: ${data.error || resp.status}`});
                    return;
                }
            }
            setNotice({type: 'ok', text: `「${item.name}」已清空，恢复系统内置默认值`});
            fetchItems();
        } catch (err) {
            setNotice({type: 'err', text: '清空失败: ' + err.message});
        }
    };

    const handleLogout = async () => {
        await logout();
    };

    if (!user) return <Navigate to="/login" replace/>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="配置管理"
                    subtitle="系统配置在线维护"
                    brandIcon="bi bi-sliders2"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat">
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
                title="配置管理"
                subtitle="系统配置在线维护"
                brandIcon="bi bi-sliders2"
                message="您没有访问配置管理的权限，请联系管理员"
                returnPath="/platform-config"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
        );
    }

    const renderEditBody = () => {
        if (!editing) return null;
        if (editing.combo) {
            return (
                <div style={{display: 'flex', flexDirection: 'column', gap: 14}}>
                    {editing.keys.map(k => (
                        <div key={k.key}>
                            <label style={labelStyle}>{k.label}</label>
                            <input value={editing.form[k.key] || ''}
                                   onChange={e => setField(k.key, e.target.value)}
                                   placeholder={k.key === 'PYTHON_PATH' ? 'python3 或 /usr/local/bin/python3.11' : 'python2 或完整路径'}
                                   style={inputStyle}/>
                        </div>
                    ))}
                    <p style={{fontSize: 12, color: 'var(--text-3)', margin: 0}}>
                        <i className="bi bi-info-circle"/> 留空表示保持该项现状不变；如需清除并恢复内置默认（python3 / python2），请用卡片上的「清空恢复默认」。
                    </p>
                </div>
            );
        }
        const schema = FORM_SCHEMAS[editing.key];
        if (schema.shape === 'string') {
            if (schema.stringType === 'select') {
                return (
                    <div>
                        <label style={labelStyle}>配置值</label>
                        <select value={editing.form.__str__ || ''}
                                onChange={e => setField('__str__', e.target.value)}
                                className="syscfg-select">
                            <option value="">请选择</option>
                            {schema.options.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
                        </select>
                    </div>
                );
            }
            return (
                <div>
                    <label style={labelStyle}>配置值</label>
                    <input value={editing.form.__str__ || ''}
                           onChange={e => setField('__str__', e.target.value)}
                           placeholder={schema.placeholder || ''}
                           style={inputStyle}/>
                </div>
            );
        }
        if (schema.shape === 'ways') {
            const ways = editing.form.__ways__ || [];
            return (
                <div style={{display: 'flex', flexWrap: 'wrap', gap: 8}}>
                    {schema.options.map(w => (
                        <label key={w} style={{
                            display: 'inline-flex', alignItems: 'center', gap: 6,
                            padding: '6px 12px', borderRadius: 6, cursor: 'pointer', fontSize: 13,
                            border: '1px solid var(--border-2)',
                            background: ways.includes(w) ? 'var(--accent-bg)' : 'transparent',
                        }}>
                            <input type="checkbox" checked={ways.includes(w)} onChange={() => toggleWay(w)}/>
                            {w}
                        </label>
                    ))}
                </div>
            );
        }
        return (
            <div style={{display: 'flex', flexDirection: 'column', gap: 14}}>
                {schema.fields.map(f => (
                    <div key={f.name}>
                        <FieldControl
                            field={f}
                            value={editing.form[f.name]}
                            onChange={v => setField(f.name, v)}
                            uploading={uploadingField === f.name}
                            onUpload={file => uploadBrandImage(f.name, file)}
                        />
                    </div>
                ))}
                {editing.key === 'LOGIN_PAGE' && (
                    <div style={{marginTop: 4, paddingTop: 14, borderTop: '1px dashed var(--border-2)'}}>
                        <div style={{fontSize: 13, fontWeight: 600, marginBottom: 4}}>
                            <i className="bi bi-shield-lock"/> 方舟登录配置
                            {editing.form.login_mode === 'ark' && <span style={{color: '#ef4444'}}> *</span>}
                        </div>
                        <p style={{fontSize: 12, color: 'var(--text-3)', margin: '0 0 12px'}}>
                            {editing.form.login_mode === 'ark'
                                ? '当前为「仅方舟登录」：必须启用方舟登录并填写认证服务地址，否则平台将没有可用的登录入口。'
                                : editing.form.login_mode === 'common'
                                    ? '当前为「仅普通登录」，方舟入口不会展示；需要时把登录方式改为 all 并启用方舟。'
                                    : '登录页会同时展示方舟登录入口；不需要时可不启用，留空即可。'}
                        </p>
                        <div style={{display: 'flex', flexDirection: 'column', gap: 14}}>
                            {FORM_SCHEMAS.ARK.fields.map(f => (
                                <div key={`ark-${f.name}`}>
                                    <FieldControl
                                        field={f}
                                        value={(editing.arkForm || {})[f.name]}
                                        onChange={v => setArkField(f.name, v)}
                                    />
                                </div>
                            ))}
                        </div>
                    </div>
                )}
            </div>
        );
    };

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="配置管理"
                subtitle="系统配置在线维护"
                brandIcon="bi bi-sliders2"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content wrap-flat">
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    overflow: 'hidden',
                    display: 'flex',
                    flexDirection: 'column',
                    flex: 1,
                    minHeight: 0,
                }}>
                    <div style={{
                        flexShrink: 0,
                        display: 'flex',
                        alignItems: 'center',
                        padding: '10px 20px',
                        gap: 16,
                        borderBottom: '1px solid var(--border-2)'
                    }}>
                        <h2 style={{margin: 0, fontSize: 15, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8}}>
                            <i className="bi bi-sliders2"/> 配置管理
                        </h2>
                    </div>

                    {notice && (
                        <div style={{
                            margin: '12px 20px 0', padding: '8px 14px', borderRadius: 8, fontSize: 13,
                            background: notice.type === 'ok' ? 'rgba(16,185,129,.1)' : 'rgba(239,68,68,.1)',
                            color: notice.type === 'ok' ? '#10b981' : '#ef4444',
                            border: `1px solid ${notice.type === 'ok' ? 'rgba(16,185,129,.3)' : 'rgba(239,68,68,.3)'}`,
                            display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12,
                        }}>
                            <span><i className={`bi ${notice.type === 'ok' ? 'bi-check-circle' : 'bi-exclamation-circle'}`}/> {notice.text}</span>
                            <button className="modal-close" style={{position: 'static'}} onClick={() => setNotice(null)}>&times;</button>
                        </div>
                    )}

                    {loading ? (
                        <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                            <i className="bi bi-arrow-repeat spin"/> 加载中...
                        </div>
                    ) : (
                        <div style={{padding: 20, overflowY: 'auto', flex: 1, minHeight: 0}}>
                            <div style={{
                                display: 'grid',
                                gridTemplateColumns: navStyle === 'launchpad' ? 'repeat(5, 1fr)' : 'repeat(4, 1fr)',
                                gap: 12,
                            }}>
                                {displayItems.map(item => {
                                    const schema = FORM_SCHEMAS[item.key];
                                    if (!schema) return null;
                                    const badge = SOURCE_BADGES[item.source] || SOURCE_BADGES.empty;
                                    const showBadge = item.source === 'page' || item.source === 'empty';
                                    const summaryText = item.combo ? null : (() => {
                                        try {
                                            const v = item.value;
                                            if (item.key === 'FEISHU' && v && typeof v === 'object') {
                                                return {...v, app_secret: v.app_secret ? maskSecret(v.app_secret) : ''};
                                            }
                                            if (item.key === 'THINK_MODEL' && v && typeof v === 'object') {
                                                return {...v, api_key: v.api_key ? maskSecret(v.api_key) : ''};
                                            }
                                            return v;
                                        } catch { return null; }
                                    })();
                                    return (
                                        <div key={item.key} style={{
                                            background: 'var(--surface-2)',
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 8,
                                            padding: 12,
                                            display: 'flex',
                                            flexDirection: 'column',
                                            gap: 6,
                                        }}>
                                            <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                <i className={schema.icon} style={{fontSize: 18, color: 'var(--text-2)'}}/>
                                                <span style={{fontSize: 14, fontWeight: 600, flex: 1}}>{item.name}</span>
                                                {showBadge && (
                                                    <span style={{
                                                        fontSize: 11, padding: '1px 8px', borderRadius: 10,
                                                        color: badge.color, border: `1px solid ${badge.color}`,
                                                    }}>{badge.label}</span>
                                                )}
                                            </div>
                                            <code style={{
                                                fontSize: 11, color: 'var(--text-3)',
                                                background: 'transparent', padding: 0,
                                            }}>{item.combo ? item.sub.map(s => s.key).join(' · ') : item.key}</code>
                                            {item.combo ? (
                                                <div style={{fontSize: 12, color: 'var(--text-2)', minHeight: 20, wordBreak: 'break-all'}}>
                                                    {item.sub.map(s => (
                                                        <div key={s.key} style={{whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}
                                                             title={`${s.name}：${summarize(s.key, s.value)}`}>
                                                            {s.key === 'PYTHON_PATH' ? 'python3' : 'python2'}：{summarize(s.key, s.value)}
                                                        </div>
                                                    ))}
                                                </div>
                                            ) : (
                                            <div style={{
                                                fontSize: 12, color: 'var(--text-2)', minHeight: 20, wordBreak: 'break-all',
                                                display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden',
                                            }} title={summarize(item.key, summaryText)}>
                                                {summarize(item.key, summaryText)}
                                            </div>
                                            )}
                                            <div style={{fontSize: 11, color: 'var(--text-3)'}} title={item.description}>
                                                {item.description && item.description.length > 26 ? item.description.slice(0, 26) + '…' : item.description}
                                            </div>
                                            {item.updated_at && (
                                                <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 2}}>
                                                    <i className="bi bi-clock-history"/> 更新于 {new Date(item.updated_at).toLocaleString()}
                                                </div>
                                            )}
                                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 8, marginTop: 'auto', paddingTop: 4}}>
                                                {canUpdate && (
                                                    <button className="idc-btn" style={{padding: '4px 12px', fontSize: 12}}
                                                            onClick={() => openEdit(item)}>
                                                        <i className="bi bi-pencil"/> 编辑
                                                    </button>
                                                )}
                                                {canUpdate && item.source !== 'empty' && (
                                                    <button className="idc-btn" style={{padding: '4px 12px', fontSize: 12, color: '#f59e0b'}}
                                                            title="清空该配置并恢复系统内置默认值"
                                                            onClick={() => resetConfig(item)}>
                                                        <i className="bi bi-arrow-counterclockwise"/> 清空恢复默认
                                                    </button>
                                                )}
                                            </div>
                                        </div>
                                    );
                                })}
                            </div>
                        </div>
                    )}
                </div>
            </div>

            {editing && (
                <div className="modal-overlay" onClick={e => e.stopPropagation()}>
                    <div className="modal-box" style={{maxWidth: 640, width: '90%'}} onClick={e => e.stopPropagation()}>
                        <div className="modal-accent"/>
                        <div className="modal-header">
                            <div className="modal-title-group">
                                <span className="modal-icon"><i className={`bi ${FORM_SCHEMAS[editing.key]?.icon || 'bi-sliders2'}`}/></span>
                                <h3 className="modal-title">编辑 {editing.name}</h3>
                            </div>
                            <button className="modal-close" onClick={() => setEditing(null)}>&times;</button>
                        </div>
                        <div className="modal-body" style={{padding: 20, overflowY: 'auto'}}>
                            {notice && notice.type === 'err' && (
                                <div style={{
                                    marginBottom: 14, padding: '8px 12px', borderRadius: 6, fontSize: 13,
                                    background: 'rgba(239,68,68,.1)', color: '#ef4444', border: '1px solid rgba(239,68,68,.3)',
                                }}>
                                    <i className="bi bi-exclamation-circle"/> {notice.text}
                                </div>
                            )}
                            {renderEditBody()}
                            <p style={{fontSize: 12, color: 'var(--text-3)', marginTop: 16, marginBottom: 0}}>
                                <i className="bi bi-lightning-charge"/> 保存后立即写入数据库并热更新到运行中的服务，无需重启、重启后依然生效；
                                如需清除，可在卡片上点击「清空恢复默认」。
                            </p>
                        </div>
                        <div className="modal-footer">
                            <button className="idc-btn" onClick={() => setEditing(null)}>取消</button>
                            <button className="idc-btn" onClick={save} disabled={saving}>
                                {saving ? '保存中...' : '保存并生效'}
                            </button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
