package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type ComplianceResult struct {
	ID                string `json:"id"`
	JobID             string `json:"job_id"`
	ModelDefinitionID string `json:"model_definition_id"`
	FieldName         string `json:"field_name"`
	FieldType         string `json:"field_type"`
	FieldLabel        string `json:"field_label"`
	InstanceID        string `json:"instance_id"`
	InstanceName      string `json:"instance_name"`
	Expected          string `json:"expected"`
	Actual            string `json:"actual"`
	Status            string `json:"status"`
	CreatedAt         string `json:"created_at"`
}

func ComplianceCheckDDL() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS data_compliance_check_results (
			id TEXT PRIMARY KEY,
			job_id TEXT NOT NULL REFERENCES async_jobs(id) ON DELETE CASCADE,
			model_definition_id TEXT NOT NULL,
			field_name TEXT NOT NULL,
			field_type TEXT DEFAULT '',
			field_label TEXT DEFAULT '',
			instance_id TEXT DEFAULT '',
			instance_name TEXT DEFAULT '',
			expected TEXT DEFAULT '',
			actual TEXT DEFAULT '',
			status TEXT DEFAULT 'invalid',
			created_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE INDEX IF NOT EXISTS idx_compliance_job_id ON data_compliance_check_results(job_id)`,
	}
}

// @Summary      获取合规检查任务列表
// @Description  分页获取数据合规检查任务列表
// @Tags         数据合规
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any  "items: []ComplianceResult"
// @Router       /model-instances/compliance/jobs [get]
func ListComplianceJobs(w http.ResponseWriter, r *http.Request) {
	modelDefID := r.URL.Query().Get("model_definition_id")
	if modelDefID == "" {
		JsonError(w, "model_definition_id required", 400)
		return
	}

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	offset := (page - 1) * pageSize

	var total int
	DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) FROM async_jobs WHERE type='data_compliance_check' AND model_id=$1`,
		modelDefID).Scan(&total)

	rows, err := DB.QueryContext(r.Context(), `
		SELECT id, user_id, username, type, status, model_id, total_count, success_count, fail_count, errors,
		       to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'),
		       CASE WHEN completed_at IS NOT NULL THEN to_char(completed_at, 'YYYY-MM-DD HH24:MI:SS') ELSE NULL END
		FROM async_jobs WHERE type='data_compliance_check' AND model_id=$1
		ORDER BY created_at DESC LIMIT $2 OFFSET $3
	`, modelDefID, pageSize, offset)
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
			&j.CreatedAt, &completedAt); err != nil {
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

	JsonOK(w, map[string]any{
		"records": records,
		"total":   total,
		"page":    page,
	})
}

// @Summary      获取最近的合规检查任务
// @Description  获取指定模型最近一次的合规检查任务
// @Tags         数据合规
// @Accept       json
// @Produce      json
// @Param        model_id  query     string  true  "Model ID"
// @Success      200  {object}  ComplianceResult
// @Failure      404  {object}  map[string]string
// @Router       /model-instances/compliance/latest [get]
func GetLatestComplianceJob(w http.ResponseWriter, r *http.Request) {
	modelDefID := r.URL.Query().Get("model_definition_id")
	if modelDefID == "" {
		JsonError(w, "model_definition_id required", 400)
		return
	}

	var j AsyncJob
	var errorsRaw sql.NullString
	var completedAt sql.NullString
	err := DB.QueryRowContext(r.Context(), `
		SELECT id, user_id, username, type, status, model_id, total_count, success_count, fail_count, errors,
		       to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'),
		       CASE WHEN completed_at IS NOT NULL THEN to_char(completed_at, 'YYYY-MM-DD HH24:MI:SS') ELSE NULL END
		FROM async_jobs WHERE type='data_compliance_check' AND model_id=$1
		ORDER BY created_at DESC LIMIT 1
	`, modelDefID).Scan(&j.ID, &j.UserID, &j.Username, &j.Type, &j.Status,
		&j.ModelID, &j.TotalCount, &j.SuccessCount, &j.FailCount, &errorsRaw,
		&j.CreatedAt, &completedAt)
	if err == sql.ErrNoRows {
		JsonOK(w, map[string]any{"job": nil})
		return
	}
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if errorsRaw.Valid {
		j.Errors = json.RawMessage(errorsRaw.String)
	}
	if completedAt.Valid {
		j.CompletedAt = &completedAt.String
	}

	JsonOK(w, map[string]any{"job": j})
}

