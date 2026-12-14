package handlers

import (
	"context"
	"runtime"
)

// 定时任务 / 任务管理的「单个任务多目标分发」统一限流器。
//
// 调度器的 MaxConcurrentTasks 只限制「同时跑多少个任务」，而一个任务对 N 个目标
// （Agent 或 SSH 主机）会各起一个 goroutine，实际并发是 任务数 × 目标数：
// 20 个任务 × 100 个目标就是 2000 个并发请求/连接，会同时打满目标主机、
// 本地文件描述符和出站连接。这里按「目标」粒度给一个进程级上限。
const (
	defaultTargetSlots = 100
	minTargetSlots     = 8
)

var (
	targetSlots chan struct{}
)

// targetConcurrency 目标并发上限：默认 max(CPU×10, 100)。
// 纯网络等待型作业，取值可以比 CPU 并发大得多，但仍然有界。
func targetConcurrency() int {
	n := runtime.NumCPU() * 10
	if n < defaultTargetSlots {
		n = defaultTargetSlots
	}
	return n
}

func targetSlotCh() chan struct{} {
	// 用显式判空而不是 sync.Once 守卫：测试要能换一个更小的通道，
	// 而重置 Once 在「Do 进行中被并发调用」时会永久阻塞。
	if targetSlots == nil {
		targetSlots = make(chan struct{}, targetConcurrency())
	}
	return targetSlots
}

// AcquireTargetSlot 取一个目标执行槽位；ctx 结束（任务超时/取消）时放弃排队。
// 返回 false 表示没抢到，调用方不应再执行该目标，并需自行记录失败原因。
func AcquireTargetSlot(ctx context.Context) bool {
	return acquireSlot(ctx, targetSlotCh())
}

func acquireSlot(ctx context.Context, ch chan struct{}) bool {
	// 先等 ctx 早期失败，避免 ctx 已取消时还白拿一个槽位
	select {
	case <-ctx.Done():
		return false
	default:
	}
	select {
	case ch <- struct{}{}:
		return true
	default:
	}
	select {
	case ch <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// ReleaseTargetSlot 归还一个目标执行槽位，必须与 AcquireTargetSlot 成对调用。
func ReleaseTargetSlot() {
	releaseSlot(targetSlotCh())
}

func releaseSlot(ch chan struct{}) {
	select {
	case <-ch:
	default:
	}
}
