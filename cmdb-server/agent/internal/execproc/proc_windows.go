//go:build windows

package execproc

import "os/exec"

// setupPlatform Windows 平台无 POSIX 进程组语义，
// 取消/超时时的进程终止由 exec.CommandContext 默认行为 + WaitDelay 兜底。
func setupPlatform(cmd *exec.Cmd) {}
