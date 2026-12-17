package inspection

import (
	"database/sql"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"cmdb-server/handlers"
	"cmdb-server/scheduler"
)

func jsonResult(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

func jsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// RegisterRoutes registers the inspection center routes natively on the
// /api subrouter, guarded by handlers.WithPermission (cmdb-server convention).
func RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/inspection/tasks", handlers.WithPermission(listTasks, "inspection-center:read")).Methods("GET")
	api.HandleFunc("/inspection/tasks", handlers.WithPermission(createTask, "inspection-center:create-strategy")).Methods("POST")
	api.HandleFunc("/inspection/tasks/{id}", handlers.WithPermission(getTask, "inspection-center:read")).Methods("GET")
	api.HandleFunc("/inspection/tasks/{id}", handlers.WithPermission(updateTask, "inspection-center:update")).Methods("PUT")
	api.HandleFunc("/inspection/tasks/{id}", handlers.WithPermission(deleteTask, "inspection-center:delete")).Methods("DELETE")
	api.HandleFunc("/inspection/tasks/{id}/run", handlers.WithPermission(runTask, "inspection-center:execute")).Methods("POST")
	api.HandleFunc("/inspection/tasks/{id}/toggle", handlers.WithPermission(toggleTask, "inspection-center:schedule")).Methods("POST")
	api.HandleFunc("/inspection/results", handlers.WithPermission(listResults, "inspection-center:read")).Methods("GET")
	api.HandleFunc("/inspection/results/{id}/analyze", handlers.WithPermission(analyzeResult, "inspection-center:analyze")).Methods("POST")
	api.HandleFunc("/inspection/results/{id}/suggest", handlers.WithPermission(suggestFix, "inspection-center:suggest")).Methods("POST")

	// Template routes
	api.HandleFunc("/inspection/templates", handlers.WithPermission(listTemplates, "inspection-center:view-template")).Methods("GET")
	api.HandleFunc("/inspection/templates", handlers.WithPermission(createTemplate, "inspection-center:create-template")).Methods("POST")
	api.HandleFunc("/inspection/templates/{id}", handlers.WithPermission(updateTemplate, "inspection-center:save-template")).Methods("PUT")
	api.HandleFunc("/inspection/templates/{id}", handlers.WithPermission(deleteTemplate, "inspection-center:delete-template")).Methods("DELETE")

	// Report template routes
	api.HandleFunc("/inspection/report-templates", handlers.WithPermission(listReportTemplates, "inspection-center:read")).Methods("GET")
	api.HandleFunc("/inspection/report-templates", handlers.WithPermission(createReportTemplate, "inspection-center:save-template")).Methods("POST")
	api.HandleFunc("/inspection/report-templates/{id}", handlers.WithPermission(updateReportTemplate, "inspection-center:save-template")).Methods("PUT")
	api.HandleFunc("/inspection/report-templates/{id}", handlers.WithPermission(deleteReportTemplate, "inspection-center:save-template")).Methods("DELETE")
	api.HandleFunc("/inspection/report-templates/render", handlers.WithPermission(renderReport, "inspection-center:download-report")).Methods("POST")

	// Periodic records
	api.HandleFunc("/inspection/periodic-records", handlers.WithPermission(listPeriodicRecords, "inspection-center:read")).Methods("GET")

	// Asset discovery
	api.HandleFunc("/inspection/asset-finds", handlers.WithPermission(listAssetFinds, "inspection-center:read")).Methods("GET")
	api.HandleFunc("/inspection/asset-finds", handlers.WithPermission(createAssetFind, "inspection-center:create-strategy")).Methods("POST")
	api.HandleFunc("/inspection/asset-finds/{id}", handlers.WithPermission(getAssetFind, "inspection-center:read")).Methods("GET")
	api.HandleFunc("/inspection/asset-finds/{id}", handlers.WithPermission(updateAssetFind, "inspection-center:update")).Methods("PUT")
	api.HandleFunc("/inspection/asset-finds/{id}", handlers.WithPermission(deleteAssetFind, "inspection-center:delete")).Methods("DELETE")
	api.HandleFunc("/inspection/asset-finds/{id}/run", handlers.WithPermission(runAssetFind, "asset-discovery:execute")).Methods("POST")
	api.HandleFunc("/inspection/asset-finds/{id}/records", handlers.WithPermission(listAssetFindRecords, "inspection-center:read")).Methods("GET")
	api.HandleFunc("/inspection/asset-finds/auto-recognize", handlers.WithPermission(autoRecognizeFields, "inspection-center:create-strategy")).Methods("POST")
	api.HandleFunc("/inspection/scripts", handlers.WithPermission(listScriptsProxy, "inspection-center:read")).Methods("GET")
	api.HandleFunc("/inspection/asset-discovery-records", handlers.WithPermission(listAssetDiscoveryRecords, "inspection-center:read")).Methods("GET")

	// Suite store
	api.HandleFunc("/inspection/tools", handlers.WithPermission(listTools, "inspection-center:view-template")).Methods("GET")
	api.HandleFunc("/inspection/tools/{toolType}/script", handlers.WithPermission(getToolScript, "inspection-center:view-template")).Methods("GET")
	api.HandleFunc("/inspection/tools/{toolType}/script", handlers.WithPermission(updateToolScript, "inspection-center:configure-suite")).Methods("PUT")
	api.HandleFunc("/inspection/suites", handlers.WithPermission(listSuites, "inspection-center:read")).Methods("GET")
	api.HandleFunc("/inspection/suites", handlers.WithPermission(createSuite, "inspection-center:configure-suite")).Methods("POST")
	api.HandleFunc("/inspection/suites/{id}", handlers.WithPermission(updateSuite, "inspection-center:edit-suite")).Methods("PUT")
	api.HandleFunc("/inspection/suites/{id}", handlers.WithPermission(deleteSuite, "inspection-center:delete-suite")).Methods("DELETE")
}

