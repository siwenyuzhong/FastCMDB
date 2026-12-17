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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"cmdb-server/internal/agentnet"
	"cmdb-server/internal/scriptdeps"
)

type AgentDebugHostResult struct {
	AgentID    string `json:"agent_id"`
	AgentName  string `json:"agent_name"`
	AgentIP    string `json:"agent_ip"`
	Status     string `json:"status"`
	Output     string `json:"output"`
	Error      string `json:"error"`
	ReturnCode *int   `json:"return_code"`
	DurationMs int64  `json:"duration_ms"`
}

type AgentDebugTask struct {
	ID           string                 `json:"id"`
	UserID       string                 `json:"user_id"`
	ScriptID     string                 `json:"script_id"`
	ScriptName   string                 `json:"script_name"`
	ScriptType   string                 `json:"script_type"`
	Content      string                 `json:"content"`
	AgentIDs     []string               `json:"agent_ids"`
	AgentResults []AgentDebugHostResult `json:"agent_results"`
	ParamValues  map[string]interface{} `json:"param_values"`
	Status       string                 `json:"status"`
	CreatedAt    string                 `json:"created_at"`
	FinishedAt   *string                `json:"finished_at"`
}

func scanAgentDebugTask(scanner interface {
	Scan(dest ...any) error
}) (AgentDebugTask, error) {
	var t AgentDebugTask
	var agentIDsJSON, agentResultsJSON, paramValuesJSON sql.NullString
	var finishedAt sql.NullString
	err := scanner.Scan(&t.ID, &t.UserID, &t.ScriptID, &t.ScriptName, &t.ScriptType, &t.Content,
		&agentIDsJSON, &agentResultsJSON, &paramValuesJSON, &t.Status, &t.CreatedAt, &finishedAt)
	if err != nil {
		return t, err
	}
	if agentIDsJSON.Valid && agentIDsJSON.String != "" {
		json.Unmarshal([]byte(agentIDsJSON.String), &t.AgentIDs)
	}
	if agentResultsJSON.Valid && agentResultsJSON.String != "" {
		json.Unmarshal([]byte(agentResultsJSON.String), &t.AgentResults)
	}
	for i := range t.AgentResults {
		t.AgentResults[i].Output = RedactPasswordPlaintexts(t.AgentResults[i].Output)
		t.AgentResults[i].Error = RedactPasswordPlaintexts(t.AgentResults[i].Error)
	}
	if paramValuesJSON.Valid && paramValuesJSON.String != "" {
		json.Unmarshal([]byte(paramValuesJSON.String), &t.ParamValues)
	}
	if t.AgentIDs == nil {
		t.AgentIDs = []string{}
	}
	if t.AgentResults == nil {
		t.AgentResults = []AgentDebugHostResult{}
	}
	if t.ParamValues == nil {
		t.ParamValues = map[string]interface{}{}
	}
	if finishedAt.Valid {
		t.FinishedAt = &finishedAt.String
	}
	return t, nil
}

