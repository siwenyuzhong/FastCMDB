package handlers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cmdb-server/internal/execfg"
	"cmdb-server/internal/execproc"
	"cmdb-server/internal/scriptdeps"
	"cmdb-server/internal/sshx"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

type hostCredential struct {
	IP            string
	Port          int
	Username      string
	AuthType      string
	Password      string
	PrivateKey    string
	KeyPassphrase string
}

func hostKeyCallback() ssh.HostKeyCallback {
	return ssh.InsecureIgnoreHostKey()
}

func getHostCredential(ctx context.Context, hostID string) (*hostCredential, error) {
	var h hostCredential
	err := DB.QueryRowContext(ctx,
		`SELECT ip_address, port, username, auth_type, COALESCE(password,''), COALESCE(private_key,''), COALESCE(key_passphrase,'') FROM hosts WHERE id=$1`, hostID,
	).Scan(&h.IP, &h.Port, &h.Username, &h.AuthType, &h.Password, &h.PrivateKey, &h.KeyPassphrase)
	if err != nil {
		return nil, fmt.Errorf("host %s: %w", hostID, err)
	}
	if h.Port == 0 {
		h.Port = 22
	}
	decKey, err := decryptPrivateKey(h.PrivateKey)
	if err != nil {
		log.Printf("[WARN] decrypt private key for host %s: %v", hostID, err)
	}
	h.PrivateKey = decKey
	return &h, nil
}

func buildRemoteScript(scriptContent, scriptType string, input map[string]any) string {
	var preamble strings.Builder
	switch scriptType {
	case "python", "py":
		preamble.WriteString("import os\n")
		for k, v := range input {
			val := strings.ReplaceAll(fmt.Sprintf("%v", v), "'", "'\\''")
			preamble.WriteString(fmt.Sprintf("os.environ['%s'] = '%s'\n", k, val))
			preamble.WriteString(fmt.Sprintf("os.environ['INPUT_%s'] = '%s'\n", strings.ToUpper(k), val))
		}
		preamble.WriteString("\n")
	case "powershell", "ps1":
		for k, v := range input {
			val := strings.ReplaceAll(fmt.Sprintf("%v", v), "'", "''")
			preamble.WriteString(fmt.Sprintf("$env:%s = '%s'\n", k, val))
			preamble.WriteString(fmt.Sprintf("$env:INPUT_%s = '%s'\n", strings.ToUpper(k), val))
		}
		preamble.WriteString("\n")
	case "bat", "cmd":
		for k, v := range input {
			preamble.WriteString(fmt.Sprintf("set %s=%v\n", k, v))
			preamble.WriteString(fmt.Sprintf("set INPUT_%s=%v\n", strings.ToUpper(k), v))
		}
		preamble.WriteString("\n")
	default:
		for k, v := range input {
			preamble.WriteString(fmt.Sprintf("export %s=%v\n", k, v))
			preamble.WriteString(fmt.Sprintf("export INPUT_%s=%v\n", strings.ToUpper(k), v))
		}
		preamble.WriteString("\n")
	}
	return preamble.String() + scriptContent
}

// newSSHClient 根据主机凭据建立 SSH 连接。
func newSSHClient(host *hostCredential) (*ssh.Client, error) {
	config := &ssh.ClientConfig{
		User:            host.Username,
		HostKeyCallback: hostKeyCallback(),
		Timeout:         10 * time.Second,
	}

	if host.AuthType == "key" || host.PrivateKey != "" {
		var signer ssh.Signer
		var err error
		if host.KeyPassphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(host.PrivateKey), []byte(host.KeyPassphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(host.PrivateKey))
		}
		if err != nil {
			return nil, fmt.Errorf("parse private key: %v", err)
		}
		config.Auth = []ssh.AuthMethod{ssh.PublicKeys(signer)}
	} else {
		config.Auth = []ssh.AuthMethod{ssh.Password(host.Password)}
	}

	addr := host.IP + ":" + strconv.Itoa(host.Port)
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return nil, fmt.Errorf("connect %s: %v", addr, err)
	}
	return client, nil
}

// runRemoteSSHCommand 在一个 SSH session 中执行命令并捕获输出（不限制命令执行时长）。
func runRemoteSSHCommand(client *ssh.Client, cmd string, stdin io.Reader) (string, string, error) {
	return runRemoteSSHCommandWithTimeout(context.Background(), client, cmd, stdin, 0)
}