// SendReportNotification is a callback set by the main package to send
// inspection report notifications after a task run completes.
var SendReportNotification func(taskID string, status string)

// syncToCMDBRedis 将任务同步到 Redis 调度器。inspection 与调度器同进程，
// 直接调用 scheduler 包函数（历史上这里是 HTTP 自调 /api/redis/sync-task，
// 该接口现已被内部令牌保护，仅供外部服务显式启用后使用）。
func syncToCMDBRedis(prefix, taskID string, nextRunAtUnix int64, shardID int) {
	nextRunAt := time.Unix(nextRunAtUnix, 0)
	switch prefix {
	case "inspection":
		scheduler.SyncInspectionToRedis(taskID, nextRunAt, shardID, 0)
	case "asset-discovery":
		scheduler.SyncAssetToRedis(taskID, nextRunAt, shardID, 0)
	default:
		scheduler.SyncTaskToRedis(taskID, nextRunAt, shardID, 0)
	}
}

func removeFromCMDBRedis(prefix, taskID string, shardID int) {
	switch prefix {
	case "inspection":
		scheduler.RemoveInspectionFromRedis(taskID, shardID)
	case "asset-discovery":
		scheduler.RemoveAssetFromRedis(taskID, shardID)
	default:
		scheduler.RemoveTaskFromRedis(taskID, shardID)
	}
}

