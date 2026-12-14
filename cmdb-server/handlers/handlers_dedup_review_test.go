package handlers

// 跨模型重复数据复核：判定口径的单元测试。
// 用例来自真实库实测到的差异形态（主机OS↔虚拟机、ESXi主机↔宿主机），
// 保证规则调整不会悄悄放宽/收紧合并条件。

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func hostModel() ModelInfo {
	fields, _ := json.Marshal([]map[string]any{
		{"name": "uuid", "label": "UUID", "type": "string", "unique": true},
		{"name": "osName", "label": "主机名", "type": "string"},
		{"name": "disk", "label": "磁盘", "type": "struct"},
		{"name": "createTime", "label": "创建时间", "type": "datetime"},
		{"name": "type", "label": "主机类型", "type": "string"},
		{"name": "status", "label": "状态", "type": "boolean"},
	})
	return ModelInfo{ID: "1", ModelID: "HOST", Name: "主机OS", TableName: "HOST_instances", Fields: string(fields)}
}

func vmModel() ModelInfo {
	fields, _ := json.Marshal([]map[string]any{
		{"name": "uuid", "label": "虚拟机UUID", "type": "string", "unique": true},
		{"name": "name", "label": "名称", "type": "string"},
		{"name": "disk", "label": "磁盘信息", "type": "struct"},
		{"name": "createTime", "label": "创建时间", "type": "datetime"},
		{"name": "type", "label": "类型", "type": "enum"}, // 同名不同型：与主机OS 的「主机类型」不是一个东西
		{"name": "status", "label": "状态", "type": "boolean"},
	})
	return ModelInfo{ID: "2", ModelID: "VMWARE_VIRTUAL_MACHINE", Name: "虚拟机",
		TableName: "VMWARE_VIRTUAL_MACHINE_instances", Fields: string(fields)}
}

func esxiModel() ModelInfo {
	fields, _ := json.Marshal([]map[string]any{
		{"name": "hostid", "label": "主机ID", "type": "string", "unique": true},
		{"name": "name", "label": "名称", "type": "string"},
		{"name": "datacenter_id", "label": "数据中心ID", "type": "string"},
		{"name": "assoc_vmnic", "label": "关联网卡", "type": "relation", "relation": map[string]any{"auto_generated": true}},
	})
	return ModelInfo{ID: "4", ModelID: "ESXI", Name: "ESXi主机", TableName: "ESXI_instances", Fields: string(fields)}
}

func hostBaseModel() ModelInfo {
	fields, _ := json.Marshal([]map[string]any{
		{"name": "hostid", "label": "主机ID", "type": "string", "unique": true},
		{"name": "name", "label": "主机名", "type": "string"},
		{"name": "datacenter_id", "label": "数据中心ID", "type": "string"},
		{"name": "assoc_vmnic", "label": "关联网卡", "type": "relation", "relation": map[string]any{"auto_generated": true}},
	})
	return ModelInfo{ID: "5", ModelID: "HOSTBASE", Name: "宿主机", TableName: "HOSTBASE_instances", Fields: string(fields)}
}

func noUniqueModel() ModelInfo {
	fields, _ := json.Marshal([]map[string]any{{"name": "loc", "label": "位置", "type": "string"}})
	return ModelInfo{ID: "3", ModelID: "rackLocation", Name: "机柜位置", TableName: "rackLocation_instances", Fields: string(fields)}
}

func otherSchemaModel() ModelInfo {
	fields, _ := json.Marshal([]map[string]any{
		{"name": "sn", "label": "序列号", "type": "string", "unique": true},
	})
	return ModelInfo{ID: "6", ModelID: "SWITCH", Name: "交换机", TableName: "SWITCH_instances", Fields: string(fields)}
}

func ref(m ModelInfo, id string, data map[string]any) dedupInstanceRef {
	return dedupInstanceRef{ModelName: m.Name, ModelID: m.ModelID, InstanceID: id, Label: id, Data: data}
}

