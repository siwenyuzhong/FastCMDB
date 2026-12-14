package handlers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// ---------------------------------------------------------------------------
// 迁移自 assistant-server : 对话助手（数据查询 / 影响分析）
//
// 配置项（由 cmdb-server main 注入）：
//   - ThinkModel      THINK_MODEL
//   - SummarizeModel  SUMMARIZE_MODEL
//   - 自调地址        统一走 SelfAPIBase()（由 local_config.yaml SERVER.port 推导，见 selfapi.go）
// ---------------------------------------------------------------------------

var ThinkModel AIModelConfig
var SummarizeModel AIModelConfig

var llmTransport = &http.Transport{
	MaxIdleConns:        100,
	MaxIdleConnsPerHost: 20,
	IdleConnTimeout:     90 * time.Second,
	DisableCompression:  true,
}

func retryLLM(maxAttempts int, timeout time.Duration, fn func() error) error {
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(500*attempt) * time.Millisecond
			jitter := time.Duration(rand.Intn(500)) * time.Millisecond
			time.Sleep(backoff + jitter)
		}
		lastErr = fn()
		if lastErr == nil {
			return nil
		}
		errStr := lastErr.Error()
		if isRetryableLLM(errStr) {
			log.Printf("[llm] retry attempt %d/%d after error: %v", attempt+1, maxAttempts, lastErr)
			continue
		}
		return lastErr
	}
	return fmt.Errorf("LLM call failed after %d attempts: %w", maxAttempts, lastErr)
}

func isRetryableLLM(err string) bool {
	retryable := []string{
		"connection reset by peer",
		"connection refused",
		"broken pipe",
		"timeout",
		"Temporary failure",
		"no such host",
		"could not connect",
		"dial tcp",
		"server closed",
		"bad connection",
		"500",
		"502",
		"503",
		"504",
		"429",
	}
	for _, s := range retryable {
		if strings.Contains(err, s) {
			return true
		}
	}
	return false
}

// InitAssistantTables 初始化对话助手的相关数据表（幂等）
func InitAssistantTables() error {
	tables := []string{
		`CREATE TABLE IF NOT EXISTS assistant_sessions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			title TEXT DEFAULT '新对话',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS assistant_messages (
			id TEXT PRIMARY KEY,
			session_id TEXT NOT NULL REFERENCES assistant_sessions(id) ON DELETE CASCADE,
			user_id TEXT NOT NULL,
			role TEXT NOT NULL,
			content TEXT DEFAULT '',
			thought TEXT DEFAULT '',
			sql_query TEXT DEFAULT '',
			result TEXT DEFAULT '',
			impact_links TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			seq BIGSERIAL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_assistant_messages_session ON assistant_messages(session_id, created_at ASC)`,
		`ALTER TABLE assistant_messages ADD COLUMN IF NOT EXISTS seq BIGSERIAL`,
		`ALTER TABLE assistant_messages ADD COLUMN IF NOT EXISTS impact_links TEXT DEFAULT ''`,
		`ALTER TABLE assistant_messages ADD COLUMN IF NOT EXISTS action_data TEXT DEFAULT ''`,
		`ALTER TABLE assistant_sessions ADD COLUMN IF NOT EXISTS mode TEXT DEFAULT ''`,
	}
	for _, ddl := range tables {
		if _, err := DB.Exec(ddl); err != nil {
			return fmt.Errorf("init assistant table: %w", err)
		}
	}

	// 迁移：把旧的已执行操作内容格式化为 markdown JSON 代码块
	rows, err := DB.Query(`SELECT id, content FROM assistant_messages WHERE action_data LIKE '%"executed"%' AND content != ''`)
	if err == nil {
		var toUpdate []struct{ id, content string }
		for rows.Next() {
			var id, content string
			if err := rows.Scan(&id, &content); err == nil {
				toUpdate = append(toUpdate, struct{ id, content string }{id, content})
			}
		}
		rows.Close()
		for _, u := range toUpdate {
			if strings.Contains(u.content, "```json") {
				continue
			}
			trimmed := strings.TrimSpace(u.content)
			if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
				var prettyBuf bytes.Buffer
				if err := json.Indent(&prettyBuf, []byte(trimmed), "", "  "); err == nil {
					newContent := "✅ 操作执行成功\n\n```json\n" + prettyBuf.String() + "\n```"
					DB.Exec(`UPDATE assistant_messages SET content=$1 WHERE id=$2`, newContent, u.id)
				}
			} else if strings.HasPrefix(trimmed, "✅") {
				parts := strings.SplitN(trimmed, "\n", 2)
				if len(parts) == 2 {
					jsonPart := strings.TrimSpace(parts[1])
					if strings.HasPrefix(jsonPart, "{") || strings.HasPrefix(jsonPart, "[") {
						var prettyBuf bytes.Buffer
						if err := json.Indent(&prettyBuf, []byte(jsonPart), "", "  "); err == nil {
							newContent := parts[0] + "\n\n```json\n" + prettyBuf.String() + "\n```"
							DB.Exec(`UPDATE assistant_messages SET content=$1 WHERE id=$2`, newContent, u.id)
						}
					}
				}
			}
		}
	}

	return nil
}

// ---------- Session Handlers ----------

// @Summary      列出AI助手会话
// @Description  获取当前用户的AI助手会话列表，支持分页
// @Tags         AI助手
// @Produce      json
// @Param        page     query  int  false  "页码，默认1"
// @Param        per_page query  int  false  "每页数量，默认10，最大100"
// @Success      200  {object}  map[string]any  "items, total, page, per_page"
// @Failure      500  {object}  map[string]string
// @Router       /assistant/sessions [get]
func ListAssistantSessions(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)

	page := 1
	perPage := 10
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	if pp, err := strconv.Atoi(r.URL.Query().Get("per_page")); err == nil && pp > 0 && pp <= 100 {
		perPage = pp
	}

	var total int
	DB.QueryRow(`SELECT COUNT(*) FROM assistant_sessions WHERE user_id=$1`, userID).Scan(&total)

	offset := (page - 1) * perPage
	rows, err := DB.Query(
		`SELECT id, title, mode, created_at, updated_at FROM assistant_sessions WHERE user_id=$1 ORDER BY updated_at DESC LIMIT $2 OFFSET $3`,
		userID, perPage, offset)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	type Session struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		Mode      string `json:"mode"`
		CreatedAt string `json:"created_at"`
		UpdatedAt string `json:"updated_at"`
	}
	var sessions []Session
	for rows.Next() {
		var s Session
		if err := rows.Scan(&s.ID, &s.Title, &s.Mode, &s.CreatedAt, &s.UpdatedAt); err != nil {
			continue
		}
		sessions = append(sessions, s)
	}
	if sessions == nil {
		sessions = []Session{}
	}
	JsonOK(w, map[string]any{
		"items":    sessions,
		"total":    total,
		"page":     page,
		"per_page": perPage,
	})
}

// @Summary      创建AI助手会话
// @Description  创建一个新的AI助手对话会话
// @Tags         AI助手
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "会话信息，包含title和mode"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Router       /assistant/sessions [post]
func CreateAssistantSession(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		Title string `json:"title"`
		Mode  string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Title == "" {
		body.Title = "新对话"
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.Exec(
		`INSERT INTO assistant_sessions (id, user_id, title, mode, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6)`,
		id, userID, body.Title, body.Mode, now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{
		"id": id, "title": body.Title, "mode": body.Mode, "created_at": now, "updated_at": now,
	})
}

// @Summary      删除指定AI助手会话
// @Description  根据ID删除单个AI助手会话
// @Tags         AI助手
// @Produce      json
// @Param        id  path  string  true  "会话ID"
// @Success      200  {object}  map[string]bool
// @Failure      500  {object}  map[string]string
// @Router       /assistant/sessions/{id} [delete]
func DeleteAssistantSession(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	_, err := DB.Exec(`DELETE FROM assistant_sessions WHERE id=$1 AND user_id=$2`, id, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]bool{"success": true})
}

// @Summary      删除所有AI助手会话
// @Description  删除当前用户的全部AI助手会话
// @Tags         AI助手
// @Produce      json
// @Success      200  {object}  map[string]bool
// @Failure      500  {object}  map[string]string
// @Router       /assistant/sessions [delete]
func DeleteAllAssistantSessions(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	_, err := DB.Exec(`DELETE FROM assistant_sessions WHERE user_id=$1`, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]bool{"success": true})
}

