// Package chunkupload 提供通用的「大文件分片续传」暂存能力（分片按 (upload_id, seq) 存入 Postgres）。
//
// 为什么需要它：Nginx 等网关对单个请求体有大小限制（线上 client_max_body_size 50m），
// 一次性 multipart 上传 100MB+ 的文件会被网关直接挡在 413。把文件切成固定小分片后，
// 每个请求都远低于网关限制，同时还白送了「刷新/断线后续传」——任意负载均衡节点都能恢复会话。
//
// 使用方式：调用方给每个用途定义一个 scope（如 script_dep），初始化会话时把业务上下文
// （归属对象、原始文件名等）写进 target_id / filename / meta，分片到齐后由调用方 Assemble
// 出完整字节流再做自己的落库动作。Agent 安装包的上传通道（agent_binary_upload_*）是本机制的
// 早期专用实现，二者语义一致，新接入统一走本包。
package chunkupload

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// DB 由主程序注入（与 scriptdeps 一致的写法）。
var DB *sql.DB

const (
	// DefaultChunkSize 默认分片大小；足够小以避开网关请求体限制，足够大以保证吞吐。
	DefaultChunkSize = 8 << 20
	// MaxChunkSize 单分片字节上限（防御异常分片）。
	MaxChunkSize = 32 << 20

	// SessionTTL 未完成会话的保留时长，超时由 Cleanup 回收。
	SessionTTL = 24 * time.Hour

	// StatusUploading / StatusFinalized 会话状态。
	StatusUploading = "uploading"
	StatusFinalized = "finalized"
)

// ErrNotFound 会话不存在或已过期。
var ErrNotFound = errors.New("上传会话不存在或已过期")

// ErrFinalized 会话已完成，不能继续写入分片。
var ErrFinalized = errors.New("上传会话已完成")

// ErrInvalid 请求参数非法（大小/序号/分片为空等）。
var ErrInvalid = errors.New("上传参数非法")

// ErrTooLarge 超出调用方给出的总量或单分片上限。
var ErrTooLarge = errors.New("超出大小上限")

// Session 一次分片上传会话。
type Session struct {
	ID          string         `json:"upload_id"`
	Scope       string         `json:"scope"`
	TargetID    string         `json:"target_id"`
	Filename    string         `json:"filename"`
	Size        int64          `json:"size"`
	ChunkSize   int            `json:"chunk_size"`
	TotalChunks int            `json:"total_chunks"`
	UploadedBy  string         `json:"uploaded_by"`
	Status      string         `json:"status"`
	Meta        map[string]any `json:"meta"`
	Received    []int          `json:"received"`
}

// ensureDB 统一校验依赖注入。
func ensureDB() error {
	if DB == nil {
		return errors.New("chunkupload: database not initialized")
	}
	return nil
}

// Cleanup 删除超时未完成的会话及其分片（best-effort，供各入口在处理前顺带调用）。
func Cleanup(ctx context.Context) {
	if DB == nil {
		return
	}
	interval := fmt.Sprintf("%d hours", int(SessionTTL.Hours()))
	_, _ = DB.ExecContext(ctx, `
		DELETE FROM upload_chunks
		WHERE upload_id IN (
			SELECT id FROM upload_sessions
			WHERE status <> $1 AND updated_at < NOW() - $2::interval)`,
		StatusFinalized, interval)
	_, _ = DB.ExecContext(ctx, `
		DELETE FROM upload_sessions
		WHERE status <> $1 AND updated_at < NOW() - $2::interval`,
		StatusFinalized, interval)
}

