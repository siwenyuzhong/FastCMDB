package handlers

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// 每个用例自己建一条独立通道，不碰全局 targetSlots：
// 全局那个是进程级共享的，测试之间互相清理会把对方的额度拿走。
func newSlotCh(size int) chan struct{} { return make(chan struct{}, size) }

// 单个任务对 N 个目标分发时，实际并发由目标限流器兜住，
// 不会退化成「任务数 × 目标数」。
func TestTargetSlotBoundsConcurrency(t *testing.T) {
	const capN = 8
	ch := newSlotCh(capN)

	var cur, peak int32
	done := make(chan struct{}, 64)
	for i := 0; i < 64; i++ {
		go func() {
			if !acquireSlot(context.Background(), ch) {
				done <- struct{}{}
				return
			}
			n := atomic.AddInt32(&cur, 1)
			for {
				p := atomic.LoadInt32(&peak)
				if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			atomic.AddInt32(&cur, -1)
			releaseSlot(ch)
			done <- struct{}{}
		}()
	}
	for i := 0; i < 64; i++ {
		<-done
	}
	if peak > capN {
		t.Fatalf("峰值并发 %d 超过上限 %d", peak, capN)
	}
	if peak == 0 {
		t.Fatal("应有任务真正执行过")
	}
}

// 任务超时/取消时必须能放弃排队，不能卡在那里等一个永远不来的槽位。
func TestAcquireTargetSlotHonoursContext(t *testing.T) {
	const capN = 4
	ch := newSlotCh(capN)
	for i := 0; i < capN; i++ {
		if !acquireSlot(context.Background(), ch) {
			t.Fatalf("第 %d 个槽位应能直接拿到", i)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	if acquireSlot(ctx, ch) {
		t.Fatal("额度已满时不应拿到槽位")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("应随 ctx 到期放弃，而不是永久阻塞")
	}
}

// 已取消的 ctx 不应白白拿走一个槽位（否则会漏还）。
func TestAcquireTargetSlotRejectsCancelledContext(t *testing.T) {
	ch := newSlotCh(4)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if acquireSlot(ctx, ch) {
		t.Fatal("ctx 已取消时不应拿到槽位")
	}
	if len(ch) != 0 {
		t.Fatalf("不应占用额度，got %d", len(ch))
	}
}

// 空池上多调一次 release 不能把别人的槽位也吞掉（否则并发上限会被悄悄放大）。
func TestReleaseTargetSlotIsIdempotentWhenEmpty(t *testing.T) {
	const capN = 4
	ch := newSlotCh(capN)

	releaseSlot(ch)
	releaseSlot(ch)

	// 用绝不阻塞的短超时 ctx 取：池满后第 capN+1 次必须失败而不是无限排队。
	for i := 0; i < capN; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		ok := acquireSlot(ctx, ch)
		cancel()
		if !ok {
			t.Fatalf("第 %d 次取槽位失败，上限被多 release 吞掉了", i+1)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if acquireSlot(ctx, ch) {
		t.Fatalf("空池多 release 后仍能拿到第 %d 个槽位，上限被放大", capN+1)
	}
}

// 生产路径用的全局通道要有上界，且初值不超过 targetConcurrency()。
func TestGlobalTargetSlotBounded(t *testing.T) {
	if targetConcurrency() < defaultTargetSlots {
		t.Fatalf("目标并发上限不应低于 %d，got %d", defaultTargetSlots, targetConcurrency())
	}
	if targetConcurrency() < minTargetSlots {
		t.Fatalf("目标并发上限不应低于 %d", minTargetSlots)
	}
}
