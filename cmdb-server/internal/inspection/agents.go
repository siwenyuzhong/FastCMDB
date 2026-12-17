package inspection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"

	"cmdb-server/handlers"
	"cmdb-server/internal/agentnet"
	"cmdb-server/internal/execfg"
	"cmdb-server/internal/sshx"
)

var knownHostsFile string

func init() {
	home, _ := os.UserHomeDir()
	knownHostsFile = filepath.Join(home, ".ssh", "known_hosts")
}

func loadKnownHostsCallback() ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		data, err := os.ReadFile(knownHostsFile)
		if err != nil || len(data) == 0 {
			return nil
		}
		host := hostname
		if h, _, err := net.SplitHostPort(hostname); err == nil {
			host = h
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			_, hosts, pubKey, _, _, err := ssh.ParseKnownHosts([]byte(line))
			if err != nil || pubKey == nil {
				continue
			}
			for _, h := range hosts {
				if h == host || strings.Contains(h, host) {
					if ssh.FingerprintSHA256(pubKey) == ssh.FingerprintSHA256(key) {
						return nil
					}
					log.Printf("[WARN] host key mismatch for %s, skipping known_hosts check", host)
					return nil
				}
			}
		}
		return nil
	}
}

type Inspector interface {
	Execute(ctx context.Context, target string, cfg TargetConfig, checks []CheckItem) *RunResult
}

type RunResult struct {
	Target   string `json:"target"`
	Status   string `json:"status"`
	Output   string `json:"output"`
	ErrorMsg string `json:"error_msg"`
}

type SSHAgent struct{}

func (a *SSHAgent) Execute(ctx context.Context, target string, cfg TargetConfig, checks []CheckItem) *RunResult {
	if cfg.User == "" {
		cfg.User = "root"
	}
	if cfg.Port == 0 {
		cfg.Port = 22
	}

	addr := net.JoinHostPort(target, fmt.Sprintf("%d", cfg.Port))

	var auths []ssh.AuthMethod
	if cfg.Password != "" {
		auths = append(auths, ssh.Password(cfg.Password))
	}
	if cfg.KeyFile != "" {
		var signer ssh.Signer
		var err error
		if cfg.KeyPassphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(cfg.KeyFile), []byte(cfg.KeyPassphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(cfg.KeyFile))
		}
		if err == nil {
			auths = append(auths, ssh.PublicKeys(signer))
		} else {
			log.Printf("[WARN] failed to parse private key for %s: %v", target, err)
		}
	}
	if len(auths) == 0 {
		return &RunResult{
			Target:   target,
			Status:   "failed",
			ErrorMsg: "no authentication method provided",
		}
	}

	config := &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            auths,
		HostKeyCallback: loadKnownHostsCallback(),
		Timeout:         10 * time.Second,
	}

	conn, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return &RunResult{
			Target:   target,
			Status:   "failed",
			ErrorMsg: fmt.Sprintf("SSH dial failed: %v", err),
		}
	}
	defer conn.Close()

	var outputs []string
	for _, check := range checks {
		select {
		case <-ctx.Done():
			return &RunResult{
				Target:   target,
				Status:   "failed",
				ErrorMsg: "timeout",
			}
		default:
		}

		session, err := conn.NewSession()
		if err != nil {
			outputs = append(outputs, fmt.Sprintf("[%s] error: session failed: %v", check.Name, err))
			continue
		}

		var outBuf, errBuf bytes.Buffer
		session.Stdout = &outBuf
		session.Stderr = &errBuf

		// 单条巡检命令的执行超时：EXEC_TIMEOUT.ssh_exec_sec。
		// 之前用 session.Run 无超时，一条命令挂死会拖到整个巡检 deadline 才结束。
		if err := sshx.RunSession(ctx, session, check.Command, execfg.SSHExec()); err != nil {
			outputs = append(outputs, fmt.Sprintf("[%s] error: %v\n%s", check.Name, err, errBuf.String()))
		} else {
			outputs = append(outputs, fmt.Sprintf("[%s]\n%s", check.Name, outBuf.String()))
		}
		session.Close()
	}

	status := "success"
	errMsg := ""
	for _, o := range outputs {
		if strings.Contains(o, "error:") {
			status = "failed"
			errMsg = o
			break
		}
	}

	return &RunResult{
		Target:   target,
		Status:   status,
		Output:   strings.Join(outputs, "\n---\n"),
		ErrorMsg: errMsg,
	}
}

