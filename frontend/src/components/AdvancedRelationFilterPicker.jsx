import React, {useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {getRelationOptionLabel} from './ModelInstanceShared';

const PANEL_MAX_HEIGHT = 260;
const PANEL_MIN_WIDTH = 280;
const PANEL_GAP = 6;
const VIEWPORT_PADDING = 8;

/**
 * 高级查询「关联字段」值选择器。
 *
 * 面板通过 Portal 渲染到高级查询弹层内部，但使用 fixed 定位浮在触发框下方，
 * 因此展开/收起不会改变条件筛选区域的高度，也不会被滚动容器裁剪。
 */
export default function AdvancedRelationFilterPicker({value, options = [], field, loading = false, onChange, portalTarget}) {
    const [open, setOpen] = useState(false);
    const [searchText, setSearchText] = useState('');
    const [panelStyle, setPanelStyle] = useState({top: 0, left: 0, width: PANEL_MIN_WIDTH, maxHeight: PANEL_MAX_HEIGHT});
    const triggerRef = useRef(null);
    const panelRef = useRef(null);
    const searchInputRef = useRef(null);

    const formattedOptions = useMemo(() => options.map((option) => ({
        ...option,
        displayLabel: getRelationOptionLabel(field, option),
    })), [options, field]);

    const filteredOptions = useMemo(() => {
        const query = searchText.trim().toLowerCase();
        if (!query) return formattedOptions;
        return formattedOptions.filter((option) => (
            (option.displayLabel && option.displayLabel.toLowerCase().includes(query))
            || (option.label && String(option.label).toLowerCase().includes(query))
            || String(option.value).toLowerCase().includes(query)
        ));
    }, [formattedOptions, searchText]);

    const selectedOption = formattedOptions.find((option) => String(option.value) === String(value));
    const displayText = loading
        ? '加载中...'
        : selectedOption
            ? selectedOption.displayLabel
            : (value ? `${value} (当前值)` : '点击选择关联数据');

    const updatePosition = useCallback(() => {
        const trigger = triggerRef.current;
        if (!trigger) return;
        const rect = trigger.getBoundingClientRect();
        const viewportWidth = window.innerWidth;
        const viewportHeight = window.innerHeight;
        const width = Math.max(rect.width, PANEL_MIN_WIDTH);
        const left = Math.min(
            Math.max(VIEWPORT_PADDING, rect.left),
            Math.max(VIEWPORT_PADDING, viewportWidth - width - VIEWPORT_PADDING),
        );

        const spaceAbove = rect.top - PANEL_GAP - VIEWPORT_PADDING;
        const spaceBelow = viewportHeight - rect.bottom - PANEL_GAP - VIEWPORT_PADDING;
        // 默认向下展开，避免浮层顶到顶部导航栏；下方空间确实不足时再向上展开。
        const placeBelow = spaceBelow >= 120 || spaceBelow >= spaceAbove;
        const available = Math.max(80, placeBelow ? spaceBelow : spaceAbove);
        const maxHeight = Math.min(PANEL_MAX_HEIGHT, available);

        if (placeBelow) {
            setPanelStyle({
                left,
                width,
                maxHeight,
                top: rect.bottom + PANEL_GAP,
                bottom: 'auto',
            });
        } else {
            setPanelStyle({
                left,
                width,
                maxHeight,
                top: 'auto',
                bottom: viewportHeight - rect.top + PANEL_GAP,
            });
        }
    }, []);

    useLayoutEffect(() => {
        if (!open) return undefined;
        updatePosition();
        const timer = setTimeout(() => searchInputRef.current && searchInputRef.current.focus(), 30);
        const onViewportChange = () => updatePosition();
        window.addEventListener('resize', onViewportChange);
        window.addEventListener('scroll', onViewportChange, true);
        return () => {
            clearTimeout(timer);
            window.removeEventListener('resize', onViewportChange);
            window.removeEventListener('scroll', onViewportChange, true);
        };
    }, [open, updatePosition]);

    useEffect(() => {
        if (!open) {
            setSearchText('');
            return undefined;
        }
        const handleMouseDown = (event) => {
            const target = event.target;
            if (triggerRef.current?.contains(target) || panelRef.current?.contains(target)) return;
            setOpen(false);
        };
        const handleKeyDown = (event) => {
            if (event.key === 'Escape') setOpen(false);
        };
        document.addEventListener('mousedown', handleMouseDown);
        document.addEventListener('keydown', handleKeyDown);
        return () => {
            document.removeEventListener('mousedown', handleMouseDown);
            document.removeEventListener('keydown', handleKeyDown);
        };
    }, [open]);

    const selectValue = (nextValue) => {
        onChange(nextValue);
        setOpen(false);
    };

    return (
        <div className="advanced-filter-relation-picker" style={{flex: 1, minWidth: 0}}>
            <div
                ref={triggerRef}
                className={`relation-dropdown-trigger${open ? ' is-open' : ''}`}
                title={displayText || undefined}
                onClick={() => setOpen((prev) => !prev)}
            >
                <span className={`relation-dropdown-trigger-text${!value ? ' is-placeholder' : ''}`}>{displayText}</span>
                <span className="relation-dropdown-arrow">{open ? '▲' : '▼'}</span>
            </div>

            {open && createPortal(
                <div
                    ref={panelRef}
                    className="advanced-relation-filter-popover"
                    style={{...panelStyle, position: 'fixed', zIndex: 100001}}
                >
                    <div className="relation-dropdown-search-wrap">
                        <input
                            ref={searchInputRef}
                            className="relation-dropdown-search"
                            type="text"
                            placeholder="输入关键字搜索关联数据..."
                            value={searchText}
                            onChange={(event) => setSearchText(event.target.value)}
                        />
                    </div>
                    <div className="advanced-relation-filter-options">
                        <div
                            className={`relation-dropdown-option is-clear${!value ? ' is-checked' : ''}`}
                            onClick={() => selectValue('')}
                        >
                            ---- (清除选择)
                        </div>
                        {filteredOptions.length === 0 ? (
                            <div className="relation-dropdown-option" style={{color: 'var(--text-3)', cursor: 'default'}}>
                                {loading ? '加载中...' : '无匹配项'}
                            </div>
                        ) : filteredOptions.map((option) => {
                            const isChecked = String(option.value) === String(value);
                            return (
                                <div
                                    key={option.value}
                                    className={`relation-dropdown-option${isChecked ? ' is-checked' : ''}`}
                                    onClick={() => selectValue(option.value)}
                                    title={option.displayLabel}
                                >
                                    {option.displayLabel}
                                </div>
                            );
                        })}
                    </div>
                </div>,
                portalTarget || document.body,
            )}
        </div>
    );
}
