package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"
)

const InstanceChangeTable = "model_instance_changes"

// MaxChangeDeepOffset 限制深翻页时的最大 offset，避免 OFFSET 扫描海量行导致卡顿。
// 数据量很大时，配合前端默认时间窗，可进一步提示用户缩小筛选范围。
const MaxChangeDeepOffset = 50000

// InstanceChangeDDL returns DDL for the CMDB instance change audit table.
func InstanceChangeDDL() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS model_instance_changes (
			id TEXT PRIMARY KEY,
			user_id TEXT DEFAULT '',
			username TEXT DEFAULT '',
			instance_id TEXT NOT NULL,
			model_definition_id TEXT DEFAULT '',
			model_id TEXT DEFAULT '',
			model_name TEXT DEFAULT '',
			instance_name TEXT DEFAULT '',
			action TEXT NOT NULL,
			changes JSONB DEFAULT '[]',
			old_data JSONB DEFAULT '{}',
			new_data JSONB DEFAULT '{}',
			source TEXT DEFAULT 'manual',
			created_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE INDEX IF NOT EXISTS idx_mic_instance ON model_instance_changes(instance_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_mic_model ON model_instance_changes(model_definition_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_mic_created ON model_instance_changes(created_at DESC)`,
	}
}

type instanceChangeItem struct {
	Field string `json:"field"`
	Label string `json:"label"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}

type instanceChangeParams struct {
	UserID       string
	Username     string
	InstanceID   string
	ModelDefID   string
	ModelID      string
	ModelName    string
	InstanceName string
	Action       string // create | update | delete
	Fields       []any
	OldData      map[string]any
	NewData      map[string]any
	Source       string
}

func fieldLabelMap(fields []any) (map[string]string, []string) {
	labels := map[string]string{}
	order := []string{}
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(toStr(f["name"]))
		if name == "" {
			continue
		}
		labels[name] = strings.TrimSpace(toStr(f["label"]))
		order = append(order, name)
	}
	for _, sf := range SYSTEM_FIELDS {
		if _, ok := labels[sf.Name]; !ok {
			labels[sf.Name] = sf.Label
		}
	}
	return labels, order
}

func orderedChangeKeys(fields []any, old, cur map[string]any) []string {
	_, order := fieldLabelMap(fields)
	seen := map[string]bool{}
	keys := []string{}
	for _, k := range order {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	extraSet := map[string]bool{}
	for k := range old {
		if !seen[k] {
			extraSet[k] = true
		}
	}
	for k := range cur {
		if !seen[k] {
			extraSet[k] = true
		}
	}
	extras := []string{}
	for k := range extraSet {
		extras = append(extras, k)
	}
	sort.Strings(extras)
	return append(keys, extras...)
}

func valueEqual(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func hasMeaningfulValue(v any) bool {
	if v == nil {
		return false
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t) != ""
	case []any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	default:
		return true
	}
}

// diffInstanceData builds the list of changed fields for an audit record.
// mode: "create" (list all new values), "delete" (list all old values), "update" (only changed).
func diffInstanceData(fields []any, old, cur map[string]any, mode string) []instanceChangeItem {
	labels, _ := fieldLabelMap(fields)
	keys := orderedChangeKeys(fields, old, cur)
	items := []instanceChangeItem{}
	for _, k := range keys {
		label := labels[k]
		if label == "" {
			label = k
		}
		switch mode {
		case "create":
			if v, ok := cur[k]; ok && hasMeaningfulValue(v) {
				items = append(items, instanceChangeItem{Field: k, Label: label, Old: nil, New: v})
			}
		case "delete":
			if v, ok := old[k]; ok && hasMeaningfulValue(v) {
				items = append(items, instanceChangeItem{Field: k, Label: label, Old: v, New: nil})
			}
		default: // update
			ov := old[k]
			nv := cur[k]
			if !valueEqual(ov, nv) {
				items = append(items, instanceChangeItem{Field: k, Label: label, Old: ov, New: nv})
			}
		}
	}
	return items
}

func marshalDataOrEmpty(m map[string]any) []byte {
	if m == nil {
		return []byte("{}")
	}
	b, err := json.Marshal(m)
	if err != nil || b == nil {
		return []byte("{}")
	}
	return b
}

// recordInstanceChange writes one audit row within the given transaction.
// It is atomic with the instance change; callers should propagate the returned error.
func recordInstanceChange(ctx context.Context, tx *sql.Tx, p instanceChangeParams) error {
	if tx == nil || p.InstanceID == "" || p.Action == "" {
		return nil
	}
	var mode string
	switch p.Action {
	case "create":
		mode = "create"
	case "delete":
		mode = "delete"
	default:
		mode = "update"
	}
	items := diffInstanceData(p.Fields, p.OldData, p.NewData, mode)
	if mode == "update" && len(items) == 0 {
		return nil // nothing actually changed
	}
	changesJSON, _ := json.Marshal(items)
	source := p.Source
	if source == "" {
		source = "manual"
	}
	_, err := tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO %s (id, user_id, username, instance_id, model_definition_id, model_id, model_name, instance_name, action, changes, old_data, new_data, source)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, InstanceChangeTable),
		uuid.New().String(), p.UserID, p.Username, p.InstanceID, p.ModelDefID, p.ModelID, p.ModelName,
		p.InstanceName, p.Action, changesJSON, marshalDataOrEmpty(p.OldData), marshalDataOrEmpty(p.NewData), source)
	return err
}

