package surveillance

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// MetricRule 指标规则结构体
type MetricRule struct {
	ID                   string     `json:"id"`
	Name                 string     `json:"name"`
	HostID               string     `json:"host_id"`
	HostName             string     `json:"host_name"`
	HostIP               string     `json:"host_ip"`
	HostGroupID          string     `json:"host_group_id"`
	HostGroupName        string     `json:"host_group_name"`
	Field                string     `json:"field"`
	Operator             string     `json:"operator"`
	Threshold            string     `json:"threshold"`
	CleanRule            string     `json:"clean_rule"`
	CheckInterval        int        `json:"check_interval"`
	NotificationChannels []string   `json:"notification_channels"`
	Enabled              bool       `json:"enabled"`
	RepeatNotify         bool       `json:"repeat_notify"`
	LastCheckAt          *time.Time `json:"last_check_at"`
	LastStatus           string     `json:"last_status"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

func initMetricRuleTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS metric_rules (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		host_id TEXT DEFAULT '',
		host_name TEXT DEFAULT '',
		host_ip TEXT DEFAULT '',
		host_group_id TEXT DEFAULT '',
		field TEXT NOT NULL,
		operator TEXT NOT NULL,
		threshold TEXT DEFAULT '',
		clean_rule TEXT DEFAULT '',
		check_interval INTEGER DEFAULT 300,
		notification_channels JSONB DEFAULT '[]',
		enabled BOOLEAN DEFAULT true,
		repeat_notify BOOLEAN DEFAULT false,
		last_check_at TIMESTAMPTZ,
		last_status TEXT DEFAULT 'unknown',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	db.Exec(`ALTER TABLE metric_rules ADD COLUMN IF NOT EXISTS host_ip TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE metric_rules ADD COLUMN IF NOT EXISTS repeat_notify BOOLEAN DEFAULT false`)
	db.Exec(`ALTER TABLE metric_rules ADD COLUMN IF NOT EXISTS host_group_id TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE metric_rules ADD COLUMN IF NOT EXISTS clean_rule TEXT DEFAULT ''`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_metric_rules_host ON metric_rules(host_id)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_metric_rules_enabled ON metric_rules(enabled)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_metric_rules_group ON metric_rules(host_group_id)`)
}

// @Summary      获取指标规则列表
// @Description  获取所有指标告警规则，支持按启用状态和主机过滤及分页
// @Tags         指标告警
// @Accept       json
// @Produce      json
// @Param        enabled  query     string  false  "是否启用(true/false)"
// @Param        host_id  query     string  false  "主机 ID"
// @Param        limit    query     int     false  "每页数量"
// @Param        offset   query     int     false  "偏移量"
// @Success      200      {object}  map[string]any
// @Failure      500      {object}  map[string]string
// @Router       /surveillance/metric-rules [get]
func ListMetricRules(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initMetricRuleTable(db)

	enabled := r.URL.Query().Get("enabled")
	hostID := r.URL.Query().Get("host_id")

	// 解析分页参数
	limitStr := r.URL.Query().Get("limit")
	limit := 0
	if limitStr != "" {
		if v, err := strconv.Atoi(limitStr); err == nil && v > 0 {
			limit = v
		}
	}
	offsetStr := r.URL.Query().Get("offset")
	offset := 0
	if offsetStr != "" {
		if v, err := strconv.Atoi(offsetStr); err == nil && v >= 0 {
			offset = v
		}
	}

	// 先查询总数
	countQuery := `SELECT COUNT(*) FROM metric_rules WHERE 1=1`
	var countArgs []interface{}
	countIdx := 1
	if enabled != "" {
		countQuery += ` AND enabled = $` + itoa(countIdx)
		countArgs = append(countArgs, enabled == "true")
		countIdx++
	}
	if hostID != "" {
		countQuery += ` AND host_id = $` + itoa(countIdx)
		countArgs = append(countArgs, hostID)
		countIdx++
	}
	var total int
	db.QueryRow(countQuery, countArgs...).Scan(&total)

	query := `SELECT mr.id, mr.name, mr.host_id, mr.host_name, COALESCE(mr.host_ip,''), 
		COALESCE(mr.host_group_id,''), COALESCE(hg.name,''),
		mr.field, mr.operator, mr.threshold, COALESCE(mr.clean_rule,''),
		mr.check_interval, mr.notification_channels, mr.enabled, mr.repeat_notify, mr.last_check_at, mr.last_status, 
		mr.created_at, mr.updated_at FROM metric_rules mr
		LEFT JOIN host_groups hg ON hg.id = mr.host_group_id WHERE 1=1`
	var args []interface{}
	argIdx := 1

	if enabled != "" {
		query += ` AND mr.enabled = $` + itoa(argIdx)
		args = append(args, enabled == "true")
		argIdx++
	}
	if hostID != "" {
		query += ` AND mr.host_id = $` + itoa(argIdx)
		args = append(args, hostID)
		argIdx++
	}
	query += ` ORDER BY mr.created_at DESC`

	if limit > 0 {
		query += ` LIMIT $` + itoa(argIdx)
		args = append(args, limit)
		argIdx++
		if offset > 0 {
			query += ` OFFSET $` + itoa(argIdx)
			args = append(args, offset)
			argIdx++
		}
	}

	rows, err := db.Query(query, args...)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []MetricRule
	for rows.Next() {
		var m MetricRule
		var channelsJSON string
		var lastCheckAt sql.NullTime
		if err := rows.Scan(&m.ID, &m.Name, &m.HostID, &m.HostName, &m.HostIP, &m.HostGroupID, &m.HostGroupName,
			&m.Field, &m.Operator, &m.Threshold, &m.CleanRule, &m.CheckInterval,
			&channelsJSON, &m.Enabled, &m.RepeatNotify, &lastCheckAt, &m.LastStatus,
			&m.CreatedAt, &m.UpdatedAt); err != nil {
			log.Printf("[metric-rule] scan error: %v", err)
			continue
		}
		json.Unmarshal([]byte(channelsJSON), &m.NotificationChannels)
		if m.NotificationChannels == nil {
			m.NotificationChannels = []string{}
		}
		if lastCheckAt.Valid {
			m.LastCheckAt = &lastCheckAt.Time
		}
		items = append(items, m)
	}
	if items == nil {
		items = []MetricRule{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items, "total": total})
}