// ReceivedSeqs 返回某会话已收到的分片序号（升序）。
func ReceivedSeqs(ctx context.Context, uploadID string) ([]int, error) {
	if err := ensureDB(); err != nil {
		return nil, err
	}
	rows, err := DB.QueryContext(ctx, `SELECT seq FROM upload_chunks WHERE upload_id = $1 ORDER BY seq`, uploadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seqs := []int{}
	for rows.Next() {
		var s int
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		seqs = append(seqs, s)
	}
	return seqs, rows.Err()
}

// Create 新建会话；resumeID 非空时尝试恢复同一归属人的进行中会话。
// maxTotalBytes 为整个文件的大小上限（<=0 表示不限制），由调用方按业务给出。
func Create(ctx context.Context, scope, targetID, filename string, size int64, chunkSize int,
	maxTotalBytes int64, meta map[string]any, uploadedBy, resumeID string) (*Session, bool, error) {
	if err := ensureDB(); err != nil {
		return nil, false, err
	}
	if scope == "" || size <= 0 {
		return nil, false, fmt.Errorf("非法的上传参数（文件名为空或大小非法）: %w", ErrInvalid)
	}
	if maxTotalBytes > 0 && size > maxTotalBytes {
		return nil, false, fmt.Errorf("依赖包超过大小限制(%dMB): %w", maxTotalBytes>>20, ErrTooLarge)
	}
	if chunkSize <= 0 || chunkSize > MaxChunkSize {
		chunkSize = DefaultChunkSize
	}
	total := int((size + int64(chunkSize) - 1) / int64(chunkSize))
	if total <= 0 {
		total = 1
	}
	metaRaw, err := json.Marshal(meta)
	if err != nil || string(metaRaw) == "null" {
		metaRaw = []byte("{}")
	}

	// 恢复已有会话：仅同一用途、同一归属对象、同一上传者的进行中会话可恢复。
	if id := resumeID; id != "" {
		s, err := Load(ctx, id)
		if err == nil && s.Scope == scope && s.TargetID == targetID &&
			s.UploadedBy == uploadedBy && s.Status != StatusFinalized {
			s.Received, _ = ReceivedSeqs(ctx, s.ID)
			return s, true, nil
		}
	}

	newID := uuid.NewString()
	if _, err := DB.ExecContext(ctx, `
		INSERT INTO upload_sessions (id, scope, target_id, filename, size, chunk_size, total_chunks, uploaded_by, status, meta)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb)`,
		newID, scope, targetID, filename, size, chunkSize, total, uploadedBy, StatusUploading, string(metaRaw)); err != nil {
		return nil, false, err
	}
	return &Session{
		ID: newID, Scope: scope, TargetID: targetID, Filename: filename, Size: size,
		ChunkSize: chunkSize, TotalChunks: total, UploadedBy: uploadedBy,
		Status: StatusUploading, Meta: meta, Received: []int{},
	}, false, nil
}

// Load 读取会话（不含 received 列表）。
func Load(ctx context.Context, uploadID string) (*Session, error) {
	if err := ensureDB(); err != nil {
		return nil, err
	}
	var (
		s          Session
		metaRaw    string
		size       int64
		chunkSize  int
		totalChunk int
	)
	err := DB.QueryRowContext(ctx, `
		SELECT id, scope, target_id, filename, size, chunk_size, total_chunks, uploaded_by, status, COALESCE(meta,'{}')
		FROM upload_sessions WHERE id = $1`, uploadID).
		Scan(&s.ID, &s.Scope, &s.TargetID, &s.Filename, &size, &chunkSize, &totalChunk, &s.UploadedBy, &s.Status, &metaRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.Size, s.ChunkSize, s.TotalChunks = size, chunkSize, totalChunk
	_ = json.Unmarshal([]byte(metaRaw), &s.Meta)
	return &s, nil
}

// PutChunk 写入（或覆盖重传）单个分片。
func PutChunk(ctx context.Context, s *Session, seq int, data []byte) error {
	if err := ensureDB(); err != nil {
		return err
	}
	if s.Status == StatusFinalized {
		return ErrFinalized
	}
	if len(data) == 0 {
		return fmt.Errorf("空分片: %w", ErrInvalid)
	}
	if len(data) > MaxChunkSize {
		return fmt.Errorf("分片过大，单片上限 %d MB: %w", MaxChunkSize>>20, ErrTooLarge)
	}
	if seq < 0 || seq >= s.TotalChunks {
		return fmt.Errorf("分片序号超出范围: %w", ErrInvalid)
	}
	if _, err := DB.ExecContext(ctx, `
		INSERT INTO upload_chunks (upload_id, seq, content, size, created_at)
		VALUES($1,$2,$3,$4,NOW())
		ON CONFLICT(upload_id, seq) DO UPDATE SET content = EXCLUDED.content, size = EXCLUDED.size, created_at = NOW()`,
		s.ID, seq, data, len(data)); err != nil {
		return err
	}
	_, _ = DB.ExecContext(ctx, `UPDATE upload_sessions SET updated_at = NOW() WHERE id = $1`, s.ID)
	return nil
}

// Assemble 按序拼装全部分片，并校验连续性与总大小。
func Assemble(ctx context.Context, s *Session) ([]byte, error) {
	if err := ensureDB(); err != nil {
		return nil, err
	}
	content := make([]byte, 0, s.Size)
	rows, err := DB.QueryContext(ctx,
		`SELECT seq, content FROM upload_chunks WHERE upload_id = $1 ORDER BY seq`, s.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	expect := 0
	for rows.Next() {
		var seq int
		var data []byte
		if err := rows.Scan(&seq, &data); err != nil {
			return nil, err
		}
		if seq != expect {
			return nil, fmt.Errorf("分片不连续，缺少 seq=%d", expect)
		}
		content = append(content, data...)
		expect++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if expect != s.TotalChunks {
		return nil, fmt.Errorf("分片数量不足：已收 %d，应为 %d", expect, s.TotalChunks)
	}
	if int64(len(content)) != s.Size {
		return nil, fmt.Errorf("总大小不匹配：实际 %d，声明 %d", len(content), s.Size)
	}
	return content, nil
}

// Finalize 会话置为已完成并清理分片（业务侧已成功消费内容后调用）。
func Finalize(ctx context.Context, uploadID string) {
	if DB == nil {
		return
	}
	_, _ = DB.ExecContext(ctx, `DELETE FROM upload_chunks WHERE upload_id = $1`, uploadID)
	_, _ = DB.ExecContext(ctx, `UPDATE upload_sessions SET status = $1, updated_at = NOW() WHERE id = $2`,
		StatusFinalized, uploadID)
}

// Discard 丢弃会话：删除分片与会话记录。
func Discard(ctx context.Context, uploadID string) (bool, error) {
	if err := ensureDB(); err != nil {
		return false, err
	}
	if _, err := DB.ExecContext(ctx, `DELETE FROM upload_chunks WHERE upload_id = $1`, uploadID); err != nil {
		return false, err
	}
	res, err := DB.ExecContext(ctx, `DELETE FROM upload_sessions WHERE id = $1`, uploadID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
