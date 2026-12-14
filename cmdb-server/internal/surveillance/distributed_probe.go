package surveillance

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Redis Key 前缀
const (
	RedisKeyProbeQueue      = "surveillance:probe:queue"       // 探测任务队列 (List)
	RedisKeyProbeTask       = "surveillance:probe:task:"       // 任务详情 (Hash)
	RedisKeyProbeResult     = "surveillance:probe:result:"     // 探测结果 (Hash)
	RedisKeyWorkerReg       = "surveillance:worker:reg"        // Worker注册 (Set)
	RedisKeyWorkerHeartbeat = "surveillance:worker:heartbeat:" // Worker心跳 (String)
	RedisKeyTaskLock        = "surveillance:probe:lock:"       // 任务锁 (String)
)

// Lua 脚本：原子性校验 owner 并删除锁
var releaseLockScript = redis.NewScript(`
	if redis.call("GET", KEYS[1]) == ARGV[1] then
		return redis.call("DEL", KEYS[1])
	end
	return 0
`)

// releaseLockWithOwner 使用 Lua 脚本原子性校验 owner 后释放锁
func releaseLockWithOwner(rdb *redis.Client, lockKey string, owner string) {
	if rdb == nil || owner == "" {
		return
	}
	ctx := context.Background()
	if err := releaseLockScript.Run(ctx, rdb, []string{lockKey}, owner).Err(); err != nil {
		log.Printf("[distributed-probe] 释放锁失败 %s: %v", lockKey, err)
	}
}

// 分布式探测配置
type DistributedProbeConfig struct {
	RedisAddr     string
	RedisPassword string
	RedisDB       int
	WorkerID      string
	MaxConcurrent int
	HeartbeatTTL  time.Duration
}

// 分布式探测器
type DistributedProbe struct {
	config   *DistributedProbeConfig
	rdb      *redis.Client
	workerID string
	running  bool
	stopCh   chan struct{}
	wg       sync.WaitGroup
	tasks    map[string]*ProbeTask
	tasksMu  sync.Mutex
}

var globalDistributedProbe *DistributedProbe

// InitDistributedProbe 初始化分布式探测器
func InitDistributedProbe(cfg *DistributedProbeConfig) *DistributedProbe {
	if cfg == nil {
		return nil
	}

	if cfg.WorkerID == "" {
		hostname, _ := os.Hostname()
		cfg.WorkerID = fmt.Sprintf("worker-%s-%d", hostname, os.Getpid())
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 20
	}
	if cfg.HeartbeatTTL <= 0 {
		cfg.HeartbeatTTL = 30 * time.Second
	}

	dp := &DistributedProbe{
		config:   cfg,
		workerID: cfg.WorkerID,
		stopCh:   make(chan struct{}),
		tasks:    make(map[string]*ProbeTask),
	}

	// 初始化Redis客户端
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Printf("[distributed-probe] Redis连接失败: %v, 降级为单机模式", err)
		return nil
	}

	dp.rdb = rdb
	globalDistributedProbe = dp
	log.Printf("[distributed-probe] Redis模式已启用, WorkerID=%s, Addr=%s", cfg.WorkerID, cfg.RedisAddr)
	return dp
}

// Start 启动分布式探测器
func (dp *DistributedProbe) Start() {
	if dp == nil || dp.rdb == nil {
		return
	}

	dp.running = true
	ctx := context.Background()

	// 注册Worker
	dp.registerWorker(ctx)

	// 启动心跳
	dp.wg.Add(1)
	go dp.heartbeatLoop(ctx)

	// 启动任务消费者
	dp.wg.Add(1)
	go dp.taskConsumer(ctx)

	// 启动任务执行器
	for i := 0; i < dp.config.MaxConcurrent; i++ {
		dp.wg.Add(1)
		go dp.taskExecutor(ctx, i)
	}

	log.Printf("[distributed-probe] Worker已启动, 最大并发=%d", dp.config.MaxConcurrent)
}

// Stop 停止分布式探测器
func (dp *DistributedProbe) Stop() {
	if dp == nil {
		return
	}
	dp.running = false
	close(dp.stopCh)
	dp.wg.Wait()
	dp.unregisterWorker(context.Background())
	if dp.rdb != nil {
		dp.rdb.Close()
	}
}

