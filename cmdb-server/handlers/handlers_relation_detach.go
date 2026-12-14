package handlers

// 本文件实现「双向解除关联关系」：支持从关系的目标模型（B 侧）删除由源模型（A 侧）
// 自动生成的反向关系字段。
//
// 背景：关系字段是成对存在的——A 模型建一个正向关系字段后，syncInverseRelations 会在 B 模型
// 里托管生成一个 auto_generated=true 的反向字段。历史上只有 A 侧能删，于是留下两类脏数据：
//  1. A 侧正向字段已经没了（手工删字段、模型重建后 uuid 变了、迁移导入改了 id），
//     但 B 侧的反向字段定义与实例数据仍然残留，且用户没有任何入口清理；
//  2. 从 A 侧删掉正向字段时，只会移除 B 侧的字段定义，B 侧实例数据里的关联值不会被清理。
//
// 这里提供一个无论从哪一侧发起都会「双向解除」的接口：定位正向字段 + 它生成的所有反向字段，
// 一并从模型定义里删除，并清理各模型实例数据里对应的关联值。
// 若关系两侧仍有真实关联数据且源关系还「活着」（正向字段还在），则先返回拦截提示，
// 要求用户先清理实例数据；只有源侧已经找不到对应关系（纯历史脏数据）时才允许连带清数据删除。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/lib/pq"
)

// 解除关系的三种返回状态
const (
	detachStatusNeedConfirm = "need_confirm" // 预览：可以删，等待用户确认
	detachStatusBlocked     = "blocked"      // 拦截：关系下仍有数据，必须先清理数据
	detachStatusDeleted     = "deleted"      // 已删除
)

// detachRelationTarget 描述一次「解除关系」需要动到的一个「模型 + 关系字段」。
type detachRelationTarget struct {
	ModelRowID string `json:"model_row_id"`
	ModelID    string `json:"model_id"`
	ModelName  string `json:"model_name"`
	FieldID    string `json:"field_id"`
	FieldName  string `json:"field_name"`
	FieldLabel string `json:"field_label"`
	IsAutoGen  bool   `json:"is_auto_generated"`
	// DataCount 是仍有取值的行数；其中 AliveCount 还指向存在的实例（界面上能看到），
	// DanglingCount 是对端实例已被删除的残留值（界面上看不到，只能随关系一起清掉）。
	DataCount     int      `json:"data_count"`
	AliveCount    int      `json:"alive_count"`
	DanglingCount int      `json:"dangling_count"`
	Samples       []string `json:"samples,omitempty"`

	peerRef  string // relation.model_id，指向的对端模型（uuid 或业务 model_id）
	labelKey string // 本模型的展示字段（relation.local_display_field），用于取样例数据名称
}

// modelFieldRow 只加载「解除关系」需要的模型定义列，避免各处重复拼 SELECT。
type modelFieldRow struct {
	rowID       string
	userID      string
	modelID     string
	name        string
	fieldsRaw   json.RawMessage
	fields      []any
	instanceTbl string
}

// 允许为 NULL 的列一律 COALESCE：Scan 到 string 时整行会报错，
// 那样模型就像「不存在」一样被跳过，关系清理会静默失效。
const modelFieldRowColumns = `id, COALESCE(user_id, ''), COALESCE(model_id, ''), COALESCE(name, ''), fields`

func fillModelFieldRow(scanner interface{ Scan(...any) error }) (*modelFieldRow, error) {
	var row modelFieldRow
	if err := scanner.Scan(&row.rowID, &row.userID, &row.modelID, &row.name, &row.fieldsRaw); err != nil {
		return nil, err
	}
	row.fields = parseFields(row.fieldsRaw)
	row.instanceTbl = GetPerInstanceTableNameByModelID(row.modelID)
	return &row, nil
}

// loadModelFieldRow 按「模型主键 uuid 或业务 model_id」读取模型定义；forUpdate 时加行锁。
func loadModelFieldRow(ctx context.Context, tx *sql.Tx, key string, forUpdate bool) (*modelFieldRow, error) {
	query := fmt.Sprintf(`SELECT %s FROM model_settings WHERE (id=$1 OR model_id=$1) LIMIT 1`, modelFieldRowColumns)
	if forUpdate {
		query = fmt.Sprintf(`SELECT %s FROM model_settings WHERE (id=$1 OR model_id=$1) FOR UPDATE`, modelFieldRowColumns)
	}
	return fillModelFieldRow(tx.QueryRowContext(ctx, query, key))
}

