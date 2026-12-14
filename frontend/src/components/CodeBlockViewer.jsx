import React, {useEffect, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {copyText} from '../utils/clipboard';

// 工具库调试结果/失败原因的统一展示块：标题行带一键复制、一键全屏查看，内容保持原样换行。
export default function CodeBlockViewer({
    text,
    label = '',
    tone = 'default',      // default | error
    maxHeight = 300,
    compact = false,
    className = '',
    style,
}) {
    const [copied, setCopied] = useState(false);
    const [fullscreen, setFullscreen] = useState(false);
    const copyTimerRef = useRef(null);
    const value = (() => {
        if (text == null) return '';
        if (typeof text === 'string') return text;
        try { return JSON.stringify(text, null, 2); } catch (_) { return String(text); }
    })();

    useEffect(() => {
        if (!fullscreen) return undefined;
        const handleKeyDown = (e) => {
            if (e.key === 'Escape') setFullscreen(false);
        };
        const previousOverflow = document.body.style.overflow;
        window.addEventListener('keydown', handleKeyDown);
        document.body.style.overflow = 'hidden';
        return () => {
            window.removeEventListener('keydown', handleKeyDown);
            document.body.style.overflow = previousOverflow;
        };
    }, [fullscreen]);

    useEffect(() => () => {
        if (copyTimerRef.current) window.clearTimeout(copyTimerRef.current);
    }, []);

    const handleCopy = (e) => {
        e.stopPropagation();
        copyText(value).then(() => {
            setCopied(true);
            if (copyTimerRef.current) window.clearTimeout(copyTimerRef.current);
            copyTimerRef.current = window.setTimeout(() => setCopied(false), 1600);
        }).catch(() => { /* 复制失败时保持按钮原样 */ });
    };

    const preClassName = ['code-viewer-pre', tone === 'error' ? 'code-viewer-pre-error' : '', className].filter(Boolean).join(' ');
    const preStyle = {
        margin: 0,
        fontSize: 11,
        lineHeight: 1.5,
        whiteSpace: 'pre-wrap',
        wordBreak: 'break-all',
        background: '#1a1a1a',
        color: tone === 'error' ? '#ef4444' : '#f0f0f0',
        padding: compact ? '6px 8px' : '8px 10px',
        borderRadius: 4,
        maxHeight: typeof maxHeight === 'number' ? `${maxHeight}px` : maxHeight,
        overflowY: 'auto',
        ...style,
    };

    const toolbar = (
        <div className="code-viewer-toolbar">
            {label ? <span className="code-viewer-label">{label}</span> : <span/>}
            <button type="button" className="code-viewer-btn" onClick={handleCopy} title="一键复制">
                <i className={`bi ${copied ? 'bi-check-lg' : 'bi-clipboard'}`}/> {copied ? '已复制' : '复制'}
            </button>
            <button type="button" className="code-viewer-btn" onClick={(e) => {
                e.stopPropagation();
                setFullscreen(true);
            }} title="一键全屏查看">
                <i className="bi bi-arrows-fullscreen"/> 全屏
            </button>
        </div>
    );

    return (
        <>
            <div className="code-viewer">
                {toolbar}
                <pre className={preClassName} style={preStyle}>{value}</pre>
            </div>
            {fullscreen && createPortal(
                <div className="code-viewer-fullscreen-overlay" onClick={() => setFullscreen(false)}>
                    <div className="code-viewer-fullscreen" onClick={(e) => e.stopPropagation()}>
                        <div className="code-viewer-fullscreen-header">
                            <span className="code-viewer-fullscreen-title">
                                <i className="bi bi-file-earmark-code" style={{marginRight: 6}}/>{label || '内容查看'}
                            </span>
                            <button type="button" className="code-viewer-btn" onClick={handleCopy} title="一键复制">
                                <i className={`bi ${copied ? 'bi-check-lg' : 'bi-clipboard'}`}/> {copied ? '已复制' : '复制'}
                            </button>
                            <button type="button" className="code-viewer-btn" onClick={() => setFullscreen(false)} title="关闭全屏（ESC）">
                                <i className="bi bi-x-lg"/> 关闭 (ESC)
                            </button>
                        </div>
                        <pre className={preClassName} style={{...preStyle, maxHeight: 'none', borderRadius: 0, fontSize: 12, padding: '16px 18px'}}>{value}</pre>
                    </div>
                </div>,
                document.body,
            )}
        </>
    );
}
