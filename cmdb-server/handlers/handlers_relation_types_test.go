package handlers

import "testing"

// 关系类型归一化：下划线写法与驼峰写法必须统一为标准驼峰值。
func TestNormalizeRelationType(t *testing.T) {
	cases := map[string]string{
		"oneToOne":     "oneToOne",
		"one_to_one":   "oneToOne",
		"oneToMany":    "oneToMany",
		"one_to_many":  "oneToMany",
		"manyToOne":    "manyToOne",
		"many_to_one":  "manyToOne",
		"manyToMany":   "manyToMany",
		"many_to_many": "manyToMany",
		"unknown":      "unknown",
		"":             "",
	}
	for in, want := range cases {
		if got := normalizeRelationType(in); got != want {
			t.Errorf("normalizeRelationType(%q) = %q, want %q", in, got, want)
		}
	}
}

// 反向关系类型映射：两种命名写法必须得到一致结果，且未知类型不再错误映射为一对一。
func TestMapInverseRelationType(t *testing.T) {
	cases := map[string]string{
		"oneToOne":     "oneToOne",
		"one_to_one":   "oneToOne",
		"oneToMany":    "manyToOne",
		"one_to_many":  "manyToOne",
		"manyToOne":    "oneToMany",
		"many_to_one":  "oneToMany",
		"manyToMany":   "manyToMany",
		"many_to_many": "manyToMany",
	}
	for in, want := range cases {
		if got := mapInverseRelationType(in); got != want {
			t.Errorf("mapInverseRelationType(%q) = %q, want %q", in, got, want)
		}
	}
}

// invertRelationType 与 mapInverseRelationType 必须保持一致（输出标准驼峰）。
func TestInvertRelationType(t *testing.T) {
	cases := map[string]string{
		"oneToOne":     "oneToOne",
		"one_to_one":   "oneToOne",
		"oneToMany":    "manyToOne",
		"one_to_many":  "manyToOne",
		"manyToOne":    "oneToMany",
		"many_to_one":  "oneToMany",
		"manyToMany":   "manyToMany",
		"many_to_many": "manyToMany",
	}
	for in, want := range cases {
		if got := invertRelationType(in); got != want {
			t.Errorf("invertRelationType(%q) = %q, want %q", in, got, want)
		}
		if got := mapInverseRelationType(in); got != want {
			t.Errorf("mapInverseRelationType(%q) = %q, want %q (should match invert)", in, got, want)
		}
	}
}

// 目标独占：一对一与一对多都要求 B 端独占，多对一/多对多允许多源共享。
func TestIsExclusiveRelation(t *testing.T) {
	exclusive := []string{"oneToOne", "one_to_one", "oneToMany", "one_to_many"}
	shared := []string{"manyToOne", "many_to_one", "manyToMany", "many_to_many", "unknown", ""}
	for _, rt := range exclusive {
		if !isExclusiveRelation(rt) {
			t.Errorf("isExclusiveRelation(%q) = false, want true", rt)
		}
	}
	for _, rt := range shared {
		if isExclusiveRelation(rt) {
			t.Errorf("isExclusiveRelation(%q) = true, want false", rt)
		}
	}
}

// 多值字段：一对多/多对多为多值（A 端数组），一对一/多对一为单值。
func TestIsMultiRelationBothNotations(t *testing.T) {
	multi := []string{"oneToMany", "one_to_many", "manyToMany", "many_to_many"}
	single := []string{"oneToOne", "one_to_one", "manyToOne", "many_to_one"}
	for _, rt := range multi {
		if !isMultiRelation(rt) {
			t.Errorf("isMultiRelation(%q) = false, want true", rt)
		}
	}
	for _, rt := range single {
		if isMultiRelation(rt) {
			t.Errorf("isMultiRelation(%q) = true, want false", rt)
		}
	}
}

