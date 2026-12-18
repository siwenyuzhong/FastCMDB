package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"
)

type Permission struct {
	ID           string `json:"id"`
	Code         string `json:"code"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	ResourceType string `json:"resource_type"`
	Action       string `json:"action"`
	CreatedAt    string `json:"created_at"`
	GroupName    string `json:"group_name"` // 权限分组的中文功能名（源自导航栏模块名）
	// Sources 仅用于"用户有效权限"接口：标注该权限点的来源（role/group/direct），其它接口不返回
	Sources []string `json:"sources,omitempty"`
}

// resourceTypeGroupNames maps a permission resource_type to the Chinese
// module/function name shown as the group title in the permission list.
// Keep in sync with the nav module definitions.
var resourceTypeGroupNames = map[string]string{
	"ai-graph":            "模型圈子",
	"alert-management":    "告警管理",
	"asset-discovery":     "资产发现",
	"idc":                 "机房管理",
	"inspection-center":   "巡检中心",
	"surveillance":        "监控管理",
	"host-monitor":        "主机监控",
	"probe-policy":        "策略管理",
	"web-probe":           "网页拨测",
	"metric-rules":        "指标管理",
	"internal-message":    "站内信",
	"approval":            "入库审批",
	"notification":        "审批通知",
	"data-validity":       "数据有效性",
	"api-docs":            "API文档",
	"notification-config": "通知配置",
	"product-docs":        "文档管理",
	"module-management":   "功能模块管理",
	"nav-management":      "导航栏管理",
	"system-config":       "配置管理",
	"command-blacklist":   "命令黑名单",
	"home":                "首页",
	"dashboard":           "工作看板",
	"host":                "主机管理",
	"model":               "模型配置",
	"model-instance":      "模型数据",
	"instance-changes":    "变更审计",
	"script":              "工具库",
	"script-debug":        "脚本调试",
	"password":            "密码管理",
	"task":                "任务管理",
	"orchestration":       "工具编排",
	"linxi-chat":          "CMDB助手",
	"assistant-chat":      "AI智能助手",
	"scheduler":           "任务调度",
	"command-suggest":     "命令建议",
	"platform-feature":    "功能配置",
	"platform":            "平台管理",
	"ops-workorder":       "运维工单",
	"permission":          "权限管理",
	"user":                "用户管理",
	"ssh-history":         "SSH执行历史",
	"inspection":          "AI巡检",
	"agent":               "Agent管理",
}

// GroupNameFor returns the Chinese group name for a resource_type,
// falling back to the raw resource_type when unknown.
func GroupNameFor(resourceType string) string {
	if name, ok := resourceTypeGroupNames[resourceType]; ok {
		return name
	}
	return resourceType
}

type Role struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	IsSystem    bool   `json:"is_system"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type UserGroup struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
	MemberCount int    `json:"member_count,omitempty"`
}

type UserGroupMember struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
}

type ResourcePermission struct {
	ID             string `json:"id"`
	ResourceType   string `json:"resource_type"`
	ResourceID     string `json:"resource_id"`
	UserID         string `json:"user_id"`
	GroupID        string `json:"group_id"`
	RoleID         string `json:"role_id"`
	PermissionCode string `json:"permission_code"`
	Effect         string `json:"effect"`
	CreatedAt      string `json:"created_at"`
	ModelName      string `json:"model_name,omitempty"`
	InstanceTitle  string `json:"instance_title,omitempty"`
}

// ---- Permissions ----

// @Summary      获取权限列表
// @Description  获取所有权限
// @Tags         权限
// @Produce      json
// @Success      200  {array}  Permission
// @Router       /permissions [get]
func ListPermissions(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.QueryContext(r.Context(), `SELECT id, code, name, description, resource_type, action, created_at FROM permissions ORDER BY resource_type, code`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var list []Permission
	for rows.Next() {
		var p Permission
		if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.Description, &p.ResourceType, &p.Action, &p.CreatedAt); err != nil {
			continue
		}
		p.GroupName = GroupNameFor(p.ResourceType)
		list = append(list, p)
	}
	if list == nil {
		list = []Permission{}
	}
	JsonOK(w, list)
}

// @Summary      创建权限
// @Description  创建新的权限
// @Tags         权限
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Permission data"
// @Success      201   {object}  Permission
// @Router       /permissions [post]
func CreatePermission(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code         string `json:"code"`
		Name         string `json:"name"`
		Description  string `json:"description"`
		ResourceType string `json:"resource_type"`
		Action       string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Code == "" {
		JsonError(w, "code 必填", 400)
		return
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO permissions (id, code, name, description, resource_type, action, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		id, body.Code, body.Name, body.Description, body.ResourceType, body.Action, now)
	if err != nil {
		if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") {
			JsonError(w, "权限 code 已存在", 409)
			return
		}
		JsonError(w, err.Error(), 500)
		return
	}
	w.WriteHeader(201)
	json.NewEncoder(w).Encode(Permission{
		ID: id, Code: body.Code, Name: body.Name,
		Description: body.Description, ResourceType: body.ResourceType,
		Action: body.Action, CreatedAt: now,
	})
}

// @Summary      删除权限
// @Description  根据ID删除权限
// @Tags         权限
// @Produce      json
// @Param        id   path  string  true  "Permission ID"
// @Success      200  {object}  map[string]string
// @Router       /permissions/{id} [delete]
func DeletePermission(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	result, err := DB.ExecContext(r.Context(), `DELETE FROM permissions WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "权限不存在", 404)
		return
	}
	JsonOK(w, map[string]string{"message": "删除成功"})
}

// ---- Roles ----

// @Summary      获取角色列表
// @Description  获取所有角色
// @Tags         角色
// @Produce      json
// @Success      200  {array}  Role
// @Router       /roles [get]
func ListRoles(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.QueryContext(r.Context(), `SELECT id, name, description, is_system, created_at, updated_at FROM roles ORDER BY created_at`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var list []Role
	for rows.Next() {
		var role Role
		if err := rows.Scan(&role.ID, &role.Name, &role.Description, &role.IsSystem, &role.CreatedAt, &role.UpdatedAt); err != nil {
			continue
		}
		list = append(list, role)
	}
	if list == nil {
		list = []Role{}
	}
	JsonOK(w, list)
}

// @Summary      创建角色
// @Description  创建新的角色
// @Tags         角色
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Role data"
// @Success      201   {object}  Role
// @Router       /roles [post]
func CreateRole(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		JsonError(w, "name 必填", 400)
		return
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO roles (id, name, description, created_at, updated_at) VALUES ($1,$2,$3,$4,$5)`,
		id, body.Name, body.Description, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") {
			JsonError(w, "角色名称已存在", 409)
			return
		}
		JsonError(w, err.Error(), 500)
		return
	}
	w.WriteHeader(201)
	json.NewEncoder(w).Encode(Role{
		ID: id, Name: body.Name, Description: body.Description,
		IsSystem: false, CreatedAt: now, UpdatedAt: now,
	})
}

// @Summary      更新角色
// @Description  更新角色信息
// @Tags         角色
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Role ID"
// @Param        body  body  object  true  "Updated role data"
// @Success      200   {object}  Role
// @Router       /roles/{id} [put]
func UpdateRole(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	var cur struct {
		Name, Description string
		IsSystem          bool
	}
	err := DB.QueryRowContext(r.Context(), `SELECT name, description, is_system FROM roles WHERE id=$1`, id).
		Scan(&cur.Name, &cur.Description, &cur.IsSystem)
	if err != nil {
		JsonError(w, "角色不存在", 404)
		return
	}
	if body.Name != "" {
		cur.Name = body.Name
	}
	if body.Description != "" {
		cur.Description = body.Description
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = DB.ExecContext(r.Context(),
		`UPDATE roles SET name=$1, description=$2, updated_at=$3 WHERE id=$4`,
		cur.Name, cur.Description, now, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, Role{
		ID: id, Name: cur.Name, Description: cur.Description,
		IsSystem: cur.IsSystem, UpdatedAt: now,
	})
}

// @Summary      删除角色
// @Description  删除角色（系统角色不可删除）
// @Tags         角色
// @Produce      json
// @Param        id   path  string  true  "Role ID"
// @Success      200  {object}  map[string]string
// @Router       /roles/{id} [delete]
func DeleteRole(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var isSystem bool
	err := DB.QueryRowContext(r.Context(), `SELECT is_system FROM roles WHERE id=$1`, id).Scan(&isSystem)
	if err != nil {
		JsonError(w, "角色不存在", 404)
		return
	}
	if isSystem {
		JsonError(w, "系统角色不能删除", 400)
		return
	}
	_, err = DB.ExecContext(r.Context(), `DELETE FROM roles WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]string{"message": "删除成功"})
}

// @Summary      获取角色权限
// @Description  获取分配给角色的权限
// @Tags         角色
// @Produce      json
// @Param        id   path  string  true  "Role ID"
// @Success      200  {array}  Permission
// @Router       /roles/{id}/permissions [get]
func GetRolePermissions(w http.ResponseWriter, r *http.Request) {
	roleID := mux.Vars(r)["id"]
	rows, err := DB.QueryContext(r.Context(), `
		SELECT p.id, p.code, p.name, p.description, p.resource_type, p.action, p.created_at
		FROM permissions p
		JOIN role_permissions rp ON rp.permission_id = p.id
		WHERE rp.role_id = $1
		ORDER BY p.resource_type, p.code
	`, roleID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var list []Permission
	for rows.Next() {
		var p Permission
		if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.Description, &p.ResourceType, &p.Action, &p.CreatedAt); err != nil {
			continue
		}
		p.GroupName = GroupNameFor(p.ResourceType)
		list = append(list, p)
	}
	if list == nil {
		list = []Permission{}
	}
	JsonOK(w, list)
}

// @Summary      为角色分配权限
// @Description  为角色分配权限（全量替换）
// @Tags         角色
// @Accept       json
// @Produce      json
// @Param        id    path  string    true  "Role ID"
// @Param        body  body  object    true  "Permission IDs"
// @Success      200   {object}  map[string]any
// @Router       /roles/{id}/permissions [post]
func AssignRolePermissions(w http.ResponseWriter, r *http.Request) {
	roleID := mux.Vars(r)["id"]
	var body struct {
		PermissionIDs []string `json:"permission_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	tx, err := DB.BeginTx(r.Context(), nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(r.Context(), `DELETE FROM role_permissions WHERE role_id=$1`, roleID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	for _, pid := range body.PermissionIDs {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO role_permissions (role_id, permission_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, roleID, pid)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"assigned": len(body.PermissionIDs)})
}

// ---- Users ----

// @Summary      获取用户列表
// @Description  获取所有用户（管理员）
// @Tags         用户
// @Produce      json
// @Success      200  {array}  map[string]any
// @Router       /users [get]
func ListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.QueryContext(r.Context(), `SELECT id, username, COALESCE(is_disabled, FALSE), created_at FROM users ORDER BY created_at`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var list []map[string]any
	for rows.Next() {
		var id, username, createdAt string
		var isDisabled bool
		if err := rows.Scan(&id, &username, &isDisabled, &createdAt); err != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": id, "username": username, "is_disabled": isDisabled, "created_at": createdAt,
		})
	}
	if list == nil {
		list = []map[string]any{}
	}
	JsonOK(w, list)
}

