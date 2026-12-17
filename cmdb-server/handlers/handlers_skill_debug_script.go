package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"cmdb-server/internal/cmdb"
	"cmdb-server/internal/execfg"
	"cmdb-server/internal/execproc"
	"cmdb-server/internal/scriptdeps"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// debugTimeout 调试执行的统一超时时间。
// 本地执行、远程 SSH 执行、Agent 执行均以此为准，取值来自配置文件
// EXEC_TIMEOUT.script_debug_sec（缺省 300 秒）。
func debugTimeout() time.Duration { return execfg.ScriptDebug() }

// debugTimeoutSec 返回整数秒，用于写入 Agent 请求体和「执行超时（300秒）」这类提示文案。
func debugTimeoutSec() int { return int(debugTimeout().Seconds()) }

// @Summary      调试执行超时
// @Description  返回当前生效的脚本调试执行超时（秒），来自配置文件 EXEC_TIMEOUT.script_debug_sec。
// @Description  前端轮询兜底用它换算等待窗口，避免把超时改大后页面提前提示「任务长时间未响应」。
// @Tags         技能调试
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /debug-timeout [get]
func GetDebugTimeout(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"timeout_sec": debugTimeoutSec(),
	})
}

// @Summary      创建脚本调试任务
// @Description  提交脚本进行异步调试执行，返回任务ID
// @Tags         技能调试
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "调试请求（script_id, script_name, script_type, content, param_values）"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /debug-script [post]
func DebugScript(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ScriptID    string                 `json:"script_id"`
		ScriptName  string                 `json:"script_name"`
		ScriptType  string                 `json:"script_type"`
		Content     string                 `json:"content"`
		ParamValues map[string]interface{} `json:"param_values"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "参数错误"})
		return
	}

	scriptID := strings.TrimSpace(req.ScriptID)
	content := strings.TrimSpace(req.Content)
	scriptName := strings.TrimSpace(req.ScriptName)
	scriptType := req.ScriptType
	if scriptType == "" {
		scriptType = "python"
	}

	if content == "" && scriptID != "" {
		script, err := cmdb.GetScript(scriptID)
		if err != nil {
			var nameID string
			if DB != nil {
				DB.QueryRow(`SELECT id FROM scripts WHERE name=$1`, scriptID).Scan(&nameID)
			}
			if nameID != "" {
				script, err = cmdb.GetScript(nameID)
				if err == nil {
					scriptID = nameID
				}
			}
		}
		if err == nil {
			if c, ok := script["content"].(string); ok && strings.TrimSpace(c) != "" {
				content = c
			}
			if n, ok := script["name"].(string); ok && strings.TrimSpace(n) != "" && scriptName == "" {
				scriptName = n
			}
			if t, ok := script["type"].(string); ok && t != "" {
				scriptType = t
			}
		}
	}
	if content == "" {
		writeJSON(w, 400, map[string]string{"error": "脚本内容为空"})
		return
	}

	inputParams := ""
	if req.ParamValues != nil {
		b, _ := json.Marshal(req.ParamValues)
		inputParams = string(b)
	}

	taskID := uuid.New().String()
	userID := GetUserID(r)
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO debug_tasks (id, user_id, script_id, script_name, script_type, content, input_params, status, started_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,'running',$8)`,
		taskID, userID, scriptID, scriptName, scriptType, content, inputParams, now)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "创建调试任务失败: " + err.Error()})
		return
	}

	writeJSON(w, 200, map[string]string{"task_id": taskID})

	// 注册可取消上下文：DELETE /debug-script/{task_id} 会用它终止真正在跑的进程
	ctx, cancel := context.WithCancel(context.Background())
	DebugTasks.Register(debugKindLocal, taskID, cancel)
	go runDebugTask(ctx, cancel, taskID, scriptType, scriptName, content, req.ParamValues, scriptID)
}

