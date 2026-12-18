package handlers

import (
	"regexp"
	"strings"
	"testing"
)

func TestInstanceIndexName(t *testing.T) {
	// 确定性：同名输入必须得到同名输出（裁剪逻辑依赖前后一致）
	a := instanceIndexName(`IPAddress_instances`, instanceIdxKindSort, "")
	b := instanceIndexName("IPAddress_instances", instanceIdxKindSort, "")
	if a != b {
		t.Fatalf("带引号与不带引号的表名应生成同一索引名: %s vs %s", a, b)
	}
	if !regexp.MustCompile(`^idx_[a-z0-9_]+_[a-z]+_[0-9a-f]{8}$`).MatchString(a) {
		t.Fatalf("索引名应为安全标识符: %s", a)
	}
	if len(a) > 63 {
		t.Fatalf("索引名超过 PG 63 字节上限: %s", a)
	}

	// 不同字段 → 不同索引名；相同字段 → 相同索引名
	f1 := instanceIndexName(`x_instances`, instanceIdxKindFiel, "主机名")
	f2 := instanceIndexName(`x_instances`, instanceIdxKindFiel, "ip地址")
	f3 := instanceIndexName(`x_instances`, instanceIdxKindFiel, "主机名")
	if f1 == f2 || f1 != f3 {
		t.Fatalf("字段索引名冲突或不稳定: %s %s %s", f1, f2, f3)
	}

	// 超长/全中文表名仍产出合法且 <=63 字节的名字
	long := instanceIndexName(`超长模型编码超长模型编码超长模型编码超长模型编码超长模型编码_instances`, instanceIdxKindSort, "")
	if len(long) > 63 || !strings.HasPrefix(long, "idx_") {
		t.Fatalf("异常表名索引名越界: %s (%d)", long, len(long))
	}
}

func TestFieldIndexDDL(t *testing.T) {
	// 回归：表达式索引必须双层括号，单层会被 PG 按列引用解析而报语法错误
	sql := fieldIndexDDL("idx_x_f_01234567", `"X_instances"`, "(data->>'ip')")
	if !strings.Contains(sql, `ON "X_instances" ((data->>'ip'))`) {
		t.Fatalf("表达式索引语句缺少外层表达式括号: %s", sql)
	}
}

func TestFieldIndexExpr(t *testing.T) {
	cases := []struct {
		typ  string
		want string // 与 buildFieldCompare 的查询表达式逐字对应
		ok   bool
	}{
		{"number", "(CAST(data->>'n' AS NUMERIC))", true},
		{"float", "(CAST(data->>'n' AS NUMERIC))", true},
		{"boolean", "((data->>'n')::boolean)", true},
		{"date", "(LEFT(data->>'n', 10))", true},
		{"datetime", "(data->>'n')", true},
		{"string", "(data->>'n')", true},
		{"select", "(data->>'n')", true},
		{"relation", "", false},
		{"array", "", false},
		{"json", "", false},
	}
	for _, c := range cases {
		got, ok := fieldIndexExpr(c.typ, "n")
		if ok != c.ok || got != c.want {
			t.Errorf("type=%s got=(%q,%v) want=(%q,%v)", c.typ, got, ok, c.want, c.ok)
		}
	}
}
