package handlers

import (
	"reflect"
	"testing"
)

// 删除模型的「仍被引用」提示要把引用方模型名去重后列出：
// 同一个模型可能有多条关系字段指向被删模型，重复报名字会让用户分不清到底几个模型挡着。
func TestUniqueNonEmpty(t *testing.T) {
	got := uniqueNonEmpty([]string{"测试C", "测试C", " 测试D ", "", "测试C", "测试B"})
	want := []string{"测试C", "测试D", "测试B"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("去重结果不符: got=%v want=%v", got, want)
	}
	if got := uniqueNonEmpty(nil); len(got) != 0 {
		t.Fatalf("空输入应返回空切片: %v", got)
	}
}

// 删除模型的步骤序号按实际出现的步骤顺延：无数据时第一步应是「解除关系」而不是跳过 ①。
func TestStepNo(t *testing.T) {
	cases := map[int]string{0: "①", 1: "②", 9: "⑩", 10: "11"}
	for in, want := range cases {
		if got := stepNo(in); got != want {
			t.Fatalf("stepNo(%d) = %q, want %q", in, got, want)
		}
	}
}
