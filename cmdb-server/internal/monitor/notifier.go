package monitor

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"strings"
	"sync"
	"time"

	"cmdb-server/internal/inspection"
)

func buildAttachmentEmail(from, subject string, recipients []string, textBody, htmlContent string) []byte {
	var buf bytes.Buffer

	boundary := fmt.Sprintf("==BOUNDARY_%d==", time.Now().UnixNano())

	buf.WriteString(fmt.Sprintf("From: %s\r\n", from))
	buf.WriteString(fmt.Sprintf("To: %s\r\n", strings.Join(recipients, ",")))
	buf.WriteString(fmt.Sprintf("Subject: %s\r\n", subject))
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString(fmt.Sprintf("Content-Type: multipart/mixed; boundary=\"%s\"\r\n", boundary))
	buf.WriteString("\r\n")

	buf.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	buf.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	buf.WriteString("Content-Transfer-Encoding: 7bit\r\n")
	buf.WriteString("\r\n")
	buf.WriteString(textBody)
	buf.WriteString("\r\n")

	if htmlContent != "" {
		buf.WriteString(fmt.Sprintf("--%s\r\n", boundary))
		buf.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
		buf.WriteString("Content-Disposition: attachment; filename=\"report.html\"\r\n")
		buf.WriteString("Content-Transfer-Encoding: base64\r\n")
		buf.WriteString("\r\n")

		encoded := base64.StdEncoding.EncodeToString([]byte(htmlContent))
		for i := 0; i < len(encoded); i += 76 {
			end := i + 76
			if end > len(encoded) {
				end = len(encoded)
			}
			buf.WriteString(encoded[i:end])
			buf.WriteString("\r\n")
		}
		buf.WriteString("\r\n")
	}

	buf.WriteString(fmt.Sprintf("--%s--\r\n", boundary))
	return buf.Bytes()
}

