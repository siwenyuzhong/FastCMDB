package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

type checkResult struct {
	ItemID string
	Up     bool
	Error  string
}

// Global worker pool and notification limiter
var (
	checkWorkerPool     *WorkerPool
	notificationLimiter *NotificationLimiter
	activeGoroutines    int64
	totalChecks         int64
	totalAlerts         int64
)

func init() {
	checkWorkerPool = NewWorkerPool(50)
	notificationLimiter = NewNotificationLimiter(20, 30*time.Second)
	checkWorkerPool.Start()
}

type monitorTicker struct {
	ticker *time.Ticker
	cancel context.CancelFunc
}

func startChecker() {
	logger("端口检查器已启动")
	checkTicker := time.NewTicker(10 * time.Second)
	defer checkTicker.Stop()

	itemTickers := make(map[string]*monitorTicker)
	itemTickersMu := sync.Mutex{}

	refreshTickers := func() {
		// 分布式锁：确保只有一个实例执行refreshTickers
		owner := tryRedisLock("monitor:refresh_tickers", 8*time.Second)
		if owner == "" {
			return
		}
		defer releaseRedisLock("monitor:refresh_tickers", owner)

		items, err := loadMonitorItems()
		if err != nil {
			logger("加载监控项失败: %v", err)
			return
		}

		activeIDs := make(map[string]bool)
		for _, item := range items {
			if !item.Enabled {
				continue
			}
			activeIDs[item.ID] = true
			itemTickersMu.Lock()
			if _, exists := itemTickers[item.ID]; !exists {
				interval := time.Duration(item.CheckInterval) * time.Second
				if interval < 10 {
					interval = 10
				}
				ticker := time.NewTicker(interval)
				ctx, cancel := context.WithCancel(context.Background())
				itemTickers[item.ID] = &monitorTicker{ticker: ticker, cancel: cancel}
				safeGo("monitor-item:"+item.ID, func() {
					for {
						select {
						case <-ticker.C:
							// 先占执行槽位再干活：池子满时直接跳过这一轮，
							// 而不是把已经取出的数据堆在队列里排队（会无界积压）。
							// 监控是周期性的，下一轮会重新来过。
							if !checkWorkerPool.TryAcquire() {
								continue
							}
							// Submit 内部负责归还槽位：入队成功后由 worker 在执行结束时还，
							// 队列满被丢弃时就地还。这里不再重复 Release。
							checkWorkerPool.Submit(func() {
								atomic.AddInt64(&activeGoroutines, 1)
								defer atomic.AddInt64(&activeGoroutines, -1)
								atomic.AddInt64(&totalChecks, 1)
								checkAndNotify(item.ID)
							})
						case <-ctx.Done():
							return
						}
					}
				})
				logger("启动监控 %s (%s:%d), 间隔 %ds", item.Name, item.TargetHost, item.TargetPort, item.CheckInterval)
			}
			itemTickersMu.Unlock()
		}

		itemTickersMu.Lock()
		for id, mt := range itemTickers {
			if !activeIDs[id] {
				mt.cancel()
				mt.ticker.Stop()
				delete(itemTickers, id)
				logger("停止监控 %s", id)
			}
		}
		itemTickersMu.Unlock()
	}

	safeGo("monitor-checker", func() {
		refreshTickers()
		for range checkTicker.C {
			// 单轮 panic 不能带走整个端口检查器
			guardRound("monitor-refresh", refreshTickers)
		}
	})
}