// @Summary      创建用户
// @Description  创建新的用户账号
// @Tags         用户管理
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "用户信息"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Router       /users [post]
func CreateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求体", 400)
		return
	}
	if body.Username == "" || body.Password == "" {
		JsonError(w, "用户名和密码不能为空", 400)
		return
	}
	if len(body.Password) < 6 {
		JsonError(w, "密码长度不能少于6位", 400)
		return
	}
	id := uuid.New().String()
	hashed := hashPassword(body.Password)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO users (id, username, password) VALUES ($1, $2, $3)`,
		id, body.Username, hashed)
	if err != nil {
		if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") {
			JsonError(w, "用户名已存在", 409)
			return
		}
		JsonError(w, err.Error(), 500)
		return
	}
	AssignDefaultUserRole(id)
	JsonOK(w, map[string]any{
		"id":       id,
		"username": body.Username,
	})
}

// @Summary      删除用户
// @Description  根据ID删除用户
// @Tags         用户管理
// @Produce      json
// @Param        id   path  string  true  "用户ID"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Router       /users/{id} [delete]
func DeleteUser(w http.ResponseWriter, r *http.Request) {
	userID := mux.Vars(r)["id"]
	// 内置账号（system 内部技术账号、admin 初始超管）不参与删除。
	// 旧写法是 id=="admin"，而 admin 的 id 是播种出来的 uuid，条件从不成立，内置超管其实一直可被删掉。
	if IsBuiltinAccount(r.Context(), userID) {
		JsonError(w, "内置账号（system / admin）不能删除", 400)
		return
	}
	// 查询用户名，供脚本改名时作来源标记
	var username string
	DB.QueryRowContext(r.Context(), `SELECT username FROM users WHERE id = $1`, userID).Scan(&username)
	if username == "" {
		username = userID
	}

	// 全程在一个事务中执行：
	// 1) 用户资产与历史记录转移给不可删除的 system 用户，全部保留
	//    （这些表的外键在不同环境的库中不一定带 ON DELETE CASCADE，转移后引用依然有效；
	//     子表 executions/task_executions/script_* 等通过外键随父表保留，无需处理）
	// 2) 登录会话与成员/权限绑定无保留意义，直接删除
	// 3) 最后删除用户
	tx, err := DB.BeginTx(r.Context(), nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	transfers := []struct {
		q    string
		args []any
	}{
		{`UPDATE workflows SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		{`UPDATE scheduled_tasks SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		// 内置巡检脚本按 (name, user_id='system') 查找并整体同步内容（见 internal/inspection/suite_store.go），
		// 转移时若与内置脚本重名需改名，避免被内置同步覆盖、污染用户资产
		{`UPDATE scripts
		 SET user_id = 'system',
		     name = CASE WHEN EXISTS (
		         SELECT 1 FROM scripts s WHERE s.user_id = 'system' AND s.name = scripts.name
		     ) THEN scripts.name || '（转移自-' || $2 || '）' ELSE scripts.name END
		 WHERE user_id = $1`, []any{userID, username}},
		{`UPDATE linxi_chat_messages SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		{`UPDATE linxi_chat_sessions SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		// assistant/ai_graphs 无外键，但列表与读写按 user_id 过滤，转移后资产才可继续访问
		{`UPDATE assistant_messages SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		{`UPDATE assistant_sessions SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		{`UPDATE ai_graphs SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		{`UPDATE data_validity_rules SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		{`UPDATE data_validity_whitelist SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		{`UPDATE model_usage SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		{`UPDATE inspection_history SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
		{`UPDATE ssh_execution_history SET user_id = 'system' WHERE user_id = $1`, []any{userID}},
	}
	for _, t := range transfers {
		if _, err := tx.ExecContext(r.Context(), t.q, t.args...); err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}

	cleanups := []string{
		`DELETE FROM auth_sessions WHERE user_id = $1`,
		`DELETE FROM module_group_users WHERE user_id = $1`,
		`DELETE FROM user_group_members WHERE user_id = $1`,
		`DELETE FROM user_roles WHERE user_id = $1`,
		`DELETE FROM user_direct_permissions WHERE user_id = $1`,
		`DELETE FROM resource_permissions WHERE user_id = $1`,
		`DELETE FROM user_notifications WHERE user_id = $1`,
	}
	for _, q := range cleanups {
		if _, err := tx.ExecContext(r.Context(), q, userID); err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}

	if _, err := tx.ExecContext(r.Context(), `DELETE FROM users WHERE id = $1`, userID); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"ok": true})
}

// @Summary      修改密码
// @Description  修改用户密码
// @Tags         用户管理
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "用户ID"
// @Param        body  body  object  true  "新密码"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Router       /users/{id}/password [put]
func ChangePassword(w http.ResponseWriter, r *http.Request) {
	userID := mux.Vars(r)["id"]
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求体", 400)
		return
	}
	if body.Password == "" {
		JsonError(w, "密码不能为空", 400)
		return
	}
	if len(body.Password) < 6 {
		JsonError(w, "密码长度不能少于6位", 400)
		return
	}
	hashed := hashPassword(body.Password)
	_, err := DB.ExecContext(r.Context(), `UPDATE users SET password = $1 WHERE id = $2`, hashed, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"ok": true})
}

// @Summary      启用/禁用用户
// @Description  切换用户的启用/禁用状态
// @Tags         用户管理
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "用户ID"
// @Param        body  body  object  true  "禁用状态"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Router       /users/{id}/disable [patch]
func ToggleUserDisabled(w http.ResponseWriter, r *http.Request) {
	userID := mux.Vars(r)["id"]
	// 内置账号不可禁用（同删除：判定按库里的真实用户名，不再用从不成立的 id=="admin"）
	if IsBuiltinAccount(r.Context(), userID) {
		JsonError(w, "内置账号（system / admin）不能禁用", 400)
		return
	}
	var body struct {
		IsDisabled bool `json:"is_disabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求体", 400)
		return
	}
	_, err := DB.ExecContext(r.Context(), `UPDATE users SET is_disabled = $1 WHERE id = $2`, body.IsDisabled, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"ok": true, "is_disabled": body.IsDisabled})
}

// @Summary      获取用户角色
// @Description  获取分配给用户的角色
// @Tags         用户
// @Produce      json
// @Param        id   path  string  true  "User ID"
// @Success      200  {array}  Role
// @Router       /users/{id}/roles [get]
func GetUserRoles(w http.ResponseWriter, r *http.Request) {
	userID := mux.Vars(r)["id"]
	rows, err := DB.QueryContext(r.Context(), `
		SELECT r.id, r.name, r.description, r.is_system, r.created_at, r.updated_at
		FROM roles r
		JOIN user_roles ur ON ur.role_id = r.id
		WHERE ur.user_id = $1
		ORDER BY r.name
	`, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var list []Role
	for rows.Next() {
		var role Role
		if err := rows.Scan(&role.ID, &role.Name, &role.Description, &role.IsSystem, &role.CreatedAt, &role.UpdatedAt); err != nil {
			continue
		}
		list = append(list, role)
	}
	if list == nil {
		list = []Role{}
	}
	JsonOK(w, list)
}

// @Summary      为用户分配角色
// @Description  为用户分配角色（全量替换）
// @Tags         用户
// @Accept       json
// @Produce      json
// @Param        id    path  string    true  "User ID"
// @Param        body  body  object    true  "Role IDs"
// @Success      200   {object}  map[string]any
// @Router       /users/{id}/roles [post]
func AssignUserRoles(w http.ResponseWriter, r *http.Request) {
	userID := mux.Vars(r)["id"]
	var body struct {
		RoleIDs []string `json:"role_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	tx, err := DB.BeginTx(r.Context(), nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(r.Context(), `DELETE FROM user_roles WHERE user_id=$1`, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	for _, rid := range body.RoleIDs {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, rid)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"assigned": len(body.RoleIDs)})
}

// @Summary      获取用户有效权限
// @Description  获取用户的所有权限（角色权限点 ∪ 用户组角色权限点 ∪ 直接授权权限点，已合并去重），每项附 sources 来源标注
// @Tags         用户
// @Produce      json
// @Param        id   path  string  true  "User ID"
// @Success      200  {array}  Permission
// @Router       /users/{id}/permissions [get]
func GetUserPermissions(w http.ResponseWriter, r *http.Request) {
	userID := mux.Vars(r)["id"]

	byID := map[string]*Permission{}
	srcSet := map[string]map[string]bool{}
	collect := func(sqlStr, source string) error {
		rows, err := DB.QueryContext(r.Context(), sqlStr, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p Permission
			if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.Description, &p.ResourceType, &p.Action, &p.CreatedAt); err != nil {
				continue
			}
			if _, ok := byID[p.ID]; !ok {
				cp := p
				cp.GroupName = GroupNameFor(p.ResourceType)
				byID[p.ID] = &cp
				srcSet[p.ID] = map[string]bool{}
			}
			srcSet[p.ID][source] = true
		}
		return rows.Err()
	}

	sources := []struct{ tag, sql string }{
		{"role", `
			SELECT p.id, p.code, p.name, p.description, p.resource_type, p.action, p.created_at
			FROM permissions p
			JOIN role_permissions rp ON rp.permission_id = p.id
			JOIN user_roles ur ON ur.role_id = rp.role_id
			WHERE ur.user_id = $1`},
		{"group", `
			SELECT p.id, p.code, p.name, p.description, p.resource_type, p.action, p.created_at
			FROM permissions p
			JOIN role_permissions rp ON rp.permission_id = p.id
			JOIN user_group_roles ugr ON ugr.role_id = rp.role_id
			JOIN user_group_members ugm ON ugm.group_id = ugr.group_id
			WHERE ugm.user_id = $1`},
		{"direct", `
			SELECT p.id, p.code, p.name, p.description, p.resource_type, p.action, p.created_at
			FROM permissions p
			JOIN user_direct_permissions udp ON udp.permission_id = p.id
			WHERE udp.user_id = $1`},
	}
	for _, s := range sources {
		if err := collect(s.sql, s.tag); err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}

	list := make([]Permission, 0, len(byID))
	for _, p := range byID {
		for _, tag := range []string{"role", "group", "direct"} {
			if srcSet[p.ID][tag] {
				p.Sources = append(p.Sources, tag)
			}
		}
		list = append(list, *p)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].ResourceType != list[j].ResourceType {
			return list[i].ResourceType < list[j].ResourceType
		}
		return list[i].Code < list[j].Code
	})
	JsonOK(w, list)
}

// @Summary      获取用户直接授权权限点
// @Description  获取单独分配给用户的权限点（不经过角色）
// @Tags         用户
// @Produce      json
// @Param        id   path  string  true  "User ID"
// @Success      200  {array}  Permission
// @Router       /users/{id}/direct-permissions [get]
func GetUserDirectPermissions(w http.ResponseWriter, r *http.Request) {
	userID := mux.Vars(r)["id"]
	rows, err := DB.QueryContext(r.Context(), `
		SELECT p.id, p.code, p.name, p.description, p.resource_type, p.action, p.created_at
		FROM permissions p
		JOIN user_direct_permissions udp ON udp.permission_id = p.id
		WHERE udp.user_id = $1
		ORDER BY p.resource_type, p.code
	`, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var list []Permission
	for rows.Next() {
		var p Permission
		if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.Description, &p.ResourceType, &p.Action, &p.CreatedAt); err != nil {
			continue
		}
		p.GroupName = GroupNameFor(p.ResourceType)
		list = append(list, p)
	}
	if list == nil {
		list = []Permission{}
	}
	JsonOK(w, list)
}

// @Summary      为用户分配权限点
// @Description  为用户直接分配权限点（全量替换），最终生效权限为角色权限点与直接授权权限点的并集
// @Tags         用户
// @Accept       json
// @Produce      json
// @Param        id    path  string    true  "User ID"
// @Param        body  body  object    true  "Permission IDs"
// @Success      200   {object}  map[string]any
// @Router       /users/{id}/direct-permissions [post]
func AssignUserDirectPermissions(w http.ResponseWriter, r *http.Request) {
	userID := mux.Vars(r)["id"]
	var body struct {
		PermissionIDs []string `json:"permission_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	tx, err := DB.BeginTx(r.Context(), nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(r.Context(), `DELETE FROM user_direct_permissions WHERE user_id=$1`, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	for _, pid := range body.PermissionIDs {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO user_direct_permissions (user_id, permission_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, pid)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"assigned": len(body.PermissionIDs)})
}

// ---- User Groups ----

// @Summary      获取用户组列表
// @Description  获取所有用户组
// @Tags         用户组
// @Produce      json
// @Success      200  {array}  UserGroup
// @Router       /user-groups [get]
func ListUserGroups(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.QueryContext(r.Context(), `SELECT ug.id, ug.name, COALESCE(ug.description,''), to_char(ug.created_at, 'YYYY-MM-DD HH24:MI:SS'), to_char(ug.updated_at, 'YYYY-MM-DD HH24:MI:SS'),
		(SELECT COUNT(*) FROM user_group_members ugm WHERE ugm.group_id = ug.id) as member_count
		FROM user_groups ug ORDER BY ug.name`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var list []UserGroup
	for rows.Next() {
		var g UserGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Description, &g.CreatedAt, &g.UpdatedAt, &g.MemberCount); err != nil {
			continue
		}
		list = append(list, g)
	}
	if list == nil {
		list = []UserGroup{}
	}
	JsonOK(w, list)
}

// @Summary      创建用户组
// @Description  创建新的用户组
// @Tags         用户组
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Group data"
// @Success      201   {object}  UserGroup
// @Router       /user-groups [post]
func CreateUserGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		UserIDs     []string `json:"user_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		JsonError(w, "name 必填", 400)
		return
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO user_groups (id, name, description, created_at, updated_at) VALUES ($1,$2,$3,$4,$5)`,
		id, body.Name, body.Description, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") {
			JsonError(w, "用户组名称已存在", 409)
			return
		}
		JsonError(w, err.Error(), 500)
		return
	}
	for _, uid := range body.UserIDs {
		DB.ExecContext(r.Context(), `INSERT INTO user_group_members (group_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, uid)
	}
	w.WriteHeader(201)
	json.NewEncoder(w).Encode(UserGroup{
		ID: id, Name: body.Name, Description: body.Description,
		CreatedAt: now, UpdatedAt: now,
	})
}

