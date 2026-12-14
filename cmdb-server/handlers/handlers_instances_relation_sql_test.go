package handlers

import (
	"strings"
	"testing"
)

// 反向关联筛选必须生成「非相关集合子查询」，不能退回逐行 EXISTS：
// 逐行 EXISTS 会对外层每一行扫描来源模型表并展开 JSON 数组，万级数据时查询会退化到分钟级。
func TestInverseRelationMatchCondIsSetBased(t *testing.T) {
	cond := inverseRelationMatchCond(`"Server_instances"`, "ip", "rel.id = ANY($3)", false)

	if strings.Contains(cond, "EXISTS (SELECT 1 FROM") {
		t.Fatalf("条件里不应出现逐行 EXISTS 反查: %s", cond)
	}
	if !strings.HasPrefix(cond, "t.id IN (") {
		t.Fatalf("期望生成 t.id IN (...) 集合判断, got: %s", cond)
	}
	// 单值与数组两种关联形态都要覆盖，且需要过滤空值，否则 NOT IN 会因 NULL 直接查不到数据。
	for _, want := range []string{
		`jsonb_typeof(rel.data->'ip') = 'string'`,
		`jsonb_array_elements_text`,
		`rel.id = ANY($3)`,
		`rel_elem IS NOT NULL`,
		`COALESCE(rel.data->>'ip', '') <> ''`,
	} {
		if !strings.Contains(cond, want) {
			t.Fatalf("条件缺少 %s: %s", want, cond)
		}
	}

	negated := inverseRelationMatchCond(`"Server_instances"`, "ip", "", true)
	if !strings.HasPrefix(negated, "t.id NOT IN (") {
		t.Fatalf("取反时应生成 t.id NOT IN (...), got: %s", negated)
	}
	if strings.Contains(negated, "rel.id") {
		t.Fatalf("未指定来源记录范围时不应带 id 过滤: %s", negated)
	}
}

// 关键字关联扩展与反向关联筛选都依赖 UNION 去重，避免同一 ID 集合被重复计算。
func TestInverseRelatedInstanceIDsSubqueryShape(t *testing.T) {
	sub := inverseRelatedInstanceIDsSubquery(`"Switch_instances"`, "uplink", "rel.id = $2")
	if strings.Count(sub, "rel.id = $2") != 2 {
		t.Fatalf("单值分支与数组分支都应带上来源记录范围: %s", sub)
	}
	if !strings.HasPrefix(sub, "(") || !strings.HasSuffix(sub, ")") {
		t.Fatalf("子查询必须整体加括号，便于拼进 OR 条件: %s", sub)
	}
}
