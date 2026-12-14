//go:build windows

package collector

import "os/exec"

// prepareProcGroup Windows 平台无进程组语义，超时杀进程由 exec.CommandContext
// 默认行为 + WaitDelay 兜底处理。
func prepareProcGroup(cmd *exec.Cmd) {}
