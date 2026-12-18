package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"

	"cmdb-server/internal/execfg"
)

type AsyncJob struct {
	ID       string          `json:"id"`
	UserID   string          `json:"user_id"`
	Username string          `json:"username"`
	Type     string          `json:"type"`
	Status   string          `json:"status"`
	Payload  json.RawMessage `json:"-" swaggerignore:"true"`
	// ModelID 存的是模型标识：合规检查等任务写模型定义 ID（model_settings.id），
	// 批量入库任务写模型编码（model_settings.model_id）。列表接口两种都按同一列关联出名称，
	// 避免页面出现一串 UUID 或编码。
	ModelID      string          `json:"model_id,omitempty"`
	ModelName    string          `json:"model_name,omitempty"`
	TotalCount   int             `json:"total_count"`
	SuccessCount int             `json:"success_count"`
	FailCount    int             `json:"fail_count"`
	Errors       json.RawMessage `json:"errors,omitempty" swaggerignore:"true"`
	CreatedAt    string          `json:"created_at"`
	CompletedAt  *string         `json:"completed_at,omitempty"`
	// 以下两项只在单个任务详情里填充，列表接口不填，避免拖慢分页。
	ComplianceSummary *jobComplianceSummary `json:"compliance_summary,omitempty" swaggerignore:"true"`
	ComplianceResults []ComplianceResult    `json:"compliance_results,omitempty" swaggerignore:"true"`
}

var (
	asyncJobsMu      sync.Mutex
	asyncJobsRunning bool
	asyncJobsStop    chan struct{}
)

func StartAsyncJobWorker() {
	asyncJobsMu.Lock()
	defer asyncJobsMu.Unlock()
	if asyncJobsRunning {
		return
	}
	asyncJobsRunning = true
	asyncJobsStop = make(chan struct{})
	// 并发令牌池与并发上限在此固化，因此 SetAsyncJobConcurrency 必须在启动 worker 前调用。
	if asyncJobSem == nil {
		asyncJobSem = make(chan struct{}, asyncJobConcurrency)
	}
	safeGo("async-job-loop", asyncJobLoop)
}

func StopAsyncJobWorker() {
	asyncJobsMu.Lock()
	defer asyncJobsMu.Unlock()
	if asyncJobsRunning {
		close(asyncJobsStop)
		asyncJobsRunning = false
	}
}

func asyncJobLoop() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	reclaimTicker := time.NewTicker(1 * time.Minute)
	defer reclaimTicker.Stop()
	// 启动时先扫一次，把上次进程异常退出留下的僵尸作业收掉
	reclaimStaleAsyncJobsOnce()
	for {
		select {
		case <-asyncJobsStop:
			return
		case <-ticker.C:
			// 单轮 panic 不能带走整个 worker：这一轮失败，下一秒继续下一轮
			func() {
				defer RecoverAsync("async-job-poll")
				pollAndProcessPendingJobs()
			}()
		case <-reclaimTicker.C:
			reclaimStaleAsyncJobsOnce()
		}
	}
}

// reclaimStaleAsyncJobsOnce 用独立短超时回收僵尸作业，不受单轮处理窗口影响。
func reclaimStaleAsyncJobsOnce() {
	defer RecoverAsync("async-job-reclaim")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reclaimStaleAsyncJobs(ctx)
}

// 僵尸作业回收：进程崩溃/被 kill 时会留下 status='processing' 的作业，
// 之后再也没有任何循环会碰它，页面上永远停在「处理中」。
// 认领时写了 started_at，超过阈值仍未完成就判定为僵尸并置为 failed。
//
// 阈值取 EXEC_TIMEOUT.async_job_sec 的 2 倍再加 10 分钟余量：
// 单条作业不可能活得比自己的执行窗口更久，2 倍是给「进程重启后仍在跑」的缓冲。
func reclaimStaleAsyncJobs(ctx context.Context) {
	timeout := execfg.AsyncJob()*2 + 10*time.Minute
	res, err := DB.ExecContext(ctx, `
		UPDATE async_jobs
		SET status='failed',
		    errors=$1::jsonb,
		    completed_at=NOW()
		WHERE status='processing' AND started_at < NOW() - ($2::double precision * interval '1 second')
	`, `[{"message":"作业处理超时，已回收（进程可能重启或作业卡死）"}]`, timeout.Seconds())
	if err != nil {
		if !strings.Contains(err.Error(), "does not exist") {
			log.Printf("[async-worker] reclaim stale jobs: %v", err)
		}
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		log.Printf("[async-worker] 回收僵尸作业 %d 条（阈值 %s）", n, timeout)
	}
}

