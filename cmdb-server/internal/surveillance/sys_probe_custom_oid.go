package surveillance

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type CustomOid struct {
	ID          string `json:"id"`
	Oid         string `json:"oid"`
	Name        string `json:"name"`
	Description string `json:"description"`
	OsType      string `json:"os_type"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func initCustomOidTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS sys_probe_custom_oids (
		id TEXT PRIMARY KEY,
		oid TEXT NOT NULL,
		name TEXT NOT NULL,
		description TEXT DEFAULT '',
		os_type TEXT DEFAULT 'linux',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
}

// @Summary      获取自定义OID列表
// @Description  获取所有自定义OID配置，可按操作系统类型过滤
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        os_type  query     string  false  "操作系统类型"
// @Success      200      {object}  map[string]any
// @Failure      500      {object}  map[string]string
// @Router       /surveillance/sys-probe-custom-oids [get]
func ListCustomOids(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initCustomOidTable(db)

	osType := r.URL.Query().Get("os_type")

	var rows *sql.Rows
	if osType != "" {
		rows, err = db.Query(`SELECT id, oid, name, COALESCE(description,''), os_type, created_at, updated_at FROM sys_probe_custom_oids WHERE os_type=$1 ORDER BY created_at DESC`, osType)
	} else {
		rows, err = db.Query(`SELECT id, oid, name, COALESCE(description,''), os_type, created_at, updated_at FROM sys_probe_custom_oids ORDER BY created_at DESC`)
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []CustomOid
	for rows.Next() {
		var c CustomOid
		if err := rows.Scan(&c.ID, &c.Oid, &c.Name, &c.Description, &c.OsType, &c.CreatedAt, &c.UpdatedAt); err != nil {
			log.Printf("[custom-oid] scan error: %v", err)
			continue
		}
		items = append(items, c)
	}
	if items == nil {
		items = []CustomOid{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}

// @Summary      创建自定义OID
// @Description  创建一个新的自定义OID配置
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "自定义OID配置"
// @Success      201   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-custom-oids [post]
func CreateCustomOid(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initCustomOidTable(db)

	var body struct {
		Oid         string `json:"oid"`
		Name        string `json:"name"`
		Description string `json:"description"`
		OsType      string `json:"os_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}
	if body.Oid == "" || body.Name == "" {
		jsonError(w, "oid and name are required", 400)
		return
	}
	if body.OsType == "" {
		body.OsType = "linux"
	}

	id := uuid.New().String()
	_, err = db.Exec(`INSERT INTO sys_probe_custom_oids (id, oid, name, description, os_type, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,NOW(),NOW())`,
		id, body.Oid, body.Name, body.Description, body.OsType)
	if err != nil {
		jsonError(w, "Failed to create custom OID: "+err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]interface{}{"id": id})
}

// @Summary      更新自定义OID
// @Description  更新指定自定义OID配置
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "自定义OID ID"
// @Param        body  body      object  true  "自定义OID配置"
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-custom-oids/{id} [put]
func UpdateCustomOid(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initCustomOidTable(db)

	id := mux.Vars(r)["id"]
	var body struct {
		Oid         string `json:"oid"`
		Name        string `json:"name"`
		Description string `json:"description"`
		OsType      string `json:"os_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}

	_, err = db.Exec(`UPDATE sys_probe_custom_oids SET oid=$1, name=$2, description=$3, os_type=$4, updated_at=NOW() WHERE id=$5`,
		body.Oid, body.Name, body.Description, body.OsType, id)
	if err != nil {
		jsonError(w, "Failed to update custom OID: "+err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

// @Summary      删除自定义OID
// @Description  删除指定的自定义OID配置
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "自定义OID ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-custom-oids/{id} [delete]
func DeleteCustomOid(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initCustomOidTable(db)

	id := mux.Vars(r)["id"]
	result, err := db.Exec(`DELETE FROM sys_probe_custom_oids WHERE id=$1`, id)
	if err != nil {
		jsonError(w, "Failed to delete custom OID: "+err.Error(), 500)
		return
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		jsonError(w, "Custom OID not found", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}
