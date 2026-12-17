package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"cmdb-server/internal/agentnet"
	"cmdb-server/internal/execfg"
	"cmdb-server/internal/execproc"
	"cmdb-server/internal/scriptdeps"
	"cmdb-server/scheduler"
)

type ScheduledTask struct {
	ID              string          `json:"id"`
	UserID          string          `json:"user_id"`
	WorkflowID      string          `json:"workflow_id"`
	Name            string          `json:"name"`
	CronExpr        string          `json:"cron_expr"`
	Type            string          `json:"type"`
	ScriptID        string          `json:"script_id"`
	ScriptVersionID string          `json:"script_version_id"`
	Input           json.RawMessage `json:"input" swaggerignore:"true"`
	Enabled         bool            `json:"enabled"`
	ShardID         int             `json:"shard_id"`
	TargetHosts     []string        `json:"target_hosts"`
	ExecMode        string          `json:"exec_mode"`
	TargetAgents    []string        `json:"target_agents"`
	LastRunAt       *string         `json:"last_run_at"`
	NextRunAt       *string         `json:"next_run_at"`
	nextRunTime     time.Time       `json:"-"` // raw timestamp for Redis sync
	LastStatus      string          `json:"last_status"`
	LastError       string          `json:"last_error"`
	CreatedAt       string          `json:"created_at"`
	UpdatedAt       string          `json:"updated_at"`
	Username        string          `json:"username"`
	WorkflowName    string          `json:"workflow_name"`
	ScriptName      string          `json:"script_name"`
	ScriptType      string          `json:"script_type"`
}

type TaskExecutionRecord struct {
	ID           string          `json:"id"`
	TaskID       string          `json:"task_id"`
	Type         string          `json:"type"`
	RefName      string          `json:"ref_name"`
	Status       string          `json:"status"`
	Input        json.RawMessage `json:"input" swaggerignore:"true"`
	Output       json.RawMessage `json:"output" swaggerignore:"true"`
	NodeResults  json.RawMessage `json:"node_results" swaggerignore:"true"`
	Error        string          `json:"error"`
	StartedAt    string          `json:"started_at"`
	FinishedAt   *string         `json:"finished_at"`
	DurationMs   int             `json:"duration_ms"`
	ResourceName string          `json:"resource_name"`
	Username     string          `json:"username"`
}

// redactSecrets 对历史执行记录做读取期脱敏：
// 早期版本直接把脚本输出落库，绑定密码的明文可能已存在 task_executions 中。
func (r *TaskExecutionRecord) redactSecrets() {
	if len(r.Output) > 0 {
		r.Output = json.RawMessage(RedactPasswordPlaintexts(string(r.Output)))
	}
	if len(r.NodeResults) > 0 {
		r.NodeResults = json.RawMessage(RedactPasswordPlaintexts(string(r.NodeResults)))
	}
	r.Error = RedactPasswordPlaintexts(r.Error)
}

// ---- CRUD ----

