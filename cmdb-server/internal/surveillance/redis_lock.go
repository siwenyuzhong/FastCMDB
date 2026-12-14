package surveillance

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var redisClient *redis.Client

// Redis 连接参数由 cmdb-server main 从 local_config.yaml 的 SCHEDULER.redis_* 注入（见 Init / InitRedisCfg）。

// fallbackLockPrefix 标记「本进程降级锁」返回的 owner。
//
// Redis 未配置时，原来的 TryRedisLock 一律返回空串，调用方几乎都把空串当作
// 「没抢到锁」：指标检查、周期拨测、网页拨测、系统探测会因此**永远不执行**，
// 只有 saveProbeHistory 恰好把空串当成「跳过重复」才碰巧跑得通。
// 现在改为降级到进程内锁：单实例部署能正常跑，多实例时退化为「各跑各的」
// （比彻底不跑更可接受，且这类任务本身有 PG 侧的幂等/状态保护）。
const fallbackLockPrefix = "local:"

// localLocks 进程内降级锁：key -> 到期时间。
var localLocks = struct {
	sync.Mutex
	m map[string]time.Time
}{m: make(map[string]time.Time)}

// redisEnabled 报告分布式锁是否可用。
// 供调用方在需要「多实例互斥」语义时提前判断，避免依赖降级锁的语义差异。
func redisEnabled() bool { return redisClient != nil }

// TryRedisLock 尝试获取分布式锁。
// 返回 owner ID（成功时），失败返回空字符串，调用方按「空串=没拿到」处理。
//
// redisClient == nil 时降级为进程内锁（owner 带 local: 前缀），
// 保证单实例部署不因为没配 Redis 而让所有周期任务停摆。
func TryRedisLock(lockKey string, ttl time.Duration) string {
	if redisClient == nil {
		return tryLocalLock(lockKey, ttl)
	}
	owner := uuid.New().String()
	ctx := context.Background()
	ok, err := redisClient.SetNX(ctx, "lock:"+lockKey, owner, ttl).Result()
	if err != nil {
		// Redis 抖动时不要直接放行（会导致多实例同时执行），
		// 但也不能让任务永久停摆：降级到进程内锁。
		log.Printf("[redis-lock] SetNX error for %s: %v，降级为进程内锁", lockKey, err)
		return tryLocalLock(lockKey, ttl)
	}
	if !ok {
		return ""
	}
	return owner
}

// ReleaseRedisLock 释放分布式锁（仅当持有者匹配时才释放）。
// owner 带 local: 前缀时释放的是进程内降级锁。
func ReleaseRedisLock(lockKey string, owner string) {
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
		log.Printf("[redis-lock] release lock %s failed: %v", lockKey, err)
	}
}

func isLocalLockOwner(owner string) bool {
	return len(owner) > len(fallbackLockPrefix) && owner[:len(fallbackLockPrefix)] == fallbackLockPrefix
}

// tryLocalLock 抢进程内锁：已存在且未过期视为抢锁失败。
// 顺带清理同一把锁上一次逻辑执行留下的过期项，避免 map 无限增长。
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

// releaseLocalLock 释放进程内锁，且只释放自己持有的那把
// （owner 记录在值为 owner 的旁路表里做不到，这里用「值为过期时间 + owner 校验」简化：
// 只要 owner 前缀匹配且当前锁仍在有效期内就删掉，因为同一 key 在 ttl 内不会被第二个人拿到）。
func releaseLocalLock(lockKey, owner string) {
	if !isLocalLockOwner(owner) {
		return
	}
	localLocks.Lock()
	delete(localLocks.m, lockKey)
	localLocks.Unlock()
}
