package sshx

import (
	"bytes"
	"os/exec"
	"syscall"
	"time"

	"cmdb-server/internal/execfg"
)

type Process struct {
	Command string
	Cmd     *exec.Cmd
	Timeout time.Duration
}

func NewProcess(command string) *Process {
	return &Process{Command: command, Timeout: execfg.SSHExec()}
}

func (p *Process) Run() *Result {
	if p.Timeout == 0 {
		p.Timeout = execfg.SSHExec()
	}
	p.Cmd = exec.Command("sh", "-c", p.Command)
	var stdout, stderr bytes.Buffer
	p.Cmd.Stdout = &stdout
	p.Cmd.Stderr = &stderr

	done := make(chan error, 1)
	go func() {
		done <- p.Cmd.Run()
	}()

	select {
	case err := <-done:
		exitCode := 0
		if err != nil {
			if ex, ok := err.(*exec.ExitError); ok {
				if status, ok := ex.Sys().(syscall.WaitStatus); ok {
					exitCode = status.ExitStatus()
				}
			} else {
				return &Result{Error: err.Error(), Success: false, ReturnCode: -1}
			}
		}
		return &Result{
			Output:     stdout.String(),
			Error:      stderr.String(),
			ReturnCode: exitCode,
			Success:    exitCode == 0,
		}
	case <-time.After(p.Timeout):
		if p.Cmd != nil && p.Cmd.Process != nil {
			p.Cmd.Process.Kill()
		}
		return &Result{Error: "命令执行超时", Success: false, ReturnCode: -1}
	}
}

func (p *Process) Kill() {
	if p.Cmd != nil && p.Cmd.Process != nil {
		p.Cmd.Process.Kill()
	}
}