// @Summary      查询定时任务列表
// @Description  获取当前用户的所有定时任务列表
// @Tags         任务管理
// @Produce      json
// @Param        page     query  int  false  "Page number (default 1)"
// @Param        per_page query  int  false  "Items per page (default 20, max 200)"
// @Success      200  {object}  PaginatedResponse
// @Failure      500  {object}  map[string]string
// @Router       /tasks [get]
func ListTasks(w http.ResponseWriter, r *http.Request) {
	page, perPage := ParsePagination(r)
	var total int
	err := DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM scheduled_tasks t`).Scan(&total)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	rows, err := DB.QueryContext(r.Context(),
		`SELECT t.id, t.user_id, t.workflow_id, t.name, t.cron_expr, t.type, COALESCE(t.script_id,''), COALESCE(t.script_version_id,''), t.input, t.enabled, COALESCE(t.shard_id,0), COALESCE(t.target_hosts,'[]'), COALESCE(t.exec_mode,'local'), COALESCE(t.target_agents,'[]'), t.last_run_at, t.next_run_at, t.last_status, COALESCE(t.last_error,''), t.created_at, t.updated_at,
		COALESCE(u.username,''), COALESCE(w.name,''), COALESCE(s.name,''), COALESCE(s.type,'')
		FROM scheduled_tasks t
		LEFT JOIN users u ON u.id = t.user_id
		LEFT JOIN workflows w ON w.id = t.workflow_id
		LEFT JOIN scripts s ON s.id = t.script_id
		ORDER BY t.updated_at DESC LIMIT $1 OFFSET $2`, perPage, (page-1)*perPage)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var result []ScheduledTask
	for rows.Next() {
		var t ScheduledTask
		var lastRun, nextRun sql.NullString
		var targetHostsRaw, targetAgentsRaw sql.NullString
		if err := rows.Scan(&t.ID, &t.UserID, &t.WorkflowID, &t.Name, &t.CronExpr, &t.Type, &t.ScriptID, &t.ScriptVersionID, &t.Input, &t.Enabled, &t.ShardID, &targetHostsRaw, &t.ExecMode, &targetAgentsRaw, &lastRun, &nextRun, &t.LastStatus, &t.LastError, &t.CreatedAt, &t.UpdatedAt, &t.Username, &t.WorkflowName, &t.ScriptName, &t.ScriptType); err != nil {
			continue
		}
		if lastRun.Valid {
			t.LastRunAt = &lastRun.String
		}
		if nextRun.Valid {
			t.NextRunAt = &nextRun.String
		}
		if targetHostsRaw.Valid {
			json.Unmarshal([]byte(targetHostsRaw.String), &t.TargetHosts)
		}
		if targetAgentsRaw.Valid {
			json.Unmarshal([]byte(targetAgentsRaw.String), &t.TargetAgents)
		}
		if t.TargetHosts == nil {
			t.TargetHosts = []string{}
		}
		if t.TargetAgents == nil {
			t.TargetAgents = []string{}
		}
		result = append(result, t)
	}
	if result == nil {
		result = []ScheduledTask{}
	}
	JsonPaginated(w, result, total, page, perPage)
}

// @Summary      获取定时任务详情
// @Description  根据ID获取单个定时任务详情
// @Tags         任务管理
// @Produce      json
// @Param        id   path      string  true  "Task ID"
// @Success      200  {object}  ScheduledTask
// @Failure      404  {object}  map[string]string
// @Router       /tasks/{id} [get]
func GetTask(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	t, err := loadTask(r.Context(), id, userID)
	if err != nil {
		JsonError(w, "not found", 404)
		return
	}
	JsonOK(w, t)
}

func loadTask(ctx context.Context, id, userID string) (*ScheduledTask, error) {
	var t ScheduledTask
	var lastRun, nextRun sql.NullString
	var nextRunRaw sql.NullTime
	var targetHostsRaw, targetAgentsRaw sql.NullString
	err := DB.QueryRowContext(ctx,
		`SELECT t.id, t.user_id, t.workflow_id, t.name, t.cron_expr, t.type, COALESCE(t.script_id,''), COALESCE(t.script_version_id,''), t.input, t.enabled, COALESCE(t.shard_id,0), COALESCE(t.target_hosts,'[]'), COALESCE(t.exec_mode,'local'), COALESCE(t.target_agents,'[]'), t.last_run_at, t.next_run_at, t.next_run_at, t.last_status, COALESCE(t.last_error,''), t.created_at, t.updated_at,
		COALESCE(u.username,''), COALESCE(w.name,''), COALESCE(s.name,''), COALESCE(s.type,'')
		FROM scheduled_tasks t
		LEFT JOIN users u ON u.id = t.user_id
		LEFT JOIN workflows w ON w.id = t.workflow_id
		LEFT JOIN scripts s ON s.id = t.script_id
		WHERE t.id=$1 AND t.user_id=$2`, id, userID).
		Scan(&t.ID, &t.UserID, &t.WorkflowID, &t.Name, &t.CronExpr, &t.Type, &t.ScriptID, &t.ScriptVersionID, &t.Input, &t.Enabled, &t.ShardID, &targetHostsRaw, &t.ExecMode, &targetAgentsRaw, &lastRun, &nextRun, &nextRunRaw, &t.LastStatus, &t.LastError, &t.CreatedAt, &t.UpdatedAt, &t.Username, &t.WorkflowName, &t.ScriptName, &t.ScriptType)
	if err != nil {
		return nil, err
	}
	if lastRun.Valid {
		t.LastRunAt = &lastRun.String
	}
	if nextRun.Valid {
		t.NextRunAt = &nextRun.String
	}
	if nextRunRaw.Valid {
		t.nextRunTime = nextRunRaw.Time
	}
	if targetHostsRaw.Valid {
		json.Unmarshal([]byte(targetHostsRaw.String), &t.TargetHosts)
	}
	if targetAgentsRaw.Valid {
		json.Unmarshal([]byte(targetAgentsRaw.String), &t.TargetAgents)
	}
	if t.TargetHosts == nil {
		t.TargetHosts = []string{}
	}
	if t.TargetAgents == nil {
		t.TargetAgents = []string{}
	}
	return &t, nil
}

// @Summary      创建定时任务
// @Description  创建新的定时任务（支持工作流或脚本类型，需指定Cron表达式）
// @Tags         任务管理
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Task payload (name, cron_expr, type, workflow_id, script_id, input, enabled)"
// @Success      200   {object}  ScheduledTask
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /tasks [post]
func CreateTask(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		WorkflowID      string          `json:"workflow_id"`
		Name            string          `json:"name"`
		CronExpr        string          `json:"cron_expr"`
		Type            string          `json:"type"`
		ScriptID        string          `json:"script_id"`
		ScriptVersionID string          `json:"script_version_id"`
		Input           json.RawMessage `json:"input"`
		Enabled         bool            `json:"enabled"`
		ShardID         int             `json:"shard_id"`
		TargetHosts     []string        `json:"target_hosts"`
		ExecMode        string          `json:"exec_mode"`
		TargetAgents    []string        `json:"target_agents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		JsonError(w, "name required", 400)
		return
	}
	if body.Type == "" {
		body.Type = "workflow"
	}
	if body.Type != "workflow" && body.Type != "script" && body.Type != "orchestration" {
		JsonError(w, "type must be workflow, script or orchestration", 400)
		return
	}
	if body.CronExpr == "" {
		JsonError(w, "cron_expr required", 400)
		return
	}
	if body.Type == "script" && body.ScriptID == "" {
		JsonError(w, "script_id required for script type", 400)
		return
	}
	if (body.Type == "workflow" || body.Type == "orchestration") && body.WorkflowID == "" {
		JsonError(w, "workflow_id required for workflow/orchestration type", 400)
		return
	}
	if body.Input == nil {
		body.Input = json.RawMessage("{}")
	}
	if body.TargetHosts == nil {
		body.TargetHosts = []string{}
	}
	if body.ExecMode == "" {
		body.ExecMode = "local"
	}
	if body.TargetAgents == nil {
		body.TargetAgents = []string{}
	}

	nextRun, err := scheduler.ComputeNextCronRun(body.CronExpr, scheduler.NowShanghai())
	if err != nil {
		JsonError(w, "invalid cron expression: "+err.Error(), 400)
		return
	}

	targetHostsJSON, _ := json.Marshal(body.TargetHosts)
	targetAgentsJSON, _ := json.Marshal(body.TargetAgents)
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = DB.ExecContext(r.Context(),
		`INSERT INTO scheduled_tasks (id, user_id, workflow_id, name, cron_expr, type, script_id, script_version_id, input, enabled, shard_id, target_hosts, exec_mode, target_agents, next_run_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13,$14::jsonb,$15,$16,$17)`,
		id, userID, body.WorkflowID, body.Name, body.CronExpr, body.Type, body.ScriptID, body.ScriptVersionID, body.Input, body.Enabled, body.ShardID, string(targetHostsJSON), body.ExecMode, string(targetAgentsJSON), nextRun.Format(time.RFC3339), now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// Sync to Redis scheduling (async, avoid blocking request)
	go scheduler.SyncTaskToRedis(id, nextRun, body.ShardID, 0)

	nextStr := nextRun.Format(time.RFC3339)
	JsonOK(w, ScheduledTask{
		ID: id, UserID: userID, WorkflowID: body.WorkflowID, Name: body.Name,
		CronExpr: body.CronExpr, Type: body.Type, ScriptID: body.ScriptID,
		ScriptVersionID: body.ScriptVersionID,
		Input:           body.Input, Enabled: body.Enabled, ShardID: body.ShardID,
		TargetHosts: body.TargetHosts, ExecMode: body.ExecMode, TargetAgents: body.TargetAgents,
		NextRunAt: &nextStr,
		CreatedAt: now, UpdatedAt: now,
	})
}

