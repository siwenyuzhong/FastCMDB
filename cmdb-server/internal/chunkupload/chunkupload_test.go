package chunkupload

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "github.com/lib/pq"
)

// 需要真实 Postgres 才跑：TEST_PG_DSN 为空时跳过。
//   TEST_PG_DSN="host=127.0.0.1 port=5432 user=xxx password=xxx dbname=xxx sslmode=disable" go test ./internal/chunkupload
const ddlSessions = `
	CREATE TABLE IF NOT EXISTS upload_sessions (
		id TEXT PRIMARY KEY,
		scope TEXT NOT NULL,
		target_id TEXT NOT NULL DEFAULT '',
		filename TEXT NOT NULL DEFAULT '',
		size BIGINT NOT NULL DEFAULT 0,
		chunk_size INT NOT NULL DEFAULT 0,
		total_chunks INT NOT NULL DEFAULT 0,
		uploaded_by TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'uploading',
		meta JSONB NOT NULL DEFAULT '{}'::jsonb,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`

const ddlChunks = `
	CREATE TABLE IF NOT EXISTS upload_chunks (
		upload_id TEXT NOT NULL,
		seq INT NOT NULL,
		content BYTEA NOT NULL,
		size INT NOT NULL DEFAULT 0,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (upload_id, seq)
	)`

func setupDB(t *testing.T) {
	t.Helper()
	dsn := os.Getenv("TEST_PG_DSN")
	if dsn == "" {
		t.Skip("TEST_PG_DSN 未设置，跳过分片上传集成测试")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := db.Ping(); err != nil {
		t.Skipf("数据库不可达，跳过: %v", err)
	}
	if _, err := db.Exec(ddlSessions); err != nil {
		t.Fatalf("create upload_sessions: %v", err)
	}
	if _, err := db.Exec(ddlChunks); err != nil {
		t.Fatalf("create upload_chunks: %v", err)
	}
	DB = db
	t.Cleanup(func() { db.Close() })
}

// TestChunkFlow 覆盖：建会话 → 乱序/重复传分片 → 校验连续性 → 拼装 → 标记完成 → 丢弃。
func TestChunkFlow(t *testing.T) {
	setupDB(t)
	ctx := context.Background()

	const scope = "test_dep"
	const target = "script-test-target"
	payload := []byte(strings.Repeat("abcdefghij", 4096)) // 40KB

	s, resumed, err := Create(ctx, scope, target, "pkg.zip", int64(len(payload)), 8192,
		1<<20, map[string]any{"k": "v"}, "tester", "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if resumed {
		t.Fatal("新建会话不应是恢复")
	}
	if s.TotalChunks != 5 {
		t.Fatalf("total_chunks = %d, want 5", s.TotalChunks)
	}
	defer func() { _, _ = Discard(ctx, s.ID) }()

	// 乱序写入 + 重复写入同一分片（覆盖重传）
	for _, seq := range []int{3, 0, 1, 4, 2, 2} {
		start := seq * s.ChunkSize
		end := start + s.ChunkSize
		if end > len(payload) {
			end = len(payload)
		}
		if err := PutChunk(ctx, s, seq, payload[start:end]); err != nil {
			t.Fatalf("put chunk %d: %v", seq, err)
		}
	}
	seqs, err := ReceivedSeqs(ctx, s.ID)
	if err != nil || len(seqs) != 5 {
		t.Fatalf("received = %v, err = %v", seqs, err)
	}

	got, err := Assemble(ctx, s)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("拼装内容不一致: got %d bytes", len(got))
	}

	Finalize(ctx, s.ID)
	reloaded, err := Load(ctx, s.ID)
	if err != nil || reloaded.Status != StatusFinalized {
		t.Fatalf("finalize 后状态异常: %+v err=%v", reloaded, err)
	}
	if err := PutChunk(ctx, reloaded, 0, []byte("x")); err != ErrFinalized {
		t.Fatalf("已完成会话应拒绝分片, got %v", err)
	}

	// 恢复语义：同 scope/target/用户可复用会话，不同用户则新建
	s2, _, err := Create(ctx, scope, target, "pkg.zip", int64(len(payload)), 8192, 1<<20, nil, "tester", "")
	if err != nil {
		t.Fatalf("create s2: %v", err)
	}
	defer func() { _, _ = Discard(ctx, s2.ID) }()
	if _, resumed, err := Create(ctx, scope, target, "pkg.zip", int64(len(payload)), 8192, 1<<20, nil, "tester", s2.ID); err != nil || !resumed {
		t.Fatalf("应按 upload_id 恢复: resumed=%v err=%v", resumed, err)
	}
	other, resumed, err := Create(ctx, scope, target, "pkg.zip", int64(len(payload)), 8192, 1<<20, nil, "someone-else", s2.ID)
	if err != nil {
		t.Fatalf("他人创建: %v", err)
	}
	defer func() { _, _ = Discard(ctx, other.ID) }()
	if resumed || other.ID == s2.ID {
		t.Fatal("他人不应复用他人的会话")
	}

	// 超限与非法参数
	if _, _, err := Create(ctx, scope, target, "big.zip", 2<<20, 8192, 1<<20, nil, "tester", ""); err == nil {
		t.Fatal("超出总量上限应报错")
	} else if !strings.Contains(err.Error(), "超过大小限制") {
		t.Fatalf("超限提示不友好: %v", err)
	}
	if _, _, err := Create(ctx, scope, target, "empty.zip", 0, 8192, 1<<20, nil, "tester", ""); err == nil {
		t.Fatal("size<=0 应报错")
	}

	// 缺片时拼装应失败并指出缺失序号
	s3, _, err := Create(ctx, scope, target, "gap.zip", int64(len(payload)), 8192, 1<<20, nil, "tester", "")
	if err != nil {
		t.Fatalf("create s3: %v", err)
	}
	defer func() { _, _ = Discard(ctx, s3.ID) }()
	if err := PutChunk(ctx, s3, 0, payload[:8192]); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, err := Assemble(ctx, s3); err == nil || !strings.Contains(err.Error(), "分片") {
		t.Fatalf("缺片应报错, got %v", err)
	}
}
