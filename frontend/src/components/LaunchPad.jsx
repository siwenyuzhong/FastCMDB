import React, {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {useLocation, useNavigate} from 'react-router-dom';
import {
    useUserModules,
    useModuleDefs,
    useNavCategories,
    filterNavItems,
    buildNavStructure,
} from './AppSidebar';

// Launchpad 展示偏好：仅影响本机显示，存 localStorage。
// 展示模式：normal（有分类就展示分类标题）/ pure（纯净模式，忽略分类，全部模块平铺）。
// 布局：每行 4 / 6 / 8 列。
const LP_PREFS_KEY = 'launchpadPrefs';
function loadLaunchpadPrefs() {
    try {
        const raw = JSON.parse(localStorage.getItem(LP_PREFS_KEY) || '{}');
        return {
            displayMode: raw.displayMode === 'pure' ? 'pure' : 'normal',
            columns: [4, 6, 8].includes(raw.columns) ? raw.columns : 4,
        };
    } catch (e) {
        return {displayMode: 'normal', columns: 4};
    }
}
function saveLaunchpadPrefs(prefs) {
    try { localStorage.setItem(LP_PREFS_KEY, JSON.stringify(prefs)); } catch (e) { /* ignore */ }
}

// Mac Launchpad 风格的模块启动器：全屏毛玻璃 + 模块宫格，点击跳转，关闭按钮/Esc 关闭。
// 数据来源与侧边栏完全一致（模块权限过滤 + 导航管理分组），保证两种导航样式行为统一。
export default function LaunchPad({onClose}) {
    const navigate = useNavigate();
    const location = useLocation();
    const autoModules = useUserModules();
    const moduleDefs = useModuleDefs();
    const navCategories = useNavCategories();
    const [query, setQuery] = useState('');
    const [closing, setClosing] = useState(false);
    const [prefs, setPrefs] = useState(loadLaunchpadPrefs);
    const [settingsOpen, setSettingsOpen] = useState(false);
    const [page, setPage] = useState(0);
    const settingsRef = useRef(null);
    const overlayRef = useRef(null);
    const bodyRef = useRef(null);
    const wheelLock = useRef(0);      // wheel 翻页节流时间戳
    const dragStart = useRef(null);   // {x, y}
    const didDrag = useRef(false);    // 本次手势是否已判定为翻页（用于抑制误点击）
    const didJumpToActive = useRef(false);

    // 关闭时先播“合上”动画，动画结束再卸载，避免生硬闪退
    const startClose = useCallback(() => {
        setClosing(prev => {
            if (!prev) setTimeout(onClose, 170);
            return true;
        });
    }, [onClose]);

    // 当前页面对应的模块：取最长匹配（如 /tasks/history 优先命中「任务历史」而非「任务管理」）
    const activeKey = useMemo(() => {
        const path = location.pathname;
        const all = [];
        const walk = (items) => items.forEach(it => all.push(it));
        const items = filterNavItems(autoModules, moduleDefs);
        const structure = buildNavStructure(items, navCategories);
        if (structure) structure.forEach(sec => walk(sec.items)); else walk(items);
        let best = null;
        for (const it of all) {
            const hit = it.to === '/'
                ? path === '/'
                : (path === it.to || path.startsWith(it.to + '/'));
            if (hit && (!best || it.to.length > best.to.length)) best = it;
        }
        return best ? (best.moduleKey || best.to) : null;
    }, [autoModules, moduleDefs, navCategories, location.pathname]);

    // 点击设置面板外部时收起面板（但保留 launchpad 本身）
    useEffect(() => {
        if (!settingsOpen) return;
        const onDown = (e) => {
            if (settingsRef.current && !settingsRef.current.contains(e.target)) setSettingsOpen(false);
        };
        document.addEventListener('mousedown', onDown);
        return () => document.removeEventListener('mousedown', onDown);
    }, [settingsOpen]);

    useEffect(() => {
        const onKey = (e) => {
            if (e.key === 'Escape') {
                if (settingsOpen) { setSettingsOpen(false); return; }
                startClose();
            }
        };
        document.addEventListener('keydown', onKey);
        const prev = document.body.style.overflow;
        document.body.style.overflow = 'hidden';
        return () => {
            document.removeEventListener('keydown', onKey);
            document.body.style.overflow = prev;
        };
    }, [startClose, settingsOpen]);

    const updatePrefs = useCallback((patch) => {
        setPrefs(prev => {
            const next = {...prev, ...patch};
            saveLaunchpadPrefs(next);
            return next;
        });
    }, []);

    // 收集全部模块（附所属分类名），再按关键词过滤。纯净模式忽略分类。
    const allItems = useMemo(() => {
        const items = filterNavItems(autoModules, moduleDefs);
        const tagged = [];
        if (prefs.displayMode === 'pure') {
            items.forEach(it => tagged.push({...it, categoryName: ''}));
        } else {
            const structure = buildNavStructure(items, navCategories) || [{type: 'uncategorized', items}];
            structure.forEach(sec => {
                const catName = sec.type === 'category' ? sec.name : '';
                sec.items.forEach(it => tagged.push({...it, categoryName: catName}));
            });
        }
        const kw = query.trim().toLowerCase();
        return kw ? tagged.filter(it => it.label.toLowerCase().includes(kw)) : tagged;
    }, [autoModules, moduleDefs, navCategories, query, prefs.displayMode]);

    // 每页固定 4 行 × N 列
    const perPage = prefs.columns * 4;
    const pageCount = Math.max(1, Math.ceil(allItems.length / perPage));
    const safePage = Math.min(page, pageCount - 1);
    const pageItems = useMemo(
        () => allItems.slice(safePage * perPage, (safePage + 1) * perPage),
        [allItems, safePage, perPage],
    );
    // 当前页是否稀疏（模块少时放大图标）
    const sparse = pageItems.length <= prefs.columns;

    // 布局/搜索变化时回到第 1 页；首次打开跳到当前模块所在页（仅一次）
    useEffect(() => { setPage(0); }, [prefs.columns, prefs.displayMode, query]);

    useEffect(() => {
        if (didJumpToActive.current || query || !allItems.length) return;
        const idx = allItems.findIndex(it => (it.moduleKey || it.to) === activeKey);
        if (idx >= 0) {
            didJumpToActive.current = true;
            setPage(Math.floor(idx / perPage));
        }
    }, [allItems, activeKey, perPage, query]);

    const turnPage = useCallback((delta) => {
        const next = Math.min(pageCount - 1, Math.max(0, page + delta));
        if (next === page) return; // 已到边界（或只有一页）
        setPage(next);
    }, [page, pageCount]);

    // 触摸板/滚轮切页：拦截 wheel，阻止整个页面滚动，只翻模块图标那一页。
    // 非 passive 监听才能 preventDefault；节流避免一次惯性滑动翻多页。
    useEffect(() => {
        const el = overlayRef.current;
        if (!el) return;
        const onWheel = (e) => {
            e.preventDefault();
            const now = Date.now();
            if (now - wheelLock.current < 420) return;
            const delta = Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY;
            if (Math.abs(delta) < 12) return;
            wheelLock.current = now;
            turnPage(delta > 0 ? 1 : -1);
        };
        el.addEventListener('wheel', onWheel, {passive: false});
        return () => el.removeEventListener('wheel', onWheel);
    }, [turnPage]);

    // 触摸/鼠标横向拖拽切页：只有横向位移超过阈值且明显大于纵向位移才翻页
    const dragBegin = useCallback((x, y) => { dragStart.current = {x, y}; didDrag.current = false; }, []);
    const dragMove = useCallback((x, y) => {
        if (!dragStart.current) return;
        const dx = x - dragStart.current.x;
        const dy = y - dragStart.current.y;
        if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy) * 1.2) {
            if (!didDrag.current) turnPage(dx < 0 ? 1 : -1);
            didDrag.current = true;
        }
    }, [turnPage]);
    const dragEnd = useCallback(() => { dragStart.current = null; }, []);

    const go = (item) => {
        if (didDrag.current) return; // 拖拽结束紧随的 click 不触发跳转
        navigate(item.to);
        startClose();
    };

    // 只有关闭按钮和 Esc 能退出；点击空白（overlay）不关闭
    return (
        <div ref={overlayRef} className={`launchpad-overlay${closing ? ' closing' : ''}`}>
            <div className={`launchpad-panel cols-${prefs.columns}${prefs.displayMode === 'pure' ? ' mode-pure' : ''}`} onMouseDown={(e) => e.stopPropagation()}>
                <div className="launchpad-header">
                    <div className="launchpad-search">
                        <i className="bi bi-search"/>
                        <input
                            autoFocus
                            value={query}
                            onChange={(e) => setQuery(e.target.value)}
                            placeholder="搜索功能模块…"
                        />
                        {query && (
                            <button type="button" className="launchpad-search-clear" onClick={() => setQuery('')}>
                                <i className="bi bi-x-circle-fill"/>
                            </button>
                        )}
                    </div>
                    <div className="launchpad-settings-wrap" ref={settingsRef}>
                        <button
                            type="button"
                            className={`launchpad-settings-btn${settingsOpen ? ' open' : ''}`}
                            onClick={() => setSettingsOpen(v => !v)}
                            title="布局设置"
                        >
                            <i className="bi bi-gear"/>
                        </button>
                        {settingsOpen && (
                            <div className="launchpad-settings-panel" onMouseDown={(e) => e.stopPropagation()}>
                                <div className="launchpad-settings-title"><i className="bi bi-sliders"/> 布局设置</div>
                                <div className="launchpad-settings-group">
                                    <div className="launchpad-settings-label">展示模式</div>
                                    <div className="launchpad-settings-options">
                                        <button
                                            type="button"
                                            className={`lp-opt${prefs.displayMode === 'normal' ? ' active' : ''}`}
                                            onClick={() => updatePrefs({displayMode: 'normal'})}
                                        >普通模式</button>
                                        <button
                                            type="button"
                                            className={`lp-opt${prefs.displayMode === 'pure' ? ' active' : ''}`}
                                            onClick={() => updatePrefs({displayMode: 'pure'})}
                                        >纯净模式</button>
                                    </div>
                                    <div className="launchpad-settings-hint">纯净模式隐藏分类标题，所有模块平铺展示</div>
                                </div>
                                <div className="launchpad-settings-group">
                                    <div className="launchpad-settings-label">布局</div>
                                    <div className="launchpad-settings-options">
                                        {[4, 6, 8].map(c => (
                                            <button
                                                key={c}
                                                type="button"
                                                className={`lp-opt${prefs.columns === c ? ' active' : ''}`}
                                                onClick={() => updatePrefs({columns: c})}
                                            >4×{c}</button>
                                        ))}
                                    </div>
                                    <div className="launchpad-settings-hint">4 行 × N 列，模块较少时图标自动放大</div>
                                </div>
                            </div>
                        )}
                    </div>
                    <button type="button" className="launchpad-close" onClick={startClose} title="关闭 (Esc)">
                        <i className="bi bi-x-lg"/>
                    </button>
                </div>
                <div
                    className="launchpad-body"
                    ref={bodyRef}
                    onTouchStart={(e) => dragBegin(e.touches[0].clientX, e.touches[0].clientY)}
                    onTouchMove={(e) => dragMove(e.touches[0].clientX, e.touches[0].clientY)}
                    onTouchEnd={dragEnd}
                    onMouseDown={(e) => { if (e.button === 0) dragBegin(e.clientX, e.clientY); }}
                    onMouseMove={(e) => dragMove(e.clientX, e.clientY)}
                    onMouseUp={dragEnd}
                    onMouseLeave={dragEnd}
                >
                    {allItems.length === 0 && (
                        <div className="launchpad-empty">未找到匹配的功能模块</div>
                    )}
                    {allItems.length > 0 && (
                        <div className="launchpad-page">
                            <div key={safePage} className={`launchpad-grid${sparse ? ' sparse' : ''}`}>
                                {pageItems.map((item) => {
                                    const key = item.moduleKey || item.to;
                                    const isActive = key === activeKey;
                                    return (
                                        <button
                                            type="button"
                                            key={key}
                                            data-active={isActive ? 'true' : undefined}
                                            className={`launchpad-tile${isActive ? ' active' : ''}`}
                                            onClick={() => go(item)}
                                            title={item.label}
                                        >
                                            <span className="launchpad-tile-icon">
                                                {item.icon.startsWith('bi ')
                                                    ? <i className={`launchpad-tile-glyph ${item.icon}`}/>
                                                    : <span className="launchpad-tile-glyph">{item.icon}</span>}
                                            </span>
                                            <span className="launchpad-tile-label">{item.label}</span>
                                            {prefs.displayMode === 'normal' && item.categoryName && (
                                                <span className="launchpad-tile-cat">{item.categoryName}</span>
                                            )}
                                        </button>
                                    );
                                })}
                            </div>
                        </div>
                    )}
                </div>
                {pageCount > 1 && (
                    <div className="launchpad-pagination">
                        {Array.from({length: pageCount}, (_, i) => (
                            <button
                                type="button"
                                key={i}
                                className={`lp-dot${i === safePage ? ' active' : ''}`}
                                aria-label={`第 ${i + 1} 页`}
                                onClick={() => setPage(i)}
                            />
                        ))}
                    </div>
                )}
            </div>
        </div>
    );
}
