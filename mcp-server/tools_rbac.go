package main

// 用户 / 角色 / 权限（RBAC）工具。
// 后端契约来源（cmdb-server/handlers/）：handlers_users.go、handlers_roles.go、
// handlers_permissions.go。
// 写工具一律「预览 → confirm=true」；创建用户时密码在预览中遮蔽；
// 重置密码、禁用用户属敏感操作，同样走两段式确认。

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// ---------- 用户 ----------

func listUsers(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	if v := argString(args, "q", ""); v != "" {
		q.Set("q", v)
	}
	if v := argString(args, "role_id", ""); v != "" {
		q.Set("role_id", v)
	}
	if v := argString(args, "group_id", ""); v != "" {
		q.Set("group_id", v)
	}
	addIntQuery(q, args, "page", "page")
	addIntQuery(q, args, "page_size", "page_size")
	return getWithQuery(ctx, c, "/users", q)
}

func getUser(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/users/"+url.PathEscape(id), nil)
}

func getUserRoles(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/users/"+url.PathEscape(id)+"/roles", nil)
}

func getUserPermissions(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/users/"+url.PathEscape(id)+"/permissions", nil)
}

func createUser(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	username := argString(args, "username", "")
	if username == "" {
		return "", fmt.Errorf("缺少 username 参数")
	}
	password := argString(args, "password", "")
	if password == "" {
		return "", fmt.Errorf("缺少 password 参数")
	}
	body := passthroughBody(args, "confirm")
	// 预览时遮蔽密码，确认时才带真实密码提交
	if !argBool(args, "confirm", false) {
		if body["password"] != nil {
			body["password"] = "••••••（已设置，确认时提交）"
		}
		c.audit("create_user", "status=preview")
		return jsonResultStr(map[string]any{
			"status":  "preview",
			"message": "预览：尚未创建用户。确认无误后以 confirm=true 再次调用（密码将真实提交）。",
			"method":  http.MethodPost,
			"path":    "/users",
			"body":    body,
		}), nil
	}
	res, err := c.do(ctx, http.MethodPost, "/users", nil, body)
	if err != nil {
		return "", err
	}
	c.audit("create_user", "status=executed")
	return c.normalizeResult(res), nil
}

func updateUser(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	body := passthroughBody(args, "confirm", "id", "payload", "fields")
	mergePayload(body, args)
	if fields := argMap(args, "fields"); fields != nil {
		for k, v := range fields {
			body[k] = v
		}
	}
	if len(body) == 0 {
		return "", fmt.Errorf("没有需要提交的字段")
	}
	return previewOrExecuteStr(ctx, c, "update_user", http.MethodPut,
		"/users/"+url.PathEscape(id), body, args)
}

func disableUser(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":  "preview",
			"message": "将禁用该用户（软删除，登录立即失效）。确认无误后以 confirm=true 再次调用。",
			"method":  http.MethodDelete,
			"path":    "/users/" + url.PathEscape(id),
		}), nil
	}
	res, err := c.do(ctx, http.MethodDelete, "/users/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return "", err
	}
	c.audit("disable_user", "status=executed")
	return c.normalizeResult(res), nil
}

func resetUserPassword(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	newPwd := argString(args, "new_password", "")
	if newPwd == "" {
		return "", fmt.Errorf("缺少 new_password 参数")
	}
	confirmPwd := argString(args, "confirm_password", "")
	if confirmPwd == "" {
		return "", fmt.Errorf("缺少 confirm_password 参数（需与 new_password 一致）")
	}
	if newPwd != confirmPwd {
		return "", fmt.Errorf("两次输入的密码不一致")
	}
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":  "preview",
			"message": "将重置该用户密码。确认无误后以 confirm=true 再次调用（将真实提交新密码）。",
			"method":  http.MethodPut,
			"path":    "/users/" + url.PathEscape(id) + "/password",
		}), nil
	}
	body := map[string]any{"new_password": newPwd, "confirm_password": confirmPwd}
	res, err := c.do(ctx, http.MethodPut, "/users/"+url.PathEscape(id)+"/password", nil, body)
	if err != nil {
		return "", err
	}
	c.audit("reset_user_password", "status=executed")
	return c.normalizeResult(res), nil
}

// ---------- 角色 ----------

func listRoles(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	if v := argString(args, "q", ""); v != "" {
		q.Set("q", v)
	}
	return getWithQuery(ctx, c, "/roles", q)
}

func getRole(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/roles/"+url.PathEscape(id), nil)
}

func getRolePermissions(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/roles/"+url.PathEscape(id)+"/permissions", nil)
}

// ---------- 资源权限 ----------