type cascadeAuditInfo struct {
	UserID   string
	Username string
	Source   string
}

type cascadeAuditKey struct{}

// withCascadeAudit attaches operator/source context so that relation cascade writes
// performed deeper in the call stack can be recorded as audit changes.
func withCascadeAudit(ctx context.Context, info cascadeAuditInfo) context.Context {
	return context.WithValue(ctx, cascadeAuditKey{}, info)
}

func cascadeAuditFromCtx(ctx context.Context) (cascadeAuditInfo, bool) {
	info, ok := ctx.Value(cascadeAuditKey{}).(cascadeAuditInfo)
	return info, ok
}

// recordCascadeChange logs an "update" audit row for an instance whose data was modified
// as a side effect of a relation cascade (inverse-field sync / reference cleanup).
// No-op unless the context carries cascade audit info (i.e. a user-triggered operation).
func recordCascadeChange(ctx context.Context, tx *sql.Tx, modelDefID, rowID, userID string, oldData, newData map[string]any) error {
	info, ok := cascadeAuditFromCtx(ctx)
	if !ok || rowID == "" {
		return nil
	}
	var modelID, modelName string
	var fieldsRaw json.RawMessage
	if err := tx.QueryRowContext(ctx, `SELECT model_id, name, fields FROM model_settings WHERE id=$1`, modelDefID).Scan(&modelID, &modelName, &fieldsRaw); err != nil {
		return nil
	}
	fields := parseFields(fieldsRaw)
	if userID == "" {
		userID = info.UserID
	}
	return recordInstanceChange(ctx, tx, instanceChangeParams{
		UserID:       userID,
		Username:     info.Username,
		InstanceID:   rowID,
		ModelDefID:   modelDefID,
		ModelID:      modelID,
		ModelName:    modelName,
		InstanceName: instanceDisplayName(fields, newData),
		Action:       "update",
		Fields:       fields,
		OldData:      oldData,
		NewData:      newData,
		Source:       info.Source,
	})
}

// recordPreparedItemChange records an audit row for async/import batch prepared items.
func recordPreparedItemChange(ctx context.Context, tx *sql.Tx, p *preparedItem, action, source string) error {
	if p == nil || p.model == nil {
		return nil
	}
	id := p.existingID
	if id == "" {
		id = p.id
	}
	var oldData map[string]any
	if len(p.existingJSON) > 0 {
		oldData = parseInstanceData(p.existingJSON)
	}
	return recordInstanceChange(ctx, tx, instanceChangeParams{
		UserID:       p.userID,
		Username:     p.username,
		InstanceID:   id,
		ModelDefID:   p.model.ID,
		ModelID:      p.model.ModelID,
		ModelName:    p.model.Name,
		InstanceName: instanceDisplayName(p.fields, p.data),
		Action:       action,
		Fields:       p.fields,
		OldData:      oldData,
		NewData:      p.data,
		Source:       source,
	})
}

