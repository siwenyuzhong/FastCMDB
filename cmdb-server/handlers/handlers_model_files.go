package handlers

import (
	"database/sql"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// modelFileMaxBytes 模型「文件」类型字段的单文件大小上限：50MB。
const modelFileMaxBytes int64 = 50 << 20

const modelFileUploadDir = "uploads/model-files"

type modelFileRecord struct {
	ID                string
	ModelDefinitionID string
	FieldName         string
	OriginalName      string
	StoredName        string
	Size              int64
	ContentType       string
	UploadedBy        string
	CreatedAt         time.Time
}

func ensureModelFieldFilesTable() error {
	if DB == nil {
		return fmt.Errorf("数据库不可用")
	}
	_, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS model_field_files (
			id TEXT PRIMARY KEY,
			model_definition_id TEXT NOT NULL DEFAULT '',
			field_name TEXT NOT NULL DEFAULT '',
			original_name TEXT NOT NULL,
			stored_name TEXT NOT NULL,
			size BIGINT NOT NULL DEFAULT 0,
			content_type TEXT NOT NULL DEFAULT '',
			uploaded_by TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	return err
}

func normalizeUploadFileName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = filepath.Base(name)
	if name == "" || name == "." || name == "/" {
		return "file"
	}
	return name
}

// @Summary      上传模型文件字段
// @Description  为模型定义中「文件」类型的字段上传文件，单文件不超过 50MB
// @Tags         模型数据
// @Accept       multipart/form-data
// @Produce      json
// @Param        model_definition_id  formData  string  true  "模型定义 ID"
// @Param        field_name          formData  string  true  "文件字段名"
// @Param        file                formData  file    true  "上传的文件"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-files/upload [post]
func UploadModelFieldFile(w http.ResponseWriter, r *http.Request) {
	if DB == nil {
		JsonError(w, "数据库不可用", 500)
		return
	}
	if err := ensureModelFieldFilesTable(); err != nil {
		JsonError(w, "初始化文件存储失败："+err.Error(), 500)
		return
	}

	// 限制整个 multipart 请求体，避免超大请求占满内存/磁盘。
	r.Body = http.MaxBytesReader(w, r.Body, modelFileMaxBytes+(2<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "too large") {
			JsonError(w, "文件大小不能超过 50MB", 400)
			return
		}
		JsonError(w, "解析上传内容失败："+err.Error(), 400)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	modelDefID := strings.TrimSpace(r.FormValue("model_definition_id"))
	fieldName := strings.TrimSpace(r.FormValue("field_name"))
	if modelDefID == "" || fieldName == "" {
		JsonError(w, "缺少模型定义 ID 或字段名", 400)
		return
	}

	model, err := getModelSettingByID(r.Context(), modelDefID)
	if err != nil {
		JsonError(w, "模型不存在", 404)
		return
	}
	isFileField := false
	for _, raw := range parseFields(model.Fields) {
		fm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if toStr(fm["name"]) == fieldName && toStr(fm["type"]) == "file" {
			isFileField = true
			break
		}
	}
	if !isFileField {
		JsonError(w, "字段不存在或不是文件类型", 400)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		JsonError(w, "请选择要上传的文件", 400)
		return
	}
	defer file.Close()

	if header.Size > modelFileMaxBytes {
		JsonError(w, "文件大小不能超过 50MB", 400)
		return
	}

	originalName := normalizeUploadFileName(header.Filename)
	ext := strings.ToLower(filepath.Ext(originalName))
	if len(ext) > 20 {
		ext = ""
	}
	id := uuid.New().String()
	storedName := id + ext

	if err := os.MkdirAll(modelFileUploadDir, 0755); err != nil {
		JsonError(w, "创建文件目录失败："+err.Error(), 500)
		return
	}
	localPath := filepath.Join(modelFileUploadDir, storedName)
	dst, err := os.Create(localPath)
	if err != nil {
		JsonError(w, "保存文件失败："+err.Error(), 500)
		return
	}

	written, copyErr := io.Copy(dst, io.LimitReader(file, modelFileMaxBytes+1))
	closeErr := dst.Close()
	if copyErr != nil {
		_ = os.Remove(localPath)
		JsonError(w, "读取文件失败："+copyErr.Error(), 500)
		return
	}
	if closeErr != nil {
		_ = os.Remove(localPath)
		JsonError(w, "保存文件失败："+closeErr.Error(), 500)
		return
	}
	if written > modelFileMaxBytes {
		_ = os.Remove(localPath)
		JsonError(w, "文件大小不能超过 50MB", 400)
		return
	}

	contentType := strings.TrimSpace(header.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = mime.TypeByExtension(ext)
	}
	uploadedBy := GetUsername(r)
	_, err = DB.ExecContext(r.Context(), `
		INSERT INTO model_field_files
			(id, model_definition_id, field_name, original_name, stored_name, size, content_type, uploaded_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, id, model.ID, fieldName, originalName, storedName, written, contentType, uploadedBy)
	if err != nil {
		_ = os.Remove(localPath)
		JsonError(w, "保存文件记录失败："+err.Error(), 500)
		return
	}

	JsonOK(w, map[string]any{
		"id":           id,
		"file_id":      id,
		"name":         originalName,
		"size":         written,
		"content_type": contentType,
		"url":          "/api/model-files/" + id,
	})
}

// @Summary      下载模型文件字段
// @Description  下载通过模型「文件」类型字段上传的文件
// @Tags         模型数据
// @Produce      application/octet-stream
// @Param        id  path  string  true  "文件 ID"
// @Success      200  {file}  binary
// @Failure      404  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-files/{id} [get]
func DownloadModelFieldFile(w http.ResponseWriter, r *http.Request) {
	if DB == nil {
		JsonError(w, "数据库不可用", 500)
		return
	}
	if err := ensureModelFieldFilesTable(); err != nil {
		JsonError(w, "初始化文件存储失败："+err.Error(), 500)
		return
	}

	id := strings.TrimSpace(mux.Vars(r)["id"])
	if id == "" {
		JsonError(w, "缺少文件 ID", 400)
		return
	}

	var rec modelFileRecord
	err := DB.QueryRowContext(r.Context(), `
		SELECT id, model_definition_id, field_name, original_name, stored_name,
		       size, content_type, uploaded_by, COALESCE(created_at, NOW())
		FROM model_field_files WHERE id=$1
	`, id).Scan(&rec.ID, &rec.ModelDefinitionID, &rec.FieldName, &rec.OriginalName,
		&rec.StoredName, &rec.Size, &rec.ContentType, &rec.UploadedBy, &rec.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			JsonError(w, "文件不存在", 404)
			return
		}
		JsonError(w, err.Error(), 500)
		return
	}

	filePath := filepath.Join(modelFileUploadDir, filepath.Base(rec.StoredName))
	f, err := os.Open(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			JsonError(w, "文件不存在或已被清理", 404)
			return
		}
		JsonError(w, "读取文件失败："+err.Error(), 500)
		return
	}
	defer f.Close()

	contentType := strings.TrimSpace(rec.ContentType)
	if contentType == "" {
		contentType = mime.TypeByExtension(filepath.Ext(rec.OriginalName))
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if disposition := mime.FormatMediaType("attachment", map[string]string{"filename": rec.OriginalName}); disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	http.ServeContent(w, r, rec.OriginalName, rec.CreatedAt, f)
}