func listResourcePermissions(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	if v := argString(args, "resource_type", ""); v != "" {
		q.Set("resource_type", v)
	}
	return getWithQuery(ctx, c, "/resource-permissions", q)
}

func getResourcePermission(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/resource-permissions/"+url.PathEscape(id), nil)
}

// ---------- 用户组 ----------

func listUserGroups(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	if v := argString(args, "q", ""); v != "" {
		q.Set("q", v)
	}
	return getWithQuery(ctx, c, "/user-groups", q)
}

func getUserGroup(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/user-groups/"+url.PathEscape(id), nil)
}

func getUserGroupMembers(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/user-groups/"+url.PathEscape(id)+"/members", nil)
}

func getUserGroupRoles(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/user-groups/"+url.PathEscape(id)+"/roles", nil)
}

// ---------- 数据范围 ----------

func listDataScopes(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	if v := argString(args, "scope_type", ""); v != "" {
		q.Set("scope_type", v)
	}
	return getWithQuery(ctx, c, "/data-scopes", q)
}

func getDataScope(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/data-scopes/"+url.PathEscape(id), nil)
}

// ---------- 权限目录 ----------

func listPermissions(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	if v := argString(args, "resource_type", ""); v != "" {
		q.Set("resource_type", v)
	}
	return getWithQuery(ctx, c, "/permissions", q)
}

func getPermission(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/permissions/"+url.PathEscape(id), nil)
}

// ---------- 注册 ----------

