// 模型配置跨环境可移植性：导出归一化 / 导入引用回填（纯函数，ModelList 与 Node 测试共用）

// 导出单个关系字段：把主键 uuid 归一化为稳定的业务 model_id，并附带模型名称
// （名称由后端保证用户内唯一，导入方环境可直接按名称回填，无需匹配跨环境 uuid）
export function exportRelationForPortability(r, models) {
    const out = {...r};
    const hit = (models || []).find(m => m.id === r.model_id || m.model_id === r.model_id);
    if (hit) {
        if (hit.model_id) out.model_id = hit.model_id;
        out.target_model_name = hit.name;
        // 反向托管字段的源模型即其指向的模型：老数据缺名称时在此补齐
        if (r.auto_generated && !out.source_model_name) out.source_model_name = hit.name;
    }
    if (r.source_model_id) {
        const src = (models || []).find(m => m.id === r.source_model_id || m.model_id === r.source_model_id) || hit;
        if (src && src.model_id) out.source_model_id = src.model_id;
    }
    return out;
}

// 把可能是 JSON 字符串的数组列归一化为数组（model_settings.null_alert_fields 走 jsonb，
// 但接口经 pgx 读出的形态在不同调用路径上既可能是数组也可能是字符串）
export function toArrayValue(v) {
    if (Array.isArray(v)) return v;
    if (typeof v === 'string' && v.trim()) {
        try {
            const parsed = JSON.parse(v);
            return Array.isArray(parsed) ? parsed : [];
        } catch {
            return [];
        }
    }
    return [];
}

// 导出模型级属性：与上面的字段清单同理，「导出模型」JSON 里模型自身的配置也必须带全，
// 否则导入到另一套环境后，隐藏状态与被导入模型引用的空值告警会一起丢掉。
// 只导出会影响模型语义的项；approval_enabled/approver_ids/notify_config_ids 属于审批人与
// 通知渠道，跨环境的用户 id 与渠道 id 都无意义，故不导出。
export function exportModelMetaForPortability(model) {
    const nullAlertEnabled = Boolean(model?.null_alert);
    const meta = {is_hidden: Boolean(model?.is_hidden)};
    if (nullAlertEnabled) {
        const fields = toArrayValue(model?.null_alert_fields);
        // 空值告警没有勾选字段等同于关闭：后端调度按 null_alert && 字段列表 判空
        if (fields.length > 0) {
            meta.null_alert = true;
            meta.null_alert_fields = fields;
            meta.null_alert_mode = model?.null_alert_mode || 'repeat';
            meta.null_alert_interval_hours = Number(model?.null_alert_interval_hours) > 0
                ? Number(model.null_alert_interval_hours) : 24;
        }
    }
    return meta;
}

// 导入模型级属性：只回填导出文件里真实出现过的键。
// 覆盖更新时 PUT /models/{id} 会把未提交的键按已有值保留，所以「文件里没写」必须等同于「不提交」，
// 否则一份不含 null_alert 的旧导出文件会把目标环境已配好的空值告警清掉。
export function normalizeImportedModelMeta(data) {
    const src = data && typeof data === 'object' ? data : {};
    const meta = {};
    if ('is_hidden' in src) meta.is_hidden = Boolean(src.is_hidden);
    const fields = toArrayValue(src.null_alert_fields);
    if (src.null_alert === true && fields.length > 0) {
        meta.null_alert = true;
        meta.null_alert_fields = fields;
        meta.null_alert_mode = src.null_alert_mode === 'single' ? 'single' : 'repeat';
        const hours = Number(src.null_alert_interval_hours);
        meta.null_alert_interval_hours = hours > 0 ? hours : 24;
    } else if ('null_alert' in src) {
        meta.null_alert = false;
        meta.null_alert_fields = [];
    }
    return meta;
}

// 导出单个字段：这里是「导出模型」JSON 的字段属性清单的唯一来源。
// 必须覆盖 normalizeFieldForSubmit（本文件同级的表单提交归一化）能保存的每一项，
// 漏一项就代表导入方拿不到该属性——曾经漏掉 unique，导入后机房名称只剩「必填」，联合唯一键随之消失。
export function exportFieldForPortability(f, models) {
    return {
        name: f.name,
        label: f.label || '',
        type: f.type || '',
        required: f.required || false,
        unique: f.unique || false,
        default_value: f.default_value ?? '',
        description: f.description || '',
        ...(f.ip_version ? {ip_version: f.ip_version} : {}),
        ...(f.options ? {options: f.options} : {}),
        ...(f.enum_options ? {enum_options: f.enum_options} : {}),
        ...(f.relation ? {relation: exportRelationForPortability(f.relation, models)} : {}),
        ...(f.ref_model && f.ref_model.model_id && f.ref_model.field_name
            ? {ref_model: exportRefModelForPortability(f.ref_model, models)} : {}),
        ...(f.display_transform ? {display_transform: f.display_transform} : {}),
        ...(f.display_unit ? {display_unit: f.display_unit} : {}),
        ...(f.display_avatar ? {display_avatar: true} : {}),
        ...(f.badge_style ? {
            badge_style: true,
            badge_color: f.badge_color || '',
            badge_text_color: f.badge_text_color || '',
        } : {}),
        ...(f.field_alert && f.field_alert.enabled ? {field_alert: f.field_alert} : {}),
        ...(f.value_script ? {
            value_script: f.value_script,
            value_script_lang: f.value_script_lang || 'python3',
        } : {}),
    };
}