func loadNotificationConfigs() ([]NotificationConfig, error) {
	rows, err := DB.Query(`
		SELECT id, config_type, name, enabled, COALESCE(config::text, '{}')
		FROM notification_configs WHERE enabled = true`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var configs []NotificationConfig
	for rows.Next() {
		var c NotificationConfig
		var configStr string
		if err := rows.Scan(&c.ID, &c.ConfigType, &c.Name, &c.Enabled, &configStr); err != nil {
			continue
		}
		var cfg interface{}
		json.Unmarshal([]byte(configStr), &cfg)
		c.Config = cfg
		configs = append(configs, c)
	}
	return configs, nil
}

func sendNotification(alertMsg string, channelFilter []string) {
	configs, err := loadNotificationConfigs()
	if err != nil || len(configs) == 0 {
		logger("加载通知配置失败或无可用配置: %v", err)
		return
	}

	// 如果没有选择任何通知渠道，则不发送通知
	if len(channelFilter) == 0 {
		return
	}

	filterMap := make(map[string]bool)
	for _, c := range channelFilter {
		filterMap[c] = true
	}

	var channels []string
	chMu := sync.Mutex{}
	var wg sync.WaitGroup

	for _, nc := range configs {
		cfgMap, ok := nc.Config.(map[string]interface{})
		if !ok {
			continue
		}
		items, _ := cfgMap["items"].([]interface{})
		ncType := nc.ConfigType

		// collect sub-item names for filter matching
		subItemNames := make(map[string]bool)
		subItemIds := make(map[string]bool)
		for idx, item := range items {
			itemMap, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			if enabled, _ := itemMap["enabled"].(bool); !enabled {
				continue
			}
			if name, _ := itemMap["name"].(string); name != "" {
				subItemNames[name] = true
			}
			// Support new ID format: configId:itemIndex
			subItemIds[fmt.Sprintf("%s:%d", nc.ID, idx)] = true
		}

		if len(filterMap) > 0 {
			groupMatch := filterMap[nc.ConfigType] || filterMap[nc.Name] || filterMap[nc.ID]
			subMatch := false
			for name := range subItemNames {
				if filterMap[name] {
					subMatch = true
					break
				}
			}
			for id := range subItemIds {
				if filterMap[id] {
					subMatch = true
					break
				}
			}
			if !groupMatch && !subMatch {
				continue
			}
		}

		hasSubFilter := len(filterMap) > 0
		groupMatch := hasSubFilter && (filterMap[nc.ConfigType] || filterMap[nc.Name] || filterMap[nc.ID])
		for idx, item := range items {
			itemMap, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			if enabled, _ := itemMap["enabled"].(bool); !enabled {
				continue
			}
			itemName, _ := itemMap["name"].(string)
			itemId := fmt.Sprintf("%s:%d", nc.ID, idx)
			if hasSubFilter && !groupMatch && (itemName == "" || !filterMap[itemName]) && !filterMap[itemId] {
				continue
			}
			itemCfg, _ := itemMap["config"].(map[string]interface{})

			wg.Add(1)
			safeGo("monitor-notify", func() {
				defer wg.Done()
				cfg, cType := itemCfg, ncType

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
					switch s := v.(type) {
					case bool:
						return s
					case float64:
						return s != 0
					default:
						return false
					}
				}

				success := false
				switch cType {
				case "wechat":
					url := getStr(cfg, "webhook_url")
					if url != "" {
						err := sendWeChat(url, alertMsg)
						if err == nil {
							success = true
						} else {
							logger("企业微信通知发送失败: %v", err)
						}
					}
				case "feishu":
					url := getStr(cfg, "webhook_url")
					secret := getStr(cfg, "webhook_secret")
					if url != "" {
						err := sendFeishu(url, secret, alertMsg)
						if err == nil {
							success = true
						} else {
							logger("飞书通知发送失败: %v", err)
						}
					}
				case "dingtalk":
					url := getStr(cfg, "webhook_url")
					secret := getStr(cfg, "webhook_secret")
					if url != "" {
						err := sendDingTalk(url, secret, alertMsg)
						if err == nil {
							success = true
						} else {
							logger("钉钉通知发送失败: %v", err)
						}
					}
				case "email":
					smtpHost := getStr(cfg, "smtp_host")
					smtpPort := getStr(cfg, "smtp_port")
					smtpUser := getStr(cfg, "smtp_user")
					smtpPassword := getStr(cfg, "smtp_password")
					smtpSSL := getBool(cfg, "smtp_ssl")
					recipientsRaw := getStr(cfg, "recipients")
					if smtpHost != "" && smtpPort != "" && smtpUser != "" && smtpPassword != "" && recipientsRaw != "" {
						var recipients []string
						for _, r := range strings.Split(recipientsRaw, ",") {
							r = strings.TrimSpace(r)
							if r != "" {
								recipients = append(recipients, r)
							}
						}
						if len(recipients) > 0 {
							addr := net.JoinHostPort(smtpHost, smtpPort)
							msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: [告警] 端口监控通知\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", smtpUser, strings.Join(recipients, ","), alertMsg)
							var err error
							if smtpSSL {
								err = sendMailSSL(addr, smtpUser, smtpPassword, smtpUser, recipients, []byte(msg))
							} else {
								err = sendMailSTARTTLS(addr, smtpUser, smtpPassword, smtpUser, recipients, []byte(msg))
							}
							if err == nil {
								success = true
							} else {
								logger("邮件通知发送失败: %v", err)
							}
						}
					}
				}
				if success {
					chMu.Lock()
					channels = append(channels, cType)
					chMu.Unlock()
				}
			})
		}
	}
	wg.Wait()
	logger("告警通知发送完成，使用的渠道: %s", strings.Join(channels, ","))
}

func sendWeChat(webhookURL, content string) error {
	payload := map[string]interface{}{
		"msgtype": "text",
		"text":    map[string]string{"content": content},
	}
	return postJSON(webhookURL, payload, "errcode")
}

