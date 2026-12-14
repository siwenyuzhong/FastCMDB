package surveillance

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// HostGroup 设备组结构体
type HostGroup struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	HostIDs     []string  `json:"host_ids"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// HostGroupMember 设备组成员
type HostGroupMember struct {
	ID        string    `json:"id"`
	GroupID   string    `json:"group_id"`
	HostID    string    `json:"host_id"`
	CreatedAt time.Time `json:"created_at"`
}

func initHostGroupTables(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS host_groups (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL UNIQUE,
		description TEXT DEFAULT '',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)

	db.Exec(`CREATE TABLE IF NOT EXISTS host_group_members (
		id TEXT PRIMARY KEY,
		group_id TEXT NOT NULL REFERENCES host_groups(id) ON DELETE CASCADE,
		host_id TEXT NOT NULL,
		created_at TIMESTAMPTZ DEFAULT NOW(),
		UNIQUE(group_id, host_id)
	)`)

	db.Exec(`CREATE INDEX IF NOT EXISTS idx_host_group_members_group ON host_group_members(group_id)`)
}

// @Summary      获取设备组列表
// @Description  获取所有设备组及其成员
// @Tags         设备组管理
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-groups [get]
func ListHostGroups(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostGroupTables(db)

	rows, err := db.Query(`SELECT id, name, COALESCE(description,''), created_at, updated_at FROM host_groups ORDER BY name`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var groups []HostGroup
	for rows.Next() {
		var g HostGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Description, &g.CreatedAt, &g.UpdatedAt); err != nil {
			continue
		}
		// 查询组内主机ID
		memberRows, err := db.Query(`SELECT host_id FROM host_group_members WHERE group_id = $1`, g.ID)
		if err == nil {
			for memberRows.Next() {
				var hostID string
				if memberRows.Scan(&hostID) == nil {
					g.HostIDs = append(g.HostIDs, hostID)
				}
			}
			memberRows.Close()
		}
		if g.HostIDs == nil {
			g.HostIDs = []string{}
		}
		groups = append(groups, g)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": groups})
}

// @Summary      创建设备组
// @Description  创建一个新的设备组
// @Tags         设备组管理
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "设备组配置"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/host-groups [post]
func CreateHostGroup(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostGroupTables(db)

	var req struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		HostIDs     []string `json:"host_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}

	if req.Name == "" {
		jsonError(w, "组名不能为空", 400)
		return
	}

	groupID := uuid.New().String()
	now := time.Now().UTC()

	_, err = db.Exec(`INSERT INTO host_groups (id, name, description, created_at, updated_at) VALUES ($1,$2,$3,$4,$5)`,
		groupID, req.Name, req.Description, now, now)
	if err != nil {
		jsonError(w, "创建失败: "+err.Error(), 500)
		return
	}

	// 添加成员
	for _, hostID := range req.HostIDs {
		memberID := uuid.New().String()
		db.Exec(`INSERT INTO host_group_members (id, group_id, host_id, created_at) VALUES ($1,$2,$3,$4)`,
			memberID, groupID, hostID, now)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"id": groupID, "message": "创建成功"})
}

// @Summary      更新设备组
// @Description  更新指定的设备组及其成员
// @Tags         设备组管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "设备组 ID"
// @Param        body  body      object  true  "设备组配置"
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/host-groups/{id} [put]
func UpdateHostGroup(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostGroupTables(db)

	vars := mux.Vars(r)
	groupID := vars["id"]

	var req struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		HostIDs     []string `json:"host_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}

	if req.Name == "" {
		jsonError(w, "组名不能为空", 400)
		return
	}

	now := time.Now().UTC()
	_, err = db.Exec(`UPDATE host_groups SET name=$1, description=$2, updated_at=$3 WHERE id=$4`,
		req.Name, req.Description, now, groupID)
	if err != nil {
		jsonError(w, "更新失败: "+err.Error(), 500)
		return
	}

	// 重建成员
	db.Exec(`DELETE FROM host_group_members WHERE group_id = $1`, groupID)
	for _, hostID := range req.HostIDs {
		memberID := uuid.New().String()
		db.Exec(`INSERT INTO host_group_members (id, group_id, host_id, created_at) VALUES ($1,$2,$3,$4)`,
			memberID, groupID, hostID, now)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"message": "更新成功"})
}

// @Summary      删除设备组
// @Description  删除指定的设备组
// @Tags         设备组管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "设备组 ID"
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/host-groups/{id} [delete]
func DeleteHostGroup(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initHostGroupTables(db)

	vars := mux.Vars(r)
	groupID := vars["id"]

	db.Exec(`DELETE FROM host_group_members WHERE group_id = $1`, groupID)
	_, err = db.Exec(`DELETE FROM host_groups WHERE id = $1`, groupID)
	if err != nil {
		jsonError(w, "删除失败: "+err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"message": "删除成功"})
}
