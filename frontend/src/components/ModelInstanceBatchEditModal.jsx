import {
    DateTimePicker,
    RefModelSearchSelect,
    RelationSingleDropdown,
    RelationMultiDropdown,
    getFieldTypeLabel,
    isStatusField,
    normalizeEnumOption,
    isMultiRelationField,
} from './ModelInstanceShared';

// 模型实例「批量编辑」弹窗：下拉选择要编辑的字段（排除系统字段），输入新内容后批量应用到所选实例。
export default function ModelInstanceBatchEditModal({
    modelName,
    selectedCount,
    fields,
    selectedFieldName,
    onSelectField,
    values,
    onChangeValue,
    relationOptionsMap,
    loadingRelationFields,
    refModelOptionsMap,
    loadingRefModelFields,
    submitting,
    progress,
    onClose,
    onSubmit,
}) {
    const field = fields.find((item) => item.name === selectedFieldName) || null;

    const value = field ? values[field.name] : undefined;
    const targetModelId = field?.relation?.model_id || '';
    const relationOptions = relationOptionsMap[`${field?.name}_${targetModelId}`] || relationOptionsMap[targetModelId] || [];
    const relationLoading = !!targetModelId && loadingRelationFields.includes(targetModelId);
    const multiRel = !!field && field.type === 'relation' && isMultiRelationField(field);
    const hasRefModel = !!field && field.ref_model?.model_id && field.ref_model?.field_name
        && ['string', 'date', 'datetime'].includes(field.type);
    const refKey = hasRefModel ? `${field.name}_${field.ref_model.model_id}` : '';
    const refOptions = refKey ? (refModelOptionsMap[refKey] || []) : [];
    const refLoading = hasRefModel && loadingRefModelFields.includes(field.ref_model.model_id);

    return (
        <div className="modal-overlay" onClick={onClose}>
            <div className="modal-box model-instance-modal"
                 style={{width: 640, maxWidth: '92vw', maxHeight: '85vh', display: 'flex', flexDirection: 'column'}}
                 onClick={(event) => event.stopPropagation()}>
                <div className="modal-accent"/>
                <div className="modal-header">
                    <div className="modal-title-group">
                        <span className="modal-icon"><i className="bi bi-pencil-square"/></span>
                        <div>
                            <h3 className="modal-title">批量编辑</h3>
                            <div className="modal-subtitle">
                                当前模型：{modelName} · 已选中 {selectedCount} 条实例
                            </div>
                        </div>
                    </div>
                    <button className="modal-close" onClick={onClose} disabled={submitting}>✕</button>
                </div>

                <div className="modal-body model-instance-modal-body" style={{overflow: 'auto'}}>
                    <div className="batch-edit-tip">
                        选择要批量编辑的字段并输入新内容，保存后将覆盖所选 {selectedCount}
                        条实例的该字段内容（留空表示清空该字段）。系统字段中仅「数据状态」支持批量修改，
                        其余系统字段（创建时间、创建人、维护人、更新时间）不支持批量编辑。
                    </div>

                    <div className="batch-edit-picker">
                        <label htmlFor="batch-edit-field-select">
                            选择字段
                            <span className="form-hint-inline">必填操作项</span>
                        </label>
                        <select
                            id="batch-edit-field-select"
                            value={selectedFieldName}
                            disabled={submitting || fields.length === 0}
                            onChange={(event) => onSelectField(event.target.value)}
                        >
                            <option value="">-- 请选择要批量编辑的字段 --</option>
                            {fields.map((item) => (
                                <option key={item.id || item.name} value={item.name}>
                                    {`${item.label || item.name}（${getFieldTypeLabel(item.type, item)}${item.required ? ' · 必填' : ''}${item.unique ? ' · 唯一' : ''}）`}
                                </option>
                            ))}
                        </select>
                        {fields.length === 0 && (
                            <div className="form-hint">该模型没有可批量编辑的字段</div>
                        )}
                    </div>

                    {field && (
                        <div className="batch-edit-field-row is-enabled">
                            <div className="batch-edit-field-body">
                                <div className="batch-edit-field-label">
                                    <span className="batch-edit-field-title">{field.label || field.name}</span>
                                    <span className="form-hint-inline">{getFieldTypeLabel(field.type, field)}</span>
                                    {field.required && <span className="batch-edit-tag is-required">必填</span>}
                                    {field.unique && <span className="batch-edit-tag is-unique">唯一</span>}
                                    <span className="batch-edit-field-name">字段名：{field.name}</span>
                                </div>

                                <div className="batch-edit-field-control">
                                    {field.type === 'relation' ? (
                                        <>
                                            {multiRel ? (
                                                <RelationMultiDropdown
                                                    value={Array.isArray(value) ? value : []}
                                                    options={relationOptions}
                                                    field={field}
                                                    onChange={(relationValues) => onChangeValue(field, relationValues)}
                                                    disabled={submitting || relationLoading || !targetModelId}
                                                    loading={relationLoading}
                                                />
                                            ) : (
                                                <RelationSingleDropdown
                                                    value={value ?? ''}
                                                    options={relationOptions}
                                                    field={field}
                                                    onChange={(val) => onChangeValue(field, val)}
                                                    disabled={submitting || relationLoading || !targetModelId}
                                                    loading={relationLoading}
                                                />
                                            )}
                                            <div className="form-hint model-instance-relation-hint">
                                                {relationLoading
                                                    ? '正在加载关联模型数据...'
                                                    : relationOptions.length > 0
                                                        ? `可选 ${relationOptions.length} 条关联数据`
                                                        : '暂无可绑定的关联数据'}
                                            </div>
                                        </>
                                    ) : hasRefModel ? (
                                        <>
                                            <RefModelSearchSelect
                                                value={value ?? ''}
                                                options={refOptions}
                                                onChange={(val) => onChangeValue(field, val)}
                                                disabled={submitting || refLoading}
                                                loading={refLoading}
                                                placeholder={refLoading ? '正在加载引用数据...' : '-- 请选择引用值 --'}
                                            />
                                            <div className="form-hint model-instance-relation-hint">
                                                {refLoading
                                                    ? '正在获取目标模型数据...'
                                                    : `引用来源：${field.ref_model.model_name || field.ref_model.model_id} · ${field.ref_model.field_name}`}
                                            </div>
                                        </>
                                    ) : field.type === 'text' ? (
                                        <textarea
                                            rows={4}
                                            value={String(value ?? '')}
                                            disabled={submitting}
                                            onChange={(event) => onChangeValue(field, event.target.value)}
                                            placeholder={field.description || `请输入${field.label || field.name}（批量新内容）`}
                                        />
                                    ) : field.type === 'number' ? (
                                        <input
                                            type="number"
                                            value={value ?? ''}
                                            disabled={submitting}
                                            onChange={(event) => onChangeValue(field, event.target.value)}
                                            placeholder={field.description || `请输入${field.label || field.name}（批量新内容）`}
                                        />
                                    ) : field.type === 'float' ? (
                                        <input
                                            type="number"
                                            step="any"
                                            value={value ?? ''}
                                            disabled={submitting}
                                            onChange={(event) => onChangeValue(field, event.target.value)}
                                            placeholder={field.description || `请输入${field.label || field.name}（批量新内容）`}
                                        />
                                    ) : field.type === 'boolean' ? (
                                        <label className="task-switch-row">
                                            <input
                                                type="checkbox"
                                                checked={Boolean(value)}
                                                disabled={submitting}
                                                onChange={(event) => onChangeValue(field, event.target.checked)}
                                            />
                                            <span>{Boolean(value)
                                                ? (isStatusField(field) ? '有效' : '是')
                                                : (isStatusField(field) ? '无效' : '否')}</span>
                                        </label>
                                    ) : field.type === 'enum' ? (
                                        <select
                                            value={String(value ?? '')}
                                            disabled={submitting}
                                            onChange={(event) => onChangeValue(field, event.target.value)}
                                        >
                                            <option value="">请选择{field.label || field.name}</option>
                                            {(field.enum_options || []).map((option) => {
                                                const {value: optValue} = normalizeEnumOption(option);
                                                return <option key={optValue} value={optValue}>{optValue}</option>;
                                            })}
                                        </select>
                                    ) : field.type === 'json' ? (
                                        <textarea
                                            rows={4}
                                            className="task-json-input"
                                            value={String(value ?? '{}')}
                                            disabled={submitting}
                                            onChange={(event) => onChangeValue(field, event.target.value)}
                                            placeholder="请输入合法 JSON 对象"
                                        />
                                    ) : (field.type === 'struct' || field.type === 'array') ? (
                                        <textarea
                                            rows={4}
                                            className="task-json-input"
                                            value={String(value ?? '[]')}
                                            disabled={submitting}
                                            onChange={(event) => onChangeValue(field, event.target.value)}
                                            placeholder="请输入合法 JSON 数组"
                                        />
                                    ) : field.type === 'ip' ? (
                                        <input
                                            type="text"
                                            value={String(value ?? '')}
                                            disabled={submitting}
                                            onChange={(event) => onChangeValue(field, event.target.value)}
                                            placeholder={field.description || `请输入${field.label || field.name}，如 192.168.1.1`}
                                        />
                                    ) : field.type === 'password' ? (
                                        <input
                                            type="password"
                                            value={String(value ?? '')}
                                            disabled={submitting}
                                            onChange={(event) => onChangeValue(field, event.target.value)}
                                            autoComplete="new-password"
                                            placeholder={`请输入${field.label || field.name}（批量新内容）`}
                                        />
                                    ) : field.type === 'date' ? (
                                        <DateTimePicker
                                            type="date"
                                            value={value ?? ''}
                                            onChange={(val) => onChangeValue(field, val)}
                                            disabled={submitting}
                                            placeholder={`请选择${field.label || field.name}（批量新内容）`}
                                        />
                                    ) : field.type === 'datetime' ? (
                                        <DateTimePicker
                                            type="datetime"
                                            value={value ?? ''}
                                            onChange={(val) => onChangeValue(field, val)}
                                            disabled={submitting}
                                            placeholder={`请选择${field.label || field.name}（批量新内容）`}
                                        />
                                    ) : (
                                        <input
                                            type="text"
                                            value={String(value ?? '')}
                                            disabled={submitting}
                                            onChange={(event) => onChangeValue(field, event.target.value)}
                                            placeholder={field.description || `请输入${field.label || field.name}（批量新内容）`}
                                        />
                                    )}

                                    {field.required && (
                                        <div className="form-hint batch-edit-unique-hint">
                                            <i className="bi bi-exclamation-triangle" style={{marginRight: 4}}/>
                                            必填字段：留空保存会因必填校验失败。
                                        </div>
                                    )}
                                    {field.unique && (
                                        <div className="form-hint batch-edit-unique-hint">
                                            <i className="bi bi-exclamation-triangle" style={{marginRight: 4}}/>
                                            唯一字段：批量设置为相同值时，除首个实例外的其余实例可能因唯一性校验失败。
                                        </div>
                                    )}
                                </div>
                            </div>
                        </div>
                    )}
                </div>

                <div className="modal-footer">
                    <button className="btn" onClick={onClose} disabled={submitting}>取消</button>
                    <button
                        className="btn"
                        onClick={onSubmit}
                        disabled={submitting || !selectedFieldName || selectedCount === 0}
                    >
                        <i className="bi bi-check2-circle"/>
                        {submitting
                            ? `保存中 ${progress.done}/${progress.total}...`
                            : `批量保存（应用到 ${selectedCount} 条实例）`}
                    </button>
                </div>
            </div>
        </div>
    );
}
