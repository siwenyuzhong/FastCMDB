package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type ModelTopology struct {
	ID           string          `json:"id"`
	InstanceID   string          `json:"instance_id"`
	Name         string          `json:"name"`
	Nodes        json.RawMessage `json:"nodes" swaggerignore:"true"`
	Edges        json.RawMessage `json:"edges" swaggerignore:"true"`
	CanvasOffset json.RawMessage `json:"canvas_offset" swaggerignore:"true"`
	CanvasScale  float64         `json:"canvas_scale"`
	CreatedBy    string          `json:"created_by"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// @Summary      获取拓扑列表
// @Description  获取指定实例关联的所有拓扑图
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        instance_id  query     string  true  "实例 ID"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-topologies [get]
func ListTopologies(w http.ResponseWriter, r *http.Request) {
	instanceID := r.URL.Query().Get("instance_id")
	if instanceID == "" {
		JsonError(w, "instance_id is required", http.StatusBadRequest)
		return
	}

	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, instance_id, name, nodes, edges, COALESCE(canvas_offset, '{"x":0,"y":0}'), COALESCE(canvas_scale, 1.0), created_by, created_at, updated_at
		 FROM model_topologies WHERE instance_id = $1 ORDER BY created_at DESC`, instanceID)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var items []ModelTopology
	for rows.Next() {
		var t ModelTopology
		if err := rows.Scan(&t.ID, &t.InstanceID, &t.Name, &t.Nodes, &t.Edges, &t.CanvasOffset, &t.CanvasScale, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt); err != nil {
			JsonError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		items = append(items, t)
	}
	if items == nil {
		items = []ModelTopology{}
	}
	JsonOK(w, map[string]any{"items": items})
}

// @Summary      获取拓扑详情
// @Description  根据 ID 获取单个拓扑图详情
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "拓扑 ID"
// @Success      200  {object}  ModelTopology
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-topologies/{id} [get]
func GetTopology(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var t ModelTopology
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, instance_id, name, nodes, edges, COALESCE(canvas_offset, '{"x":0,"y":0}'), COALESCE(canvas_scale, 1.0), created_by, created_at, updated_at
		 FROM model_topologies WHERE id = $1`, id).Scan(
		&t.ID, &t.InstanceID, &t.Name, &t.Nodes, &t.Edges, &t.CanvasOffset, &t.CanvasScale, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		JsonError(w, "not found", http.StatusNotFound)
		return
	}
	JsonOK(w, t)
}

// @Summary      创建拓扑
// @Description  创建新的拓扑图
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "拓扑配置: {instance_id, name, nodes, edges, canvas_offset, canvas_scale}"
// @Success      200   {object}  ModelTopology
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-topologies [post]
func CreateTopology(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InstanceID   string          `json:"instance_id"`
		Name         string          `json:"name"`
		Nodes        json.RawMessage `json:"nodes"`
		Edges        json.RawMessage `json:"edges"`
		CanvasOffset json.RawMessage `json:"canvas_offset"`
		CanvasScale  float64         `json:"canvas_scale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", http.StatusBadRequest)
		return
	}
	if body.InstanceID == "" || body.Name == "" {
		JsonError(w, "instance_id and name are required", http.StatusBadRequest)
		return
	}
	if body.Nodes == nil {
		body.Nodes = json.RawMessage(`[]`)
	}
	if body.Edges == nil {
		body.Edges = json.RawMessage(`[]`)
	}
	if body.CanvasOffset == nil {
		body.CanvasOffset = json.RawMessage(`{"x":0,"y":0}`)
	}
	if body.CanvasScale == 0 {
		body.CanvasScale = 1.0
	}

	id := uuid.New().String()
	userID := GetUserID(r)
	now := time.Now()

	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO model_topologies (id, instance_id, name, nodes, edges, canvas_offset, canvas_scale, created_by, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		id, body.InstanceID, body.Name, body.Nodes, body.Edges, body.CanvasOffset, body.CanvasScale, userID, now, now)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	JsonOK(w, ModelTopology{
		ID: id, InstanceID: body.InstanceID, Name: body.Name,
		Nodes: body.Nodes, Edges: body.Edges,
		CanvasOffset: body.CanvasOffset, CanvasScale: body.CanvasScale,
		CreatedBy: userID, CreatedAt: now, UpdatedAt: now,
	})
}

// @Summary      更新拓扑
// @Description  更新已有拓扑图的名称、节点、边等配置
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "拓扑 ID"
// @Param        body  body      object  true  "更新内容: {name, nodes, edges, canvas_offset, canvas_scale}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-topologies/{id} [put]
func UpdateTopology(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Name         string          `json:"name"`
		Nodes        json.RawMessage `json:"nodes"`
		Edges        json.RawMessage `json:"edges"`
		CanvasOffset json.RawMessage `json:"canvas_offset"`
		CanvasScale  float64         `json:"canvas_scale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", http.StatusBadRequest)
		return
	}

	var existingName string
	err := DB.QueryRowContext(r.Context(), `SELECT name FROM model_topologies WHERE id = $1`, id).Scan(&existingName)
	if err != nil {
		JsonError(w, "not found", http.StatusNotFound)
		return
	}

	name := existingName
	if body.Name != "" {
		name = body.Name
	}
	nodes := body.Nodes
	if nodes == nil {
		nodes = json.RawMessage(`[]`)
	}
	edges := body.Edges
	if edges == nil {
		edges = json.RawMessage(`[]`)
	}
	canvasOffset := body.CanvasOffset
	if canvasOffset == nil {
		canvasOffset = json.RawMessage(`{"x":0,"y":0}`)
	}
	canvasScale := body.CanvasScale
	if canvasScale == 0 {
		canvasScale = 1.0
	}

	_, err = DB.ExecContext(r.Context(),
		`UPDATE model_topologies SET name=$1, nodes=$2, edges=$3, canvas_offset=$4, canvas_scale=$5, updated_at=$6 WHERE id=$7`,
		name, nodes, edges, canvasOffset, canvasScale, time.Now(), id)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	JsonOK(w, map[string]any{"id": id, "name": name})
}

// @Summary      删除拓扑
// @Description  根据 ID 删除指定拓扑图
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "拓扑 ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-topologies/{id} [delete]
func DeleteTopology(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	res, err := DB.ExecContext(r.Context(), `DELETE FROM model_topologies WHERE id = $1`, id)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		JsonError(w, "not found", http.StatusNotFound)
		return
	}
	JsonOK(w, map[string]any{"deleted": true})
}
