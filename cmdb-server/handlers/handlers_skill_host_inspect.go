package handlers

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
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cmdb-server/internal/cmdb"
	"cmdb-server/internal/execfg"
	"cmdb-server/internal/execproc"
	"cmdb-server/internal/openai"
	"cmdb-server/internal/sshx"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

var (
	runningInspections   = make(map[string]context.CancelFunc)
	runningInspectionsMu sync.Mutex
)

func findInspectScript() string {
	if p := os.Getenv("INSPECT_SCRIPT_PATH"); p != "" {
		return p
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(dir, "tools", "richangxunjian.py"),
		filepath.Join(dir, "..", "tools", "richangxunjian.py"),
		"tools/richangxunjian.py",
		"../../tools/richangxunjian.py",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func isLocalIP(ip string) bool {
	return ip == "127.0.0.1" || ip == "localhost" || ip == "::1" || strings.HasPrefix(ip, "127.")
}

// updateInspectTaskDB updates status/error/duration_ms of an inspect task directly.
func updateInspectTaskDB(taskID, status, errorText string, durationMs int) {
	if DB == nil {
		return
	}
	_, _ = DB.Exec(`UPDATE inspect_tasks SET status=$1, error=$2, duration_ms=$3,
		finished_at=CASE WHEN $1 IN ('completed','failed','cancelled') THEN now() ELSE finished_at END
		WHERE id=$4`, status, errorText, durationMs, taskID)
}

// createInspectionHistoryDB inserts an inspection history record directly.
func createInspectionHistoryDB(hostID, hostName, hostIP, status, errorText, analysis string, outputLines []map[string]string, durationMs int) {
	if DB == nil {
		return
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	outputJSON, _ := json.Marshal(map[string]interface{}{"lines": outputLines})
	_, _ = DB.Exec(`INSERT INTO inspection_history
		(id, user_id, host_id, host_name, host_ip, status, output, error, analysis, started_at, finished_at, duration_ms)
		VALUES ($1,'system',$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		id, hostID, hostName, hostIP, status, outputJSON, errorText, analysis, now, now, durationMs)
}

// @Summary      发起主机巡检
// @Description  对指定主机发起异步巡检任务，返回任务ID
// @Tags         主机管理
// @Produce      json
// @Param        host_id  path  string  true  "主机ID"
// @Success      200  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /hosts/{host_id}/inspect [post]
func StartHostInspect(w http.ResponseWriter, r *http.Request) {
	hostID := mux.Vars(r)["host_id"]

	creds, err := cmdb.GetHostCredentials(hostID)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "获取主机凭据失败"})
		return
	}
	hostIP, _ := creds["ip_address"].(string)
	hostPort := 22
	if p, ok := creds["port"].(float64); ok {
		hostPort = int(p)
	}
	hostUser, _ := creds["username"].(string)
	hostPass, _ := creds["password"].(string)
	hostName, _ := creds["name"].(string)
	if hostName == "" {
		hostName = hostIP
	}

	taskID := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = DB.ExecContext(r.Context(),
		`INSERT INTO inspect_tasks (id, user_id, host_id, host_name, host_ip, status, created_at)
		 VALUES ($1,$2,$3,$4,$5,'running',$6)`,
		taskID, GetUserID(r), hostID, hostName, hostIP, now)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "创建巡检任务失败"})
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	runningInspectionsMu.Lock()
	runningInspections[taskID] = cancel
	runningInspectionsMu.Unlock()

	go runInspect(ctx, taskID, hostID, hostName, hostIP, hostPort, hostUser, hostPass)

	writeJSON(w, 200, map[string]interface{}{
		"task_id": taskID,
		"status":  "running",
	})
}

func runInspect(ctx context.Context, taskID, hostID, hostName, hostIP string, hostPort int, hostUser, hostPass string) {
	defer func() {
		runningInspectionsMu.Lock()
		delete(runningInspections, taskID)
		runningInspectionsMu.Unlock()
	}()

	startTime := time.Now()

	finish := func(status, errorText, analysis string, outputLines []map[string]string) {
		durationMs := int(time.Since(startTime).Milliseconds())
		createInspectionHistoryDB(hostID, hostName, hostIP, status, errorText, analysis, outputLines, durationMs)
		updateInspectTaskDB(taskID, status, errorText, durationMs)
	}

	select {
	case <-ctx.Done():
		finish("cancelled", "用户取消巡检", "", nil)
		return
	default:
	}
	var outputLines []map[string]string
	var errorText string
	script := findInspectScript()

	if isLocalIP(hostIP) {
		if script != "" {
			// 本地巡检脚本同样受 EXEC_TIMEOUT.host_inspect_sec 约束（原先只有取消、没有超时）
			runCtx, runCancel := context.WithTimeout(ctx, execfg.HostInspect())
			cmd := exec.CommandContext(runCtx, ConfiguredPythonPath(), script)
			execproc.Setup(cmd, 5*time.Second)
			var outBuf, errBuf execproc.SyncBuffer
			cmd.Stdout = &outBuf
			cmd.Stderr = &errBuf
			cmd.Run()
			timedOut := errors.Is(runCtx.Err(), context.DeadlineExceeded)
			runCancel()
			if ctx.Err() != nil && !timedOut {
				finish("cancelled", "用户取消巡检", "", outputLines)
				return
			}
			if timedOut {
				finish("failed", fmt.Sprintf("巡检执行超时（%d秒）", int(execfg.HostInspect().Seconds())), "", outputLines)
				return
			}
			for _, line := range strings.Split(strings.TrimSpace(outBuf.String()), "\n") {
				if line != "" {
					outputLines = append(outputLines, map[string]string{"type": "output", "text": line})
				}
			}
			if errStr := strings.TrimSpace(errBuf.String()); errStr != "" {
				errorText = errStr
			}
		} else {
			result := sshx.ExecuteLocal("python3 -c \"import os; print('CPU:',open('/proc/loadavg').read().strip()); print('MEM:'); os.system('free -h'); print('DISK:'); os.system('df -h'); print('UPTIME:'); os.system('uptime')\"", execfg.HostInspect())
			if ctx.Err() != nil {
				finish("cancelled", "用户取消巡检", "", outputLines)
				return
			}
			if result != nil && result.Output != "" {
				for _, line := range strings.Split(result.Output, "\n") {
					if line != "" {
						outputLines = append(outputLines, map[string]string{"type": "output", "text": line})
					}
				}
			}
			if result != nil && result.Error != "" {
				errorText = result.Error
			}
		}
	} else {
		cfg := &sshx.Config{
			Host: hostIP, Port: hostPort,
			Username: hostUser, Password: hostPass,
			Timeout:     120 * time.Second,
			ExecTimeout: execfg.HostInspect(),
		}
		if script != "" {
			scriptContent, err := os.ReadFile(script)
			if err == nil {
				timestamp := time.Now().UnixMilli()
				remotePath := fmt.Sprintf("/tmp/%d.py", timestamp)
				command := fmt.Sprintf(
					"cat > %s << 'PYEOF'\n%s\nPYEOF\npython3 %s\nrm -f %s",
					remotePath, string(scriptContent), remotePath, remotePath,
				)
				result := sshx.Execute(cfg, command)
				if ctx.Err() != nil {
					finish("cancelled", "用户取消巡检", "", outputLines)
					return
				}
				if result != nil && result.Output != "" {
					for _, line := range strings.Split(result.Output, "\n") {
						if line != "" {
							outputLines = append(outputLines, map[string]string{"type": "output", "text": line})
						}
					}
				}
				if result != nil && result.Error != "" {
					errorText = result.Error
				}
			}
		} else {
			cmds := []string{
				"echo '=== CPU ===" + "' && nproc && cat /proc/loadavg",
				"echo '=== MEMORY ===" + "' && free -h",
				"echo '=== DISK ===" + "' && df -h",
				"echo '=== UPTIME ===" + "' && uptime",
				"echo '=== NETWORK ===" + "' && ss -tan | head -30",
			}
			result := sshx.Execute(cfg, strings.Join(cmds, " && "))
			if ctx.Err() != nil {
				finish("cancelled", "用户取消巡检", "", outputLines)
				return
			}
			if result != nil && result.Output != "" {
				for _, line := range strings.Split(result.Output, "\n") {
					if line != "" {
						outputLines = append(outputLines, map[string]string{"type": "output", "text": line})
					}
				}
			}
			if result != nil && result.Error != "" {
				errorText = result.Error
			}
		}
	}

	outputText := ""
	for _, l := range outputLines {
		outputText += l["text"] + "\n"
	}
	outputText = strings.TrimSpace(outputText)

	var analysis string
	if outputText != "" || errorText != "" {
		prompt := fmt.Sprintf(`你是一个专业的系统运维专家。请严格根据下方提供的巡检原始数据，逐项分析并给出结论。

要求：
1. 【结论】必须引用具体数据，例如CPU使用率、负载值、内存用量、磁盘使用率等
2. 【发现的问题】必须基于输出中出现的具体数值和异常，例如"CPU使用率92%%"、"内存剩余仅256MB"、"磁盘使用率98%%"等，不得凭空编造
3. 【建议】必须针对发现的问题给出可操作的命令或步骤

格式：

【结论】
系统状态：[正常/异常]，基于以下数据：引用关键指标

【发现的问题】
1. [具体问题] — 引用输出中的实际数据
2. [具体问题] — 引用输出中的实际数据

【建议】
1. [可操作建议]
2. [可操作建议]

=== 以下为巡检原始数据，请严格基于此分析 ===
%s`, outputText)
		if errorText != "" {
			prompt += fmt.Sprintf("\n\n执行错误：%s", errorText)
		}
		resp, aiErr := openai.Chat([]openai.ChatMessage{
			{Role: "system", Content: "你是一个专业的系统运维专家，必须严格基于巡检原始数据中的具体数值进行分析，不得凭空编造或使用模板化结论。"},
			{Role: "user", Content: prompt},
		}, nil, nil)
		if ctx.Err() != nil {
			finish("cancelled", "用户取消巡检", analysis, outputLines)
			return
		}
		if aiErr == nil && resp != nil && len(resp.Choices) > 0 && strings.TrimSpace(resp.Choices[0].Message.Content) != "" {
			analysis = resp.Choices[0].Message.Content
		} else if aiErr != nil {
			log.Printf("[inspect] AI 分析调用失败 host=%s: %v", hostIP, aiErr)
			analysis = fmt.Sprintf("AI 分析未生成：模型服务调用失败（%v）。请检查 THINK_MODEL 配置（BaseURL/Model/APIKey）与服务连通性。", aiErr)
		} else {
			log.Printf("[inspect] AI 分析返回内容为空 host=%s", hostIP)
			analysis = "AI 分析未生成：模型返回内容为空。"
		}
	}
	finish("completed", errorText, analysis, outputLines)
}

// @Summary      取消主机巡检任务
// @Description  取消指定主机正在运行的巡检任务
// @Tags         主机管理
// @Produce      json
// @Param        host_id  path  string  true  "主机ID"
// @Success      200  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]string
// @Router       /hosts/{host_id}/inspect/cancel [post]
func CancelInspectTask(w http.ResponseWriter, r *http.Request) {
	hostID := mux.Vars(r)["host_id"]

	var taskID string
	runningInspectionsMu.Lock()
	for tid, cancel := range runningInspections {
		var checkedHostID string
		if DB != nil {
			DB.QueryRow(`SELECT host_id FROM inspect_tasks WHERE id=$1`, tid).Scan(&checkedHostID)
		}
		if checkedHostID == hostID {
			cancel()
			taskID = tid
			break
		}
	}
	runningInspectionsMu.Unlock()

	if taskID == "" {
		if DB != nil {
			if err := DB.QueryRow(`SELECT id FROM inspect_tasks WHERE host_id=$1 AND status='running' ORDER BY created_at DESC LIMIT 1`, hostID).Scan(&taskID); err == nil {
				updateInspectTaskDB(taskID, "cancelled", "用户取消巡检", 0)
			}
		}
		if taskID == "" {
			writeJSON(w, 404, map[string]string{"error": "没有正在运行的巡检任务"})
			return
		}
	}

	writeJSON(w, 200, map[string]interface{}{
		"task_id": taskID,
		"status":  "cancelled",
	})
}

// @Summary      获取主机巡检结果
// @Description  获取指定主机最近一次巡检任务的状态与分析结果
// @Tags         主机管理
// @Produce      json
// @Param        host_id  path  string  true  "主机ID"
// @Success      200  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]string
// @Router       /hosts/{host_id}/inspect [get]
func GetHostInspect(w http.ResponseWriter, r *http.Request) {
	hostID := mux.Vars(r)["host_id"]
	var id, status string
	var hostName, hostIP, errorText, analysis sql.NullString
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, COALESCE(host_name,''), COALESCE(host_ip,''), status, COALESCE(error,''), COALESCE(analysis,'')
		 FROM inspect_tasks WHERE host_id=$1 ORDER BY created_at DESC LIMIT 1`, hostID).
		Scan(&id, &hostName, &hostIP, &status, &errorText, &analysis)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "没有找到巡检任务"})
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"id":        id,
		"host_id":   hostID,
		"host_name": hostName.String,
		"host_ip":   hostIP.String,
		"status":    status,
		"error":     errorText.String,
		"analysis":  analysis.String,
	})
}

