package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/lib/pq"
)

type LayerResult struct {
	NodeIndex     int              `json:"node_index"`
	ModelID       string           `json:"model_id"`
	ModelName     string           `json:"model_name"`
	RelationField string           `json:"relation_field"`
	TargetField   string           `json:"target_field"`
	Results       []map[string]any `json:"results"`
}

type MergedItem struct {
	LayerData []map[string]any `json:"layer_data"`
	Flat      map[string]any   `json:"flat"`
}

type ProgressiveQueryResult struct {
	Layers []LayerResult `json:"layers"`
	Merged []MergedItem  `json:"merged"`
	Total  int           `json:"total"`
}

func graphQuery(ctx context.Context, sqlStr string) ([]map[string]any, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not connected")
	}
	rows, err := DB.QueryContext(ctx, sqlStr)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("columns: %w", err)
	}

	var results []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range cols {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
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

// ---------- 关联条件辅助 ----------

// dataValue 从实例查询结果行中取字段值（text 化）；字段缺失时 ok=false
func dataValue(r map[string]any, field string) (string, bool) {
	if field == "" {
		return "", false
	}
	if data, ok := r["data"].(map[string]any); ok {
		if v, ok := data[field]; ok && v != nil {
			return fmt.Sprintf("%v", v), true
		}
	}
	return "", false
}

func validConditions(conds []GraphJoinCondition) []GraphJoinCondition {
	var out []GraphJoinCondition
	for _, c := range conds {
		if c.Field != "" {
			out = append(out, c)
		}
	}
	return out
}

// edgeDef 描述相邻两层（前节点 -> 后节点）之间的关联方式
type edgeDef struct {
	conds       []GraphJoinCondition
	logic       string
	relField    string
	targetField string
}

func edgeOf(prev NodeDef) edgeDef {
	return edgeDef{
		conds:       validConditions(prev.Conditions),
		logic:       prev.Logic,
		relField:    prev.RelationField,
		targetField: prev.TargetField,
	}
}

// evalCondOp 在 Go 侧按字符串/数值语义评估单个条件（与 SQL 侧保持近似）
func evalCondOp(op, sv, tv string) bool {
	switch op {
	case "ne":
		return sv != tv
	case "contains":
		return strings.Contains(sv, tv)
	case "not_contains":
		return !strings.Contains(sv, tv)
	case "gt", "ge", "lt", "le":
		cmp := strings.Compare(sv, tv)
		if sf, err1 := strconv.ParseFloat(sv, 64); err1 == nil {
			if tf, err2 := strconv.ParseFloat(tv, 64); err2 == nil {
				switch {
				case sf < tf:
					cmp = -1
				case sf > tf:
					cmp = 1
				default:
					cmp = 0
				}
			}
		}
		switch op {
		case "gt":
			return cmp > 0
		case "ge":
			return cmp >= 0
		case "lt":
			return cmp < 0
		default:
			return cmp <= 0
		}
	default: // eq
		return sv == tv
	}
}

// condTargetValue 取对端值：TargetField 为空时按实例 ID 关联
func condTargetValue(curRow map[string]any, targetField string) (string, bool) {
	if targetField == "" {
		if id, ok := curRow["id"]; ok && id != nil {
			return fmt.Sprintf("%v", id), true
		}
		return "", false
	}
	return dataValue(curRow, targetField)
}

// matchEdge 判断上层结果行与当前结果行是否满足连线关联条件
func matchEdge(e edgeDef, prevRow, curRow map[string]any) bool {
	if len(e.conds) > 0 {
		if e.logic == "or" {
			for _, c := range e.conds {
				sv, ok1 := dataValue(prevRow, c.Field)
				tv, ok2 := condTargetValue(curRow, c.TargetField)
				if ok1 && ok2 && evalCondOp(c.Operator, sv, tv) {
					return true
				}
			}
			return false
		}
		for _, c := range e.conds {
			sv, ok1 := dataValue(prevRow, c.Field)
			tv, ok2 := condTargetValue(curRow, c.TargetField)
			if !ok1 || !ok2 || !evalCondOp(c.Operator, sv, tv) {
				return false
			}
		}
		return true
	}
	// 旧等值关联：上层 relation_field 值 == 当前层 target_field（缺省回落 relation_field）
	src, ok := dataValue(prevRow, e.relField)
	if !ok {
		return false
	}
	tf := e.targetField
	if tf == "" {
		tf = e.relField
	}
	tgt, ok := dataValue(curRow, tf)
	return ok && tgt == src
}

// buildConditionLayerSQL 基于上层结果集与多条件，生成分层查询 SQL。
// 将上层参与条件的字段物化为 VALUES 临时表，用 EXISTS 表达逐行配对语义，
// 从而支持 等于/不等于/包含/不包含/大于(等于)/小于(等于) 及 and/or 组合。
func buildConditionLayerSQL(nodes []NodeDef, idx int, prevResults []map[string]any) string {
	prev := nodes[idx-1]
	cur := nodes[idx]
	conds := validConditions(prev.Conditions)

	var fields []string
	seen := map[string]bool{}
	for _, c := range conds {
		if !seen[c.Field] {
			seen[c.Field] = true
			fields = append(fields, c.Field)
		}
	}
	colOf := map[string]string{}
	var cols []string
	for i, f := range fields {
		name := fmt.Sprintf("v%d", i)
		cols = append(cols, name)
		colOf[f] = "p." + name
	}

	var rows []string
	for _, r := range prevResults {
		var cells []string
		for _, f := range fields {
			if v, ok := dataValue(r, f); ok {
				cells = append(cells, fmt.Sprintf("'%s'", escapeSQL(v)))
			} else {
				cells = append(cells, "CAST(NULL AS text)")
			}
		}
		rows = append(rows, "("+strings.Join(cells, ",")+")")
	}

	joiner := " AND "
	if prev.Logic == "or" {
		joiner = " OR "
	}
	var parts []string
	for _, c := range conds {
		var right string
		if c.TargetField == "" {
			right = `n0.id::text`
		} else {
			right = fieldRef("n0", c.TargetField)
		}
		parts = append(parts, condSQLExpr(colOf[c.Field], right, c.Operator))
	}

	filterClause := ""
	if s := filterSQLOn(cur.Filters, "n0", cur.FilterLogic); s != "" {
		filterClause = "AND " + s
	}

	return fmt.Sprintf(
		`WITH prev(%s) AS (VALUES %s)
SELECT DISTINCT n0.*, ms.model_id FROM %s n0
JOIN model_settings ms ON ms.id = n0.model_definition_id
WHERE ms.model_id = '%s' AND n0.data->>'status' = 'true'
%s
AND EXISTS (SELECT 1 FROM prev p WHERE (%s))
ORDER BY n0.id DESC`,
		strings.Join(cols, ","), strings.Join(rows, ","),
		instanceTable(cur.ModelID), escapeSQL(cur.ModelID),
		filterClause,
		strings.Join(parts, joiner),
	)
}

// ---------- 逐层链路查询 ----------

func ProgressiveChainQuery(nodes []NodeDef, searchValue string, searchField string, fuzzyMatch bool) (*ProgressiveQueryResult, error) {
	if len(nodes) == 0 {
		return nil, fmt.Errorf("图谱至少需要一个节点")
	}

	if DB == nil {
		return nil, fmt.Errorf("数据库未连接")
	}

	ctx := context.Background()
	var layers []LayerResult
	var prevValues []string
	var prevResults []map[string]any

	for i, node := range nodes {
		var sql string
		table := instanceTable(node.ModelID)

		exists, err := perInstanceExists(ctx, table)
		if err != nil {
			return nil, fmt.Errorf("第 %d 层检查实例表失败(model=%s): %w", i+1, node.ModelID, err)
		}
		if !exists {
			log.Printf("[graph] 模型 %s 的实例表 %s 不存在，该层及后续层按空结果返回（可能模型已被删除或图谱节点配置异常）", node.ModelID, table)
			// 模型实例表不存在（模型已删除/未初始化/节点配置异常），后续层也无法关联，按空结果返回
			layers = append(layers, LayerResult{
				NodeIndex:     i,
				ModelID:       node.ModelID,
				ModelName:     node.ModelName,
				RelationField: node.RelationField,
				TargetField:   node.TargetField,
				Results:       []map[string]any{},
			})
			prevValues = nil
			prevResults = nil
			// 继续填充后续层为空，保持返回结构完整
			for j := i + 1; j < len(nodes); j++ {
				n := nodes[j]
				layers = append(layers, LayerResult{
					NodeIndex:     j,
					ModelID:       n.ModelID,
					ModelName:     n.ModelName,
					RelationField: n.RelationField,
					TargetField:   n.TargetField,
					Results:       []map[string]any{},
				})
			}
			break
		}

		if i == 0 {
			filterField := searchField
			if filterField == "" {
				filterField = node.RelationField
			}

			statusFilter := `AND n0.data->>'status' = 'true'`
			// 节点自身筛选条件：先过滤本模型实例，再参与后续关联
			nodeFilter := ""
			if s := filterSQLOn(node.Filters, "n0", node.FilterLogic); s != "" {
				nodeFilter = "AND " + s
			}

			if searchValue == "" || filterField == "" {
				sql = fmt.Sprintf(
					`SELECT n0.*, ms.model_id FROM %s n0 JOIN model_settings ms ON ms.id = n0.model_definition_id WHERE ms.model_id = '%s' %s %s ORDER BY n0.id DESC`,
					table, escapeSQL(node.ModelID), statusFilter, nodeFilter,
				)
			} else if fuzzyMatch {
				sql = fmt.Sprintf(
					`SELECT n0.*, ms.model_id FROM %s n0 JOIN model_settings ms ON ms.id = n0.model_definition_id WHERE ms.model_id = '%s' AND %s ILIKE '%%%s%%' %s %s ORDER BY n0.id DESC`,
					table, escapeSQL(node.ModelID), fieldRef("n0", filterField), escapeSQL(searchValue), statusFilter, nodeFilter,
				)
			} else {
				sql = fmt.Sprintf(
					`SELECT n0.*, ms.model_id FROM %s n0 JOIN model_settings ms ON ms.id = n0.model_definition_id WHERE ms.model_id = '%s' AND %s = '%s' %s %s ORDER BY n0.id DESC`,
					table, escapeSQL(node.ModelID), fieldRef("n0", filterField), escapeSQL(searchValue), statusFilter, nodeFilter,
				)
			}
		} else {
			conds := validConditions(nodes[i-1].Conditions)
			if len(conds) > 0 {
				// 多条件关联：以上层完整结果集做逐行配对过滤
				if len(prevResults) == 0 {
					layers = append(layers, LayerResult{
						NodeIndex:     i,
						ModelID:       node.ModelID,
						ModelName:     node.ModelName,
						RelationField: node.RelationField,
						TargetField:   node.TargetField,
						Results:       []map[string]any{},
					})
					prevValues = nil
					prevResults = nil
					continue
				}
				sql = buildConditionLayerSQL(nodes, i, prevResults)
			} else {
				if len(prevValues) == 0 {
					layers = append(layers, LayerResult{
						NodeIndex:     i,
						ModelID:       node.ModelID,
						ModelName:     node.ModelName,
						RelationField: node.RelationField,
						TargetField:   node.TargetField,
						Results:       []map[string]any{},
					})
					prevResults = nil
					continue
				}

				targetField := nodes[i-1].TargetField
				if targetField == "" {
					targetField = nodes[i-1].RelationField
				}

				var inCond []string
				for _, v := range prevValues {
					inCond = append(inCond, fmt.Sprintf("%s = '%s'", fieldRef("n0", targetField), escapeSQL(v)))
				}
				statusFilter := `AND n0.data->>'status' = 'true'`
				nodeFilter := ""
				if s := filterSQLOn(node.Filters, "n0", node.FilterLogic); s != "" {
					nodeFilter = "AND " + s
				}
				sql = fmt.Sprintf(
					`SELECT DISTINCT n0.*, ms.model_id FROM %s n0 JOIN model_settings ms ON ms.id = n0.model_definition_id WHERE ms.model_id = '%s' AND (%s) %s %s ORDER BY n0.id DESC`,
					table, escapeSQL(node.ModelID), strings.Join(inCond, " OR "), statusFilter, nodeFilter,
				)
			}
		}

		results, err := graphQuery(ctx, sql)
		if err != nil {
			return nil, fmt.Errorf("第 %d 层查询失败: %w", i+1, err)
		}

		layers = append(layers, LayerResult{
			NodeIndex:     i,
			ModelID:       node.ModelID,
			ModelName:     node.ModelName,
			RelationField: node.RelationField,
			TargetField:   node.TargetField,
			Results:       results,
		})

		prevResults = results
		if node.RelationField != "" && len(results) > 0 {
			prevValues = nil
			seen := map[string]bool{}
			for _, r := range results {
				if s, ok := dataValue(r, node.RelationField); ok {
					if !seen[s] {
						prevValues = append(prevValues, s)
						seen[s] = true
					}
				}
			}
		} else {
			prevValues = nil
		}
	}

	merged := buildMergedResults(layers, nodes)

	return &ProgressiveQueryResult{
		Layers: layers,
		Merged: merged,
		Total:  len(merged),
	}, nil
}

// enrichUserNames 从链路查询结果中收集 user_id，映射为可读的用户名，供前端展示。
func enrichUserNames(ctx context.Context, result *ProgressiveQueryResult) map[string]string {
	if result == nil || DB == nil {
		return nil
	}
	ids := map[string]bool{}
	for _, layer := range result.Layers {
		for _, row := range layer.Results {
			if v, ok := row["user_id"].(string); ok && v != "" {
				ids[v] = true
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	rows, err := DB.QueryContext(ctx, `SELECT id, username FROM users WHERE id = ANY($1)`, pq.Array(list))
	if err != nil {
		log.Printf("[graph] 查询用户名映射失败: %v", err)
		return nil
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var id, username string
		if err := rows.Scan(&id, &username); err != nil {
			continue
		}
		names[id] = username
	}
	if len(names) == 0 {
		return nil
	}
	return names
}

// buildMergedResults 沿链路做路径拼接：层间配对使用各自的关联条件（多条件或旧等值）
func buildMergedResults(layers []LayerResult, nodes []NodeDef) []MergedItem {
	if len(layers) == 0 || len(layers[0].Results) == 0 {
		return nil
	}

	var edges []edgeDef
	for i := 1; i < len(layers); i++ {
		var prev NodeDef
		if i-1 < len(nodes) {
			prev = nodes[i-1]
		}
		edges = append(edges, edgeOf(prev))
	}

	var allPaths [][]map[string]any

	var walk func(layerIdx int, prevRow map[string]any, path []map[string]any)
	walk = func(layerIdx int, prevRow map[string]any, path []map[string]any) {
		if layerIdx == len(layers) {
			p := make([]map[string]any, len(path))
			copy(p, path)
			allPaths = append(allPaths, p)
			return
		}
		items := layers[layerIdx].Results
		if len(items) == 0 {
			return
		}
		for _, item := range items {
			if layerIdx == 0 || matchEdge(edges[layerIdx-1], prevRow, item) {
				walk(layerIdx+1, item, append(path, item))
			}
		}
	}
	walk(0, nil, nil)

	var merged []MergedItem
	for _, path := range allPaths {
		flat := make(map[string]any)
		modelKeys := map[string]int{}

		for layerIdx, item := range path {
			layer := layers[layerIdx]
			modelKeys[layer.ModelID]++
			key := layer.ModelID
			if cnt := modelKeys[layer.ModelID]; cnt > 1 {
				key = fmt.Sprintf("%s_%d", layer.ModelID, cnt)
			}

			if data, ok := item["data"].(map[string]any); ok {
				for k, v := range data {
					flat[key+"."+k] = v
				}
			}
			for k, v := range item {
				if k != "data" {
					flat[key+"."+k] = v
				}
			}
		}

		merged = append(merged, MergedItem{
			LayerData: path,
			Flat:      flat,
		})
	}

	return merged
}
