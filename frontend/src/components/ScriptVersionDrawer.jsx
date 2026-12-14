import React, {useState, useEffect} from 'react';
import {api} from '../api';
import pythonLogo from '../img/python.png';
import shellLogo from '../img/shell.png';
import windowsLogo from '../img/windows.svg';

const scriptLogo = (type) => {
    if (type === 'python' || type === 'py') return pythonLogo;
    if (type === 'powershell' || type === 'ps1' || type === 'bat' || type === 'cmd') return windowsLogo;
    return shellLogo;
};

const scriptTypeLabel = (type) => {
    if (type === 'python' || type === 'py') return 'Python';
    if (type === 'powershell' || type === 'ps1') return 'PowerShell';
    if (type === 'bat' || type === 'cmd') return 'Batch';
    return 'Shell';
};

// 版本快照里的参数摘要：空串代表该版本入库时还没有参数快照（存量数据），与 '[]'（明确无参数）不同。
const paramSummary = (raw) => {
    if (!raw) return null;
    let arr = [];
    try {
        arr = JSON.parse(raw);
    } catch {
        return '（参数配置无法解析）';
    }
    if (!Array.isArray(arr) || arr.length === 0) return '无';
    return arr.map(p => p?.name || p?.id).filter(Boolean).join('、') || '无';
};

