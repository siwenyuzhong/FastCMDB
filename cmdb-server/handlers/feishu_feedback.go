package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"time"
)

const feishuBaseURL = "https://open.feishu.cn"

// FeishuConfig holds the OpenAPI application credentials and message target.
// It is loaded from local_config.yaml (FEISHU section) and injected via SetFeishuConfig.
type FeishuConfig struct {
	AppID         string
	AppSecret     string
	ReceiveIDType string // chat_id | open_id | user_id
	ReceiveID     string // comma separated to support multiple targets
}

var (
	feishuMu  sync.RWMutex
	feishuCfg FeishuConfig

	tokenMu     sync.Mutex
	cachedToken string
	tokenExpire time.Time
)

// SetFeishuConfig injects the Feishu OpenAPI configuration.
// 配置管理页面动态改凭证时也会调用这里：凭证变化后旧 tenant_access_token 必须失效。
func SetFeishuConfig(c FeishuConfig) {
	feishuMu.Lock()
	changed := feishuCfg != c
	feishuCfg = c
	feishuMu.Unlock()
	if changed {
		tokenMu.Lock()
		cachedToken = ""
		tokenExpire = time.Time{}
		tokenMu.Unlock()
	}
}

func getFeishuConfig() FeishuConfig {
	feishuMu.RLock()
	defer feishuMu.RUnlock()
	return feishuCfg
}

// getTenantAccessToken fetches (and caches) a tenant_access_token.
func getTenantAccessToken() (string, error) {
	cfg := getFeishuConfig()
	if cfg.AppID == "" || cfg.AppSecret == "" {
		return "", fmt.Errorf("飞书 AppID/AppSecret 未配置")
	}

	tokenMu.Lock()
	defer tokenMu.Unlock()
	if cachedToken != "" && time.Now().Before(tokenExpire) {
		return cachedToken, nil
	}

	body, _ := json.Marshal(map[string]string{
		"app_id":     cfg.AppID,
		"app_secret": cfg.AppSecret,
	})
	req, err := http.NewRequest(http.MethodPost, feishuBaseURL+"/open-apis/auth/v3/tenant_access_token/internal", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)

	var out struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int    `json:"expire"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("解析 token 响应失败: %s", string(raw))
	}
	if out.Code != 0 {
		return "", fmt.Errorf("获取 token 失败: code=%d msg=%s", out.Code, out.Msg)
	}
	cachedToken = out.TenantAccessToken
	// refresh 2 minutes before actual expiry
	ttl := time.Duration(out.Expire-120) * time.Second
	if ttl < 60*time.Second {
		ttl = 60 * time.Second
	}
	tokenExpire = time.Now().Add(ttl)
	return cachedToken, nil
}

// uploadFeishuImage uploads image bytes and returns the image_key.
func uploadFeishuImage(content []byte, filename string) (string, error) {
	token, err := getTenantAccessToken()
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	if err := writer.WriteField("image_type", "message"); err != nil {
		return "", err
	}
	part, err := writer.CreateFormFile("image", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(content); err != nil {
		return "", err
	}
	writer.Close()

	req, err := http.NewRequest(http.MethodPost, feishuBaseURL+"/open-apis/im/v1/images", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)

	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			ImageKey string `json:"image_key"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("解析图片上传响应失败: %s", string(raw))
	}
	if out.Code != 0 {
		return "", fmt.Errorf("图片上传失败: code=%d msg=%s", out.Code, out.Msg)
	}
	return out.Data.ImageKey, nil
}

// sendFeishuCard sends an interactive card to a single receive_id.
func sendFeishuCard(receiveIDType, receiveID, card string) error {
	token, err := getTenantAccessToken()
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{
		"receive_id": receiveID,
		"msg_type":   "interactive",
		"content":    card,
	})
	url := fmt.Sprintf("%s/open-apis/im/v1/messages?receive_id_type=%s", feishuBaseURL, receiveIDType)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)

	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("解析发送响应失败: %s", string(raw))
	}
	if out.Code != 0 {
		return fmt.Errorf("发送消息失败: code=%d msg=%s", out.Code, out.Msg)
	}
	return nil
}

