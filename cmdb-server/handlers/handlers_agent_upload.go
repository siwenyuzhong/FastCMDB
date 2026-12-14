package handlers

// Agent 安装包分片续传上传。
//
// 目标：大文件上传过程中即使浏览器刷新 / 关闭 / 断线，任务也不丢——分片按 upload_id 逐块
// 存入 Postgres 暂存表，命中任意负载均衡节点都能续传。前端把 File 持久化到 IndexedDB，
// 刷新后凭 upload_id 查询已收分片、仅补传缺失块，全部到齐后服务端顺序拼装入库 agent_binaries。
//
// 与旧的单请求 multipart 上传（UploadAgentBinary）并存，前端默认走分片续传通道。

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	uploadMaxChunkBytes   = 32 << 20       // 单分片上限 32MB
	uploadSessionTTL      = 24 * time.Hour // 暂存会话超时清理
	uploadStatusFinalized = "finalized"
)

// uploadInitRequest 初始化（或恢复）一次分片上传会话。
type uploadInitRequest struct {
	Filename  string `json:"filename"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Version   string `json:"version"`
	Size      int64  `json:"size"`
	ChunkSize int    `json:"chunk_size"`
	UploadID  string `json:"upload_id"` // 非空表示尝试恢复已有会话
}

// cleanupStaleUploads 删除超时未完成的上传会话及其分片（best-effort）。
func cleanupStaleUploads(ctx context.Context) {
	_, _ = DB.ExecContext(ctx, `
		DELETE FROM agent_binary_upload_chunks
		WHERE upload_id IN (
			SELECT id FROM agent_binary_upload_sessions
			WHERE status <> $1 AND created_at < NOW() - $2::interval)`,
		uploadStatusFinalized, fmt.Sprintf("%d hours", int(uploadSessionTTL.Hours())))
	_, _ = DB.ExecContext(ctx, `
		DELETE FROM agent_binary_upload_sessions
		WHERE status <> $1 AND created_at < NOW() - $2::interval`,
		uploadStatusFinalized, fmt.Sprintf("%d hours", int(uploadSessionTTL.Hours())))
}

// uploadReceivedSeqs 返回某会话已收到的分片序号（升序）。
func uploadReceivedSeqs(ctx context.Context, uploadID string) ([]int, error) {
	rows, err := DB.QueryContext(ctx,
		`SELECT seq FROM agent_binary_upload_chunks WHERE upload_id = $1 ORDER BY seq`, uploadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var seqs []int
	for rows.Next() {
		var s int
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		seqs = append(seqs, s)
	}
	return seqs, rows.Err()
}

// InitAgentUpload 创建或恢复上传会话，返回 upload_id、规范化后的 os/arch/version 及已收分片。
//
// @Summary      初始化Agent分片上传
// @Description  创建（或恢复）一次大文件分片上传会话，返回 upload_id 与已收到的分片列表
// @Tags         Agent管理
// @Accept       json
// @Produce      json
// @Param        body  body  uploadInitRequest  true  "初始化参数"
// @Success      200   {object} map[string]any
// @Router       /agents/binary/upload/init [post]
func InitAgentUpload(w http.ResponseWriter, r *http.Request) {
	var req uploadInitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		JsonError(w, "解析请求失败: "+err.Error(), 400)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	cleanupStaleUploads(ctx)

	// os/arch：显式提供优先，否则从文件名解析（cmdb-agent-linux-amd64 / ...-windows-amd64.exe）
	targetOS, targetArch := req.OS, req.Arch
	if targetOS == "" || targetArch == "" {
		base := filepath.Base(strings.TrimSpace(req.Filename))
		base = strings.TrimSuffix(base, ".exe")
		fields := strings.Split(base, "-")
		if len(fields) >= 4 {
			if targetOS == "" {
				targetOS = fields[len(fields)-2]
			}
			if targetArch == "" {
				targetArch = fields[len(fields)-1]
			}
		}
	}
	targetOS, targetArch, ok := normalizeAgentPlatform(targetOS, targetArch)
	if !ok {
		JsonError(w, "无法确定合法的 os/arch（支持 linux/darwin/windows + amd64/arm64/386）", 400)
		return
	}

	if req.Size <= 0 {
		JsonError(w, "非法的文件大小", 400)
		return
	}
	if req.Size > agentMaxBinaryBytes {
		JsonError(w, fmt.Sprintf("文件过大，超过上限 %d MB", agentMaxBinaryBytes>>20), 400)
		return
	}
	chunkSize := req.ChunkSize
	if chunkSize <= 0 || chunkSize > uploadMaxChunkBytes {
		chunkSize = 8 << 20 // 默认 8MB
	}
	totalChunks := int((req.Size + int64(chunkSize) - 1) / int64(chunkSize))
	if totalChunks == 0 {
		totalChunks = 1
	}

	version := strings.TrimSpace(req.Version)
	versionProvided := version != ""
	if version == "" {
		version = loadAgentVersion()
	}
	uploadedBy := GetUsername(r)

	// 恢复已有会话（同一上传者的进行中会话才允许恢复）
	if id := strings.TrimSpace(req.UploadID); id != "" {
		var dbBy, dbStatus string
		err := DB.QueryRowContext(ctx,
			`SELECT uploaded_by, status FROM agent_binary_upload_sessions WHERE id = $1`, id).Scan(&dbBy, &dbStatus)
		if err == nil && dbStatus != uploadStatusFinalized && dbBy == uploadedBy {
			seqs, _ := uploadReceivedSeqs(ctx, id)
			JsonOK(w, map[string]any{
				"upload_id":    id,
				"os":           targetOS,
				"arch":         targetArch,
				"version":      version,
				"size":         req.Size,
				"chunk_size":   chunkSize,
				"total_chunks": totalChunks,
				"received":     seqs,
				"resumed":      true,
			})
			return
		}
	}

	// 新建会话
	newID := uuid.NewString()
	if _, err := DB.ExecContext(ctx, `
		INSERT INTO agent_binary_upload_sessions
			(id, os, arch, version, version_provided, size, chunk_size, total_chunks, uploaded_by, status)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'uploading')`,
		newID, targetOS, targetArch, version, versionProvided, req.Size, chunkSize, totalChunks, uploadedBy); err != nil {
		JsonError(w, "创建上传会话失败: "+err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{
		"upload_id":    newID,
		"os":           targetOS,
		"arch":         targetArch,
		"version":      version,
		"size":         req.Size,
		"chunk_size":   chunkSize,
		"total_chunks": totalChunks,
		"received":     []int{},
		"resumed":      false,
	})
}

// UploadAgentChunk 接收单个分片（application/octet-stream 原始字节）。
// query: upload_id, seq。
//
// @Summary      上传Agent分片
// @Description  接收单个分片字节流，按 (upload_id, seq) 暂存入库
// @Tags         Agent管理
// @Accept       application/octet-stream
// @Produce      json
// @Param        upload_id query string true "上传会话ID"
// @Param        seq query int true "分片序号(从0开始)"
// @Success      200 {object} map[string]any
// @Router       /agents/binary/upload/chunk [post]
func UploadAgentChunk(w http.ResponseWriter, r *http.Request) {
	uploadID := strings.TrimSpace(r.URL.Query().Get("upload_id"))
	seqStr := strings.TrimSpace(r.URL.Query().Get("seq"))
	if uploadID == "" {
		JsonError(w, "缺少 upload_id", 400)
		return
	}
	seq, err := strconv.Atoi(seqStr)
	if err != nil || seq < 0 {
		JsonError(w, "非法的 seq", 400)
		return
	}

	var status string
	if err := DB.QueryRowContext(r.Context(),
		`SELECT status FROM agent_binary_upload_sessions WHERE id = $1`, uploadID).Scan(&status); err != nil {
		if err == sql.ErrNoRows {
			JsonError(w, "上传会话不存在或已过期", 404)
			return
		}
		JsonError(w, err.Error(), 500)
		return
	}
	if status == uploadStatusFinalized {
		JsonError(w, "上传会话已完成", 400)
		return
	}

	body := http.MaxBytesReader(w, r.Body, uploadMaxChunkBytes+(1<<20))
	data, err := io.ReadAll(body)
	if err != nil {
		JsonError(w, "读取分片失败: "+err.Error(), 400)
		return
	}
	if len(data) == 0 {
		JsonError(w, "空分片", 400)
		return
	}
	if len(data) > uploadMaxChunkBytes {
		JsonError(w, fmt.Sprintf("分片过大，单片上限 %d MB", uploadMaxChunkBytes>>20), 400)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if _, err := DB.ExecContext(ctx, `
		INSERT INTO agent_binary_upload_chunks(upload_id, seq, content, size, created_at)
		VALUES($1,$2,$3,$4,NOW())
		ON CONFLICT(upload_id, seq) DO UPDATE SET content = EXCLUDED.content, size = EXCLUDED.size, created_at = NOW()`,
		uploadID, seq, data, len(data)); err != nil {
		JsonError(w, "保存分片失败: "+err.Error(), 500)
		return
	}
	DB.ExecContext(ctx, `UPDATE agent_binary_upload_sessions SET updated_at = NOW() WHERE id = $1`, uploadID)

	JsonOK(w, map[string]any{"success": true, "seq": seq})
}

// GetAgentUploadStatus 返回某会话已收到的分片，供前端刷新后决定从哪续传。
//
// @Summary      查询Agent上传进度
// @Description  返回已收到的分片序号列表，前端据此跳过已传分片实现续传
// @Tags         Agent管理
// @Produce      json
// @Param        upload_id query string true "上传会话ID"
// @Success      200 {object} map[string]any
// @Router       /agents/binary/upload/status [get]
func GetAgentUploadStatus(w http.ResponseWriter, r *http.Request) {
	uploadID := strings.TrimSpace(r.URL.Query().Get("upload_id"))
	if uploadID == "" {
		JsonError(w, "缺少 upload_id", 400)
		return
	}
	var (
		size, total int64
		version     string
		status      string
		chunkSize   int
	)
	err := DB.QueryRowContext(r.Context(),
		`SELECT size, total_chunks, version, status, chunk_size FROM agent_binary_upload_sessions WHERE id = $1`,
		uploadID).Scan(&size, &total, &version, &status, &chunkSize)
	if err == sql.ErrNoRows {
		JsonError(w, "上传会话不存在或已过期", 404)
		return
	}
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	seqs, _ := uploadReceivedSeqs(r.Context(), uploadID)
	JsonOK(w, map[string]any{
		"upload_id":    uploadID,
		"size":         size,
		"total_chunks": total,
		"chunk_size":   chunkSize,
		"version":      version,
		"status":       status,
		"received":     seqs,
	})
}

// CompleteAgentUpload 校验分片齐全后顺序拼装并入库，随后清理暂存。
//
// @Summary      完成Agent分片上传
// @Description  校验所有分片到齐、总大小匹配后，按序拼装写入 agent_binaries 并清理暂存
// @Tags         Agent管理
// @Produce      json
// @Param        upload_id query string true "上传会话ID"
// @Success      200 {object} map[string]any
// @Router       /agents/binary/upload/complete [post]
func CompleteAgentUpload(w http.ResponseWriter, r *http.Request) {
	uploadID := strings.TrimSpace(r.URL.Query().Get("upload_id"))
	if uploadID == "" {
		JsonError(w, "缺少 upload_id", 400)
		return
	}

	var (
		dbOS, dbArch, dbVersion, dbUploadedBy string
		size                                  int64
		totalChunks                           int
		versionProvided                       bool
	)
	err := DB.QueryRowContext(r.Context(),
		`SELECT os, arch, version, version_provided, size, total_chunks, uploaded_by
		 FROM agent_binary_upload_sessions WHERE id = $1`, uploadID).
		Scan(&dbOS, &dbArch, &dbVersion, &versionProvided, &size, &totalChunks, &dbUploadedBy)
	if err == sql.ErrNoRows {
		JsonError(w, "上传会话不存在或已过期", 404)
		return
	}
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	// 顺序拼装并校验分片连续、总大小匹配
	content := make([]byte, 0, size)
	rows, err := DB.QueryContext(ctx,
		`SELECT seq, content FROM agent_binary_upload_chunks WHERE upload_id = $1 ORDER BY seq`, uploadID)
	if err != nil {
		JsonError(w, "读取分片失败: "+err.Error(), 500)
		return
	}
	defer rows.Close()
	expect := 0
	for rows.Next() {
		var seq int
		var data []byte
		if err := rows.Scan(&seq, &data); err != nil {
			JsonError(w, "读取分片失败: "+err.Error(), 500)
			return
		}
		if seq != expect {
			JsonError(w, fmt.Sprintf("分片不连续，缺少 seq=%d", expect), 400)
			return
		}
		content = append(content, data...)
		expect++
	}
	if err := rows.Err(); err != nil {
		JsonError(w, "读取分片失败: "+err.Error(), 500)
		return
	}
	if expect != totalChunks {
		JsonError(w, fmt.Sprintf("分片数量不足：已收 %d，应为 %d", expect, totalChunks), 400)
		return
	}
	if int64(len(content)) != size {
		JsonError(w, fmt.Sprintf("总大小不匹配：实际 %d，声明 %d", len(content), size), 400)
		return
	}

	if err := agentBinaryPut(ctx, dbOS, dbArch, dbVersion, content, dbUploadedBy); err != nil {
		JsonError(w, "保存二进制到数据库失败: "+err.Error(), 500)
		return
	}
	if versionProvided {
		if err := agentSetLatestVersion(dbVersion); err != nil {
			slog.Warn("update agent latest version failed", "error", err)
		}
	}

	// 清理暂存
	DB.ExecContext(ctx, `DELETE FROM agent_binary_upload_chunks WHERE upload_id = $1`, uploadID)
	DB.ExecContext(ctx, `UPDATE agent_binary_upload_sessions SET status = $1, updated_at = NOW() WHERE id = $2`,
		uploadStatusFinalized, uploadID)

	slog.Info("agent binary uploaded via chunked resume", "os", dbOS, "arch", dbArch, "version", dbVersion, "bytes", len(content))
	JsonOK(w, map[string]any{
		"success": true,
		"os":      dbOS,
		"arch":    dbArch,
		"version": dbVersion,
		"bytes":   len(content),
		"storage": "postgres",
		"message": "上传成功，已存入数据库，所有节点均可下载/自更新",
	})
}

// AbortAgentUpload 放弃上传会话并清理已传分片。
//
// @Summary      取消Agent分片上传
// @Description  删除未完成的上传会话及其暂存分片
// @Tags         Agent管理
// @Produce      json
// @Param        upload_id query string true "上传会话ID"
// @Success      200 {object} map[string]any
// @Router       /agents/binary/upload/abort [post]
func AbortAgentUpload(w http.ResponseWriter, r *http.Request) {
	uploadID := strings.TrimSpace(r.URL.Query().Get("upload_id"))
	if uploadID == "" {
		JsonError(w, "缺少 upload_id", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	DB.ExecContext(ctx, `DELETE FROM agent_binary_upload_chunks WHERE upload_id = $1`, uploadID)
	res, _ := DB.ExecContext(ctx, `DELETE FROM agent_binary_upload_sessions WHERE id = $1`, uploadID)
	n, _ := res.RowsAffected()
	JsonOK(w, map[string]any{"success": true, "aborted": n > 0})
}
