package handlers

import "testing"

// ruleMatch 的 contains 运算符：源值包含目标值（单向），数组逐元素判断。
func TestRuleMatchContains(t *testing.T) {
	cases := []struct {
		name string
		sv   any
		tv   any
		want bool
	}{
		// 防火墙端口 name contains 防火墙 ip：端口名包含防火墙的 ip
		{"端口名包含 ip", "10.105.255.254_port21", "10.105.255.254", true},
		// 单向语义：反过来（源更短）不成立
		{"ip 不包含端口名", "10.105.255.254", "10.105.255.254_port21", false},
		{"两侧完全相等", "abc", "abc", true},
		{"无公共子串", "10.105.255.254_port21", "10.101.51.6", false},
		{"源不含目标", "10.105.255.254_port21", "10.105.255.99", false},
		{"源空串不参与包含", "", "10.105.255.254", false},
		{"目标空串不参与包含", "10.105.255.254_port21", "", false},
		{"源为nil", nil, "10.105.255.254", false},
		{"目标为nil", "10.105.255.254_port21", nil, false},
		{"空白被裁剪后比较", "  10.105.255.254_port21  ", "10.105.255.254", true},
		{"源为数组任一元素包含目标", []any{"10.9.9.9_x", "10.105.255.254_port21"}, "10.105.255.254", true},
		{"源数组元素都不含目标", []any{"10.9.9.9_x", "10.8.8.8_y"}, "10.105.255.254", false},
		{"目标数组任一元素被包含", "10.105.255.254_port21", []any{"10.9.9.9", "10.105.255.254"}, true},
		{"目标数组都不被包含", "10.105.255.254_port21", []any{"10.9.9.9", "10.8.8.8"}, false},
	}
	for _, c := range cases {
		if got := ruleMatch("contains", c.sv, c.tv); got != c.want {
			t.Errorf("%s: ruleMatch(contains, %v, %v) = %v, want %v", c.name, c.sv, c.tv, got, c.want)
		}
	}
}

// ruleMatch 的 contained_by 运算符：源值被目标值包含（目标包含源），与 contains 方向相反。
func TestRuleMatchContainedBy(t *testing.T) {
	cases := []struct {
		name string
		sv   any
		tv   any
		want bool
	}{
		// 端口名 被包含于（含于）防火墙 ip 显然不成立；反过来才成立
		{"ip 被端口名包含", "10.105.255.254", "10.105.255.254_port21", true},
		{"端口名不被 ip 包含", "10.105.255.254_port21", "10.105.255.254", false},
		{"两侧完全相等", "abc", "abc", true},
		{"无公共子串", "10.101.51.6", "10.105.255.254_port21", false},
		{"源空串不参与包含", "", "10.105.255.254_port21", false},
		{"目标空串不参与包含", "10.105.255.254", "", false},
		{"源为nil", nil, "10.105.255.254_port21", false},
		{"目标为nil", "10.105.255.254", nil, false},
		{"空白被裁剪后比较", "  10.105.255.254  ", "10.105.255.254_port21", true},
		{"目标为数组任一元素含源", "10.105.255.254", []any{"10.9.9.9", "10.105.255.254_ha"}, true},
		{"目标数组都不含源", "10.105.255.254", []any{"10.9.9.9", "10.8.8.8"}, false},
	}
	for _, c := range cases {
		if got := ruleMatch("contained_by", c.sv, c.tv); got != c.want {
			t.Errorf("%s: ruleMatch(contained_by, %v, %v) = %v, want %v", c.name, c.sv, c.tv, got, c.want)
		}
	}
}

// contains 与 contained_by 必须互为反向：同一对值不可能两边都为真（除完全相等）。
func TestContainsAndContainedByAreOpposite(t *testing.T) {
	type pair struct{ sv, tv string }
	pairs := []pair{
		{"10.105.255.254_port21", "10.105.255.254"}, // 源长目标短
		{"10.105.255.254", "10.105.255.254_port21"}, // 源短目标长
		{"10.101.51.6", "10.105.255.254_port21"},    // 无关
	}
	for _, p := range pairs {
		c := ruleMatch("contains", p.sv, p.tv)
		cb := ruleMatch("contained_by", p.sv, p.tv)
		if c && cb {
			t.Errorf("contains 与 contained_by 同时为真: %q vs %q", p.sv, p.tv)
		}
		if c != ruleMatch("contained_by", p.tv, p.sv) {
			t.Errorf("contains(%q,%q) 应等于 contained_by(交换后)", p.sv, p.tv)
		}
	}
}

// in 与 eq 的既有语义不能被 contains 的引入改变。
func TestRuleMatchExistingOperatorsUnchanged(t *testing.T) {
	if !ruleMatch("in", "a", []any{"a", "b"}) {
		t.Error("in: 标量属于数组应当匹配")
	}
	// in 是成员语义，不是子串语义：防火墙 ip 与端口名不应因此匹配
	if ruleMatch("in", "10.105.255.254", "10.105.255.254_port21") {
		t.Error("in: 子串不应被当作成员匹配")
	}
	if !ruleMatch("eq", "abc", "abc") {
		t.Error("eq: 相等应当匹配")
	}
	if ruleMatch("eq", "10.105.255.254", "10.105.255.254_port21") {
		t.Error("eq: 不相等不应匹配")
	}
	// 未识别运算符回退到相等语义
	if !ruleMatch("", "abc", "abc") {
		t.Error("空运算符应回退为 eq")
	}
}
