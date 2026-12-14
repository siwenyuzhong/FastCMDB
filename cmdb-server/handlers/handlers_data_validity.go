package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"

	"cmdb-server/internal/execfg"
)

type DataValidityRule struct {
	ID               string          `json:"id"`
	UserID           string          `json:"user_id"`
	Name             string          `json:"name"`
	ModelID          string          `json:"model_id"`
	ModelName        string          `json:"model_name"`
	CheckField       string          `json:"check_field"`
	ValidationType   string          `json:"validation_type"`
	ValidationConfig json.RawMessage `json:"validation_config" swaggerignore:"true"`
	CronExpr         string          `json:"cron_expr"`
	Enabled          bool            `json:"enabled"`
	ShardID          int             `json:"shard_id"`
	LastRunAt        *string         `json:"last_run_at"`
	LastStatus       string          `json:"last_status"`
	CreatedAt        string          `json:"created_at"`
	UpdatedAt        string          `json:"updated_at"`
}

type DataValidityCheckResult struct {
	ID              string          `json:"id"`
	RuleID          string          `json:"rule_id"`
	CheckedAt       string          `json:"checked_at"`
	Status          string          `json:"status"`
	TotalCount      int             `json:"total_count"`
	ValidCount      int             `json:"valid_count"`
	InvalidCount    int             `json:"invalid_count"`
	FailedInstances json.RawMessage `json:"failed_instances" swaggerignore:"true"`
	DurationMs      int             `json:"duration_ms"`
}

type CreateValidityRuleRequest struct {
	Name             string          `json:"name"`
	ModelID          string          `json:"model_id"`
	ModelName        string          `json:"model_name"`
	CheckField       string          `json:"check_field"`
	ValidationType   string          `json:"validation_type"`
	ValidationConfig json.RawMessage `json:"validation_config" swaggerignore:"true"`
	CronExpr         string          `json:"cron_expr"`
	ShardID          int             `json:"shard_id"`
}

