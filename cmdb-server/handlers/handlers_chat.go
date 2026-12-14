package handlers

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// @Summary      对话补全（SSE流式）
// @Description  代理对话补全请求至LLM API，支持SSE流式输出，记录Token用量
// @Tags         AI对话
// @Accept       json
// @Produce      text/event-stream
// @Param        body  body      object  true  "Chat request (baseUrl, apiKey, model, messages, source)"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /chat [post]
func ChatHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BaseURL  string            `json:"baseUrl"`
		APIKey   string            `json:"apiKey"`
		Model    string            `json:"model"`
		Stream   bool              `json:"stream"`
		Messages []json.RawMessage `json:"messages"`
		Source   string            `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	baseURL := body.BaseURL
	if baseURL == "" {
		baseURL = os.Getenv("BASE_URL")
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
	}
	apiKey := body.APIKey
	if apiKey == "" {
		apiKey = os.Getenv("API_KEY")
	}
	model := body.Model
	if model == "" {
		model = os.Getenv("MODEL")
		if model == "" {
			model = os.Getenv("MODEL_NAME")
		}
		if model == "" {
			model = "gpt-3.5-turbo"
		}
	}

	systemPrompt := os.Getenv("CHAT_SYSTEM_PROMPT")
	var msgs []map[string]string
	if systemPrompt != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": systemPrompt})
	}
	for _, m := range body.Messages {
		var msg map[string]string
		if err := json.Unmarshal(m, &msg); err != nil {
			continue
		}
		msgs = append(msgs, msg)
	}

	stream := body.Stream
	if !stream {
		// Check if any msg has stream flags
		stream = true
	}

	payload := map[string]any{
		"model":    model,
		"messages": msgs,
		"stream":   stream,
	}
	payloadJSON, _ := json.Marshal(payload)

	req, err := http.NewRequest("POST", baseURL+"/chat/completions", bytes.NewReader(payloadJSON))
	if err != nil {
		JsonError(w, "request error: "+err.Error(), 500)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	hc := &http.Client{Timeout: 120 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		JsonError(w, "API call failed: "+err.Error(), 500)
		return
	}
	defer resp.Body.Close()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		JsonError(w, "streaming not supported", 500)
		return
	}

	userID := GetUserID(r)
	var totalUsage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	}

	contentType := resp.Header.Get("Content-Type")
	if strings.Contains(contentType, "application/json") {
		bodyBytes, _ := io.ReadAll(resp.Body)
		var result map[string]any
		if err := json.Unmarshal(bodyBytes, &result); err == nil {
			thought := ""
			content := ""
			if choices, ok := result["choices"].([]any); ok && len(choices) > 0 {
				if first, ok := choices[0].(map[string]any); ok {
					if msg, ok := first["message"].(map[string]any); ok {
						if c, ok := msg["content"].(string); ok {
							content = c
						}
						if r, ok := msg["reasoning_content"].(string); ok {
							thought = r
						} else if r, ok := msg["reasoning"].(string); ok {
							thought = r
						}
					}
				}
			}
			if usage, ok := result["usage"].(map[string]any); ok {
				if pt, ok := usage["prompt_tokens"].(float64); ok {
					totalUsage.PromptTokens = int(pt)
				}
				if ct, ok := usage["completion_tokens"].(float64); ok {
					totalUsage.CompletionTokens = int(ct)
				}
				if tt, ok := usage["total_tokens"].(float64); ok {
					totalUsage.TotalTokens = int(tt)
				}
			}
			if thought != "" {
				data, _ := json.Marshal(map[string]any{"thought": thought})
				fmt.Fprintf(w, "data: %s\n\n", data)
				flusher.Flush()
			}
			if content != "" {
				data, _ := json.Marshal(map[string]any{"content": content})
				fmt.Fprintf(w, "data: %s\n\n", data)
				flusher.Flush()
			}
		}
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	} else {
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			data := strings.TrimPrefix(line, "data: ")
			if data == "[DONE]" {
				fmt.Fprintf(w, "data: [DONE]\n\n")
				flusher.Flush()
				break
			}
			var chunk map[string]any
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				fmt.Fprintf(w, "data: %s\n\n", data)
				flusher.Flush()
				continue
			}
			// Track usage from streaming chunks (some providers include it in last chunk)
			if usage, ok := chunk["usage"].(map[string]any); ok {
				if pt, ok := usage["prompt_tokens"].(float64); ok {
					totalUsage.PromptTokens = int(pt)
				}
				if ct, ok := usage["completion_tokens"].(float64); ok {
					totalUsage.CompletionTokens = int(ct)
				}
				if tt, ok := usage["total_tokens"].(float64); ok {
					totalUsage.TotalTokens = int(tt)
				}
			}
			// Extract delta content
			if choices, ok := chunk["choices"].([]any); ok && len(choices) > 0 {
				if first, ok := choices[0].(map[string]any); ok {
					if delta, ok := first["delta"].(map[string]any); ok {
						extracted := map[string]string{}
						if c, ok := delta["content"].(string); ok {
							extracted["content"] = c
						}
						if r, ok := delta["reasoning_content"].(string); ok {
							extracted["thought"] = r
						} else if r, ok := delta["reasoning"].(string); ok {
							extracted["thought"] = r
						}
						if len(extracted) > 0 {
							evt, _ := json.Marshal(extracted)
							fmt.Fprintf(w, "data: %s\n\n", evt)
							flusher.Flush()
							continue
						}
					}
				}
			}
			// Forward raw chunk
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}

	// Record usage if any tokens were used or we have a source
	source := body.Source
	if source == "" {
		source = "chat"
	}
	if totalUsage.TotalTokens > 0 || totalUsage.PromptTokens > 0 || totalUsage.CompletionTokens > 0 || source != "" {
		recordID := uuid.New().String()
		now := time.Now().UTC()
		DB.ExecContext(r.Context(),
			`INSERT INTO model_usage (id, user_id, model, prompt_tokens, completion_tokens, total_tokens, source, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			recordID, userID, model, totalUsage.PromptTokens, totalUsage.CompletionTokens, totalUsage.TotalTokens, source, now)
	}
}
