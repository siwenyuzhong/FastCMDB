package main

// 脚本调试工具（debug-script）：在平台上试运行脚本，带参数、拿结果。
// 后端契约：cmdb-server/handlers/handlers_skill_debug_script.go
//   POST /debug-script            创建调试任务（异步执行），返回 task_id
//   GET  /debug-script/{task_id}  取调试结果（done 字段表示是否完成）
//   GET  /debug-script/running    列出运行中的调试任务
//   GET  /debug-script/history    调试历史（分页）
//
// 调试是「执行脚本」动作，按写操作处理：注册受 CMDB_ALLOW_WRITES 门控，
// 且默认预览（show body），confirm=true 才真正发起。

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

// debugScriptRun 在平台上发起一次脚本调试（带参数）。confirm=true 才执行。
func debugScriptRun(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	script := argString(args, "script_id", "")
	if script == "" {
		script = argString(args, "script_name", "")
	}
	if script == "" {
		return "", fmt.Errorf("缺少 script_id（或 script_name）参数")
	}
	scriptID := script
	content := argString(args, "content", "")
	scriptType := argString(args, "script_type", "")
	if content == "" {
		// 按 ID/名称取平台上的脚本内容；名称需先从列表匹配出 ID
		path := "/scripts/" + url.PathEscape(script)
		res, err := c.do(ctx, http.MethodGet, path, nil, nil)
		if err != nil {
			// 404 时回退：按名称在脚本列表里匹配
			if !strings.Contains(err.Error(), "404") {
				return "", fmt.Errorf("读取脚本 %s 失败: %w", script, err)
			}
			listRes, lerr := c.do(ctx, http.MethodGet, "/scripts", nil, nil)
			if lerr != nil {
				return "", fmt.Errorf("读取脚本 %s 失败: %w", script, err)
			}
			var listRes2 struct {
				Items []struct {
					ID      string `json:"id"`
					Name    string `json:"name"`
					Type    string `json:"type"`
					Content string `json:"content"`
				} `json:"items"`
			}
			var scripts []struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Type    string `json:"type"`
				Content string `json:"content"`
			}
			if err := json.Unmarshal(listRes.Body, &listRes2); err == nil && len(listRes2.Items) > 0 {
				found := false
				for _, s := range listRes2.Items {
					if s.Name == script {
						scriptID, content, scriptType, found = s.ID, s.Content, s.Type, true
						break
					}
				}
				if !found {
					return "", fmt.Errorf("找不到名为 %s 的脚本", script)
				}
			} else if err := json.Unmarshal(listRes.Body, &scripts); err != nil {
				return "", fmt.Errorf("按名称匹配脚本 %s 失败: %w", script, err)
			} else {
				found := false
				for _, s := range scripts {
					if s.Name == script {
						scriptID, content, scriptType, found = s.ID, s.Content, s.Type, true
						break
					}
				}
				if !found {
					return "", fmt.Errorf("找不到名为 %s 的脚本", script)
				}
			}
		} else {
			var s struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Type    string `json:"type"`
				Content string `json:"content"`
			}
			if err := json.Unmarshal(res.Body, &s); err != nil {
				return "", fmt.Errorf("解析脚本 %s 失败: %w", script, err)
			}
			if s.ID != "" {
				scriptID = s.ID
			}
			if scriptType == "" {
				scriptType = s.Type
			}
			if content == "" {
				content = s.Content
			}
		}
	}
	if content == "" {
		return "", fmt.Errorf("脚本内容为空：%s", scriptID)
	}
	params, _ := args["param_values"].(map[string]any)
	preview := map[string]any{
		"script_id":    scriptID,
		"script_name":  argString(args, "script_name", ""),
		"script_type":  scriptType,
		"content":      content,
		"param_values": params,
		"message":      "调试将异步执行该脚本。确认无误后以 confirm=true 再次调用。",
	}
	if !argBool(args, "confirm", false) {
		preview["status"] = "preview"
		preview["method"] = http.MethodPost
		preview["path"] = "/debug-script"
		b, _ := json.MarshalIndent(preview, "", "  ")
		return string(b), nil
	}
	body := map[string]any{
		"script_id":    scriptID,
		"script_type":  scriptType,
		"content":      content,
		"param_values": params,
	}
	res, err := c.do(ctx, http.MethodPost, "/debug-script", nil, body)
	if err != nil {
		return "", err
	}
	var out struct {
		TaskID string `json:"task_id"`
	}
	_ = json.Unmarshal(res.Body, &out)
	if out.TaskID == "" {
		return c.normalizeResult(res), nil
	}
	return fmt.Sprintf("调试任务已创建（异步执行）：task_id=%s\n轮询结果：调用 debug_script_result（task_id=%s）", out.TaskID, out.TaskID), nil
}