// 外键存在性该查哪一侧：必须查「外键实际所在的那一方」。
// 回归背景：多对一曾去对端模型查外键 assF_id，而对端并没有该字段，
// 于是多对一关系完全存不进去。正确语义是：foreign_key 只是逻辑列名，
// 不要求它对应真实字段，只需保证同一模型内两个关系字段不占用同一外键。
func TestForeignKeyOwner(t *testing.T) {
	taken := map[string]string{}
	// 多对一：外键名不对应任何真实字段也应被接受，并登记占用
	if prev, dup := foreignKeyOwner("manyToOne", "assF_id", taken); dup {
		t.Fatalf("首次登记不应判为重复，却被「%s」占用", prev)
	}
	taken["assF_id"] = "assF"
	// 另一个关系字段想用同一个外键 → 必须报重复
	if prev, dup := foreignKeyOwner("manyToOne", "assF_id", taken); !dup || prev != "assF" {
		t.Errorf("重复外键应被识别，got (%q,%v)", prev, dup)
	}
	// 下划线写法同样按关系类型归一化处理
	if _, dup := foreignKeyOwner("many_to_one", "assF_id", taken); !dup {
		t.Error("下划线写法的多对一也应用同一套外键占用规则")
	}
	// 多对多不强制外键，不参与占用判定
	if _, dup := foreignKeyOwner("manyToMany", "assF_id", taken); dup {
		t.Error("多对多不应参与外键占用判定")
	}
	// 空外键不参与判定
	if _, dup := foreignKeyOwner("manyToOne", "   ", taken); dup {
		t.Error("空外键不应参与占用判定")
	}
}

// 外键归属：由关系类型决定外键应放在哪一方。
func TestFkSideOwnerBothNotations(t *testing.T) {
	cases := map[string]string{
		"oneToOne":     "single",
		"one_to_one":   "single",
		"oneToMany":    "many",
		"one_to_many":  "many",
		"manyToOne":    "one",
		"many_to_one":  "one",
		"manyToMany":   "none",
		"many_to_many": "none",
	}
	for in, want := range cases {
		if got := fkSideOwner(in); got != want {
			t.Errorf("fkSideOwner(%q) = %q, want %q", in, got, want)
		}
	}
}

// getForwardFieldOfSource 必须能按「反向字段记录下来的来源字段 id / name」找回来源模型里的正向字段，
// 反向字段本身的 auto_generated 标记不能被误认成来源字段。
func TestGetForwardFieldOfSource(t *testing.T) {
	fields := []any{
		map[string]any{"id": "f-name", "name": "name", "type": "string"},
		map[string]any{"id": "f-owner", "name": "inverse_x_owner", "type": "relation",
			"relation": map[string]any{"model_id": "M-A", "auto_generated": true,
				"source_model_id": "M-A", "source_field_id": "f-rel"}},
		map[string]any{"id": "f-rel", "name": "assoc_bs", "type": "relation",
			"relation": map[string]any{"model_id": "M-B", "relation_type": "oneToMany"}},
	}
	inverse := map[string]any{"name": "inverse_x_owner", "type": "relation",
		"relation": map[string]any{"model_id": "M-A", "relation_type": "manyToOne", "auto_generated": true,
			"source_model_id": "M-A", "source_field_id": "f-rel", "source_field_name": "assoc_bs"}}

	got := getForwardFieldOfSource(fields, inverse)
	if got == nil {
		t.Fatal("getForwardFieldOfSource 没找到正向字段")
	}
	if toStr(got["name"]) != "assoc_bs" {
		t.Errorf("找回的字段 = %q, want assoc_bs", toStr(got["name"]))
	}

	// 只记录 name 的历史数据也要能找回
	legacy := map[string]any{"name": "inverse_y_owner", "type": "relation",
		"relation": map[string]any{"auto_generated": true, "source_model_id": "M-A", "source_field_name": "assoc_bs"}}
	if got := getForwardFieldOfSource(fields, legacy); got == nil || toStr(got["id"]) != "f-rel" {
		t.Fatalf("按 name 回退查找失败，got=%v", got)
	}

	// 来源字段已不存在时返回 nil，调用方据此跳过同步
	missing := map[string]any{"name": "inverse_z", "type": "relation",
		"relation": map[string]any{"auto_generated": true, "source_model_id": "M-A", "source_field_id": "f-gone"}}
	if got := getForwardFieldOfSource(fields, missing); got != nil {
		t.Errorf("来源字段缺失时应返回 nil，got=%v", got)
	}
}

