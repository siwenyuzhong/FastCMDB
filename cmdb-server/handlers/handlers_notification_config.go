package handlers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

var ConfiguredNotificationWays []string

// InitNotificationConfigWays 初始化通知方式白名单
func InitNotificationConfigWays(ways []string) {
	ConfiguredNotificationWays = ways
}

// GetConfiguredNotificationWays 获取通知方式配置
func GetConfiguredNotificationWays() []string {
	if ConfiguredNotificationWays == nil {
		return []string{"邮件通知", "企业微信", "飞书通知", "钉钉通知", "Webhook"}
	}
	return ConfiguredNotificationWays
}

// IsNotificationTypeAllowed 校验某种通知类型是否开启
func IsNotificationTypeAllowed(configType string) bool {
	ways := GetConfiguredNotificationWays()
	var wayName string
	switch configType {
	case "email":
		wayName = "邮件通知"
	case "wechat":
		wayName = "企业微信"
	case "feishu":
		wayName = "飞书通知"
	case "dingtalk":
		wayName = "钉钉通知"
	case "webhook":
		wayName = "Webhook"
	default:
		wayName = configType
	}
	for _, w := range ways {
		if strings.TrimSpace(w) == wayName || strings.TrimSpace(w) == configType {
			return true
		}
	}
	return false
}

type NotificationConfigRecord struct {
	ID         string      `json:"id"`
	ConfigType string      `json:"config_type"`
	Name       string      `json:"name"`
	Enabled    bool        `json:"enabled"`
	Config     interface{} `json:"config"`
	CreatedAt  string      `json:"created_at"`
	UpdatedAt  string      `json:"updated_at"`
}

// @Summary      获取通知配置列表
// @Description  获取所有通知配置
// @Tags         通知配置
// @Produce      json
// @Success      200  {array}   NotificationConfigRecord
// @Failure      500  {object}  map[string]string
// @Router       /notification-configs [get]
func ListNotificationConfigs(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, config_type, name, enabled, COALESCE(config::text, '{}'), created_at, updated_at
		FROM notification_configs ORDER BY config_type`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var configs []NotificationConfigRecord
	for rows.Next() {
		var id, configType, name, config, createdAt, updatedAt string
		var enabled bool
		if err := rows.Scan(&id, &configType, &name, &enabled, &config, &createdAt, &updatedAt); err != nil {
			continue
		}
		if !IsNotificationTypeAllowed(configType) {
			continue
		}
		configs = append(configs, NotificationConfigRecord{
			ID:         id,
			ConfigType: configType,
			Name:       name,
			Enabled:    enabled,
			Config:     parseConfigValue(config),
			CreatedAt:  createdAt,
			UpdatedAt:  updatedAt,
		})
	}
	if configs == nil {
		configs = []NotificationConfigRecord{}
	}
	JsonOK(w, map[string]interface{}{"items": configs})
}

// @Summary      获取通知配置详情
// @Description  根据ID获取通知配置
// @Tags         通知配置
// @Produce      json
// @Param        id   path  string  true  "Config ID"
// @Success      200  {object}  NotificationConfigRecord
// @Failure      404  {object}  map[string]string
// @Router       /notification-configs/{id} [get]
func GetNotificationConfig(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var rec struct {
		ID, ConfigType, Name, Config, CreatedAt, UpdatedAt string
		Enabled                                            bool
	}
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, config_type, name, enabled, COALESCE(config::text, '{}'), created_at, updated_at
		FROM notification_configs WHERE id=$1`, id).
		Scan(&rec.ID, &rec.ConfigType, &rec.Name, &rec.Enabled, &rec.Config, &rec.CreatedAt, &rec.UpdatedAt)
	if err != nil {
		JsonError(w, "配置不存在", 404)
		return
	}
	JsonOK(w, NotificationConfigRecord{
		ID:         rec.ID,
		ConfigType: rec.ConfigType,
		Name:       rec.Name,
		Enabled:    rec.Enabled,
		Config:     parseConfigValue(rec.Config),
		CreatedAt:  rec.CreatedAt,
		UpdatedAt:  rec.UpdatedAt,
	})
}

