package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

func randomAlphaString(n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if n <= 0 {
		return ""
	}
	b := make([]byte, n)
	b[0] = letters[rand.IntN(len(letters))]
	for i := 1; i < n; i++ {
		b[i] = letters[rand.IntN(len(letters))]
	}
	return string(b)
}

func migrateFieldDataOnRename(ctx context.Context, tx *sql.Tx, userID string, oldFieldsRaw json.RawMessage, newFieldsArr []any, tableName string) error {
	var oldFields []any
	if err := json.Unmarshal(oldFieldsRaw, &oldFields); err != nil {
		return nil
	}

	oldNames := map[string]string{}
	for _, raw := range oldFields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id := toStr(f["id"])
		name := toStr(f["name"])
		if id != "" && name != "" {
			oldNames[id] = name
		}
	}

	renames := map[string]string{}
	for _, raw := range newFieldsArr {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id := toStr(f["id"])
		newName := toStr(f["name"])
		if id == "" || newName == "" {
			continue
		}
		if oldName, exists := oldNames[id]; exists && oldName != newName {
			renames[oldName] = newName
		}
	}

	if len(renames) == 0 {
		return nil
	}

	// 模型可能还没有实例物理表（新建/迁移导入的模型），此时没有历史数据需要迁移
	exists, err := perInstanceTableExists(ctx, tx, tableName)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}

	for oldName, newName := range renames {
		// 字段名走参数化 text[] 路径，不拼进 SQL 字面量，避免含引号/逗号/花括号的字段名破坏语句。
		sqlStr := fmt.Sprintf(
			`UPDATE %s SET data = jsonb_set(data, ARRAY[$1::text], data->$2::text) #- ARRAY[$3::text] WHERE data -> $4::text IS NOT NULL`,
			tableName,
		)
		if _, err := tx.ExecContext(ctx, sqlStr, newName, oldName, oldName, oldName); err != nil {
			return fmt.Errorf("迁移字段数据失败（%s -> %s）：%w", oldName, newName, err)
		}
	}
	return nil
}

func cleanupOrphanedDataFields(ctx context.Context, tx *sql.Tx, userID, tableName string, fieldsArr []any) error {
	validNames := []string{"name", "updated_at"}
	for _, raw := range fieldsArr {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if name := toStr(f["name"]); name != "" {
			validNames = append(validNames, name)
		}
	}
	if len(validNames) == 0 {
		return nil
	}

	// 模型可能还没有实例物理表（新建/迁移导入的模型），此时没有残留数据需要清理
	exists, err := perInstanceTableExists(ctx, tx, tableName)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}

	// 字段名列表经 pq.Array 编码后作为 text[] 参数传入，不手工拼 {"a,b"} 字面量。
	// 只重写真正存在孤儿字段的行；系统清理动作不刷新 updated_at
	sqlStr := fmt.Sprintf(`
		UPDATE %s SET data = (
			SELECT COALESCE(jsonb_object_agg(key, value), '{}'::jsonb)
			FROM jsonb_each(data)
			WHERE key = ANY($1::text[])
		)
		WHERE EXISTS (
			SELECT 1 FROM jsonb_each(data) AS e(key, value)
			WHERE NOT (e.key = ANY($1::text[]))
		)
	`, tableName)
	_, err = tx.ExecContext(ctx, sqlStr, pq.Array(validNames))
	return err
}

func mapInverseRelationType(relType string) string {
	// 复用统一的反向映射（同时兼容驼峰与下划线写法），避免两套逻辑漂移。
	inv := invertRelationType(relType)
	if inv == "" {
		return "oneToOne"
	}
	return inv
}

func buildInverseFieldName(sourceModelID, sourceFieldName string) string {
	return fmt.Sprintf("inverse_%s_%s", randomAlphaString(8), sourceFieldName)
}

func buildInverseFieldLabel(sourceFieldLabel, sourceFieldName string, inverseRelType string) string {
	prefix := "关联"
	switch inverseRelType {
	case "oneToOne":
		prefix = "关联"
	case "oneToMany":
		prefix = "关联(多)"
	case "manyToOne":
		prefix = "关联(单)"
	case "manyToMany":
		prefix = "关联(多对多)"
	}
	label := sourceFieldLabel
	if label == "" {
		label = sourceFieldName
	}
	return fmt.Sprintf("%s - %s", prefix, label)
}

func getRelationFields(fieldsArr []any) []map[string]any {
	var result []map[string]any
	for _, raw := range fieldsArr {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if toStr(f["type"]) != "relation" {
			continue
		}
		rel, ok := f["relation"].(map[string]any)
		if !ok {
			continue
		}
		if toBool(rel["auto_generated"]) {
			continue
		}
		result = append(result, f)
	}
	return result
}

func syncInverseRelations(ctx context.Context, tx *sql.Tx, userID, sourceModelID string, fieldsArr []any) {
	if tx == nil {
		return
	}
	sourceRelationFields := getRelationFields(fieldsArr)

	rows, err := tx.QueryContext(ctx, `
		SELECT id, COALESCE(user_id, ''), COALESCE(model_id, ''), COALESCE(name, ''), COALESCE(description, ''), fields
		FROM model_settings
	`)
	if err != nil {
		return
	}
	defer rows.Close()

	type modelRow struct {
		ID, UserID, ModelID, Name, Description string
		Fields                                 json.RawMessage
	}
	var allModels []modelRow
	for rows.Next() {
		var mr modelRow
		if err := rows.Scan(&mr.ID, &mr.UserID, &mr.ModelID, &mr.Name, &mr.Description, &mr.Fields); err != nil {
			continue
		}
		allModels = append(allModels, mr)
	}
	if err := rows.Err(); err != nil {
		return
	}

	modelsByID := map[string]modelRow{}
	modelsByModelID := map[string]modelRow{}
	for _, m := range allModels {
		modelsByID[m.ID] = m
		modelsByModelID[m.ModelID] = m
	}

	// 源模型名称：写入反向字段的 source_model_name，跨环境导入可按名称解析引用
	sourceName := ""
	if sm, ok := modelsByID[sourceModelID]; ok {
		sourceName = sm.Name
	} else if sm, ok := modelsByModelID[sourceModelID]; ok {
		sourceName = sm.Name
	}

	// 反向字段里记录的 source_model_id 可能是模型主键 uuid，也可能是业务 model_id
	// （历史迁移导入的模型两种都出现过）。只按 uuid 匹配会让另一类数据永远清不掉，
	// 这里统一用「双键」判断归属。
	sourceKeys := []string{sourceModelID}
	if sm, ok := modelsByID[sourceModelID]; ok && sm.ModelID != "" {
		sourceKeys = append(sourceKeys, sm.ModelID)
	} else if sm, ok := modelsByModelID[sourceModelID]; ok && sm.ID != "" {
		sourceKeys = append(sourceKeys, sm.ID)
	}

	touched := map[string]bool{}
	// 被判定为孤儿而删除的反向字段：它们所在模型的实例数据里还留着关联值，需要一并清理
	orphanData := map[string][]string{}

	for _, m := range allModels {
		var nextFields []any
		var existingFields []any
		json.Unmarshal(m.Fields, &existingFields)

		for _, raw := range existingFields {
			f, ok := raw.(map[string]any)
			if !ok {
				nextFields = append(nextFields, raw)
				continue
			}
			rel, ok := f["relation"].(map[string]any)
			if !ok || toStr(f["type"]) != "relation" || !toBool(rel["auto_generated"]) {
				nextFields = append(nextFields, raw)
				continue
			}
			if !contains(sourceKeys, toStr(rel["source_model_id"])) {
				nextFields = append(nextFields, raw)
				continue
			}
			exists := false
			for _, sf := range sourceRelationFields {
				// 先按正向字段 id 匹配，历史数据没记 id 时退回按字段名匹配
				if toStr(rel["source_field_id"]) != "" && toStr(sf["id"]) == toStr(rel["source_field_id"]) {
					exists = true
					break
				}
				if toStr(rel["source_field_id"]) == "" && toStr(sf["name"]) == toStr(rel["source_field_name"]) {
					exists = true
					break
				}
			}
			if !exists {
				touched[m.ID] = true
				if name := strings.TrimSpace(toStr(f["name"])); name != "" {
					orphanData[m.ID] = append(orphanData[m.ID], name)
				}
			} else {
				nextFields = append(nextFields, raw)
			}
		}

		if touched[m.ID] {
			fieldsJSON, _ := json.Marshal(nextFields)
			// 孤儿反向字段删掉后，实例数据里残留的关联值也要一起清掉，
			// 否则会留下「定义已没、数据还在」的历史脏数据
			if err := clearDetachedRelationData(ctx, tx, GetPerInstanceTableNameByModelID(m.ModelID), orphanData[m.ID]); err != nil {
				log.Printf("[反向关系同步] %v", err)
			}
			if err := removeFieldsFromModelRow(ctx, tx, m.ID, fieldsJSON, orphanData[m.ID]); err != nil {
				log.Printf("[反向关系同步] 清理模型 %s 的孤儿反向字段失败：%v", m.ID, err)
			}
		}
	}

	for _, sf := range sourceRelationFields {
		targetModelID := toStr(sf["relation"].(map[string]any)["model_id"])
		target, ok := modelsByID[targetModelID]
		if !ok {
			target, ok = modelsByModelID[targetModelID]
		}
		if !ok {
			continue
		}

		sfRel := sf["relation"].(map[string]any)
		inverseRelType := mapInverseRelationType(toStr(sfRel["relation_type"]))
		inverseFieldID := fmt.Sprintf("inverse-%s-%s", sourceModelID, toStr(sf["id"]))
		inverseDisplayField := strings.TrimSpace(toStr(sfRel["local_display_field"]))
		if inverseDisplayField == "" {
			inverseDisplayField = toStr(sfRel["display_field"])
		}
		generated := map[string]any{
			"id":            inverseFieldID,
			"name":          buildInverseFieldName(toStr(sfRel["model_id"]), toStr(sf["name"])),
			"label":         buildInverseFieldLabel(toStr(sf["label"]), toStr(sf["name"]), inverseRelType),
			"type":          "relation",
			"required":      false,
			"unique":        inverseRelType == "oneToOne",
			"default_value": "",
			"description":   fmt.Sprintf("由模型 %s 的关系字段自动生成", toStr(sf["name"])),
			"relation": map[string]any{
				"model_id":            sourceModelID,
				"relation_type":       inverseRelType,
				"foreign_key":         toStr(sfRel["foreign_key"]),
				"display_field":       inverseDisplayField,
				"local_display_field": toStr(sfRel["display_field"]),
				"auto_generated":      true,
				"source_model_id":     sourceModelID,
				"source_model_name":   sourceName,
				"source_field_id":     toStr(sf["id"]),
				"source_field_name":   toStr(sf["name"]),
			},
		}

		var currentFields []any
		json.Unmarshal(target.Fields, &currentFields)
		existingIdx := -1
		for i, raw := range currentFields {
			if f, ok := raw.(map[string]any); ok {
				if rel, ok := f["relation"].(map[string]any); ok {
					if toStr(f["type"]) == "relation" && toBool(rel["auto_generated"]) &&
						toStr(rel["source_model_id"]) == sourceModelID &&
						toStr(rel["source_field_id"]) == toStr(sf["id"]) {
						existingIdx = i
						break
					}
				}
			}
		}

		if existingIdx >= 0 {
			existing := currentFields[existingIdx].(map[string]any)
			existingRel := existing["relation"].(map[string]any)
			generated["name"] = toStr(existing["name"])
			generated["label"] = toStr(existing["label"])
			generated["required"] = toBool(existing["required"])
			generated["unique"] = toBool(existing["unique"])
			generated["default_value"] = existing["default_value"]
			if toStr(existing["description"]) != "" {
				generated["description"] = toStr(existing["description"])
			}
			generatedRel := generated["relation"].(map[string]any)
			generatedRel["foreign_key"] = toStr(existingRel["foreign_key"])
			currentFields[existingIdx] = generated
		} else {
			currentFields = append(currentFields, generated)
		}
		touched[target.ID] = true

		fieldsJSON, _ := json.Marshal(currentFields)
		tx.ExecContext(ctx, `UPDATE model_settings SET fields=$1, updated_at=NOW() WHERE id=$2`,
			fieldsJSON, target.ID)
	}

	// 反向回填 B -> A：当前模型（source）更新了自动生成的反向关系字段后，
	// 把该反向字段的「本端展示字段 / 对端展示字段」同步回其源正向关系字段上。
	// 保证在任一侧修改展示字段，另一侧自动保持一致。
	for _, raw := range fieldsArr {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if toStr(f["type"]) != "relation" {
			continue
		}
		rel, ok := f["relation"].(map[string]any)
		if !ok || !toBool(rel["auto_generated"]) {
			continue
		}
		inverseLocal := strings.TrimSpace(toStr(rel["local_display_field"]))
		inverseDisplay := strings.TrimSpace(toStr(rel["display_field"]))
		ownerModelID := strings.TrimSpace(toStr(rel["source_model_id"]))
		ownerFieldID := strings.TrimSpace(toStr(rel["source_field_id"]))
		if ownerModelID == "" || ownerFieldID == "" {
			continue
		}
		owner, ok := modelsByID[ownerModelID]
		if !ok {
			owner, ok = modelsByModelID[ownerModelID]
		}
		if !ok {
			continue
		}
		var ownerFields []any
		json.Unmarshal(owner.Fields, &ownerFields)
		ownerChanged := false
		for i, rawF := range ownerFields {
			of, ok := rawF.(map[string]any)
			if !ok {
				continue
			}
			if toStr(of["type"]) != "relation" {
				continue
			}
			orel, ok := of["relation"].(map[string]any)
			if !ok || toBool(orel["auto_generated"]) || toStr(of["id"]) != ownerFieldID {
				continue
			}
			orel["display_field"] = inverseLocal
			orel["local_display_field"] = inverseDisplay
			ownerFields[i] = of
			ownerChanged = true
			break
		}
		if ownerChanged {
			fieldsJSON, _ := json.Marshal(ownerFields)
			tx.ExecContext(ctx, `UPDATE model_settings SET fields=$1, updated_at=NOW() WHERE id=$2`,
				fieldsJSON, owner.ID)
		}
	}
}