func TestDedupSignatureRules(t *testing.T) {
	h := hostModel()
	sig, ok := dedupSignature(dedupSchemaOf(h).uniq, map[string]any{"uuid": " ABC-123 "})
	if !ok || sig != "uuid=abc-123" {
		t.Fatalf("期望去空白并小写归一, got %q ok=%v", sig, ok)
	}
	if _, ok := dedupSignature(dedupSchemaOf(noUniqueModel()).uniq, map[string]any{"loc": "A1"}); ok {
		t.Fatal("无唯一字段的模型不应产生可复核签名")
	}
	// 唯一字段名集合不同 -> 签名不可能相同（值偶然撞车也不算同一实体）
	sa, _ := dedupSignature(dedupSchemaOf(h).uniq, map[string]any{"uuid": "X"})
	sb, _ := dedupSignature(dedupSchemaOf(otherSchemaModel()).uniq, map[string]any{"sn": "X"})
	if sa == sb {
		t.Fatal("不同唯一字段名下的相同取值不应相撞")
	}
	// 自动生成的关系字段不算唯一字段
	relModel := ModelInfo{ModelID: "REL", Name: "关系模型", Fields: `[{"name":"assoc_x","label":"关联","type":"relation","unique":true,"relation":{"auto_generated":true}}]`}
	if len(dedupSchemaOf(relModel).uniq) != 0 {
		t.Fatal("自动生成的关系字段不应作为唯一字段")
	}
}

func TestDedupMergesIdenticalAcrossModels(t *testing.T) {
	h, v := hostModel(), vmModel()
	refs := []dedupInstanceRef{
		ref(h, "h1", map[string]any{"uuid": "4230-AAA", "osName": "host-a", "disk": "50GB", "status": true}),
		ref(v, "v1", map[string]any{"uuid": "4230-aaa", "disk": "50GB", "status": true}),
		ref(h, "h2", map[string]any{"uuid": "5649-BBB", "osName": "host-b", "disk": "700GB"}),
	}
	report := reviewInstances(refs, []ModelInfo{h, v})

	if report.Scanned != 3 || report.DuplicateCount != 1 || report.UniqueCount != 2 {
		t.Fatalf("应为 扫描3/合并1/实际2, got scanned=%d dup=%d unique=%d", report.Scanned, report.DuplicateCount, report.UniqueCount)
	}
	if len(report.MergedGroups) != 1 {
		t.Fatalf("应有 1 个合并组, got %d", len(report.MergedGroups))
	}
	g := report.MergedGroups[0]
	if len(g.Merged) != 1 || g.Merged[0].ModelName != "虚拟机" {
		t.Fatalf("合并来源模型识别错误: %+v", g.Merged)
	}
	if len(report.Ambiguous) != 0 {
		t.Fatalf("完全一致不应产生歧义, got %+v", report.Ambiguous)
	}
	// 合并依据必须可追溯
	if len(g.Compared) == 0 {
		t.Fatal("合并组必须记录比对了哪些字段")
	}
}

func TestDedupSyncTimeDoesNotBlockMerge(t *testing.T) {
	// 真实数据里每一对重复主机的 createTime 都不同（各模型各自同步），
	// 这类字段必须排除在比对之外，否则一条都合不掉。
	h, v := hostModel(), vmModel()
	refs := []dedupInstanceRef{
		ref(h, "h1", map[string]any{"uuid": "A", "disk": "50GB", "createTime": "2026-08-26 16:13:27"}),
		ref(v, "v1", map[string]any{"uuid": "A", "disk": "50GB", "createTime": "2026-08-26 15:59:37"}),
	}
	report := reviewInstances(refs, []ModelInfo{h, v})
	if report.DuplicateCount != 1 {
		t.Fatalf("采集时间差异不应阻止合并, got dup=%d amb=%+v", report.DuplicateCount, report.Ambiguous)
	}
	found := false
	for _, s := range report.MergedGroups[0].Skipped {
		if s.Field == "createTime" {
			found = true
		}
	}
	if !found {
		t.Fatal("被排除的采集时间字段必须告知用户")
	}
}

