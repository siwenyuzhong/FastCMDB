package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type InternalMessage struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Status    string `json:"status"`
	FontColor string `json:"font_color"`
	CreatedBy string `json:"created_by"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// InitInternalMessagesTable ensures the internal_messages table exists in CMDB database.
func InitInternalMessagesTable() error {
	_, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS internal_messages (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			content TEXT NOT NULL,
			status TEXT DEFAULT 'active',
			created_by TEXT DEFAULT 'system',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create internal_messages: %w", err)
	}
	DB.Exec(`CREATE INDEX IF NOT EXISTS idx_internal_messages_status ON internal_messages(status)`)
	DB.Exec(`ALTER TABLE internal_messages ADD COLUMN IF NOT EXISTS font_color TEXT DEFAULT ''`)
	return nil
}

// ListInternalMessages GET /api/internal-messages
func ListInternalMessages(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`
		SELECT id, title, content, status, COALESCE(font_color,''), COALESCE(created_by,'system'),
		       COALESCE(to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
		       COALESCE(to_char(updated_at, 'YYYY-MM-DD HH24:MI:SS'), '')
		FROM internal_messages ORDER BY created_at DESC`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []InternalMessage
	for rows.Next() {
		var m InternalMessage
		if err := rows.Scan(&m.ID, &m.Title, &m.Content, &m.Status, &m.FontColor, &m.CreatedBy, &m.CreatedAt, &m.UpdatedAt); err != nil {
			continue
		}
		items = append(items, m)
	}
	if items == nil {
		items = []InternalMessage{}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}

// ListActiveInternalMessages GET /api/internal-messages/active
func ListActiveInternalMessages(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`
		SELECT id, title, content, status, COALESCE(font_color,''), COALESCE(created_by,'system'),
		       COALESCE(to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
		       COALESCE(to_char(updated_at, 'YYYY-MM-DD HH24:MI:SS'), '')
		FROM internal_messages WHERE status='active' ORDER BY created_at DESC`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []InternalMessage
	for rows.Next() {
		var m InternalMessage
		if err := rows.Scan(&m.ID, &m.Title, &m.Content, &m.Status, &m.FontColor, &m.CreatedBy, &m.CreatedAt, &m.UpdatedAt); err != nil {
			continue
		}
		items = append(items, m)
	}
	if items == nil {
		items = []InternalMessage{}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}

// InsertInternalMessageDirectly creates an active internal message record directly in DB.
func InsertInternalMessageDirectly(title, content, fontColor, createdBy string) (string, error) {
	if createdBy == "" {
		createdBy = "system"
	}
	if fontColor == "" {
		fontColor = "#ef4444"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	id := uuid.New().String()
	_, err := DB.Exec(
		`INSERT INTO internal_messages (id, title, content, font_color, status, created_by, created_at, updated_at) VALUES ($1,$2,$3,$4,'active',$5,$6,$7)`,
		id, title, content, fontColor, createdBy, now, now)
	if err != nil {
		return "", fmt.Errorf("insert internal message: %w", err)
	}
	return id, nil
}

// CreateInternalMessage POST /api/internal-messages
func CreateInternalMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title     string `json:"title"`
		Content   string `json:"content"`
		FontColor string `json:"font_color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Title == "" || body.Content == "" {
		JsonError(w, "标题和内容必填", 400)
		return
	}

	createdBy := GetUsername(r)
	if createdBy == "" {
		createdBy = "system"
	}

	now := time.Now().UTC().Format(time.RFC3339)
	id := uuid.New().String()
	_, err := DB.Exec(
		`INSERT INTO internal_messages (id, title, content, font_color, status, created_by, created_at, updated_at) VALUES ($1,$2,$3,$4,'active',$5,$6,$7)`,
		id, body.Title, body.Content, body.FontColor, createdBy, now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]interface{}{"id": id, "message": "创建成功"})
}

// UpdateInternalMessage PUT /api/internal-messages/{id}
func UpdateInternalMessage(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var body struct {
		Title     *string `json:"title"`
		Content   *string `json:"content"`
		Status    *string `json:"status"`
		FontColor *string `json:"font_color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if body.Title != nil {
		DB.Exec(`UPDATE internal_messages SET title=$1, updated_at=$2 WHERE id=$3`, *body.Title, now, id)
	}
	if body.Content != nil {
		DB.Exec(`UPDATE internal_messages SET content=$1, updated_at=$2 WHERE id=$3`, *body.Content, now, id)
	}
	if body.Status != nil {
		DB.Exec(`UPDATE internal_messages SET status=$1, updated_at=$2 WHERE id=$3`, *body.Status, now, id)
	}
	if body.FontColor != nil {
		DB.Exec(`UPDATE internal_messages SET font_color=$1, updated_at=$2 WHERE id=$3`, *body.FontColor, now, id)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]string{"message": "更新成功"})
}

// DeleteInternalMessage DELETE /api/internal-messages/{id}
func DeleteInternalMessage(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := DB.Exec(`DELETE FROM internal_messages WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]string{"message": "已删除"})
}

// RegisterInternalMessageRoutes registers all internal message routes into the mux router.
func RegisterInternalMessageRoutes(r *mux.Router) {
	r.HandleFunc("/internal-messages/active", WithPermission(ListActiveInternalMessages, "internal-message:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/internal-messages", WithPermission(ListInternalMessages, "internal-message:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/internal-messages", WithPermission(CreateInternalMessage, "internal-message:create")).Methods("POST", "OPTIONS")
	r.HandleFunc("/internal-messages/{id}", WithPermission(UpdateInternalMessage, "internal-message:update")).Methods("PUT", "OPTIONS")
	r.HandleFunc("/internal-messages/{id}", WithPermission(DeleteInternalMessage, "internal-message:delete")).Methods("DELETE", "OPTIONS")
}