// @Summary      更新用户组
// @Description  更新用户组信息
// @Tags         用户组
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Group ID"
// @Param        body  body  object  true  "Updated group data"
// @Success      200   {object}  UserGroup
// @Router       /user-groups/{id} [put]
func UpdateUserGroup(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Name        *string  `json:"name"`
		Description *string  `json:"description"`
		UserIDs     []string `json:"user_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	var curName, curDesc string
	err := DB.QueryRowContext(r.Context(), `SELECT name, description FROM user_groups WHERE id=$1`, id).Scan(&curName, &curDesc)
	if err != nil {
		JsonError(w, "用户组不存在", 404)
		return
	}
	if body.Name != nil && *body.Name != "" {
		curName = *body.Name
	}
	if body.Description != nil && *body.Description != "" {
		curDesc = *body.Description
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = DB.ExecContext(r.Context(), `UPDATE user_groups SET name=$1, description=$2, updated_at=$3 WHERE id=$4`, curName, curDesc, now, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if body.UserIDs != nil {
		DB.ExecContext(r.Context(), `DELETE FROM user_group_members WHERE group_id=$1`, id)
		for _, uid := range body.UserIDs {
			DB.ExecContext(r.Context(), `INSERT INTO user_group_members (group_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, uid)
		}
	}
	JsonOK(w, UserGroup{ID: id, Name: curName, Description: curDesc, UpdatedAt: now})
}