// @Summary      更新定时任务
// @Description  更新定时任务的字段（如修改Cron表达式或启用状态，将重新计算下次执行时间）
// @Tags         任务管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Task ID"
// @Param        body  body      object  true  "Fields to update"
// @Success      200   {object}  ScheduledTask
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /tasks/{id} [put]
func UpdateTask(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	var body struct {
		WorkflowID      *string         `json:"workflow_id"`
		Name            *string         `json:"name"`
		CronExpr        *string         `json:"cron_expr"`
		Type            *string         `json:"type"`
		ScriptID        *string         `json:"script_id"`
		ScriptVersionID *string         `json:"script_version_id"`
		Input           json.RawMessage `json:"input"`
		Enabled         *bool           `json:"enabled"`
		ShardID         *int            `json:"shard_id"`
		TargetHosts     []string        `json:"target_hosts"`
		ExecMode        *string         `json:"exec_mode"`
		TargetAgents    []string        `json:"target_agents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	updates := []string{"updated_at=$1"}
	args := []any{now}
	n := 2
	if body.WorkflowID != nil {
		updates = append(updates, "workflow_id=$"+strconv.Itoa(n))
		args = append(args, *body.WorkflowID)
		n++
	}
	if body.Name != nil {
		updates = append(updates, "name=$"+strconv.Itoa(n))
		args = append(args, *body.Name)
		n++
	}
	if body.CronExpr != nil {
		updates = append(updates, "cron_expr=$"+strconv.Itoa(n))
		args = append(args, *body.CronExpr)
		n++
	}
	if body.Type != nil {
		updates = append(updates, "type=$"+strconv.Itoa(n))
		args = append(args, *body.Type)
		n++
	}
	if body.ScriptID != nil {
		updates = append(updates, "script_id=$"+strconv.Itoa(n))
		args = append(args, *body.ScriptID)
		n++
	}
	if body.ScriptVersionID != nil {
		updates = append(updates, "script_version_id=$"+strconv.Itoa(n))
		args = append(args, *body.ScriptVersionID)
		n++
	}
	if body.Input != nil {
		updates = append(updates, "input=$"+strconv.Itoa(n))
		args = append(args, body.Input)
		n++
	}
	if body.Enabled != nil {
		updates = append(updates, "enabled=$"+strconv.Itoa(n))
		args = append(args, *body.Enabled)
		n++
	}
	if body.ShardID != nil {
		updates = append(updates, "shard_id=$"+strconv.Itoa(n))
		args = append(args, *body.ShardID)
		n++
	}
	if body.TargetHosts != nil {
		thJSON, _ := json.Marshal(body.TargetHosts)
		updates = append(updates, "target_hosts=$"+strconv.Itoa(n)+"::jsonb")
		args = append(args, string(thJSON))
		n++
	}
	if body.ExecMode != nil {
		updates = append(updates, "exec_mode=$"+strconv.Itoa(n))
		args = append(args, *body.ExecMode)
		n++
	}
	if body.TargetAgents != nil {
		taJSON, _ := json.Marshal(body.TargetAgents)
		updates = append(updates, "target_agents=$"+strconv.Itoa(n)+"::jsonb")
		args = append(args, string(taJSON))
		n++
	}
	if len(updates) == 1 {
		JsonError(w, "no fields to update", 400)
		return
	}
	// Recompute next_run_at if cron or enabled changed
	if body.CronExpr != nil || body.Enabled != nil {
		task, err := loadTask(r.Context(), id, userID)
		if err == nil {
			enabled := task.Enabled
			if body.Enabled != nil {
				enabled = *body.Enabled
			}
			cronExpr := task.CronExpr
			if body.CronExpr != nil {
				cronExpr = *body.CronExpr
			}
			if enabled {
				if nextRun, err := scheduler.ComputeNextCronRun(cronExpr, scheduler.NowShanghai()); err == nil {
					updates = append(updates, "next_run_at=$"+strconv.Itoa(n))
					args = append(args, nextRun.Format(time.RFC3339))
					n++
				}
			} else {
				updates = append(updates, "next_run_at=NULL")
			}
		}
	}
	args = append(args, id, userID)
	q := `UPDATE scheduled_tasks SET ` + strings.Join(updates, ", ")
	q += ` WHERE id=$` + strconv.Itoa(n) + ` AND user_id=$` + strconv.Itoa(n+1)
	_, err := DB.ExecContext(r.Context(), q, args...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// Sync/remove from Redis scheduling after update (async, avoid blocking request)
	t, err := loadTask(r.Context(), id, userID)
	if err != nil {
		log.Printf("[task] UpdateTask loadTask error for %s: %v", id, err)
	}
	if t != nil {
		log.Printf("[task] UpdateTask Redis decision: enabled=%v nextRunTime.IsZero=%v nextRunAt=%v shard=%d",
			t.Enabled, t.nextRunTime.IsZero(), t.NextRunAt, t.ShardID)
		if t.Enabled && !t.nextRunTime.IsZero() {
			log.Printf("[task] UpdateTask calling SyncTaskToRedis via nextRunTime (shard=%d)", t.ShardID)
			go scheduler.SyncTaskToRedis(t.ID, t.nextRunTime, t.ShardID, 0)
		} else if t.Enabled && t.NextRunAt != nil {
			log.Printf("[task] UpdateTask calling SyncTaskToRedis via parseTime fallback")
			if nextRun, err := parseTime(*t.NextRunAt); err == nil {
				go scheduler.SyncTaskToRedis(t.ID, nextRun, t.ShardID, 0)
			} else {
				log.Printf("[task] parse next_run_at %q error: %v", *t.NextRunAt, err)
			}
		} else {
			log.Printf("[task] UpdateTask calling RemoveTaskFromRedis (disabled or no next_run_at)")
			go scheduler.RemoveTaskFromRedis(t.ID, t.ShardID)
		}
		JsonOK(w, t)
	} else {
		log.Printf("[task] UpdateTask task not found after update, removing from Redis")
		go scheduler.RemoveTaskFromRedis(id, 0)
		JsonOK(w, map[string]any{"id": id, "updated": true})
	}
}

// @Summary      删除定时任务
// @Description  根据ID删除定时任务
// @Tags         任务管理
// @Produce      json
// @Param        id   path      string  true  "Task ID"
// @Success      200  {object}  map[string]bool
// @Failure      500  {object}  map[string]string
// @Router       /tasks/{id} [delete]
func DeleteTask(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	result, err := DB.ExecContext(r.Context(), `DELETE FROM scheduled_tasks WHERE id=$1 AND user_id=$2`, id, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		JsonError(w, "未找到该定时任务，请检查ID是否正确", 404)
		return
	}
	// Remove from Redis scheduling (async)
	go scheduler.RemoveTaskFromRedis(id, 0)
	JsonOK(w, map[string]bool{"success": true})
}

// ---- Task Execution ----

// @Summary      立即执行任务
// @Description  手动触发定时任务立即执行。
// Description:  如设置了target_hosts，则通过SSH在各主机上并发执行。
// @Tags         任务管理
// @Produce      json
// @Param        id   path      string  true  "Task ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /tasks/{id}/executions [post]
func RunTaskNow(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	task, err := loadTask(r.Context(), id, userID)
	if err != nil {
		JsonError(w, "not found", 404)
		return
	}
	now := time.Now().In(shanghaiLoc)
	var input map[string]any
	json.Unmarshal(task.Input, &input)

	// Snapshot resource name at execution time so history never changes
	var resourceName string
	if task.Type == "script" {
		DB.QueryRowContext(r.Context(), `SELECT name FROM scripts WHERE id=$1`, task.ScriptID).Scan(&resourceName)
	} else if task.Type == "orchestration" {
		DB.QueryRowContext(r.Context(), `SELECT name FROM orchestration_workflows WHERE id=$1`, task.WorkflowID).Scan(&resourceName)
	} else {
		DB.QueryRowContext(r.Context(), `SELECT name FROM workflows WHERE id=$1`, task.WorkflowID).Scan(&resourceName)
	}
	if resourceName == "" {
		resourceName = task.Name
	}

	// Agent execution
	if task.ExecMode == "agent" && len(task.TargetAgents) > 0 {
		execIDs := make([]string, len(task.TargetAgents))
		for i, agentID := range task.TargetAgents {
			execID := uuid.New().String()
			execIDs[i] = execID
			agentInput := map[string]any{}
			for k, v := range input {
				agentInput[k] = v
			}
			agentInput["agent_id"] = agentID
			agentInputJSON, _ := json.Marshal(agentInput)
			agentName := resourceName + " @" + agentID
			DB.QueryRowContext(r.Context(), `SELECT COALESCE(hostname,'') FROM agents WHERE agent_id=$1 OR id=$1`, agentID).Scan(&agentName)

			DB.ExecContext(r.Context(), `
				INSERT INTO task_executions (id, task_id, type, ref_name, resource_name, status, input, started_at)
				VALUES ($1,$2,$3,$4,$5,'running',$6::jsonb,$7)
			`, execID, task.ID, task.Type, task.Name, agentName, string(agentInputJSON), now)
		}

		JsonOK(w, map[string]any{"execution_ids": execIDs, "status": "running", "total_agents": len(execIDs)})

		// Fetch script content for agent dispatch
		var scriptContent, scriptType string
		var depPayload []map[string]string
		if task.Type == "script" && task.ScriptID != "" {
			scriptContent, scriptType = LoadScriptContent(r.Context(), task.ScriptID, task.ScriptVersionID)
			if depFiles := ScriptDepFiles(r.Context(), task.ScriptID); len(depFiles) > 0 {
				depPayload = scriptdeps.AgentFilePayload(depFiles)
			}
		}
		paramsMap := make(map[string]string)
		boundInput := input
		if task.Type == "script" && task.ScriptID != "" {
			// Agent 分支不会走 ExecuteRemotely/RunScriptByType，必须在这里单独注入，
			// 否则绑定密码管理的参数只会拿到流程里留空的占位值。
			boundInput = ApplyPasswordBindings(r.Context(), task.ScriptID, input)
		}
		for k, v := range boundInput {
			paramsMap[k] = fmt.Sprintf("%v", v)
		}

		for i, agentID := range task.TargetAgents {
			execID := execIDs[i]
			go func(eid, aid, tid string) {
				execCtx, execCancel := context.WithTimeout(context.Background(), taskDeadlineFor(task.Type))
				defer execCancel()

				// 与调度器任务走同一个目标限流器：手工触发的 N 个目标不能绕过并发上限
				if !AcquireTargetSlot(execCtx) {
					// 抢不到槽位必须回收：否则 task_executions 永远停在 running，
					// 「等最后一个目标结束」的汇总协程会一直空转，页面永远是执行中。
					DB.ExecContext(context.Background(), `UPDATE task_executions SET status='failed', error=$1, finished_at=NOW() WHERE id=$2`,
						"并发槽位不足，任务未执行", eid)
					return
				}
				defer ReleaseTargetSlot()

				var agentIP string
				DB.QueryRowContext(execCtx, `SELECT ip FROM agents WHERE agent_id=$1 OR id=$1`, aid).Scan(&agentIP)
				execErr := ""
				output := ""
				if agentIP == "" {
					execErr = "agent not found"
				} else {
					agentURL := agentnet.ExecURL(agentIP)
					execReq := map[string]any{
						"task_id":     tid + "_" + aid,
						"script_type": scriptType,
						"content":     scriptContent,
						"params":      paramsMap,
						"timeout":     execfg.AgentExecSec(),
					}
					if depPayload != nil {
						execReq["files"] = depPayload
					}
					reqBody, _ := json.Marshal(execReq)
					// 等待 Agent 返回的窗口 = 下发给 Agent 的执行超时 + 请求往返余量
					client := &http.Client{Timeout: execfg.AgentExec() + 30*time.Second}
					resp, err := client.Post(agentURL, "application/json", bytes.NewReader(reqBody))
					if err != nil {
						execErr = fmt.Sprintf("agent connection failed: %v", err)
					} else {
						defer resp.Body.Close()
						var agentResp struct {
							Success bool            `json:"success"`
							Data    json.RawMessage `json:"data"`
							Stdout  string          `json:"stdout"`
							Stderr  string          `json:"stderr"`
							Error   string          `json:"error"`
						}
						json.NewDecoder(resp.Body).Decode(&agentResp)
						if agentResp.Data != nil {
							var inner struct {
								Stdout string `json:"stdout"`
								Stderr string `json:"stderr"`
								Error  string `json:"error"`
							}
							if err := json.Unmarshal(agentResp.Data, &inner); err == nil {
								agentResp.Stdout = inner.Stdout
								agentResp.Stderr = inner.Stderr
								agentResp.Error = inner.Error
							}
						}
						output = agentResp.Stdout
						if agentResp.Stderr != "" {
							if output != "" {
								output += "\n"
							}
							output += agentResp.Stderr
						}
						execErr = agentResp.Error
					}
				}

				var startedAt time.Time
				DB.QueryRowContext(context.Background(), `SELECT started_at FROM task_executions WHERE id=$1`, eid).Scan(&startedAt)
				finishedAt := time.Now().In(shanghaiLoc)
				durationMs := 0
				if !startedAt.IsZero() {
					durationMs = int(finishedAt.Sub(startedAt).Milliseconds())
				}
				status := "success"
				if execErr != "" {
					status = "failed"
				}
				outputJSON, _ := json.Marshal(map[string]any{"output": output, "agent_id": aid})
				DB.ExecContext(context.Background(), `
					UPDATE task_executions SET status=$1, output=$2::jsonb, error=$3, finished_at=$4, duration_ms=$5 WHERE id=$6
				`, status, RedactPasswordPlaintexts(string(outputJSON)), RedactPasswordPlaintexts(execErr), finishedAt, durationMs, eid)
			}(execID, agentID, id)
		}
		// Update last run status after all agents finish
		go func() {
			defer RecoverAsync("task-run-agents-summary")
			for {
				var running int
				DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM task_executions WHERE task_id=$1 AND status='running' AND started_at>=$2`, task.ID, now).Scan(&running)
				if running == 0 {
					break
				}
				time.Sleep(time.Second)
			}
			var lastStatus string
			var lastError string
			DB.QueryRowContext(context.Background(), `
				SELECT COALESCE(MAX(error),''),
				       CASE WHEN COUNT(*) FILTER (WHERE status='failed') > 0 THEN 'failed' ELSE 'success' END
				FROM task_executions WHERE task_id=$1 AND started_at>=$2
			`, task.ID, now).Scan(&lastError, &lastStatus)
			finishedAt := time.Now().In(shanghaiLoc)
			DB.ExecContext(context.Background(), `UPDATE scheduled_tasks SET last_run_at=$1, last_status=$2, last_error=$3 WHERE id=$4`, finishedAt, lastStatus, lastError, task.ID)
		}()
		return
	}

	// If no target hosts, execute locally
	if len(task.TargetHosts) == 0 {
		execID := uuid.New().String()
		inputJSON, _ := json.Marshal(input)
		_, err = DB.ExecContext(r.Context(), `
			INSERT INTO task_executions (id, task_id, type, ref_name, resource_name, status, input, started_at)
			VALUES ($1,$2,$3,$4,$5,'running',$6::jsonb,$7)
		`, execID, task.ID, task.Type, task.Name, resourceName, string(inputJSON), now)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
		JsonOK(w, map[string]any{"execution_id": execID, "status": "running"})

		go func() {
			execCtx, execCancel := context.WithTimeout(context.Background(), taskDeadlineFor(task.Type))
			defer execCancel()

			// 本地执行不额外占用目标槽位：任务本身已经占着调度器的并发槽位，
			// 再抢一次会在并发拉满时互等。

			var output any
			var execErr string
			var nodeResults map[string]any

			defer func() {
				if v := recover(); v != nil {
					execErr = asyncPanicError("task-run-local", v)
				}
				var startedAt time.Time
				DB.QueryRowContext(context.Background(), `SELECT started_at FROM task_executions WHERE id=$1`, execID).Scan(&startedAt)
				finishedAt := time.Now().In(shanghaiLoc)
				durationMs := 0
				if !startedAt.IsZero() {
					durationMs = int(finishedAt.Sub(startedAt).Milliseconds())
				}
				status := "success"
				if execErr != "" {
					status = "failed"
				}
				outputJSON, _ := json.Marshal(output)
				nodeResultsJSON, _ := json.Marshal(nodeResults)
				DB.ExecContext(context.Background(), `
					UPDATE task_executions SET status=$1, output=$2::jsonb, node_results=$3::jsonb, error=$4, finished_at=$5, duration_ms=$6 WHERE id=$7
				`, status, RedactPasswordPlaintexts(string(outputJSON)), RedactPasswordPlaintexts(string(nodeResultsJSON)), RedactPasswordPlaintexts(execErr), finishedAt, durationMs, execID)
				DB.ExecContext(context.Background(), `
					UPDATE scheduled_tasks SET last_run_at=$1, last_status=$2, last_error=$3 WHERE id=$4
				`, finishedAt, status, RedactPasswordPlaintexts(execErr), task.ID)
			}()

			if task.Type == "script" {
				scriptContent, scriptType := LoadScriptContent(execCtx, task.ScriptID, task.ScriptVersionID)
				if scriptContent == "" {
					execErr = "script not found"
				} else {
					input = ApplyPasswordBindings(execCtx, task.ScriptID, input)
					output, execErr = RunScriptByType(scriptType, scriptContent, input, ScriptDepFiles(execCtx, task.ScriptID))
				}
			} else if task.Type == "orchestration" {
				output, execErr = ExecuteOrchWorkflowLocal(execCtx, task.WorkflowID, input, userID)
			} else {
				execErr = "unsupported task type: " + task.Type
			}
		}()
		return
	}

	// Remote execution: one execution record per host, run concurrently
	execIDs := make([]string, len(task.TargetHosts))
	for i, hostID := range task.TargetHosts {
		execID := uuid.New().String()
		execIDs[i] = execID
		hostInput := map[string]any{}
		for k, v := range input {
			hostInput[k] = v
		}
		hostInput["host_id"] = hostID
		hostInputJSON, _ := json.Marshal(hostInput)

		// Get host name for resource_name
		hostName := resourceName + " @" + hostID
		DB.QueryRowContext(r.Context(), `SELECT name FROM hosts WHERE id=$1`, hostID).Scan(&hostName)

		DB.ExecContext(r.Context(), `
			INSERT INTO task_executions (id, task_id, type, ref_name, resource_name, status, input, started_at)
			VALUES ($1,$2,$3,$4,$5,'running',$6::jsonb,$7)
		`, execID, task.ID, task.Type, task.Name, hostName, string(hostInputJSON), now)
	}

	JsonOK(w, map[string]any{"execution_ids": execIDs, "status": "running", "total_hosts": len(execIDs)})

	// Execute on each host concurrently
	for i, hostID := range task.TargetHosts {
		execID := execIDs[i]
		go func(eid, hid string) {
			execCtx, execCancel := context.WithTimeout(context.Background(), taskDeadlineFor(task.Type))
			defer execCancel()

			var output any
			execErr := ""
			// 必须兜底：这里 panic 会让这条执行记录永远停在 running，
			// 后续「等最后一个目标结束」的汇总协程也会跟着卡住。
			func() {
				defer func() {
					if v := recover(); v != nil {
						execErr = asyncPanicError("task-run-host", v)
					}
				}()
				output, execErr = ExecuteRemotely(execCtx, hid, task.Type, task.WorkflowID, task.ScriptID, task.ScriptVersionID, userID, input)
			}()

			var startedAt time.Time
			DB.QueryRowContext(context.Background(), `SELECT started_at FROM task_executions WHERE id=$1`, eid).Scan(&startedAt)
			finishedAt := time.Now().In(shanghaiLoc)
			durationMs := 0
			if !startedAt.IsZero() {
				durationMs = int(finishedAt.Sub(startedAt).Milliseconds())
			}
			status := "success"
			if execErr != "" {
				status = "failed"
			}
			outputJSON, _ := json.Marshal(map[string]any{"output": output, "host_id": hid})
			DB.ExecContext(context.Background(), `
				UPDATE task_executions SET status=$1, output=$2::jsonb, error=$3, finished_at=$4, duration_ms=$5 WHERE id=$6
			`, status, RedactPasswordPlaintexts(string(outputJSON)), RedactPasswordPlaintexts(execErr), finishedAt, durationMs, eid)
		}(execID, hostID)
	}
	// Update last run status on the task after the last host finishes
	go func() {
		defer RecoverAsync("task-run-hosts-summary")
		// 兜底上限：万一条目卡在 running（进程抖动、DB 写失败），也不要无限空转
		deadline := time.Now().Add(taskPendingSummaryMaxWait)
		for {
			var running int
			DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM task_executions WHERE task_id=$1 AND status='running' AND started_at>=$2`, task.ID, now).Scan(&running)
			if running == 0 {
				break
			}
			if time.Now().After(deadline) {
				log.Printf("[tasks] task %s 汇总等待超时，仍有 %d 条执行停留在 running", task.ID, running)
				break
			}
			time.Sleep(time.Second)
		}
		var lastStatus string
		var lastError string
		DB.QueryRowContext(context.Background(), `
			SELECT COALESCE(MAX(error),''),
			       CASE WHEN COUNT(*) FILTER (WHERE status='failed') > 0 THEN 'failed' ELSE 'success' END
			FROM task_executions WHERE task_id=$1 AND started_at>=$2
		`, task.ID, now).Scan(&lastError, &lastStatus)
		finishedAt := time.Now().In(shanghaiLoc)
		DB.ExecContext(context.Background(), `UPDATE scheduled_tasks SET last_run_at=$1, last_status=$2, last_error=$3 WHERE id=$4`, finishedAt, lastStatus, lastError, task.ID)
	}()
}

func ExecuteOrchWorkflowLocal(ctx context.Context, workflowID string, input map[string]any, userID string) (any, string) {
	monitorBase := SelfAPIBase()
	body, _ := json.Marshal(input)
	req, err := http.NewRequestWithContext(ctx, "POST", monitorBase+"/api/orchestration/workflows/"+workflowID+"/executions", bytes.NewReader(body))
	if err != nil {
		return nil, "orchestration request error: " + err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	// Look up a valid session token for the user
	if userID != "" {
		var token string
		DB.QueryRowContext(ctx, `SELECT token FROM auth_sessions WHERE user_id=$1 AND expires_at > NOW() ORDER BY expires_at DESC LIMIT 1`, userID).Scan(&token)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	hc := &http.Client{Timeout: execfg.Workflow()}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, "orchestration call failed: " + err.Error()
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Sprintf("orchestration error (status %d): %s", resp.StatusCode, string(respBody))
	}
	var result any
	if err := json.Unmarshal(respBody, &result); err == nil {
		return result, ""
	}
	return string(respBody), ""
}

// @Summary      查询所有任务执行记录
// @Description  分页查询用户所有任务的执行记录
// @Tags         任务管理
// @Produce      json
// @Param        page      query  int  false  "Page number (default 1)"
// @Param        page_size query  int  false  "Items per page (default 20, max 100)"
// @Param        keyword   query  string  false  "Search by task name / resource / user / status / error"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /tasks/all-executions [get]
func ListAllTaskExecutions(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	// keyword 模糊匹配任务名称 / 关联资源 / 执行者 / 状态 / 错误信息
	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
	where := ""
	args := []any{}
	if keyword != "" {
		where = ` WHERE (
			COALESCE(te.ref_name,'') ILIKE $1
			OR COALESCE(te.resource_name,'') ILIKE $1
			OR COALESCE(u.username,'') ILIKE $1
			OR COALESCE(te.status,'') ILIKE $1
			OR COALESCE(te.error,'') ILIKE $1
		)`
		args = append(args, "%"+keyword+"%")
	}
	var total int
	countSQL := `SELECT COUNT(*) FROM task_executions te LEFT JOIN scheduled_tasks t ON t.id = te.task_id LEFT JOIN users u ON u.id = t.user_id` + where
	DB.QueryRowContext(r.Context(), countSQL, args...).Scan(&total)
	offset := (page - 1) * pageSize
	queryArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := DB.QueryContext(r.Context(),
		`SELECT te.id, te.task_id, te.type, COALESCE(te.ref_name,''), te.status, te.input, te.output, COALESCE(te.node_results,'{}'::jsonb), COALESCE(te.error,''), te.started_at, te.finished_at, te.duration_ms,
		COALESCE(te.resource_name,''),
		COALESCE(u.username,'')
		FROM task_executions te
		LEFT JOIN scheduled_tasks t ON t.id = te.task_id
		LEFT JOIN users u ON u.id = t.user_id`+where+`
		ORDER BY te.started_at DESC LIMIT $`+strconv.Itoa(len(args)+1)+` OFFSET $`+strconv.Itoa(len(args)+2), queryArgs...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var records []TaskExecutionRecord
	for rows.Next() {
		var r TaskExecutionRecord
		var finished sql.NullString
		if err := rows.Scan(&r.ID, &r.TaskID, &r.Type, &r.RefName, &r.Status, &r.Input, &r.Output, &r.NodeResults, &r.Error, &r.StartedAt, &finished, &r.DurationMs, &r.ResourceName, &r.Username); err != nil {
			continue
		}
		if finished.Valid {
			r.FinishedAt = &finished.String
		}
		r.redactSecrets()
		records = append(records, r)
	}
	if records == nil {
		records = []TaskExecutionRecord{}
	}
	totalPages := total / pageSize
	if total%pageSize > 0 {
		totalPages++
	}
	JsonOK(w, map[string]any{
		"total": total, "page": page, "page_size": pageSize, "total_pages": totalPages, "executions": records,
	})
}

// @Summary      查询任务执行记录
// @Description  查询指定任务的执行记录
// @Tags         任务管理
// @Produce      json
// @Param        id       path    string  true  "Task ID"
// @Param        page     query   int     false  "Page number (default 1)"
// @Param        per_page query   int     false  "Items per page (default 20, max 200)"
// @Success      200  {object}  PaginatedResponse
// @Failure      500  {object}  map[string]string
// @Router       /tasks/{id}/executions [get]
// @Router       /tasks/running-executions [get]
func ListRunningExecutions(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.QueryContext(r.Context(), `
		SELECT te.id, te.task_id
		FROM task_executions te
		WHERE te.status = 'running'
		ORDER BY te.started_at DESC
	`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	type execItem struct {
		ID     string `json:"id"`
		TaskID string `json:"task_id"`
	}
	var items []execItem
	for rows.Next() {
		var e execItem
		if err := rows.Scan(&e.ID, &e.TaskID); err != nil {
			continue
		}
		items = append(items, e)
	}
	if items == nil {
		items = []execItem{}
	}
	JsonOK(w, items)
}

// @Summary      获取任务执行记录详情
// @Description  根据执行ID查询单条任务执行的详细信息
// @Tags         任务管理
// @Produce      json
// @Param        execId   path      string  true  "Execution ID"
// @Success      200  {object}  TaskExecutionRecord
// @Failure      404  {object}  map[string]string
// @Router       /task-executions/{execId} [get]
func GetTaskExecution(w http.ResponseWriter, r *http.Request) {
	execID := mux.Vars(r)["execId"]
	var rec TaskExecutionRecord
	var finished sql.NullString
	err := DB.QueryRowContext(r.Context(), `
		SELECT te.id, te.task_id, te.type, COALESCE(te.ref_name,''), te.status, te.input, te.output, COALESCE(te.node_results,'{}'::jsonb), COALESCE(te.error,''), te.started_at, te.finished_at, te.duration_ms,
		COALESCE(te.resource_name,''),
		COALESCE(u.username,'')
		FROM task_executions te
		LEFT JOIN scheduled_tasks t ON t.id = te.task_id
		LEFT JOIN users u ON u.id = t.user_id
		WHERE te.id = $1`, execID).Scan(
		&rec.ID, &rec.TaskID, &rec.Type, &rec.RefName, &rec.Status,
		&rec.Input, &rec.Output, &rec.NodeResults, &rec.Error, &rec.StartedAt,
		&finished, &rec.DurationMs, &rec.ResourceName, &rec.Username)
	if err != nil {
		JsonError(w, "execution not found", 404)
		return
	}
	if finished.Valid {
		rec.FinishedAt = &finished.String
	}
	rec.redactSecrets()
	JsonOK(w, rec)
}

func ListTaskExecutions(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	taskID := mux.Vars(r)["id"]
	page, perPage := ParsePagination(r)
	var total int
	err := DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM task_executions te JOIN scheduled_tasks t ON t.id = te.task_id WHERE te.task_id=$1 AND t.user_id=$2`, taskID, userID).Scan(&total)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	rows, err := DB.QueryContext(r.Context(),
		`SELECT te.id, te.task_id, te.type, COALESCE(t.name,''), te.status, te.input, te.output, COALESCE(te.node_results,'{}'::jsonb), COALESCE(te.error,''), te.started_at, te.finished_at, te.duration_ms,
		CASE WHEN t.type='script' THEN COALESCE(s.name,'') ELSE COALESCE(w.name,'') END,
		COALESCE(u.username,'')
		FROM task_executions te
		JOIN scheduled_tasks t ON t.id = te.task_id
		LEFT JOIN workflows w ON w.id = t.workflow_id
		LEFT JOIN scripts s ON s.id = t.script_id
		LEFT JOIN users u ON u.id = t.user_id
		WHERE te.task_id=$1 AND t.user_id=$2 ORDER BY te.started_at DESC LIMIT $3 OFFSET $4`, taskID, userID, perPage, (page-1)*perPage)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var records []TaskExecutionRecord
	for rows.Next() {
		var r TaskExecutionRecord
		var finished sql.NullString
		if err := rows.Scan(&r.ID, &r.TaskID, &r.Type, &r.RefName, &r.Status, &r.Input, &r.Output, &r.NodeResults, &r.Error, &r.StartedAt, &finished, &r.DurationMs, &r.ResourceName, &r.Username); err != nil {
			continue
		}
		if finished.Valid {
			r.FinishedAt = &finished.String
		}
		r.redactSecrets()
		records = append(records, r)
	}
	if records == nil {
		records = []TaskExecutionRecord{}
	}
	JsonPaginated(w, records, total, page, perPage)
}

