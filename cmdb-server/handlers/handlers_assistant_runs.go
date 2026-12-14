package handlers

// ---------- AI助手后台任务（Run）注册表 ----------
//
// 将「查询任务的执行」与「HTTP 连接」解耦：
//   - 每次 /query 请求创建一个后台 run，pipeline 在独立 goroutine 中执行，
//     SSE 事件先写入 run 的内存事件日志，再广播给当前所有订阅者；
//   - 客户端断开（刷新页面、关闭标签页、网络中断）不影响任务执行，
//     任务照常完成并持久化到 assistant_messages；
//   - 客户端可通过 GET /assistant/runs/{id}/stream?after=<seq> 随时重连，
//     先回放历史事件再转入实时流，实现断点续传；
//   - 同一会话同一时间只允许一个进行中的 run，不同会话的 run 完全独立并行。

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const (
	assistantRunRetention  = 10 * time.Minute // 完成后的 run 保留时长（供迟到的订阅者补拉尾部事件）
	assistantRunMaxPerUser = 20               // 单用户并发 run 上限
	assistantRunSweepEvery = time.Minute      // GC 周期
	assistantRunHeartbeat  = 15 * time.Second // SSE 心跳，防止代理层空闲断连
)

// assistantRunEvent 是一条带自增序号的 SSE 事件。
type assistantRunEvent struct {
	Seq   int
	Event string
	Data  string
}

// assistantRun 是一次后台执行的 AI 查询任务。
type assistantRun struct {
	ID        string
	SessionID string
	UserID    string
	MessageID string // 占位的 assistant 消息行 ID
	Kind      string // query / impact
	CreatedAt time.Time

	mu        sync.Mutex
	events    []assistantRunEvent
	notify    chan struct{} // 容量1的广播信号
	done      bool
	cancelled bool
	doneAt    time.Time

	ctx    context.Context // pipeline 派生上下文，取消 run 时中断 LLM 请求
	cancel context.CancelFunc
}

var assistantRunRegistry = struct {
	mu   sync.RWMutex
	runs map[string]*assistantRun
}{runs: map[string]*assistantRun{}}

var assistantRunGCOnce sync.Once

// startAssistantRunGC 定期回收已完成的 run。
func startAssistantRunGC() {
	assistantRunGCOnce.Do(func() {
		safeGo("assistant-run-gc", func() {
			for {
				time.Sleep(assistantRunSweepEvery)
				assistantRunRegistry.mu.Lock()
				for id, run := range assistantRunRegistry.runs {
					run.mu.Lock()
					expired := run.done && time.Since(run.doneAt) > assistantRunRetention
					run.mu.Unlock()
					if expired {
						delete(assistantRunRegistry.runs, id)
					}
				}
				assistantRunRegistry.mu.Unlock()
			}
		})
	})
}

func getAssistantRun(id string) *assistantRun {
	assistantRunRegistry.mu.RLock()
	defer assistantRunRegistry.mu.RUnlock()
	return assistantRunRegistry.runs[id]
}

func (run *assistantRun) isActive() bool {
	run.mu.Lock()
	defer run.mu.Unlock()
	return !run.done
}

// createAssistantRun 注册一个新 run。同一会话已有进行中的 run 时返回错误（409），
// 保证「一个会话同一时间只有一个回答」，但不同会话可并行。
func createAssistantRun(userID, sessionID, messageID, kind string) (*assistantRun, error) {
	startAssistantRunGC()

	run := &assistantRun{
		ID:        uuid.New().String(),
		SessionID: sessionID,
		UserID:    userID,
		MessageID: messageID,
		Kind:      kind,
		CreatedAt: time.Now(),
		notify:    make(chan struct{}, 1),
	}
	run.ctx, run.cancel = context.WithCancel(context.Background())

	assistantRunRegistry.mu.Lock()
	var mine int
	for _, r := range assistantRunRegistry.runs {
		if !r.isActive() {
			continue
		}
		if r.SessionID == sessionID {
			assistantRunRegistry.mu.Unlock()
			run.cancel()
			return nil, fmt.Errorf("该会话已有正在生成的回答，请等待完成或先终止")
		}
		if r.UserID == userID {
			mine++
		}
	}
	if mine >= assistantRunMaxPerUser {
		assistantRunRegistry.mu.Unlock()
		run.cancel()
		return nil, fmt.Errorf("进行中的任务过多（%d），请稍后再试", assistantRunMaxPerUser)
	}
	assistantRunRegistry.runs[run.ID] = run
	assistantRunRegistry.mu.Unlock()
	return run, nil
}

