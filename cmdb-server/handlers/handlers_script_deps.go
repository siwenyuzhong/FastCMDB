package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"cmdb-server/internal/chunkupload"
	"cmdb-server/internal/scriptdeps"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// scriptDepsRaw 读取脚本的 deps JSON 列（不校验权限，内部使用）。
func scriptDepsRaw(ctx context.Context, scriptID string) string {
	var raw string
	DB.QueryRowContext(ctx, `SELECT COALESCE(deps,'[]') FROM scripts WHERE id=$1`, scriptID).Scan(&raw)
	return raw
}

// checkScriptWriteAccess 校验当前用户是否可修改该脚本（owner 或有跨归属编辑权限，system 内置脚本除外）。
// 判定只看权限点（script:update-all / 对该脚本的资源级授权），不再看用户名与角色名。
func checkScriptWriteAccess(ctx context.Context, scriptID, userID string) error {
	var owner string
	err := DB.QueryRowContext(ctx, `SELECT user_id FROM scripts WHERE id=$1`, scriptID).Scan(&owner)
	if err != nil {
		return fmt.Errorf("脚本不存在")
	}
	if owner == "system" {
		return fmt.Errorf("内置工具不可修改")
	}
	if owner == userID {
		return nil
	}
	if !CanManageOthersResource(ctx, userID, "script", "script:update", PermScriptUpdateAll, scriptID) {
		return fmt.Errorf("无权操作该脚本：如需编辑他人创建的工具，请在「权限管理」勾选「跨归属编辑工具」（script:update-all）或单独授权该工具")
	}
	return nil
}

// ScriptDepFiles 加载脚本的三方依赖文件（已展开归档），执行链路统一入口。
func ScriptDepFiles(ctx context.Context, scriptID string) []scriptdeps.DepFile {
	if scriptID == "" {
		return nil
	}
	deps := scriptdeps.ParseDepsJSON(scriptDepsRaw(ctx, scriptID))
	if len(deps) == 0 {
		return nil
	}
	files, err := scriptdeps.LoadDepFiles(deps)
	if err != nil {
		return nil
	}
	return files
}

// @Summary      上传工具三方依赖包
// @Description  为脚本上传一个三方依赖包文件（zip/whl/tar.gz/py 等），内容以 bytea 存入 Postgres
// @Tags         脚本
// @Accept       multipart/form-data
// @Produce      json
// @Param        id    path  string  true  "Script ID"
// @Param        file  formData  file  true  "依赖包文件"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Router       /scripts/{id}/deps [post]
func UploadScriptDep(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	if err := checkScriptWriteAccess(r.Context(), id, userID); err != nil {
		JsonError(w, err.Error(), 403)
		return
	}
	if err := r.ParseMultipartForm(scriptdeps.MaxUploadSize + (1 << 20)); err != nil {
		JsonError(w, "解析上传内容失败: "+err.Error(), 400)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		JsonError(w, "缺少依赖包文件", 400)
		return
	}
	defer file.Close()
	if header.Size > scriptdeps.MaxUploadSize {
		JsonError(w, "依赖包超过大小限制(200MB)", 400)
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, scriptdeps.MaxUploadSize+1))
	if err != nil {
		JsonError(w, "读取文件失败: "+err.Error(), 400)
		return
	}
	if int64(len(data)) > scriptdeps.MaxUploadSize {
		JsonError(w, "依赖包超过大小限制(200MB)", 400)
		return
	}
	origName := header.Filename
	if origName == "" {
		origName = "dependency"
	}
	deps, err := appendScriptDep(r.Context(), id, origName, data, header.Size)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"success": true, "deps": deps})
}

