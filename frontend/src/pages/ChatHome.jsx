import React, {useState, useRef, useCallback, useEffect, useMemo} from 'react';
import {Navigate, useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import Modal from '../components/Modal';
import {getStoredAuthToken} from '../api';
import {getAssistantApiBase, getBrandLogo, getCmdbApiBase, getLoginPageBranding, resolveBrandImageUrl} from '../config';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import TopologyGraph from '../components/TopologyGraph';
import * as XLSX from 'xlsx';
import NoPermissionPage from '../components/NoPermissionPage';

const toolLabels = {
    global_search: '全局搜索实例',
    list_model_meta: '查看模型与字段',
    search_model_instances: '查询实例数据',
    count_model_instances: '统计实例数量',
    query_relations: '查询关联关系',
    search_docs: '检索知识库',
    dedup_review: '复核跨模型重复数据',
};

const SingleToolCallItem = React.memo(function SingleToolCallItem({tc, isRunning}) {
    const [expanded, setExpanded] = useState(false);
    const label = toolLabels[tc.name] || tc.name;
    let argsStr = '';
    try {
        argsStr = JSON.stringify(tc.args, null, 2);
    } catch (e) {
        argsStr = String(tc.args || '');
    }
    const hasArgs = argsStr && argsStr !== '{}';

    return (
        <div style={{
            border: isRunning ? '1px solid #f97316' : '1px solid rgb(16, 185, 129)',
            borderRadius: 8,
            padding: '6px 10px',
            margin: '4px 0',
            background: isRunning ? 'var(--surface-2, rgba(249, 115, 22, 0.05))' : 'var(--surface-2)',
            transition: 'all 0.2s ease',
            boxSizing: 'border-box',
        }}>
            <div
                onClick={() => hasArgs && setExpanded(!expanded)}
                style={{
                    display: 'flex',
                    alignItems: 'center',
                    gap: 6,
                    minHeight: 22,
                    cursor: hasArgs ? 'pointer' : 'default',
                    userSelect: 'none',
                }}
            >
                {isRunning ? (
                    <div style={{
                        width: 13,
                        height: 13,
                        borderRadius: '50%',
                        border: '2px solid rgba(249, 115, 22, 0.25)',
                        borderTopColor: '#f97316',
                        animation: 'aiSpin 0.7s linear infinite',
                        flexShrink: 0,
                    }}/>
                ) : (
                    <span style={{
                        fontSize: 10,
                        color: '#10b981',
                        fontWeight: 700,
                        flexShrink: 0,
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        width: 14,
                        height: 14,
                        borderRadius: '50%',
                        background: 'rgba(16, 185, 129, 0.12)',
                    }}>✓</span>
                )}
                <span style={{
                    fontSize: 11,
                    padding: '1px 8px',
                    borderRadius: 10,
                    background: isRunning ? '#f97316' : 'var(--border-2, #818cf8)',
                    color: '#fff',
                    flexShrink: 0,
                }}>工具</span>
                <span style={{fontSize: 13, fontWeight: 500, color: 'var(--text)'}}>{label}</span>
                {isRunning && (
                    <span style={{fontSize: 11, color: '#f97316', marginLeft: 'auto', fontWeight: 500}}>执行中...</span>
                )}
                {!isRunning && hasArgs && (
                    <span style={{
                        marginLeft: 'auto',
                        fontSize: 11,
                        color: 'var(--text-3)',
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: 2,
                    }}>
                        {expanded ? '收起入参' : '查看入参'}
                        <i className={`bi bi-chevron-${expanded ? 'up' : 'down'}`} style={{fontSize: 10}}/>
                    </span>
                )}
            </div>
            {expanded && hasArgs && (
                <pre style={{
                    margin: '6px 0 0 0',
                    fontSize: 12,
                    color: 'var(--text-2)',
                    whiteSpace: 'pre-wrap',
                    wordBreak: 'break-all',
                    paddingLeft: 20,
                    borderTop: '1px dashed var(--border)',
                    paddingTop: 6,
                }}>{argsStr}</pre>
            )}
        </div>
    );
});

// collectSkipReasons 汇总一组里被排除在比对之外的字段及原因，让用户知道判定依据的边界。
function collectSkipReasons(groups) {
    const map = {};
    (groups || []).forEach((g) => (g.skipped_fields || []).forEach((s) => {
        const label = s.label || s.field;
        if (!map[label]) map[label] = new Set();
        map[label].add(s.reason || '未纳入比对');
    }));
    return Object.entries(map).map(([label, reasons]) => ({label, reasons: [...reasons]}));
}

// DedupReviewNotice 跨模型重复数据复核提醒：
// 展示哪些数据被合并、来自哪些模型，以及唯一标识相同但无法确认一致的歧义项。
function DedupReviewNotice({review}) {
    const [showAll, setShowAll] = useState(false);
    if (!review) return null;

    const merged = Array.isArray(review.merged_groups) ? review.merged_groups : [];
    const ambiguous = Array.isArray(review.ambiguous) ? review.ambiguous : [];
    const dupCount = review.duplicate_count || 0;
    if (dupCount === 0 && ambiguous.length === 0) return null;

    const PREVIEW = 5;
    const mergedShown = showAll ? merged : merged.slice(0, PREVIEW);
    const ambShown = showAll ? ambiguous : ambiguous.slice(0, PREVIEW);
    const mergedTotal = review.merged_group_total ?? merged.length;
    const ambTotal = review.ambiguous_group_total ?? ambiguous.length;
    // 展开只能展开「卡片里实际带着的」组，剩余的要靠尾注里的未展示计数告知
    const hiddenCount = Math.max(Math.min(mergedTotal, merged.length) - PREVIEW, 0) +
        Math.max(Math.min(ambTotal, ambiguous.length) - PREVIEW, 0);
    const skipReasons = collectSkipReasons([...merged, ...ambiguous]);

    return (
        <div className="dup-review-notice">
            <div className="dup-review-head">
                <i className="bi bi-shield-exclamation"/>
                <span className="dup-review-title">跨模型重复数据复核</span>
                <span className="dup-review-summary">
                    复核 <b>{review.scanned ?? 0}</b> 条，扣除重复 <b>{dupCount}</b> 条，
                    实际数量 <b>{review.unique_count ?? 0}</b> 条
                </span>
            </div>

            {merged.length > 0 && (
                <div className="dup-review-section">
                    <div className="dup-review-section-title merged">
                        <i className="bi bi-check2-circle"/>
                        已合并 {dupCount} 条：唯一标识相同且可比对字段逐项一致，是同一批实体在
                        {[...new Set(merged.flatMap((g) => g.models || []))].join(' / ')} 中的重复登记
                    </div>
                    {mergedShown.map((g, i) => (
                        <div className="dup-review-row" key={`m-${i}`}>
                            <div className="dup-review-kept">
                                <span className="dup-review-badge kept">{g.kept?.model_name}</span>
                                <span className="dup-review-label">{g.kept?.label}</span>
                            </div>
                            <i className="bi bi-arrow-left-right dup-review-arrow"/>
                            <div className="dup-review-merged-from">
                                {(g.merged || []).map((m, j) => (
                                    <span className="dup-review-badge source" key={j}>
                                        {m.model_name}
                                        {m.label ? ` · ${m.label}` : ''}
                                    </span>
                                ))}
                            </div>
                            {g.key && <code className="dup-review-key">{g.key}</code>}
                            {(g.gaps || []).length > 0 && (
                                <div className="dup-review-gaps">
                                    <i className="bi bi-exclamation-triangle"/>
                                    仅单边有值：
                                    {g.gaps.map((gp, j) => (
                                        <span className="dup-review-gap" key={j}>
                                            {gp.label || gp.field}（{gp.missing_in} 未登记）
                                        </span>
                                    ))}
                                </div>
                            )}
                        </div>
                    ))}
                    {!showAll && mergedTotal > mergedShown.length && (
                        <div className="dup-review-truncated">
                            另有 {mergedTotal - mergedShown.length} 组已合并记录未展示
                        </div>
                    )}
                </div>
            )}

            {ambiguous.length > 0 && (
                <div className="dup-review-section">
                    <div className="dup-review-section-title ambiguous">
                        <i className="bi bi-question-circle"/>
                        {ambTotal} 组歧义·未合并：唯一标识相同但无法确认是同一条数据，请人工核对
                    </div>
                    {ambShown.map((g, i) => (
                        <div className="dup-review-row ambiguous" key={`a-${i}`}>
                            <div className="dup-review-inst-list">
                                {(g.instances || []).map((inst, j) => (
                                    <span className="dup-review-badge source" key={j}>
                                        {inst.model_name}{inst.label ? ` · ${inst.label}` : ''}
                                    </span>
                                ))}
                            </div>
                            {g.low_confidence && (
                                <div className="dup-review-lowconf">
                                    <i className="bi bi-eye-slash"/>
                                    这些模型之间没有同名同类型的业务字段可核对，仅凭唯一标识相同不足以判定，故未合并
                                </div>
                            )}
                            {(g.diff_fields || []).length > 0 && (
                                <table className="dup-review-diff-table">
                                    <thead>
                                    <tr>
                                        <th>冲突字段</th>
                                        {(g.instances || []).map((inst, j) => <th key={j}>{inst.model_name}</th>)}
                                    </tr>
                                    </thead>
                                    <tbody>
                                    {(g.diff_fields || []).map((d, j) => (
                                        <tr key={j}>
                                            <td>{d.label || d.field}</td>
                                            {(g.instances || []).map((inst, k) => (
                                                <td key={k} className="diff-cell">
                                                    {(d.values || {})[inst.model_name] ?? '—'}
                                                </td>
                                            ))}
                                        </tr>
                                    ))}
                                    </tbody>
                                </table>
                            )}
                            {g.reason && <div className="dup-review-reason">{g.reason}</div>}
                            {g.key && <code className="dup-review-key">{g.key}</code>}
                        </div>
                    ))}
                    {!showAll && ambTotal > ambShown.length && (
                        <div className="dup-review-truncated">
                            另有 {ambTotal - ambShown.length} 组歧义未展示
                        </div>
                    )}
                </div>
            )}

            {hiddenCount > 0 && (
                <button type="button" className="dup-review-toggle" onClick={() => setShowAll(v => !v)}>
                    {showAll ? '收起' : `展开其余 ${hiddenCount} 组`}
                </button>
            )}

            {skipReasons.length > 0 && (
                <div className="dup-review-skipped">
                    <i className="bi bi-info-circle"/>
                    以下字段未纳入比对：
                    {skipReasons.map((s, i) => (
                        <span className="dup-review-skip-field" key={i}>
                            {s.label}（{s.reasons.join('；')}）
                        </span>
                    ))}
                </div>
            )}

            {Array.isArray(review.skipped_models) && review.skipped_models.length > 0 && (
                <div className="dup-review-skip">
                    <i className="bi bi-info-circle"/>
                    模型 {review.skipped_models.join('、')} 未配置唯一字段，其实例无法参与跨模型去重，数量按各自模型单独统计。
                </div>
            )}

            {review.sampled && (
                <div className="dup-review-skip">
                    <i className="bi bi-database-exclamation"/>
                    候选数据超出逐字段比对上限，上方明细仅为抽样；重复量以唯一标识重叠数
                    {review.identity_overlap != null ? ` ${review.identity_overlap} 条` : ''}为下限。
                </div>
            )}

            {review.note && <div className="dup-review-note">{review.note}</div>}
        </div>
    );
}

function ToolCallList({toolCalls, streamingThought}) {
    if (!toolCalls || toolCalls.length === 0) return null;
    return (
        <div style={{marginBottom: 12}}>
            <div style={{fontWeight: 600, color: 'var(--text-3)', marginBottom: 6, fontSize: 12}}>工具调用</div>
            {toolCalls.map((tc, i) => (
                <SingleToolCallItem
                    key={i}
                    tc={tc}
                    isRunning={Boolean(streamingThought && i === toolCalls.length - 1)}
                />
            ))}
        </div>
    );
}

function ThinkingBlock({thought, sql, result, error, streamingThought, toolCalls}) {
    const [expanded, setExpanded] = useState(true);

    useEffect(() => {
        if (!streamingThought) {
            setExpanded(false);
        }
    }, [streamingThought]);

    if (!thought && !sql && !result && !error && (!toolCalls || toolCalls.length === 0)) return null;

    const cleanThought = (thought || "").split("\n").filter(function(l) {
        var t = l.trim();
        return t && !t.startsWith("[工具]") && !t.startsWith("-> 结果长度:") && !t.startsWith("-> 错误:") && !t.startsWith("调用工具:") && !t.startsWith("[达到最大轮次");
    }).join("\n").trim();

    const hasContent = cleanThought || sql || (result && result.length > 0) || error || (toolCalls && toolCalls.length > 0);

    return (
        <div style={{
            marginTop: 8,
            border: '1px solid var(--border)',
            borderRadius: 10,
            overflow: 'hidden',
            background: 'var(--surface)',
        }}>
            <div
                onClick={() => setExpanded(!expanded)}
                style={{
                    display: 'flex', alignItems: 'center', gap: 8,
                    padding: '8px 14px', cursor: 'pointer',
                    userSelect: 'none', fontSize: 13, color: 'var(--text-2)',
                }}
            >
                {streamingThought && (
                    <div style={{
                        width: 14, height: 14, borderRadius: '50%',
                        border: '2px solid var(--border-2)',
                        borderTopColor: '#6366f1',
                        animation: 'aiSpin 0.7s linear infinite',
                        flexShrink: 0,
                    }}/>
                )}
                <span style={{
                    transform: expanded ? 'rotate(90deg)' : 'none',
                    transition: 'transform 0.2s',
                    fontSize: 12
                }}>▶</span>
                <span>思考过程</span>
                {streamingThought && <span style={{fontSize: 11, color: '#6366f1'}}>（思考中）</span>}
                {!expanded && !streamingThought && hasContent &&
                    <span style={{fontSize: 11, color: 'var(--text-3)'}}>（点击展开）</span>}
            </div>
            {expanded && (
                <div style={{padding: '0 14px 12px', fontSize: 13, lineHeight: 1.7, color: 'var(--text-2)'}}>
                    {cleanThought && (
                        <div style={{marginBottom: 12}}>
                            <div
                                style={{fontWeight: 600, color: 'var(--text-3)', marginBottom: 4, fontSize: 12}}>推理过程
                            </div>
                            <div style={{whiteSpace: 'pre-wrap'}}>{cleanThought}</div>
                        </div>
                    )}
                    <ToolCallList toolCalls={toolCalls} streamingThought={streamingThought}/>
                    {sql && (
                        <div style={{marginBottom: result || error ? 12 : 0}}>
                            <div style={{fontWeight: 600, color: 'var(--text-3)', marginBottom: 4, fontSize: 12}}>生成的
                                SQL
                            </div>
                            <pre style={{
                                background: 'var(--surface-2)', padding: 10, borderRadius: 8,
                                overflowX: 'auto', fontSize: 13, color: 'var(--text)',
                                margin: 0,
                            }}>{sql}</pre>
                        </div>
                    )}
                    {error && (
                        <div style={{color: '#ef4444'}}>
                            <div style={{fontWeight: 600, marginBottom: 4, fontSize: 12}}>错误</div>
                            <div>{error}</div>
                        </div>
                    )}
                </div>
            )}
        </div>
    );
}



function CodeBlock({text, language}) {
    const [copied, setCopied] = useState(false);
    return (
        <div style={{position: 'relative'}}>
            <button className="btn btn-default" type="button"
                    onClick={() => {
                        navigator.clipboard.writeText(text);
                        setCopied(true);
                        setTimeout(() => setCopied(false), 2000);
                    }}
                    style={{
                        position: 'absolute', top: 8, right: 8, zIndex: 1,
                        fontSize: 11, padding: '2px 8px', lineHeight: '18px',
                        background: 'var(--surface-2)', border: '1px solid var(--border)',
                        color: 'var(--text-2)', borderRadius: 4, cursor: 'pointer',
                    }}>
                <i className={`bi ${copied ? 'bi-check-lg' : 'bi-clipboard'}`}/> {copied ? '已复制' : '复制'}
            </button>
            <pre style={{
                    border: '1px solid var(--border)',
                    borderRadius: 8,
                    background: 'var(--surface)',
                    padding: 12,
                    overflow: 'auto',
                    fontSize: 13,
                    lineHeight: 1.5,
                }}><code className={language ? `language-${language}` : ''}>{text}</code></pre>
        </div>
    );
}

function getNodeText(children) {
    if (!children) return '';
    if (typeof children === 'string') return children;
    if (Array.isArray(children)) {
        return children.map(c => typeof c === 'string' ? c : (c?.props?.children ? getNodeText(c.props.children) : '')).join('');
    }
    if (children?.props?.children) return getNodeText(children.props.children);
    return String(children);
}

const SECTION_TITLE_REGEX = /^(🔍|✅|⚠️|📌|📊|💡|📋|🎯|👉|👇|一、|二、|三、|四、|五、|已确认|结论|建议|推断|分析|排查|补充说明|注意事项|操作步骤|是否需要我帮你|欢迎随时告诉我|请随时告诉我|请告诉我下一步需求)/;

function formatMarkdownSpacing(text) {
    if (!text || typeof text !== "string") return "";

    // Split by code blocks (```...```) to avoid corrupting text inside/around existing code blocks
    let parts = text.split(/(```[\s\S]*?```)/g);

    for (let i = 0; i < parts.length; i++) {
        // Even indices are content OUTSIDE code blocks
        if (i % 2 === 0) {
            let chunk = parts[i];
            // Auto wrap bare mermaid diagrams (e.g. flowchart TD / graph TD) into ```mermaid codeblocks
            chunk = chunk.replace(/(^|\n)((?:flowchart|graph|sequenceDiagram|classDiagram|stateDiagram|erDiagram)\s+[^\n]+(?:\n(?:[ \t]+.*|[\u4e00-\u9fa5A-Za-z0-9_\[\(\{\-].*|style\s+.*|classDef\s+.*|class\s+.*|linkStyle\s+.*|click\s+.*|subgraph\s+.*|end\b.*|%%.*|))+)/g, (match, prefix, diagram) => {
                return `${prefix}\`\`\`mermaid\n${diagram.trim()}\n\`\`\`\n`;
            });

            // Ensure blank line before list items (- , * , 1. ) if directly preceded by paragraph text
            chunk = chunk.replace(/([^\n])\n([ \t]*[-*+]|\d+\.)\s+/g, '$1\n\n$2 ');

            // Ensure blank line after titles/prompts like 是否需要我帮你： or 📌 图例说明：
            chunk = chunk.replace(/(^|\n)(🔍|✅|⚠️|📌|📊|💡|📋|🎯|👉|👇|一、|二、|三、|四、|五、|已确认[：:]?|结论[：:]?|建议[：:]?|推断[：:]?|分析[：:]?|排查[：:]?|补充说明[：:]?|是否需要我帮你[：:]?|欢迎随时告诉我[：:]?|请随时告诉我[：:]?)(.*?)(\n|$)/g, '$1$2$3\n\n');

            parts[i] = chunk;
        }
    }

    let res = parts.join('');

    // Fix broken closing fence before class/classDef/style: e.g. ```\nclass A vm; -> move them inside or delete stray fence
    res = res.replace(/```\s*\n((?:(?:classDef|class|style|linkStyle|click)\s+[^\n]+;?\s*\n?)+)/g, '$1\n```\n');

    // Merge orphan class/classDef/style blocks that were left outside codeblocks back into codeblock or hide them
    res = res.replace(/(```mermaid[\s\S]*?```)\s*\n+((?:(?:classDef|class|style|linkStyle|click)\s+[^\n]+;?\s*\n?)+)/g, (match, codeBlock, strayStyles) => {
        return codeBlock.replace(/```$/, `${strayStyles.trim()}\n\`\`\``);
    });

    return res;
}

const MarkdownContent = React.memo(function MarkdownContent({content}) {
    const formatted = useMemo(() => formatMarkdownSpacing(content), [content]);
    return (
        <div className="chat-markdown-wrapper" style={{lineHeight: 1.8, fontSize: 14.5}}>
            <ReactMarkdown
                remarkPlugins={[remarkGfm]}
                components={{
                    p({node, children}) {
                        const rawText = getNodeText(children).trim();
                        const isSingleShortTitle = !rawText.includes('\n') && rawText.length < 35 && SECTION_TITLE_REGEX.test(rawText);

                        if (isSingleShortTitle) {
                            return (
                                <div className="markdown-section-title" style={{
                                    fontSize: '15px',
                                    fontWeight: 600,
                                    color: 'var(--text)',
                                    marginTop: '16px',
                                    marginBottom: '8px',
                                    lineHeight: 1.45,
                                    display: 'block',
                                }}>{children}</div>
                            );
                        }
                        return (
                            <p style={{
                                margin: '0 0 10px 0',
                                fontWeight: 400,
                                lineHeight: '1.75',
                                color: 'var(--text)',
                            }}>{children}</p>
                        );
                    },
                    h1({children}) {
                        return <h1 style={{fontSize: '1.35em', fontWeight: 600, margin: '18px 0 8px 0', lineHeight: 1.4, color: 'var(--text)'}}>{children}</h1>;
                    },
                    h2({children}) {
                        return <h2 style={{fontSize: '1.2em', fontWeight: 600, margin: '16px 0 8px 0', lineHeight: 1.4, color: 'var(--text)'}}>{children}</h2>;
                    },
                    h3({children}) {
                        return <h3 style={{fontSize: '1.1em', fontWeight: 600, margin: '14px 0 6px 0', lineHeight: 1.4, color: 'var(--text)'}}>{children}</h3>;
                    },
                    h4({children}) {
                        return <h4 style={{fontSize: '1.0em', fontWeight: 600, margin: '12px 0 4px 0', lineHeight: 1.4, color: 'var(--text)'}}>{children}</h4>;
                    },
                    ul({children}) {
                        return <ul style={{margin: '8px 0 12px 0', paddingLeft: 20, lineHeight: '1.75', listStyleType: 'disc'}}>{children}</ul>;
                    },
                    ol({children}) {
                        return <ol style={{margin: '8px 0 12px 0', paddingLeft: 20, lineHeight: '1.75'}}>{children}</ol>;
                    },
                    li({children}) {
                        return <li style={{margin: '4px 0', color: 'var(--text)', fontWeight: 400}}>{children}</li>;
                    },
                    hr() {
                        return null; // 去掉分割线
                    },
                    blockquote({children}) {
                        return (
                            <blockquote style={{
                                margin: '12px 0',
                                padding: '8px 14px',
                                borderLeft: '3px solid var(--border-2, #6366f1)',
                                background: 'var(--surface-2)',
                                borderRadius: 4,
                                color: 'var(--text-2)'
                            }}>{children}</blockquote>
                        );
                    },
                    table({children}) {
                        return (
                            <div style={{overflowX: 'auto', margin: '14px 0'}}>
                                <table style={{borderCollapse: 'collapse', width: '100%', fontSize: 13.5}}>{children}</table>
                            </div>
                        );
                    },
                    th({children}) {
                        return <th style={{padding: '8px 12px', border: '1px solid var(--border)', background: 'var(--surface-2)', fontWeight: 600, textAlign: 'left'}}>{children}</th>;
                    },
                    td({children}) {
                        return <td style={{padding: '8px 12px', border: '1px solid var(--border)'}}>{children}</td>;
                    },
                    strong({children}) {
                        return (
                            <strong style={{
                                fontWeight: 600,
                                color: 'var(--text)',
                            }}>{children}</strong>
                        );
                    },
                    b({children}) {
                        return (
                            <b style={{
                                fontWeight: 600,
                                color: 'var(--text)',
                            }}>{children}</b>
                        );
                    },
                    code({node, inline, className, children, ...props}) {
                        const text = String(children).replace(/\n$/, '');
                        const isInline = inline ?? (!className && !text.includes('\n'));
                        if (!isInline) {
                            const lang = /language-(\w+)/.exec(className || '');
                            const langName = (lang ? lang[1] : '').toLowerCase();
                            if (langName === 'mermaid' || langName === 'topology' || (!langName && (text.trim().startsWith('graph ') || text.trim().startsWith('flowchart ') || text.trim().startsWith('sequenceDiagram') || /[└├↓]/.test(text)))) {
                                return <TopologyGraph text={text} rawText={text}/>;
                            }
                            return <CodeBlock text={text} language={langName}/>;
                        }
                        return (
                            <code className={className} style={{
                                background: 'var(--surface-2, rgba(120, 130, 145, 0.1))',
                                color: 'var(--text)',
                                padding: '1px 6px',
                                borderRadius: 4,
                                fontSize: '0.9em',
                                fontFamily: 'monospace',
                                margin: '0 2px',
                                border: '1px solid var(--border, rgba(0,0,0,0.06))',
                            }} {...props}>{children}</code>
                        );
                    }
                }}
            >{formatted}</ReactMarkdown>
        </div>
    );
});


function formatMsgTime(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    const pad = n => String(n).padStart(2, '0');
    return d.getFullYear() + '/' + pad(d.getMonth() + 1) + '/' + pad(d.getDate())
        + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds());
}

let assistantApiBase = '/api/assistant';

export default function ChatHome() {
    const navigate = useNavigate();
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const branding = getLoginPageBranding() || {};
    // AI 头像：只认 ai_avatar，其次复用图片型的品牌 Logo；都没配置时用 🤖 字形（不再引用
    // 随包发布的 /config/imgs/ai.png，避免全新部署显示一张根本没配置过的图片）
    const brandLogo = getBrandLogo();
    const rawAiAvatar = branding.ai_avatar
        || (brandLogo?.type === 'image' ? brandLogo.value : '');
    const aiAvatarSrc = resolveBrandImageUrl(rawAiAvatar);

    const [sessions, setSessions] = useState([]);
    const [currentSessionId, setCurrentSessionId] = useState(() => localStorage.getItem('chatCurrentSessionId') || null);
    const [messages, setMessages] = useState([]);
    const [input, setInput] = useState('');
    // 多会话并发：sessionId -> run.msgId。不再用全局 loading 互斥，
    // 各会话独立持有一个进行中的后台 run（同一会话同时只允许一个）。
    const [activeRunBySession, setActiveRunBySession] = useState({});
    const [queryMode, setQueryMode] = useState('data');
    const [sidebarOpen, setSidebarOpen] = useState(() => localStorage.getItem('chatSidebarOpen') !== 'false');
    const [sessionPage, setSessionPage] = useState(1);
    const [hasMoreSessions, setHasMoreSessions] = useState(true);
    const [loadingSessions, setLoadingSessions] = useState(false);
    const [noPermission, setNoPermission] = useState(null);
    const [scrollPending, setScrollPending] = useState(0);
    const chatAreaRef = useRef(null);
    const userScrolledUpRef = useRef(false);
    const scrollToBottom = useCallback((force = false) => {
        requestAnimationFrame(() => {
            const el = chatAreaRef.current;
            if (el) {
                if (force || !userScrolledUpRef.current) {
                    el.scrollTop = el.scrollHeight;
                }
            }
        });
    }, []);
    const textareaRef = useRef(null);
    const currentSessionIdRef = useRef(currentSessionId);
    const messagesCacheRef = useRef({});
    const runsRef = useRef({}); // run.msgId -> run 对象（含流解析游标/重连状态）
    const sessionsRef = useRef(null);
    const sentinelRef = useRef(null);

    useEffect(() => {
        (async () => {
            try {
                const cmdbBase = getCmdbApiBase();
                const token = getStoredAuthToken();
                const headers = token ? {Authorization: `Bearer ${token}`} : {};
                const res = await fetch(`${cmdbBase}/api/check-permission?resource_type=assistant-chat&resource_id=*&permission=assistant-chat:use`, {headers});
                if (res.ok) {
                    const data = await res.json();
                    if (!data.allowed) {
                        setNoPermission(true);
                        return;
                    }
                }
                setNoPermission(false);
            } catch (_) {
                setNoPermission(false);
            }
            await loadSessions();
            // 恢复进行中的后台任务：页面刷新/重进后，重连所有 active run
            // 全量回放其事件流，刷新不打断任务、也不丢已产生的流式内容
            restoreActiveRuns();
        })();
    }, []);

    useEffect(() => {
        currentSessionIdRef.current = currentSessionId;
    }, [currentSessionId]);

    useEffect(() => {
        assistantApiBase = getAssistantApiBase() || '/api/assistant';
    }, []);

    useEffect(() => {
        localStorage.setItem('chatSidebarOpen', sidebarOpen);
    }, [sidebarOpen]);

    useEffect(() => {
        localStorage.setItem('chatCurrentSessionId', currentSessionId || '');
    }, [currentSessionId]);

    const prevSessionRef = useRef(null);
    useEffect(() => {
        if (currentSessionId) {
            if (prevSessionRef.current && prevSessionRef.current !== currentSessionId) {
                if (messages.length > 0) {
                    messagesCacheRef.current[prevSessionRef.current] = messages;
                }
            }
            prevSessionRef.current = currentSessionId;
            if (messagesCacheRef.current[currentSessionId]) {
                setMessages(messagesCacheRef.current[currentSessionId]);
            } else {
                loadMessages(currentSessionId);
            }
        } else {
            setMessages([]);
        }
    }, [currentSessionId]);

    useEffect(() => {
        const el = chatAreaRef.current;
        if (!el) return;
        const handleWheel = (e) => {
            if (e.deltaY < 0) {
                // 用户主动向上滚动滚轮
                userScrolledUpRef.current = true;
            } else if (e.deltaY > 0) {
                const isBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
                if (isBottom) {
                    userScrolledUpRef.current = false;
                }
            }
        };
        const handleTouchStart = () => {
            // 触摸开始时暂存
        };
        const handleScroll = () => {
            const isBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
            if (isBottom) {
                userScrolledUpRef.current = false;
            }
        };
        el.addEventListener('wheel', handleWheel, {passive: true});
        el.addEventListener('scroll', handleScroll, {passive: true});
        return () => {
            el.removeEventListener('wheel', handleWheel);
            el.removeEventListener('scroll', handleScroll);
        };
    }, []);

    useEffect(() => {
        userScrolledUpRef.current = false;
        setTimeout(() => scrollToBottom(true), 50);
    }, [currentSessionId, scrollToBottom]);

    useEffect(() => {
        scrollToBottom();
    }, [messages, scrollToBottom]);

    useEffect(() => {
        if (scrollPending > 0) {
            scrollToBottom();
        }
    }, [scrollPending, scrollToBottom]);

    useEffect(() => {
        const el = sentinelRef.current;
        if (!el || !hasMoreSessions) return;
        const observer = new IntersectionObserver((entries) => {
            if (entries[0].isIntersecting) {
                loadSessions(sessionPage + 1, true);
            }
        }, {rootMargin: '200px'});
        observer.observe(el);
        return () => observer.disconnect();
    }, [sessionPage, hasMoreSessions, loadingSessions, sidebarOpen]);

    const getAuthHeaders = () => {
        const token = getStoredAuthToken();
        return token ? {Authorization: `Bearer ${token}`} : {};
    };

    // ---------- 后台 run（任务）管理：多会话并发 + 刷新恢复 + 断点续传 ----------

    const MAX_STREAM_RETRIES = 6;
    const sleep = (ms) => new Promise(r => setTimeout(r, ms));

    const makeRun = (sessionId, msgId, runId = null) => ({
        runId,          // 服务端 run id（首帧 run 事件或恢复接口给出）
        sessionId,      // 所属会话
        msgId,          // 流式气泡的消息 id（本地乐观 id -> 服务端真实 id）
        lastSeq: -1,    // 已消费的 SSE 事件序号（id: 行），重连时续读依据
        finished: false,// 是否已收到 done / run_cancelled 终态
        lost: false,    // run 在服务端已不存在（如服务重启）
        giveUp: false,  // 重连耗尽仍未见终态
        retries: 0,
        controller: null,
    });

    const addRun = (run) => {
        runsRef.current[run.msgId] = run;
        setActiveRunBySession(prev => ({...prev, [run.sessionId]: run.msgId}));
    };

    const removeRun = (run) => {
        if (runsRef.current[run.msgId] === run) delete runsRef.current[run.msgId];
        setActiveRunBySession(prev => {
            if (prev[run.sessionId] !== run.msgId) return prev;
            const next = {...prev};
            delete next[run.sessionId];
            return next;
        });
        if (run.controller) {
            try { run.controller.abort(); } catch (_) { /* ignore */ }
            run.controller = null;
        }
    };

    // run 消息换用服务端真实 id 后，同步迁移注册表
    const renameRunMsg = (run, newMsgId) => {
        const oldId = run.msgId;
        if (!newMsgId || newMsgId === oldId) return;
        delete runsRef.current[oldId];
        run.msgId = newMsgId;
        runsRef.current[newMsgId] = run;
        setActiveRunBySession(prev => prev[run.sessionId] === oldId
            ? {...prev, [run.sessionId]: newMsgId}
            : prev);
    };

    // 更新指定会话缓存中的消息；仅当其为当前展示会话时同步刷新界面，
    // 后台会话的流式更新只进缓存，互不影响。
    const patchMsg = (sessionId, msgId, patchOrFn) => {
        const cached = [...(messagesCacheRef.current[sessionId] || [])];
        const idx = cached.findIndex(m => m.id === msgId);
        if (idx === -1) return;
        const patchObj = typeof patchOrFn === 'function' ? patchOrFn(cached[idx]) : patchOrFn;
        cached[idx] = {...cached[idx], ...patchObj};
        messagesCacheRef.current[sessionId] = cached;
        if (currentSessionIdRef.current === sessionId) {
            setMessages(cached);
        }
    };

    // 确保该 run 的流式气泡在消息缓存中就绪；重连/刷新恢复时重置为空占位，
    // 由事件流从头回放重建内容，避免与 DB 部分写入内容重复。
    const ensureRunBubble = (run) => {
        const cached = [...(messagesCacheRef.current[run.sessionId] || [])];
        const stub = {
            id: run.msgId,
            role: 'assistant',
            content: '',
            thought: '',
            sql_query: '',
            result: '',
            impactLinks: null,
            toolCalls: [],
            _blocks: [],
            _streamingThought: true,
            _waitingParams: false,
            _thinkingDone: false,
            created_at: new Date().toISOString(),
        };
        const idx = cached.findIndex(m => m.id === run.msgId);
        if (idx === -1) {
            cached.push(stub);
        } else {
            stub.created_at = cached[idx].created_at || stub.created_at;
            cached[idx] = stub;
        }
        messagesCacheRef.current[run.sessionId] = cached;
        if (currentSessionIdRef.current === run.sessionId) setMessages(cached);
    };

    const finishRunFlow = (run) => {
        removeRun(run);
        if (run.lost || run.giveUp) {
            // 本地无法再续读该 run：丢弃缓存，回源 DB（任务可能已在服务端完成）
            delete messagesCacheRef.current[run.sessionId];
            if (currentSessionIdRef.current === run.sessionId) {
                loadMessages(run.sessionId);
            }
        }
        scrollToBottom();
    };

    // 解析一路 SSE 帧并应用到 run 对应消息；返回是否已见终态事件
    const consumeRunStream = async (run, res) => {
        const patch = (fn) => patchMsg(run.sessionId, run.msgId, fn);
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';
        let currentEvent = '';
        let prevDataLine = false;

        while (true) {
            const {done, value} = await reader.read();
            if (done) break;

            buffer += decoder.decode(value, {stream: true});
            const lines = buffer.split('\n');
            buffer = lines.pop() || '';

            for (const line of lines) {
                if (line.startsWith('id: ')) {
                    const n = parseInt(line.slice(4).trim(), 10);
                    if (!Number.isNaN(n)) run.lastSeq = n;
                    prevDataLine = false;
                } else if (line.startsWith('event: ')) {
                    currentEvent = line.slice(7).trim();
                    prevDataLine = false;
                } else if (line.startsWith('data: ')) {
                    const data = line.slice(6);
                    const sep = prevDataLine ? '\n' : '';
                    prevDataLine = true;

                    if (currentEvent === 'run') {
                        try {
                            const info = JSON.parse(data);
                            if (info.run_id && !run.runId) {
                                run.runId = info.run_id;
                            }
                            if (info.message_id && info.message_id !== run.msgId) {
                                patch({id: info.message_id});
                                renameRunMsg(run, info.message_id);
                            }
                        } catch (e) {
                            console.error('parse run event:', e);
                        }
                    } else if (currentEvent === 'thought' || currentEvent === 'thought_chunk') {
                        patch(m => ({thought: (m.thought || '') + sep + data, _streamingThought: true}));
                    } else if (currentEvent === 'sql') {
                        patch(m => ({sql_query: (m.sql_query || '') + sep + data}));
                    } else if (currentEvent === 'sql_fix' || currentEvent === 'sql_retry') {
                        patch({sql_query: data});
                    } else if (currentEvent === 'impact_chain') {
                        try {
                            const links = JSON.parse(data);
                            patch({impactLinks: links, _streamingThought: false});
                        } catch {
                            patch({_streamingThought: false});
                        }
                    } else if (currentEvent === 'tool_call') {
                        try {
                            const tc = JSON.parse(data);
                            patch(m => {
                                const list = Array.isArray(m.toolCalls) ? m.toolCalls : [];
                                const blocks = Array.isArray(m._blocks) ? [...m._blocks] : [];
                                blocks.push({type: 'tool_call', data: tc});
                                return {
                                    toolCalls: [...list, {name: tc.name || '', args: tc.args || {}}],
                                    _blocks: blocks,
                                    _streamingThought: true,
                                };
                            });
                        } catch (e) {
                            console.error('parse tool_call:', e);
                        }
                    } else if (currentEvent === 'dedup_review') {
                        try {
                            const review = JSON.parse(data);
                            patch(m => {
                                const list = Array.isArray(m._dupReviews) ? m._dupReviews : [];
                                list.push(review);
                                const blocks = Array.isArray(m._blocks) ? [...m._blocks] : [];
                                blocks.push({type: 'dedup_review', data: review});
                                return {_dupReviews: list, _blocks: blocks};
                            });
                        } catch (e) {
                            console.error('parse dedup_review:', e);
                        }
                    } else if (currentEvent === 'result') {
                        try {
                            patch({result: JSON.parse(data), _streamingThought: false, _summarizing: true, _waitingResult: false, _thinkingDone: false});
                        } catch {
                            patch({result: data, _streamingThought: false, _summarizing: true, _waitingResult: false, _thinkingDone: false});
                        }
                    } else if (currentEvent === 'error') {
                        patch({content: '查询失败', thought: sep + data, _streamingThought: false, _waitingResult: false, _thinkingDone: false});
                    } else if (currentEvent === 'thinking_done') {
                        patch({_streamingThought: false, _waitingResult: true, _thinkingDone: true});
                    } else if (currentEvent === 'param_prompt') {
                        patch({_streamingThought: false, _waitingResult: false, _waitingParams: true, _thinkingDone: false});
                    } else if (currentEvent === 'pending_operation') {
                        try {
                            const opData = JSON.parse(data);
                            patch({_pendingOp: opData, _streamingThought: false, _waitingResult: false});
                            setTimeout(() => patch({_thinkingDone: false}), 120);
                        } catch (e) {
                            console.error('parse pending_operation:', e);
                            patch({_streamingThought: false, _waitingResult: false});
                            setTimeout(() => patch({_thinkingDone: false}), 120);
                        }
                    } else if (currentEvent === 'content') {
                        patch(m => {
                            const newContent = (m.content || '') + sep + data;
                            const blocks = Array.isArray(m._blocks) ? [...m._blocks] : [];
                            if (blocks.length === 0 || blocks[blocks.length - 1].type !== 'text') {
                                blocks.push({type: 'text', text: data});
                            } else {
                                const last = blocks[blocks.length - 1];
                                blocks[blocks.length - 1] = {...last, text: last.text + sep + data};
                            }
                            return {
                                content: newContent,
                                _blocks: blocks,
                                _streamingThought: false,
                                _summarizing: false,
                                _waitingResult: false,
                                _thinkingDone: false,
                            };
                        });
                    } else if (currentEvent === 'done') {
                        patch({_streamingThought: false, _waitingResult: false, _summarizing: false, _thinkingDone: false});
                        run.finished = true;
                        loadSessions();
                    } else if (currentEvent === 'run_cancelled') {
                        patch({content: '已终止', _streamingThought: false, _waitingResult: false, _summarizing: false, _thinkingDone: false});
                        run.finished = true;
                    }
                } else {
                    prevDataLine = false;
                }
            }
            if (run.finished) {
                try { reader.cancel(); } catch (_) { /* ignore */ }
                return true;
            }
        }
        return run.finished;
    };

    // 订阅一个 run 的输出流；连接在终态前断开则自动带 lastSeq 断点重连。
    // 服务端任务与连接解耦，重连拿到的是回放+实时，不丢任何已产生的事件。
    const connectAndConsume = async (run, {url, method = 'GET', body}) => {
        let curUrl = url, curMethod = method, curBody = body;
        while (!run.finished) {
            const controller = new AbortController();
            run.controller = controller;
            try {
                const res = await fetch(curUrl, {
                    method: curMethod,
                    headers: {
                        ...(curBody ? {'Content-Type': 'application/json'} : {}),
                        ...getAuthHeaders(),
                    },
                    body: curBody,
                    signal: controller.signal,
                });
                if (!res.ok) {
                    let msg = `请求失败 (HTTP ${res.status})`;
                    try {
                        const j = await res.json();
                        if (j && j.error) msg = j.error;
                    } catch (_) { /* ignore */ }
                    if (res.status === 404) {
                        run.lost = true; // run 已不存在（服务重启等），按 DB 回源
                    } else {
                        patchMsg(run.sessionId, run.msgId, {
                            content: '请求失败',
                            thought: msg,
                            _streamingThought: false,
                            _waitingResult: false,
                            _summarizing: false,
                            _thinkingDone: false,
                        });
                        run.finished = true;
                    }
                    break;
                }
                await consumeRunStream(run, res);
            } catch (err) {
                if (err && err.name === 'AbortError') break; // 主动终止（停流/清理）
                console.error('run stream error:', err);
                if (!run.runId) {
                    // 首次 POST 未建立（网络错误/服务不可达），后台并没有任务，直接报错留痕
                    patchMsg(run.sessionId, run.msgId, {
                        content: '请求失败: ' + ((err && err.message) || '网络错误'),
                        thought: 'error',
                        _streamingThought: false,
                        _waitingResult: false,
                        _summarizing: false,
                        _thinkingDone: false,
                    });
                    run.finished = true;
                    break;
                }
            }
            if (run.finished || run.lost) break;
            if (!run.runId || run.retries >= MAX_STREAM_RETRIES) {
                run.giveUp = true;
                break;
            }
            run.retries += 1;
            await sleep(Math.min(2000 * run.retries, 10000));
            if (run.finished) break;
            curUrl = `${assistantApiBase}/runs/${run.runId}/stream?after=${run.lastSeq}`;
            curMethod = 'GET';
            curBody = undefined;
        }
        if (run.controller) {
            try { run.controller.abort(); } catch (_) { /* ignore */ }
        }
        finishRunFlow(run);
    };

    // 页面加载/刷新后：拉取仍在后台执行的 run，逐个恢复订阅
    const restoreActiveRuns = async () => {
        try {
            const res = await fetch(`${assistantApiBase}/runs/active`, {
                headers: {...getAuthHeaders()},
            });
            if (!res.ok) return;
            const data = await res.json();
            const items = Array.isArray(data.items) ? data.items : [];
            for (const it of items) {
                if (!it.run_id || !it.message_id || !it.session_id) continue;
                if (runsRef.current[it.message_id]) continue;
                const run = makeRun(it.session_id, it.message_id, it.run_id);
                addRun(run);
                await loadMessages(it.session_id);
                ensureRunBubble(run);
                connectAndConsume(run, {url: `${assistantApiBase}/runs/${it.run_id}/stream`});
            }
        } catch (err) {
            console.error('restore active runs:', err);
        }
    };

    const cancelRunById = (run) => {
        if (run.runId) {
            fetch(`${assistantApiBase}/runs/${run.runId}/cancel`, {
                method: 'POST',
                headers: {...getAuthHeaders()},
            }).catch(err => console.error('cancel run:', err));
        } else if (run.controller) {
            try { run.controller.abort(); } catch (_) { /* ignore */ }
        }
    };

    async function loadSessions(pageNum = 1, append = false) {
        if (loadingSessions) return;
        setLoadingSessions(true);
        try {
            const res = await fetch(`${assistantApiBase}/sessions?page=${pageNum}&per_page=10`, {
                headers: {...getAuthHeaders()},
            });
            if (res.ok) {
                const data = await res.json();
                const items = Array.isArray(data) ? data : data.items;
                if (append) {
                    setSessions(prev => [...prev, ...items]);
                } else {
                    setSessions(items);
                }
                if (Array.isArray(data)) {
                    setHasMoreSessions(false);
                } else {
                    setHasMoreSessions(data.page * data.per_page < data.total);
                }
                setSessionPage(pageNum);
            }
        } catch (err) {
            console.error('load sessions:', err);
        } finally {
            setLoadingSessions(false);
        }
    }

    async function loadMessages(sessionId) {
        try {
            const res = await fetch(`${assistantApiBase}/sessions/${sessionId}/messages`, {
                headers: {...getAuthHeaders()},
            });
            if (res.status === 404) {
                if (currentSessionIdRef.current === sessionId) {
                    setCurrentSessionId(null);
                    localStorage.removeItem('chatCurrentSessionId');
                    setMessages([]);
                }
                return;
            }
            if (res.ok) {
                const data = await res.json();
                const parsed = data.map(msg => {
                    if (msg.action_data && typeof msg.action_data === 'string') {
                        try {
                            const parsedData = JSON.parse(msg.action_data);
                            if (parsedData && Array.isArray(parsedData.blocks)) {
                                msg._blocks = parsedData.blocks;
                                msg.toolCalls = parsedData.toolCalls || [];
                                const dr = parsedData.blocks.filter(b => b && b.type === 'dedup_review').map(b => b.data);
                                if (dr.length > 0) msg._dupReviews = dr;
                            } else if (Array.isArray(parsedData) && parsedData.length > 0 && parsedData[0] && parsedData[0].name) {
                                msg.toolCalls = parsedData;
                            } else if (parsedData && Array.isArray(parsedData.toolCalls)) {
                                msg.toolCalls = parsedData.toolCalls;
                            }
                        } catch {}
                    }
                    if (!msg.toolCalls && msg.result) {
                        let r = msg.result;
                        if (typeof r === 'string') {
                            try { r = JSON.parse(r); } catch {}
                        }
                        if (Array.isArray(r) && r.length > 0 && r[0] && r[0].name) {
                            msg.toolCalls = r;
                        }
                    }
                    if ((!msg.toolCalls || msg.toolCalls.length === 0) && typeof msg.thought === 'string' && msg.thought.includes('调用工具:')) {
                        const calls = [];
                        const cleanLines = [];
                        for (const rawLine of msg.thought.split('\n')) {
                            const line = rawLine.trim();
                            if (line.startsWith('调用工具:')) {
                                try {
                                    const jsonStr = line.slice(5).trim();
                                    const parsedCall = JSON.parse(jsonStr);
                                    if (parsedCall && parsedCall.name) {
                                        calls.push(parsedCall);
                                    }
                                } catch {}
                            } else if (line.startsWith('[工具]') || line.startsWith('-> 结果长度:') || line.startsWith('-> 错误:')) {
                                // skip backend debug trace
                            } else if (line) {
                                cleanLines.push(rawLine);
                            }
                        }
                        if (calls.length > 0) {
                            msg.toolCalls = calls;
                            msg.thought = cleanLines.join('\n').trim();
                        }
                    }
                if (msg.impact_links && typeof msg.impact_links === 'string') {
                    try {
                        msg.impactLinks = JSON.parse(msg.impact_links);
                    } catch {
                        msg.impactLinks = null;
                    }
                }
                if (msg.action_data && typeof msg.action_data === 'string') {
                    try {
                        const ad = JSON.parse(msg.action_data);
                        if (ad.method) {
                            ad._fromHistory = true;
                            msg._pendingOp = ad;
                            if (ad.status === 'pending') {
                                ad.status = 'cancelled';
                                msg.content = '❌ 操作已取消';
                                fetch(`${assistantApiBase}/cancel-operation`, {
                                    method: 'POST',
                                    headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
                                    body: JSON.stringify({message_id: msg.id}),
                                }).catch(() => {});
                            }
                        }
                    } catch {}
                }
                    if (!msg._blocks && msg.toolCalls && msg.toolCalls.length > 0) {
                        const blocks = [];
                        msg.toolCalls.forEach(tc => {
                            blocks.push({type: 'tool_call', data: tc});
                        });
                        if (msg.content && msg.content !== '查询完成') {
                            blocks.push({type: 'content', text: msg.content});
                        }
                        msg._blocks = blocks;
                    }
                    delete msg.impact_links;
                    delete msg.action_data;
                    return msg;
                });
                if (!messagesCacheRef.current[sessionId]) {
                    messagesCacheRef.current[sessionId] = parsed;
                    // 后台会话的加载（run 恢复）不应覆盖当前正在展示的会话消息
                    if (currentSessionIdRef.current === sessionId) {
                        setMessages(parsed);
                    }
                }
            }
        } catch (err) {
            console.error('load messages:', err);
        }
    }

    async function createNewSession() {
        try {
            // Save current session messages to cache before switching away
            if (currentSessionId && messages.length > 0) {
                messagesCacheRef.current[currentSessionId] = messages;
            }
            const res = await fetch(`${assistantApiBase}/sessions`, {
                method: 'POST',
                headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
                body: JSON.stringify({title: '新对话', mode: queryMode}),
            });
            if (res.ok) {
                const session = await res.json();
                setSessions(prev => [session, ...prev]);
                setCurrentSessionId(session.id);
                setMessages([]);
            }
        } catch (err) {
            console.error('create session:', err);
        }
    }

    async function deleteSession(sessionId) {
        const session = sessions.find(s => s.id === sessionId);
        if (!confirm(`确定要删除对话「${session?.title || '未命名'}」吗？`)) return;
        try {
            // 删除会话时同步终止其后台任务并清理缓存
            const runMsgId = activeRunBySession[sessionId];
            const run = runMsgId ? runsRef.current[runMsgId] : null;
            if (run) {
                cancelRunById(run);
                run.finished = true;
                removeRun(run);
            }
            delete messagesCacheRef.current[sessionId];
            await fetch(`${assistantApiBase}/sessions/${sessionId}`, {
                method: 'DELETE',
                headers: {...getAuthHeaders()},
            });
            setSessions(prev => prev.filter(s => s.id !== sessionId));
            if (currentSessionId === sessionId) {
                const remaining = sessions.filter(s => s.id !== sessionId);
                if (remaining.length > 0) {
                    setCurrentSessionId(remaining[0].id);
                } else {
                    setCurrentSessionId(null);
                    setMessages([]);
                }
            }
        } catch (err) {
            console.error('delete session:', err);
        }
    }

    const sendMessage = useCallback(async () => {
        const text = input.trim();
        if (!text) return;
        // 仅锁定当前会话自身：其它会话有进行中的任务也互不影响，可继续提问
        if (currentSessionId && activeRunBySession[currentSessionId]) return;

        let sessionId = currentSessionId;
        if (!sessionId) {
            try {
                const res = await fetch(`${assistantApiBase}/sessions`, {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
                    body: JSON.stringify({title: text, mode: queryMode}),
                });
                if (res.ok) {
                    const session = await res.json();
                    setSessions(prev => [session, ...prev]);
                    sessionId = session.id;
                    setCurrentSessionId(sessionId);
                } else {
                    return;
                }
            } catch (err) {
                console.error('create session:', err);
                return;
            }
        }

        const now = new Date().toISOString();
        const userMsg = {id: 'user-' + Date.now(), role: 'user', content: text, created_at: now};
        setSessions(prev => prev.map(s => {
            if (s.id === sessionId && (!s.title || s.title === '新对话')) {
                return {...s, title: text.length > 30 ? text.slice(0, 30) + '...' : text};
            }
            return s;
        }));
        const assistantMsg = {
            id: 'assistant-' + Date.now(),
            role: 'assistant',
            content: '',
                            thought: '',
                            sql_query: '',
                            result: '',
                            impactLinks: null,
                            toolCalls: [],
                            _blocks: [],
                            _streamingThought: true,
            _waitingParams: false,
            _thinkingDone: false,
            created_at: now,
        };
        setMessages(prev => {
            const next = [...prev, userMsg, assistantMsg];
            messagesCacheRef.current[sessionId] = next;
            return next;
        });
        userScrolledUpRef.current = false;
        setInput('');
        if (textareaRef.current) {
            textareaRef.current.style.height = 'auto';
        }
        setScrollPending(n => n + 1);

        // 发起后台 run：POST /query 的响应即该 run 的 SSE 订阅流，
        // 任务在服务端独立运行，本连接断开不影响它
        const run = makeRun(sessionId, assistantMsg.id);
        addRun(run);
        const endpoint = queryMode === 'impact' ? `${assistantApiBase}/impact-query`
            : `${assistantApiBase}/query`;
        await connectAndConsume(run, {
            url: endpoint,
            method: 'POST',
            body: JSON.stringify({session_id: sessionId, query: text}),
        });
    }, [input, activeRunBySession, currentSessionId, queryMode]);

    const handleStop = useCallback(() => {
        const msgId = activeRunBySession[currentSessionId];
        const run = msgId ? runsRef.current[msgId] : null;
        if (!run) return;
        if (run.runId) {
            // 终止服务端任务：广播 run_cancelled 终态事件，所有订阅该 run 的界面同步更新
            cancelRunById(run);
        } else {
            // run_id 尚未到达：仅断开本地连接
            patchMsg(run.sessionId, run.msgId, {
                content: '已终止',
                _streamingThought: false,
                _waitingResult: false,
                _summarizing: false,
                _thinkingDone: false,
            });
            run.finished = true;
            removeRun(run);
        }
    }, [activeRunBySession, currentSessionId]);

    const handleKeyDown = useCallback(
        (e) => {
            // 输入法组词（composition）进行中时，Enter 用于选字/确认，不发送消息
            if (e.nativeEvent?.isComposing || e.keyCode === 229) {
                return;
            }
            if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault();
                sendMessage();
            }
        },
        [sendMessage],
    );

    const handleLogout = useCallback(() => {
        logout();
        navigate('/login');
    }, [logout, navigate]);

    // 当前会话是否有正在生成的回答（其它会话的任务不影响本界面的输入能力）
    const currentRunBusy = !!(currentSessionId && activeRunBySession[currentSessionId]);

    const rawTitle = currentSessionId
        ? (sessions.find(s => s.id === currentSessionId)?.title || '对话')
        : 'CMDB查询助手';
    const activeTitle = rawTitle.slice(0, 50) + (rawTitle.length > 50 ? '...' : '');
    // tooltip 优先显示该会话第一条用户提问的完整原文（DB 标题可能被截断）
    const firstUserMsg = (messages.find(m => m.role === 'user')?.content || '').trim();
    const tooltipTitle = firstUserMsg || rawTitle;

    if (!user) return <Navigate to="/login" replace/>;
    if (noPermission === null) {
        return (
            <div className="app-shell app-shell-page">
                <AppSidebar/>
                <div className="app-content chat-home-page">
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
                title="CMDB查询助手"
                subtitle="AI助手"
                brandIcon="bi bi-robot"
                message="您没有访问CMDB查询助手的权限，请联系管理员"
                returnPath="/chat"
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
                title="CMDB查询助手"
                subtitle="AI助手"
                brandIcon="bi bi-robot"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={handleLogout}
            />

            <div className="app-content chat-home-page">
                <div style={{
                    display: 'flex',
                    flex: 1,
                    minHeight: 0,
                    minWidth: 0,
                    overflow: 'hidden',
                    background: 'var(--chat-bg)',
                    color: 'var(--text)',
                }}>
                    {sidebarOpen && (
                        <aside style={{
                            width: 280,
                            minWidth: 280,
                            background: 'var(--surface)',
                            borderRight: '1px solid var(--border)',
                            display: 'flex',
                            flexDirection: 'column',
                            minHeight: 0,
                        }}>
                            <div style={{padding: '4px 16px 3px', borderBottom: '1px solid var(--border)'}}>
                                <button
                                    onClick={createNewSession}
                                    style={{
                                        width: '100%', padding: '10px 16px',
                                        background: 'transparent',
                                        border: '1.5px dashed var(--border-2)',
                                        borderRadius: 8,
                                        color: 'var(--text-2)',
                                        justifyContent: 'center',
                                        fontSize: 13.5, fontWeight: 500, cursor: 'pointer',
                                        display: 'flex', alignItems: 'center', gap: 8,
                                    }}
                                >
                                    <span style={{fontSize: 14, fontWeight: 400}}><i
                                        className="bi bi-pencil-square"></i></span>开启新对话
                                </button>
                            </div>

                            <div style={{
                                padding: '10px 16px 6px',
                                fontSize: 11,
                                fontWeight: 500,
                                letterSpacing: '0.08em',
                                textTransform: 'uppercase',
                                color: 'var(--text-1)',
                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                            }}>
                                <span>对话历史</span>
                                {sessions.length > 0 && (
                                    <button
                                        onClick={(e) => {
                                            e.stopPropagation();
                                            if (!confirm('确定要删除所有对话历史吗？此操作不可恢复。')) return;
                                            fetch(`${assistantApiBase}/sessions`, {
                                                method: 'DELETE',
                                                headers: {...getAuthHeaders()},
                                            }).then(() => {
                                                // 同步终止所有进行中的后台任务并清理本地状态
                                                Object.values(runsRef.current).forEach(r => {
                                                    cancelRunById(r);
                                                    r.finished = true;
                                                });
                                                runsRef.current = {};
                                                setActiveRunBySession({});
                                                messagesCacheRef.current = {};
                                                setSessions([]);
                                                setCurrentSessionId(null);
                                                setMessages([]);
                                            }).catch(err => {
                                                console.error('delete all sessions:', err);
                                            });
                                        }}
                                        style={{
                                            background: 'none', border: 'none', cursor: 'pointer',
                                            color: 'var(--text-3)', fontSize: 12, padding: '2px 6px',
                                            lineHeight: 1, borderRadius: 4, transition: 'color 0.15s',
                                        }}
                                        onMouseEnter={e => {e.currentTarget.style.color = '#ef4444'; e.currentTarget.style.background = 'rgba(239,68,68,0.1)'}}
                                        onMouseLeave={e => {e.currentTarget.style.color = 'var(--text-3)'; e.currentTarget.style.background = 'none'}}
                                        title="删除所有对话"
                                    ><i className="bi bi-trash-fill"/> 全部删除</button>
                                )}
                            </div>

                            <div ref={sessionsRef} style={{flex: 1, overflowY: 'auto', padding: '0 8px'}}>
                                {sessions.length === 0 && !loadingSessions && (
                                    <div style={{
                                        padding: '20px 16px',
                                        fontSize: 13,
                                        color: 'var(--text-3)',
                                        textAlign: 'center'
                                    }}>
                                        暂无对话记录
                                    </div>
                                )}
                                {sessions.map((session) => (
                                    <div
                                        key={session.id}
                                        onClick={() => setCurrentSessionId(session.id)}
                                        style={{
                                            padding: '10px 12px', borderRadius: 8, cursor: 'pointer',
                                            marginBottom: 2, display: 'flex', alignItems: 'center', gap: 8,
                                            background: session.id === currentSessionId ? 'rgba(29, 78, 216, 0.12)' : 'transparent',
                                            borderLeft: session.id === currentSessionId ? '3px solid #1d4ed8' : '3px solid transparent',
                                            position: 'relative',
                                        }}
                                    >
                                        {activeRunBySession[session.id] && (
                                            <i className="bi bi-arrow-repeat"
                                               title="正在生成回答"
                                               style={{color: '#6366f1', fontSize: 13, flexShrink: 0, animation: 'spin 0.8s linear infinite'}}/>
                                        )}
                                        <div style={{flex: 1, minWidth: 0}}>
                                            <div style={{
                                                fontSize: 13, fontWeight: 400,
                                                color: session.id === currentSessionId ? 'var(--text)' : 'var(--text-2)',
                                                whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis',
                                            }}>
                                                {session.title}
                                            </div>
                                            <div style={{
                                                fontSize: 11, color: 'var(--text-3)', marginTop: 2,
                                                display: 'flex', alignItems: 'center', gap: 6,
                                            }}>
                                                <span>{(session.updated_at || session.created_at) ? new Date(session.updated_at || session.created_at).toLocaleDateString('zh-CN') : ''}</span>
                                            </div>
                                        </div>
                                        <button
                                            onClick={(e) => {
                                                e.stopPropagation();
                                                deleteSession(session.id);
                                            }}
                                            style={{
                                                background: 'none', border: 'none', cursor: 'pointer',
                                                color: 'var(--text-3)', fontSize: 14, padding: '2px 4px',
                                                lineHeight: 1, transition: 'color 0.15s',
                                            }}
                                            onMouseEnter={e => e.currentTarget.style.color = '#ef4444'}
                                            onMouseLeave={e => e.currentTarget.style.color = 'var(--text-3)'}
                                            title="删除"
                                        ><i className="bi bi-trash-fill"/></button>
                                    </div>
                                ))}
                                {loadingSessions && (
                                    <div style={{
                                        padding: '12px 16px',
                                        textAlign: 'center',
                                        fontSize: 12,
                                        color: 'var(--text-3)'
                                    }}>
                                        加载中...
                                    </div>
                                )}
                                {!hasMoreSessions && sessions.length > 0 && (
                                    <div style={{
                                        padding: '12px 16px',
                                        textAlign: 'center',
                                        fontSize: 12,
                                        color: 'var(--text-3)'
                                    }}>
                                        已显示全部对话
                                    </div>
                                )}
                                <div ref={sentinelRef} style={{height: 1}}/>
                            </div>
                        </aside>
                    )}

                    <main className="chat-main-panel" style={{flex: 1, display: 'flex', flexDirection: 'column', minWidth: 0}}>
                        <header style={{
                            height: 48, minHeight: 48, display: 'flex', alignItems: 'center',
                            justifyContent: 'space-between', padding: '0 20px',
                            borderBottom: '1px solid var(--border)',
                            background: 'var(--surface)',
                        }}>
                            <div style={{display: 'flex', alignItems: 'center', gap: 10}}>
                                <button
                                    onClick={() => setSidebarOpen(o => !o)}
                                    style={{
                                        background: 'none', border: 'none', cursor: 'pointer',
                                        color: 'var(--text-2)', fontSize: 14, padding: 2,
                                        display: 'flex', alignItems: 'center',
                                    }}
                                    title={sidebarOpen ? '收起侧栏' : '展开侧栏'}
                                >
                                    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor"
                                         strokeWidth="1.8">
                                        {sidebarOpen
                                            ? <>
                                                <rect x="3" y="3" width="18" height="18" rx="2"/>
                                                <line x1="9" y1="3" x2="9" y2="21"/>
                                            </>
                                            : <>
                                                <rect x="3" y="3" width="18" height="18" rx="2"/>
                                                <line x1="15" y1="3" x2="15" y2="21"/>
                                            </>
                                        }
                                    </svg>
                                </button>
                                {!sidebarOpen && (
                                    <button
                                        onClick={createNewSession}
                                        style={{
                                            background: 'none', border: 'none', cursor: 'pointer',
                                            color: 'var(--text-2)', fontSize: 18, padding: 4,
                                            display: 'flex', alignItems: 'center',
                                        }}
                                        title="新建对话"
                                    >
                                        <svg width="18" height="18" viewBox="0 0 24 24" fill="none"
                                             stroke="currentColor" strokeWidth="1.8">
                                            <line x1="12" y1="5" x2="12" y2="19"/>
                                            <line x1="5" y1="12" x2="19" y2="12"/>
                                        </svg>
                                    </button>
                                )}
                                <span title={tooltipTitle} style={{
                                    fontWeight: 600,
                                    fontSize: 15,
                                    color: 'var(--text)',
                                    overflow: 'hidden',
                                    textOverflow: 'ellipsis',
                                    whiteSpace: 'nowrap',
                                    flex: 1,
                                    minWidth: 0
                                }}>
                                    {activeTitle}
                                </span>
                            </div>
                        </header>

                        <div ref={chatAreaRef} className="skill-dev-messages" style={{maxWidth: 800, margin: '0 auto', width: '100%'}}>
                                {messages.length > 0 ? (
                                    messages.map((msg, i) => (
                                        <div key={msg.id}
                                            className={`skill-dev-message ${msg.role === 'user' ? 'user-message' : 'assistant-message'}`}>
                                            {msg.role === 'user' ? (
                                                <div className="message-content">
                                                    <div className="message-text">{msg.content}</div>
                                                    <div className="message-time">{formatMsgTime(msg.created_at)}</div>
                                                </div>
                                            ) : (
                                                <>
                                                    <div className="message-avatar" style={{marginTop: 0}}>{aiAvatarSrc
                                                        ? <img src={aiAvatarSrc} alt="AI" style={{width: '100%', height: '100%', objectFit: 'cover', borderRadius: '50%'}}/>
                                                        : <span className="ai-avatar-emoji" aria-hidden="true">🤖</span>}</div>
                                                    <div style={{flex: 1, minWidth: 0, width: '100%', display: 'flex', flexDirection: 'column', gap: 0}}>
                                                        {msg.sql_query && (
                                                            <ThinkingBlock
                                                                thought={msg.thought}
                                                                sql={msg.sql_query}
                                                                result={msg.result}
                                                                error={msg.content === '查询失败' ? msg.thought : null}
                                                                streamingThought={msg._streamingThought}
                                                                toolCalls={msg.toolCalls}
                                                            />
                                                        )}
                                                        {msg._streamingThought && (!msg._blocks || msg._blocks.length === 0) && !msg.content && (
                                                            <div className="typing-indicator">
                                                                <span></span>
                                                                <span></span>
                                                                <span></span>
                                                            </div>
                                                        )}
                                                        {msg._pendingOp && !msg._thinkingDone && (() => {
                                                            const op = msg._pendingOp;
                                                            const s = op.status || 'pending';
                                                            const borderColor = s === 'executed' ? '#22c55e' : s === 'failed' ? '#ef4444' : s === 'cancelled' ? '#94a3b8' : '#f59e0b40';
                                                            const labelColor = s === 'executed' ? '#22c55e' : s === 'failed' ? '#ef4444' : s === 'cancelled' ? '#94a3b8' : '#f59e0b';
                                                            const bgColor = s === 'executed' ? '#22c55e06' : s === 'failed' ? '#ef444406' : s === 'cancelled' ? '#94a3b806' : '#f59e0b06';
                                                            const labelIcon = s === 'executed' ? (
                                                                <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="#22c55e" strokeWidth="2"><polyline points="20 6 9 17 4 12"/></svg>
                                                            ) : s === 'cancelled' ? (
                                                                <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="#94a3b8" strokeWidth="2"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg>
                                                            ) : (
                                                                <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="#f59e0b" strokeWidth="2"><circle cx="12" cy="12" r="10"/><line x1="12" y1="8" x2="12" y2="12"/><line x1="12" y1="16" x2="12.01" y2="16"/></svg>
                                                            );
                                                            const labelText = s === 'executed' ? '已确认执行' : s === 'failed' ? '执行失败' : s === 'cancelled' ? '已取消' : '操作确认';
                                                            return (
                                                                <div style={{
                                                                    marginTop: 8,
                                                                    border: '1.5px solid ' + borderColor,
                                                                    borderRadius: 10,
                                                                    background: bgColor,
                                                                    padding: 14,
                                                                }}>
                                                                    <div style={{fontSize: 13, fontWeight: 600, color: labelColor, marginBottom: 10, display: 'flex', alignItems: 'center', gap: 6}}>
                                                                        {labelIcon}
                                                                        {labelText}
                                                                    </div>
                                                                    <table style={{width: '100%', borderCollapse: 'collapse', fontSize: 13}}>
                                                                        <tbody>
                                                                        <tr>
                                                                            <td style={{color: 'var(--text-3)', padding: '3px 12px 3px 0', whiteSpace: 'nowrap'}}>操作</td>
                                                                            <td style={{color: 'var(--text)', padding: '3px 0'}}>{op.api_name}</td>
                                                                        </tr>
                                                                        <tr>
                                                                            <td style={{color: 'var(--text-3)', padding: '3px 12px 3px 0', whiteSpace: 'nowrap'}}>请求</td>
                                                                            <td style={{padding: '3px 0'}}>
                                                                                <span style={{
                                                                                    display: 'inline-block', padding: '1px 7px', borderRadius: 4,
                                                                                    fontSize: 11, fontWeight: 600,
                                                                                    background: op.method === 'DELETE' ? '#ef444420' : op.method === 'PUT' ? '#6366f120' : '#10b98120',
                                                                                    color: op.method === 'DELETE' ? '#ef4444' : op.method === 'PUT' ? '#6366f1' : '#10b981',
                                                                                }}>{op.method}</span>
                                                                                <span style={{marginLeft: 8, fontFamily: 'monospace', fontSize: 12, color: 'var(--text-2)'}}>{op.path}</span>
                                                                            </td>
                                                                        </tr>
                                                                        {op.params && Object.keys(op.params).length > 0 && (
                                                                            <tr>
                                                                                <td style={{color: 'var(--text-3)', padding: '3px 12px 3px 0', whiteSpace: 'nowrap', verticalAlign: 'top'}}>参数</td>
                                                                                <td style={{padding: '3px 0'}}>
                                                                                    <pre style={{margin: 0, fontSize: 11, lineHeight: 1.4, color: 'var(--text-2)'}}>{JSON.stringify(op.params, null, 2)}</pre>
                                                                                </td>
                                                                            </tr>
                                                                        )}
                                                                        </tbody>
                                                                    </table>
                                                                     <div style={{display: 'flex', gap: 8, marginTop: 12}}>
                                                                        {s === 'pending' && msg._executing ? (
                                                                            <div style={{display: 'flex', alignItems: 'center', gap: 8, color: '#6366f1', fontSize: 13}}>
                                                                                <div className="chat-spinner" style={{width: 14, height: 14}}/>
                                                                                执行中...
                                                                            </div>
                                                                        ) : s === 'pending' && op._fromHistory ? (
                                                                            <div style={{display: 'flex', gap: 8, fontSize: 12, color: '#94a3b8'}}>
                                                                                <span style={{padding: '5px 16px', opacity: 0.5}}><i className="bi bi-check-lg"/> 确认执行</span>
                                                                                <span style={{padding: '5px 16px', opacity: 0.5}}>取消</span>
                                                                            </div>
                                                                        ) : s === 'pending' ? (
                                                                            <>
                                                                                <button className="btn btn-primary" type="button"
                                                                                        onClick={async () => {
                                                                                            const sid = currentSessionIdRef.current;
                                                                                            const cached = [...(messagesCacheRef.current[sid] || [])];
                                                                                            const idx = cached.findIndex(m => m._pendingOp && m._pendingOp.message_id === op.message_id);
                                                                                            if (idx === -1) return;
                                                                                            cached[idx] = {...cached[idx], _executing: true};
                                                                                            messagesCacheRef.current[sid] = cached;
                                                                                            if (currentSessionIdRef.current === sid) setMessages(cached);

                                                                                            try {
                                                                                                const res = await fetch(`${assistantApiBase}/execute-operation`, {
                                                                                                    method: 'POST',
                                                                                                    headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
                                                                                                    body: JSON.stringify({message_id: op.message_id}),
                                                                                                });
                                                                                                const cached2 = [...(messagesCacheRef.current[sid] || [])];
                                                                                                const idx2 = cached2.findIndex(m => m._pendingOp && m._pendingOp.message_id === op.message_id);
                                                                                                if (idx2 === -1) return;
                                                                if (res.ok) {
                                                                    const fetchResult = await res.json();
                                                                    cached2[idx2] = {...cached2[idx2], content: fetchResult.result || '✅ 操作执行成功', _executing: false};
                                                                    cached2[idx2]._pendingOp.status = 'executed';
                                                                                                } else {
                                                                                                    const errText = await res.text();
                                                                                                    cached2[idx2] = {...cached2[idx2], content: '❌ 执行失败: ' + errText, _executing: false};
                                                                                                    cached2[idx2]._pendingOp.status = 'failed';
                                                                                                }
                                                                                                messagesCacheRef.current[sid] = cached2;
                                                                                                if (currentSessionIdRef.current === sid) setMessages(cached2);
                                                                                            } catch (err) {
                                                                                                const cached3 = [...(messagesCacheRef.current[sid] || [])];
                                                                                                const idx3 = cached3.findIndex(m => m._pendingOp && m._pendingOp.message_id === op.message_id);
                                                                                                if (idx3 !== -1) {
                                                                                                    cached3[idx3] = {...cached3[idx3], content: '❌ 执行失败: ' + err.message, _executing: false};
                                                                                                    cached3[idx3]._pendingOp.status = 'failed';
                                                                                                    messagesCacheRef.current[sid] = cached3;
                                                                                                    if (currentSessionIdRef.current === sid) setMessages(cached3);
                                                                                                }
                                                                                            }
                                                                                        }}
                                                                                        style={{padding: '5px 16px', fontSize: 13}}>
                                                                                    <i className="bi bi-check-lg"/> 确认执行
                                                                                </button>
                                                                                <button className="btn btn-default" type="button"
                                                                                        onClick={async () => {
                                                                                            const sid = currentSessionIdRef.current;
                                                                                            try {
                                                                                                await fetch(`${assistantApiBase}/cancel-operation`, {
                                                                                                    method: 'POST',
                                                                                                    headers: {'Content-Type': 'application/json', ...getAuthHeaders()},
                                                                                                    body: JSON.stringify({message_id: op.message_id}),
                                                                                                });
                                                                                            } catch {}
                                                                                            const cached = [...(messagesCacheRef.current[sid] || [])];
                                                                                            const idx = cached.findIndex(m => m._pendingOp && m._pendingOp.message_id === op.message_id);
                                                                                            if (idx === -1) return;
                                                                                            cached[idx] = {...cached[idx], content: '操作已取消', _executing: false};
                                                                                            cached[idx]._pendingOp.status = 'cancelled';
                                                                                            messagesCacheRef.current[sid] = cached;
                                                                                            if (currentSessionIdRef.current === sid) setMessages(cached);
                                                                                        }}
                                                                                        style={{padding: '5px 16px', fontSize: 13}}>
                                                                                    取消
                                                                                </button>
                                                                            </>
                                                                        ) : null}
                                                                    </div>
                                                                </div>
                                                            );
                                                        })()}
                                                        {msg.impactLinks && (
                                                            <ImpactChainView links={msg.impactLinks} data={msg.result}/>
                                                        )}

                                                        {msg._summarizing && (
                                                            <div style={{display: 'flex', alignItems: 'center', gap: 6, padding: '8px 0'}}>
                                                                <div className="typing-indicator" style={{display: 'inline-flex'}}>
                                                                    <span></span>
                                                                    <span></span>
                                                                    <span></span>
                                                                </div>
                                                                <span style={{fontSize: 13, color: 'var(--text-3)'}}>正在生成总结...</span>
                                                            </div>
                                                        )}
                                                        {msg._waitingResult && !msg._summarizing && (
                                                            <div style={{display: 'flex', alignItems: 'center', gap: 8, padding: '12px 0'}}>
                                                                <div className="chat-spinner"/>
                                                                <span style={{fontSize: 13, color: 'var(--text-3)'}}>正在执行查询...</span>
                                                            </div>
                                                        )}
                                                        {msg._waitingParams && (
                                                            <div style={{display: 'flex', alignItems: 'center', gap: 8, padding: '12px 0'}}>
                                                                <div className="chat-spinner"/>
                                                                <span style={{fontSize: 13, color: 'var(--text-3)'}}>⏳ 等待参数输入...</span>
                                                            </div>
                                                        )}
                                                        {msg._thinkingDone && !msg.content && (
                                                            <div style={{display: 'flex', alignItems: 'center', gap: 8, padding: '12px 0'}}>
                                                                <div className="chat-spinner"/>
                                                                <span style={{fontSize: 13, color: 'var(--text-3)'}}>思考完成，正在执行...</span>
                                                            </div>
                                                        )}
                                                        {Array.isArray(msg._blocks) && msg._blocks.length > 0 ? (
                                                            <div className="assistant-content-wrap">
                                                                <div className={`assistant-content${msg.impactLinks ? ' impact-analysis-content' : ''}`}>
                                                                    {msg._blocks.map((b, bi) => {
                                                                        if (b.type === 'tool_call') {
                                                                            const isRunning = Boolean(msg._streamingThought && bi === msg._blocks.length - 1);
                                                                            return <SingleToolCallItem key={bi} tc={b.data} isRunning={isRunning} />;
                                                                        }
                                                                        if (b.type === 'dedup_review') {
                                                                            return <DedupReviewNotice key={bi} review={b.data}/>;
                                                                        }
                                                                        return <MarkdownContent key={bi} content={b.text} />;
                                                                    })}
                                                                </div>
                                                                {/* 兜底：历史消息未带 blocks 结构时，仍展示复核提醒 */}
                                                                {(!Array.isArray(msg._blocks) || !msg._blocks.some(b => b.type === 'dedup_review')) &&
                                                                    Array.isArray(msg._dupReviews) &&
                                                                    msg._dupReviews.map((r, i) => <DedupReviewNotice key={`dr-${i}`} review={r}/>)}
                                                            </div>
                                                        ) : (msg.content && msg.content !== '查询完成' && (!msg._pendingOp || msg._pendingOp.status !== 'pending')) ? (
                                                            <div className="assistant-content-wrap">
                                                                <div
                                                                    className={`assistant-content${msg.impactLinks ? ' impact-analysis-content' : ''}`}>
                                                                    <MarkdownContent content={msg.content} />
                                                                </div>
                                                            </div>
                                                        ) : null}
                                                        {!msg.result && !msg.thought && !msg._streamingThought && (!msg.content || msg.content === '查询完成') && (!msg._blocks || msg._blocks.length === 0) && (
                                                            <div className="message-text">{msg.content || ''}</div>
                                                        )}
                                                        <div className="message-time">{formatMsgTime(msg.created_at)}</div>
                                                    </div>
                                                </>
                                            )}
                                        </div>
                                    ))
                                ) : (
                                    <div style={{textAlign: 'center', padding: '60px 0 30px'}}>
                                    <div style={{
                                        width: 56, height: 56,
                                        background: 'rgba(99, 102, 241, 0.14)',
                                        borderRadius: 16, margin: '0 auto 24px',
                                        display: 'flex', alignItems: 'center', justifyContent: 'center',
                                        boxShadow: '0 8px 32px rgba(99, 102, 241, 0.3)',
                                        overflow: 'hidden', position: 'relative',
                                    }}>
                                        {aiAvatarSrc ? (
                                            <>
                                            <img src={aiAvatarSrc} alt="AI" style={{
                                                width: '100%', height: '100%', objectFit: 'cover',
                                                opacity: 0.9, filter: 'blur(0.3px) brightness(1.02)',
                                            }}/>
                                            <div style={{
                                                position: 'absolute', inset: 0,
                                                background: 'linear-gradient(135deg, rgba(255,255,255,0.18) 0%, rgba(99,102,241,0.12) 100%)',
                                            }}/>
                                            </>
                                        ) : (
                                            <span className="ai-avatar-emoji-hero" aria-hidden="true">🤖</span>
                                        )}
                                    </div>
                                        <h1 style={{
                                            fontSize: 24,
                                            fontWeight: 700,
                                            marginBottom: 8,
                                            color: 'var(--text)'
                                        }}>
                                            CMDB 查询助手
                                        </h1>
                                        <p style={{
                                            color: 'var(--text-3)',
                                            fontSize: 14,
                                            maxWidth: 480,
                                            margin: '0 auto',
                                            lineHeight: 1.7
                                        }}>
                                            输入自然语言查询平台配置项、模型数据、模型关系、拓扑等<br/>
                                        </p>
                                    </div>
                                )}

                        </div>

                        <div style={{
                            padding: '8px 24px 12px',
                            background: 'linear-gradient(to top, var(--surface) 60%, transparent)'
                        }}>
                            <div style={{maxWidth: 800, margin: '0 auto'}}>
                                <div style={{
                                    display: 'flex', flexDirection: 'column',
                                    background: 'var(--surface)',
                                    border: '1.5px solid var(--border)',
                                    borderRadius: 16, padding: 6,
                                }}>
                                    <div style={{display: 'flex', alignItems: 'flex-end'}}>
                                        <textarea
                                            ref={textareaRef}
                                            value={input}
                                            onChange={(e) => setInput(e.target.value)}
                                            onKeyDown={handleKeyDown}
                                            rows={2}
                                            className="chat-input-left"
                                            placeholder={queryMode === 'impact' ? '输入自然语言查询平台配置项、模型数据、模型关系、拓扑...' : '输入自然语言查询平台配置项、模型数据、模型关系、拓扑...'}
                                            style={{
                                                flex: 1, background: 'transparent', border: 'none', outline: 'none',
                                                color: 'var(--text)', textAlign: 'left',
                                                fontSize: 14.5, lineHeight: 1.6, padding: '10px 14px 6px',
                                                resize: 'none', fontFamily: 'inherit', overflowY: 'auto',
                                            }}
                                        />
                                    </div>
                                    <div style={{display: 'flex', gap: 4, padding: '2px 2px 2px 14px', alignItems: 'center'}}>
                                        <div style={{flex: 1}}/>
                                        {currentRunBusy ? (
                                            <button
                                                onClick={handleStop}
                                                title="终止任务"
                                                style={{
                                                    width: 32, height: 32, borderRadius: 8,
                                                    background: '#ef4444', border: 'none', color: '#fff',
                                                    cursor: 'pointer', display: 'flex', alignItems: 'center',
                                                    justifyContent: 'center', fontSize: 14, fontWeight: 600,
                                                    flexShrink: 0,
                                                }}
                                            >
                                                <svg width="14" height="14" viewBox="0 0 16 16" fill="currentColor">
                                                    <rect x="3" y="3" width="10" height="10" rx="2"/>
                                                </svg>
                                            </button>
                                        ) : (
                                            <button
                                                onClick={sendMessage}
                                                disabled={!input.trim()}
                                                style={{
                                                    width: 32, height: 32, borderRadius: 8,
                                                    background: input.trim() ? '#6366f1' : 'var(--surface-2)',
                                                    border: 'none',
                                                    color: input.trim() ? '#fff' : 'var(--text-3)',
                                                    cursor: input.trim() ? 'pointer' : 'not-allowed',
                                                    display: 'flex', alignItems: 'center', justifyContent: 'center',
                                                    fontSize: 14, fontWeight: 600, flexShrink: 0,
                                                }}
                                            >
                                                <svg width="16" height="16" viewBox="0 0 24 24" fill="none"
                                                     stroke="currentColor" strokeWidth="2.2">
                                                    <line x1="22" y1="2" x2="11" y2="13"/>
                                                    <polygon points="22 2 15 22 11 13 2 9 22 2"/>
                                                </svg>
                                            </button>
                                        )}
                                    </div>
                                </div>

                            </div>
                        </div>



                    </main>
                </div>

            </div>
        </div>
    );
}
