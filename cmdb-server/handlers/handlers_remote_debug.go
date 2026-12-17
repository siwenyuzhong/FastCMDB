package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type RemoteDebugHostResult struct {
	HostID     string `json:"host_id"`
	HostName   string `json:"host_name"`
	HostIP     string `json:"host_ip"`
	Status     string `json:"status"`
	Output     string `json:"output"`
	Error      string `json:"error"`
	ReturnCode *int   `json:"return_code"`
}

type RemoteDebugTask struct {
	ID          string                  `json:"id"`
	UserID      string                  `json:"user_id"`
	ScriptID    string                  `json:"script_id"`
	ScriptName  string                  `json:"script_name"`
	ScriptType  string                  `json:"script_type"`
	Content     string                  `json:"content"`
	HostIDs     []string                `json:"host_ids"`
	HostResults []RemoteDebugHostResult `json:"host_results"`
	ParamValues map[string]interface{}  `json:"param_values"`
	Status      string                  `json:"status"`
	CreatedAt   string                  `json:"created_at"`
	FinishedAt  *string                 `json:"finished_at"`
}

func scanRemoteDebugTask(scanner interface {
	Scan(dest ...any) error
}) (RemoteDebugTask, error) {
	var t RemoteDebugTask
	var hostIDsJSON, hostResultsJSON, paramValuesJSON sql.NullString
	var finishedAt sql.NullString
	err := scanner.Scan(&t.ID, &t.UserID, &t.ScriptID, &t.ScriptName, &t.ScriptType, &t.Content,
		&hostIDsJSON, &hostResultsJSON, &paramValuesJSON, &t.Status, &t.CreatedAt, &finishedAt)
	if err != nil {
		return t, err
	}
	if hostIDsJSON.Valid && hostIDsJSON.String != "" {
		json.Unmarshal([]byte(hostIDsJSON.String), &t.HostIDs)
	}
	if hostResultsJSON.Valid && hostResultsJSON.String != "" {
		json.Unmarshal([]byte(hostResultsJSON.String), &t.HostResults)
	}
	for i := range t.HostResults {
		t.HostResults[i].Output = RedactPasswordPlaintexts(t.HostResults[i].Output)
		t.HostResults[i].Error = RedactPasswordPlaintexts(t.HostResults[i].Error)
	}
	if paramValuesJSON.Valid && paramValuesJSON.String != "" {
		json.Unmarshal([]byte(paramValuesJSON.String), &t.ParamValues)
	}
	if t.HostIDs == nil {
		t.HostIDs = []string{}
	}
	if t.HostResults == nil {
		t.HostResults = []RemoteDebugHostResult{}
	}
	if t.ParamValues == nil {
		t.ParamValues = map[string]interface{}{}
	}
	if finishedAt.Valid {
		t.FinishedAt = &finishedAt.String
	}
	return t, nil
}