// appendScriptDep 保存依赖包内容并把元信息追加到 scripts.deps（单请求上传与分片上传共用）。
func appendScriptDep(ctx context.Context, scriptID, origName string, data []byte, declaredSize int64) ([]scriptdeps.DepMeta, error) {
	depID := uuid.New().String()
	if err := scriptdeps.PutDepContent(depID, scriptID, origName, data); err != nil {
		return nil, fmt.Errorf("保存依赖包到数据库失败: %s", err.Error())
	}
	deps := scriptdeps.ParseDepsJSON(scriptDepsRaw(ctx, scriptID))
	size := declaredSize
	if size <= 0 {
		size = int64(len(data))
	}
	deps = append(deps, scriptdeps.DepMeta{
		ID:        depID,
		Name:      origName,
		Size:      size,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if _, err := DB.ExecContext(ctx, `UPDATE scripts SET deps=$1, updated_at=$2 WHERE id=$3`,
		scriptdeps.EncodeDepsJSON(deps), time.Now().UTC().Format(time.RFC3339), scriptID); err != nil {
		_ = scriptdeps.DeleteDepContent(depID)
		return nil, err
	}
	return deps, nil
}

// ---- 三方依赖分片续传上传 ----
//
// 为什么要分片：网关对单请求体有大小限制（线上 Nginx client_max_body_size 50m），
// 一次性 multipart 上传 100MB+ 的依赖包会被直接挡在 413。切成固定小分片后，每个请求
// 都远低于网关限制，同时获得真实进度与「刷新/断线后续传」；会话与分片存 Postgres，
// 多节点负载均衡下命中任意节点都能恢复。小文件仍可走单请求的 UploadScriptDep。

// depUploadScope 本用途在通用分片会话表中的标识。
const depUploadScope = "script_dep"

// depUploadInitRequest 初始化（或恢复）一次依赖包分片上传。
type depUploadInitRequest struct {
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	ChunkSize int    `json:"chunk_size"`
	UploadID  string `json:"upload_id"` // 非空表示尝试恢复已有会话
}

// depUploadSessionForReq 加载 upload_id 对应会话，并校验用途、归属脚本与操作人。
func depUploadSessionForReq(w http.ResponseWriter, r *http.Request) (*chunkupload.Session, bool) {
	scriptID := mux.Vars(r)["id"]
	userID := GetUserID(r)
	uploadID := strings.TrimSpace(r.URL.Query().Get("upload_id"))
	if uploadID == "" {
		JsonError(w, "缺少 upload_id", 400)
		return nil, false
	}
	s, err := chunkupload.Load(r.Context(), uploadID)
	if errors.Is(err, chunkupload.ErrNotFound) {
		JsonError(w, "上传会话不存在或已过期，请重新上传", 404)
		return nil, false
	}
	if err != nil {
		JsonError(w, err.Error(), 500)
		return nil, false
	}
	if s.Scope != depUploadScope || s.TargetID != scriptID {
		JsonError(w, "上传会话与当前工具不匹配", 403)
		return nil, false
	}
	if err := checkScriptWriteAccess(r.Context(), scriptID, userID); err != nil {
		JsonError(w, err.Error(), 403)
		return nil, false
	}
	if s.UploadedBy != userID {
		JsonError(w, "无权操作该上传会话", 403)
		return nil, false
	}
	return s, true
}

// depUploadErrCode 把分片会话层的语义错误映射为 HTTP 状态码：参数/上限类归 400，其余 500。
func depUploadErrCode(err error) int {
	if errors.Is(err, chunkupload.ErrInvalid) || errors.Is(err, chunkupload.ErrTooLarge) ||
		errors.Is(err, chunkupload.ErrFinalized) || errors.Is(err, chunkupload.ErrNotFound) {
		return 400
	}
	return 500
}

// depUploadPayload 会话信息在响应中的统一形态。
func depUploadPayload(s *chunkupload.Session, received []int, resumed bool) map[string]any {
	return map[string]any{
		"upload_id":    s.ID,
		"filename":     s.Filename,
		"size":         s.Size,
		"chunk_size":   s.ChunkSize,
		"total_chunks": s.TotalChunks,
		"received":     received,
		"max_size":     int64(scriptdeps.MaxUploadSize),
		"status":       s.Status,
		"resumed":      resumed,
	}
}

// InitScriptDepUpload 创建或恢复依赖包分片上传会话。
//
// @Summary      初始化依赖包分片上传
// @Description  为脚本的一个三方依赖包创建（或恢复）分片上传会话，返回 upload_id 与已收分片
// @Tags         脚本
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Script ID"
// @Param        body  body  depUploadInitRequest  true  "初始化参数"
// @Success      200  {object} map[string]any
// @Router       /scripts/{id}/deps/upload/init [post]
func InitScriptDepUpload(w http.ResponseWriter, r *http.Request) {
	scriptID := mux.Vars(r)["id"]
	userID := GetUserID(r)
	if err := checkScriptWriteAccess(r.Context(), scriptID, userID); err != nil {
		JsonError(w, err.Error(), 403)
		return
	}
	var req depUploadInitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		JsonError(w, "解析请求失败: "+err.Error(), 400)
		return
	}
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "dependency"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	chunkupload.Cleanup(ctx)

	s, resumed, err := chunkupload.Create(ctx, depUploadScope, scriptID, filename, req.Size,
		req.ChunkSize, scriptdeps.MaxUploadSize, nil, userID, strings.TrimSpace(req.UploadID))
	if err != nil {
		JsonError(w, err.Error(), depUploadErrCode(err))
		return
	}
	JsonOK(w, depUploadPayload(s, s.Received, resumed))
}

// UploadScriptDepChunk 接收单个分片（application/octet-stream 原始字节）。
//
// @Summary      上传依赖包分片
// @Description  接收单个分片字节流，按 (upload_id, seq) 暂存入库
// @Tags         脚本
// @Accept       application/octet-stream
// @Produce      json
// @Param        id        path  string true "Script ID"
// @Param        upload_id query string true "上传会话ID"
// @Param        seq       query int    true "分片序号(从0开始)"
// @Success      200  {object} map[string]any
// @Router       /scripts/{id}/deps/upload/chunk [post]
func UploadScriptDepChunk(w http.ResponseWriter, r *http.Request) {
	s, ok := depUploadSessionForReq(w, r)
	if !ok {
		return
	}
	seq, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("seq")))
	if err != nil || seq < 0 {
		JsonError(w, "非法的 seq", 400)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chunkupload.MaxChunkSize+(1<<20)))
	if err != nil {
		JsonError(w, "读取分片失败: "+err.Error(), 400)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := chunkupload.PutChunk(ctx, s, seq, data); err != nil {
		JsonError(w, err.Error(), depUploadErrCode(err))
		return
	}
	JsonOK(w, map[string]any{"success": true, "seq": seq})
}