// @Summary      获取会话消息列表
// @Description  获取指定AI助手会话的全部消息记录
// @Tags         AI助手
// @Produce      json
// @Param        id  path  string  true  "会话ID"
// @Success      200  {object}  []map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /assistant/sessions/{id}/messages [get]
func GetAssistantSessionMessages(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	sessionID := mux.Vars(r)["id"]
	var exists bool
	DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM assistant_sessions WHERE id=$1 AND user_id=$2)`, sessionID, userID).Scan(&exists)
	if !exists {
		JsonError(w, "not found", 404)
		return
	}
	rows, err := DB.Query(
		`SELECT id, role, content, thought, sql_query, result, COALESCE(impact_links, ''), COALESCE(action_data, ''), created_at FROM assistant_messages WHERE session_id=$1 ORDER BY created_at ASC`,
		sessionID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	type Message struct {
		ID          string `json:"id"`
		Role        string `json:"role"`
		Content     string `json:"content"`
		Thought     string `json:"thought"`
		SQLQuery    string `json:"sql_query"`
		Result      string `json:"result"`
		ImpactLinks string `json:"impact_links"`
		ActionData  string `json:"action_data"`
		CreatedAt   string `json:"created_at"`
	}
	var msgs []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &m.Thought, &m.SQLQuery, &m.Result, &m.ImpactLinks, &m.ActionData, &m.CreatedAt); err != nil {
			continue
		}
		// 跳过尚无任何内容的 assistant 占位行（正在进行的 run 由前端依据
		// /runs/active 重建流式气泡；服务端重启导致的僵尸占位行则直接隐藏）
		if m.Role == "assistant" && m.Content == "" && m.Thought == "" && m.SQLQuery == "" &&
			m.Result == "" && m.ImpactLinks == "" && m.ActionData == "" {
			continue
		}
		msgs = append(msgs, m)
	}
	if msgs == nil {
		msgs = []Message{}
	}
	JsonOK(w, msgs)
}

func isMetadataQuery(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	keywords := []string{
		"模型定义", "模型结构", "字段解释", "字段说明",
		"模型说明", "有哪些模型", "模型列表", "模型信息",
		"字段列表", "字段定义", "模型介绍", "模型描述",
		"模型包含哪些", "表结构", "有哪些字段", "有哪些属性",
		"包含哪些字段",
	}
	for _, kw := range keywords {
		if strings.Contains(q, kw) {
			return true
		}
	}
	return false
}

// filterModelsByQuery 提取用户询问的具体模型；若无具体匹配则返回所有模型
func filterModelsByQuery(query string, models []ModelInfo) []ModelInfo {
	q := strings.ToLower(strings.TrimSpace(query))

	genericKeywords := []string{"有哪些模型", "模型列表", "所有模型"}
	for _, kw := range genericKeywords {
		if strings.Contains(q, kw) {
			return models
		}
	}

	type candidate struct {
		model ModelInfo
		score int
	}
	var candidates []candidate
	for _, m := range models {
		nameLower := strings.ToLower(m.Name)
		idLower := strings.ToLower(m.ModelID)
		score := 0
		matched := false
		if strings.Contains(q, nameLower) {
			score += len(nameLower)
			matched = true
		}
		if strings.Contains(q, idLower) {
			score += len(idLower)
			matched = true
		}
		if matched {
			candidates = append(candidates, candidate{m, score})
		}
	}

	if len(candidates) == 0 {
		return models
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})

	var kept []ModelInfo
	for i, c := range candidates {
		isSubsumed := false
		for j, other := range candidates {
			if i == j {
				continue
			}
			otherName := strings.ToLower(other.model.Name)
			thisName := strings.ToLower(c.model.Name)
			if len(otherName) > len(thisName) && strings.Contains(otherName, thisName) {
				isSubsumed = true
				break
			}
			otherID := strings.ToLower(other.model.ModelID)
			thisID := strings.ToLower(c.model.ModelID)
			if len(otherID) > len(thisID) && strings.Contains(otherID, thisID) {
				isSubsumed = true
				break
			}
		}
		if !isSubsumed {
			kept = append(kept, c.model)
		}
	}

	if len(kept) == 0 {
		return models
	}
	return kept
}

func isDataQueryRelevant(query string, models []ModelInfo) bool {
	q := strings.ToLower(strings.TrimSpace(query))

	intentKeywords := []string{
		"查询", "查看", "列出", "显示", "统计", "搜索", "找出",
		"有多少", "列表", "哪些", "多少", "谁", "什么数据",
		"怎么查", "如何查", "帮我查", "给我", "所有",
		"打印", "看看", "列举", "展示", "条",
	}
	hasIntent := false
	for _, kw := range intentKeywords {
		if strings.Contains(q, kw) {
			hasIntent = true
			break
		}
	}

	entityKeywords := []string{
		"数据", "平台", "资源", "配置", "实例", "资产",
		"主机", "服务器", "数据库", "网络", "存储", "集群",
		"应用", "服务", "用户", "工单", "变更", "监控",
	}
	for _, m := range models {
		entityKeywords = append(entityKeywords, strings.ToLower(m.Name))
		entityKeywords = append(entityKeywords, strings.ToLower(m.ModelID))
		var fieldList []map[string]any
		if err := json.Unmarshal([]byte(m.Fields), &fieldList); err == nil {
			for _, f := range fieldList {
				if name, ok := f["name"].(string); ok && name != "" {
					entityKeywords = append(entityKeywords, strings.ToLower(name))
				}
				if label, ok := f["label"].(string); ok && label != "" {
					entityKeywords = append(entityKeywords, strings.ToLower(label))
				}
			}
		}
	}
	hasEntity := false
	for _, kw := range entityKeywords {
		if strings.Contains(q, kw) {
			hasEntity = true
			break
		}
	}

	return hasIntent || hasEntity
}

func buildMetadataContent(models []ModelInfo) string {
	var b strings.Builder
	b.WriteString("## 模型定义与字段说明\n\n")
	for _, m := range models {
		b.WriteString(fmt.Sprintf("### %s（%s）\n", m.Name, m.ModelID))
		b.WriteString(fmt.Sprintf("表名: \"%s\"\n\n", m.TableName))
		b.WriteString("| 字段名 | JSON键 |\n")
		b.WriteString("|--------|--------|\n")
		var fieldList []map[string]any
		if err := json.Unmarshal([]byte(m.Fields), &fieldList); err == nil {
			for _, f := range fieldList {
				fieldID, _ := f["name"].(string)
				if fieldID == "" {
					fieldID, _ = f["id"].(string)
				}
				fieldLabel, _ := f["label"].(string)
				if fieldLabel == "" {
					fieldLabel = fieldID
				}
				if fieldID != "" {
					b.WriteString(fmt.Sprintf("| %s | %s |\n", fieldLabel, fieldID))
				}
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func buildModelDescPrompt(query string, models []ModelInfo) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("用户想了解以下模型的字段定义：%s\n\n", query))
	for i, m := range models {
		if i > 0 {
			b.WriteString("---\n\n")
		}
		b.WriteString(fmt.Sprintf("模型名称：%s\n", m.Name))
		b.WriteString(fmt.Sprintf("模型ID：%s\n", m.ModelID))
		b.WriteString(fmt.Sprintf("表名：%s\n\n", m.TableName))
		b.WriteString("字段列表：\n\n")
		var fieldList []map[string]any
		if err := json.Unmarshal([]byte(m.Fields), &fieldList); err == nil {
			for _, f := range fieldList {
				fieldID, _ := f["name"].(string)
				if fieldID == "" {
					fieldID = "(无字段名)"
				}
				fieldLabel, _ := f["label"].(string)
				fieldType, _ := f["type"].(string)
				fieldDesc, _ := f["description"].(string)
				if fieldLabel == "" {
					fieldLabel = fieldID
				}
				b.WriteString(fmt.Sprintf("- %s (%s)", fieldLabel, fieldID))
				if fieldType != "" {
					b.WriteString(fmt.Sprintf(" [%s]", fieldType))
				}
				if fieldDesc != "" {
					b.WriteString(fmt.Sprintf(": %s", fieldDesc))
				}
				b.WriteString("\n")
			}
		}
	}
	return b.String()
}

func streamModelDescription(w http.ResponseWriter, flusher http.Flusher, query string, targetModels []ModelInfo) string {
	promptContent := buildModelDescPrompt(query, targetModels)

	systemPrompt := "你是一个CMDB平台模型定义助手。请根据提供的模型字段信息，用清晰、美观的方式向用户展示模型定义。\n\n要求：\n1. 使用 markdown 表格展示字段信息，表头为：字段名 | 字段标识 | 类型 | 说明\n2. 表格前用一两句话简要说明模型的用途\n3. 如果有多个模型，每个模型独立展示，用分隔线隔开\n4. 字段标识（JSON键）用代码格式 `字段名` 显示\n5. 类型用简洁的中文描述（如：文本、数字、日期、布尔等）\n6. 回答风格专业、清晰"

	messages := []map[string]string{
		{"role": "system", "content": systemPrompt},
		{"role": "user", "content": promptContent},
	}

	model := ThinkModel.Model
	if model == "" {
		model = AIModel.Model
	}

	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"stream":      true,
		"temperature": 0.3,
		"max_tokens":  4096,
	}
	payloadJSON, _ := json.Marshal(payload)

	apiURL := strings.TrimRight(ThinkModel.BaseURL, "/") + "/chat/completions"
	if ThinkModel.BaseURL == "" {
		apiURL = strings.TrimRight(AIModel.BaseURL, "/") + "/chat/completions"
	}

	var resp *http.Response
	err := retryLLM(3, 600*time.Second, func() error {
		req, err := http.NewRequest("POST", apiURL, strings.NewReader(string(payloadJSON)))
		if err != nil {
			return fmt.Errorf("create request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		apiKey := ThinkModel.APIKey
		if apiKey == "" {
			apiKey = AIModel.APIKey
		}
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		hc := &http.Client{Transport: llmTransport, Timeout: 600 * time.Second}
		resp, err = hc.Do(req)
		if err != nil {
			return fmt.Errorf("LLM call: %w", err)
		}
		return nil
	})
	if err != nil {
		log.Printf("[modelDesc] LLM call error: %v", err)
		return buildMetadataContent(targetModels)
	}
	defer resp.Body.Close()

	contentType := resp.Header.Get("Content-Type")
	if strings.Contains(contentType, "application/json") {
		bodyBytes, _ := io.ReadAll(resp.Body)
		var rawResult map[string]any
		if json.Unmarshal(bodyBytes, &rawResult) == nil {
			if errMsg, ok := rawResult["error"].(map[string]any); ok {
				if m, ok := errMsg["message"].(string); ok && m != "" {
					log.Printf("[modelDesc] LLM error: %s", m)
					return buildMetadataContent(targetModels)
				}
			}
		}
		return buildMetadataContent(targetModels)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var fullContent string
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}

		var chunk map[string]any
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}

		choices, _ := chunk["choices"].([]any)
		if len(choices) == 0 {
			continue
		}
		first, _ := choices[0].(map[string]any)
		delta, _ := first["delta"].(map[string]any)
		if delta == nil {
			continue
		}

		if c, ok := delta["content"].(string); ok && c != "" {
			fullContent += c
			SendSSE(w, flusher, "content", c)
		}
	}

	return fullContent
}

// ---------- Query Handler (SSE) ----------

// @Summary      AI助手数据查询
// @Description  通过AI助手进行自然语言数据查询，返回SSE流式响应
// @Tags         AI助手
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "查询请求，包含session_id和query"
// @Success      200  {object}  map[string]any  "SSE流式响应"
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /assistant/query [post]
func AssistantQueryHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		SessionID string `json:"session_id"`
		Query     string `json:"query"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Query == "" {
		JsonError(w, "invalid body, query required", 400)
		return
	}

	modelsList := ""
	models, _ := getAssistantModelList()
	if models == nil {
		models = []ModelInfo{}
	}
	for _, m := range models {
		modelsList += fmt.Sprintf("%s（%s）→ 表名: \"%s\"\n", m.Name, m.ModelID, m.TableName)
		var fieldList []map[string]any
		if err := json.Unmarshal([]byte(m.Fields), &fieldList); err == nil {
			for _, f := range fieldList {
				fieldID, _ := f["name"].(string)
				if fieldID == "" {
					fieldID, _ = f["id"].(string)
				}
				fieldLabel, _ := f["label"].(string)
				if fieldLabel == "" {
					fieldLabel = fieldID
				}
				if fieldID != "" {
					fieldType, _ := f["type"].(string)
					if fieldType == "" {
						fieldType = "string"
					}
					modelsList += fmt.Sprintf("  %s:%s (字段类型:%s)\n", fieldLabel, fieldID, fieldType)
				}
			}
		}
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		JsonError(w, "streaming not supported", 500)
		return
	}

	cleanTitle := strings.TrimSpace(body.Query)
	cleanTitle = strings.ReplaceAll(cleanTitle, "\n", " ")
	if len([]rune(cleanTitle)) > 200 {
		cleanTitle = string([]rune(cleanTitle)[:200]) + "..."
	}
	if cleanTitle == "" {
		cleanTitle = "新对话"
	}

	if body.SessionID == "" {
		body.SessionID = uuid.New().String()
		now := time.Now().UTC().Format(time.RFC3339)
		DB.Exec(`INSERT INTO assistant_sessions (id, user_id, title, mode, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6)`,
			body.SessionID, userID, cleanTitle, "data", now, now)
	} else {
		DB.Exec(`UPDATE assistant_sessions SET mode='data', title=CASE WHEN title='新对话' OR title='' OR title IS NULL THEN $1 ELSE title END WHERE id=$2`, cleanTitle, body.SessionID)
	}

	// 先创建后台 run：同会话互斥、单用户并发上限在此校验，避免产生半成品消息
	assistantMsgID := uuid.New().String()
	run, runErr := createAssistantRun(userID, body.SessionID, assistantMsgID, "query")
	if runErr != nil {
		JsonError(w, runErr.Error(), 409)
		return
	}

	userMsgID := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := DB.Exec(`INSERT INTO assistant_messages (id, session_id, user_id, role, content, thought, sql_query, result) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		userMsgID, body.SessionID, userID, "user", body.Query, "", "", ""); err != nil {
		log.Printf("[query] insert user msg error: %v", err)
	}

	var history []map[string]string
	rows, err := DB.Query(
		`SELECT role, content, created_at FROM assistant_messages WHERE session_id=$1 AND id!=$2 ORDER BY created_at DESC LIMIT 5`,
		body.SessionID, userMsgID)
	if err == nil {
		for rows.Next() {
			var role, content, createdAt string
			if err := rows.Scan(&role, &content, &createdAt); err == nil {
				history = append(history, map[string]string{"role": role, "content": content, "created_at": createdAt})
			}
		}
		rows.Close()
	}
	for i, j := 0, len(history)-1; i < j; i, j = i+1, j-1 {
		history[i], history[j] = history[j], history[i]
	}
	if _, err := DB.Exec(`INSERT INTO assistant_messages (id, session_id, user_id, role, content, thought, sql_query, result) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		assistantMsgID, body.SessionID, userID, "assistant", "", "", "", ""); err != nil {
		log.Printf("[query] insert assistant msg error: %v", err)
	}

	// 任务与 HTTP 连接解耦：pipeline 在独立 goroutine 中运行，事件写入 run 的内存
	// 事件日志并广播给所有订阅者。客户端刷新/断连不影响任务执行，可随时通过
	// GET /assistant/runs/{run_id}/stream?after=<seq> 重连，先回放再实时续读。
	rw, rf := w, flusher
	sink := &assistantRunSink{run: run}
	w, flusher = sink, sink

	runPayload, _ := json.Marshal(map[string]any{
		"run_id":     run.ID,
		"session_id": body.SessionID,
		"message_id": assistantMsgID,
	})
	run.appendEvent("run", string(runPayload))

	go func() {
		defer func() {
			if e := recover(); e != nil {
				log.Printf("[query] pipeline panic: %v", e)
			}
			run.finish()
		}()

		// Agent 模式：工具调用 + 程序化SQL，替代传统 text-to-SQL
		if runQueryAgentSSE(run.ctx, w, flusher, userID, body.SessionID, assistantMsgID, body.Query, history) {
			return
		}

		if isMetadataQuery(body.Query) {
			targetModels := filterModelsByQuery(body.Query, models)
			modelNames := make([]string, len(targetModels))
			for i, m := range targetModels {
				modelNames[i] = m.Name + "(" + m.ModelID + ")"
			}
			thoughtContent := fmt.Sprintf("用户询问模型定义或字段解释，匹配到 %d 个模型: %s\n\n查询: %s",
				len(targetModels), strings.Join(modelNames, ", "), body.Query)
			SendSSE(w, flusher, "thought", thoughtContent)

			content := streamModelDescription(w, flusher, body.Query, targetModels)

			if content == "" {
				content = buildMetadataContent(targetModels)
				SendSSE(w, flusher, "content", content)
			}

			if _, err := DB.Exec(`UPDATE assistant_messages SET content=$1, thought=$2 WHERE id=$3`,
				content, thoughtContent, assistantMsgID); err != nil {
				log.Printf("[query] save metadata content error: %v", err)
			}
			if _, err := DB.Exec(`UPDATE assistant_sessions SET title=$1, updated_at=$2 WHERE id=$3`,
				body.Query, now, body.SessionID); err != nil {
				log.Printf("[query] update session error: %v", err)
			}
			SendSSE(w, flusher, "done", body.SessionID)
			return
		}

		if !isDataQueryRelevant(body.Query, models) {
			thoughtContent := fmt.Sprintf("用户问题与平台数据查询无关，直接返回提示\n\n问题: %s", body.Query)
			SendSSE(w, flusher, "thought", thoughtContent)

			content := "您好，我是平台数据查询助手，专注于帮助您查询和管理平台资源配置数据。\n\n请提出与平台数据相关的问题，例如：\n- 查询所有云主机\n- 查看运行中的服务器\n- 统计各类型资源数量\n- 搜索指定配置项"
			SendSSE(w, flusher, "content", content)

			if _, err := DB.Exec(`UPDATE assistant_messages SET content=$1, thought=$2 WHERE id=$3`,
				content, thoughtContent, assistantMsgID); err != nil {
				log.Printf("[query] save irrelevant content error: %v", err)
			}
			if _, err := DB.Exec(`UPDATE assistant_sessions SET title=$1, updated_at=$2 WHERE id=$3`,
				body.Query, now, body.SessionID); err != nil {
				log.Printf("[query] update session error: %v", err)
			}
			SendSSE(w, flusher, "done", body.SessionID)
			return
		}

		sqlQuery, thought, err := generateSQLStream(w, flusher, body.Query, modelsList, history)
		if err != nil {
			if _, e := DB.Exec(`UPDATE assistant_messages SET content=$1, thought=$2 WHERE id=$3`,
				"查询失败", "生成查询失败: "+err.Error(), assistantMsgID); e != nil {
				log.Printf("[query] save gen-error content: %v", e)
			}
			SendSSE(w, flusher, "error", "生成查询失败: "+err.Error())
			SendSSE(w, flusher, "done", "")
			if _, e := DB.Exec(`UPDATE assistant_sessions SET updated_at=$1 WHERE id=$2`, now, body.SessionID); e != nil {
				log.Printf("[query] update session error: %v", e)
			}
			return
		}
		SendSSE(w, flusher, "thinking_done", "")

		isDirectContent := !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(sqlQuery)), "SELECT") &&
			!strings.HasPrefix(strings.ToUpper(strings.TrimSpace(sqlQuery)), "WITH")

		if isDirectContent {
			thoughtDisplay := thought
			if thoughtDisplay == "" {
				thoughtDisplay = "思考过程已折叠"
			}
			if _, err := DB.Exec(`UPDATE assistant_messages SET content=$1, thought=$2 WHERE id=$3`,
				sqlQuery, thoughtDisplay, assistantMsgID); err != nil {
				log.Printf("[query] save direct-content error: %v", err)
			}
			SendSSE(w, flusher, "content", sqlQuery)
			if _, err := DB.Exec(`UPDATE assistant_sessions SET title=$1, updated_at=$2 WHERE id=$3`,
				body.Query, now, body.SessionID); err != nil {
				log.Printf("[query] update session error: %v", err)
			}
			SendSSE(w, flusher, "done", body.SessionID)
			return
		}

		SendSSE(w, flusher, "sql", sqlQuery)

		thoughtDisplay := thought
		if thoughtDisplay == "" {
			thoughtDisplay = "思考过程已折叠"
		}
		if _, err := DB.Exec(`UPDATE assistant_messages SET thought=$1, sql_query=$2 WHERE id=$3`,
			thoughtDisplay, sqlQuery, assistantMsgID); err != nil {
			log.Printf("[query] save thought/sql error: %v", err)
		}

		fixedSQL := fixSql(sqlQuery)
		if fixedSQL != sqlQuery {
			SendSSE(w, flusher, "sql_fix", fixedSQL)
			log.Printf("[sql] auto-fixed query: %s -> %s", sqlQuery, fixedSQL)
			sqlQuery = fixedSQL
		}

		results, execErr := executeAssistantSQL(sqlQuery)
		if execErr != nil {
			correctedSQL, retryErr := retrySQLWithLLM(sqlQuery, execErr.Error(), modelsList)
			if retryErr == nil && correctedSQL != "" {
				results, execErr = executeAssistantSQL(correctedSQL)
				if execErr == nil {
					SendSSE(w, flusher, "sql_retry", correctedSQL)
					sqlQuery = correctedSQL
				}
			}
		}

		// Retry when the query succeeds but returns empty result (likely wrong JOIN / field)
		if execErr == nil && len(results) == 0 && sqlQuery != "" {
			if correctedSQL, retryErr := retryEmptySQLWithLLM(sqlQuery, body.Query, modelsList); retryErr == nil && correctedSQL != "" && correctedSQL != sqlQuery {
				if emptyRetryResults, emptyRetryErr := executeAssistantSQL(correctedSQL); emptyRetryErr == nil {
					results = emptyRetryResults
					SendSSE(w, flusher, "sql_retry", correctedSQL)
					log.Printf("[sql-empty-retry] empty result, corrected query: %s -> %s", sqlQuery, correctedSQL)
					sqlQuery = correctedSQL
				}
			}
		}

		if execErr != nil {
			if _, e := DB.Exec(`UPDATE assistant_messages SET content=$1 WHERE id=$2`,
				"查询执行失败: "+execErr.Error(), assistantMsgID); e != nil {
				log.Printf("[query] save exec-error content: %v", e)
			}
			SendSSE(w, flusher, "error", "查询执行失败: "+execErr.Error())
			SendSSE(w, flusher, "done", "")
			if _, e := DB.Exec(`UPDATE assistant_sessions SET updated_at=$1 WHERE id=$2`, now, body.SessionID); e != nil {
				log.Printf("[query] update session error: %v", e)
			}
			return
		}

		resultsJSON, _ := json.Marshal(results)
		SendSSE(w, flusher, "result", string(resultsJSON))

		if _, err := DB.Exec(`UPDATE assistant_messages SET result=$1 WHERE id=$2`,
			string(resultsJSON), assistantMsgID); err != nil {
			log.Printf("[query] save result error: %v", err)
		}

		var summary string
		if len(results) > 0 {
			summary = summarizeResults(body.Query, sqlQuery, results)
		} else {
			summary = "查询结果为空。"
		}
		if summary == "" {
			summary = fmt.Sprintf("查询到 %d 条结果", len(results))
		}

		if _, err := DB.Exec(`UPDATE assistant_messages SET content=$1 WHERE id=$2`,
			summary, assistantMsgID); err != nil {
			log.Printf("[query] save content error: %v", err)
		}
		if _, err := DB.Exec(`UPDATE assistant_sessions SET title=$1, updated_at=$2 WHERE id=$3`,
			body.Query, now, body.SessionID); err != nil {
			log.Printf("[query] update session error: %v", err)
		}

		SendSSE(w, flusher, "content", summary)
		SendSSE(w, flusher, "done", body.SessionID)
	}()

	// 以 SSE 订阅本次 run（回放 + 实时），供当前页面即时展示
	rw.Header().Set("Content-Type", "text/event-stream")
	rw.Header().Set("Cache-Control", "no-cache")
	rw.Header().Set("Connection", "keep-alive")
	rw.Header().Set("X-Accel-Buffering", "no")
	rf.Flush()
	pumpAssistantRunSSE(rw, rf, run, 0, r.Context())
}