func registerRBACTools(s *server.MCPServer, c *cmdbClient, cfg Config) []string {
	readOnly := []toolEntry{
		{
			tool: mcp.NewTool("list_users",
				mcp.WithDescription("分页列出用户，可按关键词/角色/用户组过滤。"),
				mcp.WithString("q", mcp.Description("用户名关键词，可选")),
				mcp.WithString("role_id", mcp.Description("角色 ID 过滤，可选")),
				mcp.WithString("group_id", mcp.Description("用户组 ID 过滤，可选")),
				mcp.WithString("page", mcp.Description("页码，可选")),
				mcp.WithString("page_size", mcp.Description("每页条数，可选")),
			),
			handler: readHandler(c, listUsers),
		},
		{
			tool: mcp.NewTool("get_user",
				mcp.WithDescription("按 ID 获取用户详情。"),
				mcp.WithString("id", mcp.Description("用户 ID"), mcp.Required()),
			),
			handler: readHandler(c, getUser),
		},
		{
			tool: mcp.NewTool("get_user_roles",
				mcp.WithDescription("查询用户拥有的角色。"),
				mcp.WithString("id", mcp.Description("用户 ID"), mcp.Required()),
			),
			handler: readHandler(c, getUserRoles),
		},
		{
			tool: mcp.NewTool("get_user_permissions",
				mcp.WithDescription("查询用户最终生效的权限列表（admin 专属）。"),
				mcp.WithString("id", mcp.Description("用户 ID"), mcp.Required()),
			),
			handler: readHandler(c, getUserPermissions),
		},
		{
			tool: mcp.NewTool("list_roles",
				mcp.WithDescription("列出角色，可按名称过滤。"),
				mcp.WithString("q", mcp.Description("角色名称关键词，可选")),
			),
			handler: readHandler(c, listRoles),
		},
		{
			tool: mcp.NewTool("get_role",
				mcp.WithDescription("按 ID 获取角色详情。"),
				mcp.WithString("id", mcp.Description("角色 ID"), mcp.Required()),
			),
			handler: readHandler(c, getRole),
		},
		{
			tool: mcp.NewTool("get_role_permissions",
				mcp.WithDescription("查询角色拥有的权限。"),
				mcp.WithString("id", mcp.Description("角色 ID"), mcp.Required()),
			),
			handler: readHandler(c, getRolePermissions),
		},
		{
			tool: mcp.NewTool("list_resource_permissions",
				mcp.WithDescription("列出资源权限，可按资源类型过滤。"),
				mcp.WithString("resource_type", mcp.Description("资源类型过滤，可选")),
			),
			handler: readHandler(c, listResourcePermissions),
		},
		{
			tool: mcp.NewTool("get_resource_permission",
				mcp.WithDescription("按 ID 获取资源权限详情。"),
				mcp.WithString("id", mcp.Description("资源权限 ID"), mcp.Required()),
			),
			handler: readHandler(c, getResourcePermission),
		},
		{
			tool: mcp.NewTool("list_user_groups",
				mcp.WithDescription("列出用户组，可按名称过滤。"),
				mcp.WithString("q", mcp.Description("用户组名称关键词，可选")),
			),
			handler: readHandler(c, listUserGroups),
		},
		{
			tool: mcp.NewTool("get_user_group",
				mcp.WithDescription("按 ID 获取用户组详情。"),
				mcp.WithString("id", mcp.Description("用户组 ID"), mcp.Required()),
			),
			handler: readHandler(c, getUserGroup),
		},
		{
			tool: mcp.NewTool("get_user_group_members",
				mcp.WithDescription("查询用户组成员列表。"),
				mcp.WithString("id", mcp.Description("用户组 ID"), mcp.Required()),
			),
			handler: readHandler(c, getUserGroupMembers),
		},
		{
			tool: mcp.NewTool("get_user_group_roles",
				mcp.WithDescription("查询用户组绑定的角色。"),
				mcp.WithString("id", mcp.Description("用户组 ID"), mcp.Required()),
			),
			handler: readHandler(c, getUserGroupRoles),
		},
		{
			tool: mcp.NewTool("list_data_scopes",
				mcp.WithDescription("列出数据范围配置，可按 scope_type 过滤。"),
				mcp.WithString("scope_type", mcp.Description("范围类型过滤，可选")),
			),
			handler: readHandler(c, listDataScopes),
		},
		{
			tool: mcp.NewTool("get_data_scope",
				mcp.WithDescription("按 ID 获取数据范围详情。"),
				mcp.WithString("id", mcp.Description("数据范围 ID"), mcp.Required()),
			),
			handler: readHandler(c, getDataScope),
		},
		{
			tool: mcp.NewTool("list_permissions",
				mcp.WithDescription("列出权限目录，可按资源类型过滤。"),
				mcp.WithString("resource_type", mcp.Description("资源类型过滤，可选")),
			),
			handler: readHandler(c, listPermissions),
		},
		{
			tool: mcp.NewTool("get_permission",
				mcp.WithDescription("按 ID 获取权限目录项详情。"),
				mcp.WithString("id", mcp.Description("权限 ID"), mcp.Required()),
			),
			handler: readHandler(c, getPermission),
		},
	}
	names := addTools(s, readOnly)
	if cfg.AllowWrites {
		names = append(names, addTools(s, []toolEntry{
			{
				tool: mcp.NewTool("create_user",
					mcp.WithDescription("新建平台用户。密码在预览中遮蔽，确认时真实提交。默认预览，confirm=true 才创建。"),
					mcp.WithString("username", mcp.Description("登录用户名"), mcp.Required()),
					mcp.WithString("password", mcp.Description("初始密码"), mcp.Required()),
					mcp.WithString("display_name", mcp.Description("显示名称，可选")),
					mcp.WithString("email", mcp.Description("邮箱，可选")),
					mcp.WithString("phone", mcp.Description("电话，可选")),
					mcp.WithArray("role_ids", mcp.Description("角色 ID 数组，可选")),
					mcp.WithString("status", mcp.Description("状态 1启用/0禁用，默认 1")),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, createUser),
			},
			{
				tool: mcp.NewTool("update_user",
					mcp.WithDescription("更新用户资料（角色/状态/邮箱等）。默认预览，confirm=true 才执行。"),
					mcp.WithString("id", mcp.Description("用户 ID"), mcp.Required()),
					mcp.WithString("display_name", mcp.Description("新显示名称")),
					mcp.WithString("email", mcp.Description("新邮箱")),
					mcp.WithString("phone", mcp.Description("新电话")),
					mcp.WithArray("role_ids", mcp.Description("新角色 ID 数组")),
					mcp.WithString("status", mcp.Description("新状态 1/0")),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, updateUser),
			},
			{
				tool: mcp.NewTool("disable_user",
					mcp.WithDescription("禁用用户（软删除，登录立即失效）。默认预览，confirm=true 才执行。"),
					mcp.WithString("id", mcp.Description("用户 ID"), mcp.Required()),
					mcp.WithBoolean("confirm", mcp.Description("确认禁用，默认 false 仅预览")),
				),
				handler: readHandler(c, disableUser),
			},
			{
				tool: mcp.NewTool("reset_user_password",
					mcp.WithDescription("重置用户密码（需两次输入一致）。默认预览，confirm=true 才执行。"),
					mcp.WithString("id", mcp.Description("用户 ID"), mcp.Required()),
					mcp.WithString("new_password", mcp.Description("新密码"), mcp.Required()),
					mcp.WithString("confirm_password", mcp.Description("再次输入新密码，需与 new_password 一致"), mcp.Required()),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, resetUserPassword),
			},
		})...)
	}
	return names
}

// registerRBACWriteTools 用户/角色/权限写工具入口（WRITES 门控，调用方已判）。
func registerRBACWriteTools(s *server.MCPServer, c *cmdbClient) []string {
	return registerRBACTools(s, c, Config{AllowWrites: true})
}
