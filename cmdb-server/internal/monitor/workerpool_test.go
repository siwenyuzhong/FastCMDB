package monitor

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 队列满时曾经「内联另起 goroutine」执行，等于在压力最大时把并发完全放开，
// 监控项一多就把连接池打穿。现在应当丢弃而不是超发。
func TestWorkerPoolNeverExceedsMaxWorkers(t *testing.T) {
	const workers = 4
	p := NewWorkerPool(workers)
	p.Start()

	var running, peak int32
	var mu sync.Mutex
	release := make(chan struct{})

	// 把 4 个 worker 全部占住，让后续提交只能排队或被丢弃。
	for i := 0; i < workers; i++ {
		if !p.TryAcquire() {
			t.Fatalf("第 %d 次预占槽位失败", i+1)
		}
		if !p.Submit(func() {
			cur := atomic.AddInt32(&running, 1)
			mu.Lock()
			if cur > peak {
				peak = cur
			}
			mu.Unlock()
			<-release
			atomic.AddInt32(&running, -1)
		}) {
			t.Fatalf("第 %d 个任务应成功入队", i+1)
		}
	}

	// 槽位已满：TryAcquire 必须拒绝，而不是再放一个进来。
	if p.TryAcquire() {
		t.Fatal("槽位已满时 TryAcquire 不应成功")
	}

	close(release)

	done := make(chan struct{})
	go func() { p.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("任务未在预期时间内结束")
	}

	mu.Lock()
	got := peak
	mu.Unlock()
	if got > workers {
		t.Fatalf("并发峰值 %d 超过上限 %d", got, workers)
	}
	if cap(p.sem) != workers {
		t.Fatalf("槽位容量应等于 maxWorkers，got %d", cap(p.sem))
	}
}

// 队列满时 Submit 应弃单，并就地归还调用方预占的槽位，
// 否则额度会被永久漏掉，最终池子饿死。
func TestWorkerPoolSubmitFailureReturnsSlot(t *testing.T) {
	p := NewWorkerPool(2)
	// 故意不启动 worker：任务只会堆在队列里不会被执行，便于把队列塞满。

	if !p.TryAcquire() {
		t.Fatal("空池应能拿到槽位")
	}

	block := make(chan struct{})
	defer close(block)
	// 不启动 worker，直接把内部队列塞满。
	for i := 0; i < cap(p.taskQueue); i++ {
		p.wg.Add(1)
		p.taskQueue <- func() { <-block }
	}

	held := len(p.sem)
	if p.Submit(func() {}) {
		t.Fatal("队列已满时 Submit 应返回 false")
	}
	if got := len(p.sem); got != held-1 {
		t.Fatalf("弃单应归还预占的槽位：before=%d after=%d", held, got)
	}
	if p.Stats().Dropped != 1 {
		t.Fatalf("丢弃计数应为 1，got %d", p.Stats().Dropped)
	}
}

// 槽位应由 worker 在执行结束时归还，这样「占着槽位」= 「真的在跑」。
func TestWorkerPoolReleasesSlotAfterRun(t *testing.T) {
	p := NewWorkerPool(2)
	p.Start()

	if !p.TryAcquire() {
		t.Fatal("空池应能拿到槽位")
	}
	var ran int32
	if !p.Submit(func() { atomic.AddInt32(&ran, 1) }) {
		t.Fatal("应成功入队")
	}
	p.Wait()

	if got := atomic.LoadInt32(&ran); got != 1 {
		t.Fatalf("任务应执行一次，got %d", got)
	}
	if got := len(p.sem); got != 0 {
		t.Fatalf("任务结束后槽位应归还，still held %d", got)
	}
}

// 旧实现的核心缺陷：队列满时会把任务「内联另起 goroutine」跑掉。
// 这里在「队列满 + 槽位满」的状态下提交，任务必须一次都不执行。
func TestWorkerPoolDropsInsteadOfRunningInline(t *testing.T) {
	p := NewWorkerPool(2)
	// 不启动 worker：队列只堆积、不消费。

	// 占满槽位
	for i := 0; i < 2; i++ {
		if !p.TryAcquire() {
			t.Fatalf("第 %d 次预占失败", i+1)
		}
	}
	// 塞满队列
	block := make(chan struct{})
	defer close(block)
	for i := 0; i < cap(p.taskQueue); i++ {
		p.wg.Add(1)
		p.taskQueue <- func() { <-block }
	}

	var ran int32
	if p.Submit(func() { atomic.AddInt32(&ran, 1) }) {
		t.Fatal("队列满时 Submit 应返回 false")
	}
	// 给「内联执行」留出发生的时间窗口
	time.Sleep(100 * time.Millisecond)
	if got := atomic.LoadInt32(&ran); got != 0 {
		t.Fatalf("队列满且槽位满时任务绝不应执行，却执行了 %d 次", got)
	}
}
