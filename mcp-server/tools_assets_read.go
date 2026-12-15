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

// 只读工具补充：IDC 资产、主机、图谱、拓扑、通知配置、数据校验、任务相关的查询面。
// 这些接口全部是后端已有 GET 端点，不改动后端。

func registerExtendedReadTools(s *server.MCPServer, c *cmdbClient) []string {
	entries := []toolEntry{
		{
			tool: mcp.NewTool("list_datacenters",
				mcp.WithDescription("列出所有机房（数据中心）。"),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				return getWithQuery(ctx, c, "/graph/idc/datacenters", nil)
			}),
		},
		{
			tool: mcp.NewTool("list_racks",
				mcp.WithDescription("列出机柜，可按机房过滤。"),
				mcp.WithString("datacenter_id", mcp.Description("机房 ID，可选")),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				q := url.Values{}
				if id := strings.TrimSpace(argString(args, "datacenter_id", "")); id != "" {
					q.Set("datacenter_id", id)
				}
				return getWithQuery(ctx, c, "/graph/idc/racks", q)
			}),
		},
		{
			tool: mcp.NewTool("list_machines",
				mcp.WithDescription("列出机柜中的设备，可按机柜/机房过滤。"),
				mcp.WithString("rack_id", mcp.Description("机柜 ID，可选")),
				mcp.WithString("datacenter_id", mcp.Description("机房 ID，可选")),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				q := url.Values{}
				for _, k := range []string{"rack_id", "datacenter_id"} {
					if v := strings.TrimSpace(argString(args, k, "")); v != "" {
						q.Set(k, v)
					}
				}
				return getWithQuery(ctx, c, "/graph/idc/machines", q)
			}),
		},
		{
			tool: mcp.NewTool("list_hosts",
				mcp.WithDescription("分页列出 SSH 主机，可按 IP 或主机类型过滤。返回不含密码/私钥。"),
				mcp.WithNumber("page", mcp.Description("页码，从 1 开始")),
				mcp.WithNumber("per_page", mcp.Description("每页条数，默认 20")),
				mcp.WithString("ip", mcp.Description("按 IP 精确过滤，可选")),
				mcp.WithString("host_type", mcp.Description("按主机类型过滤，可选")),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				q := url.Values{}
				addIntQuery(q, args, "page", "page")
				addIntQuery(q, args, "per_page", "per_page")
				for _, k := range []string{"ip", "host_type"} {
					if v := strings.TrimSpace(argString(args, k, "")); v != "" {
						q.Set(k, v)
					}
				}
				return getWithQuery(ctx, c, "/hosts", q)
			}),
		},
		{
			tool: mcp.NewTool("get_host",
				mcp.WithDescription("按 ID 获取单台主机详情（不含凭据）。"),
				mcp.WithString("id", mcp.Description("主机 ID"), mcp.Required()),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				id := strings.TrimSpace(argString(args, "id", ""))
				if id == "" {
					return "", fmt.Errorf("缺少 id 参数")
				}
				return getWithQuery(ctx, c, "/hosts/"+url.PathEscape(id), nil)
			}),
		},
		{
			tool: mcp.NewTool("list_graphs",
				mcp.WithDescription("列出关系图谱配置（AI Graph）。"),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				return getWithQuery(ctx, c, "/graphs", nil)
			}),
		},
		{
			tool: mcp.NewTool("get_graph",
				mcp.WithDescription("按 ID 获取关系图谱配置详情。"),
				mcp.WithString("id", mcp.Description("图谱 ID"), mcp.Required()),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				id := strings.TrimSpace(argString(args, "id", ""))
				if id == "" {
					return "", fmt.Errorf("缺少 id 参数")
				}
				return getWithQuery(ctx, c, "/graphs/"+url.PathEscape(id), nil)
			}),
		},
		{
			tool: mcp.NewTool("list_topologies",
				mcp.WithDescription("列出某个实例的拓扑画布。"),
				mcp.WithString("instance_id", mcp.Description("实例 ID，必填"), mcp.Required()),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				id := strings.TrimSpace(argString(args, "instance_id", ""))
				if id == "" {
					return "", fmt.Errorf("缺少 instance_id 参数")
				}
				q := url.Values{}
				q.Set("instance_id", id)
				return getWithQuery(ctx, c, "/model-topologies", q)
			}),
		},
		{
			tool: mcp.NewTool("get_topology",
				mcp.WithDescription("按 ID 获取拓扑画布详情。"),
				mcp.WithString("id", mcp.Description("拓扑 ID"), mcp.Required()),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				id := strings.TrimSpace(argString(args, "id", ""))
				if id == "" {
					return "", fmt.Errorf("缺少 id 参数")
				}
				return getWithQuery(ctx, c, "/model-topologies/"+url.PathEscape(id), nil)
			}),
		},
		{
			tool: mcp.NewTool("list_notification_configs",
				mcp.WithDescription("列出通知配置。"),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				return getWithQuery(ctx, c, "/notification-configs", nil)
			}),
		},
		{
			tool: mcp.NewTool("get_notification_config",
				mcp.WithDescription("按 ID 获取通知配置详情。"),
				mcp.WithString("id", mcp.Description("配置 ID"), mcp.Required()),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				id := strings.TrimSpace(argString(args, "id", ""))
				if id == "" {
					return "", fmt.Errorf("缺少 id 参数")
				}
				return getWithQuery(ctx, c, "/notification-configs/"+url.PathEscape(id), nil)
			}),
		},
		{
			tool: mcp.NewTool("test_notification_config",
				mcp.WithDescription("发送测试通知验证配置是否可用。高危写操作由后端实际投递：默认预览，confirm=true 才执行。"),
				mcp.WithString("config_type", mcp.Description("配置类型，可选")),
				mcp.WithObject("config", mcp.Description("临时配置对象，可选")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeBodyWriteHandler(c, "test_notification_config", "POST", "/notification-configs/test", ""),
		},
		{
			tool: mcp.NewTool("list_data_validity_rules",
				mcp.WithDescription("分页列出数据校验规则。"),
				mcp.WithNumber("page", mcp.Description("页码，从 1 开始")),
				mcp.WithNumber("per_page", mcp.Description("每页条数，默认 20")),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				q := url.Values{}
				addIntQuery(q, args, "page", "page")
				addIntQuery(q, args, "per_page", "per_page")
				return getWithQuery(ctx, c, "/data-validity/rules", q)
			}),
		},
		{
			tool: mcp.NewTool("get_data_validity_rule",
				mcp.WithDescription("按 ID 获取数据校验规则详情。"),
				mcp.WithString("id", mcp.Description("规则 ID"), mcp.Required()),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				id := strings.TrimSpace(argString(args, "id", ""))
				if id == "" {
					return "", fmt.Errorf("缺少 id 参数")
				}
				return getWithQuery(ctx, c, "/data-validity/rules/"+url.PathEscape(id), nil)
			}),
		},
		{
			tool: mcp.NewTool("list_data_validity_results",
				mcp.WithDescription("分页列出数据校验结果。"),
				mcp.WithNumber("page", mcp.Description("页码，从 1 开始")),
				mcp.WithNumber("per_page", mcp.Description("每页条数，默认 20")),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				q := url.Values{}
				addIntQuery(q, args, "page", "page")
				addIntQuery(q, args, "per_page", "per_page")
				return getWithQuery(ctx, c, "/data-validity/results", q)
			}),
		},
		{
			tool: mcp.NewTool("get_scheduler_info",
				mcp.WithDescription("查看调度器运行信息（Redis 连接、任务同步状态等）。"),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				return getWithQuery(ctx, c, "/scheduler/info", nil)
			}),
		},
	}

	entries = append(entries,
		toolEntry{
			tool: mcp.NewTool("list_model_instances_meta",
				mcp.WithDescription("列出可查询实例的模型定义（轻量元数据），用于快速发现模型。"),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				return getWithQuery(ctx, c, "/model-instances/meta/model-definitions", nil)
			}),
		},
		toolEntry{
			tool: mcp.NewTool("list_inverse_relation_fields",
				mcp.WithDescription("查询某实例的反向关系汇总（哪些字段/实例指向了它）。"),
				mcp.WithString("instance_id", mcp.Description("实例 ID"), mcp.Required()),
				readOnlyAnn,
			),
			handler: readHandler(c, func(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
				id := strings.TrimSpace(argString(args, "instance_id", ""))
				if id == "" {
					return "", fmt.Errorf("缺少 instance_id 参数")
				}
				return getWithQuery(ctx, c, "/model-instances/"+url.PathEscape(id)+"/inverse-relations", nil)
			}),
		},
	)
	return addTools(s, entries)
}

var _ = json.Marshal
