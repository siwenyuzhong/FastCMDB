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

type MappingRule struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Field       string `json:"field"`
	FieldLabel  string `json:"field_label"`
	Pattern     string `json:"pattern"`
	ProbeType   string `json:"probe_type"`
	Script      string `json:"script,omitempty"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func initMappingRuleTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS sys_probe_mapping_rules (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		field TEXT NOT NULL,
		field_label TEXT DEFAULT '',
		pattern TEXT DEFAULT '',
		probe_type TEXT DEFAULT 'snmp',
		script TEXT DEFAULT '',
		description TEXT DEFAULT '',
		enabled BOOLEAN DEFAULT true,
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	db.Exec(`ALTER TABLE sys_probe_mapping_rules ADD COLUMN IF NOT EXISTS probe_type TEXT DEFAULT 'snmp'`)
	db.Exec(`ALTER TABLE sys_probe_mapping_rules ADD COLUMN IF NOT EXISTS enabled BOOLEAN DEFAULT true`)
	db.Exec(`ALTER TABLE sys_probe_mapping_rules ADD COLUMN IF NOT EXISTS field_label TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE sys_probe_mapping_rules ADD COLUMN IF NOT EXISTS script TEXT DEFAULT ''`)
}

// @Summary      获取映射规则列表
// @Description  获取所有探测映射规则
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/sys-probe-mapping-rules [get]
func ListMappingRules(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initMappingRuleTable(db)

	rows, err := db.Query(`SELECT id, name, field, COALESCE(field_label,''), COALESCE(pattern,''), COALESCE(probe_type,'snmp'), COALESCE(script,''), COALESCE(description,''), COALESCE(enabled,true), created_at, updated_at FROM sys_probe_mapping_rules ORDER BY created_at DESC`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []MappingRule
	for rows.Next() {
		var r MappingRule
		if err := rows.Scan(&r.ID, &r.Name, &r.Field, &r.FieldLabel, &r.Pattern, &r.ProbeType, &r.Script, &r.Description, &r.Enabled, &r.CreatedAt, &r.UpdatedAt); err != nil {
			log.Printf("[mapping] scan error: %v", err)
			continue
		}
		items = append(items, r)
	}
	if items == nil {
		items = []MappingRule{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}

// @Summary      创建映射规则
// @Description  创建一个新的探测映射规则
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "映射规则配置"
// @Success      201   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-mapping-rules [post]
func CreateMappingRule(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initMappingRuleTable(db)

	var body struct {
		Name        string `json:"name"`
		Field       string `json:"field"`
		FieldLabel  string `json:"field_label"`
		Pattern     string `json:"pattern"`
		ProbeType   string `json:"probe_type"`
		Script      string `json:"script"`
		Description string `json:"description"`
		Enabled     *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" || body.Field == "" {
		jsonError(w, "名称和字段不能为空", 400)
		return
	}
	if body.ProbeType == "" {
		body.ProbeType = "snmp"
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	_, err = db.Exec(`INSERT INTO sys_probe_mapping_rules (id, name, field, field_label, pattern, probe_type, script, description, enabled, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		id, body.Name, body.Field, body.FieldLabel, body.Pattern, body.ProbeType, body.Script, body.Description, enabled, now, now)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]interface{}{"id": id})
}

// @Summary      更新映射规则
// @Description  更新指定的探测映射规则
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "映射规则 ID"
// @Param        body  body      object  true  "映射规则配置"
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-mapping-rules/{id} [put]
func UpdateMappingRule(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initMappingRuleTable(db)

	var body struct {
		Name        string `json:"name"`
		Field       string `json:"field"`
		FieldLabel  string `json:"field_label"`
		Pattern     string `json:"pattern"`
		ProbeType   string `json:"probe_type"`
		Script      string `json:"script"`
		Description string `json:"description"`
		Enabled     *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	_, err = db.Exec(`UPDATE sys_probe_mapping_rules SET name=$1, field=$2, field_label=$3, pattern=$4, probe_type=$5, script=$6, description=$7, enabled=$8, updated_at=$9 WHERE id=$10`,
		body.Name, body.Field, body.FieldLabel, body.Pattern, body.ProbeType, body.Script, body.Description, enabled, now, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

// @Summary      删除映射规则
// @Description  删除指定的探测映射规则
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "映射规则 ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-mapping-rules/{id} [delete]
func DeleteMappingRule(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initMappingRuleTable(db)

	result, err := db.Exec(`DELETE FROM sys_probe_mapping_rules WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		jsonError(w, "规则不存在", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}
