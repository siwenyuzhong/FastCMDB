package surveillance

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cmdb-server/handlers"
	"cmdb-server/internal/execfg"
	"cmdb-server/internal/execproc"

	"github.com/gorilla/mux"
)

var (
	metricCheckerOnce   sync.Once
	MaxConcurrentChecks = 20 // 可通过配置文件修改
)

// StartMetricChecker 启动指标检查定时器
func StartMetricChecker() {
	metricCheckerOnce.Do(func() {
		log.Printf("[metric-checker] 启动指标检查定时器，并发数: %d", MaxConcurrentChecks)

		safeGo("metric-checker-loop", func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				// 单轮 panic 不能带走指标检查循环
				guardRound("metric-check-round", checkAllMetricRules)
			}
		})
	})
}

// metricCheckRunning 本进程单飞标志。
// 分布式锁只管「多实例不重复」，且锁 TTL 25s 短于一轮检查，超时后下一 tick 会并发再起一轮；
// 所以进程内单飞仍然必要，两轮共享 MaxConcurrentChecks 之外还会各自占连接。
// （Redis 未配置时 TryRedisLock 已降级为进程内锁，不会静默放行。）
var metricCheckRunning atomic.Bool

// checkAllMetricRules 检查所有启用的规则
func checkAllMetricRules() {
	if !metricCheckRunning.CompareAndSwap(false, true) {
		log.Printf("[metric-checker] 上一轮尚未结束，本轮跳过")
		return
	}
	defer metricCheckRunning.Store(false)

	// 分布式锁：确保多实例只有一个执行检查
	lockKey := "surveillance:metric_checker"
	owner := TryRedisLock(lockKey, 25*time.Second)
	if owner == "" {
		return
	}
	defer ReleaseRedisLock(lockKey, owner)

	db, err := connectDB()
	if err != nil {
		log.Printf("[metric-checker] connect DB error: %v", err)
		return
	}

	initMetricRuleTable(db)
	initHostGroupTables(db)

	rows, err := db.Query(`SELECT id, name, host_id, host_name, COALESCE(host_ip,''), COALESCE(host_group_id,''), field, operator, 
		threshold, COALESCE(clean_rule,''), check_interval, notification_channels, enabled, repeat_notify,
		last_check_at, last_status FROM metric_rules WHERE enabled = true`)
	if err != nil {
		log.Printf("[metric-checker] query rules error: %v", err)
		return
	}
	defer rows.Close()

	var rules []MetricRule
	now := time.Now().UTC()
	for rows.Next() {
		var m MetricRule
		var channelsJSON string
		var lastCheckAt sql.NullTime
		if err := rows.Scan(&m.ID, &m.Name, &m.HostID, &m.HostName, &m.HostIP, &m.HostGroupID, &m.Field,
			&m.Operator, &m.Threshold, &m.CleanRule, &m.CheckInterval,
			&channelsJSON, &m.Enabled, &m.RepeatNotify, &lastCheckAt, &m.LastStatus); err != nil {
			log.Printf("[metric-checker] scan error: %v", err)
			continue
		}
		json.Unmarshal([]byte(channelsJSON), &m.NotificationChannels)
		if m.NotificationChannels == nil {
			m.NotificationChannels = []string{}
		}

		// 检查是否到了检查时间
		shouldCheck := false
		if !lastCheckAt.Valid {
			shouldCheck = true
		} else if now.Sub(lastCheckAt.Time) >= time.Duration(m.CheckInterval)*time.Second {
			shouldCheck = true
		}

		if !shouldCheck {
			continue
		}

		// 如果是设备组，展开为多条规则
		if m.HostGroupID != "" {
			expandedRules := expandHostGroupRules(db, m)
			rules = append(rules, expandedRules...)
		} else {
			rules = append(rules, m)
		}
	}

	if len(rules) == 0 {
		return
	}

	log.Printf("[metric-checker] 需要检查 %d 条规则", len(rules))

	// 使用 worker pool 并发执行检查
	var wg sync.WaitGroup
	sem := make(chan struct{}, MaxConcurrentChecks)

	for i, rule := range rules {
		// 槽位拿不到就把余下的留到下一轮：规则自带 check_interval，
		// 撑不住的规则本就不该本轮跑，排队等槽位只会让 tick 越堆越长。
		select {
		case sem <- struct{}{}: // 获取信号量
		default:
			log.Printf("[metric-checker] 并发已满 (%d/%d)，余下 %d 条规则留待下一轮",
				len(sem), MaxConcurrentChecks, len(rules)-i)
			return
		}
		wg.Add(1)
		go func(r MetricRule) {
			defer wg.Done()
			defer func() { <-sem }() // 释放信号量
			checkSingleMetricRule(r)
		}(rule)
	}

	wg.Wait()
	log.Printf("[metric-checker] 本轮检查完成")
}

