package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// GraphJoinCondition 链路相邻模型间的关联条件：本端字段 运算符 对端字段
type GraphJoinCondition struct {
	Field       string `json:"field"`
	FieldLabel  string `json:"field_label,omitempty"`
	Operator    string `json:"operator"` // eq/ne/contains/not_contains/gt/ge/lt/le
	TargetField string `json:"target_field"`
	TargetLabel string `json:"target_label,omitempty"`
}

// GraphFilterCondition 节点自身实例的筛选条件：字段 运算符 常量值
type GraphFilterCondition struct {
	Field      string `json:"field"`
	FieldLabel string `json:"field_label,omitempty"`
	Operator   string `json:"operator"` // eq/ne/contains/not_contains/gt/ge/lt/le
	Value      string `json:"value"`
}

type AIGraphNode struct {
	ModelID             string `json:"model_id"`
	ModelName           string `json:"model_name"`
	RelationField       string `json:"relation_field"`
	RelationFieldName   string `json:"relation_field_name"`
	RelationType        string `json:"relation_type"`
	RelationTargetField string `json:"relation_target_field"`
	// 多条件关联配置；为空时回退到上面 relation_field 的等值关联（兼容旧数据）
	Conditions     []GraphJoinCondition `json:"conditions,omitempty"`
	ConditionLogic string               `json:"condition_logic,omitempty"` // and/or，默认 and
	// 节点实例筛选条件：参与链路查询前先过滤本模型实例
	Filters     []GraphFilterCondition `json:"filters,omitempty"`
	FilterLogic string                 `json:"filter_logic,omitempty"` // and/or，默认 and
	// X/Y 仅用于前端可视化编排画布的坐标回显，可选；为 0 时序列化会自动省略
	X float64 `json:"x,omitempty"`
	Y float64 `json:"y,omitempty"`
}

type AIGraph struct {
	ID          string        `json:"id"`
	UserID      string        `json:"user_id"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Nodes       []AIGraphNode `json:"nodes"`
	CreatedAt   string        `json:"created_at"`
	UpdatedAt   string        `json:"updated_at"`
}

// @Summary      获取AI图谱列表
// @Description  获取所有AI图谱配置列表
// @Tags         模型圈子
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any  "items: []AIGraphConfig"
// @Router       /graphs [get]
func ListAIGraphs(w http.ResponseWriter, r *http.Request) {
	page, perPage := ParsePagination(r)

	var total int
	DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM ai_graphs`).Scan(&total)

	rows, err := DB.QueryContext(r.Context(),
		`SELECT id, user_id, name, description, nodes, created_at, updated_at
		FROM ai_graphs ORDER BY updated_at DESC LIMIT $1 OFFSET $2`,
		perPage, (page-1)*perPage)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var graphs []AIGraph
	for rows.Next() {
		var g AIGraph
		var nodesJSON string
		if err := rows.Scan(&g.ID, &g.UserID, &g.Name, &g.Description, &nodesJSON, &g.CreatedAt, &g.UpdatedAt); err != nil {
			continue
		}
		json.Unmarshal([]byte(nodesJSON), &g.Nodes)
		if g.Nodes == nil {
			g.Nodes = []AIGraphNode{}
		}
		graphs = append(graphs, g)
	}
	if graphs == nil {
		graphs = []AIGraph{}
	}
	JsonPaginated(w, graphs, total, page, perPage)
}

// @Summary      根据ID获取AI图谱
// @Description  获取单个AI图谱配置详情
// @Tags         模型圈子
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Graph ID"
// @Success      200  {object}  AIGraph
// @Failure      404  {object}  map[string]string
// @Router       /graphs/{id} [get]
func GetAIGraph(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	userID := GetUserID(r)

	var g AIGraph
	var nodesJSON string
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, name, description, nodes, created_at, updated_at
		FROM ai_graphs WHERE id=$1 AND user_id=$2`, id, userID).
		Scan(&g.ID, &g.UserID, &g.Name, &g.Description, &nodesJSON, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		JsonError(w, "图谱不存在", 404)
		return
	}
	json.Unmarshal([]byte(nodesJSON), &g.Nodes)
	if g.Nodes == nil {
		g.Nodes = []AIGraphNode{}
	}
	JsonOK(w, g)
}

// @Summary      创建AI图谱
// @Description  创建新的AI图谱配置
// @Tags         模型圈子
// @Accept       json
// @Produce      json
// @Success      200  {object}  AIGraph
// @Failure      400  {object}  map[string]string
// @Router       /graphs [post]
func CreateAIGraph(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)

	var body struct {
		Name        string        `json:"name"`
		Description string        `json:"description"`
		Nodes       []AIGraphNode `json:"nodes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "请求数据格式错误", 400)
		return
	}
	if body.Name == "" {
		JsonError(w, "图谱名称不能为空", 400)
		return
	}
	if body.Nodes == nil {
		body.Nodes = []AIGraphNode{}
	}

	nodesJSON, _ := json.Marshal(body.Nodes)
	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO ai_graphs (id, user_id, name, description, nodes, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		id, userID, body.Name, body.Description, string(nodesJSON), now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(AIGraph{
		ID:          id,
		UserID:      userID,
		Name:        body.Name,
		Description: body.Description,
		Nodes:       body.Nodes,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
}

// @Summary      更新AI图谱
// @Description  更新已有的AI图谱配置
// @Tags         模型圈子
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Graph ID"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Router       /graphs/{id} [put]
func UpdateAIGraph(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	userID := GetUserID(r)

	var cur struct {
		Name, Description string
	}
	err := DB.QueryRowContext(r.Context(),
		`SELECT name, description FROM ai_graphs WHERE id=$1 AND user_id=$2`, id, userID).
		Scan(&cur.Name, &cur.Description)
	if err != nil {
		JsonError(w, "图谱不存在", 404)
		return
	}

	var body struct {
		Name        string        `json:"name"`
		Description string        `json:"description"`
		Nodes       []AIGraphNode `json:"nodes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "请求数据格式错误", 400)
		return
	}

	if body.Name != "" {
		cur.Name = body.Name
	}
	if body.Description != "" {
		cur.Description = body.Description
	}

	nodesJSON := "[]"
	if body.Nodes != nil {
		b, _ := json.Marshal(body.Nodes)
		nodesJSON = string(b)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err = DB.ExecContext(r.Context(),
		`UPDATE ai_graphs SET name=$1, description=$2, nodes=$3, updated_at=$4 WHERE id=$5 AND user_id=$6`,
		cur.Name, cur.Description, nodesJSON, now, id, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	var nodes []AIGraphNode
	json.Unmarshal([]byte(nodesJSON), &nodes)
	if nodes == nil {
		nodes = []AIGraphNode{}
	}

	JsonOK(w, AIGraph{
		ID:          id,
		UserID:      userID,
		Name:        cur.Name,
		Description: cur.Description,
		Nodes:       nodes,
		CreatedAt:   "",
		UpdatedAt:   now,
	})
}

// @Summary      删除AI图谱
// @Description  根据ID删除AI图谱配置
// @Tags         模型圈子
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Graph ID"
// @Success      200  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /graphs/{id} [delete]
func DeleteAIGraph(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	userID := GetUserID(r)

	result, err := DB.ExecContext(r.Context(), `DELETE FROM ai_graphs WHERE id=$1 AND user_id=$2`, id, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		JsonError(w, "图谱不存在", 404)
		return
	}
	JsonOK(w, map[string]string{"message": "已删除"})
}
