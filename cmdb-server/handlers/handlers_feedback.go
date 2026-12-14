package handlers

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	minioClient "cmdb-server/internal/minio"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// Feedback is one opinion/feedback record submitted from the platform topbar.
type Feedback struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	Type      string          `json:"type"`
	Content   string          `json:"content"`
	StartTime string          `json:"start_time"`
	Images    []FeedbackImage `json:"images"`
	Status    string          `json:"status"`
	CreatedBy string          `json:"created_by"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
}

// FeedbackTypes is the whitelist of opinion categories.
var FeedbackTypes = []string{"Bug", "功能优化", "功能缺陷", "新需求", "其他"}

// FeedbackImage describes one uploaded image attached to a feedback.
type FeedbackImage struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Key  string `json:"key"`
}

const (
	feedbackMaxImageSize = 10 * 1024 * 1024 // 10MB per image
	feedbackUploadDir    = "uploads/feedback"
)

// FeedbackAllowedExt is the set of accepted image extensions for feedback.
var FeedbackAllowedExt = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".bmp": true, ".webp": true,
}

// ---------------------------------------------------------------------------
// Table init & permission seeding
// ---------------------------------------------------------------------------

// InitFeedbackTable ensures the feedbacks table exists and the feedback
// permission codes are seeded. This is fully additive and never touches
// existing tables or permission rows owned by other features.
func InitFeedbackTable() error {
	if _, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS feedbacks (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			fb_type TEXT DEFAULT '其他',
			content TEXT NOT NULL DEFAULT '',
			start_time TEXT DEFAULT '',
			images JSONB DEFAULT '[]',
			status TEXT DEFAULT 'new',
			created_by TEXT DEFAULT 'system',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`); err != nil {
		return fmt.Errorf("create feedbacks: %w", err)
	}
	DB.Exec(`ALTER TABLE feedbacks ADD COLUMN IF NOT EXISTS fb_type TEXT DEFAULT '其他'`)
	DB.Exec(`CREATE INDEX IF NOT EXISTS idx_feedbacks_created_at ON feedbacks(created_at DESC)`)
	DB.Exec(`CREATE INDEX IF NOT EXISTS idx_feedbacks_status ON feedbacks(status)`)
	DB.Exec(`CREATE INDEX IF NOT EXISTS idx_feedbacks_type ON feedbacks(fb_type)`)

	// Seed the feedback permission codes so they can be assigned to roles.
	perms := []struct{ Code, Name, Description, ResourceType, Action string }{
		{"feedback:create", "提交意见反馈", "从顶栏提交意见反馈并发送到飞书", "feedback", "create"},
		{"feedback:read", "查看意见反馈", "查看意见反馈列表和详情", "feedback", "read"},
		{"feedback:update", "处理意见反馈", "标记意见反馈为处理中/已处理/已关闭", "feedback", "update"},
		{"feedback:delete", "删除意见反馈", "删除意见反馈记录", "feedback", "delete"},
	}
	for _, p := range perms {
		DB.Exec(`INSERT INTO permissions (id, code, name, description, resource_type, action, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (code) DO UPDATE SET name=EXCLUDED.name, description=EXCLUDED.description`,
			uuid.New().String(), p.Code, p.Name, p.Description, p.ResourceType, p.Action, time.Now().UTC().Format(time.RFC3339))
	}
	return nil
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

