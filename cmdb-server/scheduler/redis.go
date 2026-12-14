package scheduler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	GlobalRDB *redis.Client
	redisCtx  = context.Background()
)

func redisTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(redisCtx, 5*time.Second)
}

func RedisKeyDue(shardID int) string {
	return fmt.Sprintf("scheduler:%d:due", shardID)
}

func RedisKeyQueue(shardID int) string {
	return fmt.Sprintf("scheduler:%d:queue", shardID)
}

func RedisKeyTask(taskID string) string {
	return fmt.Sprintf("scheduler:task:%s", taskID)
}

// Prefix-based key functions for non-scheduler task types (inspection, asset-discovery, etc.)
func InspRedisKeyTask(taskID string) string {
	return fmt.Sprintf("inspection:task:%s", taskID)
}
func InspRedisKeyDue(shardID int) string {
	return fmt.Sprintf("inspection:%d:due", shardID)
}
func InspRedisKeyQueue(shardID int) string {
	return fmt.Sprintf("inspection:%d:queue", shardID)
}

func AssetRedisKeyTask(taskID string) string {
	return fmt.Sprintf("asset-discovery:task:%s", taskID)
}
func AssetRedisKeyDue(shardID int) string {
	return fmt.Sprintf("asset-discovery:%d:due", shardID)
}
func AssetRedisKeyQueue(shardID int) string {
	return fmt.Sprintf("asset-discovery:%d:queue", shardID)
}

type redisTaskMeta struct {
	NextRunAt int64 `json:"n"`
	Priority  int   `json:"p"`
	ShardID   int   `json:"s"`
}

func InitGlobalRedis(addr, password string, db int) (*redis.Client, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:            addr,
		Password:        password,
		DB:              db,
		MaxRetries:      3,
		PoolSize:        50,
		MinIdleConns:    10,
		MaxIdleConns:    20,
		ConnMaxLifetime: 5 * time.Minute,
	})
	ctx, cancel := redisTimeout()
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping: %w", err)
	}
	GlobalRDB = rdb
	log.Printf("[redis] connected to %s db=%d", addr, db)
	return rdb, nil
}

func SyncTaskToRedis(taskID string, nextRunAt time.Time, shardID, priority int) {
	if GlobalRDB == nil {
		log.Printf("[redis] SyncTaskToRedis %s SKIPPED: GlobalRDB is nil", taskID)
		return
	}
	ctx, cancel := redisTimeout()
	defer cancel()

	meta := redisTaskMeta{
		NextRunAt: nextRunAt.Unix(),
		Priority:  priority,
		ShardID:   shardID,
	}
	data, _ := json.Marshal(meta)

	taskKey := RedisKeyTask(taskID)
	dueKey := RedisKeyDue(shardID)
	log.Printf("[redis] SyncTaskToRedis %s: nextRunAt=%v shard=%d taskKey=%s dueKey=%s", taskID, nextRunAt, shardID, taskKey, dueKey)

	pipe := GlobalRDB.Pipeline()
	pipe.Set(ctx, taskKey, data, 0)
	if !nextRunAt.IsZero() {
		pipe.ZAdd(ctx, dueKey, redis.Z{
			Score:  float64(nextRunAt.Unix()),
			Member: taskID,
		})
	}
	cmds, err := pipe.Exec(ctx)
	if err != nil {
		log.Printf("[redis] SyncTaskToRedis %s error: %v", taskID, err)
	} else {
		log.Printf("[redis] SyncTaskToRedis %s OK: %d commands executed", taskID, len(cmds))
	}
}

func RemoveTaskFromRedis(taskID string, shardID int) {
	if GlobalRDB == nil {
		log.Printf("[redis] RemoveTaskFromRedis %s SKIPPED: GlobalRDB is nil", taskID)
		return
	}
	ctx, cancel := redisTimeout()
	defer cancel()

	log.Printf("[redis] RemoveTaskFromRedis %s shard=%d", taskID, shardID)
	pipe := GlobalRDB.Pipeline()
	pipe.Del(ctx, RedisKeyTask(taskID))
	pipe.ZRem(ctx, RedisKeyDue(shardID), taskID)
	pipe.LRem(ctx, RedisKeyQueue(shardID), 0, taskID)
	_, err := pipe.Exec(ctx)
	if err != nil {
		log.Printf("[redis] RemoveTaskFromRedis %s error: %v", taskID, err)
	}
}

