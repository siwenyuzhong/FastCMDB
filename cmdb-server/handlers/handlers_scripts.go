package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// BuiltinInspectionCategory 内置巡检工具的固定分类：该分类下 user_id='system' 的脚本
// 只允许修改「是否隐藏脚本」，其余字段由内置脚本文件在每次启动时同步，不允许平台侧改写。
const BuiltinInspectionCategory = "巡检工具"

type Script struct {
	ID           string `json:"id"`
	UserID       string `json:"user_id"`
	Username     string `json:"username"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	Content      string `json:"content"`
	Description  string `json:"description"`
	Category     string `json:"category"`
	InputParams  string `json:"input_params"`
	OutputParams string `json:"output_params"`
	DebugStatus  string `json:"debug_status"`
	IsHidden     bool   `json:"is_hidden"`
	Deps         string `json:"deps"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// @Summary      列出脚本
// @Description  列出当前用户的所有脚本（默认排除隐藏脚本，使用show_hidden=true可包含隐藏脚本）
// @Tags         脚本
// @Produce      json
// @Param        page        query  int    false  "Page number (default 1)"
// @Param        per_page    query  int    false  "Items per page (default 20, max 200)"
// @Param        show_hidden query  string false  "If true, include hidden scripts"
// @Success      200  {object}  PaginatedResponse
// @Failure      500  {object}  map[string]string
// @Router       /scripts [get]
func ListScripts(w http.ResponseWriter, r *http.Request) {
	page, perPage := ParsePaginationUnlimited(r)
	showHidden := r.URL.Query().Get("show_hidden") == "true"
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var total int
	where := "WHERE s.is_hidden = FALSE"
	if showHidden {
		where = "WHERE s.is_hidden = TRUE"
	}
	err := DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM scripts s `+where).Scan(&total)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	q := `SELECT s.id, s.user_id, COALESCE(u.username, ''), s.name, s.type, s.content, s.description, s.category, COALESCE(s.input_params,'[]'), COALESCE(s.output_params,'[]'), s.debug_status, s.is_hidden, COALESCE(s.deps,'[]'), s.created_at, s.updated_at FROM scripts s LEFT JOIN users u ON s.user_id = u.id ` + where + ` ORDER BY s.updated_at DESC LIMIT $1 OFFSET $2`
	rows, err := DB.QueryContext(ctx, q, perPage, (page-1)*perPage)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var result []Script
	for rows.Next() {
		var s Script
		if err := rows.Scan(&s.ID, &s.UserID, &s.Username, &s.Name, &s.Type, &s.Content, &s.Description, &s.Category, &s.InputParams, &s.OutputParams, &s.DebugStatus, &s.IsHidden, &s.Deps, &s.CreatedAt, &s.UpdatedAt); err != nil {
			continue
		}
		result = append(result, s)
	}
	if result == nil {
		result = []Script{}
	}
	JsonPaginated(w, result, total, page, perPage)
}

// @Summary      获取脚本
// @Description  根据ID获取单个脚本
// @Tags         脚本
// @Produce      json
// @Param        id   path      string  true  "Script ID"
// @Success      200  {object}  Script
// @Failure      404  {object}  map[string]string
// @Router       /scripts/{id} [get]
func GetScript(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	var s Script
	var err error
	// 能否读他人创建的脚本：只看权限（script:read-all 或对该脚本的资源级授权），不看用户名/角色名。
	if CanManageOthersResource(r.Context(), userID, "script", "script:read", PermScriptReadAll, id) {
		err = DB.QueryRowContext(r.Context(), `SELECT s.id, s.user_id, COALESCE(u.username, ''), s.name, s.type, s.content, s.description, s.category, COALESCE(s.input_params,'[]'), COALESCE(s.output_params,'[]'), s.debug_status, s.is_hidden, COALESCE(s.deps,'[]'), s.created_at, s.updated_at FROM scripts s LEFT JOIN users u ON s.user_id = u.id WHERE s.id=$1`, id).Scan(&s.ID, &s.UserID, &s.Username, &s.Name, &s.Type, &s.Content, &s.Description, &s.Category, &s.InputParams, &s.OutputParams, &s.DebugStatus, &s.IsHidden, &s.Deps, &s.CreatedAt, &s.UpdatedAt)
	} else {
		// 内置资产（user_id='system'）与列表页一致，允许所有有 script:read 权限的用户查看，
		// 否则无法打开内置巡检工具的详情页去切换「是否隐藏脚本」。
		err = DB.QueryRowContext(r.Context(), `SELECT s.id, s.user_id, COALESCE(u.username, ''), s.name, s.type, s.content, s.description, s.category, COALESCE(s.input_params,'[]'), COALESCE(s.output_params,'[]'), s.debug_status, s.is_hidden, COALESCE(s.deps,'[]'), s.created_at, s.updated_at FROM scripts s LEFT JOIN users u ON s.user_id = u.id WHERE s.id=$1 AND (s.user_id=$2 OR s.user_id='system')`, id, userID).Scan(&s.ID, &s.UserID, &s.Username, &s.Name, &s.Type, &s.Content, &s.Description, &s.Category, &s.InputParams, &s.OutputParams, &s.DebugStatus, &s.IsHidden, &s.Deps, &s.CreatedAt, &s.UpdatedAt)
	}
	if err != nil {
		JsonError(w, "not found", 404)
		return
	}
	JsonOK(w, s)
}

// @Summary      创建脚本
// @Description  创建新脚本
// @Tags         脚本
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Script payload (name, type, content, description)"
// @Success      200   {object}  Script
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /scripts [post]
func CreateScript(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		Name         string `json:"name"`
		Type         string `json:"type"`
		Content      string `json:"content"`
		Description  string `json:"description"`
		Category     string `json:"category"`
		InputParams  string `json:"input_params"`
		OutputParams string `json:"output_params"`
		IsHidden     bool   `json:"is_hidden"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		JsonError(w, "name required", 400)
		return
	}
	if body.Type == "" {
		body.Type = "python"
	}
	if body.Category == "" {
		body.Category = "工具"
	}
	if body.InputParams == "" {
		body.InputParams = "[]"
	}
	if body.OutputParams == "" {
		body.OutputParams = "[]"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	id := uuid.New().String()
	_, err := DB.ExecContext(r.Context(), `INSERT INTO scripts (id, user_id, name, type, content, description, category, input_params, output_params, debug_status, is_hidden, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'未通过',$10,$11,$12)`,
		id, userID, body.Name, body.Type, body.Content, body.Description, body.Category, body.InputParams, body.OutputParams, body.IsHidden, now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, Script{ID: id, UserID: userID, Name: body.Name, Type: body.Type, Content: body.Content, Description: body.Description, Category: body.Category, InputParams: body.InputParams, OutputParams: body.OutputParams, DebugStatus: "未通过", IsHidden: body.IsHidden, Deps: "[]", CreatedAt: now, UpdatedAt: now})
}

// @Summary      更新脚本
// @Description  更新脚本的字段
// @Tags         脚本
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Script ID"
// @Param        body  body      object  true  "Fields to update (name, type, content, description)"
// @Success      200   {object}  Script
// @Failure      400   {object}  map[string]string
// @Failure      404   {object}  map[string]string
// @Router       /scripts/{id} [put]
func UpdateScript(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	var body struct {
		Name         *string `json:"name"`
		Type         *string `json:"type"`
		Content      *string `json:"content"`
		Description  *string `json:"description"`
		Category     *string `json:"category"`
		InputParams  *string `json:"input_params"`
		OutputParams *string `json:"output_params"`
		IsHidden     *bool   `json:"is_hidden"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Name != nil && *body.Name == "" {
		JsonError(w, "name required", 400)
		return
	}
	// 内置巡检工具（user_id=system 且分类=巡检工具）允许平台侧修改「是否隐藏脚本」，其余字段仍锁定；
	// 内容每次服务启动都会由内置脚本文件同步覆盖，因此放开内容编辑没有意义。
	var owner, ownerCategory string
	if err := DB.QueryRowContext(r.Context(), `SELECT user_id, COALESCE(category,'') FROM scripts WHERE id=$1`, id).Scan(&owner, &ownerCategory); err != nil {
		JsonError(w, "not found", 404)
		return
	}
	// 跨归属编辑判定（只看权限：script:update-all 或对该脚本的资源级授权）；
	// 内置工具与「改他人脚本」两条拦截都复用它，避免同一请求重复查权限。
	// 自己的脚本直接放行（内置 system 资产仍走权限判定，与历史行为一致），不必再查一遍授权表。
	canManageScript := (owner != "system" && owner == userID) || CanManageOthersResource(r.Context(), userID, "script", "script:update", PermScriptUpdateAll, id)
	hiddenOnly := body.IsHidden != nil && body.Name == nil && body.Type == nil && body.Content == nil &&
		body.Description == nil && body.Category == nil && body.InputParams == nil && body.OutputParams == nil
	// 只有会影响执行结果的字段变更才需要把调试状态打回「未通过」，
	// 否则仅切换隐藏状态就会让内置巡检工具丢失「已通过」标记。
	executionTouched := body.Name != nil || body.Type != nil || body.Content != nil ||
		body.InputParams != nil || body.OutputParams != nil
	builtinInspection := owner == "system" && ownerCategory == BuiltinInspectionCategory
	allowHiddenOnly := builtinInspection && hiddenOnly
	if owner == "system" {
		// 其它内置资产（如用户删除后转移给 system 的脚本）仍只有具备跨归属编辑权限的人可改。
		if !builtinInspection {
			if !canManageScript {
				JsonError(w, "内置工具不可修改（如需维护内置工具请分配「跨归属编辑工具」权限）", 403)
				return
			}
		} else if !hiddenOnly {
			// 内置巡检工具：任何人（含管理员）都只允许切换「是否隐藏脚本」。
			JsonError(w, "内置巡检工具仅支持修改「是否隐藏脚本」", 400)
			return
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var sets []string
	var args []any
	args = append(args, now)
	n := 2
	if body.Name != nil {
		sets = append(sets, fmt.Sprintf("name=$%d", n))
		args = append(args, *body.Name)
		n++
	}
	if body.Type != nil {
		sets = append(sets, fmt.Sprintf("type=$%d", n))
		args = append(args, *body.Type)
		n++
	}
	if body.Content != nil {
		sets = append(sets, fmt.Sprintf("content=$%d", n))
		args = append(args, *body.Content)
		n++
	}
	if body.Description != nil {
		sets = append(sets, fmt.Sprintf("description=$%d", n))
		args = append(args, *body.Description)
		n++
	}
	if body.Category != nil {
		sets = append(sets, fmt.Sprintf("category=$%d", n))
		args = append(args, *body.Category)
		n++
	}
	if body.InputParams != nil {
		sets = append(sets, fmt.Sprintf("input_params=$%d", n))
		args = append(args, *body.InputParams)
		n++
	}
	if body.OutputParams != nil {
		sets = append(sets, fmt.Sprintf("output_params=$%d", n))
		args = append(args, *body.OutputParams)
		n++
	}
	if body.IsHidden != nil {
		sets = append(sets, fmt.Sprintf("is_hidden=$%d", n))
		args = append(args, *body.IsHidden)
		n++
	}
	if len(sets) == 0 {
		JsonError(w, "no fields to update", 400)
		return
	}
	if executionTouched {
		sets = append(sets, fmt.Sprintf("debug_status=$%d", n))
		args = append(args, "未通过")
		n++
	}
	args = append(args, id, userID)
	q := `UPDATE scripts SET updated_at=$1`
	for _, s := range sets {
		q += ", " + s
	}
	// 具备跨归属编辑权限、以及「内置巡检工具仅改隐藏状态」两种场景按 id 更新；其余情况仍限定只能改自己的脚本。
	byIDOnly := canManageScript || allowHiddenOnly
	if byIDOnly {
		q += fmt.Sprintf(` WHERE id=$%d`, n)
		args = args[:len(args)-1]
	} else {
		q += fmt.Sprintf(` WHERE id=$%d AND user_id=$%d`, n, n+1)
	}
	_, err := DB.ExecContext(r.Context(), q, args...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	var sc Script
	if byIDOnly {
		err = DB.QueryRowContext(r.Context(), `SELECT s.id, s.user_id, COALESCE(u.username, ''), s.name, s.type, s.content, s.description, s.category, COALESCE(s.input_params,'[]'), COALESCE(s.output_params,'[]'), s.debug_status, s.is_hidden, COALESCE(s.deps,'[]'), s.created_at, s.updated_at FROM scripts s LEFT JOIN users u ON s.user_id = u.id WHERE s.id=$1`, id).Scan(&sc.ID, &sc.UserID, &sc.Username, &sc.Name, &sc.Type, &sc.Content, &sc.Description, &sc.Category, &sc.InputParams, &sc.OutputParams, &sc.DebugStatus, &sc.IsHidden, &sc.Deps, &sc.CreatedAt, &sc.UpdatedAt)
	} else {
		err = DB.QueryRowContext(r.Context(), `SELECT s.id, s.user_id, COALESCE(u.username, ''), s.name, s.type, s.content, s.description, s.category, COALESCE(s.input_params,'[]'), COALESCE(s.output_params,'[]'), s.debug_status, s.is_hidden, COALESCE(s.deps,'[]'), s.created_at, s.updated_at FROM scripts s LEFT JOIN users u ON s.user_id = u.id WHERE s.id=$1 AND s.user_id=$2`, id, userID).Scan(&sc.ID, &sc.UserID, &sc.Username, &sc.Name, &sc.Type, &sc.Content, &sc.Description, &sc.Category, &sc.InputParams, &sc.OutputParams, &sc.DebugStatus, &sc.IsHidden, &sc.Deps, &sc.CreatedAt, &sc.UpdatedAt)
	}
	if err != nil {
		JsonError(w, "not found", 404)
		return
	}
	JsonOK(w, sc)
}

// @Summary      删除脚本
// @Description  根据ID删除脚本
// @Tags         脚本
// @Produce      json
// @Param        id   path      string  true  "Script ID"
// @Success      200  {object}  map[string]bool
// @Failure      500  {object}  map[string]string
// @Router       /scripts/{id} [delete]
func DeleteScript(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	var err error
	var result sql.Result
	// 能否删他人（含内置 system）创建的脚本：只看权限（script:delete-all 或对该脚本的资源级授权）。
	if CanManageOthersResource(r.Context(), userID, "script", "script:delete", PermScriptDeleteAll, id) {
		result, err = DB.ExecContext(r.Context(), `DELETE FROM scripts WHERE id=$1`, id)
	} else {
		result, err = DB.ExecContext(r.Context(), `DELETE FROM scripts WHERE id=$1 AND user_id=$2`, id, userID)
	}
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		JsonError(w, "未找到该脚本，请检查ID是否正确，或先执行查询脚本列表确认ID", 404)
		return
	}
	JsonOK(w, map[string]bool{"success": true})
}

// @Summary      更新脚本调试状态
// @Description  更新脚本的debug_status（未通过/已通过）
// @Tags         脚本
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Script ID"
// @Param        body  body      object  true  "debug_status (未通过 or 已通过)"
// @Success      200   {object}  Script
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /scripts/{id}/debug-status [patch]
func UpdateScriptDebugStatus(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	var body struct {
		DebugStatus string `json:"debug_status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.DebugStatus != "未通过" && body.DebugStatus != "已通过" {
		JsonError(w, "debug_status must be 未通过 or 已通过", 400)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	// 能否维护他人脚本的调试状态：只看权限（script:update-all 或对该脚本的资源级授权）。
	canManageScript := CanManageOthersResource(r.Context(), userID, "script", "script:update", PermScriptUpdateAll, id)
	if canManageScript {
		_, err := DB.ExecContext(r.Context(), `UPDATE scripts SET debug_status=$1, updated_at=$2 WHERE id=$3`, body.DebugStatus, now, id)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	} else {
		_, err := DB.ExecContext(r.Context(), `UPDATE scripts SET debug_status=$1, updated_at=$2 WHERE id=$3 AND user_id=$4`, body.DebugStatus, now, id, userID)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}
	var s Script
	if canManageScript {
		DB.QueryRowContext(r.Context(), `SELECT s.id, s.user_id, COALESCE(u.username, ''), s.name, s.type, s.content, s.description, s.category, COALESCE(s.input_params,'[]'), COALESCE(s.output_params,'[]'), s.debug_status, s.is_hidden, COALESCE(s.deps,'[]'), s.created_at, s.updated_at FROM scripts s LEFT JOIN users u ON s.user_id = u.id WHERE s.id=$1`, id).Scan(&s.ID, &s.UserID, &s.Username, &s.Name, &s.Type, &s.Content, &s.Description, &s.Category, &s.InputParams, &s.OutputParams, &s.DebugStatus, &s.IsHidden, &s.Deps, &s.CreatedAt, &s.UpdatedAt)
	} else {
		DB.QueryRowContext(r.Context(), `SELECT s.id, s.user_id, COALESCE(u.username, ''), s.name, s.type, s.content, s.description, s.category, COALESCE(s.input_params,'[]'), COALESCE(s.output_params,'[]'), s.debug_status, s.is_hidden, COALESCE(s.deps,'[]'), s.created_at, s.updated_at FROM scripts s LEFT JOIN users u ON s.user_id = u.id WHERE s.id=$1 AND s.user_id=$2`, id, userID).Scan(&s.ID, &s.UserID, &s.Username, &s.Name, &s.Type, &s.Content, &s.Description, &s.Category, &s.InputParams, &s.OutputParams, &s.DebugStatus, &s.IsHidden, &s.Deps, &s.CreatedAt, &s.UpdatedAt)
	}
	JsonOK(w, s)
}
