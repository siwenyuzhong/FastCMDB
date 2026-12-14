package surveillance

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/gosnmp/gosnmp"
	_ "github.com/lib/pq"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"cmdb-server/internal/execfg"
)

// 探测模版
type ProbeTemplate struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	ProbeType   string    `json:"probe_type"` // ssh, snmp
	Port        int       `json:"port"`
	Timeout     int       `json:"timeout"`       // 秒
	SnmpVersion string    `json:"snmp_version"`  // v2c, v3
	Community   string    `json:"community"`     // SNMPv2c团体字
	SnmpUser    string    `json:"snmp_user"`     // SNMPv3用户名
	SnmpAuthPwd string    `json:"snmp_auth_pwd"` // SNMPv3认证密码
	SnmpEncPwd  string    `json:"snmp_enc_pwd"`  // SNMPv3加密密码
	Enabled     bool      `json:"enabled"`
	HostIDs     []string  `json:"host_ids"`     // 绑定的主机ID列表
	Periodic    bool      `json:"periodic"`     // 是否周期执行
	IntervalMin int       `json:"interval_min"` // 周期间隔（分钟）
	CreatedAt   time.Time `json:"created_at"`
}

// 探测结果
type ProbeResult struct {
	HostID    string    `json:"host_id"`
	HostName  string    `json:"host_name"`
	IP        string    `json:"ip"`
	Port      int       `json:"port"`
	Status    string    `json:"status"`  // online, offline, timeout
	Latency   int64     `json:"latency"` // 毫秒
	Error     string    `json:"error,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

// 探测历史
type ProbeHistory struct {
	ID           string        `json:"id"`
	TemplateID   string        `json:"template_id"`
	TemplateName string        `json:"template_name"`
	Status       string        `json:"status"`
	TotalHosts   int           `json:"total_hosts"`
	OnlineCount  int           `json:"online_count"`
	OfflineCount int           `json:"offline_count"`
	Results      []ProbeResult `json:"results"`
	CreatedAt    time.Time     `json:"created_at"`
}

// 探测请求
type ProbeRequest struct {
	TemplateID string   `json:"template_id"`
	HostIDs    []string `json:"host_ids"` // 空数组表示使用模版绑定的主机
}

// 创建/更新探测模版请求
type CreateTemplateRequest struct {
	Name        string   `json:"name"`
	ProbeType   string   `json:"probe_type"`
	Port        int      `json:"port"`
	Timeout     int      `json:"timeout"`
	SnmpVersion string   `json:"snmp_version"`  // v2c, v3
	Community   string   `json:"community"`     // SNMPv2c团体字
	SnmpUser    string   `json:"snmp_user"`     // SNMPv3用户名
	SnmpAuthPwd string   `json:"snmp_auth_pwd"` // SNMPv3认证密码
	SnmpEncPwd  string   `json:"snmp_enc_pwd"`  // SNMPv3加密密码
	HostIDs     []string `json:"host_ids"`      // 绑定的主机ID列表
	Periodic    bool     `json:"periodic"`      // 是否周期执行
	IntervalMin int      `json:"interval_min"`  // 周期间隔（分钟）
}

func initTemplateTables(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS probe_templates (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		probe_type TEXT NOT NULL DEFAULT 'ssh',
		port INTEGER NOT NULL DEFAULT 22,
		timeout INTEGER NOT NULL DEFAULT 5,
		snmp_version TEXT DEFAULT 'v2c',
		community TEXT DEFAULT '',
		snmp_user TEXT DEFAULT '',
		snmp_auth_pwd TEXT DEFAULT '',
		snmp_enc_pwd TEXT DEFAULT '',
		enabled BOOLEAN DEFAULT true,
		periodic BOOLEAN DEFAULT false,
		interval_min INTEGER DEFAULT 5,
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	// 尝试添加新字段（如果表已存在）
	if _, err := db.Exec(`ALTER TABLE probe_templates ADD COLUMN IF NOT EXISTS periodic BOOLEAN DEFAULT false`); err != nil {
		log.Printf("[init] Failed to add periodic column: %v", err)
	} else {
		log.Printf("[init] Added periodic column successfully")
	}
	if _, err := db.Exec(`ALTER TABLE probe_templates ADD COLUMN IF NOT EXISTS interval_min INTEGER DEFAULT 5`); err != nil {
		log.Printf("[init] Failed to add interval_min column: %v", err)
	} else {
		log.Printf("[init] Added interval_min column successfully")
	}
	// 验证表结构
	var colCount int
	err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'probe_templates' AND column_name IN ('periodic', 'interval_min')`).Scan(&colCount)
	if err == nil {
		log.Printf("[init] probe_templates has %d of the new columns", colCount)
	}
	db.Exec(`CREATE TABLE IF NOT EXISTS probe_template_hosts (
		template_id TEXT NOT NULL REFERENCES probe_templates(id) ON DELETE CASCADE,
		host_id TEXT NOT NULL,
		PRIMARY KEY (template_id, host_id)
	)`)
	db.Exec(`CREATE TABLE IF NOT EXISTS probe_history (
		id TEXT PRIMARY KEY,
		template_id TEXT NOT NULL,
		template_name TEXT NOT NULL,
		status TEXT DEFAULT 'success',
		total_hosts INTEGER DEFAULT 0,
		online_count INTEGER DEFAULT 0,
		offline_count INTEGER DEFAULT 0,
		results JSONB,
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	db.Exec(`ALTER TABLE probe_history ADD COLUMN IF NOT EXISTS status TEXT DEFAULT 'success'`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_probe_history_created_at ON probe_history(created_at)`)
}

