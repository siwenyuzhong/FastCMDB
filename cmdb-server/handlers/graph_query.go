package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

type FieldDef struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Type  string `json:"type"`
}

type QueryRequest struct {
	GraphID     string `json:"graph_id"`
	InstanceID  string `json:"instance_id"`
	RawText     string `json:"raw_text"`
	Direction   string `json:"direction"`
	Fuzzy       bool   `json:"fuzzy"`
	SearchField string `json:"search_field"`
	AuthToken   string `json:"auth_token,omitempty"`
}

type QueryResponse struct {
	Graph      *AIGraph         `json:"graph"`
	SQL        *SQLQuery        `json:"sql"`
	Results    []map[string]any `json:"results"`
	Summary    string           `json:"summary"`
	Direction  string           `json:"direction"`
	SearchTerm string           `json:"search_term"`
}

func fetchGraph(ctx context.Context, graphID string) (*AIGraph, error) {
	var graph AIGraph
	var nodesJSON []byte
	err := DB.QueryRowContext(ctx, `SELECT id, user_id, name, description, nodes FROM ai_graphs WHERE id=$1`, graphID).
		Scan(&graph.ID, &graph.UserID, &graph.Name, &graph.Description, &nodesJSON)
	if err != nil {
		return nil, err
	}
	if nodesJSON != nil {
		if err := json.Unmarshal(nodesJSON, &graph.Nodes); err != nil {
			return nil, fmt.Errorf("parse graph nodes: %w", err)
		}
	}
	return &graph, nil
}