// @Summary      删除用户组
// @Description  删除用户组
// @Tags         用户组
// @Produce      json
// @Param        id   path  string  true  "Group ID"
// @Success      200  {object}  map[string]string
// @Router       /user-groups/{id} [delete]
func DeleteUserGroup(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	result, err := DB.ExecContext(r.Context(), `DELETE FROM user_groups WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "用户组不存在", 404)
		return
	}
	JsonOK(w, map[string]string{"message": "删除成功"})
}

// @Summary      获取用户组成员
// @Description  获取用户组的成员列表
// @Tags         用户组
// @Produce      json
// @Param        id   path  string  true  "Group ID"
// @Success      200  {array}  UserGroupMember
// @Router       /user-groups/{id}/members [get]
func GetGroupMembers(w http.ResponseWriter, r *http.Request) {
	groupID := mux.Vars(r)["id"]
	rows, err := DB.QueryContext(r.Context(), `
		SELECT u.id, u.username FROM users u
		JOIN user_group_members ugm ON ugm.user_id = u.id
		WHERE ugm.group_id = $1
		ORDER BY u.username
	`, groupID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	type MemberInfo struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	}
	var list []MemberInfo
	for rows.Next() {
		var m MemberInfo
		if err := rows.Scan(&m.ID, &m.Username); err != nil {
			continue
		}
		list = append(list, m)
	}
	if list == nil {
		list = []MemberInfo{}
	}
	JsonOK(w, map[string]any{"items": list})
}

// @Summary      向用户组添加成员
// @Description  向用户组添加用户
// @Tags         用户组
// @Accept       json
// @Produce      json
// @Param        id    path  string    true  "Group ID"
// @Param        body  body  object    true  "User IDs"
// @Success      200   {object}  map[string]any
// @Router       /user-groups/{id}/members [post]
func AddGroupMembers(w http.ResponseWriter, r *http.Request) {
	groupID := mux.Vars(r)["id"]
	var body struct {
		UserIDs []string `json:"user_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	count := 0
	for _, uid := range body.UserIDs {
		_, err := DB.ExecContext(r.Context(), `INSERT INTO user_group_members (group_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, groupID, uid)
		if err == nil {
			count++
		}
	}
	JsonOK(w, map[string]any{"added": count})
}

// @Summary      从用户组移除成员
// @Description  从用户组中移除用户
// @Tags         用户组
// @Produce      json
// @Param        groupId path  string  true  "Group ID"
// @Param        userId  path  string  true  "User ID"
// @Success      200     {object}  map[string]string
// @Router       /user-groups/{groupId}/members/{userId} [delete]
func RemoveGroupMember(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	groupID := vars["groupId"]
	userID := vars["userId"]
	_, err := DB.ExecContext(r.Context(), `DELETE FROM user_group_members WHERE group_id=$1 AND user_id=$2`, groupID, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]string{"message": "移除成功"})
}

// @Summary      获取用户组角色
// @Description  获取分配给用户组的角色
// @Tags         用户组
// @Produce      json
// @Param        id   path  string  true  "Group ID"
// @Success      200  {array}  Role
// @Router       /user-groups/{id}/roles [get]
func GetGroupRoles(w http.ResponseWriter, r *http.Request) {
	groupID := mux.Vars(r)["id"]
	rows, err := DB.QueryContext(r.Context(), `
		SELECT r.id, r.name, r.description, r.is_system, r.created_at, r.updated_at
		FROM roles r
		JOIN user_group_roles ugr ON ugr.role_id = r.id
		WHERE ugr.group_id = $1
		ORDER BY r.name
	`, groupID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var list []Role
	for rows.Next() {
		var role Role
		if err := rows.Scan(&role.ID, &role.Name, &role.Description, &role.IsSystem, &role.CreatedAt, &role.UpdatedAt); err != nil {
			continue
		}
		list = append(list, role)
	}
	if list == nil {
		list = []Role{}
	}
	JsonOK(w, list)
}

// @Summary      为用户组分配角色
// @Description  为用户组分配角色（全量替换）
// @Tags         用户组
// @Accept       json
// @Produce      json
// @Param        id    path  string    true  "Group ID"
// @Param        body  body  object    true  "Role IDs"
// @Success      200   {object}  map[string]any
// @Router       /user-groups/{id}/roles [post]
func AssignGroupRoles(w http.ResponseWriter, r *http.Request) {
	groupID := mux.Vars(r)["id"]
	var body struct {
		RoleIDs []string `json:"role_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	tx, err := DB.BeginTx(r.Context(), nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(r.Context(), `DELETE FROM user_group_roles WHERE group_id=$1`, groupID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	for _, rid := range body.RoleIDs {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO user_group_roles (group_id, role_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, groupID, rid)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"assigned": len(body.RoleIDs)})
}

// @Summary      获取用户组有效权限
// @Description  获取用户组的所有权限
// @Tags         用户组
// @Produce      json
// @Param        id   path  string  true  "Group ID"
// @Success      200  {array}  Permission
// @Router       /user-groups/{id}/permissions [get]
func GetGroupPermissions(w http.ResponseWriter, r *http.Request) {
	groupID := mux.Vars(r)["id"]
	rows, err := DB.QueryContext(r.Context(), `
		SELECT DISTINCT p.id, p.code, p.name, p.description, p.resource_type, p.action, p.created_at
		FROM permissions p
		JOIN role_permissions rp ON rp.permission_id = p.id
		JOIN user_group_roles ugr ON ugr.role_id = rp.role_id
		WHERE ugr.group_id = $1
		ORDER BY resource_type, code
	`, groupID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var list []Permission
	for rows.Next() {
		var p Permission
		if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.Description, &p.ResourceType, &p.Action, &p.CreatedAt); err != nil {
			continue
		}
		p.GroupName = GroupNameFor(p.ResourceType)
		list = append(list, p)
	}
	if list == nil {
		list = []Permission{}
	}
	JsonOK(w, list)
}

// ---- Resource Permissions ----

// @Summary      获取资源权限列表
// @Description  获取所有资源级权限
// @Tags         资源权限
// @Produce      json
// @Param        resource_type  query  string  false  "Filter by resource type"
// @Param        resource_id    query  string  false  "Filter by resource ID"
// @Success      200  {array}  ResourcePermission
// @Router       /resource-permissions [get]
func ListResourcePermissions(w http.ResponseWriter, r *http.Request) {
	query := `SELECT id, resource_type, resource_id, COALESCE(user_id,''), COALESCE(group_id,''), COALESCE(role_id,''), permission_code, effect, created_at FROM resource_permissions`
	var args []any
	conditions := []string{}
	if rt := r.URL.Query().Get("resource_type"); rt != "" {
		args = append(args, rt)
		conditions = append(conditions, fmt.Sprintf("resource_type = $%d", len(args)))
	}
	if rid := r.URL.Query().Get("resource_id"); rid != "" {
		args = append(args, rid)
		conditions = append(conditions, fmt.Sprintf("resource_id = $%d", len(args)))
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY resource_type, resource_id"

	rows, err := DB.QueryContext(r.Context(), query, args...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var list []ResourcePermission
	for rows.Next() {
		var rp ResourcePermission
		if err := rows.Scan(&rp.ID, &rp.ResourceType, &rp.ResourceID, &rp.UserID, &rp.GroupID, &rp.RoleID, &rp.PermissionCode, &rp.Effect, &rp.CreatedAt); err != nil {
			continue
		}
		// 动态解析所属模型名称与实例唯一/名称展示字段
		var modelSetting ModelSetting
		mErr := DB.QueryRowContext(r.Context(), `SELECT id, name, model_id, fields FROM model_settings WHERE id=$1 OR model_id=$1 LIMIT 1`, rp.ResourceType).
			Scan(&modelSetting.ID, &modelSetting.Name, &modelSetting.ModelID, &modelSetting.Fields)
		if mErr == nil {
			rp.ModelName = modelSetting.Name
			tableName := GetPerInstanceTableName(&modelSetting)
			if tableName != "" {
				var dataStr string
				if err := DB.QueryRowContext(r.Context(), fmt.Sprintf(`SELECT data::text FROM %s WHERE id=$1 LIMIT 1`, tableName), rp.ResourceID).Scan(&dataStr); err == nil {
					var dataMap map[string]any
					if json.Unmarshal([]byte(dataStr), &dataMap) == nil {
						rp.InstanceTitle = ResolveInstanceTitle(modelSetting.Fields, dataMap)
					}
				}
			}
		}
		list = append(list, rp)
	}
	if list == nil {
		list = []ResourcePermission{}
	}
	JsonOK(w, list)
}

// BatchCreateResourcePermissions 批量分配资源级权限
func BatchCreateResourcePermissions(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ResourceType    string   `json:"resource_type"`
		ResourceIDs     []string `json:"resource_ids"`
		UserID          string   `json:"user_id"`
		GroupID         string   `json:"group_id"`
		RoleID          string   `json:"role_id"`
		PermissionCode  string   `json:"permission_code"`
		PermissionCodes []string `json:"permission_codes"`
		Effect          string   `json:"effect"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.ResourceType == "" || len(body.ResourceIDs) == 0 {
		JsonError(w, "resource_type, resource_ids 必填", 400)
		return
	}
	if strings.TrimSpace(body.UserID) == "" && strings.TrimSpace(body.GroupID) == "" && strings.TrimSpace(body.RoleID) == "" {
		JsonError(w, "user_id, group_id 或 role_id 必填一项", 400)
		return
	}
	userID := sql.NullString{String: strings.TrimSpace(body.UserID), Valid: strings.TrimSpace(body.UserID) != ""}
	groupID := sql.NullString{String: strings.TrimSpace(body.GroupID), Valid: strings.TrimSpace(body.GroupID) != ""}
	roleID := sql.NullString{String: strings.TrimSpace(body.RoleID), Valid: strings.TrimSpace(body.RoleID) != ""}

	codes := body.PermissionCodes
	if len(codes) == 0 && body.PermissionCode != "" {
		codes = []string{body.PermissionCode}
	}
	if len(codes) == 0 {
		codes = []string{"model-instance:read"}
	}
	if body.Effect == "" {
		body.Effect = "allow"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, resID := range body.ResourceIDs {
		if strings.TrimSpace(resID) == "" {
			continue
		}
		for _, code := range codes {
			// 去重：同一资源 + 同一权限码 + 同一授权主体（用户/组/角色）只保留一条策略，
			// 已存在则更新 effect，避免重复插入。
			var existingID string
			err := DB.QueryRowContext(r.Context(),
				`SELECT id FROM resource_permissions
				 WHERE resource_type=$1 AND resource_id=$2
				   AND COALESCE(user_id,'')=$3 AND COALESCE(group_id,'')=$4 AND COALESCE(role_id,'')=$5
				   AND permission_code=$6
				 LIMIT 1`,
				body.ResourceType, resID, userID.String, groupID.String, roleID.String, code).Scan(&existingID)
			if err == nil {
				if _, uErr := DB.ExecContext(r.Context(),
					`UPDATE resource_permissions SET effect=$1 WHERE id=$2`,
					body.Effect, existingID); uErr != nil {
					JsonError(w, uErr.Error(), 500)
					return
				}
				continue
			}
			if err != sql.ErrNoRows {
				JsonError(w, err.Error(), 500)
				return
			}
			id := uuid.New().String()
			_, err = DB.ExecContext(r.Context(),
				`INSERT INTO resource_permissions (id, resource_type, resource_id, user_id, group_id, role_id, permission_code, effect, created_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
				id, body.ResourceType, resID, userID, groupID, roleID, code, body.Effect, now)
			if err != nil {
				JsonError(w, err.Error(), 500)
				return
			}
		}
	}
	JsonOK(w, map[string]any{"message": "success", "count": len(body.ResourceIDs)})
}

// @Summary      创建资源权限
// @Description  创建资源级权限
// @Tags         资源权限
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Resource permission data"
// @Success      201   {object}  ResourcePermission
// @Router       /resource-permissions [post]
func CreateResourcePermission(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ResourceType    string   `json:"resource_type"`
		ResourceID      string   `json:"resource_id"`
		UserID          string   `json:"user_id"`
		GroupID         string   `json:"group_id"`
		RoleID          string   `json:"role_id"`
		PermissionCode  string   `json:"permission_code"`
		PermissionCodes []string `json:"permission_codes"`
		Effect          string   `json:"effect"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.ResourceType == "" || body.ResourceID == "" {
		JsonError(w, "resource_type, resource_id 必填", 400)
		return
	}
	// Support both a single code and an array of codes.
	codes := body.PermissionCodes
	if len(codes) == 0 {
		if body.PermissionCode != "" {
			codes = []string{body.PermissionCode}
		}
	}
	if len(codes) == 0 {
		JsonError(w, "permission_code 必填", 400)
		return
	}
	if body.Effect == "" {
		body.Effect = "allow"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	created := make([]ResourcePermission, 0, len(codes))
	for _, code := range codes {
		// 去重：同一资源 + 同一权限码 + 同一授权主体（用户/组/角色）只保留一条策略
		var existingID string
		err := DB.QueryRowContext(r.Context(),
			`SELECT id FROM resource_permissions
			 WHERE resource_type=$1 AND resource_id=$2
			   AND COALESCE(user_id,'')=$3 AND COALESCE(group_id,'')=$4 AND COALESCE(role_id,'')=$5
			   AND permission_code=$6
			 LIMIT 1`,
			body.ResourceType, body.ResourceID, body.UserID, body.GroupID, body.RoleID, code).Scan(&existingID)
		if err == nil {
			if _, uErr := DB.ExecContext(r.Context(),
				`UPDATE resource_permissions SET effect=$1 WHERE id=$2`,
				body.Effect, existingID); uErr != nil {
				JsonError(w, uErr.Error(), 500)
				return
			}
			created = append(created, ResourcePermission{
				ID: existingID, ResourceType: body.ResourceType, ResourceID: body.ResourceID,
				UserID: body.UserID, GroupID: body.GroupID, RoleID: body.RoleID,
				PermissionCode: code, Effect: body.Effect, CreatedAt: now,
			})
			continue
		}
		if err != sql.ErrNoRows {
			JsonError(w, err.Error(), 500)
			return
		}
		id := uuid.New().String()
		_, err = DB.ExecContext(r.Context(),
			`INSERT INTO resource_permissions (id, resource_type, resource_id, user_id, group_id, role_id, permission_code, effect, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			id, body.ResourceType, body.ResourceID, body.UserID, body.GroupID, body.RoleID, code, body.Effect, now)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
		created = append(created, ResourcePermission{
			ID: id, ResourceType: body.ResourceType, ResourceID: body.ResourceID,
			UserID: body.UserID, GroupID: body.GroupID, RoleID: body.RoleID,
			PermissionCode: code, Effect: body.Effect, CreatedAt: now,
		})
	}
	if len(created) == 1 {
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(created[0])
		return
	}
	JsonOK(w, created)
}

// BuildDataScopeCondition generates SQL condition fragment and arguments for model instance filtering
func BuildDataScopeCondition(ctx context.Context, userID, username, modelID string, currentArgIdx int) (conditionSQL string, addedArgs []any, nextArgIdx int) {
	// 数据范围豁免只看权限点：平台管理员（platform:admin）或「查看全部模型数据」（model-instance:read-all）
	// 不受数据范围策略/实例授权限制。过去这里是 username=="admin" 或角色名「管理员」。
	if userID == "" || userID == systemUserID || IsPlatformAdmin(ctx, userID) || HasRolePermission(userID, PermInstanceReadAll) {
		return "", nil, currentArgIdx
	}

	// 实例级权限（实例授权 / 数据范围策略）只作为限制条件，生效前提是模型数据权限（角色级 model-instance:read）开启。
	// 注意：机房管理/VC管理等页面即使绑定了模型数据源，也统一按模型数据权限逻辑校验，不因 idc:read / vc:read 放行。
	roleHasRead := HasRolePermission(userID, "model-instance:read")

	// 1. Check if user is subject to any data_scope_rules
	rows, err := DB.QueryContext(ctx, `
		SELECT ds.scope_type, COALESCE(ds.custom_conditions, '[]'::jsonb)
		FROM data_scope_rules ds
		WHERE (ds.model_id = '*' OR ds.model_id = $1)
		  AND (
		      (ds.target_type = 'user' AND ds.target_id = $2)
		   OR (ds.target_type = 'role' AND ds.target_id IN (SELECT role_id FROM user_roles WHERE user_id = $2))
		   OR (ds.target_type = 'group' AND ds.target_id IN (SELECT group_id FROM user_group_members WHERE user_id = $2))
		  )
	`, modelID, userID)

	hasRules := false
	hasAllScope := false
	hasSelfScope := false
	hasGroupScope := false
	var customRules [][]map[string]any

	if err == nil {
		defer rows.Close()
		for rows.Next() {
			hasRules = true
			var scopeType string
			var condsBytes []byte
			if err := rows.Scan(&scopeType, &condsBytes); err != nil {
				continue
			}
			switch scopeType {
			case "all":
				hasAllScope = true
			case "self":
				hasSelfScope = true
			case "department", "group":
				hasGroupScope = true
			case "custom":
				var parsed []map[string]any
				if err := json.Unmarshal(condsBytes, &parsed); err == nil && len(parsed) > 0 {
					customRules = append(customRules, parsed)
				}
			}
		}
	}

	// If explicit rule allows 'all', no restriction
	if hasAllScope {
		return "", nil, currentArgIdx
	}

	// 2. 该用户在该模型上是否存在实例级授权
	var grantExists int
	DB.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM resource_permissions
		WHERE (resource_type = 'model-instance' OR resource_type = '*' OR resource_type = $1)
		  AND (permission_code = 'model-instance:read' OR permission_code = 'read' OR permission_code = '*')
		  AND effect = 'allow'
		  AND (
		      user_id = $2
		   OR group_id IN (SELECT group_id FROM user_group_members WHERE user_id = $2)
		   OR role_id IN (SELECT role_id FROM user_roles WHERE user_id = $2)
		  )
	`, modelID, userID).Scan(&grantExists)

	// 实例级权限生效的前提是模型数据权限开启；未开启 → 即使有实例级授权也无任何数据
	if !roleHasRead {
		return "1=0", nil, currentArgIdx
	}

	// 模型数据权限开启，且无任何数据权限配置（实例授权 + 数据范围策略）→ 放行该模型全部数据
	if grantExists == 0 && !hasRules {
		return "", nil, currentArgIdx
	}

	var orClauses []string
	var args []any
	idx := currentArgIdx

	// Check direct resource permissions (allow) for specific instances
	orClauses = append(orClauses, fmt.Sprintf(`t.id IN (
		SELECT resource_id FROM resource_permissions 
		WHERE (resource_type = 'model-instance' OR resource_type = '*' OR resource_type = $%d)
		  AND (permission_code = 'model-instance:read' OR permission_code = 'read' OR permission_code = '*')
		  AND effect = 'allow'
		  AND (
		      user_id = $%d
		   OR group_id IN (SELECT group_id FROM user_group_members WHERE user_id = $%d)
		   OR role_id IN (SELECT role_id FROM user_roles WHERE user_id = $%d)
		  )
	)`, idx, idx+1, idx+1, idx+1))
	args = append(args, modelID, userID)
	idx += 2

	if hasSelfScope || (!hasRules) {
		// Creator or Maintainer matches current user/username
		orClauses = append(orClauses, fmt.Sprintf(`(
			t.user_id = $%d
			OR (t.data ? 'creator' AND (t.data->>'creator' = $%d OR t.data->>'creator' = $%d))
			OR (t.data ? 'maintainer' AND (t.data->>'maintainer' = $%d OR t.data->>'maintainer' = $%d))
		)`, idx, idx, idx+1, idx, idx+1))
		args = append(args, userID, username)
		idx += 2
	}

	if hasGroupScope {
		// Belongs to user's groups
		orClauses = append(orClauses, fmt.Sprintf(`(
			t.data->>'group_id' IN (SELECT group_id FROM user_group_members WHERE user_id = $%d)
			OR t.data->>'department' IN (SELECT ug.name FROM user_groups ug JOIN user_group_members ugm ON ugm.group_id = ug.id WHERE ugm.user_id = $%d)
		)`, idx, idx))
		args = append(args, userID)
		idx++
	}

	for _, condList := range customRules {
		var subAnds []string
		for _, c := range condList {
			f := strings.TrimSpace(fmt.Sprintf("%v", c["field"]))
			op := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", c["operator"])))
			v := fmt.Sprintf("%v", c["value"])
			if f == "" {
				continue
			}
			if op == "" {
				op = "eq"
			}
			switch op {
			case "eq", "=":
				subAnds = append(subAnds, fmt.Sprintf("(t.data->>'%s' = $%d OR t.%s = $%d)", f, idx, f, idx))
				args = append(args, v)
				idx++
			case "like":
				subAnds = append(subAnds, fmt.Sprintf("(t.data->>'%s' ILIKE $%d)", f, idx))
				args = append(args, "%"+v+"%")
				idx++
			case "in":
				subAnds = append(subAnds, fmt.Sprintf("(t.data->>'%s' = ANY($%d))", f, idx))
				args = append(args, ParseValuesList(v))
				idx++
			}
		}
		if len(subAnds) > 0 {
			orClauses = append(orClauses, "("+strings.Join(subAnds, " AND ")+")")
		}
	}

	if len(orClauses) == 0 {
		return "", nil, currentArgIdx
	}

	conditionSQL = "(" + strings.Join(orClauses, " OR ") + ")"
	return conditionSQL, args, idx
}

// Data Scope Rule Struct
type DataScopeRule struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	ModelID          string          `json:"model_id"`
	TargetType       string          `json:"target_type"` // "role", "group", "user"
	TargetID         string          `json:"target_id"`
	TargetName       string          `json:"target_name,omitempty"`
	ScopeType        string          `json:"scope_type"` // "all", "self", "department", "custom"
	CustomConditions json.RawMessage `json:"custom_conditions"`
	CreatedAt        string          `json:"created_at"`
	UpdatedAt        string          `json:"updated_at"`
}

// ListDataScopeRules returns all data scope rules
func ListDataScopeRules(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.QueryContext(r.Context(), `
		SELECT ds.id, ds.name, ds.description, ds.model_id, ds.target_type, ds.target_id, ds.scope_type,
		       COALESCE(ds.custom_conditions, '[]'::jsonb), ds.created_at, ds.updated_at,
		       CASE
		           WHEN ds.target_type = 'user' THEN COALESCE(u.username, ds.target_id)
		           WHEN ds.target_type = 'role' THEN COALESCE(r.name, ds.target_id)
		           WHEN ds.target_type = 'group' THEN COALESCE(g.name, ds.target_id)
		           ELSE ds.target_id
		       END as target_name
		FROM data_scope_rules ds
		LEFT JOIN users u ON ds.target_type = 'user' AND u.id = ds.target_id
		LEFT JOIN roles r ON ds.target_type = 'role' AND r.id = ds.target_id
		LEFT JOIN user_groups g ON ds.target_type = 'group' AND g.id = ds.target_id
		ORDER BY ds.created_at DESC
	`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	rules := make([]DataScopeRule, 0)
	for rows.Next() {
		var rule DataScopeRule
		var conditions []byte
		var createdAt, updatedAt time.Time
		if err := rows.Scan(&rule.ID, &rule.Name, &rule.Description, &rule.ModelID, &rule.TargetType, &rule.TargetID, &rule.ScopeType, &conditions, &createdAt, &updatedAt, &rule.TargetName); err != nil {
			continue
		}
		rule.CustomConditions = json.RawMessage(conditions)
		rule.CreatedAt = createdAt.Format(time.RFC3339)
		rule.UpdatedAt = updatedAt.Format(time.RFC3339)
		rules = append(rules, rule)
	}
	JsonOK(w, rules)
}

// CreateDataScopeRule creates a data scope rule
func CreateDataScopeRule(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name             string          `json:"name"`
		Description      string          `json:"description"`
		ModelID          string          `json:"model_id"`
		TargetType       string          `json:"target_type"`
		TargetID         string          `json:"target_id"`
		ScopeType        string          `json:"scope_type"`
		CustomConditions json.RawMessage `json:"custom_conditions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		JsonError(w, "请求格式错误: "+err.Error(), 400)
		return
	}
	if strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.TargetType) == "" || strings.TrimSpace(input.TargetID) == "" {
		JsonError(w, "规则名称、目标类型与目标ID不能为空", 400)
		return
	}
	if input.ModelID == "" {
		input.ModelID = "*"
	}
	if input.ScopeType == "" {
		input.ScopeType = "all"
	}
	if len(input.CustomConditions) == 0 {
		input.CustomConditions = json.RawMessage("[]")
	}

	id := uuid.New().String()
	now := time.Now()
	_, err := DB.ExecContext(r.Context(), `
		INSERT INTO data_scope_rules (id, name, description, model_id, target_type, target_id, scope_type, custom_conditions, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
	`, id, input.Name, input.Description, input.ModelID, input.TargetType, input.TargetID, input.ScopeType, string(input.CustomConditions), now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	JsonOK(w, map[string]any{"id": id, "message": "创建成功"})
}

// UpdateDataScopeRule updates a data scope rule
func UpdateDataScopeRule(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var input struct {
		Name             string          `json:"name"`
		Description      string          `json:"description"`
		ModelID          string          `json:"model_id"`
		TargetType       string          `json:"target_type"`
		TargetID         string          `json:"target_id"`
		ScopeType        string          `json:"scope_type"`
		CustomConditions json.RawMessage `json:"custom_conditions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		JsonError(w, "请求格式错误: "+err.Error(), 400)
		return
	}
	if len(input.CustomConditions) == 0 {
		input.CustomConditions = json.RawMessage("[]")
	}

	result, err := DB.ExecContext(r.Context(), `
		UPDATE data_scope_rules
		SET name=$1, description=$2, model_id=$3, target_type=$4, target_id=$5, scope_type=$6, custom_conditions=$7, updated_at=$8
		WHERE id=$9
	`, input.Name, input.Description, input.ModelID, input.TargetType, input.TargetID, input.ScopeType, string(input.CustomConditions), time.Now(), id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "规则不存在", 404)
		return
	}
	JsonOK(w, map[string]any{"message": "更新成功"})
}

// DeleteDataScopeRule deletes a data scope rule
func DeleteDataScopeRule(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	result, err := DB.ExecContext(r.Context(), `DELETE FROM data_scope_rules WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "规则不存在", 404)
		return
	}
	JsonOK(w, map[string]string{"message": "删除成功"})
}