// @Summary      获取数据有效性规则列表
// @Description  获取所有数据有效性检查规则
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any  "items: []DataValidityRule"
// @Router       /data-validity/rules [get]
func ListDataValidityRules(w http.ResponseWriter, r *http.Request) {
	page, perPage := ParsePagination(r)
	offset := (page - 1) * perPage

	var total int
	DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM data_validity_rules`).Scan(&total)

	rows, err := DB.QueryContext(r.Context(), `
		SELECT id, user_id, name, model_id, model_name, check_field, validation_type,
		       COALESCE(validation_config::text, '{}'), cron_expr, enabled, COALESCE(shard_id,0), last_run_at, last_status,
		       created_at, updated_at
		FROM data_validity_rules ORDER BY created_at DESC LIMIT $1 OFFSET $2`, perPage, offset)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var rules []DataValidityRule
	for rows.Next() {
		var r DataValidityRule
		var valCfg sql.NullString
		var lastRunAt sql.NullString
		if err := rows.Scan(&r.ID, &r.UserID, &r.Name, &r.ModelID, &r.ModelName, &r.CheckField,
			&r.ValidationType, &valCfg, &r.CronExpr, &r.Enabled, &r.ShardID, &lastRunAt, &r.LastStatus,
			&r.CreatedAt, &r.UpdatedAt); err != nil {
			continue
		}
		if valCfg.Valid {
			r.ValidationConfig = json.RawMessage(valCfg.String)
		} else {
			r.ValidationConfig = json.RawMessage("{}")
		}
		if lastRunAt.Valid {
			r.LastRunAt = &lastRunAt.String
		}
		rules = append(rules, r)
	}
	if rules == nil {
		rules = []DataValidityRule{}
	}
	JsonPaginated(w, rules, total, page, perPage)
}

// @Summary      创建数据有效性规则
// @Description  创建新的数据有效性检查规则
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Router       /data-validity/rules [post]
func CreateDataValidityRule(w http.ResponseWriter, r *http.Request) {
	var body CreateValidityRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求数据", 400)
		return
	}
	if body.Name == "" || body.ModelID == "" || body.CheckField == "" {
		JsonError(w, "名称、模型和检查字段不能为空", 400)
		return
	}
	if body.ValidationType == "" {
		body.ValidationType = "not_null"
	}

	userID := GetUserID(r)
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	valCfg := []byte("{}")
	if len(body.ValidationConfig) > 0 {
		valCfg = body.ValidationConfig
	}

	_, err := DB.ExecContext(r.Context(), `
		INSERT INTO data_validity_rules (id, user_id, name, model_id, model_name, check_field, validation_type, validation_config, cron_expr, enabled, shard_id, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9,TRUE,$10,$11,$11)`,
		id, userID, body.Name, body.ModelID, body.ModelName, body.CheckField,
		body.ValidationType, string(valCfg), body.CronExpr, body.ShardID, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	JsonOK(w, map[string]string{"id": id})
}

// @Summary      获取单条数据有效性规则
// @Description  根据ID获取单条数据有效性检查规则
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Rule ID"
// @Success      200  {object}  DataValidityRule
// @Failure      404  {object}  map[string]string
// @Router       /data-validity/rules/{id} [get]
func GetDataValidityRule(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var rule DataValidityRule
	var valCfg sql.NullString
	var lastRunAt sql.NullString

	err := DB.QueryRowContext(r.Context(), `
		SELECT id, user_id, name, model_id, model_name, check_field, validation_type,
		       COALESCE(validation_config::text, '{}'), cron_expr, enabled, COALESCE(shard_id,0), last_run_at, last_status,
		       created_at, updated_at
		FROM data_validity_rules WHERE id=$1`, id).Scan(
		&rule.ID, &rule.UserID, &rule.Name, &rule.ModelID, &rule.ModelName, &rule.CheckField,
		&rule.ValidationType, &valCfg, &rule.CronExpr, &rule.Enabled, &rule.ShardID, &lastRunAt, &rule.LastStatus,
		&rule.CreatedAt, &rule.UpdatedAt)
	if err != nil {
		JsonError(w, "规则不存在", 404)
		return
	}
	if valCfg.Valid {
		rule.ValidationConfig = json.RawMessage(valCfg.String)
	} else {
		rule.ValidationConfig = json.RawMessage("{}")
	}
	if lastRunAt.Valid {
		rule.LastRunAt = &lastRunAt.String
	}
	JsonOK(w, rule)
}

// @Summary      更新数据有效性规则
// @Description  更新已有的数据有效性检查规则
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Rule ID"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Router       /data-validity/rules/{id} [put]
func UpdateDataValidityRule(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body CreateValidityRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求数据", 400)
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)

	valCfg := []byte("{}")
	if len(body.ValidationConfig) > 0 {
		valCfg = body.ValidationConfig
	}

	result, err := DB.ExecContext(r.Context(), `
		UPDATE data_validity_rules
		SET name=$1, model_id=$2, model_name=$3, check_field=$4, validation_type=$5,
		    validation_config=$6::jsonb, cron_expr=$7, shard_id=$8, updated_at=$9
		WHERE id=$10`,
		body.Name, body.ModelID, body.ModelName, body.CheckField,
		body.ValidationType, string(valCfg), body.CronExpr, body.ShardID, now, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "规则不存在", 404)
		return
	}
	JsonOK(w, map[string]string{"status": "updated"})
}

// @Summary      删除数据有效性规则
// @Description  根据ID删除数据有效性检查规则
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Rule ID"
// @Success      200  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /data-validity/rules/{id} [delete]
func DeleteDataValidityRule(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	result, err := DB.ExecContext(r.Context(), `DELETE FROM data_validity_rules WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "规则不存在", 404)
		return
	}
	JsonOK(w, map[string]string{"status": "deleted"})
}

// @Summary      启用/停用数据有效性规则
// @Description  启用或停用指定的数据有效性检查规则
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Rule ID"
// @Success      200  {object}  map[string]string
// @Router       /data-validity/rules/{id}/toggle [patch]
func ToggleDataValidityRule(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求数据", 400)
		return
	}
	_, err := DB.ExecContext(r.Context(), `UPDATE data_validity_rules SET enabled=$1 WHERE id=$2`, body.Enabled, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]string{"status": "updated"})
}

