import React from 'react';
import AppSidebar from './AppSidebar';

function extractFeature(message, fallback = '此功能') {
    if (!message) return fallback;
    const m = message.match(/访问(.+?)的权限/);
    return m ? m[1] : fallback;
}

export function NoPermissionBlock({featureName, message = '您没有访问此功能的权限，请联系管理员'}) {
    const name = featureName || extractFeature(message);
    return (
        <div style={{
            flex: 1,
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            justifyContent: 'center',
            padding: 48,
        }}>
            <div style={{
                width: 72,
                height: 72,
                borderRadius: '50%',
                background: 'var(--surface-2)',
                border: '1px solid var(--border-2)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                marginBottom: 20,
            }}>
                <i className="bi bi-lock-fill" style={{fontSize: 34, color: 'var(--text-3)'}}/>
            </div>
            <h2 style={{color: 'var(--text)', marginBottom: 10, fontSize: 18, fontWeight: 600}}>
                暂无{name}使用权限
            </h2>
            <p style={{color: 'var(--text-2)', maxWidth: 420, textAlign: 'center', fontSize: 14, lineHeight: 1.7, margin: 0}}>
                您可以向管理员申请，授权后再来使用
            </p>
        </div>
    );
}

export default function NoPermissionPage({
    title,
    subtitle,
    featureName,
    brandIcon = 'bi bi-shield-exclamation',
    message = '您没有访问此功能的权限，请联系管理员',
    returnPath,
    theme,
    onToggleTheme,
    username,
    onLogout,
}) {
    const name = featureName || title || extractFeature(message);

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title={title}
                subtitle={subtitle}
                brandIcon={brandIcon}
                theme={theme}
                onToggleTheme={onToggleTheme}
                username={username}
                onLogout={onLogout}
            />
            <div style={{
                flex: 1,
                display: 'flex',
                flexDirection: 'column',
                alignItems: 'center',
                justifyContent: 'center',
                padding: 48,
            }}>
                <div style={{
                    width: 80,
                    height: 80,
                    borderRadius: '50%',
                    background: 'var(--surface-2)',
                    border: '1px solid var(--border-2)',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    marginBottom: 22,
                }}>
                    <i className="bi bi-lock-fill" style={{fontSize: 38, color: 'var(--text-3)'}}/>
                </div>
                <h2 style={{color: 'var(--text)', marginBottom: 10, fontSize: 19, fontWeight: 600}}>
                    暂无{name}使用权限
                </h2>
                <p style={{color: 'var(--text-2)', maxWidth: 420, textAlign: 'center', fontSize: 14, lineHeight: 1.7, margin: 0}}>
                    您可以向管理员申请，授权后再来使用
                </p>
            </div>
        </div>
    );
}