// @Summary      启动数据合规检查
// @Description  触发指定模型的数据合规检查任务
// @Tags         数据合规
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Router       /model-instances/compliance/start [post]
func StartDataComplianceCheck(w http.ResponseWriter, r *http.Request) {
	modelDefID := r.URL.Query().Get("model_definition_id")
	if modelDefID == "" {
		JsonError(w, "model_definition_id required", 400)
		return
	}

	userID := GetUserID(r)
	username := GetUsername(r)
	now := time.Now().UTC()
	jobID := uuid.New().String()
	payload := map[string]string{"model_definition_id": modelDefID}
	payloadJSON, _ := json.Marshal(payload)

	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO async_jobs (id, user_id, username, type, status, model_id, payload, total_count, created_at)
		VALUES ($1,$2,$3,'data_compliance_check','pending',$4,$5,0,$6)`,
		jobID, userID, username, modelDefID, payloadJSON, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	JsonOK(w, map[string]any{
		"job_id":  jobID,
		"status":  "pending",
		"message": "数据合规性检查已启动",
	})
}

// @Summary      获取合规检查结果
// @Description  获取数据合规检查的结果详情
// @Tags         数据合规
// @Accept       json
// @Produce      json
// @Param        job_id  path      string  true  "Job ID"
// @Success      200     {object}  map[string]any
// @Failure      404     {object}  map[string]string
// @Router       /model-instances/compliance/results/{job_id} [get]
func GetDataComplianceResults(w http.ResponseWriter, r *http.Request) {
	jobID := mux.Vars(r)["job_id"]
	if jobID == "" {
		JsonError(w, "job_id required", 400)
		return
	}

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	offset := (page - 1) * pageSize
	statusFilter := r.URL.Query().Get("status")

	var total int
	countQuery := `SELECT COUNT(*) FROM data_compliance_check_results WHERE job_id=$1`
	args := []any{jobID}
	if statusFilter != "" {
		countQuery += ` AND status=$2`
		args = append(args, statusFilter)
	}
	DB.QueryRowContext(r.Context(), countQuery, args...).Scan(&total)

	query := `SELECT id, job_id, model_definition_id, field_name, field_type, field_label,
		instance_id, instance_name, expected, actual, status,
		to_char(created_at, 'YYYY-MM-DD HH24:MI:SS') FROM data_compliance_check_results WHERE job_id=$1`
	var queryArgs []any
	queryArgs = append(queryArgs, jobID)
	argIdx := 2
	if statusFilter != "" {
		query += fmt.Sprintf(" AND status=$%d", argIdx)
		queryArgs = append(queryArgs, statusFilter)
		argIdx++
	}
	query += fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", argIdx, argIdx+1)
	queryArgs = append(queryArgs, pageSize, offset)

	rows, err := DB.QueryContext(r.Context(), query, queryArgs...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var results []ComplianceResult
	for rows.Next() {
		var cr ComplianceResult
		if err := rows.Scan(&cr.ID, &cr.JobID, &cr.ModelDefinitionID, &cr.FieldName,
			&cr.FieldType, &cr.FieldLabel, &cr.InstanceID, &cr.InstanceName,
			&cr.Expected, &cr.Actual, &cr.Status, &cr.CreatedAt); err != nil {
			continue
		}
		results = append(results, cr)
	}
	if results == nil {
		results = []ComplianceResult{}
	}

	JsonOK(w, map[string]any{
		"items":    results,
		"total":    total,
		"page":     page,
		"per_page": pageSize,
	})
}

func processDataComplianceCheck(ctx context.Context, job *AsyncJob) {
	// 检查过程中的异常统一走 failWith，便于后续把失败原因一并写进 errors。
	failWith := func(msg string) {
		markJobFailed(job.ID, msg)
	}

	var payload struct {
		ModelDefinitionID string `json:"model_definition_id"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		failWith(fmt.Sprintf("解析请求失败: %v", err))
		return
	}

	modelDefID := payload.ModelDefinitionID
	if modelDefID == "" {
		failWith("model_definition_id 为空")
		return
	}

	// Get model definition with fields
	var ms ModelSetting
	var fieldsRaw json.RawMessage
	var modelName string
	err := DB.QueryRowContext(ctx,
		`SELECT id, model_id, name, fields FROM model_settings WHERE id=$1`, modelDefID,
	).Scan(&ms.ID, &ms.ModelID, &modelName, &fieldsRaw)
	if err != nil {
		failWith(fmt.Sprintf("模型不存在: %v", err))
		return
	}
	ms.Fields = fieldsRaw

	fields := parseFields(fieldsRaw)

	// Find unique key field names for display
	var uniqueFields []string
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if toBool(f["unique"]) {
			uniqueFields = append(uniqueFields, toStr(f["name"]))
		}
	}

	// Get all instances
	tableName := GetPerInstanceTableName(&ms)
	var totalInstances int
	DB.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tableName)).Scan(&totalInstances)

	if totalInstances == 0 {
		DB.ExecContext(ctx, `UPDATE async_jobs SET status='completed', total_count=0, success_count=0, fail_count=0, completed_at=NOW() WHERE id=$1`, job.ID)
		return
	}

	DB.ExecContext(ctx, `UPDATE async_jobs SET total_count=$1 WHERE id=$2`, totalInstances, job.ID)

	rows, err := DB.QueryContext(ctx, fmt.Sprintf(`SELECT id, data FROM %s ORDER BY id`, tableName))
	if err != nil {
		markJobFailed(job.ID, fmt.Sprintf("查询实例失败: %v", err))
		return
	}
	defer rows.Close()

	// 按实例汇总无效字段，检查结束时写进 async_jobs.errors，供「执行详情」展示。
	var invalidCount int
	var totalChecked int
	issues := make([]*instanceIssue, 0)
	issueByInstance := make(map[string]*instanceIssue)

	for rows.Next() {
		var instanceID string
		var dataJSON json.RawMessage
		if err := rows.Scan(&instanceID, &dataJSON); err != nil {
			continue
		}

		var dataMap map[string]any
		if err := json.Unmarshal(dataJSON, &dataMap); err != nil {
			continue
		}

		instanceName := ""
		// Use unique key field value first
		for _, uf := range uniqueFields {
			if v, ok := dataMap[uf]; ok && v != nil && fmt.Sprintf("%v", v) != "" {
				instanceName = fmt.Sprintf("%v", v)
				break
			}
		}
		if instanceName == "" {
			if name, ok := dataMap["name"].(string); ok {
				instanceName = name
			} else if label, ok := dataMap["label"].(string); ok {
				instanceName = label
			} else if title, ok := dataMap["title"].(string); ok {
				instanceName = title
			} else {
				instanceName = instanceID
			}
		}

		for _, raw := range fields {
			f, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			fname := toStr(f["name"])
			ftype := toStr(f["type"])
			flabel := toStr(f["label"])
			if flabel == "" {
				flabel = fname
			}

			val, hasVal := dataMap[fname]
			if !hasVal || val == nil {
				continue
			}
			// Skip empty string values for non-required fields (e.g. system auto fields)
			if s, ok := val.(string); ok && s == "" && !toBool(f["required"]) {
				continue
			}

			checkResult := validateFieldValue(fname, ftype, flabel, val, f)
			if checkResult != nil {
				invalidCount++
				issue := issueByInstance[instanceID]
				if issue == nil {
					issue = &instanceIssue{InstanceID: instanceID, InstanceName: instanceName}
					issueByInstance[instanceID] = issue
					issues = append(issues, issue)
				}
				issue.Count++
				if len(issue.Fields) < 20 {
					issue.Fields = append(issue.Fields, flabel)
				}
				// 明细表全量写入；errors 里按实例汇总，不随无效数线性膨胀
				resultID := uuid.New().String()
				now := time.Now().UTC()
				actualDisplay := checkResult.actual
				if actualDisplay == "" {
					actualDisplay = "(空)"
				}
				DB.ExecContext(ctx,
					`INSERT INTO data_compliance_check_results (id, job_id, model_definition_id, field_name, field_type, field_label, instance_id, instance_name, expected, actual, status, created_at)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'invalid',$11)`,
					resultID, job.ID, modelDefID, fname, ftype, flabel,
					instanceID, instanceName, checkResult.expected, actualDisplay, now)
			}
		}

		totalChecked++
		if totalChecked%50 == 0 {
			DB.ExecContext(ctx, `UPDATE async_jobs SET success_count=GREATEST($1,0), fail_count=$2 WHERE id=$3`,
				totalChecked-invalidCount, invalidCount, job.ID)
		}

		select {
		case <-ctx.Done():
			DB.ExecContext(ctx, `UPDATE async_jobs SET status='failed', success_count=GREATEST($1,0), fail_count=$2, errors=$4::jsonb WHERE id=$3`,
				totalChecked-invalidCount, invalidCount, job.ID,
				complianceJobErrors(job.ID, modelDefID, modelName, "检查被中断", totalChecked, invalidCount, issues))
			return
		default:
		}
	}

	DB.ExecContext(ctx, `UPDATE async_jobs SET status='completed', success_count=GREATEST($1,0), fail_count=$2, errors=$4::jsonb, completed_at=NOW() WHERE id=$3`,
		totalChecked-invalidCount, invalidCount, job.ID,
		complianceJobErrors(job.ID, modelDefID, modelName, "", totalChecked, invalidCount, issues))

	log.Printf("[compliance] check completed for model %s: %d instances, %d invalid", modelName, totalChecked, invalidCount)
}