// ---------- Impact Query Handler (SSE) ----------

// @Summary      AI助手影响分析查询
// @Description  通过AI助手进行数据影响分析，返回SSE流式响应
// @Tags         AI助手
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "影响分析请求，包含session_id和query"
// @Success      200  {object}  map[string]any  "SSE流式响应"
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /assistant/impact-query [post]
func AssistantImpactQueryHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		SessionID string `json:"session_id"`
		Query     string `json:"query"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Query == "" {
		JsonError(w, "invalid body, query required", 400)
		return
	}

	modelsList := ""
	models, _ := getAssistantModelList()
	if models == nil {
		models = []ModelInfo{}
	}
	modelNameMap := map[string]string{}
	modelIDMap := map[string]string{}
	for _, m := range models {
		modelNameMap[m.ID] = m.Name
		modelIDMap[m.ID] = m.ModelID
		modelsList += fmt.Sprintf("%s（%s）→ 表名: \"%s\"\n", m.Name, m.ModelID, m.TableName)
		var fieldList []map[string]any
		if err := json.Unmarshal([]byte(m.Fields), &fieldList); err == nil {
			for _, f := range fieldList {
				fieldID, _ := f["name"].(string)
				if fieldID == "" {
					fieldID, _ = f["id"].(string)
				}
				fieldLabel, _ := f["label"].(string)
				if fieldLabel == "" {
					fieldLabel = fieldID
				}
				if fieldID != "" {
					var relInfo string
					if rel, ok := f["relation"].(map[string]any); ok {
						if targetModelID, ok := rel["model_id"].(string); ok {
							if targetName, ok := modelNameMap[targetModelID]; ok {
								relInfo = fmt.Sprintf(" [关联模型: %s]", targetName)
							}
						}
					}
					modelsList += fmt.Sprintf("  %s:%s%s\n", fieldLabel, fieldID, relInfo)
				}
			}
		}
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		JsonError(w, "streaming not supported", 500)
		return
	}
	flusher.Flush()

	if body.SessionID == "" {
		body.SessionID = uuid.New().String()
		now := time.Now().UTC().Format(time.RFC3339)
		if _, err := DB.Exec(`INSERT INTO assistant_sessions (id, user_id, title, mode, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6)`,
			body.SessionID, userID, body.Query, "impact", now, now); err != nil {
			log.Printf("[impact] create session error: %v", err)
		}
	} else {
		DB.Exec(`UPDATE assistant_sessions SET mode='impact' WHERE id=$1`, body.SessionID)
	}

	userMsgID := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := DB.Exec(`INSERT INTO assistant_messages (id, session_id, user_id, role, content, thought, sql_query, result) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		userMsgID, body.SessionID, userID, "user", body.Query, "", "", ""); err != nil {
		log.Printf("[impact] insert user msg error: %v", err)
	}

	var history []map[string]string
	rows, err := DB.Query(
		`SELECT role, content, created_at FROM assistant_messages WHERE session_id=$1 AND id!=$2 ORDER BY created_at DESC LIMIT 5`,
		body.SessionID, userMsgID)
	if err == nil {
		for rows.Next() {
			var role, content, createdAt string
			if err := rows.Scan(&role, &content, &createdAt); err == nil {
				history = append(history, map[string]string{"role": role, "content": content, "created_at": createdAt})
			}
		}
		rows.Close()
	}
	for i, j := 0, len(history)-1; i < j; i, j = i+1, j-1 {
		history[i], history[j] = history[j], history[i]
	}

	assistantMsgID := uuid.New().String()
	if _, err := DB.Exec(`INSERT INTO assistant_messages (id, session_id, user_id, role, content, thought, sql_query, result, impact_links) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		assistantMsgID, body.SessionID, userID, "assistant", "", "", "", "", ""); err != nil {
		log.Printf("[impact] insert assistant msg error: %v (session=%s)", err, body.SessionID)
	}

	impactKeywords := []string{"影响", "链路", "关联", "依赖", "引用", "涉及", "关系到", "关联性", "连锁", "关系"}
	isImpactRelated := false
	for _, kw := range impactKeywords {
		if strings.Contains(body.Query, kw) {
			isImpactRelated = true
			break
		}
	}
	if !isImpactRelated {
		msg := "该问题不属于影响分析范围，请使用数据查询功能。"
		if _, err := DB.Exec(`UPDATE assistant_messages SET content=$1 WHERE id=$2`, msg, assistantMsgID); err != nil {
			log.Printf("[impact] save skip msg: %v", err)
		}
		SendSSE(w, flusher, "content", msg)
		SendSSE(w, flusher, "done", body.SessionID)
		if _, err := DB.Exec(`UPDATE assistant_sessions SET updated_at=$1 WHERE id=$2`, now, body.SessionID); err != nil {
			log.Printf("[impact] update session: %v", err)
		}
		return
	}

	intentPrompt := `思考要简短直接，快速得出结论，不要过度分析。你是一个数据影响分析助手。分析用户的问题，提取搜索意图，只输出一个JSON对象（不要任何其他文字）：

{
  "model_name": "模型ID（填写列表中括号内的英文标识，留空表示搜索所有模型）",
  "field": "要搜索的字段名（留空表示搜索name字段）",
  "keyword": "搜索关键词",
  "reasoning": "简要分析思路"
}

可用的模型列表（格式：名称（模型ID）→ 表名）：
` + modelsList + `
注意：不要生成SQL，只输出JSON。如果用户没有指定具体模型，model_name 设为空字符串。
重要：model_name 必须填列表中的模型ID（即括号内的英文标识），不要填中文名称。例如列表中"块存储（blockVolumes）"，model_name 应填"blockVolumes"。`

	intentMsg := []map[string]string{
		{"role": "system", "content": intentPrompt},
	}
	intentMsg = append(intentMsg, history...)
	intentMsg = append(intentMsg, map[string]string{"role": "user", "content": "用户问题：" + body.Query})

	intentResult, intentThought, err := callLLMStream(w, flusher, ThinkModel.Model, intentMsg,
		ThinkModel.BaseURL, ThinkModel.APIKey,
		ThinkModel.Temperature, ThinkModel.MaxTokens)
	if err != nil {
		if _, e := DB.Exec(`UPDATE assistant_messages SET content=$1, thought=$2 WHERE id=$3`,
			"分析失败", "意图分析失败: "+err.Error(), assistantMsgID); e != nil {
			log.Printf("[impact] save error content: %v", e)
		}
		SendSSE(w, flusher, "error", "分析失败: "+err.Error())
		SendSSE(w, flusher, "done", "")
		if _, e := DB.Exec(`UPDATE assistant_sessions SET updated_at=$1 WHERE id=$2`, now, body.SessionID); e != nil {
			log.Printf("[impact] update session error: %v", e)
		}
		return
	}

	intentResult = strings.TrimSpace(intentResult)
	intentResult = strings.TrimPrefix(intentResult, "```json")
	intentResult = strings.TrimPrefix(intentResult, "```JSON")
	intentResult = strings.TrimPrefix(intentResult, "```")
	intentResult = strings.TrimSuffix(intentResult, "```")
	intentResult = strings.TrimSpace(intentResult)

	var intent struct {
		ModelName string `json:"model_name"`
		FieldName string `json:"field"`
		Keyword   string `json:"keyword"`
		Reasoning string `json:"reasoning"`
	}
	if err := json.Unmarshal([]byte(intentResult), &intent); err != nil {
		intent.Keyword = body.Query
	}
	if intent.FieldName == "" {
		intent.FieldName = "name"
	}

	if _, err := DB.Exec(`UPDATE assistant_messages SET thought=$1 WHERE id=$2`,
		intentThought+"\n\n搜索意图: "+intentResult, assistantMsgID); err != nil {
		log.Printf("[impact] save thought error: %v", err)
	}

	var instances []map[string]any
	searchThought := ""

	type modelTable struct {
		ModelDefID string
		ModelID    string
		ModelName  string
	}
	var tablesToSearch []modelTable

	if intent.ModelName != "" {
		for _, m := range models {
			if strings.EqualFold(m.ModelID, intent.ModelName) {
				tablesToSearch = append(tablesToSearch, modelTable{ModelDefID: m.ID, ModelID: m.ModelID, ModelName: m.Name})
			}
		}
		if len(tablesToSearch) == 0 {
			for _, m := range models {
				if strings.EqualFold(m.Name, intent.ModelName) {
					tablesToSearch = append(tablesToSearch, modelTable{ModelDefID: m.ID, ModelID: m.ModelID, ModelName: m.Name})
				}
			}
		}
		if len(tablesToSearch) == 0 {
			for _, m := range models {
				if strings.Contains(m.Name, intent.ModelName) || strings.Contains(m.ModelID, intent.ModelName) {
					tablesToSearch = append(tablesToSearch, modelTable{ModelDefID: m.ID, ModelID: m.ModelID, ModelName: m.Name})
				}
			}
		}
	}

	if len(tablesToSearch) == 0 {
		for _, m := range models {
			tablesToSearch = append(tablesToSearch, modelTable{ModelDefID: m.ID, ModelID: m.ModelID, ModelName: m.Name})
		}
		searchThought = "搜索所有模型"
	} else {
		searchThought = fmt.Sprintf("搜索模型: %s", tablesToSearch[0].ModelName)
	}

	keyword := intent.Keyword
	limit := 5

	for _, tbl := range tablesToSearch {
		tableName := tbl.ModelID + "_instances"
		fullTableName := `"` + tableName + `"`

		var query string
		var args []any

		if keyword != "" {
			query = fmt.Sprintf(`SELECT id, model_definition_id, data::text AS data_json FROM %s WHERE model_definition_id=$1 AND data->>$2::text ILIKE $3::text LIMIT $4`, fullTableName)
			likePattern := "%" + keyword + "%"
			args = []any{tbl.ModelDefID, intent.FieldName, likePattern, limit}
		} else {
			query = fmt.Sprintf(`SELECT id, model_definition_id, data::text AS data_json FROM %s WHERE model_definition_id=$1 LIMIT $2`, fullTableName)
			args = []any{tbl.ModelDefID, limit}
		}

		rows, err := DB.Query(query, args...)
		if err != nil {
			log.Printf("[impact] search error on %s: %v", tableName, err)
			continue
		}

		for rows.Next() {
			var id, modelDefID, dataJSON string
			if err := rows.Scan(&id, &modelDefID, &dataJSON); err != nil {
				continue
			}
			var dataMap map[string]any
			json.Unmarshal([]byte(dataJSON), &dataMap)

			name, _ := dataMap[intent.FieldName].(string)
			if name == "" {
				name, _ = dataMap["name"].(string)
			}
			if name == "" {
				name = id
			}

			instances = append(instances, map[string]any{
				"id":                  id,
				"model_definition_id": modelDefID,
				"name":                name,
				"_model_name":         tbl.ModelName,
			})
			if len(instances) >= limit {
				break
			}
		}
		rows.Close()
		if len(instances) >= limit {
			break
		}

		if keyword != "" && len(instances) == 0 {
			likePattern := "%" + keyword + "%"
			idRows, idErr := DB.Query(
				fmt.Sprintf(`SELECT id, model_definition_id, data::text AS data_json FROM %s WHERE model_definition_id=$1 AND (id::text ILIKE $2 OR data::text ILIKE $2) LIMIT $3`, fullTableName),
				tbl.ModelDefID, likePattern, limit)
			if idErr == nil {
				for idRows.Next() {
					var id, modelDefID, dataJSON string
					if err := idRows.Scan(&id, &modelDefID, &dataJSON); err != nil {
						continue
					}
					var dataMap map[string]any
					json.Unmarshal([]byte(dataJSON), &dataMap)
					label, _ := dataMap["name"].(string)
					if label == "" {
						label = id
					}
					instances = append(instances, map[string]any{
						"id":                  id,
						"model_definition_id": modelDefID,
						"name":                label,
						"_model_name":         tbl.ModelName,
					})
					if len(instances) >= limit {
						break
					}
				}
				idRows.Close()
			}
		}
	}

	if len(instances) == 0 {
		if _, err := DB.Exec(`UPDATE assistant_messages SET content=$1 WHERE id=$2`,
			"未找到匹配的数据实例", assistantMsgID); err != nil {
			log.Printf("[impact] save no-data content: %v", err)
		}
		SendSSE(w, flusher, "content", "未找到匹配的数据实例，请提供更具体的信息。")
		if _, err := DB.Exec(`UPDATE assistant_sessions SET updated_at=$1 WHERE id=$2`, now, body.SessionID); err != nil {
			log.Printf("[impact] update session (no data): %v", err)
		}
		SendSSE(w, flusher, "done", body.SessionID)
		return
	}

	sqlQuery := fmt.Sprintf("-- 程序化搜索: %s, 关键词: %s, 找到 %d 条", searchThought, keyword, len(instances))
	SendSSE(w, flusher, "sql", sqlQuery)

	type modelFields struct {
		ModelDefID string
		ModelID    string
		ModelName  string
		Fields     []map[string]any
	}
	var allModelsFields []modelFields
	for _, m := range models {
		var fieldList []map[string]any
		if err := json.Unmarshal([]byte(m.Fields), &fieldList); err == nil {
			allModelsFields = append(allModelsFields, modelFields{
				ModelDefID: m.ID, ModelID: m.ModelID, ModelName: m.Name, Fields: fieldList,
			})
		}
	}
	modelFieldsByID := map[string]modelFields{}
	for _, mf := range allModelsFields {
		modelFieldsByID[mf.ModelDefID] = mf
		modelFieldsByID[mf.ModelID] = mf
	}

	var nodes []AssistantChainNode
	var edges []AssistantChainEdge
	var relatedData []map[string]any
	seenInstances := map[string]bool{}
	maxRelated := 50

	getInstData := func(instID, modelDefID string) (map[string]any, []map[string]any) {
		mid := modelIDMap[modelDefID]
		if mid == "" {
			return nil, nil
		}
		tableName := mid + "_instances"
		var dataJSON string
		err := DB.QueryRow(fmt.Sprintf(`SELECT data::text FROM "%s" WHERE id=$1`, tableName), instID).Scan(&dataJSON)
		if err != nil {
			return nil, nil
		}
		var data map[string]any
		json.Unmarshal([]byte(dataJSON), &data)
		data["id"] = instID
		data["model_definition_id"] = modelDefID
		mf := modelFieldsByID[modelDefID]
		data["_field_labels"] = buildFieldLabelMap(mf.Fields)
		return data, mf.Fields
	}

	resolveTargetLabel := func(tgtID, tgtModelDefID string) string {
		mid := modelIDMap[tgtModelDefID]
		if mid == "" {
			return tgtID
		}
		tableName := mid + "_instances"
		var dataJSON string
		err := DB.QueryRow(fmt.Sprintf(`SELECT data::text FROM "%s" WHERE id=$1`, tableName), tgtID).Scan(&dataJSON)
		if err != nil {
			return tgtID + "(未找到)"
		}
		var data map[string]any
		json.Unmarshal([]byte(dataJSON), &data)
		tgtMF := modelFieldsByID[tgtModelDefID]
		for _, f := range tgtMF.Fields {
			fname, _ := f["name"].(string)
			ftype, _ := f["type"].(string)
			if ftype == "relation" {
				continue
			}
			if v, ok := data[fname]; ok && fmt.Sprint(v) != "" {
				return fmt.Sprint(v)
			}
		}
		return tgtID
	}

	primaryModelDefIDs := map[string]bool{}
	for _, tbl := range tablesToSearch {
		primaryModelDefIDs[tbl.ModelDefID] = true
	}

	for _, inst := range instances {
		instID := fmt.Sprint(inst["id"])
		if instID == "<nil>" || instID == "" {
			continue
		}
		modelDefID := fmt.Sprint(inst["model_definition_id"])
		if modelDefID == "<nil>" {
			modelDefID = ""
		}

		label := fmt.Sprint(inst["name"])
		if label == "<nil>" || label == "" {
			label = instID
		}
		modelName := modelNameMap[modelDefID]
		if modelName == "" {
			modelName = fmt.Sprint(inst["_model_name"])
		}

		if seenInstances[instID] {
			continue
		}
		seenInstances[instID] = true
		nodes = append(nodes, AssistantChainNode{InstanceID: instID, ModelName: modelName, Label: label})

		instData, fields := getInstData(instID, modelDefID)
		if instData == nil {
			continue
		}
		relatedData = append(relatedData, instData)

		if !primaryModelDefIDs[modelDefID] {
			continue
		}

		for _, f := range fields {
			ftype, _ := f["type"].(string)
			if ftype != "relation" {
				continue
			}
			rel, ok := f["relation"].(map[string]any)
			if !ok {
				continue
			}
			fieldName, _ := f["name"].(string)
			fieldLabel, _ := f["label"].(string)
			if fieldLabel == "" {
				fieldLabel = fieldName
			}
			targetModelDefID, _ := rel["model_id"].(string)
			relationType, _ := rel["relation_type"].(string)

			fieldVal := instData[fieldName]
			var targetIDs []string
			switch v := fieldVal.(type) {
			case string:
				if v != "" {
					targetIDs = append(targetIDs, v)
				}
			case []any:
				for _, item := range v {
					if s, ok := item.(string); ok && s != "" {
						targetIDs = append(targetIDs, s)
					}
				}
			}

			for _, tgtID := range targetIDs {
				if tgtID == "" || tgtID == instID {
					continue
				}
				tgtLabel := resolveTargetLabel(tgtID, targetModelDefID)
				if !seenInstances[tgtID] {
					seenInstances[tgtID] = true
					tgtModelName := modelNameMap[targetModelDefID]
					if tgtModelName == "" {
						tgtModelName = targetModelDefID
					}
					nodes = append(nodes, AssistantChainNode{InstanceID: tgtID, ModelName: tgtModelName, Label: tgtLabel})
				}
				edges = append(edges, AssistantChainEdge{
					SourceInstanceID: instID, SourceLabel: label,
					RelationField: fieldLabel, RelationType: relationType,
					TargetInstanceID: tgtID, TargetLabel: tgtLabel,
				})
				if len(relatedData) < maxRelated {
					if d, _ := getInstData(tgtID, targetModelDefID); d != nil {
						relatedData = append(relatedData, d)
					}
				}
			}
		}

		for _, mf := range allModelsFields {
			if mf.ModelDefID == modelDefID || mf.ModelID == modelIDMap[modelDefID] {
				continue
			}
			for _, f := range mf.Fields {
				ftype, _ := f["type"].(string)
				if ftype != "relation" {
					continue
				}
				rel, ok := f["relation"].(map[string]any)
				if !ok {
					continue
				}
				linkedModelID, _ := rel["model_id"].(string)
				if linkedModelID != modelDefID && linkedModelID != modelIDMap[modelDefID] {
					continue
				}
				invFieldName, _ := f["name"].(string)
				invFieldLabel, _ := f["label"].(string)
				if invFieldLabel == "" {
					invFieldLabel = invFieldName
				}

				invTable := mf.ModelID + "_instances"
				invRows, invErr := DB.Query(
					fmt.Sprintf(`SELECT id, data::text FROM "%s" WHERE user_id=$1 AND (data->>$2=$3 OR data->$2 ? $3) LIMIT 10`, invTable),
					userID, invFieldName, instID)
				if invErr != nil {
					continue
				}
				for invRows.Next() {
					var srcID, srcDataJSON string
					if err := invRows.Scan(&srcID, &srcDataJSON); err != nil {
						continue
					}
					if srcID == "" || srcID == instID || seenInstances[srcID] {
						continue
					}
					var srcDataMap map[string]any
					json.Unmarshal([]byte(srcDataJSON), &srcDataMap)
					srcLabel := srcID
					for _, sf := range mf.Fields {
						sname, _ := sf["name"].(string)
						stype, _ := sf["type"].(string)
						if stype == "relation" {
							continue
						}
						if v, ok := srcDataMap[sname]; ok && fmt.Sprint(v) != "" {
							srcLabel = fmt.Sprint(v)
							break
						}
					}

					seenInstances[srcID] = true
					nodes = append(nodes, AssistantChainNode{InstanceID: srcID, ModelName: mf.ModelName, Label: srcLabel})
					edges = append(edges, AssistantChainEdge{
						SourceInstanceID: srcID, SourceLabel: srcLabel,
						RelationField: invFieldLabel, RelationType: "反向",
						TargetInstanceID: instID, TargetLabel: label,
					})
					if len(relatedData) < maxRelated {
						var sm map[string]any
						json.Unmarshal([]byte(srcDataJSON), &sm)
						sm["id"] = srcID
						sm["model_definition_id"] = mf.ModelDefID
						sm["_field_labels"] = buildFieldLabelMap(mf.Fields)
						relatedData = append(relatedData, sm)
					}
				}
				invRows.Close()
			}
		}
	}

	log.Printf("[impact] chain built: %d nodes, %d edges, %d related", len(nodes), len(edges), len(relatedData))

	chainResult := map[string]any{
		"nodes": nodes,
		"edges": edges,
	}
	chainJSON, _ := json.Marshal(chainResult)
	resultsJSON, _ := json.Marshal(relatedData)

	if _, err := DB.Exec(`UPDATE assistant_messages SET result=$1, impact_links=$2 WHERE id=$3`,
		string(resultsJSON), string(chainJSON), assistantMsgID); err != nil {
		log.Printf("[impact] save result/links error: %v", err)
	}

	summary := fmt.Sprintf("**影响分析完成**\n\n- 涉及模型: %d 个\n- 关联节点: %d 个\n- 关联关系: %d 条\n- 关联数据: %d 条",
		countUniqueModels(nodes), len(nodes), len(edges), len(relatedData))
	if len(relatedData) >= maxRelated {
		summary += "\n\n> ⚠️ 关联数据量较大，仅展示部分数据。"
	}
	if len(edges) > 0 {
		summary += "\n\n**链路关系：**\n"
		for _, e := range edges {
			summary += fmt.Sprintf("- %s → (%s) → %s\n", truncateSS(e.SourceLabel, 30), e.RelationField, truncateSS(e.TargetLabel, 30))
		}
	}

	if _, err := DB.Exec(`UPDATE assistant_messages SET content=$1 WHERE id=$2`, summary, assistantMsgID); err != nil {
		log.Printf("[impact] save content error: %v", err)
	}
	if _, err := DB.Exec(`UPDATE assistant_sessions SET title=$1, updated_at=$2 WHERE id=$3`, body.Query, now, body.SessionID); err != nil {
		log.Printf("[impact] update session (done): %v", err)
	}

	SendSSE(w, flusher, "impact_chain", string(chainJSON))
	SendSSE(w, flusher, "result", string(resultsJSON))
	SendSSE(w, flusher, "content", summary)
	SendSSE(w, flusher, "done", body.SessionID)
}

