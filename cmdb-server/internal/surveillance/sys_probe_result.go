package surveillance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"cmdb-server/handlers"
	"cmdb-server/internal/execfg"
	"cmdb-server/internal/execproc"

	"github.com/google/uuid"
)

type SysProbeResult struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"task_id"`
	TaskName  string    `json:"task_name"`
	HostID    string    `json:"host_id"`
	HostName  string    `json:"host_name"`
	IP        string    `json:"ip"`
	Field     string    `json:"field"`
	Value     string    `json:"value"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

func initSysProbeResultTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS sys_probe_results (
		id TEXT PRIMARY KEY,
		task_id TEXT NOT NULL,
		task_name TEXT DEFAULT '',
		host_id TEXT NOT NULL,
		host_name TEXT DEFAULT '',
		ip TEXT DEFAULT '',
		field TEXT NOT NULL,
		value TEXT DEFAULT '',
		status TEXT DEFAULT 'success',
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_sys_probe_results_task ON sys_probe_results(task_id)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_sys_probe_results_host ON sys_probe_results(host_id)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_sys_probe_results_field ON sys_probe_results(field)`)
}

// SaveProbeResults saves extracted probe results to the database
// probeType: ssh_python, ssh_shell, ssh, snmp
// oids: for SNMP probe, the list of OIDs from the template
// script: optional Python script to process raw results
func SaveProbeResults(db *sql.DB, taskID, taskName string, results map[string]interface{}, mappingField string, probeType string, oids []string, script string) {
	for _, v := range results {
		resultMap, ok := v.(map[string]interface{})
		if !ok {
			continue
		}
		hostID, _ := resultMap["host_id"].(string)
		hostName, _ := resultMap["host_name"].(string)
		ip, _ := resultMap["ip"].(string)
		status, _ := resultMap["status"].(string)
		result, _ := resultMap["result"].(string)
		log.Printf("[sys-probe-result] host=%s, status=%s, result_len=%d", hostID, status, len(result))

		// If script is provided, use script to process raw result
		if script != "" {
			if result == "" {
				log.Printf("[sys-probe-result] skip script: result is empty for host %s", hostID)
				continue
			}
			processedResult, err := executeMappingScript(script, result)
			if err != nil {
				log.Printf("[sys-probe-result] script execution error: %v", err)
				continue
			}
			// Parse processed result (format: field = value)
			value := extractFieldFromProcessedResult(processedResult, mappingField)
			if value == "" {
				continue
			}

			id := uuid.New().String()
			_, err = db.Exec(`INSERT INTO sys_probe_results (id, task_id, task_name, host_id, host_name, ip, field, value, status, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
				id, taskID, taskName, hostID, hostName, ip, mappingField, value, status, time.Now().UTC())
			if err != nil {
				log.Printf("[sys-probe-result] save error: %v", err)
			}
			continue
		}

		// Extract value based on mapping field pattern and probe type
		var value string
		if probeType == "snmp" {
			// For SNMP, try to match by OID from template
			value = extractFieldFromSNMPResult(result, oids)
		} else {
			// For SSH (Python/Shell), use field name as key
			value = extractFieldFromResult(result, mappingField, probeType)
		}

		if value == "" {
			continue
		}

		id := uuid.New().String()
		_, err := db.Exec(`INSERT INTO sys_probe_results (id, task_id, task_name, host_id, host_name, ip, field, value, status, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			id, taskID, taskName, hostID, hostName, ip, mappingField, value, status, time.Now().UTC())
		if err != nil {
			log.Printf("[sys-probe-result] save error: %v", err)
		}
	}
}

// executeMappingScript executes a Python script to process raw probe results
// The script receives RAW_RESULT as environment variable (JSON array format: [{"oid": "xxx", "value": "yyy"}, ...])
// and should print "field = value" format
func executeMappingScript(script, rawResult string) (string, error) {
	log.Printf("[sys-probe-result] RAW_RESULT length: %d", len(rawResult))
	log.Printf("[sys-probe-result] RAW_RESULT: %s", rawResult)
	log.Printf("[sys-probe-result] Script: [%s]", script)
	if rawResult == "" {
		return "", fmt.Errorf("rawResult is empty")
	}
	// Create a temporary script file - script should use os.environ.get('RAW_RESULT', '')
	scriptContent := script

	// Write script to temp file
	tmpFile := fmt.Sprintf("/tmp/mapping_script_%d.py", time.Now().UnixNano())
	// 映射脚本同步跑在探测结果处理链路上，超时取 EXEC_TIMEOUT.metric_script_sec
	execCtx, execCancel := context.WithTimeout(context.Background(), execfg.MetricScript())
	defer execCancel()

	cmd := exec.CommandContext(execCtx, "sh", "-c", fmt.Sprintf("cat > %s", tmpFile))
	cmd.Stdin = strings.NewReader(scriptContent)
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("failed to create script file: %v", err)
	}

	// Execute script with RAW_RESULT environment variable (inherit system env)
	execCmd := exec.CommandContext(execCtx, handlers.ConfiguredPythonPath(), tmpFile)
	execCmd.Env = append(os.Environ(), fmt.Sprintf("RAW_RESULT=%s", rawResult))
	execproc.Setup(execCmd, 3*time.Second)
	output, err := execCmd.CombinedOutput()
	if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("映射脚本执行超时（%d秒）", int(execfg.MetricScript().Seconds()))
	}
	log.Printf("[sys-probe-result] Script output: [%s], error: %v", string(output), err)
	if err != nil {
		return "", fmt.Errorf("script execution failed: %v, output: %s", err, string(output))
	}

	// Clean up temp file
	exec.Command("rm", "-f", tmpFile).Run()

	return string(output), nil
}

// extractFieldFromProcessedResult extracts value from processed result (format: field = value)
func extractFieldFromProcessedResult(result, field string) string {
	if result == "" {
		return ""
	}
	lines := splitLines(result)
	for _, line := range lines {
		line = trimSpace(line)
		if idx := indexOf(line, "="); idx > 0 {
			key := trimSpace(line[:idx])
			val := trimSpace(line[idx+1:])
			if key == field && val != "" {
				return val
			}
		}
	}
	return ""
}

// extractFieldFromSNMPResult extracts value from SNMP result by matching OID
func extractFieldFromSNMPResult(result string, oids []string) string {
	if result == "" {
		return ""
	}
	lines := splitLines(result)
	for _, line := range lines {
		line = trimSpace(line)
		if idx := indexOf(line, "="); idx > 0 {
			oid := trimSpace(line[:idx])
			val := trimSpace(line[idx+1:])
			// Check if this OID matches any of the template OIDs
			for _, templateOID := range oids {
				if oid == templateOID || strings.HasSuffix(oid, "."+templateOID) || strings.HasPrefix(oid, templateOID+".") {
					if val != "" {
						return val
					}
				}
			}
		}
	}
	return ""
}

// extractFieldFromResult extracts a specific field value from probe result
// probeType: ssh_python, ssh_shell/snmp
func extractFieldFromResult(result, field, probeType string) string {
	if result == "" {
		return ""
	}

	// For Python scripts: try JSON first, then fallback to key = value
	if probeType == "ssh_python" {
		normalized := result
		// Convert Python dict format (single quotes) to JSON (double quotes)
		if strings.Contains(result, "'") && !strings.Contains(result, "\"") {
			normalized = strings.ReplaceAll(result, "'", "\"")
		}
		var resultObj map[string]interface{}
		if err := json.Unmarshal([]byte(normalized), &resultObj); err == nil {
			if val, ok := resultObj[field]; ok {
				return formatValue(val)
			}
		}
		// Try nested JSON structure
		var resultArr []interface{}
		if err := json.Unmarshal([]byte(normalized), &resultArr); err == nil {
			for _, item := range resultArr {
				if obj, ok := item.(map[string]interface{}); ok {
					if val, ok := obj[field]; ok {
						return formatValue(val)
					}
				}
			}
		}
		// Fallback: try key = value format (e.g., "disk = 40G 16G 25G 39%")
		lines := splitLines(result)
		for _, line := range lines {
			if _, val, ok := parseKeyValue(line, field); ok {
				return val
			}
		}
		return ""
	}

	// For Shell scripts: expect key=value or key = value format
	if probeType == "ssh_shell" || probeType == "ssh" {
		lines := splitLines(result)
		for _, line := range lines {
			if _, val, ok := parseKeyValue(line, field); ok {
				return val
			}
		}
		return ""
	}

	// For SNMP: expect "OID = value" format
	if probeType == "snmp" {
		lines := splitLines(result)
		for _, line := range lines {
			line = trimSpace(line)
			if idx := indexOf(line, "="); idx > 0 {
				val := trimSpace(line[idx+1:])
				if val != "" {
					return val
				}
			}
		}
		return ""
	}

	// Fallback: try all formats
	var resultObj map[string]interface{}
	if err := json.Unmarshal([]byte(result), &resultObj); err == nil {
		if val, ok := resultObj[field]; ok {
			return formatValue(val)
		}
	}

	lines := splitLines(result)
	for _, line := range lines {
		if _, val, ok := parseKeyValue(line, field); ok {
			return val
		}
	}

	for _, line := range lines {
		if _, val, ok := parseKeyValueWithEquals(line, field); ok {
			return val
		}
	}

	for _, line := range lines {
		line = trimSpace(line)
		if idx := indexOf(line, "="); idx > 0 {
			val := trimSpace(line[idx+1:])
			if val != "" {
				return val
			}
		}
	}

	return ""
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func parseKeyValue(line, field string) (string, string, bool) {
	line = trimSpace(line)
	if line == "" {
		return "", "", false
	}

	// Check for "key" = value format
	for i := 0; i < len(line)-1; i++ {
		if line[i] == '=' && i > 0 {
			k := trimSpace(line[:i])
			val := trimSpace(line[i+1:])
			k = stripQuotes(k)
			if k == field {
				return k, val, true
			}
			break
		}
	}
	return "", "", false
}

func parseKeyValueWithEquals(line, field string) (string, string, bool) {
	line = trimSpace(line)
	if line == "" {
		return "", "", false
	}

	// Check for "key" = value format with spaces around =
	for i := 0; i < len(line)-1; i++ {
		if line[i] == '=' {
			k := trimSpace(line[:i])
			val := trimSpace(line[i+1:])
			k = stripQuotes(k)
			if k == field {
				return k, val, true
			}
			break
		}
	}
	return "", "", false
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}

func indexOf(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

func stripQuotes(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func formatValue(v interface{}) string {
	switch val := v.(type) {
	case string:
		return val
	case float64:
		return fmt.Sprintf("%.0f", val)
	case bool:
		if val {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprintf("%v", val)
	}
}

// @Summary      获取系统探测结果列表
// @Description  获取系统探测结果，可按任务、主机、字段过滤
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        task_id  query     string  false  "任务 ID"
// @Param        host_id  query     string  false  "主机 ID"
// @Param        field    query     string  false  "字段名"
// @Success      200      {object}  map[string]any
// @Failure      500      {object}  map[string]string
// @Router       /surveillance/sys-probe-results [get]
func ListSysProbeResults(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbeResultTable(db)

	taskID := r.URL.Query().Get("task_id")
	hostID := r.URL.Query().Get("host_id")
	field := r.URL.Query().Get("field")

	query := `SELECT id, task_id, task_name, host_id, host_name, ip, field, value, status, created_at FROM sys_probe_results WHERE 1=1`
	var args []interface{}
	argIdx := 1

	if taskID != "" {
		query += ` AND task_id = $` + itoa(argIdx)
		args = append(args, taskID)
		argIdx++
	}
	if hostID != "" {
		query += ` AND host_id = $` + itoa(argIdx)
		args = append(args, hostID)
		argIdx++
	}
	if field != "" {
		query += ` AND field = $` + itoa(argIdx)
		args = append(args, field)
		argIdx++
	}

	query += ` ORDER BY created_at DESC LIMIT 500`

	rows, err := db.Query(query, args...)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []SysProbeResult
	for rows.Next() {
		var r SysProbeResult
		if err := rows.Scan(&r.ID, &r.TaskID, &r.TaskName, &r.HostID, &r.HostName, &r.IP, &r.Field, &r.Value, &r.Status, &r.CreatedAt); err != nil {
			log.Printf("[sys-probe-result] scan error: %v", err)
			continue
		}
		items = append(items, r)
	}
	if items == nil {
		items = []SysProbeResult{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}

func itoa(i int) string {
	return strconv.Itoa(i)
}
