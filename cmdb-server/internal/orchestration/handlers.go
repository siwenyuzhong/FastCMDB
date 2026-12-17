package orchestration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"cmdb-server/handlers"
	"cmdb-server/internal/execfg"
	"cmdb-server/internal/execproc"
	"cmdb-server/internal/scriptdeps"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

var (
	cancelCtxMap = map[string]context.CancelFunc{}
	cancelMu     sync.Mutex
)

func registerCancel(execID string, cancel context.CancelFunc) {
	cancelMu.Lock()
	cancelCtxMap[execID] = cancel
	cancelMu.Unlock()
}

func unregisterCancel(execID string) {
	cancelMu.Lock()
	delete(cancelCtxMap, execID)
	cancelMu.Unlock()
}

func cancelExecution(execID string) bool {
	cancelMu.Lock()
	cancel, ok := cancelCtxMap[execID]
	cancelMu.Unlock()
	if ok {
		cancel()
		return true
	}
	return false
}

func jsonOK(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": data})
}

func jsonResult(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

func jsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func lookupUserID(r *http.Request) string {
	token := r.Header.Get("Authorization")
	token = strings.TrimPrefix(token, "Bearer ")
	if token == "" {
		return ""
	}
	var userID string
	DB.QueryRow(`SELECT user_id FROM auth_sessions WHERE token=$1 AND expires_at > NOW()`, token).Scan(&userID)
	return userID
}

func isAdmin(userID string) bool {
	if userID == "" {
		return false
	}
	var count int
	DB.QueryRow(`SELECT COUNT(*) FROM roles r JOIN user_roles ur ON ur.role_id = r.id WHERE ur.user_id=$1 AND r.name='管理员'`, userID).Scan(&count)
	if count > 0 {
		return true
	}
	DB.QueryRow(`SELECT COUNT(*) FROM roles r JOIN user_group_roles ugr ON ugr.role_id = r.id JOIN user_group_members ugm ON ugm.group_id = ugr.group_id WHERE ugm.user_id=$1 AND r.name='管理员'`, userID).Scan(&count)
	return count > 0
}

func hasPermission(userID, permissionCode string) bool {
	if userID == "" {
		return false
	}
	var count int
	DB.QueryRow(`SELECT COUNT(*) FROM permissions p JOIN role_permissions rp ON rp.permission_id = p.id JOIN user_roles ur ON ur.role_id = rp.role_id WHERE ur.user_id=$1 AND p.code=$2`, userID, permissionCode).Scan(&count)
	if count > 0 {
		return true
	}
	DB.QueryRow(`SELECT COUNT(*) FROM permissions p JOIN role_permissions rp ON rp.permission_id = p.id JOIN user_group_roles ugr ON ugr.role_id = rp.role_id JOIN user_group_members ugm ON ugm.group_id = ugr.group_id WHERE ugm.user_id=$1 AND p.code=$2`, userID, permissionCode).Scan(&count)
	if count > 0 {
		return true
	}
	DB.QueryRow(`SELECT COUNT(*) FROM permissions p JOIN user_direct_permissions udp ON udp.permission_id = p.id WHERE udp.user_id=$1 AND p.code=$2`, userID, permissionCode).Scan(&count)
	return count > 0
}

func withPermission(handler http.HandlerFunc, permissionCode string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := lookupUserID(r)
		if userID == "" {
			jsonError(w, "无权限执行此操作", http.StatusForbidden)
			return
		}
		if isAdmin(userID) {
			handler(w, r)
			return
		}
		if !hasPermission(userID, permissionCode) {
			jsonError(w, "无权限执行此操作", http.StatusForbidden)
			return
		}
		handler(w, r)
	}
}

// RegisterRoutes registers the tool orchestration routes natively on the
// /api subrouter. Permission checks are enforced by withPermission.
func RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/orchestration/workflows", withPermission(listWorkflows, "orchestration:read")).Methods("GET")
	api.HandleFunc("/orchestration/workflows", withPermission(createWorkflow, "orchestration:create")).Methods("POST")
	api.HandleFunc("/orchestration/workflows/{id}", withPermission(getWorkflow, "orchestration:read")).Methods("GET")
	api.HandleFunc("/orchestration/workflows/{id}", withPermission(updateWorkflow, "orchestration:update")).Methods("PUT")
	api.HandleFunc("/orchestration/workflows/{id}", withPermission(deleteWorkflow, "orchestration:delete")).Methods("DELETE")
	api.HandleFunc("/orchestration/workflows/{id}/executions", withPermission(listExecutionsHandler, "orchestration:read")).Methods("GET")
	api.HandleFunc("/orchestration/workflows/{id}/executions", withPermission(executeWorkflow, "orchestration:execute")).Methods("POST")
	api.HandleFunc("/orchestration/executions/{execId}", withPermission(getExecutionHandler, "orchestration:read")).Methods("GET")
	api.HandleFunc("/orchestration/executions/{execId}/cancel", withPermission(cancelExecutionHandler, "orchestration:execute")).Methods("POST")
}

// @Summary      获取工作流列表
// @Description  获取所有工作流编排配置
// @Tags         工作流编排
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /orchestration/workflows [get]
func listWorkflows(w http.ResponseWriter, r *http.Request) {
	wfs, err := ListWorkflows()
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonOK(w, wfs)
}

// @Summary      创建工作流
// @Description  创建新的工作流编排配置
// @Tags         工作流编排
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "工作流配置"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /orchestration/workflows [post]
func createWorkflow(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Nodes       string `json:"nodes"`
		Connections string `json:"connections"`
		CreatedBy   string `json:"created_by"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.Nodes == "" {
		body.Nodes = "[]"
	}
	if body.Connections == "" {
		body.Connections = "[]"
	}
	wf, err := CreateWorkflow(body.Name, body.Description, body.Nodes, body.Connections, body.CreatedBy)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, wf)
}

// @Summary      获取工作流详情
// @Description  根据ID获取单个工作流编排配置
// @Tags         工作流编排
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Workflow ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Router       /orchestration/workflows/{id} [get]
func getWorkflow(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	wf, err := GetWorkflow(id)
	if err != nil {
		jsonError(w, "not found", 404)
		return
	}
	jsonResult(w, wf)
}

// @Summary      更新工作流
// @Description  根据ID更新工作流编排配置
// @Tags         工作流编排
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Workflow ID"
// @Param        body  body      object  true  "工作流配置"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /orchestration/workflows/{id} [put]
func updateWorkflow(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Nodes       string `json:"nodes"`
		Connections string `json:"connections"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	wf, err := UpdateWorkflow(id, body.Name, body.Description, body.Nodes, body.Connections)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, wf)
}