// ---------- Pending Operation ----------

// @Summary      执行AI助手待处理操作
// @Description  执行AI助手生成的待处理API操作
// @Tags         AI助手
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "操作请求，包含message_id"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /assistant/execute-operation [post]
func AssistantExecutePendingOperation(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var reqBody struct {
		MessageID string `json:"message_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil || reqBody.MessageID == "" {
		JsonError(w, "message_id is required", 400)
		return
	}

	var actionData string
	err := DB.QueryRow(`SELECT action_data FROM assistant_messages WHERE id=$1 AND role='assistant' AND user_id=$2`,
		reqBody.MessageID, userID).Scan(&actionData)
	if err != nil {
		JsonError(w, "message not found", 404)
		return
	}
	if actionData == "" {
		JsonError(w, "no pending operation", 400)
		return
	}

	var op struct {
		Method  string                 `json:"method"`
		Path    string                 `json:"path"`
		Body    map[string]interface{} `json:"body"`
		APIName string                 `json:"api_name"`
		Status  string                 `json:"status"`
	}
	if err := json.Unmarshal([]byte(actionData), &op); err != nil {
		JsonError(w, "invalid action data", 500)
		return
	}
	if op.Status == "executed" {
		JsonError(w, "operation already executed", 400)
		return
	}

	base := SelfAPIBase()
	apiURL := base + op.Path

	var bodyReader io.Reader
	if op.Method == "POST" || op.Method == "PUT" {
		b, _ := json.Marshal(op.Body)
		bodyReader = strings.NewReader(string(b))
	}

	apiReq, err := http.NewRequest(op.Method, apiURL, bodyReader)
	if err != nil {
		JsonError(w, "创建请求失败", 500)
		return
	}
	if op.Method == "POST" || op.Method == "PUT" {
		apiReq.Header.Set("Content-Type", "application/json")
	}
	if auth := r.Header.Get("Authorization"); auth != "" {
		apiReq.Header.Set("Authorization", auth)
	}
	if userID != "" {
		apiReq.Header.Set("X-User-ID", userID)
	}

	hc := &http.Client{Timeout: 600 * time.Second}
	apiResp, err := hc.Do(apiReq)
	if err != nil {
		failedData, _ := json.Marshal(map[string]any{
			"method": op.Method, "path": op.Path, "body": op.Body,
			"api_name": op.APIName, "status": "failed", "error": err.Error(),
		})
		DB.Exec(`UPDATE assistant_messages SET action_data=$1, content=$2 WHERE id=$3`,
			string(failedData), "执行失败: "+err.Error(), reqBody.MessageID)
		JsonError(w, "执行失败: "+err.Error(), 500)
		return
	}
	defer apiResp.Body.Close()

	respBytes, _ := io.ReadAll(apiResp.Body)

	contentDisplay := string(respBytes)
	var prettyJSON bytes.Buffer

	reqDisplay := ""
	if op.Body != nil && len(op.Body) > 0 {
		reqBodyJSON, _ := json.MarshalIndent(op.Body, "", "  ")
		reqDisplay = "**请求参数**:\n```json\n" + string(reqBodyJSON) + "\n```\n\n"
	}

	if json.Indent(&prettyJSON, respBytes, "", "  ") == nil && prettyJSON.Len() > 0 {
		contentDisplay = "✅ 操作执行成功\n\n" + reqDisplay + "**返回结果**:\n```json\n" + prettyJSON.String() + "\n```"
	} else if len(respBytes) > 0 {
		contentDisplay = "✅ 操作执行成功\n\n" + reqDisplay + "**返回结果**:\n" + string(respBytes)
	} else {
		contentDisplay = "✅ 操作执行成功\n\n" + reqDisplay
	}

	executedData, _ := json.Marshal(map[string]any{
		"method": op.Method, "path": op.Path, "body": op.Body,
		"api_name": op.APIName, "status": "executed",
	})
	DB.Exec(`UPDATE assistant_messages SET action_data=$1, content=$2 WHERE id=$3`,
		string(executedData), contentDisplay, reqBody.MessageID)

	JsonOK(w, map[string]any{
		"success": true,
		"result":  contentDisplay,
	})
}

// @Summary      取消AI助手待处理操作
// @Description  取消AI助手生成的待处理API操作
// @Tags         AI助手
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "取消请求，包含message_id"
// @Success      200  {object}  map[string]bool
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /assistant/cancel-operation [post]
func AssistantCancelPendingOperation(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var reqBody struct {
		MessageID string `json:"message_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil || reqBody.MessageID == "" {
		JsonError(w, "message_id is required", 400)
		return
	}

	var actionData string
	err := DB.QueryRow(`SELECT action_data FROM assistant_messages WHERE id=$1 AND role='assistant' AND user_id=$2`,
		reqBody.MessageID, userID).Scan(&actionData)
	if err != nil || actionData == "" {
		JsonError(w, "operation not found", 404)
		return
	}

	var op struct {
		Status string `json:"status"`
	}
	json.Unmarshal([]byte(actionData), &op)
	if op.Status == "executed" {
		JsonError(w, "operation already executed", 400)
		return
	}

	updatedData, _ := json.Marshal(map[string]any{
		"status": "cancelled",
	})
	DB.Exec(`UPDATE assistant_messages SET action_data=$1, content=$2 WHERE id=$3`, string(updatedData), "❌ 操作已取消", reqBody.MessageID)
	JsonOK(w, map[string]bool{"success": true})
}