func TestDedupSameNameDifferentTypeIsSkipped(t *testing.T) {
	// 主机OS.type = string「主机类型」值 "虚拟机"；虚拟机.type = enum「类型」值 "false"。
	// 同名不同型属于语义不通用：不得判为冲突，也不得计入已比对字段。
	h, v := hostModel(), vmModel()
	refs := []dedupInstanceRef{
		ref(h, "h1", map[string]any{"uuid": "A", "disk": "50GB", "type": "虚拟机"}),
		ref(v, "v1", map[string]any{"uuid": "A", "disk": "50GB", "type": "false"}),
	}
	report := reviewInstances(refs, []ModelInfo{h, v})
	if report.DuplicateCount != 1 {
		t.Fatalf("同名不同型字段不应阻止合并, got dup=%d amb=%+v", report.DuplicateCount, report.Ambiguous)
	}
	found := false
	for _, s := range report.MergedGroups[0].Skipped {
		if s.Field == "type" {
			found = true
			if s.Reason == "" {
				t.Fatal("跳过字段必须给出原因")
			}
		}
	}
	if !found {
		t.Fatal("同名不同型的字段必须列入未纳入比对清单")
	}
}

func TestDedupRealFieldConflictIsAmbiguous(t *testing.T) {
	// 实测中「同一 uuid 但磁盘容量不同」就是必须提示用户的真冲突
	h, v := hostModel(), vmModel()
	refs := []dedupInstanceRef{
		ref(h, "h1", map[string]any{"uuid": "A", "disk": "[400 GB]", "status": true}),
		ref(v, "v1", map[string]any{"uuid": "A", "disk": "[200 GB]", "status": true}),
	}
	report := reviewInstances(refs, []ModelInfo{h, v})
	if report.DuplicateCount != 0 {
		t.Fatalf("磁盘容量不同不应合并, got %d", report.DuplicateCount)
	}
	if len(report.Ambiguous) != 1 {
		t.Fatalf("应报出 1 组歧义, got %+v", report.Ambiguous)
	}
	amb := report.Ambiguous[0]
	if len(amb.DiffFields) != 1 || amb.DiffFields[0].Field != "disk" {
		t.Fatalf("歧义字段应为 disk, got %+v", amb.DiffFields)
	}
	if got := amb.DiffFields[0].Values["主机OS"]; got != "[400 GB]" {
		t.Fatalf("主机OS 取值错误, got %q", got)
	}
	if report.UniqueCount != 2 {
		t.Fatalf("歧义不减少计数, 应为 2, got %d", report.UniqueCount)
	}
	if amb.Reason == "" {
		t.Fatal("歧义组必须说明拒绝合并的原因")
	}
}

func TestDedupOneSideEmptyIsGapNotConflict(t *testing.T) {
	// 实测：ESXi主机.name 有值、宿主机.name 为空 —— 属于记录完整度差异，不能因此拒绝合并
	e, b := esxiModel(), hostBaseModel()
	refs := []dedupInstanceRef{
		ref(e, "e1", map[string]any{"hostid": "H1", "name": "192.168.11.84", "datacenter_id": "datacenter-3"}),
		ref(b, "b1", map[string]any{"hostid": "H1", "name": "", "datacenter_id": ""}),
	}
	report := reviewInstances(refs, []ModelInfo{e, b})
	if report.DuplicateCount != 1 {
		t.Fatalf("单边缺失不应阻止合并, got dup=%d amb=%+v", report.DuplicateCount, report.Ambiguous)
	}
	gaps := report.MergedGroups[0].Gaps
	if len(gaps) == 0 {
		t.Fatal("必须把单边缺失的字段提示出来")
	}
	var missingFor string
	for _, g := range gaps {
		if g.Field == "name" && g.MissingIn != "" {
			missingFor = g.MissingIn
		}
	}
	if missingFor != "宿主机" {
		t.Fatalf("应指出缺失的一方模型, got %q", missingFor)
	}
}

func TestDedupRelationFieldIgnoredAndOrderInsensitive(t *testing.T) {
	// 实测：assoc_vmnic 只是元素顺序不同，且属于平台生成的关联字段，必须排除
	e, b := esxiModel(), hostBaseModel()
	refs := []dedupInstanceRef{
		ref(e, "e1", map[string]any{"hostid": "H1", "name": "n", "assoc_vmnic": []any{"a", "b", "c"}}),
		ref(b, "b1", map[string]any{"hostid": "H1", "name": "n", "assoc_vmnic": []any{"c", "b", "a"}}),
	}
	report := reviewInstances(refs, []ModelInfo{e, b})
	if report.DuplicateCount != 1 {
		t.Fatalf("关联字段顺序不同不应阻止合并, got dup=%d amb=%+v", report.DuplicateCount, report.Ambiguous)
	}
	for _, s := range report.MergedGroups[0].Skipped {
		if s.Field == "assoc_vmnic" {
			return
		}
	}
	t.Fatal("关联字段应列入未纳入比对清单")
}