// cleanupInverseRelations 删除模型时清理其它模型里与它相关的反向关系字段。
// moreKeys 用于兼容历史数据：反向字段的 source_model_id 可能存的是模型主键 uuid，也可能是业务 model_id。
func cleanupInverseRelations(ctx context.Context, tx *sql.Tx, userID, deletedModelID string, moreKeys ...string) {
	keys := []string{strings.TrimSpace(deletedModelID)}
	for _, k := range moreKeys {
		if k = strings.TrimSpace(k); k != "" && !contains(keys, k) {
			keys = append(keys, k)
		}
	}

	// 同上：允许为 NULL 的列必须 COALESCE，否则整行 Scan 失败会让该模型的关系字段被静默跳过
	rows, err := tx.QueryContext(ctx, `
		SELECT id, COALESCE(user_id, ''), COALESCE(model_id, ''), COALESCE(name, ''), COALESCE(description, ''), fields
		FROM model_settings`)
	if err != nil {
		return
	}

	type modelRow struct {
		id, uid, modelID, name, desc string
		fieldsRaw                    json.RawMessage
	}
	var allModels []modelRow
	for rows.Next() {
		var mr modelRow
		if err := rows.Scan(&mr.id, &mr.uid, &mr.modelID, &mr.name, &mr.desc, &mr.fieldsRaw); err == nil {
			allModels = append(allModels, mr)
		}
	}
	rows.Close()

	for _, m := range allModels {
		var fields []any
		json.Unmarshal(m.fieldsRaw, &fields)
		var changed bool
		var nextFields []any
		var removedNames []string
		for _, raw := range fields {
			f, ok := raw.(map[string]any)
			if !ok {
				nextFields = append(nextFields, raw)
				continue
			}
			rel, ok := f["relation"].(map[string]any)
			if !ok || !toBool(rel["auto_generated"]) {
				nextFields = append(nextFields, raw)
				continue
			}
			smID := strings.TrimSpace(toStr(rel["source_model_id"]))
			tmID := strings.TrimSpace(toStr(rel["model_id"]))
			if contains(keys, smID) || contains(keys, tmID) {
				changed = true
				if name := strings.TrimSpace(toStr(f["name"])); name != "" {
					removedNames = append(removedNames, name)
				}
			} else {
				nextFields = append(nextFields, raw)
			}
		}
		if changed {
			fieldsJSON, _ := json.Marshal(nextFields)
			// 反向字段被删掉后，实例数据里残留的关联值同样要清掉
			if err := clearDetachedRelationData(ctx, tx, GetPerInstanceTableNameByModelID(m.modelID), removedNames); err != nil {
				log.Printf("[模型删除] 清理 %s 的残留关系数据失败：%v", m.name, err)
			}
			if err := removeFieldsFromModelRow(ctx, tx, m.id, fieldsJSON, removedNames); err != nil {
				log.Printf("[模型删除] 清理模型 %s 的反向字段失败：%v", m.name, err)
			}
		}
	}
}

// resolveInverseSourceField 把一个自动生成的反向字段还原成「它对应的来源关联字段」的定义。
// 用户既可以在声明关系的一方填值（A 端正向字段），也可以在自动生成的一方填值（B 端反向字段），
// 两边都必须落到同一套关系语义上：这里把反向字段翻译成来源模型里的那个正向字段
// （relation.model_id / relation_type 取自正向定义），并保留反向字段自身的信息
// （relation.auto_generated / source_model_id / source_field_id）供后续判断方向。
//
// 返回值是来源模型定义 ID 与该模型里的正向字段定义；来源模型或来源字段已不存在时返回 nil。
func resolveInverseSourceField(ctx context.Context, tx *sql.Tx, rel map[string]any) (string, map[string]any) {
	sourceModelID := toStr(rel["source_model_id"])
	if sourceModelID == "" {
		return "", nil
	}
	// source_model_id 同样可能是业务 model_id，单键解析会让反向字段变成「找不到源字段」。
	ms, err := getModelSettingByIDTx(ctx, tx, sourceModelID)
	if err != nil {
		return "", nil
	}
	return pickForwardFieldOfSource(ms, rel)
}

// resolveInverseSourceFieldDB 供没有事务句柄的配置层校验使用，
// 与 resolveInverseSourceField 共用 pickForwardFieldOfSource，避免两套解析逻辑漂移。
func resolveInverseSourceFieldDB(ctx context.Context, rel map[string]any) (string, map[string]any) {
	sourceModelID := toStr(rel["source_model_id"])
	if sourceModelID == "" {
		return "", nil
	}
	ms, err := getModelSettingByID(ctx, sourceModelID)
	if err != nil || ms == nil {
		return "", nil
	}
	return pickForwardFieldOfSource(ms, rel)
}

// pickForwardFieldOfSource 在已加载的来源模型里找出反向字段对应的正向字段。
func pickForwardFieldOfSource(ms *ModelSetting, rel map[string]any) (string, map[string]any) {
	sourceFieldID := toStr(rel["source_field_id"])
	sourceFieldName := toStr(rel["source_field_name"])
	if sourceFieldID == "" && sourceFieldName == "" {
		return "", nil
	}
	for _, raw := range parseFields(ms.Fields) {
		f, ok := raw.(map[string]any)
		if !ok || toStr(f["type"]) != "relation" {
			continue
		}
		if toBool(f["relation"].(map[string]any)["auto_generated"]) {
			continue
		}
		if toStr(f["id"]) != sourceFieldID && toStr(f["name"]) != sourceFieldName {
			continue
		}
		sfRel, ok := f["relation"].(map[string]any)
		if !ok {
			continue
		}
		// 反向字段里的 auto_generated / source_* 是「谁生成的」，正向定义里的 model_id / relation_type
		// 是「关联什么、什么类型」，两份信息合并后，下游解析与同步逻辑无需区分用户从哪一侧填值。
		merged := map[string]any{}
		for k, v := range rel {
			merged[k] = v
		}
		for k, v := range sfRel {
			merged[k] = v
		}
		merged["auto_generated"] = rel["auto_generated"]
		merged["source_model_id"] = ms.ID
		merged["source_field_id"] = toStr(f["id"])
		merged["source_field_name"] = toStr(f["name"])
		return ms.ID, map[string]any{
			"id":       toStr(f["id"]),
			"name":     toStr(f["name"]),
			"label":    toStr(f["label"]),
			"type":     "relation",
			"relation": merged,
		}
	}
	return "", nil
}

// isInverseExclusiveDriven 判定「当前记录写入这个反向字段时，其实例是否被目标独占」。
//
// 不能只看字段自身的 relation_type：反向字段（auto_generated）在生成时类型是取反的，
// A 的 oneToMany 落到 B 侧写成了 manyToOne。若按 manyToOne 判成非独占，就会出现
// 两条 A 共享同一个 B、或两条 B 绑定同一个 A 这种「合法 JSON、非法语义」的数据。
// 因此反向字段必须取对端正向字段的关系类型来判定。
// 返回 (是否独占, 是否为反向字段且已解析到来源)；来源不存在时返回 (false, false)。
func isInverseExclusiveDriven(ctx context.Context, tx *sql.Tx, rel map[string]any) (exclusive bool, resolvedSources bool) {
	if !toBool(rel["auto_generated"]) {
		return false, false
	}
	_, resolved := resolveInverseSourceField(ctx, tx, rel)
	if resolved == nil {
		return false, false
	}
	sf, _ := resolved["relation"].(map[string]any)
	if sf == nil {
		return false, true
	}
	return isExclusiveRelation(toStr(sf["relation_type"])), true
}

// getInverseFieldOf 在 fields 中查找「来源为 sourceModelID 模型里 sourceFieldID 字段」的反向字段。
func getInverseFieldOf(fields []any, sourceModelID, sourceFieldID string) map[string]any {
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok || toStr(f["type"]) != "relation" {
			continue
		}
		rel, ok := f["relation"].(map[string]any)
		if !ok || !toBool(rel["auto_generated"]) {
			continue
		}
		if toStr(rel["source_model_id"]) == sourceModelID && toStr(rel["source_field_id"]) == sourceFieldID {
			return f
		}
	}
	return nil
}

