package surveillance

import (
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// 并发控制：最多同时执行 30 个拨测任务
const maxConcurrentProbes = 30

var probeSemaphore = make(chan struct{}, maxConcurrentProbes)
var probeWg sync.WaitGroup

// 周期任务跟踪，支持停止
type webProbeTask struct {
	cancel chan struct{}
}

var (
	webProbePeriodicTasks   = make(map[string]*webProbeTask)
	webProbePeriodicTasksMu sync.Mutex
)

type WebProbe struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	URL                  string   `json:"url"`
	Method               string   `json:"method"`
	Timeout              int      `json:"timeout"`
	Keyword              string   `json:"keyword"`
	ExpectedStatus       int      `json:"expected_status"`
	Interval             int      `json:"interval"`
	Enabled              bool     `json:"enabled"`
	AuthType             string   `json:"auth_type"`
	AuthUser             string   `json:"auth_user"`
	AuthPass             string   `json:"auth_pass"`
	AuthToken            string   `json:"auth_token"`
	AuthHeaderName       string   `json:"auth_header_name"`
	AuthHeaderValue      string   `json:"auth_header_value"`
	NotifyOnSuccess      bool     `json:"notify_on_success"`
	NotificationChannels []string `json:"notification_channels"`
	Status               string   `json:"status"`
	LastCheckAt          string   `json:"last_check_at"`
	LastStatusCode       int      `json:"last_status_code"`
	LastLatency          int      `json:"last_latency"`
	LastResponse         string   `json:"last_response"`
	LastError            string   `json:"last_error"`
	CreatedAt            string   `json:"created_at"`
	UpdatedAt            string   `json:"updated_at"`
}

type WebProbeRecord struct {
	ID         string `json:"id"`
	ProbeID    string `json:"probe_id"`
	StatusCode int    `json:"status_code"`
	Latency    int    `json:"latency"`
	Response   string `json:"response"`
	Error      string `json:"error"`
	Matched    bool   `json:"matched"`
	CreatedAt  string `json:"created_at"`
}