func countUniqueModels(nodes []AssistantChainNode) int {
	seen := map[string]bool{}
	for _, n := range nodes {
		seen[n.ModelName] = true
	}
	return len(seen)
}

// buildFieldLabelMap 从字段定义构建 {字段JSON键: 中文名称} 映射，供前端展示字段名称
func buildFieldLabelMap(fields []map[string]any) map[string]string {
	labelMap := map[string]string{}
	for _, f := range fields {
		fname, _ := f["name"].(string)
		if fname == "" {
			continue
		}
		flabel, _ := f["label"].(string)
		if flabel == "" {
			flabel = fname
		}
		labelMap[fname] = flabel
	}
	return labelMap
}

func truncateSS(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// sseEventSender 由「结构化事件目标」（如后台 run 的 assistantRunSink）实现。
// 实现了该接口的写入目标会收到 (event, data) 原样事件，而非 SSE 文本帧。
type sseEventSender interface {
	SendSSEEvent(event, data string)
}

// SendSSE 发送 Server-Sent Events。若 w 是结构化事件目标（后台 run），
// 事件写入 run 日志并广播；否则直接写出 SSE 帧（原有行为）。
func SendSSE(w http.ResponseWriter, flusher http.Flusher, event, data string) {
	if sender, ok := w.(sseEventSender); ok {
		sender.SendSSEEvent(event, data)
		return
	}
	fmt.Fprintf(w, "event: %s\n", event)
	for _, line := range strings.Split(data, "\n") {
		fmt.Fprintf(w, "data: %s\n", line)
	}
	fmt.Fprintf(w, "\n")
	flusher.Flush()
}

type AssistantChainNode struct {
	InstanceID string `json:"instance_id"`
	ModelName  string `json:"model_name"`
	Label      string `json:"label"`
}

type AssistantChainEdge struct {
	SourceInstanceID string `json:"source_instance_id"`
	SourceLabel      string `json:"source_label"`
	RelationField    string `json:"relation_field"`
	RelationType     string `json:"relation_type"`
	TargetInstanceID string `json:"target_instance_id"`
	TargetLabel      string `json:"target_label"`
}

type ModelInfo struct {
	ID                     string `json:"id"`
	ModelID                string `json:"model_id"`
	Name                   string `json:"name"`
	TableName              string `json:"table_name"`
	Fields                 string `json:"fields"`
	NullAlert              bool   `json:"null_alert"`
	NullAlertFields        string `json:"null_alert_fields"`
	NullAlertMode          string `json:"null_alert_mode"`
	NullAlertIntervalHours int    `json:"null_alert_interval_hours"`
}

// ---------- API 注册信息（迁移自 assistant-server/api_registry.go） ----------

type APIParam struct {
	Name        string `json:"name" yaml:"name"`
	Description string `json:"description" yaml:"description"`
	Required    bool   `json:"required" yaml:"required"`
}

type APIDefinition struct {
	Name        string     `json:"name" yaml:"name"`
	Description string     `json:"description" yaml:"description"`
	Method      string     `json:"method" yaml:"method"`
	Path        string     `json:"path" yaml:"path"`
	BaseURL     string     `json:"base_url,omitempty" yaml:"base_url,omitempty"`
	Params      []APIParam `json:"params,omitempty" yaml:"params,omitempty"`
}

func getAssistantModelList() ([]ModelInfo, error) {
	rows, err := DB.Query(`SELECT id, model_id, name, COALESCE(fields::text, '[]'), COALESCE(null_alert, FALSE), COALESCE(null_alert_fields::text, '[]'), COALESCE(null_alert_mode, 'repeat'), COALESCE(null_alert_interval_hours, 24) FROM model_settings ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var models []ModelInfo
	for rows.Next() {
		var m ModelInfo
		if err := rows.Scan(&m.ID, &m.ModelID, &m.Name, &m.Fields, &m.NullAlert, &m.NullAlertFields, &m.NullAlertMode, &m.NullAlertIntervalHours); err != nil {
			continue
		}
		m.TableName = m.ModelID + "_instances"
		models = append(models, m)
	}
	return models, nil
}

func callLLMWithConfig(model string, messages []map[string]string, baseURL, apiKey string, temperature float64, maxTokens int) (string, error) {
	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"stream":      false,
		"temperature": temperature,
		"max_tokens":  maxTokens,
	}
	payloadJSON, _ := json.Marshal(payload)

	apiURL := strings.TrimRight(baseURL, "/") + "/chat/completions"

	var result string
	err := retryLLM(3, 600*time.Second, func() error {
		req, err := http.NewRequest("POST", apiURL, strings.NewReader(string(payloadJSON)))
		if err != nil {
			return fmt.Errorf("create request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}

		hc := &http.Client{Transport: llmTransport, Timeout: 600 * time.Second}
		resp, err := hc.Do(req)
		if err != nil {
			return fmt.Errorf("LLM call: %w", err)
		}
		defer resp.Body.Close()

		bodyBytes, _ := io.ReadAll(resp.Body)

		if resp.StatusCode >= 400 {
			errorMsg := fmt.Sprintf("HTTP %d: %s", resp.StatusCode, string(bodyBytes))
			return fmt.Errorf("LLM call: %s", errorMsg)
		}

		var rawResult map[string]any
		if err := json.Unmarshal(bodyBytes, &rawResult); err != nil {
			return fmt.Errorf("decode response: %w, body: %s", err, string(bodyBytes))
		}

		if errMsg, ok := rawResult["error"].(map[string]any); ok {
			if m, ok := errMsg["message"].(string); ok && m != "" {
				return fmt.Errorf("%s", m)
			}
		}
		if errStr, ok := rawResult["error"].(string); ok && errStr != "" {
			return fmt.Errorf("%s", errStr)
		}

		choices, ok := rawResult["choices"].([]any)
		if !ok || len(choices) == 0 {
			return fmt.Errorf("no choices")
		}

		firstChoice, ok := choices[0].(map[string]any)
		if !ok {
			return fmt.Errorf("bad choice format")
		}

		msg, ok := firstChoice["message"].(map[string]any)
		if !ok {
			if delta, ok := firstChoice["delta"].(map[string]any); ok {
				msg = delta
			} else {
				return fmt.Errorf("no message field")
			}
		}

		content, _ := msg["content"].(string)
		content = strings.TrimSpace(content)
		content = strings.TrimPrefix(content, "```sql")
		content = strings.TrimPrefix(content, "```SQL")
		content = strings.TrimPrefix(content, "```")
		content = strings.TrimSuffix(content, "```")
		content = strings.TrimSpace(content)

		result = content
		return nil
	})
	if err != nil {
		return "", err
	}
	return result, nil
}