// cleanupReferencesToInstance 实现"删除实例"时的级联清理：
// 当一条实例 X 被删除时，所有"以 X 所在模型作为 target"的关系字段（外侧 b_ids 之类）里
// 指向 X.id 的引用都要被同步剔除，否则会出现"幽灵引用"——从表记录仍指着一个不存在的主表记录，
// 违反"每条从表记录只能属于主表的一条记录"的语义。
//
// 行为：
//  1. 找到所有"非 auto_generated 关系字段的 model_id 指向 deletedModelDefID"的其他模型
//  2. 对每条命中的关系字段，扫描源表，把 data 中包含 deletedInstanceID 的字段值去掉
//  3. 关系类型不同时：
//     - 多值（一对多 / 多对多）：从数组里删除该 id；若数组清空则移除字段
//     - 单值（一对一 / 多对一）：若值等于该 id，则删除字段
func cleanupReferencesToInstance(ctx context.Context, tx *sql.Tx, userID, deletedModelDefID, deletedInstanceID string) error {
	// 需要模型 ID 与模型定义 ID 两把钥匙：关系字段的 model_id 可能存的是模型定义 ID（uuid），
	// 也可能是业务 model_id（历史数据与部分配置路径），单用其中一把会漏清。
	var deletedBusinessModelID string
	_ = tx.QueryRowContext(ctx, `SELECT model_id FROM model_settings WHERE id=$1`, deletedModelDefID).Scan(&deletedBusinessModelID)

	rows, err := tx.QueryContext(ctx, `
		SELECT id, model_id, fields FROM model_settings
	`)
	if err != nil {
		return err
	}

	type modelRow struct {
		ID, ModelID string
		Fields      json.RawMessage
	}
	var allModels []modelRow
	for rows.Next() {
		var mr modelRow
		if err := rows.Scan(&mr.ID, &mr.ModelID, &mr.Fields); err != nil {
			continue
		}
		allModels = append(allModels, mr)
	}
	rows.Close()

	for _, mr := range allModels {
		// 跳过被删实例所在模型本身（自身实例的清理走 syncInverseRelationsForInstance）
		if mr.ID == deletedModelDefID {
			continue
		}
		fields := parseFields(mr.Fields)

		// 收集本模型中所有"指向 deletedModelDefID"的关系字段
		type hit struct {
			fieldName string
			isMulti   bool
		}
		var hits []hit
		for _, raw := range fields {
			f, ok := raw.(map[string]any)
			if !ok || toStr(f["type"]) != "relation" {
				continue
			}
			rel, ok := f["relation"].(map[string]any)
			if !ok || toBool(rel["auto_generated"]) {
				continue
			}
			relModelID := toStr(rel["model_id"])
			if relModelID != deletedModelDefID && (deletedBusinessModelID == "" || relModelID != deletedBusinessModelID) {
				continue
			}
			hits = append(hits, hit{
				fieldName: toStr(f["name"]),
				isMulti:   isMultiRelation(toStr(rel["relation_type"])),
			})
		}
		if len(hits) == 0 {
			continue
		}

		tableName := GetPerInstanceTableNameByModelID(mr.ModelID)
		// 该模型还没有实例物理表时没有引用数据可清理，同时避免报错中断事务
		if exists, err := perInstanceTableExists(ctx, tx, tableName); err != nil || !exists {
			continue
		}
		// 一次拉全表，应用层做剔除（避免不同字段类型拼接复杂的 JSONB SQL）
		dataRows, err := tx.QueryContext(ctx, fmt.Sprintf(`
			SELECT id, data FROM %s FOR UPDATE
		`, tableName))
		if err != nil {
			continue
		}
		type rowItem struct {
			id      string
			dataRaw json.RawMessage
		}
		var tableRows []rowItem
		for dataRows.Next() {
			var r rowItem
			if err := dataRows.Scan(&r.id, &r.dataRaw); err == nil {
				tableRows = append(tableRows, r)
			}
		}
		dataRows.Close()

		for _, tr := range tableRows {
			rowID := tr.id
			dataMap := map[string]any{}
			if err := json.Unmarshal(tr.dataRaw, &dataMap); err != nil {
				continue
			}
			rowChanged := false
			for _, h := range hits {
				val, ok := dataMap[h.fieldName]
				if !ok || val == nil {
					continue
				}
				if h.isMulti {
					arr, ok := val.([]any)
					if !ok {
						continue
					}
					var next []any
					hit := false
					for _, v := range arr {
						if fmt.Sprint(v) == deletedInstanceID {
							hit = true
							continue
						}
						next = append(next, v)
					}
					if !hit {
						continue
					}
					rowChanged = true
					if len(next) == 0 {
						delete(dataMap, h.fieldName)
					} else {
						dataMap[h.fieldName] = next
					}
				} else {
					if fmt.Sprint(val) == deletedInstanceID {
						delete(dataMap, h.fieldName)
						rowChanged = true
					}
				}
			}
			if !rowChanged {
				continue
			}
			newJSON, _ := json.Marshal(dataMap)
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET data=$1, updated_at=NOW() WHERE id=$2`, tableName), newJSON, rowID); err != nil {
				return err
			}
			_ = recordCascadeChange(ctx, tx, mr.ID, rowID, userID, parseInstanceData(tr.dataRaw), dataMap)
		}
	}
	return nil
}

// backfillInverseDataForModel 把源模型既存数据里、新加关系字段中已经存在的值，
// 同步到对端模型的「自动生成」反向字段上。
// 使用场景：模型定义更新（新增/调整了关系字段），但源模型下已有大量数据。
// 行为：
//  1. 遍历源模型的自有（非 auto_generated）关系字段
//  2. 对每个关系字段，从源数据中读出对应的「目标 ID」（数组或单值）
//  3. 在对端模型上找到该关系对应的「自动生成」反向字段
//  4. 调用 batchSyncInverseRelations 把数据回填过去
//
// 整个回填是幂等的：重复执行不会破坏已有反向字段。
func backfillInverseDataForModel(ctx context.Context, tx *sql.Tx, userID, sourceModelDefID string, fieldsArr []any) error {
	sourceMS, err := getModelSettingByIDTx(ctx, tx, sourceModelDefID)
	if err != nil {
		return nil
	}
	sourceTableName := GetPerInstanceTableName(sourceMS)

	relationFields := getRelationFields(fieldsArr)
	if len(relationFields) == 0 {
		return nil
	}

	// 源模型还没有实例物理表时没有既存数据可回填
	sourceTableExists, err := perInstanceTableExists(ctx, tx, sourceTableName)
	if err != nil || !sourceTableExists {
		return nil
	}

	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, data FROM %s
	`, sourceTableName))
	if err != nil {
		return nil
	}
	defer rows.Close()

	var records []*modelSyncRecord
	for rows.Next() {
		var rowID string
		var dataRaw json.RawMessage
		if err := rows.Scan(&rowID, &dataRaw); err != nil {
			continue
		}
		var dataMap map[string]any
		if err := json.Unmarshal(dataRaw, &dataMap); err != nil {
			continue
		}
		hasValue := false
		for _, rf := range relationFields {
			fname := toStr(rf["name"])
			v := dataMap[fname]
			if v == nil {
				continue
			}
			switch t := v.(type) {
			case string:
				if t != "" {
					hasValue = true
				}
			case []any:
				if len(t) > 0 {
					hasValue = true
				}
			}
			if hasValue {
				break
			}
		}
		if !hasValue {
			continue
		}
		records = append(records, &modelSyncRecord{
			ModelID: sourceMS.ID,
			Fields:  fieldsArr,
			ID:      rowID,
			Data:    dataMap,
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(records) == 0 {
		return nil
	}
	batchSyncInverseRelations(ctx, tx, userID, records, true)
	return nil
}

type targetModelCache struct {
	fields    []any
	id        string
	tableName string
}

func updateInstanceDataInTables(ctx context.Context, tx *sql.Tx, tableName, rowID, userID, modelDefID string, rdJSON json.RawMessage) error {
	var oldRaw json.RawMessage
	hadCascade := false
	if _, ok := cascadeAuditFromCtx(ctx); ok && modelDefID != "" {
		hadCascade = true
		_ = tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT data FROM %s WHERE id=$1`, tableName), rowID).Scan(&oldRaw)
	}
	// 反向关系同步/回填属于系统联动写入，不刷新对端实例的 updated_at（只有直接操作该实例才更新时间）
	_, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET data=$1 WHERE id=$2`, tableName), rdJSON, rowID)
	if err != nil {
		return err
	}
	if hadCascade {
		_ = recordCascadeChange(ctx, tx, modelDefID, rowID, userID, parseInstanceData(oldRaw), parseInstanceData(rdJSON))
	}
	return nil
}

type pendingUpdate struct {
	tableName  string
	rowID      string
	userID     string
	modelDefID string
	data       json.RawMessage
}

func applyPendingUpdates(ctx context.Context, tx *sql.Tx, updates []pendingUpdate) error {
	for _, u := range updates {
		if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
			return err
		}
	}
	return nil
}

func collectPhase1Updates(rows *sql.Rows, isMulti bool, inverseName string, instanceID string) ([]pendingUpdate, error) {
	var updates []pendingUpdate
	for rows.Next() {
		var rowID string
		var rowDataRaw json.RawMessage
		if err := rows.Scan(&rowID, &rowDataRaw); err != nil {
			return nil, err
		}
		var rowData map[string]any
		json.Unmarshal(rowDataRaw, &rowData)

		if isMulti {
			existing, _ := rowData[inverseName].([]any)
			seen := make(map[string]bool)
			for _, v := range existing {
				seen[fmt.Sprint(v)] = true
			}
			if !seen[instanceID] {
				existing = append(existing, instanceID)
			}
			rowData[inverseName] = existing
		} else {
			// 单值反向字段（一对一 / 一对多反向 / 多对一反向）：
			// 允许「换主」语义——若该实例已被其他源关联，直接覆盖即可。
			// 旧源对它的引用会在 collectDeleteCleanupUpdates / 旧 b_ids 清理逻辑里被同步清掉。
			// 这里不抛错，避免阻塞一对多/多对一场景下最自然的「重新分配」操作。
			rowData[inverseName] = instanceID
		}
		rdJSON, _ := json.Marshal(rowData)
		updates = append(updates, pendingUpdate{rowID: rowID, data: rdJSON})
	}
	return updates, nil
}

// mergeRelationValue 把 targetID 并入多值关系字段的现有值里（去重，保持原有顺序）。
// 用于 B 侧填写反向字段时镜像到 A 侧正向字段：A 的多值字段可能还关联着其它记录，
// 整体覆盖会把它们抹掉，因此只做并入。
func mergeRelationValue(current any, targetID string) []any {
	next := make([]any, 0, 4)
	seen := map[string]bool{}
	for _, id := range extractRelationTargetIDs(current) {
		if id == targetID || seen[id] {
			continue
		}
		seen[id] = true
		next = append(next, id)
	}
	if !seen[targetID] {
		next = append(next, targetID)
	}
	return next
}

// mergeInverseMultiValue 把本批源记录 ID 并入目标行已有的多值反向字段值里。
//
// 用于导入/批量编辑这类「增量」同步：records 只是本次涉及的一批源记录，
// 若直接整体覆盖，目标 B 上由其它（未出现在本批的）源记录建立的关联会被静默抹掉。
// 全量回填（records 即源表全部记录）不走这里，仍用覆盖语义。
func mergeInverseMultiValue(current any, sourceIDs []string) []any {
	merged := make([]any, 0, len(sourceIDs)+4)
	seen := map[string]bool{}
	for _, id := range extractRelationTargetIDs(current) {
		if seen[id] {
			continue
		}
		seen[id] = true
		merged = append(merged, id)
	}
	for _, id := range sourceIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		merged = append(merged, id)
	}
	return merged
}

// collectDeleteCleanupUpdates 从查询结果里把 instanceID 从 inverseName 字段摘掉，
// 多值字段移除该元素，单值字段直接删除键。
func collectDeleteCleanupUpdates(rows *sql.Rows, isMulti bool, inverseName string, instanceID string) ([]pendingUpdate, error) {
	var updates []pendingUpdate
	for rows.Next() {
		var rowID string
		var rowDataRaw json.RawMessage
		if err := rows.Scan(&rowID, &rowDataRaw); err != nil {
			return nil, err
		}
		var rowData map[string]any
		json.Unmarshal(rowDataRaw, &rowData)

		if isMulti {
			currentVals, _ := rowData[inverseName].([]any)
			var nextVals []any
			for _, v := range currentVals {
				if fmt.Sprint(v) != instanceID {
					nextVals = append(nextVals, v)
				}
			}
			if len(nextVals) == 0 {
				delete(rowData, inverseName)
			} else {
				rowData[inverseName] = nextVals
			}
		} else {
			if fmt.Sprint(rowData[inverseName]) == instanceID {
				delete(rowData, inverseName)
			}
		}
		rdJSON, _ := json.Marshal(rowData)
		updates = append(updates, pendingUpdate{rowID: rowID, data: rdJSON})
	}
	return updates, nil
}

// removeReassignedTargetFromPrevOwner 用于「换主」场景：
// 当一条「多」侧记录（A）的反向字段从旧主（oldOwnerID）改为新主（current instance）时，
// 反向同步逻辑需要把这条记录从旧主对应的「一」侧 b_ids 字段里同步剔除。
// 这样旧主就不会再保留对新主已经不属于自己的目标引用，保持数据一致。
//
// 参数说明：
//   - sourceModelID: 旧主所在的模型定义 ID（一对多关系中「一」侧模型的 ID）
//   - sourceFieldID : 关系字段在旧主模型中的字段 ID（前后模型字段定义相同）
//   - targetID      : 被换主的目标记录 ID
func removeReassignedTargetFromPrevOwner(ctx context.Context, tx *sql.Tx, userID, oldOwnerID, sourceModelID, sourceFieldID, sourceFieldName, targetID string) error {
	prevMS, err := getModelSettingByIDTx(ctx, tx, sourceModelID)
	if err != nil {
		return nil
	}
	tableName := GetPerInstanceTableName(prevMS)
	var dataRaw json.RawMessage
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT data FROM %s WHERE id=$1 FOR UPDATE
	`, tableName), oldOwnerID).Scan(&dataRaw); err != nil {
		return nil
	}
	dataMap := map[string]any{}
	_ = json.Unmarshal(dataRaw, &dataMap)

	prevFields := parseFields(prevMS.Fields)
	var fieldName string
	var isMulti bool
	for _, raw := range prevFields {
		f, ok := raw.(map[string]any)
		if !ok || toStr(f["type"]) != "relation" {
			continue
		}
		if toBool(f["relation"].(map[string]any)["auto_generated"]) {
			continue
		}
		if toStr(f["id"]) != sourceFieldID && toStr(f["name"]) != sourceFieldName {
			continue
		}
		rel, _ := f["relation"].(map[string]any)
		relType := toStr(rel["relation_type"])
		isMulti = isMultiRelation(relType)
		fieldName = toStr(f["name"])
		break
	}
	if fieldName == "" {
		return nil
	}

	val, ok := dataMap[fieldName]
	if !ok || val == nil {
		return nil
	}
	changed := false
	if isMulti {
		if arr, ok := val.([]any); ok {
			var next []any
			for _, v := range arr {
				if fmt.Sprint(v) != targetID {
					next = append(next, v)
				} else {
					changed = true
				}
			}
			if changed {
				if len(next) == 0 {
					delete(dataMap, fieldName)
				} else {
					dataMap[fieldName] = next
				}
			}
		}
	} else {
		if fmt.Sprint(val) == targetID {
			delete(dataMap, fieldName)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	newJSON, _ := json.Marshal(dataMap)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET data=$1, updated_at=NOW() WHERE id=$2`, tableName), newJSON, oldOwnerID); err != nil {
		return err
	}
	_ = recordCascadeChange(ctx, tx, prevMS.ID, oldOwnerID, userID, parseInstanceData(dataRaw), dataMap)
	return nil
}

func collectOldRefCleanupUpdates(rows *sql.Rows, inverseName string) ([]pendingUpdate, error) {
	var updates []pendingUpdate
	for rows.Next() {
		var rowID string
		var rowDataRaw json.RawMessage
		if err := rows.Scan(&rowID, &rowDataRaw); err != nil {
			return nil, err
		}
		var rowData map[string]any
		json.Unmarshal(rowDataRaw, &rowData)
		delete(rowData, inverseName)
		rdJSON, _ := json.Marshal(rowData)
		updates = append(updates, pendingUpdate{rowID: rowID, data: rdJSON})
	}
	return updates, nil
}

func isInverseFieldMulti(inverseRelType string) bool {
	inverseRelType = strings.TrimSpace(inverseRelType)
	// manyToOne 为单选单值：其反向（B 侧）字段为标量
	return inverseRelType == "oneToMany" || inverseRelType == "one_to_many" ||
		inverseRelType == "manyToMany" || inverseRelType == "many_to_many"
}

