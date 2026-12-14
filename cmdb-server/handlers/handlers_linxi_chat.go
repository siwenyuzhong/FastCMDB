package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

func execWithRetry(ctx context.Context, maxRetries int, fn func() error) error {
	var lastErr error
	for i := 0; i < maxRetries; i++ {
		if err := fn(); err != nil {
			lastErr = err
			log.Printf("[RETRY] 操作失败 (尝试 %d/%d): %v", i+1, maxRetries, err)
			time.Sleep(time.Duration(i+1) * 100 * time.Millisecond)
			continue
		}
		return nil
	}
	return lastErr
}

type LinxiSession struct {
	ID        string `json:"id"`
	UserID    string `json:"user_id"`
	Title     string `json:"title"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type LinxiMessage struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	UserID    string `json:"user_id"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	Thought   string `json:"thought"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
}

// @Summary      获取CMDB助手会话列表
// @Description  获取当前用户的所有CMDB助手会话列表
// @Tags         CMDB助手
// @Produce      json
// @Param        page     query  int  false  "Page number (default 1)"
// @Param        per_page query  int  false  "Items per page (default 20, max 200)"
// @Success      200  {object}  PaginatedResponse
// @Failure      500  {object}  map[string]string
// @Router       /linxi-chat/sessions [get]
func ListLinxiSessions(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	page, perPage := ParsePagination(r)
	var total int
	err := DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM linxi_chat_sessions WHERE user_id=$1`, userID).Scan(&total)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, user_id, title, created_at, updated_at FROM linxi_chat_sessions WHERE user_id=$1 ORDER BY updated_at DESC LIMIT $2 OFFSET $3`, userID, perPage, (page-1)*perPage)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var result []LinxiSession
	for rows.Next() {
		var s LinxiSession
		if err := rows.Scan(&s.ID, &s.UserID, &s.Title, &s.CreatedAt, &s.UpdatedAt); err != nil {
			continue
		}
		result = append(result, s)
	}
	if result == nil {
		result = []LinxiSession{}
	}
	JsonPaginated(w, result, total, page, perPage)
}

// @Summary      创建CMDB助手会话
// @Description  创建新的CMDB助手会话，可附带初始消息
// @Tags         CMDB助手
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Session payload (title, messages)"
// @Success      200   {object}  LinxiSession
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /linxi-chat/sessions [post]
func CreateLinxiSession(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		Title    string            `json:"title"`
		Messages []json.RawMessage `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Title == "" {
		body.Title = "新会话"
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	if err := execWithRetry(r.Context(), 3, func() error {
		_, err := DB.ExecContext(r.Context(),
			`INSERT INTO linxi_chat_sessions (id, user_id, title, created_at, updated_at) VALUES ($1,$2,$3,$4,$5)`,
			id, userID, body.Title, now, now)
		return err
	}); err != nil {
		log.Printf("[ERROR] 创建会话失败 user=%s id=%s title=%s: %v", userID, id, body.Title, err)
		JsonError(w, err.Error(), 500)
		return
	}

	for _, msgRaw := range body.Messages {
		var msg struct {
			ID      string  `json:"id"`
			Role    string  `json:"role"`
			Content *string `json:"content"`
			Thought *string `json:"thought"`
		}
		if err := json.Unmarshal(msgRaw, &msg); err != nil || msg.Role == "" {
			continue
		}
		content := ""
		if msg.Content != nil {
			content = *msg.Content
		}
		thought := ""
		if msg.Thought != nil {
			thought = *msg.Thought
		}
		msgID := msg.ID
		if msgID == "" {
			msgID = uuid.New().String()
		}
		if err := execWithRetry(r.Context(), 3, func() error {
			_, err := DB.ExecContext(r.Context(),
				`INSERT INTO linxi_chat_messages (id, session_id, user_id, role, content, thought, status, created_at)
				VALUES ($1,$2,$3,$4,$5,$6,'done',$7)`,
				msgID, id, userID, msg.Role, content, thought, now)
			return err
		}); err != nil {
			log.Printf("[ERROR] 保存初始消息失败 session=%s msgID=%s role=%s: %v", id, msgID, msg.Role, err)
		}
	}
	JsonOK(w, LinxiSession{ID: id, UserID: userID, Title: body.Title, CreatedAt: now, UpdatedAt: now})
}

