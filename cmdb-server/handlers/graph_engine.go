package handlers

import (
	"fmt"
	"strings"
)

type NodeDef struct {
	ModelID       string
	ModelName     string
	RelationField string
	TargetField   string
	// 多条件关联；非空时优先于 RelationField/TargetField 的等值关联
	Conditions []GraphJoinCondition
	Logic      string // and/or
	// 节点实例筛选：查询该层数据前先按条件过滤本模型实例
	Filters     []GraphFilterCondition
	FilterLogic string // and/or
}

// filterSQLOn 生成节点自身实例筛选的 SQL 布尔表达式；无有效条件时返回空串
func filterSQLOn(filters []GraphFilterCondition, alias, logic string) string {
	var parts []string
	for _, f := range filters {
		if f.Field == "" || f.Value == "" {
			continue
		}
		left := fieldRef(alias, f.Field)
		right := sqlStringLiteral(f.Value)
		parts = append(parts, condSQLExpr(left, right, f.Operator))
	}
	if len(parts) == 0 {
		return ""
	}
	joiner := " AND "
	if logic == "or" {
		joiner = " OR "
	}
	return "(" + strings.Join(parts, joiner) + ")"
}

const numericRe = `^-?[0-9]+([.][0-9]+)?$`

// condSQLExpr 生成单个关联条件的 SQL 布尔表达式，left/right 均为 text 类型 SQL 表达式
func condSQLExpr(left, right, op string) string {
	switch op {
	case "ne":
		return fmt.Sprintf("%s IS NOT NULL AND %s IS NOT NULL AND %s <> %s", left, right, left, right)
	case "contains":
		return fmt.Sprintf("strpos(%s, %s) > 0", left, right)
	case "not_contains":
		return fmt.Sprintf("%s IS NOT NULL AND %s IS NOT NULL AND strpos(%s, %s) = 0", left, right, left, right)
	case "gt", "ge", "lt", "le":
		sqlOp := map[string]string{"gt": ">", "ge": ">=", "lt": "<", "le": "<="}[op]
		return fmt.Sprintf(
			`CASE WHEN %s ~ '%s' AND %s ~ '%s' THEN (%s)::numeric %s (%s)::numeric ELSE %s %s %s END`,
			left, numericRe, right, numericRe,
			left, sqlOp, right,
			left, sqlOp, right,
		)
	default: // eq
		return fmt.Sprintf("%s = %s", left, right)
	}
}

// condSQLOn 生成两表别名间的关联条件表达式串（用于 JOIN ON / WHERE）
func condSQLOn(conds []GraphJoinCondition, prevAlias, nextAlias, logic string) string {
	var parts []string
	for _, c := range conds {
		if c.Field == "" {
			continue
		}
		left := fieldRef(prevAlias, c.Field)
		var right string
		if c.TargetField == "" {
			right = fmt.Sprintf("%s.id::text", nextAlias)
		} else {
			right = fieldRef(nextAlias, c.TargetField)
		}
		parts = append(parts, condSQLExpr(left, right, c.Operator))
	}
	if len(parts) == 0 {
		return ""
	}
	joiner := " AND "
	if logic == "or" {
		joiner = " OR "
	}
	return "(" + strings.Join(parts, joiner) + ")"
}

// edgeJoinSQL 返回相邻节点间的 JOIN 条件：优先多条件，否则旧的等值关联
func edgeJoinSQL(prev NodeDef, prevAlias, nextAlias string) string {
	if len(prev.Conditions) > 0 {
		if s := condSQLOn(prev.Conditions, prevAlias, nextAlias, prev.Logic); s != "" {
			return s
		}
	}
	return joinCondition(prevAlias, nextAlias, prev.RelationField, prev.TargetField)
}

type SQLQuery struct {
	Query       string   `json:"query"`
	Description string   `json:"description"`
	Params      []string `json:"params"`
}

func instanceTable(modelID string) string {
	return quoteIdent(modelID + "_instances")
}

func fieldRef(alias, field string) string {
	return fmt.Sprintf("%s.data->>%s", alias, sqlStringLiteral(field))
}

func joinCondition(prevAlias, nextAlias, sourceField, targetField string) string {
	src := fieldRef(prevAlias, sourceField)
	if targetField != "" {
		return fmt.Sprintf("%s = %s", fieldRef(nextAlias, targetField), src)
	}
	return fmt.Sprintf("%s.id = %s", nextAlias, src)
}