// ─── 并发调度与同模型互斥 ───────────────────────────────────────────────────
//
// 旧实现是「单协程 + 轮内串行」：一个大作业（如 2000+ 条的删除全部）会把唯一的
// worker 占住，后面其它模型的作业只能干等。现在改为：
//   - 全局并发上限 asyncJobConcurrency（SCHEDULER.async_job_concurrency，缺省 3），
//     防止多个大作业同时压垮数据库；
//   - 涉及同一模型定义的作业互斥排队（如「删除全部」与「批量导入」撞同一模型），
//     不同模型（独立实例表）完全并发；
//   - 每个作业在自己的 goroutine 和自己的 context（EXEC_TIMEOUT.async_job_sec）里执行，
//     调度轮结束不再牵连在跑作业的取消。
var (
	asyncJobConcurrency = 3
	asyncJobSem         chan struct{} // 并发令牌池，StartAsyncJobWorker 时按上限创建

	modelLocksMu sync.Mutex
	modelLocks   = map[string]chan struct{}{}
)

// SetAsyncJobConcurrency 覆盖异步作业并发上限（<=0 视为未配置，保持缺省），
// 必须在 StartAsyncJobWorker 之前调用。
func SetAsyncJobConcurrency(n int) {
	if n > 0 {
		asyncJobConcurrency = n
	}
}

// modelLockChan 取（或创建）某模型定义 ID 的互斥通道（容量 1）。
// 锁条目不回收：数量与模型定义同阶，常驻可避免删表重建时的竞态。
func modelLockChan(modelID string) chan struct{} {
	modelLocksMu.Lock()
	defer modelLocksMu.Unlock()
	if ch, ok := modelLocks[modelID]; ok {
		return ch
	}
	ch := make(chan struct{}, 1)
	modelLocks[modelID] = ch
	return ch
}

// acquireModelLocks 按统一排序领取一组模型锁（两个作业即使乱序传入也按同一顺序加锁，避免死锁）；
// 任一锁在 ctx 截止前拿不到则整体放弃并回滚已持有的锁。返回的 release 用于释放全部锁。
func acquireModelLocks(ctx context.Context, modelIDs []string) (release func(), ok bool) {
	keys := append([]string(nil), modelIDs...)
	sort.Strings(keys)
	held := make([]chan struct{}, 0, len(keys))
	releaseHeld := func() {
		for i := len(held) - 1; i >= 0; i-- {
			<-held[i]
		}
	}
	for _, k := range keys {
		ch := modelLockChan(k)
		select {
		case ch <- struct{}{}:
			held = append(held, ch)
		case <-ctx.Done():
			releaseHeld()
			return nil, false
		}
	}
	return releaseHeld, true
}

