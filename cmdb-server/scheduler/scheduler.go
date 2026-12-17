package scheduler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// shanghaiLoc is the fixed-offset Asia/Shanghai timezone (UTC+8, no DST since 1991).
var shanghaiLoc = time.FixedZone("CST", 8*3600)

func NowShanghai() time.Time {
	return time.Now().In(shanghaiLoc)
}

func nowShanghai() time.Time {
	return NowShanghai()
}

type Scheduler struct {
	cfg     *SchedulerConfig
	running atomic.Bool
	sem     chan struct{}
	stopCh  chan struct{}
	trigger chan struct{}
	wg      sync.WaitGroup

	// drainArmed 保证「槽位释放后补发一次轮询」只挂一个等待者。
	drainArmed atomic.Bool
	// released 是槽位释放通知：releaseSlot 每放一个就投递一次（满了丢弃），
	// 让 armDrainTrigger 不必轮询 len(sem)，也不必去抢信号量本身。
	released chan struct{}
	// pollMu 串行化 PG 轮扫，避免并发 poll 超发任务。
	pollMu sync.Mutex

	tasksMu sync.Mutex
	tasks   map[string]context.CancelFunc

	startedAt time.Time

	rdb       *redis.Client
	redisMode bool
}

func NewScheduler(cfg *SchedulerConfig) *Scheduler {
	if cfg.MaxConcurrentTasks <= 0 {
		cfg.MaxConcurrentTasks = runtime.NumCPU() * 5
	}
	if cfg.LockTTL <= 0 {
		cfg.LockTTL = 60 * time.Second
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = 3
	}
	if cfg.RetryDelay <= 0 {
		cfg.RetryDelay = 30 * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 5 * time.Second
	}
	// TaskTimeout 缺省或非法时回退为 5 分钟：
	// context.WithTimeout(ctx, 0) 会得到一个已过期的 context，导致任务刚下发就被取消。
	if cfg.TaskTimeout <= 0 {
		cfg.TaskTimeout = 5 * time.Minute
	}

	s := &Scheduler{
		cfg:      cfg,
		sem:      make(chan struct{}, cfg.MaxConcurrentTasks),
		released: make(chan struct{}, 1),
		stopCh:   make(chan struct{}),
		trigger:  make(chan struct{}, 1),
		tasks:    make(map[string]context.CancelFunc),
	}
	if s.cfg.InstanceID == "" {
		s.cfg.InstanceID = fmt.Sprintf("sched-%d", time.Now().UnixNano())
	}

	// 并发数超过连接池时，多出来的任务只会卡在拿连接上（心跳事务、执行期查询都要连接），
	// 看起来在跑、实际吞吐被连接池压着，值得在启动日志里点名。
	if maxOpen := cfg.DBMaxOpenConns; maxOpen > 0 && cfg.MaxConcurrentTasks > maxOpen {
		log.Printf("[scheduler] 警告：max_concurrent_tasks=%d 大于 PG 连接池 max_open_conns=%d，"+
			"超出的任务会排队等连接；建议两者对齐（并发 ≤ 连接池）",
			cfg.MaxConcurrentTasks, maxOpen)
	}

	if cfg.RedisAddr != "" {
		rdb, err := InitGlobalRedis(cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
		if err == nil {
			s.rdb = rdb
			s.redisMode = true
			log.Printf("[scheduler] Redis mode enabled: %s", cfg.RedisAddr)
		} else {
			log.Printf("[scheduler] Redis init failed, fallback to PG-only mode: %v", err)
		}
	}
	return s
}

func (s *Scheduler) Start(ctx context.Context) {
	if !s.running.CompareAndSwap(false, true) {
		return
	}
	s.startedAt = nowShanghai()
	log.Printf("[scheduler] started instance=%s shard=%d workers=%d lock_ttl=%s redis=%v",
		s.cfg.InstanceID, s.cfg.ShardID, s.cfg.MaxConcurrentTasks, s.cfg.LockTTL, s.redisMode)

	s.reclaimStaleLocks(ctx)

	if s.redisMode {
		// Sync all enabled tasks from PG to Redis at startup
		SyncAllTasksFromPG(ctx, s.cfg.DB, s.cfg.ShardID)
		// 各常驻协程一律自己派生 ctx：传入的 ctx 只表示「进程要退出了」。
		// 直接复用它时，调用方传 context.Background() 就再也取消不了；
		// 反过来若工作协程监听 ctx.Done()，一次请求级的取消就能把搬运协程永久杀掉，
		// 之后该分片的到期任务再也不会被搬运（静默停摆，只能重启恢复）。
		s.wg.Add(4)
		// 基座 ctx 撤销 = 调度器整体停止（与 PG 模式行为一致），
		// 否则下面几个常驻协程会一直挂着直到进程退出。
		go func() {
			defer s.wg.Done()
			select {
			case <-ctx.Done():
				s.Stop()
			case <-s.stopCh:
			}
		}()
		// Start due poller: moves tasks from ZSet to List
		go func() {
			defer s.wg.Done()
			s.redisDuePoller()
		}()
		// Start Redis workers: BLPOP from List and execute
		for i := 0; i < s.cfg.MaxConcurrentTasks; i++ {
			go func(id int) {
				defer s.wg.Done()
				s.redisWorker(ctx, id)
			}(i)
		}
		// Keep PG poll as a slow recovery fallback (every 60s)
		go func() {
			defer s.wg.Done()
			s.pgRecoveryLoop(ctx)
		}()
		// 等所有常驻协程退出：BLPOP 最长 3 秒一轮，不会卡住进程收尾。
		// Stop() 本身不等，避免与「阻塞在持锁任务里的协程」互相卡死。
		s.wg.Wait()
		return
	}

	// PG polling mode
	pollTicker := time.NewTicker(s.cfg.PollInterval)
	defer pollTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.shutdown()
			return
		case <-s.stopCh:
			return
		case <-s.trigger:
			s.poll(ctx)
		case <-pollTicker.C:
			s.poll(ctx)
		}
	}
}

