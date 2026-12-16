import React, {useState, useEffect, useCallback, useMemo, useRef} from 'react';
import {useNavigate, useParams, useLocation} from 'react-router-dom';
import {api, getStoredAuthToken} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import {getAiGraphApiBase, getCmdbApiBase} from '../config';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import ModelChainEditor, {chainToGraph, flattenGraph} from '../components/ModelChainEditor';
import {copyText} from '../utils/clipboard';
import * as XLSX from 'xlsx-js-style';

const RELATION_TYPE_LABELS = {
    oneToOne: '一对一',
    oneToMany: '一对多',
    manyToOne: '多对一',
    manyToMany: '多对多',
};

// 系统列的中文展示名（模型字段定义里没有 label，表头兜底用；
// 带「系统」后缀避免与模型自定义的 createTime/updateTime 业务字段撞名）
const SYS_FIELD_LABELS = {
    id: '实例ID',
    user_id: '所属用户',
    model_id: '模型标识',
    model_definition_id: '所属模型',
    created_at: '创建时间(系统)',
    updated_at: '更新时间(系统)',
    status: '状态',
    creator: '创建人',
};

const FIELD_TYPE_LABELS = {
    string: '字符串',
    number: '数字',
    float: '浮点数',
    boolean: '布尔值',
    date: '日期',
    datetime: '日期时间',
    text: '长文本',
    json: 'JSON',
    struct: '结构体',
    array: '数组',
    enum: '枚举',
    relation: '关联关系',
    password: '密码',
};

function formatDateTime(value) {
    if (!value) return '—';
    const date = new Date(value.includes('T') ? value : value.replace(' ', 'T'));
    if (isNaN(date.getTime())) return value;
    return date.toLocaleString('zh-CN');
}

// 编辑器顶栏的「一键复制」图标按钮：复制完整视图ID，并在 1.5s 内以勾号反馈。
function CopyViewIdButton({value}) {
    const [copied, setCopied] = useState(false);
    const timerRef = useRef(null);

    useEffect(() => () => clearTimeout(timerRef.current), []);
    useEffect(() => {
        // 切换视图时立即清除上一次的「已复制」状态
        setCopied(false);
        clearTimeout(timerRef.current);
    }, [value]);

    const handleCopy = () => {
        if (!value) return;
        copyText(value).then(() => {
            setCopied(true);
            clearTimeout(timerRef.current);
            timerRef.current = setTimeout(() => setCopied(false), 1500);
        });
    };

    return (
        <button
            type="button"
            className="btn"
            onClick={handleCopy}
            title="一键复制视图ID"
            style={{
                padding: '2px 7px', fontSize: 13, lineHeight: 1.5,
                color: copied ? '#16a34a' : 'var(--text-3)',
                borderColor: copied ? '#16a34a' : 'var(--border-2)',
            }}
        >
            <i className={`bi ${copied ? 'bi-check-lg' : 'bi-clipboard'}`}/>
        </button>
    );
}

