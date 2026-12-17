import React, {useState, useCallback, useEffect} from 'react';
import {useNavigate} from 'react-router-dom';
import {useAuth} from '../AuthContext';
import {useTheme} from '../ThemeContext';
import {getLoginPageBranding, getCmdbApiBase, isRegistrationEnabled, isArkLoginEnabled, getLoginMode, resolveBrandImageUrl} from '../config';
import {api} from '../api';
import Modal from '../components/Modal';
import {useToast} from '../components/Toast';

export default function LoginPage() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {login, register, applyAuth} = useAuth();
    const toast = useToast();
    const [form, setForm] = useState({username: '', password: ''});
    const [submitting, setSubmitting] = useState(false);
    const [showPassword, setShowPassword] = useState(false);
    const [showChangePassword, setShowChangePassword] = useState(false);
    const [newPassword, setNewPassword] = useState('');
    const [changePasswordError, setChangePasswordError] = useState('');
    const [pendingAuth, setPendingAuth] = useState(null);
    const [isFirstUse, setIsFirstUse] = useState(false);

    const b = getLoginPageBranding() || {};
    const enableRegistration = isRegistrationEnabled();
    const arkLoginEnabled = isArkLoginEnabled();
    const loginMode = getLoginMode();
    const showArk = (loginMode === 'ark' || loginMode === 'all') && arkLoginEnabled;
    const showNormal = loginMode === 'common' || loginMode === 'all';
    const showTabs = showArk && showNormal;
    // login_mode=ark 但方舟未启用时，两种登录都不可用：必须明确提示，不能静默回落到普通登录
    // （后端会以 login_mode=ark 拒绝普通登录，静默回落只会让用户反复撞 403）。
    const noLoginAvailable = !showArk && !showNormal;
    const [loginTab, setLoginTab] = useState(showArk && !showNormal ? 'ark' : 'normal');

    const isImage = (val) => /\.(png|jpe?g|gif|svg|ico|webp|bmp)$/i.test(val);
    const resolveImagePath = (val) => isImage(val) ? resolveBrandImageUrl(val) : val;

    useEffect(() => {
        const cmdbBase = getCmdbApiBase();
        fetch(`${cmdbBase}/api/auth/check-first-use`)
            .then(res => res.ok ? res.json() : null)
            .then(data => {
                if (data?.is_first_use) setIsFirstUse(true);
            })
            .catch(() => {
            });
    }, []);

    const checkDefaultPassword = useCallback(async (token) => {
        try {
            const cmdbBase = getCmdbApiBase();
            const res = await fetch(`${cmdbBase}/api/auth/check-default-password`, {
                headers: {Authorization: `Bearer ${token}`},
            });
            if (res.ok) {
                const data = await res.json();
                return data.is_default_password;
            }
        } catch (e) {
            console.error('检查默认密码失败:', e);
        }
        return false;
    }, []);

    const handleChangePassword = async () => {
        setChangePasswordError('');
        if (!newPassword) {
            setChangePasswordError('请输入新密码');
            return;
        }
        if (newPassword.length < 6) {
            setChangePasswordError('密码长度不能少于6位');
            return;
        }
        try {
            const cmdbBase = getCmdbApiBase();
            const res = await fetch(`${cmdbBase}/api/users/${pendingAuth.user.id}/password`, {
                method: 'PUT',
                headers: {
                    'Content-Type': 'application/json',
                    Authorization: `Bearer ${pendingAuth.token}`,
                },
                body: JSON.stringify({password: newPassword}),
            });
            if (res.ok) {
                applyAuth(pendingAuth);
                setShowChangePassword(false);
                setPendingAuth(null);
                setNewPassword('');
                setIsFirstUse(false);
                toast.success('密码修改成功');
                navigate(b.redirect_after_login || '/chat', {replace: true});
            } else {
                const err = await res.json();
                setChangePasswordError(err.error || '修改密码失败');
            }
        } catch (e) {
            setChangePasswordError('修改密码失败: ' + e.message);
        }
    };

    const handleAction = async (action) => {
        if (noLoginAvailable) {
            toast.error('方舟登录未启用，请联系管理员在「配置管理 → 方舟登录」中启用');
            return;
        }
        if (!form.username.trim() || !form.password) {
            toast.error('请输入用户名和密码');
            return;
        }
        setSubmitting(true);
        await new Promise(r => setTimeout(r, 0));
        try {
            let authPayload;
            if (action === 'register') {
                authPayload = await api.register({username: form.username, password: form.password});
            } else if (action === 'ark') {
                authPayload = await api.arkLogin({username: form.username, password: form.password});
            } else {
                authPayload = await api.login({username: form.username, password: form.password});
            }
            if (action === 'ark') {
                applyAuth(authPayload);
                toast.success('登录成功');
                navigate(b.redirect_after_login || '/chat', {replace: true});
                setSubmitting(false);
                return;
            }
            const isDefault = await checkDefaultPassword(authPayload.token);
            if (isDefault) {
                setPendingAuth(authPayload);
                setShowChangePassword(true);
            } else {
                applyAuth(authPayload);
                toast.success(action === 'register' ? '注册成功' : '登录成功');
                navigate(b.redirect_after_login || '/chat', {replace: true});
            }
        } catch (error) {
            console.error(error);
            toast.error(error.message || (action === 'register' ? '注册失败' : '登录失败'));
        }
        setSubmitting(false);
    };

    return (
        <div className="lp-page">
            <div className="lp-inner">
                <div className="lp-right">
                    <div className="lp-card">
                        <button
                            className="lp-theme-toggle"
                            onClick={toggleTheme}
                            title="切换主题"
                        >
                            <i className={`bi ${theme === 'dark' ? 'bi-sun' : 'bi-moon'}`}></i>
                        </button>

                        <div className="lp-card-heading">欢迎登录</div>
                        <div className="lp-card-sub">
                            {noLoginAvailable
                                ? '方舟登录未启用，请联系管理员在「配置管理 → 方舟登录」中启用'
                                : (loginTab === 'ark' ? '请使用您的方舟认证账号登录系统' : '请使用您的CMDB认证账号登录系统')}
                        </div>

                        {showTabs && (
                            <div className="lp-tabs" role="tablist">
                                <button
                                    type="button"
                                    role="tab"
                                    aria-selected={loginTab === 'normal'}
                                    className={`lp-tab ${loginTab === 'normal' ? 'active' : ''}`}
                                    onClick={() => setLoginTab('normal')}
                                >
                                    <i className="bi bi-person-circle"></i>
                                    普通登录
                                </button>
                                <button
                                    type="button"
                                    role="tab"
                                    aria-selected={loginTab === 'ark'}
                                    className={`lp-tab ${loginTab === 'ark' ? 'active' : ''}`}
                                    onClick={() => setLoginTab('ark')}
                                >
                                    <img className="lp-tab-icon" src="/config/imgs/ark.png" alt="ark"/>
                                    方舟登录
                                </button>
                            </div>
                        )}

                        <div className="lp-input-group">
                            <i className="bi bi-person"></i>
                            <input
                                value={form.username}
                                onChange={(event) => setForm((prev) => ({...prev, username: event.target.value}))}
                                placeholder="请输入用户名"
                                autoFocus
                            />
                        </div>

                        <div className="lp-input-group">
                            <i className="bi bi-lock"></i>
                            <input
                                type={showPassword ? 'text' : 'password'}
                                value={form.password}
                                onChange={(event) => setForm((prev) => ({...prev, password: event.target.value}))}
                                placeholder="请输入密码"
                                onKeyDown={(event) => {
                                    if (event.key === 'Enter') {
                                        handleAction(loginTab === 'ark' ? 'ark' : 'login');
                                    }
                                }}
                            />
                            <button
                                type="button"
                                className="lp-eye-btn"
                                onClick={() => setShowPassword((prev) => !prev)}
                                tabIndex={-1}
                            >
                                <i className={`bi ${showPassword ? 'bi-eye-slash' : 'bi-eye'}`}></i>
                            </button>
                        </div>

                        <button
                            className="lp-btn lp-btn-primary"
                            onClick={() => handleAction(loginTab === 'ark' ? 'ark' : 'login')}
                            disabled={submitting || noLoginAvailable}
                        >
                            {submitting ? '登录中…' : (loginTab === 'ark' ? '登录' : '登录')}
                        </button>

                        {enableRegistration && loginTab !== 'ark' && (
                            <button
                                className="lp-btn lp-btn-register"
                                onClick={() => handleAction('register')}
                                disabled={submitting}
                            >
                                注册账号
                            </button>
                        )}

                        {isFirstUse && (
                            <div className="lp-hint">
                                首次登录请使用内置管理员账号 admin，初始口令见服务端启动日志，登录后请立即修改密码
                            </div>
                        )}
                    </div>
                </div>
            </div>

            {/* 修改默认密码弹窗 */}
            <Modal
                open={showChangePassword}
                onClose={() => setShowChangePassword(false)}
                title="安全提示"
                type="confirm"
                width={420}
                closable={false}
                closeOnOverlay={false}
                icon="🔐"
                footer={
                    <button
                        className="btn"
                        style={{background: 'transparent'}}
                        onClick={handleChangePassword}
                    >
                        确认修改
                    </button>
                }
            >
                <p style={{margin: '0 0 16px', fontSize: 14, color: 'var(--text)', lineHeight: 1.6}}>
                    当前默认密码不允许登录，存在安全风险。请立即修改密码后继续使用。
                </p>
                <div style={{marginBottom: 16}}>
                    <label style={{
                        display: 'block', marginBottom: 6, fontSize: 13,
                        fontWeight: 600, color: 'var(--text-2)'
                    }}>新密码</label>
                    <input
                        type="password"
                        value={newPassword}
                        onChange={e => setNewPassword(e.target.value)}
                        placeholder="请输入新密码（至少6位）"
                        autoFocus
                        style={{
                            width: '100%', padding: '10px 12px', borderRadius: 6,
                            border: '1px solid var(--border-2)', background: 'var(--surface-2)',
                            color: 'var(--text)', fontSize: 14, boxSizing: 'border-box',
                        }}
                        onKeyDown={e => e.key === 'Enter' && handleChangePassword()}
                    />
                </div>
                {changePasswordError && (
                    <div style={{
                        padding: '10px 12px',
                        borderRadius: 6,
                        background: '#ef444420',
                        color: '#ef4444',
                        fontSize: 13
                    }}>
                        {changePasswordError}
                    </div>
                )}
            </Modal>
        </div>
    );
}
