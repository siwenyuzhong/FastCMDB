package monitor

import (
	"testing"
	"time"
)

// Redis 未配置时不能返回空串（调用方把空串当作「没抢到锁」，
// refreshTickers 会因此永远不执行），而应降级为进程内锁。
func TestTryRedisLockFallsBackToLocal(t *testing.T) {
	redisClient = nil
	localLocks.Lock()
	localLocks.m = make(map[string]time.Time)
	localLocks.Unlock()

	key := "test:fallback"
	owner := tryRedisLock(key, time.Minute)
	if owner == "" {
		t.Fatal("Redis 未配置时应降级为进程内锁，实际返回空串")
	}
	if !isLocalLockOwner(owner) {
		t.Fatalf("降级锁 owner 应带 local: 前缀，实际 %q", owner)
	}
	// TTL 内第二次抢同一把锁必须失败，保证同进程不会重入
	if second := tryRedisLock(key, time.Minute); second != "" {
		t.Fatalf("同一把锁在 TTL 内不应被再次抢到，实际 %q", second)
	}

	releaseRedisLock(key, owner)
	if again := tryRedisLock(key, time.Minute); again == "" {
		t.Fatal("释放后应能重新抢到锁")
	}
}
