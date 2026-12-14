package openai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var sharedClient *http.Client

func init() {
	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxConnsPerHost:     50,
		MaxIdleConnsPerHost: 50,
		IdleConnTimeout:     90 * time.Second,
		DisableCompression:  false,
	}
	sharedClient = &http.Client{
		Transport: transport,
		Timeout:   10 * time.Minute,
	}
}

type Config struct {
	BaseURL     string
	APIKey      string
	Model       string
	Temperature float64
	MaxTokens   int
}

var Cfg *Config

func SetConfig(cfg *Config) { Cfg = cfg }

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ToolParam struct {
	Type     string `json:"type"`
	Function struct {
		Name        string      `json:"name"`
		Description string      `json:"description"`
		Parameters  interface{} `json:"parameters"`
	} `json:"function"`
}

type ChatReq struct {
	Model       string        `json:"model"`
	Messages    []ChatMessage `json:"messages"`
	Tools       []ToolParam   `json:"tools,omitempty"`
	ToolChoice  interface{}   `json:"tool_choice,omitempty"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Stream      bool          `json:"stream,omitempty"`
}

type ChatResp struct {
	Choices []struct {
		Message struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func Chat(messages []ChatMessage, tools []ToolParam, toolChoice interface{}) (*ChatResp, error) {
	req := ChatReq{
		Model:       Cfg.Model,
		Messages:    messages,
		Temperature: Cfg.Temperature,
		MaxTokens:   Cfg.MaxTokens,
	}
	if len(tools) > 0 {
		req.Tools = tools
		if toolChoice != nil {
			req.ToolChoice = toolChoice
		}
	}
	return doChat(req)
}

func ChatStream(messages []ChatMessage, tools []ToolParam, toolChoice interface{}, onChunk func(string)) (*ChatResp, error) {
	req := ChatReq{
		Model:       Cfg.Model,
		Messages:    messages,
		Temperature: Cfg.Temperature,
		MaxTokens:   Cfg.MaxTokens,
		Stream:      true,
	}
	if len(tools) > 0 {
		req.Tools = tools
		if toolChoice != nil {
			req.ToolChoice = toolChoice
		}
	}
	return doChatStream(req, onChunk)
}

func doChat(req ChatReq) (*ChatResp, error) {
	body, _ := json.Marshal(req)
	httpReq, _ := http.NewRequest("POST", Cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	httpReq.Header.Set("Content-Type", "application/json")
	if Cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+Cfg.APIKey)
	}
	resp, err := sharedClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("openai: %s", string(b))
	}
	var cr ChatResp
	if err := json.Unmarshal(b, &cr); err != nil {
		return nil, err
	}
	if cr.Error != nil {
		return nil, fmt.Errorf("openai: %s", cr.Error.Message)
	}
	return &cr, nil
}

func doChatStream(req ChatReq, onChunk func(string)) (*ChatResp, error) {
	body, _ := json.Marshal(req)
	httpReq, _ := http.NewRequest("POST", Cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	httpReq.Header.Set("Content-Type", "application/json")
	if Cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+Cfg.APIKey)
	}
	resp, err := sharedClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var fullContent strings.Builder
	dec := json.NewDecoder(resp.Body)
	for {
		var cr ChatResp
		if err := dec.Decode(&cr); err != nil {
			break
		}
		if len(cr.Choices) > 0 {
			delta := cr.Choices[0].Delta.Content
			if delta != "" {
				fullContent.WriteString(delta)
				onChunk(delta)
			}
		}
	}
	return &ChatResp{
		Choices: []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
			FinishReason string `json:"finish_reason"`
		}{
			{Message: struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			}{Content: fullContent.String()}},
		},
	}, nil
}

func EnsureDim(emb []float64, target int) []float64 {
	if len(emb) == target {
		return emb
	}
	out := make([]float64, target)
	copy(out, emb)
	return out
}
