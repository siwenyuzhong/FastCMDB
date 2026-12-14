// Package debugrun 维护「正在运行的调试任务」注册表，
// 使前端点击「取消」时能够真正终止服务端的执行（本地进程 / SSH 会话 / Agent 下发）。
package debugrun

import (
	"context"
	"sync"
)

// 任务类型（同一任务 ID 在不同类型间互不干扰）。
const (
	KindLocal  = "local"
	KindRemote = "remote"
	KindAgent  = "agent"
)

// Registry 记录正在运行的调试任务及其取消函数。
type Registry struct {
	mu    sync.Mutex
	tasks map[string]context.CancelFunc
}

// NewRegistry 创建注册表。
func NewRegistry() *Registry {
	return &Registry{tasks: make(map[string]context.CancelFunc)}
}

func registryKey(kind, taskID string) string {
	return kind + ":" + taskID
}

// Register 登记运行中的任务；任务结束后应调用 Unregister。
func (r *Registry) Register(kind, taskID string, cancel context.CancelFunc) {
	if r == nil || cancel == nil {
		return
	}
	r.mu.Lock()
	if r.tasks == nil {
		r.tasks = make(map[string]context.CancelFunc)
	}
	r.tasks[registryKey(kind, taskID)] = cancel
	r.mu.Unlock()
}

// Unregister 注销任务（任务正常结束或已结束时调用）。
func (r *Registry) Unregister(kind, taskID string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.tasks, registryKey(kind, taskID))
	r.mu.Unlock()
}

// Cancel 取消指定任务，返回是否命中了正在运行的任务。
func (r *Registry) Cancel(kind, taskID string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	cancel, ok := r.tasks[registryKey(kind, taskID)]
	r.mu.Unlock()
	if !ok || cancel == nil {
		return false
	}
	cancel()
	return true
}