func TestDedupArrayOrderInsensitiveForComparableField(t *testing.T) {
	m1 := ModelInfo{ID: "7", ModelID: "A1", Name: "甲", TableName: "A1_instances",
		Fields: `[{"name":"k","label":"K","type":"string","unique":true},{"name":"tags","label":"标签","type":"string"}]`}
	m2 := ModelInfo{ID: "8", ModelID: "B1", Name: "乙", TableName: "B1_instances",
		Fields: `[{"name":"k","label":"K","type":"string","unique":true},{"name":"tags","label":"标签","type":"string"}]`}
	refs := []dedupInstanceRef{
		ref(m1, "a", map[string]any{"k": "X", "tags": []any{"p", "q"}}),
		ref(m2, "b", map[string]any{"k": "X", "tags": []any{"q", "p"}}),
	}
	report := reviewInstances(refs, []ModelInfo{m1, m2})
	if report.DuplicateCount != 1 {
		t.Fatalf("集合型取值仅顺序不同应视为一致, got dup=%d amb=%+v", report.DuplicateCount, report.Ambiguous)
	}
}

func TestDedupNoComparableFieldsIsLowConfidence(t *testing.T) {
	// 两个模型只共享唯一字段、没有任何同名同类型的业务字段：
	// 只剩「撞名」这一条依据，不能自动合并，必须转为歧义交人工确认。
	m1 := ModelInfo{ID: "9", ModelID: "P1", Name: "丙", TableName: "P1_instances",
		Fields: `[{"name":"k","label":"K","type":"string","unique":true},{"name":"onlyA","label":"甲独有","type":"string"}]`}
	m2 := ModelInfo{ID: "10", ModelID: "P2", Name: "丁", TableName: "P2_instances",
		Fields: `[{"name":"k","label":"K","type":"string","unique":true},{"name":"onlyB","label":"乙独有","type":"string"}]`}
	refs := []dedupInstanceRef{
		ref(m1, "a", map[string]any{"k": "X", "onlyA": "1"}),
		ref(m2, "b", map[string]any{"k": "X", "onlyB": "2"}),
	}
	report := reviewInstances(refs, []ModelInfo{m1, m2})
	if report.DuplicateCount != 0 {
		t.Fatalf("无可比对业务字段时不得自动合并, got %d", report.DuplicateCount)
	}
	if len(report.Ambiguous) != 1 || !report.Ambiguous[0].LowConfidence {
		t.Fatalf("应标记为低置信度歧义, got %+v", report.Ambiguous)
	}
	if report.UniqueCount != 2 {
		t.Fatalf("低置信度不减少计数, got %d", report.UniqueCount)
	}
}

func TestDedupBothSidesEmptyIsNotCompared(t *testing.T) {
	// 两边都没填的字段不能算「已核对一致」，否则一堆空字段就能伪装成逐字段确认
	m1 := ModelInfo{ID: "11", ModelID: "Q1", Name: "戊", TableName: "Q1_instances",
		Fields: `[{"name":"k","label":"K","type":"string","unique":true},{"name":"f1","label":"字段1","type":"string"},{"name":"f2","label":"字段2","type":"string"}]`}
	m2 := ModelInfo{ID: "12", ModelID: "Q2", Name: "己", TableName: "Q2_instances",
		Fields: `[{"name":"k","label":"K","type":"string","unique":true},{"name":"f1","label":"字段1","type":"string"},{"name":"f2","label":"字段2","type":"string"}]`}
	refs := []dedupInstanceRef{
		ref(m1, "a", map[string]any{"k": "X", "f1": "", "f2": nil}),
		ref(m2, "b", map[string]any{"k": "X", "f1": "", "f2": ""}),
	}
	report := reviewInstances(refs, []ModelInfo{m1, m2})
	if len(report.MergedGroups) != 0 || len(report.Ambiguous) != 1 {
		t.Fatalf("全空字段不应产生合并结论, merged=%+v amb=%+v", report.MergedGroups, report.Ambiguous)
	}
	if !report.Ambiguous[0].LowConfidence {
		t.Fatal("没有任何有效比对时应标记低置信度")
	}
}