// BatchGrantResourcePermissions handles batch permission granting from model instances page
func BatchGrantResourcePermissions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ResourceIDs  []string `json:"resource_ids"`
		ResourceType string   `json:"resource_type"` // default "model-instance"
		TargetType   string   `json:"target_type"`   // "user", "group", "role"
		TargetIDs    []string `json:"target_ids"`
		Permissions  []string `json:"permissions"` // e.g. ["model-instance:read", "model-instance:update"]
		Effect       string   `json:"effect"`      // "allow", "deny"
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		JsonError(w, "请求格式错误: "+err.Error(), 400)
		return
	}
	if len(req.ResourceIDs) == 0 || len(req.TargetIDs) == 0 || len(req.Permissions) == 0 {
		JsonError(w, "资源ID列表、授权目标和权限不能为空", 400)
		return
	}
	if req.ResourceType == "" {
		req.ResourceType = "model-instance"
	}
	if req.Effect == "" {
		req.Effect = "allow"
	}

	tx, err := DB.BeginTx(r.Context(), nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(r.Context(), `
		INSERT INTO resource_permissions (id, resource_type, resource_id, user_id, group_id, role_id, permission_code, effect, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer stmt.Close()

	now := time.Now()
	for _, resID := range req.ResourceIDs {
		for _, targetID := range req.TargetIDs {
			for _, perm := range req.Permissions {
				id := uuid.New().String()
				userID := ""
				groupID := ""
				roleID := ""
				switch req.TargetType {
				case "user":
					userID = targetID
				case "group":
					groupID = targetID
				case "role":
					roleID = targetID
				default:
					userID = targetID
				}
				if _, err := stmt.ExecContext(r.Context(), id, req.ResourceType, resID, userID, groupID, roleID, perm, req.Effect, now); err != nil {
					JsonError(w, err.Error(), 500)
					return
				}
			}
		}
	}

	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"message": "批量授权成功", "count": len(req.ResourceIDs) * len(req.TargetIDs) * len(req.Permissions)})
}

// @Summary      删除资源权限
// @Description  删除资源级权限
// @Tags         资源权限
// @Produce      json
// @Param        id   path  string  true  "Resource permission ID"
// @Success      200  {object}  map[string]string
// @Router       /resource-permissions/{id} [delete]
func DeleteResourcePermission(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	result, err := DB.ExecContext(r.Context(), `DELETE FROM resource_permissions WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "资源权限不存在", 404)
		return
	}
	JsonOK(w, map[string]string{"message": "删除成功"})
}

// ---- Permission Check ----

// @Summary      校验权限
// @Description  校验当前用户是否对某资源具有指定权限
// @Tags         权限
// @Produce      json
// @Param        resource_type  query  string  true  "Resource type"
// @Param        resource_id    query  string  true  "Resource ID"
// @Param        permission     query  string  true  "Permission code"
// @Success      200  {object}  map[string]any
// @Router       /check-permission [get]
func CheckPermission(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	resourceType := r.URL.Query().Get("resource_type")
	resourceID := r.URL.Query().Get("resource_id")
	permission := r.URL.Query().Get("permission")

	if userID == "" || resourceType == "" || resourceID == "" || permission == "" {
		JsonError(w, "缺少必要参数", 400)
		return
	}

	// 平台管理员放行：口径是 platform:admin 权限点（或内部技术账号 system），不再是用户名/角色名。
	// 未勾选时按下面的正常链路判定，前端拿到的是真实来源（resource_allow / role_permission）。
	if IsPlatformAdmin(r.Context(), userID) {
		JsonOK(w, map[string]any{"allowed": true, "source": "platform_admin"})
		return
	}

	// Check resource-level deny first
	var denyExists int
	DB.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM resource_permissions
		WHERE resource_type=$1 AND resource_id=$2 AND permission_code=$3 AND effect='deny'
		AND (user_id=$4 OR user_id='' OR group_id IN (SELECT group_id FROM user_group_members WHERE user_id=$4))
	`, resourceType, resourceID, permission, userID).Scan(&denyExists)
	if denyExists > 0 {
		JsonOK(w, map[string]any{"allowed": false, "source": "resource_deny"})
		return
	}

	// Check resource-level allow
	var allowExists int
	DB.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM resource_permissions
		WHERE resource_type=$1 AND resource_id=$2 AND permission_code=$3 AND effect='allow'
		AND (user_id=$4 OR user_id='' OR group_id IN (SELECT group_id FROM user_group_members WHERE user_id=$4))
	`, resourceType, resourceID, permission, userID).Scan(&allowExists)
	if allowExists > 0 {
		JsonOK(w, map[string]any{"allowed": true, "source": "resource_allow"})
		return
	}

	// Check role-based permissions
	var roleCount int
	DB.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM permissions p
		JOIN role_permissions rp ON rp.permission_id = p.id
		JOIN user_roles ur ON ur.role_id = rp.role_id
		WHERE ur.user_id=$1 AND p.code=$2
	`, userID, permission).Scan(&roleCount)
	if roleCount > 0 {
		JsonOK(w, map[string]any{"allowed": true, "source": "role"})
		return
	}

	// Check group-based permissions
	DB.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM permissions p
		JOIN role_permissions rp ON rp.permission_id = p.id
		JOIN user_group_roles ugr ON ugr.role_id = rp.role_id
		JOIN user_group_members ugm ON ugm.group_id = ugr.group_id
		WHERE ugm.user_id=$1 AND p.code=$2
	`, userID, permission).Scan(&roleCount)
	if roleCount > 0 {
		JsonOK(w, map[string]any{"allowed": true, "source": "group_role"})
		return
	}

	// Check directly assigned permissions
	DB.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM permissions p
		JOIN user_direct_permissions udp ON udp.permission_id = p.id
		WHERE udp.user_id=$1 AND p.code=$2
	`, userID, permission).Scan(&roleCount)
	if roleCount > 0 {
		JsonOK(w, map[string]any{"allowed": true, "source": "direct"})
		return
	}

	JsonOK(w, map[string]any{"allowed": false, "source": "none"})
}

// ---- Permission Check Helpers ----

func HasPermission(userID, permissionCode string) bool {
	if userID == "" {
		return false
	}
	var count int
	// Check direct roles
	DB.QueryRow(`
		SELECT COUNT(*) FROM permissions p
		JOIN role_permissions rp ON rp.permission_id = p.id
		JOIN user_roles ur ON ur.role_id = rp.role_id
		WHERE ur.user_id=$1 AND p.code=$2
	`, userID, permissionCode).Scan(&count)
	if count > 0 {
		return true
	}
	// Check group roles
	DB.QueryRow(`
		SELECT COUNT(*) FROM permissions p
		JOIN role_permissions rp ON rp.permission_id = p.id
		JOIN user_group_roles ugr ON ugr.role_id = rp.role_id
		JOIN user_group_members ugm ON ugm.group_id = ugr.group_id
		WHERE ugm.user_id=$1 AND p.code=$2
	`, userID, permissionCode).Scan(&count)
	if count > 0 {
		return true
	}
	// Check directly assigned permissions
	DB.QueryRow(`
		SELECT COUNT(*) FROM permissions p
		JOIN user_direct_permissions udp ON udp.permission_id = p.id
		WHERE udp.user_id=$1 AND p.code=$2
	`, userID, permissionCode).Scan(&count)
	if count > 0 {
		return true
	}
	// Check resource-level permissions
	DB.QueryRow(`
		SELECT COUNT(*) FROM resource_permissions
		WHERE permission_code=$1 AND effect='allow'
		AND (user_id=$2 OR group_id IN (SELECT group_id FROM user_group_members WHERE user_id=$2))
	`, permissionCode, userID).Scan(&count)
	return count > 0
}

// HasRolePermission 检查基于角色/组角色/直接授权的权限点，不含资源级授权（resource_permissions）
func HasRolePermission(userID, permissionCode string) bool {
	if userID == "" {
		return false
	}
	var count int
	// Check direct roles
	DB.QueryRow(`
		SELECT COUNT(*) FROM permissions p
		JOIN role_permissions rp ON rp.permission_id = p.id
		JOIN user_roles ur ON ur.role_id = rp.role_id
		WHERE ur.user_id=$1 AND p.code=$2
	`, userID, permissionCode).Scan(&count)
	if count > 0 {
		return true
	}
	// Check group roles
	DB.QueryRow(`
		SELECT COUNT(*) FROM permissions p
		JOIN role_permissions rp ON rp.permission_id = p.id
		JOIN user_group_roles ugr ON ugr.role_id = rp.role_id
		JOIN user_group_members ugm ON ugm.group_id = ugr.group_id
		WHERE ugm.user_id=$1 AND p.code=$2
	`, userID, permissionCode).Scan(&count)
	if count > 0 {
		return true
	}
	// Check directly assigned permissions
	DB.QueryRow(`
		SELECT COUNT(*) FROM permissions p
		JOIN user_direct_permissions udp ON udp.permission_id = p.id
		WHERE udp.user_id=$1 AND p.code=$2
	`, userID, permissionCode).Scan(&count)
	return count > 0
}

// 平台管理类权限点：把「能不能做超出自己归属/自己数据范围的操作」写成可勾选的权限点，
// 而不是写死在身份上。
//
// 历史上这类放行写死在身份上——username=="admin" 或角色名字面量「管理员」（IsAdmin）——带来三个问题：
//  1. 内置 admin 只是恰好第一个建号的管理员，用户名不是权限，改名/换内置账号后管理能力凭空消失；
//  2. 其它角色即便勾满 model:create/read/update/delete、script:* 全套权限点，也永远改不动 admin 建的资源；
//  3. 判定散落在各 handler 里，「谁是管理员」没有唯一口径。
//
// 改成权限点后，能不能跨归属操作完全由「权限管理」里的勾选决定；内置「管理员」角色在启动时
// 由 SeedAdminRole 授予全部权限点，因此天然包含这些新权限点，行为不回退。
const (
	PermModelUpdateAll  = "model:update-all"
	PermModelDeleteAll  = "model:delete-all"
	PermScriptReadAll   = "script:read-all"
	PermScriptUpdateAll = "script:update-all"
	PermScriptDeleteAll = "script:delete-all"
	// PermPlatformAdmin 平台管理员：整套「超出自己归属/自己数据范围」放行的总开关，
	// 替代过去写死的 username=="admin" 与角色名「管理员」。勾选后等价于旧意义上的管理员：
	// 路由权限校验直接放行、导航按「管理员默认访问项」显示、模型数据不受数据范围策略收敛。
	PermPlatformAdmin = "platform:admin"
	// PermInstanceReadAll 查看全部模型数据：不受「数据范围策略 / 实例授权」限制，
	// 用于给「数据管理员」这类角色只放开查看范围、不给平台管理能力。
	PermInstanceReadAll = "model-instance:read-all"
)

// systemUserID 是 seedAdminUser 播种的内部技术账号 id：脚本/MCP/无会话调用用它带 X-User-ID。
// 它是系统自身的账号而不是某个人的用户名，因此保留为固定的内部身份豁免。
const systemUserID = "system"

// BuiltinAdminUserID 是首次启动播种的内置超管账号 id（固定值，便于跨库识别同一个账号）。
const BuiltinAdminUserID = "00000000-0000-0000-0000-000000000001"

// builtinUsernames 内置账号：不是某个人的用户名特权，而是系统自身的账号，
// 不参与删除与禁用（admin 为初始超管，system 为内部技术账号）。
var builtinUsernames = map[string]bool{"admin": true, "system": true}

// IsBuiltinAccount 按库里的真实用户名识别内置账号（账号保护，不是权限放行）。
// 历史写法是 userID == "admin"，而 admin 的 id 是播种的 uuid（BuiltinAdminUserID），条件从不成立，
// 内置超管其实一直可被删除/禁用。
func IsBuiltinAccount(ctx context.Context, userID string) bool {
	if userID == "" {
		return false
	}
	if userID == systemUserID || userID == BuiltinAdminUserID {
		return true
	}
	var username string
	if err := DB.QueryRowContext(ctx, `SELECT username FROM users WHERE id=$1`, userID).Scan(&username); err != nil {
		return false
	}
	return builtinUsernames[username]
}

// IsPlatformAdmin 平台管理员判定：唯一口径是 platform:admin 权限点（角色/用户组/直接授权），
// 外加内部技术账号 system。不再看用户名，也不再看角色名字面量——用户名和角色名都能被改，
// 一旦改动旧判定会让管理能力凭空消失，也让「谁能当管理员」这件事无法在权限管理里表达。
// 内置「管理员」角色由 SeedAdminRole 在每次启动时授满全部权限点，因此老部署行为不回退，
// 误回收权限点也能靠重启自愈。
//
// 与 HasRolePermission 等价，但合成一条查询：WithPermission 每个请求都会走这里，
// 三条串行查询等于给所有接口凭空加两次往返。
// 这里刻意不查 resource_permissions：把 platform:admin 授权到单个资源上不应变成全局能力。
func IsPlatformAdmin(ctx context.Context, userID string) bool {
	if userID == "" {
		return false
	}
	if userID == systemUserID {
		return true
	}
	var exists int
	err := DB.QueryRowContext(ctx, `
		SELECT 1 FROM permissions p
		WHERE p.code = $2
		  AND (
		      EXISTS (SELECT 1 FROM role_permissions rp JOIN user_roles ur ON ur.role_id = rp.role_id
		              WHERE rp.permission_id = p.id AND ur.user_id = $1)
		   OR EXISTS (SELECT 1 FROM role_permissions rp
		              JOIN user_group_roles ugr ON ugr.role_id = rp.role_id
		              JOIN user_group_members ugm ON ugm.group_id = ugr.group_id
		              WHERE rp.permission_id = p.id AND ugm.user_id = $1)
		   OR EXISTS (SELECT 1 FROM user_direct_permissions udp
		              WHERE udp.permission_id = p.id AND udp.user_id = $1)
		  )
		LIMIT 1`, userID, PermPlatformAdmin).Scan(&exists)
	return err == nil && exists == 1
}

// resourcePermissionCodeVariants 资源级授权里代表「该操作」的几种权限码写法：
// 完整码（model:update）、裸动作（update）、通配（*）——与 BuildDataScopeCondition 的口径保持一致。
func resourcePermissionCodeVariants(actionCode string) []string {
	codes := []string{actionCode, "*"}
	if i := strings.LastIndex(actionCode, ":"); i >= 0 {
		if action := strings.TrimSpace(actionCode[i+1:]); action != "" {
			codes = append(codes, action)
		}
	}
	return codes
}

// crossOwnerAccessAllowed 跨归属判定的纯逻辑：显式拒绝优先，其次看单资源授权与跨归属权限点。
func crossOwnerAccessAllowed(denyExists, allowExists, hasManageAllPermission bool) bool {
	if denyExists {
		return false
	}
	return allowExists || hasManageAllPermission
}

// resourceIDsWithWildcard 组装资源级授权的查询条件：始终带上 '*'（对该类型全部资源生效），
// 再补上该资源的各个标识（如模型的定义 uuid 与业务 model_id），去空白、去重、保持顺序。
func resourceIDsWithWildcard(resourceIDs []string) []string {
	ids := []string{"*"}
	seen := map[string]bool{"*": true}
	for _, id := range resourceIDs {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// countResourceGrants 一条 SQL 同时统计用户在指定资源上的 allow / deny 资源级授权条数。
// resourceIDs 任一命中即可，其中 '*' 表示对该类型全部资源生效；主体覆盖本人、所在用户组、
// 所在角色（含用户组绑定的角色），以及 user_id 留空（对所有用户生效）的条目。
func countResourceGrants(ctx context.Context, resourceType string, resourceIDs []string, codes []string, userID string) (allowCount, denyCount int, err error) {
	err = DB.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE effect='allow'), COUNT(*) FILTER (WHERE effect='deny')
		FROM resource_permissions
		WHERE resource_type=$1 AND resource_id = ANY($2) AND effect IN ('allow','deny')
		  AND permission_code = ANY($3)
		  AND (
			      user_id=$4 OR user_id=''
			   OR group_id IN (SELECT group_id FROM user_group_members WHERE user_id=$4)
			   OR role_id IN (SELECT role_id FROM user_roles WHERE user_id=$4)
			   OR role_id IN (
			          SELECT ugr.role_id FROM user_group_roles ugr
			          JOIN user_group_members ugm ON ugm.group_id = ugr.group_id
			          WHERE ugm.user_id=$4
			       )
		  )
	`, resourceType, pq.Array(resourceIDs), pq.Array(codes), userID).Scan(&allowCount, &denyCount)
	return allowCount, denyCount, err
}

