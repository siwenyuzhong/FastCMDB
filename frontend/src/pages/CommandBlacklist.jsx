import React from 'react';
import {Navigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import CommandBlacklistPanel from '../components/CommandBlacklistPanel';

export default function CommandBlacklist() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();

    const handleLogout = async () => {
        await logout();
    };

    if (!user) return <Navigate to="/login" replace/>;

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="命令黑名单"
                subtitle="管理终端禁止命令"
                brandIcon="bi bi-x-circle"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content idc-page-wrap">
                <CommandBlacklistPanel/>
            </div>
        </div>
    );
}