// registerWorker 注册Worker
func (dp *DistributedProbe) registerWorker(ctx context.Context) {
	pipe := dp.rdb.Pipeline()
	pipe.SAdd(ctx, RedisKeyWorkerReg, dp.workerID)
	pipe.Set(ctx, RedisKeyWorkerHeartbeat+dp.workerID, "1", dp.config.HeartbeatTTL)
	pipe.Exec(ctx)
	log.Printf("[distributed-probe] Worker已注册: %s", dp.workerID)
}

// unregisterWorker 注销Worker
func (dp *DistributedProbe) unregisterWorker(ctx context.Context) {
	if dp.rdb == nil {
		return
	}
	pipe := dp.rdb.Pipeline()
	pipe.SRem(ctx, RedisKeyWorkerReg, dp.workerID)
	pipe.Del(ctx, RedisKeyWorkerHeartbeat+dp.workerID)
	pipe.Exec(ctx)
	log.Printf("[distributed-probe] Worker已注销: %s", dp.workerID)
}

// heartbeatLoop 心跳循环
func (dp *DistributedProbe) heartbeatLoop(ctx context.Context) {
	defer dp.wg.Done()
	ticker := time.NewTicker(dp.config.HeartbeatTTL / 3)
	defer ticker.Stop()

	for {
		select {
		case <-dp.stopCh:
			return
		case <-ticker.C:
			if dp.running {
				dp.rdb.Set(ctx, RedisKeyWorkerHeartbeat+dp.workerID, "1", dp.config.HeartbeatTTL)
			}
		}
	}
}

// taskConsumer 任务消费者 - 从Redis队列获取任务
func (dp *DistributedProbe) taskConsumer(ctx context.Context) {
	defer dp.wg.Done()

	for {
		select {
		case <-dp.stopCh:
			return
		default:
			// 使用BLPOP阻塞等待任务
			result, err := dp.rdb.BLPop(ctx, 5*time.Second, RedisKeyProbeQueue).Result()
			if err != nil {
				if err == redis.Nil {
					continue
				}
				log.Printf("[distributed-probe] 获取任务失败: %v", err)
				time.Sleep(1 * time.Second)
				continue
			}

			if len(result) < 2 {
				continue
			}

			var taskData ProbeDistributedTask
			if err := json.Unmarshal([]byte(result[1]), &taskData); err != nil {
				log.Printf("[distributed-probe] 解析任务数据失败: %v", err)
				continue
			}

			// 尝试获取任务锁
			lockKey := RedisKeyTaskLock + taskData.TaskID
			locked, err := dp.rdb.SetNX(ctx, lockKey, dp.workerID, 10*time.Minute).Result()
			if err != nil || !locked {
				log.Printf("[distributed-probe] 获取任务锁失败: taskID=%s", taskData.TaskID)
				continue
			}

			log.Printf("[distributed-probe] 获取到任务: taskID=%s, hosts=%d", taskData.TaskID, len(taskData.Hosts))
			dp.tasksMu.Lock()
			dp.tasks[taskData.TaskID] = &ProbeTask{
				ID:         taskData.TaskID,
				TemplateID: taskData.TemplateID,
				Status:     "running",
				TotalHosts: len(taskData.Hosts),
				StartedAt:  time.Now(),
			}
			dp.tasksMu.Unlock()
		}
	}
}

// taskExecutor 任务执行器
func (dp *DistributedProbe) taskExecutor(ctx context.Context, workerIdx int) {
	defer dp.wg.Done()

	for {
		select {
		case <-dp.stopCh:
			return
		default:
			// 从本地任务队列获取任务执行
			dp.tasksMu.Lock()
			var taskID string
			for id, task := range dp.tasks {
				if task.Status == "running" {
					taskID = id
					break
				}
			}
			dp.tasksMu.Unlock()

			if taskID == "" {
				time.Sleep(500 * time.Millisecond)
				continue
			}

			// 执行探测任务
			dp.executeProbeTask(ctx, taskID)
		}
	}
}

