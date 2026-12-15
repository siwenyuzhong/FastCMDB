package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// argString / argInt 从工具参数中安全取值。
func argString(args map[string]any, key, def string) string {
	if v, ok := args[key]; ok {
		switch x := v.(type) {
		case string:
			if x != "" {
				return x
			}
		case json.Number:
			return x.String()
		case float64:
			return fmt.Sprintf("%.0f", x)
		}
	}
	return def
}

func argInt(args map[string]any, key string, def int) int {
	if v, ok := args[key]; ok {
		switch x := v.(type) {
		case json.Number:
			if n, err := x.Int64(); err == nil {
				return int(n)
			}
		case float64:
			return int(x)
		case int:
			return x
		}
	}
	return def
}

func argBool(args map[string]any, key string, def bool) bool {
	if v, ok := args[key].(bool); ok {
		return v
	}
	return def
}

func argMap(args map[string]any, key string) map[string]any {
	if v, ok := args[key].(map[string]any); ok {
		return v
	}
	return nil
}

func argList(args map[string]any, key string) []any {
	if v, ok := args[key].([]any); ok {
		return v
	}
	return nil
}

// argStringArray 取字符串数组参数（兼容单个字符串、逗号分隔串与 JSON 字符串）。
func argStringArray(args map[string]any, key string) []string {
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil
	}
	switch x := raw.(type) {
	case []any:
		out := make([]string, 0, len(x))
		for _, v := range x {
			if s, ok := v.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		s := strings.TrimSpace(x)
		if strings.HasPrefix(s, "[") {
			var arr []any
			if err := json.Unmarshal([]byte(s), &arr); err == nil {
				return argStringArray(map[string]any{key: arr}, key)
			}
		}
		if s == "" {
			return nil
		}
		return strings.Split(s, ",")
	}
	return nil
}

// 工具注解：让 copher 能区分只读 / 写 / 高风险工具。
var (
	readOnlyAnn = mcp.WithToolAnnotation(mcp.ToolAnnotation{
		Title: "只读", ReadOnlyHint: mcp.ToBoolPtr(true),
		DestructiveHint: mcp.ToBoolPtr(false), IdempotentHint: mcp.ToBoolPtr(true),
		OpenWorldHint: mcp.ToBoolPtr(true),
	})
	writeAnn = mcp.WithToolAnnotation(mcp.ToolAnnotation{
		Title: "写操作(需confirm)", ReadOnlyHint: mcp.ToBoolPtr(false),
		DestructiveHint: mcp.ToBoolPtr(true), IdempotentHint: mcp.ToBoolPtr(false),
		OpenWorldHint: mcp.ToBoolPtr(true),
	})
	dangerAnn = mcp.WithToolAnnotation(mcp.ToolAnnotation{
		Title: "高风险(需confirm)", ReadOnlyHint: mcp.ToBoolPtr(false),
		DestructiveHint: mcp.ToBoolPtr(true), IdempotentHint: mcp.ToBoolPtr(false),
		OpenWorldHint: mcp.ToBoolPtr(true),
	})
)

// 结果助手：成功返回 JSON 文本，失败返回 isError 结果。
func textResult(s string) *mcp.CallToolResult {
	return mcp.NewToolResultText(s)
}

func errResult(err error) *mcp.CallToolResult {
	return mcp.NewToolResultError(err.Error())
}

func jsonResult(v any) *mcp.CallToolResult {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return errResult(err)
	}
	return textResult(string(b))
}

// resultText 从 CallToolResult 中取出文本（供 (string, error) 风格 handler 复用两段式出口）。
func resultText(r *mcp.CallToolResult) string {
	if r == nil || len(r.Content) == 0 {
		return ""
	}
	if t, ok := r.Content[0].(mcp.TextContent); ok {
		return t.Text
	}
	return ""
}

