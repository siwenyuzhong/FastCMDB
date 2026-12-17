package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

type ConfigEntry struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Description string `json:"description"`
	UpdatedAt   string `json:"updated_at"`
}

// @Summary      获取系统配置列表
// @Description  获取所有从config.yaml同步到数据库的系统配置项
// @Tags         系统配置
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any  "items: []ConfigEntry"
// @Failure      500  {object}  map[string]string
// @Router       /config [get]
// @Router       /assistant/config [get]
func ListConfigs(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`SELECT key, value, description, updated_at FROM config ORDER BY key`)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
		return
	}
	defer rows.Close()

	var items []ConfigEntry
	for rows.Next() {
		var c ConfigEntry
		var updatedAt time.Time
		if err := rows.Scan(&c.Key, &c.Value, &c.Description, &updatedAt); err != nil {
			continue
		}
		c.UpdatedAt = updatedAt.Format(time.RFC3339)
		items = append(items, c)
	}
	json.NewEncoder(w).Encode(map[string]any{"items": items})
}

// @Summary      根据Key获取系统配置
// @Description  根据Key获取单条系统配置项
// @Tags         系统配置
// @Accept       json
// @Produce      json
// @Param        key   path      string  true  "Config key"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Router       /config/{key} [get]
// @Router       /assistant/config/{key} [get]
func GetConfig(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["key"]
	var c ConfigEntry
	var updatedAt time.Time
	err := DB.QueryRow(`SELECT key, value, description, updated_at FROM config WHERE key=$1`, key).
		Scan(&c.Key, &c.Value, &c.Description, &updatedAt)
	if err != nil {
		http.Error(w, `{"error":"config not found"}`, 404)
		return
	}
	c.UpdatedAt = updatedAt.Format(time.RFC3339)
	json.NewEncoder(w).Encode(c)
}