func (s *Scheduler) Stop() {
	if s.running.CompareAndSwap(true, false) {
		close(s.stopCh)
	}
}

func (s *Scheduler) TriggerNow() {
	select {
	case s.trigger <- struct{}{}:
	default:
	}
}

// releaseSlot 释放一个任务槽位，并通知可能在等槽位的 drain 等待者。
//
// 所有释放点都必须走这里：直接 `<-s.sem` 的话，槽位满时挂上的等待者
// 只能靠轮询 len(sem) 才知道有人释放，既慢又常驻 CPU。
func (s *Scheduler) releaseSlot() {
	<-s.sem
	select {
	case s.released <- struct{}{}:
	default: // 已经有一个待处理的释放通知，合并即可
	}
}

// armDrainTrigger 在槽位满时挂一个等待者，等下一次槽位释放补发一次轮询，
// 保证排队中的任务不被轮询周期卡住。
//
// 同一时刻只挂一个（drainArmed 去重）：下一轮 poll 若仍满会重新挂上。
func (s *Scheduler) armDrainTrigger() {
	if !s.drainArmed.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.drainArmed.Store(false)
		select {
		case <-s.released:
			s.TriggerNow()
		case <-s.stopCh:
		}
	}()
}

func (s *Scheduler) shutdown() {
	s.tasksMu.Lock()
	for _, cancel := range s.tasks {
		cancel()
	}
	s.tasksMu.Unlock()
	s.wg.Wait()
}

func (s *Scheduler) Info() SchedulerInfo {
	return SchedulerInfo{
		InstanceID:         s.cfg.InstanceID,
		ShardID:            s.cfg.ShardID,
		RunningTasks:       len(s.sem),
		MaxConcurrentTasks: s.cfg.MaxConcurrentTasks,
		PollIntervalMs:     int(s.cfg.PollInterval.Milliseconds()),
		LockTTLMs:          int(s.cfg.LockTTL.Milliseconds()),
		Uptime:             time.Since(s.startedAt).Truncate(time.Second).String(),
		RedisMode:          s.redisMode,
		CPUCount:           runtime.NumCPU(),
	}
}

// pollLimit 单轮 PG 轮扫最多取多少条，与 fetchDueTasks 的 LIMIT 保持同一个值。
const pollLimit = 50