// runRemoteSSHCommandWithTimeout 在一个 SSH session 中执行命令并捕获输出。
// timeout > 0 时超时后会终止远端进程组，并返回带有超时说明的错误；
// ctx 取消时同样会终止远端进程组。
func runRemoteSSHCommandWithTimeout(ctx context.Context, client *ssh.Client, cmd string, stdin io.Reader, timeout time.Duration) (string, string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", "", fmt.Errorf("session: %v", err)
	}
	defer session.Close()
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	session.Stdin = stdin
	err = sshx.RunSession(ctx, session, cmd, timeout)
	if errors.Is(err, sshx.ErrExecTimeout) {
		return stdout.String(), stderr.String(), fmt.Errorf("执行超时（%d秒）: %w", int(timeout.Seconds()), err)
	}
	if errors.Is(err, sshx.ErrExecCancelled) {
		return stdout.String(), stderr.String(), fmt.Errorf("执行已取消: %w", err)
	}
	return stdout.String(), stderr.String(), err
}

// RunScriptBundleSSH 将「脚本+三方依赖」打包下发到远程主机同一目录内执行（Linux/Python/Shell）。
// scriptContent 为最终脚本全文（含参数预处理）；envPrefix 为执行命令前的 shell 环境变量赋值串（可为空）。
// timeout 为脚本执行超时时间，0 表示不限制；ctx 取消时同样会终止远端脚本。
func RunScriptBundleSSH(ctx context.Context, client *ssh.Client, scriptContent, scriptType, envPrefix string, deps []scriptdeps.DepFile, timeout time.Duration) (string, string) {
	switch scriptType {
	case "python", "py", "shell", "sh", "bash":
	default:
		return "", "工具包含三方依赖，SSH 远程执行目前仅支持 Python/Shell 脚本"
	}
	mainName := scriptdeps.MainScriptNameFor(scriptType)
	interpreter := "bash"
	if mainName == "main.py" {
		interpreter = "python3"
	}
	tarball, err := scriptdeps.BuildTarGz(mainName, scriptContent, deps)
	if err != nil {
		return "", "build dependency bundle: " + err.Error()
	}
	dir := "/tmp/cmdb_tool_" + uuid.New().String()
	// 1. 通过 stdin 流式下发 base64(tar.gz)，解包到同一目录
	b64 := base64.StdEncoding.EncodeToString(tarball)
	_, serr, err := runRemoteSSHCommand(client,
		fmt.Sprintf("mkdir -p '%s' && base64 -d | tar xzf - -C '%s'", dir, dir), strings.NewReader(b64))
	if err != nil || strings.TrimSpace(serr) != "" {
		_, _, _ = runRemoteSSHCommand(client, fmt.Sprintf("rm -rf '%s'", dir), nil)
		msg := serr
		if err != nil {
			msg = err.Error()
		}
		return "", "upload dependency bundle: " + strings.TrimSpace(msg)
	}
	// 2. 执行脚本（工作目录即依赖目录，Python sys.path[0]/cwd 均可直接引用依赖）
	//    并用 trap 兜底：即使本端连接中断 / 进程被杀导致第 3 步没跑到，远端 shell 退出时也会自删。
	guarded := fmt.Sprintf("d='%s'; trap 'rm -rf \"$d\"' EXIT HUP INT TERM; cd '%s' && %s%s %s", dir, dir, envPrefix, interpreter, mainName)
	stdout, stderr, rerr := runRemoteSSHCommandWithTimeout(ctx, client, guarded, nil, timeout)
	// 3. 清理（正常路径显式删除，与 trap 互为兜底）
	_, _, _ = runRemoteSSHCommand(client, fmt.Sprintf("rm -rf '%s'", dir), nil)
	if rerr != nil {
		errMsg := strings.TrimSpace(stderr)
		if errors.Is(rerr, sshx.ErrExecTimeout) {
			// 超时信息优先，避免被部分 stderr 覆盖
			errMsg = rerr.Error()
			if strings.TrimSpace(stderr) != "" {
				errMsg = errMsg + "\n" + strings.TrimSpace(stderr)
			}
		} else if errMsg == "" {
			errMsg = rerr.Error()
		}
		return stdout, errMsg
	}
	return stdout, ""
}