// findModelFieldRowByName 按模型名称兜底定位（迁移导入的模型可能只留了 source_model_name）。
func findModelFieldRowByName(ctx context.Context, tx *sql.Tx, name string) (*modelFieldRow, error) {
	return fillModelFieldRow(tx.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM model_settings WHERE name=$1 ORDER BY updated_at DESC LIMIT 1`, modelFieldRowColumns), name))
}

// listAllModelFieldRows 扫描全部模型定义，用于找出某个正向字段在其他模型里托管生成的反向字段。
func listAllModelFieldRows(ctx context.Context, tx *sql.Tx) ([]*modelFieldRow, error) {
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM model_settings`, modelFieldRowColumns))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*modelFieldRow
	for rows.Next() {
		row, err := fillModelFieldRow(rows)
		if err != nil {
			continue
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

// modelRefKeysOf 返回一个模型可能被其它模型引用的全部键（主键 uuid / 业务 model_id）。
// 历史数据里 source_model_id 两种取值都出现过，匹配时必须双键兼容。
func modelRefKeysOf(rowID, modelID string) []string {
	var keys []string
	for _, k := range []string{strings.TrimSpace(rowID), strings.TrimSpace(modelID)} {
		if k != "" && !contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// sourceModelKeysOfInverseField 反向字段 relation 里记录源模型的几个可能位置：
// 首选 source_model_id，兼容只有 model_id（旧数据）或只有 source_model_name（跨环境导入）的情况。
func sourceModelKeysOfInverseField(rel map[string]any) []string {
	var keys []string
	for _, k := range []string{
		strings.TrimSpace(toStr(rel["source_model_id"])),
		strings.TrimSpace(toStr(rel["model_id"])),
	} {
		if k != "" && !contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// findRelationFieldByKey 按字段 id 或字段名定位字段（前端传 id，历史数据可能只有名字）。
func findRelationFieldByKey(fields []any, key string) map[string]any {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if toStr(f["id"]) == key || toStr(f["name"]) == key {
			return f
		}
	}
	return nil
}

// findSourceFieldOfInverse 在源模型的字段里找反向字段对应的正向关系字段：先按 id，再按名字兜底。
func findSourceFieldOfInverse(sourceFields []any, sourceFieldID, sourceFieldName string) map[string]any {
	sourceFieldID = strings.TrimSpace(sourceFieldID)
	sourceFieldName = strings.TrimSpace(sourceFieldName)
	if sourceFieldID != "" {
		for _, raw := range sourceFields {
			f, ok := raw.(map[string]any)
			if !ok || toStr(f["type"]) != "relation" {
				continue
			}
			if toStr(f["id"]) == sourceFieldID && !IsAutoGeneratedRel(f) {
				return f
			}
		}
	}
	if sourceFieldName != "" {
		for _, raw := range sourceFields {
			f, ok := raw.(map[string]any)
			if !ok || toStr(f["type"]) != "relation" {
				continue
			}
			if toStr(f["name"]) == sourceFieldName && !IsAutoGeneratedRel(f) {
				return f
			}
		}
	}
	return nil
}

// inverseBelongsToSourceField 判断一个自动生成的反向字段是否由指定正向字段托管。
func inverseBelongsToSourceField(field map[string]any, sourceModelKeys []string, sourceFieldID, sourceFieldName string) bool {
	if toStr(field["type"]) != "relation" || !IsAutoGeneratedRel(field) {
		return false
	}
	rel, ok := field["relation"].(map[string]any)
	if !ok {
		return false
	}
	if len(sourceModelKeys) > 0 {
		keys := sourceModelKeysOfInverseField(rel)
		if len(keys) == 0 {
			return false
		}
		matched := false
		for _, k := range keys {
			if contains(sourceModelKeys, k) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	sourceFieldID = strings.TrimSpace(sourceFieldID)
	sourceFieldName = strings.TrimSpace(sourceFieldName)
	if sourceFieldID != "" && toStr(rel["source_field_id"]) == sourceFieldID {
		return true
	}
	if sourceFieldID != "" && strings.TrimSpace(toStr(rel["source_field_id"])) != "" {
		// 记录了 source_field_id 但对不上，说明不是同一个正向字段，不能再靠名字误伤
		return false
	}
	return sourceFieldName != "" && toStr(rel["source_field_name"]) == sourceFieldName
}

// relationDataInnerSelect 逐行判定关系字段是否有值、以及值里还指向着多少个「仍然存在的对端实例」。
// 关系值有两种形态：单值（字符串 id）与多值（数组），空串 / 空数组都视为「无数据」。
// alive_refs 用来把「真正生效的关联」和「对端实例已被删除的悬空引用」区分开：
// 悬空引用在实例列表里显示为空、反向字段在表单里又是只读的，用户既看不到也清不掉，
// 不能把它算成「关系下有数据」，否则删除关系会被一条界面里根本不存在的数据卡死。
func relationDataInnerSelect(tableName, peerTable string) string {
	return fmt.Sprintf(`
		SELECT t.id,
		       COALESCE(NULLIF(btrim(t.data ->> $2), ''), t.id) AS label,
		       (t.data -> $1 IS NOT NULL
		        AND CASE
		              WHEN jsonb_typeof(t.data -> $1) = 'array'  THEN jsonb_array_length(t.data -> $1) > 0
		              WHEN jsonb_typeof(t.data -> $1) = 'string' THEN btrim(t.data ->> $1) <> ''
		              ELSE FALSE
		            END) AS has_value,
		       (SELECT COUNT(*)
		        FROM %s p
		        WHERE p.id IN (
		            SELECT btrim(v)
		            FROM unnest(CASE
		                          WHEN jsonb_typeof(t.data -> $1) = 'array'
		                              THEN ARRAY(SELECT jsonb_array_elements_text(t.data -> $1))
		                          ELSE ARRAY[btrim(t.data ->> $1)]
		                        END) AS u(v)
		            WHERE btrim(v) <> ''
		        )) AS alive_refs
		FROM %s t`, peerTable, tableName)
}

// relationDataBreakdownSQL 返回（仍指向有效实例的行数, 只含悬空引用的行数）。
func relationDataBreakdownSQL(tableName, peerTable string) string {
	return fmt.Sprintf(`
		SELECT COUNT(*) FILTER (WHERE has_value AND alive_refs > 0),
		       COUNT(*) FILTER (WHERE has_value AND alive_refs = 0)
		FROM (%s) s`, relationDataInnerSelect(tableName, peerTable))
}

// relationDataSampleSQL 取几条仍然有效的关联数据标识，用于提示用户去哪里清理。
func relationDataSampleSQL(tableName, peerTable string) string {
	return fmt.Sprintf(`
		SELECT label
		FROM (%s) s
		WHERE has_value AND alive_refs > 0
		ORDER BY label
		LIMIT $3`, relationDataInnerSelect(tableName, peerTable))
}

// relationDataCountSQL 统计实例表中该关系字段仍有取值的行数。
// 关系值有两种形态：单值（字符串）与多值（数组），空串 / 空数组都视为「无数据」。
func relationDataCountSQL(tableName string) string {
	return fmt.Sprintf(`
		SELECT COUNT(*) FROM %s
		WHERE data -> $1 IS NOT NULL
		  AND CASE
				WHEN jsonb_typeof(data -> $1) = 'array'  THEN jsonb_array_length(data -> $1) > 0
				WHEN jsonb_typeof(data -> $1) = 'string' THEN btrim(data ->> $1) <> ''
				ELSE FALSE
		      END`, tableName)
}

// relationDataClearSQL 删除实例数据里的某个关系字段键（系统清理，不刷新 updated_at）。
// 用 `data -> $1 IS NOT NULL` 而不是 `data ? $1`，避免与部分驱动/工具的占位符语法混淆。
func relationDataClearSQL(tableName string) string {
	return fmt.Sprintf(`UPDATE %s SET data = data - $1 WHERE data -> $1 IS NOT NULL`, tableName)
}

func countRelationDataRows(ctx context.Context, tx *sql.Tx, tableName, fieldName string) int {
	if strings.TrimSpace(fieldName) == "" {
		return 0
	}
	exists, err := perInstanceTableExists(ctx, tx, tableName)
	if err != nil || !exists {
		// 模型还没有实例表，说明没有数据需要统计/清理
		return 0
	}
	var count int
	if err := tx.QueryRowContext(ctx, relationDataCountSQL(tableName), fieldName).Scan(&count); err != nil {
		log.Printf("[解除关系] 统计 %s.%s 关联数据失败：%v", tableName, fieldName, err)
		return 0
	}
	return count
}

// instanceTableOfModelRef 把 relation 里记的对端模型标识（主键 uuid 或业务 model_id）解析成实例表名。
// 对端模型已被删除、或模型还在但实例表没建，都返回 ""：此时值不可能还指向有效实例。
func instanceTableOfModelRef(ctx context.Context, tx *sql.Tx, ref string, cache map[string]string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if tbl, ok := cache[ref]; ok {
		return tbl
	}
	tbl := ""
	if row, err := loadModelFieldRow(ctx, tx, ref, false); err == nil {
		if exists, err := perInstanceTableExists(ctx, tx, row.instanceTbl); err == nil && exists {
			tbl = row.instanceTbl
		}
	}
	cache[ref] = tbl
	return tbl
}

// relationDataBreakdown 拆出「有效关联」与「悬空引用」各多少行。
// 统计失败时保守地把全部数据算成有效数据，避免误删还在用的关系。
func relationDataBreakdown(ctx context.Context, tx *sql.Tx, tableName, fieldName, peerTable string) (alive, dangling int) {
	if strings.TrimSpace(fieldName) == "" {
		return 0, 0
	}
	exists, err := perInstanceTableExists(ctx, tx, tableName)
	if err != nil || !exists {
		return 0, 0
	}
	if peerTable == "" {
		return 0, countRelationDataRows(ctx, tx, tableName, fieldName)
	}
	if err := tx.QueryRowContext(ctx, relationDataBreakdownSQL(tableName, peerTable), fieldName, "").Scan(&alive, &dangling); err != nil {
		log.Printf("[解除关系] 拆分统计 %s.%s 关联数据失败：%v", tableName, fieldName, err)
		return countRelationDataRows(ctx, tx, tableName, fieldName), 0
	}
	return alive, dangling
}

// relationDataSamples 取几条有效关联数据的标识，提示文案里告诉用户去哪儿清理。
func relationDataSamples(ctx context.Context, tx *sql.Tx, tableName, fieldName, peerTable, labelKey string, limit int) []string {
	if strings.TrimSpace(fieldName) == "" || peerTable == "" {
		return nil
	}
	if strings.TrimSpace(labelKey) == "" {
		labelKey = "name"
	}
	rows, err := tx.QueryContext(ctx, relationDataSampleSQL(tableName, peerTable), fieldName, labelKey, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var samples []string
	for rows.Next() {
		var label string
		if err := rows.Scan(&label); err != nil || label == "" {
			continue
		}
		samples = append(samples, label)
	}
	return samples
}

// resolveInverseSource 定位反向字段对应的「源模型 + 正向字段」。
// 返回的 sourceRow 可能不为空但 sourceField 为空（源模型还在、正向字段已被删除），
// 这两种情况都属于「源侧关系已不存在」的脏数据。
func resolveInverseSource(ctx context.Context, tx *sql.Tx, rel map[string]any) (*modelFieldRow, map[string]any) {
	candidates := sourceModelKeysOfInverseField(rel)
	var fallbackName = strings.TrimSpace(toStr(rel["source_model_name"]))

	var sourceRow *modelFieldRow
	for _, key := range candidates {
		row, err := loadModelFieldRow(ctx, tx, key, true)
		if err != nil {
			continue
		}
		sourceRow = row
		if field := findSourceFieldOfInverse(row.fields, toStr(rel["source_field_id"]), toStr(rel["source_field_name"])); field != nil {
			return row, field
		}
	}
	if sourceRow == nil && fallbackName != "" {
		// 跨环境导入后 uuid 变了：按源模型名称再找一次
		row, err := findModelFieldRowByName(ctx, tx, fallbackName)
		if err == nil {
			sourceRow = row
			if field := findSourceFieldOfInverse(row.fields, toStr(rel["source_field_id"]), toStr(rel["source_field_name"])); field != nil {
				return row, field
			}
		}
	}
	return sourceRow, nil
}

// detachModelEdit 汇总「同一个模型上要做的所有删除」，保证一个模型只写回一次 fields。
type detachModelEdit struct {
	row       *modelFieldRow
	dropIDs   map[string]bool
	dropNames map[string]bool
	targets   []detachRelationTarget
}

func newDetachModelEdit(row *modelFieldRow) *detachModelEdit {
	return &detachModelEdit{
		row:       row,
		dropIDs:   map[string]bool{},
		dropNames: map[string]bool{},
	}
}

func (e *detachModelEdit) addTarget(field map[string]any) {
	id := strings.TrimSpace(toStr(field["id"]))
	name := strings.TrimSpace(toStr(field["name"]))
	if id == "" && name == "" {
		return
	}
	for _, t := range e.targets {
		if (id != "" && t.FieldID == id) || (name != "" && t.FieldName == name) {
			return
		}
	}
	rel, _ := field["relation"].(map[string]any)
	// 空键不能作为删除依据，否则会把其它无 id/无名的字段一起误删
	if id != "" {
		e.dropIDs[id] = true
	}
	if name != "" {
		e.dropNames[name] = true
	}
	e.targets = append(e.targets, detachRelationTarget{
		ModelRowID: e.row.rowID,
		ModelID:    e.row.modelID,
		ModelName:  e.row.name,
		FieldID:    id,
		FieldName:  name,
		FieldLabel: firstNotEmpty(toStr(field["label"]), name),
		IsAutoGen:  IsAutoGeneratedRel(field),
		peerRef:    strings.TrimSpace(toStr(rel["model_id"])),
		labelKey:   firstNotEmpty(strings.TrimSpace(toStr(rel["local_display_field"])), "name"),
	})
}

func firstNotEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// nextFieldsJSON 生成删掉指定字段后的 fields 定义。
// 空值告警字段（按字段名配置）由 removeFieldsFromModelRow 在 SQL 侧一并摘除。
func (e *detachModelEdit) nextFieldsJSON() json.RawMessage {
	var nextFields []any
	for _, raw := range e.row.fields {
		f, ok := raw.(map[string]any)
		if !ok {
			nextFields = append(nextFields, raw)
			continue
		}
		if e.dropIDs[toStr(f["id"])] || e.dropNames[toStr(f["name"])] {
			continue
		}
		nextFields = append(nextFields, raw)
	}
	if nextFields == nil {
		nextFields = []any{}
	}
	fieldsJSON, _ := json.Marshal(nextFields)
	return fieldsJSON
}

func (e *detachModelEdit) removedNames() []string {
	var names []string
	for name := range e.dropNames {
		if strings.TrimSpace(name) != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// removeFieldsFromModelRow 写回模型定义，并把引用了这些字段名的空值告警配置摘掉。
// 空值告警是按字段名配置的，字段删掉后如果还留着名字，告警任务会把「字段不存在」
// 当成「值为空」一直误报。
func removeFieldsFromModelRow(ctx context.Context, tx *sql.Tx, modelRowID string, fieldsJSON json.RawMessage, removedNames []string) error {
	// null_alert_fields 在历史数据里有三种形态：缺省(NULL)、JSONB 的 null、方括号数组。
	// 前两种 COALESCE 都处理不到——COALESCE 只认 SQL NULL，JSONB 的 null 仍会被当成
	// 标量交给 jsonb_array_elements_text，报 cannot extract elements from a scalar (22023)。
	// 一旦报错，整条事务进入 aborted，调用方后续每条语句都变成 25P02。
	// 因此用 jsonb_typeof 判断，非数组一律当作空数组。
	res, err := tx.ExecContext(ctx, `
		UPDATE model_settings
		SET fields = $1,
		    null_alert_fields = CASE
		        WHEN jsonb_typeof(null_alert_fields) = 'array' THEN COALESCE((
		            SELECT jsonb_agg(v)
		            FROM jsonb_array_elements_text(null_alert_fields) AS v
		            WHERE NOT (v = ANY($2::text[]))
		        ), '[]'::jsonb)
		        ELSE '[]'::jsonb
		    END,
		    updated_at = NOW()
		WHERE id = $3`, fieldsJSON, pq.Array(removedNames), modelRowID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("模型 %s 已不存在，字段删除未生效", modelRowID)
	}
	return nil
}

// clearDetachedRelationData 清理模型实例表中已删除关系字段残留的关联值。
// 关系数据只存在实例的 data JSONB 里，字段定义删掉后这些键就成了谁也看不到的脏数据，
// 必须同时删除，否则模型再次创建同名字段时会读到旧值。
func clearDetachedRelationData(ctx context.Context, tx *sql.Tx, tableName string, fieldNames []string) error {
	if len(fieldNames) == 0 {
		return nil
	}
	exists, err := perInstanceTableExists(ctx, tx, tableName)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	for _, name := range fieldNames {
		if strings.TrimSpace(name) == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, relationDataClearSQL(tableName), name); err != nil {
			return fmt.Errorf("清理 %s 的关联数据失败：%w", tableName, err)
		}
	}
	return nil
}

// buildDetachEdits 计算「解除某个关系字段」要动到的全部模型字段集合。
func buildDetachEdits(ctx context.Context, tx *sql.Tx, local *modelFieldRow, field map[string]any) (map[string]*detachModelEdit, bool, error) {
	rel, _ := field["relation"].(map[string]any)
	edits := map[string]*detachModelEdit{}
	editFor := func(row *modelFieldRow) *detachModelEdit {
		if e, ok := edits[row.rowID]; ok {
			return e
		}
		e := newDetachModelEdit(row)
		edits[row.rowID] = e
		return e
	}

	if !IsAutoGeneratedRel(field) {
		// 从正向一侧发起：删掉本模型的字段 + 它在其它模型里托管生成的所有反向字段
		editFor(local).addTarget(field)
		others, err := listAllModelFieldRows(ctx, tx)
		if err != nil {
			return nil, false, err
		}
		keys := modelRefKeysOf(local.rowID, local.modelID)
		for _, row := range others {
			for _, raw := range row.fields {
				f, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if inverseBelongsToSourceField(f, keys, toStr(field["id"]), toStr(field["name"])) {
					editFor(row).addTarget(f)
				}
			}
		}
		return edits, true, nil
	}

	// 从反向一侧（B 模型）发起
	sourceRow, sourceField := resolveInverseSource(ctx, tx, rel)
	sourceAlive := sourceRow != nil && sourceField != nil

	all, err := listAllModelFieldRows(ctx, tx)
	if err != nil {
		return nil, false, err
	}

	if sourceAlive {
		// 源关系还在：正向字段 + 它生成的全部反向字段（含本模型这个）一起删除
		editFor(local).addTarget(field)
		keys := modelRefKeysOf(sourceRow.rowID, sourceRow.modelID)
		for _, row := range all {
			for _, raw := range row.fields {
				f, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if inverseBelongsToSourceField(f, keys, toStr(sourceField["id"]), toStr(sourceField["name"])) {
					editFor(row).addTarget(f)
				}
			}
		}
		// 正向字段所在的源模型也要改（若它本身不在上面的扫描里）
		e := editFor(sourceRow)
		e.addTarget(sourceField)
		return edits, true, nil
	}

	// 源侧关系已经不存在（历史脏数据）：把指向同一 (源模型, 源字段) 的残留反向字段一并清理
	editFor(local).addTarget(field)
	keys := sourceModelKeysOfInverseField(rel)
	sourceFieldID := strings.TrimSpace(toStr(rel["source_field_id"]))
	sourceFieldName := strings.TrimSpace(toStr(rel["source_field_name"]))
	if len(keys) > 0 && (sourceFieldID != "" || sourceFieldName != "") {
		for _, row := range all {
			for _, raw := range row.fields {
				f, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if inverseBelongsToSourceField(f, keys, sourceFieldID, sourceFieldName) {
					editFor(row).addTarget(f)
				}
			}
		}
	}
	return edits, false, nil
}

// applyDetachEdits 写回模型定义并清理实例数据中的关联值。
func applyDetachEdits(ctx context.Context, tx *sql.Tx, edits map[string]*detachModelEdit) error {
	for _, e := range edits {
		if err := clearDetachedRelationData(ctx, tx, e.row.instanceTbl, e.removedNames()); err != nil {
			return err
		}
		if err := removeFieldsFromModelRow(ctx, tx, e.row.rowID, e.nextFieldsJSON(), e.removedNames()); err != nil {
			return fmt.Errorf("更新模型 %s 的字段定义失败：%w", e.row.name, err)
		}
	}
	return nil
}

func summarizeDetachTargets(edits map[string]*detachModelEdit) []detachRelationTarget {
	var targets []detachRelationTarget
	for _, e := range edits {
		targets = append(targets, e.targets...)
	}
	// map 遍历顺序随机，排序保证提示文案与前端展示稳定
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].ModelName != targets[j].ModelName {
			return targets[i].ModelName < targets[j].ModelName
		}
		return targets[i].FieldName < targets[j].FieldName
	})
	return targets
}

// detachSampleLimit 拦截提示里最多列出几条样例数据，够用户定位即可，避免文案过长。
const detachSampleLimit = 5

func formatDetachTargets(targets []detachRelationTarget, withSamples bool) string {
	var parts []string
	for _, t := range targets {
		name := firstNotEmpty(t.ModelName, t.ModelID)
		label := firstNotEmpty(t.FieldLabel, t.FieldName)
		text := fmt.Sprintf("模型「%s」·字段「%s」%d 条", name, label, t.DataCount)
		if withSamples && len(t.Samples) > 0 {
			shown := t.Samples
			suffix := ""
			if len(shown) > detachSampleLimit {
				suffix = " …"
				shown = shown[:detachSampleLimit]
			}
			text += fmt.Sprintf("（%s%s）", strings.Join(shown, "、"), suffix)
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "、")
}

// danglingNote 说明有多少关联值是「界面看不到的脏数据」，避免用户以为系统在瞎报。
func danglingNote(dangling int, withDangling []detachRelationTarget) string {
	if dangling <= 0 {
		return ""
	}
	return fmt.Sprintf(" 另外发现 %d 条关联值指向的实例已被删除（%s）：这类数据在实例列表里显示为空、"+
		"反向字段在表单里又是只读的，无法手动清理，本次删除会一并清除。",
		dangling, formatDetachTargets(withDangling, false))
}

func buildDetachConfirmMessage(targets []detachRelationTarget, local detachRelationTarget, sourceAlive, isAutoGen bool, sourceName string, total, dangling int, withDangling []detachRelationTarget) string {
	localLabel := firstNotEmpty(local.FieldLabel, local.FieldName)
	if !sourceAlive {
		sourceDesc := "源模型"
		if sourceName != "" {
			sourceDesc = fmt.Sprintf("源模型「%s」", sourceName)
		}
		if total > 0 {
			return fmt.Sprintf("反向字段「%s」属于历史遗留关系：%s中已不存在对应的关系定义。"+
				"删除会一并移除本模型的反向字段并清理 %d 条实例中残留的关联数据，该操作不可恢复。确认删除？",
				localLabel, sourceDesc, total)
		}
		return fmt.Sprintf("反向字段「%s」属于历史遗留关系：%s中已不存在对应的关系定义，确认删除该残留字段？",
			localLabel, sourceDesc)
	}
	if isAutoGen {
		var others []string
		for _, t := range targets {
			if t.FieldID == local.FieldID && t.FieldName == local.FieldName {
				continue
			}
			kind := "正向关系"
			if t.IsAutoGen {
				kind = "反向关系"
			}
			others = append(others, fmt.Sprintf("模型「%s」的%s字段「%s」",
				firstNotEmpty(t.ModelName, t.ModelID), kind, firstNotEmpty(t.FieldLabel, t.FieldName)))
		}
		if len(others) == 0 {
			return fmt.Sprintf("确认解除反向字段「%s」？本模型与该模型的关联关系会同时从两侧移除。%s",
				localLabel, danglingNote(dangling, withDangling))
		}
		return fmt.Sprintf("解除该关系会同时删除另一侧的 %d 个字段：%s。%s确认解除？",
			len(others), strings.Join(others, "、"), danglingNote(dangling, withDangling))
	}
	otherCount := len(targets) - 1
	if otherCount < 0 {
		otherCount = 0
	}
	return fmt.Sprintf("删除关系字段「%s」会同时移除对端模型中自动生成的反向字段（共 %d 个）。%s确认解除？",
		localLabel, otherCount, danglingNote(dangling, withDangling))
}

// @Summary      解除模型的关联关系
// @Description  从任意一侧（含自动生成反向字段所在的 B 模型）双向解除关系字段；
// @Description  未确认时返回影响面预览，关系下仍有「指向存在实例」的数据且源关系存在时返回拦截提示；
// @Description  对端实例已被删除的悬空关联值不会拦截删除，会随关系一并清理
// @Tags         模型配置
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Model Setting ID or Model ID"
// @Param        body  body      object  true  "{field_id, confirmed}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      404   {object}  map[string]string
// @Failure      409   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /models/{id}/relation-fields/detach [post]
func DetachModelRelationField(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	if userID == "" {
		JsonError(w, "未登录", 401)
		return
	}
	id := strings.TrimSpace(mux.Vars(r)["id"])

	var body struct {
		FieldID   string `json:"field_id"`
		FieldName string `json:"field_name"`
		Confirmed bool   `json:"confirmed"`
	}
	if r.Body != nil {
		// 允许空 body（只靠 query 传参的调用方式）
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			JsonError(w, "请求数据格式错误", 400)
			return
		}
	}
	fieldKey := firstNotEmpty(body.FieldID, r.URL.Query().Get("field_id"), body.FieldName, r.URL.Query().Get("field_name"))
	if id == "" || fieldKey == "" {
		JsonError(w, "缺少模型或关系字段参数", 400)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	local, err := loadModelFieldRow(ctx, tx, id, true)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			JsonError(w, "模型不存在", 404)
			return
		}
		JsonError(w, err.Error(), 500)
		return
	}

	field := findRelationFieldByKey(local.fields, fieldKey)
	if field == nil {
		JsonError(w, "要删除的关系字段不存在，请刷新页面后重试", 404)
		return
	}
	if toStr(field["type"]) != "relation" {
		JsonError(w, "该字段不是关系字段，请在字段列表中删除", 400)
		return
	}
	rel, ok := field["relation"].(map[string]any)
	if !ok {
		rel = map[string]any{}
	}
	isAutoGen := IsAutoGeneratedRel(field)

	edits, sourceAlive, err := buildDetachEdits(ctx, tx, local, field)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// 统计每个待删字段上的关联数据，并把「还指向有效实例」与「只剩悬空引用」分开算
	var aliveTotal, danglingTotal int
	var withData, withDangling []detachRelationTarget
	peerCache := map[string]string{}
	for _, e := range edits {
		for i := range e.targets {
			t := &e.targets[i]
			peerTbl := instanceTableOfModelRef(ctx, tx, t.peerRef, peerCache)
			t.AliveCount, t.DanglingCount = relationDataBreakdown(ctx, tx, e.row.instanceTbl, t.FieldName, peerTbl)
			t.DataCount = t.AliveCount + t.DanglingCount
			aliveTotal += t.AliveCount
			danglingTotal += t.DanglingCount
			if t.AliveCount > 0 {
				t.Samples = relationDataSamples(ctx, tx, e.row.instanceTbl, t.FieldName, peerTbl, t.labelKey, detachSampleLimit)
				withData = append(withData, *t)
			}
			if t.DanglingCount > 0 {
				withDangling = append(withDangling, *t)
			}
		}
	}
	total := aliveTotal + danglingTotal
	targets := summarizeDetachTargets(edits)

	localTarget := detachRelationTarget{
		ModelRowID: local.rowID,
		ModelID:    local.modelID,
		ModelName:  local.name,
		FieldID:    strings.TrimSpace(toStr(field["id"])),
		FieldName:  strings.TrimSpace(toStr(field["name"])),
		FieldLabel: firstNotEmpty(toStr(field["label"]), toStr(field["name"])),
		IsAutoGen:  isAutoGen,
	}

	sourceName := ""
	for _, t := range targets {
		if t.FieldName != localTarget.FieldName || t.ModelRowID != localTarget.ModelRowID {
			sourceName = firstNotEmpty(t.ModelName, t.ModelID)
			break
		}
	}
	if sourceName == "" {
		// 源模型/源字段都已找不到的孤儿反向字段：退回到反向字段里记录的源模型名称
		sourceName = strings.TrimSpace(toStr(rel["source_model_name"]))
	}

	impact := map[string]any{
		"orphan":            !sourceAlive,
		"source_alive":      sourceAlive,
		"total_data":        total,
		"alive_data":        aliveTotal,
		"dangling_data":     danglingTotal,
		"targets":           targets,
		"local_field":       localTarget,
		"source_model":      sourceName,
		"field_label":       localTarget.FieldLabel,
		"is_auto_generated": isAutoGen,
	}

	// 只有「仍然指向存在的实例」的数据才拦得住删除。
	// 悬空引用是对端实例被删除后留在 data JSON 里的脏值：反向字段在实例表单里只读、
	// 列表列又被过滤掉，用户既看不到也清不掉，只能随本次删除一起带走。
	if sourceAlive && aliveTotal > 0 {
		impact["status"] = detachStatusBlocked
		impact["blocked"] = true
		impact["message"] = fmt.Sprintf("该关联关系下仍有 %d 条有效数据：%s。请先在模型实例中清空这些关联值，再删除关系。",
			aliveTotal, formatDetachTargets(withData, true))
		if danglingTotal > 0 {
			impact["message"] = impact["message"].(string) + fmt.Sprintf(
				" 另有 %d 条关联值指向的实例已被删除（实例列表里显示为空、无法手动清理），删除关系时会自动一并清理。", danglingTotal)
		}
		log.Printf("[解除关系] 用户 %s 删除模型 %s 的关系字段 %s 被拦截：仍有 %d 条有效关联数据（另有 %d 条悬空引用）",
			userID, local.rowID, localTarget.FieldName, aliveTotal, danglingTotal)
		JsonOK(w, impact)
		return
	}

	if !body.Confirmed {
		impact["status"] = detachStatusNeedConfirm
		impact["blocked"] = false
		impact["message"] = buildDetachConfirmMessage(targets, localTarget, sourceAlive, isAutoGen, sourceName, total, danglingTotal, withDangling)
		JsonOK(w, impact)
		return
	}

	if err := applyDetachEdits(ctx, tx, edits); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	log.Printf("[解除关系] 用户 %s 从模型 %s(%s) 的关系字段 %s 发起双向解除，影响 %d 个字段、清理 %d 条关联数据",
		userID, local.name, local.rowID, localTarget.FieldName, len(targets), total)
	impact["status"] = detachStatusDeleted
	impact["blocked"] = false
	impact["removed"] = targets
	impact["message"] = "关联关系已解除"
	JsonOK(w, impact)
}
