package main

// 平台配置 / 系统配置 / 品牌图片 工具。
// 后端契约来源（cmdb-server/handlers/）：handlers_platform_config.go、
// handlers_system_config.go、handlers_brand_images.go。
// platform-configs 与 system-configs 的更新均为部分更新（空字段保留原值），
// 写工具一律「预览 → confirm=true」。

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// ---------- 平台配置 ----------

func listPlatformConfigs(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	if v := argString(args, "env", ""); v != "" {
		q.Set("env", v)
	}
	return getWithQuery(ctx, c, "/platform-configs", q)
}

func getPlatformConfig(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	return getWithQuery(ctx, c, "/platform-configs/"+url.PathEscape(id), nil)
}

func getPlatformConfigByKey(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	key := argString(args, "key", "")
	if key == "" {
		return "", fmt.Errorf("缺少 key 参数")
	}
	return getWithQuery(ctx, c, "/platform-configs/by-key/"+url.PathEscape(key), nil)
}

func createPlatformConfig(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	key := argString(args, "key", "")
	if key == "" {
		return "", fmt.Errorf("缺少 key 参数")
	}
	if argString(args, "value", "") == "" {
		return "", fmt.Errorf("缺少 value 参数")
	}
	body := passthroughBody(args, "confirm")
	return previewOrExecuteStr(ctx, c, "create_platform_config", http.MethodPost, "/platform-configs", body, args)
}

func deletePlatformConfig(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	id := argString(args, "id", "")
	if id == "" {
		return "", fmt.Errorf("缺少 id 参数")
	}
	current, err := fetchByID("/platform-configs/{id}")(ctx, c, id)
	if err != nil {
		return "", err
	}
	name := objectName(current)
	if name == "" {
		if k, ok := current["key"].(string); ok && strings.TrimSpace(k) != "" {
			name = strings.TrimSpace(k)
		}
	}
	if name == "" {
		return "", fmt.Errorf("对象 %s 没有名称/key 字段，无法安全确认删除", id)
	}
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":   "preview",
			"message":  "删除预览：尚未执行。确认删除请以 confirm=true 再次调用，并回传 key=" + name,
			"object":   current,
			"method":   http.MethodDelete,
			"path":     "/platform-configs/" + url.PathEscape(id),
			"name_arg": "key",
		}), nil
	}
	provided := strings.TrimSpace(argString(args, "key", ""))
	if provided != name {
		c.audit("delete_platform_config", "status=rejected id="+id)
		return "", fmt.Errorf("key 不匹配，拒绝删除：期望 %s，实际 %s", name, provided)
	}
	res, err := c.do(ctx, http.MethodDelete, "/platform-configs/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

// ---------- 系统配置 ----------

func listSystemConfigs(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	return getWithQuery(ctx, c, "/system-configs", nil)
}

func getSystemConfig(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	key := argString(args, "key", "")
	if key == "" {
		return "", fmt.Errorf("缺少 key 参数")
	}
	return getWithQuery(ctx, c, "/system-configs/"+url.PathEscape(key), nil)
}

func updateSystemConfig(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	key := argString(args, "key", "")
	if key == "" {
		return "", fmt.Errorf("缺少 key 参数")
	}
	value := argString(args, "value", "")
	if value == "" {
		return "", fmt.Errorf("缺少 value 参数")
	}
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":  "preview",
			"message": "预览：尚未更新系统配置。确认无误后以 confirm=true 再次调用。",
			"method":  http.MethodPut,
			"path":    "/system-configs/" + url.PathEscape(key),
			"body":    map[string]any{"value": value},
		}), nil
	}
	res, err := c.do(ctx, http.MethodPut, "/system-configs/"+url.PathEscape(key), nil, map[string]any{"value": value})
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