func runDebugTask(ctx context.Context, cancel context.CancelFunc, taskID, scriptType, scriptName, content string, paramValues map[string]interface{}, scriptID string) {
	defer DebugTasks.Unregister(debugKindLocal, taskID)
	defer cancel()

	// 绑定了密码管理记录的入参在执行前解密注入，覆盖用户填写值。
	paramValues = ApplyPasswordBindings(ctx, scriptID, paramValues)

	start := time.Now()

	mainName := scriptdeps.MainScriptNameFor(scriptType)
	var fpath string
	var bundleDir string
	if depFiles := ScriptDepFiles(ctx, scriptID); len(depFiles) > 0 {
		dir, err := os.MkdirTemp("", "tool_debug_deps_")
		if err != nil {
			updateFail(taskID, "创建依赖目录失败: "+err.Error())
			return
		}
		bundleDir = dir
		defer os.RemoveAll(bundleDir)
		p, err := scriptdeps.WriteBundleToDir(dir, mainName, content, depFiles)
		if err != nil {
			updateFail(taskID, "写入依赖包失败: "+err.Error())
			return
		}
		fpath = p
	} else {
		suffix := ".py"
		switch scriptType {
		case "shell", "sh", "bash":
			suffix = ".sh"
		case "powershell", "ps1":
			suffix = ".ps1"
		case "bat", "cmd":
			suffix = ".bat"
		}
		f, err := os.CreateTemp("", "debug-*"+suffix)
		if err != nil {
			updateFail(taskID, "创建临时文件失败: "+err.Error())
			return
		}
		fpath = f.Name()
		defer os.Remove(fpath)
		if _, err := f.WriteString(content); err != nil {
			f.Close()
			updateFail(taskID, "写入脚本文件失败: "+err.Error())
			return
		}
		f.Close()
		if err := os.Chmod(fpath, 0755); err != nil {
			updateFail(taskID, "设置脚本权限失败: "+err.Error())
			return
		}
	}

	env := os.Environ()
	if bundleDir != "" {
		env = scriptdeps.WithPythonPath(env, bundleDir)
	}
	for k, v := range paramValues {
		env = append(env, k+"="+toString(v))
	}

	// 用户取消与执行超时共用一个 deadline 上下文：
	// ctx 被取消 => 用户主动取消；仅 execCtx 到期 => 执行超时。
	execCtx, execCancel := context.WithTimeout(ctx, debugTimeout())
	defer execCancel()

	var cmd *exec.Cmd
	pyEnvInfo := ""
	switch scriptType {
	case "python", "py":
		pythonBin := ConfiguredPythonPath()
		cmd = exec.CommandContext(execCtx, pythonBin, fpath)
		pyEnvInfo = pythonEnvDesc(execCtx, pythonBin)
	case "powershell", "ps1":
		cmd = exec.CommandContext(execCtx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", fpath)
	case "bat", "cmd":
		cmd = exec.CommandContext(execCtx, "cmd", "/c", fpath)
	default:
		cmd = exec.CommandContext(execCtx, "bash", fpath)
	}
	if bundleDir != "" {
		cmd.Dir = bundleDir
	}
	cmd.Env = env

	// 取消/超时时终止整棵进程树（脚本派生的子进程一并结束），
	// 并以 WaitDelay 兜底，避免孙进程持有输出管道导致协程永久阻塞。
	execproc.Setup(cmd, 5*time.Second)

	var stdout, stderr execproc.SyncBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()

	if errors.Is(ctx.Err(), context.Canceled) {
		updateDebugCancelled(taskID, RedactPasswordPlaintexts(stdout.String()))
		return
	}
	if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
		updateFail(taskID, "执行超时（"+strconv.Itoa(debugTimeoutSec())+"秒）")
		return
	}

	status, returnCode := debugExitCode(cmd, runErr)

	updateDebugTaskDB(taskID, status, RedactPasswordPlaintexts(stdout.String()), RedactPasswordPlaintexts(stderr.String()), returnCode)

	if pyEnvInfo != "" {
		log.Printf("调试结束 | 任务ID: %s | 脚本: %s | 状态: %s | 耗时: %v | Python环境: %s",
			taskID, scriptName, status, time.Since(start), pyEnvInfo)
	} else {
		log.Printf("调试结束 | 任务ID: %s | 脚本: %s | 状态: %s | 耗时: %v",
			taskID, scriptName, status, time.Since(start))
	}
}

// pythonEnvDesc 返回本次调试实际使用的 Python 解释器信息（版本 + 可执行文件路径），
// 供「调试结束」日志输出，便于确认调试是否用的配置(PYTHON_PATH)里期望的那个环境。
// 探测在 5 秒内完成；探测失败只返回描述文本，不影响脚本执行主流程。
func pythonEnvDesc(ctx context.Context, pythonBin string) string {
	path, err := exec.LookPath(pythonBin)
	if err != nil {
		return fmt.Sprintf("未找到解释器 %s", pythonBin)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(probeCtx, path, "-V").CombinedOutput()
	if err != nil {
		return fmt.Sprintf("版本获取失败 (%s)", path)
	}
	// 输出形如 "Python 3.14.0"，去掉前缀只保留版本号
	ver := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "Python"))
	if ver == "" {
		ver = "未知"
	}
	return fmt.Sprintf("%s (%s)", ver, path)
}