// @Summary      删除工作流
// @Description  根据ID删除工作流编排配置
// @Tags         工作流编排
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Workflow ID"
// @Success      200  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /orchestration/workflows/{id} [delete]
func deleteWorkflow(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if err := DeleteWorkflow(id); err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]string{"status": "deleted"})
}

// @Summary      获取工作流执行记录列表
// @Description  根据工作流ID获取所有执行记录
// @Tags         工作流编排
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Workflow ID"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /orchestration/workflows/{id}/executions [get]
func listExecutionsHandler(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	execs, err := ListExecutions(id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	for i := range execs {
		execs[i] = sanitizeExecutionForDisplay(execs[i])
	}
	jsonOK(w, execs)
}

// sanitizeExecutionForDisplay 把执行记录里可能回显出来的绑定密码明文打码。
// 只作用于返回给页面的副本，resume_data / 内存中的节点输出保持原样，
// 避免破坏后续节点对密码值的引用。
func sanitizeExecutionForDisplay(exec Execution) Execution {
	exec.NodeLogs = handlers.RedactPasswordPlaintexts(exec.NodeLogs)
	exec.NodeBranches = handlers.RedactPasswordPlaintexts(exec.NodeBranches)
	exec.NodeSnapshots = handlers.RedactPasswordPlaintexts(exec.NodeSnapshots)
	return exec
}

// @Summary      获取执行记录详情
// @Description  根据执行ID获取单条工作流执行记录
// @Tags         工作流编排
// @Accept       json
// @Produce      json
// @Param        execId  path      string  true  "Execution ID"
// @Success      200     {object}  map[string]any
// @Failure      404     {object}  map[string]string
// @Router       /orchestration/executions/{execId} [get]
func getExecutionHandler(w http.ResponseWriter, r *http.Request) {
	execId := mux.Vars(r)["execId"]
	exec, err := GetExecution(execId)
	if err != nil {
		jsonError(w, "not found", 404)
		return
	}
	jsonResult(w, sanitizeExecutionForDisplay(*exec))
}

// @Summary      取消执行
// @Description  取消运行中的工作流执行
// @Tags         工作流编排
// @Accept       json
// @Produce      json
// @Param        execId  path      string  true  "Execution ID"
// @Success      200     {object}  map[string]string
// @Failure      400     {object}  map[string]string
// @Failure      404     {object}  map[string]string
// @Failure      500     {object}  map[string]string
// @Router       /orchestration/executions/{execId}/cancel [post]
func cancelExecutionHandler(w http.ResponseWriter, r *http.Request) {
	execId := mux.Vars(r)["execId"]
	exec, err := GetExecution(execId)
	if err != nil {
		jsonError(w, "not found", 404)
		return
	}
	if exec.Status != "running" {
		jsonError(w, "execution is not running", 400)
		return
	}
	cancelled := cancelExecution(execId)
	if !cancelled {
		// No cancel function registered (timer already finished or just starting)
		// Still mark as cancelled in DB
	}
	if err := UpdateExecutionStatus(execId, "cancelled", exec.NodeStates, exec.NodeLogs, exec.NodeBranches, exec.NodeSnapshots); err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]string{"status": "cancelled"})
}

// @Summary      执行工作流
// @Description  触发指定工作流立即执行
// @Tags         工作流编排
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Workflow ID"
// @Param        body  body      object  true  "输入参数"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /orchestration/workflows/{id}/executions [post]
func executeWorkflow(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	wf, err := GetWorkflow(id)
	if err != nil {
		jsonError(w, "workflow not found", 404)
		return
	}

	var nodes []map[string]interface{}
	var connections []map[string]interface{}
	if err := json.Unmarshal([]byte(wf.Nodes), &nodes); err != nil {
		jsonError(w, "invalid nodes data", 500)
		return
	}
	if err := json.Unmarshal([]byte(wf.Connections), &connections); err != nil {
		jsonError(w, "invalid connections data", 500)
		return
	}

	// Read input parameters from request body
	var inputParams map[string]interface{}
	if r.Body != nil {
		body, _ := io.ReadAll(r.Body)
		if len(body) > 0 {
			json.Unmarshal(body, &inputParams)
		}
	}

	nodeStates := map[string]string{}
	nodeLogs := map[string]string{}
	nodeBranches := map[string]string{}
	nodeSnapshots := map[string]map[string]string{}
	for _, n := range nodes {
		nid, _ := n["id"].(string)
		nodeStates[nid] = "pending"
		nodeLogs[nid] = ""
		data, _ := n["data"].(map[string]interface{})
		label, _ := data["label"].(string)
		ntype, _ := n["type"].(string)
		nodeSnapshots[nid] = map[string]string{"label": label, "type": ntype}
	}

	// Build adjacency: find start node, then traverse
	var startNode map[string]interface{}
	for _, n := range nodes {
		t, _ := n["type"].(string)
		if t == "start" {
			startNode = n
			break
		}
	}
	if startNode == nil {
		jsonError(w, "no start node found", 400)
		return
	}

	statesJSON, _ := json.Marshal(nodeStates)
	logsJSON, _ := json.Marshal(nodeLogs)
	branchesJSON, _ := json.Marshal(nodeBranches)
	snapshotsJSON, _ := json.Marshal(nodeSnapshots)

	exec, err := CreateExecution(id, "running", string(statesJSON), string(logsJSON), string(branchesJSON), string(snapshotsJSON))
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// Execute nodes sequentially in topological order
	// 入口 ctx 只承载「用户取消」，不挂超时：编排里的定时器节点可以要求等到明天，
	// 把流程级超时绑在这里会在等待期间就把协程掐掉（等待被误判成执行超时）。
	// 流程级超时（EXEC_TIMEOUT.workflow_sec）改为按执行段计算，见 runBFS。
	ctx, cancel := context.WithCancel(context.Background())
	registerCancel(exec.ID, cancel)
	safeGo("workflow-run", func() {
		runWorkflow(ctx, wf.ID, exec.ID, nodes, connections, nodeStates, nodeLogs, nodeBranches, string(snapshotsJSON), inputParams)
	})

	jsonResult(w, exec)
}