// @Summary      更新CMDB助手会话
// @Description  更新CMDB助手会话标题
// @Tags         CMDB助手
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Session ID"
// @Param        body  body      object  true  "Fields to update (title)"
// @Success      200   {object}  LinxiSession
// @Failure      500   {object}  map[string]string
// @Router       /linxi-chat/sessions/{id} [put]
func UpdateLinxiSession(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	var body struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`UPDATE linxi_chat_sessions SET title=$1, updated_at=$2 WHERE id=$3 AND user_id=$4`,
		body.Title, now, id, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	var s LinxiSession
	if err := DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, title, created_at, updated_at FROM linxi_chat_sessions WHERE id=$1 AND user_id=$2`, id, userID).
		Scan(&s.ID, &s.UserID, &s.Title, &s.CreatedAt, &s.UpdatedAt); err != nil {
		JsonError(w, "session not found", 404)
		return
	}
	JsonOK(w, s)
}

// @Summary      删除CMDB助手会话
// @Description  根据ID删除CMDB助手会话
// @Tags         CMDB助手
// @Produce      json
// @Param        id   path      string  true  "Session ID"
// @Success      200  {object}  map[string]bool
// @Failure      500  {object}  map[string]string
// @Router       /linxi-chat/sessions/{id} [delete]
func DeleteLinxiSession(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	_, err := DB.ExecContext(r.Context(),
		`DELETE FROM linxi_chat_sessions WHERE id=$1 AND user_id=$2`, id, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]bool{"success": true})
}

// @Summary      获取CMDB助手消息列表
// @Description  获取CMDB助手会话中的所有消息
// @Tags         CMDB助手
// @Produce      json
// @Param        id       path    string  true  "Session ID"
// @Param        page     query   int     false  "Page number (default 1)"
// @Param        per_page query   int     false  "Items per page (default 20, max 200)"
// @Success      200  {object}  PaginatedResponse
// @Failure      500  {object}  map[string]string
// @Router       /linxi-chat/sessions/{id}/messages [get]
func ListLinxiMessages(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	sessionID := mux.Vars(r)["id"]
	page, perPage := ParsePagination(r)
	var total int
	err := DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM linxi_chat_messages WHERE session_id=$1 AND user_id=$2`, sessionID, userID).Scan(&total)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, session_id, user_id, role, content, thought, status, created_at
		FROM linxi_chat_messages
		WHERE session_id=$1 AND user_id=$2
		ORDER BY created_at ASC LIMIT $3 OFFSET $4`, sessionID, userID, perPage, (page-1)*perPage)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var result []LinxiMessage
	for rows.Next() {
		var m LinxiMessage
		if err := rows.Scan(&m.ID, &m.SessionID, &m.UserID, &m.Role, &m.Content, &m.Thought, &m.Status, &m.CreatedAt); err != nil {
			continue
		}
		result = append(result, m)
	}
	if result == nil {
		result = []LinxiMessage{}
	}
	JsonPaginated(w, result, total, page, perPage)
}

// @Summary      添加CMDB助手消息
// @Description  向CMDB助手会话添加新消息
// @Tags         CMDB助手
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Session ID"
// @Param        body  body      object  true  "Message payload (role, content, thought)"
// @Success      200   {object}  LinxiMessage
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /linxi-chat/sessions/{id}/messages [post]
func CreateLinxiMessage(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	sessionID := mux.Vars(r)["id"]
	var body struct {
		ID      string  `json:"id"`
		Role    string  `json:"role"`
		Content *string `json:"content"`
		Thought *string `json:"thought"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Role == "" {
		JsonError(w, "role required", 400)
		return
	}
	content := ""
	if body.Content != nil {
		content = *body.Content
	}
	thought := ""
	if body.Thought != nil {
		thought = *body.Thought
	}
	now := time.Now().UTC().Format(time.RFC3339)
	msgID := body.ID
	if msgID == "" {
		msgID = uuid.New().String()
	}
	if err := execWithRetry(r.Context(), 3, func() error {
		_, err := DB.ExecContext(r.Context(),
			`INSERT INTO linxi_chat_messages (id, session_id, user_id, role, content, thought, status, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,'done',$7)`,
			msgID, sessionID, userID, body.Role, content, thought, now)
		return err
	}); err != nil {
		log.Printf("[ERROR] 保存消息失败 session=%s msgID=%s role=%s: %v", sessionID, msgID, body.Role, err)
		JsonError(w, err.Error(), 500)
		return
	}
	if err := execWithRetry(r.Context(), 3, func() error {
		_, err := DB.ExecContext(r.Context(),
			`UPDATE linxi_chat_sessions SET updated_at=$1 WHERE id=$2 AND user_id=$3`, now, sessionID, userID)
		return err
	}); err != nil {
		log.Printf("[ERROR] 更新会话时间失败 session=%s: %v", sessionID, err)
	}
	JsonOK(w, LinxiMessage{
		ID: msgID, SessionID: sessionID, UserID: userID,
		Role: body.Role, Content: content, Thought: thought,
		Status: "done", CreatedAt: now,
	})
}