// jobLockModelIDs 返回作业实际涉及的模型定义 ID 集合（即运行期间需要持有的同模型排队锁）。
// 单模型类型（delete_by_model / batch_create_instances_by_model / data_compliance_check）提交时
// 已把模型定义 ID 写进 model_id 列，直接用；batch_create_instances（混合模型导入）从 payload
// 提取去重；batch_delete_instances 按实例 ID 反查所属模型。判不出模型或查询失败时返回空 = 不加锁，
// 对应类型会走各自的失败/兜底分支，不会卡死调度。
func jobLockModelIDs(ctx context.Context, job *AsyncJob) []string {
	if job.Type != "batch_create_instances" && job.Type != "batch_delete_instances" {
		if mid := strings.TrimSpace(job.ModelID); mid != "" {
			return []string{mid}
		}
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(mid string) {
		if mid == "" || seen[mid] {
			return
		}
		seen[mid] = true
		out = append(out, mid)
	}
	switch job.Type {
	case "batch_create_instances":
		var body struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(job.Payload, &body); err != nil {
			return nil
		}
		for _, item := range body.Items {
			add(strings.TrimSpace(toStr(item["model_definition_id"])))
		}
	case "batch_delete_instances":
		var p batchDeletePayload
		if err := json.Unmarshal(job.Payload, &p); err != nil || len(p.IDs) == 0 {
			return nil
		}
		rows, err := DB.QueryContext(ctx,
			`SELECT DISTINCT model_definition_id FROM model_instance_index WHERE id = ANY($1) AND COALESCE(model_definition_id,'') <> ''`,
			pq.Array(p.IDs))
		if err != nil {
			return nil
		}
		defer rows.Close()
		for rows.Next() {
			var mid string
			if rows.Scan(&mid) == nil {
				add(strings.TrimSpace(mid))
			}
		}
	}
	return out
}

func pollAndProcessPendingJobs() {
	// 本轮只下发剩余空闲槽位数的作业；槽位全满直接跳过，作业保持 pending 等下一轮。
	avail := asyncJobConcurrency - len(asyncJobSem)
	if avail <= 0 {
		return
	}

	// 调度查询用独立短超时即可（只取轻量字段）；作业的执行窗口在各自 goroutine 里单独计。
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 调度查询刻意不带 payload：批量导入的 payload 可达数 MB，每秒轮询不该反复把它捞进内存，
	// 作业协程认领任务后再自行回读（见 processJob）。
	rows, err := DB.QueryContext(ctx, `SELECT id, user_id, username, type, model_id, total_count FROM async_jobs WHERE status='pending' ORDER BY created_at ASC LIMIT $1`, avail)
	if err != nil {
		if !strings.Contains(err.Error(), "does not exist") {
			log.Printf("[async-worker] query pending jobs: %v", err)
		}
		return
	}

	var jobs []AsyncJob
	for rows.Next() {
		var j AsyncJob
		if err := rows.Scan(&j.ID, &j.UserID, &j.Username, &j.Type, &j.ModelID, &j.TotalCount); err != nil {
			continue
		}
		jobs = append(jobs, j)
	}
	rows.Close()

	for _, j := range jobs {
		job := j
		asyncJobSem <- struct{}{} // avail 已限流，此处不会阻塞
		// 一个作业 panic 不能带走其它在跑的作业和后续轮次。
		safeGo("async-job-process", func() {
			defer func() { <-asyncJobSem }()
			defer func() {
				if v := recover(); v != nil {
					markJobFailed(job.ID, asyncPanicError("async-job-process", v))
				}
			}()
			jobCtx, jobCancel := context.WithTimeout(context.Background(), execfg.AsyncJob())
			defer jobCancel()
			processJob(jobCtx, &job)
		})
	}
}

const asyncBatchSize = 300

type preparedItem struct {
	id           string
	userID       string
	username     string
	model        *ModelSetting
	fields       []any
	data         map[string]any
	dataJSON     []byte
	existingJSON []byte
	existingID   string
	itemIndex    int // 该条目在提交数据中的全局序号（从 1 开始），用于失败原因定位
}

func processJob(ctx context.Context, job *AsyncJob) {
	result, err := DB.ExecContext(ctx, `UPDATE async_jobs SET status='processing', started_at=NOW() WHERE id=$1 AND status='pending'`, job.ID)
	if err != nil {
		log.Printf("[async-worker] claim job %s: %v", job.ID, err)
		return
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return
	}

	// payload 不再随调度查询下发（见 pollAndProcessPendingJobs），认领成功后在此一次性回读；
	// JSONB 列可能为 NULL（历史数据），用可空类型兜住。
	var payload sql.NullString
	if err := DB.QueryRowContext(ctx, `SELECT payload FROM async_jobs WHERE id=$1`, job.ID).Scan(&payload); err != nil {
		markJobFailed(job.ID, fmt.Sprintf("读取任务数据失败: %v", err))
		return
	}
	job.Payload = json.RawMessage(payload.String)

	// 同模型排队：不同模型并发执行，涉及同一模型定义的作业互斥等待；
	// 等待超过作业自身执行窗口则置失败，而不是无限占着并发槽位。
	if ids := jobLockModelIDs(ctx, job); len(ids) > 0 {
		release, ok := acquireModelLocks(ctx, ids)
		if !ok {
			markJobFailed(job.ID, "等待前一个同模型作业执行超时，本作业已终止，请稍后重新提交")
			return
		}
		defer release()
	}

	// ctx 即本作业独立的执行窗口（由作业 goroutine 按 EXEC_TIMEOUT.async_job_sec 创建，
	// 不再与调度轮共享 deadline，调度轮结束不会牵连在跑作业）。
	// jobCtx 沿用旧命名，下方各处理分支不变。
	jobCtx := ctx

	switch job.Type {
	case "batch_create_instances":
		var body struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(job.Payload, &body); err != nil {
			markJobFailed(job.ID, fmt.Sprintf("解析请求失败: %v", err))
			return
		}
		processInstanceBatch(jobCtx, job, body.Items, nil)

	case "batch_create_instances_by_model":
		var body struct {
			ModelDefinitionID string            `json:"model_definition_id"`
			Data              []json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(job.Payload, &body); err != nil {
			markJobFailed(job.ID, fmt.Sprintf("解析请求失败: %v", err))
			return
		}

		var items []map[string]any
		var preFailErrors []map[string]any
		for idx, rawItem := range body.Data {
			var itemMap map[string]any
			if err := json.Unmarshal(rawItem, &itemMap); err != nil {
				preFailErrors = append(preFailErrors, map[string]any{"index": idx + 1, "message": fmt.Sprintf("JSON 解析失败：%v", err)})
				continue
			}
			items = append(items, map[string]any{
				"model_definition_id": body.ModelDefinitionID,
				"data":                itemMap,
			})
		}
		processInstanceBatch(jobCtx, job, items, preFailErrors)

	case "data_compliance_check":
		processDataComplianceCheck(jobCtx, job)

	case "batch_delete_instances":
		processBatchDelete(jobCtx, job)

	case "delete_by_model":
		processDeleteByModel(jobCtx, job)

	default:
		markJobFailed(job.ID, fmt.Sprintf("未知任务类型: %s", job.Type))
	}
}

type batchCache struct {
	models   map[string]*ModelSetting
	tables   map[string]bool
	existing map[string]map[string]string // tableName -> 联合唯一组合键 -> existingID
	exData   map[string]json.RawMessage   // tableName_id -> data
}

func processInstanceBatch(ctx context.Context, job *AsyncJob, items []map[string]any, preFailErrors []map[string]any) {
	ctx = withCascadeAudit(ctx, cascadeAuditInfo{UserID: job.UserID, Username: job.Username, Source: "relation_cascade"})
	totalSuccess := 0
	totalFail := len(preFailErrors)
	allErrors := preFailErrors

	for batchStart := 0; batchStart < len(items); batchStart += asyncBatchSize {
		batchEnd := batchStart + asyncBatchSize
		if batchEnd > len(items) {
			batchEnd = len(items)
		}
		batch := items[batchStart:batchEnd]

		var batchSuccess, batchFail int
		var batchErrors []map[string]any

		retryErr := withRetry(3, ctx, func(ctx context.Context) error {
			batchSuccess = 0
			batchFail = 0
			batchErrors = nil

			tx, err := DB.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()

			cache := &batchCache{
				models:   make(map[string]*ModelSetting),
				tables:   make(map[string]bool),
				existing: make(map[string]map[string]string),
				exData:   make(map[string]json.RawMessage),
			}

			if err := cachePrefillModels(ctx, tx, job.UserID, batch, cache); err != nil {
				return fmt.Errorf("预加载模型失败: %v", err)
			}
			cachePrefillExisting(ctx, tx, job.UserID, batch, cache)

			// 关联仍按严格模式解析（匹配不到即整行失败），但保留「实例ID」锚点能力
			plan := newImportPlan(false)

			var toInsert []*preparedItem
			var toUpdate []*preparedItem
			var syncRecords []*modelSyncRecord

			for idx, item := range batch {
				globalIdx := batchStart + idx + 1
				sr, err := prepareInstanceWithCache(ctx, tx, job.UserID, job.Username, item, cache, plan)
				if err != nil {
					log.Printf("[async-batch] job=%s 第%d条数据处理失败: %v", job.ID, globalIdx, err)
					batchErrors = append(batchErrors, map[string]any{"index": globalIdx, "message": err.Error()})
					batchFail++
					continue
				}
				sr.itemIndex = globalIdx
				if sr.existingID != "" {
					toUpdate = append(toUpdate, sr)
				} else {
					toInsert = append(toInsert, sr)
				}
			}

			if len(toInsert) > 0 {
				if batchErrs := validateBatchExclusiveConflicts(ctx, tx, append(append([]*preparedItem{}, toInsert...), toUpdate...)); len(batchErrs) > 0 {
					return fmt.Errorf("批量创建存在独占冲突：%s", strings.Join(batchErrs, "；"))
				}
				if err := batchInsertInstances(ctx, tx, toInsert); err != nil {
					return fmt.Errorf("批量插入实例失败: %v", err)
				}
				if err := batchInsertIndex(ctx, tx, toInsert); err != nil {
					return fmt.Errorf("批量插入索引失败: %v", err)
				}
				for _, p := range toInsert {
					_ = recordPreparedItemChange(ctx, tx, p, "create", "batch")
				}
				for _, p := range toInsert {
					syncRecords = append(syncRecords, &modelSyncRecord{
						ModelID: p.model.ID, Fields: p.fields, ID: p.id, Data: p.data,
					})
				}
				batchSuccess += len(toInsert)
			}

			for _, p := range toUpdate {
				nowTime := time.Now().Format("2006-01-02 15:04:05")
				if bytes.Equal(p.dataJSON, p.existingJSON) {
					_, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET updated_at=$1 WHERE id=$2`, GetPerInstanceTableName(p.model)), nowTime, p.existingID)
					if err != nil {
						log.Printf("[async-batch] job=%s 第%d条记录更新失败(instance=%s): %v", job.ID, p.itemIndex, p.existingID, err)
						batchErrors = append(batchErrors, map[string]any{"index": p.itemIndex, "message": fmt.Sprintf("更新失败(实例 %s): %v", p.existingID, err)})
						batchFail++
						continue
					}
				} else {
					_, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET data=$1, updated_at=$2 WHERE id=$3`, GetPerInstanceTableName(p.model)), p.dataJSON, nowTime, p.existingID)
					if err != nil {
						log.Printf("[async-batch] job=%s 第%d条记录更新失败(instance=%s): %v", job.ID, p.itemIndex, p.existingID, err)
						batchErrors = append(batchErrors, map[string]any{"index": p.itemIndex, "message": fmt.Sprintf("更新失败(实例 %s): %v", p.existingID, err)})
						batchFail++
						continue
					}
					_ = recordPreparedItemChange(ctx, tx, p, "update", "batch")
				}
				syncRecords = append(syncRecords, &modelSyncRecord{
					ModelID: p.model.ID, Fields: p.fields, ID: p.existingID, Data: p.data,
				})
				batchSuccess++
			}

			batchSyncInverseRelations(ctx, tx, job.UserID, syncRecords, false)

			return tx.Commit()
		})
		if retryErr != nil {
			// 整批失败（事务未提交），全部计入失败
			log.Printf("[async-batch] job=%s 第%d-%d条整批处理失败: %v", job.ID, batchStart+1, batchEnd, retryErr)
			batchSuccess = 0
			batchFail = len(batch)
			batchErrors = nil
			for idx := range batch {
				globalIdx := batchStart + idx + 1
				batchErrors = append(batchErrors, map[string]any{"index": globalIdx, "message": fmt.Sprintf("处理失败: %v", retryErr)})
			}
		}

		totalSuccess += batchSuccess
		totalFail += batchFail
		allErrors = append(allErrors, batchErrors...)

		// 每批提交后立即更新进度，用户可实时查看
		errsJSON, _ := json.Marshal(allErrors)
		DB.ExecContext(context.Background(),
			`UPDATE async_jobs SET success_count=$1, fail_count=$2, errors=$3 WHERE id=$4`,
			totalSuccess, totalFail, errsJSON, job.ID)
	}

	// 全部完成
	errsJSON, _ := json.Marshal(allErrors)
	DB.ExecContext(context.Background(),
		`UPDATE async_jobs SET status='completed', payload=NULL, success_count=$1, fail_count=$2, errors=$3, completed_at=NOW() WHERE id=$4`,
		totalSuccess, totalFail, errsJSON, job.ID)
	if totalFail > 0 {
		errDetail := string(errsJSON)
		if len(errDetail) > 2000 {
			errDetail = errDetail[:2000] + "...(截断)"
		}
		log.Printf("[async-batch] job=%s 完成: 总数=%d 成功=%d 失败=%d 错误详情=%s", job.ID, len(items)+len(preFailErrors), totalSuccess, totalFail, errDetail)
	}
}

