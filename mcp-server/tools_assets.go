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

// 核心资产 / 配置工具的增删改。只读部分（list_*）已在 tools.go 与 tools_assets_read.go。
// 后端契约：
//   IDC:     handlers/handlers_idc.go，前缀 /graph/idc
//   主机:    handlers/handlers_hosts.go，/hosts
//   图谱:    /graphs；拓扑: /model-topologies
//   通知:    /notification-configs；数据校验: /data-validity/rules

func registerAssetWriteTools(s *server.MCPServer, c *cmdbClient) []string {
	return addTools(s, append(append(append(append(
		idcWriteTools(c),
		hostWriteTools(c)...),
		graphWriteTools(c)...),
		notificationWriteTools(c)...),
		dataValidityWriteTools(c)...))
}

// ---------- IDC：机房 / 机柜 / 机器 ----------

func idcWriteTools(c *cmdbClient) []toolEntry {
	dcList := "/graph/idc/datacenters"
	rackList := "/graph/idc/racks"
	machineList := "/graph/idc/machines"
	return []toolEntry{
		{
			tool: mcp.NewTool("create_datacenter",
				mcp.WithDescription("新建机房（数据中心）。写操作：默认预览，confirm=true 才提交。"),
				mcp.WithString("name", mcp.Description("机房名称，必填且全站唯一"), mcp.Required()),
				mcp.WithString("room_number", mcp.Description("机房编号")),
				mcp.WithString("address", mcp.Description("地址")),
				mcp.WithString("remark", mcp.Description("备注")),
				mcp.WithString("duty_phone", mcp.Description("值班电话")),
				mcp.WithString("region", mcp.Description("地域")),
				mcp.WithString("building", mcp.Description("楼栋")),
				mcp.WithObject("custom_fields", mcp.Description("自定义字段对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeBodyWriteHandler(c, "create_datacenter", http.MethodPost, dcList, ""),
		},
		{
			tool: mcp.NewTool("update_datacenter",
				mcp.WithDescription("更新机房。后端整行覆盖，工具会先读当前机房再合并本次字段。默认预览，confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("机房 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("机房名称")),
				mcp.WithString("room_number", mcp.Description("机房编号")),
				mcp.WithString("address", mcp.Description("地址")),
				mcp.WithString("remark", mcp.Description("备注")),
				mcp.WithString("duty_phone", mcp.Description("值班电话")),
				mcp.WithString("region", mcp.Description("地域")),
				mcp.WithString("building", mcp.Description("楼栋")),
				mcp.WithObject("custom_fields", mcp.Description("自定义字段对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeMergedUpdateHandler(c, "update_datacenter", dcList+"/{id}", fetchFromList(dcList)),
		},
		{
			tool: mcp.NewTool("delete_datacenter",
				mcp.WithDescription("删除机房。高危写操作：默认预览；确认时必须 confirm=true 且回传机房真实名称 name。"),
				mcp.WithString("id", mcp.Description("机房 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("机房真实名称，仅确认删除时必填")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeDeleteHandler(c, "delete_datacenter", dcList+"/{id}", "name", fetchFromList(dcList)),
		},
		{
			tool: mcp.NewTool("create_rack",
				mcp.WithDescription("新建机柜。写操作：默认预览，confirm=true 才提交。"),
				mcp.WithString("name", mcp.Description("机柜名称，必填且全站唯一"), mcp.Required()),
				mcp.WithString("status", mcp.Description("状态")),
				mcp.WithNumber("rack_u_count", mcp.Description("机柜 U 数，默认 42")),
				mcp.WithString("remark", mcp.Description("备注")),
				mcp.WithString("rack_number", mcp.Description("机柜编号")),
				mcp.WithNumber("available_u", mcp.Description("可用 U 数，默认 42")),
				mcp.WithString("rack_type", mcp.Description("机柜类型")),
				mcp.WithString("idc_name", mcp.Description("所属机房名称")),
				mcp.WithObject("custom_fields", mcp.Description("自定义字段对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeBodyWriteHandler(c, "create_rack", http.MethodPost, rackList, ""),
		},
		{
			tool: mcp.NewTool("update_rack",
				mcp.WithDescription("更新机柜。后端整行覆盖，工具会先读当前机柜再合并本次字段。默认预览，confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("机柜 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("机柜名称")),
				mcp.WithString("status", mcp.Description("状态")),
				mcp.WithNumber("rack_u_count", mcp.Description("机柜 U 数")),
				mcp.WithString("remark", mcp.Description("备注")),
				mcp.WithString("rack_number", mcp.Description("机柜编号")),
				mcp.WithNumber("available_u", mcp.Description("可用 U 数")),
				mcp.WithString("rack_type", mcp.Description("机柜类型")),
				mcp.WithString("idc_name", mcp.Description("所属机房名称")),
				mcp.WithObject("custom_fields", mcp.Description("自定义字段对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeMergedUpdateHandler(c, "update_rack", rackList+"/{id}", fetchFromList(rackList)),
		},
		{
			tool: mcp.NewTool("delete_rack",
				mcp.WithDescription("删除机柜。高危写操作：默认预览；确认时必须 confirm=true 且回传机柜真实名称 name。"),
				mcp.WithString("id", mcp.Description("机柜 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("机柜真实名称，仅确认删除时必填")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeDeleteHandler(c, "delete_rack", rackList+"/{id}", "name", fetchFromList(rackList)),
		},
		{
			tool: mcp.NewTool("create_machine",
				mcp.WithDescription("新建设备（机器）。写操作：默认预览，confirm=true 才提交。serial_number+asset_number 重复时后端按 upsert 更新。"),
				mcp.WithString("name", mcp.Description("设备名称，必填"), mcp.Required()),
				mcp.WithString("server_type", mcp.Description("服务器类型")),
				mcp.WithString("region", mcp.Description("地域")),
				mcp.WithString("environment", mcp.Description("环境")),
				mcp.WithString("status", mcp.Description("状态")),
				mcp.WithString("management_ip", mcp.Description("管理 IP")),
				mcp.WithString("out_of_band_ip", mcp.Description("带外 IP")),
				mcp.WithString("brand", mcp.Description("品牌")),
				mcp.WithString("server_model", mcp.Description("型号")),
				mcp.WithString("os_version", mcp.Description("操作系统")),
				mcp.WithString("serial_number", mcp.Description("序列号")),
				mcp.WithString("asset_number", mcp.Description("资产编号")),
				mcp.WithString("rack_name", mcp.Description("机柜名称")),
				mcp.WithNumber("start_u_position", mcp.Description("起始 U 位")),
				mcp.WithNumber("occupied_u_count", mcp.Description("占用 U 数")),
				mcp.WithString("responsible_person", mcp.Description("负责人")),
				mcp.WithString("custom_fields", mcp.Description("自定义字段 JSON 字符串")),
				mcp.WithObject("payload", mcp.Description("其余设备字段（CPU/内存等）的补充对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeBodyWriteHandler(c, "create_machine", http.MethodPost, machineList, ""),
		},
		{
			tool: mcp.NewTool("update_machine",
				mcp.WithDescription("更新设备（机器）。先读当前记录再合并本次字段，按名称匹配。默认预览，confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("设备记录 ID，必填"), mcp.Required()),
				mcp.WithObject("fields", mcp.Description("要更新的字段对象，形如 {\"status\":\"运行中\"}"), mcp.Required()),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeMergedUpdateHandler(c, "update_machine", machineList+"/{id}", fetchFromList(machineList)),
		},
		{
			tool: mcp.NewTool("delete_machine",
				mcp.WithDescription("删除设备（机器）。高危写操作：默认预览；确认时必须 confirm=true 且回传设备真实名称 name。"),
				mcp.WithString("id", mcp.Description("设备记录 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("设备真实名称，仅确认删除时必填")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeDeleteHandler(c, "delete_machine", machineList+"/{id}", "name", fetchFromList(machineList)),
		},
	}
}

// ---------- 主机 ----------

func hostWriteTools(c *cmdbClient) []toolEntry {
	return []toolEntry{
		{
			tool: mcp.NewTool("create_host",
				mcp.WithDescription("新建 SSH 主机。写操作：默认预览（密码遮蔽），confirm=true 才提交。"),
				mcp.WithString("name", mcp.Description("主机名称，必填"), mcp.Required()),
				mcp.WithString("ip_address", mcp.Description("IP 地址，必填"), mcp.Required()),
				mcp.WithString("username", mcp.Description("登录用户名，必填"), mcp.Required()),
				mcp.WithString("host_type", mcp.Description("主机类型，默认 linux")),
				mcp.WithNumber("port", mcp.Description("SSH 端口，默认 22")),
				mcp.WithString("auth_type", mcp.Description("认证方式：password/key，默认 password")),
				mcp.WithString("password", mcp.Description("密码（auth_type=password 时使用）")),
				mcp.WithString("private_key", mcp.Description("私钥内容（auth_type=key 时使用）")),
				mcp.WithString("key_passphrase", mcp.Description("私钥口令")),
				mcp.WithString("tags", mcp.Description("标签")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象")),
				writeAnn,
			),
			handler: makeSecretAwareWriteHandler(c, "create_host", http.MethodPost, "/hosts", ""),
		},
		{
			tool: mcp.NewTool("update_host",
				mcp.WithDescription("更新 SSH 主机。密码/私钥留空表示保持原值。默认预览（凭据遮蔽），confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("主机 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("主机名称")),
				mcp.WithString("host_type", mcp.Description("主机类型")),
				mcp.WithString("ip_address", mcp.Description("IP 地址")),
				mcp.WithNumber("port", mcp.Description("SSH 端口")),
				mcp.WithString("username", mcp.Description("登录用户名")),
				mcp.WithString("auth_type", mcp.Description("认证方式")),
				mcp.WithString("password", mcp.Description("新密码，留空保持原密码")),
				mcp.WithString("private_key", mcp.Description("新私钥，留空保持原私钥")),
				mcp.WithString("key_passphrase", mcp.Description("私钥口令")),
				mcp.WithString("tags", mcp.Description("标签")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象")),
				writeAnn,
			),
			handler: makeSecretAwareWriteHandler(c, "update_host", http.MethodPut, "/hosts/{id}", "id"),
		},
		{
			tool: mcp.NewTool("delete_host",
				mcp.WithDescription("删除 SSH 主机。高危写操作：默认预览；确认时必须 confirm=true 且回传主机真实名称 name。"),
				mcp.WithString("id", mcp.Description("主机 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("主机真实名称，仅确认删除时必填")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeDeleteHandler(c, "delete_host", "/hosts/{id}", "name", fetchByID("/hosts/{id}")),
		},
	}
}

// makeSecretAwareWriteHandler 与 makeBodyWriteHandler 相同，但预览阶段遮蔽 password/private_key。
func makeSecretAwareWriteHandler(c *cmdbClient, toolName, method, path, idArg string) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	inner := makeBodyWriteHandler(c, toolName, method, path, idArg)
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		if argBool(args, "confirm", false) {
			return inner(ctx, request)
		}
		realPath := path
		exclude := []string{"confirm", "payload"}
		if strings.Contains(path, "{id}") {
			id := strings.TrimSpace(argString(args, idArg, ""))
			if id == "" {
				return errResult(fmt.Errorf("缺少 %s 参数", idArg)), nil
			}
			realPath = strings.Replace(path, "{id}", url.PathEscape(id), 1)
			exclude = append(exclude, idArg)
		}
		body := passthroughBody(args, exclude...)
		mergePayload(body, args)
		return previewOrExecute(ctx, c, toolName, method, realPath, maskSecrets(body), args)
	}
}

// ---------- 图谱 / 拓扑 ----------

func graphWriteTools(c *cmdbClient) []toolEntry {
	return []toolEntry{
		{
			tool: mcp.NewTool("create_graph",
				mcp.WithDescription("新建关系图谱（AI Graph）。写操作：默认预览，confirm=true 才提交。"),
				mcp.WithString("name", mcp.Description("图谱名称，必填"), mcp.Required()),
				mcp.WithString("description", mcp.Description("图谱描述")),
				mcp.WithArray("nodes", mcp.Description("图谱节点数组"), mcp.Items(map[string]any{"type": "object"})),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeBodyWriteHandler(c, "create_graph", http.MethodPost, "/graphs", ""),
		},
		{
			tool: mcp.NewTool("update_graph",
				mcp.WithDescription("更新关系图谱。后端整行覆盖，工具会先读当前图谱再合并。默认预览，confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("图谱 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("图谱名称")),
				mcp.WithString("description", mcp.Description("图谱描述")),
				mcp.WithArray("nodes", mcp.Description("图谱节点数组"), mcp.Items(map[string]any{"type": "object"})),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeMergedUpdateHandler(c, "update_graph", "/graphs/{id}", fetchByID("/graphs/{id}")),
		},
		{
			tool: mcp.NewTool("delete_graph",
				mcp.WithDescription("删除关系图谱。高危写操作：默认预览；确认时必须 confirm=true 且回传图谱真实名称 name。"),
				mcp.WithString("id", mcp.Description("图谱 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("图谱真实名称，仅确认删除时必填")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeDeleteHandler(c, "delete_graph", "/graphs/{id}", "name", fetchByID("/graphs/{id}")),
		},
		{
			tool: mcp.NewTool("create_topology",
				mcp.WithDescription("为某个实例新建拓扑画布。写操作：默认预览，confirm=true 才提交。"),
				mcp.WithString("instance_id", mcp.Description("实例 ID，必填"), mcp.Required()),
				mcp.WithString("name", mcp.Description("拓扑名称，必填"), mcp.Required()),
				mcp.WithArray("nodes", mcp.Description("节点数组"), mcp.Items(map[string]any{"type": "object"})),
				mcp.WithArray("edges", mcp.Description("连线数组"), mcp.Items(map[string]any{"type": "object"})),
				mcp.WithObject("canvas_offset", mcp.Description("画布偏移 {\"x\":0,\"y\":0}")),
				mcp.WithNumber("canvas_scale", mcp.Description("画布缩放，默认 1.0")),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeBodyWriteHandler(c, "create_topology", http.MethodPost, "/model-topologies", ""),
		},
		{
			tool: mcp.NewTool("update_topology",
				mcp.WithDescription("更新拓扑画布。工具会先读当前拓扑再合并本次字段。默认预览，confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("拓扑 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("拓扑名称")),
				mcp.WithArray("nodes", mcp.Description("节点数组"), mcp.Items(map[string]any{"type": "object"})),
				mcp.WithArray("edges", mcp.Description("连线数组"), mcp.Items(map[string]any{"type": "object"})),
				mcp.WithObject("canvas_offset", mcp.Description("画布偏移")),
				mcp.WithNumber("canvas_scale", mcp.Description("画布缩放")),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeMergedUpdateHandler(c, "update_topology", "/model-topologies/{id}", fetchByID("/model-topologies/{id}")),
		},
		{
			tool: mcp.NewTool("delete_topology",
				mcp.WithDescription("删除拓扑画布。高危写操作：默认预览；确认时必须 confirm=true 且回传拓扑真实名称 name。"),
				mcp.WithString("id", mcp.Description("拓扑 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("拓扑真实名称，仅确认删除时必填")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeDeleteHandler(c, "delete_topology", "/model-topologies/{id}", "name", fetchByID("/model-topologies/{id}")),
		},
	}
}

// ---------- 通知配置 ----------

func notificationWriteTools(c *cmdbClient) []toolEntry {
	return []toolEntry{
		{
			tool: mcp.NewTool("create_notification_config",
				mcp.WithDescription("新建通知配置（同 config_type 已存在时后端会改为更新）。写操作：默认预览，confirm=true 才提交。"),
				mcp.WithString("config_type", mcp.Description("配置类型，必填"), mcp.Required()),
				mcp.WithString("name", mcp.Description("配置名称，默认同 config_type")),
				mcp.WithBoolean("enabled", mcp.Description("是否启用，默认 false")),
				mcp.WithObject("config", mcp.Description("通知渠道配置对象")),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeBodyWriteHandler(c, "create_notification_config", http.MethodPost, "/notification-configs", ""),
		},
		{
			tool: mcp.NewTool("update_notification_config",
				mcp.WithDescription("更新通知配置（只传 name/enabled/config，后端自行合并）。默认预览，confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("配置 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("配置名称")),
				mcp.WithBoolean("enabled", mcp.Description("是否启用")),
				mcp.WithObject("config", mcp.Description("通知渠道配置对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeBodyWriteHandler(c, "update_notification_config", http.MethodPut, "/notification-configs/{id}", "id"),
		},
		{
			tool: mcp.NewTool("delete_notification_config",
				mcp.WithDescription("删除通知配置。高危写操作：默认预览；确认时必须 confirm=true 且回传配置真实名称 name。"),
				mcp.WithString("id", mcp.Description("配置 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("配置真实名称，仅确认删除时必填")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeDeleteHandler(c, "delete_notification_config", "/notification-configs/{id}", "name", fetchByID("/notification-configs/{id}")),
		},
	}
}

// ---------- 数据校验规则 ----------

func dataValidityWriteTools(c *cmdbClient) []toolEntry {
	list := "/data-validity/rules"
	return []toolEntry{
		{
			tool: mcp.NewTool("create_data_validity_rule",
				mcp.WithDescription("新建数据校验规则。写操作：默认预览，confirm=true 才提交。"),
				mcp.WithString("name", mcp.Description("规则名称，必填"), mcp.Required()),
				mcp.WithString("model_id", mcp.Description("模型 ID，必填"), mcp.Required()),
				mcp.WithString("check_field", mcp.Description("检查字段，必填"), mcp.Required()),
				mcp.WithString("model_name", mcp.Description("模型名称")),
				mcp.WithString("validation_type", mcp.Description("校验类型，默认 not_null")),
				mcp.WithObject("validation_config", mcp.Description("校验配置对象")),
				mcp.WithString("cron_expr", mcp.Description("校验周期 cron")),
				mcp.WithNumber("shard_id", mcp.Description("分片 ID，默认 0")),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeRequiredWriteHandler(c, "create_data_validity_rule", http.MethodPost, list, "", "name", "model_id", "check_field"),
		},
		{
			tool: mcp.NewTool("update_data_validity_rule",
				mcp.WithDescription("更新数据校验规则。后端整行覆盖，工具会先读当前规则再合并。默认预览，confirm=true 才执行。"),
				mcp.WithString("id", mcp.Description("规则 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("规则名称")),
				mcp.WithString("model_id", mcp.Description("模型 ID")),
				mcp.WithString("model_name", mcp.Description("模型名称")),
				mcp.WithString("check_field", mcp.Description("检查字段")),
				mcp.WithString("validation_type", mcp.Description("校验类型")),
				mcp.WithObject("validation_config", mcp.Description("校验配置对象")),
				mcp.WithString("cron_expr", mcp.Description("校验周期 cron")),
				mcp.WithNumber("shard_id", mcp.Description("分片 ID")),
				mcp.WithObject("payload", mcp.Description("后端其他字段的补充对象")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeMergedUpdateHandler(c, "update_data_validity_rule", list+"/{id}", fetchByID(list+"/{id}")),
		},
		{
			tool: mcp.NewTool("delete_data_validity_rule",
				mcp.WithDescription("删除数据校验规则。高危写操作：默认预览；确认时必须 confirm=true 且回传规则真实名称 name。"),
				mcp.WithString("id", mcp.Description("规则 ID"), mcp.Required()),
				mcp.WithString("name", mcp.Description("规则真实名称，仅确认删除时必填")),
				mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
				writeAnn,
			),
			handler: makeDeleteHandler(c, "delete_data_validity_rule", list+"/{id}", "name", fetchByID(list+"/{id}")),
		},
	}
}

// makeRequiredWriteHandler 在通用透传写基础上校验必填参数。
func makeRequiredWriteHandler(c *cmdbClient, toolName, method, path, idArg string, required ...string) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	inner := makeBodyWriteHandler(c, toolName, method, path, idArg)
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		for _, k := range required {
			if strings.TrimSpace(argString(args, k, "")) == "" {
				return errResult(fmt.Errorf("缺少 %s 参数", k)), nil
			}
		}
		return inner(ctx, request)
	}
}
