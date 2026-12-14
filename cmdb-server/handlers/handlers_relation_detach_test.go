package handlers

import (
	"encoding/json"
	"strings"
	"testing"
)

func decodeFields(t *testing.T, raw string) []any {
	t.Helper()
	var fields []any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatalf("字段定义解析失败: %v", err)
	}
	return fields
}

func forwardRelationField() map[string]any {
	return map[string]any{
		"id":   "rel-1",
		"name": "assoc_host",
		"type": "relation",
		"relation": map[string]any{
			"model_id":       "b-uuid",
			"relation_type":  "oneToMany",
			"auto_generated": false,
		},
	}
}

func inverseRelationField(modelID, fieldID, fieldName string) map[string]any {
	return map[string]any{
		"id":   "inverse-rel-1",
		"name": "inverse_abcd1234_assoc_host",
		"type": "relation",
		"relation": map[string]any{
			"model_id":          modelID,
			"auto_generated":    true,
			"source_model_id":   modelID,
			"source_field_id":   fieldID,
			"source_field_name": fieldName,
		},
	}
}

// B 侧删除反向字段时，必须能靠 id 或字段名找回 A 侧的正向字段。
// 历史数据里有大量反向字段没有记录 source_field_id，只记了 source_field_name。
func TestFindSourceFieldOfInverse(t *testing.T) {
	renamed := forwardRelationField()
	renamed["name"] = "assoc_host_new"

	if f := findSourceFieldOfInverse([]any{renamed}, "rel-1", "assoc_host"); f == nil {
		t.Fatal("按 source_field_id 应能匹配到已改名的正向字段")
	}
	if f := findSourceFieldOfInverse([]any{renamed}, "", "assoc_host_new"); f == nil {
		t.Fatal("没有 source_field_id 时应按字段名兜底匹配")
	}
	if f := findSourceFieldOfInverse([]any{renamed}, "rel-1", ""); f == nil {
		t.Fatal("按 id 命中时不应受字段名影响")
	}
	if f := findSourceFieldOfInverse([]any{renamed}, "rel-x", "assoc_y"); f != nil {
		t.Fatal("id 与名称都不匹配时不应误认")
	}
	// 反向字段自身不能被当成源正向字段
	auto := inverseRelationField("a-uuid", "rel-1", "assoc_host")
	if f := findSourceFieldOfInverse([]any{auto}, "", "inverse_abcd1234_assoc_host"); f != nil {
		t.Fatal("auto_generated 字段不能作为正向字段")
	}
}

// source_model_id 历史上既可能是模型主键，也可能是业务 model_id，匹配必须双键兼容，
// 否则「A 已删除、B 还留着反向字段」这类脏数据永远识别不出来。
func TestInverseBelongsToSourceFieldDualKeys(t *testing.T) {
	keys := []string{"a-uuid", "physical_server"}

	if !inverseBelongsToSourceField(inverseRelationField("a-uuid", "rel-1", "assoc_host"), keys, "rel-1", "assoc_host") {
		t.Fatal("按主键 uuid 归属失败")
	}
	if !inverseBelongsToSourceField(inverseRelationField("physical_server", "rel-1", "assoc_host"), keys, "rel-1", "assoc_host") {
		t.Fatal("按业务 model_id 归属失败")
	}
	// 只记了名字的老数据
	legacy := inverseRelationField("a-uuid", "", "assoc_host")
	if !inverseBelongsToSourceField(legacy, keys, "rel-1", "assoc_host") {
		t.Fatal("缺少 source_field_id 时应按 source_field_name 兜底")
	}
	// 记录了 source_field_id 但对不上：即使名字相同也不能误删别的字段
	other := inverseRelationField("a-uuid", "rel-2", "assoc_host")
	if inverseBelongsToSourceField(other, keys, "rel-1", "assoc_host") {
		t.Fatal("source_field_id 不一致时不应误判为同一关系")
	}
	// 不是这个模型的字段
	if inverseBelongsToSourceField(inverseRelationField("z-uuid", "rel-1", "assoc_host"), keys, "rel-1", "assoc_host") {
		t.Fatal("源模型不匹配时不应命中")
	}
	// 正向字段本身不是反向字段
	if inverseBelongsToSourceField(forwardRelationField(), keys, "rel-1", "assoc_host") {
		t.Fatal("非 auto_generated 字段不应被当成反向字段")
	}
}

