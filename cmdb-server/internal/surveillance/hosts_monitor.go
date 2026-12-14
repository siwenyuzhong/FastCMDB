package surveillance

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type HostsMonitor struct {
	ID        string                 `json:"id"`
	HostID    string                 `json:"host_id"`
	HostName  string                 `json:"host_name"`
	HostIP    string                 `json:"host_ip"`
	Data      map[string]interface{} `json:"data"`
	CreatedAt time.Time              `json:"created_at"`
	UpdatedAt time.Time              `json:"updated_at"`
}

type HostsMonitorField struct {
	ID          string `json:"id"`
	FieldName   string `json:"field_name"`
	FieldLabel  string `json:"field_label,omitempty"`
	FieldType   string `json:"field_type"`
	Description string `json:"description"`
	IsRequired  bool   `json:"is_required"`
	SortOrder   int    `json:"sort_order"`
	CreatedAt   string `json:"created_at"`
}

func initHostsMonitorTables(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS hosts_monitor_fields (
		id TEXT PRIMARY KEY,
		field_name TEXT NOT NULL UNIQUE,
		field_label TEXT DEFAULT '',
		field_type TEXT DEFAULT 'text',
		description TEXT DEFAULT '',
		is_required BOOLEAN DEFAULT false,
		sort_order INTEGER DEFAULT 0,
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	db.Exec(`ALTER TABLE hosts_monitor_fields ADD COLUMN IF NOT EXISTS field_label TEXT DEFAULT ''`)

	db.Exec(`CREATE TABLE IF NOT EXISTS hosts_monitor (
		id TEXT PRIMARY KEY,
		host_id TEXT NOT NULL,
		data JSONB DEFAULT '{}',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW(),
		UNIQUE(host_id)
	)`)

	db.Exec(`CREATE INDEX IF NOT EXISTS idx_hosts_monitor_host_id ON hosts_monitor(host_id)`)
}

// ==================== 字段管理 API ====================

// @Summary      获取主机监控字段列表
// @Description  获取所有主机监控自定义字段配置
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/hosts-monitor/fields [get]
func ListHostsMonitorFields(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostsMonitorTables(db)

	rows, err := db.Query(`SELECT id, field_name, COALESCE(field_label,''), field_type, COALESCE(description,''), is_required, sort_order, created_at FROM hosts_monitor_fields ORDER BY sort_order, created_at`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []HostsMonitorField
	for rows.Next() {
		var f HostsMonitorField
		if err := rows.Scan(&f.ID, &f.FieldName, &f.FieldLabel, &f.FieldType, &f.Description, &f.IsRequired, &f.SortOrder, &f.CreatedAt); err != nil {
			continue
		}
		items = append(items, f)
	}
	if items == nil {
		items = []HostsMonitorField{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}

// @Summary      创建主机监控字段
// @Description  创建一个新的主机监控自定义字段
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "字段配置"
// @Success      201   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/hosts-monitor/fields [post]
func CreateHostsMonitorField(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostsMonitorTables(db)

	var body struct {
		FieldName   string `json:"field_name"`
		FieldLabel  string `json:"field_label"`
		FieldType   string `json:"field_type"`
		Description string `json:"description"`
		IsRequired  bool   `json:"is_required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.FieldName == "" {
		jsonError(w, "字段ID不能为空", 400)
		return
	}
	if body.FieldType == "" {
		body.FieldType = "text"
	}

	// Check if field already exists
	var exists int
	db.QueryRow(`SELECT COUNT(*) FROM hosts_monitor_fields WHERE field_name=$1`, body.FieldName).Scan(&exists)
	if exists > 0 {
		jsonError(w, "字段已存在", 400)
		return
	}

	// Get max sort order
	var maxOrder int
	db.QueryRow(`SELECT COALESCE(MAX(sort_order),0) FROM hosts_monitor_fields`).Scan(&maxOrder)

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	_, err = db.Exec(`INSERT INTO hosts_monitor_fields (id, field_name, field_label, field_type, description, is_required, sort_order, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, body.FieldName, body.FieldLabel, body.FieldType, body.Description, body.IsRequired, maxOrder+1, now)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]interface{}{"id": id})
}

// @Summary      更新主机监控字段
// @Description  更新指定的主机监控自定义字段
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "字段 ID"
// @Param        body  body      object  true  "字段配置"
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/hosts-monitor/fields/{id} [put]
func UpdateHostsMonitorField(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostsMonitorTables(db)

	var body struct {
		FieldName   string `json:"field_name"`
		FieldLabel  string `json:"field_label"`
		FieldType   string `json:"field_type"`
		Description string `json:"description"`
		IsRequired  bool   `json:"is_required"`
		SortOrder   int    `json:"sort_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}

	_, err = db.Exec(`UPDATE hosts_monitor_fields SET field_name=$1, field_label=$2, field_type=$3, description=$4, is_required=$5, sort_order=$6 WHERE id=$7`,
		body.FieldName, body.FieldLabel, body.FieldType, body.Description, body.IsRequired, body.SortOrder, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

// @Summary      删除主机监控字段
// @Description  删除指定的主机监控自定义字段
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "字段 ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/hosts-monitor/fields/{id} [delete]
func DeleteHostsMonitorField(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostsMonitorTables(db)

	// Get field name before deleting
	var fieldName string
	db.QueryRow(`SELECT field_name FROM hosts_monitor_fields WHERE id=$1`, id).Scan(&fieldName)

	result, err := db.Exec(`DELETE FROM hosts_monitor_fields WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		jsonError(w, "字段不存在", 404)
		return
	}

	// Remove field from all hosts_monitor data
	if fieldName != "" {
		db.Exec(`UPDATE hosts_monitor SET data = data - $1`, fieldName)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

// ==================== 主机监控数据 API ====================

// @Summary      获取主机监控数据
// @Description  获取所有主机监控数据及字段配置
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/hosts-monitor [get]
func ListHostsMonitor(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostsMonitorTables(db)

	// Get fields
	fieldRows, err := db.Query(`SELECT id, field_name, COALESCE(field_label,''), field_type, COALESCE(description,''), is_required, sort_order FROM hosts_monitor_fields ORDER BY sort_order`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer fieldRows.Close()

	var fields []HostsMonitorField
	for fieldRows.Next() {
		var f HostsMonitorField
		if err := fieldRows.Scan(&f.ID, &f.FieldName, &f.FieldLabel, &f.FieldType, &f.Description, &f.IsRequired, &f.SortOrder); err == nil {
			fields = append(fields, f)
		}
	}

	// Get host monitor data with host info
	rows, err := db.Query(`
		SELECT hm.id, hm.host_id, COALESCE(h.name,''), COALESCE(h.ip_address,''), COALESCE(hm.data,'{}'), hm.created_at, hm.updated_at
		FROM hosts_monitor hm
		LEFT JOIN hosts h ON hm.host_id = h.id
		ORDER BY hm.updated_at DESC`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []HostsMonitor
	for rows.Next() {
		var m HostsMonitor
		var dataJSON string
		if err := rows.Scan(&m.ID, &m.HostID, &m.HostName, &m.HostIP, &dataJSON, &m.CreatedAt, &m.UpdatedAt); err != nil {
			continue
		}
		if dataJSON != "" {
			json.Unmarshal([]byte(dataJSON), &m.Data)
		}
		if m.Data == nil {
			m.Data = make(map[string]interface{})
		}
		items = append(items, m)
	}
	if items == nil {
		items = []HostsMonitor{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"items":  items,
		"fields": fields,
	})
}

// @Summary      创建主机监控数据
// @Description  创建一条主机监控数据
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "主机监控数据"
// @Success      201   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/hosts-monitor [post]
func CreateHostsMonitor(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostsMonitorTables(db)

	var body struct {
		HostID string                 `json:"host_id"`
		Data   map[string]interface{} `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.HostID == "" {
		jsonError(w, "host_id不能为空", 400)
		return
	}
	if body.Data == nil {
		body.Data = make(map[string]interface{})
	}

	// Check if already exists
	var existsID string
	err = db.QueryRow(`SELECT id FROM hosts_monitor WHERE host_id=$1`, body.HostID).Scan(&existsID)
	if err == nil && existsID != "" {
		// Update existing
		dataJSON, _ := json.Marshal(body.Data)
		now := time.Now().UTC().Format(time.RFC3339)
		db.Exec(`UPDATE hosts_monitor SET data=$1, updated_at=$2 WHERE id=$3`, string(dataJSON), now, existsID)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"id": existsID})
		return
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	dataJSON, _ := json.Marshal(body.Data)

	_, err = db.Exec(`INSERT INTO hosts_monitor (id, host_id, data, created_at, updated_at) VALUES ($1,$2,$3,$4,$5)`,
		id, body.HostID, string(dataJSON), now, now)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]interface{}{"id": id})
}

// @Summary      更新主机监控数据
// @Description  更新指定的主机监控数据
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "记录 ID"
// @Param        body  body      object  true  "主机监控数据"
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/hosts-monitor/{id} [put]
func UpdateHostsMonitor(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostsMonitorTables(db)

	var body struct {
		Data map[string]interface{} `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}

	dataJSON, _ := json.Marshal(body.Data)
	now := time.Now().UTC().Format(time.RFC3339)

	_, err = db.Exec(`UPDATE hosts_monitor SET data=$1, updated_at=$2 WHERE id=$3`, string(dataJSON), now, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

// @Summary      删除主机监控数据
// @Description  删除指定的主机监控数据
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "记录 ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/hosts-monitor/{id} [delete]
func DeleteHostsMonitor(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostsMonitorTables(db)

	result, err := db.Exec(`DELETE FROM hosts_monitor WHERE id=$1`, id)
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

// @Summary      批量更新主机监控数据
// @Description  批量更新多条主机监控数据
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "批量更新数据"
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/hosts-monitor/batch [post]
func BatchUpdateHostsMonitor(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostsMonitorTables(db)

	var body struct {
		Updates []struct {
			HostID string                 `json:"host_id"`
			Data   map[string]interface{} `json:"data"`
		} `json:"updates"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}

	successCount := 0
	for _, u := range body.Updates {
		if u.HostID == "" {
			continue
		}
		dataJSON, _ := json.Marshal(u.Data)
		now := time.Now().UTC().Format(time.RFC3339)

		var existsID string
		err := db.QueryRow(`SELECT id FROM hosts_monitor WHERE host_id=$1`, u.HostID).Scan(&existsID)
		if err == nil && existsID != "" {
			db.Exec(`UPDATE hosts_monitor SET data=data::jsonb || $1::jsonb, updated_at=$2 WHERE id=$3`, string(dataJSON), now, existsID)
		} else {
			id := uuid.New().String()
			db.Exec(`INSERT INTO hosts_monitor (id, host_id, data, created_at, updated_at) VALUES ($1,$2,$3,$4,$5)`,
				id, u.HostID, string(dataJSON), now, now)
		}
		successCount++
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success_count": successCount,
	})
}
