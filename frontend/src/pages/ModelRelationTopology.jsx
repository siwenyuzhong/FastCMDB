import React, {useState, useEffect, useCallback, useRef, useMemo} from 'react';
import {useNavigate, useSearchParams} from 'react-router-dom';
import {api, getStoredAuthToken} from '../api';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';

const NODE_WIDTH = 200;
const NODE_HEIGHT = 80;
// 单个关系超过该数量时默认折叠为聚合节点
const AGGREGATE_THRESHOLD = 8;
// 根节点默认 Y 坐标（编辑区域中间偏左）
const ROOT_Y = 180;

function formatDateTime(value) {
    if (!value) return '—';
    const normalizedValue = String(value).includes('T') ? String(value) : String(value).replace(' ', 'T');
    const date = new Date(normalizedValue);
    if (Number.isNaN(date.getTime())) return String(value);
    const y = date.getFullYear();
    const m = String(date.getMonth() + 1).padStart(2, '0');
    const d = String(date.getDate()).padStart(2, '0');
    const h = String(date.getHours()).padStart(2, '0');
    const min = String(date.getMinutes()).padStart(2, '0');
    const s = String(date.getSeconds()).padStart(2, '0');
    return `${y}-${m}-${d} ${h}:${min}:${s}`;
}

function RelationTypeLabel({type}) {
    const labels = {
        'one_to_one': '一对一',
        'oneToOne': '一对一',
        'one_to_many': '一对多',
        'oneToMany': '一对多',
        'many_to_one': '多对一',
        'manyToOne': '多对一',
        'many_to_many': '多对多',
        'manyToMany': '多对多',
    };
    return <span style={{fontSize: 10, color: 'var(--accent)', padding: '1px 6px', borderRadius: 3, background: 'rgba(99,102,241,0.1)'}}>{labels[type] || type}</span>;
}

const getDisplayField = (modelDef) => {
    if (!modelDef?.fields) return null;
    return modelDef.fields.find(f => f.type !== 'relation' && !f.name?.startsWith('_relation_'));
};

const buildInitialNode = (model, instance) => {
    const displayField = getDisplayField(model);
    return {
        id: instance.id,
        instance_id: instance.id,
        model_name: model.name,
        model_id: model.id,
        label: (displayField && instance.data?.[displayField.name]) || instance.data?.name || instance.data?.uniqueId || instance.id,
        data: instance.data,
        x: 50,
        y: 180,
        width: 200,
        height: 80,
        hasMore: false,
    };
};