// @Summary      获取检查任务列表
// @Description  分页获取检查任务列表
// @Tags         检查任务
// @Accept       json
// @Produce      json
// @Param        page      query  int  false  "页码"
// @Param        per_page  query  int  false  "每页数量"
// @Param        q         query  string  false  "搜索关键词"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection/tasks [get]
func listTasks(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if perPage < 1 {
		perPage = 20
	}
	q := r.URL.Query().Get("q")

	var total int
	countQuery := `SELECT COUNT(*) FROM inspection_tasks`
	if q != "" {
		countQuery += ` WHERE name ILIKE '%' || $1 || '%' OR target_type ILIKE '%' || $1 || '%'`
	}
	if q != "" {
		db.QueryRow(countQuery, q).Scan(&total)
	} else {
		db.QueryRow(countQuery).Scan(&total)
	}
	totalPages := int(math.Ceil(float64(total) / float64(perPage)))
	if totalPages < 1 {
		totalPages = 1
	}
	offset := (page - 1) * perPage

	var rows *sql.Rows
	var err error
	if q != "" {
		rows, err = db.Query(
			`SELECT id, name, target_type, targets, config, schedule, status, report_template_id, COALESCE(notify_channels,'[]'), created_by, created_at, updated_at, COALESCE(enabled,true), next_run_at, COALESCE(shard_id,0) FROM inspection_tasks WHERE name ILIKE '%' || $1 || '%' OR target_type ILIKE '%' || $1 || '%' ORDER BY created_at DESC LIMIT $2 OFFSET $3`,
			q, perPage, offset,
		)
	} else {
		rows, err = db.Query(
			`SELECT id, name, target_type, targets, config, schedule, status, report_template_id, COALESCE(notify_channels,'[]'), created_by, created_at, updated_at, COALESCE(enabled,true), next_run_at, COALESCE(shard_id,0) FROM inspection_tasks ORDER BY created_at DESC LIMIT $1 OFFSET $2`,
			perPage, offset,
		)
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []InspectionTask
	for rows.Next() {
		var t InspectionTask
		var createdAt, updatedAt time.Time
		var notifyChannelsStr string
		var nextRunAt sql.NullTime
		if err := rows.Scan(&t.ID, &t.Name, &t.TargetType, &t.Targets, &t.Config, &t.Schedule, &t.Status, &t.ReportTemplateID, &notifyChannelsStr, &t.CreatedBy, &createdAt, &updatedAt, &t.Enabled, &nextRunAt, &t.ShardID); err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		json.Unmarshal([]byte(notifyChannelsStr), &t.NotifyChannels)
		if t.NotifyChannels == nil {
			t.NotifyChannels = []string{}
		}
		t.CreatedAt = createdAt.Format("2006-01-02 15:04:05")
		t.UpdatedAt = updatedAt.Format("2006-01-02 15:04:05")
		if nextRunAt.Valid {
			t.NextRunAt = nextRunAt.Time.Format("2006-01-02 15:04:05")
		}
		items = append(items, t)
	}
	jsonResult(w, map[string]interface{}{
		"items": items,
		"total": total,
		"pages": totalPages,
		"page":  page,
	})
}

// clampShard 将分片编号规整到合法区间 [0,127]。
func clampShard(id int) int {
	if id < 0 {
		return 0
	}
	if id > 127 {
		return 127
	}
	return id
}

// parseNotifyChannelsFromConfig extracts notify_configs and report_template_id
// from the config JSON string, which is how the frontend sends them.
func parseNotifyChannelsFromConfig(configStr string) (reportTemplateID string, notifyChannels []string) {
	if configStr == "" || configStr == "{}" {
		return "", nil
	}
	var cfg struct {
		ReportTemplateID string   `json:"report_template_id"`
		NotifyConfigs    []string `json:"notify_configs"`
	}
	if err := json.Unmarshal([]byte(configStr), &cfg); err != nil {
		return "", nil
	}
	return cfg.ReportTemplateID, cfg.NotifyConfigs
}

// @Summary      创建检查任务
// @Description  创建一条新的检查任务
// @Tags         检查任务
// @Accept       json
// @Produce      json
// @Param        body  body  InspectionTask  true  "检查任务"
// @Success      200  {object}  InspectionTask
// @Failure      500  {object}  map[string]string
// @Router       /inspection/tasks [post]
func createTask(w http.ResponseWriter, r *http.Request) {
	var t InspectionTask
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		jsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if t.Name == "" || t.TargetType == "" {
		jsonError(w, "name and target_type required", 400)
		return
	}
	if t.Targets == "" {
		t.Targets = "[]"
	}
	if t.Config == "" {
		t.Config = "{}"
	}
	if t.Schedule == "" {
		t.Schedule = "manual"
	}

	// extract notify_channels and report_template_id from config JSON (frontend sends them embedded)
	cfgReportTemplateID, cfgNotifyChannels := parseNotifyChannelsFromConfig(t.Config)
	if t.ReportTemplateID == "" {
		t.ReportTemplateID = cfgReportTemplateID
	}
	if len(t.NotifyChannels) == 0 && len(cfgNotifyChannels) > 0 {
		t.NotifyChannels = cfgNotifyChannels
	}
	if t.NotifyChannels == nil {
		t.NotifyChannels = []string{}
	}
	t.ID = uuid.New().String()
	t.Status = "pending"
	if t.Enabled == nil {
		defTrue := true
		t.Enabled = &defTrue
	}

	notifyChannelsJSON, _ := json.Marshal(t.NotifyChannels)

	t.ShardID = clampShard(t.ShardID)

	var nextRunAt interface{}
	if t.Schedule != "" && t.Schedule != "manual" {
		if t.Enabled != nil && *t.Enabled {
			nxt := ComputeNextRun(t.Schedule)
			if nxt != nil {
				nextRunAt = *nxt
				t.NextRunAt = nxt.Format("2006-01-02 15:04:05")
			}
		}
	}

	_, err := db.Exec(
		`INSERT INTO inspection_tasks (id, name, target_type, targets, config, schedule, status, report_template_id, notify_channels, created_by, enabled, next_run_at, shard_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		t.ID, t.Name, t.TargetType, t.Targets, t.Config, t.Schedule, t.Status, t.ReportTemplateID, string(notifyChannelsJSON), t.CreatedBy, *t.Enabled, nextRunAt, t.ShardID,
	)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	t.CreatedAt = nowStr()
	t.UpdatedAt = nowStr()
	jsonResult(w, t)

	if t.Schedule != "" && t.Schedule != "manual" && t.Enabled != nil && *t.Enabled {
		if nxt := ComputeNextRun(t.Schedule); nxt != nil {
			safeGo("inspection-redis-sync", func() { syncToCMDBRedis("inspection", t.ID, nxt.Unix(), t.ShardID) })
		}
	}
}

// @Summary      更新检查任务
// @Description  更新一条检查任务
// @Tags         检查任务
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "任务ID"
// @Param        body  body  InspectionTask  true  "检查任务"
// @Success      200  {object}  InspectionTask
// @Failure      500  {object}  map[string]string
// @Router       /inspection/tasks/{id} [put]
func updateTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var t InspectionTask
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		jsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if t.Name == "" || t.TargetType == "" {
		jsonError(w, "name and target_type required", 400)
		return
	}
	if t.Targets == "" {
		t.Targets = "[]"
	}
	if t.Config == "" {
		t.Config = "{}"
	}
	if t.Schedule == "" {
		t.Schedule = "manual"
	}

	// extract notify_channels and report_template_id from config JSON (frontend sends them embedded)
	cfgReportTemplateID, cfgNotifyChannels := parseNotifyChannelsFromConfig(t.Config)
	if t.ReportTemplateID == "" {
		t.ReportTemplateID = cfgReportTemplateID
	}
	if len(t.NotifyChannels) == 0 && len(cfgNotifyChannels) > 0 {
		t.NotifyChannels = cfgNotifyChannels
	}
	if t.NotifyChannels == nil {
		t.NotifyChannels = []string{}
	}

	notifyChannelsJSON, _ := json.Marshal(t.NotifyChannels)

	if t.Enabled == nil {
		defTrue := true
		t.Enabled = &defTrue
	}
	t.ShardID = clampShard(t.ShardID)

	var nextRunAt interface{}
	if t.Schedule != "" && t.Schedule != "manual" && *t.Enabled {
		nxt := ComputeNextRun(t.Schedule)
		if nxt != nil {
			nextRunAt = *nxt
		}
	}

	_, err := db.Exec(
		`UPDATE inspection_tasks SET name=$1, target_type=$2, targets=$3, config=$4, schedule=$5, report_template_id=$6, notify_channels=$7, enabled=$8, next_run_at=$9, shard_id=$10, updated_at=NOW() WHERE id=$11`,
		t.Name, t.TargetType, t.Targets, t.Config, t.Schedule, t.ReportTemplateID, string(notifyChannelsJSON), *t.Enabled, nextRunAt, t.ShardID, id,
	)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// re-fetch to return fresh data
	var createdAt, updatedAt time.Time
	var notifyChannelsStr string
	var nextRunAtTime sql.NullTime
	err = db.QueryRow(
		`SELECT id, name, target_type, targets, config, schedule, status, report_template_id, COALESCE(notify_channels,'[]'), created_by, created_at, updated_at, COALESCE(enabled,true), next_run_at, COALESCE(shard_id,0) FROM inspection_tasks WHERE id = $1`, id,
	).Scan(&t.ID, &t.Name, &t.TargetType, &t.Targets, &t.Config, &t.Schedule, &t.Status, &t.ReportTemplateID, &notifyChannelsStr, &t.CreatedBy, &createdAt, &updatedAt, &t.Enabled, &nextRunAtTime, &t.ShardID)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	json.Unmarshal([]byte(notifyChannelsStr), &t.NotifyChannels)
	if t.NotifyChannels == nil {
		t.NotifyChannels = []string{}
	}
	t.CreatedAt = createdAt.Format("2006-01-02 15:04:05")
	t.UpdatedAt = updatedAt.Format("2006-01-02 15:04:05")
	if nextRunAtTime.Valid {
		t.NextRunAt = nextRunAtTime.Time.Format("2006-01-02 15:04:05")
	}
	jsonResult(w, t)

	if t.Schedule != "" && t.Schedule != "manual" && t.Enabled != nil && *t.Enabled {
		if nxt := ComputeNextRun(t.Schedule); nxt != nil {
			safeGo("inspection-redis-sync", func() { syncToCMDBRedis("inspection", id, nxt.Unix(), t.ShardID) })
		}
	} else {
		safeGo("inspection-redis-sync", func() { removeFromCMDBRedis("inspection", id, t.ShardID) })
	}
}

// @Summary      获取检查任务详情
// @Description  根据任务ID获取检查任务及运行结果
// @Tags         检查任务
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "任务ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/tasks/{id} [get]
func getTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var t InspectionTask
	var createdAt, updatedAt time.Time
	var notifyChannelsStr string
	var nextRunAt sql.NullTime
	err := db.QueryRow(
		`SELECT id, name, target_type, targets, config, schedule, status, report_template_id, COALESCE(notify_channels,'[]'), created_by, created_at, updated_at, COALESCE(enabled,true), next_run_at, COALESCE(shard_id,0) FROM inspection_tasks WHERE id = $1`, id,
	).Scan(&t.ID, &t.Name, &t.TargetType, &t.Targets, &t.Config, &t.Schedule, &t.Status, &t.ReportTemplateID, &notifyChannelsStr, &t.CreatedBy, &createdAt, &updatedAt, &t.Enabled, &nextRunAt, &t.ShardID)
	if err == sql.ErrNoRows {
		jsonError(w, "not found", 404)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	json.Unmarshal([]byte(notifyChannelsStr), &t.NotifyChannels)
	if t.NotifyChannels == nil {
		t.NotifyChannels = []string{}
	}
	t.CreatedAt = createdAt.Format("2006-01-02 15:04:05")
	t.UpdatedAt = updatedAt.Format("2006-01-02 15:04:05")
	if nextRunAt.Valid {
		t.NextRunAt = nextRunAt.Time.Format("2006-01-02 15:04:05")
	}

	rows, err := db.Query(`SELECT id, task_id, run_id, target, status, output, error_msg, executed_by, ai_analysis, ai_suggestion, created_at FROM inspection_results WHERE task_id = $1 ORDER BY created_at DESC`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var results []InspectionResult
	for rows.Next() {
		var res InspectionResult
		var ca time.Time
		if err := rows.Scan(&res.ID, &res.TaskID, &res.RunID, &res.Target, &res.Status, &res.Output, &res.ErrorMsg, &res.ExecutedBy, &res.AiAnalysis, &res.AiSuggestion, &ca); err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		redactInspectionResult(&res)
		res.CreatedAt = ca.Format("2006-01-02 15:04:05")
		results = append(results, res)
	}

	// group results by run_id
	runMap := make(map[string][]InspectionResult)
	var runOrder []string
	for _, r := range results {
		if _, ok := runMap[r.RunID]; !ok {
			runOrder = append(runOrder, r.RunID)
		}
		runMap[r.RunID] = append(runMap[r.RunID], r)
	}
	var runs []map[string]interface{}
	for _, rid := range runOrder {
		runs = append(runs, map[string]interface{}{
			"run_id":  rid,
			"results": runMap[rid],
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"task": t,
		"runs": runs,
	})
}

// @Summary      删除检查任务
// @Description  根据任务ID删除检查任务
// @Tags         检查任务
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "任务ID"
// @Success      200  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/tasks/{id} [delete]
func deleteTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var shardID int
	db.QueryRow(`SELECT COALESCE(shard_id,0) FROM inspection_tasks WHERE id = $1`, id).Scan(&shardID)
	_, err := db.Exec(`DELETE FROM inspection_tasks WHERE id = $1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]string{"message": "deleted"})
	safeGo("inspection-redis-sync", func() { removeFromCMDBRedis("inspection", id, shardID) })
}

