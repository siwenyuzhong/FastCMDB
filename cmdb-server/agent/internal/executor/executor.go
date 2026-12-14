package executor

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cmdb-agent/internal/config"
	"cmdb-agent/internal/execproc"
)

type Executor struct {
	config *config.AgentConfig
	sem    chan struct{}
	mu     sync.RWMutex
	tasks  map[string]*Task
}

type Task struct {
	ID         string            `json:"id"`
	ScriptType string            `json:"script_type"`
	Content    string            `json:"content"`
	Params     map[string]string `json:"params"`
	Status     string            `json:"status"`
	Stdout     string            `json:"stdout"`
	Stderr     string            `json:"stderr"`
	ExitCode   int               `json:"exit_code"`
	Error      string            `json:"error,omitempty"`
	StartedAt  time.Time         `json:"started_at"`
	FinishedAt *time.Time        `json:"finished_at,omitempty"`

	// cancel 由 Execute 在登记任务前写入，供 Cancel 终止正在运行的脚本；不参与序列化。
	cancel context.CancelFunc
}

type ExecRequest struct {
	TaskID     string            `json:"task_id"`
	ScriptType string            `json:"script_type"`
	Content    string            `json:"content"`
	Params     map[string]string `json:"params"`
	Timeout    int               `json:"timeout"`
	Files      []ExecFile        `json:"files,omitempty"`
}

// ExecFile 为随脚本一起下发的三方依赖文件（Name 为相对路径，DataBase 为 base64 内容）。
type ExecFile struct {
	Name     string `json:"name"`
	DataBase string `json:"data_base"`
}