// @Summary      更新CMDB助手消息
// @Description  更新消息的内容、思考过程和/或状态
// @Tags         CMDB助手
// @Accept       json
// @Produce      json
// @Param        id     path  string  true  "Session ID"
// @Param        msgId  path  string  true  "Message ID"
// @Param        body   body  object  true  "Fields to update (content, thought, status)"
// @Success      200   {object}  LinxiMessage
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /linxi-chat/sessions/{id}/messages/{msgId} [put]
func UpdateLinxiMessage(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	sessionID := mux.Vars(r)["id"]
	msgID := mux.Vars(r)["msgId"]
	var body struct {
		Content *string `json:"content"`
		Thought *string `json:"thought"`
		Status  *string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	var sets []string
	var args []any
	n := 1
	if body.Content != nil {
		sets = append(sets, "content=$"+fmt.Sprintf("%d", n))
		args = append(args, *body.Content)
		n++
	}
	if body.Thought != nil {
		sets = append(sets, "thought=$"+fmt.Sprintf("%d", n))
		args = append(args, *body.Thought)
		n++
	}
	if body.Status != nil {
		sets = append(sets, "status=$"+fmt.Sprintf("%d", n))
		args = append(args, *body.Status)
		n++
	}
	if len(sets) == 0 {
		JsonError(w, "no fields", 400)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	args = append(args, msgID, sessionID, userID)
	q := `UPDATE linxi_chat_messages SET `
	for i, s := range sets {
		if i > 0 {
			q += ", "
		}
		q += s
	}
	q += ` WHERE id=$` + fmt.Sprintf("%d", n) + ` AND session_id=$` + fmt.Sprintf("%d", n+1) + ` AND user_id=$` + fmt.Sprintf("%d", n+2)
	if err := execWithRetry(r.Context(), 3, func() error {
		_, err := DB.ExecContext(r.Context(), q, args...)
		return err
	}); err != nil {
		log.Printf("[ERROR] 更新消息失败 session=%s msgID=%s: %v", sessionID, msgID, err)
		JsonError(w, err.Error(), 500)
		return
	}
	if _, err := DB.ExecContext(r.Context(),
		`UPDATE linxi_chat_sessions SET updated_at=$1 WHERE id=$2 AND user_id=$3`, now, sessionID, userID); err != nil {
		log.Printf("[ERROR] 更新会话时间失败 session=%s: %v", sessionID, err)
	}
	var m LinxiMessage
	if err := DB.QueryRowContext(r.Context(),
		`SELECT id, session_id, user_id, role, content, thought, status, created_at FROM linxi_chat_messages WHERE id=$1`, msgID).
		Scan(&m.ID, &m.SessionID, &m.UserID, &m.Role, &m.Content, &m.Thought, &m.Status, &m.CreatedAt); err != nil {
		log.Printf("[ERROR] 查询消息失败 msgID=%s: %v", msgID, err)
		JsonError(w, "message not found", 404)
		return
	}
	JsonOK(w, m)
}
