import React, {useState, useEffect, useCallback, useMemo} from 'react';
import {Navigate, useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import {useToast} from '../components/Toast';

// 管理员默认访问项的强制勾选项：即使收敛了管理员可见范围，也必须保留"模块管理"，
// 避免管理员保存后无法回到本页再添加其他模块而把自己锁在外面（与后端 adminForcedModuleKeys 对应）。
const ADMIN_LOCKED_MODULE_KEYS = ['module-management'];

export default function ModuleManagement() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const toast = useToast();
    const [cmdbBase, setCmdbBase] = useState('');
    const [tab, setTab] = useState(() => localStorage.getItem('moduleMgmtTab') || 'modules');
    const [modules, setModules] = useState([]);
    const [groups, setGroups] = useState([]);
    const [allUsers, setAllUsers] = useState([]);
    const [loading, setLoading] = useState(true);
    const [editingGroup, setEditingGroup] = useState(null);
    const [showGroupModal, setShowGroupModal] = useState(false);
    const [groupForm, setGroupForm] = useState({name: '', description: '', module_keys: []});
    const [showUserModal, setShowUserModal] = useState(false);
    const [userGroupId, setUserGroupId] = useState(null);
    const [groupUsers, setGroupUsers] = useState([]);
    const [groupUserGroups, setGroupUserGroups] = useState([]);
    const [userGroups, setUserGroups] = useState([]);
    const [showUserGroupModal, setShowUserGroupModal] = useState(false);
    const [ugForm, setUgForm] = useState({name: '', description: '', member_ids: []});
    const [editingUg, setEditingUg] = useState(null);
    const [showUgMemberModal, setShowUgMemberModal] = useState(false);
    const [currentUgId, setCurrentUgId] = useState(null);
    const [ugMembers, setUgMembers] = useState([]);
    const [selectedNewUsers, setSelectedNewUsers] = useState([]);
    const [showAllUserGroups, setShowAllUserGroups] = useState(false);
    const [noPermission, setNoPermission] = useState(null);
    const [canToggle, setCanToggle] = useState(false);
    const [canCreateGroup, setCanCreateGroup] = useState(false);
    const [canManageUsers, setCanManageUsers] = useState(false);
    const [canManageUserGroups, setCanManageUserGroups] = useState(false);
    const [canEditGroup, setCanEditGroup] = useState(false);
    const [canDeleteGroup, setCanDeleteGroup] = useState(false);
    const [canManageDefault, setCanManageDefault] = useState(false);
    const [defaultAccessKeys, setDefaultAccessKeys] = useState([]);
    const [defaultDraft, setDefaultDraft] = useState([]);
    const [defaultConfigured, setDefaultConfigured] = useState(false);
    const [savingDefault, setSavingDefault] = useState(false);
    const [canManageAdminDefault, setCanManageAdminDefault] = useState(false);
    const [adminAccessKeys, setAdminAccessKeys] = useState([]);
    const [adminDraft, setAdminDraft] = useState([]);
    const [adminConfigured, setAdminConfigured] = useState(false);
    const [savingAdminDefault, setSavingAdminDefault] = useState(false);
    const [editingModule, setEditingModule] = useState(null);
    const [editingModuleName, setEditingModuleName] = useState('');
    const [moduleSearchText, setModuleSearchText] = useState('');
    const [defaultSearchText, setDefaultSearchText] = useState('');
    const [adminSearchText, setAdminSearchText] = useState('');

    useEffect(() => {
        setCmdbBase(getCmdbApiBase());
    }, []);

    useEffect(() => {
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        (async () => {
            try {
                const [toggleRes, createGrpRes, usersRes, ugroupsRes, editRes, delRes, defRes, adminDefRes] = await Promise.all([
                    fetch(`${cmdbBase}/api/check-permission?resource_type=module-management&resource_id=*&permission=module-management:toggle`, {headers}),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=module-management&resource_id=*&permission=module-management:create-group`, {headers}),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=module-management&resource_id=*&permission=module-management:manage-users`, {headers}),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=module-management&resource_id=*&permission=module-management:manage-user-groups`, {headers}),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=module-management&resource_id=*&permission=module-management:edit-group`, {headers}),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=module-management&resource_id=*&permission=module-management:delete-group`, {headers}),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=module-management&resource_id=*&permission=module-management:default-access`, {headers}),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=module-management&resource_id=*&permission=module-management:admin-default-access`, {headers}),
                ]);
                for (const r of [toggleRes, createGrpRes, usersRes, ugroupsRes, editRes, delRes, defRes, adminDefRes]) {
                }
                const [toggle, createGrp, users, ugroups, edit, del, def, adminDef] = await Promise.all([
                    toggleRes.json(), createGrpRes.json(), usersRes.json(), ugroupsRes.json(), editRes.json(), delRes.json(), defRes.json(), adminDefRes.json()
                ]);
                const hasAny = toggle.allowed || createGrp.allowed || users.allowed || ugroups.allowed || edit.allowed || del.allowed || def.allowed || adminDef.allowed;
                if (!hasAny) {
                    setNoPermission(true);
                    return;
                }
                setNoPermission(false);
                setCanToggle(toggle.allowed);
                setCanCreateGroup(createGrp.allowed);
                setCanManageUsers(users.allowed);
                setCanManageUserGroups(ugroups.allowed);
                setCanEditGroup(edit.allowed);
                setCanDeleteGroup(del.allowed);
                setCanManageDefault(def.allowed);
                setCanManageAdminDefault(adminDef.allowed);
            } catch { setNoPermission(true); }
        })();
    }, []);

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {'Authorization': `Bearer ${t}`} : {};
    };

    const fetchModules = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/modules`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                const items = (data.items || []).filter(m => m.key !== 'notification');
                setModules(items);
            }
        } catch (err) {
            console.error('fetch modules:', err);
            alert('加载模块失败: ' + err.message);
        }
    }, [cmdbBase]);

    const fetchGroups = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/groups`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                setGroups(data.items || []);
            }
        } catch (err) {
            console.error('fetch groups:', err);
            alert('加载模块组失败: ' + err.message);
        }
    }, [cmdbBase]);

    const fetchAllUsers = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/all-users`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                setAllUsers(data.items || []);
            }
        } catch (err) {
            console.error('fetch users:', err);
            alert('加载用户失败: ' + err.message);
        }
    }, [cmdbBase]);

    const fetchUserGroups = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/user-groups`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                setUserGroups(data.items || []);
            }
        } catch (err) {
            console.error('fetch user groups:', err);
            alert('加载用户组失败: ' + err.message);
        }
    }, [cmdbBase]);

    const fetchDefaultAccess = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/default-access`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                const keys = data.items || [];
                setDefaultAccessKeys(keys);
                setDefaultDraft(keys);
                setDefaultConfigured(!!data.configured);
            }
        } catch (err) {
            console.error('fetch default access:', err);
        }
    }, [cmdbBase]);

    const fetchAdminDefaultAccess = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/admin-default-access`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                // 合并强制项，保证"模块管理"始终处于勾选状态
                const keys = [...new Set([...(data.items || []), ...ADMIN_LOCKED_MODULE_KEYS])];
                setAdminAccessKeys(keys);
                setAdminDraft(keys);
                setAdminConfigured(!!data.configured);
            }
        } catch (err) {
            console.error('fetch admin default access:', err);
        }
    }, [cmdbBase]);

    useEffect(() => {
        if (cmdbBase) {
            setLoading(true);
            Promise.all([fetchModules(), fetchGroups(), fetchAllUsers(), fetchUserGroups(), fetchDefaultAccess(), fetchAdminDefaultAccess()]).finally(() => setLoading(false));
        }
    }, [cmdbBase, fetchModules, fetchGroups, fetchAllUsers, fetchDefaultAccess, fetchAdminDefaultAccess]);

    const handleToggleModule = async (key, enabled) => {
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/modules/${key}`, {
                method: 'PUT',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({enabled}),
            });
            if (!resp.ok) {
                const data = await resp.json().catch(() => ({}));
                alert(data.error || '切换模块状态失败');
                return;
            }
            setModules(prev => prev.map(m => m.key === key ? {...m, enabled} : m));
        } catch (err) {
            console.error('toggle module:', err);
            alert('切换模块状态失败: ' + err.message);
        }
    };

    const handleToggleAll = async (enabled) => {
        try {
            await Promise.all(toggleableModules.map(m =>
                fetch(`${cmdbBase}/api/module-management/modules/${m.key}`, {
                    method: 'PUT',
                    headers: {'Content-Type': 'application/json', ...authHeaders()},
                    body: JSON.stringify({enabled}),
                })
            ));
            setModules(prev => prev.map(m => PROTECTED_MODULE_KEYS.includes(m.key) ? m : {...m, enabled}));
        } catch (err) {
            console.error('toggle all modules:', err);
            alert('一键开关模块失败: ' + err.message);
        }
    };

    const handleEditModuleName = (module) => {
        setEditingModule(module.key);
        setEditingModuleName(module.name);
    };

    const handleSaveModuleName = async (key) => {
        if (!editingModuleName.trim()) {
            alert('模块名称不能为空');
            return;
        }
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/modules/${key}`, {
                method: 'PUT',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({name: editingModuleName.trim()}),
            });
            if (!resp.ok) {
                const data = await resp.json().catch(() => ({}));
                alert(data.error || '更新模块名称失败');
                return;
            }
            setModules(prev => prev.map(m => m.key === key ? {...m, name: editingModuleName.trim()} : m));
            setEditingModule(null);
            setEditingModuleName('');
        } catch (err) {
            console.error('update module name:', err);
            alert('更新模块名称失败: ' + err.message);
        }
    };

    const handleCancelEditModuleName = () => {
        setEditingModule(null);
        setEditingModuleName('');
    };

    const openCreateGroup = () => {
        setEditingGroup(null);
        setGroupForm({name: '', description: '', module_keys: []});
        setShowGroupModal(true);
    };

    const openEditGroup = (group) => {
        setEditingGroup(group);
        setGroupForm({
            name: group.name,
            description: group.description || '',
            module_keys: [...(group.modules || [])],
        });
        setShowGroupModal(true);
    };

    const saveGroup = async () => {
        if (!groupForm.name.trim()) return;
        try {
            let resp;
            if (editingGroup) {
                resp = await fetch(`${cmdbBase}/api/module-management/groups/${editingGroup.id}`, {
                    method: 'PUT',
                    headers: {'Content-Type': 'application/json', ...authHeaders()},
                    body: JSON.stringify(groupForm),
                });
            } else {
                resp = await fetch(`${cmdbBase}/api/module-management/groups`, {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json', ...authHeaders()},
                    body: JSON.stringify(groupForm),
                });
            }
            if (!resp.ok) {
                const data = await resp.json().catch(() => ({}));
                alert(data.error || '保存模块组失败');
                return;
            }
            setShowGroupModal(false);
            fetchGroups();
        } catch (err) {
            console.error('save group:', err);
            alert('保存模块组失败: ' + err.message);
        }
    };

    const deleteGroup = async (id) => {
        if (!confirm('确定要删除此模块组吗？')) return;
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/groups/${id}`, {
                method: 'DELETE',
                headers: authHeaders(),
            });
            if (!resp.ok) {
                const data = await resp.json().catch(() => ({}));
                alert(data.error || '删除模块组失败');
                return;
            }
            fetchGroups();
        } catch (err) {
            console.error('delete group:', err);
            alert('删除模块组失败: ' + err.message);
        }
    };

    const openUserModal = async (groupId) => {
        setUserGroupId(groupId);
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/groups/${groupId}/users`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                setGroupUsers(data.items || []);
            }
            const ugResp = await fetch(`${cmdbBase}/api/module-management/groups/${groupId}/user-groups`, {headers: authHeaders()});
            if (ugResp.ok) {
                const data = await ugResp.json();
                setGroupUserGroups(data.items || []);
            }
        } catch (err) {
            console.error('fetch group users:', err);
            alert('加载组成员失败: ' + err.message);
        }
        setShowUserModal(true);
    };

    const toggleGroupUserGroup = async (ugId, bind) => {
        if (!userGroupId) return;
        try {
            if (bind) {
                await fetch(`${cmdbBase}/api/module-management/groups/${userGroupId}/user-groups`, {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json', ...authHeaders()},
                    body: JSON.stringify({user_group_ids: [ugId]}),
                });
            } else {
                await fetch(`${cmdbBase}/api/module-management/groups/${userGroupId}/user-groups/${ugId}`, {
                    method: 'DELETE',
                    headers: authHeaders(),
                });
            }
            const ugResp = await fetch(`${cmdbBase}/api/module-management/groups/${userGroupId}/user-groups`, {headers: authHeaders()});
            if (ugResp.ok) {
                const data = await ugResp.json();
                setGroupUserGroups(data.items || []);
            }
            fetchGroups();
        } catch (err) {
            console.error('toggle group user group:', err);
            alert('切换用户组绑定失败: ' + err.message);
        }
    };

    const addUsersToGroup = async (userIds) => {
        if (!userGroupId || userIds.length === 0) return;
        try {
            await fetch(`${cmdbBase}/api/module-management/groups/${userGroupId}/users`, {
                method: 'POST',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({user_ids: userIds}),
            });
            const resp = await fetch(`${cmdbBase}/api/module-management/groups/${userGroupId}/users`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                setGroupUsers(data.items || []);
            }
            fetchGroups();
        } catch (err) {
            console.error('add users:', err);
            alert('添加用户失败: ' + err.message);
        }
    };

    const removeUserFromGroup = async (userId) => {
        if (!userGroupId) return;
        if (!confirm('确定要移除此用户吗？')) return;
        try {
            await fetch(`${cmdbBase}/api/module-management/groups/${userGroupId}/users/${userId}`, {
                method: 'DELETE',
                headers: authHeaders(),
            });
            setGroupUsers(prev => prev.filter(u => u.id !== userId));
            fetchGroups();
        } catch (err) {
            console.error('remove user:', err);
            alert('移除用户失败: ' + err.message);
        }
    };

    const openUGModal = () => {
        setEditingUg(null);
        setUgForm({name: '', description: '', member_ids: []});
        setShowAllUserGroups(false);
        setShowUserGroupModal(true);
    };

    const openEditUg = (ug) => {
        setEditingUg(ug);
        fetchUgMembers(ug.id);
        setUgForm({name: ug.name, description: ug.description || '', member_ids: []});
        setShowUserGroupModal(true);
    };

    const fetchUgMembers = async (id) => {
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/user-groups/${id}/members`, {headers: authHeaders()});
            if (resp.ok) {
                const data = await resp.json();
                setUgMembers(data.items || []);
            }
        } catch (err) {
            console.error('fetch ug members:', err);
            alert('加载用户组成员失败: ' + err.message);
        }
    };

    const saveUserGroup = async () => {
        if (!ugForm.name.trim()) return;
        try {
            const allUserIds = [...new Set([...ugMembers.map(m => m.id), ...selectedNewUsers])];
            const payload = {name: ugForm.name, description: ugForm.description, user_ids: allUserIds};
            let resp;
            if (editingUg) {
                resp = await fetch(`${cmdbBase}/api/module-management/user-groups/${editingUg.id}`, {
                    method: 'PUT',
                    headers: {'Content-Type': 'application/json', ...authHeaders()},
                    body: JSON.stringify(payload),
                });
            } else {
                resp = await fetch(`${cmdbBase}/api/module-management/user-groups`, {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json', ...authHeaders()},
                    body: JSON.stringify(payload),
                });
            }
            if (!resp.ok) {
                const errData = await resp.json().catch(() => ({}));
                alert('保存用户组失败: ' + (errData.error || resp.statusText));
                return;
            }
            setShowUgMemberModal(false);
            setCurrentUgId(null);
            setUgMembers([]);
            setSelectedNewUsers([]);
            fetchUserGroups();
        } catch (err) {
            console.error('save user group:', err);
            alert('保存用户组失败: ' + err.message);
        }
    };

    const deleteUserGroup = async (id) => {
        if (!confirm('确定要删除此用户组吗？')) return;
        try {
            await fetch(`${cmdbBase}/api/module-management/user-groups/${id}`, {
                method: 'DELETE',
                headers: authHeaders(),
            });
            fetchUserGroups();
        } catch (err) {
            console.error('delete user group:', err);
            alert('删除用户组失败: ' + err.message);
        }
    };

    const openUgMemberModal = async (ugId) => {
        setCurrentUgId(ugId);
        setSelectedNewUsers([]);
        await fetchUgMembers(ugId);
        setShowUgMemberModal(true);
    };

    const removeUgMember = async (userId) => {
        if (!confirm('确定要移除此用户吗？')) return;
        try {
            await fetch(`${cmdbBase}/api/module-management/user-groups/${currentUgId}/members/${userId}`, {
                method: 'DELETE',
                headers: authHeaders(),
            });
            setUgMembers(prev => prev.filter(u => u.id !== userId));
            fetchUserGroups();
        } catch (err) {
            console.error('remove ug member:', err);
            alert('移除用户组成员失败: ' + err.message);
        }
    };

    const handleLogout = async () => {
        await logout();
    };

    const switchTab = (t) => {
        setTab(t);
        localStorage.setItem('moduleMgmtTab', t);
    };

    const saveDefaultAccess = async () => {
        setSavingDefault(true);
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/default-access`, {
                method: 'PUT',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({module_keys: defaultDraft}),
            });
            const data = await resp.json().catch(() => ({}));
            if (!resp.ok) {
                toast.error('保存失败：' + (data.error || resp.statusText));
                return;
            }
            setDefaultAccessKeys(defaultDraft);
            setDefaultConfigured(true);
            toast.success(`保存成功，已设置 ${defaultDraft.length} 个普通用户默认访问项`);
        } catch (err) {
            console.error('save default access:', err);
            toast.error('保存失败：' + err.message);
        } finally {
            setSavingDefault(false);
        }
    };

    const saveAdminDefaultAccess = async () => {
        setSavingAdminDefault(true);
        try {
            const resp = await fetch(`${cmdbBase}/api/module-management/admin-default-access`, {
                method: 'PUT',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({module_keys: adminDraft}),
            });
            const data = await resp.json().catch(() => ({}));
            if (!resp.ok) {
                toast.error('保存失败：' + (data.error || resp.statusText));
                return;
            }
            // 后端保存时会强制追加"模块管理"等必备项，以后端返回为准
            const savedKeys = [...new Set([...(data.items || adminDraft), ...ADMIN_LOCKED_MODULE_KEYS])];
            setAdminAccessKeys(savedKeys);
            setAdminDraft(savedKeys);
            setAdminConfigured(true);
            toast.success(`保存成功，已设置 ${savedKeys.length} 个管理员默认访问项`);
        } catch (err) {
            console.error('save admin default access:', err);
            toast.error('保存失败：' + err.message);
        } finally {
            setSavingAdminDefault(false);
        }
    };

    const sortedAllModules = useMemo(() =>
        [...modules].sort((a, b) => a.sort_order - b.sort_order),
    [modules]);

    const filteredModules = useMemo(() => {
        const q = moduleSearchText.trim().toLowerCase();
        if (!q) return sortedAllModules;
        return sortedAllModules.filter(m =>
            (m.name || '').toLowerCase().includes(q) ||
            (m.key || '').toLowerCase().includes(q) ||
            (m.path || '').toLowerCase().includes(q)
        );
    }, [sortedAllModules, moduleSearchText]);

    const PROTECTED_MODULE_KEYS = useMemo(() => ['module-management'], []);

    const toggleableModules = useMemo(() =>
        sortedAllModules.filter(m => !PROTECTED_MODULE_KEYS.includes(m.key)),
    [sortedAllModules, PROTECTED_MODULE_KEYS]);

    const filterModuleList = useCallback((searchText) => {
        const q = (searchText || '').trim().toLowerCase();
        if (!q) return sortedAllModules;
        return sortedAllModules.filter(m =>
            (m.name || '').toLowerCase().includes(q) ||
            (m.key || '').toLowerCase().includes(q) ||
            (m.path || '').toLowerCase().includes(q)
        );
    }, [sortedAllModules]);

    // "普通用户默认访问项"与"管理员默认访问项"两个 Tab 的共用配置面板：
    // 勾选式功能模块列表 + 搜索 + 全选/保存，lockedKeys 为强制勾选且不可取消的模块。
    const renderAccessPanel = ({description, draft, setDraft, lockedKeys = [], canManage, configured,
                                unconfiguredText, infoText, saving, onSave, searchText, setSearchText}) => {
        const filtered = filterModuleList(searchText);
        const isLocked = k => lockedKeys.includes(k);
        const toggleKey = (key, checked) => {
            if (isLocked(key)) return;
            setDraft(prev => checked ? [...new Set([...prev, key])] : prev.filter(k => k !== key));
        };
        const allSelected = modules.length > 0 && modules.every(m => lockedKeys.includes(m.key) || draft.includes(m.key));
        return (
            <div style={{padding: 20, display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0}}>
                <div style={{flexShrink: 0, display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12, marginBottom: 12}}>
                    <p style={{fontSize: 13, color: 'var(--text-3)', margin: 0, flex: 1}}>
                        {description}
                    </p>
                    {canManage && (
                        <div style={{display: 'flex', alignItems: 'center', gap: 8, flexShrink: 0}}>
                            <button className="idc-btn" style={{padding: '6px 12px', fontSize: 12}}
                                    onClick={() => setDraft(allSelected ? [...lockedKeys] : modules.map(m => m.key))}>
                                {allSelected ? '取消全选' : '全选'}
                            </button>
                            <button className="idc-btn idc-btn-primary" style={{padding: '6px 14px', fontSize: 12}}
                                    disabled={saving}
                                    onClick={onSave}>
                                {saving
                                    ? <><i className="bi bi-arrow-repeat spin"/> 保存中...</>
                                    : <><i className="bi bi-check-lg"/> 保存</>}
                            </button>
                        </div>
                    )}
                </div>

                {unconfiguredText && !configured && (
                    <div style={{flexShrink: 0, fontSize: 12, color: '#d97706', background: 'rgba(217,119,6,0.08)', border: '1px solid rgba(217,119,6,0.3)', borderRadius: 6, padding: '8px 12px', marginBottom: 12}}>
                        <i className="bi bi-exclamation-triangle" style={{marginRight: 6}}/>
                        {unconfiguredText}
                    </div>
                )}

                {infoText && (
                    <div style={{flexShrink: 0, fontSize: 12, color: 'var(--text-3)', background: 'var(--surface-2)', border: '1px solid var(--border-2)', borderRadius: 6, padding: '8px 12px', marginBottom: 12}}>
                        <i className="bi bi-info-circle" style={{marginRight: 6}}/>
                        {infoText}
                    </div>
                )}

                <div style={{flexShrink: 0, display: 'flex', alignItems: 'center', gap: 12, marginBottom: 10}}>
                    <div className="remote-debug-picker-search" style={{width: 260}}>
                        <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                        <input type="text" placeholder="搜索功能模块..." value={searchText}
                               onChange={e => setSearchText(e.target.value)}/>
                    </div>
                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>已选 {draft.length} / {modules.length}</span>
                </div>

                <div style={{flex: 1, overflowY: 'auto', border: '1px solid var(--border-2)', borderRadius: 8, padding: 8, minHeight: 0}}>
                    {filtered.length === 0 ? (
                        <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)', fontSize: 13}}>
                            <i className="bi bi-search" style={{fontSize: 24, display: 'block', marginBottom: 8}}/>
                            未找到匹配的模块
                        </div>
                    ) : (
                        <div style={{display: 'flex', flexDirection: 'column', gap: 2}}>
                            {filtered.map(m => {
                                const locked = isLocked(m.key);
                                const checked = locked || draft.includes(m.key);
                                return (
                                    <label key={m.key} style={{
                                        display: 'flex', alignItems: 'center', gap: 8,
                                        padding: '6px 8px', borderRadius: 4,
                                        cursor: canManage && !locked ? 'pointer' : 'default',
                                        background: checked ? 'var(--accent-bg)' : 'transparent',
                                    }}>
                                        <input type="checkbox" checked={checked} disabled={!canManage || locked}
                                               onChange={e => toggleKey(m.key, e.target.checked)}/>
                                        <i className={m.icon} style={{fontSize: 14, width: 18}}/>
                                        <span style={{fontSize: 13}}>{m.name}</span>
                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>{m.path || m.key}</span>
                                        {locked && (
                                            <span style={{fontSize: 11, color: 'var(--text-3)', marginLeft: 'auto'}}>
                                                <i className="bi bi-lock-fill" style={{marginRight: 3}}/>管理员强制可见
                                            </span>
                                        )}
                                        {!locked && !m.enabled && (
                                            <span style={{fontSize: 11, color: '#ef4444', marginLeft: 'auto'}}>
                                                <i className="bi bi-slash-circle" style={{marginRight: 3}}/>已全局关闭
                                            </span>
                                        )}
                                    </label>
                                );
                            })}
                        </div>
                    )}
                </div>
            </div>
        );
    };

    if (!user) return <Navigate to="/login" replace/>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="功能模块管理"
                    subtitle="模块与分组管理"
                    brandIcon="bi bi-puzzle"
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
                title="功能模块管理"
                subtitle="模块与分组管理"
                brandIcon="bi bi-puzzle"
                message="您没有访问功能模块管理的权限，请联系管理员"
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
                title="功能模块管理"
                subtitle="模块与分组管理"
                brandIcon="bi bi-puzzle"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}

            />
            <div className="app-content wrap-flat">
                <div style={{background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12, overflow: 'hidden', display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0}}>
                    <div style={{flexShrink: 0, display: 'flex', alignItems: 'center', padding: '10px 20px', gap: 16, borderBottom: '1px solid var(--border-2)'}}>
                        <h2 style={{margin: 0, fontSize: 15, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8}}>
                            <i className="bi bi-puzzle"/> 功能模块管理
                        </h2>
                        <div style={{flex: 1}}/>
                    </div>
                    <div style={{flexShrink: 0, display: 'flex', gap: 0, borderBottom: '1px solid var(--border-2)'}}>
                        <button
                                style={{borderRadius: 0, border: 'none', padding: '10px 20px', fontSize: 13, cursor: 'pointer', background: 'transparent', color: 'var(--text)', borderBottom: tab === 'modules' ? '2px solid #1d4ed8' : '2px solid transparent', fontWeight: tab === 'modules' ? 600 : 400, transition: 'all 0.2s'}}
                                onClick={() => switchTab('modules')}>
                            <i className="bi bi-grid"/> 模块列表
                            <span style={{marginLeft: 6, fontSize: 11, fontWeight: 400, color: 'var(--text-3)'}}>({modules.length})</span>
                        </button>
                        <button
                                style={{borderRadius: 0, border: 'none', padding: '10px 20px', fontSize: 13, cursor: 'pointer', background: 'transparent', color: 'var(--text)', borderBottom: tab === 'groups' ? '2px solid #1d4ed8' : '2px solid transparent', fontWeight: tab === 'groups' ? 600 : 400, transition: 'all 0.2s'}}
                                onClick={() => switchTab('groups')}>
                            <i className="bi bi-layers"/> 模块组管理
                            <span style={{marginLeft: 6, fontSize: 11, fontWeight: 400, color: 'var(--text-3)'}}>({groups.length})</span>
                        </button>
                        <button
                                style={{borderRadius: 0, border: 'none', padding: '10px 20px', fontSize: 13, cursor: 'pointer', background: 'transparent', color: 'var(--text)', borderBottom: tab === 'default' ? '2px solid #1d4ed8' : '2px solid transparent', fontWeight: tab === 'default' ? 600 : 400, transition: 'all 0.2s'}}
                                onClick={() => switchTab('default')}>
                            <i className="bi bi-person-plus"/> 普通用户默认访问项
                            <span style={{marginLeft: 6, fontSize: 11, fontWeight: 400, color: 'var(--text-3)'}}>({defaultAccessKeys.length})</span>
                        </button>
                        <button
                                style={{borderRadius: 0, border: 'none', padding: '10px 20px', fontSize: 13, cursor: 'pointer', background: 'transparent', color: 'var(--text)', borderBottom: tab === 'admin' ? '2px solid #1d4ed8' : '2px solid transparent', fontWeight: tab === 'admin' ? 600 : 400, transition: 'all 0.2s'}}
                                onClick={() => switchTab('admin')}>
                            <i className="bi bi-person-badge"/> 管理员默认访问项
                            <span style={{marginLeft: 6, fontSize: 11, fontWeight: 400, color: 'var(--text-3)'}}>({adminAccessKeys.length})</span>
                        </button>
                    </div>

                    {loading ? (
                        <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                            <i className="bi bi-arrow-repeat spin"/> 加载中...
                        </div>
                    ) : tab === 'modules' ? (
                        <div style={{padding: 20, display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0}}>
                            <div style={{flexShrink: 0, display: 'flex', alignItems: 'center', gap: 12, marginBottom: 16}}>
                                <p style={{fontSize: 13, color: 'var(--text-3)', margin: 0, flex: 1}}>
                                    在此处开关模块的显示状态，关闭后该模块将从导航栏中隐藏。
                                </p>
                                <div style={{flex: 1}}/>
                                {canToggle && toggleableModules.length > 0 && (
                                    <>
                                        <div className="remote-debug-picker-search" style={{width: 220}}>
                                            <i className="bi bi-search" style={{fontSize: 12, color: 'var(--text-3)'}}/>
                                            <input type="text" placeholder="搜索模块..." value={moduleSearchText}
                                                   onChange={e => setModuleSearchText(e.target.value)}/>
                                        </div>
                                        <button className="idc-btn" onClick={() => handleToggleAll(!toggleableModules.every(m => m.enabled))}>
                                            <i className="bi bi-toggle-on"/> {toggleableModules.every(m => m.enabled) ? '一键关闭' : '一键开启'}
                                        </button>
                                    </>
                                )}
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', minHeight: 0}}>
                                {filteredModules.length === 0 ? (
                                    <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)', fontSize: 13}}>
                                        <i className="bi bi-search" style={{fontSize: 24, display: 'block', marginBottom: 8}}/>
                                        未找到匹配的模块
                                    </div>
                                ) : (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                                    {filteredModules.map(m => (
                                        <div key={m.key} style={{
                                            display: 'flex', alignItems: 'center', gap: 12,
                                            padding: '10px 16px', background: 'var(--surface-2)',
                                            borderRadius: 8, border: '1px solid var(--border-2)',
                                        }}>
                                            <i className={m.icon} style={{fontSize: 18, width: 24, textAlign: 'center'}}/>
                                            <div style={{flex: 1}}>
                                                {editingModule === m.key ? (
                                                    <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                        <input
                                                            type="text"
                                                            value={editingModuleName}
                                                            onChange={(e) => setEditingModuleName(e.target.value)}
                                                            onKeyDown={(e) => {
                                                                if (e.key === 'Enter') handleSaveModuleName(m.key);
                                                                if (e.key === 'Escape') handleCancelEditModuleName();
                                                            }}
                                                            autoFocus
                                                            style={{
                                                                fontSize: 14, fontWeight: 500,
                                                                padding: '2px 8px', border: '1px solid var(--accent)',
                                                                borderRadius: 4, background: 'var(--surface)',
                                                                color: 'var(--text)', outline: 'none', width: '100%',
                                                            }}
                                                        />
                                                        <button
                                                            onClick={() => handleSaveModuleName(m.key)}
                                                            style={{
                                                                background: 'var(--accent)', color: '#fff',
                                                                border: 'none', borderRadius: 4, padding: '2px 8px',
                                                                fontSize: 12, cursor: 'pointer',
                                                            }}
                                                        >
                                                            <i className="bi bi-check-lg"/>
                                                        </button>
                                                        <button
                                                            onClick={handleCancelEditModuleName}
                                                            style={{
                                                                background: 'var(--surface-3)', color: 'var(--text-3)',
                                                                border: 'none', borderRadius: 4, padding: '2px 8px',
                                                                fontSize: 12, cursor: 'pointer',
                                                            }}
                                                        >
                                                            <i className="bi bi-x-lg"/>
                                                        </button>
                                                    </div>
                                                ) : (
                                                    <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                                        <div style={{fontSize: 14, fontWeight: 500}}>{m.name}</div>
                                                        <button
                                                            onClick={() => handleEditModuleName(m)}
                                                            style={{
                                                                background: 'none', border: 'none',
                                                                color: 'var(--text-3)', cursor: 'pointer',
                                                                padding: '2px 4px', fontSize: 12,
                                                            }}
                                                            title="编辑名称"
                                                        >
                                                            <i className="bi bi-pencil"/>
                                                        </button>
                                                    </div>
                                                )}
                                                <div style={{fontSize: 11, color: 'var(--text-3)'}}>{m.path || m.key}</div>
                                            </div>
                                            {canToggle && (
                                                <label className="toggle-switch" style={{margin: 0}}>
                                                    <input type="checkbox" checked={m.enabled}
                                                           onChange={e => handleToggleModule(m.key, e.target.checked)}/>
                                                    <span className="toggle-track"/>
                                                </label>
                                            )}
                                        </div>
                                    ))}
                                </div>
                                )}
                            </div>
                        </div>
                    ) : tab === 'groups' ? (
                        <div style={{padding: 20, overflowY: 'auto', flex: 1, minHeight: 0}}>
                            <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16}}>
                                <p style={{fontSize: 13, color: 'var(--text-3)', margin: 0}}>
                                    创建模块组，选择模块并绑定用户，绑定的用户登录后只能看到组内的模块。
                                </p>
                                {canCreateGroup && (
                                    <button className="idc-btn idc-btn-primary" onClick={openCreateGroup}>
                                        <i className="bi bi-plus-circle"/> 新建模块组
                                    </button>
                                )}
                            </div>
                            {groups.length === 0 ? (
                                <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                    <i className="bi bi-layers" style={{fontSize: 32, display: 'block', marginBottom: 8}}/>
                                    暂无模块组
                                </div>
                            ) : (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 12}}>
                                    {groups.map(g => (
                                        <div key={g.id} style={{
                                            background: 'var(--surface-2)', borderRadius: 8,
                                            border: '1px solid var(--border-2)', padding: 16,
                                        }}>
                                            <div style={{display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between'}}>
                                                <div>
                                                    <div style={{fontSize: 15, fontWeight: 600, marginBottom: 4}}>
                                                        {g.name}
                                                    </div>
                                                    {g.description && (
                                                        <div style={{fontSize: 12, color: 'var(--text-3)', marginBottom: 8}}>
                                                            {g.description}
                                                        </div>
                                                    )}
                                                </div>
                                                <div style={{display: 'flex', gap: 6}}>
                                                    {canManageUsers && (
                                                        <button className="idc-btn"
                                                                style={{padding: '4px 10px', fontSize: 12}}
                                                                onClick={() => openUserModal(g.id)}>
                                                            <i className="bi bi-people"/> 用户 ({g.user_count || 0}
                                                            {g.user_group_count > 0 && `+${g.user_group_count}组`})
                                                        </button>
                                                    )}
                                                    {canManageUserGroups && (
                                                        <button className="idc-btn"
                                                                style={{padding: '4px 10px', fontSize: 12}}
                                                                onClick={openUGModal}>
                                                            <i className="bi bi-people-fill"/> 用户组
                                                        </button>
                                                    )}
                                                    {canEditGroup && (
                                                        <button className="idc-btn"
                                                                style={{padding: '4px 10px', fontSize: 12}}
                                                                onClick={() => openEditGroup(g)}>
                                                            <i className="bi bi-pencil"/>
                                                        </button>
                                                    )}
                                                    {canDeleteGroup && (
                                                        <button className="idc-btn"
                                                                style={{padding: '4px 10px', fontSize: 12, color: '#ef4444'}}
                                                                onClick={() => deleteGroup(g.id)}>
                                                            <i className="bi bi-trash"/>
                                                        </button>
                                                    )}
                                                </div>
                                            </div>
                                            <div style={{display: 'flex', flexWrap: 'wrap', gap: 6, marginTop: 10}}>
                                                {(g.modules || []).map(mk => {
                                                    const mod = modules.find(m => m.key === mk);
                                                    return mod ? (
                                                        <span key={mk} style={{
                                                            display: 'inline-flex', alignItems: 'center', gap: 4,
                                                            padding: '2px 8px', fontSize: 12,
                                                            background: 'transparent', borderRadius: 4,
                                                            color: 'var(--text-2)', border: '1px solid var(--border-2)',
                                                        }}>
                                                            <i className={mod.icon} style={{fontSize: 11}}/>
                                                            {mod.name}
                                                        </span>
                                                    ) : (
                                                        <span key={mk} style={{
                                                            display: 'inline-flex', alignItems: 'center', gap: 4,
                                                            padding: '2px 8px', fontSize: 12,
                                                            background: 'var(--surface-3)', borderRadius: 4,
                                                            color: 'var(--text-3)', border: '1px solid var(--border-2)',
                                                        }}>
                                                            {mk}
                                                        </span>
                                                    );
                                                })}
                                                {(g.modules || []).length === 0 && (
                                                    <span style={{fontSize: 12, color: 'var(--text-3)'}}>未选择模块</span>
                                                )}
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            )}
                        </div>
                    ) : tab === 'default' ? (
                        renderAccessPanel({
                            description: '配置未绑定模块组的普通用户统一看到的左侧导航栏功能项。若某用户已在「模块组管理」中配置了模块组，则该用户只显示其所在模块组的配置项，不受此处影响。',
                            draft: defaultDraft,
                            setDraft: setDefaultDraft,
                            lockedKeys: [],
                            canManage: canManageDefault,
                            configured: defaultConfigured,
                            unconfiguredText: '尚未配置：当前未绑定模块组的用户登录后会看到「全部启用模块」。一旦保存，这些用户可见范围将收敛为下方勾选的功能项。',
                            infoText: '方舟登录用户首次登录成功后会自动获得「首页 / 工作看板 / 查询助手 / 模型配置 / 模型数据」的查看权限，这些模块对其始终可见，不受此处配置影响。',
                            saving: savingDefault,
                            onSave: saveDefaultAccess,
                            searchText: defaultSearchText,
                            setSearchText: setDefaultSearchText,
                        })
                    ) : (
                        renderAccessPanel({
                            description: '配置未绑定模块组的平台管理员统一看到的左侧导航栏功能项。是否算「平台管理员」由权限点 platform:admin 决定（在「权限管理」里给角色/用户组勾选「平台管理员」即可），不再按用户名或角色名认人；如果想访问别的模块，在这里添加即可。若该平台管理员已在「模块组管理」中配置了模块组，则只显示其所在模块组的配置项，不受此处影响。',
                            draft: adminDraft,
                            setDraft: setAdminDraft,
                            lockedKeys: ADMIN_LOCKED_MODULE_KEYS,
                            canManage: canManageAdminDefault,
                            configured: adminConfigured,
                            unconfiguredText: '尚未配置：当前管理员用户登录后会看到「全部启用模块」。一旦保存，未绑定模块组的管理员可见范围将收敛为下方勾选的功能项。',
                            infoText: '「模块管理」为管理员强制可见项（不可取消），避免管理员收敛可见范围后无法回到本页再调整配置。',
                            saving: savingAdminDefault,
                            onSave: saveAdminDefaultAccess,
                            searchText: adminSearchText,
                            setSearchText: setAdminSearchText,
                        })
                    )}
                </div>
            </div>

            {showGroupModal && (
                <div className="modal-overlay" onClick={e => e.stopPropagation()}>
                    <div className="modal-box" style={{maxWidth: 640, width: '90%'}} onClick={e => e.stopPropagation()}>
                        <div className="modal-accent"/>
                        <div className="modal-header">
                            <div className="modal-title-group">
                                <span className="modal-icon"><i className="bi bi-layers"/></span>
                                <h3 className="modal-title">{editingGroup ? '编辑模块组' : '新建模块组'}</h3>
                            </div>
                            <button className="modal-close" onClick={() => setShowGroupModal(false)}>&times;</button>
                        </div>
                        <div className="modal-body" style={{padding: 20, overflow: 'hidden', display: 'flex', flexDirection: 'column', flex: 1}}>
                            <div style={{flexShrink: 0, marginBottom: 16}}>
                                <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>组名称</label>
                                <input value={groupForm.name} onChange={e => setGroupForm(p => ({...p, name: e.target.value}))}
                                       placeholder="输入模块组名称"
                                       style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface-2)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box'}}/>
                            </div>
                            <div style={{flexShrink: 0, marginBottom: 16}}>
                                <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>描述</label>
                                <textarea value={groupForm.description} onChange={e => setGroupForm(p => ({...p, description: e.target.value}))}
                                          placeholder="输入描述（可选）" rows={2}
                                          style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface-2)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box', resize: 'vertical'}}/>
                            </div>
                            <div style={{flex: 1, display: 'flex', flexDirection: 'column', minHeight: 0}}>
                                <div style={{flexShrink: 0, display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 6}}>
                                    <label style={{fontSize: 13, fontWeight: 500}}>
                                        选择模块 <span style={{fontWeight: 400, color: 'var(--text-3)'}}>（勾选的模块将显示给该组的用户）</span>
                                    </label>
                                    <span onClick={() => {
                                        const allSelected = modules.every(m => groupForm.module_keys.includes(m.key));
                                        setGroupForm(p => ({...p, module_keys: allSelected ? [] : modules.map(m => m.key)}));
                                    }} style={{fontSize: 12, color: 'var(--accent)', cursor: 'pointer'}}>
                                        {modules.every(m => groupForm.module_keys.includes(m.key)) ? '取消全选' : '全选'}
                                    </span>
                                </div>
                                <div style={{flex: 1, overflowY: 'auto', border: '1px solid var(--border-2)', borderRadius: 6, padding: 8, minHeight: 0}}>
                                    {modules.map(m => (
                                        <label key={m.key} style={{
                                            display: 'flex', alignItems: 'center', gap: 8,
                                            padding: '6px 8px', borderRadius: 4, cursor: 'pointer',
                                            background: groupForm.module_keys.includes(m.key) ? 'var(--accent-bg)' : 'transparent',
                                        }}>
                                            <input type="checkbox" checked={groupForm.module_keys.includes(m.key)}
                                                   onChange={e => {
                                                       if (e.target.checked) {
                                                           setGroupForm(p => ({...p, module_keys: [...p.module_keys, m.key]}));
                                                       } else {
                                                           setGroupForm(p => ({...p, module_keys: p.module_keys.filter(k => k !== m.key)}));
                                                       }
                                                   }}/>
                                            <i className={m.icon} style={{fontSize: 14, width: 18}}/>
                                            <span style={{fontSize: 13}}>{m.name}</span>
                                            <span style={{fontSize: 11, color: 'var(--text-3)'}}>{m.path || m.key}</span>
                                        </label>
                                    ))}
                                </div>
                            </div>
                        </div>
                        <div className="modal-footer">
                            <button className="idc-btn" onClick={() => setShowGroupModal(false)}>取消</button>
                            <button className="idc-btn" onClick={saveGroup}
                                    disabled={!groupForm.name.trim()}>
                                {editingGroup ? '保存' : '创建'}
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {showUserGroupModal && (
                <div className="modal-overlay" onClick={e => e.stopPropagation()}>
                    <div className="modal-box" style={{maxWidth: 640, width: '90%'}} onClick={e => e.stopPropagation()}>
                        <div className="modal-accent"/>
                        <div className="modal-header">
                            <div className="modal-title-group">
                                <span className="modal-icon"><i className="bi bi-people-fill"/></span>
                                <h3 className="modal-title">用户组管理</h3>
                            </div>
                            <button className="modal-close" onClick={() => { setShowUserGroupModal(false); setShowAllUserGroups(false); }}>&times;</button>
                        </div>
                        <div className="modal-body" style={{padding: 20, display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0}}>
                            {canManageUserGroups && (
                                <div style={{flexShrink: 0, marginBottom: 16}}>
                                    <button className="idc-btn idc-btn-primary" onClick={() => {
                                        setEditingUg(null);
                                        setUgForm({name: '', description: '', member_ids: []});
                                        setShowUgMemberModal(true);
                                        setCurrentUgId(null);
                                        setUgMembers([]);
                                    }}>
                                        <i className="bi bi-plus-circle"/> 新建用户组
                                    </button>
                                </div>
                            )}
                            <div style={{flex: 1, overflowY: 'auto', minHeight: 0}}>
                                {userGroups.length === 0 ? (
                                    <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                        <i className="bi bi-people-fill" style={{fontSize: 32, display: 'block', marginBottom: 8}}/>
                                        暂无用户组
                                    </div>
                                ) : (
                                    <div style={{display: 'flex', flexDirection: 'column', gap: 8}}>
                                        {userGroups.slice(0, 3).map(ug => (
                                            <div key={ug.id} style={{
                                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                                padding: '10px 14px', background: 'var(--surface-2)', borderRadius: 8,
                                                border: '1px solid var(--border-2)',
                                            }}>
                                                <div>
                                                    <div style={{fontSize: 14, fontWeight: 500}}>{ug.name}</div>
                                                    <div style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                        {ug.description || '无描述'} · {ug.member_count || 0} 个成员
                                                    </div>
                                                </div>
                                                <div style={{display: 'flex', gap: 6}}>
                                                    {canManageUserGroups && (
                                                        <button className="idc-btn"
                                                                style={{padding: '2px 8px', fontSize: 12}}
                                                                onClick={() => {
                                                                    setEditingUg(ug);
                                                                    setUgForm({name: ug.name, description: ug.description || '', member_ids: []});
                                                                    setCurrentUgId(ug.id);
                                                                    openUgMemberModal(ug.id);
                                                                }}>
                                                            <i className="bi bi-pencil"/> 修改
                                                        </button>
                                                    )}
                                                    {canManageUserGroups && (
                                                        <button className="idc-btn"
                                                                style={{padding: '2px 8px', fontSize: 12}}
                                                                onClick={() => deleteUserGroup(ug.id)}>
                                                            <i className="bi bi-trash" style={{color: '#ef4444'}}/>
                                                        </button>
                                                    )}
                                                </div>
                                            </div>
                                        ))}
                                        {userGroups.length > 3 && (
                                            <>
                                                <button onClick={() => setShowAllUserGroups(!showAllUserGroups)}
                                                        style={{
                                                            display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 6,
                                                            padding: '8px', fontSize: 12, color: 'var(--accent)',
                                                            background: 'transparent', border: '1px dashed var(--border-2)',
                                                            borderRadius: 6, cursor: 'pointer', width: '100%',
                                                        }}>
                                                    <i className={`bi bi-chevron-${showAllUserGroups ? 'up' : 'down'}`}/>
                                                    {showAllUserGroups ? '收起' : `展开全部 (${userGroups.length})`}
                                                </button>
                                                {showAllUserGroups && userGroups.slice(3).map(ug => (
                                                    <div key={ug.id} style={{
                                                        display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                                        padding: '10px 14px', background: 'var(--surface-2)', borderRadius: 8,
                                                        border: '1px solid var(--border-2)',
                                                    }}>
                                                        <div>
                                                            <div style={{fontSize: 14, fontWeight: 500}}>{ug.name}</div>
                                                            <div style={{fontSize: 11, color: 'var(--text-3)'}}>
                                                                {ug.description || '无描述'} · {ug.member_count || 0} 个成员
                                                            </div>
                                                        </div>
                                                        <div style={{display: 'flex', gap: 6}}>
                                                            {canManageUserGroups && (
                                                                <button className="idc-btn"
                                                                        style={{padding: '2px 8px', fontSize: 12}}
                                                                        onClick={() => {
                                                                    setEditingUg(ug);
                                                                    setUgForm({name: ug.name, description: ug.description || '', member_ids: []});
                                                                    setCurrentUgId(ug.id);
                                                                    openUgMemberModal(ug.id);
                                                                }}>
                                                                    <i className="bi bi-pencil"/> 修改
                                                                </button>
                                                            )}
                                                            {canManageUserGroups && (
                                                                <button className="idc-btn"
                                                                        style={{padding: '2px 8px', fontSize: 12}}
                                                                        onClick={() => deleteUserGroup(ug.id)}>
                                                                    <i className="bi bi-trash" style={{color: '#ef4444'}}/>
                                                                </button>
                                                            )}
                                                        </div>
                                                    </div>
                                                ))}
                                            </>
                                        )}
                                    </div>
                                )}
                            </div>
                        </div>
                        <div className="modal-footer">
                            <button className="idc-btn" onClick={() => { setShowUserGroupModal(false); setShowAllUserGroups(false); }}>关闭</button>
                        </div>
                    </div>
                </div>
            )}

            {showUgMemberModal && (
                <div className="modal-overlay" onClick={e => e.stopPropagation()}>
                    <div className="modal-box" style={{maxWidth: 500, width: '90%'}} onClick={e => e.stopPropagation()}>
                        <div className="modal-accent"/>
                        <div className="modal-header">
                            <div className="modal-title-group">
                                <span className="modal-icon"><i className="bi bi-people-fill"/></span>
                                <h3 className="modal-title">{editingUg ? '编辑用户组' : '新建用户组'}</h3>
                            </div>
                            <button className="modal-close" onClick={() => { setShowUgMemberModal(false); setCurrentUgId(null); setUgMembers([]); setSelectedNewUsers([]); }}>&times;</button>
                        </div>
                        <div className="modal-body" style={{padding: 20}}>
                            <div style={{marginBottom: 16}}>
                                <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>组名称</label>
                                <input value={ugForm.name} onChange={e => setUgForm(p => ({...p, name: e.target.value}))}
                                       placeholder="输入用户组名称"
                                       style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface-2)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box'}}/>
                            </div>
                            <div style={{marginBottom: 16}}>
                                <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>描述</label>
                                <textarea value={ugForm.description} onChange={e => setUgForm(p => ({...p, description: e.target.value}))}
                                          placeholder="输入描述（可选）" rows={2}
                                          style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface-2)', color: 'var(--text)', fontSize: 14, boxSizing: 'border-box', resize: 'vertical'}}/>
                            </div>
                            <div>
                                <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 6}}>
                                    <label style={{fontSize: 13, fontWeight: 500}}>添加成员</label>
                                    {(() => {
                                        const available = allUsers.filter(u => !(ugMembers.some(m => m.id === u.id)));
                                        const allSelected = available.length > 0 && available.every(u => selectedNewUsers.includes(u.id));
                                        return available.length > 0 ? (
                                            <span onClick={() => {
                                                setSelectedNewUsers(allSelected ? [] : available.map(u => u.id));
                                            }} style={{fontSize: 12, color: 'var(--accent)', cursor: 'pointer'}}>
                                                {allSelected ? '取消全选' : '全选'}
                                            </span>
                                        ) : null;
                                    })()}
                                </div>
                                <div style={{border: '1px solid var(--border-2)', borderRadius: 6, maxHeight: 160, overflowY: 'auto', padding: 4}}>
                                    {allUsers.filter(u => !(ugMembers.some(m => m.id === u.id))).length === 0 ? (
                                        <div style={{textAlign: 'center', padding: 20, color: 'var(--text-3)', fontSize: 13}}>所有用户已是成员</div>
                                    ) : (
                                        allUsers.filter(u => !(ugMembers.some(m => m.id === u.id))).map(u => (
                                            <label key={u.id} style={{
                                                display: 'flex', alignItems: 'center', gap: 8,
                                                padding: '6px 8px', borderRadius: 4, cursor: 'pointer',
                                                background: selectedNewUsers.includes(u.id) ? 'var(--accent-bg)' : 'transparent',
                                            }}>
                                                <input type="checkbox" checked={selectedNewUsers.includes(u.id)}
                                                       onChange={e => {
                                                           setSelectedNewUsers(prev =>
                                                               e.target.checked ? [...prev, u.id] : prev.filter(id => id !== u.id)
                                                           );
                                                       }}/>
                                                <i className="bi bi-person-circle" style={{fontSize: 14}}/>
                                                <span style={{fontSize: 13}}>{u.username}</span>
                                            </label>
                                        ))
                                    )}
                                </div>
                            </div>
                            <div style={{fontSize: 13, fontWeight: 500, margin: '16px 0 8px'}}>
                                成员 ({ugMembers.length})
                            </div>
                            {ugMembers.length === 0 ? (
                                <div style={{textAlign: 'center', padding: 12, color: 'var(--text-3)', fontSize: 13}}>暂无成员</div>
                            ) : (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 4, maxHeight: 180, overflowY: 'auto'}}>
                                    {ugMembers.map(u => (
                                        <div key={u.id} style={{
                                            display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                            padding: '6px 10px', background: 'var(--surface-3)', borderRadius: 4,
                                        }}>
                                            <span style={{fontSize: 13}}><i className="bi bi-person-circle"/> {u.username}</span>
                                            {canManageUserGroups && (
                                                <button className="idc-btn" style={{padding: '1px 6px', fontSize: 11, color: '#ef4444'}}
                                                        onClick={() => removeUgMember(u.id)}>移除</button>
                                            )}
                                        </div>
                                    ))}
                                </div>
                            )}
                        </div>
                        <div className="modal-footer">
                            <button className="idc-btn" onClick={() => { setShowUgMemberModal(false); setCurrentUgId(null); setUgMembers([]); setSelectedNewUsers([]); }}>取消</button>
                            <button className="idc-btn" onClick={saveUserGroup}
                                    disabled={!ugForm.name.trim()}>
                                保存
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {showUserModal && (
                <div className="modal-overlay" onClick={e => e.stopPropagation()}>
                    <div className="modal-box" style={{maxWidth: 640, width: '90%'}} onClick={e => e.stopPropagation()}>
                        <div className="modal-accent"/>
                        <div className="modal-header">
                            <div className="modal-title-group">
                                <span className="modal-icon"><i className="bi bi-people"/></span>
                                <h3 className="modal-title">管理用户 - {groups.find(g => g.id === userGroupId)?.name || ''}</h3>
                            </div>
                            <button className="modal-close" onClick={() => setShowUserModal(false)}>&times;</button>
                        </div>
                        <div className="modal-body" style={{padding: 20, display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0}}>
                            {canManageUsers && (
                                <div style={{flexShrink: 0, marginBottom: 12}}>
                                    <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>添加用户</label>
                                    <div style={{display: 'flex', gap: 8}}>
                                        <select id="user-select" style={{
                                            flex: 1, padding: '8px 12px', borderRadius: 6,
                                            border: '1px solid var(--border-2)', background: 'var(--surface-2)', color: 'var(--text)', fontSize: 14,
                                        }} defaultValue="">
                                            <option value="" disabled>选择用户...</option>
                                            {allUsers.filter(u => !groupUsers.some(gu => gu.id === u.id)).map(u => (
                                                <option key={u.id} value={u.id}>{u.username}</option>
                                            ))}
                                        </select>
                                        <button className="idc-btn idc-btn-primary" onClick={() => {
                                            const sel = document.getElementById('user-select');
                                            if (sel.value) {
                                                addUsersToGroup([sel.value]);
                                                sel.value = '';
                                            }
                                        }}>添加</button>
                                    </div>
                                </div>
                            )}
                            <div style={{flexShrink: 0, fontSize: 13, fontWeight: 500, marginBottom: 8}}>
                                已绑定用户 ({groupUsers.length})
                            </div>
                            <div style={{flex: 1, overflowY: 'auto', minHeight: 0, maxHeight: 160}}>
                                {groupUsers.length === 0 ? (
                                    <div style={{textAlign: 'center', padding: 12, color: 'var(--text-3)', fontSize: 13}}>
                                        暂无绑定用户
                                    </div>
                                ) : (
                                    <div style={{display: 'flex', flexDirection: 'column', gap: 4}}>
                                        {groupUsers.map(u => (
                                            <div key={u.id} style={{
                                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                                padding: '6px 10px', background: 'var(--surface-3)', borderRadius: 4,
                                            }}>
                                                <span style={{fontSize: 13}}><i className="bi bi-person-circle"/> {u.username}</span>
                                                {canManageUsers && (
                                                    <button className="idc-btn" style={{padding: '1px 6px', fontSize: 11, color: '#ef4444'}}
                                                            onClick={() => removeUserFromGroup(u.id)}>移除</button>
                                                )}
                                            </div>
                                        ))}
                                    </div>
                                )}
                            </div>
                            {canManageUserGroups && (
                                <div style={{flexShrink: 0, borderTop: '1px solid var(--border-2)', margin: '12px 0', paddingTop: 12}}>
                                    <label style={{fontSize: 13, fontWeight: 500, marginBottom: 8, display: 'block'}}>
                                        用户组 <span style={{fontWeight: 400, color: 'var(--text-3)'}}>（勾选后该组所有成员自动获得模块访问权限）</span>
                                    </label>
                                    {userGroups.length === 0 ? (
                                        <div style={{fontSize: 12, color: 'var(--text-3)'}}>暂无用户组，请先在"用户组管理"中创建</div>
                                    ) : (
                                        <div style={{display: 'flex', flexDirection: 'column', gap: 4, maxHeight: 160, overflowY: 'auto'}}>
                                            {userGroups.map(ug => {
                                                const bound = groupUserGroups.some(b => b.id === ug.id);
                                                return (
                                                    <label key={ug.id} style={{
                                                        display: 'flex', alignItems: 'center', gap: 8,
                                                        padding: '6px 8px', borderRadius: 4, cursor: 'pointer',
                                                        background: bound ? 'var(--accent-bg)' : 'transparent',
                                                    }}>
                                                        <input type="checkbox" checked={bound}
                                                               onChange={e => toggleGroupUserGroup(ug.id, e.target.checked)}/>
                                                        <i className="bi bi-people-fill" style={{fontSize: 14}}/>
                                                        <span style={{fontSize: 13}}>{ug.name}</span>
                                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>{ug.member_count} 人</span>
                                                    </label>
                                                );
                                            })}
                                        </div>
                                    )}
                                </div>
                            )}
                        </div>
                        <div className="modal-footer">
                            <button className="idc-btn" onClick={() => setShowUserModal(false)}>关闭</button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
