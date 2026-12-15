package main

// 审批流（模型变更审批）工具。
// 后端契约来源（cmdb-server/handlers/）：handlers_approval.go。
//   GET    /model-approvals            列表
//   POST   /model-approvals            创建审批单（body: instance_id/model_definition_id/change_type/data/approver_id）
//   GET    /model-approvals/{id}       详情
//   POST   /model-approvals/{id}/approve  审批（body: approved + comment；approved=false 为驳回）
//   POST   /model-approvals/batch-delete 批量删除
// 审批通过/驳回是「执行变更」的关键动作，走 DANGER + WRITES 双重门控。

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func listModelApprovals(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	if v := argString(args, "status", ""); v != "" {
		q.Set("status", v)
	}
	if v := argString(args, "instance_id", ""); v != "" {
		q.Set("instance_id", v)
	}
	addIntQuery(q, args, "page", "page")
	addIntQuery(q, args, "page_size", "page_size")
	return getWithQuery(ctx, c, "/model-approvals", q)
}

func getModelApproval(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/model-approvals/"+url.PathEscape(id), nil)
}

func createModelApproval(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	instanceID := argString(args, "instance_id", "")
	if instanceID == "" {
		return "", fmt.Errorf("缺少 instance_id 参数（要变更的实例 ID）")
	}
	changeType := argString(args, "change_type", "")
	if changeType == "" {
		return "", fmt.Errorf("缺少 change_type 参数（create/update/delete）")
	}
	body := passthroughBody(args, "confirm")
	if body["instance_id"] == nil {
		body["instance_id"] = instanceID
	}
	if body["change_type"] == nil {
		body["change_type"] = changeType
	}
	return previewOrExecuteStr(ctx, c, "create_model_approval", http.MethodPost, "/model-approvals", body, args)
}

// approveModelApproval 审批通过/驳回。approved=true 时后端真正应用变更，
// 属高危动作：受 DANGER + WRITES 双重门控，默认预览。
func approveModelApproval(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	approved := argBool(args, "approved", false)
	comment := argString(args, "comment", "")
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":  "preview",
			"message": fmt.Sprintf("将%s该审批单（approved=%v）。确认无误后以 confirm=true 再次调用。", approvalWord(approved), approved),
			"method":  http.MethodPost,
			"path":    "/model-approvals/" + url.PathEscape(id) + "/approve",
			"body":    map[string]any{"approved": approved, "comment": comment},
		}), nil
	}
	body := map[string]any{"approved": approved, "comment": comment}
	res, err := c.do(ctx, http.MethodPost, "/model-approvals/"+url.PathEscape(id)+"/approve", nil, body)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func approvalWord(approved bool) string {
	if approved {
		return "通过"
	}
	return "驳回"
}

// registerApprovalTools 注册审批流工具。审批动作（approve）归 DANGER 层。
func registerApprovalTools(s *server.MCPServer, c *cmdbClient, cfg Config) []string {
	readOnly := []toolEntry{
		{
			tool: mcp.NewTool("list_model_approvals",
				mcp.WithDescription("分页列出模型变更审批单，可按 status/instance_id 过滤。"),
				mcp.WithString("status", mcp.Description("状态过滤 pending/approved/rejected，可选")),
				mcp.WithString("instance_id", mcp.Description("实例 ID 过滤，可选")),
				mcp.WithString("page", mcp.Description("页码，可选")),
				mcp.WithString("page_size", mcp.Description("每页条数，可选")),
			),
			handler: readHandler(c, listModelApprovals),
		},
		{
			tool: mcp.NewTool("get_model_approval",
				mcp.WithDescription("按 ID 获取审批单详情。"),
				mcp.WithString("id", mcp.Description("审批单 ID"), mcp.Required()),
			),
			handler: readHandler(c, getModelApproval),
		},
	}
	names := addTools(s, readOnly)
	if cfg.AllowWrites {
		names = append(names, addTools(s, []toolEntry{
			{
				tool: mcp.NewTool("create_model_approval",
					mcp.WithDescription("为模型实例的创建/更新/删除创建审批单。默认预览，confirm=true 才创建。"),
					mcp.WithString("instance_id", mcp.Description("实例 ID"), mcp.Required()),
					mcp.WithString("change_type", mcp.Description("变更类型 create/update/delete"), mcp.Required()),
					mcp.WithString("approver_id", mcp.Description("审批人用户 ID，可选")),
					mcp.WithObject("data", mcp.Description("变更内容 JSON，可选")),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, createModelApproval),
			},
		})...)
	}
	if cfg.AllowDanger && cfg.AllowWrites {
		names = append(names, addTools(s, []toolEntry{
			{
				tool: mcp.NewTool("approve_model_approval",
					mcp.WithDescription("审批通过（approved=true 时后端真正应用变更）或驳回（approved=false）。高危：默认预览，confirm=true 才执行。需 CMDB_ALLOW_DANGER=1。"),
					mcp.WithString("id", mcp.Description("审批单 ID"), mcp.Required()),
					mcp.WithBoolean("approved", mcp.Description("true=通过（应用变更），false=驳回"), mcp.Required()),
					mcp.WithString("comment", mcp.Description("审批意见，可选")),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, approveModelApproval),
			},
		})...)
	}
	return names
}

// registerApprovalWriteTools 审批流写工具入口（WRITES 门控，调用方已判）。
func registerApprovalWriteTools(s *server.MCPServer, c *cmdbClient) []string {
	return registerApprovalTools(s, c, Config{AllowWrites: true})
}

// registerApprovalDangerTools 审批通过/驳回工具入口（DANGER+WRITES 门控，调用方已判）。
func registerApprovalDangerTools(s *server.MCPServer, c *cmdbClient) []string {
	return registerApprovalTools(s, c, Config{AllowWrites: true, AllowDanger: true})
}
