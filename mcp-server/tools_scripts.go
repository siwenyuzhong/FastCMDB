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

// 脚本写工具（CMDB_ALLOW_WRITES=1 才注册）。
//
// 与实例写工具一致采用“预览 → 确认”两段式：首次调用只返回待执行内容，
// 追加 confirm=true 才真正提交。delete_script 额外要求 confirm 时回传脚本
// 的真实名称，防止只凭一个 ID 误删。

// registerScriptTools 注册 create_script / update_script / delete_script。
func registerScriptTools(s *server.MCPServer, c *cmdbClient) []string {
	var names []string

	create := mcp.NewTool("create_script",
		mcp.WithDescription("新建工具库脚本。写操作：首次调用返回待执行预览，追加 confirm=true 才会真正提交。"),
		mcp.WithString("name", mcp.Description("脚本名称"), mcp.Required()),
		mcp.WithString("type", mcp.Description("脚本类型：python/shell/powershell/bat，默认 python")),
		mcp.WithString("content", mcp.Description("脚本正文")),
		mcp.WithString("description", mcp.Description("脚本描述")),
		mcp.WithString("category", mcp.Description("分类，默认 工具")),
		mcp.WithString("input_params", mcp.Description(`入参定义 JSON 字符串，形如 [{"id":"port","name":"端口","default_value":"","required":true,"secret":false}]`)),
		mcp.WithString("output_params", mcp.Description("出参定义 JSON 字符串，默认 []")),
		mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
		writeAnn,
	)
	s.AddTool(create, makeScriptCreateHandler(c))
	names = append(names, create.Name)

	update := mcp.NewTool("update_script",
		mcp.WithDescription("更新工具库脚本字段。写操作：默认预览（含脚本当前名称），confirm=true 才执行。"),
		mcp.WithString("id", mcp.Description("脚本 ID"), mcp.Required()),
		mcp.WithString("name", mcp.Description("新脚本名称")),
		mcp.WithString("type", mcp.Description("新脚本类型")),
		mcp.WithString("content", mcp.Description("新脚本正文")),
		mcp.WithString("description", mcp.Description("新描述")),
		mcp.WithString("category", mcp.Description("新分类")),
		mcp.WithString("input_params", mcp.Description("入参定义 JSON 字符串")),
		mcp.WithString("output_params", mcp.Description("出参定义 JSON 字符串")),
		mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
		writeAnn,
	)
	s.AddTool(update, makeScriptUpdateHandler(c))
	names = append(names, update.Name)

	deleteTool := mcp.NewTool("delete_script",
		mcp.WithDescription("删除工具库脚本。高危写操作：默认只预览并显示脚本真实名称；确认时必须同时传 confirm=true 与 name=<脚本真实名称>，名称不匹配一律拒绝。"),
		mcp.WithString("id", mcp.Description("脚本 ID"), mcp.Required()),
		mcp.WithString("name", mcp.Description("脚本真实名称，仅确认删除时必填，用于防误删")),
		mcp.WithBoolean("confirm", mcp.Description("确认执行。默认 false 仅预览")),
		writeAnn,
	)
	s.AddTool(deleteTool, makeScriptDeleteHandler(c))
	names = append(names, deleteTool.Name)

	return names
}

// scriptFieldBody 从工具参数中收集脚本字段；input/output_params 统一序列化为 JSON 字符串。
func scriptFieldBody(args map[string]any) map[string]any {
	body := map[string]any{}
	for _, f := range []string{"name", "type", "content", "description", "category"} {
		if v, ok := args[f]; ok {
			if sv, ok := v.(string); ok {
				body[f] = sv
			}
		}
	}
	for _, f := range []string{"input_params", "output_params"} {
		if v, ok := args[f]; ok {
			body[f] = jsonString(v)
		}
	}
	return body
}

// jsonString 把参数值转成后端要求的 JSON 字符串：字符串原样返回，数组/对象序列化。
func jsonString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// scriptInfo 是脚本预览 / 删除确认需要的概要信息。
type scriptInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