// @Summary      创建调试任务
// @Description  创建新的Agent调试任务
// @Tags         调试任务
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "调试任务信息"
// @Success      200   {object}  AgentDebugTask
// @Failure      400   {object}  map[string]string
// @Router       /agent-debug-tasks [post]
func CreateAgentDebugTask(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		ScriptID    string                 `json:"script_id"`
		ScriptName  string                 `json:"script_name"`
		ScriptType  string                 `json:"script_type"`
		Content     string                 `json:"content"`
		AgentIDs    []string               `json:"agent_ids"`
		ParamValues map[string]interface{} `json:"param_values"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.ScriptType == "" {
		body.ScriptType = "python"
	}
	if len(body.AgentIDs) == 0 {
		JsonError(w, "agent_ids is required", 400)
		return
	}
	if body.ParamValues == nil {
		body.ParamValues = map[string]interface{}{}
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	agentIDsJSON, _ := json.Marshal(body.AgentIDs)
	paramValuesJSON, _ := json.Marshal(body.ParamValues)
	agentResults := make([]AgentDebugHostResult, 0)
	for _, aid := range body.AgentIDs {
		agentResults = append(agentResults, AgentDebugHostResult{
			AgentID: aid,
			Status:  "pending",
		})
	}
	agentResultsJSON, _ := json.Marshal(agentResults)

	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO agent_debug_tasks (id, user_id, script_id, script_name, script_type, content, agent_ids, agent_results, param_values, status, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9::jsonb,'running',$10)`,
		id, userID, body.ScriptID, body.ScriptName, body.ScriptType, body.Content,
		string(agentIDsJSON), string(agentResultsJSON), string(paramValuesJSON), now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// 注册可取消上下文：DELETE /agent-debug-tasks/{id} 会用它中断下发并通知各 Agent 终止脚本
	ctx, cancel := context.WithCancel(context.Background())
	DebugTasks.Register(debugKindAgent, id, cancel)

	go dispatchAgentDebugTask(ctx, cancel, id, body)

	task, _ := scanAgentDebugTask(DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, agent_ids, agent_results, param_values, status, created_at, finished_at
		 FROM agent_debug_tasks WHERE id=$1`, id))
	JsonOK(w, task)
}

// dispatchAgentDebugTask 并发下发脚本到各 Agent 执行。
// ctx 取消时会中断下发请求，并向各 Agent 调用取消接口真正终止脚本。
func dispatchAgentDebugTask(ctx context.Context, cancel context.CancelFunc, taskID string, body struct {
	ScriptID    string                 `json:"script_id"`
	ScriptName  string                 `json:"script_name"`
	ScriptType  string                 `json:"script_type"`
	Content     string                 `json:"content"`
	AgentIDs    []string               `json:"agent_ids"`
	ParamValues map[string]interface{} `json:"param_values"`
}) {
	defer DebugTasks.Unregister(debugKindAgent, taskID)
	defer cancel()

	// 绑定了密码管理记录的入参在下发 Agent 前解密注入，覆盖用户填写值。
	body.ParamValues = ApplyPasswordBindings(ctx, body.ScriptID, body.ParamValues)

	var wg sync.WaitGroup
	results := make([]AgentDebugHostResult, len(body.AgentIDs))
	resultsMu := sync.Mutex{}

	for i, agentID := range body.AgentIDs {
		wg.Add(1)
		go func(idx int, aid string) {
			defer wg.Done()
			defer RecoverAsync("agent-debug-host")

			result := AgentDebugHostResult{
				AgentID: aid,
				Status:  "running",
			}

			updateAgentResult(taskID, aid, result)

			reqCtx, cancelReq := context.WithTimeout(ctx, agentDebugTimeout())
			defer cancelReq()

			var agentIP, agentHostname string
			err := DB.QueryRowContext(reqCtx,
				`SELECT ip, hostname FROM agents WHERE id = $1 OR agent_id = $1`, aid).Scan(&agentIP, &agentHostname)
			if err != nil {
				result.Status = "failed"
				result.Error = "agent not found"
				resultsMu.Lock()
				results[idx] = result
				resultsMu.Unlock()
				updateAgentResult(taskID, aid, result)
				return
			}

			result.AgentName = agentHostname
			result.AgentIP = agentIP

			agentURL := agentnet.ExecURL(agentIP)

			paramsMap := make(map[string]string)
			for k, v := range body.ParamValues {
				paramsMap[k] = fmt.Sprintf("%v", v)
			}

			execReq := map[string]interface{}{
				"task_id":     taskID + "_" + aid,
				"script_type": body.ScriptType,
				"content":     body.Content,
				"params":      paramsMap,
				"timeout":     debugTimeoutSec(),
			}
			if depFiles := ScriptDepFiles(reqCtx, body.ScriptID); len(depFiles) > 0 {
				execReq["files"] = scriptdeps.AgentFilePayload(depFiles)
			}
			reqBody, _ := json.Marshal(execReq)

			execReqHTTP, err := http.NewRequestWithContext(reqCtx, http.MethodPost, agentURL, bytes.NewReader(reqBody))
			if err != nil {
				result.Status = "failed"
				result.Error = fmt.Sprintf("build agent request: %v", err)
				resultsMu.Lock()
				results[idx] = result
				resultsMu.Unlock()
				updateAgentResult(taskID, aid, result)
				return
			}
			execReqHTTP.Header.Set("Content-Type", "application/json")

			client := &http.Client{Timeout: agentDebugTimeout()}
			start := time.Now()
			resp, err := client.Do(execReqHTTP)
			duration := time.Since(start).Milliseconds()
			result.DurationMs = duration

			if err != nil {
				if errors.Is(reqCtx.Err(), context.Canceled) {
					result.Status = "cancelled"
					result.Error = debugCancelledMessage
				} else {
					result.Status = "failed"
					result.Error = fmt.Sprintf("agent connection failed: %v", err)
				}
				resultsMu.Lock()
				results[idx] = result
				resultsMu.Unlock()
				updateAgentResult(taskID, aid, result)
				return
			}
			defer resp.Body.Close()

			var agentData struct {
				Success  bool            `json:"success"`
				Data     json.RawMessage `json:"data"`
				TaskID   string          `json:"task_id"`
				Status   string          `json:"status"`
				Stdout   string          `json:"stdout"`
				Stderr   string          `json:"stderr"`
				ExitCode int             `json:"exit_code"`
				Error    string          `json:"error"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&agentData); err != nil {
				if errors.Is(reqCtx.Err(), context.Canceled) {
					result.Status = "cancelled"
					result.Error = debugCancelledMessage
				} else {
					result.Status = "failed"
					result.Error = fmt.Sprintf("decode agent response: %v", err)
				}
				resultsMu.Lock()
				results[idx] = result
				resultsMu.Unlock()
				updateAgentResult(taskID, aid, result)
				return
			}
			if agentData.Data != nil {
				var inner struct {
					TaskID   string `json:"task_id"`
					Status   string `json:"status"`
					Stdout   string `json:"stdout"`
					Stderr   string `json:"stderr"`
					ExitCode int    `json:"exit_code"`
					Error    string `json:"error"`
				}
				if err := json.Unmarshal(agentData.Data, &inner); err == nil {
					agentData.TaskID = inner.TaskID
					agentData.Status = inner.Status
					agentData.Stdout = inner.Stdout
					agentData.Stderr = inner.Stderr
					agentData.ExitCode = inner.ExitCode
					agentData.Error = inner.Error
				}
			}

			output := agentData.Stdout
			if agentData.Stderr != "" {
				if output != "" {
					output += "\n"
				}
				output += agentData.Stderr
			}

			result.Output = RedactPasswordPlaintexts(output)
			returnCode := agentData.ExitCode
			result.ReturnCode = &returnCode

			switch {
			case agentData.Status == "cancelled" || errors.Is(reqCtx.Err(), context.Canceled):
				// Agent 已按取消接口终止脚本，或下发连接被中断
				result.Status = "cancelled"
				result.Error = debugCancelledMessage
			case agentData.Error != "":
				result.Status = "failed"
				result.Error = agentData.Error
			case agentData.ExitCode != 0:
				result.Status = "failed"
				result.Error = fmt.Sprintf("exit code: %d", agentData.ExitCode)
			default:
				result.Status = "completed"
			}

			resultsMu.Lock()
			results[idx] = result
			resultsMu.Unlock()
			updateAgentResult(taskID, aid, result)
		}(i, agentID)
	}

	wg.Wait()

	allDone := true
	for _, r := range results {
		if r.Status != "completed" {
			allDone = false
			break
		}
	}

	finalStatus := "completed"
	if !allDone {
		finalStatus = "failed"
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		finalStatus = "cancelled"
	}

	now := time.Now().UTC().Format(time.RFC3339)
	// 加 status='running' 守卫：取消接口已写入 cancelled 时不再被覆盖
	DB.ExecContext(context.Background(),
		`UPDATE agent_debug_tasks SET status=$1, finished_at=$2 WHERE id=$3 AND status='running'`,
		finalStatus, now, taskID)
}