func scanInstanceChangeRows(rows *sql.Rows) ([]map[string]any, error) {
	items := []map[string]any{}
	for rows.Next() {
		var (
			cid, uid, uname, instID, mdID, mID, mName, instName, action, source string
			changes                                                             json.RawMessage
			createdAt                                                           time.Time
		)
		if err := rows.Scan(&cid, &uid, &uname, &instID, &mdID, &mID, &mName, &instName, &action, &changes, &source, &createdAt); err != nil {
			return nil, err
		}
		var parsed any
		_ = json.Unmarshal(changes, &parsed)
		items = append(items, map[string]any{
			"id":                  cid,
			"user_id":             uid,
			"username":            uname,
			"instance_id":         instID,
			"model_definition_id": mdID,
			"model_id":            mID,
			"model_name":          mName,
			"instance_name":       instName,
			"action":              action,
			"changes":             parsed,
			"source":              source,
			"created_at":          createdAt.Format("2006-01-02 15:04:05"),
		})
	}
	return items, nil
}

// formatRelationValue renders a relation field value (single id / id array) as
// "id(名称)" using resolved display names; unknown ids fall back to the raw id.
func formatRelationValue(v any, idToLabel map[string]string) any {
	ids := extractRelationTargetIDs(v)
	if len(ids) == 0 {
		if v == nil {
			return nil
		}
		return ""
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		if name := strings.TrimSpace(idToLabel[id]); name != "" {
			parts = append(parts, id+"("+name+")")
		} else {
			parts = append(parts, id)
		}
	}
	return strings.Join(parts, ", ")
}

// enrichChangeRelationLabels resolves relation-field change values (stored as target
// instance ids) into "id(displayName)" for display. It batch-loads display names per
// target model to avoid N+1 queries and mutates the items in place.
func enrichChangeRelationLabels(ctx context.Context, items []map[string]any) {
	if len(items) == 0 {
		return
	}

	// source model def id -> (relation fieldName -> target model def id)
	srcRelCache := map[string]map[string]string{}
	relFieldsOf := func(srcDefID string) map[string]string {
		if m, ok := srcRelCache[srcDefID]; ok {
			return m
		}
		m := map[string]string{}
		if ms, err := getModelSettingByID(ctx, srcDefID); err == nil {
			for _, raw := range parseFields(ms.Fields) {
				f, ok := raw.(map[string]any)
				if !ok || toStr(f["type"]) != "relation" {
					continue
				}
				rel, ok := f["relation"].(map[string]any)
				if !ok {
					continue
				}
				if t := toStr(rel["model_id"]); t != "" {
					m[toStr(f["name"])] = t
				}
			}
		}
		srcRelCache[srcDefID] = m
		return m
	}

	grouped := map[string]map[string]struct{}{}
	addGroup := func(targetDefID string, v any) {
		if targetDefID == "" {
			return
		}
		for _, id := range extractRelationTargetIDs(v) {
			if id == "" {
				continue
			}
			if grouped[targetDefID] == nil {
				grouped[targetDefID] = map[string]struct{}{}
			}
			grouped[targetDefID][id] = struct{}{}
		}
	}

	for _, it := range items {
		srcDefID, _ := it["model_definition_id"].(string)
		rel := relFieldsOf(srcDefID)
		if len(rel) == 0 {
			continue
		}
		chs, _ := it["changes"].([]any)
		for _, c := range chs {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			fname, _ := cm["field"].(string)
			if tgt := rel[fname]; tgt != "" {
				addGroup(tgt, cm["old"])
				addGroup(tgt, cm["new"])
			}
		}
	}

	if len(grouped) == 0 {
		return
	}

	idToLabel := map[string]string{}
	for targetDefID, idset := range grouped {
		ms, err := getModelSettingByID(ctx, targetDefID)
		if err != nil {
			continue
		}
		tf := parseFields(ms.Fields)
		ids := make([]string, 0, len(idset))
		for id := range idset {
			ids = append(ids, id)
		}
		rows, err := DB.QueryContext(ctx, fmt.Sprintf(`SELECT id, data FROM %s WHERE id = ANY($1)`, GetPerInstanceTableName(ms)), pq.Array(ids))
		if err != nil {
			continue
		}
		for rows.Next() {
			var iid string
			var d json.RawMessage
			if rows.Scan(&iid, &d) == nil {
				idToLabel[iid] = instanceDisplayName(tf, parseInstanceData(d))
			}
		}
		rows.Close()
	}

	for _, it := range items {
		srcDefID, _ := it["model_definition_id"].(string)
		rel := relFieldsOf(srcDefID)
		if len(rel) == 0 {
			continue
		}
		chs, _ := it["changes"].([]any)
		for _, c := range chs {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			fname, _ := cm["field"].(string)
			if rel[fname] == "" {
				continue
			}
			if v, ok := cm["old"]; ok {
				cm["old"] = formatRelationValue(v, idToLabel)
			}
			if v, ok := cm["new"]; ok {
				cm["new"] = formatRelationValue(v, idToLabel)
			}
		}
	}
}

