package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HomeSearchResult represents the response structure for GET /api/home
type HomeSearchResult struct {
	Query         string                 `json:"query"`
	Total         int                    `json:"total"`
	ModelCount    int                    `json:"model_count"`
	InstanceCount int                    `json:"instance_count"`
	Models        []HomeModelItem        `json:"models"`
	Instances     []HomeInstanceItem     `json:"instances"`
	PopularModels []HomePopularModelItem `json:"popular_models,omitempty"`
	// RelatedCount 关联展开出的不同实例数
	RelatedCount int `json:"related_count,omitempty"`
	// RelatedGroups 关联资源按模型分组（首页「关联资源」区域）
	RelatedGroups []HomeRelatedGroup `json:"related_groups,omitempty"`
	// RelationEnabled 本次搜索是否启用了关联展开（前端据此决定是否渲染关联区块）
	RelationEnabled bool `json:"relation_enabled,omitempty"`
}

// HomeModelItem represents a matched model
type HomeModelItem struct {
	ID            string   `json:"id"`
	ModelID       string   `json:"model_id"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Category      string   `json:"category"`
	CategoryL1    string   `json:"category_l1"`
	CategoryL3    string   `json:"category_l3"`
	Icon          string   `json:"icon"`
	InstanceCount int      `json:"instance_count"`
	MatchedFields []string `json:"matched_fields"`
	FieldsSummary []string `json:"fields_summary"`
	UpdatedAt     string   `json:"updated_at"`
}

// HomeMatchedField represents a matched key-value field in an instance
type HomeMatchedField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// HomeInstanceItem represents a matched instance
type HomeInstanceItem struct {
	ID                string             `json:"id"`
	ModelID           string             `json:"model_id"`
	ModelName         string             `json:"model_name"`
	ModelDefinitionID string             `json:"model_definition_id"`
	DisplayName       string             `json:"display_name"`
	MatchedPairs      []HomeMatchedField `json:"matched_pairs"`
	Data              map[string]any     `json:"data"`
	UpdatedAt         string             `json:"updated_at"`
	// Relations 该实例一跳之内的关联资源（关联关系展开，可能为空）
	Relations []HomeRelationItem `json:"relations,omitempty"`
	// MatchedVia 自身字段没有命中关键词，而是通过关联对象被搜出来
	MatchedVia bool `json:"matched_via,omitempty"`
	// RelationVia MatchedVia 的命中来源说明，避免用户看到一条「无关结果」却不知道从哪来
	RelationVia []HomeRelationVia `json:"relation_via,omitempty"`
}

// HomePopularModelItem represents a model recommendation for empty search
type HomePopularModelItem struct {
	ID            string `json:"id"`
	ModelID       string `json:"model_id"`
	Name          string `json:"name"`
	Category      string `json:"category"`
	InstanceCount int    `json:"instance_count"`
}

// HomeHandler handles GET /api/home
// @Summary      首页检索接口
// @Description  首页全文模糊检索模型与实例数据，支持多维度匹配与高亮提取
// @Description  默认同时展开关联关系：返回每条结果的关联资源（relations）、把「只有关联对象命中关键词」
// @Description  的实例并入实例结果（matched_via + relation_via 说明命中来源），并按模型汇总关联资源（related_groups）
// @Tags         首页
// @Produce      json
// @Param        q     query    string  false  "搜索关键词"
// @Param        type  query    string  false  "搜索类型 (all, model, instance)"
// @Param        limit query    int     false  "返回数量限制 (默认 100)"
// @Param        relation_match query string false "是否展开关联关系数据，默认 1；传 0/false/off 关闭"
// @Success      200   {object}  HomeSearchResult
// @Failure      500   {object}  map[string]string
// @Router       /home [get]
func HomeHandler(w http.ResponseWriter, r *http.Request) {
	if DB == nil {
		JsonError(w, "database not initialized", http.StatusInternalServerError)
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	searchType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	if searchType == "" {
		searchType = "all"
	}

	limit := 100
	if lStr := r.URL.Query().Get("limit"); lStr != "" {
		if val, err := strconv.Atoi(lStr); err == nil && val > 0 && val <= 500 {
			limit = val
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// If query is empty, return popular models and overall stats for the home initial state
	if q == "" {
		popular, err := getHomePopularModels(ctx)
		if err != nil {
			popular = []HomePopularModelItem{}
		}
		JsonOK(w, HomeSearchResult{
			Query:         "",
			Total:         0,
			ModelCount:    0,
			InstanceCount: 0,
			Models:        []HomeModelItem{},
			Instances:     []HomeInstanceItem{},
			PopularModels: popular,
		})
		return
	}

	qLower := strings.ToLower(q)

	var (
		matchedModels    = make([]HomeModelItem, 0)
		matchedInstances = make([]HomeInstanceItem, 0)
		relatedGroups    = []HomeRelatedGroup{}
		relatedCount     int
		wg               sync.WaitGroup
		mu               sync.Mutex
	)

	// Fetch all model settings for reference
	allModelDefs, err := loadAllHomeModelSettings(ctx)
	if err != nil {
		JsonError(w, fmt.Sprintf("failed to load model definitions: %v", err), http.StatusInternalServerError)
		return
	}

	// 1. Search Models if type is "all" or "model"
	if searchType == "all" || searchType == "model" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer RecoverAsync("home-search-models")
			var mResults []HomeModelItem

			for _, m := range allModelDefs {
				matched := false
				var matchedFields []string

				if strings.Contains(strings.ToLower(m.Name), qLower) {
					matched = true
					matchedFields = append(matchedFields, "模型名称: "+m.Name)
				}
				if strings.Contains(strings.ToLower(m.ModelID), qLower) {
					matched = true
					matchedFields = append(matchedFields, "模型编码: "+m.ModelID)
				}
				if strings.Contains(strings.ToLower(m.Description), qLower) && m.Description != "" {
					matched = true
					matchedFields = append(matchedFields, "描述: "+m.Description)
				}
				if strings.Contains(strings.ToLower(m.Category), qLower) && m.Category != "" {
					matched = true
					matchedFields = append(matchedFields, "分类: "+m.Category)
				}
				if strings.Contains(strings.ToLower(m.CategoryL1), qLower) && m.CategoryL1 != "" {
					matched = true
					matchedFields = append(matchedFields, "一级分类: "+m.CategoryL1)
				}
				if strings.Contains(strings.ToLower(m.CategoryL3), qLower) && m.CategoryL3 != "" {
					matched = true
					matchedFields = append(matchedFields, "三级分类: "+m.CategoryL3)
				}

				// Check fields definition
				var fieldSummaries []string
				if len(m.Fields) > 0 {
					var fieldsList []map[string]any
					if err := json.Unmarshal(m.Fields, &fieldsList); err == nil {
						for _, f := range fieldsList {
							name, _ := f["name"].(string)
							label, _ := f["label"].(string)
							if label == "" {
								label = name
							}
							if label != "" {
								fieldSummaries = append(fieldSummaries, label)
							}
							if (name != "" && strings.Contains(strings.ToLower(name), qLower)) ||
								(label != "" && strings.Contains(strings.ToLower(label), qLower)) {
								matched = true
								matchedFields = append(matchedFields, "包含字段: "+label)
							}
						}
					}
				}

				if matched {
					// Query instance count for this model
					instCount := 0
					tableName := GetPerInstanceTableNameByModelID(m.ModelID)
					var count int
					row := DB.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", tableName))
					if err := row.Scan(&count); err == nil {
						instCount = count
					}

					mResults = append(mResults, HomeModelItem{
						ID:            m.ID,
						ModelID:       m.ModelID,
						Name:          m.Name,
						Description:   m.Description,
						Category:      m.Category,
						CategoryL1:    m.CategoryL1,
						CategoryL3:    m.CategoryL3,
						InstanceCount: instCount,
						MatchedFields: matchedFields,
						FieldsSummary: fieldSummaries,
						UpdatedAt:     m.UpdatedAt,
					})
				}
			}

			mu.Lock()
			matchedModels = mResults
			mu.Unlock()
		}()
	}

	// 2. Search Instances if type is "all" or "instance"
	if searchType == "all" || searchType == "instance" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer RecoverAsync("home-search-instances")
			var (
				instResults = make([]HomeInstanceItem, 0)
				instMu      sync.Mutex
				instWg      sync.WaitGroup
			)

			// Concurrently search in each model's instance table
			sem := make(chan struct{}, 10)

			for _, m := range allModelDefs {
				modelDef := m
				instWg.Add(1)
				go func() {
					defer instWg.Done()
					defer RecoverAsync("home-search-model-table")
					sem <- struct{}{}
					defer func() { <-sem }()

					tableName := GetPerInstanceTableNameByModelID(modelDef.ModelID)
					querySQL := fmt.Sprintf(`
						SELECT id, model_definition_id, data, updated_at
						FROM %s
						WHERE data::text ILIKE $1
						ORDER BY updated_at DESC
						LIMIT 30
					`, tableName)

					rows, err := DB.QueryContext(ctx, querySQL, "%"+q+"%")
					if err != nil {
						return
					}
					defer rows.Close()

					// Parse field map labels for nice display
					fieldLabelMap := make(map[string]string)
					var primaryFieldName string
					if len(modelDef.Fields) > 0 {
						var fieldsList []map[string]any
						if err := json.Unmarshal(modelDef.Fields, &fieldsList); err == nil {
							for _, f := range fieldsList {
								name, _ := f["name"].(string)
								label, _ := f["label"].(string)
								if isPrimary, _ := f["primary"].(bool); isPrimary && primaryFieldName == "" {
									primaryFieldName = name
								}
								if label != "" && name != "" {
									fieldLabelMap[name] = label
								}
							}
						}
					}

					var localItems []HomeInstanceItem
					for rows.Next() {
						var (
							id, defID string
							dataBytes []byte
							updatedAt time.Time
						)
						if err := rows.Scan(&id, &defID, &dataBytes, &updatedAt); err != nil {
							continue
						}

						var dataMap map[string]any
						if err := json.Unmarshal(dataBytes, &dataMap); err != nil {
							dataMap = make(map[string]any)
						}

						// Determine display name
						displayName := ""
						if primaryFieldName != "" {
							if val, ok := dataMap[primaryFieldName]; ok && val != nil {
								displayName = fmt.Sprintf("%v", val)
							}
						}
						if displayName == "" {
							for _, key := range []string{"name", "hostname", "ip", "title", "device_name", "instance_name"} {
								if val, ok := dataMap[key]; ok && val != nil && strings.TrimSpace(fmt.Sprintf("%v", val)) != "" {
									displayName = fmt.Sprintf("%v", val)
									break
								}
							}
						}
						if displayName == "" {
							displayName = id
						}

						// Extract matching key-value pairs
						var matchedPairs []HomeMatchedField
						for k, v := range dataMap {
							if v == nil {
								continue
							}
							valStr := fmt.Sprintf("%v", v)
							kLower := strings.ToLower(k)
							vLower := strings.ToLower(valStr)

							label := fieldLabelMap[k]
							if label == "" {
								label = k
							}

							if strings.Contains(kLower, qLower) || strings.Contains(vLower, qLower) || strings.Contains(strings.ToLower(label), qLower) {
								matchedPairs = append(matchedPairs, HomeMatchedField{
									Key:   k,
									Label: label,
									Value: valStr,
								})
							}
						}

						localItems = append(localItems, HomeInstanceItem{
							ID:                id,
							ModelID:           modelDef.ModelID,
							ModelName:         modelDef.Name,
							ModelDefinitionID: defID,
							DisplayName:       displayName,
							MatchedPairs:      matchedPairs,
							Data:              dataMap,
							UpdatedAt:         updatedAt.Format("2006-01-02 15:04:05"),
						})
					}

					if len(localItems) > 0 {
						instMu.Lock()
						instResults = append(instResults, localItems...)
						instMu.Unlock()
					}
				}()
			}

			instWg.Wait()

			mu.Lock()
			matchedInstances = instResults
			mu.Unlock()
		}()
	}

	wg.Wait()

	// Apply limits if necessary
	if len(matchedModels) > limit {
		matchedModels = matchedModels[:limit]
	}
	if len(matchedInstances) > limit {
		matchedInstances = matchedInstances[:limit]
	}

	// 3. 关联关系展开：搜索一个内容时，与它有关联关系的内容也要一起显示出来。
	//    既给每条命中结果补上关联资源，也把「只有关联对象命中」的实例并入搜索结果。
	relationEnabled := homeRelationSearchEnabled(r) && (searchType == "all" || searchType == "instance")
	if relationEnabled {
		expansion := expandHomeInstanceRelations(ctx, matchedInstances, allModelDefs)
		for i := range matchedInstances {
			if rel, ok := expansion.Relations[matchedInstances[i].ID]; ok {
				matchedInstances[i].Relations = rel
			}
		}
		extras := make([]HomeInstanceItem, 0, len(expansion.ExtraInstances))
		for _, item := range expansion.ExtraInstances {
			if rel, ok := expansion.Relations[item.ID]; ok {
				item.Relations = rel
			}
			extras = append(extras, item)
		}
		matchedInstances = append(matchedInstances, extras...)

		relatedGroups = expansion.Groups
		relatedCount = expansion.RelatedCount
	}

	total := len(matchedModels) + len(matchedInstances)

	JsonOK(w, HomeSearchResult{
		Query:           q,
		Total:           total,
		ModelCount:      len(matchedModels),
		InstanceCount:   len(matchedInstances),
		Models:          matchedModels,
		Instances:       matchedInstances,
		RelatedGroups:   relatedGroups,
		RelatedCount:    relatedCount,
		RelationEnabled: relationEnabled,
	})
}

// Model definition helper for HomeHandler
type homeModelDef struct {
	ID          string
	ModelID     string
	Name        string
	Description string
	Category    string
	CategoryL1  string
	CategoryL3  string
	Fields      json.RawMessage
	UpdatedAt   string
}

func loadAllHomeModelSettings(ctx context.Context) ([]homeModelDef, error) {
	rows, err := DB.QueryContext(ctx, `
		SELECT id, model_id, name, COALESCE(description, ''), COALESCE(category, ''), COALESCE(category_l1, ''), COALESCE(category_l3, ''), COALESCE(fields, '[]'::jsonb), updated_at
		FROM model_settings
		ORDER BY name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []homeModelDef
	for rows.Next() {
		var (
			m         homeModelDef
			updatedAt time.Time
		)
		if err := rows.Scan(&m.ID, &m.ModelID, &m.Name, &m.Description, &m.Category, &m.CategoryL1, &m.CategoryL3, &m.Fields, &updatedAt); err != nil {
			continue
		}
		m.UpdatedAt = updatedAt.Format("2006-01-02 15:04:05")
		result = append(result, m)
	}
	return result, nil
}

func getHomePopularModels(ctx context.Context) ([]HomePopularModelItem, error) {
	rows, err := DB.QueryContext(ctx, `
		SELECT id, model_id, name, COALESCE(category, '')
		FROM model_settings
		ORDER BY name ASC
		LIMIT 12
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []HomePopularModelItem
	for rows.Next() {
		var m HomePopularModelItem
		if err := rows.Scan(&m.ID, &m.ModelID, &m.Name, &m.Category); err != nil {
			continue
		}

		// Count instances
		tableName := GetPerInstanceTableNameByModelID(m.ModelID)
		var count int
		row := DB.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", tableName))
		if err := row.Scan(&count); err == nil {
			m.InstanceCount = count
		} else if err != sql.ErrNoRows {
			m.InstanceCount = 0
		}

		result = append(result, m)
	}
	return result, nil
}
