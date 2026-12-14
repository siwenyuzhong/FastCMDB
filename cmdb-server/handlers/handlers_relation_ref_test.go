package handlers

import "testing"

// 关系字段里的 model_id 有两种合法形态：模型定义主键 uuid（前端编辑字段下拉框写回的），
// 以及业务 model_id（模型导入 normalizeImportedRelationRefs 归一后写入的）。
// 只要哪条解析路径漏了双键，就会表现成「导入后拓扑双击说没有关联关系 / 反向字段补不上」，
// 而去模型配置里编辑一次字段保存后症状又消失（前端 resolveRefToUuid 把它换成了 uuid）。
func TestRelationModelRefAcceptsDualKeys(t *testing.T) {
	ms := &ModelSetting{ID: "b-uuid", ModelID: "physics_server"}

	// 两个 key 都必须能定位到同一个模型定义
	keys := modelRefKeysOfModel(ms)
	if len(keys) != 2 || keys[0] != ms.ID || keys[1] != ms.ModelID {
		t.Fatalf("应同时给出主键与业务 model_id，实际 %v", keys)
	}
	for _, k := range keys {
		if !modelRefMatches(ms, k) {
			t.Fatalf("引用 %q 应命中模型定义", k)
		}
	}
}

// 导入数据的固有形态：关系字段里存的是业务 model_id，而不是 uuid。
// 这个用例钉住「按业务 model_id 引用也能判断出是同一个模型」。
func TestRelationModelRefMatchesImportedShape(t *testing.T) {
	ms := &ModelSetting{ID: "b-uuid", ModelID: "physics_server"}

	imported := map[string]any{"model_id": "physics_server"}
	if !modelRefMatches(ms, toStr(imported["model_id"])) {
		t.Fatal("导入后 model_id 为业务 model_id 时必须能匹配到模型定义")
	}

	edited := map[string]any{"model_id": "b-uuid"}
	if !modelRefMatches(ms, toStr(edited["model_id"])) {
		t.Fatal("配置页保存后的 uuid 形态同样必须能匹配")
	}

	if modelRefMatches(ms, "other_model") {
		t.Fatal("无关的 model_id 不应误匹配")
	}
}

// 反向字段的 source_model_id 与正向字段的 model_id 走同一套双键语义，
// 否则导入后的模型里反向关系永远解析不出源字段。
func TestInverseSourceModelRefDualKeys(t *testing.T) {
	ms := &ModelSetting{ID: "a-uuid", ModelID: "physical_server"}
	if !modelRefMatches(ms, "physical_server") || !modelRefMatches(ms, "a-uuid") {
		t.Fatal("source_model_id 的两种形态都应命中源模型")
	}
}
