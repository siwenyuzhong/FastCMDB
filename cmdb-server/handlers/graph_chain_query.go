package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

type ChainQueryRequest struct {
	Nodes       []json.RawMessage `json:"nodes" swaggerignore:"true"`
	SearchValue string            `json:"search_value"`
	SearchField string            `json:"search_field"`
	FuzzyMatch  bool              `json:"fuzzy_match"`
	AuthToken   string            `json:"auth_token,omitempty"`
}

type ChainNode struct {
	ModelID             string               `json:"model_id"`
	ModelName           string               `json:"model_name"`
	RelationField       string               `json:"relation_field"`
	RelationFieldName   string               `json:"relation_field_name"`
	RelationType        string               `json:"relation_type"`
	RelationTargetField string               `json:"relation_target_field"`
	Conditions          []GraphJoinCondition `json:"conditions"`
	ConditionLogic      string               `json:"condition_logic"`
	// 节点实例筛选条件：参与链路查询前先过滤本模型实例
	Filters     []GraphFilterCondition `json:"filters,omitempty"`
	FilterLogic string                 `json:"filter_logic,omitempty"`
}

type ChainQueryResponse struct {
	Chain     []ChainNode             `json:"chain"`
	Result    *ProgressiveQueryResult `json:"result"`
	UserNames map[string]string       `json:"user_names,omitempty"`
	Error     string                  `json:"error,omitempty"`
}

func HandleChainQuery(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req ChainQueryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		JsonError(w, "请求格式错误", http.StatusBadRequest)
		return
	}
	if len(req.Nodes) == 0 {
		JsonError(w, "图谱链路节点不能为空", http.StatusBadRequest)
		return
	}

	var chain []ChainNode
	var nodeDefs []NodeDef

	for i, raw := range req.Nodes {
		var cn ChainNode
		if err := json.Unmarshal(raw, &cn); err != nil {
			JsonError(w, "节点格式错误", http.StatusBadRequest)
			return
		}
		chain = append(chain, cn)

		mid := cn.ModelID
		resolved, err := resolveModelID(ctx, mid)
		if err != nil {
			JsonError(w, "解析模型标识失败: "+err.Error(), http.StatusInternalServerError)
			return
		}

		if cn.ModelName == "" {
			if models, err := fetchModels(ctx); err == nil {
				for _, m := range models {
					if m.ModelID == mid || m.ID == mid {
						cn.ModelName = m.Name
						chain[i] = cn
						break
					}
				}
			}
		}

		nodeDefs = append(nodeDefs, NodeDef{
			ModelID:       resolved,
			ModelName:     cn.ModelName,
			RelationField: cn.RelationField,
			TargetField:   cn.RelationTargetField,
			Conditions:    cn.Conditions,
			Logic:         cn.ConditionLogic,
			Filters:       cn.Filters,
			FilterLogic:   cn.FilterLogic,
		})
	}

	result, err := ProgressiveChainQuery(nodeDefs, req.SearchValue, req.SearchField, req.FuzzyMatch)
	if err != nil {
		JsonError(w, "查询失败: "+err.Error(), http.StatusInternalServerError)
		return
	}

	JsonOK(w, ChainQueryResponse{
		Chain:     chain,
		Result:    result,
		UserNames: enrichUserNames(ctx, result),
	})
}

type ExpandGraphResponse struct {
	Chain     []ChainNode             `json:"chain"`
	Result    *ProgressiveQueryResult `json:"result"`
	Total     int                     `json:"total"`
	Page      int                     `json:"page"`
	PerPage   int                     `json:"per_page"`
	Pages     int                     `json:"pages"`
	UserNames map[string]string       `json:"user_names,omitempty"`
	Error     string                  `json:"error,omitempty"`
}

