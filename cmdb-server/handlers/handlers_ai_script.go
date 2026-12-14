package handlers

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var fenceRegex = regexp.MustCompile(`(?m)^\s*\x60{3,}\w*\s*$`)

type aiScriptRequest struct {
	Prompt string `json:"prompt"`
	Type   string `json:"type"`
}

// @Summary      生成AI脚本
// @Description  使用AI生成脚本（按优先级尝试AI_MODEL / SUMMARIZE_MODEL / THINK_MODEL）
// @Tags         AI脚本
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Router       /scripts/ai-generate [post]
func AIScriptGenerateHandler(w http.ResponseWriter, r *http.Request) {
	var body aiScriptRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Prompt == "" {
		JsonError(w, "prompt required", 400)
		return
	}
	if body.Type == "" {
		body.Type = "python"
	}

	lang := "Python"
	switch body.Type {
	case "shell", "sh", "bash":
		lang = "Shell"
	case "powershell", "ps1":
		lang = "PowerShell"
	case "bat", "cmd":
		lang = "Batch"
	}
	systemPrompt := fmt.Sprintf("You are a professional %s script generator. "+
		"Generate scripts that can be directly executed in a production-level environment based on the user's requirement. "+
		"Do NOT include any markdown code fences, explanations, or extra text. Output the plain code directly.", lang)

	msgs := []any{
		map[string]string{"role": "system", "content": systemPrompt},
		map[string]string{"role": "user", "content": body.Prompt},
	}

	var lastErr string
	for _, cfg := range aiScriptCandidates() {
		resp, upErr := callAIScriptLLM(cfg, msgs)
		if upErr != nil {
			lastErr = upErr.Error()
			log.Printf("[ai-script] model %s call failed: %v", cfg.Model, upErr)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = extractLLMErrorMessage(resp.Body)
			log.Printf("[ai-script] model %s returned %d: %s", cfg.Model, resp.StatusCode, lastErr)
			resp.Body.Close()
			continue
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		streamAIScriptResponse(w, resp)
		resp.Body.Close()

		recordAIScriptUsage(r, cfg.Model)
		return
	}

	JsonError(w, "AI 模型调用失败: "+lastErr, 502)
}

// aiScriptCandidates 返回候选大模型配置（AI_MODEL / SUMMARIZE_MODEL / THINK_MODEL），自动去重。
func aiScriptCandidates() []AIModelConfig {
	var out []AIModelConfig
	seen := map[string]bool{}
	for _, c := range []AIModelConfig{AIModel, SummarizeModel, ThinkModel} {
		key := c.BaseURL + "|" + c.Model
		if key == "|" {
			continue
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out
}

func callAIScriptLLM(cfg AIModelConfig, msgs []any) (*http.Response, error) {
	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	model := cfg.Model
	if model == "" {
		model = "gpt-3.5-turbo"
	}
	maxTokens := cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	temp := cfg.Temperature
	if temp == 0 {
		temp = 0.3
	}
	payload := map[string]any{
		"model":       model,
		"messages":    msgs,
		"stream":      true,
		"temperature": temp,
		"max_tokens":  maxTokens,
	}
	payloadJSON, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", baseURL+"/chat/completions", bytes.NewReader(payloadJSON))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	hc := &http.Client{Timeout: 120 * time.Second}
	return hc.Do(req)
}

func extractLLMErrorMessage(r io.Reader) string {
	bodyBytes, _ := io.ReadAll(r)
	var parsed map[string]any
	if json.Unmarshal(bodyBytes, &parsed) == nil {
		if errMap, ok := parsed["error"].(map[string]any); ok {
			if m, ok := errMap["message"].(string); ok && strings.TrimSpace(m) != "" {
				return m
			}
		}
		if m, ok := parsed["message"].(string); ok && strings.TrimSpace(m) != "" {
			return m
		}
	}
	s := strings.TrimSpace(string(bodyBytes))
	if s == "" {
		s = "未知错误"
	}
	if len(s) > 500 {
		s = s[:500] + "..."
	}
	return s
}

func recordAIScriptUsage(r *http.Request, model string) {
	userID := GetUserID(r)
	now := time.Now().UTC()
	DB.ExecContext(r.Context(),
		`INSERT INTO model_usage (id, user_id, model, prompt_tokens, completion_tokens, total_tokens, source, created_at)
		VALUES ($1,$2,$3,0,0,0,$4,$5)`,
		uuid.New().String(), userID, model, "ai-script-generate", now)
}

func streamAIScriptResponse(w http.ResponseWriter, resp *http.Response) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		fmt.Fprintf(w, "data: {\"error\":\"streaming not supported\"}\n\n")
		return
	}

	contentType := resp.Header.Get("Content-Type")
	if strings.Contains(contentType, "application/json") {
		bodyBytes, _ := io.ReadAll(resp.Body)
		content := sanitizeContent(extractContent(bodyBytes))
		if content != "" {
			data, _ := json.Marshal(map[string]string{"content": content})
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		} else {
			log.Printf("[ai-script] empty content from LLM, raw: %s", string(bodyBytes))
		}
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
		return
	}

	var rawBuf strings.Builder
	var thinkingBuf strings.Builder
	thoughtSent := false
	thinkingDone := false
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			if !thinkingDone && thoughtSent {
				evt, _ := json.Marshal(map[string]bool{"thinking_done": true})
				fmt.Fprintf(w, "data: %s\n\n", evt)
				flusher.Flush()
			}
			fmt.Fprintf(w, "data: [DONE]\n\n")
			flusher.Flush()
			return
		}
		var chunk map[string]any
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
			continue
		}
		if _, hasErr := chunk["error"]; hasErr {
			log.Printf("[ai-script] upstream stream error: %s", data)
		}
		var deltaText string
		var thinkingText string
		if choices, ok := chunk["choices"].([]any); ok && len(choices) > 0 {
			if first, ok := choices[0].(map[string]any); ok {
				if delta, ok := first["delta"].(map[string]any); ok {
					if c, ok := delta["reasoning_content"].(string); ok {
						thinkingText = c
					}
					if c, ok := delta["content"].(string); ok {
						deltaText = c
					}
				}
				if msg, ok := first["message"].(map[string]any); ok {
					if c, ok := msg["content"].(string); ok {
						deltaText = c
					}
				}
				if deltaText == "" {
					if c, ok := first["text"].(string); ok {
						deltaText = c
					}
				}
			}
		}
		if deltaText == "" {
			if c, ok := chunk["content"].(string); ok {
				deltaText = c
			}
		}
		if thinkingText != "" {
			thinkingBuf.WriteString(thinkingText)
			evt, _ := json.Marshal(map[string]string{"thinking": thinkingBuf.String()})
			fmt.Fprintf(w, "data: %s\n\n", evt)
			flusher.Flush()
			thoughtSent = true
			continue
		}
		if deltaText != "" {
			if thoughtSent && !thinkingDone {
				thinkingDone = true
				evt, _ := json.Marshal(map[string]bool{"thinking_done": true})
				fmt.Fprintf(w, "data: %s\n\n", evt)
				flusher.Flush()
			}
			rawBuf.WriteString(deltaText)
			cleaned := sanitizeContent(rawBuf.String())
			if cleaned != "" {
				evt, _ := json.Marshal(map[string]string{"content": cleaned})
				fmt.Fprintf(w, "data: %s\n\n", evt)
				flusher.Flush()
			}
			continue
		}
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
	}
	if !thinkingDone && thoughtSent {
		evt, _ := json.Marshal(map[string]bool{"thinking_done": true})
		fmt.Fprintf(w, "data: %s\n\n", evt)
		flusher.Flush()
	}
	fmt.Fprintf(w, "data: [DONE]\n\n")
	flusher.Flush()
}

