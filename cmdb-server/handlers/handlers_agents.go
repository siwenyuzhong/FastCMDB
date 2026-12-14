package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"cmdb-server/internal/agentnet"
	"cmdb-server/internal/execfg"
)

type AgentRecord struct {
	ID               string `json:"id"`
	AgentID          string `json:"agent_id"`
	DeviceID         int    `json:"device_id"`
	Hostname         string `json:"hostname"`
	IP               string `json:"ip"`
	OS               string `json:"os"`
	OSVersion        string `json:"os_version"`
	Arch             string `json:"arch"`
	AgentVersion     string `json:"agent_version"`
	Status           string `json:"status"`
	LastHeartbeat    string `json:"last_heartbeat"`
	PendingUpdate    bool   `json:"pending_update"`
	PendingUninstall bool   `json:"pending_uninstall"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

type AgentHeartbeatPayload struct {
	AgentID      string    `json:"agent_id"`
	DeviceID     int       `json:"device_id"`
	Hostname     string    `json:"hostname"`
	IP           string    `json:"ip"`
	OS           string    `json:"os"`
	OSVersion    string    `json:"os_version"`
	Arch         string    `json:"arch"`
	AgentVersion string    `json:"agent_version"`
	Uptime       int64     `json:"uptime"`
	Timestamp    time.Time `json:"timestamp"`
	UpdateResult string    `json:"update_result,omitempty"`
	UpdateError  string    `json:"update_error,omitempty"`
	// ModelScriptsState 上报 agent 本地 models 目录已应用的采集脚本状态（name + 内容hash前12位）。
	ModelScriptsState []ModelScriptState `json:"model_scripts_state,omitempty"`
}

// ModelScriptBrief 心跳下发给 agent 的单个模型采集脚本。
type ModelScriptBrief struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// ModelScriptState agent 心跳上报的本地脚本落地状态。
type ModelScriptState struct {
	Name string `json:"name"`
	Hash string `json:"hash"`
}

type AgentDataReportPayload struct {
	AgentID   string           `json:"agent_id"`
	Hostname  string           `json:"hostname"`
	Timestamp time.Time        `json:"timestamp"`
	Data      map[string]any   `json:"data"`
	Fields    any              `json:"fields,omitempty"`
	Models    []AgentModelData `json:"models,omitempty"`
}

// AgentModelData 表示 agent 采集脚本上报的某个模型的一批实例数据。
// 脚本输出格式：{"model":"HOST","datas":[{"name":".."},...]}
type AgentModelData struct {
	Model string           `json:"model"`
	Datas []map[string]any `json:"datas"`
}

type AgentExecRequest struct {
	TaskID     string            `json:"task_id"`
	ScriptType string            `json:"script_type"`
	Content    string            `json:"content"`
	Params     map[string]string `json:"params"`
	Timeout    int               `json:"timeout"`
}

type AgentExecResponse struct {
	TaskID     string     `json:"task_id"`
	Status     string     `json:"status"`
	Stdout     string     `json:"stdout"`
	Stderr     string     `json:"stderr"`
	ExitCode   int        `json:"exit_code"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	DurationMs int64      `json:"duration_ms"`
}

// AgentVersion 保留为兼容占位（早期通过 VERSION 文件驱动，现权威来源为 DB agent_meta.latest_version）。
// 代码里不再读取，仅为避免潜在外部引用破坏编译。
var AgentVersion = "1.0.0"

// loadAgentVersion 返回当前全局 agent 版本（来自 Postgres，多节点一致）。
func loadAgentVersion() string {
	return agentLatestVersion()
}

// getAgentDir 返回 agent 产物目录（存放 VERSION、预编译二进制、configs/agent.yaml，
// 迁移后同时包含 agent 源码 cmd/internal 等，供在线编译使用）。
// 优先读环境变量 CMDB_AGENT_DIR；其次探测相对 cmdb-server 工作目录的 ./agent（迁移后布局）；
// 最后回退到旧布局 ../agent，保证历史部署方式不受影响。
func getAgentDir() string {
	if d := strings.TrimSpace(os.Getenv("CMDB_AGENT_DIR")); d != "" {
		return d
	}
	if hasAgentAssets("agent") {
		return "agent"
	}
	return "../agent"
}

// hasAgentAssets 判断目录内是否具备 agent 产物/源码特征（VERSION 或 cmd/agent 源码目录）。
func hasAgentAssets(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "VERSION")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "cmd", "agent")); err == nil {
		return true
	}
	return false
}

// agentBuildAvailable 判断服务端是否具备在线编译 agent 的条件（Go 工具链 + 源码目录）。
func agentBuildAvailable(agentDir string) (bool, string) {
	if _, err := exec.LookPath("go"); err != nil {
		return false, "服务端未安装 Go 工具链"
	}
	if _, err := os.Stat(filepath.Join(agentDir, "cmd", "agent")); err != nil {
		return false, "服务端缺少 agent 源码目录"
	}
	return true, ""
}

// @Summary      获取最新Agent版本
// @Description  获取最新Agent版本号，用于自动更新
// @Tags         Agent管理
// @Produce      json
// @Success      200  {object}  map[string]string
// @Router       /agents/version/latest [get]
func GetLatestAgentVersion(w http.ResponseWriter, r *http.Request) {
	JsonOK(w, map[string]string{
		"version": loadAgentVersion(),
	})
}

