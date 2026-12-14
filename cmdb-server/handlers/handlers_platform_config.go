package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type PlatformConfigRecord struct {
	ID          string      `json:"id"`
	ConfigKey   string      `json:"config_key"`
	Name        string      `json:"name"`
	Value       interface{} `json:"value"`
	Category    string      `json:"category"`
	Description string      `json:"description"`
	Enabled     bool        `json:"enabled"`
	CreatedAt   string      `json:"created_at"`
	UpdatedAt   string      `json:"updated_at"`
}

func parseConfigValue(raw string) interface{} {
	if raw == "" {
		return ""
	}
	trimmed := strings.TrimSpace(raw)
	if (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
		(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) {
		var parsed interface{}
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
			return parsed
		}
	}
	return raw
}

// @Summary      获取平台配置列表
// @Description  获取所有平台配置
// @Tags         平台配置
// @Produce      json
// @Param        page     query  int  false  "Page number (default 1)"
// @Param        per_page query  int  false  "Items per page (default 20, max 200)"
// @Success      200  {object}  PaginatedResponse
// @Failure      500  {object}  map[string]string
// @Router       /platform-configs [get]
func ListPlatformConfigs(w http.ResponseWriter, r *http.Request) {
	page, perPage := ParsePagination(r)
	var total int
	err := DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM platform_configs`).Scan(&total)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, config_key, name, value, category, description, enabled, created_at, updated_at
		FROM platform_configs ORDER BY category, name LIMIT $1 OFFSET $2`, perPage, (page-1)*perPage)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	userID := GetUserID(r)
	hasBlacklistRead := HasPermission(userID, "command-blacklist:read")

	var configs []PlatformConfigRecord
	for rows.Next() {
		var id, configKey, name, value, category, description, createdAt, updatedAt string
		var enabled bool
		if err := rows.Scan(&id, &configKey, &name, &value, &category, &description, &enabled, &createdAt, &updatedAt); err != nil {
			continue
		}
		// Hide command_blacklist value from users without command-blacklist:read
		if configKey == "command_blacklist" && !hasBlacklistRead {
			value = ""
		}
		configs = append(configs, PlatformConfigRecord{
			ID:          id,
			ConfigKey:   configKey,
			Name:        name,
			Value:       parseConfigValue(value),
			Category:    category,
			Description: description,
			Enabled:     enabled,
			CreatedAt:   createdAt,
			UpdatedAt:   updatedAt,
		})
	}
	if configs == nil {
		configs = []PlatformConfigRecord{}
	}
	JsonPaginated(w, configs, total, page, perPage)
}

// @Summary      获取平台配置详情
// @Description  根据ID获取平台配置
// @Tags         平台配置
// @Produce      json
// @Param        id   path  string  true  "Config ID"
// @Success      200  {object}  PlatformConfigRecord
// @Failure      404  {object}  map[string]string
// @Router       /platform-configs/{id} [get]
func GetPlatformConfig(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var rec struct {
		ID, ConfigKey, Name, Value, Category, Description, CreatedAt, UpdatedAt string
		Enabled                                                                 bool
	}
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, config_key, name, value, category, description, enabled, created_at, updated_at
		FROM platform_configs WHERE id=$1`, id).
		Scan(&rec.ID, &rec.ConfigKey, &rec.Name, &rec.Value, &rec.Category, &rec.Description, &rec.Enabled, &rec.CreatedAt, &rec.UpdatedAt)
	if err != nil {
		JsonError(w, "配置不存在", 404)
		return
	}
	userID := GetUserID(r)
	if rec.ConfigKey == "command_blacklist" && !HasPermission(userID, "command-blacklist:read") {
		rec.Value = ""
	}
	JsonOK(w, PlatformConfigRecord{
		ID:          rec.ID,
		ConfigKey:   rec.ConfigKey,
		Name:        rec.Name,
		Value:       parseConfigValue(rec.Value),
		Category:    rec.Category,
		Description: rec.Description,
		Enabled:     rec.Enabled,
		CreatedAt:   rec.CreatedAt,
		UpdatedAt:   rec.UpdatedAt,
	})
}

// @Summary      根据Key获取平台配置
// @Description  根据配置Key获取平台配置
// @Tags         平台配置
// @Produce      json
// @Param        key  path  string  true  "Config key"
// @Success      200  {object}  PlatformConfigRecord
// @Failure      404  {object}  map[string]string
// @Router       /platform-configs/by-key/{key} [get]
func GetPlatformConfigByKey(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["key"]
	var rec struct {
		ID, ConfigKey, Name, Value, Category, Description, CreatedAt, UpdatedAt string
		Enabled                                                                 bool
	}
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, config_key, name, value, category, description, enabled, created_at, updated_at
		FROM platform_configs WHERE config_key=$1`, key).
		Scan(&rec.ID, &rec.ConfigKey, &rec.Name, &rec.Value, &rec.Category, &rec.Description, &rec.Enabled, &rec.CreatedAt, &rec.UpdatedAt)
	if err != nil {
		JsonError(w, "配置不存在", 404)
		return
	}
	userID := GetUserID(r)
	if rec.ConfigKey == "command_blacklist" && !HasPermission(userID, "command-blacklist:read") {
		rec.Value = ""
	}
	JsonOK(w, PlatformConfigRecord{
		ID:          rec.ID,
		ConfigKey:   rec.ConfigKey,
		Name:        rec.Name,
		Value:       parseConfigValue(rec.Value),
		Category:    rec.Category,
		Description: rec.Description,
		Enabled:     rec.Enabled,
		CreatedAt:   rec.CreatedAt,
		UpdatedAt:   rec.UpdatedAt,
	})
}

