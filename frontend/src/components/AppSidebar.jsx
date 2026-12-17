import React, {useEffect, useMemo, useState, useCallback} from 'react';
import {NavLink, useLocation} from 'react-router-dom';
import {getCmdbApiBase, getBrandTitle, getNavigationbarStyle} from '../config';
import {getStoredAuthToken} from '../api';

export const NAV_ITEMS = [
    {to: '/', label: '首页', icon: 'bi bi-house-door', end: true, moduleKey: 'home'},
    {to: '/chat', label: '查询助手', icon: 'bi bi-robot', end: true, moduleKey: 'chat'},
    {to: '/dashboard', label: '工作看板', icon: 'bi bi-graph-up', end: true, moduleKey: 'dashboard'},
    {to: '/models', label: '模型配置', icon: 'bi bi-pencil-square', moduleKey: 'models'},
    {to: '/model-instances', label: '模型数据', icon: 'bi bi-card-list', moduleKey: 'model-instances'},
    {to: '/approval-history', label: '入库审批', icon: 'bi bi-clipboard-check', moduleKey: 'approval-history'},
    {to: '/idc', label: '机房管理', icon: 'bi bi-houses', moduleKey: 'idc'},
    {to: '/vc-management', label: 'VC管理', icon: 'bi bi-cloud-arrow-up', moduleKey: 'vc-management'},
    {to: '/asset-discovery', label: '资产发现', icon: 'bi bi-hourglass-split', moduleKey: 'asset-discovery'},
    {to: '/tool-orchestration', label: '工具编排', icon: 'bi bi-diagram-3', moduleKey: 'tool-orchestration'},
    {to: '/scripts', label: '工具库', icon: 'bi bi-terminal', moduleKey: 'scripts'},
    {to: '/tasks', label: '任务管理', icon: 'bi bi-alarm', end: true, moduleKey: 'tasks'},
    {to: '/hosts', label: '主机管理', icon: 'bi bi-laptop', moduleKey: 'hosts'},
    {to: '/passwords', label: '密码管理', icon: 'bi bi-key', moduleKey: 'passwords'},
    {to: '/inspection', label: '巡检中心', icon: 'bi bi-shield-check', moduleKey: 'inspection'},
    {to: '/platform-config/ai-graph', label: '模型视图', icon: 'bi bi-boxes', moduleKey: 'ai-graph'},
    {to: '/tasks/history', label: '任务历史', icon: 'bi bi-files', moduleKey: 'task-history'},
    {to: '/platform-config/data-validity', label: '时效管理', icon: 'bi bi-clock', moduleKey: 'data-validity'},
    {to: '/platform-config/api-docs', label: 'API文档', icon: 'bi bi-book', moduleKey: 'api-docs'},
    {to: '/platform-config/notification-config', label: '通知配置', icon: 'bi bi-bell', moduleKey: 'notification-config'},
    {to: '/platform-config/model-data-management', label: '数据管理', icon: 'bi bi-database', moduleKey: 'model-data-management'},
    {to: '/platform-config/instance-changes', label: '变更记录', icon: 'bi bi-clock-history', moduleKey: 'instance-changes'},
    {to: '/platform-config/alert-management', label: '端口监控', icon: 'bi bi-shield-exclamation', moduleKey: 'alert-management'},
    {to: '/platform-config/product-docs', label: '文档管理', icon: 'bi bi-file-text', moduleKey: 'product-docs'},
    {to: '/feedback', label: '意见反馈', icon: 'bi bi-chat-square-text', moduleKey: 'feedback'},
    {to: '/platform-config/internal-messages', label: '站内信', icon: 'bi bi-envelope-paper', moduleKey: 'internal-messages'},
    {to: '/surveillance', label: '监控管理', icon: 'bi bi-activity', moduleKey: 'surveillance'},
    {to: '/host-monitor', label: '设备监控', icon: 'bi bi-pc-display', moduleKey: 'host-monitor'},
    {to: '/agent-management', label: 'Agent管理', icon: 'bi bi-hdd-network', moduleKey: 'agent-management'},
    {to: '/probe-policy', label: '策略管理', icon: 'bi bi-list-check', moduleKey: 'probe-policy'},
    {to: '/web-probe', label: '网页拨测', icon: 'bi bi-globe', moduleKey: 'web-probe'},
    {to: '/metric-rules', label: '指标告警', icon: 'bi bi-speedometer', moduleKey: 'metric-rules'},
    {to: '/ops-workorder', label: '运维工单', icon: 'bi bi-clipboard2-check', moduleKey: 'ops-workorder'},
];