function TopologyNode({node, isSelected, onSelect, onExpand, onDrag, onDelete, onNameClick, dimmed, highlighted, onHover}) {
    const [isDragging, setIsDragging] = React.useState(false);
    const [isHovered, setIsHovered] = React.useState(false);
    const dragStartRef = React.useRef(null);
    const nameClickTimerRef = React.useRef(null);

    const isAggregate = !!node.isAggregate;

    const handleMouseDown = (e) => {
        if (e.button !== 0) return;
        e.stopPropagation();
        setIsDragging(true);
        dragStartRef.current = {
            x: e.clientX,
            y: e.clientY,
            nodeX: node.x,
            nodeY: node.y,
        };

        const handleMouseMove = (e) => {
            if (!dragStartRef.current) return;
            const dx = e.clientX - dragStartRef.current.x;
            const dy = e.clientY - dragStartRef.current.y;
            onDrag(node.id, dragStartRef.current.nodeX + dx, dragStartRef.current.nodeY + dy);
        };

        const handleMouseUp = () => {
            setIsDragging(false);
            dragStartRef.current = null;
            document.removeEventListener('mousemove', handleMouseMove);
            document.removeEventListener('mouseup', handleMouseUp);
        };

        document.addEventListener('mousemove', handleMouseMove);
        document.addEventListener('mouseup', handleMouseUp);
    };

    return (
        <div
            style={{
                width: NODE_WIDTH,
                minHeight: NODE_HEIGHT,
                background: isAggregate ? 'rgba(245,158,11,0.08)' : (isSelected ? 'rgba(99,102,241,0.15)' : 'rgba(128,128,128,0.08)'),
                border: isAggregate
                    ? (isSelected ? '2px solid #6366f1' : (highlighted ? '2px solid #f59e0b' : '1px dashed #f59e0b'))
                    : (isSelected ? '2px solid #6366f1' : (highlighted ? '2px solid #f59e0b' : '1px solid var(--border-2)')),
                borderRadius: 10,
                padding: '12px 16px',
                cursor: isDragging ? 'grabbing' : 'grab',
                transition: isDragging ? 'none' : 'all 0.2s',
                position: 'relative',
                userSelect: 'none',
                boxSizing: 'border-box',
                overflow: 'hidden',
                opacity: dimmed ? 0.25 : 1,
            }}
            onMouseDown={handleMouseDown}
            onClick={() => onSelect(node)}
            onDoubleClick={() => onExpand(node)}
            onMouseEnter={() => { setIsHovered(true); if (onHover) onHover(node.id); }}
            onMouseLeave={() => { setIsHovered(false); if (onHover) onHover(null); }}
        >
            {onDelete && (
                <button
                    onClick={(e) => { e.stopPropagation(); e.preventDefault(); onDelete(node.id); }}
                    style={{
                        position: 'absolute',
                        top: 4,
                        right: 4,
                        width: 20,
                        height: 20,
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        background: 'rgba(239,68,68,0.1)',
                        border: 'none',
                        borderRadius: 4,
                        cursor: 'pointer',
                        fontSize: 12,
                        color: '#ef4444',
                        opacity: isHovered ? 1 : 0,
                        transition: 'opacity 0.2s',
                        padding: 0,
                        lineHeight: 1,
                        zIndex: 1,
                    }}
                    title="删除此节点"
                >
                    <i className="bi bi-x-lg"/>
                </button>
            )}
            <div style={{display: 'flex', alignItems: 'center', gap: 6, marginBottom: 6}}>
                <span style={{fontSize: 11, color: 'var(--text-3)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>{node.model_name}</span>
                {node.hasMore ? (
                    <span
                        style={{fontSize: 9, color: '#f59e0b', background: 'rgba(245,158,11,0.15)', padding: '1px 6px', borderRadius: 8, cursor: 'pointer', flexShrink: 0}}
                        onClick={(e) => { e.stopPropagation(); onExpand(node); }}
                        title="点击展开更多关联"
                    >
                        可展开
                    </span>
                ) : (
                    <span
                        style={{fontSize: 9, color: 'var(--text-3)', background: 'rgba(128,128,128,0.15)', padding: '1px 6px', borderRadius: 8, flexShrink: 0}}
                    >
                        双击展开
                    </span>
                )}
            </div>
            <div
                style={{fontSize: 13, fontWeight: 600, color: 'var(--text)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', cursor: 'pointer'}}
                onClick={(e) => {
                    e.stopPropagation();
                    if (isAggregate) {
                        onExpand(node);
                        return;
                    }
                    if (nameClickTimerRef.current) {
                        clearTimeout(nameClickTimerRef.current);
                        nameClickTimerRef.current = null;
                        return;
                    }
                    nameClickTimerRef.current = setTimeout(() => {
                        nameClickTimerRef.current = null;
                        onNameClick(node);
                    }, 250);
                }}
                title={isAggregate ? '点击展开该关联的全部节点' : '点击查看实例详情'}
            >
                {node.label || node.instance_id}
            </div>
            <div style={{fontSize: 10, color: 'var(--text-3)', marginTop: 4, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>
                {isAggregate
                    ? `共 ${(node.aggregate?.targets || []).length} 条关联，点击查看`
                    : `ID: ${node.instance_id}`}
            </div>
        </div>
    );
}

function TopologyEdge({from, to, relation, theme, onDelete, dimmed, highlight}) {
    const [isDragging, setIsDragging] = React.useState(false);
    const [offset, setOffset] = React.useState({x: 0, y: 0});
    const [isHover, setIsHover] = React.useState(false);
    const dragStartRef = React.useRef(null);

    const startX = from.x + NODE_WIDTH;
    const startY = from.y + NODE_HEIGHT / 2;
    const endX = to.x;
    const endY = to.y + NODE_HEIGHT / 2;
    const midX = (startX + endX) / 2 + offset.x;
    const midY = (startY + endY) / 2 + offset.y;

    const handleMouseDown = (e) => {
        e.stopPropagation();
        setIsDragging(true);
        dragStartRef.current = {x: e.clientX, y: e.clientY, offsetX: offset.x, offsetY: offset.y};

        const handleMouseMove = (e) => {
            if (!dragStartRef.current) return;
            const dx = e.clientX - dragStartRef.current.x;
            const dy = e.clientY - dragStartRef.current.y;
            setOffset({x: dragStartRef.current.offsetX + dx, y: dragStartRef.current.offsetY + dy});
        };

        const handleMouseUp = () => {
            setIsDragging(false);
            dragStartRef.current = null;
            document.removeEventListener('mousemove', handleMouseMove);
            document.removeEventListener('mouseup', handleMouseUp);
        };

        document.addEventListener('mousemove', handleMouseMove);
        document.addEventListener('mouseup', handleMouseUp);
    };

    const edgeStroke = highlight ? '#f59e0b' : (theme === 'dark' ? 'rgba(96,165,250,0.75)' : 'rgba(59,130,246,0.6)');
    const edgeMarker = highlight ? 'url(#arrowhead-highlight)' : (theme === 'dark' ? 'url(#arrowhead-dark)' : 'url(#arrowhead)');

    return (
        <g 
            onMouseEnter={() => setIsHover(true)}
            onMouseLeave={() => setIsHover(false)}
            opacity={dimmed ? 0.15 : 1}
        >
            <path
                d={`M ${startX} ${startY} C ${midX} ${startY}, ${midX} ${endY}, ${endX} ${endY}`}
                stroke={edgeStroke}
                strokeWidth={highlight ? 1.8 : (isHover ? 2.5 : 1.2)}
                fill="none"
                markerEnd={edgeMarker}
                style={{transition: 'stroke-width 0.2s'}}
            />
            <g 
                style={{cursor: isDragging ? 'grabbing' : 'grab'}}
                onMouseDown={handleMouseDown}
            >
                <text x={midX} y={midY - 4} textAnchor="middle" fill={highlight ? '#f59e0b' : (theme === 'dark' ? '#ffffff' : '#1f2937')} fontSize={isHover ? 12 : (highlight ? 11 : 10)} fontWeight={isHover ? 600 : (highlight ? 600 : 500)} style={{transition: 'font-size 0.2s'}}>
                    {relation.field_label || relation.field_name}
                </text>
                <text x={midX} y={midY + 10} textAnchor="middle" fill={highlight ? '#f59e0b' : (theme === 'dark' ? '#9ca3af' : '#6b7280')} fontSize={isHover ? 10 : (highlight ? 10 : 9)} style={{transition: 'font-size 0.2s'}}>
                    <RelationTypeLabel type={relation.relation_type} />
                </text>
            </g>
            {onDelete && (
                <g
                    style={{cursor: 'pointer', opacity: isHover ? 1 : 0, transition: 'opacity 0.2s'}}
                    onClick={(e) => { e.stopPropagation(); onDelete(); }}
                >
                    <circle cx={midX + 50} cy={midY} r={10} fill="rgba(239,68,68,0.15)" stroke="#ef4444" strokeWidth={1}/>
                    <text x={midX + 50} y={midY + 4} textAnchor="middle" fill="#ef4444" fontSize={10} fontWeight={600}>×</text>
                </g>
            )}
        </g>
    );
}

function NewTopologySelector({instanceId, instanceData, modelData, onConfirm, onClose}) {
    const displayName = (() => {
        const displayField = modelData?.fields?.find(f => f.type !== 'relation' && !f.name?.startsWith('_relation_'));
        return (displayField && instanceData?.data?.[displayField.name]) || instanceData?.data?.name || instanceData?.data?.uniqueId || instanceId;
    })();

    return (
        <div className="modal-overlay" onClick={onClose}>
            <div className="modal-box" style={{width: 420}} onClick={e => e.stopPropagation()}>
                <div className="modal-accent"/>
                <div className="modal-header">
                    <div className="modal-title-group">
                        <span className="modal-icon"><i className="bi bi-plus-circle"/></span>
                        <div>
                            <h3 className="modal-title">新建拓扑</h3>
                            <div className="modal-subtitle">将以当前实例作为起点创建新拓扑</div>
                        </div>
                    </div>
                    <button className="modal-close" onClick={onClose}>✕</button>
                </div>
                <div className="modal-body" style={{padding: '12px 24px'}}>
                    <div style={{
                        padding: '12px 16px',
                        background: 'rgba(99,102,241,0.08)',
                        border: '1px solid rgba(99,102,241,0.2)',
                        borderRadius: 8,
                        marginBottom: 16,
                    }}>
                        <div style={{display: 'flex', alignItems: 'center', gap: 8}}>
                            <i className="bi bi-file-earmark" style={{color: '#6366f1'}}/>
                            <span style={{fontWeight: 500, fontSize: 13}}>{displayName}</span>
                        </div>
                        <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 4}}>
                            模型: {modelData?.name || '—'} · ID: {instanceId}
                        </div>
                    </div>
                    <div style={{fontSize: 12, color: 'var(--text-2)'}}>
                        确认创建新拓扑吗？当前拓扑内容将被清空。
                    </div>
                </div>
                <div className="modal-footer">
                    <button className="btn" onClick={onClose}>取消</button>
                    <button className="btn btn-primary" onClick={onConfirm}>确认创建</button>
                </div>
            </div>
        </div>
    );
}

function RelationSelector({relations, onSelect, onClose}) {
    return (
        <div className="modal-overlay" onClick={onClose}>
            <div className="modal-box" style={{width: 480}} onClick={e => e.stopPropagation()}>
                <div className="modal-accent"/>
                <div className="modal-header">
                    <div className="modal-title-group">
                        <span className="modal-icon"><i className="bi bi-diagram-3"/></span>
                        <div>
                            <h3 className="modal-title">选择关联关系</h3>
                            <div className="modal-subtitle">点击节点可展开关联数据</div>
                        </div>
                    </div>
                    <button className="modal-close" onClick={onClose}>✕</button>
                </div>
                <div className="modal-body" style={{maxHeight: 400, overflow: 'auto', padding: '12px 24px'}}>
                    {relations.map((rel, idx) => (
                        <div
                            key={idx}
                            style={{
                                padding: '12px 16px',
                                border: '1px solid var(--border-2)',
                                borderRadius: 8,
                                marginBottom: 8,
                                cursor: 'pointer',
                                transition: 'all 0.2s',
                            }}
                            onClick={() => onSelect(rel)}
                            onMouseEnter={e => e.currentTarget.style.borderColor = '#6366f1'}
                            onMouseLeave={e => e.currentTarget.style.borderColor = 'var(--border-2)'}
                        >
                            <div style={{display: 'flex', alignItems: 'center', gap: 8, marginBottom: 6}}>
                                <span style={{fontWeight: 600, fontSize: 13}}>{rel.target_model_name}</span>
                                <RelationTypeLabel type={rel.relation_type} />
                            </div>
                            <div style={{fontSize: 12, color: 'var(--text-2)'}}>
                                关联字段：{rel.field_label || rel.field_name}
                            </div>
                            <div style={{fontSize: 12, color: 'var(--text-3)', marginTop: 4}}>
                                共 {rel.target_instances?.length || 0} 条关联数据
                            </div>
                        </div>
                    ))}
                </div>
                <div className="modal-footer">
                    <button className="btn" onClick={onClose}>取消</button>
                </div>
            </div>
        </div>
    );
}

function TopologyList({topologies, selectedId, onSelect, onDelete}) {
    return (
        <div style={{
            width: 260,
            minWidth: 260,
            flexShrink: 0,
            borderLeft: '1px solid var(--border-2)',
            borderRight: '1px solid var(--border-2)',
            background: 'var(--surface)',
            display: 'flex',
            flexDirection: 'column',
        }}>
            <div style={{
                padding: '12px 16px',
                borderBottom: '1px solid var(--border-2)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
            }}>
                <span style={{fontSize: 13, fontWeight: 600}}>拓扑列表</span>
                <span style={{fontSize: 11, color: 'var(--text-3)'}}>{topologies.length} 个</span>
            </div>
            <div style={{flex: 1, overflow: 'auto', padding: '8px'}}>
                {topologies.length === 0 ? (
                    <div style={{padding: 20, textAlign: 'center', color: 'var(--text-3)', fontSize: 12}}>
                        暂无保存的拓扑
                    </div>
                ) : (
                    topologies.map(topo => (
                        <div
                            key={topo.id}
                            style={{
                                padding: '10px 12px',
                                borderRadius: 8,
                                cursor: 'pointer',
                                marginBottom: 4,
                                background: selectedId === topo.id ? 'rgba(99,102,241,0.12)' : 'transparent',
                                border: selectedId === topo.id ? '1px solid rgba(99,102,241,0.3)' : '1px solid transparent',
                                transition: 'all 0.2s',
                            }}
                            onClick={() => onSelect(topo)}
                        >
                            <div style={{display: 'flex', alignItems: 'center', justifyContent: 'space-between'}}>
                                <span style={{fontSize: 13, fontWeight: 500, color: 'var(--text)'}}>{topo.name}</span>
                                <button
                                    className="btn btn-sm"
                                    style={{padding: '2px 6px', fontSize: 10}}
                                    onClick={(e) => { e.stopPropagation(); onDelete(topo.id); }}
                                    title="删除"
                                >
                                    <i className="bi bi-trash"/>
                                </button>
                            </div>
                            <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 4}}>
                                {topo.nodes.length} 个节点 · {formatDateTime(topo.created_at)}
                            </div>
                        </div>
                    ))
                )}
            </div>
        </div>
    );
}