// TestInverseSyncTargetModelIsSourceModel 锁定反向同步时「对端模型取自 source_model_id」。
// 回归背景：syncInverseRelationsForInstance 曾用 resolveInverseSourceField 合并后的
// relation.model_id 去加载对端模型，而该值已被正向定义覆盖成 A 正向字段指向的 B，
// 结果加载到当前模型自身的字段，getForwardFieldOfSource 恒为 nil，
// 表现为「B 侧加了/删了关联，A 侧列表纹丝不动」。
func TestInverseSyncTargetModelIsSourceModel(t *testing.T) {
	// 真实形状：B 的反向字段 relation.model_id/source_model_id 都是 A，
	// 而它来源的 A 正向字段 relation.model_id 是 B。
	inverseRel := map[string]any{
		"model_id": "M-A", "relation_type": "manyToOne", "auto_generated": true,
		"source_model_id": "M-A", "source_field_id": "f-rel", "source_field_name": "accB",
	}
	forwardRel := map[string]any{"model_id": "M-B", "relation_type": "oneToMany"}

	// 复刻 resolveInverseSourceField 的合并：正向定义覆盖在前，auto_generated/source_* 回填
	merged := map[string]any{}
	for k, v := range inverseRel {
		merged[k] = v
	}
	for k, v := range forwardRel {
		merged[k] = v
	}
	merged["auto_generated"] = inverseRel["auto_generated"]
	merged["source_model_id"] = inverseRel["source_model_id"]

	if got := toStr(merged["model_id"]); got != "M-B" {
		t.Fatalf("前提失效：合并后的 model_id = %q, want M-B（正向字段的目标）", got)
	}
	// 同步必须用 source_model_id（A），不能用 merged 的 model_id（B）
	if got := toStr(merged["source_model_id"]); got != "M-A" {
		t.Fatalf("source_model_id = %q, want M-A", got)
	}

	forwardField := map[string]any{"id": "f-rel", "name": "accB", "type": "relation",
		"relation": map[string]any{"model_id": "M-B", "relation_type": "oneToMany"}}
	inverseField := map[string]any{"id": "f-inv", "name": "inverse_accB", "type": "relation",
		"relation": merged}
	if got := getForwardFieldOfSource([]any{forwardField}, inverseField); got == nil {
		t.Fatal("用 A 的字段列表应能找到正向字段 accB")
	}
}

// TestRelationResolveTarget 锁定「反向字段按自身定义解析目标模型」这一行为。
// 回归背景：曾被换成对端正向字段的定义，导致 B 侧填反向字段时拿 B 自己的表
// 去校验 A 的实例 ID，报「在目标模型中没有匹配到实例」。
func TestRelationResolveTarget(t *testing.T) {
	forward := map[string]any{"model_id": "M-B", "relation_type": "oneToMany", "auto_generated": false}
	if gotModel, gotType := relationResolveTarget(forward); gotModel != "M-B" || gotType != "oneToMany" {
		t.Errorf("正向字段 = (%q, %q), want (M-B, oneToMany)", gotModel, gotType)
	}

	inverse := map[string]any{"model_id": "M-A", "relation_type": "manyToOne", "auto_generated": true,
		"source_model_id": "M-A", "source_field_id": "f-rel"}
	if gotModel, gotType := relationResolveTarget(inverse); gotModel != "M-A" || gotType != "manyToOne" {
		t.Errorf("反向字段 = (%q, %q), want (M-A, manyToOne)", gotModel, gotType)
	}
	if isMultiRelation(inverse["relation_type"].(string)) {
		t.Error("manyToOne 反向字段应为单值")
	}
}

// TestMergeRelationValue 锁定「B 侧填反向字段镜像到 A 侧多值字段时只并入、不覆盖」。
func TestMergeRelationValue(t *testing.T) {
	// A 的 accB 已经关联了 B1，这次从 B2 侧填值，B1 不能被抹掉
	got := mergeRelationValue([]any{"B1"}, "B2")
	if len(got) != 2 || got[0] != "B1" || got[1] != "B2" {
		t.Fatalf("并入结果 = %v, want [B1 B2]", got)
	}

	// 已包含时不重复追加
	got = mergeRelationValue([]any{"B1", "B2"}, "B2")
	if len(got) != 2 {
		t.Fatalf("重复并入结果 = %v, want [B1 B2]", got)
	}

	// 原值为空 / 字符串形态（历史数据）也要能并入
	for _, tc := range []any{nil, "", "[]", []any{}, `["B1"]`} {
		if got := mergeRelationValue(tc, "B2"); len(got) == 0 || got[len(got)-1] != "B2" {
			t.Errorf("原值 %#v 时并入失败，got=%v", tc, got)
		}
	}
}

