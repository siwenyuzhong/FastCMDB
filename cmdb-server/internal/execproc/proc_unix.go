//go:build !windows

package execproc

import (
	"os/exec"
	"syscall"
)

// setupPlatform 让命令成为新进程组的组长，并在 context 结束时向整个进程组投递 SIGKILL。
// 这样脚本自身派生的子进程（sleep、curl 等）也会一并结束，
// 否则只杀掉解释器会留下子进程继续运行并占住输出管道。
func setupPlatform(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true

	cmd.Cancel = func() error {
		if cmd.Process != nil {
			// 进程组可能已整体退出（ESRCH），忽略即可：
			// Cancel 返回错误会覆盖命令自身的退出状态。
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
}
