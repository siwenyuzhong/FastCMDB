package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"
)

// ─── Types ────────────────────────────────────────────────────────────────────

type NavCategoryDef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Icon      string `json:"icon"`
	SortOrder int    `json:"sort_order"`
}

type NavCategoryItemDef struct {
	ID         string `json:"id"`
	CategoryID string `json:"category_id"`
	ModuleKey  string `json:"module_key"`
	SortOrder  int    `json:"sort_order"`
}

type NavCategoryWithItems struct {
	ID        string               `json:"id"`
	Name      string               `json:"name"`
	Icon      string               `json:"icon"`
	SortOrder int                  `json:"sort_order"`
	Items     []NavCategoryItemDef `json:"items"`
}

type ModuleDefinition struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Icon      string `json:"icon"`
	Path      string `json:"path"`
	Category  string `json:"category"`
	Enabled   bool   `json:"enabled"`
	SortOrder int    `json:"sort_order"`
}

type ModuleGroupDef struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type ModuleGroupWithModules struct {
	ModuleGroupDef
	Modules        []string `json:"modules"`
	UserCount      int      `json:"user_count"`
	UserGroupCount int      `json:"user_group_count"`
}

type ModuleUserInfo struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

// ─── Default Modules ─────────────────────────────────────────────────────────

var defaultModuleDefs = []ModuleDefinition{
	{Key: "home", Name: "首页", Icon: "bi bi-house-door", Path: "/", Category: "main", Enabled: true, SortOrder: 0},
	{Key: "chat", Name: "查询助手", Icon: "bi bi-robot", Path: "/chat", Category: "main", Enabled: true, SortOrder: 1},
	{Key: "dashboard", Name: "工作看板", Icon: "bi bi-graph-up", Path: "/dashboard", Category: "main", Enabled: true, SortOrder: 2},
	{Key: "models", Name: "模型配置", Icon: "bi bi-pencil-square", Path: "/models", Category: "main", Enabled: true, SortOrder: 3},
	{Key: "model-instances", Name: "模型数据", Icon: "bi bi-card-list", Path: "/model-instances", Category: "main", Enabled: true, SortOrder: 4},
	{Key: "approval-history", Name: "入库审批", Icon: "bi bi-clipboard-check", Path: "/approval-history", Category: "main", Enabled: true, SortOrder: 4},
	{Key: "idc", Name: "机房管理", Icon: "bi bi-houses", Path: "/idc", Category: "main", Enabled: true, SortOrder: 6},
	{Key: "vc-management", Name: "VC管理", Icon: "bi bi-cloud-arrow-up", Path: "/vc-management", Category: "main", Enabled: true, SortOrder: 7},
	{Key: "asset-discovery", Name: "资产发现", Icon: "bi bi-hourglass-split", Path: "/asset-discovery", Category: "main", Enabled: true, SortOrder: 8},
	{Key: "tool-orchestration", Name: "工具编排", Icon: "bi bi-diagram-3", Path: "/tool-orchestration", Category: "main", Enabled: true, SortOrder: 8},
	{Key: "scripts", Name: "工具库", Icon: "bi bi-terminal", Path: "/scripts", Category: "main", Enabled: true, SortOrder: 9},
	{Key: "tasks", Name: "任务管理", Icon: "bi bi-alarm", Path: "/tasks", Category: "main", Enabled: true, SortOrder: 10},
	{Key: "hosts", Name: "主机管理", Icon: "bi bi-laptop", Path: "/hosts", Category: "main", Enabled: true, SortOrder: 11},
	{Key: "passwords", Name: "密码管理", Icon: "bi bi-key", Path: "/passwords", Category: "main", Enabled: true, SortOrder: 12},
	{Key: "inspection", Name: "巡检中心", Icon: "bi bi-shield-check", Path: "/inspection", Category: "main", Enabled: true, SortOrder: 14},
	{Key: "ai-graph", Name: "模型视图", Icon: "bi bi-boxes", Path: "/platform-config/ai-graph", Category: "main", Enabled: true, SortOrder: 15},
	{Key: "task-history", Name: "任务历史", Icon: "bi bi-files", Path: "/tasks/history", Category: "main", Enabled: true, SortOrder: 16},
	{Key: "permission-management", Name: "权限管理", Icon: "bi bi-shield-lock", Path: "/platform-config/permissions", Category: "main", Enabled: true, SortOrder: 19},
	{Key: "data-validity", Name: "时效管理", Icon: "bi bi-clock", Path: "/platform-config/data-validity", Category: "main", Enabled: true, SortOrder: 20},
	{Key: "api-docs", Name: "API文档", Icon: "bi bi-book", Path: "/platform-config/api-docs", Category: "main", Enabled: true, SortOrder: 21},
	{Key: "notification-config", Name: "通知配置", Icon: "bi bi-bell", Path: "/platform-config/notification-config", Category: "main", Enabled: true, SortOrder: 22},
	{Key: "model-data-management", Name: "模数管理", Icon: "bi bi-database", Path: "/platform-config/model-data-management", Category: "main", Enabled: true, SortOrder: 23},
	{Key: "instance-changes", Name: "变更记录", Icon: "bi bi-clock-history", Path: "/platform-config/instance-changes", Category: "main", Enabled: true, SortOrder: 23},
	{Key: "alert-management", Name: "告警管理", Icon: "bi bi-shield-exclamation", Path: "/platform-config/alert-management", Category: "main", Enabled: true, SortOrder: 24},
	{Key: "product-docs", Name: "文档管理", Icon: "bi bi-file-text", Path: "/platform-config/product-docs", Category: "main", Enabled: true, SortOrder: 25},
	{Key: "internal-messages", Name: "站内信", Icon: "bi bi-envelope-paper", Path: "/platform-config/internal-messages", Category: "main", Enabled: true, SortOrder: 28},
	{Key: "feedback", Name: "意见反馈", Icon: "bi bi-chat-square-text", Path: "/feedback", Category: "main", Enabled: true, SortOrder: 27},
	{Key: "module-management", Name: "模块管理", Icon: "bi bi-puzzle", Path: "/platform-config/module-management", Category: "main", Enabled: true, SortOrder: 29},
	{Key: "nav-management", Name: "导航管理", Icon: "bi bi-list-ul", Path: "/platform-config/nav-management", Category: "main", Enabled: true, SortOrder: 30},
	{Key: "system-config", Name: "配置管理", Icon: "bi bi-sliders2", Path: "/platform-config/system-config", Category: "main", Enabled: true, SortOrder: 38},
	{Key: "surveillance", Name: "监控管理", Icon: "bi bi-activity", Path: "/surveillance", Category: "main", Enabled: true, SortOrder: 31},
	{Key: "host-monitor", Name: "主机监控", Icon: "bi bi-pc-display", Path: "/host-monitor", Category: "main", Enabled: true, SortOrder: 32},
	{Key: "agent-management", Name: "Agent管理", Icon: "bi bi-hdd-network", Path: "/agent-management", Category: "main", Enabled: true, SortOrder: 33},
	{Key: "probe-policy", Name: "策略管理", Icon: "bi bi-list-check", Path: "/probe-policy", Category: "main", Enabled: true, SortOrder: 34},
	{Key: "web-probe", Name: "网页拨测", Icon: "bi bi-globe", Path: "/web-probe", Category: "main", Enabled: true, SortOrder: 35},
	{Key: "metric-rules", Name: "指标管理", Icon: "bi bi-speedometer", Path: "/metric-rules", Category: "main", Enabled: true, SortOrder: 36},
	{Key: "ops-workorder", Name: "运维工单", Icon: "bi bi-clipboard2-check", Path: "/ops-workorder", Category: "main", Enabled: true, SortOrder: 37},
}

