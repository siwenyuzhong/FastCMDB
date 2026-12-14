package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var llmBase string
var llmKey string
var llmModel string

var llmHTTPClient = &http.Client{Timeout: 120 * time.Second}

func SetLLMConfig(baseURL, apiKey, model string) {
	llmBase = baseURL
	llmKey = apiKey
	llmModel = model
}

type intentResult struct {
	SearchTerm  string `json:"search_term"`
	Direction   string `json:"direction"`
	SearchField string `json:"search_field"`
}

func ParseIntent(ctx context.Context, rawText, graphName string, chain []NodeDef) (instanceID, direction, searchField string, err error) {
	if llmBase == "" || llmModel == "" {
		return rawText, "forward", "", nil
	}

	var names []string
	for _, n := range chain {
		nm := n.ModelName
		if nm == "" {
			nm = n.ModelID
		}
		names = append(names, nm)
	}
	chainStr := strings.Join(names, " → ")

	endName := names[len(names)-1]
	startName := names[0]

	prompt := fmt.Sprintf(`你是一个智能语义解析助手。图谱「%s」的数据链为：%s。

正向查询：从 %s 出发，查找关联的 %s。
反向查询：从 %s 出发，查找关联的 %s。

判断方向的关键规则：
- 如果用户搜的是 %s（XX用户、XX这个人），想要的是该用户关联的 %s → forward
- 如果用户搜的是 %s（XX机器、XX主机），想要的是该主机的归属 %s → reverse
- 如果查询结尾是"的%s"（如"XX机器的用户"），说明要找的是 %s → reverse
- 如果查询结尾是"的%s"（如"XX用户的主机"），说明要找的是 %s → forward

用户输入：%s

请提取：
1. search_term：核心搜索词（去掉中文上下文，只保留名称或ID）
2. direction：forward（正向）或 reverse（反向），根据查询意图判断
3. search_field：搜索字段名。如果用户用"XX为"或"XX是"格式指定了字段（如"ID为xxx"、"名称为xxx"）则填写对应的字段名，否则填空字符串

只返回JSON格式：
{"search_term": "...", "direction": "forward", "search_field": ""}

示例：
输入："查询用户test有多少机器" → {"search_term": "test", "direction": "forward", "search_field": ""}
输入："test这个用户有哪些主机" → {"search_term": "test", "direction": "forward", "search_field": ""}
输入："名称为web-01的云主机的用户是谁" → {"search_term": "web-01", "direction": "reverse", "search_field": "名称"}
输入："查询名称是test的主机的用户" → {"search_term": "test", "direction": "reverse", "search_field": "名称"}
输入："ID为test_pc的云主机的用户是谁" → {"search_term": "test_pc", "direction": "reverse", "search_field": "id"}
输入："IP为192.168.1.1的机器有哪些" → {"search_term": "192.168.1.1", "direction": "forward", "search_field": "IP"}`, graphName, chainStr, startName, endName, endName, startName, startName, endName, endName, startName, endName, startName, startName, endName, rawText)

	reqBody := map[string]any{
		"model": llmModel,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"temperature": 0,
		"max_tokens":  256,
	}
	bodyBytes, _ := json.Marshal(reqBody)

	req, err := http.NewRequestWithContext(ctx, "POST", llmBase+"/chat/completions", bytes.NewReader(bodyBytes))
	if err != nil {
		return rawText, "forward", "", nil
	}
	req.Header.Set("Content-Type", "application/json")
	if llmKey != "" {
		req.Header.Set("Authorization", "Bearer "+llmKey)
	}

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return rawText, "forward", "", nil
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		return rawText, "forward", "", nil
	}

	choices, _ := result["choices"].([]any)
	if len(choices) == 0 {
		return rawText, "forward", "", nil
	}
	choice, _ := choices[0].(map[string]any)
	msg, _ := choice["message"].(map[string]any)
	content, _ := msg["content"].(string)

	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	var parsed intentResult
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return rawText, "forward", "", nil
	}
	if parsed.SearchTerm == "" {
		return rawText, "forward", "", nil
	}

	dir := parsed.Direction
	if dir != "reverse" {
		dir = "forward"
	}
	return parsed.SearchTerm, dir, parsed.SearchField, nil
}

func SummarizeResults(ctx context.Context, question, sql string, results []map[string]any, graphName string) (string, error) {
	if llmBase == "" || llmModel == "" {
		return "", nil
	}

	resultsJSON, _ := json.MarshalIndent(results, "", "  ")
	resultsStr := string(resultsJSON)
	if len(resultsStr) > 15000 {
		resultsStr = resultsStr[:15000] + "\n... (truncated)"
	}

	prompt := fmt.Sprintf(`你是一个数据分析助手。用户查询了图谱「%s」，以下是生成的 SQL 和查询结果。
请用自然语言总结查询结果，用中文回答。（共 %d 条结果）

用户问题：%s

生成的 SQL：
%s

查询结果（以下为部分数据）：
%s

请根据查询结果给出简洁的回答总结，并说明总共有多少条结果。`, graphName, len(results), question, sql, resultsStr)

	reqBody := map[string]any{
		"model": llmModel,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"temperature": 0.3,
		"max_tokens":  2048,
	}
	bodyBytes, _ := json.Marshal(reqBody)

	req, err := http.NewRequestWithContext(ctx, "POST", llmBase+"/chat/completions", bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if llmKey != "" {
		req.Header.Set("Authorization", "Bearer "+llmKey)
	}

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("llm call: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("parse response: %w", err)
	}

	choices, _ := result["choices"].([]any)
	if len(choices) == 0 {
		if errMsg, ok := result["error"].(map[string]any); ok {
			return "", fmt.Errorf("llm error: %v", errMsg["message"])
		}
		return "", fmt.Errorf("llm returned empty choices")
	}
	choice, _ := choices[0].(map[string]any)
	msg, _ := choice["message"].(map[string]any)
	content, _ := msg["content"].(string)
	return content, nil
}
