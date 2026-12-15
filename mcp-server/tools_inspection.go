package main

// 巡检 / 资产发现 / 异步任务 / SSH 历史 / 远程调试 工具。
// 后端契约来源（cmdb-server/handlers/）：
//   handlers_inspect_tasks.go、handlers_skill_host_inspect.go、handlers_inspection_history.go、
//   handlers_asset_discovery_categories.go、handlers_async_jobs.go、handlers_ssh_history.go、
//   handlers_remote_debug.go、handlers_skill_remote_debug.go。
// 写工具一律「预览 → confirm=true」；删除需回传真实名称。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// ---------- 巡检任务 ----------

func listInspectTasks(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	if v := argString(args, "host_id", ""); v != "" {
		q.Set("host_id", v)
	}
	if v := argString(args, "status", ""); v != "" {
		q.Set("status", v)
	}
	return getWithQuery(ctx, c, "/inspect-tasks", q)
}

func getInspectTask(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/inspect-tasks/"+url.PathEscape(id), nil)
}

func startHostInspect(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	hostID := argString(args, "host_id", "")
	if hostID == "" {
		return "", fmt.Errorf("缺少 host_id 参数")
	}
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":  "preview",
			"message": "将对该主机发起一次巡检（异步执行）。确认无误后以 confirm=true 再次调用。",
			"method":  http.MethodPost,
			"path":    "/hosts/" + url.PathEscape(hostID) + "/inspect",
			"host_id": hostID,
		}), nil
	}
	res, err := c.do(ctx, http.MethodPost, "/hosts/"+url.PathEscape(hostID)+"/inspect", nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func getHostInspect(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	hostID := argString(args, "host_id", "")
	if hostID == "" {
		return "", fmt.Errorf("缺少 host_id 参数")
	}
	return getWithQuery(ctx, c, "/hosts/"+url.PathEscape(hostID)+"/inspect", nil)
}

func cancelHostInspect(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	hostID := argString(args, "host_id", "")
	if hostID == "" {
		return "", fmt.Errorf("缺少 host_id 参数")
	}
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":  "preview",
			"message": "将取消该主机正在运行的巡检任务。确认无误后以 confirm=true 再次调用。",
			"method":  http.MethodPost,
			"path":    "/hosts/" + url.PathEscape(hostID) + "/inspect/cancel",
			"host_id": hostID,
		}), nil
	}
	res, err := c.do(ctx, http.MethodPost, "/hosts/"+url.PathEscape(hostID)+"/inspect/cancel", nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func listInspectionHistory(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	addIntQuery(q, args, "page", "page")
	addIntQuery(q, args, "page_size", "page_size")
	return getWithQuery(ctx, c, "/inspection-history", q)
}

// ---------- 资产发现分类 ----------

func listAssetDiscoveryCategories(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	return getWithQuery(ctx, c, "/asset-discovery-categories", nil)
}

func createAssetDiscoveryCategory(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	name := argString(args, "name", "")
	if name == "" {
		return "", fmt.Errorf("缺少 name 参数")
	}
	body := passthroughBody(args, "confirm")
	if body["name"] == nil {
		body["name"] = name
	}
	return previewOrExecuteStr(ctx, c, "create_asset_discovery_category", http.MethodPost, "/asset-discovery-categories", body, args)
}

func updateAssetDiscoveryCategory(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	current, err := fetchByID("/asset-discovery-categories/{id}")(ctx, c, id)
	if err != nil {
		return "", err
	}
	body := overlay(current, args, "confirm", "id", "payload", "fields")
	mergePayload(body, args)
	if fields := argMap(args, "fields"); fields != nil {
		for k, v := range fields {
			body[k] = v
		}
	}
	return previewOrExecuteStr(ctx, c, "update_asset_discovery_category", http.MethodPut,
		"/asset-discovery-categories/"+url.PathEscape(id), body, args)
}

func deleteAssetDiscoveryCategory(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	current, err := fetchByID("/asset-discovery-categories/{id}")(ctx, c, id)
	if err != nil {
		return "", err
	}
	name := objectName(current)
	if name == "" {
		return "", fmt.Errorf("对象 %s 没有名称字段，无法安全确认删除", id)
	}
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":   "preview",
			"message":  "删除预览：尚未执行。确认删除请以 confirm=true 再次调用，并回传 name=" + name,
			"object":   current,
			"method":   http.MethodDelete,
			"path":     "/asset-discovery-categories/" + url.PathEscape(id),
			"name_arg": "name",
		}), nil
	}
	provided := strings.TrimSpace(argString(args, "name", ""))
	if provided != name {
		c.audit("delete_asset_discovery_category", "status=rejected id="+id)
		return "", fmt.Errorf("名称不匹配，拒绝删除：期望 %s，实际 %s", name, provided)
	}
	res, err := c.do(ctx, http.MethodDelete, "/asset-discovery-categories/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

// ---------- 异步任务 ----------

func listAsyncJobs(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	addIntQuery(q, args, "page", "page")
	addIntQuery(q, args, "page_size", "page_size")
	return getWithQuery(ctx, c, "/async-jobs", q)
}

func getAsyncJob(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/async-jobs/"+url.PathEscape(id), nil)
}

// ---------- SSH 历史 ----------

func listSshHistory(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	addIntQuery(q, args, "page", "page")
	addIntQuery(q, args, "per_page", "per_page")
	return getWithQuery(ctx, c, "/ssh-history", q)
}

// ---------- 远程调试 ----------

func listRemoteDebugTasks(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	return getWithQuery(ctx, c, "/remote-debug-tasks", nil)
}

func getRemoteDebugTask(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/remote-debug-tasks/"+url.PathEscape(id), nil)
}

func listRunningRemoteDebugTasks(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	return getWithQuery(ctx, c, "/remote-debug-tasks/running", nil)
}

func listRemoteDebugHistory(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	addIntQuery(q, args, "page", "page")
	addIntQuery(q, args, "page_size", "page_size")
	if v := argString(args, "q", ""); v != "" {
		q.Set("q", v)
	}
	return getWithQuery(ctx, c, "/remote-debug-tasks/history", q)
}

func startRemoteDebug(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	hostIDs := argStringArray(args, "host_ids")
	if len(hostIDs) == 0 {
		return "", fmt.Errorf("缺少 host_ids 参数（目标主机 ID 数组）")
	}
	scriptID := argString(args, "script_id", "")
	if scriptID == "" && argString(args, "content", "") == "" {
		return "", fmt.Errorf("缺少 script_id 或 content 参数")
	}
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":    "preview",
			"message":   "将在目标主机上发起远程调试（异步执行）。确认无误后以 confirm=true 再次调用。",
			"method":    http.MethodPost,
			"path":      "/remote-debug-tasks",
			"script_id": scriptID,
			"host_ids":  hostIDs,
		}), nil
	}
	body := passthroughBody(args, "confirm")
	if body["host_ids"] == nil {
		body["host_ids"] = hostIDs
	}
	res, err := c.do(ctx, http.MethodPost, "/remote-debug-tasks", nil, body)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func cancelRemoteDebugTask(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":  "preview",
			"message": "将取消该远程调试任务并中断 SSH 会话。确认无误后以 confirm=true 再次调用。",
			"method":  http.MethodDelete,
			"path":    "/remote-debug-tasks/" + id,
		}), nil
	}
	res, err := c.do(ctx, http.MethodDelete, "/remote-debug-tasks/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

// ---------- 注册 ----------

func registerInspectionTools(s *server.MCPServer, c *cmdbClient, cfg Config) []string {
	readOnly := []toolEntry{
		{
			tool: mcp.NewTool("list_inspect_tasks",
				mcp.WithDescription("列出巡检任务（最近 50 条），可按 host_id/status 过滤。"),
				mcp.WithString("host_id", mcp.Description("主机 ID，可选")),
				mcp.WithString("status", mcp.Description("状态过滤 running/completed/failed，可选")),
			),
			handler: readHandler(c, listInspectTasks),
		},
		{
			tool: mcp.NewTool("get_inspect_task",
				mcp.WithDescription("按 ID 获取单个巡检任务详情。"),
				mcp.WithString("id", mcp.Description("巡检任务 ID"), mcp.Required()),
			),
			handler: readHandler(c, getInspectTask),
		},
		{
			tool: mcp.NewTool("get_host_inspect",
				mcp.WithDescription("获取某主机最近一次巡检任务的结果（含 analysis 分析）。"),
				mcp.WithString("host_id", mcp.Description("主机 ID"), mcp.Required()),
			),
			handler: readHandler(c, getHostInspect),
		},
		{
			tool: mcp.NewTool("list_inspection_history",
				mcp.WithDescription("分页查询巡检历史记录。"),
				mcp.WithString("page", mcp.Description("页码，可选")),
				mcp.WithString("page_size", mcp.Description("每页条数，可选")),
			),
			handler: readHandler(c, listInspectionHistory),
		},
		{
			tool: mcp.NewTool("list_asset_discovery_categories",
				mcp.WithDescription("列出资产发现分类。"),
			),
			handler: readHandler(c, listAssetDiscoveryCategories),
		},
		{
			tool: mcp.NewTool("list_async_jobs",
				mcp.WithDescription("分页列出异步任务（批量导入/合规检查等内部任务状态）。"),
				mcp.WithString("page", mcp.Description("页码，可选")),
				mcp.WithString("page_size", mcp.Description("每页条数，可选")),
			),
			handler: readHandler(c, listAsyncJobs),
		},
		{
			tool: mcp.NewTool("get_async_job",
				mcp.WithDescription("按 ID 获取异步任务状态。"),
				mcp.WithString("id", mcp.Description("任务 ID"), mcp.Required()),
			),
			handler: readHandler(c, getAsyncJob),
		},
		{
			tool: mcp.NewTool("list_ssh_history",
				mcp.WithDescription("分页列出 SSH 执行历史。"),
				mcp.WithString("page", mcp.Description("页码，可选")),
				mcp.WithString("per_page", mcp.Description("每页条数，可选")),
			),
			handler: readHandler(c, listSshHistory),
		},
		{
			tool: mcp.NewTool("list_remote_debug_tasks",
				mcp.WithDescription("列出远程调试任务。"),
			),
			handler: readHandler(c, listRemoteDebugTasks),
		},
		{
			tool: mcp.NewTool("get_remote_debug_task",
				mcp.WithDescription("按 ID 获取远程调试任务详情（含各主机结果）。"),
				mcp.WithString("id", mcp.Description("调试任务 ID"), mcp.Required()),
			),
			handler: readHandler(c, getRemoteDebugTask),
		},
		{
			tool: mcp.NewTool("list_running_remote_debug_tasks",
				mcp.WithDescription("列出正在运行的远程调试任务。"),
			),
			handler: readHandler(c, listRunningRemoteDebugTasks),
		},
		{
			tool: mcp.NewTool("list_remote_debug_history",
				mcp.WithDescription("分页查询远程调试历史。"),
				mcp.WithString("page", mcp.Description("页码，可选")),
				mcp.WithString("page_size", mcp.Description("每页条数，可选")),
				mcp.WithString("q", mcp.Description("关键词模糊搜索，可选")),
			),
			handler: readHandler(c, listRemoteDebugHistory),
		},
	}
	names := addTools(s, readOnly)
	if cfg.AllowWrites {
		names = append(names, addTools(s, []toolEntry{
			{
				tool: mcp.NewTool("start_host_inspect",
					mcp.WithDescription("对某主机发起一次巡检（异步执行）。默认预览，confirm=true 才发起。"),
					mcp.WithString("host_id", mcp.Description("主机 ID"), mcp.Required()),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, startHostInspect),
			},
			{
				tool: mcp.NewTool("cancel_host_inspect",
					mcp.WithDescription("取消某主机正在运行的巡检任务。默认预览，confirm=true 才取消。"),
					mcp.WithString("host_id", mcp.Description("主机 ID"), mcp.Required()),
					mcp.WithBoolean("confirm", mcp.Description("确认取消，默认 false 仅预览")),
				),
				handler: readHandler(c, cancelHostInspect),
			},
			{
				tool: mcp.NewTool("create_asset_discovery_category",
					mcp.WithDescription("新建资产发现分类。默认预览，confirm=true 才创建。"),
					mcp.WithString("name", mcp.Description("分类名称"), mcp.Required()),
					mcp.WithString("logo", mcp.Description("Logo URL，可选")),
					mcp.WithString("description", mcp.Description("描述，可选")),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, createAssetDiscoveryCategory),
			},
			{
				tool: mcp.NewTool("update_asset_discovery_category",
					mcp.WithDescription("更新资产发现分类（后端整行覆盖，工具先读当前记录再合并）。默认预览，confirm=true 才执行。"),
					mcp.WithString("id", mcp.Description("分类 ID"), mcp.Required()),
					mcp.WithString("name", mcp.Description("新名称，可选")),
					mcp.WithString("logo", mcp.Description("新 Logo，可选")),
					mcp.WithString("description", mcp.Description("新描述，可选")),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, updateAssetDiscoveryCategory),
			},
			{
				tool: mcp.NewTool("delete_asset_discovery_category",
					mcp.WithDescription("删除资产发现分类。高危：默认预览；确认时必须 confirm=true 且回传分类真实名称 name。"),
					mcp.WithString("id", mcp.Description("分类 ID"), mcp.Required()),
					mcp.WithString("name", mcp.Description("分类真实名称，仅确认删除时必填")),
					mcp.WithBoolean("confirm", mcp.Description("确认删除，默认 false 仅预览")),
				),
				handler: readHandler(c, deleteAssetDiscoveryCategory),
			},
			{
				tool: mcp.NewTool("start_remote_debug",
					mcp.WithDescription("在目标主机上发起远程调试（异步执行，SSH 逐台跑脚本）。script_id 或 content 必填，host_ids 必填。默认预览，confirm=true 才发起。"),
					mcp.WithString("script_id", mcp.Description("平台脚本 ID，可选（与 content 二选一）")),
					mcp.WithString("content", mcp.Description("脚本内容，可选（与 script_id 二选一）")),
					mcp.WithString("script_type", mcp.Description("脚本类型，默认 python")),
					mcp.WithArray("host_ids", mcp.Description("目标主机 ID 数组"), mcp.Required()),
					mcp.WithObject("param_values", mcp.Description("入参键值对，可选")),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, startRemoteDebug),
			},
			{
				tool: mcp.NewTool("cancel_remote_debug_task",
					mcp.WithDescription("取消远程调试任务并中断 SSH 会话。默认预览，confirm=true 才取消。"),
					mcp.WithString("id", mcp.Description("调试任务 ID"), mcp.Required()),
					mcp.WithBoolean("confirm", mcp.Description("确认取消，默认 false 仅预览")),
				),
				handler: readHandler(c, cancelRemoteDebugTask),
			},
		})...)
	}
	return names
}

// registerInspectionWriteTools 巡检/资产发现/远程调试写工具入口（WRITES 门控，调用方已判）。
func registerInspectionWriteTools(s *server.MCPServer, c *cmdbClient) []string {
	return registerInspectionTools(s, c, Config{AllowWrites: true})
}

// jsonResultStr 把 map 序列化成缩进 JSON 文本（供手写预览分支用）。
func jsonResultStr(v map[string]any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}
