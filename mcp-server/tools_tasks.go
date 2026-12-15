package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// 定时任务工具：读工具始终注册；增删改受 CMDB_ALLOW_WRITES 门控；
// 立即执行（run_task）受 CMDB_ALLOW_DANGER + CMDB_ALLOW_WRITES 双重门控。
// 后端契约：cmdb-server/handlers/handlers_tasks.go，路由 /tasks。

func registerTaskReadTools(s *server.MCPServer, c *cmdbClient) []string {
	return addTools(s, []toolEntry{
		{
			tool: mcp.NewTool("list_tasks",
				mcp.WithDescription("分页列出定时任务（含 cron、类型、启用状态、上次/下次执行时间）。"),
				mcp.WithNumber("page", mcp.Description("页码，从 1 开始")),
				mcp.WithNumber("per_page", mcp.Description("每页条数，默认 20")),
				readOnlyAnn,
			),
			handler: readHandler(c, toolListTasks),
		},
		{
			tool: mcp.NewTool("get_task",
				mcp.WithDescription("按 ID 获取单个定时任务详情。"),
				mcp.WithString("id", mcp.Description("任务 ID"), mcp.Required()),
				readOnlyAnn,
			),
			handler: readHandler(c, toolGetTask),
		},
		{
			tool: mcp.NewTool("list_task_executions",
				mcp.WithDescription("分页列出某个定时任务的历史执行记录。"),
				mcp.WithString("id", mcp.Description("任务 ID"), mcp.Required()),
				mcp.WithNumber("page", mcp.Description("页码，从 1 开始")),
				mcp.WithNumber("per_page", mcp.Description("每页条数，默认 20")),
				readOnlyAnn,
			),
			handler: readHandler(c, toolListTaskExecutions),
		},
		{
			tool: mcp.NewTool("get_task_execution",
				mcp.WithDescription("按执行记录 ID 获取单次任务执行的详细信息（状态、输出、错误、耗时）。"),
				mcp.WithString("exec_id", mcp.Description("执行记录 ID"), mcp.Required()),
				readOnlyAnn,
			),
			handler: readHandler(c, toolGetTaskExecution),
		},
		{
			tool: mcp.NewTool("list_all_task_executions",
				mcp.WithDescription("分页列出全部任务执行记录，可按任务名/资源/用户/状态/错误关键词过滤。"),
				mcp.WithNumber("page", mcp.Description("页码，从 1 开始")),
				mcp.WithNumber("page_size", mcp.Description("每页条数，默认 20，最大 100")),
				mcp.WithString("keyword", mcp.Description("搜索关键词，可选")),
				readOnlyAnn,
			),
			handler: readHandler(c, toolListAllTaskExecutions),
		},
		{
			tool: mcp.NewTool("list_running_executions",
				mcp.WithDescription("列出当前正在运行的任务执行记录。"),
				readOnlyAnn,
			),
			handler: readHandler(c, toolListRunningExecutions),
		},
	})
}