func TestFindRelationFieldByKey(t *testing.T) {
	fields := decodeFields(t, `[{"id":"f1","name":"assoc_host","type":"relation"},{"id":"f2","name":"ip","type":"string"}]`)
	if f := findRelationFieldByKey(fields, "f2"); f == nil || toStr(f["name"]) != "ip" {
		t.Fatal("应按字段 id 命中")
	}
	if f := findRelationFieldByKey(fields, "assoc_host"); f == nil || toStr(f["id"]) != "f1" {
		t.Fatal("应按字段名兜底命中")
	}
	if f := findRelationFieldByKey(fields, ""); f != nil {
		t.Fatal("空 key 不应命中任何字段")
	}
}

// 删除字段时要按 id 与名字同时剔除，并生成合法的 JSON 数组（模型至少还有系统字段，
// 但即使全删完也必须是 [] 而不是 null，否则前端读取 fields 会崩）。
func TestDetachModelEditNextFields(t *testing.T) {
	row := &modelFieldRow{
		rowID:   "b-uuid",
		modelID: "vm",
		name:    "云主机",
		fields: decodeFields(t, `[
			{"id":"inverse-rel-1","name":"inverse_abcd1234_assoc_host","type":"relation"},
			{"id":"f2","name":"ip","type":"string"}]`),
	}
	row.fieldsRaw, _ = json.Marshal(row.fields)

	edit := newDetachModelEdit(row)
	dropped := map[string]any{
		"id":   "inverse-rel-1",
		"name": "inverse_abcd1234_assoc_host",
		"type": "relation",
		"relation": map[string]any{
			"auto_generated": true,
		},
	}
	edit.addTarget(dropped)
	// 同一个字段重复加入不应产生两次删除
	edit.addTarget(dropped)

	if len(edit.targets) != 1 {
		t.Fatalf("同一字段应只记录一次, got %d", len(edit.targets))
	}
	names := edit.removedNames()
	if strings.Join(names, ",") != "inverse_abcd1234_assoc_host" {
		t.Fatalf("removedNames = %v", names)
	}

	var left []map[string]any
	if err := json.Unmarshal(edit.nextFieldsJSON(), &left); err != nil {
		t.Fatalf("nextFieldsJSON 不是合法 JSON: %v", err)
	}
	if len(left) != 1 || left[0]["name"] != "ip" {
		t.Fatalf("删除后剩余字段异常: %+v", left)
	}
}

// 空值判断必须覆盖单值（字符串）与多值（数组）两种关联形态，
// 空串/空数组要算「无数据」，否则会误拦截删除。
func TestRelationDataCountSQL(t *testing.T) {
	sqlStr := relationDataCountSQL(`"vm_instances"`)
	for _, want := range []string{
		`FROM "vm_instances"`,
		`jsonb_typeof(data -> $1) = 'array'`,
		`jsonb_array_length(data -> $1) > 0`,
		`jsonb_typeof(data -> $1) = 'string'`,
		`btrim(data ->> $1) <> ''`,
	} {
		if !strings.Contains(sqlStr, want) {
			t.Fatalf("统计 SQL 缺少 %s: %s", want, sqlStr)
		}
	}
}

func TestRelationDataClearSQLUsesPlaceholder(t *testing.T) {
	sqlStr := relationDataClearSQL(`"vm_instances"`)
	if !strings.Contains(sqlStr, `SET data = data - $1`) {
		t.Fatalf("清理 SQL 应按字段名删除 JSONB 键: %s", sqlStr)
	}
	// 不能用 `?` 操作符：与部分驱动/工具的占位符语法冲突
	if strings.Contains(sqlStr, "data ? ") {
		t.Fatalf("清理 SQL 不应使用 ? 操作符: %s", sqlStr)
	}
}

// 提示文案是用户唯一能看到「会连带删掉哪些东西」的地方，两类场景都必须给出数量。
func TestBuildDetachConfirmMessage(t *testing.T) {
	local := detachRelationTarget{
		ModelRowID: "b-uuid", ModelID: "vm", ModelName: "云主机",
		FieldID: "inverse-rel-1", FieldName: "inverse_abcd1234_assoc_host", FieldLabel: "关联 - 宿主机",
		IsAutoGen: true,
	}
	peer := detachRelationTarget{
		ModelRowID: "a-uuid", ModelID: "physical_server", ModelName: "物理服务器",
		FieldID: "rel-1", FieldName: "assoc_host", FieldLabel: "关联网卡",
	}

	alive := buildDetachConfirmMessage([]detachRelationTarget{local, peer}, local, true, true, "物理服务器", 0, 0, nil)
	if !strings.Contains(alive, "物理服务器") || !strings.Contains(alive, "正向关系字段") {
		t.Fatalf("存活关系的确认文案不完整: %s", alive)
	}

	orphan := buildDetachConfirmMessage([]detachRelationTarget{local}, local, false, true, "物理服务器", 37, 0, nil)
	if !strings.Contains(orphan, "历史遗留") || !strings.Contains(orphan, "37 条") {
		t.Fatalf("孤儿反向字段应说明历史遗留并给出待清理数据量: %s", orphan)
	}

	orphanNoData := buildDetachConfirmMessage([]detachRelationTarget{local}, local, false, true, "物理服务器", 0, 0, nil)
	if strings.Contains(orphanNoData, "条实例") {
		t.Fatalf("无数据时不应提到清理条数: %s", orphanNoData)
	}
}