func executeScriptOnHost(ctx context.Context, host *hostCredential, scriptContent, scriptType string, input map[string]any, deps []scriptdeps.DepFile) (string, string) {
	client, err := newSSHClient(host)
	if err != nil {
		return "", err.Error()
	}
	defer client.Close()

	finalScript := buildRemoteScript(scriptContent, scriptType, input)

	if len(deps) > 0 {
		return RunScriptBundleSSH(ctx, client, finalScript, scriptType, "", deps, execfg.SSHExec())
	}

	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Sprintf("session: %v", err)
	}
	defer session.Close()

	var cmd string
	switch scriptType {
	case "shell", "sh":
		cmd = "bash -s"
	case "python", "py":
		cmd = "python3 -s"
	case "powershell", "ps1":
		cmd = "powershell -NoProfile -ExecutionPolicy Bypass -Command -"
	case "bat", "cmd":
		cmd = "cmd /Q"
	default:
		cmd = "bash -s"
	}

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	session.Stdin = strings.NewReader(finalScript)

	// 远程脚本执行时长受 EXEC_TIMEOUT.ssh_exec_sec 约束：原先无限制，
	// 脚本在目标机挂死会一直占住协程与 SSH 连接。
	runErr := sshx.RunSession(ctx, session, cmd, execfg.SSHExec())
	if errors.Is(runErr, sshx.ErrExecTimeout) {
		return stdout.String(), fmt.Sprintf("执行超时（%d秒）", int(execfg.SSHExec().Seconds()))
	}
	if runErr != nil {
		errMsg := stderr.String()
		if errMsg == "" {
			errMsg = runErr.Error()
		}
		return stdout.String(), errMsg
	}

	return stdout.String(), ""
}

func ExecuteRemotely(ctx context.Context, hostID, taskType, workflowID, scriptID, scriptVersionID, userID string, input map[string]any) (string, string) {
	host, err := getHostCredential(ctx, hostID)
	if err != nil {
		return "", fmt.Sprintf("get host credential: %v", err)
	}

	if taskType == "script" {
		scriptContent, scriptType := LoadScriptContent(ctx, scriptID, scriptVersionID)
		if strings.TrimSpace(scriptContent) == "" {
			return "", "script not found"
		}
		input = ApplyPasswordBindings(ctx, scriptID, input)
		return executeScriptOnHost(ctx, host, scriptContent, scriptType, input, ScriptDepFiles(ctx, scriptID))
	}
	if taskType == "orchestration" {
		return executeOrchWorkflowOnHost(ctx, host, workflowID, input)
	}
	return "", fmt.Sprintf("unsupported task type: %s", taskType)
}

var orchVarRe = regexp.MustCompile(`\{\{([^}]+)\}\}`)

func orchResolveVars(template string, vars map[string]string) string {
	return orchVarRe.ReplaceAllStringFunc(template, func(match string) string {
		key := strings.TrimSpace(match[2 : len(match)-2])
		if val, ok := vars[key]; ok {
			return val
		}
		return match
	})
}

func orchResolveConditionExpr(expr string, nodeOutputs map[string]string) string {
	return orchVarRe.ReplaceAllStringFunc(expr, func(match string) string {
		path := strings.TrimSpace(match[2 : len(match)-2])
		parts := strings.SplitN(path, ".", 2)
		nodeID := parts[0]
		val, ok := nodeOutputs[nodeID]
		if !ok {
			return match
		}
		if len(parts) == 1 {
			b, _ := json.Marshal(val)
			return string(b)
		}
		var data map[string]interface{}
		if json.Unmarshal([]byte(val), &data) == nil {
			if v, found := data[parts[1]]; found {
				b, _ := json.Marshal(v)
				return string(b)
			}
		}
		b, _ := json.Marshal(val)
		return string(b)
	})
}