// CreateFeedback POST /api/feedback  (multipart/form-data)
func CreateFeedback(w http.ResponseWriter, r *http.Request) {
	// total budget covers several 10MB images
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		JsonError(w, "解析上传内容失败: "+err.Error(), 400)
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	content := strings.TrimSpace(r.FormValue("content"))
	startTime := normalizeFeedbackStartTime(r.FormValue("start_time"))
	fbType := normalizeFeedbackType(r.FormValue("type"))
	if title == "" {
		JsonError(w, "反馈标题不能为空", 400)
		return
	}
	if content == "" {
		JsonError(w, "反馈内容不能为空", 400)
		return
	}

	// Gather uploaded image files from the standard field names.
	files := collectFeedbackFiles(r)
	var images []FeedbackImage
	var payloads []feedbackImagePayload
	for _, mf := range files {
		payload, err := saveFeedbackImage(mf)
		if err != nil {
			JsonError(w, err.Error(), 400)
			return
		}
		if payload == nil {
			continue // empty file, skip
		}
		images = append(images, FeedbackImage{Name: payload.Name, URL: payload.URL, Key: payload.Key})
		payloads = append(payloads, *payload)
	}

	imagesJSON, _ := json.Marshal(images)
	if images == nil {
		imagesJSON = []byte("[]")
	}

	createdBy := GetUsername(r)
	if createdBy == "" {
		createdBy = "system"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	displayTime := time.Now().In(shanghaiLoc).Format("2006-01-02 15:04:05")
	id := uuid.New().String()
	if _, err := DB.Exec(
		`INSERT INTO feedbacks (id, title, fb_type, content, start_time, images, status, created_by, created_at, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6::jsonb,'new',$7,$8,$9)`,
		id, title, fbType, content, startTime, string(imagesJSON), createdBy, now, now); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// Send to Feishu asynchronously so the UI submit is fast and never blocked
	// by an external call. Failures are logged but do not roll back the record.
	go sendFeedbackToFeishu(id, title, fbType, content, startTime, createdBy, displayTime, payloads)

	JsonOK(w, map[string]interface{}{
		"id":      id,
		"images":  images,
		"message": "反馈提交成功",
	})
}

// ListFeedbacks GET /api/feedback?page=&per_page=&status=&keyword=&type=
func ListFeedbacks(w http.ResponseWriter, r *http.Request) {
	page, perPage := ParsePagination(r)
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	fbType := strings.TrimSpace(r.URL.Query().Get("type"))
	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
	if keyword == "" {
		keyword = strings.TrimSpace(r.URL.Query().Get("q"))
	}

	where := []string{"1=1"}
	args := []interface{}{}
	if status != "" && status != "all" {
		args = append(args, status)
		where = append(where, fmt.Sprintf("status=$%d", len(args)))
	}
	if fbType != "" && fbType != "all" {
		args = append(args, fbType)
		where = append(where, fmt.Sprintf("fb_type=$%d", len(args)))
	}
	if keyword != "" {
		args = append(args, "%"+keyword+"%")
		k := fmt.Sprintf("$%d", len(args))
		where = append(where, fmt.Sprintf("(title ILIKE %s OR content ILIKE %s OR created_by ILIKE %s)", k, k, k))
	}
	whereSQL := strings.Join(where, " AND ")

	var total int
	if err := DB.QueryRow(`SELECT COUNT(*) FROM feedbacks WHERE `+whereSQL, args...).Scan(&total); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	offset := (page - 1) * perPage
	args = append(args, perPage, offset)
	querySQL := `
		SELECT id, title, COALESCE(fb_type,''), content, COALESCE(start_time,''), COALESCE(images::text,'[]'),
		       COALESCE(status,''), COALESCE(created_by,'system'),
		       COALESCE(to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'),''),
		       COALESCE(to_char(updated_at, 'YYYY-MM-DD HH24:MI:SS'),'')
		FROM feedbacks WHERE ` + whereSQL + `
		ORDER BY created_at DESC
		LIMIT $` + fmt.Sprint(len(args)-1) + ` OFFSET $` + fmt.Sprint(len(args))

	rows, err := DB.Query(querySQL, args...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	items := []Feedback{}
	for rows.Next() {
		var f Feedback
		var imagesRaw string
		if err := rows.Scan(&f.ID, &f.Title, &f.Type, &f.Content, &f.StartTime, &imagesRaw, &f.Status, &f.CreatedBy, &f.CreatedAt, &f.UpdatedAt); err != nil {
			continue
		}
		_ = json.Unmarshal([]byte(imagesRaw), &f.Images)
		if f.Images == nil {
			f.Images = []FeedbackImage{}
		}
		items = append(items, f)
	}
	JsonPaginated(w, items, total, page, perPage)
}

// DeleteFeedback DELETE /api/feedback/{id}
func DeleteFeedback(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	// best-effort cleanup of stored images
	rows, err := DB.Query(`SELECT COALESCE(images::text,'[]') FROM feedbacks WHERE id=$1`, id)
	if err == nil {
		if rows.Next() {
			var imagesRaw string
			_ = rows.Scan(&imagesRaw)
			var imgs []FeedbackImage
			_ = json.Unmarshal([]byte(imagesRaw), &imgs)
			for _, img := range imgs {
				if img.Key != "" {
					_ = os.Remove(filepath.Join(feedbackUploadDir, filepath.Base(img.Key)))
				}
			}
		}
		rows.Close()
	}

	if _, err := DB.Exec(`DELETE FROM feedbacks WHERE id=$1`, id); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]string{"message": "已删除"})
}

// feedbackStatuses is the set of valid feedback workflow statuses.
var feedbackStatuses = map[string]bool{
	"new": true, "processing": true, "done": true, "closed": true,
}

