package inspection

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var aiCfg *AIConfig

func SetAIConfig(cfg *AIConfig) {
	aiCfg = cfg
}

func callLLM(systemPrompt, userContent string) (string, error) {
	if aiCfg == nil {
		return "", fmt.Errorf("AI config not set")
	}

	messages := []map[string]string{
		{"role": "system", "content": systemPrompt},
		{"role": "user", "content": userContent},
	}

	payload := map[string]any{
		"model":       aiCfg.Model,
		"messages":    messages,
		"stream":      false,
		"temperature": aiCfg.Temperature,
		"max_tokens":  aiCfg.MaxTokens,
	}
	payloadJSON, _ := json.Marshal(payload)

	apiURL := strings.TrimRight(aiCfg.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequest("POST", apiURL, strings.NewReader(string(payloadJSON)))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if aiCfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+aiCfg.APIKey)
	}

	hc := &http.Client{Timeout: 120 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("LLM call: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)

	var rawResult map[string]any
	if err := json.Unmarshal(bodyBytes, &rawResult); err != nil {
		return "", fmt.Errorf("decode response: %w, body: %s", err, string(bodyBytes))
	}

	if errMsg, ok := rawResult["error"].(map[string]any); ok {
		if m, ok := errMsg["message"].(string); ok && m != "" {
			return "", fmt.Errorf("%s", m)
		}
	}
	if errStr, ok := rawResult["error"].(string); ok && errStr != "" {
		return "", fmt.Errorf("%s", errStr)
	}

	choices, ok := rawResult["choices"].([]any)
	if !ok || len(choices) == 0 {
		return "", fmt.Errorf("no choices in LLM response")
	}

	firstChoice, ok := choices[0].(map[string]any)
	if !ok {
		return "", fmt.Errorf("bad choice format")
	}

	msg, ok := firstChoice["message"].(map[string]any)
	if !ok {
		return "", fmt.Errorf("no message field")
	}

	content, _ := msg["content"].(string)
	return strings.TrimSpace(content), nil
}

func AnalyzeResult(output string) (string, error) {
	systemPrompt := `你是一个运维巡检分析专家。分析以下巡检结果，指出存在的具体问题、潜在风险和运维建议。
要求：
1. 简洁明了，使用中文
2. 按问题严重程度排序（从高到低）
3. 每个问题给出简要解释
4. 如果没有任何异常，说明系统运行正常
5. 输出格式为纯文本，不要使用markdown`

	return callLLM(systemPrompt, "以下是巡检结果数据，请分析：\n\n"+output)
}

func SuggestFix(output string) (string, error) {
	systemPrompt := `你是一个运维修复专家。根据以下巡检结果和AI分析结果，提供综合的修复建议。
要求：
1. 简洁明了，使用中文
2. 综合考虑原始输出和AI分析结果，给出针对性修复步骤
3. 针对每个问题给出可操作的修复步骤
4. 包含具体的命令或操作步骤
5. 如果没有发现问题，说明无需修复
6. 输出格式为纯文本，不要使用markdown`

	return callLLM(systemPrompt, "以下是巡检结果数据，请给出修复建议：\n\n"+output)
}
