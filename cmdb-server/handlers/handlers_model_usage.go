package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
)

// @Summary      记录模型用量
// @Description  记录一次模型使用量（Token消耗）
// @Tags         模型用量
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Usage payload (model, prompt_tokens, completion_tokens, total_tokens, source)"
// @Success      200   {object}  map[string]string
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /model-usage/record [post]
func RecordModelUsage(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		Model            string `json:"model"`
		PromptTokens     int    `json:"prompt_tokens"`
		CompletionTokens int    `json:"completion_tokens"`
		TotalTokens      int    `json:"total_tokens"`
		Source           string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Model == "" {
		JsonError(w, "model required", 400)
		return
	}
	if body.Source == "" {
		body.Source = "chat"
	}
	id := uuid.New().String()
	now := time.Now().UTC()
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO model_usage (id, user_id, model, prompt_tokens, completion_tokens, total_tokens, source, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, userID, body.Model, body.PromptTokens, body.CompletionTokens, body.TotalTokens, body.Source, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]string{"id": id})
}

// @Summary      模型用量统计
// @Description  获取按模型聚合的Token用量统计
// @Tags         模型用量
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /model-usage/stats [get]
func ModelUsageStats(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	rows, err := DB.QueryContext(r.Context(),
		`SELECT model, SUM(prompt_tokens), SUM(completion_tokens), SUM(total_tokens), COUNT(*), MAX(created_at)
		FROM model_usage WHERE user_id=$1 GROUP BY model ORDER BY SUM(total_tokens) DESC`, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var models []map[string]any
	grandTotal := 0
	for rows.Next() {
		var model string
		var promptSum, completionSum, tokenSum, count int64
		var lastUsed sql.NullString
		if err := rows.Scan(&model, &promptSum, &completionSum, &tokenSum, &count, &lastUsed); err != nil {
			continue
		}
		grandTotal += int(tokenSum)
		m := map[string]any{
			"model":             model,
			"prompt_tokens":     promptSum,
			"completion_tokens": completionSum,
			"total_tokens":      tokenSum,
			"call_count":        count,
		}
		if lastUsed.Valid {
			m["last_used"] = lastUsed.String
		}
		models = append(models, m)
	}
	if models == nil {
		models = []map[string]any{}
	}
	JsonOK(w, map[string]any{
		"models":       models,
		"total_tokens": grandTotal,
	})
}

// @Summary      模型用量按日统计
// @Description  获取最近N天的每日Token用量明细（默认7天）
// @Tags         模型用量
// @Produce      json
// @Param        days  query  int  false  "Number of days (default 7, max 365)"
// @Success      200   {object}  map[string]any
// @Failure      500   {object}  map[string]string
// @Router       /model-usage/daily [get]
func ModelUsageDaily(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	days := 7
	if d, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && d > 0 && d <= 365 {
		days = d
	}
	var totalTokens int
	type dailyEntry struct {
		Date   string           `json:"date"`
		Models []map[string]any `json:"models"`
		Total  int              `json:"total"`
	}
	var result []dailyEntry
	now := time.Now()
	for i := days - 1; i >= 0; i-- {
		date := now.AddDate(0, 0, -i).Format("2006-01-02")
		rows, err := DB.QueryContext(r.Context(),
			`SELECT model, SUM(prompt_tokens), SUM(completion_tokens), SUM(total_tokens), COUNT(*)
			FROM model_usage WHERE user_id=$1 AND created_at::date=$2::date
			GROUP BY model ORDER BY SUM(total_tokens) DESC`, userID, date)
		if err != nil {
			continue
		}
		var models []map[string]any
		dayTotal := 0
		for rows.Next() {
			var model string
			var promptSum, completionSum, tokenSum, count int64
			if err := rows.Scan(&model, &promptSum, &completionSum, &tokenSum, &count); err != nil {
				continue
			}
			dayTotal += int(tokenSum)
			models = append(models, map[string]any{
				"model":             model,
				"prompt_tokens":     promptSum,
				"completion_tokens": completionSum,
				"total_tokens":      tokenSum,
				"call_count":        count,
			})
		}
		rows.Close()
		if models == nil {
			models = []map[string]any{}
		}
		result = append(result, dailyEntry{Date: date, Models: models, Total: dayTotal})
		totalTokens += dayTotal
	}
	JsonOK(w, map[string]any{
		"daily":        result,
		"total_tokens": totalTokens,
	})
}
