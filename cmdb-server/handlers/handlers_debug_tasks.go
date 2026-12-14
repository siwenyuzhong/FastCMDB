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

type DebugTask struct {
	ID          string  `json:"id"`
	UserID      string  `json:"user_id"`
	ScriptID    string  `json:"script_id"`
	ScriptName  string  `json:"script_name"`
	ScriptType  string  `json:"script_type"`
	Content     string  `json:"content"`
	InputParams string  `json:"input_params"`
	Status      string  `json:"status"`
	Output      string  `json:"output"`
	Error       string  `json:"error"`
	ReturnCode  *int    `json:"return_code"`
	StartedAt   string  `json:"started_at"`
	FinishedAt  *string `json:"finished_at"`
}

func scanDebugTask(scanner interface {
	Scan(dest ...any) error
}) (DebugTask, error) {
	var t DebugTask
	var returnCode sql.NullInt64
	var finishedAt sql.NullString
	err := scanner.Scan(&t.ID, &t.UserID, &t.ScriptID, &t.ScriptName, &t.ScriptType, &t.Content, &t.InputParams, &t.Status, &t.Output, &t.Error, &returnCode, &t.StartedAt, &finishedAt)
	if returnCode.Valid {
		v := int(returnCode.Int64)
		t.ReturnCode = &v
	}
	if finishedAt.Valid {
		t.FinishedAt = &finishedAt.String
	}
	return t, err
}

// @Summary      创建调试任务
// @Description  创建一个新的调试任务，并将状态设置为运行中
// @Tags         调试任务
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Debug task payload (script_id, script_name, script_type, content)"
// @Success      200   {object}  DebugTask
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /debug-tasks [post]
func CreateDebugTask(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		ScriptID    string `json:"script_id"`
		ScriptName  string `json:"script_name"`
		ScriptType  string `json:"script_type"`
		Content     string `json:"content"`
		InputParams string `json:"input_params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.ScriptType == "" {
		body.ScriptType = "python"
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO debug_tasks (id, user_id, script_id, script_name, script_type, content, input_params, status, started_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,'running',$8)`,
		id, userID, body.ScriptID, body.ScriptName, body.ScriptType, body.Content, body.InputParams, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	task, _ := scanDebugTask(DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, input_params, status, output, error, return_code, started_at, finished_at
		 FROM debug_tasks WHERE id=$1`, id))
	JsonOK(w, task)
}

// @Summary      获取运行中的调试任务
// @Description  获取所有状态为运行中的调试任务
// @Tags         调试任务
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /debug-tasks/running [get]
func ListRunningDebugTasks(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, input_params, status, output, error, return_code, started_at, finished_at
		 FROM debug_tasks WHERE status='running' ORDER BY started_at DESC`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var tasks []DebugTask
	for rows.Next() {
		t, err := scanDebugTask(rows)
		if err != nil {
			continue
		}
		tasks = append(tasks, t)
	}
	if tasks == nil {
		tasks = []DebugTask{}
	}
	JsonOK(w, map[string]any{"items": tasks})
}

// fuzzyHistoryClause 构造调试历史的模糊查询条件（不含 WHERE/AND 关键字）。
// q 同时匹配任务 ID、脚本名称和执行参数列（paramsCol），三者任一包含关键字即命中，
// 使用 ILIKE 做大小写不敏感的子串匹配。占位符从 startIdx 开始编号。
func fuzzyHistoryClause(q, paramsCol string, startIdx int) (string, []any) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "", nil
	}
	like := "%" + q + "%"
	return fmt.Sprintf("(id::text ILIKE $%d OR COALESCE(script_name, '') ILIKE $%d OR COALESCE(%s, '') ILIKE $%d)",
		startIdx, startIdx+1, paramsCol, startIdx+2), []any{like, like, like}
}

