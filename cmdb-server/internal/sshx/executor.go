package sshx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"cmdb-server/internal/execfg"
)

// ErrExecTimeout 表示远程命令执行超时。
var ErrExecTimeout = errors.New("远程命令执行超时")

// ErrExecCancelled 表示远程命令执行被取消。
var ErrExecCancelled = errors.New("远程命令执行已取消")

// DefaultExecTimeout 远程命令执行的默认超时时间，取自 EXEC_TIMEOUT.ssh_exec_sec。
// 调用方没有显式设置 Config.ExecTimeout 时用它兜底。
func DefaultExecTimeout() time.Duration { return execfg.SSHExec() }

type Config struct {
	Host       string
	Port       int
	Username   string
	Password   string
	PrivateKey string
	// Timeout 为 SSH 建连（TCP + 握手）超时时间。
	Timeout time.Duration
	// ExecTimeout 为远程命令执行超时时间，0 表示不限制（仅受建连超时约束）。
	ExecTimeout time.Duration
}

type Result struct {
	Output     string `json:"output"`
	Error      string `json:"error"`
	ReturnCode int    `json:"returncode"`
	Success    bool   `json:"success"`
}

func Dial(cfg *Config) (*gossh.Client, error) {
	config := &gossh.ClientConfig{
		User:            cfg.Username,
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         cfg.Timeout,
	}

	// Support more encryption algorithms for compatibility
	config.SetDefaults()

	// Debug logging
	log.Printf("[ssh] Connecting to %s:%d as user %s", cfg.Host, cfg.Port, cfg.Username)
	log.Printf("[ssh] Auth methods: password=%v, privateKey=%v", cfg.Password != "", cfg.PrivateKey != "")

	// Build auth methods
	var authMethods []gossh.AuthMethod
	if cfg.Password != "" {
		authMethods = append(authMethods, gossh.Password(cfg.Password))
	}
	if cfg.PrivateKey != "" {
		signer, err := gossh.ParsePrivateKey([]byte(cfg.PrivateKey))
		if err != nil {
			log.Printf("[ssh] Failed to parse private key: %v", err)
			return nil, fmt.Errorf("parse key: %w", err)
		}
		authMethods = append(authMethods, gossh.PublicKeys(signer))
	}

	if len(authMethods) == 0 {
		log.Printf("[ssh] WARNING: No authentication methods provided")
	}

	config.Auth = authMethods

	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	log.Printf("[ssh] Dialing %s...", addr)

	client, err := gossh.Dial("tcp", addr, config)
	if err != nil {
		// Enhanced error logging
		log.Printf("[ssh] Connection failed: %v", err)
		log.Printf("[ssh] Possible causes:")
		log.Printf("[ssh]   - Wrong username or password")
		log.Printf("[ssh]   - SSH server not running on port %d", cfg.Port)
		log.Printf("[ssh]   - Firewall blocking connection")
		log.Printf("[ssh]   - SSH server configuration issues")
		log.Printf("[ssh]   - Encryption algorithm mismatch")
		return nil, fmt.Errorf("SSH dial failed: %w", err)
	}

	log.Printf("[ssh] Connection established successfully")
	return client, nil
}

// syncBuffer 线程安全的输出缓冲区：session.Run 在独立 goroutine 中执行，
// 超时分支读取缓冲区时可能与 SSH 的输出拷贝协程并发，故需要加锁。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Execute 执行远程命令。命令执行时长受 cfg.ExecTimeout 约束；
// 未显式设置时回落到 EXEC_TIMEOUT.ssh_exec_sec，不再无限期挂住会话与协程。
func Execute(cfg *Config, command string) *Result {
	timeout := cfg.ExecTimeout
	if timeout <= 0 {
		timeout = DefaultExecTimeout()
	}
	return ExecuteWithTimeout(cfg, command, timeout)
}

