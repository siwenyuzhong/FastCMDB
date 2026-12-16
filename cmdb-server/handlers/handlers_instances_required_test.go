package handlers

import (
	"strings"
	"testing"
)

// 必填校验必须把空数组视为未填：一对多/多对多关系在归一化后会写成 []any{}，
// 早先的 v == "" 判断把空数组漏过去了。
func TestIsEmptyFieldValue(t *testing.T) {
	empty := []any{nil, "", []any{}, []string{}}
	for _, v := range empty {
		if !isEmptyFieldValue(v) {
			t.Errorf("isEmptyFieldValue(%#v) = false, want true", v)
		}
	}
	nonEmpty := []any{0, 0.0, false, "x", []any{"a"}, []string{"a"}, map[string]any{}}
	for _, v := range nonEmpty {
		if isEmptyFieldValue(v) {
			t.Errorf("isEmptyFieldValue(%#v) = true, want false", v)
		}
	}
}

// 多值关系字段（一对多/多对多）必填时，传空数组必须报「是必填字段」，传非空数组则通过。
func TestNormalizeInstanceDataRequiredMultiRelation(t *testing.T) {
	fields := []any{
		map[string]any{"name": "name", "label": "名称", "type": "string"},
		map[string]any{
			"name": "tags", "label": "标签", "type": "relation", "required": true,
			"relation": map[string]any{"model_id": "tag", "relation_type": "manyToMany"},
		},
	}

	_, errs := normalizeInstanceData(map[string]any{"name": "n1", "tags": []any{}}, fields, "u", true)
	if !containsSubstr(errs, "标签 是必填字段") {
		t.Errorf("空数组应触发必填校验，errors=%v", errs)
	}

	_, errs = normalizeInstanceData(map[string]any{"name": "n1", "tags": []any{"t1"}}, fields, "u", true)
	if len(errs) > 0 {
		t.Errorf("非空数组不应报必填，errors=%v", errs)
	}
}

// 单值关系必填时，空字符串同样被拦下。
func TestNormalizeInstanceDataRequiredSingleRelation(t *testing.T) {
	fields := []any{
		map[string]any{
			"name": "owner", "label": "负责人", "type": "relation", "required": true,
			"relation": map[string]any{"model_id": "user", "relation_type": "manyToOne"},
		},
	}
	_, errs := normalizeInstanceData(map[string]any{"owner": ""}, fields, "u", true)
	if !containsSubstr(errs, "负责人 是必填字段") {
		t.Errorf("空字符串应触发必填校验，errors=%v", errs)
	}
}

func containsSubstr(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
