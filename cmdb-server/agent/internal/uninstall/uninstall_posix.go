//go:build !windows

package uninstall

import (
	"fmt"
	"os/exec"
	"syscall"
)

// inlineRemoveSupported 表示当前平台可直接删除运行中进程所在的安装目录。
// Unix（linux/darwin 等）下，正在执行的二进制与已打开文件可被 unlink，
// 进程退出后目录即彻底消失，因此无需分离子进程。
func inlineRemoveSupported() bool {
	return true
}

// spawnDetachCleanup 在 Unix 上不会被调用（inlineRemoveSupported 为 true），
// 此处仅提供跨平台编译所需的实现。
func spawnDetachCleanup(dir string) error {
	cmd := exec.Command("sh", "-c", fmt.Sprintf("sleep 2; rm -rf %q", dir))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