// @Summary      Agent心跳上报
// @Description  接收Agent心跳并更新Agent状态
// @Tags         Agent管理
// @Accept       json
// @Produce      json
// @Param        payload  body      AgentHeartbeatPayload  true  "Heartbeat payload"
// @Success      200      {object}  map[string]bool
// @Router       /agents/heartbeat [post]
func AgentHeartbeat(w http.ResponseWriter, r *http.Request) {
	var payload AgentHeartbeatPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		JsonError(w, "invalid payload", http.StatusBadRequest)
		return
	}

	if payload.AgentID == "" {
		JsonError(w, "agent_id is required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var agentID string
	err := DB.QueryRowContext(ctx,
		`SELECT id FROM agents WHERE agent_id = $1`, payload.AgentID).Scan(&agentID)

	now := time.Now().UTC().Format(time.RFC3339)

	if err == sql.ErrNoRows {
		id := uuid.New().String()
		_, err = DB.ExecContext(ctx,
			`INSERT INTO agents (id, agent_id, hostname, ip, os, os_version, arch, agent_version, status, last_heartbeat, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'online', $9, $10, $11)`,
			id, payload.AgentID, payload.Hostname, payload.IP, payload.OS, payload.OSVersion,
			payload.Arch, payload.AgentVersion, now, now, now)
		if err != nil {
			JsonError(w, err.Error(), http.StatusInternalServerError)
			return
		}
	} else if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	} else {
		_, err = DB.ExecContext(ctx,
			`UPDATE agents SET hostname=$1, ip=$2, os=$3, os_version=$4, arch=$5, agent_version=$6, status='online', last_heartbeat=$7, updated_at=$8 WHERE agent_id=$9`,
			payload.Hostname, payload.IP, payload.OS, payload.OSVersion, payload.Arch,
			payload.AgentVersion, now, now, payload.AgentID)
		if err != nil {
			JsonError(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	var pendingUpdate bool
	DB.QueryRowContext(ctx, `SELECT pending_update FROM agents WHERE agent_id = $1`, payload.AgentID).Scan(&pendingUpdate)

	if pendingUpdate {
		DB.ExecContext(ctx, `UPDATE agents SET pending_update = false WHERE agent_id = $1`, payload.AgentID)
	}

	// 卸载标记：不清除，保持为 true 直到 Agent 上报完成并删除记录，
	// 保证“卸载中”样式在心跳周期与前端刷新之间持续可见。
	var pendingUninstall bool
	DB.QueryRowContext(ctx, `SELECT pending_uninstall FROM agents WHERE agent_id = $1`, payload.AgentID).Scan(&pendingUninstall)

	// 处理Agent上报的更新结果
	if payload.UpdateResult != "" {
		var logID string
		err := DB.QueryRowContext(ctx,
			`SELECT id FROM agent_update_logs WHERE agent_id = $1 AND status IN ('triggered', 'pending') ORDER BY created_at DESC LIMIT 1`,
			payload.AgentID).Scan(&logID)
		if err == nil && logID != "" {
			status := payload.UpdateResult
			message := "Agent更新完成"
			if payload.UpdateError != "" {
				message = payload.UpdateError
			}
			DB.ExecContext(ctx,
				`UPDATE agent_update_logs SET status = $1, message = $2, completed_at = NOW() WHERE id = $3`,
				status, message, logID)
		}
	}

	// 如果心跳携带了device_id，建立设备-Agent关联
	if payload.DeviceID > 0 {
		DB.ExecContext(ctx, `UPDATE agents SET device_id=$1 WHERE agent_id=$2`, payload.DeviceID, payload.AgentID)
		DB.ExecContext(ctx, `UPDATE idc_physical_machines SET agent_id=$1 WHERE id=$2`, payload.AgentID, payload.DeviceID)
	}

	// 模型采集脚本：先按 agent 上报的落地状态更新同步标记，再下发当前应采集的脚本
	if len(payload.ModelScriptsState) > 0 {
		markScriptsSynced(ctx, payload.AgentID, payload.ModelScriptsState)
	}
	modelScripts := fetchAgentModelScripts(ctx, payload.AgentID)

	JsonOK(w, map[string]any{
		"ok":             true,
		"latest_version": loadAgentVersion(),
		"force_update":   pendingUpdate,
		"uninstall":      pendingUninstall,
		"model_scripts":  modelScripts,
	})
}

// agentDataUploadEnabled 控制是否接收并入库 Agent 上报的“监控数据”（agent_data_reports）。
// 默认 true（保持原有行为）；由 cmdb-server 启动时依据 local_config.yaml 的 Agent.data_report 注入。
// 关闭后：仅停止监控时序数据入库（Agent 详情“监控数据”抽屉将无新数据），
// 心跳/注册/字段回写/模型采集入库等其它功能不受影响。
var agentDataUploadEnabled = true

// SetAgentDataUpload 设置监控数据上传开关（来源：local_config.yaml Agent.data_report）。
func SetAgentDataUpload(enabled bool) {
	agentDataUploadEnabled = enabled
}

// @Summary      Agent数据上报
// @Description  接收Agent采集上报的数据
// @Tags         Agent管理
// @Accept       json
// @Produce      json
// @Param        payload  body  AgentDataReportPayload  true  "Data report"
// @Success      200      {object}  map[string]bool
// @Router       /agents/report [post]
func AgentDataReport(w http.ResponseWriter, r *http.Request) {
	var payload AgentDataReportPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		JsonError(w, "invalid payload", http.StatusBadRequest)
		return
	}

	if payload.AgentID == "" {
		JsonError(w, "agent_id is required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	// 上报数据处理，分两层，互不影响：
	//  1) 最新快照 agent_data_latest：每次上报都 upsert（覆盖为当前值），与“监控数据上传开关”无关。
	//     详情页的系统信息/内存/磁盘/网络/用户注册字段都基于它，保证关闭上报时当前值仍可见。
	//  2) 监控历史时序 agent_data_reports：受 local_config.yaml Agent.data_report 控制。
	//     开启→按上报周期追加历史点（“监控数据”趋势图）；关闭→完全不写此表（不产生历史）。
	dataJSON, err := json.Marshal(payload.Data)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	reportTime := payload.Timestamp.UTC().Format(time.RFC3339)

	// 1) 最新快照（始终维护）
	if _, err := DB.ExecContext(ctx,
		`INSERT INTO agent_data_latest (agent_id, hostname, data, created_at)
		 VALUES ($1, $2, $3::jsonb, $4)
		 ON CONFLICT (agent_id) DO UPDATE SET
			hostname = EXCLUDED.hostname,
			data = EXCLUDED.data,
			created_at = EXCLUDED.created_at`,
		payload.AgentID, payload.Hostname, string(dataJSON), reportTime); err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// 2) 监控历史时序（仅在开启时追加）
	if agentDataUploadEnabled {
		if _, err := DB.ExecContext(ctx,
			`INSERT INTO agent_data_reports (id, agent_id, hostname, data, created_at)
			 VALUES ($1, $2, $3, $4::jsonb, $5)`,
			uuid.New().String(), payload.AgentID, payload.Hostname, string(dataJSON), reportTime); err != nil {
			JsonError(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	// 如果上报中包含字段定义，存入 agent_fields 表
	if payload.Fields != nil {
		fieldsJSON, _ := json.Marshal(payload.Fields)
		DB.ExecContext(ctx,
			`INSERT INTO agent_fields (agent_id, fields, updated_at)
			 VALUES ($1, $2::jsonb, NOW())
			 ON CONFLICT (agent_id)
			 DO UPDATE SET fields = $2::jsonb, updated_at = NOW()`,
			payload.AgentID, string(fieldsJSON))
	}

	// 自动回写设备字段：如果 agent 绑定了 device，按命名约定更新 idc_physical_machines
	var deviceID int
	if err := DB.QueryRowContext(ctx, `SELECT COALESCE(device_id,0) FROM agents WHERE agent_id=$1`, payload.AgentID).Scan(&deviceID); err == nil && deviceID > 0 {
		colUpdates, customUpdates := buildDeviceFieldUpdates(payload.Data)
		var setClauses []string
		var fieldPairs []string
		var args []any
		idx := 1
		for col, val := range colUpdates {
			setClauses = append(setClauses, fmt.Sprintf("%s=$%d", col, idx))
			fieldPairs = append(fieldPairs, fmt.Sprintf("'%s', CURRENT_TIMESTAMP", col))
			args = append(args, val)
			idx++
		}
		for col := range customUpdates {
			fieldPairs = append(fieldPairs, fmt.Sprintf("'%s', CURRENT_TIMESTAMP", col))
		}
		if len(customUpdates) > 0 {
			customJSON, _ := json.Marshal(customUpdates)
			setClauses = append(setClauses, fmt.Sprintf("custom_fields=COALESCE(custom_fields, '{}'::jsonb) || $%d::jsonb", idx))
			args = append(args, string(customJSON))
			idx++
		}
		if len(setClauses) > 0 {
			args = append(args, deviceID)
			q := fmt.Sprintf("UPDATE idc_physical_machines SET %s, updated_at=NOW() WHERE id=$%d",
				strings.Join(setClauses, ", "), idx)
			DB.ExecContext(ctx, q, args...)
			if len(fieldPairs) > 0 {
				ftq := fmt.Sprintf("UPDATE idc_physical_machines SET field_update_times = COALESCE(field_update_times, '{}'::jsonb) || jsonb_build_object(%s) WHERE id=$1", strings.Join(fieldPairs, ", "))
				DB.ExecContext(ctx, ftq, deviceID)
			}
		}
	}

	if len(payload.Models) > 0 {
		ingestCtx, ingestCancel := context.WithTimeout(context.Background(), 30*time.Second)
		summaries := ingestAgentModelData(ingestCtx, payload.Models)
		ingestCancel()
		for _, s := range summaries {
			slog.Info("agent model data ingest",
				"agent_id", payload.AgentID,
				"model", s["model"], "status", s["status"], "message", s["message"])
		}
	}

	JsonOK(w, map[string]bool{"ok": true})
}

// ingestAgentModelData 将 agent 上报的模型采集数据写入对应模型的实例（增删改查）。
// 根据脚本输出的 model 名称匹配 model_settings（先按 name，再按 model_id），
// 命中后使用 createSingleModelInstance 按字段落库（已存在则按唯一键更新）。
// 返回每个模型的处理结果摘要。
func ingestAgentModelData(ctx context.Context, models []AgentModelData) []map[string]any {
	var summaries []map[string]any
	for _, m := range models {
		name := strings.TrimSpace(m.Model)
		if name == "" || len(m.Datas) == 0 {
			continue
		}

		var modelDefID, userID, username string
		err := DB.QueryRowContext(ctx,
			`SELECT ms.id, ms.user_id, COALESCE(u.username,'')
			 FROM model_settings ms LEFT JOIN users u ON u.id = ms.user_id
			 WHERE ms.model_id=$1 LIMIT 1`, name).Scan(&modelDefID, &userID, &username)
		if err != nil {
			// 回退：按模型名称匹配
			err = DB.QueryRowContext(ctx,
				`SELECT ms.id, ms.user_id, COALESCE(u.username,'')
				 FROM model_settings ms LEFT JOIN users u ON u.id = ms.user_id
				 WHERE ms.name=$1 LIMIT 1`, name).Scan(&modelDefID, &userID, &username)
		}
		if err != nil {
			summaries = append(summaries, map[string]any{"model": name, "status": "skipped", "message": "模型定义不存在"})
			continue
		}

		tx, terr := DB.BeginTx(ctx, nil)
		if terr != nil {
			summaries = append(summaries, map[string]any{"model": name, "status": "failed", "message": terr.Error()})
			continue
		}

		success, fail := 0, 0
		var errMsgs []string
		for i, dataMap := range m.Datas {
			body := map[string]any{
				"model_definition_id": modelDefID,
				"data":                dataMap,
			}
			// Agent 上报保持「按唯一键 upsert」：采集是周期性重复的，报错会让整批数据入库失败。
			if _, cerr := createSingleModelInstance(ctx, tx, userID, username, body, uniqueConflictUpsert); cerr != nil {
				fail++
				errMsgs = append(errMsgs, fmt.Sprintf("#%d %s", i+1, cerr.Error()))
			} else {
				success++
			}
		}

		if fail == 0 {
			if cerr := tx.Commit(); cerr != nil {
				_ = tx.Rollback()
				summaries = append(summaries, map[string]any{"model": name, "status": "failed", "message": cerr.Error()})
				continue
			}
		} else {
			_ = tx.Rollback()
		}

		msg := fmt.Sprintf("成功 %d，失败 %d", success, fail)
		if len(errMsgs) > 0 {
			joined := strings.Join(errMsgs, "；")
			if len(joined) > 500 {
				joined = joined[:500] + "..."
			}
			msg += "：" + joined
		}
		status := "success"
		if fail > 0 && success > 0 {
			status = "partial"
		} else if fail > 0 {
			status = "failed"
		}
		summaries = append(summaries, map[string]any{"model": name, "status": status, "message": msg})
	}
	return summaries
}

// @Summary      Agent执行脚本
// @Description  向Agent发送脚本执行请求
// @Tags         Agent管理
// @Accept       json
// @Produce      json
// @Param        id       path      string            true  "Agent ID"
// @Param        payload  body      AgentExecRequest  true  "Execution request"
// @Success      200      {object}  AgentExecResponse
// @Router       /agents/{id}/exec [post]
func AgentExecute(w http.ResponseWriter, r *http.Request) {
	agentID := mux.Vars(r)["id"]

	var payload AgentExecRequest
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		JsonError(w, "invalid payload", http.StatusBadRequest)
		return
	}

	if payload.ScriptType == "" {
		JsonError(w, "script_type is required", http.StatusBadRequest)
		return
	}

	if payload.Content == "" {
		JsonError(w, "content is required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var agentIP string
	err := DB.QueryRowContext(ctx,
		`SELECT ip FROM agents WHERE id = $1 OR agent_id = $1`, agentID).Scan(&agentIP)
	if err != nil {
		JsonError(w, "agent not found", http.StatusNotFound)
		return
	}

	agentAddr := agentnet.Addr(agentIP)

	JsonOK(w, map[string]any{
		"agent_address": agentAddr,
		"task_id":       payload.TaskID,
		"message":       "use agent api to execute",
	})
}

// @Summary      获取Agent列表
// @Description  分页获取已注册的Agent列表，支持按状态过滤与关键字搜索；返回在线/离线聚合数
// @Tags         Agent管理
// @Produce      json
// @Param        page      query  int    false  "页码，默认1"
// @Param        per_page  query  int    false  "每页数量，默认20，最大500"
// @Param        status    query  string false  "按状态过滤 online/offline"
// @Param        search    query  string false  "搜索主机名/IP/Agent ID"
// @Success      200       {object}  map[string]any
// @Router       /agents [get]
func ListAgents(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// 根据最后心跳时间动态判断在线状态（超过2分钟未心跳视为离线）
	const statusExpr = `CASE WHEN last_heartbeat IS NULL OR last_heartbeat < NOW() - INTERVAL '2 minutes' THEN 'offline' ELSE 'online' END`

	q := r.URL.Query()
	page := atoiDefault(q.Get("page"), 1)
	if page < 1 {
		page = 1
	}
	perPage := atoiDefault(q.Get("per_page"), 20)
	if perPage < 1 {
		perPage = 20
	}
	if perPage > 500 {
		perPage = 500
	}
	statusFilter := strings.TrimSpace(q.Get("status"))
	search := strings.TrimSpace(q.Get("search"))

	// WHERE 条件（分页查询与计数共用）
	var conds []string
	var args []any
	if statusFilter == "online" || statusFilter == "offline" {
		conds = append(conds, statusExpr+" = $"+strconv.Itoa(len(args)+1))
		args = append(args, statusFilter)
	}
	if search != "" {
		like := "%" + search + "%"
		li := len(args) + 1
		conds = append(conds, fmt.Sprintf("(hostname ILIKE $%d OR ip ILIKE $%d OR agent_id ILIKE $%d)", li, li, li))
		args = append(args, like)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	// 全局聚合数（不受过滤影响，用于顶部统计卡片）
	var allTotal, onlineAll, offlineAll int
	DB.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE %s = 'online'),
		       COUNT(*) FILTER (WHERE %s = 'offline')
		FROM agents`, statusExpr, statusExpr)).Scan(&allTotal, &onlineAll, &offlineAll)

	// 过滤后的总数（用于分页）
	var filteredTotal int
	DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM agents"+where, args...).Scan(&filteredTotal)

	// 分页查询
	listSQL := fmt.Sprintf(`SELECT id, agent_id, COALESCE(device_id, 0), hostname, ip, os, os_version, arch, agent_version, 
		%s as status,
		last_heartbeat, COALESCE(pending_update, false), COALESCE(pending_uninstall, false), created_at, updated_at FROM agents%s
		ORDER BY last_heartbeat DESC NULLS LAST LIMIT $%d OFFSET $%d`,
		statusExpr, where, len(args)+1, len(args)+2)
	listArgs := append(append([]any{}, args...), perPage, (page-1)*perPage)

	rows, err := DB.QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var agents []AgentRecord
	for rows.Next() {
		var a AgentRecord
		var lastHeartbeat sql.NullString
		if err := rows.Scan(&a.ID, &a.AgentID, &a.DeviceID, &a.Hostname, &a.IP, &a.OS, &a.OSVersion,
			&a.Arch, &a.AgentVersion, &a.Status, &lastHeartbeat, &a.PendingUpdate, &a.PendingUninstall, &a.CreatedAt, &a.UpdatedAt); err != nil {
			continue
		}
		if lastHeartbeat.Valid {
			a.LastHeartbeat = lastHeartbeat.String
		}
		agents = append(agents, a)
	}

	if agents == nil {
		agents = []AgentRecord{}
	}

	JsonOK(w, map[string]any{
		"agents":    agents,
		"items":     agents, // 兼容前端两种取法
		"total":     filteredTotal,
		"all_total": allTotal,
		"online":    onlineAll,
		"offline":   offlineAll,
		"page":      page,
		"per_page":  perPage,
		"pages":     (filteredTotal + perPage - 1) / perPage,
	})
}

// atoiDefault 将字符串转 int，失败时返回默认值。
func atoiDefault(s string, def int) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

// @Summary      获取Agent详情
// @Description  根据ID获取Agent详细信息
// @Tags         Agent管理
// @Produce      json
// @Param        id   path  string  true  "Agent ID"
// @Success      200  {object}  AgentRecord
// @Router       /agents/{id} [get]
func GetAgent(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var a AgentRecord
	var lastHeartbeat sql.NullString
	err := DB.QueryRowContext(ctx,
		`SELECT id, agent_id, hostname, ip, os, os_version, arch, agent_version,
		 CASE WHEN last_heartbeat IS NULL THEN 'offline'
		      WHEN last_heartbeat < NOW() - INTERVAL '2 minutes' THEN 'offline'
		      ELSE 'online' END as status,
		 last_heartbeat, created_at, updated_at
		 FROM agents WHERE id = $1 OR agent_id = $1`, id).
		Scan(&a.ID, &a.AgentID, &a.Hostname, &a.IP, &a.OS, &a.OSVersion,
			&a.Arch, &a.AgentVersion, &a.Status, &lastHeartbeat, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		JsonError(w, "agent not found", http.StatusNotFound)
		return
	}

	if lastHeartbeat.Valid {
		a.LastHeartbeat = lastHeartbeat.String
	}

	JsonOK(w, a)
}

// @Summary      删除Agent
// @Description  根据ID删除Agent
// @Tags         Agent管理
// @Produce      json
// @Param        id   path  string  true  "Agent ID"
// @Success      200  {object}  map[string]bool
// @Router       /agents/{id} [delete]
func DeleteAgent(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	result, err := DB.ExecContext(ctx, `DELETE FROM agents WHERE id = $1 OR agent_id = $1`, id)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "agent not found", http.StatusNotFound)
		return
	}

	JsonOK(w, map[string]bool{"ok": true})
}

// @Summary      触发Agent更新
// @Description  手动触发指定Agent立即执行版本更新，优先直接通知Agent，失败则通过心跳机制下发
// @Tags         Agent管理
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "Agent ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Router       /agents/{id}/update [post]
func UpdateAgent(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	// 获取agent信息
	var agentID, agentIP string
	agentPort := agentnet.ExecPort()
	DB.QueryRowContext(ctx, `SELECT agent_id, ip FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1`, id).Scan(&agentID, &agentIP)
	if agentID == "" {
		agentID = id
	}

	logID := CreateUpdateLog(agentID, "manual", "pending", "管理员触发更新")

	// 尝试直接调用Agent更新接口
	if agentIP != "" {
		agentURL := fmt.Sprintf("http://%s:%d/api/v1/update", agentIP, agentPort)
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Post(agentURL, "application/json", nil)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				UpdateLogStatus(logID, "triggered", "已直接通知Agent执行更新")
				JsonOK(w, map[string]any{"ok": true, "log_id": logID, "method": "direct"})
				return
			}
		}
		slog.Warn("direct agent update failed, falling back to heartbeat", "error", err, "ip", agentIP)
	}

	// 直接调用失败，走心跳机制
	result, err := DB.ExecContext(ctx,
		`UPDATE agents SET pending_update = true, updated_at = NOW() WHERE (id = $1 OR agent_id = $1) AND status = 'online'`, id)
	if err != nil {
		UpdateLogStatus(logID, "failed", err.Error())
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	affected, _ := result.RowsAffected()
	if affected == 0 {
		UpdateLogStatus(logID, "failed", "agent离线或不存在")
		JsonError(w, "agent not found or offline", http.StatusNotFound)
		return
	}

	UpdateLogStatus(logID, "triggered", "更新指令已下发，等待Agent心跳时执行")
	JsonOK(w, map[string]any{"ok": true, "log_id": logID, "method": "heartbeat"})
}

// @Summary      批量更新Agent
// @Description  批量触发多个Agent执行版本更新
// @Tags         Agent管理
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "Agent ids to update"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Router       /agents/batch-update [post]
func BatchUpdateAgents(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		JsonError(w, "invalid payload", http.StatusBadRequest)
		return
	}

	if len(req.IDs) == 0 {
		JsonError(w, "ids is required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	args := make([]any, len(req.IDs))
	placeholders := make([]string, len(req.IDs))
	for i, id := range req.IDs {
		args[i] = id
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}

	query := fmt.Sprintf(
		`UPDATE agents SET pending_update = true, updated_at = NOW() WHERE (id IN (%s) OR agent_id IN (%s)) AND status = 'online'`,
		strings.Join(placeholders, ","), strings.Join(placeholders, ","))

	allArgs := make([]any, len(req.IDs)*2)
	copy(allArgs, args)
	copy(allArgs[len(req.IDs):], args)

	result, err := DB.ExecContext(ctx, query, allArgs...)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	affected, _ := result.RowsAffected()

	// 并发调用每个agent的更新接口
	var wg sync.WaitGroup
	for _, id := range req.IDs {
		var agentID, agentIP string
		DB.QueryRowContext(ctx, `SELECT agent_id, ip FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1`, id).Scan(&agentID, &agentIP)
		if agentID == "" {
			agentID = id
		}

		logID := CreateUpdateLog(agentID, "batch", "pending", "批量更新触发")

		if agentIP != "" {
			wg.Add(1)
			go func(ip, lid string) {
				defer wg.Done()
				agentURL := agentnet.UpdateURL(ip)
				client := &http.Client{Timeout: 5 * time.Second}
				resp, err := client.Post(agentURL, "application/json", nil)
				if err == nil {
					defer resp.Body.Close()
					if resp.StatusCode == http.StatusOK {
						UpdateLogStatus(lid, "triggered", "已直接通知Agent执行更新")
						return
					}
				}
				UpdateLogStatus(lid, "triggered", "直接通知失败，等待心跳执行")
			}(agentIP, logID)
		} else {
			UpdateLogStatus(logID, "triggered", "Agent离线，等待上线后心跳执行")
		}
	}
	wg.Wait()

	JsonOK(w, map[string]any{"ok": true, "updated": affected})
}

// @Summary      下载Agent二进制文件
// @Description  下载指定操作系统和架构的cmdb-agent二进制文件，如不存在或版本过旧则自动编译
// @Tags         Agent管理
// @Produce      octet-stream
// @Param        os   query  string  false  "Target OS (linux/darwin/windows)"  default(linux)
// @Param        arch query  string  false  "Target arch (amd64/arm64)"         default(amd64)
// @Success      200  {file}  binary
// @Router       /agents/download [get]
func DownloadAgent(w http.ResponseWriter, r *http.Request) {
	targetOS := r.URL.Query().Get("os")
	targetArch := r.URL.Query().Get("arch")
	if targetOS == "" {
		targetOS = "linux"
	}
	if targetArch == "" {
		targetArch = "amd64"
	}
	_, _, ok := normalizeAgentPlatform(targetOS, targetArch)
	if !ok {
		JsonError(w, "非法的 os/arch 参数", http.StatusBadRequest)
		return
	}

	remoteVersion := loadAgentVersion()

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	info, exists, err := agentBinaryMeta(ctx, targetOS, targetArch)
	if err != nil {
		slog.Error("query agent binary meta failed", "error", err, "os", targetOS, "arch", targetArch)
		JsonError(w, "查询安装包失败: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// 无缓存 → 若本节点具备在线编译则编译并入库；否则 503
	if !exists {
		if buildable, reason := agentBuildAvailable(getAgentDir()); buildable {
			slog.Info("building agent binary", "os", targetOS, "arch", targetArch, "version", remoteVersion)
			buildAgentBinary(w, r, targetOS, targetArch, remoteVersion)
			return
		} else {
			JsonError(w, fmt.Sprintf("服务端没有该平台的 agent 二进制，且无法在线编译（%s）；请在 Agent 管理中上传预编译包，或安装 Go 工具链", reason), http.StatusServiceUnavailable)
			return
		}
	}

	// 版本不匹配 → 若本节点能编译则重编译并入库；否则回退返回旧缓存
	if info.Version != remoteVersion {
		if buildable, _ := agentBuildAvailable(getAgentDir()); buildable {
			slog.Info("rebuilding stale agent binary", "os", targetOS, "arch", targetArch, "cached_version", info.Version, "target_version", remoteVersion)
			buildAgentBinary(w, r, targetOS, targetArch, remoteVersion)
			return
		}
		slog.Warn("serving stale cached binary (cannot rebuild online)",
			"os", targetOS, "arch", targetArch, "cached_version", info.Version, "target_version", remoteVersion)
	}

	if err := serveAgentBinaryFromDB(w, r, targetOS, targetArch); err != nil {
		slog.Error("serve agent binary", "error", err, "os", targetOS, "arch", targetArch)
		JsonError(w, "读取安装包失败: "+err.Error(), http.StatusInternalServerError)
	}
}

// serveAgentBinaryFromDB 从 Postgres 加载二进制并流式返回，附带 Content-Disposition。
func serveAgentBinaryFromDB(w http.ResponseWriter, r *http.Request, targetOS, targetArch string) error {
	content, _, err := agentBinaryLoad(r.Context(), targetOS, targetArch)
	if err != nil {
		return err
	}
	serveFilename := "cmdb-agent"
	if targetOS == "windows" {
		serveFilename = "cmdb-agent.exe"
	}
	http.ServeContent(w, r, serveFilename, time.Time{}, bytes.NewReader(content))
	return nil
}

func buildAgentBinary(w http.ResponseWriter, r *http.Request, targetOS, targetArch, version string) {
	agentDir := getAgentDir()
	// 编译到临时文件，避免污染各节点本地目录；编译成功后统一入库。
	tmp, err := os.CreateTemp("", "cmdb-agent-build-*")
	if err != nil {
		JsonError(w, "创建临时文件失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	agentPath := tmp.Name()
	tmp.Close()
	defer os.Remove(agentPath)

	buildCmd := fmt.Sprintf("cd %q && GOOS=%s GOARCH=%s go build -trimpath -ldflags \"-X main.version=%s\" -o %q ./cmd/agent/",
		agentDir, targetOS, targetArch, version, agentPath)

	// Agent 二进制编译超时，取自 EXEC_TIMEOUT.agent_build_sec
	ctx, cancel := context.WithTimeout(context.Background(), execfg.AgentBuild())
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-c", buildCmd)
	cmd.Env = buildAgentEnv(agentDir)
	output, err := cmd.CombinedOutput()
	if err != nil {
		slog.Error("agent build failed", "error", err, "output", string(output))
		JsonError(w, fmt.Sprintf("build failed: %v", err), http.StatusInternalServerError)
		return
	}

	data, err := os.ReadFile(agentPath)
	if err != nil {
		JsonError(w, fmt.Sprintf("read binary: %v", err), http.StatusInternalServerError)
		return
	}

	// 编译产物写回 DB，令所有节点共享
	storeCtx, storeCancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer storeCancel()
	if err := agentBinaryPut(storeCtx, targetOS, targetArch, version, data, "online-build"); err != nil {
		slog.Error("store built agent binary failed", "error", err, "os", targetOS, "arch", targetArch)
		JsonError(w, "编译产物入库失败: "+err.Error(), http.StatusInternalServerError)
		return
	}

	slog.Info("agent built and stored", "os", targetOS, "arch", targetArch, "version", version, "bytes", len(data))

	serveFilename := "cmdb-agent"
	if targetOS == "windows" {
		serveFilename = "cmdb-agent.exe"
	}
	http.ServeContent(w, r, serveFilename, time.Time{}, bytes.NewReader(data))
}

// buildAgentEnv 为在线编译准备环境变量：
// 容器/k8s 环境下 HOME 或 GOCACHE 可能不可写，回退到 agent 目录下的本地缓存，保证编译可用。
func buildAgentEnv(agentDir string) []string {
	env := os.Environ()
	if os.Getenv("GOCACHE") == "" {
		cacheDir := filepath.Join(agentDir, ".gocache")
		if err := os.MkdirAll(cacheDir, 0755); err == nil {
			env = append(env, "GOCACHE="+cacheDir)
		}
	}
	if os.Getenv("GOFLAGS") == "" {
		env = append(env, "GOFLAGS=-buildvcs=false")
	}
	if os.Getenv("CGO_ENABLED") == "" {
		env = append(env, "CGO_ENABLED=0")
	}
	return env
}

// agentBinName 根据 os/arch 生成二进制文件名（含 windows 的 .exe）。
func agentBinName(targetOS, targetArch string) string {
	name := fmt.Sprintf("cmdb-agent-%s-%s", targetOS, targetArch)
	if targetOS == "windows" {
		name += ".exe"
	}
	return name
}

// normalizeAgentPlatform 校验并规范化 os/arch，防止路径穿越；非法时返回 ok=false。
func normalizeAgentPlatform(targetOS, targetArch string) (string, string, bool) {
	targetOS = strings.ToLower(strings.TrimSpace(targetOS))
	targetArch = strings.ToLower(strings.TrimSpace(targetArch))
	switch targetOS {
	case "linux", "darwin", "windows":
	default:
		return "", "", false
	}
	switch targetArch {
	case "amd64", "arm64", "386":
	default:
		return "", "", false
	}
	return targetOS, targetArch, true
}

// @Summary      上传预编译Agent二进制
// @Description  管理员上传预编译的 cmdb-agent 二进制，写入 agent 产物目录并更新版本戳，
// @Description  用于服务端无 Go 工具链时提供下载/自更新。multipart/form-data。
// @Tags         Agent管理
// @Accept       multipart/form-data
// @Produce      json
// @Param        file    formData file   true  "预编译的 agent 二进制文件"
// @Param        os      formData string false "目标 OS(linux/darwin/windows)，缺省时从文件名解析"
// @Param        arch    formData string false "目标架构(amd64/arm64/386)，缺省时从文件名解析"
// @Param        version formData string false "该二进制版本号，缺省时沿用当前 VERSION；提供时会同步更新 VERSION"
// @Success      200     {object} map[string]any
// @Failure      400     {object} map[string]string
// @Router       /agents/binary [post]
func UploadAgentBinary(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(agentMaxBinaryBytes + (1 << 20)); err != nil {
		JsonError(w, "解析上传表单失败: "+err.Error(), 400)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		JsonError(w, "缺少上传文件(file)", 400)
		return
	}
	defer file.Close()

	targetOS := r.FormValue("os")
	targetArch := r.FormValue("arch")
	// 未显式指定时尝试从文件名解析，如 cmdb-agent-linux-amd64 / cmdb-agent-windows-amd64.exe
	if targetOS == "" || targetArch == "" {
		base := filepath.Base(header.Filename)
		base = strings.TrimSuffix(base, ".exe")
		fields := strings.Split(base, "-") // [cmdb, agent, linux, amd64]
		if len(fields) >= 4 {
			if targetOS == "" {
				targetOS = fields[len(fields)-2]
			}
			if targetArch == "" {
				targetArch = fields[len(fields)-1]
			}
		}
	}
	targetOS, targetArch, ok := normalizeAgentPlatform(targetOS, targetArch)
	if !ok {
		JsonError(w, "无法确定合法的 os/arch（支持 linux/darwin/windows + amd64/arm64/386）", 400)
		return
	}

	version := strings.TrimSpace(r.FormValue("version"))
	providedVersion := version != ""
	if version == "" {
		version = loadAgentVersion() // 缺省沿用当前全局版本，使该二进制直接可分发
	}

	// 读取上传内容（限 agentMaxBinaryBytes）
	content, err := io.ReadAll(io.LimitReader(file, agentMaxBinaryBytes+1))
	if err != nil {
		JsonError(w, "读取上传文件失败: "+err.Error(), 500)
		return
	}
	if len(content) == 0 {
		JsonError(w, "上传文件为空", 400)
		return
	}
	if len(content) > agentMaxBinaryBytes {
		JsonError(w, fmt.Sprintf("二进制过大，超过上限 %d MB", agentMaxBinaryBytes>>20), 400)
		return
	}

	uploadedBy := GetUsername(r)

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := agentBinaryPut(ctx, targetOS, targetArch, version, content, uploadedBy); err != nil {
		JsonError(w, "保存二进制到数据库失败: "+err.Error(), 500)
		return
	}

	// 显式提供版本时同步更新全局版本，让心跳/自更新感知最新版
	if providedVersion {
		if err := agentSetLatestVersion(version); err != nil {
			slog.Warn("update agent latest version failed", "error", err)
		}
	}

	slog.Info("agent binary uploaded", "os", targetOS, "arch", targetArch, "version", version, "bytes", len(content))
	JsonOK(w, map[string]any{
		"success": true,
		"os":      targetOS,
		"arch":    targetArch,
		"version": version,
		"bytes":   len(content),
		"storage": "postgres",
		"message": "上传成功，已存入数据库，所有节点均可下载/自更新",
	})
}

// @Summary      删除Agent安装包
// @Description  从服务端（Postgres）删除指定 os/arch 已入库的 Agent 二进制产物
// @Tags         Agent管理
// @Produce      json
// @Param        os   query  string  true  "Target OS (linux/darwin/windows)"
// @Param        arch query  string  true  "Target arch (amd64/arm64/386)"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Router       /agents/binary [delete]
func DeleteAgentBinary(w http.ResponseWriter, r *http.Request) {
	targetOS := r.URL.Query().Get("os")
	targetArch := r.URL.Query().Get("arch")
	targetOS, targetArch, ok := normalizeAgentPlatform(targetOS, targetArch)
	if !ok {
		JsonError(w, "非法的 os/arch 参数（支持 linux/darwin/windows + amd64/arm64/386）", 400)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	affected, err := agentBinaryDelete(ctx, targetOS, targetArch)
	if err != nil {
		JsonError(w, "删除安装包失败: "+err.Error(), 500)
		return
	}
	if affected == 0 {
		JsonError(w, "该平台没有已入库的安装包", 404)
		return
	}

	slog.Info("agent binary deleted", "os", targetOS, "arch", targetArch, "by", GetUsername(r))
	JsonOK(w, map[string]any{
		"success": true,
		"os":      targetOS,
		"arch":    targetArch,
		"message": "已删除服务端安装包",
	})
}

// @Summary      查看Agent分发目录状态
// @Description  返回 agent 产物目录、当前版本、是否可在线编译，及各平台已预置的二进制与版本，用于运维排查
// @Tags         Agent管理
// @Produce      json
// @Success      200 {object} map[string]any
// @Router       /agents/distribution [get]
func GetAgentDistribution(w http.ResponseWriter, r *http.Request) {
	agentDir := getAgentDir()
	buildable, reason := agentBuildAvailable(agentDir)

	type platform struct {
		OS         string `json:"os"`
		Arch       string `json:"arch"`
		Version    string `json:"version"`
		Size       int64  `json:"size"`
		UploadedBy string `json:"uploaded_by"`
		UploadedAt string `json:"uploaded_at"`
	}
	var platforms []platform

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if list, err := agentBinaryList(ctx); err != nil {
		slog.Warn("list agent binaries failed", "error", err)
	} else {
		for _, b := range list {
			platforms = append(platforms, platform{
				OS:         b.OS,
				Arch:       b.Arch,
				Version:    b.Version,
				Size:       b.Size,
				UploadedBy: b.UploadedBy,
				UploadedAt: b.UploadedAt.Format("2006-01-02 15:04:05"),
			})
		}
	}

	JsonOK(w, map[string]any{
		"agent_dir":      agentDir,
		"storage":        "postgres",
		"latest_version": loadAgentVersion(),
		"can_build":      buildable,
		"build_reason":   reason,
		"platforms":      platforms,
	})
}

// @Summary      下载Agent配置文件
// @Description  下载agent.yaml配置文件
// @Tags         Agent管理
// @Produce      application/yaml
// @Success      200  {file}  yaml
// @Router       /agents/config [get]
func DownloadAgentConfig(w http.ResponseWriter, r *http.Request) {
	configPath := getAgentConfigPath()

	data, err := os.ReadFile(configPath)
	if err != nil {
		http.Error(w, "Failed to read config file", http.StatusInternalServerError)
		return
	}

	configContent := string(data)
	configContent = strings.Replace(configContent,
		"id: 8ad856c1-2d53-4c89-a172-b3dc30d1effd",
		"id: "+uuid.New().String(), 1)

	// 如果指定了device_id，注入到配置中
	if deviceID := r.URL.Query().Get("device_id"); deviceID != "" {
		configContent = strings.Replace(configContent,
			"id: ", "device_id: "+deviceID+"\n  id: ", 1)
	}

	// server_url 按请求方实际访问地址自动回填：模板里留 127.0.0.1 也能下载即用。
	// 走浏览器安装的下载流程，端口信息缺失时仍按当前访问地址写入（比留 127.0.0.1 更可用）。
	configContent = RewriteAgentServerURL(configContent, APIOriginFromRequest(r))

	w.Header().Set("Content-Disposition", "attachment; filename=agent.yaml")
	w.Header().Set("Content-Type", "text/yaml")
	w.Write([]byte(configContent))
}

// @Summary      获取Agent配置内容
// @Description  获取agent.yaml配置文件内容，用于自动更新
// @Tags         Agent管理
// @Produce      json
// @Success      200  {object}  map[string]string
// @Router       /agents/config/content [get]
func GetAgentConfigContent(w http.ResponseWriter, r *http.Request) {
	configPath := getAgentConfigPath()

	data, err := os.ReadFile(configPath)
	if err != nil {
		http.Error(w, "Failed to read config file", http.StatusInternalServerError)
		return
	}

	// Agent 自更新会用本接口内容覆盖本地配置（仅保留 id/token）：
	// 这里把 server_url 回填成该 Agent 本次请求实际使用的地址，
	// 避免模板里的 http://127.0.0.1:5003 把已上线 Agent 的回调地址刷成本机地址导致掉线。
	// 用 AgentServerOrigin 而非直接取访问地址：反代丢端口时宁可不改写，也不能改坏已可用的地址。
	content := RewriteAgentServerURL(string(data), AgentServerOrigin(r))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"content": content,
	})
}

func getAgentConfigPath() string {
	if path := os.Getenv("CMDB_AGENT_CONFIG_PATH"); path != "" {
		return path
	}

	// 其次使用统一的 agent 产物目录（CMDB_AGENT_DIR / ../agent）
	agentCfg := filepath.Join(getAgentDir(), "configs", "agent.yaml")
	if _, err := os.Stat(agentCfg); err == nil {
		return agentCfg
	}

	if dir, err := os.Getwd(); err == nil {
		for i := 0; i < 10; i++ {
			configPath := filepath.Join(dir, "agent", "configs", "agent.yaml")
			if _, err := os.Stat(configPath); err == nil {
				return configPath
			}
			configPath = filepath.Join(dir, "configs", "agent.yaml")
			if _, err := os.Stat(configPath); err == nil {
				return configPath
			}
			configPath = filepath.Join(dir, "agent.yaml")
			if _, err := os.Stat(configPath); err == nil {
				return configPath
			}
			dir = filepath.Dir(dir)
			if dir == "/" || dir == "." {
				break
			}
		}
	}

	return "agent/configs/agent.yaml"
}

// @Summary      获取Agent数据上报记录
// @Description  获取指定Agent采集到的数据上报记录
// @Tags         Agent管理
// @Produce      json
// @Param        id       path      string  true  "Agent ID"
// @Param        limit    query     int     false "Limit number of records"
// @Success      200      {object}  map[string]any
// @Router       /agents/{id}/data [get]
func GetAgentDataReports(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		maxLimit := 500
		if r.URL.Query().Get("minutes") != "" {
			maxLimit = 2000
		}
		if n, err := strconv.Atoi(l); err == nil && n > 0 && n <= maxLimit {
			limit = n
		}
	}

	since := r.URL.Query().Get("since")
	minutes := r.URL.Query().Get("minutes")

	var query string
	var args []any
	agentIDQuery := `(SELECT agent_id FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1)`

	if minutes != "" {
		query = `SELECT id, agent_id, hostname, data, created_at
		 FROM agent_data_reports
		 WHERE agent_id = ` + agentIDQuery + ` AND created_at >= NOW() - ($2 || ' minutes')::INTERVAL
		 ORDER BY created_at DESC
		 LIMIT $3`
		args = []any{id, minutes, limit}
	} else if since != "" {
		query = `SELECT id, agent_id, hostname, data, created_at
		 FROM agent_data_reports
		 WHERE agent_id = ` + agentIDQuery + ` AND created_at > $2
		 ORDER BY created_at DESC
		 LIMIT $3`
		args = []any{id, since, limit}
	} else {
		query = `SELECT id, agent_id, hostname, data, created_at
		 FROM agent_data_reports
		 WHERE agent_id = ` + agentIDQuery + `
		 ORDER BY created_at DESC
		 LIMIT $2`
		args = []any{id, limit}
	}

	rows, err := DB.QueryContext(ctx, query, args...)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var reports []map[string]any
	for rows.Next() {
		var reportID, agentID, hostname, dataJSON, createdAt string
		if err := rows.Scan(&reportID, &agentID, &hostname, &dataJSON, &createdAt); err != nil {
			continue
		}
		var data map[string]any
		json.Unmarshal([]byte(dataJSON), &data)
		reports = append(reports, map[string]any{
			"id":         reportID,
			"agent_id":   agentID,
			"hostname":   hostname,
			"data":       data,
			"created_at": createdAt,
		})
	}

	if reports == nil {
		reports = []map[string]any{}
	}

	JsonOK(w, map[string]any{
		"reports": reports,
		"total":   len(reports),
	})
}

// @Summary      获取Agent数据摘要
// @Description  获取指定Agent最近一次的数据上报
// @Tags         Agent管理
// @Produce      json
// @Param        id   path  string  true  "Agent ID"
// @Success      200  {object}  map[string]any
// @Router       /agents/{id}/data/latest [get]
func GetAgentLatestData(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	// 优先读取“最新快照”表（每次上报都会覆盖，与监控数据上传开关无关）。
	var dataJSON, createdAt string
	err := DB.QueryRowContext(ctx,
		`SELECT data, created_at
		 FROM agent_data_latest
		 WHERE agent_id = (SELECT agent_id FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1)`, id).Scan(&dataJSON, &createdAt)
	if err != nil {
		// 回退：兼容快照表尚未写入的历史部署，退回监控历史表的最后一条。
		err = DB.QueryRowContext(ctx,
			`SELECT data, created_at
			 FROM agent_data_reports
			 WHERE agent_id = (SELECT agent_id FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1)
			 ORDER BY created_at DESC
			 LIMIT 1`, id).Scan(&dataJSON, &createdAt)
		if err != nil {
			JsonError(w, "no data found", http.StatusNotFound)
			return
		}
	}

	var data map[string]any
	json.Unmarshal([]byte(dataJSON), &data)

	JsonOK(w, map[string]any{
		"data":       data,
		"created_at": createdAt,
	})
}

// @Summary      清理Agent历史数据
// @Description  删除指定Agent在N天(默认30天)之前的监控数据上报记录
// @Tags         Agent管理
// @Produce      json
// @Param        id     path   string  true  "Agent ID"
// @Param        days   query  int     false "保留天数(默认30)"
// @Success      200    {object}  map[string]any
// @Router       /agents/{id}/data/cleanup [delete]
func CleanupAgentOldData(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	days := 30
	if d := r.URL.Query().Get("days"); d != "" {
		if n, err := strconv.Atoi(d); err == nil && n > 0 {
			days = n
		}
	}

	res, err := DB.ExecContext(ctx,
		`DELETE FROM agent_data_reports
		 WHERE agent_id = (SELECT agent_id FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1)
		   AND created_at < NOW() - ($2 || ' days')::INTERVAL`, id, days)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var deleted int64
	if n, err := res.RowsAffected(); err == nil {
		deleted = n
	}

	JsonOK(w, map[string]any{
		"message": fmt.Sprintf("已清理 %d 天之前的 %d 条数据", days, deleted),
		"days":    days,
		"deleted": deleted,
	})
}

// @Summary      获取Agent字段配置
// @Description  获取Agent上报的字段定义
// @Tags         Agent管理
// @Produce      json
// @Param        id   path  string  true  "Agent ID"
// @Success      200  {object}  map[string]any
// @Router       /agents/{id}/fields [get]
func GetAgentFields(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var fieldsJSON string
	err := DB.QueryRowContext(ctx,
		`SELECT COALESCE(fields::text, '[]') FROM agent_fields WHERE agent_id = (SELECT agent_id FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1)`, id).Scan(&fieldsJSON)
	if err != nil {
		JsonOK(w, map[string]any{"fields": []any{}})
		return
	}

	var fields any
	json.Unmarshal([]byte(fieldsJSON), &fields)
	JsonOK(w, map[string]any{"fields": fields})
}

// CreateUpdateLog 创建更新日志
func CreateUpdateLog(agentID, triggerType, status, message string) string {
	logID := uuid.New().String()
	DB.ExecContext(context.Background(),
		`INSERT INTO agent_update_logs (id, agent_id, trigger_type, status, message, created_at)
		 VALUES ($1, $2, $3, $4, $5, NOW())`,
		logID, agentID, triggerType, status, message)
	return logID
}

// UpdateLogStatus 更新日志状态
func UpdateLogStatus(logID, status, message string) {
	DB.ExecContext(context.Background(),
		`UPDATE agent_update_logs SET status = $1, message = $2, completed_at = NOW() WHERE id = $3`,
		status, message, logID)
}

// GetAgentUpdateLogs 获取Agent更新日志（支持分页）
// @Summary      获取Agent更新日志
// @Description  分页获取指定Agent的版本更新日志
// @Tags         Agent管理
// @Produce      json
// @Param        id        path   string  true   "Agent ID"
// @Param        page      query  int     false  "Page number (default 1)"
// @Param        page_size query  int     false  "Items per page (default 5, max 500)"
// @Success      200       {object}  map[string]any
// @Failure      400       {object}  map[string]string
// @Router       /agents/{id}/update-logs [get]
func GetAgentUpdateLogs(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]
	if id == "" {
		JsonError(w, "id is required", http.StatusBadRequest)
		return
	}

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 1 || pageSize > 500 {
		pageSize = 5
	}
	offset := (page - 1) * pageSize

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var total int
	if err := DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM agent_update_logs
		 WHERE agent_id = (SELECT agent_id FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1)`, id).Scan(&total); err != nil {
		slog.Error("count agent update logs", "error", err)
	}

	rows, err := DB.QueryContext(ctx,
		`SELECT id, agent_id, trigger_type, status, message, created_at, completed_at
		 FROM agent_update_logs
		 WHERE agent_id = (SELECT agent_id FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1)
		 ORDER BY created_at DESC
		 LIMIT $2 OFFSET $3`, id, pageSize, offset)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var logs []map[string]any
	for rows.Next() {
		var logID, agentID, triggerType, status, message string
		var createdAt string
		var completedAt *string
		if err := rows.Scan(&logID, &agentID, &triggerType, &status, &message, &createdAt, &completedAt); err != nil {
			continue
		}
		logs = append(logs, map[string]any{
			"id":           logID,
			"agent_id":     agentID,
			"trigger_type": triggerType,
			"status":       status,
			"message":      message,
			"created_at":   createdAt,
			"completed_at": completedAt,
		})
	}

	if logs == nil {
		logs = []map[string]any{}
	}

	JsonOK(w, map[string]any{
		"logs":      logs,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// ===== Agent 卸载 =====

// CreateUninstallLog 创建卸载日志，返回日志ID。hostname 为快照，保证 Agent 记录被删除后仍可查看。
func CreateUninstallLog(agentID, hostname, triggerType, status, message string) string {
	logID := uuid.New().String()
	DB.ExecContext(context.Background(),
		`INSERT INTO agent_uninstall_logs (id, agent_id, hostname, trigger_type, status, message, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, NOW())`,
		logID, agentID, hostname, triggerType, status, message)
	return logID
}

// UpdateUninstallLogStatus 更新卸载日志状态。
func UpdateUninstallLogStatus(logID, status, message string) {
	DB.ExecContext(context.Background(),
		`UPDATE agent_uninstall_logs SET status = $1, message = $2, completed_at = NOW() WHERE id = $3`,
		status, message, logID)
}

// notifyAgentUninstallStatus 直接向 Agent 的 /api/v1/uninstall 下发卸载指令，返回 HTTP 状态码。
// 返回 (200,nil) 表示新版本 Agent 已接受卸载（稍后会自我销毁并回调上报）；
// 返回 (非200,nil) 表示能连通但没有该路由（旧版本 Agent）；返回 (0,err) 表示无法连通。
func notifyAgentUninstallStatus(ip string) (int, error) {
	if ip == "" {
		return 0, fmt.Errorf("empty agent ip")
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Post(agentnet.UninstallURL(ip), "application/json", nil)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

// uninstallScriptPosix 通过 Agent 的执行通道下发到 Linux/macOS 的卸载脚本：
// 以“分离后台进程”方式先让本次 exec 立即返回，随后再结束 Agent 进程并删除其安装目录。
// 安全性：仅终止【进程名为 cmdb-agent 且监听 Agent 端口】的进程，绝不误伤同机部署的 cmdb-server。
// @@PORT@@ 由服务端下发前替换为实际 Agent 监听端口（见 performExecUninstall）。
const uninstallScriptPosix = `APID=$PPID
PORT=@@PORT@@
EXE=$(readlink -f /proc/"$APID"/exe 2>/dev/null)
if [ -z "$EXE" ] || [ ! -x "$EXE" ]; then EXE=$(ps -o args= -p "$APID" 2>/dev/null | awk '{print $1}'); fi
AGENT_BASE=$(basename "$EXE" 2>/dev/null)
AGENT_DIR=$(dirname "$EXE" 2>/dev/null)
export CMDB_AGENT_PID="$APID" CMDB_EXEC_PORT="$PORT" CMDB_AGENT_BASE="$AGENT_BASE" CMDB_AGENT_DIR="$AGENT_DIR"
nohup bash -c '
pids() {
  lsof -tiTCP:"$CMDB_EXEC_PORT" -sTCP:LISTEN 2>/dev/null
  ss -Hltnp "sport = :$CMDB_EXEC_PORT" 2>/dev/null | grep -o "pid=[0-9]*" | cut -d= -f2
}
stop_sig() {
  sig="$1"
  for p in $(pids | sort -u); do
    cn=$(ps -o comm= -p "$p" 2>/dev/null | sed "s/[[:space:]]*\$//")
    if [ "$cn" = "cmdb-agent" ]; then kill -"$sig" "$p" 2>/dev/null; fi
  done
}
sleep 1
if [ "$CMDB_AGENT_BASE" = "cmdb-agent" ]; then kill -TERM "$CMDB_AGENT_PID" 2>/dev/null; fi
stop_sig TERM
sleep 1
if [ "$CMDB_AGENT_BASE" = "cmdb-agent" ]; then kill -KILL "$CMDB_AGENT_PID" 2>/dev/null; fi
stop_sig KILL
if [ "$CMDB_AGENT_BASE" = "cmdb-agent" ] && [ -n "$CMDB_AGENT_DIR" ] && [ "$CMDB_AGENT_DIR" != "/" ]; then
  if [ -f "$CMDB_AGENT_DIR/cmdb-agent" ] || [ -f "$CMDB_AGENT_DIR/configs/agent.yaml" ]; then rm -rf "$CMDB_AGENT_DIR"; fi
fi
' >/dev/null 2>&1 &
echo "UNINSTALL_SCHEDULED port=$PORT dir=$AGENT_DIR"
`

// uninstallScriptWindows 通过执行通道下发到 Windows 的卸载命令（best-effort）：
// 仅终止【映像名为 cmdb-agent.exe 且监听 Agent 端口】的进程，绝不误伤同机部署的 cmdb-server.exe。
const uninstallScriptWindows = `@echo off
set "PORT=@@PORT@@"
for /f "tokens=5" %%p in ('netstat -ano ^| findstr "LISTENING" ^| findstr /C:":%PORT% "') do (
  for /f "tokens=1 delims=," %%n in ('tasklist /FI "PID eq %%p" /FO CSV /NH') do (
    echo %%n|findstr /I /C:"cmdb-agent.exe" >nul 2>&1 && taskkill /F /PID %%p >nul 2>&1
  )
)
ping 127.0.0.1 -n 3 >nul
taskkill /F /IM cmdb-agent.exe >nul 2>&1
rmdir /s /q "%USERPROFILE%\cmdb-agent" >nul 2>&1
echo UNINSTALL_SCHEDULED
`

// performExecUninstall 通过 Agent 的 /api/v1/exec 执行通道触发卸载（兼容不支持原生卸载指令的旧版本 Agent）。
// 由于旧版本 Agent 卸载后不会回调上报，成功触发后由服务端直接完成日志并删除记录。
func performExecUninstall(targetOS, ip string) (bool, string) {
	port := strconv.Itoa(agentnet.ExecPort())
	scriptType := "shell"
	content := strings.ReplaceAll(uninstallScriptPosix, "@@PORT@@", port)
	if strings.EqualFold(targetOS, "windows") {
		scriptType = "bat"
		content = strings.ReplaceAll(uninstallScriptWindows, "@@PORT@@", port)
	}
	body, _ := json.Marshal(AgentExecRequest{
		TaskID:     uuid.New().String(),
		ScriptType: scriptType,
		Content:    content,
		Timeout:    20,
		Params:     map[string]string{},
	})
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Post(agentnet.ExecURL(ip), "application/json", bytes.NewReader(body))
	if err != nil {
		return false, "执行通道不可达: " + err.Error()
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("Agent exec 返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Success bool `json:"success"`
		Data    struct {
			Status   string `json:"status"`
			ExitCode int    `json:"exit_code"`
			Stdout   string `json:"stdout"`
			Stderr   string `json:"stderr"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &parsed)
	out := strings.TrimSpace(parsed.Data.Stdout)
	errOut := strings.TrimSpace(parsed.Data.Stderr)
	if parsed.Data.Status == "completed" && parsed.Data.ExitCode == 0 {
		return true, out
	}
	msg := errOut
	if msg == "" {
		msg = out
	}
	if msg == "" {
		msg = "未知错误"
	}
	return false, "卸载脚本未成功: " + msg
}

// deliverUninstall 对单个 Agent 执行卸载下发，按可用性依次尝试：原生卸载 → 执行通道卸载 → 心跳兜底。
// 返回最终方式：direct / exec / heartbeat / failed。
func deliverUninstall(ctx context.Context, id, agentID, ip, targetOS, logID string) string {
	code, err := notifyAgentUninstallStatus(ip)
	switch {
	case err == nil && code == http.StatusOK:
		// 新版本 Agent：原生卸载，稍后自行回调上报并由 AgentUninstallReport 删除记录
		UpdateUninstallLogStatus(logID, "triggered", "已直接通知Agent执行卸载")
		return "direct"

	case err == nil:
		// 能连通但无原生卸载路由（旧版本 Agent）：改用执行通道
		if ok, msg := performExecUninstall(targetOS, ip); ok {
			completeUninstallByExec(ctx, id, agentID, logID, msg)
			return "exec"
		} else {
			UpdateUninstallLogStatus(logID, "failed", msg)
			DB.ExecContext(ctx, `UPDATE agents SET pending_uninstall = false, updated_at = NOW() WHERE id = $1 OR agent_id = $1`, id)
			return "failed"
		}

	default:
		// 无法直连（服务端→Agent 网络不通）：仍尝试执行通道；失败则回退心跳（需较新版本 Agent 主动拉取）
		if ok, msg := performExecUninstall(targetOS, ip); ok {
			completeUninstallByExec(ctx, id, agentID, logID, msg)
			return "exec"
		}
		UpdateUninstallLogStatus(logID, "triggered", "直连不可达，卸载指令将在Agent下次心跳时执行（需较新版本Agent）")
		return "heartbeat"
	}
}

// completeUninstallByExec 执行通道卸载成功：完成日志、清理该 Agent 关联数据并删除 Agent 记录（旧版本 Agent 不会自行回调）。
func completeUninstallByExec(ctx context.Context, id, agentID, logID, msg string) {
	UpdateUninstallLogStatus(logID, "completed", "已通过执行通道卸载 Agent")
	purgeAgentData(ctx, agentID)
	DB.ExecContext(ctx, `DELETE FROM agents WHERE id = $1 OR agent_id = $1`, id)
	_ = msg
}

// purgeAgentData 清理某个 Agent 卸载后遗留的关联数据，避免 Agent 以相同的确定性 agent_id 重新注册时
// 出现“监控数据/字段/采集脚本/更新日志”等历史残留。
// 保留 agent_uninstall_logs（卸载审计）与全局的 agent_binaries / agent_meta。
func purgeAgentData(ctx context.Context, agentID string) {
	if strings.TrimSpace(agentID) == "" {
		return
	}
	// 监控/上报数据
	DB.ExecContext(ctx, `DELETE FROM agent_data_reports WHERE agent_id = $1`, agentID)
	DB.ExecContext(ctx, `DELETE FROM agent_data_latest WHERE agent_id = $1`, agentID)
	// 字段定义
	DB.ExecContext(ctx, `DELETE FROM agent_fields WHERE agent_id = $1`, agentID)
	// 模型采集脚本
	DB.ExecContext(ctx, `DELETE FROM agent_model_scripts WHERE agent_id = $1`, agentID)
	// 更新日志
	DB.ExecContext(ctx, `DELETE FROM agent_update_logs WHERE agent_id = $1`, agentID)
	// 解除设备绑定（best-effort，列可能为空/不存在时忽略）
	DB.ExecContext(ctx, `UPDATE idc_physical_machines SET agent_id = NULL WHERE agent_id = $1`, agentID)
}

// @Summary      触发Agent卸载
// @Description  向指定Agent下发卸载指令（停止进程并删除安装目录）；依次尝试原生卸载、执行通道、心跳兜底
// @Tags         Agent管理
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "Agent ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Router       /agents/{id}/uninstall [post]
func UninstallAgent(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	var agentID, agentIP, hostname, targetOS, status string
	DB.QueryRowContext(ctx,
		`SELECT agent_id, ip, hostname, os,
		        CASE WHEN last_heartbeat IS NULL OR last_heartbeat < NOW() - INTERVAL '2 minutes' THEN 'offline' ELSE 'online' END AS status
		 FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1`, id).
		Scan(&agentID, &agentIP, &hostname, &targetOS, &status)
	if agentID == "" {
		JsonError(w, "agent not found", http.StatusNotFound)
		return
	}

	logID := CreateUninstallLog(agentID, hostname, "manual", "pending", "管理员触发卸载")

	if status != "online" {
		UpdateUninstallLogStatus(logID, "failed", "Agent离线，无法下发卸载指令")
		JsonError(w, "agent is offline, cannot uninstall", http.StatusConflict)
		return
	}

	// 置“卸载中”标记：前端立即进入卸载中状态（刷新不丢失），直至完成删除记录或失败回滚
	if _, err := DB.ExecContext(ctx,
		`UPDATE agents SET pending_uninstall = true, updated_at = NOW() WHERE (id = $1 OR agent_id = $1)`, id); err != nil {
		UpdateUninstallLogStatus(logID, "failed", err.Error())
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	method := deliverUninstall(ctx, id, agentID, agentIP, targetOS, logID)
	if method == "failed" {
		JsonError(w, "卸载指令下发失败，请检查Agent连通性或升级Agent", http.StatusBadGateway)
		return
	}
	JsonOK(w, map[string]any{"ok": true, "log_id": logID, "method": method})
}

// @Summary      取消Agent卸载
// @Description  清除“卸载中”标记，将Agent恢复为正常状态（用于卸载指令未能送达时的兜底恢复）
// @Tags         Agent管理
// @Produce      json
// @Param        id  path  string  true  "Agent ID"
// @Success      200  {object}  map[string]bool
// @Router       /agents/{id}/uninstall/cancel [post]
func CancelUninstall(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if _, err := DB.ExecContext(ctx,
		`UPDATE agents SET pending_uninstall = false, updated_at = NOW() WHERE id = $1 OR agent_id = $1`, id); err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	JsonOK(w, map[string]bool{"ok": true})
}

// @Summary      批量卸载Agent
// @Description  并发向多个Agent下发卸载指令（原生→执行通道→心跳兜底）
// @Tags         Agent管理
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "Agent ids to uninstall"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Router       /agents/batch-uninstall [post]
func BatchUninstallAgents(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		JsonError(w, "invalid payload", http.StatusBadRequest)
		return
	}
	if len(req.IDs) == 0 {
		JsonError(w, "ids is required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	type target struct {
		id       string
		agentID  string
		hostname string
		ip       string
		os       string
	}
	var targets []target
	for _, id := range req.IDs {
		var t target
		var status string
		t.id = id
		DB.QueryRowContext(ctx,
			`SELECT agent_id, hostname, ip, os,
			        CASE WHEN last_heartbeat IS NULL OR last_heartbeat < NOW() - INTERVAL '2 minutes' THEN 'offline' ELSE 'online' END AS status
			 FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1`, id).
			Scan(&t.agentID, &t.hostname, &t.ip, &t.os, &status)
		if t.agentID == "" {
			CreateUninstallLog(id, "", "batch", "failed", "Agent不存在")
			continue
		}
		if status != "online" {
			CreateUninstallLog(t.agentID, t.hostname, "batch", "failed", "Agent离线，无法下发卸载指令")
			continue
		}
		DB.ExecContext(ctx,
			`UPDATE agents SET pending_uninstall = true, updated_at = NOW() WHERE agent_id = $1`, t.agentID)
		targets = append(targets, t)
	}

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		succeeded int
		failedN   int
	)
	for _, t := range targets {
		wg.Add(1)
		go func(t target) {
			defer wg.Done()
			logID := CreateUninstallLog(t.agentID, t.hostname, "batch", "pending", "批量卸载触发")
			method := deliverUninstall(ctx, t.id, t.agentID, t.ip, t.os, logID)
			mu.Lock()
			if method == "failed" {
				failedN++
			} else {
				succeeded++
			}
			mu.Unlock()
		}(t)
	}
	wg.Wait()

	JsonOK(w, map[string]any{
		"ok":          true,
		"uninstalled": succeeded,
		"failed":      failedN,
		"message":     fmt.Sprintf("卸载指令已下发：%d 个成功，%d 个失败", succeeded, failedN),
	})
}

// @Summary      Agent卸载结果上报
// @Description  Agent 自我销毁前回调本接口，服务端完成卸载日志并删除该Agent记录（免用户认证）
// @Tags         Agent管理
// @Accept       json
// @Produce      json
// @Param        payload  body  object  true  "Uninstall report"
// @Success      200      {object}  map[string]bool
// @Router       /agents/uninstall-report [post]
func AgentUninstallReport(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		AgentID string `json:"agent_id"`
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		JsonError(w, "invalid payload", http.StatusBadRequest)
		return
	}
	if payload.AgentID == "" {
		JsonError(w, "agent_id is required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	status := "completed"
	if payload.Status == "failed" || payload.Status == "error" {
		status = "failed"
	}
	message := payload.Message
	if message == "" {
		if status == "completed" {
			message = "Agent卸载完成"
		} else {
			message = "Agent卸载失败"
		}
	}

	// 找到该 Agent 最近一条进行中的卸载日志并置为终态
	var logID string
	if err := DB.QueryRowContext(ctx,
		`SELECT id FROM agent_uninstall_logs
		 WHERE agent_id = $1 AND status IN ('pending', 'triggered')
		 ORDER BY created_at DESC LIMIT 1`, payload.AgentID).Scan(&logID); err == nil && logID != "" {
		DB.ExecContext(ctx,
			`UPDATE agent_uninstall_logs SET status = $1, message = $2, completed_at = NOW() WHERE id = $3`,
			status, message, logID)
	}

	// 卸载成功：清理关联数据并删除 Agent 记录（前端卡片随之消失）；失败则清除“卸载中”标记，回到可重试状态
	if status == "completed" {
		purgeAgentData(ctx, payload.AgentID)
		DB.ExecContext(ctx, `DELETE FROM agents WHERE agent_id = $1`, payload.AgentID)
	} else {
		DB.ExecContext(ctx, `UPDATE agents SET pending_uninstall = false, updated_at = NOW() WHERE agent_id = $1`, payload.AgentID)
	}

	JsonOK(w, map[string]bool{"ok": true})
}

// @Summary      全局卸载日志
// @Description  分页获取所有Agent卸载记录（顶部“卸载日志”入口）
// @Tags         Agent管理
// @Produce      json
// @Param        page      query  int     false  "Page number (default 1)"
// @Param        page_size query  int     false  "Items per page (default 10, max 500)"
// @Success      200       {object}  map[string]any
// @Router       /agents/uninstall-logs [get]
func ListUninstallLogs(w http.ResponseWriter, r *http.Request) {
	page, pageSize := parseLogPaging(r)

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var total int
	DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_uninstall_logs`).Scan(&total)

	rows, err := DB.QueryContext(ctx,
		`SELECT id, agent_id, hostname, trigger_type, status, message, created_at, completed_at
		 FROM agent_uninstall_logs
		 ORDER BY created_at DESC
		 LIMIT $1 OFFSET $2`, pageSize, (page-1)*pageSize)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	writeUninstallLogs(w, rows, total, page, pageSize)
}

// parseLogPaging 解析日志分页参数。
func parseLogPaging(r *http.Request) (int, int) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 1 || pageSize > 500 {
		pageSize = 10
	}
	return page, pageSize
}

// writeUninstallLogs 将卸载日志查询结果写出为统一 JSON 结构。
func writeUninstallLogs(w http.ResponseWriter, rows *sql.Rows, total, page, pageSize int) {
	logs := []map[string]any{}
	for rows.Next() {
		var (
			logID, agentID, hostname, triggerType, status, message, createdAt string
			completedAt                                                       *string
		)
		if err := rows.Scan(&logID, &agentID, &hostname, &triggerType, &status, &message, &createdAt, &completedAt); err != nil {
			continue
		}
		logs = append(logs, map[string]any{
			"id":           logID,
			"agent_id":     agentID,
			"hostname":     hostname,
			"trigger_type": triggerType,
			"status":       status,
			"message":      message,
			"created_at":   createdAt,
			"completed_at": completedAt,
		})
	}
	JsonOK(w, map[string]any{
		"logs":      logs,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// 设备字段白名单(script_* 允许更新的列)
var deviceColumnWhitelist = map[string]bool{
	"name": true, "server_type": true, "region": true, "environment": true,
	"status": true, "management_ip": true, "out_of_band_ip": true,
	"brand": true, "server_model": true, "os_version": true,
	"serial_number": true, "asset_number": true,
	"start_u_position": true, "occupied_u_count": true, "rack_name": true,
	"cpu_name": true, "cpu_model": true, "cpu_frequency": true,
	"physical_cores": true, "logical_cores": true, "memory_size_gb": true,
	"device_category": true, "specification": true, "responsible_person": true,
	"supplier": true, "source": true,
}

var internalColumns = map[string]bool{
	"id": true, "created_at": true, "updated_at": true,
	"custom_fields": true, "field_update_times": true,
}

func buildDeviceFieldUpdates(data map[string]any) (colUpdates map[string]string, customUpdates map[string]string) {
	colUpdates = make(map[string]string)
	customUpdates = make(map[string]string)
	for k, v := range data {
		// 跳过非标量值(如 disk_partitions 列表)，避免把数组/对象序列化成 Go 字符串写入设备表
		switch v.(type) {
		case []any, map[string]any:
			continue
		}
		col := k
		if strings.HasPrefix(col, "script_") {
			col = col[7:]
		}
		// 跳过内部列
		if internalColumns[col] {
			continue
		}
		// 只允许字母数字下划线，防 SQL 注入
		ok := true
		for _, r := range col {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if deviceColumnWhitelist[col] {
			colUpdates[col] = fmt.Sprintf("%v", v)
		} else {
			customUpdates[col] = fmt.Sprintf("%v", v)
		}
	}
	return
}

// @Summary      绑定Agent到设备
// @Description  将Agent绑定到指定设备，device_id为空时解除绑定
// @Tags         Agent管理
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "agent_id and device_id"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Router       /agents/bind-device [post]
func BindDevice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AgentID  string `json:"agent_id"`
		DeviceID *int   `json:"device_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}
	if req.AgentID == "" {
		JsonError(w, "agent_id is required", http.StatusBadRequest)
		return
	}

	if req.DeviceID != nil {
		_, err := DB.Exec(`UPDATE agents SET device_id=$1, updated_at=NOW() WHERE agent_id=$2`, *req.DeviceID, req.AgentID)
		if err != nil {
			JsonError(w, fmt.Sprintf("update device_id: %v", err), http.StatusInternalServerError)
			return
		}
	} else {
		_, err := DB.Exec(`UPDATE agents SET device_id=NULL, updated_at=NOW() WHERE agent_id=$1`, req.AgentID)
		if err != nil {
			JsonError(w, fmt.Sprintf("clear device_id: %v", err), http.StatusInternalServerError)
			return
		}
	}

	JsonOK(w, map[string]string{"status": "ok"})
}