func updateAgentResult(taskID, agentID string, result AgentDebugHostResult) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var existingResults []AgentDebugHostResult
	var resultsJSON sql.NullString
	err := DB.QueryRowContext(ctx,
		`SELECT agent_results FROM agent_debug_tasks WHERE id=$1`, taskID).Scan(&resultsJSON)
	if err != nil {
		return
	}
	if resultsJSON.Valid && resultsJSON.String != "" {
		json.Unmarshal([]byte(resultsJSON.String), &existingResults)
	}

	found := false
	for i, r := range existingResults {
		if r.AgentID == agentID {
			existingResults[i] = result
			found = true
			break
		}
	}
	if !found {
		existingResults = append(existingResults, result)
	}
	if existingResults == nil {
		existingResults = []AgentDebugHostResult{}
	}

	newJSON, _ := json.Marshal(existingResults)
	DB.ExecContext(ctx,
		`UPDATE agent_debug_tasks SET agent_results=$1::jsonb WHERE id=$2`,
		RedactPasswordPlaintexts(string(newJSON)), taskID)
}

// @Summary      取消Agent调试任务
// @Description  终止正在运行的Agent调试任务：中断服务端下发，并逐个通知 Agent 终止正在执行的脚本
// @Tags         调试任务
// @Produce      json
// @Param        id   path  string  true  "任务ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /agent-debug-tasks/{id} [delete]
func CancelAgentDebugTask(w http.ResponseWriter, r *http.Request) {
	taskID := mux.Vars(r)["id"]
	if taskID == "" {
		JsonError(w, "task id is required", 400)
		return
	}
	if DB == nil {
		JsonError(w, "数据库不可用", 500)
		return
	}

	var agentIDsRaw, resultsRaw sql.NullString
	err := DB.QueryRowContext(r.Context(),
		`SELECT agent_ids, agent_results FROM agent_debug_tasks WHERE id=$1`, taskID).
		Scan(&agentIDsRaw, &resultsRaw)
	if err != nil {
		JsonError(w, "调试任务不存在", 404)
		return
	}

	var agentIDs []string
	if agentIDsRaw.Valid {
		_ = json.Unmarshal([]byte(agentIDsRaw.String), &agentIDs)
	}
	// 已成功下发的 Agent 在结果里带有 IP，直接复用可省掉一次查询
	ipByID := make(map[string]string)
	var recorded []AgentDebugHostResult
	if resultsRaw.Valid && resultsRaw.String != "" {
		_ = json.Unmarshal([]byte(resultsRaw.String), &recorded)
	}
	for _, rec := range recorded {
		if rec.AgentIP != "" {
			ipByID[rec.AgentID] = rec.AgentIP
		}
	}

	// 1. 中断服务端下发协程（与各 Agent 的 exec 连接随之断开）
	running := DebugTasks.Cancel(debugKindAgent, taskID)

	// 2. 显式通知各 Agent 终止脚本：Agent 侧任务ID为 <taskID>_<agentID>
	for _, aid := range agentIDs {
		ip, ok := ipByID[aid]
		if !ok {
			var dbIP string
			if DB.QueryRowContext(r.Context(),
				`SELECT ip FROM agents WHERE id = $1 OR agent_id = $1`, aid).Scan(&dbIP) == nil {
				ip = dbIP
			}
		}
		if ip == "" {
			continue
		}
		go notifyAgentCancel(agentnet.ExecTaskURL(ip, taskID+"_"+aid))
	}

	// 3. 记录取消状态；各 Agent 的结果由下发协程收尾时写回
	var marked bool
	if res, err := DB.ExecContext(r.Context(),
		`UPDATE agent_debug_tasks SET status='cancelled', finished_at=now() WHERE id=$1 AND status='running'`,
		taskID); err != nil {
		JsonError(w, err.Error(), 500)
		return
	} else {
		rows, _ := res.RowsAffected()
		marked = rows > 0
	}

	if !running && !marked {
		JsonError(w, "调试任务已结束，无需取消", 404)
		return
	}
	JsonOK(w, map[string]any{"message": "取消成功", "cancelled": running})
}