// @Summary      获取数据有效性检查结果列表
// @Description  获取数据有效性规则的检查结果列表
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Param        rule_id  query     string  false  "Filter by rule ID"
// @Success      200  {object}  map[string]any  "items: []DataValidityCheckResult"
// @Router       /data-validity/results [get]
func ListDataValidityResults(w http.ResponseWriter, r *http.Request) {
	ruleID := r.URL.Query().Get("rule_id")
	page, perPage := ParsePagination(r)
	offset := (page - 1) * perPage

	var total int
	var rows *sql.Rows
	var err error

	if ruleID != "" {
		DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM data_validity_check_results WHERE rule_id=$1`, ruleID).Scan(&total)
		rows, err = DB.QueryContext(r.Context(), `
			SELECT id, rule_id, checked_at, COALESCE(status,''), total_count, valid_count, invalid_count, duration_ms
			FROM data_validity_check_results WHERE rule_id=$1 ORDER BY checked_at DESC LIMIT $2 OFFSET $3`,
			ruleID, perPage, offset)
	} else {
		DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM data_validity_check_results`).Scan(&total)
		rows, err = DB.QueryContext(r.Context(), `
			SELECT id, rule_id, checked_at, COALESCE(status,''), total_count, valid_count, invalid_count, duration_ms
			FROM data_validity_check_results ORDER BY checked_at DESC LIMIT $1 OFFSET $2`, perPage, offset)
	}
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var results []DataValidityCheckResult
	for rows.Next() {
		var r DataValidityCheckResult
		if err := rows.Scan(&r.ID, &r.RuleID, &r.CheckedAt, &r.Status, &r.TotalCount, &r.ValidCount, &r.InvalidCount, &r.DurationMs); err != nil {
			continue
		}
		r.FailedInstances = json.RawMessage("[]")
		results = append(results, r)
	}
	if results == nil {
		results = []DataValidityCheckResult{}
	}
	JsonPaginated(w, results, total, page, perPage)
}

// @Summary      获取单条数据有效性检查结果
// @Description  根据ID获取单条数据有效性检查结果
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Result ID"
// @Success      200  {object}  DataValidityCheckResult
// @Failure      404  {object}  map[string]string
// @Router       /data-validity/result/{id} [get]
func GetDataValidityResult(w http.ResponseWriter, r *http.Request) {
	resultID := mux.Vars(r)["id"]
	var res DataValidityCheckResult
	err := DB.QueryRowContext(r.Context(), `
		SELECT id, rule_id, checked_at, COALESCE(status,''), COALESCE(total_count,0), COALESCE(valid_count,0), COALESCE(invalid_count,0), COALESCE(duration_ms,0)
		FROM data_validity_check_results WHERE id=$1`, resultID).Scan(
		&res.ID, &res.RuleID, &res.CheckedAt, &res.Status, &res.TotalCount, &res.ValidCount, &res.InvalidCount, &res.DurationMs)
	if err != nil {
		JsonError(w, "结果不存在", 404)
		return
	}
	res.FailedInstances = json.RawMessage("[]")
	JsonOK(w, res)
}

// DataValidityWhitelistItem 时效白名单条目：命中的实例不参与时效规则判定。
type DataValidityWhitelistItem struct {
	ID                string `json:"id"`
	UserID            string `json:"user_id"`
	Username          string `json:"username"`
	ModelDefinitionID string `json:"model_definition_id"`
	ModelID           string `json:"model_id"`
	ModelName         string `json:"model_name"`
	InstanceID        string `json:"instance_id"`
	InstanceName      string `json:"instance_name"`
	Reason            string `json:"reason"`
	CreatedAt         string `json:"created_at"`
}

