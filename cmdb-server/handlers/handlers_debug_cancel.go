package handlers

import (
	"time"

	"cmdb-server/internal/debugrun"
)

// DebugTasks 维护正在运行的调试任务（本地 / 远程 / Agent）。
// 「取消」接口通过它终止真正在跑的执行体（本地进程、SSH 会话、Agent 下发），
// 而不是只改动数据库记录。
var DebugTasks = debugrun.NewRegistry()

// 调试任务类型标识，取消时用于定位对应的运行中任务。
const (
	debugKindLocal  = debugrun.KindLocal
	debugKindRemote = debugrun.KindRemote
	debugKindAgent  = debugrun.KindAgent
)

// debugCancelledMessage 用户主动取消时写入任务记录的说明。
const debugCancelledMessage = "用户已取消"

// agentDebugTimeout Agent 调试等待执行结果的超时时间，与本地/远程调试保持一致。
// 等待窗口额外留 30 秒余量，避免 Agent 刚执行完就因服务端 HTTP 超时丢掉结果。
func agentDebugTimeout() time.Duration { return debugTimeout() + 30*time.Second }
