//go:build !windows

package execproc

import (
	"os/exec"
	"syscall"
)

// setupPlatform 让脚本运行在独立进程组，取消/超时杀掉整组进程：
// 只杀解释器会留下子进程继续运行并持有 stdout 管道，导致 Wait 阻塞到其自然退出。
func setupPlatform(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true

	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// 进程组可能已整体退出（ESRCH）：忽略即可，Cancel 返回错误会覆盖命令自身的退出状态
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return nil
	}
}