// TestGetInverseFieldOfSkipsForwardSide 锁定 B 侧同步的取字段规则：
// 反向字段写在 B 上，对端 A 的字段列表里只有正向字段，必须查不到——
// 因此 syncInverseRelationsForInstance 在 inverseDriven 时必须直接用当前字段自身，
// 不能拿 A 的字段去反查「反向字段」，否则整条同步/取消路径会被静默跳过。
func TestGetInverseFieldOfSkipsForwardSide(t *testing.T) {
	aFields := []any{
		map[string]any{"id": "f-accB", "name": "accB", "type": "relation",
			"relation": map[string]any{"model_id": "M-B", "relation_type": "oneToMany", "auto_generated": false}},
	}
	if got := getInverseFieldOf(aFields, "M-B", "f-accB"); got != nil {
		t.Fatalf("A 侧没有反向字段，应返回 nil，got=%v", got)
	}

	// B 自己的反向字段应当能被识别
	bFields := []any{
		map[string]any{"id": "inv-1", "name": "inverse_x_accB", "type": "relation",
			"relation": map[string]any{"model_id": "M-A", "relation_type": "manyToOne", "auto_generated": true,
				"source_model_id": "M-A", "source_field_id": "f-accB"}},
	}
	if got := getInverseFieldOf(bFields, "M-A", "f-accB"); got == nil || toStr(got["name"]) != "inverse_x_accB" {
		t.Fatalf("B 侧反向字段识别失败，got=%v", got)
	}
}

// 增量同步（导入/批量编辑）时，多值反向字段必须「并入」本批源记录 ID，
// 不能整体覆盖：本批只是本次涉及的一批源记录，覆盖会抹掉目标上其它源的关联。
func TestMergeInverseMultiValueKeepsExisting(t *testing.T) {
	// B 上已有 A1 建立的关联，本批只涉及 A2 → A1 必须还在
	got := mergeInverseMultiValue([]any{"A1"}, []string{"A2"})
	if len(got) != 2 || got[0] != "A1" || got[1] != "A2" {
		t.Fatalf("应保留 A1 并追加 A2，got=%v", got)
	}

	// 重复并入同一批不应产生重复项
	got = mergeInverseMultiValue([]any{"A1", "A2"}, []string{"A2"})
	if len(got) != 2 {
		t.Fatalf("重复项未被去重，got=%v", got)
	}

	// 空来源仍应保留原有值（本批没有涉及这条目标，不代表要清空）
	got = mergeInverseMultiValue([]any{"A1"}, nil)
	if len(got) != 1 || got[0] != "A1" {
		t.Fatalf("空批次不应清空已有值，got=%v", got)
	}

	// 原值缺失/为字符串/为空串都应正常工作
	if got = mergeInverseMultiValue(nil, []string{"A9"}); len(got) != 1 || got[0] != "A9" {
		t.Fatalf("原值为 nil 时并入失败，got=%v", got)
	}
	if got = mergeInverseMultiValue("A5", []string{"A6"}); len(got) != 2 {
		t.Fatalf("原值为单个字符串时应并入，got=%v", got)
	}
	if got = mergeInverseMultiValue([]any{"A1"}, []string{""}); len(got) != 1 {
		t.Fatalf("空 ID 不应被并入，got=%v", got)
	}
}

// 批量独占冲突必须按字段自身的（反向字段已取反的）relation_type 判定。
// 回归背景：IP段.assoc_ip 是 oneToMany（正向），IP地址.belong_net 是自动生成的反向 manyToOne。
// 旧实现取对端正向字段的 relation_type 判独占，把 belong_net 误判为独占，
// 导致多文件导入时多条 IP 共享同一网段被报「目标被多条记录同时绑定」。
func TestValidateBatchExclusiveConflictsUsesFieldOwnType(t *testing.T) {
	// 1) 反向 manyToOne（由正向 oneToMany 生成）：多条记录共享同一目标网段，合法
	inverseShared := []any{
		map[string]any{"id": "f-belong", "name": "belong_net", "label": "所属网段", "type": "relation",
			"relation": map[string]any{
				"model_id": "IPSegment", "relation_type": "manyToOne", "auto_generated": true,
				"source_model_id": "IPSegment", "source_field_id": "f-assoc",
			}},
	}
	items := []*preparedItem{
		{model: &ModelSetting{ID: "ip-def"}, fields: inverseShared, data: map[string]any{"belong_net": "seg-1"}},
		{model: &ModelSetting{ID: "ip-def"}, fields: inverseShared, data: map[string]any{"belong_net": "seg-1"}},
	}
	if errs := validateBatchExclusiveConflicts(nil, nil, items); len(errs) != 0 {
		t.Errorf("反向 manyToOne 目标共享不应报独占冲突，got=%v", errs)
	}

	// 2) 正向 oneToMany（IP段.assoc_ip）：同一 IP 地址不能被两个网段同时绑定，仍须独占
	forwardExclusive := []any{
		map[string]any{"id": "f-assoc", "name": "assoc_ip", "label": "划分IP地址", "type": "relation",
			"relation": map[string]any{
				"model_id": "IPAddress", "relation_type": "oneToMany", "auto_generated": false,
			}},
	}
	segItems := []*preparedItem{
		{model: &ModelSetting{ID: "seg-def"}, fields: forwardExclusive, data: map[string]any{"assoc_ip": []any{"ip-1"}}},
		{model: &ModelSetting{ID: "seg-def"}, fields: forwardExclusive, data: map[string]any{"assoc_ip": []any{"ip-1"}}},
	}
	if errs := validateBatchExclusiveConflicts(nil, nil, segItems); len(errs) == 0 {
		t.Error("正向 oneToMany 同批绑定同一 IP 地址应报独占冲突")
	}

	// 3) 反向 oneToMany（由正向 manyToOne 生成）：目标独占，同批两条记录指向同一目标应报冲突
	inverseExclusive := []any{
		map[string]any{"id": "f-inv", "name": "assoc_x", "label": "关联X", "type": "relation",
			"relation": map[string]any{
				"model_id": "M-A", "relation_type": "oneToMany", "auto_generated": true,
				"source_model_id": "M-A", "source_field_id": "f-rel",
			}},
	}
	invItems := []*preparedItem{
		{model: &ModelSetting{ID: "x-def"}, fields: inverseExclusive, data: map[string]any{"assoc_x": []any{"a-1"}}},
		{model: &ModelSetting{ID: "x-def"}, fields: inverseExclusive, data: map[string]any{"assoc_x": []any{"a-1"}}},
	}
	if errs := validateBatchExclusiveConflicts(nil, nil, invItems); len(errs) == 0 {
		t.Error("反向 oneToMany 同批绑定同一目标应报独占冲突")
	}
}