// GetScriptDepUploadStatus 返回会话已收到的分片，供前端刷新后决定从哪续传。
//
// @Summary      查询依赖包上传进度
// @Description  返回已收到的分片序号列表，前端据此跳过已传分片实现续传
// @Tags         脚本
// @Produce      json
// @Param        id        path  string true "Script ID"
// @Param        upload_id query string true "上传会话ID"
// @Success      200  {object} map[string]any
// @Router       /scripts/{id}/deps/upload/status [get]
func GetScriptDepUploadStatus(w http.ResponseWriter, r *http.Request) {
	s, ok := depUploadSessionForReq(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	received, err := chunkupload.ReceivedSeqs(ctx, s.ID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, depUploadPayload(s, received, s.Status == chunkupload.StatusUploading))
}

// CompleteScriptDepUpload 校验分片齐全后拼装入库，并写入 scripts.deps。
//
// @Summary      完成依赖包分片上传
// @Description  校验所有分片到齐、总大小匹配后按序拼装，存入 script_dep_files 并更新脚本依赖列表
// @Tags         脚本
// @Produce      json
// @Param        id        path  string true "Script ID"
// @Param        upload_id query string true "上传会话ID"
// @Success      200  {object} map[string]any
// @Router       /scripts/{id}/deps/upload/complete [post]
func CompleteScriptDepUpload(w http.ResponseWriter, r *http.Request) {
	scriptID := mux.Vars(r)["id"]
	s, ok := depUploadSessionForReq(w, r)
	if !ok {
		return
	}

	// 大文件拼装 + 写库耗时较长，给足后台上下文时限（前端与网关超时可放宽到该量级）。
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	content, err := chunkupload.Assemble(ctx, s)
	if err != nil {
		JsonError(w, err.Error(), 400)
		return
	}
	if int64(len(content)) > scriptdeps.MaxUploadSize {
		JsonError(w, "依赖包超过大小限制(200MB)", 400)
		return
	}
	deps, err := appendScriptDep(ctx, scriptID, s.Filename, content, s.Size)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	chunkupload.Finalize(ctx, s.ID)

	JsonOK(w, map[string]any{"success": true, "deps": deps, "bytes": len(content)})
}

// AbortScriptDepUpload 放弃依赖包上传会话并清理已传分片。
//
// @Summary      取消依赖包分片上传
// @Description  删除未完成的上传会话及其暂存分片
// @Tags         脚本
// @Produce      json
// @Param        id        path  string true "Script ID"
// @Param        upload_id query string true "上传会话ID"
// @Success      200  {object} map[string]any
// @Router       /scripts/{id}/deps/upload/abort [post]
func AbortScriptDepUpload(w http.ResponseWriter, r *http.Request) {
	s, ok := depUploadSessionForReq(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	aborted, err := chunkupload.Discard(ctx, s.ID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"success": true, "aborted": aborted})
}

// @Summary      删除工具三方依赖包
// @Description  删除脚本的一个三方依赖包
// @Tags         脚本
// @Produce      json
// @Param        id     path  string  true  "Script ID"
// @Param        depId  path  string  true  "依赖包ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Router       /scripts/{id}/deps/{depId} [delete]
func DeleteScriptDep(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	depID := mux.Vars(r)["depId"]
	if err := checkScriptWriteAccess(r.Context(), id, userID); err != nil {
		JsonError(w, err.Error(), 403)
		return
	}
	deps := scriptdeps.ParseDepsJSON(scriptDepsRaw(r.Context(), id))
	var kept []scriptdeps.DepMeta
	var removed *scriptdeps.DepMeta
	for i := range deps {
		if deps[i].ID == depID {
			removed = &deps[i]
			continue
		}
		kept = append(kept, deps[i])
	}
	if removed == nil {
		JsonError(w, "依赖包不存在", 404)
		return
	}
	_ = scriptdeps.DeleteDepContent(depID)
	_, err := DB.ExecContext(r.Context(), `UPDATE scripts SET deps=$1, updated_at=$2 WHERE id=$3`,
		scriptdeps.EncodeDepsJSON(kept), time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"success": true, "deps": kept})
}
