package sshx

import (
	"io"
	"time"

	gossh "golang.org/x/crypto/ssh"
)

// Shell 表示一个交互式 SSH 会话（带 PTY），用于 WebSSH 终端。
type Shell struct {
	client  *gossh.Client
	session *gossh.Session
	Stdin   io.WriteCloser
	Stdout  io.Reader
	cols    int
	rows    int
}

// DialShell 建立到主机的连接，申请一个 PTY 并启动交互式 shell。
func DialShell(cfg *Config, term string, cols, rows int) (*Shell, error) {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	if term == "" {
		term = "xterm-256color"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}

	client, err := Dial(cfg)
	if err != nil {
		return nil, err
	}

	session, err := client.NewSession()
	if err != nil {
		client.Close()
		return nil, err
	}

	modes := gossh.TerminalModes{
		gossh.ECHO:          1,
		gossh.TTY_OP_ISPEED: 115200,
		gossh.TTY_OP_OSPEED: 115200,
	}

	if err := session.RequestPty(term, rows, cols, modes); err != nil {
		session.Close()
		client.Close()
		return nil, err
	}

	stdin, err := session.StdinPipe()
	if err != nil {
		session.Close()
		client.Close()
		return nil, err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		session.Close()
		client.Close()
		return nil, err
	}

	if err := session.Shell(); err != nil {
		session.Close()
		client.Close()
		return nil, err
	}

	return &Shell{
		client:  client,
		session: session,
		Stdin:   stdin,
		Stdout:  stdout,
		cols:    cols,
		rows:    rows,
	}, nil
}

// Resize 调整远端 PTY 的窗口大小。
func (s *Shell) Resize(cols, rows int) error {
	if s == nil || s.session == nil {
		return nil
	}
	if cols <= 0 {
		cols = s.cols
	}
	if rows <= 0 {
		rows = s.rows
	}
	s.cols, s.rows = cols, rows
	return s.session.WindowChange(rows, cols)
}

// Wait 等待远端 shell 退出。
func (s *Shell) Wait() error {
	if s == nil || s.session == nil {
		return nil
	}
	return s.session.Wait()
}

// Close 关闭会话及底层连接。
func (s *Shell) Close() {
	if s == nil {
		return
	}
	if s.Stdin != nil {
		_ = s.Stdin.Close()
	}
	if s.session != nil {
		_ = s.session.Close()
	}
	if s.client != nil {
		_ = s.client.Close()
	}
}
