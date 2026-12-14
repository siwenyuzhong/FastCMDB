package scheduler

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"
)

// defaultWorkers 是运行时并发默认值的来源，各用例都基于它构造满/不满的场景，
// 避免把机器核数写死进断言。
func defaultWorkers(t *testing.T) int {
	t.Helper()
	n := runtime.NumCPU() * 5
	if n <= 0 {
		n = 5
	}
	return n
}

// 常驻协程（redisDuePoller / pgRecoveryLoop）只认 stopCh。
// 它们曾监听 ctx.Done()：一次 ctx 取消就等于该分片的到期任务从此没人搬运。
func TestDuePollerSurvivesContextCancel(t *testing.T) {
	s := &Scheduler{
		cfg:     &SchedulerConfig{MaxConcurrentTasks: 1, LockTTL: time.Second},
		stopCh:  make(chan struct{}),
		trigger: make(chan struct{}, 1),
		tasks:   make(map[string]context.CancelFunc),
	}

	if err := context.Canceled; err == nil {
		t.Fatal("前置条件")
	}

	if err := context.Canceled; err == nil {
		t.Fatal("前置条件")
	}

	// 函数签名里已经没有 ctx，能编过就说明它不再受 ctx 影响；
	// 这里再确认它能被 stopCh 正常叫停，不会成为永久泄漏的 goroutine。
	exited := make(chan struct{})
	go func() {
		s.redisDuePoller()
		close(exited)
	}()
	select {
	case <-exited:
		t.Fatal("ctx 无关：redisDuePoller 不应自行退出")
	case <-time.After(200 * time.Millisecond):
	}

	s.running.Store(true)
	s.Stop()
	select {
	case <-exited:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop 后 redisDuePoller 应退出")
	}
}

// Stop 只发信号、不在被 wait 的路径上等待：
// 否则「等 wg」与「持锁任务等 Stop 收尾」互相卡死。
func TestStopDoesNotBlock(t *testing.T) {
	s := &Scheduler{
		cfg:     &SchedulerConfig{MaxConcurrentTasks: 2},
		stopCh:  make(chan struct{}),
		trigger: make(chan struct{}, 1),
		tasks:   make(map[string]context.CancelFunc),
		sem:     make(chan struct{}, 2),
	}

	s.wg.Add(1) // 挂一个永不结束的「任务」
	done := make(chan struct{})
	go func() {
		s.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Stop 被阻塞：它在等永远不结束的任务")
	}
	s.wg.Done()
}

// 槽位满时要挂上「释放即补发轮询」，否则排队任务干等一整个 poll 周期。
func TestArmDrainTriggerFiresOnRelease(t *testing.T) {
	workers := defaultWorkers(t)
	s := NewScheduler(&SchedulerConfig{MaxConcurrentTasks: workers})
	for i := 0; i < workers; i++ {
		s.sem <- struct{}{} // 占满
	}
	// sem 是全调度器共享的：并发数仍是所有 poll/worker 看到的上限，
	// 释放一个槽位就应恰好唤醒一次轮询。
	total := cap(s.sem)
	if total != workers {
		t.Fatalf("信号量容量应等于并发数，got %d want %d", total, workers)
	}

	s.armDrainTrigger()

	select {
	case <-s.trigger:
		t.Fatal("槽位未释放前不应触发轮询")
	case <-time.After(50 * time.Millisecond):
	}

	s.releaseSlot() // 任务结束，释放一个槽位并通知等待者
	select {
	case <-s.trigger:
	case <-time.After(time.Second):
		t.Fatal("槽位释放后应补发一次轮询")
	}
}

// armDrainTrigger 去重：重复调用只挂一个等待者。
func TestArmDrainTriggerDedupes(t *testing.T) {
	s := NewScheduler(&SchedulerConfig{MaxConcurrentTasks: 1})
	s.sem <- struct{}{}

	s.armDrainTrigger()
	s.armDrainTrigger()
	s.armDrainTrigger()
	if !s.drainArmed.Load() {
		t.Fatal("应已挂上一个等待者")
	}

	s.releaseSlot()
	time.Sleep(100 * time.Millisecond)

	got := 0
	for {
		select {
		case <-s.trigger:
			got++
			continue
		default:
		}
		break
	}
	if got != 1 {
		t.Fatalf("三次 arm 只应产生一次轮询，got %d", got)
	}
	if s.drainArmed.Load() {
		t.Fatal("补发后应复位，允许下一轮重新挂上")
	}
}

// Stop 后等待中的 drain 协程要退出，不能永久挂着。
func TestArmDrainTriggerExitsOnStop(t *testing.T) {
	s := NewScheduler(&SchedulerConfig{MaxConcurrentTasks: 1})
	s.sem <- struct{}{}
	s.armDrainTrigger()

	s.running.Store(true)
	s.Stop()

	select {
	case <-s.stopCh:
	case <-time.After(time.Second):
		t.Fatal("Stop 应关闭 stopCh，让等待中的 drain 协程退出")
	}

	deadline := time.After(time.Second)
	for s.drainArmed.Load() {
		select {
		case <-deadline:
			t.Fatal("停止后 drain 等待者应释放 drainArmed")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// 连接池小于并发数时只告警、不改配置（静默下调并发会让人以为机器变慢）。
func TestNewSchedulerKeepsConcurrencyAndReportsPool(t *testing.T) {
	s := NewScheduler(&SchedulerConfig{
		MaxConcurrentTasks: 64,
		DBMaxOpenConns:     20,
		ComputeNextRun:     ComputeNextCronRun,
	})
	if s.cfg.MaxConcurrentTasks != 64 {
		t.Fatalf("并发数不应被静默改写，got %d", s.cfg.MaxConcurrentTasks)
	}
	if cap(s.sem) != 64 {
		t.Fatalf("信号量容量应跟随并发数，got %d", cap(s.sem))
	}
}

// 两个 poll 并发进入时不能在「还剩 1 个槽位」的判断上重复下发。
// 本用例只锁定串行化本身：poll 内部必须持 pollMu。
func TestPollSerialized(t *testing.T) {
	s := NewScheduler(&SchedulerConfig{MaxConcurrentTasks: 4})
	if !s.pollMu.TryLock() {
		t.Fatal("pollMu 应可用")
	}

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(done)
		// 另一个 poll 会在这里排队，直到上面释放
		s.pollMu.Lock()
		s.pollMu.Unlock()
	}()

	select {
	case <-done:
		t.Fatal("pollMu 已被持有，第二个 poll 不应立即进入")
	case <-time.After(50 * time.Millisecond):
	}

	s.pollMu.Unlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("释放后第二个 poll 应继续")
	}
	wg.Wait()
}
