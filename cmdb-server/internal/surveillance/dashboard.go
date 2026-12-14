package surveillance

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

// 监控场景定义
type MonitorScene struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Icon        string `json:"icon"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Count       int    `json:"count"`
	AlertCount  int    `json:"alertCount"`
}

// 设备/目标定义
type MonitorTarget struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	IP        string             `json:"ip"`
	Type      string             `json:"type"`
	Status    string             `json:"status"`
	Metrics   map[string]float64 `json:"metrics"`
	Alerts    []Alert            `json:"alerts,omitempty"`
	UpdatedAt time.Time          `json:"updatedAt"`
}

// 告警定义
type Alert struct {
	ID        string    `json:"id"`
	TargetID  string    `json:"targetId"`
	Level     string    `json:"level"` // critical, warning, info
	Message   string    `json:"message"`
	Value     string    `json:"value"`
	Threshold string    `json:"threshold"`
	CreatedAt time.Time `json:"createdAt"`
}

// 概览统计
type OverviewStats struct {
	TotalDevices    int     `json:"totalDevices"`
	OnlineDevices   int     `json:"onlineDevices"`
	OfflineDevices  int     `json:"offlineDevices"`
	Policies        int     `json:"policies"`
	WebProbes       int     `json:"webProbes"`
	AlertEvents     int     `json:"alertEvents"`
	InspectionTasks int     `json:"inspectionTasks"`
	CPUAvg          float64 `json:"cpuAvg"`
	MemoryAvg       float64 `json:"memoryAvg"`
	ActiveAlerts    int     `json:"activeAlerts"`
	CriticalAlerts  int     `json:"criticalAlerts"`
	WarningAlerts   int     `json:"warningAlerts"`
}

// @Summary      获取监控场景列表
// @Description  获取所有监控场景列表
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Success      200  {object}  []MonitorScene
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/scenes [get]
// 获取监控场景列表
func getScenes(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		writeJSON(w, defaultScenes())
		return
	}

	InitHostTable(db)

	rows, err := db.Query("SELECT DISTINCT host_type FROM hosts WHERE host_type IS NOT NULL AND host_type != ''")
	if err != nil {
		writeJSON(w, defaultScenes())
		return
	}
	defer rows.Close()

	var hostTypes []string
	for rows.Next() {
		var hostType string
		if err := rows.Scan(&hostType); err != nil {
			continue
		}
		hostTypes = append(hostTypes, hostType)
	}

	if len(hostTypes) == 0 {
		hostTypes = []string{"linux", "windows", "other"}
	}

	var scenes []MonitorScene
	for _, hostType := range hostTypes {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM hosts WHERE host_type = $1", hostType).Scan(&count); err != nil {
			count = 0
		}

		var alertCount int
		if err := db.QueryRow("SELECT COUNT(*) FROM hosts WHERE host_type = $1 AND status IN ('offline', 'critical')", hostType).Scan(&alertCount); err != nil {
			alertCount = 0
		}

		var icon, name, description string
		switch hostType {
		case "linux":
			icon = "bi-terminal"
			name = "Linux设备"
			description = "Linux服务器监控"
		case "windows":
			icon = "bi-microsoft"
			name = "Windows设备"
			description = "Windows服务器监控"
		default:
			icon = "bi-pc-display"
			name = hostType + "设备"
			description = hostType + "类型设备监控"
		}

		scenes = append(scenes, MonitorScene{
			ID:          hostType,
			Name:        name,
			Category:    "设备监控",
			Icon:        icon,
			Description: description,
			Status:      "normal",
			Count:       count,
			AlertCount:  alertCount,
		})
	}

	writeJSON(w, scenes)
}

func defaultScenes() []MonitorScene {
	return []MonitorScene{
		{ID: "linux", Name: "Linux设备", Category: "设备监控", Icon: "bi-terminal", Description: "Linux服务器监控", Status: "normal", Count: 0, AlertCount: 0},
		{ID: "windows", Name: "Windows设备", Category: "设备监控", Icon: "bi-microsoft", Description: "Windows服务器监控", Status: "normal", Count: 0, AlertCount: 0},
		{ID: "other", Name: "其他设备", Category: "设备监控", Icon: "bi-pc-display", Description: "其他类型设备监控", Status: "normal", Count: 0, AlertCount: 0},
	}
}

// @Summary      获取概览统计
// @Description  获取监控概览统计数据
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Success      200  {object}  OverviewStats
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/overview [get]
// 获取概览统计
func getOverview(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		writeJSON(w, OverviewStats{})
		return
	}

	var totalDevices, onlineDevices, offlineDevices int
	db.QueryRow("SELECT COUNT(*) FROM hosts").Scan(&totalDevices)
	db.QueryRow("SELECT COUNT(*) FROM hosts WHERE status = 'online'").Scan(&onlineDevices)
	db.QueryRow("SELECT COUNT(*) FROM hosts WHERE status IN ('offline', 'critical')").Scan(&offlineDevices)

	var probeTemplates, sysPolicies int
	db.QueryRow("SELECT COUNT(*) FROM probe_templates").Scan(&probeTemplates)
	db.QueryRow("SELECT COUNT(*) FROM sys_probe_policies").Scan(&sysPolicies)
	policies := probeTemplates + sysPolicies

	var webProbes int
	db.QueryRow("SELECT COUNT(*) FROM web_probes").Scan(&webProbes)

	var alertEvents int
	db.QueryRow("SELECT COUNT(*) FROM alert_events").Scan(&alertEvents)

	var inspectionTasks int
	db.QueryRow("SELECT COUNT(*) FROM inspection_tasks").Scan(&inspectionTasks)

	var activeAlerts, criticalAlerts, warningAlerts int
	db.QueryRow("SELECT COUNT(*) FROM alert_events WHERE status = 'active' OR status = 'pending'").Scan(&activeAlerts)
	db.QueryRow("SELECT COUNT(*) FROM alert_events WHERE alert_type = 'down' AND status = 'pending'").Scan(&criticalAlerts)
	db.QueryRow("SELECT COUNT(*) FROM alert_events WHERE alert_type != 'down' AND (status = 'active' OR status = 'pending')").Scan(&warningAlerts)

	var cpuAvg, memoryAvg float64
	db.QueryRow("SELECT COALESCE(AVG(cpu_usage), 0), COALESCE(AVG(memory_usage), 0) FROM host_metrics WHERE recorded_at > NOW() - INTERVAL '5 minutes'").Scan(&cpuAvg, &memoryAvg)

	writeJSON(w, OverviewStats{
		TotalDevices:    totalDevices,
		OnlineDevices:   onlineDevices,
		OfflineDevices:  offlineDevices,
		Policies:        policies,
		WebProbes:       webProbes,
		AlertEvents:     alertEvents,
		InspectionTasks: inspectionTasks,
		CPUAvg:          cpuAvg,
		MemoryAvg:       memoryAvg,
		ActiveAlerts:    activeAlerts,
		CriticalAlerts:  criticalAlerts,
		WarningAlerts:   warningAlerts,
	})
}

// @Summary      获取告警列表
// @Description  获取最近告警列表
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Success      200  {object}  []Alert
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/alerts [get]
// 获取告警列表
func getAlerts(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		writeJSON(w, []Alert{})
		return
	}

	rows, err := db.Query(`
		SELECT id, monitor_item_id, item_name, target_host, target_port, alert_type, message, status, created_at
		FROM alert_events
		ORDER BY created_at DESC
		LIMIT 10`)
	if err != nil {
		writeJSON(w, []Alert{})
		return
	}
	defer rows.Close()

	var alerts []Alert
	for rows.Next() {
		var id, monitorItemID, itemName, targetHost string
		var targetPort int
		var alertType, message, status string
		var createdAt time.Time

		if err := rows.Scan(&id, &monitorItemID, &itemName, &targetHost, &targetPort, &alertType, &message, &status, &createdAt); err != nil {
			continue
		}

		level := "info"
		if alertType == "down" {
			if status == "pending" {
				level = "critical"
			} else {
				level = "info"
			}
		}

		alerts = append(alerts, Alert{
			ID:        id,
			TargetID:  monitorItemID,
			Level:     level,
			Message:   fmt.Sprintf("%s:%d · %s", targetHost, targetPort, message),
			Value:     status,
			Threshold: itemName,
			CreatedAt: createdAt,
		})
	}

	if alerts == nil {
		alerts = []Alert{}
	}

	writeJSON(w, alerts)
}

// @Summary      获取指定场景的目标列表
// @Description  根据场景ID获取监控目标列表
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Param        sceneId   path      string  true  "场景ID"
// @Success      200       {object}  []MonitorTarget
// @Failure      500       {object}  map[string]string
// @Router       /surveillance/targets/{sceneId} [get]
// 获取指定场景的目标列表
func getTargets(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	sceneID := vars["sceneId"]

	targets := []MonitorTarget{}
	switch sceneID {
	case "network":
		targets = []MonitorTarget{
			{ID: "n1", Name: "core-sw-01", IP: "10.0.0.1", Type: "核心交换机", Status: "online", Metrics: map[string]float64{"cpu": 23, "memory": 45, "traffic": 67}},
			{ID: "n2", Name: "sw-acc-12", IP: "10.0.1.12", Type: "接入交换机", Status: "warning", Metrics: map[string]float64{"cpu": 34, "memory": 52, "traffic": 78}},
			{ID: "n3", Name: "fw-core-01", IP: "10.0.0.254", Type: "防火墙", Status: "online", Metrics: map[string]float64{"cpu": 18, "memory": 38, "traffic": 45}},
		}
	case "database":
		targets = []MonitorTarget{
			{ID: "d1", Name: "mysql-master", IP: "10.0.3.10", Type: "MySQL主库", Status: "online", Metrics: map[string]float64{"cpu": 62, "memory": 78, "qps": 12500}},
			{ID: "d2", Name: "mysql-slave-01", IP: "10.0.3.11", Type: "MySQL从库", Status: "online", Metrics: map[string]float64{"cpu": 38, "memory": 65, "qps": 8900}},
			{ID: "d3", Name: "db-slave-03", IP: "10.0.3.21", Type: "MySQL从库", Status: "critical", Metrics: map[string]float64{"cpu": 45, "memory": 72, "replication_delay": 456}},
		}
	default:
		targets = []MonitorTarget{
			{ID: "t1", Name: "host-01", IP: "10.0.10.1", Type: "服务器", Status: "online", Metrics: map[string]float64{"cpu": 42, "memory": 68, "disk": 54}},
			{ID: "t2", Name: "host-02", IP: "10.0.10.2", Type: "服务器", Status: "online", Metrics: map[string]float64{"cpu": 35, "memory": 55, "disk": 48}},
		}
	}

	writeJSON(w, targets)
}

// @Summary      获取CPU/内存趋势数据
// @Description  获取CPU和内存使用趋势数据
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/trend [get]
// 获取CPU/内存趋势数据
func getTrendData(w http.ResponseWriter, r *http.Request) {
	points := 60
	cpuData := make([]float64, points)
	memData := make([]float64, points)

	cpuVal := 40.0
	memVal := 65.0
	for i := 0; i < points; i++ {
		cpuVal += (0.5 - 0.48) * 4
		if cpuVal < 30 {
			cpuVal = 30
		}
		if cpuVal > 65 {
			cpuVal = 65
		}
		cpuData[i] = cpuVal

		memVal += (0.5 - 0.48) * 2
		if memVal < 50 {
			memVal = 50
		}
		if memVal > 72 {
			memVal = 72
		}
		memData[i] = memVal
	}

	writeJSON(w, map[string]interface{}{
		"cpu":    cpuData,
		"mem":    memData,
		"labels": []string{"-6h", "-5h", "-4h", "-3h", "-2h", "-1h", "现在"},
	})
}

// @Summary      获取资源环形图数据
// @Description  获取CPU、内存、磁盘等资源使用率环形图数据
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Success      200  {object}  []map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/resources [get]
// 获取资源环形图数据
func getResourceRings(w http.ResponseWriter, r *http.Request) {
	metrics, err := GetServerMetricsData()
	if err != nil {
		metrics = &ServerMetrics{}
	}

	resources := []map[string]interface{}{
		{"label": "CPU", "pct": int(metrics.CPU), "color": "#00e5ff"},
		{"label": "内存", "pct": int(metrics.Memory), "color": "#7c4dff"},
		{"label": "磁盘", "pct": int(metrics.Disk), "color": "#00e676"},
		{"label": "网络 I/O", "pct": int(metrics.NetworkIO), "color": "#ff9100"},
		{"label": "GPU", "pct": int(metrics.GPU), "color": "#d500f9"},
		{"label": "TCP 连接", "pct": int(metrics.TCPConns), "color": "#00e5ff"},
	}

	writeJSON(w, resources)
}

// @Summary      获取中间件健康状态
// @Description  获取中间件健康状态（进程内存Top5）
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Success      200  {object}  []map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/middleware [get]
// 获取中间件健康状态（进程内存Top5）
func getMiddlewareHealth(w http.ResponseWriter, r *http.Request) {
	processes := GetProcessMemoryTop5Data()

	services := make([]map[string]interface{}, 0)
	for _, p := range processes {
		status := "ok"
		if p.Memory > 70 {
			status = "warn"
		} else if p.Memory > 90 {
			status = "error"
		}

		icon := string([]rune(p.Name)[0])
		if len(icon) > 0 {
			icon = strings.ToUpper(icon)
		}

		services = append(services, map[string]interface{}{
			"name":   p.Name,
			"type":   fmt.Sprintf("PID: %d", p.PID),
			"status": status,
			"uptime": fmt.Sprintf("%.2f%%", p.Memory),
			"icon":   icon,
		})
	}

	writeJSON(w, services)
}

// @Summary      获取拨测数据
// @Description  获取最新网络拨测数据
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Success      200  {object}  []map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/probes [get]
// 获取拨测数据
func getProbeData(w http.ResponseWriter, r *http.Request) {
	probes := GetLatestWebProbes(5)

	result := make([]map[string]interface{}, 0)
	for _, p := range probes {
		status := "up"
		if p.LastStatusCode >= 400 || p.LastError != "" {
			status = "down"
		} else if p.LastLatency > 1000 {
			status = "slow"
		}

		result = append(result, map[string]interface{}{
			"url":      p.URL,
			"status":   status,
			"httpCode": p.LastStatusCode,
			"latency":  fmt.Sprintf("%dms", p.LastLatency),
			"name":     p.Name,
		})
	}

	writeJSON(w, result)
}

// @Summary      获取进程Top5
// @Description  获取CPU使用率最高的前5个进程
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Success      200  {object}  []map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/processes [get]
// 获取进程Top5
func getProcessTop5(w http.ResponseWriter, r *http.Request) {
	result := GetProcessTop5Data()

	processes := make([]map[string]interface{}, 0)
	for _, p := range result {
		status := "ok"
		if p.CPU > 70 {
			status = "warn"
		} else if p.CPU > 90 {
			status = "error"
		}

		processes = append(processes, map[string]interface{}{
			"name":   p.Name,
			"cpu":    p.CPU,
			"status": status,
		})
	}

	writeJSON(w, processes)
}

// @Summary      获取设备类型列表
// @Description  获取各设备类型及其数量统计
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Success      200  {object}  []map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-types [get]
// 获取设备类型列表
func getHostTypes(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		writeJSON(w, []map[string]interface{}{
			{"type": "linux", "count": 0},
			{"type": "windows", "count": 0},
		})
		return
	}

	rows, err := db.Query(`
		SELECT host_type, COUNT(*) as count
		FROM hosts
		GROUP BY host_type
		ORDER BY count DESC`)
	if err != nil {
		writeJSON(w, []map[string]interface{}{
			{"type": "linux", "count": 0},
			{"type": "windows", "count": 0},
		})
		return
	}
	defer rows.Close()

	var hostTypes []map[string]interface{}
	for rows.Next() {
		var hostType string
		var count int
		if err := rows.Scan(&hostType, &count); err != nil {
			continue
		}
		hostTypes = append(hostTypes, map[string]interface{}{
			"type":  hostType,
			"count": count,
		})
	}

	if len(hostTypes) == 0 {
		hostTypes = []map[string]interface{}{
			{"type": "linux", "count": 0},
			{"type": "windows", "count": 0},
		}
	}

	writeJSON(w, hostTypes)
}