func (s *Scheduler) poll(ctx context.Context) {
	if !s.running.Load() {
		return
	}

	// 进程内串行：pgRecoveryLoop 与 trigger 会并发进入这里，两个 poll 同时看到
	// 「还剩 1 个槽位」时都会下发一个任务，sem 就会多装，超出并发上限。
	// 锁只护住「取候选 + 占槽位」，任务本身在锁外的 goroutine 里跑。
	s.pollMu.Lock()
	defer s.pollMu.Unlock()

	// 回收死实例遗留的 running 锁，避免进程重启导致任务永久卡在 running。
	s.reclaimStaleLocks(ctx)

	// 只取「当前还能放得下」的条数：原写法固定取 50 条，槽位满时拿到的那批任务
	// 直接从函数返回、既不下发也不重排，只能等下一轮重扫，同一分钟内全部积压。
	free := cap(s.sem) - len(s.sem)
	if free <= 0 {
		// 满了也要挂个排空信号：这批任务在等槽位，不能等下一个轮询周期。
		s.armDrainTrigger()
		return
	}
	limit := free
	if limit > pollLimit {
		limit = pollLimit
	}

	dueTasks, err := s.fetchDueTasks(ctx, limit)
	if err != nil {
		log.Printf("[scheduler] fetch due tasks error: %v", err)
		return
	}
	if len(dueTasks) == 0 {
		return
	}
	log.Printf("[scheduler] poll: found %d due tasks (free slots %d)", len(dueTasks), free)

	started := 0
	for _, task := range dueTasks {
		select {
		case s.sem <- struct{}{}:
		default:
			// 槽位满了：PG 模式下没人会把 TriggerNow 排进来，
			// 每个槽位释放时补发一次，让排队中的任务不必干等到下一个轮询周期。
			log.Printf("[scheduler] worker pool full (%d/%d), %d tasks left for next poll",
				len(s.sem), cap(s.sem), len(dueTasks)-started)
			s.armDrainTrigger()
			return
		}
		started++

		s.wg.Add(1)
		go func(t TaskRow) {
			defer func() {
				s.releaseSlot()
				s.wg.Done()
			}()
			s.processTask(ctx, t)
		}(task)
	}
}

// redisDuePoller periodically moves due tasks from Redis ZSet to the work queue.
// 只认 stopCh：它是调度器的常驻协程，不应被任何请求级 ctx 取消掉。
func (s *Scheduler) redisDuePoller() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			n, err := moveDueToQueue(context.Background(), s.cfg.ShardID, 100)
			if err != nil {
				log.Printf("[scheduler] redisDuePoller error: %v", err)
			}
			if n > 0 {
				log.Printf("[scheduler] moved %d tasks from ZSet to queue", n)
			}
		}
	}
}

// redisWorker reads task IDs from the Redis List via BLPOP, fetches the full
// task from PG, and executes it.  Concurrency is bounded by the number of
// workers (== MaxConcurrentTasks), so no semaphore is needed here.
func (s *Scheduler) redisWorker(ctx context.Context, id int) {
	queueKey := RedisKeyQueue(s.cfg.ShardID)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stopCh:
			return
		default:
		}

		result, err := s.rdb.BLPop(ctx, 3*time.Second, queueKey).Result()
		if err != nil {
			if err == redis.Nil {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-s.stopCh:
				return
			default:
				time.Sleep(time.Second)
				continue
			}
		}
		if len(result) < 2 {
			continue
		}
		taskID := result[1]

		select {
		case s.sem <- struct{}{}:
		default:
			log.Printf("[scheduler] redis worker pool full (%d/%d), requeueing %s",
				len(s.sem), cap(s.sem), taskID)
			s.rdb.LPush(ctx, queueKey, taskID)
			continue
		}

		s.wg.Add(1)
		go func(tid string) {
			defer func() {
				s.releaseSlot()
				s.wg.Done()
			}()

			task, err := s.fetchTaskByID(ctx, tid)
			if err != nil {
				log.Printf("[scheduler] redis worker fetch task %s: %v", tid, err)
				return
			}
			s.processTask(ctx, *task)
		}(taskID)
	}
}

// pgRecoveryLoop runs a slow PG poll to catch any tasks that were not synced
// to Redis (e.g. due to a transient Redis outage).
// 与 redisDuePoller 同理，只认 stopCh，避免被请求级 ctx 永久杀死。
func (s *Scheduler) pgRecoveryLoop(ctx context.Context) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.poll(ctx)
		case <-s.trigger:
			s.poll(ctx)
		}
	}
}