// @Summary      获取调试任务历史
// @Description  获取分页的调试任务历史记录，支持按脚本ID筛选；q 可按 task_id / 脚本名称 / 执行参数模糊查询
// @Tags         调试任务
// @Produce      json
// @Param        page      query  int  false  "Page number (default 1)"
// @Param        page_size query  int  false  "Items per page (default 10, max 100)"
// @Param        script_id query  string false "Filter by script ID"
// @Param        q         query  string false "Fuzzy search: task id / script name / input params"
// @Success      200  {object}  map[string]any
// @Router       /debug-tasks/history [get]
func ListDebugTaskHistory(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 10
	}

	conditions := []string{}
	args := []any{}
	if scriptID := r.URL.Query().Get("script_id"); scriptID != "" {
		args = append(args, scriptID)
		conditions = append(conditions, fmt.Sprintf("script_id=$%d", len(args)))
	}
	if cond, likeArgs := fuzzyHistoryClause(r.URL.Query().Get("q"), "input_params", len(args)+1); cond != "" {
		conditions = append(conditions, cond)
		args = append(args, likeArgs...)
	}
	whereSQL := ""
	if len(conditions) > 0 {
		whereSQL = " WHERE " + strings.Join(conditions, " AND ")
	}

	var total int
	DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM debug_tasks`+whereSQL, args...).Scan(&total)

	limitIdx, offsetIdx := len(args)+1, len(args)+2
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, input_params, status, output, error, return_code, started_at, finished_at
		 FROM debug_tasks`+whereSQL+fmt.Sprintf(` ORDER BY started_at DESC LIMIT $%d OFFSET $%d`, limitIdx, offsetIdx),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var tasks []DebugTask
	for rows.Next() {
		t, err := scanDebugTask(rows)
		if err != nil {
			continue
		}
		tasks = append(tasks, t)
	}
	if tasks == nil {
		tasks = []DebugTask{}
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

// @Summary      获取调试任务详情
// @Description  根据ID获取单个调试任务
// @Tags         调试任务
// @Produce      json
// @Param        id   path      string  true  "Task ID"
// @Success      200  {object}  DebugTask
// @Failure      404  {object}  map[string]string
// @Router       /debug-tasks/{id} [get]
func GetDebugTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	task, err := scanDebugTask(DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, input_params, status, output, error, return_code, started_at, finished_at
		 FROM debug_tasks WHERE id=$1`, id))
	if err != nil {
		JsonError(w, "not found", 404)
		return
	}
	JsonOK(w, task)
}

// @Summary      更新调试任务
// @Description  更新调试任务的状态、输出、错误信息和返回码
// @Tags         调试任务
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Task ID"
// @Param        body  body      object  true  "Fields to update (status, output, error, return_code)"
// @Success      200   {object}  DebugTask
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /debug-tasks/{id} [patch]
func UpdateDebugTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Status     *string `json:"status"`
		Output     *string `json:"output"`
		Error      *string `json:"error"`
		ReturnCode *int    `json:"return_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	var sets []string
	var args []any
	n := 1
	if body.Status != nil {
		sets = append(sets, "status=$"+strconv.Itoa(n))
		args = append(args, *body.Status)
		n++
	}
	if body.Output != nil {
		sets = append(sets, "output=$"+strconv.Itoa(n))
		args = append(args, *body.Output)
		n++
	}
	if body.Error != nil {
		sets = append(sets, "error=$"+strconv.Itoa(n))
		args = append(args, *body.Error)
		n++
	}
	if body.ReturnCode != nil {
		sets = append(sets, "return_code=$"+strconv.Itoa(n))
		args = append(args, *body.ReturnCode)
		n++
	}
	if body.Status != nil && (*body.Status == "completed" || *body.Status == "failed" || *body.Status == "cancelled") {
		sets = append(sets, "finished_at=$"+strconv.Itoa(n))
		args = append(args, time.Now().UTC().Format(time.RFC3339))
		n++
	}
	if len(sets) == 0 {
		JsonError(w, "no fields to update", 400)
		return
	}
	args = append(args, id)
	q := "UPDATE debug_tasks SET " + strings.Join(sets, ", ") + " WHERE id=$" + strconv.Itoa(n)
	_, err := DB.ExecContext(r.Context(), q, args...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	task, _ := scanDebugTask(DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, input_params, status, output, error, return_code, started_at, finished_at
		 FROM debug_tasks WHERE id=$1`, id))
	JsonOK(w, task)
}

// @Summary      取消调试任务
// @Description  将调试任务标记为已取消
// @Tags         调试任务
// @Produce      json
// @Param        id   path      string  true  "Task ID"
// @Success      200  {object}  map[string]bool
// @Failure      500  {object}  map[string]string
// @Router       /debug-tasks/{id} [delete]
func DeleteDebugTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := DB.ExecContext(r.Context(), `UPDATE debug_tasks SET status='cancelled', error='用户取消', finished_at=$1 WHERE id=$2`, time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]bool{"ok": true})
}