// @Summary      获取时效白名单
// @Description  获取不受时效规则约束的模型实例列表（可按 model_definition_id 过滤）
// @Tags         数据有效性
// @Produce      json
// @Param        model_definition_id  query  string  false  "模型定义 ID"
// @Success      200  {object}  map[string]any  "items: []DataValidityWhitelistItem"
// @Router       /data-validity/whitelist [get]
func ListDataValidityWhitelist(w http.ResponseWriter, r *http.Request) {
	page, perPage := ParsePagination(r)
	offset := (page - 1) * perPage
	modelDefID := strings.TrimSpace(r.URL.Query().Get("model_definition_id"))

	where, args := "", []any{}
	if modelDefID != "" {
		where = " WHERE w.model_definition_id=$1"
		args = append(args, modelDefID)
	}

	var total int
	if err := DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) FROM data_validity_whitelist w`+where, args...).Scan(&total); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	query := `
		SELECT w.id, w.user_id, w.username, w.model_definition_id, COALESCE(ms.model_id, ''), COALESCE(ms.name, ''),
		       w.instance_id, w.reason, to_char(w.created_at AT TIME ZONE '` + TimezoneOffset + `', 'YYYY-MM-DD HH24:MI:SS')
		FROM data_validity_whitelist w
		LEFT JOIN model_settings ms ON ms.id = w.model_definition_id` + where + `
		ORDER BY w.created_at DESC LIMIT $` + strconv.Itoa(len(args)+1) + ` OFFSET $` + strconv.Itoa(len(args)+2)
	rows, err := DB.QueryContext(r.Context(), query, append(append([]any{}, args...), perPage, offset)...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	items := make([]DataValidityWhitelistItem, 0)
	for rows.Next() {
		var it DataValidityWhitelistItem
		if err := rows.Scan(&it.ID, &it.UserID, &it.Username, &it.ModelDefinitionID, &it.ModelID, &it.ModelName,
			&it.InstanceID, &it.Reason, &it.CreatedAt); err != nil {
			continue
		}
		items = append(items, it)
	}
	// 当前模型下的白名单条目回填实例显示名，便于前端直接展示；实例已删除时留空由前端兜底显示 ID
	if modelDefID != "" && len(items) > 0 {
		if ms, msErr := getModelSettingByID(r.Context(), modelDefID); msErr == nil {
			fillWhitelistInstanceNames(r.Context(), ms, items)
		}
	}
	JsonPaginated(w, items, total, page, perPage)
}

// fillWhitelistInstanceNames 用实例表里的数据补出白名单条目的实例显示名。
func fillWhitelistInstanceNames(ctx context.Context, ms *ModelSetting, items []DataValidityWhitelistItem) {
	rows, err := DB.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, data FROM %s WHERE model_definition_id=$1
	`, GetPerInstanceTableName(ms)), ms.ID)
	if err != nil {
		return
	}
	defer rows.Close()

	fields := parseFields(ms.Fields)
	names := make(map[string]string, len(items))
	for rows.Next() {
		var id string
		var raw json.RawMessage
		if err := rows.Scan(&id, &raw); err != nil {
			continue
		}
		names[id] = instanceDisplayName(fields, parseInstanceData(raw))
	}
	for i := range items {
		if name := names[items[i].InstanceID]; name != "" {
			items[i].InstanceName = name
		}
	}
}

// @Summary      加入时效白名单
// @Description  将一批模型实例加入时效白名单，加入后不受时效规则约束
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Router       /data-validity/whitelist [post]
func AddDataValidityWhitelist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ModelDefinitionID string   `json:"model_definition_id"`
		InstanceIDs       []string `json:"instance_ids"`
		Reason            string   `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求数据", 400)
		return
	}
	body.ModelDefinitionID = strings.TrimSpace(body.ModelDefinitionID)
	if body.ModelDefinitionID == "" || len(body.InstanceIDs) == 0 {
		JsonError(w, "模型和实例不能为空", 400)
		return
	}

	ctx := r.Context()
	ms, err := getModelSettingByID(ctx, body.ModelDefinitionID)
	if err != nil {
		JsonError(w, "模型不存在", 404)
		return
	}
	tableName := GetPerInstanceTableName(ms)
	userID := GetUserID(r)
	username := GetUsername(r)
	reason := strings.TrimSpace(body.Reason)

	added, restored := 0, 0
	for _, rawID := range body.InstanceIDs {
		instanceID := strings.TrimSpace(rawID)
		if instanceID == "" {
			continue
		}
		var exists bool
		if err := DB.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT EXISTS (SELECT 1 FROM %s WHERE id=$1 AND model_definition_id=$2)`, tableName),
			instanceID, ms.ID).Scan(&exists); err != nil || !exists {
			continue
		}

		res, err := DB.ExecContext(ctx, `
			INSERT INTO data_validity_whitelist (id, user_id, model_definition_id, instance_id, username, reason)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (model_definition_id, instance_id) DO NOTHING`,
			uuid.New().String(), userID, ms.ID, instanceID, username, reason)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
		// 加入白名单即视为人工确认：把巡检此前置为无效的数据状态恢复为有效
		if _, err := DB.ExecContext(ctx, fmt.Sprintf(
			`UPDATE %s SET data = jsonb_set(COALESCE(data,'{}'), '{status}', 'true')
			 WHERE id=$1 AND data->>'status' = 'false'`, tableName), instanceID); err == nil {
			restored++
		}
	}

	JsonOK(w, map[string]any{"added": added, "restored": restored})
}