func resetSystemConfig(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	key := argString(args, "key", "")
	if key == "" {
		return "", fmt.Errorf("缺少 key 参数")
	}
	if !argBool(args, "confirm", false) {
		return jsonResultStr(map[string]any{
			"status":  "preview",
			"message": "将把该系统配置项恢复为出厂默认值。确认无误后以 confirm=true 再次调用。",
			"method":  http.MethodPost,
			"path":    "/system-configs/" + url.PathEscape(key) + "/reset",
		}), nil
	}
	res, err := c.do(ctx, http.MethodPost, "/system-configs/"+url.PathEscape(key)+"/reset", nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

// ---------- 品牌图片（只读） ----------

func listBrandImages(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	return getWithQuery(ctx, c, "/brand-images", nil)
}

// ---------- 注册 ----------

func registerConfigTools(s *server.MCPServer, c *cmdbClient, cfg Config) []string {
	readOnly := []toolEntry{
		{
			tool: mcp.NewTool("list_platform_configs",
				mcp.WithDescription("列出平台配置项，可按 env 过滤。"),
				mcp.WithString("env", mcp.Description("环境过滤，可选")),
			),
			handler: readHandler(c, listPlatformConfigs),
		},
		{
			tool: mcp.NewTool("get_platform_config",
				mcp.WithDescription("按 ID 获取平台配置详情。"),
				mcp.WithString("id", mcp.Description("配置 ID"), mcp.Required()),
			),
			handler: readHandler(c, getPlatformConfig),
		},
		{
			tool: mcp.NewTool("get_platform_config_by_key",
				mcp.WithDescription("按 key 获取平台配置项。"),
				mcp.WithString("key", mcp.Description("配置 key"), mcp.Required()),
			),
			handler: readHandler(c, getPlatformConfigByKey),
		},
		{
			tool: mcp.NewTool("list_system_configs",
				mcp.WithDescription("列出系统配置项。"),
			),
			handler: readHandler(c, listSystemConfigs),
		},
		{
			tool: mcp.NewTool("get_system_config",
				mcp.WithDescription("按 key 获取系统配置项。"),
				mcp.WithString("key", mcp.Description("配置 key"), mcp.Required()),
			),
			handler: readHandler(c, getSystemConfig),
		},
		{
			tool: mcp.NewTool("list_brand_images",
				mcp.WithDescription("列出品牌图片条目。"),
			),
			handler: readHandler(c, listBrandImages),
		},
	}
	names := addTools(s, readOnly)
	if cfg.AllowWrites {
		names = append(names, addTools(s, []toolEntry{
			{
				tool: mcp.NewTool("create_platform_config",
					mcp.WithDescription("新建平台配置项。默认预览，confirm=true 才创建。"),
					mcp.WithString("key", mcp.Description("配置 key，如 site_title"), mcp.Required()),
					mcp.WithString("value", mcp.Description("配置值"), mcp.Required()),
					mcp.WithString("env", mcp.Description("环境，可选")),
					mcp.WithString("description", mcp.Description("描述，可选")),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, createPlatformConfig),
			},
			{
				tool: mcp.NewTool("delete_platform_config",
					mcp.WithDescription("删除平台配置项。高危：默认预览；确认时必须 confirm=true 且回传配置 key。"),
					mcp.WithString("id", mcp.Description("配置 ID"), mcp.Required()),
					mcp.WithString("key", mcp.Description("配置真实 key，仅确认删除时必填")),
					mcp.WithBoolean("confirm", mcp.Description("确认删除，默认 false 仅预览")),
				),
				handler: readHandler(c, deletePlatformConfig),
			},
			{
				tool: mcp.NewTool("update_system_config",
					mcp.WithDescription("更新系统配置项值（部分更新，空值保留原值）。默认预览，confirm=true 才执行。"),
					mcp.WithString("key", mcp.Description("配置 key"), mcp.Required()),
					mcp.WithString("value", mcp.Description("新值"), mcp.Required()),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, updateSystemConfig),
			},
			{
				tool: mcp.NewTool("reset_system_config",
					mcp.WithDescription("把系统配置项恢复为出厂默认值。默认预览，confirm=true 才执行。"),
					mcp.WithString("key", mcp.Description("配置 key"), mcp.Required()),
					mcp.WithBoolean("confirm", mcp.Description("确认重置，默认 false 仅预览")),
				),
				handler: readHandler(c, resetSystemConfig),
			},
		})...)
	}
	return names
}

// registerConfigWriteTools 平台/系统配置写工具入口（WRITES 门控，调用方已判）。
func registerConfigWriteTools(s *server.MCPServer, c *cmdbClient) []string {
	return registerConfigTools(s, c, Config{AllowWrites: true})
}