// registerTools 把所有工具挂到 MCP server，返回工具名清单（便于测试/文档）。
func registerTools(s *server.MCPServer, c *cmdbClient, cfg Config) []string {
	var names []string

	// ---------- 只读工具（始终注册） ----------
	readonly := []struct {
		tool    mcp.Tool
		handler func(context.Context, *cmdbClient, map[string]any) (string, error)
	}{
		{
			tool: mcp.NewTool("cmdb_health",
				mcp.WithDescription("探测 CMDB 后端连通性并验证服务账号登录是否成功。返回登录用户信息。"),
			),
			handler: toolHealth,
		},
		{
			tool: mcp.NewTool("list_models",
				mcp.WithDescription("列出 CMDB 中的模型配置（名称、ID、分类、字段定义等）。用于后续按 model_definition_id 查实例。"),
				mcp.WithString("keyword", mcp.Description("按模型名称/模型ID过滤，可选")),
			),
			handler: toolListModels,
		},
		{
			tool: mcp.NewTool("get_model",
				mcp.WithDescription("按 ID 获取单个模型配置的完整定义（含字段与关系）。"),
				mcp.WithString("id", mcp.Description("模型定义 ID"), mcp.Required()),
			),
			handler: toolGetModel,
		},
		{
			tool: mcp.NewTool("list_instances",
				mcp.WithDescription("分页列出某模型的实例数据。必填 model_definition_id，可用 list_models 获取。支持关键词与字段过滤。"),
				mcp.WithString("model_definition_id", mcp.Description("模型定义 ID"), mcp.Required()),
				mcp.WithString("keyword", mcp.Description("在所有字段中模糊搜索的关键词，可选")),
				mcp.WithNumber("page", mcp.Description("页码，从 1 开始，默认 1")),
				mcp.WithNumber("per_page", mcp.Description("每页条数，默认 20，最大 1000")),
				mcp.WithObject("filters", mcp.Description("字段精确过滤，形如 {\"字段名\":\"值\"}，可选")),
			),
			handler: toolListInstances,
		},
		{
			tool: mcp.NewTool("get_instance",
				mcp.WithDescription("按实例 ID 获取单条模型实例的完整数据。"),
				mcp.WithString("id", mcp.Description("实例 ID"), mcp.Required()),
			),
			handler: toolGetInstance,
		},
		{
			tool: mcp.NewTool("get_related_ports",
				mcp.WithDescription("获取一台设备（交换机/防火墙等）关联的真实设备端口列表，含 UP/DOWN、link 等状态。来自 3D 机房端口能力。"),
				mcp.WithString("instance_id", mcp.Description("设备实例 ID"), mcp.Required()),
			),
			handler: toolRelatedPorts,
		},
		{
			tool: mcp.NewTool("get_inverse_relations",
				mcp.WithDescription("查询哪些实例的关系字段指向了本实例（反向关系）。"),
				mcp.WithString("instance_id", mcp.Description("实例 ID"), mcp.Required()),
			),
			handler: toolInverseRelations,
		},
		{
			tool: mcp.NewTool("global_search",
				mcp.WithDescription("跨模型全局搜索资产，按关键词匹配实例字段。"),
				mcp.WithString("q", mcp.Description("搜索关键词"), mcp.Required()),
			),
			handler: toolGlobalSearch,
		},
		{
			tool: mcp.NewTool("idc_stats",
				mcp.WithDescription("获取机房/机柜/设备的统计概览。"),
			),
			handler: toolSimpleList("/graph/idc/stats"),
		},
		{
			tool: mcp.NewTool("list_graphs",
				mcp.WithDescription("列出关系图谱配置（AI Graph）。"),
			),
			handler: toolSimpleList("/graphs"),
		},
		{
			tool: mcp.NewTool("query_graph",
				mcp.WithDescription("按图谱配置做关系查询：可按实例或自然语言检索关联路径与结果。"),
				mcp.WithString("graph_id", mcp.Description("图谱 ID"), mcp.Required()),
				mcp.WithString("instance_id", mcp.Description("起点实例 ID，可选")),
				mcp.WithString("raw_text", mcp.Description("自然语言查询描述，可选")),
				mcp.WithString("direction", mcp.Description("查询方向 out/in/both，默认 both")),
			),
			handler: toolQueryGraph,
		},
		{
			tool: mcp.NewTool("list_scripts",
				mcp.WithDescription("列出工具库中的采集/运维脚本。"),
			),
			handler: toolListScripts,
		},
	}

	for _, t := range readonly {
		tool, handler := t.tool, t.handler
		// 覆盖 NewTool 默认的 destructive=true，标记为只读
		tool.Annotations = mcp.ToolAnnotation{
			Title: "只读", ReadOnlyHint: mcp.ToBoolPtr(true),
			DestructiveHint: mcp.ToBoolPtr(false), IdempotentHint: mcp.ToBoolPtr(true),
			OpenWorldHint: mcp.ToBoolPtr(true),
		}
		s.AddTool(tool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := request.GetArguments()
			out, err := handler(ctx, c, args)
			if err != nil {
				c.audit(tool.Name, "status=error err="+err.Error())
				return errResult(err), nil
			}
			c.audit(tool.Name, "status=ok")
			return textResult(out), nil
		})
		names = append(names, tool.Name)
	}

	// ---------- 扩展只读工具（始终注册） ----------
	names = append(names, registerExtendedReadTools(s, c)...)
	names = append(names, registerModelReadTools(s, c)...)
	names = append(names, registerTaskReadTools(s, c)...)
	names = append(names, registerDebugScriptTools(s, c, cfg)...)
	names = append(names, registerInspectionTools(s, c, cfg)...)
	names = append(names, registerRBACTools(s, c, cfg)...)
	names = append(names, registerConfigTools(s, c, cfg)...)
	names = append(names, registerApprovalTools(s, c, cfg)...)

	// ---------- 写工具（CMDB_ALLOW_WRITES=1 才注册） ----------
	if cfg.AllowWrites {
		writes := []struct {
			tool   mcp.Tool
			method string
			path   string
			desc   string
		}{
			{
				tool: mcp.NewTool("create_instance",
					mcp.WithDescription("新建一条模型实例。写操作：首次调用返回待执行预览，追加 confirm=true 才会真正提交。"),
					mcp.WithString("model_definition_id", mcp.Description("模型定义 ID"), mcp.Required()),
					mcp.WithObject("data", mcp.Description("实例字段数据，形如 {\"名称\":\"值\"}"), mcp.Required()),
					mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
					writeAnn,
				),
				method: "POST", path: "/model-instances",
				desc: "新建实例",
			},
			{
				tool: mcp.NewTool("update_instance",
					mcp.WithDescription("更新模型实例字段。写操作：默认预览，confirm=true 才执行。"),
					mcp.WithString("id", mcp.Description("实例 ID"), mcp.Required()),
					mcp.WithObject("data", mcp.Description("要更新的字段，形如 {\"字段\":\"新值\"}"), mcp.Required()),
					mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
					writeAnn,
				),
				method: "PUT", path: "/model-instances/{id}",
				desc: "更新实例",
			},
			{
				tool: mcp.NewTool("delete_instance",
					mcp.WithDescription("删除模型实例。高风险写操作：默认预览，confirm=true 才执行。"),
					mcp.WithString("id", mcp.Description("实例 ID"), mcp.Required()),
					mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
					writeAnn,
				),
				method: "DELETE", path: "/model-instances/{id}",
				desc: "删除实例",
			},
		}
		for _, w := range writes {
			tool, method, path, d := w.tool, w.method, w.path, w.desc
			s.AddTool(tool, makeWriteHandler(c, tool.Name, method, path, d))
			names = append(names, tool.Name)
		}
		// 脚本写工具：create_script / update_script / delete_script
		names = append(names, registerScriptTools(s, c)...)
		// 模型写工具：create_model / update_model / delete_model / copy_model
		names = append(names, registerModelWriteTools(s, c)...)
		// 定时任务写工具：create_task / update_task / delete_task
		names = append(names, registerTaskWriteTools(s, c)...)
		// 核心资产写工具：机房/机柜/机器、主机、图谱/拓扑、通知配置、数据校验
		names = append(names, registerAssetWriteTools(s, c)...)
		// 巡检/远程调试写工具：创建巡检任务、远程调试任务
		names = append(names, registerInspectionWriteTools(s, c)...)
		// RBAC 写工具：用户/角色/权限/用户组/数据范围
		names = append(names, registerRBACWriteTools(s, c)...)
		// 平台配置写工具：平台配置更新、系统配置保存/重置
		names = append(names, registerConfigWriteTools(s, c)...)
		// 审批流写工具：创建审批单
		names = append(names, registerApprovalWriteTools(s, c)...)
	}

	// ---------- 高风险工具（CMDB_ALLOW_DANGER=1 才注册，且要求写开关也开） ----------
	if cfg.AllowDanger && cfg.AllowWrites {
		// 审批通过/驳回属高危：真正应用变更
		names = append(names, registerApprovalDangerTools(s, c)...)
		names = append(names, registerTaskDangerTools(s, c)...)
		tool := mcp.NewTool("run_script",
			mcp.WithDescription("在 CMDB 工具库触发脚本执行。高风险：默认预览，confirm=true 才真正执行。仅在 CMDB_ALLOW_DANGER=1 时可用。"),
			mcp.WithString("script_id", mcp.Description("脚本 ID"), mcp.Required()),
			mcp.WithObject("params", mcp.Description("脚本参数，可选")),
			mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
			dangerAnn,
		)
		s.AddTool(tool, makeDangerHandler(c))
		names = append(names, tool.Name)
	}

	return names
}