// executeProbeTask 执行探测任务
func (dp *DistributedProbe) executeProbeTask(ctx context.Context, taskID string) {
	// 使用Redis分布式锁防止同一任务被多个worker并发执行
	lockKey := "probe:exec_lock:" + taskID
	locked, err := dp.rdb.SetNX(ctx, lockKey, dp.workerID, 5*time.Minute).Result()
	if err != nil || !locked {
		log.Printf("[distributed-probe] 获取执行锁失败或任务正在执行: taskID=%s", taskID)
		return
	}
	defer releaseLockWithOwner(dp.rdb, lockKey, dp.workerID)

	dp.tasksMu.Lock()
	task, exists := dp.tasks[taskID]
	if !exists || task.Status != "running" {
		dp.tasksMu.Unlock()
		return
	}
	dp.tasksMu.Unlock()

	// 从Redis获取任务详情
	taskKey := RedisKeyProbeTask + taskID
	taskJSON, err := dp.rdb.Get(ctx, taskKey).Result()
	if err != nil {
		log.Printf("[distributed-probe] 获取任务详情失败: %v", err)
		return
	}

	if taskJSON == "" {
		return
	}

	// 解析任务数据
	var taskDetail struct {
		TemplateID string `json:"template_id"`
		Hosts      string `json:"hosts"`
	}
	if err := json.Unmarshal([]byte(taskJSON), &taskDetail); err != nil {
		log.Printf("[distributed-probe] 解析任务数据失败: %v", err)
		return
	}

	templateID := taskDetail.TemplateID
	hostsJSON := taskDetail.Hosts

	var hostIDs []string
	if err := json.Unmarshal([]byte(hostsJSON), &hostIDs); err != nil {
		log.Printf("[distributed-probe] 解析主机列表失败: %v", err)
		return
	}

	// 获取探测模版
	db, err := connectDB()
	if err != nil {
		log.Printf("[distributed-probe] 数据库连接失败: %v", err)
		return
	}

	var tmpl ProbeTemplate
	err = db.QueryRow(`SELECT id, name, probe_type, port, timeout, COALESCE(snmp_version,'v2c'), COALESCE(community,''), COALESCE(snmp_user,''), COALESCE(snmp_auth_pwd,''), COALESCE(snmp_enc_pwd,'') FROM probe_templates WHERE id=$1`, templateID).
		Scan(&tmpl.ID, &tmpl.Name, &tmpl.ProbeType, &tmpl.Port, &tmpl.Timeout, &tmpl.SnmpVersion, &tmpl.Community, &tmpl.SnmpUser, &tmpl.SnmpAuthPwd, &tmpl.SnmpEncPwd)
	if err != nil {
		log.Printf("[distributed-probe] 获取探测模版失败: %v", err)
		return
	}

	// 获取主机信息
	placeholders := make([]string, len(hostIDs))
	args := make([]interface{}, len(hostIDs))
	for i, id := range hostIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}

	query := fmt.Sprintf(`SELECT id, name, ip_address, port FROM hosts WHERE id IN (%s)`, joinStrings(placeholders, ","))
	rows, err := db.Query(query, args...)
	if err != nil {
		log.Printf("[distributed-probe] 获取主机信息失败: %v", err)
		return
	}
	defer rows.Close()

	var hosts []HostRecord
	for rows.Next() {
		var h HostRecord
		if err := rows.Scan(&h.ID, &h.Name, &h.IPAddress, &h.Port); err != nil {
			continue
		}
		hosts = append(hosts, h)
	}

	// 执行探测
	results := make([]ProbeResult, len(hosts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, dp.config.MaxConcurrent)

	for i, host := range hosts {
		wg.Add(1)
		go func(idx int, h HostRecord) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx] = probeSingleHost(h, tmpl)
		}(i, host)
	}
	wg.Wait()

	// 更新数据库中的主机状态
	for _, result := range results {
		db.Exec(`UPDATE hosts SET status=$1 WHERE id=$2`, result.Status, result.HostID)
	}

	// 保存探测历史
	saveProbeHistory(db, tmpl.ID, tmpl.Name, results)

	// 更新任务状态
	now := time.Now()
	dp.tasksMu.Lock()
	task.Status = "completed"
	task.EndedAt = &now
	dp.tasksMu.Unlock()

	// 将结果写入Redis
	resultJSON, _ := json.Marshal(results)
	dp.rdb.HSet(ctx, RedisKeyProbeResult+taskID, map[string]interface{}{
		"status":   "completed",
		"results":  string(resultJSON),
		"ended_at": now.Format(time.RFC3339),
	})

	// 释放任务锁
	releaseLockWithOwner(dp.rdb, RedisKeyTaskLock+taskID, dp.workerID)

	log.Printf("[distributed-probe] 任务完成: taskID=%s, hosts=%d", taskID, len(hosts))
}

