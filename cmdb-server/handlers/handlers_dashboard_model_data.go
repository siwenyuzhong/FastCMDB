package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// 模型数据有效性统计：直接扫描各模型实例表 data 中的状态字段，
// 不依赖「时效管理」(data_validity_rules) 的规则与历史检查结果。
//   - 无效：状态值为 false / 0 / 否 / 停用 / 下线 / offline 等否定语义
//   - 未标记：实例不含状态字段或取值为空
//   - 有效：其余情况
//
// 扫描是全表聚合查询，代价较高，因此采用与 RunAlertScan 相同的异步思路：
// 接口只读缓存并立即返回，真正的扫描放到后台 goroutine（single-flight 去重）。

type ModelDataValidityItem struct {
	ModelDefinitionID string `json:"model_definition_id"`
	ModelID           string `json:"model_id"`
	Name              string `json:"name"`
	StatusField       string `json:"status_field"`
	Total             int    `json:"total"`
	Valid             int    `json:"valid"`
	Invalid           int    `json:"invalid"`
	Unmarked          int    `json:"unmarked"`
}

type ModelDataValidityPayload struct {
	// Status: ok=缓存可用, running=后台扫描进行中, error=上次扫描失败
	Status     string                  `json:"status"`
	Error      string                  `json:"error,omitempty"`
	Total      int                     `json:"total"`
	Valid      int                     `json:"valid"`
	Invalid    int                     `json:"invalid"`
	Unmarked   int                     `json:"unmarked"`
	ModelCount int                     `json:"model_count"`
	Models     []ModelDataValidityItem `json:"models"`
	UpdatedAt  string                  `json:"updated_at"`
}

// invalidStatusValues 判定为「无效数据」的状态值（统一小写后比较）
var invalidStatusValues = []string{
	"false", "0", "f", "no", "n", "off",
	"否", "无效", "失效", "已失效", "停用", "已停用", "禁用", "已禁用",
	"下线", "已下线", "离线", "不可用", "删除", "已删除", "deleted",
	"offline", "disabled", "inactive", "invalid", "expired",
}

const (
	modelDataValidityTTL         = 60 * time.Second
	modelDataValidityScanTimeout = 60 * time.Second
	modelDataValidityConcurrency = 6
)

var modelDataValidityCache struct {
	sync.Mutex
	payload    *ModelDataValidityPayload
	updatedAt  time.Time
	refreshing bool
}

func invalidStatusInList() string {
	list := make([]string, 0, len(invalidStatusValues))
	for _, v := range invalidStatusValues {
		list = append(list, `'`+strings.ReplaceAll(strings.ToLower(v), "'", "''")+`'`)
	}
	return strings.Join(list, ", ")
}

// detectStatusField 从模型字段定义中挑选代表有效/无效的状态字段名
func detectStatusField(fieldsRaw []byte) string {
	var byName, byType, byKeyword string
	for _, raw := range parseFields(fieldsRaw) {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _ := f["name"].(string)
		if strings.TrimSpace(name) == "" {
			continue
		}
		label, _ := f["label"].(string)
		lowerName := strings.ToLower(name)
		lowerType := strings.ToLower(strings.TrimSpace(fmt.Sprint(f["type"])))
		switch {
		case lowerName == "status":
			if byName == "" {
				byName = name
			}
		case lowerType == "boolean":
			if byType == "" {
				byType = name
			}
		case strings.Contains(lowerName, "status") || strings.Contains(label, "状态"):
			if byKeyword == "" {
				byKeyword = name
			}
		}
	}
	for _, candidate := range []string{byName, byType, byKeyword} {
		if candidate != "" {
			return candidate
		}
	}
	return ""
}

// @Summary      获取模型数据有效性统计（看板）
// @Description  直接扫描各模型实例的状态字段，统计有效数据与无效数据，独立于时效管理规则。
// @Description  接口立即返回缓存结果，超过 60 秒未刷新时触发后台扫描（status=running），前端可轮询获取最新结果。
// @Tags         工作看板
// @Accept       json
// @Produce      json
// @Success      200  {object}  ModelDataValidityPayload
// @Router       /dashboard/model-data-validity [get]
func GetModelDataValidity(w http.ResponseWriter, r *http.Request) {
	modelDataValidityCache.Lock()
	cached := modelDataValidityCache.payload
	running := modelDataValidityCache.refreshing
	claimed := false
	if time.Since(modelDataValidityCache.updatedAt) > modelDataValidityTTL && !running {
		// 抢到本轮扫描权，保证同一时刻只有一个后台扫描在跑
		modelDataValidityCache.refreshing = true
		claimed = true
		running = true
	}
	modelDataValidityCache.Unlock()

	if claimed {
		go refreshModelDataValidity()
	}

	payload := ModelDataValidityPayload{
		Status: "ok",
		Models: []ModelDataValidityItem{},
	}
	if cached != nil {
		payload = *cached
	}
	if payload.Models == nil {
		payload.Models = []ModelDataValidityItem{}
	}
	if running && payload.Status != "error" {
		payload.Status = "running"
	}
	JsonOK(w, payload)
}