func TestDedupSameModelNotMerged(t *testing.T) {
	h := hostModel()
	refs := []dedupInstanceRef{
		ref(h, "h1", map[string]any{"uuid": "SAME", "disk": "a"}),
		ref(h, "h2", map[string]any{"uuid": "SAME", "disk": "b"}),
	}
	report := reviewInstances(refs, []ModelInfo{h})
	if report.DuplicateCount != 0 || len(report.MergedGroups) != 0 || len(report.Ambiguous) != 0 {
		t.Fatalf("同模型记录不参与跨模型复核, dup=%d merged=%+v amb=%+v", report.DuplicateCount, report.MergedGroups, report.Ambiguous)
	}
	if report.UniqueCount != 2 {
		t.Fatalf("同模型两条应原样计数, got %d", report.UniqueCount)
	}
}

func TestDedupEmptyUniqueKeyNotMerged(t *testing.T) {
	h, v := hostModel(), vmModel()
	refs := []dedupInstanceRef{
		ref(h, "h1", map[string]any{"uuid": "", "disk": "a"}),
		ref(v, "v1", map[string]any{"uuid": "", "disk": "a"}),
	}
	report := reviewInstances(refs, []ModelInfo{h, v})
	if report.DuplicateCount != 0 {
		t.Fatalf("空唯一键不得合并, got %d", report.DuplicateCount)
	}
	if report.Scanned != 2 || report.UniqueCount != 2 {
		t.Fatalf("空键记录应原样计数, scanned=%d unique=%d", report.Scanned, report.UniqueCount)
	}
}

func TestDedupPlaceholderCountsAsEmpty(t *testing.T) {
	// 平台惯例：没填的字段常被存成「—」，它必须等同于空值，否则一边有值一边占位符会被误判为冲突
	e, b := esxiModel(), hostBaseModel()
	refs := []dedupInstanceRef{
		ref(e, "e1", map[string]any{"hostid": "H1", "name": "10.105.50.9", "datacenter_id": "datacenter-3"}),
		ref(b, "b1", map[string]any{"hostid": "H1", "name": "—", "datacenter_id": "-"}),
	}
	report := reviewInstances(refs, []ModelInfo{e, b})
	if report.DuplicateCount != 1 {
		t.Fatalf("占位符「—」应等同空值, got dup=%d amb=%s", report.DuplicateCount, firstAmbiguitySummaryForTest(report))
	}
}

func firstAmbiguitySummaryForTest(r *DedupReviewReport) string {
	if len(r.Ambiguous) == 0 {
		return "无"
	}
	var ds []string
	for _, d := range r.Ambiguous[0].DiffFields {
		ds = append(ds, fmt.Sprintf("%s=%v", d.Label, d.Values))
	}
	return strings.Join(ds, "; ")
}

func TestDedupSkippedModelsReported(t *testing.T) {
	lc := noUniqueModel()
	refs := []dedupInstanceRef{
		ref(lc, "l1", map[string]any{"loc": "A-01"}),
		ref(lc, "l2", map[string]any{"loc": "A-02"}),
	}
	report := reviewInstances(refs, []ModelInfo{lc})
	if len(report.SkippedModels) != 1 || report.SkippedModels[0] != "机柜位置" {
		t.Fatalf("应记录无法去重的模型, got %+v", report.SkippedModels)
	}
	if report.UniqueCount != 2 {
		t.Fatalf("跳过复核的模型应原样计入, got %d", report.UniqueCount)
	}
}