func HandleExpandGraph(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	graphID := r.URL.Query().Get("graph_id")
	keyword := r.URL.Query().Get("keyword")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if perPage < 1 || perPage > 200 {
		perPage = 50
	}

	reservedParams := map[string]bool{
		"graph_id": true, "page": true, "per_page": true, "keyword": true,
	}
	filters := make(map[string]string)
	for param, values := range r.URL.Query() {
		if reservedParams[param] || len(values) == 0 || values[0] == "" {
			continue
		}
		filters[param] = values[0]
	}

	if graphID == "" {
		JsonError(w, "缺少 graph_id", http.StatusBadRequest)
		return
	}

	graph, err := fetchGraph(ctx, graphID)
	if err != nil {
		JsonError(w, "获取图谱失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if len(graph.Nodes) < 1 {
		JsonError(w, "图谱链路不能为空", http.StatusBadRequest)
		return
	}

	var chain []ChainNode
	var nodeDefs []NodeDef
	for _, n := range graph.Nodes {
		mid := n.ModelID
		resolved, err := resolveModelID(ctx, mid)
		if err != nil {
			JsonError(w, "解析模型标识失败: "+err.Error(), http.StatusInternalServerError)
			return
		}

		cn := ChainNode{
			ModelID:             mid,
			ModelName:           n.ModelName,
			RelationField:       n.RelationField,
			RelationFieldName:   n.RelationFieldName,
			RelationType:        n.RelationType,
			RelationTargetField: n.RelationTargetField,
			Conditions:          n.Conditions,
			ConditionLogic:      n.ConditionLogic,
			Filters:             n.Filters,
			FilterLogic:         n.FilterLogic,
		}
		chain = append(chain, cn)
		nodeDefs = append(nodeDefs, NodeDef{
			ModelID:       resolved,
			ModelName:     n.ModelName,
			RelationField: n.RelationField,
			TargetField:   n.RelationTargetField,
			Conditions:    n.Conditions,
			Logic:         n.ConditionLogic,
			Filters:       n.Filters,
			FilterLogic:   n.FilterLogic,
		})
	}

	result, err := ProgressiveChainQuery(nodeDefs, "", "", false)
	if err != nil {
		JsonError(w, "查询失败: "+err.Error(), http.StatusInternalServerError)
		return
	}

	if result != nil && len(filters) > 0 {
		var filtered []MergedItem
		for _, item := range result.Merged {
			match := true
			for fieldKey, fieldVal := range filters {
				if item.Flat == nil {
					match = false
					break
				}
				actual, ok := item.Flat[fieldKey]
				if !ok {
					match = false
					break
				}
				if fmt.Sprintf("%v", actual) != fieldVal {
					match = false
					break
				}
			}
			if match {
				filtered = append(filtered, item)
			}
		}
		result.Merged = filtered
		result.Total = len(filtered)
	}

	if result != nil && keyword != "" {
		keywordLower := strings.ToLower(keyword)
		var filtered []MergedItem
		for _, item := range result.Merged {
			if item.Flat == nil {
				continue
			}
			found := false
			for _, v := range item.Flat {
				if strings.Contains(strings.ToLower(fmt.Sprintf("%v", v)), keywordLower) {
					found = true
					break
				}
			}
			if found {
				filtered = append(filtered, item)
			}
		}
		result.Merged = filtered
		result.Total = len(filtered)
	}

	total := 0
	mergedItems := []MergedItem{}
	if result != nil {
		total = result.Total
		mergedItems = result.Merged
	}
	start := (page - 1) * perPage
	if start < 0 {
		start = 0
	}
	if start > total {
		start = total
	}
	end := start + perPage
	if end > total {
		end = total
	}

	paginated := &ProgressiveQueryResult{}
	if result != nil {
		paginated.Layers = result.Layers
		paginated.Total = total
		if start < len(mergedItems) {
			paginated.Merged = mergedItems[start:end]
			if paginated.Merged == nil {
				paginated.Merged = []MergedItem{}
			}
		} else {
			paginated.Merged = []MergedItem{}
		}
	}

	pages := (total + perPage - 1) / perPage
	JsonOK(w, ExpandGraphResponse{
		Chain:     chain,
		Result:    paginated,
		Total:     total,
		Page:      page,
		PerPage:   perPage,
		Pages:     pages,
		UserNames: enrichUserNames(ctx, result),
	})
}
