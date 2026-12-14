import React, {useRef, useCallback, useMemo, useState, useEffect} from 'react';

const LINE_STYLE = {
    height: '24px',
    minHeight: '24px',
    whiteSpace: 'pre',
};

// 文本层与高亮层必须使用完全一致的字体度量，否则鼠标选中的位置会与看到的内容错位
const FONT_STACK = "'SF Mono','Fira Code','Cascadia Code','JetBrains Mono',Consolas,monospace";

const GUTTER_STYLE = {
    flexShrink: 0,
    textAlign: 'right',
    userSelect: 'none',
    background: '#0f141e',
    borderRight: '1px solid #21262d',
    minWidth: 44,
    overflow: 'hidden',
};

// 行号内容用 transform 平移，与文本层保持同一套滚动坐标
const GUTTER_INNER_STYLE = {
    padding: '12px 0',
    transformOrigin: '0 0',
    willChange: 'transform',
};

const LN_STYLE = {
    padding: '0 10px 0 6px',
    fontFamily: FONT_STACK,
    fontSize: '13px',
    lineHeight: '24px',
    height: '24px',
    color: '#484f58',
    pointerEvents: 'none',
};

function tokenizePython(line) {
    const tokens = [];
    const re = /(#[^\n]*)|(\bdef\s+\w+)|(\bclass\s+\w+)|(\b(?:and|as|assert|async|await|break|continue|del|elif|else|except|finally|for|from|global|if|import|in|is|lambda|nonlocal|not|or|pass|raise|return|try|while|with|yield|True|False|None)\b)|((["'])(?:(?!\6|\\).|\\.)*\6)|(\b\d+\.?\d*(?:[eE][+-]?\d+)?\b)|(@\w+)|(\s+)|(\S)/g;
    const clsMap = [null, 'hl-comment', 'hl-func', 'hl-class', 'hl-keyword', 'hl-string', null, 'hl-number', 'hl-decorator', null, null];
    let m;
    while ((m = re.exec(line)) !== null) {
        for (let i = 1; i < clsMap.length; i++) {
            if (m[i] !== undefined) {
                const cls = clsMap[i];
                tokens.push(cls ? {text: m[i], cls} : {text: m[i], cls: null});
                break;
            }
        }
    }
    return tokens;
}

function tokenizeShell(line) {
    const tokens = [];
    const re = /(#[^\n]*)|(\$\{?\w+\}?)|((["'])(?:(?!\4|\\).|\\.)*\4)|(\b(?:if|then|else|elif|fi|for|while|do|done|case|esac|in|function|return|exit|export|source|local|echo|printf|read|cd|mkdir|rm|cp|mv|cat|grep|sed|awk|chmod|chown|curl|wget|exec|eval|trap|select|until|continue|break)\b)|(\b\d+\b)|(\s+)|(\S)/g;
    const clsMap = [null, 'hl-comment', 'hl-variable', null, 'hl-string', 'hl-keyword', 'hl-number', null, null];
    let m;
    while ((m = re.exec(line)) !== null) {
        for (let i = 1; i < clsMap.length; i++) {
            if (m[i] !== undefined) {
                const cls = clsMap[i];
                tokens.push(cls ? {text: m[i], cls} : {text: m[i], cls: null});
                break;
            }
        }
    }
    return tokens;
}

function tokenizePowerShell(line) {
    const tokens = [];
    const re = /(#[^\n]*)|(\$[A-Za-z_][\w:]*(?:\[[^\]]*\])?)|((["'])(?:(?!\4|\\).|\\.)*\4)|(\b[A-Z][A-Za-z]+-[A-Za-z]+\b)|(\b(?:begin|break|catch|class|continue|data|define|do|dynamicparam|else|elseif|end|enum|exit|filter|finally|for|foreach|from|function|if|in|param|process|return|switch|throw|trap|try|until|using|var|while|workflow|where|select|true|false|null)\b)|(\b\d+\.?\d*\b)|(\s+)|(\S)/g;
    const clsMap = [null, 'hl-comment', 'hl-variable', null, 'hl-string', 'hl-func', 'hl-keyword', 'hl-number', null, null];
    let m;
    while ((m = re.exec(line)) !== null) {
        for (let i = 1; i < clsMap.length; i++) {
            if (m[i] !== undefined) {
                const cls = clsMap[i];
                tokens.push(cls ? {text: m[i], cls} : {text: m[i], cls: null});
                break;
            }
        }
    }
    return tokens;
}

function tokenizeBatch(line) {
    const tokens = [];
    const re = /([Rr][Ee][Mm]\b.*)|(@\S+)|(\b(?:set|if|else|for|in|do|goto|call|echo|exit|return|shift|pause|choice|cd|dir|md|mkdir|rd|rmdir|del|erase|copy|xcopy|move|ren|rename|type|find|findstr|more|sort|cls|date|time|ver|title|color|pushd|popd|start|tasklist|taskkill|assoc|ftype|path|prompt)\b)|(%[^%]+%)|((["'])(?:(?!\6|\\).|\\.)*\6)|(:[A-Za-z_]\w*)|(\b\d+\b)|(\s+)|(\S)/g;
    const clsMap = [null, 'hl-comment', null, 'hl-keyword', 'hl-variable', 'hl-string', null, 'hl-func', 'hl-number', null, null];
    let m;
    while ((m = re.exec(line)) !== null) {
        for (let i = 1; i < clsMap.length; i++) {
            if (m[i] !== undefined) {
                const cls = clsMap[i];
                tokens.push(cls ? {text: m[i], cls} : {text: m[i], cls: null});
                break;
            }
        }
    }
    return tokens;
}

function tokenizeLine(line, type) {
    if (type === 'python' || type === 'py') return tokenizePython(line);
    if (type === 'shell' || type === 'sh' || type === 'bash') return tokenizeShell(line);
    if (type === 'powershell' || type === 'ps1') return tokenizePowerShell(line);
    if (type === 'bat' || type === 'cmd') return tokenizeBatch(line);
    return [{text: line, cls: null}];
}

const TEXTAREA_STYLE = {
    display: 'block',
    padding: '12px 14px',
    fontFamily: FONT_STACK,
    fontSize: '13px',
    lineHeight: '24px',
    tabSize: 4,
    whiteSpace: 'pre',
    overflow: 'auto',
    // 关闭原生拖拽缩放：右下角的缩放手柄会吃掉鼠标拖拽，导致选中区域与预期不一致
    resize: 'none',
    border: 'none',
    outline: 'none',
    background: 'transparent',
    color: 'transparent',
    caretColor: '#e6edf3',
    position: 'absolute',
    top: 0,
    left: 0,
    right: 0,
    bottom: 0,
    zIndex: 1,
};

// 高亮层只负责裁剪，真正的文本放在内层用 transform 平移
const PRE_STYLE = {
    position: 'absolute',
    top: 0,
    left: 0,
    right: 0,
    bottom: 0,
    margin: 0,
    overflow: 'hidden',
    pointerEvents: 'none',
    border: 'none',
};

const PRE_INNER_STYLE = {
    padding: '12px 14px',
    fontFamily: FONT_STACK,
    fontSize: '13px',
    lineHeight: '24px',
    tabSize: 4,
    whiteSpace: 'pre',
    color: '#e6edf3',
    background: 'transparent',
    transformOrigin: '0 0',
    willChange: 'transform',
};

const TOKEN_RENDERERS = {
    'hl-comment': {color: '#8b949e', fontStyle: 'italic'},
    'hl-keyword': {color: '#ff7b72'},
    'hl-string': {color: '#a5d6ff'},
    'hl-number': {color: '#79c0ff'},
    'hl-func': {color: '#d2a8ff'},
    'hl-class': {color: '#ffa657'},
    'hl-decorator': {color: '#d2a8ff'},
    'hl-variable': {color: '#ffa657'},
};

function CodeEditor({value, onChange, type, placeholder, minHeight = '260px', readOnly = false}) {
    const textareaRef = useRef(null);
    const preInnerRef = useRef(null);
    const gutterInnerRef = useRef(null);
    const syncTimerRef = useRef(null);
    const [localValue, setLocalValue] = useState(value);

    const syncToParent = useCallback((val) => {
        if (syncTimerRef.current) clearTimeout(syncTimerRef.current);
        if (onChange) onChange({target: {value: val}});
    }, [onChange]);

    const scheduleSync = useCallback((val) => {
        if (syncTimerRef.current) clearTimeout(syncTimerRef.current);
        syncTimerRef.current = setTimeout(() => syncToParent(val), 300);
    }, [syncToParent]);

    useEffect(() => {
        setLocalValue(value);
    }, [value]);

    useEffect(() => {
        return () => {
            if (syncTimerRef.current) clearTimeout(syncTimerRef.current);
        };
    }, []);

    const handleChange = useCallback((e) => {
        const val = e.target.value;
        setLocalValue(val);
        scheduleSync(val);
    }, [scheduleSync]);

    const handleBlur = useCallback(() => {
        if (syncTimerRef.current) clearTimeout(syncTimerRef.current);
        if (onChange) onChange({target: {value: localValue}});
    }, [onChange, localValue]);

    // 用 transform 平移高亮层与行号层：与 textarea 的 scrollTop/scrollLeft 一一对应，
    // 不会因为两层各自的可滚动范围不同（如出现横向滚动条时）而被浏览器钳位，导致内容错位
    const syncScroll = useCallback(() => {
        const ta = textareaRef.current;
        if (!ta) return;
        const scrollTop = ta.scrollTop;
        const scrollLeft = ta.scrollLeft;
        if (preInnerRef.current) {
            preInnerRef.current.style.transform = `translate(${-scrollLeft}px, ${-scrollTop}px)`;
        }
        if (gutterInnerRef.current) {
            gutterInnerRef.current.style.transform = `translateY(${-scrollTop}px)`;
        }
    }, []);

    const lines = useMemo(() => (localValue || '').split('\n'), [localValue]);

    // 内容变化后 textarea 可能被浏览器重新钳位滚动位置，这里补一次同步
    useEffect(() => {
        syncScroll();
    }, [localValue, syncScroll]);

    const gutterLines = useMemo(() =>
        lines.map((_, i) => <div key={i} style={LN_STYLE}>{i + 1}</div>),
        [lines]
    );

    const highlightedLines = useMemo(() =>
        lines.map((line, i) => {
            const tokens = tokenizeLine(line, type);
            return (
                <div key={i} style={LINE_STYLE}>
                    {tokens.map((tok, j) => {
                        const style = TOKEN_RENDERERS[tok.cls] || null;
                        return <span key={j} style={style}>{tok.text}</span>;
                    })}
                </div>
            );
        }),
        [lines, type]
    );

    const containerStyle = useMemo(() => ({
        display: 'flex',
        flex: 1,
        minHeight,
        background: '#0d1117',
        borderRadius: '8px',
        overflow: 'hidden',
    }), [minHeight]);

    const editorStyle = useMemo(() => ({
        position: 'relative',
        flex: 1,
        overflow: 'hidden',
    }), []);

    return (
        <div style={containerStyle}>
            <div style={GUTTER_STYLE} aria-hidden="true">
                <div ref={gutterInnerRef} style={GUTTER_INNER_STYLE}>
                    {gutterLines}
                </div>
            </div>
            <div style={editorStyle}>
                <pre style={PRE_STYLE} aria-hidden="true">
                    <div ref={preInnerRef} style={PRE_INNER_STYLE}>
                        {highlightedLines}
                    </div>
                </pre>
                <textarea
                    ref={textareaRef}
                    style={{...TEXTAREA_STYLE, caretColor: readOnly ? 'transparent' : '#e6edf3'}}
                    value={localValue}
                    onChange={handleChange}
                    onBlur={handleBlur}
                    onScroll={syncScroll}
                    placeholder={placeholder}
                    spellCheck={false}
                    wrap="off"
                    readOnly={readOnly}
                />
            </div>
        </div>
    );
}

export default React.memo(CodeEditor);