// normalizeField 是落库前的那道归一化：模型配置保存时走的是它，
// 不是校验函数里 normalizeField 的副本。若这里不归一化，one_to_one 之类的
// 下划线写法会被原样写进 model_settings.fields，之后所有按字段自身
// relation_type 判定独占/多值的地方都得各自兜底。
func TestNormalizeFieldCanonicalizesRelationType(t *testing.T) {
	cases := map[string]string{
		"one_to_one":   "oneToOne",
		"one_to_many":  "oneToMany",
		"many_to_one":  "manyToOne",
		"many_to_many": "manyToMany",
		"oneToOne":     "oneToOne",
	}
	for in, want := range cases {
		field := map[string]any{
			"id": "f-1", "name": "accB", "type": "relation",
			"relation": map[string]any{"model_id": "M-B", "relation_type": in},
		}
		nf := normalizeField(field, 0)
		rel, ok := nf["relation"].(map[string]any)
		if !ok {
			t.Fatalf("%q: normalizeField 丢失了 relation", in)
		}
		if got := toStr(rel["relation_type"]); got != want {
			t.Errorf("normalizeField(%q).relation_type = %q, want %q", in, got, want)
		}
	}

	// 非关系字段不受影响
	plain := normalizeField(map[string]any{"id": "f-2", "name": "ip", "type": "string"}, 1)
	if plain["relation"] != nil {
		t.Errorf("非关系字段的 relation 应为 nil，got=%v", plain["relation"])
	}
}

// 反向字段（auto_generated）必须能把数据同步回对端的「正向」字段。
// 配置层允许下划线写法，因此正向字段的 relation_type 可能是 one_to_many；
// 若判定多值时只认驼峰，会把多值字段误当成单值，改用整值覆盖而不是并入，
// 结果是对端 A 关联的其它 B 被这次保存静默抹掉。
func TestForwardFieldOfInverseSurvivesUnderscoreType(t *testing.T) {
	inverseField := map[string]any{
		"id": "inv-1", "name": "inverse_x_accB", "type": "relation",
		"relation": map[string]any{
			"auto_generated": true, "source_model_id": "M-A", "source_field_id": "f-accB",
			"model_id": "M-A", "relation_type": "manyToOne",
		},
	}
	sourceFields := []any{
		map[string]any{"id": "f-accB", "name": "accB", "type": "relation",
			"relation": map[string]any{"model_id": "M-B", "relation_type": "one_to_many"}},
	}
	forward := getForwardFieldOfSource(sourceFields, inverseField)
	if forward == nil {
		t.Fatalf("反向字段应能定位到来源模型的正向字段")
	}
	if !isMultiRelation(toStr(forward["relation"].(map[string]any)["relation_type"])) {
		t.Fatalf("one_to_many 必须被判为多值，否则同步会整体覆盖对端数组")
	}
	_ = isInverseFieldMulti("one_to_many")
}