// @Summary      创建远程调试任务
// @Description  在选定主机上创建新的远程调试任务
// @Tags         远程调试
// @Accept       json
// @Produce      json
// @Success      200  {object}  RemoteDebugTask
// @Failure      400  {object}  map[string]string
// @Router       /remote-debug-tasks [post]
func CreateRemoteDebugTask(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		ScriptID    string                 `json:"script_id"`
		ScriptName  string                 `json:"script_name"`
		ScriptType  string                 `json:"script_type"`
		Content     string                 `json:"content"`
		HostIDs     []string               `json:"host_ids"`
		ParamValues map[string]interface{} `json:"param_values"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.ScriptType == "" {
		body.ScriptType = "python"
	}
	if len(body.HostIDs) == 0 {
		JsonError(w, "host_ids is required", 400)
		return
	}
	if body.ParamValues == nil {
		body.ParamValues = map[string]interface{}{}
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	hostIDsJSON, _ := json.Marshal(body.HostIDs)
	paramValuesJSON, _ := json.Marshal(body.ParamValues)
	hostResults := make([]RemoteDebugHostResult, 0)
	for _, hid := range body.HostIDs {
		hostResults = append(hostResults, RemoteDebugHostResult{
			HostID: hid,
			Status: "pending",
		})
	}
	hostResultsJSON, _ := json.Marshal(hostResults)

	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO remote_debug_tasks (id, user_id, script_id, script_name, script_type, content, host_ids, host_results, param_values, status, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9::jsonb,'running',$10)`,
		id, userID, body.ScriptID, body.ScriptName, body.ScriptType, body.Content,
		string(hostIDsJSON), string(hostResultsJSON), string(paramValuesJSON), now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	task, _ := scanRemoteDebugTask(DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, host_ids, host_results, param_values, status, created_at, finished_at
		 FROM remote_debug_tasks WHERE id=$1`, id))
	JsonOK(w, task)
}

// @Summary      获取远程调试任务
// @Description  根据ID获取单个远程调试任务
// @Tags         远程调试
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Task ID"
// @Success      200  {object}  RemoteDebugTask
// @Failure      404  {object}  map[string]string
// @Router       /remote-debug-tasks/{id} [get]
// @Router       /remote-debug/{id} [get]
func GetRemoteDebugTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	task, err := scanRemoteDebugTask(DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, host_ids, host_results, param_values, status, created_at, finished_at
		 FROM remote_debug_tasks WHERE id=$1`, id))
	if err != nil {
		JsonError(w, "not found", 404)
		return
	}
	JsonOK(w, task)
}

// @Summary      取消远程调试任务
// @Description  终止正在运行的远程调试任务：中断 SSH 会话并在目标主机上结束远端进程，任务标记为已取消
// @Tags         远程调试
// @Produce      json
// @Param        id   path  string  true  "任务ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /remote-debug/{id} [delete]
func CancelRemoteDebugTask(w http.ResponseWriter, r *http.Request) {
	taskID := mux.Vars(r)["id"]
	if taskID == "" {
		JsonError(w, "task id is required", 400)
		return
	}
	if DB == nil {
		JsonError(w, "数据库不可用", 500)
		return
	}

	// 1. 终止真正在跑的 SSH 会话（远端进程随之收到 SIGKILL）
	running := DebugTasks.Cancel(debugKindRemote, taskID)

	// 2. 记录取消状态；各主机结果由执行协程收尾时写回
	var marked bool
	if res, err := DB.ExecContext(r.Context(),
		`UPDATE remote_debug_tasks SET status='cancelled', finished_at=now() WHERE id=$1 AND status='running'`,
		taskID); err != nil {
		JsonError(w, err.Error(), 500)
		return
	} else {
		rows, _ := res.RowsAffected()
		marked = rows > 0
	}

	if !running && !marked {
		JsonError(w, "远程调试任务不存在或已结束", 404)
		return
	}
	JsonOK(w, map[string]any{"message": "取消成功", "cancelled": running})
}

