//go:build windows

package uninstall

import (
	"os/exec"
	"syscall"
)

// inlineRemoveSupported 在 Windows 上返回 false：正在运行的 exe 文件被占用，
// 无法由自身进程直接删除，需要分离子进程等待本进程退出后再删。
func inlineRemoveSupported() bool {
	return false
}

// spawnDetachCleanup 启动一个分离的 cmd 子进程，稍作等待后递归删除安装目录。
func spawnDetachCleanup(dir string) error {
	// DETACHED_PROCESS(0x8) | CREATE_NEW_PROCESS_GROUP(0x200)
	const detachedProcess = 0x00000008
	const createNewProcessGroup = 0x00000200
	cmd := exec.Command("cmd", "/c", "ping 127.0.0.1 -n 3 >nul 2>&1 & rmdir /s /q \""+dir+"\"")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: detachedProcess | createNewProcessGroup,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