export default function ScriptVersionDrawer({script, onClose, onRestore}) {
    const [versions, setVersions] = useState([]);
    const [loading, setLoading] = useState(true);
    const [selectedVersion, setSelectedVersion] = useState(null);
    const [showContent, setShowContent] = useState(false);

    useEffect(() => {
        if (!script) return;
        (async () => {
            setLoading(true);
            try {
                const data = await api.listScriptVersions(script.id);
                setVersions(data || []);
            } catch (err) {
                console.error('加载版本列表失败', err);
            } finally {
                setLoading(false);
            }
        })();
    }, [script]);

    useEffect(() => {
        if (script) {
            document.body.style.overflow = 'hidden';
        } else {
            document.body.style.overflow = '';
        }
        return () => { document.body.style.overflow = ''; };
    }, [script]);

    const handleRestoreClick = (v) => {
        if (onRestore) {
            onRestore(v);
        }
    };

    const handleDeleteVersion = async (e, v, idx) => {
        e.stopPropagation();
        if (idx === 0) {
            alert('当前版本不能删除');
            return;
        }
        if (!confirm(`确定要删除版本 ${v.version} 吗？`)) return;
        try {
            await api.deleteScriptVersion(script.id, v.id);
            setVersions(prev => prev.filter(ver => ver.id !== v.id));
            if (selectedVersion?.id === v.id) {
                setSelectedVersion(null);
                setShowContent(false);
            }
        } catch (err) {
            console.error('删除版本失败', err);
        }
    };

    if (!script) return null;

    return (
        <div className="inspect-drawer-overlay">
            <div className="inspect-drawer">
                <div className="inspect-drawer-header">
                    <h3><i className="bi bi-clock-history"/> 版本管理</h3>
                    <div style={{display: 'flex', alignItems: 'center', gap: 8, marginLeft: 12, fontSize: 13, color: 'var(--text-2)'}}>
                        <img
                            src={scriptLogo(script.type)}
                            alt={script.type}
                            style={{width: 16, height: 16, objectFit: 'contain'}}
                        />
                        {script.name}
                        {versions.length > 0 && (
                            <span style={{
                                fontSize: 10, fontWeight: 600, fontFamily: 'monospace',
                                padding: '1px 6px', borderRadius: 4,
                                background: 'rgba(34,197,94,0.15)',
                                color: '#22c55e',
                            }}>
                                {versions[0].version}
                            </span>
                        )}
                    </div>
                    <button className="inspect-drawer-close" onClick={onClose}>✕</button>
                </div>
                <div className="inspect-drawer-body" style={{padding: 0, height: 'calc(100vh - 120px)'}}>
                    {loading ? (
                        <div style={{padding: 32, textAlign: 'center', color: 'var(--text-3)'}}>
                            <i className="bi bi-arrow-repeat spin"/> 加载中...
                        </div>
                    ) : versions.length === 0 ? (
                        <div style={{padding: 32, textAlign: 'center', color: 'var(--text-3)'}}>
                            <div style={{fontSize: 32, marginBottom: 12, opacity: 0.4}}><i className="bi bi-clock-history"/></div>
                            <div>暂无版本记录</div>
                            <div style={{fontSize: 12, marginTop: 6}}>每次保存脚本将自动生成版本快照</div>
                        </div>
                    ) : (
                        <div style={{fontSize: 13, display: 'flex', flexDirection: 'column', height: '100%'}}>
                            <div style={{flex: 1, overflowY: 'auto'}}>
                                {versions.map((v, idx) => (
                                    <div key={v.id}>
                                        <div
                                            onClick={() => {
                                                if (selectedVersion?.id === v.id) {
                                                    setSelectedVersion(null);
                                                    setShowContent(false);
                                                } else {
                                                    setSelectedVersion(v);
                                                    setShowContent(true);
                                                }
                                            }}
                                            style={{
                                                display: 'flex', alignItems: 'center', gap: 8,
                                                padding: '10px 16px', cursor: 'pointer',
                                                background: selectedVersion?.id === v.id ? 'var(--bg-3)' : 'transparent',
                                                borderBottom: '1px solid var(--border-2)',
                                            }}
                                        >
                                            <span style={{
                                                flexShrink: 0, fontSize: 12, fontWeight: 600,
                                                color: 'var(--accent)', fontFamily: 'monospace',
                                            }}>
                                                {v.version}
                                            </span>
                                            {idx === 0 && (
                                                <span style={{
                                                    flexShrink: 0, fontSize: 10, fontWeight: 600,
                                                    padding: '1px 6px', borderRadius: 4,
                                                    background: 'rgba(34,197,94,0.15)',
                                                    color: '#22c55e',
                                                    lineHeight: 1.6,
                                                }}>
                                                    当前版本
                                                </span>
                                            )}
                                            <span style={{flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                                {v.name}
                                            </span>
                                            <span style={{flexShrink: 0, color: 'var(--text-3)', fontSize: 11}}>
                                                {formatTime(v.created_at)}
                                            </span>
                                            <button
                                                className="btn-icon btn-danger"
                                                onClick={(e) => handleDeleteVersion(e, v, idx)}
                                                title="删除版本"
                                                style={{fontSize: 11, width: 20, height: 20, opacity: 0.6}}
                                            >
                                                <i className="bi bi-trash-fill"/>
                                            </button>
                                            <span style={{flexShrink: 0, color: 'var(--text-3)', fontSize: 11}}>
                                                <i className={`bi bi-chevron-${selectedVersion?.id === v.id ? 'up' : 'down'}`}/>
                                            </span>
                                        </div>
                                        {selectedVersion?.id === v.id && showContent && (
                                            <div style={{
                                                padding: '8px 16px 12px',
                                                background: 'var(--bg-3)',
                                                borderBottom: '1px solid var(--border-2)',
                                            }}>
                                                <div style={{marginBottom: 6, fontSize: 11, color: 'var(--text-3)', display: 'flex', alignItems: 'center', gap: 8}}>
                                                    <span style={{fontWeight: 600, color: 'var(--text-2)'}}>版本: {v.version}</span>
                                                    {idx === 0 && (
                                                        <span style={{
                                                            fontSize: 10, fontWeight: 600,
                                                            padding: '1px 6px', borderRadius: 4,
                                                            background: 'rgba(34,197,94,0.15)',
                                                            color: '#22c55e',
                                                            lineHeight: 1.6,
                                                        }}>
                                                            当前版本
                                                        </span>
                                                    )}
                                                    <span>{scriptTypeLabel(v.type)}</span>
                                                </div>
                                                {v.description && (
                                                    <div style={{marginBottom: 6, fontSize: 11, color: 'var(--text-2)'}}>
                                                        {v.description}
                                                    </div>
                                                )}
                                                {(() => {
                                                    const inSummary = paramSummary(v.input_params);
                                                    const outSummary = paramSummary(v.output_params);
                                                    if (inSummary === null && outSummary === null) {
                                                        return (
                                                            <div style={{marginBottom: 6, fontSize: 11, color: 'var(--text-3)'}}>
                                                                <i className="bi bi-info-circle" style={{marginRight: 4}}/>
                                                                该版本未记录参数配置，恢复时将保留当前参数
                                                            </div>
                                                        );
                                                    }
                                                    return (
                                                        <div style={{
                                                            marginBottom: 6, fontSize: 11, color: 'var(--text-2)',
                                                            display: 'flex', flexDirection: 'column', gap: 2,
                                                        }}>
                                                            <div>
                                                                <span style={{color: 'var(--text-3)'}}>入参：</span>
                                                                {inSummary === null ? '未记录' : inSummary}
                                                            </div>
                                                            <div>
                                                                <span style={{color: 'var(--text-3)'}}>出参：</span>
                                                                {outSummary === null ? '未记录' : outSummary}
                                                            </div>
                                                        </div>
                                                    );
                                                })()}
                                                <div style={{
                                                    background: '#1a1a1a', borderRadius: 4, padding: '8px 10px',
                                                    maxHeight: 300, overflowY: 'auto', marginBottom: 8,
                                                }}>
                                                    <pre style={{
                                                        margin: 0, fontSize: 11, lineHeight: 1.5,
                                                        whiteSpace: 'pre-wrap', wordBreak: 'break-all',
                                                        color: '#f0f0f0',
                                                    }}>{v.content || '(空)'}</pre>
                                                </div>
                                                <div style={{display: 'flex', gap: 6}}>
                                                    <button
                                                        className="btn-sm ts"
                                                        style={{fontSize: 11}}
                                                        onClick={() => handleRestoreClick(v)}
                                                    >
                                                        <i className="bi bi-arrow-counterclockwise" style={{marginRight: 3}}/>
                                                        恢复此版本
                                                    </button>
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                ))}
                            </div>
                            <div style={{
                                flexShrink: 0, borderTop: '1px solid var(--border-2)',
                                padding: '8px 16px', fontSize: 12, color: 'var(--text-3)',
                                textAlign: 'center',
                            }}>
                                共 {versions.length} 个版本
                            </div>
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
}

function formatTime(t) {
    if (!t) return '—';
    try {
        return new Date(t).toLocaleString('zh-CN', {timeZone: 'Asia/Shanghai'});
    } catch {
        return t;
    }
}
