package surveillance

import (
	"bytes"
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

	"cmdb-server/internal/agentnet"
)

type SnmpInstallRecord struct {
	ID        string    `json:"id"`
	HostIDs   []string  `json:"host_ids"`
	HostNames []string  `json:"host_names"`
	HostIPs   []string  `json:"host_ips"`
	YumConfig string    `json:"yum_config"`
	Status    string    `json:"status"`
	Operator  string    `json:"operator"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type SnmpInstallHostLog struct {
	ID         string     `json:"id"`
	InstallID  string     `json:"install_id"`
	HostID     string     `json:"host_id"`
	HostName   string     `json:"host_name"`
	HostIP     string     `json:"host_ip"`
	Status     string     `json:"status"`
	Output     string     `json:"output"`
	Error      string     `json:"error"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

type snmpInstallHost struct {
	ID       string
	Name     string
	IP       string
	Username string
	Password string
	Port     int
	Type     string // "host" or "agent"
}

func InitSnmpInstallTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS snmp_install_records (
		id TEXT PRIMARY KEY,
		host_ids TEXT NOT NULL,
		host_names TEXT DEFAULT '',
		host_ips TEXT DEFAULT '',
		yum_config TEXT DEFAULT '',
		status TEXT DEFAULT 'pending',
		operator TEXT DEFAULT '',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	db.Exec(`CREATE TABLE IF NOT EXISTS snmp_install_host_logs (
		id TEXT PRIMARY KEY,
		install_id TEXT NOT NULL,
		host_id TEXT NOT NULL,
		host_name TEXT DEFAULT '',
		host_ip TEXT DEFAULT '',
		status TEXT DEFAULT 'pending',
		output TEXT DEFAULT '',
		error_msg TEXT DEFAULT '',
		started_at TIMESTAMPTZ,
		finished_at TIMESTAMPTZ
	)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_snmp_install_host_logs_install_id ON snmp_install_host_logs(install_id)`)

	db.Exec(`CREATE TABLE IF NOT EXISTS snmp_yum_sources (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		os_version TEXT NOT NULL,
		content TEXT NOT NULL,
		is_default BOOLEAN DEFAULT false,
		enabled BOOLEAN DEFAULT true,
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	// 添加 enabled 字段（如果不存在）
	db.Exec(`ALTER TABLE snmp_yum_sources ADD COLUMN IF NOT EXISTS enabled BOOLEAN DEFAULT true`)
	// 插入默认yum源
	var cnt int
	db.QueryRow(`SELECT COUNT(*) FROM snmp_yum_sources`).Scan(&cnt)
	if cnt == 0 {
		db.Exec(`INSERT INTO snmp_yum_sources (id, name, os_version, content, is_default) VALUES
			('centos6', 'CentOS 6', 'centos6', '[lx_cmdb]\nname=lx_cmdb\nbaseurl=http://mirrors.aliyun.com/centos/6/os/x86_64/\nenabled=1\ngpgcheck=0', true),
			('centos7', 'CentOS 7', 'centos7', '[lx_cmdb]\nname=lx_cmdb\nbaseurl=http://mirrors.aliyun.com/centos/7/os/x86_64/\nenabled=1\ngpgcheck=0', true),
			('centos8', 'CentOS 8', 'centos8', '[lx_cmdb]\nname=lx_cmdb\nbaseurl=http://mirrors.aliyun.com/centos/8/BaseOS/x86_64/\nenabled=1\ngpgcheck=0', true)`)
	}
}

type SnmpYumSource struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	OsVersion string    `json:"os_version"`
	Content   string    `json:"content"`
	IsDefault bool      `json:"is_default"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// @Summary      获取SNMP yum源列表
// @Description  获取所有SNMP yum源配置
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/snmp-yum-sources [get]
func ListSnmpYumSources(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`SELECT id, name, os_version, content, is_default, enabled, created_at, updated_at FROM snmp_yum_sources ORDER BY is_default DESC, created_at DESC`)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
		return
	}
	defer rows.Close()

	var items []SnmpYumSource
	for rows.Next() {
		var s SnmpYumSource
		rows.Scan(&s.ID, &s.Name, &s.OsVersion, &s.Content, &s.IsDefault, &s.Enabled, &s.CreatedAt, &s.UpdatedAt)
		items = append(items, s)
	}
	if items == nil {
		items = []SnmpYumSource{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}

// @Summary      创建SNMP yum源
// @Description  创建新的SNMP yum源配置
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        body  body  SnmpYumSource  true  "yum源信息"
// @Success      200  {object}  SnmpYumSource
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/snmp-yum-sources [post]
func CreateSnmpYumSource(w http.ResponseWriter, r *http.Request) {
	var s SnmpYumSource
	if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
		http.Error(w, `{"error":"invalid request"}`, 400)
		return
	}
	if s.Name == "" || s.Content == "" {
		http.Error(w, `{"error":"名称和内容不能为空"}`, 400)
		return
	}
	s.ID = uuid.New().String()
	_, err := DB.Exec(`INSERT INTO snmp_yum_sources (id, name, os_version, content, is_default, enabled) VALUES ($1, $2, $3, $4, $5, $6)`,
		s.ID, s.Name, s.OsVersion, s.Content, s.IsDefault, s.Enabled)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s)
}

// @Summary      更新SNMP yum源
// @Description  更新指定的SNMP yum源配置
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id    path   string         true  "yum源ID"
// @Param        body  body   SnmpYumSource  true  "yum源信息"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/snmp-yum-sources/{id} [put]
func UpdateSnmpYumSource(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]
	var s SnmpYumSource
	if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
		http.Error(w, `{"error":"invalid request"}`, 400)
		return
	}
	_, err := DB.Exec(`UPDATE snmp_yum_sources SET name=$1, os_version=$2, content=$3, is_default=$4, enabled=$5, updated_at=NOW() WHERE id=$6`,
		s.Name, s.OsVersion, s.Content, s.IsDefault, s.Enabled, id)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
		return
	}
	w.WriteHeader(200)
}