type fieldCheckResult struct {
	expected string
	actual   string
}

// jobComplianceSummary 是本仓库「执行详情」弹窗里合规检查任务的统计块。
// 不依赖 async_jobs.success_count：早期版本写入过负数，明细表才是准的。
type jobComplianceSummary struct {
	Checked          int `json:"checked"`
	Invalid          int `json:"invalid"`
	Valid            int `json:"valid"`
	InvalidInstances int `json:"invalid_instances"`
}

// loadComplianceResults 取某个合规检查任务的明细（默认按实例名+字段名排序，最多 200 条）与统计。
// 执行详情弹窗只展示最近的一批，需要翻全部时走 /model-instances/compliance/results/{job_id}。
func loadComplianceResults(ctx context.Context, jobID string, limit int) ([]ComplianceResult, *jobComplianceSummary) {
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	sum := &jobComplianceSummary{}
	DB.QueryRowContext(ctx,
		`SELECT COUNT(*), COUNT(*) FILTER (WHERE status='invalid'),
		        COUNT(DISTINCT instance_id) FILTER (WHERE status='invalid')
		 FROM data_compliance_check_results WHERE job_id=$1`, jobID).
		Scan(&sum.Checked, &sum.Invalid, &sum.InvalidInstances)
	sum.Valid = sum.Checked - sum.Invalid

	rows, err := DB.QueryContext(ctx,
		`SELECT id, job_id, model_definition_id, field_name, field_type, field_label,
		        instance_id, instance_name, expected, actual, status,
		        to_char(created_at, 'YYYY-MM-DD HH24:MI:SS')
		 FROM data_compliance_check_results WHERE job_id=$1
		 ORDER BY instance_name, field_name, id LIMIT $2`, jobID, limit)
	if err != nil {
		return []ComplianceResult{}, sum
	}
	defer rows.Close()

	results := make([]ComplianceResult, 0)
	for rows.Next() {
		var cr ComplianceResult
		if err := rows.Scan(&cr.ID, &cr.JobID, &cr.ModelDefinitionID, &cr.FieldName,
			&cr.FieldType, &cr.FieldLabel, &cr.InstanceID, &cr.InstanceName,
			&cr.Expected, &cr.Actual, &cr.Status, &cr.CreatedAt); err != nil {
			continue
		}
		results = append(results, cr)
	}
	return results, sum
}