// @Summary      执行检查任务
// @Description  立即触发执行一条检查任务
// @Tags         检查任务
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "任务ID"
// @Param        body  body  map[string]any  false  "请求体"
// @Success      200  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/tasks/{id}/run [post]
func runTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	lockKey := "inspection_task_" + id
	locked, err := tryLock(lockKey)
	if err != nil {
		jsonError(w, "获取锁失败: "+err.Error(), 500)
		return
	}
	if !locked {
		jsonError(w, "task is being executed by another instance", 409)
		return
	}
	defer unlock(lockKey)

	var t InspectionTask
	var createdAt, updatedAt time.Time
	var notifyChannelsStr string
	var nextRunAt sql.NullTime
	err = db.QueryRow(
		`SELECT id, name, target_type, targets, config, schedule, status, report_template_id, COALESCE(notify_channels,'[]'), created_by, created_at, updated_at, COALESCE(enabled,true), next_run_at FROM inspection_tasks WHERE id = $1`, id,
	).Scan(&t.ID, &t.Name, &t.TargetType, &t.Targets, &t.Config, &t.Schedule, &t.Status, &t.ReportTemplateID, &notifyChannelsStr, &t.CreatedBy, &createdAt, &updatedAt, &t.Enabled, &nextRunAt)
	if err == sql.ErrNoRows {
		jsonError(w, "not found", 404)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	json.Unmarshal([]byte(notifyChannelsStr), &t.NotifyChannels)
	if t.NotifyChannels == nil {
		t.NotifyChannels = []string{}
	}

	if t.Status == "running" {
		jsonError(w, "task is already running", 409)
		return
	}

	// read executed_by from request body
	var body struct {
		ExecutedBy string `json:"executed_by"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	db.Exec(`UPDATE inspection_tasks SET status = 'running', updated_at = NOW() WHERE id = $1`, id)

	runID := uuid.New().String()
	jsonResult(w, map[string]string{"message": "task started", "task_id": id, "run_id": runID})

	safeGo("inspection-manual-run", func() {
		results := RunInspection(t, runID, body.ExecutedBy)

		for _, res := range results {
			_, err := db.Exec(
				`INSERT INTO inspection_results (id, task_id, run_id, target, status, output, error_msg, executed_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
				res.ID, res.TaskID, res.RunID, res.Target, res.Status, handlers.RedactPasswordPlaintexts(res.Output), handlers.RedactPasswordPlaintexts(res.ErrorMsg), res.ExecutedBy,
			)
			if err != nil {
				log.Printf("[Inspection] save result: %v", err)
			}
		}

		overallStatus := "completed"
		for _, res := range results {
			if res.Status == "failed" {
				overallStatus = "failed"
				break
			}
		}
		db.Exec(`UPDATE inspection_tasks SET status = $1, updated_at = NOW() WHERE id = $2`, overallStatus, id)
		log.Printf("[Inspection] task %s finished with status %s (%d targets)", id, overallStatus, len(results))

		if SendReportNotification != nil {
			SendReportNotification(id, overallStatus)
		}
	})

}