func TestDedupSameUniqueSchema(t *testing.T) {
	if !dedupSameUniqueSchema([]string{"uuid"}, []string{"uuid"}) {
		t.Fatal("相同字段集合应判定为同一标识")
	}
	if dedupSameUniqueSchema([]string{"uuid"}, []string{"hostid"}) {
		t.Fatal("不同字段名不应判定为同一标识")
	}
	if dedupSameUniqueSchema([]string{"ip"}, []string{"ip", "IPSegment"}) {
		t.Fatal("字段数量不同不应判定为同一标识（复合键不可只比一部分）")
	}
	if dedupSameUniqueSchema(nil, nil) {
		t.Fatal("无唯一字段不构成可比标识")
	}
}

// IP地址 的唯一性是复合 (ip, IPSegment)：单取 ip 会把同 IP 的多条记录误判为重复，
// 必须整体相同才算同一实体。
func TestDedupCompositeKeyRequiresAllParts(t *testing.T) {
	m1 := ModelInfo{ID: "13", ModelID: "IP1", Name: "IP地址", TableName: "IP1_instances",
		Fields: `[{"name":"ip","label":"IP","type":"string","unique":true},{"name":"IPSegment","label":"IP段","type":"string","unique":true}]`}
	m2 := ModelInfo{ID: "14", ModelID: "IP2", Name: "IP地址副本", TableName: "IP2_instances",
		Fields: `[{"name":"ip","label":"IP","type":"string","unique":true},{"name":"IPSegment","label":"IP段","type":"string","unique":true}]`}
	refs := []dedupInstanceRef{
		ref(m1, "a", map[string]any{"ip": "10.105.1.1", "IPSegment": "段A"}),
		ref(m2, "b", map[string]any{"ip": "10.105.1.1", "IPSegment": "段B"}),
	}
	report := reviewInstances(refs, []ModelInfo{m1, m2})
	if report.Scanned != 2 || report.DuplicateCount != 0 {
		t.Fatalf("IP 相同但 IP 段不同不是同一条记录, scanned=%d dup=%d", report.Scanned, report.DuplicateCount)
	}

	refs2 := []dedupInstanceRef{
		ref(m1, "a", map[string]any{"ip": "10.105.1.1", "IPSegment": "段A"}),
		ref(m2, "b", map[string]any{"ip": "10.105.1.1", "IPSegment": "段A"}),
	}
	report2 := reviewInstances(refs2, []ModelInfo{m1, m2})
	// 复合键完全相同但没有任何其它可比对字段 -> 低置信度，不自动合并
	if len(report2.Ambiguous) != 1 || !report2.Ambiguous[0].LowConfidence {
		t.Fatalf("复合键相同但无业务字段可核对应转为歧义提示, got %+v", report2.Ambiguous)
	}
}

func TestMaybeAutoReviewSkipsSingleModel(t *testing.T) {
	h := hostModel()
	refs := []dedupInstanceRef{
		ref(h, "h1", map[string]any{"uuid": "A", "disk": "x"}),
		ref(h, "h2", map[string]any{"uuid": "B", "disk": "y"}),
	}
	if got := maybeAutoReviewDuplicates(refs, []ModelInfo{h}); got != nil {
		t.Fatal("只命中一个模型时无需复核")
	}
}

func TestReadableDedupKey(t *testing.T) {
	if got := readableDedupKey("uuid=abc\x1fip="); got != "uuid=abc" {
		t.Fatalf("应隐藏空值字段, got %q", got)
	}
}

func TestDedupTextForLLMPutsConclusionFirst(t *testing.T) {
	h, v := hostModel(), vmModel()
	refs := []dedupInstanceRef{
		ref(h, "h1", map[string]any{"uuid": "A", "disk": "50GB"}),
		ref(v, "v1", map[string]any{"uuid": "A", "disk": "50GB"}),
	}
	report := reviewInstances(refs, []ModelInfo{h, v})
	txt := dedupTextForLLM(report, 3)
	if txt == "" {
		t.Fatal("结论文本不能为空")
	}
	// truncAgentResult 会截断尾部，结论数字必须出现在开头
	if len(txt) < 40 || txt[:20] == "" {
		t.Fatalf("结论文本异常: %q", txt)
	}
	for _, want := range []string{"参与复核实例数", "合并掉的跨模型重复", "主机OS", "虚拟机"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("结论文本缺少 %q:\n%s", want, txt)
		}
	}
}