func orchEvaluateCondition(condition string, nodeOutputs map[string]string) (bool, error) {
	resolved := orchResolveConditionExpr(condition, nodeOutputs)

	var varDecls []string
	for k, v := range nodeOutputs {
		var jsVal string
		var d map[string]interface{}
		if json.Unmarshal([]byte(v), &d) == nil {
			b, _ := json.Marshal(d)
			jsVal = string(b)
		} else {
			b, _ := json.Marshal(v)
			jsVal = string(b)
		}
		safeKey := regexp.MustCompile(`[^a-zA-Z0-9_]`).ReplaceAllString(k, "_")
		varDecls = append(varDecls, fmt.Sprintf("var %s = %s;", safeKey, jsVal))
	}
	jsScript := fmt.Sprintf(`%s
const result = Boolean(%s);
console.log(JSON.stringify({output: result}));`, strings.Join(varDecls, "\n"), resolved)

	tmpFile := filepath.Join(os.TempDir(), "orch_cond_"+uuid.New().String()+".js")
	if err := os.WriteFile(tmpFile, []byte(jsScript), 0644); err != nil {
		return false, fmt.Errorf("write temp JS: %w", err)
	}
	defer os.Remove(tmpFile)

	// 条件判断的 node 进程同样受 EXEC_TIMEOUT.workflow_node_sec 约束：
	// 表达式写死循环时不会永久占住协程（与 internal/orchestration 的同类判断保持一致）。
	condCtx, condCancel := context.WithTimeout(context.Background(), execfg.WorkflowNode())
	defer condCancel()
	cmd := exec.CommandContext(condCtx, "node", tmpFile)
	execproc.Setup(cmd, 3*time.Second)
	out, err := cmd.Output()
	if errors.Is(condCtx.Err(), context.DeadlineExceeded) {
		return false, fmt.Errorf("条件判断执行超时（%d秒）", int(execfg.WorkflowNode().Seconds()))
	}
	if err != nil {
		return false, fmt.Errorf("condition eval error: %v", err)
	}

	var res map[string]interface{}
	if json.Unmarshal(out, &res) != nil {
		return false, fmt.Errorf("condition parse failed: %s", string(out))
	}
	v, ok := res["output"]
	if !ok {
		return false, fmt.Errorf("condition missing output")
	}
	b, isBool := v.(bool)
	return isBool && b, nil
}

