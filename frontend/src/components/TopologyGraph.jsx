import React, {useRef, useEffect, useState, useCallback, useMemo} from 'react';
import * as THREE from 'three';
import {useTheme} from '../ThemeContext';
import {parseMermaidGraph} from '../utils/parseMermaidGraph';
import {layoutGraph} from '../utils/layoutGraph';

function getCssVar(name, fallback) {
    if (typeof window === 'undefined') return fallback;
    const val = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
    return val || fallback;
}

function makeTextCanvas(text, isDark, maxW = 200) {
    const canvas = document.createElement('canvas');
    const ctx = canvas.getContext('2d');
    const dpr = 2;
    const fontSize = 12;
    ctx.font = `600 ${fontSize * dpr}px -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif`;

    const lines = [];
    const rawLines = String(text || '').split('\n');
    for (const rawLine of rawLines) {
        const trimmed = rawLine.trim();
        if (!trimmed) continue;
        if (ctx.measureText(trimmed).width <= maxW * dpr) {
            lines.push(trimmed);
        } else {
            let line = '';
            for (const ch of trimmed) {
                const test = line + ch;
                if (ctx.measureText(test).width > maxW * dpr && line) {
                    lines.push(line);
                    line = ch;
                } else {
                    line = test;
                }
            }
            if (line) lines.push(line);
        }
    }
    if (lines.length === 0) lines.push(String(text || 'Node'));

    const lineHeight = fontSize * 1.35 * dpr;
    const textH = lines.length * lineHeight;
    let maxLineW = 0;
    lines.forEach(l => {
        const w = ctx.measureText(l).width;
        if (w > maxLineW) maxLineW = w;
    });

    const padX = 14 * dpr;
    const padY = 10 * dpr;
    canvas.width = Math.ceil(maxLineW + padX * 2);
    canvas.height = Math.ceil(textH + padY * 2);

    ctx.font = `600 ${fontSize * dpr}px -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif`;
    ctx.textBaseline = 'top';
    ctx.fillStyle = isDark ? '#f1f5f9' : '#0f172a';
    lines.forEach((line, i) => {
        ctx.fillText(line, padX, padY + i * lineHeight);
    });

    return {canvas, width: canvas.width / dpr, height: canvas.height / dpr};
}

function createRoundedRectShape(width, height, radius) {
    const shape = new THREE.Shape();
    const x = -width / 2;
    const y = -height / 2;
    const r = Math.min(radius, width / 2, height / 2);
    shape.moveTo(x + r, y);
    shape.lineTo(x + width - r, y);
    shape.quadraticCurveTo(x + width, y, x + width, y + r);
    shape.lineTo(x + width, y + height - r);
    shape.quadraticCurveTo(x + width, y + height, x + width - r, y + height);
    shape.lineTo(x + r, y + height);
    shape.quadraticCurveTo(x, y + height, x, y + height - r);
    shape.lineTo(x, y + r);
    shape.quadraticCurveTo(x, y, x + r, y);
    return shape;
}

function getGraphStorageKey(content) {
    let hash = 0;
    const str = String(content || '').trim();
    for (let i = 0; i < str.length; i++) {
        hash = (hash << 5) - hash + str.charCodeAt(i);
        hash |= 0;
    }
    return `topo_state_${Math.abs(hash).toString(36)}`;
}