func refreshModelDataValidity() {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[dashboard-model-data] scan panic recovered: %v", rec)
		}
		modelDataValidityCache.Lock()
		modelDataValidityCache.refreshing = false
		modelDataValidityCache.Unlock()
	}()

	payload := scanModelDataValidity()

	modelDataValidityCache.Lock()
	modelDataValidityCache.payload = &payload
	modelDataValidityCache.updatedAt = time.Now()
	modelDataValidityCache.Unlock()
}

func scanModelDataValidity() ModelDataValidityPayload {
	ctx, cancel := context.WithTimeout(context.Background(), modelDataValidityScanTimeout)
	defer cancel()

	payload := ModelDataValidityPayload{Status: "ok", Models: []ModelDataValidityItem{}}

	type modelRow struct {
		id        string
		modelID   string
		name      string
		statusKey string
	}

	rows, err := DB.QueryContext(ctx, `SELECT id, model_id, name, fields FROM model_settings ORDER BY name`)
	if err != nil {
		payload.Status = "error"
		payload.Error = err.Error()
		log.Printf("[dashboard-model-data] list models failed: %v", err)
		return payload
	}
	defer rows.Close()

	var models []modelRow
	for rows.Next() {
		var m modelRow
		var fieldsRaw []byte
		if err := rows.Scan(&m.id, &m.modelID, &m.name, &fieldsRaw); err != nil {
			continue
		}
		m.statusKey = detectStatusField(json.RawMessage(fieldsRaw))
		if m.statusKey == "" {
			// 未定义状态字段的模型没有有效/无效语义，跳过
			continue
		}
		if exists, err := perInstanceExists(ctx, GetPerInstanceTableNameByModelID(m.modelID)); err != nil || !exists {
			continue
		}
		models = append(models, m)
	}
	rows.Close()

	results := make(chan ModelDataValidityItem, len(models))
	var wg sync.WaitGroup
	sem := make(chan struct{}, modelDataValidityConcurrency)
	for _, m := range models {
		wg.Add(1)
		go func(m modelRow) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			item := ModelDataValidityItem{
				ModelDefinitionID: m.id,
				ModelID:           m.modelID,
				Name:              m.name,
				StatusField:       m.statusKey,
			}
			tableName := GetPerInstanceTableNameByModelID(m.modelID)
			query := fmt.Sprintf(`
				SELECT COUNT(*)::int,
				       COALESCE(SUM(CASE WHEN v IS NULL OR v = '' OR v = 'null' THEN 1 ELSE 0 END), 0)::int,
				       COALESCE(SUM(CASE WHEN v IN (%s) THEN 1 ELSE 0 END), 0)::int
				FROM (
					SELECT lower(btrim(t.data->>$1)) AS v FROM %s t
				) s`, invalidStatusInList(), tableName)
			var total, unmarked, invalid int
			if err := DB.QueryRowContext(ctx, query, m.statusKey).Scan(&total, &unmarked, &invalid); err != nil {
				log.Printf("[dashboard-model-data] scan model %s failed: %v", m.modelID, err)
				results <- item
				return
			}
			if total == 0 {
				results <- item
				return
			}
			item.Total = total
			item.Unmarked = unmarked
			item.Invalid = invalid
			item.Valid = total - unmarked - invalid
			results <- item
		}(m)
	}
	wg.Wait()
	close(results)

	var totalAll, validAll, invalidAll, unmarkedAll int
	items := make([]ModelDataValidityItem, 0, len(models))
	for item := range results {
		if item.Total == 0 {
			continue
		}
		items = append(items, item)
		totalAll += item.Total
		validAll += item.Valid
		invalidAll += item.Invalid
		unmarkedAll += item.Unmarked
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Invalid != items[j].Invalid {
			return items[i].Invalid > items[j].Invalid
		}
		return items[i].Total > items[j].Total
	})

	payload.Total = totalAll
	payload.Valid = validAll
	payload.Invalid = invalidAll
	payload.Unmarked = unmarkedAll
	payload.ModelCount = len(items)
	payload.Models = items
	payload.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return payload
}