func loadMonitorItems() ([]MonitorItem, error) {
	rows, err := DB.Query(`SELECT id, name, target_host, target_port, check_interval, enabled, COALESCE(notify_channels,'[]'), COALESCE(alert_message,''), repeat_notify, COALESCE(created_by,''), created_at, updated_at FROM monitor_items ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []MonitorItem
	for rows.Next() {
		var item MonitorItem
		var channelsStr string
		if err := rows.Scan(&item.ID, &item.Name, &item.TargetHost, &item.TargetPort, &item.CheckInterval, &item.Enabled, &channelsStr, &item.AlertMessage, &item.RepeatNotify, &item.CreatedBy, &item.CreatedAt, &item.UpdatedAt); err != nil {
			continue
		}
		json.Unmarshal([]byte(channelsStr), &item.NotifyChannels)
		if item.NotifyChannels == nil {
			item.NotifyChannels = []string{}
		}
		items = append(items, item)
	}
	return items, nil
}

func checkAndNotify(itemID string) {
	lockKey := "monitor_check_" + itemID
	locked, err := tryLockWithTimeout(lockKey, 30*time.Second)
	if err != nil {
		logger("获取分布式锁失败 %s: %v", lockKey, err)
		return
	}
	if !locked {
		return
	}
	defer unlock(lockKey)

	var item MonitorItem
	var channelsStr string
	err = DB.QueryRow(
		`SELECT id, name, target_host, target_port, check_interval, enabled, COALESCE(notify_channels,'[]'), COALESCE(alert_message,''), repeat_notify, COALESCE(created_by,'') FROM monitor_items WHERE id=$1`, itemID).
		Scan(&item.ID, &item.Name, &item.TargetHost, &item.TargetPort, &item.CheckInterval, &item.Enabled, &channelsStr, &item.AlertMessage, &item.RepeatNotify, &item.CreatedBy)
	if err != nil {
		logger("查询监控项失败 %s: %v", itemID, err)
		return
	}
	json.Unmarshal([]byte(channelsStr), &item.NotifyChannels)
	if item.NotifyChannels == nil {
		item.NotifyChannels = []string{}
	}
	if !item.Enabled {
		return
	}

	up := checkPort(item.TargetHost, item.TargetPort)

	if !up {
		msg := buildAlertMessage(item.AlertMessage, "down", item.Name, item.TargetHost, item.TargetPort, item.CreatedBy)

		if item.RepeatNotify {
			// 重复告警: 每次检测到端口不通都创建告警事件并发送通知
			now := time.Now().UTC().Format(time.RFC3339)
			id := uuid4()
			DB.Exec(`INSERT INTO alert_events (id, monitor_item_id, item_name, target_host, target_port, alert_type, message, status, created_at) VALUES ($1,$2,$3,$4,$5,'down',$6,'pending',$7)`,
				id, item.ID, item.Name, item.TargetHost, item.TargetPort, msg, now)
			atomic.AddInt64(&totalAlerts, 1)
			notificationLimiter.Submit(func() {
				sendNotification(msg, item.NotifyChannels)
			})
			logger("告警: %s", msg)
		} else {
			// 单次告警: 仅当不存在未恢复告警时才发送
			hasUnresolved := false
			DB.QueryRow(`SELECT COUNT(*) FROM alert_events WHERE monitor_item_id=$1 AND alert_type='down' AND status!='resolved'`, item.ID).Scan(&hasUnresolved)
			if !hasUnresolved {
				now := time.Now().UTC().Format(time.RFC3339)
				id := uuid4()
				DB.Exec(`INSERT INTO alert_events (id, monitor_item_id, item_name, target_host, target_port, alert_type, message, status, created_at) VALUES ($1,$2,$3,$4,$5,'down',$6,'pending',$7)`,
					id, item.ID, item.Name, item.TargetHost, item.TargetPort, msg, now)
				atomic.AddInt64(&totalAlerts, 1)
				notificationLimiter.Submit(func() {
					sendNotification(msg, item.NotifyChannels)
				})
				logger("告警: %s", msg)
			}
		}
	} else {
		var unresolvedID string
		err := DB.QueryRow(`SELECT id FROM alert_events WHERE monitor_item_id=$1 AND alert_type='down' AND status!='resolved' ORDER BY created_at DESC LIMIT 1`, item.ID).Scan(&unresolvedID)
		if err == nil && unresolvedID != "" {
			now := time.Now().UTC().Format(time.RFC3339)
			msg := buildAlertMessage(item.AlertMessage, "recovery", item.Name, item.TargetHost, item.TargetPort, item.CreatedBy)
			DB.Exec(`UPDATE alert_events SET status='resolved', resolved_at=$1 WHERE id=$2`, now, unresolvedID)

			id := uuid4()
			DB.Exec(`INSERT INTO alert_events (id, monitor_item_id, item_name, target_host, target_port, alert_type, message, status, created_at, resolved_at) VALUES ($1,$2,$3,$4,$5,'recovery',$6,'resolved',$7,$7)`,
				id, item.ID, item.Name, item.TargetHost, item.TargetPort, msg, now)

			notificationLimiter.Submit(func() {
				sendNotification(msg, item.NotifyChannels)
			})
			logger("恢复: %s", msg)
		}
	}
}

func buildAlertMessage(template, alertType, name, host string, port int, createdBy string) string {
	now := time.Now().Format("2006-01-02 15:04:05")
	if template == "" {
		if alertType == "down" {
			return fmt.Sprintf("⚠️ [端口告警] %s (%s:%d) 无法连接，请检查服务状态", name, host, port)
		}
		return fmt.Sprintf("✅ [恢复通知] %s (%s:%d) 已恢复连接", name, host, port)
	}
	user := createdBy
	if user == "" {
		user = "system"
	}
	r := strings.NewReplacer(
		"{name}", name,
		"{host}", host,
		"{port}", fmt.Sprintf("%d", port),
		"{alert_type}", alertType,
		"{time}", now,
		"{user}", user,
	)
	return r.Replace(template)
}

func checkPort(host string, port int) bool {
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func uuid4() string {
	return uuid.New().String()
}

// GetCheckerStats returns checker statistics
func GetCheckerStats() map[string]interface{} {
	return map[string]interface{}{
		"active_goroutines": atomic.LoadInt64(&activeGoroutines),
		"total_checks":      atomic.LoadInt64(&totalChecks),
		"total_alerts":      atomic.LoadInt64(&totalAlerts),
		"worker_pool":       checkWorkerPool.Stats(),
	}
}

// @Summary      获取监控统计信息
// @Description  获取监控系统的实时统计数据
// @Tags         监控管理
// @Accept       json
// @Produce      json
// @Success      200   {object}  map[string]any
// @Router       /monitor/stats [get]
// getMonitorStats returns the live checker statistics (monitor/stats).
func getMonitorStats(w http.ResponseWriter, r *http.Request) {
	stats := GetCheckerStats()
	stats["timestamp"] = time.Now().Format(time.RFC3339)
	jsonResult(w, stats)
}