func sendFeishu(webhookURL, secret, content string) error {
	payload := map[string]interface{}{
		"msg_type": "text",
		"content":  map[string]string{"text": content},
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
	return postJSON(webhookURL, payload, "code")
}

func sendDingTalk(webhookURL, secret, content string) error {
	payload := map[string]interface{}{
		"msgtype": "text",
		"text":    map[string]string{"content": content},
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
	return postJSON(reqURL, payload, "errcode")
}

func postJSON(url string, payload interface{}, errField string) error {
	body, _ := json.Marshal(payload)
	resp, err := http.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)

	if errField == "errcode" {
		var r struct {
			ErrCode int    `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		if err := json.Unmarshal(respBody, &r); err != nil {
			return fmt.Errorf("解析响应失败: %w", err)
		}
		if r.ErrCode != 0 {
			return fmt.Errorf("返回错误(%d): %s", r.ErrCode, r.ErrMsg)
		}
	} else {
		var r struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if err := json.Unmarshal(respBody, &r); err != nil {
			return fmt.Errorf("解析响应失败: %w", err)
		}
		if r.Code != 0 {
			return fmt.Errorf("返回错误(%d): %s", r.Code, r.Msg)
		}
	}
	return nil
}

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

// SendInspectionReport is called after an inspection task completes to send
// the rendered report via the configured notification channels.
func SendInspectionReport(taskID string, status string) {
	// Load the task including notification config
	var task struct {
		ID, Name, TargetType, Targets, Config, Schedule, Status, ReportTemplateID, NotifyChannelsStr, CreatedBy, CreatedAt, UpdatedAt string
	}
	err := DB.QueryRow(
		`SELECT id, name, target_type, targets, config, schedule, status, COALESCE(report_template_id,''), COALESCE(notify_channels,'[]'), created_by, created_at::text, updated_at::text FROM inspection_tasks WHERE id=$1`, taskID,
	).Scan(&task.ID, &task.Name, &task.TargetType, &task.Targets, &task.Config, &task.Schedule, &task.Status, &task.ReportTemplateID, &task.NotifyChannelsStr, &task.CreatedBy, &task.CreatedAt, &task.UpdatedAt)
	if err != nil {
		logger("巡检通知: 查询任务失败 %s: %v", taskID, err)
		return
	}

	// Parse notify_channels
	var notifyChannels []string
	json.Unmarshal([]byte(task.NotifyChannelsStr), &notifyChannels)

	if len(notifyChannels) == 0 {
		return
	}

	// Generate report URL from base URL：显式配置优先，未配置则用后端自动学习到的前端访问地址
	reportURL := ""
	if base := ResolveReportBaseURL(); base != "" {
		reportURL = base + "/inspection?task_id=" + taskID
	}

	// Render report if template is configured
	var htmlContent string
	if task.ReportTemplateID != "" {
		rendered, err := inspection.RenderTaskReport(taskID, task.ReportTemplateID, "")
		if err != nil {
			logger("巡检通知: 渲染报告失败 %s: %v", taskID, err)
		} else {
			htmlContent = rendered
		}
	}

	// Build text summary
	textContent := fmt.Sprintf("巡检任务「%s」执行完成，状态: %s\n任务ID: %s", task.Name, status, taskID)
	if reportURL != "" {
		textContent += "\n\n查看报告: " + reportURL
	}

	// Build HTML email body (inline summary, attachment will carry the full report)
	emailTextBody := textContent

	// Load matching notification configs
	configs, err := loadNotificationConfigs()
	if err != nil || len(configs) == 0 {
		logger("巡检通知: 加载通知配置失败: %v", err)
		return
	}

	// Filter configs matching the selected channels
	channelSet := make(map[string]bool)
	for _, c := range notifyChannels {
		channelSet[c] = true
	}

	var wg sync.WaitGroup
	matched := 0

	for _, nc := range configs {
		cfgMap, ok := nc.Config.(map[string]interface{})
		if !ok {
			continue
		}
		items, _ := cfgMap["items"].([]interface{})
		ncType := nc.ConfigType

		// 组级命中：整条配置被选中（按 config_type / 配置行 name / 配置行 id）
		groupMatch := channelSet[ncType] || channelSet[nc.Name] || channelSet[nc.ID]

		// 子项级命中：某个启用子项被精确选中（按 item.name 或 "configId:idx"，
		// 与前端 listNotifyConfigs 生成的 id 格式保持一致）
		subMatch := false
		if !groupMatch {
			for idx, item := range items {
				itemMap, ok := item.(map[string]interface{})
				if !ok {
					continue
				}
				if enabled, _ := itemMap["enabled"].(bool); !enabled {
					continue
				}
				name, _ := itemMap["name"].(string)
				if (name != "" && channelSet[name]) || channelSet[fmt.Sprintf("%s:%d", nc.ID, idx)] {
					subMatch = true
					break
				}
			}
		}
		if !groupMatch && !subMatch {
			continue
		}

		for idx, item := range items {
			itemMap, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			if enabled, _ := itemMap["enabled"].(bool); !enabled {
				continue
			}
			itemName, _ := itemMap["name"].(string)
			itemId := fmt.Sprintf("%s:%d", nc.ID, idx)
			// 组级命中则发送该配置下全部启用子项；否则仅发送精确命中的子项
			if !groupMatch && (itemName == "" || !channelSet[itemName]) && !channelSet[itemId] {
				continue
			}
			itemCfg, _ := itemMap["config"].(map[string]interface{})

			matched++

			wg.Add(1)
			safeGo("monitor-notify", func() {
				defer wg.Done()
				cfg, cType := itemCfg, ncType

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
					switch s := v.(type) {
					case bool:
						return s
					case float64:
						return s != 0
					default:
						return false
					}
				}

				switch cType {
				case "wechat":
					url := getStr(cfg, "webhook_url")
					if url != "" {
						if err := sendWeChat(url, textContent); err != nil {
							logger("巡检通知-企业微信发送失败: %v", err)
						} else {
							logger("巡检通知-企业微信发送成功: %s", task.Name)
						}
					}
				case "feishu":
					url := getStr(cfg, "webhook_url")
					secret := getStr(cfg, "webhook_secret")
					if url != "" {
						if err := sendFeishu(url, secret, textContent); err != nil {
							logger("巡检通知-飞书发送失败: %v", err)
						} else {
							logger("巡检通知-飞书发送成功: %s", task.Name)
						}
					}
				case "dingtalk":
					url := getStr(cfg, "webhook_url")
					secret := getStr(cfg, "webhook_secret")
					if url != "" {
						if err := sendDingTalk(url, secret, textContent); err != nil {
							logger("巡检通知-钉钉发送失败: %v", err)
						} else {
							logger("巡检通知-钉钉发送成功: %s", task.Name)
						}
					}
				case "email":
					smtpHost := getStr(cfg, "smtp_host")
					smtpPort := getStr(cfg, "smtp_port")
					smtpUser := getStr(cfg, "smtp_user")
					smtpPassword := getStr(cfg, "smtp_password")
					smtpSSL := getBool(cfg, "smtp_ssl")
					recipientsRaw := getStr(cfg, "recipients")
					if smtpHost != "" && smtpPort != "" && smtpUser != "" && smtpPassword != "" && recipientsRaw != "" {
						var recipients []string
						for _, r := range strings.Split(recipientsRaw, ",") {
							r = strings.TrimSpace(r)
							if r != "" {
								recipients = append(recipients, r)
							}
						}
						if len(recipients) > 0 {
							addr := net.JoinHostPort(smtpHost, smtpPort)
							subject := fmt.Sprintf("[巡检报告] %s - %s", task.Name, status)
							msg := buildAttachmentEmail(smtpUser, subject, recipients, emailTextBody, htmlContent)
							var err error
							if smtpSSL {
								err = sendMailSSL(addr, smtpUser, smtpPassword, smtpUser, recipients, msg)
							} else {
								err = sendMailSTARTTLS(addr, smtpUser, smtpPassword, smtpUser, recipients, msg)
							}
							if err != nil {
								logger("巡检通知-邮件发送失败: %v", err)
							} else {
								logger("巡检通知-邮件发送成功: %s", task.Name)
							}
						}
					}
				}
			})
		}
	}

	wg.Wait()
	if matched == 0 {
		logger("巡检通知: 未匹配到任何可用通知渠道 (任务: %s, 渠道: %v)", task.Name, notifyChannels)
		return
	}
	logger("巡检通知发送完成: %s (状态: %s, 渠道: %v, 命中: %d)", task.Name, status, notifyChannels, matched)
}