export default function ModelRelationTopology() {
    const navigate = useNavigate();
    const [searchParams] = useSearchParams();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();

    const instanceId = searchParams.get('instanceId');
    const modelId = searchParams.get('modelId');

    const [loading, setLoading] = useState(true);
    const [error, setError] = useState('');
    const [instanceData, setInstanceData] = useState(null);
    const [modelData, setModelData] = useState(null);
    const [topologyNodes, setTopologyNodes] = useState([]);
    const [topologyEdges, setTopologyEdges] = useState([]);
    const [selectedNode, setSelectedNode] = useState(null);
    const [showRelationSelector, setShowRelationSelector] = useState(false);
    const [currentRelations, setCurrentRelations] = useState([]);
    const [topologies, setTopologies] = useState([]);
    const [selectedTopologyId, setSelectedTopologyId] = useState(null);
    const [maxDisplayNodes, setMaxDisplayNodes] = useState(10);

    // 新建拓扑相关状态
    const [showNewTopologyModal, setShowNewTopologyModal] = useState(false);

    const canvasRef = useRef(null);
    const [canvasOffset, setCanvasOffset] = useState({x: 0, y: 0});
    const [canvasScale, setCanvasScale] = useState(() => {
        const saved = localStorage.getItem(`topology_scale_${instanceId}`);
        return saved ? parseFloat(saved) : 1;
    });
    const [isCanvasDragging, setIsCanvasDragging] = useState(false);
    const canvasDragStartRef = useRef(null);
    const topologyLoadedRef = useRef(false);

    const [detailNode, setDetailNode] = useState(null);
    const [detailData, setDetailData] = useState(null);
    const [detailModel, setDetailModel] = useState(null);
    const [detailLoading, setDetailLoading] = useState(false);

    // 高亮过滤：选中节点及其直接邻居为高亮集合
    const focusSet = useMemo(() => {
        const s = new Set();
        if (selectedNode) {
            topologyEdges.forEach(e => {
                if (e.from === selectedNode.id) s.add(e.to);
                if (e.to === selectedNode.id) s.add(e.from);
            });
            s.add(selectedNode.id);
        }
        return s;
    }, [selectedNode, topologyEdges]);

    // 鼠标悬停：高亮从根节点到该节点的整条链路
    const [hoverNodeId, setHoverNodeId] = useState(null);
    const hoverPathIds = useMemo(() => {
        const s = new Set();
        if (hoverNodeId) {
            let cur = hoverNodeId;
            let guard = 0;
            while (cur && guard++ < topologyNodes.length + 1) {
                s.add(cur);
                const parentEdge = topologyEdges.find(e => e.to === cur);
                if (!parentEdge) break;
                cur = parentEdge.from;
            }
        }
        return s;
    }, [hoverNodeId, topologyEdges, topologyNodes.length]);

    React.useEffect(() => {
        localStorage.setItem(`topology_scale_${instanceId}`, canvasScale);
    }, [canvasScale, instanceId]);

    const handleZoomIn = () => setCanvasScale(s => Math.min(2, s + 0.1));
    const handleZoomOut = () => setCanvasScale(s => Math.max(0.3, s - 0.1));
    const handleZoomReset = () => setCanvasScale(1);

    // 计算所有节点的边界框
    const getNodeBounds = () => {
        if (topologyNodes.length === 0) return { minX: 0, minY: 0, width: 600, height: 200 };
        let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
        topologyNodes.forEach(n => {
            minX = Math.min(minX, n.x);
            minY = Math.min(minY, n.y);
            maxX = Math.max(maxX, n.x + NODE_WIDTH);
            maxY = Math.max(maxY, n.y + NODE_HEIGHT);
        });
        const padding = 60;
        return {
            minX: minX - padding,
            minY: minY - padding,
            width: maxX - minX + padding * 2,
            height: maxY - minY + padding * 2,
        };
    };
    const nodeBounds = getNodeBounds();

    const handleCanvasMouseDown = (e) => {
        // 只在点击空白区域时触发拖拽
        if (e.target !== canvasRef.current && e.target.tagName !== 'svg') return;
        if (e.button !== 0) return;
        
        setSelectedNode(null);
        setIsCanvasDragging(true);
        canvasDragStartRef.current = {
            x: e.clientX,
            y: e.clientY,
            offsetX: canvasOffset.x,
            offsetY: canvasOffset.y,
        };

        const handleMouseMove = (e) => {
            if (!canvasDragStartRef.current) return;
            const dx = e.clientX - canvasDragStartRef.current.x;
            const dy = e.clientY - canvasDragStartRef.current.y;
            setCanvasOffset({
                x: canvasDragStartRef.current.offsetX + dx,
                y: canvasDragStartRef.current.offsetY + dy,
            });
        };

        const handleMouseUp = () => {
            setIsCanvasDragging(false);
            canvasDragStartRef.current = null;
            document.removeEventListener('mousemove', handleMouseMove);
            document.removeEventListener('mouseup', handleMouseUp);
        };

        document.addEventListener('mousemove', handleMouseMove);
        document.addEventListener('mouseup', handleMouseUp);
    };

    const handleCanvasWheel = (e) => {
        e.preventDefault();
        const delta = e.deltaY > 0 ? -0.05 : 0.05;
        setCanvasScale(s => Math.min(2, Math.max(0.3, s + delta)));
    };

    const loadInstanceData = useCallback(async () => {
        if (!instanceId) {
            setError('缺少实例 ID 参数');
            setLoading(false);
            return;
        }

        try {
            setLoading(true);
            const result = await api.getModelInstance(instanceId);
            setInstanceData(result);

            if (result.model_definition_id) {
                const model = await api.getModel(result.model_definition_id);
                setModelData(model);

                // 只有在没有加载已保存拓扑时才创建初始节点
                if (!topologyLoadedRef.current) {
                    setTopologyNodes([buildInitialNode(model, result)]);
                }
            }
        } catch (err) {
            console.error('加载数据失败:', err);
            setError(err.message || '加载数据失败');
        } finally {
            setLoading(false);
        }
    }, [instanceId]);

    const loadTopologies = useCallback(async () => {
        try {
            const items = await api.listTopologies(instanceId);
            setTopologies(items);
        } catch (err) {
            console.error('加载拓扑列表失败:', err);
        }
    }, [instanceId]);

    useEffect(() => {
        loadInstanceData();
        loadTopologies();
    }, [loadInstanceData, loadTopologies]);

    // 新建拓扑相关函数
    const handleOpenNewTopologyModal = () => {
        // 清空当前拓扑，创建新拓扑
        setTopologyNodes([]);
        setTopologyEdges([]);
        setSelectedTopologyId(null);
        setCanvasOffset({x: 0, y: 0});
        setCanvasScale(1);
        setShowNewTopologyModal(true);
    };

    const handleSelectNewInstance = async (instanceId) => {
        setShowNewTopologyModal(false);
        
        // 获取实例数据和模型定义
        try {
            setLoading(true);
            const instData = await api.getModelInstance(instanceId);
            setInstanceData(instData);
            
            if (instData.model_definition_id) {
                const model = await api.getModel(instData.model_definition_id);
                setModelData(model);
                
                setTopologyNodes([buildInitialNode(model, instData)]);
                setTopologyEdges([]);
                setSelectedTopologyId(null);
                setCanvasOffset({x: 0, y: 0});
                setCanvasScale(1);
            }
        } catch (err) {
            console.error('加载数据失败:', err);
            setError(err.message || '加载数据失败');
        } finally {
            setLoading(false);
        }
    };

    const handleCloseNewTopologyModal = () => {
        setShowNewTopologyModal(false);
    };

    const handleNodeSelect = (node) => {
        setSelectedNode(node);
    };

    const handleNameClick = async (node) => {
        setDetailNode(node);
        try {
            const model = node.model_id
                ? await api.getModel(node.model_id)
                : null;
            setDetailModel(model);
        } catch (e) {
            console.error('加载节点模型定义失败:', e);
            setDetailModel(null);
        }
        if (node.data) {
            setDetailData(node.data);
            return;
        }
        setDetailLoading(true);
        try {
            const inst = await api.getModelInstance(node.instance_id);
            setDetailData(inst?.data || {});
            setTopologyNodes(prev => prev.map(n =>
                n.id === node.id ? {...n, data: inst?.data || {}} : n
            ));
        } catch (err) {
            console.error('加载实例详情失败:', err);
            setDetailData({_error: err.message || '加载失败'});
        } finally {
            setDetailLoading(false);
        }
    };

    const handleNodeDrag = (nodeId, newX, newY) => {
        setTopologyNodes(prev => prev.map(node => {
            if (node.id === nodeId) {
                return {...node, x: newX, y: newY};
            }
            return node;
        }));
    };

    const handleDeleteNode = (nodeId) => {
        if (!confirm('确定删除该节点吗？相关连线也将被删除。')) return;
        const newNodes = topologyNodes.filter(n => n.id !== nodeId);
        const newEdges = topologyEdges.filter(e => e.from !== nodeId && e.to !== nodeId);
        setTopologyNodes(newNodes);
        setTopologyEdges(newEdges);
        if (selectedNode?.id === nodeId) {
            setSelectedNode(null);
        }
        autoSaveTopology(newNodes, newEdges);
    };

    const handleDeleteEdge = (edgeIndex) => {
        if (!confirm('确定删除该连线吗？')) return;
        const newEdges = topologyEdges.filter((_, i) => i !== edgeIndex);
        setTopologyEdges(newEdges);
        autoSaveTopology(topologyNodes, newEdges);
    };

    const autoSaveTopology = async (nodes, edges) => {
        if (!selectedTopologyId) return;
        try {
            await api.updateTopology(selectedTopologyId, {
                nodes,
                edges,
                canvas_offset: canvasOffset,
                canvas_scale: canvasScale,
            });
        } catch (err) {
            console.error('自动保存拓扑失败:', err);
        }
    };

    // 点击聚合节点：物化下一批实例节点（每次一批），剩余目标保留聚合节点继续分页
    const handleAggregateExpand = (node) => {
        const targets = node.aggregate?.targets || [];
        if (targets.length === 0) return;

        const batch = targets.slice(0, maxDisplayNodes);
        const rest = targets.slice(maxDisplayNodes);

        // 移除旧的聚合节点及其连线
        let newNodes = topologyNodes.filter(n => n.id !== node.id);
        let newEdges = topologyEdges.filter(e => e.to !== node.id);
        const existingIds = new Set(newNodes.map(n => n.id));

        const parentEdge = topologyEdges.find(e => e.to === node.id);
        const parentId = parentEdge ? parentEdge.from : null;
        const relation = node.aggregate.relation || {};

        // 物化本批实例节点
        batch.forEach((target, idx) => {
            let uniqueId = `${target.instance_id}_m${idx}`;
            while (existingIds.has(uniqueId)) uniqueId += 'x';
            existingIds.add(uniqueId);
            newNodes.push({
                id: uniqueId,
                instance_id: target.instance_id,
                model_name: node.model_name,
                model_id: node.model_id,
                label: target.label,
                data: null,
                x: 0,
                y: 0,
                width: NODE_WIDTH,
                height: NODE_HEIGHT,
                hasMore: true,
            });
            if (parentId) newEdges.push({from: parentId, to: uniqueId, relation});
        });

        // 还有剩余：保留聚合节点用于下次分页展示
        if (rest.length > 0) {
            let aggId = node.id;
            while (existingIds.has(aggId)) aggId += 'x';
            existingIds.add(aggId);
            newNodes.push({
                ...node,
                id: aggId,
                label: `${node.model_name} × ${rest.length}`,
                aggregate: {...node.aggregate, targets: rest},
            });
            if (parentId) newEdges.push({from: parentId, to: aggId, relation});
        }

        const laidNodes = computeTreeLayout(newNodes, newEdges);
        setTopologyNodes(laidNodes);
        setTopologyEdges(newEdges);
        if (selectedNode?.id === node.id) setSelectedNode(null);
    };

    const handleNodeExpand = async (node) => {
        if (node.isAggregate) {
            handleAggregateExpand(node);
            return;
        }
        try {
            // 使用 instance_id 而不是 node.id（node.id 可能包含后缀）
            const instanceId = node.instance_id || node.id;
            const edges = await api.getLinkImpact(instanceId);
            const allRelations = [];

            if (edges.edges) {
                edges.edges.forEach(edge => {
                    if (edge.target_instances?.length > 0) {
                        allRelations.push({
                            ...edge,
                            source_node: node,
                        });
                    }
                });
            }

            if (edges.inverseEdges) {
                edges.inverseEdges.forEach(edge => {
                    allRelations.push({
                        field_name: edge.field_name,
                        field_label: edge.field_label,
                        relation_type: edge.relation_type,
                        target_model_name: edge.source_model_name,
                        target_model_id: edge.source_model_id,
                        target_instances: [{instance_id: edge.source_instance_id, label: edge.source_instance_label}],
                        source_node: node,
                        isInverse: true,
                    });
                });
            }

            if (allRelations.length === 0) {
                alert('该数据没有关联关系');
                return;
            }

            // 过滤掉目标实例已在拓扑中渲染的关系，已渲染的关联不再重复展示
            const existingInstanceIds = new Set(topologyNodes.map(n => n.instance_id));
            const filteredRelations = [];
            allRelations.forEach(rel => {
                const remainingTargets = (rel.target_instances || []).filter(t => !existingInstanceIds.has(t.instance_id));
                if (remainingTargets.length > 0) {
                    filteredRelations.push({
                        ...rel,
                        target_instances: remainingTargets,
                    });
                }
            });

            if (filteredRelations.length === 0) {
                alert('该节点的关联关系已全部展示');
                return;
            }

            setCurrentRelations(filteredRelations);
            setShowRelationSelector(true);
        } catch (err) {
            console.error('获取关联关系失败:', err);
            alert('获取关联关系失败: ' + (err.message || err));
        }
    };

    const handleRelationSelect = async (relation) => {
        setShowRelationSelector(false);

        const sourceNode = relation.source_node;
        const newNodes = [];
        const newEdges = [];

        // 获取目标模型定义以找到显示字段
        let targetDisplayField = null;
        try {
            const targetModel = await api.getModel(relation.target_model_id);
            targetDisplayField = getDisplayField(targetModel);
        } catch (e) {
            console.error('获取目标模型定义失败:', e);
        }

        // 批量获取实例数据以获取显示字段值
        const fetchLabels = async () => {
            const labelMap = {};
            for (const target of relation.target_instances) {
                try {
                    const instance = await api.getModelInstance(target.instance_id);
                    if (targetDisplayField && instance.data?.[targetDisplayField.name]) {
                        labelMap[target.instance_id] = instance.data[targetDisplayField.name];
                    }
                } catch (e) {
                    // 忽略单个实例获取失败
                }
            }
            return labelMap;
        };

        const labelMap = await fetchLabels();

        const existingIds = new Set(topologyNodes.map(n => n.id));
        const existingInstanceIds = new Set(topologyNodes.map(n => n.instance_id));

        // 过滤出尚未渲染的目标实例
        const remainingTargets = [];
        relation.target_instances.forEach(target => {
            if (existingInstanceIds.has(target.instance_id)) return;
            remainingTargets.push({
                ...target,
                label: labelMap[target.instance_id] || target.label || target.instance_id,
            });
        });

        if (remainingTargets.length === 0) return;

        const edgeRelation = {
            field_name: relation.field_name,
            field_label: relation.field_label,
            relation_type: relation.relation_type,
        };

        const nowTime = Date.now();

        // 超过阈值的关系默认折叠为一个聚合节点
        if (remainingTargets.length > AGGREGATE_THRESHOLD) {
            let aggId = `agg_${sourceNode.id}_${nowTime}`;
            while (existingIds.has(aggId)) aggId += 'x';
            existingIds.add(aggId);
            newNodes.push({
                id: aggId,
                instance_id: null,
                model_name: relation.target_model_name,
                model_id: relation.target_model_id,
                label: `${relation.target_model_name} × ${remainingTargets.length}`,
                data: null,
                x: 0,
                y: 0,
                width: NODE_WIDTH,
                height: NODE_HEIGHT,
                hasMore: true,
                isAggregate: true,
                aggregate: {
                    relation: edgeRelation,
                    targets: remainingTargets,
                },
            });
            newEdges.push({from: sourceNode.id, to: aggId, relation: edgeRelation});
        } else {
            remainingTargets.forEach((target, idx) => {
                // 确保节点 ID 唯一，避免与已有节点冲突
                let suffix = idx;
                let uniqueId = `${target.instance_id}_${suffix}`;
                while (existingIds.has(uniqueId)) {
                    suffix++;
                    uniqueId = `${target.instance_id}_${suffix}`;
                }
                existingIds.add(uniqueId);
                newNodes.push({
                    id: uniqueId,
                    instance_id: target.instance_id,
                    model_name: relation.target_model_name,
                    model_id: relation.target_model_id,
                    label: target.label,
                    x: 0,
                    y: 0,
                    width: NODE_WIDTH,
                    height: NODE_HEIGHT,
                    hasMore: true,
                });
                newEdges.push({from: sourceNode.id, to: uniqueId, relation: edgeRelation});
            });
        }

        const updatedNodes = computeTreeLayout([...topologyNodes, ...newNodes], [...topologyEdges, ...newEdges]);
        setTopologyNodes(updatedNodes);
        setTopologyEdges([...topologyEdges, ...newEdges]);
    };

    // 子树带状布局：为每个子树分配独立的垂直区间，保证不同分支的节点永不重叠
    const computeTreeLayout = (nodes, edges) => {
        if (nodes.length === 0) return [];

        const nodesMap = new Map(nodes.map(n => [n.id, {...n}]));
        const childrenMap = new Map();
        const parentMap = new Map();
        edges.forEach(e => {
            if (!childrenMap.has(e.from)) childrenMap.set(e.from, []);
            childrenMap.get(e.from).push(e.to);
            parentMap.set(e.to, e.from);
        });

        let rootId = nodes[0].id;
        nodes.forEach(n => {
            if (!parentMap.has(n.id)) rootId = n.id;
        });

        const HORIZONTAL = 300;
        const VERTICAL = 40;
        const measured = new Map();
        const measuring = new Set();

        const measure = (id) => {
            if (measured.has(id)) return measured.get(id);
            if (measuring.has(id)) return NODE_HEIGHT;
            measuring.add(id);
            const children = childrenMap.get(id) || [];
            let h = NODE_HEIGHT;
            if (children.length > 0) {
                let total = 0;
                children.forEach(c => { total += measure(c); });
                h = Math.max(NODE_HEIGHT, total + (children.length - 1) * VERTICAL);
            }
            measuring.delete(id);
            measured.set(id, h);
            return h;
        };

        const positioned = [];
        const placedIds = new Set();

        const place = (id, x, top) => {
            const node = nodesMap.get(id);
            if (!node || placedIds.has(id)) return;
            const H = measured.get(id) || NODE_HEIGHT;
            const children = childrenMap.get(id) || [];
            node.x = x;
            node.width = NODE_WIDTH;
            node.height = NODE_HEIGHT;
            node.y = top + (H - NODE_HEIGHT) / 2;
            placedIds.add(id);
            positioned.push(node);
            let cursor = top;
            for (const cid of children) {
                const cH = measured.get(cid) || NODE_HEIGHT;
                place(cid, x + HORIZONTAL, cursor);
                cursor += cH + VERTICAL;
            }
        };

        const top0 = 40;
        // 以根节点为锚点垂直居中整棵子树，避免拓扑跑到编辑区顶部
        const rootH = measure(rootId);
        const rootBandTop = ROOT_Y - (rootH - NODE_HEIGHT) / 2;
        place(rootId, 50, rootBandTop);

        // 处理未连线的孤立节点，放在右侧空白区域
        nodes.forEach(n => {
            if (placedIds.has(n.id)) return;
            const node = nodesMap.get(n.id);
            node.x = 50 + HORIZONTAL;
            node.width = NODE_WIDTH;
            node.height = NODE_HEIGHT;
            node.y = top0 + positioned.length * (NODE_HEIGHT + VERTICAL);
            placedIds.add(n.id);
            positioned.push(node);
        });

        return positioned;
    };

    const handleSaveTopology = async () => {
        if (topologyNodes.length > 1) {
            const connectedIds = new Set();
            const queue = [topologyNodes[0].id];
            connectedIds.add(topologyNodes[0].id);
            while (queue.length > 0) {
                const id = queue.shift();
                topologyEdges.forEach(e => {
                    if (e.from === id && !connectedIds.has(e.to)) {
                        connectedIds.add(e.to);
                        queue.push(e.to);
                    }
                    if (e.to === id && !connectedIds.has(e.from)) {
                        connectedIds.add(e.from);
                        queue.push(e.from);
                    }
                });
            }
            const disconnected = topologyNodes.filter(n => !connectedIds.has(n.id));
            if (disconnected.length > 0) {
                alert(`保存失败：存在 ${disconnected.length} 个未连线的卡片（${disconnected.map(n => n.label || n.instance_id).join('、')}），请先删除或连接后再保存。`);
                return;
            }
        }

        const name = prompt('请输入拓扑名称:', `拓扑 ${topologies.length + 1}`);
        if (!name) return;

        try {
            console.log('[拓扑] 保存, 节点数:', topologyNodes.length, '位置:', topologyNodes.map(n => ({id: n.id, x: n.x, y: n.y})));
            const result = await api.createTopology({
                instance_id: instanceId,
                name,
                nodes: topologyNodes,
                edges: topologyEdges,
                canvas_offset: canvasOffset,
                canvas_scale: canvasScale,
            });
            console.log('[拓扑] 保存成功, 返回:', result);
            setTopologies(prev => [result, ...prev]);
        } catch (err) {
            alert('保存失败: ' + (err.message || err));
        }
    };

    const handleLoadTopology = (topology) => {
        setSelectedTopologyId(topology.id);
        setTopologyNodes(topology.nodes);
        setTopologyEdges(topology.edges);
        if (topology.canvas_offset) {
            setCanvasOffset(topology.canvas_offset);
        }
        if (topology.canvas_scale) {
            setCanvasScale(topology.canvas_scale);
        }
    };

    const handleDeleteTopology = async (topologyId) => {
        if (!confirm('确定删除该拓扑吗？')) return;
        try {
            await api.deleteTopology(topologyId);
            setTopologies(prev => prev.filter(t => t.id !== topologyId));
            if (selectedTopologyId === topologyId) {
                setSelectedTopologyId(null);
                setTopologyNodes([]);
                setTopologyEdges([]);
            }
        } catch (err) {
            alert('删除失败: ' + (err.message || err));
        }
    };

    // 清空画布并回到初始实例节点
    const handleClearTopology = () => {
        if (!instanceData || !modelData) return;
        setTopologyNodes([buildInitialNode(modelData, instanceData)]);
        setTopologyEdges([]);
        setSelectedTopologyId(null);
        setCanvasOffset({x: 0, y: 0});
        setCanvasScale(1);
    };

    const handleLogout = async () => {
        await logout();
        navigate('/login', {replace: true});
    };

    if (loading) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="关系拓扑"
                    subtitle="模型数据关系图"
                    brandIcon="bi bi-diagram-3"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content">
                    <div style={{padding: 40, textAlign: 'center', color: 'var(--text-3)'}}>
                        <i className="bi bi-arrow-repeat" style={{fontSize: 24, animation: 'spin 1s linear infinite', display: 'inline-block'}}/>
                        <div style={{marginTop: 12}}>加载中...</div>
                    </div>
                </div>
            </div>
        );
    }

    if (error) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar
                    title="关系拓扑"
                    subtitle="模型数据拓扑图"
                    brandIcon="bi bi-diagram-3"
                    theme={theme}
                    onToggleTheme={toggleTheme}
                    username={user?.username}
                    onLogout={handleLogout}
                />
                <div className="app-content">
                    <div style={{padding: 40, textAlign: 'center', color: '#ef4444'}}>
                        <i className="bi bi-exclamation-triangle" style={{fontSize: 24}}/>
                        <div style={{marginTop: 12}}>{error}</div>
                        <button className="btn" style={{marginTop: 16}} onClick={() => navigate(-1)}>返回</button>
                    </div>
                </div>
            </div>
        );
    }

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="关系拓扑"
                subtitle="模型数据关系图"
                brandIcon="bi bi-diagram-3"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />
            <div className="app-content" style={{display: 'flex', flexDirection: 'column', overflow: 'hidden', padding: '46px 0 0 0'}}>
                {/* 顶部工具栏 */}
                <div style={{
                    padding: '12px 20px',
                    borderTop: '1px solid var(--border-2)',
                    borderBottom: '1px solid var(--border-2)',
                    borderLeft: '1px solid var(--border-2)',
                    borderRight: '1px solid var(--border-2)',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    background: 'var(--surface)',
                }}>
                    <div style={{display: 'flex', alignItems: 'center', gap: 12}}>
                        <button className="btn btn-sm" onClick={() => navigate(-1)}>
                            返回
                        </button>
                        <span style={{fontSize: 14, fontWeight: 600}}>
                            {(() => {
                                const displayField = getDisplayField(modelData);
                                return (displayField && instanceData?.data?.[displayField.name]) || instanceData?.data?.name || instanceData?.data?.uniqueId || instanceId;
                            })()}
                        </span>
                        <span style={{fontSize: 12, color: 'var(--text-3)'}}>
                            {modelData?.name}
                        </span>
                    </div>
                    <div style={{display: 'flex', gap: 8}}>
                        <button className="btn btn-sm" onClick={handleSaveTopology} disabled={topologyNodes.length === 0}>
                            <i className="bi bi-save" style={{marginRight: 4}}/> 保存拓扑
                        </button>
                        <button className="btn btn-sm" onClick={handleClearTopology}>
                            <i className="bi bi-trash" style={{marginRight: 4}}/> 清空
                        </button>
                    </div>
                </div>
                {/* 内容区域：中间拓扑列表 + 右边拓扑图 */}
                <div style={{flex: 1, display: 'flex', overflow: 'hidden', position: 'relative'}}>
                    {/* 中间：拓扑列表 */}
                    <TopologyList
                        topologies={topologies}
                        selectedId={selectedTopologyId}
                        onSelect={handleLoadTopology}
                        onDelete={handleDeleteTopology}
                    />
                    {/* 缩放控制 - 拓扑列表右下角 */}
                    {topologyNodes.length > 0 && (
                        <div style={{
                            position: 'absolute',
                            left: 260,
                            bottom: 12,
                            display: 'flex',
                            alignItems: 'center',
                            gap: 4,
                            padding: '8px 12px',
                            background: 'var(--surface)',
                            border: '1px solid var(--border-2)',
                            borderRadius: 8,
                            fontSize: 12,
                            color: 'var(--text-2)',
                            boxShadow: '0 2px 8px rgba(0,0,0,0.1)',
                            zIndex: 10
                        }}>
                            <button className="btn btn-sm" onClick={handleZoomOut} style={{padding: '4px 8px', fontSize: 14, lineHeight: 1}}>-</button>
                            <span style={{minWidth: 40, textAlign: 'center', fontSize: 11}}>{Math.round(canvasScale * 100)}%</span>
                            <button className="btn btn-sm" onClick={handleZoomIn} style={{padding: '4px 8px', fontSize: 14, lineHeight: 1}}>+</button>
                            <button className="btn btn-sm" onClick={handleZoomReset} style={{padding: '4px 6px', fontSize: 10}}>重置</button>
                        </div>
                    )}
                    {/* 右边：拓扑图 */}
                    <div 
                        style={{
                            flex: 1, 
                            minWidth: 0, 
                            overflow: 'hidden', 
                            background: 'var(--surface)',
                            cursor: isCanvasDragging ? 'grabbing' : 'grab',
                        }} 
                        ref={canvasRef}
                        onMouseDown={handleCanvasMouseDown}
                        onWheel={handleCanvasWheel}
                    >
                        <div style={{
                            position: 'relative', 
                            padding: 40,
                            transform: `translate(${canvasOffset.x}px, ${canvasOffset.y}px) scale(${canvasScale})`,
                            transformOrigin: '0 0',
                            minHeight: Math.max(200, ...topologyNodes.map(n => n.y + NODE_HEIGHT + 100)),
                            minWidth: Math.max(600, ...topologyNodes.map(n => n.x + NODE_WIDTH + 100))
                        }}>
                                <svg 
                                    style={{position: 'absolute', top: 0, left: 0, overflow: 'visible'}}
                                    width="100%"
                                    height="100%"
                                >
                                    <defs>
                                        <marker id="arrowhead" markerWidth="7" markerHeight="5" refX="6" refY="2.5" orient="auto">
                                            <polygon points="0 0, 7 2.5, 0 5" fill="rgba(59,130,246,0.6)"/>
                                        </marker>
                                        <marker id="arrowhead-dark" markerWidth="7" markerHeight="5" refX="6" refY="2.5" orient="auto">
                                            <polygon points="0 0, 7 2.5, 0 5" fill="rgba(96,165,250,0.75)"/>
                                        </marker>
                                        <marker id="arrowhead-highlight" markerWidth="7" markerHeight="5" refX="6" refY="2.5" orient="auto">
                                            <polygon points="0 0, 7 2.5, 0 5" fill="#f59e0b"/>
                                        </marker>
                                    </defs>
                                    {(() => {
                                        // 计算每个节点的层级和是否应该显示
                                        const nodeLevels = new Map();
                                        const visibleNodes = new Set();
                                        
                                        // 找到根节点
                                        let rootId = topologyNodes[0]?.id;
                                        topologyNodes.forEach(n => {
                                            const hasParent = topologyEdges.some(e => e.to === n.id);
                                            if (!hasParent) rootId = n.id;
                                        });
                                        
                                        // BFS 计算层级，按距离父节点中心最近选择可见子节点
                                        const queue = [{id: rootId, level: 0}];
                                        const visited = new Set([rootId]);
                                        
                                        while (queue.length > 0) {
                                            const {id, level} = queue.shift();
                                            nodeLevels.set(id, level);
                                            visibleNodes.add(id);
                                            
                                            const children = topologyEdges
                                                .filter(e => e.from === id)
                                                .map(e => e.to);
                                            
                                            const parentNode = topologyNodes.find(n => n.id === id);
                                            const parentCenterY = parentNode ? parentNode.y + NODE_HEIGHT / 2 : 0;
                                            
                                            const unvisitedChildren = children.filter(childId => !visited.has(childId));
                                            unvisitedChildren.forEach(childId => visited.add(childId));
                                            
                                            // 按与父节点中心距离排序，取最近的 maxDisplayNodes 个
                                            const sortedChildren = [...unvisitedChildren].sort((a, b) => {
                                                const nodeA = topologyNodes.find(n => n.id === a);
                                                const nodeB = topologyNodes.find(n => n.id === b);
                                                const distA = nodeA ? Math.abs((nodeA.y + NODE_HEIGHT / 2) - parentCenterY) : 0;
                                                const distB = nodeB ? Math.abs((nodeB.y + NODE_HEIGHT / 2) - parentCenterY) : 0;
                                                return distA - distB;
                                            });
                                            
                                            const visibleChildren = sortedChildren;
                                            // 聚合节点始终显示，避免被节点数限制隐藏
                                            sortedChildren.forEach(cid => {
                                                if (topologyNodes.find(n => n.id === cid)?.isAggregate && !visibleChildren.includes(cid)) {
                                                    visibleChildren.push(cid);
                                                }
                                            });
                                            
                                            visibleChildren.forEach(childId => {
                                                queue.push({id: childId, level: level + 1});
                                            });
                                        }
                                        
                                        topologyNodes.forEach(n => {
                                            if (!visited.has(n.id)) {
                                                visibleNodes.add(n.id);
                                                nodeLevels.set(n.id, 0);
                                            }
                                        });
                                        
                                        const omittedIndicators = [];

                                        // 渲染连线
                                        const edges = topologyEdges.map((edge, idx) => {
                                            const fromNode = topologyNodes.find(n => n.id === edge.from);
                                            const toNode = topologyNodes.find(n => n.id === edge.to);
                                            if (!fromNode || !toNode) return null;
                                            
                                            const isFromVisible = visibleNodes.has(edge.from);
                                            const isToVisible = visibleNodes.has(edge.to);
                                            
                                            // 如果源节点不可见，不渲染连线
                                            if (!isFromVisible) return null;
                                            
                                            // 如果目标节点不可见，跳过（省略号已在omittedIndicators中渲染）
                                            if (!isToVisible) return null;
                                            
                                            // 悬停时高亮链路中的边，其余淡化；无悬停时按选中节点淡化
                                            const hoverActive = !!hoverNodeId;
                                            const edgeHighlighted = hoverActive && hoverPathIds.has(edge.from) && hoverPathIds.has(edge.to);
                                            const edgeDimmed = hoverActive
                                                ? !edgeHighlighted
                                                : (!!selectedNode && !(edge.from === selectedNode.id || edge.to === selectedNode.id));
                                            return <TopologyEdge key={idx} from={fromNode} to={toNode} relation={edge.relation} theme={theme} onDelete={() => handleDeleteEdge(idx)} dimmed={edgeDimmed} highlight={edgeHighlighted}/>;
                                        });
                                        
                                        return [...omittedIndicators, ...edges];
                                    })()}
                                </svg>
                                {topologyNodes.length === 0 ? (
                                    <div style={{textAlign: 'center', padding: 60, color: 'var(--text-3)'}}>
                                        <i className="bi bi-diagram-3" style={{fontSize: 48, opacity: 0.3}}/>
                                        <div style={{marginTop: 12}}>暂无可展示的节点，请重新展开</div>
                                    </div>
                                ) : (
                                    <>
                                        {(() => {
                                            // 计算每个节点是否应该显示（按距离父节点中心最近选择）
                                            const visibleNodes = new Set();
                                            
                                            // 找到根节点
                                            let rootId = topologyNodes[0]?.id;
                                            topologyNodes.forEach(n => {
                                                const hasParent = topologyEdges.some(e => e.to === n.id);
                                                if (!hasParent) rootId = n.id;
                                            });
                                            
                                            // BFS 计算层级，按距离父节点中心最近选择可见子节点
                                            const queue = [{id: rootId, level: 0}];
                                            const visited = new Set([rootId]);
                                            
                                            while (queue.length > 0) {
                                                const {id, level} = queue.shift();
                                                visibleNodes.add(id);
                                                
                                                const children = topologyEdges
                                                    .filter(e => e.from === id)
                                                    .map(e => e.to);
                                                
                                                const parentNode = topologyNodes.find(n => n.id === id);
                                                const parentCenterY = parentNode ? parentNode.y + NODE_HEIGHT / 2 : 0;
                                                
                                                const unvisitedChildren = children.filter(childId => !visited.has(childId));
                                                unvisitedChildren.forEach(childId => visited.add(childId));
                                                
                                                const sortedChildren = [...unvisitedChildren].sort((a, b) => {
                                                    const nodeA = topologyNodes.find(n => n.id === a);
                                                    const nodeB = topologyNodes.find(n => n.id === b);
                                                    const distA = nodeA ? Math.abs((nodeA.y + NODE_HEIGHT / 2) - parentCenterY) : 0;
                                                    const distB = nodeB ? Math.abs((nodeB.y + NODE_HEIGHT / 2) - parentCenterY) : 0;
                                                    return distA - distB;
                                                });
                                                
                                                const visibleChildren = sortedChildren;
                                            // 聚合节点始终显示，避免被节点数限制隐藏
                                            sortedChildren.forEach(cid => {
                                                if (topologyNodes.find(n => n.id === cid)?.isAggregate && !visibleChildren.includes(cid)) {
                                                    visibleChildren.push(cid);
                                                }
                                            });
                                                visibleChildren.forEach(childId => {
                                                    queue.push({id: childId, level: level + 1});
                                                });
                                            }
                                            
                                            topologyNodes.forEach(n => {
                                                if (!visited.has(n.id)) {
                                                    visibleNodes.add(n.id);
                                                }
                                            });
                                            
                                            return topologyNodes.filter(n => visibleNodes.has(n.id)).map(node => (
                                                <div
                                                    key={node.id}
                                                    style={{
                                                        position: 'absolute',
                                                        left: node.x,
                                                        top: node.y,
                                                    }}
                                                >
                                                    <TopologyNode
                                                        node={node}
                                                        isSelected={selectedNode?.id === node.id}
                                                        dimmed={hoverNodeId
                                                            ? !hoverPathIds.has(node.id)
                                                            : (!!selectedNode && !focusSet.has(node.id))}
                                                        highlighted={hoverNodeId && hoverPathIds.has(node.id)}
                                                        onHover={setHoverNodeId}
                                                        onSelect={handleNodeSelect}
                                                        onExpand={handleNodeExpand}
                                                        onDrag={handleNodeDrag}
                                                        onDelete={handleDeleteNode}
                                                        onNameClick={handleNameClick}
                                                    />
                                                </div>
                                            ));
                                        })()}
                                    </>
                                )}
                            </div>
                    </div>
                </div>

            {showRelationSelector && (
                <RelationSelector
                    relations={currentRelations}
                    onSelect={handleRelationSelect}
                    onClose={() => setShowRelationSelector(false)}
                />
            )}

            {showNewTopologyModal && (
                <NewTopologySelector
                    instanceId={instanceId}
                    instanceData={instanceData}
                    modelData={modelData}
                    onConfirm={handleSelectNewInstance}
                    onClose={handleCloseNewTopologyModal}
                />
            )}

            {/* 固定在右下角的节点数量控制 */}
            {topologyNodes.length > 0 && (
                <div style={{
                    position: 'fixed',
                    right: 20,
                    bottom: 10,
                    display: 'flex',
                    alignItems: 'center',
                    gap: 8,
                    padding: '8px 12px',
                    background: 'var(--surface)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 8,
                    fontSize: 12,
                    color: 'var(--text-2)',
                    boxShadow: '0 2px 8px rgba(0,0,0,0.1)',
                    zIndex: 1000
                }}>
                    <span>显示</span>
                    <input
                        type="number"
                        value={maxDisplayNodes}
                        onChange={(e) => {
                            const raw = e.target.value;
                            if (raw === '' || raw === '-') return;
                            const val = parseInt(raw);
                            if (!isNaN(val) && val > 0) setMaxDisplayNodes(val);
                        }}
                        min={1}
                        style={{
                            width: 50,
                            padding: '4px 8px',
                            border: '1px solid var(--border-2)',
                            borderRadius: 4,
                            fontSize: 12,
                            textAlign: 'center',
                            background: 'var(--surface-2)',
                            color: 'var(--text)',
                            outline: 'none'
                        }}
                    />
                    <span>个节点</span>
                    <span style={{color: 'var(--text-3)', fontSize: 11}}>
                        (共 {topologyNodes.length} 个)
                    </span>
                </div>
            )}

            {/* 高亮过滤提示 */}
            {selectedNode && (
                <div style={{
                    position: 'fixed',
                    left: 20,
                    bottom: 10,
                    display: 'flex',
                    alignItems: 'center',
                    gap: 8,
                    padding: '8px 12px',
                    background: 'var(--surface)',
                    border: '1px solid rgba(99,102,241,0.4)',
                    borderRadius: 8,
                    fontSize: 12,
                    color: 'var(--text-2)',
                    boxShadow: '0 2px 8px rgba(0,0,0,0.1)',
                    zIndex: 1000
                }}>
                    <i className="bi bi-brightness-high" style={{color: 'var(--accent)'}}/>
                    <span>
                        已高亮「{selectedNode.isAggregate ? selectedNode.label : (selectedNode.label || selectedNode.instance_id)}」的直接关联节点，点击空白处取消
                    </span>
                </div>
            )}

            {detailNode && (
                <div style={{
                    position: 'fixed', inset: 0, zIndex: 10000,
                    background: 'rgba(0,0,0,0.4)',
                    display: 'flex', alignItems: 'center', justifyContent: 'center',
                }} onClick={() => { setDetailNode(null); setDetailData(null); setDetailModel(null); }}>
                    <div style={{
                        width: 600, maxWidth: '90vw', maxHeight: '80vh',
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
                            <div>
                                <strong><i className="bi bi-file-earmark-text" style={{marginRight: 6}}/>{detailNode.label || detailNode.instance_id}</strong>
                                <div style={{fontSize: 11, color: 'var(--text-3)', marginTop: 2}}>
                                    {detailNode.model_name} · ID: {detailNode.instance_id}
                                </div>
                            </div>
                            <button className="btn" onClick={() => { setDetailNode(null); setDetailData(null); setDetailModel(null); }}
                                    style={{padding: '2px 10px', fontSize: 13}}>
                                <i className="bi bi-x-lg"/>
                            </button>
                        </div>
                        <div style={{flex: 1, overflow: 'auto', padding: 16}}>
                            {detailLoading ? (
                                <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                    <i className="bi bi-arrow-repeat" style={{fontSize: 20, animation: 'spin 1s linear infinite', display: 'inline-block'}}/>
                                    <div style={{marginTop: 8}}>加载中...</div>
                                </div>
                            ) : detailData?._error ? (
                                <div style={{textAlign: 'center', padding: 40, color: '#ef4444'}}>
                                    {detailData._error}
                                </div>
                            ) : (
                                <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 13, tableLayout: 'fixed'}}>
                                    <tbody>
                                    {Object.entries(detailData || {}).map(([k, v]) => {
                                        const fieldDef = detailModel?.fields?.find(f => f.name === k);
                                        const fieldType = fieldDef?.type;
                                        const fieldLabel = fieldDef?.label || k;
                                        const isPassword = fieldType === 'password';
                                        const displayValue = v === null || v === undefined ? '—'
                                            : isPassword ? '••••••••'
                                            : typeof v === 'object' ? JSON.stringify(v, null, 2)
                                            : String(v);
                                        return (
                                            <tr key={k} style={{borderBottom: '1px solid var(--border-2)'}}>
                                                <td style={{
                                                    padding: '8px 12px', fontWeight: 600,
                                                    color: 'var(--text-2)', whiteSpace: 'nowrap',
                                                    width: '35%', verticalAlign: 'top',
                                                    overflow: 'hidden', textOverflow: 'ellipsis',
                                                }} title={k === fieldLabel ? k : `${fieldLabel}（${k}）`}>
                                                    <div style={{overflow: 'hidden', textOverflow: 'ellipsis'}}>{fieldLabel}</div>
                                                    {k !== fieldLabel && (
                                                        <div style={{
                                                            fontSize: 11, fontWeight: 400,
                                                            fontFamily: "'DM Mono', monospace",
                                                            color: 'var(--text-3)', marginTop: 2,
                                                            overflow: 'hidden', textOverflow: 'ellipsis',
                                                        }}>{k}</div>
                                                    )}
                                                </td>
                                                <td style={{
                                                    padding: '8px 12px', color: isPassword ? 'var(--text-3)' : 'var(--text)', wordBreak: 'break-word',
                                                    fontStyle: isPassword ? 'italic' : 'normal',
                                                }}>
                                                    {displayValue}
                                                </td>
                                            </tr>
                                        );
                                    })}
                                    {Object.keys(detailData || {}).length === 0 && (
                                        <tr>
                                            <td colSpan={2} style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                                                暂无字段数据
                                            </td>
                                        </tr>
                                    )}
                                    </tbody>
                                </table>
                            )}
                        </div>
                    </div>
                </div>
            )}
        </div>
        </div>
    );
}
