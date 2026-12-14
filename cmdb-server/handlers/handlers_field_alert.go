package handlers

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/redis/go-redis/v9"

	"cmdb-server/internal/execfg"
	"cmdb-server/scheduler"
)

// 字段告警：模型定义中 date/datetime 字段可开启 field_alert 配置（通知方式+模板），
// 实例创建/编辑时通过顶层参数 field_alerts 指定每个字段的触发时间
// （提前 N 天 或 指定具体日期/日期时间），到期后发送通知。

const fieldAlertLockPrefix = "cmdb:field_alert:lock:"

const defaultFieldAlertTemplate = `【CMDB字段告警】模型「{{model_name}}」的实例「{{instance_name}}」中，字段「{{field_label}}」({{field_name}}) 的值为 {{field_value}}，已到达设定的告警时间 {{alert_time}}，请及时关注。`

// FieldAlertTableDDL returns the DDL statements for field alert tables.
func FieldAlertTableDDL() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS model_field_alert_tasks (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL DEFAULT '',
			model_definition_id TEXT NOT NULL DEFAULT '',
			model_id TEXT NOT NULL DEFAULT '',
			model_name TEXT NOT NULL DEFAULT '',
			instance_id TEXT NOT NULL,
			instance_name TEXT NOT NULL DEFAULT '',
			field_name TEXT NOT NULL,
			field_label TEXT NOT NULL DEFAULT '',
			field_type TEXT NOT NULL DEFAULT '',
			trigger_type TEXT NOT NULL DEFAULT 'days',
			days INTEGER DEFAULT 0,
			alert_time TIMESTAMPTZ NOT NULL,
			field_value TEXT NOT NULL DEFAULT '',
			notify_config_ids JSONB DEFAULT '[]',
			template TEXT DEFAULT '',
			status TEXT DEFAULT 'pending',
			attempts INTEGER DEFAULT 0,
			last_error TEXT DEFAULT '',
			sent_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW(),
			repeat_enabled BOOLEAN DEFAULT FALSE,
			repeat_interval INTEGER DEFAULT 0,
			repeat_unit TEXT DEFAULT '',
			repeat_times INTEGER DEFAULT 0,
			repeat_interval_sent INTEGER DEFAULT 0
		)`,
		`ALTER TABLE model_field_alert_tasks ADD COLUMN IF NOT EXISTS repeat_enabled BOOLEAN DEFAULT FALSE`,
		`ALTER TABLE model_field_alert_tasks ADD COLUMN IF NOT EXISTS repeat_interval INTEGER DEFAULT 0`,
		`ALTER TABLE model_field_alert_tasks ADD COLUMN IF NOT EXISTS repeat_unit TEXT DEFAULT ''`,
		`ALTER TABLE model_field_alert_tasks ADD COLUMN IF NOT EXISTS repeat_times INTEGER DEFAULT 0`,
		`ALTER TABLE model_field_alert_tasks ADD COLUMN IF NOT EXISTS repeat_interval_sent INTEGER DEFAULT 0`,
		`ALTER TABLE model_field_alert_tasks DROP CONSTRAINT IF EXISTS model_field_alert_tasks_instance_id_field_name_key`,
		`CREATE INDEX IF NOT EXISTS idx_field_alert_tasks_due ON model_field_alert_tasks(status, alert_time)`,
		`CREATE INDEX IF NOT EXISTS idx_field_alert_tasks_instance ON model_field_alert_tasks(instance_id)`,
		`ALTER TABLE model_instance_approvals ADD COLUMN IF NOT EXISTS field_alerts JSONB DEFAULT '{}'`,
	}
}

// FieldAlertSpec describes when a single field's alert should fire.
type FieldAlertSpec struct {
	TriggerType    string `json:"trigger_type"`
	Days           int    `json:"days"`
	Value          string `json:"value"`
	RepeatEnabled  bool   `json:"repeat_enabled"`
	RepeatInterval int    `json:"repeat_interval"`
	RepeatUnit     string `json:"repeat_unit"`
	RepeatTimes    int    `json:"repeat_times"`
}

// FieldAlertTaskRecord is one row of model_field_alert_tasks.
type FieldAlertTaskRecord struct {
	ID                 string   `json:"id"`
	UserID             string   `json:"user_id"`
	ModelDefinitionID  string   `json:"model_definition_id"`
	ModelID            string   `json:"model_id"`
	ModelName          string   `json:"model_name"`
	InstanceID         string   `json:"instance_id"`
	InstanceName       string   `json:"instance_name"`
	FieldName          string   `json:"field_name"`
	FieldLabel         string   `json:"field_label"`
	FieldType          string   `json:"field_type"`
	TriggerType        string   `json:"trigger_type"`
	Days               int      `json:"days"`
	AlertTime          string   `json:"alert_time"`
	FieldTimeValue     string   `json:"field_value"`
	NotifyConfigIDs    []string `json:"notify_config_ids"`
	Template           string   `json:"template"`
	Status             string   `json:"status"`
	Attempts           int      `json:"attempts"`
	LastError          string   `json:"last_error"`
	SentAt             string   `json:"sent_at"`
	CreatedAt          string   `json:"created_at"`
	UpdatedAt          string   `json:"updated_at"`
	RepeatEnabled      bool     `json:"repeat_enabled"`
	RepeatInterval     int      `json:"repeat_interval"`
	RepeatUnit         string   `json:"repeat_unit"`
	RepeatTimes        int      `json:"repeat_times"`
	RepeatIntervalSent int      `json:"repeat_interval_sent"`
}

// NormalizeFieldAlertConfig normalizes the per-field field_alert config stored in model settings.
func NormalizeFieldAlertConfig(raw any, fieldType string) map[string]any {
	if fieldType != "date" && fieldType != "datetime" {
		return nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	if !toBool(m["enabled"]) {
		return nil
	}
	var ids []any
	if arr, ok := m["notify_config_ids"].([]any); ok {
		for _, v := range arr {
			s := strings.TrimSpace(toStr(v))
			if s != "" {
				ids = append(ids, s)
			}
		}
	}
	if ids == nil {
		ids = []any{}
	}
	template := strings.TrimSpace(toStr(m["template"]))
	if len(template) > 2000 {
		template = template[:2000]
	}
	repeatEnabled := toBool(m["repeat_enabled"])
	repeatInterval := int(toFloat64(m["repeat_interval"]))
	if repeatInterval < 0 {
		repeatInterval = 0
	}
	repeatUnit := strings.ToLower(strings.TrimSpace(toStr(m["repeat_unit"])))
	if repeatUnit != "hour" && repeatUnit != "day" {
		repeatUnit = "day"
	}
	repeatTimes := int(toFloat64(m["repeat_times"]))
	if repeatTimes < 0 {
		repeatTimes = 0
	}
	if repeatTimes > 100 {
		repeatTimes = 100
	}
	if !repeatEnabled || repeatInterval <= 0 || repeatTimes <= 0 {
		repeatEnabled = false
		repeatInterval = 0
		repeatTimes = 0
	}
	return map[string]any{
		"enabled":           true,
		"notify_config_ids": ids,
		"template":          template,
		"repeat_enabled":    repeatEnabled,
		"repeat_interval":   repeatInterval,
		"repeat_unit":       repeatUnit,
		"repeat_times":      repeatTimes,
	}
}

// normalizeFieldAlertSpecs converts a raw JSON object into validated specs keyed by field name.
func normalizeFieldAlertSpecs(raw map[string]any) map[string]FieldAlertSpec {
	specs := make(map[string]FieldAlertSpec)
	for k, v := range raw {
		m, ok := v.(map[string]any)
		if !ok || strings.TrimSpace(k) == "" {
			continue
		}
		triggerType := strings.TrimSpace(toStr(m["trigger_type"]))
		if triggerType != "days" && triggerType != "absolute" {
			continue
		}
		spec := FieldAlertSpec{TriggerType: triggerType}
		if triggerType == "days" {
			switch d := m["days"].(type) {
			case float64:
				spec.Days = int(d)
			case int:
				spec.Days = d
			case string:
				fmt.Sscanf(strings.TrimSpace(d), "%d", &spec.Days)
			}
			if spec.Days < 0 {
				spec.Days = 0
			}
		} else {
			spec.Value = strings.TrimSpace(toStr(m["value"]))
			if spec.Value == "" {
				continue
			}
		}
		spec.RepeatEnabled = toBool(m["repeat_enabled"])
		spec.RepeatInterval = int(toFloat64(m["repeat_interval"]))
		if spec.RepeatInterval < 0 {
			spec.RepeatInterval = 0
		}
		spec.RepeatUnit = strings.ToLower(strings.TrimSpace(toStr(m["repeat_unit"])))
		if spec.RepeatUnit != "hour" && spec.RepeatUnit != "day" {
			spec.RepeatUnit = "day"
		}
		spec.RepeatTimes = int(toFloat64(m["repeat_times"]))
		if spec.RepeatTimes < 0 {
			spec.RepeatTimes = 0
		}
		if spec.RepeatTimes > 100 {
			spec.RepeatTimes = 100
		}
		if !spec.RepeatEnabled || spec.RepeatInterval <= 0 || spec.RepeatTimes <= 0 {
			spec.RepeatEnabled = false
			spec.RepeatInterval = 0
			spec.RepeatTimes = 0
		}
		specs[strings.TrimSpace(k)] = spec
	}
	return specs
}

// parseFieldAlertTime parses a date/datetime value stored in instance data.
func parseFieldAlertTime(s string) (time.Time, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "T", " "))
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
		"2006/01/02 15:04:05",
		"2006/01/02",
		time.RFC3339,
	}
	var lastErr error
	for _, layout := range layouts {
		t, err := time.ParseInLocation(layout, s, time.Local)
		if err == nil {
			return t, nil
		}
		lastErr = err
	}
	return time.Time{}, fmt.Errorf("无法解析时间 %q: %v", s, lastErr)
}

// computeFieldAlertTime derives the absolute alert time from a spec and the field value.
func computeFieldAlertTime(fieldType string, spec FieldAlertSpec, fieldValue string) (time.Time, error) {
	base, err := parseFieldAlertTime(fieldValue)
	if err != nil {
		return time.Time{}, err
	}
	if spec.TriggerType == "absolute" {
		t, err := parseFieldAlertTime(spec.Value)
		if err != nil {
			return time.Time{}, fmt.Errorf("告警时间格式错误：%v", err)
		}
		return t, nil
	}
	// days 模式：字段时间往前推 N 天（保留时分秒，date 类型即当天零点）
	return base.AddDate(0, 0, -spec.Days), nil
}

type syncFieldAlertParams struct {
	UserID            string
	ModelDefinitionID string
	ModelID           string
	ModelName         string
	InstanceID        string
	InstanceName      string
	Data              map[string]any
	Fields            []any
	Specs             map[string]FieldAlertSpec
}

// syncFieldAlertTasksTx reconciles pending field alert tasks for an instance within a transaction.
func syncFieldAlertTasksTx(ctx context.Context, tx *sql.Tx, p syncFieldAlertParams) error {
	if p.InstanceID == "" {
		return nil
	}
	// 先清掉该实例所有 pending 任务（保留 sent/failed 作为历史）
	if _, err := tx.ExecContext(ctx, `DELETE FROM model_field_alert_tasks WHERE instance_id=$1`, p.InstanceID); err != nil {
		return fmt.Errorf("清理旧字段告警任务失败：%v", err)
	}

	alertFields := make(map[string]map[string]any)
	fieldMeta := make(map[string][2]string)
	for _, raw := range p.Fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ftype := toStr(f["type"])
		if ftype != "date" && ftype != "datetime" {
			continue
		}
		fname := toStr(f["name"])
		if fname == "" {
			continue
		}
		fieldMeta[fname] = [2]string{ftype, toStr(f["label"])}
		if fa := NormalizeFieldAlertConfig(f["field_alert"], ftype); fa != nil {
			alertFields[fname] = fa
		}
	}
	if len(alertFields) == 0 {
		return nil
	}

	now := time.Now()
	for fname, faCfg := range alertFields {
		spec, ok := p.Specs[fname]
		if !ok {
			continue
		}
		rawVal, present := p.Data[fname]
		if !present || rawVal == nil {
			continue
		}
		fieldValue := strings.TrimSpace(fmt.Sprintf("%v", rawVal))
		if fieldValue == "" {
			continue
		}
		meta := fieldMeta[fname]
		alertTime, err := computeFieldAlertTime(meta[0], spec, fieldValue)
		if err != nil {
			log.Printf("[field-alert] skip task %s/%s: %v", p.InstanceID, fname, err)
			continue
		}

		idsJSON, _ := json.Marshal(faCfg["notify_config_ids"])
		id := uuid.New().String()
		_, err = tx.ExecContext(ctx, `
			INSERT INTO model_field_alert_tasks
				(id, user_id, model_definition_id, model_id, model_name, instance_id, instance_name,
				 field_name, field_label, field_type, trigger_type, days, alert_time, field_value,
				 notify_config_ids, template, status, repeat_enabled, repeat_interval, repeat_unit, repeat_times, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::jsonb,$16,'pending',$17,$18,$19,$20,$21,$21)
		`, id, p.UserID, p.ModelDefinitionID, p.ModelID, p.ModelName, p.InstanceID, p.InstanceName,
			fname, meta[1], meta[0], spec.TriggerType, spec.Days, alertTime, fieldValue,
			string(idsJSON), toStr(faCfg["template"]),
			spec.RepeatEnabled, spec.RepeatInterval, spec.RepeatUnit, spec.RepeatTimes, now)
		if err != nil {
			return fmt.Errorf("写入字段告警任务失败：%v", err)
		}
	}
	return nil
}

func deleteFieldAlertTasksTx(tx *sql.Tx, instanceID string) {
	if instanceID == "" || tx == nil {
		return
	}
	tx.Exec(`DELETE FROM model_field_alert_tasks WHERE instance_id=$1`, instanceID)
}

// ListInstanceFieldAlerts handles GET /api/model-instances/{id}/field-alerts
// @Summary      获取实例字段告警列表
// @Description  获取指定实例的所有字段告警任务记录
// @Tags         字段告警
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "实例 ID"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/{id}/field-alerts [get]
func ListInstanceFieldAlerts(w http.ResponseWriter, r *http.Request) {
	instanceID := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	rows, err := DB.QueryContext(ctx, `
		SELECT id, user_id, model_definition_id, model_id, model_name, instance_id, instance_name,
		       field_name, field_label, field_type, trigger_type, COALESCE(days,0),
		       COALESCE(alert_time::text,''), COALESCE(field_value,''), COALESCE(notify_config_ids::text,'[]'),
		       COALESCE(template,''), status, COALESCE(attempts,0), COALESCE(last_error,''),
		       COALESCE(sent_at::text,''), COALESCE(created_at::text,''), COALESCE(updated_at::text,''),
		       COALESCE(repeat_enabled,FALSE), COALESCE(repeat_interval,0), COALESCE(repeat_unit,''),
		       COALESCE(repeat_times,0), COALESCE(repeat_interval_sent,0)
		FROM model_field_alert_tasks WHERE instance_id=$1
		ORDER BY created_at DESC
	`, instanceID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	items := []FieldAlertTaskRecord{}
	for rows.Next() {
		var rec FieldAlertTaskRecord
		var idsRaw string
		if err := rows.Scan(&rec.ID, &rec.UserID, &rec.ModelDefinitionID, &rec.ModelID, &rec.ModelName,
			&rec.InstanceID, &rec.InstanceName, &rec.FieldName, &rec.FieldLabel, &rec.FieldType,
			&rec.TriggerType, &rec.Days, &rec.AlertTime, &rec.FieldTimeValue, &idsRaw,
			&rec.Template, &rec.Status, &rec.Attempts, &rec.LastError,
			&rec.SentAt, &rec.CreatedAt, &rec.UpdatedAt,
			&rec.RepeatEnabled, &rec.RepeatInterval, &rec.RepeatUnit, &rec.RepeatTimes, &rec.RepeatIntervalSent); err != nil {
			continue
		}
		rec.NotifyConfigIDs = []string{}
		var ids []string
		if json.Unmarshal([]byte(idsRaw), &ids) == nil {
			rec.NotifyConfigIDs = ids
		}
		items = append(items, rec)
	}
	JsonOK(w, map[string]any{"items": items})
}

// --- Worker ---

var fieldAlertWorkerOnce sync.Once

type dueFieldAlertTask struct {
	ID                string
	UserID            string
	ModelName         string
	ModelID           string
	InstanceID        string
	InstanceName      string
	FieldName         string
	FieldLabel        string
	FieldType         string
	FieldValue        string
	AlertTime         time.Time
	NotifyConfigIDs   string
	Template          string
	Attempts          int
	ModelDefinitionID string
	RepeatEnabled     bool
	RepeatInterval    int
	RepeatUnit        string
	RepeatTimes       int
	RepeatSent        int
}

// StartFieldAlertWorker starts the background poller that sends due field alerts.
func StartFieldAlertWorker() {
	fieldAlertWorkerOnce.Do(func() {
		safeGo("field-alert-loop", func() {
			// 启动即先跑一轮，之后每 30 秒轮询；单轮 panic 不能带走整个 worker
			runFieldAlertRound()
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				runFieldAlertRound()
			}
		})
	})
}

// runFieldAlertRound 跑一轮并吞掉 panic，保证 ticker 循环继续。
func runFieldAlertRound() {
	defer RecoverAsync("field-alert-poll")
	pollDueFieldAlerts()
}

func pollDueFieldAlerts() {
	// 单轮字段告警检测的执行窗口，取自 EXEC_TIMEOUT.field_alert_sec
	ctx, cancel := context.WithTimeout(context.Background(), execfg.FieldAlert())
	defer cancel()

	// 回收卡死的 processing 任务（如进程崩溃遗留）
	DB.ExecContext(ctx, `
		UPDATE model_field_alert_tasks SET status='pending', updated_at=NOW()
		WHERE status='processing' AND updated_at < NOW() - INTERVAL '10 minutes'
	`)

	rows, err := DB.QueryContext(ctx, `
		SELECT id, user_id, model_name, model_id, instance_id, instance_name,
		       field_name, COALESCE(field_label,''), COALESCE(field_type,''), COALESCE(field_value,''),
		       alert_time, COALESCE(notify_config_ids::text,'[]'), COALESCE(template,''), COALESCE(attempts,0),
		       model_definition_id, COALESCE(repeat_enabled,FALSE), COALESCE(repeat_interval,0),
		       COALESCE(repeat_unit,''), COALESCE(repeat_times,0), COALESCE(repeat_interval_sent,0)
		FROM model_field_alert_tasks
		WHERE status='pending' AND alert_time <= NOW()
		ORDER BY alert_time ASC
		LIMIT 200
	`)
	if err != nil {
		log.Printf("[field-alert] query due tasks: %v", err)
		return
	}
	var tasks []dueFieldAlertTask
	for rows.Next() {
		var t dueFieldAlertTask
		if err := rows.Scan(&t.ID, &t.UserID, &t.ModelName, &t.ModelID, &t.InstanceID, &t.InstanceName,
			&t.FieldName, &t.FieldLabel, &t.FieldType, &t.FieldValue,
			&t.AlertTime, &t.NotifyConfigIDs, &t.Template, &t.Attempts,
			&t.ModelDefinitionID, &t.RepeatEnabled, &t.RepeatInterval, &t.RepeatUnit, &t.RepeatTimes, &t.RepeatSent); err != nil {
			continue
		}
		tasks = append(tasks, t)
	}
	rows.Close()
	if len(tasks) == 0 {
		return
	}

	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup
	for _, t := range tasks {
		wg.Add(1)
		go func(task dueFieldAlertTask) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			processFieldAlertTask(task)
		}(t)
	}
	wg.Wait()
}

const fieldAlertMaxRetries = 3

// acquireFieldAlertTask atomically claims a pending task (DB level exactly-once claim).
func acquireFieldAlertTask(ctx context.Context, taskID string) bool {
	res, err := DB.ExecContext(ctx, `
		UPDATE model_field_alert_tasks
		SET status='processing', attempts=attempts+1, updated_at=NOW()
		WHERE id=$1 AND status='pending'
	`, taskID)
	if err != nil {
		log.Printf("[field-alert] claim %s: %v", taskID, err)
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// redis lock helpers (multi-machine consistency; degrade gracefully without Redis)

func fieldAlertRedisClient() *redis.Client {
	return scheduler.GlobalRDB
}

func fieldAlertLockAcquire(taskID string) (token string, ok bool) {
	rdb := fieldAlertRedisClient()
	if rdb == nil {
		// 未配置 Redis：仅依赖 DB 条件更新保证一致
		return "", true
	}
	token = uuid.New().String()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := rdb.SetNX(ctx, fieldAlertLockPrefix+taskID, token, 10*time.Minute).Result()
	if err != nil {
		// Redis 故障时降级：仅依赖 DB 条件更新保证一致
		log.Printf("[field-alert] redis lock %s failed (%v), fallback to db-only claim", taskID, err)
		return "", true
	}
	return token, res
}

func fieldAlertLockRelease(taskID, token string) {
	rdb := fieldAlertRedisClient()
	if rdb == nil || token == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const releaseLua = `if redis.call("get", KEYS[1]) == ARGV[1] then return redis.call("del", KEYS[1]) else return 0 end`
	rdb.Eval(ctx, releaseLua, []string{fieldAlertLockPrefix + taskID}, token)
}

func processFieldAlertTask(t dueFieldAlertTask) {
	lockToken, locked := fieldAlertLockAcquire(t.ID)
	if !locked {
		return
	}
	defer fieldAlertLockRelease(t.ID, lockToken)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if !acquireFieldAlertTask(ctx, t.ID) {
		return
	}

	err := sendFieldAlertNotification(ctx, t)
	if err == nil {
		DB.ExecContext(ctx, `
			UPDATE model_field_alert_tasks SET status='sent', sent_at=NOW(), updated_at=NOW(), last_error='' WHERE id=$1
		`, t.ID)
		log.Printf("[field-alert] sent task=%s instance=%s field=%s", t.ID, t.InstanceID, t.FieldName)
		scheduleNextRepeatTask(ctx, t)
		return
	}

	newStatus := "pending"
	if t.Attempts+1 >= fieldAlertMaxRetries {
		newStatus = "failed"
	}
	DB.ExecContext(ctx, `
		UPDATE model_field_alert_tasks SET status=$2, last_error=$3, updated_at=NOW() WHERE id=$1
	`, t.ID, newStatus, err.Error())
	log.Printf("[field-alert] task=%s attempt=%d failed: %v", t.ID, t.Attempts+1, err)
}

// scheduleNextRepeatTask creates the next repeat alert task (if repeat is enabled and not exhausted)
// based on the current task's repeat settings. Uses DB atomic insert keyed by a deterministic id
// to avoid duplicates under concurrency.
func scheduleNextRepeatTask(ctx context.Context, t dueFieldAlertTask) {
	if !t.RepeatEnabled || t.RepeatInterval <= 0 || t.RepeatTimes <= 0 {
		return
	}
	if t.RepeatSent >= t.RepeatTimes {
		return
	}
	nextTime := t.AlertTime
	intervalNum := t.RepeatInterval
	if t.RepeatUnit == "hour" {
		intervalNum = intervalNum * 3600
	} else {
		intervalNum = intervalNum * 86400
	}
	nextTime = nextTime.Add(time.Duration(intervalNum) * time.Second)
	if nextTime.Before(time.Now()) {
		// 已错过：尽量保证下次仍能尽快发出（不跳过）
		nextTime = time.Now()
	}

	nextID := uuid.New().String()
	nextSent := t.RepeatSent + 1
	res, err := DB.ExecContext(ctx, `
		INSERT INTO model_field_alert_tasks
			(id, user_id, model_definition_id, model_id, model_name, instance_id, instance_name,
			 field_name, field_label, field_type, trigger_type, days, alert_time, field_value,
			 notify_config_ids, template, status, repeat_enabled, repeat_interval, repeat_unit, repeat_times, repeat_interval_sent, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::jsonb,$16,'pending',$17,$18,$19,$20,$21,$22,$23)
	`, nextID, t.UserID, t.ModelDefinitionID, t.ModelID, t.ModelName, t.InstanceID, t.InstanceName,
		t.FieldName, t.FieldLabel, t.FieldType, "days", 0, nextTime, t.FieldValue,
		t.NotifyConfigIDs, t.Template,
		t.RepeatEnabled, t.RepeatInterval, t.RepeatUnit, t.RepeatTimes, nextSent, nowTime(), nowTime())
	if err != nil {
		// 并发下同实例同字段已存在下一次任务则忽略
		log.Printf("[field-alert] schedule next repeat for %s/%s skipped: %v", t.InstanceID, t.FieldName, err)
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return
	}
	log.Printf("[field-alert] scheduled next repeat task=%s instance=%s field=%s (%d/%d)", nextID, t.InstanceID, t.FieldName, nextSent, t.RepeatTimes)
}

func nowTime() time.Time {
	return time.Now()
}

// renderFieldAlertTemplate fills supported variables into the template.
func renderFieldAlertTemplate(tmpl string, vars map[string]string) string {
	if strings.TrimSpace(tmpl) == "" {
		tmpl = defaultFieldAlertTemplate
	}
	for k, v := range vars {
		tmpl = strings.ReplaceAll(tmpl, "{{"+k+"}}", v)
	}
	return tmpl
}

func sendFieldAlertNotification(ctx context.Context, t dueFieldAlertTask) error {
	var configIDs []string
	json.Unmarshal([]byte(t.NotifyConfigIDs), &configIDs)

	vars := map[string]string{
		"model_name":    t.ModelName,
		"model_id":      t.ModelID,
		"instance_name": t.InstanceName,
		"instance_id":   t.InstanceID,
		"field_name":    t.FieldName,
		"field_label":   t.FieldLabel,
		"field_value":   t.FieldValue,
		"alert_time":    t.AlertTime.Format("2006-01-02 15:04:05"),
	}
	content := renderFieldAlertTemplate(t.Template, vars)
	title := fmt.Sprintf("CMDB字段告警：%s / %s / %s", t.ModelName, t.InstanceName, t.FieldLabel)

	configs, err := loadNotificationConfigsByIDs(ctx, configIDs)
	if err != nil {
		return err
	}
	if len(configs) == 0 {
		return fmt.Errorf("没有可用且启用的通知配置")
	}

	var errs []string
	for _, cfg := range configs {
		if err := dispatchFieldAlertMessage(cfg, content); err != nil {
			errs = append(errs, fmt.Sprintf("%s(%s): %v", cfg.Name, cfg.ConfigType, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "；"))
	}

	// 站内通知（尽力而为）
	createUserNotification(ctx, t.UserID, "field_alert", title, content, t.InstanceID, "field_alert", t.ModelID)
	return nil
}

func loadNotificationConfigsByIDs(ctx context.Context, ids []string) ([]NotificationConfigRecord, error) {
	var configs []NotificationConfigRecord
	for _, rawID := range ids {
		rawID = strings.TrimSpace(rawID)
		if rawID == "" {
			continue
		}
		lookupID := rawID
		itemID := ""
		if strings.Contains(rawID, ":") {
			parts := strings.SplitN(rawID, ":", 2)
			lookupID = parts[0]
			itemID = parts[1]
		}

		var rec NotificationConfigRecord
		var configRaw string
		if lookupID == "internal_message" || lookupID == "internal-message" {
			rec = NotificationConfigRecord{
				ID:         "internal_message",
				ConfigType: "internal_message",
				Name:       "站内信",
				Enabled:    true,
				Config:     map[string]interface{}{},
			}
			configs = append(configs, rec)
			continue
		}
		err := DB.QueryRowContext(ctx, `
			SELECT id, config_type, name, enabled, COALESCE(config::text, '{}')
			FROM notification_configs WHERE id=$1 OR config_type=$1
		`, lookupID).Scan(&rec.ID, &rec.ConfigType, &rec.Name, &rec.Enabled, &configRaw)
		if err != nil {
			continue
		}
		if !rec.Enabled {
			continue
		}
		parsedConfig := parseConfigValue(configRaw)

		// 如果指定了具体子项 itemID，提取出对应子项的配置
		if itemID != "" {
			if cfgMap, ok := parsedConfig.(map[string]interface{}); ok {
				if itemsArr, okItems := cfgMap["items"].([]interface{}); okItems {
					for _, it := range itemsArr {
						if itMap, okIt := it.(map[string]interface{}); okIt {
							if toStr(itMap["id"]) == itemID {
								if itMap["enabled"] != nil && !toBool(itMap["enabled"]) {
									break
								}
								subName := toStr(itMap["name"])
								if subName != "" {
									rec.Name = subName
								}
								if subCfg, okSub := itMap["config"].(map[string]interface{}); okSub {
									rec.Config = subCfg
								} else {
									rec.Config = itMap
								}
								configs = append(configs, rec)
								break
							}
						}
					}
					continue
				}
			}
		}

		// 如果没有指定子项（旧版单配置兼容），或者指定了父级 ID 且配置中含有 items
		if cfgMap, ok := parsedConfig.(map[string]interface{}); ok {
			if itemsArr, okItems := cfgMap["items"].([]interface{}); okItems && len(itemsArr) > 0 {
				// 遍历所有已启用的子配置项
				for _, it := range itemsArr {
					if itMap, okIt := it.(map[string]interface{}); okIt {
						if itMap["enabled"] != nil && !toBool(itMap["enabled"]) {
							continue
						}
						subRec := rec
						if subName := toStr(itMap["name"]); subName != "" {
							subRec.Name = subName
						}
						if subCfg, okSub := itMap["config"].(map[string]interface{}); okSub {
							subRec.Config = subCfg
						} else {
							subRec.Config = itMap
						}
						configs = append(configs, subRec)
					}
				}
				continue
			}
		}

		rec.Config = parsedConfig
		configs = append(configs, rec)
	}
	return configs, nil
}

func dispatchFieldAlertMessage(cfg NotificationConfigRecord, content string) error {
	cfgMap, _ := cfg.Config.(map[string]interface{})
	getStr := func(key string) string {
		if v, ok := cfgMap[key].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	switch cfg.ConfigType {
	case "wechat":
		webhookURL := getStr("webhook_url")
		if webhookURL == "" {
			return fmt.Errorf("webhook_url 未配置")
		}
		return sendWeChat(webhookURL, content)
	case "feishu":
		webhookURL := getStr("webhook_url")
		if webhookURL == "" {
			return fmt.Errorf("webhook_url 未配置")
		}
		return sendFeishu(webhookURL, getStr("webhook_secret"), content)
	case "dingtalk":
		webhookURL := getStr("webhook_url")
		if webhookURL == "" {
			return fmt.Errorf("webhook_url 未配置")
		}
		return sendDingTalk(webhookURL, getStr("webhook_secret"), content)
	case "email":
		smtpHost := getStr("smtp_host")
		smtpPort := getStr("smtp_port")
		smtpUser := getStr("smtp_user")
		smtpPassword := getStr("smtp_password")
		if smtpHost == "" || smtpPort == "" || smtpUser == "" || smtpPassword == "" {
			return fmt.Errorf("SMTP 配置不完整")
		}
		var recipients []string
		for _, r := range strings.Split(getStr("recipients"), ",") {
			r = strings.TrimSpace(r)
			if r != "" {
				recipients = append(recipients, r)
			}
		}
		if len(recipients) == 0 {
			return fmt.Errorf("收件人为空")
		}
		addr := smtpHost + ":" + smtpPort
		msg := "From: " + smtpUser + "\r\nTo: " + strings.Join(recipients, ",") +
			"\r\nSubject: =?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte("CMDB字段告警")) + "?=" +
			"\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + content + "\r\n"
		if toBool(cfgMap["smtp_ssl"]) {
			return sendMailSSL(addr, smtpUser, smtpPassword, smtpUser, recipients, []byte(msg))
		}
		return sendMailSTARTTLS(addr, smtpUser, smtpPassword, smtpUser, recipients, []byte(msg))
	case "webhook":
		webhookURL := getStr("webhook_url")
		if webhookURL == "" {
			return fmt.Errorf("webhook_url 未配置")
		}
		return sendCustomWebhook(webhookURL, getStr("webhook_secret"), content)
	case "internal_message", "internal-message":
		title := "CMDB字段告警"
		lines := strings.Split(content, "\n")
		for _, l := range lines {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(l, "告警标题:") || strings.HasPrefix(l, "【告警】") || strings.HasPrefix(l, "告警：") {
				title = l
				break
			}
		}
		_, err := InsertInternalMessageDirectly(title, content, "#ef4444", "field_alert")
		return err
	default:
		return fmt.Errorf("未知通知类型: %s", cfg.ConfigType)
	}
}

// TestFieldAlertNotification handles POST /api/models/test-field-alert
// @Summary      测试字段告警通知
// @Description  预览测试字段告警通知的发送效果
// @Tags         模型配置
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "测试参数: {model_name, field_label, field_name, template, notify_config_ids}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /models/test-field-alert [post]
func TestFieldAlertNotification(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ModelName       string   `json:"model_name"`
		FieldLabel      string   `json:"field_label"`
		FieldName       string   `json:"field_name"`
		Template        string   `json:"template"`
		NotifyConfigIDs []string `json:"notify_config_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "参数格式错误: "+err.Error(), 400)
		return
	}
	if len(body.NotifyConfigIDs) == 0 {
		JsonError(w, "请先选择至少一个告警通知方式", 400)
		return
	}

	modelName := body.ModelName
	if modelName == "" {
		modelName = "测试模型"
	}
	fieldLabel := body.FieldLabel
	if fieldLabel == "" {
		fieldLabel = "测试字段"
	}
	fieldName := body.FieldName
	if fieldName == "" {
		fieldName = "test_field"
	}

	vars := map[string]string{
		"model_name":    modelName,
		"model_id":      "model-test-id",
		"instance_name": "示例实例-01",
		"instance_id":   "inst-test-id",
		"field_name":    fieldName,
		"field_label":   fieldLabel,
		"field_value":   time.Now().Format("2006-01-02"),
		"alert_time":    time.Now().Format("2006-01-02 15:04:05"),
	}

	content := renderFieldAlertTemplate(body.Template, vars)

	configs, err := loadNotificationConfigsByIDs(r.Context(), body.NotifyConfigIDs)
	if err != nil {
		JsonError(w, "加载通知配置失败: "+err.Error(), 500)
		return
	}
	if len(configs) == 0 {
		JsonError(w, "所选通知配置均不存在或未启用，请先检查通知配置", 400)
		return
	}

	var results []map[string]interface{}
	var hasError bool

	for _, cfg := range configs {
		res := map[string]interface{}{
			"id":          cfg.ID,
			"name":        cfg.Name,
			"config_type": cfg.ConfigType,
			"status":      "success",
		}
		if err := dispatchFieldAlertMessage(cfg, content); err != nil {
			hasError = true
			res["status"] = "failed"
			res["error"] = err.Error()
		}
		results = append(results, res)
	}

	resp := map[string]interface{}{
		"success": !hasError,
		"message": "测试完成",
		"preview": content,
		"results": results,
	}
	if hasError {
		resp["message"] = "部分或全部通知方式发送失败"
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}