// fetchTaskByID loads a single task row from PG by primary key.
func (s *Scheduler) fetchTaskByID(ctx context.Context, taskID string) (*TaskRow, error) {
	var t TaskRow
	var targetAgentsRaw sql.NullString
	err := s.cfg.DB.QueryRowContext(ctx, `
		SELECT id, user_id, name, type, workflow_id, script_id, input,
		       cron_expr, next_run_at, last_run_at, enabled,
		       COALESCE(status, 'pending'),
		       COALESCE(shard_id, 0),
		       COALESCE(retry_count, 0),
		       COALESCE(max_retries, 0),
		       COALESCE(priority, 0),
		       COALESCE(exec_mode, 'local'),
		       COALESCE(target_agents, '[]')
		FROM scheduled_tasks
		WHERE id = $1 AND enabled = true
	`, taskID).Scan(
		&t.ID, &t.UserID, &t.Name, &t.TaskType, &t.WorkflowID,
		&t.ScriptID, &t.Input, &t.CronExpr, &t.NextRunAt, &t.LastRunAt,
		&t.Enabled, &t.Status, &t.ShardID, &t.RetryCount, &t.MaxRetries,
		&t.Priority, &t.ExecMode, &targetAgentsRaw,
	)
	if err != nil {
		return nil, err
	}
	if targetAgentsRaw.Valid {
		json.Unmarshal([]byte(targetAgentsRaw.String), &t.TargetAgents)
	}
	if t.TargetAgents == nil {
		t.TargetAgents = []string{}
	}
	return &t, nil
}

