package sshx

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"
)

// startTestSSHServer 启动一个仅用于测试的最小 SSH 服务端。
// 它会真实执行收到的命令；收到 signal 请求（客户端超时后投递 SIGKILL）时终止该命令。
func startTestSSHServer(t *testing.T) (host string, port int, stop func()) {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := gossh.NewSignerFromKey(key)
	if err != nil {
		t.Fatalf("new signer: %v", err)
	}
	cfg := &gossh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveTestConn(conn, cfg)
		}
	}()

	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port, func() { _ = ln.Close() }
}

func serveTestConn(c net.Conn, cfg *gossh.ServerConfig) {
	_, chans, reqs, err := gossh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	go gossh.DiscardRequests(reqs)
	for newCh := range chans {
		if newCh.ChannelType() != "session" {
			_ = newCh.Reject(gossh.UnknownChannelType, "only session supported")
			continue
		}
		ch, chReqs, err := newCh.Accept()
		if err != nil {
			return
		}
		go serveTestSession(ch, chReqs)
	}
}

func serveTestSession(ch gossh.Channel, chReqs <-chan *gossh.Request) {
	var cmd *exec.Cmd
	for req := range chReqs {
		switch req.Type {
		case "exec":
			command := parseExecPayload(req.Payload)
			_ = req.Reply(true, nil)
			cmd = exec.Command("sh", "-c", command)
			stdout, _ := cmd.StdoutPipe()
			stderr, _ := cmd.StderrPipe()
			if err := cmd.Start(); err != nil {
				_ = ch.Close()
				return
			}
			go func() {
				_, _ = copyToChannel(ch, stdout)
			}()
			go func() {
				_, _ = copyToChannel(ch, stderr)
			}()
			go func(c *exec.Cmd) {
				err := c.Wait()
				status := uint32(0)
				if err != nil {
					status = 1
				}
				payload := make([]byte, 4)
				binary.BigEndian.PutUint32(payload, status)
				_, _ = ch.SendRequest("exit-status", false, payload)
				_ = ch.Close()
			}(cmd)
		case "signal":
			// 客户端超时后投递的终止信号：结束正在执行的命令
			_ = req.Reply(true, nil)
			if cmd != nil && cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		default:
			_ = req.Reply(false, nil)
		}
	}
}

func parseExecPayload(payload []byte) string {
	if len(payload) < 4 {
		return ""
	}
	n := binary.BigEndian.Uint32(payload[:4])
	if int(n)+4 > len(payload) {
		return ""
	}
	return string(payload[4 : 4+n])
}

// copyToChannel 把命令输出转发到 SSH channel（stdout/stderr 均为扩展数据）。
func copyToChannel(ch gossh.Channel, r interface{ Read([]byte) (int, error) }) (int, error) {
	buf := make([]byte, 4096)
	total := 0
	for {
		n, err := r.Read(buf)
		if n > 0 {
			_, _ = ch.Write(buf[:n])
			total += n
		}
		if err != nil {
			return total, nil
		}
	}
}

func TestExecuteWithTimeoutTimesOut(t *testing.T) {
	host, port, stop := startTestSSHServer(t)
	defer stop()

	cfg := &Config{
		Host:     host,
		Port:     port,
		Username: "tester",
		Timeout:  5 * time.Second,
	}

	start := time.Now()
	res := ExecuteWithTimeout(cfg, "sleep 3600", 1*time.Second)
	elapsed := time.Since(start)

	if res.Success {
		t.Fatalf("expected timeout to fail the execution, got success")
	}
	if res.ReturnCode != -1 {
		t.Fatalf("returncode=%d want -1", res.ReturnCode)
	}
	if !strings.Contains(res.Error, "执行超时") {
		t.Fatalf("error=%q want contains 执行超时", res.Error)
	}
	if elapsed > 8*time.Second {
		t.Fatalf("elapsed=%v, 超时后未及时返回", elapsed)
	}
}

func TestExecuteWithTimeoutCompletesNormally(t *testing.T) {
	host, port, stop := startTestSSHServer(t)
	defer stop()

	cfg := &Config{
		Host:     host,
		Port:     port,
		Username: "tester",
		Timeout:  5 * time.Second,
	}

	res := ExecuteWithTimeout(cfg, "echo hello-sshx", 30*time.Second)
	if !res.Success {
		t.Fatalf("expected success, got error=%q", res.Error)
	}
	if res.ReturnCode != 0 {
		t.Fatalf("returncode=%d want 0", res.ReturnCode)
	}
	if !strings.Contains(res.Output, "hello-sshx") {
		t.Fatalf("output=%q want contains hello-sshx", res.Output)
	}
}

func TestExecuteWithTimeoutZeroKeepsRunning(t *testing.T) {
	host, port, stop := startTestSSHServer(t)
	defer stop()

	cfg := &Config{
		Host:     host,
		Port:     port,
		Username: "tester",
		Timeout:  5 * time.Second,
	}

	// timeout = 0 表示不限制执行时长：快速命令应正常完成，且不出现超时错误
	res := ExecuteWithTimeout(cfg, "echo quick", 0)
	if !res.Success {
		t.Fatalf("expected success, got error=%q", res.Error)
	}
	if strings.Contains(res.Error, "执行超时") {
		t.Fatalf("error=%q should not be a timeout error", res.Error)
	}
}

func TestExecuteUsesConfigExecTimeout(t *testing.T) {
	host, port, stop := startTestSSHServer(t)
	defer stop()

	cfg := &Config{
		Host:        host,
		Port:        port,
		Username:    "tester",
		Timeout:     5 * time.Second,
		ExecTimeout: 1 * time.Second,
	}

	res := Execute(cfg, "sleep 3600")
	if res.Success {
		t.Fatalf("expected timeout to fail the execution, got success")
	}
	if !strings.Contains(res.Error, "执行超时") {
		t.Fatalf("error=%q want contains 执行超时", res.Error)
	}
}

// TestExecuteWithContextCancels 校验「取消」能真正终止远端正在执行的命令：
// ctx 取消后向远端投递信号杀掉进程，并在短时间内返回 cancelled 结果。
func TestExecuteWithContextCancels(t *testing.T) {
	host, port, stop := startTestSSHServer(t)
	defer stop()

	cfg := &Config{
		Host:     host,
		Port:     port,
		Username: "tester",
		Timeout:  5 * time.Second,
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(500 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	res := ExecuteWithContext(ctx, cfg, "sleep 3600", 60*time.Second)
	elapsed := time.Since(start)

	if res.Success {
		t.Fatalf("expected cancelled execution to fail, got success")
	}
	if !strings.Contains(res.Error, "已取消") {
		t.Fatalf("error=%q want contains 已取消", res.Error)
	}
	if elapsed > 8*time.Second {
		t.Fatalf("elapsed=%v, 取消后未及时返回", elapsed)
	}
}

// TestExecuteWithContextAlreadyCancelled 即使未设置执行超时，已取消的 ctx 也必须立即生效。
func TestExecuteWithContextAlreadyCancelled(t *testing.T) {
	host, port, stop := startTestSSHServer(t)
	defer stop()

	cfg := &Config{
		Host:     host,
		Port:     port,
		Username: "tester",
		Timeout:  5 * time.Second,
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	res := ExecuteWithContext(ctx, cfg, "sleep 3600", 0)
	if !strings.Contains(res.Error, "已取消") {
		t.Fatalf("error=%q want contains 已取消", res.Error)
	}
	if elapsed := time.Since(start); elapsed > 8*time.Second {
		t.Fatalf("elapsed=%v, 已取消的上下文应快速返回", elapsed)
	}
}
