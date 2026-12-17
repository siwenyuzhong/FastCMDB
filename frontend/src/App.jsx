import React, {useEffect} from 'react';
import {BrowserRouter, Navigate, Route, Routes, useLocation} from 'react-router-dom';
import {ThemeProvider} from './ThemeContext';
import {AuthProvider, useAuth} from './AuthContext';
import {getLoginPageBranding, resolveBrandImageUrl} from './config';
import HomePage from './pages/HomePage';
import Dashboard from './pages/Dashboard';
import ChatHome from './pages/ChatHome';
import ScriptList from './pages/ScriptList';
import ScriptDetail from './pages/ScriptDetail';
import TaskList from './pages/TaskList';
import TaskHistory from './pages/TaskHistory';
import ModelList from './pages/ModelList';
import ModelInstanceList from './pages/ModelInstanceList';
import ApprovalHistory from './pages/ApprovalHistory';
import ModelRelationTopology from './pages/ModelRelationTopology';
import HostList from './pages/HostList';
import PlatformConfig from './pages/PlatformConfig';
import PermissionManagement from './pages/PermissionManagement';
import AIGraph from './pages/AIGraph';
import DataValidity from './pages/DataValidity';
import ApiDocs from './pages/ApiDocs';
import NotificationConfig from './pages/NotificationConfig';
import ModelDataManagement from './pages/ModelDataManagement';
import InstanceChangeAudit from './pages/InstanceChangeAudit';
import AlertManagement from './pages/AlertManagement';
import ProductDocs from './pages/ProductDocs';
import SharedDoc from './pages/SharedDoc';
import InspectionCenter from './pages/InspectionCenter';
import InspectionSuiteStore from './pages/InspectionSuiteStore';
import AssetDiscovery from './pages/AssetDiscovery';
import ToolOrchestration from './pages/ToolOrchestration';
import IdcManagement from './pages/IdcManagement';
import VcManagement from './pages/VcManagement';
import InternalMessageManagement from './pages/InternalMessageManagement';
import PasswordManagement from './pages/PasswordManagement';
import FeedbackList from './pages/FeedbackList';
import ModuleManagement from './pages/ModuleManagement';
import NavManagement from './pages/NavManagement';
import SystemConfigManagement from './pages/SystemConfigManagement';
import CommandBlacklist from './pages/CommandBlacklist';
import Surveillance from './pages/Surveillance';
import HostMonitor from './pages/HostMonitor';
import ProbePolicyList from './pages/ProbePolicyList';
import ProbePolicyStore from './pages/ProbePolicyStore';
import SnmpInstall from './pages/SnmpInstall';
import HostDetail from './pages/HostDetail';
import WebProbe from './pages/WebProbe';
import MetricRuleList from './pages/MetricRuleList';
import OpsWorkOrder from './pages/OpsWorkOrder';
import AgentManagement from './pages/AgentManagement';
import AgentDataReport from './pages/AgentDataReport';
import AgentDetail from './pages/AgentDetail';
import LoginPage from './pages/LoginPage';
import ScrollRestoration from './components/ScrollRestoration';
import TopBar from './components/TopBar';
import {ToastProvider} from './components/Toast';

