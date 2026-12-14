package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type InspectTask struct {
	ID         string  `json:"id"`
	UserID     string  `json:"user_id"`
	HostID     string  `json:"host_id"`
	HostName   string  `json:"host_name"`
	HostIP     string  `json:"host_ip"`
	Status     string  `json:"status"`
	Error      string  `json:"error"`
	DurationMs int     `json:"duration_ms"`
	CreatedAt  string  `json:"created_at"`
	FinishedAt *string `json:"finished_at"`
}

// @Summary      创建巡检任务
// @Description  创建一个新的巡检任务
// @Tags         巡检任务
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Task payload (host_id, host_name, host_ip)"
// @Success      200   {object}  InspectTask
// @Failure      400   {object}  map[string]string
// @Router       /inspect-tasks [post]
func CreateInspectTask(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		HostID   string `json:"host_id"`
		HostName string `json:"host_name"`
		HostIP   string `json:"host_ip"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.HostID == "" {
		JsonError(w, "host_id required", 400)
		return
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO inspect_tasks (id, user_id, host_id, host_name, host_ip, status, created_at)
		 VALUES ($1,$2,$3,$4,$5,'running',$6)`,
		id, userID, body.HostID, body.HostName, body.HostIP, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, InspectTask{
		ID: id, UserID: userID, HostID: body.HostID, HostName: body.HostName,
		HostIP: body.HostIP, Status: "running", CreatedAt: now,
	})
}

// @Summary      获取巡检任务列表
// @Description  获取巡检任务列表，支持按主机ID和状态筛选
// @Tags         巡检任务
// @Produce      json
// @Param        host_id query  string  false  "Filter by host ID"
// @Param        status  query  string  false  "Filter by status (running/completed/failed)"
// @Success      200  {object}  map[string]any
// @Router       /inspect-tasks [get]
func ListInspectTasks(w http.ResponseWriter, r *http.Request) {
	hostID := r.URL.Query().Get("host_id")
	statusFilter := r.URL.Query().Get("status")

	q := "SELECT id, user_id, host_id, host_name, host_ip, status, error, duration_ms, created_at, finished_at FROM inspect_tasks WHERE 1=1"
	var args []any
	n := 1
	if hostID != "" {
		q += " AND host_id=$" + strconv.Itoa(n)
		args = append(args, hostID)
		n++
	}
	if statusFilter != "" {
		q += " AND status=$" + strconv.Itoa(n)
		args = append(args, statusFilter)
		n++
	}
	q += " ORDER BY created_at DESC LIMIT 50"

	rows, err := DB.QueryContext(r.Context(), q, args...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var tasks []InspectTask
	for rows.Next() {
		var t InspectTask
		var finishedAt *string
		if err := rows.Scan(&t.ID, &t.UserID, &t.HostID, &t.HostName, &t.HostIP, &t.Status, &t.Error, &t.DurationMs, &t.CreatedAt, &finishedAt); err != nil {
			continue
		}
		t.FinishedAt = finishedAt
		tasks = append(tasks, t)
	}
	if tasks == nil {
		tasks = []InspectTask{}
	}
	JsonOK(w, map[string]any{"tasks": tasks})
}

// @Summary      获取巡检任务详情
// @Description  根据ID获取单个巡检任务
// @Tags         巡检任务
// @Produce      json
// @Param        id   path      string  true  "Task ID"
// @Success      200  {object}  InspectTask
// @Failure      404  {object}  map[string]string
// @Router       /inspect-tasks/{id} [get]
func GetInspectTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var t InspectTask
	var finishedAt *string
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, host_id, host_name, host_ip, status, error, duration_ms, created_at, finished_at
		 FROM inspect_tasks WHERE id=$1`, id).Scan(
		&t.ID, &t.UserID, &t.HostID, &t.HostName, &t.HostIP, &t.Status, &t.Error, &t.DurationMs, &t.CreatedAt, &finishedAt)
	if err != nil {
		JsonError(w, "not found", 404)
		return
	}
	t.FinishedAt = finishedAt
	JsonOK(w, t)
}

// @Summary      更新巡检任务
// @Description  更新巡检任务的状态、错误信息和耗时
// @Tags         巡检任务
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Task ID"
// @Param        body  body      object  true  "Fields to update (status, error, duration_ms)"
// @Success      200   {object}  InspectTask
// @Failure      400   {object}  map[string]string
// @Router       /inspect-tasks/{id} [patch]
func UpdateInspectTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Status     *string `json:"status"`
		Error      *string `json:"error"`
		DurationMs *int    `json:"duration_ms"`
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
	if body.Error != nil {
		sets = append(sets, "error=$"+strconv.Itoa(n))
		args = append(args, *body.Error)
		n++
	}
	if body.DurationMs != nil {
		sets = append(sets, "duration_ms=$"+strconv.Itoa(n))
		args = append(args, *body.DurationMs)
		n++
	}
	if body.Status != nil && (*body.Status == "completed" || *body.Status == "failed") {
		sets = append(sets, "finished_at=$"+strconv.Itoa(n))
		args = append(args, time.Now().UTC().Format(time.RFC3339))
		n++
	}
	if len(sets) == 0 {
		JsonError(w, "no fields to update", 400)
		return
	}
	args = append(args, id)
	q := "UPDATE inspect_tasks SET " + strings.Join(sets, ", ") + " WHERE id=$" + strconv.Itoa(n)
	_, err := DB.ExecContext(r.Context(), q, args...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	var t InspectTask
	var finishedAt *string
	DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, host_id, host_name, host_ip, status, error, duration_ms, created_at, finished_at
		 FROM inspect_tasks WHERE id=$1`, id).Scan(
		&t.ID, &t.UserID, &t.HostID, &t.HostName, &t.HostIP, &t.Status, &t.Error, &t.DurationMs, &t.CreatedAt, &finishedAt)
	t.FinishedAt = finishedAt
	JsonOK(w, t)
}