// makeWriteHandler 实现“预览 → 确认”两段式写操作。
// create_instance 的 data 直接作为请求体；update 需要注入 id 到路径。
func makeWriteHandler(c *cmdbClient, name, method, path, desc string) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		confirm := argBool(args, "confirm", false)
		id := argString(args, "id", "")
		realPath := strings.Replace(path, "{id}", url.PathEscape(id), 1)

		var body any
		if method == "POST" || method == "PUT" {
			data := argMap(args, "data")
			if method == "POST" {
				body = data // {model_definition_id, data:{...}} 由调用方按 CMDB 约定组装
			} else {
				body = data // 更新时 CMDB 直接接受 data 字段对象
			}
		}

		if !confirm {
			c.audit(name, "status=preview method="+method+" path="+realPath)
			return jsonResult(map[string]any{
				"status":  "preview",
				"message": desc + "预览：尚未执行。确认无误后以 confirm=true 再次调用。",
				"method":  method,
				"path":    realPath,
				"body":    body,
			}), nil
		}

		res, err := c.do(ctx, method, realPath, nil, body)
		if err != nil {
			c.audit(name, "status=error err="+err.Error())
			return errResult(err), nil
		}
		out := c.normalizeResult(res)
		c.audit(name, "status=executed method="+method+" path="+realPath)
		return textResult(out), nil
	}
}

