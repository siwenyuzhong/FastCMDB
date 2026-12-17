import React, {useState, useEffect, useMemo} from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {api, getStoredAuthToken} from '../api';
import {loadConfig, getCmdbApiBase} from '../config';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import {useToast} from '../components/Toast';

function authHeaders() {
    const token = getStoredAuthToken();
    return token ? {Authorization: `Bearer ${token}`} : {};
}

const EMPTY_FORM = {name: '', value: '', category: '', description: ''};

const CATEGORY_MAX_LENGTH = 32;
const CATEGORY_ACTIVE_COLOR = '#1e3a8a';

export default function PasswordManagement() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const toast = useToast();
    const [items, setItems] = useState([]);
    const [loading, setLoading] = useState(true);
    const [noPermission, setNoPermission] = useState(null);
    const [canCreate, setCanCreate] = useState(false);
    const [canUpdate, setCanUpdate] = useState(false);
    const [canDelete, setCanDelete] = useState(false);
    const [keyword, setKeyword] = useState('');
    const [activeCategory, setActiveCategory] = useState('');
    const [listPage, setListPage] = useState(1);
    const [listPageSize, setListPageSize] = useState(() => {
        const saved = parseInt(localStorage.getItem('passwordPageSize'), 10);
        return [10, 20, 50, 100].includes(saved) ? saved : 10;
    });
    const [modalOpen, setModalOpen] = useState(false);
    const [editing, setEditing] = useState(null);
    const [form, setForm] = useState(EMPTY_FORM);
    const [showValue, setShowValue] = useState(false);
    const [submitting, setSubmitting] = useState(false);

    const loadItems = () => {
        setLoading(true);
        api.listPasswordEntries()
            .then(data => setItems(Array.isArray(data?.items) ? data.items : []))
            .catch(err => toast.error?.('加载密码列表失败: ' + err.message))
            .finally(() => setLoading(false));
    };

    useEffect(() => {
        loadConfig().then(async () => {
            const base = getCmdbApiBase();
            const headers = authHeaders();
            const checks = ['read', 'create', 'update', 'delete'].map(action =>
                fetch(`${base}/api/check-permission?resource_type=password&resource_id=*&permission=password:${action}`, {headers})
                    .then(r => r.json())
                    .catch(() => ({allowed: false}))
            );
            try {
                const [read, create, update, del] = await Promise.all(checks);
                if (!read.allowed) {
                    setNoPermission(true);
                    return;
                }
                setNoPermission(false);
                setCanCreate(create.allowed);
                setCanUpdate(update.allowed);
                setCanDelete(del.allowed);
                loadItems();
            } catch {
                setNoPermission(true);
            }
        });
    }, []);

    const categories = useMemo(() => {
        const set = new Set();
        items.forEach(p => {
            const c = (p.category || '').trim();
            if (c) set.add(c);
        });
        return Array.from(set).sort((a, b) => a.localeCompare(b, 'zh-CN'));
    }, [items]);

    const categoryChips = useMemo(() => {
        const chips = [{key: '', label: '全部'}];
        categories.forEach(c => chips.push({key: c, label: c}));
        if (items.some(p => !(p.category || '').trim())) {
            chips.push({key: '__uncategorized__', label: '未分类'});
        }
        return chips;
    }, [categories, items]);

    const filtered = useMemo(() => {
        const kw = keyword.trim().toLowerCase();
        return items.filter(p => {
            if (activeCategory) {
                if (activeCategory === '__uncategorized__') {
                    if ((p.category || '').trim()) return false;
                } else if ((p.category || '').trim() !== activeCategory) {
                    return false;
                }
            }
            if (!kw) return true;
            return (p.name || '').toLowerCase().includes(kw) ||
                (p.description || '').toLowerCase().includes(kw) ||
                (p.category || '').toLowerCase().includes(kw);
        });
    }, [items, keyword, activeCategory]);

    const listTotalPages = Math.max(1, Math.ceil(filtered.length / listPageSize));
    const safeListPage = Math.min(listPage, listTotalPages);
    const pagedItems = filtered.slice((safeListPage - 1) * listPageSize, safeListPage * listPageSize);

    useEffect(() => {
        setListPage(1);
    }, [keyword, activeCategory, listPageSize]);

    const openCreate = () => {
        setEditing(null);
        setForm(EMPTY_FORM);
        setShowValue(false);
        setModalOpen(true);
    };

    const openEdit = (item) => {
        setEditing(item);
        setForm({
            name: item.name || '',
            value: '',
            category: item.category || '',
            description: item.description || '',
        });
        setShowValue(false);
        setModalOpen(true);
    };

    const closeModal = () => {
        setModalOpen(false);
        setEditing(null);
        setForm(EMPTY_FORM);
        setShowValue(false);
        setSubmitting(false);
    };

    const isCreate = editing === null;

    const handleSubmit = async () => {
        const name = form.name.trim();
        if (!name) {
            toast.error?.('请填写密码名称');
            return;
        }
        if (isCreate && !form.value) {
            toast.error?.('请填写密码内容');
            return;
        }
        if (Array.from(form.category.trim()).length > CATEGORY_MAX_LENGTH) {
            toast.error?.(`分类名称不能超过 ${CATEGORY_MAX_LENGTH} 个字符`);
            return;
        }
        setSubmitting(true);
        try {
            if (isCreate) {
                await api.createPasswordEntry({
                    name,
                    value: form.value,
                    category: form.category.trim(),
                    description: form.description,
                });
                toast.success?.('密码已加密保存');
            } else {
                const payload = {name, category: form.category.trim(), description: form.description};
                if (form.value) payload.value = form.value;
                await api.updatePasswordEntry(editing.id, payload);
                toast.success?.('密码已更新');
            }
            closeModal();
            loadItems();
        } catch (err) {
            toast.error?.(err.message || '保存失败');
        } finally {
            setSubmitting(false);
        }
    };

    const handleDelete = async (item) => {
        if (!confirm(`确定删除密码「${item.name}」？绑定了该密码的工具将无法获取到密码。`)) return;
        try {
            await api.deletePasswordEntry(item.id);
            toast.success?.('已删除');
            loadItems();
        } catch (err) {
            toast.error?.(err.message || '删除失败');
        }
    };

    const generateValue = () => {
        const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%^&*';
        const arr = new Uint32Array(20);
        (window.crypto || window.msCrypto).getRandomValues(arr);
        const pwd = Array.from(arr, n => chars[n % chars.length]).join('');
        setForm(prev => ({...prev, value: pwd}));
        setShowValue(true);
    };

    const sidebarProps = {
        title: '密码管理',
        subtitle: '集中存储加密密码，供工具入参安全引用',
        brandIcon: 'bi bi-key',
        theme,
        onToggleTheme: toggleTheme,
        username: user?.username,
        onLogout: () => {
            logout();
            navigate('/login');
        },
    };

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar {...sidebarProps}/>
                <div className="app-content wrap-flat idc-page-wrap">
                    <div className="loading-container">
                        <div className="loading-spinner"/>
                        <p>加载中...</p>
                    </div>
                </div>
            </div>
        );
    }
    if (noPermission) {
        return (
            <NoPermissionPage
                {...sidebarProps}
                message="您没有访问密码管理的权限，请联系管理员"
                returnPath="/"
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar {...sidebarProps}/>
            <div className="app-content wrap-flat idc-page-wrap">
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    flex: 1,
                    minHeight: 0,
                    overflow: 'hidden',
                    display: 'flex',
                    flexDirection: 'column',
                }}>
                    <div className="idc-page">
                        <div className="idc-header">
                            <div className="idc-header-left">
                                <h1>密码管理</h1>
                            </div>
                            <div className="idc-header-right">
                                <input
                                    type="text"
                                    value={keyword}
                                    onChange={e => setKeyword(e.target.value)}
                                    placeholder="搜索密码名称 / 描述"
                                    style={{
                                        width: 220,
                                        padding: '7px 12px',
                                        borderRadius: 8,
                                        border: '1px solid var(--border-2)',
                                        background: 'var(--surface)',
                                        color: 'var(--text)',
                                        fontSize: 13,
                                    }}
                                />
                                <button className="idc-btn idc-btn-primary" onClick={openCreate}
                                        disabled={!canCreate} style={{opacity: canCreate ? 1 : 0.5}}>
                                    <i className="bi bi-plus-lg"/> 新建密码
                                </button>
                            </div>
                        </div>

                        {(categories.length > 0 || items.some(p => !(p.category || '').trim())) && (
                            <div style={{
                                display: 'flex',
                                alignItems: 'center',
                                gap: 20,
                                flexWrap: 'wrap',
                                padding: '0 16px',
                                marginTop: 4,
                                borderBottom: '1px solid var(--border-2)',
                            }}>
                                {categoryChips.map(chip => {
                                    const active = activeCategory === chip.key;
                                    return (
                                        <button key={chip.key || 'all'} type="button"
                                                onClick={() => setActiveCategory(chip.key)}
                                                style={{
                                                    cursor: 'pointer',
                                                    padding: '6px 2px',
                                                    marginBottom: -1,
                                                    background: 'transparent',
                                                    border: 'none',
                                                    borderBottom: `2px solid ${active ? CATEGORY_ACTIVE_COLOR : 'transparent'}`,
                                                    fontSize: 13,
                                                    lineHeight: 1.4,
                                                    color: 'var(--text-2)',
                                                    fontWeight: active ? 600 : 400,
                                                }}>
                                            {chip.label}
                                        </button>
                                    );
                                })}
                            </div>
                        )}

                        <div style={{
                            marginTop: 4,
                            flex: 1,
                            minHeight: 0,
                            display: 'flex',
                            flexDirection: 'column',
                            maxHeight: 'calc(100vh - 120px)',
                            padding: 16,
                        }}>
                            {loading ? (
                                <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                    <i className="bi bi-arrow-repeat spin"/> 加载中...
                                </div>
                            ) : filtered.length === 0 ? (
                                <div className="empty-state">
                                    <div className="empty-icon"><i className="bi bi-shield-lock"/></div>
                                    <h3>{items.length === 0 ? '暂无密码' : '没有匹配的密码'}</h3>
                                    <p>{items.length === 0 ? '点击右上角「新建密码」录入第一条密码' : '换个关键词或分类试试'}</p>
                                </div>
                            ) : (
                                <>
                                    <div style={{
                                        flex: 1,
                                        minHeight: 0,
                                        overflowY: 'auto',
                                        display: 'flex',
                                        flexDirection: 'column',
                                        gap: 10,
                                    }}>
                                        {pagedItems.map(item => (
                                        <div key={item.id} style={{
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 10,
                                            padding: '14px 16px',
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 16,
                                            flexWrap: 'wrap',
                                        }}>
                                            <div style={{
                                                width: 38,
                                                height: 38,
                                                background: 'rgba(239,68,68,0.1)',
                                                borderRadius: 10,
                                                color: '#ef4444',
                                                display: 'flex',
                                                alignItems: 'center',
                                                justifyContent: 'center',
                                                fontSize: 18,
                                                flexShrink: 0,
                                            }}>
                                                <i className="bi bi-key-fill"/>
                                            </div>
                                            <div style={{flex: 1, minWidth: 180}}>
                                                <div style={{
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 8,
                                                    flexWrap: 'wrap',
                                                }}>
                                                    <span style={{fontWeight: 600, fontSize: 15, color: 'var(--text)'}}>
                                                        {item.name}
                                                    </span>
                                                    {item.category && (
                                                        <span style={{
                                                            fontSize: 11,
                                                            padding: '1px 8px',
                                                            borderRadius: 999,
                                                            border: '1px solid var(--border-2)',
                                                            color: 'var(--text-2)',
                                                            background: 'var(--surface-2)',
                                                        }}>
                                                            {item.category}
                                                        </span>
                                                    )}
                                                </div>
                                                <div style={{fontSize: 12, color: 'var(--text-3)', marginTop: 2}}>
                                                    {item.description || '无描述'}
                                                </div>
                                            </div>
                                            <div style={{
                                                fontSize: 13,
                                                color: 'var(--text-2)',
                                                fontFamily: 'monospace',
                                                letterSpacing: 1,
                                                display: 'flex',
                                                alignItems: 'center',
                                                gap: 6,
                                            }} title="密码已加密存储，不可查看明文">
                                                <i className="bi bi-lock-fill" style={{color: '#22c55e'}}/>
                                                {item.value_masked || '••••••••'}
                                            </div>
                                            <div style={{fontSize: 12, color: 'var(--text-3)', whiteSpace: 'nowrap'}}>
                                                <div><i className="bi bi-person"/> {item.created_by}</div>
                                                <div><i className="bi bi-clock"/> {item.updated_at || item.created_at}</div>
                                            </div>
                                            <div style={{display: 'flex', gap: 8}}>
                                                <button className="idc-btn" onClick={() => openEdit(item)}
                                                        disabled={!canUpdate} style={{opacity: canUpdate ? 1 : 0.5}}>
                                                    <i className="bi bi-pencil"/> 编辑
                                                </button>
                                                <button className="idc-btn" onClick={() => handleDelete(item)}
                                                        disabled={!canDelete}
                                                        style={{opacity: canDelete ? 1 : 0.5, color: '#ef4444'}}>
                                                    <i className="bi bi-trash3"/> 删除
                                                </button>
                                            </div>
                                        </div>
                                    ))}
                                    </div>
                                    <div className="pagination" style={{marginTop: 8, padding: '8px 0 0'}}>
                                        <span className="pagination-info">第 {safeListPage}/{listTotalPages} 页，共 {filtered.length} 条</span>
                                        <select className="pagination-size-select" value={listPageSize}
                                                onChange={e => {
                                                    const size = Number(e.target.value);
                                                    setListPageSize(size);
                                                    setListPage(1);
                                                    localStorage.setItem('passwordPageSize', String(size));
                                                }}>
                                            <option value="10">10 条</option>
                                            <option value="20">20 条</option>
                                            <option value="50">50 条</option>
                                            <option value="100">100 条</option>
                                        </select>
                                        <div>
                                            <button className="btn-sm" disabled={safeListPage <= 1}
                                                    onClick={() => setListPage(p => Math.max(1, p - 1))}>上一页
                                            </button>
                                            <button className="btn-sm" style={{marginLeft: 8}}
                                                    disabled={safeListPage >= listTotalPages}
                                                    onClick={() => setListPage(p => Math.min(listTotalPages, p + 1))}>下一页
                                            </button>
                                        </div>
                                    </div>
                                </>
                            )}
                        </div>
                    </div>
                </div>
            </div>

            {modalOpen && (
                <div className="idc-modal-overlay" onClick={closeModal} style={{zIndex: 2000}}>
                    <div className="idc-modal" onClick={e => e.stopPropagation()} style={{maxWidth: 520}}>
                        <div className="idc-modal-header">
                            <h3><i className="bi bi-shield-lock"/> {isCreate ? '新建密码' : `编辑密码「${editing.name}」`}</h3>
                            <button className="idc-btn idc-btn-ghost" onClick={closeModal}><i className="bi bi-x-lg"/></button>
                        </div>
                        <div className="idc-modal-body">
                            <div className="idc-form-group">
                                <label>密码名称（Key）<span style={{color: '#ef4444'}}> *</span></label>
                                <input type="text" value={form.name}
                                       onChange={e => setForm(prev => ({...prev, name: e.target.value}))}
                                       placeholder="例如：生产数据库密码"/>
                            </div>
                            <div className="idc-form-group">
                                <label>密码内容（Value）{isCreate && <span style={{color: '#ef4444'}}> *</span>}</label>
                                <div style={{display: 'flex', gap: 8}}>
                                    <div style={{position: 'relative', flex: 1}}>
                                        <input type={showValue ? 'text' : 'password'} value={form.value}
                                               onChange={e => setForm(prev => ({...prev, value: e.target.value}))}
                                               placeholder={isCreate ? '输入需要加密保存的密码' : '留空则不修改原密码'}
                                               style={{width: '100%', paddingRight: 38, boxSizing: 'border-box'}}/>
                                        <button type="button" onClick={() => setShowValue(v => !v)}
                                                title={showValue ? '隐藏' : '显示'}
                                                style={{
                                                    position: 'absolute', right: 8, top: '50%', transform: 'translateY(-50%)',
                                                    border: 'none', background: 'transparent', cursor: 'pointer', color: 'var(--text-3)',
                                                }}>
                                            <i className={`bi ${showValue ? 'bi-eye-slash' : 'bi-eye'}`}/>
                                        </button>
                                    </div>
                                    <button type="button" className="idc-btn" onClick={generateValue} title="生成随机密码">
                                        <i className="bi bi-shuffle"/> 随机
                                    </button>
                                </div>
                                <div style={{fontSize: 12, color: 'var(--text-3)', marginTop: 6, lineHeight: 1.5}}>
                                    <i className="bi bi-info-circle"/> 密码使用 AES-256-GCM 加密存储，保存后页面不再展示原文；工具入参绑定后由服务端在执行时解密注入。
                                </div>
                            </div>
                            <div className="idc-form-group">
                                <label>分类</label>
                                <input type="text" value={form.category} list="password-category-options"
                                       maxLength={CATEGORY_MAX_LENGTH}
                                       onChange={e => setForm(prev => ({...prev, category: e.target.value}))}
                                       placeholder={`可选，最多 ${CATEGORY_MAX_LENGTH} 个字，例如：数据库 / 应用系统`}/>
                                <datalist id="password-category-options">
                                    {categories.map(c => <option key={c} value={c}/>)}
                                </datalist>
                            </div>
                            <div className="idc-form-group">
                                <label>描述</label>
                                <input type="text" value={form.description}
                                       onChange={e => setForm(prev => ({...prev, description: e.target.value}))}
                                       placeholder="可选，便于识别用途"/>
                            </div>
                        </div>
                        <div className="idc-modal-footer">
                            <button className="idc-btn" onClick={closeModal}>取消</button>
                            <button className="idc-btn idc-btn-primary" onClick={handleSubmit}
                                    disabled={submitting || !form.name.trim() || (isCreate && !form.value)}>
                                {submitting ? '保存中...' : '保存'}
                            </button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
