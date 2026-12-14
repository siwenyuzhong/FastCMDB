package executor

import (
	"context"
	"testing"
	"time"

	"cmdb-agent/internal/config"
)

func newTestExecutor() *Executor {
	cfg := &config.AgentConfig{
		Executor: config.ExecutorConfig{Timeout: 60, MaxConcurrent: 4},
		Security: config.SecurityConfig{
			AllowedTypes: []string{"shell", "sh", "bash", "python", "py"},
			EnableFilter: true,
		},
	}
	return New(cfg)
}

// waitTaskRegistered 等待任务进入执行器注册表，避免与 Execute 的内部时序竞争。
func waitTaskRegistered(t *testing.T, e *Executor, taskID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if e.GetTask(taskID) != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("任务 %s 未登记到执行器", taskID)
}

// TestExecutorCancelStopsRunningScript 校验取消接口能真正终止正在执行的脚本。
func TestExecutorCancelStopsRunningScript(t *testing.T) {
	e := newTestExecutor()

	req := &ExecRequest{TaskID: "cancel-1", ScriptType: "shell", Content: "sleep 120", Timeout: 120}
	done := make(chan *ExecResponse, 1)
	failed := make(chan error, 1)
	go func() {
		resp, err := e.Execute(context.Background(), req)
		if err != nil {
			failed <- err
			return
		}
		done <- resp
	}()

	waitTaskRegistered(t, e, req.TaskID)
	if !e.Cancel(req.TaskID) {
		t.Fatalf("Cancel 应命中正在运行的任务")
	}

	select {
	case err := <-failed:
		t.Fatalf("Execute 返回错误: %v", err)
	case resp := <-done:
		if resp.Status != "cancelled" {
			t.Fatalf("status=%q want cancelled", resp.Status)
		}
		if resp.ExitCode == 0 {
			t.Fatalf("被取消的执行返回码不应为 0")
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("取消后执行未及时返回")
	}

	// 任务结束后应自动从注册表注销
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if e.GetTask(req.TaskID) == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e.Cancel(req.TaskID) {
		t.Fatalf("已结束的任务不应再次命中 Cancel")
	}
}

func TestExecutorCancelUnknownTask(t *testing.T) {
	e := newTestExecutor()
	if e.Cancel("not-exists") {
		t.Fatalf("未注册的任务 Cancel 应返回 false")
	}
}