// @Summary      获取探测模板列表
// @Description  获取所有探测模板
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/probe-templates [get]
func ListProbeTemplates(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	initTemplateTables(db)

	rows, err := db.Query(`SELECT id, name, probe_type, port, timeout, COALESCE(snmp_version,'v2c'), COALESCE(community,''), COALESCE(snmp_user,''), COALESCE(snmp_auth_pwd,''), COALESCE(snmp_enc_pwd,''), enabled, COALESCE(periodic,false), COALESCE(interval_min,5), created_at FROM probe_templates ORDER BY created_at DESC`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var templates []ProbeTemplate
	for rows.Next() {
		var t ProbeTemplate
		if err := rows.Scan(&t.ID, &t.Name, &t.ProbeType, &t.Port, &t.Timeout, &t.SnmpVersion, &t.Community, &t.SnmpUser, &t.SnmpAuthPwd, &t.SnmpEncPwd, &t.Enabled, &t.Periodic, &t.IntervalMin, &t.CreatedAt); err != nil {
			continue
		}
		// 查询绑定的主机
		hostRows, err := db.Query(`SELECT host_id FROM probe_template_hosts WHERE template_id=$1`, t.ID)
		if err == nil {
			for hostRows.Next() {
				var hostID string
				if hostRows.Scan(&hostID) == nil {
					t.HostIDs = append(t.HostIDs, hostID)
				}
			}
			hostRows.Close()
		}
		if t.HostIDs == nil {
			t.HostIDs = []string{}
		}
		templates = append(templates, t)
	}

	if templates == nil {
		templates = []ProbeTemplate{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": templates})
}

// @Summary      创建探测模板
// @Description  创建新的探测模板
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        body  body  CreateTemplateRequest  true  "探测模板信息"
// @Success      201  {object}  ProbeTemplate
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/probe-templates [post]
func CreateProbeTemplate(w http.ResponseWriter, r *http.Request) {
	var req CreateTemplateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}

	if req.Name == "" || req.ProbeType == "" {
		jsonError(w, "name and probe_type are required", 400)
		return
	}

	// 根据类型设置默认端口
	if req.Port == 0 {
		if req.ProbeType == "ssh" {
			req.Port = 22
		} else if req.ProbeType == "snmp" {
			req.Port = 161
		}
	}
	if req.Timeout == 0 {
		// 探测模版没填超时时，兜底取 EXEC_TIMEOUT.probe_sec
		req.Timeout = int(execfg.Probe().Seconds())
	}

	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	initTemplateTables(db)

	t := ProbeTemplate{
		ID:          fmt.Sprintf("pt_%d", time.Now().UnixNano()),
		Name:        req.Name,
		ProbeType:   req.ProbeType,
		Port:        req.Port,
		Timeout:     req.Timeout,
		SnmpVersion: req.SnmpVersion,
		Community:   req.Community,
		SnmpUser:    req.SnmpUser,
		SnmpAuthPwd: req.SnmpAuthPwd,
		SnmpEncPwd:  req.SnmpEncPwd,
		Enabled:     true,
		HostIDs:     req.HostIDs,
		Periodic:    req.Periodic,
		IntervalMin: req.IntervalMin,
	}

	// 事务处理
	tx, err := db.Begin()
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	_, err = tx.Exec(`INSERT INTO probe_templates (id, name, probe_type, port, timeout, snmp_version, community, snmp_user, snmp_auth_pwd, snmp_enc_pwd, enabled, periodic, interval_min) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		t.ID, t.Name, t.ProbeType, t.Port, t.Timeout, t.SnmpVersion, t.Community, t.SnmpUser, t.SnmpAuthPwd, t.SnmpEncPwd, t.Enabled, t.Periodic, t.IntervalMin)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// 保存绑定的主机
	if len(t.HostIDs) > 0 {
		for _, hostID := range t.HostIDs {
			_, err = tx.Exec(`INSERT INTO probe_template_hosts (template_id, host_id) VALUES ($1, $2)`, t.ID, hostID)
			if err != nil {
				jsonError(w, err.Error(), 500)
				return
			}
		}
	}

	if err := tx.Commit(); err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// 如果启用了周期执行，启动周期任务
	if t.Periodic && t.IntervalMin > 0 {
		go StartPeriodicProbe(t.ID, t.IntervalMin)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(201)
	json.NewEncoder(w).Encode(t)
}

// @Summary      更新探测模板
// @Description  更新指定探测模板
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id    path   string                   true  "模板ID"
// @Param        body  body   CreateTemplateRequest    true  "探测模板信息"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/probe-templates/{id} [put]
func UpdateProbeTemplate(w http.ResponseWriter, r *http.Request) {
	// 从URL路径提取id: /api/surveillance/host-monitor/probe-templates/{id}
	path := r.URL.Path
	parts := strings.Split(path, "/")
	id := ""
	for i, p := range parts {
		if p == "probe-templates" && i+1 < len(parts) {
			id = parts[i+1]
			break
		}
	}
	if id == "" {
		jsonError(w, "id is required", 400)
		return
	}

	var req CreateTemplateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}

	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	initTemplateTables(db)

	tx, err := db.Begin()
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	// 更新模版
	_, err = tx.Exec(`UPDATE probe_templates SET name=$1, probe_type=$2, port=$3, timeout=$4, snmp_version=$5, community=$6, snmp_user=$7, snmp_auth_pwd=$8, snmp_enc_pwd=$9, periodic=$10, interval_min=$11 WHERE id=$12`,
		req.Name, req.ProbeType, req.Port, req.Timeout, req.SnmpVersion, req.Community, req.SnmpUser, req.SnmpAuthPwd, req.SnmpEncPwd, req.Periodic, req.IntervalMin, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// 删除旧的绑定关系
	_, err = tx.Exec(`DELETE FROM probe_template_hosts WHERE template_id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// 保存新的绑定关系
	if len(req.HostIDs) > 0 {
		for _, hostID := range req.HostIDs {
			_, err = tx.Exec(`INSERT INTO probe_template_hosts (template_id, host_id) VALUES ($1, $2)`, id, hostID)
			if err != nil {
				jsonError(w, err.Error(), 500)
				return
			}
		}
	}

	if err := tx.Commit(); err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// 更新周期任务
	if req.Periodic && req.IntervalMin > 0 {
		go StartPeriodicProbe(id, req.IntervalMin)
	} else {
		go StopPeriodicProbe(id)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
}

// @Summary      删除探测模板
// @Description  删除指定探测模板
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id   path  string  true  "模板ID"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/probe-templates/{id} [delete]
func DeleteProbeTemplate(w http.ResponseWriter, r *http.Request) {
	// 从URL路径提取id
	path := r.URL.Path
	parts := strings.Split(path, "/")
	id := ""
	for i, p := range parts {
		if p == "probe-templates" && i+1 < len(parts) {
			id = parts[i+1]
			break
		}
	}
	if id == "" {
		jsonError(w, "id is required", 400)
		return
	}

	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	_, err = db.Exec(`DELETE FROM probe_templates WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// 停止周期任务
	go StopPeriodicProbe(id)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
}

// 探测任务状态
type ProbeTask struct {
	ID         string     `json:"id"`
	TemplateID string     `json:"template_id"`
	Status     string     `json:"status"` // running, completed, failed
	TotalHosts int        `json:"total_hosts"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
}

// 全局探测任务状态
var (
	probeTasks       = make(map[string]*ProbeTask)
	probeTasksMu     sync.Mutex
	probeCleanupOnce sync.Once
)

// startProbeTaskCleanup 定期清理已完成的探测任务（超过5分钟）
func startProbeTaskCleanup() {
	probeCleanupOnce.Do(func() {
		safeGo("probe-task-cleanup", func() {
			ticker := time.NewTicker(5 * time.Minute)
			defer ticker.Stop()
			for range ticker.C {
				guardRound("probe-task-cleanup-round", func() {
					probeTasksMu.Lock()
					defer probeTasksMu.Unlock()
					cutoff := time.Now().Add(-5 * time.Minute)
					for id, task := range probeTasks {
						if task.Status == "completed" || task.Status == "failed" {
							if task.EndedAt != nil && task.EndedAt.Before(cutoff) {
								delete(probeTasks, id)
							}
						}
					}
				})
			}
		})
	})
}

// @Summary      执行探测
// @Description  对指定主机执行探测任务
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        body  body  ProbeRequest  true  "探测请求"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/probe [post]
func ProbeHosts(w http.ResponseWriter, r *http.Request) {
	var req ProbeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}

	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	initTemplateTables(db)

	// 获取探测模版
	var tmpl ProbeTemplate
	err = db.QueryRow(`SELECT id, name, probe_type, port, timeout, COALESCE(snmp_version,'v2c'), COALESCE(community,''), COALESCE(snmp_user,''), COALESCE(snmp_auth_pwd,''), COALESCE(snmp_enc_pwd,'') FROM probe_templates WHERE id=$1`, req.TemplateID).
		Scan(&tmpl.ID, &tmpl.Name, &tmpl.ProbeType, &tmpl.Port, &tmpl.Timeout, &tmpl.SnmpVersion, &tmpl.Community, &tmpl.SnmpUser, &tmpl.SnmpAuthPwd, &tmpl.SnmpEncPwd)
	if err != nil {
		jsonError(w, "Probe template not found", 404)
		return
	}

	// 获取要探测的主机
	var hostIDs []string
	if len(req.HostIDs) > 0 {
		hostIDs = req.HostIDs
	} else {
		rows, err := db.Query(`SELECT host_id FROM probe_template_hosts WHERE template_id=$1`, req.TemplateID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var hostID string
				if rows.Scan(&hostID) == nil {
					hostIDs = append(hostIDs, hostID)
				}
			}
		}
		if len(hostIDs) == 0 {
			allRows, err := db.Query(`SELECT id FROM hosts`)
			if err == nil {
				defer allRows.Close()
				for allRows.Next() {
					var hostID string
					if allRows.Scan(&hostID) == nil {
						hostIDs = append(hostIDs, hostID)
					}
				}
			}
		}
	}

	if len(hostIDs) == 0 {
		jsonError(w, "No hosts to probe", 400)
		return
	}

	// 创建探测任务ID
	taskID := fmt.Sprintf("task_%d", time.Now().UnixNano())

	// 分布式模式：提交任务到Redis队列
	if IsDistributedMode() {
		if err := SubmitProbeTask(taskID, tmpl.ID, hostIDs); err != nil {
			jsonError(w, "提交分布式任务失败: "+err.Error(), 500)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"task_id": taskID,
			"status":  "running",
			"total":   len(hostIDs),
			"mode":    "distributed",
		})
		return
	}

	// 单机模式：本地执行
	// 构建查询
	placeholders := make([]string, len(hostIDs))
	args := make([]interface{}, len(hostIDs))
	for i, id := range hostIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}

	query := fmt.Sprintf(`SELECT id, name, ip_address, port FROM hosts WHERE id IN (%s)`, strings.Join(placeholders, ","))
	rows, err := db.Query(query, args...)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var hosts []HostRecord
	for rows.Next() {
		var h HostRecord
		if err := rows.Scan(&h.ID, &h.Name, &h.IPAddress, &h.Port); err != nil {
			continue
		}
		hosts = append(hosts, h)
	}

	if len(hosts) == 0 {
		jsonError(w, "No hosts found", 400)
		return
	}

	// 创建探测任务
	task := &ProbeTask{
		ID:         taskID,
		TemplateID: tmpl.ID,
		Status:     "running",
		TotalHosts: len(hosts),
		StartedAt:  time.Now(),
	}

	startProbeTaskCleanup()

	probeTasksMu.Lock()
	probeTasks[taskID] = task
	probeTasksMu.Unlock()

	// 先创建一条"运行中"的探测历史记录
	historyID := fmt.Sprintf("ph_%d", time.Now().UnixNano())
	if _, err := db.Exec(`INSERT INTO probe_history (id, template_id, template_name, status, total_hosts, online_count, offline_count, results) VALUES ($1,$2,$3,'running',$4,0,0,'[]')`,
		historyID, tmpl.ID, tmpl.Name, len(hosts)); err != nil {
		log.Printf("[probe] create running history failed: %v", err)
	}

	// 异步执行探测
	go func() {
		results := make([]ProbeResult, len(hosts))
		var wg sync.WaitGroup
		sem := make(chan struct{}, 20)

		for i, host := range hosts {
			wg.Add(1)
			go func(idx int, h HostRecord) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				results[idx] = probeSingleHost(h, tmpl)
			}(i, host)
		}
		wg.Wait()

		// 在goroutine中创建新的数据库连接
		taskDB, err := connectDB()
		if err != nil {
			probeTasksMu.Lock()
			task.Status = "failed"
			probeTasksMu.Unlock()
			return
		}
		// 更新数据库中的主机状态
		for _, result := range results {
			taskDB.Exec(`UPDATE hosts SET status=$1 WHERE id=$2`, result.Status, result.HostID)
		}

		// 计算结果并更新探测历史
		onlineCount := 0
		offlineCount := 0
		for _, r := range results {
			if r.Status == "online" {
				onlineCount++
			} else {
				offlineCount++
			}
		}
		resultsJSON, _ := json.Marshal(results)
		taskDB.Exec(`UPDATE probe_history SET status='success', online_count=$1, offline_count=$2, results=$3 WHERE id=$4`,
			onlineCount, offlineCount, string(resultsJSON), historyID)

		// 更新任务状态
		now := time.Now()
		probeTasksMu.Lock()
		task.Status = "completed"
		task.EndedAt = &now
		probeTasksMu.Unlock()
	}()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"task_id": taskID,
		"status":  "running",
		"total":   len(hosts),
		"mode":    "standalone",
	})
}

