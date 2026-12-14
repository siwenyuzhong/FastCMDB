package handlers

import (
	"strings"
	"testing"
)

// 新建实例命中唯一字段时必须报错（而不是静默把库里那条数据改掉），
// 提示要能看出：哪个字段、撞了哪个值、被哪条已有实例占用、该去哪儿改。
func TestUniqueConflictErrorMentionsFieldAndExistingInstance(t *testing.T) {
	fields := []any{
		map[string]any{"name": "name", "label": "名称", "type": "string"},
		map[string]any{"name": "uuid", "label": "UUID", "type": "string", "unique": true},
	}
	newData := map[string]any{"name": "新主机", "uuid": "abc-123"}
	existingData := map[string]any{"name": "已有主机A", "uuid": "abc-123"}

	msg := uniqueConflictError(fields, newData, existingData).Error()
	for _, want := range []string{"UUID", "abc-123", "已有主机A", "编辑"} {
		if !strings.Contains(msg, want) {
			t.Errorf("提示缺少 %q：%s", want, msg)
		}
	}
	// 冲突提示只列唯一字段，普通字段（名称）不应被当成唯一约束
	if strings.Contains(msg, "「名称」") {
		t.Errorf("非唯一字段出现在提示里：%s", msg)
	}
}

// 多个唯一字段（联合唯一）时，字段名与取值都要按名称排序后完整列出。
func TestUniqueConflictErrorListsAllUniqueFields(t *testing.T) {
	fields := []any{
		map[string]any{"name": "sn", "label": "序列号", "unique": true},
		map[string]any{"name": "asset_no", "label": "资产编号", "unique": true},
		// 没填值的唯一字段不参与查重（与 collectUniquePairs 一致）
		map[string]any{"name": "uuid", "label": "UUID", "unique": true},
		// 自动生成的关系字段不参与唯一校验
		map[string]any{"name": "rel", "label": "关联", "unique": true,
			"relation": map[string]any{"auto_generated": true}},
	}
	data := map[string]any{"sn": "SN-1", "asset_no": "A-1", "uuid": "", "rel": "x"}

	msg := uniqueConflictError(fields, data, map[string]any{}).Error()
	for _, want := range []string{"序列号", "资产编号", "SN-1", "A-1"} {
		if !strings.Contains(msg, want) {
			t.Errorf("提示缺少 %q：%s", want, msg)
		}
	}
	for _, notWant := range []string{"UUID", "关联"} {
		if strings.Contains(msg, notWant) {
			t.Errorf("提示不应包含 %q：%s", notWant, msg)
		}
	}
	// 查不到已有实例的展示名时，不应该留下空的「（已有一条实例：）」
	if strings.Contains(msg, "已有一条实例：）") {
		t.Errorf("空实例名未做兜底：%s", msg)
	}
}
