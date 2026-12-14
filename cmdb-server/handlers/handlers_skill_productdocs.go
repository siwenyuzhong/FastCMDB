package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	minioClient "cmdb-server/internal/minio"
	"github.com/gorilla/mux"
)

func scanDoc(row interface{ Scan(...interface{}) error }) (map[string]interface{}, error) {
	var id, title, content, createdBy, createdAt, updatedAt string
	err := row.Scan(&id, &title, &content, &createdBy, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id": id, "title": title, "content": content,
		"created_by": createdBy, "created_at": createdAt, "updated_at": updatedAt,
	}, nil
}

// @Summary      列出产品文档
// @Description  查询全部产品文档列表
// @Tags         产品文档
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /product-docs [get]
// GET /api/product-docs
func ListProductDocs(w http.ResponseWriter, r *http.Request) {
	if DB == nil {
		writeJSON(w, 500, map[string]string{"error": "数据库不可用"})
		return
	}
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, title, content, created_by, created_at::text, updated_at::text FROM product_docs ORDER BY updated_at DESC`)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	var docs []map[string]interface{}
	for rows.Next() {
		doc, err := scanDoc(rows)
		if err != nil {
			continue
		}
		docs = append(docs, doc)
	}
	if docs == nil {
		docs = []map[string]interface{}{}
	}
	writeJSON(w, 200, docs)
}

// @Summary      创建产品文档
// @Description  创建新的产品文档
// @Tags         产品文档
// @Accept       json
// @Produce      json
// @Param        body  body      map[string]interface{}  true  "文档内容 (title, content, created_by)"
// @Success      201   {object}  map[string]interface{}
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /product-docs [post]
// POST /api/product-docs
func CreateProductDoc(w http.ResponseWriter, r *http.Request) {
	if DB == nil {
		writeJSON(w, 500, map[string]string{"error": "数据库不可用"})
		return
	}
	var data map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		writeJSON(w, 400, map[string]string{"error": "参数错误"})
		return
	}
	title, _ := data["title"].(string)
	if title == "" {
		title = "未命名文档"
	}
	content, _ := data["content"].(string)
	createdBy, _ := data["created_by"].(string)
	id := fmt.Sprintf("%d", time.Now().UnixNano())
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO product_docs (id, title, content, created_by, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6)`,
		id, title, content, createdBy, now, now)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	go func(did, dtitle, dcontent string) {
		_ = IndexSingleDocVector(did, dtitle, dcontent)
	}(id, title, content)
	writeJSON(w, 201, map[string]interface{}{
		"id": id, "title": title, "content": content,
		"created_by": createdBy, "created_at": now, "updated_at": now,
	})
}

// @Summary      获取产品文档
// @Description  根据文档ID获取单个产品文档
// @Tags         产品文档
// @Produce      json
// @Param        doc_id  path      string  true  "文档ID"
// @Success      200     {object}  map[string]interface{}
// @Failure      404     {object}  map[string]string
// @Router       /product-docs/{doc_id} [get]
// GET /api/product-docs/<doc_id>
func GetProductDoc(w http.ResponseWriter, r *http.Request) {
	if DB == nil {
		writeJSON(w, 500, map[string]string{"error": "数据库不可用"})
		return
	}
	docID := mux.Vars(r)["doc_id"]
	doc, err := scanDoc(DB.QueryRowContext(r.Context(),
		`SELECT id, title, content, created_by, created_at::text, updated_at::text FROM product_docs WHERE id=$1`, docID))
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "文档不存在"})
		return
	}
	if doc != nil {
		dTitle, _ := doc["title"].(string)
		dContent, _ := doc["content"].(string)
		go func(did, dtitle, dcontent string) {
			_ = IndexSingleDocVector(did, dtitle, dcontent)
		}(docID, dTitle, dContent)
	}
	writeJSON(w, 200, doc)
}

// @Summary      更新产品文档
// @Description  根据文档ID更新产品文档内容
// @Tags         产品文档
// @Accept       json
// @Produce      json
// @Param        doc_id  path      string  true  "文档ID"
// @Param        body    body      map[string]interface{}  true  "待更新字段 (title, content)"
// @Success      200     {object}  map[string]interface{}
// @Failure      404     {object}  map[string]string
// @Router       /product-docs/{doc_id} [put]
// PUT /api/product-docs/<doc_id>
func UpdateProductDoc(w http.ResponseWriter, r *http.Request) {
	if DB == nil {
		writeJSON(w, 500, map[string]string{"error": "数据库不可用"})
		return
	}
	docID := mux.Vars(r)["doc_id"]
	var data map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		writeJSON(w, 400, map[string]string{"error": "参数错误"})
		return
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	if title, ok := data["title"].(string); ok {
		DB.ExecContext(r.Context(), `UPDATE product_docs SET title=$1, updated_at=$2 WHERE id=$3`, title, now, docID)
	}
	if content, ok := data["content"].(string); ok {
		DB.ExecContext(r.Context(), `UPDATE product_docs SET content=$1, updated_at=$2 WHERE id=$3`, content, now, docID)
	}
	doc, err := scanDoc(DB.QueryRowContext(r.Context(),
		`SELECT id, title, content, created_by, created_at::text, updated_at::text FROM product_docs WHERE id=$1`, docID))
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "文档不存在"})
		return
	}
	if doc != nil {
		dTitle, _ := doc["title"].(string)
		dContent, _ := doc["content"].(string)
		go func(did, dtitle, dcontent string) {
			_ = IndexSingleDocVector(did, dtitle, dcontent)
		}(docID, dTitle, dContent)
	}
	writeJSON(w, 200, doc)
}