type WinRMAgent struct{}

func (a *WinRMAgent) Execute(ctx context.Context, target string, cfg TargetConfig, checks []CheckItem) *RunResult {
	var outputs []string
	for _, check := range checks {
		select {
		case <-ctx.Done():
			return &RunResult{Target: target, Status: "failed", ErrorMsg: "timeout"}
		default:
		}

		args := []string{
			"-U", cfg.User,
			"-P", fmt.Sprintf("%d", cfg.Port),
		}
		if cfg.Password != "" {
			args = append(args, "-p", cfg.Password)
		}
		args = append(args,
			fmt.Sprintf("https://%s/wsman", target),
			check.Command,
		)

		// 单条命令执行超时统一走 EXEC_TIMEOUT.ssh_exec_sec（远程命令执行超时）
		checkCtx, checkCancel := context.WithTimeout(ctx, execfg.SSHExec())
		cmd := exec.CommandContext(checkCtx, "winrm", args...)
		var out bytes.Buffer
		var stderr bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &stderr

		runErr := cmd.Run()
		checkCancel()
		if runErr != nil {
			msg := runErr.Error()
			if errors.Is(checkCtx.Err(), context.DeadlineExceeded) {
				msg = fmt.Sprintf("命令执行超时（%d秒）", int(execfg.SSHExec().Seconds()))
			}
			outputs = append(outputs, fmt.Sprintf("[%s] error: %s\n%s", check.Name, msg, stderr.String()))
		} else {
			outputs = append(outputs, fmt.Sprintf("[%s]\n%s", check.Name, out.String()))
		}
	}

	status := "success"
	errMsg := ""
	for _, o := range outputs {
		if strings.Contains(o, "error:") {
			status = "failed"
			errMsg = o
			break
		}
	}

	return &RunResult{
		Target:   target,
		Status:   status,
		Output:   strings.Join(outputs, "\n---\n"),
		ErrorMsg: errMsg,
	}
}

type K8SAgent struct{}

func (a *K8SAgent) Execute(ctx context.Context, target string, cfg TargetConfig, checks []CheckItem) *RunResult {
	var outputs []string

	kubeArgs := []string{}
	if cfg.Kubeconfig != "" {
		kubeArgs = append(kubeArgs, "--kubeconfig", cfg.Kubeconfig)
	}

	for _, check := range checks {
		select {
		case <-ctx.Done():
			return &RunResult{Target: target, Status: "failed", ErrorMsg: "timeout"}
		default:
		}

		args := append([]string{}, kubeArgs...)
		args = append(args, strings.Fields(check.Command)...)

		// 单条命令执行超时统一走 EXEC_TIMEOUT.ssh_exec_sec（远程命令执行超时）
		checkCtx, checkCancel := context.WithTimeout(ctx, execfg.SSHExec())
		cmd := exec.CommandContext(checkCtx, "kubectl", args...)
		var out bytes.Buffer
		var stderr bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &stderr

		runErr := cmd.Run()
		checkCancel()
		if runErr != nil {
			msg := runErr.Error()
			if errors.Is(checkCtx.Err(), context.DeadlineExceeded) {
				msg = fmt.Sprintf("命令执行超时（%d秒）", int(execfg.SSHExec().Seconds()))
			}
			outputs = append(outputs, fmt.Sprintf("[%s] error: %s\n%s", check.Name, msg, stderr.String()))
		} else {
			outputs = append(outputs, fmt.Sprintf("[%s]\n%s", check.Name, out.String()))
		}
	}

	status := "success"
	errMsg := ""
	for _, o := range outputs {
		if strings.Contains(o, "error:") {
			status = "failed"
			errMsg = o
			break
		}
	}

	return &RunResult{
		Target:   target,
		Status:   status,
		Output:   strings.Join(outputs, "\n---\n"),
		ErrorMsg: errMsg,
	}
}

type AgentInspector struct{}

