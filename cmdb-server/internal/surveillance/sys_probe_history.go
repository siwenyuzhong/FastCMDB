package surveillance

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type SysProbeHistory struct {
	ID           string    `json:"id"`
	PolicyID     string    `json:"policy_id"`
	PolicyName   string    `json:"policy_name"`
	ProbeType    string    `json:"probe_type"`
	OsType       string    `json:"os_type"`
	Status       string    `json:"status"` // running, success, failed
	TotalHosts   int       `json:"total_hosts"`
	SuccessCount int       `json:"success_count"`
	FailedCount  int       `json:"failed_count"`
	Results      string    `json:"results"`
	Error        string    `json:"error,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

func initSysProbeHistoryTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS sys_probe_history (
		id TEXT PRIMARY KEY,
		policy_id TEXT DEFAULT '',
		policy_name TEXT DEFAULT '',
		probe_type TEXT DEFAULT '',
		os_type TEXT DEFAULT '',
		status TEXT DEFAULT 'running',
		total_hosts INTEGER DEFAULT 0,
		success_count INTEGER DEFAULT 0,
		failed_count INTEGER DEFAULT 0,
		results JSONB DEFAULT '{}',
		error TEXT DEFAULT '',
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`)
}

// @Summary      获取系统探测历史
// @Description  获取系统探测执行历史记录
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/sys-probe-history [get]
func ListSysProbeHistory(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbeHistoryTable(db)

	// 清理超过2分钟的运行中记录，标记为失败
	db.Exec(`UPDATE sys_probe_history SET status='failed', error='探测超时' WHERE status='running' AND created_at < NOW() - INTERVAL '2 minutes'`)

	rows, err := db.Query(`SELECT id, policy_id, policy_name, probe_type, os_type, status, total_hosts, success_count, failed_count, COALESCE(results,'{}'), COALESCE(error,''), created_at FROM sys_probe_history ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []SysProbeHistory
	for rows.Next() {
		var h SysProbeHistory
		if err := rows.Scan(&h.ID, &h.PolicyID, &h.PolicyName, &h.ProbeType, &h.OsType, &h.Status, &h.TotalHosts, &h.SuccessCount, &h.FailedCount, &h.Results, &h.Error, &h.CreatedAt); err != nil {
			log.Printf("[sys-probe-history] scan error: %v", err)
			continue
		}
		items = append(items, h)
	}
	if items == nil {
		items = []SysProbeHistory{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"items": items,
	})
}

// @Summary      创建系统探测历史
// @Description  创建一个系统探测历史记录
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "探测历史记录"
// @Success      201   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-history [post]
func CreateSysProbeHistory(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbeHistoryTable(db)

	var body struct {
		PolicyID     string `json:"policy_id"`
		PolicyName   string `json:"policy_name"`
		ProbeType    string `json:"probe_type"`
		OsType       string `json:"os_type"`
		Status       string `json:"status"`
		TotalHosts   int    `json:"total_hosts"`
		SuccessCount int    `json:"success_count"`
		FailedCount  int    `json:"failed_count"`
		Results      string `json:"results"`
		Error        string `json:"error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	_, err = db.Exec(`INSERT INTO sys_probe_history (id, policy_id, policy_name, probe_type, os_type, status, total_hosts, success_count, failed_count, results, error, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		id, body.PolicyID, body.PolicyName, body.ProbeType, body.OsType, body.Status, body.TotalHosts, body.SuccessCount, body.FailedCount, body.Results, body.Error, now)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":         id,
		"created_at": now,
	})
}

// @Summary      删除系统探测历史
// @Description  删除指定的系统探测历史记录
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "历史记录 ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-history/{id} [delete]
func DeleteSysProbeHistory(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbeHistoryTable(db)

	id := mux.Vars(r)["id"]
	result, err := db.Exec(`DELETE FROM sys_probe_history WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		jsonError(w, "记录不存在", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}
