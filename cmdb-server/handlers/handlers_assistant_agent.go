package handlers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lib/pq"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// CMDB Agent (Phase 1-2)
//
// 目标：用「工具调用 + 程序化SQL」替代 text-to-SQL。
//   - LLM 只做意图识别与工具选择（OpenAI 兼容 function calling）。
//   - 每个工具内部使用程序化逻辑 / 现有已测试的接口生成并执行查询，
//     从根本上避免 text-to-SQL 的字段名 / JOIN 语法错误。
//
// Phase 1：标准工具层（工具定义 + 分发器）
// Phase 2：Function Calling 客户端 + ReAct 编排循环
// ---------------------------------------------------------------------------

// ---------- 工具定义 ----------

type ToolParamSchema struct {
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Enum        []string `json:"enum,omitempty"`
}

// Tool 描述一个可供 Agent 调用的工具
type Tool struct {
	Name        string                     `json:"name"`
	Description string                     `json:"description"`
	Parameters  map[string]ToolParamSchema `json:"parameters"`
	Required    []string                   `json:"required"`
}

func (t *Tool) toOpenAIFunction() map[string]any {
	props := make(map[string]any, len(t.Parameters))
	for name, p := range t.Parameters {
		props[name] = map[string]any{
			"type":        p.Type,
			"description": p.Description,
		}
		if len(p.Enum) > 0 {
			props[name].(map[string]any)["enum"] = p.Enum
		}
	}
	params := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(t.Required) > 0 {
		params["required"] = t.Required
	}
	return map[string]any{
		"type":     "function",
		"function": map[string]any{"name": t.Name, "description": t.Description, "parameters": params},
	}
}

// agentTools 返回 Agent 可用的全部工具（只读查询工具）
func agentTools() []*Tool {
	return []*Tool{
		{
			Name:        "global_search",
			Description: "在 CMDB 全库所有模型中按关键词全局模糊检索实例与配置项。当用户询问具体某个实例（如提供设备名、IP、资产编号、序列号等关键标识）、未明确指定模型名称、或在特定模型下未查到时，优先调用此工具全库定位所属模型和完整字段数据。",
			Parameters: map[string]ToolParamSchema{
				"query": {Type: "string", Description: "要搜索的关键词（如实例名、IP、SN、资产编号等），必填。"},
				"limit": {Type: "string", Description: "返回结果条数，默认 10，最大 30。"},
			},
			Required: []string{"query"},
		},
		{
			Name:        "list_model_meta",
			Description: "列出 CMDB 中的模型（CI类型）及其字段/关系定义。当需要先了解存在哪些模型、某个模型的字段名与含义、或模型之间的关系时调用。返回每个模型的 model_id、名称、字段列表（字段JSON键+中文名+类型）、关系字段。",
			Parameters: map[string]ToolParamSchema{
				"model_name": {Type: "string", Description: "可选的模型名称（中文名或 model_id）。为空则返回全部模型。"},
			},
			Required: []string{},
		},
		{
			Name:        "search_model_instances",
			Description: "按条件查询某个模型的实例（配置项）清单。可根据任意字段做等值/模糊筛选。适用于：查询XX主机/服务器/应用/资源、内存大于X、状态为X等。返回匹配的实例数据（单次最多返回50条）。",
			Parameters: map[string]ToolParamSchema{
				"model_name": {Type: "string", Description: "模型名称（中文名或 model_id），必填。例如 '云主机'、'ECS'、'应用系统'。"},
				"filters":    {Type: "string", Description: "过滤条件的 JSON 数组。每项为 {\"field\":\"字段JSON键或中文标签\",\"operator\":\"eq|like|gt|gte|lt|lte|in|ne\",\"value\":\"值\"}。字段既可用 JSON 键也可用中文标签。如 [{\"field\":\"IP地址\",\"operator\":\"like\",\"value\":\"192.168\"},{\"field\":\"状态\",\"operator\":\"eq\",\"value\":\"true\"}]。"},
				"limit":      {Type: "string", Description: "返回条数上限，默认 20，最大 50。"},
			},
			Required: []string{"model_name"},
		},
		{
			Name:        "count_model_instances",
			Description: "统计某个模型或全库各模型中满足条件的实例精确数量。适用于：统计XX型号设备有多少台、有多少台主机、各资源类型数量、某种状态的资产总数等。支持传入关键词（如型号 'R740xd'、名称等）或结构化字段过滤，返回精确的匹配总数。",
			Parameters: map[string]ToolParamSchema{
				"model_name": {Type: "string", Description: "可选。模型名称（中文名或 model_id）。为空则全库所有模型统计。"},
				"keyword":    {Type: "string", Description: "可选。关键词模糊匹配（例如型号 'R740xd'、状态 '在线' 等）。"},
				"filters":    {Type: "string", Description: "可选。结构化过滤条件的 JSON 数组，同 search_model_instances。"},
			},
			Required: []string{},
		},
		{
			Name:        "query_relations",
			Description: "查询某实例的关联链路 / 影响分析。给定一个实例的模型和名称/ID，返回与其通过关系字段关联的所有上下游节点及关系边。适用于：XX 依赖哪些、哪些依赖 XX、XX 的影响范围、关联关系、链路、拓扑、以及「某实例关联了多少/关联了哪些」等计数问题。默认 direction=both，会同时查询正向与反向并合并去重统计，返回 total_related（真实直接关联数量）；回答关联/依赖数量类问题时必须以 total_related 与去重后的对端节点为准，切勿只看单一方向。",
			Parameters: map[string]ToolParamSchema{
				"model_name": {Type: "string", Description: "起始实例所属模型名称（中文名或 model_id）。"},
				"keyword":    {Type: "string", Description: "起始实例的搜索关键词（名称、ID、IP 等）。"},
				"direction":  {Type: "string", Description: "查询方向：both（正向+反向合并去重，默认，统计/计数类问题必用）、forward（仅正向，起始→对端）、reverse（仅反向，对端→起始）。", Enum: []string{"forward", "reverse", "both"}},
			},
			Required: []string{"model_name", "keyword"},
		},
		{
			Name:        "search_docs",
			Description: "在平台的内部知识库（产品文档/操作手册）中检索与问题相关的内容。适用于：如何使用某功能、操作流程、配置说明、平台功能解释等需要查阅文档的问题。返回相关文档片段。",
			Parameters: map[string]ToolParamSchema{
				"query": {Type: "string", Description: "要检索的问题或关键词。必填。"},
				"top_k": {Type: "string", Description: "返回的文档片段数量，默认 3，最大 5。"},
			},
			Required: []string{"query"},
		},
		{
			Name:        "dedup_review",
			Description: "【跨模型重复数据复核】把候选实例的完整详情查出来逐字段比对，识别登记在多个不同模型里的同一实体（如同一批主机同时存在于「主机OS」与「虚拟机」）。判定口径：唯一字段名集合相同且取值相同才认为是同一实体；可比业务字段逐项一致则合并去重；有字段取值冲突、或没有任何同名同类型的业务字段可核对，则判为歧义并拒绝合并、逐组提示用户。采集/同步时间、平台生成的关联字段、同名但类型不同的字段不参与比对（结果中会说明原因）。返回 scanned（复核条数）、unique_count（去重后真实数量）、duplicate_count（已合并条数）、identity_overlap（唯一标识跨模型相同的条数）、merged_groups（合并明细与来源模型）、ambiguous（歧义明细与冲突字段取值）、skipped_models（无唯一字段、无法去重的模型）。需要把多个模型的数量相加、或 count_model_instances/global_search 的返回横跨多个模型时必须调用本工具复核，严禁直接相加。",
			Parameters: map[string]ToolParamSchema{
				"keyword":     {Type: "string", Description: "可选。候选实例的关键词，本工具据此捞出候选详情；留空表示在 model_names 范围内全量复核。"},
				"model_names": {Type: "string", Description: "可选。限定复核范围的模型名，JSON 数组字符串，如 [\"主机OS\",\"虚拟机\"]。留空则全库范围。"},
				"items":       {Type: "string", Description: "可选。显式候选清单，JSON 数组字符串，如 [{\"model_name\":\"主机OS\",\"instance_id\":\"xxx\"}]。传入时优先使用 items，适合只对少数几条记录判定是否为同一实体。"},
			},
			Required: []string{},
		},
	}
}

// ---------- 工具执行结果 ----------

type ToolResult struct {
	ToolName string `json:"tool_name"`
	Content  string `json:"content"` // 返回给 LLM 的文本
	Error    string `json:"error,omitempty"`
	// Review 为跨模型重复复核结论。非 nil 时会被推成 dedup_review SSE 事件，
	// 供前端在回答上方展示「哪些数据被合并 / 哪些存在歧义」的提醒。
	Review *DedupReviewReport `json:"-"`
}

// ---------- Function Calling 客户端 ----------

// fcMessage 对应 OpenAI 兼容的 chat message（支持 tool_calls）
type fcMessage struct {
	Role       string `json:"role"`
	Content    string `json:"content,omitempty"`
	ToolCalls  []any  `json:"tool_calls,omitempty"`
	ToolCallID string `json:"tool_call_id,omitempty"`
	Name       string `json:"name,omitempty"`
}