// @Summary      删除SNMP yum源
// @Description  删除指定的SNMP yum源
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id   path  string  true  "yum源ID"
// @Success      200  {object}  map[string]any
// @Router       /surveillance/snmp-yum-sources/{id} [delete]
func DeleteSnmpYumSource(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]
	DB.Exec(`DELETE FROM snmp_yum_sources WHERE id=$1 AND is_default=false`, id)
	w.WriteHeader(200)
}

// @Summary      获取SNMP安装记录列表
// @Description  获取最新的SNMP安装记录
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/snmp-installs [get]
func ListSnmpInstalls(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`SELECT id, host_ids, host_names, host_ips, yum_config, status, operator, created_at, updated_at FROM snmp_install_records ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
		return
	}
	defer rows.Close()

	var records []SnmpInstallRecord
	for rows.Next() {
		var rec SnmpInstallRecord
		var hostIDs, hostNames, hostIPs string
		if err := rows.Scan(&rec.ID, &hostIDs, &hostNames, &hostIPs, &rec.YumConfig, &rec.Status, &rec.Operator, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
			log.Printf("[snmp-install] scan failed: %v", err)
			continue
		}
		rec.HostIDs = strings.Split(hostIDs, ",")
		if hostNames != "" {
			rec.HostNames = strings.Split(hostNames, ",")
		}
		if hostIPs != "" {
			rec.HostIPs = strings.Split(hostIPs, ",")
		}
		records = append(records, rec)
	}
	if records == nil {
		records = []SnmpInstallRecord{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": records})
}

// @Summary      获取SNMP安装记录详情
// @Description  根据ID获取SNMP安装记录详情
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id   path  string  true  "安装记录ID"
// @Success      200  {object}  SnmpInstallRecord
// @Failure      404  {object}  map[string]string
// @Router       /surveillance/snmp-installs/{id} [get]
func GetSnmpInstall(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	var rec SnmpInstallRecord
	var hostIDs, hostNames, hostIPs string
	err := DB.QueryRow(`SELECT id, host_ids, host_names, host_ips, yum_config, status, operator, created_at, updated_at FROM snmp_install_records WHERE id=$1`, id).
		Scan(&rec.ID, &hostIDs, &hostNames, &hostIPs, &rec.YumConfig, &rec.Status, &rec.Operator, &rec.CreatedAt, &rec.UpdatedAt)
	if err != nil {
		http.Error(w, `{"error":"not found"}`, 404)
		return
	}
	rec.HostIDs = strings.Split(hostIDs, ",")
	if hostNames != "" {
		rec.HostNames = strings.Split(hostNames, ",")
	}
	if hostIPs != "" {
		rec.HostIPs = strings.Split(hostIPs, ",")
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(rec)
}

// @Summary      获取SNMP安装主机日志
// @Description  获取指定安装记录的主机安装日志
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id   path  string  true  "安装记录ID"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/snmp-installs/{id}/logs [get]
func GetSnmpInstallHostLogs(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	rows, err := DB.Query(`SELECT id, install_id, host_id, host_name, host_ip, status, output, error_msg, started_at, finished_at FROM snmp_install_host_logs WHERE install_id=$1 ORDER BY started_at`, id)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
		return
	}
	defer rows.Close()

	var logs []SnmpInstallHostLog
	for rows.Next() {
		var l SnmpInstallHostLog
		rows.Scan(&l.ID, &l.InstallID, &l.HostID, &l.HostName, &l.HostIP, &l.Status, &l.Output, &l.Error, &l.StartedAt, &l.FinishedAt)
		logs = append(logs, l)
	}
	if logs == nil {
		logs = []SnmpInstallHostLog{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": logs})
}

type SnmpInstallRequest struct {
	HostIDs   []string `json:"host_ids"`
	AgentIDs  []string `json:"agent_ids"`
	YumConfig string   `json:"yum_config"`
	OsVersion string   `json:"os_version"`
}

// @Summary      启动SNMP安装
// @Description  启动对指定主机的SNMP安装任务
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        body  body  SnmpInstallRequest  true  "安装请求"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/snmp-installs [post]
func StartSnmpInstall(w http.ResponseWriter, r *http.Request) {
	var req SnmpInstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request"}`, 400)
		return
	}
	if len(req.HostIDs) == 0 && len(req.AgentIDs) == 0 {
		http.Error(w, `{"error":"请选择至少一台主机或Agent"}`, 400)
		return
	}
	if req.YumConfig == "" {
		req.YumConfig = "[lx_cmdb]\nname=lx_cmdb\nbaseurl=http://mirrors.aliyun.com/centos/\nenabled=1\ngpgcheck=0"
	}

	installID := uuid.New().String()

	var hosts []snmpInstallHost
	var hostNames, hostIPs []string
	seenIPs := make(map[string]bool)

	// 直接选择的主机
	if len(req.HostIDs) > 0 {
		placeholders := make([]string, len(req.HostIDs))
		args := make([]interface{}, len(req.HostIDs))
		for i, id := range req.HostIDs {
			placeholders[i] = fmt.Sprintf("$%d", i+1)
			args[i] = id
		}
		query := fmt.Sprintf("SELECT id, name, ip_address, COALESCE(username,''), COALESCE(password,''), COALESCE(port,22) FROM hosts WHERE id IN (%s)", strings.Join(placeholders, ","))
		rows, err := DB.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var h snmpInstallHost
			rows.Scan(&h.ID, &h.Name, &h.IP, &h.Username, &h.Password, &h.Port)
			hosts = append(hosts, h)
			hostNames = append(hostNames, h.Name)
			hostIPs = append(hostIPs, h.IP)
			seenIPs[h.IP] = true
		}
	}

	// 通过Agent ID解析：直接从agents表获取信息
	if len(req.AgentIDs) > 0 {
		agentPlaceholders := make([]string, len(req.AgentIDs))
		agentArgs := make([]interface{}, len(req.AgentIDs))
		for i, id := range req.AgentIDs {
			agentPlaceholders[i] = fmt.Sprintf("$%d", i+1)
			agentArgs[i] = id
		}
		agentQuery := fmt.Sprintf("SELECT id, hostname, ip FROM agents WHERE id IN (%s) OR agent_id IN (%s)",
			strings.Join(agentPlaceholders, ","), strings.Join(agentPlaceholders, ","))
		agentRows, err := DB.Query(agentQuery, agentArgs...)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
			return
		}
		defer agentRows.Close()
		for agentRows.Next() {
			var agentID, hostname, ip string
			agentRows.Scan(&agentID, &hostname, &ip)
			if ip != "" && !seenIPs[ip] {
				h := snmpInstallHost{ID: agentID, Name: hostname, IP: ip, Port: agentnet.ExecPort(), Type: "agent"}
				hosts = append(hosts, h)
				hostNames = append(hostNames, hostname)
				hostIPs = append(hostIPs, ip)
				seenIPs[ip] = true
			}
		}
	}

	if len(hosts) == 0 {
		http.Error(w, `{"error":"未找到可用目标"}`, 400)
		return
	}

	// 合并host_ids和agent_ids用于记录
	allIDs := append(req.HostIDs, req.AgentIDs...)

	// 保存安装记录
	_, err := DB.Exec(`INSERT INTO snmp_install_records (id, host_ids, host_names, host_ips, yum_config, status, operator) VALUES ($1, $2, $3, $4, $5, 'running', '')`,
		installID, strings.Join(allIDs, ","), strings.Join(hostNames, ","), strings.Join(hostIPs, ","), req.YumConfig)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
		return
	}

	// 为每台主机创建日志记录
	for _, h := range hosts {
		DB.Exec(`INSERT INTO snmp_install_host_logs (id, install_id, host_id, host_name, host_ip, status, started_at) VALUES ($1, $2, $3, $4, $5, 'running', NOW())`,
			uuid.New().String(), installID, h.ID, h.Name, h.IP)
	}

	// 并发安装
	go func() {
		var wg sync.WaitGroup
		for _, h := range hosts {
			wg.Add(1)
			go func(host snmpInstallHost) {
				defer wg.Done()
				if host.Type == "agent" {
					installSnmpOnAgent(installID, req.YumConfig, req.OsVersion, host)
				} else {
					installSnmpOnHost(installID, req.YumConfig, req.OsVersion, host)
				}
			}(h)
		}
		wg.Wait()
		// 检查是否有失败的主机
		var failCount int
		DB.QueryRow(`SELECT COUNT(*) FROM snmp_install_host_logs WHERE install_id=$1 AND status='failed'`, installID).Scan(&failCount)
		finalStatus := "completed"
		if failCount > 0 {
			finalStatus = "failed"
		}
		DB.Exec(`UPDATE snmp_install_records SET status=$1, updated_at=NOW() WHERE id=$2`, finalStatus, installID)
	}()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":     installID,
		"status": "running",
	})
}

