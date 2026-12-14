package monitor

import (
	"runtime/debug"
)

// recoverAsync 是设备监控后台协程的兜底 recover。
//
// 后台协程里的 panic 没有 http.Server 那层 recover 兜着，会直接把整个进程打挂；
// 而常驻循环一旦退出就不会再被拉起，表现为「某个监控项莫名不再检查」。
func recoverAsync(scope string) {
	if v := recover(); v != nil {
		logger("[async-panic] scope=%s panic=%v\n%s", scope, v, debug.Stack())
	}
}

// safeGo 起一个带 panic 兜底的 goroutine。
func safeGo(scope string, fn func()) {
	go func() {
		defer recoverAsync(scope)
		fn()
	}()
}

// guardRound 包住循环体里的一次执行：这一轮 panic 只丢这一轮，循环继续。
func guardRound(scope string, fn func()) {
	defer recoverAsync(scope)
	fn()
}