// UpdateFeedbackStatus PATCH /api/feedback/{id}  body: {"status": "processing"}
func UpdateFeedbackStatus(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var body struct {
		Status *string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Status == nil {
		JsonError(w, "缺少 status 字段", 400)
		return
	}
	status := strings.TrimSpace(*body.Status)
	if !feedbackStatuses[status] {
		JsonError(w, "无效状态，仅支持 new/processing/done/closed", 400)
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := DB.Exec(`UPDATE feedbacks SET status=$1, updated_at=$2 WHERE id=$3`, status, now, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		JsonError(w, "反馈不存在", 404)
		return
	}
	JsonOK(w, map[string]string{"message": "状态已更新", "status": status})
}

// ServeFeedbackImage GET /api/feedback/uploads/{filename}
func ServeFeedbackImage(w http.ResponseWriter, r *http.Request) {
	filename := filepath.Base(mux.Vars(r)["filename"]) // prevent path traversal
	if minioClient.Client != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if reader, err := minioClient.Download(ctx, "feedback/"+filename); err == nil {
			defer reader.Close()
			w.Header().Set("Content-Type", feedbackContentType(filename))
			w.Header().Set("Cache-Control", "public, max-age=31536000")
			io.Copy(w, reader)
			return
		}
	}
	data, err := os.ReadFile(filepath.Join(feedbackUploadDir, filename))
	if err != nil {
		JsonError(w, "文件不存在", 404)
		return
	}
	w.Header().Set("Content-Type", feedbackContentType(filename))
	w.Header().Set("Cache-Control", "public, max-age=31536000")
	w.Write(data)
}

// RegisterFeedbackRoutes wires the feedback endpoints into the router.
func RegisterFeedbackRoutes(r *mux.Router) {
	// 反馈附件与反馈列表权限一致：无 feedback:read 的用户即便知道文件名也不得访问
	r.HandleFunc("/feedback/uploads/{filename}", WithPermission(ServeFeedbackImage, "feedback:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/feedback/test-send", WithPermission(TestFeedbackSend, "feedback:create")).Methods("POST", "OPTIONS")
	r.HandleFunc("/feedback", WithPermission(ListFeedbacks, "feedback:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/feedback", WithPermission(CreateFeedback, "feedback:create")).Methods("POST", "OPTIONS")
	r.HandleFunc("/feedback/{id}", WithPermission(UpdateFeedbackStatus, "feedback:update")).Methods("PATCH", "OPTIONS")
	r.HandleFunc("/feedback/{id}", WithPermission(DeleteFeedback, "feedback:delete")).Methods("DELETE", "OPTIONS")
}

// TestFeedbackSend POST /api/feedback/test-send
// Synchronously sends a test card to Feishu and returns the raw code/msg so
// configuration problems (permission / availability scope / id type) surface
// immediately instead of only in the async send logs.
func TestFeedbackSend(w http.ResponseWriter, r *http.Request) {
	cfg := getFeishuConfig()

	var body struct {
		ReceiveIDType string `json:"receive_id_type"`
		ReceiveID     string `json:"receive_id"`
		Text          string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body) // body is optional

	receiveType := firstNonEmpty([]string{strings.TrimSpace(body.ReceiveIDType), strings.TrimSpace(cfg.ReceiveIDType), "chat_id"})
	receiveID := firstNonEmpty([]string{strings.TrimSpace(body.ReceiveID), strings.TrimSpace(cfg.ReceiveID)})

	resp := map[string]interface{}{
		"app_id_configured":     cfg.AppID != "",
		"app_secret_configured": cfg.AppSecret != "",
		"receive_id_type":       receiveType,
		"receive_id":            receiveID,
	}

	if cfg.AppID == "" || cfg.AppSecret == "" {
		resp["success"] = false
		resp["error"] = "飞书 app_id/app_secret 未配置（检查 local_config.yaml FEISHU 段并重启后端）"
		JsonOK(w, resp)
		return
	}
	if receiveID == "" {
		resp["success"] = false
		resp["error"] = "receive_id 为空：请在 local_config.yaml FEISHU.receive_id 填写，或在请求体传入 {\"receive_id\":\"...\",\"receive_id_type\":\"...\"}"
		JsonOK(w, resp)
		return
	}

	text := strings.TrimSpace(body.Text)
	if text == "" {
		text = "这是一条测试消息，收到即表示 CMDB 意见反馈的飞书发送配置正确。"
	}
	card, err := buildTestCard(text)
	if err != nil {
		resp["success"] = false
		resp["error"] = "构造卡片失败: " + err.Error()
		JsonOK(w, resp)
		return
	}

	results := []map[string]interface{}{}
	okCount := 0
	for _, rid := range strings.Split(receiveID, ",") {
		rid = strings.TrimSpace(rid)
		if rid == "" {
			continue
		}
		res := feishuSendCardDebug(receiveType, rid, card)
		results = append(results, res)
		if b, _ := res["success"].(bool); b {
			okCount++
		}
	}
	resp["results"] = results
	resp["success"] = okCount > 0
	JsonOK(w, resp)
}

// ---------------------------------------------------------------------------
// Upload helpers
// ---------------------------------------------------------------------------

type feedbackImagePayload struct {
	Name    string
	Key     string
	URL     string
	Content []byte
}

func collectFeedbackFiles(r *http.Request) []*multipart.FileHeader {
	var out []*multipart.FileHeader
	seen := map[string]bool{}
	for _, field := range []string{"images", "image", "files", "file"} {
		if r.MultipartForm != nil && r.MultipartForm.File != nil {
			for _, hdr := range r.MultipartForm.File[field] {
				sig := hdr.Filename + "/" + fmt.Sprint(hdr.Size)
				if seen[sig] {
					continue
				}
				seen[sig] = true
				out = append(out, hdr)
			}
		}
	}
	return out
}

func saveFeedbackImage(mf *multipart.FileHeader) (*feedbackImagePayload, error) {
	ext := strings.ToLower(filepath.Ext(mf.Filename))
	if !FeedbackAllowedExt[ext] {
		return nil, fmt.Errorf("仅支持上传图片文件(jpg/png/gif/bmp/webp): %s", mf.Filename)
	}
	if mf.Size <= 0 {
		return nil, fmt.Errorf("图片文件不能为空: %s", mf.Filename)
	}
	if mf.Size > feedbackMaxImageSize {
		return nil, fmt.Errorf("图片文件不能超过10MB: %s", mf.Filename)
	}

	src, err := mf.Open()
	if err != nil {
		return nil, fmt.Errorf("读取图片失败: %s", mf.Filename)
	}
	defer src.Close()
	content, err := io.ReadAll(src)
	if err != nil {
		return nil, fmt.Errorf("读取图片失败: %s", mf.Filename)
	}

	if err := os.MkdirAll(feedbackUploadDir, 0755); err != nil {
		return nil, fmt.Errorf("创建上传目录失败: %w", err)
	}
	key := fmt.Sprintf("%d_%s%s", time.Now().UnixMilli(), randomHex(6), ext)
	localPath := filepath.Join(feedbackUploadDir, key)
	if err := os.WriteFile(localPath, content, 0644); err != nil {
		return nil, fmt.Errorf("保存图片失败: %w", err)
	}

	url := "/api/feedback/uploads/" + key
	if minioClient.Client != nil {
		go func(k string, b []byte, e string) {
			defer RecoverAsync("feedback-minio-upload")
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := minioClient.Upload(ctx, "feedback/"+k, bytes.NewReader(b), int64(len(b)), feedbackContentType(e)); err != nil {
				log.Printf("[feedback] minio upload failed: %v", err)
			}
		}(key, content, ext)
		url = fmt.Sprintf("http://%s/%s/feedback/%s", minioClient.Endpoint, minioClient.Bucket, key)
	}

	return &feedbackImagePayload{Name: mf.Filename, Key: key, URL: url, Content: content}, nil
}

func feedbackContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

// normalizeFeedbackType validates the opinion type against the whitelist and
// falls back to "其他" when empty or unknown.
func normalizeFeedbackType(v string) string {
	v = strings.TrimSpace(v)
	for _, t := range FeedbackTypes {
		if v == t {
			return v
		}
	}
	return "其他"
}

// normalizeFeedbackStartTime cleans the user-supplied start time. It defaults
// to the current time (Beijing) when the field is empty or unparseable, so an
// untouched "开始时间" is always stored as a sensible default instead of blank.
func normalizeFeedbackStartTime(v string) string {
	def := time.Now().In(shanghaiLoc).Format("2006-01-02 15:04")
	v = strings.TrimSpace(v)
	if v == "" {
		return def
	}
	s := strings.Replace(v, "T", " ", 1)
	if i := strings.Index(s, "+"); i > 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	layouts := []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Year() < 1970 || t.Year() > 2999 {
				return def
			}
			if layout == "2006-01-02" {
				return t.Format("2006-01-02 00:00")
			}
			return t.Format("2006-01-02 15:04")
		}
	}
	return def
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