// instanceIssue 是某个实例在本次检查中命中的无效字段汇总。
type instanceIssue struct {
	InstanceID   string   `json:"instance_id"`
	InstanceName string   `json:"instance_name"`
	Count        int      `json:"count"`
	Fields       []string `json:"fields"`
}

// complianceJobErrors 把本次检查的结论整理成 async_jobs.errors：
// 第一条是汇总（检查多少条、无效多少条、涉及多少实例），其后每个无效实例一条，字段最多列 20 个。
// 「执行详情」直接渲染这份结构，任务为什么失败、哪些实例有问题一眼可见。
func complianceJobErrors(jobID, modelDefID, modelName, interrupted string, totalChecked, invalidCount int, issues []*instanceIssue) json.RawMessage {
	entries := make([]map[string]any, 0, len(issues)+1)
	summary := map[string]any{
		"kind":              "summary",
		"job_id":            jobID,
		"model_id":          modelDefID,
		"model_name":        modelName,
		"checked":           totalChecked,
		"invalid_count":     invalidCount,
		"invalid_instances": len(issues),
	}
	if interrupted != "" {
		summary["message"] = interrupted
	}
	entries = append(entries, summary)
	for _, is := range issues {
		entries = append(entries, map[string]any{
			"kind":           "invalid_instance",
			"instance_id":    is.InstanceID,
			"instance_name":  is.InstanceName,
			"invalid_fields": is.Count,
			"fields":         is.Fields,
		})
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return json.RawMessage(`[]`)
	}
	return raw
}