func GenerateForwardSQL(nodes []NodeDef, startInstanceID string, fuzzyMatch bool, searchField string) (*SQLQuery, error) {
	if len(nodes) < 2 {
		return nil, fmt.Errorf("图谱至少需要两个节点才能生成查询")
	}

	var joins []string
	var wheres []string

	filterField := nodes[0].RelationField
	if searchField != "" {
		filterField = searchField
	}

	wheres = append(wheres, fmt.Sprintf("ms0.model_id = '%s'", escapeSQL(nodes[0].ModelID)))
	if fuzzyMatch {
		wheres = append(wheres, fmt.Sprintf("%s ILIKE '%%%s%%'",
			fieldRef("n0", filterField),
			escapeSQL(startInstanceID)))
	} else {
		wheres = append(wheres, fmt.Sprintf("%s = '%s'",
			fieldRef("n0", filterField),
			escapeSQL(startInstanceID)))
	}
	wheres = append(wheres, `n0.data->>'status' = 'true'`)
	if s := filterSQLOn(nodes[0].Filters, "n0", nodes[0].FilterLogic); s != "" {
		wheres = append(wheres, s)
	}

	for i := 0; i < len(nodes)-1; i++ {
		if len(nodes[i].Conditions) == 0 && nodes[i].RelationField == "" {
			return nil, fmt.Errorf("第 %d 个节点缺少关联字段", i+1)
		}
		next := fmt.Sprintf("n%d", i+1)
		curr := fmt.Sprintf("n%d", i)
		table := instanceTable(nodes[i+1].ModelID)

		joins = append(joins, fmt.Sprintf(
			`%s %s ON %s`,
			table, next,
			edgeJoinSQL(nodes[i], curr, next),
		))
		joins = append(joins, fmt.Sprintf(
			`model_settings ms%d ON ms%d.id = %s.model_definition_id`,
			i+1, i+1, next,
		))
		wheres = append(wheres, fmt.Sprintf("ms%d.model_id = '%s'", i+1, escapeSQL(nodes[i+1].ModelID)))
		wheres = append(wheres, fmt.Sprintf(`%s.data->>'status' = 'true'`, next))
		if s := filterSQLOn(nodes[i+1].Filters, next, nodes[i+1].FilterLogic); s != "" {
			wheres = append(wheres, s)
		}
	}

	lastAlias := fmt.Sprintf("n%d", len(nodes)-1)
	firstTable := instanceTable(nodes[0].ModelID)
	query := fmt.Sprintf(
		`SELECT DISTINCT %s.*
FROM %s n0
JOIN model_settings ms0 ON ms0.id = n0.model_definition_id
JOIN %s
WHERE %s
ORDER BY %s.id DESC;`,
		lastAlias,
		firstTable,
		strings.Join(joins, "\nJOIN "),
		strings.Join(wheres, "\n  AND "),
		lastAlias,
	)

	return &SQLQuery{
		Query:       query,
		Description: fmt.Sprintf("正向遍历：%s", chainDesc(nodes)),
		Params:      []string{startInstanceID},
	}, nil
}

func GenerateReverseSQL(nodes []NodeDef, startInstanceID string, fuzzyMatch bool, searchField string) (*SQLQuery, error) {
	if len(nodes) < 2 {
		return nil, fmt.Errorf("图谱至少需要两个节点才能生成查询")
	}

	lastIdx := len(nodes) - 1
	var joins []string
	var wheres []string

	wheres = append(wheres, fmt.Sprintf("ms0.model_id = '%s'", escapeSQL(nodes[0].ModelID)))
	wheres = append(wheres, `n0.data->>'status' = 'true'`)
	if s := filterSQLOn(nodes[0].Filters, "n0", nodes[0].FilterLogic); s != "" {
		wheres = append(wheres, s)
	}

	for i := 0; i < len(nodes)-1; i++ {
		if len(nodes[i].Conditions) == 0 && nodes[i].RelationField == "" {
			return nil, fmt.Errorf("第 %d 个节点缺少关联字段", i+1)
		}
		curr := fmt.Sprintf("n%d", i)
		next := fmt.Sprintf("n%d", i+1)
		table := instanceTable(nodes[i+1].ModelID)

		joins = append(joins, fmt.Sprintf(
			`%s %s ON %s`,
			table, next,
			edgeJoinSQL(nodes[i], curr, next),
		))
		joins = append(joins, fmt.Sprintf(
			`model_settings ms%d ON ms%d.id = %s.model_definition_id`,
			i+1, i+1, next,
		))
		wheres = append(wheres, fmt.Sprintf("ms%d.model_id = '%s'", i+1, escapeSQL(nodes[i+1].ModelID)))
		wheres = append(wheres, fmt.Sprintf(`%s.data->>'status' = 'true'`, next))
		if s := filterSQLOn(nodes[i+1].Filters, next, nodes[i+1].FilterLogic); s != "" {
			wheres = append(wheres, s)
		}
	}

	filterField := nodes[lastIdx-1].TargetField
	if filterField == "" {
		filterField = nodes[lastIdx-1].RelationField
	}
	if searchField != "" {
		filterField = searchField
	}
	wheres = append(wheres, fmt.Sprintf(`n%d.data->>'status' = 'true'`, lastIdx))
	if fuzzyMatch {
		wheres = append(wheres, fmt.Sprintf("%s ILIKE '%%%s%%'",
			fieldRef(fmt.Sprintf("n%d", lastIdx), filterField),
			escapeSQL(startInstanceID)))
	} else {
		wheres = append(wheres, fmt.Sprintf("%s = '%s'",
			fieldRef(fmt.Sprintf("n%d", lastIdx), filterField),
			escapeSQL(startInstanceID)))
	}

	firstTable := instanceTable(nodes[0].ModelID)
	query := fmt.Sprintf(
		`SELECT DISTINCT n0.*
FROM %s n0
JOIN model_settings ms0 ON ms0.id = n0.model_definition_id
JOIN %s
WHERE %s
ORDER BY n0.id DESC;`,
		firstTable,
		strings.Join(joins, "\nJOIN "),
		strings.Join(wheres, "\n  AND "),
	)

	return &SQLQuery{
		Query:       query,
		Description: fmt.Sprintf("反向遍历：%s", chainDesc(nodes)),
		Params:      []string{startInstanceID},
	}, nil
}

func escapeSQL(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func chainDesc(nodes []NodeDef) string {
	var parts []string
	for _, n := range nodes {
		name := n.ModelName
		if name == "" {
			name = n.ModelID
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, " → ")
}