// fetchDueTasks returns tasks for our shard that are pending or failed and due.
// limit 由 poll 按空闲槽位给出；任务状态在真正下发时才会被改成 running，
// 这里漏掉的任务仍留在 pending，下一轮会重新取到，不会丢。
func (s *Scheduler) fetchDueTasks(ctx context.Context, limit int) ([]TaskRow, error) {
	if limit <= 0 || limit > pollLimit {
		limit = pollLimit
	}
	query := `
		SELECT id, user_id, name, type, workflow_id, script_id, input,
		       cron_expr, next_run_at, last_run_at, enabled,
		       COALESCE(status, 'pending'),
		       COALESCE(shard_id, 0),
		       COALESCE(retry_count, 0),
		       COALESCE(max_retries, 0),
		       COALESCE(priority, 0),
		       COALESCE(exec_mode, 'local'),
		       COALESCE(target_agents, '[]')
		FROM scheduled_tasks
		WHERE enabled = true
		  AND (status IS NULL OR status = 'pending' OR status = 'failed')
		  AND COALESCE(shard_id, 0) = $1
		  AND next_run_at <= NOW()
		  AND (COALESCE(max_retries, 0) = 0 OR COALESCE(retry_count, 0) < COALESCE(max_retries, 0))
		ORDER BY priority DESC, next_run_at ASC
		LIMIT $2
	`
	rows, err := s.cfg.DB.QueryContext(ctx, query, s.cfg.ShardID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tasks []TaskRow
	for rows.Next() {
		var t TaskRow
		var targetAgentsRaw sql.NullString
		err := rows.Scan(
			&t.ID, &t.UserID, &t.Name, &t.TaskType, &t.WorkflowID,
			&t.ScriptID, &t.Input, &t.CronExpr, &t.NextRunAt, &t.LastRunAt,
			&t.Enabled, &t.Status, &t.ShardID, &t.RetryCount, &t.MaxRetries,
			&t.Priority, &t.ExecMode, &targetAgentsRaw,
		)
		if err != nil {
			log.Printf("[scheduler] scan task row error: %v", err)
			continue
		}
		if targetAgentsRaw.Valid {
			json.Unmarshal([]byte(targetAgentsRaw.String), &t.TargetAgents)
		}
		if t.TargetAgents == nil {
			t.TargetAgents = []string{}
		}
		tasks = append(tasks, t)
	}
	if len(tasks) > 0 {
		for _, t := range tasks {
			log.Printf("[scheduler] fetchDueTasks: id=%s name=%q exec_mode=%q target_agents=%v next_run_at=%v",
				t.ID, t.Name, t.ExecMode, t.TargetAgents, t.NextRunAt)
		}
	}
	return tasks, nil
}

// processTask acquires a PG advisory lock with TTL, executes the task handler,
// and updates status/retry fields on completion.
// taskTimeoutFor 返回某类任务应使用的执行超时。
// 优先使用按类型注入的 TaskTimeoutFor（来自配置文件 EXEC_TIMEOUT），
// 未注入或返回非正值时退化为全局 TaskTimeout。
func (s *Scheduler) taskTimeoutFor(taskType string) time.Duration {
	if s.cfg.TaskTimeoutFor != nil {
		if d := s.cfg.TaskTimeoutFor(taskType); d > 0 {
			return d
		}
	}
	return s.cfg.TaskTimeout
}

func (s *Scheduler) processTask(ctx context.Context, task TaskRow) {
	log.Printf("[scheduler] processTask: id=%s name=%q exec_mode=%q target_agents=%v enabled=%v cron=%q next_run_at=%v status=%q",
		task.ID, task.Name, task.ExecMode, task.TargetAgents, task.Enabled, task.CronExpr, task.NextRunAt, task.Status)
	taskLockID := hashStringToInt64(task.ID)

	tx, err := s.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("[scheduler] begin tx error task=%s: %v", task.ID, err)
		return
	}
	defer tx.Rollback()

	var locked bool
	err = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock($1)", taskLockID).Scan(&locked)
	if err != nil {
		log.Printf("[scheduler] advisory lock error task=%s: %v", task.ID, err)
		return
	}
	if !locked {
		tx.Rollback()
		return
	}

	lockExpiresAt := nowShanghai().Add(s.cfg.LockTTL)
	_, err = tx.ExecContext(ctx, `
		UPDATE scheduled_tasks
		SET status = 'running',
		    locked_by = $1,
		    locked_at = NOW(),
		    lock_expires_at = $2,
		    last_run_at = NOW()
		WHERE id = $3
	`, s.cfg.InstanceID, lockExpiresAt, task.ID)
	if err != nil {
		log.Printf("[scheduler] update lock fields error task=%s: %v", task.ID, err)
		return
	}

	if err := tx.Commit(); err != nil {
		log.Printf("[scheduler] commit lock tx error task=%s: %v", task.ID, err)
		return
	}

	heartCtx, heartCancel := context.WithCancel(ctx)
	defer heartCancel()

	s.tasksMu.Lock()
	s.tasks[task.ID] = heartCancel
	s.tasksMu.Unlock()

	defer func() {
		s.tasksMu.Lock()
		delete(s.tasks, task.ID)
		s.tasksMu.Unlock()
	}()

	go s.heartbeatLoop(heartCtx, task.ID, taskLockID)

	var execResult ExecutionResult
	var startedAt, finishedAt time.Time
	startedAt = nowShanghai()
	func() {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("[scheduler] task %s panicked: %v", task.ID, v)
				execResult = ExecutionResult{Error: fmt.Sprintf("panic: %v", v)}
			}
		}()
		execCtx, execCancel := context.WithTimeout(ctx, s.taskTimeoutFor(task.TaskType))
		defer execCancel()

		execResult = s.cfg.ExecuteTask(execCtx,
			task.ID, task.UserID, task.TaskType,
			task.WorkflowID, task.ScriptID, parseInput(task.Input),
		)
	}()
	finishedAt = nowShanghai()

	s.recordExecution(task, startedAt, finishedAt, execResult)

	if execResult.Error != "" {
		newRetryCount := task.RetryCount + 1
		if newRetryCount < task.MaxRetries {
			// 延迟重试，避免失败任务在下一轮 poll / Redis 队列里被立刻重复触发。
			retryAt := nowShanghai().Add(s.cfg.RetryDelay)
			// 条件更新：仅当本实例仍持有锁且 retry_count 未变时才推进重试，
			// 防止 Redis worker 与 PG 轮扫（或重复入队）并发执行同一任务。
			res, execErr := s.cfg.DB.ExecContext(ctx, `
				UPDATE scheduled_tasks
				SET status = 'failed', retry_count = $1, next_run_at = $2,
				    locked_by = '', locked_at = NULL, lock_expires_at = NULL
				WHERE id = $3 AND locked_by = $4 AND retry_count = $5
			`, newRetryCount, retryAt, task.ID, s.cfg.InstanceID, task.RetryCount)
			if execErr != nil {
				log.Printf("[scheduler] schedule retry error task=%s: %v", task.ID, execErr)
			} else if n, _ := res.RowsAffected(); n > 0 {
				// Redis: schedule delayed retry
				SyncTaskToRedis(task.ID, retryAt, s.cfg.ShardID, task.Priority)
			}
		} else {
			nextRun, err := s.cfg.ComputeNextRun(task.CronExpr, nowShanghai())
			if err != nil || nextRun.IsZero() {
				// one-shot task: stop scheduling after retries exhausted
				_, _ = s.cfg.DB.ExecContext(ctx, `
					UPDATE scheduled_tasks
					SET status = 'failed', retry_count = $1, last_status = 'failed',
					    locked_by = '', locked_at = NULL, lock_expires_at = NULL
					WHERE id = $2
				`, newRetryCount, task.ID)
				RemoveTaskFromRedis(task.ID, s.cfg.ShardID)
			} else {
				// recurring cron task: keep schedule, retry fresh at next cron slot
				_, _ = s.cfg.DB.ExecContext(ctx, `
					UPDATE scheduled_tasks
					SET status = 'failed', retry_count = 0, next_run_at = $1, last_status = 'failed',
					    locked_by = '', locked_at = NULL, lock_expires_at = NULL
					WHERE id = $2
				`, nextRun, task.ID)
				SyncTaskToRedis(task.ID, nextRun, s.cfg.ShardID, task.Priority)
			}
		}
		_, _ = s.cfg.DB.Exec("SELECT pg_advisory_unlock($1)", taskLockID)
	} else {
		nextRun, err := s.cfg.ComputeNextRun(task.CronExpr, nowShanghai())
		if err != nil || nextRun.IsZero() {
			_, _ = s.cfg.DB.ExecContext(ctx, `
				UPDATE scheduled_tasks
				SET status = 'completed', next_run_at = NULL, last_run_at = NOW(),
				    last_status = 'success', retry_count = 0,
				    locked_by = '', locked_at = NULL, lock_expires_at = NULL
				WHERE id = $1
			`, task.ID)
			// Redis: one-shot task, remove from scheduling
			RemoveTaskFromRedis(task.ID, s.cfg.ShardID)
		} else {
			_, _ = s.cfg.DB.ExecContext(ctx, `
				UPDATE scheduled_tasks
				SET status = 'pending', next_run_at = $1, last_run_at = NOW(),
				    last_status = 'success', retry_count = 0,
				    locked_by = '', locked_at = NULL, lock_expires_at = NULL
				WHERE id = $2
			`, nextRun, task.ID)
			// Redis: schedule next run
			SyncTaskToRedis(task.ID, nextRun, s.cfg.ShardID, task.Priority)
		}
		_, _ = s.cfg.DB.Exec("SELECT pg_advisory_unlock($1)", taskLockID)
	}
}

