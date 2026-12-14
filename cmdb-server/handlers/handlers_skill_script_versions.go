package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// ScriptVersion 是脚本的一次版本快照。
// InputParams/OutputParams 为空串表示该版本入库时还没有参数快照（存量数据），
// 与 '[]'（该版本明确配置为空参数）含义不同，消费方要区分对待。
type ScriptVersion struct {
	ID           string `json:"id"`
	ScriptID     string `json:"script_id"`
	Version      string `json:"version"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	Content      string `json:"content"`
	Description  string `json:"description"`
	InputParams  string `json:"input_params"`
	OutputParams string `json:"output_params"`
	CreatedAt    string `json:"created_at"`
}

// @Summary      获取脚本版本列表
// @Description  获取指定脚本的全部版本列表
// @Tags         脚本
// @Produce      json
// @Param        script_id  path  string  true  "脚本ID"
// @Success      200  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]string
// @Router       /scripts/{script_id}/versions [get]
func ListScriptVersions(w http.ResponseWriter, r *http.Request) {
	scriptID := mux.Vars(r)["script_id"]

	var total int
	DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM script_versions WHERE script_id=$1`, scriptID).Scan(&total)

	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, script_id, version, COALESCE(name,''), COALESCE(type,'python'), content, COALESCE(description,''),
			COALESCE(input_params,''), COALESCE(output_params,''), created_at
		 FROM script_versions WHERE script_id=$1 ORDER BY created_at DESC`, scriptID)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()

	var items []ScriptVersion
	for rows.Next() {
		var sv ScriptVersion
		var createdAt time.Time
		if err := rows.Scan(&sv.ID, &sv.ScriptID, &sv.Version, &sv.Name, &sv.Type, &sv.Content, &sv.Description,
			&sv.InputParams, &sv.OutputParams, &createdAt); err != nil {
			continue
		}
		sv.CreatedAt = createdAt.Format(time.RFC3339)
		items = append(items, sv)
	}
	if items == nil {
		items = []ScriptVersion{}
	}

	writeJSON(w, 200, map[string]interface{}{
		"items": items,
		"total": total,
	})
}

// @Summary      创建脚本版本
// @Description  为指定脚本创建新版本
// @Tags         脚本
// @Accept       json
// @Produce      json
// @Param        script_id  path   string              true  "脚本ID"
// @Param        body       body   object              true  "版本信息 (name, type, content, description, input_params, output_params)"
// @Success      201        {object}  ScriptVersion
// @Failure      400        {object}  map[string]string
// @Failure      500        {object}  map[string]string
// @Router       /scripts/{script_id}/versions [post]
func CreateScriptVersion(w http.ResponseWriter, r *http.Request) {
	scriptID := mux.Vars(r)["script_id"]
	var body struct {
		Name         string `json:"name"`
		Type         string `json:"type"`
		Content      string `json:"content"`
		Description  string `json:"description"`
		InputParams  string `json:"input_params"`
		OutputParams string `json:"output_params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "参数错误"})
		return
	}
	if body.Content == "" {
		writeJSON(w, 400, map[string]string{"error": "脚本内容不能为空"})
		return
	}
	if body.Type == "" {
		body.Type = "python"
	}
	// 参数配置为空时统一落 '[]'，避免版本表里混用 ''/NULL/'[]' 三种「无参数」表示，
	// 前端恢复版本时也要靠它和当前脚本参数区分「这一版确实没有参数」。
	if body.InputParams == "" {
		body.InputParams = "[]"
	}
	if body.OutputParams == "" {
		body.OutputParams = "[]"
	}

	now := time.Now().UTC()
	version := "v" + now.Format("20060102150405")
	sv := ScriptVersion{
		ID:           uuid.New().String(),
		ScriptID:     scriptID,
		Version:      version,
		Name:         body.Name,
		Type:         body.Type,
		Content:      body.Content,
		Description:  body.Description,
		InputParams:  body.InputParams,
		OutputParams: body.OutputParams,
		CreatedAt:    now.Format(time.RFC3339),
	}

	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO script_versions (id, script_id, version, name, type, content, description, input_params, output_params, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		sv.ID, sv.ScriptID, sv.Version, sv.Name, sv.Type, sv.Content, sv.Description, sv.InputParams, sv.OutputParams, now)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, 201, sv)
}

// @Summary      获取脚本版本详情
// @Description  根据版本ID获取单个脚本版本详情
// @Tags         脚本
// @Produce      json
// @Param        script_id   path  string  true  "脚本ID"
// @Param        version_id  path  string  true  "版本ID"
// @Success      200  {object}  ScriptVersion
// @Failure      404  {object}  map[string]string
// @Router       /scripts/{script_id}/versions/{version_id} [get]
func GetScriptVersion(w http.ResponseWriter, r *http.Request) {
	versionID := mux.Vars(r)["version_id"]

	var sv ScriptVersion
	var createdAt time.Time
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, script_id, version, COALESCE(name,''), COALESCE(type,'python'), content, COALESCE(description,''),
			COALESCE(input_params,''), COALESCE(output_params,''), created_at
		 FROM script_versions WHERE id=$1`, versionID).
		Scan(&sv.ID, &sv.ScriptID, &sv.Version, &sv.Name, &sv.Type, &sv.Content, &sv.Description,
			&sv.InputParams, &sv.OutputParams, &createdAt)
	if err != nil {
		if err == sql.ErrNoRows {
			writeJSON(w, 404, map[string]string{"error": "版本不存在"})
		} else {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
		}
		return
	}
	sv.CreatedAt = createdAt.Format(time.RFC3339)

	writeJSON(w, 200, sv)
}

// @Summary      删除脚本版本
// @Description  根据版本ID删除指定脚本版本
// @Tags         脚本
// @Param        script_id   path  string  true  "脚本ID"
// @Param        version_id  path  string  true  "版本ID"
// @Success      200  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /scripts/{script_id}/versions/{version_id} [delete]
func DeleteScriptVersion(w http.ResponseWriter, r *http.Request) {
	versionID := mux.Vars(r)["version_id"]

	result, err := DB.ExecContext(r.Context(), `DELETE FROM script_versions WHERE id=$1`, versionID)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		writeJSON(w, 404, map[string]string{"error": "版本不存在"})
		return
	}

	writeJSON(w, 200, map[string]string{"message": "删除成功"})
}
