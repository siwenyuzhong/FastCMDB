// Package execproc 提供本地脚本执行的辅助能力：
// 进程组管理（取消/超时时终止脚本及其子进程）、并发安全的输出缓冲。
package execproc

import (
	"bytes"
	"os/exec"
	"sync"
	"time"
)

// Setup 让命令在独立进程组中运行；当 cmd 的 context 结束（用户取消或执行超时）时，
// 终止整棵进程树，并用 waitDelay 兜底，避免脚本派生的子进程持有输出管道导致 Wait 永久阻塞。
//
// cmd 必须由 exec.CommandContext(ctx, ...) 创建，且本函数需在 Start/Run 之前调用
// （os/exec 规定：设置了 Cancel 却未绑定 Context 时 Start 会直接报错）。
func Setup(cmd *exec.Cmd, waitDelay time.Duration) {
	if cmd == nil {
		return
	}
	setupPlatform(cmd)
	if waitDelay > 0 {
		cmd.WaitDelay = waitDelay
	}
}

// SyncBuffer 是并发安全的输出缓冲。
// Cmd.WaitDelay 到期后 os/exec 的输出拷贝协程可能仍在写入，
// 直接使用 bytes.Buffer 会与读取方（写库、返回结果）产生 data race。
type SyncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write 实现 io.Writer，可直接作为 cmd.Stdout / cmd.Stderr。
func (b *SyncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String 返回当前已缓冲的内容。
func (b *SyncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
