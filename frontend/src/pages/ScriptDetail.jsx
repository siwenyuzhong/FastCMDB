import React, {useState, useEffect, useCallback, useRef} from 'react';
import {useNavigate, useParams, useLocation} from 'react-router-dom';
import {api, getStoredAuthToken} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import CodeEditor from '../components/CodeEditor';
import RemoteDebugDrawer from '../components/RemoteDebugDrawer';
import ScriptUsageGuide from '../components/ScriptUsageGuide';
import {loadConfig, getFlaskApiBase, getCmdbApiBase} from '../config';
import CategoryInput from '../components/CategoryInput';
import {BUILTIN_INSPECTION_CATEGORY} from '../constants';
import {
    uploadScriptDepResumable,
    getScriptDepUploadStatus,
    abortScriptDepUpload,
    listDepSessions,
    removeDepSession,
} from '../utils/resumableUpload';

// 单个依赖包大小上限，需与后端 scriptdeps.MaxUploadSize 保持一致。
const DEP_MAX_BYTES = 200 * 1024 * 1024;

const SCRIPT_TYPES = [
    {value: 'python', label: 'Python'},
    {value: 'shell', label: 'Shell'},
    {value: 'powershell', label: 'PowerShell'},
    {value: 'ps1', label: 'PowerShell (.ps1)'},
    {value: 'bat', label: 'Batch (.bat)'},
    {value: 'cmd', label: 'Batch (.cmd)'},
];

const TYPE_TEMPLATES = {
    python: '# -*- coding: UTF-8 -*-\n',
    shell: '#!/bin/bash\n',
    powershell: '# PowerShell 脚本\n',
    ps1: '# PowerShell 脚本\n',
    bat: '@echo off\n',
    cmd: '@echo off\n',
};

const isPythonType = (type) => ['python', 'py'].includes(type);
const isWindowsType = (type) => ['powershell', 'ps1', 'bat', 'cmd'].includes(type);

const typeHeader = (type) => {
    if (isPythonType(type)) return {icon: 'bi-filetype-py', label: 'Python'};
    if (isWindowsType(type)) return {icon: 'bi-windows', label: (type === 'powershell' || type === 'ps1') ? 'PowerShell' : 'Batch'};
    return {icon: 'bi-filetype-sh', label: 'Shell'};
};

const typePlaceholder = (type) => {
    if (isPythonType(type)) return '# -*- coding: UTF-8 -*-\n';
    if (type === 'powershell' || type === 'ps1') return '# 在此编写 PowerShell 脚本...';
    if (type === 'bat' || type === 'cmd') return '@echo off\nREM 在此编写 Batch 脚本...';
    return '#!/bin/bash\n';
};

const MODEL_FIELD_EXCLUDED_TYPES = new Set(['relation', 'password']);
const getBindableModelFields = (model) => (Array.isArray(model?.fields) ? model.fields : [])
    .filter(f => f && f.name && !MODEL_FIELD_EXCLUDED_TYPES.has(f.type) && !String(f.name).startsWith('_relation_'))
    .map(f => ({name: f.name, label: f.label || f.name}));

