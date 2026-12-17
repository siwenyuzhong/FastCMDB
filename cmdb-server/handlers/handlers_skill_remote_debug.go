package handlers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"cmdb-server/internal/cmdb"
	"cmdb-server/internal/execfg"
	"cmdb-server/internal/execproc"
	"cmdb-server/internal/scriptdeps"
	"cmdb-server/internal/sshx"
	"github.com/google/uuid"
)

// remoteDebugTimeout 远程调试命令执行超时时间，与本地调试保持一致，
// 取值来自配置文件 EXEC_TIMEOUT.script_debug_sec。
func remoteDebugTimeout() time.Duration { return execfg.ScriptDebug() }

// @Summary      执行远程调试任务
// @Description  在指定主机上异步执行脚本并返回任务ID
// @Tags         远程调试
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "调试请求 (type, name, content, script_id, host_ids, param_values)"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /remote-debug/execute [post]
func StartRemoteDebug(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ScriptType  string                 `json:"type"`
		ScriptName  string                 `json:"name"`
		Content     string                 `json:"content"`
		ScriptID    string                 `json:"script_id"`
		HostIDs     []string               `json:"host_ids"`
		ParamValues map[string]interface{} `json:"param_values"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "参数错误"})
		return
	}

	content := strings.TrimSpace(req.Content)
	if content == "" {
		writeJSON(w, 400, map[string]string{"error": "脚本内容为空"})
		return
	}
	if len(req.HostIDs) == 0 {
		writeJSON(w, 400, map[string]string{"error": "请选择至少一个主机"})
		return
	}
	if req.ScriptType == "" {
		req.ScriptType = "python"
	}

	scriptType := req.ScriptType
	scriptName := strings.TrimSpace(req.ScriptName)
	hostIDs := req.HostIDs
	paramValues := req.ParamValues

	taskID := uuid.New().String()
	userID := GetUserID(r)
	hostIDsJSON, _ := json.Marshal(hostIDs)
	paramValuesJSON, _ := json.Marshal(paramValues)
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO remote_debug_tasks (id, user_id, script_id, script_name, script_type, content, host_ids, host_results, param_values, status, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,'[]'::jsonb,$8,'running',$9)`,
		taskID, userID, strings.TrimSpace(req.ScriptID), scriptName, scriptType, content, hostIDsJSON, paramValuesJSON, now)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "创建远程调试任务失败: " + err.Error()})
		return
	}

	writeJSON(w, 200, map[string]string{"task_id": taskID})

	// 注册可取消上下文：DELETE /remote-debug/{task_id} 会用它终止 SSH 会话与远端进程
	ctx, cancel := context.WithCancel(context.Background())
	DebugTasks.Register(debugKindRemote, taskID, cancel)
	go runRemoteDebugTask(ctx, cancel, taskID, scriptType, scriptName, content, hostIDs, paramValues, strings.TrimSpace(req.ScriptID))
}

func runRemoteDebugTask(ctx context.Context, cancel context.CancelFunc, taskID, scriptType, scriptName, content string, hostIDs []string, paramValues map[string]interface{}, scriptID string) {
	defer DebugTasks.Unregister(debugKindRemote, taskID)
	defer cancel()

	// 绑定了密码管理记录的入参在执行前解密注入，覆盖用户填写值。
	paramValues = ApplyPasswordBindings(ctx, scriptID, paramValues)

	start := time.Now()

	depFiles := ScriptDepFiles(ctx, scriptID)

	hostResults := make([]map[string]interface{}, len(hostIDs))
	for i, hid := range hostIDs {
		entry := map[string]interface{}{
			"host_id": hid,
			"status":  "pending",
		}
		if creds, err := cmdb.GetHostCredentials(hid); err == nil {
			if name, ok := creds["name"].(string); ok && name != "" {
				entry["host_name"] = name
			}
			if ip, ok := creds["ip_address"].(string); ok && ip != "" {
				entry["host_ip"] = ip
			}
		}
		hostResults[i] = entry
	}

	var wg sync.WaitGroup
	var mu sync.Mutex

	for i, hid := range hostIDs {
		wg.Add(1)
		go func(idx int, hostID string) {
			defer wg.Done()

			mu.Lock()
			hostResults[idx]["status"] = "running"
			updateRemoteDebugHostResults(taskID, hostResults)
			mu.Unlock()

			result, err := executeOnHost(ctx, hostID, scriptType, content, paramValues, depFiles)

			mu.Lock()
			switch {
			case errors.Is(ctx.Err(), context.Canceled):
				hostResults[idx]["status"] = "cancelled"
				hostResults[idx]["error"] = debugCancelledMessage
				hostResults[idx]["return_code"] = -1
			case err != nil:
				hostResults[idx]["status"] = "failed"
				hostResults[idx]["error"] = err.Error()
				hostResults[idx]["return_code"] = -1
			default:
				hostResults[idx]["status"] = result["status"]
				hostResults[idx]["output"] = result["output"]
				hostResults[idx]["error"] = result["error"]
				hostResults[idx]["return_code"] = result["return_code"]
			}
			updateRemoteDebugHostResults(taskID, hostResults)
			mu.Unlock()
		}(i, hid)
	}

	wg.Wait()

	// 取消接口可能已把状态写成 cancelled，这里只补写未覆盖的情况
	if errors.Is(ctx.Err(), context.Canceled) {
		updateRemoteDebugTaskStatus(taskID, "cancelled")
	} else {
		updateRemoteDebugTaskStatus(taskID, "completed")
	}

	log.Printf("远程调试结束 | 任务ID: %s | 脚本: %s | 主机数: %d | 耗时: %v",
		taskID, scriptName, len(hostIDs), time.Since(start))
}