// heartbeatLoop periodically extends lock_expires_at while the task is running.
func (s *Scheduler) heartbeatLoop(ctx context.Context, taskID string, taskLockID int64) {
	ticker := time.NewTicker(s.cfg.LockTTL / 3)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			newExpiry := nowShanghai().Add(s.cfg.LockTTL)
			_, err := s.cfg.DB.ExecContext(ctx, `
				UPDATE scheduled_tasks
				SET lock_expires_at = $1
				WHERE id = $2 AND locked_by = $3
			`, newExpiry, taskID, s.cfg.InstanceID)
			if err != nil {
				log.Printf("[scheduler] heartbeat error task=%s: %v", taskID, err)
				return
			}
		}
	}
}

// reclaimStaleLocks finds tasks that were locked by a dead instance and resets them.
// 每轮轮询都会调用：进程在任务执行中途重启时，锁到期时间在未来，
// 启动时那一次回收拿不到它，若不周期性回收，任务会永远停在 running 再也不会被执行。
func (s *Scheduler) reclaimStaleLocks(ctx context.Context) {
	res, err := s.cfg.DB.ExecContext(ctx, `
		UPDATE scheduled_tasks
		SET status = 'pending',
		    locked_by = '',
		    locked_at = NULL,
		    lock_expires_at = NULL,
		    retry_count = 0,
		    last_status = 'failed',
		    next_run_at = NOW()
		WHERE COALESCE(shard_id, 0) = $1
		  AND status = 'running'
		  AND lock_expires_at < NOW()
	`, s.cfg.ShardID)
	if err != nil {
		log.Printf("[scheduler] reclaim stale locks error: %v", err)
		return
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		log.Printf("[scheduler] reclaimed %d stale locks on shard %d", n, s.cfg.ShardID)
	}
}