func sanitizeContent(s string) string {
	return strings.TrimSpace(fenceRegex.ReplaceAllString(s, ""))
}

func extractContent(bodyBytes []byte) string {
	var result map[string]any
	if err := json.Unmarshal(bodyBytes, &result); err != nil {
		return ""
	}
	if choices, ok := result["choices"].([]any); ok && len(choices) > 0 {
		if first, ok := choices[0].(map[string]any); ok {
			if msg, ok := first["message"].(map[string]any); ok {
				if c, ok := msg["content"].(string); ok && strings.TrimSpace(c) != "" {
					return strings.TrimSpace(c)
				}
			}
			if delta, ok := first["delta"].(map[string]any); ok {
				if c, ok := delta["content"].(string); ok && strings.TrimSpace(c) != "" {
					return strings.TrimSpace(c)
				}
			}
			if text, ok := first["text"].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if c, ok := result["content"].(string); ok && strings.TrimSpace(c) != "" {
		return strings.TrimSpace(c)
	}
	if c, ok := result["response"].(string); ok && strings.TrimSpace(c) != "" {
		return strings.TrimSpace(c)
	}
	var textStr string
	if err := json.Unmarshal(bodyBytes, &textStr); err == nil && strings.TrimSpace(textStr) != "" {
		return strings.TrimSpace(textStr)
	}
	return ""
}
