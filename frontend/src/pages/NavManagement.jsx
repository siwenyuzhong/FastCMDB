import React, {useState, useEffect, useCallback, useMemo} from 'react';
import {Navigate, useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';

export default function NavManagement() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const [cmdbBase, setCmdbBase] = useState('');
    const [categories, setCategories] = useState([]);
    const [modules, setModules] = useState([]);
    const [loading, setLoading] = useState(true);
    const [showModal, setShowModal] = useState(false);
    const [editingCat, setEditingCat] = useState(null);
    const [formData, setFormData] = useState({name: '', icon: 'bi bi-folder', sort_order: 0, module_keys: []});
    const [noPermission, setNoPermission] = useState(null);
    const [canCreate, setCanCreate] = useState(false);
    const [canEdit, setCanEdit] = useState(false);
    const [canDelete, setCanDelete] = useState(false);

    useEffect(() => {
        setCmdbBase(getCmdbApiBase());
    }, []);

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {'Authorization': `Bearer ${t}`} : {};
    };

    const fetchCategories = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/nav-categories`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                setCategories(data.items || []);
            }
        } catch (err) {
            console.error('fetch nav categories:', err);
        }
    }, [cmdbBase]);

    const fetchModules = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/modules`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                setModules(data.items || []);
            }
        } catch (err) {
            console.error('fetch modules:', err);
        }
    }, [cmdbBase]);

    useEffect(() => {
        if (cmdbBase) {
            setLoading(true);
            Promise.all([fetchCategories(), fetchModules()]).finally(() => setLoading(false));

            const cmdbBase = getCmdbApiBase();
            const token = getStoredAuthToken();
            const headers = token ? {Authorization: `Bearer ${token}`} : {};
            (async () => {
                try {
                    const [createRes, updateRes, deleteRes] = await Promise.all([
                        fetch(`${cmdbBase}/api/check-permission?resource_type=nav-management&resource_id=*&permission=nav-management:create`, {headers}),
                        fetch(`${cmdbBase}/api/check-permission?resource_type=nav-management&resource_id=*&permission=nav-management:update`, {headers}),
                        fetch(`${cmdbBase}/api/check-permission?resource_type=nav-management&resource_id=*&permission=nav-management:delete`, {headers}),
                    ]);
                    for (const r of [createRes, updateRes, deleteRes]) {
                    }
                    const [create, update, del] = await Promise.all([
                        createRes.json(), updateRes.json(), deleteRes.json()
                    ]);
                    const hasAny = create.allowed || update.allowed || del.allowed;
                    setNoPermission(!hasAny);
                    setCanCreate(create.allowed);
                    setCanEdit(update.allowed);
                    setCanDelete(del.allowed);
                } catch { setNoPermission(true); }
            })();
        }
    }, [cmdbBase, fetchCategories, fetchModules]);

    const openCreate = () => {
        setEditingCat(null);
        const nextSort = Math.max(...categories.map(c => c.sort_order), -1) + 1;
        setFormData({name: '', icon: 'bi bi-folder', sort_order: nextSort, module_keys: []});
        setShowModal(true);
    };

    const openEdit = (cat) => {
        setEditingCat(cat);
        setFormData({
            name: cat.name,
            icon: cat.icon || 'bi bi-folder',
            sort_order: cat.sort_order || 0,
            module_keys: (cat.items || []).map(i => i.module_key),
        });
        setShowModal(true);
    };

    const saveCategory = async () => {
        if (!formData.name.trim()) return;
        try {
            const body = {
                name: formData.name.trim(),
                icon: formData.icon || 'bi bi-folder',
                sort_order: formData.sort_order || 0,
                module_keys: formData.module_keys,
            };
            let resp;
            if (editingCat) {
                resp = await fetch(`${cmdbBase}/api/nav-categories/${editingCat.id}`, {
                    method: 'PUT',
                    headers: {'Content-Type': 'application/json', ...authHeaders()},
                    body: JSON.stringify(body),
                });
            } else {
                resp = await fetch(`${cmdbBase}/api/nav-categories`, {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json', ...authHeaders()},
                    body: JSON.stringify(body),
                });
            }
            if (!resp.ok) {
                const data = await resp.json().catch(() => ({}));
                alert(data.error || '保存失败');
                return;
            }
            setShowModal(false);
            fetchCategories();
        } catch (err) {
            console.error('save category:', err);
            alert('保存失败: ' + err.message);
        }
    };

    const deleteCategory = async (id) => {
        if (!confirm('确定要删除此导航栏分类吗？')) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/nav-categories/${id}`, {
                method: 'DELETE',
                headers: authHeaders(),
            });
            if (!resp.ok) {
                const data = await resp.json().catch(() => ({}));
                alert(data.error || '删除失败');
                return;
            }
            fetchCategories();
        } catch (err) {
            console.error('delete category:', err);
            alert('删除失败: ' + err.message);
        }
    };

    const toggleModuleKey = (key) => {
        setFormData(prev => ({
            ...prev,
            module_keys: prev.module_keys.includes(key)
                ? prev.module_keys.filter(k => k !== key)
                : [...prev.module_keys, key],
        }));
    };

    const allAssignedKeys = useMemo(() =>
        new Set(categories.flatMap(c => (c.items || []).map(i => i.module_key))),
    [categories]);
    const availableModules = useMemo(() => {
        const otherKeys = editingCat
            ? new Set([...allAssignedKeys].filter(k => !formData.module_keys.includes(k)))
            : allAssignedKeys;
        return modules.filter(m => m.enabled && !otherKeys.has(m.key));
    }, [modules, allAssignedKeys, editingCat, formData.module_keys]);
    const selectedModules = availableModules.filter(m => formData.module_keys.includes(m.key));
    const sortedCategories = useMemo(() =>
        [...categories].sort((a, b) => a.sort_order - b.sort_order),
    [categories]);

    const handleLogout = async () => {
        await logout();
    };

    if (!user) return <Navigate to="/login" replace/>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="导航栏管理"
                    subtitle="自定义导航栏分类"
                    brandIcon="bi bi-list-ul"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat">
                    <div className="loading-container">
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
                title="导航栏管理"
                subtitle="自定义导航栏分类"
                brandIcon="bi bi-list-ul"
                message="您没有管理导航栏的权限，请联系管理员"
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
                title="导航栏管理"
                subtitle="自定义导航栏分类"
                brandIcon="bi bi-list-ul"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content wrap-flat">
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    overflow: 'hidden',
                    display: 'flex',
                    flexDirection: 'column',
                    // 外层 .app-content 是 flex 列，这里必须 flex:1 才能撑满剩余高度，
                    // 否则分类为空时白色卡片只有一屏内容那么高，下方露出页面底色
                    flex: 1,
                    minHeight: 0,
                }}>
                    <div style={{
                        flexShrink: 0,
                        display: 'flex',
                        alignItems: 'center',
                        padding: '10px 20px',
                        gap: 16,
                        borderBottom: '1px solid var(--border-2)'
                    }}>
                        <h2 style={{margin: 0, fontSize: 15, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8}}>
                            <i className="bi bi-list-ul"/> 导航栏管理
                        </h2>
                        <div style={{flex: 1}}/>
                        {canCreate && (
                            <button className="idc-btn idc-btn-primary" onClick={openCreate}>
                                <i className="bi bi-plus-circle"/> 新建分类
                            </button>
                        )}
                    </div>

                    {loading ? (
                        <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                            <i className="bi bi-arrow-repeat spin"/> 加载中...
                        </div>
                    ) : (
                        <div style={{padding: 20, overflowY: 'auto', flex: 1, minHeight: 0}}>
                            <p style={{fontSize: 13, color: 'var(--text-3)', marginBottom: 16}}>
                                创建导航栏分类并将模块分配到分类中，分配后左侧导航栏将按分类展示模块。
                            </p>
                            {sortedCategories.length === 0 ? (
                                <div className="empty-state">
                                    <div className="empty-icon"><i className="bi bi-list-ul"/></div>
                                    <p>暂无导航栏分类</p>
                                    {canCreate && (
                                        <button className="idc-btn idc-btn-primary" style={{marginTop: 12}} onClick={openCreate}>
                                            <i className="bi bi-plus-circle"/> 新建第一个分类
                                        </button>
                                    )}
                                </div>
                            ) : (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 12}}>
                                    {sortedCategories.map(cat => {
                                        const catModules = (cat.items || []).map(item => {
                                            const mod = modules.find(m => m.key === item.module_key);
                                            return {item, mod};
                                        }).filter(x => x.mod);
                                        return (
                                            <div key={cat.id} style={{
                                                background: 'var(--surface-2)',
                                                borderRadius: 8,
                                                border: '1px solid var(--border-2)',
                                                padding: 16,
                                            }}>
                                                <div style={{
                                                    display: 'flex',
                                                    alignItems: 'flex-start',
                                                    justifyContent: 'space-between'
                                                }}>
                                                    <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                        <i className={cat.icon || 'bi bi-folder'} style={{fontSize: 18}}/>
                                                        <div>
                                                            <div style={{fontSize: 15, fontWeight: 600}}>
                                                                {cat.name}
                                                            </div>
                                                            <div style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                                排序: {cat.sort_order || 0} · 模块数: {catModules.length}
                                                            </div>
                                                        </div>
                                                    </div>
                                                    <div style={{display: 'flex', gap: 6}}>
                                                        {canEdit && (
                                                            <button className="idc-btn"
                                                                    style={{padding: '4px 10px', fontSize: 12}}
                                                                    onClick={() => openEdit(cat)}>
                                                                <i className="bi bi-pencil"/>
                                                            </button>
                                                        )}
                                                        {canDelete && (
                                                            <button className="idc-btn"
                                                                    style={{padding: '4px 10px', fontSize: 12, color: '#ef4444'}}
                                                                    onClick={() => deleteCategory(cat.id)}>
                                                                <i className="bi bi-trash"/>
                                                            </button>
                                                        )}
                                                    </div>
                                                </div>
                                                <div style={{display: 'flex', flexWrap: 'wrap', gap: 6, marginTop: 10}}>
                                                    {catModules.length === 0 ? (
                                                        <span style={{fontSize: 12, color: 'var(--text-3)'}}>未分配模块</span>
                                                    ) : catModules.map(({item, mod}) => (
                                                        <span key={item.id} style={{
                                                            display: 'inline-flex',
                                                            alignItems: 'center',
                                                            gap: 4,
                                                            padding: '2px 8px',
                                                            fontSize: 12,
                                                            background: 'transparent',
                                                            borderRadius: 4,
                                                            color: 'var(--text-2)',
                                                            border: '1px solid var(--border-2)',
                                                        }}>
                                                            <i className={mod.icon} style={{fontSize: 11}}/>
                                                            {mod.name}
                                                        </span>
                                                    ))}
                                                </div>
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                        </div>
                    )}
                </div>
            </div>

            {showModal && (
                <div className="modal-overlay" onClick={e => e.stopPropagation()}>
                    <div className="modal-box" style={{maxWidth: 640, width: '90%'}} onClick={e => e.stopPropagation()}>
                        <div className="modal-accent"/>
                        <div className="modal-header">
                            <div className="modal-title-group">
                                <span className="modal-icon"><i className="bi bi-list-ul"/></span>
                                <h3 className="modal-title">{editingCat ? '编辑导航栏分类' : '新建导航栏分类'}</h3>
                            </div>
                            <button className="modal-close" onClick={() => setShowModal(false)}>&times;</button>
                        </div>
                        <div className="modal-body" style={{padding: 20, overflow: 'hidden', display: 'flex', flexDirection: 'column', flex: 1}}>
                            <div style={{flexShrink: 0, display: 'flex', gap: 12, marginBottom: 16}}>
                                <div style={{flex: 1}}>
                                    <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>分类名称</label>
                                    <input value={formData.name}
                                           onChange={e => setFormData(p => ({...p, name: e.target.value}))}
                                           placeholder="输入分类名称"
                                           style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface-2)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box'}}/>
                                </div>
                                <div style={{width: 120}}>
                                    <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>图标</label>
                                    <input value={formData.icon}
                                           onChange={e => setFormData(p => ({...p, icon: e.target.value}))}
                                           placeholder="bi bi-folder"
                                           style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface-2)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box'}}/>
                                </div>
                                <div style={{width: 80}}>
                                    <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>排序</label>
                                    <input type="number" value={formData.sort_order}
                                           onChange={e => setFormData(p => ({...p, sort_order: parseInt(e.target.value) || 0}))}
                                           style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface-2)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box'}}/>
                                </div>
                            </div>

                            <div style={{flex: 1, display: 'flex', flexDirection: 'column', minHeight: 0}}>
                                <div style={{flexShrink: 0, display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 6}}>
                                    <label style={{fontSize: 13, fontWeight: 500}}>
                                        选择模块 <span style={{fontWeight: 400, color: 'var(--text-3)'}}>（勾选的模块将在此分类下显示）</span>
                                    </label>
                                    {selectedModules.length > 0 && (
                                        <span style={{fontSize: 12, color: 'var(--accent)'}}>
                                            已选 {selectedModules.length} 个
                                        </span>
                                    )}
                                </div>
                                <div style={{
                                    flex: 1,
                                    overflowY: 'auto',
                                    border: '1px solid var(--border-2)',
                                    borderRadius: 6,
                                    padding: 8,
                                    minHeight: 0
                                }}>
                                    {availableModules.length === 0 ? (
                                        <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)', fontSize: 13}}>
                                            暂无可用模块
                                        </div>
                                    ) : availableModules.map(m => (
                                        <label key={m.key} style={{
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 8,
                                            padding: '6px 8px',
                                            borderRadius: 4,
                                            cursor: 'pointer',
                                            background: formData.module_keys.includes(m.key) ? 'var(--accent-bg)' : 'transparent',
                                        }}>
                                            <input type="checkbox" checked={formData.module_keys.includes(m.key)}
                                                   onChange={() => toggleModuleKey(m.key)}/>
                                            <i className={m.icon} style={{fontSize: 14, width: 18}}/>
                                            <span style={{fontSize: 13}}>{m.name}</span>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                {m.path || m.key}
                                            </span>
                                        </label>
                                    ))}
                                </div>
                            </div>
                        </div>
                        <div className="modal-footer">
                            <button className="idc-btn" onClick={() => setShowModal(false)}>取消</button>
                            <button className="idc-btn" onClick={saveCategory}
                                    disabled={!formData.name.trim()}>
                                {editingCat ? '保存' : '创建'}
                            </button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
