//go:build windows

package execproc

import "os/exec"

// setupPlatform Windows 下没有 POSIX 进程组，
// 保持 os/exec 默认的 context 结束即终止进程的行为。
func setupPlatform(cmd *exec.Cmd) {}