// loadScriptContent returns the script content+type, preferring the pinned
// version when scriptVersionID is set, otherwise falling back to the latest.
func LoadScriptContent(ctx context.Context, scriptID, scriptVersionID string) (string, string) {
	if scriptVersionID != "" {
		var c, t string
		err := DB.QueryRowContext(ctx,
			`SELECT content, type FROM script_versions WHERE id=$1 AND script_id=$2`,
			scriptVersionID, scriptID).Scan(&c, &t)
		if err == nil && strings.TrimSpace(c) != "" {
			return c, t
		}
	}
	var c, t string
	DB.QueryRowContext(ctx, `SELECT content, type FROM scripts WHERE id=$1`, scriptID).Scan(&c, &t)
	return c, t
}

func RunScriptByType(scriptType, content string, input map[string]any, deps []scriptdeps.DepFile) (any, string) {
	switch scriptType {
	case "shell", "sh", "bash":
		return RunShellScript(content, input, deps)
	case "python", "py":
		return RunPythonScript(content, input, deps)
	case "powershell", "ps1":
		return RunPowerShellScript(content, input, deps)
	case "bat", "cmd":
		return RunBatchScript(content, input, deps)
	default:
		return RunPythonScript(content, input, deps)
	}
}

// prepareLocalRunDir 当脚本带三方依赖时，创建「脚本+依赖」同目录的执行环境。
func prepareLocalRunDir(scriptType, scriptContent string, deps []scriptdeps.DepFile) (dir, scriptPath string, err error) {
	dir, err = os.MkdirTemp("", "tool_deps_")
	if err != nil {
		return "", "", err
	}
	mainName := scriptdeps.MainScriptNameFor(scriptType)
	scriptPath, err = scriptdeps.WriteBundleToDir(dir, mainName, scriptContent, deps)
	if err != nil {
		os.RemoveAll(dir)
		return "", "", err
	}
	return dir, scriptPath, nil
}