// applyInverseDrivenRelation 处理「当值由反向字段持有」时的同步：
// 当前记录（sourceModelID 的一方）通过自动生成的反向字段指向对端记录，
// 需要把对端记录里对应的正向字段镜像成当前记录：
//   - 对端正向字段为多值（一对一反向 / 多对多）：把当前记录 ID 并入对端数组，并把对端数组里其他的 ID 清掉；
//   - 对端正向字段为单值（一对多反向 / 多对一反向）：直接把当前记录 ID 写入对端单值字段。
//
// 反向字段本身的值不动（它就是用户填写的那一侧），只同步对端镜像。
func applyInverseDrivenRelation(ctx context.Context, tx *sql.Tx, userID string, cached *targetModelCache, instanceID string, inverseField map[string]any, newValue any) error {
	inverseName := toStr(inverseField["name"])
	forwardField := getForwardFieldOfSource(cached.fields, inverseField)
	if forwardField == nil || inverseName == "" {
		// 来源模型或正向字段已经不存在：无从同步镜像，只能保持当前记录自身的值。
		return nil
	}
	forwardName := toStr(forwardField["name"])
	forwardRel, _ := forwardField["relation"].(map[string]any)
	forwardIsMulti := isMultiRelation(toStr(forwardRel["relation_type"]))

	// 反向字段本身是单值还是多值，决定对端是「一个」还是「一组」
	inverseValues := extractRelationTargetIDs(newValue)
	if len(inverseValues) == 0 {
		// 用户把反向字段清空了：这正是「取消关联」。
		// 必须把对端正向字段里指向当前记录的引用摘掉，否则 A 侧数组里的旧镜像永远留着，
		// 看起来就是「去了 B 侧的值，A 侧还在关联」。
		rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
			SELECT id, data FROM %s WHERE data->$1 @> to_jsonb($2::text) FOR UPDATE
		`, cached.tableName), forwardName, instanceID)
		if err != nil {
			return err
		}
		cleanup, err := collectDeleteCleanupUpdates(rows, forwardIsMulti, forwardName, instanceID)
		rows.Close()
		if err != nil {
			return err
		}
		for _, u := range cleanup {
			u.tableName = cached.tableName
			u.userID = userID
			u.modelDefID = cached.id
			if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
				return err
			}
		}
		return nil
	}

	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, data FROM %s WHERE id = ANY($1) FOR UPDATE
	`, cached.tableName), pq.Array(inverseValues))
	if err != nil {
		return err
	}
	var updates []pendingUpdate
	for rows.Next() {
		var rowID string
		var rowDataRaw json.RawMessage
		if err := rows.Scan(&rowID, &rowDataRaw); err != nil {
			rows.Close()
			return err
		}
		var rowData map[string]any
		json.Unmarshal(rowDataRaw, &rowData)
		if forwardIsMulti {
			// 多值字段是「A 侧的关联列表」：只把当前记录并入/纠正，
			// 不能整体覆盖——否则 A 关联的其它 B 会被这次保存抹掉。
			rowData[forwardName] = mergeRelationValue(rowData[forwardName], instanceID)
		} else {
			rowData[forwardName] = instanceID
		}
		rdJSON, _ := json.Marshal(rowData)
		updates = append(updates, pendingUpdate{rowID: rowID, data: rdJSON})
	}
	rows.Close()

	for _, u := range updates {
		u.tableName = cached.tableName
		u.userID = userID
		u.modelDefID = cached.id
		if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
			return err
		}
	}

	// 与本次无关、但仍指向当前记录的对端记录：把正向字段里的当前记录摘掉，
	// 否则 B 端改指别人之后，旧对端的正向数组里还留着一个失效引用。
	rows2, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, data FROM %s WHERE data->$1 @> to_jsonb($2::text) AND id != ALL($3) FOR UPDATE
	`, cached.tableName), forwardName, instanceID, pq.Array(inverseValues))
	if err != nil {
		return nil
	}
	cleanup, err := collectDeleteCleanupUpdates(rows2, forwardIsMulti, forwardName, instanceID)
	rows2.Close()
	if err != nil {
		return nil
	}
	for _, u := range cleanup {
		u.tableName = cached.tableName
		u.userID = userID
		u.modelDefID = cached.id
		if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
			return err
		}
	}
	return nil
}

// getForwardFieldOfSource 在来源模型字段里找出与给定反向字段对应的正向关系字段。
func getForwardFieldOfSource(fields []any, inverseField map[string]any) map[string]any {
	inverseRel, _ := inverseField["relation"].(map[string]any)
	sourceFieldID := toStr(inverseRel["source_field_id"])
	sourceFieldName := toStr(inverseRel["source_field_name"])
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok || toStr(f["type"]) != "relation" {
			continue
		}
		rel, ok := f["relation"].(map[string]any)
		if !ok || toBool(rel["auto_generated"]) {
			continue
		}
		if sourceFieldID != "" && toStr(f["id"]) == sourceFieldID {
			return f
		}
		if sourceFieldID == "" && sourceFieldName != "" && toStr(f["name"]) == sourceFieldName {
			return f
		}
	}
	return nil
}

func syncInverseRelationsForInstance(ctx context.Context, tx *sql.Tx, userID string, sourceModelID string, fields []any, instanceID string, data map[string]any) error {
	targetModelCacheMap := make(map[string]*targetModelCache)

	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok || toStr(f["type"]) != "relation" {
			continue
		}
		rel, ok := f["relation"].(map[string]any)
		if !ok {
			continue
		}
		targetModelID := toStr(rel["model_id"])
		fname := toStr(f["name"])
		fieldID := toStr(f["id"])
		// 反向字段（自动生成的一侧）同样可能持有当前值：一旦用户从 B 侧填过值，
		// 这条关系就以 B 侧为准，A 侧数组里的旧值只是镜像，不能再反过来覆盖 B 侧。
		inverseDriven := false
		if toBool(rel["auto_generated"]) {
			_, resolved := resolveInverseSourceField(ctx, tx, rel)
			if resolved == nil {
				continue
			}
			sf, _ := resolved["relation"].(map[string]any)
			// 目标是「反向字段的对端」= 来源模型（正向方 A），不是 merged 里的 model_id：
			// merged 的 model_id 已被正向定义覆盖成 A 正向字段自己指向的模型（B），
			// 拿它去加载会取到当前模型自身的字段，getForwardFieldOfSource 必然返回 nil，
			// 整条镜像/清理路径被静默跳过（表现为「B 侧改了 A 侧不动」）。
			targetModelID = toStr(rel["source_model_id"])
			fieldID = toStr(sf["id"])
			inverseDriven = true
		}
		newValue := data[fname]

		cached, ok := targetModelCacheMap[targetModelID]
		if !ok {
			// rel["model_id"] 可能是模型定义 uuid，也可能是业务 model_id（模型导入后写的是后者），
			// 单键查询会让后者在这里 err 后 continue，正向写入静默不做反向同步。
			ms, err := getModelSettingByIDTx(ctx, tx, targetModelID)
			if err != nil {
				continue
			}
			targetFields := parseFields(ms.Fields)
			cached = &targetModelCache{
				fields:    targetFields,
				id:        ms.ID,
				tableName: GetPerInstanceTableName(ms),
			}
			targetModelCacheMap[targetModelID] = cached
		}

		inverseField := getInverseFieldOf(cached.fields, sourceModelID, fieldID)
		if inverseDriven {
			// 反向字段本身就是当前遍历到的 f：它正写在当前模型（B）上，
			// 而 cached 是它指向的对端模型（A）。若继续拿 A 的字段去反查「反向字段」，
			// 得到的永远是 nil（A 是正向方），整条取消/同步路径会被静默跳过。
			inverseField = f
		}
		if inverseField == nil {
			continue
		}
		inverseRel := inverseField["relation"].(map[string]any)

		if inverseDriven {
			// 当前记录的这条关系由反向字段持有：以反向字段为准去同步对端镜像，
			// 不再按 A 侧数组收尾，避免把用户从 B 侧做的改动覆盖掉。
			if err := applyInverseDrivenRelation(ctx, tx, userID, cached, instanceID, inverseField, newValue); err != nil {
				return err
			}
			continue
		}

		inverseName := toStr(inverseField["name"])
		inverseIsMulti := isInverseFieldMulti(toStr(inverseRel["relation_type"]))

		inverseRelType := strings.TrimSpace(toStr(inverseRel["relation_type"]))

		if newValue == nil || fmt.Sprint(newValue) == "" || func() bool {
			if a, ok := newValue.([]any); ok {
				return len(a) == 0
			}
			return false
		}() {
			rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
				SELECT id, data FROM %s WHERE data->$1 @> to_jsonb($2::text) FOR UPDATE
			`, cached.tableName), inverseName, instanceID)
			if err != nil {
				continue
			}
			updates, err := collectDeleteCleanupUpdates(rows, inverseIsMulti, inverseName, instanceID)
			rows.Close()
			if err != nil {
				continue
			}
			for _, u := range updates {
				u.tableName = cached.tableName
				u.userID = userID
				u.modelDefID = cached.id
				if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
					return err
				}
			}
			continue
		}

		if inverseIsMulti {
			isMulti := true
			targetIDs := extractRelationTargetIDs(newValue)
			if len(targetIDs) > 0 {
				rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
					SELECT id, data FROM %s WHERE id = ANY($1) FOR UPDATE
				`, cached.tableName), pq.Array(targetIDs))
				if err != nil {
					continue
				}
				updates, err := collectPhase1Updates(rows, isMulti, inverseName, instanceID)
				rows.Close()
				if err != nil {
					return err
				}
				for i := range updates {
					updates[i].tableName = cached.tableName
					updates[i].userID = userID
					updates[i].modelDefID = cached.id
				}

				rows2, err := tx.QueryContext(ctx, fmt.Sprintf(`
					SELECT id, data FROM %s WHERE data->$1 @> to_jsonb($2::text) AND id != ALL($3) FOR UPDATE
				`, cached.tableName), inverseName, instanceID, pq.Array(targetIDs))
				if err != nil {
					continue
				}
				cleanupUpdates, err := collectDeleteCleanupUpdates(rows2, isMulti, inverseName, instanceID)
				rows2.Close()
				if err != nil {
					continue
				}
				for i := range cleanupUpdates {
					cleanupUpdates[i].tableName = cached.tableName
					cleanupUpdates[i].userID = userID
					cleanupUpdates[i].modelDefID = cached.id
				}
				updates = append(updates, cleanupUpdates...)

				for _, u := range updates {
					if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
						return err
					}
				}
			}
		} else {
			isMulti := false
			targetIDs := extractRelationTargetIDs(newValue)
			var newTargetID string
			if len(targetIDs) > 0 {
				newTargetID = targetIDs[0]
			}

			if inverseRelType != "oneToOne" && inverseRelType != "one_to_one" {
				// 单值反向字段（此处主要是 manyToOne 反向，即正向为一对多 oneToMany）：
				// 目标 B 属于独占类型，只能归属一个源 A。覆盖前先检查 B 是否已归属其他源，
				// 若已占用则报错拒绝（不再静默「换主」篡改他人关联数据）。
				var prevOwner string
				_ = tx.QueryRowContext(ctx, fmt.Sprintf(`
					SELECT COALESCE(data->>$1, '') FROM %s WHERE id=$2
				`, cached.tableName), inverseName, newTargetID).Scan(&prevOwner)
				if prevOwner != "" && prevOwner != instanceID {
					var prevExists int
					_ = tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT 1 FROM %s WHERE id=$1`, cached.tableName), prevOwner).Scan(&prevExists)
					if prevExists == 1 {
						return fmt.Errorf("关联目标已被占用：目标数据已归属另一条数据，请先解绑再关联")
					}
				}

				rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
					SELECT id, data FROM %s WHERE id=$1 FOR UPDATE
				`, cached.tableName), newTargetID)
				if err != nil {
					continue
				}
				updates, err := collectPhase1Updates(rows, isMulti, inverseName, instanceID)
				rows.Close()
				if err != nil {
					return err
				}
				for _, u := range updates {
					u.tableName = cached.tableName
					u.userID = userID
					u.modelDefID = cached.id
					if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
						return err
					}
				}

				rows2, err := tx.QueryContext(ctx, fmt.Sprintf(`
					SELECT id, data FROM %s WHERE data->$1 @> to_jsonb($2::text) AND id!=$3 FOR UPDATE
				`, cached.tableName), inverseName, instanceID, newTargetID)
				if err != nil {
					continue
				}
				cleanupUpdates, err := collectDeleteCleanupUpdates(rows2, isMulti, inverseName, instanceID)
				rows2.Close()
				if err != nil {
					continue
				}
				for _, u := range cleanupUpdates {
					u.tableName = cached.tableName
					u.userID = userID
					u.modelDefID = cached.id
					if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
						return err
					}
				}
			} else {
				// 一对一反向字段：目标同样独占，覆盖前检查是否已归属其他源。
				var prevOwner string
				_ = tx.QueryRowContext(ctx, fmt.Sprintf(`
					SELECT COALESCE(data->>$1, '') FROM %s WHERE id=$2
				`, cached.tableName), inverseName, newTargetID).Scan(&prevOwner)
				if prevOwner != "" && prevOwner != instanceID {
					var prevExists int
					_ = tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT 1 FROM %s WHERE id=$1`, cached.tableName), prevOwner).Scan(&prevExists)
					if prevExists == 1 {
						return fmt.Errorf("关联目标已被占用：目标数据已归属另一条数据，请先解绑再关联")
					}
				}
				rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
					SELECT id, data FROM %s WHERE id=$1 FOR UPDATE
				`, cached.tableName), newTargetID)
				if err != nil {
					continue
				}
				updates, err := collectPhase1Updates(rows, isMulti, inverseName, instanceID)
				rows.Close()
				if err != nil {
					if strings.Contains(err.Error(), "已被其他实例关联") {
						return err
					}
					continue
				}
				for _, u := range updates {
					u.tableName = cached.tableName
					u.userID = userID
					u.modelDefID = cached.id
					if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
						return err
					}
				}

				rows2, err := tx.QueryContext(ctx, fmt.Sprintf(`
					SELECT id, data FROM %s WHERE data->$1 @> to_jsonb($2::text) AND id!=$3 FOR UPDATE
				`, cached.tableName), inverseName, instanceID, newTargetID)
				if err != nil {
					continue
				}
				cleanupUpdates, err := collectDeleteCleanupUpdates(rows2, isMulti, inverseName, instanceID)
				rows2.Close()
				if err != nil {
					continue
				}
				for _, u := range cleanupUpdates {
					u.tableName = cached.tableName
					u.userID = userID
					u.modelDefID = cached.id
					if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func batchSyncInverseRelations(ctx context.Context, tx *sql.Tx, userID string, records []*modelSyncRecord, replace bool) {
	// 第一段：反向字段驱动的镜像（导入/批量编辑里 B 侧填了值时，要写回 A 侧正向字段）。
	// 必须整体跑在第二段之前：第二段以「正向定义为本批的权威值」做覆盖，
	// 对同一个 B 记录来说，本批 B 侧的输入不该被 A 侧上一轮的旧镜像盖掉。
	// 单条写入路径（syncInverseRelationsForInstance）内部是逐字段按顺序处理的，
	// 这里分两段只是把这个顺序在批处理里显式化，语义与单条一致。
	syncInverseDrivenBatch(ctx, tx, userID, records)

	modelGroups := make(map[string][]*modelSyncRecord)
	for _, r := range records {
		modelGroups[r.ModelID] = append(modelGroups[r.ModelID], r)
	}

	for modelID, group := range modelGroups {
		fields := group[0].Fields

		for _, raw := range fields {
			f, ok := raw.(map[string]any)
			if !ok || toStr(f["type"]) != "relation" {
				continue
			}
			rel, ok := f["relation"].(map[string]any)
			if !ok || toBool(rel["auto_generated"]) {
				continue
			}
			targetModelID := toStr(rel["model_id"])
			fname := toStr(f["name"])
			fieldID := toStr(f["id"])

			// 同上：来源模型引用允许是业务 model_id，必须双键解析，否则反向字段永远补不上。
			targetMS, err := getModelSettingByIDTx(ctx, tx, targetModelID)
			if err != nil {
				continue
			}
			targetFields := parseFields(targetMS.Fields)
			inverseField := getInverseFieldOf(targetFields, modelID, fieldID)
			if inverseField == nil {
				continue
			}
			inverseRel := inverseField["relation"].(map[string]any)
			inverseName := toStr(inverseField["name"])
			isInverseMulti := isInverseFieldMulti(toStr(inverseRel["relation_type"]))

			targetTableName := GetPerInstanceTableName(targetMS)

			// 目标模型还没有实例物理表时跳过回填，避免 SQL 报错中断整个事务
			if exists, err := perInstanceTableExists(ctx, tx, targetTableName); err != nil || !exists {
				continue
			}

			refMap := make(map[string][]string)
			for _, sr := range group {
				val := sr.Data[fname]
				if val == nil {
					continue
				}
				if arr, ok := val.([]any); ok {
					for _, v := range arr {
						tid := fmt.Sprint(v)
						if tid != "" {
							refMap[tid] = append(refMap[tid], sr.ID)
						}
					}
				} else {
					tid := fmt.Sprint(val)
					if tid != "" {
						refMap[tid] = append(refMap[tid], sr.ID)
					}
				}
			}

			if len(refMap) == 0 {
				continue
			}

			var targetIDs []string
			for tid := range refMap {
				targetIDs = append(targetIDs, tid)
			}

			rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
				SELECT id, data FROM %s WHERE id = ANY($1) FOR UPDATE
			`, targetTableName), pq.Array(targetIDs))
			if err != nil {
				continue
			}

			var pending []pendingUpdate
			for rows.Next() {
				var rowID string
				var rowDataRaw json.RawMessage
				if err := rows.Scan(&rowID, &rowDataRaw); err != nil {
					continue
				}
				var rowData map[string]any
				json.Unmarshal(rowDataRaw, &rowData)

				sourceIDs := refMap[rowID]
				if len(sourceIDs) == 0 {
					continue
				}

				if isInverseMulti {
					if replace {
						// 全量回填：records 就是源表全部有值的记录，可以整体覆盖以求准确。
						rowData[inverseName] = sourceIDs
					} else {
						// 增量路径（导入/批量编辑）：本批只包含本次涉及的源记录，
						// 直接覆盖会把目标上由其它（未出现在本批的）源记录建立的关联抹掉。
						rowData[inverseName] = mergeInverseMultiValue(rowData[inverseName], sourceIDs)
					}
				} else {
					if len(sourceIDs) > 1 {
						continue
					}
					sourceID := sourceIDs[0]
					if existingVal, ok := rowData[inverseName]; ok {
						existingStr := fmt.Sprint(existingVal)
						if existingStr != "" && existingStr != sourceID {
							continue
						}
					}
					rowData[inverseName] = sourceID
				}

				rdJSON, _ := json.Marshal(rowData)
				pending = append(pending, pendingUpdate{
					tableName:  targetTableName,
					rowID:      rowID,
					userID:     userID,
					modelDefID: targetMS.ID,
					data:       rdJSON,
				})
			}
			rows.Close()

			for _, u := range pending {
				if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
					break
				}
			}
		}
	}
}

