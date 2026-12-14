import {useEffect, useMemo, useState} from 'react';

// 模型实例「时效白名单」弹窗：把选中的实例加入白名单后，时效巡检不再检查这些实例
// （既不会把数据状态置为无效，也不会把它们算进无效计数）。
export default function ModelInstanceValidityWhitelistModal({
    modelName,
    selectedCount,
    items,
    loading,
    submitting,
    onClose,
    onAddSelected,
    onRemove,
}) {
    const [keyword, setKeyword] = useState('');
    const [reason, setReason] = useState('');
    const [checkedIds, setCheckedIds] = useState([]);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);

    useEffect(() => {
        // 列表刷新后丢掉已经不存在的勾选项
        setCheckedIds((prev) => prev.filter((id) => items.some((item) => item.id === id)));
    }, [items]);

    const filtered = useMemo(() => {
        const kw = keyword.trim().toLowerCase();
        if (!kw) return items;
        return items.filter((item) => [item.instance_name, item.instance_id, item.username, item.reason]
            .some((value) => String(value ?? '').toLowerCase().includes(kw)));
    }, [items, keyword]);

    const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));

    // 过滤/改每页条数后总数变小，当前页可能越界，夹回最后一页
    useEffect(() => {
        setPage((prev) => Math.min(prev, totalPages));
    }, [totalPages]);

    const safePage = Math.min(page, totalPages);
    const pageItems = useMemo(() => {
        const start = (safePage - 1) * pageSize;
        return filtered.slice(start, start + pageSize);
    }, [filtered, safePage, pageSize]);

    const pageAllChecked = pageItems.length > 0 && pageItems.every((item) => checkedIds.includes(item.id));

    // 表头全选只作用于当前页，避免几百条数据被一次勾中却看不到
    const toggleAll = () => {
        if (pageAllChecked) {
            setCheckedIds((prev) => prev.filter((id) => !pageItems.some((item) => item.id === id)));
            return;
        }
        setCheckedIds((prev) => {
            const next = new Set(prev);
            pageItems.forEach((item) => next.add(item.id));
            return [...next];
        });
    };

    return (
        <div className="modal-overlay" onClick={onClose}>
            <div className="modal-box model-instance-modal"
                 style={{width: 760, maxWidth: '94vw', maxHeight: '86vh', display: 'flex', flexDirection: 'column'}}
                 onClick={(event) => event.stopPropagation()}>
                <div className="modal-accent"/>
                <div className="modal-header">
                    <div className="modal-title-group">
                        <span className="modal-icon"><i className="bi bi-shield-check"/></span>
                        <div>
                            <h3 className="modal-title">时效白名单</h3>
                            <div className="modal-subtitle">
                                当前模型：{modelName} · 白名单内 {items.length} 条
                            </div>
                        </div>
                    </div>
                    <button className="modal-close" onClick={onClose} disabled={submitting}>✕</button>
                </div>

                <div className="modal-body model-instance-modal-body" style={{overflow: 'auto'}}>
                    <div className="batch-edit-tip">
                        白名单内的数据不受模型「时效配置」约束：时效巡检不会再把它标记为无效，
                        也不会算进无效统计。把某条数据加入白名单时，会同时把它的人工确认状态恢复为「有效」。
                    </div>

                    <div className="whitelist-add-bar">
                        <span className="whitelist-add-hint">
                            已勾选 {selectedCount} 条数据
                        </span>
                        <input
                            value={reason}
                            onChange={(event) => setReason(event.target.value)}
                            placeholder="备注（可选，例如：长期不更新的备用设备）"
                            className="whitelist-reason-input"
                        />
                        <button
                            className="btn btn-sm whitelist-add-btn"
                            type="button"
                            disabled={submitting || selectedCount === 0}
                            onClick={() => onAddSelected(reason.trim())}
                        >
                            <i className="bi bi-plus-lg" style={{marginRight: 4}}/>
                            加入白名单
                        </button>
                    </div>

                    <div className="whitelist-toolbar">
                        <input
                            value={keyword}
                            onChange={(event) => setKeyword(event.target.value)}
                            placeholder="按实例名称 / 实例ID / 操作人 / 备注过滤"
                            className="whitelist-search-input"
                        />
                        <button
                            className="btn btn-sm"
                            type="button"
                            disabled={submitting || checkedIds.length === 0}
                            onClick={() => onRemove(checkedIds)}
                        >
                            <i className="bi bi-x-lg" style={{marginRight: 4}}/>
                            移出白名单（{checkedIds.length}）
                        </button>
                    </div>

                    {loading ? (
                        <div className="instance-empty-panel">
                            <div className="instance-empty-panel-content">正在加载白名单...</div>
                        </div>
                    ) : filtered.length === 0 ? (
                        <div className="instance-empty-panel">
                            <div className="instance-empty-panel-content">
                                {items.length === 0 ? '当前模型还没有白名单数据' : '没有匹配的白名单数据'}
                            </div>
                        </div>
                    ) : (
                        <div className="model-instance-table-scroll whitelist-table-scroll">
                            <table className="model-instance-table" style={{minWidth: 620}}>
                                <thead>
                                <tr>
                                    <th style={{width: 44}}>
                                        <input type="checkbox" checked={pageAllChecked} onChange={toggleAll}
                                               disabled={pageItems.length === 0}/>
                                    </th>
                                    <th>实例</th>
                                    <th style={{width: 200}}>备注</th>
                                    <th style={{width: 130}}>操作人</th>
                                    <th style={{width: 150}}>加入时间</th>
                                </tr>
                                </thead>
                                <tbody>
                                {pageItems.map((item) => (
                                    <tr key={item.id}>
                                        <td>
                                            <input
                                                type="checkbox"
                                                checked={checkedIds.includes(item.id)}
                                                onChange={() => setCheckedIds((prev) => (
                                                    prev.includes(item.id)
                                                        ? prev.filter((id) => id !== item.id)
                                                        : [...prev, item.id]
                                                ))}
                                            />
                                        </td>
                                        <td>
                                            <div className="instance-primary-cell">
                                                <strong>{item.instance_name || item.instance_id}</strong>
                                                {item.instance_name && (
                                                    <div className="whitelist-instance-id">{item.instance_id}</div>
                                                )}
                                            </div>
                                        </td>
                                        <td>{item.reason || <span className="whitelist-muted">—</span>}</td>
                                        <td>{item.username || <span className="whitelist-muted">—</span>}</td>
                                        <td>{item.created_at || '—'}</td>
                                    </tr>
                                ))}
                                </tbody>
                            </table>
                        </div>
                    )}
                </div>

                <div className="modal-footer">
                    {filtered.length > 0 && (
                        <div className="pagination whitelist-pagination">
                            <span className="pagination-info">
                                共 {filtered.length} 条，第 {safePage}/{totalPages} 页
                            </span>
                            <select className="pagination-size-select"
                                    value={pageSize}
                                    onChange={(e) => {
                                        setPageSize(Number(e.target.value));
                                        setPage(1);
                                    }}>
                                <option value={10}>10 条</option>
                                <option value={20}>20 条</option>
                                <option value={50}>50 条</option>
                                <option value={100}>100 条</option>
                            </select>
                            <div>
                                <button className="btn-sm" disabled={safePage <= 1}
                                        onClick={() => setPage(1)}>首页
                                </button>
                                <button className="btn-sm" style={{marginLeft: 8}} disabled={safePage <= 1}
                                        onClick={() => setPage(safePage - 1)}>上一页
                                </button>
                                <button className="btn-sm" style={{marginLeft: 8}} disabled={safePage >= totalPages}
                                        onClick={() => setPage(safePage + 1)}>下一页
                                </button>
                                <button className="btn-sm" style={{marginLeft: 8}} disabled={safePage >= totalPages}
                                        onClick={() => setPage(totalPages)}>末页
                                </button>
                            </div>
                        </div>
                    )}
                    <button className="btn" onClick={onClose} disabled={submitting}>关闭</button>
                </div>
            </div>
        </div>
    );
}