let cachedUserModulesKey = null;
let cachedUserModules = null;
let cachedModuleDefsKey = null;
let cachedModuleDefs = null;

export function useUserModules() {
    const token = getStoredAuthToken();
    const [userModules, setUserModules] = useState(() => token === cachedUserModulesKey ? cachedUserModules : null);
    useEffect(() => {
        if (token === null) return;
        if (cachedUserModules !== null && token === cachedUserModulesKey) {
            setUserModules(cachedUserModules);
            return;
        }
        const base = getCmdbApiBase();
        if (!base || !token) return;
        fetch(`${base}/api/module-management/user-modules`, {
            headers: {'Authorization': `Bearer ${token}`}
        })
            .then(async r => {
                return r.ok ? r.json() : null;
            })
            .then(data => {
                if (data && data.items) {
                    const keys = new Set(data.items.map(m => m.key));
                    cachedUserModulesKey = token;
                    cachedUserModules = keys;
                    setUserModules(keys);
                } else {
                    setUserModules(null);
                }
            })
            .catch(() => {
                setUserModules(null);
            });
    }, [token]);
    return userModules;
}

export function useModuleDefs() {
    const token = getStoredAuthToken();
    const [moduleDefs, setModuleDefs] = useState(() => token === cachedModuleDefsKey ? cachedModuleDefs : null);
    useEffect(() => {
        if (token === null) return;
        if (cachedModuleDefs !== null && token === cachedModuleDefsKey) {
            setModuleDefs(cachedModuleDefs);
            return;
        }
        const base = getCmdbApiBase();
        if (!base || !token) return;
        fetch(`${base}/api/module-management/modules`, {
            headers: {'Authorization': `Bearer ${token}`}
        })
            .then(r => r.ok ? r.json() : null)
            .then(data => {
                if (data && data.items) {
                    const map = {};
                    data.items.forEach(m => { map[m.key] = m; });
                    cachedModuleDefsKey = token;
                    cachedModuleDefs = map;
                    setModuleDefs(map);
                }
            })
            .catch(() => {});
    }, [token]);
    return moduleDefs;
}

let cachedNavCategoriesKey = null;
let cachedNavCategories = null;

export function useNavCategories() {
    const token = getStoredAuthToken();
    const [categories, setCategories] = useState(() => token === cachedNavCategoriesKey ? cachedNavCategories : null);
    useEffect(() => {
        if (token === null) return;
        if (cachedNavCategories !== null && token === cachedNavCategoriesKey) {
            setCategories(cachedNavCategories);
            return;
        }
        const base = getCmdbApiBase();
        if (!base || !token) return;
        fetch(`${base}/api/nav-categories`, {
            headers: {'Authorization': `Bearer ${token}`}
        })
            .then(r => r.ok ? r.json() : null)
            .then(data => {
                if (data && data.items) {
                    cachedNavCategoriesKey = token;
                    cachedNavCategories = data.items;
                    setCategories(data.items);
                } else {
                    setCategories(null);
                }
            })
            .catch(() => {
                setCategories(null);
            });
    }, [token]);
    return categories;
}

// 按用户模块权限/模块定义过滤出可见导航项（侧边栏与 Launchpad 共用）
export function filterNavItems(effectiveModules, moduleDefs) {
    let items = NAV_ITEMS;
    if (effectiveModules) {
        items = items.filter(item => effectiveModules.has(item.moduleKey));
    }
    if (moduleDefs) {
        items = items.map(item => {
            const dbDef = moduleDefs[item.moduleKey];
            if (dbDef && dbDef.name) {
                return {...item, label: dbDef.name, icon: dbDef.icon || item.icon, to: dbDef.path || item.to};
            }
            return item;
        });
    }
    return items;
}

// 按「导航管理」的分组拼装导航结构（侧边栏与 Launchpad 共用）
export function buildNavStructure(filteredItems, navCategories) {
    if (!filteredItems || !navCategories || navCategories.length === 0) return null;
    const itemMap = {};
    filteredItems.forEach(item => { itemMap[item.moduleKey] = item; });
    const usedKeys = new Set();
    const sortedCats = [...navCategories].sort((a, b) => a.sort_order - b.sort_order);
    const result = [];
    for (const cat of sortedCats) {
        const sortedItems = [...(cat.items || [])].sort((a, b) => a.sort_order - b.sort_order);
        const catNavItems = sortedItems
            .map(i => itemMap[i.module_key])
            .filter(Boolean);
        if (catNavItems.length > 0) {
            result.push({type: 'category', name: cat.name, icon: cat.icon || 'bi bi-folder', items: catNavItems});
            catNavItems.forEach(item => usedKeys.add(item.moduleKey));
        }
    }
    const uncategorized = filteredItems.filter(item => !usedKeys.has(item.moduleKey));
    if (uncategorized.length > 0) {
        result.push({type: 'uncategorized', items: uncategorized});
    }
    return result.length > 0 ? result : null;
}