// @Summary      获取探测任务状态
// @Description  根据任务ID获取探测任务状态
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id   path  string  true  "任务ID"
// @Success      200  {object}  ProbeTask
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /surveillance/host-monitor/probe-task/{id} [get]
func GetProbeTask(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	parts := strings.Split(path, "/")
	taskID := ""
	for i, p := range parts {
		if p == "probe-task" && i+1 < len(parts) {
			taskID = parts[i+1]
			break
		}
	}
	if taskID == "" {
		jsonError(w, "task_id is required", 400)
		return
	}

	probeTasksMu.Lock()
	task, exists := probeTasks[taskID]
	probeTasksMu.Unlock()

	if !exists {
		jsonError(w, "Task not found", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(task)
}

// @Summary      获取运行中的探测任务
// @Description  获取当前运行中的探测任务
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /surveillance/host-monitor/probe-task/running [get]
func GetRunningProbeTask(w http.ResponseWriter, r *http.Request) {
	probeTasksMu.Lock()
	defer probeTasksMu.Unlock()

	for _, task := range probeTasks {
		if task.Status == "running" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(task)
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"status": "none"})
}

// 探测单个主机
func probeSingleHost(host HostRecord, tmpl ProbeTemplate) ProbeResult {
	result := ProbeResult{
		HostID:    host.ID,
		HostName:  host.Name,
		IP:        host.IPAddress,
		Port:      tmpl.Port,
		CheckedAt: time.Now(),
	}

	timeout := time.Duration(tmpl.Timeout) * time.Second
	// 模版超时为 0（历史数据）时回落到 EXEC_TIMEOUT.probe_sec：
	// net.DialTimeout(gosnmp) 传 0 等于不设超时，会一直挂在探测协程上。
	if timeout <= 0 {
		timeout = execfg.Probe()
	}

	if tmpl.ProbeType == "snmp" {
		// SNMP探测 - 使用UDP
		return probeSNMP(host, tmpl, timeout)
	}

	// SSH探测 - 使用TCP
	probePort := tmpl.Port
	if host.Port > 0 {
		probePort = host.Port
	}

	addr := fmt.Sprintf("%s:%d", host.IPAddress, probePort)
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, timeout)
	latency := time.Since(start).Milliseconds()

	if err != nil {
		result.Status = "offline"
		result.Latency = latency
		result.Error = err.Error()
		return result
	}
	conn.Close()

	result.Status = "online"
	result.Latency = latency
	result.Port = probePort
	return result
}