function ParamEditor({title, icon, placeholderId, placeholderName, paramsJson, onChange, readOnly = false, models = null, passwords = null}) {
    const params = (() => { try { return JSON.parse(paramsJson || '[]'); } catch { return []; } })();
    const update = (newParams) => onChange(JSON.stringify(newParams));
    const add = () => update([...params, {id: '', name: '', default_value: '', required: false, secret: false}]);
    const remove = (i) => update(params.filter((_, idx) => idx !== i));
    const patch = (i, fields) => update(params.map((p, idx) => idx === i ? {...p, ...fields} : p));
    const set = (i, field, value) => patch(i, {[field]: value});
    // 传入 models 数组时开启「模型数据源绑定」（仅入参使用）。
    const canBind = Array.isArray(models);
    // 传入 passwords 数组时开启「密码管理绑定」（仅入参使用）。
    const canBindPassword = Array.isArray(passwords);
    const borderColor = 'var(--border-2)';
    const surface = 'var(--surface)';
    const textColor = 'var(--text)';
    return (
        <div style={{marginBottom: 20}}>
            <label style={{display: 'block', marginBottom: 6, fontSize: 13, fontWeight: 600, color: textColor}}>
                <i className={icon} style={{marginRight: 4}}/>{title}
            </label>
            {canBind && !readOnly && (
                <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 8, lineHeight: 1.6}}>
                    参数可绑定「模型 + 显示字段」，调试时只能从该模型数据中搜索、分页并批量勾选；选中 1 条传纯文本，选中多条传 JSON 数组。
                </div>
            )}
            {params.map((p, i) => {
                const boundModel = canBind ? models.find(m => m.id === p.model_definition_id) : null;
                const boundModelName = boundModel?.name || p.model_name || p.model_definition_id || '';
                const fieldOptions = boundModel ? getBindableModelFields(boundModel) : [];
                return (
                <div key={i} style={{marginBottom: canBind ? 12 : 6}}>
                    <div style={{display: 'flex', gap: 6, alignItems: 'center'}}>
                        <input value={p.id || ''} onChange={e => set(i, 'id', e.target.value)}
                            placeholder={placeholderId}
                            disabled={readOnly}
                            style={{flex: 1, padding: '6px 10px', borderRadius: 6, border: `1px solid ${borderColor}`,
                                background: surface, color: textColor, fontSize: 13, boxSizing: 'border-box',
                                opacity: readOnly ? 0.6 : 1}} />
                        <input value={p.name || ''} onChange={e => set(i, 'name', e.target.value)}
                            placeholder={placeholderName}
                            disabled={readOnly}
                            style={{flex: 1.5, padding: '6px 10px', borderRadius: 6, border: `1px solid ${borderColor}`,
                                background: surface, color: textColor, fontSize: 13, boxSizing: 'border-box',
                                opacity: readOnly ? 0.6 : 1}} />
                        <input value={p.default_value || ''} onChange={e => set(i, 'default_value', e.target.value)}
                            placeholder="默认值"
                            disabled={readOnly}
                            style={{flex: 0.8, padding: '6px 10px', borderRadius: 6, border: `1px solid ${borderColor}`,
                                background: surface, color: textColor, fontSize: 13, boxSizing: 'border-box',
                                opacity: readOnly ? 0.6 : 1}} />
                        {!readOnly && (
                        <span onClick={() => set(i, 'required', !p.required)}
                            style={{cursor: 'pointer', fontSize: 13, padding: '4px 6px', borderRadius: 4, userSelect: 'none',
                                background: p.required ? 'rgba(239,68,68,0.1)' : 'transparent',
                                border: `1px solid ${p.required ? '#ef4444' : borderColor}`,
                                color: p.required ? '#ef4444' : 'var(--text-3)'}} title={p.required ? '必填' : '选填'}>
                            {p.required ? '必填' : '选填'}
                        </span>
                        )}
                        {!readOnly && (
                        <span onClick={() => set(i, 'secret', !p.secret)}
                            style={{cursor: 'pointer', fontSize: 13, padding: '4px 6px', borderRadius: 4, userSelect: 'none',
                                background: p.secret ? 'rgba(99,102,241,0.1)' : 'transparent',
                                border: `1px solid ${p.secret ? '#6366f1' : borderColor}`,
                                color: p.secret ? '#6366f1' : 'var(--text-3)'}} title={p.secret ? '密文' : '明文'}>
                            {p.secret ? '密文' : '明文'}
                        </span>
                        )}
                        {!readOnly && (
                        <button type="button" onClick={() => remove(i)}
                            style={{border: 'none', background: 'none', cursor: 'pointer', color: '#ef4444', fontSize: 16, padding: '4px 6px'}}>
                            <i className="bi bi-x-circle-fill"/>
                        </button>
                        )}
                    </div>
                    {canBind && (
                        readOnly ? (
                            p.model_definition_id ? (
                                <div className="param-binding-row" style={{borderStyle: 'solid', background: 'rgba(99,102,241,0.03)'}}>
                                    <span className="param-binding-summary">
                                        <i className="bi bi-database" style={{color: '#6366f1'}}/>
                                        数据源：<strong style={{color: 'var(--text-2)', fontWeight: 600}}>{boundModelName}</strong>
                                        {p.display_field ? ` · ${p.display_field_label || p.display_field}` : ''}
                                    </span>
                                </div>
                            ) : null
                        ) : (
                            <div className="param-binding-row">
                                <div className="param-binding-item">
                                    <span className="param-binding-label">
                                        <i className="bi bi-database"/>模型
                                    </span>
                                    <select className="param-binding-select" value={p.model_definition_id || ''}
                                        onChange={e => {
                                            const modelId = e.target.value;
                                            const model = models.find(m => m.id === modelId);
                                            patch(i, {
                                                model_definition_id: modelId,
                                                model_name: model?.name || '',
                                                display_field: '',
                                                display_field_label: '',
                                            });
                                        }}>
                                        <option value="">手动输入（不绑定）</option>
                                        {models.map(m => (
                                            <option key={m.id} value={m.id}>
                                                {m.name}{m.model_id ? ` (${m.model_id})` : ''}{m.is_hidden ? '（隐藏）' : ''}
                                            </option>
                                        ))}
                                        {p.model_definition_id && !boundModel && (
                                            <option value={p.model_definition_id}>{boundModelName}</option>
                                        )}
                                    </select>
                                </div>
                                {p.model_definition_id && (
                                    <>
                                        <div className="param-binding-item">
                                            <span className="param-binding-label">
                                                <i className="bi bi-card-text"/>显示字段
                                            </span>
                                            <select className="param-binding-select" value={p.display_field || ''}
                                                onChange={e => {
                                                    const fieldName = e.target.value;
                                                    const field = fieldOptions.find(f => f.name === fieldName);
                                                    patch(i, {display_field: fieldName, display_field_label: field?.label || ''});
                                                }}>
                                                <option value="">选择显示字段</option>
                                                {fieldOptions.map(f => <option key={f.name} value={f.name}>{f.label}</option>)}
                                                {p.display_field && !fieldOptions.some(f => f.name === p.display_field) && (
                                                    <option value={p.display_field}>{p.display_field_label || p.display_field}</option>
                                                )}
                                            </select>
                                        </div>
                                        <span className="param-binding-hint">
                                            {p.display_field ? (
                                                <>
                                                    <i className="bi bi-info-circle"/>
                                                    调试时可从该模型数据中选择「{p.display_field_label || p.display_field}」的值
                                                </>
                                            ) : (
                                                <>
                                                    <i className="bi bi-arrow-left-short"/>
                                                    请选择用于展示和取值的字段
                                                </>
                                            )}
                                        </span>
                                        <button type="button" className="param-binding-clear"
                                            onClick={() => patch(i, {
                                                model_definition_id: '',
                                                model_name: '',
                                                display_field: '',
                                                display_field_label: '',
                                            })}
                                            title="解除模型数据绑定">
                                            <i className="bi bi-x-circle"/>解除绑定
                                        </button>
                                    </>
                                )}
                            </div>
                        )
                    )}
                    {canBindPassword && (
                        <div className="param-binding-row" style={{flexWrap: 'wrap', gap: 8}}>
                            <div className="param-binding-item">
                                <span className="param-binding-label">
                                    <i className="bi bi-key"/>密码管理
                                </span>
                                {readOnly ? (
                                    <span className="param-binding-summary">
                                        {p.password_id
                                            ? <>已绑定：<strong style={{color: 'var(--text-2)'}}>{p.password_name || p.password_id}</strong></>
                                            : '未绑定'}
                                    </span>
                                ) : (
                                    <select className="param-binding-select" value={p.password_id || ''}
                                        onChange={e => {
                                            const pid = e.target.value;
                                            const pwd = passwords.find(x => x.id === pid);
                                            patch(i, {
                                                password_id: pid,
                                                password_name: pwd?.name || '',
                                                ...(pid ? {secret: true, default_value: ''} : {}),
                                            });
                                        }}>
                                        <option value="">不绑定密码（手动填写）</option>
                                        {passwords.map(pw => <option key={pw.id} value={pw.id}>{pw.name}</option>)}
                                        {p.password_id && !passwords.some(x => x.id === p.password_id) && (
                                            <option value={p.password_id}>{p.password_name || p.password_id}（已失效）</option>
                                        )}
                                    </select>
                                )}
                            </div>
                            {p.password_id && (
                                <span className="param-binding-hint">
                                    <i className="bi bi-shield-lock"/>
                                    执行时由服务端解密注入，无需也不会保存明文；调试时不需填写该参数
                                </span>
                            )}
                        </div>
                    )}
                </div>
                );
            })}
            {!readOnly && (
            <button type="button" onClick={add}
                style={{padding: '4px 12px', borderRadius: 6, border: `1px dashed ${borderColor}`,
                    background: 'transparent', fontSize: 12, cursor: 'pointer', color: textColor}}>
                <i className="bi bi-plus-circle" style={{marginRight: 4}}/>添加{title.includes('入参') ? '入参' : '出参'}
            </button>
            )}
        </div>
    );
}

