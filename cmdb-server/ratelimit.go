package main

import (
	"context"
	"log"
	"sync"
	"time"

	"cmdb-server/scheduler"

	"github.com/redis/go-redis/v9"
)

const rateLimitPrefix = "rl:"

// simpleCounterScript implements a sliding-window counter in Redis.
// KEYS[1] = rate_limit:{key}
// ARGV[1] = rate (tokens per second)
// ARGV[2] = burst (max tokens)
var simpleCounterScript = redis.NewScript(`
	local key = KEYS[1]
	local rate = tonumber(ARGV[1])
	local burst = tonumber(ARGV[2])
	local now = tonumber(ARGV[3])
	local window = 1

	local current_window = math.floor(now / window)
	local prev_window = current_window - 1

	local current_key = key .. ":" .. current_window
	local prev_key = key .. ":" .. prev_window

	local current_count = tonumber(redis.call("GET", current_key) or "0")
	local prev_count = tonumber(redis.call("GET", prev_key) or "0")

	local window_progress = (now - current_window * window) / window
	local estimate = prev_count * (1 - window_progress) + current_count

	if estimate >= burst then
		return 0
	end

	redis.call("INCR", current_key)
	redis.call("EXPIRE", current_key, 2)
	return 1
`)

type RateLimiter struct {
	rate  int
	burst int
	mem   *memoryRateLimiter
}

type memoryRateLimiter struct {
	mu       sync.Mutex
	visitors map[string]*memVisitor
	rate     int
	burst    int
}

type memVisitor struct {
	tokens   float64
	lastSeen time.Time
}

func newRateLimiter(rate, burst int) *RateLimiter {
	mem := &memoryRateLimiter{
		visitors: make(map[string]*memVisitor),
		rate:     rate,
		burst:    burst,
	}
	go func() {
		for {
			time.Sleep(10 * time.Minute)
			mem.mu.Lock()
			for k, v := range mem.visitors {
				if time.Since(v.lastSeen) > 10*time.Minute {
					delete(mem.visitors, k)
				}
			}
			mem.mu.Unlock()
		}
	}()
	return &RateLimiter{rate: rate, burst: burst, mem: mem}
}

func (rl *RateLimiter) Allow(key string) bool {
	if scheduler.GlobalRDB != nil {
		return rl.redisAllow(key)
	}
	return rl.memAllow(key)
}

func (rl *RateLimiter) redisAllow(key string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	redisKey := rateLimitPrefix + key
	now := time.Now().UnixMilli()

	result, err := simpleCounterScript.Run(ctx, scheduler.GlobalRDB, []string{redisKey}, rl.rate, rl.burst, now).Int()
	if err != nil {
		log.Printf("[ratelimit] redis error: %v, falling back to in-memory", err)
		return rl.memAllow(key)
	}
	return result == 1
}

func (rl *RateLimiter) memAllow(key string) bool {
	rl.mem.mu.Lock()
	defer rl.mem.mu.Unlock()

	now := time.Now()
	v, ok := rl.mem.visitors[key]
	if !ok {
		v = &memVisitor{tokens: float64(rl.mem.burst), lastSeen: now}
		rl.mem.visitors[key] = v
	}

	elapsed := now.Sub(v.lastSeen).Seconds()
	v.tokens += elapsed * float64(rl.mem.rate)
	if v.tokens > float64(rl.mem.burst) {
		v.tokens = float64(rl.mem.burst)
	}
	v.lastSeen = now

	if v.tokens >= 1 {
		v.tokens--
		return true
	}
	return false
}
