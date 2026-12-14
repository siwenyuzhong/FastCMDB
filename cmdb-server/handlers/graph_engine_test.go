package handlers

import (
	"strings"
	"testing"
)

// 图引擎的表名与字段名直接拼进 SQL，必须经 quoteIdent / sqlStringLiteral 转义，
// 否则模型编码或字段名里带引号就能跳出标识符边界。
func TestInstanceTableQuotesIdentifier(t *testing.T) {
	got := instanceTable(`a"b`)
	want := `"a""b_instances"`
	if got != want {
		t.Fatalf("instanceTable 转义不符合预期: got %q want %q", got, want)
	}
	// 正常模型编码不应被改动
	if n := instanceTable("host"); n != `"host_instances"` {
		t.Fatalf("普通模型编码被误改: %q", n)
	}
}

func TestFieldRefEscapesSingleQuote(t *testing.T) {
	got := fieldRef("n0", "a'b")
	if !strings.Contains(got, `'a''b'`) {
		t.Fatalf("字段名中的单引号未被转义: %q", got)
	}
	// 不能出现裸的未闭合字面量
	if strings.Contains(got, `'a'b'`) {
		t.Fatalf("字段名转义后仍可跳出字面量: %q", got)
	}
}

// 过滤条件的值走 sqlStringLiteral，同样不能被单引号截断。
func TestFilterSQLOnEscapesValue(t *testing.T) {
	sql := filterSQLOn([]GraphFilterCondition{{Field: "name", Value: "x' OR '1'='1", Operator: "eq"}}, "n0", "and")
	if strings.Contains(sql, "'1'='1'") {
		t.Fatalf("过滤值注入未被转义: %s", sql)
	}
	if !strings.Contains(sql, `'x'' OR ''1''=''1'`) {
		t.Fatalf("过滤值转义结果不符合预期: %s", sql)
	}
}