const fmtDepSize = (n) => {
    if (n == null) return '';
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
    return `${(n / 1024 / 1024).toFixed(1)} MB`;
};

const fmtDepRate = (bytesPerSec) => {
    if (!bytesPerSec || bytesPerSec <= 0) return '';
    return `${fmtDepSize(bytesPerSec)}/s`;
};

const fmtDepEta = (sec) => {
    if (sec == null || sec < 0) return '';
    if (sec < 60) return `${sec} 秒`;
    const m = Math.floor(sec / 60), s = sec % 60;
    if (m < 60) return `${m} 分 ${s} 秒`;
    return `${Math.floor(m / 60)} 小时 ${m % 60} 分`;
};

function DepsPanel({deps, pendingDeps, readOnly, uploading, progress, onUpload, onRemove, onRemovePending, onAbort}) {
    const fileRef = useRef(null);
    const [dragOver, setDragOver] = useState(false);
    const dragDepthRef = useRef(0);
    const borderColor = 'var(--border-2)';
    const handleFiles = (e) => {
        const files = Array.from(e.target.files || []);
        e.target.value = '';
        if (files.length) onUpload(files);
    };
    const handleDrop = (e) => {
        e.preventDefault();
        dragDepthRef.current = 0;
        setDragOver(false);
        const files = Array.from(e.dataTransfer?.files || []);
        if (files.length) onUpload(files);
    };
    const handleDragEnter = (e) => {
        e.preventDefault();
        dragDepthRef.current += 1;
        setDragOver(true);
    };
    const handleDragLeave = (e) => {
        e.preventDefault();
        dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
        if (dragDepthRef.current === 0) setDragOver(false);
    };
    const pct = progress && progress.total ? Math.min(100, Math.round((progress.done / progress.total) * 100)) : 0;
    return (
        <div style={{flex: 1, overflowY: 'auto', paddingRight: 4}}>
            <div style={{padding: '10px 14px', borderRadius: 6, background: 'rgba(99,102,241,0.08)',
                border: '1px solid rgba(99,102,241,0.25)', fontSize: 12, color: 'var(--text-2)', marginBottom: 16, lineHeight: 1.7}}>
                <i className="bi bi-info-circle" style={{marginRight: 6, color: '#6366f1'}}/>
                上传工具运行所需的三方依赖包（支持 <b>.whl / .zip / .tar.gz / .tgz</b> 归档，执行时会自动展开，也支持 <b>.py</b> 等单文件）。
                执行（本地 / 远程SSH / Agent）时，系统会将脚本与依赖下发到目标机器的<b>同一目录</b>下运行，
                脚本可直接 <code style={{padding: '0 4px', borderRadius: 3, background: 'var(--surface)'}}>import</code> 引用依赖内容。
            </div>

            {!readOnly && (
                <div
                    onClick={() => !uploading && fileRef.current && fileRef.current.click()}
                    onDragOver={(e) => e.preventDefault()}
                    onDragEnter={handleDragEnter}
                    onDragLeave={handleDragLeave}
                    onDrop={handleDrop}
                    style={{
                        marginBottom: 16, padding: '26px 16px', borderRadius: 8, textAlign: 'center',
                        cursor: uploading ? 'wait' : 'pointer',
                        border: `1.5px dashed ${dragOver ? '#6366f1' : 'var(--border-2)'}`,
                        background: dragOver ? 'rgba(99,102,241,0.08)' : 'var(--surface)',
                        transition: 'border-color .15s ease, background .15s ease',
                    }}>
                    <input ref={fileRef} type="file" multiple style={{display: 'none'}} onChange={handleFiles}/>
                    {uploading
                        ? <div style={{maxWidth: 480, margin: '0 auto', textAlign: 'left'}}>
                            <div style={{display: 'flex', justifyContent: 'space-between', gap: 10, fontSize: 12,
                                color: 'var(--text-2)', marginBottom: 6}}>
                                <span style={{wordBreak: 'break-all'}}>
                                    {progress ? progress.name : '准备上传...'}
                                    {progress && progress.count > 1 ? `（第 ${progress.index}/${progress.count} 个）` : ''}
                                </span>
                                <span style={{whiteSpace: 'nowrap', fontVariantNumeric: 'tabular-nums'}}>{pct}%</span>
                            </div>
                            <div style={{height: 6, borderRadius: 999, background: 'rgba(99,102,241,0.15)', overflow: 'hidden'}}>
                                <div style={{height: '100%', width: `${pct}%`,
                                    background: pct >= 100 ? '#22c55e' : '#6366f1', transition: 'width .25s ease, background .2s ease'}}/>
                            </div>
                            <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                                gap: 10, marginTop: 8, fontSize: 12, color: 'var(--text-3)'}}>
                                <span style={{fontVariantNumeric: 'tabular-nums'}}>
                                    {progress
                                        ? `${fmtDepSize(progress.done)} / ${fmtDepSize(progress.total)}`
                                          + (progress.speed ? ` · ${fmtDepRate(progress.speed)}` : '')
                                          + (progress.eta != null && progress.eta > 0 ? ` · 剩余约 ${fmtDepEta(progress.eta)}` : (pct >= 100 ? ' · 服务端校验中' : ''))
                                        : '正在创建上传会话'}
                                </span>
                                {/* 到 100% 后进入服务端拼装入库阶段，此时取消会与实际结果不一致，故禁用 */}
                                {onAbort && pct < 100 && <button type="button" className="btn btn-sm" onClick={onAbort}>取消</button>}
                            </div>
                        </div>
                        : <>
                            <i className="bi bi-cloud-arrow-up" style={{fontSize: 26, color: dragOver ? '#6366f1' : 'var(--text-3)', display: 'block', marginBottom: 8}}/>
                            <div style={{fontSize: 13, color: dragOver ? '#6366f1' : 'var(--text-2)'}}>
                                {dragOver ? '松开鼠标即可上传' : <>将依赖包拖入此处，或 <span style={{color: '#6366f1'}}>点击选择文件</span></>}
                            </div>
                            <div style={{fontSize: 12, color: 'var(--text-3)', marginTop: 6}}>
                                单个依赖包不超过 {Math.round(DEP_MAX_BYTES / 1024 / 1024)}MB，可拖入多个文件；
                                分片上传，显示实时进度，刷新/断线后可续传
                            </div>
                          </>}
                </div>
            )}

            {(deps || []).map((d, i) => (
                <div key={d.id || i} style={{display: 'flex', alignItems: 'center', gap: 10, padding: '8px 12px',
                    marginBottom: 6, borderRadius: 6, border: `1px solid ${borderColor}`, background: 'var(--surface)'}}>
                    <i className="bi bi-file-earmark-zip" style={{fontSize: 16, color: '#6366f1'}}/>
                    <span style={{flex: 1, fontSize: 13, color: 'var(--text)', wordBreak: 'break-all'}}>{d.name}</span>
                    <span style={{fontSize: 12, color: 'var(--text-3)', whiteSpace: 'nowrap'}}>{fmtDepSize(d.size)}</span>
                    {!readOnly && (
                        <button type="button" onClick={() => onRemove(d)} title="删除依赖包"
                            style={{border: 'none', background: 'none', cursor: 'pointer', color: '#ef4444', fontSize: 15, padding: '2px 4px'}}>
                            <i className="bi bi-x-circle-fill"/>
                        </button>
                    )}
                </div>
            ))}

            {(pendingDeps || []).map((d, i) => (
                <div key={`p-${i}`} style={{display: 'flex', alignItems: 'center', gap: 10, padding: '8px 12px',
                    marginBottom: 6, borderRadius: 6, border: '1px dashed var(--border-2)', background: 'var(--surface)'}}>
                    <i className="bi bi-file-earmark-zip" style={{fontSize: 16, color: '#f59e0b'}}/>
                    <span style={{flex: 1, fontSize: 13, color: 'var(--text)', wordBreak: 'break-all'}}>{d.file.name}</span>
                    <span style={{fontSize: 12, color: 'var(--text-3)', whiteSpace: 'nowrap'}}>{fmtDepSize(d.file.size)}</span>
                    <span style={{fontSize: 11, color: '#f59e0b', whiteSpace: 'nowrap'}}>待保存后上传</span>
                    <button type="button" onClick={() => onRemovePending(i)} title="移除"
                        style={{border: 'none', background: 'none', cursor: 'pointer', color: '#ef4444', fontSize: 15, padding: '2px 4px'}}>
                        <i className="bi bi-x-circle-fill"/>
                    </button>
                </div>
            ))}

            {(!deps || deps.length === 0) && (!pendingDeps || pendingDeps.length === 0) && (
                <div style={{textAlign: 'center', color: 'var(--text-3)', fontSize: 13, padding: '30px 0'}}>
                    <i className="bi bi-inbox" style={{fontSize: 28, display: 'block', marginBottom: 8, opacity: 0.5}}/>
                    暂无三方依赖包
                </div>
            )}
        </div>
    );
}