// debugScriptResult 取一次调试结果。
func debugScriptResult(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	taskID := argString(args, "task_id", "")
	if taskID == "" {
		return "", fmt.Errorf("缺少 task_id 参数")
	}
	res, err := c.do(ctx, http.MethodGet, "/debug-script/"+url.PathEscape(taskID), nil, nil)
	if err != nil {
		return "", err
	}
	var out map[string]any
	if err := json.Unmarshal(res.Body, &out); err != nil {
		return "", fmt.Errorf("解析调试结果失败: %w", err)
	}
	done, _ := out["done"].(bool)
	if !done {
		out["message"] = "仍在运行中，请稍后再次查询。"
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	return string(b), nil
}

// debugScriptRunning 列出运行中的调试任务。
func debugScriptRunning(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	res, err := c.do(ctx, http.MethodGet, "/debug-script/running", nil, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

// debugScriptHistory 分页查询调试历史。
func debugScriptHistory(ctx context.Context, c *cmdbClient, args map[string]any) (string, error) {
	q := url.Values{}
	if v := argString(args, "page", ""); v != "" {
		q.Set("page", v)
	}
	if v := argString(args, "page_size", ""); v != "" {
		q.Set("page_size", v)
	}
	res, err := c.do(ctx, http.MethodGet, "/debug-script/history", q, nil)
	if err != nil {
		return "", err
	}
	return c.normalizeResult(res), nil
}

// registerDebugScriptTools 注册脚本调试工具。
// 运行调试是执行类写操作：受 CMDB_ALLOW_WRITES 门控，默认预览。
func registerDebugScriptTools(s *server.MCPServer, c *cmdbClient, cfg Config) []string {
	var names []string
	readOnly := []toolEntry{
		{
			tool: mcp.NewTool("debug_script_result",
				mcp.WithDescription("查询一次脚本调试结果（平台 debug-script 功能）。传 task_id（发起调试时返回）。done=true 表示完成，含 output/return_code/error。"),
				mcp.WithString("task_id", mcp.Description("调试任务 ID"), mcp.Required()),
			),
			handler: readHandler(c, debugScriptResult),
		},
		{
			tool: mcp.NewTool("debug_script_running",
				mcp.WithDescription("列出当前正在运行的脚本调试任务。"),
			),
			handler: readHandler(c, debugScriptRunning),
		},
		{
			tool: mcp.NewTool("debug_script_history",
				mcp.WithDescription("分页查询历史脚本调试记录。"),
				mcp.WithString("page", mcp.Description("页码，可选")),
				mcp.WithString("page_size", mcp.Description("每页条数，可选")),
			),
			handler: readHandler(c, debugScriptHistory),
		},
	}
	names = append(names, addTools(s, readOnly)...)
	if cfg.AllowWrites {
		names = append(names, addTools(s, []toolEntry{
			{
				tool: mcp.NewTool("debug_script_run",
					mcp.WithDescription("在平台上试运行脚本（debug-script 功能）。script_id 必填（平台脚本 ID 或名称），param_values 为入参键值对。异步执行：先返回 task_id，再用 debug_script_result 轮询。默认预览，confirm=true 才真正发起。"),
					mcp.WithString("script_id", mcp.Description("脚本 ID 或名称"), mcp.Required()),
					mcp.WithString("script_name", mcp.Description("脚本名称（可选）")),
					mcp.WithString("script_type", mcp.Description("脚本类型，默认 python")),
					mcp.WithString("content", mcp.Description("脚本内容（可选；不传则按 script_id 从平台读取）")),
					mcp.WithObject("param_values", mcp.Description("入参键值对，如 {\"port\":\"443\"}")),
					mcp.WithBoolean("confirm", mcp.Description("确认执行，默认 false 仅预览")),
				),
				handler: readHandler(c, debugScriptRun),
			},
		})...)
	}
	return names
}
