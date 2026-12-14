package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
)

type SshExecutionRecord struct {
	ID           string `json:"id"`
	HostID       string `json:"host_id"`
	HostName     string `json:"host_name"`
	HostIP       string `json:"host_ip"`
	Username     string `json:"username"`
	PlatformUser string `json:"platform_user"`
	Command      string `json:"command"`
	ExecutedAt   string `json:"executed_at"`
}

// @Summary      查询SSH执行历史
// @Description  分页查询SSH命令执行历史记录
// @Tags         SSH执行历史
// @Produce      json
// @Param        page      query  int  false  "Page number (default 1)"
// @Param        per_page  query  int  false  "Items per page (default 10, max 100)"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /ssh-history [get]
func ListSshHistory(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if perPage < 1 || perPage > 100 {
		perPage = 10
	}
	var total int
	DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM ssh_execution_history`).Scan(&total)
	offset := (page - 1) * perPage
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, host_id, host_name, host_ip, username, platform_user, command, executed_at
		FROM ssh_execution_history ORDER BY executed_at DESC LIMIT $1 OFFSET $2`,
		perPage, offset)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var records []SshExecutionRecord
	for rows.Next() {
		var r SshExecutionRecord
		if err := rows.Scan(&r.ID, &r.HostID, &r.HostName, &r.HostIP, &r.Username, &r.PlatformUser, &r.Command, &r.ExecutedAt); err != nil {
			continue
		}
		records = append(records, r)
	}
	if records == nil {
		records = []SshExecutionRecord{}
	}
	pages := total / perPage
	if total%perPage > 0 {
		pages++
	}
	JsonOK(w, map[string]any{
		"records": records,
		"total":   total,
		"pages":   pages,
		"page":    page,
	})
}

// @Summary      创建SSH执行记录
// @Description  记录一条SSH命令执行记录
// @Tags         SSH执行历史
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "SSH execution record"
// @Success      200   {object}  SshExecutionRecord
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /ssh-history [post]
func CreateSshHistory(w http.ResponseWriter, r *http.Request) {
	username := GetUsername(r)
	if username == "" {
		username = r.Header.Get("X-Internal-Username")
	}
	var body struct {
		HostID       string `json:"host_id"`
		HostName     string `json:"host_name"`
		HostIP       string `json:"host_ip"`
		PlatformUser string `json:"platform_user"`
		Command      string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Command == "" {
		JsonError(w, "command required", 400)
		return
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO ssh_execution_history (id, host_id, host_name, host_ip, username, platform_user, command, executed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, body.HostID, body.HostName, body.HostIP, username, body.PlatformUser, body.Command, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, SshExecutionRecord{
		ID: id, HostID: body.HostID, HostName: body.HostName, HostIP: body.HostIP,
		Username: username, PlatformUser: body.PlatformUser, Command: body.Command, ExecutedAt: now,
	})
}