// @Summary      获取检查结果列表
// @Description  获取检查结果列表，可按任务ID过滤
// @Tags         检查结果
// @Accept       json
// @Produce      json
// @Param        task_id  query  string  false  "任务ID"
// @Success      200  {array}  InspectionResult
// @Failure      500  {object}  map[string]string
// @Router       /inspection/results [get]
func listResults(w http.ResponseWriter, r *http.Request) {
	taskID := r.URL.Query().Get("task_id")

	var rows *sql.Rows
	var err error
	if taskID != "" {
		rows, err = db.Query(`SELECT id, task_id, run_id, target, status, output, error_msg, executed_by, ai_analysis, ai_suggestion, created_at FROM inspection_results WHERE task_id = $1 ORDER BY created_at DESC`, taskID)
	} else {
		rows, err = db.Query(`SELECT id, task_id, run_id, target, status, output, error_msg, executed_by, ai_analysis, ai_suggestion, created_at FROM inspection_results ORDER BY created_at DESC LIMIT 100`)
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []InspectionResult
	for rows.Next() {
		var res InspectionResult
		var ca time.Time
		if err := rows.Scan(&res.ID, &res.TaskID, &res.RunID, &res.Target, &res.Status, &res.Output, &res.ErrorMsg, &res.ExecutedBy, &res.AiAnalysis, &res.AiSuggestion, &ca); err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		redactInspectionResult(&res)
		res.CreatedAt = ca.Format("2006-01-02 15:04:05")
		items = append(items, res)
	}
	jsonResult(w, items)
}

// @Summary      分析检查结果
// @Description  对检查结果执行AI分析
// @Tags         检查结果
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "结果ID"
// @Success      200  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/results/{id}/analyze [post]
func analyzeResult(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var res InspectionResult
	var ca time.Time
	err := db.QueryRow(
		`SELECT id, task_id, run_id, target, status, output, error_msg, executed_by, ai_analysis, ai_suggestion, created_at FROM inspection_results WHERE id = $1`, id,
	).Scan(&res.ID, &res.TaskID, &res.RunID, &res.Target, &res.Status, &res.Output, &res.ErrorMsg, &res.ExecutedBy, &res.AiAnalysis, &res.AiSuggestion, &ca)
	if err == sql.ErrNoRows {
		jsonError(w, "not found", 404)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	redactInspectionResult(&res)

	if res.AiAnalysis != "" {
		jsonResult(w, map[string]string{"analysis": res.AiAnalysis})
		return
	}

	input := "目标: " + res.Target + "\n状态: " + res.Status + "\n"
	if res.Output != "" {
		input += "输出:\n" + res.Output + "\n"
	}
	if res.ErrorMsg != "" {
		input += "错误信息:\n" + res.ErrorMsg + "\n"
	}

	analysis, err := AnalyzeResult(input)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	_, err = db.Exec(`UPDATE inspection_results SET ai_analysis = $1 WHERE id = $2`, analysis, id)
	if err != nil {
		log.Printf("[Inspection] save analysis: %v", err)
	}

	jsonResult(w, map[string]string{"analysis": analysis})
}

// @Summary      启停检查任务
// @Description  切换检查任务的启用状态
// @Tags         检查任务
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "任务ID"
// @Param        body  body  map[string]any  true  "启停请求"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection/tasks/{id}/toggle [post]
func toggleTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if body.Enabled == nil {
		jsonError(w, "enabled field required", 400)
		return
	}

	// fetch current schedule to compute next_run_at
	var schedule string
	var enabled bool
	var shardID int
	err := db.QueryRow(`SELECT schedule, COALESCE(enabled,true), COALESCE(shard_id,0) FROM inspection_tasks WHERE id = $1`, id).Scan(&schedule, &enabled, &shardID)
	if err == sql.ErrNoRows {
		jsonError(w, "not found", 404)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	var nextRunAt interface{}
	if *body.Enabled && schedule != "" && schedule != "manual" {
		nxt := ComputeNextRun(schedule)
		if nxt != nil {
			nextRunAt = *nxt
		}
	}

	_, err = db.Exec(`UPDATE inspection_tasks SET enabled = $1, next_run_at = $2, updated_at = NOW() WHERE id = $3`, *body.Enabled, nextRunAt, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	jsonResult(w, map[string]interface{}{"message": "updated", "enabled": *body.Enabled})

	if *body.Enabled && schedule != "" && schedule != "manual" {
		if nxt := ComputeNextRun(schedule); nxt != nil {
			safeGo("inspection-redis-sync", func() { syncToCMDBRedis("inspection", id, nxt.Unix(), shardID) })
		}
	} else {
		safeGo("inspection-redis-sync", func() { removeFromCMDBRedis("inspection", id, shardID) })
	}
}

// @Summary      获取周期执行记录
// @Description  分页获取检查任务周期执行记录
// @Tags         检查结果
// @Accept       json
// @Produce      json
// @Param        page      query  int  false  "页码"
// @Param        per_page  query  int  false  "每页数量"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection/periodic-records [get]
func listPeriodicRecords(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if perPage < 1 {
		perPage = 20
	}

	data, err := ListPeriodicRecords(page, perPage)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, data)
}

// @Summary      获取修复建议
// @Description  对检查结果生成AI修复建议
// @Tags         检查结果
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "结果ID"
// @Success      200  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/results/{id}/suggest [post]
func suggestFix(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var res InspectionResult
	var ca time.Time
	err := db.QueryRow(
		`SELECT id, task_id, run_id, target, status, output, error_msg, executed_by, ai_analysis, ai_suggestion, created_at FROM inspection_results WHERE id = $1`, id,
	).Scan(&res.ID, &res.TaskID, &res.RunID, &res.Target, &res.Status, &res.Output, &res.ErrorMsg, &res.ExecutedBy, &res.AiAnalysis, &res.AiSuggestion, &ca)
	if err == sql.ErrNoRows {
		jsonError(w, "not found", 404)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	redactInspectionResult(&res)

	if res.AiSuggestion != "" {
		jsonResult(w, map[string]string{"suggestion": res.AiSuggestion})
		return
	}

	input := "目标: " + res.Target + "\n状态: " + res.Status + "\n"
	if res.Output != "" {
		input += "输出:\n" + res.Output + "\n"
	}
	if res.ErrorMsg != "" {
		input += "错误信息:\n" + res.ErrorMsg + "\n"
	}

	if res.AiAnalysis != "" {
		input += "AI分析结果:\n" + res.AiAnalysis + "\n"
	}

	suggestion, err := SuggestFix(input)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	_, err = db.Exec(`UPDATE inspection_results SET ai_suggestion = $1 WHERE id = $2`, suggestion, id)
	if err != nil {
		log.Printf("[Inspection] save suggestion: %v", err)
	}

	jsonResult(w, map[string]string{"suggestion": suggestion})
}

// redactInspectionResult 对巡检结果做读取期脱敏：历史数据里可能已存在脚本回显的明文。
func redactInspectionResult(r *InspectionResult) {
	r.Output = handlers.RedactPasswordPlaintexts(r.Output)
	r.ErrorMsg = handlers.RedactPasswordPlaintexts(r.ErrorMsg)
}
