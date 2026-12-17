import React, {useState, useEffect, useCallback, useRef} from 'react';
import {usePersistedState} from '../hooks';
import {Navigate, useNavigate} from 'react-router-dom';
import {api, getStoredAuthToken, exportScriptsZip, importScriptsZip} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import CodeEditor from '../components/CodeEditor';
import Modal from '../components/Modal';
import RemoteDebugDrawer from '../components/RemoteDebugDrawer';
import CodeBlockViewer from '../components/CodeBlockViewer';
import NoPermissionPage from '../components/NoPermissionPage';
import {useToast} from '../components/Toast';
import {copyText} from '../utils/clipboard';


import ScriptVersionDrawer from '../components/ScriptVersionDrawer';
import CategoryInput from '../components/CategoryInput';
import {canOpenScriptEditor} from '../constants';
import {loadConfig, getFlaskApiBase, getCmdbApiBase} from '../config';
import pythonLogo from '../img/python.png';
import shellLogo from '../img/shell.png';
import windowsLogo from '../img/windows.svg';


const SCRIPT_TYPES = [
    {value: 'python', label: 'Python'},
    {value: 'shell', label: 'Shell'},
    {value: 'powershell', label: 'PowerShell'},
    {value: 'ps1', label: 'PowerShell (.ps1)'},
    {value: 'bat', label: 'Batch (.bat)'},
    {value: 'cmd', label: 'Batch (.cmd)'},
];

const scriptLogo = (type) => {
    if (type === 'python' || type === 'py') return pythonLogo;
    if (isWindowsType(type)) return windowsLogo;
    return shellLogo;
};

const SCRIPT_ORDER_STORAGE_KEY = 'promptflow_script_order';

// 清理历史遗留的本地顺序缓存（曾导致新建工具无法置顶），保证列表始终按后端 updated_at DESC 展示。
function clearStoredScriptOrder() {
    try {
        window.localStorage.removeItem(SCRIPT_ORDER_STORAGE_KEY);
    } catch (error) { /* ignore */ }
}

const sortByRecent = (list) => [...list].sort((a, b) =>
    (new Date(b.updated_at || b.created_at || 0) - new Date(a.updated_at || a.created_at || 0)));

const isPythonType = (type) => ['python', 'py'].includes(type);
const isWindowsType = (type) => ['powershell', 'ps1', 'bat', 'cmd'].includes(type);

const typeHeader = (type) => {
    if (isPythonType(type)) return {icon: 'bi-filetype-py', label: 'Python'};
    if (isWindowsType(type)) return {icon: 'bi-windows', label: (type === 'powershell' || type === 'ps1') ? 'PowerShell' : 'Batch'};
    return {icon: 'bi-filetype-sh', label: 'Shell'};
};

const typePlaceholder = (type) => {
    if (isPythonType(type)) return '# 在此编写 Python 代码...';
    if (type === 'powershell' || type === 'ps1') return '# 在此编写 PowerShell 脚本...';
    if (type === 'bat' || type === 'cmd') return '@echo off\nREM 在此编写 Batch 脚本...';
    return '#!/bin/bash\n# 在此编写 Shell 脚本...';
};

const parseParams = (json) => {
    try {
        const parsed = JSON.parse(json || '[]');
        return Array.isArray(parsed) ? parsed : [];
    } catch (_) {
        return [];
    }
};

// 调试历史详情里的 task_id：点击整行或复制按钮即可复制完整 ID。
const TaskIdLine = ({id}) => {
    const [copied, setCopied] = useState(false);
    const timerRef = useRef(null);
    useEffect(() => () => clearTimeout(timerRef.current), []);
    const handleCopy = (e) => {
        e.stopPropagation();
        if (!id) return;
        copyText(id).then(() => {
            setCopied(true);
            clearTimeout(timerRef.current);
            timerRef.current = setTimeout(() => setCopied(false), 1500);
        });
    };
    return (
        <div style={{fontSize: 10, color: 'var(--text-3)', fontFamily: 'monospace', marginBottom: 6, display: 'flex', alignItems: 'center', gap: 6}}>
            <span>task_id: {id}</span>
            <button type="button" onClick={handleCopy} title="复制 task_id"
                    style={{background: 'none', border: 'none', cursor: 'pointer', padding: '0 2px', color: copied ? '#22c55e' : 'var(--text-3)', fontSize: 12}}>
                <i className={`bi ${copied ? 'bi-check-lg' : 'bi-copy'}`}/>
            </button>
            {copied && <span style={{color: '#22c55e'}}>已复制</span>}
        </div>
    );
};



const TYPE_TEMPLATES = {
    python: '# -*- coding: UTF-8 -*-\n',
    shell: '#!/bin/bash\n',
    powershell: '# PowerShell 脚本\n',
    ps1: '# PowerShell 脚本\n',
    bat: '@echo off\n',
    cmd: '@echo off\n',
};

function ParamEditor({title, icon, placeholderId, placeholderName, paramsJson, onChange, passwords = null}) {
    const params = (() => { try { return JSON.parse(paramsJson || '[]'); } catch { return []; } })();
    const update = (newParams) => onChange(JSON.stringify(newParams));
    const add = () => update([...params, {id: '', name: '', default_value: '', required: false, secret: false}]);
    const remove = (i) => update(params.filter((_, idx) => idx !== i));
    const set = (i, field, value) => {
        const next = params.map((p, idx) => idx === i ? {...p, [field]: value} : p);
        update(next);
    };
    const bindPassword = (i, passwordId) => {
        const pwd = Array.isArray(passwords) ? passwords.find(x => x.id === passwordId) : null;
        const next = params.map((p, idx) => idx === i ? {
            ...p,
            password_id: passwordId,
            password_name: pwd?.name || '',
            ...(passwordId ? {secret: true, default_value: ''} : {}),
        } : p);
        update(next);
    };
    const canBindPassword = Array.isArray(passwords);
    const borderColor = 'var(--border-2)';
    const surface = 'var(--surface)';
    const textColor = 'var(--text)';
    return (
        <div style={{marginBottom: 16}}>
            <label style={{display: 'block', marginBottom: 6, fontSize: 13, fontWeight: 600, color: textColor}}>
                <i className={icon} style={{marginRight: 4}}/>{title}
            </label>
            {params.map((p, i) => (
                <div key={i} style={{marginBottom: canBindPassword ? 10 : 6}}>
                <div style={{display: 'flex', gap: 6, marginBottom: canBindPassword ? 6 : 0, alignItems: 'center'}}>
                    <input value={p.id} onChange={e => set(i, 'id', e.target.value)}
                        placeholder={placeholderId}
                        style={{flex: 1, padding: '6px 10px', borderRadius: 6, border: `1px solid ${borderColor}`,
                            background: surface, color: textColor, fontSize: 13, boxSizing: 'border-box'}} />
                    <input value={p.name} onChange={e => set(i, 'name', e.target.value)}
                        placeholder={placeholderName}
                        style={{flex: 1.5, padding: '6px 10px', borderRadius: 6, border: `1px solid ${borderColor}`,
                            background: surface, color: textColor, fontSize: 13, boxSizing: 'border-box'}} />
                    <input value={p.default_value || ''} onChange={e => set(i, 'default_value', e.target.value)}
                        placeholder="默认值"
                        style={{flex: 0.8, padding: '6px 10px', borderRadius: 6, border: `1px solid ${borderColor}`,
                            background: surface, color: textColor, fontSize: 13, boxSizing: 'border-box'}} />
                    <span onClick={() => set(i, 'required', !p.required)}
                        style={{cursor: 'pointer', fontSize: 13, padding: '4px 6px', borderRadius: 4, userSelect: 'none',
                            background: p.required ? 'rgba(239,68,68,0.1)' : 'transparent',
                            border: `1px solid ${p.required ? '#ef4444' : borderColor}`,
                            color: p.required ? '#ef4444' : 'var(--text-3)'}} title={p.required ? '必填' : '选填'}>
                        {p.required ? '必填' : '选填'}
                    </span>
                    <span onClick={() => set(i, 'secret', !p.secret)}
                        style={{cursor: 'pointer', fontSize: 13, padding: '4px 6px', borderRadius: 4, userSelect: 'none',
                            background: p.secret ? 'rgba(99,102,241,0.1)' : 'transparent',
                            border: `1px solid ${p.secret ? '#6366f1' : borderColor}`,
                            color: p.secret ? '#6366f1' : 'var(--text-3)'}} title={p.secret ? '密文' : '明文'}>
                        {p.secret ? '密文' : '明文'}
                    </span>
                    <button type="button" onClick={() => remove(i)}
                        style={{border: 'none', background: 'none', cursor: 'pointer', color: '#ef4444', fontSize: 16, padding: '4px 6px'}}>
                        <i className="bi bi-x-circle-fill"/>
                    </button>
                </div>
                {canBindPassword && (
                    <div style={{display: 'flex', alignItems: 'center', gap: 8, paddingLeft: 2}}>
                        <span style={{fontSize: 12, color: 'var(--text-3)', whiteSpace: 'nowrap'}}>
                            <i className="bi bi-key"/> 绑定密码
                        </span>
                        <select value={p.password_id || ''} onChange={e => bindPassword(i, e.target.value)}
                            style={{flex: 1, maxWidth: 320, padding: '5px 8px', borderRadius: 6, border: `1px solid ${borderColor}`,
                                background: surface, color: textColor, fontSize: 12}}>
                            <option value="">不绑定密码（手动填写）</option>
                            {passwords.map(pw => <option key={pw.id} value={pw.id}>{pw.name}</option>)}
                            {p.password_id && !passwords.some(x => x.id === p.password_id) && (
                                <option value={p.password_id}>{p.password_name || p.password_id}（已失效）</option>
                            )}
                        </select>
                        {p.password_id && (
                            <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                <i className="bi bi-shield-lock"/> 执行时解密注入，无需保存明文
                            </span>
                        )}
                    </div>
                )}
                </div>
            ))}
            <button type="button" onClick={add}
                style={{padding: '4px 12px', borderRadius: 6, border: `1px dashed ${borderColor}`,
                    background: 'transparent', fontSize: 12, cursor: 'pointer', color: textColor}}>
                <i className="bi bi-plus-circle" style={{marginRight: 4}}/>添加{title.includes('入参') ? '入参' : '出参'}
            </button>
        </div>
    );
}

