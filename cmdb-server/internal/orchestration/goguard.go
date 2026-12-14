package orchestration

import (
	"log"
	"runtime/debug"
)

// recoverAsync 是工作流后台协程的兜底 recover。
//
// 工作流一旦开始执行就在后台跑，没有 http.Server 那层 recover 兜着：
// 一个节点里的 panic 会直接打挂整个进程，而这次执行只会永远停在 running。
// 工作流执行器已有自己的 panic 处理，这里只为那些不经执行器的 fan-out 协程兜底。
func recoverAsync(scope string) {
	if v := recover(); v != nil {
		log.Printf("[async-panic] scope=%s panic=%v\n%s", scope, v, debug.Stack())
	}
}

// safeGo 起一个带 panic 兜底的 goroutine。
func safeGo(scope string, fn func()) {
	go func() {
		defer recoverAsync(scope)
		fn()
	}()
}