// notifyAgentCancel 调用 Agent 的任务取消接口，终止该 Agent 上正在执行的脚本。
func notifyAgentCancel(agentURL string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, agentURL, nil)
	if err != nil {
		log.Printf("[agent-debug] 构造取消请求失败: %v", err)
		return
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		log.Printf("[agent-debug] 通知 Agent 取消失败: %v", err)
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("[agent-debug] Agent 取消返回异常状态: %d", resp.StatusCode)
	}
}

// @Summary      获取调试任务
// @Description  根据ID获取单个Agent调试任务
// @Tags         调试任务
// @Produce      json
// @Param        id   path  string  true  "任务ID"
// @Success      200  {object}  AgentDebugTask
// @Failure      404  {object}  map[string]string
// @Router       /agent-debug-tasks/{id} [get]
func GetAgentDebugTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	task, err := scanAgentDebugTask(DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, agent_ids, agent_results, param_values, status, created_at, finished_at
		 FROM agent_debug_tasks WHERE id=$1`, id))
	if err != nil {
		JsonError(w, "not found", 404)
		return
	}
	JsonOK(w, task)
}

// @Summary      获取调试历史
// @Description  分页列出已完成的Agent调试任务；q 可按 task_id / 脚本名称 / 执行参数模糊查询
// @Tags         调试任务
// @Produce      json
// @Param        page      query  int  false  "页码"
// @Param        page_size query  int  false  "每页数量"
// @Param        q         query  string  false  "模糊查询：task_id / 脚本名称 / 执行参数"
// @Success      200  {object}  map[string]any
// @Router       /agent-debug-tasks/history [get]
func ListAgentDebugHistory(w http.ResponseWriter, r *http.Request) {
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
	DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM agent_debug_tasks`+whereSQL, args...).Scan(&total)

	limitIdx, offsetIdx := len(args)+1, len(args)+2
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, agent_ids, agent_results, param_values, status, created_at, finished_at
		 FROM agent_debug_tasks`+whereSQL+fmt.Sprintf(` ORDER BY created_at DESC LIMIT $%d OFFSET $%d`, limitIdx, offsetIdx),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var tasks []AgentDebugTask
	for rows.Next() {
		t, err := scanAgentDebugTask(rows)
		if err != nil {
			continue
		}
		tasks = append(tasks, t)
	}
	if tasks == nil {
		tasks = []AgentDebugTask{}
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

// @Summary      更新调试任务
// @Description  更新Agent调试任务的状态或主机结果
// @Tags         调试任务
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "任务ID"
// @Param        body  body  object  true  "更新内容"
// @Success      200   {object}  AgentDebugTask
// @Failure      400   {object}  map[string]string
// @Router       /agent-debug-tasks/{id} [patch]
func UpdateAgentDebugTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Status       *string                 `json:"status"`
		AgentResults *[]AgentDebugHostResult `json:"agent_results"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	if body.Status != nil && *body.Status == "completed" && body.AgentResults == nil {
		now := time.Now().UTC().Format(time.RFC3339)
		_, err := DB.ExecContext(r.Context(),
			`UPDATE agent_debug_tasks SET status=$1, finished_at=$2 WHERE id=$3`,
			*body.Status, now, id)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	} else if body.AgentResults != nil {
		agentResultsJSON, _ := json.Marshal(body.AgentResults)
		agentResultsText := RedactPasswordPlaintexts(string(agentResultsJSON))
		if body.Status != nil && (*body.Status == "completed" || *body.Status == "failed") {
			now := time.Now().UTC().Format(time.RFC3339)
			_, err := DB.ExecContext(r.Context(),
				`UPDATE agent_debug_tasks SET agent_results=$1::jsonb, status=$2, finished_at=$3 WHERE id=$4`,
				agentResultsText, *body.Status, now, id)
			if err != nil {
				JsonError(w, err.Error(), 500)
				return
			}
		} else {
			_, err := DB.ExecContext(r.Context(),
				`UPDATE agent_debug_tasks SET agent_results=$1::jsonb WHERE id=$2`,
				agentResultsText, id)
			if err != nil {
				JsonError(w, err.Error(), 500)
				return
			}
		}
	}

	task, _ := scanAgentDebugTask(DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, script_id, script_name, script_type, content, agent_ids, agent_results, param_values, status, created_at, finished_at
		 FROM agent_debug_tasks WHERE id=$1`, id))
	JsonOK(w, task)
}
