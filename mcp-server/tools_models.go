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

// 模型定义工具。后端整行保存（PUT /models/{id}），故更新采用“读当前 → 覆盖”的合并策略。
// 后端契约：cmdb-server/handlers/handlers_settings.go（createSingleModelSetting / UpdateModelSetting）。

// registerModelReadTools 注册额外的模型读工具（get_model 已存在于 tools.go）。
func registerModelReadTools(s *server.MCPServer, c *cmdbClient) []string {
	return addTools(s, []toolEntry{
		{
			tool: mcp.NewTool("list_model_relation_options",
				mcp.WithDescription("列出关系字段可选的关联模型/实例，用于给实例填写关系字段前做准备。"),
				mcp.WithString("model_definition_id", mcp.Description("模型定义 ID，可选")),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				q := url.Values{}
				if id := strings.TrimSpace(argString(args, "model_definition_id", "")); id != "" {
					q.Set("model_definition_id", id)
				}
				return getWithQuery(ctx, c, "/model-instances/meta/relation-options", q)
			}),
		},
		{
			tool: mcp.NewTool("get_model_alerts",
				mcp.WithDescription("检查模型实例的空值/字段告警情况。"),
				mcp.WithString("model_id", mcp.Description("模型 ID，可选；不传则检查全部模型")),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				q := url.Values{}
				if id := strings.TrimSpace(argString(args, "model_id", "")); id != "" {
					q.Set("model_id", id)
				}
				return getWithQuery(ctx, c, "/model-instances/alerts", q)
			}),
		},
	})
}

func registerModelWriteTools(s *server.MCPServer, c *cmdbClient) []string {
	return addTools(s, []toolEntry{
		{
			tool: mcp.NewTool("create_model",
				mcp.WithDescription("新建模型定义（可同时携带 fields 字段定义与 relations 关系）。写操作：默认预览，confirm=true 才提交。"),
				mcp.WithString("model_id", mcp.Description("模型标识（英文/数字），可选，后端可自动生成")),
				mcp.WithString("name", mcp.Description("模型名称，必填")),
				mcp.WithString("description", mcp.Description("模型描述")),
				mcp.WithString("category", mcp.Description("分类")),
				mcp.WithString("category_l1", mcp.Description("一级分类")),
				mcp.WithString("category_l3", mcp.Description("三级分类")),
				mcp.WithBoolean("approval_enabled", mcp.Description("是否启用变更审批")),
				mcp.WithArray("approver_ids", mcp.Description("审批人 ID 数组"), mcp.Items(map[string]any{"type": "string"})),
				mcp.WithArray("fields", mcp.Description("字段定义数组，形如 [{\"field_id\":\"ip\",\"name\":\"IP\",\"type\":\"text\"}]"), mcp.Items(map[string]any{"type": "object"})),
				mcp.WithArray("relations", mcp.Description("关系定义数组"), mcp.Items(map[string]any{"type": "object"})),
				mcp.WithBoolean("is_hidden", mcp.Description("是否在导航中隐藏")),
				mcp.WithString("derived_rule", mcp.Description("派生规则表达式，可选")),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象，会合并进请求体")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeModelCreateHandler(c),
		},
		{
			tool: mcp.NewTool("update_model",
				mcp.WithDescription("更新模型定义。后端整行保存，工具会先读取当前模型再覆盖本次传入字段。写操作：默认预览，confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("模型定义 ID"), mcp.Required()),
				mcp.WithString("model_id", mcp.Description("模型标识")),
				mcp.WithString("name", mcp.Description("模型名称")),
				mcp.WithString("description", mcp.Description("模型描述")),
				mcp.WithString("category", mcp.Description("分类")),
				mcp.WithString("category_l1", mcp.Description("一级分类")),
				mcp.WithString("category_l3", mcp.Description("三级分类")),
				mcp.WithBoolean("approval_enabled", mcp.Description("是否启用变更审批")),
				mcp.WithArray("approver_ids", mcp.Description("审批人 ID 数组"), mcp.Items(map[string]any{"type": "string"})),
				mcp.WithArray("fields", mcp.Description("字段定义数组"), mcp.Items(map[string]any{"type": "object"})),
				mcp.WithArray("relations", mcp.Description("关系定义数组"), mcp.Items(map[string]any{"type": "object"})),
				mcp.WithBoolean("is_hidden", mcp.Description("是否在导航中隐藏")),
				mcp.WithString("derived_rule", mcp.Description("派生规则表达式")),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象，会合并进请求体")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeMergedUpdateHandler(c, "update_model", "/models/{id}", fetchByID("/models/{id}")),
		},
		{
			tool: mcp.NewTool("delete_model",
				mcp.WithDescription("删除模型定义（后端会同时处置其字段/关系与实例）。高危写操作：默认预览当前模型；确认时必须 confirm=true 且回传模型真实名称 name。"),
				mcp.WithString("id", mcp.Description("模型定义 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("模型真实名称，仅确认删除时必填")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeDeleteHandler(c, "delete_model", "/models/{id}", "name", fetchByID("/models/{id}")),
		},
		{
			tool: mcp.NewTool("copy_model",
				mcp.WithDescription("以已有模型为模板复制出一个新模型。写操作：默认预览，confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("源模型定义 ID"), mcp.Required()),
				mcp.WithString("model_id", mcp.Description("新模型标识，可选")),
				mcp.WithString("name", mcp.Description("新模型名称，必填")),
				mcp.WithString("description", mcp.Description("新模型描述")),
				mcp.WithString("category", mcp.Description("新模型分类")),
				mcp.WithString("category_l1", mcp.Description("新模型一级分类")),
				mcp.WithBoolean("approval_enabled", mcp.Description("新模型是否启用审批")),
				mcp.WithArray("approver_ids", mcp.Description("新模型审批人 ID 数组"), mcp.Items(map[string]any{"type": "string"})),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeBodyWriteHandler(c, "copy_model", http.MethodPost, "/models/{id}/copy", "id"),
		},
	})
}

func makeModelCreateHandler(c *cmdbClient) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	inner := makeBodyWriteHandler(c, "create_model", http.MethodPost, "/models", "")
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		if strings.TrimSpace(argString(args, "name", "")) == "" {
			return errResult(fmt.Errorf("name 为必填")), nil
		}
		return inner(ctx, request)
	}
}
