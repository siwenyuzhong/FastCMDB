import React, {useState, useEffect} from 'react';
import {getCmdbApiBase} from '../config';
import {getStoredAuthToken} from '../api';

// CommandBlacklistPanel 是命令黑名单的自管理面板（权限校验 + 增删改查）。
// 既用于独立路由页面，也用于主机管理页的弹窗（embedded 模式隐藏大标题）。
export default function CommandBlacklistPanel({embedded = false}) {
    const [cmdbBase, setCmdbBase] = useState('');
    const [configs, setConfigs] = useState([]);
    const [loading, setLoading] = useState(true);
    const [noPermission, setNoPermission] = useState(false);
    const [newItem, setNewItem] = useState('');
    const [editingIndex, setEditingIndex] = useState(-1);
    const [editValue, setEditValue] = useState('');

    useEffect(() => {
        const token = getStoredAuthToken();
        const cmdb = getCmdbApiBase();
        setCmdbBase(cmdb);
        if (!cmdb || !token) { setLoading(false); return; }
        (async () => {
            try {
                const check = await fetch(`${cmdb}/api/check-permission?resource_type=platform-config&resource_id=command_blacklist&permission=command-blacklist:read`, {
                    headers: {Authorization: `Bearer ${token}`},
                });
                const result = await check.json();
                if (!result.allowed) { setNoPermission(true); setLoading(false); return; }
                const resp = await fetch(`${cmdb}/api/platform-configs`, {
                    headers: {Authorization: `Bearer ${token}`},
                });
                if (resp.ok) {
                    const data = await resp.json();
                    setConfigs(data.items || data);
                }
            } catch (_) {
            } finally {
                setLoading(false);
            }
        })();
    }, []);

    const authHeaders = () => {
        const t = getStoredAuthToken();
        return t ? {Authorization: `Bearer ${t}`} : {};
    };

    const getConfig = (key) => configs.find(c => c.config_key === key);

    const refreshConfigs = async () => {
        const resp = await fetch(`${cmdbBase}/api/platform-configs`, {headers: authHeaders()});
        if (resp.ok) {
            const data = await resp.json();
            setConfigs(data.items || data);
        }
    };

    const parseItems = (value) => {
        if (Array.isArray(value)) return value.map(v => String(v));
        if (value === null || value === undefined || value === '') return [];
        return [String(value)];
    };

    const handleAddItem = async () => {
        const cmd = newItem.trim();
        if (!cmd) return;
        const cfg = getConfig('command_blacklist');
        try {
            if (!cfg) {
                // 配置项不存在时先创建，避免“点击添加没反应”
                const resp = await fetch(`${cmdbBase}/api/platform-configs`, {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json', ...authHeaders()},
                    body: JSON.stringify({
                        config_key: 'command_blacklist',
                        name: '命令黑名单',
                        value: [cmd],
                        category: 'terminal',
                        description: 'AI SSH 终端禁止执行的命令',
                        enabled: true,
                    }),
                });
                if (!resp.ok) {
                    const e = await resp.json().catch(() => ({}));
                    alert(e.error || '添加失败（可能缺少“平台配置”编辑权限）');
                    return;
                }
                setNewItem('');
                await refreshConfigs();
                return;
            }
            const arr = [...parseItems(cfg.value), cmd];
            const resp = await fetch(`${cmdbBase}/api/platform-configs/${cfg.id}`, {
                method: 'PUT',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({value: arr}),
            });
            if (!resp.ok) {
                const e = await resp.json().catch(() => ({}));
                alert(e.error || '添加失败（可能缺少“编辑命令黑名单”权限）');
                return;
            }
            setNewItem('');
            await refreshConfigs();
        } catch (e) {
            alert('添加失败: ' + e.message);
        }
    };

    const handleRemoveItem = async (index) => {
        const cfg = getConfig('command_blacklist');
        if (!cfg) return;
        const base = parseItems(cfg.value);
        const item = base[index];
        if (item === undefined) return;
        if (!confirm(`确定要删除命令「${item}」吗？`)) return;
        const arr = base.filter((_, i) => i !== index);
        try {
            const resp = await fetch(`${cmdbBase}/api/platform-configs/${cfg.id}`, {
                method: 'PUT',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({value: arr}),
            });
            if (!resp.ok) {
                const e = await resp.json().catch(() => ({}));
                alert(e.error || '删除失败');
                return;
            }
            await refreshConfigs();
        } catch (e) {
            alert('删除失败: ' + e.message);
        }
    };

    const handleStartEdit = (index, value) => {
        setEditingIndex(index);
        setEditValue(value);
    };

    const handleSaveEdit = async (index) => {
        const cfg = getConfig('command_blacklist');
        if (!cfg) return;
        const trimmed = editValue.trim();
        if (!trimmed) return;
        const base = parseItems(cfg.value);
        const arr = [...base];
        arr[index] = trimmed;
        try {
            const resp = await fetch(`${cmdbBase}/api/platform-configs/${cfg.id}`, {
                method: 'PUT',
                headers: {'Content-Type': 'application/json', ...authHeaders()},
                body: JSON.stringify({value: arr}),
            });
            if (!resp.ok) {
                const e = await resp.json().catch(() => ({}));
                alert(e.error || '保存失败');
                return;
            }
            setEditingIndex(-1);
            setEditValue('');
            await refreshConfigs();
        } catch (e) {
            alert('保存失败: ' + e.message);
        }
    };

    const handleCancelEdit = () => {
        setEditingIndex(-1);
        setEditValue('');
    };

    const cfg = getConfig('command_blacklist');
    const items = parseItems(cfg?.value);

    if (loading) {
        return (
            <div style={{textAlign: 'center', padding: 40, color: 'var(--text-3)'}}>
                <i className="bi bi-arrow-repeat spin"/> 加载中...
            </div>
        );
    }

    if (noPermission) {
        return (
            <div style={{padding: 32, textAlign: 'center', color: 'var(--text-3)'}}>
                <i className="bi bi-shield-exclamation" style={{fontSize: 32, display: 'block', marginBottom: 8}}/>
                您没有访问命令黑名单的权限，请联系管理员
            </div>
        );
    }

    return (
        <div className={embedded ? '' : 'idc-page'}>
            <div>
                <div style={{display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap'}}>
                    <h1 style={{margin: 0, whiteSpace: 'nowrap', fontSize: 17, fontWeight: 700}}><i className="bi bi-x-circle"/> 命令黑名单</h1>
                    <span style={{color: 'var(--text-3)', fontSize: 14, whiteSpace: 'nowrap'}}>共 {items.length} 条命令，管理终端禁止执行的命令</span>
                    <div style={{display: 'flex', gap: 8, alignItems: 'center', flex: 1, minWidth: 240}}>
                        <input value={newItem}
                               onChange={e => setNewItem(e.target.value)}
                               placeholder="输入命令（如 reboot、init、rm）"
                               onKeyDown={e => { if (e.key === 'Enter') handleAddItem(); }}
                               style={{
                                   flex: 1, padding: '0 14px', borderRadius: 8, height: 32, boxSizing: 'border-box',
                                   border: '1px solid var(--border-2)', background: 'var(--surface-2)',
                                   color: 'var(--text)', fontSize: 14,
                               }}/>
                        <button className="idc-btn idc-btn-primary" onClick={handleAddItem}>
                            <i className="bi bi-plus-circle"/> 添加
                        </button>
                    </div>
                </div>
                <div className={`cmd-blk-list ${embedded ? 'cmd-blk-list--modal' : 'cmd-blk-list--page'}`}>
                    {items.length === 0 ? (
                        <div className="cmd-blk-empty">
                            <i className="bi bi-inbox" style={{fontSize: 32, display: 'block', marginBottom: 8}}/>
                            暂无黑名单命令
                        </div>
                    ) : (
                        <div className="cmd-blk-table">
                            <div className="cmd-blk-row cmd-blk-row--head">
                                <span className="cmd-blk-cell cmd-blk-cell--idx">#</span>
                                <span className="cmd-blk-cell cmd-blk-cell--cmd">命令</span>
                                <span className="cmd-blk-cell cmd-blk-cell--status">状态</span>
                                <span className="cmd-blk-cell cmd-blk-cell--act">操作</span>
                            </div>
                            {items.map((item, i) => (
                                <div key={i} className="cmd-blk-row">
                                    <span className="cmd-blk-cell cmd-blk-cell--idx">{i + 1}</span>
                                    <span className="cmd-blk-cell cmd-blk-cell--cmd">
                                        {editingIndex === i ? (
                                            <input className="cmd-blk-edit"
                                                   value={editValue}
                                                   onChange={e => setEditValue(e.target.value)}
                                                   onKeyDown={e => {
                                                       if (e.key === 'Enter') handleSaveEdit(i);
                                                       if (e.key === 'Escape') handleCancelEdit();
                                                   }}
                                                   autoFocus/>
                                        ) : (
                                            <code>{item}</code>
                                        )}
                                    </span>
                                    <span className="cmd-blk-cell cmd-blk-cell--status">
                                        <i className="bi bi-shield-x"/> 终端禁止执行
                                    </span>
                                    <span className="cmd-blk-cell cmd-blk-cell--act">
                                        {editingIndex === i ? (
                                            <>
                                                <button className="cmd-blk-btn cmd-blk-btn--primary" onClick={() => handleSaveEdit(i)}>
                                                    <i className="bi bi-check-lg"/> 保存
                                                </button>
                                                <button className="cmd-blk-btn" onClick={handleCancelEdit}>
                                                    <i className="bi bi-x-lg"/> 取消
                                                </button>
                                            </>
                                        ) : (
                                            <>
                                                <button className="cmd-blk-btn cmd-blk-btn--icon" title="编辑" onClick={() => handleStartEdit(i, item)}>
                                                    <i className="bi bi-pencil-square"/>
                                                </button>
                                                <button className="cmd-blk-btn cmd-blk-btn--icon cmd-blk-btn--danger" title="删除" onClick={() => handleRemoveItem(i)}>
                                                    <i className="bi bi-trash3"/>
                                                </button>
                                            </>
                                        )}
                                    </span>
                                </div>
                            ))}
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
}