// @Summary      获取命令黑名单
// @Description  获取AI SSH命令黑名单
// @Tags         命令黑名单
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Router       /command-blacklist [get]
func GetCommandBlacklist(w http.ResponseWriter, r *http.Request) {
	var value string
	err := DB.QueryRow(`SELECT value FROM platform_configs WHERE config_key='command_blacklist'`).Scan(&value)
	if err != nil {
		JsonOK(w, map[string]any{"value": []string{}})
		return
	}
	JsonOK(w, map[string]any{"value": parseConfigValue(value)})
}

// @Summary      创建平台配置
// @Description  创建新的平台配置
// @Tags         平台配置
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Config data"
// @Success      201   {object}  PlatformConfigRecord
// @Failure      400   {object}  map[string]string
// @Failure      409   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /platform-configs [post]
func CreatePlatformConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConfigKey   string      `json:"config_key"`
		Name        string      `json:"name"`
		Value       interface{} `json:"value"`
		Category    string      `json:"category"`
		Description string      `json:"description"`
		Enabled     bool        `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.ConfigKey == "" {
		JsonError(w, "config_key 必填", 400)
		return
	}
	userID := GetUserID(r)
	if body.ConfigKey == "command_blacklist" && !HasPermission(userID, "command-blacklist:update") {
		JsonError(w, "无权限操作命令黑名单", 403)
		return
	}

	// Check uniqueness
	var exists int
	DB.QueryRowContext(r.Context(), `SELECT 1 FROM platform_configs WHERE config_key=$1`, body.ConfigKey).Scan(&exists)
	if exists != 0 {
		JsonError(w, "配置 key 已存在", 409)
		return
	}

	var valueStr string
	if body.Value != nil {
		switch v := body.Value.(type) {
		case string:
			valueStr = v
		default:
			b, _ := json.Marshal(v)
			valueStr = string(b)
		}
	}

	if body.Name == "" {
		body.Name = body.ConfigKey
	}
	if body.Category == "" {
		body.Category = "general"
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO platform_configs (id, config_key, name, value, category, description, enabled, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		id, body.ConfigKey, body.Name, valueStr, body.Category, body.Description, body.Enabled, now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(PlatformConfigRecord{
		ID:          id,
		ConfigKey:   body.ConfigKey,
		Name:        body.Name,
		Value:       parseConfigValue(valueStr),
		Category:    body.Category,
		Description: body.Description,
		Enabled:     body.Enabled,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
}

// @Summary      更新平台配置
// @Description  更新平台配置
// @Tags         平台配置
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Config ID"
// @Param        body  body  object  true  "Updated config data"
// @Success      200   {object}  PlatformConfigRecord
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /platform-configs/{id} [put]
func UpdatePlatformConfig(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	// Check existence
	var cur struct {
		ConfigKey, Name, Value, Category, Description string
		Enabled                                       bool
	}
	err := DB.QueryRowContext(r.Context(),
		`SELECT config_key, name, value, category, description, enabled FROM platform_configs WHERE id=$1`, id).
		Scan(&cur.ConfigKey, &cur.Name, &cur.Value, &cur.Category, &cur.Description, &cur.Enabled)
	if err != nil {
		JsonError(w, "配置不存在", 404)
		return
	}
	userID := GetUserID(r)
	if cur.ConfigKey == "command_blacklist" && !HasPermission(userID, "command-blacklist:update") {
		JsonError(w, "无权限操作命令黑名单", 403)
		return
	}

	var body struct {
		Name        string      `json:"name"`
		Value       interface{} `json:"value"`
		Category    string      `json:"category"`
		Description string      `json:"description"`
		Enabled     *bool       `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	if body.Name != "" {
		cur.Name = body.Name
	}
	if body.Value != nil {
		switch v := body.Value.(type) {
		case string:
			cur.Value = v
		default:
			b, _ := json.Marshal(v)
			cur.Value = string(b)
		}
	}
	if body.Category != "" {
		cur.Category = body.Category
	}
	if body.Description != "" {
		cur.Description = body.Description
	}
	if body.Enabled != nil {
		cur.Enabled = *body.Enabled
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err = DB.ExecContext(r.Context(),
		`UPDATE platform_configs SET name=$1, value=$2, category=$3, description=$4, enabled=$5, updated_at=$6 WHERE id=$7`,
		cur.Name, cur.Value, cur.Category, cur.Description, cur.Enabled, now, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	JsonOK(w, PlatformConfigRecord{
		ID:          id,
		ConfigKey:   cur.ConfigKey,
		Name:        cur.Name,
		Value:       parseConfigValue(cur.Value),
		Category:    cur.Category,
		Description: cur.Description,
		Enabled:     cur.Enabled,
		CreatedAt:   "",
		UpdatedAt:   now,
	})
}

// @Summary      删除平台配置
// @Description  删除平台配置
// @Tags         平台配置
// @Produce      json
// @Param        id   path  string  true  "Config ID"
// @Success      200  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /platform-configs/{id} [delete]
func DeletePlatformConfig(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var configKey string
	DB.QueryRowContext(r.Context(), `SELECT config_key FROM platform_configs WHERE id=$1`, id).Scan(&configKey)
	userID := GetUserID(r)
	if configKey == "command_blacklist" && !HasPermission(userID, "command-blacklist:update") {
		JsonError(w, "无权限操作命令黑名单", 403)
		return
	}
	result, err := DB.ExecContext(r.Context(), `DELETE FROM platform_configs WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		JsonError(w, "配置不存在", 404)
		return
	}
	JsonOK(w, map[string]string{"message": "已删除"})
}