// 拦截文案必须把「还指向存在实例」的数据算清楚：
// 悬空引用（对端实例已删除）在实例列表里显示为空、反向字段又只读，用户根本清不掉，
// 所以只有有效数据才拦得住删除，两类数量的来源要在文案里区分开。
func TestDanglingDataDoesNotBlockButIsAnnounced(t *testing.T) {
	local := detachRelationTarget{
		ModelRowID: "b-uuid", ModelID: "vm", ModelName: "云主机",
		FieldID: "inverse-rel-1", FieldName: "inverse_abcd1234_assoc_host", FieldLabel: "关联 - 宿主机",
		IsAutoGen: true,
	}
	peer := detachRelationTarget{
		ModelRowID: "a-uuid", ModelID: "physical_server", ModelName: "物理服务器",
		FieldID: "rel-1", FieldName: "assoc_host", FieldLabel: "关联网卡",
	}
	danglingTarget := peer
	danglingTarget.DanglingCount = 5
	danglingTarget.DataCount = 5

	msg := buildDetachConfirmMessage([]detachRelationTarget{local, peer}, local, true, true, "物理服务器", 5, 5,
		[]detachRelationTarget{danglingTarget})
	if !strings.Contains(msg, "另外发现 5 条") {
		t.Fatalf("确认文案应说明悬空引用条数: %s", msg)
	}
	if !strings.Contains(msg, "实例已被删除") {
		t.Fatalf("确认文案应解释为什么界面上看不到: %s", msg)
	}
	if !strings.Contains(msg, "正向关系字段") {
		t.Fatalf("确认文案仍需说明会删除对端字段: %s", msg)
	}
	// 没有悬空数据时不应多出一段无关说明
	plain := buildDetachConfirmMessage([]detachRelationTarget{local, peer}, local, true, true, "物理服务器", 0, 0, nil)
	if strings.Contains(plain, "另外发现") {
		t.Fatalf("无悬空数据时不应出现该说明: %s", plain)
	}
}

// 拦截提示要给出可定位的样例（模型自身的展示字段），否则用户只能对着一个数字干瞪眼。
func TestFormatDetachTargetsWithSamples(t *testing.T) {
	targets := []detachRelationTarget{{
		ModelName: "物理资产", FieldLabel: "所属机柜", FieldName: "belong_jigui",
		DataCount: 2, AliveCount: 2, Samples: []string{"备机房管理", "Pline-access2"},
	}}
	text := formatDetachTargets(targets, true)
	if !strings.Contains(text, "备机房管理") || !strings.Contains(text, "Pline-access2") {
		t.Fatalf("样例数据未出现在文案里: %s", text)
	}
	if strings.Contains(formatDetachTargets(targets, false), "备机房管理") {
		t.Fatal("不要求样例时不应展开")
	}
}

func TestRelationDataBreakdownSQL(t *testing.T) {
	sqlStr := relationDataBreakdownSQL(`"PhysicalAssets_instances"`, `"racks_instances"`)
	for _, want := range []string{
		`FROM "racks_instances" p`,
		`COUNT(*) FILTER (WHERE has_value AND alive_refs > 0)`,
		`COUNT(*) FILTER (WHERE has_value AND alive_refs = 0)`,
		`jsonb_array_elements_text(t.data -> $1)`,
		`btrim(v) <> ''`,
	} {
		if !strings.Contains(sqlStr, want) {
			t.Fatalf("拆分统计 SQL 缺少 %s: %s", want, sqlStr)
		}
	}
}

func TestRelationDataSampleSQLOrdersAndLimits(t *testing.T) {
	sqlStr := relationDataSampleSQL(`"PhysicalAssets_instances"`, `"racks_instances"`)
	for _, want := range []string{
		`COALESCE(NULLIF(btrim(t.data ->> $2), ''), t.id) AS label`,
		`WHERE has_value AND alive_refs > 0`,
		`ORDER BY label`,
		`LIMIT $3`,
	} {
		if !strings.Contains(sqlStr, want) {
			t.Fatalf("取样 SQL 缺少 %s: %s", want, sqlStr)
		}
	}
}