export default function ScriptDetail() {
    const navigate = useNavigate();
    const location = useLocation();
    const {scriptId} = useParams();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const isNew = scriptId === 'new';

    const [loading, setLoading] = useState(!isNew);
    const [saving, setSaving] = useState(false);
    const [debugOpening, setDebugOpening] = useState(false);
    const [remoteDebugOpen, setRemoteDebugOpen] = useState(false);
    const [remoteDebugScript, setRemoteDebugScript] = useState(null);
    const [activeTab, setActiveTab] = useState('script');
    const [apiBase, setApiBase] = useState('');
    const [cmdbBase, setCmdbBase] = useState('');
    const [allCategories, setAllCategories] = useState([]);
    // 入参可绑定的模型数据源：模型定义列表（含字段），供参数定义页选择模型与显示字段。
    const [dataModels, setDataModels] = useState([]);
    // 密码管理列表（仅名称），供入参绑定加密密码；无权限时为空，不影响其它功能。
    const [passwords, setPasswords] = useState([]);
    const [formData, setFormData] = useState({
        name: '',
        type: 'python',
        content: isNew ? (TYPE_TEMPLATES.python || '') : '',
        description: '',
        category: '工具',
        input_params: '[]',
        output_params: '[]',
        is_hidden: false,
    });
    const [isSystemScript, setIsSystemScript] = useState(false);
    // 内置巡检工具（user_id=system 且分类=巡检工具）：仅「是否隐藏脚本」可编辑，其余内容锁定。
    const [hiddenOnlyEdit, setHiddenOnlyEdit] = useState(false);
    const canEditHidden = !isSystemScript || hiddenOnlyEdit;
    const originalRef = useRef(null);
    // 内置巡检工具只开放「是否隐藏脚本」：未改动时禁用保存，避免无意义的请求。
    const hiddenOnlyDirty = Boolean(formData.is_hidden) !== Boolean(originalRef.current?.is_hidden);
    const [deps, setDeps] = useState([]);
    const [pendingDeps, setPendingDeps] = useState([]);
    const [depUploading, setDepUploading] = useState(false);
    const [depProgress, setDepProgress] = useState(null);
    const depAbortRef = useRef(null);

    // 离开页面时中断进行中的分片上传（已传分片留在服务端，下次可续传）。
    useEffect(() => () => { depAbortRef.current?.abort(); }, []);

    useEffect(() => {
        loadConfig().then(() => {
            setApiBase(getFlaskApiBase());
            setCmdbBase(getCmdbApiBase());
        });
    }, []);

    const handleContentChange = useCallback(e => {
        setFormData(prev => ({...prev, content: e.target.value}));
    }, []);

    useEffect(() => {
        (async () => {
            try {
                const [visible, hidden] = await Promise.all([
                    api.listScripts(),
                    api.listHiddenScripts(),
                ]);
                setAllCategories([...new Set([...visible, ...hidden].map(s => s.category).filter(Boolean))]);
            } catch (_) {}
        })();
    }, []);

    // 加载模型定义（仅用于入参绑定模型数据源，失败不阻塞页面）。
    // 走 model-instance:read 元数据接口，与调试时读取模型数据使用同一权限，避免多要一个 model:read。
    useEffect(() => {
        (async () => {
            try {
                const list = await api.listModelInstanceModels({per_page: 10000});
                setDataModels(Array.isArray(list) ? list : []);
            } catch (_) {
                setDataModels([]);
            }
        })();
    }, []);

    // 加载密码管理列表（仅名称），用于入参绑定；失败不阻塞页面。
    useEffect(() => {
        (async () => {
            try {
                const data = await api.listPasswordEntries();
                setPasswords(Array.isArray(data?.items) ? data.items : []);
            } catch (_) {
                setPasswords([]);
            }
        })();
    }, []);

    useEffect(() => {
        if (isNew || !cmdbBase) return;
        (async () => {
            try {
                const token = getStoredAuthToken();
                const headers = token ? {Authorization: `Bearer ${token}`} : {};
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=script&resource_id=*&permission=script:read`, {headers});
                if (res.ok) {
                    const data = await res.json();
                    if (!data.allowed) {
                        alert('权限不足: 无权限查看工具');
                        navigate('/scripts');
                        return;
                    }
                }
            } catch (_) {}
            try {
                const script = await api.getScript(scriptId);
                if (!script) {
                    alert('工具不存在');
                    return;
                }
                setIsSystemScript(script.user_id === 'system');
                setHiddenOnlyEdit(script.user_id === 'system' && (script.category || '') === BUILTIN_INSPECTION_CATEGORY);
                const init = {
                    name: script.name || '',
                    type: script.type || 'python',
                    content: script.content || '',
                    description: script.description || '',
                    category: script.category || '工具',
                    input_params: script.input_params || '[]',
                    output_params: script.output_params || '[]',
                    is_hidden: !!script.is_hidden,
                };
                originalRef.current = init;
                setFormData(init);
                try { setDeps(JSON.parse(script.deps || '[]') || []); } catch { setDeps([]); }
                if (location.state?.openDebug) {
                    setRemoteDebugScript({...script, ...init});
                    setRemoteDebugOpen(true);
                    navigate(location.pathname, {replace: true, state: null});
                }
            } catch (err) {
                alert('加载工具失败: ' + err.message);
            } finally {
                setLoading(false);
            }
        })();
    }, [scriptId, cmdbBase, isNew, navigate]);

    // 保存当前表单，返回服务端最新的脚本对象；供「保存」和「调试」共用。
    const persistScript = async () => {
        if (!formData.name.trim()) throw new Error('请输入工具名称');
        if (isNew) {
            const created = await api.createScript(formData);
            if (!created || !created.id) throw new Error('创建工具失败');
            try { await api.createScriptVersion(created.id, formData); } catch (_) {}
            for (let i = 0; i < pendingDeps.length; i++) {
                const p = pendingDeps[i];
                setDepUploading(true);
                depAbortRef.current = new AbortController();
                const report = makeDepProgress(p.file.name, i + 1, pendingDeps.length);
                report(0, p.file.size);
                try {
                    await uploadOneDep(created.id, p.file, report);
                }
                catch (e) { alert(`依赖包「${p.file.name}」上传失败: ${e.message}`); }
                finally {
                    depAbortRef.current = null;
                    setDepUploading(false);
                    setDepProgress(null);
                }
            }
            setPendingDeps([]);
            return {...formData, ...created};
        }
        // 内置巡检工具：只提交「是否隐藏脚本」，其余字段由后端锁定（提交了也会被拒绝）。
        if (hiddenOnlyEdit) {
            const updated = await api.updateScript(scriptId, {is_hidden: formData.is_hidden});
            originalRef.current = {...(originalRef.current || {}), is_hidden: formData.is_hidden};
            return {...formData, ...(updated || {})};
        }
        const updated = await api.updateScript(scriptId, formData);
        const saved = {...formData, ...(updated || {})};
        const orig = originalRef.current || updated || {};
        const changed = ['name', 'type', 'content', 'description', 'category', 'input_params', 'output_params']
            .some(k => String(orig[k] ?? '') !== String(formData[k] ?? ''));
        if (changed) {
            try { await api.createScriptVersion(scriptId, formData); } catch (_) {}
        }
        // 调试后会停留在当前页面，更新基线，避免下次调试重复生成版本。
        originalRef.current = {...formData};
        return saved;
    };

    const handleSave = async () => {
        setSaving(true);
        try {
            await persistScript();
            navigate('/scripts');
        } catch (err) {
            alert(err.message);
        } finally {
            setSaving(false);
        }
    };

    // 调试前先自动保存，确保调试执行的是页面上最新的代码。
    const handleDebug = async () => {
        if (isSystemScript) return;
        if (!formData.name.trim()) { alert('请输入工具名称'); return; }
        setDebugOpening(true);
        try {
            const saved = await persistScript();
            if (isNew && saved?.id) {
                // 新建工具需要先创建拿到 ID，再进入编辑页并自动打开调试抽屉。
                navigate(`/scripts/${saved.id}`, {state: {openDebug: true}});
                return;
            }
            setRemoteDebugScript(saved);
            setRemoteDebugOpen(true);
        } catch (err) {
            alert('保存失败: ' + err.message);
        } finally {
            setDebugOpening(false);
        }
    };

    const handleDelete = async () => {
        if (!window.confirm('确定要删除该工具吗？')) return;
        try {
            await api.deleteScript(scriptId);
            navigate('/scripts');
        } catch (err) {
            alert(err.message);
        }
    };

    // uploadOneDep 上传单个依赖包：一律走 8MB 分片续传通道。
    // 每个请求体只有 8MB，既不会被网关按 client_max_body_size 拦成 413，也让全过程有真实进度、可取消。
    const uploadOneDep = async (targetId, file, onProgress) => {
        if (file.size > DEP_MAX_BYTES) {
            throw new Error(`依赖包超过大小限制(${Math.round(DEP_MAX_BYTES / 1024 / 1024)}MB)`);
        }
        return await uploadScriptDepResumable(targetId, file, {
            signal: depAbortRef.current?.signal,
            onProgress,
        });
    };

    // makeDepProgress 生成带速率/剩余时间的进度回调；index/count 用于批量上传时显示「第 i/n 个」。
    // 速率按 0.5s 采样窗口平滑，避免分片内部逐字节回调让「剩余时间」乱跳。
    const makeDepProgress = (name, index, count) => {
        let baseDone = null, baseAt = 0, speed = 0;
        return (done, total) => {
            const t = Date.now();
            if (baseDone === null) {
                baseDone = done;
                baseAt = t;
            } else if (t - baseAt >= 500) {
                const instant = Math.max(0, (done - baseDone) / ((t - baseAt) / 1000));
                speed = speed > 0 ? speed * 0.6 + instant * 0.4 : instant;
                baseDone = done;
                baseAt = t;
            }
            setDepProgress({
                name,
                done,
                total: total || 1,
                index,
                count,
                speed,
                eta: speed > 0 && total > done ? Math.ceil((total - done) / speed) : null,
            });
        };
    };

    const handleDepUpload = async (files) => {
        if (isNew) {
            const oversize = files.filter(f => f.size > DEP_MAX_BYTES);
            if (oversize.length) {
                alert(`以下依赖包超过大小限制(${Math.round(DEP_MAX_BYTES / 1024 / 1024)}MB)，已跳过：${oversize.map(f => f.name).join('、')}`);
            }
            setPendingDeps(prev => [...prev, ...files.filter(f => f.size <= DEP_MAX_BYTES).map(f => ({file: f}))]);
            return;
        }
        setDepUploading(true);
        depAbortRef.current = new AbortController();
        try {
            for (let i = 0; i < files.length; i++) {
                const f = files[i];
                const report = makeDepProgress(f.name, i + 1, files.length);
                report(0, f.size);
                const r = await uploadOneDep(scriptId, f, report);
                setDeps((r && r.deps) || []);
            }
        } catch (err) {
            if (err?.name !== 'AbortError') alert(err.message);
        } finally {
            setDepProgress(null);
            setDepUploading(false);
            depAbortRef.current = null;
        }
    };

    const handleDepAbort = () => {
        depAbortRef.current?.abort();
    };

    // 刷新/重开后发现该工具有未完成的分片上传，提示续传或放弃。
    useEffect(() => {
        if (isNew || !scriptId) return;
        (async () => {
            let all = [];
            try { all = await listDepSessions(); } catch { return; }
            const stale = all.filter(s => s && s.scriptId === scriptId);
            for (const s of stale) {
                if (!s.file) { await removeDepSession(s.upload_id).catch(() => {}); continue; }
                // 先问服务端已经收了多少片：服务端会话只保留 24 小时，过期后重传会以新会话整包重传，
                // 提前告知用户，免得对着「续传」二字期待省流量。
                let serverPct = null;
                let expired = false;
                try {
                    const st = await getScriptDepUploadStatus(scriptId, s.upload_id);
                    const total = st.total_chunks || 1;
                    serverPct = Math.min(100, Math.round(((st.received || []).length / total) * 100));
                } catch { expired = true; }
                const desc = expired
                    ? '服务端会话已过期，需要重新上传'
                    : (serverPct > 0 ? `服务端已收到 ${serverPct}%` : '尚未收到分片');
                const go = window.confirm(
                    `检测到「${s.fileName}」(${fmtDepSize(s.fileSize)}) 有未完成的上传，${desc}。是否继续？`);
                if (!go) {
                    await abortScriptDepUpload(scriptId, s.upload_id);
                    continue;
                }
                // 本地旧记录先删掉：会话若已被服务端回收，重传会用新的 upload_id 建档，
                // 留着旧记录会导致下次进页面重复弹窗。
                await removeDepSession(s.upload_id).catch(() => {});
                setDepUploading(true);
                depAbortRef.current = new AbortController();
                const report = makeDepProgress(s.fileName, 1, 1);
                report(expired || serverPct == null ? 0 : Math.round(s.fileSize * serverPct / 100), s.fileSize);
                try {
                    const r = await uploadScriptDepResumable(scriptId, s.file, {
                        uploadId: s.upload_id,
                        signal: depAbortRef.current.signal,
                        onProgress: report,
                    });
                    setDeps((r && r.deps) || []);
                } catch (err) {
                    if (err?.name !== 'AbortError') alert(`续传失败: ${err.message}`);
                } finally {
                    setDepProgress(null);
                    setDepUploading(false);
                    depAbortRef.current = null;
                }
            }
        })();
        // 仅在进入某个具体工具时扫描一次
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [scriptId, isNew]);

    const handleDepRemove = async (d) => {
        if (!window.confirm(`确定删除依赖包「${d.name}」吗？`)) return;
        try {
            const r = await api.deleteScriptDep(scriptId, d.id);
            setDeps((r && r.deps) || []);
        } catch (err) {
            alert(err.message);
        }
    };

    if (loading) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar title="工具库" subtitle="工具详情" brandIcon="bi bi-terminal" theme={theme}
                    onToggleTheme={toggleTheme} username={user?.username} onLogout={() => { logout(); navigate('/login', {replace: true}); }}
                    actions={<button className="btn btn-sm" onClick={() => navigate('/scripts')}><i className="bi bi-arrow-left"/> 返回列表</button>} />
                <div className="app-content" style={{display: 'flex', alignItems: 'center', justifyContent: 'center'}}>
                    <div className="loading-container"><div className="loading-spinner"/><p>加载中...</p></div>
                </div>
            </div>
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="工具库"
                subtitle={isNew ? '新建工具' : '编辑工具'}
                brandIcon="bi bi-terminal"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={() => { logout(); navigate('/login', {replace: true}); }}
                actions={<button className="btn btn-sm" onClick={() => navigate('/scripts')}><i className="bi bi-arrow-left"/> 返回列表</button>}
            />
            <div className="app-content script-detail-page">
                <div className="script-detail-inner">
                    {isSystemScript && (
                        <div style={{padding: '10px 16px', borderRadius: 6, background: 'rgba(251,191,36,0.12)', color: '#f59e0b', fontSize: 13, marginBottom: 20, border: '1px solid rgba(251,191,36,0.25)', display: 'flex', alignItems: 'center', gap: 8}}>
                            <i className="bi bi-shield-lock-fill" style={{fontSize: 15}}/>
                            {hiddenOnlyEdit
                                ? '此为内置巡检工具，脚本内容由平台内置文件统一维护，此处仅可修改「是否隐藏脚本」'
                                : '此为内置工具，仅可查看，不可修改'}
                        </div>
                    )}

                    <div className="script-detail-body">
                        <div className="script-detail-left">
                            <div className="form-group" style={{marginBottom: 16}}>
                                <label>工具名称 <span style={{color: '#ef4444'}}>*</span></label>
                                <input type="text" value={formData.name}
                                    onChange={e => setFormData({...formData, name: e.target.value})}
                                    placeholder="例如：数据清洗脚本" required disabled={isSystemScript}
                                    style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)',
                                        background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box',
                                        opacity: isSystemScript ? 0.6 : 1}} />
                            </div>
                            <div className="form-group" style={{marginBottom: 16}}>
                                <label>类型</label>
                                <select value={formData.type}
                                    onChange={e => {
                                        const newType = e.target.value;
                                        setFormData(prev => ({...prev, type: newType, content: isNew ? (TYPE_TEMPLATES[newType] || '') : prev.content}));
                                    }}
                                    disabled={isSystemScript}
                                    style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)',
                                        background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box', cursor: isSystemScript ? 'not-allowed' : 'pointer',
                                        opacity: isSystemScript ? 0.6 : 1,
                                        appearance: 'none', WebkitAppearance: 'none', backgroundImage: 'url("data:image/svg+xml,%3Csvg xmlns=%27http://www.w3.org/2000/svg%27 width=%2712%27 height=%2712%27 viewBox=%270 0 12 12%27%3E%3Cpath fill=%27%236b7280%27 d=%27M6 8L1 3h10z%27/%3E%3C/svg%3E")', backgroundRepeat: 'no-repeat', backgroundPosition: 'right 10px center', paddingRight: '28px'}}>
                                    {SCRIPT_TYPES.map(t => <option key={t.value} value={t.value}>{t.label}</option>)}
                                </select>
                            </div>
                            <div className="form-group" style={{marginBottom: 16}}>
                                <label>分类</label>
                                <CategoryInput
                                    value={formData.category}
                                    onChange={e => setFormData({...formData, category: e.target.value})}
                                    options={allCategories}
                                    placeholder="工具" disabled={isSystemScript}
                                    style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)',
                                        background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box',
                                        opacity: isSystemScript ? 0.6 : 1}}
                                />
                            </div>
                            <div className="form-group" style={{marginBottom: 16}}>
                                <label>描述</label>
                                <textarea value={formData.description}
                                    onChange={e => setFormData({...formData, description: e.target.value})}
                                    placeholder="工具功能简述..." disabled={isSystemScript}
                                    rows={5}
                                    style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)',
                                        background: 'var(--surface)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box', resize: 'vertical',
                                        opacity: isSystemScript ? 0.6 : 1}} />
                            </div>
                            <div className="form-group" style={{marginBottom: 16}}>
                                <label style={{opacity: canEditHidden ? 1 : 0.6}}>是否隐藏脚本</label>
                                <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                                    <label className="toggle-switch" style={{margin: 0}}>
                                        <input type="checkbox" checked={!!formData.is_hidden}
                                            disabled={!canEditHidden}
                                            onChange={e => setFormData({...formData, is_hidden: e.target.checked})}/>
                                        <span className="toggle-track"/>
                                    </label>
                                    <span style={{fontSize: 13, color: 'var(--text-2)', opacity: canEditHidden ? 1 : 0.6}}>
                                        {formData.is_hidden ? '已隐藏' : '未隐藏'}
                                    </span>
                                </div>
                                <div style={{fontSize: 12, color: 'var(--text-3)', marginTop: 4}}>开启后，该工具不会出现在「工具库」列表页面，可通过列表页「隐藏脚本」入口查看。</div>
                            </div>

                            <div style={{
                                position: 'sticky',
                                bottom: 0,
                                zIndex: 2,
                                marginTop: 'auto',
                                flexShrink: 0,
                                background: 'var(--surface)',
                                display: 'flex',
                                justifyContent: 'space-between',
                                paddingTop: 16,
                                paddingBottom: 4,
                                borderTop: '1px solid var(--border)',
                            }}>
                                <div>
                                    {!isNew && !isSystemScript && (
                                        <button className="btn btn-danger" onClick={handleDelete}
                                            style={{padding: '8px 20px', borderRadius: 6, fontSize: 14, background: '#ef4444', color: '#fff', border: 'none', cursor: 'pointer'}}>
                                            <i className="bi bi-trash-fill"/>删除
                                        </button>
                                    )}
                                </div>
                                <div style={{display: 'flex', gap: 8}}>
                                    {!isSystemScript && (
                                    <button className="btn" onClick={handleDebug} disabled={saving || debugOpening || !formData.name.trim()}
                                        title="自动保存后打开调试"
                                        style={{padding: '8px 20px', borderRadius: 6, fontSize: 14, cursor: 'pointer'}}>
                                        {debugOpening ? <><span style={{display:'inline-block',width:14,height:14,border:'2px solid rgba(255,255,255,0.3)',borderTopColor:'#fff',borderRadius:'50%',animation:'spin .8s linear infinite',verticalAlign:'middle'}}/> 保存中...</> : <><i className="bi bi-play-fill" style={{color: 'rgb(34, 197, 94)', marginRight: -3}}/>调试</>}
                                    </button>
                                    )}
                                    {canEditHidden && (
                                    <button className="btn" onClick={handleSave}
                                        disabled={saving || debugOpening || !formData.name.trim() || (hiddenOnlyEdit && !hiddenOnlyDirty)}
                                        title={hiddenOnlyEdit && !hiddenOnlyDirty ? '「是否隐藏脚本」尚未变更' : undefined}
                                        style={{padding: '8px 20px', borderRadius: 6, fontSize: 14, cursor: 'pointer'}}>
                                        {saving ? <><span style={{display:'inline-block',width:14,height:14,border:'2px solid rgba(255,255,255,0.3)',borderTopColor:'#fff',borderRadius:'50%',animation:'spin .8s linear infinite',verticalAlign:'middle'}}/> 保存中...</> : (isNew ? <><i className="bi bi-plus-circle"/>创建</> : <><i className="bi bi-save"/>保存</>)}
                                    </button>
                                    )}
                                    <button className="btn" onClick={() => navigate('/scripts')}
                                        style={{padding: '8px 20px', borderRadius: 6, fontSize: 14, cursor: 'pointer', background: '#f59e0b', color: '#fff', border: 'none'}}>取消</button>
                                </div>
                            </div>
                        </div>

                        <div className="script-detail-right">
                            <div className="exec-tabs" style={{marginBottom: 16, flexWrap: 'wrap'}}>
                                <button className={`tab ${activeTab === 'script' ? 'active' : ''}`}
                                    onClick={() => setActiveTab('script')}>
                                    <i className="bi bi-code-slash" style={{marginRight: 4}}/>脚本内容
                                </button>
                                <button className={`tab ${activeTab === 'params' ? 'active' : ''}`}
                                    onClick={() => setActiveTab('params')}>
                                    <i className="bi bi-sliders" style={{marginRight: 4}}/>参数定义
                                </button>
                                <button className={`tab ${activeTab === 'deps' ? 'active' : ''}`}
                                    onClick={() => setActiveTab('deps')}>
                                    <i className="bi bi-box-seam" style={{marginRight: 4}}/>三方依赖
                                </button>
                                <button className={`tab ${activeTab === 'usage' ? 'active' : ''}`}
                                    onClick={() => setActiveTab('usage')}>
                                    <i className="bi bi-book" style={{marginRight: 4}}/>使用说明
                                </button>
                            </div>

                            {activeTab === 'script' && (
                                <div className="code-editor-wrap" style={{flex: 1, display: 'flex', flexDirection: 'column'}}>
                                    <div className="code-editor-header">
                                        <span className={`code-editor-lang ${formData.type}`}>
                                            <><i className={`bi ${typeHeader(formData.type).icon}`} style={{fontSize: 16, verticalAlign: 'middle', marginRight: 4}}/> {typeHeader(formData.type).label}</>
                                        </span>
                                    </div>
                                    <div className="code-editor-body" style={{flex: 1}}>
                                        <CodeEditor
                                            value={formData.content}
                                            onChange={handleContentChange}
                                            type={formData.type}
                                            placeholder={typePlaceholder(formData.type)}
                                            readOnly={isSystemScript}
                                        />
                                    </div>
                                </div>
                            )}

                            {activeTab === 'params' && (
                                <div style={{flex: 1, overflowY: 'auto', paddingRight: 4}}>
                                    <ParamEditor title="入参定义" icon="bi bi-box-arrow-in-right"
                                        placeholderId="例如：host" placeholderName="例如：主机地址"
                                        paramsJson={formData.input_params}
                                        onChange={v => setFormData({...formData, input_params: v})}
                                        readOnly={isSystemScript}
                                        models={dataModels}
                                        passwords={passwords} />
                                    <ParamEditor title="出参定义" icon="bi bi-box-arrow-right"
                                        placeholderId="例如：result" placeholderName="例如：执行结果"
                                        paramsJson={formData.output_params}
                                        onChange={v => setFormData({...formData, output_params: v})}
                                        readOnly={isSystemScript} />
                                </div>
                            )}

                            {activeTab === 'deps' && (
                                <DepsPanel
                                    deps={deps}
                                    pendingDeps={pendingDeps}
                                    readOnly={isSystemScript}
                                    uploading={depUploading}
                                    progress={depProgress}
                                    onUpload={handleDepUpload}
                                    onAbort={handleDepAbort}
                                    onRemove={handleDepRemove}
                                    onRemovePending={i => setPendingDeps(prev => prev.filter((_, idx) => idx !== i))}
                                />
                            )}

                            {activeTab === 'usage' && (
                                <div style={{flex: 1, overflowY: 'auto', paddingRight: 4}}>
                                    <ScriptUsageGuide scriptType={formData.type}/>
                                </div>
                            )}
                        </div>
                    </div>
                </div>
            </div>

            {remoteDebugOpen && remoteDebugScript && (
                <RemoteDebugDrawer
                    script={remoteDebugScript}
                    width="min(780px, 88vw)"
                    onClose={() => { setRemoteDebugOpen(false); setRemoteDebugScript(null); }}
                />
            )}
        </div>
    );
}