// @Summary      创建指标规则
// @Description  创建一个新的指标告警规则
// @Tags         指标告警
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "指标规则配置"
// @Success      201   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/metric-rules [post]
func CreateMetricRule(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initMetricRuleTable(db)

	var body struct {
		Name                 string   `json:"name"`
		HostID               string   `json:"host_id"`
		HostName             string   `json:"host_name"`
		HostIP               string   `json:"host_ip"`
		HostGroupID          string   `json:"host_group_id"`
		Field                string   `json:"field"`
		Operator             string   `json:"operator"`
		Threshold            string   `json:"threshold"`
		CleanRule            string   `json:"clean_rule"`
		CheckInterval        int      `json:"check_interval"`
		NotificationChannels []string `json:"notification_channels"`
		Enabled              bool     `json:"enabled"`
		RepeatNotify         bool     `json:"repeat_notify"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}
	if body.Name == "" || body.Field == "" || body.Operator == "" {
		jsonError(w, "name, field, operator are required", 400)
		return
	}
	if body.HostID == "" && body.HostGroupID == "" {
		jsonError(w, "host_id or host_group_id is required", 400)
		return
	}
	if body.CheckInterval <= 0 {
		body.CheckInterval = 300
	}
	if body.NotificationChannels == nil {
		body.NotificationChannels = []string{}
	}

	id := uuid.New().String()
	channelsJSON, _ := json.Marshal(body.NotificationChannels)
	now := time.Now().UTC()

	_, err = db.Exec(`INSERT INTO metric_rules (id, name, host_id, host_name, host_ip, host_group_id, field, operator, threshold, clean_rule, check_interval, notification_channels, enabled, repeat_notify, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		id, body.Name, body.HostID, body.HostName, body.HostIP, body.HostGroupID, body.Field, body.Operator,
		body.Threshold, body.CleanRule, body.CheckInterval,
		string(channelsJSON), body.Enabled, body.RepeatNotify, now, now)
	if err != nil {
		log.Printf("[metric-rule] create error: %v", err)
		jsonError(w, "Failed to create metric rule: "+err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":      id,
		"message": "Metric rule created",
	})
}

// @Summary      更新指标规则
// @Description  更新指定的指标告警规则
// @Tags         指标告警
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "规则 ID"
// @Param        body  body      object  true  "指标规则配置"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/metric-rules/{id} [put]
func UpdateMetricRule(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initMetricRuleTable(db)

	id := mux.Vars(r)["id"]
	var body struct {
		Name                 *string  `json:"name"`
		HostID               *string  `json:"host_id"`
		HostName             *string  `json:"host_name"`
		HostGroupID          *string  `json:"host_group_id"`
		Field                *string  `json:"field"`
		Operator             *string  `json:"operator"`
		Threshold            *string  `json:"threshold"`
		CleanRule            *string  `json:"clean_rule"`
		CheckInterval        *int     `json:"check_interval"`
		NotificationChannels []string `json:"notification_channels"`
		Enabled              *bool    `json:"enabled"`
		RepeatNotify         *bool    `json:"repeat_notify"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}

	query := `UPDATE metric_rules SET updated_at = $1`
	args := []interface{}{time.Now().UTC()}
	argIdx := 2

	if body.Name != nil {
		query += `, name = $` + itoa(argIdx)
		args = append(args, *body.Name)
		argIdx++
	}
	if body.HostID != nil {
		query += `, host_id = $` + itoa(argIdx)
		args = append(args, *body.HostID)
		argIdx++
	}
	if body.HostName != nil {
		query += `, host_name = $` + itoa(argIdx)
		args = append(args, *body.HostName)
		argIdx++
	}
	if body.HostGroupID != nil {
		query += `, host_group_id = $` + itoa(argIdx)
		args = append(args, *body.HostGroupID)
		argIdx++
	}
	if body.Field != nil {
		query += `, field = $` + itoa(argIdx)
		args = append(args, *body.Field)
		argIdx++
	}
	if body.Operator != nil {
		query += `, operator = $` + itoa(argIdx)
		args = append(args, *body.Operator)
		argIdx++
	}
	if body.Threshold != nil {
		query += `, threshold = $` + itoa(argIdx)
		args = append(args, *body.Threshold)
		argIdx++
	}
	if body.CleanRule != nil {
		query += `, clean_rule = $` + itoa(argIdx)
		args = append(args, *body.CleanRule)
		argIdx++
	}
	if body.CheckInterval != nil {
		query += `, check_interval = $` + itoa(argIdx)
		args = append(args, *body.CheckInterval)
		argIdx++
	}
	if body.NotificationChannels != nil {
		channelsJSON, _ := json.Marshal(body.NotificationChannels)
		query += `, notification_channels = $` + itoa(argIdx)
		args = append(args, string(channelsJSON))
		argIdx++
	}
	if body.Enabled != nil {
		query += `, enabled = $` + itoa(argIdx)
		args = append(args, *body.Enabled)
		argIdx++
	}
	if body.RepeatNotify != nil {
		query += `, repeat_notify = $` + itoa(argIdx)
		args = append(args, *body.RepeatNotify)
		argIdx++
	}

	query += ` WHERE id = $` + itoa(argIdx)
	args = append(args, id)

	result, err := db.Exec(query, args...)
	if err != nil {
		log.Printf("[metric-rule] update error: %v", err)
		jsonError(w, "Failed to update metric rule: "+err.Error(), 500)
		return
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		jsonError(w, "Metric rule not found", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"message": "Metric rule updated"})
}

// @Summary      删除指标规则
// @Description  删除指定的指标告警规则
// @Tags         指标告警
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "规则 ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/metric-rules/{id} [delete]
func DeleteMetricRule(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initMetricRuleTable(db)

	id := mux.Vars(r)["id"]
	result, err := db.Exec(`DELETE FROM metric_rules WHERE id = $1`, id)
	if err != nil {
		log.Printf("[metric-rule] delete error: %v", err)
		jsonError(w, "Failed to delete metric rule: "+err.Error(), 500)
		return
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		jsonError(w, "Metric rule not found", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"message": "Metric rule deleted"})
}

// @Summary      预览字段最新探测值
// @Description  预览指定主机和字段的最新探测值
// @Tags         指标告警
// @Accept       json
// @Produce      json
// @Param        host_id  query     string  true  "主机 ID"
// @Param        field    query     string  true  "字段名"
// @Success      200      {object}  map[string]any
// @Failure      400      {object}  map[string]string
// @Router       /surveillance/metric-rules/preview-field [get]
func PreviewFieldLatestValue(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbeResultTable(db)

	hostID := r.URL.Query().Get("host_id")
	field := r.URL.Query().Get("field")
	if hostID == "" || field == "" {
		jsonError(w, "host_id and field are required", 400)
		return
	}

	var value string
	var createdAt time.Time
	err = db.QueryRow(`SELECT value, created_at FROM sys_probe_results 
		WHERE host_id = $1 AND field = $2 
		ORDER BY created_at DESC LIMIT 1`, hostID, field).Scan(&value, &createdAt)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"value": "", "created_at": nil})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"value": value, "created_at": createdAt})
}

// @Summary      测试阈值清洗脚本
// @Description  测试指定阈值清洗脚本对原始值的处理结果
// @Tags         指标告警
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "清洗测试参数"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Router       /surveillance/metric-rules/test-clean-rule [post]
func TestCleanRule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RawValue string `json:"raw_value"`
		Script   string `json:"script"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}
	if body.Script == "" {
		jsonError(w, "script is required", 400)
		return
	}

	cleaned, err := executeCleanRule(body.Script, body.RawValue)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"cleaned_value": "", "error": err.Error()})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"cleaned_value": cleaned, "error": ""})
}
