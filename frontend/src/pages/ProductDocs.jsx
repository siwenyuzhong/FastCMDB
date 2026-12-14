import React, {useState, useEffect, useRef, useCallback} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import ReactMarkdown from 'react-markdown';
import rehypeHighlight from 'rehype-highlight';
import mammoth from 'mammoth';
import * as XLSX from 'xlsx';
import {loadConfig, getFlaskApiBase, getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';
// highlight.js 主题样式本地打包（来源 highlight.js/styles），避免无外网时依赖 jsdelivr CDN
import hljsLightCss from '../assets/hljs-github.css?raw';
import hljsDarkCss from '../assets/hljs-github-dark.css?raw';

function getAuthHeaders() {
    const t = localStorage.getItem('promptflow_auth_token');
    return t ? {'Authorization': `Bearer ${t}`} : {};
}

export default function ProductDocs() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const fileRef = useRef(null);
    const [apiBase, setApiBase] = useState('');
    const [docs, setDocs] = useState([]);
    const [selectedId, setSelectedId] = useState(null);
    const [title, setTitle] = useState('');
    const [content, setContent] = useState('');
    const [preview, setPreview] = useState(true);
    const [saving, setSaving] = useState(false);
    const [uploading, setUploading] = useState(false);
    const docFileRef = useRef(null);
    const [docUploading, setDocUploading] = useState(false);
    const [showUploadModal, setShowUploadModal] = useState(false);
    const [uploadFiles, setUploadFiles] = useState([]);
    const [isDragging, setIsDragging] = useState(false);
    const [searchQuery, setSearchQuery] = useState('');
    const [copied, setCopied] = useState(false);
    const [noPermission, setNoPermission] = useState(null);
    const [canUpdate, setCanUpdate] = useState(false);
    const [canDelete, setCanDelete] = useState(false);
    const [canShare, setCanShare] = useState(false);
    const initialLoadDone = useRef(false);
    const isFirstRender = useRef(true);
    const copiedTimer = useRef(null);

    useEffect(() => {
        const id = 'hljs-theme';
        const existing = document.getElementById(id);
        if (existing) existing.remove();
        const style = document.createElement('style');
        style.id = id;
        style.textContent = theme === 'dark' ? hljsDarkCss : hljsLightCss;
        document.head.appendChild(style);
        return () => { const el = document.getElementById(id); if (el) el.remove(); };
    }, [theme]);

    const selected = docs.find(d => String(d.id) === selectedId);

    useEffect(() => {
        loadConfig().then(() => {
            setApiBase(getFlaskApiBase());
            const cmdbBase = getCmdbApiBase();
            if (cmdbBase) {
                const token = getStoredAuthToken();
                const headers = token ? {Authorization: `Bearer ${token}`} : {};
                (async () => {
                    try {
                        const [readRes, updateRes, deleteRes, shareRes] = await Promise.all([
                            fetch(`${cmdbBase}/api/check-permission?resource_type=product-docs&resource_id=*&permission=product-docs:read`, {headers}),
                            fetch(`${cmdbBase}/api/check-permission?resource_type=product-docs&resource_id=*&permission=product-docs:update`, {headers}),
                            fetch(`${cmdbBase}/api/check-permission?resource_type=product-docs&resource_id=*&permission=product-docs:delete`, {headers}),
                            fetch(`${cmdbBase}/api/check-permission?resource_type=product-docs&resource_id=*&permission=product-docs:share`, {headers}),
                        ]);
                        for (const r of [readRes, updateRes, deleteRes, shareRes]) {
                        }
                        const [readData, updateData, deleteData, shareData] = await Promise.all([
                            readRes.json(), updateRes.json(), deleteRes.json(), shareRes.json()
                        ]);
                        if (!readData.allowed) {
                            setNoPermission(true);
                            return;
                        }
                        setNoPermission(false);
                        setCanUpdate(updateData.allowed);
                        setCanDelete(deleteData.allowed);
                        setCanShare(shareData.allowed);
                    } catch { setNoPermission(true); }
                })();
            }
        });
    }, []);

    const api = (path) => `${apiBase}${path}`;

    const loadDocs = useCallback(async () => {
        if (!apiBase) return;
        try {
            const res = await fetch(api('/api/product-docs'), {headers: getAuthHeaders()});
            if (res.ok) {
                const list = await res.json();
                setDocs(list);
                if (!initialLoadDone.current) {
                    initialLoadDone.current = true;
                    const params = new URLSearchParams(window.location.search);
                    const shareId = params.get('doc');
                    const targetId = shareId && list.some(d => String(d.id) === shareId) ? shareId
                        : (() => { const s = localStorage.getItem('product_docs_selected_id'); return s && list.some(d => String(d.id) === s) ? s : null; })();
                    setSelectedId(targetId || (list.length > 0 ? String(list[0].id) : null));
                    if (shareId) window.history.replaceState(null, '', window.location.pathname);
                }
            }
        } catch (err) {
            console.error('加载文档失败:', err);
        }
    }, [apiBase]);

    useEffect(() => { loadDocs(); }, [loadDocs]);

    useEffect(() => {
        if (isFirstRender.current) { isFirstRender.current = false; return; }
        if (selectedId) localStorage.setItem('product_docs_selected_id', selectedId);
    }, [selectedId]);

    useEffect(() => {
        if (selected) {
            setTitle(selected.title);
            setContent(selected.content);
        }
    }, [selectedId]);

    const handleFileSelect = (e) => {
        const files = Array.from(e.target.files || []);
        if (files.length === 0) return;
        setUploadFiles(prev => {
            const map = new Map(prev.map(f => [f.name + '_' + f.size, f]));
            files.forEach(f => map.set(f.name + '_' + f.size, f));
            return Array.from(map.values());
        });
        if (docFileRef.current) docFileRef.current.value = '';
    };

    const handleDrop = (e) => {
        e.preventDefault();
        setIsDragging(false);
        const files = Array.from(e.dataTransfer.files || []);
        if (files.length === 0) return;
        setUploadFiles(prev => {
            const map = new Map(prev.map(f => [f.name + '_' + f.size, f]));
            files.forEach(f => map.set(f.name + '_' + f.size, f));
            return Array.from(map.values());
        });
    };

    const handleDragOver = (e) => {
        e.preventDefault();
        setIsDragging(true);
    };

    const handleDragLeave = (e) => {
        e.preventDefault();
        setIsDragging(false);
    };

    const removeUploadFile = (index) => {
        setUploadFiles(prev => prev.filter((_, i) => i !== index));
    };

        const parseUploadedFileContent = async (file) => {
        const ext = file.name.split('.').pop()?.toLowerCase() || '';
        if (ext === 'docx') {
            const arrayBuffer = await file.arrayBuffer();
            const result = await mammoth.extractRawText({arrayBuffer});
            return result.value || '';
        }
        if (ext === 'xlsx' || ext === 'xls' || ext === 'csv') {
            const arrayBuffer = await file.arrayBuffer();
            const workbook = XLSX.read(arrayBuffer, {type: 'array'});
            let fullText = '';
            for (const sheetName of workbook.SheetNames) {
                const sheet = workbook.Sheets[sheetName];
                const rows = XLSX.utils.sheet_to_json(sheet, {header: 1});
                if (rows && rows.length > 0) {
                    if (workbook.SheetNames.length > 1) {
                        fullText += `### 工作表: ${sheetName}\n\n`;
                    }
                    const header = rows[0].map(c => String(c ?? '').trim());
                    if (header.some(h => h !== '')) {
                        fullText += `| ${header.map(h => h || '列').join(' | ')} |\n`;
                        fullText += `| ${header.map(() => '---').join(' | ')} |\n`;
                        for (let r = 1; r < rows.length; r++) {
                            const row = rows[r];
                            if (row && row.some(cell => cell !== undefined && cell !== '')) {
                                fullText += `| ${header.map((_, idx) => String(row[idx] ?? '').trim().replace(/\|/g, '\\|')).join(' | ')} |\n`;
                            }
                        }
                        fullText += '\n\n';
                    }
                }
            }
            return fullText.trim();
        }
        return await file.text();
    };

    const handleExecuteUpload = async () => {
        if (uploadFiles.length === 0) return;
        setDocUploading(true);
        let firstCreatedId = null;
        const newCreatedDocs = [];

        for (const file of uploadFiles) {
            try {
                const docTitle = file.name.replace(/\.[^/.]+$/, "");
                const textContent = await parseUploadedFileContent(file);

                const res = await fetch(api('/api/product-docs'), {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
                    body: JSON.stringify({
                        title: docTitle || '未命名文档',
                        content: textContent,
                        created_by: user?.username || ''
                    }),
                });

                if (res.ok) {
                    const doc = await res.json();
                    newCreatedDocs.push(doc);
                    if (!firstCreatedId) firstCreatedId = String(doc.id);
                } else {
                    const data = await res.json().catch(() => ({}));
                    alert(`上传文档 ${file.name} 失败: ` + (data.error || '未知错误'));
                }
            } catch (err) {
                alert(`读取文档 ${file.name} 失败: ` + err.message);
            }
        }

        if (newCreatedDocs.length > 0) {
            setDocs(prev => [...newCreatedDocs, ...prev]);
            if (firstCreatedId) {
                setSelectedId(firstCreatedId);
                setPreview(true);
            }
        }
        setDocUploading(false);
        setShowUploadModal(false);
        setUploadFiles([]);
    };

    const handleCreate = async () => {
        try {
            const res = await fetch(api('/api/product-docs'), {
                method: 'POST',
                headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
                body: JSON.stringify({title: '未命名文档', content: '', created_by: user?.username || ''}),
            });
            if (res.ok) {
                const doc = await res.json();
                setDocs(prev => [doc, ...prev]);
                setSelectedId(String(doc.id));
                setPreview(false);
            } else {
                const data = await res.json().catch(() => ({}));
                alert(data.error || '创建文档失败');
            }
        } catch (err) {
            alert('创建文档失败: ' + err.message);
        }
    };

    const handleDelete = async (e, id) => {
        e.stopPropagation();
        if (!confirm('确定要删除此文档吗？')) return;
        try {
            const res = await fetch(api(`/api/product-docs/${id}`), {method: 'DELETE', headers: getAuthHeaders()});
            if (!res.ok) {
                const data = await res.json().catch(() => ({}));
                alert(data.error || '删除文档失败');
                return;
            }
            setDocs(prev => prev.filter(d => String(d.id) !== String(id)));
            if (selectedId === String(id)) {
                setSelectedId(null);
                setTitle('');
                setContent('');
            }
        } catch (err) {
            alert('删除文档失败: ' + err.message);
        }
    };

    const handleSave = async () => {
        if (!selectedId) return;
        setSaving(true);
        try {
            const res = await fetch(api(`/api/product-docs/${selectedId}`), {
                method: 'PUT',
                headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
                body: JSON.stringify({title, content}),
            });
            if (!res.ok) {
                const data = await res.json().catch(() => ({}));
                alert(data.error || '保存文档失败');
                setSaving(false);
                return;
            }
            setDocs(prev => prev.map(d => String(d.id) === selectedId ? {...d, title, content} : d));
            setTimeout(() => setSaving(false), 800);
        } catch (err) {
            alert('保存文档失败: ' + err.message);
            setSaving(false);
        }
    };

    const handleUpload = async (e) => {
        const file = e.target.files?.[0];
        if (!file) return;
        setUploading(true);
        const form = new FormData();
        form.append('file', file);
        try {
            const res = await fetch(api('/api/product-docs/upload'), {
                method: 'POST',
                headers: getAuthHeaders(),
                body: form,
            });
            if (res.ok) {
                const {url} = await res.json();
                // 如果是完整URL（MinIO），直接使用；否则拼接apiBase
                const fullUrl = url.startsWith('http') ? url : `${apiBase}${url}`;
                const tag = `![${file.name}](${fullUrl})`;
                setContent(prev => prev + '\n' + tag);
            } else {
                const data = await res.json().catch(() => ({}));
                alert(data.error || '上传图片失败');
            }
        } catch (err) {
            alert('上传图片失败: ' + err.message);
        }
        setUploading(false);
        if (fileRef.current) fileRef.current.value = '';
    };

    const exportDoc = (format) => {
        const mdContent = selected?.content || '';
        const fileName = (selected?.title || 'document').replace(/[<>:"/\\|?*]/g, '_');

        if (format === 'md') {
            const blob = new Blob([mdContent], {type: 'text/markdown;charset=utf-8'});
            const url = URL.createObjectURL(blob);
            const a = document.createElement('a');
            a.href = url;
            a.download = `${fileName}.md`;
            a.click();
            URL.revokeObjectURL(url);
            return;
        }

        const toHtml = (md) => {
            let h = md
                .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
                .replace(/^### (.+)$/gm, '<h3>$1</h3>')
                .replace(/^## (.+)$/gm, '<h2>$1</h2>')
                .replace(/^# (.+)$/gm, '<h1>$1</h1>')
                .replace(/```(\w*)\n([\s\S]*?)```/g, '<pre><code>$2</code></pre>')
                .replace(/`([^`]+)`/g, '<code>$1</code>')
                .replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>')
                .replace(/\*(.+?)\*/g, '<em>$1</em>')
                .replace(/^- (.+)$/gm, '<li>$1</li>')
                .replace(/(<li>.*<\/li>\n?)+/g, '<ul>$&</ul>')
                .replace(/\n\n/g, '</p><p>')
                .replace(/^(?!<[hplu])/gm, '');
            return `<p>${h}</p>`;
        };

        const html = `<!DOCTYPE html>
<html xmlns:o='urn:schemas-microsoft-com:office:office' xmlns:w='urn:schemas-microsoft-com:office:word'>
<head><meta charset="utf-8"><title>${fileName}</title>
<style>body{font-family:'Microsoft YaHei',Arial,sans-serif;font-size:14px;line-height:1.7;padding:40px}
h1,h2,h3{color:#1a1a2e}pre{background:#f4f4f5;padding:12px;border-radius:6px;overflow-x:auto}
code{font-size:13px}img{max-width:100%}</style></head>
<body>${toHtml(mdContent)}</body></html>`;

        const blob = new Blob([html], {type: 'application/msword;charset=utf-8'});
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = `${fileName}.doc`;
        a.click();
        URL.revokeObjectURL(url);
    };

    const handleLogout = async () => {
        await logout();
        navigate('/login', {replace: true});
    };

    if (!user) return null;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="文档管理"
                    subtitle="管理平台文档"
                    brandIcon="bi bi-file-text"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content product-docs-page">
                    <div className="loading-container" style={{flex: 1, justifyContent: 'flex-start'}}>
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
                title="文档管理"
                subtitle="管理平台文档"
                brandIcon="bi bi-file-text"
                message="您没有访问文档管理的权限，请联系管理员"
                returnPath="/platform-config"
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
                title="文档管理"
                subtitle="管理平台文档"
                brandIcon="bi bi-file-text"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content product-docs-page">
                <div style={{
                    flex: 1,
                    minWidth: 0,
                    minHeight: 0,
                    display: 'flex',
                    flexDirection: 'row',
                    margin: 0,
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    overflow: 'hidden',
                }}>
                <div style={{
                    width: 240, flexShrink: 0, borderRight: '1px solid var(--border)',
                    display: 'flex', flexDirection: 'column', background: 'var(--surface)',
                }}>
                    <div style={{padding: '12px', display: 'flex', gap: 6}}>
                        <button className="btn btn-ghost" style={{flex: 1, justifyContent: 'center', opacity: canUpdate ? 1 : 0.5, padding: '6px 8px'}}
                                onClick={handleCreate} disabled={!canUpdate}>
                            <i className="bi bi-plus-lg"/> 新建文档
                        </button>
                        <button className="btn btn-ghost" style={{flex: 1, justifyContent: 'center', opacity: canUpdate ? 1 : 0.5, padding: '6px 8px'}}
                                onClick={() => { setShowUploadModal(true); setUploadFiles([]); }} disabled={!canUpdate}>
                            <i className="bi bi-upload"/> 上传文档
                        </button>
                    </div>
                    <div style={{height: 1, background: 'var(--border)', margin: '0 12px'}}/>
                    <div style={{padding: '8px 12px'}}>
                        <div style={{position: 'relative'}}>
                            <i className="bi bi-search" style={{position: 'absolute', left: 10, top: '50%', transform: 'translateY(-50%)', fontSize: 12, color: 'var(--text-3)', pointerEvents: 'none'}}/>
                            <input value={searchQuery} onChange={e => setSearchQuery(e.target.value)}
                                placeholder="搜索文档..."
                                style={{width: '100%', padding: '6px 10px 6px 28px', borderRadius: 6, border: '1px solid var(--border-2)',
                                    background: 'var(--surface-2)', color: 'var(--text)', fontSize: 13, outline: 'none',
                                    boxSizing: 'border-box'}}/>
                            {searchQuery && <i className="bi bi-x" onClick={() => setSearchQuery('')}
                                style={{position: 'absolute', right: 8, top: '50%', transform: 'translateY(-50%)', fontSize: 12, color: 'var(--text-3)', cursor: 'pointer'}}/>}
                        </div>
                    </div>
                    <div style={{flex: 1, overflow: 'auto', padding: '8px'}}>
                        {docs.filter(d => !searchQuery || d.title.toLowerCase().includes(searchQuery.toLowerCase())).map(doc => (
                            <div key={doc.id}
                                 onClick={() => { setSelectedId(String(doc.id)); setPreview(true); }}
                                  style={{
                                      padding: '8px 10px', borderRadius: 6, cursor: 'pointer', marginBottom: 2,
                                      color: 'var(--text)',
                                      background: String(doc.id) === selectedId ? 'var(--surface-2)' : 'transparent',
                                      display: 'flex', alignItems: 'center', gap: 6, fontSize: 13,
                                  }}>
                                <i className="bi bi-file-earmark-text" style={{fontSize: 14}}/>
                                <span style={{flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>{doc.title}</span>
                                <button className="btn" style={{padding: '2px 6px', fontSize: 12, opacity: canDelete ? .5 : .2}}
                                        onClick={e => handleDelete(e, doc.id)} disabled={!canDelete}>
                                    <i className="bi bi-trash"/>
                                </button>
                            </div>
                        ))}
                        {docs.length === 0 ? (
                            <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)', fontSize: 13}}>
                                暂无文档
                            </div>
                        ) : docs.filter(d => !searchQuery || d.title.toLowerCase().includes(searchQuery.toLowerCase())).length === 0 && (
                            <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)', fontSize: 13}}>
                                未找到匹配的文档
                            </div>
                        )}
                    </div>
                </div>

                <div style={{flex: 1, display: 'flex', flexDirection: 'column', overflow: 'hidden'}}>
                    {selected ? (
                        <>
                            <div style={{
                                padding: '12px 16px', display: 'flex', alignItems: 'center', gap: 12,
                                borderBottom: '1px solid var(--border)', background: 'var(--surface)',
                            }}>
                                {preview ? (
                                    <span title={title} style={{fontSize: 15, fontWeight: 600, color: 'var(--text)', padding: '6px 10px', maxWidth: 300, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>{title || '未命名文档'}</span>
                                ) : (
                                    <input
                                        value={title}
                                        onChange={e => canUpdate && setTitle(e.target.value.slice(0, 50))}
                                        readOnly={!canUpdate}
                                        placeholder={canUpdate ? "文档标题" : "无编辑权限"}
                                        style={{
                                            width: 200, fontSize: 15, fontWeight: 600, padding: '6px 10px',
                                            borderRadius: 6, border: '1px solid var(--border)',
                                            background: 'var(--surface-2)', color: 'var(--text)',
                                            outline: 'none', opacity: canUpdate ? 1 : 0.7,
                                        }}
                                    />
                                )}
                                {!preview && (
                                    <label className="btn" style={{cursor: canUpdate ? 'pointer' : 'not-allowed', display: 'flex', alignItems: 'center', gap: 4, opacity: canUpdate ? 1 : 0.5}}>
                                        <i className="bi bi-image"/> {uploading ? '上传中...' : '上传图片'}
                                        <input ref={fileRef} type="file" accept="image/*" style={{display: 'none'}}
                                               onChange={handleUpload} disabled={uploading || !canUpdate}/>
                                    </label>
                                )}
                                {preview && selected && (
                                    <span style={{display: 'flex', alignItems: 'center', gap: 4, fontSize: 13, color: 'var(--text-2)'}}>
                                        导出
                                        <button className="btn" onClick={() => exportDoc('md')} title="导出 Markdown"
                                                style={{padding: '4px 8px', fontSize: 12}}>
                                            <i className="bi bi-filetype-md"/> .md
                                        </button>
                                        <button className="btn" onClick={() => exportDoc('doc')} title="导出 Word"
                                                style={{padding: '4px 8px', fontSize: 12}}>
                                            <i className="bi bi-file-word"/> Word
                                        </button>
                                        <span style={{width: 1, height: 16, background: 'var(--border)', margin: '0 4px'}}/>
                                        <button className="btn" onClick={() => {
                                            if (!canShare) return;
                                            const url = `${window.location.origin}/share/doc/${selectedId}`;
                                            navigator.clipboard.writeText(url);
                                            setCopied(true);
                                            if (copiedTimer.current) clearTimeout(copiedTimer.current);
                                            copiedTimer.current = setTimeout(() => setCopied(false), 2000);
                                        }} title="复制文档链接" disabled={!canShare} style={{padding: '4px 8px', fontSize: 12, opacity: canShare ? 1 : 0.5}}>
                                            <i className="bi bi-share"/> {copied ? '已复制' : '分享'}
                                        </button>
                                    </span>
                                )}
                                <button className="btn" onClick={() => setPreview(!preview)} disabled={!canUpdate && !preview} style={{opacity: (!canUpdate && !preview) ? 0.5 : 1}}>
                                    <i className={`bi ${preview ? 'bi-pencil' : 'bi-eye'}`}/> {preview ? '编辑' : '预览'}
                                </button>
                                {!preview && (
                                    <>
                                        <button className="btn" onClick={() => { setTitle(selected?.title || ''); setContent(selected?.content || ''); setPreview(true); }}>
                                            <i className="bi bi-x-lg" style={{marginRight: 4}}/>取消
                                        </button>
                                        <button className="btn btn-default" onClick={handleSave} disabled={saving || !canUpdate}
                                                style={{minWidth: 72, justifyContent: 'center', opacity: canUpdate ? 1 : 0.5}}>
                                            <i className="bi bi-check-lg"/> {saving ? '已保存' : '保存'}
                                        </button>
                                    </>
                                )}
                                <div style={{flex: 1}}/>
                                {selected && (
                                    <span style={{fontSize: 12, color: 'var(--text-3)', display: 'flex', alignItems: 'center', gap: 16}}>
                                        {selected.created_by && (
                                            <span><i className="bi bi-person" style={{marginRight: 4}}/>{selected.created_by}</span>
                                        )}
                                        {selected.created_at && (
                                            <span><i className="bi bi-clock" style={{marginRight: 4}}/>{new Date(selected.created_at).toLocaleString()}</span>
                                        )}
                                    </span>
                                )}

                            </div>

                            <div style={{flex: 1, display: 'flex', flexDirection: 'column', padding: 0, background: 'var(--surface)', overflow: 'hidden'}}>
                                {preview ? (
                                    <div className="markdown-preview" style={{
                                        flex: 1, overflow: 'auto',
                                        background: 'var(--surface)',
                                        border: '1px solid var(--border)', borderRadius: 8,
                                        padding: '24px 32px', lineHeight: 1.7, fontSize: 14,
                                        wordBreak: 'break-word', overflowWrap: 'break-word',
                                    }}>
                                        <style>{`.markdown-preview{white-space:pre-wrap}.markdown-preview pre{overflow-x:auto;padding:12px 16px;border-radius:6px}.markdown-preview pre code{white-space:pre;word-break:normal;overflow-wrap:normal}.markdown-preview code{font-size:13px;padding:2px 6px;border-radius:4px}`}</style>
                                        <ReactMarkdown rehypePlugins={[rehypeHighlight]}
                                                          components={{img: ({...props}) => <img {...props} style={{maxWidth: '100%', height: 'auto'}} />}}>{content}</ReactMarkdown>
                                    </div>
                                ) : (
                                    <textarea
                                        value={content}
                                        onChange={e => canUpdate && setContent(e.target.value)}
                                        readOnly={!canUpdate}
                                        placeholder={canUpdate ? "在此输入 Markdown 内容..." : "无编辑权限"}
                                        style={{
                                            flex: 1, resize: 'vertical', minHeight: 200,
                                            padding: 16, borderRadius: 8, border: '1px solid var(--border)',
                                            background: 'var(--surface)', color: 'var(--text)',
                                            fontSize: 14, lineHeight: 1.7, whiteSpace: 'pre-wrap',
                                            fontFamily: "'JetBrains Mono', monospace",
                                            outline: 'none', boxSizing: 'border-box',
                                            opacity: canUpdate ? 1 : 0.7,
                                        }}
                                    />
                                )}
                            </div>
                        </>
                    ) : (
                        <div style={{
                            flex: 1, display: 'flex', alignItems: 'center', justifyContent: 'center',
                            color: 'var(--text-3)', fontSize: 14, gap: 8, flexDirection: 'column',
                        }}>
                            <i className="bi bi-file-earmark-text" style={{fontSize: 48, opacity: .3}}/>
                            <span>选择或新建一个文档开始编辑</span>
                        </div>
                    )}
                </div>
                </div>
            </div>

            {/* 上传文档弹窗 */}
            {showUploadModal && (
                <div style={{
                    position: 'fixed', inset: 0, zIndex: 2000,
                    background: 'rgba(0, 0, 0, 0.55)', backdropFilter: 'blur(2px)',
                    display: 'flex', alignItems: 'center', justifyContent: 'center', padding: 20
                }} onClick={() => !docUploading && setShowUploadModal(false)}>
                    <div style={{
                        width: 560, maxWidth: '100%', background: 'var(--surface)',
                        borderRadius: 12, border: '1px solid var(--border)',
                        boxShadow: '0 20px 25px -5px rgba(0, 0, 0, 0.3)',
                        display: 'flex', flexDirection: 'column', overflow: 'hidden'
                    }} onClick={e => e.stopPropagation()}>
                        
                        {/* 弹窗头部 */}
                        <div style={{
                            padding: '16px 20px', borderBottom: '1px solid var(--border)',
                            display: 'flex', alignItems: 'center', justifyContent: 'space-between'
                        }}>
                            <div style={{display: 'flex', alignItems: 'center', gap: 8, fontSize: 16, fontWeight: 600, color: 'var(--text)'}}>
                                <i className="bi bi-cloud-arrow-up" style={{color: '#6366f1', fontSize: 18}}/>
                                <span>上传运维知识库文档</span>
                            </div>
                            <button className="btn btn-ghost" style={{padding: '4px 8px', fontSize: 14}}
                                    onClick={() => !docUploading && setShowUploadModal(false)} disabled={docUploading}>
                                <i className="bi bi-x-lg"/>
                            </button>
                        </div>

                        {/* 弹窗主体 */}
                        <div style={{padding: '20px', display: 'flex', flexDirection: 'column', gap: 16}}>
                            
                            {/* 拖拽上传区域 */}
                            <div
                                onDragOver={handleDragOver}
                                onDragLeave={handleDragLeave}
                                onDrop={handleDrop}
                                onClick={() => docFileRef.current?.click()}
                                style={{
                                    border: isDragging ? '2px dashed #6366f1' : '2px dashed var(--border-2, #cbd5e1)',
                                    borderRadius: 10,
                                    background: isDragging ? 'rgba(99, 102, 241, 0.08)' : 'var(--surface-2)',
                                    padding: '32px 20px',
                                    textAlign: 'center',
                                    cursor: 'pointer',
                                    transition: 'all 0.2s ease',
                                    display: 'flex',
                                    flexDirection: 'column',
                                    alignItems: 'center',
                                    gap: 10
                                }}
                            >
                                <div style={{
                                    width: 52, height: 52, borderRadius: '50%',
                                    background: isDragging ? '#6366f1' : 'rgba(99, 102, 241, 0.12)',
                                    display: 'flex', alignItems: 'center', justifyContent: 'center',
                                    color: isDragging ? '#fff' : '#6366f1', fontSize: 24,
                                    transition: 'all 0.2s ease'
                                }}>
                                    <i className="bi bi-cloud-arrow-up-fill"/>
                                </div>
                                <div style={{fontSize: 14, fontWeight: 600, color: 'var(--text)'}}>
                                    点击选择文件，或将文档拖拽至此处
                                </div>
                                <div style={{fontSize: 12, color: 'var(--text-3)'}}>
                                    支持单次批量选择或拖拽多个文档
                                </div>
                                <input
                                    type="file"
                                    ref={docFileRef}
                                    style={{display: 'none'}}
                                    accept=".docx,.xlsx,.xls,.csv,.md,.markdown,.txt,.json,.yaml,.yml,.log"
                                    multiple
                                    onChange={handleFileSelect}
                                />
                            </div>

                            {/* 支持格式卡片说明 */}
                            <div style={{
                                background: 'var(--surface-2)', borderRadius: 8, padding: '12px 14px',
                                border: '1px solid var(--border)', display: 'flex', flexDirection: 'column', gap: 8
                            }}>
                                <div style={{fontSize: 12, fontWeight: 600, color: 'var(--text-2)', display: 'flex', alignItems: 'center', gap: 6}}>
                                    <i className="bi bi-file-earmark-check" style={{color: '#6366f1'}}/>
                                    <span>支持的文档格式：</span>
                                </div>
                                <div style={{display: 'flex', flexWrap: 'wrap', gap: 6}}>
                                    <span style={{fontSize: 11, padding: '2px 8px', borderRadius: 4, background: 'rgba(37, 99, 235, 0.12)', color: '#2563eb', fontWeight: 600}}>
                                        Word 文档 (.docx)
                                    </span>
                                    <span style={{fontSize: 11, padding: '2px 8px', borderRadius: 4, background: 'rgba(16, 185, 129, 0.12)', color: '#10b981', fontWeight: 600}}>
                                        Excel 表格 (.xlsx, .xls, .csv)
                                    </span>
                                    <span style={{fontSize: 11, padding: '2px 8px', borderRadius: 4, background: 'rgba(99, 102, 241, 0.12)', color: '#6366f1', fontWeight: 600}}>
                                        Markdown (.md, .markdown)
                                    </span>
                                    <span style={{fontSize: 11, padding: '2px 8px', borderRadius: 4, background: 'rgba(16, 185, 129, 0.12)', color: '#10b981', fontWeight: 600}}>
                                        纯文本 (.txt)
                                    </span>
                                    <span style={{fontSize: 11, padding: '2px 8px', borderRadius: 4, background: 'rgba(245, 158, 11, 0.12)', color: '#f59e0b', fontWeight: 600}}>
                                        YAML (.yaml, .yml)
                                    </span>
                                    <span style={{fontSize: 11, padding: '2px 8px', borderRadius: 4, background: 'rgba(59, 130, 246, 0.12)', color: '#3b82f6', fontWeight: 600}}>
                                        JSON (.json)
                                    </span>
                                    <span style={{fontSize: 11, padding: '2px 8px', borderRadius: 4, background: 'rgba(107, 114, 128, 0.12)', color: 'var(--text-2)', fontWeight: 600}}>
                                        日志文本 (.log)
                                    </span>
                                </div>
                                <div style={{fontSize: 11, color: 'var(--text-3)', lineHeight: 1.5}}>
                                    💡 提示：文档上传后将自动切片并调用 Embedding 模型生成 512 维向量入库，可在 CMDB 智能助手中通过 <code>search_docs</code> 即刻进行自然语言检索与问答。
                                </div>
                            </div>

                            {/* 待上传文件列表 */}
                            {uploadFiles.length > 0 && (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 6}}>
                                    <div style={{fontSize: 12, fontWeight: 600, color: 'var(--text-2)', display: 'flex', justifyContent: 'space-between'}}>
                                        <span>待上传文件列表 ({uploadFiles.length})</span>
                                        <button className="btn btn-ghost" style={{padding: '0 4px', fontSize: 11, color: 'var(--text-3)'}} onClick={() => setUploadFiles([])}>
                                            清空
                                        </button>
                                    </div>
                                    <div style={{maxHeight: 140, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 4}}>
                                        {uploadFiles.map((file, idx) => (
                                            <div key={idx} style={{
                                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                                padding: '6px 10px', background: 'var(--surface-2)', borderRadius: 6,
                                                fontSize: 12, color: 'var(--text)', border: '1px solid var(--border)'
                                            }}>
                                                <div style={{display: 'flex', alignItems: 'center', gap: 6, overflow: 'hidden'}}>
                                                    <i className="bi bi-file-earmark-text" style={{color: '#6366f1', flexShrink: 0}}/>
                                                    <span style={{overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>{file.name}</span>
                                                    <span style={{color: 'var(--text-3)', fontSize: 11, flexShrink: 0}}>({(file.size / 1024).toFixed(1)} KB)</span>
                                                </div>
                                                <button className="btn btn-ghost" style={{padding: '2px 6px', fontSize: 11, color: '#ef4444'}} onClick={() => removeUploadFile(idx)} disabled={docUploading}>
                                                    <i className="bi bi-trash"/>
                                                </button>
                                            </div>
                                        ))}
                                    </div>
                                </div>
                            )}

                        </div>

                        {/* 弹窗底部操作 */}
                        <div style={{
                            padding: '14px 20px', borderTop: '1px solid var(--border)', background: 'var(--surface-2)',
                            display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 10
                        }}>
                            <button className="btn btn-ghost" onClick={() => setShowUploadModal(false)} disabled={docUploading} style={{padding: '6px 16px'}}>
                                取消
                            </button>
                            <button
                                className="btn btn-ghost"
                                onClick={handleExecuteUpload}
                                disabled={uploadFiles.length === 0 || docUploading}
                                style={{
                                    padding: '6px 18px', background: 'var(--surface)', color: 'var(--text)', border: '1px solid var(--border)', boxShadow: '0 1px 2px rgba(0,0,0,0.05)', 
                                    borderRadius: 6, display: 'flex', alignItems: 'center', gap: 6, fontWeight: 500,
                                    opacity: (uploadFiles.length === 0 || docUploading) ? 0.5 : 1, cursor: (uploadFiles.length === 0 || docUploading) ? 'not-allowed' : 'pointer'
                                }}
                            >
                                {docUploading && <i className="bi bi-arrow-repeat" style={{animation: 'aiSpin 0.8s linear infinite'}}/>}
                                <span>{docUploading ? '正在上传与向量化...' : `开始上传 (${uploadFiles.length})`}</span>
                            </button>
                        </div>

                    </div>
                </div>
            )}
        </div>
    );
}
