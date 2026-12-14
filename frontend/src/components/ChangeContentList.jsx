import React, {useEffect, useMemo, useRef, useState} from 'react';
import {formatChangeValue} from '../utils/changeValue';

// 变更记录的「变更内容」可能一条记录就有几十个变更项，单个字段（例如「关联 IP 地址」）
// 还可能是上百个取值拼起来的超长字符串，直接把表格行/详情卡片撑到几千像素高。
// 这里统一收口：折叠时限高（超长取值先按字符截断），点「展开」后在固定高度里滚动看全文。
const COLLAPSED_HEIGHT = 76;
const EXPANDED_HEIGHT = 320;
const VALUE_PREVIEW_LEN = 120;
const MAX_PREVIEW_ITEMS = 8;

export default function ChangeContentList({action, changes, maxWidth = 'none'}) {
    const list = useMemo(() => (Array.isArray(changes) ? changes : []), [changes]);
    const bodyRef = useRef(null);
    const [expanded, setExpanded] = useState(false);
    const [overflow, setOverflow] = useState(false);

    // 取值先格式化成字符串再截断/渲染，避免超长字符串被反复拼接
    const items = useMemo(() => list.map((ch) => {
        const oldText = formatChangeValue(ch.old);
        const newText = formatChangeValue(ch.new);
        return {label: ch.label || ch.field, oldText, newText};
    }), [list]);

    // 折叠时被截断的取值里还藏着内容，这种情况即使高度没超出也要给出「展开」
    const hasLongValue = useMemo(
        () => items.some(it => it.oldText.length > VALUE_PREVIEW_LEN || it.newText.length > VALUE_PREVIEW_LEN),
        [items],
    );

    useEffect(() => {
        // 只量折叠态：展开后内容变了不影响「要不要给折叠按钮」，避免来回抖动
        if (expanded) return undefined;
        const el = bodyRef.current;
        if (!el) return undefined;
        const measure = () => setOverflow(el.scrollHeight > COLLAPSED_HEIGHT + 2);
        measure();
        // 列宽变化会让同样的内容排成不同行数，重新测量
        if (typeof ResizeObserver === 'undefined') return undefined;
        const ro = new ResizeObserver(measure);
        ro.observe(el);
        return () => ro.disconnect();
    }, [expanded, items]);

    if (items.length === 0) {
        return <span style={{color: 'var(--text-3)'}}>—</span>;
    }

    const collapsible = overflow || hasLongValue;
    const shownItems = expanded ? items : items.slice(0, MAX_PREVIEW_ITEMS);
    const hiddenItems = !expanded && items.length > MAX_PREVIEW_ITEMS;
    const boxStyle = {
        display: 'flex',
        flexDirection: 'column',
        gap: 4,
        maxWidth,
        ...(expanded
            ? {maxHeight: EXPANDED_HEIGHT, overflowY: 'auto', overflowX: 'hidden', paddingRight: 6}
            : {
                maxHeight: COLLAPSED_HEIGHT,
                overflow: 'hidden',
                // 底部内阴影提示「下面还有内容」；用渐变色块会在行 hover 变色时露馅
                ...(overflow ? {boxShadow: 'inset 0 -14px 10px -10px rgba(0,0,0,0.22)'} : {}),
            }),
    };

    const preview = (text) => {
        if (expanded || text.length <= VALUE_PREVIEW_LEN) return text;
        return `${text.slice(0, VALUE_PREVIEW_LEN)}…`;
    };

    return (
        <>
            <div ref={bodyRef} style={boxStyle}>
                {shownItems.map((it, i) => (
                    <div key={i} style={{fontSize: 12, color: 'var(--text-2)', lineHeight: 1.6, overflowWrap: 'anywhere'}}>
                        <span style={{fontWeight: 500, color: 'var(--text)', marginRight: 6}}>{it.label}:</span>
                        {action === 'update' ? (
                            <>
                                <span style={{
                                    color: '#ef4444', textDecoration: 'line-through', opacity: 0.85,
                                    overflowWrap: 'anywhere',
                                }}>{preview(it.oldText)}</span>
                                <span style={{margin: '0 6px', color: 'var(--text-3)'}}>→</span>
                                <span style={{color: '#16a34a', overflowWrap: 'anywhere'}}>{preview(it.newText)}</span>
                            </>
                        ) : (
                            <span style={{overflowWrap: 'anywhere'}}>{preview(action === 'delete' ? it.oldText : it.newText)}</span>
                        )}
                    </div>
                ))}
                {hiddenItems && (
                    <div style={{fontSize: 12, color: 'var(--text-3)'}}>… 还有 {items.length - MAX_PREVIEW_ITEMS} 项变更</div>
                )}
            </div>
            {collapsible && (
                <button
                    type="button"
                    className="btn"
                    onClick={() => setExpanded(prev => !prev)}
                    style={{
                        background: 'transparent', border: 'none', padding: '2px 0', marginTop: 2,
                        color: '#6366f1', fontSize: 12, cursor: 'pointer', height: 'auto', lineHeight: 1.5,
                    }}
                >
                    <i className={`bi ${expanded ? 'bi-chevron-up' : 'bi-chevron-down'}`}/>
                    {expanded ? '收起' : `展开查看全部 ${items.length} 项`}
                </button>
            )}
        </>
    );
}