// arkCoreModuleKeys 是方舟(ARK)登录用户首次登录后应始终可见的核心模块：
// 首页、工作看板、查询助手、模型配置、模型数据。
//
// 与"方舟默认用户"角色授予的查看权限一一对应（home:read / dashboard:read /
// assistant-chat:use / model:read / model-instance:read）。
var arkCoreModuleKeys = []string{"home", "dashboard", "chat", "models", "model-instances", "ops-workorder"}

// adminCoreModuleKeys 是"管理员默认访问项"的初始勾选项：
// 首页/查询助手/工作看板/模型配置/模型数据/机房管理/VC管理/工具库/任务管理/任务历史/权限管理/时效管理/变更记录/模块管理。
// 仅在管理员尚未保存过配置时写入作为 Tab 草稿，一旦保存过不再改动。
var adminCoreModuleKeys = []string{
	"home",                  // 首页
	"chat",                  // 查询助手
	"dashboard",             // 工作看板
	"models",                // 模型配置
	"model-instances",       // 模型数据
	"idc",                   // 机房管理
	"vc-management",         // VC管理
	"scripts",               // 工具库
	"passwords",             // 密码管理
	"tasks",                 // 任务管理
	"task-history",          // 任务历史
	"permission-management", // 权限管理
	"data-validity",         // 时效管理
	"instance-changes",      // 变更记录
	"module-management",     // 模块管理（强制项）
}

// adminForcedModuleKeys 是未绑定模块组的管理员用户始终可见的模块（强制项）：
// 即使"管理员默认访问项"收敛了可见范围，也必须保留"模块管理"入口，
// 避免管理员保存后无法回到本页再添加其他模块而把自己锁在外面。
var adminForcedModuleKeys = []string{"module-management", "passwords"}

// ─── DDL ──────────────────────────────────────────────────────────────────────