// ExecuteWithTimeout 执行远程命令，并在超过 timeout 后终止远端进程。
// timeout <= 0 表示不限制命令执行时长（仅受 SSH 建连超时约束）。
func ExecuteWithTimeout(cfg *Config, command string, timeout time.Duration) *Result {
	return ExecuteWithContext(context.Background(), cfg, command, timeout)
}

// ExecuteWithContext 执行远程命令。
// ctx 取消时同样会终止远端进程；timeout <= 0 表示不限制命令执行时长。
func ExecuteWithContext(ctx context.Context, cfg *Config, command string, timeout time.Duration) *Result {
	if ctx == nil {
		ctx = context.Background()
	}
	client, err := Dial(cfg)
	if err != nil {
		return &Result{Error: fmt.Sprintf("SSH连接失败: %v", err), Success: false, ReturnCode: -1}
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return &Result{Error: fmt.Sprintf("创建session失败: %v", err), Success: false, ReturnCode: -1}
	}
	defer session.Close()

	var stdout, stderr syncBuffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	err = RunSession(ctx, session, command, timeout)
	if errors.Is(err, ErrExecTimeout) {
		return &Result{
			Output:     stdout.String(),
			Error:      fmt.Sprintf("执行超时（%d秒）", int(timeout.Seconds())),
			ReturnCode: -1,
			Success:    false,
		}
	}
	if errors.Is(err, ErrExecCancelled) {
		return &Result{
			Output:     stdout.String(),
			Error:      "执行已取消",
			ReturnCode: -1,
			Success:    false,
		}
	}

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*gossh.ExitError); ok {
			exitCode = exitErr.ExitStatus()
		} else {
			return &Result{
				Output:     stdout.String(),
				Error:      fmt.Sprintf("执行失败: %v", err),
				ReturnCode: -1,
				Success:    false,
			}
		}
	}
	return &Result{
		Output:     stdout.String(),
		Error:      stderr.String(),
		ReturnCode: exitCode,
		Success:    exitCode == 0,
	}
}

// RunSession 在给定 SSH 会话中执行命令。
// ctx 取消或 timeout 到期时会向远端进程组投递 SIGKILL（OpenSSH 以进程组为单位投递，
// 可一并结束脚本及其子进程），并返回包装了 ErrExecCancelled / ErrExecTimeout 的错误。
func RunSession(ctx context.Context, session *gossh.Session, command string, timeout time.Duration) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 && ctx.Done() == nil {
		return session.Run(command)
	}

	done := make(chan error, 1)
	go func() {
		done <- session.Run(command)
	}()

	var timeoutCh <-chan time.Time
	if timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		timeoutCh = timer.C
	}

	select {
	case err := <-done:
		return err
	case <-timeoutCh:
		killRemoteProcess(session)
		// 给远端一点时间退出并回收已产生的输出
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		return ErrExecTimeout
	case <-ctx.Done():
		killRemoteProcess(session)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		return ErrExecCancelled
	}
}

// killRemoteProcess 尽力终止远端进程组。
func killRemoteProcess(session *gossh.Session) {
	if session == nil {
		return
	}
	if err := session.Signal(gossh.SIGKILL); err != nil {
		log.Printf("[ssh] 终止远端进程失败: %v", err)
	}
}

func ExecuteLocal(command string, timeout time.Duration) *Result {
	cmd := execCommand(command, timeout)
	return cmd.Run()

}

type localCmd struct {
	command string
	timeout time.Duration
}

func execCommand(command string, timeout time.Duration) *localCmd {
	return &localCmd{command: command, timeout: timeout}
}

func (c *localCmd) Run() *Result {
	// 调用方传入的 timeout 必须生效：以前这里直接 NewProcess(command)，
	// 把参数丢掉了，本地命令一律用默认超时，配置里的值形同虚设。
	proc := NewProcess(c.command)
	if c.timeout > 0 {
		proc.Timeout = c.timeout
	}
	return proc.Run()
}
