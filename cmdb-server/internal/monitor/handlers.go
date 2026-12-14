package monitor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"cmdb-server/handlers"
	"cmdb-server/internal/shared/logging"
)

const dateFormat = "2006-01-02 15:04:05"

func jsonOK(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": data})
}

func jsonResult(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

func jsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func nowStr() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func nowLocalStr() string {
	return time.Now().Format(dateFormat)
}

// @Summary      获取监控项列表
// @Description  获取所有监控项的列表
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /monitor-items [get]
func listMonitorItems(w http.ResponseWriter, r *http.Request) {
	items, err := loadMonitorItems()
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	if items == nil {
		items = []MonitorItem{}
	}
	jsonOK(w, items)
}

// @Summary      创建监控项
// @Description  创建新的监控项
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "监控项信息"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /monitor-items [post]
func createMonitorItem(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name           string   `json:"name"`
		TargetHost     string   `json:"target_host"`
		TargetPort     int      `json:"target_port"`
		CheckInterval  int      `json:"check_interval"`
		Enabled        bool     `json:"enabled"`
		NotifyChannels []string `json:"notify_channels"`
		AlertMessage   string   `json:"alert_message"`
		RepeatNotify   bool     `json:"repeat_notify"`
		CreatedBy      string   `json:"created_by"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" || body.TargetHost == "" || body.TargetPort == 0 {
		jsonError(w, "名称、主机地址和端口必填", 400)
		return
	}
	if body.CheckInterval < 10 {
		body.CheckInterval = 60
	}
	if body.NotifyChannels == nil {
		body.NotifyChannels = []string{}
	}

	channelsJSON, _ := json.Marshal(body.NotifyChannels)
	id := uuid.New().String()
	now := nowStr()
	_, err := DB.Exec(
		`INSERT INTO monitor_items (id, name, target_host, target_port, check_interval, enabled, notify_channels, alert_message, repeat_notify, created_by, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		id, body.Name, body.TargetHost, body.TargetPort, body.CheckInterval, body.Enabled, string(channelsJSON), body.AlertMessage, body.RepeatNotify, body.CreatedBy, now, now)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]interface{}{"id": id, "message": "创建成功"})
}

// @Summary      更新监控项
// @Description  根据ID更新监控项
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "监控项ID"
// @Param        body  body      object  true  "更新内容"
// @Success      200   {object}  map[string]string
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /monitor-items/{id} [put]
func updateMonitorItem(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var body struct {
		Name           string   `json:"name"`
		TargetHost     string   `json:"target_host"`
		TargetPort     int      `json:"target_port"`
		CheckInterval  int      `json:"check_interval"`
		Enabled        *bool    `json:"enabled"`
		NotifyChannels []string `json:"notify_channels"`
		AlertMessage   string   `json:"alert_message"`
		RepeatNotify   *bool    `json:"repeat_notify"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}

	now := nowStr()
	if body.Name != "" {
		DB.Exec(`UPDATE monitor_items SET name=$1, updated_at=$2 WHERE id=$3`, body.Name, now, id)
	}
	if body.TargetHost != "" {
		DB.Exec(`UPDATE monitor_items SET target_host=$1, updated_at=$2 WHERE id=$3`, body.TargetHost, now, id)
	}
	if body.TargetPort > 0 {
		DB.Exec(`UPDATE monitor_items SET target_port=$1, updated_at=$2 WHERE id=$3`, body.TargetPort, now, id)
	}
	if body.CheckInterval >= 10 {
		DB.Exec(`UPDATE monitor_items SET check_interval=$1, updated_at=$2 WHERE id=$3`, body.CheckInterval, now, id)
	}
	if body.Enabled != nil {
		DB.Exec(`UPDATE monitor_items SET enabled=$1, updated_at=$2 WHERE id=$3`, *body.Enabled, now, id)
	}
	if body.NotifyChannels != nil {
		channelsJSON, _ := json.Marshal(body.NotifyChannels)
		DB.Exec(`UPDATE monitor_items SET notify_channels=$1, updated_at=$2 WHERE id=$3`, string(channelsJSON), now, id)
	}
	if body.AlertMessage != "" {
		DB.Exec(`UPDATE monitor_items SET alert_message=$1, updated_at=$2 WHERE id=$3`, body.AlertMessage, now, id)
	}
	if body.RepeatNotify != nil {
		DB.Exec(`UPDATE monitor_items SET repeat_notify=$1, updated_at=$2 WHERE id=$3`, *body.RepeatNotify, now, id)
	}

	jsonResult(w, map[string]string{"message": "更新成功"})
}

// @Summary      删除监控项
// @Description  根据ID删除监控项
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "监控项ID"
// @Success      200   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /monitor-items/{id} [delete]
func deleteMonitorItem(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := DB.Exec(`DELETE FROM monitor_items WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]string{"message": "已删除"})
}

