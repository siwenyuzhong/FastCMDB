package scheduler

import (
	"context"
	"database/sql"
	"time"
)

type SchedulerConfig struct {
	DB                 *sql.DB
	InstanceID         string
	ShardID            int // current instance shard (0~127)
	MaxConcurrentTasks int // max concurrent task goroutines (20/50/100)
	// DBMaxOpenConns 仅用于启动时校验「并发数是否超过连接池」，不影响调度行为；
	// 为 0 表示调用方未提供，跳过校验。
	DBMaxOpenConns int
	PollInterval   time.Duration
	TaskTimeout    time.Duration
	// TaskTimeoutFor 按任务类型给出执行超时：编排类流程的耗时上限与脚本任务不同，
	// 只给一个全局值会提前掐断长流程。为 nil 时所有任务统一使用 TaskTimeout。
	TaskTimeoutFor func(taskType string) time.Duration
	LockTTL        time.Duration // PG advisory lock TTL before heartbeat (default 60s)
	MaxRetries     int           // max retry attempts for failed tasks
	RetryDelay     time.Duration // delay before retrying a failed task (default 30s)
	RedisAddr      string        // Redis address (optional, empty = PG-only mode)
	RedisPassword  string
	RedisDB        int
	ComputeNextRun func(expr string, from time.Time) (time.Time, error)
	ExecuteTask    func(ctx context.Context, taskID, userID, taskType, workflowID, scriptID string, input map[string]any) ExecutionResult
	// RedactOutput 在写入 task_executions 前对输出/错误做脱敏（例如密码明文打码）。
	// scheduler 不能反向 import handlers，由 main.go 注入 handlers.RedactPasswordPlaintexts。
	RedactOutput func(string) string
}

type SchedulerInfo struct {
	InstanceID         string `json:"instance_id"`
	ShardID            int    `json:"shard_id"`
	RunningTasks       int    `json:"running_tasks"`
	MaxConcurrentTasks int    `json:"max_concurrent_tasks"`
	PollIntervalMs     int    `json:"poll_interval_ms"`
	LockTTLMs          int    `json:"lock_ttl_ms"`
	Uptime             string `json:"uptime"`
	RedisMode          bool   `json:"redis_mode"`
	// CPUCount 是并发默认值（NumCPU*5）的来源，诊断时用来确认机器实际拿到了几核。
	CPUCount int `json:"cpu_count"`
}

type ExecutionResult struct {
	Output      any
	Error       string
	DurationMs  int
	NodeResults map[string]any
}