func probeSNMP(host HostRecord, tmpl ProbeTemplate, timeout time.Duration) ProbeResult {
	result := ProbeResult{
		HostID:    host.ID,
		HostName:  host.Name,
		IP:        host.IPAddress,
		Port:      tmpl.Port,
		CheckedAt: time.Now(),
	}

	// SNMP默认端口161
	port := tmpl.Port
	if port == 0 {
		port = 161
	}

	// 根据SNMP版本配置
	snmp := &gosnmp.GoSNMP{
		Target:  host.IPAddress,
		Port:    uint16(port),
		Version: gosnmp.Version2c,
		Timeout: timeout,
	}

	if tmpl.SnmpVersion == "v3" {
		snmp.Version = gosnmp.Version3
		snmp.SecurityModel = gosnmp.UserSecurityModel
		snmp.MsgFlags = gosnmp.AuthPriv
		snmp.SecurityParameters = &gosnmp.UsmSecurityParameters{
			UserName:                 tmpl.SnmpUser,
			AuthenticationProtocol:   gosnmp.SHA,
			AuthenticationPassphrase: tmpl.SnmpAuthPwd,
			PrivacyProtocol:          gosnmp.AES,
			PrivacyPassphrase:        tmpl.SnmpEncPwd,
		}
	} else {
		// SNMPv2c
		snmp.Community = tmpl.Community
	}

	start := time.Now()
	err := snmp.Connect()
	latency := time.Since(start).Milliseconds()

	if err != nil {
		result.Status = "offline"
		result.Latency = latency
		result.Error = err.Error()
		result.Port = port
		return result
	}
	defer snmp.Conn.Close()

	// 查询sysDescr.0 (OID: 1.3.6.1.2.1.1.1.0)
	oid := "1.3.6.1.2.1.1.1.0"
	resultPDUs, err := snmp.Get([]string{oid})
	if err != nil {
		result.Status = "offline"
		result.Latency = latency
		result.Error = err.Error()
		result.Port = port
		return result
	}

	_ = resultPDUs // SNMP响应数据

	result.Status = "online"
	result.Latency = latency
	result.Port = port
	return result
}

