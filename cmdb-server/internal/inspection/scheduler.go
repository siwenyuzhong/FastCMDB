package inspection

import (
	"database/sql"
	"fmt"
	"log"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"cmdb-server/handlers"
)

var (
	schedulerRunning      bool
	assetDiscoveryRunning bool
	schedulerMu           sync.Mutex
	discoverySem          = make(chan struct{}, runtime.NumCPU()*5)
	inspectionSem         = make(chan struct{}, runtime.NumCPU()*5)
)

// currentShardID 是本 cmdb-server 实例的分片编号 (0~127)。巡检/资产发现调度
// 只会扫描并执行 shard_id 与本值匹配的任务，从而实现多机分片负载均衡。
var currentShardID int

func SetShard(id int) {
	if id < 0 {
		id = 0
	}
	if id > 127 {
		id = 127
	}
	currentShardID = id
}

func StartScheduler(interval time.Duration) {
	schedulerMu.Lock()
	if schedulerRunning {
		schedulerMu.Unlock()
		return
	}
	schedulerRunning = true
	schedulerMu.Unlock()

	safeGo("inspection-scheduler", func() {
		log.Printf("[InspectionScheduler] started, interval=%v, shard_id=%d", interval, currentShardID)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for range ticker.C {
			schedulerMu.Lock()
			running := schedulerRunning
			schedulerMu.Unlock()
			if !running {
				return
			}
			// 单轮 panic 不能带走整个调度器（退出后就不会再被拉起）
			guardRound("inspection-check", func() {
				if err := checkAndRunTasks(); err != nil {
					log.Printf("[InspectionScheduler] check error: %v", err)
				}
			})
		}
	})
}

func StopScheduler() {
	schedulerMu.Lock()
	schedulerRunning = false
	schedulerMu.Unlock()
}

func checkAndRunTasks() error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	// 事务级锁，事务提交/回滚时自动释放，多实例安全。
	// 锁 key 按分片区分，使每台 server 只串行扫描自己负责的分片，互不阻塞。
	var locked bool
	err = tx.QueryRow(`SELECT pg_try_advisory_xact_lock(hashtext($1)::bigint)`,
		fmt.Sprintf("inspection_scheduler_scan:%d", currentShardID)).Scan(&locked)
	if err != nil {
		return fmt.Errorf("acquire scheduler lock: %w", err)
	}
	if !locked {
		return nil
	}

	rows, err := tx.Query(
		`SELECT id, name, target_type, targets, config, schedule, status, report_template_id, COALESCE(notify_channels,'[]'), created_by, created_at, updated_at FROM inspection_tasks WHERE schedule IS NOT NULL AND schedule != '' AND schedule != 'manual' AND COALESCE(enabled,true) = true AND COALESCE(shard_id, 0) = $1`,
		currentShardID,
	)
	if err != nil {
		return fmt.Errorf("query scheduled tasks: %w", err)
	}
	defer rows.Close()

	now := time.Now()
	// 先把本轮到期的任务收齐并提交事务，再去抢执行槽位：
	// 信号量写操作放在事务里时，槽位一满扫描协程就阻塞在 `sem <- struct{}{}`，
	// 而它手里还握着未提交的事务和那条数据库连接，等于用等待去占住连接池。
	var due []InspectionTask
	for rows.Next() {
		var t InspectionTask
		var createdAt, updatedAt time.Time
		var notifyChannelsStr string
		if err := rows.Scan(&t.ID, &t.Name, &t.TargetType, &t.Targets, &t.Config, &t.Schedule, &t.Status, &t.ReportTemplateID, &notifyChannelsStr, &t.CreatedBy, &createdAt, &updatedAt); err != nil {
			log.Printf("[InspectionScheduler] scan: %v", err)
			continue
		}

		if t.Status == "running" {
			continue
		}

		if !matchCron(t.Schedule, now) {
			continue
		}
		due = append(due, t)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("scan scheduled tasks: %w", err)
	}
	rows.Close()

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit scan: %w", err)
	}

	for i, t := range due {
		// 槽位满了就跳过本轮，不阻塞在某条连接上干等；
		// 任务状态仍是 pending，下一分钟扫描会重新取到，不会丢。
		select {
		case inspectionSem <- struct{}{}:
		default:
			log.Printf("[InspectionScheduler] 并发已满 (%d/%d)，%d 个到期任务留待下一轮",
				len(inspectionSem), cap(inspectionSem), len(due)-i)
			return nil
		}
		safeGo("inspection-run-task", func() {
			defer func() { <-inspectionSem }()
			runScheduledTask(t)
		})
	}
	return nil
}

