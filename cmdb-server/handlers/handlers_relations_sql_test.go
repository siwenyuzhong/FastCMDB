package handlers

import (
	"os"
	"strings"
	"testing"
)

// 字段名迁移与孤儿字段清理都不允许把字段名拼进 SQL 字面量：
// 含引号/逗号/花括号的字段名曾会破坏 jsonb_set / text[] 语句。
func TestFieldNameSQLUsesParameters(t *testing.T) {
	raw, err := os.ReadFile("handlers_relations.go")
	if err != nil {
		t.Fatalf("读取 handlers_relations.go 失败: %v", err)
	}
	src := string(raw)
	for _, forbidden := range []string{
		"jsonb_set(data, '{%s}'",
		`data->'%s'`,
		`WHERE data ? '%s'`,
		`"{" + strings.Join(validNames, ",") + "}"`,
	} {
		if strings.Contains(src, forbidden) {
			t.Errorf("检出字段名直接拼 SQL 字面量的旧写法: %s", forbidden)
		}
	}
	for _, want := range []string{
		`jsonb_set(data, ARRAY[$1::text]`,
		`#- ARRAY[$3::text]`,
		"pq.Array(validNames)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("参数化写法缺失: %s", want)
		}
	}
}