// 导出单个引用字段（ref_model）：与关系字段同理，把主键 uuid 归一化为业务 model_id，
// 并附带模型名——跨环境导入时 uuid 无意义，只有 model_id / 名称能解析回目标环境的模型。
export function exportRefModelForPortability(refModel, models) {
    if (!refModel || !refModel.model_id) return null;
    const out = {...refModel};
    const hit = (models || []).find(m => m.id === refModel.model_id || m.model_id === refModel.model_id);
    if (hit) {
        if (hit.model_id) out.model_id = hit.model_id;
        out.ref_model_name = hit.name;
    }
    return out;
}

// 反向锚点：收集各模型 auto_generated 托管字段里的 (source_model_id=U, source_field_name=X) 证据，
// 语义为“U 是持有正向字段 X 的模型”。用候选模型（环境+批次）的持有字段取交集，唯一命中即解析出 U 的真实身份。
// 用途：修复旧导出文件中无法按 uuid/名称解析的悬空引用。返回值 Map<悬空uuid → 唯一命中的业务 model_id>。
export function buildRelationAnchor(modelsOrItems) {
    const list = (modelsOrItems || []).map(en => ({
        modelId: en.modelId || en.model_id,
        forwardNames: new Set((en.fields || [])
            .filter(f => f.type === 'relation' && f.relation && !f.relation.auto_generated)
            .map(f => f.name)),
    })).filter(e => e.modelId);
    const claims = new Map(); // 被引用的源环境 uuid -> 其持有者必须具备的正向字段名集合
    (modelsOrItems || []).forEach(en => {
        (en.fields || []).forEach(f => {
            const r = f.relation;
            if (f.type !== 'relation' || !r || !r.auto_generated) return;
            const src = (r.source_model_id || '').trim();
            const fld = (r.source_field_name || '').trim();
            if (!src || !fld) return;
            if (!claims.has(src)) claims.set(src, new Set());
            claims.get(src).add(fld);
        });
    });
    const resolved = new Map();
    claims.forEach((fields, src) => {
        const hits = list.filter(h => [...fields].every(fn => h.forwardNames.has(fn)));
        const uniq = [...new Set(hits.map(h => h.modelId))];
        if (uniq.length === 1) resolved.set(src, uniq[0]);
    });
    return resolved;
}

// 导入时归一化关系字段的模型引用：
// - 正向关联：指向批次内模型(经源环境uuid映射)→ 业务 model_id；命中当前环境已有模型(双键)→ 归一为业务 model_id；
//   仍解析不到时按导出携带的 target_model_name 回填（批次内同名优先，其次环境同名）；解析不到 → 原样保留(悬空软引用，兜底允许入库)
// - 反向托管字段(auto_generated)：源模型在批次内 → 剔除(sync 在正向字段创建/回填时自动重建)；
//   命中当前环境模型 → 重写为该环境的主键 uuid(与后端 reconciler 语义对齐)；解析不到 → 剔除(悬空垃圾字段)
export function normalizeImportedRelationRefs(fields, envModels, uuidToModelID, nameToModelID, anchor) {
    const byKey = new Map();
    const byName = new Map();
    (envModels || []).forEach(m => {
        if (m.model_id) byKey.set(m.model_id, m);
        if (m.id) byKey.set(m.id, m);
        if (m.name) byName.set(m.name, m);
    });
    const droppedInverses = [];
    const out = (fields || []).filter(f => {
        if (f.type !== 'relation' || !f.relation) return true;
        const raw = (f.relation.model_id || '').trim();
        if (f.relation.auto_generated) {
            const srcRaw = (f.relation.source_model_id || '').trim();
            if ((srcRaw && uuidToModelID && uuidToModelID.has(srcRaw)) || (raw && uuidToModelID && uuidToModelID.has(raw))) {
                droppedInverses.push(f);
                return false;
            }
            const src = (raw && byKey.get(raw)) || (srcRaw && byKey.get(srcRaw)) || (f.relation.source_model_name && byName.get(f.relation.source_model_name));
            if (!src) {
                droppedInverses.push(f);
                return false;
            }
            f.relation = {...f.relation, model_id: src.id, source_model_id: src.id};
            return true;
        }
        if (raw && uuidToModelID && uuidToModelID.has(raw)) {
            f.relation = {...f.relation, model_id: uuidToModelID.get(raw)};
            return true;
        }
        const m = raw && byKey.get(raw);
        if (m && m.model_id) {
            f.relation = {...f.relation, model_id: m.model_id};
            return true;
        }
        // 仍解析不到（旧文件的源环境 uuid）→ 用导出时带的目标模型名回填：批次内同名模型优先，其次当前环境
        const nm = (f.relation.target_model_name || '').trim();
        if (nm) {
            const byN = byName.get(nm);
            const fixed = (nameToModelID && nameToModelID.get(nm)) || (byN && (byN.model_id || byN.id));
            if (fixed) {
                f.relation = {...f.relation, model_id: fixed};
                return true;
            }
        }
        // 最后用反向锚点解析：反向托管字段证明该 uuid 是“持有某些正向字段的模型”，候选交集唯一则命中
        if (raw && anchor) {
            const anchored = anchor.get(raw);
            if (anchored) {
                f.relation = {...f.relation, model_id: anchored};
            }
        }
        return true;
    });
    return {fields: out, droppedInverses};
}