// @Summary      获取探测状态
// @Description  获取所有主机的探测状态
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/probe-status [get]
func GetProbeStatus(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	rows, err := db.Query(`SELECT id, name, ip_address, port, COALESCE(status, 'unknown') FROM hosts ORDER BY created_at DESC`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	type HostStatus struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		IP     string `json:"ip"`
		Port   int    `json:"port"`
		Status string `json:"status"`
	}

	var statuses []HostStatus
	for rows.Next() {
		var h HostStatus
		if err := rows.Scan(&h.ID, &h.Name, &h.IP, &h.Port, &h.Status); err != nil {
			continue
		}
		statuses = append(statuses, h)
	}

	if statuses == nil {
		statuses = []HostStatus{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": statuses})
}

// 保存探测历史（带防重复）
func saveProbeHistory(db *sql.DB, templateID, templateName string, results []ProbeResult) {
	// 防重复：同一模板在5秒内不重复保存
	lockKey := fmt.Sprintf("probe_history_lock:%s", templateID)
	owner := TryRedisLock(lockKey, 5*time.Second)
	if owner == "" {
		log.Printf("[probe] 跳过重复保存: template=%s", templateName)
		return
	}
	defer ReleaseRedisLock(lockKey, owner)

	id := fmt.Sprintf("ph_%d", time.Now().UnixNano())

	onlineCount := 0
	offlineCount := 0
	for _, r := range results {
		if r.Status == "online" {
			onlineCount++
		} else {
			offlineCount++
		}
	}

	resultsJSON, _ := json.Marshal(results)

	db.Exec(`INSERT INTO probe_history (id, template_id, template_name, total_hosts, online_count, offline_count, results) 
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, templateID, templateName, len(results), onlineCount, offlineCount, resultsJSON)
}

// @Summary      测试SNMP连通性
// @Description  测试指定目标的SNMP连通性
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Router       /surveillance/host-monitor/test-snmp [post]
func TestSNMP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target    string `json:"target"`
		Port      int    `json:"port"`
		Version   string `json:"version"`
		Community string `json:"community"`
		Username  string `json:"username"`
		AuthPwd   string `json:"auth_pwd"`
		EncPwd    string `json:"enc_pwd"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", 400)
		return
	}

	if req.Target == "" {
		jsonError(w, "target is required", 400)
		return
	}

	port := req.Port
	if port == 0 {
		port = 161
	}

	snmp := &gosnmp.GoSNMP{
		Target:  req.Target,
		Port:    uint16(port),
		Version: gosnmp.Version2c,
		Timeout: execfg.Probe(),
	}

	if req.Version == "v3" {
		snmp.Version = gosnmp.Version3
		snmp.SecurityModel = gosnmp.UserSecurityModel
		snmp.MsgFlags = gosnmp.AuthPriv
		snmp.SecurityParameters = &gosnmp.UsmSecurityParameters{
			UserName:                 req.Username,
			AuthenticationProtocol:   gosnmp.SHA,
			AuthenticationPassphrase: req.AuthPwd,
			PrivacyProtocol:          gosnmp.AES,
			PrivacyPassphrase:        req.EncPwd,
		}
	} else {
		snmp.Community = req.Community
	}

	start := time.Now()
	err := snmp.Connect()
	latency := time.Since(start).Milliseconds()

	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   err.Error(),
			"latency": latency,
		})
		return
	}
	defer snmp.Conn.Close()

	// 查询sysDescr.0
	oid := "1.3.6.1.2.1.1.1.0"
	result, err := snmp.Get([]string{oid})
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   err.Error(),
			"latency": latency,
		})
		return
	}

	// 解析响应
	var sysDescr string
	for _, pdu := range result.Variables {
		if pdu.Name == "."+oid {
			if pdu.Type == gosnmp.OctetString {
				sysDescr = string(pdu.Value.([]byte))
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":  true,
		"latency":  latency,
		"sysDescr": sysDescr,
	})
}