// @Summary      获取告警事件列表
// @Description  分页获取告警事件列表
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Param        offset  query     int     false  "偏移量"
// @Param        limit   query     int     false  "每页数量"
// @Success      200     {object}  map[string]any
// @Failure      500     {object}  map[string]string
// @Router       /alert-events [get]
func listAlertEvents(w http.ResponseWriter, r *http.Request) {
	offset := 0
	limit := 200
	if o := r.URL.Query().Get("offset"); o != "" {
		fmt.Sscanf(o, "%d", &offset)
	}
	if l := r.URL.Query().Get("limit"); l != "" {
		fmt.Sscanf(l, "%d", &limit)
		if limit < 1 || limit > 500 {
			limit = 200
		}
	}

	var total int
	DB.QueryRow(`SELECT COUNT(*) FROM alert_events`).Scan(&total)

	rows, err := DB.Query(`
		SELECT id, monitor_item_id, item_name, target_host, target_port, alert_type, message, status, COALESCE(notified_channels,''), created_at, COALESCE(resolved_at::text,'')
		FROM alert_events ORDER BY created_at DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var events []AlertEvent
	for rows.Next() {
		var e AlertEvent
		if err := rows.Scan(&e.ID, &e.MonitorItemID, &e.ItemName, &e.TargetHost, &e.TargetPort, &e.AlertType, &e.Message, &e.Status, &e.NotifiedChannels, &e.CreatedAt, &e.ResolvedAt); err != nil {
			continue
		}
		events = append(events, e)
	}
	if events == nil {
		events = []AlertEvent{}
	}
	jsonResult(w, map[string]interface{}{
		"items":  events,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	})
}

// @Summary      确认告警事件
// @Description  将告警事件标记为已确认
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "告警事件ID"
// @Success      200   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /alert-events/{id}/resolve [put]
func resolveAlertEvent(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	now := nowStr()
	_, err := DB.Exec(`UPDATE alert_events SET status='resolved', resolved_at=$1 WHERE id=$2`, now, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]string{"message": "已确认"})
}

// @Summary      监控系统健康检查
// @Description  检查监控系统运行状态
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Success      200   {object}  map[string]any
// @Router       /monitor/health [get]
func healthCheck(w http.ResponseWriter, r *http.Request) {
	jsonResult(w, map[string]interface{}{
		"status":    "ok",
		"timestamp": nowLocalStr(),
	})
}

// @Summary      获取通知配置列表
// @Description  获取已启用的通知配置列表
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /monitor/notification-configs [get]
func listNotifyConfigs(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`SELECT id, config_type, name, COALESCE(config::text, '{}') FROM notification_configs WHERE enabled = true ORDER BY config_type, name`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	type ConfigItem struct {
		ConfigType string `json:"config_type"`
		Name       string `json:"name"`
		ID         string `json:"id"`
	}
	var cfgs []ConfigItem
	for rows.Next() {
		var id, configType, groupName, configStr string
		if err := rows.Scan(&id, &configType, &groupName, &configStr); err != nil {
			continue
		}
		if !handlers.IsNotificationTypeAllowed(configType) {
			continue
		}
		var parsed struct {
			Items []struct {
				Name    string `json:"name"`
				Enabled bool   `json:"enabled"`
			} `json:"items"`
		}
		if err := json.Unmarshal([]byte(configStr), &parsed); err != nil {
			continue
		}
		for idx, item := range parsed.Items {
			if item.Enabled {
				cfgs = append(cfgs, ConfigItem{
					ConfigType: configType,
					Name:       item.Name,
					ID:         fmt.Sprintf("%s:%d", id, idx),
				})
			}
		}
	}
	if cfgs == nil {
		cfgs = []ConfigItem{}
	}
	jsonOK(w, cfgs)
}

// GET /api/monitor/stats
func monitorStats(w http.ResponseWriter, r *http.Request) {
	var totalItems, pendingAlerts, resolvedAlerts int
	DB.QueryRow(`SELECT COUNT(*) FROM monitor_items`).Scan(&totalItems)
	DB.QueryRow(`SELECT COUNT(*) FROM alert_events WHERE status != 'resolved'`).Scan(&pendingAlerts)
	DB.QueryRow(`SELECT COUNT(*) FROM alert_events WHERE status = 'resolved'`).Scan(&resolvedAlerts)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"total_items":     totalItems,
		"pending_alerts":  pendingAlerts,
		"resolved_alerts": resolvedAlerts,
	})
}

// @Summary      获取监控预设列表
// @Description  获取所有监控预设配置
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Success      200   {object}  map[string]any
// @Router       /monitor/presets [get]
// GET /api/monitor/presets
func getPresets(w http.ResponseWriter, r *http.Request) {
	items := make([]map[string]interface{}, len(MonitorPresetsList))
	for i, p := range MonitorPresetsList {
		items[i] = map[string]interface{}{
			"name": p.Name,
			"host": p.Host,
			"port": p.Port,
			"desc": p.Desc,
		}
	}
	jsonResult(w, map[string]interface{}{"items": items})
}

// @Summary      测试监控通知
// @Description  发送一条测试通知以验证通知渠道是否正常
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Success      200   {object}  map[string]string
// @Router       /monitor/test-notify [post]
func testNotifyHandler(w http.ResponseWriter, r *http.Request) {
	safeGo("monitor-test-notify", func() {
		sendNotification("🔔 这是一条来自监控系统的测试通知", nil)
	})
	jsonResult(w, map[string]string{"message": "测试通知已发送"})
}

// RegisterRoutes registers the port-monitor / alert routes natively on the
// /api subrouter, guarded by handlers.WithPermission.
func RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/monitor-items", handlers.WithPermission(listMonitorItems, "alert-management:read")).Methods("GET")
	api.HandleFunc("/monitor-items", handlers.WithPermission(createMonitorItem, "alert-management:create")).Methods("POST")
	api.HandleFunc("/monitor-items/{id}", handlers.WithPermission(updateMonitorItem, "alert-management:update")).Methods("PUT")
	api.HandleFunc("/monitor-items/{id}", handlers.WithPermission(deleteMonitorItem, "alert-management:delete")).Methods("DELETE")
	api.HandleFunc("/alert-events", handlers.WithPermission(listAlertEvents, "alert-management:read")).Methods("GET")
	api.HandleFunc("/alert-events/{id}/resolve", handlers.WithPermission(resolveAlertEvent, "alert-management:update")).Methods("PUT")
	api.HandleFunc("/monitor/presets", handlers.WithPermission(getPresets, "alert-management:read")).Methods("GET")
	api.HandleFunc("/monitor/notification-configs", handlers.WithPermission(listNotifyConfigs, "alert-management:read")).Methods("GET")
	api.HandleFunc("/monitor/stats", handlers.WithPermission(getMonitorStats, "alert-management:read")).Methods("GET")
	api.HandleFunc("/monitor/health", handlers.WithPermission(healthCheck, "alert-management:read")).Methods("GET")
	api.HandleFunc("/monitor/test-notify", handlers.WithPermission(testNotifyHandler, "alert-management:create")).Methods("POST")
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
		w.Header().Set("Access-Control-Max-Age", "86400")
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func logger(format string, args ...interface{}) {
	logging.Logf("Monitor", format, args...)
}