func DisableTaskInRedis(taskID string, shardID int) {
	if GlobalRDB == nil {
		log.Printf("[redis] DisableTaskInRedis %s SKIPPED: GlobalRDB is nil", taskID)
		return
	}
	ctx, cancel := redisTimeout()
	defer cancel()

	log.Printf("[redis] DisableTaskInRedis %s shard=%d", taskID, shardID)
	pipe := GlobalRDB.Pipeline()
	pipe.Del(ctx, RedisKeyTask(taskID))
	pipe.ZRem(ctx, RedisKeyDue(shardID), taskID)
	pipe.LRem(ctx, RedisKeyQueue(shardID), 0, taskID)
	_, err := pipe.Exec(ctx)
	if err != nil {
		log.Printf("[redis] DisableTaskInRedis %s error: %v", taskID, err)
	}
}

func moveDueToQueue(ctx context.Context, shardID int, limit int64) (int, error) {
	if GlobalRDB == nil {
		return 0, nil
	}
	now := time.Now().Unix()
	dueKey := RedisKeyDue(shardID)
	queueKey := RedisKeyQueue(shardID)

	taskIDs, err := GlobalRDB.ZRangeByScore(ctx, dueKey, &redis.ZRangeBy{
		Min:    "0",
		Max:    fmt.Sprintf("%d", now),
		Offset: 0,
		Count:  limit,
	}).Result()
	if err != nil {
		return 0, fmt.Errorf("ZRangeByScore: %w", err)
	}
	if len(taskIDs) == 0 {
		return 0, nil
	}

	pipe := GlobalRDB.Pipeline()
	for _, id := range taskIDs {
		pipe.RPush(ctx, queueKey, id)
		pipe.ZRem(ctx, dueKey, id)
	}
	cmds, err := pipe.Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("pipeline move due->queue: %w", err)
	}
	_ = cmds
	return len(taskIDs), nil
}

func SyncInspectionToRedis(taskID string, nextRunAt time.Time, shardID, priority int) {
	syncTaskWithPrefix("inspection", InspRedisKeyTask, InspRedisKeyDue, taskID, nextRunAt, shardID, priority)
}

func RemoveInspectionFromRedis(taskID string, shardID int) {
	removeTaskWithPrefix("inspection", InspRedisKeyTask, InspRedisKeyDue, InspRedisKeyQueue, taskID, shardID)
}

func SyncAssetToRedis(taskID string, nextRunAt time.Time, shardID, priority int) {
	syncTaskWithPrefix("asset-discovery", AssetRedisKeyTask, AssetRedisKeyDue, taskID, nextRunAt, shardID, priority)
}

func RemoveAssetFromRedis(taskID string, shardID int) {
	removeTaskWithPrefix("asset-discovery", AssetRedisKeyTask, AssetRedisKeyDue, AssetRedisKeyQueue, taskID, shardID)
}

func syncTaskWithPrefix(prefix string, taskKeyFn func(string) string, dueKeyFn func(int) string, taskID string, nextRunAt time.Time, shardID, priority int) {
	if GlobalRDB == nil {
		log.Printf("[redis] SyncTask(%s) %s SKIPPED: GlobalRDB is nil", prefix, taskID)
		return
	}
	ctx, cancel := redisTimeout()
	defer cancel()

	meta := redisTaskMeta{
		NextRunAt: nextRunAt.Unix(),
		Priority:  priority,
		ShardID:   shardID,
	}
	data, _ := json.Marshal(meta)

	taskKey := taskKeyFn(taskID)
	dueKey := dueKeyFn(shardID)
	log.Printf("[redis] SyncTask(%s) %s: nextRunAt=%v shard=%d taskKey=%s dueKey=%s", prefix, taskID, nextRunAt, shardID, taskKey, dueKey)

	pipe := GlobalRDB.Pipeline()
	pipe.Set(ctx, taskKey, data, 0)
	if !nextRunAt.IsZero() {
		pipe.ZAdd(ctx, dueKey, redis.Z{
			Score:  float64(nextRunAt.Unix()),
			Member: taskID,
		})
	}
	cmds, err := pipe.Exec(ctx)
	if err != nil {
		log.Printf("[redis] SyncTask(%s) %s error: %v", prefix, taskID, err)
	} else {
		log.Printf("[redis] SyncTask(%s) %s OK: %d commands executed", prefix, taskID, len(cmds))
	}
}