// @Summary      获取探测历史列表
// @Description  获取最近50条探测历史记录
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/probe-history [get]
func ListProbeHistory(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	initTemplateTables(db)

	// 清理超过5分钟的运行中记录，标记为失败
	db.Exec(`UPDATE probe_history SET status='failed' WHERE status='running' AND created_at < NOW() - INTERVAL '5 minutes'`)

	rows, err := db.Query(`SELECT id, template_id, template_name, COALESCE(status,'success'), total_hosts, online_count, offline_count, results, created_at 
		FROM probe_history ORDER BY created_at DESC LIMIT 50`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var history []ProbeHistory
	for rows.Next() {
		var h ProbeHistory
		var resultsJSON []byte
		if err := rows.Scan(&h.ID, &h.TemplateID, &h.TemplateName, &h.Status, &h.TotalHosts, &h.OnlineCount, &h.OfflineCount, &resultsJSON, &h.CreatedAt); err != nil {
			continue
		}
		if resultsJSON != nil {
			json.Unmarshal(resultsJSON, &h.Results)
		}
		if h.Results == nil {
			h.Results = []ProbeResult{}
		}
		history = append(history, h)
	}

	if history == nil {
		history = []ProbeHistory{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": history})
}

// @Summary      获取主机探测历史
// @Description  获取指定主机的探测历史
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id   path  string  true  "主机ID"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/host/{id}/probe-history [get]
func GetHostProbeHistory(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	parts := strings.Split(path, "/")
	hostID := ""
	for i, p := range parts {
		if p == "host" && i+1 < len(parts) && parts[i+2] == "probe-history" {
			hostID = parts[i+1]
			break
		}
	}
	if hostID == "" {
		jsonError(w, "host_id is required", 400)
		return
	}

	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	initTemplateTables(db)

	// 查询该主机的探测历史
	rows, err := db.Query(`SELECT ph.id, ph.template_name, ph.created_at, ph.results 
		FROM probe_history ph 
		WHERE ph.results @> $1::jsonb
		ORDER BY ph.created_at DESC LIMIT 100`,
		fmt.Sprintf(`[{"host_id":"%s"}]`, hostID))
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	type HostProbeRecord struct {
		ID           string    `json:"id"`
		TemplateName string    `json:"template_name"`
		Status       string    `json:"status"` // online, offline
		CheckedAt    time.Time `json:"checked_at"`
	}

	var records []HostProbeRecord
	for rows.Next() {
		var r HostProbeRecord
		var resultsJSON []byte
		if err := rows.Scan(&r.ID, &r.TemplateName, &r.CheckedAt, &resultsJSON); err != nil {
			continue
		}
		// 解析results找到该主机的状态
		var results []ProbeResult
		if resultsJSON != nil {
			json.Unmarshal(resultsJSON, &results)
		}
		for _, res := range results {
			if res.HostID == hostID {
				r.Status = res.Status
				break
			}
		}
		records = append(records, r)
	}

	if records == nil {
		records = []HostProbeRecord{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": records})
}

// @Summary      删除探测历史
// @Description  删除指定的探测历史记录
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id   path  string  true  "历史ID"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/probe-history/{id} [delete]
func DeleteProbeHistory(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	parts := strings.Split(path, "/")
	id := ""
	for i, p := range parts {
		if p == "probe-history" && i+1 < len(parts) {
			id = parts[i+1]
			break
		}
	}
	if id == "" {
		jsonError(w, "id is required", 400)
		return
	}

	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	_, err = db.Exec(`DELETE FROM probe_history WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
}

// CleanupProbeHistory 清理超过指定天数的探测历史（默认保留7天）
func CleanupProbeHistory(daysToKeep int) {
	if daysToKeep <= 0 {
		daysToKeep = 7
	}
	db, err := connectDB()
	if err != nil {
		log.Printf("[probe-cleanup] Database connection failed: %v", err)
		return
	}

	result, err := db.Exec(`DELETE FROM probe_history WHERE created_at < NOW() - $1::interval`, daysToKeep)
	if err != nil {
		log.Printf("[probe-cleanup] Failed to cleanup probe history: %v", err)
		return
	}
	affected, _ := result.RowsAffected()
	if affected > 0 {
		log.Printf("[probe-cleanup] Cleaned up %d old probe history records (kept last %d days)", affected, daysToKeep)
	}
}

// CleanupDuplicateProbeHistory 清理重复的探测历史记录（保留每个模板最新的记录）
func CleanupDuplicateProbeHistory() {
	db, err := connectDB()
	if err != nil {
		log.Printf("[probe-cleanup] Database connection failed: %v", err)
		return
	}

	// 删除同一模板在10秒内创建的重复记录
	result, err := db.Exec(`
		DELETE FROM probe_history 
		WHERE id NOT IN (
			SELECT DISTINCT ON (template_id, date_trunc('second', created_at)) id
			FROM probe_history
			ORDER BY template_id, date_trunc('second', created_at), created_at DESC
		) AND created_at > NOW() - INTERVAL '1 hour'
	`)
	if err != nil {
		log.Printf("[probe-cleanup] Failed to cleanup duplicate probe history: %v", err)
		return
	}
	affected, _ := result.RowsAffected()
	if affected > 0 {
		log.Printf("[probe-cleanup] Cleaned up %d duplicate probe history records", affected)
	}
}

// periodicTask 周期执行任务管理器
type periodicTask struct {
	templateID string
	cancel     chan struct{}
}

var (
	periodicTasks   = make(map[string]*periodicTask)
	periodicTasksMu sync.Mutex
)

// StartPeriodicProbe 启动周期探测任务
func StartPeriodicProbe(templateID string, intervalMin int) {
	periodicTasksMu.Lock()
	defer periodicTasksMu.Unlock()

	// 如果已存在则先停止
	if task, exists := periodicTasks[templateID]; exists {
		close(task.cancel)
		delete(periodicTasks, templateID)
	}

	cancel := make(chan struct{})
	periodicTasks[templateID] = &periodicTask{
		templateID: templateID,
		cancel:     cancel,
	}

	safeGo("periodic-probe:"+templateID, func() {
		ticker := time.NewTicker(time.Duration(intervalMin) * time.Minute)
		defer ticker.Stop()

		log.Printf("[periodic] Started periodic probe for template %s, interval %d min", templateID, intervalMin)

		for {
			select {
			case <-ticker.C:
				// 分布式锁：确保多实例只有一个执行探测
				lockKey := fmt.Sprintf("surveillance:periodic_probe:%s", templateID)
				owner := TryRedisLock(lockKey, time.Duration(intervalMin)*time.Minute/2)
				if owner != "" {
					// 单轮 panic 不能带走该模板的周期探测（退出后不会重生）
					guardRound("periodic-probe-round", func() {
						defer ReleaseRedisLock(lockKey, owner)
						log.Printf("[periodic] Executing periodic probe for template %s", templateID)
						executeProbeTask(templateID, nil)
					})
				}
			case <-cancel:
				log.Printf("[periodic] Stopped periodic probe for template %s", templateID)
				return
			}
		}
	})
}

// StopPeriodicProbe 停止周期探测任务
func StopPeriodicProbe(templateID string) {
	periodicTasksMu.Lock()
	defer periodicTasksMu.Unlock()

	if task, exists := periodicTasks[templateID]; exists {
		close(task.cancel)
		delete(periodicTasks, templateID)
	}
}

// SyncPeriodicTasks 启动时同步所有周期任务
func SyncPeriodicTasks() {
	db, err := connectDB()
	if err != nil {
		log.Printf("[periodic] Database connection failed: %v", err)
		return
	}

	initTemplateTables(db)

	rows, err := db.Query(`SELECT id, interval_min FROM probe_templates WHERE periodic = true AND enabled = true`)
	if err != nil {
		log.Printf("[periodic] Failed to query periodic templates: %v", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var id string
		var intervalMin int
		if err := rows.Scan(&id, &intervalMin); err == nil && intervalMin > 0 {
			go StartPeriodicProbe(id, intervalMin)
		}
	}
}

// executeProbeTask 执行探测任务（供周期任务调用）
func executeProbeTask(templateID string, hostIDs []string) {
	db, err := connectDB()
	if err != nil {
		log.Printf("[periodic] Database connection failed: %v", err)
		return
	}

	initTemplateTables(db)

	var tmpl ProbeTemplate
	err = db.QueryRow(`SELECT id, name, probe_type, port, timeout, COALESCE(snmp_version,'v2c'), COALESCE(community,''), COALESCE(snmp_user,''), COALESCE(snmp_auth_pwd,''), COALESCE(snmp_enc_pwd,'') FROM probe_templates WHERE id=$1`, templateID).
		Scan(&tmpl.ID, &tmpl.Name, &tmpl.ProbeType, &tmpl.Port, &tmpl.Timeout, &tmpl.SnmpVersion, &tmpl.Community, &tmpl.SnmpUser, &tmpl.SnmpAuthPwd, &tmpl.SnmpEncPwd)
	if err != nil {
		log.Printf("[periodic] Template %s not found: %v", templateID, err)
		return
	}

	var targetHostIDs []string
	if len(hostIDs) > 0 {
		targetHostIDs = hostIDs
	} else {
		rows, err := db.Query(`SELECT host_id FROM probe_template_hosts WHERE template_id=$1`, templateID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var hostID string
				if rows.Scan(&hostID) == nil {
					targetHostIDs = append(targetHostIDs, hostID)
				}
			}
		}
	}

	if len(targetHostIDs) == 0 {
		log.Printf("[periodic] No hosts bound to template %s", templateID)
		return
	}

	placeholders := make([]string, len(targetHostIDs))
	args := make([]interface{}, len(targetHostIDs))
	for i, id := range targetHostIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := fmt.Sprintf(`SELECT id, name, ip_address, port FROM hosts WHERE id IN (%s)`, strings.Join(placeholders, ","))
	hostRows, err := db.Query(query, args...)
	if err != nil {
		log.Printf("[periodic] Failed to query hosts: %v", err)
		return
	}
	defer hostRows.Close()

	var hosts []HostRecord
	for hostRows.Next() {
		var h HostRecord
		if err := hostRows.Scan(&h.ID, &h.Name, &h.IPAddress, &h.Port); err == nil {
			hosts = append(hosts, h)
		}
	}

	var results []ProbeResult
	var onlineCount, offlineCount int
	for _, host := range hosts {
		result := probeSingleHost(host, tmpl)
		results = append(results, result)
		if result.Status == "online" {
			onlineCount++
		} else {
			offlineCount++
		}
	}

	// 使用统一的保存函数（带防重复）
	saveProbeHistory(db, templateID, tmpl.Name, results)
}