// callLLMFunctionCalling 调用支持 function calling 的 /chat/completions（支持 stream 流式接收思考过程与内容）。
// onChunk 回调接收 (eventType, chunkText)，eventType 为 "thought_chunk" 或 "content_chunk"。
func callLLMFunctionCalling(ctx context.Context, messages []fcMessage, tools []*Tool, onChunk func(eventType, chunk string)) (msg fcMessage, reasoning string, err error) {
	payload := map[string]any{
		"model":       ThinkModel.Model,
		"messages":    messages,
		"temperature": 0.0,
		"max_tokens":  ThinkModel.MaxTokens,
		"stream":      true,
	}
	if ThinkModel.Model == "" {
		payload["model"] = AIModel.Model
		payload["temperature"] = 0.0
	}
	if len(tools) > 0 {
		var rawTools []map[string]any
		for _, t := range tools {
			rawTools = append(rawTools, t.toOpenAIFunction())
		}
		payload["tools"] = rawTools
		payload["tool_choice"] = "auto"
	}
	payloadJSON, _ := json.Marshal(payload)

	baseURL := ThinkModel.BaseURL
	apiKey := ThinkModel.APIKey
	if baseURL == "" {
		baseURL = AIModel.BaseURL
		apiKey = AIModel.APIKey
	}
	apiURL := strings.TrimRight(baseURL, "/") + "/chat/completions"

	var resp *http.Response
	err = retryLLM(3, 600*time.Second, func() error {
		req, err := http.NewRequestWithContext(ctx, "POST", apiURL, strings.NewReader(string(payloadJSON)))
		if err != nil {
			return fmt.Errorf("create request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		hc := &http.Client{Transport: llmTransport, Timeout: 300 * time.Second}
		resp, err = hc.Do(req)
		if err != nil {
			return fmt.Errorf("LLM call: %w", err)
		}
		return nil
	})
	if err != nil {
		return msg, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return msg, "", fmt.Errorf("LLM error (status %d): %s", resp.StatusCode, string(bodyBytes))
	}

	var contentSb strings.Builder
	var reasoningSb strings.Builder
	// tool_calls 索引映射: index -> map
	type toolCallDelta struct {
		Index    int
		ID       string
		Name     string
		ArgChunk strings.Builder
	}
	toolCallsMap := make(map[int]*toolCallDelta)
	msg.Role = "assistant"

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		dataStr := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if dataStr == "[DONE]" {
			break
		}

		var chunk map[string]any
		if err := json.Unmarshal([]byte(dataStr), &chunk); err != nil {
			continue
		}
		choices, ok := chunk["choices"].([]any)
		if !ok || len(choices) == 0 {
			continue
		}
		choice, _ := choices[0].(map[string]any)
		delta, _ := choice["delta"].(map[string]any)
		if delta == nil {
			continue
		}

		// 思考过程片段
		if rc, ok := delta["reasoning_content"].(string); ok && rc != "" {
			reasoningSb.WriteString(rc)
			if onChunk != nil {
				onChunk("thought_chunk", rc)
			}
		} else if rc, ok := delta["reasoning"].(string); ok && rc != "" {
			reasoningSb.WriteString(rc)
			if onChunk != nil {
				onChunk("thought_chunk", rc)
			}
		}

		// 正文内容片段
		if c, ok := delta["content"].(string); ok && c != "" {
			contentSb.WriteString(c)
			if onChunk != nil {
				onChunk("content_chunk", c)
			}
		}

		// 工具调用片段
		if tcs, ok := delta["tool_calls"].([]any); ok {
			for _, tcRaw := range tcs {
				tcMap, ok := tcRaw.(map[string]any)
				if !ok {
					continue
				}
				idx := 0
				if fIdx, ok := tcMap["index"].(float64); ok {
					idx = int(fIdx)
				}
				td, exists := toolCallsMap[idx]
				if !exists {
					td = &toolCallDelta{Index: idx}
					toolCallsMap[idx] = td
				}
				if id, ok := tcMap["id"].(string); ok && id != "" {
					td.ID = id
				}
				if fn, ok := tcMap["function"].(map[string]any); ok {
					if name, ok := fn["name"].(string); ok && name != "" {
						td.Name += name
					}
					if args, ok := fn["arguments"].(string); ok && args != "" {
						td.ArgChunk.WriteString(args)
					}
				}
			}
		}
	}

	msg.Content = contentSb.String()
	reasoning = reasoningSb.String()
	if reasoning != "" {
		log.Printf("[CMDB助手 LLM思考过程]:\n%s", reasoning)
	}

	if len(toolCallsMap) > 0 {
		var toolCalls []any
		for i := 0; i < len(toolCallsMap); i++ {
			if td, ok := toolCallsMap[i]; ok {
				tc := map[string]any{
					"id":   td.ID,
					"type": "function",
					"function": map[string]any{
						"name":      td.Name,
						"arguments": td.ArgChunk.String(),
					},
				}
				toolCalls = append(toolCalls, tc)
			}
		}
		msg.ToolCalls = toolCalls
	}

	return msg, reasoning, scanner.Err()
}

// extractToolCall 解析 tool_calls 中的单个函数调用
func extractToolCall(tc map[string]any) (id, name string, args map[string]any, ok bool) {
	fn, _ := tc["function"].(map[string]any)
	id, _ = tc["id"].(string)
	name, _ = fn["name"].(string)
	if name == "" {
		return "", "", nil, false
	}
	argsStr, _ := fn["arguments"].(string)
	if argsStr != "" {
		_ = json.Unmarshal([]byte(argsStr), &args)
	}
	return id, name, args, true
}

// ---------- 工具分发器 ----------

// dispatchTool 根据工具名与参数执行对应查询，返回给 LLM 的文本结果
func dispatchTool(userID, toolName string, args map[string]any) ToolResult {
	res := ToolResult{ToolName: toolName}
	switch toolName {
	case "global_search":
		content, report := toolGlobalSearch(stringArg(args, "query"), intArg(args, "limit", 10))
		res.Content, res.Review = content, report
	case "list_model_meta":
		res.Content = toolListModelMeta(stringArg(args, "model_name"))
	case "search_model_instances":
		content, errStr := toolSearchInstances(userID, stringArg(args, "model_name"), stringArg(args, "filters"), intArg(args, "limit", 20))
		res.Content, res.Error = content, errStr
	case "count_model_instances":
		content, report := toolCountInstances(userID, stringArg(args, "model_name"), stringArg(args, "keyword"), stringArg(args, "filters"))
		res.Content, res.Review = content, report
	case "query_relations":
		content, errStr := toolQueryRelations(userID, stringArg(args, "model_name"), stringArg(args, "keyword"), stringArg(args, "direction"))
		res.Content, res.Error = content, errStr
	case "search_docs":
		res.Content = toolSearchDocs(stringArg(args, "query"), intArg(args, "top_k", 3))
	case "dedup_review":
		content, report := toolDedupReview(stringArg(args, "items"), stringArg(args, "keyword"), listArg(args, "model_names"))
		res.Content, res.Review = content, report
	default:
		res.Error = fmt.Sprintf("未知工具: %s", toolName)
	}
	if res.Error != "" {
		res.Content = "工具执行出错: " + res.Error
	}
	return res
}

func stringArg(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func intArg(args map[string]any, key string, def int) int {
	switch v := args[key].(type) {
	case float64:
		return int(v)
	case string:
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n
		}
	}
	return def
}

// listArg 解析字符串数组参数，兼容 JSON 数组（["A","B"]）与逗号分隔（A,B）两种写法。
func listArg(args map[string]any, key string) []string {
	raw, ok := args[key]
	if !ok {
		return nil
	}
	if arr, ok := raw.([]any); ok {
		var out []string
		for _, v := range arr {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	s := strings.TrimSpace(fmt.Sprint(raw))
	if s == "" || s == "<nil>" {
		return nil
	}
	if strings.HasPrefix(s, "[") {
		var out []string
		if err := json.Unmarshal([]byte(s), &out); err == nil {
			var cleaned []string
			for _, v := range out {
				if v = strings.TrimSpace(v); v != "" {
					cleaned = append(cleaned, v)
				}
			}
			return cleaned
		}
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// ---------- 工具实现 ----------

// 通用：把模型名（中文名 / model_id / id）解析为 ModelInfo
func resolveModelInfo(name string) (ModelInfo, bool) {
	models, err := getAssistantModelList()
	if err != nil {
		return ModelInfo{}, false
	}
	for _, m := range models {
		if name == "" {
			return m, true
		}
		if strings.EqualFold(m.Name, name) || strings.EqualFold(m.ModelID, name) || m.ID == name {
			return m, true
		}
	}
	// 模糊匹配
	for _, m := range models {
		if strings.Contains(m.Name, name) || strings.Contains(m.ModelID, name) {
			return m, true
		}
	}
	return ModelInfo{}, false
}

// toolGlobalSearch 全库跨模型模糊检索配置项实例

// normalizeSearchKeyword 规范化搜索关键词（处理网段/CIDR前缀，如 10.105.0.0 或 10.105.0.0/16 -> 10.105.）
func normalizeSearchKeyword(kw string) string {
	kw = strings.TrimSpace(kw)
	if kw == "" {
		return ""
	}
	if strings.Contains(kw, "/") {
		parts := strings.Split(kw, "/")
		ip := parts[0]
		cidr := parts[1]
		ipParts := strings.Split(ip, ".")
		if (cidr == "16" || cidr == "8") && len(ipParts) >= 2 {
			return ipParts[0] + "." + ipParts[1] + "."
		} else if cidr == "24" && len(ipParts) >= 3 {
			return ipParts[0] + "." + ipParts[1] + "." + ipParts[2] + "."
		}
		return ip
	}
	ipParts := strings.Split(kw, ".")
	if len(ipParts) == 4 {
		if ipParts[2] == "0" && ipParts[3] == "0" {
			return ipParts[0] + "." + ipParts[1] + "."
		}
		if ipParts[3] == "0" {
			return ipParts[0] + "." + ipParts[1] + "." + ipParts[2] + "."
		}
	}
	return kw
}

func toolGlobalSearch(query string, limit int) (string, *DedupReviewReport) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "请输入要搜索的关键词", nil
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 30 {
		limit = 30
	}
	models, err := getAssistantModelList()
	if err != nil {
		return "获取模型列表失败: " + err.Error(), nil
	}

	kw := normalizeSearchKeyword(query)
	likePattern := "%" + kw + "%"

	type matchItem struct {
		ModelName  string         `json:"model_name"`
		ModelID    string         `json:"model_id"`
		InstanceID string         `json:"instance_id"`
		Data       map[string]any `json:"fields"`
	}

	type modelSearchResult struct {
		items []matchItem
		count int
		model ModelInfo
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 并发查询所有模型表（带 Worker Pool 限制并发数）
	concurrency := 8
	if len(models) < concurrency {
		concurrency = len(models)
	}
	taskChan := make(chan ModelInfo, len(models))
	resChan := make(chan modelSearchResult, len(models))

	for _, m := range models {
		taskChan <- m
	}
	close(taskChan)

	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for m := range taskChan {
				select {
				case <-ctx.Done():
					return
				default:
				}

				var fields []map[string]any
				_ = json.Unmarshal([]byte(m.Fields), &fields)

				tbl := quoteIdent(m.TableName)
				var mCount int
				err := DB.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE model_definition_id=$1 AND (data::text ILIKE $2 OR id::text ILIKE $2)", tbl), m.ID, likePattern).Scan(&mCount)
				if err != nil || mCount == 0 {
					resChan <- modelSearchResult{count: 0}
					continue
				}

				var items []matchItem
				rows, err := DB.QueryContext(ctx, fmt.Sprintf("SELECT id, data::text FROM %s WHERE model_definition_id=$1 AND (data::text ILIKE $2 OR id::text ILIKE $2) LIMIT %d", tbl, limit), m.ID, likePattern)
				if err == nil {
					for rows.Next() {
						var id, dataText string
						if err := rows.Scan(&id, &dataText); err != nil {
							continue
						}
						var dm map[string]any
						if err := json.Unmarshal([]byte(dataText), &dm); err != nil {
							continue
						}
						relabeled := relabelData(dm, fields)
						items = append(items, matchItem{
							ModelName:  m.Name,
							ModelID:    m.ModelID,
							InstanceID: id,
							Data:       relabeled,
						})
					}
					rows.Close()
				}
				resChan <- modelSearchResult{items: items, count: mCount, model: m}
			}
		}()
	}

	wg.Wait()
	close(resChan)

	var results []matchItem
	totalMatched := 0
	var hitModels []ModelInfo
	for res := range resChan {
		totalMatched += res.count
		if res.count > 0 && res.model.Name != "" {
			hitModels = append(hitModels, res.model)
		}
		if len(results) < limit && len(res.items) > 0 {
			remain := limit - len(results)
			if len(res.items) > remain {
				results = append(results, res.items[:remain]...)
			} else {
				results = append(results, res.items...)
			}
		}
	}

	// 将主键ID完全匹配的记录置顶
	cleanQuery := strings.TrimSpace(query)
	sort.SliceStable(results, func(i, j int) bool {
		if strings.EqualFold(results[i].InstanceID, cleanQuery) && !strings.EqualFold(results[j].InstanceID, cleanQuery) {
			return true
		}
		return false
	})

	if totalMatched == 0 {
		return fmt.Sprintf("在所有 CMDB 模型中未检索到包含「%s」的实例记录（共 0 条）。", query), nil
	}

	outMap := map[string]any{
		"query":          query,
		"total_matched":  totalMatched,
		"returned_count": len(results),
		"has_more":       totalMatched > len(results),
		"note":           fmt.Sprintf("全库实际匹配到 %d 条记录，此处返回前 %d 条样例详情（若需统计总数请以 total_matched: %d 为准）。", totalMatched, len(results), totalMatched),
		"items":          results,
	}

	// 自动复核：命中模型横跨多个时，total_matched 是各模型相加，
	// 同一实体登记在多个模型里会被重复计数，这里补一份去重结论。
	var reviewReport *DedupReviewReport
	if len(hitModels) >= 2 {
		var refs []dedupInstanceRef
		for _, m := range hitModels {
			refs = append(refs, dedupCollectFromModel(m, likePattern)...)
		}
		reviewReport = maybeAutoReviewDuplicates(refs, models)
		if reviewReport != nil {
			dedupTotal := totalMatched - reviewReport.DuplicateCount
			outMap["total_matched_dedup"] = dedupTotal
			outMap["raw_total"] = totalMatched
			outMap["duplicate_count"] = reviewReport.DuplicateCount
			outMap["ambiguous_count"] = len(reviewReport.Ambiguous)
			outMap["duplicate_review"] = dedupAggregates(reviewReport)
			outMap["review_detail"] = dedupTextForLLM(reviewReport, 3)
			outMap["note"] = fmt.Sprintf("全库各模型相加匹配 %d 条；扣除跨模型重复后为 %d 条。%s",
				totalMatched, dedupTotal, reviewReport.Note)
		}
	}

	b, _ := json.MarshalIndent(outMap, "", "  ")
	return string(b), reviewReport
}

func modelMetaText(m ModelInfo) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("模型: %s (model_id: %s, 表: %s)\n", m.Name, m.ModelID, m.TableName))
	if m.NullAlert {
		var alertFields []string
		_ = json.Unmarshal([]byte(m.NullAlertFields), &alertFields)
		sb.WriteString(fmt.Sprintf("空值告警: 已开启 (模式: %s, 频率: %d小时/次, 监控字段: %v)\n", m.NullAlertMode, m.NullAlertIntervalHours, alertFields))
	} else {
		sb.WriteString("空值告警: 未开启\n")
	}
	sb.WriteString("字段:\n")
	var fields []map[string]any
	if json.Unmarshal([]byte(m.Fields), &fields) == nil {
		for _, f := range fields {
			fname, _ := f["name"].(string)
			flabel, _ := f["label"].(string)
			ftype, _ := f["type"].(string)
			if flabel == "" {
				flabel = fname
			}
			var extraTags []string
			if fa, hasFA := f["field_alert"].(map[string]any); hasFA && fa != nil {
				if enabled, _ := fa["enabled"].(bool); enabled {
					extraTags = append(extraTags, "已开启字段告警")
				}
			}
			if ftype == "relation" {
				if rel, ok := f["relation"].(map[string]any); ok {
					tid, _ := rel["model_id"].(string)
					rt, _ := rel["relation_type"].(string)
					tagStr := ""
					if len(extraTags) > 0 {
						tagStr = " [" + strings.Join(extraTags, ", ") + "]"
					}
					sb.WriteString(fmt.Sprintf("  - %s (%s) [关系->%s %s]%s\n", flabel, fname, rt, tid, tagStr))
					continue
				}
			}
			tagStr := ""
			if len(extraTags) > 0 {
				tagStr = " [" + strings.Join(extraTags, ", ") + "]"
			}
			sb.WriteString(fmt.Sprintf("  - %s (%s) [%s]%s\n", flabel, fname, ftype, tagStr))
		}
	}
	return sb.String()
}

func toolListModelMeta(name string) string {
	models, err := getAssistantModelList()
	if err != nil {
		return "获取模型列表失败: " + err.Error()
	}
	if name != "" {
		if m, ok := resolveModelInfo(name); ok {
			return modelMetaText(m)
		}
		return fmt.Sprintf("未找到模型「%s」。可用的模型有: %s", name, modelNames(models))
	}
	if len(models) == 0 {
		return "系统中暂无模型。"
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("系统共有 %d 个模型:\n", len(models)))
	for _, m := range models {
		var alertDescs []string
		if m.NullAlert {
			var alertFields []string
			_ = json.Unmarshal([]byte(m.NullAlertFields), &alertFields)
			alertDescs = append(alertDescs, fmt.Sprintf("已开启空值告警(字段: %v)", alertFields))
		}
		var fields []map[string]any
		if json.Unmarshal([]byte(m.Fields), &fields) == nil {
			var faFields []string
			for _, f := range fields {
				if fa, hasFA := f["field_alert"].(map[string]any); hasFA && fa != nil {
					if enabled, _ := fa["enabled"].(bool); enabled {
						fname, _ := f["name"].(string)
						flabel, _ := f["label"].(string)
						if flabel == "" {
							flabel = fname
						}
						faFields = append(faFields, fmt.Sprintf("%s(%s)", flabel, fname))
					}
				}
			}
			if len(faFields) > 0 {
				alertDescs = append(alertDescs, fmt.Sprintf("已开启字段告警(字段: %v)", faFields))
			}
		}

		suffix := ""
		if len(alertDescs) > 0 {
			suffix = " [" + strings.Join(alertDescs, ", ") + "]"
		}
		sb.WriteString(fmt.Sprintf("- %s (model_id: %s)%s\n", m.Name, m.ModelID, suffix))
	}
	return sb.String()
}

func modelNames(models []ModelInfo) string {
	var names []string
	for _, m := range models {
		names = append(names, m.Name+"("+m.ModelID+")")
	}
	return strings.Join(names, ", ")
}

// toolSearchInstances 复用 /api/model-instances 的查询逻辑（内部调用），返回结构化 JSON 文本
func toolSearchInstances(userID, modelName, filtersJSON string, limit int) (string, string) {
	m, ok := resolveModelInfo(modelName)
	if !ok {
		return "", fmt.Sprintf("模型「%s」不存在", modelName)
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tableName := m.TableName
	_ = ensurePerInstanceTable(ctx, tableName)

	var conditions []string
	var args []any
	argIdx := 1
	args = append(args, m.ID)
	conditions = append(conditions, fmt.Sprintf("t.model_definition_id=$%d", argIdx))
	argIdx++

	var fields []map[string]any
	json.Unmarshal([]byte(m.Fields), &fields)

	// 解析 filters JSON: [{"field":"..","operator":"..","value":".."}]
	if filtersJSON != "" {
		var items []map[string]any
		if err := json.Unmarshal([]byte(filtersJSON), &items); err == nil {
			for _, item := range items {
				fieldName := strings.TrimSpace(fmt.Sprintf("%v", item["field"]))
				if fieldName == "" {
					continue
				}
				op := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", item["operator"])))
				if op == "" {
					op = "eq"
				}
				val := fmt.Sprintf("%v", item["value"])
				if b, ok := item["value"].(bool); ok {
					val = fmt.Sprintf("%v", b)
				}

				// 把中文标签 / 任意大小写解析为字段JSON键
				actualField := resolveFieldKey(fields, fieldName)
				if actualField != "" {
					buildFieldCondition(&conditions, &args, &argIdx, actualField, fieldTypeOf(fields, actualField), op, val)
					continue
				}
				// system fields
				lower := strings.ToLower(fieldName)
				switch lower {
				case "status":
					buildFieldCondition(&conditions, &args, &argIdx, "status", "boolean", op, val)
				case "id", "instanceid", "instance_id", "uuid":
					switch op {
					case "like", "contains":
						conditions = append(conditions, fmt.Sprintf("t.id::text ILIKE $%d", argIdx))
						args = append(args, "%"+val+"%")
						argIdx++
					case "in":
						var ids []string
						if arr, ok := item["value"].([]any); ok {
							for _, a := range arr {
								ids = append(ids, fmt.Sprint(a))
							}
						} else if arr, ok := item["value"].([]string); ok {
							ids = arr
						} else {
							ids = strings.Split(val, ",")
						}
						if len(ids) > 0 {
							conditions = append(conditions, fmt.Sprintf("t.id::text = ANY($%d)", argIdx))
							args = append(args, pq.Array(ids))
							argIdx++
						}
					default:
						if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
							var ids []string
							if err := json.Unmarshal([]byte(val), &ids); err == nil && len(ids) > 0 {
								conditions = append(conditions, fmt.Sprintf("t.id::text = ANY($%d)", argIdx))
								args = append(args, pq.Array(ids))
								argIdx++
								break
							}
						}
						conditions = append(conditions, fmt.Sprintf("t.id=$%d", argIdx))
						args = append(args, val)
						argIdx++
					}
				}
			}
		} else {
			return "", "filters 参数不是合法的 JSON 数组"
		}
	}

	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM %s t WHERE %s`, quoteIdent(tableName), strings.Join(conditions, " AND "))
	var totalMatched int
	_ = DB.QueryRowContext(ctx, countQuery, args...).Scan(&totalMatched)

	query := fmt.Sprintf(
		`SELECT t.id, t.data::text AS data FROM %s t WHERE %s ORDER BY t.created_at DESC LIMIT $%d`,
		quoteIdent(tableName), strings.Join(conditions, " AND "), argIdx)
	args = append(args, limit)

	rows, err := DB.QueryContext(ctx, query, args...)
	if err != nil {
		return "", "查询失败: " + err.Error()
	}
	defer rows.Close()

	type inst struct {
		ID   string         `json:"id"`
		Data map[string]any `json:"data"`
	}
	var results []inst
	for rows.Next() {
		var id, dataStr string
		if err := rows.Scan(&id, &dataStr); err != nil {
			continue
		}
		var data map[string]any
		json.Unmarshal([]byte(dataStr), &data)
		// 字段键转中文标签，便于 LLM 理解
		data = relabelData(data, fields)
		results = append(results, inst{ID: id, Data: data})
	}
	if results == nil {
		results = []inst{}
	}
	if totalMatched == 0 {
		return fmt.Sprintf("模型「%s」下没有符合条件的数据（共 0 条）。", m.Name), ""
	}
	out, _ := json.Marshal(map[string]any{
		"model_name":     m.Name,
		"model_id":       m.ModelID,
		"total_matched":  totalMatched,
		"returned_count": len(results),
		"has_more":       totalMatched > len(results),
		"note":           fmt.Sprintf("数据库中实际匹配总数为 %d 条（统计数量请以 total_matched: %d 为准），此处受前端性能保护最多展示前 %d 条（上限50条）。若总数 > 50 或数据过多，请在回答中明确提醒用户：当前仅展示前 %d 条，更多/完整数据可前往「%s」模型页面查看完整实例列表。", totalMatched, totalMatched, len(results), len(results), m.Name),
		"results":        results,
	})
	return string(out), ""
}

func fieldTypeOf(fields []map[string]any, name string) string {
	for _, f := range fields {
		fn, _ := f["name"].(string)
		if fn == name {
			t, _ := f["type"].(string)
			return t
		}
	}
	return "string"
}

// resolveFieldKey 将中文标签或 JSON 键解析为字段 JSON 键；找不到返回 ""
func resolveFieldKey(fields []map[string]any, labelOrKey string) string {
	l := strings.ToLower(strings.TrimSpace(labelOrKey))
	for _, f := range fields {
		fn, _ := f["name"].(string)
		fl, _ := f["label"].(string)
		if fn != "" && (strings.EqualFold(fn, labelOrKey) || strings.ToLower(fn) == l) {
			return fn
		}
		if fl != "" && (strings.EqualFold(fl, labelOrKey) || strings.ToLower(fl) == l) {
			return fn
		}
		if strings.Contains(strings.ToLower(fl), l) || strings.Contains(strings.ToLower(fn), l) {
			return fn
		}
	}
	return ""
}

// relabelData 把 data 的字段 JSON 键映射为中文标签（用于 LLM 阅读）
func relabelData(data map[string]any, fields []map[string]any) map[string]any {
	labelMap := buildFieldLabelMap(fields)
	out := make(map[string]any, len(data))
	for k, v := range data {
		label := labelMap[k]
		if label == "" {
			label = k
		}
		out[label] = v
	}
	return out
}

func toolCountInstances(userID, modelName, keyword, filtersJSON string) (string, *DedupReviewReport) {
	models, err := getAssistantModelList()
	if err != nil {
		return "获取模型列表失败: " + err.Error(), nil
	}

	keyword = strings.TrimSpace(keyword)
	filtersJSON = strings.TrimSpace(filtersJSON)

	// Case 1: 指定了具体模型
	if modelName != "" {
		m, ok := resolveModelInfo(modelName)
		if !ok {
			return fmt.Sprintf("模型「%s」不存在", modelName), nil
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		var conditions []string
		var args []any
		argIdx := 1
		args = append(args, m.ID)
		conditions = append(conditions, fmt.Sprintf("t.model_definition_id=$%d", argIdx))
		argIdx++

		var fields []map[string]any
		_ = json.Unmarshal([]byte(m.Fields), &fields)

		if keyword != "" {
			kw := normalizeSearchKeyword(keyword)
			conditions = append(conditions, fmt.Sprintf("t.data::text ILIKE $%d", argIdx))
			args = append(args, "%"+kw+"%")
			argIdx++
		}

		if filtersJSON != "" {
			var items []map[string]any
			if err := json.Unmarshal([]byte(filtersJSON), &items); err == nil {
				for _, item := range items {
					fieldName := strings.TrimSpace(fmt.Sprintf("%v", item["field"]))
					if fieldName == "" {
						continue
					}
					op := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", item["operator"])))
					if op == "" {
						op = "eq"
					}
					val := fmt.Sprintf("%v", item["value"])
					if b, ok := item["value"].(bool); ok {
						val = fmt.Sprintf("%v", b)
					}
					actualField := resolveFieldKey(fields, fieldName)
					if actualField != "" {
						buildFieldCondition(&conditions, &args, &argIdx, actualField, fieldTypeOf(fields, actualField), op, val)
					}
				}
			}
		}

		query := fmt.Sprintf("SELECT COUNT(*) FROM %s t WHERE %s", quoteIdent(m.TableName), strings.Join(conditions, " AND "))
		var count int
		if err := DB.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
			return "统计失败: " + err.Error(), nil
		}

		out, _ := json.Marshal(map[string]any{
			"model_name":  m.Name,
			"model_id":    m.ModelID,
			"keyword":     keyword,
			"total_count": count,
			"note":        fmt.Sprintf("模型「%s」中匹配条件的总数量为 %d 台/条。", m.Name, count),
		})

		// —— 跨模型重复复核 ——
		// 单张表只反映本模型的条数。同一批实体往往还登记在「唯一字段名集合相同」的其它模型里
		// （典型：主机OS[uuid] 与 虚拟机[uuid] 存了同一批机器），所以这里同时给出两个口径：
		//   1) SQL 精确统计的唯一标识重叠数（重复量下限，不受明细复核条数上限影响）；
		//   2) 拉取两侧详情逐字段比对后，确认一致的（合并）与取值冲突的（歧义，不合并）。
		if peers := dedupFindCounterpartModels(models, m); len(peers) > 0 {
			overlapTotal, overlapPer := dedupIdentityOverlap(m, peers)
			if overlapTotal > 0 {
				baseRefs := dedupCollectFromModelFiltered(m, conditions, args)
				var refs []dedupInstanceRef
				refs = append(refs, baseRefs...)
				peerStats := make([]map[string]any, 0, len(peers))
				peerSum := 0
				for _, p := range peers {
					pt := dedupCountModel(p, keyword)
					refs = append(refs, dedupCollectByPeers(p, baseRefs)...)
					peerSum += pt
					peerStats = append(peerStats, map[string]any{
						"model_name":       p.Name,
						"total_count":      pt,
						"identity_overlap": overlapPer[p.Name],
					})
				}
				report := reviewInstances(refs, models)
				report.IdentityOverlap = overlapTotal
				report.Sampled = dedupRefsTruncated(refs)
				report.finalize()

				// 明细复核没发现可合并/歧义的记录（例如候选被条数上限截断而落空）时，
				// 不改写统计口径，只把唯一标识重叠这一事实附在原结果上。
				if report.DuplicateCount == 0 && len(report.Ambiguous) == 0 {
					noFindings, _ := json.Marshal(map[string]any{
						"model_name":       m.Name,
						"model_id":         m.ModelID,
						"keyword":          keyword,
						"total_count":      count,
						"identity_overlap": overlapTotal,
						"note": fmt.Sprintf("模型「%s」匹配 %d 条；另有 %d 条唯一标识相同的记录登记在其他模型中，但本次未能核对到可确认一致的明细，数量按本模型口径给出。",
							m.Name, count, overlapTotal),
					})
					return string(noFindings), nil
				}

				// 只有本模型自身数量的口径也保留，避免把「模型有多少条」答成「全局有多少台」
				unionCount := count + peerSum - report.DuplicateCount
				payload := map[string]any{
					"model_name":         m.Name,
					"model_id":           m.ModelID,
					"keyword":            keyword,
					"model_count":        count,
					"counterpart_models": peerStats,
					"identity_overlap":   overlapTotal,
					"duplicate_count":    report.DuplicateCount,
					"ambiguous_count":    len(report.Ambiguous),
					"union_count":        unionCount,
					"duplicate_review":   dedupAggregates(report),
					"review_detail":      dedupTextForLLM(report, 3),
					"note": fmt.Sprintf("模型「%s」自身 %d 条；另有 %d 条登记在唯一标识相同的其它模型中，其中 %d 条经逐字段比对确认是同一条数据（已合并），%d 组存在字段冲突（未合并）。"+
						"问「本模型有多少」答 model_count=%d；问「一共/实际有多少台设备」答 union_count=%d。%s",
						m.Name, count, overlapTotal, report.DuplicateCount, len(report.Ambiguous), count, unionCount, report.Note),
				}
				b, _ := json.Marshal(payload)
				return string(b), report
			}
		}
		return string(out), nil
	}

	// Case 2: 未指定模型，但指定了关键词（全库带关键词统计）
	if keyword != "" {
		type modelCount struct {
			ModelName string `json:"model_name"`
			ModelID   string `json:"model_id"`
			Count     int    `json:"count"`
		}
		var breakdown []modelCount
		totalAll := 0
		likePattern := "%" + keyword + "%"
		var hitModels []ModelInfo

		for _, m := range models {
			tbl := quoteIdent(m.TableName)
			var count int
			_ = DB.QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE model_definition_id=$1 AND (data::text ILIKE $2 OR id::text ILIKE $2)", tbl), m.ID, likePattern).Scan(&count)
			if count > 0 {
				breakdown = append(breakdown, modelCount{
					ModelName: m.Name,
					ModelID:   m.ModelID,
					Count:     count,
				})
				totalAll += count
				hitModels = append(hitModels, m)
			}
		}

		out, _ := json.Marshal(map[string]any{
			"keyword":     keyword,
			"total_count": totalAll,
			"breakdown":   breakdown,
			"note":        fmt.Sprintf("全库中包含关键词「%s」的实例总数量为 %d 台/条。", keyword, totalAll),
		})

		// 自动复核：命中多个模型时，各模型相加可能把登记在不同模型里的同一实体重复计数
		if len(hitModels) >= 2 {
			var refs []dedupInstanceRef
			for _, m := range hitModels {
				refs = append(refs, dedupCollectFromModel(m, likePattern)...)
			}
			if report := maybeAutoReviewDuplicates(refs, models); report != nil {
				dedupTotal := totalAll - report.DuplicateCount
				extended, _ := json.Marshal(map[string]any{
					"keyword":          keyword,
					"total_count":      dedupTotal,
					"raw_total":        totalAll,
					"duplicate_count":  report.DuplicateCount,
					"ambiguous_count":  len(report.Ambiguous),
					"breakdown":        breakdown,
					"duplicate_review": dedupAggregates(report),
					"review_detail":    dedupTextForLLM(report, 3),
					"note": fmt.Sprintf("包含关键词「%s」的实例各模型相加为 %d 条，扣除跨模型重复后为 %d 条。%s",
						keyword, totalAll, dedupTotal, report.Note),
				})
				return string(extended), report
			}
		}
		return string(out), nil
	}

	// Case 3: 未指定模型，未指定关键词 -> 全库各模型汇总
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("系统共有 %d 个模型，各模型数据量如下:\n", len(models)))
	for _, m := range models {
		var count int
		_ = DB.QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE model_definition_id=$1", quoteIdent(m.TableName)), m.ID).Scan(&count)
		sb.WriteString(fmt.Sprintf("- %s (%s): %d 条\n", m.Name, m.ModelID, count))
	}
	// 附加全局跨模型重复概览：只用 DISTINCT 唯一键比对，不拉整行数据，代价可控
	if overview := dedupGlobalOverlapOverview(models); overview != "" {
		sb.WriteString("\n" + overview)
	}
	return sb.String(), nil
}

// toolQueryRelations 查询某实例的关联链路（影响范围）。
// 复用 GetLinkImpact 的稳定模式：读取起始实例 data 中的关系字段，解析指向的目标实例；
// reverse 方向额外扫描所有模型表中指向起始实例的关系引用。
// direction: forward / reverse / both。默认 both —— 同时查询正向与反向并合并去重统计，
// 避免像「学生↔教师」这种关系实际存于对端(多值)时，只查单向导致漏算。
func toolQueryRelations(userID, modelName, keyword, direction string) (string, string) {
	switch direction {
	case "forward", "reverse", "both":
	default:
		direction = "both"
	}
	if keyword == "" {
		return "", "缺少要查询的实例关键词"
	}
	models, err := getAssistantModelList()
	if err != nil {
		return "", "获取模型列表失败: " + err.Error()
	}
	m, ok := resolveModelInfo(modelName)
	if !ok {
		return "", fmt.Sprintf("模型「%s」不存在", modelName)
	}

	type chainNode struct {
		InstanceID string `json:"instance_id"`
		ModelName  string `json:"model_name"`
		Label      string `json:"label"`
	}
	type chainEdge struct {
		SourceInstanceID string `json:"source_instance_id"`
		SourceLabel      string `json:"source_label"`
		RelationField    string `json:"relation_field"`
		TargetInstanceID string `json:"target_instance_id"`
		TargetLabel      string `json:"target_label"`
		Direction        string `json:"direction"` // forward: 起始→对端；reverse: 对端→起始
	}

	var edges []chainEdge
	// connected: 与起始实例直接相关的对端实例（去重）；保持插入顺序
	connectedOrder := []string{}
	connected := map[string]chainNode{}
	edgeSeen := map[string]bool{}

	// 1. 找到起始实例
	table := quoteIdent(m.TableName)
	var startID, startData string
	err = DB.QueryRow(fmt.Sprintf("SELECT id, data::text FROM %s WHERE model_definition_id=$1 AND data::text ILIKE $2 ORDER BY created_at DESC LIMIT 1", table), m.ID, "%"+keyword+"%").Scan(&startID, &startData)
	if err != nil {
		return "", fmt.Sprintf("在模型「%s」中未找到匹配「%s」的实例", m.Name, keyword)
	}
	var startMap map[string]any
	json.Unmarshal([]byte(startData), &startMap)
	startLabel := firstNonEmptyStr(startMap)
	targetLabelCache := map[string]string{startID: startLabel}

	addConnected := func(n chainNode) {
		if n.InstanceID == "" || n.InstanceID == startID {
			return // 起始实例自身不计入对端
		}
		if _, exists := connected[n.InstanceID]; exists {
			return
		}
		connected[n.InstanceID] = n
		connectedOrder = append(connectedOrder, n.InstanceID)
	}
	addEdge := func(e chainEdge) {
		key := e.SourceInstanceID + "\x00" + e.RelationField + "\x00" + e.TargetInstanceID + "\x00" + e.Direction
		if edgeSeen[key] {
			return
		}
		edgeSeen[key] = true
		edges = append(edges, e)
	}

	modelTableByDefID := map[string]string{} // model_definition_id -> table name
	modelNameByDefID := map[string]string{}  // model_definition_id -> model name
	relationFieldsByDefID := map[string][]map[string]any{}
	primaryFieldByDefID := map[string]string{} // 模型的显式主字段/唯一字段
	for _, mm := range models {
		modelTableByDefID[mm.ID] = quoteIdent(mm.TableName)
		modelNameByDefID[mm.ID] = mm.Name
		var fl []map[string]any
		if json.Unmarshal([]byte(mm.Fields), &fl) == nil {
			var rels []map[string]any
			for _, f := range fl {
				if t, _ := f["type"].(string); t == "relation" {
					rels = append(rels, f)
				}
				if primaryFieldByDefID[mm.ID] == "" {
					fn, _ := f["name"].(string)
					ft, _ := f["type"].(string)
					isAuto, _ := f["auto_generated"].(bool)
					if !isAuto && ft != "relation" && fn != "id" && fn != "" {
						primaryFieldByDefID[mm.ID] = fn
					}
				}
			}
			relationFieldsByDefID[mm.ID] = rels
		}
	}

	resolveLabel := func(instID, defID string) string {
		if v, ok := targetLabelCache[instID]; ok {
			return v
		}
		tbl := modelTableByDefID[defID]
		var d string
		if tbl != "" {
			_ = DB.QueryRow(fmt.Sprintf("SELECT data::text FROM %s WHERE id=$1", tbl), instID).Scan(&d)
		}
		var dm map[string]any
		json.Unmarshal([]byte(d), &dm)
		// 1. 优先按模型设定的主字段/第一有效属性取值
		if pfn := primaryFieldByDefID[defID]; pfn != "" {
			if pv := dm[pfn]; pv != nil && fmt.Sprint(pv) != "" {
				res := fmt.Sprint(pv)
				targetLabelCache[instID] = res
				return res
			}
		}
		// 2. 匹配常见命名/标识字段
		for _, key := range []string{"name", "hostname", "ip", "ip_address", "title", "device_name", "os_name", "instance_name"} {
			if v := dm[key]; v != nil && fmt.Sprint(v) != "" {
				res := fmt.Sprint(v)
				targetLabelCache[instID] = res
				return res
			}
		}
		// 3. 兜底取非空字段（排除纯数字序号等弱标识，优先取有意义的字符串）
		label := firstNonEmptyStr(dm)
		if label == "" {
			label = instID
		}
		targetLabelCache[instID] = label
		return label
	}

	forwardCount := 0
	reverseCount := 0

	// 正向：沿起始实例的关系字段到目标实例
	if direction == "forward" || direction == "both" {
		for _, f := range relationFieldsByDefID[m.ID] {
			rel, _ := f["relation"].(map[string]any)
			if rel == nil {
				continue
			}
			fieldName, _ := f["name"].(string)
			fieldLabel, _ := f["label"].(string)
			if fieldLabel == "" {
				fieldLabel = fieldName
			}
			targetDefID, _ := rel["model_id"].(string)
			targetModelName := modelNameByDefID[targetDefID]
			if targetModelName == "" {
				targetModelName = targetDefID
			}

			fieldVal := startMap[fieldName]
			var targetIDs []string
			switch v := fieldVal.(type) {
			case string:
				if v != "" {
					targetIDs = append(targetIDs, v)
				}
			case []any:
				for _, it := range v {
					if s, ok := it.(string); ok && s != "" {
						targetIDs = append(targetIDs, s)
					}
				}
			}
			for _, tid := range targetIDs {
				if tid == "" || tid == startID {
					continue
				}
				tlab := resolveLabel(tid, targetDefID)
				addConnected(chainNode{InstanceID: tid, ModelName: targetModelName, Label: tlab})
				addEdge(chainEdge{
					SourceInstanceID: startID, SourceLabel: startLabel,
					RelationField: fieldLabel, TargetInstanceID: tid, TargetLabel: tlab,
					Direction: "forward",
				})
				forwardCount++
			}
		}
	}

	// 反向：找出哪些实例的关系字段指向起始实例
	if direction == "reverse" || direction == "both" {
		for _, mm := range models {
			for _, f := range relationFieldsByDefID[mm.ID] {
				rel, _ := f["relation"].(map[string]any)
				if rel == nil {
					continue
				}
				targetDefID, _ := rel["model_id"].(string)
				if targetDefID != m.ID {
					continue
				}
				fieldName, _ := f["name"].(string)
				fieldLabel, _ := f["label"].(string)
				if fieldLabel == "" {
					fieldLabel = fieldName
				}
				tbl := modelTableByDefID[mm.ID]
				rows, err := DB.Query(fmt.Sprintf("SELECT id, data::text FROM %s WHERE data->>$1=$2 OR data->$1 ? $2 LIMIT 500", tbl), fieldName, startID)
				if err != nil {
					continue
				}
				for rows.Next() {
					var srcID, srcData string
					if err := rows.Scan(&srcID, &srcData); err != nil {
						continue
					}
					if srcID == "" || srcID == startID {
						continue
					}
					var dm map[string]any
					json.Unmarshal([]byte(srcData), &dm)
					srcLabel := resolveLabel(srcID, mm.ID)
					if srcLabel == "<nil>" || srcLabel == "" {
						srcLabel = srcID
					}
					addConnected(chainNode{InstanceID: srcID, ModelName: mm.Name, Label: srcLabel})
					addEdge(chainEdge{
						SourceInstanceID: srcID, SourceLabel: srcLabel,
						RelationField: fieldLabel, TargetInstanceID: startID, TargetLabel: startLabel,
						Direction: "reverse",
					})
					reverseCount++
				}
				rows.Close()
			}
		}
	}

	if len(connected) == 0 {
		return fmt.Sprintf("实例「%s」未发现关联关系（正向、反向均无）。", startLabel), ""
	}

	// 组装节点列表：起始实例 + 所有去重后的对端实例
	nodes := []chainNode{{InstanceID: startID, ModelName: m.Name, Label: startLabel}}
	for _, id := range connectedOrder {
		nodes = append(nodes, connected[id])
	}

	out, _ := json.Marshal(map[string]any{
		"start":         startLabel,
		"start_model":   m.Name,
		"direction":     direction,
		"relation_type": "impact",
		"total_related": len(connected), // 正反向合并去重后的关联实例总数
		"forward_edges": forwardCount,
		"reverse_edges": reverseCount,
		"note":          "已同时统计正向(起始→对端)与反向(对端→起始)关系并去重；total_related 为该实例真实直接关联数量。",
		"nodes":         nodes,
		"edges":         edges,
	})
	return string(out), ""
}

func firstNonEmptyStr(m map[string]any) string {
	for _, key := range []string{"name", "hostname", "ip", "title", "device_name"} {
		if v, ok := m[key]; ok && fmt.Sprint(v) != "" {
			return fmt.Sprint(v)
		}
	}
	for k, v := range m {
		if k == "id" {
			continue
		}
		if s := fmt.Sprint(v); s != "" && s != "true" && s != "false" {
			return s
		}
	}
	return ""
}

// ---------- Agent 编排循环 ----------

const maxAgentRounds = 30

// AgentTimelineBlock 表示 Agent 对话过程中的单个内联块（文本片段或工具调用）
type AgentTimelineBlock struct {
	Type string `json:"type"` // "content" 或 "tool_call"
	Text string `json:"text,omitempty"`
	Data any    `json:"data,omitempty"`
}

// runAgentLoop 执行 ReAct 式编排：
//  1. 系统提示词 + 工具定义 → LLM
//  2. 若返回 tool_calls，逐个执行并把结果作为 tool 消息回喂
//  3. 直到 LLM 给出最终答案（无 tool_calls）或达到最大轮次
//
// 返回最终答案文本，执行过的工具轨迹，以及完整的时序块结构（供持久化与刷新回放）。
func runAgentLoop(ctx context.Context, userID, userQuery string, history []fcMessage, onTrace func(event, data string)) (string, string, []AgentTimelineBlock, error) {
	var (
		logBuilder     strings.Builder
		timelineBlocks []AgentTimelineBlock
		systemPrompt   = `你是CMDB智能助手。CMDB 是一个通用的企业级配置与自定义模型管理平台，系统不仅管理 IT 基础设施（主机、服务器、交换机、IP地址、IP段、机房、机柜等），还包含用户深度自定义的各类组织与业务模型（如：员工、部门、教师、学生、订单、商品、男人、女人等任意自定义配置项）。

核心准则（极其重要）：
1. 【严禁凭主观猜测模型是否存在，必须调用工具查询】：
   - 严禁凭传统刻板印象认为“CMDB 只有服务器/网络，没有员工/部门/自定义业务模型”，严禁在未调用工具前回复“CMDB 不支持/未建模/属于HR数据”！
   - 无论用户询问的是员工、部门、主机、IP 还是任意自定义名称，系统均已在数据库中建立了对应模型与实例，你必须始终通过调用工具获取真实数据！

核心准则（极其重要·关系类问题铁律）：
【凡是涉及“关系/关联/依赖/归属/上下级/师生/谁负责/谁的XX/有哪些/有几个”的问题，必须调用 query_relations(direction=both) 来获取答案，严禁仅凭 search_model_instances 或 global_search 返回的实例自身关系字段值就下结论！】
- 关键陷阱：关系字段在实例「自身 data 里往往只存单向、甚至只存了其中一个对端」，真实的多对关系常存储在【对端模型的多值关系字段】里。例如问「学生3有哪些老师」时，学生表的“关联(单)-教的学生”字段可能只有 1 个老师，但教师表里可能有多位老师的“教的学生”都包含学生3。只看学生3自身字段会严重漏算！
- 正确做法：调用 query_relations(model_name="学生表", keyword="学生3", direction="both")，以返回的 total_related（正反向合并去重的真实关联数量）和 nodes/edges（完整对端清单）为准作答。示例答案应为“学生3 有 2 位老师：教师1、教师2”，而不是只看字段得到 1 位。
- 严禁把“先 search_model_instances 看到字段里 1 个 ID”当成完整答案直接回复；只要问题属于关系类，就必须补调 query_relations(both)。

核心准则（极其重要）：
1. 【永远优先调用工具从 CMDB 查询，严禁讲网络理论，私自给出答案】：
   - 无论用户询问的是设备、主机、应用，还是网络/IP/网段（如「10.105.0.0 网段有多少 IP 地址」「10.105 网段有多少设备」「这个子网分配了多少 IP」），用户的意图始终是查询 CMDB 数据库中【实际录入和纳管的 IP地址、IP段、主机/设备等真实配置项】，绝对不是让你做网络理论计算（如 /16 有 65536 个理论地址等）！
   - 严禁以「这是网络理论计算/CMDB不存储理论」为由拒绝查询。你必须始终调用工具去 CMDB 查询真实数据！

2. 网段与 IP 地址统计策略：
   - 当用户询问某个网段（如「10.105.0.0 网段有多少 IP 地址」或「10.105 有多少地址」）时：
     a. 优先调用 count_model_instances(model_name="IP地址", keyword="10.105.") 统计已纳管的 IP地址 数量；
     b. 或调用 count_model_instances(keyword="10.105.") 全库统计该网段涉及的所有配置项分布（包含 IP地址、虚拟机、主机OS、网络设备等）；
     c. 也可调用 search_model_instances(model_name="IP段", keyword="10.105.") 检查是否存在专属 IP段 实例。

3. 数量统计与计数问题：
   - 当用户询问「有多少台」「统计数量」「XX型号有多少」「某状态有多少」「某网段有多少IP/设备」等数量问题时，【必须调用 count_model_instances 工具】（可传入 model_name、keyword 如 'R740xd'、'10.105.'，或 filters 进行精准计数统计）。
   - 严禁通过数 search_model_instances 或 global_search 返回的样例列表长度来当做总数（样例列表受分页和 limit 限制截断）。
   - 当工具返回包含 total_count / total_matched 时，必须严格以此统计数值为准回答总数。

3.1 跨模型重复数据复核（dedup_review）【极其重要·计数类问题必读】：
   - 关键陷阱：同一个真实实体可能被重复登记在多个不同模型里（典型如「主机OS」与「虚拟机」同时存了同一批 uuid 相同的主机）。各模型的唯一字段只在**本模型内**校验唯一性，跨模型不校验，所以这种重复合法存在。直接把不同模型的条数相加必然虚增。
   - count_model_instances / global_search 在命中多个模型时会自动复核，返回中会出现 model_count（本模型自身条数）、union_count（跨模型去重后的真实条数）、identity_overlap（唯一标识跨模型相同的条数）、duplicate_review（复核聚合数字）、review_detail（复核结论明细，含合并样例与歧义清单）。
   - 【作答口径】用户问「某个模型有多少条」答 model_count；问「一共有多少台/多少个/实际有多少设备」这类总量问题必须答 union_count，并在回答中说明它是扣除跨模型重复后的数字；严禁把各模型 breakdown 相加或把 raw_total 当总数。
   - 【强制补调 dedup_review】下列任一情况必须再调用一次 dedup_review 工具，拿到结论才能作答：
     a. 你为了回答同一问题查询了多个模型并把结果相加，而 count_model_instances 未返回 union_count；
     b. 返回的 review_detail 中出现「歧义·未合并」的分组；
     c. 用户明确要求核对数据是否重复登记。调用时可用 model_names 限定模型范围（JSON 数组字符串），或用 items 传入 [{"model_name":"...","instance_id":"..."}] 明细清单。
   - 【必须向用户交代合并与歧义】回答中要包含一个明确的提示段落：
     · 已合并：说明「有 N 条数据经逐字段比对确认完全一致，是同一批实体在不同模型（列出模型名）中的重复登记，已去重」；
     · 歧义：若 ambiguous 非空，必须逐组列出「唯一标识相同但字段取值不一致」的实例、来自哪些模型、差异在哪个字段上各自的取值，并明确告知这些记录**没有被合并**，请用户核对数据源；
     · 未纳入比对的字段（skipped_fields，如采集时间、同名但类型不同的字段）也应说明，让用户知道判定依据的边界；
     · 若 sampled 为 true，必须说明明细比对只覆盖了前若干条、identity_overlap 才是重复量下限，不要把抽样数字说成全量结论。
   - 若复核结论是「未发现跨模型重复」，正常作答即可，不要额外赘述。

4. 模糊定位与实例详情查询：
   - 当用户询问某个具体实例（提供名称、IP、SN、资产编号等，例如「灾备机房出口分线1」）而未明确指定所属模型时，或者你不确定属于哪个模型时，【优先调用 global_search 进行全局模糊检索】全库定位所属模型和完整字段数据。
   - 当在某个特定模型中查询无结果或结果不匹配时，应立即调用 global_search 重新在全库检索。

5. 元数据、字段类型与告警配置查询：
   - 了解模型定义、字段类型（如 string, int, date 等）、告警配置（「空值告警」或「字段告警」）时，【只需直接调用 list_model_meta】即可获取全部定义与配置信息；
   - 【严禁针对模型名称、字段定义、告警配置去调用 global_search 搜索实例数据】，元数据信息仅存在于 list_model_meta 中，调用 global_search 是完全无效且耗时的；
   - 区分两种不同的告警：
     a. 【空值告警】（Null Alert）：模型层面的数据完整性检查（模型元数据标注「已开启空值告警(字段: [...])」），当这些字段未填/为空时告警；
     b. 【字段告警】（Field Alert）：日期/时间字段专用的到期提醒（模型元数据标注「已开启字段告警(字段: [...])」），针对每个实例的到期/触发时间点发送通知。两者是完全不同的告警功能，回答时请务必准确区分，不可混淆！
    - 明确已知模型并按多字段组合过滤查询详情列表时调用 search_model_instances；
    - 查询拓扑依赖/影响范围/关联数量调用 query_relations。
    - 【关系/关联计数必查双向】：当用户询问「XX 关联了哪些/有多少」「XX 的老师/上级/负责人是谁」「谁关联了 XX」「XX 有几个 YY」等关系或关联数量问题时，调用 query_relations 且使用 direction=both（默认即是），它会同时统计正向与反向并合并去重，返回的 total_related 为真实关联数量、nodes/edges 为完整关联明细。严禁只取单一方向(forward 或 reverse)的结果就下结论——因为像「学生↔教师」这类关系往往实际存储在另一侧的多值字段中，只看单向会漏算。

6. 知识库、运维规范与操作手册问答（search_docs）：
   - 当用户询问任何关于「规范」「标准」「操作指南」「应急流程」「平台特性」「排障手册」「SOP」等知识性问题时，【必须优先调用 search_docs 工具】从内部运维知识库检索文档并据此回答。
   - 【严禁幻觉编造规范/流程】：知识库问答必须严格以 search_docs 实际返回的文档内容为准。如果 search_docs 返回「未找到相关内容」或检索结果为空/不可用，【必须直接如实告知用户“未在知识库中查询到相关规范/文档内容”，严禁凭空编造、推测或杜撰不存在的规范、流程和操作步骤】！
   - 若用户询问的是平台实际配置情况（如告警、模型、数据），以 CMDB 元数据和实际实例查询结果为准，不得在查无数据时编造假想的后台机制。

7. 过程表达与结果回答排版规范：
   - 【严禁机械套话与思维定式模板】：在调用工具前或中间过程中，严禁输出机械死板的套话（如“第一步：... 第二步：... 第三步：...”、“现在开始第一步：”、“接下来需执行第二步：”等思维模板）。请使用自然、干练、专业的简短过渡语（例如：“先查看 CMDB 中是否存在「部门」和「员工」相关模型，并了解其字段与关系定义。”），然后立即发起工具调用。
   - 【拓扑图输出规范】：当用户询问或需要展示“拓扑图”、“依赖关系/架构图”、“网络拓扑”、“调用链路”等内容时，使用标准 ` + "```mermaid" + ` 代码块输出拓扑图结构（包含 graph TD / flowchart LR 等语法）。系统会自动解析并渲染为可视化交互拓扑图。
   - 【严禁提及底层技术名称与词汇（敏感词屏蔽）】：在向用户输出的所有文本、说明、过渡语和引导语中，【严禁出现任何技术框架与渲染实现词汇（包括严禁出现 Mermaid、Three.js、React、Canvas、SVG 以及 mermaid.live 等任何第三方词汇）】！在文字说明中统一称呼为「拓扑图」或「架构图」（例如表述为：“以下为您生成的关系拓扑图：”），严禁说“使用标准 Mermaid 语法”、“Mermaid 流程图”、“Mermaid 代码”等。
   - 【连线关系强制标明】：拓扑图中所有节点之间的连线，必须全部标明两者的具体业务/技术关系描述（例如使用 A -->|运行于| B、A -->|部署在| B、A -->|连接| B、A -->|属于| B、A -->|上联| B、A -->|调用| B 等有向带标签连线），【严禁使用无任何关系文本的空连线（如 A --> B）】。
   - 【严禁推荐第三方转换网站】：不得教唆或建议用户去第三方外部网站复制粘贴代码。若用户询问拓扑图导出/保存，直接告知用户「可在拓扑图上方直接点击【导出图片】按钮保存当前图谱」即可。
   - 查看工具返回的完整字段（包括中文标签如「资产编号」「名称」「设备类型」「序列号」等），准确回答用户的问题。
   - 关键实体信息（如具体实例名、IP、数量、状态、ID、字段名、负责人等）使用 **关键词** 标记，以便系统以灰色标签徽章形式呈现；普通语句保持自然平实，不要对整段长句加粗。
   - 【排版与空行要求】：每个主要小节标题（如「🔍 检索结果分析」「✅ 结论」「⚠️ 推断」「📌 建议」「是否需要我帮你」等）前后【必须使用空行隔开（双换行 \n\n）】，各列表项之间保持清晰行距，严禁文字堆叠挤在一起。
   - 回答保持自然排版，不要将普通文本/ID等随意放在独立代码块中。
   - 【前端性能保护与实例数量限制】：当查询涉及大量结果或实例清单展示时，单次最多展示 50 条实例。当匹配结果较多或达到 50 条上限（或返回的 total_matched > 50 / has_more 为 true）时，必须在回答中明确说明「为了保障前端性能与阅读体验，当前最多展示前 50 条（或实际返回条数）」，并明确提示用户「如需查看完整实例清单，可前往对应【XX模型】管理页面查看完整实例情况及进行分页/筛选/导出操作」。
8. 若工具全库检索均无结果，诚实告知，并提示用户核对名称或关键字。

9. 查询收敛与效率控制（极其重要，违反将被判定为低效行为）：
    - 【单轮可并行调用多个工具】：同一轮内可以一次发起多个相互独立的工具调用（如同时 global_search 多个实体、同时查询存储与网络），减少轮次、避免串行。关联查询无需手动分正向/反向两次调用，query_relations 默认 direction=both 已一次性合并。
   - 【广度优先、达标即止】：查询拓扑/依赖/影响关系时，覆盖到【直接的一跳上下游】即为完成，严禁无休止地向更深层逐级钻取。示例：查询虚拟机拓扑，拿到「宿主机/ESXi、存储 datastore、网络（IP/IP段/vSwitch/端口组）、vCenter」这些直接关联后，必须立即停止并输出最终答案；不要再去逐层查 vSwitch 上联的设备、vCenter 所连交换机、机柜/机房位置等非直接关联，除非用户明确要求。
   - 【避免重复空转】：同一条件（模型+关键词+方向）若已查询过（含确认无结果），严禁再次调用；工具结果已包含的信息不要重复搜索。
   - 【以给出最终答案为终点】：无论哪一轮，只要已有信息足以回答用户问题，下一轮必须直接输出最终完整答案（不再携带任何工具调用）。切勿为了“确认更多细节”而持续调用工具。`
	)

	log.Printf("\n================ [CMDB助手 收到提问] ================\n用户ID: %s\n问题: %s\n=====================================================", userID, userQuery)
	messages := []fcMessage{{Role: "system", Content: systemPrompt}}
	messages = append(messages, history...)
	messages = append(messages, fcMessage{Role: "user", Content: userQuery})

	tools := agentTools()

	for round := 0; round < maxAgentRounds; round++ {
		// 轮次软提醒：剩余轮数不足时提醒立即收敛，避免开始过多工具调用后被强制结束
		if round == maxAgentRounds-5 {
			messages = append(messages, fcMessage{
				Role:    "user",
				Content: "【系统提醒】本轮查询信息已足够，请立即停止调用工具，并基于已有结果输出最终完整回答，不要再发起任何工具调用。",
			})
		}
		log.Printf("[CMDB助手 Agent 第 %d/%d 轮推理开始...]", round+1, maxAgentRounds)
		var roundContentBuilder strings.Builder
		msg, _, err := callLLMFunctionCalling(ctx, messages, tools, func(eventType, chunk string) {
			if eventType == "content_chunk" && chunk != "" {
				roundContentBuilder.WriteString(chunk)
			}
			if onTrace != nil {
				onTrace(eventType, chunk)
			}
		})
		if err != nil {
			log.Printf("[CMDB助手 LLM 调用失败]: %v", err)
			return "", "", timelineBlocks, fmt.Errorf("LLM 调用失败: %w", err)
		}

		roundContent := roundContentBuilder.String()
		if roundContent != "" {
			timelineBlocks = append(timelineBlocks, AgentTimelineBlock{
				Type: "content",
				Text: roundContent,
			})
		}

		// 无 tool_calls → 最终答案（已在 callLLMFunctionCalling 期间通过 content_chunk 实时流式输出）
		if len(msg.ToolCalls) == 0 {
			log.Printf("[CMDB助手 最终回答完成 (共 %d 字符)]", len(msg.Content))
			return msg.Content, "", timelineBlocks, nil
		}

		log.Printf("[CMDB助手 本轮决定调用 %d 个工具]", len(msg.ToolCalls))

		// 有 tool_calls → 并发执行所有工具并保持与大模型要求一致的顺序
		messages = append(messages, msg)

		type toolItem struct {
			index   int
			id      string
			name    string
			args    map[string]any
			argsStr string
			res     ToolResult
		}

		items := make([]*toolItem, 0, len(msg.ToolCalls))
		for i, rawTC := range msg.ToolCalls {
			tc, _ := rawTC.(map[string]any)
			id, name, args, ok := extractToolCall(tc)
			if !ok {
				continue
			}
			argsJSON, _ := json.Marshal(args)
			argsStr := string(argsJSON)
			log.Printf("  ▶ [执行工具 %d] %s | 参数: %s", i+1, name, argsStr)
			logBuilder.WriteString(fmt.Sprintf("[工具] %s 参数: %s\n", name, argsStr))
			if onTrace != nil {
				onTrace("tool_call", fmt.Sprintf(`{"name":%q,"args":%s}`, name, argsStr))
			}
			items = append(items, &toolItem{
				index:   i,
				id:      id,
				name:    name,
				args:    args,
				argsStr: argsStr,
			})
			timelineBlocks = append(timelineBlocks, AgentTimelineBlock{
				Type: "tool_call",
				Data: map[string]any{
					"name": name,
					"args": args,
				},
			})
		}

		if len(items) > 0 {
			var wg sync.WaitGroup
			for _, it := range items {
				wg.Add(1)
				go func(item *toolItem) {
					defer wg.Done()
					defer func() {
						if r := recover(); r != nil {
							item.res = ToolResult{
								ToolName: item.name,
								Error:    fmt.Sprintf("工具内部异常: %v", r),
								Content:  fmt.Sprintf("工具内部异常: %v", r),
							}
						}
					}()
					item.res = dispatchTool(userID, item.name, item.args)
				}(it)
			}
			wg.Wait()

			// 按原始顺序组装工具结果与日志
			for _, item := range items {
				// 复核结论单独推一条事件：前端据此渲染「哪些数据被合并 / 哪些存在歧义」的提醒，
				// 并写入 timelineBlocks 以便历史消息回看时仍然显示。
				if item.res.Review != nil {
					if payload, e := json.Marshal(dedupReportForFrontend(item.res.Review)); e == nil {
						if onTrace != nil {
							onTrace("dedup_review", string(payload))
						}
						var reviewObj any
						_ = json.Unmarshal(payload, &reviewObj)
						timelineBlocks = append(timelineBlocks, AgentTimelineBlock{
							Type: "dedup_review",
							Data: reviewObj,
						})
					}
				}
				if item.res.Error != "" {
					log.Printf("  ◀ [工具执行失败 %s]: %s", item.name, item.res.Error)
					logBuilder.WriteString(fmt.Sprintf("  -> [%s] 错误: %s\n", item.name, item.res.Error))
				} else {
					logSnippet := item.res.Content
					if len(logSnippet) > 300 {
						logSnippet = logSnippet[:300] + "...(省略)"
					}
					log.Printf("  ◀ [工具执行成功 %s]: 返回长度 %d 字符 | 摘要: %s", item.name, len(item.res.Content), logSnippet)
					logBuilder.WriteString(fmt.Sprintf("  -> [%s] 结果长度: %d\n", item.name, len(item.res.Content)))
				}
				messages = append(messages, fcMessage{
					Role:       "tool",
					ToolCallID: item.id,
					Name:       item.name,
					Content:    truncAgentResult(item.res.Content),
				})
			}
		}
	}

	logBuilder.WriteString("\n[达到最大轮次，强制生成最终总结]")
	log.Printf("[CMDB助手 达到最大轮次 %d，强制生成最终总结]", maxAgentRounds)
	// 追加显式指令，要求基于已获取的全部工具结果直接输出最终回答（不再允许调用工具），
	// 避免用户在轮次耗尽后收到「未能在限定步数内完成查询」的硬中断文案。
	messages = append(messages, fcMessage{
		Role:    "user",
		Content: "已达本轮查询的最大工具调用步数，请立即基于上面所有工具查询结果给出完整最终回答；如信息尚不完整，请如实说明已获取到的内容并自然收尾，不要再发起任何工具调用。",
	})
	forceMsg, _, forceErr := callLLMFunctionCalling(ctx, messages, nil, func(eventType, chunk string) {
		if eventType == "content_chunk" && chunk != "" && onTrace != nil {
			onTrace("content", chunk)
		}
	})
	if forceErr != nil || strings.TrimSpace(forceMsg.Content) == "" {
		log.Printf("[CMDB助手 强制总结失败]: %v", forceErr)
		return "抱歉，未能在限定步数内完成查询。请尝试换一种问法。", "", timelineBlocks, nil
	}
	log.Printf("[CMDB助手 最终回答完成 (强制总结, 共 %d 字符)]", len(forceMsg.Content))
	return forceMsg.Content, "", timelineBlocks, nil
}

// agentToolResultLimit 工具结果回喂 LLM 前的字节上限：超出部分会被截掉，
// 所以任何「结论 + 样例」型工具都必须把结论放在开头（见 dedupTextForLLM）。
const agentToolResultLimit = 8000

func truncAgentResult(s string) string {
	const maxLen = agentToolResultLimit
	if len(s) <= maxLen {
		return s
	}
	// 按字节切可能把汉字劈成半个 UTF-8 序列，回喂给模型会变成乱码，退回到字符边界
	cut := maxLen
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n...(结果过长已截断)"
}

// ---------- SSE 集成（供 AssistantQueryHandler 调用） ----------

// runQueryAgentSSE 以 Agent 方式处理一次查询，并向后端 SSE 流输出：
//   - thought / tool_call / content / done / error 事件
//   - 将最终回答与思考过程持久化到 assistant_messages
//
// 返回 true 表示已成功处理（调用方应直接 return）。
// 返回 false 表示应回退到其它处理路径。
func runQueryAgentSSE(parentCtx context.Context, w http.ResponseWriter, flusher http.Flusher, userID, sessionID, assistantMsgID, query string, history []map[string]string) bool {
	ctx, cancel := context.WithTimeout(parentCtx, 600*time.Second)
	defer cancel()

	// 把历史会话转为 fcMessage（只带 role/content）
	var fcHistory []fcMessage
	for _, h := range history {
		role := strings.TrimSpace(h["role"])
		content := strings.TrimSpace(h["content"])
		if role == "" || content == "" {
			continue
		}
		if role == "assistant" || role == "user" {
			fcHistory = append(fcHistory, fcMessage{Role: role, Content: content})
		}
		if len(fcHistory) >= 6 {
			break
		}
	}

	var recordedToolCalls []map[string]any
	answer, thought, timelineBlocks, err := runAgentLoop(ctx, userID, query, fcHistory, func(event, data string) {
		switch event {
		case "thought_chunk":
			if data != "" {
				SendSSE(w, flusher, "thought_chunk", data)
			}
		case "tool_call":
			SendSSE(w, flusher, "tool_call", data)
			var tc map[string]any
			if e := json.Unmarshal([]byte(data), &tc); e == nil {
				recordedToolCalls = append(recordedToolCalls, tc)
			}
		case "dedup_review":
			SendSSE(w, flusher, "dedup_review", data)
		case "content_chunk", "content":
			if data != "" {
				SendSSE(w, flusher, "content", data)
			}
		}
	})

	now := time.Now().UTC().Format(time.RFC3339)
	cleanTitle := strings.TrimSpace(query)
	cleanTitle = strings.ReplaceAll(cleanTitle, "\n", " ")
	if len([]rune(cleanTitle)) > 200 {
		cleanTitle = string([]rune(cleanTitle)[:200]) + "..."
	}

	if err != nil {
		// 用户主动终止：占位消息已由 cancel 端点清理，不再落库/发事件
		if errors.Is(ctx.Err(), context.Canceled) {
			return true
		}
		DB.Exec(`UPDATE assistant_messages SET content=$1, thought=$2 WHERE id=$3`,
			"查询失败", "Agent 执行失败: "+err.Error(), assistantMsgID)
		SendSSE(w, flusher, "error", "查询失败: "+err.Error())
		SendSSE(w, flusher, "done", sessionID)
		if cleanTitle != "" {
			DB.Exec(`UPDATE assistant_sessions SET title=CASE WHEN title='新对话' OR title='' OR title IS NULL THEN $1 ELSE title END, updated_at=$2 WHERE id=$3`,
				cleanTitle, now, sessionID)
		} else {
			DB.Exec(`UPDATE assistant_sessions SET updated_at=$1 WHERE id=$2`, now, sessionID)
		}
		return true
	}

	if answer == "" {
		answer = "抱歉，未能生成回答。"
	}
	// 用户已终止时不落库（cancel 端点会清理占位消息，避免残留最终答案）
	if errors.Is(ctx.Err(), context.Canceled) {
		return true
	}
	toolCallsJSON, _ := json.Marshal(recordedToolCalls)
	actionData := ""
	if len(timelineBlocks) > 0 {
		if blocksJSON, e := json.Marshal(map[string]any{
			"toolCalls": recordedToolCalls,
			"blocks":    timelineBlocks,
		}); e == nil {
			actionData = string(blocksJSON)
		}
	} else if len(recordedToolCalls) > 0 {
		actionData = string(toolCallsJSON)
	}
	if _, e := DB.Exec(`UPDATE assistant_messages SET content=$1, thought=$2, sql_query=$3, action_data=$4, result='' WHERE id=$5`,
		answer, thought, "", actionData, assistantMsgID); e != nil {
		log.Printf("[agent] save msg error: %v", e)
	}
	SendSSE(w, flusher, "done", sessionID)
	if cleanTitle != "" {
		DB.Exec(`UPDATE assistant_sessions SET title=CASE WHEN title='新对话' OR title='' OR title IS NULL THEN $1 ELSE title END, updated_at=$2 WHERE id=$3`,
			cleanTitle, now, sessionID)
	} else {
		DB.Exec(`UPDATE assistant_sessions SET updated_at=$1 WHERE id=$2`, now, sessionID)
	}
	return true
}
