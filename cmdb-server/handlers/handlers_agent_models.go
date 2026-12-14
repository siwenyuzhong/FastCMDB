package handlers

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// AgentModelScript 表示为某个 agent 配置的一个模型采集脚本。
type AgentModelScript struct {
	ID                string `json:"id"`
	AgentID           string `json:"agent_id"`
	ModelDefinitionID string `json:"model_definition_id"`
	ModelID           string `json:"model_id"`
	ModelName         string `json:"model_name"`
	ScriptName        string `json:"script_name"`
	Content           string `json:"content"`
	Enabled           bool   `json:"enabled"`
	Synced            bool   `json:"synced"`
	SyncedAt          string `json:"synced_at,omitempty"`
	UpdatedAt         string `json:"updated_at,omitempty"`
}

var scriptUnsafeChars = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

// resolveAgentIdentity 由 id / agent_id 解析出 agent 的 agent_id（机器唯一标识）与 ip。
func resolveAgentIdentity(ctx context.Context, idOrAgentID string) (agentID, ip string, err error) {
	err = DB.QueryRowContext(ctx,
		`SELECT agent_id, ip FROM agents WHERE id = $1 OR agent_id = $1 LIMIT 1`, idOrAgentID).Scan(&agentID, &ip)
	return
}

// resolveModelForScript 由 model_settings 主键 id 加载模型定义。
func resolveModelForScript(ctx context.Context, modelDefID string) (*ModelSetting, error) {
	var m ModelSetting
	err := DB.QueryRowContext(ctx,
		`SELECT id, COALESCE(user_id,''), COALESCE(model_id,''), COALESCE(name,''), COALESCE(fields,'[]'::jsonb)
		 FROM model_settings WHERE id = $1`, modelDefID).
		Scan(&m.ID, &m.UserID, &m.ModelID, &m.Name, &m.Fields)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// modelLookupErrMessage 区分“模型不存在”与底层查询错误，便于排查。
func modelLookupErrMessage(err error) string {
	if errors.Is(err, sql.ErrNoRows) {
		return "模型不存在"
	}
	return "查询模型失败: " + err.Error()
}

// modelScriptToken 返回用于脚本 "model" 字段与文件名的业务标识（优先 model_id，回退 name）。
func modelScriptToken(m *ModelSetting) string {
	if s := strings.TrimSpace(m.ModelID); s != "" {
		return s
	}
	return strings.TrimSpace(m.Name)
}

func sanitizeScriptName(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		token = "model"
	}
	token = scriptUnsafeChars.ReplaceAllString(token, "_")
	token = strings.Trim(token, "._-")
	if token == "" {
		token = "model"
	}
	return "collect_" + token + ".py"
}

// scriptContentHash 计算内容的 sha256（hex），用于 agent 与服务端比对同步状态。
func scriptContentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// generateModelCollectScript 依据模型字段生成采集脚本模板，把模型字段初始化进 datas。
func generateModelCollectScript(m *ModelSetting) string {
	token := modelScriptToken(m)
	fields := parseFields(m.Fields)

	var lines []string
	var commentFields []string
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		fname := strings.TrimSpace(toStr(f["name"]))
		if fname == "" || IsSystemField(fname) {
			continue
		}
		ftype := toStr(f["type"])
		label := toStr(f["label"])
		if label == "" {
			label = fname
		}
		unique := toBool(f["unique"])
		tags := ftype
		if unique {
			tags += ", unique"
		}
		commentFields = append(commentFields, fmt.Sprintf("#   %-24s # %s (%s)", fname+":", label, tags))
		lines = append(lines, fmt.Sprintf("            %s: %s,", pyQuote(fname), pyDefaultValue(f)))
	}

	fieldBody := strings.Join(lines, "\n")
	if fieldBody == "" {
		fieldBody = "            # TODO: 按模型字段填充，例如 \"name\": \"\","
	}
	fieldComments := strings.Join(commentFields, "\n")
	if fieldComments == "" {
		fieldComments = "#   (该模型暂无自定义字段)"
	}

	var b strings.Builder
	b.WriteString("#!/usr/bin/env python3\n")
	b.WriteString("# -*- coding: utf-8 -*-\n")
	b.WriteString("#\n")
	b.WriteString(fmt.Sprintf("# 模型采集脚本：%s (model_id: %s)\n", m.Name, token))
	b.WriteString("# 由 CMDB 自动生成，字段名与模型定义保持一致，请在 collect() 中实现采集逻辑。\n")
	b.WriteString("#\n")
	b.WriteString("# 输出格式：{\"model\": \"" + token + "\", \"datas\": [ {<字段>: <值>, ...}, ... ]}\n")
	b.WriteString("# datas 中每个 dict 是模型的一个实例；status/creator/createTime/maintainer/updated_at\n")
	b.WriteString("# 为系统字段，入库时自动填充，无需在脚本中输出。\n")
	b.WriteString("#\n")
	b.WriteString("# 模型字段：\n")
	b.WriteString(fieldComments + "\n")
	b.WriteString("\n")
	b.WriteString("import json\n")
	b.WriteString("\n")
	b.WriteString("\n")
	b.WriteString("def collect():\n")
	b.WriteString("    \"\"\"返回模型实例列表(list[dict])。下面是按模型字段初始化的模板，请实现真实采集逻辑。\"\"\"\n")
	b.WriteString("    return [\n")
	b.WriteString("        {\n")
	b.WriteString(fieldBody + "\n")
	b.WriteString("        },\n")
	b.WriteString("    ]\n")
	b.WriteString("\n")
	b.WriteString("\n")
	b.WriteString("def main():\n")
	b.WriteString("    result = {\n")
	b.WriteString(fmt.Sprintf("        \"model\": %s,\n", pyQuote(token)))
	b.WriteString("        \"datas\": collect(),\n")
	b.WriteString("    }\n")
	b.WriteString("    print(json.dumps(result, ensure_ascii=False))\n")
	b.WriteString("\n")
	b.WriteString("\n")
	b.WriteString("if __name__ == \"__main__\":\n")
	b.WriteString("    main()\n")
	return b.String()
}

