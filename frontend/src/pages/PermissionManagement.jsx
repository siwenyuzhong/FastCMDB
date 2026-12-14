import React, {useState, useEffect, useCallback, useRef} from 'react';
import {Navigate, useNavigate, useSearchParams} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {loadConfig, getCmdbApiBase} from '../config';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';

const TABS = [
    {key: 'users', label: '用户管理', icon: 'bi bi-people'},
    {key: 'roles', label: '角色管理', icon: 'bi bi-shield-check'},
    {key: 'groups', label: '用户组', icon: 'bi bi-layers'},
    {key: 'data_scopes', label: '数据权限', icon: 'bi bi-shield-lock'},
    {key: 'permissions', label: '权限列表', icon: 'bi bi-shield-plus'},
];

async function apiRequest(base, path, options = {}) {
    const token = localStorage.getItem('promptflow_auth_token');
    const res = await fetch(`${base}/api${path}`, {
        headers: {
            'Content-Type': 'application/json',
            ...(token ? {Authorization: `Bearer ${token}`} : {}),
            ...options.headers,
        },
        ...options,
        body: options.body ? JSON.stringify(options.body) : undefined,
    });
    if (!res.ok) {
        const err = await res.json().catch(() => ({error: res.statusText}));
        if (res.status === 403) {
            console.warn(`⚠️ 权限不足: ${err.error || '无权限执行此操作'}`);
            return null;
        }
        throw new Error(err.error || '请求失败');
    }
    return res.json();
}

