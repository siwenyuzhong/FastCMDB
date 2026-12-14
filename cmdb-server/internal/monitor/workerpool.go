package monitor

import (
	"sync"
	"sync/atomic"
	"time"
)

// WorkerPool manages concurrent task execution with bounded parallelism
type WorkerPool struct {
	maxWorkers int
	sem        chan struct{}
	taskQueue  chan func()
	wg         sync.WaitGroup
	running    int32
	dropped    int64
	started    bool
	mu         sync.Mutex
}

// NewWorkerPool creates a new worker pool with specified max workers
func NewWorkerPool(maxWorkers int) *WorkerPool {
	if maxWorkers <= 0 {
		maxWorkers = 50
	}
	return &WorkerPool{
		maxWorkers: maxWorkers,
		sem:        make(chan struct{}, maxWorkers),
		taskQueue:  make(chan func(), 100),
	}
}

// Start begins the worker pool
func (p *WorkerPool) Start() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.started {
		return
	}
	p.started = true

	for i := 0; i < p.maxWorkers; i++ {
		go p.worker()
	}
	logger("[pool] Worker pool started with %d workers", p.maxWorkers)
}

func (p *WorkerPool) worker() {
	for task := range p.taskQueue {
		atomic.AddInt32(&p.running, 1)
		func() {
			defer func() {
				if r := recover(); r != nil {
					logger("[pool] Task panic: %v", r)
				}
				atomic.AddInt32(&p.running, -1)
				// 槽位跟着任务走：执行结束才归还，
				// 不在 Submit 时释放（那等于并发不受控）。
				p.Release()
				p.wg.Done()
			}()
			task()
		}()
	}
}

// Submit adds a task to the worker pool.
//
// 约定：调用方必须先用 TryAcquire 拿到槽位。拿到后才允许 Submit，
// 槽位由执行这个任务的 worker 在结束时归还（入队成功）或在这里归还（队列满）。
//
// 队列满时直接丢弃这一轮任务，而不再「内联另起 goroutine」执行：
// 那样等于在压力最大时把并发完全放开，监控项一多就会把连接池打穿。
// 监控项是周期重试的，丢掉这一轮下一轮会重新提交。
func (p *WorkerPool) Submit(task func()) bool {
	p.wg.Add(1)
	select {
	case p.taskQueue <- task:
		return true
	default:
		p.wg.Done()
		// 任务没入队：调用方预占的槽位在这里就地归还
		p.Release()
		if n := atomic.AddInt64(&p.dropped, 1); n == 1 || n%100 == 0 {
			logger("[pool] 队列已满，跳过本轮任务（累计丢弃 %d）", n)
		}
		return false
	}
}

// TryAcquire 在不阻塞的前提下占一个执行槽位；没有空闲时返回 false。
// 调用方先用它判断「现在还能不能接一轮」，再去查库/下发，
// 避免把数据取出来之后卡在队列上排队。
func (p *WorkerPool) TryAcquire() bool {
	select {
	case p.sem <- struct{}{}:
		return true
	default:
		return false
	}
}

// Release 归还 TryAcquire 占用的槽位。
func (p *WorkerPool) Release() {
	<-p.sem
}

// Wait waits for all tasks to complete
func (p *WorkerPool) Wait() {
	p.wg.Wait()
}

// Stats returns pool statistics
func (p *WorkerPool) Stats() PoolStats {
	return PoolStats{
		MaxWorkers:  p.maxWorkers,
		QueueLength: len(p.taskQueue),
		Running:     int(atomic.LoadInt32(&p.running)),
		Dropped:     atomic.LoadInt64(&p.dropped),
	}
}

// PoolStats contains worker pool statistics
type PoolStats struct {
	MaxWorkers  int   `json:"max_workers"`
	QueueLength int   `json:"queue_length"`
	Running     int   `json:"running"`
	Dropped     int64 `json:"dropped"`
}

// NotificationLimiter limits concurrent notification goroutines
type NotificationLimiter struct {
	sem     chan struct{}
	wg      sync.WaitGroup
	timeout time.Duration
}

// NewNotificationLimiter creates a new notification limiter
func NewNotificationLimiter(maxConcurrent int, timeout time.Duration) *NotificationLimiter {
	return &NotificationLimiter{
		sem:     make(chan struct{}, maxConcurrent),
		timeout: timeout,
	}
}

// Submit submits a notification task with timeout
func (l *NotificationLimiter) Submit(task func()) {
	l.wg.Add(1)
	safeGo("notification-limiter", func() {
		defer l.wg.Done()

		// Try to acquire semaphore with timeout
		select {
		case l.sem <- struct{}{}:
			defer func() { <-l.sem }()
		case <-time.After(l.timeout):
			logger("[notification] Task timeout, skipping")
			return
		}

		// Execute task with timeout
		done := make(chan struct{})
		safeGo("notification-task", func() {
			defer close(done)
			task()
		})

		select {
		case <-done:
		case <-time.After(l.timeout):
			logger("[notification] Execution timeout")
		}
	})
}

// Wait waits for all notifications to complete
func (l *NotificationLimiter) Wait() {
	l.wg.Wait()
}
