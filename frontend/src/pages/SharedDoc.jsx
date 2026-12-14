import React, {useState, useEffect} from 'react';
import {useParams} from 'react-router-dom';
import ReactMarkdown from 'react-markdown';
import rehypeHighlight from 'rehype-highlight';
import {useTheme} from '../ThemeContext';
import {loadConfig, getFlaskApiBase} from '../config';
// highlight.js 主题样式本地打包（来源 highlight.js/styles），避免无外网时依赖 jsdelivr CDN
import hljsLightCss from '../assets/hljs-github.css?raw';
import hljsDarkCss from '../assets/hljs-github-dark.css?raw';

export default function SharedDoc() {
    const {id} = useParams();
    const {theme} = useTheme();
    const [apiBase, setApiBase] = useState('');
    const [doc, setDoc] = useState(null);
    const [error, setError] = useState('');

    useEffect(() => {
        loadConfig().then(() => setApiBase(getFlaskApiBase()));
    }, []);

    useEffect(() => {
        const styleId = 'hljs-shared-theme';
        const existing = document.getElementById(styleId);
        if (existing) existing.remove();
        const style = document.createElement('style');
        style.id = styleId;
        style.textContent = theme === 'dark' ? hljsDarkCss : hljsLightCss;
        document.head.appendChild(style);
        return () => { const el = document.getElementById(styleId); if (el) el.remove(); };
    }, [theme]);

    useEffect(() => {
        if (!apiBase || !id) return;
        fetch(`${apiBase}/api/product-docs/${id}`)
            .then(r => r.ok ? r.json() : Promise.reject())
            .then(setDoc)
            .catch(() => setError('文档不存在或已删除'));
    }, [apiBase, id]);

    if (error) {
        return (
            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'center', minHeight: '100vh',
                background: 'var(--bg)', color: 'var(--text-3)', fontSize: 16, flexDirection: 'column', gap: 12}}>
                <i className="bi bi-file-earmark-x" style={{fontSize: 48, opacity: .3}}/>
                <span>{error}</span>
            </div>
        );
    }

    if (!doc) {
        return (
            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'center', minHeight: '100vh',
                background: 'var(--bg)', color: 'var(--text-3)', fontSize: 14}}>
                <i className="bi bi-arrow-repeat bi-spin" style={{marginRight: 8}}/> 加载中...
            </div>
        );
    }

    return (
        <div style={{maxWidth: 860, margin: '0 auto', height: '100vh', overflowY: 'auto',
            background: 'var(--bg)'}}>
            <style>{`.markdown-preview{white-space:pre-wrap}.markdown-preview pre{overflow-x:auto;padding:12px 16px;border-radius:6px}.markdown-preview pre code{white-space:pre;word-break:normal;overflow-wrap:normal}.markdown-preview code{font-size:13px;padding:2px 6px;border-radius:4px}`}</style>
            <div style={{position: 'sticky', top: 0, background: 'var(--bg)', zIndex: 10, padding: '40px 24px 0'}}>
                {doc.title && (
                    <h1 style={{fontSize: 24, fontWeight: 700, color: 'var(--text)', marginBottom: 8, paddingBottom: 12,
                        borderBottom: '1px solid var(--border)'}}>{doc.title}</h1>
                )}
                {doc.created_by && (
                    <div style={{fontSize: 13, color: 'var(--text-3)', marginBottom: 24, display: 'flex', gap: 16}}>
                        <span><i className="bi bi-person" style={{marginRight: 4}}/>{doc.created_by}</span>
                        {doc.updated_at && <span><i className="bi bi-clock" style={{marginRight: 4}}/>{new Date(doc.updated_at).toLocaleString()}</span>}
                    </div>
                )}
            </div>
            <div className="markdown-preview" style={{lineHeight: 1.8, fontSize: 15, color: 'var(--text)', padding: '0 24px 40px'}}>
                <ReactMarkdown rehypePlugins={[rehypeHighlight]}
                               components={{img: ({...props}) => <img {...props} style={{maxWidth: '100%', height: 'auto'}} />}}>
                    {doc.content || ''}
                </ReactMarkdown>
            </div>
        </div>
    );
}