// recordExecution inserts a row into task_executions after each scheduler-run task.
func (s *Scheduler) recordExecution(task TaskRow, startedAt, finishedAt time.Time, result ExecutionResult) {
	execID := fmt.Sprintf("sched-%s-%d", task.ID, startedAt.UnixNano())
	status := "success"
	if result.Error != "" {
		status = "failed"
	}
	durationMs := int(finishedAt.Sub(startedAt).Milliseconds())

	orNull := func(b []byte) string {
		if len(b) == 0 {
			return "null"
		}
		return string(b)
	}

	var inputJSON, outputJSON, nodeResultsJSON []byte
	if task.Input != "" {
		inputJSON = []byte(task.Input)
	}
	if result.Output != nil {
		outputJSON, _ = json.Marshal(result.Output)
	}
	if result.NodeResults != nil {
		nodeResultsJSON, _ = json.Marshal(result.NodeResults)
	}
	redact := func(text string) string {
		if s.cfg.RedactOutput == nil {
			return text
		}
		return s.cfg.RedactOutput(text)
	}
	if len(outputJSON) > 0 {
		outputJSON = []byte(redact(string(outputJSON)))
	}
	if len(nodeResultsJSON) > 0 {
		nodeResultsJSON = []byte(redact(string(nodeResultsJSON)))
	}
	errText := redact(result.Error)

	// Look up resource name (script/workflow name)
	var resourceName string
	if task.TaskType == "script" && task.ScriptID != "" {
		s.cfg.DB.QueryRow(`SELECT name FROM scripts WHERE id=$1`, task.ScriptID).Scan(&resourceName)
	} else if task.TaskType == "orchestration" && task.WorkflowID != "" {
		s.cfg.DB.QueryRow(`SELECT name FROM orchestration_workflows WHERE id=$1`, task.WorkflowID).Scan(&resourceName)
	} else if task.WorkflowID != "" {
		s.cfg.DB.QueryRow(`SELECT name FROM workflows WHERE id=$1`, task.WorkflowID).Scan(&resourceName)
	}
	if resourceName == "" {
		resourceName = task.Name
	}

	_, err := s.cfg.DB.Exec(`
		INSERT INTO task_executions (id, task_id, type, ref_name, resource_name, status, input, output, node_results, error, started_at, finished_at, duration_ms)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9::jsonb,$10,$11,$12,$13)
		ON CONFLICT (id) DO NOTHING
	`, execID, task.ID, task.TaskType, task.Name, resourceName, status,
		orNull(inputJSON), orNull(outputJSON), orNull(nodeResultsJSON), errText,
		startedAt, finishedAt, durationMs)
	if err != nil {
		log.Printf("[scheduler] record execution error task=%s: %v", task.ID, err)
	}
}

// TaskRow represents a row from scheduled_tasks used by the scheduler.
type TaskRow struct {
	ID           string
	UserID       string
	Name         string
	TaskType     string
	WorkflowID   string
	ScriptID     string
	Input        string
	CronExpr     string
	NextRunAt    sql.NullTime
	LastRunAt    sql.NullTime
	Enabled      bool
	Status       string
	ShardID      int
	RetryCount   int
	MaxRetries   int
	Priority     int
	ExecMode     string
	TargetAgents []string
}

// hashStringToInt64 converts a string (e.g. UUID) to int64 for advisory lock.
func hashStringToInt64(s string) int64 {
	h := sha256.Sum256([]byte(s))
	return int64(binary.BigEndian.Uint64(h[:8]))
}

func parseInput(raw string) map[string]any {
	if raw == "" {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(raw), &m)
	return m
}