func cachePrefillModels(ctx context.Context, tx *sql.Tx, userID string, batch []map[string]any, cache *batchCache) error {
	seen := make(map[string]bool)
	for _, item := range batch {
		mid := strings.TrimSpace(toStr(item["model_definition_id"]))
		if mid == "" || seen[mid] {
			continue
		}
		seen[mid] = true
		model, err := getModelSettingByIDTx(ctx, tx, mid)
		if err != nil {
			continue
		}
		cache.models[mid] = model
	}
	return nil
}

func cachePrefillExisting(ctx context.Context, tx *sql.Tx, userID string, batch []map[string]any, cache *batchCache) {
	for mid, model := range cache.models {
		tableName := GetPerInstanceTableName(model)
		if !cache.tables[tableName] {
			_ = ensurePerInstanceTableTx(ctx, tx, tableName)
			cache.tables[tableName] = true
		}
		fields := parseFields(model.Fields)

		valsByField := make(map[string][]string)
		for _, raw := range fields {
			f, ok := raw.(map[string]any)
			if !ok || !toBool(f["unique"]) {
				continue
			}
			if rel, ok := f["relation"].(map[string]any); ok && toBool(rel["auto_generated"]) {
				continue
			}
			fname := toStr(f["name"])
			valsByField[fname] = nil
		}
		if len(valsByField) == 0 {
			continue
		}

		for _, item := range batch {
			mid2 := strings.TrimSpace(toStr(item["model_definition_id"]))
			if mid2 != mid {
				continue
			}
			data, _ := item["data"].(map[string]any)
			if data == nil {
				continue
			}
			for fname := range valsByField {
				v := data[fname]
				if v != nil && v != "" {
					valsByField[fname] = append(valsByField[fname], fmt.Sprint(v))
				}
			}
		}

		var orConds []string
		args := []any{model.ID}
		for fname, vals := range valsByField {
			if len(vals) == 0 {
				continue
			}
			args = append(args, fname, pq.Array(vals))
			orConds = append(orConds, fmt.Sprintf(`(data->>$%d = ANY($%d))`, len(args)-1, len(args)))
		}
		index := make(map[string]string)
		if len(orConds) > 0 {
			query := fmt.Sprintf(`SELECT id, data FROM %s WHERE model_definition_id=$1 AND (%s)`, tableName, strings.Join(orConds, " OR "))
			rows, err := tx.QueryContext(ctx, query, args...)
			if err == nil {
				for rows.Next() {
					var id string
					var data json.RawMessage
					if rows.Scan(&id, &data) == nil {
						pairs := collectUniquePairs(fields, parseInstanceData(data))
						if len(pairs) == 0 {
							continue
						}
						index[uniqueCompositeKey(pairs)] = id
						cache.exData[tableName+"_"+id] = data
					}
				}
				rows.Close()
			}
		}
		cache.existing[tableName] = index
	}
}