export default function ScriptList() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const toast = useToast();
    const [scripts, setScripts] = useState([]);
    const [loading, setLoading] = useState(true);
    const [showModal, setShowModal] = useState(false);
    const [editingScript, setEditingScript] = useState(null);
    const [previewScript, setPreviewScript] = useState(null);
    const [previewLoading, setPreviewLoading] = useState(false);
    // 预览弹窗「一键复制脚本内容」按钮的短暂已复制反馈
    const [previewCopied, setPreviewCopied] = useState(false);
    const previewCopyTimerRef = useRef(null);
    const previewReqRef = useRef(0);
    const [currentPage, setCurrentPage] = usePersistedState('scriptListCurrentPage', 1);
    const [pageSize, setPageSize] = usePersistedState('scriptListPageSize', 10);
    const [searchQuery, setSearchQuery] = useState('');
    const [selectedCategory, setSelectedCategory] = useState('all');
    const [viewMode, setViewMode] = useState(() => localStorage.getItem('scriptViewMode') || 'card');
    const handleViewMode = (mode) => {
        setViewMode(mode);
        localStorage.setItem('scriptViewMode', mode);
    };
    const [noPermission, setNoPermission] = useState(null);
    const [canAiGenerate, setCanAiGenerate] = useState(false);
    const [hiddenScripts, setHiddenScripts] = useState([]);
    const [hiddenLoading, setHiddenLoading] = useState(false);
    // 密码管理列表（仅名称），供工具入参绑定加密密码；无权限时为空。
    const [passwords, setPasswords] = useState([]);
    const [viewHidden, setViewHidden] = useState(false);
    // 批量导出 / 一键导入
    const [selectMode, setSelectMode] = useState(false);
    const [selectedIds, setSelectedIds] = useState(() => new Set());
    const [exporting, setExporting] = useState(false);
    const [importOpen, setImportOpen] = useState(false);
    const [importFile, setImportFile] = useState(null);
    const [importDragging, setImportDragging] = useState(false);
    const [importing, setImporting] = useState(false);
    const [importResult, setImportResult] = useState(null);
    const importInputRef = useRef(null);
    const scrollPosRef = useRef(0);
    const restoredScroll = useRef(false);

    const handleScriptContentChange = useCallback(e => {
        setFormData(prev => ({...prev, content: e.target.value}));
    }, []);

    const [formData, setFormData] = useState({
        name: '',
        type: 'python',
        content: '',
        description: '',
        category: '工具',
        input_params: '[]',
        output_params: '[]',
    });
    const [showAiModal, setShowAiModal] = useState(false);
    const [aiPrompt, setAiPrompt] = useState('');
    const [aiGeneratedContent, setAiGeneratedContent] = useState('');
    const [aiGenerating, setAiGenerating] = useState(false);
    const [aiScriptName, setAiScriptName] = useState('');
    const [aiScriptType, setAiScriptType] = useState('python');
    const [aiError, setAiError] = useState('');
    const [aiThinking, setAiThinking] = useState('');
    const [aiThinkingDone, setAiThinkingDone] = useState(false);
    const [aiThinkingOpen, setAiThinkingOpen] = useState(true);
    const [aiRecentPrompts, setAiRecentPrompts] = useState([]);
    const aiAbortRef = useRef(null);
    const aiGeneratingRef = useRef(false);
    const aiThinkingRef = useRef(null);
    const aiStickBottomRef = useRef(true);
    const [apiBase, setApiBase] = useState('');
    const [cmdbBase, setCmdbBase] = useState('');

    useEffect(() => {
        clearStoredScriptOrder();
        loadConfig().then(() => {
            setApiBase(getFlaskApiBase());
            setCmdbBase(getCmdbApiBase());
        });
        (async () => {
            try {
                const data = await api.listPasswordEntries();
                setPasswords(Array.isArray(data?.items) ? data.items : []);
            } catch (_) {
                setPasswords([]);
            }
        })();
    }, []);

    const loadScripts = useCallback(async (resetPage = true, silent = false) => {
        try {
            if (!silent) setLoading(true);
            const data = await api.listScripts();
            setNoPermission(false);
            setScripts(sortByRecent(data));
            if (resetPage) setCurrentPage(1);
        } catch (err) {
            if (err?.message?.includes('无权限')) {
                setNoPermission(true);
            } else {
                alert('加载脚本列表失败: ' + err.message);
            }
        } finally {
            if (!silent) setLoading(false);
            if (!restoredScroll.current) {
                restoredScroll.current = true;
                const saved = sessionStorage.getItem('scriptListScrollPos');
                if (saved) {
                    const pos = parseInt(saved, 10);
                    sessionStorage.removeItem('scriptListScrollPos');
                    if (pos > 0) {
                        requestAnimationFrame(() => {
                            const el = document.querySelector('.app-content');
                            if (el) el.scrollTop = pos;
                        });
                    }
                }
            }
        }
    }, []);

    const loadHiddenScripts = useCallback(async (silent = false) => {
        try {
            if (!silent) setHiddenLoading(true);
            const data = await api.listHiddenScripts();
            setNoPermission(false);
            setHiddenScripts(sortByRecent(data));
        } catch (err) {
            if (err?.message?.includes('无权限')) {
                setNoPermission(true);
            } else {
                alert('加载隐藏脚本失败: ' + err.message);
            }
        } finally {
            if (!silent) setHiddenLoading(false);
        }
    }, []);

    const toggleHiddenView = useCallback((silent) => {
        setViewHidden(prev => {
            const next = !prev;
            if (next) {
                setCurrentPage(1);
                setSearchQuery('');
                setSelectedCategory('all');
                loadHiddenScripts(silent);
            }
            return next;
        });
    }, [loadHiddenScripts, setCurrentPage]);

    useEffect(() => {
        return () => {
            const el = document.querySelector('.app-content');
            if (el) sessionStorage.setItem('scriptListScrollPos', el.scrollTop);
        };
    }, []);

    useEffect(() => {
        if (!cmdbBase) return;
        (async () => {
            try {
                const token = getStoredAuthToken();
                const headers = token ? {Authorization: `Bearer ${token}`} : {};
                const [readRes, aiRes] = await Promise.all([
                    fetch(`${cmdbBase}/api/check-permission?resource_type=script&resource_id=*&permission=script:read`, { headers }),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=script&resource_id=*&permission=script:ai-generate`, { headers }),
                ]);
                const [readData, aiData] = await Promise.all([readRes.json(), aiRes.json()]);
                if (!readData.allowed) {
                    setNoPermission(true);
                    setLoading(false);
                    return;
                }
                setCanAiGenerate(aiData.allowed);
            } catch (_) {}
            loadScripts(false);
        })();
    }, [cmdbBase, loadScripts]);

    const handleOpenModal = (script = null) => {
        const el = document.querySelector('.app-content');
        if (el) scrollPosRef.current = el.scrollTop;
        if (script) {
            setEditingScript(script);
            setFormData({
                name: script.name,
                type: script.type || 'python',
                content: script.content || '',
                description: script.description || '',
                category: script.category || '工具',
                input_params: script.input_params || '[]',
                output_params: script.output_params || '[]',
            });
        } else {
            setEditingScript(null);
            setFormData({name: '', type: 'python', content: TYPE_TEMPLATES.python, description: '', category: '工具', input_params: '[]', output_params: '[]'});
        }
        setShowModal(true);
    };

    const handleCloseModal = () => {
        const restoredPos = scrollPosRef.current;
        setShowModal(false);
        setEditingScript(null);
        if (restoredPos > 0) {
            requestAnimationFrame(() => {
                const el = document.querySelector('.app-content');
                if (el) el.scrollTop = restoredPos;
            });
        }
    };

    const openPreview = useCallback(async (script) => {
        const reqId = previewReqRef.current + 1;
        previewReqRef.current = reqId;
        setPreviewScript(script);
        setPreviewLoading(true);
        try {
            const full = await api.getScript(script.id);
            if (previewReqRef.current === reqId && full) {
                setPreviewScript(prev => ({...prev, ...full}));
            }
        } catch (_) {
            // 列表数据已包含内容，拉取失败时保持当前数据即可
        } finally {
            if (previewReqRef.current === reqId) setPreviewLoading(false);
        }
    }, []);

    const closePreview = useCallback(() => {
        previewReqRef.current += 1;
        setPreviewScript(null);
        setPreviewLoading(false);
        setPreviewCopied(false);
        clearTimeout(previewCopyTimerRef.current);
    }, []);

    const handlePreviewEdit = useCallback(() => {
        const id = previewScript?.id;
        closePreview();
        if (id) navigate(`/scripts/${id}`);
    }, [previewScript, closePreview, navigate]);

    // 一键复制当前预览脚本的完整内容（HTTP 环境自动走 execCommand 兜底，见 utils/clipboard）
    const handleCopyPreviewContent = useCallback(() => {
        const content = previewScript?.content || '';
        if (!content.trim()) {
            toast.warn('脚本内容为空，无可复制内容');
            return;
        }
        copyText(content).then(() => {
            setPreviewCopied(true);
            toast.success(`已复制脚本内容（${content.split('\n').length} 行）`);
            clearTimeout(previewCopyTimerRef.current);
            previewCopyTimerRef.current = setTimeout(() => setPreviewCopied(false), 1800);
        }).catch(() => {
            toast.error('复制失败，请在脚本编辑器中手动复制');
        });
    }, [previewScript, toast]);

    useEffect(() => () => clearTimeout(previewCopyTimerRef.current), []);

    const handleSubmit = async (e) => {
        e.preventDefault();
        try {
            if (editingScript) {
                const updated = await api.updateScript(editingScript.id, formData);
                const changed = ['name', 'type', 'content', 'description', 'category', 'input_params', 'output_params']
                    .some(k => String(editingScript[k] ?? '') !== String(formData[k] ?? ''));
                if (changed) {
                    try { await api.createScriptVersion(editingScript.id, formData); } catch (_) {}
                }
                const scriptData = updated || formData;
                setScripts(prev => prev.map(s => s.id === editingScript.id ? {...s, ...scriptData} : s));
            } else {
                const created = await api.createScript(formData);
                if (created && created.id) {
                    try { await api.createScriptVersion(created.id, formData); } catch (_) {}
                    setScripts(prev => [created, ...prev]);
                    setCurrentPage(1);
                }
            }
            handleCloseModal();
        } catch (err) {
            alert(err.message);
        }
    };

    const handleDelete = async (e, script) => {
        e.preventDefault();
        e.stopPropagation();
        if (!confirm(`确定要删除脚本「${script.name}」吗？`)) return;
        try {
            await api.deleteScript(script.id);
            setScripts(prev => prev.filter(s => s.id !== script.id));
            setHiddenScripts(prev => prev.filter(s => s.id !== script.id));
        } catch (err) {
            alert('删除失败: ' + err.message);
        }
    };

    // ---- 批量导出 / 一键导入 ----
    const toggleSelectMode = () => {
        setSelectMode(prev => {
            if (prev) setSelectedIds(new Set());
            return !prev;
        });
    };

    const toggleSelected = (id) => {
        setSelectedIds(prev => {
            const next = new Set(prev);
            if (next.has(id)) next.delete(id);
            else next.add(id);
            return next;
        });
    };

    const handleSelectAll = () => {
        setSelectedIds(prev => {
            const allSelected = paginatedScripts.length > 0 && paginatedScripts.every(s => prev.has(s.id));
            if (allSelected) return new Set();
            return new Set([...prev, ...paginatedScripts.map(s => s.id)]);
        });
    };

    const handleBatchExport = async () => {
        const ids = [...selectedIds];
        if (ids.length === 0) {
            alert('请先勾选要导出的工具');
            return;
        }
        if (exporting) return;
        setExporting(true);
        try {
            await exportScriptsZip(ids);
        } catch (err) {
            alert('导出失败: ' + err.message);
        } finally {
            setExporting(false);
        }
    };

    const openImportModal = () => {
        setImportFile(null);
        setImportResult(null);
        setImportDragging(false);
        setImportOpen(true);
    };

    // 拖入 zip 文件：只接受 .zip，避免选到其它文件后导入报格式错误。
    const acceptImportFile = (file) => {
        if (!file) return;
        if (!/\.zip$/i.test(file.name || '') && file.type !== 'application/zip' && file.type !== 'application/x-zip-compressed') {
            toast.error('请选择 .zip 格式的导出包');
            return;
        }
        setImportFile(file);
        setImportResult(null);
    };

    const handleImportDrop = (e) => {
        e.preventDefault();
        e.stopPropagation();
        setImportDragging(false);
        if (importing) return;
        acceptImportFile(e.dataTransfer?.files?.[0]);
    };

    const handleImport = async () => {
        if (!importFile) {
            alert('请先选择 zip 文件');
            return;
        }
        if (importing) return;
        setImporting(true);
        setImportResult(null);
        try {
            const res = await importScriptsZip(importFile);
            setImportResult(res);
            if (res?.success) {
                await loadScripts(false, true);
                setImportOpen(false);
                toast.success(`导入成功 ${res.imported} 个工具`);
            }
        } catch (err) {
            setImportResult({success: false, message: err.message, errors: []});
        } finally {
            setImporting(false);
        }
    };

    const handleAiGenerate = async () => {
        if (!aiPrompt.trim()) return;
        if (aiGeneratingRef.current) return;
        aiGeneratingRef.current = true;
        aiStickBottomRef.current = true;
        saveRecentAiPrompt(aiPrompt);
        setAiGenerating(true);
        setAiGeneratedContent('');
        setAiError('');
        setAiThinking('');
        setAiThinkingDone(false);
        setAiThinkingOpen(true);
        const abortController = new AbortController();
        aiAbortRef.current = abortController;
        await api.aiGenerateScriptStream({
            prompt: aiPrompt,
            type: aiScriptType,
            onChunk: (chunk) => {
                setAiGeneratedContent(chunk);
            },
            onThinking: (text) => {
                setAiThinking(text);
            },
            onThinkingDone: () => {
                setAiThinkingDone(true);
                setAiThinkingOpen(false);
            },
            onError: (err) => {
                setAiError('AI生成失败: ' + err);
                setAiGenerating(false);
            },
            signal: abortController.signal,
        });
        setAiGenerating(false);
        aiGeneratingRef.current = false;
    };

    const handleAiCancel = () => {
        if (aiAbortRef.current) {
            aiAbortRef.current.abort();
            aiAbortRef.current = null;
        }
        aiGeneratingRef.current = false;
        setAiGenerating(false);
        setAiThinkingDone(true);
        setAiThinkingOpen(false);
    };

    const handleAiSave = () => {
        const el = document.querySelector('.app-content');
        if (el) scrollPosRef.current = el.scrollTop;
        const name = aiScriptName.trim() || 'AI生成的脚本';
        setFormData({
            name,
            type: aiScriptType,
            content: aiGeneratedContent,
            description: `由AI根据提示词生成: ${aiPrompt.slice(0, 100)}`,
        });
        setEditingScript(null);
        setShowAiModal(false);
        setShowModal(true);
    };

    const aiOutputRef = useRef(null);

    useEffect(() => {
        if (aiGenerating && aiOutputRef.current) {
            const ta = aiOutputRef.current.querySelector('textarea');
            if (ta) ta.scrollTop = ta.scrollHeight;
        }
    }, [aiGeneratedContent, aiGenerating]);

    useEffect(() => {
        const el = aiThinkingRef.current;
        if (el && aiStickBottomRef.current) {
            el.scrollTop = el.scrollHeight;
        }
    }, [aiThinking]);

    const handleThinkingScroll = () => {
        const el = aiThinkingRef.current;
        if (!el) return;
        aiStickBottomRef.current = (el.scrollHeight - el.scrollTop - el.clientHeight) < 40;
    };

    const AI_PROMPT_HISTORY_KEY = 'ai_script_prompt_history';

    const loadRecentAiPrompts = useCallback(() => {
        try {
            const list = JSON.parse(localStorage.getItem(AI_PROMPT_HISTORY_KEY) || '[]');
            setAiRecentPrompts(Array.isArray(list) ? list.slice(0, 5) : []);
        } catch (_) {
            setAiRecentPrompts([]);
        }
    }, []);

    const saveRecentAiPrompt = useCallback((prompt) => {
        const p = (prompt || '').trim();
        if (!p) return;
        setAiRecentPrompts((prev) => {
            const next = [p, ...prev.filter((x) => x !== p)].slice(0, 5);
            try {
                localStorage.setItem(AI_PROMPT_HISTORY_KEY, JSON.stringify(next));
            } catch (_) {}
            return next;
        });
    }, []);

    useEffect(() => {
        loadRecentAiPrompts();
    }, [loadRecentAiPrompts]);

    const handleAiClose = () => {
        if (aiGenerating) handleAiCancel();
        setShowAiModal(false);
        setAiPrompt('');
        setAiGeneratedContent('');
        setAiScriptName('');
        setAiScriptType('python');
        setAiError('');
        setAiThinking('');
        setAiThinkingDone(false);
        setAiThinkingOpen(true);
    };

    const [remoteDebugOpen, setRemoteDebugOpen] = useState(false);
    const [remoteDebugScript, setRemoteDebugScript] = useState(null);
    const [debugLoadingScriptId, setDebugLoadingScriptId] = useState(null);

    // 列表页调试前先按 ID 拉取最新脚本，避免页面停留期间脚本被修改后仍执行旧内容
    const openDebugForScript = async (script) => {
        if (debugLoadingScriptId) return;
        setDebugLoadingScriptId(script.id);
        try {
            const latest = await api.getScript(script.id);
            setRemoteDebugScript(latest && latest.content !== undefined ? latest : script);
        } catch (err) {
            console.error(err);
            // 拉取失败时退回列表数据，保证原有调试能力可用
            setRemoteDebugScript(script);
        } finally {
            setDebugLoadingScriptId(null);
        }
        setRemoteDebugOpen(true);
    };
    const [versionDrawerOpen, setVersionDrawerOpen] = useState(false);
    const [versionDrawerScript, setVersionDrawerScript] = useState(null);
    const [historyOpen, setHistoryOpen] = useState(false);
    const [historyTab, setHistoryTab] = useState('local');
    const [historyList, setHistoryList] = useState([]);
    const [historyLoading, setHistoryLoading] = useState(false);
    const [selectedHistoryId, setSelectedHistoryId] = useState(null);
    const [historyPage, setHistoryPage] = useState(1);
    const [historyTotal, setHistoryTotal] = useState(0);
    // 默认每页 20 条；键名带版本后缀，避免旧版本遗留的 10 条覆盖新默认值
    const [historyPageSize, setHistoryPageSize] = usePersistedState('scriptHistoryPageSize.v2', 20);
    const [historySearchId, setHistorySearchId] = useState('');
    const [searchedTask, setSearchedTask] = useState(null);
    const [searchedTaskLoading, setSearchedTaskLoading] = useState(false);
    const [historySelectedIds, setHistorySelectedIds] = useState([]);
    const [historyDeleting, setHistoryDeleting] = useState(false);
    const [canDeleteDebug, setCanDeleteDebug] = useState(false);

    // 调试历史模糊搜索：task_id / 脚本名称 / 执行参数，任一命中即可，复用 history 列表展示。
    const searchTaskById = async (page = 1, size) => {
        const q = historySearchId.trim();
        if (!apiBase) return;
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        setSearchedTaskLoading(true);
        try {
            const endpointMap = {local: 'debug-script', remote: 'remote-debug-tasks', agent: 'agent-debug-tasks'};
            const endpoint = endpointMap[historyTab] || 'debug-script';
            const params = new URLSearchParams({page: String(page), page_size: String(size || historyPageSize)});
            if (q) params.set('q', q);
            const resp = await fetch(`${apiBase}/api/${endpoint}/history?${params}`, { headers });
            const data = await resp.json();
            setHistoryList(data.items || []);
            setHistoryTotal(data.total != null ? data.total : (data.items || []).length);
            setHistoryPage(data.page || 1);
            setSearchedTask(q ? {keyword: q} : null);
            setSelectedHistoryId(null);
        } catch (_) {
            setHistoryList([]);
            setHistoryTotal(0);
        } finally {
            setSearchedTaskLoading(false);
        }
    };

    const clearSearchTask = () => {
        setHistorySearchId('');
        setSearchedTask(null);
        setSelectedHistoryId(null);
        openHistory(historyTab, 1, historyPageSize);
    };

    // 翻页/改每页条数：先落盘每页条数（否则受控 select 会跳回原值、下次进来也记不住），
    // 再按当前是否处于模糊搜索态选择对应的取数接口。
    const goHistoryPage = (page, size) => {
        const ps = size || historyPageSize;
        if (size) setHistoryPageSize(size);
        if (searchedTask) {
            searchTaskById(page, ps);
        } else {
            openHistory(historyTab, page, ps);
        }
    };

    const openHistory = async (tab, page = 1, pageSize) => {
        if (!apiBase) return;
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        if (cmdbBase && (tab === 'local' || tab === 'remote')) {
            try {
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=script-debug&resource_id=*&permission=script-debug:read`, { headers });
                if (res.ok) {
                    const data = await res.json();
                    if (!data.allowed) {
                        alert('⚠️ 权限不足: 无权限查看调试历史');
                        return;
                    }
                }
            } catch (_) {}
        }
        setHistoryOpen(true);
        setHistoryTab(tab || 'local');
        setSelectedHistoryId(null);
        setHistorySelectedIds([]);
        setSearchedTask(null);
        setHistorySearchId('');
        setHistoryLoading(true);
        const ps = pageSize != null ? pageSize : historyPageSize;
        try {
            const endpointMap = {local: 'debug-script', remote: 'remote-debug-tasks', agent: 'agent-debug-tasks'};
            const endpoint = endpointMap[tab] || 'debug-script';
            const resp = await fetch(`${apiBase}/api/${endpoint}/history?page=${page}&page_size=${ps}`, { headers });
            const data = await resp.json();
            setHistoryList(data.items || []);
            setHistoryTotal(data.total != null ? data.total : (data.items || []).length);
            setHistoryPage(data.page || 1);
        } catch (_) {
        } finally {
            setHistoryLoading(false);
        }
    };

    const historyTotalPages = Math.max(1, Math.ceil(historyTotal / historyPageSize));

    // 调试历史删除权限：无 script-debug:delete 时不渲染勾选与删除入口
    useEffect(() => {
        api.checkPermission('script-debug', '*', 'script-debug:delete')
            .then(r => setCanDeleteDebug(!!(r && r.allowed)))
            .catch(() => setCanDeleteDebug(false));
    }, []);

    // 列表刷新后剔除已不在当前页（或已被删除）的选中项
    useEffect(() => {
        setHistorySelectedIds(prev => prev.length ? prev.filter(id => historyList.some(it => it.id === id)) : prev);
    }, [historyList]);

    const debugDeleteFn = {
        local: api.batchDeleteDebugTasks,
        remote: api.batchDeleteRemoteDebugTasks,
        agent: api.batchDeleteAgentDebugTasks,
    }[historyTab];
    const debugTabLabel = {local: '本地', remote: '远程', agent: 'Agent'}[historyTab] || '';
    // 调试历史「执行方式」徽标配色：远程=蓝、Agent=深蓝，用颜色区分类型
    const debugTabTone = {
        remote: {border: '1px solid rgba(59,130,246,0.4)', background: 'rgba(59,130,246,0.12)', color: '#3b82f6'},
        agent: {border: '1px solid rgba(29,78,216,0.55)', background: 'rgba(29,78,216,0.18)', color: '#1d4ed8'},
    }[historyTab] || {border: '1px solid rgba(59,130,246,0.4)', background: 'rgba(59,130,246,0.12)', color: '#3b82f6'};
    // 运行中的记录后端会跳过删除，前端同样不允许勾选
    const debugLocked = (item) => item.status === 'running';
    const debugDeletableIds = historyList.filter(it => !debugLocked(it)).map(it => it.id);
    const debugAllSelected = canDeleteDebug && debugDeletableIds.length > 0
        && debugDeletableIds.every(id => historySelectedIds.includes(id));

    const toggleDebugSelectAll = () => setHistorySelectedIds(debugAllSelected ? [] : debugDeletableIds);
    const toggleDebugSelect = (id) => {
        setHistorySelectedIds(prev => prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]);
    };

    const deleteDebugRecords = async (ids) => {
        if (!debugDeleteFn || !ids.length || historyDeleting) return;
        if (!window.confirm(`确定删除选中的 ${ids.length} 条${debugTabLabel}调试记录吗？此操作不可恢复。`)) return;
        setHistoryDeleting(true);
        try {
            const res = await debugDeleteFn(ids);
            const deleted = (res && res.deleted) || ids.length;
            setHistorySelectedIds([]);
            if (ids.includes(selectedHistoryId)) setSelectedHistoryId(null);
            // 当前页可能被删空，回退到仍然存在的最后一页
            const maxPage = Math.max(1, Math.ceil(Math.max(0, historyTotal - deleted) / historyPageSize));
            const target = Math.min(historyPage, maxPage);
            if (searchedTask) {
                searchTaskById(target);
            } else {
                openHistory(historyTab, target);
            }
        } catch (e) {
            alert(`删除失败：${e.message || e}`);
        } finally {
            setHistoryDeleting(false);
        }
    };

    const statusLabel = {
        running: '运行中',
        completed: '已完成',
        failed: '失败',
        cancelled: '已取消',
    };

    const formatTime = (t) => {
        if (!t) return '—';
        const hasTz = t.endsWith('Z') || /[+-]\d{2}:\d{2}$/.test(t);
        return new Date(hasTz ? t : t + 'Z').toLocaleString('zh-CN', {timeZone: 'Asia/Shanghai'});
    };

    useEffect(() => {
        if (historyOpen) {
            document.body.style.overflow = 'hidden';
        } else {
            document.body.style.overflow = '';
        }
        return () => { document.body.style.overflow = ''; };
    }, [historyOpen]);

    const handleLogout = async () => {
        await logout();
        navigate('/login', {replace: true});
    };

    const typeLabel = (type) => SCRIPT_TYPES.find((t) => t.value === type)?.label || type;

    const listScriptsSource = viewHidden ? hiddenScripts : scripts;
    const categories = ['all', ...new Set(listScriptsSource.map(s => s.category).filter(Boolean))];
    const filteredScripts = listScriptsSource.filter(s => {
        const matchesSearch = s.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
            (s.description && s.description.toLowerCase().includes(searchQuery.toLowerCase()));
        const matchesCategory = selectedCategory === 'all' || s.category === selectedCategory;
        return matchesSearch && matchesCategory;
    });
    const totalPages = Math.max(1, Math.ceil(filteredScripts.length / pageSize));
    const paginatedScripts = filteredScripts.slice((currentPage - 1) * pageSize, currentPage * pageSize);

    // 每页条数改大（如 10→100）后总页数会变少，持久化的页码可能越界导致列表显示为空，这里夹回最后一页。
    // 必须等数据加载完再夹，否则首屏 scripts 还是空数组会把刷新前记住的页码清掉。
    useEffect(() => {
        if (!loading && filteredScripts.length > 0 && currentPage > totalPages) setCurrentPage(totalPages);
    }, [loading, filteredScripts.length, currentPage, totalPages]);

    if (!user) return <Navigate to="/login" replace />;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="工具库"
                    subtitle="工具列表"
                    brandIcon="bi bi-terminal"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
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
    if (noPermission) return <NoPermissionPage message="您没有访问工具库的权限，请联系管理员" onLogout={handleLogout} />;

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="工具库"
                subtitle="工具列表"
                brandIcon="bi bi-terminal"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />


            <div className="app-content wrap-flat script-list-page">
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
                            <div className="script-search-box">
                                <span className="search-icon">
                                    <i className="bi bi-search"></i>
                                </span>
                                <input
                                    type="text"
                                    placeholder="搜索脚本..."
                                    value={searchQuery}
                                    onChange={e => { setSearchQuery(e.target.value); setCurrentPage(1); }}
                                    className="script-search-input"
                                />
                            </div>

                        <button className="btn btn-default" onClick={() => navigate('/scripts/new')}>
                            <i className="bi bi-plus-circle"></i>
                            新建工具
                        </button>
                        <button className={`btn btn-default ${selectMode ? 'is-active' : ''}`} onClick={toggleSelectMode} title="勾选多个工具后导出为 zip（含参数与依赖包）"
                                style={selectMode ? {background: '#f59e0b', color: '#fff', border: 'none'} : undefined}>
                            <i className="bi bi-check2-square"></i> {selectMode ? '取消选择' : '批量导出'}
                        </button>
                        {selectMode && (
                            <>
                                <button className="btn btn-default" onClick={handleSelectAll}>
                                    {paginatedScripts.length > 0 && paginatedScripts.every(s => selectedIds.has(s.id)) ? '取消全选' : '全选本页'}
                                </button>
                                <button className="btn btn-default" onClick={handleBatchExport} disabled={exporting || selectedIds.size === 0} style={{color: 'var(--green)', opacity: (exporting || selectedIds.size === 0) ? 0.5 : 1}}>
                                    <i className={exporting ? 'bi bi-arrow-repeat spin' : 'bi bi-download'}></i> {exporting ? '导出中...' : `导出 (${selectedIds.size})`}
                                </button>
                            </>
                        )}
                        <button className="btn btn-default" onClick={openImportModal} title="从导出的 zip 包一键导入工具（含参数与依赖包）">
                            <i className="bi bi-upload"></i> 一键导入
                        </button>
                        <button className="btn btn-default" onClick={() => setShowAiModal(true)} disabled={!canAiGenerate} style={{opacity: canAiGenerate ? 1 : 0.5}}>
                            <i className="bi bi-robot"></i> 一键生成
                        </button>
                        <button className="btn btn-default" onClick={() => openHistory(historyTab, 1)}>
                            <i className="bi bi-clock-history"></i> 调试历史
                        </button>
                        <button className={`btn btn-default ${viewHidden ? 'is-active' : ''}`} onClick={() => toggleHiddenView(false)} style={{color: viewHidden ? 'var(--green)' : undefined}}>
                            <i className="bi bi-eye-slash"></i> 隐藏脚本
                        </button>

                            <div className="view-toggle">
                                <button className={`view-toggle-btn ${viewMode === 'list' ? 'active' : ''}`} onClick={() => handleViewMode('list')} title="列表展示">
                                    <i className="bi bi-list-ul"/>
                                </button>
                                <button className={`view-toggle-btn ${viewMode === 'card' ? 'active' : ''}`} onClick={() => handleViewMode('card')} title="卡片展示">
                                    <i className="bi bi-grid-3x3-gap-fill"/>
                                </button>
                            </div>

                        <div className="skill-category-tabs">
                            {categories.map(cat => (
                                <button
                                    key={cat}
                                    className={`category-tab ${selectedCategory === cat ? 'active' : ''}`}
                                    onClick={() => {
                                        setSelectedCategory(cat);
                                        setCurrentPage(1);
                                    }}
                                >
                                    {cat === 'all' ? '全部' : cat}
                                </button>
                            ))}
                        </div>
                    </div>
                </div>

                <div className="script-scroll-content">
                {viewHidden ? (
                    hiddenLoading ? (
                        <div className="loading-container">
                            <div className="loading-spinner"></div>
                            <p>加载中...</p>
                        </div>
                    ) : hiddenScripts.length === 0 ? (
                        <div className="empty-state">
                            <div className="empty-icon"><i className="bi bi-eye-slash"></i></div>
                            <h3>暂无隐藏脚本</h3>
                            <p>隐藏的脚本会显示在这里</p>
                        </div>
                    ) : filteredScripts.length === 0 ? (
                        <div className="empty-state">
                            <div className="empty-icon">🔍</div>
                            <h3>未找到匹配的脚本</h3>
                            <p>尝试使用其他关键词搜索</p>
                        </div>
                    ) : viewMode === 'card' ? (
                        <div className="inspection-card-grid">
                            {paginatedScripts.map((script, index) => (
                                <div key={script.id} className={`inspection-card ${script.user_id === 'system' || script.category === '巡检工具' ? 'is-system' : ''} ${script.category === '资产发现' ? 'is-discovery' : ''}`} style={{animationDelay: `${0.04 * index}s`}}
                                    onClick={() => openPreview(script)}>
                                    <div className="inspection-card-header">
                                        <div className="inspection-card-icon">
                                            <img
                                                src={scriptLogo(script.type)}
                                                alt={script.type}
                                                style={{width: 24, height: 24, objectFit: 'contain'}}
                                            />
                                        </div>
                                        <div className="inspection-card-info">
                                            <div className="inspection-card-name">{script.name}</div>
                                        </div>
                                    </div>
                                    <div className="inspection-card-body">
                                        <div className="inspection-card-detail" style={{
                                            overflow: 'hidden',
                                            display: '-webkit-box',
                                            WebkitLineClamp: 2,
                                            WebkitBoxOrient: 'vertical',
                                            lineHeight: 1.5,
                                            maxHeight: '3em',
                                            cursor: 'pointer',
                                        }} title={script.description || ''}>
                                            {script.description || '暂无描述'}
                                        </div>
                                        <div className="inspection-card-detail" style={{fontSize: 11, color: 'var(--text-3)'}}>
                                            <i className="bi bi-person" style={{marginRight: 4}}/>{script.username || '—'}
                                            <span style={{marginLeft: 12}}><i className="bi bi-clock" style={{marginRight: 4}}/>{script.updated_at ? new Date(script.updated_at).toLocaleString('zh-CN') : '—'}</span>
                                        </div>
                                        <div style={{display: 'flex', gap: 4, marginTop: 4}}>
                                            <span className={`script-item-badge ${script.category === '资产发现' ? 'badge-purple' : 'badge-yellow'}`}
                                                style={{fontSize: 10, padding: '1px 6px'}}>
                                                {script.category || '工具'}
                                            </span>
                                            <span className={`script-item-badge ${script.type === 'python' ? 'badge-blue' : 'badge-amber'}`}
                                                style={{fontSize: 10, padding: '1px 6px'}}>
                                                {typeLabel(script.type)}
                                            </span>
                                            <span
                                                className={`script-item-badge ${script.debug_status === '已通过' ? 'badge-green' : 'badge-red'}`}
                                                style={{fontSize: 10, padding: '1px 6px'}}
                                            >
                                                {script.debug_status || '未通过'}
                                            </span>
                                            <span className="script-item-badge badge-purple" style={{fontSize: 10, padding: '1px 6px'}}>
                                                <i className="bi bi-eye-slash" style={{marginRight: 2}}/>已隐藏
                                            </span>
                                        </div>
                                    </div>
                                    <div className="inspection-card-actions" onClick={e => e.stopPropagation()}>
                                        {script.user_id !== 'system' && (
                                        <button className="btn" onClick={() => openDebugForScript(script)} title="调试"
                                            disabled={debugLoadingScriptId === script.id}
                                            style={{fontSize: 12, padding: '4px 8px', background: 'none', gap: 2, color: 'var(--text)'}}>
                                            <i className={debugLoadingScriptId === script.id ? 'bi bi-arrow-repeat spin' : 'bi bi-play-fill'} style={{color: 'rgb(34, 197, 94)'}}/>{debugLoadingScriptId === script.id ? '加载中' : '调试'}
                                        </button>
                                        )}
                                        <button className="btn" onClick={() => { setVersionDrawerScript(script); setVersionDrawerOpen(true); }} title="版本管理"
                                            style={{fontSize: 12, padding: '4px 8px', background: 'none', color: 'var(--text)'}}>
                                            <i className="bi bi-clock-history" style={{color: 'rgb(107, 114, 128)'}}/> 版本
                                        </button>
                                        {canOpenScriptEditor(script) && (
                                            <button className="btn" onClick={() => navigate(`/scripts/${script.id}`)} title={script.user_id === 'system' ? '编辑（内置巡检工具仅可修改「是否隐藏脚本」）' : '编辑'}
                                                style={{fontSize: 12, padding: '4px 8px', background: 'none', color: 'var(--text)'}}>
                                                <i className="bi bi-pencil" style={{color: 'rgb(107, 114, 128)'}}/> 编辑
                                            </button>
                                        )}
                                        {script.user_id !== 'system' && (
                                            <button className="btn" onClick={(e) => handleDelete(e, script)} title="删除"
                                                style={{fontSize: 12, padding: '4px 8px', background: 'none', color: '#ef4444'}}>
                                                <i className="bi bi-trash-fill"/> 删除
                                            </button>
                                        )}
                                    </div>
                                </div>
                            ))}
                        </div>
                    ) : (
                        <div className="script-list-container">
                            <div className="script-card-list">
                                {paginatedScripts.map((script, index) => (
                                    <div key={script.id} className={`script-item ${script.user_id === 'system' || script.category === '巡检工具' ? 'is-system' : ''} ${script.category === '资产发现' ? 'is-discovery' : ''}`} style={{animationDelay: `${0.04 * index}s`, cursor: 'pointer', position: 'relative'}}
                                        onClick={() => { if (!selectMode) openPreview(script); }}>
                                        {selectMode && (
                                            <input type="checkbox" checked={selectedIds.has(script.id)} onChange={() => toggleSelected(script.id)}
                                                onClick={e => e.stopPropagation()}
                                                style={{position: 'absolute', top: 12, right: 12, width: 18, height: 18, cursor: 'pointer', zIndex: 2}} />
                                        )}
                                        <div className="script-item-row-top">
                                            <span className="script-item-name">
                                                <img
                                                    src={scriptLogo(script.type)}
                                                    alt={script.type}
                                                    style={{width: 20, height: 20, verticalAlign: 'middle', objectFit: 'contain', marginRight: 6}}
                                                />
                                                {script.name}
                                            </span>
                                            <span className={`script-item-badge ${script.type === 'python' ? 'badge-blue' : 'badge-amber'}`}>
                                                {typeLabel(script.type)}
                                            </span>
                                            <span className={`script-item-badge ${script.category === '资产发现' ? 'badge-purple' : 'badge-yellow'}`}>
                                                {script.category || '工具'}
                                            </span>
                                            <span
                                                className={`script-item-badge ${script.debug_status === '已通过' ? 'badge-green' : 'badge-red'}`}
                                            >
                                                {script.debug_status || '未通过'}
                                            </span>
                                            <span className="script-item-badge badge-purple">
                                                <i className="bi bi-eye-slash" style={{marginRight: 2}}/>已隐藏
                                            </span>
                                        </div>
                                        <div className="script-item-row-bottom">
                                            <span className="script-item-desc">{script.description || '暂无描述'}</span>
                                            <div className="script-item-meta">
                                                <div className="script-item-meta-cell">
                                                    <span className="meta-label">创建者</span>
                                                    <span className="meta-val">{script.username || '—'}</span>
                                                </div>
                                                <div className="script-item-meta-cell">
                                                    <span className="meta-label">更新时间</span>
                                                    <span className="meta-val">{script.updated_at ? new Date(script.updated_at).toLocaleString('zh-CN') : '—'}</span>
                                                </div>
                                                <div className="script-item-meta-cell script-item-actions">
                                                    {script.user_id !== 'system' && (
                                                    <button className="btn-sm ts" style={{fontSize: 12}}
                                                            onClick={(e) => { e.stopPropagation(); setRemoteDebugScript(script); setRemoteDebugOpen(true); }}>
                                                        <i className="bi bi-play-fill" style={{marginRight: 2}}/> 调试
                                                    </button>
                                                    )}
                                                    <button className="btn-icon" style={{fontSize: 12}}
                                                            onClick={(e) => { e.stopPropagation(); setVersionDrawerScript(script); setVersionDrawerOpen(true); }}
                                                            title="版本管理">
                                                        <i className="bi bi-clock-history"/> 版本
                                                    </button>
                                                    {canOpenScriptEditor(script) && (
                                                        <button className="btn-icon" onClick={(e) => { e.stopPropagation(); navigate(`/scripts/${script.id}`); }} title={script.user_id === 'system' ? '编辑（内置巡检工具仅可修改「是否隐藏脚本」）' : '编辑'}>
                                                            <i className="bi bi-pencil-fill"/> 编辑
                                                        </button>
                                                    )}
                                                    {script.user_id !== 'system' && (
                                                        <button className="btn-icon btn-danger" onClick={(e) => handleDelete(e, script)} title="删除">
                                                            <i className="bi bi-trash-fill"/> 删除
                                                        </button>
                                                    )}
                                                </div>
                                            </div>
                                        </div>
                                    </div>
                                ))}
                            </div>
                        </div>
                    )
                ) : loading ? (
                    <div className="loading-container">
                        <div className="loading-spinner"></div>
                        <p>加载中...</p>
                    </div>
                ) : scripts.length === 0 ? (
                    <div className="empty-state">
                        <div className="empty-icon"><i className="bi bi-terminal"></i></div>
                        <h3>暂无脚本</h3>
                        <p>点击上方按钮创建第一个工具</p>
                    </div>
                ) : filteredScripts.length === 0 ? (
                    <div className="empty-state">
                        <div className="empty-icon">🔍</div>
                        <h3>未找到匹配的脚本</h3>
                        <p>尝试使用其他关键词搜索</p>
                    </div>
                ) : viewMode === 'card' ? (
                    <div className="inspection-card-grid">
                        {paginatedScripts.map((script, index) => (
                            <div key={script.id} className={`inspection-card ${script.user_id === 'system' || script.category === '巡检工具' ? 'is-system' : ''} ${script.category === '资产发现' ? 'is-discovery' : ''}`} style={{animationDelay: `${0.04 * index}s`, position: 'relative'}}
                                onClick={() => { if (!selectMode) openPreview(script); }}>
                                {selectMode && (
                                    <input type="checkbox" checked={selectedIds.has(script.id)} onChange={() => toggleSelected(script.id)}
                                        onClick={e => e.stopPropagation()}
                                        style={{position: 'absolute', top: 12, right: 12, width: 18, height: 18, cursor: 'pointer', zIndex: 2}} />
                                )}
                                <div className="inspection-card-header">
                                    <div className="inspection-card-icon">
                                        <img
                                            src={scriptLogo(script.type)}
                                            alt={script.type}
                                            style={{width: 24, height: 24, objectFit: 'contain'}}
                                        />
                                    </div>
                                    <div className="inspection-card-info">
                                        <div className="inspection-card-name">{script.name}</div>
                                    </div>
                                </div>
                                <div className="inspection-card-body">
                                    <div className="inspection-card-detail" style={{
                                        overflow: 'hidden',
                                        display: '-webkit-box',
                                        WebkitLineClamp: 2,
                                        WebkitBoxOrient: 'vertical',
                                        lineHeight: 1.5,
                                        maxHeight: '3em',
                                        cursor: 'pointer',
                                    }} title={script.description || ''}>
                                        {script.description || '暂无描述'}
                                    </div>
                                    <div className="inspection-card-detail" style={{fontSize: 11, color: 'var(--text-3)'}}>
                                        <i className="bi bi-person" style={{marginRight: 4}}/>{script.username || '—'}
                                        <span style={{marginLeft: 12}}><i className="bi bi-clock" style={{marginRight: 4}}/>{script.updated_at ? new Date(script.updated_at).toLocaleString('zh-CN') : '—'}</span>
                                    </div>
                                    <div style={{display: 'flex', gap: 4, marginTop: 4}}>
                                        <span className={`script-item-badge ${script.category === '资产发现' ? 'badge-purple' : 'badge-yellow'}`}
                                            style={{fontSize: 10, padding: '1px 6px'}}>
                                            {script.category || '工具'}
                                        </span>
                                        <span className={`script-item-badge ${script.type === 'python' ? 'badge-blue' : 'badge-amber'}`}
                                            style={{fontSize: 10, padding: '1px 6px'}}>
                                            {typeLabel(script.type)}
                                        </span>
                                        <span
                                            className={`script-item-badge ${script.debug_status === '已通过' ? 'badge-green' : 'badge-red'}`}
                                            style={{fontSize: 10, padding: '1px 6px'}}
                                        >
                                            {script.debug_status || '未通过'}
                                        </span>
                                    </div>
                                </div>
                                <div className="inspection-card-actions" onClick={e => e.stopPropagation()}>
                                    {script.user_id !== 'system' && (
                                    <button className="btn" onClick={() => { setRemoteDebugScript(script); setRemoteDebugOpen(true); }} title="调试"
                                        style={{fontSize: 12, padding: '4px 8px', background: 'none', gap: 2, color: 'var(--text)'}}>
                                        <i className="bi bi-play-fill" style={{color: 'rgb(34, 197, 94)'}}/>调试
                                    </button>
                                    )}
                                    <button className="btn" onClick={() => { setVersionDrawerScript(script); setVersionDrawerOpen(true); }} title="版本管理"
                                        style={{fontSize: 12, padding: '4px 8px', background: 'none', color: 'var(--text)'}}>
                                        <i className="bi bi-clock-history" style={{color: 'rgb(107, 114, 128)'}}/> 版本
                                    </button>
                                    {canOpenScriptEditor(script) && (
                                        <button className="btn" onClick={() => navigate(`/scripts/${script.id}`)} title={script.user_id === 'system' ? '编辑（内置巡检工具仅可修改「是否隐藏脚本」）' : '编辑'}
                                            style={{fontSize: 12, padding: '4px 8px', background: 'none', color: 'var(--text)'}}>
                                            <i className="bi bi-pencil" style={{color: 'rgb(107, 114, 128)'}}/> 编辑
                                        </button>
                                    )}
                                    {script.user_id !== 'system' && (
                                        <button className="btn" onClick={(e) => handleDelete(e, script)} title="删除"
                                            style={{fontSize: 12, padding: '4px 8px', background: 'none', color: '#ef4444'}}>
                                            <i className="bi bi-trash-fill"/> 删除
                                        </button>
                                    )}
                                </div>
                            </div>
                        ))}
                    </div>
                ) : (
                    <div className="script-list-container">
                        <div className="script-card-list">
                            {paginatedScripts.map((script, index) => (
                                <div key={script.id} className={`script-item ${script.user_id === 'system' || script.category === '巡检工具' ? 'is-system' : ''} ${script.category === '资产发现' ? 'is-discovery' : ''}`} style={{animationDelay: `${0.04 * index}s`, cursor: 'pointer'}}
                                    onClick={() => openPreview(script)}>
                                    <div className="script-item-row-top">
                                        <span className="script-item-name">
                                            <img
                                                src={scriptLogo(script.type)}
                                                alt={script.type}
                                                style={{width: 20, height: 20, verticalAlign: 'middle', objectFit: 'contain', marginRight: 6}}
                                            />
                                            {script.name}
                                        </span>
                                        <span className={`script-item-badge ${script.type === 'python' ? 'badge-blue' : 'badge-amber'}`}>
                                            {typeLabel(script.type)}
                                        </span>
                                        <span className={`script-item-badge ${script.category === '资产发现' ? 'badge-purple' : 'badge-yellow'}`}>
                                            {script.category || '工具'}
                                        </span>
                                        <span
                                            className={`script-item-badge ${script.debug_status === '已通过' ? 'badge-green' : 'badge-red'}`}
                                        >
                                            {script.debug_status || '未通过'}
                                        </span>
                                    </div>
                                    <div className="script-item-row-bottom">
                                        <span className="script-item-desc">{script.description || '暂无描述'}</span>
                                        <div className="script-item-meta">
                                            <div className="script-item-meta-cell">
                                                <span className="meta-label">创建者</span>
                                                <span className="meta-val">{script.username || '—'}</span>
                                            </div>
                                            <div className="script-item-meta-cell">
                                                <span className="meta-label">更新时间</span>
                                                <span className="meta-val">{script.updated_at ? new Date(script.updated_at).toLocaleString('zh-CN') : '—'}</span>
                                            </div>
                                            <div className="script-item-meta-cell script-item-actions">
                                                {script.user_id !== 'system' && (
                                                <button className="btn-sm ts" style={{fontSize: 12}}
                                                        onClick={(e) => { e.stopPropagation(); setRemoteDebugScript(script); setRemoteDebugOpen(true); }}>
                                                    <i className="bi bi-play-fill" style={{marginRight: 2}}/> 调试
                                                </button>
                                                )}
<button className="btn-icon" style={{fontSize: 12}}
                                                  onClick={(e) => { e.stopPropagation(); setVersionDrawerScript(script); setVersionDrawerOpen(true); }}
                                                  title="版本管理">
                                              <i className="bi bi-clock-history"/> 版本
                                          </button>
                                          {canOpenScriptEditor(script) && (
                                              <button className="btn-icon" onClick={(e) => { e.stopPropagation(); navigate(`/scripts/${script.id}`); }} title={script.user_id === 'system' ? '编辑（内置巡检工具仅可修改「是否隐藏脚本」）' : '编辑'}>
                                                  <i className="bi bi-pencil-fill"/> 编辑
                                              </button>
                                          )}
                                                {script.user_id !== 'system' && (
                                                    <button className="btn-icon btn-danger" onClick={(e) => handleDelete(e, script)} title="删除">
                                                        <i className="bi bi-trash-fill"/> 删除
                                                    </button>
                                                )}
                                            </div>
                                        </div>
                                    </div>
                                </div>
                            ))}
                        </div>
                    </div>
                )}
                </div>

                {filteredScripts.length > 0 && (
                    <div className="pagination script-fixed-pagination">
                        <span className="pagination-info">共 {filteredScripts.length} 条，第 {currentPage}/{totalPages} 页</span>
<select className="pagination-size-select" value={pageSize}
                            onChange={(e) => setPageSize(Number(e.target.value))}>
                            <option value={10}>10 条</option>
                            <option value={20}>20 条</option>
                            <option value={50}>50 条</option>
                            <option value={100}>100 条</option>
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

                <Modal
                    open={!!previewScript}
                    title={previewScript ? (
                        <span className="script-preview-title">
                            <span className="script-preview-title-text" title={previewScript.name}>
                                {previewScript.name}
                            </span>
                            <span className="script-preview-info-wrap">
                                <i className="bi bi-info-circle script-preview-info-icon"/>
                                <div className="script-preview-info-pop">
                                    <div className="script-preview-meta">
                                        <span><i className="bi bi-person" style={{marginRight: 4}}/>{previewScript.username || '—'}</span>
                                        <span><i className="bi bi-clock" style={{marginRight: 4}}/>{previewScript.updated_at ? new Date(previewScript.updated_at).toLocaleString('zh-CN') : '—'}</span>
                                        <span><i className="bi bi-list-ol" style={{marginRight: 4}}/>{(previewScript.content || '').split('\n').length} 行</span>
                                    </div>
                                    <div className="script-preview-badges">
                                        <span className={`script-item-badge ${previewScript.category === '资产发现' ? 'badge-purple' : 'badge-yellow'}`}>
                                            {previewScript.category || '工具'}
                                        </span>
                                        <span className={`script-item-badge ${previewScript.type === 'python' ? 'badge-blue' : 'badge-amber'}`}>
                                            {typeLabel(previewScript.type)}
                                        </span>
                                        <span className={`script-item-badge ${previewScript.debug_status === '已通过' ? 'badge-green' : 'badge-red'}`}>
                                            {previewScript.debug_status || '未通过'}
                                        </span>
                                        {previewScript.is_hidden && (
                                            <span className="script-item-badge badge-purple">
                                                <i className="bi bi-eye-slash" style={{marginRight: 2}}/>已隐藏
                                            </span>
                                        )}
                                    </div>
                                    <p className="script-preview-desc">{previewScript.description || '暂无描述'}</p>
                                    {(parseParams(previewScript.input_params).length > 0 || parseParams(previewScript.output_params).length > 0) && (
                                        <div className="script-preview-params">
                                            {parseParams(previewScript.input_params).length > 0 && (
                                                <div className="script-preview-param-row">
                                                    <span className="script-preview-param-label">入参</span>
                                                    {parseParams(previewScript.input_params).map((p, i) => (
                                                        <span key={`in-${i}`} className="script-preview-param-chip" title={p.name || p.id}>
                                                            {p.name || p.id || '参数'}{p.required ? ' *' : ''}
                                                        </span>
                                                    ))}
                                                </div>
                                            )}
                                            {parseParams(previewScript.output_params).length > 0 && (
                                                <div className="script-preview-param-row">
                                                    <span className="script-preview-param-label">出参</span>
                                                    {parseParams(previewScript.output_params).map((p, i) => (
                                                        <span key={`out-${i}`} className="script-preview-param-chip script-preview-param-chip-out" title={p.name || p.id}>
                                                            {p.name || p.id || '参数'}
                                                        </span>
                                                    ))}
                                                </div>
                                            )}
                                        </div>
                                    )}
                                </div>
                            </span>
                            {previewLoading && (
                                <span className="script-preview-refreshing">
                                    <i className="bi bi-arrow-repeat"/> 同步最新内容…
                                </span>
                            )}
                            {/* 一键复制脚本内容 */}
                            <button type="button" className="script-preview-edit-btn script-preview-copy-btn"
                                    onClick={handleCopyPreviewContent}
                                    title={previewCopied ? '已复制到剪贴板' : '一键复制脚本内容'}>
                                <i className={`bi ${previewCopied ? 'bi-check-lg' : 'bi-clipboard'}`}/>
                            </button>
                            {canOpenScriptEditor(previewScript) && (
                                <button type="button" className="script-preview-edit-btn" onClick={handlePreviewEdit}
                                    title={previewScript.user_id === 'system' ? '内置巡检工具仅可修改「是否隐藏脚本」' : '编辑'}>
                                    <i className="bi bi-pencil-square"/>
                                </button>
                            )}
                        </span>
                    ) : '脚本预览'}
                    onClose={closePreview}
                    width={1280}
                    icon={previewScript
                        ? <img src={scriptLogo(previewScript.type)} alt={previewScript.type}
                               style={{width: 22, height: 22, objectFit: 'contain'}}/>
                        : null}
                >
                    {previewScript && (
                        <div className="script-preview-modal">
                            <CodeEditor
                                value={previewScript.content || ''}
                                type={previewScript.type || 'python'}
                                readOnly
                                minHeight="min(88vh, calc(100vh - 112px))"
                            />
                        </div>
                    )}
                </Modal>

                <Modal
                    open={showModal}
                    title={editingScript ? '编辑脚本' : '新建脚本'}
                    onClose={handleCloseModal}
                    width={960}
                >
                    <form onSubmit={handleSubmit} className="modal-form">
                        <div className="form-row">
                            <div className="form-group" style={{flex: 1}}>
                                <label>脚本名称 *</label>
                                <input
                                    type="text"
                                    value={formData.name}
                                    onChange={(e) => setFormData({...formData, name: e.target.value})}
                                    placeholder="例如：数据清洗脚本"
                                    required
                                />
                            </div>
                            <div className="form-group" style={{flex: 0, minWidth: 140}}>
                                <label>类型</label>
                                <select
                                    value={formData.type}
                                    onChange={(e) => {
                                        const newType = e.target.value;
                                        setFormData((prev) => ({
                                            ...prev,
                                            type: newType,
                                            content: editingScript ? prev.content : TYPE_TEMPLATES[newType] || '',
                                        }));
                                    }}
                                >
                                    {SCRIPT_TYPES.map((t) => (
                                        <option key={t.value} value={t.value}>{t.label}</option>
                                    ))}
                                </select>
                            </div>
                        </div>

                        <div className="form-group">
                            <label>分类</label>
                            <CategoryInput
                                value={formData.category}
                                onChange={(e) => setFormData({...formData, category: e.target.value})}
                                options={[...new Set(scripts.map(s => s.category).filter(Boolean))]}
                                placeholder="工具"
                            />
                        </div>

                        <ParamEditor
                            title="入参定义"
                            icon="bi bi-box-arrow-in-right"
                            placeholderId="例如：host"
                            placeholderName="例如：主机地址"
                            paramsJson={formData.input_params}
                            onChange={(v) => setFormData({...formData, input_params: v})}
                            passwords={passwords}
                        />
                        <ParamEditor
                            title="出参定义"
                            icon="bi bi-box-arrow-right"
                            placeholderId="例如：result"
                            placeholderName="例如：执行结果"
                            paramsJson={formData.output_params}
                            onChange={(v) => setFormData({...formData, output_params: v})}
                        />

                        <div className="form-group">
                            <label>描述</label>
                            <input
                                type="text"
                                value={formData.description}
                                onChange={(e) => setFormData({...formData, description: e.target.value})}
                                placeholder="脚本功能简述..."
                            />
                        </div>

                        <div className="form-group">
                            <label>脚本内容</label>
                            <div className="code-editor-wrap">
                                <div className="code-editor-header">
                  <span className={`code-editor-lang ${formData.type}`}>
                    <><i className={`bi ${typeHeader(formData.type).icon}`}
                         style={{fontSize: 16, verticalAlign: 'middle', marginRight: 4}}/> {typeHeader(formData.type).label}</>
                  </span>
                                </div>
                                <div className="code-editor-body">
                                    <CodeEditor
                                        value={formData.content}
                                        onChange={handleScriptContentChange}
                                        type={formData.type}
                                        placeholder={typePlaceholder(formData.type)}
                                    />
                                </div>
                            </div>
                        </div>

                        <div className="modal-actions">
                            <button type="button" className="btn" onClick={handleCloseModal}>取消</button>
                            <button type="submit" className="btn btn-default">
                                <i className="bi bi-pencil-square"></i>
                                {editingScript ? '保存修改' : '创建脚本'}
                            </button>
                        </div>
                    </form>
                </Modal>

                {showAiModal && (
                    <div className="modal-overlay">
                        <div className="modal-box" style={{maxWidth: 960}}>
                            <div className="modal-header">
                                <div className="modal-title-group">
                                    <span className="modal-icon"><i className="bi bi-robot"/></span>
                                    <h3 className="modal-title">一键生成</h3>
                                </div>
                                <button className="modal-close" onClick={handleAiClose}>✕</button>
                            </div>
                            <div className="modal-accent"/>
                            <div className="modal-body" style={{padding: 0}}>
                                <div className="ai-script-layout">
                                    <div className="ai-script-left">
                                        <div className="form-group">
                                            <label>脚本名称</label>
                                            <input
                                                type="text"
                                                value={aiScriptName}
                                                onChange={(e) => setAiScriptName(e.target.value)}
                                                placeholder="输入脚本名称（可选）"
                                            />
                                        </div>
                                        <div className="form-group">
                                            <label>类型</label>
                                            <select value={aiScriptType} onChange={(e) => setAiScriptType(e.target.value)}>
                                                {SCRIPT_TYPES.map((t) => (
                                                    <option key={t.value} value={t.value}>{t.label}</option>
                                                ))}
                                            </select>
                                        </div>
                                        <div className="form-group" style={{flex: 1, display: 'flex', flexDirection: 'column'}}>
                                            <label>提示词</label>
                                            {aiRecentPrompts.length > 0 && (
                                                <div className="ai-recent-prompts">
                                                    <div className="ai-recent-prompts-label">
                                                        <i className="bi bi-clock-history"/> 最近使用
                                                    </div>
                                                    <div className="ai-recent-prompts-list">
                                                        {aiRecentPrompts.map((p, i) => (
                                                            <button
                                                                key={i}
                                                                type="button"
                                                                className="ai-recent-prompt-item"
                                                                title={p}
                                                                onClick={() => setAiPrompt(p)}
                                                                disabled={aiGenerating}
                                                            >
                                                                {p}
                                                            </button>
                                                        ))}
                                                    </div>
                                                </div>
                                            )}
                                            <textarea
                                                className="ai-script-prompt-area"
                                                value={aiPrompt}
                                                onChange={(e) => setAiPrompt(e.target.value)}
                                                placeholder="# 描述你要生成的脚本功能"
                                                disabled={aiGenerating}
                                            />
                                        </div>
                                    </div>
                                    <div className="ai-script-right">
                                        <div className="ai-script-output-header">
                                            <span><i className="bi bi-code-slash"></i> 生成效果</span>
                                            {aiGenerating && <span className="ai-script-generating-badge"><i className="bi bi-arrow-repeat spin"/> 生成中...</span>}
                                        </div>
                                        <div className="ai-script-output-body">
                                            {aiThinking && !aiThinkingDone && (
                                                <div className="ai-script-thinking">
                                                    <div className="ai-script-thinking-header">
                                                        <span className="ai-script-thinking-title">
                                                            <i className="bi bi-lightbulb"/> 思考过程
                                                        </span>
                                                        <span className="ai-script-thinking-action"><i className="bi bi-arrow-repeat spin"/></span>
                                                    </div>
                                                    <div className="ai-script-thinking-text" ref={aiThinkingRef} onScroll={handleThinkingScroll}>{aiThinking}</div>
                                                </div>
                                            )}
                                            {aiThinkingDone && aiThinking && (
                                                <div className="ai-script-thinking-collapsed" onClick={() => setAiThinkingOpen(o => !o)} title={aiThinkingOpen ? '收起思考过程' : '展开思考过程'}>
                                                    <span className="ai-script-thinking-title"><i className="bi bi-lightbulb"/> 思考过程</span>
                                                    <span className="ai-script-thinking-action"><i className={`bi ${aiThinkingOpen ? 'bi-chevron-up' : 'bi-chevron-down'}`}/></span>
                                                </div>
                                            )}
                                            {aiThinkingOpen && aiThinkingDone && aiThinking && (
                                                <div className="ai-script-thinking-expanded">
                                                    <div className="ai-script-thinking-text">{aiThinking}</div>
                                                </div>
                                            )}
                                            <div className="ai-script-output-result">
                                                {aiGeneratedContent ? (
                                                    <div ref={aiOutputRef} className="code-editor-wrap" style={{height: '100%'}}>
                                                        <div className="code-editor-header">
                                                            <span className={`code-editor-lang ${aiScriptType}`}>
                                                                <><i className={`bi ${typeHeader(aiScriptType).icon}`} style={{fontSize: 16, verticalAlign: 'middle', marginRight: 4}}/> {typeHeader(aiScriptType).label}</>
                                                            </span>
                                                        </div>
                                                        <div className="code-editor-body">
                                                            <CodeEditor
                                                                value={aiGeneratedContent}
                                                                onChange={(e) => setAiGeneratedContent(e.target.value)}
                                                                type={aiScriptType}
                                                                minHeight="0"
                                                            />
                                                        </div>
                                                    </div>
                                                ) : (
                                                    <div className="ai-script-output-empty">
                                                        {aiGenerating ? (
                                                            <span><i className="bi bi-arrow-repeat spin"/> AI 正在思考...</span>
                                                        ) : (
                                                            <span>在左侧输入提示词并点击「生成脚本」</span>
                                                        )}
                                                    </div>
                                                )}
                                            </div>
                                        </div>
                                        {aiError && <div className="ai-script-error">{aiError}</div>}
                                    </div>
                                </div>
                            </div>
                            <div className="modal-footer" style={{display: 'flex', justifyContent: 'space-between', gap: 12, padding: '12px 22px'}}>
                                <div>
                                    <button className="btn btn-default" onClick={handleAiGenerate} disabled={aiGenerating || !aiPrompt.trim()}>
                                        {aiGenerating ? (
                                            <><span style={{display: 'inline-block', width: 14, height: 14, border: '2px solid var(--border-2)', borderTopColor: 'var(--accent)', borderRadius: '50%', animation: 'spin .8s linear infinite', verticalAlign: 'middle', marginRight: 4}}/> 生成中...</>
                                        ) : (
                                            <><i className="bi bi-send-fill"></i> 生成脚本</>
                                        )}
                                    </button>
                                </div>
                                <div style={{display: 'flex', gap: 12}}>
                                    <button className="btn" onClick={handleAiClose}>关闭</button>
                                    <button className="btn btn-default" onClick={handleAiSave} disabled={!aiGeneratedContent.trim()}>
                                        <i className="bi bi-save"></i> 保存到工具库
                                    </button>
                                </div>
                            </div>
                        </div>
                    </div>
                )}

                {importOpen && (
                    <div className="modal-overlay" onClick={() => { if (!importing) setImportOpen(false); }}>
                        <div className="modal-box" style={{maxWidth: 860}} onClick={e => e.stopPropagation()}>
                            <div className="modal-header">
                                <div className="modal-title-group">
                                    <span className="modal-icon"><i className="bi bi-upload"/></span>
                                    <h3 className="modal-title">一键导入工具</h3>
                                </div>
                                <button className="modal-close" onClick={() => { if (!importing) setImportOpen(false); }}>✕</button>
                            </div>
                            <div className="modal-accent"/>
                            <div className="modal-body">
                                <p style={{marginTop: 0, color: 'var(--text-2)', fontSize: 13}}>
                                    选择从工具库导出的 zip 包，将同时恢复工具脚本、输入/输出参数与三方依赖包。
                                </p>
                                <input
                                    ref={importInputRef}
                                    type="file"
                                    accept=".zip,application/zip"
                                    style={{display: 'none'}}
                                    onChange={e => acceptImportFile(e.target.files?.[0])}
                                />
                                <div
                                    onClick={() => { if (!importing) importInputRef.current?.click(); }}
                                    onDragOver={(e) => { e.preventDefault(); e.stopPropagation(); if (!importing) setImportDragging(true); }}
                                    onDragEnter={(e) => { e.preventDefault(); e.stopPropagation(); if (!importing) setImportDragging(true); }}
                                    onDragLeave={(e) => { e.preventDefault(); e.stopPropagation(); setImportDragging(false); }}
                                    onDrop={handleImportDrop}
                                    style={{
                                        border: `2px dashed ${importDragging ? 'var(--primary, #3b82f6)' : 'var(--border-2)'}`,
                                        borderRadius: 8,
                                        padding: '40px 20px',
                                        textAlign: 'center',
                                        cursor: importing ? 'not-allowed' : 'pointer',
                                        background: importDragging ? 'var(--accent-bg, rgba(59,130,246,0.08))' : 'var(--surface-2, rgba(128,128,128,0.04))',
                                        transition: 'all 0.2s ease',
                                        opacity: importing ? 0.6 : 1,
                                    }}
                                >
                                    <i className="bi bi-cloud-arrow-up" style={{
                                        fontSize: 36,
                                        color: 'var(--text-3)',
                                        display: 'block',
                                        marginBottom: 12,
                                    }}></i>
                                    <div style={{fontSize: 14, color: 'var(--text-2)', marginBottom: 4}}>
                                        点击或拖入工具导出的 zip 文件
                                    </div>
                                    <div style={{fontSize: 12, color: 'var(--text-3)'}}>
                                        支持 .zip 格式；导入时自动恢复脚本、输入/输出参数与三方依赖包。
                                    </div>
                                </div>
                                {importFile && (
                                    <div style={{
                                        marginTop: 10,
                                        display: 'flex',
                                        alignItems: 'center',
                                        gap: 6,
                                        padding: '4px 10px',
                                        borderRadius: 4,
                                        background: 'rgba(59, 130, 246, 0.1)',
                                        color: 'var(--primary, #3b82f6)',
                                        fontSize: 12,
                                        fontWeight: 500,
                                    }}>
                                        <i className="bi bi-file-earmark-zip"/>
                                        <span>已选择: {importFile.name}</span>
                                    </div>
                                )}
                                {importResult && (
                                    <div style={{marginTop: 14, fontSize: 13}}>
                                        <div style={{color: importResult.success ? 'var(--green)' : '#ef4444', fontWeight: 600, marginBottom: 6}}>
                                            {importResult.success
                                                ? `导入成功 ${importResult.imported} 个工具`
                                                : `导入失败${importResult.message ? ': ' + importResult.message : ''}`}
                                        </div>
                                        {(importResult.created || []).map(c => (
                                            <div key={c.id}>✓ {c.name}（依赖 {c.deps} 个）</div>
                                        ))}
                                        {(importResult.errors || []).map((er, i) => (
                                            <div key={i} style={{color: '#ef4444'}}>✗ {er.name || `第 ${Number(er.index) + 1} 个`}: {er.error || er.message}</div>
                                        ))}
                                    </div>
                                )}
                            </div>
                            <div className="modal-actions">
                                <button className="btn" onClick={() => setImportOpen(false)} disabled={importing}>关闭</button>
                                <button className="btn btn-default" onClick={handleImport} disabled={!importFile || importing}>
                                    <i className={importing ? 'bi bi-arrow-repeat spin' : 'bi bi-upload'}></i> {importing ? '导入中...' : '开始导入'}
                                </button>
                            </div>
                        </div>
                    </div>
                )}

                {remoteDebugOpen && remoteDebugScript && (
                    <RemoteDebugDrawer
                        script={remoteDebugScript}
                        onClose={() => { setRemoteDebugOpen(false); setRemoteDebugScript(null); }}
                    />
                )}

                {versionDrawerOpen && versionDrawerScript && (
                    <ScriptVersionDrawer
                        script={versionDrawerScript}
                        onClose={() => { setVersionDrawerOpen(false); setVersionDrawerScript(null); }}
                        onRestore={(v) => {
                            const el = document.querySelector('.app-content');
                            if (el) scrollPosRef.current = el.scrollTop;
                            setVersionDrawerOpen(false);
                            setVersionDrawerScript(null);
                            // 存量版本没有参数快照（接口返回空串）时保留当前参数，避免回滚顺手把参数清空。
                            const restoredInput = v.input_params || versionDrawerScript.input_params || '[]';
                            const restoredOutput = v.output_params || versionDrawerScript.output_params || '[]';
                            setEditingScript({
                                ...versionDrawerScript, content: v.content, type: v.type,
                                input_params: restoredInput, output_params: restoredOutput,
                            });
                            setFormData({
                                name: v.name || versionDrawerScript.name,
                                type: v.type || versionDrawerScript.type,
                                content: v.content,
                                description: v.description || versionDrawerScript.description,
                                category: versionDrawerScript.category || '工具',
                                input_params: restoredInput,
                                output_params: restoredOutput,
                            });
                            setShowModal(true);
                        }}
                    />
                )}

                {historyOpen && (
                    <div className="inspect-drawer-overlay">
                        <div className="inspect-drawer">
                            <div className="inspect-drawer-header">
                                <h3><i className="bi bi-clock-history"/> 调试历史</h3>
                                <div style={{display: 'flex', gap: 0, marginLeft: 12}}>
                                    <button className={`tab-btn ${historyTab === 'local' ? 'tab-btn-active' : ''}`} onClick={() => openHistory('local', 1)}>本地</button>
                                    <button className={`tab-btn ${historyTab === 'remote' ? 'tab-btn-active' : ''}`} onClick={() => openHistory('remote', 1)}>远程</button>
                                    <button className={`tab-btn ${historyTab === 'agent' ? 'tab-btn-active' : ''}`} onClick={() => openHistory('agent', 1)}>Agent</button>
                                </div>
                                <button className="inspect-drawer-close" onClick={() => setHistoryOpen(false)}>✕</button>
                            </div>
                            <div style={{
                                display: 'flex', gap: 6, padding: '8px 16px',
                                borderBottom: '1px solid var(--border-2)',
                                background: 'var(--bg-2)',
                            }}>
                                {canDeleteDebug && (
                                    <label style={{display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 12, color: 'var(--text-2)', cursor: 'pointer', flexShrink: 0}}
                                        title="全选本页可删除的记录">
                                        <input type="checkbox" checked={debugAllSelected} onChange={toggleDebugSelectAll}
                                               disabled={historyLoading || debugDeletableIds.length === 0}/>
                                        全选
                                    </label>
                                )}
                                <input
                                    type="text"
                                    placeholder="搜索 task_id / 脚本名称 / 执行参数..."
                                    value={historySearchId}
                                    onChange={e => setHistorySearchId(e.target.value)}
                                    onKeyDown={e => e.key === 'Enter' && searchTaskById()}
                                    style={{
                                        flex: 1, fontSize: 12, padding: '4px 8px',
                                        border: '1px solid var(--border-2)', borderRadius: 4,
                                        background: 'var(--bg-1)', color: 'var(--text-1)',
                                        outline: 'none',
                                    }}
                                />
                                <button className="btn-sm" style={{fontSize: 12, padding: '4px 10px'}}
                                        onClick={() => searchTaskById(1)} disabled={searchedTaskLoading}>
                                    {searchedTaskLoading ? '搜索中...' : '搜索'}
                                </button>
                                {searchedTask && (
                                    <button className="btn-sm" style={{fontSize: 12, padding: '4px 10px'}}
                                            onClick={clearSearchTask}>清除</button>
                                )}
                                {canDeleteDebug && (
                                    <button className="btn" onClick={() => deleteDebugRecords(historySelectedIds)}
                                        disabled={historySelectedIds.length === 0 || historyDeleting}
                                        title={historySelectedIds.length ? '删除选中的调试记录' : '请先勾选要删除的记录'}
                                        style={{padding: '4px 12px', fontSize: 12, height: 30, borderRadius: 6, cursor: 'pointer', background: 'transparent', border: '1px solid #ef4444', color: '#ef4444', whiteSpace: 'nowrap', marginLeft: 'auto', opacity: (historySelectedIds.length === 0 || historyDeleting) ? 0.5 : 1}}
                                    >
                                        <i className="bi bi-trash"/> {historyDeleting ? '删除中...' : `批量删除${historySelectedIds.length ? ` (${historySelectedIds.length})` : ''}`}
                                    </button>
                                )}
                            </div>
                            <div className="inspect-drawer-body" style={{padding: 0, height: 'calc(100vh - 160px)'}}>
                                {searchedTask && (
                                    <div style={{padding: '6px 16px', fontSize: 11, background: 'rgba(99,102,241,0.08)', borderBottom: '1px solid rgba(99,102,241,0.3)', color: 'var(--text-2)', display: 'flex', alignItems: 'center', gap: 6}}>
                                        <i className="bi bi-search" style={{color: '#6366f1'}}/>
                                        <span style={{flex: 1}}>模糊搜索「{searchedTask.keyword}」：共 {historyTotal} 条匹配（task_id / 脚本名称 / 执行参数）</span>
                                        <button onClick={clearSearchTask} style={{background: 'none', border: 'none', cursor: 'pointer', color: 'var(--text-3)', fontSize: 12, padding: 0}}>✕</button>
                                    </div>
                                )}
                                {historyLoading ? (
                                    <div style={{padding: 32, textAlign: 'center', color: 'var(--text-3)'}}>
                                        <i className="bi bi-arrow-repeat spin"/> 加载中...
                                    </div>
                                ) : historyList.length === 0 ? (
                                    <div style={{padding: 32, textAlign: 'center', color: 'var(--text-3)'}}>暂无调试记录</div>
                                ) : historyList.length > 0 && (historyTab === 'remote' || historyTab === 'agent') ? (
                                    <div style={{fontSize: 13, display: 'flex', flexDirection: 'column', height: '100%'}}>
                                        <div style={{flex: 1, overflowY: 'auto'}}>
                                        {historyList.map((item, i) => {
                                            return <div key={item.id}>
                                                <div onClick={() => setSelectedHistoryId(selectedHistoryId === item.id ? null : item.id)}
                                                     style={{
                                                         display: 'flex', alignItems: 'center', gap: 8,
                                                         padding: '10px 16px', cursor: 'pointer',
                                                         background: selectedHistoryId === item.id ? 'var(--bg-3)' : 'transparent',
                                                         borderBottom: (!selectedHistoryId || selectedHistoryId !== item.id)
                                                             ? '1px solid var(--border-2)'
                                                             : 'none',
                                                     }}>
                                                    {canDeleteDebug && (
                                                        <input type="checkbox"
                                                            checked={historySelectedIds.includes(item.id)}
                                                            onChange={() => toggleDebugSelect(item.id)}
                                                            onClick={e => e.stopPropagation()}
                                                            disabled={debugLocked(item)}
                                                            title={debugLocked(item) ? '运行中的记录不可删除' : '选择该记录'}
                                                            style={{flexShrink: 0, cursor: debugLocked(item) ? 'not-allowed' : 'pointer'}}
                                                        />
                                                    )}
                                                    <span style={{
                                                        flexShrink: 0, width: 8, height: 8, borderRadius: '50%',
                                                        background: item.status === 'completed' ? '#22c55e'
                                                            : item.status === 'running' ? '#eab308'
                                                                : item.status === 'cancelled' ? '#6b7280'
                                                                    : '#ef4444',
                                                    }}/>
                                                    <span style={{flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', display: 'flex', alignItems: 'center', gap: 4}}>
                                                        <img src={scriptLogo(item.script_type)} alt={item.script_type || 'shell'} style={{width: 16, height: 16, flexShrink: 0, objectFit: 'contain'}}/>
                                                        {item.script_name || '未命名'}
                                                        <span style={{fontSize: 10, color: 'var(--text-3)', fontFamily: 'monospace', marginLeft: 4}}>#{item.id?.slice(0, 8)}</span>
                                                    </span>
                                                    {/* 执行方式标签：列表按当前 tab 分别取数（remote/agent 各自的历史接口），标签跟随 tab */}
                                                    <span style={{
                                                        fontSize: 11, flexShrink: 0,
                                                        padding: '1px 6px', borderRadius: 4,
                                                        ...debugTabTone,
                                                    }}>{debugTabLabel}</span>
                                                    <span style={{
                                                        fontSize: 11, flexShrink: 0,
                                                        padding: '1px 6px', borderRadius: 4,
                                                        background: item.status === 'completed' ? 'rgba(34,197,94,0.15)'
                                                            : item.status === 'cancelled' ? 'rgba(107,114,128,0.15)'
                                                            : item.status === 'running' ? 'rgba(234,179,8,0.15)'
                                                            : 'rgba(239,68,68,0.15)',
                                                        color: item.status === 'completed' ? '#22c55e'
                                                            : item.status === 'cancelled' ? '#6b7280'
                                                            : item.status === 'running' ? '#eab308'
                                                            : '#ef4444',
                                                    }}>
                                                        {statusLabel[item.status] || item.status}
                                                    </span>
                                                    <span style={{flexShrink: 0, color: 'var(--text-3)', fontSize: 11}}>
                                                        {formatTime(item.created_at)}
                                                    </span>
                                                    <span style={{flexShrink: 0, color: 'var(--text-3)', fontSize: 11}}>
                                                        <i className={`bi bi-chevron-${selectedHistoryId === item.id ? 'up' : 'down'}`}/>
                                                    </span>
                                                    {canDeleteDebug && (
                                                        <button className="debug-history-del-btn"
                                                            onClick={e => { e.stopPropagation(); deleteDebugRecords([item.id]); }}
                                                            disabled={debugLocked(item) || historyDeleting}
                                                            title={debugLocked(item) ? '运行中的记录不可删除' : '删除该记录'}
                                                            style={{flexShrink: 0, width: 24, height: 24, padding: 0, display: 'inline-flex', alignItems: 'center', justifyContent: 'center'}}
                                                        >
                                                            <i className="bi bi-trash"/>
                                                        </button>
                                                    )}
                                                </div>
                                                {selectedHistoryId === item.id && (
                                                    <div style={{padding: '4px 16px 12px', background: 'var(--bg-3)', borderBottom: '1px solid var(--border-2)'}}>
                                                        <TaskIdLine id={item.id}/>
                                                        {(() => {
                                                            try {
                                                                const p = item.param_values || item.input_params;
                                                                const parsed = typeof p === 'string' ? JSON.parse(p) : p;
                                                                if (parsed && typeof parsed === 'object' && Object.keys(parsed).length > 0) {
                                                                    return (
                                                                        <div style={{marginBottom: 6}}>
                                                                            <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 2}}>执行参数:</div>
                                                                            <div style={{fontSize: 11, background: 'rgb(26,26,26)', padding: '6px 8px', borderRadius: 4, fontFamily: 'monospace', lineHeight: 1.6}}>
                                                                                {Object.entries(parsed).map(([k, v]) => (
                                                                                    <div key={k} style={{display: 'flex', gap: 8}}>
                                                                                        <span style={{color: '#ccc', flexShrink: 0}}>{k}:</span>
                                                                                        <span style={{color: '#fff', wordBreak: 'break-all'}}>{String(v)}</span>
                                                                                    </div>
                                                                                ))}
                                                                            </div>
                                                                        </div>
                                                                    );
                                                                }
                                                            } catch (_) {}
                                                            return null;
                                                        })()}
                                                        {(historyTab === 'remote' ? (item.host_results || []) : []).map((hr, idx) => (
                                                            <div key={idx} style={{
                                                                marginBottom: idx < (item.host_results || []).length - 1 ? 8 : 0,
                                                                padding: 8, borderRadius: 4,
                                                                background: hr.status === 'completed' ? 'rgba(34,197,94,0.08)'
                                                                    : hr.status === 'failed' ? 'rgba(239,68,68,0.08)'
                                                                    : 'rgba(99,102,241,0.08)',
                                                            }}>
                                                                <div style={{fontSize: 11, fontWeight: 600, color: 'var(--text-2)', marginBottom: 4}}>
                                                                    <i className="bi bi-hdd"/> {hr.host_name || hr.host_id || `主机 #${idx + 1}`}{hr.host_ip ? <span style={{color: 'var(--text-3)', marginLeft: 6, fontWeight: 400}}>({hr.host_ip})</span> : null}
                                                                    <span style={{marginLeft: 8, fontSize: 10,
                                                                        color: hr.status === 'completed' ? '#22c55e' : hr.status === 'failed' ? '#ef4444' : '#6366f1',
                                                                    }}>({hr.status})</span>
                                                                </div>
                                                                {hr.output ? (
                                                                    <CodeBlockViewer label="执行结果:" compact style={{marginBottom: 4}} text={hr.output} maxHeight={300} />
                                                                ) : null}
                                                                {hr.error ? (
                                                                    <CodeBlockViewer label="失败原因:" tone="error" compact text={hr.error} maxHeight={200} />
                                                                ) : null}
                                                                {hr.return_code != null && (
                                                                    <div style={{marginTop: 4, fontSize: 10, color: 'var(--text-3)'}}>
                                                                        返回码: {hr.return_code}
                                                                    </div>
                                                                )}
                                                            </div>
                                                        ))}
                                                        {(historyTab === 'agent' ? (item.agent_results || []) : []).map((ar, idx) => (
                                                            <div key={idx} style={{
                                                                marginBottom: idx < (item.agent_results || []).length - 1 ? 8 : 0,
                                                                padding: 8, borderRadius: 4,
                                                                background: ar.status === 'completed' ? 'rgba(34,197,94,0.08)'
                                                                    : ar.status === 'failed' ? 'rgba(239,68,68,0.08)'
                                                                    : 'rgba(99,102,241,0.08)',
                                                            }}>
                                                                <div style={{fontSize: 11, fontWeight: 600, color: 'var(--text-2)', marginBottom: 4}}>
                                                                    <i className="bi bi-cpu"/> {ar.agent_name || ar.agent_id || `Agent #${idx + 1}`}{ar.agent_ip ? <span style={{color: 'var(--text-3)', marginLeft: 6, fontWeight: 400}}>({ar.agent_ip})</span> : null}
                                                                    <span style={{marginLeft: 8, fontSize: 10,
                                                                        color: ar.status === 'completed' ? '#22c55e' : ar.status === 'failed' ? '#ef4444' : '#6366f1',
                                                                    }}>({ar.status})</span>
                                                                    {ar.duration_ms > 0 && <span style={{marginLeft: 6, fontSize: 10, color: 'var(--text-3)'}}>{(ar.duration_ms / 1000).toFixed(1)}s</span>}
                                                                </div>
                                                                {ar.output ? (
                                                                    <CodeBlockViewer label="执行结果:" compact style={{marginBottom: 4}} text={ar.output} maxHeight={300} />
                                                                ) : null}
                                                                {ar.error ? (
                                                                    <CodeBlockViewer label="失败原因:" tone="error" compact text={ar.error} maxHeight={200} />
                                                                ) : null}
                                                                {ar.return_code != null && (
                                                                    <div style={{marginTop: 4, fontSize: 10, color: 'var(--text-3)'}}>
                                                                        返回码: {ar.return_code}
                                                                    </div>
                                                                )}
                                                            </div>
                                                        ))}
                                                        {item.error && !item.host_results?.length && !item.agent_results?.length && (
                                                            <CodeBlockViewer label="失败原因:" tone="error" compact text={item.error} maxHeight={200} />
                                                        )}
                                                        {item.finished_at && (
                                                            <div style={{marginTop: 6, fontSize: 10, color: 'var(--text-3)'}}>
                                                                完成时间: {formatTime(item.finished_at)}
                                                            </div>
                                                        )}
                                                    </div>
                                                )}
                                            </div>;
                                        })}
                                        </div>
                                        <div style={{flexShrink: 0, borderTop: '1px solid var(--border-2)', padding: '8px 16px', display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 12}}>
                                            <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                                共 {historyTotal} 条，第 {historyPage}/{historyTotalPages} 页
                                            </span>
                                            <select className="debug-history-page-select" value={historyPageSize} onChange={(e) => {
                                                const v = Number(e.target.value);
                                                goHistoryPage(1, v);
                                            }}>
                                                <option value={5}>5 条</option>
                                                <option value={10}>10 条</option>
                                                <option value={20}>20 条</option>
                                                <option value={50}>50 条</option>
                                                <option value={100}>100 条</option>
                                                <option value={200}>200 条</option>
                                                <option value={500}>500 条</option>
                                            </select>
                                            <div>
                                                <button className="btn-sm" style={{fontSize: 12, padding: '4px 10px'}}
                                                        disabled={historyPage <= 1}
                                                        onClick={() => goHistoryPage(historyPage - 1)}>上一页</button>
                                                <button className="btn-sm" style={{fontSize: 12, padding: '4px 10px', marginLeft: 6}}
                                                        disabled={historyPage >= historyTotalPages}
                                                        onClick={() => goHistoryPage(historyPage + 1)}>下一页</button>
                                            </div>
                                        </div>
                                    </div>
                                ) : (
                                    <div style={{fontSize: 13, display: 'flex', flexDirection: 'column', height: '100%'}}>
                                        <div style={{flex: 1, overflowY: 'auto'}}>
                                        {historyList.map((item, i) => (
                                            <div key={item.id}>
                                                <div onClick={() => setSelectedHistoryId(selectedHistoryId === item.id ? null : item.id)}
                                                     style={{
                                                         display: 'flex', alignItems: 'center', gap: 8,
                                                         padding: '10px 16px', cursor: 'pointer',
                                                         background: selectedHistoryId === item.id ? 'var(--bg-3)' : 'transparent',
                                                         borderBottom: (!selectedHistoryId || selectedHistoryId !== item.id)
                                                             ? '1px solid var(--border-2)'
                                                             : 'none',
                                                     }}>
                                                    {canDeleteDebug && (
                                                        <input type="checkbox"
                                                            checked={historySelectedIds.includes(item.id)}
                                                            onChange={() => toggleDebugSelect(item.id)}
                                                            onClick={e => e.stopPropagation()}
                                                            disabled={debugLocked(item)}
                                                            title={debugLocked(item) ? '运行中的记录不可删除' : '选择该记录'}
                                                            style={{flexShrink: 0, cursor: debugLocked(item) ? 'not-allowed' : 'pointer'}}
                                                        />
                                                    )}
                                                    <span style={{
                                                        flexShrink: 0, width: 8, height: 8, borderRadius: '50%',
                                                        background: item.status === 'completed' ? '#22c55e'
                                                            : item.status === 'running' ? '#eab308'
                                                                : item.status === 'cancelled' ? '#6b7280'
                                                                    : '#ef4444',
                                                    }}/>
                                                    <span style={{flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', display: 'flex', alignItems: 'center', gap: 4}}>
                                                        <img src={scriptLogo(item.script_type)} alt={item.script_type || 'shell'} style={{width: 16, height: 16, flexShrink: 0, objectFit: 'contain'}}/>
                                                        {item.script_name || '未命名'}
                                                        <span style={{fontSize: 10, color: 'var(--text-3)', fontFamily: 'monospace', marginLeft: 4}}>#{item.id?.slice(0, 8)}</span>
                                                    </span>
                                                    <span style={{
                                                        fontSize: 11, flexShrink: 0,
                                                        padding: '1px 6px', borderRadius: 4,
                                                        background: item.status === 'completed' ? 'rgba(34,197,94,0.15)'
                                                            : item.status === 'cancelled' ? 'rgba(107,114,128,0.15)'
                                                            : item.status === 'running' ? 'rgba(234,179,8,0.15)'
                                                            : 'rgba(239,68,68,0.15)',
                                                        color: item.status === 'completed' ? '#22c55e'
                                                            : item.status === 'cancelled' ? '#6b7280'
                                                            : item.status === 'running' ? '#eab308'
                                                            : '#ef4444',
                                                    }}>
                                                        {statusLabel[item.status] || item.status}
                                                    </span>
                                                    <span style={{flexShrink: 0, color: 'var(--text-3)', fontSize: 11}}>
                                                        {formatTime(item.started_at)}
                                                    </span>
                                                    <span style={{flexShrink: 0, color: 'var(--text-3)', fontSize: 11}}>
                                                        <i className={`bi bi-chevron-${selectedHistoryId === item.id ? 'up' : 'down'}`}/>
                                                    </span>
                                                    {canDeleteDebug && (
                                                        <button className="debug-history-del-btn"
                                                            onClick={e => { e.stopPropagation(); deleteDebugRecords([item.id]); }}
                                                            disabled={debugLocked(item) || historyDeleting}
                                                            title={debugLocked(item) ? '运行中的记录不可删除' : '删除该记录'}
                                                            style={{flexShrink: 0, width: 24, height: 24, padding: 0, display: 'inline-flex', alignItems: 'center', justifyContent: 'center'}}
                                                        >
                                                            <i className="bi bi-trash"/>
                                                        </button>
                                                    )}
                                                </div>
                                                {selectedHistoryId === item.id && (
                                                    <div style={{
                                                        padding: '4px 16px 12px',
                                                        background: 'var(--bg-3)',
                                                        borderBottom: '1px solid var(--border-2)',
                                                    }}>
                                                        <TaskIdLine id={item.id}/>
                                                        {(() => {
                                                            try {
                                                                const p = typeof item.input_params === 'string' ? JSON.parse(item.input_params) : item.input_params;
                                                                if (p && Object.keys(p).length > 0) {
                                                                    return (
                                                                        <div style={{marginBottom: 6}}>
                                                                            <div style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 2}}>执行参数:</div>
                                                                            <div style={{fontSize: 11, background: 'rgb(26,26,26)', padding: '6px 8px', borderRadius: 4, fontFamily: 'monospace', lineHeight: 1.6}}>
                                                                                {Object.entries(p).map(([k, v]) => (
                                                                                    <div key={k} style={{display: 'flex', gap: 8}}>
                                                                                        <span style={{color: '#ccc', flexShrink: 0}}>{k}:</span>
                                                                                        <span style={{color: '#fff', wordBreak: 'break-all'}}>{String(v)}</span>
                                                                                    </div>
                                                                                ))}
                                                                            </div>
                                                                        </div>
                                                                    );
                                                                }
                                                            } catch (_) {}
                                                            return null;
                                                        })()}
                                                        {item.output ? (
                                                            <div style={{marginBottom: 6}}>
                                                                <CodeBlockViewer label="执行结果:" text={item.output} maxHeight={400} />
                                                            </div>
                                                        ) : null}
                                                        {item.error ? (
                                                            <CodeBlockViewer label="失败原因:" tone="error" text={item.error} maxHeight={300} />
                                                        ) : null}
                                                        <div style={{marginTop: 6, fontSize: 11, color: 'var(--text-3)', display: 'flex', gap: 16}}>
                                                            <span>返回码: {item.return_code}</span>
                                                            {item.finished_at && <span>完成时间: {formatTime(item.finished_at)}</span>}
                                                        </div>
                                                    </div>
                                                )}
                                            </div>
                                        ))}
                                        </div>
                                        <div style={{flexShrink: 0, borderTop: '1px solid var(--border-2)', padding: '8px 16px', display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 12}}>
                                            <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                                                共 {historyTotal} 条，第 {historyPage}/{historyTotalPages} 页
                                            </span>
                                            <select className="debug-history-page-select" value={historyPageSize} onChange={(e) => {
                                                const v = Number(e.target.value);
                                                goHistoryPage(1, v);
                                            }}>
                                                <option value={5}>5 条</option>
                                                <option value={10}>10 条</option>
                                                <option value={20}>20 条</option>
                                                <option value={50}>50 条</option>
                                                <option value={100}>100 条</option>
                                                <option value={200}>200 条</option>
                                                <option value={500}>500 条</option>
                                            </select>
                                            <div>
                                                <button className="btn-sm" style={{fontSize: 12, padding: '4px 10px'}}
                                                        disabled={historyPage <= 1}
                                                        onClick={() => goHistoryPage(historyPage - 1)}>上一页</button>
                                                <button className="btn-sm" style={{fontSize: 12, padding: '4px 10px', marginLeft: 6}}
                                                        disabled={historyPage >= historyTotalPages}
                                                        onClick={() => goHistoryPage(historyPage + 1)}>下一页</button>
                                            </div>
                                        </div>
                                    </div>
                                )}
                            </div>
                        </div>
                    </div>
                )}

            </div>
        </div>
    );
}