export default function AppSidebar(
    {
        title,
        subtitle,
        brandIcon = '⚡',
        actions = null,
        footer = null,
        userModules = undefined,
    }) {
    const isCollapsed = () =>
        localStorage.getItem('sidebarCollapsed') === 'true' ||
        document.body.classList.contains('sidebar-collapsed');

    const [collapsed, setCollapsed] = useState(isCollapsed);
    // 窄屏（≤1200px）自动收起为纯图标模式；用户可在窄屏下手动临时展开
    const [isNarrow, setIsNarrow] = useState(() => window.matchMedia('(max-width: 1200px)').matches);
    const [narrowOverride, setNarrowOverride] = useState(false);
    const [collapsedCats, setCollapsedCats] = useState(() => {
        try { return new Set(JSON.parse(localStorage.getItem('sidebarCollapsedCats') || '[]')); }
        catch { return new Set(); }
    });
    const autoModules = useUserModules();
    // 侧边栏品牌名：唯一来源后端 LOGIN_PAGE 配置，未配置则整行不渲染（不再写死公司名）
    const brandName = getBrandTitle();
    const effectiveModules = userModules !== undefined ? userModules : autoModules;
    const navCategories = useNavCategories();
    const moduleDefs = useModuleDefs();

    const toggleCategory = useCallback((name) => {
        setCollapsedCats(prev => {
            const next = new Set(prev);
            if (next.has(name)) next.delete(name); else next.add(name);
            localStorage.setItem('sidebarCollapsedCats', JSON.stringify([...next]));
            return next;
        });
    }, []);

    const toggleSidebar = useCallback(() => {
        if (isNarrow) {
            // 窄屏下收起是强制生效的，点击按钮仅切换“临时展开”
            setNarrowOverride(prev => !prev);
            return;
        }
        setCollapsed(prev => {
            const next = !prev;
            localStorage.setItem('sidebarCollapsed', next);
            if (next) {
                document.body.classList.add('sidebar-collapsed');
            } else {
                document.body.classList.remove('sidebar-collapsed');
            }
            return next;
        });
    }, [isNarrow]);

    useEffect(() => {
        const mq = window.matchMedia('(max-width: 1200px)');
        const handler = (e) => {
            setIsNarrow(e.matches);
            if (e.matches) setNarrowOverride(false);
        };
        mq.addEventListener('change', handler);
        return () => mq.removeEventListener('change', handler);
    }, []);

    useEffect(() => {
        setCollapsed(isCollapsed());
        const observer = new MutationObserver(() => {
            setCollapsed(isCollapsed());
        });
        observer.observe(document.body, {attributes: true, attributeFilter: ['class']});
        return () => observer.disconnect();
    }, []);

    const filteredItems = useMemo(
        () => filterNavItems(effectiveModules, moduleDefs),
        [effectiveModules, moduleDefs],
    );

    const navStructure = useMemo(
        () => buildNavStructure(filteredItems, navCategories),
        [filteredItems, navCategories],
    );

    const handleNavClick = useCallback((e, item) => {
    }, []);

    const sidebarScrollRef = React.useRef(null);
    const sidebarScrollPos = React.useRef(0);
    const location = useLocation();

    React.useEffect(() => {
        const el = sidebarScrollRef.current;
        if (!el) return;
        const activeLink = el.querySelector('.app-nav-link.active');
        if (activeLink) {
            activeLink.scrollIntoView({block: 'center', behavior: 'instant'});
        } else {
            el.scrollTop = sidebarScrollPos.current;
        }
    }, [location.pathname]);

    const effectiveCollapsed = collapsed || (isNarrow && !narrowOverride);

    const sidebarClassName = useMemo(
        () => `app-sidebar ${effectiveCollapsed ? 'collapsed' : ''}`,
        [effectiveCollapsed],
    );

    // launchpad 模式下不渲染侧边栏，功能模块改由顶栏 Launchpad 图标启动；
    // .app-shell 为 flex 布局，侧边栏消失后内容区自动占满整行。
    // 注意：必须在所有 hooks 之后 return，避免两种样式下 hook 数量不一致
    if (getNavigationbarStyle() === 'launchpad') return null;

    const renderNavLink = (item) => (
        <NavLink
            key={item.moduleKey || item.to}
            to={item.to}
            end={item.end}
            onClick={(e) => handleNavClick(e, item)}
            className={({isActive}) => `app-nav-link ${isActive ? 'active' : ''}`}
            title={effectiveCollapsed ? item.label : undefined}
        >
            {item.icon.startsWith('bi ') ? <i className={`app-nav-icon ${item.icon}`}/> :
                <span className="app-nav-icon">{item.icon}</span>}
            <span className="app-nav-label">{item.label}</span>
        </NavLink>
    );

    const renderNavigation = () => {
        if (effectiveCollapsed) {
            const allItems = [];
            if (navStructure) {
                for (const section of navStructure) {
                    for (const item of section.items) {
                        allItems.push(item);
                    }
                }
            } else {
                allItems.push(...filteredItems);
            }
            return allItems.map(renderNavLink);
        }

        if (navStructure) {
            return navStructure.map((section, idx) => {
                if (section.type === 'category') {
                    const expanded = !collapsedCats.has(section.name);
                    return (
                        <div key={`cat-${idx}`} className="app-sidebar-section" style={{border: 'none', background: 'transparent', padding: 0, marginBottom: 4}}>
                            <div className="app-sidebar-section-title"
                                 onClick={() => toggleCategory(section.name)}
                                 style={{
                                     cursor: 'pointer',
                                     fontSize: 11,
                                     fontWeight: 700,
                                     letterSpacing: '0.08em',
                                     textTransform: 'uppercase',
                                     color: 'var(--text-3)',
                                     marginBottom: expanded ? 6 : 0,
                                     padding: '3px 12px',
                                     display: 'flex',
                                     alignItems: 'center',
                                     gap: 6,
                                     userSelect: 'none',
                                 }}>
                                <i className={`bi bi-chevron-${expanded ? 'down' : 'right'}`} style={{fontSize: 10}}/>
                                <i className={section.icon} style={{fontSize: 11}}/>
                                {section.name}
                            </div>
                            {expanded && section.items.map(item => (
                                <NavLink
                                    key={item.moduleKey || item.to}
                                    to={item.to}
                                    end={item.end}
                                    onClick={(e) => handleNavClick(e, item)}
                                    className={({isActive}) => `app-nav-link ${isActive ? 'active' : ''}`}
                                    title={effectiveCollapsed ? item.label : undefined}
                                    style={{paddingLeft: 20}}
                                >
                                    {item.icon.startsWith('bi ') ? <i className={`app-nav-icon ${item.icon}`}/> :
                                        <span className="app-nav-icon">{item.icon}</span>}
                                    <span className="app-nav-label">{item.label}</span>
                                </NavLink>
                            ))}
                        </div>
                    );
                }
                return (
                    <React.Fragment key={`uncat-${idx}`}>
                        {section.items.map(renderNavLink)}
                    </React.Fragment>
                );
            });
        }

        return filteredItems.map(renderNavLink);
    };

    return (
        <aside className={sidebarClassName}>
            <div className="app-sidebar-header">
                <div className="app-brand">
                    {brandIcon.startsWith('bi ') ? <i className={`app-brand-icon ${brandIcon}`}/> :
                        <span className="app-brand-icon">{brandIcon}</span>}
                    <div className="app-brand-text">
                        {brandName && <span className="app-brand-name">{brandName}</span>}
                        <strong className="app-brand-title">{title}</strong>
                        {subtitle && <span className="app-brand-subtitle">{subtitle}</span>}
                    </div>
                </div>
            </div>

            <div className="app-sidebar-top" ref={sidebarScrollRef}
                 onScroll={(e) => { sidebarScrollPos.current = e.target.scrollTop; }}>
                <nav className="app-sidebar-nav">
                    {renderNavigation()}
                </nav>
            </div>

            <div className="app-sidebar-footer">
                <button type="button" className="btn-icon app-topbar-btn app-sidebar-collapse-btn-bottom"
                        onClick={toggleSidebar}
                        title={effectiveCollapsed ? '展开导航栏' : '收起导航栏'}>
                    <i className={`${effectiveCollapsed ? 'bi bi-layout-sidebar-reverse' : 'bi bi-layout-sidebar'}`}
                       style={{color: 'var(--text)'}}/>
                </button>
            </div>

        </aside>
    );
}
