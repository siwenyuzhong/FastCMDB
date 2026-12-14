package monitor

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var redisClient *redis.Client

// Redis 连接参数由 cmdb-server main 从 local_config.yaml 的 SCHEDULER.redis_* 注入。
// 以前这里会自己再解析一遍 local_config.yaml 的顶层 REDIS 段，与 SCHEDULER.redis_addr 重复，
// 两处不一致时端口检查的锁和调度器会连到不同实例——现在全代码只有 SCHEDULER 一个来源。
var (
	redisAddr     string
	redisPassword string
	redisDB       int
)

// SetRedis 注入 Redis 连接参数，需在 StartBackground 之前调用；addr 为空则不启用分布式锁。
func SetRedis(addr, password string, db int) {
	redisAddr, redisPassword, redisDB = strings.TrimSpace(addr), password, db
}

func initRedis() {
	if redisAddr == "" {
		logger("No Redis config found (SCHEDULER.redis_addr 为空), distributed lock disabled")
		return
	}
	redisClient = redis.NewClient(&redis.Options{
		Addr:     redisAddr,
		Password: redisPassword,
		DB:       redisDB,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := redisClient.Ping(ctx).Err(); err != nil {
		logger("Redis connect failed: %v, distributed lock disabled", err)
		redisClient = nil
		return
	}
	logger("Redis connected: %s db=%d", redisAddr, redisDB)
}

// fallbackLockPrefix 标记「本进程降级锁」返回的 owner。
//
// Redis 未配置或抖动时，原来的 tryRedisLock 一律返回空串，调用方把空串当作
// 「没抢到锁」：refreshTickers 每 10 秒直接 return，端口检查整体永远不执行。
// 现在改为降级到进程内锁：单实例部署照常跑，多实例退化为「各跑各的」
// （比彻底不跑更可接受，且检查结果写入本身是 upsert，不会写坏数据）。
const fallbackLockPrefix = "local:"

var localLocks = struct {
	sync.Mutex
	m map[string]time.Time
}{m: make(map[string]time.Time)}

// tryRedisLock 尝试获取分布式锁，返回 owner ID（成功时），失败返回空字符串
func tryRedisLock(lockKey string, ttl time.Duration) string {
	if redisClient == nil {
		return tryLocalLock(lockKey, ttl)
	}
	owner := uuid.New().String()
	ctx := context.Background()
	ok, err := redisClient.SetNX(ctx, "lock:"+lockKey, owner, ttl).Result()
	if err != nil {
		// Redis 抖动时不能直接放行（多实例会同时执行），也不能让检查永久停摆：降级进程内锁。
		logger("Redis SetNX error for %s: %v，降级为进程内锁", lockKey, err)
		return tryLocalLock(lockKey, ttl)
	}
	if !ok {
		return ""
	}
	return owner
}

func isLocalLockOwner(owner string) bool {
	return strings.HasPrefix(owner, fallbackLockPrefix)
}

// tryLocalLock 抢进程内锁：已存在且未过期视为抢锁失败。
func tryLocalLock(lockKey string, ttl time.Duration) string {
	if ttl <= 0 {
		return ""
	}
	now := time.Now()
	owner := fallbackLockPrefix + uuid.New().String()

	localLocks.Lock()
	defer localLocks.Unlock()
	if exp, ok := localLocks.m[lockKey]; ok && now.Before(exp) {
		return ""
	}
	localLocks.m[lockKey] = now.Add(ttl)
	return owner
}

// releaseLocalLock 释放进程内锁（同一 key 在 ttl 内不会被第二个人拿到，前缀匹配即可）。
func releaseLocalLock(lockKey, owner string) {
	if !isLocalLockOwner(owner) {
		return
	}
	localLocks.Lock()
	delete(localLocks.m, lockKey)
	localLocks.Unlock()
}

// releaseRedisLock 释放分布式锁（仅当持有者匹配时才释放）
func releaseRedisLock(lockKey string, owner string) {
	if owner == "" {
		return
	}
	if isLocalLockOwner(owner) {
		releaseLocalLock(lockKey, owner)
		return
	}
	if redisClient == nil {
		return
	}
	ctx := context.Background()
	// Lua 脚本：原子性校验 owner 并删除
	script := redis.NewScript(`
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			return redis.call("DEL", KEYS[1])
		end
		return 0
	`)
	if err := script.Run(ctx, redisClient, []string{"lock:" + lockKey}, owner).Err(); err != nil {
		logger("Redis release lock %s failed: %v", lockKey, err)
	}
}
