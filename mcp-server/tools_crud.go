package main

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

// 本文件是新增工具的公共骨架：透传写、合并更新、名称二次确认删除、只读包装。
// 与 tools_scripts.go 的脚本工具保持同一套“预览 → confirm=true”语义。

// toolEntry 是一个待注册工具及其已绑定 client 的 handler。
type toolEntry struct {
	tool    mcp.Tool
	handler func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)
}

// addTools 批量注册并返回工具名，便于测试与 README 对账。
func addTools(s *server.MCPServer, entries []toolEntry) []string {
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		s.AddTool(e.tool, e.handler)
		names = append(names, e.tool.Name)
	}
	return names
}

// readHandler 把 (ctx, client, args) -> (string, error) 的只读函数包成 MCP handler。
func readHandler(c *cmdbClient, fn func(context.Context, *cmdbClient, map[string]any) (string, error)) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		out, err := fn(ctx, c, request.GetArguments())
		if err != nil {
			return errResult(err), nil
		}
		return textResult(out), nil
	}
}

// getWithQuery 执行 GET 并归一化返回。
func getWithQuery(ctx context.Context, c *cmdbClient, path string, q url.Values) (string, error) {
	res, err := c.do(ctx, http.MethodGet, path, q, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

// addIntQuery 把非零数值参数写入 query。
func addIntQuery(q url.Values, args map[string]any, argKey, queryKey string) {
	if n := argInt(args, argKey, 0); n > 0 {
		q.Set(queryKey, fmt.Sprintf("%d", n))
	}
}

// passthroughBody 收集除 exclude 外的所有参数作为请求体；空字符串与 nil 跳过。
func passthroughBody(args map[string]any, exclude ...string) map[string]any {
	skip := make(map[string]bool, len(exclude))
	for _, k := range exclude {
		skip[k] = true
	}
	body := map[string]any{}
	for k, v := range args {
		if skip[k] || v == nil {
			continue
		}
		if s, ok := v.(string); ok && s == "" {
			continue
		}
		body[k] = v
	}
	return body
}

// overlay 以当前对象为基底，用 args（除 exclude 外）覆盖，供非指针字段的后端做“部分更新”。
func overlay(base map[string]any, args map[string]any, exclude ...string) map[string]any {
	out := make(map[string]any, len(base))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range passthroughBody(args, exclude...) {
		out[k] = v
	}
	return out
}

func mergePayload(body map[string]any, args map[string]any) {
	if p := argMap(args, "payload"); p != nil {
		for k, v := range p {
			body[k] = v
		}
	}
}

// previewOrExecute 是写工具统一的两段式出口：预览只返回待提交内容，confirm=true 才落库。
func previewOrExecute(ctx context.Context, c *cmdbClient, toolName, method, path string, body map[string]any, args map[string]any) (*mcp.CallToolResult, error) {
	if !argBool(args, "confirm", false) {
		c.audit(toolName, "status=preview method="+method+" path="+path)
		return jsonResult(map[string]any{
			"status":  "preview",
			"message": "预览：尚未执行。确认无误后以 confirm=true 再次调用。",
			"method":  method,
			"path":    path,
			"body":    body,
		}), nil
	}
	res, err := c.do(ctx, method, path, nil, body)
	if err != nil {
		c.audit(toolName, "status=error err="+err.Error())
		return errResult(err), nil
	}
	c.audit(toolName, "status=executed method="+method+" path="+path)
	return textResult(c.normalizeResult(res)), nil
}

// previewOrExecuteStr 是 previewOrExecute 的 (string, error) 出口：供只读风格 handler 直接复用两段式语义。
func previewOrExecuteStr(ctx context.Context, c *cmdbClient, toolName, method, path string, body map[string]any, args map[string]any) (string, error) {
	res, err := previewOrExecute(ctx, c, toolName, method, path, body, args)
	if err != nil {
		return "", err
	}
	return resultText(res), nil
}

// makeBodyWriteHandler POST/PUT 透传：body = 全部参数 - confirm (- 路径参数)，
// fields/payload 两个对象参数会被展开合并进请求体。
func makeBodyWriteHandler(c *cmdbClient, toolName, method, path, idArg string) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		realPath := path
		exclude := []string{"confirm", "payload", "fields"}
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
		if len(body) == 0 {
			return errResult(fmt.Errorf("没有需要提交的字段")), nil
		}
		return previewOrExecute(ctx, c, toolName, method, realPath, body, args)
	}
}

// resourceFetcher 在写操作前读取当前对象，用于预览与名称二次确认。
type resourceFetcher func(ctx context.Context, c *cmdbClient, id string) (map[string]any, error)