// @Summary      移出时效白名单
// @Description  从时效白名单移除条目，移除后重新受时效规则约束
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Router       /data-validity/whitelist [delete]
func RemoveDataValidityWhitelist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.IDs) == 0 {
		JsonError(w, "请选择要移出白名单的条目", 400)
		return
	}

	ids := make([]string, 0, len(body.IDs))
	for _, id := range body.IDs {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		JsonError(w, "请选择要移出白名单的条目", 400)
		return
	}

	res, err := DB.ExecContext(r.Context(),
		`DELETE FROM data_validity_whitelist WHERE id = ANY($1)`, pq.Array(ids))
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	removed, _ := res.RowsAffected()
	JsonOK(w, map[string]any{"removed": removed})
}

// @Summary      触发数据有效性检查
// @Description  立即触发指定规则的数据有效性检查
// @Tags         数据有效性
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Rule ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Router       /data-validity/rules/{id}/trigger [post]
func TriggerDataValidityCheck(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var rule DataValidityRule
	var valCfg sql.NullString
	err := DB.QueryRowContext(r.Context(), `
		SELECT id, model_id, model_name, check_field, validation_type, COALESCE(validation_config::text, '{}')
		FROM data_validity_rules WHERE id=$1`, id).Scan(
		&rule.ID, &rule.ModelID, &rule.ModelName, &rule.CheckField, &rule.ValidationType, &valCfg)
	if err != nil {
		JsonError(w, "规则不存在", 404)
		return
	}
	if valCfg.Valid {
		rule.ValidationConfig = json.RawMessage(valCfg.String)
	} else {
		rule.ValidationConfig = json.RawMessage("{}")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	resultID := uuid.New().String()

	// Insert running state immediately so frontend can poll
	DB.ExecContext(r.Context(), `
		INSERT INTO data_validity_check_results (id, rule_id, checked_at, status)
		VALUES ($1,$2,$3,'running')`,
		resultID, id, now)

	DB.ExecContext(r.Context(), `UPDATE data_validity_rules SET last_status='running' WHERE id=$1`, id)

	JsonOK(w, map[string]interface{}{
		"result_id": resultID,
		"status":    "running",
	})

	// Execute asynchronously
	go func() {
		// 手动触发的时效校验，超时与定时任务同源于 EXEC_TIMEOUT.validity_sec
		execCtx, execCancel := context.WithTimeout(context.Background(), execfg.Validity())
		defer execCancel()

		result := ExecuteDataValidityCheck(execCtx, rule)
		finishTime := time.Now().UTC().Format(time.RFC3339)

		failedJSON := []byte("[]")
		if result.FailedInstances != nil {
			if b, err := json.Marshal(result.FailedInstances); err == nil {
				failedJSON = b
			}
		}

		status := "completed"
		if result.Error != "" {
			status = "failed"
		}

		DB.ExecContext(context.Background(), `
			UPDATE data_validity_check_results
			SET status=$1, total_count=$2, valid_count=$3, invalid_count=$4, failed_instances=$5::jsonb, duration_ms=$6
			WHERE id=$7`,
			status, result.TotalCount, result.ValidCount, result.InvalidCount, string(failedJSON), result.DurationMs, resultID)

		DB.ExecContext(context.Background(), `UPDATE data_validity_rules SET last_run_at=$1, last_status=$2 WHERE id=$3`, finishTime, status, id)
	}()
}

type validityCheckOutcome struct {
	TotalCount      int                      `json:"total_count"`
	ValidCount      int                      `json:"valid_count"`
	InvalidCount    int                      `json:"invalid_count"`
	FailedInstances []map[string]interface{} `json:"failed_instances"`
	DurationMs      int                      `json:"duration_ms"`
	Error           string                   `json:"error,omitempty"`
}

func ExecuteDataValidityCheck(ctx context.Context, rule DataValidityRule) validityCheckOutcome {
	startTime := time.Now()
	var outcome validityCheckOutcome

	var cfg struct {
		Days    int `json:"days"`
		Hours   int `json:"hours"`
		Minutes int `json:"minutes"`
	}
	if len(rule.ValidationConfig) > 0 {
		json.Unmarshal(rule.ValidationConfig, &cfg)
	}
	if cfg.Days <= 0 && cfg.Hours <= 0 && cfg.Minutes <= 0 {
		cfg.Days = 7
	}

	ms, err := getModelSettingByID(ctx, rule.ModelID)
	if err != nil {
		outcome.Error = fmt.Sprintf("模型不存在: %v", err)
		return outcome
	}

	tableName := GetPerInstanceTableName(ms)
	if tableName == "" {
		outcome.Error = "无法确定模型实例表"
		return outcome
	}

	deadline := time.Now().Add(-time.Duration(cfg.Days)*24*time.Hour - time.Duration(cfg.Hours)*time.Hour - time.Duration(cfg.Minutes)*time.Minute)

	// 时效白名单里的实例不参与本次判定：既不计入总数，也不会被置为无效。
	rows, err := DB.QueryContext(ctx, fmt.Sprintf(`
		SELECT t.id, t.data, t.updated_at
		FROM %s t
		WHERE t.model_definition_id=$1
		  AND NOT EXISTS (
			SELECT 1 FROM data_validity_whitelist w
			WHERE w.model_definition_id = t.model_definition_id AND w.instance_id = t.id
		  )
	`, tableName), rule.ModelID)
	if err != nil {
		outcome.Error = fmt.Sprintf("查询实例失败: %v", err)
		return outcome
	}

	var total, valid, invalid int
	var failed []map[string]interface{}
	var toExpire, toRestore []string

	for rows.Next() {
		var instID string
		var dataJSON []byte
		var updatedAt sql.NullTime
		if err := rows.Scan(&instID, &dataJSON, &updatedAt); err != nil {
			continue
		}
		total++

		var data map[string]interface{}
		if err := json.Unmarshal(dataJSON, &data); err != nil {
			invalid++
			failed = append(failed, map[string]interface{}{
				"instance_id": instID,
				"field_value": nil,
				"reason":      "数据解析失败",
			})
			continue
		}

		currentStatus, hasStatus := data["status"]

		fieldVal, exists := resolveNestedField(data, rule.CheckField)
		isExpired := true
		localLoc := time.Local

		if exists && fieldVal != nil {
			if s, ok := fieldVal.(string); ok && s != "" {
				for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006/01/02 15:04:05"} {
					var t time.Time
					var parseErr error
					if layout == time.RFC3339 {
						t, parseErr = time.Parse(time.RFC3339, s)
					} else {
						t, parseErr = time.ParseInLocation(layout, s, localLoc)
					}
					if parseErr == nil && t.After(deadline) {
						isExpired = false
						break
					}
				}
			} else if f, ok := fieldVal.(float64); ok {
				if f > float64(deadline.Unix()) || f > float64(deadline.UnixMilli()) || f > float64(deadline.UnixNano()/1e6) {
					isExpired = false
				}
			}
		}

		if isExpired && updatedAt.Valid && updatedAt.Time.After(deadline) {
			isExpired = false
		}

		if !exists || fieldVal == nil {
			if !updatedAt.Valid {
				total--
				continue
			}
		}

		var reason string
		if isExpired {
			reason = fmt.Sprintf("超过 %d天%02d小时%02d分钟未更新 (更新时间: %v)", cfg.Days, cfg.Hours, cfg.Minutes, fieldVal)
		}

		if isExpired {
			invalid++
			failed = append(failed, map[string]interface{}{
				"instance_id": instID,
				"field_value": fieldVal,
				"reason":      reason,
			})
			toExpire = append(toExpire, instID)
		} else {
			valid++
			if hasStatus {
				if b, ok := currentStatus.(bool); ok && !b {
					toRestore = append(toRestore, instID)
				}
			}
		}
	}
	rows.Close()

	for _, id := range toExpire {
		DB.ExecContext(context.Background(), fmt.Sprintf(`
			UPDATE %s SET data = jsonb_set(COALESCE(data,'{}'), '{status}', 'false') WHERE id=$1
		`, tableName), id)
	}
	for _, id := range toRestore {
		DB.ExecContext(context.Background(), fmt.Sprintf(`
			UPDATE %s SET data = jsonb_set(COALESCE(data,'{}'), '{status}', 'true') WHERE id=$1
		`, tableName), id)
	}

	outcome.TotalCount = total
	outcome.ValidCount = valid
	outcome.InvalidCount = invalid
	outcome.FailedInstances = failed
	outcome.DurationMs = int(time.Since(startTime).Milliseconds())
	return outcome
}

func resolveNestedField(data map[string]interface{}, fieldPath string) (interface{}, bool) {
	if data == nil {
		return nil, false
	}
	parts := strings.Split(fieldPath, ".")
	var current interface{} = data
	for i, part := range parts {
		m, ok := current.(map[string]interface{})
		if !ok {
			return nil, false
		}
		current, ok = m[part]
		if !ok {
			return nil, false
		}
		if i == len(parts)-1 {
			return current, true
		}
	}
	return nil, false
}