var varRe = regexp.MustCompile(`\{\{([^}]+)\}\}`)

func resolveVars(template string, nodeOutputs map[string]string) string {
	return varRe.ReplaceAllStringFunc(template, func(match string) string {
		path := strings.TrimSpace(match[2 : len(match)-2])
		parts := strings.SplitN(path, ".", 2)
		nodeID := parts[0]
		val, ok := nodeOutputs[nodeID]
		if !ok {
			return match
		}
		if len(parts) == 1 {
			return val
		}
		// Try to extract nested field from JSON output
		var data map[string]interface{}
		if json.Unmarshal([]byte(val), &data) == nil {
			if v, found := data[parts[1]]; found {
				if s, ok := v.(string); ok {
					return s
				}
				b, _ := json.Marshal(v)
				return string(b)
			}
		}
		return val
	})
}

func resolveNodeEnv(nd map[string]interface{}, nodeOutputs map[string]string) map[string]string {
	data, _ := nd["data"].(map[string]interface{})
	envMap, _ := data["env"].(map[string]interface{})
	nid, _ := nd["id"].(string)
	env := map[string]string{}
	for k, v := range envMap {
		vs, _ := v.(string)
		resolved := resolveVars(vs, nodeOutputs)
		if resolved == "" {
			prefixed := nid + "__" + k
			if inputVal, ok := nodeOutputs[prefixed]; ok {
				resolved = inputVal
			} else if inputVal, ok := nodeOutputs[k]; ok {
				resolved = inputVal
			}
		}
		env[k] = resolved
	}
	return env
}

func runWorkflow(ctx context.Context, wfID, execID string, nodes []map[string]interface{}, connections []map[string]interface{}, nodeStates map[string]string, nodeLogs map[string]string, nodeBranches map[string]string, nodeSnapshots string, inputParams map[string]interface{}) {
	nodeMap := map[string]map[string]interface{}{}
	for _, n := range nodes {
		nid, _ := n["id"].(string)
		nodeMap[nid] = n
	}

	// Parse node snapshots for label resolution
	snapshotMap := map[string]map[string]string{}
	if nodeSnapshots != "" {
		json.Unmarshal([]byte(nodeSnapshots), &snapshotMap)
	}

	// Build adjacency list
	children := map[string][]string{}
	for _, conn := range connections {
		src, _ := conn["from"].(string)
		dst, _ := conn["to"].(string)
		children[src] = append(children[src], dst)
	}

	// Find start node
	var startID string
	for _, n := range nodes {
		t, _ := n["type"].(string)
		if t == "start" {
			startID, _ = n["id"].(string)
			break
		}
	}

	// nodeOutputs stores each node's output keyed by node ID for data passing
	nodeOutputs := map[string]string{}

	// Merge input parameters into nodeOutputs so they are available as {{variable}} references
	for k, v := range inputParams {
		var valStr string
		switch val := v.(type) {
		case string:
			valStr = val
		case float64:
			valStr = fmt.Sprintf("%g", val)
		case bool:
			if val {
				valStr = "true"
			} else {
				valStr = "false"
			}
		default:
			b, _ := json.Marshal(val)
			valStr = string(b)
		}
		nodeOutputs[k] = valStr
		if idx := strings.Index(k, "__"); idx > 0 {
			nodeOutputs[k[idx+2:]] = valStr
		}
	}

	// BFS topological traversal
	queue := []string{startID}
	visited := map[string]bool{}

	runBFS(ctx, execID, nodeMap, children, snapshotMap, queue, visited, nodeStates, nodeLogs, nodeBranches, nodeOutputs, nodeSnapshots, nodes)
}

type bfsState struct {
	Queue        []string          `json:"queue"`
	Visited      map[string]bool   `json:"visited"`
	NodeOutputs  map[string]string `json:"nodeOutputs"`
	NodeStates   map[string]string `json:"nodeStates"`
	NodeLogs     map[string]string `json:"nodeLogs"`
	NodeBranches map[string]string `json:"nodeBranches"`
}

func saveBFSState(execID string, queue []string, visited map[string]bool, nodeOutputs map[string]string, nodeStates map[string]string, nodeLogs map[string]string, nodeBranches map[string]string) {
	state := bfsState{
		Queue:        queue,
		Visited:      visited,
		NodeOutputs:  nodeOutputs,
		NodeStates:   nodeStates,
		NodeLogs:     nodeLogs,
		NodeBranches: nodeBranches,
	}
	b, _ := json.Marshal(state)
	if err := UpdateExecutionResumeData(execID, string(b)); err != nil {
		log.Printf("[orchestration] saveBFSState error: %v", err)
	}
}

func resumeBFS(ctx context.Context, execID string, nodeMap map[string]map[string]interface{}, children map[string][]string, snapshotMap map[string]map[string]string, timerID string, nodeSnapshots string, nodes []map[string]interface{}) {
	exec, err := GetExecution(execID)
	if err != nil {
		log.Printf("[orchestration] resumeBFS: cannot get execution %s: %v", execID, err)
		return
	}
	if exec.Status == "cancelled" || exec.Status == "failed" {
		log.Printf("[orchestration] resumeBFS: execution %s has status %s, aborting", execID, exec.Status)
		unregisterCancel(execID)
		return
	}

	var state bfsState
	if err := json.Unmarshal([]byte(exec.ResumeData), &state); err != nil {
		log.Printf("[orchestration] resumeBFS: cannot unmarshal resume data: %v", err)
		return
	}

	// Mark timer node as success
	state.NodeStates[timerID] = "success"
	state.NodeLogs[timerID] = "等待完成，继续执行"

	// Enqueue timer's children
	for _, child := range children[timerID] {
		if !state.Visited[child] {
			state.Queue = append(state.Queue, child)
		}
	}

	// Persist the updated state so frontend sees timer success
	statesJSON, _ := json.Marshal(state.NodeStates)
	logsJSON, _ := json.Marshal(state.NodeLogs)
	branchesJSON, _ := json.Marshal(state.NodeBranches)
	UpdateExecutionStatus(execID, "running", string(statesJSON), string(logsJSON), string(branchesJSON), nodeSnapshots)

	runBFS(ctx, execID, nodeMap, children, snapshotMap, state.Queue, state.Visited, state.NodeStates, state.NodeLogs, state.NodeBranches, state.NodeOutputs, nodeSnapshots, nodes)
}