// expandHostGroupRules 将设备组规则展开为多条单机规则
func expandHostGroupRules(db *sql.DB, rule MetricRule) []MetricRule {
	var expandedRules []MetricRule

	rows, err := db.Query(`SELECT h.id, h.name, COALESCE(h.ip_address,'') FROM hosts h
		JOIN host_group_members hgm ON hgm.host_id = h.id
		WHERE hgm.group_id = $1`, rule.HostGroupID)
	if err != nil {
		log.Printf("[metric-checker] expand host group error: %v", err)
		return nil
	}
	defer rows.Close()

	for rows.Next() {
		var hostID, hostName, hostIP string
		if err := rows.Scan(&hostID, &hostName, &hostIP); err != nil {
			continue
		}
		expandedRule := rule
		expandedRule.HostID = hostID
		expandedRule.HostName = hostName
		expandedRule.HostIP = hostIP
		expandedRules = append(expandedRules, expandedRule)
	}

	return expandedRules
}

// checkSingleMetricRule 检查单条规则
func checkSingleMetricRule(rule MetricRule) {
	db, err := connectDB()
	if err != nil {
		log.Printf("[metric-checker] connect DB error: %v", err)
		return
	}

	now := time.Now().UTC()

	// 查询该主机和字段的最新探测结果
	var currentValue string
	err = db.QueryRow(`SELECT value FROM sys_probe_results 
		WHERE host_id = $1 AND field = $2 
		ORDER BY created_at DESC LIMIT 1`, rule.HostID, rule.Field).Scan(&currentValue)
	if err != nil {
		if err == sql.ErrNoRows {
			log.Printf("[metric-checker] 规则 %s: 无探测结果数据", rule.Name)
			updateLastCheck(db, rule.ID, now, "unknown")
			// 记录历史
			InsertMetricRuleHistory(db, MetricRuleHistory{
				RuleID:       rule.ID,
				RuleName:     rule.Name,
				HostID:       rule.HostID,
				HostName:     rule.HostName,
				HostIP:       rule.HostIP,
				Field:        rule.Field,
				Operator:     rule.Operator,
				Threshold:    rule.Threshold,
				CurrentValue: "",
				Status:       "unknown",
				AlertSent:    false,
				ErrorMessage: "无探测结果数据",
				CheckedAt:    now,
			})
			return
		}
		log.Printf("[metric-checker] 规则 %s: 查询探测结果失败: %v", rule.Name, err)
		return
	}

	// 如果配置了清洗规则，执行清洗
	originalValue := currentValue
	if rule.CleanRule != "" {
		cleanedValue, err := executeCleanRule(rule.CleanRule, currentValue)
		if err != nil {
			log.Printf("[metric-checker] 规则 %s: 清洗脚本执行失败: %v", rule.Name, err)
			updateLastCheck(db, rule.ID, now, "unknown")
			InsertMetricRuleHistory(db, MetricRuleHistory{
				RuleID:       rule.ID,
				RuleName:     rule.Name,
				HostID:       rule.HostID,
				HostName:     rule.HostName,
				HostIP:       rule.HostIP,
				Field:        rule.Field,
				Operator:     rule.Operator,
				Threshold:    rule.Threshold,
				CurrentValue: currentValue,
				Status:       "unknown",
				AlertSent:    false,
				ErrorMessage: "清洗脚本执行失败: " + err.Error(),
				CheckedAt:    now,
			})
			return
		}
		log.Printf("[metric-checker] 规则 %s: 原始值=%s, 清洗后=%s, operator=%s, threshold=%s", rule.Name, originalValue, cleanedValue, rule.Operator, rule.Threshold)
		currentValue = cleanedValue
	} else {
		log.Printf("[metric-checker] 规则 %s: 原始值=%s (无清洗规则), operator=%s, threshold=%s", rule.Name, currentValue, rule.Operator, rule.Threshold)
	}

	// 比较值
	alarmed := compareValue(currentValue, rule.Operator, rule.Threshold)
	log.Printf("[metric-checker] 规则 %s: compare(%s, %s, %s) = %v", rule.Name, currentValue, rule.Operator, rule.Threshold, alarmed)
	newStatus := "normal"
	if alarmed {
		newStatus = "alarming"
	}

	// 发送通知逻辑
	alertSent := false
	if alarmed {
		if rule.RepeatNotify {
			// 开启重复发送：每次检测到告警都发送
			go sendMetricAlert(rule, currentValue, originalValue)
			alertSent = true
		} else {
			// 未开启重复发送：只在状态变化时发送（从正常变为告警）
			// 设备组规则需要按每台设备单独判断状态变化，不能用组级别的 last_status
			previousStatus := rule.LastStatus
			if rule.HostGroupID != "" {
				var histStatus sql.NullString
				err := db.QueryRow(`SELECT status FROM metric_rule_history 
					WHERE rule_id = $1 AND host_id = $2 
					ORDER BY checked_at DESC LIMIT 1`, rule.ID, rule.HostID).Scan(&histStatus)
				if err == nil && histStatus.Valid {
					previousStatus = histStatus.String
				}
			}
			if previousStatus != "alarming" {
				go sendMetricAlert(rule, currentValue, originalValue)
				alertSent = true
			}
		}
	}

	// 记录执行历史
	InsertMetricRuleHistory(db, MetricRuleHistory{
		RuleID:       rule.ID,
		RuleName:     rule.Name,
		HostID:       rule.HostID,
		HostName:     rule.HostName,
		HostIP:       rule.HostIP,
		Field:        rule.Field,
		Operator:     rule.Operator,
		Threshold:    rule.Threshold,
		CurrentValue: currentValue,
		Status:       newStatus,
		AlertSent:    alertSent,
		CheckedAt:    now,
	})

	// 更新检查状态
	updateLastCheck(db, rule.ID, now, newStatus)
}

