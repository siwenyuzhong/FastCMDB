import dagre from '@dagrejs/dagre';

export function layoutGraph(nodes, edges) {
    if (!nodes || nodes.length === 0) return {nodes: [], edges: []};

    const g = new dagre.graphlib.Graph();
    // rankdir: 'TB' 从上到下排列
    // nodesep: 同层节点间距 90
    // ranksep: 上下层间距 140
    // edgesep: 连线之间间距 60
    g.setGraph({
        rankdir: 'TB',
        nodesep: 90,
        ranksep: 140,
        edgesep: 60,
        marginx: 40,
        marginy: 40,
    });
    g.setDefaultEdgeLabel(() => ({}));

    // 估算卡片尺寸 (宽 180, 高 50)
    nodes.forEach(node => {
        g.setNode(node.id, {
            label: node.label,
            width: 180,
            height: 52,
        });
    });

    edges.forEach(edge => {
        if (g.hasNode(edge.source) && g.hasNode(edge.target)) {
            g.setEdge(edge.source, edge.target, {
                label: edge.label,
            });
        }
    });

    // 执行 Dagre 经典层次布局 (精确分层、规避连线相交)
    dagre.layout(g);

    const layoutNodes = [];
    g.nodes().forEach(nodeId => {
        const node = g.node(nodeId);
        if (node) {
            // Dagre 原点在左上，Three.js Y轴向上，所以 Y 取负号
            layoutNodes.push({
                id: nodeId,
                label: node.label || nodeId,
                x: node.x,
                y: -node.y,
                width: node.width,
                height: node.height,
            });
        }
    });

    const layoutEdges = [];
    g.edges().forEach(e => {
        const edge = g.edge(e);
        if (edge && edge.points) {
            // 提取 Dagre 计算出的正交/折线拐点路径
            const points = edge.points.map(p => ({
                x: p.x,
                y: -p.y,
            }));
            layoutEdges.push({
                source: e.v,
                target: e.w,
                label: edge.label,
                points,
            });
        }
    });

    return {
        nodes: layoutNodes,
        edges: layoutEdges,
    };
}