// debugExitCode 判定调试执行的状态与返回码。
// 优先使用进程自身的退出状态：WaitDelay 兜底触发时 runErr 可能非空但进程已正常退出，
// 此时不应把成功的脚本误判为失败。
func debugExitCode(cmd *exec.Cmd, runErr error) (string, int) {
	if cmd.ProcessState != nil {
		if code := cmd.ProcessState.ExitCode(); code == 0 {
			return "completed", 0
		} else {
			return "failed", code
		}
	}
	if runErr == nil {
		return "completed", 0
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return "failed", exitErr.ExitCode()
	}
	return "failed", -1
}

func updateFail(taskID, errMsg string) {
	updateDebugTaskDB(taskID, "failed", "", errMsg, -1)
	log.Printf("调试失败 | 任务ID: %s | 错误: %s", taskID, errMsg)
}

// updateDebugCancelled 将本地调试任务标记为「已取消」，并保留取消前已产生的输出。
func updateDebugCancelled(taskID, output string) {
	if DB == nil {
		return
	}
	updateDebugTaskDB(taskID, "cancelled", output, debugCancelledMessage, -1)
	log.Printf("调试已取消 | 任务ID: %s", taskID)
}

func updateDebugTaskDB(taskID, status, output, errText string, returnCode int) {
	if DB == nil {
		return
	}
	// 仅更新仍在运行的任务：取消接口可能已先把状态改成 cancelled，
	// 此时不应被执行协程的收尾写入覆盖。
	_, _ = DB.Exec(`UPDATE debug_tasks SET status=$1, output=$2, error=$3, return_code=$4,
		finished_at=CASE WHEN $1 <> 'running' THEN now() ELSE finished_at END WHERE id=$5 AND status='running'`,
		status, output, errText, returnCode, taskID)
}

func toString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// @Summary      获取脚本调试结果
// @Description  根据任务ID获取脚本调试执行结果
// @Tags         技能调试
// @Produce      json
// @Param        task_id  path  string  true  "任务ID"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /debug-script/{task_id} [get]
func GetDebugScriptResult(w http.ResponseWriter, r *http.Request) {
	taskID := mux.Vars(r)["task_id"]
	if taskID == "" {
		taskID = mux.Vars(r)["taskId"]
	}
	if taskID == "" {
		writeJSON(w, 400, map[string]string{"error": "taskId 不能为空"})
		return
	}
	if DB == nil {
		writeJSON(w, 500, map[string]string{"error": "数据库不可用"})
		return
	}
	var id, scriptName, scriptType, status, startedAt, inputParams string
	var output, errText sql.NullString
	var returnCode sql.NullInt64
	var finishedAt sql.NullString
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, script_name, script_type, status, COALESCE(input_params,''), output, error, return_code, started_at, finished_at
		 FROM debug_tasks WHERE id=$1`, taskID).
		Scan(&id, &scriptName, &scriptType, &status, &inputParams, &output, &errText, &returnCode, &startedAt, &finishedAt)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "调试任务不存在"})
		return
	}

	resp := map[string]interface{}{
		"id":           id,
		"script_name":  scriptName,
		"script_type":  scriptType,
		"status":       status,
		"started_at":   startedAt,
		"finished_at":  finishedAt.String,
		"input_params": inputParams,
		"done":         status != "running",
		"output":       RedactPasswordPlaintexts(output.String),
		"error":        RedactPasswordPlaintexts(errText.String),
		"return_code":  returnCode.Int64,
	}
	writeJSON(w, 200, resp)
}

// @Summary      列出运行中的调试任务
// @Description  获取所有正在运行的脚本调试任务列表
// @Tags         技能调试
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /debug-script/running [get]
func ListRunningDebugScripts(w http.ResponseWriter, r *http.Request) {
	if DB == nil {
		writeJSON(w, 500, map[string]string{"error": "数据库不可用"})
		return
	}
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, script_name, script_type, status FROM debug_tasks WHERE status='running' ORDER BY started_at DESC`)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	tasks := make([]map[string]interface{}, 0)
	for rows.Next() {
		var id, name, stype, status string
		if err := rows.Scan(&id, &name, &stype, &status); err != nil {
			continue
		}
		tasks = append(tasks, map[string]interface{}{
			"id": id, "script_name": name, "script_type": stype, "status": status,
		})
	}
	writeJSON(w, 200, map[string]interface{}{"tasks": tasks})
}