// updateLastCheck 更新最后检查时间和状态
func updateLastCheck(db *sql.DB, ruleID string, checkTime time.Time, status string) {
	_, err := db.Exec(`UPDATE metric_rules SET last_check_at = $1, last_status = $2, updated_at = $3 WHERE id = $4`,
		checkTime, status, checkTime, ruleID)
	if err != nil {
		log.Printf("[metric-checker] update last check error: %v", err)
	}
}

// executeCleanRule 执行 Python3 清洗脚本
// 输入: rawValue (如 "40G 16G 25G 39%")
// 输出: 清洗后的值 (如 "40")
// 脚本约定: 用户脚本通过环境变量 RAW_VALUE 获取原始值，print() 输出清洗结果
func executeCleanRule(script, rawValue string) (string, error) {
	if script == "" {
		return rawValue, nil
	}

	tmpFile := fmt.Sprintf("/tmp/clean_rule_%d.py", time.Now().UnixNano())
	// 清洗脚本在告警检查循环里同步执行，超时取 EXEC_TIMEOUT.metric_script_sec，
	// 避免一个写挂死的脚本把整轮指标检查拖住。
	execCtx, execCancel := context.WithTimeout(context.Background(), execfg.MetricScript())
	defer execCancel()

	cmd := exec.CommandContext(execCtx, "sh", "-c", fmt.Sprintf("cat > %s", tmpFile))
	cmd.Stdin = strings.NewReader(script)
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("failed to create script file: %v", err)
	}
	defer exec.Command("rm", "-f", tmpFile).Run()

	execCmd := exec.CommandContext(execCtx, handlers.ConfiguredPythonPath(), tmpFile)
	execCmd.Env = append(os.Environ(), fmt.Sprintf("RAW_VALUE=%s", rawValue))
	execproc.Setup(execCmd, 3*time.Second)
	output, err := execCmd.CombinedOutput()
	if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("清洗脚本执行超时（%d秒）", int(execfg.MetricScript().Seconds()))
	}
	if err != nil {
		return "", fmt.Errorf("script execution failed: %v, output: %s", err, string(output))
	}

	return strings.TrimSpace(string(output)), nil
}

