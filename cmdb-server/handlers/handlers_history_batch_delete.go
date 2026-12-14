package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/lib/pq"
)

// batchDeleteHistoryLimit 单次批量删除的条数上限，避免一次事务锁住太多行
const batchDeleteHistoryLimit = 500

// batchDeleteHistoryRecords 批量删除历史记录的公共逻辑：解析 ids、去重后按主键删除。
// 表名只允许由内部调用方传入常量，不接受用户输入。
// extraCond 可选，追加到 WHERE 后面的保护条件（如跳过仍在运行中的记录）。
func batchDeleteHistoryRecords(w http.ResponseWriter, r *http.Request, table, emptyMsg string, extraCond ...string) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.IDs) == 0 {
		JsonError(w, emptyMsg, 400)
		return
	}
	seen := make(map[string]bool, len(body.IDs))
	ids := make([]string, 0, len(body.IDs))
	for _, id := range body.IDs {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		JsonError(w, emptyMsg, 400)
		return
	}
	if len(ids) > batchDeleteHistoryLimit {
		JsonError(w, "一次最多删除 "+strconv.Itoa(batchDeleteHistoryLimit)+" 条", 400)
		return
	}

	sql := `DELETE FROM ` + table + ` WHERE id = ANY($1::text[])`
	for _, cond := range extraCond {
		if cond = strings.TrimSpace(cond); cond != "" {
			sql += ` AND (` + cond + `)`
		}
	}

	res, err := DB.ExecContext(r.Context(), sql, pq.Array(ids))
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	deleted, _ := res.RowsAffected()
	JsonOK(w, map[string]any{"deleted": deleted})
}

// @Summary      批量删除主机巡检历史
// @Description  按记录 ID 列表批量删除任务历史中的主机巡检执行记录
// @Tags         巡检历史
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /inspection-history/batch-delete [post]
func BatchDeleteInspectionHistory(w http.ResponseWriter, r *http.Request) {
	batchDeleteHistoryRecords(w, r, "inspection_history", "请选择要删除的巡检记录")
}

// @Summary      批量删除 SSH 执行历史
// @Description  按记录 ID 列表批量删除任务历史中的 SSH 命令执行记录
// @Tags         巡检历史
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /ssh-history/batch-delete [post]
func BatchDeleteSshHistory(w http.ResponseWriter, r *http.Request) {
	batchDeleteHistoryRecords(w, r, "ssh_execution_history", "请选择要删除的 SSH 执行记录")
}

// @Summary      批量删除 CMDB 入库任务记录
// @Description  按记录 ID 列表批量删除任务历史中的 CMDB 入库（异步任务）记录，关联的合规检查结果随之级联删除
// @Tags         异步任务
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /async-jobs/batch-delete [post]
func BatchDeleteAsyncJobs(w http.ResponseWriter, r *http.Request) {
	batchDeleteHistoryRecords(w, r, "async_jobs", "请选择要删除的入库记录")
}

// @Summary      批量删除定时任务执行历史
// @Description  按记录 ID 列表批量删除定时任务（任务历史）中的执行记录，仍在运行中的记录会被跳过
// @Tags         定时任务
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /task-executions/batch-delete [post]
func BatchDeleteTaskExecutions(w http.ResponseWriter, r *http.Request) {
	batchDeleteHistoryRecords(w, r, "task_executions", "请选择要删除的执行记录", "status <> 'running'")
}

// @Summary      批量删除巡检中心任务历史
// @Description  按记录 ID 列表批量删除任务历史中的巡检中心周期执行记录，仍在运行中的记录会被跳过
// @Tags         巡检中心
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /inspection/periodic-records/batch-delete [post]
func BatchDeleteInspectionPeriodicRecords(w http.ResponseWriter, r *http.Request) {
	batchDeleteHistoryRecords(w, r, "inspection_periodic_records", "请选择要删除的巡检中心记录", "status <> 'running'")
}

// @Summary      批量删除资产发现执行历史
// @Description  按记录 ID 列表批量删除任务历史中的资产发现执行记录，仍在运行中的记录会被跳过
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /inspection/asset-discovery-records/batch-delete [post]
func BatchDeleteAssetDiscoveryRecords(w http.ResponseWriter, r *http.Request) {
	batchDeleteHistoryRecords(w, r, "asset_discovery_records", "请选择要删除的资产发现记录", "status <> 'running'")
}

// @Summary      批量删除本地调试记录
// @Description  按记录 ID 列表批量删除工具库调试历史（本地）记录，运行中的记录会被跳过
// @Tags         技能调试
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /debug-script/history/batch-delete [post]
func BatchDeleteDebugTasks(w http.ResponseWriter, r *http.Request) {
	batchDeleteHistoryRecords(w, r, "debug_tasks", "请选择要删除的调试记录", "status <> 'running'")
}

// @Summary      批量删除远程调试记录
// @Description  按记录 ID 列表批量删除工具库调试历史（远程）记录，运行中的记录会被跳过
// @Tags         技能调试
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /remote-debug-tasks/history/batch-delete [post]
func BatchDeleteRemoteDebugTasks(w http.ResponseWriter, r *http.Request) {
	batchDeleteHistoryRecords(w, r, "remote_debug_tasks", "请选择要删除的远程调试记录", "status <> 'running'")
}

// @Summary      批量删除 Agent 调试记录
// @Description  按记录 ID 列表批量删除工具库调试历史（Agent）记录，运行中的记录会被跳过
// @Tags         技能调试
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /agent-debug-tasks/history/batch-delete [post]
func BatchDeleteAgentDebugTasks(w http.ResponseWriter, r *http.Request) {
	batchDeleteHistoryRecords(w, r, "agent_debug_tasks", "请选择要删除的 Agent 调试记录", "status <> 'running'")
}
