package handlers

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// flushRecorder 为 httptest.ResponseRecorder 补上 Flusher 接口
type flushRecorder struct{ *httptest.ResponseRecorder }

func (f flushRecorder) Flush() {}

func TestAssistantRunPumpAndResume(t *testing.T) {
	run, err := createAssistantRun("u1", "s1", "m1", "query")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	// SendSSE 应写入 sink（run 日志）而非网络
	sink := &assistantRunSink{run: run}
	SendSSE(sink, sink, "thought", "chunk1\nchunk2")
	SendSSE(sink, sink, "content", "answer")

	go func() {
		time.Sleep(30 * time.Millisecond)
		SendSSE(sink, sink, "done", "s1")
		run.finish()
	}()

	fr := flushRecorder{httptest.NewRecorder()}
	pumpAssistantRunSSE(fr, fr, run, 0, context.Background())
	body := fr.Body.String()
	if !strings.Contains(body, "id: 0\nevent: thought\n") {
		t.Fatalf("missing thought frame with id:\n%s", body)
	}
	if !strings.Contains(body, "data: chunk1\ndata: chunk2\n\n") {
		t.Fatalf("multi-line data not preserved:\n%s", body)
	}
	if !strings.Contains(body, "event: done") {
		t.Fatalf("missing done frame:\n%s", body)
	}

	// 断点续传：after=1 → 从 seq2 开始
	fr2 := flushRecorder{httptest.NewRecorder()}
	pumpAssistantRunSSE(fr2, fr2, run, 2, context.Background())
	body2 := fr2.Body.String()
	if strings.Contains(body2, "id: 0\n") || !strings.Contains(body2, "id: 2\n") {
		t.Fatalf("resume offset wrong:\n%s", body2)
	}

	// 取消：冻结事件流 + run_cancelled 终态 + ctx 取消 + 后续写入丢弃
	run2, err := createAssistantRun("u2", "s2", "m2", "query")
	if err != nil {
		t.Fatalf("create run2: %v", err)
	}
	sink2 := &assistantRunSink{run: run2}
	SendSSE(sink2, sink2, "thought", "partial")
	run2.cancelRun()
	SendSSE(sink2, sink2, "content", "should-be-dropped")
	if run2.isCancelled() == false {
		t.Fatal("run2 should be cancelled")
	}
	select {
	case <-run2.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("run2 ctx should be cancelled")
	}
	fr3 := flushRecorder{httptest.NewRecorder()}
	pumpAssistantRunSSE(fr3, fr3, run2, 0, context.Background())
	body3 := fr3.Body.String()
	if !strings.Contains(body3, "event: run_cancelled") || strings.Contains(body3, "should-be-dropped") {
		t.Fatalf("cancel semantics wrong:\n%s", body3)
	}

	// 同会话互斥 / 不同会话并行
	run3, err := createAssistantRun("u1", "s1", "m3", "query")
	if err != nil {
		t.Fatalf("create run3: %v", err)
	}
	if _, err := createAssistantRun("u1", "s1", "m4", "query"); err == nil {
		t.Fatal("same-session second run should be rejected")
	}
	if _, err := createAssistantRun("u1", "other-session", "m5", "query"); err != nil {
		t.Fatalf("different session should run in parallel: %v", err)
	}
	run3.finish()
}