// CanManageOthersResource 判断用户能否操作「不是自己创建的」资源（编辑/删除，或读取他人资源）。
// 判定只看权限体系，不看用户名也不看角色名：
//  1. 该资源上的显式拒绝（effect='deny'）优先，即便有跨归属权限点也不放行；
//  2. 该资源上的显式授权（effect='allow'）：把单个模型/脚本授权给某用户、某用户组或某角色；
//  3. 跨归属管理权限点（manageAllCode，如 model:update-all）。
//
// 归属者本人的操作由调用方判断（owner == userID 直接放行），本函数不重复处理。
// resourceIDs 传该资源的全部标识（如模型的定义 uuid 与业务 model_id），任一被授权即生效；
// 不传时只按「权限点 + 该类型的通配资源授权」判定，适合批量场景只判一次。
func CanManageOthersResource(ctx context.Context, userID, resourceType, actionCode, manageAllCode string, resourceIDs ...string) bool {
	if userID == "" || resourceType == "" || actionCode == "" {
		return false
	}
	// 跨归属权限点只看角色/用户组/直接授权，不含资源级授权：
	// 否则给单个模型授权 model:update-all 会被 HasPermission 当成全局能力，放大成能改所有模型。
	hasManageAll := manageAllCode != "" && HasRolePermission(userID, manageAllCode)
	allowCount, denyCount, err := countResourceGrants(ctx, resourceType, resourceIDsWithWildcard(resourceIDs), resourcePermissionCodeVariants(actionCode), userID)
	if err != nil {
		// 资源级授权查不到时退回权限点判定，不能因为一条查询失败就把有权限的管理员挡在门外。
		log.Printf("[权限] 读取资源级授权失败（%s %v %s）：%v", resourceType, resourceIDs, actionCode, err)
		return hasManageAll
	}
	return crossOwnerAccessAllowed(denyCount > 0, allowCount > 0, hasManageAll)
}

func WithPermission(handler http.HandlerFunc, permissionCode string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := GetUserID(r)
		// 平台管理员（platform:admin 权限点，含内部技术账号 system）放行；
		// 其余人必须真的持有该权限点，用户名与角色名不再参与判定。
		if IsPlatformAdmin(r.Context(), userID) {
			handler(w, r)
			return
		}
		if !HasPermission(userID, permissionCode) {
			JsonError(w, "无权限执行此操作", http.StatusForbidden)
			return
		}
		handler(w, r)
	}
}

// WithAnyPermission 只要用户拥有任意一个指定权限点即可访问。
// 典型场景：模型文件上传同时服务于「新建」和「编辑」实例两种操作。
func WithAnyPermission(handler http.HandlerFunc, permissionCodes ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := GetUserID(r)
		if IsPlatformAdmin(r.Context(), userID) {
			handler(w, r)
			return
		}
		for _, code := range permissionCodes {
			if HasPermission(userID, code) {
				handler(w, r)
				return
			}
		}
		JsonError(w, "无权限执行此操作", http.StatusForbidden)
	}
}

