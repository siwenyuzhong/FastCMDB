package inspection

import "log"

// tryLock 使用 PG Advisory Lock (session-level)
// 注意：锁在连接关闭时自动释放。调用方需确保 unlock 被调用（通过 defer）
func tryLock(key string) (bool, error) {
	var locked bool
	err := db.QueryRow("SELECT pg_try_advisory_lock(hashtext($1)::bigint)", key).Scan(&locked)
	if err != nil {
		return false, err
	}
	return locked, nil
}

// tryLockXact 使用 PG Advisory Lock (transaction-level)
// 锁在事务 commit/rollback 时自动释放，避免锁泄漏
// 适用于快速检查场景，不适用于长时间持有的锁
func tryLockXact(key string) (bool, error) {
	tx, err := db.Begin()
	if err != nil {
		return false, err
	}
	var locked bool
	err = tx.QueryRow("SELECT pg_try_advisory_xact_lock(hashtext($1)::bigint)", key).Scan(&locked)
	if err != nil {
		tx.Rollback()
		return false, err
	}
	if !locked {
		tx.Rollback()
		return false, nil
	}
	return locked, nil
}

func unlock(key string) {
	_, err := db.Exec("SELECT pg_advisory_unlock(hashtext($1)::bigint)", key)
	if err != nil {
		log.Printf("[DistLock] 释放锁失败 %s: %v", key, err)
	}
}