func registerTaskWriteTools(s *server.MCPServer, c *cmdbClient) []string {
	return addTools(s, []toolEntry{
		{
			tool: mcp.NewTool("create_task",
				mcp.WithDescription("新建定时任务。写操作：默认预览，confirm=true 才提交。"),
				mcp.WithString("name", mcp.Description("任务名称"), mcp.Required()),
				mcp.WithString("cron_expr", mcp.Description("5 段 cron 表达式，如 0 2 * * *"), mcp.Required()),
				mcp.WithString("type", mcp.Description("类型：workflow/script/orchestration，默认 workflow")),
				mcp.WithString("workflow_id", mcp.Description("workflow/orchestration 类型必填")),
				mcp.WithString("script_id", mcp.Description("script 类型必填")),
				mcp.WithString("script_version_id", mcp.Description("脚本版本 ID，可选")),
				mcp.WithObject("input", mcp.Description("执行入参，形如 {\"port\":22}，可选")),
				mcp.WithBoolean("enabled", mcp.Description("是否启用，默认 false")),
				mcp.WithNumber("shard_id", mcp.Description("分片 ID，默认 0")),
				mcp.WithArray("target_hosts", mcp.Description("目标主机 ID 数组"), mcp.Items(map[string]any{"type": "string"})),
				mcp.WithString("exec_mode", mcp.Description("执行模式：local/agent，默认 local")),
				mcp.WithArray("target_agents", mcp.Description("目标 Agent ID 数组"), mcp.Items(map[string]any{"type": "string"})),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeTaskCreateHandler(c),
		},
		{
			tool: mcp.NewTool("update_task",
				mcp.WithDescription("更新定时任务字段（cron/启用状态变更会自动重算下次执行时间）。写操作：默认预览，confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("任务 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("新任务名称")),
				mcp.WithString("cron_expr", mcp.Description("新 cron 表达式")),
				mcp.WithString("type", mcp.Description("新类型")),
				mcp.WithString("workflow_id", mcp.Description("新 workflow ID")),
				mcp.WithString("script_id", mcp.Description("新 script ID")),
				mcp.WithString("script_version_id", mcp.Description("新脚本版本 ID")),
				mcp.WithObject("input", mcp.Description("新执行入参")),
				mcp.WithBoolean("enabled", mcp.Description("是否启用")),
				mcp.WithNumber("shard_id", mcp.Description("新分片 ID")),
				mcp.WithArray("target_hosts", mcp.Description("新目标主机 ID 数组"), mcp.Items(map[string]any{"type": "string"})),
				mcp.WithString("exec_mode", mcp.Description("新执行模式")),
				mcp.WithArray("target_agents", mcp.Description("新目标 Agent ID 数组"), mcp.Items(map[string]any{"type": "string"})),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeBodyWriteHandler(c, "update_task", http.MethodPut, "/tasks/{id}", "id"),
		},
		{
			tool: mcp.NewTool("delete_task",
				mcp.WithDescription("删除定时任务。高危写操作：默认预览当前任务；确认时必须 confirm=true 且回传任务真实名称 name。"),
				mcp.WithString("id", mcp.Description("任务 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("任务真实名称，仅确认删除时必填")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeDeleteHandler(c, "delete_task", "/tasks/{id}", "name", fetchByID("/tasks/{id}")),
		},
	})
}

// registerTaskDangerTools 注册立即执行工具（高风险）。
func registerTaskDangerTools(s *server.MCPServer, c *cmdbClient) []string {
	tool := mcp.NewTool("run_task",
		mcp.WithDescription("立即执行一个定时任务（不等 cron）。高风险：默认预览，confirm=true 才真正触发。需 CMDB_ALLOW_DANGER=1。"),
		mcp.WithString("id", mcp.Description("任务 ID"), mcp.Required()),
		mcp.WithObject("params", mcp.Description("覆盖任务 input 的临时参数，可选")),
		mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
		dangerAnn,
	)
	handler := func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		id := strings.TrimSpace(argString(args, "id", ""))
		if id == "" {
			return errResult(fmt.Errorf("缺少 id 参数")), nil
		}
		params := argMap(args, "params")
		if params == nil {
			params = map[string]any{}
		}
		path := "/tasks/" + url.PathEscape(id) + "/executions"
		return previewOrExecute(ctx, c, "run_task", http.MethodPost, path, params, args)
	}
	s.AddTool(tool, handler)
	return []string{tool.Name}
}

// ---------- 只读实现 ----------

func toolListTasks(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	addIntQuery(q, args, "page", "page")
	addIntQuery(q, args, "per_page", "per_page")
	return getWithQuery(ctx, c, "/tasks", q)
}

func toolGetTask(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := strings.TrimSpace(argString(args, "id", ""))
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/tasks/"+url.PathEscape(id), nil)
}

func toolListTaskExecutions(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := strings.TrimSpace(argString(args, "id", ""))
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	q := url.Values{}
	addIntQuery(q, args, "page", "page")
	addIntQuery(q, args, "per_page", "per_page")
	return getWithQuery(ctx, c, "/tasks/"+url.PathEscape(id)+"/executions", q)
}

func toolGetTaskExecution(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	execID := strings.TrimSpace(argString(args, "exec_id", ""))
	if execID == "" {
		return "", fmt.Errorf("缺少 exec_id 参数")
	}
	return getWithQuery(ctx, c, "/task-executions/"+url.PathEscape(execID), nil)
}

func toolListAllTaskExecutions(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	addIntQuery(q, args, "page", "page")
	addIntQuery(q, args, "page_size", "page_size")
	if kw := strings.TrimSpace(argString(args, "keyword", "")); kw != "" {
		q.Set("keyword", kw)
	}
	return getWithQuery(ctx, c, "/tasks/all-executions", q)
}

func toolListRunningExecutions(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	return getWithQuery(ctx, c, "/tasks/running-executions", nil)
}

// ---------- 写实现 ----------

func makeTaskCreateHandler(c *cmdbClient) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		name := strings.TrimSpace(argString(args, "name", ""))
		cron := strings.TrimSpace(argString(args, "cron_expr", ""))
		if name == "" || cron == "" {
			return errResult(fmt.Errorf("name 与 cron_expr 均为必填")), nil
		}
		body := passthroughBody(args, "confirm", "payload")
		mergePayload(body, args)
		body["name"] = name
		body["cron_expr"] = cron
		if _, ok := body["type"]; !ok {
			body["type"] = "workflow"
		}
		return previewOrExecute(ctx, c, "create_task", http.MethodPost, "/tasks", body, args)
	}
}
