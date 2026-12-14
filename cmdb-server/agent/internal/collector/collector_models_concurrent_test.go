package collector

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cmdb-agent/internal/config"
)

func newTestCollector(t *testing.T, timeoutSec, maxConcurrent int) (*Collector, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.AgentConfig{}
	cfg.Collector.ModelsDir = dir
	cfg.Executor.Timeout = timeoutSec
	cfg.Executor.MaxConcurrent = maxConcurrent
	cfg.Security.EnableFilter = true
	cfg.Security.AllowedTypes = []string{"sh"}
	return New(cfg), dir
}

func writeScript(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestCollectModelsConcurrentIsolation(t *testing.T) {
	c, dir := newTestCollector(t, 2, 4)

	// 超时/失败/非法输出脚本：都不应影响正常脚本采集
	writeScript(t, dir, "slow.sh", "sleep 5; echo ok\n")
	writeScript(t, dir, "fail.sh", "exit 3\n")
	writeScript(t, dir, "badjson.sh", "echo not-json\n")
	writeScript(t, dir, "ok_a.sh", `echo '{"model":"app_a","datas":[{"name":"a1"}]}'`)
	writeScript(t, dir, "ok_b.sh", `echo '{"model":"app_b","datas":[{"name":"b1"},{"name":"b2"}]}'`)

	start := time.Now()
	models := c.collectModels(context.Background())
	elapsed := time.Since(start)

	got := map[string]int{}
	for _, m := range models {
		got[m.Model] = len(m.Datas)
	}
	if len(models) != 2 || got["app_a"] != 1 || got["app_b"] != 2 {
		t.Fatalf("expected app_a(1) app_b(2), got %+v", got)
	}
	// 串行至少需要 2(超时)+3(失败)+5(慢)+若干 秒；并发应在超时(2s)+少量开销内完成
	if elapsed > 4*time.Second {
		t.Fatalf("scripts did not run concurrently, elapsed=%v", elapsed)
	}
}

func TestCollectModelsConcurrencyLimit(t *testing.T) {
	c, dir := newTestCollector(t, 10, 2)

	for i := 0; i < 6; i++ {
		name := fmt.Sprintf("m%d.sh", i)
		writeScript(t, dir, name, `sleep 0.6; echo '{"model":"m","datas":[{"n":1}]}'`)
	}

	start := time.Now()
	models := c.collectModels(context.Background())
	elapsed := time.Since(start)

	if len(models) != 6 {
		t.Fatalf("expected 6 model results, got %d", len(models))
	}
	// 6 个 0.6s 脚本、并发上限 2：理论耗时 >= 3*0.6=1.8s；全并发则 <1s
	if elapsed < 1500*time.Millisecond {
		t.Fatalf("concurrency limit not respected, elapsed=%v", elapsed)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("expected ~1.8s with limit 2, elapsed=%v", elapsed)
	}
}