// ---- Seed default permissions ----
func SeedDefaultPermissions() {
	now := time.Now().UTC().Format(time.RFC3339)
	defaultPerms := []struct {
		Code, Name, Description, ResourceType, Action string
	}{
		{"host:create", "创建主机", "添加新的SSH主机", "host", "create"},
		{"host:read", "查看主机", "查看主机详情", "host", "read"},
		{"host:update", "更新主机", "编辑修改主机信息", "host", "update"},
		{"host:delete", "删除主机", "删除SSH主机", "host", "delete"},
		{"host:ssh", "SSH连接", "通过SSH连接到主机", "host", "ssh"},
		{"model:create", "创建模型", "创建新模型配置", "model", "create"},
		{"model:read", "查看模型", "查看模型配置", "model", "read"},
		{"model:update", "更新模型", "编辑修改模型配置", "model", "update"},
		{"model:delete", "删除模型", "删除模型配置", "model", "delete"},
		{PermModelUpdateAll, "跨归属编辑模型", "编辑他人创建的模型配置；未勾选时只能编辑自己创建的模型", "model", "update-all"},
		{PermModelDeleteAll, "跨归属删除模型", "删除他人创建的模型配置；未勾选时只能删除自己创建的模型", "model", "delete-all"},
		{"model-instance:create", "创建模型数据", "创建模型实例数据", "model-instance", "create"},
		{"model-instance:read", "查看模型数据", "查看模型实例数据", "model-instance", "read"},
		{"model-instance:update", "更新模型数据", "编辑修改模型实例数据", "model-instance", "update"},
		{"model-instance:delete", "删除模型数据", "删除模型实例数据", "model-instance", "delete"},
		{"model-instance:export", "导出模型数据", "导出模型实例数据到Excel", "model-instance", "export"},
		{"model-instance:export-template", "导出导入模版", "导出模型数据导入Excel模版", "model-instance", "export-template"},
		{"model-instance:import", "导入模型数据", "从Excel文件导入模型实例数据", "model-instance", "import"},
		{PermInstanceReadAll, "查看全部模型数据", "查看模型数据时不受「数据范围策略/实例授权」限制，可看到全部实例；不含平台管理能力", "model-instance", "read-all"},
		{"instance-changes:read", "查看变更审计", "查看模型实例的创建/修改/删除变更记录（变更审计页面）", "instance-changes", "read"},
		{"instance-changes:delete", "删除变更审计", "批量删除模型实例的变更审计记录", "instance-changes", "delete"},
		{"vc:read", "查看VC数据", "查看VC管理中的实例、详情与告警", "vc", "read"},
		{"vc:create", "新增VC数据", "在VC管理中新建实例数据", "vc", "create"},
		{"vc:update", "编辑VC数据", "在VC管理中编辑修改实例数据", "vc", "update"},
		{"vc:delete", "删除VC数据", "在VC管理中删除或批量删除实例数据", "vc", "delete"},
		{"vc:export", "导出VC数据", "导出VC管理中的数据到Excel", "vc", "export"},
		{"vc:relation", "VC关联管理", "管理VC实例间的关联关系", "vc", "relation"},
		{"vc:alert", "VC告警配置", "配置并查看VC实例的字段告警", "vc", "alert"},
		{"vc:config", "VC页面配置", "配置VC管理页面的模型与显示字段", "vc", "config"},
		{"script:create", "创建脚本", "创建新的工具脚本", "script", "create"},
		{"script:read", "查看脚本", "查看脚本详情和代码", "script", "read"},
		{"script:update", "更新脚本", "编辑修改脚本", "script", "update"},
		{"script:delete", "删除脚本", "删除工具脚本", "script", "delete"},
		{PermScriptReadAll, "跨归属查看工具", "查看/导出他人创建的脚本详情与代码；未勾选时只能查看自己的与内置工具", "script", "read-all"},
		{PermScriptUpdateAll, "跨归属编辑工具", "编辑他人创建的脚本（含内容、三方依赖、调试状态、隐藏开关）；未勾选时只能编辑自己创建的脚本", "script", "update-all"},
		{PermScriptDeleteAll, "跨归属删除工具", "删除他人创建的脚本；未勾选时只能删除自己创建的脚本", "script", "delete-all"},
		{"script:ai-generate", "AI生成脚本", "使用AI一键生成脚本", "script", "ai-generate"},
		{"password:read", "查看密码", "查看密码管理中的密码名称（不返回密码明文）", "password", "read"},
		{"password:create", "新建密码", "在密码管理中新建密码", "password", "create"},
		{"password:update", "更新密码", "修改密码管理中的密码名称或密码内容", "password", "update"},
		{"password:delete", "删除密码", "删除密码管理中的密码", "password", "delete"},
		{"task:create", "创建任务", "创建定时任务", "task", "create"},
		{"task:read", "查看任务", "查看任务详情", "task", "read"},
		{"task:update", "更新任务", "编辑修改任务", "task", "update"},
		{"task:delete", "删除任务", "删除定时任务", "task", "delete"},
		{"task:execute", "执行任务", "手动触发任务执行", "task", "execute"},
		{"platform-feature:read", "查看功能配置", "查看平台功能配置项", "platform-feature", "read"},
		{PermPlatformAdmin, "平台管理员", "跨归属编辑/删除任意模型与工具、查看全部模型数据、进入管理员默认访问项，等价于旧意义上的超级管理员", "platform", "admin"},
		{"platform-feature:update", "更新功能配置", "修改平台功能配置项", "platform-feature", "update"},
		{"system-config:read", "查看系统配置", "在配置管理页面查看 THINK_MODEL、登录页品牌、通知方式等系统配置", "system-config", "read"},
		{"system-config:update", "维护系统配置", "在配置管理页面修改或恢复配置文件级别的系统配置", "system-config", "update"},
		{"permission:manage", "权限管理", "管理用户角色和权限", "permission", "manage"},
		{"user:manage", "用户管理", "管理用户账号", "user", "manage"},
		{"linxi-chat:use", "会话与消息管理", "使用CMDB助手界面，管理会话列表及历史消息", "linxi-chat", "use"},
		{"chat:use", "AI对话生成", "调用底层大模型进行流式对话生成（CMDB助手发消息回复必备）", "linxi-chat", "use"},
		{"assistant-chat:use", "使用AI智能助手", "使用AI智能助手进行数据查询对话", "assistant-chat", "use"},
		{"inspection:use", "使用AI巡检", "对主机执行AI巡检", "inspection", "use"},
		{"inspection-center:read", "查看巡检中心", "查看巡检中心的任务和报告", "inspection-center", "read"},
		{"inspection-center:create", "创建巡检任务", "创建巡检任务和模板", "inspection-center", "create"},
		{"inspection-center:update", "更新巡检任务", "编辑修改巡检任务和模板", "inspection-center", "update"},
		{"inspection-center:delete", "删除巡检任务", "删除巡检任务和模板", "inspection-center", "delete"},
		{"inspection-center:execute", "执行巡检", "手动执行巡检任务", "inspection-center", "execute"},
		{"inspection-center:schedule", "管理定时任务", "开启/关闭巡检任务周期执行", "inspection-center", "schedule"},
		{"command-blacklist:read", "查看命令黑名单", "查看AI SSH命令黑名单", "command-blacklist", "read"},
		{"command-blacklist:update", "编辑命令黑名单", "编辑AI SSH命令黑名单", "command-blacklist", "update"},
		{"ai-graph:read", "查看模型圈子", "查看模型圈子", "ai-graph", "read"},
		{"ai-graph:update", "管理模型圈子", "创建/编辑/删除模型圈子", "ai-graph", "update"},
		{"home:read", "查看首页", "访问首页并进行全局数据查询", "home", "read"},
		{"dashboard:read", "查看工作看板", "查看工作看板首页数据", "dashboard", "read"},
		{"data-validity:read", "查看数据有效性", "查看数据有效性规则和检查结果", "data-validity", "read"},
		{"data-validity:update", "管理数据有效性", "创建/编辑/删除/执行数据有效性规则", "data-validity", "update"},
		{"api-docs:read", "查看API文档", "查看API接口文档", "api-docs", "read"},
		{"ssh-history:read", "查看SSH执行历史", "查看SSH命令执行历史记录", "ssh-history", "read"},
		{"ssh-history:create", "记录SSH执行历史", "记录SSH命令执行历史", "ssh-history", "create"},
		{"task-history:delete", "删除任务历史", "批量删除任务历史中的巡检、SSH、CMDB入库、定时任务执行记录", "task-history", "delete"},
		{"script-debug:read", "查看调试历史", "查看工具库脚本调试历史", "script-debug", "read"},
		{"script-debug:execute", "执行调试", "执行工具库脚本调试", "script-debug", "execute"},
		{"script-debug:delete", "删除调试历史", "删除工具库调试历史中的本地、远程、Agent调试记录", "script-debug", "delete"},
		{"scheduler:read", "查看调度器", "查看定时任务调度器状态", "scheduler", "read"},
		{"scheduler:execute", "触发调度", "手动触发定时任务调度", "scheduler", "execute"},
		{"command-suggest:use", "使用命令建议", "使用AI命令补全建议功能", "command-suggest", "use"},
		{"notification-config:read", "查看通知配置", "查看通知渠道配置", "notification-config", "read"},
		{"notification-config:update", "管理通知配置", "创建/编辑/删除通知渠道配置", "notification-config", "update"},
		{"orchestration:create", "创建工作流", "创建工具编排工作流", "orchestration", "create"},
		{"orchestration:read", "查看工作流", "查看工具编排工作流", "orchestration", "read"},
		{"orchestration:update", "更新工作流", "编辑更新工具编排工作流", "orchestration", "update"},
		{"orchestration:delete", "删除工作流", "删除工具编排工作流", "orchestration", "delete"},
		{"orchestration:execute", "执行工作流", "执行工具编排工作流", "orchestration", "execute"},
		{"alert-management:read", "查看告警管理", "查看告警管理和监控项", "alert-management", "read"},
		{"alert-management:create", "创建监控项", "创建告警监控项", "alert-management", "create"},
		{"alert-management:update", "更新监控项", "编辑修改告警监控项", "alert-management", "update"},
		{"alert-management:delete", "删除监控项", "删除告警监控项", "alert-management", "delete"},
		{"asset-discovery:read", "查看资产发现", "查看资产发现列表和详情", "asset-discovery", "read"},
		{"asset-discovery:create", "创建资产发现", "创建资产发现分类", "asset-discovery", "create"},
		{"asset-discovery:update", "更新资产发现", "编辑修改资产发现分类", "asset-discovery", "update"},
		{"asset-discovery:delete", "删除资产发现", "删除资产发现分类", "asset-discovery", "delete"},
		{"asset-discovery:schedule", "管理定时任务", "开启/关闭资产发现周期执行", "asset-discovery", "schedule"},
		{"asset-discovery:execute", "执行资产发现", "执行资产发现任务", "asset-discovery", "execute"},
		{"inspection-center:create-strategy", "新建策略", "使用模版创建巡检策略", "inspection-center", "create-strategy"},
		{"inspection-center:create-template", "新建模版", "创建自定义巡检模版", "inspection-center", "create-template"},
		{"inspection-center:view-template", "查看模版", "查看巡检套件模版详情", "inspection-center", "view-template"},
		{"inspection-center:save-template", "保存模版", "保存编辑巡检模版", "inspection-center", "save-template"},
		{"inspection-center:configure-suite", "配置套件", "配置巡检套件工具脚本", "inspection-center", "configure-suite"},
		{"inspection-center:edit-suite", "编辑套件", "编辑巡检套件", "inspection-center", "edit-suite"},
		{"inspection-center:delete-suite", "删除套件", "删除巡检套件", "inspection-center", "delete-suite"},
		{"inspection-center:delete-template", "删除模版", "删除自定义巡检模版", "inspection-center", "delete-template"},
		{"inspection-center:analyze", "AI分析", "开启巡检结果AI分析", "inspection-center", "analyze"},
		{"inspection-center:suggest", "AI修复建议", "开启巡检结果AI修复建议", "inspection-center", "suggest"},
		{"inspection-center:download-report", "报告下载", "下载巡检报告(HTML/Word/PDF)", "inspection-center", "download-report"},
		{"product-docs:read", "查看Markdown文档", "查看Markdown文档列表和内容", "product-docs", "read"},
		{"product-docs:create", "创建Markdown文档", "创建新的Markdown文档", "product-docs", "create"},
		{"product-docs:update", "更新Markdown文档", "编辑修改Markdown文档", "product-docs", "update"},
		{"product-docs:delete", "删除Markdown文档", "删除Markdown文档", "product-docs", "delete"},
		{"product-docs:share", "分享Markdown文档", "生成Markdown文档分享链接", "product-docs", "share"},
		{"module-management:read", "查看功能模块", "查看功能模块列表和分组", "module-management", "read"},
		{"module-management:toggle", "模块开启/关闭", "开启或关闭功能模块的显示状态", "module-management", "toggle"},
		{"module-management:create-group", "新建模块组", "创建新的功能模块分组", "module-management", "create-group"},
		{"module-management:edit-group", "编辑模块组", "编辑修改功能模块分组", "module-management", "edit-group"},
		{"module-management:delete-group", "删除模块组", "删除功能模块分组", "module-management", "delete-group"},
		{"module-management:manage-users", "管理模块组用户", "管理功能模块组的用户绑定", "module-management", "manage-users"},
		{"module-management:manage-user-groups", "管理模块组用户组", "管理功能模块组的用户组绑定", "module-management", "manage-user-groups"},
		{"module-management:default-access", "配置新用户默认访问项", "配置新用户第一次登录时默认可见的功能模块", "module-management", "default-access"},
		{"module-management:admin-default-access", "配置管理员默认访问项", "配置未绑定模块组的平台管理员（持有 platform:admin 权限点）默认可见的功能模块", "module-management", "admin-default-access"},
		{"nav-management:read", "查看导航栏分类", "查看导航栏分类和模块配置", "nav-management", "read"},
		{"nav-management:create", "新建导航栏分类", "创建新的导航栏分类", "nav-management", "create"},
		{"nav-management:update", "编辑导航栏分类", "编辑修改导航栏分类", "nav-management", "update"},
		{"nav-management:delete", "删除导航栏分类", "删除导航栏分类", "nav-management", "delete"},
		{"surveillance:read", "查看监控管理", "查看监控管理列表和详情", "surveillance", "read"},
		{"host-monitor:read", "查看设备监控", "查看设备监控列表和详情", "host-monitor", "read"},
		{"host-monitor:create", "创建设备监控", "创建设备监控任务", "host-monitor", "create"},
		{"host-monitor:update", "更新设备监控", "编辑修改设备监控任务", "host-monitor", "update"},
		{"host-monitor:delete", "删除设备监控", "删除设备监控任务", "host-monitor", "delete"},
		{"probe-policy:read", "查看策略管理", "查看策略管理列表和详情", "probe-policy", "read"},
		{"probe-policy:create", "创建策略", "创建策略管理规则", "probe-policy", "create"},
		{"probe-policy:update", "更新策略", "编辑修改策略管理规则", "probe-policy", "update"},
		{"probe-policy:delete", "删除策略", "删除策略管理规则", "probe-policy", "delete"},
		{"probe-policy:execute", "执行策略", "手动执行策略管理规则", "probe-policy", "execute"},
		{"web-probe:read", "查看网页拨测", "查看网页拨测列表和详情", "web-probe", "read"},
		{"web-probe:create", "创建拨测", "创建网页拨测任务", "web-probe", "create"},
		{"web-probe:update", "更新拨测", "编辑修改网页拨测任务", "web-probe", "update"},
		{"web-probe:delete", "删除拨测", "删除网页拨测任务", "web-probe", "delete"},
		{"web-probe:execute", "执行拨测", "手动执行网页拨测任务", "web-probe", "execute"},
		{"metric-rules:read", "查看指标告警", "查看指标告警规则列表和详情", "metric-rules", "read"},
		{"metric-rules:create", "创建指标规则", "创建指标告警规则", "metric-rules", "create"},
		{"metric-rules:update", "更新指标规则", "编辑修改指标告警规则", "metric-rules", "update"},
		{"metric-rules:delete", "删除指标规则", "删除指标告警规则", "metric-rules", "delete"},
		{"metric-rules:execute", "执行指标检测", "手动执行指标告警检测", "metric-rules", "execute"},
		{"idc:read", "查看机房管理", "查看数据中心、机柜、物理机列表及统计", "idc", "read"},
		{"idc:create", "创建机房管理", "创建数据中心、机柜、物理机", "idc", "create"},
		{"idc:update", "更新机房管理", "更新数据中心、机柜、物理机", "idc", "update"},
		{"idc:delete", "删除机房管理", "删除数据中心、机柜、物理机", "idc", "delete"},
		{"idc:export", "导出导入模板", "导出机房管理Excel导入模板", "idc", "export"},
		{"idc:view-3d", "查看3D视图", "查看机房管理3D视图", "idc", "view-3d"},
		{"internal-message:read", "查看站内信", "查看站内信列表", "internal-message", "read"},
		{"internal-message:create", "创建站内信", "创建新的站内信消息", "internal-message", "create"},
		{"internal-message:update", "更新站内信", "编辑/激活/停用站内信", "internal-message", "update"},
		{"internal-message:delete", "删除站内信", "删除站内信消息", "internal-message", "delete"},
		{"approval:read", "查看入库审批", "查看入库审批记录列表和详情", "approval", "read"},
		{"approval:update", "编辑审批数据", "编辑待审批的数据内容", "approval", "update"},
		{"approval:approve", "审批通过", "审批通过数据入库", "approval", "approve"},
		{"approval:delete", "删除审批记录", "删除入库审批记录", "approval", "delete"},
		{"notification:read", "查看审批通知", "查看审批相关通知", "notification", "read"},
		{"notification:mark-read", "标记通知已读", "标记审批通知为已读", "notification", "mark-read"},
		{"agent:read", "查看Agent", "查看Agent管理列表和详情", "agent", "read"},
		{"agent:update", "更新Agent", "编辑修改Agent信息", "agent", "update"},
		{"agent:delete", "删除Agent", "删除Agent记录", "agent", "delete"},
		{"agent:exec", "执行Agent命令", "远程执行Agent命令", "agent", "exec"},
		{"ops-workorder:read", "查看运维工单", "查看运维工单分类与工单内容", "ops-workorder", "read"},
		{"ops-workorder:create", "提交运维工单", "提交防火墙策略路由操作申请、撤回自己的待审批工单", "ops-workorder", "create"},
		{"ops-workorder:approve", "审批运维工单", "审批通过/驳回运维工单、重试执行、测试飞书通知", "ops-workorder", "approve"},
	}

	// Clean up stale asset-discovery entries that were moved to inspection-center
	staleAssetDiscoveryCodes := []string{
		"asset-discovery:create-strategy",
		"asset-discovery:create-template",
		"asset-discovery:view-template",
		"asset-discovery:save-template",
		"asset-discovery:configure-suite",
		"asset-discovery:edit-suite",
		"asset-discovery:delete-suite",
	}
	for _, code := range staleAssetDiscoveryCodes {
		DB.Exec(`DELETE FROM permissions WHERE code=$1`, code)
	}

	// Clean up stale platform-config permissions (系统配置 feature removed)
	stalePlatformConfigCodes := []string{
		"platform-config:read",
		"platform-config:update",
		"model-usage:read",
		"model-usage:record",
	}
	for _, code := range stalePlatformConfigCodes {
		DB.Exec(`DELETE FROM permissions WHERE code=$1`, code)
	}

	for _, p := range defaultPerms {
		id := uuid.New().String()
		DB.Exec(`INSERT INTO permissions (id, code, name, description, resource_type, action, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (code) DO UPDATE SET name=EXCLUDED.name, description=EXCLUDED.description`,
			id, p.Code, p.Name, p.Description, p.ResourceType, p.Action, now)
	}

	// Generic cleanup: remove any permissions not defined in defaultPerms (keeps DB in sync
	// with the schema when permission points are removed).
	validCodes := make(map[string]bool, len(defaultPerms))
	for _, p := range defaultPerms {
		validCodes[p.Code] = true
	}
	rows, err := DB.Query(`SELECT code FROM permissions`)
	if err == nil {
		defer rows.Close()
		var stale []string
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err != nil {
				continue
			}
			if !validCodes[code] {
				stale = append(stale, code)
			}
		}
		for _, code := range stale {
			DB.Exec(`DELETE FROM permissions WHERE code=$1`, code)
		}
	}
}