// @Summary      实例变更历史
// @Description  查询单个模型实例的变更审计记录
// @Tags         模型数据
// @Produce      json
// @Param        id       path  string  true  "实例 ID"
// @Param        source   query string  false "来源过滤 manual/import/approval/auto_match/relation_cascade/reference_cleanup"
// @Param        exclude_cascade query string false "传 1/true 排除级联噪音(relation_cascade/reference_cleanup)"
// @Param        page     query int     false "页码"
// @Param        per_page query int     false "每页数量"
// @Success      200 {object} PaginatedResponse
// @Security     BearerAuth
// @Router       /model-instances/{id}/changes [get]
func ListInstanceChanges(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	page, perPage := ParsePagination(r)
	if perPage > 500 {
		perPage = 500
	}
	if (page-1)*perPage > MaxChangeDeepOffset {
		JsonError(w, "翻页过深，请缩小筛选范围（如限定时间/模型）后重试", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	conds := []string{"instance_id=$1"}
	args := []any{id}
	appendChangeFilters(r, &conds, &args)

	where := " WHERE " + strings.Join(conds, " AND ")
	var total int
	if err := DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+InstanceChangeTable+where, args...).Scan(&total); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	offset := (page - 1) * perPage
	qArgs := append(append([]any{}, args...), perPage, offset)
	rows, err := DB.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, user_id, username, instance_id, model_definition_id, model_id, model_name, instance_name,
		       action, COALESCE(changes, '[]'), COALESCE(source, ''), created_at
		FROM %s%s
		ORDER BY created_at DESC LIMIT $%d OFFSET $%d`, InstanceChangeTable, where, len(qArgs)-1, len(qArgs)), qArgs...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	items, err := scanInstanceChangeRows(rows)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	enrichChangeRelationLabels(ctx, items)
	JsonPaginated(w, items, total, page, perPage)
}

// appendChangeFilters parses shared change-history filters from the request.
func appendChangeFilters(r *http.Request, conds *[]string, args *[]any) {
	q := r.URL.Query()
	if src := q.Get("source"); src != "" {
		*args = append(*args, src)
		*conds = append(*conds, fmt.Sprintf("source=$%d", len(*args)))
	}
	if act := q.Get("action"); act != "" {
		*args = append(*args, act)
		*conds = append(*conds, fmt.Sprintf("action=$%d", len(*args)))
	}
	if v := q.Get("exclude_cascade"); v == "1" || strings.EqualFold(v, "true") {
		*conds = append(*conds, "source NOT IN ('relation_cascade', 'reference_cleanup')")
	}
	if before := q.Get("before"); before != "" {
		*args = append(*args, before)
		*conds = append(*conds, fmt.Sprintf("created_at < $%d::timestamptz", len(*args)))
	} else if d, err := strconv.Atoi(q.Get("days")); err == nil && d > 0 {
		*args = append(*args, fmt.Sprintf("%d days", d))
		*conds = append(*conds, fmt.Sprintf("created_at >= NOW() - $%d::interval", len(*args)))
	}
	if kw := strings.TrimSpace(q.Get("keyword")); kw != "" {
		*args = append(*args, "%"+kw+"%")
		*conds = append(*conds, fmt.Sprintf("(instance_name ILIKE $%d OR model_name ILIKE $%d OR username ILIKE $%d)", len(*args), len(*args), len(*args)))
	}
}

// @Summary      模型变更历史
// @Description  按模型定义查询实例变更审计记录
// @Tags         模型数据
// @Produce      json
// @Param        model_definition_id query string false "模型定义 ID"
// @Param        action              query string false "动作过滤 create/update/delete"
// @Param        source              query string false "来源过滤 manual/import/approval/auto_match/relation_cascade/reference_cleanup"
// @Param        exclude_cascade     query string false "传 1/true 排除级联噪音(relation_cascade/reference_cleanup)"
// @Success      200 {object} PaginatedResponse
// @Security     BearerAuth
// @Router       /model-instance-changes [get]
func ListModelInstanceChanges(w http.ResponseWriter, r *http.Request) {
	modelDefID := r.URL.Query().Get("model_definition_id")
	page, perPage := ParsePagination(r)
	if perPage > 500 {
		perPage = 500
	}
	if (page-1)*perPage > MaxChangeDeepOffset {
		JsonError(w, "翻页过深，请缩小筛选范围（如限定时间/模型）后重试", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	conds := []string{}
	args := []any{}
	if modelDefID != "" {
		args = append(args, modelDefID)
		conds = append(conds, fmt.Sprintf("model_definition_id=$%d", len(args)))
	}
	appendChangeFilters(r, &conds, &args)
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+InstanceChangeTable+where, args...).Scan(&total); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	offset := (page - 1) * perPage
	qArgs := append(append([]any{}, args...), perPage, offset)
	rows, err := DB.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, user_id, username, instance_id, model_definition_id, model_id, model_name, instance_name,
		       action, COALESCE(changes, '[]'), COALESCE(source, ''), created_at
		FROM %s%s
		ORDER BY created_at DESC LIMIT $%d OFFSET $%d`, InstanceChangeTable, where, len(qArgs)-1, len(qArgs)), qArgs...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	items, err := scanInstanceChangeRows(rows)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	enrichChangeRelationLabels(ctx, items)
	JsonPaginated(w, items, total, page, perPage)
}

// @Summary      批量删除变更审计记录
// @Description  按记录 ID 列表批量删除模型实例的变更审计记录
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /model-instance-changes/batch-delete [post]
func BatchDeleteModelInstanceChanges(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", http.StatusBadRequest)
		return
	}
	if len(body.IDs) == 0 {
		JsonError(w, "ids is required", http.StatusBadRequest)
		return
	}
	if len(body.IDs) > 500 {
		JsonError(w, "一次最多删除 500 条", http.StatusBadRequest)
		return
	}
	// 去重，避免同一 ID 被重复计数
	seen := make(map[string]bool, len(body.IDs))
	ids := make([]string, 0, len(body.IDs))
	for _, id := range body.IDs {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		JsonError(w, "ids is required", http.StatusBadRequest)
		return
	}
	res, err := DB.ExecContext(r.Context(),
		`DELETE FROM `+InstanceChangeTable+` WHERE id = ANY($1::text[])`, pq.Array(ids))
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	deleted, _ := res.RowsAffected()
	JsonOK(w, map[string]any{"deleted": deleted})
}