func validateFieldValue(fname, ftype, flabel string, val any, fieldDef map[string]any) *fieldCheckResult {
	switch ftype {
	case "string", "text":
		if _, ok := val.(string); !ok {
			return &fieldCheckResult{expected: "字符串", actual: fmt.Sprintf("%T", val)}
		}
	case "number":
		switch v := val.(type) {
		case float64, int, int64:
			return nil
		case string:
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				return &fieldCheckResult{expected: "数字", actual: v}
			}
		default:
			return &fieldCheckResult{expected: "数字", actual: fmt.Sprintf("%T", val)}
		}
	case "float":
		switch v := val.(type) {
		case float64:
			return nil
		case string:
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				return &fieldCheckResult{expected: "浮点数", actual: v}
			}
		default:
			return &fieldCheckResult{expected: "浮点数", actual: fmt.Sprintf("%T", val)}
		}
	case "boolean":
		switch v := val.(type) {
		case bool:
			return nil
		case string:
			v = strings.ToLower(v)
			if v != "true" && v != "false" && v != "1" && v != "0" {
				return &fieldCheckResult{expected: "布尔值（true/false）", actual: v}
			}
		case float64:
			if v != 0 && v != 1 {
				return &fieldCheckResult{expected: "布尔值（0/1）", actual: fmt.Sprintf("%v", v)}
			}
		default:
			return &fieldCheckResult{expected: "布尔值", actual: fmt.Sprintf("%T", val)}
		}
	case "date", "datetime":
		if s, ok := val.(string); ok {
			formats := []string{"2006-01-02", "2006-01-02 15:04:05", time.RFC3339}
			valid := false
			for _, f := range formats {
				if _, err := time.Parse(f, s); err == nil {
					valid = true
					break
				}
			}
			if !valid {
				return &fieldCheckResult{expected: "日期格式", actual: s}
			}
		} else {
			return &fieldCheckResult{expected: "日期字符串", actual: fmt.Sprintf("%T", val)}
		}
	case "json":
		if s, ok := val.(string); ok {
			var parsed any
			if json.Unmarshal([]byte(s), &parsed) != nil {
				return &fieldCheckResult{expected: "合法JSON", actual: s}
			}
		}
	case "array":
		if _, ok := val.([]any); !ok {
			return &fieldCheckResult{expected: "数组", actual: fmt.Sprintf("%T", val)}
		}
	case "struct":
		if _, ok := val.(map[string]any); !ok {
			if s, ok := val.(string); ok {
				var parsed any
				if json.Unmarshal([]byte(s), &parsed) != nil {
					return &fieldCheckResult{expected: "对象/结构体", actual: s}
				}
			} else {
				return &fieldCheckResult{expected: "对象/结构体", actual: fmt.Sprintf("%T", val)}
			}
		}
	case "enum":
		if rawOpts, ok := fieldDef["options"].([]any); ok {
			valStr := fmt.Sprintf("%v", val)
			valid := false
			for _, opt := range rawOpts {
				if optStr, ok := opt.(string); ok && optStr == valStr {
					valid = true
					break
				}
				if optMap, ok := opt.(map[string]any); ok {
					if v, ok := optMap["value"]; ok && fmt.Sprintf("%v", v) == valStr {
						valid = true
						break
					}
				}
			}
			if !valid {
				return &fieldCheckResult{expected: fmt.Sprintf("枚举值之一: %v", rawOpts), actual: valStr}
			}
		}
	}

	return nil
}
