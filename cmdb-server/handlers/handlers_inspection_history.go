package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
)

type InspectionRecord struct {
	ID         string          `json:"id"`
	UserID     string          `json:"user_id"`
	HostID     string          `json:"host_id"`
	HostName   string          `json:"host_name"`
	HostIP     string          `json:"host_ip"`
	Status     string          `json:"status"`
	Output     json.RawMessage `json:"output" swaggerignore:"true"`
	Error      string          `json:"error"`
	Analysis   string          `json:"analysis"`
	StartedAt  string          `json:"started_at"`
	FinishedAt string          `json:"finished_at"`
	DurationMs int             `json:"duration_ms"`
}

// @Summary      获取巡检历史
// @Description  分页获取巡检历史记录
// @Tags         巡检历史
// @Produce      json
// @Param        page      query  int  false  "Page number (default 1)"
// @Param        page_size query  int  false  "Items per page (default 20, max 100)"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection-history [get]
func ListInspectionHistory(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var total int
	DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM inspection_history`).Scan(&total)
	offset := (page - 1) * pageSize
	rows, err := DB.QueryContext(ctx,
		`SELECT id, user_id, host_id, host_name, host_ip, status, output, error, analysis, started_at, finished_at, duration_ms
		FROM inspection_history ORDER BY started_at DESC LIMIT $1 OFFSET $2`,
		pageSize, offset)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var records []InspectionRecord
	for rows.Next() {
		var rec InspectionRecord
		if err := rows.Scan(&rec.ID, &rec.UserID, &rec.HostID, &rec.HostName, &rec.HostIP, &rec.Status, &rec.Output, &rec.Error, &rec.Analysis, &rec.StartedAt, &rec.FinishedAt, &rec.DurationMs); err != nil {
			continue
		}
		records = append(records, rec)
	}
	if records == nil {
		records = []InspectionRecord{}
	}
	totalPages := total / pageSize
	if total%pageSize > 0 {
		totalPages++
	}
	JsonOK(w, map[string]any{
		"total":       total,
		"page":        page,
		"page_size":   pageSize,
		"total_pages": totalPages,
		"records":     records,
	})
}

// @Summary      创建巡检历史记录
// @Description  创建一条新的巡检历史记录
// @Tags         巡检历史
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Inspection record payload (host_id, host_name, host_ip, status, output, error, analysis, duration_ms)"
// @Success      200   {object}  InspectionRecord
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /inspection-history [post]
func CreateInspectionHistory(w http.ResponseWriter, r *http.Request) {
	userID := r.Header.Get("X-User-ID")
	if userID == "" {
		userID = "system"
	}
	var body struct {
		HostID     string          `json:"host_id"`
		HostName   string          `json:"host_name"`
		HostIP     string          `json:"host_ip"`
		Status     string          `json:"status"`
		Output     json.RawMessage `json:"output" swaggerignore:"true"`
		Error      string          `json:"error"`
		Analysis   string          `json:"analysis"`
		DurationMs int             `json:"duration_ms"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.HostID == "" {
		JsonError(w, "host_id required", 400)
		return
	}
	if body.Status == "" {
		body.Status = "completed"
	}
	if body.Output == nil {
		body.Output = json.RawMessage("{}")
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO inspection_history (id, user_id, host_id, host_name, host_ip, status, output, error, analysis, started_at, finished_at, duration_ms)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		id, userID, body.HostID, body.HostName, body.HostIP, body.Status, body.Output, body.Error, body.Analysis, now, now, body.DurationMs)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, InspectionRecord{
		ID: id, UserID: userID, HostID: body.HostID, HostName: body.HostName, HostIP: body.HostIP,
		Status: body.Status, Output: body.Output, Error: body.Error, Analysis: body.Analysis,
		StartedAt: now, FinishedAt: now, DurationMs: body.DurationMs,
	})
}