// @Summary      列出运行中的远程调试任务
// @Description  列出所有当前正在运行的远程调试任务
// @Tags         远程调试
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any  "items: []RemoteDebugTask"
// @Router       /remote-debug-tasks/running [get]
// @Router       /remote-debug/running [get]
func ListRunningRemoteDebugTasks(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, host_ids, host_results, param_values, status, created_at, finished_at
		 FROM remote_debug_tasks WHERE status='running' ORDER BY created_at DESC`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var tasks []RemoteDebugTask
	for rows.Next() {
		t, err := scanRemoteDebugTask(rows)
		if err != nil {
			continue
		}
		tasks = append(tasks, t)
	}
	if tasks == nil {
		tasks = []RemoteDebugTask{}
	}
	JsonOK(w, map[string]any{"items": tasks})
}

// @Summary      列出远程调试历史
// @Description  分页列出已完成的远程调试任务；q 可按 task_id / 脚本名称 / 执行参数模糊查询
// @Tags         远程调试
// @Accept       json
// @Produce      json
// @Param        page      query     int  false  "Page number"
// @Param        page_size  query     int  false  "Page size"
// @Param        q          query     string false "Fuzzy search: task id / script name / input params"
// @Success      200  {object}  map[string]any  "items: []RemoteDebugTask, total, page, page_size, total_pages"
// @Router       /remote-debug-tasks/history [get]
// @Router       /remote-debug/history [get]
func ListRemoteDebugHistory(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	// 上限 500：与前端调试历史的“每页 100/200/500 条”保持一致
	if pageSize < 1 || pageSize > 500 {
		pageSize = 10
	}

	conditions := []string{"status != 'running'"}
	args := []any{}
	if cond, likeArgs := fuzzyHistoryClause(r.URL.Query().Get("q"), "param_values", 1); cond != "" {
		conditions = append(conditions, cond)
		args = append(args, likeArgs...)
	}
	whereSQL := " WHERE " + strings.Join(conditions, " AND ")

	var total int
	DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM remote_debug_tasks`+whereSQL, args...).Scan(&total)

	limitIdx, offsetIdx := len(args)+1, len(args)+2
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, host_ids, host_results, param_values, status, created_at, finished_at
		 FROM remote_debug_tasks`+whereSQL+fmt.Sprintf(` ORDER BY created_at DESC LIMIT $%d OFFSET $%d`, limitIdx, offsetIdx),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var tasks []RemoteDebugTask
	for rows.Next() {
		t, err := scanRemoteDebugTask(rows)
		if err != nil {
			continue
		}
		tasks = append(tasks, t)
	}
	if tasks == nil {
		tasks = []RemoteDebugTask{}
	}
	totalPages := total / pageSize
	if total%pageSize > 0 {
		totalPages++
	}
	JsonOK(w, map[string]any{
		"items":       tasks,
		"total":       total,
		"page":        page,
		"page_size":   pageSize,
		"total_pages": totalPages,
	})
}

// @Summary      更新远程调试任务
// @Description  更新远程调试任务的状态或主机结果
// @Tags         远程调试
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Task ID"
// @Success      200  {object}  RemoteDebugTask
// @Failure      400  {object}  map[string]string
// @Router       /remote-debug-tasks/{id} [patch]
func UpdateRemoteDebugTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Status      *string                  `json:"status"`
		HostResults *[]RemoteDebugHostResult `json:"host_results"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	if body.Status != nil && *body.Status == "completed" && body.HostResults == nil {
		now := time.Now().UTC().Format(time.RFC3339)
		_, err := DB.ExecContext(r.Context(),
			`UPDATE remote_debug_tasks SET status=$1, finished_at=$2 WHERE id=$3`,
			*body.Status, now, id)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	} else if body.HostResults != nil {
		hostResultsJSON, _ := json.Marshal(body.HostResults)
		hostResultsText := RedactPasswordPlaintexts(string(hostResultsJSON))
		if body.Status != nil && *body.Status == "completed" {
			now := time.Now().UTC().Format(time.RFC3339)
			_, err := DB.ExecContext(r.Context(),
				`UPDATE remote_debug_tasks SET host_results=$1::jsonb, status=$2, finished_at=$3 WHERE id=$4`,
				hostResultsText, *body.Status, now, id)
			if err != nil {
				JsonError(w, err.Error(), 500)
				return
			}
		} else {
			_, err := DB.ExecContext(r.Context(),
				`UPDATE remote_debug_tasks SET host_results=$1::jsonb WHERE id=$2`,
				hostResultsText, id)
			if err != nil {
				JsonError(w, err.Error(), 500)
				return
			}
		}
	}

	task, _ := scanRemoteDebugTask(DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, host_ids, host_results, param_values, status, created_at, finished_at
		 FROM remote_debug_tasks WHERE id=$1`, id))
	JsonOK(w, task)
}