// @Summary      创建通知配置
// @Description  创建新的通知配置
// @Tags         通知配置
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Config data"
// @Success      201   {object}  NotificationConfigRecord
// @Failure      400   {object}  map[string]string
// @Failure      409   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /notification-configs [post]
func CreateNotificationConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConfigType string      `json:"config_type"`
		Name       string      `json:"name"`
		Enabled    bool        `json:"enabled"`
		Config     interface{} `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.ConfigType == "" {
		JsonError(w, "config_type 必填", 400)
		return
	}

	var configStr string
	if body.Config != nil {
		b, _ := json.Marshal(body.Config)
		configStr = string(b)
	}

	if body.Name == "" {
		body.Name = body.ConfigType
	}

	// Check if exists - if so, update instead of insert
	var existingID string
	err := DB.QueryRowContext(r.Context(), `SELECT id FROM notification_configs WHERE config_type=$1`, body.ConfigType).Scan(&existingID)

	now := time.Now().UTC().Format(time.RFC3339)

	if err == nil && existingID != "" {
		// Update existing record
		_, err = DB.ExecContext(r.Context(),
			`UPDATE notification_configs SET name=$1, enabled=$2, config=$3::jsonb, updated_at=$4 WHERE id=$5`,
			body.Name, body.Enabled, configStr, now, existingID)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}

		JsonOK(w, NotificationConfigRecord{
			ID:         existingID,
			ConfigType: body.ConfigType,
			Name:       body.Name,
			Enabled:    body.Enabled,
			Config:     body.Config,
			CreatedAt:  "",
			UpdatedAt:  now,
		})
		return
	}

	// Create new record
	id := uuid.New().String()
	_, err = DB.ExecContext(r.Context(),
		`INSERT INTO notification_configs (id, config_type, name, enabled, config, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7)`,
		id, body.ConfigType, body.Name, body.Enabled, configStr, now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(NotificationConfigRecord{
		ID:         id,
		ConfigType: body.ConfigType,
		Name:       body.Name,
		Enabled:    body.Enabled,
		Config:     body.Config,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
}

// @Summary      更新通知配置
// @Description  更新通知配置信息
// @Tags         通知配置
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Config ID"
// @Param        body  body  object  true  "Updated config data"
// @Success      200   {object}  NotificationConfigRecord
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /notification-configs/{id} [put]
func UpdateNotificationConfig(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	// Check existence
	var cur struct {
		ConfigType, Name, Config string
		Enabled                  bool
	}
	err := DB.QueryRowContext(r.Context(),
		`SELECT config_type, name, enabled, COALESCE(config::text, '{}') FROM notification_configs WHERE id=$1`, id).
		Scan(&cur.ConfigType, &cur.Name, &cur.Enabled, &cur.Config)
	if err != nil {
		JsonError(w, "配置不存在", 404)
		return
	}

	var body struct {
		Name    string      `json:"name"`
		Enabled *bool       `json:"enabled"`
		Config  interface{} `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	if body.Name != "" {
		cur.Name = body.Name
	}
	if body.Enabled != nil {
		cur.Enabled = *body.Enabled
	}
	if body.Config != nil {
		b, _ := json.Marshal(body.Config)
		cur.Config = string(b)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err = DB.ExecContext(r.Context(),
		`UPDATE notification_configs SET name=$1, enabled=$2, config=$3::jsonb, updated_at=$4 WHERE id=$5`,
		cur.Name, cur.Enabled, cur.Config, now, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	JsonOK(w, NotificationConfigRecord{
		ID:         id,
		ConfigType: cur.ConfigType,
		Name:       cur.Name,
		Enabled:    cur.Enabled,
		Config:     parseConfigValue(cur.Config),
		CreatedAt:  "",
		UpdatedAt:  now,
	})
}

// @Summary      删除通知配置
// @Description  删除通知配置
// @Tags         通知配置
// @Produce      json
// @Param        id   path  string  true  "Config ID"
// @Success      200  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /notification-configs/{id} [delete]
func DeleteNotificationConfig(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	result, err := DB.ExecContext(r.Context(), `DELETE FROM notification_configs WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		JsonError(w, "配置不存在", 404)
		return
	}
	JsonOK(w, map[string]string{"message": "已删除"})
}

// @Summary      测试通知配置
// @Description  发送测试通知以验证配置是否正确
// @Tags         通知配置
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "Test notification data"
// @Success      200   {object}  map[string]interface{}
// @Failure      400   {object}  map[string]string
// @Router       /notification-configs/test [post]
func TestNotificationConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConfigType string      `json:"config_type"`
		Config     interface{} `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	cfg, ok := body.Config.(map[string]interface{})
	if !ok {
		JsonError(w, "invalid config", 400)
		return
	}

	getStr := func(m map[string]interface{}, key string) string {
		v, ok := m[key]
		if !ok {
			return ""
		}
		switch s := v.(type) {
		case string:
			return s
		case float64:
			return fmt.Sprintf("%.0f", s)
		default:
			return fmt.Sprintf("%v", s)
		}
	}
	getBool := func(m map[string]interface{}, key string) bool {
		v, ok := m[key]
		if !ok {
			return false
		}
		b, _ := v.(bool)
		return b
	}

	switch body.ConfigType {
	case "email":
		smtpHost := getStr(cfg, "smtp_host")
		smtpPort := getStr(cfg, "smtp_port")
		smtpUser := getStr(cfg, "smtp_user")
		smtpPassword := getStr(cfg, "smtp_password")
		smtpSSL := getBool(cfg, "smtp_ssl")
		recipientsRaw := getStr(cfg, "recipients")

		if smtpHost == "" || smtpPort == "" || smtpUser == "" || smtpPassword == "" {
			JsonOK(w, map[string]interface{}{"success": false, "error": "SMTP配置不完整，请填写所有必填项"})
			return
		}

		var recipients []string
		for _, r := range strings.Split(recipientsRaw, ",") {
			r = strings.TrimSpace(r)
			if r != "" {
				recipients = append(recipients, r)
			}
		}
		if len(recipients) == 0 {
			JsonOK(w, map[string]interface{}{"success": false, "error": "请至少填写一个收件人邮箱"})
			return
		}

		addr := net.JoinHostPort(smtpHost, smtpPort)
		msg := "From: " + smtpUser + "\r\nTo: " + strings.Join(recipients, ",") + "\r\nSubject: CMDB \u6d4b\u8bd5\u90ae\u4ef6\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n\u8fd9\u662f\u4e00\u5c01\u6765\u81eaCMDB\u901a\u77e5\u7cfb\u7edf\u7684\u6d4b\u8bd5\u90ae\u4ef6\uff0c\u8bc1\u660eSMTP\u914d\u7f6e\u6b63\u786e\u3002\r\n"
		msg += fmt.Sprintf("\r\n发送时间: %s\r\n", time.Now().Format("2006-01-02 15:04:05"))

		var err error
		if smtpSSL {
			err = sendMailSSL(addr, smtpUser, smtpPassword, smtpUser, recipients, []byte(msg))
		} else {
			err = sendMailSTARTTLS(addr, smtpUser, smtpPassword, smtpUser, recipients, []byte(msg))
		}

		if err != nil {
			JsonOK(w, map[string]interface{}{"success": false, "error": fmt.Sprintf("发送失败: %v", err)})
			return
		}
		JsonOK(w, map[string]interface{}{"success": true, "message": "测试邮件发送成功"})

	case "wechat":
		webhookURL := getStr(cfg, "webhook_url")
		if webhookURL == "" {
			JsonOK(w, map[string]interface{}{"success": false, "error": "Webhook地址必填"})
			return
		}
		err := sendWeChat(webhookURL, "这是一条来自CMDB通知系统的测试消息，证明企业微信配置正确。")
		if err != nil {
			JsonOK(w, map[string]interface{}{"success": false, "error": fmt.Sprintf("发送失败: %v", err)})
			return
		}
		JsonOK(w, map[string]interface{}{"success": true, "message": "微信测试消息发送成功"})
	case "feishu":
		webhookURL := getStr(cfg, "webhook_url")
		webhookSecret := getStr(cfg, "webhook_secret")
		if webhookURL == "" {
			JsonOK(w, map[string]interface{}{"success": false, "error": "Webhook地址必填"})
			return
		}
		err := sendFeishu(webhookURL, webhookSecret, "这是一条来自CMDB通知系统的测试消息，证明飞书配置正确。")
		if err != nil {
			JsonOK(w, map[string]interface{}{"success": false, "error": fmt.Sprintf("发送失败: %v", err)})
			return
		}
		JsonOK(w, map[string]interface{}{"success": true, "message": "飞书测试消息发送成功"})
	case "dingtalk":
		webhookURL := getStr(cfg, "webhook_url")
		webhookSecret := getStr(cfg, "webhook_secret")
		if webhookURL == "" {
			JsonOK(w, map[string]interface{}{"success": false, "error": "Webhook地址必填"})
			return
		}
		err := sendDingTalk(webhookURL, webhookSecret, "这是一条来自CMDB通知系统的测试消息，证明钉钉配置正确。")
		if err != nil {
			JsonOK(w, map[string]interface{}{"success": false, "error": fmt.Sprintf("发送失败: %v", err)})
			return
		}
		JsonOK(w, map[string]interface{}{"success": true, "message": "钉钉测试消息发送成功"})
	case "webhook":
		webhookURL := getStr(cfg, "webhook_url")
		webhookSecret := getStr(cfg, "webhook_secret")
		if webhookURL == "" {
			JsonOK(w, map[string]interface{}{"success": false, "error": "Webhook地址必填"})
			return
		}
		err := sendCustomWebhook(webhookURL, webhookSecret, "这是一条来自CMDB通知系统的测试消息，证明自定义Webhook配置正确。")
		if err != nil {
			JsonOK(w, map[string]interface{}{"success": false, "error": fmt.Sprintf("发送失败: %v", err)})
			return
		}
		JsonOK(w, map[string]interface{}{"success": true, "message": "Webhook测试消息发送成功"})
	default:
		JsonOK(w, map[string]interface{}{"success": false, "error": "未知通知类型: " + body.ConfigType})
	}
}

func sendWeChat(webhookURL, content string) error {
	payload := map[string]interface{}{
		"msgtype": "text",
		"text": map[string]string{
			"content": content,
		},
	}
	body, _ := json.Marshal(payload)
	resp, err := http.Post(webhookURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	var result struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return fmt.Errorf("解析响应失败: %w", err)
	}
	if result.ErrCode != 0 {
		return fmt.Errorf("企业微信返回错误(%d): %s", result.ErrCode, result.ErrMsg)
	}
	return nil
}

func sendFeishu(webhookURL, secret, content string) error {
	payload := map[string]interface{}{
		"msg_type": "text",
		"content": map[string]string{
			"text": content,
		},
	}

	if secret != "" {
		timestamp := time.Now().Unix()
		stringToSign := fmt.Sprintf("%d\n%s", timestamp, secret)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(stringToSign))
		sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
		payload["timestamp"] = fmt.Sprintf("%d", timestamp)
		payload["sign"] = sign
	}

	body, _ := json.Marshal(payload)
	resp, err := http.Post(webhookURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return fmt.Errorf("解析响应失败: %w", err)
	}
	if result.Code != 0 {
		return fmt.Errorf("飞书返回错误(%d): %s", result.Code, result.Msg)
	}
	return nil
}

func sendDingTalk(webhookURL, secret, content string) error {
	payload := map[string]interface{}{
		"msgtype": "text",
		"text": map[string]string{
			"content": content,
		},
	}

	reqURL := webhookURL
	if secret != "" {
		timestamp := time.Now().UnixMilli()
		stringToSign := fmt.Sprintf("%d\n%s", timestamp, secret)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(stringToSign))
		sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
		sep := "?"
		if strings.Contains(webhookURL, "?") {
			sep = "&"
		}
		reqURL = fmt.Sprintf("%s%stimestamp=%d&sign=%s", webhookURL, sep, timestamp, sign)
	}

	body, _ := json.Marshal(payload)
	resp, err := http.Post(reqURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	var result struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return fmt.Errorf("解析响应失败: %w", err)
	}
	if result.ErrCode != 0 {
		return fmt.Errorf("钉钉返回错误(%d): %s", result.ErrCode, result.ErrMsg)
	}
	return nil
}

