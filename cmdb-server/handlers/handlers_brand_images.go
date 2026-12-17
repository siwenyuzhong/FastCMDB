package handlers

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

// 品牌图片上传目录（相对 cmdb-server 工作目录），对外通过
// GET /api/brand-images/files/{filename} 访问。该读取接口刻意免鉴权：
// 品牌 Logo / 站点图标要在登录页（未登录状态）即可显示。
// BrandImageDir 是品牌图片的持久化目录。默认取进程工作目录下的
// uploads/brand-images；main.go 启动时会把它锚定到 local_config.yaml 所在目录，
// 避免从不同工作目录启动服务时上传目录漂移、导致已上传图片 404。
var BrandImageDir = "uploads/brand-images"

// legacyBrandImageDir 是旧版本固定使用的相对目录，仅作为读取兜底。
const legacyBrandImageDir = "uploads/brand-images"

// SetBrandImageDir 设置品牌图片持久化目录（由 main.go 在加载配置后调用）。
func SetBrandImageDir(dir string) {
	if strings.TrimSpace(dir) != "" {
		BrandImageDir = dir
	}
}

// 品牌图片允许的后缀（与前端 getBrandLogo 的图片识别保持一致）。
var brandImageAllowedExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".svg": true, ".ico": true, ".webp": true, ".bmp": true,
}

// @Summary      上传品牌图片
// @Description  上传登录页品牌 Logo / 站点图标 / AI 头像图片，返回可直接填入配置的 URL
// @Tags         系统配置
// @Accept       multipart/form-data
// @Produce      json
// @Param        file  formData  file  true  "图片文件"
// @Success      200   {object}  map[string]string
// @Failure      400   {object}  map[string]string
// @Router       /brand-images/upload [post]
func UploadBrandImage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		writeJSON(w, 400, map[string]string{"error": "上传文件过大或格式错误（最大 10MB）"})
		return
	}
	file, handler, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "上传文件失败"})
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(handler.Filename))
	if !brandImageAllowedExt[ext] {
		writeJSON(w, 400, map[string]string{"error": "仅支持 png/jpg/jpeg/gif/svg/ico/webp/bmp 图片"})
		return
	}

	if err := os.MkdirAll(BrandImageDir, 0755); err != nil {
		writeJSON(w, 500, map[string]string{"error": "创建上传目录失败"})
		return
	}
	// 文件名只用时间戳 + 随机串 + 已校验的后缀，丢弃用户提供的原始文件名，避免路径穿越。
	filename := fmt.Sprintf("%d-%d%s", time.Now().UnixMilli(), time.Now().UnixNano()%100000, ext)
	dst, err := os.Create(filepath.Join(BrandImageDir, filename))
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "保存文件失败"})
		return
	}
	defer dst.Close()
	if _, err := io.Copy(dst, io.LimitReader(file, 10<<20)); err != nil {
		log.Printf("[brand-images] write failed: %v", err)
		writeJSON(w, 500, map[string]string{"error": "写入文件失败"})
		return
	}

	writeJSON(w, 200, map[string]string{
		"url":      "/api/brand-images/files/" + filename,
		"filename": filename,
	})
}

// @Summary      获取品牌图片
// @Description  根据文件名返回已上传的品牌图片（免鉴权，供登录页展示）
// @Tags         系统配置
// @Param        filename  path  string  true  "文件名"
// @Success      200  {file}  binary
// @Failure      404  {object}  map[string]string
// @Router       /brand-images/files/{filename} [get]
func ServeBrandImage(w http.ResponseWriter, r *http.Request) {
	filename := mux.Vars(r)["filename"]
	// 只接受简单文件名，杜绝 ../ 穿越。
	if filename == "" || filename != filepath.Base(filename) || strings.Contains(filename, "..") {
		http.NotFound(w, r)
		return
	}
	filePath := filepath.Join(BrandImageDir, filename)
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000")
	http.ServeFile(w, r, filePath)
}