func updateRemoteDebugHostResults(taskID string, hostResults []map[string]interface{}) {
	b, _ := json.Marshal(hostResults)
	_, _ = DB.Exec(`UPDATE remote_debug_tasks SET host_results=$1::jsonb WHERE id=$2`, RedactPasswordPlaintexts(string(b)), taskID)
}

// updateRemoteDebugTaskStatus 写回任务终态。
// 加 status='running' 守卫：用户取消后不再被执行协程的收尾写入覆盖。
func updateRemoteDebugTaskStatus(taskID, status string) {
	_, _ = DB.Exec(`UPDATE remote_debug_tasks SET status=$1,
		finished_at=CASE WHEN $1 <> 'running' THEN now() ELSE finished_at END
		WHERE id=$2 AND status='running'`, status, taskID)
}

func debugResult(output, execErr string) map[string]interface{} {
	if execErr != "" {
		return map[string]interface{}{
			"status": "failed", "output": output, "error": execErr, "return_code": 1,
		}
	}
	return map[string]interface{}{
		"status": "completed", "output": output, "error": "", "return_code": 0,
	}
}

func executeOnHost(ctx context.Context, hostID, scriptType, content string, paramValues map[string]interface{}, depFiles []scriptdeps.DepFile) (map[string]interface{}, error) {
	if errors.Is(ctx.Err(), context.Canceled) {
		return cancelledDebugResult(), nil
	}
	creds, err := cmdb.GetHostCredentials(hostID)
	if err != nil {
		return nil, fmt.Errorf("获取主机凭据失败: %v", err)
	}
	ip, _ := creds["ip_address"].(string)
	port := 22
	if p, ok := creds["port"].(float64); ok {
		port = int(p)
	}
	username, _ := creds["username"].(string)
	password, _ := creds["password"].(string)
	privateKey, _ := creds["private_key"].(string)

	if ip == "" {
		return nil, fmt.Errorf("主机IP为空")
	}

	isLocal := ip == "localhost" || ip == "127.0.0.1" || ip == "0.0.0.0"

	if isLocal {
		return executeLocal(ctx, scriptType, content, paramValues, depFiles)
	}
	return executeSSH(ctx, ip, port, username, password, privateKey, scriptType, content, paramValues, depFiles)
}

// cancelledDebugResult 任务被取消时单台主机的结果记录。
func cancelledDebugResult() map[string]interface{} {
	return map[string]interface{}{
		"status":      "cancelled",
		"output":      "",
		"error":       debugCancelledMessage,
		"return_code": -1,
	}
}