// appendEvent 追加一条事件并广播。run 已结束/已取消后静默丢弃。
func (run *assistantRun) appendEvent(event, data string) {
	run.mu.Lock()
	if run.done { // cancelled 时 done 也为 true
		run.mu.Unlock()
		return
	}
	run.events = append(run.events, assistantRunEvent{Seq: len(run.events), Event: event, Data: data})
	notify := run.notify
	run.mu.Unlock()
	select {
	case notify <- struct{}{}:
	default:
	}
}

// signal 唤醒所有订阅者重新检查事件游标（done 变化时调用）。
func (run *assistantRun) signal() {
	run.mu.Lock()
	notify := run.notify
	run.mu.Unlock()
	select {
	case notify <- struct{}{}:
	default:
	}
}

// finish 标记 run 结束（pipeline 正常或异常退出）。
func (run *assistantRun) finish() {
	run.mu.Lock()
	if !run.done {
		run.done = true
		run.doneAt = time.Now()
	}
	run.mu.Unlock()
	run.signal()
}

// isCancelled 报告 run 是否已被用户终止。pipeline 各落库点在写库前应检查。
func (run *assistantRun) isCancelled() bool {
	run.mu.Lock()
	defer run.mu.Unlock()
	return run.cancelled
}

// cancelRun 终止任务：冻结事件流、追加 cancelled 终态事件、取消 pipeline 上下文。
func (run *assistantRun) cancelRun() {
	run.mu.Lock()
	if run.done {
		run.mu.Unlock()
		return
	}
	run.cancelled = true
	run.events = append(run.events, assistantRunEvent{Seq: len(run.events), Event: "run_cancelled", Data: run.ID})
	run.done = true
	run.doneAt = time.Now()
	notify := run.notify
	run.mu.Unlock()
	select {
	case notify <- struct{}{}:
	default:
	}
	run.cancel()
}

// ---------- runSink：让既有 pipeline 无签名改动地写入 run ----------

// assistantRunSink 实现 http.ResponseWriter / http.Flusher，并暴露
// SendSSEEvent 供 SendSSE 识别，把事件结构化写入 run 日志而不是网络。
type assistantRunSink struct {
	run *assistantRun
}

func (s *assistantRunSink) Header() http.Header         { return http.Header{} }
func (s *assistantRunSink) WriteHeader(statusCode int)  {}
func (s *assistantRunSink) Write(p []byte) (int, error) { return len(p), nil }
func (s *assistantRunSink) Flush()                      {}

func (s *assistantRunSink) SendSSEEvent(event, data string) {
	s.run.appendEvent(event, data)
}

// ---------- SSE 订阅 ----------

func writeAssistantRunEvent(w http.ResponseWriter, flusher http.Flusher, ev assistantRunEvent) {
	// id 行携带事件序号，前端据此记录游标并在断线后以 after=<lastSeq> 续读
	fmt.Fprintf(w, "id: %d\n", ev.Seq)
	fmt.Fprintf(w, "event: %s\n", ev.Event)
	for _, line := range strings.Split(ev.Data, "\n") {
		fmt.Fprintf(w, "data: %s\n", line)
	}
	fmt.Fprintf(w, "\n")
	flusher.Flush()
}