func generateSQLStream(w http.ResponseWriter, flusher http.Flusher, userQuery, schemaDesc string, history []map[string]string) (string, string, error) {
	schemaDesc = "以下每个模型对应一个实例表，表结构为: id (TEXT 主键), data (JSONB, 包含所有业务字段)。所有字段都必须通过 data->> 操作符访问：\n\n" +
		schemaDesc +
		"\n重要示例：\n正确: SELECT data->>'name' FROM \"ECS_instances\"\n正确: SELECT COUNT(*) FROM \"ECS_instances\" WHERE data->>'status' = 'running'\n正确: SELECT * FROM \"ECS_instances\" WHERE id = 'abc-123' (id是TEXT类型，值要加单引号)\n错误: SELECT name FROM \"ECS_instances\" (name不是独立列)\n错误: SELECT \"status\" FROM \"ECS_instances\" (status不是独立列)\n错误: SELECT * FROM \"ECS_instances\" WHERE id = 123 (id是TEXT类型，不能用整数比较)"

	systemPrompt := `思考要简短直接，快速得出结论，不要过度分析。你是一个数据库查询助手。根据用户的问题和数据库模型定义，生成一条 PostgreSQL SQL 查询语句。
	重要规则：
	1. 实例表只有 id (TEXT类型) 和 data (JSONB类型) 两列，所有业务字段都在 data 中，必须用 data->> 操作符访问。
	2. id 是 TEXT 类型，比较时必须使用单引号字符串，如 WHERE id = '123'，不能写成 WHERE id = 123。
	3. JOIN 操作时，关联字段存储在 data 中（通过 data->>'fieldName' 获取TEXT），目标表 id 也是 TEXT，直接等值比较即可。
	4. 如果关联字段存储的是其他表的 id，使用 ON (a.data->>'field') = b.id 即可，无需类型转换。
	5. 禁止使用 jsonb_each() 或 LATERAL jsonb_each()，直接使用 data->>'字段名' 即可。
	6. 禁止出现空双引号 "" 或空字符串作为字段名，这会导致 PostgreSQL 报错。
	7. 字段分两种：普通字段和"关联关系字段"（字段名形如 inverse_xxx_assoc_xxx，字段类型为 relation）。普通字段的值直接存在 data 里，直接用 data->>'字段名' 取值即可，**千万不要**为普通字段做 JOIN。只有关联关系字段才需要通过 JOIN 去其他表取展示字段。
	8. 当模型的字段列表中既有一个普通字段（如 IP网段:IPSegment，值是文本）又有一个关联关系字段（如 所属IP网段:inverse_xxx_assoc_xxx）时，用户问"某IP属于哪个IP网段/网段"，应优先直接用普通字段，例如: SELECT data->>'IPSegment' FROM "IPAddress_instances" WHERE data->>'ip' = 'xxx'。不要因为标签相似就去 JOIN 关联字段，因为很多关联关系字段（inverse_*）在数据里并没有真实赋值，JOIN 会查不到结果。
	9. 尽量先在同一个模型里找到直接存储目标信息的字段（type=string/文本），只有确认单表无法满足时才使用 JOIN。JOIN 只应在确实需要跨表取关联模型的信息时使用。

正确示例：
  SELECT * FROM "woman_instances" WHERE id = '123'
  SELECT w.* FROM "woman_instances" w JOIN "man_instances" m ON w.data->>'spouse' = m.id WHERE w.id = '123'
  SELECT data->>'name' FROM "ECS_instances" WHERE data->>'status' = 'running'

错误示例：
  SELECT name FROM "ECS_instances" (name不是独立列，会报错)
  SELECT * FROM "ECS_instances" WHERE id = 123 (id是TEXT类型，不能用整数)
  ON w.data->>'spouse' = m.id::text (不需要::text，两边都是TEXT)
  ON w.data->>'spouse'::integer = m.id (只有在确定存的是整数ID时才需要，但建议先用TEXT比较)

注意事项：
1. 表名要加双引号
2. JSONB data字段使用 ->> 操作符获取文本值，使用 -> 获取JSON值
3. 只返回SQL语句，不要任何解释
4. 如果用户没有指定具体模型，默认查询所有模型的前10条数据
5. 当用户提的问题像 云主机ID是xxx的，ID只是显示名，要参考schemaDesc中的模型字段定义，找到它的字段名，去拼接SQL
6. 如果用户问的是"模型定义"或"模型结构"，则从提示的schemaDesc中查询，返回字段解释
7. 当用户提的问题涉及到状态的行为筛选时，有效：true ，无效：false进行过滤，其余情况生成的SQL不带状态过滤
8. 遇到不确定的字段，需要参考schemaDesc中的模型字段定义
9. 当提及的问题查询的结果是特别多的情况下，要默认限制100条，其余内容省略
10.务必使用下面列出的具体表名，不要自行拼接
11.当询问的问题与平台查询无关时，直接回复不在你的工作范围内。
12.当用户询问系统/平台有多少/个模型时，直接查询model_settings表有多少条数据即多少个模型。
13.当用户询问系统/平台有多少/个隐藏模型时，直接查询model_settings表 并且条件is_hidden等于true然后统计有多少条数据即多少个隐藏模型。
14.【跨模型重复登记】同一个真实实体可能被同时登记在多个模型里（例如「主机OS」与「虚拟机」都存了 uuid 相同的同一批机器，「ESXi主机」与「宿主机」都存了 hostid 相同的同一批宿主机）。各模型的唯一字段只在本模型内校验，跨模型不校验，所以这种重复是合法存在的。因此：
   - 严禁把多个模型的条数直接相加当作总数；
   - 需要跨模型统计总数时，必须按承载同一业务标识的唯一字段去重，例如 SELECT COUNT(DISTINCT t.k) FROM (SELECT data->>'uuid' AS k FROM "HOST_instances" UNION ALL SELECT data->>'uuid' AS k FROM "VMWARE_VIRTUAL_MACHINE_instances" t2) t（各表都取同名唯一字段，空值用 WHERE data->>'uuid' IS DISTINCT FROM '' 排除）；
   - 若用户问的是某个具体模型的数量，只查该模型即可，不要去重相加；如果同时想知道全局真实台数，应在回答中说明「其中 N 条与另一模型重复登记」。
`

	messages := []map[string]string{
		{"role": "system", "content": systemPrompt},
	}
	messages = append(messages, history...)
	messages = append(messages, map[string]string{"role": "user", "content": "数据库模型信息：\n" + schemaDesc + "\n\n用户问题：" + userQuery})
	model := ThinkModel.Model
	if model == "" {
		model = AIModel.Model
	}

	content, thought, err := callLLMStream(w, flusher, model, messages,
		ThinkModel.BaseURL, ThinkModel.APIKey,
		ThinkModel.Temperature, ThinkModel.MaxTokens)
	if err != nil {
		return "", thought, err
	}
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```sql")
	content = strings.TrimPrefix(content, "```SQL")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	if content == "" {
		return "", thought, fmt.Errorf("模型返回空内容")
	}
	return content, thought, nil
}