// fetchByID 读取 GET pathTemplate，其中 {id} 会被路径转义替换。
func fetchByID(pathTemplate string) resourceFetcher {
	return func(ctx context.Context, c *cmdbClient, id string) (map[string]any, error) {
		p := strings.Replace(pathTemplate, "{id}", url.PathEscape(id), 1)
		res, err := c.do(ctx, http.MethodGet, p, nil, nil)
		if err != nil {
			return nil, err
		}
		var item map[string]any
		if err := json.Unmarshal(res.Body, &item); err != nil {
			return nil, fmt.Errorf("解析对象 %s 失败: %w", id, err)
		}
		return item, nil
	}
}

// fetchFromList 读取集合（数组或 {items:[]}）并找到 id 匹配的对象。
// IDC 的机房/机柜/机器没有按 ID 查询接口，删除与更新前用它取当前记录。
func fetchFromList(listPath string) resourceFetcher {
	return func(ctx context.Context, c *cmdbClient, id string) (map[string]any, error) {
		res, err := c.do(ctx, http.MethodGet, listPath, nil, nil)
		if err != nil {
			return nil, err
		}
		var payload any
		if err := json.Unmarshal(res.Body, &payload); err != nil {
			return nil, fmt.Errorf("解析集合 %s 失败: %w", listPath, err)
		}
		var items []any
		switch v := payload.(type) {
		case []any:
			items = v
		case map[string]any:
			for _, key := range []string{"items", "data", "list"} {
				if arr, ok := v[key].([]any); ok {
					items = arr
					break
				}
			}
		}
		for _, raw := range items {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if fmt.Sprint(m["id"]) == id {
				return m, nil
			}
		}
		return nil, fmt.Errorf("未在 %s 中找到 id=%s", listPath, id)
	}
}

// objectName 从对象中取名称，供删除前二次确认。
func objectName(item map[string]any) string {
	if s, ok := item["name"].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// makeDeleteHandler 删除工具：先读当前对象并展示，confirm 时必须回传真实名称。
func makeDeleteHandler(c *cmdbClient, toolName, deletePath, nameArg string, fetch resourceFetcher) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		id := strings.TrimSpace(argString(args, "id", ""))
		if id == "" {
			return errResult(fmt.Errorf("缺少 id 参数")), nil
		}
		current, err := fetch(ctx, c, id)
		if err != nil {
			return errResult(err), nil
		}
		name := objectName(current)
		if name == "" {
			return errResult(fmt.Errorf("对象 %s 没有名称字段，无法安全确认删除", id)), nil
		}
		path := strings.Replace(deletePath, "{id}", url.PathEscape(id), 1)
		if !argBool(args, "confirm", false) {
			c.audit(toolName, "status=preview id="+id)
			return jsonResult(map[string]any{
				"status":   "preview",
				"message":  "删除预览：尚未执行。确认删除请以 confirm=true 再次调用，并回传 name=" + name,
				"object":   current,
				"method":   "DELETE",
				"path":     path,
				"name_arg": nameArg,
			}), nil
		}
		provided := strings.TrimSpace(argString(args, nameArg, ""))
		if provided != name {
			c.audit(toolName, "status=rejected id="+id)
			return errResult(fmt.Errorf("名称不匹配，拒绝删除：期望 %s，实际 %s", name, provided)), nil
		}
		res, err := c.do(ctx, http.MethodDelete, path, nil, nil)
		if err != nil {
			c.audit(toolName, "status=error err="+err.Error())
			return errResult(err), nil
		}
		c.audit(toolName, "status=executed path="+path)
		return textResult(c.normalizeResult(res)), nil
	}
}

// makeMergedUpdateHandler 先读当前对象，再把本次参数覆盖上去后 PUT。
// 用于后端“整行覆盖”语义的更新接口（IDC、拓扑、图谱、数据校验规则）。
func makeMergedUpdateHandler(c *cmdbClient, toolName, pathTemplate string, fetch resourceFetcher) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		id := strings.TrimSpace(argString(args, "id", ""))
		if id == "" {
			return errResult(fmt.Errorf("缺少 id 参数")), nil
		}
		current, err := fetch(ctx, c, id)
		if err != nil {
			return errResult(err), nil
		}
		body := overlay(current, args, "confirm", "id", "payload", "fields")
		mergePayload(body, args)
		if fields := argMap(args, "fields"); fields != nil {
			for k, v := range fields {
				body[k] = v
			}
		}
		path := strings.Replace(pathTemplate, "{id}", url.PathEscape(id), 1)
		return previewOrExecute(ctx, c, toolName, http.MethodPut, path, body, args)
	}
}

// maskSecrets 在预览中遮蔽敏感字段，避免密码/私钥进入会话记录。
func maskSecrets(body map[string]any) map[string]any {
	out := make(map[string]any, len(body))
	for k, v := range body {
		out[k] = v
	}
	for _, k := range []string{"password", "private_key", "key_passphrase"} {
		if s, ok := out[k].(string); ok && s != "" {
			out[k] = "***"
		}
	}
	return out
}
