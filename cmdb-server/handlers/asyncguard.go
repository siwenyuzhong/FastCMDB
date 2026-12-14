package handlers

import (
	"fmt"
	"log"
	"runtime/debug"
)

// RecoverAsync 是后台 goroutine 的兜底 recover。
// 异步 goroutine 里的 panic 没有 http.Server 那层 recover 兜着，会直接把整个进程打挂；
// 凡是「请求返回后还在跑」的 goroutine 都应该 defer 一次。
//
// 用法：go func() { defer RecoverAsync("task-run"); ... }()
func RecoverAsync(scope string) {
	if v := recover(); v != nil {
		log.Printf("[async-panic] scope=%s panic=%v\n%s", scope, v, debug.Stack())
	}
}

// safeGo 起一个带 panic 兜底的 goroutine，收敛用法避免遗漏。
func safeGo(scope string, fn func()) {
	go func() {
		defer RecoverAsync(scope)
		fn()
	}()
}

// SafeGo 是 safeGo 的导出版本，供 main.go 等包外调用点复用。
func SafeGo(scope string, fn func()) { safeGo(scope, fn) }

// asyncPanicError 把 panic 转成可写回数据库的错误串。
func asyncPanicError(scope string, v any) string {
	log.Printf("[async-panic] scope=%s panic=%v\n%s", scope, v, debug.Stack())
	return fmt.Sprintf("panic: %v", v)
}