func summarizeResults(userQuery, sqlQuery string, results []map[string]any) string {
	resultsPreview := ""
	for i, row := range results {
		if i >= 5 {
			resultsPreview += fmt.Sprintf("... 共 %d 行\n", len(results))
			break
		}
		rowJSON, _ := json.Marshal(row)
		resultsPreview += string(rowJSON) + "\n"
	}

	prompt := fmt.Sprintf(`用户问题: %s
SQL查询: %s
查询结果(前%d行):
%s
请用自然语言总结查询结果，说明数据中包含了什么信息。回答要简短直接，快速得出结论，不要过度分析，不要重复SQL语句。如果结果中包含代码内容(content字段)，请在总结中使用代码块(三个反引号)展示代码内容。`, userQuery, sqlQuery, min(5, len(results)), resultsPreview)

	messages := []map[string]string{
		{"role": "system", "content": "思考要简短直接，快速得出结论，不要过度分析。你是一个数据查询助手，用简洁的中文总结数据库查询结果。当涉及到代码内容时，请使用 ``` 代码块包裹代码。对关键数据（如数量、名称、状态、ID等）使用 **加粗** 标记突出显示，但不要对查询行数、示例字样等无关信息加粗。"},
		{"role": "user", "content": prompt},
	}

	model := SummarizeModel.Model
	if model == "" {
		model = ThinkModel.Model
	}
	baseURL := SummarizeModel.BaseURL
	if baseURL == "" {
		baseURL = ThinkModel.BaseURL
	}
	apiKey := SummarizeModel.APIKey
	if apiKey == "" {
		apiKey = ThinkModel.APIKey
	}
	temperature := SummarizeModel.Temperature
	maxTokens := SummarizeModel.MaxTokens

	content, err := callLLMWithConfig(model, messages, baseURL, apiKey, temperature, maxTokens)
	if err != nil {
		return fmt.Sprintf("查询到 %d 条结果", len(results))
	}
	return strings.TrimSpace(content)
}