export default function TopologyGraph({text, rawText}) {
    const {theme} = useTheme();
    const isDark = theme === 'dark';
    const containerRef = useRef(null);
    const mountRef = useRef(null);
    const rendererRef = useRef(null);
    const sceneRef = useRef(null);
    const cameraRef = useRef(null);
    const rafRef = useRef(null);

    const storageKey = useMemo(() => getGraphStorageKey(rawText || text), [rawText, text]);

    // 从 localStorage 读取已记忆的配置（包括：锁定状态、节点拖拽坐标、连线弧度偏移、相机缩放及视口中心）
    const savedInitialState = useMemo(() => {
        try {
            const raw = localStorage.getItem(storageKey);
            if (raw) return JSON.parse(raw);
        } catch (e) {}
        return null;
    }, [storageKey]);

    const customPositionsRef = useRef(new Map(savedInitialState?.positions ? Object.entries(savedInitialState.positions) : []));
    const customEdgeCurvaturesRef = useRef(new Map(savedInitialState?.curvatures ? Object.entries(savedInitialState.curvatures) : []));
    const isLockedRef = useRef(!!savedInitialState?.isLocked);
    const [isLocked, setIsLocked] = useState(!!savedInitialState?.isLocked);
    const [nodeCount, setNodeCount] = useState(0);
    const [empty, setEmpty] = useState(false);
    const [isFullscreen, setIsFullscreen] = useState(false);
    const [isReady, setIsReady] = useState(false);

    const saveStateToStorage = useCallback((partialState = {}) => {
        try {
            const currentObj = {
                isLocked: isLockedRef.current,
                positions: Object.fromEntries(customPositionsRef.current),
                curvatures: Object.fromEntries(customEdgeCurvaturesRef.current),
                ...partialState,
            };
            localStorage.setItem(storageKey, JSON.stringify(currentObj));
        } catch (e) {}
    }, [storageKey]);

    const fitCameraToGraph = useCallback(() => {
        const container = mountRef.current;
        const camera = cameraRef.current;
        if (!container || !camera) return;

        const W = container.clientWidth || 900;
        const H = container.clientHeight || 550;
        const halfW = W / 2;
        const halfH = H / 2;

        camera.left = -halfW;
        camera.right = halfW;
        camera.top = halfH;
        camera.bottom = -halfH;
        camera.position.set(0, 0, 10);

        if (rendererRef.current) {
            rendererRef.current.setSize(W, H);
        }

        const graph = parseMermaidGraph(rawText || text);
        if (graph && graph.nodes.length > 0) {
            const layout = layoutGraph(graph.nodes, graph.edges);
            let minX = Infinity, maxX = -Infinity, minY = Infinity, maxY = -Infinity;
            layout.nodes.forEach(n => {
                minX = Math.min(minX, n.x - 80);
                maxX = Math.max(maxX, n.x + 80);
                minY = Math.min(minY, n.y - 40);
                maxY = Math.max(maxY, n.y + 40);
            });
            const gW = maxX - minX || 100;
            const gH = maxY - minY || 100;
            const padRatio = 1.35;
            const zoomX = W / (gW * padRatio);
            const zoomY = H / (gH * padRatio);
            camera.zoom = Math.max(0.2, Math.min(zoomX, zoomY, 1.3));
        }
        camera.updateProjectionMatrix();
    }, [rawText, text]);

    const handleExportPNG = useCallback(() => {
        const renderer = rendererRef.current;
        const scene = sceneRef.current;
        const camera = cameraRef.current;
        if (!renderer || !scene || !camera) return;

        try {
            // 导出前主动触发一次渲染，确保 WebGL 绘制缓冲区处于最新有效状态
            renderer.render(scene, camera);
            const canvas = renderer.domElement;
            if (!canvas) return;

            // 创建带有背景色的导出 Canvas，避免透明背景在图片查看器中呈现为纯黑或全空
            const exportCanvas = document.createElement('canvas');
            exportCanvas.width = canvas.width;
            exportCanvas.height = canvas.height;
            const ctx = exportCanvas.getContext('2d');
            if (ctx) {
                // 填充当前主题背景色
                ctx.fillStyle = isDark ? '#1a1f2c' : '#ffffff';
                ctx.fillRect(0, 0, exportCanvas.width, exportCanvas.height);
                ctx.drawImage(canvas, 0, 0);
            }

            const dataUrl = (ctx ? exportCanvas : canvas).toDataURL('image/png');
            const a = document.createElement('a');
            a.href = dataUrl;
            a.download = `topology-${Date.now()}.png`;
            document.body.appendChild(a);
            a.click();
            document.body.removeChild(a);
        } catch (e) {
            console.error('Export PNG failed:', e);
        }
    }, [isDark]);

    const initGraph = useCallback(() => {
        const container = mountRef.current;
        if (!container) return;

        const graph = parseMermaidGraph(rawText || text);
        if (!graph || graph.nodes.length === 0) {
            setEmpty(true);
            return;
        }
        setEmpty(false);
        setNodeCount(graph.nodes.length);

        const layout = layoutGraph(graph.nodes, graph.edges);
        const {nodes: layoutNodes, edges: layoutEdges} = layout;

        const W = container.clientWidth || 900;
        const H = container.clientHeight || 550;

        const dynamicNodeBg = isDark ? '#334155' : '#ffffff';
        const dynamicNodeBorder = isDark ? '#6366f1' : '#4f46e5';
        const dynamicEdge = isDark ? '#475569' : '#94a3b8';
        const dynamicArrow = isDark ? '#64748b' : '#475569';
        const dynamicLabelBg = isDark ? 'rgba(30, 41, 59, 0.95)' : 'rgba(241, 245, 249, 0.95)';
        const dynamicLabelText = isDark ? '#cbd5e1' : '#334155';
        const dynamicLabelBorder = isDark ? '#334155' : '#cbd5e1';

        const scene = new THREE.Scene();
        sceneRef.current = scene;

        const halfW = W / 2;
        const halfH = H / 2;
        const camera = new THREE.OrthographicCamera(-halfW, halfW, halfH, -halfH, -1000, 1000);
        camera.position.z = 10;
        cameraRef.current = camera;

        let renderer;
        try {
            renderer = new THREE.WebGLRenderer({antialias: true, alpha: true, preserveDrawingBuffer: true});
            renderer.setSize(W, H);
            renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
            renderer.setClearColor(0x000000, 0);
            rendererRef.current = renderer;
            container.appendChild(renderer.domElement);
        } catch (e) {
            console.error('WebGL init error:', e);
            return;
        }

        const graphGroup = new THREE.Group();
        scene.add(graphGroup);

        const nodePosMap = new Map();
        const nodeSizeMap = new Map();
        const nodeGroupsMap = new Map();
        const nodeMeshesForRaycast = [];

        layoutNodes.forEach(node => {
            const {canvas: textCanvas, width: tW, height: tH} = makeTextCanvas(node.label, isDark);
            const cardW = Math.max(tW + 16, 140);
            const cardH = Math.max(tH + 12, 48);
            const cardR = 8;

            // 优先恢复用户曾手动拖拽的位置
            const savedPos = customPositionsRef.current.get(node.id);
            const posX = savedPos ? savedPos.x : node.x;
            const posY = savedPos ? savedPos.y : node.y;

            nodePosMap.set(node.id, {x: posX, y: posY});
            nodeSizeMap.set(node.id, {w: cardW, h: cardH});

            const nodeGroup = new THREE.Group();
            nodeGroup.position.set(posX, posY, 1);
            nodeGroup.userData = { nodeId: node.id, cardW, cardH };

            const shape = createRoundedRectShape(cardW, cardH, cardR);
            const bgGeo = new THREE.ShapeGeometry(shape);
            const bgMat = new THREE.MeshBasicMaterial({color: dynamicNodeBg, side: THREE.DoubleSide});
            const bgMesh = new THREE.Mesh(bgGeo, bgMat);
            nodeGroup.add(bgMesh);

            // 添加显式的 PlaneGeometry 碰撞体，确保 Raycaster 100% 稳定拾取节点
            const hitGeo = new THREE.PlaneGeometry(cardW, cardH);
            const hitMat = new THREE.MeshBasicMaterial({visible: false});
            const hitMesh = new THREE.Mesh(hitGeo, hitMat);
            hitMesh.position.z = 0.5;
            hitMesh.userData = { nodeId: node.id };
            nodeGroup.add(hitMesh);
            nodeMeshesForRaycast.push(hitMesh);

            const borderGeo = new THREE.EdgesGeometry(bgGeo);
            const borderMat = new THREE.LineBasicMaterial({
                color: dynamicNodeBorder,
                linewidth: 2,
            });
            const borderMesh = new THREE.LineSegments(borderGeo, borderMat);
            borderMesh.position.z = 0.1;
            nodeGroup.add(borderMesh);

            const texture = new THREE.CanvasTexture(textCanvas);
            texture.minFilter = THREE.LinearFilter;
            const textMat = new THREE.MeshBasicMaterial({
                map: texture,
                transparent: true,
                depthWrite: false,
            });
            const textGeo = new THREE.PlaneGeometry(tW, tH);
            const textMesh = new THREE.Mesh(textGeo, textMat);
            textMesh.position.set(0, 0, 0.2);
            nodeGroup.add(textMesh);

            nodeGroupsMap.set(node.id, nodeGroup);
            graphGroup.add(nodeGroup);
        });

        // 连线与标签对象列表，便于节点与连线拖拽移动时实时动态重构连线
        const edgeObjects = [];
        const labelMeshesForRaycast = [];

        const buildOrUpdateEdges = () => {
            edgeObjects.forEach(obj => {
                if (obj.line) graphGroup.remove(obj.line);
                if (obj.arrow) graphGroup.remove(obj.arrow);
                if (obj.labelGroup) graphGroup.remove(obj.labelGroup);
            });
            edgeObjects.length = 0;
            labelMeshesForRaycast.length = 0;

            layoutEdges.forEach((edge) => {
                const sp = nodePosMap.get(edge.source);
                const tp = nodePosMap.get(edge.target);
                if (!sp || !tp) return;
                const szS = nodeSizeMap.get(edge.source) || {w: 140, h: 50};
                const szT = nodeSizeMap.get(edge.target) || {w: 140, h: 50};

                const edgeKey = `${edge.source}->${edge.target}`;
                const isBiDirectional = layoutEdges.some(e => e.source === edge.target && e.target === edge.source);

                const isCustomMoved = customPositionsRef.current.has(edge.source) || customPositionsRef.current.has(edge.target);
                let pts = edge.points;

                // 默认基础偏移（用于双向反向线天然分道排布，每条线各自向自身行进方向右侧凸起 35px，自然在左右两侧分流）
                let defaultCurveOffset = 0;
                if (isBiDirectional) {
                    defaultCurveOffset = 35;
                }

                // 用户拖拽连线文字标签获取的弯曲偏移量
                const customOffset = customEdgeCurvaturesRef.current.has(edgeKey)
                    ? customEdgeCurvaturesRef.current.get(edgeKey)
                    : defaultCurveOffset;

                let labelPos = {x: 0, y: 0};

                // 当节点位置调整过、双向多连线、或用户自定义了弯曲度时，使用贝塞尔曲线
                if (isCustomMoved || isBiDirectional || customOffset !== 0 || !pts || pts.length < 2) {
                    const dx = tp.x - sp.x;
                    const dy = tp.y - sp.y;
                    let pStart, pEnd;

                    if (Math.abs(dx) > Math.abs(dy)) {
                        pStart = { x: sp.x + (dx > 0 ? szS.w / 2 : -szS.w / 2), y: sp.y };
                        pEnd = { x: tp.x + (dx > 0 ? -szT.w / 2 : szT.w / 2), y: tp.y };
                    } else {
                        pStart = { x: sp.x, y: sp.y + (dy > 0 ? szS.h / 2 : -szS.h / 2) };
                        pEnd = { x: tp.x, y: tp.y + (dy > 0 ? -szT.h / 2 : szT.h / 2) };
                    }

                    const midX = (pStart.x + pEnd.x) / 2;
                    const midY = (pStart.y + pEnd.y) / 2;
                    const lineLen = Math.sqrt(dx * dx + dy * dy) || 1;
                    const normX = -dy / lineLen;
                    const normY = dx / lineLen;

                    const ctrlX = midX + normX * (customOffset * 2);
                    const ctrlY = midY + normY * (customOffset * 2);

                    const curve = new THREE.QuadraticBezierCurve3(
                        new THREE.Vector3(pStart.x, pStart.y, 0),
                        new THREE.Vector3(ctrlX, ctrlY, 0),
                        new THREE.Vector3(pEnd.x, pEnd.y, 0)
                    );
                    const curvePts = curve.getPoints(24);
                    pts = curvePts.map(p => ({x: p.x, y: p.y}));

                    labelPos = {
                        x: (pStart.x * 0.25 + ctrlX * 0.5 + pEnd.x * 0.25),
                        y: (pStart.y * 0.25 + ctrlY * 0.5 + pEnd.y * 0.25)
                    };
                } else {
                    if (pts.length === 2) {
                        labelPos = { x: (pts[0].x + pts[1].x) / 2, y: (pts[0].y + pts[1].y) / 2 };
                    } else {
                        const midIdx = Math.floor(pts.length / 2);
                        labelPos = { x: pts[midIdx].x, y: pts[midIdx].y };
                    }
                }

                const vecPts = pts.map(p => new THREE.Vector3(p.x, p.y, 0));
                const lineGeo = new THREE.BufferGeometry().setFromPoints(vecPts);
                const lineMat = new THREE.LineBasicMaterial({color: dynamicEdge, linewidth: 1.5});
                const line = new THREE.Line(lineGeo, lineMat);
                graphGroup.add(line);

                let arrowMesh = null;
                if (pts.length >= 2) {
                    const pEnd = pts[pts.length - 1];
                    const pPrev = pts[pts.length - 2];
                    const dx = pEnd.x - pPrev.x;
                    const dy = pEnd.y - pPrev.y;
                    const angle = Math.atan2(dy, dx);

                    const arrowSize = 8;
                    const arrowShape = new THREE.Shape();
                    arrowShape.moveTo(0, 0);
                    arrowShape.lineTo(-arrowSize, arrowSize * 0.45);
                    arrowShape.lineTo(-arrowSize, -arrowSize * 0.45);
                    arrowShape.closePath();

                    const arrowGeo = new THREE.ShapeGeometry(arrowShape);
                    const arrowMat = new THREE.MeshBasicMaterial({color: dynamicArrow});
                    arrowMesh = new THREE.Mesh(arrowGeo, arrowMat);
                    arrowMesh.position.set(pEnd.x, pEnd.y, 0.5);
                    arrowMesh.rotation.z = angle;
                    graphGroup.add(arrowMesh);
                }

                const edgeLabel = (edge.label && edge.label.trim()) ? edge.label.trim() : '关联';
                let labelGroup = null;

                if (edgeLabel) {
                    labelGroup = new THREE.Group();
                    labelGroup.position.set(labelPos.x, labelPos.y, 0.8);

                    const lCanvas = document.createElement('canvas');
                    const lCtx = lCanvas.getContext('2d');
                    const dpr = 2;
                    lCtx.font = `600 ${11 * dpr}px -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif`;
                    const textW = lCtx.measureText(edgeLabel).width;
                    const padX = 7 * dpr;
                    const padY = 3.5 * dpr;
                    lCanvas.width = Math.ceil(textW + padX * 2);
                    lCanvas.height = Math.ceil(15 * dpr + padY * 2);

                    lCtx.fillStyle = dynamicLabelBg;
                    lCtx.beginPath();
                    const r = 4 * dpr;
                    const cw = lCanvas.width;
                    const ch = lCanvas.height;
                    lCtx.moveTo(r, 0);
                    lCtx.lineTo(cw - r, 0);
                    lCtx.quadraticCurveTo(cw, 0, cw, r);
                    lCtx.lineTo(cw, ch - r);
                    lCtx.quadraticCurveTo(cw, ch, cw - r, ch);
                    lCtx.lineTo(r, ch);
                    lCtx.quadraticCurveTo(0, ch, 0, ch - r);
                    lCtx.lineTo(0, r);
                    lCtx.quadraticCurveTo(0, 0, r, 0);
                    lCtx.closePath();
                    lCtx.fill();

                    lCtx.strokeStyle = dynamicLabelBorder;
                    lCtx.lineWidth = 1 * dpr;
                    lCtx.stroke();

                    lCtx.font = `600 ${11 * dpr}px -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif`;
                    lCtx.textBaseline = 'middle';
                    lCtx.fillStyle = isDark ? dynamicLabelText : '#1e293b';
                    lCtx.fillText(edgeLabel, padX, lCanvas.height / 2);

                    const lTex = new THREE.CanvasTexture(lCanvas);
                    const lW = lCanvas.width / dpr;
                    const lH = lCanvas.height / dpr;
                    const lMesh = new THREE.Mesh(
                        new THREE.PlaneGeometry(lW, lH),
                        new THREE.MeshBasicMaterial({map: lTex, transparent: true, depthWrite: false})
                    );
                    labelGroup.add(lMesh);

                    // 连线标签的专用交互拾取层（支持鼠标按住文字直接拖拽连线弯曲度）
                    const hitLabelGeo = new THREE.PlaneGeometry(Math.max(lW, 40), Math.max(lH, 24));
                    const hitLabelMat = new THREE.MeshBasicMaterial({visible: false});
                    const hitLabelMesh = new THREE.Mesh(hitLabelGeo, hitLabelMat);
                    hitLabelMesh.position.z = 0.1;
                    hitLabelMesh.userData = { edgeKey, edge, defaultCurveOffset };
                    labelGroup.add(hitLabelMesh);
                    labelMeshesForRaycast.push(hitLabelMesh);

                    graphGroup.add(labelGroup);
                }

                edgeObjects.push({ line, arrow: arrowMesh, labelGroup });
            });
        };

        buildOrUpdateEdges();

        if (layoutNodes.length > 0) {
            let minX = Infinity, maxX = -Infinity, minY = Infinity, maxY = -Infinity;
            layoutNodes.forEach(n => {
                minX = Math.min(minX, n.x - 80);
                maxX = Math.max(maxX, n.x + 80);
                minY = Math.min(minY, n.y - 40);
                maxY = Math.max(maxY, n.y + 40);
            });

            const gW = maxX - minX || 100;
            const gH = maxY - minY || 100;
            const cX = (minX + maxX) / 2;
            const cY = (minY + maxY) / 2;

            graphGroup.position.set(-cX, -cY, 0);

            const padRatio = 1.35;
            const zoomX = W / (gW * padRatio);
            const zoomY = H / (gH * padRatio);
            const initZoom = Math.min(zoomX, zoomY, 1.2);
            camera.zoom = Math.max(0.2, initZoom);
            camera.updateProjectionMatrix();
        }

        let isPanning = false;
        let isDraggingNode = false;
        let draggedNodeId = null;
        let isDraggingEdgeLabel = false;
        let draggedEdgeInfo = null;
        let prevMouse = {x: 0, y: 0};
        const raycaster = new THREE.Raycaster();
        const mouseVec = new THREE.Vector2();

        const getGraphCoords = (clientX, clientY) => {
            const rect = container.getBoundingClientRect();
            const mouseX = clientX - rect.left - rect.width / 2;
            const mouseY = -(clientY - rect.top - rect.height / 2);
            const worldX = camera.position.x + mouseX / camera.zoom;
            const worldY = camera.position.y + mouseY / camera.zoom;
            return {
                x: worldX - graphGroup.position.x,
                y: worldY - graphGroup.position.y,
            };
        };

        const onMouseDown = (e) => {
            if (isLockedRef.current) return;
            if (e.button !== 0) return;
            const rect = container.getBoundingClientRect();
            mouseVec.x = ((e.clientX - rect.left) / rect.width) * 2 - 1;
            mouseVec.y = -((e.clientY - rect.top) / rect.height) * 2 + 1;

            raycaster.setFromCamera(mouseVec, camera);

            // 优先检测是否点中了连线上的文字徽章
            const edgeIntersects = raycaster.intersectObjects(labelMeshesForRaycast, false);
            if (edgeIntersects.length > 0) {
                const hitObj = edgeIntersects[0].object;
                draggedEdgeInfo = hitObj.userData;
                isDraggingEdgeLabel = true;
                container.style.cursor = 'move';
                return;
            }

            // 其次检测是否点中了节点卡片
            const nodeIntersects = raycaster.intersectObjects(nodeMeshesForRaycast, false);
            if (nodeIntersects.length > 0) {
                const hitMesh = nodeIntersects[0].object;
                draggedNodeId = hitMesh.userData.nodeId;
                isDraggingNode = true;
                container.style.cursor = 'move';
                return;
            }

            // 点中空白处，开启画布整体平移
            isPanning = true;
            prevMouse = {x: e.clientX, y: e.clientY};
            container.style.cursor = 'grabbing';
        };

        const onMouseMove = (e) => {
            if (isLockedRef.current) {
                container.style.cursor = 'default';
                return;
            }

            if (isDraggingEdgeLabel && draggedEdgeInfo) {
                const coords = getGraphCoords(e.clientX, e.clientY);
                const { edgeKey, edge } = draggedEdgeInfo;
                const sp = nodePosMap.get(edge.source);
                const tp = nodePosMap.get(edge.target);
                if (sp && tp) {
                    const dx = tp.x - sp.x;
                    const dy = tp.y - sp.y;
                    const lineLen = Math.sqrt(dx * dx + dy * dy) || 1;
                    const midX = (sp.x + tp.x) / 2;
                    const midY = (sp.y + tp.y) / 2;
                    const normX = -dy / lineLen;
                    const normY = dx / lineLen;

                    // 计算投影到法向量上的偏移距离
                    const proj = (coords.x - midX) * normX + (coords.y - midY) * normY;
                    customEdgeCurvaturesRef.current.set(edgeKey, proj / 2);
                    buildOrUpdateEdges();
                }
                return;
            }

            if (isDraggingNode && draggedNodeId) {
                const coords = getGraphCoords(e.clientX, e.clientY);
                const nodeGroup = nodeGroupsMap.get(draggedNodeId);
                if (nodeGroup) {
                    nodeGroup.position.x = coords.x;
                    nodeGroup.position.y = coords.y;
                    nodePosMap.set(draggedNodeId, {x: coords.x, y: coords.y});
                    customPositionsRef.current.set(draggedNodeId, {x: coords.x, y: coords.y});
                    buildOrUpdateEdges();
                }
                return;
            }

            if (isPanning) {
                const dx = (e.clientX - prevMouse.x) / camera.zoom;
                const dy = (e.clientY - prevMouse.y) / camera.zoom;
                camera.position.x -= dx;
                camera.position.y += dy;
                camera.updateProjectionMatrix();
                prevMouse = {x: e.clientX, y: e.clientY};
                return;
            }

            // 悬停提示
            const rect = container.getBoundingClientRect();
            mouseVec.x = ((e.clientX - rect.left) / rect.width) * 2 - 1;
            mouseVec.y = -((e.clientY - rect.top) / rect.height) * 2 + 1;
            raycaster.setFromCamera(mouseVec, camera);

            const edgeIntersects = raycaster.intersectObjects(labelMeshesForRaycast, false);
            if (edgeIntersects.length > 0) {
                container.style.cursor = 'move';
                return;
            }

            const nodeIntersects = raycaster.intersectObjects(nodeMeshesForRaycast, false);
            if (nodeIntersects.length > 0) {
                container.style.cursor = 'move';
                return;
            }

            container.style.cursor = 'grab';
        };

        const onMouseUp = () => {
            if (isDraggingNode || isDraggingEdgeLabel) {
                saveStateToStorage();
            }
            isPanning = false;
            isDraggingNode = false;
            isDraggingEdgeLabel = false;
            draggedNodeId = null;
            draggedEdgeInfo = null;
            container.style.cursor = isLockedRef.current ? 'default' : 'grab';
        };

        const onWheel = (e) => {
            if (isLockedRef.current) return; // 锁定状态下不拦截滚轮事件，页面正常自然上下滚动
            e.preventDefault();
            const rect = container.getBoundingClientRect();
            const mouseX = e.clientX - rect.left - rect.width / 2;
            const mouseY = -(e.clientY - rect.top - rect.height / 2);

            const factor = e.deltaY < 0 ? 1.15 : 0.87;
            const oldZoom = camera.zoom;
            const newZoom = Math.max(0.05, Math.min(6, oldZoom * factor));

            if (newZoom !== oldZoom) {
                // 以鼠标光标所在点为缩放锚点，保持鼠标下的世界坐标不变，防止放大时上下边界节点被推出视野
                const worldX = camera.position.x + mouseX / oldZoom;
                const worldY = camera.position.y + mouseY / oldZoom;
                camera.zoom = newZoom;
                camera.position.x = worldX - mouseX / newZoom;
                camera.position.y = worldY - mouseY / newZoom;
                camera.updateProjectionMatrix();
            }
        };

        container.addEventListener('mousedown', onMouseDown);
        window.addEventListener('mousemove', onMouseMove);
        window.addEventListener('mouseup', onMouseUp);
        container.addEventListener('wheel', onWheel, {passive: false});

        const animate = () => {
            rafRef.current = requestAnimationFrame(animate);
            renderer.render(scene, camera);
        };
        animate();

        return () => {
            if (rafRef.current) cancelAnimationFrame(rafRef.current);
            container.removeEventListener('mousedown', onMouseDown);
            window.removeEventListener('mousemove', onMouseMove);
            window.removeEventListener('mouseup', onMouseUp);
            container.removeEventListener('wheel', onWheel);
            if (rendererRef.current && rendererRef.current.domElement) {
                const el = rendererRef.current.domElement;
                if (el.parentNode) {
                    el.parentNode.removeChild(el);
                }
                rendererRef.current.dispose();
                rendererRef.current = null;
            }
        };
    }, [text, rawText, isDark]);

    useEffect(() => {
        const cleanupFn = initGraph();
        setIsReady(true);
        return () => {
            if (cleanupFn) cleanupFn();
        };
    }, [initGraph]);

    useEffect(() => {
        const timer = setTimeout(() => {
            fitCameraToGraph();
        }, 50);
        return () => clearTimeout(timer);
    }, [isFullscreen, fitCameraToGraph]);

    useEffect(() => {
        const handleKeyDown = (e) => {
            if (e.key === 'Escape' && isFullscreen) {
                setIsFullscreen(false);
            }
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [isFullscreen]);

    const toggleLock = useCallback(() => {
        setIsLocked(prev => {
            const next = !prev;
            isLockedRef.current = next;
            saveStateToStorage({isLocked: next});
            const container = mountRef.current?.parentElement;
            if (container) {
                container.style.cursor = next ? 'default' : 'grab';
            }
            return next;
        });
    }, [saveStateToStorage]);

    const handleCopy = () => {
        navigator.clipboard.writeText(rawText || text);
    };

    const toggleFullscreen = () => {
        setIsFullscreen(prev => !prev);
    };

    const handleZoomIn = () => {
        if (!cameraRef.current) return;
        cameraRef.current.zoom = Math.min(6, cameraRef.current.zoom * 1.25);
        cameraRef.current.updateProjectionMatrix();
    };

    const handleZoomOut = () => {
        if (!cameraRef.current) return;
        cameraRef.current.zoom = Math.max(0.05, cameraRef.current.zoom * 0.8);
        cameraRef.current.updateProjectionMatrix();
    };

    const handleResetView = () => {
        fitCameraToGraph();
    };

    if (empty) {
        return (
            <div style={{
                margin: '10px 0',
                padding: '12px 16px',
                background: 'var(--surface)',
                borderRadius: 8,
                border: '1px solid var(--border)',
                fontSize: 12,
                color: 'var(--text-3)',
            }}>
                <pre style={{margin: 0, whiteSpace: 'pre-wrap', fontFamily: 'monospace'}}>{rawText || text}</pre>
            </div>
        );
    }

    const containerStyle = isFullscreen ? {
        position: 'fixed',
        top: 0,
        left: 0,
        right: 0,
        bottom: 0,
        width: '100vw',
        height: '100vh',
        zIndex: 99999,
        background: 'var(--chat-bg, var(--surface))',
        padding: '16px 24px',
        boxSizing: 'border-box',
        display: 'flex',
        flexDirection: 'column',
    } : {
        margin: '14px 0',
        padding: '16px',
        background: 'var(--surface)',
        borderRadius: 10,
        border: '1px solid var(--border)',
        boxShadow: '0 2px 8px rgba(0,0,0,0.03)',
        display: 'flex',
        flexDirection: 'column',
    };

    const canvasHeight = isFullscreen ? 'calc(100vh - 75px)' : Math.max(480, Math.min(750, nodeCount * 14 + 300));

    return (
        <div ref={containerRef} style={containerStyle}>
            <div style={{
                width: '100%',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                marginBottom: 10,
                paddingBottom: 8,
                borderBottom: '1px dashed var(--border)',
                fontSize: 12,
                color: 'var(--text-2)',
            }}>
                <span style={{display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 600, color: 'var(--accent)', fontSize: isFullscreen ? 14 : 12}}>
                    <i className="bi bi-diagram-2-fill"/> (支持拖拽/滚轮缩放)
                    {nodeCount > 0 && <span style={{fontWeight: 400, color: 'var(--text-3)'}}>({nodeCount} 个节点)</span>}
                    {isLocked && (
                        <span style={{
                            display: 'inline-flex',
                            alignItems: 'center',
                            gap: 3,
                            fontSize: 11,
                            padding: '1px 6px',
                            borderRadius: 4,
                            background: isDark ? 'rgba(59, 130, 246, 0.15)' : '#eff6ff',
                            color: 'var(--accent)',
                            fontWeight: 500,
                        }}>
                            <i className="bi bi-lock-fill"/> 已锁定视图
                        </span>
                    )}
                </span>
                <div style={{display: 'flex', alignItems: 'center', gap: 6}}>
                    <button
                        className="btn btn-default btn-xs"
                        type="button"
                        onClick={toggleLock}
                        title={isLocked ? "点击解锁：恢复拖拽与缩放交互" : "点击锁定：固定当前拓扑位置，滑动页面不影响拓扑"}
                        style={{
                            fontSize: 11,
                            padding: '3px 8px',
                            borderRadius: 4,
                            display: 'inline-flex',
                            alignItems: 'center',
                            gap: 4,
                            fontWeight: isLocked ? 600 : 400,
                            color: 'var(--text-1)',
                        }}
                    >
                        <i className={`bi ${isLocked ? 'bi-lock-fill' : 'bi-unlock'}`}/> {isLocked ? '已锁定' : '锁定状态'}
                    </button>
                    <button className="btn btn-default btn-xs" type="button" onClick={handleZoomIn} title="放大"
                        disabled={isLocked}
                        style={{fontSize: 12, padding: '3px 8px', borderRadius: 4, display: 'inline-flex', alignItems: 'center', opacity: isLocked ? 0.4 : 1, cursor: isLocked ? 'not-allowed' : 'pointer'}}>
                        <i className="bi bi-zoom-in"/>
                    </button>
                    <button className="btn btn-default btn-xs" type="button" onClick={handleZoomOut} title="缩小"
                        disabled={isLocked}
                        style={{fontSize: 12, padding: '3px 8px', borderRadius: 4, display: 'inline-flex', alignItems: 'center', opacity: isLocked ? 0.4 : 1, cursor: isLocked ? 'not-allowed' : 'pointer'}}>
                        <i className="bi bi-zoom-out"/>
                    </button>
                    <button className="btn btn-default btn-xs" type="button" onClick={handleResetView} title="重置视角/居中"
                        disabled={isLocked}
                        style={{fontSize: 11, padding: '3px 8px', borderRadius: 4, display: 'inline-flex', alignItems: 'center', gap: 3, opacity: isLocked ? 0.4 : 1, cursor: isLocked ? 'not-allowed' : 'pointer'}}>
                        <i className="bi bi-aspect-ratio"/> 居中
                    </button>
                    <button className="btn btn-default btn-xs" type="button" onClick={handleExportPNG} title="导出当前拓扑图为图片"
                        style={{fontSize: 11, padding: '3px 8px', borderRadius: 4, display: 'inline-flex', alignItems: 'center', gap: 3}}>
                        <i className="bi bi-download"/> 导出图片
                    </button>
                    {isFullscreen ? (
                        <button className="btn btn-default btn-xs" type="button" onClick={() => setIsFullscreen(false)}
                            style={{
                                fontSize: 12,
                                padding: '4px 12px',
                                borderRadius: 4,
                                display: 'inline-flex',
                                alignItems: 'center',
                                gap: 4,
                                fontWeight: 600,
                            }}>
                            <i className="bi bi-x-lg"/> 关闭全屏 (ESC)
                        </button>
                    ) : (
                        <button className="btn btn-default btn-xs" type="button" onClick={toggleFullscreen}
                            style={{fontSize: 11, padding: '3px 10px', borderRadius: 4, display: 'inline-flex', alignItems: 'center', gap: 4, fontWeight: 600}}>
                            <i className="bi bi-arrows-fullscreen"/> 全屏查看
                        </button>
                    )}
                </div>
            </div>
            <div
                style={{
                    width: '100%',
                    height: canvasHeight,
                    borderRadius: 8,
                    border: '1px solid var(--border)',
                    overflow: 'hidden',
                    cursor: isLocked ? 'default' : 'grab',
                    background: 'var(--chat-bg, var(--surface))',
                    position: 'relative',
                }}
            >
                <div
                    ref={mountRef}
                    style={{
                        width: '100%',
                        height: '100%',
                        position: 'absolute',
                        top: 0,
                        left: 0,
                    }}
                />
                {!isReady && (
                    <div style={{
                        position: 'absolute',
                        top: 0,
                        left: 0,
                        right: 0,
                        bottom: 0,
                        display: 'flex',
                        flexDirection: 'column',
                        alignItems: 'center',
                        justifyContent: 'center',
                        gap: 10,
                        color: 'var(--text-3)',
                        fontSize: 13,
                        background: 'var(--chat-bg, var(--surface))',
                        zIndex: 2,
                    }}>
                        <div className="spinner-border text-primary" style={{width: 24, height: 24, borderWidth: 2}} role="status"/>
                        <span>拓扑图异步准备中...</span>
                    </div>
                )}
            </div>
        </div>
    );
}