func runScheduledTask(t InspectionTask) {
	// 原子锁：仅当 status != 'running' 时才抢到执行权，多实例安全
	res, err := db.Exec(`UPDATE inspection_tasks SET status = 'running', updated_at = NOW() WHERE id = $1 AND status != 'running'`, t.ID)
	if err != nil {
		log.Printf("[InspectionScheduler] lock task %s: %v", t.ID, err)
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return // 其他实例或协程已在执行
	}

	recordID := uuid.New().String()
	runID := uuid.New().String()
	startedAt := time.Now()

	db.Exec(`INSERT INTO inspection_periodic_records (id, task_id, task_name, run_id, status, schedule, started_at, source_type) VALUES ($1, $2, $3, $4, 'running', $5, $6, 'inspection')`,
		recordID, t.ID, t.Name, runID, t.Schedule, startedAt)

	results := RunInspection(t, runID, "scheduler")

	for _, res := range results {
		_, err := db.Exec(
			`INSERT INTO inspection_results (id, task_id, run_id, target, status, output, error_msg, executed_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			res.ID, res.TaskID, res.RunID, res.Target, res.Status, handlers.RedactPasswordPlaintexts(res.Output), handlers.RedactPasswordPlaintexts(res.ErrorMsg), res.ExecutedBy,
		)
		if err != nil {
			log.Printf("[InspectionScheduler] save result: %v", err)
		}
	}

	overallStatus := "completed"
	var errMsgs []string
	for _, res := range results {
		if res.Status == "failed" {
			overallStatus = "failed"
			errMsgs = append(errMsgs, res.ErrorMsg)
		}
	}

	finishedAt := time.Now()
	durationMs := int(finishedAt.Sub(startedAt).Milliseconds())

	errMsg := strings.Join(errMsgs, "; ")

	// compute next run time
	var nextRunAt interface{}
	nxt := ComputeNextRun(t.Schedule)
	if nxt != nil {
		nextRunAt = *nxt
	}
	db.Exec(`UPDATE inspection_tasks SET status = $1, next_run_at = $2, updated_at = NOW() WHERE id = $3`, overallStatus, nextRunAt, t.ID)
	db.Exec(`UPDATE inspection_periodic_records SET status = $1, finished_at = $2, duration_ms = $3, error_msg = $4 WHERE id = $5`,
		overallStatus, finishedAt, durationMs, errMsg, recordID)

	log.Printf("[InspectionScheduler] periodic task %s (%s) finished: %s (%d targets)", t.Name, t.ID, overallStatus, len(results))

	if SendReportNotification != nil {
		SendReportNotification(t.ID, overallStatus)
	}
}

func matchCron(expr string, now time.Time) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" || expr == "manual" {
		return false
	}

	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return false
	}

	if !matchCronField(fields[0], now.Minute(), 0, 59) {
		return false
	}
	if !matchCronField(fields[1], now.Hour(), 0, 23) {
		return false
	}
	if !matchCronField(fields[2], now.Day(), 1, 31) {
		return false
	}
	if !matchCronField(fields[3], int(now.Month()), 1, 12) {
		return false
	}
	if !matchCronField(fields[4], int(now.Weekday()), 0, 6) {
		return false
	}
	return true
}

func matchCronField(field string, value int, minVal, maxVal int) bool {
	if field == "*" {
		return true
	}

	if strings.Contains(field, "/") {
		parts := strings.SplitN(field, "/", 2)
		if len(parts) != 2 {
			return false
		}
		start := 0
		if parts[0] != "*" {
			s, err := strconv.Atoi(parts[0])
			if err != nil {
				return false
			}
			start = s
		}
		step, err := strconv.Atoi(parts[1])
		if err != nil || step == 0 {
			return false
		}
		if value < start {
			return false
		}
		return (value-start)%step == 0
	}

	if strings.Contains(field, "-") {
		parts := strings.SplitN(field, "-", 2)
		start, err1 := strconv.Atoi(parts[0])
		end, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil {
			return false
		}
		return value >= start && value <= end
	}

	if strings.Contains(field, ",") {
		for _, part := range strings.Split(field, ",") {
			p := strings.TrimSpace(part)
			v, err := strconv.Atoi(p)
			if err != nil {
				return false
			}
			if v == value {
				return true
			}
		}
		return false
	}

	v, err := strconv.Atoi(field)
	if err != nil {
		return false
	}
	return v == value
}

func StartAssetDiscoveryScheduler(interval time.Duration) {
	schedulerMu.Lock()
	if assetDiscoveryRunning {
		schedulerMu.Unlock()
		return
	}
	assetDiscoveryRunning = true
	schedulerMu.Unlock()

	safeGo("asset-discovery-scheduler", func() {
		log.Printf("[AssetDiscoveryScheduler] started, interval=%v, shard_id=%d", interval, currentShardID)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for range ticker.C {
			schedulerMu.Lock()
			running := assetDiscoveryRunning
			schedulerMu.Unlock()
			if !running {
				return
			}
			// 单轮 panic 不能带走整个调度器
			guardRound("asset-discovery-check", func() {
				if err := checkAndRunAssetFinds(); err != nil {
					log.Printf("[AssetDiscoveryScheduler] check error: %v", err)
				}
			})
		}
	})
}

func StopAssetDiscoveryScheduler() {
	schedulerMu.Lock()
	assetDiscoveryRunning = false
	schedulerMu.Unlock()
}

func checkAndRunAssetFinds() error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	// 事务级锁，事务提交/回滚时自动释放，多实例安全。
	// 锁 key 按分片区分，使每台 server 只串行扫描自己负责的分片，互不阻塞。
	var locked bool
	err = tx.QueryRow(`SELECT pg_try_advisory_xact_lock(hashtext($1)::bigint)`,
		fmt.Sprintf("asset_discovery_scheduler_scan:%d", currentShardID)).Scan(&locked)
	if err != nil {
		return fmt.Errorf("acquire scheduler lock: %w", err)
	}
	if !locked {
		return nil
	}

	rows, err := tx.Query(
		`SELECT id, name, data_source_type, data_source_config, model_config_type, model_config, schedule, status, created_by, created_at, updated_at, COALESCE(enabled,true), COALESCE(next_run_at,'') FROM asserts_find WHERE schedule IS NOT NULL AND schedule != '' AND COALESCE(enabled,true) = true AND COALESCE(shard_id, 0) = $1`,
		currentShardID,
	)
	if err != nil {
		return fmt.Errorf("query scheduled asset finds: %w", err)
	}
	defer rows.Close()

	now := time.Now()
	// 与巡检同理：先收齐到期任务并提交事务，离开事务后再抢执行槽位，
	// 避免槽位满时把未提交的事务和连接一起挂住。
	var due []AssetFind
	for rows.Next() {
		var a AssetFind
		var ca, ua time.Time
		if err := rows.Scan(&a.ID, &a.Name, &a.DataSourceType, &a.DataSourceConfig, &a.ModelConfigType, &a.ModelConfig, &a.Schedule, &a.Status, &a.CreatedBy, &ca, &ua, &a.Enabled, &a.NextRunAt); err != nil {
			log.Printf("[AssetDiscoveryScheduler] scan: %v", err)
			continue
		}

		if a.Status == "running" {
			continue
		}

		if !matchCron(a.Schedule, now) {
			continue
		}
		due = append(due, a)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("scan asset finds: %w", err)
	}
	rows.Close()

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit asset find scan: %w", err)
	}

	for i, a := range due {
		// 槽位满了跳过本轮：任务仍在表里，下一轮扫描会重新取到。
		select {
		case discoverySem <- struct{}{}:
		default:
			log.Printf("[AssetDiscoveryScheduler] 并发已满 (%d/%d)，%d 个到期任务留待下一轮",
				len(discoverySem), cap(discoverySem), len(due)-i)
			return nil
		}
		safeGo("asset-discovery-run-find", func() {
			defer func() { <-discoverySem }()
			runAssetFindScheduled(a)
		})
	}
	return nil
}

func ComputeNextRun(expr string) *time.Time {
	// start from the next full minute so result has no seconds/fraction
	start := time.Now().Truncate(time.Minute).Add(time.Minute)
	for d := 0; d < 43200; d++ {
		candidate := start.Add(time.Duration(d) * time.Minute)
		if matchCron(expr, candidate) {
			return &candidate
		}
	}
	return nil
}

func ListPeriodicRecords(page, perPage int) (map[string]interface{}, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}

	var total int
	err := db.QueryRow(`SELECT COUNT(*) FROM inspection_periodic_records`).Scan(&total)
	if err != nil {
		return nil, fmt.Errorf("count periodic records: %w", err)
	}

	totalPages := int(math.Ceil(float64(total) / float64(perPage)))
	if totalPages < 1 {
		totalPages = 1
	}
	offset := (page - 1) * perPage

	rows, err := db.Query(
		`SELECT id, task_id, task_name, run_id, status, schedule, started_at, finished_at, COALESCE(duration_ms,0), COALESCE(error_msg,''), source_type, created_at FROM inspection_periodic_records ORDER BY created_at DESC LIMIT $1 OFFSET $2`,
		perPage, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("query periodic records: %w", err)
	}
	defer rows.Close()

	var items []PeriodicRecord
	for rows.Next() {
		var r PeriodicRecord
		var startedAt, finishedAt, createdAt sql.NullTime
		if err := rows.Scan(&r.ID, &r.TaskID, &r.TaskName, &r.RunID, &r.Status, &r.Schedule, &startedAt, &finishedAt, &r.DurationMs, &r.ErrorMsg, &r.SourceType, &createdAt); err != nil {
			return nil, fmt.Errorf("scan periodic record: %w", err)
		}
		if startedAt.Valid {
			r.StartedAt = startedAt.Time.Format("2006-01-02 15:04:05")
		}
		if finishedAt.Valid {
			r.FinishedAt = finishedAt.Time.Format("2006-01-02 15:04:05")
		}
		if createdAt.Valid {
			r.CreatedAt = createdAt.Time.Format("2006-01-02 15:04:05")
		}
		items = append(items, r)
	}

	return map[string]interface{}{
		"items":       items,
		"total":       total,
		"total_pages": totalPages,
		"page":        page,
	}, nil
}