// SubmitProbeTask 提交探测任务到分布式队列
func SubmitProbeTask(taskID, templateID string, hostIDs []string) error {
	if globalDistributedProbe == nil || globalDistributedProbe.rdb == nil {
		return fmt.Errorf("分布式探测器未初始化")
	}

	ctx := context.Background()

	// 使用新key格式避免与旧Hash类型冲突
	taskKey := RedisKeyProbeTask + taskID

	// 先删除可能存在的旧key（兼容旧数据）
	globalDistributedProbe.rdb.Del(ctx, taskKey)

	// 存储任务详情
	hostsJSON, _ := json.Marshal(hostIDs)
	taskData := map[string]interface{}{
		"template_id": templateID,
		"hosts":       string(hostsJSON),
		"status":      "pending",
		"created_at":  time.Now().Format(time.RFC3339),
	}
	taskJSON, _ := json.Marshal(taskData)

	// SetNX: 只有当key不存在时才设置
	ok, err := globalDistributedProbe.rdb.SetNX(ctx, taskKey, string(taskJSON), 30*time.Minute).Result()
	if err != nil {
		return fmt.Errorf("存储任务失败: %w", err)
	}
	if !ok {
		log.Printf("[distributed-probe] 任务已存在，跳过: taskID=%s", taskID)
		return nil
	}

	// 将任务ID放入队列
	queueTask := ProbeDistributedTask{
		TaskID:     taskID,
		TemplateID: templateID,
		Hosts:      hostIDs,
	}
	queueJSON, _ := json.Marshal(queueTask)
	globalDistributedProbe.rdb.RPush(ctx, RedisKeyProbeQueue, string(queueJSON))

	log.Printf("[distributed-probe] 任务已提交: taskID=%s, hosts=%d", taskID, len(hostIDs))
	return nil
}

// GetDistributedProbeStatus 获取分布式探测器状态
func GetDistributedProbeStatus() map[string]interface{} {
	if globalDistributedProbe == nil {
		return map[string]interface{}{
			"mode": "standalone",
		}
	}

	ctx := context.Background()
	workers, _ := globalDistributedProbe.rdb.SMembers(ctx, RedisKeyWorkerReg).Result()
	queueLen, _ := globalDistributedProbe.rdb.LLen(ctx, RedisKeyProbeQueue).Result()

	return map[string]interface{}{
		"mode":         "distributed",
		"worker_id":    globalDistributedProbe.workerID,
		"workers":      workers,
		"queue_length": queueLen,
	}
}

// ProbeDistributedTask 分布式探测任务
type ProbeDistributedTask struct {
	TaskID     string   `json:"task_id"`
	TemplateID string   `json:"template_id"`
	Hosts      []string `json:"hosts"`
}

// joinStrings 连接字符串
func joinStrings(strs []string, sep string) string {
	result := ""
	for i, s := range strs {
		if i > 0 {
			result += sep
		}
		result += s
	}
	return result
}

// IsDistributedMode 是否为分布式模式
func IsDistributedMode() bool {
	return globalDistributedProbe != nil && globalDistributedProbe.rdb != nil
}

// GetWorkerID 获取当前WorkerID
func GetWorkerID() string {
	if globalDistributedProbe == nil {
		return ""
	}
	return globalDistributedProbe.workerID
}

// LoadDistributedConfig 从 cmdb-server 注入的配置加载分布式配置
func LoadDistributedConfig() *DistributedProbeConfig {
	if redisClientConfig == nil || redisClientConfig.Addr == "" {
		return nil
	}
	return &DistributedProbeConfig{
		RedisAddr:     redisClientConfig.Addr,
		RedisPassword: redisClientConfig.Password,
		RedisDB:       redisClientConfig.DB,
		MaxConcurrent: 20,
		HeartbeatTTL:  30 * time.Second,
	}
}
