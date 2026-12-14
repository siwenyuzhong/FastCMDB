//go:build !windows

package collector

import (
	"os/exec"
	"syscall"
)

// prepareProcGroup 让脚本运行在独立进程组，超时/取消时杀掉整组进程，
// 避免子进程存活并持有 stdout 管道导致 Output() 阻塞到其自然退出。
func prepareProcGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