// pyQuote 把字符串安全地输出为 python 双引号字面量。
func pyQuote(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	s = strings.ReplaceAll(s, "\n", "\\n")
	return "\"" + s + "\""
}

// pyDefaultValue 按字段类型给出一个初始占位值（python 字面量）。
func pyDefaultValue(f map[string]any) string {
	ftype := toStr(f["type"])
	if dv, ok := f["default_value"]; ok && dv != nil && toStr(dv) != "" {
		switch ftype {
		case "number", "float":
			return toStr(dv)
		case "boolean":
			if toBool(dv) {
				return "True"
			}
			return "False"
		default:
			return pyQuote(toStr(dv))
		}
	}
	switch ftype {
	case "number", "float":
		return "0"
	case "boolean":
		return "False"
	case "json", "struct", "array":
		return "[]"
	default:
		return "\"\""
	}
}

// ListCollectibleModels 返回可选择的模型列表（供前端下拉框）。
func ListCollectibleModels(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	rows, err := DB.QueryContext(ctx,
		`SELECT id, COALESCE(model_id,''), COALESCE(name,'') FROM model_settings ORDER BY name`)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type option struct {
		ID      string `json:"id"`
		ModelID string `json:"model_id"`
		Name    string `json:"name"`
	}
	var out []option
	for rows.Next() {
		var o option
		if err := rows.Scan(&o.ID, &o.ModelID, &o.Name); err != nil {
			JsonError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		out = append(out, o)
	}
	if out == nil {
		out = []option{}
	}
	JsonOK(w, map[string]any{"models": out})
}

// GetAgentModelScriptTemplate 依据所选模型生成采集脚本模板（不落库，供前端预览编辑）。
func GetAgentModelScriptTemplate(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	modelDefID := strings.TrimSpace(r.URL.Query().Get("model_definition_id"))
	if modelDefID == "" {
		JsonError(w, "model_definition_id is required", http.StatusBadRequest)
		return
	}
	m, err := resolveModelForScript(ctx, modelDefID)
	if err != nil {
		JsonError(w, modelLookupErrMessage(err), http.StatusNotFound)
		return
	}
	JsonOK(w, map[string]any{
		"model_definition_id": m.ID,
		"model_id":            modelScriptToken(m),
		"model_name":          m.Name,
		"script_name":         sanitizeScriptName(modelScriptToken(m)),
		"content":             generateModelCollectScript(m),
	})
}

// ListAgentModelScripts 返回该 agent 已配置的模型采集脚本列表。
func ListAgentModelScripts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	agentID, _, err := resolveAgentIdentity(ctx, mux.Vars(r)["id"])
	if err != nil {
		JsonError(w, "agent not found", http.StatusNotFound)
		return
	}

	rows, err := DB.QueryContext(ctx,
		`SELECT id, agent_id, model_definition_id, model_id, model_name, script_name, content, enabled, synced,
		        COALESCE(synced_at::text,''), COALESCE(updated_at::text,'')
		 FROM agent_model_scripts WHERE agent_id = $1 ORDER BY updated_at DESC`, agentID)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	out := []AgentModelScript{}
	for rows.Next() {
		var s AgentModelScript
		if err := rows.Scan(&s.ID, &s.AgentID, &s.ModelDefinitionID, &s.ModelID, &s.ModelName,
			&s.ScriptName, &s.Content, &s.Enabled, &s.Synced, &s.SyncedAt, &s.UpdatedAt); err != nil {
			JsonError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		out = append(out, s)
	}
	JsonOK(w, map[string]any{"scripts": out, "total": len(out)})
}

// UpsertAgentModelScript 新增/更新某个模型的采集脚本；content 为空时自动生成模板。
func UpsertAgentModelScript(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	agentID, _, err := resolveAgentIdentity(ctx, mux.Vars(r)["id"])
	if err != nil {
		JsonError(w, "agent not found", http.StatusNotFound)
		return
	}

	var body struct {
		ModelDefinitionID string `json:"model_definition_id"`
		Content           string `json:"content"`
		Enabled           *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid payload", http.StatusBadRequest)
		return
	}
	body.ModelDefinitionID = strings.TrimSpace(body.ModelDefinitionID)
	if body.ModelDefinitionID == "" {
		JsonError(w, "model_definition_id is required", http.StatusBadRequest)
		return
	}

	m, err := resolveModelForScript(ctx, body.ModelDefinitionID)
	if err != nil {
		JsonError(w, modelLookupErrMessage(err), http.StatusNotFound)
		return
	}

	content := body.Content
	if strings.TrimSpace(content) == "" {
		content = generateModelCollectScript(m)
	}
	token := modelScriptToken(m)
	scriptName := sanitizeScriptName(token)
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}

	var existingID string
	derr := DB.QueryRowContext(ctx,
		`SELECT id FROM agent_model_scripts WHERE agent_id = $1 AND model_definition_id = $2`,
		agentID, m.ID).Scan(&existingID)

	if derr == sql.ErrNoRows {
		newID := uuid.New().String()
		_, err = DB.ExecContext(ctx,
			`INSERT INTO agent_model_scripts (id, agent_id, model_definition_id, model_id, model_name, script_name, content, enabled, synced, created_at, updated_at)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,FALSE,NOW(),NOW())`,
			newID, agentID, m.ID, token, m.Name, scriptName, content, enabled)
	} else if derr == nil {
		_, err = DB.ExecContext(ctx,
			`UPDATE agent_model_scripts SET model_id=$3, model_name=$4, script_name=$5, content=$6, enabled=$7, synced=FALSE, updated_at=NOW() WHERE id=$1 AND agent_id=$2`,
			existingID, agentID, token, m.Name, scriptName, content, enabled)
	} else {
		JsonError(w, derr.Error(), http.StatusInternalServerError)
		return
	}
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	JsonOK(w, map[string]any{
		"ok":          true,
		"agent_id":    agentID,
		"script_name": scriptName,
		"content":     content,
		"message":     "已保存，Agent 将在下次心跳时下发到 models 目录",
	})
}