func sendCustomWebhook(webhookURL, secret, content string) error {
	payload := map[string]interface{}{
		"text":      content,
		"content":   content,
		"message":   content,
		"timestamp": time.Now().Unix(),
	}

	reqURL := webhookURL
	if secret != "" {
		timestamp := time.Now().Unix()
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(fmt.Sprintf("%d\n%s", timestamp, secret)))
		sign := hex.EncodeToString(mac.Sum(nil))
		sep := "?"
		if strings.Contains(webhookURL, "?") {
			sep = "&"
		}
		reqURL = fmt.Sprintf("%s%stimestamp=%d&sign=%s", webhookURL, sep, timestamp, sign)
	}

	body, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", reqURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("创建请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set("X-Webhook-Sign", secret)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP 状态异常(%d): %s", resp.StatusCode, string(respBody))
	}
	return nil
}

// SendNotificationByConfigIDs 根据通知配置ID列表发送通知
func SendNotificationByConfigIDs(ctx context.Context, configIDs []string, title, content string) error {
	if len(configIDs) == 0 {
		return nil
	}

	configs, err := loadNotificationConfigsByIDs(ctx, configIDs)
	if err != nil || len(configs) == 0 {
		return err
	}

	fullMsg := content
	if title != "" && !strings.HasPrefix(content, fmt.Sprintf("【%s】", title)) {
		fullMsg = fmt.Sprintf("【%s】\n%s", title, content)
	}

	for _, cfg := range configs {
		_ = dispatchFieldAlertMessage(cfg, fullMsg)
	}

	return nil
}