func executeLocal(ctx context.Context, scriptType, content string, paramValues map[string]interface{}, depFiles []scriptdeps.DepFile) (map[string]interface{}, error) {
	var fpath string
	var bundleDir string
	if len(depFiles) > 0 {
		mainName := scriptdeps.MainScriptNameFor(scriptType)
		dir, err := os.MkdirTemp("", "tool_debug_deps_")
		if err != nil {
			return nil, err
		}
		bundleDir = dir
		defer os.RemoveAll(bundleDir)
		p, err := scriptdeps.WriteBundleToDir(dir, mainName, content, depFiles)
		if err != nil {
			return nil, err
		}
		fpath = p
	} else {
		suffix := ".py"
		switch scriptType {
		case "shell", "sh", "bash":
			suffix = ".sh"
		case "powershell", "ps1":
			suffix = ".ps1"
		case "bat", "cmd":
			suffix = ".bat"
		}
		f, err := os.CreateTemp("", "remote-debug-*"+suffix)
		if err != nil {
			return nil, err
		}
		fpath = f.Name()
		f.WriteString(content)
		f.Close()
		defer os.Remove(fpath)
		os.Chmod(fpath, 0755)
	}

	env := os.Environ()
	if bundleDir != "" {
		env = scriptdeps.WithPythonPath(env, bundleDir)
	}
	for k, v := range paramValues {
		env = append(env, k+"="+toString(v))
	}

	// 目标为 localhost 时在服务端本地执行：既受超时保护，也跟随任务上下文取消
	execCtx, cancel := context.WithTimeout(ctx, remoteDebugTimeout())
	defer cancel()

	var cmd *exec.Cmd
	switch scriptType {
	case "python", "py":
		cmd = exec.CommandContext(execCtx, ConfiguredPythonPath(), fpath)
	case "powershell", "ps1":
		cmd = exec.CommandContext(execCtx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", fpath)
	case "bat", "cmd":
		cmd = exec.CommandContext(execCtx, "cmd", "/c", fpath)
	default:
		cmd = exec.CommandContext(execCtx, "bash", fpath)
	}
	if bundleDir != "" {
		cmd.Dir = bundleDir
	}
	cmd.Env = env
	// 取消/超时时终止整棵进程树，并以 WaitDelay 兜底，避免子进程持有管道导致阻塞
	execproc.Setup(cmd, 5*time.Second)
	output, err := cmd.CombinedOutput()
	if errors.Is(execCtx.Err(), context.Canceled) {
		result := cancelledDebugResult()
		result["output"] = string(output)
		return result, nil
	}
	if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
		return map[string]interface{}{
			"status":      "failed",
			"output":      string(output),
			"error":       fmt.Sprintf("执行超时（%d秒）", debugTimeoutSec()),
			"return_code": -1,
		}, nil
	}
	returnCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			returnCode = exitErr.ExitCode()
		} else {
			returnCode = -1
		}
	}

	status := "completed"
	if returnCode != 0 {
		status = "failed"
	}
	return map[string]interface{}{
		"status":      status,
		"output":      string(output),
		"error":       "",
		"return_code": returnCode,
	}, nil
}