func fetchModels(ctx context.Context) ([]ModelSetting, error) {
	rows, err := DB.QueryContext(ctx, `SELECT id, user_id, username, model_id, name, description, category, category_l1, COALESCE(category_l3, ''), fields, approval_enabled, approver_ids, COALESCE(is_hidden, FALSE), COALESCE(null_alert, FALSE), COALESCE(null_alert_fields, '[]'::jsonb), COALESCE(notify_config_ids, '[]'::jsonb), created_at, updated_at FROM model_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var models []ModelSetting
	for rows.Next() {
		var ms ModelSetting
		if err := rows.Scan(&ms.ID, &ms.UserID, &ms.Username, &ms.ModelID, &ms.Name, &ms.Description, &ms.Category, &ms.CategoryL1, &ms.CategoryL3, &ms.Fields, &ms.ApprovalEnabled, &ms.ApproverIDs, &ms.IsHidden, &ms.NullAlert, &ms.NullAlertFields, &ms.NotifyConfigIDs, &ms.CreatedAt, &ms.UpdatedAt); err != nil {
			return nil, err
		}
		models = append(models, ms)
	}
	return models, rows.Err()
}

func buildFieldNameMap(fields json.RawMessage) map[string]string {
	m := map[string]string{}
	if len(fields) == 0 {
		return m
	}
	var fds []FieldDef
	if err := json.Unmarshal(fields, &fds); err != nil {
		return m
	}
	for _, f := range fds {
		if key := strings.ToLower(f.Label); key != "" {
			m[key] = f.Name
		}
		if key := strings.ToLower(f.Name); key != "" {
			m[key] = f.Name
		}
	}
	return m
}

func resolveModelID(ctx context.Context, id string) (string, error) {
	if DB == nil {
		return id, nil
	}
	var modelID string
	err := DB.QueryRowContext(ctx, `SELECT model_id FROM model_settings WHERE id=$1`, id).Scan(&modelID)
	if err == sql.ErrNoRows {
		// 兼容图谱节点直接存 model_id（人类可读编码）的情况
		if err2 := DB.QueryRowContext(ctx, `SELECT model_id FROM model_settings WHERE model_id=$1`, id).Scan(&modelID); err2 == nil {
			return modelID, nil
		}
		return id, nil
	}
	if err != nil {
		return id, fmt.Errorf("resolve model_id: %w", err)
	}
	return modelID, nil
}

func queryRows(ctx context.Context, sqlStr string) ([]map[string]any, error) {
	rows, err := DB.QueryContext(ctx, sqlStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var results []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range cols {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			switch v := vals[i].(type) {
			case []byte:
				var parsed any
				if json.Unmarshal(v, &parsed) == nil {
					row[col] = parsed
				} else {
					row[col] = string(v)
				}
			default:
				row[col] = v
			}
		}
		results = append(results, row)
	}
	return results, rows.Err()
}

func QueryGraph(w http.ResponseWriter, r *http.Request) {
	authToken := r.Header.Get("Authorization")
	if authToken == "" {
		authToken = r.Header.Get("x-auth-token")
	}
	ctx := r.Context()

	var req QueryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		JsonError(w, "请求格式错误", http.StatusBadRequest)
		return
	}
	if req.AuthToken != "" {
		authToken = req.AuthToken
	}
	if authToken == "" {
		JsonError(w, "缺少认证令牌", http.StatusUnauthorized)
		return
	}
	if req.GraphID == "" {
		JsonError(w, "缺少 graph_id", http.StatusBadRequest)
		return
	}

	graph, err := fetchGraph(ctx, req.GraphID)
	if err != nil {
		JsonError(w, "获取图谱失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if len(graph.Nodes) < 2 {
		JsonError(w, "图谱配置不完整（至少需要2个节点）", http.StatusBadRequest)
		return
	}

	nodes := make([]NodeDef, len(graph.Nodes))
	for i, n := range graph.Nodes {
		mid := n.ModelID
		resolved, err := resolveModelID(ctx, mid)
		if err != nil {
			JsonError(w, "解析模型标识失败: "+err.Error(), http.StatusInternalServerError)
			return
		}
		nodes[i] = NodeDef{
			ModelID:       resolved,
			ModelName:     n.ModelName,
			RelationField: n.RelationField,
			TargetField:   n.RelationTargetField,
			Conditions:    n.Conditions,
			Logic:         n.ConditionLogic,
			Filters:       n.Filters,
			FilterLogic:   n.FilterLogic,
		}
	}

	fieldNameMap := map[string]string{}
	if allModels, err := fetchModels(ctx); err == nil {
		for _, nd := range nodes {
			for _, m := range allModels {
				if m.ModelID == nd.ModelID || m.ID == nd.ModelID {
					for k, v := range buildFieldNameMap(m.Fields) {
						fieldNameMap[k] = v
					}
					break
				}
			}
		}
	}

	if req.RawText != "" {
		req.InstanceID, req.Direction, req.SearchField, _ = ParseIntent(ctx, req.RawText, graph.Name, nodes)
	}

	if req.SearchField != "" {
		lower := strings.ToLower(req.SearchField)
		if actual, ok := fieldNameMap[lower]; ok {
			req.SearchField = actual
		}
	}

	if req.InstanceID == "" {
		JsonError(w, "缺少 instance_id 或 raw_text", http.StatusBadRequest)
		return
	}

	if req.Direction == "" {
		req.Direction = "forward"
	}

	searchField := req.SearchField
	var sqlQuery *SQLQuery
	if req.Direction == "reverse" {
		sqlQuery, err = GenerateReverseSQL(nodes, req.InstanceID, req.Fuzzy, searchField)
	} else {
		sqlQuery, err = GenerateForwardSQL(nodes, req.InstanceID, req.Fuzzy, searchField)
	}
	if err != nil {
		JsonError(w, "生成 SQL 失败: "+err.Error(), http.StatusInternalServerError)
		return
	}

	var results []map[string]any
	queryResults, queryErr := queryRows(ctx, sqlQuery.Query)
	if queryErr != nil {
		results = []map[string]any{{"error": queryErr.Error()}}
	} else {
		results = queryResults
		if results == nil {
			results = []map[string]any{}
		}
	}

	question := req.RawText
	if question == "" {
		question = req.InstanceID
	}
	summary, _ := SummarizeResults(ctx, question, sqlQuery.Query, results, graph.Name)

	JsonOK(w, QueryResponse{
		Graph:      graph,
		SQL:        sqlQuery,
		Results:    results,
		Summary:    summary,
		Direction:  req.Direction,
		SearchTerm: req.InstanceID,
	})
}