function ChatDialog({graphId, graphName, onClose}) {
    const [messages, setMessages] = useState([]);
    const [input, setInput] = useState('');
    const [loading, setLoading] = useState(false);
    const chatRef = useRef(null);

    useEffect(() => {
        if (chatRef.current) {
            chatRef.current.scrollTop = chatRef.current.scrollHeight;
        }
    }, [messages]);

    const handleSend = async () => {
        const text = input.trim();
        if (!text || loading) return;
        setInput('');
        setMessages(prev => [...prev, {role: 'user', content: text}]);
        setLoading(true);

        const base = getAiGraphApiBase();
        const token = localStorage.getItem('promptflow_auth_token');

        try {
            const resp = await fetch(`${base}/api/graph/query`, {
                method: 'POST',
                headers: {'Content-Type': 'application/json', 'Authorization': `Bearer ${token}`},
                body: JSON.stringify({graph_id: graphId, raw_text: text}),
            });
            const data = await resp.json();
            if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`);

            const dirLabel = data.direction === 'forward' ? '正向' : '反向';
            setMessages(prev => [...prev, {
                role: 'assistant',
                sql: data.sql?.query || '',
                desc: data.sql?.description || '',
                results: data.results || [],
                summary: data.summary || '',
                dirLabel,
                instanceId: data.search_term || '',
            }]);
        } catch (err) {
            setMessages(prev => [...prev, {role: 'assistant', content: `请求失败: ${err.message}`}]);
        } finally {
            setLoading(false);
        }
    };

    return (
        <div style={{
            position: 'fixed', inset: 0, zIndex: 9999,
            background: 'rgba(0,0,0,0.4)',
            display: 'flex', alignItems: 'center', justifyContent: 'center',
        }}>
            <div style={{
                width: 780, maxWidth: '92vw', height: '85vh',
                background: 'var(--surface)', borderRadius: 12,
                display: 'flex', flexDirection: 'column',
                border: '1px solid var(--border-2)',
                boxShadow: '0 8px 32px rgba(0,0,0,0.2)',
            }}>
                <div style={{
                    padding: '14px 20px',
                    borderBottom: '1px solid var(--border-2)',
                    display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                }}>
                    <strong><i className="bi bi-chat-dots" style={{marginRight: 6}}/>视图查询</strong>
                    <span style={{fontSize: 12, color: 'var(--text-3)', flex: 1, marginLeft: 8}}>
                        视图：{graphName}
                    </span>
                    <button className="btn" onClick={onClose} style={{padding: '2px 10px', fontSize: 13}}>
                        <i className="bi bi-x-lg"/>
                    </button>
                </div>
                <div ref={chatRef} style={{
                    flex: 1, overflow: 'auto', padding: 16,
                    display: 'flex', flexDirection: 'column', gap: 16,
                }}>
                    {messages.length === 0 && (
                        <div style={{textAlign: 'center', color: 'var(--text-3)', fontSize: 13, paddingTop: 40, lineHeight: 2}}>
                            请输入实例 ID 查询关联数据<br/>
                            例如：<code style={{background: 'var(--surface-2)', padding: '2px 6px', borderRadius: 4}}>正向查询 instance-001</code>&nbsp;
                            <code style={{background: 'var(--surface-2)', padding: '2px 6px', borderRadius: 4}}>查询admin</code>
                        </div>
                    )}
                    {messages.map((m, i) => (
                        <div key={i}>
                            {m.role === 'user' ? (
                                <div style={{
                                    padding: '8px 14px',
                                    borderRadius: 10,
                                    background: 'var(--accent)',
                                    color: '#fff',
                                    fontSize: 14,
                                    lineHeight: 1.5,
                                    width: 'fit-content',
                                    maxWidth: '80%',
                                    marginLeft: 'auto',
                                }}>{m.content}</div>
                            ) : m.sql ? (
                                <div style={{display: 'flex', flexDirection: 'column', gap: 12}}>
                                    <div style={{
                                        fontSize: 12,
                                        color: 'var(--text-3)',
                                        display: 'flex', gap: 12,
                                    }}>
                                        <span><i className="bi bi-arrow-right"/> {m.dirLabel}</span>
                                        <span><i className="bi bi-box"/> {m.instanceId}</span>
                                        {m.desc && <span><i className="bi bi-info-circle"/> {m.desc}</span>}
                                        <span><i className="bi bi-table"/> {m.results.length} 条结果</span>
                                    </div>

                                    <details open>
                                        <summary style={{
                                            cursor: 'pointer',
                                            fontSize: 12,
                                            color: 'var(--text-3)',
                                            userSelect: 'none',
                                        }}>
                                            <i className="bi bi-code-slash"/> SQL 语句
                                        </summary>
                                        <div style={{
                                            marginTop: 8,
                                            background: '#1e1e2e',
                                            borderRadius: 8,
                                            padding: 16,
                                            overflow: 'auto',
                                            position: 'relative',
                                        }}>
                                            <button className="btn" style={{
                                                position: 'absolute', top: 8, right: 8,
                                                fontSize: 11, padding: '2px 8px', opacity: 0.7,
                                            }}
                                                    onClick={() => navigator.clipboard.writeText(m.sql)}>
                                                <i className="bi bi-clipboard"/>
                                            </button>
                                            <pre style={{
                                                margin: 0,
                                                color: '#cdd6f4',
                                                fontSize: 13,
                                                fontFamily: "'JetBrains Mono', 'Fira Code', monospace",
                                                lineHeight: 1.6,
                                                whiteSpace: 'pre',
                                            }}>{m.sql}</pre>
                                        </div>
                                    </details>

                                    <details open={m.results.length > 0}>
                                        <summary style={{
                                            cursor: 'pointer',
                                            fontSize: 12,
                                            color: 'var(--text-3)',
                                            userSelect: 'none',
                                        }}>
                                            <i className="bi bi-table"/> 查询结果（{m.results.length} 条）
                                        </summary>
                                        <div style={{
                                            marginTop: 8,
                                            overflow: 'auto',
                                            border: '1px solid var(--border-2)',
                                            borderRadius: 8,
                                        }}>
                                            {m.results.length === 0 ? (
                                                <div style={{padding: '16px', textAlign: 'center', color: 'var(--text-3)', fontSize: 13}}>
                                                    未找到匹配数据
                                                </div>
                                            ) : m.results[0].error ? (
                                                <div style={{padding: '12px 16px', color: '#ef4444', fontSize: 13, whiteSpace: 'pre-wrap'}}>
                                                    <i className="bi bi-exclamation-triangle"/> 查询执行错误：{m.results[0].error}
                                                </div>
                                            ) : (
                                                <>
                                                    <table style={{
                                                        width: '100%',
                                                        borderCollapse: 'collapse',
                                                        fontSize: 12,
                                                    }}>
                                                        <thead>
                                                            <tr style={{background: 'var(--surface-2)'}}>
                                                                {Object.keys(m.results[0]).map(col => (
                                                                    <th key={col} style={{
                                                                        padding: '8px 12px',
                                                                        textAlign: 'left',
                                                                        borderBottom: '1px solid var(--border-2)',
                                                                        fontWeight: 600,
                                                                        whiteSpace: 'nowrap',
                                                                    }}>{col}</th>
                                                                ))}
                                                            </tr>
                                                        </thead>
                                                        <tbody>
                                                            {m.results.slice(0, 50).map((row, ri) => (
                                                                <tr key={ri}
                                                                    style={{background: ri % 2 === 0 ? 'var(--surface)' : 'var(--surface-2)'}}>
                                                                    {Object.values(row).map((val, ci) => (
                                                                        <td key={ci} style={{
                                                                            padding: '6px 12px',
                                                                            borderBottom: '1px solid var(--border-2)',
                                                                            maxWidth: 200,
                                                                            overflow: 'hidden',
                                                                            textOverflow: 'ellipsis',
                                                                            whiteSpace: 'nowrap',
                                                                        }}>{formatCellValue(val)}</td>
                                                                    ))}
                                                                </tr>
                                                            ))}
                                                        </tbody>
                                                    </table>
                                                    {m.results.length > 50 && (
                                                        <div style={{padding: '8px 12px', fontSize: 11, color: 'var(--text-3)', textAlign: 'center', borderTop: '1px solid var(--border-2)'}}>
                                                            仅显示前 50 条，共 {m.results.length} 条
                                                        </div>
                                                    )}
                                                </>
                                            )}
                                        </div>
                                    </details>

                                    {m.summary && (
                                        <div style={{
                                            padding: '12px 16px',
                                            background: 'rgba(99,102,241,0.08)',
                                            border: '1px solid rgba(99,102,241,0.2)',
                                            borderRadius: 8,
                                            fontSize: 14,
                                            lineHeight: 1.6,
                                            color: 'var(--text)',
                                        }}>
                                            <i className="bi bi-stars" style={{marginRight: 6, color: 'var(--accent)'}}/>
                                            {m.summary}
                                        </div>
                                    )}
                                </div>
                            ) : (
                                <div style={{
                                    padding: '8px 14px',
                                    borderRadius: 10,
                                    background: 'var(--surface-2)',
                                    color: 'var(--text)',
                                    fontSize: 14,
                                    lineHeight: 1.5,
                                    whiteSpace: 'pre-wrap',
                                    width: 'fit-content',
                                    maxWidth: '80%',
                                }}>{m.content}</div>
                            )}
                        </div>
                    ))}
                    {loading && (
                        <div style={{
                            padding: '8px 14px',
                            borderRadius: 10,
                            background: 'var(--surface-2)',
                            color: 'var(--text-3)',
                            fontSize: 13,
                            width: 'fit-content',
                            display: 'flex', alignItems: 'center', gap: 10,
                        }}>
                            <div className="chat-spinner"/>
                            正在查询并生成总结…
                        </div>
                    )}
                </div>
                <div style={{
                    padding: '10px 16px',
                    borderTop: '1px solid var(--border-2)',
                    display: 'flex', gap: 8,
                }}>
                    <input
                        value={input}
                        onChange={e => setInput(e.target.value)}
                        placeholder="输入查询内容，如：正向查询 instance-001"
                        disabled={loading}
                        style={{flex: 1, padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border-2)', background: 'var(--surface)', color: 'var(--text)', fontSize: 13}}
                    />
                    <button className="btn btn-default" onClick={handleSend} disabled={loading}
                            style={{padding: '8px 16px', fontSize: 13}}>
                        {loading ? <i className="bi bi-hourglass-split"/> : <i className="bi bi-send-fill"/>}
                    </button>
                </div>
            </div>
        </div>
    );
}

function ViewDialog({graph, models, onClose}) {
    const [loading, setLoading] = useState(false);
    const [result, setResult] = useState(null);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(() => {
        const saved = Number(localStorage.getItem('aiGraphPageSize'));
        return [10, 20, 50, 100, 500].includes(saved) ? saved : 10;
    });

    const [detailItem, setDetailItem] = useState(null);
    const [searchInput, setSearchInput] = useState('');
    const [searchQuery, setSearchQuery] = useState('');
    const [statusFilters, setStatusFilters] = useState({});
    const [userNames, setUserNames] = useState({});

    const nodes = graph.nodes || [];

    // 组件内部兜底：models 由父组件按需加载，可能为空，这里自行拉取一次，用于表头展示真实名称
    const [localModels, setLocalModels] = useState([]);
    useEffect(() => {
        if (models && models.length > 0) return;
        let cancelled = false;
        api.listModels({per_page: 10000}).then(data => {
            if (!cancelled) setLocalModels(data.items || data || []);
        }).catch(() => {});
        return () => { cancelled = true; };
    }, []);

    const allModels = (models && models.length > 0) ? models : localModels;

    // 列键格式为 "模型标识.字段名"（模型重复出现时为 "模型标识_2.字段名"），
    // 展示时映射为 "模型名.字段显示名"
    const colDisplayNames = useMemo(() => {
        const modelIndex = new Map();
        allModels.forEach(m => {
            const entry = {name: m.name || m.model_id, fields: Array.isArray(m.fields) ? m.fields : []};
            if (m.id) modelIndex.set(String(m.id), entry);
            if (m.model_id) modelIndex.set(String(m.model_id), entry);
        });
        const graphEntry = (modelId) => {
            const hit = nodes.find(n => String(n.model_id) === String(modelId));
            return hit ? {name: hit.model_name || hit.model_id, fields: []} : null;
        };
        const resolveModel = (key) => {
            const base = key.replace(/_\d+$/, '');
            return modelIndex.get(key) || modelIndex.get(base) || graphEntry(base);
        };
        const map = {};
        if (!result?.merged) return map;
        result.merged.forEach(item => {
            if (!item.flat) return;
            Object.keys(item.flat).forEach(k => {
                if (map[k]) return;
                const dot = k.indexOf('.');
                if (dot <= 0) return;
                const modelKey = k.slice(0, dot);
                const field = k.slice(dot + 1);
                const m = resolveModel(modelKey);
                if (!m) return;
                const f = (m.fields || []).find(x => String(x.name) === field);
                const fieldLabel = (f && (f.label || f.name)) || SYS_FIELD_LABELS[field] || field;
                map[k] = `${m.name}.${fieldLabel}`;
            });
        });
        return map;
    }, [result, allModels, graph.nodes]);

    const colLabel = (key) => colDisplayNames[key] || key;

    // 模型标识（主键 id 或 model_id 编码）→ 模型名
    const modelNameIndex = useMemo(() => {
        const map = {};
        allModels.forEach(m => {
            const name = m.name || m.model_id;
            if (m.id) map[String(m.id)] = name;
            if (m.model_id) map[String(m.model_id)] = name;
        });
        nodes.forEach(n => {
            if (n.model_id) map[String(n.model_id)] = n.model_name || n.model_id;
        });
        return map;
    }, [allModels, graph.nodes]);

    // 结果集内实例 UUID → 实例显示名（name 优先，其次 num）
    const instanceNames = useMemo(() => {
        const map = {};
        (result?.merged || []).forEach(item => {
            if (!item.flat) return;
            Object.keys(item.flat).forEach(k => {
                if (!k.endsWith('.id')) return;
                const idv = item.flat[k];
                if (typeof idv !== 'string' || !idv) return;
                const prefix = k.slice(0, -3);
                const name = item.flat[prefix + '.name'] ?? item.flat[prefix + '.num'];
                if (typeof name === 'string' && name) map[idv] = name;
            });
        });
        return map;
    }, [result]);

    const fmtDateTime = (s) => {
        const d = new Date(s);
        if (isNaN(d.getTime())) return null;
        const p = n => String(n).padStart(2, '0');
        return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
    };

    // 单元格显示值：系统列与引用值转换为可读内容（用户名/模型名/实例名/本地时间），其余走通用格式化
    const displayColValue = (key, val) => {
        if (typeof val === 'string' && val) {
            const dot = key.indexOf('.');
            const field = dot > 0 ? key.slice(dot + 1) : key;
            const prefix = dot > 0 ? key.slice(0, dot) : '';
            switch (field) {
                case 'user_id': return userNames[val] || val;
                case 'model_id':
                case 'model_definition_id': return modelNameIndex[val] || val;
                case 'created_at':
                case 'updated_at': return fmtDateTime(val) || val;
                case 'id': {
                    const dn = prefix ? (instanceNames[val] || null) : null;
                    return dn || val;
                }
                case 'status': return val; // 状态列由专门的渲染分支显示 有效/无效
                default:
                    return instanceNames[val] || val;
            }
        }
        // 关联字段等 JSON 数组：逐项尝试转换为可读名称
        if (Array.isArray(val) && val.length > 0 && val.every(v => typeof v === 'string' && v)) {
            return val.map(v => instanceNames[v] || userNames[v] || v).join('、');
        }
        return formatCellValue(val);
    };

    const fetchData = useCallback(async () => {
        setLoading(true);
        setResult(null);
        const base = getAiGraphApiBase();
        const token = localStorage.getItem('promptflow_auth_token');
        const chainNodes = nodes.map(n => ({
            model_id: n.model_id,
            model_name: n.model_name,
            relation_field: n.relation_field || '',
            relation_field_name: n.relation_field_name || '',
            relation_type: n.relation_type || '',
            relation_target_field: n.relation_target_field || '',
            conditions: n.conditions || [],
            condition_logic: n.condition_logic || 'and',
            filters: n.filters || [],
            filter_logic: n.filter_logic || 'and',
        }));
        try {
            const resp = await fetch(`${base}/api/graph/chain-query`, {
                method: 'POST',
                headers: {'Content-Type': 'application/json', 'Authorization': `Bearer ${token}`},
                body: JSON.stringify({
                    nodes: chainNodes,
                    search_value: '',
                    search_field: '',
                    fuzzy_match: false,
                }),
            });
            const data = await resp.json();
            if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`);
            if (data.error) throw new Error(data.error);
            setResult(data.result);
            setUserNames(data.user_names || {});
        } catch (err) {
            alert(err.message);
        } finally {
            setLoading(false);
        }
    }, [graph]);

    useEffect(() => {
        fetchData();
    }, [fetchData]);

    useEffect(() => {
        setPage(1);
    }, [result, searchQuery, statusFilters]);

    const getColKeys = () => {
        if (!result?.merged || result.merged.length === 0) return [];
        const keys = new Set();
        result.merged.forEach(item => {
            if (item.flat) Object.keys(item.flat).forEach(k => keys.add(k));
        });
        return Array.from(keys);
    };

    const colKeys = getColKeys();

    const statusColumns = useMemo(() => {
        return colKeys.filter(k => k.endsWith('.status'));
    }, [colKeys]);

    const filteredData = useMemo(() => {
        let data = result?.merged || [];
        if (searchQuery.trim()) {
            const kw = searchQuery.trim().toLowerCase();
            data = data.filter(item => {
                if (!item.flat) return false;
                return Object.values(item.flat).some(v => {
                    if (v === null || v === undefined) return false;
                    return String(v).toLowerCase().includes(kw);
                });
            });
        }
        const activeFilters = Object.entries(statusFilters).filter(([, v]) => v);
        if (activeFilters.length > 0) {
            data = data.filter(item => {
                if (!item.flat) return false;
                return activeFilters.every(([col, filterVal]) => {
                    const val = item.flat[col];
                    if (filterVal === 'active') return val === 'true' || val === true;
                    if (filterVal === 'inactive') return val === 'false' || val === false;
                    return true;
                });
            });
        }
        return data;
    }, [result, searchQuery, statusFilters]);

    const totalPages = Math.max(1, Math.ceil(filteredData.length / pageSize));
    const paginatedData = filteredData.slice((page - 1) * pageSize, page * pageSize) || [];

    const exportToExcel = () => {
        const data = filteredData;
        if (!data || data.length === 0) return;
        const wsData = [
            ['#', ...colKeys.map(colLabel)],
            ...data.map((item, i) => [i + 1, ...colKeys.map(k => displayColValue(k, item.flat ? item.flat[k] : undefined))]),
        ];
        const wb = XLSX.utils.book_new();
        const ws = XLSX.utils.aoa_to_sheet(wsData);
        ws['!cols'] = [{wch: 6}, ...colKeys.map(() => ({wch: 20}))];
        XLSX.utils.book_append_sheet(wb, ws, '查询结果');
        XLSX.writeFile(wb, `${graph.name}_查询结果.xlsx`);
    };

    return (<>
        <div style={{
            position: 'fixed', inset: 0, zIndex: 9999,
            background: 'rgba(0,0,0,0.4)',
            display: 'flex', alignItems: 'center', justifyContent: 'center',
        }}>
            <div style={{
                width: 1280, maxWidth: '96vw', height: '90vh',
                background: 'var(--surface)', borderRadius: 12,
                display: 'flex', flexDirection: 'column',
                border: '1px solid var(--border-2)',
                boxShadow: '0 8px 32px rgba(0,0,0,0.2)',
            }}>
                <div style={{
                    padding: '14px 20px',
                    borderBottom: '1px solid var(--border-2)',
                    display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                }}>
                    <strong><i className="bi bi-eye" style={{marginRight: 6}}/>查看视图</strong>
                    <span style={{fontSize: 14, fontWeight: 600, flex: 1, marginLeft: 10}}>{graph.name}</span>
                    <button className="btn" onClick={onClose} style={{padding: '2px 10px', fontSize: 13}}>
                        <i className="bi bi-x-lg"/>
                    </button>
                </div>

                <div style={{flex: 1, overflow: 'auto', padding: 16, display: 'flex', flexDirection: 'column', gap: 16}}>
                    {/* Chain section */}
                    <div style={{
                        background: 'var(--surface-2)',
                        borderRadius: 8,
                        padding: 14,
                        border: '1px solid var(--border-2)',
                    }}>
                        <div style={{fontSize: 13, fontWeight: 600, marginBottom: 8}}>
                            <i className="bi bi-link-45deg" style={{marginRight: 4}}/>视图链路
                        </div>
                        <div style={{
                            overflowX: 'auto',
                            paddingBottom: 4,
                        }}>
                        <div style={{display: 'flex', alignItems: 'stretch', gap: 0, fontSize: 13, width: 'fit-content', minWidth: '100%', justifyContent: 'safe center', boxSizing: 'border-box'}}>
                            {nodes.filter(n => n.model_id).map((n, i) => {
                                const prevNode = i > 0 ? nodes[i - 1] : null;
                                return (
                                <div key={i} style={{display: 'flex', alignItems: 'center'}}>
                                    {i > 0 && prevNode?.relation_field && (
                                        <div style={{
                                            display: 'flex', flexDirection: 'column', alignItems: 'stretch', justifyContent: 'center',
                                            alignSelf: 'stretch',
                                            padding: '0 10px', color: '#3b82f6', fontSize: 11, gap: 3, minWidth: 76,
                                        }}>
                                            <div style={{display: 'flex', alignItems: 'center'}}>
                                                <span style={{height: 2, flex: 1, background: 'currentColor', opacity: 0.65, borderRadius: 1}}/>
                                                <span style={{width: 0, height: 0, borderTop: '5px solid transparent', borderBottom: '5px solid transparent', borderLeft: '8px solid currentColor', marginLeft: -1, flexShrink: 0}}/>
                                            </div>
                                            <span style={{whiteSpace: 'nowrap', color: 'var(--text-3)', textAlign: 'center'}}>
                                                {prevNode.relation_field}
                                                {prevNode.relation_target_field && (
                                                    <> → {prevNode.relation_target_field}</>
                                                )}
                                            </span>
                                        </div>
                                    )}
                                    <div style={{
                                        background: 'var(--surface-3)',
                                        border: '1px solid var(--border-2)',
                                        borderRadius: 8,
                                        padding: '10px 14px',
                                        minWidth: 140,
                                    }}>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 6, marginBottom: 6}}>
                                            <span style={{
                                                background: '#3b82f6', color: '#fff',
                                                width: 18, height: 18, borderRadius: '50%',
                                                display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
                                                fontSize: 9, fontWeight: 600, flexShrink: 0,
                                            }}>{i + 1}</span>
                                            <strong style={{fontSize: 13}}>{n.model_name || n.model_id}</strong>
                                        </div>
                                        <div style={{display: 'flex', flexWrap: 'wrap', gap: 3, paddingLeft: 24}}>
                                            {n.relation_field && (
                                                <span style={{
                                                    fontSize: 10,
                                                    padding: '1px 5px',
                                                    borderRadius: 3,
                                                    background: 'rgba(59,130,246,0.15)',
                                                    border: '1px solid rgba(59,130,246,0.4)',
                                                    color: '#3b82f6',
                                                    fontWeight: 600,
                                                    title: `关联源字段 → ${n.relation_target_field || '?'}`,
                                                }}>
                                                    {n.relation_field}
                                                </span>
                                            )}
                                            {prevNode?.relation_target_field && (
                                                <span style={{
                                                    fontSize: 10,
                                                    padding: '1px 5px',
                                                    borderRadius: 3,
                                                    background: 'rgba(16,185,129,0.15)',
                                                    border: '1px solid rgba(16,185,129,0.4)',
                                                    color: '#10b981',
                                                    fontWeight: 600,
                                                    title: `${prevNode?.relation_field || '?'} → 目标字段`,
                                                }}>
                                                    {prevNode.relation_target_field}
                                                </span>
                                            )}
                                        </div>
                                    </div>
                                </div>
                                );
                            })}
                        </div>
                        </div>
                    </div>

                    {/* Results section */}
                    {result && (
                        <div style={{
                            flex: 1,
                            display: 'flex', flexDirection: 'column',
                            overflow: 'hidden',
                            border: '1px solid var(--border-2)',
                            borderRadius: 8,
                        }}>
                            <div style={{
                                padding: '10px 14px',
                                borderBottom: '1px solid var(--border-2)',
                                fontSize: 13,
                                fontWeight: 600,
                                background: 'var(--surface-2)',
                                display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                            }}>
                                <span><i className="bi bi-table" style={{marginRight: 4}}/>查询结果</span>
                                <span style={{display: 'flex', alignItems: 'center', gap: 10}}>
                                    <div style={{display: 'flex', alignItems: 'center', border: '1px solid var(--border-2)', borderRadius: 6, overflow: 'hidden', background: 'var(--surface)'}}>
                                        <input type="text" value={searchInput}
                                            onChange={e => setSearchInput(e.target.value)}
                                            onKeyDown={e => { if (e.key === 'Enter') { setSearchQuery(searchInput.trim()); e.preventDefault(); } }}
                                            placeholder="搜索..."
                                            style={{
                                                padding: '4px 10px', fontSize: 12, border: 'none',
                                                background: 'transparent', color: 'var(--text)',
                                                width: 150, outline: 'none',
                                            }}
                                        />
                                        <button className="btn btn-sm" onClick={() => setSearchQuery(searchInput.trim())}
                                                style={{fontSize: 12, border: 'none', borderRadius: 0, background: 'var(--surface-2)', borderLeft: '1px solid var(--border-2)'}}>
                                            <i className="bi bi-search"/>
                                        </button>
                                    </div>
                                    <button className="btn btn-sm" onClick={exportToExcel}
                                            style={{fontSize: 12}}>
                                        <i className="bi bi-filetype-xlsx" style={{marginRight: -4}}/>导出Excel
                                    </button>
                                    <span style={{fontWeight: 400, color: 'var(--text-3)'}}>
                                        共 {filteredData.length} 条
                                        {searchQuery && filteredData.length < (result.merged?.length || 0) && (
                                            <> / {result.merged.length} 条</>
                                        )}
                                        {result.layers && ` | ${result.layers.length} 层`}
                                    </span>
                                </span>
                            </div>
                            {(!result.merged || result.merged.length === 0) && (
                                <div style={{
                                    flexShrink: 0,
                                    margin: '0 0 12px',
                                    padding: '10px 14px',
                                    borderRadius: 8,
                                    fontSize: 12.5,
                                    lineHeight: 1.7,
                                    color: '#b45309',
                                    background: 'rgba(245, 158, 11, 0.08)',
                                    border: '1px solid rgba(245, 158, 11, 0.35)',
                                }}>
                                    <i className="bi bi-exclamation-circle" style={{marginRight: 6}}/>
                                    链路查询只统计<b>「数据状态」为有效</b>（status = true）的实例。
                                    当前结果为空，请到「模型数据」检查各模型实例的数据状态是否为「无效」；
                                    将实例状态调整为有效后重新预览即可。
                                </div>
                            )}
                            {result.merged ? (
                                <div style={{display: 'flex', flexDirection: 'column', flex: 1, overflow: 'hidden'}}>
                                    <div style={{overflow: 'auto', flex: 1}}>
                                        <table style={{
                                            width: '100%',
                                            borderCollapse: 'collapse',
                                            fontSize: 12,
                                        }}>
                                            <thead>
                                            <tr style={{background: 'var(--surface-2)', position: 'sticky', top: 0, zIndex: 1}}>
                                                <th style={{
                                                    padding: '8px 10px',
                                                    textAlign: 'left',
                                                    borderBottom: '1px solid var(--border-2)',
                                                    fontWeight: 600,
                                                    whiteSpace: 'nowrap',
                                                }}>#</th>
                                                {colKeys.map(key => {
                                                    const isStatus = key.endsWith('.status');
                                                    return (
                                                    <th key={key} style={{
                                                        padding: '8px 10px',
                                                        textAlign: 'left',
                                                        borderBottom: '1px solid var(--border-2)',
                                                        fontWeight: 600,
                                                        whiteSpace: 'nowrap',
                                                    }}>
                                                        <span style={{display: 'inline-flex', alignItems: 'center', gap: 4}} title={key}>
                                                            {colLabel(key)}
                                                            {isStatus && (
                                                                <select
                                                                    value={statusFilters[key] || ''}
                                                                    onChange={e => setStatusFilters(prev => ({...prev, [key]: e.target.value}))}
                                                                    onClick={e => e.stopPropagation()}
                                                                    style={{
                                                                        padding: '1px 2px', fontSize: 10, lineHeight: '14px',
                                                                        border: '1px solid var(--border-2)', borderRadius: 3,
                                                                        background: 'var(--surface)', color: 'var(--text)',
                                                                        outline: 'none', cursor: 'pointer',
                                                                    }}
                                                                >
                                                                    <option value="">全部</option>
                                                                    <option value="active">有效</option>
                                                                    <option value="inactive">无效</option>
                                                                </select>
                                                            )}
                                                        </span>
                                                    </th>
                                                    );
                                                })}
                                            </tr>
                                            </thead>
                                            <tbody>
                                            {paginatedData.length === 0 ? (
                                                <tr>
                                                    <td colSpan={colKeys.length + 1} style={{padding: 0}}>
                                                        <div className="empty-state">
                                                            <div className="empty-icon"><i className="bi bi-inbox"/></div>
                                                            <p>暂无匹配数据</p>
                                                        </div>
                                                    </td>
                                                </tr>
                                            ) : (
                                            paginatedData.map((item, ri) => {
                                                const rowIdx = (page - 1) * pageSize + ri;
                                                return (
                                                <tr key={rowIdx}
                                                    onClick={() => setDetailItem(item)}
                                                    style={{background: rowIdx % 2 === 0 ? 'var(--surface)' : 'var(--surface-2)', cursor: 'pointer'}}>
                                                    <td style={{
                                                        padding: '6px 10px',
                                                        borderBottom: '1px solid var(--border-2)',
                                                        color: 'var(--text-3)',
                                                        fontSize: 11,
                                                    }}>{(page - 1) * pageSize + ri + 1}</td>
                                                    {colKeys.map(key => {
                                                        const val = item.flat ? item.flat[key] : undefined;
                                                        const isStatus = key.endsWith('.status');
                                                        const display = isStatus ? null : displayColValue(key, val);
                                                        const rawTip = !isStatus && typeof val === 'string' && val && display !== val ? val : undefined;
                                                        return (
                                                         <td key={key} title={rawTip} style={{
                                                             padding: '6px 10px',
                                                             borderBottom: '1px solid var(--border-2)',
                                                             maxWidth: 200,
                                                             overflow: 'hidden',
                                                             textOverflow: 'ellipsis',
                                                             whiteSpace: 'nowrap',
                                                         }}>
                                                             {isStatus ? (
                                                                 <span style={{
                                                                     color: val === 'true' || val === true ? '#34d399' : 'rgb(239, 68, 68)',
                                                                     fontWeight: 600, fontSize: 12,
                                                                 }}>
                                                                     {val === 'true' || val === true ? '有效' : '无效'}
                                                                 </span>
                                                             ) : display}
                                                         </td>
                                                        );
                                                     })}
                                                </tr>
                                                );
                                            })
                                            )}
                                            </tbody>
                                        </table>
                                    </div>
                                    <div className="pagination" style={{
                                        padding: '8px 14px',
                                        borderTop: '1px solid var(--border-2)',
                                        display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                                        flexShrink: 0, background: 'var(--surface)',
                                    }}>
                                        <span className="pagination-info" style={{fontSize: 12}}>
                                            {filteredData.length === result.merged.length
                                                ? `共 ${result.merged.length} 条`
                                                : `共 ${filteredData.length} 条 / ${result.merged.length} 条`}
                                            ，第 {page}/{totalPages} 页
                                        </span>
                                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                                            <select className="pagination-size-select"
                                                    value={pageSize}
                                                    onChange={e => { const v = Number(e.target.value); setPageSize(v); localStorage.setItem('aiGraphPageSize', String(v)); setPage(1); }}>
                                                <option value={10}>10 条</option>
                                                <option value={20}>20 条</option>
                                                <option value={50}>50 条</option>
                                                <option value={100}>100 条</option>
                                                <option value={500}>500 条</option>
                                            </select>
                                            <button className="btn-sm" disabled={page <= 1}
                                                    onClick={() => setPage(p => p - 1)} style={{fontSize: 12}}>上一页
                                            </button>
                                            <button className="btn-sm" disabled={page >= totalPages}
                                                    onClick={() => setPage(p => p + 1)} style={{fontSize: 12}}>下一页
                                            </button>
                                        </div>
                                    </div>
                                </div>
                            ) : (
                                <div style={{
                                    padding: 30,
                                    textAlign: 'center',
                                    color: 'var(--text-3)',
                                    fontSize: 13,
                                }}>
                                    <i className="bi bi-inbox" style={{fontSize: 24, display: 'block', marginBottom: 8}}/>
                                    未找到匹配数据
                                </div>
                            )}
                        </div>
                    )}
                </div>
            </div>
        </div>

        {detailItem && (
            <div style={{
                position: 'fixed', inset: 0, zIndex: 10000,
                background: 'rgba(0,0,0,0.4)',
                display: 'flex', alignItems: 'center', justifyContent: 'center',
            }} onClick={() => setDetailItem(null)}>
                <div style={{
                    width: 860, maxWidth: '94vw', maxHeight: '80vh',
                    background: 'var(--surface)', borderRadius: 12,
                    display: 'flex', flexDirection: 'column',
                    border: '1px solid var(--border-2)',
                    boxShadow: '0 8px 32px rgba(0,0,0,0.2)',
                }} onClick={e => e.stopPropagation()}>
                    <div style={{
                        padding: '14px 20px',
                        borderBottom: '1px solid var(--border-2)',
                        display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                    }}>
                        <strong><i className="bi bi-info-circle" style={{marginRight: 6}}/>字段详情</strong>
                        <button className="btn" onClick={() => setDetailItem(null)}
                                style={{padding: '2px 10px', fontSize: 13}}>
                            <i className="bi bi-x-lg"/>
                        </button>
                    </div>
                    <div style={{flex: 1, overflow: 'auto', padding: 16}}>
                        <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 13}}>
                            <tbody>
                            {Object.entries(detailItem.flat || {}).map(([k, v]) => {
                                const isStatus = k.endsWith('.status');
                                return (
                                    <tr key={k} style={{borderBottom: '1px solid var(--border-2)'}}>
                                        <td style={{
                                            padding: '8px 12px', fontWeight: 600,
                                            color: 'var(--text-2)', whiteSpace: 'nowrap',
                                            width: '40%', verticalAlign: 'top',
                                        }} title={k}>{colLabel(k)}</td>
                                        <td style={{
                                            padding: '8px 12px', color: 'var(--text)', wordBreak: 'break-all',
                                        }}>
                                            {isStatus ? (
                                                <span style={{
                                                    color: v === 'true' || v === true ? '#34d399' : 'rgb(239, 68, 68)',
                                                    fontWeight: 600,
                                                }}>
                                                    {v === 'true' || v === true ? '有效' : '无效'}
                                                </span>
                                            ) : displayColValue(k, v)}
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
    </>);
}

function formatCellValue(val) {
    if (val === null || val === undefined) return '—';
    if (typeof val === 'object') return JSON.stringify(val);
    return String(val);
}

export default function AIGraph() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();
    const {graphId} = useParams();
    const location = useLocation();
    // 支持直接通过 URL 深链打开编辑/新建弹窗
    const [editing, setEditing] = useState(graphId || (location.pathname.endsWith('/new') ? 'new' : null));
    const loadedRef = useRef(false);

    const [graphs, setGraphs] = useState([]);
    const [graphSearch, setGraphSearch] = useState('');
    const [models, setModels] = useState([]);
    const [loading, setLoading] = useState(true);
    const [noPermission, setNoPermission] = useState(null);
    const [submitting, setSubmitting] = useState(false);
    const [showChat, setShowChat] = useState(false);
    const [listPage, setListPage] = useState(1);
    const [listPageSize, setListPageSize] = useState(() => {
        const saved = Number(localStorage.getItem('aiGraphListPageSize'));
        return [10, 20, 50, 100].includes(saved) ? saved : 10;
    });
    const filteredGraphs = useMemo(() => {
        const q = graphSearch.toLowerCase();
        return !q ? graphs : graphs.filter(g => (g.name && g.name.toLowerCase().includes(q)) || (g.description && g.description.toLowerCase().includes(q)));
    }, [graphs, graphSearch]);
    const [form, setForm] = useState({
        name: '',
        description: '',
    });
    // 画布编排数据：{nodes: [{key, model_id, model_name, x, y, relation_*}], edges: [{from, to}]}
    const [canvasGraph, setCanvasGraph] = useState({nodes: [], edges: []});
    // 每次加载完视图配置自增，驱动编辑器把视口居中到节点
    const [fitSignal, setFitSignal] = useState(0);

    const fetchGraphs = useCallback(async () => {
        try {
            const result = await api.listAIGraphs();
            setGraphs(result);
        } catch (err) {
            console.error('获取视图失败:', err);
            alert(err.message || '获取视图失败');
        } finally {
            setLoading(false);
        }
    }, []);

    useEffect(() => {
        (async () => {
            try {
                const cmdbBase = getCmdbApiBase();
                const token = getStoredAuthToken();
                const headers = token ? {Authorization: `Bearer ${token}`} : {};
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=ai-graph&resource_id=*&permission=ai-graph:read`, { headers });
                if (res.ok) {
                    const data = await res.json();
                    if (!data.allowed) {
                        setNoPermission(true);
                        setLoading(false);
                        return;
                    }
                    setNoPermission(false);
                }
            } catch (_) {}
            fetchGraphs();
        })();
    }, [fetchGraphs]);

    const fetchModels = useCallback(async () => {
        try {
            const result = await api.listModels({per_page: 10000});
            setModels(result.items || result);
        } catch (err) {
            console.error('获取模型列表失败:', err);
        }
    }, []);

    useEffect(() => {
        if (editing && !loadedRef.current) {
            loadedRef.current = true;
            fetchModels();
            if (editing !== 'new') {
                api.getAIGraph(editing).then(graph => {
                    if (graph) {
                        setForm({
                            name: graph.name || '',
                            description: graph.description || '',
                        });
                        // 后端线性链路 -> 画布图结构（无坐标时自动排布）
                        setCanvasGraph(chainToGraph(graph.nodes || []));
                        setFitSignal(v => v + 1);
                    }
                }).catch(() => {});
            }
        }
    }, [editing, fetchModels]);

    const resetForm = () => {
        loadedRef.current = false;
        setForm({name: '', description: ''});
        setCanvasGraph({nodes: [], edges: []});
        setPreviewGraph(null);
    };

    const openCreate = () => {
        // 弹窗方式新建视图，同步 URL 深链，刷新页面后仍停留在编辑器
        resetForm();
        setEditing('new');
        navigate('/platform-config/ai-graph/new', {replace: true});
    };

    const openEdit = (graph) => {
        // 弹窗方式编辑视图，同步 URL 深链，刷新页面后仍停留在编辑器
        resetForm();
        setEditing(graph.id);
        navigate(`/platform-config/ai-graph/${graph.id}`, {replace: true});
    };

    const closeEditor = () => {
        setEditing(null);
        setShowChat(false);
        resetForm();
        if (location.pathname !== '/platform-config/ai-graph') {
            navigate('/platform-config/ai-graph', {replace: true});
        }
    };

    // 浏览器前进/后退时跟随 URL 同步编辑弹窗的开关状态
    useEffect(() => {
        const fromUrl = graphId || (location.pathname.endsWith('/new') ? 'new' : null);
        if (fromUrl === editing) return;
        setEditing(fromUrl);
        if (fromUrl === null) resetForm();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [graphId, location]);

    const [viewGraph, setViewGraph] = useState(null);
    // 编辑器内的链路预览：校验通过后用当前画布配置直接查询一次
    const [previewGraph, setPreviewGraph] = useState(null);

    const handlePreview = () => {
        const {error, chain} = flattenGraph(canvasGraph);
        if (error) {
            alert(error);
            return;
        }
        if (chain.length < 2) {
            alert('请至少串联两个模型后再预览关联效果');
            return;
        }
        setPreviewGraph({name: `${form.name.trim() || '未命名视图'} · 预览`, nodes: chain});
    };

    const openView = (graph) => {
        setViewGraph(graph);
    };

    const handleSubmit = async () => {
        if (!form.name.trim()) {
            alert('视图名称不能为空');
            return;
        }

        const {error, chain} = flattenGraph(canvasGraph);
        if (error) {
            alert(error);
            return;
        }

        const payload = {
            name: form.name.trim(),
            description: form.description.trim(),
            nodes: chain,
        };

        setSubmitting(true);

        try {
            if (editing && editing !== 'new') {
                await api.updateAIGraph(editing, payload);
            } else {
                await api.createAIGraph(payload);
            }
            closeEditor();
            await fetchGraphs();
        } catch (err) {
            console.error('保存视图失败:', err);
            alert(err.message || '保存视图失败');
        } finally {
            setSubmitting(false);
        }
    };

    const handleDelete = async (graph) => {
        if (!window.confirm(`确定删除视图「${graph.name}」吗？`)) return;
        const wasEditing = editing === graph.id;
        try {
            await api.deleteAIGraph(graph.id);
            if (wasEditing) {
                closeEditor();
            }
            await fetchGraphs();
        } catch (err) {
            console.error('删除视图失败:', err);
            alert(err.message || '删除视图失败');
        }
    };

    const handleLogout = async () => {
        await logout();
        navigate('/login', {replace: true});
    };

    const chainPreview = (nodes) => {
        if (!nodes || nodes.length === 0) return '空';
        return nodes
            .filter(n => n.model_name || n.model_id)
            .map((n, i) => {
                const name = n.model_name || n.model_id;
                if (i === 0) return name;
                const prev = nodes[i - 1];
                const rel = prev?.relation_field_name || prev?.relation_field || '';
                return `${rel} → ${name}`;
            })
            .join(' > ');
    };

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="模型视图"
                    subtitle="管理模型链路信息"
                    brandIcon="bi bi-diagram-3"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content workflow-list-page task-page model-instance-page ai-graph-page" style={{overflow: 'hidden'}}>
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
                title="模型视图"
                subtitle="管理模型链路信息"
                brandIcon="bi bi-diagram-3"
                message="您没有访问模型视图的权限，请联系管理员"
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
                title="模型视图"
                subtitle="管理模型链路信息"
                brandIcon="bi bi-diagram-3"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content workflow-list-page task-page model-instance-page ai-graph-page" style={{overflow: 'hidden'}}>
                {editing && (
                <div
                    style={{
                        position: 'fixed', inset: 0, zIndex: 9999,
                        background: 'var(--surface)',
                        display: 'flex',
                        flexDirection: 'column',
                        overflow: 'hidden',
                    }}
                >
                        <div style={{
                            flexShrink: 0,
                            padding: '12px 20px',
                            borderBottom: '1px solid var(--border-2)',
                            display: 'flex',
                            alignItems: 'center',
                            gap: 8,
                        }}>
                            <strong style={{fontSize: 16}}>
                                <i className="bi bi-diagram-3" style={{marginRight: 6}}/>
                                {editing === 'new' ? '新建视图' : '编辑视图'}
                            </strong>
                            {editing && editing !== 'new' && (
                                <span style={{display: 'inline-flex', alignItems: 'center', gap: 6}}>
                                    <span
                                        title="视图ID"
                                        style={{fontSize: 12, color: 'var(--text-3)', fontFamily: 'monospace'}}
                                    >{editing}</span>
                                    <CopyViewIdButton value={editing}/>
                                </span>
                            )}
                            <div style={{flex: 1}}/>
                            <button className="btn btn-default" onClick={handleSubmit} disabled={submitting} style={{padding: '2px 10px', fontSize: 13}}>
                                <i className="bi bi-check-lg"/>
                                {submitting ? '保存中...' : '保存视图'}
                            </button>
                            <button className="btn" onClick={closeEditor} style={{padding: '2px 10px', fontSize: 13}}>
                                <i className="bi bi-x-lg"/>
                            </button>
                        </div>

                        <div style={{
                            flex: 1,
                            overflowY: 'hidden',
                            minHeight: 0,
                            padding: '14px 16px 16px',
                            display: 'flex',
                            flexDirection: 'column',
                            gap: 0,
                        }}>
                            <div style={{flex: 1, minHeight: 420, display: 'flex'}}>
                                <ModelChainEditor
                                    models={models}
                                    graph={canvasGraph}
                                    onChange={setCanvasGraph}
                                    onPreview={handlePreview}
                                    fitSignal={fitSignal}
                                    meta={
                                        <>
                                            <div className="form-group" style={{marginBottom: 0}}>
                                                <label>视图名称</label>
                                                <input
                                                    autoFocus
                                                    value={form.name}
                                                    onChange={e => setForm(prev => ({...prev, name: e.target.value}))}
                                                    placeholder="例如：订单客户链路"
                                                />
                                            </div>
                                            <div className="form-group" style={{marginBottom: 0}}>
                                                <label>视图描述</label>
                                                <textarea
                                                    value={form.description}
                                                    onChange={e => setForm(prev => ({...prev, description: e.target.value}))}
                                                    placeholder="描述这个视图的用途..."
                                                    rows={2}
                                                    style={{
                                                        resize: 'vertical',
                                                        width: '100%',
                                                        boxSizing: 'border-box',
                                                    }}
                                                />
                                            </div>
                                        </>
                                    }
                                />
                            </div>
                        </div>

                            {showChat && (
                                <ChatDialog
                                    graphId={editing === 'new' ? '' : editing}
                                    graphName={form.name || '未命名'}
                                    onClose={() => setShowChat(false)}
                                />
                            )}

                            {previewGraph && (
                                <ViewDialog
                                    graph={previewGraph}
                                    models={models}
                                    onClose={() => setPreviewGraph(null)}
                                />
                            )}
                        </div>
                    )}
                    <>
                        <div style={{
                            flex: 1,
                            minHeight: 0,
                            display: 'flex',
                            flexDirection: 'column',
                            background: 'var(--surface)',
                            border: '1px solid var(--border-2)',
                            borderRadius: 12,
                            padding: '28px 28px 8px 28px',
                            overflow: 'hidden',
                        }}>
                        <div style={{display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0, overflow: 'hidden'}}>
                            <div style={{
                                display: 'flex',
                                justifyContent: 'space-between',
                                alignItems: 'center',
                                marginBottom: 20,
                                flexShrink: 0,
                            }}>
                                <div>
                                    <strong style={{fontSize: 18}}><i className="bi bi-diagram-3" style={{marginRight: 6}}/>模型视图</strong>
                                </div>
                                <div style={{display: 'flex', gap: 8, alignItems: 'center'}}>
                                    <input type="text" placeholder="搜索视图..." value={graphSearch} onChange={e => { setGraphSearch(e.target.value); setListPage(1); }}
                                           style={{padding: '6px 10px', fontSize: 13, borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--text)', outline: 'none', width: 180}}/>
                                    <button className="btn btn-default" onClick={openCreate}>
                                        <i className="bi bi-plus-circle"/> 新建视图
                                    </button>
                                </div>
                            </div>

                            {loading ? (
                                <div style={{
                                    padding: 40,
                                    textAlign: 'center',
                                    color: 'var(--text-3)',
                                }}>加载中...</div>
                            ) : graphs.length === 0 || filteredGraphs.length === 0 ? (
                                <div className="empty-state">
                                    <div className="empty-icon"><i className="bi bi-diagram-3"/></div>
                                    <p>{graphs.length === 0 ? '暂无视图' : '未匹配到视图'}</p>
                                </div>
                            ) : (() => {
                                const listTotalPages = Math.max(1, Math.ceil(filteredGraphs.length / listPageSize));
                                const safeListPage = Math.min(listPage, listTotalPages);
                                const pagedGraphs = filteredGraphs.slice((safeListPage - 1) * listPageSize, safeListPage * listPageSize);
                                return (<>
                                    <div style={{
                                        flex: 1,
                                        overflow: 'auto',
                                        minHeight: 0,
                                    }}>
                                        <div className="model-data-management-cards-grid" style={{
                                            gap: 16,
                                        }}>
                                            {pagedGraphs.map(graph => (
                                        <div
                                            key={graph.id}
                                            onClick={() => openEdit(graph)}
                                            style={{
                                                background: 'var(--surface-2)',
                                                border: '1px solid var(--border-2)',
                                                borderRadius: 10,
                                                padding: 20,
                                                cursor: 'pointer',
                                                transition: 'all 0.2s',
                                                display: 'flex',
                                                flexDirection: 'column',
                                            }}
                                            onMouseEnter={e => {
                                                e.currentTarget.style.borderColor = 'rgb(59 130 246 / .5)';
                                                e.currentTarget.style.transform = 'translateY(-2px)';
                                            }}
                                            onMouseLeave={e => {
                                                e.currentTarget.style.borderColor = 'var(--border-2)';
                                                e.currentTarget.style.transform = 'none';
                                            }}
                                        >
                                            <div style={{
                                                display: 'flex',
                                                justifyContent: 'space-between',
                                                alignItems: 'flex-start',
                                            }}>
                                                <div style={{fontSize: 28, marginBottom: 8}}>
                                                    <i className="bi bi-diagram-3"/>
                                                </div>
                                                <div style={{display: 'flex', gap: 4}}>
                                                    <button
                                                        className="btn"
                                                        style={{color: 'rgb(59, 130, 246)', padding: '2px 8px', fontSize: 12}}
                                                        onClick={e => {
                                                            e.stopPropagation();
                                                            openView(graph);
                                                        }}
                                                        title="查看视图数据"
                                                    >
                                                        <i className="bi bi-eye"/>
                                                    </button>
                                                    <button
                                                        className="btn"
                                                        style={{color: '#ef4444', padding: '2px 8px', fontSize: 12}}
                                                        onClick={e => {
                                                            e.stopPropagation();
                                                            handleDelete(graph);
                                                        }}
                                                    >
                                                        <i className="bi bi-trash-fill"/>
                                                    </button>
                                                </div>
                                            </div>
                                            <h3 style={{margin: '0 0 4px', fontSize: 15, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}} title={graph.name}>{graph.name}</h3>
                                            {graph.description && (
                                                <p
                                                    style={{
                                                        margin: '0 0 8px',
                                                        fontSize: 13,
                                                        color: 'var(--text-3)',
                                                        lineHeight: 1.4,
                                                        display: '-webkit-box',
                                                        WebkitLineClamp: 2,
                                                        WebkitBoxOrient: 'vertical',
                                                        overflow: 'hidden',
                                                        textOverflow: 'ellipsis',
                                                        wordBreak: 'break-all'
                                                    }}
                                                    title={graph.description}
                                                >
                                                    {graph.description}
                                                </p>
                                            )}
                                            <div style={{
                                                marginTop: 'auto',
                                                paddingTop: 8,
                                                fontSize: 12,
                                                color: '#FF8C00',
                                                overflow: 'hidden',
                                                textOverflow: 'ellipsis',
                                                whiteSpace: 'nowrap',
                                            }}>
                                                <i className="bi bi-link-45deg"/> {chainPreview(graph.nodes || [])}
                                            </div>
                                            <div style={{
                                                marginTop: 8,
                                                fontSize: 11,
                                                color: 'var(--text-3)',
                                            }}>
                                                节点数：{(graph.nodes || []).filter(n => n.model_id).length} | 更新于：{formatDateTime(graph.updated_at)}
                                            </div>
                                        </div>
                                        ))}
                                        </div>
                                    </div>
                                </>);
                            })()}
                        </div>
                        <div className="pagination host-fixed-pagination" style={{flexShrink: 0}}>
                            <span className="pagination-info">第 {listPage}/{Math.max(1, Math.ceil(filteredGraphs.length / listPageSize))} 页，共 {filteredGraphs.length} 条</span>
                            <select className="pagination-size-select"
                                    value={listPageSize}
                                    onChange={e => { const v = Number(e.target.value); setListPageSize(v); localStorage.setItem('aiGraphListPageSize', String(v)); setListPage(1); }}>
                                <option value={10}>10 条</option>
                                <option value={20}>20 条</option>
                                <option value={50}>50 条</option>
                                <option value={100}>100 条</option>
                            </select>
                            <div>
                                <button className="btn-sm" disabled={listPage <= 1}
                                        onClick={() => setListPage(p => p - 1)}>上一页</button>
                                <button className="btn-sm" style={{marginLeft: 8}} disabled={listPage >= Math.max(1, Math.ceil(filteredGraphs.length / listPageSize))}
                                        onClick={() => setListPage(p => p + 1)}>下一页</button>
                            </div>
                        </div>
                        </div>
                    </>
                </div>

            {viewGraph && (
                <ViewDialog
                    graph={viewGraph}
                    models={models}
                    onClose={() => setViewGraph(null)}
                />
            )}
        </div>
    );
}
