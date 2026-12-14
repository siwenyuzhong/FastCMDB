package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SearchModelResult represents a matched model
type SearchModelResult struct {
	ID            string   `json:"id"`
	ModelID       string   `json:"model_id"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Category      string   `json:"category"`
	CategoryL1    string   `json:"category_l1"`
	CategoryL3    string   `json:"category_l3"`
	InstanceCount int      `json:"instance_count"`
	MatchedFields []string `json:"matched_fields"`
	FieldsSummary []string `json:"fields_summary"`
	UpdatedAt     string   `json:"updated_at"`
}

// MatchedPair represents a matched field in an instance
type MatchedPair struct {
	Field string `json:"field"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// SearchInstanceResult represents a matched model instance
type SearchInstanceResult struct {
	ID                string         `json:"id"`
	ModelID           string         `json:"model_id"`
	ModelName         string         `json:"model_name"`
	ModelDefinitionID string         `json:"model_definition_id"`
	DisplayName       string         `json:"display_name"`
	MatchedPairs      []MatchedPair  `json:"matched_pairs"`
	Data              map[string]any `json:"data"`
	UpdatedAt         string         `json:"updated_at"`
}

// GlobalSearchResponse represents the complete search output
type GlobalSearchResponse struct {
	Query         string                 `json:"query"`
	Total         int                    `json:"total"`
	ModelCount    int                    `json:"model_count"`
	InstanceCount int                    `json:"instance_count"`
	Models        []SearchModelResult    `json:"models"`
	Instances     []SearchInstanceResult `json:"instances"`
}

// GlobalSearch handles fuzzy search across models and instances
// @Summary      全局模糊搜索
// @Description  模糊检索 CMDB 模型定义以及全部模型实例数据
// @Tags         检索
// @Produce      json
// @Param        q     query    string  true   "Search query keyword"
// @Param        type  query    string  false  "Search type: all, model, instance"
// @Param        limit query    int     false  "Maximum instances to return (default 50)"
// @Success      200   {object} GlobalSearchResponse
// @Failure      500   {object} map[string]string
// @Router       /global-search [get]
func GlobalSearch(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	searchType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	if searchType == "" {
		searchType = "all"
	}

	limit := 50
	if lStr := r.URL.Query().Get("limit"); lStr != "" {
		if l, err := strconv.Atoi(lStr); err == nil && l > 0 && l <= 200 {
			limit = l
		}
	}

	if query == "" {
		JsonOK(w, GlobalSearchResponse{
			Query:         "",
			Total:         0,
			ModelCount:    0,
			InstanceCount: 0,
			Models:        []SearchModelResult{},
			Instances:     []SearchInstanceResult{},
		})
		return
	}

	qLower := strings.ToLower(query)

	// Fetch all model settings
	rows, err := DB.QueryContext(ctx, `
		SELECT id, model_id, name, description, category, category_l1, category_l3, fields, updated_at
		FROM model_settings
		ORDER BY name ASC
	`)
	if err != nil {
		JsonError(w, "Failed to query model settings: "+err.Error(), 500)
		return
	}
	defer rows.Close()

	type modelInfo struct {
		ID           string
		ModelID      string
		Name         string
		Description  string
		Category     string
		CategoryL1   string
		CategoryL3   string
		FieldsRaw    json.RawMessage
		UpdatedAt    time.Time
		FieldMap     map[string]string // fieldName -> fieldLabel
		DisplayField string
	}

	var allModels []modelInfo
	for rows.Next() {
		var m modelInfo
		if err := rows.Scan(&m.ID, &m.ModelID, &m.Name, &m.Description, &m.Category, &m.CategoryL1, &m.CategoryL3, &m.FieldsRaw, &m.UpdatedAt); err != nil {
			continue
		}
		fields := parseFields(m.FieldsRaw)
		m.FieldMap = make(map[string]string)
		for _, rawF := range fields {
			if fMap, ok := rawF.(map[string]any); ok {
				fName := toStr(fMap["name"])
				fLabel := toStr(fMap["label"])
				if fLabel == "" {
					fLabel = fName
				}
				if fName != "" {
					m.FieldMap[fName] = fLabel
				}
			}
		}
		m.DisplayField = getPrimaryDisplayFieldName(fields)
		allModels = append(allModels, m)
	}

	var matchedModels []SearchModelResult
	var matchedInstances []SearchInstanceResult

	// 1. Search Models
	if searchType == "all" || searchType == "model" {
		for _, m := range allModels {
			var matchedFields []string
			if strings.Contains(strings.ToLower(m.Name), qLower) {
				matchedFields = append(matchedFields, "模型名称: "+m.Name)
			}
			if strings.Contains(strings.ToLower(m.ModelID), qLower) {
				matchedFields = append(matchedFields, "模型标识: "+m.ModelID)
			}
			if strings.Contains(strings.ToLower(m.Description), qLower) {
				matchedFields = append(matchedFields, "描述: "+m.Description)
			}
			if strings.Contains(strings.ToLower(m.Category), qLower) {
				matchedFields = append(matchedFields, "分类: "+m.Category)
			}
			if strings.Contains(strings.ToLower(m.CategoryL1), qLower) {
				matchedFields = append(matchedFields, "一级分类: "+m.CategoryL1)
			}
			if strings.Contains(strings.ToLower(m.CategoryL3), qLower) {
				matchedFields = append(matchedFields, "三级分类: "+m.CategoryL3)
			}

			// Check field names
			for fName, fLabel := range m.FieldMap {
				if strings.Contains(strings.ToLower(fName), qLower) || strings.Contains(strings.ToLower(fLabel), qLower) {
					matchedFields = append(matchedFields, fmt.Sprintf("字段: %s (%s)", fLabel, fName))
				}
			}

			if len(matchedFields) > 0 {
				var count int
				tableName := GetPerInstanceTableNameByModelID(m.ModelID)
				_ = DB.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", tableName)).Scan(&count)

				var fieldsSummary []string
				for _, label := range m.FieldMap {
					if len(fieldsSummary) < 5 {
						fieldsSummary = append(fieldsSummary, label)
					}
				}

				matchedModels = append(matchedModels, SearchModelResult{
					ID:            m.ID,
					ModelID:       m.ModelID,
					Name:          m.Name,
					Description:   m.Description,
					Category:      m.Category,
					CategoryL1:    m.CategoryL1,
					CategoryL3:    m.CategoryL3,
					InstanceCount: count,
					MatchedFields: matchedFields,
					FieldsSummary: fieldsSummary,
					UpdatedAt:     m.UpdatedAt.Format(time.RFC3339),
				})
			}
		}
	}

	// 2. Search Instances across model tables in parallel
	if searchType == "all" || searchType == "instance" {
		var wg sync.WaitGroup
		var mu sync.Mutex
		instChan := make(chan SearchInstanceResult, 200)

		// Semaphore to avoid overwhelming database
		sem := make(chan struct{}, 8)

		for _, m := range allModels {
			wg.Add(1)
			go func(mod modelInfo) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				tableName := GetPerInstanceTableNameByModelID(mod.ModelID)
				querySQL := fmt.Sprintf(`
					SELECT id, data, updated_at
					FROM %s
					WHERE (data::text ILIKE $1 OR id::text ILIKE $1)
					ORDER BY updated_at DESC
					LIMIT 20
				`, tableName)

				instRows, err := DB.QueryContext(ctx, querySQL, "%"+query+"%")
				if err != nil {
					return
				}
				defer instRows.Close()

				for instRows.Next() {
					var instID string
					var dataRaw json.RawMessage
					var instUpdatedAt time.Time
					if err := instRows.Scan(&instID, &dataRaw, &instUpdatedAt); err != nil {
						continue
					}

					var dataMap map[string]any
					if err := json.Unmarshal(dataRaw, &dataMap); err != nil {
						continue
					}

					// Find display name
					displayName := ""
					if mod.DisplayField != "" && dataMap[mod.DisplayField] != nil {
						displayName = fmt.Sprintf("%v", dataMap[mod.DisplayField])
					}
					if displayName == "" {
						for _, key := range []string{"name", "hostname", "ip", "title", "device_name", "id"} {
							if dataMap[key] != nil {
								displayName = fmt.Sprintf("%v", dataMap[key])
								break
							}
						}
					}
					if displayName == "" {
						displayName = instID
					}

					// Find matched key-value pairs
					var matchedPairs []MatchedPair
					for k, v := range dataMap {
						if v == nil {
							continue
						}
						vStr := fmt.Sprintf("%v", v)
						label := mod.FieldMap[k]
						if label == "" {
							label = k
						}

						if strings.Contains(strings.ToLower(vStr), qLower) || strings.Contains(strings.ToLower(label), qLower) || strings.Contains(strings.ToLower(k), qLower) {
							// Truncate long strings for clean display
							if len(vStr) > 120 {
								vStr = vStr[:120] + "..."
							}
							matchedPairs = append(matchedPairs, MatchedPair{
								Field: k,
								Label: label,
								Value: vStr,
							})
						}
					}

					item := SearchInstanceResult{
						ID:                instID,
						ModelID:           mod.ModelID,
						ModelName:         mod.Name,
						ModelDefinitionID: mod.ID,
						DisplayName:       displayName,
						MatchedPairs:      matchedPairs,
						Data:              dataMap,
						UpdatedAt:         instUpdatedAt.Format(time.RFC3339),
					}

					mu.Lock()
					if len(matchedInstances) < limit {
						matchedInstances = append(matchedInstances, item)
					}
					mu.Unlock()
				}
			}(m)
		}

		wg.Wait()
		close(instChan)
	}

	if matchedModels == nil {
		matchedModels = []SearchModelResult{}
	}
	if matchedInstances == nil {
		matchedInstances = []SearchInstanceResult{}
	}

	total := len(matchedModels) + len(matchedInstances)

	JsonOK(w, GlobalSearchResponse{
		Query:         query,
		Total:         total,
		ModelCount:    len(matchedModels),
		InstanceCount: len(matchedInstances),
		Models:        matchedModels,
		Instances:     matchedInstances,
	})
}