type ExecResponse struct {
	TaskID     string     `json:"task_id"`
	Status     string     `json:"status"`
	Stdout     string     `json:"stdout"`
	Stderr     string     `json:"stderr"`
	ExitCode   int        `json:"exit_code"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	DurationMs int64      `json:"duration_ms"`
}

func New(cfg *config.AgentConfig) *Executor {
	return &Executor{
		config: cfg,
		sem:    make(chan struct{}, cfg.Executor.MaxConcurrent),
		tasks:  make(map[string]*Task),
	}
}

func (e *Executor) Execute(ctx context.Context, req *ExecRequest) (*ExecResponse, error) {
	if !e.config.IsScriptTypeAllowed(req.ScriptType) {
		return nil, fmt.Errorf("script type %s not allowed", req.ScriptType)
	}

	e.sem <- struct{}{}
	defer func() { <-e.sem }()

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = e.config.Executor.Timeout
	}

	// 先派生可取消上下文，再登记任务：避免「取消」请求落在登记与创建 ctx 的间隙里失效
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	task := &Task{
		ID:         req.TaskID,
		ScriptType: req.ScriptType,
		Content:    req.Content,
		Params:     req.Params,
		Status:     "running",
		StartedAt:  time.Now(),
		cancel:     cancel,
	}

	e.mu.Lock()
	e.tasks[task.ID] = task
	e.mu.Unlock()

	defer func() {
		e.mu.Lock()
		delete(e.tasks, task.ID)
		e.mu.Unlock()
	}()

	// 无论有无三方依赖，脚本一律写进「本次任务独占」的临时目录，执行结束（含出错/超时/取消）后必然删除。
	// 旧实现在无依赖分支只写文件、从不回收，导致 /tmp 永久堆积脚本，且拼进脚本头部的入参明文（可能含
	// 密码/token）长期残留在目标机上；现在入参统一走环境变量，脚本正文不再内联参数值。
	cmd, cleanup, err := e.buildCommand(ctx, req)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	var stdout, stderr execproc.SyncBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// 取消或超时时终止整棵进程树，并避免子进程持有输出管道导致 Wait 永久阻塞
	execproc.Setup(cmd, 5*time.Second)

	err = cmd.Run()

	now := time.Now()
	task.FinishedAt = &now
	task.Stdout = stdout.String()
	task.Stderr = stderr.String()

	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		task.Status = "failed"
		task.ExitCode = -1
		task.Error = fmt.Sprintf("execution timeout (%ds)", timeout)
	case errors.Is(ctx.Err(), context.Canceled):
		// 服务端显式调用取消接口，或下发方断开连接
		task.Status = "cancelled"
		task.ExitCode = -1
		task.Error = "task cancelled"
	case err != nil:
		task.Status = "failed"
		if exitErr, ok := err.(*exec.ExitError); ok {
			task.ExitCode = exitErr.ExitCode()
		} else {
			task.ExitCode = -1
			task.Error = err.Error()
		}
	default:
		task.Status = "completed"
		task.ExitCode = 0
	}

	slog.Info("script executed",
		"task_id", task.ID,
		"type", task.ScriptType,
		"status", task.Status,
		"exit_code", task.ExitCode,
		"duration_ms", now.Sub(task.StartedAt).Milliseconds(),
	)

	return &ExecResponse{
		TaskID:     task.ID,
		Status:     task.Status,
		Stdout:     task.Stdout,
		Stderr:     task.Stderr,
		ExitCode:   task.ExitCode,
		Error:      task.Error,
		StartedAt:  task.StartedAt,
		FinishedAt: task.FinishedAt,
		DurationMs: now.Sub(task.StartedAt).Milliseconds(),
	}, nil
}

// buildCommand 按脚本类型构造执行命令；返回值第二个是「必须调用」的临时目录清理函数。
func (e *Executor) buildCommand(ctx context.Context, req *ExecRequest) (*exec.Cmd, func(), error) {
	if len(req.Files) > 0 {
		return e.buildBundleCommand(ctx, req)
	}
	switch req.ScriptType {
	case "python", "py":
		return e.buildPlainCommand(ctx, "main.py", e.config.GetPythonPath(), req)
	case "shell", "sh", "bash":
		return e.buildPlainCommand(ctx, "main.sh", "bash", req)
	case "powershell", "ps1":
		return e.buildPlainCommand(ctx, "main.ps1", "powershell", req)
	case "bat", "cmd":
		return e.buildPlainCommand(ctx, "main.bat", "cmd", req)
	default:
		return nil, noopCleanup, fmt.Errorf("unsupported script type: %s", req.ScriptType)
	}
}

// noopCleanup 供「没有创建任何临时文件」的失败分支使用，保证调用方可以无条件 defer。
func noopCleanup() {}

// buildPlainCommand 把脚本写入本次任务独占的临时目录后执行，权限 0600（仅 Agent 运行用户可读），
// 执行结束由调用方 cleanup 删除。入参通过环境变量传递，不写入文件内容。
func (e *Executor) buildPlainCommand(ctx context.Context, mainName, interpreter string, req *ExecRequest) (*exec.Cmd, func(), error) {
	dir, err := taskTempDir()
	if err != nil {
		return nil, noopCleanup, fmt.Errorf("create task dir: %w", err)
	}
	cleanup := removeDirOnce(dir)
	scriptPath := filepath.Join(dir, mainName)
	if err := os.WriteFile(scriptPath, []byte(req.Content), 0600); err != nil {
		cleanup()
		return nil, noopCleanup, fmt.Errorf("write script: %w", err)
	}

	var cmd *exec.Cmd
	switch interpreter {
	case "powershell":
		cmd = exec.CommandContext(ctx, "powershell", "-ExecutionPolicy", "Bypass", "-File", scriptPath)
	case "cmd":
		cmd = exec.CommandContext(ctx, "cmd", "/c", scriptPath)
	default:
		cmd = exec.CommandContext(ctx, interpreter, scriptPath)
	}
	cmd.Env = e.buildEnv(req.Params)
	return cmd, cleanup, nil
}

// buildBundleCommand 将「脚本 + 三方依赖文件」写入同一个临时目录后执行，
// 保证脚本可引用依赖内容（工作目录即依赖目录，并将该目录加入 PYTHONPATH/PATH）。
func (e *Executor) buildBundleCommand(ctx context.Context, req *ExecRequest) (*exec.Cmd, func(), error) {
	dir, err := taskTempDir()
	if err != nil {
		return nil, noopCleanup, fmt.Errorf("create bundle dir: %w", err)
	}
	cleanup := removeDirOnce(dir)

	for _, f := range req.Files {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if name == "" || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "../") || strings.Contains(name, "/../") {
			continue
		}
		name = path.Clean(name)
		if name == "." || name == ".." {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(f.DataBase)
		if err != nil {
			cleanup()
			return nil, noopCleanup, fmt.Errorf("decode dep %s: %w", name, err)
		}
		full := filepath.Join(dir, filepath.FromSlash(name))
		if !strings.HasPrefix(full, dir+string(os.PathSeparator)) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			cleanup()
			return nil, noopCleanup, fmt.Errorf("mkdir dep: %w", err)
		}
		if err := os.WriteFile(full, data, 0644); err != nil {
			cleanup()
			return nil, noopCleanup, fmt.Errorf("write dep %s: %w", name, err)
		}
	}

	var mainName, scriptType string
	switch req.ScriptType {
	case "python", "py":
		mainName, scriptType = "main.py", "python"
	case "shell", "sh", "bash":
		mainName, scriptType = "main.sh", "shell"
	case "powershell", "ps1":
		mainName, scriptType = "main.ps1", "powershell"
	case "bat", "cmd":
		mainName, scriptType = "main.bat", "batch"
	default:
		cleanup()
		return nil, noopCleanup, fmt.Errorf("unsupported script type: %s", req.ScriptType)
	}
	scriptPath := filepath.Join(dir, mainName)
	// 脚本正文原样落盘（入参走环境变量，不再内联到文件里），权限 0600 仅 Agent 运行用户可读。
	if err := os.WriteFile(scriptPath, []byte(req.Content), 0600); err != nil {
		cleanup()
		return nil, noopCleanup, fmt.Errorf("write script: %w", err)
	}

	var cmd *exec.Cmd
	switch scriptType {
	case "python":
		cmd = exec.CommandContext(ctx, e.config.GetPythonPath(), scriptPath)
	case "powershell":
		cmd = exec.CommandContext(ctx, "powershell", "-ExecutionPolicy", "Bypass", "-File", scriptPath)
	case "batch":
		cmd = exec.CommandContext(ctx, "cmd", "/c", scriptPath)
	default:
		cmd = exec.CommandContext(ctx, "bash", scriptPath)
	}
	cmd.Dir = dir
	env := e.buildEnv(req.Params)
	env = appendEnvPrepend(env, "PYTHONPATH", dir)
	env = appendEnvPrepend(env, "PATH", dir)
	cmd.Env = env
	return cmd, cleanup, nil
}

func appendEnvPrepend(env []string, key, val string) []string {
	for i, kv := range env {
		if strings.HasPrefix(kv, key+"=") {
			cur := strings.TrimPrefix(kv, key+"=")
			if cur == "" {
				env[i] = key + "=" + val
			} else {
				env[i] = key + "=" + val + string(os.PathListSeparator) + cur
			}
			return env
		}
	}
	return append(env, key+"="+val)
}

// buildEnv 在进程环境基础上注入脚本入参：同时提供 K 与 PARAM_K 两种写法
// （K 兼容既有工具，PARAM_K 明确标注为「工具入参」，避免与系统环境变量重名时误覆盖）。
// 名称为空或含 '=' 的参数无法作为环境变量传递，直接跳过。
func (e *Executor) buildEnv(params map[string]string) []string {
	env := os.Environ()

	for k, v := range params {
		if k == "" || strings.Contains(k, "=") {
			continue
		}
		env = append(env, fmt.Sprintf("%s=%s", k, v))
		env = append(env, fmt.Sprintf("PARAM_%s=%s", k, v))
	}

	return env
}

func (e *Executor) GetTask(taskID string) *Task {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.tasks[taskID]
}

// Cancel 终止正在执行的脚本任务：取消其 context，被 exec.CommandContext 托管的进程随即收到 kill。
// 返回是否命中正在运行的任务；任务已结束或不存在时返回 false。
func (e *Executor) Cancel(taskID string) bool {
	e.mu.RLock()
	task := e.tasks[taskID]
	var cancel context.CancelFunc
	if task != nil {
		cancel = task.cancel
	}
	e.mu.RUnlock()

	if cancel == nil {
		return false
	}
	slog.Info("cancelling task", "task_id", taskID)
	cancel()
	return true
}