// sendMailSSL sends email with SSL/TLS connection
func sendMailSSL(addr, user, password, from string, to []string, msg []byte) error {
	tlsCfg := &tls.Config{ServerName: extractHost(addr), InsecureSkipVerify: false}
	conn, err := tls.Dial("tcp", addr, tlsCfg)
	if err != nil {
		return fmt.Errorf("TLS连接失败: %w", err)
	}
	client, err := smtp.NewClient(conn, extractHost(addr))
	if err != nil {
		return fmt.Errorf("SMTP客户端创建失败: %w", err)
	}
	defer client.Close()
	if err = client.Auth(smtp.PlainAuth("", user, password, extractHost(addr))); err != nil {
		return fmt.Errorf("认证失败: %w", err)
	}
	if err = client.Mail(from); err != nil {
		return fmt.Errorf("发件人地址错误: %w", err)
	}
	for _, addr := range to {
		if err = client.Rcpt(addr); err != nil {
			return fmt.Errorf("收件人地址错误 %s: %w", addr, err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("写入邮件数据失败: %w", err)
	}
	_, err = w.Write(msg)
	if err != nil {
		return fmt.Errorf("写入邮件内容失败: %w", err)
	}
	return w.Close()
}

func sendMailSTARTTLS(addr, user, password, from string, to []string, msg []byte) error {
	client, err := smtp.Dial(addr)
	if err != nil {
		return fmt.Errorf("连接SMTP服务器失败: %w", err)
	}
	defer client.Close()
	host := extractHost(addr)
	if err = client.StartTLS(&tls.Config{ServerName: host, InsecureSkipVerify: false}); err == nil {
		host = extractHost(addr)
	}
	if err = client.Auth(smtp.PlainAuth("", user, password, host)); err != nil {
		return fmt.Errorf("认证失败: %w", err)
	}
	if err = client.Mail(from); err != nil {
		return fmt.Errorf("发件人地址错误: %w", err)
	}
	for _, addr := range to {
		if err = client.Rcpt(addr); err != nil {
			return fmt.Errorf("收件人地址错误 %s: %w", addr, err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("写入邮件数据失败: %w", err)
	}
	_, err = w.Write(msg)
	if err != nil {
		return fmt.Errorf("写入邮件内容失败: %w", err)
	}
	return w.Close()
}

func extractHost(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}
