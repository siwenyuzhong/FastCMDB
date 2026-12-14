package handlers

import (
	"database/sql"
	"fmt"
	"net/http"

	"github.com/gorilla/mux"
)

// ─── Types ────────────────────────────────────────────────────────────────────

// OpsWorkOrderCategory 是"运维工单"模块下的分类（如"防火墙策略路由操作"）。
type OpsWorkOrderCategory struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
}

// 目前只内置一个分类；后续新增分类按同样的 (key,name) 写入种子表即可。
var defaultOpsWorkOrderCategories = []OpsWorkOrderCategory{
	{Key: "firewall-policy-route", Name: "防火墙策略路由操作", Icon: "bi bi-router", Description: "防火墙策略路由的新增、调整与关闭申请", SortOrder: 1},
}

// InitOpsWorkOrderTables 建表并完成工单分类种子初始化。
// 工单分类/表结构语句幂等，重复启动不会产生重复数据。
// 导航分类/条目不再由启动逻辑播种，完全由管理员在「导航栏管理」页面自行添加。
func InitOpsWorkOrderTables() error {
	ddl := []string{
		`CREATE TABLE IF NOT EXISTS ops_workorder_categories (
			id TEXT PRIMARY KEY,
			key TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			icon TEXT DEFAULT 'bi bi-folder',
			description TEXT DEFAULT '',
			sort_order INTEGER DEFAULT 0,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		// 种子：按 key 幂等写入；name/icon/description/sort_order 跟随代码默认值更新，
		// 保证升级后分类展示与代码一致（与 module_definitions 的 path 同步策略相同）。
	}
	for _, stmt := range ddl {
		if _, err := DB.Exec(stmt); err != nil {
			return fmt.Errorf("create ops_workorder tables: %w", err)
		}
	}
	// 工单主表与操作留痕表（幂等，表结构见 handlers_ops_workorder_flow.go）。
	for _, stmt := range []string{opsWorkorderDDL, opsWorkorderLogDDL, opsWorkorderLogIdxDDL} {
		if _, err := DB.Exec(stmt); err != nil {
			return fmt.Errorf("create ops workorder flow tables: %w", err)
		}
	}
	migrateOpsWorkorderDeviceLink()

	for _, c := range defaultOpsWorkOrderCategories {
		if _, err := DB.Exec(`
			INSERT INTO ops_workorder_categories (id, key, name, icon, description, sort_order)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (key) DO UPDATE SET
				name = EXCLUDED.name,
				icon = EXCLUDED.icon,
				description = EXCLUDED.description,
				sort_order = EXCLUDED.sort_order,
				updated_at = NOW()`,
			"opswo-"+c.Key, c.Key, c.Name, c.Icon, c.Description, c.SortOrder); err != nil {
			return fmt.Errorf("seed ops workorder category %s: %w", c.Key, err)
		}
	}

	// 模块定义（ops-workorder）已由 SeedDefaultNavModules 写入，默认访问项也在那里由
	// arkCoreModuleKeys 统一处理。导航分类/条目不再由启动逻辑播种：新库首次启动时
	// 不自动建立「运维工单」导航分类与菜单项，完全由管理员在「导航栏管理」页面按需添加。
	return nil
}

// ─── Handlers ─────────────────────────────────────────────────────────────────

// ListOpsWorkOrderCategories GET /api/ops-workorders/categories
func ListOpsWorkOrderCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`
		SELECT id, key, name, COALESCE(icon, ''), COALESCE(description, ''), sort_order
		FROM ops_workorder_categories ORDER BY sort_order, name`)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	items := []OpsWorkOrderCategory{}
	for rows.Next() {
		var c OpsWorkOrderCategory
		if err := rows.Scan(&c.ID, &c.Key, &c.Name, &c.Icon, &c.Description, &c.SortOrder); err != nil {
			continue
		}
		items = append(items, c)
	}
	JsonOK(w, map[string]interface{}{"items": items})
}

// GetOpsWorkOrderCategory GET /api/ops-workorders/categories/{key}
func GetOpsWorkOrderCategory(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["key"]
	var c OpsWorkOrderCategory
	err := DB.QueryRow(`
		SELECT id, key, name, COALESCE(icon, ''), COALESCE(description, ''), sort_order
		FROM ops_workorder_categories WHERE key = $1 OR id = $1`, key).
		Scan(&c.ID, &c.Key, &c.Name, &c.Icon, &c.Description, &c.SortOrder)
	if err == sql.ErrNoRows {
		JsonError(w, "分类不存在", http.StatusNotFound)
		return
	}
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	JsonOK(w, c)
}

// RegisterOpsWorkOrderRoutes registers 运维工单 routes into the mux router.
func RegisterOpsWorkOrderRoutes(r *mux.Router) {
	r.HandleFunc("/ops-workorders/categories", WithPermission(ListOpsWorkOrderCategories, "ops-workorder:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/ops-workorders/categories/{key}", WithPermission(GetOpsWorkOrderCategory, "ops-workorder:read")).Methods("GET", "OPTIONS")
	registerOpsWorkorderFlowRoutes(r)
}