// ---------- 各只读工具的实现 ----------

func toolHealth(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	tok, err := c.currentToken(ctx)
	if err != nil {
		return "", err
	}
	_ = tok
	res, err := c.do(ctx, "GET", "/auth/me", nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func toolListModels(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	res, err := c.do(ctx, "GET", "/models", nil, nil)
	if err != nil {
		return "", err
	}
	keyword := argString(args, "keyword", "")
	if keyword == "" {
		return c.normalizeResult(res), nil
	}
	// 简单客户端过滤：原始响应可能是数组或含 items 的对象
	var payload any
	if err := json.Unmarshal(res.Body, &payload); err != nil {
		return c.normalizeResult(res), nil
	}
	filtered := filterByKeyword(payload, keyword)
	b, _ := json.MarshalIndent(filtered, "", "  ")
	return string(b), nil
}

// filterByKeyword 在数组或 {items:[...]} 上按任意字段值的子串过滤。
func filterByKeyword(payload any, keyword string) any {
	kw := strings.ToLower(keyword)
	match := func(v any) bool {
		b, _ := json.Marshal(v)
		return strings.Contains(strings.ToLower(string(b)), kw)
	}
	switch x := payload.(type) {
	case []any:
		out := make([]any, 0)
		for _, item := range x {
			if match(item) {
				out = append(out, item)
			}
		}
		return out
	case map[string]any:
		if items, ok := x["items"].([]any); ok {
			out := make([]any, 0)
			for _, item := range items {
				if match(item) {
					out = append(out, item)
				}
			}
			x["items"] = out
		}
		return x
	default:
		return payload
	}
}

func toolGetModel(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	res, err := c.do(ctx, "GET", "/models/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func toolListInstances(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	modelDefID := argString(args, "model_definition_id", "")
	if modelDefID == "" {
		return "", fmt.Errorf("缺少 model_definition_id 参数")
	}
	q := url.Values{}
	q.Set("model_definition_id", modelDefID)
	if kw := argString(args, "keyword", ""); kw != "" {
		q.Set("keyword", kw)
	}
	if p := argInt(args, "page", 0); p > 0 {
		q.Set("page", fmt.Sprintf("%d", p))
	}
	if pp := argInt(args, "per_page", 0); pp > 0 {
		q.Set("per_page", fmt.Sprintf("%d", pp))
	}
	if f := argMap(args, "filters"); f != nil {
		// 后端支持 filter_groups JSON；这里把普通字段映射为 filter_groups 结构
		fg := buildFilterGroups(f)
		b, _ := json.Marshal(fg)
		q.Set("filter_groups", string(b))
	}
	res, err := c.do(ctx, "GET", "/model-instances", q, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

// buildFilterGroups 把 {"字段":"值"} 转成 CMDB 接受的 filter_groups。
// 结构按后端约定：{"groups":[{"conditions":[{"field":..,"operator":"eq","value":..}]}]}
func buildFilterGroups(f map[string]any) map[string]any {
	conditions := make([]any, 0, len(f))
	for k, v := range f {
		conditions = append(conditions, map[string]any{"field": k, "operator": "eq", "value": v})
	}
	return map[string]any{
		"groups": []any{map[string]any{"conditions": conditions}},
	}
}

func toolGetInstance(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	res, err := c.do(ctx, "GET", "/model-instances/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func toolRelatedPorts(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "instance_id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 instance_id 参数")
	}
	res, err := c.do(ctx, "GET", "/model-instances/"+url.PathEscape(id)+"/related-ports", nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func toolInverseRelations(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "instance_id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 instance_id 参数")
	}
	res, err := c.do(ctx, "GET", "/model-instances/"+url.PathEscape(id)+"/inverse-relations", nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func toolGlobalSearch(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := argString(args, "q", "")
	if q == "" {
		return "", fmt.Errorf("缺少 q 参数")
	}
	res, err := c.do(ctx, "GET", "/global-search", url.Values{"q": {q}}, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func toolSimpleList(path string) func(context.Context, *cmdbClient, map[string]any) (string, error) {
	return func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
		res, err := c.do(ctx, "GET", path, nil, nil)
		if err != nil {
			return "", err
		}
		return c.normalizeResult(res), nil
	}
}

func toolQueryGraph(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	graphID := argString(args, "graph_id", "")
	if graphID == "" {
		return "", fmt.Errorf("缺少 graph_id 参数")
	}
	body := map[string]any{
		"graph_id":    graphID,
		"instance_id": argString(args, "instance_id", ""),
		"raw_text":    argString(args, "raw_text", ""),
		"direction":   argString(args, "direction", "both"),
	}
	res, err := c.do(ctx, "POST", "/graph/query", nil, body)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func toolListScripts(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	res, err := c.do(ctx, "GET", "/scripts", nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func makeDangerHandler(c *cmdbClient) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		scriptID := argString(args, "script_id", "")
		if scriptID == "" {
			return errResult(fmt.Errorf("缺少 script_id 参数")), nil
		}
		confirm := argBool(args, "confirm", false)
		body := map[string]any{"script_id": scriptID, "params": argMap(args, "params")}
		if !confirm {
			c.audit("run_script", "status=preview script="+scriptID)
			return jsonResult(map[string]any{
				"status":  "preview",
				"message": "脚本执行预览：尚未执行。确认无误后以 confirm=true 再次调用。",
				"body":    body,
			}), nil
		}
		res, err := c.do(ctx, "POST", "/scripts/run", nil, body)
		if err != nil {
			c.audit("run_script", "status=error err="+err.Error())
			return errResult(err), nil
		}
		out := c.normalizeResult(res)
		c.audit("run_script", "status=executed script="+scriptID)
		return textResult(out), nil
	}
}