// stopExecution 在 BFS 中途收尾并把最终状态落库：
// timedOut=false 记为「cancelled」（用户取消），true 记为「failed」并写明流程执行超时秒数
// （EXEC_TIMEOUT.workflow_sec），避免执行历史里把超时误显示成人为取消。
func stopExecution(execID string, nodeStates map[string]string, nodeLogs map[string]string, nodeBranches map[string]string, nodeOutputs map[string]string, nodeSnapshots string, timedOut bool) {
	stopReason := "已取消"
	if timedOut {
		stopReason = fmt.Sprintf("流程执行超时（%ds），已终止", int(execfg.Workflow().Seconds()))
	}
	// Mark all running nodes as cancelled
	for id, st := range nodeStates {
		if st == "running" {
			nodeStates[id] = "cancelled"
			nodeLogs[id] = stopReason
		}
	}
	statesJSON, _ := json.Marshal(nodeStates)
	logsJSON, _ := json.Marshal(nodeLogs)
	branchesJSON, _ := json.Marshal(nodeBranches)
	outputsJSON, _ := json.Marshal(nodeOutputs)
	combinedLogs := map[string]string{}
	json.Unmarshal([]byte(logsJSON), &combinedLogs)
	combinedLogs["__outputs__"] = string(outputsJSON)
	finalStatus := "cancelled"
	if timedOut {
		finalStatus = "failed"
		combinedLogs["__error__"] = stopReason
	}
	finalLogs, _ := json.Marshal(combinedLogs)
	UpdateExecutionStatus(execID, finalStatus, string(statesJSON), string(finalLogs), string(branchesJSON), nodeSnapshots)
}