// DeleteAgentModelScript 删除某模型采集脚本；agent 会在下次心跳时移除对应文件。
func DeleteAgentModelScript(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	agentID, _, err := resolveAgentIdentity(ctx, mux.Vars(r)["id"])
	if err != nil {
		JsonError(w, "agent not found", http.StatusNotFound)
		return
	}
	script := strings.TrimSpace(mux.Vars(r)["script"])
	if script == "" {
		JsonError(w, "script name is required", http.StatusBadRequest)
		return
	}

	res, err := DB.ExecContext(ctx,
		`DELETE FROM agent_model_scripts WHERE agent_id = $1 AND (script_name = $2 OR model_definition_id = $2)`,
		agentID, script)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		JsonError(w, "script not found", http.StatusNotFound)
		return
	}
	JsonOK(w, map[string]any{"ok": true})
}

// fetchAgentModelScripts 供心跳下发使用：返回该 agent 需要采集的脚本（仅 enabled）。
func fetchAgentModelScripts(ctx context.Context, agentID string) []ModelScriptBrief {
	rows, err := DB.QueryContext(ctx,
		`SELECT script_name, content FROM agent_model_scripts WHERE agent_id = $1 AND enabled = TRUE ORDER BY script_name`, agentID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []ModelScriptBrief
	for rows.Next() {
		var s ModelScriptBrief
		if err := rows.Scan(&s.Name, &s.Content); err != nil {
			continue
		}
		out = append(out, s)
	}
	return out
}

// markScriptsSynced 依据 agent 上报的实际脚本状态（name+hash）更新同步标记。
// agent 上报的 hash 为内容 sha256 的前 12 位十六进制。
func markScriptsSynced(ctx context.Context, agentID string, state []ModelScriptState) {
	remote := make(map[string]string, len(state))
	for _, s := range state {
		remote[s.Name] = strings.ToLower(strings.TrimSpace(s.Hash))
	}

	rows, err := DB.QueryContext(ctx,
		`SELECT id, script_name, content FROM agent_model_scripts WHERE agent_id = $1`, agentID)
	if err != nil {
		return
	}
	type sc struct{ id, name, content string }
	var scs []sc
	for rows.Next() {
		var s sc
		if err := rows.Scan(&s.id, &s.name, &s.content); err == nil {
			scs = append(scs, s)
		}
	}
	rows.Close()

	for _, s := range scs {
		wantHash := scriptContentHash(s.content)
		gotHash := remote[s.name]
		if gotHash != "" && (gotHash == wantHash || strings.HasPrefix(wantHash, gotHash)) {
			DB.ExecContext(ctx, `UPDATE agent_model_scripts SET synced=TRUE, synced_at=NOW() WHERE id=$1`, s.id)
		} else {
			DB.ExecContext(ctx, `UPDATE agent_model_scripts SET synced=FALSE WHERE id=$1`, s.id)
		}
	}
}
