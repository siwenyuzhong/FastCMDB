import React, { useEffect, useRef, useState, useCallback } from 'react';
import { Terminal } from 'xterm';
import { FitAddon } from 'xterm-addon-fit';
import { createSSHShell } from './sshSocket';
import 'xterm/css/xterm.css';
import {getStoredAuthToken} from '../api';

const DEBOUNCE_MS = 600;

const DANGEROUS_COMMANDS_INFO = {
    'rm': '删除文件/目录，此操作不可恢复',
    'dd': '直接写入磁盘，可导致数据完全丢失',
    'mkfs': '格式化磁盘，将清除所有数据',
    'fdisk': '分区工具，误操作会导致数据丢失',
    'shutdown': '关闭系统',
    'reboot': '重启系统',
    'init': '改变系统运行级别',
    'kill': '终止进程，可能导致系统不稳定',
    'killall': '终止所有指定进程',
    'chmod': '改变文件权限',
    'chown': '改变文件所有者',
    'mv': '移动/重命名文件',
    'cp': '复制文件',
};

export default function SSHTerminal({ host, apiBase, onClose, user }) {
    const containerRef = useRef(null);
    const socketRef = useRef(null);
    const termRef = useRef(null);
    const lineBufferRef = useRef('');
    const suggestTimerRef = useRef(null);
    const showSuggestRef = useRef(false);
    const suggestionsRef = useRef([]);
    const blacklistRef = useRef([]);
    const pendingFlagRef = useRef(false);

    const [suggestions, setSuggestions] = useState([]);
    const [showSuggest, setShowSuggest] = useState(false);
    const [pendingWarning, setPendingWarning] = useState(null);

    useEffect(() => {
        showSuggestRef.current = showSuggest;
    }, [showSuggest]);

    useEffect(() => {
        suggestionsRef.current = suggestions;
    }, [suggestions]);

    useEffect(() => {
        // 命令黑名单由后端在每次命令执行时从 Redis 实时读取
        // 前端不需要加载黑名单，因为所有检查都在后端完成
    }, [apiBase]);

    const fetchSuggestions = useCallback(async (input) => {
        if (!input.trim()) {
            setSuggestions([]);
            setShowSuggest(false);
            return;
        }
        try {
            const resp = await fetch(`${apiBase}/api/ai/command-suggest`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', ...(getStoredAuthToken() ? {'Authorization': `Bearer ${getStoredAuthToken()}`} : {}) },
                body: JSON.stringify({
                    current_input: input,
                    host_info: { os_type: 'Linux' },
                }),
            });
            const data = await resp.json();
            if (data.suggestions && data.suggestions.length > 0) {
                setSuggestions(data.suggestions);
                setShowSuggest(true);
            } else {
                setSuggestions([]);
                setShowSuggest(false);
            }
        } catch {
            setSuggestions([]);
            setShowSuggest(false);
        }
    }, [apiBase]);

    const acceptSuggestion = useCallback((cmd) => {
        const socket = socketRef.current;
        if (!socket) return;
        socket.emit('ssh_data', { data: '\x15' + cmd });
        lineBufferRef.current = cmd;
        setShowSuggest(false);
    }, []);

    useEffect(() => {
        const term = new Terminal({
            cursorBlink: true,
            cursorStyle: 'block',
            fontSize: 14,
            fontFamily: "'JetBrains Mono', 'Fira Code', 'SF Mono', monospace",
            theme: {
                background: '#0d1117',
                foreground: '#e6edf3',
                cursor: '#e6edf3',
                selectionBackground: '#264f78',
                black: '#484f58',
                red: '#ff7b72',
                green: '#3fb950',
                yellow: '#d29922',
                blue: '#58a6ff',
                magenta: '#bc8cff',
                cyan: '#39c5cf',
                white: '#b1bac4',
                brightBlack: '#6e7681',
                brightRed: '#ffa198',
                brightGreen: '#56d364',
                brightYellow: '#e3b341',
                brightBlue: '#79c0ff',
                brightMagenta: '#d2a8ff',
                brightCyan: '#56d4dd',
                brightWhite: '#f0f6fc',
            },
            allowTransparency: true,
        });

        const fitAddon = new FitAddon();
        term.loadAddon(fitAddon);

        term.open(containerRef.current);
        fitAddon.fit();

        const socket = createSSHShell(apiBase, getStoredAuthToken());

        socket.on('connect', () => {
            socket.emit('ssh_connect', {
                host_id: host.id,
                platform_user: user?.username || '',
                token: getStoredAuthToken(),
            });
        });

        socket.on('ssh_connected', (msg) => {
            term.write(`\r\n\x1b[32m${msg.message}\x1b[0m\r\n`);
        });

        socket.on('ssh_output', (msg) => {
            term.write(msg.data);
        });

        socket.on('ssh_error', (msg) => {
            term.write(`\r\n\x1b[31m${msg.message}\x1b[0m\r\n`);
        });

        socket.on('ssh_blacklist_warning', (msg) => {
            setPendingWarning({
                command: msg.command,
                fullCommand: msg.full_command || msg.command,
                info: msg.info || '',
            });
            pendingFlagRef.current = true;
        });

        socket.on('ssh_suggestion', (cmds) => {
            if (!Array.isArray(cmds) || cmds.length === 0) return;
            const lines = cmds.map((c, i) =>
                `\x1b[36m${i + 1}. ${c.cmd}\x1b[0m  \x1b[90m# ${c.desc}\x1b[0m`
            );
            term.write('\r\n\x1b[33m══════ 常用命令提示 ══════\x1b[0m\r\n');
            term.write(lines.join('\r\n'));
            term.write('\r\n\x1b[33m════════════════════════\x1b[0m\r\n');
        });

        socket.on('disconnect', () => {
            term.write('\r\n\x1b[33m连接已断开\x1b[0m\r\n');
        });

        term.onData((data) => {
            // 弹窗确认中，仅响应 Ctrl+C 取消
            if (pendingFlagRef.current) {
                if (data === '\x03' || data === '\x04') {
                    socket.emit('ssh_cancel_command');
                    term.write('\r\n\x1b[33m^C\x1b[0m\r\n');
                    pendingFlagRef.current = false;
                    setPendingWarning(null);
                    lineBufferRef.current = '';
                    setShowSuggest(false);
                }
                return;
            }

            const buf = lineBufferRef.current;

            if (data === '\r') {
                socket.emit('ssh_data', { data });
                lineBufferRef.current = '';
                setShowSuggest(false);
                return;
            }

            socket.emit('ssh_data', { data });

            if (data === '\x7f') {
                lineBufferRef.current = buf.slice(0, -1);
            } else if (data === '\x03' || data === '\x04') {
                lineBufferRef.current = '';
                setShowSuggest(false);
            } else if (data.charCodeAt(0) >= 0x20 && data.charCodeAt(0) <= 0x7e) {
                lineBufferRef.current = buf + data;
            }

            if (suggestTimerRef.current) clearTimeout(suggestTimerRef.current);
            if (data === ' ') {
                fetchSuggestions(lineBufferRef.current);
            } else {
                suggestTimerRef.current = setTimeout(() => {
                    fetchSuggestions(lineBufferRef.current);
                }, DEBOUNCE_MS);
            }
        });

        const handleResize = () => {
            fitAddon.fit();
            socket.emit('ssh_resize', {
                cols: term.cols,
                rows: term.rows,
            });
        };

        const resizeObserver = new ResizeObserver(() => {
            handleResize();
        });
        resizeObserver.observe(containerRef.current);

        window.addEventListener('resize', handleResize);

        termRef.current = term;
        socketRef.current = socket;

        return () => {
            if (suggestTimerRef.current) clearTimeout(suggestTimerRef.current);
            resizeObserver.disconnect();
            window.removeEventListener('resize', handleResize);
            socket.disconnect();
            term.dispose();
        };
    }, [host.id, apiBase, fetchSuggestions, acceptSuggestion]);

    return (
        <div style={{ position: 'relative', width: '100%', height: '100%', display: 'flex', flexDirection: 'column' }}>
            <div ref={containerRef} style={{
                flex: 1,
                background: '#0d1117',
                borderRadius: 6,
                overflow: 'hidden',
                minHeight: 0,
            }} />
            {showSuggest && suggestions.length > 0 && (
                <div style={{
                    background: '#161b22',
                    borderTop: '1px solid #30363d',
                    padding: '6px 10px',
                    display: 'flex',
                    alignItems: 'center',
                    gap: 8,
                    flexWrap: 'wrap',
                }}>
                    <span style={{color: '#8b949e', fontSize: 12, whiteSpace: 'nowrap'}}>AI提示：</span>
                    {suggestions.map((s, i) => (
                        <span
                            key={i}
                            onClick={() => acceptSuggestion(s)}
                            style={{
                                display: 'inline-block',
                                background: i === 0 ? '#1f6feb' : '#21262d',
                                border: '1px solid #30363d',
                                borderRadius: 4,
                                padding: '3px 10px',
                                color: '#e6edf3',
                                cursor: 'pointer',
                                fontSize: 13,
                                fontFamily: "'JetBrains Mono', monospace",
                                whiteSpace: 'nowrap',
                            }}
                        >
                            {s}
                        </span>
                    ))}
                </div>
            )}

            {pendingWarning && (
                <div style={{
                    position: 'absolute',
                    top: 0,
                    left: 0,
                    right: 0,
                    bottom: 0,
                    background: 'rgba(0, 0, 0, 0.7)',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    zIndex: 1000,
                }}>
                    <div style={{
                        background: '#1e1e2e',
                        border: '1px solid #ef4444',
                        borderRadius: 8,
                        padding: '20px 24px',
                        maxWidth: 420,
                        width: '90%',
                        boxShadow: '0 8px 32px rgba(239, 68, 68, 0.3)',
                    }}>
                        <div style={{
                            display: 'flex',
                            alignItems: 'center',
                            gap: 10,
                            marginBottom: 16,
                        }}>
                            <div style={{
                                width: 36,
                                height: 36,
                                borderRadius: '50%',
                                background: 'rgba(239, 68, 68, 0.2)',
                                display: 'flex',
                                alignItems: 'center',
                                justifyContent: 'center',
                                fontSize: 18,
                            }}>
                                ⚠️
                            </div>
                            <div>
                                <div style={{color: '#fca5a5', fontSize: 15, fontWeight: 700}}>
                                    危险命令警告
                                </div>
                                <div style={{color: '#94a3b8', fontSize: 12}}>
                                    该命令在黑名单中，可能造成不可逆影响
                                </div>
                            </div>
                        </div>
                        
                        <div style={{
                            background: '#0d1117',
                            borderRadius: 6,
                            padding: '12px 14px',
                            marginBottom: 16,
                            border: '1px solid #30363d',
                        }}>
                            <div style={{color: '#8b949e', fontSize: 11, marginBottom: 6}}>
                                命令:
                            </div>
                            <code style={{
                                color: '#ff7b72',
                                fontSize: 14,
                                fontFamily: "'JetBrains Mono', monospace",
                                wordBreak: 'break-all',
                            }}>
                                {pendingWarning.fullCommand}
                            </code>
                            {pendingWarning.info && (
                                <div style={{color: '#d29922', fontSize: 12, marginTop: 8}}>
                                    💡 {pendingWarning.info}
                                </div>
                            )}
                        </div>
                        
                        <div style={{display: 'flex', gap: 10, justifyContent: 'flex-end'}}>
                            <button
                                onClick={() => {
                                    socketRef.current?.emit('ssh_cancel_command');
                                    pendingFlagRef.current = false;
                                    setPendingWarning(null);
                                    termRef.current?.write('\r\n\x1b[33m^C\x1b[0m\r\n');
                                    termRef.current?.focus();
                                }}
                                style={{
                                    background: 'transparent',
                                    border: '1px solid #565',
                                    borderRadius: 6,
                                    padding: '8px 18px',
                                    color: '#ccc',
                                    cursor: 'pointer',
                                    fontSize: 13,
                                }}
                            >
                                取消
                            </button>
                            <button
                                onClick={() => {
                                    socketRef.current?.emit('ssh_confirm_command', { command: pendingWarning.fullCommand });
                                    pendingFlagRef.current = false;
                                    setPendingWarning(null);
                                }}
                                style={{
                                    background: '#ef4444',
                                    border: 'none',
                                    borderRadius: 6,
                                    padding: '8px 18px',
                                    color: '#fff',
                                    cursor: 'pointer',
                                    fontSize: 13,
                                    fontWeight: 600,
                                }}
                            >
                                确认执行
                            </button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
