package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestExtractSourceInstanceIDKeys(t *testing.T) {
	valid := "81c6ac76-1a2b-4c5d-8e9f-0a1b2c3d4e5f"
	cases := []struct {
		name string
		data map[string]any
		want string
	}{
		{"__instance_id", map[string]any{"__instance_id": valid}, valid},
		{"instance_id 大小写归一", map[string]any{"instance_id": strings.ToUpper(valid)}, valid},
		{"实例ID 去空白", map[string]any{"实例ID": " " + valid + " "}, valid},
		{"实例id", map[string]any{"实例id": valid}, valid},
		{"非法 UUID 忽略", map[string]any{"__instance_id": "not-a-uuid"}, ""},
		{"空值跳到下一个键", map[string]any{"__instance_id": "", "instance_id": valid}, valid},
		{"缺键", map[string]any{"name": "x"}, ""},
	}
	for _, c := range cases {
		if got := extractSourceInstanceID(c.data); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestRelationDependencyOrderBasic(t *testing.T) {
	relField := func(target string) json.RawMessage {
		b, _ := json.Marshal([]any{
			map[string]any{"name": "ref", "type": "relation", "relation": map[string]any{"model_id": target}},
		})
		return b
	}
	plainFields, _ := json.Marshal([]any{map[string]any{"name": "code", "type": "string"}})
	// 机柜(0) 依赖 物理资产(1)；被依赖方应排在前面
	models := []*ModelSetting{
		{ID: "m-rack", ModelID: "rack", Fields: relField("asset")},
		{ID: "m-asset", ModelID: "asset", Fields: plainFields},
		{ID: "m-iso", ModelID: "iso", Fields: plainFields},
	}
	order := relationDependencyOrder(models)
	if len(order) != 3 {
		t.Fatalf("order len = %d, order=%v", len(order), order)
	}
	pos := map[int]int{}
	for p, i := range order {
		pos[i] = p
	}
	if pos[1] > pos[0] {
		t.Errorf("依赖顺序不正确: order=%v", order)
	}
	// 自关联不应造成死循环
	self := []*ModelSetting{{ID: "m1", Fields: relField("m1")}}
	if o := relationDependencyOrder(self); len(o) != 1 || o[0] != 0 {
		t.Errorf("自关联: %v", o)
	}
	// 环形依赖也要全部输出
	a := map[string]any{"name": "r", "type": "relation", "relation": map[string]any{"model_id": "b"}}
	b := map[string]any{"name": "r", "type": "relation", "relation": map[string]any{"model_id": "a"}}
	fa, _ := json.Marshal([]any{a})
	fb, _ := json.Marshal([]any{b})
	cyc := []*ModelSetting{{ID: "m1", ModelID: "a", Fields: fa}, {ID: "m2", ModelID: "b", Fields: fb}}
	if o := relationDependencyOrder(cyc); len(o) != 2 {
		t.Errorf("环形依赖: %v", o)
	}
}

func TestImportPlanClaimIDNoTxPaths(t *testing.T) {
	p := newImportPlan(true)
	valid := "81c6ac76-1a2b-4c5d-8e9f-0a1b2c3d4e5f"
	// 非法 / 为空的 sourceID 在触库前返回 false
	if p.claimID(context.Background(), nil, "t1", "nope") {
		t.Error("invalid uuid should not be claimed")
	}
	if p.claimID(context.Background(), nil, "t1", "") {
		t.Error("empty source id should not be claimed")
	}
	// 本次导入内已占用 -> 拒绝，且不触库
	p.usedIDs["t1\x00"+valid] = "other-row"
	if p.claimID(context.Background(), nil, "t1", valid) {
		t.Error("duplicated id in same import should be rejected")
	}
	// nil plan 防御
	var nilPlan *instanceImportPlan
	if nilPlan.claimID(context.Background(), nil, "t1", valid) {
		t.Error("nil plan should not claim")
	}
}

func dumpUsedIDs(p *instanceImportPlan) string {
	var sb strings.Builder
	for k := range p.usedIDs {
		sb.WriteString(k)
		sb.WriteString(";")
	}
	return sb.String()
}

func TestImportPlanCheckpointRestore(t *testing.T) {
	p := newImportPlan(true)
	p.usedIDs["t\x00a"] = "1"
	p.pendings = []*pendingRelation{{}}
	p.checkpoint()
	p.usedIDs["t\x00b"] = "2"
	p.pendings = append(p.pendings, &pendingRelation{})
	p.restore()
	if len(p.usedIDs) != 1 {
		t.Errorf("usedIDs not rolled back: %v", dumpUsedIDs(p))
	}
	if len(p.pendings) != 0 {
		t.Errorf("pendings should be cleared on restore: %d", len(p.pendings))
	}
}

func TestLookupAnchorBySourceIDAndDisplay(t *testing.T) {
	p := newImportPlan(true)
	id := "81c6ac76-1a2b-4c5d-8e9f-0a1b2c3d4e5f"
	src := "11111111-2222-3333-4444-555555555555"
	p.anchors.bySourceID[src] = anchorRef{table: "t1", id: id}
	p.anchors.byDisplay["t1"] = map[string]string{"SRV-1": id}
	if got, ok := p.lookupAnchor("t1", "name", strings.ToUpper(src)); !ok || got != id {
		t.Errorf("by source id: %v %v", got, ok)
	}
	if got, ok := p.lookupAnchor("t1", "name", "SRV-1"); !ok || got != id {
		t.Errorf("by display: %v %v", got, ok)
	}
	if _, ok := p.lookupAnchor("t2", "name", src); ok {
		t.Error("cross-table source id must not hit")
	}
}