func runBFS(ctx context.Context, execID string, nodeMap map[string]map[string]interface{}, children map[string][]string, snapshotMap map[string]map[string]string, queue []string, visited map[string]bool, nodeStates map[string]string, nodeLogs map[string]string, nodeBranches map[string]string, nodeOutputs map[string]string, nodeSnapshots string, nodes []map[string]interface{}) {
	defer unregisterCancel(execID)

	// 执行段超时：一次 runBFS 调用就是一个「执行段」（遇到定时器就结束，
	// 定时器唤醒后由 resumeBFS 重新取一份预算）。ctx 只代表取消，
	// 「跑太久」由 segCtx 判定，等待时间不计入流程执行超时。
	segCtx, segCancel := context.WithTimeout(ctx, execfg.Workflow())
	defer segCancel()

	for len(queue) > 0 {
		select {
		case <-ctx.Done():
			// 用户主动取消（上层 ctx 到期时按超时记录，见 stopExecution）
			stopExecution(execID, nodeStates, nodeLogs, nodeBranches, nodeOutputs, nodeSnapshots,
				errors.Is(ctx.Err(), context.DeadlineExceeded))
			return
		case <-segCtx.Done():
			// segCtx 由 ctx 派生，取消与超时可能同时到达：此时按「取消」记，
			// 别把人为取消写成流程超时失败。
			stopExecution(execID, nodeStates, nodeLogs, nodeBranches, nodeOutputs, nodeSnapshots,
				ctx.Err() == nil)
			return
		default:
		}

		currentID := queue[0]
		queue = queue[1:]

		if visited[currentID] {
			continue
		}
		visited[currentID] = true

		nd := nodeMap[currentID]
		if nd == nil {
			continue
		}
		nt, _ := nd["type"].(string)

		if nt == "start" || nt == "end" {
			nodeStates[currentID] = "success"
			if nt == "end" {
				var allOutputs []string
				for _, n := range nodes {
					nid, _ := n["id"].(string)
					if nid != "start" && nid != "end" {
						if out, ok := nodeOutputs[nid]; ok {
							allOutputs = append(allOutputs, fmt.Sprintf("%s: %s", nid, out))
						}
					}
				}
				nodeLogs[currentID] = strings.Join(allOutputs, "\n")
			}
			updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
			for _, child := range children[currentID] {
				if !visited[child] {
					queue = append(queue, child)
				}
			}
			continue
		}

		if nt == "condition" {
			nodeStates[currentID] = "running"
			updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

			nextID, err := evaluateCondition(segCtx, nd, nodeOutputs)
			if err != nil {
				nodeStates[currentID] = "error"
				nodeLogs[currentID] = "condition error: " + err.Error()
				updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
				break
			}

			nodeBranches[currentID] = nextID
			nodeStates[currentID] = "success"
			targetLabel := nextID
			if snap, ok := snapshotMap[nextID]; ok && snap["label"] != "" {
				targetLabel = snap["label"]
			}
			nodeLogs[currentID] = fmt.Sprintf("→ %s", targetLabel)
			nodeOutputs[currentID] = nextID
			updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

			if !visited[nextID] {
				queue = append(queue, nextID)
			}
			continue
		}

		if nt == "timer" {
			nodeStates[currentID] = "running"
			updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

			data, _ := nd["data"].(map[string]interface{})
			mode, _ := data["timerMode"].(string)

			var waitDuration time.Duration

			if mode == "interval" {
				duration := 5
				if d, ok := data["duration"].(float64); ok {
					duration = int(d)
				}
				waitDuration = time.Duration(duration) * time.Second
				nodeLogs[currentID] = fmt.Sprintf("等待 %d 秒…", duration)
			} else {
				targetStr, _ := data["targetTime"].(string)
				if targetStr == "" {
					nodeStates[currentID] = "error"
					nodeLogs[currentID] = "timer error: 未设置执行时间"
					updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
					break
				}

				target, err := time.ParseInLocation("2006-01-02T15:04", targetStr, time.Local)
				if err != nil {
					nodeStates[currentID] = "error"
					nodeLogs[currentID] = fmt.Sprintf("timer error: 时间格式无效: %s", targetStr)
					updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
					break
				}

				waitDuration = time.Until(target)
				if waitDuration < 0 {
					waitDuration = 0
				}

				nodeLogs[currentID] = fmt.Sprintf("等待到 %s（还需 %s）…", target.Format("2006-01-02 15:04:05"), waitDuration.Round(time.Second))
			}

			updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

			// Save current BFS state and spawn timer goroutine
			saveBFSState(execID, queue, visited, nodeOutputs, nodeStates, nodeLogs, nodeBranches)
			timerID := currentID
			log.Printf("[orchestration] timer %s: waiting %s before resuming execution %s", timerID, waitDuration, execID)
			safeGo("workflow-timer", func() {
				select {
				case <-ctx.Done():
					log.Printf("[orchestration] timer %s: context cancelled for execution %s", timerID, execID)
					return
				case <-time.After(waitDuration):
					log.Printf("[orchestration] timer %s: wait complete, resuming execution %s", timerID, execID)
					resumeBFS(ctx, execID, nodeMap, children, snapshotMap, timerID, nodeSnapshots, nodes)
				}
			})
			return // Return immediately, BFS continues in the goroutine
		}

		if nt == "loop" {
			nodeStates[currentID] = "running"
			updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

			data, _ := nd["data"].(map[string]interface{})
			loopCount := 3
			if lc, ok := data["loopCount"].(float64); ok {
				loopCount = int(lc)
			}
			loopTarget, _ := data["loopTarget"].(string)
			loopBackTo, _ := data["loopBackTo"].(string)

			if loopTarget == "" {
				nodeStates[currentID] = "error"
				nodeLogs[currentID] = "loop error: 未设置循环体节点"
				updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
				break
			}

			var logs []string
			for i := 0; i < loopCount; i++ {
				tn := nodeMap[loopTarget]
				if tn == nil {
					logs = append(logs, fmt.Sprintf("第 %d 次: 循环体节点 %s 不存在", i+1, loopTarget))
					continue
				}
				env := resolveNodeEnv(tn, nodeOutputs)
				result, err := executeScriptNode(segCtx, tn, env)
				if err != nil {
					logs = append(logs, fmt.Sprintf("第 %d 次: %s", i+1, err.Error()))
					if result != "" {
						logs = append(logs, result)
					}
				} else {
					logs = append(logs, fmt.Sprintf("第 %d 次: %s", i+1, result))
					nodeOutputs[loopTarget] = result
				}
			}

			nodeStates[currentID] = "success"
			nodeLogs[currentID] = strings.Join(logs, "\n")
			nodeOutputs[currentID] = strings.Join(logs, "\n")
			updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

			// If loopBackTo is set, route back to that node instead of normal children
			if loopBackTo != "" && !visited[loopBackTo] {
				queue = append(queue, loopBackTo)
			} else {
				for _, child := range children[currentID] {
					if !visited[child] {
						queue = append(queue, child)
					}
				}
			}
			continue
		}

		if nt == "parallel" {
			nodeStates[currentID] = "running"
			updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

			// Separate task children (execute in parallel) from non-task children (enqueue for BFS)
			var taskChildren []string
			var nonTaskChildren []string
			for _, childID := range children[currentID] {
				cn := nodeMap[childID]
				if cn == nil {
					continue
				}
				ct, _ := cn["type"].(string)
				if ct == "task" {
					taskChildren = append(taskChildren, childID)
				} else {
					nonTaskChildren = append(nonTaskChildren, childID)
				}
			}

			// Execute task children concurrently
			type childResult struct {
				id     string
				output string
				err    error
			}
			var wg sync.WaitGroup
			results := make(chan childResult, len(taskChildren))
			for _, childID := range taskChildren {
				wg.Add(1)
				safeGo("workflow-task-child", func() {
					defer wg.Done()
					cid := childID
					cn := nodeMap[cid]
					env := resolveNodeEnv(cn, nodeOutputs)
					result, err := executeScriptNode(segCtx, cn, env)
					results <- childResult{id: cid, output: result, err: err}
				})
			}
			safeGo("workflow-task-wait", func() {
				wg.Wait()
				close(results)
			})

			var parallelLogs []string
			allOK := true
			for r := range results {
				if r.err != nil {
					parallelLogs = append(parallelLogs, fmt.Sprintf("[%s] error: %s", r.id, r.err.Error()))
					nodeStates[r.id] = "error"
					nodeLogs[r.id] = r.err.Error()
					allOK = false
				} else {
					parallelLogs = append(parallelLogs, fmt.Sprintf("[%s] %s", r.id, r.output))
					nodeOutputs[r.id] = r.output
					nodeStates[r.id] = "success"
					nodeLogs[r.id] = r.output
				}
			}

			if allOK {
				nodeStates[currentID] = "success"
			} else {
				nodeStates[currentID] = "error"
			}
			nodeLogs[currentID] = strings.Join(parallelLogs, "\n")
			updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

			// Mark task children as visited
			for _, childID := range taskChildren {
				if !visited[childID] {
					visited[childID] = true
				}
				// Enqueue grandchildren of each task child
				for _, grandchild := range children[childID] {
					if !visited[grandchild] {
						queue = append(queue, grandchild)
					}
				}
			}

			// Non-task children: handle independently so they don't block each other
			for _, childID := range nonTaskChildren {
				if visited[childID] {
					continue
				}
				visited[childID] = true
				cn := nodeMap[childID]
				if cn == nil {
					continue
				}
				cnType, _ := cn["type"].(string)

				if cnType == "timer" {
					// Spawn timer independently - don't block BFS
					nodeStates[childID] = "running"
					updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

					cnData, _ := cn["data"].(map[string]interface{})
					mode, _ := cnData["timerMode"].(string)
					var waitDuration time.Duration
					if mode == "interval" {
						duration := 5
						if d, ok := cnData["duration"].(float64); ok {
							duration = int(d)
						}
						waitDuration = time.Duration(duration) * time.Second
						nodeLogs[childID] = fmt.Sprintf("等待 %d 秒…", duration)
					} else {
						targetStr, _ := cnData["targetTime"].(string)
						target, err := time.ParseInLocation("2006-01-02T15:04", targetStr, time.Local)
						if err != nil || targetStr == "" {
							nodeStates[childID] = "error"
							nodeLogs[childID] = "timer error: 未设置执行时间"
							updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
							continue
						}
						waitDuration = time.Until(target)
						if waitDuration < 0 {
							waitDuration = 0
						}
						nodeLogs[childID] = fmt.Sprintf("等待到 %s…", target.Format("2006-01-02 15:04:05"))
					}
					updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

					timerID := childID
					safeGo("workflow-parallel-timer", func() {
						select {
						case <-ctx.Done():
							return
						case <-time.After(waitDuration):
							// 等待本身不计入流程超时（定时器可能要求等到明天）；
							// 等待结束后这一段执行自取一份 EXEC_TIMEOUT.workflow_sec 预算。
							segCtx, segCancel := context.WithTimeout(ctx, execfg.Workflow())
							defer segCancel()
							// Read LATEST execution state from DB instead of using stale saved state
							exec, err := GetExecution(execID)
							if err != nil {
								log.Printf("[orchestration] parallel timer: cannot get execution %s: %v", execID, err)
								return
							}
							if exec.Status == "cancelled" {
								log.Printf("[orchestration] parallel timer: execution %s was cancelled", execID)
								return
							}
							// Parse the LATEST state from DB
							var latestNodeStates map[string]string
							var latestNodeLogs map[string]string
							var latestNodeBranches map[string]string
							json.Unmarshal([]byte(exec.NodeStates), &latestNodeStates)
							json.Unmarshal([]byte(exec.NodeLogs), &latestNodeLogs)
							json.Unmarshal([]byte(exec.NodeBranches), &latestNodeBranches)
							if latestNodeStates == nil {
								latestNodeStates = map[string]string{}
							}
							if latestNodeLogs == nil {
								latestNodeLogs = map[string]string{}
							}
							if latestNodeBranches == nil {
								latestNodeBranches = map[string]string{}
							}
							// Mark timer as success
							latestNodeStates[timerID] = "success"
							latestNodeLogs[timerID] = "等待完成，继续执行"
							// Execute timer's children directly (they are task nodes)
							for _, child := range children[timerID] {
								if latestNodeStates[child] == "success" || latestNodeStates[child] == "error" {
									continue
								}
								latestNodeStates[child] = "running"
								cn := nodeMap[child]
								if cn == nil {
									latestNodeStates[child] = "error"
									latestNodeLogs[child] = "node not found"
									continue
								}
								// Rebuild nodeOutputs from latest logs
								nodeOutputsResume := map[string]string{}
								outputsRaw := latestNodeLogs["__outputs__"]
								if outputsRaw != "" {
									json.Unmarshal([]byte(outputsRaw), &nodeOutputsResume)
								}
								env := resolveNodeEnv(cn, nodeOutputsResume)
								result, execErr := executeScriptNode(segCtx, cn, env)
								if execErr != nil {
									latestNodeStates[child] = "error"
									latestNodeLogs[child] = execErr.Error()
									if result != "" {
										latestNodeLogs[child] = result + "\n" + execErr.Error()
									}
								} else {
									latestNodeStates[child] = "success"
									latestNodeLogs[child] = result
									nodeOutputsResume[child] = result
									// Update __outputs__ in logs
									outputsJSON, _ := json.Marshal(nodeOutputsResume)
									latestNodeLogs["__outputs__"] = string(outputsJSON)
								}
								// Update DB after each child
								statesJSON, _ := json.Marshal(latestNodeStates)
								logsJSON, _ := json.Marshal(latestNodeLogs)
								branchesJSON, _ := json.Marshal(latestNodeBranches)
								UpdateExecutionStatus(execID, "running", string(statesJSON), string(logsJSON), string(branchesJSON), nodeSnapshots)
							}
							// Final status
							finalStatus := "success"
							for _, st := range latestNodeStates {
								if st == "error" {
									finalStatus = "failed"
									break
								}
							}
							statesJSON, _ := json.Marshal(latestNodeStates)
							logsJSON, _ := json.Marshal(latestNodeLogs)
							branchesJSON, _ := json.Marshal(latestNodeBranches)
							outputsRaw2 := latestNodeLogs["__outputs__"]
							nodeOutputsFinal := map[string]string{}
							if outputsRaw2 != "" {
								json.Unmarshal([]byte(outputsRaw2), &nodeOutputsFinal)
							}
							outputsJSON, _ := json.Marshal(nodeOutputsFinal)
							combinedLogs := map[string]string{}
							json.Unmarshal(logsJSON, &combinedLogs)
							combinedLogs["__outputs__"] = string(outputsJSON)
							finalLogs, _ := json.Marshal(combinedLogs)
							UpdateExecutionStatus(execID, finalStatus, string(statesJSON), string(finalLogs), string(branchesJSON), nodeSnapshots)
							log.Printf("[orchestration] parallel timer %s finished, execution %s set to %s", timerID, execID, finalStatus)
						}
					})
				} else if cnType == "loop" {
					// Run loop inline
					nodeStates[childID] = "running"
					updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
					cnData, _ := cn["data"].(map[string]interface{})
					loopCount := 3
					if lc, ok := cnData["loopCount"].(float64); ok {
						loopCount = int(lc)
					}
					loopTargetID, _ := cnData["loopTarget"].(string)
					loopBackToID, _ := cnData["loopBackTo"].(string)
					var logs []string
					if loopTargetID != "" {
						tn := nodeMap[loopTargetID]
						if tn != nil {
							for i := 0; i < loopCount; i++ {
								env := resolveNodeEnv(tn, nodeOutputs)
								result, err := executeScriptNode(segCtx, tn, env)
								if err != nil {
									logs = append(logs, fmt.Sprintf("第 %d 次: %s", i+1, err.Error()))
								} else {
									logs = append(logs, fmt.Sprintf("第 %d 次: %s", i+1, result))
									nodeOutputs[loopTargetID] = result
								}
							}
						}
					}
					nodeStates[childID] = "success"
					nodeLogs[childID] = strings.Join(logs, "\n")
					nodeOutputs[childID] = strings.Join(logs, "\n")
					updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
					// Enqueue loop back-to or children
					if loopBackToID != "" && !visited[loopBackToID] {
						queue = append(queue, loopBackToID)
					} else {
						for _, gc := range children[childID] {
							if !visited[gc] {
								queue = append(queue, gc)
							}
						}
					}
				} else if cnType == "condition" {
					// Evaluate condition inline
					nodeStates[childID] = "running"
					updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
					nextID, err := evaluateCondition(segCtx, cn, nodeOutputs)
					if err != nil {
						nodeStates[childID] = "error"
						nodeLogs[childID] = "condition error: " + err.Error()
					} else {
						nodeBranches[childID] = nextID
						nodeStates[childID] = "success"
						nodeLogs[childID] = fmt.Sprintf("→ %s", nextID)
						nodeOutputs[childID] = nextID
						if !visited[nextID] {
							queue = append(queue, nextID)
						}
					}
					updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
				} else {
					// start/end - just mark success and enqueue children
					nodeStates[childID] = "success"
					updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
					for _, gc := range children[childID] {
						if !visited[gc] {
							queue = append(queue, gc)
						}
					}
				}
			}
			continue
		}

		// Task node - execute script
		nodeStates[currentID] = "running"
		updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

		env := resolveNodeEnv(nd, nodeOutputs)
		result, err := executeScriptNode(segCtx, nd, env)

		if err != nil {
			nodeStates[currentID] = "error"
			logMsg := err.Error()
			if result != "" {
				logMsg = result + "\n" + logMsg
			}
			nodeLogs[currentID] = logMsg
			updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
			break
		}

		nodeStates[currentID] = "success"
		nodeLogs[currentID] = result
		nodeOutputs[currentID] = result
		updateNodeStates(execID, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)

		for _, child := range children[currentID] {
			if !visited[child] {
				queue = append(queue, child)
			}
		}
	}

	// Finished BFS - check final status and save
	status := "success"
	for _, s := range nodeStates {
		if s == "error" {
			status = "failed"
			break
		}
		if s == "running" {
			// A timer goroutine is still pending — keep execution "running"
			status = "running"
		}
	}

	statesJSON, _ := json.Marshal(nodeStates)
	logsJSON, _ := json.Marshal(nodeLogs)
	branchesJSON, _ := json.Marshal(nodeBranches)
	outputsJSON, _ := json.Marshal(nodeOutputs)
	combinedLogs := map[string]string{}
	json.Unmarshal([]byte(logsJSON), &combinedLogs)
	combinedLogs["__outputs__"] = string(outputsJSON)
	finalLogs, _ := json.Marshal(combinedLogs)
	if err := UpdateExecutionStatus(execID, status, string(statesJSON), string(finalLogs), string(branchesJSON), nodeSnapshots); err != nil {
		log.Printf("[orchestration] final update error: %v", err)
	}
}

