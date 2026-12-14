import React, {useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import * as XLSX from 'xlsx-js-style';
import {usePersistedState} from '../hooks';
import {useNavigate, useSearchParams} from 'react-router-dom';
import {api, getStoredAuthToken} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getCmdbApiBase} from '../config';
import AppSidebar from '../components/AppSidebar';
import Modal from '../components/Modal';
import NoPermissionPage from '../components/NoPermissionPage';
import ChangeContentList from '../components/ChangeContentList';
import feishuIcon from '../img/feishu.png';
import dingtalkIcon from '../img/dingding.png';
import {setGlobalImportProgress, useGlobalImportProgress, formatDateTime, getFieldTypeLabel, normalizeEnumOption, isMultiRelationField, isSystemReadonlyField, IPV4_REGEX, isStatusField, getModelStyle, relTypeLabel, getInitialValue, createFormFromModel, buildPayloadFromForm, getRelationOptionLabel, parseStructuredValue, normalizeExcelCellDate, normalizeExcelDateValue, getDisplayValue, getInstanceFieldValue, getAvatarText, getAvatarColor, instanceHasFieldAlert, renderFieldAlertIcon, isFieldNullAlert, renderFieldNullAlertIcon, renderCellContent, DateTimePicker, RefModelSearchSelect, RelationSingleDropdown, RelationMultiDropdown, EnumColumnFilter, ModelFileFieldInput, FileFieldValue} from '../components/ModelInstanceShared';
import ModelInstanceBatchEditModal from '../components/ModelInstanceBatchEditModal';
import ModelInstanceValidityWhitelistModal from '../components/ModelInstanceValidityWhitelistModal';
import AdvancedRelationFilterPicker from '../components/AdvancedRelationFilterPicker';

// 导出到模型：目标字段自定义下拉（原生 option 无法给"必填/唯一"单独染红）。
// 面板用 portal + fixed 定位，避开弹窗 modal-box 的 overflow:hidden 裁剪。
function ExportTargetFieldSelect({value, fields, onChange}) {
    const [open, setOpen] = useState(false);
    const [rect, setRect] = useState(null);
    const triggerRef = useRef(null);
    const panelRef = useRef(null);

    const selected = fields.find(f => f.name === value) || null;
    const displayLabel = selected ? (selected.label || selected.name) : '不导出';

    const place = useCallback(() => {
        const el = triggerRef.current;
        if (!el) return;
        const r = el.getBoundingClientRect();
        const panelH = Math.min(320, 34 + fields.length * 32);
        const below = window.innerHeight - r.bottom;
        const top = below >= panelH + 8 || below > r.top
            ? r.bottom + 4
            : Math.max(8, r.top - panelH - 4);
        setRect({left: r.left, top, width: r.width, openUp: top < r.top});
    }, [fields.length]);

    useEffect(() => {
        if (!open) return;
        place();
        const onScroll = () => place();
        const onResize = () => place();
        const onDown = (e) => {
            if (triggerRef.current?.contains(e.target) || panelRef.current?.contains(e.target)) return;
            setOpen(false);
        };
        window.addEventListener('scroll', onScroll, true);
        window.addEventListener('resize', onResize);
        document.addEventListener('mousedown', onDown);
        return () => {
            window.removeEventListener('scroll', onScroll, true);
            window.removeEventListener('resize', onResize);
            document.removeEventListener('mousedown', onDown);
        };
    }, [open, place]);

    const flag = (field) => (
        <>
            {field.required && <span style={{color: 'var(--danger, #ef4444)', marginLeft: 6}}>· 必填</span>}
            {field.unique && <span style={{color: 'var(--danger, #ef4444)', marginLeft: 6}}>· 唯一</span>}
        </>
    );

    return (
        <>
            <div
                ref={triggerRef}
                className="export-target-field-trigger"
                onClick={() => setOpen(prev => !prev)}
                title={displayLabel}
            >
                <span className="export-target-field-trigger-text">{displayLabel}</span>
                {selected && flag(selected)}
                <span className="export-target-field-arrow">{open ? '▲' : '▼'}</span>
            </div>
            {open && rect && createPortal(
                <div
                    ref={panelRef}
                    className="export-target-field-panel"
                    style={{left: rect.left, top: rect.top, width: rect.width}}
                >
                    <div
                        className={`export-target-field-option${!value ? ' is-checked' : ''}`}
                        onClick={() => { onChange(''); setOpen(false); }}
                    >不导出</div>
                    {fields.map(field => (
                        <div
                            key={field.name}
                            className={`export-target-field-option${field.name === value ? ' is-checked' : ''}`}
                            onClick={() => { onChange(field.name); setOpen(false); }}
                            title={field.label || field.name}
                        >
                            <span>{field.label || field.name}</span>
                            {flag(field)}
                        </div>
                    ))}
                </div>,
                document.body,
            )}
        </>
    );
}

// 「实例ID」列：导出的第一列，导入时作为跨模型/跨环境关联的锚点（同 ID 已存在则更新，否则沿用该 ID 新建）。
// 它不是模型字段，解析后以 __instance_id 传给后端，后端读取后不会写入 data。
const INSTANCE_ID_HEADER = '实例ID';
// Excel 单元格文本硬上限：超过会让 xlsx.writeFile 抛「Text length must not exceed 32767 characters」
const EXCEL_CELL_MAX = 32767;
const TRUNCATE_SUFFIX = '…(内容过长已截断)';
const INSTANCE_ID_FIELD = {id: 'system-__instance_id', name: '__instance_id', label: INSTANCE_ID_HEADER, type: 'string'};

// 关联列表头在模版里带的后缀，解析时去掉
const RELATION_HEADER_SUFFIX_RE = /\s*\(实例ID(?:，[^)]*)?\)\s*$/;

// 导入文件名约定：${模型名}_全部字段 / _当前展示字段 / _导入模版
const EXPORT_NAME_SUFFIX_RE = /_(全部字段|当前展示字段|导入模版|导出).*$/;

const cleanImportHeader = (h) => String(h ?? '').replace(/^\*/, '').replace(RELATION_HEADER_SUFFIX_RE, '').trim();

// 高级查询「条件筛选」：按字段类型决定操作符和值输入控件。
const isDateFilterField = (field) => Boolean(field) && (
    field.type === 'date'
    || field.type === 'datetime'
    || field.name === 'createTime'
    || field.name === 'updated_at'
);

const normalizeDateFilterValue = (value, edge = 'start', dateOnly = false) => {
    const text = String(value ?? '').trim();
    if (!text) return '';
    // date 类型字段库里存的是 YYYY-MM-DD，不能补时分秒，否则字符串比较永远不匹配
    if (dateOnly) {
        const datePart = text.slice(0, 10);
        return /^\d{4}-\d{2}-\d{2}$/.test(datePart) ? datePart : text;
    }
    if (/^\d{4}-\d{2}-\d{2}$/.test(text)) {
        return `${text} ${edge === 'end' ? '23:59:59' : '00:00:00'}`;
    }
    // datetime-local 的值形如 2026-01-01T12:30[:00]，统一成后端使用的空格分隔格式
    const withSpace = text.replace('T', ' ');
    const minuteMatch = withSpace.match(/^(\d{4}-\d{2}-\d{2}) (\d{2}):(\d{2})$/);
    if (minuteMatch) {
        // 只选到分钟时：开始补 00 秒，结束补 59 秒，保证整分钟都被包含
        return `${minuteMatch[1]} ${minuteMatch[2]}:${minuteMatch[3]}:${edge === 'end' ? '59' : '00'}`;
    }
    return withSpace;
};

const getDateFilterInputType = (field) => {
    if (!field) return 'date';
    if (field.type === 'datetime' || field.name === 'createTime' || field.name === 'updated_at') {
        return 'datetime-local';
    }
    return 'date';
};

const getVisualFilterValueOptions = (field) => {
    if (!field) return [];
    if (field.name === 'status' || field.type === 'boolean') {
        return [
            {value: 'true', label: field.name === 'status' ? '有效' : '是'},
            {value: 'false', label: field.name === 'status' ? '无效' : '否'},
        ];
    }
    if (field.type === 'enum') {
        return (field.enum_options || [])
            .map((option) => normalizeEnumOption(option))
            .filter((option) => option.value !== '' && option.value !== null && option.value !== undefined)
            .map((option) => ({value: option.value, label: option.value}));
    }
    return [];
};

const getVisualFilterOperators = (field) => {
    if (isDateFilterField(field)) {
        return [
            {value: 'in_range', label: '在范围内'},
            {value: 'gte', label: '大于等于'},
            {value: 'lte', label: '小于等于'},
            {value: 'gt', label: '大于'},
            {value: 'lt', label: '小于'},
            {value: 'is_empty', label: '为空'},
            {value: 'not_empty', label: '不为空'},
        ];
    }
    if (field && field.type === 'relation') {
        return [
            {value: 'eq', label: '关联到'},
            {value: 'ne', label: '未关联到'},
            {value: 'is_empty', label: '为空'},
            {value: 'not_empty', label: '不为空'},
        ];
    }
    if (field && (field.type === 'boolean' || field.type === 'enum')) {
        return [
            {value: 'eq', label: '等于'},
            {value: 'ne', label: '不等于'},
            ...(field.type === 'enum' ? [
                {value: 'contains', label: '包含'},
                {value: 'not_contains', label: '不包含'},
                {value: 'in', label: '列表包含(逗号分隔)'},
                {value: 'not_in', label: '列表不包含'},
            ] : []),
            {value: 'is_empty', label: '为空'},
            {value: 'not_empty', label: '不为空'},
        ];
    }
    return [
        {value: 'eq', label: '等于'},
        {value: 'ne', label: '不等于'},
        {value: 'contains', label: '包含'},
        {value: 'not_contains', label: '不包含'},
        {value: 'in', label: '列表包含(逗号分隔)'},
        {value: 'not_in', label: '列表不包含'},
        {value: 'gt', label: '大于'},
        {value: 'gte', label: '大于等于'},
        {value: 'lt', label: '小于'},
        {value: 'lte', label: '小于等于'},
        {value: 'is_empty', label: '为空'},
        {value: 'not_empty', label: '不为空'},
    ];
};

export default function ModelInstanceList() {
    const navigate = useNavigate();
    const [searchParams, setSearchParams] = useSearchParams();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const [models, setModels] = useState([]);
    const [instances, setInstances] = useState([]);
    const [totalCount, setTotalCount] = useState(0);
    const [selectedModelId, setSelectedModelId] = useState('');
    const [keyword, setKeyword] = useState('');
    const [searchKeyword, setSearchKeyword] = useState('');
    const [bottomSearchOpen, setBottomSearchOpen] = useState(false);
    const [listAreaHovered, setListAreaHovered] = useState(false);
    // 模型数据列表全屏展示（隐藏侧边栏与模型导航，ESC 可退出）
    const [isListFullscreen, setIsListFullscreen] = useState(false);
    const [hScrollInfo, setHScrollInfo] = useState({left: 0, client: 0, total: 0});
    const [hScrollbarBox, setHScrollbarBox] = useState(null);
    const [enumFilters, setEnumFilters] = useState({});
    const [pageSizeMap, setPageSizeMap] = usePersistedState('modelInstancePageSizeMap', {});
    const [currentPage, setCurrentPage] = useState(1);
    const pageSize = useMemo(() => pageSizeMap[selectedModelId] || 10, [pageSizeMap, selectedModelId]);
    const [selectedInstanceIds, setSelectedInstanceIds] = useState([]);
    const [showDisplayFieldPanel, setShowDisplayFieldPanel] = useState(false);
    const [showExportModal, setShowExportModal] = useState(false);
    const [exportTab, setExportTab] = useState('excel');
    // 导出到模型：把当前模型数据按字段映射写入另一个模型
    const [showExportToModel, setShowExportToModel] = useState(false);
    const [exportToTargetModelId, setExportToTargetModelId] = useState('');
    const [exportToMapping, setExportToMapping] = useState({});
    const [exportingToModel, setExportingToModel] = useState(false);
    // 导出结果留在弹窗底部展示：汇总数字 + 逐条成功/警告/失败原因，
    // 关窗后 alert 一闪而过，用户没法核对「命中 70 条为什么只成功 20 条」这类差额。
    const [exportToModelResult, setExportToModelResult] = useState(null);
    // Excel 导出时超长单元格的处理策略：split=拆分到「列名(续N)」列（数据完整），truncate=截断（列结构干净）
    const [exportOverflow, setExportOverflow] = usePersistedState('modelInstanceExportOverflow', 'split');
    const [exporting, setExporting] = useState(false);
    const [showImportModal, setShowImportModal] = useState(false);
    const [importing, setImporting] = useState(false);
    const [importDragging, setImportDragging] = useState(false);
    const [importPreview, setImportPreview] = useState(null);
    const [importFile, setImportFile] = useState(null);
    const [importErrors, setImportErrors] = useState([]);
    // 导入方式：single=单个文件（当前模型，关联解析保持严格）；multi=多个文件（多模型一起导入，跨模型关联延迟回填）
    const [importMode, setImportMode] = useState('single');
    const [multiFiles, setMultiFiles] = useState([]);
    const [importWarnings, setImportWarnings] = useState([]);
    // 导入成功但有留空关联时的一次性结果提示（独立弹窗，避免留在导入弹窗里被反复「确认导入」）
    const [relationWarnModal, setRelationWarnModal] = useState(null);
    const importProgress = useGlobalImportProgress();
    const importPreviewRef = useRef(null);
    const [showPasteFilter, setShowPasteFilter] = useState(false);
    const advancedFilterBtnRef = useRef(null);
    const exportWrapRef = useRef(null);
    const advancedFilterWrapRef = useRef(null);
    const displayFieldWrapRef = useRef(null);

    // 导出 / 高级查询 / 展示字段 弹层：点击面板外部空白区域时自动收起
    useEffect(() => {
        if (!showExportModal && !showPasteFilter && !showDisplayFieldPanel) return;        const onMouseDown = (e) => {
            if (showExportModal && exportWrapRef.current && !exportWrapRef.current.contains(e.target)) {
                setShowExportModal(false);
            }
            if (showPasteFilter && advancedFilterWrapRef.current && !advancedFilterWrapRef.current.contains(e.target)) {
                setShowPasteFilter(false);
            }
            if (showDisplayFieldPanel && displayFieldWrapRef.current && !displayFieldWrapRef.current.contains(e.target)) {
                setShowDisplayFieldPanel(false);
            }
        };
        document.addEventListener('mousedown', onMouseDown);
        return () => document.removeEventListener('mousedown', onMouseDown);
    }, [showExportModal, showPasteFilter, showDisplayFieldPanel]);
    const [advancedFilterPanelPos, setAdvancedFilterPanelPos] = useState({top: 0, right: 0, width: 620});
    const updateAdvancedFilterPanelPos = useCallback(() => {
        const btn = advancedFilterBtnRef.current;
        if (!btn) return;
        const rect = btn.getBoundingClientRect();
        const contentEl = document.querySelector('.model-content-wrapper');
        const contentLeft = contentEl ? contentEl.getBoundingClientRect().left : 12;
        const vw = window.innerWidth;
        const width = Math.max(320, Math.min(620, vw - contentLeft - 24));
        let right = Math.max(12, vw - rect.right);
        right = Math.min(right, vw - width - (contentLeft + 8));
        setAdvancedFilterPanelPos({top: rect.bottom + 8, right, width});
    }, []);
    // 用 useLayoutEffect 在浏览器绘制前算好面板位置：
    // 否则面板会先以初始 top:0/right:0 渲染一帧，再跳到按钮下方，表现为“闪一下”。
    useLayoutEffect(() => {
        if (!showPasteFilter) return;
        updateAdvancedFilterPanelPos();
        window.addEventListener('resize', updateAdvancedFilterPanelPos);
        window.addEventListener('scroll', updateAdvancedFilterPanelPos, true);
        return () => {
            window.removeEventListener('resize', updateAdvancedFilterPanelPos);
            window.removeEventListener('scroll', updateAdvancedFilterPanelPos, true);
        };
    }, [showPasteFilter, updateAdvancedFilterPanelPos]);

    useEffect(() => {
        if (!isListFullscreen) return;
        const onKeyDown = (e) => {
            if (e.key === 'Escape') setIsListFullscreen(false);
        };
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, [isListFullscreen]);
    const [pasteFilterText, setPasteFilterText] = useState('');
    const [parsedPasteFilters, setParsedPasteFilters] = useState(null);
    const [filterTab, setFilterTab] = useState('visual'); // 'visual' | 'code'
    const [visualFilters, setVisualFilters] = useState([{field: '', op: 'eq', value: ''}]);
    const [showModal, setShowModal] = useState(false);
    const [editingInstanceId, setEditingInstanceId] = useState('');
    const [isCreateIntent, setIsCreateIntent] = useState(false);
    // 复制模式：以源实例数据预填「新建」弹窗，保存时创建新实例
    const [isCopyMode, setIsCopyMode] = useState(false);
    const [form, setForm] = useState({});
    const [relationOptionsMap, setRelationOptionsMap] = useState({});
    const [loadingRelationFields, setLoadingRelationFields] = useState([]);
    const [refModelOptionsMap, setRefModelOptionsMap] = useState({});
    const [loadingRefModelFields, setLoadingRefModelFields] = useState([]);
    const [submitting, setSubmitting] = useState(false);
    const [fieldAlerts, setFieldAlerts] = useState({});
    const [detailFieldAlerts, setDetailFieldAlerts] = useState([]);
    const [detailChanges, setDetailChanges] = useState([]);
    const [detailChangesLoading, setDetailChangesLoading] = useState(false);
    const [hideCascadeChanges, setHideCascadeChanges] = useState(false);
    const [alertHistoryModal, setAlertHistoryModal] = useState({open: false, field: null, tasks: []});
    const [notificationConfigs, setNotificationConfigs] = useState([]);
    const [loading, setLoading] = useState(false);
    const [noPermission, setNoPermission] = useState(null);
    const [errorMessage, setErrorMessage] = useState('');
    const [inverseRelations, setInverseRelations] = useState([]);
    const [inverseLoading, setInverseLoading] = useState(false);
    const [inverseCollapsed, setInverseCollapsed] = useState(false);
    const [expandedJson, setExpandedJson] = useState(null);
    const [jsonCopied, setJsonCopied] = useState(false);
    const [detailInstance, setDetailInstance] = useState(null);
    const [detailInverseRelations, setDetailInverseRelations] = useState([]);
    const [relationDetail, setRelationDetail] = useState(null);
    const [detailInverseLoading, setDetailInverseLoading] = useState(false);
    const [modelSearchQuery, setModelSearchQuery] = useState('');
    const [collapsedGroups, setCollapsedGroups] = useState(() => {
        const saved = localStorage.getItem('modelInstanceCollapsedGroups');
        return saved ? JSON.parse(saved) : {};
    });
    const [perms, setPerms] = useState({export: false, exportTemplate: false, import: false});
    const [complianceJobId, setComplianceJobId] = useState(null);
    const [complianceStatus, setComplianceStatus] = useState('');
    const [complianceToast, setComplianceToast] = useState(null);
    const [linkImpactData, setLinkImpactData] = useState(null);
    const [linkImpactLoading, setLinkImpactLoading] = useState(false);
    const [complianceResults, setComplianceResults] = useState([]);
    const [complianceTotal, setComplianceTotal] = useState(0);
    const [showComplianceResults, setShowComplianceResults] = useState(false);
    const [compliancePage, setCompliancePage] = useState(1);
    const [complianceFilter, setComplianceFilter] = useState('');
    const [complianceJobs, setComplianceJobs] = useState([]);
    const [complianceJobsTotal, setComplianceJobsTotal] = useState(0);
    const [complianceJobsPage, setComplianceJobsPage] = useState(1);
    const [selectedComplianceJob, setSelectedComplianceJob] = useState(null);
    const [activeTab, setActiveTab] = useState('data');
    const [approvals, setApprovals] = useState([]);
    const [approvalsLoading, setApprovalsLoading] = useState(false);
    const [approvalsTotal, setApprovalsTotal] = useState(0);
    const [approvalsPage, setApprovalsPage] = useState(1);
    const [editingApproval, setEditingApproval] = useState(null);
    const [approvalEditData, setApprovalEditData] = useState('');
    const [customCategoryOrder, setCustomCategoryOrder] = useState([]);
    const [showHiddenModelsModal, setShowHiddenModelsModal] = useState(false);
    const [hiddenModelSearchQuery, setHiddenModelSearchQuery] = useState('');

    // 批量编辑弹窗状态
    const [showBatchEditModal, setShowBatchEditModal] = useState(false);
    const [batchEditField, setBatchEditField] = useState('');
    const [batchEditValues, setBatchEditValues] = useState({});
    const [batchEditing, setBatchEditing] = useState(false);
    const [batchEditProgress, setBatchEditProgress] = useState({done: 0, total: 0});
    // 批量删除确认弹窗：loading 期间「确定」按钮显示「删除中」，防止重复提交；
    // count 在打开时定格，避免删除成功后选中项被清空导致提示文案变成「0 条」。
    const [batchDeleteConfirm, setBatchDeleteConfirm] = useState({open: false, loading: false, count: 0});
    const [batchDeleteToast, setBatchDeleteToast] = useState(null);
    const [batchDeleteJobTip, setBatchDeleteJobTip] = useState('');
    const BATCH_DELETE_JOB_KEY = 'modelInstanceBatchDeleteJob';
    // 批量编辑后台任务恢复提示：刷新/重新进入页面后，若任务仍在跑则继续跟踪进度（任务由服务端并发执行，刷新不中断）
    const [batchTaskTip, setBatchTaskTip] = useState('');
    // 时效白名单弹窗：白名单里的实例不受模型「时效配置」规则约束
    const [showValidityWhitelistModal, setShowValidityWhitelistModal] = useState(false);
    const [validityWhitelistItems, setValidityWhitelistItems] = useState([]);
    const [validityWhitelistLoading, setValidityWhitelistLoading] = useState(false);
    const [validityWhitelistSubmitting, setValidityWhitelistSubmitting] = useState(false);

    useEffect(() => {
        if (!selectedModelId) {
            setBatchTaskTip('');
            return undefined;
        }
        let cancelled = false;
        let timer = null;
        (async () => {
            let data = null;
            try {
                data = await api.batchUpdateModelStatus(selectedModelId);
            } catch {
                return;
            }
            if (cancelled || data?.status !== 'running') return;
            setBatchTaskTip(`批量编辑进行中：${data.processed ?? 0}/${data.total ?? 0}`);
            timer = setInterval(async () => {
                let d = null;
                try {
                    d = await api.batchUpdateModelStatus(selectedModelId);
                } catch {
                    return;
                }
                if (cancelled || !d) return;
                if (d.status === 'running') {
                    setBatchTaskTip(`批量编辑进行中：${d.processed ?? 0}/${d.total ?? 0}`);
                    return;
                }
                if (timer) {
                    clearInterval(timer);
                    timer = null;
                }
                setBatchTaskTip(`批量编辑完成：成功 ${d.succeeded ?? 0} 条，失败 ${d.failed ?? 0} 条`);
                setTimeout(() => {
                    if (!cancelled) setBatchTaskTip('');
                }, 8000);
                // 任务结束后刷新列表展示最新数据
                if (!cancelled) {
                    await loadInstances(selectedModelId, searchKeyword, currentPage, pageSize, parsedPasteFilters).catch(() => {});
                }
            }, 2000);
        })();
        return () => {
            cancelled = true;
            if (timer) clearInterval(timer);
        };
    }, [selectedModelId]);

    // 数据权限/资源授权弹窗状态
    const [showAuthModal, setShowAuthModal] = useState(false);
    const [authModalTargets, setAuthModalTargets] = useState([]); // [{id: '...', name: '...'}]
    const [authForm, setAuthForm] = useState({
        subject_type: 'user', // user | role | group
        subject_id: '',
        permission_code: 'model-instance:read',
    });
    const [authLoading, setAuthLoading] = useState(false);
    const [authUsers, setAuthUsers] = useState([]);
    const [authRoles, setAuthRoles] = useState([]);
    const [authGroups, setAuthGroups] = useState([]);

    useEffect(() => {
        setShowModal(false);
        setEditingInstanceId('');
        setIsCreateIntent(false);
        setForm({});
    }, []);

    useEffect(() => {
        localStorage.setItem('modelInstanceCollapsedGroups', JSON.stringify(collapsedGroups));
    }, [collapsedGroups]);

    useEffect(() => {
        if (!selectedModelId) {
            setComplianceJobId(null);
            setComplianceStatus('');
            setComplianceResults([]);
            return;
        }
        api.getLatestComplianceJob(selectedModelId).then(res => {
            const job = res.job;
            if (job && job.id) {
                setComplianceJobId(job.id);
                setComplianceStatus(job.status || '');
            } else {
                setComplianceJobId(null);
                setComplianceStatus('');
            }
        }).catch(() => {
        });
    }, [selectedModelId]);

    const navListRef = useRef(null);
    const tableScrollRef = useRef(null);
    const bottomSearchInputRef = useRef(null);
    const tableBodyScrollRef = useRef(null);
    const hScrollDragRef = useRef(null);
    const loadInstancesSeqRef = useRef(0);
    const loadInstancesAbortRef = useRef(null);
    const batchDeletePollTimerRef = useRef(null);
    useEffect(() => () => {
        if (batchDeletePollTimerRef.current) clearInterval(batchDeletePollTimerRef.current);
    }, []);

    const readBatchDeleteJob = () => {
        try {
            const raw = localStorage.getItem(BATCH_DELETE_JOB_KEY);
            if (!raw) return null;
            const job = JSON.parse(raw);
            return job?.job_id ? job : null;
        } catch {
            return null;
        }
    };

    const pollBatchDeleteJob = useCallback((jobID, count, {silent = false} = {}) => {
        if (!jobID || batchDeletePollTimerRef.current) return;
        let finished = false;
        const finish = (message, type) => {
            finished = true;
            if (batchDeletePollTimerRef.current) {
                clearInterval(batchDeletePollTimerRef.current);
                batchDeletePollTimerRef.current = null;
            }
            try { localStorage.removeItem(BATCH_DELETE_JOB_KEY); } catch { /* ignore */ }
            setBatchDeleteJobTip('');
            if (message && !silent) showBatchDeleteToast(message, type);
            loadInstances(selectedModelId, searchKeyword, currentPage, pageSize, parsedPasteFilters);
        };
        batchDeletePollTimerRef.current = setInterval(async () => {
            try {
                const job = await api.getAsyncJobStatus(jobID);
                if (job?.status === 'pending' || job?.status === 'processing') {
                    setBatchDeleteJobTip(`批量删除进行中：成功 ${job.success_count ?? 0} / 失败 ${job.fail_count ?? 0}，共 ${job.total_count ?? count}`);
                    return;
                }
                const succeeded = Number.isFinite(job?.success_count) ? job.success_count : count;
                const failed = Number.isFinite(job?.fail_count) ? job.fail_count : (job?.errors?.length || 0);
                finish(`批量删除完成：成功 ${succeeded} 条，失败 ${failed} 条`, failed > 0 ? 'error' : 'success');
            } catch (error) {
                console.error(error);
            }
        }, 2000);
        setTimeout(() => {
            if (!finished && batchDeletePollTimerRef.current) {
                clearInterval(batchDeletePollTimerRef.current);
                batchDeletePollTimerRef.current = null;
                setBatchDeleteJobTip('批量删除任务仍在后台执行，请稍后刷新列表');
            }
        }, 10 * 60 * 1000);
    }, [selectedModelId, searchKeyword, currentPage, pageSize, parsedPasteFilters]);

    useEffect(() => {
        const saved = readBatchDeleteJob();
        if (!saved) return undefined;
        setBatchDeleteJobTip(`批量删除进行中：${saved.count ?? 0} 条`);
        pollBatchDeleteJob(saved.job_id, saved.count ?? 0, {silent: true});
        return () => {
            if (batchDeletePollTimerRef.current) {
                clearInterval(batchDeletePollTimerRef.current);
                batchDeletePollTimerRef.current = null;
            }
        };
    }, [pollBatchDeleteJob]);
    const MODEL_INSTANCE_NAV_SCROLL_KEY = 'modelInstanceNavScrollTop';
    const MODEL_INSTANCE_SELECTED_KEY = 'modelInstanceSelectedModelId';
    const saveNavScroll = useCallback(() => {
        if (navListRef.current) {
            try {
                localStorage.setItem(MODEL_INSTANCE_NAV_SCROLL_KEY, String(navListRef.current.scrollTop));
            } catch {
            }
        }
    }, []);
    useEffect(() => {
        if (models.length > 0) {
            const raf = requestAnimationFrame(() => {
                if (navListRef.current) {
                    try {
                        const saved = localStorage.getItem(MODEL_INSTANCE_NAV_SCROLL_KEY);
                        if (saved) {
                            navListRef.current.scrollTop = parseInt(saved, 10) || 0;
                        } else {
                            const active = navListRef.current.querySelector('.model-nav-item.active');
                            if (active) active.scrollIntoView({block: 'nearest'});
                        }
                    } catch {
                    }
                }
            });
            return () => cancelAnimationFrame(raf);
        }
    }, [models]);
    useEffect(() => {
        if (selectedModelId) {
            try {
                localStorage.setItem(MODEL_INSTANCE_SELECTED_KEY, selectedModelId);
            } catch {
            }
        }
    }, [selectedModelId]);
    useEffect(() => {
        const el = navListRef.current;
        if (!el) return;
        const handler = () => {
            try {
                localStorage.setItem(MODEL_INSTANCE_NAV_SCROLL_KEY, String(el.scrollTop));
            } catch {
            }
        };
        el.addEventListener('scroll', handler, {passive: true});
        return () => el.removeEventListener('scroll', handler);
    }, []);

    const [selectedDisplayFieldNames, setSelectedDisplayFieldNames] = useState([]);
    useEffect(() => {
        if (!selectedModelId) return;
        const saved = localStorage.getItem('modelInstanceDisplayFields');
        const all = saved ? JSON.parse(saved) : {};
        setSelectedDisplayFieldNames(all[selectedModelId] || []);
    }, [selectedModelId]);
    useEffect(() => {
        if (!selectedModelId) return;
        const saved = localStorage.getItem('modelInstanceDisplayFields');
        const all = saved ? JSON.parse(saved) : {};
        all[selectedModelId] = selectedDisplayFieldNames;
        localStorage.setItem('modelInstanceDisplayFields', JSON.stringify(all));
    }, [selectedDisplayFieldNames, selectedModelId]);

    const filteredModels = useMemo(() => {
        const visibleList = models.filter((m) => !m.is_hidden);
        const q = modelSearchQuery.trim().toLowerCase();
        if (!q) return visibleList;
        return visibleList.filter((m) =>
            m.name.toLowerCase().includes(q) ||
            (m.model_id || '').toLowerCase().includes(q)
        );
    }, [models, modelSearchQuery]);

    const hiddenModels = useMemo(() => {
        return models.filter((m) => Boolean(m.is_hidden));
    }, [models]);

    const filteredHiddenModels = useMemo(() => {
        const q = hiddenModelSearchQuery.trim().toLowerCase();
        if (!q) return hiddenModels;
        return hiddenModels.filter((m) =>
            m.name.toLowerCase().includes(q) ||
            (m.model_id || '').toLowerCase().includes(q)
        );
    }, [hiddenModels, hiddenModelSearchQuery]);

    const selectedModel = useMemo(
        () => models.find((item) => item.id === selectedModelId) || null,
        [models, selectedModelId],
    );

    // 模型的导入/导出字段列表（补齐系统字段「更新时间」，并把它排到「创建时间」之后）。
    // 多文件导入时按文件对应的模型取字段，因此这里不依赖当前选中模型。
    const buildModelFields = useCallback((model) => {
        if (!model) {
            return [];
        }

        const allFields = [
            ...(model.fields || []),
            ...((model.fields || []).some(f => f.name === 'updated_at') ? [] : [{
                id: 'system-updated_at',
                name: 'updated_at',
                label: '更新时间',
                type: 'datetime',
                required: false,
                unique: false,
                default_value: '',
                description: '系统字段，数据变更时自动更新',
                relation: null,
            }]),
        ];

        const base = [...allFields];

        const idx = base.findIndex(f => f.name === 'createTime');
        if (idx !== -1) {
            const updatedAtIdx = base.findIndex(f => f.name === 'updated_at');
            if (updatedAtIdx !== -1 && updatedAtIdx !== idx + 1) {
                const copy = [...base];
                const [item] = copy.splice(updatedAtIdx, 1);
                const insertAt = copy.findIndex(f => f.name === 'createTime') + 1;
                copy.splice(insertAt, 0, item);
                return copy;
            }
        }
        return base;
    }, []);

    const visibleFields = useMemo(() => buildModelFields(selectedModel), [selectedModel, buildModelFields]);

    // 可批量编辑的字段：排除系统只读字段（创建时间/创建人/维护人/更新时间）与自动生成的关联字段；
    // 系统字段中仅「数据状态」允许批量修改
    const batchEditableFields = useMemo(() => {
        return visibleFields.filter((field) => (
            !isSystemReadonlyField(field)
            && field.type !== 'file'
            && !(field.type === 'relation' && field.relation?.auto_generated)
        ));
    }, [visibleFields]);

    const defaultDisplayFields = useMemo(() => {
        const statusField = visibleFields.find((field) => field.name === 'status') || null;
        const systemFieldNames = new Set(['status', 'createTime', 'creator', 'updated_at', 'created_at', 'maintainer']);
        const nonSystemFields = visibleFields.filter((field) => !systemFieldNames.has(field.name));

        // 排序规则：唯一(unique) > 必填(required) > 普通业务字段
        const sortedNonSystemFields = [...nonSystemFields].sort((a, b) => {
            const aScore = (a.unique ? 2 : 0) + (a.required ? 1 : 0);
            const bScore = (b.unique ? 2 : 0) + (b.required ? 1 : 0);
            return bScore - aScore;
        });

        if (!statusField) {
            return sortedNonSystemFields.slice(0, 5);
        }
        return [statusField, ...sortedNonSystemFields.slice(0, 4)];
    }, [visibleFields]);

    const activeDisplayFields = useMemo(() => {
        const selectedFields = visibleFields.filter((field) => selectedDisplayFieldNames.includes(field.name));
        return selectedFields.length > 0 ? selectedFields : defaultDisplayFields;
    }, [defaultDisplayFields, selectedDisplayFieldNames, visibleFields]);

    const primaryField = activeDisplayFields[0] || null;
    const secondaryFields = activeDisplayFields.slice(1);
    const tableColumnCount = activeDisplayFields.length + 2;
    const totalPages = Math.max(1, Math.ceil(totalCount / pageSize));
    const allPagedSelected = instances.length > 0 && instances.every((instance) => selectedInstanceIds.includes(instance.id));
    const somePagedSelected = instances.some((instance) => selectedInstanceIds.includes(instance.id));

    const loadModels = useCallback(async () => {
        try {
            const order = await api.getModelCategoryOrder();
            if (Array.isArray(order)) {
                setCustomCategoryOrder(order);
            }
        } catch {
        }
        const result = await api.listModelInstanceModels({per_page: 10000});
        // 统一 inherited_from 形态（后端可能返回 JSON 字符串），便于“继承”徽章判断
        if (Array.isArray(result)) {
            result.forEach((item) => {
                if (typeof item.inherited_from === 'string') {
                    try { item.inherited_from = JSON.parse(item.inherited_from) || []; } catch { item.inherited_from = []; }
                }
                if (!Array.isArray(item.inherited_from)) item.inherited_from = [];
            });
        }
        setModels(result);
        const vis = result.filter((item) => !item.is_hidden);
        setSelectedModelId((prev) => {
            const urlModelId = searchParams.get('modelDefinitionId') || searchParams.get('model_id') || searchParams.get('modelId');
            if (urlModelId) {
                const found = result.find((item) => item.id === urlModelId || item.model_id === urlModelId);
                if (found) return found.id;
            }
            if (prev && result.some((item) => item.id === prev && !item.is_hidden)) {
                return prev;
            }
            const savedId = localStorage.getItem(MODEL_INSTANCE_SELECTED_KEY);
            if (savedId && result.some((item) => item.id === savedId && !item.is_hidden)) {
                return savedId;
            }
            return (vis.length > 0 ? vis[0]?.id : '') || '';
        });
    }, [searchParams]);

    const enumFilterParams = useMemo(() => {
        const params = {};
        Object.entries(enumFilters).forEach(([fieldName, val]) => {
            if (val !== '' && val !== null && val !== undefined) {
                params[fieldName] = val;
            }
        });
        return params;
    }, [enumFilters]);

    const loadInstances = useCallback(async (modelId, currentKeyword, page, perPage, pasteFilters) => {
        if (!modelId) {
            setInstances([]);
            setTotalCount(0);
            return;
        }

        const seq = ++loadInstancesSeqRef.current;
        // 取消上一条还在飞的查询：搜索框连续输入时，旧请求会继续占用数据库，
        // 新请求排队后才能返回，页面就会表现为「输入后卡很久才出结果」。
        if (loadInstancesAbortRef.current) loadInstancesAbortRef.current.abort();
        const controller = new AbortController();
        loadInstancesAbortRef.current = controller;
        const savedScrollTop = tableScrollRef.current?.scrollTop ?? 0;
        setLoading(true);
        try {
            const result = await api.listModelInstances({
                model_definition_id: modelId,
                keyword: currentKeyword,
                page: page,
                per_page: perPage,
                filters: enumFilterParams,
                pasteFilters: pasteFilters || null,
                signal: controller.signal,
            });
            if (seq !== loadInstancesSeqRef.current) return;
            setInstances(result.items || []);
            setTotalCount(result.total || 0);
            setErrorMessage('');
            requestAnimationFrame(() => {
                if (tableScrollRef.current) {
                    tableScrollRef.current.scrollTop = savedScrollTop;
                }
            });
        } catch (error) {
            if (seq !== loadInstancesSeqRef.current || error?.name === 'AbortError') return;
            console.error(error);
            setInstances([]);
            setTotalCount(0);
            if (error.message && error.message.includes('无权限')) {
                setNoPermission(true);
            } else {
                alert(error.message || '加载模型实例失败');
            }
        } finally {
            if (seq === loadInstancesSeqRef.current) {
                setLoading(false);
            }
        }
    }, [enumFilterParams]);

    const loadApprovals = useCallback(async (modelId, page = 1) => {
        if (!modelId) {
            setApprovals([]);
            setApprovalsTotal(0);
            return;
        }
        setApprovalsLoading(true);
        try {
            const result = await api.listApprovals({
                model_definition_id: modelId,
                status: 'pending',
                page: page,
                per_page: 20,
            });
            setApprovals(result.items || []);
            setApprovalsTotal(result.total || 0);
            setApprovalsPage(page);
        } catch (error) {
            console.error(error);
            setApprovals([]);
            setApprovalsTotal(0);
        } finally {
            setApprovalsLoading(false);
        }
    }, []);

    const handleApprove = async (approvalId) => {
        if (!window.confirm('确定审批通过？数据将直接入库。')) return;
        try {
            await api.approveInstance(approvalId);
            loadApprovals(selectedModelId, approvalsPage);
            if (activeTab === 'data') {
                loadInstances(selectedModelId, searchKeyword, currentPage, pageSize, parsedPasteFilters);
            }
        } catch (error) {
            alert(error.message || '审批失败');
        }
    };

    const handleRejectApproval = async (approvalId) => {
        if (!window.confirm('确定拒绝此条数据？')) return;
        try {
            await api.updateApproval(approvalId, {data: {}, status: 'rejected'});
            loadApprovals(selectedModelId, approvalsPage);
        } catch (error) {
            alert(error.message || '操作失败');
        }
    };

    const handleEditApproval = async (approval) => {
        setEditingApproval(approval);
        try {
            const data = typeof approval.data === 'string' ? JSON.parse(approval.data) : approval.data;
            setApprovalEditData(JSON.stringify(data, null, 2));
        } catch {
            setApprovalEditData('{}');
        }
    };

    const handleSaveApprovalEdit = async () => {
        if (!editingApproval) return;
        try {
            const data = JSON.parse(approvalEditData);
            await api.updateApproval(editingApproval.id, {data});
            alert('保存成功');
            setEditingApproval(null);
            loadApprovals(selectedModelId, approvalsPage);
        } catch (error) {
            alert(error.message || '保存失败');
        }
    };

    useEffect(() => {
        const bootstrap = async () => {
            try {
                setErrorMessage('');
                const cmdbBase = getCmdbApiBase();
                const token = getStoredAuthToken();
                const headers = token ? {Authorization: `Bearer ${token}`} : {};
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=model-instance&resource_id=*&permission=model-instance:read`, {headers});
                if (res.ok) {
                    const data = await res.json();
                    if (!data.allowed) {
                        setNoPermission(true);
                        return;
                    }
                    setNoPermission(false);
                }
                await loadModels();
                const permChecks = await Promise.allSettled([
                    fetch(`${cmdbBase}/api/check-permission?resource_type=model-instance&resource_id=*&permission=model-instance:export`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=model-instance&resource_id=*&permission=model-instance:export-template`, {headers}).then(r => r.json()),
                    fetch(`${cmdbBase}/api/check-permission?resource_type=model-instance&resource_id=*&permission=model-instance:import`, {headers}).then(r => r.json()),
                ]);
                setPerms({
                    export: permChecks[0].status === 'fulfilled' && permChecks[0].value.allowed,
                    exportTemplate: permChecks[1].status === 'fulfilled' && permChecks[1].value.allowed,
                    import: permChecks[2].status === 'fulfilled' && permChecks[2].value.allowed,
                });
            } catch (error) {
                console.error(error);
                setModels([]);
                setInstances([]);
                alert(error.message || '加载模型列表失败');
            }
        };

        bootstrap();
    }, [loadModels]);

    useEffect(() => {
        api.listNotificationConfigs().then((res) => {
            setNotificationConfigs(Array.isArray(res) ? res : (res?.items || []));
        }).catch(() => {
            setNotificationConfigs([]);
        });
    }, []);

    useEffect(() => {
        const urlKw = searchParams.get('keyword') || searchParams.get('search') || searchParams.get('q') || '';
        setKeyword(urlKw);
        setSearchKeyword(urlKw);
        setCurrentPage(1);
        setEnumFilters({});
        // 切换模型时清空高级查询条件：否则上一模型的可视化筛选/粘贴过滤器会残留并继续作用到新模型
        setParsedPasteFilters(null);
        setPasteFilterText('');
        setVisualFilters([{field: '', op: 'eq', value: ''}]);
        setShowPasteFilter(false);
    }, [selectedModelId, searchParams]);

    useEffect(() => {
        loadInstances(selectedModelId, searchKeyword, currentPage, pageSize, parsedPasteFilters);
    }, [selectedModelId, searchKeyword, currentPage, pageSize, loadInstances, parsedPasteFilters]);

    // Handle URL params for approval tab auto-switch
    useEffect(() => {
        const approvalParam = searchParams.get('approval');
        if (approvalParam === '1') {
            setActiveTab('approval');
        }
    }, [searchParams]);

    // Load approvals when switching to approval tab or model changes
    useEffect(() => {
        if (activeTab === 'approval' && selectedModelId) {
            loadApprovals(selectedModelId, 1);
        }
    }, [activeTab, selectedModelId, loadApprovals]);

    useEffect(() => {
        if (!selectedModel) {
            setSelectedDisplayFieldNames([]);
            setShowDisplayFieldPanel(false);
            setExpandedJson(null);
            return;
        }

        setSelectedDisplayFieldNames((prev) => {
            const availableFieldNames = visibleFields.map((field) => field.name);
            const nextSelected = prev.filter((fieldName) => availableFieldNames.includes(fieldName));
            const nextDefaultFieldNames = defaultDisplayFields.map((field) => field.name);
            const isLegacyStatusOnlySelection = nextSelected.length === 1 && nextSelected[0] === 'status';

            if (nextSelected.length > 0 && !isLegacyStatusOnlySelection) {
                return nextSelected;
            }

            return nextDefaultFieldNames;
        });
    }, [defaultDisplayFields, selectedModel, visibleFields]);

    useEffect(() => {
        if (currentPage > totalPages) {
            setCurrentPage(totalPages);
        }
    }, [currentPage, totalPages]);

    useEffect(() => {
        setSelectedInstanceIds((prev) => prev.filter((instanceId) => instances.some((instance) => instance.id === instanceId)));
    }, [instances]);

    useEffect(() => {
        const relationFields = visibleFields.filter((field) => field.type === 'relation' && field.relation?.model_id);
        if (relationFields.length === 0) {
            setRelationOptionsMap({});
            setLoadingRelationFields([]);
            return;
        }

        let ignore = false;

        const loadRelationOptions = async () => {
            const targetIds = Array.from(new Set(relationFields.map((field) => field.relation.model_id).filter(Boolean)));
            setLoadingRelationFields(targetIds);

            const results = await Promise.allSettled(relationFields.map(async (field) => {
                const targetModelId = field.relation.model_id;
                const displayField = (field.relation?.display_field || '').trim();
                const response = await api.listModelInstanceRelationOptions(targetModelId, selectedModel?.id, field.name, editingInstanceId || '', displayField);
                return [`${field.name}_${targetModelId}`, response.options || []];
            }));

            if (ignore) {
                return;
            }

            const resolved = {};
            for (const r of results) {
                if (r.status === 'fulfilled') {
                    const [key, options] = r.value;
                    resolved[key] = options;
                } else {
                    console.warn('关联模型选项加载失败:', r.reason);
                }
            }
            // 合并而非整体替换：切换模型时会先渲染一次新模型的表格，若这里把 map 清成
            // 只含本次结果的空表，关联列会先闪出内部 ID 再变显示名。保留上一份已加载的
            // 选项（key 含字段名+目标模型，跨模型不会互相覆盖），新结果覆盖旧值。
            setRelationOptionsMap((prev) => ({ ...prev, ...resolved }));
            setLoadingRelationFields([]);
        };

        loadRelationOptions();

        return () => {
            ignore = true;
        };
    }, [visibleFields, selectedModel?.id, editingInstanceId]);

    useEffect(() => {
        const refFields = visibleFields.filter((field) => field.ref_model?.model_id && field.ref_model?.field_name);
        if (refFields.length === 0) {
            setRefModelOptionsMap({});
            setLoadingRefModelFields([]);
            return;
        }

        let ignore = false;

        const loadRefModelOptions = async () => {
            const targetModelIds = Array.from(new Set(refFields.map((f) => f.ref_model.model_id).filter(Boolean)));
            setLoadingRefModelFields(targetModelIds);

            const results = await Promise.allSettled(refFields.map(async (field) => {
                const targetModelId = field.ref_model.model_id;
                const targetFieldName = field.ref_model.field_name;
                const response = await api.listModelInstances({
                    model_definition_id: targetModelId,
                    per_page: 500,
                });
                const items = response?.items || [];
                const optionMap = new Map();
                for (const inst of items) {
                    const val = inst.data ? inst.data[targetFieldName] : undefined;
                    if (val !== undefined && val !== null && String(val).trim() !== '') {
                        const strVal = String(val);
                        if (!optionMap.has(strVal)) {
                            optionMap.set(strVal, {
                                value: strVal,
                                label: strVal,
                                instanceId: inst.id,
                            });
                        }
                    }
                }
                const options = Array.from(optionMap.values());
                return [`${field.name}_${targetModelId}`, options];
            }));

            if (ignore) {
                return;
            }

            const resolved = {};
            for (const r of results) {
                if (r.status === 'fulfilled') {
                    const [key, options] = r.value;
                    resolved[key] = options;
                } else {
                    console.warn('引用模型字段选项加载失败:', r.reason);
                }
            }
            setRefModelOptionsMap(resolved);
            setLoadingRefModelFields([]);
        };

        loadRefModelOptions();

        return () => {
            ignore = true;
        };
    }, [visibleFields, selectedModel?.id]);

    useEffect(() => {
        if (!editingInstanceId) {
            setInverseRelations([]);
            return;
        }
        let ignore = false;
        setInverseLoading(true);
        api.getInverseRelations(editingInstanceId).then((res) => {
            if (!ignore) {
                setInverseRelations(res?.relations || []);
                setInverseLoading(false);
            }
        }).catch(() => {
            if (!ignore) {
                setInverseRelations([]);
                setInverseLoading(false);
            }
        });
        return () => {
            ignore = true;
        };
    }, [editingInstanceId]);

    useEffect(() => {
        if (!detailInstance?.id) {
            setDetailInverseRelations([]);
            setDetailFieldAlerts([]);
            setDetailChanges([]);
            return;
        }
        let ignore = false;
        setDetailInverseLoading(true);
        setDetailChangesLoading(true);
        api.getInstanceFieldAlerts(detailInstance.id).then((res) => {
            if (!ignore) {
                setDetailFieldAlerts(res.items || []);
            }
        }).catch(() => {
            if (!ignore) {
                setDetailFieldAlerts([]);
            }
        });
        api.getInstanceChanges(detailInstance.id, 1, 50, hideCascadeChanges).then((res) => {
            if (!ignore) {
                setDetailChanges(res.items || []);
                setDetailChangesLoading(false);
            }
        }).catch(() => {
            if (!ignore) {
                setDetailChanges([]);
                setDetailChangesLoading(false);
            }
        });
        api.getInverseRelations(detailInstance.id).then((res) => {
            if (!ignore) {
                setDetailInverseRelations(res?.relations || []);
                setDetailInverseLoading(false);
            }
        }).catch(() => {
            if (!ignore) {
                setDetailInverseRelations([]);
                setDetailInverseLoading(false);
            }
        });
        return () => {
            ignore = true;
        };
    }, [detailInstance?.id, hideCascadeChanges]);

    const resetForm = useCallback(() => {
        setForm({});
        setEditingInstanceId('');
        setIsCreateIntent(false);
        setIsCopyMode(false);
        setShowModal(false);
        setSubmitting(false);
        setErrorMessage('');
        setInverseRelations([]);
        setFieldAlerts({});
    }, []);

    const openCreateModal = () => {
        if (!selectedModel) return;
        setForm(createFormFromModel(selectedModel, {}, user?.username || ''));
        setEditingInstanceId('');
        setIsCreateIntent(true);
        setIsCopyMode(false);
        setShowModal(true);
        setErrorMessage('');
        setFieldAlerts({});
    };

    const openEditModal = (instance) => {
        if (!selectedModel) return;
        setForm(createFormFromModel(selectedModel, instance.data || {}, user?.username || '', instance));
        setEditingInstanceId(instance.id);
        setIsCreateIntent(false);
        setIsCopyMode(false);
        setShowModal(true);
        setErrorMessage('');
        loadInstanceFieldAlerts(instance, selectedModel);
    };

    // 复制：预填源实例的全部字段值，但以「新建」方式提交；
    // createTime/creator 不预填，保存后由后端按当前用户/当前时间生成
    const openCopyModal = (instance) => {
        if (!selectedModel) return;
        const copyData = {...(instance.data || {})};
        delete copyData.createTime;
        delete copyData.creator;
        setForm(createFormFromModel(selectedModel, copyData, user?.username || ''));
        setEditingInstanceId('');
        setIsCreateIntent(true);
        setIsCopyMode(true);
        setShowModal(true);
        setErrorMessage('');
        setFieldAlerts({});
    };

    // 编辑时回填已配置的字段告警
    const loadInstanceFieldAlerts = async (instance, model) => {
        try {
            const res = await api.getInstanceFieldAlerts(instance.id);
            const items = res.items || [];
            const next = {};
            for (const item of items) {
                // 如果有未关闭或已记录的告警任务，回填其参数
                const f = (model?.fields || []).find((x) => x.name === item.field_name);
                if (!f || !f.field_alert?.enabled) continue;
                if (item.trigger_type === 'days') {
                    next[item.field_name] = {
                        enabled: true,
                        trigger_type: 'days',
                        days: Number(item.days) || 0,
                        value: '',
                        status: item.status,
                        last_error: item.last_error,
                        repeat_enabled: Boolean(item.repeat_enabled),
                        repeat_interval: Number(item.repeat_interval) || 1,
                        repeat_unit: item.repeat_unit === 'hour' ? 'hour' : 'day',
                        repeat_times: Number(item.repeat_times) || 1,
                    };
                } else {
                    const raw = String(item.alert_time || '').replace('T', ' ');
                    const val = f.type === 'date' ? raw.slice(0, 10) : raw.slice(0, 19);
                    next[item.field_name] = {
                        enabled: true,
                        trigger_type: 'absolute',
                        days: 0,
                        value: val,
                        status: item.status,
                        last_error: item.last_error,
                        repeat_enabled: Boolean(item.repeat_enabled),
                        repeat_interval: Number(item.repeat_interval) || 1,
                        repeat_unit: item.repeat_unit === 'hour' ? 'hour' : 'day',
                        repeat_times: Number(item.repeat_times) || 1,
                    };
                }
            }
            setFieldAlerts(next);
        } catch {
            setFieldAlerts({});
        }
    };

    const handleFieldAlertChange = (fieldName, patch) => {
        setFieldAlerts((prev) => {
            const current = prev[fieldName] || {enabled: false, trigger_type: 'days', days: 1, value: '', repeat_enabled: false, repeat_interval: 1, repeat_unit: 'day', repeat_times: 1};
            return {...prev, [fieldName]: {...current, ...patch}};
        });
    };

    const openLinkImpact = async (instance) => {
        setLinkImpactLoading(true);
        setLinkImpactData(null);
        try {
            const res = await api.getLinkImpact(instance.id);
            setLinkImpactData(res || {source: null, edges: []});
        } catch (error) {
            console.error(error);
            setLinkImpactData({source: null, edges: [], error: error.message});
        } finally {
            setLinkImpactLoading(false);
        }
    };

    const handleFieldChange = (field, value) => {
        setForm((prev) => ({
            ...prev,
            [field.name]: value,
        }));
    };

    const handleSearch = async () => {
        setSearchKeyword(keyword.trim());
        setCurrentPage(1);
    };

    useEffect(() => {
        const el = tableBodyScrollRef.current;
        if (!el || activeTab !== 'data') return undefined;
        const update = () => setHScrollInfo({left: el.scrollLeft, client: el.clientWidth, total: el.scrollWidth});
        update();
        el.addEventListener('scroll', update, {passive: true});
        const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(update) : null;
        if (observer) {
            observer.observe(el);
            if (el.firstElementChild) observer.observe(el.firstElementChild);
        }
        return () => {
            el.removeEventListener('scroll', update);
            if (observer) observer.disconnect();
        };
    }, [activeTab, selectedModelId, instances]);

    // 横向滚动条定位：贴在列表可视区底部（列表被裁切时贴底部边缘，未裁切时贴在表格下方）
    useEffect(() => {
        const el = tableBodyScrollRef.current;
        const wrapper = el?.closest('.model-content-wrapper');
        if (!el || !wrapper) return undefined;
        const update = () => {
            const innerRect = el.getBoundingClientRect();
            const wrapperRect = wrapper.getBoundingClientRect();
            const visibleBottom = Math.min(innerRect.bottom, wrapperRect.bottom);
            setHScrollbarBox({
                left: innerRect.left - wrapperRect.left,
                width: innerRect.width,
                bottom: Math.max(2, wrapperRect.bottom - visibleBottom + 2),
            });
        };
        update();
        window.addEventListener('resize', update);
        const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(update) : null;
        if (observer) {
            observer.observe(wrapper);
            observer.observe(el);
        }
        return () => {
            window.removeEventListener('resize', update);
            if (observer) observer.disconnect();
        };
    }, [activeTab, selectedModelId, instances, listAreaHovered]);

    const handleHScrollPointerDown = (event) => {
        const el = tableBodyScrollRef.current;
        const thumb = event.currentTarget;
        if (!el) return;
        event.preventDefault();
        hScrollDragRef.current = {
            startX: event.clientX,
            startLeft: el.scrollLeft,
            trackWidth: thumb.parentElement.clientWidth,
            thumbWidth: thumb.clientWidth,
        };
        thumb.setPointerCapture(event.pointerId);
    };

    const handleHScrollPointerMove = (event) => {
        const drag = hScrollDragRef.current;
        const el = tableBodyScrollRef.current;
        if (!drag || !el) return;
        const travel = drag.trackWidth - drag.thumbWidth;
        const maxScroll = el.scrollWidth - el.clientWidth;
        if (travel > 0 && maxScroll > 0) {
            el.scrollLeft = drag.startLeft + ((event.clientX - drag.startX) / travel) * maxScroll;
        }
    };

    const handleHScrollPointerUp = () => {
        hScrollDragRef.current = null;
    };

    const handleEnumFilterChange = (fieldName, value) => {
        setEnumFilters((prev) => ({...prev, [fieldName]: value}));
        setCurrentPage(1);
    };

    useEffect(() => {
        const visibleNames = new Set(activeDisplayFields.map((field) => field.name));
        setEnumFilters((prev) => {
            const next = Object.fromEntries(
                Object.entries(prev).filter(([k]) => visibleNames.has(k))
            );
            return Object.keys(next).length === Object.keys(prev).length ? prev : next;
        });
    }, [activeDisplayFields]);

    const parsePasteFilters = (text) => {
        if (!text || !text.trim()) return null;
        let normalized = text.trim();
        normalized = normalized.replace(/'/g, '"');
        normalized = normalized.replace(/\bTrue\b/g, 'true');
        normalized = normalized.replace(/\bFalse\b/g, 'false');
        normalized = normalized.replace(/\bNone\b/g, 'null');
        try {
            const parsed = JSON.parse(normalized);
            if (!Array.isArray(parsed)) return null;
            return parsed.filter((item) => item && typeof item === 'object' && !Array.isArray(item));
        } catch {
            return null;
        }
    };

    const handleApplyPasteFilter = () => {
        const parsed = parsePasteFilters(pasteFilterText);
        if (parsed === null && pasteFilterText.trim()) {
            window.alert('粘贴的过滤器格式不正确，请使用 JSON 或 Python 列表格式，例如：\n[{"instance_id": "xxx"}, {"status": true}]');
            return;
        }
        setParsedPasteFilters(parsed);
        setCurrentPage(1);
    };

    const handleAddVisualFilterRow = () => {
        setVisualFilters((prev) => [...prev, {field: '', op: 'eq', value: ''}]);
    };

    const handleRemoveVisualFilterRow = (index) => {
        setVisualFilters((prev) => {
            const next = prev.filter((_, i) => i !== index);
            return next.length > 0 ? next : [{field: '', op: 'eq', value: ''}];
        });
    };

    const handleVisualFilterChange = (index, key, val) => {
        setVisualFilters((prev) => {
            const next = [...prev];
            if (key === 'field') {
                const fieldObj = visibleFields.find((item) => item.name === val) || null;
                const operators = getVisualFilterOperators(fieldObj);
                next[index] = {
                    ...next[index],
                    field: val,
                    op: operators.length > 0 ? operators[0].value : 'eq',
                    value: '',
                    valueEnd: '',
                };
                return next;
            }
            next[index] = {...next[index], [key]: val};
            return next;
        });
    };

    const handleApplyVisualFilter = () => {
        const validRows = visualFilters.filter((row) => row.field && row.field.trim());
        if (validRows.length === 0) {
            setParsedPasteFilters(null);
            setShowPasteFilter(false);
            setCurrentPage(1);
            return;
        }
        const filterObjs = validRows.map((row) => {
            const field = row.field.trim();
            const fieldObj = visibleFields.find((item) => item.name === field) || null;
            const op = row.op || 'eq';
            const rawVal = row.value !== undefined ? String(row.value).trim() : '';
            const dateOnly = getDateFilterInputType(fieldObj) === 'date';

            // 日期范围：拆成 >= 开始 且 <= 结束 两个条件，开始/结束各自补全时分秒
            if (op === 'in_range') {
                const startVal = normalizeDateFilterValue(row.value, 'start', dateOnly);
                const endVal = normalizeDateFilterValue(row.valueEnd, 'end', dateOnly);
                const range = {};
                if (startVal) range.gte = startVal;
                if (endVal) range.lte = endVal;
                if (Object.keys(range).length === 0) return null;
                return {[field]: range};
            }

            if (op === 'is_empty' || op === 'not_empty') {
                return {[field]: {[op]: ''}};
            }

            // 日期字段的单值比较：大于/大于等于按当天结束，小于/小于等于按当天开始
            if (isDateFilterField(fieldObj) && rawVal) {
                if (op === 'gte' || op === 'lt') {
                    return {[field]: {[op]: normalizeDateFilterValue(rawVal, 'start', dateOnly)}};
                }
                if (op === 'lte' || op === 'gt') {
                    return {[field]: {[op]: normalizeDateFilterValue(rawVal, 'end', dateOnly)}};
                }
            }

            if (op === 'eq') {
                return {[field]: rawVal};
            }
            return {[field]: {[op]: rawVal}};
        }).filter(Boolean);
        setParsedPasteFilters(filterObjs);
        setCurrentPage(1);
    };

    const handleClearPasteFilter = () => {
        setPasteFilterText('');
        setVisualFilters([{field: '', op: 'eq', value: ''}]);
        setParsedPasteFilters(null);
        setCurrentPage(1);
    };

    useEffect(() => {
        if (!selectedModelId) return;
        const timer = setTimeout(() => {
            setSearchKeyword(keyword.trim());
            setCurrentPage(1);
        }, 400);
        return () => clearTimeout(timer);
    }, [keyword, selectedModelId]);

    const handleToggleDisplayField = (fieldName) => {
        setSelectedDisplayFieldNames((prev) => {
            if (prev.includes(fieldName)) {
                if (prev.length === 1) {
                    return prev;
                }
                return prev.filter((item) => item !== fieldName);
            }

            return [...prev, fieldName];
        });
    };

    const handleSelectAllDisplayFields = () => {
        setSelectedDisplayFieldNames(visibleFields.map((field) => field.name));
    };

    const handleResetDisplayFields = () => {
        setSelectedDisplayFieldNames(defaultDisplayFields.map((field) => field.name));
    };

    const buildFieldAlertsPayload = () => {
        const alerts = {};
        const fields = Array.isArray(selectedModel?.fields) ? selectedModel.fields : [];
        for (const field of fields) {
            if (field.type !== 'date' && field.type !== 'datetime') continue;
            if (!field.field_alert?.enabled) continue;
            const cfg = fieldAlerts[field.name];
            if (!cfg || !cfg.enabled) continue;
            if (cfg.trigger_type === 'absolute') {
                const val = String(cfg.value || '').trim();
                if (val) {
                    alerts[field.name] = {
                        trigger_type: 'absolute',
                        value: val,
                        ...buildRepeatPayload(cfg),
                    };
                }
            } else {
                alerts[field.name] = {
                    trigger_type: 'days',
                    days: Math.max(0, Number(cfg.days) || 0),
                    ...buildRepeatPayload(cfg),
                };
            }
        }
        return alerts;
    };

    const buildRepeatPayload = (cfg) => {
        if (!cfg?.repeat_enabled) return {};
        const interval = Math.max(1, Number(cfg.repeat_interval) || 0);
        const times = Math.min(100, Math.max(1, Number(cfg.repeat_times) || 0));
        if (interval <= 0 || times <= 0) return {};
        return {
            repeat_enabled: true,
            repeat_interval: interval,
            repeat_unit: cfg.repeat_unit === 'hour' ? 'hour' : 'day',
            repeat_times: times,
        };
    };

    const handleSubmit = async () => {
        if (!selectedModel) {
            alert('请先选择模型');
            return;
        }

        const fields = Array.isArray(selectedModel?.fields) ? selectedModel.fields : [];
        for (const field of fields) {
            if (field.type === 'ip') {
                const ipVer = (field.ip_version || 'ipv4').toLowerCase();
                if (ipVer === 'ipv4') {
                    const val = form[field.name];
                    const valStr = val === undefined || val === null ? '' : String(val).trim();
                    if (valStr && !IPV4_REGEX.test(valStr)) {
                        alert(`【${field.label || field.name}】格式不正确，必须为合法的 IPv4 地址`);
                        return;
                    }
                }
            }
        }

        setSubmitting(true);

        try {
            const payload = {
                model_definition_id: selectedModel.id,
                data: buildPayloadFromForm(selectedModel, form),
                field_alerts: buildFieldAlertsPayload(),
            };

            if (isCreateIntent) {
                await api.createModelInstance(payload);
            } else if (editingInstanceId) {
                await api.updateModelInstance(editingInstanceId, payload);
            } else {
                await api.createModelInstance(payload);
            }

            resetForm();
            await loadInstances(selectedModel.id, searchKeyword, currentPage, pageSize, parsedPasteFilters);
        } catch (error) {
            console.error(error);
            const msg = error.message || '';
            alert(msg);
        } finally {
            setSubmitting(false);
        }
    };

    const handleDelete = async (instanceId) => {
        if (!window.confirm('确定删除这个模型实例吗？')) return;

        try {
            setErrorMessage('');
            await api.deleteModelInstance(instanceId);
            setSelectedInstanceIds((prev) => prev.filter((item) => item !== instanceId));
            await loadInstances(selectedModelId, searchKeyword, currentPage, pageSize, parsedPasteFilters);
        } catch (error) {
            console.error(error);
            alert(error.message || '删除模型实例失败');
        }
    };

    const handleToggleInstanceSelection = (instanceId) => {
        setSelectedInstanceIds((prev) => (
            prev.includes(instanceId)
                ? prev.filter((item) => item !== instanceId)
                : [...prev, instanceId]
        ));
    };

    const handleToggleSelectAllPaged = () => {
        if (instances.length === 0) {
            return;
        }

        setSelectedInstanceIds((prev) => {
            const pagedIds = instances.map((instance) => instance.id);
            if (pagedIds.every((instanceId) => prev.includes(instanceId))) {
                return prev.filter((instanceId) => !pagedIds.includes(instanceId));
            }

            return Array.from(new Set([...prev, ...pagedIds]));
        });
    };

    const handleComplianceCheck = async () => {
        if (!selectedModel) return;
        if (!window.confirm(`确定对模型「${selectedModel.name}」执行合规性检查吗？`)) return;
        try {
            const result = await api.startComplianceCheck(selectedModel.id);
            setComplianceJobId(result.job_id);
            setComplianceToast({msg: '任务已下发', type: 'success'});
            setTimeout(() => setComplianceToast(null), 2500);
        } catch (error) {
            console.error(error);
            setComplianceToast({msg: error.message || '启动合规性检查失败', type: 'error'});
            setTimeout(() => setComplianceToast(null), 2500);
        }
    };

    const handleOpenComplianceResults = () => {
        setSelectedComplianceJob(null);
        setComplianceJobsPage(1);
        loadComplianceJobs(1);
        setShowComplianceResults(true);
    };

    const loadComplianceJobs = async (page) => {
        if (!selectedModelId) return;
        try {
            const res = await api.listComplianceJobs(selectedModelId, page);
            setComplianceJobs(res.records || []);
            setComplianceJobsTotal(res.total || 0);
            setComplianceJobsPage(res.page || 1);
        } catch (error) {
            console.error(error);
        }
    };

    const handleSelectComplianceJob = (job) => {
        setSelectedComplianceJob(job);
        setCompliancePage(1);
        setComplianceFilter('');
        loadComplianceResults(job.id, 1, '');
    };

    const loadComplianceResults = async (jobId, page, status) => {
        if (!jobId) return;
        try {
            const res = await api.getComplianceResults(jobId, page, 50, status);
            setComplianceResults(res.items || []);
            setComplianceTotal(res.total || 0);
            setCompliancePage(res.page || 1);
        } catch (error) {
            console.error(error);
        }
    };

    const openAuthModal = async (targetInstances) => {
        setAuthModalTargets(targetInstances || []);
        setShowAuthModal(true);
        try {
            const [uRes, rRes, gRes] = await Promise.all([
                api.listUsers().catch(() => []),
                api.listRoles().catch(() => []),
                api.listUserGroups().catch(() => []),
            ]);
            const uList = Array.isArray(uRes) ? uRes : (uRes?.users || uRes?.items || []);
            const rList = Array.isArray(rRes) ? rRes : (rRes?.roles || rRes?.items || []);
            const gList = Array.isArray(gRes) ? gRes : (gRes?.groups || gRes?.items || []);
            setAuthUsers(uList);
            setAuthRoles(rList);
            setAuthGroups(gList);
            if (authForm.subject_type === 'user' && uList.length > 0 && !authForm.subject_id) {
                setAuthForm(prev => ({...prev, subject_id: uList[0].id}));
            }
        } catch (e) {
            console.error('加载授权对象列表失败:', e);
        }
    };

    const handleSaveAuth = async () => {
        if (!authForm.subject_id) {
            alert('请选择授权主体');
            return;
        }
        if (!authModalTargets.length) {
            alert('未选择目标实例');
            return;
        }
        setAuthLoading(true);
        try {
            const payload = {
                resource_type: selectedModelId || 'model-instance',
                resource_ids: authModalTargets.map(t => t.id),
                user_id: authForm.subject_type === 'user' ? authForm.subject_id : '',
                role_id: authForm.subject_type === 'role' ? authForm.subject_id : '',
                group_id: authForm.subject_type === 'group' ? authForm.subject_id : '',
                permission_code: authForm.permission_code,
                effect: 'allow',
            };
            console.log('正在提交实例批量授权请求:', payload);
            await api.batchCreateResourcePermissions(payload);
            alert(`成功为 ${authModalTargets.length} 条实例分配权限！`);
            setShowAuthModal(false);
        } catch (err) {
            alert('授权失败: ' + (err.message || '未知错误'));
        } finally {
            setAuthLoading(false);
        }
    };

    const openBatchEditModal = () => {
        if (selectedInstanceIds.length === 0) return;
        setBatchEditValues({});
        setBatchEditField('');
        setBatchEditProgress({done: 0, total: 0});
        setShowBatchEditModal(true);
    };

    const closeBatchEditModal = () => {
        if (batchEditing) return;
        setShowBatchEditModal(false);
        setBatchEditValues({});
        setBatchEditField('');
        setBatchEditProgress({done: 0, total: 0});
    };

    // 时效白名单：加载当前模型的白名单条目
    const loadValidityWhitelist = useCallback(async (modelId) => {
        if (!modelId) {
            setValidityWhitelistItems([]);
            return;
        }
        setValidityWhitelistLoading(true);
        try {
            const result = await api.listValidityWhitelist(modelId);
            setValidityWhitelistItems(result.items || []);
        } catch (error) {
            console.error(error);
            setValidityWhitelistItems([]);
            if (error.message && error.message.includes('无权限')) {
                alert('没有查看数据有效性的权限，无法使用时效白名单');
            } else {
                alert(error.message || '加载时效白名单失败');
            }
        } finally {
            setValidityWhitelistLoading(false);
        }
    }, []);

    const openValidityWhitelistModal = () => {
        if (!selectedModelId) return;
        setShowValidityWhitelistModal(true);
        loadValidityWhitelist(selectedModelId);
    };

    const closeValidityWhitelistModal = () => {
        if (validityWhitelistSubmitting) return;
        setShowValidityWhitelistModal(false);
    };

    // 把当前勾选的实例加入白名单：加入后时效巡检不再检查这些实例
    const handleAddSelectedToWhitelist = async (reason) => {
        const ids = [...selectedInstanceIds];
        if (ids.length === 0) return;
        setValidityWhitelistSubmitting(true);
        try {
            await api.addValidityWhitelist({
                modelDefinitionId: selectedModelId,
                instanceIds: ids,
                reason: reason || '',
            });
            await loadValidityWhitelist(selectedModelId);
            setSelectedInstanceIds([]);
            // 加入白名单会把这些实例的数据状态恢复为有效，重新拉列表以展示最新状态
            await loadInstances(selectedModelId, searchKeyword, currentPage, pageSize, parsedPasteFilters).catch(() => {});
        } catch (error) {
            console.error(error);
            alert(error.message || '加入时效白名单失败');
        } finally {
            setValidityWhitelistSubmitting(false);
        }
    };

    // 移出白名单：移出后重新受时效规则约束
    const handleRemoveFromValidityWhitelist = async (ids) => {
        if (!ids || ids.length === 0) return;
        setValidityWhitelistSubmitting(true);
        try {
            await api.removeValidityWhitelist(ids);
            await loadValidityWhitelist(selectedModelId);
        } catch (error) {
            console.error(error);
            alert(error.message || '移出时效白名单失败');
        } finally {
            setValidityWhitelistSubmitting(false);
        }
    };

    // 下拉选择要批量编辑的字段：初始化该字段的默认新值，便于直接输入
    const handleBatchEditSelectField = (fieldName) => {
        setBatchEditField(fieldName);
        const field = batchEditableFields.find((item) => item.name === fieldName);
        if (field) {
            setBatchEditValues((prev) => (
                Object.prototype.hasOwnProperty.call(prev, field.name)
                    ? prev
                    : {...prev, [field.name]: getInitialValue(field)}
            ));
        }
    };

    const handleBatchEditFieldChange = (field, value) => {
        setBatchEditValues((prev) => ({...prev, [field.name]: value}));
    };

    const handleSubmitBatchEdit = async () => {
        if (!selectedModel) return;

        const targets = instances.filter((item) => selectedInstanceIds.includes(item.id));
        if (targets.length === 0) {
            alert('未找到已选中的实例，请重新选择');
            return;
        }

        const field = batchEditableFields.find((item) => item.name === batchEditField);
        if (!field) {
            alert('请先选择要批量编辑的字段');
            return;
        }

        // IP 字段格式校验（与单条编辑保持一致）
        if (field.type === 'ip' && (field.ip_version || 'ipv4').toLowerCase() === 'ipv4') {
            const raw = batchEditValues[field.name];
            const valStr = raw === undefined || raw === null ? '' : String(raw).trim();
            if (valStr && !IPV4_REGEX.test(valStr)) {
                alert(`【${field.label || field.name}】格式不正确，必须为合法的 IPv4 地址`);
                return;
            }
        }

        // 「数据状态」是系统字段：buildPayloadFromForm 会跳过它，这里直接按布尔值转换，
        // 且必须写入 data.status（固定字段名），后端才会显式更新该值
        let converted;
        if (isStatusField(field)) {
            converted = {status: Boolean(batchEditValues[field.name])};
        } else {
            try {
                converted = buildPayloadFromForm({fields: [field]}, batchEditValues);
            } catch {
                alert(`【${field.label || field.name}】内容不是合法的 JSON，请检查后重试`);
                return;
            }
        }

        const rawNew = converted[field.name];
        const displayValue = field.type === 'password'
            ? '（已输入的密码，此处不显示）'
            : isStatusField(field)
                ? `「${Boolean(rawNew) ? '有效' : '无效'}」`
                : rawNew === '' || rawNew === undefined || rawNew === null
                    ? '空值（清空该字段）'
                    : `「${typeof rawNew === 'object' ? JSON.stringify(rawNew) : String(rawNew)}」`;
        if (!window.confirm(`确定将已选中的 ${targets.length} 条实例的「${field.label || field.name}」字段批量修改为${displayValue}吗？`)) {
            return;
        }

        setBatchEditing(true);
        setBatchEditProgress({done: 0, total: targets.length});

        // 只提交字段补丁，由后端对每个实例与自身现有数据合并（与单条编辑语义一致）
        const patch = converted;

        const labelMap = new Map(targets.map((t) => [t.id, String((t.data || {})[primaryField?.name || 'name'] ?? t.id)]));
        const labelOf = (instId) => labelMap.get(instId) || instId;

        let successCount = 0;
        let failedCount = 0;
        let failures = [];
        try {
            await api.batchUpdateModelInstances({
                modelDefinitionId: selectedModel.id,
                instanceIds: targets.map((t) => t.id),
                data: patch,
            });
            // 轮询后台任务进度（服务端并发处理，页面刷新不会中断任务）
            const progress = await new Promise((resolve) => {
                const timer = setInterval(async () => {
                    let data = null;
                    try {
                        data = await api.batchUpdateModelStatus(selectedModel.id);
                    } catch {
                        return;
                    }
                    if (!data || data.status === 'idle') {
                        clearInterval(timer);
                        resolve(data || {status: 'idle', total: targets.length, processed: targets.length, succeeded: 0, failures: [{id: '*', error: '任务状态已丢失，请刷新列表核对'}]});
                        return;
                    }
                    setBatchEditProgress({done: data.processed ?? 0, total: data.total ?? targets.length});
                    if (data.status === 'running') return;
                    clearInterval(timer);
                    resolve(data);
                }, 1000);
            });
            successCount = progress?.succeeded || 0;
            failedCount = progress?.failed != null ? progress.failed : (progress?.failures || []).length;
            failures = (progress?.failures || []).map((f) => `${labelOf(f.id)}：${f.error || '更新失败'}`);
        } catch (error) {
            setBatchEditing(false);
            setBatchEditProgress({done: 0, total: 0});
            alert(`批量编辑失败：${error.message || '请求失败'}`);
            return;
        }

        setBatchEditing(false);

        if (failedCount === 0) {
            alert(`批量编辑完成，成功更新 ${successCount} 条实例`);
        } else {
            alert(`批量编辑完成：成功 ${successCount} 条，失败 ${failedCount} 条\n${failures.slice(0, 5).join('\n')}${failures.length > 5 ? '\n…' : ''}`);
        }

        if (successCount > 0) {
            setSelectedInstanceIds([]);
            setShowBatchEditModal(false);
            setBatchEditValues({});
            setBatchEditField('');
            setBatchEditProgress({done: 0, total: 0});
            await loadInstances(selectedModelId, searchKeyword, currentPage, pageSize, parsedPasteFilters);
        }
    };

    // 批量删除使用页内确认弹窗：确认后立即关闭，避免模态遮罩在删除/刷新期间锁住页面；
    // 删除进度由工具栏按钮的「删除中...」状态反馈，并禁用按钮防止重复提交。
    const openBatchDeleteConfirm = () => {
        if (selectedInstanceIds.length === 0) return;
        setErrorMessage('');
        setBatchDeleteConfirm({open: true, loading: false, count: selectedInstanceIds.length});
    };

    const closeBatchDeleteConfirm = () => {
        // 删除进行中不允许关闭，避免误以为没删成功再点一次
        setBatchDeleteConfirm(prev => (prev.loading ? prev : {open: false, loading: false, count: 0}));
    };

    const showBatchDeleteToast = (msg, type) => {
        setBatchDeleteToast({msg, type});
        setTimeout(() => setBatchDeleteToast(null), type === 'error' ? 5000 : 2500);
    };

    const handleBatchDelete = async () => {
        const ids = [...selectedInstanceIds];
        const count = ids.length;
        if (count === 0) {
            setBatchDeleteConfirm({open: false, loading: false, count: 0});
            return;
        }

        // 提交到服务端异步任务：接口立即返回 job_id，后台逐条清理关联并删除；
        // 前端只做轻量轮询，不阻塞列表刷新，刷新/重新进入页面后仍由服务端继续执行。
        const idSet = new Set(ids);
        setBatchDeleteConfirm({open: false, loading: false, count: 0});
        setSelectedInstanceIds([]);
        // 先乐观移除已提交的行，避免用户继续看到这些正在删除的数据。
        setInstances(prev => prev.filter(item => !idSet.has(item.id)));
        setTotalCount(prev => Math.max(0, prev - count));
        try {
            const result = await api.batchDeleteModelInstances(ids);
            const jobID = result?.job_id;
            if (!jobID) throw new Error(result?.message || '批量删除任务提交失败');
            setBatchDeleteJobTip(`批量删除已提交：0/${count}`);
            showBatchDeleteToast(result.message || `批量删除任务已提交，共 ${count} 条`, 'success');
            try { localStorage.setItem(BATCH_DELETE_JOB_KEY, JSON.stringify({job_id: jobID, count})); } catch { /* ignore */ }
            if (batchDeletePollTimerRef.current) clearInterval(batchDeletePollTimerRef.current);
            pollBatchDeleteJob(jobID, count);
        } catch (error) {
            console.error(error);
            setBatchDeleteJobTip('');
            loadInstances(selectedModelId, searchKeyword, currentPage, pageSize, parsedPasteFilters);
            alert(error.message || '批量删除模型实例失败');
        }
    };

    const handleLogout = async () => {
        await logout();
        navigate('/login', {replace: true});
    };

    const handleExpandJson = useCallback((field, value) => {
        setExpandedJson({field: field.label || field.name, value});
    }, []);

    const handleCloseExpandJson = useCallback(() => {
        setExpandedJson(null);
    }, []);

    const handleRelationClick = useCallback(async (field, value, optionLabels, isRefModel = false) => {
        if (!value) return;
        if (isRefModel && field?.ref_model?.model_id) {
            const targetModelId = field.ref_model.model_id;
            const targetFieldName = field.ref_model.field_name || '';
            const searchVal = String(value || '').trim();
            const queryParams = new URLSearchParams();
            queryParams.set('modelDefinitionId', targetModelId);
            if (searchVal) {
                queryParams.set('keyword', searchVal);
            }
            navigate(`/model-instances?${queryParams.toString()}`);
            return;
        }
        const targetModelId = field.relation?.model_id || '';
        const targetModel = models.find((m) => m.id === targetModelId);
        if (optionLabels && optionLabels.length > 1) {
            setRelationDetail({instance: null, targetModel, fieldName: field.label || field.name, optionLabels});
            return;
        }
        try {
            const instance = await api.getModelInstance(value);
            setRelationDetail({instance, targetModel, fieldName: field.label || field.name, optionLabels: null});
        } catch (e) {
            alert('加载关联实例失败: ' + (e.message || e));
        }
    }, [models, navigate]);

    const handleExport = useCallback(async (mode, format = 'excel') => {
        if (!selectedModel) return;
        setExporting(true);
        setShowExportModal(false);
        try {
            const fields = mode === 'all' ? visibleFields : activeDisplayFields;
            const result = await api.exportModelInstances({
                model_definition_id: selectedModel.id,
                keyword: searchKeyword,
                filters: enumFilterParams,
                pasteFilters: parsedPasteFilters,
            });
            const items = result.items || [];
            if (items.length === 0) {
                alert('没有可导出的数据');
                return;
            }
            // 首列固定导出「实例ID」：多文件导入时它是跨模型关联的锚点，重复导入也会更新同一行
            const cellOf = (item, f) => {
                const raw = getInstanceFieldValue(item, f);
                if (f.type === 'json' || f.type === 'struct' || f.type === 'array') {
                    return raw === undefined || raw === null ? '' : JSON.stringify(raw, null, 2);
                }
                if (Array.isArray(raw)) {
                    if (raw.length === 0) return '';
                    const mapped = raw.map(v => {
                        if (v && typeof v === 'object' && (v.label !== undefined || v.value !== undefined)) {
                            return v.label || v.value || '';
                        }
                        return v;
                    });
                    return mapped.join('、');
                }
                if (raw !== undefined && raw !== null && raw !== '') {
                    if (typeof raw === 'object' && (raw.label !== undefined || raw.value !== undefined)) {
                        return raw.label || raw.value || '';
                    }
                    if (f.type === 'datetime') {
                        return formatDateTime(raw);
                    }
                    if (f.type === 'date') {
                        const str = String(raw);
                        const dateMatch = str.match(/^(\d{4}-\d{2}-\d{2})/);
                        return dateMatch ? dateMatch[1] : str;
                    }
                }
                return raw === undefined || raw === null ? '' : String(raw);
            };
            const headers = ['实例ID', ...fields.map(f => f.label || f.name)];
            const rows = items.map(item => [item.id, ...fields.map(f => cellOf(item, f))]);
            const baseName = `${selectedModel.name}_${mode === 'all' ? '全部字段' : '当前展示字段'}`;

            if (format === 'csv') {
                // CSV 是纯文本格式，不受 Excel 单元格 32767 字符限制，超长内容原样保留
                const csvEscape = (v) => {
                    const s = v === undefined || v === null ? '' : String(v);
                    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
                };
                const csv = [headers, ...rows].map(r => r.map(csvEscape).join(',')).join('\r\n');
                const blob = new Blob(['\uFEFF' + csv], {type: 'text/csv;charset=utf-8'});
                const url = URL.createObjectURL(blob);
                const a = document.createElement('a');
                a.href = url;
                a.download = `${baseName}.csv`;
                a.click();
                URL.revokeObjectURL(url);
                return;
            }

            // Excel 单元格上限 32767 字符，超长会让 xlsx 写文件直接抛错导致整个导出失败；
            // 按策略处理：拆分续列（数据完整，多出「列名(续N)」列，重新导入时续列会被忽略）或截断（列结构干净）
            let truncatedCells = 0;
            let splitCells = 0;
            let wsData;
            if (exportOverflow === 'split') {
                const splitCell = (v) => {
                    const s = v === undefined || v === null ? '' : String(v);
                    if (s.length <= EXCEL_CELL_MAX) return [s];
                    splitCells++;
                    const out = [];
                    for (let i = 0; i < s.length; i += EXCEL_CELL_MAX) out.push(s.slice(i, i + EXCEL_CELL_MAX));
                    return out;
                };
                const matrix = rows.map(r => r.map(splitCell));
                // 每列需要多少个分段（含主列），只给确实超长过的列追加续列
                const partsOfCol = headers.map((_, ci) => matrix.reduce((m, r) => Math.max(m, r[ci].length), 1));
                const wsHeaders = [];
                headers.forEach((h, ci) => {
                    wsHeaders.push(h);
                    for (let k = 1; k < partsOfCol[ci]; k++) wsHeaders.push(`${h}(续${k + 1})`);
                });
                wsData = [wsHeaders, ...matrix.map(r => {
                    const out = [];
                    r.forEach((chunks, ci) => {
                        out.push(...chunks);
                        for (let k = chunks.length; k < partsOfCol[ci]; k++) out.push('');
                    });
                    return out;
                })];
            } else {
                const cellText = (v) => {
                    const s = v === undefined || v === null ? '' : String(v);
                    if (s.length <= EXCEL_CELL_MAX) return s;
                    truncatedCells++;
                    return s.slice(0, EXCEL_CELL_MAX - TRUNCATE_SUFFIX.length) + TRUNCATE_SUFFIX;
                };
                wsData = [headers, ...rows.map(r => r.map(cellText))];
            }
            const wb = XLSX.utils.book_new();
            const ws = XLSX.utils.aoa_to_sheet(wsData);
            ws['!cols'] = wsData[0].map((_, ci) => {
                const maxLen = wsData.reduce((m, row) => {
                    const v = row[ci];
                    const s = v == null ? '' : String(v);
                    return Math.max(m, s.length);
                }, 0);
                return {wch: Math.min(Math.max(maxLen + 2, 10), 60)};
            });
            XLSX.utils.book_append_sheet(wb, ws, '模型数据');
            XLSX.writeFile(wb, `${baseName}.xlsx`);
            if (truncatedCells > 0) {
                alert(`导出完成，但有 ${truncatedCells} 个单元格超过 Excel 上限（${EXCEL_CELL_MAX} 字符），内容已截断；可改用「拆分续列」策略或导出 CSV 保留完整内容`);
            } else if (splitCells > 0) {
                alert(`导出完成，${splitCells} 个单元格超过 Excel 上限（${EXCEL_CELL_MAX} 字符），已拆分到「列名(续N)」列；这些续列在重新导入时会被忽略，完整数据请用 CSV 导出`);
            }
        } catch (err) {
            alert('导出失败：' + (err.message || '未知错误'));
        } finally {
            setExporting(false);
        }
    }, [selectedModel, visibleFields, activeDisplayFields, searchKeyword, relationOptionsMap, parsedPasteFilters, enumFilterParams, exportOverflow]);

    const handleExportTemplate = useCallback(() => {
        if (!selectedModel) return;
        // 首列「实例ID」：留空表示新建；填写导出文件里的实例 ID 可让跨模型关联在导入后依然对得上
        const headerRow = [
            {v: '实例ID', s: {font: {color: {rgb: 'FF9800'}, bold: true}}},
            ...visibleFields.map(f => {
                let label = f.label || f.name;
                if (f.type === 'relation') {
                    const relType = String(f.relation?.relation_type || '').trim();
                    const multi = isMultiRelationField(f);
                    label += multi ? '(实例ID，多个用逗号分隔)' : '(实例ID)';
                }
                return {
                    v: (f.required || f.unique ? '*' : '') + label,
                    s: (f.required || f.unique) ? {font: {color: {rgb: 'FF0000'}, bold: true}} : {},
                };
            }),
        ];
        const wsData = [headerRow];
        const wb = XLSX.utils.book_new();
        const ws = XLSX.utils.aoa_to_sheet(wsData);
        ws['!cols'] = headerRow.map((_, i) => ({wch: i === 0 ? 38 : 20}));
        XLSX.utils.book_append_sheet(wb, ws, '模版');
        XLSX.writeFile(wb, `${selectedModel.name}_导入模版.xlsx`);
    }, [selectedModel, visibleFields]);

    // ===== 导出到模型：把当前模型（A）的数据按字段映射写入目标模型（B） =====
    // 系统字段（数据状态/创建人/创建时间/更新时间/维护人）不参与映射，由后端自动填充。
    const isExportToModelSystemField = useCallback((field) => (
        isSystemReadonlyField(field) || isStatusField(field) || field?.name === 'created_at'
    ), []);

    const exportToSourceFields = useMemo(
        () => visibleFields.filter(f => !isExportToModelSystemField(f) && f.name !== '__instance_id'),
        [visibleFields, isExportToModelSystemField],
    );

    const exportToTargetFields = useMemo(() => {
        const target = models.find(m => m.id === exportToTargetModelId);
        return buildModelFields(target).filter(f => !isExportToModelSystemField(f) && f.name !== '__instance_id');
    }, [models, exportToTargetModelId, buildModelFields, isExportToModelSystemField]);

    // 目标模型的唯一字段是后端按唯一字段 upsert 的依据：导出数据必须带上唯一字段的值，
    // 否则后端无法命中已有记录，重复导入会不断新建。这里派生出未映射的唯一字段用于提示与阻断。
    // 与后端 collectUniquePairs 对齐：自动生成的关联唯一字段不参与联合唯一键，需排除。
    const exportTargetUniqueFields = useMemo(
        () => exportToTargetFields.filter(f => f.unique && !(f.relation?.auto_generated)),
        [exportToTargetFields],
    );
    const exportMappedUniqueNames = useMemo(
        () => new Set(Object.values(exportToMapping).filter(Boolean)),
        [exportToMapping],
    );
    const exportUnmappedUniqueFields = useMemo(
        () => exportTargetUniqueFields.filter(f => !exportMappedUniqueNames.has(f.name)),
        [exportTargetUniqueFields, exportMappedUniqueNames],
    );

    // 导出范围：当前搜索关键字 + 高级查询筛选条件（可视化筛选/粘贴过滤器/列头筛选）+ 命中条数
    const exportToModelScope = useMemo(() => {
        const parts = [];
        if (searchKeyword.trim()) parts.push(`关键字「${searchKeyword.trim()}」`);
        const advancedCount = (parsedPasteFilters?.length || 0) + Object.keys(enumFilterParams).length;
        if (advancedCount > 0) parts.push(`高级查询 ${advancedCount} 个条件`);
        return {
            hasFilter: parts.length > 0,
            text: parts.length > 0 ? parts.join('、') : '当前模型的全部数据',
            total: totalCount,
        };
    }, [searchKeyword, parsedPasteFilters, enumFilterParams, totalCount]);

    // 切换目标模型时，按字段名自动预填同名映射，并清理目标模型中已不存在的字段
    useEffect(() => {
        setExportToMapping((prev) => {
            if (!exportToTargetModelId) return {};
            const targetNames = new Set(exportToTargetFields.map(f => f.name));
            const next = {};
            exportToSourceFields.forEach((source) => {
                const mapped = prev[source.name];
                if (mapped && targetNames.has(mapped)) {
                    next[source.name] = mapped;
                } else if (targetNames.has(source.name)) {
                    next[source.name] = source.name;
                }
            });
            return next;
        });
    }, [exportToTargetModelId, exportToSourceFields, exportToTargetFields]);

    const openExportToModel = useCallback(() => {
        setShowExportModal(false);
        setExportToTargetModelId('');
        setExportToMapping({});
        setExportToModelResult(null);
        setShowExportToModel(true);
    }, []);

    const closeExportToModel = useCallback(() => {
        if (exportingToModel) return;
        setShowExportToModel(false);
    }, [exportingToModel]);

    const handleExportToModel = useCallback(async () => {
        if (!selectedModel || !exportToTargetModelId) {
            alert('请先选择目标模型');
            return;
        }
        const mappings = Object.entries(exportToMapping).filter(([, target]) => target);
        if (mappings.length === 0) {
            alert('请至少配置一个字段映射');
            return;
        }
        // 后端按唯一字段决定"更新还是新建"：导出数据必须包含唯一字段的值。
        // 若唯一字段未映射，重复导入只会不断新建，必须先让用户补全映射。
        if (exportUnmappedUniqueFields.length > 0) {
            const names = exportUnmappedUniqueFields.map(f => f.label || f.name).join('、');
            alert(`目标模型存在未映射的唯一字段：${names}\n唯一字段用于判断"更新还是新建"，必须全部映射后才能导出，否则重复导入会产生重复数据。`);
            return;
        }
        setExportingToModel(true);
        try {
            // 导出「当前搜索/筛选结果」：与列表用完全相同的查询条件，所见即所导。
            // 关键字 -> searchKeyword；高级查询（可视化筛选/粘贴过滤器）-> parsedPasteFilters；列头筛选 -> enumFilterParams。
            // 三者原样透传，分页拉取全部命中结果（不受当前页/展示字段影响）。
            const result = await api.exportModelInstances({
                model_definition_id: selectedModel.id,
                keyword: searchKeyword,
                filters: enumFilterParams,
                pasteFilters: parsedPasteFilters,
            });
            const sourceItems = result.items || [];
            if (sourceItems.length === 0) {
                alert('没有可导出的数据');
                return;
            }
            // 命中数与实际取到的条数不一致时，差额必须写进结果区，
            // 否则用户只能看到「命中 70 条」而导出条数对不上，却查不到原因。
            const scopeMismatch = result.missing > 0
                ? `命中 ${result.total} 条，实际读取 ${result.fetched} 条，有 ${result.missing} 条未能读取（分页取数未取全）`
                : '';
            const targetByName = new Map(exportToTargetFields.map(f => [f.name, f]));
            const items = sourceItems.map((item) => {
                const data = {};
                mappings.forEach(([sourceName, targetName]) => {
                    const sourceField = exportToSourceFields.find(f => f.name === sourceName);
                    const targetField = targetByName.get(targetName);
                    if (!sourceField || !targetField) return;
                    let value = getInstanceFieldValue(item, sourceField);
                    if (value === undefined || value === null) {
                        data[targetName] = '';
                        return;
                    }
                    // 类型归一：目标为数值/布尔时按目标字段类型转换，避免写入脏数据
                    if (targetField.type === 'number' || targetField.type === 'float') {
                        data[targetName] = value === '' ? '' : Number(value);
                    } else if (targetField.type === 'boolean') {
                        data[targetName] = value === true || String(value).trim().toLowerCase() === 'true' || String(value) === '1';
                    } else if (targetField.type === 'json' || targetField.type === 'struct' || targetField.type === 'array') {
                        if (typeof value !== 'object') {
                            data[targetName] = parseStructuredValue(String(value), targetField.type);
                        } else {
                            data[targetName] = value;
                        }
                    } else if (targetField.type === 'relation') {
                        const relValue = Array.isArray(value)
                            ? value.map(v => (v && typeof v === 'object' ? (v.id || v.value || v.label || '') : v)).filter(Boolean)
                            : (value && typeof value === 'object' ? (value.id || value.value || value.label || '') : value);
                        data[targetName] = isMultiRelationField(targetField)
                            ? (Array.isArray(relValue) ? relValue : relValue ? [relValue] : [])
                            : (Array.isArray(relValue) ? (relValue[0] || '') : (relValue || ''));
                    } else if (targetField.type === 'date' || targetField.type === 'datetime') {
                        data[targetName] = String(value).slice(0, targetField.type === 'date' ? 10 : 19).replace('T', ' ');
                    } else {
                        data[targetName] = typeof value === 'object' ? JSON.stringify(value) : value;
                    }
                });
                return data;
            });

            // 后端把目标模型的全部唯一字段作为一个"联合唯一键"（AND 匹配）来判断更新还是新建。
            // 联合键里任一字段在数据中为空，后端就会跳过该字段、匹配条件不完整 → 命中不了已有记录 →
            // 每次导入都新建，造成重复。这里在导出前按联合键逐条校验完整性，问题数据直接阻断。
            if (exportTargetUniqueFields.length > 0) {
                const uniqueNames = exportTargetUniqueFields.map(f => f.name);
                const labelOf = (name) => {
                    const f = exportTargetUniqueFields.find(x => x.name === name);
                    return f ? (f.label || f.name) : name;
                };
                const isEmpty = (v) => (
                    v === undefined || v === null
                    || (typeof v === 'string' && v.trim() === '')
                    || (Array.isArray(v) && v.length === 0)
                );
                const badRows = [];
                items.forEach((data, idx) => {
                    const missing = uniqueNames.filter(name => isEmpty(data[name]));
                    if (missing.length > 0) {
                        badRows.push({index: idx + 1, labels: missing.map(labelOf)});
                    }
                });
                if (badRows.length > 0) {
                    const uniqueLabels = uniqueNames.map(labelOf).join(' + ');
                    const sample = badRows.slice(0, 5)
                        .map(r => `第 ${r.index} 条（缺 ${r.labels.join('、')}）`)
                        .join('；');
                    alert(`目标模型的联合唯一字段【${uniqueLabels}】在以下数据中不完整：\n${sample}${badRows.length > 5 ? `\n……另有 ${badRows.length - 5} 条` : ''}\n\n联合唯一字段必须每行都有值，后端才能判断"更新还是新建"，否则重复导入会产生重复数据。请补全对应的源字段值后重试。`);
                    return;
                }
            }

            const hasUnique = exportTargetUniqueFields.length > 0;
            const res = await api.batchImportInstances({
                model_definition_id: exportToTargetModelId,
                items,
                update_by_unique: hasUnique,
            });
            const targetName = models.find(m => m.id === exportToTargetModelId)?.name || '目标模型';
            if (res?.pending_approval) {
                setExportToModelResult({
                    kind: 'pending',
                    targetName,
                    submitted: items.length,
                    approvalCount: res.approval_count || items.length,
                    scopeMismatch,
                    warns: [],
                    errors: [],
                });
            } else {
                // 逐条原因：失败与关联警告都按行号列出；相同原因合并成一条并计数，
                // 避免 70 条同样的报错刷满结果区，用户仍能看到完整的行号列表。
                const groupRows = (list, fallbackMsg) => {
                    const map = new Map();
                    list.forEach((row) => {
                        const message = row.message || fallbackMsg;
                        const cur = map.get(message);
                        if (cur) cur.indexes.push(row.index);
                        else map.set(message, {message, indexes: [row.index]});
                    });
                    return [...map.values()].map(g => ({
                        message: g.message,
                        count: g.indexes.length,
                        indexesText: g.indexes.slice(0, 10).join('、') + (g.indexes.length > 10 ? '…' : ''),
                    }));
                };
                const errorRows = groupRows((res?.errors || []).map(e => ({index: e.index, message: e.message})), '未知错误');
                const warnRows = groupRows((res?.warnings || []).map(w => ({index: w.index, message: w.message})), '关联值未匹配');
                setExportToModelResult({
                    kind: 'done',
                    targetName,
                    total: res?.total ?? items.length,
                    successCount: res?.successCount || 0,
                    updateCount: res?.updateCount || 0,
                    failCount: res?.failCount || 0,
                    warnCount: res?.warnCount || warnRows.length,
                    scopeMismatch,
                    warns: warnRows,
                    errors: errorRows,
                });
            }
        } catch (err) {
            alert('导出到模型失败：' + (err.message || '未知错误'));
        } finally {
            setExportingToModel(false);
        }
    }, [selectedModel, exportToTargetModelId, exportToMapping, exportToSourceFields, exportToTargetFields, exportTargetUniqueFields, exportUnmappedUniqueFields, models, searchKeyword, enumFilterParams, parsedPasteFilters]);

    // 读取 Excel 的第一个工作表
    const readExcelSheet = useCallback((file) => new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onerror = () => reject(new Error(`读取文件失败：${file.name}`));
        reader.onload = (evt) => {
            try {
                const wb = XLSX.read(new Uint8Array(evt.target.result), {type: 'array', cellDates: false});
                const ws = wb.Sheets[wb.SheetNames[0]];
                if (!ws || !ws['!ref']) {
                    reject(new Error(`没有可解析的数据：${file.name}`));
                    return;
                }
                resolve(ws);
            } catch (err) {
                reject(new Error(`解析文件失败：${file.name}（${err.message || err}）`));
            }
        };
        reader.readAsArrayBuffer(file);
    }), []);

    // 表头列表（已去掉必填 * 与关联列的「(实例ID)」后缀），用于识别文件属于哪个模型
    const sheetHeaders = useCallback((ws) => {
        const rows = XLSX.utils.sheet_to_json(ws, {header: 1, defval: '', raw: false});
        return (rows[0] || []).map(cleanImportHeader);
    }, []);

    // 按字段定义解析工作表，得到导入预览数据
    const buildPreviewFromSheet = useCallback((ws, fields) => {
        const fieldMap = {[INSTANCE_ID_HEADER]: INSTANCE_ID_FIELD};
        fields.forEach(f => {
            if (f.label?.trim()) fieldMap[f.label.trim()] = f;
            if (f.name?.trim()) fieldMap[f.name.trim()] = f;
        });

        if (ws['!ref']) {
            const range = XLSX.utils.decode_range(ws['!ref']);
            const headerCells = [];
            const headerFields = [];
            for (let C = range.s.c; C <= range.e.c; ++C) {
                const hCell = ws[XLSX.utils.encode_cell({r: range.s.r, c: C})];
                const rawHeader = hCell ? String(hCell.v || '').trim() : '';
                const cleanHeader = cleanImportHeader(rawHeader);
                headerCells[C] = cleanHeader;
                headerFields[C] = fieldMap[cleanHeader] || fieldMap[rawHeader];
            }
            for (let R = range.s.r + 1; R <= range.e.r; ++R) {
                for (let C = range.s.c; C <= range.e.c; ++C) {
                    const cellAddr = XLSX.utils.encode_cell({r: R, c: C});
                    if (ws[cellAddr]) {
                        normalizeExcelCellDate(ws[cellAddr], headerCells[C], headerFields[C]?.type);
                    }
                }
            }
        }

        const rows = XLSX.utils.sheet_to_json(ws, {header: 1, defval: '', raw: false});
        const headers = (rows[0] || []).map(cleanImportHeader);
        const dataRows = rows.slice(1).filter(r => r.some(c => c !== ''));
        const parsed = dataRows.map((row, ri) => {
            const item = {};
            let hasError = false;
            const errors = [];
            headers.forEach((header, ci) => {
                const field = fieldMap[header];
                if (!field) return;
                let raw = row[ci] ?? '';
                if (field.name === '__instance_id') {
                    // 实例 ID 只作为导入锚点，不做校验
                    const idVal = raw === undefined || raw === null ? '' : String(raw).trim();
                    if (idVal) item.__instance_id = idVal;
                    return;
                }
                const isDateTimeType = field.type === 'datetime';
                const isDateType = field.type === 'date' || /(?:日期|时间|date|time)/i.test(header);
                if (field.type === 'date' || field.type === 'datetime' || isDateType) {
                    raw = normalizeExcelDateValue(raw, isDateTimeType);
                } else if (field.type === 'string' || field.type === 'text') {
                    raw = raw === undefined || raw === null ? '' : String(raw);
                }
                if (field.required && (raw === '' || raw === null || raw === undefined)) {
                    hasError = true;
                    errors.push(`${field.label || field.name}为必填`);
                    return;
                }
                if (field.unique && raw !== '') {
                    item[field.name] = raw;
                } else if (field.type === 'boolean') {
                    const b = String(raw).trim().toLowerCase();
                    item[field.name] = raw === true || b === 'true' || b === '1' || b === '是' || b === '有效' || b === 'yes' || b === 'y';
                } else if (field.type === 'number' || field.type === 'float') {
                    item[field.name] = raw === '' ? '' : Number(raw);
                } else if (field.type === 'json' || field.type === 'struct' || field.type === 'array') {
                    item[field.name] = parseStructuredValue(raw, field.type);
                } else if (field.type === 'ip') {
                    const ipVer = (field.ip_version || 'ipv4').toLowerCase();
                    const valStr = raw === undefined || raw === null ? '' : String(raw).trim();
                    if (ipVer === 'ipv4' && valStr && !IPV4_REGEX.test(valStr)) {
                        hasError = true;
                        errors.push(`${field.label || field.name}格式不正确，必须为合法的 IPv4 地址`);
                    }
                    item[field.name] = valStr;
                } else if (field.type === 'relation') {
                    const relVal = raw === undefined || raw === null ? '' : String(raw).trim();
                    if (relVal === '') {
                        item[field.name] = isMultiRelationField(field) ? [] : '';
                    } else if (isMultiRelationField(field)) {
                        item[field.name] = relVal.split(/[,，、]/).map(s => s.trim()).filter(Boolean);
                    } else {
                        item[field.name] = relVal;
                    }
                } else {
                    item[field.name] = raw;
                }
            });
            return {data: item, hasError, errors, rowIndex: ri + 2};
        });
        return {
            headers,
            rows: dataRows,
            fieldMap,
            parsed,
            total: parsed.length,
            errorCount: parsed.filter(p => p.hasError).length,
        };
    }, []);

    // 识别文件属于哪个模型：先看导出文件名的模型名前缀，再按表头与模型字段的吻合度打分
    const detectModelForFile = useCallback((fileName, headers) => {
        const base = String(fileName || '').replace(/\.(xlsx|xls)$/i, '');
        const stem = base.replace(EXPORT_NAME_SUFFIX_RE, '');
        const byName = models.find(m => m.name && (base === m.name || stem === m.name || base.startsWith(`${m.name}_`)));
        if (byName) return byName.id;

        const labels = (headers || []).filter(h => h && h !== INSTANCE_ID_HEADER);
        if (labels.length === 0) return '';
        let bestId = '';
        let bestScore = 0;
        models.forEach(m => {
            const set = new Set(buildModelFields(m).map(f => String(f.label || f.name || '').trim()));
            const hit = labels.filter(h => set.has(h)).length;
            const score = hit / labels.length;
            if (score > bestScore) {
                bestScore = score;
                bestId = m.id;
            }
        });
        return bestScore >= 0.6 ? bestId : '';
    }, [models, buildModelFields]);

    const processImportFile = useCallback(async (file) => {
        if (!file) return;
        setImportFile(file);
        setImportErrors([]);
        setImportWarnings([]);
        setImportPreview(null);
        importPreviewRef.current = null;
        try {
            const ws = await readExcelSheet(file);
            const previewData = buildPreviewFromSheet(ws, visibleFields);
            setImportPreview(previewData);
            importPreviewRef.current = previewData;
        } catch (err) {
            setImportFile(null);
            alert(err.message || '解析失败');
        }
    }, [readExcelSheet, buildPreviewFromSheet, visibleFields]);

    const handleImportFile = useCallback((e) => {
        const file = e.target.files?.[0];
        if (file) {
            processImportFile(file);
        }
        e.target.value = '';
    }, [processImportFile]);

    // 多文件模式：一次选择/拖入多个导出文件，逐个解析并识别所属模型
    const addMultiImportFiles = useCallback(async (fileList) => {
        const files = Array.from(fileList || []).filter(f => /\.(xlsx|xls)$/i.test(f.name || ''));
        if (files.length === 0) return;
        const entries = [];
        for (const file of files) {
            const entry = {
                key: `${file.name}|${file.size}|${Date.now()}|${entries.length}`,
                file,
                modelId: '',
                preview: null,
                status: '解析中',
                error: '',
            };
            try {
                const ws = await readExcelSheet(file);
                const headers = sheetHeaders(ws);
                const modelId = detectModelForFile(file.name, headers);
                if (!modelId) {
                    entry.status = '未识别';
                    entry.error = '未能按文件名或表头识别出模型，请手动选择';
                } else {
                    const model = models.find(m => m.id === modelId);
                    entry.modelId = modelId;
                    entry.preview = buildPreviewFromSheet(ws, buildModelFields(model));
                    entry.status = entry.preview.total === 0 ? '空文件' : `待导入 ${entry.preview.total} 行`;
                }
            } catch (err) {
                entry.status = '解析失败';
                entry.error = err.message || String(err);
            }
            entries.push(entry);
        }
        setMultiFiles(prev => [...prev, ...entries]);
    }, [readExcelSheet, sheetHeaders, detectModelForFile, buildPreviewFromSheet, buildModelFields, models]);

    const handleImportMultiFiles = useCallback((e) => {
        const files = e.target.files;
        if (files?.length) {
            addMultiImportFiles(files);
        }
        e.target.value = '';
    }, [addMultiImportFiles]);

    // 手工改归属模型：按新模型的字段重新解析该文件
    const changeMultiFileModel = useCallback(async (key, modelId) => {
        const target = multiFiles.find(f => f.key === key);
        if (!target || !modelId) return;
        const model = models.find(m => m.id === modelId);
        try {
            const ws = await readExcelSheet(target.file);
            const preview = buildPreviewFromSheet(ws, buildModelFields(model));
            setMultiFiles(prev => prev.map(f => f.key === key ? {
                ...f,
                modelId,
                preview,
                status: preview.total === 0 ? '空文件' : `待导入 ${preview.total} 行`,
                error: '',
            } : f));
        } catch (err) {
            setMultiFiles(prev => prev.map(f => f.key === key ? {...f, modelId, preview: null, status: '解析失败', error: err.message || String(err)} : f));
        }
    }, [multiFiles, models, readExcelSheet, buildPreviewFromSheet, buildModelFields]);

    const removeMultiFile = useCallback((key) => {
        setMultiFiles(prev => prev.filter(f => f.key !== key));
    }, []);

    const resetImportState = useCallback(() => {
        setShowImportModal(false);
        setImportPreview(null);
        importPreviewRef.current = null;
        setImportFile(null);
        setImportErrors([]);
        setImportWarnings([]);
        setMultiFiles([]);
        setImportDragging(false);
    }, []);

    // 多文件（多模型）导入：一次请求提交全部文件的数据，后端按关联依赖排序并统一回填跨模型关联
    const runMultiImport = useCallback(async () => {
        const usable = multiFiles.filter(f => f.modelId && f.preview && f.preview.total > 0);
        if (usable.length === 0) {
            alert('没有可导入的数据：请先选择 Excel 文件，并确认每个文件都能识别到模型');
            return;
        }
        const skipped = multiFiles.filter(f => !(f.modelId && f.preview && f.preview.total > 0));
        if (skipped.length > 0 && !window.confirm(`有 ${skipped.length} 个文件无法导入（${skipped.map(f => f.file.name).join('、')}），是否只导入其余文件？`)) {
            return;
        }

        const groups = usable.map(f => ({
            model_definition_id: f.modelId,
            items: f.preview.parsed.filter(p => !p.hasError).map(p => p.data),
        })).filter(g => g.items.length > 0);
        const totalCount = groups.reduce((n, g) => n + g.items.length, 0);
        if (totalCount === 0) {
            alert('选中文件的数据都缺少必填字段，没有可导入的内容');
            return;
        }
        const updateByUnique = groups.some(g => {
            const model = models.find(m => m.id === g.model_definition_id);
            return buildModelFields(model).some(f => f.unique);
        });

        const nameOf = (f) => f.file.name;
        setShowImportModal(false);
        setImportErrors([]);
        setImportWarnings([]);
        setGlobalImportProgress({done: 0, total: totalCount, updateCount: 0, finished: false});

        try {
            const result = await api.batchImportInstancesMulti({groups, update_by_unique: updateByUnique});
            setGlobalImportProgress({
                done: totalCount,
                total: totalCount,
                updateCount: result.updateCount || 0,
                finished: true,
            });
            await loadInstances(selectedModel.id, searchKeyword, currentPage, pageSize, parsedPasteFilters);

            if (result.pending_approval && (result.successCount || 0) === 0 && (result.failCount || 0) === 0) {
                resetImportState();
                alert(result.message || '数据已提交审批，等待审批人处理');
                return;
            }

            // 失败与关联警告都要落到「哪个文件的第几行」：按发送顺序回查 Excel 行号
            const rowNoOf = (groupIndex, idx) => {
                const f = usable[Number(groupIndex)];
                if (!f) return String(idx ?? '?');
                const sent = f.preview.parsed.filter(p => !p.hasError);
                const row = sent[Number(idx) - 1];
                return row ? String(row.rowIndex) : String(idx ?? '?');
            };
            const fileLabel = (issue) => {
                const f = usable[Number(issue?.group_index)];
                return f ? `【${nameOf(f)}${f.preview?.modelLabel ? ` → ${f.preview.modelLabel}` : ''}】` : '【未知文件】';
            };

            const failCount = result.failCount || 0;
            const errors = Array.isArray(result.errors) ? result.errors : [];
            const warnings = Array.isArray(result.warnings) ? result.warnings : [];

            const lines = [];
            if (failCount > 0) {
                const groups2 = new Map();
                errors.forEach(err => {
                    const msg = String(err?.message || '未知错误');
                    const rowNo = rowNoOf(err?.group_index, err?.index);
                    const key = `${fileLabel(err)}${msg}`;
                    let g = groups2.get(key);
                    if (!g) g = {rows: [], count: 0, prefix: fileLabel(err), msg};
                    g.count++;
                    if (g.rows.length < 8 && !g.rows.includes(rowNo)) g.rows.push(rowNo);
                    groups2.set(key, g);
                });
                lines.push(`导入完成，成功 ${result.successCount || 0} 条${result.updateCount > 0 ? `（其中 ${result.updateCount} 条更新）` : ''}，失败 ${failCount} 条${warnings.length > 0 ? `，关联警告 ${warnings.length} 条` : ''}。失败原因：`);
                let shown = 0;
                for (const g of groups2.values()) {
                    lines.push(`${g.prefix}第 ${g.rows.join('、')} 行${g.count > g.rows.length ? `（共 ${g.count} 行）` : ''}：${g.msg}`);
                    shown++;
                    if (shown >= 100 && groups2.size > shown) {
                        lines.push(`……其余 ${groups2.size - shown} 类错误请查看服务端日志`);
                        break;
                    }
                }
            } else {
                lines.push(`导入完成，成功 ${result.successCount || 0} 条${result.updateCount > 0 ? `（其中 ${result.updateCount} 条更新）` : ''}${warnings.length > 0 ? `，关联警告 ${warnings.length} 条` : ''}`);
            }
            setImportErrors(failCount > 0 ? lines : []);
            const warnLines = warnings.map(w => `${fileLabel(w)}第 ${rowNoOf(w?.group_index, w?.index)} 行：${String(w?.message || '')}`);
            setImportWarnings(warnLines);

            if (failCount > 0) {
                // 保留文件与解析结果，方便对照原因修正后重新导入
                setShowImportModal(true);
            } else if (warnLines.length > 0) {
                // 数据全部导入成功：关闭导入弹窗，单独一次性提示留空的关联，避免再点「确认导入」重复导入
                resetImportState();
                setRelationWarnModal(warnLines);
            } else {
                resetImportState();
                alert(`导入完成，共 ${result.successCount} 条${result.updateCount > 0 ? `（其中 ${result.updateCount} 条更新）` : ''}`);
            }
        } catch (err) {
            alert('导入失败：' + (err.message || '未知错误'));
        } finally {
            setGlobalImportProgress(null);
        }
    }, [multiFiles, models, buildModelFields, selectedModel, loadInstances, searchKeyword, currentPage, pageSize, parsedPasteFilters, resetImportState]);

    // 多文件模式下按钮上显示的可导入条数
    const multiImportCount = useMemo(() => multiFiles.reduce((sum, f) => {
        if (!f.modelId || !f.preview) return sum;
        return sum + f.preview.parsed.filter(p => !p.hasError).length;
    }, 0), [multiFiles]);

    const handleConfirmImport = useCallback(async () => {
        if (importMode === 'multi') {
            await runMultiImport();
            return;
        }
        const preview = importPreviewRef.current;
        if (!selectedModel || !preview) return;

        const totalCount = preview.total - preview.errorCount;
        const hasUnique = visibleFields.some(f => f.unique);

        setShowImportModal(false);
        setImportErrors([]);
        setImportWarnings([]);
        setGlobalImportProgress({done: 0, total: totalCount, updateCount: 0, finished: false});

        const sentRows = preview.parsed.filter(item => !item.hasError);
        const items = sentRows.map(item => item.data);

        try {
            const result = await api.batchImportInstances({
                model_definition_id: selectedModel.id,
                items,
                update_by_unique: hasUnique,
            });
            setGlobalImportProgress({
                done: totalCount,
                total: totalCount,
                updateCount: result.updateCount || 0,
                finished: true
            });
            await loadInstances(selectedModel.id, searchKeyword, currentPage, pageSize, parsedPasteFilters);

            if (result.pending_approval) {
                setImportFile(null);
                setImportPreview(null);
                importPreviewRef.current = null;
                alert(result.message || '数据已提交审批，等待审批人处理');
                return;
            }

            const failCount = result.failCount || 0;
            const errors = Array.isArray(result.errors) ? result.errors : [];
            const warnings = Array.isArray(result.warnings) ? result.warnings : [];
            // 后端返回的 index 是发送序号：映射回 Excel 里的真实行号
            const rowNoOf = (idx) => {
                const sentRow = sentRows[Number(idx) - 1];
                return sentRow ? String(sentRow.rowIndex) : String(idx ?? '?');
            };

            const warnLines = warnings.map(w => `第 ${rowNoOf(w?.index)} 行：${String(w?.message || '')}`);
            setImportWarnings(warnLines);

            if (failCount > 0) {
                // 将后端返回的失败原因按消息归类，并映射回 Excel 行号展示
                const groups = new Map();
                errors.forEach(err => {
                    const msg = String(err?.message || '未知错误');
                    const rowNo = rowNoOf(err?.index);
                    let g = groups.get(msg);
                    if (!g) {
                        g = {rows: [], count: 0};
                        groups.set(msg, g);
                    }
                    g.count++;
                    if (g.rows.length < 8 && !g.rows.includes(rowNo)) g.rows.push(rowNo);
                });
                const lines = [`导入完成，成功 ${result.successCount || 0} 条${result.updateCount > 0 ? `（其中 ${result.updateCount} 条更新）` : ''}，失败 ${failCount} 条${warnings.length > 0 ? `，关联警告 ${warnings.length} 条` : ''}。失败原因：`];
                let shown = 0;
                for (const [msg, g] of groups) {
                    lines.push(`第 ${g.rows.join('、')} 行${g.count > g.rows.length ? `（共 ${g.count} 行）` : ''}：${msg}`);
                    shown++;
                    if (shown >= 100 && groups.size > shown) {
                        lines.push(`……其余 ${groups.size - shown} 类错误请查看服务端日志`);
                        break;
                    }
                }
                // 保留文件与预览数据并重新打开弹窗，方便用户对照原因修正后重新导入
                setImportErrors(lines);
                setShowImportModal(true);
            } else if (warnLines.length > 0) {
                // 数据已全部导入成功：关闭导入弹窗，单独一次性提示留空的关联，避免再点「确认导入」重复导入
                setShowImportModal(false);
                setImportFile(null);
                setImportPreview(null);
                importPreviewRef.current = null;
                setRelationWarnModal(warnLines);
            } else {
                setImportFile(null);
                setImportPreview(null);
                importPreviewRef.current = null;
                alert(`导入完成，共 ${result.successCount} 条${result.updateCount > 0 ? `（其中 ${result.updateCount} 条更新）` : ''}`);
            }
        } catch (err) {
            setImportFile(null);
            setImportPreview(null);
            importPreviewRef.current = null;
            alert('导入失败：' + (err.message || '未知错误'));
        } finally {
            setGlobalImportProgress(null);
        }
    }, [importMode, runMultiImport, selectedModel, visibleFields, loadInstances, searchKeyword, currentPage, pageSize, parsedPasteFilters]);

    if (!user) return null;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="模型数据"
                    subtitle="模型实例数据管理"
                    brandIcon="bi bi-card-list"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content wrap-flat workflow-list-page task-page model-instance-page">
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
                title="模型数据"
                subtitle="模型实例数据管理"
                brandIcon="bi bi-card-list"
                message="您没有查看模型数据的权限，请联系管理员"
                returnPath="/chat"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
        );
    }

    return (
        <>
            <div className={`app-shell app-shell-page ${isListFullscreen ? 'model-instance-fullscreen' : ''}`}>
                <AppSidebar
                    title="模型数据"
                    subtitle="模型实例数据管理"
                    brandIcon="bi bi-card-list"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />

                <div className="app-content wrap-flat workflow-list-page task-page model-instance-page">
                    <div className="model-split-layout">
                        <div className="model-nav-panel">
                            <div className="model-nav-header">
                                <h3>模型列表</h3>
                                <span className="model-count">{filteredModels.length}</span>
                            </div>
                            <div className="model-nav-list" ref={navListRef}>
                                {filteredModels.length === 0 ? (
                                    <div
                                        className="model-nav-empty">{modelSearchQuery ? '未匹配到模型' : '暂无模型'}</div>
                                ) : (
                                    (() => {
                                        const l1Groups = {};
                                        filteredModels.forEach((m) => {
                                            const l1 = m.category_l1?.trim() || '未分类';
                                            if (!l1Groups[l1]) l1Groups[l1] = [];
                                            l1Groups[l1].push(m);
                                        });
                                        const sortedL1Entries = Object.entries(l1Groups).sort(([a], [b]) => {
                                            const idxA = customCategoryOrder.indexOf(a);
                                            const idxB = customCategoryOrder.indexOf(b);
                                            if (idxA !== -1 && idxB !== -1) return idxA - idxB;
                                            if (idxA !== -1) return -1;
                                            if (idxB !== -1) return 1;
                                            return a.localeCompare(b, 'zh-CN');
                                        });
                                        return sortedL1Entries.map(([l1, l1Items]) => {
                                            const subGroups = {};
                                            const directItems = [];
                                            l1Items.forEach((m) => {
                                                const l2 = m.category?.trim();
                                                if (!l2) {
                                                    directItems.push(m);
                                                    return;
                                                }
                                                if (!subGroups[l2]) subGroups[l2] = [];
                                                subGroups[l2].push(m);
                                            });
                                            const l1Key = 'l1|' + l1;
                                            return (
                                                <div key={l1Key} className="model-nav-group">
                                                    <div className="model-nav-group-title"
                                                         onClick={() => setCollapsedGroups(prev => ({
                                                             ...prev,
                                                             [l1Key]: !prev[l1Key]
                                                         }))} style={{cursor: 'pointer'}}>
                                                        <span
                                                            className="tree-expand-icon">{collapsedGroups[l1Key] ? '▶' : '▼'}</span>
                                                        {l1}
                                                    </div>
                                                    {!collapsedGroups[l1Key] && (
                                                        <>
                                                            {directItems.map((model) => (
                                                                <div
                                                                    key={model.id}
                                                                    className={`model-nav-item${selectedModelId === model.id ? ' active' : ''}`}
                                                                    style={{paddingLeft: 40}}
                                                                    onClick={() => {
                                                                        saveNavScroll();
                                                                        setSelectedModelId(model.id);
                                                                        setKeyword('');
                                                                        setSearchKeyword('');
                                                                        setCurrentPage(1);
                                                                        setShowDisplayFieldPanel(false);
                                                                        setSearchParams({});
                                                                    }}
                                                                >
                                                                    <div className="model-nav-item-name" style={{display:'flex',alignItems:'center',gap:6,minWidth:0}}>
                                                                        <span style={{overflow:'hidden',textOverflow:'ellipsis',whiteSpace:'nowrap'}}>{model.name}</span>
                                                                        {Array.isArray(model.inherited_from) && model.inherited_from.length > 0 && (
                                                                            <span title={`继承自：${model.inherited_from.map(p=>p.sourceName||p.sourceModelId||p.sourceDefId).join('、')}`} style={{flex:'0 0 auto',fontSize:8,padding:'0 2px',borderRadius:2,border:'1px solid #ef4444',color:'#ef4444',lineHeight:'11px',fontWeight:400}}>继承</span>
                                                                        )}
                                                                    </div>
                                                                </div>
                                                            ))}
                                                            {Object.entries(subGroups).map(([l2, items]) => {
                                                                const l3Groups = {};
                                                                const l2DirectItems = [];
                                                                items.forEach((m) => {
                                                                    const l3 = m.category_l3?.trim();
                                                                    if (!l3) {
                                                                        l2DirectItems.push(m);
                                                                        return;
                                                                    }
                                                                    if (!l3Groups[l3]) l3Groups[l3] = [];
                                                                    l3Groups[l3].push(m);
                                                                });
                                                                const l2Key = l1Key + '|' + l2;
                                                                return (
                                                                    <div key={l2Key}>
                                                                        <div className="model-nav-group-title"
                                                                             onClick={() => setCollapsedGroups(prev => ({
                                                                                 ...prev,
                                                                                 [l2Key]: !prev[l2Key]
                                                                             }))} style={{
                                                                            cursor: 'pointer',
                                                                            fontSize: 12,
                                                                            color: 'var(--text-3)',
                                                                            padding: '3px 12px 3px 40px',
                                                                            background: 'transparent',
                                                                            textTransform: 'none',
                                                                            fontWeight: 500
                                                                        }}>
                                                                            <span className="tree-expand-icon" style={{
                                                                                marginRight: 4,
                                                                                fontSize: 10
                                                                            }}>{collapsedGroups[l2Key] ? '▶' : '▼'}</span>
                                                                            {l2}
                                                                        </div>
                                                                        {!collapsedGroups[l2Key] && (
                                                                            <>
                                                                                {l2DirectItems.map((model) => (
                                                                                    <div
                                                                                        key={model.id}
                                                                                        className={`model-nav-item${selectedModelId === model.id ? ' active' : ''}`}
                                                                                        style={{paddingLeft: 58}}
                                                                                        onClick={() => {
                                                                                            saveNavScroll();
                                                                                            setSelectedModelId(model.id);
                                                                                            setKeyword('');
                                                                                            setSearchKeyword('');
                                                                                            setCurrentPage(1);
                                                                                            setShowDisplayFieldPanel(false);
                                                                                            setSearchParams({});
                                                                                        }}
                                                                                    >
                                                                                        <div className="model-nav-item-name" style={{display:'flex',alignItems:'center',gap:6,minWidth:0}}>
                                                                            <span style={{overflow:'hidden',textOverflow:'ellipsis',whiteSpace:'nowrap'}}>{model.name}</span>
                                                                            {Array.isArray(model.inherited_from) && model.inherited_from.length > 0 && (
                                                                                <span title={`继承自：${model.inherited_from.map(p=>p.sourceName||p.sourceModelId||p.sourceDefId).join('、')}`} style={{flex:'0 0 auto',fontSize:8,padding:'0 2px',borderRadius:2,border:'1px solid #ef4444',color:'#ef4444',lineHeight:'11px',fontWeight:400}}>继承</span>
                                                                            )}
                                                                        </div>
                                                                                    </div>
                                                                                ))}
                                                                                {Object.entries(l3Groups).map(([l3, l3Items]) => {
                                                                                    const l3Key = l2Key + '|' + l3;
                                                                                    return (
                                                                                        <div key={l3Key}>
                                                                                            <div
                                                                                                className="model-nav-group-title"
                                                                                                onClick={() => setCollapsedGroups(prev => ({
                                                                                                    ...prev,
                                                                                                    [l3Key]: !prev[l3Key]
                                                                                                }))} style={{
                                                                                                cursor: 'pointer',
                                                                                                fontSize: 12,
                                                                                                color: 'var(--text-3)',
                                                                                                padding: '3px 12px 3px 58px',
                                                                                                background: 'transparent',
                                                                                                textTransform: 'none',
                                                                                                fontWeight: 500
                                                                                            }}>
                                                                                                <span
                                                                                                    className="tree-expand-icon"
                                                                                                    style={{
                                                                                                        marginRight: 4,
                                                                                                        fontSize: 10
                                                                                                    }}>{collapsedGroups[l3Key] ? '▶' : '▼'}</span>
                                                                                                {l3}
                                                                                            </div>
                                                                                            {!collapsedGroups[l3Key] && l3Items.map((model) => (
                                                                                                <div
                                                                                                    key={model.id}
                                                                                                    className={`model-nav-item${selectedModelId === model.id ? ' active' : ''}`}
                                                                                                    style={{paddingLeft: 94}}
                                                                                                    onClick={() => {
                                                                                                        saveNavScroll();
                                                                                                        setSelectedModelId(model.id);
                                                                                                        setKeyword('');
                                                                                                        setSearchKeyword('');
                                                                                                        setCurrentPage(1);
                                                                                                        setShowDisplayFieldPanel(false);
                                                                                                        setSearchParams({});
                                                                                                    }}
                                                                                                >
                                                                                                    <div className="model-nav-item-name" style={{display:'flex',alignItems:'center',gap:6,minWidth:0}}>
                                                                                                        <span style={{overflow:'hidden',textOverflow:'ellipsis',whiteSpace:'nowrap'}}>{model.name}</span>
                                                                                                        {Array.isArray(model.inherited_from) && model.inherited_from.length > 0 && (
                                                                                                            <span title={`继承自：${model.inherited_from.map(p=>p.sourceName||p.sourceModelId||p.sourceDefId).join('、')}`} style={{flex:'0 0 auto',fontSize:8,padding:'0 2px',borderRadius:2,border:'1px solid #ef4444',color:'#ef4444',lineHeight:'11px',fontWeight:400}}>继承</span>
                                                                                                        )}
                                                                                                    </div>
                                                                                                </div>
                                                                                            ))}
                                                                                        </div>
                                                                                    );
                                                                                })}
                                                                            </>
                                                                        )}
                                                                    </div>
                                                                );
                                                            })}
                                                        </>
                                                    )}
                                                </div>
                                            );
                                        });
                                    })()
                                )}
                            </div>
                            <div className="model-nav-search">
                                <input
                                    type="text"
                                    placeholder="搜索模型..."
                                    value={modelSearchQuery}
                                    onChange={(e) => {
                                        setModelSearchQuery(e.target.value);
                                        setSelectedModelId('');
                                    }}
                                />
                            </div>
                        </div>
                        <div className="model-content-wrapper">
                            <div className="model-instance-table-toolbar">
                                <div className="model-instance-table-title-block">
                                    <strong style={{display:'inline-flex',alignItems:'center',gap:6}}>
                                        <span>{selectedModel?.name || '模型实例数据'}</span>
                                        {selectedModel?.is_hidden && (
                                            <span className="badge" style={{fontSize: '9px', padding: '0 4px', borderRadius: 3, display: 'inline-flex', alignItems: 'center', color: 'var(--red)', border: '1px solid var(--red)', background: 'transparent', marginLeft: 2, verticalAlign: 'middle', lineHeight: '14px'}}>隐藏模型</span>
                                        )}
                                    </strong>
                                    <span>
                                        {selectedModel
                                            ? `模型 ID：${selectedModel.model_id || selectedModel.id} · 实例数：${totalCount}`
                                            : '请先选择模型'}
                                    </span>
                                </div>

                                <div className="model-instance-toolbar-actions">
                                    <button
                                        className="btn btn-sm"
                                        type="button"
                                        onClick={openCreateModal}
                                        disabled={!selectedModel}
                                    >
                                        <i className="bi bi-plus-circle"></i>
                                        新建实例
                                    </button>
                                     <div className="model-instance-display-fields" ref={exportWrapRef}>
                                         <button
                                             className="btn btn-sm"
                                             type="button"
                                             onClick={() => {
                                                 setShowExportModal(prev => !prev);
                                                 setShowDisplayFieldPanel(false);
                                             }}
                                             disabled={!selectedModel || (!perms.export && !perms.exportTemplate)}
                                         >
                                             <i className="bi bi-download"></i>
                                             导出
                                         </button>
                                        {showExportModal && (
                                            <div className="model-instance-display-fields-panel" style={{
                                                position: 'absolute',
                                                right: 0,
                                                top: '100%',
                                                width: 300,
                                                minWidth: 270,
                                                zIndex: 50,
                                                padding: 0
                                            }}>
                                                <div className="model-instance-export-tabs">
                                                    <button
                                                        type="button"
                                                        className={`model-instance-export-tab ${exportTab === 'excel' ? 'active' : ''}`}
                                                        onClick={() => setExportTab('excel')}
                                                    >
                                                        <i className="bi bi-file-earmark-spreadsheet" style={{ marginRight: 4 }} />
                                                        Excel
                                                    </button>
                                                    <button
                                                        type="button"
                                                        className={`model-instance-export-tab ${exportTab === 'csv' ? 'active' : ''}`}
                                                        onClick={() => setExportTab('csv')}
                                                    >
                                                        <i className="bi bi-file-earmark-text" style={{ marginRight: 4 }} />
                                                        CSV
                                                    </button>
                                                    <button
                                                        type="button"
                                                        className={`model-instance-export-tab ${exportTab === 'template' ? 'active' : ''}`}
                                                        onClick={() => setExportTab('template')}
                                                    >
                                                        <i className="bi bi-filetype-xlsx" style={{ marginRight: 4 }} />
                                                        模版
                                                    </button>
                                                    <button
                                                        type="button"
                                                        className={`model-instance-export-tab ${exportTab === 'toModel' ? 'active' : ''}`}
                                                        onClick={() => setExportTab('toModel')}
                                                    >
                                                        <i className="bi bi-box-arrow-right" style={{ marginRight: 4 }} />
                                                        到模型
                                                    </button>
                                                </div>
                                                 <div style={{ padding: '4px' }}>
                                                     {exportTab === 'excel' ? (
                                                         <>
                                                             <button
                                                                 className="model-instance-export-menu-item"
                                                                 type="button"
                                                                 style={{
                                                                     cursor: (!selectedModel || instances.length === 0 || !perms.export || exporting) ? 'not-allowed' : 'pointer',
                                                                     opacity: (!selectedModel || instances.length === 0 || !perms.export) ? 0.5 : 1
                                                                 }}
                                                                 onClick={() => handleExport('all')}
                                                                 disabled={!selectedModel || instances.length === 0 || !perms.export || exporting}
                                                             >
                                                                 <i className="bi bi-database" style={{ marginRight: 6 }} />
                                                                 导出全部字段数据
                                                             </button>
                                                             <button
                                                                 className="model-instance-export-menu-item"
                                                                 type="button"
                                                                 style={{
                                                                     cursor: (!selectedModel || instances.length === 0 || !perms.export || exporting) ? 'not-allowed' : 'pointer',
                                                                     opacity: (!selectedModel || instances.length === 0 || !perms.export) ? 0.5 : 1
                                                                 }}
                                                                 onClick={() => handleExport('current')}
                                                                 disabled={!selectedModel || instances.length === 0 || !perms.export || exporting}
                                                             >
                                                                 <i className="bi bi-database" style={{ marginRight: 6 }} />
                                                                 导出当前展示字段数据
                                                             </button>
                                                             <div style={{ display: 'flex', alignItems: 'center', gap: 6, padding: '8px', marginTop: 4,
                                                                      borderTop: '1px solid var(--border-2, #e5e7eb)', fontSize: 12, color: 'var(--text-3)' }}>
                                                                 <span style={{ whiteSpace: 'nowrap' }}>超长单元格</span>
                                                                 <select value={exportOverflow} onChange={(e) => setExportOverflow(e.target.value)}
                                                                         title={`Excel 单元格最多 ${EXCEL_CELL_MAX} 字符，超长内容可拆分到「列名(续N)」列或截断`}
                                                                         style={{ flex: 1, fontSize: 12, padding: '2px 4px', borderRadius: 4,
                                                                                  border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--text-1)' }}>
                                                                     <option value="split">拆分为多列（数据完整）</option>
                                                                     <option value="truncate">截断（保持列结构）</option>
                                                                 </select>
                                                             </div>
                                                         </>
                                                     ) : exportTab === 'csv' ? (
                                                         <>
                                                             <button
                                                                 className="model-instance-export-menu-item"
                                                                 type="button"
                                                                 style={{
                                                                     cursor: (!selectedModel || instances.length === 0 || !perms.export || exporting) ? 'not-allowed' : 'pointer',
                                                                     opacity: (!selectedModel || instances.length === 0 || !perms.export) ? 0.5 : 1
                                                                 }}
                                                                 onClick={() => handleExport('all', 'csv')}
                                                                 disabled={!selectedModel || instances.length === 0 || !perms.export || exporting}
                                                             >
                                                                 <i className="bi bi-database" style={{ marginRight: 6 }} />
                                                                 导出全部字段数据
                                                             </button>
                                                             <button
                                                                 className="model-instance-export-menu-item"
                                                                 type="button"
                                                                 style={{
                                                                     cursor: (!selectedModel || instances.length === 0 || !perms.export || exporting) ? 'not-allowed' : 'pointer',
                                                                     opacity: (!selectedModel || instances.length === 0 || !perms.export) ? 0.5 : 1
                                                                 }}
                                                                 onClick={() => handleExport('current', 'csv')}
                                                                 disabled={!selectedModel || instances.length === 0 || !perms.export || exporting}
                                                             >
                                                                 <i className="bi bi-database" style={{ marginRight: 6 }} />
                                                                 导出当前展示字段数据
                                                             </button>
                                                             <div style={{ padding: '6px 8px', fontSize: 12, color: 'var(--text-3)',
                                                                      borderTop: '1px solid var(--border-2, #e5e7eb)' }}>
                                                                 CSV 无单元格长度限制，超长内容完整保留；但无法直接用于手动导入
                                                             </div>
                                                         </>
                                                     ) : exportTab === 'toModel' ? (
                                                         <div>
                                                             <div style={{ padding: '8px 10px', fontSize: 12, color: 'var(--text-3)', borderBottom: '1px solid var(--border-2, #e5e7eb)' }}>
                                                                 将「{selectedModel?.name || '-'}」的搜索 / 高级查询结果按字段映射写入另一个模型；系统字段自动填充，无需配置。
                                                             </div>
                                                             <button
                                                                 className="model-instance-export-menu-item"
                                                                 type="button"
                                                                 style={{ cursor: (!selectedModel || !perms.import) ? 'not-allowed' : 'pointer', opacity: (!selectedModel || !perms.import) ? 0.5 : 1 }}
                                                                 onClick={() => { setShowExportModal(false); openExportToModel(); }}
                                                                 disabled={!selectedModel || !perms.import}
                                                             >
                                                                 <i className="bi bi-box-arrow-right" style={{ marginRight: 6 }} />
                                                                 配置字段映射并导出
                                                             </button>
                                                         </div>
                                                     ) : (
                                                         <div>
                                                             <button
                                                                 className="model-instance-export-menu-item"
                                                                 type="button"
                                                                 style={{
                                                                     cursor: (!selectedModel || !perms.exportTemplate) ? 'not-allowed' : 'pointer',
                                                                     opacity: (!selectedModel || !perms.exportTemplate) ? 0.5 : 1
                                                                 }}
                                                                 onClick={() => {
                                                                     handleExportTemplate();
                                                                     setShowExportModal(false);
                                                                 }}
                                                                 disabled={!selectedModel || !perms.exportTemplate}
                                                             >
                                                                 <i className="bi bi-file-earmark-arrow-down" style={{ marginRight: 6 }} />
                                                                 导出当前模型模版
                                                             </button>
                                                         </div>
                                                     )}
                                                 </div>
                                             </div>
                                         )}
                                     </div>
                                    <div className="model-instance-display-fields">
                                        <button
                                            className="btn btn-sm"
                                            type="button"
                                            onClick={() => {
                                                setShowImportModal(true);
                                                setImportPreview(null);
                                                setImportFile(null);
                                                setImportErrors([]);
                                                setImportWarnings([]);
                                                setMultiFiles([]);
                                            }}
                                            disabled={!selectedModel || !perms.import}
                                        >
                                            <i className="bi bi-upload"></i>
                                            手动导入
                                        </button>
                                    </div>
                                    <div style={{position: 'relative', display: 'inline-block'}} ref={advancedFilterWrapRef}>
                                        <button
                                            ref={advancedFilterBtnRef}
                                            className="btn btn-sm btn-default"
                                            onClick={() => {
                                                // 先算位置再打开，保证面板首帧就在正确位置
                                                if (!showPasteFilter) updateAdvancedFilterPanelPos();
                                                setShowPasteFilter((prev) => !prev);
                                                setShowExportModal(false);
                                                setShowDisplayFieldPanel(false);
                                            }}
                                            disabled={!selectedModel}
                                            title="高级查询过滤器"
                                            style={parsedPasteFilters ? {
                                                background: 'var(--accent, #6366f1)',
                                                color: '#fff',
                                                borderColor: 'var(--accent, #6366f1)'
                                            } : {}}
                                        >
                                            <i className="bi bi-funnel"></i>
                                            高级查询 {parsedPasteFilters ? `(${parsedPasteFilters.length})` : ''}
                                        </button>
                                        {showPasteFilter && (
                                            <div className="model-instance-advanced-filter-panel" style={{
                                                position: 'fixed',
                                                top: advancedFilterPanelPos.top,
                                                right: advancedFilterPanelPos.right,
                                                width: advancedFilterPanelPos.width,
                                                maxHeight: `calc(100vh - ${advancedFilterPanelPos.top}px - 16px)`,
                                                zIndex: 100000
                                            }}>
                                                <div style={{
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    justifyContent: 'space-between',
                                                    marginBottom: 12
                                                }}>
                                                    <div className="advanced-filter-tabs"
                                                         style={{margin: 0, padding: 0, border: 'none', display: 'flex', alignItems: 'center', gap: 8}}>
                                                        <button
                                                            type="button"
                                                            className={`advanced-filter-tab ${filterTab === 'visual' ? 'active' : ''}`}
                                                            onClick={() => setFilterTab('visual')}
                                                        >
                                                            <i className="bi bi-sliders"
                                                               style={{marginRight: 4}}/> 条件筛选
                                                        </button>
                                                        {filterTab === 'visual' && (
                                                            <button
                                                                type="button"
                                                                className="btn btn-sm btn-secondary"
                                                                onClick={handleAddVisualFilterRow}
                                                                style={{padding: '3px 8px', fontSize: 12}}
                                                            >
                                                                <i className="bi bi-plus-lg"
                                                                   style={{marginRight: 4}}/> 添加条件
                                                            </button>
                                                        )}
                                                    </div>
                                                    {parsedPasteFilters && (
                                                        <span style={{
                                                            fontSize: 12,
                                                            color: 'var(--success, #10b981)',
                                                            whiteSpace: 'nowrap'
                                                        }}>
                                                         已生效 {parsedPasteFilters.length} 个条件
                                                     </span>
                                                    )}
                                                </div>

                                                {filterTab === 'visual' ? (
                                                    <div>
                                                        <div style={{
                                                            display: 'flex',
                                                            flexDirection: 'column',
                                                            gap: 8,
                                                            maxHeight: 280,
                                                            overflowY: 'auto',
                                                            paddingRight: 4,
                                                            marginBottom: 12
                                                        }}>
                                                            {visualFilters.map((row, idx) => {
                                                                const rowField = visibleFields.find((f) => f.name === row.field) || null;
                                                                const rowOperators = getVisualFilterOperators(rowField);
                                                                const rowValueOptions = getVisualFilterValueOptions(rowField);
                                                                const rowIsRelation = rowField?.type === 'relation';
                                                                const rowRelationTargetModelId = rowIsRelation ? (rowField.relation?.model_id || '') : '';
                                                                const rowRelationOptions = rowIsRelation
                                                                    ? (relationOptionsMap[`${rowField.name}_${rowRelationTargetModelId}`] || relationOptionsMap[rowRelationTargetModelId] || [])
                                                                    : [];
                                                                const rowRelationLoading = Boolean(rowRelationTargetModelId) && loadingRelationFields.includes(rowRelationTargetModelId);
                                                                const useSelectValue = rowValueOptions.length > 0 && ['eq', 'ne'].includes(row.op);
                                                                const useDateRange = row.op === 'in_range';
                                                                const useDatePicker = !useDateRange && isDateFilterField(rowField);
                                                                const rowDateInputType = getDateFilterInputType(rowField);
                                                                return (
                                                                <div key={idx} style={{
                                                                    display: 'flex',
                                                                    alignItems: 'center',
                                                                    gap: 6
                                                                }}>
                                                                    <select
                                                                        className="advanced-filter-select"
                                                                        value={row.field}
                                                                        onChange={(e) => handleVisualFilterChange(idx, 'field', e.target.value)}
                                                                        style={{
                                                                            flex: '0 0 130px'
                                                                        }}
                                                                    >
                                                                        <option value="">选择字段...</option>
                                                                        {visibleFields.map(f => (
                                                                            <option key={f.name}
                                                                                    value={f.name}>{f.label || f.name}{f.type === 'relation' ? (f.relation?.auto_generated ? '（反向关联）' : '（关联）') : ''}</option>
                                                                        ))}
                                                                    </select>
                                                                    <select
                                                                        className="advanced-filter-select"
                                                                        value={row.op}
                                                                        onChange={(e) => handleVisualFilterChange(idx, 'op', e.target.value)}
                                                                        style={{
                                                                            flex: '0 0 105px'
                                                                        }}
                                                                    >
                                                                        {rowOperators.map((operator) => (
                                                                            <option key={operator.value}
                                                                                    value={operator.value}>{operator.label}</option>
                                                                        ))}
                                                                    </select>
                                                                    {useDateRange ? (
                                                                        <div style={{
                                                                            flex: 1,
                                                                            minWidth: 0,
                                                                            display: 'flex',
                                                                            alignItems: 'center',
                                                                            gap: 4
                                                                        }}>
                                                                            <input
                                                                                type={rowDateInputType}
                                                                                className="advanced-filter-input"
                                                                                value={row.value || ''}
                                                                                onChange={(e) => handleVisualFilterChange(idx, 'value', e.target.value)}
                                                                                style={{flex: 1, minWidth: 0, padding: rowDateInputType === 'datetime-local' ? '0 4px' : undefined}}
                                                                                title={rowDateInputType === 'datetime-local' ? '开始时间' : '开始日期'}
                                                                            />
                                                                            <span style={{
                                                                                color: 'var(--text-3, #656d76)',
                                                                                fontSize: 12,
                                                                                lineHeight: '12px'
                                                                            }}>至</span>
                                                                            <input
                                                                                type={rowDateInputType}
                                                                                className="advanced-filter-input"
                                                                                value={row.valueEnd || ''}
                                                                                onChange={(e) => handleVisualFilterChange(idx, 'valueEnd', e.target.value)}
                                                                                style={{flex: 1, minWidth: 0, padding: rowDateInputType === 'datetime-local' ? '0 4px' : undefined}}
                                                                                title={rowDateInputType === 'datetime-local' ? '结束时间' : '结束日期'}
                                                                            />
                                                                        </div>
                                                                    ) : !['is_empty', 'not_empty'].includes(row.op) ? (
                                                                        rowIsRelation ? (
                                                                            <AdvancedRelationFilterPicker
                                                                                value={row.value}
                                                                                options={rowRelationOptions}
                                                                                field={rowField}
                                                                                loading={rowRelationLoading}
                                                                                onChange={(val) => handleVisualFilterChange(idx, 'value', val)}
                                                                                portalTarget={advancedFilterWrapRef.current}
                                                                            />
                                                                        ) : useSelectValue ? (
                                                                            <select
                                                                                className="advanced-filter-select"
                                                                                value={row.value}
                                                                                onChange={(e) => handleVisualFilterChange(idx, 'value', e.target.value)}
                                                                                style={{flex: 1, minWidth: 0}}
                                                                            >
                                                                                <option value="">选择值...</option>
                                                                                {rowValueOptions.map((option) => (
                                                                                    <option key={option.value}
                                                                                            value={option.value}>{option.label}</option>
                                                                                ))}
                                                                            </select>
                                                                        ) : useDatePicker ? (
                                                                            <input
                                                                                type={rowDateInputType}
                                                                                className="advanced-filter-input"
                                                                                value={row.value || ''}
                                                                                onChange={(e) => handleVisualFilterChange(idx, 'value', e.target.value)}
                                                                                style={{flex: 1, minWidth: 0}}
                                                                                title={rowDateInputType === 'datetime-local' ? '选择时间' : '选择日期'}
                                                                            />
                                                                        ) : (
                                                                            <input
                                                                                type="text"
                                                                                className="advanced-filter-input"
                                                                                value={row.value}
                                                                                onChange={(e) => handleVisualFilterChange(idx, 'value', e.target.value)}
                                                                                placeholder="输入值..."
                                                                                style={{
                                                                                    flex: 1,
                                                                                    minWidth: 0
                                                                                }}
                                                                                onKeyDown={(e) => {
                                                                                    if (e.key === 'Enter') handleApplyVisualFilter();
                                                                                }}
                                                                            />
                                                                        )
                                                                    ) : (
                                                                        <div style={{
                                                                            flex: 1,
                                                                            fontSize: 12,
                                                                            color: 'var(--text-3, #656d76)',
                                                                            padding: '4px 0'
                                                                        }}>无需输入值</div>
                                                                    )}
                                                                    <button
                                                                        type="button"
                                                                        onClick={() => handleRemoveVisualFilterRow(idx)}
                                                                        disabled={visualFilters.length <= 1}
                                                                        className="btn btn-sm btn-ghost"
                                                                        style={{
                                                                            padding: '2px 6px',
                                                                            color: 'var(--danger, #ef4444)',
                                                                            opacity: visualFilters.length <= 1 ? 0.3 : 1
                                                                        }}
                                                                        title="删除此条件"
                                                                    >
                                                                        <i className="bi bi-trash"/>
                                                                    </button>
                                                                </div>
                                                                );
                                                            })}
                                                        </div>
                                                        <div style={{
                                                            display: 'flex',
                                                            alignItems: 'center',
                                                            justifyContent: 'flex-end',
                                                            gap: 8
                                                        }}>
                                                            <button
                                                                type="button"
                                                                className="btn btn-sm btn-primary"
                                                                onClick={handleApplyVisualFilter}
                                                                disabled={!selectedModel}
                                                            >
                                                                <i className="bi bi-check-lg"
                                                                   style={{marginRight: 4}}/> 应用
                                                            </button>
                                                            <button
                                                                type="button"
                                                                className="btn btn-sm btn-default"
                                                                onClick={handleClearPasteFilter}
                                                            >
                                                                <i className="bi bi-arrow-counterclockwise"
                                                                   style={{marginRight: 4}}/> 清除
                                                            </button>
                                                            <button
                                                                type="button"
                                                                className="btn btn-sm btn-default"
                                                                onClick={() => setShowPasteFilter(false)}
                                                            >
                                                                关闭
                                                            </button>
                                                        </div>
                                                    </div>
                                                ) : (
                                                    <div>
                                                        <div style={{
                                                            fontSize: 12,
                                                            color: 'var(--text-3)',
                                                            marginBottom: 6
                                                        }}>
                                                            支持 JSON 或 Python 列表格式：
                                                        </div>
                                                        <textarea
                                                            value={pasteFilterText}
                                                            onChange={(e) => setPasteFilterText(e.target.value)}
                                                            placeholder={'例如：\n[{"name": "工作脚本目录"}, {"status": {"ne": "offline"}}, {"ip": {"is_empty": ""}}]\n或 Python 格式：\n[{\'name\': \'工作脚本目录\'}, {\'desc\': {\'not_empty\': \'\'}}]'}
                                                            style={{
                                                                width: '100%',
                                                                minHeight: 90,
                                                                maxHeight: 160,
                                                                padding: '8px 10px',
                                                                fontSize: 12,
                                                                fontFamily: 'monospace',
                                                                borderRadius: 6,
                                                                border: '1px solid var(--border, #d0d7de)',
                                                                background: 'var(--surface-2, #f6f8fa)',
                                                                color: 'var(--text, #1f2328)',
                                                                resize: 'vertical',
                                                                boxSizing: 'border-box',
                                                            }}
                                                            onKeyDown={(e) => {
                                                                if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
                                                                    handleApplyPasteFilter();
                                                                }
                                                            }}
                                                        />
                                                        <div style={{
                                                            display: 'flex',
                                                            alignItems: 'center',
                                                            justifyContent: 'space-between',
                                                            marginTop: 10
                                                        }}>
                                                            <div style={{
                                                                display: 'flex',
                                                                alignItems: 'center',
                                                                gap: 8
                                                            }}>
                                                                <button
                                                                    type="button"
                                                                    className="btn btn-sm btn-primary"
                                                                    onClick={handleApplyPasteFilter}
                                                                    disabled={!selectedModel || !pasteFilterText.trim()}
                                                                >
                                                                    <i className="bi bi-check-lg"
                                                                       style={{marginRight: 4}}/> 应用
                                                                </button>
                                                                <button
                                                                    type="button"
                                                                    className="btn btn-sm btn-default"
                                                                    onClick={handleClearPasteFilter}
                                                                >
                                                                    <i className="bi bi-arrow-counterclockwise"
                                                                       style={{marginRight: 4}}/> 清除
                                                                </button>
                                                                <span style={{
                                                                    fontSize: 11,
                                                                    color: 'var(--text-3, #656d76)'
                                                                }}>
                                                                 Ctrl+Enter 应用
                                                             </span>
                                                            </div>
                                                            <button
                                                                type="button"
                                                                className="btn btn-sm btn-default"
                                                                onClick={() => setShowPasteFilter(false)}
                                                            >
                                                                关闭
                                                            </button>
                                                        </div>
                                                    </div>
                                                )}
                                            </div>
                                        )}
                                    </div>
                                    <div className="model-instance-display-fields" ref={displayFieldWrapRef}>
                                        <button
                                            className="btn btn-sm"
                                            type="button"
                                            onClick={() => {
                                                setShowDisplayFieldPanel((prev) => !prev);
                                                setShowExportModal(false);
                                            }}
                                            disabled={!selectedModel || visibleFields.length === 0}
                                        >
                                            展示字段（{activeDisplayFields.length}/{visibleFields.length}）
                                        </button>
                                        {showDisplayFieldPanel && selectedModel && visibleFields.length > 0 && (
                                            <div className="model-instance-display-fields-panel"
                                                 style={{position: 'absolute', right: 0, top: '100%', zIndex: 50}}>
                                                <div className="model-instance-display-fields-actions">
                                                    <button className="btn btn-link model-instance-clear-btn"
                                                            type="button"
                                                            onClick={handleSelectAllDisplayFields}>
                                                        全选
                                                    </button>
                                                    <button className="btn btn-link model-instance-clear-btn"
                                                            type="button"
                                                            onClick={handleResetDisplayFields}>
                                                        显示默认字段
                                                    </button>
                                                </div>
                                                <div className="model-instance-display-fields-list">
                                            {visibleFields.filter((field) => !(editingInstanceId && isStatusField(field))).map((field) => {
                                                        const checked = selectedDisplayFieldNames.includes(field.name);
                                                        const isOnlyOneSelected = checked && selectedDisplayFieldNames.length === 1;

                                                        return (
                                                            <label key={field.id || field.name}
                                                                   className="model-instance-display-field-option">
                                                                <input
                                                                    type="checkbox"
                                                                    checked={checked}
                                                                    disabled={isOnlyOneSelected}
                                                                    onChange={() => handleToggleDisplayField(field.name)}
                                                                />
                                                                <span>{field.label || field.name}</span>
                                                            </label>
                                                        );
                                                    })}
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                </div>

                                <div className="model-instance-table-toolbar-right" style={{
                                    display: 'flex',
                                    alignItems: 'center',
                                    gap: 12,
                                    flex: '0 0 100%',
                                    minWidth: 0
                                }}>
                                    <div className="model-instance-page-size">
                                        <span>每页</span>
                                        <select
                                            value={pageSize}
                                            onChange={(event) => {
                                                setPageSizeMap((prev) => ({
                                                    ...prev,
                                                    [selectedModelId]: Number(event.target.value)
                                                }));
                                                setCurrentPage(1);
                                            }}
                                            disabled={!selectedModel}
                                        >
                                            <option value={10}>10 条</option>
                                            <option value={20}>20 条</option>
                                            <option value={50}>50 条</option>
                                            <option value={100}>100 条</option>
                                            <option value={500}>500 条</option>
                                        </select>
                                    </div>

                                    <div className="model-instance-pagination-controls" style={{position: 'relative'}}>
                                        <button
                                            className="btn btn-sm"
                                            type="button"
                                            onClick={() => setCurrentPage((prev) => Math.max(1, prev - 1))}
                                            disabled={!selectedModel || currentPage <= 1}
                                        >
                                            上一页
                                        </button>
                                        <span
                                            className="model-instance-page-indicator">第 {currentPage} / {totalPages} 页</span>
                                        <button
                                            className="btn btn-sm"
                                            type="button"
                                            onClick={() => setCurrentPage((prev) => Math.min(totalPages, prev + 1))}
                                            disabled={!selectedModel || currentPage >= totalPages}
                                        >
                                            下一页
                                        </button>
                                        <div className="model-instance-table-toolbar-right-end">
                                            <button
                                                className="btn btn-sm"
                                                type="button"
                                                onClick={() => {
                                                    const targets = instances.filter(i => selectedInstanceIds.includes(i.id));
                                                    openAuthModal(targets);
                                                }}
                                                disabled={selectedInstanceIds.length === 0}
                                                style={selectedInstanceIds.length > 0 ? {
                                                    background: '#6366f1',
                                                    color: '#fff',
                                                    borderColor: '#6366f1',
                                                    marginRight: 8
                                                } : {marginRight: 8}}
                                            >
                                                <i className="bi bi-shield-lock" style={{marginRight: 4}}/>
                                                批量授权（{selectedInstanceIds.length}）
                                            </button>
                                            <button
                                                className="btn btn-sm"
                                                type="button"
                                                onClick={openBatchDeleteConfirm}
                                                disabled={selectedInstanceIds.length === 0 || batchDeleteConfirm.loading}
                                                style={selectedInstanceIds.length > 0 ? {
                                                    background: '#ef4444',
                                                    color: '#fff',
                                                    borderColor: '#ef4444'
                                                } : {}}
                                            >
                                                {batchDeleteConfirm.loading ? (
                                                    <>
                                                        <i className="bi bi-arrow-repeat spin" style={{marginRight: 4}}/>
                                                        删除中...
                                                    </>
                                                ) : `批量删除（${selectedInstanceIds.length}）`}
                                            </button>
                                            <button
                                                className="btn btn-sm"
                                                type="button"
                                                onClick={handleComplianceCheck}
                                                disabled={!selectedModel}
                                                style={{marginLeft: 8}}
                                            >
                                                <i className="bi bi-check2-circle" style={{marginRight: 4}}/>
                                                合规性检查
                                            </button>
                                            {complianceJobId && (
                                                <button
                                                    className="btn btn-sm"
                                                    type="button"
                                                    onClick={handleOpenComplianceResults}
                                                    style={{marginLeft: 8}}
                                                >
                                                    <i className="bi bi-clock-history" style={{marginRight: 4}}/>
                                                    执行记录
                                                </button>
                                            )}
                                        </div>
                                    </div>
                                </div>
                            </div>

                            <div
                                    className={`model-content-panel ${listAreaHovered ? 'scrollbar-visible' : ''}`}
                                    ref={tableScrollRef}
                                    onMouseEnter={() => setListAreaHovered(true)}
                                    onMouseLeave={() => setListAreaHovered(false)}
                                >
                                    {errorMessage && (
                                        <div className="task-error-banner"
                                             style={{margin: '12px 16px'}}>{errorMessage}</div>
                                    )}

                                    {selectedModel && (
                                        <div className="approval-tab-bar" style={{padding: '0 16px'}}>
                                            <button
                                                className={`approval-tab-btn ${activeTab === 'data' ? 'active' : ''}`}
                                                onClick={() => setActiveTab('data')}
                                            >
                                                已入库数据
                                            </button>
                                            {activeTab === 'data' && selectedInstanceIds.length >= 2 && (
                                                <button
                                                    type="button"
                                                    className={`approval-tab-btn ${showBatchEditModal ? 'active' : ''}`}
                                                    onClick={openBatchEditModal}
                                                    disabled={showModal}
                                                    title="批量编辑已选中的模型实例字段"
                                                >
                                                    <i className="bi bi-pencil-square" style={{marginRight: 4}}/>
                                                    批量编辑
                                                    <span className="approval-tab-badge">{selectedInstanceIds.length}</span>
                                                </button>
                                            )}
                                            {activeTab === 'data' && (
                                                <button
                                                    type="button"
                                                    className={`approval-tab-btn ${showValidityWhitelistModal ? 'active' : ''}`}
                                                    onClick={openValidityWhitelistModal}
                                                    title="维护不受时效规则约束的实例白名单"
                                                >
                                                    <i className="bi bi-shield-check" style={{marginRight: 4}}/>
                                                    时效白名单
                                                </button>
                                            )}
                                            {activeTab === 'data' && batchTaskTip && (
                                                <span
                                                    style={{marginLeft: 10, display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, color: 'var(--text-2)'}}
                                                    title="批量编辑在服务器后台并发执行，刷新页面不会中断"
                                                >
                                                    <i className="bi bi-arrow-repeat spin"/>
                                                    {batchTaskTip}
                                                </span>
                                            )}
                                            {activeTab === 'data' && batchDeleteJobTip && (
                                                <span
                                                    style={{marginLeft: 10, display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, color: 'var(--text-2)'}}
                                                    title="批量删除在服务器后台执行，刷新页面不会中断"
                                                >
                                                    <i className="bi bi-arrow-repeat spin"/>
                                                    {batchDeleteJobTip}
                                                </span>
                                            )}
                                            {selectedModel.approval_enabled && (
                                                <button
                                                    className={`approval-tab-btn ${activeTab === 'approval' ? 'active' : ''}`}
                                                    onClick={() => {
                                                        setActiveTab('approval');
                                                        loadApprovals(selectedModelId, 1);
                                                    }}
                                                >
                                                    待审批数据
                                                    {approvalsTotal > 0 &&
                                                        <span className="approval-tab-badge">{approvalsTotal}</span>}
                                                </button>
                                            )}
                                            <button
                                                type="button"
                                                className="approval-tab-btn"
                                                style={{marginLeft: 'auto', marginRight: -14, display: 'inline-flex', alignItems: 'center', gap: 4}}
                                                onClick={() => setIsListFullscreen(prev => !prev)}
                                                title={isListFullscreen ? '退出全屏（ESC）' : '全屏展示模型数据列表'}
                                            >
                                                <i className={isListFullscreen ? 'bi bi-fullscreen-exit' : 'bi bi-arrows-fullscreen'}/>
                                            </button>
                                        </div>
                                    )}

                                    {activeTab === 'approval' && selectedModel ? (
                                        approvalsLoading ? (
                                            <div className="instance-empty-panel">
                                                <div className="instance-empty-panel-content">正在加载待审批数据...
                                                </div>
                                            </div>
                                        ) : approvals.length === 0 ? (
                                            <div className="instance-empty-panel">
                                                <div className="instance-empty-panel-content">暂无待审批数据</div>
                                            </div>
                                        ) : (
                                            <div className="model-instance-table-scroll">
                                                <table className="model-instance-table" style={{minWidth: 700}}>
                                                    <thead>
                                                    <tr>
                                                        <th style={{width: 120}}>提交人</th>
                                                        <th>数据内容</th>
                                                        <th style={{width: 150}}>提交时间</th>
                                                        <th style={{
                                                            width: 200,
                                                            position: 'sticky',
                                                            right: 0,
                                                            zIndex: 2,
                                                            background: 'inherit'
                                                        }}>操作
                                                        </th>
                                                    </tr>
                                                    </thead>
                                                    <tbody>
                                                    {approvals.map((a) => (
                                                        <tr key={a.id}>
                                                            <td>{a.username || '—'}</td>
                                                            <td>
                                                                <div style={{
                                                                    fontSize: 12,
                                                                    fontFamily: 'monospace',
                                                                    maxHeight: 80,
                                                                    overflow: 'auto',
                                                                    whiteSpace: 'pre-wrap',
                                                                    wordBreak: 'break-all',
                                                                    background: 'var(--surface-2)',
                                                                    padding: '6px 10px',
                                                                    borderRadius: 4
                                                                }}>
                                                                    {(() => {
                                                                        try {
                                                                            const d = typeof a.data === 'string' ? JSON.parse(a.data) : a.data;
                                                                            return Object.entries(d).map(([k, v]) => `${k}: ${typeof v === 'object' ? JSON.stringify(v) : v}`).join('\n');
                                                                        } catch {
                                                                            return String(a.data);
                                                                        }
                                                                    })()}
                                                                </div>
                                                            </td>
                                                            <td style={{
                                                                fontSize: 12,
                                                                color: 'var(--text-3)'
                                                            }}>{formatDateTime(a.created_at)}</td>
                                                            <td style={{
                                                                whiteSpace: 'nowrap',
                                                                overflow: 'visible',
                                                                position: 'sticky',
                                                                right: 0,
                                                                zIndex: 2,
                                                                background: 'inherit'
                                                            }}>
                                                                <div style={{display: 'flex', gap: 4}}>
                                                                    <button className="btn"
                                                                            onClick={() => handleApprove(a.id)} style={{
                                                                        background: '#10b981',
                                                                        color: '#fff',
                                                                        borderColor: '#10b981',
                                                                        whiteSpace: 'nowrap',
                                                                        padding: '2px 8px',
                                                                        fontSize: 12
                                                                    }}>
                                                                        <i className="bi bi-check-lg"></i> 通过
                                                                    </button>
                                                                    <button className="btn"
                                                                            onClick={() => handleEditApproval(a)}
                                                                            style={{
                                                                                whiteSpace: 'nowrap',
                                                                                padding: '2px 8px',
                                                                                fontSize: 12
                                                                            }}>
                                                                        <i className="bi bi-pencil"></i> 编辑
                                                                    </button>
                                                                    <button className="btn"
                                                                            onClick={() => handleRejectApproval(a.id)}
                                                                            style={{
                                                                                color: '#ef4444',
                                                                                whiteSpace: 'nowrap',
                                                                                padding: '2px 8px',
                                                                                fontSize: 12
                                                                            }}>
                                                                        <i className="bi bi-trash"></i> 拒绝
                                                                    </button>
                                                                </div>
                                                            </td>
                                                        </tr>
                                                    ))}
                                                    </tbody>
                                                </table>
                                                {approvalsTotal > 20 && (
                                                    <div style={{
                                                        display: 'flex',
                                                        justifyContent: 'center',
                                                        gap: 8,
                                                        padding: 12
                                                    }}>
                                                        <button className="btn btn-sm" disabled={approvalsPage <= 1}
                                                                onClick={() => loadApprovals(selectedModelId, approvalsPage - 1)}>上一页
                                                        </button>
                                                        <span style={{
                                                            fontSize: 12,
                                                            lineHeight: '28px',
                                                            color: 'var(--text-3)'
                                                        }}>第 {approvalsPage} / {Math.ceil(approvalsTotal / 20)} 页</span>
                                                        <button className="btn btn-sm"
                                                                disabled={approvalsPage >= Math.ceil(approvalsTotal / 20)}
                                                                onClick={() => loadApprovals(selectedModelId, approvalsPage + 1)}>下一页
                                                        </button>
                                                    </div>
                                                )}
                                            </div>
                                        )
                                    ) : (
                                        (!selectedModel || loading) ? (
                                            <div className="instance-empty-panel">
                                                <div className="instance-empty-panel-content">
                                                    {!selectedModel
                                                        ? '当前没有可用模型，请先在模型配置页创建模型。'
                                                        : '正在加载模型实例数据...'}
                                                </div>
                                            </div>
                                        ) : (
                                            <div className="model-instance-table-scroll" ref={tableBodyScrollRef}>
                                                <table className="model-instance-table">
                                                    <thead>
                                                    <tr>
                                                        <th className="instance-col-checkbox">
                                                            <input
                                                                type="checkbox"
                                                                checked={allPagedSelected}
                                                                ref={(node) => {
                                                                    if (node) {
                                                                        node.indeterminate = !allPagedSelected && somePagedSelected;
                                                                    }
                                                                }}
                                                                onChange={handleToggleSelectAllPaged}
                                                                disabled={instances.length === 0}
                                                            />
                                                        </th>
                                                        <th className="instance-col-primary">
                                                <span className="instance-th-wrap">
                                                    <span>{primaryField?.label || primaryField?.name || '主字段'}</span>
                                                    {isFieldNullAlert(selectedModel, primaryField) && renderFieldNullAlertIcon(primaryField)}
                                                    {primaryField?.type === 'enum' && (primaryField.enum_options || []).length > 0 && (
                                                        <EnumColumnFilter
                                                            field={primaryField}
                                                            value={enumFilters[primaryField.name] || ''}
                                                            onChange={(val) => handleEnumFilterChange(primaryField.name, val)}
                                                        />
                                                    )}
                                                </span>
                                                        </th>
                                                        {secondaryFields.map((field) => (
                                                            <th key={field.id || field.name}>
                                                    <span className="instance-th-wrap">
                                                        <span>{field.label || field.name}</span>
                                                        {isFieldNullAlert(selectedModel, field) && renderFieldNullAlertIcon(field)}
                                                        {field.type === 'enum' && (field.enum_options || []).length > 0 && (
                                                            <EnumColumnFilter
                                                                field={field}
                                                                value={enumFilters[field.name] || ''}
                                                                onChange={(val) => handleEnumFilterChange(field.name, val)}
                                                            />
                                                        )}
                                                    </span>
                                                            </th>
                                                        ))}
                                                        <th className="instance-col-actions">操作</th>
                                                    </tr>
                                                    </thead>
                                                    <tbody>
                                                    {instances.length === 0 && (
                                                        <tr>
                                                            <td colSpan={tableColumnCount}
                                                                className="instance-empty-cell">
                                                                {(searchKeyword || Object.keys(enumFilterParams).length > 0 || parsedPasteFilters)
                                                                    ? '没有符合筛选条件的数据，请调整筛选条件。'
                                                                    : '当前模型下还没有实例数据，请先创建。'}
                                                            </td>
                                                        </tr>
                                                    )}
                                                    {instances.map((instance) => (
                                                        <tr key={instance.id}>
                                                            <td className="instance-col-checkbox">
                                                                <input
                                                                    type="checkbox"
                                                                    checked={selectedInstanceIds.includes(instance.id)}
                                                                    onChange={() => handleToggleInstanceSelection(instance.id)}
                                                                />
                                                            </td>

                                                            <td className="instance-col-primary">
                                                                <div className="instance-primary-cell"
                                                                     style={{cursor: 'pointer'}}
                                                                     onClick={() => setDetailInstance(instance)}>
                                                                    <div className="instance-primary-text-block">
                                                                        <div style={{
                                                                        display: 'inline-flex',
                                                                        alignItems: 'center',
                                                                        gap: 0,
                                                                        minWidth: 0,
                                                                        maxWidth: '100%'
                                                                    }}>
                                                                        <strong
                                                                            title={String(getInstanceFieldValue(instance, primaryField) ?? instance.id) || '—'}>
                                                                            {primaryField ? getDisplayValue(primaryField, getInstanceFieldValue(instance, primaryField), relationOptionsMap, instance) : instance.id}
                                                                        </strong>
                                                                        {instanceHasFieldAlert(instance, primaryField) && renderFieldAlertIcon(primaryField, instance)}
                                                                    </div>
                                                                    </div>
                                                                </div>
                                                            </td>

                                                            {secondaryFields.map((field) => (
                                                                <td key={field.id || field.name}>
                                                                    <div style={{display: 'inline-flex', alignItems: 'center', gap: 4, minWidth: 0, maxWidth: '100%'}}>
                                                                        {renderCellContent(field, getInstanceFieldValue(instance, field), instance.id, relationOptionsMap, handleExpandJson, instance, handleRelationClick)}
                                                                        {instanceHasFieldAlert(instance, field) && renderFieldAlertIcon(field, instance)}
                                                                    </div>
                                                                </td>
                                                            ))}

                                                            <td className="instance-col-actions">
                                                                <div className="instance-row-actions">
                                                                    <button className="btn btn-sm" type="button"
                                                                            title="编辑"
                                                                            onClick={() => openEditModal(instance)}>
                                                                        <i className="bi bi-pencil-square"></i>
                                                                    </button>

                                                                    <button className="btn btn-sm" type="button"
                                                                            title="复制"
                                                                            onClick={() => openCopyModal(instance)}>
                                                                        <i className="bi bi-files"></i>
                                                                    </button>

                                                                    <button
                                                                        className="btn btn-sm"
                                                                        type="button"
                                                                        title="分配权限"
                                                                        onClick={() => openAuthModal([instance])}
                                                                    >
                                                                        <i className="bi bi-shield-lock" style={{color: '#6366f1'}}></i>
                                                                    </button>

                                                                    <button
                                                                        className="btn btn-sm"
                                                                        type="button"
                                                                        title="实例拓扑"
                                                                        onClick={() => navigate(`/model-relation-topology?instanceId=${instance.id}&modelId=${selectedModelId}`)}
                                                                    >
                                                                        <i className="bi bi-bounding-box"></i>
                                                                    </button>

                                                                    <button
                                                                        className="btn btn-sm"
                                                                        type="button"
                                                                        title="删除"
                                                                        onClick={() => handleDelete(instance.id)}
                                                                    >
                                                                        <i className="bi bi-trash"
                                                                           style={{color: '#ef4444'}}></i>
                                                                    </button>
                                                                </div>
                                                            </td>
                                                        </tr>
                                                    ))}
                                                    </tbody>
                                                </table>
                                            </div>
                                        ))
                                    }
                                </div>
                                <div className={`model-instance-bottom-search ${bottomSearchOpen ? 'is-open' : ''}`}>
                                    <div className="model-instance-search-input-wrap">
                                        <button
                                            type="button"
                                            className="model-instance-search-toggle"
                                            title="模糊查找（支持关联数据）"
                                            aria-label="模糊查找"
                                            disabled={!selectedModel}
                                            onMouseDown={(event) => event.preventDefault()}
                                            onClick={() => {
                                                if (!bottomSearchOpen) {
                                                    setBottomSearchOpen(true);
                                                    requestAnimationFrame(() => bottomSearchInputRef.current?.focus());
                                                } else if (selectedModel) {
                                                    handleSearch();
                                                }
                                            }}
                                        >
                                            <i className="bi bi-search model-instance-search-icon"></i>
                                        </button>
                                        <input
                                            ref={bottomSearchInputRef}
                                            value={keyword}
                                            onChange={(event) => setKeyword(event.target.value)}
                                            onKeyDown={(event) => {
                                                if (event.key === 'Enter') {
                                                    handleSearch();
                                                } else if (event.key === 'Escape') {
                                                    setBottomSearchOpen(false);
                                                }
                                            }}
                                            onBlur={() => {
                                                if (!keyword) setBottomSearchOpen(false);
                                            }}
                                            placeholder="模糊查找..."
                                            disabled={!selectedModel}
                                        />
                                        {keyword && (
                                            <button
                                                type="button"
                                                className="model-instance-search-clear"
                                                title="清除"
                                                aria-label="清除"
                                                onMouseDown={(event) => event.preventDefault()}
                                                onClick={() => {
                                                    setKeyword('');
                                                    setSearchKeyword('');
                                                    setCurrentPage(1);
                                                    setBottomSearchOpen(false);
                                                }}
                                            >
                                                <i className="bi bi-x"></i>
                                            </button>
                                        )}
                                    </div>
                                </div>

                            {listAreaHovered && activeTab === 'data' && selectedModel && hScrollbarBox && (
                                <div
                                    className="model-instance-hscrollbar"
                                    style={{
                                        left: hScrollbarBox.left,
                                        width: hScrollbarBox.width,
                                        bottom: hScrollbarBox.bottom,
                                    }}
                                    onMouseEnter={() => setListAreaHovered(true)}
                                    onMouseLeave={() => setListAreaHovered(false)}
                                >
                                    <div
                                        className="model-instance-hscrollbar-thumb"
                                        style={{
                                            width: `${hScrollInfo.total > 0 ? Math.max(4, (hScrollInfo.client / hScrollInfo.total) * 100) : 100}%`,
                                            left: `${hScrollInfo.total > 0 ? (hScrollInfo.left / hScrollInfo.total) * 100 : 0}%`,
                                        }}
                                        onPointerDown={handleHScrollPointerDown}
                                        onPointerMove={handleHScrollPointerMove}
                                        onPointerUp={handleHScrollPointerUp}
                                        onPointerCancel={handleHScrollPointerUp}
                                    />
                                </div>
                            )}
                        </div>

                        {showModal && selectedModel && (
                            <div className="modal-overlay">
                                <div className="modal-box model-instance-modal"
                                     onClick={(event) => event.stopPropagation()}>
                                    <div className="modal-accent"/>
                                    <div className="modal-header">
                                        <div className="modal-title-group">
                                            <span className="modal-icon"><i className={'bi bi-card-list'}></i></span>
                                            <div>
                                                <h3 className="modal-title">{isCopyMode ? '复制新建模型实例' : editingInstanceId ? '编辑模型实例' : '新建模型实例'}</h3>
                                                <div className="modal-subtitle">当前模型：{selectedModel.name}</div>
                                            </div>
                                        </div>
                                        <button className="modal-close" onClick={resetForm}>✕</button>
                                    </div>

                                    {errorMessage && (
                                        <div className="task-error-banner"
                                             style={{margin: '0 20px 12px'}}>{errorMessage}</div>
                                    )}
                                    <div className="modal-body model-instance-modal-body">
                                        <div className="form-grid model-instance-form-grid">
                                            {visibleFields.map((field) => {
                                                const relationTargetModelId = field.relation?.model_id || '';
                                                const relationOptions = relationOptionsMap[`${field.name}_${relationTargetModelId}`] || relationOptionsMap[relationTargetModelId] || [];
                                                const relationLoading = relationTargetModelId && loadingRelationFields.includes(relationTargetModelId);
                                                const multiRelation = field.type === 'relation' && isMultiRelationField(field);

                                                const isRelField = field.type === 'relation' && multiRelation;

                                                return (
                                                    <div key={field.id || field.name}
                                                         className={`form-group${isRelField ? ' form-group-wide' : ''}`}>
                                                        <label>
                                                            {field.label || field.name}
                                                            <span
                                                                className="form-hint-inline">{getFieldTypeLabel(field.type, field)}</span>
                                                        </label>

                                                        {field.type === 'text' && (
                                                            <textarea
                                                                value={form[field.name] ?? ''}
                                                                rows={4}
                                                                onChange={(event) => handleFieldChange(field, event.target.value)}
                                                                placeholder={field.description || `请输入${field.label || field.name}`}
                                                            />
                                                        )}

                                                        {field.type === 'boolean' && (
                                                            <label className="task-switch-row">
                                                                <input
                                                                    type="checkbox"
                                                                    checked={Boolean(form[field.name])}
                                                                    onChange={(event) => handleFieldChange(field, event.target.checked)}
                                                                    disabled={!editingInstanceId && isStatusField(field)}
                                                                />
                                                                <span>
                                                            {isStatusField(field)
                                                                ? (Boolean(form[field.name]) ? '有效' : '无效')
                                                                : (Boolean(form[field.name]) ? '是' : '否')}
                                                        </span>
                                                            </label>
                                                        )}

                                                        {field.type === 'json' && (
                                                            <textarea
                                                                value={form[field.name] ?? '{}'}
                                                                rows={6}
                                                                className="task-json-input"
                                                                onChange={(event) => handleFieldChange(field, event.target.value)}
                                                                placeholder="请输入合法 JSON 对象"
                                                            />
                                                        )}

                                                        {field.type === 'number' && (
                                                            <input
                                                                type="number"
                                                                value={form[field.name] ?? ''}
                                                                onChange={(event) => handleFieldChange(field, event.target.value)}
                                                                placeholder={field.description || `请输入${field.label || field.name}`}
                                                            />
                                                        )}

                                                        {field.type === 'float' && (
                                                            <input
                                                                type="number"
                                                                step="any"
                                                                value={form[field.name] ?? ''}
                                                                onChange={(event) => handleFieldChange(field, event.target.value)}
                                                                placeholder={field.description || `请输入${field.label || field.name}`}
                                                            />
                                                        )}

                                                        {field.type === 'password' && (
                                                            <input
                                                                type="password"
                                                                value={form[field.name] ?? ''}
                                                                onChange={(event) => handleFieldChange(field, event.target.value)}
                                                                placeholder={editingInstanceId ? '留空则保持不变' : (field.description || `请输入${field.label || field.name}`)}
                                                                autoComplete="new-password"
                                                            />
                                                        )}

                                                        {field.type === 'enum' && (
                                                            <select
                                                                value={form[field.name] ?? ''}
                                                                onChange={(event) => handleFieldChange(field, event.target.value)}
                                                            >
                                                                <option
                                                                    value="">请选择{field.label || field.name}</option>
                                                                {(field.enum_options || []).map((option) => {
                                                                    const {value, color} = normalizeEnumOption(option);
                                                                    return (
                                                                        <option key={value}
                                                                                value={value}>{value}</option>
                                                                    );
                                                                })}
                                                            </select>
                                                        )}
                                                        {field.type === 'enum' && form[field.name] && (
                                                            <div style={{marginTop: 4}}>
                                                                {(() => {
                                                                    const opt = (field.enum_options || []).find(
                                                                        (o) => normalizeEnumOption(o).value === form[field.name]
                                                                    );
                                                                    const {color} = normalizeEnumOption(opt || form[field.name]);
                                                                    return (
                                                                        <span style={{
                                                                            display: 'inline-flex',
                                                                            alignItems: 'center',
                                                                            gap: 4,
                                                                            padding: '1px 10px',
                                                                            borderRadius: 999,
                                                                            fontSize: 12,
                                                                            fontWeight: 500,
                                                                            background: color + '18',
                                                                            color: color,
                                                                            border: '1px solid ' + color + '30',
                                                                        }}>
                                                                    <span style={{
                                                                        width: 8, height: 8, borderRadius: '50%',
                                                                        background: color, flexShrink: 0,
                                                                    }}/>
                                                                            {form[field.name]}
                                                                </span>
                                                                    );
                                                                })()}
                                                            </div>
                                                        )}

                                                        {field.type === 'struct' && (
                                                            <textarea
                                                                value={form[field.name] ?? '[]'}
                                                                rows={6}
                                                                className="task-json-input"
                                                                onChange={(event) => handleFieldChange(field, event.target.value)}
                                                                placeholder="请输入合法 JSON 数组"
                                                            />
                                                        )}

                                                        {field.type === 'array' && (
                                                            <textarea
                                                                value={form[field.name] ?? '[]'}
                                                                rows={6}
                                                                className="task-json-input"
                                                                onChange={(event) => handleFieldChange(field, event.target.value)}
                                                                placeholder='请输入 JSON 数组，如 ["item1", "item2"]'
                                                            />
                                                        )}

                                                        {field.type === 'relation' && field.relation?.auto_generated && (
                                                            <div className="model-instance-relation-input-wrap">
                                                                <div className="form-hint" style={{marginBottom: 6}}>
                                                                    由关联模型自动生成；在这里选择目标数据，会同步写回关联模型的对应字段。
                                                                </div>
                                                                {multiRelation ? (
                                                                    <RelationMultiDropdown
                                                                        value={Array.isArray(form[field.name]) ? form[field.name] : []}
                                                                        options={relationOptions}
                                                                        field={field}
                                                                        onChange={(values) => handleFieldChange(field, values)}
                                                                        disabled={relationLoading || !relationTargetModelId}
                                                                        loading={relationLoading}
                                                                    />
                                                                ) : (
                                                                    <RelationSingleDropdown
                                                                        value={form[field.name] ?? ''}
                                                                        options={relationOptions}
                                                                        field={field}
                                                                        onChange={(val) => handleFieldChange(field, val)}
                                                                        disabled={relationLoading || !relationTargetModelId}
                                                                        loading={relationLoading}
                                                                    />
                                                                )}
                                                                <div className="form-hint model-instance-relation-hint">
                                                                    {relationLoading
                                                                        ? '正在加载关联模型数据...'
                                                                        : relationOptions.length > 0
                                                                            ? `可选 ${relationOptions.length} 条关联数据`
                                                                            : '暂无可绑定的关联数据'}
                                                                </div>
                                                                {editingInstanceId && (() => {
                                                                    const sourceModelId = field.relation.source_model_id;
                                                                    const relItems = inverseRelations.filter((r) =>
                                                                        (sourceModelId ? r.source_model_id === sourceModelId : true) &&
                                                                        r.source_field_name === field.relation.source_field_name
                                                                    );
                                                                    if (relItems.length === 0) {
                                                                        return null;
                                                                    }
                                                                    return (
                                                                        <div className="inverse-relation-list" style={{marginTop: 6}}>
                                                                            <div className="form-hint" style={{marginBottom: 4}}>对端已建立的关联：</div>
                                                                            {relItems.map((r, idx) => (
                                                                                <div key={idx} className="inverse-relation-item">
                                                                                    {r.source_instance_label}
                                                                                </div>
                                                                            ))}
                                                                        </div>
                                                                    );
                                                                })()}
                                                            </div>
                                                        )}

                                                        {field.type === 'relation' && !field.relation?.auto_generated && (
                                                            <div className="model-instance-relation-input-wrap">
                                                                {multiRelation ? (
                                                                    <RelationMultiDropdown
                                                                        value={Array.isArray(form[field.name]) ? form[field.name] : []}
                                                                        options={relationOptions}
                                                                        field={field}
                                                                        onChange={(values) => handleFieldChange(field, values)}
                                                                        disabled={relationLoading || !relationTargetModelId}
                                                                        loading={relationLoading}
                                                                    />
                                                                ) : (
                                                                    <RelationSingleDropdown
                                                                        value={form[field.name] ?? ''}
                                                                        options={relationOptions}
                                                                        field={field}
                                                                        onChange={(val) => handleFieldChange(field, val)}
                                                                        disabled={relationLoading || !relationTargetModelId}
                                                                        loading={relationLoading}
                                                                    />
                                                                )}
                                                                <div className="form-hint model-instance-relation-hint">
                                                                    {relationLoading
                                                                        ? '正在加载关联模型数据...'
                                                                        : relationOptions.length > 0
                                                                            ? `可选 ${relationOptions.length} 条关联数据`
                                                                            : '暂无可绑定的关联数据'}
                                                                </div>
                                                            </div>
                                                        )}

                                                        {field.type === 'ip' && (
                                                            <input
                                                                type="text"
                                                                value={form[field.name] ?? ''}
                                                                onChange={(event) => handleFieldChange(field, event.target.value)}
                                                                placeholder={field.description || (field.ip_version === 'ipv6' ? `请输入${field.label || field.name}，如 2001:db8::1` : `请输入${field.label || field.name}，如 192.168.1.1`)}
                                                            />
                                                        )}

                                                        {field.type === 'file' && (
                                                            <ModelFileFieldInput
                                                                modelId={selectedModel?.id}
                                                                field={field}
                                                                value={form[field.name]}
                                                                onChange={(val) => handleFieldChange(field, val)}
                                                                disabled={isSystemReadonlyField(field)}
                                                            />
                                                        )}

                                                        {(field.type === 'string' || field.type === 'date' || field.type === 'datetime') && (
                                                            field.ref_model?.model_id && field.ref_model?.field_name ? (
                                                                <div className="model-instance-ref-wrapper">
                                                                    {(() => {
                                                                        const refKey = `${field.name}_${field.ref_model.model_id}`;
                                                                        const refOptions = refModelOptionsMap[refKey] || [];
                                                                        const isRefLoading = loadingRefModelFields.includes(field.ref_model.model_id);
                                                                        const currentVal = form[field.name] ?? '';

                                                                        return (
                                                                            <>
                                                                                <RefModelSearchSelect
                                                                                    value={currentVal}
                                                                                    options={refOptions}
                                                                                    onChange={(val) => handleFieldChange(field, val)}
                                                                                    disabled={isSystemReadonlyField(field) || isRefLoading}
                                                                                    loading={isRefLoading}
                                                                                    placeholder={isRefLoading ? '正在加载引用数据...' : '-- 请选择引用值 --'}
                                                                                />
                                                                                <div
                                                                                    className="form-hint model-instance-relation-hint">
                                                                                    {isRefLoading
                                                                                        ? '正在获取目标模型数据...'
                                                                                        : refOptions.length > 0
                                                                                            ? `引用来源：${field.ref_model.model_name || field.ref_model.model_id} · ${field.ref_model.field_name} (可选 ${refOptions.length} 项)`
                                                                                            : `引用来源：${field.ref_model.model_name || field.ref_model.model_id} (暂无可用数据)`}
                                                                                </div>
                                                                            </>
                                                                        );
                                                                    })()}
                                                                </div>
                                                            ) : field.type === 'date' ? (
                                                                <DateTimePicker
                                                                    type="date"
                                                                    value={form[field.name] ?? ''}
                                                                    onChange={(val) => handleFieldChange(field, val)}
                                                                    disabled={isSystemReadonlyField(field)}
                                                                    placeholder={`请选择${field.label || field.name}`}
                                                                />
                                                            ) : field.type === 'datetime' && !isSystemReadonlyField(field) ? (
                                                                <DateTimePicker
                                                                    type="datetime"
                                                                    value={form[field.name] ?? ''}
                                                                    onChange={(val) => handleFieldChange(field, val)}
                                                                    placeholder={`请选择${field.label || field.name}`}
                                                                />
                                                            ) : (
                                                                <input
                                                                    type="text"
                                                                    value={isSystemReadonlyField(field) ? formatDateTime(form[field.name]) : (form[field.name] ?? '')}
                                                                    onChange={(event) => handleFieldChange(field, event.target.value)}
                                                                    placeholder={field.description || `请输入${field.label || field.name}`}
                                                                    disabled={isSystemReadonlyField(field)}
                                                                />
                                                            )
                                                        )}

                                                        {field.field_alert?.enabled && (
                                                            (() => {
                                                                const cfg = fieldAlerts[field.name];
                                                                const fieldValue = String(form[field.name] ?? '').trim();
                                                                const triggerType = cfg?.trigger_type || 'days';
                                                                const parseDT = (s) => {
                                                                    const m = String(s).replace('T', ' ').match(/^(\d{4})-(\d{2})-(\d{2})(?: (\d{2}):(\d{2})(?::(\d{2}))?)?/);
                                                                    if (!m) return null;
                                                                    const d = new Date(+m[1], +m[2] - 1, +m[3], +(m[4] || 0), +(m[5] || 0), +(m[6] || 0));
                                                                    return Number.isNaN(d.getTime()) ? null : d;
                                                                };
                                                                const fmtDT = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}:${String(d.getSeconds()).padStart(2, '0')}`;
                                                                let previewText = '';
                                                                if (cfg?.enabled) {
                                                                    if (triggerType === 'days') {
                                                                        const base = parseDT(fieldValue);
                                                                        if (base && !isSystemReadonlyField(field)) {
                                                                            previewText = `将触发于 ${fmtDT(new Date(base.getTime() - (Math.max(0, Number(cfg.days) || 0)) * 86400000))}`;
                                                                        }
                    } else {
                                                                        const t = parseDT(cfg.value || '');
                                                                        previewText = t ? `将触发于 ${fmtDT(t)}` : '请选择告警触发时间';
                                                                    }
                                                                }
                                                                return (
                                                                    <div style={{
                                                                        marginTop: 6,
                                                                        padding: '8px 10px',
                                                                        borderRadius: 8,
                                                                        border: '1px dashed var(--border-color, rgba(128,128,128,0.35))',
                                                                        fontSize: 12,
                                                                    }}>
                                                                        <label style={{
                                                                            display: 'flex',
                                                                            alignItems: 'center',
                                                                            gap: 6,
                                                                            cursor: 'pointer'
                                                                        }}>
                                                                            <input
                                                                                type="checkbox"
                                                                                checked={Boolean(cfg?.enabled)}
                                                                                onChange={(event) => handleFieldAlertChange(field.name, {enabled: event.target.checked})}
                                                                                style={{
                                                                                    width: 'auto',
                                                                                    margin: 0,
                                                                                    flexShrink: 0
                                                                                }}
                                                                            />
                                                                            <i className="bi bi-bell"/>
                                                                            到期提醒{field.field_alert.notify_config_ids?.length ? '' : '（模型未配置通知方式）'}
                                                                        </label>
                                                                        {cfg?.enabled && (
                                                                            <div style={{
                                                                                display: 'flex',
                                                                                flexWrap: 'wrap',
                                                                                gap: 8,
                                                                                alignItems: 'center',
                                                                                marginTop: 8
                                                                            }}>
                                                                                <select
                                                                                    value={triggerType}
                                                                                    onChange={(event) => handleFieldAlertChange(field.name, {trigger_type: event.target.value})}
                                                                                    style={{maxWidth: 140}}
                                                                                >
                                                                                    <option value="days">提前</option>
                                                                                    <option value="absolute">指定时间
                                                                                    </option>
                                                                                </select>
                                                                                {triggerType === 'days' ? (
                                                                                    <>
                                                                                        <input
                                                                                            type="number"
                                                                                            min="0"
                                                                                            value={cfg.days ?? 1}
                                                                                            disabled={isSystemReadonlyField(field)}
                                                                                            onChange={(event) => handleFieldAlertChange(field.name, {days: Math.max(0, Number(event.target.value) || 0)})}
                                                                                            style={{width: 76}}
                                                                                        />
                                                                                        <span>天提醒</span>
                                                                                    </>
                                                                                ) : (
                                                                                    <DateTimePicker
                                                                                        type={field.type === 'datetime' ? 'datetime' : 'date'}
                                                                                        value={cfg.value || ''}
                                                                                        onChange={(val) => handleFieldAlertChange(field.name, {value: val})}
                                                                                        placeholder="选择告警时间"
                                                                                    />
                                                                                )}
                                                                            </div>
                                                                        )}
                                                                        {cfg?.enabled && (
                                                                            <div
                                                                                style={{
                                                                                    display: 'flex',
                                                                                    flexWrap: 'wrap',
                                                                                    gap: 8,
                                                                                    alignItems: 'center',
                                                                                    marginTop: 8,
                                                                                    paddingTop: 8,
                                                                                    borderTop: '1px dashed var(--border-2)'
                                                                                }}>
                                                                                <label style={{
                                                                                    display: 'flex',
                                                                                    alignItems: 'center',
                                                                                    gap: 6,
                                                                                    cursor: 'pointer'
                                                                                }}>
                                                                                    <input
                                                                                        type="checkbox"
                                                                                        checked={Boolean(cfg.repeat_enabled)}
                                                                                        onChange={(event) => handleFieldAlertChange(field.name, {repeat_enabled: event.target.checked})}
                                                                                        style={{
                                                                                            width: 'auto',
                                                                                            margin: 0,
                                                                                            flexShrink: 0
                                                                                        }}
                                                                                    />
                                                                                    <i className="bi bi-arrow-repeat"/>
                                                                                    间隔重复发送
                                                                                </label>
                                                                            </div>
                                                                        )}
                                                                        {cfg?.enabled && cfg.repeat_enabled && (
                                                                            <div
                                                                                style={{
                                                                                    display: 'flex',
                                                                                    flexWrap: 'wrap',
                                                                                    gap: 8,
                                                                                    alignItems: 'center',
                                                                                    marginTop: 8
                                                                                }}>
                                                                                <span style={{fontSize: 12}}>每</span>
                                                                                <input
                                                                                    type="text"
                                                                                    inputMode="numeric"
                                                                                    value={cfg.repeat_interval ?? 1}
                                                                                    onChange={(event) => handleFieldAlertChange(field.name, {repeat_interval: event.target.value.replace(/\D/g, '')})}
                                                                                    style={{width: 76, height: 28, boxSizing: 'border-box', padding: '0 6px', border: '1px solid var(--border-2)', borderRadius: 6}}
                                                                                />
                                                                                <select
                                                                                    value={cfg.repeat_unit || 'day'}
                                                                                    onChange={(event) => handleFieldAlertChange(field.name, {repeat_unit: event.target.value})}
                                                                                    style={{maxWidth: 120, height: 28, boxSizing: 'border-box', padding: '0 6px', border: '1px solid var(--border-2)', borderRadius: 6}}
                                                                                >
                                                                                    <option value="hour">小时</option>
                                                                                    <option value="day">天</option>
                                                                                </select>
                                                                                <span style={{fontSize: 12}}>
                                                                                    再次提醒，共
                                                                                </span>
<input
                                                                                    type="text"
                                                                                    inputMode="numeric"
                                                                                    value={cfg.repeat_times ?? 1}
                                                                                    onChange={(event) => handleFieldAlertChange(field.name, {repeat_times: event.target.value.replace(/\D/g, '')})}
                                                                                    style={{width: 76, height: 28, boxSizing: 'border-box', padding: '0 6px', border: '1px solid var(--border-2)', borderRadius: 6}}
                                                                                />
                                                                                <span style={{fontSize: 12}}>次</span>
                                                                            </div>
                                                                        )}
                                                                        {cfg?.enabled && (
                                                                            <div className="form-hint"
                                                                                 style={{marginTop: 4}}>
                                                                                {!fieldValue || isSystemReadonlyField(field)
                                                                                    ? (triggerType === 'days' ? '填写该字段的值并保存后生效。' : '')
                                                                                    : previewText}
                                                                                {cfg.status === 'failed' && (
                                                                                    <span style={{
                                                                                        display: 'block',
                                                                                        color: '#ef4444',
                                                                                        marginTop: 2
                                                                                    }}>
                                                                                <i className="bi bi-exclamation-triangle-fill"
                                                                                   style={{marginRight: 4}}/>
                                                                                上次提醒发送失败{cfg.last_error ? `：${cfg.last_error}` : ''}
                                                                            </span>
                                                                                )}
                                                                                {cfg.status === 'sent' && (
                                                                                    <span style={{
                                                                                        display: 'block',
                                                                                        color: '#10b981',
                                                                                        marginTop: 2
                                                                                    }}>
                                                                                <i className="bi bi-check-circle-fill"
                                                                                   style={{marginRight: 4}}/>
                                                                                上次提醒已成功发送
                                                                            </span>
                                                                                )}
                                                                            </div>
                                                                        )}
                                                                    </div>
                                                                );
                                                            })()
                                                        )}

                                                        {isSystemReadonlyField(field) && (
                                                            <div className="form-hint">
                                                                {field.name === 'createTime' ? '创建时间由系统在首次入库时自动生成，后续不可修改。'
                                                                    : field.name === 'creator' ? '创建人由当前登录用户自动写入。'
                                                                        : field.name === 'maintainer' ? '维护人由系统自动记录，创建时记录创建人，修改数据时更新为当前用户。'
                                                                            : field.name === 'updated_at' ? '更新时间由系统在数据变更时自动更新。'
                                                                                : '创建时间由系统在数据入库时自动生成。'}
                                                            </div>
                                                        )}

                                                        {!editingInstanceId && isStatusField(field) && (
                                                            <div
                                                                className="form-hint">数据状态在新建入库时默认写入为“有效”。</div>
                                                        )}

                                                        <div
                                                            className={field.required || field.unique ? 'form-hint-error' : 'form-hint'}>
                                                            字段名：{field.name}
                                                            {field.required ? ' · 必填' : ''}
                                                            {field.unique ? ' · 唯一' : ''}
                                                        </div>
                                                    </div>
                                                );
                                            })}
                                        </div>
                                    </div>

                                    {editingInstanceId && (
                                        <div className="modal-section-inverse">
                                            <div className="modal-section-title modal-section-title-toggle"
                                                 onClick={() => setInverseCollapsed((v) => !v)}>
                                        <span>
                                            <i className={`bi ${inverseCollapsed ? 'bi-chevron-right' : 'bi-chevron-down'}`}
                                               style={{marginRight: 6, fontSize: 12}}/>
                                            关联信息
                                        </span>
                                                <span className="modal-section-toggle-extra">
                                            {inverseRelations.length > 0 && `${inverseRelations.length} 条`}
                                                    <i className={`bi ${inverseCollapsed ? 'bi-eye' : 'bi-eye-slash'}`}/>
                                        </span>
                                            </div>
                                            {!inverseCollapsed && (
                                                inverseLoading ? (
                                                    <div className="form-hint">正在加载关联数据...</div>
                                                ) : inverseRelations.length === 0 ? (
                                                    <div className="form-hint">暂无其他模型的数据关联到此实例</div>
                                                ) : (
                                                    <div className="inverse-relation-list">
                                                        {inverseRelations.map((rel, idx) => (
                                                            <div key={idx} className="inverse-relation-item">
                                                                <span
                                                                    className="inverse-relation-model">{rel.source_model_name}</span>
                                                                <span className="inverse-relation-sep">·</span>
                                                                <span
                                                                    className="inverse-relation-field">{rel.source_field_label || rel.source_field_name}</span>
                                                                <span className="inverse-relation-sep">→</span>
                                                                <span
                                                                    className="inverse-relation-instance">{rel.source_instance_label}</span>
                                                            </div>
                                                        ))}
                                                    </div>
                                                )
                                            )}
                                        </div>
                                    )}

                                    <div className="modal-footer">
                                        <button className="btn" onClick={resetForm} disabled={submitting}>取消</button>
                                        <button className="btn" onClick={handleSubmit} disabled={submitting}>
                                            <i className="bi bi-pencil-square"/> {submitting ? '保存中...' : '保存实例'}
                                        </button>
                                    </div>
                                </div>
                            </div>
                        )}

                        {showBatchEditModal && (
                            <ModelInstanceBatchEditModal
                                modelName={selectedModel?.name}
                                selectedCount={selectedInstanceIds.length}
                                fields={batchEditableFields}
                                selectedFieldName={batchEditField}
                                onSelectField={handleBatchEditSelectField}
                                values={batchEditValues}
                                onChangeValue={handleBatchEditFieldChange}
                                relationOptionsMap={relationOptionsMap}
                                loadingRelationFields={loadingRelationFields}
                                refModelOptionsMap={refModelOptionsMap}
                                loadingRefModelFields={loadingRefModelFields}
                                submitting={batchEditing}
                                progress={batchEditProgress}
                                onClose={closeBatchEditModal}
                                onSubmit={handleSubmitBatchEdit}
                            />
                        )}

                        {showValidityWhitelistModal && (
                            <ModelInstanceValidityWhitelistModal
                                modelName={selectedModel?.name}
                                selectedCount={selectedInstanceIds.length}
                                items={validityWhitelistItems}
                                loading={validityWhitelistLoading}
                                submitting={validityWhitelistSubmitting}
                                onClose={closeValidityWhitelistModal}
                                onAddSelected={handleAddSelectedToWhitelist}
                                onRemove={handleRemoveFromValidityWhitelist}
                            />
                        )}

                        {expandedJson && (
                            <div className="modal-overlay" onClick={handleCloseExpandJson}>
                                <div className="modal-box json-expand-modal"
                                     onClick={(event) => event.stopPropagation()}>
                                    <div className="modal-accent"/>
                                    <div className="modal-header">
                                        <div className="modal-title-group">
                                            <span className="modal-icon"><i className="bi bi-card-list"/></span>
                                            <div>
                                                <h3 className="modal-title">{expandedJson.field}</h3>
                                                <div className="modal-subtitle">完整字段内容</div>
                                            </div>
                                        </div>
                                        <button className="modal-close" onClick={handleCloseExpandJson}>✕</button>
                                    </div>
                                    <div className="modal-body json-expand-body">
                                        <pre
                                            className="json-expand-content">{typeof expandedJson.value === 'string' ? expandedJson.value : JSON.stringify(expandedJson.value, null, 2)}</pre>
                                    </div>
                                    <div className="modal-footer">
                                        <button className="btn" onClick={() => {
                                            const text = typeof expandedJson.value === 'string' ? expandedJson.value : JSON.stringify(expandedJson.value, null, 2);
                                            navigator.clipboard.writeText(text).then(() => {
                                                setJsonCopied(true);
                                                setTimeout(() => setJsonCopied(false), 1500);
                                            });
                                        }}>{jsonCopied ? '已复制' :
                                            <span><i className="bi bi-clipboard"/> 复制内容</span>}</button>
                                        <button className="btn" onClick={handleCloseExpandJson}>关闭</button>
                                    </div>
                                </div>
                            </div>
                        )}

                        {showExportToModel && selectedModel && (
                            <div className="modal-overlay" onClick={closeExportToModel}>
                                <div className="modal-box"
                                     style={{width: 760, maxWidth: 'calc(100vw - 48px)', maxHeight: '85vh', display: 'flex', flexDirection: 'column'}}
                                     onClick={(e) => e.stopPropagation()}>
                                    <div className="modal-accent"/>
                                    <div className="modal-header">
                                        <div className="modal-title-group">
                                            <span className="modal-icon"><i className="bi bi-box-arrow-right"/></span>
                                            <div>
                                                <h3 className="modal-title">导出到模型</h3>
                                                <div className="modal-subtitle">将「{selectedModel.name}」的数据按字段映射写入目标模型</div>
                                            </div>
                                        </div>
                                        <button className="modal-close" onClick={closeExportToModel}>✕</button>
                                    </div>
                                    <div className="modal-body" style={{flex: 1, overflow: 'auto', padding: '16px 24px'}}>
                                        <div style={{
                                            marginBottom: 16, padding: '10px 12px', borderRadius: 6,
                                            border: '1px solid var(--border-2, var(--border))',
                                            background: 'var(--surface-2, var(--surface))', fontSize: 13
                                        }}>
                                            <div style={{color: 'var(--text-2)', marginBottom: 4}}>
                                                <i className="bi bi-funnel" style={{marginRight: 6}}/>
                                                导出范围：{exportToModelScope.hasFilter ? '当前搜索 / 高级查询结果' : '全部数据'}
                                            </div>
                                            <div style={{color: 'var(--text)'}}>
                                                {exportToModelScope.text} · 命中 <strong>{exportToModelScope.total}</strong> 条
                                            </div>
                                            <div style={{color: 'var(--text-3)', fontSize: 12, marginTop: 4}}>
                                                将导出全部命中结果（不限当前页），仅导出做了字段映射的列。
                                            </div>
                                        </div>
                                        <div style={{marginBottom: 16}}>
                                            <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 8, color: 'var(--text-2)'}}>目标模型</label>
                                            <select
                                                className="export-to-model-select"
                                                value={exportToTargetModelId}
                                                onChange={(e) => setExportToTargetModelId(e.target.value)}
                                            >
                                                <option value="">请选择目标模型</option>
                                                {models.filter(m => m.id !== selectedModel.id && !m.is_hidden).map(m => (
                                                    <option key={m.id} value={m.id}>{m.name}</option>
                                                ))}
                                            </select>
                                        </div>
                                        {exportToTargetModelId ? (
                                            <>
                                                <div style={{fontSize: 13, fontWeight: 500, marginBottom: 8, color: 'var(--text-2)'}}>
                                                    字段映射（本模型字段 → 目标模型字段）
                                                </div>
                                                {exportTargetUniqueFields.length > 0 && (
                                                    <div style={{
                                                        marginBottom: 10, padding: '8px 10px', borderRadius: 6, fontSize: 12,
                                                        border: `1px solid ${exportUnmappedUniqueFields.length > 0 ? 'var(--danger, #ef4444)' : 'var(--border-2, var(--border))'}`,
                                                        background: exportUnmappedUniqueFields.length > 0 ? 'rgba(239,68,68,0.08)' : 'var(--surface-2, var(--surface))',
                                                        color: exportUnmappedUniqueFields.length > 0 ? 'var(--danger, #ef4444)' : 'var(--text-2)',
                                                    }}>
                                                        <i className="bi bi-info-circle" style={{marginRight: 6}}/>
                                                        联合唯一字段【{exportTargetUniqueFields.map(f => f.label || f.name).join(' + ')}】必须全部映射且每行都有值，
                                                        后端据此判断"更新还是新建"。
                                                        {exportUnmappedUniqueFields.length > 0 && (
                                                            <strong> 当前未映射：{exportUnmappedUniqueFields.map(f => f.label || f.name).join('、')}</strong>
                                                        )}
                                                    </div>
                                                )}
                                                {exportToSourceFields.length === 0 ? (
                                                    <div style={{color: 'var(--text-3)', fontSize: 13}}>当前模型没有可映射的业务字段</div>
                                                ) : (
                                                    <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 13}}>
                                                        <thead>
                                                            <tr style={{borderBottom: '1px solid var(--border)'}}>
                                                                <th style={{textAlign: 'left', padding: '6px 8px'}}>本模型字段</th>
                                                                <th style={{textAlign: 'left', padding: '6px 8px'}}>目标模型字段</th>
                                                                <th style={{textAlign: 'left', padding: '6px 8px', width: 70}}>状态</th>
                                                            </tr>
                                                        </thead>
                                                        <tbody>
                                                            {exportToSourceFields.map((source) => {
                                                                const mapped = exportToMapping[source.name] || '';
                                                                return (
                                                                    <tr key={source.name} style={{borderBottom: '1px solid var(--border-2, #e5e7eb)'}}>
                                                                        <td style={{padding: '6px 8px'}}>
                                                                            {source.label || source.name}
                                                                            <span style={{color: 'var(--text-3)', marginLeft: 6}}>({source.name})</span>
                                                                        </td>
                                                                        <td style={{padding: '6px 8px'}}>
                                                                            <ExportTargetFieldSelect
                                                                                value={mapped}
                                                                                fields={exportToTargetFields}
                                                                                onChange={(next) => setExportToMapping(prev => ({...prev, [source.name]: next}))}
                                                                            />
                                                                        </td>
                                                                        <td style={{padding: '6px 8px', color: mapped ? 'var(--success, #16a34a)' : 'var(--text-3)'}}>
                                                                            {mapped ? '已映射' : '跳过'}
                                                                        </td>
                                                                    </tr>
                                                                );
                                                            })}
                                                        </tbody>
                                                    </table>
                                                )}
                                                <div style={{marginTop: 10, fontSize: 12, color: 'var(--text-3)'}}>
                                                    系统字段（数据状态、创建人、创建时间、更新时间、维护人）不会展示，由系统自动填充。
                                                </div>
                                            </>
                                        ) : (
                                            <div style={{color: 'var(--text-3)', fontSize: 13}}>请先选择目标模型，再配置字段映射。</div>
                                        )}
                                    </div>
                                    {exportToModelResult && (
                                        <div style={{
                                            borderTop: '1px solid var(--border)',
                                            padding: '12px 24px',
                                            maxHeight: '38vh',
                                            overflow: 'auto',
                                            fontSize: 13,
                                            background: 'var(--surface-2, var(--surface))',
                                        }}>
                                            {exportToModelResult.scopeMismatch && (
                                                <div style={{
                                                    marginBottom: 8, padding: '8px 10px', borderRadius: 6,
                                                    border: '1px solid var(--warning, #f59e0b)',
                                                    color: 'var(--warning, #f59e0b)',
                                                }}>
                                                    <i className="bi bi-exclamation-triangle" style={{marginRight: 6}}/>
                                                    {exportToModelResult.scopeMismatch}
                                                </div>
                                            )}
                                            {exportToModelResult.kind === 'pending' ? (
                                                <div style={{color: 'var(--text)'}}>
                                                    已提交审批：{exportToModelResult.approvalCount} 条数据写入「{exportToModelResult.targetName}」等待审批
                                                </div>
                                            ) : (
                                                <>
                                                    <div style={{marginBottom: 8, color: 'var(--text)', fontWeight: 500}}>
                                                        导出到「{exportToModelResult.targetName}」完成：共 {exportToModelResult.total} 条，
                                                        新建 <span style={{color: 'var(--success, #10b981)'}}>{exportToModelResult.successCount}</span> 条，
                                                        更新 <span style={{color: 'var(--success, #10b981)'}}>{exportToModelResult.updateCount}</span> 条，
                                                        失败 <span style={{color: exportToModelResult.failCount > 0 ? 'var(--danger, #ef4444)' : 'var(--text)'}}>{exportToModelResult.failCount}</span> 条，
                                                        关联警告 <span style={{color: exportToModelResult.warnCount > 0 ? 'var(--warning, #f59e0b)' : 'var(--text)'}}>{exportToModelResult.warnCount}</span> 条
                                                    </div>
                                                    {exportToModelResult.failCount === 0 && exportToModelResult.warnCount === 0 ? (
                                                        <div style={{color: 'var(--text-3)', fontSize: 12}}>
                                                            全部数据处理成功，没有失败或警告。{exportToModelResult.updateCount === 0 && exportToModelResult.total > 0
                                                                ? ' 本次全部为新建：目标模型的唯一字段未映射或源数据唯一值都不存在，重复导出会继续新建。' : ''}
                                                        </div>
                                                    ) : (
                                                        <>
                                                            {exportToModelResult.errors.length > 0 && (
                                                                <div style={{marginBottom: 8}}>
                                                                    <div style={{color: 'var(--danger, #ef4444)', marginBottom: 4}}>失败原因（共 {exportToModelResult.failCount} 条，按原因归并）：</div>
                                                                    <ul style={{margin: 0, paddingLeft: 18, color: 'var(--text)'}}>
                                                                        {exportToModelResult.errors.map((e, i) => (
                                                                            <li key={`err-${i}`} style={{marginBottom: 2}}>
                                                                                <strong>{e.message}</strong>（{e.count} 条）· 行号 {e.indexesText}{e.count > 10 ? ' 等' : ''}
                                                                            </li>
                                                                        ))}
                                                                    </ul>
                                                                </div>
                                                            )}
                                                            {exportToModelResult.warns.length > 0 && (
                                                                <div>
                                                                    <div style={{color: 'var(--warning, #f59e0b)', marginBottom: 4}}>关联警告（数据已入库，以下关联值未匹配到目标实例，已留空）：</div>
                                                                    <ul style={{margin: 0, paddingLeft: 18, color: 'var(--text)'}}>
                                                                        {exportToModelResult.warns.map((w, i) => (
                                                                            <li key={`warn-${i}`} style={{marginBottom: 2}}>
                                                                                <strong>{w.message}</strong>（{w.count} 条）· 行号 {w.indexesText}{w.count > 10 ? ' 等' : ''}
                                                                            </li>
                                                                        ))}
                                                                    </ul>
                                                                </div>
                                                            )}
                                                        </>
                                                    )}
                                                </>
                                            )}
                                        </div>
                                    )}
                                    <div className="modal-footer">
                                        <button className="btn" onClick={closeExportToModel} disabled={exportingToModel}>{exportToModelResult ? '关闭' : '取消'}</button>
                                        <button className="btn" onClick={handleExportToModel} disabled={!exportToTargetModelId || exportingToModel || exportToSourceFields.length === 0}>
                                            <i className="bi bi-box-arrow-right"/> {exportingToModel ? '导出中...' : '确认导出'}
                                        </button>
                                    </div>
                                </div>
                            </div>
                        )}
                        {showImportModal && (
                            <div className="modal-overlay" onClick={resetImportState}>
                                <div className="modal-box"
                                     style={{width: 900, maxWidth: 'calc(100vw - 48px)', maxHeight: '85vh', display: 'flex', flexDirection: 'column'}}
                                     onClick={(e) => e.stopPropagation()}>
                                    <div className="modal-accent"/>
                                    <div className="modal-header">
                                        <div className="modal-title-group">
                                            <span className="modal-icon"><i className="bi bi-upload"/></span>
                                            <div>
                                                <h3 className="modal-title">手动导入</h3>
                                                <div className="modal-subtitle">从导出模版编辑的 Excel 文件导入数据
                                                </div>
                                            </div>
                                        </div>
                                         <button className="modal-close" onClick={resetImportState}>✕
                                         </button>
                                     </div>
                                     <div className="modal-body"
                                          style={{flex: 1, overflow: 'auto', padding: '16px 24px'}}>
                                        <div style={{marginBottom: 16}}>
                                            <label style={{
                                                display: 'block',
                                                fontSize: 13,
                                                fontWeight: 500,
                                                marginBottom: 8,
                                                color: 'var(--text-2)'
                                            }}>导入方式</label>
                                            <div style={{display: 'flex', gap: 8}}>
                                                {[
                                                    {key: 'single', label: '单个文件导入', desc: '只导入当前模型的数据；关联值匹配不到时该行导入失败'},
                                                    {key: 'multi', label: '多个文件导入', desc: '一次导入多个模型的数据；按关联依赖排序，跨模型关联自动回填'},
                                                ].map(opt => (
                                                    <button key={opt.key} className="btn" type="button"
                                                            onClick={() => {
                                                                if (importMode === opt.key) return;
                                                                setImportMode(opt.key);
                                                                setImportErrors([]);
                                                                setImportWarnings([]);
                                                            }}
                                                            title={opt.desc}
                                                            style={{
                                                                border: `1px solid ${importMode === opt.key ? 'var(--primary, #3b82f6)' : 'var(--border, #d1d5db)'}`,
                                                                background: importMode === opt.key ? 'rgba(59, 130, 246, 0.1)' : 'transparent',
                                                                color: importMode === opt.key ? 'var(--primary, #3b82f6)' : 'var(--text-2)',
                                                                fontWeight: importMode === opt.key ? 600 : 400,
                                                            }}>
                                                        {opt.label}
                                                    </button>
                                                ))}
                                            </div>
                                            <div style={{fontSize: 12, color: 'var(--text-3)', marginTop: 6}}>
                                                {importMode === 'single'
                                                    ? '导入当前选中模型的数据，文件表头按当前模型的字段匹配；导出文件的第一列「实例ID」会作为关联锚点保留。'
                                                    : '可同时选择多个模型导出的 Excel 文件，按文件名自动识别每个文件属于哪个模型（可手工改）；模型之间的相互引用在同一次导入里解析。'}
                                            </div>
                                        </div>
                                        {importWarnings.length > 0 && (
                                            <div style={{
                                                marginBottom: 16,
                                                padding: 12,
                                                background: 'rgba(245,158,11,0.08)',
                                                borderRadius: 8,
                                                border: '1px solid rgba(245,158,11,0.25)'
                                            }}>
                                                <div style={{
                                                    fontSize: 13,
                                                    fontWeight: 600,
                                                    color: '#d97706',
                                                    marginBottom: 4
                                                }}>关联警告（{importWarnings.length} 条，数据已导入，关联留空）
                                                </div>
                                                <div style={{maxHeight: 160, overflowY: 'auto'}}>
                                                    {importWarnings.map((w, i) => (
                                                        <div key={i} style={{
                                                            fontSize: 12,
                                                            color: '#b45309',
                                                            marginBottom: 2,
                                                            wordBreak: 'break-all'
                                                        }}>{w}</div>
                                                    ))}
                                                </div>
                                            </div>
                                        )}
                                        {importErrors.length > 0 && (
                                            <>
                                                <div style={{
                                                    marginBottom: 8,
                                                    padding: '8px 12px',
                                                    fontSize: 13,
                                                    fontWeight: 600,
                                                    color: '#ef4444',
                                                    background: 'rgba(239,68,68,0.06)',
                                                    borderRadius: 8,
                                                    wordBreak: 'break-all'
                                                }}>{importErrors[0]}
                                                </div>
                                                <div style={{
                                                    marginBottom: 16,
                                                    padding: 12,
                                                    background: 'rgba(239,68,68,0.08)',
                                                    borderRadius: 8,
                                                    border: '1px solid rgba(239,68,68,0.2)'
                                                }}>
                                                    <div style={{
                                                        fontSize: 13,
                                                        fontWeight: 600,
                                                        color: '#ef4444',
                                                        marginBottom: 4
                                                    }}>失败详情
                                                    </div>
                                                    <div style={{maxHeight: 300, overflowY: 'auto'}}>
                                                        {importErrors.slice(1).map((err, i) => (
                                                            <div key={i} style={{
                                                                fontSize: 12,
                                                                color: '#ef4444',
                                                                marginBottom: 2,
                                                                wordBreak: 'break-all'
                                                            }}>{err}</div>
                                                        ))}
                                                    </div>
                                                </div>
                                            </>
                                        )}
                                        <div style={{marginBottom: 16}}>
                                             <label style={{
                                                 display: 'block',
                                                 fontSize: 13,
                                                 fontWeight: 500,
                                                 marginBottom: 8,
                                                 color: 'var(--text-2)'
                                             }}>
                                                 {importMode === 'multi' ? '选择或拖拽多个 Excel 文件（.xlsx / .xls）' : '选择或拖拽 Excel 文件（.xlsx / .xls）'}
                                             </label>
                                             <div
                                                 onDragOver={(e) => {
                                                     e.preventDefault();
                                                     e.stopPropagation();
                                                     setImportDragging(true);
                                                 }}
                                                 onDragEnter={(e) => {
                                                     e.preventDefault();
                                                     e.stopPropagation();
                                                     setImportDragging(true);
                                                 }}
                                                 onDragLeave={(e) => {
                                                     e.preventDefault();
                                                     e.stopPropagation();
                                                     setImportDragging(false);
                                                 }}
                                                 onDrop={(e) => {
                                                     e.preventDefault();
                                                     e.stopPropagation();
                                                     setImportDragging(false);
                                                     const files = e.dataTransfer?.files;
                                                     if (!files || files.length === 0) return;
                                                     if (importMode === 'multi') {
                                                         addMultiImportFiles(files);
                                                     } else if (files[0]) {
                                                         processImportFile(files[0]);
                                                     }
                                                 }}
                                                 onClick={() => {
                                                     const fileInput = document.getElementById(importMode === 'multi' ? 'instance-excel-files-input' : 'instance-excel-file-input');
                                                     if (fileInput) fileInput.click();
                                                 }}
                                                 style={{
                                                     border: `2px dashed ${importDragging ? 'var(--primary, #3b82f6)' : 'var(--border, #d1d5db)'}`,
                                                     backgroundColor: importDragging ? 'rgba(59, 130, 246, 0.08)' : 'var(--surface-2, rgba(128,128,128,0.04))',
                                                     borderRadius: 8,
                                                     padding: '24px 16px',
                                                     textAlign: 'center',
                                                     cursor: 'pointer',
                                                     transition: 'all 0.2s ease',
                                                     display: 'flex',
                                                     flexDirection: 'column',
                                                     alignItems: 'center',
                                                     justifyContent: 'center',
                                                     gap: 8
                                                 }}
                                             >
                                                 <i className="bi bi-cloud-arrow-up" style={{
                                                     fontSize: 32,
                                                     color: importDragging ? 'var(--primary, #3b82f6)' : 'var(--text-3, #9ca3af)'
                                                 }}/>
                                                 <div style={{fontSize: 14, fontWeight: 500, color: 'var(--text-1)'}}>
                                                     {importDragging ? '释放文件以开始解析' : (importMode === 'multi' ? '点击或将多个 Excel 文件拖拽到此处' : '点击或将 Excel 文件拖拽到此处')}
                                                 </div>
                                                 <div style={{fontSize: 12, color: 'var(--text-3)'}}>
                                                     {importMode === 'multi' ? '支持 .xlsx / .xls 格式，可一次选择多个文件' : '支持 .xlsx / .xls 格式'}
                                                 </div>
                                                 {importMode === 'single' && importFile && (
                                                     <div style={{
                                                         marginTop: 4,
                                                         display: 'inline-flex',
                                                         alignItems: 'center',
                                                         gap: 6,
                                                         padding: '4px 10px',
                                                         borderRadius: 4,
                                                         background: 'rgba(59, 130, 246, 0.1)',
                                                         color: 'var(--primary, #3b82f6)',
                                                         fontSize: 12,
                                                         fontWeight: 500
                                                     }}>
                                                         <i className="bi bi-file-earmark-excel"/>
                                                         <span>已选择: {importFile.name}</span>
                                                     </div>
                                                 )}
                                                 <input
                                                     id="instance-excel-file-input"
                                                     type="file"
                                                     accept=".xlsx,.xls"
                                                     onChange={handleImportFile}
                                                     style={{display: 'none'}}
                                                 />
                                                 <input
                                                     id="instance-excel-files-input"
                                                     type="file"
                                                     accept=".xlsx,.xls"
                                                     multiple
                                                     onChange={handleImportMultiFiles}
                                                     style={{display: 'none'}}
                                                 />
                                             </div>
                                         </div>
                                        {importMode === 'multi' && multiFiles.length > 0 && (
                                            <div style={{marginBottom: 16}}>
                                                <div style={{
                                                    fontSize: 13,
                                                    fontWeight: 500,
                                                    marginBottom: 6,
                                                    color: 'var(--text-2)'
                                                }}>已选文件（{multiFiles.length}）
                                                </div>
                                                <div style={{
                                                    display: 'flex',
                                                    flexDirection: 'column',
                                                    gap: 8,
                                                    maxHeight: 280,
                                                    overflowY: 'auto'
                                                }}>
                                                    {multiFiles.map((f) => {
                                                        const ok = !!f.modelId && !!f.preview && f.preview.total > 0;
                                                        const color = ok ? '#22c55e' : (f.preview ? '#d97706' : '#ef4444');
                                                        return (
                                                            <div key={f.key} style={{
                                                                border: '1px solid var(--border-2)',
                                                                borderRadius: 6,
                                                                padding: '8px 12px',
                                                                background: 'var(--surface-2)'
                                                            }}>
                                                                <div style={{
                                                                    display: 'flex',
                                                                    alignItems: 'center',
                                                                    gap: 8,
                                                                    flexWrap: 'wrap'
                                                                }}>
                                                                    <i className="bi bi-file-earmark-excel" style={{color: 'var(--text-3)'}}/>
                                                                    <span style={{
                                                                        fontSize: 13,
                                                                        fontWeight: 600,
                                                                        color: 'var(--text-1)',
                                                                        wordBreak: 'break-all'
                                                                    }}>{f.file.name}</span>
                                                                    <select
                                                                        className="multi-import-model-select"
                                                                        value={f.modelId || ''}
                                                                        onChange={(e) => changeMultiFileModel(f.key, e.target.value)}>
                                                                        <option value="">选择模型…</option>
                                                                        {models.filter(m => !m.is_hidden).map(m => (
                                                                            <option key={m.id} value={m.id}>{m.name}</option>
                                                                        ))}
                                                                    </select>
                                                                    <span style={{
                                                                        fontSize: 12,
                                                                        fontWeight: 600,
                                                                        color,
                                                                        whiteSpace: 'nowrap'
                                                                    }}>{f.status}</span>
                                                                    <button className="btn" type="button"
                                                                            style={{padding: '2px 8px', fontSize: 12}}
                                                                            onClick={() => removeMultiFile(f.key)}>移除
                                                                    </button>
                                                                </div>
                                                                {f.error && (
                                                                    <div style={{
                                                                        marginTop: 4,
                                                                        fontSize: 12,
                                                                        color: '#ef4444',
                                                                        wordBreak: 'break-all'
                                                                    }}>{f.error}</div>
                                                                )}
                                                                {f.preview && f.preview.total > 0 && (
                                                                    <div style={{
                                                                        marginTop: 4,
                                                                        fontSize: 12,
                                                                        color: 'var(--text-3)'
                                                                    }}>
                                                                        共 {f.preview.total} 行 · {f.preview.headers.length} 列
                                                                        {f.preview.errorCount > 0 ? ` · ${f.preview.errorCount} 行必填缺失（不导入）` : ''}
                                                                    </div>
                                                                )}
                                                            </div>
                                                        );
                                                    })}
                                                </div>
                                            </div>
                                        )}
                                        {importMode === 'single' && importPreview && (
                                            <div style={{marginBottom: 16}}>
                                                <div style={{
                                                    fontSize: 13,
                                                    fontWeight: 500,
                                                    marginBottom: 6,
                                                    color: 'var(--text-2)'
                                                }}>
                                                    数据预览（共 {importPreview.total} 行{importPreview.errorCount > 0 ? `，${importPreview.errorCount} 行有必填字段缺失` : ''}）
                                                </div>
                                                <div style={{
                                                    overflow: 'auto',
                                                    maxHeight: 320,
                                                    border: '1px solid var(--border)',
                                                    borderRadius: 8
                                                }}>
                                                    <table style={{
                                                        width: '100%',
                                                        borderCollapse: 'collapse',
                                                        fontSize: 12
                                                    }}>
                                                        <thead>
                                                        <tr>
                                                            <th style={{
                                                                padding: '6px 8px',
                                                                textAlign: 'left',
                                                                borderBottom: '1px solid var(--border)',
                                                                background: 'var(--surface-2)',
                                                                color: 'var(--text-2)',
                                                                position: 'sticky',
                                                                top: 0
                                                            }}>#
                                                            </th>
                                                            {importPreview.headers.map((h, i) => (
                                                                <th key={i} style={{
                                                                    padding: '6px 8px',
                                                                    textAlign: 'left',
                                                                    borderBottom: '1px solid var(--border)',
                                                                    background: 'var(--surface-2)',
                                                                    color: 'var(--text-2)',
                                                                    whiteSpace: 'nowrap',
                                                                    position: 'sticky',
                                                                    top: 0
                                                                }}>{h}</th>
                                                            ))}
                                                        </tr>
                                                        </thead>
                                                        <tbody>
                                                        {importPreview.parsed.slice(0, 50).map((item, ri) => (
                                                            <tr key={ri}
                                                                style={{background: item.hasError ? 'rgba(239,68,68,0.06)' : ri % 2 === 0 ? 'var(--surface)' : 'var(--surface-2)'}}>
                                                                <td style={{
                                                                    padding: '4px 8px',
                                                                    borderBottom: '1px solid var(--border-2)',
                                                                    color: 'var(--text-3)'
                                                                }}>{item.rowIndex}</td>
                                                                {importPreview.headers.map((h, ci) => {
                                                                    const field = importPreview.fieldMap[h];
                                                                    const val = field ? (item.data[field.name] ?? '') : '';
                                                                    return <td key={ci} style={{
                                                                        padding: '4px 8px',
                                                                        borderBottom: '1px solid var(--border-2)',
                                                                        maxWidth: 200,
                                                                        overflow: 'hidden',
                                                                        textOverflow: 'ellipsis',
                                                                        whiteSpace: 'nowrap'
                                                                    }} title={String(val)}>{String(val)}</td>;
                                                                })}
                                                            </tr>
                                                        ))}
                                                        </tbody>
                                                    </table>
                                                    {importPreview.total > 50 && <div style={{
                                                        padding: '6px 8px',
                                                        fontSize: 12,
                                                        color: 'var(--text-3)',
                                                        textAlign: 'center'
                                                    }}>仅显示前 50 行...</div>}
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                    <div className="modal-footer">
                                        <button className="btn" onClick={resetImportState} disabled={!!importProgress}>取消</button>
                                        <button className="btn" onClick={handleConfirmImport} disabled={!!importProgress || (importMode === 'multi' ? !multiFiles.some(f => f.modelId && f.preview && f.preview.total > 0) : !importPreview)}>
                                            <i className="bi bi-upload"/> {importing ? '导入中...' : importMode === 'multi' ? `确认导入（${multiImportCount} 条）` : `确认导入${importPreview ? `（${importPreview.total - importPreview.errorCount} 条）` : ''}`}
                                        </button>
                                    </div>
                                </div>
                            </div>
                        )}

                        {relationWarnModal && (
                            <div className="modal-overlay" onClick={() => setRelationWarnModal(null)}>
                                <div className="modal-box"
                                     style={{width: 760, maxWidth: 'calc(100vw - 48px)', maxHeight: '80vh', display: 'flex', flexDirection: 'column'}}
                                     onClick={(e) => e.stopPropagation()}>
                                    <div className="modal-accent"/>
                                    <div className="modal-header">
                                        <div className="modal-title-group">
                                            <span className="modal-icon" style={{color: '#d97706'}}><i
                                                className="bi bi-exclamation-triangle"/></span>
                                            <div>
                                                <h3 className="modal-title">导入完成，有 {relationWarnModal.length} 条关联留空
                                                </h3>
                                                <div className="modal-subtitle">数据已正常导入，仅下列关联字段未匹配到目标实例
                                                </div>
                                            </div>
                                        </div>
                                        <button className="modal-close" onClick={() => setRelationWarnModal(null)}>✕
                                        </button>
                                    </div>
                                    <div className="modal-body" style={{flex: 1, overflow: 'auto', padding: '16px 24px'}}>
                                        <div style={{
                                            fontSize: 13,
                                            color: 'var(--text-2)',
                                            marginBottom: 12,
                                            lineHeight: 1.8
                                        }}>
                                            留空原因：关联值在目标模型中不存在（目标模型数据尚未导入，或文件里的实例ID属于其它环境）。<br/>
                                            处理方式：导入目标模型的数据后，重新导入本文件即可自动补全这些关联；也可用「多个文件导入」把相关模型的文件一起选中一次导完。
                                        </div>
                                        <div style={{
                                            padding: 12,
                                            background: 'rgba(245,158,11,0.08)',
                                            border: '1px solid rgba(245,158,11,0.25)',
                                            borderRadius: 8,
                                            maxHeight: 320,
                                            overflowY: 'auto'
                                        }}>
                                            {relationWarnModal.map((w, i) => (
                                                <div key={i} style={{
                                                    fontSize: 12,
                                                    color: '#b45309',
                                                    marginBottom: 4,
                                                    wordBreak: 'break-all'
                                                }}>{w}</div>
                                            ))}
                                        </div>
                                    </div>
                                    <div className="modal-footer">
                                        <button className="btn" onClick={() => setRelationWarnModal(null)}>知道了
                                        </button>
                                    </div>
                                </div>
                            </div>
                        )}

                        {detailInstance && selectedModel && (
                            <div className="inspect-drawer-overlay">
                                <div className="inspect-drawer" style={{width: 720}}>
                                    <div className="inspect-drawer-header">
                                        <h3><i
                                            className="bi bi-card-list"/> {primaryField ? getDisplayValue(primaryField, getInstanceFieldValue(detailInstance, primaryField), relationOptionsMap, detailInstance) : detailInstance.id}
                                        </h3>
                                        <button className="inspect-drawer-close"
                                                onClick={() => setDetailInstance(null)}>✕
                                        </button>
                                    </div>
                                    <div className="inspect-drawer-body" style={{padding: '0 24px 24px'}}>
                                        <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '0 20px'}}>
                                            <div style={{padding: '10px 0', borderBottom: '1px solid var(--border-2)'}}>
                                                <div
                                                    style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 3}}>ID
                                                </div>
                                                <div style={{
                                                    fontSize: 13,
                                                    wordBreak: 'break-all',
                                                    color: 'var(--text-2)'
                                                }}>{detailInstance.id}</div>
                                            </div>
                                            <div style={{padding: '10px 0', borderBottom: '1px solid var(--border-2)'}}>
                                                <div
                                                    style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 3}}>数据状态
                                                </div>
                                                <div style={{fontSize: 13, color: 'var(--text-2)'}}>
                                                    {detailInstance.data?.status ? (
                                                        <span style={{
                                                            display: 'inline-flex',
                                                            alignItems: 'center',
                                                            padding: '2px 8px',
                                                            borderRadius: 4,
                                                            fontSize: 12,
                                                            background: 'rgba(34,197,94,0.12)',
                                                            color: '#22c55e'
                                                        }}>有效</span>
                                                    ) : (
                                                        <span style={{
                                                            display: 'inline-flex',
                                                            alignItems: 'center',
                                                            padding: '2px 8px',
                                                            borderRadius: 4,
                                                            fontSize: 12,
                                                            background: 'rgba(239,68,68,0.12)',
                                                            color: '#ef4444'
                                                        }}>无效</span>
                                                    )}
                                                </div>
                                            </div>
                                            <div style={{padding: '10px 0', borderBottom: '1px solid var(--border-2)'}}>
                                                <div
                                                    style={{fontSize: 11, color: 'var(--text-3)', marginBottom: 3}}>创建者
                                                </div>
                                                <div style={{
                                                    fontSize: 13,
                                                    color: 'var(--text-2)'
                                                }}>{detailInstance.username || '—'}</div>
                                            </div>
                                            {detailInstance.created_at && (
                                                <div style={{
                                                    padding: '10px 0',
                                                    borderBottom: '1px solid var(--border-2)'
                                                }}>
                                                    <div style={{
                                                        fontSize: 11,
                                                        color: 'var(--text-3)',
                                                        marginBottom: 3
                                                    }}>创建时间
                                                    </div>
                                                    <div style={{
                                                        fontSize: 13,
                                                        color: 'var(--text-2)'
                                                    }}>{formatDateTime(detailInstance.created_at)}</div>
                                                </div>
                                            )}
                                            {detailInstance.updated_at && (
                                                <div style={{
                                                    padding: '10px 0',
                                                    borderBottom: '1px solid var(--border-2)'
                                                }}>
                                                    <div style={{
                                                        fontSize: 11,
                                                        color: 'var(--text-3)',
                                                        marginBottom: 3
                                                    }}>更新时间
                                                    </div>
                                                    <div style={{
                                                        fontSize: 13,
                                                        color: 'var(--text-2)'
                                                    }}>{formatDateTime(detailInstance.updated_at)}</div>
                                                </div>
                                            )}
                                            <div style={{padding: '10px 0', borderBottom: '1px solid var(--border-2)'}}>
                                                <div style={{
                                                    fontSize: 11,
                                                    color: 'var(--text-3)',
                                                    marginBottom: 3
                                                }}>维护人
                                                </div>
                                                <div style={{
                                                    fontSize: 13,
                                                    color: 'var(--text-2)'
                                                }}>{detailInstance.data?.maintainer || '—'}</div>
                                            </div>
                                        </div>
                                        <div style={{margin: '16px 0', borderTop: '1px solid var(--border-2)'}}/>
                                        <div style={{
                                            marginBottom: 10,
                                            fontSize: 13,
                                            fontWeight: 600,
                                            color: 'var(--text)',
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 6
                                        }}>
                                            <i className="bi bi-card-list" style={{fontSize: 14}}/> 字段数据
                                        </div>
                                        <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10}}>
                                            {selectedModel.fields?.filter(f => !['status', 'createTime', 'creator', 'updated_at', 'maintainer'].includes(f.name) && (f.type !== 'relation' || !f.relation?.auto_generated)).map((field) => {
                                                const value = getInstanceFieldValue(detailInstance, field);
                                                const displayValue = getDisplayValue(field, value, relationOptionsMap, detailInstance, 10000);
                                                const isJson = field.type === 'json' || field.type === 'struct' || field.type === 'array';
                                                const isBoolean = field.type === 'boolean';
                                                const isWide = isJson;
                                                return (
                                                    <div key={field.id || field.name} style={{
                                                        gridColumn: isWide ? '1 / -1' : undefined,
                                                        background: 'rgba(128,128,128,0.08)',
                                                        borderRadius: 8,
                                                        padding: '10px 14px',
                                                    }}>
                                                        <div style={{
                                                            display: 'flex',
                                                            alignItems: 'center',
                                                            gap: 5,
                                                            marginBottom: 5
                                                        }}>
                                                            <span style={{
                                                                fontSize: 13,
                                                                fontWeight: 600,
                                                                color: 'var(--text)'
                                                            }}>{field.label || field.name}</span>
                                                            <code style={{
                                                                fontSize: 10,
                                                                color: 'var(--text-3)',
                                                                padding: '1px 4px',
                                                                borderRadius: 3,
                                                                border: '1px solid var(--border-2)'
                                                            }}>{field.name}</code>
                                                            {(() => {
                                                                const fieldTasks = detailFieldAlerts.filter((t) => t.field_name === field.name);
                                                                if (!fieldTasks.length) return null;
                                                                const alertTask = fieldTasks[0];
                                                                const triggerText = alertTask.trigger_type === 'days'
                                                                    ? `提前 ${alertTask.days} 天`
                                                                    : `指定时间 ${String(alertTask.alert_time || '').slice(0, 16).replace('T', ' ')}`;
                                                                return (
                                                                    <>
<span
                                                                     title={`该字段已配置到期提醒（${triggerText}）`}
                                                                     style={{
                                                                         display: 'inline-flex',
                                                                         alignItems: 'center',
                                                                         justifyContent: 'center',
                                                                         fontSize: 10,
                                                                         width: 18,
                                                                         height: 18,
                                                                         borderRadius: '50%',
                                                                         background: 'rgba(239, 68, 68, 0.12)',
                                                                         color: 'rgb(239, 68, 68)',
                                                                         flexShrink: 0
                                                                     }}
                                                                 >
                                                                     <i className="bi bi-bell-fill"
                                                                        style={{fontSize: 9}}/>
                                                                 </span>
                                                                        <button
                                                                            type="button"
                                                                            onClick={(e) => {
                                                                                e.stopPropagation();
                                                                                setAlertHistoryModal({
                                                                                    open: true,
                                                                                    field,
                                                                                    tasks: fieldTasks,
                                                                                });
                                                                            }}
                                                                            style={{
                                                                                display: 'inline-flex',
                                                                                alignItems: 'center',
                                                                                justifyContent: 'center',
                                                                                width: 18,
                                                                                height: 18,
                                                                                borderRadius: '50%',
                                                                                border: 'none',
                                                                                background: 'rgba(79, 124, 255, 0.12)',
                                                                                color: 'var(--accent, #4f7cff)',
                                                                                cursor: 'pointer',
                                                                                lineHeight: 1,
                                                                                padding: 0,
                                                                                flexShrink: 0,
                                                                            }}
                                                                            title="查看该字段的告警执行记录与历史"
                                                                        >
                                                                            <i className="bi bi-clock-history"
                                                                               style={{fontSize: 9}}/>
                                                                        </button>
                                                                    </>
                                                                );
                                                            })()}
                                                            {field.required && <span
                                                                style={{fontSize: 9, color: '#ef4444'}}>*必填</span>}
                                                            {field.unique && <span style={{
                                                                fontSize: 9,
                                                                color: '#ef4444',
                                                                background: 'rgba(239,68,68,0.1)',
                                                                padding: '1px 5px',
                                                                borderRadius: 3
                                                            }}>唯一</span>}
                                                            {(() => {
                                                                const typeColorMap = {
                                                                    string: '#2563eb',
                                                                    number: '#EE82EE',
                                                                    float: '#0891b2',
                                                                    boolean: '#f87171',
                                                                    date: '#fbbf24',
                                                                    datetime: '#fbbf24',
                                                                            text: '#00d4ff',
                                                                    json: '#4ade80',
                                                                    struct: '#4ade80',
                                                                            array: theme === 'dark' ? '#a78bfa' : '#483D8B',
                                                                            enum: '#FF8C00',
                                                                            relation: '#7c3aed',
                                                                            password: '#87CEFA',
                                                                    file: '#0ea5e9',
                                                                    ip: '#C71585',
                                                                };
                                                                const typeLabelMap = {
                                                                    string: '字符串',
                                                                    number: '数字',
                                                                    float: '浮点数',
                                                                    boolean: '布尔',
                                                                    date: '日期',
                                                                    datetime: '日期时间',
                                                                    text: '长文本',
                                                                    json: 'JSON',
                                                                    struct: '结构体',
                                                                    array: '数组',
                                                                    enum: '枚举',
                                                                    password: '密码',
                                                                    file: '文件',
                                                                    ip: field.ip_version === 'ipv6' ? 'IP地址 (IPv6)' : 'IP地址 (IPv4)',
                                                                    relation: `关联关系 (${field.relation?.relation_type === 'oneToMany' || field.relation?.relation_type === 'one_to_many' ? '一对多'
                                                                        : field.relation?.relation_type === 'manyToOne' || field.relation?.relation_type === 'many_to_one' ? '多对一'
                                                                            : field.relation?.relation_type === 'manyToMany' || field.relation?.relation_type === 'many_to_many' ? '多对多' : '一对一'})`,
                                                                };
                                                                const label = field.type === 'relation' ? typeLabelMap.relation : (typeLabelMap[field.type] || '字符串');
                                                                const color = typeColorMap[field.type] || '#60a5fa';
                                                                return (
                                                                    <span style={{
                                                                        fontSize: 10,
                                                                        color,
                                                                        marginLeft: 'auto',
                                                                        padding: '1px 6px',
                                                                        borderRadius: 3
                                                                    }}>
                                                                {label}
                                                            </span>
                                                                );
                                                            })()}
                                                        </div>
                                                        <div style={{
                                                            fontSize: 13,
                                                            color: 'var(--text-2)',
                                                            wordBreak: 'break-all'
                                                        }}>
                                                            {field.type === 'file' ? (
                                                                <FileFieldValue value={value}/>
                                                            ) : isBoolean ? (
                                                                <span style={{
                                                                    display: 'inline-flex', alignItems: 'center',
                                                                    padding: '2px 8px', borderRadius: 4, fontSize: 12,
                                                                    background: value ? 'rgba(34,197,94,0.12)' : 'rgba(239,68,68,0.12)',
                                                                    color: value ? '#22c55e' : '#ef4444',
                                                                }}>{isStatusField(field) ? (value ? '有效' : '无效') : (value ? '是' : '否')}</span>
                                                            ) : (isJson || field.type === 'text') && value != null && value !== '' && !(Array.isArray(value) && value.length === 0) ? (
                                                                <div style={{position: 'relative'}}>
                                                                    {isJson ? (
                                                                        <pre style={{
                                                                            margin: 0,
                                                                            fontSize: 11,
                                                                            lineHeight: 1.5,
                                                                            whiteSpace: 'pre-wrap',
                                                                            wordBreak: 'break-all',
                                                                            background: '#0d1117',
                                                                            color: '#e6edf3',
                                                                            padding: '8px 10px',
                                                                            borderRadius: 4,
                                                                            maxHeight: 180,
                                                                            overflowY: 'auto'
                                                                        }}>{typeof value === 'string' ? value : JSON.stringify(value, null, 2)}</pre>
                                                                    ) : (
                                                                        <div style={{
                                                                            fontSize: 12,
                                                                            lineHeight: 1.5,
                                                                            whiteSpace: 'pre-wrap',
                                                                            wordBreak: 'break-all',
                                                                            background: 'rgba(128,128,128,0.1)',
                                                                            padding: '8px 10px',
                                                                            borderRadius: 4,
                                                                            maxHeight: 180,
                                                                            overflowY: 'auto'
                                                                        }}>{String(value)}</div>
                                                                    )}
                                                                    <button
                                                                        onClick={() => {
                                                                            const text = typeof value === 'string' ? value : JSON.stringify(value, null, 2);
                                                                            navigator.clipboard.writeText(text).then(() => {
                                                                                const btn = document.getElementById(`copy-btn-${field.name}`);
                                                                                if (btn) {
                                                                                    btn.innerHTML = '<i className="bi bi-check"/> 已复制';
                                                                                    setTimeout(() => {
                                                                                        btn.innerHTML = '<i className="bi bi-clipboard"/> 复制';
                                                                                    }, 1500);
                                                                                }
                                                                            });
                                                                        }}
                                                                        id={`copy-btn-${field.name}`}
                                                                        style={{
                                                                            position: 'absolute',
                                                                            top: 6,
                                                                            right: 6,
                                                                            padding: '4px 8px',
                                                                            fontSize: 11,
                                                                            background: 'rgba(255,255,255,0.1)',
                                                                            border: '1px solid rgba(255,255,255,0.2)',
                                                                            borderRadius: 4,
                                                                            color: '#fff',
                                                                            cursor: 'pointer',
                                                                            display: 'flex',
                                                                            alignItems: 'center',
                                                                            gap: 4,
                                                                        }}
                                                                    >
                                                                        <i className="bi bi-clipboard"/> 复制
                                                                    </button>
                                                                </div>
                                                            ) : field.type === 'enum' && value && (field.enum_options || []).length > 0 ? (
                                                                (() => {
                                                                    const opt = field.enum_options.find(
                                                                        (o) => normalizeEnumOption(o).value === String(value)
                                                                    );
                                                                    const {color} = normalizeEnumOption(opt || value);
                                                                    return (
                                                                        <span style={{
                                                                            display: 'inline-flex',
                                                                            alignItems: 'center',
                                                                            gap: 4,
                                                                            padding: '1px 10px',
                                                                            borderRadius: 999,
                                                                            fontSize: 12,
                                                                            fontWeight: 500,
                                                                            background: color + '18',
                                                                            color: color,
                                                                            border: '1px solid ' + color + '30',
                                                                        }}>
                                                                    <span style={{
                                                                        width: 8, height: 8, borderRadius: '50%',
                                                                        background: color, flexShrink: 0,
                                                                    }}/>
                                                                            {displayValue}
                                                                </span>
                                                                    );
                                                                })()
                                                            ) : (
                                                                <span>{displayValue}</span>
                                                            )}
                                                        </div>
                                                    </div>
                                                );
                                            })}
                                        </div>

                                        {(() => {
                                            const relationFields = selectedModel.fields?.filter(f => f.type === 'relation' && !f.relation?.auto_generated) || [];
                                            const hasForwardRelations = relationFields.length > 0;
                                            const hasInverseRelations = detailInverseRelations.length > 0;
                                            if (!hasForwardRelations && !hasInverseRelations) return null;
                                            return (
                                                <div style={{marginTop: 0}}>
                                                    <div style={{
                                                        margin: '16px 0',
                                                        borderTop: '1px solid var(--border-2)'
                                                    }}/>
                                                    <div style={{
                                                        marginBottom: 10,
                                                        fontSize: 13,
                                                        fontWeight: 600,
                                                        color: 'var(--text)',
                                                        display: 'flex',
                                                        alignItems: 'center',
                                                        gap: 6
                                                    }}>
                                                        <i className="bi bi-diagram-3" style={{fontSize: 14}}/> 关联关系
                                                    </div>
                                                    {hasForwardRelations && (
                                                        <div style={{marginBottom: 16}}>
                                                            <div style={{
                                                                fontSize: 12,
                                                                color: 'var(--text-3)',
                                                                marginBottom: 6
                                                            }}>正向关联（本实例引用的关联数据）
                                                            </div>
                                                            <div style={{
                                                                border: '1px solid var(--border-2)',
                                                                borderRadius: 8,
                                                                overflow: 'hidden'
                                                            }}>
                                                                <div style={{maxHeight: 240, overflowY: 'auto'}}>
                                                                    <table style={{
                                                                        width: '100%',
                                                                        borderCollapse: 'collapse',
                                                                        fontSize: 12
                                                                    }}>
                                                                        <thead style={{
                                                                            position: 'sticky',
                                                                            top: 0,
                                                                            zIndex: 1
                                                                        }}>
                                                                        <tr style={{background: 'rgba(128,128,128,0.08)'}}>
                                                                            <th style={{
                                                                                padding: '8px 12px',
                                                                                textAlign: 'left',
                                                                                fontWeight: 600,
                                                                                color: 'var(--text)',
                                                                                borderBottom: '1px solid var(--border-2)'
                                                                            }}>字段
                                                                            </th>
                                                                            <th style={{
                                                                                padding: '8px 12px',
                                                                                textAlign: 'left',
                                                                                fontWeight: 600,
                                                                                color: 'var(--text)',
                                                                                borderBottom: '1px solid var(--border-2)'
                                                                            }}>关系类型
                                                                            </th>
                                                                            <th style={{
                                                                                padding: '8px 12px',
                                                                                textAlign: 'left',
                                                                                fontWeight: 600,
                                                                                color: 'var(--text)',
                                                                                borderBottom: '1px solid var(--border-2)'
                                                                            }}>关联数据
                                                                            </th>
                                                                        </tr>
                                                                        </thead>
                                                                        <tbody>
                                                                        {relationFields.map((field) => {
                                                                            const value = getInstanceFieldValue(detailInstance, field);
                                                                            const displayValue = getDisplayValue(field, value, relationOptionsMap, detailInstance, 10000);
                                                                            const relType = field.relation?.relation_type === 'oneToMany' || field.relation?.relation_type === 'one_to_many' ? '一对多'
                                                                                : field.relation?.relation_type === 'manyToOne' || field.relation?.relation_type === 'many_to_one' ? '多对一'
                                                                                    : field.relation?.relation_type === 'manyToMany' || field.relation?.relation_type === 'many_to_many' ? '多对多'
                                                                                        : '一对一';
                                                                            return (
                                                                                <tr key={field.id || field.name}>
                                                                                    <td style={{
                                                                                        padding: '8px 12px',
                                                                                        borderBottom: '1px solid var(--border-2)',
                                                                                        color: 'var(--text-2)'
                                                                                    }}>
                                                                                        <span
                                                                                            style={{fontWeight: 500}}>{field.label || field.name}</span>
                                                                                        <code style={{
                                                                                            fontSize: 10,
                                                                                            color: 'var(--text-3)',
                                                                                            marginLeft: 4,
                                                                                            padding: '1px 3px',
                                                                                            borderRadius: 3,
                                                                                            border: '1px solid var(--border-2)'
                                                                                        }}>{field.name}</code>
                                                                                    </td>
                                                                                    <td style={{
                                                                                        padding: '8px 12px',
                                                                                        borderBottom: '1px solid var(--border-2)'
                                                                                    }}>
                                                                                        <span style={{
                                                                                            fontSize: 10,
                                                                                            color: 'var(--accent)',
                                                                                            padding: '1px 6px',
                                                                                            borderRadius: 3,
                                                                                            background: 'rgba(99,102,241,0.1)'
                                                                                        }}>{relType}</span>
                                                                                    </td>
                                                                                    <td style={{
                                                                                        padding: '8px 12px',
                                                                                        borderBottom: '1px solid var(--border-2)',
                                                                                        color: 'var(--text-2)',
                                                                                        maxWidth: 300
                                                                                    }}>
                                                                                        {displayValue === '—' ? (
                                                                                            <span
                                                                                                style={{color: 'var(--text-3)'}}>未关联</span>
                                                                                        ) : field.relation?.model_id ? (() => {
                                                                                            const ids = Array.isArray(value) ? value : (value ? [value] : []);
                                                                                            const opts = relationOptionsMap[`${field.name}_${field.relation?.model_id}`] || relationOptionsMap[field.relation?.model_id] || [];
                                                                                            const optionLabels = ids.map((id) => {
                                                                                                const opt = opts.find((o) => o.value === id);
                                                                                                return {
                                                                                                    id,
                                                                                                    label: opt ? getRelationOptionLabel(field, opt) : '…',
                                                                                                    data: opt?.data || {}
                                                                                                };
                                                                                            });
                                                                                            if (optionLabels.length === 0) {
                                                                                                return <span>{displayValue}</span>;
                                                                                            }
                                                                                            const first = optionLabels[0];
                                                                                            const avatarColor = getAvatarColor(first.label);
                                                                                            const targetModel = models.find((m) => m.id === field.relation?.model_id);
                                                                                            if (optionLabels.length === 1) {
                                                                                                return (
                                                                                                    <div
                                                                                                        className="instance-person-cell"
                                                                                                        style={{cursor: 'pointer'}}
                                                                                                        onClick={(e) => {
                                                                                                            e.stopPropagation();
                                                                                                            setRelationDetail({
                                                                                                                instance: null,
                                                                                                                targetModel,
                                                                                                                fieldName: field.label || field.name,
                                                                                                                optionLabels
                                                                                                            });
                                                                                                        }}>
                                                                                                        <span
                                                                                                            className={`instance-avatar avatar-${avatarColor}`}
                                                                                                            style={{
                                                                                                                width: 22,
                                                                                                                height: 22,
                                                                                                                fontSize: 10
                                                                                                            }}>{getAvatarText(first.label)}</span>
                                                                                                        <span style={{
                                                                                                            fontSize: 12,
                                                                                                            color: 'var(--accent)'
                                                                                                        }}>{first.label}</span>
                                                                                                    </div>
                                                                                                );
                                                                                            }
                                                                                            return (
                                                                                                <div
                                                                                                    className="instance-person-cell"
                                                                                                    style={{
                                                                                                        cursor: 'pointer',
                                                                                                        display: 'inline-flex',
                                                                                                        alignItems: 'center',
                                                                                                        gap: 4
                                                                                                    }} onClick={(e) => {
                                                                                                    e.stopPropagation();
                                                                                                    setRelationDetail({
                                                                                                        instance: null,
                                                                                                        targetModel,
                                                                                                        fieldName: field.label || field.name,
                                                                                                        optionLabels
                                                                                                    });
                                                                                                }}>
                                                                                                    <span
                                                                                                        className={`instance-avatar avatar-${avatarColor}`}
                                                                                                        style={{
                                                                                                            width: 22,
                                                                                                            height: 22,
                                                                                                            fontSize: 10
                                                                                                        }}>{getAvatarText(first.label)}</span>
                                                                                                    <span style={{
                                                                                                        fontSize: 12,
                                                                                                        color: 'var(--accent)'
                                                                                                    }}>{first.label}</span>
                                                                                                    <span style={{
                                                                                                        fontSize: 10,
                                                                                                        color: '#fff',
                                                                                                        background: 'var(--accent)',
                                                                                                        borderRadius: 999,
                                                                                                        padding: '1px 6px',
                                                                                                        fontWeight: 600
                                                                                                    }}>+{optionLabels.length - 1}</span>
                                                                                                </div>
                                                                                            );
                                                                                        })() : displayValue}
                                                                                    </td>
                                                                                </tr>
                                                                            );
                                                                        })}
                                                                        </tbody>
                                                                    </table>
                                                                </div>
                                                            </div>
                                                        </div>
                                                    )}
                                                    {hasInverseRelations && (
                                                        <div>
                                                            <div style={{
                                                                fontSize: 12,
                                                                color: 'var(--text-3)',
                                                                marginBottom: 6
                                                            }}>反向关联（其他模型引用本实例的数据）
                                                            </div>
                                                            <div style={{
                                                                border: '1px solid var(--border-2)',
                                                                borderRadius: 8,
                                                                overflow: 'hidden'
                                                            }}>
                                                                <div style={{maxHeight: 240, overflowY: 'auto'}}>
                                                                    <table style={{
                                                                        width: '100%',
                                                                        borderCollapse: 'collapse',
                                                                        fontSize: 12
                                                                    }}>
                                                                        <thead style={{
                                                                            position: 'sticky',
                                                                            top: 0,
                                                                            zIndex: 1
                                                                        }}>
                                                                        <tr style={{background: 'rgba(128,128,128,0.08)'}}>
                                                                            <th style={{
                                                                                padding: '8px 12px',
                                                                                textAlign: 'left',
                                                                                fontWeight: 600,
                                                                                color: 'var(--text)',
                                                                                borderBottom: '1px solid var(--border-2)'
                                                                            }}>来源模型
                                                                            </th>
                                                                            <th style={{
                                                                                padding: '8px 12px',
                                                                                textAlign: 'left',
                                                                                fontWeight: 600,
                                                                                color: 'var(--text)',
                                                                                borderBottom: '1px solid var(--border-2)'
                                                                            }}>关联字段
                                                                            </th>
                                                                            <th style={{
                                                                                padding: '8px 12px',
                                                                                textAlign: 'left',
                                                                                fontWeight: 600,
                                                                                color: 'var(--text)',
                                                                                borderBottom: '1px solid var(--border-2)'
                                                                            }}>关联实例
                                                                            </th>
                                                                        </tr>
                                                                        </thead>
                                                                        <tbody>
                                                                        {detailInverseRelations.map((rel, idx) => (
                                                                            <tr key={idx}>
                                                                                <td style={{
                                                                                    padding: '8px 12px',
                                                                                    borderBottom: '1px solid var(--border-2)',
                                                                                    color: 'var(--text-2)'
                                                                                }}>
                                                                                    {rel.source_model_id ? (
                                                                                        <span
                                                                                            style={{
                                                                                                color: 'var(--accent)',
                                                                                                cursor: 'pointer',
                                                                                                fontWeight: 500
                                                                                            }}
                                                                                            onClick={() => {
                                                                                                setDetailInstance(null);
                                                                                                navigate(`/model-instances?modelDefinitionId=${rel.source_model_id}`);
                                                                                            }}
                                                                                        >
                                                                                        {rel.source_model_name}
                                                                                    </span>
                                                                                    ) : (
                                                                                        <span
                                                                                            style={{fontWeight: 500}}>{rel.source_model_name}</span>
                                                                                    )}
                                                                                </td>
                                                                                <td style={{
                                                                                    padding: '8px 12px',
                                                                                    borderBottom: '1px solid var(--border-2)',
                                                                                    color: 'var(--text-2)'
                                                                                }}>
                                                                                    {rel.source_field_label || rel.source_field_name}
                                                                                </td>
                                                                                <td style={{
                                                                                    padding: '8px 12px',
                                                                                    borderBottom: '1px solid var(--border-2)',
                                                                                    color: 'var(--text-2)',
                                                                                    maxWidth: 300,
                                                                                    overflow: 'hidden',
                                                                                    textOverflow: 'ellipsis',
                                                                                    whiteSpace: 'nowrap'
                                                                                }}
                                                                                    title={rel.source_instance_label || ''}>
                                                                                    {rel.source_instance_id ? (
                                                                                        <span
                                                                                            style={{
                                                                                                color: 'var(--accent)',
                                                                                                cursor: 'pointer'
                                                                                            }}
                                                                                            onClick={() => {
                                                                                                setDetailInstance(null);
                                                                                                navigate(`/model-instances?modelDefinitionId=${rel.source_model_id}`);
                                                                                            }}
                                                                                        >
                                                                                        {rel.source_instance_label || '—'}
                                                                                    </span>
                                                                                    ) : (
                                                                                        rel.source_instance_label || '—'
                                                                                    )}
                                                                                </td>
                                                                            </tr>
                                                                        ))}
                                                                        </tbody>
                                                                    </table>
                                                                </div>
                                                            </div>
                                                        </div>
                                                    )}
                                                </div>
                                            );
                                        })()}

                                        {(() => {
                                            const actionLabel = {create: '创建', update: '更新', delete: '删除'};
                                            const actionColor = {create: '#16a34a', update: 'linear-gradient(135deg, #60a5fa, #3b82f6)', delete: '#ef4444'};
                                            return (
                                                <div style={{marginTop: 24}}>
                                                    <div style={{
                                                        display: 'flex',
                                                        alignItems: 'center',
                                                        gap: 8,
                                                        marginBottom: 12,
                                                        fontSize: 13,
                                                        fontWeight: 600,
                                                        color: 'var(--text)'
                                                    }}>
                                                        <i className="bi bi-clock-history"/>
                                                        变更历史
                                                        {!detailChangesLoading && detailChanges.length > 0 && (
                                                            <span style={{
                                                                fontWeight: 400,
                                                                color: 'var(--text-3)',
                                                                fontSize: 12
                                                            }}>({detailChanges.length})</span>
                                                        )}
                                                        <label style={{
                                                            marginLeft: 'auto',
                                                            display: 'inline-flex',
                                                            alignItems: 'center',
                                                            gap: 5,
                                                            fontSize: 12,
                                                            fontWeight: 400,
                                                            color: 'var(--text-2)',
                                                            cursor: 'pointer',
                                                            userSelect: 'none'
                                                        }}>
                                                            <input
                                                                type="checkbox"
                                                                checked={hideCascadeChanges}
                                                                onChange={(e) => setHideCascadeChanges(e.target.checked)}
                                                                style={{cursor: 'pointer'}}
                                                            />
                                                            隐藏级联变更
                                                        </label>
                                                    </div>
                                                    {detailChangesLoading ? (
                                                        <div style={{
                                                            padding: 16,
                                                            color: 'var(--text-3)',
                                                            fontSize: 12
                                                        }}>加载中...
                                                        </div>
                                                    ) : detailChanges.length === 0 ? (
                                                        <div style={{
                                                            padding: 16,
                                                            color: 'var(--text-3)',
                                                            fontSize: 12,
                                                            background: 'var(--bg-1)',
                                                            border: '1px solid var(--border-2)',
                                                            borderRadius: 8,
                                                            textAlign: 'center'
                                                        }}>暂无变更记录
                                                        </div>
                                                    ) : (
                                                        <div style={{
                                                            display: 'flex',
                                                            flexDirection: 'column',
                                                            gap: 10,
                                                            maxHeight: 360,
                                                            overflowY: 'auto',
                                                            paddingRight: 4
                                                        }}>
                                                            {detailChanges.map((c) => {
                                                                const changes = Array.isArray(c.changes) ? c.changes : [];
                                                                return (
                                                                    <div key={c.id} style={{
                                                                        border: '1px solid var(--border-2)',
                                                                        borderRadius: 8,
                                                                        padding: '10px 12px',
                                                                        background: 'var(--bg-1)'
                                                                    }}>
                                                                        <div style={{
                                                                            display: 'flex',
                                                                            alignItems: 'center',
                                                                            gap: 8,
                                                                            flexWrap: 'wrap',
                                                                            marginBottom: changes.length ? 8 : 0
                                                                        }}>
                                                                            <span style={{
                                                                                fontSize: 11,
                                                                                fontWeight: 600,
                                                                                color: '#fff',
                                                                                background: actionColor[c.action] || 'var(--text-3)',
                                                                                borderRadius: 4,
                                                                                padding: '1px 8px',
                                                                                // 与变更记录页一致：动作标签不换行、不被挤窄（「删除」被拆成两行很难看）
                                                                                whiteSpace: 'nowrap',
                                                                                flexShrink: 0
                                                                            }}>{actionLabel[c.action] || c.action}</span>
                                                                            <span style={{
                                                                                fontSize: 12,
                                                                                color: 'var(--text-2)'
                                                                            }}>{c.username || c.user_id || '系统'}</span>
                                                                            <span style={{
                                                                                fontSize: 12,
                                                                                color: 'var(--text-3)'
                                                                            }}>{c.created_at}</span>
                                                                            {c.source && c.source !== 'manual' && (
                                                                                <span style={{
                                                                                    fontSize: 11,
                                                                                    color: 'var(--text-3)'
                                                                                }}>· {c.source}</span>
                                                                            )}
                                                                        </div>
                                                                        {changes.length > 0 && (
                                                                            <ChangeContentList action={c.action} changes={changes}/>
                                                                        )}
                                                                    </div>
                                                                );
                                                            })}
                                                        </div>
                                                    )}
                                                </div>
                                            );
                                        })()}
                                    </div>
                                </div>
                            </div>
                        )}

                        {relationDetail && (
                            <div className="inspect-drawer-overlay" onClick={() => setRelationDetail(null)}>
                                <div className="inspect-drawer" style={{width: 720}}
                                     onClick={(e) => e.stopPropagation()}>
                                    <div className="inspect-drawer-header">
                                        <h3>
                                            <i className="bi bi-link-45deg"/>
                                            {relationDetail.instance ? ` ${relationDetail.fieldName} — 关联实例详情` : ` ${relationDetail.fieldName} — 关联列表（${relationDetail.optionLabels?.length || 0} 项）`}
                                            {relationDetail.instance && relationDetail.targetModel?.id && (
                                                <button style={{
                                                    marginLeft: 8,
                                                    display: 'inline-flex',
                                                    alignItems: 'center',
                                                    gap: 3,
                                                    padding: '2px 8px',
                                                    borderRadius: 5,
                                                    border: '1px solid var(--border-2)',
                                                    background: 'var(--bg-1)',
                                                    color: 'var(--accent)',
                                                    fontSize: 11,
                                                    cursor: 'pointer',
                                                    fontWeight: 500
                                                }}
                                                        onClick={() => {
                                                            setRelationDetail(null);
                                                            navigate(`/model-instances?modelDefinitionId=${relationDetail.targetModel.id}`);
                                                        }}>
                                                    <i className="bi bi-box-arrow-up-right"
                                                       style={{fontSize: 10}}/> 跳转模型
                                                </button>
                                            )}
                                        </h3>
                                        <button className="inspect-drawer-close"
                                                onClick={() => setRelationDetail(null)}>✕
                                        </button>
                                    </div>
                                    <div className="inspect-drawer-body" style={{padding: '0 24px 24px'}}>
                                        {relationDetail.instance ? (
                                            <div>
                                                {relationDetail.optionLabels && (
                                                    <div style={{marginBottom: 12}}>
                                                        <button style={{
                                                            display: 'inline-flex',
                                                            alignItems: 'center',
                                                            gap: 4,
                                                            padding: '4px 10px',
                                                            borderRadius: 6,
                                                            border: '1px solid var(--border-2)',
                                                            background: 'var(--bg-1)',
                                                            color: 'var(--text)',
                                                            fontSize: 12,
                                                            cursor: 'pointer'
                                                        }}
                                                                onClick={() => setRelationDetail({
                                                                    targetModel: relationDetail.targetModel,
                                                                    fieldName: relationDetail.fieldName,
                                                                    optionLabels: relationDetail.optionLabels,
                                                                    instance: null
                                                                })}>
                                                            <i className="bi bi-arrow-left"
                                                               style={{fontSize: 11}}/> 返回列表
                                                        </button>
                                                    </div>
                                                )}
                                                <div style={{
                                                    display: 'grid',
                                                    gridTemplateColumns: '1fr 1fr',
                                                    gap: '0 20px'
                                                }}>
                                                    <div style={{
                                                        padding: '10px 0',
                                                        borderBottom: '1px solid var(--border-2)'
                                                    }}>
                                                        <div style={{
                                                            fontSize: 11,
                                                            color: 'var(--text-3)',
                                                            marginBottom: 3
                                                        }}>关联的模型名称(模型ID)
                                                        </div>
                                                        <div style={{
                                                            fontSize: 13,
                                                            wordBreak: 'break-all',
                                                            color: 'var(--text-2)'
                                                        }}>{relationDetail.targetModel?.name || '—'}({relationDetail.targetModel?.model_id || relationDetail.targetModel?.id || '—'})
                                                        </div>
                                                    </div>
                                                    <div style={{
                                                        padding: '10px 0',
                                                        borderBottom: '1px solid var(--border-2)'
                                                    }}>
                                                        <div style={{
                                                            fontSize: 11,
                                                            color: 'var(--text-3)',
                                                            marginBottom: 3
                                                        }}>ID
                                                        </div>
                                                        <div style={{
                                                            fontSize: 13,
                                                            wordBreak: 'break-all',
                                                            color: 'var(--text-2)'
                                                        }}>{relationDetail.instance.id}</div>
                                                    </div>
                                                    <div style={{
                                                        padding: '10px 0',
                                                        borderBottom: '1px solid var(--border-2)'
                                                    }}>
                                                        <div style={{
                                                            fontSize: 11,
                                                            color: 'var(--text-3)',
                                                            marginBottom: 3
                                                        }}>数据状态
                                                        </div>
                                                        <div style={{fontSize: 13, color: 'var(--text-2)'}}>
                                                            {relationDetail.instance.data?.status ? (
                                                                <span style={{
                                                                    display: 'inline-flex',
                                                                    alignItems: 'center',
                                                                    padding: '2px 8px',
                                                                    borderRadius: 4,
                                                                    fontSize: 12,
                                                                    background: 'rgba(34,197,94,0.12)',
                                                                    color: '#22c55e'
                                                                }}>有效</span>
                                                            ) : (
                                                                <span style={{
                                                                    display: 'inline-flex',
                                                                    alignItems: 'center',
                                                                    padding: '2px 8px',
                                                                    borderRadius: 4,
                                                                    fontSize: 12,
                                                                    background: 'rgba(239,68,68,0.12)',
                                                                    color: '#ef4444'
                                                                }}>无效</span>
                                                            )}
                                                        </div>
                                                    </div>
                                                    <div style={{
                                                        padding: '10px 0',
                                                        borderBottom: '1px solid var(--border-2)'
                                                    }}>
                                                        <div style={{
                                                            fontSize: 11,
                                                            color: 'var(--text-3)',
                                                            marginBottom: 3
                                                        }}>创建者
                                                        </div>
                                                        <div style={{
                                                            fontSize: 13,
                                                            color: 'var(--text-2)'
                                                        }}>{relationDetail.instance.username || '—'}</div>
                                                    </div>
                                                    {relationDetail.instance.created_at && (
                                                        <div style={{
                                                            padding: '10px 0',
                                                            borderBottom: '1px solid var(--border-2)'
                                                        }}>
                                                            <div style={{
                                                                fontSize: 11,
                                                                color: 'var(--text-3)',
                                                                marginBottom: 3
                                                            }}>创建时间
                                                            </div>
                                                            <div style={{
                                                                fontSize: 13,
                                                                color: 'var(--text-2)'
                                                            }}>{formatDateTime(relationDetail.instance.created_at)}</div>
                                                        </div>
                                                    )}
                                                    {relationDetail.instance.updated_at && (
                                                        <div style={{
                                                            padding: '10px 0',
                                                            borderBottom: '1px solid var(--border-2)'
                                                        }}>
                                                            <div style={{
                                                                fontSize: 11,
                                                                color: 'var(--text-3)',
                                                                marginBottom: 3
                                                            }}>更新时间
                                                            </div>
                                                            <div style={{
                                                                fontSize: 13,
                                                                color: 'var(--text-2)'
                                                            }}>{formatDateTime(relationDetail.instance.updated_at)}</div>
                                                        </div>
                                                    )}
                                                    <div style={{
                                                        padding: '10px 0',
                                                        borderBottom: '1px solid var(--border-2)'
                                                    }}>
                                                        <div style={{
                                                            fontSize: 11,
                                                            color: 'var(--text-3)',
                                                            marginBottom: 3
                                                        }}>维护人
                                                        </div>
                                                        <div style={{
                                                            fontSize: 13,
                                                            color: 'var(--text-2)'
                                                        }}>{relationDetail.instance.data?.maintainer || '—'}</div>
                                                    </div>
                                                </div>
                                                <div
                                                    style={{margin: '16px 0', borderTop: '1px solid var(--border-2)'}}/>
                                                <div style={{
                                                    marginBottom: 10,
                                                    fontSize: 13,
                                                    fontWeight: 600,
                                                    color: 'var(--text)',
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    gap: 6
                                                }}>
                                                    <i className="bi bi-card-list" style={{fontSize: 14}}/> 字段数据
                                                </div>
                                                <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10}}>
                                                    {(relationDetail.targetModel?.fields || []).filter(f => !['status', 'createTime', 'creator', 'updated_at', 'maintainer'].includes(f.name) && (f.type !== 'relation' || !f.relation?.auto_generated)).map((field) => {
                                                        const value = getInstanceFieldValue(relationDetail.instance, field);
                                                        const displayValue = getDisplayValue(field, value, relationOptionsMap, relationDetail.instance, 10000);
                                                        const isJson = field.type === 'json' || field.type === 'struct' || field.type === 'array';
                                                        const isBoolean = field.type === 'boolean';
                                                        const isWide = isJson;
                                                        return (
                                                            <div key={field.id || field.name} style={{
                                                                gridColumn: isWide ? '1 / -1' : undefined,
                                                                background: 'rgba(128,128,128,0.08)',
                                                                borderRadius: 8,
                                                                padding: '10px 14px',
                                                            }}>
                                                                <div style={{
                                                                    display: 'flex',
                                                                    alignItems: 'center',
                                                                    gap: 5,
                                                                    marginBottom: 5
                                                                }}>
                                                                    <span style={{
                                                                        fontSize: 13,
                                                                        fontWeight: 600,
                                                                        color: 'var(--text)'
                                                                    }}>{field.label || field.name}</span>
                                                                    <code style={{
                                                                        fontSize: 10,
                                                                        color: 'var(--text-3)',
                                                                        padding: '1px 4px',
                                                                        borderRadius: 3,
                                                                        border: '1px solid var(--border-2)'
                                                                    }}>{field.name}</code>
                                                                    {field.required && <span style={{
                                                                        fontSize: 9,
                                                                        color: '#ef4444'
                                                                    }}>*必填</span>}
                                                                    {field.unique && <span style={{
                                                                        fontSize: 9,
                                                                        color: '#ef4444',
                                                                        background: 'rgba(239,68,68,0.1)',
                                                                        padding: '1px 5px',
                                                                        borderRadius: 3
                                                                    }}>唯一</span>}
                                                                    {(() => {
                                                                        const typeColorMap = {
                                                                            string: '#2563eb',
                                                                            number: '#EE82EE',
                                                                            float: '#0891b2',
                                                                            boolean: '#f87171',
                                                                            date: '#fbbf24',
                                                                            datetime: '#fbbf24',
                                                                    text: '#00d4ff',
                                                                            json: '#4ade80',
                                                                            struct: '#4ade80',
                                                                    array: theme === 'dark' ? '#a78bfa' : '#483D8B',
                                                                    enum: '#FF8C00',
                                                                    relation: '#7c3aed',
                                                                    password: '#87CEFA',
                                                                    file: '#0ea5e9',
                                                                            ip: '#C71585',
                                                                        };
                                                                        const typeLabelMap = {
                                                                            string: '字符串',
                                                                            number: '数字',
                                                                            float: '浮点数',
                                                                            boolean: '布尔',
                                                                            date: '日期',
                                                                            datetime: '日期时间',
                                                                            text: '长文本',
                                                                            json: 'JSON',
                                                                            struct: '结构体',
                                                                            array: '数组',
                                                                            enum: '枚举',
                                                                            password: '密码',
                                                                    file: '文件',
                                                                            ip: field.ip_version === 'ipv6' ? 'IP地址 (IPv6)' : 'IP地址 (IPv4)',
                                                                            relation: `关联关系 (${field.relation?.relation_type === 'oneToMany' || field.relation?.relation_type === 'one_to_many' ? '一对多'
                                                                                : field.relation?.relation_type === 'manyToOne' || field.relation?.relation_type === 'many_to_one' ? '多对一'
                                                                                    : field.relation?.relation_type === 'manyToMany' || field.relation?.relation_type === 'many_to_many' ? '多对多' : '一对一'})`,
                                                                        };
                                                                        const label = field.type === 'relation' ? typeLabelMap.relation : (typeLabelMap[field.type] || '字符串');
                                                                        const color = typeColorMap[field.type] || '#60a5fa';
                                                                        return (
                                                                            <span style={{
                                                                                fontSize: 10,
                                                                                color,
                                                                                marginLeft: 'auto',
                                                                                padding: '1px 6px',
                                                                                borderRadius: 3
                                                                            }}>
                                                                        {label}
                                                                    </span>
                                                                        );
                                                                    })()}
                                                                </div>
                                                                <div style={{
                                                                    fontSize: 13,
                                                                    color: 'var(--text)',
                                                                    wordBreak: 'break-all',
                                                                    whiteSpace: isWide ? 'pre-wrap' : undefined
                                                                }}>
                                                                    {field.type === 'file' ? (
                                                                        <FileFieldValue value={value}/>
                                                                    ) : isBoolean ? (
                                                                        <span style={{
                                                                            display: 'inline-flex',
                                                                            alignItems: 'center',
                                                                            padding: '2px 8px',
                                                                            borderRadius: 4,
                                                                            fontSize: 12,
                                                                            background: value ? 'rgba(34,197,94,0.12)' : 'rgba(239,68,68,0.12)',
                                                                            color: value ? '#22c55e' : '#ef4444',
                                                                        }}>{value ? '有效' : '无效'}</span>
                                                                    ) : isJson ? (
                                                                        <pre style={{
                                                                            margin: 0,
                                                                            fontSize: 11,
                                                                            lineHeight: 1.5,
                                                                            whiteSpace: 'pre-wrap',
                                                                            wordBreak: 'break-all',
                                                                            background: '#0d1117',
                                                                            color: '#e6edf3',
                                                                            padding: '8px 10px',
                                                                            borderRadius: 4,
                                                                            maxHeight: 180,
                                                                            overflowY: 'auto'
                                                                        }}>{typeof value === 'string' ? value : JSON.stringify(value, null, 2)}</pre>
                                                                    ) : (
                                                                        displayValue ||
                                                                        <span style={{color: 'var(--text-3)'}}>—</span>
                                                                    )}
                                                                </div>
                                                            </div>
                                                        );
                                                    })}
                                                </div>
                                            </div>
                                        ) : relationDetail.optionLabels ? (
                                            <div>
                                                {(() => {
                                                    const targetFields = relationDetail.targetModel?.fields || [];
                                                    const keyFields = targetFields.filter(f => f.type !== 'relation' && !['status', 'createTime', 'creator', 'updated_at'].includes(f.name) && (f.required || f.unique || f.name === 'name' || f.name === 'label' || f.name === 'display_name')).slice(0, 4);
                                                    return relationDetail.optionLabels.map((item, idx) => {
                                                        const c = getAvatarColor(`${relationDetail.fieldName}-${item.label}-${item.id}`);
                                                        return (
                                                            <div key={item.id || idx}
                                                                 style={{
                                                                     display: 'flex',
                                                                     alignItems: 'center',
                                                                     gap: 10,
                                                                     padding: '10px 12px',
                                                                     borderRadius: 8,
                                                                     cursor: 'pointer',
                                                                     border: '1px solid var(--border-2)',
                                                                     marginBottom: 8,
                                                                     transition: 'background 0.15s'
                                                                 }}
                                                                 onMouseEnter={(e) => e.currentTarget.style.background = 'rgba(128,128,128,0.06)'}
                                                                 onMouseLeave={(e) => e.currentTarget.style.background = ''}
                                                                 onClick={async () => {
                                                                     try {
                                                                         const inst = await api.getModelInstance(item.id);
                                                                         setRelationDetail({
                                                                             instance: inst,
                                                                             targetModel: relationDetail.targetModel,
                                                                             fieldName: relationDetail.fieldName,
                                                                             optionLabels: relationDetail.optionLabels
                                                                         });
                                                                     } catch (e) {
                                                                         alert('加载实例失败: ' + (e.message || e));
                                                                     }
                                                                 }}>
                                                                <span className={`instance-avatar avatar-${c}`} style={{
                                                                    width: 30,
                                                                    height: 30,
                                                                    fontSize: 12
                                                                }}>{getAvatarText(item.label)}</span>
                                                                <div style={{flex: 1, minWidth: 0}}>
                                                                    <div style={{
                                                                        fontSize: 13,
                                                                        fontWeight: 500,
                                                                        color: 'var(--text)',
                                                                        overflow: 'hidden',
                                                                        textOverflow: 'ellipsis',
                                                                        whiteSpace: 'nowrap'
                                                                    }} title={item.label}>{item.label}</div>
                                                                    <div style={{
                                                                        fontSize: 11,
                                                                        color: 'var(--text-3)',
                                                                        display: 'flex',
                                                                        gap: 8,
                                                                        flexWrap: 'wrap',
                                                                        marginTop: 2
                                                                    }}>
                                                                        {keyFields.map(f => {
                                                                            const v = item.data?.[f.name];
                                                                            if (v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0)) return null;
                                                                            const text = Array.isArray(v) ? v.join('、') : String(v);
                                                                            return (
                                                                                <span key={f.name} style={{
                                                                                    display: 'inline-flex',
                                                                                    alignItems: 'center',
                                                                                    gap: 2
                                                                                }}>
                                                                            <span
                                                                                style={{color: 'var(--text-4)'}}>{f.label || f.name}:</span>
                                                                            <span
                                                                                style={{color: 'var(--text-2)'}}>{text.length > 30 ? text.slice(0, 30) + '…' : text}</span>
                                                                        </span>
                                                                            );
                                                                        })}
                                                                    </div>
                                                                </div>
                                                                <i className="bi bi-chevron-right"
                                                                   style={{color: 'var(--text-3)', fontSize: 12}}/>
                                                            </div>
                                                        );
                                                    });
                                                })()}
                                            </div>
                                        ) : null}
                                    </div>
                                </div>
                            </div>
                        )}

                        {linkImpactLoading && (
                            <div className="modal-overlay">
                                <div className="modal-box" style={{width: 560, maxHeight: '80vh'}}>
                                    <div className="modal-accent"/>
                                    <div className="modal-header">
                                        <div className="modal-title-group">
                                            <span className="modal-icon"><i className="bi bi-diagram-3"/></span>
                                            <div>
                                                <h3 className="modal-title">实例拓扑</h3>
                                                <div className="modal-subtitle">正在分析关联关系...</div>
                                            </div>
                                        </div>
                                    </div>
                                    <div className="modal-body"
                                         style={{textAlign: 'center', padding: '48px 24px', color: 'var(--text-3)'}}>
                                        <i className="bi bi-arrow-repeat" style={{
                                            fontSize: 32,
                                            animation: 'spin 1s linear infinite',
                                            display: 'inline-block'
                                        }}/>
                                        <div style={{marginTop: 16, fontSize: 14}}>正在查询关联数据...</div>
                                    </div>
                                </div>
                            </div>
                        )}

                        {linkImpactData && !linkImpactLoading && (
                            <div className="modal-overlay" onClick={() => setLinkImpactData(null)}>
                                <div className="modal-box" style={{width: 640, maxHeight: '80vh'}}
                                     onClick={(e) => e.stopPropagation()}>
                                    <div className="modal-accent"/>
                                    <div className="modal-header">
                                        <div className="modal-title-group">
                                            <span className="modal-icon"><i className="bi bi-diagram-3"/></span>
                                            <div>
                                                <h3 className="modal-title">实例拓扑</h3>
                                                <div className="modal-subtitle">受影响的关系链路数据</div>
                                            </div>
                                        </div>
                                        <button className="modal-close" onClick={() => setLinkImpactData(null)}>✕
                                        </button>
                                    </div>
                                    <div className="modal-body" style={{padding: '20px 24px', overflow: 'auto'}}>
                                        {linkImpactData.error ? (
                                            <div style={{padding: 16, color: '#ef4444', textAlign: 'center'}}>
                                                <i className="bi bi-exclamation-triangle" style={{fontSize: 24}}/><br/>
                                                <span>{linkImpactData.error}</span>
                                            </div>
                                        ) : linkImpactData.source ? (
                                            <div className="link-impact-chain">
                                                <div className="impact-row">
                                                    {linkImpactData.inverseEdges?.length > 0 && (
                                                        <div className="impact-inverse-col">
                                                            {linkImpactData.inverseEdges.map((inv, idx) => (
                                                                <div key={idx}
                                                                     className="impact-row-item impact-inverse-item">
                                                                    <div className="impact-node"
                                                                         style={getModelStyle(inv.source_model_name)}>
                                                                        <div
                                                                            className="impact-node-label">{inv.source_instance_label}</div>
                                                                        <div
                                                                            className="impact-node-meta">{inv.source_model_name}</div>
                                                                    </div>
                                                                    <div className="impact-arrow-wrap">
                                                                        <span
                                                                            className="impact-arrow-label">{relTypeLabel(inv.relation_type)}</span>
                                                                        <span className="impact-arrow">{'———>'}</span>
                                                                    </div>
                                                                </div>
                                                            ))}
                                                        </div>
                                                    )}
                                                    <div className="impact-source-col">
                                                        <div className="impact-node"
                                                             style={getModelStyle(linkImpactData.source.model_name)}>
                                                            <div
                                                                className="impact-node-label">{linkImpactData.source.label}</div>
                                                            <div
                                                                className="impact-node-meta">{linkImpactData.source.model_name}</div>
                                                            <div className="impact-self-tag">本模型</div>
                                                        </div>
                                                    </div>
                                                    {linkImpactData.edges?.length > 0 ? (
                                                        <div className="impact-targets-col">
                                                            {linkImpactData.edges.map((edge, ei) => (
                                                                edge.target_instances.map((target, ti) => (
                                                                    <div key={`${ei}-${ti}`}
                                                                         className="impact-row-item">
                                                                        <div className="impact-arrow-wrap">
                                                                            <span
                                                                                className="impact-arrow-label">{relTypeLabel(edge.relation_type)}</span>
                                                                            <span
                                                                                className="impact-arrow">{'———>'}</span>
                                                                        </div>
                                                                        <div className="impact-node impact-target"
                                                                             style={getModelStyle(edge.target_model_name)}>
                                                                            <div
                                                                                className="impact-node-label">{target.label}</div>
                                                                            <div
                                                                                className="impact-node-meta">{edge.target_model_name}</div>
                                                                        </div>
                                                                    </div>
                                                                ))
                                                            ))}
                                                        </div>
                                                    ) : linkImpactData.inverseEdges?.length === 0 && (
                                                        <div style={{
                                                            padding: '8px 16px',
                                                            color: 'var(--text-3)',
                                                            fontSize: 13,
                                                            fontStyle: 'italic'
                                                        }}>无正向关联</div>
                                                    )}
                                                </div>
                                            </div>
                                        ) : (
                                            <div style={{padding: 48, textAlign: 'center', color: 'var(--text-3)'}}>
                                                <i className="bi bi-diagram-3" style={{fontSize: 32}}/><br/>
                                                <span style={{fontSize: 14}}>该实例没有关联其他数据</span>
                                            </div>
                                        )}
                                    </div>
                                    <div className="modal-footer">
                                        <button className="btn" onClick={() => setLinkImpactData(null)}>关闭</button>
                                    </div>
                                </div>
                            </div>
                        )}
                    </div>
                    {importProgress && createPortal(
                        <div style={{
                            position: 'fixed',
                            bottom: 24,
                            right: 24,
                            zIndex: 99999,
                            background: 'var(--surface)',
                            border: '1px solid var(--border)',
                            borderRadius: 10,
                            padding: '12px 20px',
                            boxShadow: '0 4px 24px rgba(0,0,0,0.15)',
                            minWidth: 260
                        }}>
                            <div style={{
                                fontSize: 13,
                                fontWeight: 600,
                                marginBottom: 8,
                                display: 'flex',
                                alignItems: 'center',
                                gap: 6
                            }}>
                                <i className="bi bi-arrow-repeat" style={{animation: 'spin 1s linear infinite'}}/>
                                正在导入...
                            </div>
                            <div style={{
                                height: 6,
                                borderRadius: 3,
                                background: 'var(--surface-2)',
                                overflow: 'hidden'
                            }}>
                                <div style={{
                                    height: '100%',
                                    borderRadius: 3,
                                    background: 'var(--accent)',
                                    width: `${importProgress.total > 0 ? Math.round(importProgress.done / importProgress.total * 100) : 0}%`,
                                    transition: 'width 0.3s'
                                }}/>
                            </div>
                            <div style={{fontSize: 12, color: 'var(--text-2)', marginTop: 6}}>
                                {importProgress.done} / {importProgress.total}{importProgress.updateCount > 0 ? `（已更新 ${importProgress.updateCount} 条）` : ''}
                            </div>
                        </div>,
                        document.body
                    )}
                    {showComplianceResults && createPortal(
                        <div style={{
                            position: 'fixed',
                            inset: 0,
                            zIndex: 99999,
                            display: 'flex',
                            justifyContent: 'flex-end'
                        }}>
                            <div style={{position: 'absolute', inset: 0, background: 'rgba(0,0,0,0.3)'}}/>
                            <div style={{
                                position: 'relative',
                                width: '70%',
                                maxWidth: 900,
                                background: 'var(--bg)',
                                height: '100%',
                                display: 'flex',
                                flexDirection: 'column',
                                boxShadow: '-4px 0 24px rgba(0,0,0,0.15)'
                            }}>
                                <div style={{
                                    display: 'flex',
                                    alignItems: 'center',
                                    justifyContent: 'space-between',
                                    padding: '16px 20px',
                                    borderBottom: '1px solid var(--border-2)'
                                }}>
                                    <div style={{fontSize: 16, fontWeight: 600}}>
                                        {selectedComplianceJob ? '检查详情' : '执行记录'}
                                    </div>
                                    <div style={{display: 'flex', gap: 8}}>
                                        {selectedComplianceJob && (
                                            <button className="btn btn-sm" type="button"
                                                    onClick={() => setSelectedComplianceJob(null)}>
                                                <i className="bi bi-arrow-left" style={{marginRight: 4}}/>返回列表
                                            </button>
                                        )}
                                        <button className="btn btn-sm" type="button"
                                                onClick={() => setShowComplianceResults(false)}><i
                                            className="bi bi-x-lg"/></button>
                                    </div>
                                </div>
                                {selectedComplianceJob ? (
                                    <>
                                        <div style={{
                                            display: 'flex',
                                            gap: 16,
                                            padding: '12px 20px',
                                            borderBottom: '1px solid var(--border-2)',
                                            alignItems: 'center',
                                            fontSize: 13,
                                            color: 'var(--text-2)'
                                        }}>
                                            <span>执行时间: {selectedComplianceJob.created_at}</span>
                                            <span>状态: <span
                                                style={{color: selectedComplianceJob.status === 'completed' ? '#22c55e' : selectedComplianceJob.status === 'failed' ? '#ef4444' : '#f59e0b'}}>{selectedComplianceJob.status === 'completed' ? '已完成' : selectedComplianceJob.status === 'failed' ? '失败' : '进行中'}</span></span>
                                            <span>检查: {selectedComplianceJob.total_count || 0} 条</span>
                                            <span>异常: <span
                                                style={{color: (selectedComplianceJob.fail_count || 0) > 0 ? '#ef4444' : '#22c55e'}}>{selectedComplianceJob.fail_count || 0} 条</span></span>
                                        </div>
                                        <div style={{
                                            display: 'flex',
                                            gap: 8,
                                            padding: '12px 20px',
                                            borderBottom: '1px solid var(--border-2)',
                                            alignItems: 'center'
                                        }}>
                                            <span style={{
                                                fontSize: 13,
                                                color: 'var(--text-2)'
                                            }}>共 {complianceTotal} 条异常</span>
                                            {['', 'invalid'].map(s => (
                                                <button key={s}
                                                        className={`btn btn-sm ${complianceFilter === s ? 'btn-primary' : ''}`}
                                                        type="button" onClick={() => {
                                                    setComplianceFilter(s);
                                                    loadComplianceResults(selectedComplianceJob.id, 1, s);
                                                }}>
                                                    {s === '' ? '全部' : '类型不匹配'}
                                                </button>
                                            ))}
                                        </div>
                                        <div style={{flex: 1, overflow: 'auto', padding: '0 20px'}}>
                                            {complianceResults.length === 0 ? (
                                                <div style={{
                                                    textAlign: 'center',
                                                    padding: 40,
                                                    color: 'var(--text-3)',
                                                    fontSize: 13
                                                }}>暂无结果</div>
                                            ) : (
                                                <table
                                                    style={{width: '100%', borderCollapse: 'collapse', fontSize: 13}}>
                                                    <thead>
                                                    <tr style={{borderBottom: '1px solid var(--border-2)'}}>
                                                        <th style={{
                                                            padding: '10px 8px',
                                                            textAlign: 'left',
                                                            color: 'var(--text-2)',
                                                            fontWeight: 500
                                                        }}>实例名称
                                                        </th>
                                                        <th style={{
                                                            padding: '10px 8px',
                                                            textAlign: 'left',
                                                            color: 'var(--text-2)',
                                                            fontWeight: 500
                                                        }}>字段
                                                        </th>
                                                        <th style={{
                                                            padding: '10px 8px',
                                                            textAlign: 'left',
                                                            color: 'var(--text-2)',
                                                            fontWeight: 500
                                                        }}>期望类型
                                                        </th>
                                                        <th style={{
                                                            padding: '10px 8px',
                                                            textAlign: 'left',
                                                            color: 'var(--text-2)',
                                                            fontWeight: 500
                                                        }}>实际值
                                                        </th>
                                                    </tr>
                                                    </thead>
                                                    <tbody>
                                                    {complianceResults.map(r => (
                                                        <tr key={r.id}
                                                            style={{borderBottom: '1px solid var(--border-3)'}}>
                                                            <td style={{
                                                                padding: '8px',
                                                                color: 'var(--text)'
                                                            }}>{r.instance_name}</td>
                                                            <td style={{
                                                                padding: '8px',
                                                                color: 'var(--text)'
                                                            }}>{r.field_label}<span style={{
                                                                color: 'var(--text-3)',
                                                                marginLeft: 4,
                                                                fontSize: 11
                                                            }}>({r.field_name}: {r.field_type})</span></td>
                                                            <td style={{
                                                                padding: '8px',
                                                                color: 'var(--accent)'
                                                            }}>{r.expected}</td>
                                                            <td style={{
                                                                padding: '8px',
                                                                color: '#ef4444',
                                                                wordBreak: 'break-all'
                                                            }}>{r.actual}</td>
                                                        </tr>
                                                    ))}
                                                    </tbody>
                                                </table>
                                            )}
                                        </div>
                                        {complianceTotal > 50 && (
                                            <div style={{
                                                display: 'flex',
                                                justifyContent: 'center',
                                                gap: 8,
                                                padding: '12px 20px',
                                                borderTop: '1px solid var(--border-2)'
                                            }}>
                                                <button className="btn btn-sm" type="button"
                                                        disabled={compliancePage <= 1} onClick={() => {
                                                    const p = compliancePage - 1;
                                                    loadComplianceResults(selectedComplianceJob.id, p, complianceFilter);
                                                }}>上一页
                                                </button>
                                                <span style={{
                                                    fontSize: 13,
                                                    padding: '4px 8px',
                                                    color: 'var(--text-2)'
                                                }}>{compliancePage} / {Math.ceil(complianceTotal / 50)}</span>
                                                <button className="btn btn-sm" type="button"
                                                        disabled={compliancePage >= Math.ceil(complianceTotal / 50)}
                                                        onClick={() => {
                                                            const p = compliancePage + 1;
                                                            loadComplianceResults(selectedComplianceJob.id, p, complianceFilter);
                                                        }}>下一页
                                                </button>
                                            </div>
                                        )}
                                    </>
                                ) : (
                                    <div style={{flex: 1, overflow: 'auto', padding: '0 20px'}}>
                                        {complianceJobs.length === 0 ? (
                                            <div style={{
                                                textAlign: 'center',
                                                padding: 40,
                                                color: 'var(--text-3)',
                                                fontSize: 13
                                            }}>暂无执行记录</div>
                                        ) : (
                                            <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 13}}>
                                                <thead>
                                                <tr style={{borderBottom: '1px solid var(--border-2)'}}>
                                                    <th style={{
                                                        padding: '10px 8px',
                                                        textAlign: 'left',
                                                        color: 'var(--text-2)',
                                                        fontWeight: 500
                                                    }}>执行时间
                                                    </th>
                                                    <th style={{
                                                        padding: '10px 8px',
                                                        textAlign: 'left',
                                                        color: 'var(--text-2)',
                                                        fontWeight: 500
                                                    }}>状态
                                                    </th>
                                                    <th style={{
                                                        padding: '10px 8px',
                                                        textAlign: 'left',
                                                        color: 'var(--text-2)',
                                                        fontWeight: 500
                                                    }}>检查总数
                                                    </th>
                                                    <th style={{
                                                        padding: '10px 8px',
                                                        textAlign: 'left',
                                                        color: 'var(--text-2)',
                                                        fontWeight: 500
                                                    }}>异常数
                                                    </th>
                                                    <th style={{
                                                        padding: '10px 8px',
                                                        textAlign: 'left',
                                                        color: 'var(--text-2)',
                                                        fontWeight: 500
                                                    }}>操作
                                                    </th>
                                                </tr>
                                                </thead>
                                                <tbody>
                                                {complianceJobs.map(job => (
                                                    <tr key={job.id}
                                                        style={{borderBottom: '1px solid var(--border-3)'}}>
                                                        <td style={{
                                                            padding: '8px',
                                                            color: 'var(--text)'
                                                        }}>{job.created_at}</td>
                                                        <td style={{padding: '8px'}}>
                                                    <span
                                                        style={{color: job.status === 'completed' ? '#22c55e' : job.status === 'failed' ? '#ef4444' : '#f59e0b'}}>
                                                        {job.status === 'completed' ? '已完成' : job.status === 'failed' ? '失败' : '进行中'}
                                                    </span>
                                                        </td>
                                                        <td style={{
                                                            padding: '8px',
                                                            color: 'var(--text)'
                                                        }}>{job.total_count || 0}</td>
                                                        <td style={{
                                                            padding: '8px',
                                                            color: (job.fail_count || 0) > 0 ? '#ef4444' : '#22c55e'
                                                        }}>{job.fail_count || 0}</td>
                                                        <td style={{padding: '8px'}}>
                                                            <button className="btn btn-sm" type="button"
                                                                    onClick={() => handleSelectComplianceJob(job)}>查看详情
                                                            </button>
                                                        </td>
                                                    </tr>
                                                ))}
                                                </tbody>
                                            </table>
                                        )}
                                        {complianceJobsTotal > 20 && (
                                            <div style={{
                                                display: 'flex',
                                                justifyContent: 'center',
                                                gap: 8,
                                                padding: '12px 0',
                                                borderTop: '1px solid var(--border-2)'
                                            }}>
                                                <button className="btn btn-sm" type="button"
                                                        disabled={complianceJobsPage <= 1}
                                                        onClick={() => loadComplianceJobs(complianceJobsPage - 1)}>上一页
                                                </button>
                                                <span style={{
                                                    fontSize: 13,
                                                    padding: '4px 8px',
                                                    color: 'var(--text-2)'
                                                }}>{complianceJobsPage} / {Math.ceil(complianceJobsTotal / 20)}</span>
                                                <button className="btn btn-sm" type="button"
                                                        disabled={complianceJobsPage >= Math.ceil(complianceJobsTotal / 20)}
                                                        onClick={() => loadComplianceJobs(complianceJobsPage + 1)}>下一页
                                                </button>
                                            </div>
                                        )}
                                    </div>
                                )}
                            </div>
                        </div>,
                        document.body
                    )}
                </div>
            </div>
            {complianceToast && (
                <div style={{
                    position: 'fixed',
                    top: 20,
                    left: '50%',
                    transform: 'translateX(-50%)',
                    zIndex: 9999,
                    padding: '10px 24px',
                    borderRadius: 8,
                    fontSize: 13,
                    fontWeight: 500,
                    color: '#fff',
                    background: complianceToast.type === 'error' ? '#ef4444' : '#22c55e',
                    boxShadow: '0 4px 12px rgba(0,0,0,0.15)'
                }}>
                    {complianceToast.type === 'error' ?
                        <i className="bi bi-exclamation-circle" style={{marginRight: 6}}/> :
                        <i className="bi bi-check-circle" style={{marginRight: 6}}/>}{complianceToast.msg}
                </div>
            )}
            {batchDeleteToast && (
                <div style={{
                    position: 'fixed',
                    top: 20,
                    left: '50%',
                    transform: 'translateX(-50%)',
                    zIndex: 9999,
                    padding: '10px 24px',
                    borderRadius: 8,
                    fontSize: 13,
                    fontWeight: 500,
                    color: '#fff',
                    background: batchDeleteToast.type === 'error' ? '#ef4444' : '#22c55e',
                    boxShadow: '0 4px 12px rgba(0,0,0,0.15)'
                }}>
                    {batchDeleteToast.type === 'error' ?
                        <i className="bi bi-exclamation-circle" style={{marginRight: 6}}/> :
                        <i className="bi bi-check-circle" style={{marginRight: 6}}/>}{batchDeleteToast.msg}
                </div>
            )}
            {/* 批量删除确认：点「确定」后弹窗立即关闭，工具栏按钮显示「删除中...」，页面保持可交互 */}
            <Modal
                open={batchDeleteConfirm.open}
                onClose={closeBatchDeleteConfirm}
                title="批量删除确认"
                type="confirm"
                width={460}
                closable={!batchDeleteConfirm.loading}
                footer={
                    <>
                        <button
                            className="btn btn-default"
                            type="button"
                            onClick={closeBatchDeleteConfirm}
                            disabled={batchDeleteConfirm.loading}
                        >
                            取消
                        </button>
                        <button
                            className="btn"
                            type="button"
                            onClick={handleBatchDelete}
                            disabled={batchDeleteConfirm.loading}
                            style={{
                                background: batchDeleteConfirm.loading ? '#f87171' : '#ef4444',
                                color: '#fff',
                                borderColor: batchDeleteConfirm.loading ? '#f87171' : '#ef4444',
                                minWidth: 108,
                            }}
                        >
                            {batchDeleteConfirm.loading ? (
                                <>
                                    <i className="bi bi-arrow-repeat spin" style={{marginRight: 6}}/>
                                    删除中...
                                </>
                            ) : '确定删除'}
                        </button>
                    </>
                }
            >
                <p style={{margin: '0 0 10px', fontSize: 14, color: 'var(--text)', lineHeight: 1.7}}>
                    确定删除已选中的 <b style={{color: '#ef4444'}}>{batchDeleteConfirm.count}</b> 条模型实例吗？删除后不可恢复。
                </p>
                <div style={{
                    maxHeight: 140, overflow: 'auto', padding: '8px 10px', borderRadius: 6,
                    border: '1px solid var(--border-2)', background: 'var(--surface-2)',
                    fontSize: 12, color: 'var(--text-2)', lineHeight: 1.8,
                }}>
                    {instances.filter(i => selectedInstanceIds.includes(i.id)).slice(0, 8).map(i => (
                        <div key={i.id}>
                            {i.data?.name || i.data?.label || i.name || i.data?.display_name || String(i.id).slice(0, 8)}
                        </div>
                    ))}
                    {batchDeleteConfirm.count > 8 && (
                        <div style={{color: 'var(--text-3)'}}>… 其余 {batchDeleteConfirm.count - 8} 条</div>
                    )}
                </div>
                {batchDeleteConfirm.loading && (
                    <p style={{margin: '10px 0 0', fontSize: 12, color: 'var(--text-3)'}}>
                        正在逐条删除，请勿关闭窗口…
                    </p>
                )}
            </Modal>
            {editingApproval && (
                <div className="modal-overlay" onClick={() => setEditingApproval(null)}>
                    <div className="modal-box" style={{maxWidth: 600, width: '90%'}} onClick={e => e.stopPropagation()}>
                        <div className="modal-accent"/>
                        <div style={{
                            padding: '16px 20px',
                            borderBottom: '1px solid var(--border)',
                            display: 'flex',
                            justifyContent: 'space-between',
                            alignItems: 'center'
                        }}>
                            <strong>编辑待审批数据</strong>
                            <button className="btn-icon" onClick={() => setEditingApproval(null)}><i
                                className="bi bi-x-lg"></i></button>
                        </div>
                        <div style={{padding: 16}}>
                            <div style={{
                                fontSize: 12,
                                color: 'var(--text-3)',
                                marginBottom: 8
                            }}>模型：{editingApproval.model_name} · 提交人：{editingApproval.username}</div>
                            <textarea
                                value={approvalEditData}
                                onChange={e => setApprovalEditData(e.target.value)}
                                style={{
                                    width: '100%',
                                    minHeight: 300,
                                    fontFamily: 'monospace',
                                    fontSize: 12,
                                    padding: 10,
                                    borderRadius: 6,
                                    border: '1px solid var(--border)',
                                    background: 'var(--surface-2)',
                                    color: 'var(--text)',
                                    resize: 'vertical',
                                    boxSizing: 'border-box'
                                }}
                            />
                        </div>
                        <div style={{
                            padding: '12px 20px',
                            borderTop: '1px solid var(--border)',
                            display: 'flex',
                            justifyContent: 'flex-end',
                            gap: 8
                        }}>
                            <button className="btn btn-sm btn-default" onClick={() => setEditingApproval(null)}>取消
                            </button>
                            <button className="btn btn-sm btn-primary" onClick={handleSaveApprovalEdit}>保存</button>
                        </div>
                    </div>
                </div>
            )}
            <Modal
                open={alertHistoryModal.open}
                onClose={() => setAlertHistoryModal({open: false, field: null, tasks: []})}
                title={`告警执行历史 - ${alertHistoryModal.field?.label || alertHistoryModal.field?.name || ''}`}
                size="large"
                footer={
                    <button
                        type="button"
                        className="btn btn-default"
                        onClick={() => setAlertHistoryModal({open: false, field: null, tasks: []})}
                    >
                        关闭
                    </button>
                }
            >
                {(!alertHistoryModal.tasks || alertHistoryModal.tasks.length === 0) ? (
                    <div style={{padding: '36px 0', textAlign: 'center', color: 'var(--text-3)'}}>
                        <i className="bi bi-bell-slash"
                           style={{fontSize: 32, display: 'block', marginBottom: 8, opacity: 0.5}}></i>
                        暂无该字段的告警执行记录
                    </div>
                ) : (
                    <div style={{
                        maxHeight: '60vh',
                        overflowY: 'auto',
                        display: 'flex',
                        flexDirection: 'column',
                        gap: 12,
                        paddingRight: 4
                    }}>
                        {alertHistoryModal.tasks.map((task) => {
                            const statusConfig = {
                                sent: {
                                    label: '已发送',
                                    bg: 'rgba(34, 197, 94, 0.12)',
                                    color: '#22c55e',
                                    icon: 'bi-check-circle-fill'
                                },
                                failed: {
                                    label: '发送失败',
                                    bg: 'rgba(239, 68, 68, 0.12)',
                                    color: '#ef4444',
                                    icon: 'bi-x-circle-fill'
                                },
                                pending: {
                                    label: '等待触发',
                                    bg: 'rgba(59, 130, 246, 0.12)',
                                    color: '#3b82f6',
                                    icon: 'bi-clock-history'
                                },
                            }[task.status] || {
                                label: task.status || '未知',
                                bg: 'rgba(128, 128, 128, 0.12)',
                                color: 'var(--text-3)',
                                icon: 'bi-info-circle'
                            };

                            let notifyNames = [];
                            if (task.notify_config_ids && Array.isArray(task.notify_config_ids)) {
                                const flattened = [
                                    {
                                        id: 'internal_message',
                                        name: '站内信（广播通知）',
                                    }
                                ];
                                (notificationConfigs || []).forEach((c) => {
                                    const hasItems = c?.config?.items && Array.isArray(c.config.items) && c.config.items.length > 0;
                                    if (hasItems) {
                                        c.config.items.forEach((item) => {
                                            flattened.push({
                                                id: `${c.config_type}:${item.id}`,
                                                legacyId: c.id,
                                                name: item.name || c.name || c.config_type,
                                            });
                                        });
                                    } else {
                                        flattened.push({
                                            id: c.id,
                                            legacyId: c.id,
                                            name: c.name || c.config_type,
                                        });
                                    }
                                });
                                notifyNames = task.notify_config_ids.map((cid) => {
                                    const found = flattened.find((f) => f.id === cid || f.legacyId === cid)
                                        || flattened.find((f) => f.id === `internal_message:${cid}` || f.id === `internal-message:${cid}`);
                                    return found ? found.name : cid;
                                });
                            }

                            return (
                                <div
                                    key={task.id}
                                    style={{
                                        border: '1px solid var(--border-2)',
                                        borderRadius: 8,
                                        background: 'var(--surface-2, rgba(128,128,128,0.04))',
                                        padding: '12px 14px',
                                        fontSize: 13,
                                        display: 'flex',
                                        flexDirection: 'column',
                                        gap: 8,
                                    }}
                                >
                                    <div style={{
                                        display: 'flex',
                                        alignItems: 'center',
                                        justifyContent: 'space-between',
                                        flexWrap: 'wrap',
                                        gap: 6
                                    }}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                                        <span
                                            style={{
                                                display: 'inline-flex',
                                                alignItems: 'center',
                                                gap: 4,
                                                padding: '2px 8px',
                                                borderRadius: 12,
                                                fontSize: 12,
                                                fontWeight: 500,
                                                background: statusConfig.bg,
                                                color: statusConfig.color,
                                            }}
                                        >
                                            <i className={`bi ${statusConfig.icon}`}></i>
                                            {statusConfig.label}
                                        </span>
                                            {task.alert_time && (
                                                <span style={{color: 'var(--text-2)', fontSize: 12}}>
                                                计划触发时间：<strong>{task.alert_time}</strong>
                                            </span>
                                            )}
                                        </div>
                                        <span style={{fontSize: 11, color: 'var(--text-3)'}}>
                                        创建于：{task.created_at || '—'}
                                    </span>
                                    </div>

                                    <div style={{
                                        display: 'grid',
                                        gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))',
                                        gap: 8,
                                        fontSize: 12,
                                        background: 'var(--surface-1)',
                                        padding: '8px 10px',
                                        borderRadius: 6,
                                        border: '1px solid var(--border)'
                                    }}>
                                        <div>
                                            <span style={{color: 'var(--text-3)'}}>字段值：</span>
                                            <span style={{color: 'var(--text)'}}>{task.field_value || '—'}</span>
                                        </div>
                                        <div>
                                            <span style={{color: 'var(--text-3)'}}>重试次数：</span>
                                            <span style={{color: 'var(--text)'}}>{task.attempts ?? 0} 次</span>
                                        </div>
                                        {notifyNames.length > 0 && (
                                            <div style={{
                                                gridColumn: '1 / -1',
                                                display: 'flex',
                                                alignItems: 'center',
                                                gap: 4,
                                                flexWrap: 'wrap'
                                            }}>
                                                <span style={{color: 'var(--text-3)'}}>通知方式：</span>
                                                {notifyNames.map((n, i) => (
                                                    <span key={i} style={{
                                                        padding: '1px 6px',
                                                        borderRadius: 4,
                                                        background: 'var(--accent-bg, rgba(79,124,255,0.1))',
                                                        color: 'var(--accent, #4f7cff)',
                                                        fontSize: 11
                                                    }}>
                                                    {n}
                                                </span>
                                                ))}
                                            </div>
                                        )}
                                    </div>

                                    {task.last_error && (
                                        <div
                                            style={{
                                                fontSize: 12,
                                                color: '#ef4444',
                                                background: 'rgba(239, 68, 68, 0.08)',
                                                padding: '8px 10px',
                                                borderRadius: 6,
                                                border: '1px solid rgba(239, 68, 68, 0.2)',
                                                wordBreak: 'break-all',
                                            }}
                                        >
                                            <i className="bi bi-exclamation-octagon-fill" style={{marginRight: 6}}></i>
                                            <strong>失败原因：</strong>{task.last_error}
                                        </div>
                                    )}
                                </div>
                            );
                        })}
                    </div>
                )}
            </Modal>

            {showHiddenModelsModal && (
                <Modal open={showHiddenModelsModal} onClose={() => setShowHiddenModelsModal(false)}
                       width={680}
                       icon={<i className="bi bi-eye-slash" />}
                       title={`隐藏模型列表 (${hiddenModels.length})`}>
                    <div style={{minWidth: 420}}>
                        <div style={{marginBottom: 12}}>
                            <div className="hidden-modal-search-wrap">
                                <i className="bi bi-search hidden-modal-search-icon" />
                                <input
                                    type="text"
                                    className="hidden-modal-search-input"
                                    placeholder="搜索隐藏模型..."
                                    value={hiddenModelSearchQuery}
                                    onChange={(e) => setHiddenModelSearchQuery(e.target.value)}
                                />
                                {hiddenModelSearchQuery && (
                                    <i
                                        className="bi bi-x-circle-fill hidden-modal-search-clear"
                                        onClick={() => setHiddenModelSearchQuery('')}
                                    />
                                )}
                            </div>
                        </div>
                        <div style={{maxHeight: 380, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 6}}>
                            {filteredHiddenModels.length === 0 ? (
                                <div style={{textAlign: 'center', color: 'var(--text-3, #94a3b8)', padding: '24px 0', fontSize: 13}}>
                                    {hiddenModelSearchQuery ? '未找到匹配的隐藏模型' : '暂无隐藏模型'}
                                </div>
                            ) : (
                                filteredHiddenModels.map((m) => (
                                    <div
                                        key={m.id}
                                        onClick={() => {
                                            setSelectedModelId(m.id);
                                            setShowHiddenModelsModal(false);
                                        }}
                                        style={{
                                            display: 'flex',
                                            alignItems: 'center',
                                            justifyContent: 'space-between',
                                            padding: '8px 12px',
                                            borderRadius: 6,
                                            border: '1px solid var(--border-color, #e2e8f0)',
                                            background: selectedModelId === m.id ? 'var(--primary-light, #f0fdf4)' : 'var(--card-bg, #fff)',
                                            cursor: 'pointer',
                                            transition: 'background-color 0.15s'
                                        }}
                                        onMouseEnter={(e) => e.currentTarget.style.borderColor = 'var(--primary-color, #10b981)'}
                                        onMouseLeave={(e) => e.currentTarget.style.borderColor = 'var(--border-color, #e2e8f0)'}
                                    >
                                        <div style={{display: 'flex', alignItems: 'center', gap: 8, minWidth: 0}}>
                                            <i className="bi bi-box" style={{color: 'var(--text-3, #94a3b8)'}}></i>
                                            <div style={{minWidth: 0}}>
                                                <div style={{fontSize: 13, fontWeight: 500, color: 'var(--text-1, #0f172a)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', display: 'flex', alignItems: 'center', gap: 6}}>
                                                    <span>{m.name}</span>
                                                    <span className="badge badge-amber" style={{
                                                        fontSize: 10,
                                                        padding: '1px 6px',
                                                        borderRadius: 8,
                                                        display: 'inline-flex',
                                                        alignItems: 'center',
                                                        gap: 3,
                                                        fontWeight: 400
                                                    }}>
                                                        <i className="bi bi-eye-slash" style={{fontSize: 9}}></i> 隐藏模型
                                                    </span>
                                                </div>
                                                <div style={{fontSize: 11, color: 'var(--text-3, #94a3b8)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>
                                                    {m.model_id}
                                                </div>
                                            </div>
                                        </div>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0}}>
                                            <span style={{fontSize: 11, background: 'var(--bg-3, #f1f5f9)', color: 'var(--text-secondary, #64748b)', padding: '2px 6px', borderRadius: 4}}>
                                                {m.category_l1 || '未分类'}
                                            </span>
                                            <span style={{fontSize: 12, color: 'var(--primary-color, #10b981)', fontWeight: 500}}>
                                                查看数据 &rarr;
                                            </span>
                                        </div>
                                    </div>
                                ))
                            )}
                        </div>
                    </div>
                </Modal>
            )}

            {showAuthModal && (
                <Modal
                    open={showAuthModal}
                    onClose={() => setShowAuthModal(false)}
                    width={560}
                    icon={<i className="bi bi-shield-lock" />}
                    title={`实例权限分配 (${authModalTargets.length} 条)`}
                >
                    <div style={{minWidth: 420}}>
                        <div style={{marginBottom: 16, padding: '10px 14px', background: 'var(--surface-2)', border: '1px solid var(--border-2)', borderRadius: 8, fontSize: 13, color: 'var(--text-2)'}}>
                            目标实例：<strong>{authModalTargets.map(t => t.name || t.id).slice(0, 3).join(', ')}{authModalTargets.length > 3 ? ` 等 ${authModalTargets.length} 条` : ''}</strong>
                        </div>
                        <div style={{marginBottom: 14}}>
                            <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 8}}>主体类型</label>
                            <div style={{display: 'flex', gap: 20, alignItems: 'center'}}>
                                <label style={{display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer', margin: 0, textTransform: 'none', letterSpacing: 'normal'}}>
                                    <input
                                        type="radio"
                                        name="auth_sub_type"
                                        checked={authForm.subject_type === 'user'}
                                        onChange={() => setAuthForm(prev => ({...prev, subject_type: 'user', subject_id: authUsers[0]?.id || ''}))}
                                        style={{width: 'auto', margin: 0}}
                                    />
                                    <span>用户</span>
                                </label>
                                <label style={{display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer', margin: 0, textTransform: 'none', letterSpacing: 'normal'}}>
                                    <input
                                        type="radio"
                                        name="auth_sub_type"
                                        checked={authForm.subject_type === 'role'}
                                        onChange={() => setAuthForm(prev => ({...prev, subject_type: 'role', subject_id: authRoles[0]?.id || ''}))}
                                        style={{width: 'auto', margin: 0}}
                                    />
                                    <span>角色</span>
                                </label>
                                <label style={{display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer', margin: 0, textTransform: 'none', letterSpacing: 'normal'}}>
                                    <input
                                        type="radio"
                                        name="auth_sub_type"
                                        checked={authForm.subject_type === 'group'}
                                        onChange={() => setAuthForm(prev => ({...prev, subject_type: 'group', subject_id: authGroups[0]?.id || ''}))}
                                        style={{width: 'auto', margin: 0}}
                                    />
                                    <span>用户组</span>
                                </label>
                            </div>
                        </div>

                        <div className="form-group" style={{marginBottom: 14}}>
                            <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>选择主体</label>
                            <select
                                className="form-control"
                                value={authForm.subject_id}
                                onChange={e => setAuthForm(prev => ({...prev, subject_id: e.target.value}))}
                                style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-color, #cbd5e1)'}}
                            >
                                <option value="">-- 请选择 --</option>
                                {authForm.subject_type === 'user' && authUsers.map(u => (
                                    <option key={u.id} value={u.id}>{u.username}{u.display_name ? ` (${u.display_name})` : ''}</option>
                                ))}
                                {authForm.subject_type === 'role' && authRoles.map(r => (
                                    <option key={r.id} value={r.id}>{r.name}{r.description ? ` (${r.description})` : ''}</option>
                                ))}
                                {authForm.subject_type === 'group' && authGroups.map(g => (
                                    <option key={g.id} value={g.id}>{g.name}{g.description ? ` (${g.description})` : ''}</option>
                                ))}
                            </select>
                        </div>

                        <div className="form-group" style={{marginBottom: 20}}>
                            <label style={{display: 'block', fontSize: 13, fontWeight: 500, marginBottom: 6}}>赋予权限</label>
                            <select
                                className="form-control"
                                value={authForm.permission_code}
                                onChange={e => setAuthForm(prev => ({...prev, permission_code: e.target.value}))}
                                style={{width: '100%', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-color, #cbd5e1)'}}
                            >
                                <option value="model-instance:read">只读查看 (model-instance:read)</option>
                                <option value="model-instance:update">可编辑/更新 (model-instance:update)</option>
                                <option value="model-instance:delete">可删除 (model-instance:delete)</option>
                            </select>
                        </div>

                        <div style={{display: 'flex', justifyContent: 'flex-end', gap: 10}}>
                            <button className="btn btn-default" onClick={() => setShowAuthModal(false)}>取消</button>
                            <button className="btn btn-default" onClick={handleSaveAuth} disabled={authLoading}>
                                {authLoading ? '保存中...' : '确定授权'}
                            </button>
                        </div>
                    </div>
                </Modal>
            )}
        </>
    );
}
