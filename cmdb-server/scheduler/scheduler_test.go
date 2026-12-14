package scheduler

import (
	"testing"
	"time"
)

func TestNew_Defaults(t *testing.T) {
	cfg := &SchedulerConfig{
		DB:             nil,
		PollInterval:   0,
		ComputeNextRun: ComputeNextCronRun,
		ExecuteTask:    nil,
	}
	s := NewScheduler(cfg)
	if s.cfg.MaxConcurrentTasks != 20 && s.cfg.MaxConcurrentTasks != 40 {
		t.Errorf("expected default MaxConcurrentTasks > 0, got %d", s.cfg.MaxConcurrentTasks)
	}
	if s.cfg.PollInterval != 5*time.Second {
		t.Errorf("expected default PollInterval 5s, got %v", s.cfg.PollInterval)
	}
	if s.cfg.LockTTL != 60*time.Second {
		t.Errorf("expected default LockTTL 60s, got %v", s.cfg.LockTTL)
	}
	if s.cfg.MaxRetries != 3 {
		t.Errorf("expected default MaxRetries 3, got %d", s.cfg.MaxRetries)
	}
}

func TestNew_CustomConfig(t *testing.T) {
	cfg := &SchedulerConfig{
		DB:                 nil,
		MaxConcurrentTasks: 20,
		PollInterval:       10 * time.Second,
		ComputeNextRun:     ComputeNextCronRun,
		ExecuteTask:        nil,
	}
	s := NewScheduler(cfg)
	if s.cfg.MaxConcurrentTasks != 20 {
		t.Errorf("expected MaxConcurrentTasks 20, got %d", s.cfg.MaxConcurrentTasks)
	}
	if s.cfg.PollInterval != 10*time.Second {
		t.Errorf("expected PollInterval 10s, got %v", s.cfg.PollInterval)
	}
}

func TestNew_SemaphoreSize(t *testing.T) {
	cfg := &SchedulerConfig{
		DB:                 nil,
		MaxConcurrentTasks: 7,
		PollInterval:       30 * time.Second,
		ComputeNextRun:     ComputeNextCronRun,
		ExecuteTask:        nil,
	}
	s := NewScheduler(cfg)
	if cap(s.sem) != 7 {
		t.Errorf("expected semaphore buffer 7, got %d", cap(s.sem))
	}
}

func TestHashStringToInt64_Deterministic(t *testing.T) {
	id1 := hashStringToInt64("task-123")
	id2 := hashStringToInt64("task-123")
	if id1 != id2 {
		t.Errorf("expected same lock ID for same task, got %d and %d", id1, id2)
	}
}

func TestHashStringToInt64_DifferentTasks(t *testing.T) {
	id1 := hashStringToInt64("task-111")
	id2 := hashStringToInt64("task-222")
	if id1 == id2 {
		t.Errorf("expected different lock IDs for different tasks, got same %d", id1)
	}
}

func TestHashStringToInt64_NotEmpty(t *testing.T) {
	id := hashStringToInt64("")
	if id == 0 {
		t.Error("expected non-zero lock ID even for empty string")
	}
}

func TestInfo_InitialState(t *testing.T) {
	cfg := &SchedulerConfig{
		DB:                 nil,
		MaxConcurrentTasks: 3,
		PollInterval:       30 * time.Second,
		LockTTL:            60 * time.Second,
		ComputeNextRun:     ComputeNextCronRun,
		ExecuteTask:        nil,
	}
	s := NewScheduler(cfg)
	info := s.Info()
	if info.RunningTasks != 0 {
		t.Errorf("expected 0 running tasks initially, got %d", info.RunningTasks)
	}
	if info.MaxConcurrentTasks != 3 {
		t.Errorf("expected MaxConcurrentTasks 3, got %d", info.MaxConcurrentTasks)
	}
	if info.PollIntervalMs != 30000 {
		t.Errorf("expected PollIntervalMs 30000, got %d", info.PollIntervalMs)
	}
	if info.InstanceID == "" {
		t.Error("expected non-empty InstanceID")
	}
	if info.Uptime == "" {
		t.Error("expected non-empty Uptime")
	}
}

func TestExecutionResult(t *testing.T) {
	r := ExecutionResult{
		Output:     map[string]any{"result": "ok"},
		Error:      "",
		DurationMs: 1500,
	}
	if r.DurationMs != 1500 {
		t.Errorf("expected DurationMs 1500, got %d", r.DurationMs)
	}
	if r.Error != "" {
		t.Errorf("expected no error, got %q", r.Error)
	}
	out, ok := r.Output.(map[string]any)
	if !ok {
		t.Fatal("expected Output to be map[string]any")
	}
	if out["result"] != "ok" {
		t.Errorf("expected result=ok, got %v", out["result"])
	}
}