func callLLMStream(w http.ResponseWriter, flusher http.Flusher, model string, messages []map[string]string, baseURL, apiKey string, temperature float64, maxTokens int) (string, string, error) {
	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"stream":      true,
		"temperature": temperature,
		"max_tokens":  maxTokens,
	}
	payloadJSON, _ := json.Marshal(payload)

	apiURL := strings.TrimRight(baseURL, "/") + "/chat/completions"

	var resp *http.Response
	err := retryLLM(3, 600*time.Second, func() error {
		req, err := http.NewRequest("POST", apiURL, strings.NewReader(string(payloadJSON)))
		if err != nil {
			return fmt.Errorf("create request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}

		hc := &http.Client{Transport: llmTransport, Timeout: 600 * time.Second}
		resp, err = hc.Do(req)
		if err != nil {
			return fmt.Errorf("LLM call: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	contentType := resp.Header.Get("Content-Type")
	if strings.Contains(contentType, "application/json") {
		bodyBytes, _ := io.ReadAll(resp.Body)
		var rawResult map[string]any
		if err := json.Unmarshal(bodyBytes, &rawResult); err == nil {
			if errMsg, ok := rawResult["error"].(map[string]any); ok {
				if m, ok := errMsg["message"].(string); ok && m != "" {
					return "", "", fmt.Errorf("%s", m)
				}
			}
			if errStr, ok := rawResult["error"].(string); ok && errStr != "" {
				return "", "", fmt.Errorf("%s", errStr)
			}
		}
		return "", "", fmt.Errorf("unexpected response: %s", string(bodyBytes))
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var fullContent string
	var fullThought string
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}

		var chunk map[string]any
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}

		choices, _ := chunk["choices"].([]any)
		if len(choices) == 0 {
			continue
		}
		first, _ := choices[0].(map[string]any)
		delta, _ := first["delta"].(map[string]any)
		if delta == nil {
			continue
		}

		if rc, ok := delta["reasoning_content"].(string); ok && rc != "" {
			fullThought += rc
			SendSSE(w, flusher, "thought_chunk", rc)
		}
		if rc, ok := delta["reasoning"].(string); ok && rc != "" {
			fullThought += rc
			SendSSE(w, flusher, "thought_chunk", rc)
		}
		if c, ok := delta["content"].(string); ok && c != "" {
			fullContent += c
		}
	}

	return fullContent, fullThought, nil
}

// fixSql 自动修复 AI 生成 SQL 中的常见类型问题
func fixSql(query string) string {
	reID := regexp.MustCompile(`(\b(?:id|\.id)\s*=\s*)(\d+)(\s|$)`)
	query = reID.ReplaceAllString(query, `${1}'${2}'${3}`)

	reCastText := regexp.MustCompile(`(=|\s+)(\w+\.id)::text\b`)
	query = reCastText.ReplaceAllString(query, `${1}${2}`)

	reBadCast := regexp.MustCompile(`data->>'([^']+)'::(\w+)`)
	query = reBadCast.ReplaceAllString(query, `(data->>'${1}')::${2}`)

	reInstances := regexp.MustCompile(`"([A-Za-z]+_[Ii]nstances)"|([A-Za-z]+_[Ii]nstances)`)
	query = reInstances.ReplaceAllStringFunc(query, func(m string) string {
		if strings.HasPrefix(m, `"`) {
			return m
		}
		return `"` + m + `"`
	})

	// 最后修复错误的引号分隔标识符，如 "VMWARE_"VCENTER_instances"" → "VMWARE_VCENTER_instances"
	// 以及 "TABLENAME"" → "TABLENAME"。必须放在最后，避免后续步骤重新破坏引号。
	reFixIdent := regexp.MustCompile(`"([A-Za-z0-9_]+)"([A-Za-z0-9_]*)"*`)
	query = reFixIdent.ReplaceAllString(query, `"${1}${2}"`)

	return query
}

// retrySQLWithLLM 将执行错误反馈给 LLM，让 LLM 修正 SQL
func retrySQLWithLLM(originalSQL, execError, schemaDesc string) (string, error) {
	prompt := fmt.Sprintf(`以下 SQL 查询执行失败：

%s

错误信息：
%s

数据库模型信息：
%s

	请修正上述 SQL 语句。注意：
	- id 是 TEXT 类型，比较时必须用单引号：WHERE id = '123'
	- data->>'field' 返回 TEXT，与其他列比较时注意类型匹配
	- JOIN 条件中 data->>'field' = other_table.id 即可，无需 ::text 转换
	- 表名必须用双引号括起来以保留大小写，如 "ECS_instances" 而不是 ECS_instances
	- 不要出现空双引号 ""（零长度定界标识符）
	- 只返回修正后的 SQL 语句，不要任何解释，不要把错误信息拼接到 SQL 中`,
		originalSQL, execError, schemaDesc)

	messages := []map[string]string{
		{"role": "system", "content": "你是一个 PostgreSQL SQL 专家，负责修正 SQL 查询语句。"},
		{"role": "user", "content": prompt},
	}

	content, err := callLLMWithConfig(AIModel.Model, messages,
		AIModel.BaseURL, AIModel.APIKey,
		AIModel.Temperature, AIModel.MaxTokens)
	if err != nil {
		return "", err
	}

	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```sql")
	content = strings.TrimPrefix(content, "```SQL")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	if content == "" || content == originalSQL {
		return "", fmt.Errorf("LLM 返回空或未修改")
	}

	if strings.Contains(content, execError) {
		return "", fmt.Errorf("LLM 修正后的 SQL 包含错误信息，拒绝使用")
	}

	if strings.Contains(content, `""`) {
		return "", fmt.Errorf("LLM 修正后的 SQL 仍有空双引号")
	}

	log.Printf("[sql-retry] LLM corrected:\n  before: %s\n  after:  %s", originalSQL, content)
	return content, nil
}

func retryEmptySQLWithLLM(originalSQL, userQuery, schemaDesc string) (string, error) {
	prompt := fmt.Sprintf(`以下 SQL 查询成功执行，但没有返回任何数据：

SQL：
%s

用户问题：
%s

数据库模型信息：
%s

	请判断为什么查询结果为空，并重新生成一条能查到数据的 SQL。特别注意：
	- 很多字段是"关联关系字段"（字段名形如 inverse_xxx_assoc_xxx，字段类型为 relation），这类字段在数据里往往没有实际赋值，通过它 JOIN 会查不到结果。
	- 答案很可能已经直接存在某个普通字段（type=string）里，直接用 data->>'字段名' 取值即可，不需要 JOIN。
	- 例如用户问"某IP属于哪个IP网段"，若模型里有普通字段 IP网段:IPSegment（值是如 10.106.100.0 的文本），应改写为：SELECT data->>'IPSegment' FROM "IPAddress_instances" WHERE data->>'ip' = '<ip>'
	- 只在确认确实需要跨表取关联信息时才保留 JOIN。
	- 只返回修正后的 SQL 语句，不要任何解释。`,
		originalSQL, userQuery, schemaDesc)

	messages := []map[string]string{
		{"role": "system", "content": "你是一个 PostgreSQL SQL 专家，负责修正因空 JOIN 导致查询无结果的 SQL 语句。"},
		{"role": "user", "content": prompt},
	}

	content, err := callLLMWithConfig(AIModel.Model, messages,
		AIModel.BaseURL, AIModel.APIKey,
		AIModel.Temperature, AIModel.MaxTokens)
	if err != nil {
		return "", err
	}

	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```sql")
	content = strings.TrimPrefix(content, "```SQL")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	if content == "" || content == originalSQL {
		return "", fmt.Errorf("LLM 返回空或未修改")
	}
	if strings.Contains(content, `""`) {
		return "", fmt.Errorf("LLM 修正后的 SQL 仍有空双引号")
	}
	log.Printf("[sql-empty-retry] LLM returned:\n  before: %s\n  after:  %s", originalSQL, content)
	return content, nil
}

func executeAssistantSQL(query string) ([]map[string]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	rows, err := DB.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	var results []map[string]any
	for rows.Next() {
		values := make([]any, len(columns))
		valuePtrs := make([]any, len(columns))
		for i := range columns {
			valuePtrs[i] = &values[i]
		}

		if err := rows.Scan(valuePtrs...); err != nil {
			continue
		}

		row := make(map[string]any)
		for i, col := range columns {
			val := values[i]
			switch v := val.(type) {
			case []byte:
				var parsed any
				if err := json.Unmarshal(v, &parsed); err == nil {
					row[col] = parsed
				} else {
					row[col] = string(v)
				}
			case time.Time:
				row[col] = v.Format(time.RFC3339)
			default:
				row[col] = v
			}
		}
		results = append(results, row)
	}

	if results == nil {
		results = []map[string]any{}
	}
	return results, nil
}