// scriptExecTimeout 本地脚本执行的超时时间。
// 统一取自 EXEC_TIMEOUT.task_sec（缺省时兼容旧的 SCHEDULER.task_timeout_min）。
func scriptExecTimeout() time.Duration {
	return execfg.Task()
}

// taskDeadlineFor 任务执行外层 goroutine 的 deadline。
// 编排类任务的实际耗时上限是 EXEC_TIMEOUT.workflow_sec，若外层仍用 task_sec，
// 会在流程还没跑完时先把请求 context 取消掉，导致超时误判。
func taskDeadlineFor(taskType string) time.Duration {
	if taskType == "orchestration" && execfg.Workflow() > execfg.Task() {
		return execfg.Workflow()
	}
	return execfg.Task()
}

// hoistFutureImports 把用户脚本开头的 module docstring、注释和 __future__ import
// 提取到返回前缀，保证 from __future__ import 出现在最终文件的最前面。
// Python 规定 __future__ import 只能位于 docstring/注释之后、其他语句之前；
// wrapper 自身以 import json 开头，直接拼接会把脚本的 __future__ import 推到第三行，
// 触发 "from __future__ imports must occur at the beginning of the file"。
//
// 脚本开头这几种写法都要覆盖，漏一个就是把 SyntaxError 或静默故障留给用户：
//   - shebang / 空行 / 注释
//   - 单行与跨行 docstring
//   - 连续多条 __future__ import，含 `(...)` 括号跨行与反斜杠续行
//   - 文件带 UTF-8 BOM
func hoistFutureImports(code string) (string, string) {
	// BOM 只在文件第一个字节才合法。一旦 hoist 失败、前面拼上 wrapper 的 import，
	// 它就变成中段的 "invalid non-printable character U+FEFF"，直接剥掉最省事。
	code = strings.TrimPrefix(code, "\ufeff")

	lines := strings.Split(code, "\n")
	i := 0

	blankOrComment := func(idx int) bool {
		t := strings.TrimSpace(lines[idx])
		return t == "" || strings.HasPrefix(t, "#")
	}

	// 开头空行 / 注释 / shebang
	for i < len(lines) && blankOrComment(i) {
		i++
	}

	// 可选 module docstring（单行或三引号跨行）
	if i < len(lines) {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, `"""`) || strings.HasPrefix(t, `'''`) {
			quote := t[:3]
			if strings.Count(t, quote) >= 2 {
				i++ // 本行就闭合
			} else {
				// 跨行：闭合引号必须从下一行开始找。
				// 起始行自己就含三引号，从它开始判会立刻“闭合”，
				// 结果是 docstring 只截走一行，wrapper 注入的 import/context
				// 被当成 docstring 内容吞掉——语法合法但 context 永远不存在。
				i++
				for i < len(lines) {
					closed := strings.Contains(lines[i], quote)
					i++
					if closed {
						break
					}
				}
			}
			for i < len(lines) && blankOrComment(i) {
				i++
			}
		}
	}

	// 连续的 __future__ import
	futureEnd := i
	for futureEnd < len(lines) {
		t := strings.TrimSpace(lines[futureEnd])
		if !strings.HasPrefix(t, "from __future__ import") {
			break
		}
		futureEnd++
		// from __future__ import ( ... ) 形式：一路吃到右括号，
		// 否则续行留在 body 里，拼出来还是非法语法。
		if strings.HasSuffix(t, "(") {
			for futureEnd < len(lines) {
				line := strings.TrimSpace(lines[futureEnd])
				futureEnd++
				if strings.Contains(line, ")") {
					break
				}
			}
			continue
		}
		// 反斜杠续行
		for futureEnd < len(lines) && strings.HasSuffix(strings.TrimSpace(lines[futureEnd-1]), `\`) {
			futureEnd++
		}
	}

	if futureEnd == 0 {
		return "", code
	}
	return strings.Join(lines[:futureEnd], "\n") + "\n", strings.Join(lines[futureEnd:], "\n")
}

func RunPythonScript(code string, input map[string]any, deps []scriptdeps.DepFile) (any, string) {
	if input == nil {
		input = map[string]any{}
	}
	contextJSON, _ := json.Marshal(input)
	futurePrefix, body := hoistFutureImports(code)
	wrapper := fmt.Sprintf(`%simport json, sys, os
context = json.loads(%s)
%s
try:
	result
except NameError:
	result = None
print("__RESULT__" + json.dumps(result))
`, futurePrefix, strconv.Quote(string(contextJSON)), body)

	var tmpFile string
	if len(deps) > 0 {
		runDir, scriptPath, err := prepareLocalRunDir("python", wrapper, deps)
		if err != nil {
			return nil, "prepare dependency bundle: " + err.Error()
		}
		defer os.RemoveAll(runDir)
		tmpFile = scriptPath
	} else {
		tmpFile = filepath.Join(os.TempDir(), "task_py_"+uuid.New().String()+".py")
		if err := os.WriteFile(tmpFile, []byte(wrapper), 0644); err != nil {
			return nil, err.Error()
		}
		defer os.Remove(tmpFile)
	}

	runCtx, runCancel := context.WithTimeout(context.Background(), scriptExecTimeout())
	defer runCancel()
	cmd := exec.CommandContext(runCtx, ConfiguredPythonPath(), tmpFile)
	cmd.Env = os.Environ()
	if len(deps) > 0 {
		cmd.Dir = filepath.Dir(tmpFile)
		cmd.Env = scriptdeps.WithPythonPath(cmd.Env, cmd.Dir)
	}
	for k, v := range input {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%v", k, v))
		cmd.Env = append(cmd.Env, fmt.Sprintf("INPUT_%s=%v", strings.ToUpper(k), v))
	}
	stdout, stderr, timedOut, err := runLocalCmd(runCtx, cmd)
	if timedOut {
		return nil, fmt.Sprintf("python execution timeout (%ds)", int(scriptExecTimeout().Seconds()))
	}
	if err != nil {
		return nil, strings.TrimSpace(stderr)
	}

	out := stdout
	if idx := strings.Index(out, "__RESULT__"); idx >= 0 {
		resultStr := strings.TrimSpace(out[idx+10:])
		if resultStr == "null" {
			return strings.TrimSpace(out[:idx]), ""
		}
		var result any
		if err := json.Unmarshal([]byte(resultStr), &result); err == nil {
			return result, ""
		}
		return resultStr, ""
	}
	return strings.TrimSpace(out), ""
}

func RunShellScript(content string, input map[string]any, deps []scriptdeps.DepFile) (any, string) {
	tmpFile := ""
	var runDir string
	if len(deps) > 0 {
		dir, scriptPath, err := prepareLocalRunDir("shell", content, deps)
		if err != nil {
			return nil, "prepare dependency bundle: " + err.Error()
		}
		runDir, tmpFile = dir, scriptPath
		defer os.RemoveAll(runDir)
	} else {
		tmpFile = filepath.Join(os.TempDir(), "wf_sh_"+uuid.New().String()+".sh")
		if err := os.WriteFile(tmpFile, []byte(content), 0755); err != nil {
			return nil, err.Error()
		}
		defer os.Remove(tmpFile)
	}

	runCtx, runCancel := context.WithTimeout(context.Background(), scriptExecTimeout())
	defer runCancel()
	cmd := exec.CommandContext(runCtx, "/bin/bash", tmpFile)
	cmd.Env = os.Environ()
	if runDir != "" {
		cmd.Dir = runDir
	}
	for k, v := range input {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%v", k, v))
		cmd.Env = append(cmd.Env, fmt.Sprintf("INPUT_%s=%v", strings.ToUpper(k), v))
	}
	return runScriptCmd(runCtx, cmd)
}

func RunPowerShellScript(content string, input map[string]any, deps []scriptdeps.DepFile) (any, string) {
	tmpFile := ""
	var runDir string
	if len(deps) > 0 {
		dir, scriptPath, err := prepareLocalRunDir("powershell", content, deps)
		if err != nil {
			return nil, "prepare dependency bundle: " + err.Error()
		}
		runDir, tmpFile = dir, scriptPath
		defer os.RemoveAll(runDir)
	} else {
		tmpFile = filepath.Join(os.TempDir(), "wf_ps_"+uuid.New().String()+".ps1")
		if err := os.WriteFile(tmpFile, []byte(content), 0644); err != nil {
			return nil, err.Error()
		}
		defer os.Remove(tmpFile)
	}

	runCtx, runCancel := context.WithTimeout(context.Background(), scriptExecTimeout())
	defer runCancel()
	cmd := exec.CommandContext(runCtx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", tmpFile)
	cmd.Env = os.Environ()
	if runDir != "" {
		cmd.Dir = runDir
	}
	for k, v := range input {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%v", k, v))
		cmd.Env = append(cmd.Env, fmt.Sprintf("INPUT_%s=%v", strings.ToUpper(k), v))
	}
	return runScriptCmd(runCtx, cmd)
}

func RunBatchScript(content string, input map[string]any, deps []scriptdeps.DepFile) (any, string) {
	tmpFile := ""
	var runDir string
	if len(deps) > 0 {
		dir, scriptPath, err := prepareLocalRunDir("bat", content, deps)
		if err != nil {
			return nil, "prepare dependency bundle: " + err.Error()
		}
		runDir, tmpFile = dir, scriptPath
		defer os.RemoveAll(runDir)
	} else {
		tmpFile = filepath.Join(os.TempDir(), "wf_bat_"+uuid.New().String()+".bat")
		if err := os.WriteFile(tmpFile, []byte(content), 0644); err != nil {
			return nil, err.Error()
		}
		defer os.Remove(tmpFile)
	}

	runCtx, runCancel := context.WithTimeout(context.Background(), scriptExecTimeout())
	defer runCancel()
	cmd := exec.CommandContext(runCtx, "cmd", "/c", tmpFile)
	cmd.Env = os.Environ()
	if runDir != "" {
		cmd.Dir = runDir
	}
	for k, v := range input {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%v", k, v))
		cmd.Env = append(cmd.Env, fmt.Sprintf("INPUT_%s=%v", strings.ToUpper(k), v))
	}
	return runScriptCmd(runCtx, cmd)
}

// runScriptCmd 在 ctx 约束下执行本地脚本命令。
// ctx 到期即判定为执行超时；execproc 负责终止整棵进程树并以 WaitDelay 兜底。
func runScriptCmd(ctx context.Context, cmd *exec.Cmd) (any, string) {
	stdout, stderr, timedOut, err := runLocalCmd(ctx, cmd)
	if timedOut {
		return nil, fmt.Sprintf("script execution timeout (%ds)", int(scriptExecTimeout().Seconds()))
	}
	if err != nil {
		return nil, strings.TrimSpace(stderr)
	}
	return strings.TrimSpace(stdout), ""
}

// runLocalCmd 执行本地命令并收集输出。它取代了原先「go cmd.Run() + time.After + Process.Kill」
// 的写法：超时由 context 驱动，能一并结束脚本派生的子进程，也不会泄漏等待输出的协程。
func runLocalCmd(ctx context.Context, cmd *exec.Cmd) (stdout, stderr string, timedOut bool, err error) {
	var outBuf, errBuf execproc.SyncBuffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	execproc.Setup(cmd, 5*time.Second)
	err = cmd.Run()
	return outBuf.String(), errBuf.String(), errors.Is(ctx.Err(), context.DeadlineExceeded), err
}

// parseTime flexibly parses timestamps from PostgreSQL which may use
// "2006-01-02 15:04:05-07" (PG default) or RFC3339.
func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err == nil {
		return t, nil
	}
	formats := []string{
		"2006-01-02 15:04:05.999999-07:00",
		"2006-01-02 15:04:05.999999-07",
		"2006-01-02 15:04:05.999999Z07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05-07",
		"2006-01-02 15:04:05Z",
		"2006-01-02T15:04:05.999999-07:00",
		"2006-01-02T15:04:05.999999Z07:00",
		"2006-01-02T15:04:05-07",
		"2006-01-02T15:04:05Z",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse timestamp: %q", s)
}

// taskPendingSummaryMaxWait 是「等本次执行全部结束再回写任务状态」的兜底上限。
// 子 goroutine 崩掉时对应执行记录可能一直停在 running，没有上限的话汇总协程会永远空转。
const taskPendingSummaryMaxWait = 30 * time.Minute