// buildFeedbackCard assembles the interactive card JSON string.
func buildFeedbackCard(id, title, fbType, content, startTime, submitter, createdAt string, imageKeys []string) (string, error) {
	elements := []map[string]interface{}{
		{"tag": "div", "text": map[string]string{"tag": "lark_md", "content": "**反馈内容**\n" + content}},
		{"tag": "div", "fields": []map[string]interface{}{
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**意见类型**\n" + orDash(fbType)}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**提交人**\n" + submitter}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**开始时间**\n" + orDash(startTime)}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**提交时间**\n" + createdAt}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**反馈ID**\n" + id}},
		}},
	}
	if len(imageKeys) > 0 {
		elements = append(elements, map[string]interface{}{"tag": "hr"})
		for _, k := range imageKeys {
			elements = append(elements, map[string]interface{}{
				"tag": "img", "img_key": k, "alt": map[string]string{"tag": "plain_text", "content": "反馈图片"},
			})
		}
	}
	card := map[string]interface{}{
		"config": map[string]interface{}{"wide_screen_mode": true},
		"header": map[string]interface{}{
			"template": "blue",
			"title":    map[string]string{"tag": "plain_text", "content": "📝 意见反馈：" + title},
		},
		"elements": elements,
	}
	b, err := json.Marshal(card)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// sendFeedbackToFeishu uploads images to Feishu and delivers one interactive
// card per configured receive target. It is best-effort and logs failures.
func sendFeedbackToFeishu(id, title, fbType, content, startTime, submitter, createdAt string, images []feedbackImagePayload) {
	cfg := getFeishuConfig()
	if cfg.AppID == "" || cfg.AppSecret == "" || cfg.ReceiveID == "" {
		log.Printf("[feedback] 飞书未配置或无接收方，跳过发送: feedback_id=%s", id)
		return
	}
	receiveType := cfg.ReceiveIDType
	if receiveType == "" {
		receiveType = "chat_id"
	}

	var imageKeys []string
	for _, img := range images {
		key, err := uploadFeishuImage(img.Content, img.Name)
		if err != nil {
			log.Printf("[feedback] 图片上传飞书失败 feedback_id=%s file=%s err=%v", id, img.Name, err)
			continue
		}
		imageKeys = append(imageKeys, key)
	}

	card, err := buildFeedbackCard(id, title, fbType, content, startTime, submitter, createdAt, imageKeys)
	if err != nil {
		log.Printf("[feedback] 构造飞书卡片失败 feedback_id=%s err=%v", id, err)
		return
	}

	for _, rid := range strings.Split(cfg.ReceiveID, ",") {
		rid = strings.TrimSpace(rid)
		if rid == "" {
			continue
		}
		if err := sendFeishuCard(receiveType, rid, card); err != nil {
			log.Printf("[feedback] 发送飞书卡片失败 feedback_id=%s receive=%s err=%v", id, rid, err)
			continue
		}
		log.Printf("[feedback] 发送飞书卡片成功 feedback_id=%s receive=%s", id, rid)
	}
}

// buildTestCard produces a minimal card used by the synchronous test endpoint.
func buildTestCard(text string) (string, error) {
	card := map[string]interface{}{
		"config": map[string]interface{}{"wide_screen_mode": true},
		"header": map[string]interface{}{
			"template": "green",
			"title":    map[string]string{"tag": "plain_text", "content": "🧪 CMDB 飞书发送测试"},
		},
		"elements": []map[string]interface{}{
			{"tag": "div", "text": map[string]string{"tag": "lark_md", "content": text}},
		},
	}
	b, err := json.Marshal(card)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// feishuSendCardDebug sends a card and returns the raw Feishu response so the
// caller can see the exact code/msg (used by the test endpoint).
func feishuSendCardDebug(receiveIDType, receiveID, card string) map[string]interface{} {
	res := map[string]interface{}{"receive_id_type": receiveIDType, "receive_id": receiveID}
	token, err := getTenantAccessToken()
	if err != nil {
		res["success"] = false
		res["stage"] = "token"
		res["error"] = err.Error()
		return res
	}
	res["token_ok"] = true

	payload, _ := json.Marshal(map[string]string{
		"receive_id": receiveID, "msg_type": "interactive", "content": card,
	})
	url := fmt.Sprintf("%s/open-apis/im/v1/messages?receive_id_type=%s", feishuBaseURL, receiveIDType)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		res["success"] = false
		res["error"] = err.Error()
		return res
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		res["success"] = false
		res["stage"] = "request"
		res["error"] = err.Error()
		return res
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)

	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	_ = json.Unmarshal(raw, &out)
	res["http_status"] = resp.StatusCode
	res["feishu_code"] = out.Code
	res["feishu_msg"] = out.Msg
	res["raw_response"] = string(raw)
	res["success"] = out.Code == 0
	return res
}