export default function PermissionManagement() {
    const navigate = useNavigate();
    const [searchParams, setSearchParams] = useSearchParams();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [cmdbBase, setCmdbBase] = useState('');
    const [activeTab, setActiveTab] = useState(searchParams.get('tab') || 'users');
    const [loading, setLoading] = useState(false);
    const [noPermission, setNoPermission] = useState(null);

    // Data states
    const [users, setUsers] = useState([]);
    const [roles, setRoles] = useState([]);
    const [groups, setGroups] = useState([]);
    const [permissions, setPermissions] = useState([]);
    const [resourcePerms, setResourcePerms] = useState([]);
    const [dataScopes, setDataScopes] = useState([]);
    const [models, setModels] = useState([]);

    // Selection
    const [selectedUser, setSelectedUser] = useState(null);
    const [selectedRole, setSelectedRole] = useState(null);
    const [selectedGroup, setSelectedGroup] = useState(null);
    const [dataScopeSubTab, setDataScopeSubTab] = useState(() => {
        const saved = localStorage.getItem('cmdb_data_scope_subtab');
        return saved === 'instance_perms' ? 'instance_perms' : 'scopes';
    }); // 'scopes' | 'instance_perms'
    const [rpPage, setRpPage] = useState(1);
    const [rpPageSize, setRpPageSize] = useState(10);
    const [rpSearch, setRpSearch] = useState('');
    const [selectedRpIds, setSelectedRpIds] = useState([]);

    // Role detail
    const [rolePerms, setRolePerms] = useState([]);
    // Group detail
    const [groupMembers, setGroupMembers] = useState([]);
    const [groupRoles, setGroupRoles] = useState([]);
    // User detail
    const [userRoles, setUserRoles] = useState([]);
    const [userPerms, setUserPerms] = useState([]);
    const [userDirectPerms, setUserDirectPerms] = useState([]);
    const [userPermSearch, setUserPermSearch] = useState('');
    // 直接授权弹窗（草稿模式：确定才提交）
    const [showDirectPermModal, setShowDirectPermModal] = useState(false);
    const [directDraft, setDirectDraft] = useState([]);

    // Modals
    const [showRoleForm, setShowRoleForm] = useState(false);
    const [showGroupForm, setShowGroupForm] = useState(false);
    const [showResourcePermForm, setShowResourcePermForm] = useState(false);
    const [showDataScopeForm, setShowDataScopeForm] = useState(false);
    const [showGroupMemberForm, setShowGroupMemberForm] = useState(false);
    const [showUserForm, setShowUserForm] = useState(false);
    const [showPasswordForm, setShowPasswordForm] = useState(false);
    const [passwordUser, setPasswordUser] = useState(null);
    const [newPassword, setNewPassword] = useState('');

    const [formData, setFormData] = useState({name: '', description: ''});
    const [userForm, setUserForm] = useState({username: '', password: ''});
    const [dataScopeForm, setDataScopeForm] = useState({
        id: '', name: '', description: '', model_id: '',
        user_id: '', group_id: '', role_id: '',
        scope_type: 'self', custom_filter: '', enabled: true,
    });
    const [resourceForm, setResourceForm] = useState({
        resource_type: 'model_instance', resource_id: '', user_id: '', group_id: '',
        role_id: '', permission_codes: ['read'], effect: 'allow',
    });
    const [permSearch, setPermSearch] = useState('');
    const [permDropdownOpen, setPermDropdownOpen] = useState(false);
    const permSelectRef = useRef(null);

    useEffect(() => {
        if (!permDropdownOpen) return;
        const onDocClick = (e) => {
            if (permSelectRef.current && permSelectRef.current.contains(e.target)) return;
            setPermDropdownOpen(false);
        };
        document.addEventListener('mousedown', onDocClick);
        return () => document.removeEventListener('mousedown', onDocClick);
    }, [permDropdownOpen]);

    // User search
    const [userSearch, setUserSearch] = useState('');
    // Role search
    const [roleSearch, setRoleSearch] = useState('');
    // Role permission search
    const [rolePermSearch, setRolePermSearch] = useState('');
    // Permission definitions tab search
    const [permDefSearch, setPermDefSearch] = useState('');

    useEffect(() => {
        loadConfig().then(() => setCmdbBase(getCmdbApiBase()));
    }, []);

    const fetchUsers = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const data = await apiRequest(cmdbBase, '/users');
            setUsers(Array.isArray(data) ? data : []);
        } catch (e) {
            console.error(e);
        }
    }, [cmdbBase]);

    const fetchRoles = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const data = await apiRequest(cmdbBase, '/roles');
            setRoles(Array.isArray(data) ? data : []);
        } catch (e) {
            console.error(e);
        }
    }, [cmdbBase]);

    const fetchGroups = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const data = await apiRequest(cmdbBase, '/user-groups');
            setGroups(Array.isArray(data) ? data : (data?.items || []));
        } catch (e) {
            console.error(e);
        }
    }, [cmdbBase]);

    const fetchPermissions = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const data = await apiRequest(cmdbBase, '/permissions');
            setPermissions(Array.isArray(data) ? data : []);
        } catch (e) {
            console.error(e);
        }
    }, [cmdbBase]);

    const fetchResourcePerms = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const data = await apiRequest(cmdbBase, '/resource-permissions');
            setResourcePerms(Array.isArray(data) ? data : []);
        } catch (e) {
            console.error(e);
        }
    }, [cmdbBase]);

    const fetchDataScopes = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const data = await apiRequest(cmdbBase, '/data-scopes');
            setDataScopes(Array.isArray(data) ? data : []);
        } catch (e) {
            console.error(e);
        }
    }, [cmdbBase]);

    const fetchModels = useCallback(async () => {
        if (!cmdbBase) return;
        try {
            const data = await apiRequest(cmdbBase, '/models?per_page=1000');
            setModels(Array.isArray(data) ? data : (data?.data || data?.items || []));
        } catch (e) {
            console.error(e);
        }
    }, [cmdbBase]);

    useEffect(() => {
        if (!cmdbBase) return;
        (async () => {
            const token = localStorage.getItem('promptflow_auth_token');
            try {
                const check = await fetch(`${cmdbBase}/api/check-permission?resource_type=permission&resource_id=*&permission=permission:manage`, {
                    headers: token ? {Authorization: `Bearer ${token}`} : {},
                });
                const result = await check.json();
                if (!result.allowed) {
                    setNoPermission(true);
                    return;
                }
            } catch {
                setNoPermission(true);
                return;
            }
            setNoPermission(false);
            fetchUsers();
            fetchRoles();
            fetchGroups();
            fetchPermissions();
            fetchResourcePerms();
            fetchDataScopes();
            fetchModels();
        })();
    }, [cmdbBase, fetchUsers, fetchRoles, fetchGroups, fetchPermissions, fetchResourcePerms, fetchDataScopes, fetchModels]);

    // User detail
    const selectUser = async (u) => {
        setSelectedUser(u);
        setUserPermSearch('');
        try {
            const [rolesData, permsData, directData] = await Promise.all([
                apiRequest(cmdbBase, `/users/${u.id}/roles`),
                apiRequest(cmdbBase, `/users/${u.id}/permissions`),
                apiRequest(cmdbBase, `/users/${u.id}/direct-permissions`),
            ]);
            setUserRoles(Array.isArray(rolesData) ? rolesData : []);
            setUserPerms(Array.isArray(permsData) ? permsData : []);
            setUserDirectPerms(Array.isArray(directData) ? directData : []);
        } catch (e) {
            console.error(e);
        }
    };

    // 已被角色/用户组覆盖的权限点 id 集合：
    // 优先用后端 sources 标注；若后端未返回 sources（旧版接口），降级用"有效权限 − 直接授权"近似
    const roleGroupCoveredIds = () => {
        const hasSrc = userPerms.some(p => Array.isArray(p.sources) && p.sources.length > 0);
        return new Set(userPerms
            .filter(p => hasSrc
                ? (p.sources || []).some(s => s === 'role' || s === 'group')
                : !userDirectPerms.some(dp => dp.id === p.id))
            .map(p => p.id));
    };

    const openDirectPermModal = () => {
        setDirectDraft(userDirectPerms.map(p => p.id));
        setUserPermSearch('');
        setShowDirectPermModal(true);
    };

    const saveDirectPerms = async () => {
        if (!selectedUser) return;
        try {
            await apiRequest(cmdbBase, `/users/${selectedUser.id}/direct-permissions`, {
                method: 'POST',
                body: {permission_ids: directDraft},
            });
            setShowDirectPermModal(false);
            selectUser(selectedUser);
        } catch (e) {
            alert(e.message);
        }
    };

    // Role detail
    const selectRole = async (r) => {
        setSelectedRole(r);
        try {
            const data = await apiRequest(cmdbBase, `/roles/${r.id}/permissions`);
            setRolePerms(Array.isArray(data) ? data : []);
        } catch (e) {
            console.error(e);
        }
    };

    // Group detail
    const selectGroup = async (g) => {
        setSelectedGroup(g);
        try {
            const [members, roles] = await Promise.all([
                apiRequest(cmdbBase, `/user-groups/${g.id}/members`),
                apiRequest(cmdbBase, `/user-groups/${g.id}/roles`),
            ]);
            setGroupMembers(Array.isArray(members) ? members : []);
            setGroupRoles(Array.isArray(roles) ? roles : []);
        } catch (e) {
            console.error(e);
        }
    };

    const handleCreateUser = async () => {
        if (!userForm.username || !userForm.password) {
            alert('请输入用户名和密码');
            return;
        }
        try {
            await apiRequest(cmdbBase, '/users', {
                method: 'POST',
                body: userForm,
            });
            setShowUserForm(false);
            setUserForm({username: '', password: ''});
            fetchUsers();
        } catch (e) {
            alert(e.message || '创建用户失败');
        }
    };

    const handleDeleteUser = async (u) => {
        if (!confirm(`确定要删除用户「${u.username}」吗？其脚本、工作流、AI 对话等资产将转移给 system 用户保留，权限绑定将被清除。`)) return;
        try {
            await apiRequest(cmdbBase, `/users/${u.id}`, {method: 'DELETE'});
            if (selectedUser?.id === u.id) setSelectedUser(null);
            fetchUsers();
        } catch (e) {
            alert(e.message || '删除用户失败');
        }
    };

    const handleToggleUserDisabled = async (u) => {
        const newDisabled = !u.is_disabled;
        const action = newDisabled ? '禁用' : '启用';
        if (!confirm(`确定要${action}用户「${u.username}」吗？`)) return;
        try {
            await apiRequest(cmdbBase, `/users/${u.id}/disable`, {
                method: 'PATCH',
                body: {is_disabled: newDisabled},
            });
            fetchUsers();
        } catch (e) {
            alert(e.message || `${action}用户失败`);
        }
    };

    const handleChangePassword = async () => {
        if (!newPassword) {
            alert('请输入新密码');
            return;
        }
        if (newPassword.length < 6) {
            alert('密码长度不能少于6位');
            return;
        }
        try {
            await apiRequest(cmdbBase, `/users/${passwordUser.id}/password`, {
                method: 'PUT',
                body: {password: newPassword},
            });
            setShowPasswordForm(false);
            setPasswordUser(null);
            setNewPassword('');
            alert('密码修改成功');
        } catch (e) {
            alert(e.message || '修改密码失败');
        }
    };

    const handleLogout = async () => logout();

    if (!user) return <Navigate to="/login" replace/>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="权限管理"
                    subtitle="权限管理"
                    brandIcon="bi bi-shield-lock"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat workflow-list-page task-page model-instance-page"
                     style={{display: 'flex', flexDirection: 'column'}}>
                    <div className="loading-container">
                        <div className="loading-spinner"></div>
                        <p>加载中...</p>
                    </div>
                </div>
            </div>
        );
    }

    const filteredUsers = users.filter(u =>
        u.username.toLowerCase().includes(userSearch.toLowerCase())
    );

    const filteredRoles = roles.filter(r =>
        (r.name && r.name.toLowerCase().includes(roleSearch.toLowerCase())) ||
        (r.description && r.description.toLowerCase().includes(roleSearch.toLowerCase()))
    );

    const permGrouped = {};
    permissions.forEach(p => {
        if (!permGrouped[p.resource_type]) permGrouped[p.resource_type] = [];
        permGrouped[p.resource_type].push(p);
    });

    if (noPermission) {
        return (
            <NoPermissionPage
                title="权限管理"
                subtitle="权限管理"
                brandIcon="bi bi-shield-lock"
                message="您没有访问权限管理的权限，请联系管理员"
                returnPath="/platform-config"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
        );
    }
    const filteredPerms = resourcePerms.filter(rp => {
        if (!rpSearch.trim()) return true;
        const kw = rpSearch.trim().toLowerCase();
        const modelName = (rp.model_name || '').toLowerCase();
        const instanceTitle = (rp.instance_title || '').toLowerCase();
        const subjName = rp.user_id
            ? (users.find(u => u.id === rp.user_id)?.username || rp.user_id)
            : rp.group_id
                ? (groups.find(g => g.id === rp.group_id)?.name || rp.group_id)
                : rp.role_id
                    ? (roles.find(r => r.id === rp.role_id)?.name || rp.role_id)
                    : '所有';
        const subject = `${subjName} ${rp.user_id || ''} ${rp.group_id || ''} ${rp.role_id || ''}`.toLowerCase();
        return (rp.resource_type || '').toLowerCase().includes(kw)
            || (rp.resource_id || '').toLowerCase().includes(kw)
            || (rp.permission_code || '').toLowerCase().includes(kw)
            || modelName.includes(kw)
            || instanceTitle.includes(kw)
            || subject.includes(kw);
    });

    const handleBatchDeleteRp = async () => {
        if (selectedRpIds.length === 0) return;
        if (!window.confirm(`确定删除选中的 ${selectedRpIds.length} 条实例授权？`)) return;
        try {
            for (const id of selectedRpIds) {
                await apiRequest(cmdbBase, `/resource-permissions/${id}`, {method: 'DELETE'});
            }
            setSelectedRpIds([]);
            setRpPage(1);
            fetchResourcePerms();
        } catch (e) {
            alert(e.message);
        }
    };

    const pageRpIds = filteredPerms.slice((rpPage - 1) * rpPageSize, rpPage * rpPageSize).map(rp => rp.id);
    const allPageSelected = pageRpIds.length > 0 && pageRpIds.every(id => selectedRpIds.includes(id));
    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="权限管理"
                subtitle="权限管理"
                brandIcon="bi bi-shield-lock"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content wrap-flat workflow-list-page task-page model-instance-page"
                 style={{display: 'flex', flexDirection: 'column'}}>
                <div style={{
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    padding: 24,
                    flex: 1,
                    display: 'flex',
                    flexDirection: 'column',
                    minHeight: 0,
                }}>
                    <div style={{
                        display: 'flex',
                        justifyContent: 'space-between',
                        alignItems: 'center',
                        marginBottom: 16,
                        flexShrink: 0
                    }}>
                        <div style={{fontSize: 13, color: 'var(--text-3)'}}>
                            {activeTab === 'users' && `${users.length} 个用户`}
                            {activeTab === 'roles' && `${roles.length} 个角色`}
                            {activeTab === 'groups' && `${groups.length} 个用户组`}
                            {activeTab === 'data_scopes' && `${dataScopes.length} 条数据权限策略 · ${resourcePerms.length} 条实例授权`}
                            {activeTab === 'permissions' && `${permissions.length} 个权限`}
                        </div>
                    </div>
                    {/* Tabs */}
                    <div style={{
                        display: 'flex',
                        gap: 2,
                        marginBottom: 20,
                        borderBottom: '1px solid var(--border-2)',
                        flexShrink: 0
                    }}>
                        {TABS.map(tab => (
                            <button key={tab.key}
                                    onClick={() => {
                                        setActiveTab(tab.key);
                                        setSelectedUser(null);
                                        setSelectedRole(null);
                                        setSelectedGroup(null);
                                        setSearchParams({tab: tab.key});
                                    }}
                                    style={{
                                        padding: '10px 18px', fontSize: 14, cursor: 'pointer',
                                        background: 'transparent',
                                        color: activeTab === tab.key ? 'var(--text)' : 'var(--text-2)',
                                        border: 'none',
                                        borderBottom: activeTab === tab.key ? '2px solid #1d4ed8' : '2px solid transparent',
                                        display: 'flex', alignItems: 'center', gap: 6,
                                        fontWeight: activeTab === tab.key ? 600 : 400,
                                        transition: 'all 0.15s',
                                    }}
                                    onMouseEnter={e => {
                                        if (activeTab !== tab.key) e.currentTarget.style.color = 'var(--text)';
                                    }}
                                    onMouseLeave={e => {
                                        if (activeTab !== tab.key) e.currentTarget.style.color = 'var(--text-2)';
                                    }}
                            >
                                <i className={tab.icon}/> {tab.label}
                            </button>
                        ))}
                    </div>
                    <div style={{flex: 1, overflow: 'hidden', minHeight: 0, display: 'flex', flexDirection: 'column'}}>

                        {/* Users Tab */}
                        {activeTab === 'users' && (
                            <div style={{display: 'flex', gap: 20, flex: 1, minHeight: 0, overflow: 'hidden'}}>
                                <div style={{
                                    flex: '0 0 320px', display: 'flex', flexDirection: 'column',
                                    border: '1px solid var(--border-2)', borderRadius: 10,
                                    background: 'var(--surface)', overflow: 'hidden',
                                }}>
                                    <div style={{
                                        padding: '12px 14px',
                                        borderBottom: '1px solid var(--border-2)',
                                        fontSize: 13,
                                        fontWeight: 600,
                                        color: 'var(--text-2)',
                                        display: 'flex',
                                        alignItems: 'center',
                                        justifyContent: 'space-between',
                                    }}>
                                        <span><i className="bi bi-people"/> 用户列表 · {users.length}</span>
                                        <button className="btn btn-default" onClick={() => setShowUserForm(true)} style={{fontSize: 12, padding: '4px 10px'}}>
                                            <i className="bi bi-plus-lg"/> 新建
                                        </button>
                                    </div>
                                    <div style={{padding: '10px 14px'}}>
                                        <input
                                            placeholder="搜索用户..."
                                            value={userSearch} onChange={e => setUserSearch(e.target.value)}
                                            style={{
                                                width: '100%', padding: '8px 12px', borderRadius: 6,
                                                border: '1px solid var(--border-2)', background: 'var(--surface-2)',
                                                color: 'var(--text)', fontSize: 14, boxSizing: 'border-box',
                                            }}
                                        />
                                    </div>
                                    <div style={{
                                        flex: 1,
                                        overflowY: 'auto',
                                        padding: '0 8px 8px',
                                        display: 'flex',
                                        flexDirection: 'column',
                                        gap: 2
                                    }}>
                                        {filteredUsers.map(u => (
                                            <div key={u.id}
                                                 onClick={() => selectUser(u)}
                                                 style={{
                                                     padding: '9px 12px', borderRadius: 6, cursor: 'pointer',
                                                     background: selectedUser?.id === u.id ? 'var(--accent-bg)' : 'transparent',
                                                     color: selectedUser?.id === u.id ? 'var(--accent)' : 'var(--text)',
                                                     boxShadow: selectedUser?.id === u.id ? 'inset 3px 0 0 var(--accent)' : 'none',
                                                     fontWeight: selectedUser?.id === u.id ? 600 : 400,
                                                     display: 'flex', alignItems: 'center', gap: 8, fontSize: 14,
                                                     opacity: u.is_disabled ? 0.5 : 1,
                                                 }}>
                                                <i className="bi bi-person-circle"/>
                                                <span style={{flex: 1}}>{u.username}</span>
                                                {u.is_disabled && (
                                                    <span style={{fontSize: 10, padding: '1px 6px', borderRadius: 4, background: '#ef444420', color: '#ef4444'}}>
                                                        已禁用
                                                    </span>
                                                )}
                                                {u.id !== 'admin' && u.id !== 'system' && (
                                                    <div style={{display: 'flex', gap: 2}} onClick={e => e.stopPropagation()}>
                                                        <button
                                                            onClick={() => handleToggleUserDisabled(u)}
                                                            title={u.is_disabled ? '启用' : '禁用'}
                                                            style={{
                                                                padding: '2px 6px', fontSize: 11, cursor: 'pointer',
                                                                border: 'none', borderRadius: 4,
                                                                background: u.is_disabled ? '#22c55e20' : '#f9731620',
                                                                color: u.is_disabled ? '#22c55e' : '#f97316',
                                                            }}>
                                                            <i className={`bi ${u.is_disabled ? 'bi-unlock' : 'bi-lock'}`}/>
                                                        </button>
                                                        <button
                                                            onClick={() => {
                                                                setPasswordUser(u);
                                                                setNewPassword('');
                                                                setShowPasswordForm(true);
                                                            }}
                                                            title="修改密码"
                                                            style={{
                                                                padding: '2px 6px', fontSize: 11, cursor: 'pointer',
                                                                border: 'none', borderRadius: 4,
                                                                background: '#3b82f620', color: '#3b82f6',
                                                            }}>
                                                            <i className="bi bi-key"/>
                                                        </button>
                                                        <button
                                                            onClick={() => handleDeleteUser(u)}
                                                            title="删除"
                                                            style={{
                                                                padding: '2px 6px', fontSize: 11, cursor: 'pointer',
                                                                border: 'none', borderRadius: 4,
                                                                background: '#ef444420', color: '#ef4444',
                                                            }}>
                                                            <i className="bi bi-trash"/>
                                                        </button>
                                                    </div>
                                                )}
                                            </div>
                                        ))}
                                        {filteredUsers.length === 0 && (
                                            <div style={{
                                                color: 'var(--text-3)',
                                                padding: 20,
                                                textAlign: 'center'
                                            }}>暂无用户</div>
                                        )}
                                    </div>
                                </div>

                                <div style={{flex: 1, overflowY: 'auto'}}>
                                    {selectedUser ? (
                                        <div style={{
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 10,
                                            background: 'var(--surface)',
                                            padding: 24
                                        }}>
                                            <h3 style={{
                                                margin: '0 0 20px',
                                                fontSize: 18,
                                                display: 'flex',
                                                alignItems: 'center',
                                                gap: 8
                                            }}>
                                                <i className="bi bi-person-circle"/> {selectedUser.username}
                                            </h3>

                                            <div style={{marginBottom: 24}}>
                                                <div style={{
                                                    display: 'flex',
                                                    justifyContent: 'space-between',
                                                    alignItems: 'center',
                                                    marginBottom: 12
                                                }}>
                                                    <span style={{fontSize: 14, fontWeight: 600}}>已分配角色</span>
                                                    <button className="btn btn-default" onClick={async () => {
                                                        const allRoleIds = roles.map(r => r.id);
                                                        try {
                                                            await apiRequest(cmdbBase, `/users/${selectedUser.id}/roles`, {
                                                                method: 'POST',
                                                                body: {role_ids: allRoleIds},
                                                            });
                                                            selectUser(selectedUser);
                                                        } catch (e) {
                                                            alert(e.message);
                                                        }
                                                    }} style={{fontSize: 12}}><i className="bi bi-check-all"/> 全选
                                                    </button>
                                                </div>
                                                <div style={{display: 'flex', flexWrap: 'wrap', gap: 6}}>
                                                    {roles.map(r => {
                                                        const assigned = userRoles.some(ur => ur.id === r.id);
                                                        return (
                                                            <div key={r.id}
                                                                 onClick={async () => {
                                                                     const newIds = assigned
                                                                         ? userRoles.filter(ur => ur.id !== r.id).map(ur => ur.id)
                                                                         : [...userRoles.map(ur => ur.id), r.id];
                                                                     try {
                                                                         await apiRequest(cmdbBase, `/users/${selectedUser.id}/roles`, {
                                                                             method: 'POST',
                                                                             body: {role_ids: newIds},
                                                                         });
                                                                         selectUser(selectedUser);
                                                                     } catch (e) {
                                                                         alert(e.message);
                                                                     }
                                                                 }}
                                                                 style={{
                                                                     padding: '6px 14px',
                                                                     borderRadius: 20,
                                                                     cursor: 'pointer',
                                                                     fontSize: 13,
                                                                     border: '1px solid var(--border-2)',
                                                                     background: assigned ? 'var(--accent)' : 'var(--surface-2)',
                                                                     color: assigned ? '#fff' : 'var(--text)',
                                                                 }}>
                                                                {assigned ? '✓ ' : ''}{r.name}
                                                            </div>
                                                        );
                                                    })}
                                                </div>
                                            </div>

                                            <div style={{marginBottom: 24, display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap'}}>
                                                <span style={{fontSize: 14, fontWeight: 600}}>
                                                    直接分配权限点
                                                    <span style={{fontWeight: 400, fontSize: 12, color: 'var(--text-3)', marginLeft: 8}}>不经过角色，单独授予；弹窗内全选自动跳过已被角色/用户组覆盖的权限点</span>
                                                </span>
                                                <div style={{display: 'flex', gap: 10, alignItems: 'center'}}>
                                                    <span style={{fontSize: 12, color: userDirectPerms.length ? 'var(--accent)' : 'var(--text-3)'}}>
                                                        {userDirectPerms.length ? `已单独授权 ${userDirectPerms.length} 项` : '未单独授权'}
                                                    </span>
                                                    <button className="btn btn-default" onClick={openDirectPermModal} style={{fontSize: 12}}>
                                                        <i className="bi bi-pencil-square"/> 编辑授权
                                                    </button>
                                                </div>
                                            </div>

                                            <div>
                                                <span style={{
                                                    fontSize: 14,
                                                    fontWeight: 600,
                                                    marginBottom: 12,
                                                    display: 'block'
                                                }}>有效权限<span style={{fontWeight: 400, fontSize: 12, color: 'var(--text-3)', marginLeft: 8}}>角色 ∪ 用户组 ∪ 直接授权，合并去重；<span style={{color: 'var(--accent)'}}>蓝色</span> 为直接授权项</span></span>
                                                <div style={{display: 'flex', flexWrap: 'wrap', gap: 6}}>
                                                    {userPerms.map(p => {
                                                        const hasSources = Array.isArray(p.sources) && p.sources.length > 0;
                                                        const direct = hasSources
                                                            ? (p.sources || []).includes('direct')
                                                            : userDirectPerms.some(dp => dp.id === p.id);
                                                        const srcLabel = hasSources
                                                            ? p.sources.map(s => ({role: '角色', group: '用户组', direct: '直接授权'})[s] || s).join('+')
                                                            : (direct ? '直接授权' : '角色/用户组');
                                                        return (
                                                            <span key={p.id}
                                                                  title={`来自：${srcLabel}`}
                                                                  style={{
                                                            padding: '4px 10px',
                                                            borderRadius: 4,
                                                            fontSize: 12,
                                                            background: direct ? 'var(--accent)' : 'var(--surface-2)',
                                                            border: '1px solid var(--border-2)',
                                                            color: direct ? '#fff' : 'var(--text-2)',
                                                        }}>{direct ? '⚡ ' : ''}{p.code}</span>
                                                        );
                                                    })}
                                                    {userPerms.length === 0 && (
                                                        <span style={{
                                                            color: 'var(--text-3)',
                                                            fontSize: 13
                                                        }}>暂无权限</span>
                                                    )}
                                                </div>
                                            </div>
                                        </div>
                                    ) : (
                                        <div style={{
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 10,
                                            background: 'var(--surface)',
                                            color: 'var(--text-3)',
                                            textAlign: 'center',
                                            padding: 60
                                        }}>
                                            <i className="bi bi-person" style={{fontSize: 48}}/><br/>
                                            请选择一个用户查看详情
                                        </div>
                                    )}
                                </div>
                            </div>
                        )}

                        {/* Roles Tab */}
                        {activeTab === 'roles' && (
                            <div style={{display: 'flex', gap: 20, flex: 1, minHeight: 0, overflow: 'hidden'}}>
                                <div style={{
                                    flex: '0 0 280px', display: 'flex', flexDirection: 'column',
                                    border: '1px solid var(--border-2)', borderRadius: 10,
                                    background: 'var(--surface)', overflow: 'hidden',
                                }}>
                                    <div style={{
                                        padding: '12px 14px',
                                        borderBottom: '1px solid var(--border-2)',
                                        display: 'flex',
                                        justifyContent: 'space-between',
                                        alignItems: 'center'
                                    }}>
                                <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text-2)'}}>
                                    <i className="bi bi-shield-check"/> 角色列表 · {roles.length}
                                </span>
                                        <button className="btn btn-default" onClick={() => {
                                            setFormData({name: '', description: ''});
                                            setShowRoleForm(true);
                                        }} style={{fontSize: 12, padding: '4px 10px'}}><i
                                            className="bi bi-plus-circle"/> 新建
                                        </button>
                                    </div>
                                    <div style={{padding: '8px 10px', borderBottom: '1px solid var(--border-2)'}}>
                                        <input
                                            placeholder="搜索角色..."
                                            value={roleSearch}
                                            onChange={e => setRoleSearch(e.target.value)}
                                            style={{
                                                width: '100%',
                                                padding: '6px 10px',
                                                borderRadius: 6,
                                                border: '1px solid var(--border-2)',
                                                background: 'var(--surface-2)',
                                                color: 'var(--text)',
                                                fontSize: 13,
                                                boxSizing: 'border-box',
                                            }}
                                        />
                                    </div>
                                    <div style={{
                                        flex: 1,
                                        overflowY: 'auto',
                                        padding: '8px',
                                        display: 'flex',
                                        flexDirection: 'column',
                                        gap: 2
                                    }}>
                                        {filteredRoles.map(r => (
                                            <div key={r.id}
                                                 onClick={() => selectRole(r)}
                                                 style={{
                                                     padding: '9px 12px',
                                                     borderRadius: 6,
                                                     cursor: 'pointer',
                                                     background: selectedRole?.id === r.id ? 'var(--accent)' : 'transparent',
                                                     color: selectedRole?.id === r.id ? '#fff' : 'var(--text)',
                                                     display: 'flex',
                                                     alignItems: 'center',
                                                     justifyContent: 'space-between',
                                                     fontSize: 14,
                                                 }}>
                                                <span><i className="bi bi-shield-check"/> {r.name}</span>
                                                {r.is_system && <span style={{fontSize: 11, opacity: 0.6}}>系统</span>}
                                            </div>
                                        ))}
                                        {filteredRoles.length === 0 && (
                                            <div style={{textAlign: 'center', color: 'var(--text-3)', padding: '16px 0', fontSize: 13}}>
                                                未找到匹配角色
                                            </div>
                                        )}
                                    </div>
                                </div>

                                <div style={{flex: 1, overflowY: 'auto'}}>
                                    {selectedRole ? (
                                        <div style={{
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 10,
                                            background: 'var(--surface)',
                                            padding: 24
                                        }}>
                                            <div style={{
                                                display: 'flex',
                                                justifyContent: 'space-between',
                                                alignItems: 'center',
                                                marginBottom: 12
                                            }}>
                                                <h3 style={{
                                                    margin: 0,
                                                    fontSize: 18,
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 8
                                                }}>
                                                    <i className="bi bi-shield-check"/> {selectedRole.name}
                                                    {selectedRole.is_system && <span style={{
                                                        fontSize: 12, marginLeft: 4, padding: '2px 8px',
                                                        borderRadius: 4, background: 'var(--surface-2)',
                                                        color: 'var(--text-3)',
                                                    }}>系统角色</span>}
                                                </h3>
                                                <div style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                                                    <div style={{position: 'relative', width: 200}}>
                                                        <i className="bi bi-search" style={{
                                                            position: 'absolute',
                                                            left: 10,
                                                            top: '50%',
                                                            transform: 'translateY(-50%)',
                                                            color: 'var(--text-3)',
                                                            fontSize: 12,
                                                            pointerEvents: 'none'
                                                        }}/>
                                                        <input
                                                            type="text"
                                                            placeholder="搜索权限..."
                                                            value={rolePermSearch}
                                                            onChange={e => setRolePermSearch(e.target.value)}
                                                            style={{
                                                                width: '100%',
                                                                padding: '6px 26px 6px 28px',
                                                                fontSize: 12,
                                                                borderRadius: 6,
                                                                border: '1px solid var(--border-2)',
                                                                background: 'var(--surface-2)',
                                                                color: 'var(--text)',
                                                                outline: 'none',
                                                                boxSizing: 'border-box'
                                                            }}
                                                        />
                                                        {rolePermSearch && (
                                                            <i
                                                                className="bi bi-x-circle-fill"
                                                                style={{
                                                                    position: 'absolute',
                                                                    right: 8,
                                                                    top: '50%',
                                                                    transform: 'translateY(-50%)',
                                                                    color: 'var(--text-3)',
                                                                    fontSize: 12,
                                                                    cursor: 'pointer'
                                                                }}
                                                                onClick={() => setRolePermSearch('')}
                                                            />
                                                        )}
                                                    </div>
                                                    <button className="btn btn-default" onClick={async () => {
                                                        const allPermIds = permissions.map(p => p.id);
                                                        try {
                                                             await apiRequest(cmdbBase, `/roles/${selectedRole.id}/permissions`, {
                                                                 method: 'POST',
                                                                 body: {permission_ids: allPermIds},
                                                             });
                                                             selectRole(selectedRole);
                                                         } catch (e) {
                                                             alert(e.message);
                                                         }
                                                     }} style={{fontSize: 12}}><i className="bi bi-check-all"/> 全选
                                                     </button>
                                                     {!selectedRole.is_system && (
                                                         <button className="btn" style={{color: '#ef4444'}}
                                                                 onClick={async () => {
                                                                     if (!window.confirm(`确定删除角色"${selectedRole.name}"？`)) return;
                                                                     try {
                                                                         await apiRequest(cmdbBase, `/roles/${selectedRole.id}`, {method: 'DELETE'});
                                                                         setSelectedRole(null);
                                                                         fetchRoles();
                                                                     } catch (e) {
                                                                         alert(e.message);
                                                                     }
                                                                 }}>
                                                             <i className="bi bi-trash"/> 删除
                                                         </button>
                                                     )}
                                                 </div>
                                             </div>

                                             <p style={{
                                                 color: 'var(--text-3)',
                                                 fontSize: 13,
                                                 marginBottom: 20,
                                                 paddingBottom: 16,
                                                 borderBottom: '1px solid var(--border-2)'
                                             }}>
                                                 {selectedRole.description || '暂无描述'}
                                             </p>

                                             <span style={{
                                                 fontSize: 14,
                                                 fontWeight: 600,
                                                 marginBottom: 12,
                                                 display: 'block'
                                             }}>权限列表</span>
                                             {(() => {
                                                 const q = rolePermSearch.trim().toLowerCase();
                                                 let totalMatched = 0;
                                                 const elements = Object.entries(permGrouped).map(([resourceType, perms]) => {
                                                     const filtered = q ? perms.filter(p =>
                                                         (p.name && p.name.toLowerCase().includes(q)) ||
                                                         (p.code && p.code.toLowerCase().includes(q)) ||
                                                         (p.action && p.action.toLowerCase().includes(q)) ||
                                                         (p.group_name && p.group_name.toLowerCase().includes(q)) ||
                                                         (resourceType && resourceType.toLowerCase().includes(q))
                                                     ) : perms;

                                                     if (filtered.length === 0) return null;
                                                     totalMatched += filtered.length;

                                                     return (
                                                         <div key={resourceType} style={{marginBottom: 16}}>
                                                             <div style={{
                                                                 fontSize: 13, fontWeight: 600, marginBottom: 8,
                                                                 color: 'var(--text-2)', textTransform: 'capitalize',
                                                             }}>{perms[0]?.group_name || resourceType}</div>
                                                             <div style={{display: 'flex', flexWrap: 'wrap', gap: 6}}>
                                                                 {filtered.map(p => {
                                                                     const assigned = rolePerms.some(rp => rp.id === p.id);
                                                                     return (
                                                                         <div key={p.id}
                                                                              onClick={async () => {
                                                                                  const newIds = assigned
                                                                                      ? rolePerms.filter(rp => rp.id !== p.id).map(rp => rp.id)
                                                                                      : [...rolePerms.map(rp => rp.id), p.id];
                                                                                  try {
                                                                                      await apiRequest(cmdbBase, `/roles/${selectedRole.id}/permissions`, {
                                                                                          method: 'POST',
                                                                                          body: {permission_ids: newIds},
                                                                                      });
                                                                                      selectRole(selectedRole);
                                                                                  } catch (e) {
                                                                                      alert(e.message);
                                                                                  }
                                                                              }}
                                                                              style={{
                                                                                  padding: '4px 12px',
                                                                                  borderRadius: 14,
                                                                                  cursor: 'pointer',
                                                                                  fontSize: 12,
                                                                                  border: '1px solid var(--border-2)',
                                                                                  background: assigned ? 'var(--accent)' : 'var(--surface-2)',
                                                                                  color: assigned ? '#fff' : 'var(--text)',
                                                                              }}>
                                                                             {assigned ? '✓ ' : ''}{p.action || p.code}
                                                                             <span style={{opacity: 0.7, marginLeft: 2}}>{p.name}</span>
                                                                         </div>
                                                                     );
                                                                 })}
                                                             </div>
                                                         </div>
                                                     );
                                                 });

                                                 if (q && totalMatched === 0) {
                                                     return (
                                                         <div style={{color: 'var(--text-3)', fontSize: 13, padding: '20px 0'}}>
                                                             未找到匹配的权限
                                                         </div>
                                                     );
                                                 }
                                                 return elements;
                                             })()}
                                        </div>
                                    ) : (
                                        <div style={{
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 10,
                                            background: 'var(--surface)',
                                            color: 'var(--text-3)',
                                            textAlign: 'center',
                                            padding: 60
                                        }}>
                                            <i className="bi bi-shield-check" style={{fontSize: 48}}/><br/>
                                            请选择一个角色查看和编辑权限
                                        </div>
                                    )}
                                </div>
                            </div>
                        )}

                        {/* Groups Tab */}
                        {activeTab === 'groups' && (
                            <div style={{display: 'flex', gap: 20, flex: 1, minHeight: 0, overflow: 'hidden'}}>
                                <div style={{
                                    flex: '0 0 280px', display: 'flex', flexDirection: 'column',
                                    border: '1px solid var(--border-2)', borderRadius: 10,
                                    background: 'var(--surface)', overflow: 'hidden',
                                }}>
                                    <div style={{
                                        padding: '12px 14px',
                                        borderBottom: '1px solid var(--border-2)',
                                        display: 'flex',
                                        justifyContent: 'space-between',
                                        alignItems: 'center'
                                    }}>
                                <span style={{fontSize: 13, fontWeight: 600, color: 'var(--text-2)'}}>
                                    <i className="bi bi-layers"/> 用户组列表 · {groups.length}
                                </span>
                                        <button className="btn btn-default" onClick={() => {
                                            setFormData({name: '', description: ''});
                                            setShowGroupForm(true);
                                        }} style={{fontSize: 12, padding: '4px 10px'}}><i
                                            className="bi bi-plus-circle"/> 新建
                                        </button>
                                    </div>
                                    <div style={{
                                        flex: 1,
                                        overflowY: 'auto',
                                        padding: '8px',
                                        display: 'flex',
                                        flexDirection: 'column',
                                        gap: 2
                                    }}>
                                        {groups.map(g => (
                                            <div key={g.id}
                                                 onClick={() => selectGroup(g)}
                                                 style={{
                                                     padding: '9px 12px',
                                                     borderRadius: 6,
                                                     cursor: 'pointer',
                                                     background: selectedGroup?.id === g.id ? 'var(--accent)' : 'transparent',
                                                     color: selectedGroup?.id === g.id ? '#fff' : 'var(--text)',
                                                     fontSize: 14,
                                                 }}>
                                                <i className="bi bi-layers"/> {g.name}
                                            </div>
                                        ))}
                                        {groups.length === 0 && (
                                            <div style={{
                                                color: 'var(--text-3)',
                                                padding: 20,
                                                textAlign: 'center'
                                            }}>暂无用户组</div>
                                        )}
                                    </div>
                                </div>

                                <div style={{flex: 1, overflowY: 'auto'}}>
                                    {selectedGroup ? (
                                        <div style={{
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 10,
                                            background: 'var(--surface)',
                                            padding: 24
                                        }}>
                                            <div style={{
                                                display: 'flex',
                                                justifyContent: 'space-between',
                                                alignItems: 'center',
                                                marginBottom: 20
                                            }}>
                                                <h3 style={{
                                                    margin: 0,
                                                    fontSize: 18,
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 8
                                                }}>
                                                    <i className="bi bi-layers"/> {selectedGroup.name}
                                                </h3>
                                                <button className="btn" style={{color: '#ef4444'}}
                                                        onClick={async () => {
                                                            if (!window.confirm(`确定删除用户组"${selectedGroup.name}"？`)) return;
                                                            try {
                                                                await apiRequest(cmdbBase, `/user-groups/${selectedGroup.id}`, {method: 'DELETE'});
                                                                setSelectedGroup(null);
                                                                fetchGroups();
                                                            } catch (e) {
                                                                alert(e.message);
                                                            }
                                                        }}>
                                                    <i className="bi bi-trash"/> 删除
                                                </button>
                                            </div>

                                            {/* Members */}
                                            <div style={{marginBottom: 24}}>
                                                <div style={{
                                                    display: 'flex',
                                                    justifyContent: 'space-between',
                                                    alignItems: 'center',
                                                    marginBottom: 10
                                                }}>
                                                    <span style={{
                                                        fontSize: 14,
                                                        fontWeight: 600
                                                    }}>成员 ({groupMembers.length})</span>
                                                    <button className="btn btn-default"
                                                            onClick={() => setShowGroupMemberForm(true)}
                                                            style={{fontSize: 12}}><i
                                                        className="bi bi-person-plus"/> 添加成员
                                                    </button>
                                                </div>
                                                <div style={{display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(180px, 1fr))', gap: 8, maxHeight: 240, overflow: 'auto'}}>
                                                    {groupMembers.map(m => (
                                                        <div key={m.user_id} style={{
                                                            display: 'flex', flexDirection: 'column',
                                                            alignItems: 'center', padding: '12px 8px',
                                                            background: 'var(--surface-2)', borderRadius: 8,
                                                            border: '1px solid var(--border)',
                                                        }}>
                                                            <i className="bi bi-person-circle" style={{fontSize: 24, color: 'var(--text-3)', marginBottom: 6}}/>
                                                            <span style={{fontSize: 13, fontWeight: 500, marginBottom: 8, textAlign: 'center', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', maxWidth: '100%'}}>{m.username}</span>
                                                            <button className="btn"
                                                                    style={{color: '#ef4444', padding: '2px 10px', fontSize: 11, border: '1px solid rgba(239,68,68,0.3)', borderRadius: 4, background: 'rgba(239,68,68,0.08)'}}
                                                                    onClick={async () => {
                                                                        try {
                                                                            await apiRequest(cmdbBase, `/user-groups/${selectedGroup.id}/members/${m.user_id}`, {method: 'DELETE'});
                                                                            selectGroup(selectedGroup);
                                                                        } catch (e) {
                                                                            alert(e.message);
                                                                        }
                                                                    }}>移除
                                                            </button>
                                                        </div>
                                                    ))}
                                                    {groupMembers.length === 0 && (
                                                        <div style={{
                                                            color: 'var(--text-3)',
                                                            fontSize: 13,
                                                            textAlign: 'center',
                                                            padding: 16,
                                                            gridColumn: '1 / -1'
                                                        }}>暂无成员</div>
                                                    )}
                                                </div>
                                            </div>

                                            {/* Group Roles */}
                                            <div>
                                                <span style={{
                                                    fontSize: 14,
                                                    fontWeight: 600,
                                                    marginBottom: 12,
                                                    display: 'block'
                                                }}>已分配角色</span>
                                                <div style={{display: 'flex', flexWrap: 'wrap', gap: 6}}>
                                                    {roles.map(r => {
                                                        const assigned = groupRoles.some(gr => gr.id === r.id);
                                                        return (
                                                            <div key={r.id}
                                                                 onClick={async () => {
                                                                     const newIds = assigned
                                                                         ? groupRoles.filter(gr => gr.id !== r.id).map(gr => gr.id)
                                                                         : [...groupRoles.map(gr => gr.id), r.id];
                                                                     try {
                                                                         await apiRequest(cmdbBase, `/user-groups/${selectedGroup.id}/roles`, {
                                                                             method: 'POST',
                                                                             body: {role_ids: newIds},
                                                                         });
                                                                         selectGroup(selectedGroup);
                                                                     } catch (e) {
                                                                         alert(e.message);
                                                                     }
                                                                 }}
                                                                 style={{
                                                                     padding: '6px 14px',
                                                                     borderRadius: 20,
                                                                     cursor: 'pointer',
                                                                     fontSize: 13,
                                                                     border: '1px solid var(--border-2)',
                                                                     background: assigned ? 'var(--accent)' : 'var(--surface-2)',
                                                                     color: assigned ? '#fff' : 'var(--text)',
                                                                 }}>
                                                                {assigned ? '✓ ' : ''}{r.name}
                                                            </div>
                                                        );
                                                    })}
                                                </div>
                                            </div>
                                        </div>
                                    ) : (
                                        <div style={{
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 10,
                                            background: 'var(--surface)',
                                            color: 'var(--text-3)',
                                            textAlign: 'center',
                                            padding: 60
                                        }}>
                                            <i className="bi bi-layers" style={{fontSize: 48}}/><br/>
                                            请选择一个用户组查看详情
                                        </div>
                                    )}
                                </div>
                            </div>
                        )}

                        {/* Permissions Tab */}
                        {activeTab === 'permissions' && (
                            <div style={{height: '100%', overflowY: 'auto'}}>
                                <div style={{
                                    display: 'flex',
                                    justifyContent: 'space-between',
                                    alignItems: 'center',
                                    marginBottom: 16,
                                    position: 'sticky',
                                    top: 0,
                                    zIndex: 1,
                                    background: 'var(--surface)',
                                    paddingTop: 4,
                                    paddingBottom: 4
                                }}>
                                    <span style={{
                                        fontSize: 15,
                                        fontWeight: 600
                                    }}><i className="bi bi-shield-check" style={{marginRight: 2}}/> 权限定义列表 · {permissions.length}</span>
                                    <div style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                                        <div style={{position: 'relative', width: 220}}>
                                            <i className="bi bi-search" style={{
                                                position: 'absolute',
                                                left: 10,
                                                top: '50%',
                                                transform: 'translateY(-50%)',
                                                color: 'var(--text-3)',
                                                fontSize: 12,
                                                pointerEvents: 'none'
                                            }}/>
                                            <input
                                                type="text"
                                                placeholder="搜索权限定义..."
                                                value={permDefSearch}
                                                onChange={e => setPermDefSearch(e.target.value)}
                                                style={{
                                                    width: '100%',
                                                    padding: '6px 26px 6px 28px',
                                                    fontSize: 12,
                                                    borderRadius: 6,
                                                    border: '1px solid var(--border-2)',
                                                    background: 'var(--surface-2)',
                                                    color: 'var(--text)',
                                                    outline: 'none',
                                                    boxSizing: 'border-box'
                                                }}
                                            />
                                            {permDefSearch && (
                                                <i
                                                    className="bi bi-x-circle-fill"
                                                    style={{
                                                        position: 'absolute',
                                                        right: 8,
                                                        top: '50%',
                                                        transform: 'translateY(-50%)',
                                                        color: 'var(--text-3)',
                                                        fontSize: 12,
                                                        cursor: 'pointer'
                                                    }}
                                                    onClick={() => setPermDefSearch('')}
                                                />
                                            )}
                                        </div>
                                        <button className="btn btn-default" onClick={() => setShowResourcePermForm(true)}>
                                            <i className="bi bi-shield-plus"/> 资源授权
                                        </button>
                                    </div>
                                </div>

                                <div style={{
                                    border: '1px solid var(--border-2)',
                                    borderRadius: 10,
                                    background: 'var(--surface)',
                                    padding: 20,
                                    marginBottom: 24
                                }}>
                                    {(() => {
                                        const q = permDefSearch.trim().toLowerCase();
                                        let totalMatched = 0;
                                        const groups = Object.entries(permGrouped).map(([resourceType, perms]) => {
                                            const filtered = q ? perms.filter(p =>
                                                (p.name && p.name.toLowerCase().includes(q)) ||
                                                (p.code && p.code.toLowerCase().includes(q)) ||
                                                (p.action && p.action.toLowerCase().includes(q)) ||
                                                (p.group_name && p.group_name.toLowerCase().includes(q)) ||
                                                (resourceType && resourceType.toLowerCase().includes(q))
                                            ) : perms;

                                            if (filtered.length === 0) return null;
                                            totalMatched += filtered.length;

                                            return (
                                                <div key={resourceType} style={{marginBottom: filtered.length ? 16 : 0}}>
                                                    <div style={{
                                                        fontSize: 13, fontWeight: 600, marginBottom: 8,
                                                        color: 'var(--text-2)', textTransform: 'capitalize',
                                                    }}>
                                                        {perms[0]?.group_name || resourceType} <span style={{
                                                        fontWeight: 400,
                                                        color: 'var(--text-3)'
                                                    }}>({filtered.length})</span>
                                                    </div>
                                                    <div style={{display: 'flex', flexWrap: 'wrap', gap: 6}}>
                                                        {filtered.map(p => (
                                                            <span key={p.id} style={{
                                                                padding: '4px 10px',
                                                                borderRadius: 4,
                                                                fontSize: 12,
                                                                background: 'var(--surface-2)',
                                                                border: '1px solid var(--border-2)',
                                                                color: 'var(--text-2)',
                                                            }} title={p.description}>{p.code}（{p.name}）</span>
                                                        ))}
                                                    </div>
                                                </div>
                                            );
                                        });

                                        if (q && totalMatched === 0) {
                                            return (
                                                <div style={{
                                                    color: 'var(--text-3)',
                                                    textAlign: 'center',
                                                    padding: 20
                                                }}>未找到匹配的权限定义</div>
                                            );
                                        }
                                        return groups;
                                    })()}
                                    {permissions.length === 0 && (
                                        <div style={{
                                            color: 'var(--text-3)',
                                            textAlign: 'center',
                                            padding: 20
                                        }}>暂无权限定义</div>
                                    )}
                                </div>
                            </div>
                        )}

                        {activeTab === 'data_scopes' && (
                            <div style={{flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', gap: 16}}>
                                <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 12, flexShrink: 0}}>
                                            <div style={{display: 'flex', gap: 6, background: 'var(--surface-2)', padding: 4, borderRadius: 8, border: '1px solid var(--border-2)'}}>
                                                <button
                                                    className="btn btn-sm"
                                                    style={{
                                                        background: dataScopeSubTab === 'scopes' ? 'var(--surface)' : 'transparent',
                                                        color: 'var(--text-2)',
                                                        border: dataScopeSubTab === 'scopes' ? '1px solid var(--border-2)' : '1px solid transparent',
                                                        boxShadow: dataScopeSubTab === 'scopes' ? '0 1px 3px rgba(0,0,0,0.08)' : 'none',
                                                        fontWeight: dataScopeSubTab === 'scopes' ? 600 : 400
                                                    }}
                                                    onClick={() => { setDataScopeSubTab('scopes'); setSelectedRpIds([]); localStorage.setItem('cmdb_data_scope_subtab', 'scopes'); }}
                                                >
                                                    <i className="bi bi-funnel me-1"/> 规则型范围策略
                                                </button>
                                                <button
                                                    className="btn btn-sm"
                                                    style={{
                                                        background: dataScopeSubTab === 'instance_perms' ? 'var(--surface)' : 'transparent',
                                                        color: 'var(--text-2)',
                                                        border: dataScopeSubTab === 'instance_perms' ? '1px solid var(--border-2)' : '1px solid transparent',
                                                        boxShadow: dataScopeSubTab === 'instance_perms' ? '0 1px 3px rgba(0,0,0,0.08)' : 'none',
                                                        fontWeight: dataScopeSubTab === 'instance_perms' ? 600 : 400
                                                    }}
                                                    onClick={() => { setDataScopeSubTab('instance_perms'); setSelectedRpIds([]); localStorage.setItem('cmdb_data_scope_subtab', 'instance_perms'); }}
                                                >
                                                    <i className="bi bi-bullseye me-1"/> 实例直接授权
                                                </button>
                                            </div>

                                            {dataScopeSubTab === 'scopes' && (
                                                <button
                                                    className="btn btn-primary btn-sm"
                                                    onClick={() => {
                                                        setDataScopeForm({
                                                            id: '', name: '', description: '', model_id: models[0]?.id || '',
                                                            user_id: '', group_id: '', role_id: '',
                                                            scope_type: 'self', custom_filter: '', enabled: true,
                                                        });
                                                        setShowDataScopeForm(true);
                                                    }}
                                                >
                                                    <i className="bi bi-plus-lg me-1"/> 新建数据权限策略
                                                </button>
                                            )}
                                        </div>

                                        {dataScopeSubTab === 'scopes' && (
                                            <div style={{
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 10,
                                                background: 'var(--surface)',
                                                overflow: 'hidden',
                                                display: 'flex',
                                                flexDirection: 'column',
                                                flex: 1,
                                                minHeight: 0,
                                            }}>
                                                <div style={{
                                                    padding: '12px 16px',
                                                    borderBottom: '1px solid var(--border-2)',
                                                    background: 'var(--surface-2)',
                                                    fontSize: 13,
                                                    color: 'var(--text-2)',
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 6,
                                                    flexShrink: 0,
                                                }}>
                                                    <i className="bi bi-info-circle text-primary"/>
                                                    <span>规则型范围：控制用户/角色/用户组在查看指定模型实例时自动过滤的数据范围（如仅看自己负责、本组数据或满足特定字段条件）。</span>
                                                </div>
                                                <div style={{flex: 1, overflow: 'auto', minHeight: 0}}>
                                                <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 13}}>
                                                    <thead>
                                                    <tr style={{background: 'var(--surface-2)'}}>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>策略名称</th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>目标模型</th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>授权主体</th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>范围类型</th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>状态</th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>操作</th>
                                                    </tr>
                                                    </thead>
                                                    <tbody>
                                                    {dataScopes.map(ds => {
                                                        const modelObj = models.find(m => m.id === ds.model_id);
                                                        const targetModelName = modelObj ? `${modelObj.display_name || modelObj.name} (${modelObj.id})` : (ds.model_id || '全部模型');
                                                        const subjName = ds.user_id
                                                            ? (users.find(u => u.id === ds.user_id)?.username || ds.user_id)
                                                            : ds.group_id
                                                                ? (groups.find(g => g.id === ds.group_id)?.name || ds.group_id)
                                                                : ds.role_id
                                                                    ? (roles.find(r => r.id === ds.role_id)?.name || ds.role_id)
                                                                    : '所有主体';
                                                        const subjType = ds.user_id ? '用户' : ds.group_id ? '用户组' : ds.role_id ? '角色' : '';
                                                        
                                                        const scopeTypeMap = {
                                                            'all': {label: '全部数据', color: '#3b82f6'},
                                                            'self': {label: '仅本人数据', color: '#10b981'},
                                                            'group': {label: '本组数据', color: '#8b5cf6'},
                                                            'custom': {label: '自定义条件', color: '#f59e0b'},
                                                        };
                                                        const scopeInfo = scopeTypeMap[ds.scope_type] || {label: ds.scope_type, color: '#6b7280'};

                                                        return (
                                                            <tr key={ds.id} style={{borderBottom: '1px solid var(--border-2)'}}>
                                                                <td style={{padding: '10px 14px'}}>
                                                                    <div style={{fontWeight: 600}}>{ds.name}</div>
                                                                    {ds.description && <div style={{fontSize: 12, color: 'var(--text-3)'}}>{ds.description}</div>}
                                                                </td>
                                                                <td style={{padding: '10px 14px'}}>{targetModelName}</td>
                                                                <td style={{padding: '10px 14px'}}>
                                                                    <span style={{background: 'var(--surface-2)', padding: '2px 6px', borderRadius: 4, fontSize: 12}}>
                                                                        {subjType ? `${subjType}: ` : ''}{subjName}
                                                                    </span>
                                                                </td>
                                                                <td style={{padding: '10px 14px'}}>
                                                                    <span style={{
                                                                        padding: '2px 8px', borderRadius: 4, fontSize: 12,
                                                                        background: `${scopeInfo.color}15`,
                                                                        color: scopeInfo.color,
                                                                        fontWeight: 500
                                                                    }}>
                                                                        {scopeInfo.label}
                                                                    </span>
                                                                    {ds.scope_type === 'custom' && ds.custom_filter && (
                                                                        <div style={{fontSize: 11, color: 'var(--text-3)', fontFamily: 'monospace', marginTop: 2}}>
                                                                            {ds.custom_filter}
                                                                        </div>
                                                                    )}
                                                                </td>
                                                                <td style={{padding: '10px 14px'}}>
                                                                    <span style={{
                                                                        padding: '2px 8px', borderRadius: 4, fontSize: 12,
                                                                        background: ds.enabled ? '#10b98115' : '#ef444415',
                                                                        color: ds.enabled ? '#10b981' : '#ef4444'
                                                                    }}>
                                                                        {ds.enabled ? '已启用' : '已禁用'}
                                                                    </span>
                                                                </td>
                                                                <td style={{padding: '10px 14px'}}>
                                                                    <div style={{display: 'flex', gap: 6}}>
                                                                        <button
                                                                            className="btn btn-sm"
                                                                            style={{padding: '2px 8px'}}
                                                                            onClick={() => {
                                                                                setDataScopeForm({
                                                                                    id: ds.id,
                                                                                    name: ds.name,
                                                                                    description: ds.description || '',
                                                                                    model_id: ds.model_id,
                                                                                    user_id: ds.user_id || '',
                                                                                    group_id: ds.group_id || '',
                                                                                    role_id: ds.role_id || '',
                                                                                    scope_type: ds.scope_type,
                                                                                    custom_filter: ds.custom_filter || '',
                                                                                    enabled: ds.enabled,
                                                                                });
                                                                                setShowDataScopeForm(true);
                                                                            }}
                                                                            title="编辑策略"
                                                                        >
                                                                            <i className="bi bi-pencil"/>
                                                                        </button>
                                                                        <button
                                                                            className="btn btn-sm"
                                                                            style={{color: '#ef4444', padding: '2px 8px'}}
                                                                            onClick={async () => {
                                                                                if (!window.confirm(`确定删除策略 "${ds.name}" 吗？`)) return;
                                                                                try {
                                                                                    await apiRequest(cmdbBase, `/data-scopes/${ds.id}`, {method: 'DELETE'});
                                                                                    fetchDataScopes();
                                                                                } catch (e) {
                                                                                    alert(e.message);
                                                                                }
                                                                            }}
                                                                            title="删除策略"
                                                                        >
                                                                            <i className="bi bi-trash"/>
                                                                        </button>
                                                                    </div>
                                                                </td>
                                                            </tr>
                                                        );
                                                    })}
                                                    {dataScopes.length === 0 && (
                                                        <tr>
                                                            <td colSpan={6} style={{padding: 24, textAlign: 'center', color: 'var(--text-3)'}}>
                                                                暂无数据权限策略（未配置策略时默认按角色基础权限访问全部实例）
                                                            </td>
                                                        </tr>
                                                    )}
                                                    </tbody>
                                                </table>
                                                </div>
                                            </div>
                                        )}

                                        {dataScopeSubTab === 'instance_perms' && (
                                            <div style={{
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 10,
                                                background: 'var(--surface)',
                                                overflow: 'hidden',
                                                display: 'flex',
                                                flexDirection: 'column',
                                                flex: 1,
                                                minHeight: 0,
                                            }}>
                                                <div style={{
                                                    padding: '12px 16px',
                                                    borderBottom: '1px solid var(--border-2)',
                                                    background: 'var(--surface-2)',
                                                    fontSize: 13,
                                                    color: 'var(--text-2)',
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 6,
                                                    flexShrink: 0,
                                                }}>
                                                    <i className="bi bi-info-circle text-primary"/>
                                                    <span>实例直接授权：指定具体模型实例 ID 单独授权给特定用户/组/角色。</span>
                                                    {selectedRpIds.length > 0 && (
                                                        <button
                                                            className="btn btn-sm"
                                                            style={{
                                                                marginLeft: 12,
                                                                color: '#ef4444',
                                                                background: '#ef444415',
                                                                border: '1px solid #ef444450',
                                                                padding: '4px 10px',
                                                                fontSize: 12,
                                                            }}
                                                            onClick={handleBatchDeleteRp}
                                                        >
                                                            <i className="bi bi-trash me-1"/>删除选中 ({selectedRpIds.length})
                                                        </button>
                                                    )}
                                                    <div style={{
                                                        marginLeft: 'auto',
                                                        position: 'relative',
                                                        display: 'flex',
                                                        alignItems: 'center',
                                                    }}>
                                                        <i className="bi bi-search"
                                                           style={{
                                                               position: 'absolute',
                                                               left: 10,
                                                               fontSize: 12,
                                                               color: 'var(--text-3)',
                                                               pointerEvents: 'none',
                                                           }}/>
                                                        <input
                                                            type="text"
                                                            value={rpSearch}
                                                            onChange={e => {
                                                                setRpSearch(e.target.value);
                                                                setRpPage(1);
                                                            }}
                                                            placeholder="搜索模型/实例/主体/权限..."
                                                            style={{
                                                                padding: '6px 12px 6px 28px',
                                                                fontSize: 12,
                                                                width: 220,
                                                                border: '1px solid var(--border-2)',
                                                                borderRadius: 6,
                                                                background: 'var(--surface)',
                                                                color: 'var(--text)',
                                                                outline: 'none',
                                                                boxShadow: 'inset 0 1px 2px rgba(0,0,0,0.04)',
                                                            }}
                                                        />
                                                        {rpSearch && (
                                                            <button
                                                                onClick={() => setRpSearch('')}
                                                                style={{
                                                                    position: 'absolute',
                                                                    right: 6,
                                                                    border: 'none',
                                                                    background: 'transparent',
                                                                    color: 'var(--text-3)',
                                                                    cursor: 'pointer',
                                                                    padding: 2,
                                                                    fontSize: 12,
                                                                }}
                                                                title="清除搜索"
                                                            >
                                                                <i className="bi bi-x-circle"/>
                                                            </button>
                                                        )}
                                                    </div>
                                                </div>
                                                <div style={{flex: 1, overflow: 'auto', minHeight: 0}}>
                                                <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 13}}>
                                                    <thead>
                                                    <tr style={{background: 'var(--surface-2)', borderBottom: '1px solid var(--border-2)'}}>
                                                        <th style={{width: 40, textAlign: 'center', padding: '10px 8px'}}>
                                                            <input
                                                                type="checkbox"
                                                                checked={allPageSelected}
                                                                ref={el => {
                                                                    if (el) el.indeterminate = pageRpIds.some(id => selectedRpIds.includes(id)) && !allPageSelected;
                                                                }}
                                                                onChange={() => {
                                                                    setSelectedRpIds(prev => {
                                                                        if (allPageSelected) return prev.filter(id => !pageRpIds.includes(id));
                                                                        return Array.from(new Set([...prev, ...pageRpIds]));
                                                                    });
                                                                }}
                                                            />
                                                        </th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>所属模型</th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>实例标识 / 实例ID</th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>操作权限</th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>授权主体</th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>动作</th>
                                                        <th style={{textAlign: 'left', padding: '10px 14px', fontWeight: 600, fontSize: 12, color: 'var(--text-2)'}}>操作</th>
                                                    </tr>
                                                    </thead>
                                                    <tbody>
                                                    {filteredPerms.slice((rpPage - 1) * rpPageSize, rpPage * rpPageSize).map(rp => {
                                                        const modelObj = models.find(m => m.id === rp.resource_type || m.model_id === rp.resource_type);
                                                        const modelDisplayName = rp.model_name || modelObj?.name || rp.resource_type;
                                                        const subjName = rp.user_id
                                                            ? (users.find(u => u.id === rp.user_id)?.username || rp.user_id)
                                                            : rp.group_id
                                                                ? (groups.find(g => g.id === rp.group_id)?.name || rp.group_id)
                                                                : rp.role_id
                                                                    ? (roles.find(r => r.id === rp.role_id)?.name || rp.role_id)
                                                                    : '所有';
                                                        const subjType = rp.user_id ? '用户' : rp.group_id ? '组' : rp.role_id ? '角色' : null;
                                                        const subject = subjType ? `${subjType}:${subjName}` : '所有';
                                                        return (
                                                            <tr key={rp.id} style={{
                                                                borderBottom: '1px solid var(--border-2)',
                                                                background: selectedRpIds.includes(rp.id) ? 'var(--surface-2)' : 'transparent',
                                                            }}>
                                                                <td style={{textAlign: 'center', padding: '8px 8px'}}>
                                                                    <input
                                                                        type="checkbox"
                                                                        checked={selectedRpIds.includes(rp.id)}
                                                                        onChange={() => {
                                                                            setSelectedRpIds(prev => prev.includes(rp.id)
                                                                                ? prev.filter(id => id !== rp.id)
                                                                                : [...prev, rp.id]);
                                                                        }}
                                                                    />
                                                                </td>
                                                                <td style={{padding: '8px 12px'}}>
                                                                    <div style={{fontWeight: 500}}>{modelDisplayName}</div>
                                                                    {modelDisplayName !== rp.resource_type && (
                                                                        <div style={{fontSize: 11, color: 'var(--text-3)', fontFamily: 'monospace'}}>{rp.resource_type}</div>
                                                                    )}
                                                                </td>
                                                                <td style={{padding: '8px 12px'}}>
                                                                    {rp.instance_title && (
                                                                        <div style={{fontWeight: 500, color: 'var(--primary, #6366f1)', marginBottom: 2}}>
                                                                            <i className="bi bi-hdd-network me-1"/>{rp.instance_title}
                                                                        </div>
                                                                    )}
                                                                    <div style={{fontSize: 12, fontFamily: 'monospace', color: 'var(--text-3)'}}>{rp.resource_id}</div>
                                                                </td>
                                                                <td style={{padding: '8px 12px'}}>
                                                                    <span style={{background: 'var(--surface-2)', padding: '2px 6px', borderRadius: 4, fontSize: 12}}>
                                                                        {rp.permission_code}
                                                                    </span>
                                                                </td>
                                                                <td style={{padding: '8px 12px'}}>{subject}</td>
                                                                <td style={{padding: '8px 12px'}}>
                                                                    <span style={{
                                                                        padding: '2px 8px', borderRadius: 4, fontSize: 12,
                                                                        background: rp.effect === 'allow' ? '#065f4620' : '#ef444420',
                                                                        color: rp.effect === 'allow' ? '#065f46' : '#ef4444',
                                                                    }}>{rp.effect}</span>
                                                                </td>
                                                                <td style={{padding: '8px 12px'}}>
                                                                    <button className="btn"
                                                                            style={{color: '#ef4444', padding: '2px 8px'}}
                                                                            onClick={async () => {
                                                                                if (!window.confirm('确定删除此实例权限？')) return;
                                                                                try {
                                                                                    await apiRequest(cmdbBase, `/resource-permissions/${rp.id}`, {method: 'DELETE'});
                                                                                    setRpPage(1);
                                                                                    fetchResourcePerms();
                                                                                } catch (e) {
                                                                                    alert(e.message);
                                                                                }
                                                                            }}>
                                                                        <i className="bi bi-trash"/>
                                                                    </button>
                                                                </td>
                                                            </tr>
                                                        );
                                                    })}
                                                    {filteredPerms.length === 0 && (
                                                        <tr>
                                                            <td colSpan={7} style={{padding: 20, textAlign: 'center', color: 'var(--text-3)'}}>
                                                                {resourcePerms.length === 0 ? '暂无实例级授权' : '未找到匹配的实例授权'}
                                                            </td>
                                                        </tr>
                                                    )}
                                                    </tbody>
                                                </table>
                                                </div>
                                                {filteredPerms.length > 0 && (
                                                    <div className="pagination idc-fixed-pagination" style={{
                                                        borderTop: '1px solid var(--border-2)',
                                                        marginTop: 28,
                                                        padding: '12px 16px 20px',
                                                        flexShrink: 0,
                                                    }}>
                                                        <span className="pagination-info">共 {filteredPerms.length} 条，第 {rpPage}/{Math.max(1, Math.ceil(filteredPerms.length / rpPageSize))} 页</span>
                                                        <div className="pagination-size-group">
                                                            <span className="pagination-size-label">每页</span>
                                                            <select className="pagination-size-select"
                                                                    value={rpPageSize}
                                                                    onChange={e => { setRpPageSize(Number(e.target.value)); setRpPage(1); }}>
                                                                <option value="5">5</option>
                                                                <option value="10">10</option>
                                                                <option value="20">20</option>
                                                                <option value="50">50</option>
                                                                <option value="100">100</option>
                                                                <option value="500">500</option>
                                                            </select>
                                                            <span className="pagination-size-label">条</span>
                                                        </div>
                                                        <button className="pagination-btn" disabled={rpPage <= 1}
                                                                onClick={() => setRpPage(p => Math.max(1, p - 1))}>
                                                            <i className="bi bi-chevron-left"/> 上一页
                                                        </button>
                                                        <button className="pagination-btn" disabled={rpPage >= Math.ceil(filteredPerms.length / rpPageSize)}
                                                                onClick={() => setRpPage(p => p + 1)}>
                                                            下一页 <i className="bi bi-chevron-right"/>
                                                        </button>
                                                    </div>
                                                )}
                                            </div>
                                        )}
                            </div>
                        )}

                        {/* Role Create/Edit Modal */}
                        {showDirectPermModal && selectedUser && (
                            <div style={{
                                position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.5)',
                                display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000,
                            }} onClick={() => setShowDirectPermModal(false)}>
                                <div style={{
                                    background: 'var(--surface)', borderRadius: 12,
                                    width: 860, maxWidth: '92vw', maxHeight: '86vh',
                                    display: 'flex', flexDirection: 'column',
                                    boxShadow: '0 20px 60px rgba(0,0,0,0.3)',
                                    border: '1px solid var(--border-2)', overflow: 'hidden',
                                }} onClick={e => e.stopPropagation()}>
                                    <div style={{
                                        display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                                        padding: '16px 22px', borderBottom: '1px solid var(--border-2)', flexShrink: 0,
                                    }}>
                                        <h3 style={{
                                            margin: 0, fontSize: 16, fontWeight: 600,
                                            display: 'flex', alignItems: 'center', gap: 8,
                                        }}>
                                            <i className="bi bi-shield-check"/> 直接分配权限点 · {selectedUser.username}
                                        </h3>
                                        <button className="btn" onClick={() => setShowDirectPermModal(false)}
                                                style={{padding: '4px 8px', fontSize: 16, border: 'none', background: 'transparent'}}>
                                            <i className="bi bi-x-lg"/>
                                        </button>
                                    </div>
                                    <div style={{
                                        padding: '12px 22px', borderBottom: '1px solid var(--border-2)',
                                        display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap', flexShrink: 0,
                                    }}>
                                        <div style={{position: 'relative', width: 220}}>
                                            <i className="bi bi-search" style={{
                                                position: 'absolute', left: 10, top: '50%',
                                                transform: 'translateY(-50%)', color: 'var(--text-3)',
                                                fontSize: 12, pointerEvents: 'none'
                                            }}/>
                                            <input
                                                type="text"
                                                placeholder="搜索权限点..."
                                                value={userPermSearch}
                                                onChange={e => setUserPermSearch(e.target.value)}
                                                style={{
                                                    width: '100%', padding: '6px 26px 6px 28px',
                                                    fontSize: 12, borderRadius: 6,
                                                    border: '1px solid var(--border-2)',
                                                    background: 'var(--surface-2)', color: 'var(--text)',
                                                    outline: 'none', boxSizing: 'border-box'
                                                }}
                                            />
                                            {userPermSearch && (
                                                <i
                                                    className="bi bi-x-circle-fill"
                                                    style={{
                                                        position: 'absolute', right: 8, top: '50%',
                                                        transform: 'translateY(-50%)',
                                                        color: 'var(--text-3)', fontSize: 12, cursor: 'pointer'
                                                    }}
                                                    onClick={() => setUserPermSearch('')}
                                                />
                                            )}
                                        </div>
                                        <button className="btn btn-default" style={{fontSize: 12}} onClick={() => {
                                            // 全选只勾选"角色/用户组未覆盖"的权限点，已覆盖的自动跳过
                                            const covered = roleGroupCoveredIds();
                                            setDirectDraft(permissions.filter(p => !covered.has(p.id)).map(p => p.id));
                                        }}><i className="bi bi-check-all"/> 全选（跳过已覆盖）</button>
                                        <button className="btn btn-default" style={{fontSize: 12}} onClick={() => setDirectDraft([])}>
                                            <i className="bi bi-x-lg"/> 清空
                                        </button>
                                        <span style={{fontSize: 12, color: 'var(--text-3)', marginLeft: 'auto'}}>
                                            已勾选 <b style={{color: 'var(--accent)'}}>{directDraft.length}</b> 项 · 点选为草稿，保存后生效
                                        </span>
                                    </div>
                                    <div style={{padding: '16px 22px', overflowY: 'auto', flex: 1}}>
                                        {(() => {
                                            const covered = roleGroupCoveredIds();
                                            const q = userPermSearch.trim().toLowerCase();
                                            let totalMatched = 0;
                                            const elements = Object.entries(permGrouped).map(([resourceType, perms]) => {
                                                const filtered = q ? perms.filter(p =>
                                                    (p.name && p.name.toLowerCase().includes(q)) ||
                                                    (p.code && p.code.toLowerCase().includes(q)) ||
                                                    (p.action && p.action.toLowerCase().includes(q)) ||
                                                    (p.group_name && p.group_name.toLowerCase().includes(q)) ||
                                                    (resourceType && resourceType.toLowerCase().includes(q))
                                                ) : perms;
                                                if (filtered.length === 0) return null;
                                                totalMatched += filtered.length;
                                                return (
                                                    <div key={resourceType} style={{marginBottom: 14}}>
                                                        <div style={{
                                                            fontSize: 12, fontWeight: 600, marginBottom: 6,
                                                            color: 'var(--text-3)', textTransform: 'capitalize',
                                                        }}>{perms[0]?.group_name || resourceType}</div>
                                                        <div style={{display: 'flex', flexWrap: 'wrap', gap: 6}}>
                                                            {filtered.map(p => {
                                                                const checked = directDraft.includes(p.id);
                                                                const coveredByRole = covered.has(p.id);
                                                                return (
                                                                    <div key={p.id}
                                                                         title={coveredByRole && !checked ? '已由角色/用户组覆盖，无需重复授权' : p.code}
                                                                         onClick={() => setDirectDraft(prev => prev.includes(p.id) ? prev.filter(x => x !== p.id) : [...prev, p.id])}
                                                                         style={{
                                                                             padding: '4px 12px',
                                                                             borderRadius: 14,
                                                                             cursor: 'pointer',
                                                                             fontSize: 12,
                                                                             border: '1px solid var(--border-2)',
                                                                             borderStyle: coveredByRole && !checked ? 'dashed' : 'solid',
                                                                             opacity: coveredByRole && !checked ? 0.6 : 1,
                                                                             background: checked ? 'var(--accent)' : 'var(--surface-2)',
                                                                             color: checked ? '#fff' : 'var(--text)',
                                                                         }}>
                                                                        {checked ? '✓ ' : ''}{p.action || p.code}
                                                                        <span style={{opacity: 0.7, marginLeft: 2}}>{p.name}</span>
                                                                        {coveredByRole && !checked && <span style={{opacity: 0.65, marginLeft: 3}}>已含</span>}
                                                                    </div>
                                                                );
                                                            })}
                                                        </div>
                                                    </div>
                                                );
                                            });
                                            if (q && totalMatched === 0) {
                                                return <div style={{color: 'var(--text-3)', fontSize: 13, padding: '20px 0'}}>未找到匹配的权限点</div>;
                                            }
                                            return elements;
                                        })()}
                                    </div>
                                    <div style={{
                                        padding: '14px 22px', borderTop: '1px solid var(--border-2)',
                                        display: 'flex', justifyContent: 'flex-end', gap: 10, flexShrink: 0,
                                    }}>
                                        <button className="btn btn-default" onClick={() => setShowDirectPermModal(false)}>取消</button>
                                        <button className="btn btn-default" style={{background: 'transparent'}} onClick={saveDirectPerms}>
                                            <i className="bi bi-check-lg"/> 保存
                                        </button>
                                    </div>
                                </div>
                            </div>
                        )}

                        {showRoleForm && (
                            <div style={{
                                position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.5)',
                                display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000,
                            }} onClick={() => setShowRoleForm(false)}>
                                <div style={{
                                    background: 'var(--surface)', borderRadius: 12, padding: 0,
                                    width: 420, maxWidth: '90vw',
                                    boxShadow: '0 20px 60px rgba(0,0,0,0.3)',
                                    border: '1px solid var(--border-2)',
                                    overflow: 'hidden',
                                }} onClick={e => e.stopPropagation()}>
                                    <div style={{
                                        display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                                        padding: '18px 24px', borderBottom: '1px solid var(--border-2)',
                                    }}>
                                        <h3 style={{
                                            margin: 0,
                                            fontSize: 16,
                                            fontWeight: 600,
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 8
                                        }}>
                                            <i className="bi bi-shield-check"/> 新建角色
                                        </h3>
                                        <button className="btn" onClick={() => setShowRoleForm(false)}
                                                style={{
                                                    padding: '4px 8px',
                                                    fontSize: 16,
                                                    border: 'none',
                                                    background: 'transparent'
                                                }}>
                                            <i className="bi bi-x-lg"/>
                                        </button>
                                    </div>
                                    <div style={{padding: 24}}>
                                        <div style={{marginBottom: 18}}>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 6,
                                                fontSize: 13,
                                                fontWeight: 600,
                                                color: 'var(--text-2)'
                                            }}>角色名称</label>
                                            <input
                                                value={formData.name}
                                                onChange={e => setFormData({...formData, name: e.target.value})}
                                                placeholder="输入角色名称"
                                                autoFocus
                                                style={{
                                                    width: '100%', padding: '10px 14px', borderRadius: 8,
                                                    border: '1px solid var(--border-2)', background: 'var(--surface-2)',
                                                    color: 'var(--text)', fontSize: 14, boxSizing: 'border-box',
                                                    outline: 'none',
                                                }}
                                                onFocus={e => e.currentTarget.style.borderColor = 'var(--accent)'}
                                                onBlur={e => e.currentTarget.style.borderColor = 'var(--border-2)'}
                                            />
                                        </div>
                                        <div style={{marginBottom: 24}}>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 6,
                                                fontSize: 13,
                                                fontWeight: 600,
                                                color: 'var(--text-2)'
                                            }}>描述</label>
                                            <textarea
                                                value={formData.description}
                                                onChange={e => setFormData({...formData, description: e.target.value})}
                                                placeholder="角色描述"
                                                rows={3}
                                                style={{
                                                    width: '100%',
                                                    padding: '10px 14px',
                                                    borderRadius: 8,
                                                    border: '1px solid var(--border-2)',
                                                    background: 'var(--surface-2)',
                                                    color: 'var(--text)',
                                                    fontSize: 14,
                                                    resize: 'vertical',
                                                    boxSizing: 'border-box',
                                                    outline: 'none',
                                                }}
                                                onFocus={e => e.currentTarget.style.borderColor = 'var(--accent)'}
                                                onBlur={e => e.currentTarget.style.borderColor = 'var(--border-2)'}
                                            />
                                        </div>
                                        <div style={{display: 'flex', justifyContent: 'flex-end', gap: 10}}>
                                            <button className="btn" onClick={() => setShowRoleForm(false)}
                                                    style={{padding: '8px 20px', borderRadius: 8}}>取消
                                            </button>
                                            <button className="btn btn-default" onClick={async () => {
                                                if (!formData.name.trim()) return alert('请输入角色名称');
                                                try {
                                                    await apiRequest(cmdbBase, '/roles', {
                                                        method: 'POST',
                                                        body: formData
                                                    });
                                                    setShowRoleForm(false);
                                                    fetchRoles();
                                                } catch (e) {
                                                    alert(e.message);
                                                }
                                            }} style={{
                                                padding: '8px 20px',
                                                borderRadius: 8,
                                                display: 'flex',
                                                alignItems: 'center',
                                                gap: 6
                                            }}>
                                                <i className="bi bi-check-lg"/> 创建
                                            </button>
                                        </div>
                                    </div>
                                </div>
                            </div>
                        )}

                        {/* Group Create Modal */}
                        {showGroupForm && (
                            <div style={{
                                position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.5)',
                                display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000,
                            }} onClick={() => setShowGroupForm(false)}>
                                <div style={{
                                    background: 'var(--surface)', borderRadius: 12, padding: 0,
                                    width: 420, maxWidth: '90vw',
                                    boxShadow: '0 20px 60px rgba(0,0,0,0.3)',
                                    border: '1px solid var(--border-2)',
                                    overflow: 'hidden',
                                }} onClick={e => e.stopPropagation()}>
                                    <div style={{
                                        display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                                        padding: '18px 24px', borderBottom: '1px solid var(--border-2)',
                                    }}>
                                        <h3 style={{
                                            margin: 0,
                                            fontSize: 16,
                                            fontWeight: 600,
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 8
                                        }}>
                                            <i className="bi bi-layers"/> 新建用户组
                                        </h3>
                                        <button className="btn" onClick={() => setShowGroupForm(false)}
                                                style={{
                                                    padding: '4px 8px',
                                                    fontSize: 16,
                                                    border: 'none',
                                                    background: 'transparent'
                                                }}>
                                            <i className="bi bi-x-lg"/>
                                        </button>
                                    </div>
                                    <div style={{padding: 24}}>
                                        <div style={{marginBottom: 18}}>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 6,
                                                fontSize: 13,
                                                fontWeight: 600,
                                                color: 'var(--text-2)'
                                            }}>用户组名称</label>
                                            <input
                                                value={formData.name}
                                                onChange={e => setFormData({...formData, name: e.target.value})}
                                                placeholder="输入用户组名称"
                                                autoFocus
                                                style={{
                                                    width: '100%', padding: '10px 14px', borderRadius: 8,
                                                    border: '1px solid var(--border-2)', background: 'var(--surface-2)',
                                                    color: 'var(--text)', fontSize: 14, boxSizing: 'border-box',
                                                    outline: 'none',
                                                }}
                                                onFocus={e => e.currentTarget.style.borderColor = 'var(--accent)'}
                                                onBlur={e => e.currentTarget.style.borderColor = 'var(--border-2)'}
                                            />
                                        </div>
                                        <div style={{marginBottom: 24}}>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 6,
                                                fontSize: 13,
                                                fontWeight: 600,
                                                color: 'var(--text-2)'
                                            }}>描述</label>
                                            <textarea
                                                value={formData.description}
                                                onChange={e => setFormData({...formData, description: e.target.value})}
                                                placeholder="用户组描述"
                                                rows={3}
                                                style={{
                                                    width: '100%',
                                                    padding: '10px 14px',
                                                    borderRadius: 8,
                                                    border: '1px solid var(--border-2)',
                                                    background: 'var(--surface-2)',
                                                    color: 'var(--text)',
                                                    fontSize: 14,
                                                    resize: 'vertical',
                                                    boxSizing: 'border-box',
                                                    outline: 'none',
                                                }}
                                                onFocus={e => e.currentTarget.style.borderColor = 'var(--accent)'}
                                                onBlur={e => e.currentTarget.style.borderColor = 'var(--border-2)'}
                                            />
                                        </div>
                                        <div style={{display: 'flex', justifyContent: 'flex-end', gap: 10}}>
                                            <button className="btn" onClick={() => setShowGroupForm(false)}
                                                    style={{padding: '8px 20px', borderRadius: 8}}>取消
                                            </button>
                                            <button className="btn btn-default" onClick={async () => {
                                                if (!formData.name.trim()) return alert('请输入用户组名称');
                                                try {
                                                    await apiRequest(cmdbBase, '/user-groups', {
                                                        method: 'POST',
                                                        body: formData
                                                    });
                                                    setShowGroupForm(false);
                                                    fetchGroups();
                                                } catch (e) {
                                                    alert(e.message);
                                                }
                                            }} style={{
                                                padding: '8px 20px',
                                                borderRadius: 8,
                                                display: 'flex',
                                                alignItems: 'center',
                                                gap: 6
                                            }}>
                                                <i className="bi bi-check-lg"/> 创建
                                            </button>
                                        </div>
                                    </div>
                                </div>
                            </div>
                        )}

                        {/* Add Group Member Modal */}
                        {showGroupMemberForm && (
                            <div style={{
                                position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.5)',
                                display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000,
                            }} onClick={() => setShowGroupMemberForm(false)}>
                                <div style={{
                                    background: 'var(--surface)', borderRadius: 12, padding: 28,
                                    width: 400, maxWidth: '90vw',
                                }} onClick={e => e.stopPropagation()}>
                                    <h3 style={{
                                        margin: '0 0 16px',
                                        fontSize: 18
                                    }}>添加成员到「{selectedGroup?.name}」</h3>
                                    <div style={{
                                        display: 'flex',
                                        flexDirection: 'column',
                                        gap: 4,
                                        maxHeight: 300,
                                        overflowY: 'auto'
                                    }}>
                                        {users.map(u => {
                                            const isMember = groupMembers.some(m => m.user_id === u.id);
                                            return (
                                                <div key={u.id}
                                                     onClick={async () => {
                                                         if (isMember) return;
                                                         try {
                                                             await apiRequest(cmdbBase, `/user-groups/${selectedGroup.id}/members`, {
                                                                 method: 'POST',
                                                                 body: {user_ids: [u.id]},
                                                             });
                                                             selectGroup(selectedGroup);
                                                         } catch (e) {
                                                             alert(e.message);
                                                         }
                                                     }}
                                                     style={{
                                                         padding: '8px 12px',
                                                         borderRadius: 6,
                                                         cursor: isMember ? 'default' : 'pointer',
                                                         background: 'var(--surface-2)',
                                                         opacity: isMember ? 0.5 : 1,
                                                         display: 'flex',
                                                         alignItems: 'center',
                                                         gap: 8,
                                                     }}>
                                                    <i className="bi bi-person-circle"/>
                                                    <span>{u.username}</span>
                                                    {isMember && <span style={{
                                                        marginLeft: 'auto',
                                                        fontSize: 12,
                                                        color: 'var(--accent)'
                                                    }}>已添加</span>}
                                                </div>
                                            );
                                        })}
                                    </div>
                                    <div style={{marginTop: 16, display: 'flex', justifyContent: 'flex-end'}}>
                                        <button className="btn" onClick={() => setShowGroupMemberForm(false)}>关闭
                                        </button>
                                    </div>
                                </div>
                            </div>
                        )}

                        {/* Resource Permission Modal */}
                        {showResourcePermForm && (
                            <div style={{
                                position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.5)',
                                display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000,
                            }} onClick={() => setShowResourcePermForm(false)}>
                                <div style={{
                                    background: 'var(--surface)', borderRadius: 12, padding: 28,
                                    width: 640, maxWidth: '94vw',
                                }} onClick={e => e.stopPropagation()}>
                                    <div style={{
                                        display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16
                                    }}>
                                        <h3 style={{margin: 0, fontSize: 18}}>新建资源权限</h3>
                                        <button className="btn" onClick={() => setShowResourcePermForm(false)}
                                                style={{padding: '4px 8px', fontSize: 16, border: 'none', background: 'transparent'}}>
                                            <i className="bi bi-x-lg"/>
                                        </button>
                                    </div>
                                    <div style={{
                                        display: 'grid',
                                        gridTemplateColumns: '1fr 1fr',
                                        gap: 12,
                                        marginBottom: 14
                                    }}>
                                        <div>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 4,
                                                fontSize: 13,
                                                color: 'var(--text-2)'
                                            }}>资源类型</label>
                                            <select value={resourceForm.resource_type}
                                                    onChange={e => setResourceForm({
                                                        ...resourceForm,
                                                        resource_type: e.target.value
                                                    })}
                                                    style={selectStyle}>
                                                <option value="">请选择资源类型</option>
                                                {[...new Set(permissions.map(p => p.resource_type).filter(Boolean))].sort().map(t => (
                                                    <option key={t} value={t}>{t}</option>
                                                ))}
                                            </select>
                                            <div style={{
                                                marginTop: 4,
                                                fontSize: 11,
                                                color: 'var(--text-3)',
                                                lineHeight: 1.5,
                                            }}>选择要授权的模块。与下方权限代码的前缀一致，例如选 host 则授权主机相关操作。</div>
                                        </div>
                                        <div>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 4,
                                                fontSize: 13,
                                                color: 'var(--text-2)'
                                            }}>资源ID</label>
                                            <input value={resourceForm.resource_id}
                                                   onChange={e => setResourceForm({
                                                       ...resourceForm,
                                                       resource_id: e.target.value
                                                   })}
                                                   placeholder="填 * 或具体资源UUID"
                                                   style={inputStyle}/>
                                            <div style={{
                                                marginTop: 4,
                                                fontSize: 11,
                                                color: 'var(--text-3)',
                                                lineHeight: 1.5,
                                            }}>填 <code style={{background: 'var(--surface-2)', padding: '0 3px', borderRadius: 3}}>*</code> 表示对该类型所有资源生效；也可填具体资源的UUID（如主机ID）只对该资源授权。</div>
                                        </div>
                                        <div ref={permSelectRef} style={{position: 'relative', gridColumn: '1 / -1'}}>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 4,
                                                fontSize: 13,
                                                color: 'var(--text-2)'
                                            }}>权限代码 (可多选)</label>
                                            <div style={{...selectStyle, height: 'auto', minHeight: 40, padding: 4, display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 4, gridColumn: '1 / -1'}}
                                                 onClick={() => setPermDropdownOpen(o => !o)}>
                                                {resourceForm.permission_codes.length === 0 ? (
                                                    <span style={{padding: '4px 8px', color: 'var(--text-3)', fontSize: 14}}>选择权限</span>
                                                ) : (
                                                    resourceForm.permission_codes.map(code => {
                                                        const p = permissions.find(x => x.code === code);
                                                        return (
                                                            <span key={code} onClick={e => {
                                                                e.stopPropagation();
                                                                setResourceForm({
                                                                    ...resourceForm,
                                                                    permission_codes: resourceForm.permission_codes.filter(c => c !== code),
                                                                });
                                                            }} style={{
                                                                display: 'inline-flex', alignItems: 'center', gap: 4,
                                                                padding: '3px 8px', borderRadius: 6, fontSize: 12,
                                                                background: 'rgba(59,130,246,0.12)', color: '#3b82f6',
                                                                cursor: 'pointer',
                                                            }}>
                                                                {p ? p.name : code}
                                                                <i className="bi bi-x-lg" style={{fontSize: 10}}/>
                                                            </span>
                                                        );
                                                    })
                                                )}
                                                <i className="bi bi-chevron-down" style={{marginLeft: 'auto', marginRight: 6, color: 'var(--text-3)', fontSize: 12}}/>
                                            </div>
                                            {permDropdownOpen && (
                                                <div style={{
                                                    position: 'absolute', zIndex: 1100, background: 'var(--surface)',
                                                    border: '1px solid var(--border-2)', borderRadius: 8,
                                                    boxShadow: '0 10px 30px rgba(0,0,0,0.2)', padding: 8,
                                                    width: '100%', marginTop: 4,
                                                }} onClick={e => e.stopPropagation()}>
                                                    <input
                                                        autoFocus
                                                        value={permSearch}
                                                        onChange={e => setPermSearch(e.target.value)}
                                                        placeholder="搜索权限..."
                                                        style={{...inputStyle, marginBottom: 6}}
                                                    />
                                                    <div style={{maxHeight: 220, overflowY: 'auto'}}>
                                                        {permissions
                                                            .filter(p => !permSearch ||
                                                                (p.code && p.code.toLowerCase().includes(permSearch.toLowerCase())) ||
                                                                (p.name && p.name.toLowerCase().includes(permSearch.toLowerCase())) ||
                                                                (p.description && p.description.toLowerCase().includes(permSearch.toLowerCase())))
                                                            .map(p => {
                                                                const checked = resourceForm.permission_codes.includes(p.code);
                                                                return (
                                                                    <div key={p.id} onClick={() => setResourceForm({
                                                                        ...resourceForm,
                                                                        permission_codes: checked
                                                                            ? resourceForm.permission_codes.filter(c => c !== p.code)
                                                                            : [...resourceForm.permission_codes, p.code],
                                                                    })} style={{
                                                                        display: 'flex', alignItems: 'center', gap: 8,
                                                                        padding: '6px 8px', borderRadius: 6, cursor: 'pointer',
                                                                        background: checked ? 'rgba(59,130,246,0.12)' : 'transparent',
                                                                    }}>
                                                                        <input type="checkbox" checked={checked} readOnly
                                                                               style={{accentColor: '#3b82f6', cursor: 'pointer', pointerEvents: 'none'}}/>
                                                                        <div style={{flex: 1, minWidth: 0}}>
                                                                            <div style={{fontSize: 13, color: 'var(--text)', fontWeight: 500}}>{p.name}</div>
                                                                            <div style={{fontSize: 11, color: 'var(--text-3)'}}>{p.code}</div>
                                                                        </div>
                                                                    </div>
                                                                );
                                                            })}
                                                        {permissions.filter(p => !permSearch ||
                                                            (p.code && p.code.toLowerCase().includes(permSearch.toLowerCase())) ||
                                                            (p.name && p.name.toLowerCase().includes(permSearch.toLowerCase())) ||
                                                            (p.description && p.description.toLowerCase().includes(permSearch.toLowerCase()))).length === 0 && (
                                                            <div style={{padding: 12, textAlign: 'center', color: 'var(--text-3)', fontSize: 13}}>无匹配权限</div>
                                                        )}
                                                    </div>
                                                </div>
                                            )}
                                        </div>
                                        <div>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 4,
                                                fontSize: 13,
                                                color: 'var(--text-2)'
                                            }}>效果</label>
                                            <select value={resourceForm.effect}
                                                    onChange={e => setResourceForm({
                                                        ...resourceForm,
                                                        effect: e.target.value
                                                    })}
                                                    style={selectStyle}>
                                                <option value="allow">允许</option>
                                                <option value="deny">拒绝</option>
                                            </select>
                                        </div>
                                        <div>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 4,
                                                fontSize: 13,
                                                color: 'var(--text-2)'
                                            }}>用户 (可选)</label>
                                            <select value={resourceForm.user_id}
                                                    onChange={e => setResourceForm({
                                                        ...resourceForm,
                                                        user_id: e.target.value
                                                    })}
                                                    style={selectStyle}>
                                                <option value="">选择用户</option>
                                                {users.map(u => (
                                                    <option key={u.id} value={u.id}>{u.username}</option>
                                                ))}
                                            </select>
                                        </div>
                                        <div>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 4,
                                                fontSize: 13,
                                                color: 'var(--text-2)'
                                            }}>用户组 (可选)</label>
                                            <select value={resourceForm.group_id}
                                                    onChange={e => setResourceForm({
                                                        ...resourceForm,
                                                        group_id: e.target.value
                                                    })}
                                                    style={selectStyle}>
                                                <option value="">选择用户组</option>
                                                {groups.map(g => (
                                                    <option key={g.id} value={g.id}>{g.name}</option>
                                                ))}
                                            </select>
                                        </div>
                                    </div>
                                    <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8}}>
                                        <button className="btn" onClick={() => setShowResourcePermForm(false)}>取消
                                        </button>
                                        <button className="btn btn-default" onClick={async () => {
                                            if (!resourceForm.resource_type || !resourceForm.resource_id || !resourceForm.permission_codes.length) {
                                                return alert('请填写资源类型、资源ID和权限代码');
                                            }
                                            try {
                                                const {permission_codes, ...rest} = resourceForm;
                                                await apiRequest(cmdbBase, '/resource-permissions', {
                                                    method: 'POST', body: {...rest, permission_codes},
                                                });
                                                setShowResourcePermForm(false);
                                                setResourceForm({
                                                    resource_type: '', resource_id: '', user_id: '',
                                                    group_id: '', role_id: '', permission_codes: [], effect: 'allow',
                                                });
                                                setPermSearch('');
                                                setPermDropdownOpen(false);
                                                fetchResourcePerms();
                                            } catch (e) {
                                                alert(e.message);
                                            }
                                        }}>创建
                                        </button>
                                    </div>
                                </div>
                            </div>
                        )}
                        {/* Data Scope Form Modal */}
                        {showDataScopeForm && (
                            <div style={{
                                position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.5)',
                                display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000,
                            }} onClick={() => setShowDataScopeForm(false)}>
                                <div style={{
                                    background: 'var(--surface)', borderRadius: 12, padding: 24,
                                    width: 520, maxWidth: '90vw',
                                    boxShadow: '0 20px 60px rgba(0,0,0,0.3)',
                                    border: '1px solid var(--border-2)',
                                    maxHeight: '90vh', overflowY: 'auto'
                                }} onClick={e => e.stopPropagation()}>
                                    <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16}}>
                                        <h3 style={{margin: 0, fontSize: 16, fontWeight: 600}}>
                                            {dataScopeForm.id ? '编辑数据权限策略' : '新建数据权限策略'}
                                        </h3>
                                        <button className="btn-close" style={{border: 'none', background: 'transparent', cursor: 'pointer', fontSize: 18}} onClick={() => setShowDataScopeForm(false)}>×</button>
                                    </div>
                                    <div style={{display: 'flex', flexDirection: 'column', gap: 14, marginBottom: 20}}>
                                        <div>
                                            <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-2)', fontWeight: 500}}>
                                                策略名称 <span style={{color: '#ef4444'}}>*</span>
                                            </label>
                                            <input
                                                type="text"
                                                value={dataScopeForm.name}
                                                onChange={e => setDataScopeForm({...dataScopeForm, name: e.target.value})}
                                                placeholder="例如：开发人员仅看本人主机 / 测试组查看测试环境"
                                                style={inputStyle}
                                            />
                                        </div>
                                        <div>
                                            <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-2)'}}>描述说明</label>
                                            <input
                                                type="text"
                                                value={dataScopeForm.description}
                                                onChange={e => setDataScopeForm({...dataScopeForm, description: e.target.value})}
                                                placeholder="简短描述该策略的适用范围"
                                                style={inputStyle}
                                            />
                                        </div>
                                        <div>
                                            <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-2)', fontWeight: 500}}>
                                                目标模型 <span style={{color: '#ef4444'}}>*</span>
                                            </label>
                                            <select
                                                value={dataScopeForm.model_id}
                                                onChange={e => setDataScopeForm({...dataScopeForm, model_id: e.target.value})}
                                                style={selectStyle}
                                            >
                                                <option value="">请选择模型 (留空则对所有模型生效)</option>
                                                {models.map(m => (
                                                    <option key={m.id} value={m.id}>
                                                        {m.display_name || m.name} ({m.id})
                                                    </option>
                                                ))}
                                            </select>
                                        </div>
                                        <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12}}>
                                            <div>
                                                <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-2)'}}>授权角色</label>
                                                <select
                                                    value={dataScopeForm.role_id}
                                                    onChange={e => setDataScopeForm({...dataScopeForm, role_id: e.target.value, user_id: '', group_id: ''})}
                                                    style={selectStyle}
                                                >
                                                    <option value="">不指定角色</option>
                                                    {roles.map(r => (
                                                        <option key={r.id} value={r.id}>{r.name}</option>
                                                    ))}
                                                </select>
                                            </div>
                                            <div>
                                                <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-2)'}}>授权用户组</label>
                                                <select
                                                    value={dataScopeForm.group_id}
                                                    onChange={e => setDataScopeForm({...dataScopeForm, group_id: e.target.value, role_id: '', user_id: ''})}
                                                    style={selectStyle}
                                                >
                                                    <option value="">不指定用户组</option>
                                                    {groups.map(g => (
                                                        <option key={g.id} value={g.id}>{g.name}</option>
                                                    ))}
                                                </select>
                                            </div>
                                        </div>
                                        <div>
                                            <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-2)'}}>授权指定用户</label>
                                            <select
                                                value={dataScopeForm.user_id}
                                                onChange={e => setDataScopeForm({...dataScopeForm, user_id: e.target.value, role_id: '', group_id: ''})}
                                                style={selectStyle}
                                            >
                                                <option value="">不指定单一用户</option>
                                                {users.map(u => (
                                                    <option key={u.id} value={u.id}>{u.username}</option>
                                                ))}
                                            </select>
                                        </div>
                                        <div>
                                            <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-2)', fontWeight: 500}}>
                                                数据范围类型 <span style={{color: '#ef4444'}}>*</span>
                                            </label>
                                            <select
                                                value={dataScopeForm.scope_type}
                                                onChange={e => setDataScopeForm({...dataScopeForm, scope_type: e.target.value})}
                                                style={selectStyle}
                                            >
                                                <option value="self">仅本人数据 (创建者/维护人/负责人为当前用户)</option>
                                                <option value="group">本组数据 (创建者/维护人属于同用户组或实例组匹配)</option>
                                                <option value="custom">自定义字段条件 (JSON 过滤规则)</option>
                                                <option value="all">全部数据 (无行级限制)</option>
                                            </select>
                                        </div>
                                        {dataScopeForm.scope_type === 'custom' && (
                                            <div>
                                                <label style={{display: 'block', marginBottom: 4, fontSize: 13, color: 'var(--text-2)'}}>
                                                    自定义过滤条件 (JSON)
                                                </label>
                                                <textarea
                                                    value={dataScopeForm.custom_filter}
                                                    onChange={e => setDataScopeForm({...dataScopeForm, custom_filter: e.target.value})}
                                                    placeholder='例如: {"env": "test", "status": "active"}'
                                                    rows={3}
                                                    style={{...inputStyle, fontFamily: 'monospace', fontSize: 12}}
                                                />
                                                <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 4}}>
                                                    填写 JSON 格式的键值匹配规则，过滤模型实例 data 中的属性字段。
                                                </div>
                                            </div>
                                        )}
                                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                            <input
                                                type="checkbox"
                                                id="scope-enabled"
                                                checked={dataScopeForm.enabled}
                                                onChange={e => setDataScopeForm({...dataScopeForm, enabled: e.target.checked})}
                                                style={{width: 16, height: 16, cursor: 'pointer'}}
                                            />
                                            <label htmlFor="scope-enabled" style={{fontSize: 13, cursor: 'pointer'}}>
                                                启用该数据权限策略
                                            </label>
                                        </div>
                                    </div>
                                    <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8}}>
                                        <button className="btn" onClick={() => setShowDataScopeForm(false)}>取消</button>
                                        <button className="btn" onClick={async () => {
                                            if (!dataScopeForm.name) {
                                                return alert('请填写策略名称');
                                            }
                                            try {
                                                if (dataScopeForm.id) {
                                                    await apiRequest(cmdbBase, `/data-scopes/${dataScopeForm.id}`, {
                                                        method: 'PUT', body: dataScopeForm,
                                                    });
                                                } else {
                                                    await apiRequest(cmdbBase, '/data-scopes', {
                                                        method: 'POST', body: dataScopeForm,
                                                    });
                                                }
                                                setShowDataScopeForm(false);
                                                fetchDataScopes();
                                            } catch (e) {
                                                alert(e.message);
                                            }
                                        }}>
                                            {dataScopeForm.id ? '保存' : '创建'}
                                        </button>
                                    </div>
                                </div>
                            </div>
                        )}
                        {/* User Create Modal */}
                        {showUserForm && (
                            <div style={{
                                position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.5)',
                                display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000,
                            }} onClick={() => setShowUserForm(false)}>
                                <div style={{
                                    background: 'var(--surface)', borderRadius: 12, padding: 0,
                                    width: 420, maxWidth: '90vw',
                                    boxShadow: '0 20px 60px rgba(0,0,0,0.3)',
                                    border: '1px solid var(--border-2)',
                                    overflow: 'hidden',
                                }} onClick={e => e.stopPropagation()}>
                                    <div style={{
                                        display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                                        padding: '18px 24px', borderBottom: '1px solid var(--border-2)',
                                    }}>
                                        <h3 style={{
                                            margin: 0,
                                            fontSize: 16,
                                            fontWeight: 600,
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 8
                                        }}>
                                            <i className="bi bi-person-plus"/> 新建用户
                                        </h3>
                                        <button className="btn" onClick={() => setShowUserForm(false)}
                                                style={{
                                                    padding: '4px 8px',
                                                    fontSize: 16,
                                                    border: 'none',
                                                    background: 'transparent'
                                                }}>
                                            <i className="bi bi-x-lg"/>
                                        </button>
                                    </div>
                                    <div style={{padding: 24}}>
                                        <div style={{marginBottom: 18}}>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 6,
                                                fontSize: 13,
                                                fontWeight: 600,
                                                color: 'var(--text-2)'
                                            }}>用户名</label>
                                            <input
                                                value={userForm.username}
                                                onChange={e => setUserForm({...userForm, username: e.target.value})}
                                                placeholder="请输入用户名"
                                                style={inputStyle}
                                            />
                                        </div>
                                        <div style={{marginBottom: 18}}>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 6,
                                                fontSize: 13,
                                                fontWeight: 600,
                                                color: 'var(--text-2)'
                                            }}>密码</label>
                                            <input
                                                type="password"
                                                value={userForm.password}
                                                onChange={e => setUserForm({...userForm, password: e.target.value})}
                                                placeholder="请输入密码（至少6位）"
                                                style={inputStyle}
                                            />
                                        </div>
                                    </div>
                                    <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8, padding: '0 24px 24px'}}>
                                        <button className="btn" onClick={() => setShowUserForm(false)}>取消</button>
                                        <button className="btn btn-default" onClick={handleCreateUser}>创建</button>
                                    </div>
                                </div>
                            </div>
                        )}
                        {/* Change Password Modal */}
                        {showPasswordForm && passwordUser && (
                            <div style={{
                                position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.5)',
                                display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000,
                            }} onClick={() => setShowPasswordForm(false)}>
                                <div style={{
                                    background: 'var(--surface)', borderRadius: 12, padding: 0,
                                    width: 420, maxWidth: '90vw',
                                    boxShadow: '0 20px 60px rgba(0,0,0,0.3)',
                                    border: '1px solid var(--border-2)',
                                    overflow: 'hidden',
                                }} onClick={e => e.stopPropagation()}>
                                    <div style={{
                                        display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                                        padding: '18px 24px', borderBottom: '1px solid var(--border-2)',
                                    }}>
                                        <h3 style={{
                                            margin: 0,
                                            fontSize: 16,
                                            fontWeight: 600,
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 8
                                        }}>
                                            <i className="bi bi-key"/> 修改密码 - {passwordUser.username}
                                        </h3>
                                        <button className="btn" onClick={() => setShowPasswordForm(false)}
                                                style={{
                                                    padding: '4px 8px',
                                                    fontSize: 16,
                                                    border: 'none',
                                                    background: 'transparent'
                                                }}>
                                            <i className="bi bi-x-lg"/>
                                        </button>
                                    </div>
                                    <div style={{padding: 24}}>
                                        <div style={{marginBottom: 18}}>
                                            <label style={{
                                                display: 'block',
                                                marginBottom: 6,
                                                fontSize: 13,
                                                fontWeight: 600,
                                                color: 'var(--text-2)'
                                            }}>新密码</label>
                                            <input
                                                type="password"
                                                value={newPassword}
                                                onChange={e => setNewPassword(e.target.value)}
                                                placeholder="请输入新密码（至少6位）"
                                                style={inputStyle}
                                                onKeyDown={e => e.key === 'Enter' && handleChangePassword()}
                                            />
                                        </div>
                                    </div>
                                    <div style={{display: 'flex', justifyContent: 'flex-end', gap: 8, padding: '0 24px 24px'}}>
                                        <button className="btn" onClick={() => setShowPasswordForm(false)}>取消</button>
                                        <button className="btn btn-default" onClick={handleChangePassword}>确认修改</button>
                                    </div>
                                </div>
                            </div>
                        )}
                    </div>
                </div>
            </div>
        </div>
    );
}

const inputStyle = {
    width: '100%', padding: '8px 12px', borderRadius: 6,
    border: '1px solid var(--border-2)', background: 'var(--surface-2)',
    color: 'var(--text)', fontSize: 14, boxSizing: 'border-box',
};

const selectStyle = {
    ...inputStyle,
    appearance: 'none',
    WebkitAppearance: 'none',
    MozAppearance: 'none',
    cursor: 'pointer',
    paddingRight: 30,
    backgroundImage: "url(\"data:image/svg+xml;utf8,<svg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 12 12'><path fill='gray' d='M6 8.5L1.5 4h9z'/></svg>\")",
    backgroundRepeat: 'no-repeat',
    backgroundPosition: 'right 10px center',
};