// @Summary      取消脚本调试任务
// @Description  根据任务ID终止正在运行的调试任务（杀掉本地执行进程）并标记为已取消
// @Tags         技能调试
// @Produce      json
// @Param        task_id  path  string  true  "任务ID"
// @Success      200  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /debug-script/{task_id} [delete]
func CancelDebugScript(w http.ResponseWriter, r *http.Request) {
	taskID := mux.Vars(r)["task_id"]
	if taskID == "" {
		writeJSON(w, 400, map[string]string{"error": "task_id 不能为空"})
		return
	}
	if DB == nil {
		writeJSON(w, 500, map[string]string{"error": "数据库不可用"})
		return
	}

	// 1. 终止真正在跑的进程
	running := DebugTasks.Cancel(debugKindLocal, taskID)

	// 2. 记录取消状态（已结束的任务不再改写）
	res, err := DB.ExecContext(r.Context(),
		`UPDATE debug_tasks SET status='cancelled', error=$1, finished_at=now() WHERE id=$2 AND status='running'`,
		debugCancelledMessage, taskID)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	if rows, _ := res.RowsAffected(); rows == 0 && !running {
		writeJSON(w, 404, map[string]string{"error": "调试任务不存在或已结束"})
		return
	}
	writeJSON(w, 200, map[string]interface{}{"message": "取消成功", "cancelled": running})
}

// @Summary      获取脚本调试历史
// @Description  分页获取脚本调试任务历史记录；q 可按 task_id / 脚本名称 / 执行参数模糊查询
// @Tags         技能调试
// @Produce      json
// @Param        page     query  int  false  "页码（默认1）"
// @Param        page_size query int  false  "每页数量（默认20）"
// @Param        per_page query  int  false  "每页数量（默认20）"
// @Param        q        query  string false "模糊查询：task_id / 脚本名称 / 执行参数"
// @Success      200  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /debug-script/history [get]
func DebugScriptHistory(w http.ResponseWriter, r *http.Request) {
	if DB == nil {
		writeJSON(w, 500, map[string]string{"error": "数据库不可用"})
		return
	}
	page := 1
	pageSize := 20
	if v := r.URL.Query().Get("page"); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 {
			page = p
		}
	}
	if v := r.URL.Query().Get("per_page"); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 {
			pageSize = p
		}
	}
	if v := r.URL.Query().Get("page_size"); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 {
			pageSize = p
		}
	}
	// 上限 500：与远程/Agent 调试历史一致，前端「每页 100/200/500 条」不会被静默截断
	if pageSize > 500 {
		pageSize = 500
	}
	whereSQL := ""
	args := []any{}
	if cond, likeArgs := fuzzyHistoryClause(r.URL.Query().Get("q"), "input_params", 1); cond != "" {
		whereSQL = " WHERE " + cond
		args = append(args, likeArgs...)
	}
	var total int
	DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM debug_tasks`+whereSQL, args...).Scan(&total)
	totalPages := total / pageSize
	if total%pageSize > 0 {
		totalPages++
	}
	limitIdx, offsetIdx := len(args)+1, len(args)+2
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, script_name, script_type, status, COALESCE(input_params,''), output, error, return_code, started_at, finished_at
		 FROM debug_tasks`+whereSQL+fmt.Sprintf(` ORDER BY started_at DESC LIMIT $%d OFFSET $%d`, limitIdx, offsetIdx),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	tasks := make([]map[string]interface{}, 0)
	for rows.Next() {
		var id, name, stype, status, inputParams, output, errText, startedAt string
		var returnCode sql.NullInt64
		var finishedAt sql.NullString
		if err := rows.Scan(&id, &name, &stype, &status, &inputParams, &output, &errText, &returnCode, &startedAt, &finishedAt); err != nil {
			continue
		}
		tasks = append(tasks, map[string]interface{}{
			"id": id, "script_name": name, "script_type": stype, "status": status,
			"input_params": inputParams, "output": RedactPasswordPlaintexts(output),
			"error":       RedactPasswordPlaintexts(errText),
			"return_code": returnCode.Int64,
			"started_at":  startedAt, "finished_at": finishedAt.String,
		})
	}
	writeJSON(w, 200, map[string]interface{}{
		"items":       tasks,
		"tasks":       tasks,
		"total":       total,
		"page":        page,
		"page_size":   pageSize,
		"total_pages": totalPages,
	})
}