// @Summary      创建系统配置
// @Description  创建新的系统配置项
// @Tags         系统配置
// @Accept       json
// @Produce      json
// @Param        body  body      map[string]any  true  "Config key/value"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Router       /config [post]
// @Router       /assistant/config [post]
func CreateConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key         string `json:"key"`
		Value       string `json:"value"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Key == "" {
		http.Error(w, `{"error":"key is required"}`, 400)
		return
	}

	now := time.Now().UTC()
	_, err := DB.Exec(`INSERT INTO config (key, value, description, updated_at) VALUES ($1,$2,$3,$4) ON CONFLICT (key) DO UPDATE SET value=$2, description=$3, updated_at=$4`,
		req.Key, req.Value, req.Description, now)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

// @Summary      更新系统配置
// @Description  根据Key更新系统配置项
// @Tags         系统配置
// @Accept       json
// @Produce      json
// @Param        key   path      string              true  "Config key"
// @Param        body  body      map[string]any      true  "Config value"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Router       /config/{key} [put]
// @Router       /assistant/config/{key} [put]
func UpdateConfig(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["key"]
	var req struct {
		Value       string `json:"value"`
		Description string `json:"description,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid body"}`, 400)
		return
	}

	now := time.Now().UTC()
	if req.Description != "" {
		_, err := DB.Exec(`UPDATE config SET value=$1, description=$2, updated_at=$3 WHERE key=$4`,
			req.Value, req.Description, now, key)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
			return
		}
	} else {
		_, err := DB.Exec(`UPDATE config SET value=$1, updated_at=$2 WHERE key=$3`,
			req.Value, now, key)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
			return
		}
	}
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// @Summary      删除系统配置
// @Description  根据Key删除系统配置项
// @Tags         系统配置
// @Accept       json
// @Produce      json
// @Param        key   path      string  true  "Config key"
// @Success      200   {object}  map[string]string
// @Failure      404   {object}  map[string]string
// @Router       /config/{key} [delete]
// @Router       /assistant/config/{key} [delete]
func DeleteConfig(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["key"]
	_, err := DB.Exec(`DELETE FROM config WHERE key=$1`, key)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
		return
	}
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// RuntimeConfig 返回前端所需的全部运行时配置（无需认证）
// @Summary      获取运行时配置
// @Description  返回前端所需的全部运行时配置，包括API地址和登录页配置
// @Tags         系统配置
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /config/runtime [get]
func RuntimeConfig(w http.ResponseWriter, r *http.Request) {
	// 自动获取对外访问地址：无需在 local_config.yaml 填写，从本次请求头学出。
	apiOrigin := APIOriginFromRequest(r)   // 调用方访问后端的地址（Agent 下载/回调可直接用）
	pageOrigin := PageOriginFromRequest(r) // 用户浏览器地址栏里的前端地址（巡检报告链接同款）
	if hasBrowserProof(r) {
		RememberFrontendOrigin(pageOrigin)
	}

	result := map[string]any{
		// 浏览器 API 入口不在此下发：同域走相对路径 /api，跨域只改 frontend/dist/env.js。
		// 这里只下发「后端自动学出来的」Agent 回调地址与候选，配置项 CMDB_API_BASE /
		// CMDB_AGENT_SERVER_URL / MONITOR.report_base_url 均已从配置文件删除。
		"AGENT_SERVER_URL":     apiOrigin,
		"AGENT_URL_CANDIDATES": AgentURLCandidates(r),
		"FRONTEND_ORIGIN":      pageOrigin,
		"FLASK_API_BASE":       "",
		"MONITOR_API_BASE":     "",
		"AI_GRAPH_API_BASE":    "",
		"ASSISTANT_API_BASE":   "",
		"NOTIFICATION_WAYS":    GetConfiguredNotificationWays(),
		// 导航栏样式：sidebar=左侧侧边栏导航（默认）/ launchpad=隐藏侧边栏，顶栏 Launchpad 图标启动模块
		"NAVIGATIONBAR_STYLE": "sidebar",
		"LOGIN_PAGE": map[string]any{
			"redirect_after_login": "/chat",
		},
		"ARK": map[string]any{
			"enabled": false,
		},
	}

	rows, err := DB.Query(`SELECT key, value FROM config WHERE key IN ('LOGIN_PAGE', 'ARK', 'NAVIGATIONBAR_STYLE', 'FLASK_API_BASE', 'MONITOR_API_BASE', 'AI_GRAPH_API_BASE', 'ASSISTANT_API_BASE')`)
	if err != nil {
		JsonOK(w, result)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			continue
		}
		switch key {
		case "LOGIN_PAGE":
			var pageConfig map[string]any
			if err := json.Unmarshal([]byte(value), &pageConfig); err == nil {
				// login_mode 只控制登录页展示什么入口：方舟不可用时若仍下发 ark，
				// 登录页会一个入口都没有，因此按 all 下发，保证页面可用。
				// （后端接口不受 login_mode 限制，脚本/自动化始终可用 CMDB 账号登录）
				if mode, _ := pageConfig["login_mode"].(string); strings.EqualFold(strings.TrimSpace(mode), "ark") && !ArkLoginReady() {
					pageConfig["login_mode"] = "all"
				}
				result["LOGIN_PAGE"] = pageConfig
			}
		case "ARK":
			var arkConfig map[string]any
			if err := json.Unmarshal([]byte(value), &arkConfig); err == nil {
				// 仅向前端暴露是否启用，不泄露三方地址等敏感信息
				result["ARK"] = map[string]any{"enabled": arkConfig["enabled"] == true}
			}
		case "NAVIGATIONBAR_STYLE":
			// local_config.yaml 顶层键，JSON 字符串（如 "launchpad"）；只接受合法值，非法值保持默认 sidebar
			var style string
			if err := json.Unmarshal([]byte(value), &style); err == nil {
				style = strings.ToLower(strings.TrimSpace(style))
				if style == "sidebar" || style == "launchpad" {
					result["NAVIGATIONBAR_STYLE"] = style
				}
			}
		default:
			// 所有服务已统一集成到 cmdb-server，其他旧服务地址不再下发独立地址，统一走统一网关/相对路径
		}
	}

	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	json.NewEncoder(w).Encode(result)
}