func installSnmpOnHost(installID string, yumConfig string, osVersion string, host snmpInstallHost) {
	logID := ""
	DB.QueryRow(`SELECT id FROM snmp_install_host_logs WHERE install_id=$1 AND host_id=$2`, installID, host.ID).Scan(&logID)

	var allOutput string

	updateLog := func(status, errMsg string) {
		if logID != "" {
			if status == "completed" || status == "failed" {
				DB.Exec(`UPDATE snmp_install_host_logs SET status=$1, output=$2, error_msg=$3, finished_at=NOW() WHERE id=$4`, status, allOutput, errMsg, logID)
			} else {
				DB.Exec(`UPDATE snmp_install_host_logs SET status=$1, output=$2, error_msg=$3 WHERE id=$4`, status, allOutput, errMsg, logID)
			}
		}
	}

	logStep := func(step, cmd string) {
		allOutput += fmt.Sprintf("\n%s\n$ %s\n", step, cmd)
	}

	cfg := &sshxConfig{
		Host:     host.IP,
		Port:     host.Port,
		Username: host.Username,
		Password: host.Password,
		Timeout:  30 * time.Second,
	}

	// Step 1: 备份已有yum源
	logStep("[1/5] 备份已有yum源", "mkdir -p /etc/yum.repos.d/backup && cp *.repo backup/")
	backupCmd := "BDIR=/etc/yum.repos.d/backup_$(date +%Y%m%d%H%M%S) && mkdir -p $BDIR && cp /etc/yum.repos.d/*.repo $BDIR/ 2>/dev/null && echo \"备份完成: $BDIR\" || echo \"无repo文件需要备份\""
	backupResult := sshxExecute(cfg, backupCmd)
	allOutput += backupResult.Output + "\n"
	updateLog("running", "")

	// Step 2: 配置新yum源
	yumConfigCmd := fmt.Sprintf("cat > /etc/yum.repos.d/lx_cmdb.repo << 'YUMEOF'\n%s\nYUMEOF", yumConfig)
	logStep("[2/5] 配置yum源", yumConfigCmd)
	result := sshxExecute(cfg, yumConfigCmd)
	allOutput += result.Output + "\n"
	if result.Error != "" {
		updateLog("failed", fmt.Sprintf("配置yum源失败: %s", result.Error))
		return
	}
	allOutput += "配置完成\n"
	updateLog("running", "")

	// Step 3: 加载yum源
	logStep("[3/5] 加载yum源", "yum clean all && yum makecache")
	result = sshxExecute(cfg, "yum clean all && yum makecache")
	allOutput += result.Output + "\n"
	if result.Error != "" {
		updateLog("failed", fmt.Sprintf("加载yum源失败: %s", result.Error))
		return
	}
	updateLog("running", "")

	// Step 4: yum install
	logStep("[4/5] 安装net-snmp", "yum install net-snmp net-snmp-utils -y")
	result = sshxExecute(cfg, "yum install net-snmp net-snmp-utils -y")
	allOutput += result.Output + "\n"
	if result.Error != "" && !strings.Contains(result.Output, "Complete") && !strings.Contains(result.Output, "complete") {
		updateLog("failed", fmt.Sprintf("yum安装失败: %s", result.Error))
		return
	}
	updateLog("running", "")

	// Step 5: 配置snmpd.conf
	logStep("[5/5] 配置snmpd.conf", "追加 rocommunity lx_cmdb / rouser cmdb_v3")
	snmpConfigCmd := `if ! grep -q "rocommunity lx_cmdb" /etc/snmp/snmpd.conf 2>/dev/null; then echo "rocommunity lx_cmdb" >> /etc/snmp/snmpd.conf && echo "已追加 rocommunity lx_cmdb"; else echo "rocommunity lx_cmdb 已存在"; fi && if ! grep -q "rouser cmdb_v3" /etc/snmp/snmpd.conf 2>/dev/null; then echo "rouser cmdb_v3" >> /etc/snmp/snmpd.conf && echo "已追加 rouser cmdb_v3"; else echo "rouser cmdb_v3 已存在"; fi`
	result = sshxExecute(cfg, snmpConfigCmd)
	allOutput += result.Output + "\n"
	if result.Error != "" {
		updateLog("failed", fmt.Sprintf("配置snmpd.conf失败: %s", result.Error))
		return
	}
	updateLog("running", "")

	// Step 6: 启动snmpd服务
	var restartCmd string
	osLower := strings.ToLower(osVersion)
	if strings.Contains(osLower, "centos6") || strings.Contains(osLower, "centos 6") || strings.Contains(osLower, "release 6") || strings.Contains(osLower, "el6") {
		restartCmd = "service snmpd restart"
	} else {
		restartCmd = "systemctl restart snmpd"
	}
	logStep("[6/6] 启动snmpd服务", restartCmd)
	result = sshxExecute(cfg, restartCmd)
	allOutput += result.Output + "\n"
	if result.Error != "" {
		updateLog("failed", fmt.Sprintf("启动snmpd失败: %s", result.Error))
		return
	}

	// 验证
	logStep("[验证] 检查snmpd状态", "systemctl is-active snmpd || service snmpd status")
	verify := sshxExecute(cfg, "systemctl is-active snmpd 2>/dev/null || service snmpd status 2>/dev/null | head -1")
	allOutput += verify.Output + "\n"

	updateLog("completed", "")
}

