import React, {useCallback, useEffect, useRef, useState} from 'react';
import {useNavigate} from 'react-router-dom';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';
import {api} from '../api';

/**
 * Keyword Highlighting Component
 * Safely wraps matched keywords with <mark className="search-highlight">
 */
function HighlightText({text, highlight}) {
    if (!text) return null;
    const str = String(text);
    if (!highlight || !highlight.trim()) {
        return <span>{str}</span>;
    }

    const trimmed = highlight.trim();
    // Escape regex special chars
    const escaped = trimmed.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    const regex = new RegExp(`(${escaped})`, 'gi');
    const parts = str.split(regex);

    return (
        <span>
            {parts.map((part, i) =>
                regex.test(part) ? (
                    <mark key={i} className="search-highlight">
                        {part}
                    </mark>
                ) : (
                    <span key={i}>{part}</span>
                )
            )}
        </span>
    );
}

export default function HomePage() {
    const navigate = useNavigate();
    const [query, setQuery] = useState('');
    const [activeTab, setActiveTab] = useState('all'); // 'all' | 'model' | 'instance'
    const [loading, setLoading] = useState(false);
    const [searchResult, setSearchResult] = useState({
        query: '',
        total: 0,
        model_count: 0,
        instance_count: 0,
        models: [],
        instances: [],
        popular_models: [],
        related_groups: [],
        related_count: 0,
        relation_enabled: false,
    });
    const [selectedInstance, setSelectedInstance] = useState(null);
    const [noPermission, setNoPermission] = useState(null);

    const inputRef = useRef(null);
    const debounceTimerRef = useRef(null);

    // Permission check & Initial load
    useEffect(() => {
        const initPage = async () => {
            try {
                const permCheck = await api.checkPermission('home', '*', 'home:read');
                if (permCheck && permCheck.allowed === false) {
                    setNoPermission(true);
                    return;
                }
                setNoPermission(false);
                const data = await api.homeSearch({});
                if (data) {
                    setSearchResult(prev => ({
                        ...prev,
                        popular_models: data.popular_models || [],
                    }));
                }
            } catch (err) {
                console.error('Failed to initialize home page:', err);
            }
        };
        initPage();

        // Focus search input on mount
        if (inputRef.current) {
            inputRef.current.focus();
        }
    }, []);

    // Perform Search
    const doSearch = useCallback(async (keyword) => {
        const q = keyword.trim();
        if (!q) {
            setSearchResult(prev => ({
                ...prev,
                query: '',
                total: 0,
                model_count: 0,
                instance_count: 0,
                models: [],
                instances: [],
            }));
            setLoading(false);
            return;
        }

        setLoading(true);
        try {
            const data = await api.homeSearch({q, type: 'all', limit: 100});
            if (data) {
                setSearchResult(prev => ({
                    ...prev,
                    query: data.query || q,
                    total: data.total || 0,
                    model_count: data.model_count || 0,
                    instance_count: data.instance_count || 0,
                    models: data.models || [],
                    instances: data.instances || [],
                    related_groups: data.related_groups || [],
                    related_count: data.related_count || 0,
                    relation_enabled: !!data.relation_enabled,
                }));
            }
        } catch (err) {
            console.error('Global search error:', err);
        } finally {
            setLoading(false);
        }
    }, []);

    // Handle input changes with debounce
    const handleInputChange = (e) => {
        const val = e.target.value;
        setQuery(val);

        if (debounceTimerRef.current) {
            clearTimeout(debounceTimerRef.current);
        }

        debounceTimerRef.current = setTimeout(() => {
            doSearch(val);
        }, 260);
    };

    // Handle search tab change (instant client-side filter)
    const handleTabChange = (tab) => {
        setActiveTab(tab);
    };

    // Handle chip click
    const handleChipClick = (keyword) => {
        setQuery(keyword);
        doSearch(keyword, activeTab);
        if (inputRef.current) {
            inputRef.current.focus();
        }
    };

    // Clear search
    const handleClear = () => {
        setQuery('');
        setSearchResult(prev => ({
            ...prev,
            query: '',
            total: 0,
            model_count: 0,
            instance_count: 0,
            models: [],
            instances: [],
            related_groups: [],
            related_count: 0,
        }));
        if (inputRef.current) {
            inputRef.current.focus();
        }
    };

    const hasResults = query.trim().length > 0;

    // 后端把「只有关联对象命中关键词」的实例也放进 instances，并用 matched_via 标记，
    // 这里分开渲染，避免用户把关联命中的结果误认为是自己的字段命中了。
    const allInstances = searchResult.instances || [];
    const directInstances = allInstances.filter(i => !i.matched_via);
    const relatedInstances = allInstances.filter(i => i.matched_via);
    const relatedGroups = searchResult.related_groups || [];

    const showModels = activeTab === 'all' || activeTab === 'model';
    const showInstances = activeTab === 'all' || activeTab === 'instance';
    const showRelatedArea = searchResult.relation_enabled && (activeTab === 'all' || activeTab === 'relation');
    // 「通过关联命中」既是实例结果也是关联结果，所以在关联页签里也要出现
    const showRelationHits = searchResult.relation_enabled && (showInstances || activeTab === 'relation');
    // 汇总区只收「本身没匹配上关键词」的关联数据（后端已排除掉上面的结果卡片），所以不会与上面的卡片重复
    const showRelatedSummary = showRelatedArea && relatedGroups.length > 0;

    // 跳到模型数据页定位实例（与实例卡片原有跳转方式保持一致）
    const openInstancePage = (target) => {
        if (!target) return;
        const modelKey = target.model_definition_id || target.model_id || '';
        navigate(`/model-instances?modelDefinitionId=${encodeURIComponent(modelKey)}&keyword=${encodeURIComponent(target.display_name || '')}`);
    };

    // 卡片内的关联芯片：正向（我指向它）与反向（它指向我）用不同图标区分
    const renderRelationChips = (inst) => {
        const relations = inst.relations || [];
        if (!relations.length) return null;
        return (
            <div className="home-search-relation-row">
                <span className="home-search-relation-label">
                    <i className="bi bi-diagram-3"></i>
                    关联 {relations.length}
                </span>
                {relations.map((rel) => (
                    <button
                        key={`${rel.direction}-${rel.model_id}-${rel.field_label}-${rel.instance_id}`}
                        type="button"
                        className={`home-search-relation-chip ${rel.matched ? 'is-matched' : ''}`}
                        title={`${rel.model_name} · ${rel.field_label}${rel.direction === 'incoming' ? '（对方关联了本条数据）' : ''}`}
                        onClick={(e) => {
                            e.stopPropagation();
                            openInstancePage(rel);
                        }}
                    >
                        <i className={`bi ${rel.direction === 'incoming' ? 'bi-arrow-up-left' : 'bi-arrow-up-right'} home-search-relation-arrow`}></i>
                        <span className="home-search-relation-field">{rel.field_label}</span>
                        <span className="home-search-relation-name">{rel.display_name}</span>
                        {rel.matched && <span className="home-search-relation-hit">已命中</span>}
                    </button>
                ))}
            </div>
        );
    };

    const renderRelationVia = (inst) => {
        const via = inst.relation_via || [];
        if (!via.length) return null;
        const first = via[0];
        const more = via.length > 1 ? ` 等 ${via.length} 处关联` : '';
        return (
            <div className="home-search-via-line" onClick={(e) => {
                e.stopPropagation();
                openInstancePage({
                    model_definition_id: first.model_definition_id || first.model_id,
                    display_name: first.display_name,
                });
            }}>
                <i className="bi bi-link-45deg"></i>
                <span>
                    未直接匹配关键词，因关联对象 <strong>{first.display_name}</strong>（{first.model_name} · {first.field_label}）{more} 被检索到
                </span>
            </div>
        );
    };

    // 关联资源汇总区：本次搜索牵出的、但没有作为结果卡片出现的实例，按模型分组
    const renderRelatedGroups = () => {
        if (!relatedGroups.length) return null;
        return (
            <div className="home-search-related-section">
                <div className="home-search-section-title">
                    <i className="bi bi-diagram-3"></i>
                    <span>关联资源 ({searchResult.related_count || 0})</span>
                    <span className="home-search-section-hint">与搜索结果存在关联关系、但本身未匹配关键词的数据</span>
                </div>
                {relatedGroups.map((group) => (
                    <div key={group.model_id} className="home-search-related-group">
                        <button
                            type="button"
                            className="home-search-related-group-head"
                            onClick={() => navigate(`/model-instances?modelDefinitionId=${encodeURIComponent(group.model_definition_id || group.model_id)}`)}
                        >
                            <span className="home-search-related-group-name">{group.model_name}</span>
                            <span className="home-search-related-group-count">{group.count} 条</span>
                            <i className="bi bi-chevron-right"></i>
                        </button>
                        <div className="home-search-related-chips">
                            {(group.items || []).map((item) => (
                                <button
                                    key={item.instance_id}
                                    type="button"
                                    className="home-search-relation-chip"
                                    title={`${item.model_name} · ${item.field_label}`}
                                    onClick={() => openInstancePage(item)}
                                >
                                    <span className="home-search-relation-field">{item.field_label}</span>
                                    <span className="home-search-relation-name">{item.display_name}</span>
                                </button>
                            ))}
                            {group.count > (group.items || []).length && (
                                <span className="home-search-related-more">
                                    另有 {group.count - group.items.length} 条…
                                </span>
                            )}
                        </div>
                    </div>
                ))}
            </div>
        );
    };

    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar/>
                <div className="app-content">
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
                title="首页"
                subtitle="全局资源搜索"
                message="您没有访问首页的权限，请联系管理员分配 home:read 权限。"
            />
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar/>

            <div
                className={`app-content home-search-container ${hasResults ? 'has-results' : ''}`}
                style={{
                    padding: '52px 20px 24px 20px',
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: 'center',
                    justifyContent: 'flex-start',
                    height: '100vh',
                    overflow: 'auto',
                    marginLeft: 4,
                    marginRight: 6,
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 12,
                    boxSizing: 'border-box'
                }}
            >
                <div className={`home-search-inner-wrapper ${hasResults ? 'has-results' : ''}`}>
                    {/* 搜索框与分类 Tab 顶部吸顶区域 */}
                    <div className={`home-search-sticky-header ${hasResults ? 'is-sticky' : ''}`}>
                        {/* 顶部居中 Hero 区域 */}
                        <div className={`home-search-hero ${hasResults ? 'has-results' : ''}`}>
                            <h1 className="home-search-title">全局资源搜索</h1>
                            <p className="home-search-subtitle">
                                统一检索资产数据，快速定位资源名称、IP、序列号与模型字段，并按关联关系带出一跳之内的相关资源
                            </p>
                        </div>

                {/* 核心单一搜索框 */}
                <div className="home-search-box-wrapper">
                    <div className="home-search-box">
                        <div className="home-search-input-icon">
                            <i className="bi bi-search"></i>
                        </div>
                        <input
                            ref={inputRef}
                            type="text"
                            className="home-search-input"
                            placeholder="输入模型名称、模型ID、或任意配置属性进行检索..."
                            value={query}
                            onChange={handleInputChange}
                            onKeyDown={(e) => {
                                if (e.key === 'Enter') {
                                    doSearch(query, activeTab);
                                } else if (e.key === 'Escape') {
                                    handleClear();
                                }
                            }}
                        />
                        {loading && (
                            <i className="bi bi-arrow-repeat home-search-spinner"></i>
                        )}
                        {query && !loading && (
                            <button
                                type="button"
                                className="home-search-clear-btn"
                                onClick={handleClear}
                                title="清空搜索 (Esc)"
                            >
                                <i className="bi bi-x-circle-fill"></i>
                            </button>
                        )}
                    </div>

                    {/* 初始状态：推荐快捷检索标签 */}
                    {!hasResults && searchResult.popular_models && searchResult.popular_models.length > 0 && (
                        <div className="home-search-suggestions">
                            <span className="home-search-suggestion-label">
                                <i className="bi bi-stars" style={{marginRight: 4, color: 'var(--primary)'}}></i>
                                常用查询：
                            </span>
                            {searchResult.popular_models.map((m) => (
                                <button
                                    key={m.id}
                                    type="button"
                                    className="home-search-chip"
                                    onClick={() => handleChipClick(m.name || m.model_id)}
                                >
                                    <span>{m.name || m.model_id}</span>
                                    {m.instance_count > 0 && (
                                        <span style={{opacity: 0.6, fontSize: 11}}>({m.instance_count})</span>
                                    )}
                                </button>
                            ))}
                        </div>
                    )}
                </div>

                {/* 搜索结果分类 Tabs */}
                {hasResults && (
                    <div className="home-search-tabs">
                        <button
                            type="button"
                            className={`home-search-tab-btn ${activeTab === 'all' ? 'active' : ''}`}
                            onClick={() => handleTabChange('all')}
                        >
                            <span>全部结果</span>
                            <span className="home-search-tab-count">{searchResult.total}</span>
                        </button>
                        <button
                            type="button"
                            className={`home-search-tab-btn ${activeTab === 'model' ? 'active' : ''}`}
                            onClick={() => handleTabChange('model')}
                        >
                            <i className="bi bi-box-seam"></i>
                            <span>模型定义</span>
                            <span className="home-search-tab-count">{searchResult.model_count}</span>
                        </button>
                        <button
                            type="button"
                            className={`home-search-tab-btn ${activeTab === 'instance' ? 'active' : ''}`}
                            onClick={() => handleTabChange('instance')}
                        >
                            <i className="bi bi-layers"></i>
                            <span>实例数据</span>
                            <span className="home-search-tab-count">{searchResult.instance_count}</span>
                        </button>
                        {searchResult.relation_enabled && (searchResult.related_count > 0 || relatedInstances.length > 0) && (
                            <button
                                type="button"
                                className={`home-search-tab-btn ${activeTab === 'relation' ? 'active' : ''}`}
                                onClick={() => handleTabChange('relation')}
                            >
                                <i className="bi bi-diagram-3"></i>
                                <span>关联关系</span>
                                <span className="home-search-tab-count">{(searchResult.related_count || 0) + relatedInstances.length}</span>
                            </button>
                        )}
                    </div>
                )}
                </div>

                {/* 搜索结果展示列表 */}
                {hasResults && (
                    <div className="home-search-results-area">
                        {/* 1. 模型搜索结果 */}
                        {showModels && searchResult.models && searchResult.models.length > 0 && (
                            <div style={{display: 'flex', flexDirection: 'column', gap: 10}}>
                                <div className="home-search-section-title">
                                    <i className="bi bi-box-seam"></i>
                                    <span>模型定义 ({searchResult.models.length})</span>
                                </div>
                                {searchResult.models.map((model) => (
                                    <div
                                        key={model.id}
                                        className="home-search-model-card"
                                        onClick={() => navigate(`/models?id=${model.id || model.model_id}`)}
                                    >
                                        <div className="home-search-model-icon">
                                            <i className="bi bi-box-seam"></i>
                                        </div>
                                        <div className="home-search-model-info">
                                            <div className="home-search-model-header">
                                                <span className="home-search-model-name">
                                                    <HighlightText text={model.name} highlight={query}/>
                                                </span>
                                                <span className="home-search-model-code">
                                                    <HighlightText text={model.model_id} highlight={query}/>
                                                </span>
                                                {model.category && (
                                                    <span className="home-search-model-badge">
                                                        <HighlightText text={model.category} highlight={query}/>
                                                    </span>
                                                )}
                                            </div>
                                            {model.description && (
                                                <div className="home-search-model-desc">
                                                    <HighlightText text={model.description} highlight={query}/>
                                                </div>
                                            )}
                                            <div className="home-search-model-footer">
                                                <span>
                                                    <i className="bi bi-database" style={{marginRight: 4}}></i>
                                                    包含 <strong>{model.instance_count}</strong> 条实例数据
                                                </span>
                                                {model.fields_summary && model.fields_summary.length > 0 && (
                                                    <span>
                                                        <i className="bi bi-list-columns" style={{marginRight: 4}}></i>
                                                        {model.fields_summary.slice(0, 5).join('、')}
                                                        {model.fields_summary.length > 5 ? ' 等' : ''}
                                                    </span>
                                                )}
                                                {model.matched_fields && model.matched_fields.length > 0 && (
                                                    <div style={{display: 'flex', gap: 4, flexWrap: 'wrap'}}>
                                                        {model.matched_fields.map((mf, idx) => (
                                                            <span key={idx} className="home-search-matched-chip" style={{fontSize: 11}}>
                                                                <HighlightText text={mf} highlight={query}/>
                                                            </span>
                                                        ))}
                                                    </div>
                                                )}
                                            </div>
                                        </div>
                                        <i className="bi bi-chevron-right" style={{color: 'var(--text-3)', alignSelf: 'center'}}></i>
                                    </div>
                                ))}
                            </div>
                        )}

                        {/* 2. 实例数据搜索结果 */}
                        {showInstances && directInstances.length > 0 && (
                            <div style={{display: 'flex', flexDirection: 'column', gap: 10, marginTop: showModels && searchResult.models.length > 0 ? 12 : 0}}>
                                <div className="home-search-section-title">
                                    <i className="bi bi-layers"></i>
                                    <span>实例数据 ({directInstances.length})</span>
                                </div>
                                {directInstances.map((inst) => (
                                    <div
                                        key={inst.id}
                                        className="home-search-instance-card"
                                        onClick={() => openInstancePage(inst)}
                                    >
                                        <div className="home-search-instance-header">
                                            <div className="home-search-instance-title-area">
                                                <span className="home-search-instance-name">
                                                    <HighlightText text={inst.display_name} highlight={query}/>
                                                </span>
                                                <span className="home-search-instance-model-tag">
                                                    <HighlightText text={inst.model_name || inst.model_id} highlight={query}/>
                                                </span>
                                            </div>
                                            {inst.updated_at && (
                                                <span className="home-search-instance-time">
                                                    更新于 {inst.updated_at}
                                                </span>
                                            )}
                                        </div>

                                        {/* 匹配的高亮字段芯片 */}
                                        {inst.matched_pairs && inst.matched_pairs.length > 0 && (
                                            <div className="home-search-instance-matched-grid">
                                                {inst.matched_pairs.map((pair, idx) => (
                                                    <div key={idx} className="home-search-matched-chip">
                                                        <span className="home-search-matched-chip-key">{pair.label}:</span>
                                                        <span>
                                                            <HighlightText text={pair.value} highlight={query}/>
                                                        </span>
                                                    </div>
                                                ))}
                                            </div>
                                        )}

                                        {/* 该实例一跳之内的关联资源 */}
                                        {renderRelationChips(inst)}
                                    </div>
                                ))}
                            </div>
                        )}

                        {/* 3. 通过关联对象命中的实例 */}
                        {showRelationHits && relatedInstances.length > 0 && (
                            <div className="home-search-related-hits-block">
                                <div className="home-search-section-title">
                                    <i className="bi bi-diagram-3"></i>
                                    <span>通过关联命中 ({relatedInstances.length})</span>
                                    <span className="home-search-section-hint">自身字段未匹配关键词，但其关联对象命中了</span>
                                </div>
                                {relatedInstances.map((inst) => (
                                    <div
                                        key={inst.id}
                                        className="home-search-instance-card is-relation-hit"
                                        onClick={() => openInstancePage(inst)}
                                    >
                                        <div className="home-search-instance-header">
                                            <div className="home-search-instance-title-area">
                                                <span className="home-search-instance-name">
                                                    {inst.display_name}
                                                </span>
                                                <span className="home-search-instance-model-tag">
                                                    {inst.model_name || inst.model_id}
                                                </span>
                                                <span className="home-search-relation-badge">关联命中</span>
                                            </div>
                                            {inst.updated_at && (
                                                <span className="home-search-instance-time">
                                                    更新于 {inst.updated_at}
                                                </span>
                                            )}
                                        </div>
                                        {renderRelationVia(inst)}
                                        {renderRelationChips(inst)}
                                    </div>
                                ))}
                            </div>
                        )}

                        {/* 4. 关联资源汇总 */}
                        {showRelatedSummary && renderRelatedGroups()}

                        {/* 无结果空状态 */}
                        {!loading && (
                            (activeTab === 'all' && searchResult.total === 0) ||
                            (activeTab === 'model' && searchResult.model_count === 0) ||
                            (activeTab === 'instance' && searchResult.instance_count === 0) ||
                            (activeTab === 'relation' && !searchResult.related_count && relatedInstances.length === 0)
                        ) && (
                            <div className="home-search-empty-box">
                                <i className="bi bi-search home-search-empty-icon"></i>
                                <div className="home-search-empty-text">
                                    {activeTab === 'model'
                                        ? `未找到与「${query}」相关的模型定义`
                                        : activeTab === 'instance'
                                            ? `未找到与「${query}」相关的实例数据`
                                            : activeTab === 'relation'
                                                ? `未找到与「${query}」的搜索结果相关联的数据`
                                                : `未找到与「${query}」相关的模型或实例数据`}
                                </div>
                                <div className="home-search-empty-hint">请尝试输入其他关键词、模型名称、IP、SN或主机名检索</div>
                            </div>
                        )}
                    </div>
                )}
                </div>
            </div>

            {/* 实例详细属性抽屉 */}
            {selectedInstance && (
                <div
                    className="home-search-detail-drawer-overlay"
                    onClick={() => setSelectedInstance(null)}
                >
                    <div
                        className="home-search-detail-drawer"
                        onClick={(e) => e.stopPropagation()}
                    >
                        <div className="home-search-detail-header">
                            <h2 className="home-search-detail-title">
                                <i className="bi bi-layers" style={{color: 'var(--primary)'}}></i>
                                <span>实例详情 · {selectedInstance.display_name}</span>
                            </h2>
                            <button
                                type="button"
                                className="home-search-detail-close-btn"
                                onClick={() => setSelectedInstance(null)}
                            >
                                <i className="bi bi-x-lg"></i>
                            </button>
                        </div>

                        <div className="home-search-detail-body">
                            <div style={{marginBottom: 16, display: 'flex', gap: 8, alignItems: 'center'}}>
                                <span className="home-search-instance-model-tag">
                                    所属模型: {selectedInstance.model_name || selectedInstance.model_id}
                                </span>
                                <button
                                    type="button"
                                    className="btn btn-default"
                                    style={{fontSize: 12, padding: '4px 8px'}}
                                    onClick={() => navigate(`/model-instances?model_id=${selectedInstance.model_id}`)}
                                >
                                    <i className="bi bi-box-arrow-up-right" style={{marginRight: 4}}></i>
                                    前往模型数据列表
                                </button>
                            </div>

                            <table className="home-search-detail-table">
                                <thead>
                                    <tr>
                                        <th>属性字段</th>
                                        <th>属性值</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    <tr>
                                        <th>实例ID</th>
                                        <td><code>{selectedInstance.id}</code></td>
                                    </tr>
                                    {selectedInstance.data && Object.entries(selectedInstance.data).map(([k, v]) => (
                                        <tr key={k}>
                                            <th>{k}</th>
                                            <td>
                                                <HighlightText text={typeof v === 'object' ? JSON.stringify(v) : String(v != null ? v : '')} highlight={query}/>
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
}