// prepareInstanceWithCache 准备一条待落库的实例数据：规范化、解析关联、判定是新增还是更新。
// plan 非 nil 时启用导入上下文：Excel「实例ID」锚点（新数据沿用原 ID、同 ID 已存在则更新）、
// 以及多文件导入的关联延迟回填（关联值暂时匹配不到不判整行失败）。
func prepareInstanceWithCache(ctx context.Context, tx *sql.Tx, userID, username string, body map[string]any, cache *batchCache, plan *instanceImportPlan) (*preparedItem, error) {
	modelDefID := strings.TrimSpace(toStr(body["model_definition_id"]))
	if modelDefID == "" {
		return nil, fmt.Errorf("模型定义不能为空")
	}

	model, ok := cache.models[modelDefID]
	if !ok {
		var err error
		model, err = getModelSettingByIDTx(ctx, tx, modelDefID)
		if err != nil {
			return nil, fmt.Errorf("模型不存在")
		}
		cache.models[modelDefID] = model
	}
	fields := parseFields(model.Fields)

	rawData, ok := body["data"]
	if !ok {
		return nil, fmt.Errorf("数据不能为空")
	}
	dataMap, ok := rawData.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("数据格式错误")
	}

	normalized, errs := normalizeInstanceData(dataMap, fields, username, true)
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(errs, "；"))
	}

	// 报错时带上本条数据的唯一/必填字段值，便于定位是 Excel 中的哪条数据
	identLabel := instanceIdentityLabel(fields, normalized)
	withIdent := func(msg string) string {
		if identLabel == "" {
			return msg
		}
		return fmt.Sprintf("【本条数据：%s】%s", identLabel, msg)
	}

	// 文件携带「实例ID」列时以它为锚点：同一环境重复导入命中同一行（更新），
	// 其它模型里指向该 ID 的关联值也因此能对上。
	sourceID := extractSourceInstanceID(dataMap)

	var myPendings []*pendingRelation
	soft := plan != nil && plan.softRelations
	if relErrs := resolveRelationValuesWithPlan(ctx, tx, userID, fields, normalized, soft, &myPendings); len(relErrs) > 0 {
		return nil, fmt.Errorf("%s", withIdent(strings.Join(relErrs, "；")))
	}

	tableName := GetPerInstanceTableName(model)
	if !cache.tables[tableName] {
		if err := ensurePerInstanceTableTx(ctx, tx, tableName); err != nil {
			return nil, err
		}
		cache.tables[tableName] = true
	}

	var existingID string
	if plan != nil && sourceID != "" {
		existingID = existingIDBySourceID(ctx, tx, tableName, sourceID, model.ID)
	}
	if existingID == "" {
		if pairs := collectUniquePairs(fields, normalized); len(pairs) > 0 {
			if m, ok := cache.existing[tableName]; ok {
				if id, found := m[uniqueCompositeKey(pairs)]; found {
					existingID = id
				}
			}
		}
	}

	p := &preparedItem{
		model:      model,
		fields:     fields,
		data:       normalized,
		existingID: existingID,
		userID:     userID,
		username:   username,
	}

	if existingID != "" {
		var existingDataRaw json.RawMessage
		key := tableName + "_" + existingID
		if cached, ok := cache.exData[key]; ok {
			existingDataRaw = cached
		} else {
			if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT data FROM %s WHERE id=$1`, tableName), existingID).Scan(&existingDataRaw); err != nil {
				return nil, fmt.Errorf("查询已有数据失败：%v", err)
			}
			cache.exData[key] = existingDataRaw
		}
		existingData := parseInstanceData(existingDataRaw)

		reNormalized, errs := normalizeInstanceData(dataMap, fields, username, false)
		if len(errs) > 0 {
			return nil, fmt.Errorf("%s", strings.Join(errs, "；"))
		}
		// 更新分支以合并后的数据为准，前面那次解析的待回填项不再需要
		myPendings = nil
		if relErrs := resolveRelationValuesWithPlan(ctx, tx, userID, fields, reNormalized, soft, &myPendings); len(relErrs) > 0 {
			return nil, fmt.Errorf("%s", withIdent(strings.Join(relErrs, "；")))
		}

		merged := make(map[string]any)
		for k, v := range existingData {
			merged[k] = v
		}
		for k, v := range reNormalized {
			if _, sent := dataMap[k]; sent || IsSystemField(k) {
				merged[k] = v
			}
		}
		// 数据状态为系统字段：批量导入命中已有记录并更新时，视为人工导入确认的数据，统一重新标记为“有效”。
		merged["status"] = true
		// 独占约束以合并后的数据为准，并排除自身（existingID），避免更新记录与自己的旧关联冲突。
		if consErrs := validateOneToOneConstraints(ctx, tx, userID, fields, merged, existingID, model.ID, model.ModelID, model.Name); len(consErrs) > 0 {
			return nil, fmt.Errorf("%s", withIdent(strings.Join(consErrs, "；")))
		}
		p.data = merged
		p.dataJSON, _ = json.Marshal(merged)
		p.existingJSON = existingDataRaw
	} else {
		p.id = uuid.New().String()
		// 沿用文件里的实例 ID（合法且未被占用时），使跨文件、跨环境的关联值保持可解析
		if plan != nil && sourceID != "" && plan.claimID(ctx, tx, tableName, sourceID) {
			p.id = sourceID
		}
		// 新增记录：独占约束（一对一/一对多目标不得已被其他存活记录占用）。
		if consErrs := validateOneToOneConstraints(ctx, tx, userID, fields, normalized, "", model.ID, model.ModelID, model.Name); len(consErrs) > 0 {
			return nil, fmt.Errorf("%s", withIdent(strings.Join(consErrs, "；")))
		}
		p.dataJSON, _ = json.Marshal(normalized)
	}

	if plan != nil {
		plan.register(p, sourceID)
		for _, pr := range myPendings {
			pr.item = p
		}
		plan.pendings = append(plan.pendings, myPendings...)
	}

	return p, nil
}

func batchInsertInstances(ctx context.Context, tx *sql.Tx, items []*preparedItem) error {
	if len(items) == 0 {
		return nil
	}

	// 按 tableName 分组，同表一批 INSERT
	groups := make(map[string][]*preparedItem)
	for _, p := range items {
		tn := GetPerInstanceTableName(p.model)
		groups[tn] = append(groups[tn], p)
	}

	for tn, group := range groups {
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf(`INSERT INTO %s (id, user_id, model_definition_id, data) VALUES `, tn))
		args := make([]any, 0, len(group)*4)
		for i, p := range group {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(fmt.Sprintf("($%d, $%d, $%d, $%d)", i*4+1, i*4+2, i*4+3, i*4+4))
			args = append(args, p.id, p.userID, group[0].model.ID, p.dataJSON)
		}
		if _, err := tx.ExecContext(ctx, sb.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

func batchInsertIndex(ctx context.Context, tx *sql.Tx, items []*preparedItem) error {
	if len(items) == 0 {
		return nil
	}

	var sb strings.Builder
	sb.WriteString(`INSERT INTO model_instance_index (id, user_id, model_definition_id) VALUES `)
	args := make([]any, 0, len(items)*3)
	for i, p := range items {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(fmt.Sprintf("($%d, $%d, $%d)", i*3+1, i*3+2, i*3+3))
		args = append(args, p.id, p.userID, p.model.ID)
	}
	sb.WriteString(` ON CONFLICT (id) DO NOTHING`)

	_, err := tx.ExecContext(ctx, sb.String(), args...)
	return err
}

func markJobFailed(jobID, errMsg string) {
	errs, _ := json.Marshal([]map[string]any{{"message": errMsg}})
	DB.ExecContext(context.Background(),
		`UPDATE async_jobs SET status='failed', payload=NULL, errors=$1, completed_at=NOW() WHERE id=$2`, errs, jobID)
}

// @Summary      获取异步任务状态
// @Description  根据ID获取异步任务状态
// @Tags         异步任务
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Job ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Router       /async-jobs/{id} [get]
func GetAsyncJobStatus(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	userID := GetUserID(r)

	var j AsyncJob
	var errorsRaw sql.NullString
	var completedAt sql.NullString
	err := DB.QueryRowContext(r.Context(), `
		SELECT id, user_id, username, type, status, model_id, total_count, success_count, fail_count, errors,
		       to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'),
		       CASE WHEN completed_at IS NOT NULL THEN to_char(completed_at, 'YYYY-MM-DD HH24:MI:SS') ELSE NULL END
		FROM async_jobs WHERE id=$1 AND user_id=$2
	`, id, userID).Scan(&j.ID, &j.UserID, &j.Username, &j.Type, &j.Status,
		&j.ModelID, &j.TotalCount, &j.SuccessCount, &j.FailCount, &errorsRaw,
		&j.CreatedAt, &completedAt)
	if err != nil {
		JsonError(w, "任务不存在", 404)
		return
	}
	if errorsRaw.Valid {
		j.Errors = json.RawMessage(errorsRaw.String)
	}
	if completedAt.Valid {
		j.CompletedAt = &completedAt.String
	}
	// 合规检查任务的失败结论不在 errors 里（历史版本写的是空数组），
	// 明细只存在 data_compliance_check_results，详情弹窗必须带上明细才看得见发生了什么。
	if j.Type == "data_compliance_check" {
		j.ComplianceResults, j.ComplianceSummary = loadComplianceResults(r.Context(), j.ID, 200)
	}

	JsonOK(w, j)
}

// @Summary      获取异步任务列表
// @Description  分页获取所有异步任务
// @Tags         异步任务
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any  "items: []AsyncJob"
// @Router       /async-jobs [get]
func ListAsyncJobs(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 10
	}

	var total int
	DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM async_jobs`).Scan(&total)

	offset := (page - 1) * pageSize
	rows, err := DB.QueryContext(r.Context(), `
		SELECT j.id, j.user_id, j.username, j.type, j.status, j.model_id, j.total_count, j.success_count, j.fail_count, j.errors,
		       to_char(j.created_at, 'YYYY-MM-DD HH24:MI:SS'),
		       CASE WHEN j.completed_at IS NOT NULL THEN to_char(j.completed_at, 'YYYY-MM-DD HH24:MI:SS') ELSE NULL END,
		       COALESCE(ms.name, '')
		FROM async_jobs j
		LEFT JOIN LATERAL (
			SELECT m.name FROM model_settings m
			WHERE m.id = j.model_id OR m.model_id = j.model_id
			LIMIT 1
		) ms ON true
		ORDER BY j.created_at DESC LIMIT $1 OFFSET $2
	`, pageSize, offset)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	records := make([]AsyncJob, 0)
	for rows.Next() {
		var j AsyncJob
		var errorsRaw sql.NullString
		var completedAt sql.NullString
		if err := rows.Scan(&j.ID, &j.UserID, &j.Username, &j.Type, &j.Status,
			&j.ModelID, &j.TotalCount, &j.SuccessCount, &j.FailCount, &errorsRaw,
			&j.CreatedAt, &completedAt, &j.ModelName); err != nil {
			continue
		}
		if errorsRaw.Valid {
			j.Errors = json.RawMessage(errorsRaw.String)
		}
		if completedAt.Valid {
			j.CompletedAt = &completedAt.String
		}
		records = append(records, j)
	}

	totalPages := (total + pageSize - 1) / pageSize
	JsonOK(w, map[string]any{
		"records":     records,
		"total":       total,
		"page":        page,
		"page_size":   pageSize,
		"total_pages": totalPages,
	})
}

const createAsyncJobsTableSQL = `
CREATE TABLE IF NOT EXISTS async_jobs (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    username TEXT NOT NULL DEFAULT '',
    type TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    model_id TEXT DEFAULT '',
    payload JSONB,
    total_count INTEGER DEFAULT 0,
    success_count INTEGER DEFAULT 0,
    fail_count INTEGER DEFAULT 0,
    errors JSONB DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_async_jobs_status ON async_jobs(status);
`

func AsyncJobsTableDDL() []string {
	return strings.Split(createAsyncJobsTableSQL, ";")
}

func MigrateAsyncJobs() {
	_, err := DB.Exec(`ALTER TABLE async_jobs ADD COLUMN IF NOT EXISTS model_id TEXT DEFAULT ''`)
	if err != nil {
		log.Printf("[async-jobs] migrate model_id: %v", err)
	}
	// started_at：认领时写入，僵尸作业回收靠它判断「这条 processing 已经多久没动静」
	if _, err := DB.Exec(`ALTER TABLE async_jobs ADD COLUMN IF NOT EXISTS started_at TIMESTAMPTZ`); err != nil {
		log.Printf("[async-jobs] migrate started_at: %v", err)
	}
}
