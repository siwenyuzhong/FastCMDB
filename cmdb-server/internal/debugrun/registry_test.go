package debugrun

import (
	"context"
	"testing"
)

func TestRegistryCancelHitsRunningTask(t *testing.T) {
	r := NewRegistry()

	ctx, cancel := context.WithCancel(context.Background())
	r.Register(KindLocal, "task-1", cancel)

	if !r.Cancel(KindLocal, "task-1") {
		t.Fatalf("Cancel should hit the registered task")
	}
	if ctx.Err() == nil {
		t.Fatalf("context should be cancelled")
	}

	// 取消后任务仍在注册表中，需由执行协程自行注销
	r.Unregister(KindLocal, "task-1")
	if r.Cancel(KindLocal, "task-1") {
		t.Fatalf("Cancel should not hit an unregistered task")
	}
}

func TestRegistryKindsAreIsolated(t *testing.T) {
	r := NewRegistry()

	_, cancelRemote := context.WithCancel(context.Background())
	r.Register(KindRemote, "same-id", cancelRemote)

	if r.Cancel(KindAgent, "same-id") {
		t.Fatalf("不同任务类型之间不应互相取消")
	}
	if !r.Cancel(KindRemote, "same-id") {
		t.Fatalf("同类型同 ID 应命中")
	}
}

func TestRegistryCancelUnknownTask(t *testing.T) {
	r := NewRegistry()
	if r.Cancel(KindLocal, "missing") {
		t.Fatalf("Cancel of an unknown task should return false")
	}
}