func NavModuleTablesDDL() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS nav_categories (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT DEFAULT 'bi bi-folder',
			sort_order INTEGER DEFAULT 0,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS nav_category_items (
			id TEXT PRIMARY KEY,
			category_id TEXT NOT NULL REFERENCES nav_categories(id) ON DELETE CASCADE,
			module_key TEXT NOT NULL,
			sort_order INTEGER DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_nav_category_items_category_id ON nav_category_items(category_id)`,
		// 历史遗留表：曾用于内置导航分类（"运维工单"）的一次性播种标记，现播种逻辑已移除，
		// 保留建表仅为兼容已有库，不再被读写。
		`CREATE TABLE IF NOT EXISTS nav_builtin_seed_meta (
			id INTEGER PRIMARY KEY DEFAULT 1 CHECK (id = 1),
			seeded BOOLEAN NOT NULL DEFAULT FALSE,
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS module_definitions (
			key TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT DEFAULT '',
			path TEXT DEFAULT '',
			category TEXT DEFAULT 'main',
			enabled BOOLEAN DEFAULT TRUE,
			sort_order INTEGER DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS module_groups (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS module_group_modules (
			group_id TEXT NOT NULL REFERENCES module_groups(id) ON DELETE CASCADE,
			module_key TEXT NOT NULL REFERENCES module_definitions(key) ON DELETE CASCADE,
			PRIMARY KEY (group_id, module_key)
		)`,
		`CREATE TABLE IF NOT EXISTS module_group_users (
			group_id TEXT NOT NULL REFERENCES module_groups(id) ON DELETE CASCADE,
			user_id TEXT NOT NULL REFERENCES users(id),
			PRIMARY KEY (group_id, user_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_module_group_users_user_id ON module_group_users(user_id)`,
		`CREATE TABLE IF NOT EXISTS user_groups (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS user_group_members (
			group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
			user_id TEXT NOT NULL REFERENCES users(id),
			PRIMARY KEY (group_id, user_id)
		)`,
		`CREATE TABLE IF NOT EXISTS module_group_user_groups (
			module_group_id TEXT NOT NULL REFERENCES module_groups(id) ON DELETE CASCADE,
			user_group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
			PRIMARY KEY (module_group_id, user_group_id)
		)`,
		`CREATE TABLE IF NOT EXISTS module_default_access (
			module_key TEXT PRIMARY KEY REFERENCES module_definitions(key) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS module_default_access_meta (
			id INTEGER PRIMARY KEY DEFAULT 1 CHECK (id = 1),
			configured BOOLEAN NOT NULL DEFAULT FALSE,
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS module_admin_access (
			module_key TEXT PRIMARY KEY REFERENCES module_definitions(key) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS module_admin_access_meta (
			id INTEGER PRIMARY KEY DEFAULT 1 CHECK (id = 1),
			configured BOOLEAN NOT NULL DEFAULT FALSE,
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`ALTER TABLE user_groups ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ DEFAULT NOW()`,
	}
}

func SeedDefaultNavModules() error {
	// 清理已废弃的历史重复模块（如审批通知 key='notification'）
	DB.Exec(`DELETE FROM module_definitions WHERE key = 'notification'`)
	// 命令黑名单已从模块管理/导航中移除（改由主机管理页按钮进入），清理历史数据
	DB.Exec(`DELETE FROM nav_category_items WHERE module_key = 'command-blacklist'`)
	DB.Exec(`DELETE FROM module_definitions WHERE key = 'command-blacklist'`)

	for _, m := range defaultModuleDefs {
		// path 是内置模块的路由地址，不由模块管理 UI 维护（UpdateModuleDef 仅可改 name/enabled），
		// 因此需在每次启动时与代码默认值保持同步；否则历史遗留的错误 path（如 dashboard 曾被种成 "/"
		// 与 home 撞车）无法被修正，导致前端侧边栏"工作看板"与"首页"指向同一地址。
		_, err := DB.Exec(`
			INSERT INTO module_definitions (key, name, icon, path, category, enabled, sort_order)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (key) DO UPDATE SET path = EXCLUDED.path`,
			m.Key, m.Name, m.Icon, m.Path, m.Category, m.Enabled, m.SortOrder)
		if err != nil {
			return fmt.Errorf("seed module %s: %w", m.Key, err)
		}
	}
	// 确保"新用户默认访问项"配置元数据行存在。
	// configured=FALSE 表示尚未配置，此时未绑定模块组的用户仍可见"全部启用模块"（沿用旧行为）；
	// 首次播种默认项后会被置为 TRUE（见下方），因此正常启动后默认项即生效。
	DB.Exec(`INSERT INTO module_default_access_meta (id, configured) VALUES (1, FALSE) ON CONFLICT (id) DO NOTHING`)

	// 预置"新用户默认访问项"的初始勾选项：首页/工作看板/查询助手/模型配置/模型数据。
	//
	// 初始默认项必须直接生效：写入后把 configured 置为 TRUE。否则 GetUserModules 会
	// 走"configured=FALSE → 显示全部启用模块"的旧逻辑，导致未绑定模块组的新用户
	// （含方舟首次登录用户）看到全部模块，必须由管理员在页面上手动保存一次才收敛。
	//
	// 一旦管理员保存过配置（configured=TRUE），这里不再改动，避免覆盖管理员的显式选择。
	// 仅在成功写入至少一个默认项时才置 TRUE，避免 module_definitions 异常为空时
	// 把普通用户的可见范围收敛成空集合。
	var defaultConfigured bool
	DB.QueryRow(`SELECT configured FROM module_default_access_meta WHERE id=1`).Scan(&defaultConfigured)
	if !defaultConfigured {
		for _, key := range arkCoreModuleKeys {
			DB.Exec(`INSERT INTO module_default_access (module_key)
				SELECT $1 FROM module_definitions WHERE key = $1
				ON CONFLICT (module_key) DO NOTHING`, key)
		}
		var defaultCount int
		DB.QueryRow(`SELECT COUNT(*) FROM module_default_access`).Scan(&defaultCount)
		if defaultCount > 0 {
			DB.Exec(`UPDATE module_default_access_meta SET configured=TRUE, updated_at=$1 WHERE id=1`,
				time.Now().UTC().Format(time.RFC3339))
		}
	}

	// 确保"管理员默认访问项"配置元数据行存在。
	// 与"新用户默认访问项"不同：管理员可见范围始终以 module_admin_access 表为准，
	// 启动播种的默认勾选项直接生效，无需管理员手动保存；保存仅用于修改该集合。
	DB.Exec(`INSERT INTO module_admin_access_meta (id, configured) VALUES (1, FALSE) ON CONFLICT (id) DO NOTHING`)

	// 预置"管理员默认访问项"的初始勾选项（含强制项 module-management），直接生效。
	// 管理员尚未在页面上保存过配置时，每次启动重置并同步为代码默认勾选项；
	// 一旦管理员保存过配置，这里不再改动，避免覆盖管理员的显式选择。
	var adminConfigured bool
	DB.QueryRow(`SELECT configured FROM module_admin_access_meta WHERE id=1`).Scan(&adminConfigured)
	if !adminConfigured {
		DB.Exec(`DELETE FROM module_admin_access`)
		for _, key := range adminCoreModuleKeys {
			DB.Exec(`INSERT INTO module_admin_access (module_key)
				SELECT $1 FROM module_definitions WHERE key = $1
				ON CONFLICT (module_key) DO NOTHING`, key)
		}
	}
	return nil
}

// ─── Auth helpers (for getUserModules) ────────────────────────────────────────

func navGetUserID(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	token := ""
	if strings.HasPrefix(auth, "Bearer ") {
		token = strings.TrimPrefix(auth, "Bearer ")
	}
	if token == "" {
		token = r.Header.Get("x-auth-token")
	}
	if token == "" {
		return ""
	}
	var userID string
	DB.QueryRow(`SELECT user_id FROM auth_sessions WHERE token=$1 AND expires_at > NOW()`, token).Scan(&userID)
	return userID
}

// ─── Nav Category Handlers ────────────────────────────────────────────────────

// GET /api/nav-categories
func ListNavCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`
		SELECT id, name, COALESCE(icon, 'bi bi-folder'), sort_order
		FROM nav_categories ORDER BY sort_order, name`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var categories []NavCategoryWithItems
	for rows.Next() {
		var c NavCategoryWithItems
		if err := rows.Scan(&c.ID, &c.Name, &c.Icon, &c.SortOrder); err != nil {
			continue
		}
		itemRows, err := DB.Query(`
			SELECT id, category_id, module_key, sort_order
			FROM nav_category_items WHERE category_id=$1 ORDER BY sort_order`, c.ID)
		if err == nil {
			for itemRows.Next() {
				var item NavCategoryItemDef
				itemRows.Scan(&item.ID, &item.CategoryID, &item.ModuleKey, &item.SortOrder)
				c.Items = append(c.Items, item)
			}
			itemRows.Close()
		}
		if c.Items == nil {
			c.Items = []NavCategoryItemDef{}
		}
		categories = append(categories, c)
	}
	if categories == nil {
		categories = []NavCategoryWithItems{}
	}
	JsonOK(w, map[string]any{"items": categories})
}

// POST /api/nav-categories
func CreateNavCategory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name       string   `json:"name"`
		Icon       string   `json:"icon"`
		SortOrder  int      `json:"sort_order"`
		ModuleKeys []string `json:"module_keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		JsonError(w, "分类名称不能为空", 400)
		return
	}
	if body.Icon == "" {
		body.Icon = "bi bi-folder"
	}
	if body.ModuleKeys == nil {
		body.ModuleKeys = []string{}
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.Exec(`INSERT INTO nav_categories (id, name, icon, sort_order, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6)`,
		id, body.Name, body.Icon, body.SortOrder, now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	for i, mk := range body.ModuleKeys {
		itemID := uuid.New().String()
		DB.Exec(`INSERT INTO nav_category_items (id, category_id, module_key, sort_order) VALUES ($1,$2,$3,$4)`,
			itemID, id, mk, i)
	}

	JsonOK(w, map[string]any{"id": id, "message": "创建成功"})
}

// PUT /api/nav-categories/{id}
func UpdateNavCategory(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var body struct {
		Name       *string  `json:"name"`
		Icon       *string  `json:"icon"`
		SortOrder  *int     `json:"sort_order"`
		ModuleKeys []string `json:"module_keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if body.Name != nil {
		DB.Exec(`UPDATE nav_categories SET name=$1, updated_at=$2 WHERE id=$3`, *body.Name, now, id)
	}
	if body.Icon != nil {
		DB.Exec(`UPDATE nav_categories SET icon=$1, updated_at=$2 WHERE id=$3`, *body.Icon, now, id)
	}
	if body.SortOrder != nil {
		DB.Exec(`UPDATE nav_categories SET sort_order=$1, updated_at=$2 WHERE id=$3`, *body.SortOrder, now, id)
	}
	if body.ModuleKeys != nil {
		DB.Exec(`DELETE FROM nav_category_items WHERE category_id=$1`, id)
		for i, mk := range body.ModuleKeys {
			itemID := uuid.New().String()
			DB.Exec(`INSERT INTO nav_category_items (id, category_id, module_key, sort_order) VALUES ($1,$2,$3,$4)`,
				itemID, id, mk, i)
		}
	}

	JsonOK(w, map[string]string{"message": "更新成功"})
}

// DELETE /api/nav-categories/{id}
func DeleteNavCategory(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := DB.Exec(`DELETE FROM nav_categories WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]string{"message": "已删除"})
}

// ─── Module Definition Handlers ───────────────────────────────────────────────

// GET /api/module-management/modules
func ListAllModules(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`SELECT key, name, icon, path, category, enabled, sort_order FROM module_definitions ORDER BY sort_order`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []ModuleDefinition
	for rows.Next() {
		var m ModuleDefinition
		if err := rows.Scan(&m.Key, &m.Name, &m.Icon, &m.Path, &m.Category, &m.Enabled, &m.SortOrder); err != nil {
			continue
		}
		items = append(items, m)
	}
	if items == nil {
		items = []ModuleDefinition{}
	}
	JsonOK(w, map[string]any{"items": items})
}

// PUT /api/module-management/modules/{key}
func UpdateModuleDef(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["key"]

	var body struct {
		Enabled *bool   `json:"enabled"`
		Name    *string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	if body.Enabled != nil {
		DB.Exec(`UPDATE module_definitions SET enabled=$1 WHERE key=$2`, *body.Enabled, key)
	}
	if body.Name != nil {
		DB.Exec(`UPDATE module_definitions SET name=$1 WHERE key=$2`, *body.Name, key)
	}

	JsonOK(w, map[string]string{"message": "更新成功"})
}

// GET /api/module-management/user-modules
func GetUserModules(w http.ResponseWriter, r *http.Request) {
	userID := navGetUserID(r)
	if userID == "" {
		JsonError(w, "未登录或登录已过期", 401)
		return
	}

	var directCount, viaGroupCount int
	DB.QueryRow(`SELECT COUNT(*) FROM module_group_users WHERE user_id = $1`, userID).Scan(&directCount)
	DB.QueryRow(`
		SELECT COUNT(*) FROM module_group_user_groups mgug
		LEFT JOIN user_group_members ugm ON ugm.group_id = mgug.user_group_id
		WHERE ugm.user_id = $1`, userID).Scan(&viaGroupCount)

	var rows *sql.Rows
	var err error

	// system 为内部技术账号，始终可见全部启用模块；
	// 管理员（首个 admin 用户或之后开通的管理员）默认按"管理员默认访问项"收敛，见下方分支。
	var username string
	DB.QueryRow(`SELECT username FROM users WHERE id = $1`, userID).Scan(&username)
	isSystemUser := userID == "system"
	isAdmin := isSystemUser || username == "admin" || IsAdmin(userID)

	// 是否已配置"新用户默认访问项"。未配置时保持旧行为：未绑定模块组的普通用户可见全部启用模块。
	var defaultConfigured bool
	DB.QueryRow(`SELECT configured FROM module_default_access_meta WHERE id = 1`).Scan(&defaultConfigured)

	bound := directCount+viaGroupCount > 0
	switch {
	case isSystemUser:
		rows, err = DB.Query(`
			SELECT key, name, icon, path, category, sort_order
			FROM module_definitions WHERE enabled = true ORDER BY sort_order`)
	case bound:
		// 已在"模块组管理"中绑定模块组的用户（含管理员）：只显示其所在模块组的模块，
		// 不受"新用户/管理员默认访问项"影响。
		rows, err = DB.Query(`
			SELECT DISTINCT md.key, md.name, md.icon, md.path, md.category, md.sort_order
			FROM module_definitions md
			JOIN module_group_modules mgm ON mgm.module_key = md.key
			LEFT JOIN module_group_users mgu ON mgu.group_id = mgm.group_id AND mgu.user_id = $1
			LEFT JOIN module_group_user_groups mgug ON mgug.module_group_id = mgm.group_id
			LEFT JOIN user_group_members ugm ON ugm.group_id = mgug.user_group_id AND ugm.user_id = $1
			WHERE md.enabled = true AND (mgu.user_id IS NOT NULL OR ugm.user_id IS NOT NULL)
			ORDER BY md.sort_order`, userID)
	case isAdmin:
		// 未绑定任何模块组的管理员：统一按"管理员默认访问项"配置显示（启动播种的默认勾选项直接生效）。
		// adminForcedModuleKeys 兜底强制可见，避免管理员收敛可见范围后无法回到"模块管理"页再调整配置。
		rows, err = DB.Query(`
			SELECT key, name, icon, path, category, sort_order
			FROM module_definitions
			WHERE enabled = true
			  AND (key IN (SELECT module_key FROM module_admin_access) OR key = ANY($1))
			ORDER BY sort_order`, pq.Array(adminForcedModuleKeys))
	case defaultConfigured:
		// 未绑定任何模块组的普通用户（新用户）：统一按"新用户默认访问项"配置显示。
		//
		// 方舟(ARK)登录用户首次登录成功后会获得"方舟默认用户"角色（首页/工作看板/查询助手/
		// 模型配置/模型数据 的查看权限），这些核心模块对该用户始终可见，
		// 不受"新用户默认访问项"配置影响。
		arkRoleID := ""
		DB.QueryRow(`SELECT id FROM roles WHERE name=$1`, arkDefaultUserRoleName).Scan(&arkRoleID)
		rows, err = DB.Query(`
			SELECT key, name, icon, path, category, sort_order
			FROM module_definitions
			WHERE enabled = true
			  AND (
			        key IN (SELECT module_key FROM module_default_access)
			     OR (key = ANY($2) AND EXISTS (
			            SELECT 1 FROM user_roles ur
			            WHERE ur.user_id = $1 AND ur.role_id = $3))
			  )
			ORDER BY sort_order`, userID, pq.Array(arkCoreModuleKeys), arkRoleID)
	default:
		// 尚未配置默认访问项：保持旧行为，未绑定用户可见全部启用模块。
		rows, err = DB.Query(`
			SELECT key, name, icon, path, category, sort_order
			FROM module_definitions WHERE enabled = true ORDER BY sort_order`)
	}
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []ModuleDefinition
	for rows.Next() {
		var m ModuleDefinition
		if err := rows.Scan(&m.Key, &m.Name, &m.Icon, &m.Path, &m.Category, &m.SortOrder); err != nil {
			continue
		}
		items = append(items, m)
	}
	if items == nil {
		items = []ModuleDefinition{}
	}
	JsonOK(w, map[string]any{"items": items})
}

// GET /api/module-management/all-users
func ListAllModuleUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`SELECT id, username FROM users ORDER BY username`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var users []ModuleUserInfo
	for rows.Next() {
		var u ModuleUserInfo
		rows.Scan(&u.ID, &u.Username)
		users = append(users, u)
	}
	if users == nil {
		users = []ModuleUserInfo{}
	}
	JsonOK(w, map[string]any{"items": users})
}

// ─── Module Group Handlers ────────────────────────────────────────────────────

// GET /api/module-management/groups
func ListModuleGroups(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`SELECT id, name, COALESCE(description,''), to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'), to_char(updated_at, 'YYYY-MM-DD HH24:MI:SS') FROM module_groups ORDER BY name`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var groups []ModuleGroupWithModules
	for rows.Next() {
		var g ModuleGroupWithModules
		if err := rows.Scan(&g.ID, &g.Name, &g.Description, &g.CreatedAt, &g.UpdatedAt); err != nil {
			continue
		}
		modRows, err := DB.Query(`SELECT module_key FROM module_group_modules WHERE group_id=$1 ORDER BY module_key`, g.ID)
		if err == nil {
			for modRows.Next() {
				var mk string
				modRows.Scan(&mk)
				g.Modules = append(g.Modules, mk)
			}
			modRows.Close()
		}
		if g.Modules == nil {
			g.Modules = []string{}
		}
		DB.QueryRow(`SELECT COUNT(*) FROM module_group_users WHERE group_id=$1`, g.ID).Scan(&g.UserCount)
		DB.QueryRow(`SELECT COUNT(*) FROM module_group_user_groups WHERE module_group_id=$1`, g.ID).Scan(&g.UserGroupCount)
		groups = append(groups, g)
	}
	if groups == nil {
		groups = []ModuleGroupWithModules{}
	}
	JsonOK(w, map[string]any{"items": groups})
}

// POST /api/module-management/groups
func CreateModuleGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		ModuleKeys  []string `json:"module_keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		JsonError(w, "分组名称不能为空", 400)
		return
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.Exec(`INSERT INTO module_groups (id, name, description, created_at, updated_at) VALUES ($1,$2,$3,$4,$5)`,
		id, body.Name, body.Description, now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	for _, mk := range body.ModuleKeys {
		DB.Exec(`INSERT INTO module_group_modules (group_id, module_key) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, mk)
	}

	JsonOK(w, map[string]any{"id": id, "message": "创建成功"})
}

// PUT /api/module-management/groups/{id}
func UpdateModuleGroup(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var body struct {
		Name        *string  `json:"name"`
		Description *string  `json:"description"`
		ModuleKeys  []string `json:"module_keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if body.Name != nil {
		DB.Exec(`UPDATE module_groups SET name=$1, updated_at=$2 WHERE id=$3`, *body.Name, now, id)
	}
	if body.Description != nil {
		DB.Exec(`UPDATE module_groups SET description=$1, updated_at=$2 WHERE id=$3`, *body.Description, now, id)
	}
	if body.ModuleKeys != nil {
		DB.Exec(`DELETE FROM module_group_modules WHERE group_id=$1`, id)
		for _, mk := range body.ModuleKeys {
			DB.Exec(`INSERT INTO module_group_modules (group_id, module_key) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, mk)
		}
	}

	JsonOK(w, map[string]string{"message": "更新成功"})
}

// DELETE /api/module-management/groups/{id}
func DeleteModuleGroup(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := DB.Exec(`DELETE FROM module_groups WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]string{"message": "已删除"})
}

// GET /api/module-management/groups/{id}/users
func ListModuleGroupUsers(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	rows, err := DB.Query(`
		SELECT u.id, u.username FROM module_group_users mgu
		JOIN users u ON u.id = mgu.user_id
		WHERE mgu.group_id=$1 ORDER BY u.username`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var users []ModuleUserInfo
	for rows.Next() {
		var u ModuleUserInfo
		rows.Scan(&u.ID, &u.Username)
		users = append(users, u)
	}
	if users == nil {
		users = []ModuleUserInfo{}
	}
	JsonOK(w, map[string]any{"items": users})
}

// POST /api/module-management/groups/{id}/users
func AddModuleGroupUsers(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		UserIDs []string `json:"user_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	for _, uid := range body.UserIDs {
		DB.Exec(`INSERT INTO module_group_users (group_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, uid)
	}
	JsonOK(w, map[string]string{"message": "添加成功"})
}

// DELETE /api/module-management/groups/{id}/users/{userId}
func RemoveModuleGroupUser(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	userId := mux.Vars(r)["userId"]
	DB.Exec(`DELETE FROM module_group_users WHERE group_id=$1 AND user_id=$2`, id, userId)
	JsonOK(w, map[string]string{"message": "已移除"})
}

// ─── Module Group ↔ User Group Binding ────────────────────────────────────────

// GET /api/module-management/groups/{id}/user-groups
func ListModuleGroupUserGroups(w http.ResponseWriter, r *http.Request) {
	groupId := mux.Vars(r)["id"]
	rows, err := DB.Query(`
		SELECT ug.id, ug.name, COALESCE(ug.description,''), to_char(ug.created_at, 'YYYY-MM-DD HH24:MI:SS'),
			(SELECT COUNT(*) FROM user_group_members ugm WHERE ugm.group_id = ug.id) as member_count
		FROM user_groups ug
		JOIN module_group_user_groups mgug ON mgug.user_group_id = ug.id
		WHERE mgug.module_group_id = $1
		ORDER BY ug.name`, groupId)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []UserGroup
	for rows.Next() {
		var g UserGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Description, &g.CreatedAt, &g.MemberCount); err != nil {
			continue
		}
		items = append(items, g)
	}
	if items == nil {
		items = []UserGroup{}
	}
	JsonOK(w, map[string]any{"items": items})
}

// POST /api/module-management/groups/{id}/user-groups
func AddModuleGroupUserGroups(w http.ResponseWriter, r *http.Request) {
	groupId := mux.Vars(r)["id"]
	var body struct {
		UserGroupIDs []string `json:"user_group_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	for _, ugid := range body.UserGroupIDs {
		DB.Exec(`INSERT INTO module_group_user_groups (module_group_id, user_group_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
			groupId, ugid)
	}
	JsonOK(w, map[string]string{"message": "绑定成功"})
}

// DELETE /api/module-management/groups/{id}/user-groups/{userGroupId}
func RemoveModuleGroupUserGroup(w http.ResponseWriter, r *http.Request) {
	groupId := mux.Vars(r)["id"]
	userGroupId := mux.Vars(r)["userGroupId"]
	DB.Exec(`DELETE FROM module_group_user_groups WHERE module_group_id=$1 AND user_group_id=$2`,
		groupId, userGroupId)
	JsonOK(w, map[string]string{"message": "已移除"})
}

// ─── New User Default Access ──────────────────────────────────────────────────

// GET /api/module-management/default-access
// 返回"新用户默认访问项"配置的模块 key 列表，以及是否已被管理员配置过。
func GetDefaultAccess(w http.ResponseWriter, r *http.Request) {
	var configured bool
	DB.QueryRow(`SELECT configured FROM module_default_access_meta WHERE id = 1`).Scan(&configured)

	rows, err := DB.Query(`SELECT module_key FROM module_default_access ORDER BY module_key`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			continue
		}
		keys = append(keys, k)
	}
	if keys == nil {
		keys = []string{}
	}
	JsonOK(w, map[string]any{"items": keys, "configured": configured})
}

// PUT /api/module-management/default-access
// 全量覆盖"新用户默认访问项"，并将 configured 置为 TRUE（使未绑定模块组的用户可见范围收敛为该集合）。
func UpdateDefaultAccess(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ModuleKeys []string `json:"module_keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.ModuleKeys == nil {
		body.ModuleKeys = []string{}
	}

	tx, err := DB.Begin()
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM module_default_access`); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	for _, mk := range body.ModuleKeys {
		if _, err := tx.Exec(`INSERT INTO module_default_access (module_key) VALUES ($1) ON CONFLICT DO NOTHING`, mk); err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.Exec(`
		INSERT INTO module_default_access_meta (id, configured, updated_at) VALUES (1, TRUE, $1)
		ON CONFLICT (id) DO UPDATE SET configured = TRUE, updated_at = EXCLUDED.updated_at`, now); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"message": "保存成功", "items": body.ModuleKeys})
}

// ─── Admin Default Access ─────────────────────────────────────────────────────

// GET /api/module-management/admin-default-access
// 返回"管理员默认访问项"配置的模块 key 列表，以及是否已被管理员配置过。
func GetAdminDefaultAccess(w http.ResponseWriter, r *http.Request) {
	var configured bool
	DB.QueryRow(`SELECT configured FROM module_admin_access_meta WHERE id = 1`).Scan(&configured)

	rows, err := DB.Query(`SELECT module_key FROM module_admin_access ORDER BY module_key`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			continue
		}
		keys = append(keys, k)
	}
	if keys == nil {
		keys = []string{}
	}
	JsonOK(w, map[string]any{"items": keys, "configured": configured})
}

// PUT /api/module-management/admin-default-access
// 全量覆盖"管理员默认访问项"，并将 configured 置为 TRUE（使未绑定模块组的管理员可见范围收敛为该集合）。
// adminForcedModuleKeys（模块管理）强制写入，避免管理员收敛可见范围后无法回到本页再调整配置。
func UpdateAdminDefaultAccess(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ModuleKeys []string `json:"module_keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	// 强制项在前 + 请求项在后，去重并保持顺序
	var keys []string
	seen := map[string]bool{}
	for _, mk := range append(append([]string{}, adminForcedModuleKeys...), body.ModuleKeys...) {
		if mk == "" || seen[mk] {
			continue
		}
		seen[mk] = true
		keys = append(keys, mk)
	}

	tx, err := DB.Begin()
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM module_admin_access`); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	for _, mk := range keys {
		if _, err := tx.Exec(`INSERT INTO module_admin_access (module_key) VALUES ($1) ON CONFLICT DO NOTHING`, mk); err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.Exec(`
		INSERT INTO module_admin_access_meta (id, configured, updated_at) VALUES (1, TRUE, $1)
		ON CONFLICT (id) DO UPDATE SET configured = TRUE, updated_at = EXCLUDED.updated_at`, now); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"message": "保存成功", "items": keys})
}

// ─── Route Registration ───────────────────────────────────────────────────────

func RegisterNavModuleRoutes(r *mux.Router) {
	// Nav categories
	r.HandleFunc("/nav-categories", WithPermission(ListNavCategories, "nav-management:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/nav-categories", WithPermission(CreateNavCategory, "nav-management:create")).Methods("POST", "OPTIONS")
	r.HandleFunc("/nav-categories/{id}", WithPermission(UpdateNavCategory, "nav-management:update")).Methods("PUT", "OPTIONS")
	r.HandleFunc("/nav-categories/{id}", WithPermission(DeleteNavCategory, "nav-management:delete")).Methods("DELETE", "OPTIONS")

	// Module definitions
	r.HandleFunc("/module-management/modules", WithPermission(ListAllModules, "module-management:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/module-management/modules/{key}", WithPermission(UpdateModuleDef, "module-management:toggle")).Methods("PUT", "OPTIONS")

	// User modules (requires auth)
	r.HandleFunc("/module-management/user-modules", WithPermission(GetUserModules, "module-management:read")).Methods("GET", "OPTIONS")

	// New user default access items
	r.HandleFunc("/module-management/default-access", WithPermission(GetDefaultAccess, "module-management:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/module-management/default-access", WithPermission(UpdateDefaultAccess, "module-management:default-access")).Methods("PUT", "OPTIONS")

	// Admin default access items
	r.HandleFunc("/module-management/admin-default-access", WithPermission(GetAdminDefaultAccess, "module-management:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/module-management/admin-default-access", WithPermission(UpdateAdminDefaultAccess, "module-management:admin-default-access")).Methods("PUT", "OPTIONS")

	// All users
	r.HandleFunc("/module-management/all-users", WithPermission(ListAllModuleUsers, "module-management:read")).Methods("GET", "OPTIONS")

	// Module groups
	r.HandleFunc("/module-management/groups", WithPermission(ListModuleGroups, "module-management:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/module-management/groups", WithPermission(CreateModuleGroup, "module-management:create-group")).Methods("POST", "OPTIONS")
	r.HandleFunc("/module-management/groups/{id}", WithPermission(UpdateModuleGroup, "module-management:edit-group")).Methods("PUT", "OPTIONS")
	r.HandleFunc("/module-management/groups/{id}", WithPermission(DeleteModuleGroup, "module-management:delete-group")).Methods("DELETE", "OPTIONS")

	// Module group users
	r.HandleFunc("/module-management/groups/{id}/users", WithPermission(ListModuleGroupUsers, "module-management:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/module-management/groups/{id}/users", WithPermission(AddModuleGroupUsers, "module-management:manage-users")).Methods("POST", "OPTIONS")
	r.HandleFunc("/module-management/groups/{id}/users/{userId}", WithPermission(RemoveModuleGroupUser, "module-management:manage-users")).Methods("DELETE", "OPTIONS")

	// Module group ↔ user group binding
	r.HandleFunc("/module-management/groups/{id}/user-groups", WithPermission(ListModuleGroupUserGroups, "module-management:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/module-management/groups/{id}/user-groups", WithPermission(AddModuleGroupUserGroups, "module-management:manage-user-groups")).Methods("POST", "OPTIONS")
	r.HandleFunc("/module-management/groups/{id}/user-groups/{userGroupId}", WithPermission(RemoveModuleGroupUserGroup, "module-management:manage-user-groups")).Methods("DELETE", "OPTIONS")

	// User groups (reuse handlers from handlers_permissions.go)
	r.HandleFunc("/module-management/user-groups", WithPermission(ListUserGroups, "module-management:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/module-management/user-groups", WithPermission(CreateUserGroup, "module-management:manage-user-groups")).Methods("POST", "OPTIONS")
	r.HandleFunc("/module-management/user-groups/{id}", WithPermission(UpdateUserGroup, "module-management:manage-user-groups")).Methods("PUT", "OPTIONS")
	r.HandleFunc("/module-management/user-groups/{id}", WithPermission(DeleteUserGroup, "module-management:manage-user-groups")).Methods("DELETE", "OPTIONS")

	// User group members (reuse handlers from handlers_permissions.go)
	r.HandleFunc("/module-management/user-groups/{id}/members", WithPermission(GetGroupMembers, "module-management:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/module-management/user-groups/{id}/members", WithPermission(AddGroupMembers, "module-management:manage-user-groups")).Methods("POST", "OPTIONS")
	r.HandleFunc("/module-management/user-groups/{id}/members/{userId}", WithPermission(RemoveGroupMember, "module-management:manage-user-groups")).Methods("DELETE", "OPTIONS")
}