// syncInverseDrivenBatch 处理批处理里「值由反向字段（auto_generated）持有」的那一半关系。
//
// batchSyncInverseRelations 原本只走正向定义：B 记录通过自动生成的反向字段指向 A 时，
// 这段关系对 A 侧正向字段完全不可见，导入/批量编辑之后 A 仍然是空的，
// 直到有人手动打开那条 A 记录才可能被补上。单条写入路径早已通过
// applyInverseDrivenRelation 处理这种情况，这里用同样的语义补到批处理上。
//
// records 是 B 侧刚写入的记录，Fields 是 B 的字段定义，Data 是 B 的数据。
// 关系方向：反向字段所在模型（B）→ 来源模型（A），写的是 A 上那个正向字段。
// 不接 replace 参数：等价于「并入」，哪怕全量回填也不整体覆盖，理由见多值分支的注释。
func syncInverseDrivenBatch(ctx context.Context, tx *sql.Tx, userID string, records []*modelSyncRecord) {
	modelGroups := make(map[string][]*modelSyncRecord)
	for _, r := range records {
		modelGroups[r.ModelID] = append(modelGroups[r.ModelID], r)
	}

	// cache 以「来源模型（A）的定义 ID」为键，一次批处理里同一个 A 模型只查一次
	cache := make(map[string]*targetModelCache)
	loadSource := func(modelDefID string) *targetModelCache {
		if c, ok := cache[modelDefID]; ok {
			return c
		}
		// 来源模型引用同样允许是业务 model_id（模型导入后的形态），双键解析。
		ms, err := getModelSettingByIDTx(ctx, tx, modelDefID)
		if err != nil {
			cache[modelDefID] = nil
			return nil
		}
		c := &targetModelCache{
			fields:    parseFields(ms.Fields),
			id:        ms.ID,
			tableName: GetPerInstanceTableName(ms),
		}
		cache[modelDefID] = c
		return c
	}

	for modelDefID, group := range modelGroups {
		fields := group[0].Fields

		for _, raw := range fields {
			f, ok := raw.(map[string]any)
			if !ok || toStr(f["type"]) != "relation" {
				continue
			}
			rel, ok := f["relation"].(map[string]any)
			if !ok || !toBool(rel["auto_generated"]) {
				continue
			}
			// 反向字段的值指向「来源模型（A）的实例」。合并后的 model_id 已被正向定义覆盖成
			// A 正向字段指向的模型（B），拿它去加载只会取到当前模型自身，必须用 source_model_id。
			sourceModelID := toStr(rel["source_model_id"])
			if sourceModelID == "" || sourceModelID == modelDefID {
				continue
			}
			src := loadSource(sourceModelID)
			if src == nil {
				continue
			}
			forwardField := getForwardFieldOfSource(src.fields, f)
			if forwardField == nil {
				continue
			}
			forwardName := toStr(forwardField["name"])
			if forwardName == "" {
				continue
			}
			forwardRel, _ := forwardField["relation"].(map[string]any)
			forwardIsMulti := isMultiRelation(toStr(forwardRel["relation_type"]))
			isMulti := isInverseFieldMulti(toStr(rel["relation_type"]))
			fname := toStr(f["name"])

			// 目标 A 实例 → 通过该反向字段指向它的 B 实例集合
			refMap := make(map[string][]string)
			for _, sr := range group {
				if sr.ModelID != modelDefID {
					continue
				}
				ids := extractRelationTargetIDs(sr.Data[fname])
				if !isMulti && len(ids) > 1 {
					ids = ids[:1]
				}
				for _, tid := range ids {
					if tid == "" {
						continue
					}
					refMap[tid] = append(refMap[tid], sr.ID)
				}
			}
			if len(refMap) == 0 {
				continue
			}

			targetIDs := make([]string, 0, len(refMap))
			for tid := range refMap {
				targetIDs = append(targetIDs, tid)
			}
			rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
				SELECT id, data FROM %s WHERE id = ANY($1) FOR UPDATE
			`, src.tableName), pq.Array(targetIDs))
			if err != nil {
				continue
			}

			var pending []pendingUpdate
			for rows.Next() {
				var rowID string
				var rowDataRaw json.RawMessage
				if err := rows.Scan(&rowID, &rowDataRaw); err != nil {
					continue
				}
				var rowData map[string]any
				json.Unmarshal(rowDataRaw, &rowData)

				sourceIDs := refMap[rowID]
				if len(sourceIDs) == 0 {
					continue
				}

				if forwardIsMulti {
					// A 侧多值字段：把它指向的这条 B 记录并进去，保留 A 关联的其它 B。
					// 这里恒为并入、不整体覆盖：本批只是「B 侧填了值的那部分记录」，
					// 覆盖会把 A 上由未出现在本批里的 B 建立的关联抹掉。
					rowData[forwardName] = mergeRelationValue(rowData[forwardName], sourceIDs[0])
				} else {
					// A 侧单值字段（多对一 / 一对一）：这条 A 只能挂一条 B。
					// 若已有别的 B 占着，说明 B 侧改了关联而 A 侧旧镜像还在，直接改写成新值。
					rowData[forwardName] = sourceIDs[0]
				}

				rdJSON, _ := json.Marshal(rowData)
				pending = append(pending, pendingUpdate{
					tableName:  src.tableName,
					rowID:      rowID,
					userID:     userID,
					modelDefID: src.id,
					data:       rdJSON,
				})
			}
			rows.Close()

			for _, u := range pending {
				if err := updateInstanceDataInTables(ctx, tx, u.tableName, u.rowID, u.userID, u.modelDefID, u.data); err != nil {
					break
				}
			}
		}
	}
}

func isValidUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func getPrimaryDisplayFieldName(fields []any) string {
	// Priority 1: Unique and non-relation, non-system field
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok || IsAutoGeneratedRel(f) || toStr(f["type"]) == "relation" {
			continue
		}
		fname := toStr(f["name"])
		if fname == "" || IsSystemField(fname) {
			continue
		}
		if toBool(f["unique"]) {
			return fname
		}
	}
	// Priority 2: Required and non-relation, non-system field
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok || IsAutoGeneratedRel(f) || toStr(f["type"]) == "relation" {
			continue
		}
		fname := toStr(f["name"])
		if fname == "" || IsSystemField(fname) {
			continue
		}
		if toBool(f["required"]) {
			return fname
		}
	}
	// Priority 3: First business non-relation field
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok || IsAutoGeneratedRel(f) || toStr(f["type"]) == "relation" {
			continue
		}
		fname := toStr(f["name"])
		if fname == "" || IsSystemField(fname) {
			continue
		}
		return fname
	}
	// Fallback
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok || IsAutoGeneratedRel(f) {
			continue
		}
		fname := toStr(f["name"])
		if fname != "" {
			return fname
		}
	}
	return ""
}

// pendingRelSlot 关联字段里的一个原始值（实例 ID 或显示值）及其解析结果；id 为空表示暂未匹配到目标实例。
type pendingRelSlot struct {
	raw string
	id  string
}

// pendingRelation 关联字段的延迟解析记录。
// 多文件（多模型）一起导入时，关联值指向的实例可能还没落库（目标模型的数据在另一个文件里，
// 或者两个模型互相引用形成循环），此时不再直接判定整行失败，而是先记下原始值，
// 等本次导入的实例锚点索引齐备 / 目标数据落库后由回填阶段（见 applyDeferredRelations）再解析。
type pendingRelation struct {
	item         *preparedItem  // 归属的待落库数据
	field        map[string]any // 关联字段定义（回填时复核一对一独占约束用）
	fname        string         // 关联字段 name
	label        string         // 关联字段 label（报错/提示用）
	targetDef    string         // 目标模型定义 ID
	targetTable  string         // 目标模型实例物理表
	displayField string         // 目标模型主展示字段
	isMulti      bool           // 一对多/多对多：值为数组
	exclusive    bool           // 独占（一对一/一对多）：回填时仍需校验目标未被占用
	slots        []pendingRelSlot
}

func resolveRelationValues(ctx context.Context, tx *sql.Tx, userID string, fields []any, data map[string]any) []string {
	return resolveRelationValuesWithPlan(ctx, tx, userID, fields, data, false, nil)
}

// relationResolveTarget 返回「关系字段的值属于哪个模型、按哪种关系类型判断单/多值与独占」。
//
// 对正向字段就是它自己的 relation.model_id / relation_type。
// 对自动生成的反向字段（auto_generated=true）同样取它自身的定义：反向字段的值是对端实例 ID，
// 例如 A 的 oneToMany（A 端多选 B）在 B 侧生成的反向字段是 manyToOne，model_id 指向 A。
// 若这里换成对端正向字段的定义，校验目标表会变成当前记录自己的表，用户从表单下拉选的
// 对端实例必然「在目标模型中没有匹配到实例」。
func relationResolveTarget(rel map[string]any) (string, string) {
	return toStr(rel["model_id"]), toStr(rel["relation_type"])
}

// resolveRelationValuesWithPlan 解析关联字段值：把实例 ID 或显示值统一转换为真实实例 ID。
// deferUnmatched=true 时未匹配到的值不计为错误：字段只写入已匹配的部分，原始值记入 pendingOut，
// 交由导入流程的延迟回填阶段处理（多文件导入时跨模型关联不再因导入顺序而整行失败）。
func resolveRelationValuesWithPlan(ctx context.Context, tx *sql.Tx, userID string, fields []any, data map[string]any, deferUnmatched bool, pendingOut *[]*pendingRelation) []string {
	var relErrs []string
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok || toStr(f["type"]) != "relation" {
			continue
		}
		rel, ok := f["relation"].(map[string]any)
		if !ok {
			continue
		}
		// 自动生成的反向字段同样允许填值（双向可写）。但这里不能把整个关系定义换成对端正向字段：
		// 反向字段的值是「对端实例 ID」，目标模型与单/多值语义都以反向字段自身的定义为准
		// （例如 A 的 oneToMany 在 B 侧反向为 manyToOne，B 侧只能选一个 A 实例）。
		// 换成正向定义会让校验目标表变成 B 自己的表，用户从 B 表单下拉里选的 A 实例必然失配。
		// 正向定义只在同步阶段（applyInverseDrivenRelation）使用，此处仅确认来源字段仍然存在。
		if toBool(rel["auto_generated"]) {
			if _, resolved := resolveInverseSourceField(ctx, tx, rel); resolved == nil {
				continue
			}
		}

		targetModelID, relType := relationResolveTarget(rel)
		fname := toStr(f["name"])
		isMulti := isMultiRelation(relType)

		val := data[fname]
		if val == nil {
			continue
		}

		var rawVals []string
		if isMulti {
			switch tv := val.(type) {
			case []any:
				for _, v := range tv {
					rawVals = append(rawVals, fmt.Sprint(v))
				}
			case []string:
				rawVals = append(rawVals, tv...)
			default:
				// 支持逗号分隔字符串（如模版导入 "id1,id2" 或 "名称A,名称B"）
				s := fmt.Sprint(val)
				if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
					var arr []any
					if err := json.Unmarshal([]byte(s), &arr); err == nil {
						for _, item := range arr {
							if itemStr := strings.TrimSpace(fmt.Sprint(item)); itemStr != "" {
								rawVals = append(rawVals, itemStr)
							}
						}
					}
				}
				if len(rawVals) == 0 && s != "" {
					s = strings.TrimPrefix(s, "[")
					s = strings.TrimSuffix(s, "]")
					for _, part := range strings.Split(s, ",") {
						p := strings.TrimSpace(part)
						if p != "" {
							rawVals = append(rawVals, p)
						}
					}
				}
			}
		} else {
			s := fmt.Sprint(val)
			if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
				var arr []any
				if err := json.Unmarshal([]byte(s), &arr); err == nil && len(arr) > 0 {
					s = fmt.Sprint(arr[0])
				} else {
					s = strings.Trim(s, "[] ")
				}
			}
			if s != "" {
				rawVals = append(rawVals, s)
			}
		}
		if len(rawVals) == 0 {
			continue
		}

		var targetMS ModelSetting
		err := tx.QueryRowContext(ctx, `
			SELECT id, model_id, fields FROM model_settings WHERE id=$1 OR model_id=$1 LIMIT 1
		`, targetModelID).Scan(&targetMS.ID, &targetMS.ModelID, &targetMS.Fields)
		if err != nil {
			continue
		}

		targetFields := parseFields(targetMS.Fields)
		displayFieldName := getPrimaryDisplayFieldName(targetFields)
		if displayFieldName == "" {
			continue
		}

		targetTableName := GetPerInstanceTableName(&targetMS)
		// oneToMany 虽是多值字段（A 端多选），但目标 B 仍独占，回填时也需防重复占用。
		// 反向字段必须按对端正向字段的类型判定，否则回填会把已被占用的目标重新写回去。
		exclusive := isExclusiveRelation(relType)
		if toBool(rel["auto_generated"]) {
			exclusive, _ = isInverseExclusiveDriven(ctx, tx, rel)
		}

		// 先按「实例 ID 精确存在」再按「主展示字段值」匹配，两种写法都保留，
		// 便于导入既有环境（ID 锚点）与人工填写的模版（名称锚点）。
		slots := make([]pendingRelSlot, 0, len(rawVals))
		for _, v := range rawVals {
			var rid string
			if isValidUUID(v) {
				// UUID 形态的值也需验证目标确实存在，避免写入悬空外键
				var eid string
				if err := tx.QueryRowContext(ctx, fmt.Sprintf(`
					SELECT id FROM %s WHERE id=$1 LIMIT 1
				`, targetTableName), v).Scan(&eid); err == nil {
					rid = eid
				}
			} else {
				var targetID string
				if err := tx.QueryRowContext(ctx, fmt.Sprintf(`
					SELECT id FROM %s WHERE data->>$1=$2 LIMIT 1
				`, targetTableName), displayFieldName, v).Scan(&targetID); err == nil {
					rid = targetID
				}
			}
			slots = append(slots, pendingRelSlot{raw: v, id: rid})
		}

		deferred := false
		for _, s := range slots {
			if s.id == "" {
				deferred = true
				break
			}
		}
		if deferred && deferUnmatched && pendingOut != nil {
			*pendingOut = append(*pendingOut, &pendingRelation{
				field:        f,
				fname:        fname,
				label:        toStr(f["label"]),
				targetDef:    targetMS.ID,
				targetTable:  targetTableName,
				displayField: displayFieldName,
				isMulti:      isMulti,
				exclusive:    exclusive,
				slots:        slots,
			})
		}

		if isMulti {
			newVals := make([]any, 0, len(slots))
			seen := make(map[string]bool, len(slots))
			for _, s := range slots {
				if s.id == "" || seen[s.id] {
					continue
				}
				seen[s.id] = true
				newVals = append(newVals, s.id)
			}
			data[fname] = newVals
			if !deferUnmatched {
				for _, s := range slots {
					if s.id == "" {
						relErrs = append(relErrs, relationUnmatchedMsg(toStr(f["label"]), s))
					}
				}
			}
		} else if len(slots) > 0 {
			s := slots[0]
			if s.id != "" {
				data[fname] = s.id
			} else {
				data[fname] = ""
				if !deferUnmatched {
					relErrs = append(relErrs, relationUnmatchedMsg(toStr(f["label"]), s))
				}
			}
		}
	}
	return relErrs
}

// relationUnmatchedMsg 关联值未匹配到目标实例的提示文案（保持与原有一致的格式，便于前端按消息归类展示）。
func relationUnmatchedMsg(label string, s pendingRelSlot) string {
	return fmt.Sprintf("关联字段「%s」的值「%s」在目标模型中没有匹配到实例", label, s.raw)
}

func keysOf(m map[string]*ModelSetting) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// AutoMatchRelations 扫描模型的关系字段，根据 match_rules 自动匹配实例并建立关联。
// modelID 为空时扫描所有模型；非空时只扫描该模型（model_settings.id）配置的关系字段，
// 但仍加载全部模型配置用于解析关系目标模型。
func AutoMatchRelations(ctx context.Context, userID, username, modelID string) (int, int, error) {
	log.Printf("[AutoMatch] 开始自动匹配, userID=%s, modelID=%s", userID, modelID)

	var allSettings []ModelSetting
	rows, err := DB.QueryContext(ctx, `SELECT id, model_id, name, fields FROM model_settings`)
	if err != nil {
		log.Printf("[AutoMatch] 查询model_settings失败: %v", err)
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var ms ModelSetting
		if err := rows.Scan(&ms.ID, &ms.ModelID, &ms.Name, &ms.Fields); err != nil {
			log.Printf("[AutoMatch] 扫描model_setting失败: %v", err)
			continue
		}
		ms.UserID = userID
		allSettings = append(allSettings, ms)
	}
	log.Printf("[AutoMatch] 找到 %d 个模型", len(allSettings))

	modelsByID := make(map[string]*ModelSetting, len(allSettings))
	for i := range allSettings {
		modelsByID[allSettings[i].ID] = &allSettings[i]
	}

	// 指定了模型则只扫描该模型的关系字段
	scanSettings := allSettings
	if modelID != "" {
		var filtered []ModelSetting
		for i := range allSettings {
			if allSettings[i].ID == modelID {
				filtered = append(filtered, allSettings[i])
			}
		}
		if len(filtered) == 0 {
			return 0, 0, fmt.Errorf("找不到模型: %s", modelID)
		}
		scanSettings = filtered
	}
	log.Printf("[AutoMatch] 本次扫描 %d 个模型", len(scanSettings))

	var totalMatched, totalAlreadyMatched atomic.Int64

	for _, ms := range scanSettings {
		fields := parseFields(ms.Fields)
		for _, fieldRaw := range fields {
			field, ok := fieldRaw.(map[string]any)
			if !ok {
				continue
			}
			if toStr(field["type"]) != "relation" {
				continue
			}
			rel, ok := field["relation"].(map[string]any)
			if !ok {
				log.Printf("[AutoMatch] 模型 %s 字段 %s: relation解析失败", ms.Name, toStr(field["name"]))
				continue
			}
			if toBool(rel["auto_generated"]) {
				log.Printf("[AutoMatch] 模型 %s 字段 %s: auto_generated=true, 跳过", ms.Name, toStr(field["name"]))
				continue
			}
			matchRulesRaw, _ := rel["match_rules"].([]any)
			log.Printf("[AutoMatch] 模型 %s 字段 %s: match_rules=%v", ms.Name, toStr(field["name"]), matchRulesRaw)
			if len(matchRulesRaw) == 0 {
				log.Printf("[AutoMatch] 模型 %s 字段 %s: 无match_rules, 跳过", ms.Name, toStr(field["name"]))
				continue
			}
			matchMode := toStr(rel["match_mode"])
			if matchMode == "" {
				matchMode = "and"
			}

			// 解析所有规则
			var rules []struct {
				SourceField string
				TargetField string
				Operator    string
			}
			for _, ruleRaw := range matchRulesRaw {
				rule, ok := ruleRaw.(map[string]any)
				if !ok {
					continue
				}
				sf := toStr(rule["source_field"])
				tf := toStr(rule["target_field"])
				op := toStr(rule["operator"])
				if op == "" {
					op = "eq"
				}
				if sf != "" && tf != "" {
					rules = append(rules, struct {
						SourceField string
						TargetField string
						Operator    string
					}{sf, tf, op})
				}
			}
			if len(rules) == 0 {
				continue
			}

			targetModelID := toStr(rel["model_id"])
			log.Printf("[AutoMatch] 模型 %s 字段 %s: targetModelID=%s", ms.Name, toStr(field["name"]), targetModelID)
			targetMS, ok := modelsByID[targetModelID]
			if !ok {
				log.Printf("[AutoMatch] 模型 %s 字段 %s: 找不到目标模型 targetModelID=%s, 已知ID=%v", ms.Name, toStr(field["name"]), targetModelID, keysOf(modelsByID))
				continue
			}

			sourceTableName := GetPerInstanceTableName(&ms)
			targetTableName := GetPerInstanceTableName(targetMS)
			fieldName := toStr(field["name"])

			sourceExists, _ := perInstanceExists(ctx, sourceTableName)
			targetExists, _ := perInstanceExists(ctx, targetTableName)
			log.Printf("[AutoMatch] 模型 %s(%s) -> %s(%s), sourceExists=%v, targetExists=%v, fieldName=%s",
				ms.Name, sourceTableName, targetMS.Name, targetTableName, sourceExists, targetExists, fieldName)
			if !sourceExists || !targetExists {
				log.Printf("[AutoMatch] 表不存在, 跳过")
				continue
			}

			// 关系类型属性只取决于字段配置，提前解析供并发处理使用
			relType := toStr(rel["relation_type"])
			isMulti := isMultiRelation(relType)
			// 独占类型：一对一 / 一对多目标只能被一条源记录绑定；其余类型允许多源共享
			exclusive := isExclusiveRelation(relType)

			// 加载所有目标实例，仅保留 ID 与各规则目标字段的值（不再保留整行数据），
			// 并为每条规则建立哈希索引，把"每个源实例 × 全部目标实例"的暴力比对降为哈希候选 + 精确校验
			type targetInstance struct {
				ID       string
				RuleVals []any
			}
			var targetInstances []targetInstance
			tgtRows, err := DB.QueryContext(ctx, fmt.Sprintf(
				`SELECT id, data FROM %s`, targetTableName))
			if err != nil {
				log.Printf("[AutoMatch] 查询目标表失败: %v", err)
				continue
			}
			for tgtRows.Next() {
				var tgtID string
				var tgtData []byte
				if err := tgtRows.Scan(&tgtID, &tgtData); err != nil {
					continue
				}
				var tgtDataMap map[string]any
				if json.Unmarshal(tgtData, &tgtDataMap) != nil {
					continue
				}
				ruleVals := make([]any, len(rules))
				for j, rule := range rules {
					ruleVals[j] = tgtDataMap[rule.TargetField]
				}
				targetInstances = append(targetInstances, targetInstance{ID: tgtID, RuleVals: ruleVals})
			}
			tgtRows.Close()
			log.Printf("[AutoMatch] 目标实例数: %d", len(targetInstances))
			for i, ti := range targetInstances {
				if i < 3 {
					log.Printf("[AutoMatch] 目标实例[%d] id=%s ruleVals=%v", i, ti.ID, ti.RuleVals)
				}
			}

			ruleIndexes := make([]map[string][]int32, len(rules))
			ruleUnindexable := make([][]int32, len(rules))
			// 子串类运算符（contains / contained_by）无法用相等哈希索引粗筛：目标值与源值不必相等，
			// 不能因为 key 不相等就丢掉候选，否则候选集为空、精确比对永远不执行。
			ruleSubstring := make([]bool, len(rules))
			for j, rule := range rules {
				if rule.Operator == "contains" || rule.Operator == "contained_by" {
					ruleSubstring[j] = true
					continue
				}
				idx := make(map[string][]int32, len(targetInstances))
				var unsIdx []int32
				for i, ti := range targetInstances {
					keys := matchIndexKeys(ti.RuleVals[j])
					if len(keys) == 0 {
						continue // 目标空值不可能与任何源值匹配（与原有校验逻辑一致）
					}
					if keys[0] == indexKeyAll {
						unsIdx = append(unsIdx, int32(i))
						continue
					}
					for _, k := range keys {
						idx[k] = append(idx[k], int32(i))
					}
				}
				ruleIndexes[j] = idx
				ruleUnindexable[j] = unsIdx
			}

			allTargets := make([]int32, len(targetInstances))
			for i := range allTargets {
				allTargets[i] = int32(i)
			}

			// 按规则查候选目标（粗筛保证不漏，精确校验仍走原 ruleMatch 逻辑）
			candidatesForRule := func(j int, sv any) []int32 {
				if ruleSubstring[j] {
					// 子串匹配无法用相等索引缩小范围，候选集必须是全部目标
					return allTargets
				}
				keys := matchIndexKeys(sv)
				if len(keys) == 1 && keys[0] == indexKeyAll {
					return append(append([]int32{}, allTargets...), ruleUnindexable[j]...)
				}
				seen := make(map[int32]struct{}, 16)
				out := make([]int32, 0, 16)
				for _, k := range keys {
					for _, i := range ruleIndexes[j][k] {
						if _, dup := seen[i]; !dup {
							seen[i] = struct{}{}
							out = append(out, i)
						}
					}
				}
				for _, i := range ruleUnindexable[j] {
					if _, dup := seen[i]; !dup {
						seen[i] = struct{}{}
						out = append(out, i)
					}
				}
				return out
			}

			// 独占类型预载占用表（targetID -> 源ID），避免每次成功匹配都全表扫描校验
			var occupied map[string]string
			var occupiedMu sync.Mutex
			if exclusive {
				occupied = make(map[string]string)
				oRows, oErr := DB.QueryContext(ctx, fmt.Sprintf(
					`SELECT id, data->$1 FROM %s WHERE data->$1 IS NOT NULL`, sourceTableName), fieldName)
				if oErr == nil {
					for oRows.Next() {
						var oid string
						var raw []byte
						if oRows.Scan(&oid, &raw) != nil {
							continue
						}
						var v any
						if json.Unmarshal(raw, &v) != nil {
							continue
						}
						for _, s := range scalarStrings(v) {
							if s != "" {
								occupied[s] = oid
							}
						}
					}
					oRows.Close()
				}
			}

			// 单个源实例的匹配与写回处理（worker 池并发调用；每个源实例只被一个 worker 处理，
			// 同一行的不同字段按字段串行，不会互相覆盖）
			processSource := func(srcID string, srcDataMap map[string]any) {
				currentVal := fmt.Sprintf("%v", srcDataMap[fieldName])

				// 候选集合：AND 取各规则候选交集，OR 取并集
				var cands []int32
				if matchMode == "or" {
					set := make(map[int32]struct{})
					for j, rule := range rules {
						sv, ok := srcDataMap[rule.SourceField]
						if !ok || sv == nil || sv == "" {
							continue
						}
						for _, i := range candidatesForRule(j, sv) {
							set[i] = struct{}{}
						}
					}
					if len(set) == 0 {
						return
					}
					cands = make([]int32, 0, len(set))
					for i := range set {
						cands = append(cands, i)
					}
				} else {
					set := make(map[int32]struct{})
					for j, rule := range rules {
						sv, ok := srcDataMap[rule.SourceField]
						if !ok || sv == nil || sv == "" {
							return
						}
						cl := candidatesForRule(j, sv)
						if j == 0 {
							for _, i := range cl {
								set[i] = struct{}{}
							}
						} else {
							next := make(map[int32]struct{}, len(cl))
							for _, i := range cl {
								if _, exists := set[i]; exists {
									next[i] = struct{}{}
								}
							}
							set = next
						}
						if len(set) == 0 {
							return
						}
					}
					cands = make([]int32, 0, len(set))
					for i := range set {
						cands = append(cands, i)
					}
				}
				// 按目标实例加载顺序处理，保持与原有遍历一致的确定性
				sort.Slice(cands, func(a, b int) bool { return cands[a] < cands[b] })

				for _, ci := range cands {
					tgt := targetInstances[ci]

					// 精确校验：与原有逐规则比对逻辑完全一致（索引只做粗筛）
					matched := false
					if matchMode == "or" {
						for j, rule := range rules {
							sv := srcDataMap[rule.SourceField]
							tv := tgt.RuleVals[j]
							if sv == nil || sv == "" || tv == nil || tv == "" {
								continue
							}
							if ruleMatch(rule.Operator, sv, tv) {
								matched = true
								break
							}
						}
					} else {
						matched = true
						for j, rule := range rules {
							sv := srcDataMap[rule.SourceField]
							tv := tgt.RuleVals[j]
							if sv == nil || sv == "" || tv == nil || tv == "" {
								matched = false
								break
							}
							if !ruleMatch(rule.Operator, sv, tv) {
								matched = false
								break
							}
						}
					}

					if !matched {
						continue
					}

					targetID := tgt.ID

					// 单值模式：如果已经是目标ID则跳过
					if !isMulti && currentVal == targetID {
						totalAlreadyMatched.Add(1)
						continue
					}

					var newVal any
					if !isMulti {
						newVal = targetID
					} else {
						var arr []any
						if existing, ok := srcDataMap[fieldName].([]any); ok {
							arr = existing
						}
						alreadyHas := false
						for _, v := range arr {
							if fmt.Sprintf("%v", v) == targetID {
								alreadyHas = true
								break
							}
						}
						if alreadyHas {
							totalAlreadyMatched.Add(1)
							continue
						}
						arr = append(arr, targetID)
						newVal = arr
					}

					// 独占类型：若目标已被其他源实例占用则跳过，避免绕过独占校验产生脏数据。
					// 用预载占用表做粗筛，事务内仍保留数据库再校验兜底
					if exclusive {
						occupiedMu.Lock()
						owner, taken := occupied[targetID]
						occupiedMu.Unlock()
						if taken && owner != srcID {
							totalAlreadyMatched.Add(1)
							continue
						}
					}

					txErr := withRetry(3, ctx, func(tctx context.Context) error {
						ttx, err2 := DB.BeginTx(tctx, nil)
						if err2 != nil {
							return err2
						}
						defer ttx.Rollback()

						// 事务内再校验：独占目标是否仍未被占用（唯一的源记录）
						if exclusive {
							var ownerCount int
							if err2 := ttx.QueryRowContext(tctx, fmt.Sprintf(
								`SELECT COUNT(*) FROM %s WHERE model_definition_id=$1 AND id!=$2 AND (data->$3 ? $4 OR data->>$3=$4)`,
								sourceTableName), ms.ID, srcID, fieldName, targetID).Scan(&ownerCount); err2 == nil && ownerCount > 0 {
								return fmt.Errorf("独占目标已被占用")
							}
						}

						oldRelVal := srcDataMap[fieldName]
						srcDataMap[fieldName] = newVal
						nextJSON, _ := json.Marshal(srcDataMap)
						if _, err2 := ttx.ExecContext(tctx, fmt.Sprintf(
							`UPDATE %s SET data=$1, updated_at=NOW() WHERE id=$2`, sourceTableName), nextJSON, srcID); err2 != nil {
							return err2
						}
						if err2 := recordInstanceChange(tctx, ttx, instanceChangeParams{
							UserID:       userID,
							Username:     username,
							InstanceID:   srcID,
							ModelDefID:   ms.ID,
							ModelID:      ms.ModelID,
							ModelName:    ms.Name,
							InstanceName: instanceDisplayName(fields, srcDataMap),
							Action:       "update",
							Fields:       fields,
							OldData:      map[string]any{fieldName: oldRelVal},
							NewData:      map[string]any{fieldName: newVal},
							Source:       "auto_match",
						}); err2 != nil {
							return err2
						}
						// 同步目标侧反向字段
						if err2 := syncInverseRelationsForInstance(tctx, ttx, userID, ms.ID, fields, srcID, srcDataMap); err2 != nil {
							return err2
						}
						return ttx.Commit()
					})
					if txErr == nil {
						totalMatched.Add(1)
						if exclusive {
							occupiedMu.Lock()
							occupied[targetID] = srcID
							occupiedMu.Unlock()
						}
					} else if !strings.Contains(txErr.Error(), "独占目标已被占用") {
						log.Printf("[AutoMatch] 写回失败 srcID=%s targetID=%s: %v", srcID, targetID, txErr)
					}
					// 单值模式匹配到一个就跳出
					if !isMulti {
						break
					}
				}
			}

			// 遍历源实例：主 goroutine 流式读取，分发给 worker 池并发处理
			srcRows, err := DB.QueryContext(ctx, fmt.Sprintf(
				`SELECT id, data FROM %s`, sourceTableName))
			if err != nil {
				log.Printf("[AutoMatch] 查询源表失败: %v", err)
				continue
			}
			type srcJob struct {
				id   string
				data map[string]any
			}
			jobs := make(chan srcJob, autoMatchQueueSize)
			var wg sync.WaitGroup
			for w := 0; w < autoMatchWorkers; w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for job := range jobs {
						processSource(job.id, job.data)
					}
				}()
			}
			srcCount := 0
			for srcRows.Next() {
				var srcID string
				var srcData []byte
				if err := srcRows.Scan(&srcID, &srcData); err != nil {
					continue
				}
				var srcDataMap map[string]any
				if json.Unmarshal(srcData, &srcDataMap) != nil {
					continue
				}
				srcCount++

				if srcCount <= 3 {
					log.Printf("[AutoMatch] 源实例[%d] id=%s fieldName=%s currentVal=%s data=%v", srcCount, srcID, fieldName, fmt.Sprintf("%v", srcDataMap[fieldName]), srcDataMap)
					for _, rule := range rules {
						log.Printf("[AutoMatch]   规则: srcField=%s -> tgtField=%s, srcDataMap[%s]=%v", rule.SourceField, rule.TargetField, rule.SourceField, srcDataMap[rule.SourceField])
					}
				}

				jobs <- srcJob{id: srcID, data: srcDataMap}
			}
			srcRows.Close()
			close(jobs)
			wg.Wait()
		}
	}

	matchedTotal := int(totalMatched.Load())
	alreadyTotal := int(totalAlreadyMatched.Load())
	log.Printf("[AutoMatch] 自动匹配完成, 新增关联: %d, 已关联: %d", matchedTotal, alreadyTotal)
	return matchedTotal, alreadyTotal, nil
}

// ---- 自动匹配性能优化辅助 ----
const (
	autoMatchWorkers   = 8             // 源实例并发 worker 数
	autoMatchQueueSize = 32            // 源实例任务队列缓冲
	indexKeyAll        = "\x00__all__" // 哨兵 key：该值无法哈希索引（map/对象），需要回退为全量候选
)

// matchIndexKeys 为字段值生成哈希候选 key 列表，用于目标实例索引与源端查询。
// 仅负责粗筛且保证不漏（宁可多给候选），精确判定仍由 ruleMatch/valuesMatch 原逻辑完成。
func matchIndexKeys(v any) []string {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		keys := make([]string, 0, len(x)+1)
		for _, e := range x {
			if e == nil {
				continue
			}
			keys = append(keys, strings.TrimSpace(fmt.Sprintf("%v", e)))
			if eArr, isNested := e.([]any); isNested {
				for _, ee := range eArr {
					if ee == nil {
						continue
					}
					keys = append(keys, strings.TrimSpace(fmt.Sprintf("%v", ee)))
				}
			}
		}
		if len(keys) == 0 {
			// 空数组：valuesMatch 下与另一个空数组按 %v 全等比较，可能匹配，用哨兵 key 保证不漏
			keys = append(keys, "\x00emptyArr")
		}
		return keys
	case map[string]any:
		return []string{indexKeyAll}
	default:
		return []string{strings.TrimSpace(fmt.Sprintf("%v", v))}
	}
}

// scalarStrings 把字段值展开为字符串列表（标量一个，数组逐元素），用于占用表预载。
func scalarStrings(v any) []string {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			if e == nil {
				continue
			}
			out = append(out, strings.TrimSpace(fmt.Sprintf("%v", e)))
		}
		return out
	default:
		return []string{strings.TrimSpace(fmt.Sprintf("%v", v))}
	}
}

// ruleMatch 根据匹配规则的操作符判断两个字段值是否匹配。
// operator 取值：
//   - "in": 包含/成员语义 —— 标量 ∈ 数组（任一侧是数组、另一侧是标量即在数组中），
//     或 数组 与 数组 有交集（任一元素互相包含）
//   - "contains": 字符串包含语义 —— 源字段值包含目标字段值即匹配（单向，
//     与 graph_engine 的 strpos(left, right) 及 graph_progressive 的
//     strings.Contains(sv, tv) 方向一致），数组则任一元素满足包含
//   - "contained_by": 被包含语义 —— 源字段值被目标字段值包含（即目标包含源），
//     与 "contains" 方向相反，数组则任一元素满足包含
//   - 其他("eq",默认): 相等语义（沿用 valuesMatch 的既有行为）
func ruleMatch(operator string, sv, tv any) bool {
	switch operator {
	case "in":
		return valueInArray(sv, tv) || valueInArray(tv, sv) || arraysOverlap(sv, tv)
	case "contains":
		// 源字段值包含目标字段值：valueContains(a, b) 判断 a 是否为 b 的子串，
		// 要表达「源包含目标」，即目标串出现在源串中，故传 (tv, sv)。
		return valueContains(tv, sv)
	case "contained_by":
		// 源字段值被目标字段值包含：源串出现在目标串中。
		return valueContains(sv, tv)
	}
	return valuesMatch(sv, tv)
}

// valueInArray 判断标量 a 是否作为成员存在于数组 b 中。
// 若两侧都是数组或都是标量，返回 false（"in" 中的 "标量 ∈ 数组" 场景）。
func valueInArray(a, b any) bool {
	bArr, bIsArr := b.([]any)
	if !bIsArr {
		return false
	}
	if _, aIsArr := a.([]any); aIsArr {
		return false
	}
	aStr := strings.TrimSpace(fmt.Sprintf("%v", a))
	for _, v := range bArr {
		if strings.TrimSpace(fmt.Sprintf("%v", v)) == aStr {
			return true
		}
	}
	return false
}

// arraysOverlap 判断两个数组是否有交集（存在任一相同元素）。
// 仅当两侧都是数组时才有意义，否则返回 false。
func arraysOverlap(a, b any) bool {
	aArr, aIsArr := a.([]any)
	bArr, bIsArr := b.([]any)
	if !aIsArr || !bIsArr {
		return false
	}
	for _, av := range aArr {
		aStr := strings.TrimSpace(fmt.Sprintf("%v", av))
		for _, bv := range bArr {
			if strings.TrimSpace(fmt.Sprintf("%v", bv)) == aStr {
				return true
			}
		}
	}
	return false
}

// valueContains 判断 a 的字符串是否作为子串出现在 b 中（b 为数组则逐元素判断）。
// 任一侧为空返回 false，避免空串被任何值“包含”而误匹配。
func valueContains(a, b any) bool {
	aStr := ""
	switch x := a.(type) {
	case nil:
		return false
	case []any:
		for _, e := range x {
			if valueContains(e, b) {
				return true
			}
		}
		return false
	default:
		aStr = strings.TrimSpace(fmt.Sprintf("%v", x))
	}
	if aStr == "" {
		return false
	}
	switch x := b.(type) {
	case nil:
		return false
	case []any:
		for _, e := range x {
			if valueContains(aStr, e) {
				return true
			}
		}
		return false
	default:
		bStr := strings.TrimSpace(fmt.Sprintf("%v", x))
		if bStr == "" {
			return false
		}
		return strings.Contains(bStr, aStr)
	}
}

// valuesMatch 判断两个字段值是否匹配。
// 支持场景：
//   - 标量 == 标量：直接字符串相等
//   - 标量 ∈ 数组：标量在数组中即匹配
//   - 数组 ∈ 标量：同上（对称）
//   - 数组 == 数组：回退到字符串全等比较（原有行为）
func valuesMatch(a, b any) bool {
	aArr, aIsArr := a.([]any)
	bArr, bIsArr := b.([]any)

	if !aIsArr && bIsArr {
		aStr := strings.TrimSpace(fmt.Sprintf("%v", a))
		for _, v := range bArr {
			if strings.TrimSpace(fmt.Sprintf("%v", v)) == aStr {
				return true
			}
		}
		return false
	}
	if aIsArr && !bIsArr {
		bStr := strings.TrimSpace(fmt.Sprintf("%v", b))
		for _, v := range aArr {
			if strings.TrimSpace(fmt.Sprintf("%v", v)) == bStr {
				return true
			}
		}
		return false
	}

	return strings.TrimSpace(fmt.Sprintf("%v", a)) == strings.TrimSpace(fmt.Sprintf("%v", b))
}

// ---- 自动匹配后台任务状态 ----
// 任务在服务端后台 goroutine 中运行（不绑定 HTTP 请求上下文），
// 前端刷新页面不会中断任务；通过状态查询接口恢复"匹配中"展示。
type autoMatchTask struct {
	Key            string
	ModelID        string
	Status         string // running / done / error
	Matched        int
	AlreadyMatched int
	Error          string
	StartedAt      time.Time
	FinishedAt     time.Time
	Notified       bool // 结果是否已被前端消费（保证完成/失败提示只弹一次）
}

// AutoMatchRunDDL 自动匹配执行记录表：每次任务一行，手动触发与定时调度都记，
// 让「执行历史」能看到反复运行的留痕（model_settings.auto_match_last_* 只保留最后一次）。
func AutoMatchRunDDL() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS auto_match_runs (
			id TEXT PRIMARY KEY,
			model_setting_id TEXT DEFAULT '',
			model_name TEXT DEFAULT '',
			trigger TEXT DEFAULT 'manual',
			status TEXT DEFAULT 'running',
			matched INTEGER DEFAULT 0,
			already_matched INTEGER DEFAULT 0,
			error TEXT DEFAULT '',
			operator_id TEXT DEFAULT '',
			operator TEXT DEFAULT '',
			started_at TIMESTAMPTZ DEFAULT NOW(),
			finished_at TIMESTAMPTZ
		)`,
		`CREATE INDEX IF NOT EXISTS idx_auto_match_runs_model ON auto_match_runs(model_setting_id, started_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_auto_match_runs_started ON auto_match_runs(started_at DESC)`,
	}
}

// autoMatchModelName 取模型的展示名；查不到时退回 ID，避免历史里出现空列。
func autoMatchModelName(modelID string) string {
	if strings.TrimSpace(modelID) == "" {
		return "全部模型"
	}
	var name string
	if err := DB.QueryRow(`SELECT name FROM model_settings WHERE id=$1`, modelID).Scan(&name); err != nil || name == "" {
		return modelID
	}
	return name
}

func startAutoMatchRun(modelID, trigger, userID, username string) string {
	runID := uuid.New().String()
	_, err := DB.Exec(`INSERT INTO auto_match_runs (id, model_setting_id, model_name, trigger, status, operator_id, operator, started_at)
		VALUES ($1,$2,$3,$4,'running',$5,$6,NOW())`,
		runID, modelID, autoMatchModelName(modelID), trigger, userID, username)
	if err != nil {
		log.Printf("[AutoMatch] 写入执行记录失败: %v", err)
	}
	return runID
}

func finishAutoMatchRun(runID, status string, matched, alreadyMatched int, errText string) {
	if runID == "" {
		return
	}
	if _, err := DB.Exec(`UPDATE auto_match_runs SET status=$1, matched=$2, already_matched=$3, error=$4, finished_at=NOW() WHERE id=$5`,
		status, matched, alreadyMatched, errText, runID); err != nil {
		log.Printf("[AutoMatch] 更新执行记录失败: %v", err)
	}
}

// AutoMatchRunItem 是「执行历史」表格的一行。
type AutoMatchRunItem struct {
	ID             string  `json:"id"`
	ModelSettingID string  `json:"model_setting_id"`
	ModelName      string  `json:"model_name"`
	Trigger        string  `json:"trigger"`
	Status         string  `json:"status"`
	Matched        int     `json:"matched"`
	AlreadyMatched int     `json:"already_matched"`
	Error          string  `json:"error"`
	Operator       string  `json:"operator"`
	StartedAt      string  `json:"started_at"`
	FinishedAt     *string `json:"finished_at"`
}

// ListAutoMatchRunsHandler 查询自动匹配执行历史
// @Summary      自动匹配执行历史
// @Description  分页查询自动匹配任务的执行记录（手动触发与定时调度都在内），可按模型过滤
// @Tags         模型数据
// @Produce      json
// @Param        model_id   query     string  false  "只查该模型（model_settings.id）"
// @Param        page       query     int     false  "页码"
// @Param        page_size  query     int     false  "每页条数，默认 20"
// @Success      200  {object}  map[string]any
// @Security     BearerAuth
// @Router       /model-instances/meta/auto-match/runs [get]
func ListAutoMatchRunsHandler(w http.ResponseWriter, r *http.Request) {
	modelID := strings.TrimSpace(r.URL.Query().Get("model_id"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	where := ""
	args := []any{}
	if modelID != "" {
		where = " WHERE model_setting_id=$1"
		args = append(args, modelID)
	}

	var total int
	if err := DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM auto_match_runs`+where, args...).Scan(&total); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	query := `SELECT id, model_setting_id, model_name, trigger, status, matched, already_matched, error, operator,
			to_char(started_at, 'YYYY-MM-DD HH24:MI:SS'),
			CASE WHEN finished_at IS NOT NULL THEN to_char(finished_at, 'YYYY-MM-DD HH24:MI:SS') END
		FROM auto_match_runs` + where +
		fmt.Sprintf(" ORDER BY started_at DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	args = append(args, pageSize, (page-1)*pageSize)

	rows, err := DB.QueryContext(r.Context(), query, args...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	items := make([]AutoMatchRunItem, 0)
	for rows.Next() {
		var it AutoMatchRunItem
		var finishedAt sql.NullString
		if err := rows.Scan(&it.ID, &it.ModelSettingID, &it.ModelName, &it.Trigger, &it.Status,
			&it.Matched, &it.AlreadyMatched, &it.Error, &it.Operator, &it.StartedAt, &finishedAt); err != nil {
			continue
		}
		if finishedAt.Valid {
			it.FinishedAt = &finishedAt.String
		}
		items = append(items, it)
	}

	totalPages := (total + pageSize - 1) / pageSize
	JsonOK(w, map[string]any{
		"items":       items,
		"total":       total,
		"page":        page,
		"page_size":   pageSize,
		"total_pages": totalPages,
	})
}

var (
	autoMatchTasksMu sync.Mutex
	autoMatchTasks   = map[string]*autoMatchTask{} // key: modelID，空 modelID 用 "__all__"
)

// autoMatchTaskKey 任务 key：按模型区分，同一模型同时只允许一个任务
func autoMatchTaskKey(modelID string) string {
	if strings.TrimSpace(modelID) == "" {
		return "__all__"
	}
	return modelID
}

// StartAutoMatchTask 在后台启动自动匹配任务，同一模型同时只允许一个任务。
// trigger 区分 manual（页面手动触发）/ schedule（定时调度），写进执行历史。
// onFinish 可为 nil；任务结束时回调，定时调度可用它写回执行状态。
// 返回 false 表示该模型已有任务在运行，本次未启动。
func StartAutoMatchTask(userID, username, modelID, trigger string, onFinish func(matched, alreadyMatched int, err error)) bool {
	key := autoMatchTaskKey(modelID)
	autoMatchTasksMu.Lock()
	if t, ok := autoMatchTasks[key]; ok && t.Status == "running" {
		autoMatchTasksMu.Unlock()
		log.Printf("[AutoMatch] 已有任务运行中，跳过重复启动 key=%s", key)
		return false
	}
	task := &autoMatchTask{Key: key, ModelID: modelID, Status: "running", StartedAt: time.Now()}
	autoMatchTasks[key] = task
	autoMatchTasksMu.Unlock()

	runID := startAutoMatchRun(modelID, trigger, userID, username)

	go func() {
		var panicMsg string
		defer func() {
			if v := recover(); v != nil {
				panicMsg = asyncPanicError("auto-match-task", v)
				autoMatchTasksMu.Lock()
				task.Status = "error"
				task.Error = panicMsg
				task.FinishedAt = time.Now()
				autoMatchTasksMu.Unlock()
				finishAutoMatchRun(runID, "error", task.Matched, task.AlreadyMatched, panicMsg)
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		matched, alreadyMatched, err := AutoMatchRelations(ctx, userID, username, modelID)

		autoMatchTasksMu.Lock()
		task.Matched = matched
		task.AlreadyMatched = alreadyMatched
		task.FinishedAt = time.Now()
		if err != nil {
			task.Status = "error"
			task.Error = err.Error()
			log.Printf("[AutoMatch] 任务失败 key=%s: %v", key, err)
		} else {
			task.Status = "done"
		}
		autoMatchTasksMu.Unlock()

		// 执行历史是留痕的唯一处，宁可重复写一次也不能因为里面出问题把结果丢掉
		if err != nil {
			finishAutoMatchRun(runID, "error", matched, alreadyMatched, err.Error())
		} else {
			finishAutoMatchRun(runID, "done", matched, alreadyMatched, "")
		}

		if onFinish != nil {
			onFinish(matched, alreadyMatched, err)
		}
	}()
	return true
}

// AutoMatchRelationsHandler 手动触发关系自动匹配（异步后台任务，立即返回）
// @Summary      自动匹配关系
// @Description  根据配置的 match_rules 在后台自动扫描匹配实例并建立关联；传 model_id 时只匹配该模型配置的关系。任务立即启动并返回，前端通过状态接口轮询进度
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        body  body      map[string]string  false  "{model_id: 模型ID，可选，不传则扫描所有模型}"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Router       /model-instances/meta/auto-match [post]
func AutoMatchRelationsHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	if userID == "" {
		JsonError(w, "未登录", http.StatusUnauthorized)
		return
	}
	username := GetUsername(r)
	// 可选参数 model_id：只匹配当前模型配置的关系；支持 query 参数或 JSON body
	modelID := strings.TrimSpace(r.URL.Query().Get("model_id"))
	if modelID == "" && r.Body != nil {
		var req struct {
			ModelID string `json:"model_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil {
			modelID = strings.TrimSpace(req.ModelID)
		}
	}

	// 后台执行：使用独立 context，页面刷新/请求中断不会影响任务
	if !StartAutoMatchTask(userID, username, modelID, "manual", nil) {
		// 已有任务在运行（例如刷新页面后再次点击），不重复启动
		JsonOK(w, map[string]any{"status": "running", "started": false})
		return
	}

	JsonOK(w, map[string]any{"status": "running", "started": true})
}

// AutoMatchRelationsStatusHandler 查询自动匹配后台任务状态
// @Summary      自动匹配任务状态
// @Description  查询指定模型（或全部模型）最近一次自动匹配任务的状态与结果
// @Tags         模型数据
// @Produce      json
// @Param        model_id  query     string  false  "模型ID，可选；不传查询全量扫描任务"
// @Success      200  {object}  map[string]any
// @Security     BearerAuth
// @Router       /model-instances/meta/auto-match/status [get]
func AutoMatchRelationsStatusHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	if userID == "" {
		JsonError(w, "未登录", http.StatusUnauthorized)
		return
	}
	modelID := strings.TrimSpace(r.URL.Query().Get("model_id"))
	key := autoMatchTaskKey(modelID)

	out := map[string]any{"status": "idle"}
	autoMatchTasksMu.Lock()
	if t, ok := autoMatchTasks[key]; ok {
		out = map[string]any{
			"status":          t.Status,
			"matched":         t.Matched,
			"already_matched": t.AlreadyMatched,
			"error":           t.Error,
			"started_at":      t.StartedAt.Format(time.RFC3339),
			"finished_at":     t.FinishedAt.Format(time.RFC3339),
		}
		// 任务已结束且结果尚未被任何页面消费：返回 result_ready 让前端补弹提示（仅一次）
		if (t.Status == "done" || t.Status == "error") && !t.Notified {
			t.Notified = true
			out["result_ready"] = true
		}
	}
	autoMatchTasksMu.Unlock()
	JsonOK(w, out)
}