// compareValue 根据运算符比较值
// 返回 true 表示触发告警（满足告警条件）
func compareValue(value, operator, threshold string) bool {
	value = strings.TrimSpace(value)
	threshold = strings.TrimSpace(threshold)

	switch operator {
	case "gte": // 大于等于阈值则告警
		val, err := parseNumber(value)
		if err != nil {
			return false
		}
		thr, err := parseNumber(threshold)
		if err != nil {
			return false
		}
		return val >= thr

	case "lte": // 小于等于阈值则告警
		val, err := parseNumber(value)
		if err != nil {
			return false
		}
		thr, err := parseNumber(threshold)
		if err != nil {
			return false
		}
		return val <= thr

	case "eq": // 等于阈值则告警
		return value == threshold

	case "neq": // 不等于阈值则告警
		return value != threshold

	case "in": // 在范围内则告警 [5,10]
		val, err := parseNumber(value)
		if err != nil {
			return false
		}
		min, max, err := parseRange(threshold)
		if err != nil {
			return false
		}
		return val >= min && val <= max

	case "not_in": // 不在范围内则告警
		val, err := parseNumber(value)
		if err != nil {
			return false
		}
		min, max, err := parseRange(threshold)
		if err != nil {
			return false
		}
		return val < min || val > max

	case "not_empty": // 不为空则告警
		return value != ""

	default:
		return false
	}
}

// parseNumber 解析数值，支持处理带%后缀的值
func parseNumber(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty value")
	}
	// 移除 % 后缀
	s = strings.TrimSuffix(s, "%")
	return strconv.ParseFloat(s, 64)
}

// parseRange 解析范围 [5,10]
func parseRange(s string) (float64, float64, error) {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "[]")
	parts := strings.Split(s, ",")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid range format")
	}
	min, err := parseNumber(parts[0])
	if err != nil {
		return 0, 0, err
	}
	max, err := parseNumber(parts[1])
	if err != nil {
		return 0, 0, err
	}
	return min, max, nil
}

// sendMetricAlert 发送指标告警
func sendMetricAlert(rule MetricRule, currentValue string, originalValue string) {
	db, err := connectDB()
	if err != nil {
		log.Printf("[metric-checker] connect DB error for alert: %v", err)
		return
	}

	// 如果 host_ip 为空，从 hosts 表查询
	hostIP := rule.HostIP
	if hostIP == "" {
		db.QueryRow(`SELECT ip_address FROM hosts WHERE id = $1`, rule.HostID).Scan(&hostIP)
	}

	// 构建告警消息 - 显示原始值
	displayValue := currentValue
	if originalValue != "" && originalValue != currentValue {
		displayValue = originalValue
	}
	operatorName := getOperatorName(rule.Operator)
	msg := fmt.Sprintf("【指标告警】\n规则名称: %s\n主机: %s（%s）\n监控字段: %s\n当前值: %s\n期望条件: %s %s",
		rule.Name, rule.HostName, hostIP, rule.Field,
		displayValue, operatorName, buildThresholdDesc(rule))

	log.Printf("[metric-checker] 发送告警: %s", msg)

	// 发送通知
	sendNotificationViaHTTP(db, msg, rule.NotificationChannels)
}