function AppRoutes() {
    const {loading, isAuthenticated} = useAuth();
    const location = useLocation();
    const isSharePage = location.pathname.startsWith('/share/doc/');
    const redirectPath = getLoginPageBranding()?.redirect_after_login || '/chat';

    if (loading) {
        return <div className="loading">登录状态检查中...</div>;
    }

    return (
        <>
            {isAuthenticated && !isSharePage && <TopBar/>}
            <Routes>
            <Route
                path="/login"
                element={isAuthenticated ? <Navigate to={redirectPath} replace/> : <LoginPage/>}
            />
            <Route
                path="/chat"
                element={isAuthenticated ? <ChatHome/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/"
                element={isAuthenticated ? <HomePage/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/dashboard"
                element={isAuthenticated ? <Dashboard/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/tasks"
                element={isAuthenticated ? <TaskList/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/tasks/history"
                element={isAuthenticated ? <TaskHistory/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/ops-workorder"
                element={isAuthenticated ? <OpsWorkOrder/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/ops-workorder/:categoryKey"
                element={isAuthenticated ? <OpsWorkOrder/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/models"
                element={isAuthenticated ? <ModelList/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/model-instances"
                element={isAuthenticated ? <ModelInstanceList/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/approval-history"
                element={isAuthenticated ? <ApprovalHistory/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/model-relation-topology"
                element={isAuthenticated ? <ModelRelationTopology/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/idc"
                element={isAuthenticated ? <IdcManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/vc-management"
                element={isAuthenticated ? <VcManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/scripts"
                element={isAuthenticated ? <ScriptList/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/scripts/:scriptId"
                element={isAuthenticated ? <ScriptDetail/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/hosts"
                element={isAuthenticated ? <HostList/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/passwords"
                element={isAuthenticated ? <PasswordManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config"
                element={isAuthenticated ? <PlatformConfig/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/permissions"
                element={isAuthenticated ? <PermissionManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/ai-graph"
                element={isAuthenticated ? <AIGraph/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/inspection"
                element={isAuthenticated ? <InspectionCenter/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/inspection/suite-store"
                element={isAuthenticated ? <InspectionSuiteStore/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/asset-discovery"
                element={isAuthenticated ? <AssetDiscovery/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/tool-orchestration"
                element={isAuthenticated ? <ToolOrchestration/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/ai-graph/new"
                element={isAuthenticated ? <AIGraph/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/ai-graph/:graphId"
                element={isAuthenticated ? <AIGraph/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/data-validity"
                element={isAuthenticated ? <DataValidity/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/api-docs"
                element={isAuthenticated ? <ApiDocs/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/notification-config"
                element={isAuthenticated ? <NotificationConfig/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/model-data-management"
                element={isAuthenticated ? <ModelDataManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/instance-changes"
                element={isAuthenticated ? <InstanceChangeAudit/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/alert-management"
                element={isAuthenticated ? <AlertManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/product-docs"
                element={isAuthenticated ? <ProductDocs/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/internal-messages"
                element={isAuthenticated ? <InternalMessageManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/feedback"
                element={isAuthenticated ? <FeedbackList/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/module-management"
                element={isAuthenticated ? <ModuleManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/nav-management"
                element={isAuthenticated ? <NavManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/system-config"
                element={isAuthenticated ? <SystemConfigManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/platform-config/command-blacklist"
                element={isAuthenticated ? <CommandBlacklist/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/surveillance"
                element={isAuthenticated ? <Surveillance/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/host-monitor"
                element={isAuthenticated ? <HostMonitor/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/host-monitor/:id"
                element={isAuthenticated ? <HostDetail/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/agent-management"
                element={isAuthenticated ? <AgentManagement/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/agent-management/data-report"
                element={isAuthenticated ? <AgentDataReport/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/agent-management/:id"
                element={isAuthenticated ? <AgentDetail/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/probe-policy"
                element={isAuthenticated ? <ProbePolicyList/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/probe-policy/store"
                element={isAuthenticated ? <ProbePolicyStore/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/snmp-install"
                element={isAuthenticated ? <SnmpInstall/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/web-probe"
                element={isAuthenticated ? <WebProbe/> : <Navigate to="/login" replace/>}
            />
            <Route
                path="/metric-rules"
                element={isAuthenticated ? <MetricRuleList/> : <Navigate to="/login" replace/>}
            />
            <Route path="/share/doc/:id" element={<SharedDoc/>}/>
            <Route path="*" element={<Navigate to={isAuthenticated ? redirectPath : '/login'} replace/>}/>
        </Routes>
        </>
    );
}

function App() {
    useEffect(() => {
        const branding = getLoginPageBranding() || {};
        const brandIcon = branding.brand_icon || '';
        if (!brandIcon || !/\.(png|jpe?g|gif|svg|ico|webp|bmp)$/i.test(brandIcon)) return;
        const href = resolveBrandImageUrl(brandIcon);
        let link = document.querySelector("link[rel~='icon']");
        if (!link) {
            link = document.createElement('link');
            link.rel = 'icon';
            document.head.appendChild(link);
        }
        const ext = href.split('.').pop().toLowerCase();
        link.type = ext === 'ico' ? 'image/x-icon' : ext === 'png' ? 'image/png' : ext === 'svg' ? 'image/svg+xml' : '';
        if (link.getAttribute('href') !== href) {
            link.href = href;
        }
    }, []);

    return (
        <ThemeProvider>
            <ToastProvider>
                <AuthProvider>
                    <BrowserRouter>
                        <ScrollRestoration/>
                        <AppRoutes/>
                    </BrowserRouter>
                </AuthProvider>
            </ToastProvider>
        </ThemeProvider>
    );
}

export default App;