func (a *AgentInspector) Execute(ctx context.Context, target string, cfg TargetConfig, checks []CheckItem) *RunResult {
	var agentIP string
	err := db.QueryRow(`SELECT ip FROM agents WHERE id = $1 OR agent_id = $1`, target).Scan(&agentIP)
	if err != nil {
		return &RunResult{Target: target, Status: "failed", ErrorMsg: fmt.Sprintf("agent not found: %v", err)}
	}

	agentURL := agentnet.ExecURL(agentIP)
	client := &http.Client{Timeout: execfg.AgentExec() + 30*time.Second}

	var allOutputs []string
	for _, check := range checks {
		select {
		case <-ctx.Done():
			return &RunResult{Target: target, Status: "failed", ErrorMsg: "timeout"}
		default:
		}

		execReq := map[string]interface{}{
			"task_id":     target + "_" + uuid.New().String(),
			"script_type": "shell",
			"content":     check.Command,
			"timeout":     execfg.AgentExecSec(),
		}
		reqBody, _ := json.Marshal(execReq)

		resp, err := client.Post(agentURL, "application/json", bytes.NewReader(reqBody))
		if err != nil {
			allOutputs = append(allOutputs, fmt.Sprintf("[%s] error: %v", check.Name, err))
			continue
		}

		var agentResp struct {
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
			Stdout  string          `json:"stdout"`
			Stderr  string          `json:"stderr"`
			Error   string          `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&agentResp)
		resp.Body.Close()

		stdout, stderr := agentResp.Stdout, agentResp.Stderr
		if agentResp.Data != nil {
			var inner struct {
				Stdout string `json:"stdout"`
				Stderr string `json:"stderr"`
				Error  string `json:"error"`
			}
			if json.Unmarshal(agentResp.Data, &inner) == nil {
				stdout = inner.Stdout
				stderr = inner.Stderr
				if inner.Error != "" {
					agentResp.Error = inner.Error
				}
			}
		}

		if agentResp.Error != "" {
			allOutputs = append(allOutputs, fmt.Sprintf("[%s] error: %s\n%s", check.Name, agentResp.Error, stderr))
		} else {
			allOutputs = append(allOutputs, fmt.Sprintf("[%s]\n%s", check.Name, stdout))
		}
	}

	status := "success"
	errMsg := ""
	for _, o := range allOutputs {
		if strings.Contains(o, "error:") {
			status = "failed"
			errMsg = o
			break
		}
	}

	return &RunResult{
		Target:   target,
		Status:   status,
		Output:   strings.Join(allOutputs, "\n---\n"),
		ErrorMsg: errMsg,
	}
}

func getAgent(targetType string) Inspector {
	switch targetType {
	case "ssh":
		return &SSHAgent{}
	case "winrm":
		return &WinRMAgent{}
	case "k8s":
		return &K8SAgent{}
	case "agent":
		return &AgentInspector{}
	default:
		return &SSHAgent{}
	}
}

func RunInspection(task InspectionTask, runID string, executedBy string) []InspectionResult {
	var targets []TargetConfig
	json.Unmarshal([]byte(task.Targets), &targets)

	var taskCfg TaskConfig
	json.Unmarshal([]byte(task.Config), &taskCfg)

	// 工具库参数绑定密码管理时，配置里只保存占位符；真正执行前在此解密替换。
	for i := range taskCfg.Checks {
		taskCfg.Checks[i].Command = handlers.ResolvePasswordTokens(taskCfg.Checks[i].Command)
	}

	if taskCfg.ToolType != "" {
		return runScriptTask(task, runID, executedBy, targets, taskCfg)
	}

	agent := getAgent(task.TargetType)

	var wg sync.WaitGroup
	resultCh := make(chan InspectionResult, len(targets))
	sem := make(chan struct{}, 10)

	for _, t := range targets {
		wg.Add(1)
		safeGo("inspection-target", func() {
			defer wg.Done()
			target := t
			sem <- struct{}{}
			defer func() { <-sem }()

			ctx, cancel := context.WithTimeout(context.Background(), taskCfg.getTimeout())
			defer cancel()

			r := agent.Execute(ctx, target.Host, target, taskCfg.Checks)

			displayTarget := target.Host
			if task.TargetType == "agent" {
				var hostname string
				db.QueryRow(`SELECT COALESCE(hostname, ip) FROM agents WHERE id = $1 OR agent_id = $1`, target.Host).Scan(&hostname)
				if hostname != "" {
					displayTarget = hostname
				}
			}

			result := InspectionResult{
				ID:         uuid.New().String(),
				TaskID:     task.ID,
				RunID:      runID,
				Target:     displayTarget,
				Status:     r.Status,
				Output:     r.Output,
				ErrorMsg:   r.ErrorMsg,
				ExecutedBy: executedBy,
				CreatedAt:  nowStr(),
			}
			resultCh <- result
		})
	}

	safeGo("inspection-wait", func() {
		wg.Wait()
		close(resultCh)
	})

	var results []InspectionResult
	for r := range resultCh {
		results = append(results, r)
	}
	return results
}

func runScriptTask(task InspectionTask, runID string, executedBy string, targets []TargetConfig, taskCfg TaskConfig) []InspectionResult {
	scriptContent, err := GetScriptContent(taskCfg.ToolType)
	if err != nil {
		log.Printf("[runScriptTask] get script content: %v", err)
		return []InspectionResult{{
			ID: uuid.New().String(), TaskID: task.ID, RunID: runID,
			Target: "", Status: "failed", ErrorMsg: err.Error(), ExecutedBy: executedBy, CreatedAt: nowStr(),
		}}
	}

	if len(targets) == 0 {
		log.Printf("[runScriptTask] task=%s no targets, returning empty", task.ID[:8])
		return []InspectionResult{{
			ID: uuid.New().String(), TaskID: task.ID, RunID: runID,
			Target: "", Status: "failed", ErrorMsg: "no targets configured",
			ExecutedBy: executedBy, CreatedAt: nowStr(),
		}}
	}

	pythonBin := PythonPath
	if pythonBin == "" {
		pythonBin = "python3"
	}

	timestamp := time.Now().Format("20060102_150405")
	workDir := filepath.Join("tmp", fmt.Sprintf("inspection_%s_%s", task.ID[:8], timestamp))
	if err := os.MkdirAll(workDir, 0755); err != nil {
		log.Printf("[runScriptTask] create work dir: %v", err)
		return []InspectionResult{{
			ID: uuid.New().String(), TaskID: task.ID, RunID: runID,
			Target: "", Status: "failed", ErrorMsg: err.Error(), ExecutedBy: executedBy, CreatedAt: nowStr(),
		}}
	}

	scriptFilename := fmt.Sprintf("%s_%s.py", taskCfg.ToolType, timestamp)
	scriptPath := filepath.Join(workDir, scriptFilename)
	if err := os.WriteFile(scriptPath, []byte(scriptContent), 0644); err != nil {
		log.Printf("[runScriptTask] write script file: %v", err)
		return []InspectionResult{{
			ID: uuid.New().String(), TaskID: task.ID, RunID: runID,
			Target: "", Status: "failed", ErrorMsg: err.Error(), ExecutedBy: executedBy, CreatedAt: nowStr(),
		}}
	}

	log.Printf("[runScriptTask] task=%s workDir=%s script=%s targets=%d tool_type=%s modules=%q",
		task.ID[:8], workDir, scriptFilename, len(targets), taskCfg.ToolType, taskCfg.Modules)

	modules := taskCfg.Modules
	if modules == "" {
		modules = "all"
	}

	var wg sync.WaitGroup
	resultCh := make(chan InspectionResult, len(targets))

	switch taskCfg.ToolType {
	case "linux_inspection":
		if len(targets) <= 1 {
			for _, t := range targets {
				wg.Add(1)
				safeGo("inspection-linux-single", func() {
					defer wg.Done()
					target := t
					args := []string{scriptPath, "--host", target.Host, "--user", target.User, "--check", modules}
					if target.Password != "" {
						args = append(args, "--password", target.Password)
					}
					if target.KeyFile != "" {
						args = append(args, "--key", target.KeyFile)
					}
					if target.KeyPassphrase != "" {
						args = append(args, "--key-passphrase", target.KeyPassphrase)
					}
					if target.Port > 0 {
						args = append(args, "--port", fmt.Sprintf("%d", target.Port))
					}
					args = append(args, mysqlCredentialArgs(taskCfg)...)
					executeScript(task, runID, executedBy, pythonBin, args, target.Host, taskCfg.getTimeout(), resultCh)
				})
			}
		} else {
			inventoryPath := filepath.Join(workDir, "inventory_"+timestamp+".json")
			writeInventory(inventoryPath, targets)
			wg.Add(1)
			safeGo("inspection-linux-batch", func() {
				defer wg.Done()
				args := []string{scriptPath, "--inventory", inventoryPath, "--workers", "5", "--check", modules}
				args = append(args, mysqlCredentialArgs(taskCfg)...)
				executeScript(task, runID, executedBy, pythonBin, args, fmt.Sprintf("batch(%d)", len(targets)), taskCfg.getTimeout(), resultCh)
			})
		}

	case "ssh_perf_check":
		if len(targets) <= 1 {
			for _, t := range targets {
				wg.Add(1)
				safeGo("inspection-ssh-perf-single", func() {
					defer wg.Done()
					target := t
					port := target.Port
					if port == 0 {
						port = 22
					}
					password := target.Password
					if password == "" {
						password = ""
					}
					args := []string{scriptPath, target.Host, fmt.Sprintf("%d", port), target.User, password}
					executeScript(task, runID, executedBy, pythonBin, args, target.Host, taskCfg.getTimeout(), resultCh)
				})
			}
		} else {
			inventoryPath := filepath.Join(workDir, "inventory_"+timestamp+".json")
			writeInventory(inventoryPath, targets)
			wg.Add(1)
			safeGo("inspection-ssh-perf-batch", func() {
				defer wg.Done()
				args := []string{scriptPath, "--inventory", inventoryPath, "--workers", "5"}
				executeScript(task, runID, executedBy, pythonBin, args, fmt.Sprintf("batch(%d)", len(targets)), taskCfg.getTimeout(), resultCh)
			})
		}

	default:
		errMsg := fmt.Sprintf("unsupported tool_type: %s", taskCfg.ToolType)
		log.Printf("[runScriptTask] %s", errMsg)
		resultCh <- InspectionResult{
			ID: uuid.New().String(), TaskID: task.ID, RunID: runID,
			Target: "", Status: "failed", ErrorMsg: errMsg,
			ExecutedBy: executedBy, CreatedAt: nowStr(),
		}
		return nil
	}

	safeGo("inspection-wait", func() {
		wg.Wait()
		close(resultCh)
	})

	var results []InspectionResult
	for r := range resultCh {
		results = append(results, r)
	}
	return results
}

func executeScript(task InspectionTask, runID, executedBy, pythonBin string, args []string, target string, timeout time.Duration, resultCh chan<- InspectionResult) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, pythonBin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	status := "success"
	errMsg := ""
	if err := cmd.Run(); err != nil {
		status = "failed"
		errMsg = err.Error()
		if s := stderr.String(); s != "" {
			errMsg += "\n" + s
		}
	}

	log.Printf("[runScriptTask] target=%s status=%s cmd=%s", target, status, strings.Join(args, " "))

	resultCh <- InspectionResult{
		ID:         uuid.New().String(),
		TaskID:     task.ID,
		RunID:      runID,
		Target:     target,
		Status:     status,
		Output:     stdout.String(),
		ErrorMsg:   errMsg,
		ExecutedBy: executedBy,
		CreatedAt:  nowStr(),
	}
}

func writeInventory(path string, targets []TargetConfig) {
	type invEntry struct {
		Host          string `json:"host"`
		Port          int    `json:"port"`
		User          string `json:"user"`
		Password      string `json:"password,omitempty"`
		KeyFile       string `json:"key_file,omitempty"`
		KeyPassphrase string `json:"key_passphrase,omitempty"`
	}
	entries := make([]invEntry, 0, len(targets))
	for _, t := range targets {
		entry := invEntry{
			Host:          t.Host,
			Port:          t.Port,
			User:          t.User,
			Password:      t.Password,
			KeyFile:       t.KeyFile,
			KeyPassphrase: t.KeyPassphrase,
		}
		if entry.Port == 0 {
			entry.Port = 22
		}
		if entry.User == "" {
			entry.User = "root"
		}
		entries = append(entries, entry)
	}
	data, _ := json.MarshalIndent(entries, "", "  ")
	os.WriteFile(path, data, 0644)
}

func mysqlCredentialArgs(cfg TaskConfig) []string {
	var args []string
	if len(cfg.MySQLCredentials) > 0 {
		data, _ := json.Marshal(cfg.MySQLCredentials)
		args = append(args, "--mysql-credentials", string(data))
		if cfg.SQLQuery != "" {
			args = append(args, "--sql", cfg.SQLQuery)
		}
		return args
	}
	if cfg.MySQLHost != "" {
		args = append(args, "--mysql-host", cfg.MySQLHost)
	}
	if cfg.MySQLPort != "" {
		args = append(args, "--mysql-port", cfg.MySQLPort)
	}
	if cfg.MySQLUser != "" {
		args = append(args, "--mysql-user", cfg.MySQLUser)
	}
	if cfg.MySQLPass != "" {
		args = append(args, "--mysql-password", cfg.MySQLPass)
	}
	if cfg.SQLQuery != "" {
		args = append(args, "--sql", cfg.SQLQuery)
	}
	return args
}