// sendNotificationViaHTTP 通过HTTP发送通知
func sendNotificationViaHTTP(db *sql.DB, message string, channels []string) {
	log.Printf("[metric-checker] 开始发送通知，目标渠道: %v", channels)

	if len(channels) == 0 {
		log.Printf("[metric-checker] 未配置告警渠道，跳过通知发送")
		return
	}

	// 在goroutine内部创建新的数据库连接
	db2, err := connectDB()
	if err != nil {
		log.Printf("[metric-checker] 创建通知数据库连接失败: %v", err)
		return
	}
	// 先确保 notification_configs 表存在
	db2.Exec(`CREATE TABLE IF NOT EXISTS notification_configs (
		id TEXT PRIMARY KEY,
		config_type TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		enabled BOOLEAN DEFAULT FALSE,
		config JSONB DEFAULT '{}',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)

	// 从数据库中读取所有通知配置到内存
	rows, err := db2.Query(`SELECT id, config_type, name, enabled, COALESCE(config::text, '{}')
		FROM notification_configs WHERE enabled = true`)
	if err != nil {
		log.Printf("[metric-checker] 查询通知配置失败: %v", err)
		return
	}
	defer rows.Close()

	// 收集需要发送的通知任务
	type notifyTask struct {
		configType string
		itemName   string
		itemCfg    map[string]interface{}
	}
	var tasks []notifyTask

	for rows.Next() {
		var id, configType, name, configStr string
		var enabled bool
		if err := rows.Scan(&id, &configType, &name, &enabled, &configStr); err != nil {
			continue
		}

		// 解析配置
		var config map[string]interface{}
		json.Unmarshal([]byte(configStr), &config)

		items, _ := config["items"].([]interface{})
		log.Printf("[metric-checker] 通知配置: type=%s, name=%s, enabled=%v, items=%d", configType, name, enabled, len(items))

		for _, item := range items {
			itemMap, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			if itemEnabled, _ := itemMap["enabled"].(bool); !itemEnabled {
				continue
			}
			itemName, _ := itemMap["name"].(string)
			itemCfg, _ := itemMap["config"].(map[string]interface{})

			// 检查当前 item 是否在选择的渠道中
			if len(channels) > 0 {
				found := false
				itemIdx := -1
				for i, item := range items {
					if im, ok := item.(map[string]interface{}); ok {
						if in, _ := im["name"].(string); in == itemName {
							itemIdx = i
							break
						}
					}
				}
				for _, ch := range channels {
					// 新格式: configId:itemIndex (稳定标识)
					if strings.Contains(ch, ":") {
						parts := strings.SplitN(ch, ":", 2)
						if len(parts) == 2 && parts[0] == id {
							if idx, err := strconv.Atoi(parts[1]); err == nil && idx == itemIdx {
								found = true
								break
							}
						}
					}
					// 兼容旧格式: 按名称匹配
					if ch == configType {
						found = true
						break
					}
					if ch == name {
						found = true
						break
					}
					if ch == itemName {
						found = true
						break
					}
					if len(ch) > 0 && (strings.Contains(name, ch) || strings.Contains(itemName, ch)) {
						found = true
						break
					}
				}
				if !found {
					log.Printf("[metric-checker] item %s 不在目标列表中，跳过", itemName)
					continue
				}
			}

			log.Printf("[metric-checker] 匹配成功: %s (%s)", itemName, configType)
			tasks = append(tasks, notifyTask{configType: configType, itemName: itemName, itemCfg: itemCfg})
		}
	}

	if len(tasks) == 0 {
		log.Printf("[metric-checker] 未找到匹配的通知配置")
		return
	}

	// 并发发送所有通知
	var wg sync.WaitGroup
	for _, task := range tasks {
		wg.Add(1)
		go func(t notifyTask) {
			defer wg.Done()
			sendNotifyByType(t.configType, t.itemCfg, message)
		}(task)
	}
	wg.Wait()
	log.Printf("[metric-checker] 通知发送完成，共 %d 个任务", len(tasks))
}

// sendNotifyByType 根据配置类型发送通知
func sendNotifyByType(configType string, itemCfg map[string]interface{}, message string) {
	switch configType {
	case "webhook":
		if itemCfg != nil {
			url, _ := itemCfg["webhook_url"].(string)
			if url != "" {
				log.Printf("[metric-checker] 发送 Webhook 通知到: %s", url)
				if err := sendWebhook(url, message); err != nil {
					log.Printf("[metric-checker] Webhook发送失败: %v", err)
				} else {
					log.Printf("[metric-checker] Webhook发送成功")
				}
			}
		}
	case "feishu":
		if itemCfg != nil {
			webhook, _ := itemCfg["webhook_url"].(string)
			secret, _ := itemCfg["webhook_secret"].(string)
			if webhook != "" {
				log.Printf("[metric-checker] 发送飞书通知到: %s", webhook)
				if err := sendFeishu(webhook, secret, message); err != nil {
					log.Printf("[metric-checker] 飞书通知发送失败: %v", err)
				} else {
					log.Printf("[metric-checker] 飞书通知发送成功")
				}
			}
		}
	case "dingtalk":
		if itemCfg != nil {
			webhook, _ := itemCfg["webhook_url"].(string)
			secret, _ := itemCfg["webhook_secret"].(string)
			if webhook != "" {
				log.Printf("[metric-checker] 发送钉钉通知到: %s", webhook)
				if err := sendDingtalk(webhook, secret, message); err != nil {
					log.Printf("[metric-checker] 钉钉通知发送失败: %v", err)
				} else {
					log.Printf("[metric-checker] 钉钉通知发送成功")
				}
			}
		}
	case "wechat":
		if itemCfg != nil {
			webhook, _ := itemCfg["webhook_url"].(string)
			if webhook != "" {
				log.Printf("[metric-checker] 发送企业微信通知到: %s", webhook)
				if err := sendWechat(webhook, message); err != nil {
					log.Printf("[metric-checker] 企业微信通知发送失败: %v", err)
				} else {
					log.Printf("[metric-checker] 企业微信通知发送成功")
				}
			}
		}
	case "email":
		if itemCfg != nil {
			smtpHost, _ := itemCfg["smtp_host"].(string)
			// smtp_port 可能是数字或字符串
			var smtpPort string
			switch v := itemCfg["smtp_port"].(type) {
			case string:
				smtpPort = v
			case float64:
				smtpPort = fmt.Sprintf("%d", int(v))
			}
			username, _ := itemCfg["smtp_user"].(string)
			password, _ := itemCfg["smtp_password"].(string)
			toAddr, _ := itemCfg["recipients"].(string)
			if smtpHost != "" && toAddr != "" {
				log.Printf("[metric-checker] 发送邮件通知到: %s via %s:%s", toAddr, smtpHost, smtpPort)
				if err := sendEmail(smtpHost, smtpPort, username, password, toAddr, "指标告警通知", message); err != nil {
					log.Printf("[metric-checker] 邮件通知发送失败: %v", err)
				} else {
					log.Printf("[metric-checker] 邮件通知发送成功")
				}
			}
		}
	}
}

// sendEmail 发送邮件通知
func sendEmail(smtpHost, smtpPort, username, password, toAddr, subject, body string) error {
	if smtpHost == "" || smtpPort == "" || username == "" || password == "" || toAddr == "" {
		return fmt.Errorf("邮件配置不完整")
	}

	addr := fmt.Sprintf("%s:%s", smtpHost, smtpPort)
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		username, toAddr, subject, body)

	// 尝试 SSL 连接
	err := sendMailSSL(addr, username, password, username, strings.Split(toAddr, ","), []byte(msg))
	if err != nil {
		log.Printf("[metric-checker] SSL邮件发送失败，尝试STARTTLS: %v", err)
		// 尝试 STARTTLS
		err = sendMailSTARTTLS(addr, username, password, username, strings.Split(toAddr, ","), []byte(msg))
	}
	return err
}

// sendMailSSL 通过SSL/TLS发送邮件
func sendMailSSL(addr, user, password, from string, to []string, msg []byte) error {
	host, _, _ := net.SplitHostPort(addr)
	conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		return err
	}
	defer conn.Close()

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer client.Close()

	if err = client.Auth(smtp.PlainAuth("", user, password, host)); err != nil {
		return err
	}
	if err = client.Mail(from); err != nil {
		return err
	}
	for _, addr := range to {
		if err = client.Rcpt(strings.TrimSpace(addr)); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	_, err = w.Write(msg)
	if err != nil {
		return err
	}
	err = w.Close()
	if err != nil {
		return err
	}
	return client.Quit()
}

// sendMailSTARTTLS 通过STARTTLS发送邮件
func sendMailSTARTTLS(addr, user, password, from string, to []string, msg []byte) error {
	host, _, _ := net.SplitHostPort(addr)
	client, err := smtp.Dial(addr)
	if err != nil {
		return err
	}
	defer client.Close()

	if ok, _ := client.Extension("STARTTLS"); ok {
		if err = client.StartTLS(&tls.Config{InsecureSkipVerify: true}); err != nil {
			return err
		}
	}

	if err = client.Auth(smtp.PlainAuth("", user, password, host)); err != nil {
		return err
	}
	if err = client.Mail(from); err != nil {
		return err
	}
	for _, addr := range to {
		if err = client.Rcpt(strings.TrimSpace(addr)); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	_, err = w.Write(msg)
	if err != nil {
		return err
	}
	err = w.Close()
	if err != nil {
		return err
	}
	return client.Quit()
}

// sendWebhook 发送Webhook通知
func sendWebhook(url, message string) error {
	payload := map[string]interface{}{
		"text": message,
	}
	body, _ := json.Marshal(payload)

	resp, err := http.Post(url, "application/json", strings.NewReader(string(body)))
	if err != nil {
		return fmt.Errorf("Webhook发送失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return fmt.Errorf("Webhook返回非200: %d", resp.StatusCode)
	}
	return nil
}

// sendFeishu 发送飞书通知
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

// sendDingtalk 发送钉钉通知
func sendDingtalk(webhookURL, secret, content string) error {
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

// sendWechat 发送企业微信通知
func sendWechat(webhookURL, content string) error {
	payload := map[string]interface{}{
		"msgtype": "text",
		"text":    map[string]string{"content": content},
	}
	return postJSON(webhookURL, payload, "errcode")
}

// postJSON 发送JSON请求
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

// getOperatorName 获取运算符中文名
func getOperatorName(op string) string {
	names := map[string]string{
		"gte":       "大于等于",
		"lte":       "小于等于",
		"eq":        "等于",
		"neq":       "不等于",
		"in":        "在范围内",
		"not_in":    "不在范围内",
		"not_empty": "不为空",
	}
	if name, ok := names[op]; ok {
		return name
	}
	return op
}

// buildThresholdDesc 构建阈值描述
func buildThresholdDesc(rule MetricRule) string {
	switch rule.Operator {
	case "in", "not_in":
		return fmt.Sprintf("[%s]", rule.Threshold)
	case "not_empty":
		return "不为空"
	default:
		return rule.Threshold
	}
}

// @Summary      测试指标规则
// @Description  手动触发一次指标规则检查，支持可选的 override 参数用于表单未保存时测试
// @Tags         指标告警
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "规则 ID"
// @Param        body  body      object  false  "可选的覆盖参数"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/metric-rules/{id}/test [post]
func TestMetricRule(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initMetricRuleTable(db)

	id := mux.Vars(r)["id"]

	var rule MetricRule
	var channelsJSON string
	var lastCheckAt sql.NullTime
	err = db.QueryRow(`SELECT id, name, host_id, host_name, COALESCE(host_ip,''), COALESCE(host_group_id,''),
		field, operator, threshold, COALESCE(clean_rule,''),
		check_interval, notification_channels, enabled, repeat_notify, last_check_at, last_status 
		FROM metric_rules WHERE id = $1`, id).Scan(&rule.ID, &rule.Name, &rule.HostID,
		&rule.HostName, &rule.HostIP, &rule.HostGroupID,
		&rule.Field, &rule.Operator, &rule.Threshold, &rule.CleanRule,
		&rule.CheckInterval, &channelsJSON, &rule.Enabled, &rule.RepeatNotify, &lastCheckAt, &rule.LastStatus)
	if err != nil {
		jsonError(w, "Rule not found", 404)
		return
	}
	json.Unmarshal([]byte(channelsJSON), &rule.NotificationChannels)

	// 解析可选的 override 参数，用于表单未保存时测试
	var override struct {
		CleanRule *string `json:"clean_rule"`
		Operator  *string `json:"operator"`
		Threshold *string `json:"threshold"`
	}
	json.NewDecoder(r.Body).Decode(&override)

	if override.CleanRule != nil {
		rule.CleanRule = *override.CleanRule
	}
	if override.Operator != nil {
		rule.Operator = *override.Operator
	}
	if override.Threshold != nil {
		rule.Threshold = *override.Threshold
	}

	// 如果是设备组规则，展开后逐台测试
	if rule.HostGroupID != "" {
		expandedRules := expandHostGroupRules(db, rule)
		if len(expandedRules) == 0 {
			jsonError(w, "该设备组内无设备", 404)
			return
		}

		type hostResult struct {
			HostID           string `json:"host_id"`
			HostName         string `json:"host_name"`
			HostIP           string `json:"host_ip"`
			CurrentValue     string `json:"current_value"`
			OriginalValue    string `json:"original_value,omitempty"`
			CleanRuleApplied bool   `json:"clean_rule_applied,omitempty"`
			Alarmed          bool   `json:"alarmed"`
			Status           string `json:"status"`
			Message          string `json:"message"`
			Error            string `json:"error,omitempty"`
		}
		var results []hostResult
		alarmedCount := 0

		for _, er := range expandedRules {
			hr := hostResult{
				HostID:   er.HostID,
				HostName: er.HostName,
				HostIP:   er.HostIP,
			}

			var currentValue string
			err = db.QueryRow(`SELECT value FROM sys_probe_results 
				WHERE host_id = $1 AND field = $2 
				ORDER BY created_at DESC LIMIT 1`, er.HostID, er.Field).Scan(&currentValue)
			if err != nil {
				hr.Error = "无探测结果数据"
				hr.Status = "unknown"
				hr.Message = fmt.Sprintf("%s: 无探测结果数据", er.HostName)
				results = append(results, hr)
				continue
			}

			originalValue := currentValue
			if er.CleanRule != "" {
				cleanedValue, err := executeCleanRule(er.CleanRule, currentValue)
				if err != nil {
					hr.Error = "清洗脚本执行失败: " + err.Error()
					hr.Status = "unknown"
					hr.Message = fmt.Sprintf("%s: 清洗脚本执行失败", er.HostName)
					results = append(results, hr)
					continue
				}
				hr.OriginalValue = originalValue
				hr.CleanRuleApplied = true
				currentValue = cleanedValue
			}

			alarmed := compareValue(currentValue, er.Operator, er.Threshold)
			newStatus := "normal"
			if alarmed {
				newStatus = "alarming"
				alarmedCount++
				go sendMetricAlert(er, currentValue, originalValue)
			}

			hr.CurrentValue = currentValue
			hr.Alarmed = alarmed
			hr.Status = newStatus
			hr.Message = fmt.Sprintf("%s: 当前值 %s, 状态: %s", er.HostName, currentValue, newStatus)
			results = append(results, hr)
		}

		resp := map[string]interface{}{
			"is_group":      true,
			"group_name":    rule.HostGroupName,
			"total_hosts":   len(expandedRules),
			"alarmed_count": alarmedCount,
			"normal_count":  len(expandedRules) - alarmedCount,
			"hosts":         results,
			"message":       fmt.Sprintf("设备组共 %d 台设备，%d 台告警，%d 台正常", len(expandedRules), alarmedCount, len(expandedRules)-alarmedCount),
		}
		if rule.CleanRule != "" {
			resp["clean_rule_applied"] = true
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
		return
	}

	// 单机规则：查询最新探测结果
	var currentValue string
	err = db.QueryRow(`SELECT value FROM sys_probe_results 
		WHERE host_id = $1 AND field = $2 
		ORDER BY created_at DESC LIMIT 1`, rule.HostID, rule.Field).Scan(&currentValue)
	if err != nil {
		if err == sql.ErrNoRows {
			jsonError(w, "该主机和字段无探测结果数据", 404)
			return
		}
		jsonError(w, "查询探测结果失败: "+err.Error(), 500)
		return
	}

	// 如果配置了清洗规则，执行清洗
	originalValue := currentValue
	if rule.CleanRule != "" {
		cleanedValue, err := executeCleanRule(rule.CleanRule, currentValue)
		if err != nil {
			jsonError(w, "清洗脚本执行失败: "+err.Error(), 500)
			return
		}
		log.Printf("[metric-test] rule=%s raw=%q clean_rule_len=%d cleaned=%q operator=%q threshold=%q", rule.Name, originalValue, len(rule.CleanRule), cleanedValue, rule.Operator, rule.Threshold)
		currentValue = cleanedValue
	} else {
		log.Printf("[metric-test] rule=%s raw=%q (no clean_rule) operator=%q threshold=%q", rule.Name, currentValue, rule.Operator, rule.Threshold)
	}

	// 执行比较
	alarmed := compareValue(currentValue, rule.Operator, rule.Threshold)
	log.Printf("[metric-test] rule=%s compare(%q, %q, %q) = %v", rule.Name, currentValue, rule.Operator, rule.Threshold, alarmed)
	newStatus := "normal"
	if alarmed {
		newStatus = "alarming"
	}

	// 如果告警，发送通知
	if alarmed {
		go sendMetricAlert(rule, currentValue, originalValue)
	}

	resp := map[string]interface{}{
		"current_value": currentValue,
		"alarmed":       alarmed,
		"status":        newStatus,
		"message":       fmt.Sprintf("当前值: %s, 状态: %s", currentValue, newStatus),
	}
	if rule.CleanRule != "" {
		resp["original_value"] = originalValue
		resp["clean_rule_applied"] = true
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// @Summary      获取通知配置列表
// @Description  获取所有通知配置列表
// @Tags         通知配置
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/notification-configs [get]
func ListNotificationConfigs(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	// 确保表存在
	db.Exec(`CREATE TABLE IF NOT EXISTS notification_configs (
		id TEXT PRIMARY KEY,
		config_type TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		enabled BOOLEAN DEFAULT FALSE,
		config JSONB DEFAULT '{}',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)

	rows, err := db.Query(`SELECT id, config_type, name, enabled, COALESCE(config::text, '{}'), created_at, updated_at 
		FROM notification_configs ORDER BY created_at DESC`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	type NotificationConfig struct {
		ID         string      `json:"id"`
		ConfigType string      `json:"config_type"`
		Name       string      `json:"name"`
		Enabled    bool        `json:"enabled"`
		Config     interface{} `json:"config"`
		CreatedAt  string      `json:"created_at"`
		UpdatedAt  string      `json:"updated_at"`
	}

	var items []NotificationConfig
	for rows.Next() {
		var n NotificationConfig
		var configStr string
		if err := rows.Scan(&n.ID, &n.ConfigType, &n.Name, &n.Enabled, &configStr, &n.CreatedAt, &n.UpdatedAt); err != nil {
			continue
		}
		if !handlers.IsNotificationTypeAllowed(n.ConfigType) {
			continue
		}
		json.Unmarshal([]byte(configStr), &n.Config)
		items = append(items, n)
	}
	if items == nil {
		items = []NotificationConfig{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}