func initWebProbeTables(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS web_probes (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		url TEXT NOT NULL,
		method TEXT DEFAULT 'GET',
		timeout INTEGER DEFAULT 10,
		keyword TEXT DEFAULT '',
		expected_status INTEGER DEFAULT 200,
		interval INTEGER DEFAULT 60,
		enabled BOOLEAN DEFAULT true,
		status TEXT DEFAULT 'unknown',
		last_check_at TEXT DEFAULT '',
		last_status_code INTEGER DEFAULT 0,
		last_latency INTEGER DEFAULT 0,
		last_response TEXT DEFAULT '',
		last_error TEXT DEFAULT '',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	// 添加认证相关列（如果不存在）
	db.Exec(`ALTER TABLE web_probes ADD COLUMN IF NOT EXISTS auth_type TEXT DEFAULT 'none'`)
	db.Exec(`ALTER TABLE web_probes ADD COLUMN IF NOT EXISTS auth_user TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE web_probes ADD COLUMN IF NOT EXISTS auth_pass TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE web_probes ADD COLUMN IF NOT EXISTS auth_token TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE web_probes ADD COLUMN IF NOT EXISTS auth_header_name TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE web_probes ADD COLUMN IF NOT EXISTS auth_header_value TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE web_probes ADD COLUMN IF NOT EXISTS notification_channels JSONB DEFAULT '[]'`)
	db.Exec(`ALTER TABLE web_probes ADD COLUMN IF NOT EXISTS notify_on_success BOOLEAN DEFAULT false`)
	db.Exec(`CREATE TABLE IF NOT EXISTS web_probe_records (
		id TEXT PRIMARY KEY,
		probe_id TEXT NOT NULL,
		status_code INTEGER DEFAULT 0,
		latency INTEGER DEFAULT 0,
		response TEXT DEFAULT '',
		error TEXT DEFAULT '',
		matched BOOLEAN DEFAULT false,
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`)

	db.Exec(`CREATE INDEX IF NOT EXISTS idx_web_probe_records_probe_id ON web_probe_records(probe_id)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_web_probe_records_created_at ON web_probe_records(created_at)`)
}

// @Summary      获取网页拨测列表
// @Description  获取所有网页拨测任务
// @Tags         网页拨测
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/web-probes [get]
func ListWebProbes(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initWebProbeTables(db)

	rows, err := db.Query(`SELECT id, name, url, method, timeout, keyword, expected_status, interval, enabled, 
		COALESCE(auth_type,'none'), COALESCE(auth_user,''), COALESCE(auth_pass,''), COALESCE(auth_token,''), COALESCE(auth_header_name,''), COALESCE(auth_header_value,''),
		COALESCE(notification_channels,'{}'), COALESCE(notify_on_success,false),
		status, COALESCE(last_check_at,''), last_status_code, last_latency, COALESCE(last_response,''), COALESCE(last_error,''), 
		created_at, updated_at FROM web_probes ORDER BY created_at DESC`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []WebProbe
	for rows.Next() {
		var p WebProbe
		var channelsJSON string
		if err := rows.Scan(&p.ID, &p.Name, &p.URL, &p.Method, &p.Timeout, &p.Keyword, &p.ExpectedStatus, &p.Interval,
			&p.Enabled, &p.AuthType, &p.AuthUser, &p.AuthPass, &p.AuthToken, &p.AuthHeaderName, &p.AuthHeaderValue,
			&channelsJSON, &p.NotifyOnSuccess,
			&p.Status, &p.LastCheckAt, &p.LastStatusCode, &p.LastLatency, &p.LastResponse, &p.LastError,
			&p.CreatedAt, &p.UpdatedAt); err != nil {
			log.Printf("[web-probe] scan error: %v", err)
			continue
		}
		json.Unmarshal([]byte(channelsJSON), &p.NotificationChannels)
		if p.NotificationChannels == nil {
			p.NotificationChannels = []string{}
		}
		items = append(items, p)
	}
	if items == nil {
		items = []WebProbe{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}

// @Summary      创建网页拨测
// @Description  创建一个新的网页拨测任务
// @Tags         网页拨测
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "拨测配置"
// @Success      201   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/web-probes [post]
func CreateWebProbe(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initWebProbeTables(db)

	var body struct {
		Name                 string   `json:"name"`
		URL                  string   `json:"url"`
		Method               string   `json:"method"`
		Timeout              int      `json:"timeout"`
		Keyword              string   `json:"keyword"`
		ExpectedStatus       int      `json:"expected_status"`
		Interval             int      `json:"interval"`
		AuthType             string   `json:"auth_type"`
		AuthUser             string   `json:"auth_user"`
		AuthPass             string   `json:"auth_pass"`
		AuthToken            string   `json:"auth_token"`
		AuthHeaderName       string   `json:"auth_header_name"`
		AuthHeaderValue      string   `json:"auth_header_value"`
		NotificationChannels []string `json:"notification_channels"`
		NotifyOnSuccess      bool     `json:"notify_on_success"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		jsonError(w, "名称不能为空", 400)
		return
	}
	if body.URL == "" {
		jsonError(w, "URL不能为空", 400)
		return
	}
	if body.Method == "" {
		body.Method = "GET"
	}
	if body.Timeout == 0 {
		body.Timeout = 10
	}
	if body.ExpectedStatus == 0 {
		body.ExpectedStatus = 200
	}
	if body.AuthType == "" {
		body.AuthType = "none"
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	// 序列化 notification_channels 为 JSON
	channelsJSON, _ := json.Marshal(body.NotificationChannels)
	if channelsJSON == nil {
		channelsJSON = []byte("[]")
	}

	_, err = db.Exec(`INSERT INTO web_probes (id, name, url, method, timeout, keyword, expected_status, interval, enabled,
		auth_type, auth_user, auth_pass, auth_token, auth_header_name, auth_header_value, notification_channels, notify_on_success, status, created_at, updated_at) 
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,true,$9,$10,$11,$12,$13,$14,$15,$16,'unknown',$17,$18)`,
		id, body.Name, body.URL, body.Method, body.Timeout, body.Keyword, body.ExpectedStatus, body.Interval,
		body.AuthType, body.AuthUser, body.AuthPass, body.AuthToken, body.AuthHeaderName, body.AuthHeaderValue,
		channelsJSON, body.NotifyOnSuccess, now, now)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	if body.Interval > 0 {
		go startPeriodicWebProbe(id, body.Interval)
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]interface{}{"id": id})
}

// @Summary      更新网页拨测
// @Description  更新指定的网页拨测任务
// @Tags         网页拨测
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "拨测 ID"
// @Param        body  body      object  true  "拨测配置"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/web-probes/{id} [put]
func UpdateWebProbe(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initWebProbeTables(db)

	var body struct {
		Name                 string   `json:"name"`
		URL                  string   `json:"url"`
		Method               string   `json:"method"`
		Timeout              int      `json:"timeout"`
		Keyword              string   `json:"keyword"`
		ExpectedStatus       int      `json:"expected_status"`
		Interval             int      `json:"interval"`
		Enabled              *bool    `json:"enabled"`
		AuthType             string   `json:"auth_type"`
		AuthUser             string   `json:"auth_user"`
		AuthPass             string   `json:"auth_pass"`
		AuthToken            string   `json:"auth_token"`
		AuthHeaderName       string   `json:"auth_header_name"`
		AuthHeaderValue      string   `json:"auth_header_value"`
		NotificationChannels []string `json:"notification_channels"`
		NotifyOnSuccess      bool     `json:"notify_on_success"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		jsonError(w, "名称不能为空", 400)
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}

	// 序列化 notification_channels 为 JSON
	channelsJSON, _ := json.Marshal(body.NotificationChannels)
	if channelsJSON == nil {
		channelsJSON = []byte("[]")
	}

	result, err := db.Exec(`UPDATE web_probes SET name=$1, url=$2, method=$3, timeout=$4, keyword=$5, expected_status=$6, interval=$7, enabled=$8, updated_at=$9,
		auth_type=$10, auth_user=$11, auth_pass=$12, auth_token=$13, auth_header_name=$14, auth_header_value=$15, notification_channels=$16, notify_on_success=$17 WHERE id=$18`,
		body.Name, body.URL, body.Method, body.Timeout, body.Keyword, body.ExpectedStatus, body.Interval, enabled, now,
		body.AuthType, body.AuthUser, body.AuthPass, body.AuthToken, body.AuthHeaderName, body.AuthHeaderValue,
		channelsJSON, body.NotifyOnSuccess, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		jsonError(w, "拨测不存在", 404)
		return
	}

	if enabled && body.Interval > 0 {
		go startPeriodicWebProbe(id, body.Interval)
	} else {
		stopPeriodicWebProbe(id)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

// @Summary      删除网页拨测
// @Description  删除指定的网页拨测任务
// @Tags         网页拨测
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "拨测 ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/web-probes/{id} [delete]
func DeleteWebProbe(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initWebProbeTables(db)

	stopPeriodicWebProbe(id)

	db.Exec(`DELETE FROM web_probe_records WHERE probe_id=$1`, id)
	result, err := db.Exec(`DELETE FROM web_probes WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		jsonError(w, "拨测不存在", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

// @Summary      运行网页拨测
// @Description  手动触发执行指定的网页拨测任务
// @Tags         网页拨测
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "拨测 ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/web-probes/{id}/run [post]
func RunWebProbe(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initWebProbeTables(db)

	var p WebProbe
	var channelsJSON string
	err = db.QueryRow(`SELECT id, name, url, method, timeout, keyword, expected_status, COALESCE(notification_channels::text,'[]'), COALESCE(notify_on_success,false) FROM web_probes WHERE id=$1`, id).
		Scan(&p.ID, &p.Name, &p.URL, &p.Method, &p.Timeout, &p.Keyword, &p.ExpectedStatus, &channelsJSON, &p.NotifyOnSuccess)
	if err != nil {
		jsonError(w, "拨测不存在", 404)
		return
	}
	json.Unmarshal([]byte(channelsJSON), &p.NotificationChannels)
	if p.NotificationChannels == nil {
		p.NotificationChannels = []string{}
	}

	result := executeWebProbe(p)
	now := time.Now().UTC().Format(time.RFC3339)

	db.Exec(`UPDATE web_probes SET status=$1, last_check_at=$2, last_status_code=$3, last_latency=$4, last_response=$5, last_error=$6, updated_at=$7 WHERE id=$8`,
		result["status"], now, result["status_code"], result["latency"], result["response"], result["error"], now, id)

	recordID := uuid.New().String()
	db.Exec(`INSERT INTO web_probe_records (id, probe_id, status_code, latency, response, error, matched, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		recordID, id, result["status_code"], result["latency"], result["response"], result["error"], result["matched"], now)

	// 发送通知：失败时发送，或成功时如果开启了成功通知也发送
	if (!result["matched"].(bool) || p.NotifyOnSuccess) && len(p.NotificationChannels) > 0 {
		status := "失败"
		if result["matched"].(bool) {
			status = "成功"
		}
		msg := fmt.Sprintf("【网页拨测】\n拨测名称: %s\n拨测状态: %s\n目标URL: %s\n状态码: %v\n响应延迟: %vms",
			p.Name, status, p.URL, result["status_code"], result["latency"])
		if errMsg, _ := result["error"].(string); errMsg != "" {
			msg += fmt.Sprintf("\n错误信息: %s", errMsg)
		}
		go sendNotificationViaHTTP(db, msg, p.NotificationChannels)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// @Summary      获取网页拨测记录
// @Description  获取指定网页拨测任务的执行记录
// @Tags         网页拨测
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "拨测 ID"
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/web-probes/{id}/records [get]
func ListWebProbeRecords(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initWebProbeTables(db)

	rows, err := db.Query(`SELECT id, probe_id, status_code, latency, COALESCE(response,''), COALESCE(error,''), matched, created_at 
		FROM web_probe_records WHERE probe_id=$1 ORDER BY created_at DESC LIMIT 100`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []WebProbeRecord
	for rows.Next() {
		var rec WebProbeRecord
		if err := rows.Scan(&rec.ID, &rec.ProbeID, &rec.StatusCode, &rec.Latency, &rec.Response, &rec.Error, &rec.Matched, &rec.CreatedAt); err != nil {
			continue
		}
		items = append(items, rec)
	}
	if items == nil {
		items = []WebProbeRecord{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}

// GetLatestWebProbes 获取最新的网页拨测任务（供监控页面使用）
func GetLatestWebProbes(limit int) []WebProbe {
	db, err := connectDB()
	if err != nil {
		return []WebProbe{}
	}
	initWebProbeTables(db)

	rows, err := db.Query(`SELECT id, name, url, method, timeout, keyword, expected_status, interval, enabled,
		status, last_check_at, last_status_code, last_latency, last_error, created_at, updated_at
		FROM web_probes 
		WHERE last_check_at IS NOT NULL 
		ORDER BY last_check_at DESC 
		LIMIT $1`, limit)
	if err != nil {
		return []WebProbe{}
	}
	defer rows.Close()

	var items []WebProbe
	for rows.Next() {
		var p WebProbe
		err := rows.Scan(&p.ID, &p.Name, &p.URL, &p.Method, &p.Timeout, &p.Keyword, &p.ExpectedStatus,
			&p.Interval, &p.Enabled, &p.Status, &p.LastCheckAt, &p.LastStatusCode, &p.LastLatency,
			&p.LastError, &p.CreatedAt, &p.UpdatedAt)
		if err != nil {
			continue
		}
		items = append(items, p)
	}
	if items == nil {
		items = []WebProbe{}
	}
	return items
}

func executeWebProbe(p WebProbe) map[string]interface{} {
	start := time.Now()

	client := &http.Client{
		Timeout: time.Duration(p.Timeout) * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	req, err := http.NewRequest(p.Method, p.URL, nil)
	if err != nil {
		return map[string]interface{}{
			"status":      "error",
			"status_code": 0,
			"latency":     0,
			"response":    "",
			"error":       err.Error(),
			"matched":     false,
		}
	}

	req.Header.Set("User-Agent", "WebProbe/1.0")
	req.Header.Set("Accept", "*/*")

	switch p.AuthType {
	case "basic":
		if p.AuthUser != "" || p.AuthPass != "" {
			req.SetBasicAuth(p.AuthUser, p.AuthPass)
		}
	case "bearer":
		if p.AuthToken != "" {
			req.Header.Set("Authorization", "Bearer "+p.AuthToken)
		}
	case "api_key":
		if p.AuthHeaderName != "" && p.AuthHeaderValue != "" {
			req.Header.Set(p.AuthHeaderName, p.AuthHeaderValue)
		}
	}

	resp, err := client.Do(req)
	latency := int(time.Since(start).Milliseconds())

	if err != nil {
		return map[string]interface{}{
			"status":      "error",
			"status_code": 0,
			"latency":     latency,
			"response":    "",
			"error":       err.Error(),
			"matched":     false,
		}
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	response := string(bodyBytes)

	statusCode := resp.StatusCode
	status := "success"
	if statusCode != p.ExpectedStatus {
		status = "mismatch"
	}

	matched := statusCode == p.ExpectedStatus
	if matched && p.Keyword != "" {
		matched = strings.Contains(response, p.Keyword)
		if !matched {
			status = "keyword_mismatch"
		}
	}

	return map[string]interface{}{
		"status":      status,
		"status_code": statusCode,
		"latency":     latency,
		"response":    response,
		"error":       "",
		"matched":     matched,
	}
}

func truncateString(s string, maxLen int) string {
	if len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}

// SyncWebProbeTasks 启动时同步所有启用的网页拨测定时任务
func SyncWebProbeTasks() {
	db, err := connectDB()
	if err != nil {
		log.Printf("[web-probe] Database connection failed: %v", err)
		return
	}
	initWebProbeTables(db)

	rows, err := db.Query(`SELECT id, name, interval FROM web_probes WHERE enabled = true AND interval > 0`)
	if err != nil {
		log.Printf("[web-probe] Failed to query web probes: %v", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var id, name string
		var interval int
		if err := rows.Scan(&id, &name, &interval); err == nil && interval > 0 {
			log.Printf("[web-probe] Starting periodic probe: %s (interval: %ds)", name, interval)
			go startPeriodicWebProbe(id, interval)
		}
	}
}

// stopPeriodicWebProbe 停止指定拨测的周期任务
func stopPeriodicWebProbe(probeID string) {
	webProbePeriodicTasksMu.Lock()
	defer webProbePeriodicTasksMu.Unlock()

	if task, exists := webProbePeriodicTasks[probeID]; exists {
		close(task.cancel)
		delete(webProbePeriodicTasks, probeID)
		log.Printf("[web-probe] Stopped periodic probe: %s", probeID)
	}
}

// startPeriodicWebProbe 为单个拨测任务启动定时执行
func startPeriodicWebProbe(probeID string, intervalSec int) {
	webProbePeriodicTasksMu.Lock()
	// 先停止已有任务
	if task, exists := webProbePeriodicTasks[probeID]; exists {
		close(task.cancel)
		delete(webProbePeriodicTasks, probeID)
	}

	cancel := make(chan struct{})
	webProbePeriodicTasks[probeID] = &webProbeTask{cancel: cancel}
	webProbePeriodicTasksMu.Unlock()

	safeGo("web-probe:"+probeID, func() {
		ticker := time.NewTicker(time.Duration(intervalSec) * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				// 先取信号量再抢分布式锁：反过来时，一批拨测会持着锁干等槽位，
				// 锁 TTL 到期后下一周期又抢一次，等于空转占锁。
				select {
				case probeSemaphore <- struct{}{}:
				case <-cancel:
					log.Printf("[web-probe] Periodic probe stopped while waiting for a slot: %s", probeID)
					return
				}
				select {
				case <-cancel:
					<-probeSemaphore
					return
				default:
				}

				lockKey := fmt.Sprintf("surveillance:web_probe:%s", probeID)
				lockTTL := time.Duration(intervalSec) * time.Second / 2
				if lockTTL < 10*time.Second {
					lockTTL = 10 * time.Second
				}
				// 分布式锁：确保多实例只有一个执行拨测
				owner := TryRedisLock(lockKey, lockTTL)
				if owner == "" {
					<-probeSemaphore // 没抢到锁，立刻还槽位
					continue
				}

				probeWg.Add(1)
				safeGo("web-probe-run:"+probeID, func() {
					defer probeWg.Done()
					defer func() { <-probeSemaphore }()
					defer ReleaseRedisLock(lockKey, owner)
					executeAndSaveProbe(probeID)
				})
			case <-cancel:
				log.Printf("[web-probe] Periodic probe stopped: %s", probeID)
				return
			}
		}
	})
}

// executeAndSaveProbe 执行拨测并保存结果
func executeAndSaveProbe(probeID string) {
	db, err := connectDB()
	if err != nil {
		log.Printf("[web-probe] Database connection failed for probe %s: %v", probeID, err)
		return
	}
	initWebProbeTables(db)

	var p WebProbe
	var channelsJSON string
	err = db.QueryRow(`SELECT id, name, url, method, timeout, keyword, expected_status, interval, enabled,
		COALESCE(auth_type,'none'), COALESCE(auth_user,''), COALESCE(auth_pass,''), COALESCE(auth_token,''), COALESCE(auth_header_name,''), COALESCE(auth_header_value,''),
		COALESCE(notification_channels::text,'[]'), COALESCE(notify_on_success,false)
		FROM web_probes WHERE id=$1 AND enabled=true`, probeID).
		Scan(&p.ID, &p.Name, &p.URL, &p.Method, &p.Timeout, &p.Keyword, &p.ExpectedStatus, &p.Interval,
			&p.Enabled, &p.AuthType, &p.AuthUser, &p.AuthPass, &p.AuthToken, &p.AuthHeaderName, &p.AuthHeaderValue,
			&channelsJSON, &p.NotifyOnSuccess)
	if err != nil {
		return
	}
	json.Unmarshal([]byte(channelsJSON), &p.NotificationChannels)
	if p.NotificationChannels == nil {
		p.NotificationChannels = []string{}
	}

	result := executeWebProbe(p)
	now := time.Now().UTC().Format(time.RFC3339)

	db.Exec(`UPDATE web_probes SET status=$1, last_check_at=$2, last_status_code=$3, last_latency=$4, last_response=$5, last_error=$6, updated_at=$7 WHERE id=$8`,
		result["status"], now, result["status_code"], result["latency"], result["response"], result["error"], now, probeID)

	recordID := uuid.New().String()
	db.Exec(`INSERT INTO web_probe_records (id, probe_id, status_code, latency, response, error, matched, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		recordID, probeID, result["status_code"], result["latency"], result["response"], result["error"], result["matched"], now)

	// 发送通知：失败时发送，或成功时如果开启了成功通知也发送
	if (!result["matched"].(bool) || p.NotifyOnSuccess) && len(p.NotificationChannels) > 0 {
		status := "失败"
		if result["matched"].(bool) {
			status = "成功"
		}
		msg := fmt.Sprintf("【网页拨测】\n拨测名称: %s\n拨测状态: %s\n目标URL: %s\n状态码: %v\n响应延迟: %vms",
			p.Name, status, p.URL, result["status_code"], result["latency"])
		if errMsg, _ := result["error"].(string); errMsg != "" {
			msg += fmt.Sprintf("\n错误信息: %s", errMsg)
		}
		go sendNotificationViaHTTP(db, msg, p.NotificationChannels)
	}

	// 保留最近7天记录
	db.Exec(`DELETE FROM web_probe_records WHERE created_at < NOW() - INTERVAL '7 days'`, probeID)

	log.Printf("[web-probe] Probe %s executed: status=%v, code=%v", p.Name, result["status"], result["status_code"])
}