// @Summary      AI远程SSH执行命令
// @Description  通过AI辅助对指定主机执行SSH命令并返回结果
// @Tags         主机管理
// @Accept       json
// @Produce      json
// @Param        host_id  path   string              true  "主机ID"
// @Param        body     body   object              true  "请求内容 (command)"
// @Success      200  {object}  sshx.Result
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /hosts/{host_id}/ai-ssh [post]
func AIHostSSH(w http.ResponseWriter, r *http.Request) {
	hostID := mux.Vars(r)["host_id"]
	var data struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		writeJSON(w, 400, map[string]string{"error": "参数错误"})
		return
	}
	creds, err := cmdb.GetHostCredentials(hostID)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "获取主机凭据失败"})
		return
	}
	host, _ := creds["ip_address"].(string)
	port := 22
	if p, ok := creds["port"].(float64); ok {
		port = int(p)
	}
	user, _ := creds["username"].(string)
	pass, _ := creds["password"].(string)
	key, _ := creds["private_key"].(string)

	cfg := &sshx.Config{
		Host:        host,
		Port:        port,
		Username:    user,
		Password:    pass,
		PrivateKey:  key,
		Timeout:     60 * time.Second,
		ExecTimeout: execfg.SSHExec(),
	}
	result := sshx.Execute(cfg, data.Command)
	writeJSON(w, 200, result)
}