// pumpAssistantRunSSE 把 run 的事件流（历史回放 + 实时跟随）写给当前连接。
// 客户端断开只是本函数返回，不影响 run 本身。
func pumpAssistantRunSSE(w http.ResponseWriter, flusher http.Flusher, run *assistantRun, fromSeq int, ctx context.Context) {
	heartbeat := time.NewTicker(assistantRunHeartbeat)
	defer heartbeat.Stop()

	cur := fromSeq
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		run.mu.Lock()
		events := run.events
		done := run.done
		notify := run.notify
		run.mu.Unlock()

		if cur < len(events) {
			for _, ev := range events[cur:] {
				writeAssistantRunEvent(w, flusher, ev)
			}
			cur = len(events)
		}
		if done {
			return // 已终止：尾部事件已发送
		}

		select {
		case <-ctx.Done():
			return
		case <-notify:
		case <-heartbeat.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

// ---------- HTTP Handlers ----------

// @Summary      列出进行中的AI助手任务
// @Description  返回当前用户仍在后台执行的 AI 查询任务（run），用于页面刷新后恢复订阅
// @Tags         AI助手
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /assistant/runs/active [get]
func ListActiveAssistantRuns(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	type runInfo struct {
		RunID     string `json:"run_id"`
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
		Kind      string `json:"kind"`
		CreatedAt string `json:"created_at"`
	}
	items := []runInfo{}
	assistantRunRegistry.mu.RLock()
	for _, run := range assistantRunRegistry.runs {
		run.mu.Lock()
		active := !run.done && run.UserID == userID
		run.mu.Unlock()
		if active {
			items = append(items, runInfo{
				RunID:     run.ID,
				SessionID: run.SessionID,
				MessageID: run.MessageID,
				Kind:      run.Kind,
				CreatedAt: run.CreatedAt.Format(time.RFC3339),
			})
		}
	}
	assistantRunRegistry.mu.RUnlock()
	JsonOK(w, map[string]any{"items": items})
}

// @Summary      订阅AI助手任务输出
// @Description  以 SSE 订阅后台 run 的输出流；after 为已收到的最后一个事件序号（断点续传），缺省从头回放
// @Tags         AI助手
// @Produce      json
// @Param        id     path  string  true  "run ID"
// @Param        after  query int     false "已消费的事件序号"
// @Success      200    {string}  string "SSE 流"
// @Failure      404    {object}  map[string]string
// @Router       /assistant/runs/{id}/stream [get]
func StreamAssistantRun(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	run := getAssistantRun(mux.Vars(r)["run_id"])
	if run == nil || run.UserID != userID {
		JsonError(w, "run not found", 404)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		JsonError(w, "streaming not supported", 500)
		return
	}
	after := 0
	if v := r.URL.Query().Get("after"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			after = n + 1 // after 为「已收到的最后一个序号」，续读从下一条开始
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()
	pumpAssistantRunSSE(w, flusher, run, after, r.Context())
}

// @Summary      终止AI助手任务
// @Description  取消后台 run：冻结事件流、中断 LLM 请求并清理占位消息
// @Tags         AI助手
// @Produce      json
// @Param        id  path  string  true  "run ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Router       /assistant/runs/{id}/cancel [post]
func CancelAssistantRun(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	run := getAssistantRun(mux.Vars(r)["run_id"])
	if run == nil || run.UserID != userID {
		JsonError(w, "run not found", 404)
		return
	}
	if !run.isActive() {
		JsonOK(w, map[string]any{"success": true, "already_finished": true})
		return
	}
	run.cancelRun()
	// 清理占位/部分写入的 assistant 消息行；pipeline 因 ctx 取消而中止后
	// 对已删行的 UPDATE 是 no-op。
	if _, err := DB.Exec(`DELETE FROM assistant_messages WHERE id=$1 AND session_id=$2`, run.MessageID, run.SessionID); err != nil {
		log.Printf("[assistant-run] delete placeholder msg error: %v", err)
	}
	JsonOK(w, map[string]any{"success": true})
}
