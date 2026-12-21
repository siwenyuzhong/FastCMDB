import React, {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {api} from '../api';

const PAGE_SIZE_OPTIONS = [20, 50, 100, 200];

function toDisplayText(raw) {
    if (raw === null || raw === undefined || raw === '') return '';
    if (typeof raw === 'string') return raw;
    if (typeof raw === 'number' || typeof raw === 'boolean') return String(raw);
    try {
        return JSON.stringify(raw);
    } catch {
        return String(raw);
    }
}

function getInstanceLabel(instance, displayField) {
    const data = instance?.data || {};
    const label = displayField ? toDisplayText(data[displayField]) : '';
    return label || instance?.id || '';
}

// 参数值可能是单选纯文本，也可能是批量选择的 JSON 数组字符串。
function parseParamValue(raw) {
    if (raw === null || raw === undefined) return [];
    const text = String(raw).trim();
    if (!text) return [];
    if (text.startsWith('[')) {
        try {
            const parsed = JSON.parse(text);
            if (Array.isArray(parsed)) return parsed.map(v => toDisplayText(v)).filter(Boolean);
        } catch (_) {
            // 不是合法 JSON 时按普通文本处理。
        }
    }
    return [text];
}

// 生成带省略号的页码列表，避免总页数很大时渲染过多按钮。
function buildPageList(current, totalPages) {
    if (totalPages <= 7) {
        return Array.from({length: totalPages}, (_, i) => i + 1);
    }
    const pages = new Set([1, totalPages, current - 1, current, current + 1]);
    if (current <= 3) [2, 3, 4].forEach(p => pages.add(p));
    if (current >= totalPages - 2) [totalPages - 3, totalPages - 2, totalPages - 1].forEach(p => pages.add(p));
    const sorted = Array.from(pages).filter(p => p >= 1 && p <= totalPages).sort((a, b) => a - b);
    const result = [];
    sorted.forEach((page, index) => {
        if (index > 0 && page - sorted[index - 1] > 1) result.push('...');
        result.push(page);
    });
    return result;
}

/**
 * 调试参数「模型数据选择器」：弹窗展示模型数据列表，支持关键字搜索、分页/页码跳转、
 * 批量勾选。单选传纯文本，多选传 JSON 数组字符串（如 ["10.0.0.1","10.0.0.2"]）。
 */
export default function ModelDataPicker({modelDefinitionId, displayField, modelName, displayFieldLabel, value, onChange}) {
    const [open, setOpen] = useState(false);
    const [keyword, setKeyword] = useState('');
    const [page, setPage] = useState(1);
    const [perPage, setPerPage] = useState(20);
    const [items, setItems] = useState([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const [selected, setSelected] = useState([]);
    const [jumpValue, setJumpValue] = useState('');
    const requestSeqRef = useRef(0);
    const abortRef = useRef(null);

    const selectedCount = selected.length;
    const totalPages = Math.max(1, Math.ceil(total / perPage));
    const pageList = useMemo(() => buildPageList(page, totalPages), [page, totalPages]);

    const load = useCallback(async (kw, pageNo, size) => {
        if (!modelDefinitionId) return;
        const seq = ++requestSeqRef.current;
        // 取消上一次仍在飞的请求：连续输入时若让旧查询继续占着服务端，新查询只能排队，页面会更慢
        if (abortRef.current) abortRef.current.abort();
        const controller = new AbortController();
        abortRef.current = controller;
        setLoading(true);
        setError('');
        try {
            const result = await api.listModelInstances({
                model_definition_id: modelDefinitionId,
                keyword: kw || '',
                page: pageNo,
                per_page: size,
                // 选择器只需要本模型的字段值，关掉关联扩展可以省掉逐张关联表的扫描
                relationMatch: false,
                signal: controller.signal,
            });
            if (seq !== requestSeqRef.current) return;
            setItems(Array.isArray(result?.items) ? result.items : []);
            setTotal(Number(result?.total) || 0);
        } catch (err) {
            if (seq !== requestSeqRef.current || err?.name === 'AbortError') return;
            setItems([]);
            setTotal(0);
            setError(err?.message || '加载模型数据失败');
        } finally {
            if (seq === requestSeqRef.current) setLoading(false);
        }
    }, [modelDefinitionId]);

    // 打开弹窗时按当前参数值恢复选中项。
    useEffect(() => {
        if (!open) return;
        setSelected(parseParamValue(value));
        setKeyword('');
        setPage(1);
        setJumpValue('');
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open]);

    // 关键字输入做 300ms 防抖，翻页/改每页数量时立即加载。
    useEffect(() => {
        if (!open) return undefined;
        const timer = setTimeout(() => load(keyword.trim(), page, perPage), keyword ? 300 : 0);
        return () => clearTimeout(timer);
    }, [open, keyword, page, perPage, load]);

    useEffect(() => {
        if (!open) {
            requestSeqRef.current += 1;
            if (abortRef.current) {
                abortRef.current.abort();
                abortRef.current = null;
            }
            setItems([]);
            setTotal(0);
            setError('');
            setLoading(false);
            return undefined;
        }
        const handleKeyDown = (event) => {
            if (event.key === 'Escape') setOpen(false);
        };
        document.addEventListener('keydown', handleKeyDown);
        return () => document.removeEventListener('keydown', handleKeyDown);
    }, [open]);

    const sourceText = [modelName, displayFieldLabel || displayField].filter(Boolean).join(' · ');
    const currentValues = parseParamValue(value);

    const toggleValue = (label) => {
        setSelected(prev => (prev.includes(label) ? prev.filter(v => v !== label) : [...prev, label]));
    };

    const pageLabels = items.map(item => getInstanceLabel(item, displayField)).filter(Boolean);
    const allPageSelected = pageLabels.length > 0 && pageLabels.every(label => selected.includes(label));

    const togglePage = () => {
        if (allPageSelected) {
            setSelected(prev => prev.filter(v => !pageLabels.includes(v)));
        } else {
            setSelected(prev => {
                const next = [...prev];
                pageLabels.forEach(label => {
                    if (!next.includes(label)) next.push(label);
                });
                return next;
            });
        }
    };

    const applySelection = () => {
        if (selected.length === 0) onChange('');
        else if (selected.length === 1) onChange(selected[0]);
        else onChange(JSON.stringify(selected));
        setOpen(false);
    };

    const gotoPage = (nextPage) => {
        const clamped = Math.min(Math.max(1, nextPage), totalPages);
        setPage(clamped);
        setJumpValue('');
    };

    const handleJump = () => {
        const parsed = Number.parseInt(jumpValue, 10);
        if (Number.isFinite(parsed)) gotoPage(parsed);
    };

    const modal = (
        <div className="modal-overlay" style={{zIndex: 2000}} onClick={() => setOpen(false)}>
            <div className="modal-box model-data-picker-modal"
                 style={{width: 'min(1080px, calc(100vw - 48px))', maxHeight: 'calc(100vh - 64px)', display: 'flex', flexDirection: 'column'}}
                 onClick={event => event.stopPropagation()}>
                <div className="modal-header" style={{flexShrink: 0}}>
                    <div className="modal-title-group">
                        <span className="modal-icon"><i className="bi bi-database"/></span>
                        <div>
                            <h3 className="modal-title">从模型数据选择</h3>
                            <div className="modal-subtitle">
                                {modelName ? `数据源：${modelName}` : '数据源'}
                                {displayFieldLabel || displayField ? ` · ${displayFieldLabel || displayField}` : ''}
                                {` · 共 ${total} 条`}
                            </div>
                        </div>
                    </div>
                    <button type="button" className="modal-close" onClick={() => setOpen(false)}>✕</button>
                </div>

                <div className="model-data-picker-toolbar">
                    <div className="remote-debug-picker-search model-data-picker-search">
                        <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                        <input
                            type="text"
                            placeholder={`搜索${modelName || '模型数据'}...`}
                            value={keyword}
                            onChange={event => {
                                setKeyword(event.target.value);
                                setPage(1);
                            }}
                            autoFocus
                        />
                        {loading && <i className="bi bi-arrow-repeat spin" style={{fontSize: 12, color: 'var(--text-3)'}}/>}
                    </div>
                    <div className="model-data-picker-toolbar-right">
                        <span className="model-data-picker-selected">已选 {selectedCount} 条</span>
                        <label className="model-data-picker-pagesize">
                            每页
                            <select
                                value={perPage}
                                onChange={event => {
                                    setPerPage(Number(event.target.value) || 20);
                                    setPage(1);
                                }}>
                                {PAGE_SIZE_OPTIONS.map(size => (
                                    <option key={size} value={size}>{size} 条</option>
                                ))}
                            </select>
                        </label>
                    </div>
                </div>

                <div className="model-data-picker-list-wrap">
                    {error ? (
                        <div className="model-data-picker-empty" style={{color: '#ef4444'}}>
                            <i className="bi bi-exclamation-circle" style={{marginRight: 4}}/>{error}
                        </div>
                    ) : loading && items.length === 0 ? (
                        <div className="model-data-picker-empty">
                            <i className="bi bi-arrow-repeat spin" style={{marginRight: 4}}/>加载中...
                        </div>
                    ) : items.length === 0 ? (
                        <div className="model-data-picker-empty">
                            <i className="bi bi-inbox" style={{marginRight: 4}}/>暂无匹配数据
                        </div>
                    ) : (
                        <>
                            <div className="model-data-picker-select-all" onClick={togglePage}>
                                <span className={`model-data-picker-check${allPageSelected ? ' is-checked' : ''}`}>
                                    {allPageSelected && <i className="bi bi-check2"/>}
                                </span>
                                <span>全选本页（{pageLabels.length} 条）</span>
                            </div>
                            <div className="model-data-picker-list">
                                {items.map(item => {
                                    const label = getInstanceLabel(item, displayField);
                                    const checked = selected.includes(label);
                                    return (
                                        <div key={item.id}
                                             className={`model-data-picker-item${checked ? ' is-selected' : ''}`}
                                             onClick={() => toggleValue(label)}
                                             title={label}>
                                            <span className={`model-data-picker-check${checked ? ' is-checked' : ''}`}>
                                                {checked && <i className="bi bi-check2"/>}
                                            </span>
                                            <i className="bi bi-file-earmark-text" style={{fontSize: 13, color: 'var(--text-2)', flexShrink: 0}}/>
                                            <div style={{flex: 1, minWidth: 0}}>
                                                <div className="model-data-picker-item-label">{label || item.id}</div>
                                                <div className="model-data-picker-item-id">{item.id}</div>
                                            </div>
                                        </div>
                                    );
                                })}
                            </div>
                        </>
                    )}
                </div>

                <div className="model-data-picker-pagination">
                    <button type="button" className="model-data-picker-page-btn" disabled={page <= 1}
                            onClick={() => gotoPage(page - 1)}>
                        <i className="bi bi-chevron-left"/>
                    </button>
                    {pageList.map((item, index) => (
                        item === '...'
                            ? <span key={`ellipsis-${index}`} className="model-data-picker-page-ellipsis">...</span>
                            : (
                                <button type="button" key={item}
                                        className={`model-data-picker-page-btn${item === page ? ' is-active' : ''}`}
                                        onClick={() => gotoPage(item)}>
                                    {item}
                                </button>
                            )
                    ))}
                    <button type="button" className="model-data-picker-page-btn" disabled={page >= totalPages}
                            onClick={() => gotoPage(page + 1)}>
                        <i className="bi bi-chevron-right"/>
                    </button>
                    <span className="model-data-picker-page-total">共 {totalPages} 页</span>
                    <div className="model-data-picker-jump">
                        <span>前往</span>
                        <input
                            type="text"
                            inputMode="numeric"
                            value={jumpValue}
                            onChange={event => setJumpValue(event.target.value.replace(/[^\d]/g, ''))}
                            onKeyDown={event => { if (event.key === 'Enter') handleJump(); }}
                        />
                        <span>页</span>
                        <button type="button" className="model-data-picker-page-btn" onClick={handleJump}>GO</button>
                    </div>
                </div>

                <div className="model-data-picker-footer">
                    <div className="model-data-picker-selection-preview">
                        {selectedCount > 0 ? (
                            <span title={selected.join(', ')}>
                                {selectedCount === 1 ? `已选：${selected[0]}` : `已选 ${selectedCount} 项，将传 JSON 数组`}
                            </span>
                        ) : (
                            <span style={{color: 'var(--text-3)'}}>未选择任何数据</span>
                        )}
                    </div>
                    <div style={{display: 'flex', gap: 8}}>
                        <button type="button" className="btn btn-sm btn-danger-solid" onClick={applySelection}>
                            确定{selectedCount > 0 ? `（${selectedCount}）` : ''}
                        </button>
                        <button type="button" className="btn btn-sm btn-default" onClick={() => setSelected([])}>
                            清空选择
                        </button>
                        <button type="button" className="btn btn-sm btn-default" onClick={() => setOpen(false)}>
                            取消
                        </button>
                    </div>
                </div>
            </div>
        </div>
    );

    return (
        <div style={{marginTop: 6}}>
            <button type="button" className="model-data-picker-trigger" onClick={() => setOpen(true)}
                style={{
                    display: 'inline-flex', alignItems: 'center', gap: 6, padding: '4px 10px',
                    borderRadius: 6, border: '1px solid rgba(56,189,248,0.45)', background: 'transparent',
                    color: 'var(--text-2)', fontSize: 12, cursor: 'pointer',
                }}>
                <i className="bi bi-database"/>
                {currentValues.length > 1 ? `已选 ${currentValues.length} 项，重新选择` : '从模型数据选择'}
                {sourceText && (
                    <span style={{
                        fontSize: 11, padding: '1px 6px', borderRadius: 8,
                        background: 'rgba(148,163,184,0.22)', color: 'var(--text-2)',
                    }}>{sourceText}</span>
                )}
            </button>

            {open && createPortal(modal, document.body)}
        </div>
    );
}