func installSnmpOnAgent(installID string, yumConfig string, osVersion string, host snmpInstallHost) {
	logID := ""
	DB.QueryRow(`SELECT id FROM snmp_install_host_logs WHERE install_id=$1 AND host_id=$2`, installID, host.ID).Scan(&logID)

	var allOutput string

	updateLog := func(status, errMsg string) {
		if logID != "" {
			if status == "completed" || status == "failed" {
				DB.Exec(`UPDATE snmp_install_host_logs SET status=$1, output=$2, error_msg=$3, finished_at=NOW() WHERE id=$4`, status, allOutput, errMsg, logID)
			} else {
				DB.Exec(`UPDATE snmp_install_host_logs SET status=$1, output=$2, error_msg=$3 WHERE id=$4`, status, allOutput, errMsg, logID)
			}
		}
	}

	logStep := func(step, cmd string) {
		allOutput += fmt.Sprintf("\n%s\n$ %s\n", step, cmd)
	}

	agentExec := func(scriptType, content string) (string, string, error) {
		agentURL := agentnet.ExecURL(host.IP)
		execReq := map[string]any{
			"task_id":     installID + "_" + host.ID,
			"script_type": scriptType,
			"content":     content,
			"timeout":     600,
		}
		reqBody, _ := json.Marshal(execReq)
		client := &http.Client{Timeout: 600 * time.Second}
		resp, err := client.Post(agentURL, "application/json", bytes.NewReader(reqBody))
		if err != nil {
			return "", "", fmt.Errorf("agent连接失败: %v", err)
		}
		defer resp.Body.Close()
		bodyBytes, _ := io.ReadAll(resp.Body)
		var agentResp struct {
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
			Stdout  string          `json:"stdout"`
			Stderr  string          `json:"stderr"`
			Error   string          `json:"error"`
		}
		json.Unmarshal(bodyBytes, &agentResp)
		// agent API把实际输出嵌套在Data字段里
		if agentResp.Data != nil {
			var inner struct {
				Stdout string `json:"stdout"`
				Stderr string `json:"stderr"`
				Error  string `json:"error"`
			}
			if err := json.Unmarshal(agentResp.Data, &inner); err == nil {
				if inner.Stdout != "" {
					agentResp.Stdout = inner.Stdout
				}
				if inner.Stderr != "" {
					agentResp.Stderr = inner.Stderr
				}
				if inner.Error != "" {
					agentResp.Error = inner.Error
				}
			}
		}
		if agentResp.Error != "" {
			return agentResp.Stdout, agentResp.Stderr, fmt.Errorf("%s", agentResp.Error)
		}
		return agentResp.Stdout, agentResp.Stderr, nil
	}

	// Step 1: 备份已有yum源
	logStep("[1/5] 备份已有yum源", "备份yum源")
	stdout, stderr, err := agentExec("bash", "BDIR=/etc/yum.repos.d/backup_$(date +%Y%m%d%H%M%S) && mkdir -p $BDIR && cp /etc/yum.repos.d/*.repo $BDIR/ 2>/dev/null && echo \"备份完成: $BDIR\" || echo \"无repo文件需要备份\"")
	allOutput += stdout + "\n"
	if stderr != "" {
		allOutput += stderr + "\n"
	}
	updateLog("running", "")
	if err != nil {
		updateLog("failed", fmt.Sprintf("备份yum源失败: %s", err))
		return
	}

	// Step 2: 配置新yum源
	yumConfigCmd := fmt.Sprintf("cat > /etc/yum.repos.d/lx_cmdb.repo << 'YUMEOF'\n%s\nYUMEOF", yumConfig)
	logStep("[2/5] 配置yum源", yumConfigCmd)
	stdout, stderr, err = agentExec("bash", yumConfigCmd)
	allOutput += stdout + "\n"
	if stderr != "" {
		allOutput += stderr + "\n"
	}
	if err != nil {
		updateLog("failed", fmt.Sprintf("配置yum源失败: %s", err))
		return
	}
	allOutput += "配置完成\n"
	updateLog("running", "")

	// Step 3: 加载yum源
	logStep("[3/5] 加载yum源", "yum clean all && yum makecache")
	stdout, stderr, err = agentExec("bash", "yum clean all && yum makecache")
	allOutput += stdout + "\n"
	if stderr != "" {
		allOutput += stderr + "\n"
	}
	if err != nil {
		updateLog("failed", fmt.Sprintf("加载yum源失败: %s", err))
		return
	}
	updateLog("running", "")

	// Step 4: yum install
	logStep("[4/5] 安装net-snmp", "yum install net-snmp net-snmp-utils -y")
	stdout, stderr, err = agentExec("bash", "yum install net-snmp net-snmp-utils -y")
	allOutput += stdout + "\n"
	if stderr != "" {
		allOutput += stderr + "\n"
	}
	if err != nil && !strings.Contains(stdout, "Complete") && !strings.Contains(stdout, "complete") {
		updateLog("failed", fmt.Sprintf("yum安装失败: %s", err))
		return
	}
	updateLog("running", "")

	// Step 5: 配置snmpd.conf
	logStep("[5/5] 配置snmpd.conf", "追加 rocommunity lx_cmdb / rouser cmdb_v3")
	snmpConfigCmd := `if ! grep -q "rocommunity lx_cmdb" /etc/snmp/snmpd.conf 2>/dev/null; then echo "rocommunity lx_cmdb" >> /etc/snmp/snmpd.conf && echo "已追加 rocommunity lx_cmdb"; else echo "rocommunity lx_cmdb 已存在"; fi && if ! grep -q "rouser cmdb_v3" /etc/snmp/snmpd.conf 2>/dev/null; then echo "rouser cmdb_v3" >> /etc/snmp/snmpd.conf && echo "已追加 rouser cmdb_v3"; else echo "rouser cmdb_v3 已存在"; fi`
	stdout, stderr, err = agentExec("bash", snmpConfigCmd)
	allOutput += stdout + "\n"
	if stderr != "" {
		allOutput += stderr + "\n"
	}
	if err != nil {
		updateLog("failed", fmt.Sprintf("配置snmpd.conf失败: %s", err))
		return
	}
	updateLog("running", "")

	// Step 6: 启动snmpd服务
	var restartCmd string
	osLower := strings.ToLower(osVersion)
	if strings.Contains(osLower, "centos6") || strings.Contains(osLower, "centos 6") || strings.Contains(osLower, "release 6") || strings.Contains(osLower, "el6") {
		restartCmd = "service snmpd restart"
	} else {
		restartCmd = "systemctl restart snmpd"
	}
	logStep("[6/6] 启动snmpd服务", restartCmd)
	stdout, stderr, err = agentExec("bash", restartCmd)
	allOutput += stdout + "\n"
	if stderr != "" {
		allOutput += stderr + "\n"
	}
	if err != nil {
		updateLog("failed", fmt.Sprintf("启动snmpd失败: %s", err))
		return
	}

	// 验证
	logStep("[验证] 检查snmpd状态", "systemctl is-active snmpd || service snmpd status")
	stdout, _, _ = agentExec("bash", "systemctl is-active snmpd 2>/dev/null || service snmpd status 2>/dev/null | head -1")
	allOutput += stdout + "\n"

	updateLog("completed", "")
}
