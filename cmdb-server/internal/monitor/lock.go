package monitor

import (
	"fmt"
	"time"
)

// tryLock 使用 PG Advisory Lock (session-level)，适用于短时间锁
func tryLock(key string) (bool, error) {
	return tryLockWithTimeout(key, 30*time.Second)
}

// tryLockWithTimeout 尝试获取 PG Advisory Lock
func tryLockWithTimeout(key string, timeout time.Duration) (bool, error) {
	var locked bool
	err := DB.QueryRow("SELECT pg_try_advisory_lock(hashtext($1)::bigint)", key).Scan(&locked)
	if err != nil {
		return false, fmt.Errorf("acquire lock %s: %w", key, err)
	}
	return locked, nil
}

// tryLockWithXact 使用 PG Advisory Lock (transaction-level)，锁在事务结束时自动释放
// 适用于需要确保锁不会泄漏的场景
func tryLockWithXact(key string) (bool, error) {
	tx, err := DB.Begin()
	if err != nil {
		return false, fmt.Errorf("begin tx for lock %s: %w", key, err)
	}
	var locked bool
	err = tx.QueryRow("SELECT pg_try_advisory_xact_lock(hashtext($1)::bigint)", key).Scan(&locked)
	if err != nil {
		tx.Rollback()
		return false, fmt.Errorf("acquire xact lock %s: %w", key, err)
	}
	if !locked {
		tx.Rollback()
		return false, nil
	}
	// 注意：返回后锁随事务生命周期。调用方需在使用完后调用 tx.Commit() 或 tx.Rollback()
	return locked, nil
}

func tryLockWithWait(key string, waitTime time.Duration) (bool, error) {
	deadline := time.Now().Add(waitTime)
	for {
		var locked bool
		err := DB.QueryRow("SELECT pg_try_advisory_lock(hashtext($1)::bigint)", key).Scan(&locked)
		if err != nil {
			return false, fmt.Errorf("acquire lock %s: %w", key, err)
		}
		if locked {
			return true, nil
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func unlock(key string) {
	_, err := DB.Exec("SELECT pg_advisory_unlock(hashtext($1)::bigint)", key)
	if err != nil {
		logger("释放锁失败 %s: %v", key, err)
	}
}

// tryLockWithPG tries to acquire PostgreSQL advisory lock with session-level timeout
func tryLockWithPG(key string, timeout time.Duration) (bool, error) {
	var locked bool
	err := DB.QueryRow("SELECT pg_try_advisory_lock(hashtext($1)::bigint)", key).Scan(&locked)
	if err != nil {
		return false, fmt.Errorf("acquire lock %s: %w", key, err)
	}
	return locked, nil
}
