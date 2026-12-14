export function parseMermaidGraph(text) {
    if (!text) return {nodes: [], edges: []};

    let t = String(text).trim();
    // 替换 HTML 实体
    t = t.replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&amp;/g, '&').replace(/&quot;/g, '"');
    // 去除 markdown 代码块
    t = t.replace(/^```(?:mermaid)?\r?\n?/i, '').replace(/\r?\n?```$/i, '').trim();

    const nodeMap = new Map();
    const edges = [];

    const cleanLabel = (str) => {
        if (!str) return '';
        let s = str.trim();
        // 去除外层引号
        s = s.replace(/^["'“”‘’`]|["'“”‘’`]$/g, '').trim();
        // 替换换行标签与转义换行
        s = s.replace(/<br\s*\/?>/gi, '\n').replace(/\\n/g, '\n');
        return s.trim();
    };

    const registerNode = (id, label) => {
        if (!id) return;
        const finalLabel = cleanLabel(label) || id;
        if (!nodeMap.has(id)) {
            nodeMap.set(id, {id, label: finalLabel});
        } else {
            const exist = nodeMap.get(id);
            // 只要新的 label 不是空的、且不是纯单字母代号，或者已有 label 为纯代号而新 label 更长，就更新
            if (finalLabel && (exist.label === id || finalLabel.length > exist.label.length)) {
                exist.label = finalLabel;
            }
        }
    };

    // 精确解析单个节点标记，支持各种括号类型及嵌套内容
    // 例如: A["SHKJPL011065<br/>(测试主机)"] 或 A[主机] 或 A("应用") 或 A[(数据库)]
    const parseNodeFromToken = (token) => {
        if (!token) return null;
        const str = token.trim();
        if (!str) return null;

        // 匹配各种括号形态
        // 1. [["..."]]
        let m = str.match(/^([^\s\[\(\{\>]+)\s*\[\[\s*([\s\S]*?)\s*\]\]$/);
        if (m) return {id: m[1], label: m[2]};

        // 2. [("...")]
        m = str.match(/^([^\s\[\(\{\>]+)\s*\[\(\s*([\s\S]*?)\s*\)\]$/);
        if (m) return {id: m[1], label: m[2]};

        // 3. (("..."))
        m = str.match(/^([^\s\[\(\{\>]+)\s*\(\(\s*([\s\S]*?)\s*\)\)$/);
        if (m) return {id: m[1], label: m[2]};

        // 4. {{"..."}}
        m = str.match(/^([^\s\[\(\{\>]+)\s*\{\{\s*([\s\S]*?)\s*\}\}$/);
        if (m) return {id: m[1], label: m[2]};

        // 5. [...]
        m = str.match(/^([^\s\[\(\{\>]+)\s*\[\s*([\s\S]*?)\s*\]$/);
        if (m) return {id: m[1], label: m[2]};

        // 6. (...)
        m = str.match(/^([^\s\[\(\{\>]+)\s*\(\s*([\s\S]*?)\s*\)$/);
        if (m) return {id: m[1], label: m[2]};

        // 7. {...}
        m = str.match(/^([^\s\[\(\{\>]+)\s*\{\s*([\s\S]*?)\s*\}$/);
        if (m) return {id: m[1], label: m[2]};

        // 8. >...]
        m = str.match(/^([^\s\[\(\{\>]+)\s*>\s*([\s\S]*?)\s*\]$/);
        if (m) return {id: m[1], label: m[2]};

        // 9. 纯 ID（支持中文、英文、数字、下划线及常用字符）
        m = str.match(/^([^\s\[\]\(\)\{\}\>\<\-\|]+)$/);
        if (m) return {id: m[1], label: m[1]};

        return null;
    };

    const lines = t.split(/\r?\n/).map(l => l.trim()).filter(Boolean);

    for (const line of lines) {
        if (/^(flowchart|graph|subgraph|end|class|style|linkStyle|click|direction)\b/i.test(line)) continue;
        if (line.startsWith('%%')) continue;

        // 分割箭头关系：如 A["主机"] -->|连接| B["存储"] 或 A --> B
        // 支持: -->, -.->, ==>, ---, -- text -->, -->|text| 等
        const arrowRegex = /\s*(-->\|.*?\||--\s*.*?\s*-->|-->|-\.->|==>|---|---\|.*?\|)\s*/;
        const parts = line.split(arrowRegex).map(p => p.trim()).filter(Boolean);

        if (parts.length >= 2) {
            // 这是一行或多段连线：NodeA, Arrow1, NodeB, Arrow2, NodeC ...
            for (let i = 0; i < parts.length - 1; i += 2) {
                const srcPart = parts[i];
                const arrowPart = parts[i + 1];
                const tgtPart = parts[i + 2];

                if (!srcPart || !arrowPart || !tgtPart) break;

                const srcNode = parseNodeFromToken(srcPart);
                const tgtNode = parseNodeFromToken(tgtPart);

                // 提取连线上的文字 (如 -->|依赖| 或 -- 依赖 -->)
                let edgeLabel = '';
                const labelMatch = arrowPart.match(/(?:\|(.*)\||\-\-\s*(.*?)\s*\-\->)/);
                if (labelMatch) {
                    edgeLabel = cleanLabel(labelMatch[1] || labelMatch[2] || '');
                }

                if (srcNode) {
                    registerNode(srcNode.id, srcNode.label);
                }
                if (tgtNode) {
                    registerNode(tgtNode.id, tgtNode.label);
                }

                if (srcNode && tgtNode) {
                    edges.push({
                        source: srcNode.id,
                        target: tgtNode.id,
                        label: edgeLabel,
                    });
                }
            }
        } else {
            // 单独的节点声明行，如: A["主机名称"]
            const singleNode = parseNodeFromToken(line);
            if (singleNode) {
                registerNode(singleNode.id, singleNode.label);
            }
        }
    }

    return {
        nodes: Array.from(nodeMap.values()),
        edges,
    };
}