func fetchScript(ctx context.Context, c *cmdbClient, id string) (scriptInfo, error) {
	var info scriptInfo
	res, err := c.do(ctx, http.MethodGet, "/scripts/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(res.Body, &info); err != nil {
		return info, fmt.Errorf("解析脚本信息失败: %w", err)
	}
	return info, nil
}

func makeScriptCreateHandler(c *cmdbClient) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		name := strings.TrimSpace(argString(args, "name", ""))
		if name == "" {
			return errResult(fmt.Errorf("缺少 name 参数")), nil
		}
		body := scriptFieldBody(args)
		body["name"] = name
		if _, ok := body["type"]; !ok {
			body["type"] = "python"
		}

		if !argBool(args, "confirm", false) {
			c.audit("create_script", "status=preview path=/scripts")
			return jsonResult(map[string]any{
				"status":  "preview",
				"message": "新建脚本预览：尚未执行。确认无误后以 confirm=true 再次调用。",
				"method":  "POST",
				"path":    "/scripts",
				"body":    body,
			}), nil
		}

		res, err := c.do(ctx, http.MethodPost, "/scripts", nil, body)
		if err != nil {
			c.audit("create_script", "status=error err="+err.Error())
			return errResult(err), nil
		}
		c.audit("create_script", "status=executed path=/scripts")
		return textResult(c.normalizeResult(res)), nil
	}
}

func makeScriptUpdateHandler(c *cmdbClient) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		id := strings.TrimSpace(argString(args, "id", ""))
		if id == "" {
			return errResult(fmt.Errorf("缺少 id 参数")), nil
		}
		body := scriptFieldBody(args)
		if len(body) == 0 {
			return errResult(fmt.Errorf("没有需要更新的字段")), nil
		}
		current, err := fetchScript(ctx, c, id)
		if err != nil {
			return errResult(err), nil
		}

		if !argBool(args, "confirm", false) {
			c.audit("update_script", "status=preview id="+id)
			return jsonResult(map[string]any{
				"status":  "preview",
				"message": "更新脚本预览：尚未执行。确认无误后以 confirm=true 再次调用。",
				"script":  current,
				"method":  "PUT",
				"path":    "/scripts/" + id,
				"changes": body,
			}), nil
		}

		res, err := c.do(ctx, http.MethodPut, "/scripts/"+url.PathEscape(id), nil, body)
		if err != nil {
			c.audit("update_script", "status=error id="+id+" err="+err.Error())
			return errResult(err), nil
		}
		c.audit("update_script", "status=executed id="+id)
		return textResult(c.normalizeResult(res)), nil
	}
}

func makeScriptDeleteHandler(c *cmdbClient) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := request.GetArguments()
		id := strings.TrimSpace(argString(args, "id", ""))
		if id == "" {
			return errResult(fmt.Errorf("缺少 id 参数")), nil
		}
		current, err := fetchScript(ctx, c, id)
		if err != nil {
			return errResult(err), nil
		}

		if !argBool(args, "confirm", false) {
			c.audit("delete_script", "status=preview id="+id)
			return jsonResult(map[string]any{
				"status":  "preview",
				"message": "删除脚本预览：尚未执行。确认删除请再次调用，并同时携带 confirm=true 与 name=<脚本真实名称>；仅凭 id 不会执行。",
				"script":  current,
				"method":  "DELETE",
				"path":    "/scripts/" + id,
			}), nil
		}

		// 确认删除必须回传脚本真实名称：名称不匹配一律拒绝。
		name := strings.TrimSpace(argString(args, "name", ""))
		if name != current.Name {
			c.audit("delete_script", "status=rejected id="+id+" reason=name_mismatch")
			return errResult(fmt.Errorf("名称不匹配，已拒绝删除：脚本 id=%s 的真实名称是 %q，请以 name=%q 再次确认", id, current.Name, current.Name)), nil
		}

		res, err := c.do(ctx, http.MethodDelete, "/scripts/"+url.PathEscape(id), nil, nil)
		if err != nil {
			c.audit("delete_script", "status=error id="+id+" err="+err.Error())
			return errResult(err), nil
		}
		c.audit("delete_script", "status=executed id="+id)
		return textResult(c.normalizeResult(res)), nil
	}
}
