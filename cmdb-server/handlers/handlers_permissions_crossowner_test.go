package handlers

import (
	"reflect"
	"testing"
)

// 跨归属判定的核心口径（回归自「admin 建的模型其它管理员改不动」）：
// 显式 deny 必须压过单资源授权与跨归属权限点，其余情况任一命中即放行。
func TestCrossOwnerWriteAllowed(t *testing.T) {
	cases := []struct {
		name         string
		deny         bool
		allow        bool
		hasManageAll bool
		want         bool
	}{
		{"无任何授权", false, false, false, false},
		{"仅跨归属权限点", false, false, true, true},
		{"仅单资源授权", false, true, false, true},
		{"两者都有", false, true, true, true},
		{"显式拒绝覆盖权限点", true, false, true, false},
		{"显式拒绝覆盖单资源授权", true, true, false, false},
	}
	for _, c := range cases {
		if got := crossOwnerAccessAllowed(c.deny, c.allow, c.hasManageAll); got != c.want {
			t.Errorf("%s: crossOwnerAccessAllowed(%v,%v,%v) = %v, want %v", c.name, c.deny, c.allow, c.hasManageAll, got, c.want)
		}
	}
}

// 资源级授权里代表同一个操作的几种权限码写法都要认（与 BuildDataScopeCondition 口径一致）。
func TestResourcePermissionCodeVariants(t *testing.T) {
	if got := resourcePermissionCodeVariants("model:update"); !reflect.DeepEqual(got, []string{"model:update", "*", "update"}) {
		t.Fatalf("完整码/通配/裸动作三种写法都要认: %v", got)
	}
	// 无冒号时不产生空的裸动作条目
	if got := resourcePermissionCodeVariants("read"); !reflect.DeepEqual(got, []string{"read", "*"}) {
		t.Fatalf("无冒号权限码应只返回本身与通配: %v", got)
	}
	// 末段为空（如 "model:"）同样不产生空串
	if got := resourcePermissionCodeVariants("model:"); !reflect.DeepEqual(got, []string{"model:", "*"}) {
		t.Fatalf("空动作段不应入列: %v", got)
	}
}

// 同一个模型有两个标识（定义 uuid 与业务 model_id），任一个被授权都要命中；
// 通配 '*' 始终参与查询，空值与重复值不产生冗余条件。
func TestResourceIDsWithWildcard(t *testing.T) {
	if got := resourceIDsWithWildcard(nil); !reflect.DeepEqual(got, []string{"*"}) {
		t.Fatalf("不传资源 ID 时应只查通配授权: %v", got)
	}
	got := resourceIDsWithWildcard([]string{" 3f2a... ", "", "host", "3f2a...", "*"})
	want := []string{"*", "3f2a...", "host"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("应去空白/去重且保留顺序: got=%v want=%v", got, want)
	}
}
