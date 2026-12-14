package execfg

import (
	"strings"
	"testing"
	"time"
)

// 测试结束后恢复全局配置，避免影响其他用例。
func reset(t *testing.T) {
	t.Helper()
	mu.Lock()
	cur = withDefaults(Config{})
	mu.Unlock()
}

func TestZeroConfigKeepsLegacyDefaults(t *testing.T) {
	defer reset(t)
	Init(Config{}, 0)

	cases := []struct {
		name string
		got  time.Duration
		want time.Duration
	}{
		{"ScriptDebug", ScriptDebug(), 300 * time.Second},
		{"Task", Task(), 600 * time.Second},
		{"Workflow", Workflow(), 1800 * time.Second},
		{"WorkflowNode", WorkflowNode(), 300 * time.Second},
		{"DisplayScript", DisplayScript(), 10 * time.Second},
		{"SSHExec", SSHExec(), 300 * time.Second},
		{"AgentExec", AgentExec(), 300 * time.Second},
		{"HostInspect", HostInspect(), 120 * time.Second},
		{"Inspection", Inspection(), 300 * time.Second},
		{"AssetDiscovery", AssetDiscovery(), 300 * time.Second},
		{"Probe", Probe(), 5 * time.Second},
		{"MetricScript", MetricScript(), 60 * time.Second},
		{"FieldAlert", FieldAlert(), 25 * time.Second},
		{"AsyncJob", AsyncJob(), 1800 * time.Second},
		{"Validity", Validity(), 600 * time.Second},
		{"AgentBuild", AgentBuild(), 300 * time.Second},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

// 旧键 SCHEDULER.task_timeout_min 仍然生效，但 EXEC_TIMEOUT.task_sec 优先级更高。
func TestLegacyTaskTimeoutMinFallback(t *testing.T) {
	defer reset(t)

	Init(Config{}, 15)
	if got := Task(); got != 15*time.Minute {
		t.Fatalf("task_timeout_min=15 时 Task() = %v, want 15m", got)
	}

	Init(Config{TaskSec: 90}, 15)
	if got := Task(); got != 90*time.Second {
		t.Fatalf("task_sec 应覆盖旧键：Task() = %v, want 90s", got)
	}

	// 两个键都没配：回到默认值
	Init(Config{}, 0)
	if got := Task(); got != 600*time.Second {
		t.Fatalf("零配置时 Task() = %v, want 600s", got)
	}
}

// 只改一个键时，其余键必须仍然是默认值，避免「改一处、漏一处变成 0 秒」。
func TestPartialConfigFillsDefaults(t *testing.T) {
	defer reset(t)
	Init(Config{ProbeSec: 30}, 0)

	if got := Probe(); got != 30*time.Second {
		t.Errorf("Probe() = %v, want 30s", got)
	}
	if got := Task(); got != 600*time.Second {
		t.Errorf("未配置的 Task() = %v, want 600s", got)
	}
	if got := Get().WorkflowNodeSec; got != defaults.WorkflowNodeSec {
		t.Errorf("WorkflowNodeSec = %d, want %d", got, defaults.WorkflowNodeSec)
	}
}

// 负数按「未配置」处理：否则 context.WithTimeout(ctx, 负值) 会得到一个已过期的 context，
// 任务刚下发就被取消。
func TestNegativeValuesFallBackToDefaults(t *testing.T) {
	defer reset(t)
	Init(Config{TaskSec: -1, ScriptDebugSec: -100}, 0)

	if got := Task(); got != 600*time.Second {
		t.Errorf("Task() = %v, want 600s", got)
	}
	if got := ScriptDebug(); got != 300*time.Second {
		t.Errorf("ScriptDebug() = %v, want 300s", got)
	}
}

func TestSecGetters(t *testing.T) {
	defer reset(t)
	Init(Config{ScriptDebugSec: 45, AgentExecSec: 90, TaskSec: 120}, 0)

	if got := ScriptDebug(); got != 45*time.Second {
		t.Errorf("ScriptDebug() = %v, want 45s", got)
	}
	if got := AgentExecSec(); got != 90 {
		t.Errorf("AgentExecSec() = %d, want 90", got)
	}
	if got := Task(); got != 120*time.Second {
		t.Errorf("Task() = %v, want 120s", got)
	}
}

func TestSummaryCoversAllKeys(t *testing.T) {
	defer reset(t)
	Init(Config{ProbeSec: 7}, 0)

	s := Summary()
	for _, want := range []string{"脚本调试=300s", "任务=600s", "探测=7s", "Agent编译=300s"} {
		if !strings.Contains(s, want) {
			t.Errorf("Summary() 缺少 %q：%s", want, s)
		}
	}
}
