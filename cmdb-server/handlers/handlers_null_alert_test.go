package handlers

import (
	"database/sql"
	"testing"
)

// 两个入口（定时 ticker 与 RunAlertScan 手工触发）共用一把单飞锁：
// 一轮在跑时再来一次必须立刻返回 false，而不是排队或并跑。
func TestNullAlertScanIsSingleFlight(t *testing.T) {
	db, err := sql.Open("postgres", "host=127.0.0.1 port=1 dbname=none sslmode=disable connect_timeout=1")
	if err != nil {
		t.Fatalf("open placeholder db: %v", err)
	}
	defer db.Close()

	prev := DB
	DB = db
	defer func() { DB = prev }()

	// 手动占住锁，模拟「已有一轮在跑」。
	nullAlertScanRunning.Store(true)
	defer nullAlertScanRunning.Store(false)

	if got := CheckAllModelNullAlertsConcurrently(); got {
		t.Fatalf("已有一轮在跑时不应再启动，返回 %v", got)
	}
	if !nullAlertScanRunning.Load() {
		t.Fatal("跳过的那次不应把别人的锁释放掉")
	}
}

// 跳过之后锁必须回到可获取状态，否则一次重叠就会让后续所有轮次都跑不起来。
func TestNullAlertScanReleasesLock(t *testing.T) {
	db, err := sql.Open("postgres", "host=127.0.0.1 port=1 dbname=none sslmode=disable connect_timeout=1")
	if err != nil {
		t.Fatalf("open placeholder db: %v", err)
	}
	defer db.Close()

	prev := DB
	DB = db
	defer func() { DB = prev }()

	nullAlertScanRunning.Store(false)
	if got := CheckAllModelNullAlertsConcurrently(); !got {
		t.Fatal("空闲时应能启动")
	}
	if nullAlertScanRunning.Load() {
		t.Fatal("一轮结束后应释放单飞锁")
	}
}