func executeScriptNode(ctx context.Context, nd map[string]interface{}, env map[string]string) (string, error) {
	data, _ := nd["data"].(map[string]interface{})
	scriptID, _ := data["scriptId"].(string)

	if scriptID == "" {
		return "", fmt.Errorf("no script bound")
	}

	// Get script content and type from database
	var scriptType, content string
	err := DB.QueryRow(`SELECT type, content FROM scripts WHERE id=$1`, scriptID).Scan(&scriptType, &content)
	if err != nil {
		return "", fmt.Errorf("script %s not found: %w", scriptID, err)
	}

	if content == "" {
		return "", fmt.Errorf("script %s has no content", scriptID)
	}

	// 绑定了密码管理记录的入参在执行前解密注入，覆盖流程中填写的值。
	// 不能以 len(env)>0 为前提：节点没配任何入参时 env 为空，
	// 仍需要把绑定的密码注入成环境变量，否则脚本取到的是空值。
	if env == nil {
		env = map[string]string{}
	}
	envAny := make(map[string]any, len(env))
	for k, v := range env {
		envAny[k] = v
	}
	envAny = handlers.ApplyPasswordBindings(ctx, scriptID, envAny)
	for k, v := range envAny {
		env[k] = fmt.Sprintf("%v", v)
	}

	// 三方依赖：将「脚本+依赖」写入同一目录执行
	var depsRaw string
	DB.QueryRow(`SELECT COALESCE(deps,'[]') FROM scripts WHERE id=$1`, scriptID).Scan(&depsRaw)
	depFiles, _ := scriptdeps.LoadDepFiles(scriptdeps.ParseDepsJSON(depsRaw))

	var tmpPath string
	if len(depFiles) > 0 {
		dir, derr := os.MkdirTemp("", "orch_script_deps_*")
		if derr != nil {
			return "", fmt.Errorf("create bundle dir: %w", derr)
		}
		defer os.RemoveAll(dir)
		mainName := scriptdeps.MainScriptNameFor(scriptType)
		p, werr := scriptdeps.WriteBundleToDir(dir, mainName, content, depFiles)
		if werr != nil {
			return "", fmt.Errorf("write bundle: %w", werr)
		}
		tmpPath = p
	} else {
		// Write to temp file
		tmpFile, err := os.CreateTemp("", "orch_script_*")
		if err != nil {
			return "", fmt.Errorf("create temp file: %w", err)
		}
		tmpPath = tmpFile.Name()
		defer os.Remove(tmpPath)

		if _, err := tmpFile.Write([]byte(content)); err != nil {
			tmpFile.Close()
			return "", fmt.Errorf("write temp file: %w", err)
		}
		tmpFile.Close()
	}

	// 单节点执行超时：EXEC_TIMEOUT.workflow_node_sec，并受流程总超时约束。
	// 超时后 execproc 会终止整棵进程树，不会留下挂死的脚本进程。
	nodeCtx, nodeCancel := context.WithTimeout(ctx, execfg.WorkflowNode())
	defer nodeCancel()

	var cmd *exec.Cmd
	switch scriptType {
	case "shell", "sh", "bash":
		os.Chmod(tmpPath, 0755)
		cmd = exec.CommandContext(nodeCtx, "/bin/bash", tmpPath)
	case "powershell", "ps1":
		cmd = exec.CommandContext(nodeCtx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", tmpPath)
	case "bat", "cmd":
		cmd = exec.CommandContext(nodeCtx, "cmd", "/c", tmpPath)
	default:
		// python 解释器与工具正式执行同一来源：配置文件 PYTHON_PATH
		cmd = exec.CommandContext(nodeCtx, handlers.ConfiguredPythonPath(), tmpPath)
	}
	execproc.Setup(cmd, 5*time.Second)

	// Set env vars - pass resolved upstream outputs as environment variables
	cmd.Env = os.Environ()
	if len(depFiles) > 0 {
		cmd.Dir = filepath.Dir(tmpPath)
		cmd.Env = scriptdeps.WithPythonPath(cmd.Env, cmd.Dir)
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
		cmd.Env = append(cmd.Env, fmt.Sprintf("INPUT_%s=%s", k, v))
	}

	output, err := cmd.CombinedOutput()
	outStr := strings.TrimSpace(string(output))
	if errors.Is(nodeCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		return outStr, fmt.Errorf("节点执行超时（%ds）", int(execfg.WorkflowNode().Seconds()))
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		// 流程（执行段）总超时 EXEC_TIMEOUT.workflow_sec 到点，节点被一并终止
		return outStr, fmt.Errorf("流程执行超时（%ds），节点被终止", int(execfg.Workflow().Seconds()))
	}
	if err != nil {
		return outStr, fmt.Errorf("execution failed: %w", err)
	}

	log.Printf("[orchestration] script %s executed successfully, output: %s", scriptID, outStr)
	return outStr, nil
}

// resolveConditionExpr resolves {{nodeId}} and {{nodeId.field}} references
// in a JS condition expression with proper JSON quoting for JS syntax.
func resolveConditionExpr(expr string, nodeOutputs map[string]string) string {
	return varRe.ReplaceAllStringFunc(expr, func(match string) string {
		path := strings.TrimSpace(match[2 : len(match)-2])
		parts := strings.SplitN(path, ".", 2)
		nodeID := parts[0]
		val, ok := nodeOutputs[nodeID]
		if !ok {
			return match
		}
		if len(parts) == 1 {
			// Replace the entire {{nodeID}} with a JS-escaped string
			b, _ := json.Marshal(val)
			return string(b)
		}
		// {{nodeID.field}} - try to extract the field from JSON output
		var data map[string]interface{}
		if json.Unmarshal([]byte(val), &data) == nil {
			if v, found := data[parts[1]]; found {
				b, _ := json.Marshal(v)
				return string(b)
			}
		}
		// Fallback: wrap the whole output as a JS string
		b, _ := json.Marshal(val)
		return string(b)
	})
}

// evaluateCondition evaluates the JS condition expression using node and routes
// to the true/false target configured in the node's data.
// 条件判断节点同样受 EXEC_TIMEOUT.workflow_node_sec 约束（node 解释器卡死不会拖垮整条流程）。
func evaluateCondition(ctx context.Context, nd map[string]interface{}, nodeOutputs map[string]string) (string, error) {
	data, _ := nd["data"].(map[string]interface{})
	condition, _ := data["condition"].(string)
	trueTarget, _ := data["trueTarget"].(string)
	falseTarget, _ := data["falseTarget"].(string)

	if condition == "" {
		// No condition means always go to true branch
		if trueTarget != "" {
			return trueTarget, nil
		}
		return "", fmt.Errorf("no condition and no true target configured")
	}

	// Resolve {{...}} references with proper JS quoting
	resolved := resolveConditionExpr(condition, nodeOutputs)

	// Also inject node outputs as JS variables for direct access (nodeId or nodeId.field)
	var varDecls []string
	for k, v := range nodeOutputs {
		var jsVal string
		var d map[string]interface{}
		if json.Unmarshal([]byte(v), &d) == nil {
			b, _ := json.Marshal(d)
			jsVal = string(b)
		} else {
			b, _ := json.Marshal(v)
			jsVal = string(b)
		}
		// Sanitize variable name: replace non-alphanumeric chars with underscore
		safeKey := regexp.MustCompile(`[^a-zA-Z0-9_]`).ReplaceAllString(k, "_")
		varDecls = append(varDecls, fmt.Sprintf("var %s = %s;", safeKey, jsVal))
	}
	jsVars := strings.Join(varDecls, "\n")

	tmpFile := filepath.Join(os.TempDir(), "orch_cond_"+uuid.New().String()+".js")
	script := fmt.Sprintf(`%s
const result = Boolean(%s);
console.log(JSON.stringify({output: result}));`, jsVars, resolved)
	if err := os.WriteFile(tmpFile, []byte(script), 0644); err != nil {
		return "", fmt.Errorf("write temp JS: %w", err)
	}
	defer os.Remove(tmpFile)

	nodeCtx, nodeCancel := context.WithTimeout(ctx, execfg.WorkflowNode())
	defer nodeCancel()

	cmd := exec.CommandContext(nodeCtx, "node", tmpFile)
	execproc.Setup(cmd, 5*time.Second)
	out, err := cmd.Output()
	if errors.Is(nodeCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		return "", fmt.Errorf("条件判断执行超时（%ds）", int(execfg.WorkflowNode().Seconds()))
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		// 流程（执行段）总超时到点，条件判断被一并终止
		return "", fmt.Errorf("流程执行超时（%ds），条件判断被终止", int(execfg.Workflow().Seconds()))
	}
	if err != nil {
		return "", fmt.Errorf("condition eval error: %s | script: %s", err.Error(), script)
	}

	var res map[string]interface{}
	if json.Unmarshal(out, &res) != nil {
		return "", fmt.Errorf("condition parse output failed: %s | output: %s", err.Error(), string(out))
	}

	v, ok := res["output"]
	if !ok {
		return "", fmt.Errorf("condition missing output field: %s", string(out))
	}

	// Explicit bool check
	b, isBool := v.(bool)
	if isBool && b {
		log.Printf("[orchestration] condition TRUE -> %s", trueTarget)
		if trueTarget != "" {
			return trueTarget, nil
		}
		return "", fmt.Errorf("condition true but no true target configured")
	}

	// false or non-bool value → false branch
	log.Printf("[orchestration] condition FALSE -> %s", falseTarget)
	if falseTarget != "" {
		return falseTarget, nil
	}
	// Fallback: even without falseTarget, try trueTarget so execution continues
	if trueTarget != "" {
		log.Printf("[orchestration] no false target, falling back to true target: %s", trueTarget)
		return trueTarget, nil
	}
	return "", fmt.Errorf("condition evaluated to false but no target configured")
}

func updateNodeStates(execID string, states map[string]string, logs map[string]string, branches map[string]string, snapshots string) {
	statesJSON, _ := json.Marshal(states)
	logsJSON, _ := json.Marshal(logs)
	branchesJSON, _ := json.Marshal(branches)
	if err := UpdateExecutionStatus(execID, "running", string(statesJSON), string(logsJSON), string(branchesJSON), snapshots); err != nil {
		log.Printf("[orchestration] updateNodeStates error: %v", err)
	}
}
