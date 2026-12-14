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

// MetricRuleHistory 指标规则执行历史
type MetricRuleHistory struct {
	ID           string    `json:"id"`
	RuleID       string    `json:"rule_id"`
	RuleName     string    `json:"rule_name"`
	HostID       string    `json:"host_id"`
	HostName     string    `json:"host_name"`
	HostIP       string    `json:"host_ip"`
	Field        string    `json:"field"`
	Operator     string    `json:"operator"`
	Threshold    string    `json:"threshold"`
	CurrentValue string    `json:"current_value"`
	Status       string    `json:"status"` // normal / alarming / unknown
	AlertSent    bool      `json:"alert_sent"`
	ErrorMessage string    `json:"error_message"`
	CheckedAt    time.Time `json:"checked_at"`
}

func initMetricRuleHistoryTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS metric_rule_history (
		id TEXT PRIMARY KEY,
		rule_id TEXT NOT NULL,
		rule_name TEXT DEFAULT '',
		host_id TEXT DEFAULT '',
		host_name TEXT DEFAULT '',
		host_ip TEXT DEFAULT '',
		field TEXT DEFAULT '',
		operator TEXT DEFAULT '',
		threshold TEXT DEFAULT '',
		current_value TEXT DEFAULT '',
		status TEXT DEFAULT 'unknown',
		alert_sent BOOLEAN DEFAULT false,
		error_message TEXT DEFAULT '',
		checked_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_metric_rule_history_rule ON metric_rule_history(rule_id)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_metric_rule_history_checked ON metric_rule_history(checked_at DESC)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_metric_rule_history_rule_host ON metric_rule_history(rule_id, host_id, checked_at DESC)`)
}

// InsertMetricRuleHistory 插入一条执行历史记录
func InsertMetricRuleHistory(db *sql.DB, h MetricRuleHistory) {
	initMetricRuleHistoryTable(db)
	if h.ID == "" {
		h.ID = uuid.New().String()
	}
	_, err := db.Exec(`INSERT INTO metric_rule_history 
		(id, rule_id, rule_name, host_id, host_name, host_ip, field, operator, threshold, current_value, status, alert_sent, error_message, checked_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		h.ID, h.RuleID, h.RuleName, h.HostID, h.HostName, h.HostIP,
		h.Field, h.Operator, h.Threshold, h.CurrentValue, h.Status,
		h.AlertSent, h.ErrorMessage, h.CheckedAt)
	if err != nil {
		log.Printf("[metric-history] insert error: %v", err)
	}
}

// @Summary      获取指标规则执行历史
// @Description  获取指定指标规则的执行历史记录
// @Tags         指标告警
// @Accept       json
// @Produce      json
// @Param        id      path      string  true  "规则 ID"
// @Param        limit   query     int     false  "每页数量"
// @Param        offset  query     int     false  "偏移量"
// @Success      200     {object}  map[string]any
// @Failure      500     {object}  map[string]string
// @Router       /surveillance/metric-rules/{id}/histories [get]
func ListMetricRuleHistories(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initMetricRuleHistoryTable(db)

	vars := mux.Vars(r)
	ruleID := vars["id"]
	if ruleID == "" {
		jsonError(w, "rule id is required", 400)
		return
	}

	limitStr := r.URL.Query().Get("limit")
	limit := 50
	if limitStr != "" {
		if v, err := strconv.Atoi(limitStr); err == nil && v > 0 && v <= 200 {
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

	// 查询总数
	var total int
	db.QueryRow(`SELECT COUNT(*) FROM metric_rule_history WHERE rule_id = $1`, ruleID).Scan(&total)

	rows, err := db.Query(`SELECT id, rule_id, rule_name, host_id, host_name, COALESCE(host_ip,''), 
		field, operator, threshold, COALESCE(current_value,''), status, alert_sent, COALESCE(error_message,''), checked_at
		FROM metric_rule_history WHERE rule_id = $1 ORDER BY checked_at DESC LIMIT $2 OFFSET $3`, ruleID, limit, offset)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []MetricRuleHistory
	for rows.Next() {
		var h MetricRuleHistory
		if err := rows.Scan(&h.ID, &h.RuleID, &h.RuleName, &h.HostID, &h.HostName, &h.HostIP,
			&h.Field, &h.Operator, &h.Threshold, &h.CurrentValue, &h.Status,
			&h.AlertSent, &h.ErrorMessage, &h.CheckedAt); err != nil {
			log.Printf("[metric-history] scan error: %v", err)
			continue
		}
		items = append(items, h)
	}
	if items == nil {
		items = []MetricRuleHistory{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"items": items,
		"total": total,
	})
}
