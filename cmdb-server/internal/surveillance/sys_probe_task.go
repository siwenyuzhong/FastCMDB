package surveillance

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/gosnmp/gosnmp"
	"golang.org/x/crypto/ssh"

	"cmdb-server/internal/execfg"
	"cmdb-server/internal/execproc"
	"cmdb-server/internal/sshx"
)

type SysProbeTask struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	ProbeType     string    `json:"probe_type"`
	OsType        string    `json:"os_type"`
	TemplateID    string    `json:"template_id"`
	TemplateName  string    `json:"template_name"`
	Timeout       int       `json:"timeout"`
	HostIDs       []string  `json:"host_ids"`
	Periodic      bool      `json:"periodic"`
	IntervalMin   int       `json:"interval_min"`
	SnmpVersion   string    `json:"snmp_version,omitempty"`
	Community     string    `json:"community,omitempty"`
	SnmpUser      string    `json:"snmp_user,omitempty"`
	SnmpAuthPwd   string    `json:"snmp_auth_pwd,omitempty"`
	SnmpEncPwd    string    `json:"snmp_enc_pwd,omitempty"`
	MappingRuleID string    `json:"mapping_rule_id,omitempty"`
	Status        string    `json:"status"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type SNMPResultItem struct {
	OID   string `json:"oid"`
	Value string `json:"value"`
}

func initSysProbeTaskTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS sys_probe_tasks (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		probe_type TEXT DEFAULT 'ssh',
		os_type TEXT DEFAULT 'linux',
		template_id TEXT DEFAULT '',
		template_name TEXT DEFAULT '',
		timeout INTEGER DEFAULT 5,
		host_ids JSONB DEFAULT '[]',
		periodic BOOLEAN DEFAULT false,
		interval_min INTEGER DEFAULT 5,
		snmp_version TEXT DEFAULT 'v2c',
		community TEXT DEFAULT 'public',
		snmp_user TEXT DEFAULT '',
		snmp_auth_pwd TEXT DEFAULT '',
		snmp_enc_pwd TEXT DEFAULT '',
		mapping_rule_id TEXT DEFAULT '',
		status TEXT DEFAULT 'idle',
		enabled BOOLEAN DEFAULT true,
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	db.Exec(`ALTER TABLE sys_probe_tasks ADD COLUMN IF NOT EXISTS mapping_rule_id TEXT DEFAULT ''`)
}

// @Summary      获取系统探测任务列表
// @Description  获取所有系统探测任务
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/sys-probe-tasks [get]
func ListSysProbeTasks(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbeTaskTable(db)

	rows, err := db.Query(`SELECT id, name, probe_type, os_type, template_id, template_name, timeout, COALESCE(host_ids,'[]'), periodic, interval_min, COALESCE(snmp_version,'v2c'), COALESCE(community,'public'), COALESCE(snmp_user,''), COALESCE(snmp_auth_pwd,''), COALESCE(snmp_enc_pwd,''), COALESCE(mapping_rule_id,''), status, enabled, created_at, updated_at FROM sys_probe_tasks ORDER BY created_at DESC`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var tasks []SysProbeTask
	for rows.Next() {
		var t SysProbeTask
		var hostIDsJSON string
		if err := rows.Scan(&t.ID, &t.Name, &t.ProbeType, &t.OsType, &t.TemplateID, &t.TemplateName, &t.Timeout, &hostIDsJSON, &t.Periodic, &t.IntervalMin, &t.SnmpVersion, &t.Community, &t.SnmpUser, &t.SnmpAuthPwd, &t.SnmpEncPwd, &t.MappingRuleID, &t.Status, &t.Enabled, &t.CreatedAt, &t.UpdatedAt); err != nil {
			log.Printf("[sys-probe-task] scan error: %v", err)
			continue
		}
		if hostIDsJSON != "" {
			json.Unmarshal([]byte(hostIDsJSON), &t.HostIDs)
		}
		tasks = append(tasks, t)
	}
	if tasks == nil {
		tasks = []SysProbeTask{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"items": tasks,
	})
}

// @Summary      创建系统探测任务
// @Description  创建一个新的系统探测任务
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "探测任务配置"
// @Success      201   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-tasks [post]
func CreateSysProbeTask(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbeTaskTable(db)

	var body struct {
		Name          string   `json:"name"`
		ProbeType     string   `json:"probe_type"`
		OsType        string   `json:"os_type"`
		TemplateID    string   `json:"template_id"`
		TemplateName  string   `json:"template_name"`
		Timeout       int      `json:"timeout"`
		HostIDs       []string `json:"host_ids"`
		Periodic      bool     `json:"periodic"`
		IntervalMin   int      `json:"interval_min"`
		SnmpVersion   string   `json:"snmp_version"`
		Community     string   `json:"community"`
		SnmpUser      string   `json:"snmp_user"`
		SnmpAuthPwd   string   `json:"snmp_auth_pwd"`
		SnmpEncPwd    string   `json:"snmp_enc_pwd"`
		MappingRuleID string   `json:"mapping_rule_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		jsonError(w, "策略名称不能为空", 400)
		return
	}
	if body.Timeout == 0 {
		// 探测策略没填超时时，兜底取 EXEC_TIMEOUT.probe_sec
		body.Timeout = int(execfg.Probe().Seconds())
	}
	if body.IntervalMin == 0 {
		body.IntervalMin = 5
	}

	hostIDsJSON := "[]"
	if body.HostIDs != nil {
		b, _ := json.Marshal(body.HostIDs)
		hostIDsJSON = string(b)
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	_, err = db.Exec(`INSERT INTO sys_probe_tasks (id, name, probe_type, os_type, template_id, template_name, timeout, host_ids, periodic, interval_min, snmp_version, community, snmp_user, snmp_auth_pwd, snmp_enc_pwd, mapping_rule_id, status, enabled, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
		id, body.Name, body.ProbeType, body.OsType, body.TemplateID, body.TemplateName, body.Timeout, hostIDsJSON, body.Periodic, body.IntervalMin, body.SnmpVersion, body.Community, body.SnmpUser, body.SnmpAuthPwd, body.SnmpEncPwd, body.MappingRuleID, "idle", true, now, now)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":         id,
		"created_at": now,
	})
}

// @Summary      更新系统探测任务
// @Description  更新指定的系统探测任务
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "任务 ID"
// @Param        body  body      object  true  "探测任务配置"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-tasks/{id} [put]
func UpdateSysProbeTask(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbeTaskTable(db)

	id := mux.Vars(r)["id"]
	var exists int
	db.QueryRow(`SELECT 1 FROM sys_probe_tasks WHERE id=$1`, id).Scan(&exists)
	if exists == 0 {
		jsonError(w, "任务不存在", 404)
		return
	}

	var body struct {
		Name          string   `json:"name"`
		ProbeType     string   `json:"probe_type"`
		OsType        string   `json:"os_type"`
		TemplateID    string   `json:"template_id"`
		TemplateName  string   `json:"template_name"`
		Timeout       int      `json:"timeout"`
		HostIDs       []string `json:"host_ids"`
		Periodic      bool     `json:"periodic"`
		IntervalMin   int      `json:"interval_min"`
		SnmpVersion   string   `json:"snmp_version"`
		Community     string   `json:"community"`
		SnmpUser      string   `json:"snmp_user"`
		SnmpAuthPwd   string   `json:"snmp_auth_pwd"`
		SnmpEncPwd    string   `json:"snmp_enc_pwd"`
		MappingRuleID string   `json:"mapping_rule_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.Timeout == 0 {
		// 与新建一致：未填超时时兜底取 EXEC_TIMEOUT.probe_sec，避免写入 0（等于不限建连）
		body.Timeout = int(execfg.Probe().Seconds())
	}

	hostIDsJSON := "[]"
	if body.HostIDs != nil {
		b, _ := json.Marshal(body.HostIDs)
		hostIDsJSON = string(b)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err = db.Exec(`UPDATE sys_probe_tasks SET name=$1, probe_type=$2, os_type=$3, template_id=$4, template_name=$5, timeout=$6, host_ids=$7, periodic=$8, interval_min=$9, snmp_version=$10, community=$11, snmp_user=$12, snmp_auth_pwd=$13, snmp_enc_pwd=$14, mapping_rule_id=$15, updated_at=$16 WHERE id=$17`,
		body.Name, body.ProbeType, body.OsType, body.TemplateID, body.TemplateName, body.Timeout, hostIDsJSON, body.Periodic, body.IntervalMin, body.SnmpVersion, body.Community, body.SnmpUser, body.SnmpAuthPwd, body.SnmpEncPwd, body.MappingRuleID, now, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

// @Summary      删除系统探测任务
// @Description  删除指定的系统探测任务
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "任务 ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-tasks/{id} [delete]
func DeleteSysProbeTask(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbeTaskTable(db)

	id := mux.Vars(r)["id"]
	result, err := db.Exec(`DELETE FROM sys_probe_tasks WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		jsonError(w, "任务不存在", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

// @Summary      运行系统探测任务
// @Description  手动触发执行指定的系统探测任务
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "任务 ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      429   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-tasks/{id}/run [post]
func RunSysProbeTask(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbeTaskTable(db)
	initSysProbeHistoryTable(db)
	initSysProbeResultTable(db)

	id := mux.Vars(r)["id"]

	// 防重复：同一任务5秒内不重复执行
	lockKey := "sys_probe:run_lock:" + id
	owner := TryRedisLock(lockKey, 5*time.Second)
	if owner == "" {
		jsonError(w, "任务正在执行中，请稍后再试", 429)
		return
	}
	defer ReleaseRedisLock(lockKey, owner)

	var task SysProbeTask
	var hostIDsJSON string
	err = db.QueryRow(`SELECT id, name, probe_type, os_type, template_id, template_name, timeout, COALESCE(host_ids,'[]'), periodic, interval_min, COALESCE(snmp_version,'v2c'), COALESCE(community,'public'), COALESCE(snmp_user,''), COALESCE(snmp_auth_pwd,''), COALESCE(snmp_enc_pwd,''), COALESCE(mapping_rule_id,''), status FROM sys_probe_tasks WHERE id=$1`, id).
		Scan(&task.ID, &task.Name, &task.ProbeType, &task.OsType, &task.TemplateID, &task.TemplateName, &task.Timeout, &hostIDsJSON, &task.Periodic, &task.IntervalMin, &task.SnmpVersion, &task.Community, &task.SnmpUser, &task.SnmpAuthPwd, &task.SnmpEncPwd, &task.MappingRuleID, &task.Status)
	if err != nil {
		jsonError(w, "任务不存在", 404)
		return
	}
	if hostIDsJSON != "" {
		json.Unmarshal([]byte(hostIDsJSON), &task.HostIDs)
	}

	log.Printf("[sys-probe] Task loaded: id=%s, name=%s, probe_type=%s, snmp_version=%s, community=%s, snmp_user=%s, snmp_auth_pwd_len=%d, snmp_enc_pwd_len=%d",
		task.ID, task.Name, task.ProbeType, task.SnmpVersion, task.Community, task.SnmpUser, len(task.SnmpAuthPwd), len(task.SnmpEncPwd))

	// Load preset OIDs from sys_probe_policies if task has a template_id
	var snmpOIDs []string
	if task.ProbeType == "snmp" && task.TemplateID != "" {
		var oidsJSON string
		err = db.QueryRow(`SELECT COALESCE(oids,'[]') FROM sys_probe_policies WHERE id=$1`, task.TemplateID).Scan(&oidsJSON)
		if err == nil && oidsJSON != "" && oidsJSON != "[]" {
			var oidItems []struct {
				OID string `json:"oid"`
			}
			json.Unmarshal([]byte(oidsJSON), &oidItems)
			for _, item := range oidItems {
				if isValidOID(item.OID) {
					oid := item.OID
					// Normalize OID: remove leading dot if present
					if len(oid) > 0 && oid[0] == '.' {
						oid = oid[1:]
					}
					snmpOIDs = append(snmpOIDs, oid)
				} else {
					log.Printf("[sys-probe] skipped invalid OID: %s", item.OID)
				}
			}
		}
	}

	// Load script from sys_probe_policies for SSH probe type
	var sshScript string
	if (task.ProbeType == "ssh" || task.ProbeType == "ssh_shell" || task.ProbeType == "ssh_python") && task.TemplateID != "" {
		err = db.QueryRow(`SELECT COALESCE(script,'') FROM sys_probe_policies WHERE id=$1`, task.TemplateID).Scan(&sshScript)
		if err != nil {
			log.Printf("[sys-probe] load SSH script failed: %v", err)
		}
	}

	// Get hosts to probe
	var hostQuery string
	var hostArgs []interface{}
	if len(task.HostIDs) > 0 {
		placeholders := make([]string, len(task.HostIDs))
		for i, hid := range task.HostIDs {
			placeholders[i] = fmt.Sprintf("$%d", i+1)
			hostArgs = append(hostArgs, hid)
		}
		hostQuery = fmt.Sprintf(`SELECT id, name, ip_address, port, username, COALESCE(auth_type,'password'), COALESCE(password,''), COALESCE(host_type,'linux') FROM hosts WHERE id IN (%s)`, strings.Join(placeholders, ","))
	} else {
		hostQuery = `SELECT id, name, ip_address, port, username, COALESCE(auth_type,'password'), COALESCE(password,''), COALESCE(host_type,'linux') FROM hosts`
	}

	rows, err := db.Query(hostQuery, hostArgs...)
	if err != nil {
		jsonError(w, "查询主机失败: "+err.Error(), 500)
		return
	}
	defer rows.Close()

	type hostInfo struct {
		ID, Name, IP, Username, AuthType, Password, HostType string
		Port                                                 int
	}
	var hosts []hostInfo
	for rows.Next() {
		var h hostInfo
		if err := rows.Scan(&h.ID, &h.Name, &h.IP, &h.Port, &h.Username, &h.AuthType, &h.Password, &h.HostType); err == nil {
			hosts = append(hosts, h)
		}
	}

	if len(hosts) == 0 {
		jsonError(w, "没有可探测的主机", 400)
		return
	}

	// Create history record
	historyID := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	db.Exec(`INSERT INTO sys_probe_history (id, policy_id, policy_name, probe_type, os_type, status, total_hosts, success_count, failed_count, results, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		historyID, task.ID, task.Name, task.ProbeType, task.OsType, "running", len(hosts), 0, 0, "{}", now)

	// Run probe in background with concurrent execution
	go func() {
		// Open new DB connection for goroutine
		goroutineDB, err := connectDB()
		if err != nil {
			log.Printf("[sys-probe] goroutine DB connection failed: %v", err)
			goroutineDB.Exec(`UPDATE sys_probe_history SET status='failed', error=$1 WHERE id=$2`, "数据库连接失败", historyID)
			return
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		successCount := 0
		failedCount := 0
		results := make(map[string]interface{})

		for _, h := range hosts {
			wg.Add(1)
			go func(host hostInfo) {
				defer wg.Done()
				var probeResult string
				var probeErr string
				startTime := time.Now()

				if task.ProbeType == "ssh" || task.ProbeType == "ssh_shell" || task.ProbeType == "ssh_python" {
					probeResult, probeErr = executeSSSSysProbe(host.IP, host.Port, host.Username, host.Password, task.Timeout, sshScript, task.ProbeType)
				} else {
					probeResult, probeErr = executeSNMPSysProbe(host.IP, 161, task, snmpOIDs)
				}

				latency := time.Since(startTime).Milliseconds()
				status := "success"
				if probeErr != "" {
					status = "failed"
					mu.Lock()
					failedCount++
					mu.Unlock()
				} else {
					mu.Lock()
					successCount++
					mu.Unlock()
				}

				mu.Lock()
				results[host.ID] = map[string]interface{}{
					"host_id":   host.ID,
					"host_name": host.Name,
					"ip":        host.IP,
					"status":    status,
					"result":    probeResult,
					"error":     probeErr,
					"latency":   latency,
				}
				mu.Unlock()
			}(h)
		}

		wg.Wait()

		resultsJSON, _ := json.Marshal(results)
		finalStatus := "success"
		if failedCount > 0 && successCount == 0 {
			finalStatus = "failed"
		} else if failedCount > 0 {
			finalStatus = "partial"
		}

		_, err = goroutineDB.Exec(`UPDATE sys_probe_history SET status=$1, success_count=$2, failed_count=$3, results=$4 WHERE id=$5`,
			finalStatus, successCount, failedCount, string(resultsJSON), historyID)
		if err != nil {
			log.Printf("[sys-probe] update history failed: %v", err)
		} else {
			log.Printf("[sys probe] probe completed: %s, success=%d, failed=%d", task.Name, successCount, failedCount)
		}

		// Extract and save probe results based on mapping rules
		if task.MappingRuleID != "" {
			var mappingField string
			var mappingScript string
			err = goroutineDB.QueryRow(`SELECT field, COALESCE(script,'') FROM sys_probe_mapping_rules WHERE id=$1`, task.MappingRuleID).Scan(&mappingField, &mappingScript)
			if err == nil && mappingField != "" {
				// Get OIDs from template for SNMP probe
				var oids []string
				if task.ProbeType == "snmp" && task.TemplateID != "" {
					var oidsJSON string
					err = goroutineDB.QueryRow(`SELECT oids FROM sys_probe_policies WHERE id=$1`, task.TemplateID).Scan(&oidsJSON)
					if err == nil && oidsJSON != "" {
						var oidItems []struct {
							OID string `json:"oid"`
						}
						if json.Unmarshal([]byte(oidsJSON), &oidItems) == nil {
							for _, item := range oidItems {
								if item.OID != "" {
									oids = append(oids, item.OID)
								}
							}
						}
					}
				}
				SaveProbeResults(goroutineDB, task.ID, task.Name, results, mappingField, task.ProbeType, oids, mappingScript)
				log.Printf("[sys-probe] saved probe results for field: %s, probeType: %s, oids: %v, hasScript: %v", mappingField, task.ProbeType, oids, mappingScript != "")
			}
		}
	}()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"history_id": historyID,
		"status":     "running",
	})
}

func executeSSSSysProbe(ip string, port int, username, password string, timeout int, script string, probeType string) (string, string) {
	// 历史数据里可能有 timeout=0 的策略：建连超时回落到 EXEC_TIMEOUT.probe_sec
	if timeout <= 0 {
		timeout = int(execfg.Probe().Seconds())
	}
	cfg := &sshxConfig{
		Host:        ip,
		Port:        port,
		Username:    username,
		Password:    password,
		Timeout:     time.Duration(timeout) * time.Second,
		ExecTimeout: execfg.SSHExec(),
	}
	cmd := script
	if cmd == "" {
		// 默认命令（如果没有脚本）
		cmds := []string{
			"echo '=== HOSTNAME ===' && hostname",
			"echo '=== OS ===' && cat /etc/os-release 2>/dev/null | grep PRETTY_NAME | cut -d'\"' -f2 || uname -s",
			"echo '=== KERNEL ===' && uname -r",
			"echo '=== CPU ===' && nproc && cat /proc/loadavg 2>/dev/null || sysctl -n hw.ncpu",
			"echo '=== MEMORY ===' && free -h 2>/dev/null || vm_stat",
			"echo '=== DISK ===' && df -h / 2>/dev/null || df -h",
			"echo '=== UPTIME ===' && uptime -p 2>/dev/null || uptime",
		}
		cmd = strings.Join(cmds, " && ")
	} else if probeType == "ssh_python" {
		// Python 脚本需要通过 python3 -c 执行
		// 转义脚本中的双引号
		escapedScript := strings.ReplaceAll(cmd, `"`, `\"`)
		cmd = fmt.Sprintf("python3 -c \"%s\"", escapedScript)
	}
	// ssh_shell 脚本直接执行（bash 原生支持）
	result := sshxExecute(cfg, cmd)
	if result == nil {
		return "", "SSH连接失败"
	}
	if result.Error != "" {
		return result.Output, result.Error
	}
	return result.Output, ""
}

func executeSNMPSysProbe(ip string, port int, task SysProbeTask, oids []string) (string, string) {
	log.Printf("[sys-probe] SNMP probe: ip=%s, port=%d, community=%s, timeout=%ds, oids=%v", ip, port, task.Community, task.Timeout, oids)
	if task.SnmpVersion == "v3" {
		return executeSNMPv3Probe(ip, port, task, oids)
	}
	return executeSNMPv2cProbe(ip, port, task, oids)
}

func executeSNMPv2cProbe(ip string, port int, task SysProbeTask, oids []string) (string, string) {
	log.Printf("[sys-probe] SNMPv2c probe: ip=%s, port=%d, community=%s, timeout=%ds", ip, port, task.Community, task.Timeout)
	snmp := &gosnmp.GoSNMP{
		Target:    ip,
		Port:      uint16(port),
		Community: task.Community,
		Timeout:   time.Duration(task.Timeout) * time.Second,
		Retries:   1,
	}
	if err := snmp.Connect(); err != nil {
		log.Printf("[sys-probe] SNMP connect failed: %v", err)
		return "", fmt.Sprintf("SNMP连接失败: %v", err)
	}
	defer snmp.Conn.Close()

	// Use OIDs from preset, fallback to defaults if empty
	queryOIDs := oids
	if len(queryOIDs) == 0 {
		queryOIDs = []string{
			"1.3.6.1.2.1.1.1.0",
			"1.3.6.1.2.1.1.3.0",
			"1.3.6.1.4.1.2021.11.9.0",
			"1.3.6.1.4.1.2021.4.5.0",
			"1.3.6.1.4.1.2021.4.6.0",
		}
	}
	// Filter invalid OIDs
	var validOIDs []string
	for _, oid := range queryOIDs {
		if isValidOID(oid) {
			validOIDs = append(validOIDs, oid)
		} else {
			log.Printf("[sys-probe] filtered invalid OID: %s", oid)
		}
	}
	queryOIDs = validOIDs
	if len(queryOIDs) == 0 {
		return "", "无有效OID"
	}

	result, err := snmp.Get(queryOIDs)
	if err != nil {
		log.Printf("[sys-probe] SNMP get failed: %v", err)
		return "", fmt.Sprintf("SNMP查询失败: %v", err)
	}

	log.Printf("[sys-probe] SNMP result: %d variables, Error: %v", len(result.Variables), result.Error)
	var results []SNMPResultItem
	validCount := 0

	// If bulk get returns all null, try individual gets and walk
	allNull := true
	for _, v := range result.Variables {
		if v.Value != nil {
			allNull = false
			break
		}
	}

	if allNull && len(queryOIDs) > 0 {
		log.Printf("[sys-probe] All OIDs returned null, using Walk for %d OIDs", len(queryOIDs))
		for _, oid := range queryOIDs {
			log.Printf("[sys-probe] Walking OID: %s", oid)
			walkErr := snmp.Walk(oid, func(pdu gosnmp.SnmpPDU) error {
				if pdu.Value == nil {
					return nil
				}
				var value string
				switch v := pdu.Value.(type) {
				case []byte:
					value = string(v)
				case string:
					value = v
				default:
					value = fmt.Sprintf("%v", v)
				}
				if value != "<nil>" && value != "" {
					results = append(results, SNMPResultItem{OID: pdu.Name, Value: value})
					validCount++
				}
				return nil
			})
			if walkErr != nil {
				log.Printf("[sys-probe] Walk for %s failed: %v", oid, walkErr)
			}
		}
	} else {
		for _, variable := range result.Variables {
			log.Printf("[sys-probe] OID: %s, Type: %v, Value: %v", variable.Name, variable.Type, variable.Value)
			if variable.Value == nil {
				continue
			}
			var value string
			switch v := variable.Value.(type) {
			case []byte:
				value = string(v)
			case string:
				value = v
			default:
				value = fmt.Sprintf("%v", v)
			}
			if value != "<nil>" && value != "" {
				results = append(results, SNMPResultItem{OID: variable.Name, Value: value})
				validCount++
			}
		}
	}

	log.Printf("[sys-probe] Valid results: %d", validCount)
	if validCount == 0 {
		return "", "SNMP查询成功但未获取到有效数据"
	}

	// Convert to JSON array format
	jsonBytes, err := json.Marshal(results)
	if err != nil {
		log.Printf("[sys-probe] JSON marshal error: %v", err)
		return "", err.Error()
	}
	return string(jsonBytes), ""
}

func executeSNMPv3Probe(ip string, port int, task SysProbeTask, oids []string) (string, string) {
	log.Printf("[sys-probe] SNMPv3 probe: ip=%s, port=%d, user=%s, timeout=%ds", ip, port, task.SnmpUser, task.Timeout)

	// Use system snmpget command as primary method (more reliable)
	if len(oids) > 0 {
		return executeSNMPv3ViaCommand(ip, port, task, oids)
	}

	// Fallback to gosnmp
	return executeSNMPv3ViaGosnmp(ip, port, task, []string{"1.3.6.1.2.1.1.1.0", "1.3.6.1.2.1.1.3.0"})
}

func executeSNMPv3ViaCommand(ip string, port int, task SysProbeTask, oids []string) (string, string) {
	if len(oids) == 0 {
		return "", "未指定OID"
	}

	var results []SNMPResultItem
	validCount := 0

	// Batch OIDs in groups of 20 to avoid command line length limits
	batchSize := 20
	for i := 0; i < len(oids); i += batchSize {
		end := i + batchSize
		if end > len(oids) {
			end = len(oids)
		}
		batchOids := oids[i:end]

		args := []string{
			"-v3",
			"-u", task.SnmpUser,
			"-l", "authPriv",
			"-a", "SHA",
			"-A", task.SnmpAuthPwd,
			"-x", "AES",
			"-X", task.SnmpEncPwd,
			"-t", fmt.Sprintf("%d", task.Timeout),
			"-r", "0",
			fmt.Sprintf("%s:%d", ip, port),
		}
		args = append(args, batchOids...)

		log.Printf("[sys-probe] SNMPv3 batch command: snmpget %s", strings.Join(args, " "))
		// snmpwalk 子进程同样加执行超时兜底：命令自带 -t 只在协议层限时，
		// 进程本身挂住时靠这里终止（EXEC_TIMEOUT.ssh_exec_sec）。
		walkCtx, walkCancel := context.WithTimeout(context.Background(), execfg.SSHExec())
		cmd := exec.CommandContext(walkCtx, "snmpget", args...)
		execproc.Setup(cmd, 3*time.Second)
		result, err := cmd.CombinedOutput()
		timedOut := errors.Is(walkCtx.Err(), context.DeadlineExceeded)
		walkCancel()
		if timedOut {
			log.Printf("[sys-probe] SNMPv3 batch command timeout (%ds)", int(execfg.SSHExec().Seconds()))
			continue
		}
		if err != nil {
			log.Printf("[sys-probe] SNMPv3 batch command failed: %v, output: %s", err, string(result))
			continue
		}

		outputStr := string(result)
		log.Printf("[sys-probe] SNMPv3 batch output: %s", outputStr)

		// Parse output - each OID result is separated by newlines
		// Format: OID = TYPE: VALUE
		lines := strings.Split(outputStr, "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			// Skip No Such Object/Instance lines
			if strings.Contains(line, "No Such Object") || strings.Contains(line, "No Such Instance") {
				continue
			}
			// Find the value after "= "
			if idx := strings.Index(line, "= "); idx > 0 {
				oidPart := strings.TrimSpace(line[:idx])
				value := strings.TrimSpace(line[idx+2:])
				// Remove type prefix like "STRING: ", "Timeticks: " etc
				if colonIdx := strings.Index(value, ": "); colonIdx > 0 {
					value = strings.TrimSpace(value[colonIdx+2:])
				}
				// Remove quotes
				value = strings.Trim(value, "\"")
				if value != "" {
					results = append(results, SNMPResultItem{OID: oidPart, Value: value})
					validCount++
				}
			}
		}
	}

	log.Printf("[sys-probe] SNMPv3 command valid results: %d", validCount)
	if validCount == 0 {
		return "", "SNMPv3查询成功但未获取到有效数据"
	}

	// Convert to JSON array format
	jsonBytes, err := json.Marshal(results)
	if err != nil {
		log.Printf("[sys-probe] JSON marshal error: %v", err)
		return "", err.Error()
	}
	return string(jsonBytes), ""
}

func executeSNMPv3ViaGosnmp(ip string, port int, task SysProbeTask, oids []string) (string, string) {
	msgFlags := gosnmp.AuthPriv

	snmp := &gosnmp.GoSNMP{
		Target:        ip,
		Port:          uint16(port),
		MsgFlags:      msgFlags,
		SecurityModel: gosnmp.UserSecurityModel,
		Timeout:       time.Duration(task.Timeout) * time.Second,
		Retries:       0,
		SecurityParameters: &gosnmp.UsmSecurityParameters{
			UserName:                 task.SnmpUser,
			AuthenticationProtocol:   gosnmp.SHA,
			AuthenticationPassphrase: task.SnmpAuthPwd,
			PrivacyProtocol:          gosnmp.AES,
			PrivacyPassphrase:        task.SnmpEncPwd,
		},
	}
	if err := snmp.Connect(); err != nil {
		return "", fmt.Sprintf("SNMPv3连接失败: %v", err)
	}
	defer snmp.Conn.Close()

	var results []SNMPResultItem
	validCount := 0

	result, err := snmp.Get(oids)
	if err != nil {
		return "", fmt.Sprintf("SNMPv3查询失败: %v", err)
	}

	for _, variable := range result.Variables {
		if variable.Value == nil {
			continue
		}
		var value string
		switch v := variable.Value.(type) {
		case []byte:
			value = string(v)
		case string:
			value = v
		default:
			value = fmt.Sprintf("%v", v)
		}
		if value != "<nil>" && value != "" {
			results = append(results, SNMPResultItem{OID: variable.Name, Value: value})
			validCount++
		}
	}

	if validCount == 0 {
		return "", "SNMPv3查询成功但未获取到有效数据"
	}

	// Convert to JSON array format
	jsonBytes, err := json.Marshal(results)
	if err != nil {
		log.Printf("[sys-probe] JSON marshal error: %v", err)
		return "", err.Error()
	}
	return string(jsonBytes), ""
}

// SSH helper types
type sshxConfig struct {
	Host       string
	Port       int
	Username   string
	Password   string
	PrivateKey string
	// Timeout 为 SSH 建连超时（对应探测策略里的「超时」）。
	Timeout time.Duration
	// ExecTimeout 为远程命令的执行超时，取自 EXEC_TIMEOUT.ssh_exec_sec。
	// 之前只限制建连、不限制执行，探测命令在目标机挂死会永久占住协程。
	ExecTimeout time.Duration
}

type sshxResult struct {
	Output string
	Error  string
}

func sshxExecute(cfg *sshxConfig, command string) *sshxResult {
	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)

	// 执行超时兜底：调用方没设置时回落到 EXEC_TIMEOUT.ssh_exec_sec，不允许无限期挂住
	if cfg.ExecTimeout <= 0 {
		cfg.ExecTimeout = sshx.DefaultExecTimeout()
	}

	// SSH client config
	sshConfig := &ssh.ClientConfig{
		User: cfg.Username,
		Auth: []ssh.AuthMethod{
			ssh.Password(cfg.Password),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         cfg.Timeout,
	}

	// Connect to SSH server
	conn, err := ssh.Dial("tcp", addr, sshConfig)
	if err != nil {
		return &sshxResult{Error: fmt.Sprintf("SSH连接失败: %v", err)}
	}
	defer conn.Close()

	// Create session
	session, err := conn.NewSession()
	if err != nil {
		return &sshxResult{Error: fmt.Sprintf("创建会话失败: %v", err)}
	}
	defer session.Close()

	// Execute command —— 执行时长受 ExecTimeout 约束，超时后终止远端进程组
	// 用 Stdout+Stderr 指向同一个缓冲，保持原先 CombinedOutput 的输出口径
	var outBuf bytes.Buffer
	session.Stdout = &outBuf
	session.Stderr = &outBuf
	if err := sshx.RunSession(context.Background(), session, command, cfg.ExecTimeout); err != nil {
		if errors.Is(err, sshx.ErrExecTimeout) {
			return &sshxResult{
				Output: outBuf.String(),
				Error:  fmt.Sprintf("探测命令执行超时（%d秒）", int(cfg.ExecTimeout.Seconds())),
			}
		}
		return &sshxResult{Output: outBuf.String(), Error: fmt.Sprintf("执行失败: %v", err)}
	}

	return &sshxResult{Output: outBuf.String()}
}

// isValidOID validates SNMP OID format
func isValidOID(oid string) bool {
	if oid == "" {
		return false
	}
	// Remove leading dot if present
	if oid[0] == '.' {
		oid = oid[1:]
	}
	if oid == "" {
		return false
	}
	// Check format: must start with digit and contain only digits and dots
	for i, c := range oid {
		if c == '.' {
			if i == 0 || i == len(oid)-1 {
				return false // no leading/trailing dots
			}
		} else if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