func removeTaskWithPrefix(prefix string, taskKeyFn func(string) string, dueKeyFn func(int) string, queueKeyFn func(int) string, taskID string, shardID int) {
	if GlobalRDB == nil {
		log.Printf("[redis] RemoveTask(%s) %s SKIPPED: GlobalRDB is nil", prefix, taskID)
		return
	}
	ctx, cancel := redisTimeout()
	defer cancel()

	log.Printf("[redis] RemoveTask(%s) %s shard=%d", prefix, taskID, shardID)
	pipe := GlobalRDB.Pipeline()
	pipe.Del(ctx, taskKeyFn(taskID))
	pipe.ZRem(ctx, dueKeyFn(shardID), taskID)
	pipe.LRem(ctx, queueKeyFn(shardID), 0, taskID)
	_, err := pipe.Exec(ctx)
	if err != nil {
		log.Printf("[redis] RemoveTask(%s) %s error: %v", prefix, taskID, err)
	}
}

func SyncAllTasksFromPG(ctx context.Context, db *sql.DB, shardID int) {
	if GlobalRDB == nil {
		return
	}
	log.Printf("[redis] syncing all enabled tasks from PG to Redis (shard=%d)...", shardID)

	rows, err := db.QueryContext(ctx, `
		SELECT id, next_run_at, COALESCE(priority,0), COALESCE(shard_id,0)
		FROM scheduled_tasks
		WHERE enabled = true
		  AND COALESCE(shard_id,0) = $1
		  AND (status IS NULL OR status = 'pending' OR status = 'failed')
		  AND (COALESCE(max_retries,0) = 0 OR COALESCE(retry_count,0) < COALESCE(max_retries,0))
	`, shardID)
	if err != nil {
		log.Printf("[redis] SyncAllTasksFromPG query error: %v", err)
		return
	}
	defer rows.Close()

	var count int
	pipe := GlobalRDB.Pipeline()
	for rows.Next() {
		var id, nextRunAt sql.NullString
		var priority, sID int
		if err := rows.Scan(&id, &nextRunAt, &priority, &sID); err != nil {
			continue
		}
		if !id.Valid {
			continue
		}
		var nextTime time.Time
		if nextRunAt.Valid && nextRunAt.String != "" {
			nextTime, _ = time.Parse(time.RFC3339, nextRunAt.String)
		}
		meta := redisTaskMeta{
			NextRunAt: nextTime.Unix(),
			Priority:  priority,
			ShardID:   sID,
		}
		data, _ := json.Marshal(meta)
		pipe.Set(ctx, RedisKeyTask(id.String), data, 0)
		if !nextTime.IsZero() {
			pipe.ZAdd(ctx, RedisKeyDue(sID), redis.Z{
				Score:  float64(nextTime.Unix()),
				Member: id.String,
			})
		}
		count++
		if count%200 == 0 {
			if _, err := pipe.Exec(ctx); err != nil {
				log.Printf("[redis] sync batch error: %v", err)
			}
			pipe = GlobalRDB.Pipeline()
		}
	}
	if count%200 != 0 {
		if _, err := pipe.Exec(ctx); err != nil {
			log.Printf("[redis] sync final batch error: %v", err)
		}
	}
	log.Printf("[redis] synced %d tasks from PG to Redis (shard=%d)", count, shardID)
}