func SeedAdminRole() {
	now := time.Now().UTC().Format(time.RFC3339)

	// Create admin role if not exists
	var adminRoleID string
	err := DB.QueryRow(`SELECT id FROM roles WHERE name='管理员'`).Scan(&adminRoleID)
	if err != nil {
		adminRoleID = uuid.New().String()
		DB.Exec(`INSERT INTO roles (id, name, description, is_system, created_at, updated_at) VALUES ($1,$2,$3,true,$4,$5)`,
			adminRoleID, "管理员", "系统管理员，拥有所有权限", now, now)
	}

	// Always assign all permissions to admin role
	rows, _ := DB.Query(`SELECT id FROM permissions`)
	if rows != nil {
		defer rows.Close()
		for rows.Next() {
			var permID string
			rows.Scan(&permID)
			DB.Exec(`INSERT INTO role_permissions (role_id, permission_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, adminRoleID, permID)
		}
	}

	// Create viewer role if not exists
	var viewerRoleID string
	err = DB.QueryRow(`SELECT id FROM roles WHERE name='只读用户'`).Scan(&viewerRoleID)
	if err != nil {
		viewerRoleID = uuid.New().String()
		DB.Exec(`INSERT INTO roles (id, name, description, is_system, created_at, updated_at) VALUES ($1,$2,$3,true,$4,$5)`,
			viewerRoleID, "只读用户", "只读权限，只能查看数据", now, now)

		readPerms := []string{"home:read", "host:read", "model:read", "model-instance:read", "instance-changes:read", "script:read", "task:read", "platform-feature:read", "idc:read", "idc:export", "idc:view-3d"}
		for _, code := range readPerms {
			var pid string
			DB.QueryRow(`SELECT id FROM permissions WHERE code=$1`, code).Scan(&pid)
			if pid != "" {
				DB.Exec(`INSERT INTO role_permissions (role_id, permission_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, viewerRoleID, pid)
			}
		}
	}

	// Assign admin role to admin user
	var adminID string
	DB.QueryRow(`SELECT id FROM users WHERE username='admin'`).Scan(&adminID)
	if adminID != "" {
		DB.Exec(`INSERT INTO user_roles (user_id, role_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, adminID, adminRoleID)
	}

	// Create default user role if not exists (with view-module + view-nav perms)
	ensureDefaultUserRole(now)

	// Create the 方舟(ARK) default user role if not exists (granted on first
	// successful 方舟 login). Existing role permissions are left untouched so
	// administrator edits are preserved.
	ensureArkDefaultUserRole(now)
}

// defaultUserRoleName is the role automatically assigned to newly created users.
const defaultUserRoleName = "默认用户"

// defaultUserRolePerms are the minimal permissions a new user needs to see
// the left navigation sidebar.
var defaultUserRolePerms = []string{"module-management:read", "nav-management:read"}

// arkDefaultUserRoleName is the role automatically granted to 方舟(ARK)登录用户,
// 在其"首次登录成功"时生效。
const arkDefaultUserRoleName = "方舟默认用户"

// arkDefaultUserRolePerms are the permissions a 方舟(ARK)登录用户 gets on first
// successful login: 首页 / 工作看板 / 查询助手 / 模型配置 / 模型数据 的查看(使用)权限,
// 加上左侧导航渲染所需的 module-management:read 与 nav-management:read。
var arkDefaultUserRolePerms = []string{
	"home:read",              // 首页
	"dashboard:read",         // 工作看板
	"assistant-chat:use",     // 查询助手（AI智能助手）
	"model:read",             // 模型配置
	"model-instance:read",    // 模型数据
	"module-management:read", // 功能模块管理（左侧导航渲染所需）
	"nav-management:read",    // 导航栏管理（左侧导航渲染所需）
}

// ensureSystemRoleWithPerms creates the system role (if missing) and makes sure
// the given permission codes are attached to it. Returns the role id.
func ensureSystemRoleWithPerms(name, description string, perms []string, now string) string {
	var roleID string
	err := DB.QueryRow(`SELECT id FROM roles WHERE name=$1`, name).Scan(&roleID)
	if err != nil {
		roleID = uuid.New().String()
		DB.Exec(`INSERT INTO roles (id, name, description, is_system, created_at, updated_at) VALUES ($1,$2,$3,true,$4,$5)`,
			roleID, name, description, now, now)
	}
	for _, code := range perms {
		var pid string
		DB.QueryRow(`SELECT id FROM permissions WHERE code=$1`, code).Scan(&pid)
		if pid == "" {
			pid = uuid.New().String()
			DB.Exec(`INSERT INTO permissions (id, code, name, resource_type, action, created_at) VALUES ($1,$2,$3,$4,$5,$6)`,
				pid, code, code, strings.SplitN(code, ":", 2)[0], strings.SplitN(code, ":", 2)[1], now)
		}
		DB.Exec(`INSERT INTO role_permissions (role_id, permission_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, roleID, pid)
	}
	return roleID
}

// ensureDefaultUserRole creates the "默认用户" role (if missing) and attaches
// the default view permissions it needs.
func ensureDefaultUserRole(now string) {
	ensureSystemRoleWithPerms(defaultUserRoleName,
		"系统默认角色，新建用户自动拥有。包含查看功能模块与导航栏分类权限",
		defaultUserRolePerms, now)
}

// ensureArkDefaultUserRole returns the id of the "方舟默认用户" role, creating it
// (with its default permissions) when it does not exist yet.
//
// 已存在的角色不会被改写，管理员在"角色管理"里对该角色权限的调整始终有效。
func ensureArkDefaultUserRole(now string) string {
	var roleID string
	if err := DB.QueryRow(`SELECT id FROM roles WHERE name=$1`, arkDefaultUserRoleName).Scan(&roleID); err == nil && roleID != "" {
		return roleID
	}
	return ensureSystemRoleWithPerms(arkDefaultUserRoleName,
		"系统默认角色，方舟(ARK)登录用户首次登录成功时自动拥有。包含首页、工作看板、查询助手、模型配置、模型数据的查看(使用)权限",
		arkDefaultUserRolePerms, now)
}

// AssignDefaultUserRole grants the newly created user the default role so the
// left navigation sidebar renders (查看功能模块 / 查看导航栏分类).
func AssignDefaultUserRole(userID string) {
	var roleID string
	err := DB.QueryRow(`SELECT id FROM roles WHERE name=$1`, defaultUserRoleName).Scan(&roleID)
	if err != nil {
		ensureDefaultUserRole(time.Now().UTC().Format(time.RFC3339))
		DB.QueryRow(`SELECT id FROM roles WHERE name=$1`, defaultUserRoleName).Scan(&roleID)
	}
	if roleID != "" {
		DB.Exec(`INSERT INTO user_roles (user_id, role_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, userID, roleID)
	}
}

// AssignArkDefaultUserRole grants the 方舟 default role (首页 / 工作看板 / 查询助手 /
// 模型配置 / 模型数据 等查看与使用权限) to the given user.
func AssignArkDefaultUserRole(userID string) string {
	roleID := ensureArkDefaultUserRole(time.Now().UTC().Format(time.RFC3339))
	if roleID != "" {
		DB.Exec(`INSERT INTO user_roles (user_id, role_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, userID, roleID)
	}
	return roleID
}

// ResolveInstanceTitle 根据模型字段定义（必填/唯一优先级）从实例数据中提取展示用名称。
// 优先级：唯一字段 > 必填字段 > 常用标识字段 > 第一个非空普通字段。
func ResolveInstanceTitle(fieldsRaw json.RawMessage, dataMap map[string]any) string {
	type fieldDef struct {
		Name     string `json:"name"`
		Label    string `json:"label"`
		Type     string `json:"type"`
		Required bool   `json:"required"`
		Unique   bool   `json:"unique"`
	}
	var defs []fieldDef
	if len(fieldsRaw) > 0 {
		json.Unmarshal(fieldsRaw, &defs)
	}
	value := func(f fieldDef) string {
		v, ok := dataMap[f.Name]
		if !ok || v == nil {
			return ""
		}
		s := fmt.Sprintf("%v", v)
		s = strings.TrimSpace(s)
		if s == "" || strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
			return ""
		}
		return s
	}
	// 1. 唯一字段
	var uniq, req []string
	for _, f := range defs {
		if f.Unique && f.Required {
			uniq = append(uniq, value(f))
		}
	}
	if u := firstNonEmpty(uniq); u != "" {
		return u
	}
	// 2. 必填字段
	for _, f := range defs {
		if f.Required {
			if v := value(f); v != "" {
				req = append(req, v)
			}
		}
	}
	if r := firstNonEmpty(req); r != "" {
		return r
	}
	// 3. 常用标识字段
	for _, candidateKey := range []string{"name", "hostname", "ip", "title", "code", "device_name", "instance_name"} {
		if val, ok := dataMap[candidateKey]; ok {
			if s := strings.TrimSpace(fmt.Sprintf("%v", val)); s != "" && !strings.HasPrefix(s, "{") && !strings.HasPrefix(s, "[") {
				return s
			}
		}
	}
	// 4. 第一个非空普通字段
	for _, v := range dataMap {
		if s := strings.TrimSpace(fmt.Sprintf("%v", v)); s != "" && !strings.HasPrefix(s, "{") && !strings.HasPrefix(s, "[") {
			return s
		}
	}
	return ""
}

func firstNonEmpty(list []string) string {
	for _, s := range list {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