func executeOrchWorkflowOnHost(ctx context.Context, host *hostCredential, workflowID string, input map[string]any) (string, string) {
	startTime := time.Now()

	var nodesJSON, connectionsJSON string
	err := DB.QueryRowContext(ctx,
		`SELECT nodes, connections FROM tool_orchestration_workflows WHERE id=$1`, workflowID,
	).Scan(&nodesJSON, &connectionsJSON)
	if err != nil {
		return "", fmt.Sprintf("orchestration workflow not found: %v", err)
	}

	var nodes []map[string]interface{}
	var connections []map[string]interface{}
	json.Unmarshal([]byte(nodesJSON), &nodes)
	json.Unmarshal([]byte(connectionsJSON), &connections)

	nodeMap := map[string]map[string]interface{}{}
	for _, n := range nodes {
		nid, _ := n["id"].(string)
		nodeMap[nid] = n
	}

	children := map[string][]string{}
	for _, conn := range connections {
		src, _ := conn["from"].(string)
		dst, _ := conn["to"].(string)
		children[src] = append(children[src], dst)
	}

	var startID string
	for _, n := range nodes {
		t, _ := n["type"].(string)
		if t == "start" {
			startID, _ = n["id"].(string)
			break
		}
	}
	if startID == "" {
		return "", "no start node found"
	}

	inputStr := map[string]string{}
	for k, v := range input {
		switch val := v.(type) {
		case string:
			inputStr[k] = val
		case float64:
			inputStr[k] = fmt.Sprintf("%g", val)
		case bool:
			if val {
				inputStr[k] = "true"
			} else {
				inputStr[k] = "false"
			}
		default:
			b, _ := json.Marshal(val)
			inputStr[k] = string(b)
		}
	}

	nodeOutputs := map[string]string{}
	nodeOutputs["__input__"] = mustJSON(inputStr)
	nodeStates := map[string]string{}
	nodeSnapshots := map[string]map[string]interface{}{}
	nodeBranches := map[string]string{}
	queue := []string{startID}
	visited := map[string]bool{}
	var allOutputs []string
	execErr := ""

	for len(queue) > 0 {
		currentID := queue[0]
		queue = queue[1:]

		if visited[currentID] {
			continue
		}
		visited[currentID] = true

		nd := nodeMap[currentID]
		if nd == nil {
			continue
		}
		nt, _ := nd["type"].(string)
		nodeSnapshots[currentID] = map[string]interface{}{
			"type":  nt,
			"label": nd["data"].(map[string]interface{})["label"],
		}

		if nt == "start" || nt == "end" {
			nodeStates[currentID] = "success"
			if nt == "end" {
				for _, n := range nodes {
					nid, _ := n["id"].(string)
					if nid != "start" && nid != "end" {
						if out, ok := nodeOutputs[nid]; ok {
							allOutputs = append(allOutputs, fmt.Sprintf("%s: %s", nid, out))
						}
					}
				}
			}
			for _, child := range children[currentID] {
				if !visited[child] {
					queue = append(queue, child)
				}
			}
			continue
		}

		if nt == "condition" {
			data, _ := nd["data"].(map[string]interface{})
			condition, _ := data["condition"].(string)
			trueTarget, _ := data["trueTarget"].(string)
			falseTarget, _ := data["falseTarget"].(string)

			if condition == "" {
				nodeStates[currentID] = "success"
				if trueTarget != "" && !visited[trueTarget] {
					queue = append(queue, trueTarget)
				}
				continue
			}

			result, err := orchEvaluateCondition(condition, nodeOutputs)
			if err != nil {
				nodeStates[currentID] = "error"
				execErr = fmt.Sprintf("condition eval error at %s: %v", currentID, err)
				break
			}

			target := falseTarget
			if result {
				target = trueTarget
			}
			nodeStates[currentID] = "success"
			if target != "" {
				nodeBranches[currentID] = target
				if !visited[target] {
					queue = append(queue, target)
				}
			}
			continue
		}

		if nt == "timer" {
			nodeStates[currentID] = "success"
			for _, child := range children[currentID] {
				if !visited[child] {
					queue = append(queue, child)
				}
			}
			continue
		}

		// Task node
		data, _ := nd["data"].(map[string]interface{})
		scriptID, _ := data["scriptId"].(string)
		envMap, _ := data["env"].(map[string]interface{})

		if scriptID == "" {
			nodeStates[currentID] = "success"
			for _, child := range children[currentID] {
				if !visited[child] {
					queue = append(queue, child)
				}
			}
			continue
		}

		var scriptContent, scriptType string
		DB.QueryRowContext(ctx, `SELECT content, type FROM scripts WHERE id=$1`, scriptID).Scan(&scriptContent, &scriptType)
		if scriptContent == "" {
			nodeStates[currentID] = "error"
			execErr = fmt.Sprintf("script %s not found", scriptID)
			break
		}

		resolvedEnv := map[string]string{}
		mergeVars := map[string]string{}
		for k, v := range inputStr {
			mergeVars[k] = v
			if idx := strings.Index(k, "__"); idx > 0 {
				mergeVars[k[idx+2:]] = v
			}
		}
		for k, v := range nodeOutputs {
			mergeVars[k] = v
		}
		for k, v := range envMap {
			vs, _ := v.(string)
			resolved := orchResolveVars(vs, mergeVars)
			if resolved == "" {
				prefixed := currentID + "__" + k
				if inputVal, ok := inputStr[prefixed]; ok {
					resolved = inputVal
				} else if inputVal, ok := inputStr[k]; ok {
					resolved = inputVal
				}
			}
			resolvedEnv[k] = resolved
		}

		resolvedEnvAny := map[string]any{}
		for k, v := range resolvedEnv {
			resolvedEnvAny[k] = v
		}
		resolvedEnvAny = ApplyPasswordBindings(ctx, scriptID, resolvedEnvAny)
		result, scriptErr := executeScriptOnHost(ctx, host, scriptContent, scriptType, resolvedEnvAny, ScriptDepFiles(ctx, scriptID))
		if scriptErr != "" {
			nodeStates[currentID] = "error"
			nodeOutputs[currentID] = "ERROR: " + scriptErr
			execErr = fmt.Sprintf("script %s on %s failed: %s", scriptID, currentID, scriptErr)
			break
		}

		nodeStates[currentID] = "success"
		nodeOutputs[currentID] = result

		for _, child := range children[currentID] {
			if !visited[child] {
				queue = append(queue, child)
			}
		}
	}

	status := "success"
	if execErr != "" {
		status = "failed"
	}

	for _, n := range nodes {
		nid, _ := n["id"].(string)
		if _, ok := nodeStates[nid]; !ok {
			nodeStates[nid] = "pending"
		}
	}

	statesJSON, _ := json.Marshal(nodeStates)
	logsJSON, _ := json.Marshal(nodeOutputs)
	branchesJSON, _ := json.Marshal(nodeBranches)
	snapshotsJSON, _ := json.Marshal(nodeSnapshots)
	execID := uuid.New().String()

	_, _ = DB.ExecContext(ctx,
		`INSERT INTO tool_orchestration_executions (id, workflow_id, status, node_states, node_logs, node_branches, node_snapshots, started_at, finished_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		execID, workflowID, status, string(statesJSON), string(logsJSON), string(branchesJSON), string(snapshotsJSON), startTime, time.Now())

	outputMap := map[string]any{
		"node_outputs": nodeOutputs,
	}
	if len(allOutputs) > 0 {
		outputMap["outputs"] = allOutputs
	}
	resultJSON, _ := json.Marshal(outputMap)
	return string(resultJSON), execErr
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