// @Summary      删除产品文档
// @Description  根据文档ID删除产品文档
// @Tags         产品文档
// @Param        doc_id  path  string  true  "文档ID"
// @Success      200  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /product-docs/{doc_id} [delete]
func DeleteProductDoc(w http.ResponseWriter, r *http.Request) {
	if DB == nil {
		writeJSON(w, 500, map[string]string{"error": "数据库不可用"})
		return
	}
	docID := mux.Vars(r)["doc_id"]
	_, err := DB.ExecContext(r.Context(), `DELETE FROM product_docs WHERE id=$1`, docID)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	go func(did string) {
		_ = DeleteDocVector(did)
	}(docID)
	writeJSON(w, 200, map[string]string{"message": "删除成功"})
}

// @Summary      上传文档图片
// @Description  上传图片文件用于产品文档，返回文件URL
// @Tags         产品文档
// @Accept       multipart/form-data
// @Produce      json
// @Param        file  formData  file  true  "上传的图片文件"
// @Success      200   {object}  map[string]string
// @Failure      400   {object}  map[string]string
// @Router       /product-docs/upload [post]
func UploadDocImage(w http.ResponseWriter, r *http.Request) {
	r.ParseMultipartForm(10 << 20)
	file, handler, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "上传文件失败"})
		return
	}
	defer file.Close()

	ext := filepath.Ext(handler.Filename)
	filename := fmt.Sprintf("%d%s", time.Now().UnixMilli(), ext)

	buf := new(bytes.Buffer)
	if _, err := io.Copy(buf, file); err != nil {
		writeJSON(w, 500, map[string]string{"error": "读取文件失败"})
		return
	}

	uploadDir := "uploads/product-docs"
	os.MkdirAll(uploadDir, 0755)
	localPath := filepath.Join(uploadDir, filename)
	if err := os.WriteFile(localPath, buf.Bytes(), 0644); err != nil {
		log.Printf("[product-docs] local save failed: %v", err)
	}

	go func() {
		defer RecoverAsync("product-docs-minio-upload")
		if minioClient.Client == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		contentType := handler.Header.Get("Content-Type")
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		if err := minioClient.Upload(ctx, filename, bytes.NewReader(buf.Bytes()), int64(buf.Len()), contentType); err != nil {
			log.Printf("[product-docs] minio upload failed: %v", err)
		} else {
			log.Printf("[product-docs] minio uploaded: %s", filename)
		}
	}()

	url := "/api/product-docs/uploads/" + filename
	if minioClient.Client != nil {
		url = fmt.Sprintf("http://%s/%s/%s", minioClient.Endpoint, minioClient.Bucket, filename)
	}
	writeJSON(w, 200, map[string]string{
		"url":      url,
		"filename": filename,
	})
}

// @Summary      获取文档上传文件
// @Description  根据文件名获取已上传的文档图片或文件
// @Tags         产品文档
// @Param        filename  path  string  true  "文件名"
// @Success      200  {file}  binary
// @Failure      404  {object}  map[string]string
// @Router       /product-docs/uploads/{filename} [get]
func ServeDocUpload(w http.ResponseWriter, r *http.Request) {
	filename := mux.Vars(r)["filename"]
	// 只接受简单文件名，杜绝 ../ 穿越到 uploads 之外的文件。
	if filename == "" || filename != filepath.Base(filename) || strings.Contains(filename, "..") {
		http.NotFound(w, r)
		return
	}

	if minioClient.Client != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		reader, err := minioClient.Download(ctx, filename)
		if err == nil {
			defer reader.Close()
			w.Header().Set("Content-Type", getContentType(filename))
			w.Header().Set("Cache-Control", "public, max-age=31536000")
			io.Copy(w, reader)
			return
		}
		log.Printf("[product-docs] minio download failed, fallback to local: %v", err)
	}

	uploadDir := "uploads/product-docs"
	filePath := filepath.Join(uploadDir, filename)
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		writeJSON(w, 404, map[string]string{"error": "文件不存在"})
		return
	}
	http.ServeFile(w, r, filePath)
}

func getContentType(filename string) string {
	ext := filepath.Ext(filename)
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	default:
		return "application/octet-stream"
	}
}