func executeSSH(ctx context.Context, ip string, port int, username, password, privateKey, scriptType, content string, paramValues map[string]interface{}, depFiles []scriptdeps.DepFile) (map[string]interface{}, error) {
	if errors.Is(ctx.Err(), context.Canceled) {
		return cancelledDebugResult(), nil
	}
	if port == 0 {
		port = 22
	}
	if username == "" {
		username = "root"
	}

	// 三方依赖：打包「脚本+依赖」到目标机同一目录执行
	if len(depFiles) > 0 {
		if scriptType != "python" && scriptType != "py" && scriptType != "shell" && scriptType != "sh" && scriptType != "bash" {
			return nil, fmt.Errorf("工具包含三方依赖，SSH 远程执行目前仅支持 Python/Shell 脚本")
		}
		client, derr := newSSHClient(&hostCredential{IP: ip, Port: port, Username: username, Password: password, PrivateKey: privateKey})
		if derr != nil {
			return nil, derr
		}
		defer client.Close()
		envPrefix := ""
		for k, v := range paramValues {
			val := strings.ReplaceAll(toString(v), "'", `'\''`)
			envPrefix += fmt.Sprintf("%s='%s' ", k, val)
		}
		out, execErr := RunScriptBundleSSH(ctx, client, content, scriptType, envPrefix, depFiles, remoteDebugTimeout())
		if errors.Is(ctx.Err(), context.Canceled) {
			result := cancelledDebugResult()
			result["output"] = out
			return result, nil
		}
		return debugResult(out, execErr), nil
	}

	cfg := &sshx.Config{
		Host:        ip,
		Port:        port,
		Username:    username,
		Password:    password,
		PrivateKey:  privateKey,
		Timeout:     30 * time.Second,
		ExecTimeout: remoteDebugTimeout(),
	}

	var result *sshx.Result

	if scriptType == "powershell" || scriptType == "ps1" || scriptType == "bat" || scriptType == "cmd" {
		script := buildRemoteDebugScript(scriptType, content, paramValues)
		var runCmd string
		if scriptType == "powershell" || scriptType == "ps1" {
			runCmd = "powershell -NoProfile -ExecutionPolicy Bypass -EncodedCommand " + encodeUTF16LE(script)
		} else {
			encoded := base64.StdEncoding.EncodeToString([]byte(script))
			remotePath := fmt.Sprintf("C:\\Windows\\Temp\\remote-debug-%d.bat", time.Now().UnixNano())
			ps := fmt.Sprintf("$p='%s';[IO.File]::WriteAllBytes($p,[Convert]::FromBase64String('%s'));cmd /c $p;Remove-Item $p -Force", remotePath, encoded)
			runCmd = "powershell -NoProfile -ExecutionPolicy Bypass -EncodedCommand " + encodeUTF16LE(ps)
		}
		result = sshx.ExecuteWithContext(ctx, cfg, runCmd, remoteDebugTimeout())
	} else {
		suffix := ".py"
		if scriptType == "shell" || scriptType == "bash" {
			suffix = ".sh"
		}
		remotePath := fmt.Sprintf("/tmp/remote-debug-%d%s", time.Now().UnixNano(), suffix)

		var runCmd string
		if scriptType == "python" {
			runCmd = "python3 " + remotePath
		} else {
			runCmd = "bash " + remotePath
		}

		if len(paramValues) > 0 {
			// 值必须整体加单引号：JSON 数组形式的批量参数值含 [ ] " 等字符，
			// 裸拼会被远端 shell 做引号删除和通配展开，导致脚本拿到的值被改写。
			envPrefix := ""
			for k, v := range paramValues {
				envPrefix += k + "='" + strings.ReplaceAll(toString(v), "'", `'\''`) + "' "
			}
			runCmd = envPrefix + runCmd
		}

		// trap 兜底：本端连接中断 / 进程被杀导致末尾的 rm -f 没跑到时，远端 shell 退出仍会删掉脚本
		fullCmd := fmt.Sprintf("cat > %s << 'REMOTESCRIPT_EOF'\n%s\nREMOTESCRIPT_EOF\nchmod +x %s\ntrap 'rm -f \"%s\"' EXIT HUP INT TERM\n%s\nRET=$?\nrm -f %s\nexit $RET",
			remotePath, content, remotePath, remotePath, runCmd, remotePath)
		result = sshx.ExecuteWithContext(ctx, cfg, fullCmd, remoteDebugTimeout())
	}

	if errors.Is(ctx.Err(), context.Canceled) {
		cancelled := cancelledDebugResult()
		cancelled["output"] = result.Output
		return cancelled, nil
	}

	status := "completed"
	if result.ReturnCode != 0 {
		status = "failed"
	}
	errMsg := result.Error
	if !result.Success && errMsg == "" {
		errMsg = "执行失败"
	}

	return map[string]interface{}{
		"status":      status,
		"output":      result.Output,
		"error":       errMsg,
		"return_code": result.ReturnCode,
	}, nil
}

func buildRemoteDebugScript(scriptType, content string, paramValues map[string]interface{}) string {
	var sb strings.Builder
	for k, v := range paramValues {
		val := toString(v)
		if scriptType == "powershell" || scriptType == "ps1" {
			sb.WriteString(fmt.Sprintf("$env:%s = '%s'\n", k, strings.ReplaceAll(val, "'", "''")))
			sb.WriteString(fmt.Sprintf("$env:INPUT_%s = '%s'\n", strings.ToUpper(k), strings.ReplaceAll(val, "'", "''")))
		} else {
			sb.WriteString(fmt.Sprintf("set %s=%s\n", k, val))
			sb.WriteString(fmt.Sprintf("set INPUT_%s=%s\n", strings.ToUpper(k), val))
		}
	}
	if sb.Len() > 0 {
		sb.WriteString("\n")
	}
	return sb.String() + content
}

func encodeUTF16LE(s string) string {
	var b bytes.Buffer
	for _, r := range s {
		b.WriteByte(byte(r))
		b.WriteByte(byte(r >> 8))
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}
