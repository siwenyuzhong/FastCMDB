package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func relationField(name, relType string) map[string]any {
	return map[string]any{
		"name":     name,
		"label":    name,
		"type":     "relation",
		"relation": map[string]any{"model_id": "m-target", "relation_type": relType},
	}
}

func decodeData(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("补齐结果不是 JSON 对象: %v (%s)", err, raw)
	}
	return got
}

// 实测场景：IP 模型定义了 3 个自动生成的反向关系字段，实例 data 里只落了 2 个键
// （无线AC 从未关联过，写入路径 normalizeInstanceData 不建键）。
// with_defaults=1 必须把第 3 个键补出来，且不能改动已存在的值。
func TestFillInstanceDataDefaultsAddsMissingRelationKeys(t *testing.T) {
	fields := []any{
		map[string]any{"name": "ip", "type": "string"},
		relationField("belong_net", "manyToOne"),
		relationField("belong_ap", "oneToOne"),
		relationField("belong_ac", "oneToOne"),
	}
	raw := json.RawMessage(`{"ip":"10.105.255.37","belong_net":"738ff72d","belong_ap":""}`)

	got := decodeData(t, fillInstanceDataDefaults(raw, fields))
	if len(got) != 4 {
		t.Fatalf("补齐后键数 = %d, want 4（keys=%v）", len(got), got)
	}
	if got["belong_ac"] != "" {
		t.Errorf("缺失的单值关系字段应补成 \"\", got %#v", got["belong_ac"])
	}
	if got["belong_net"] != "738ff72d" || got["belong_ap"] != "" || got["ip"] != "10.105.255.37" {
		t.Errorf("已有值被改动: %#v", got)
	}
}

// 一对多/多对多关系真实落库形态是数组，补齐必须给 []，不能给 ""，
// 否则调用方对同一字段会一会儿拿到 list 一会儿拿到 str。
func TestFillInstanceDataDefaultsRespectsRelationCardinality(t *testing.T) {
	fields := []any{
		relationField("single", "manyToOne"),
		relationField("one2many", "oneToMany"),
		relationField("many2many", "manyToMany"),
		relationField("bare", "weird-or-missing"),
	}
	got := decodeData(t, fillInstanceDataDefaults(json.RawMessage(`{}`), fields))

	if got["single"] != "" || got["bare"] != "" {
		t.Errorf("单值关系应补 \"\": single=%#v bare=%#v", got["single"], got["bare"])
	}
	for _, name := range []string{"one2many", "many2many"} {
		arr, ok := got[name].([]any)
		if !ok || len(arr) != 0 {
			t.Errorf("多值关系 %s 应补 []，got %#v", name, got[name])
		}
	}
}

// number/float/boolean 不能补 0/false：这两个都是合法业务值，
// 补出来会让调用方分不清「没填」和「填了 0 / 选了否」，所以用 null 表示无值。
func TestFillInstanceDataDefaultsUsesNullForNumericAndBoolean(t *testing.T) {
	fields := []any{
		map[string]any{"name": "cpu", "type": "number"},
		map[string]any{"name": "rate", "type": "float"},
		map[string]any{"name": "enabled", "type": "boolean"},
		map[string]any{"name": "tags", "type": "array"},
		map[string]any{"name": "spec", "type": "struct"},
		map[string]any{"name": "extra", "type": "json"},
		map[string]any{"name": "note", "type": "text"},
		map[string]any{"name": "level", "type": "enum"},
	}
	got := decodeData(t, fillInstanceDataDefaults(json.RawMessage(`{}`), fields))

	for _, name := range []string{"cpu", "rate", "enabled"} {
		if got[name] != nil {
			t.Errorf("%s 应补 null, got %#v", name, got[name])
		}
	}
	// 键必须真实存在（上面 != nil 的判断区分不了「缺键」和「null 值」）
	if _, ok := got["enabled"]; !ok {
		t.Error("enabled 键应存在且值为 null")
	}
	if _, ok := got["tags"].([]any); !ok {
		t.Errorf("array 应补 [], got %#v", got["tags"])
	}
	if _, ok := got["spec"].([]any); !ok {
		t.Errorf("struct 应补 [], got %#v", got["spec"])
	}
	if _, ok := got["extra"].(map[string]any); !ok {
		t.Errorf("json 应补 {}, got %#v", got["extra"])
	}
	if got["note"] != "" || got["level"] != "" {
		t.Errorf("文本族应补 \"\": note=%#v level=%#v", got["note"], got["level"])
	}
}

// 补齐是「只增不改不删」：显式存的 null、空串、空数组都算已有值；
// 模型定义之外的历史残留键（比如模型重建前留下的旧 inverse_* 字段）要原样保留，
// 读侧没有资格替用户判断那是脏数据。
func TestFillInstanceDataDefaultsNeverOverridesOrDrops(t *testing.T) {
	fields := []any{
		map[string]any{"name": "a", "type": "string"},
		map[string]any{"name": "b", "type": "number"},
		map[string]any{"name": "c", "type": "array"},
	}
	raw := json.RawMessage(`{"a":null,"b":0,"c":[],"legacy_stale":"keep-me"}`)
	got := decodeData(t, fillInstanceDataDefaults(raw, fields))

	if got["a"] != nil || got["b"].(float64) != 0 || len(got["c"].([]any)) != 0 {
		t.Errorf("已有值被覆盖: %#v", got)
	}
	if got["legacy_stale"] != "keep-me" {
		t.Errorf("模型定义外的键被删除: %#v", got)
	}
}

// 一个键都不缺时原样返回入参：不做多余的序列化，避免既有输出（键序、数字格式）被无谓改动。
func TestFillInstanceDataDefaultsReturnsRawWhenNothingMissing(t *testing.T) {
	fields := []any{map[string]any{"name": "ip", "type": "string"}}
	raw := json.RawMessage(`{"ip":"1.1.1.1","extra":12345678901234567890}`)
	if got := fillInstanceDataDefaults(raw, fields); string(got) != string(raw) {
		t.Errorf("无缺失键时应原样返回, got %s", got)
	}
}

// data 列可能整条为 NULL / 空串，等价于「一个字段都没存」，应按定义补齐。
func TestFillInstanceDataDefaultsHandlesEmptyData(t *testing.T) {
	fields := []any{map[string]any{"name": "ip", "type": "string"}}
	for _, raw := range []json.RawMessage{nil, json.RawMessage(""), json.RawMessage("null")} {
		got := decodeData(t, fillInstanceDataDefaults(raw, fields))
		if got["ip"] != "" {
			t.Errorf("data=%q 时应补出 ip, got %#v", raw, got)
		}
	}
}

// 脏数据保护：data 不是对象时原样返回，不在读侧偷偷改写结构。
func TestFillInstanceDataDefaultsLeavesNonObjectAlone(t *testing.T) {
	fields := []any{map[string]any{"name": "ip", "type": "string"}}
	for _, s := range []string{`["a","b"]`, `"str"`, `123`} {
		raw := json.RawMessage(s)
		if got := fillInstanceDataDefaults(raw, fields); string(got) != s {
			t.Errorf("data=%s 应原样返回, got %s", s, got)
		}
	}
}

// 字段定义里名字为空/重复、或字段项不是对象时不能崩，也不能补出 "" 这种垃圾键。
func TestFillInstanceDataDefaultsSkipsBrokenFieldDefs(t *testing.T) {
	fields := []any{
		map[string]any{"name": "  ", "type": "string"},
		map[string]any{"type": "string"},
		"not-a-map",
		nil,
		map[string]any{"name": "ok", "type": "string"},
	}
	got := decodeData(t, fillInstanceDataDefaults(json.RawMessage(`{}`), fields))
	if len(got) != 1 {
		t.Fatalf("只应补出合法字段, got %#v", got)
	}
	if got["ok"] != "" {
		t.Errorf("ok 应补 \"\", got %#v", got["ok"])
	}
}

func TestEmptyValueForFieldDefUnknownType(t *testing.T) {
	// 未知类型兜底为 ""，与 normalizeInstanceData 的 default 分支一致
	if v := emptyValueForFieldDef(map[string]any{"name": "x"}); v != "" {
		t.Errorf("无 type 字段应补 \"\", got %#v", v)
	}
	if v := emptyValueForFieldDef(map[string]any{"name": "x", "type": "file"}); v != "" {
		t.Errorf("file 字段应补 \"\", got %#v", v)
	}
}

// with_defaults 默认必须关闭：既有调用方（前端列表、导出、MCP 工具）看到的仍是原始稀疏结构。
func TestWithDefaultsEnabled(t *testing.T) {
	// 该用例断言的是「未配置部署默认」时的行为，显式归零避免受其它用例的全局开关影响
	t.Cleanup(func() { SetInstancesWithDefaults(false) })
	SetInstancesWithDefaults(false)
	newReq := func(query string) *http.Request {
		return &http.Request{URL: &url.URL{RawQuery: query}}
	}
	on := []string{"with_defaults=1", "with_defaults=true", "with_defaults=YES", "with_defaults= on "}
	for _, q := range on {
		if !withDefaultsEnabled(newReq(q)) {
			t.Errorf("%q 应开启补齐", q)
		}
	}
	off := []string{"", "with_defaults=0", "with_defaults=false", "with_defaults=no", "with_defaults=", "relation_match=0"}
	for _, q := range off {
		if withDefaultsEnabled(newReq(q)) {
			t.Errorf("%q 不应开启补齐", q)
		}
	}
	if withDefaultsEnabled(nil) {
		t.Error("nil 请求不应 panic 或开启")
	}
}

// 候选项接口的包装：关掉开关必须是零成本透传（连序列化都不做），
// 开启后才走补齐；这样前端关系选择器的既有行为不会被改动。
func TestFillOptionDataIsNoOpWhenDisabled(t *testing.T) {
	fields := []any{map[string]any{"name": "ip", "type": "string"}}
	raw := json.RawMessage(`{"name":"x"}`)

	if got := fillOptionData(raw, fields, false); string(got) != string(raw) {
		t.Errorf("开关关闭时应原样返回, got %s", got)
	}
	got := decodeData(t, fillOptionData(raw, fields, true))
	if got["ip"] != "" || got["name"] != "x" {
		t.Errorf("开关打开时应补出 ip 且保留 name, got %#v", got)
	}
}

// 补齐必须保持原始键的先后顺序：jsonb 有自己的键序，前端 IdcManagement 的关系候选项标签
// 是用 Object.keys(opt.data).find(k => /name|label|ip/i) 取「第一个匹配键」来猜展示字段的，
// 一旦补齐把键重排（Go map 序列化是字母序），标签就会被解析到别的字段上。
func TestFillInstanceDataDefaultsKeepsOriginalKeyOrder(t *testing.T) {
	fields := []any{
		map[string]any{"name": "belong_ac", "type": "relation"},
		map[string]any{"name": "ip", "type": "string"},
		map[string]any{"name": "name", "type": "string"},
	}
	raw := json.RawMessage(`{"ip":"10.1.1.1","state":"未使用","name":"ap-1"}`)

	out := fillInstanceDataDefaults(raw, fields)
	keys := orderedKeys(t, out)
	want := []string{"ip", "state", "name", "belong_ac"}
	if len(keys) != len(want) {
		t.Fatalf("键数不对: %v", keys)
	}
	for i, k := range want {
		if keys[i] != k {
			t.Fatalf("键序应为 %v, 实际 %v", want, keys)
		}
	}
	// 「第一个 name|label|ip 匹配键」仍然是 ip，不会被补出来的 belong_ac 抢先
	if keys[0] != "ip" {
		t.Errorf("补齐键不应排到原键前面")
	}
}

// 不能「解码成 map 再序列化」：那会把 33.0 改成 33、把大整数写成 1e+06，
// 下游按字符串比对数据时会误报变更。原值必须是透传字节。
func TestFillInstanceDataDefaultsPreservesRawValueBytes(t *testing.T) {
	fields := []any{map[string]any{"name": "missing", "type": "string"}}
	raw := json.RawMessage(`{"count":33.0,"big":1000000,"zh":"\u4e2d\u6587","esc":"a\/b"}`)

	out := string(fillInstanceDataDefaults(raw, fields))
	for _, want := range []string{`"count":33.0`, `"big":1000000`, `"zh":"\u4e2d\u6587"`, `"esc":"a\/b"`} {
		if !strings.Contains(out, want) {
			t.Errorf("原始值字节应保持不变，缺少 %s，实际 %s", want, out)
		}
	}
}

// 部署级默认打开后，请求仍可显式 with_defaults=0 退回原始稀疏结构。
func TestWithDefaultsDeployDefaultIsOverridable(t *testing.T) {
	newReq := func(query string) *http.Request {
		return &http.Request{URL: &url.URL{RawQuery: query}}
	}
	t.Cleanup(func() { SetInstancesWithDefaults(false) })

	SetInstancesWithDefaults(false)
	if withDefaultsEnabled(newReq("")) {
		t.Error("默认关闭时不带参数不应补齐")
	}

	SetInstancesWithDefaults(true)
	if !withDefaultsEnabled(newReq("")) {
		t.Error("默认打开时不带参数应补齐")
	}
	if !withDefaultsEnabled(newReq("with_defaults=1")) {
		t.Error("默认打开时显式 1 仍应补齐")
	}
	if withDefaultsEnabled(newReq("with_defaults=0")) {
		t.Error("默认打开时显式 0 应退回稀疏结构")
	}
	if withDefaultsEnabled(newReq("with_defaults=false")) {
		t.Error("显式 false 应退回稀疏结构")
	}
	// nil 请求（非 HTTP 入口的内部调用）回落到部署默认，且不能 panic
	if !withDefaultsEnabled(nil) {
		t.Error("默认打开时 nil 请求应回落到部署默认（补齐）")
	}
	SetInstancesWithDefaults(false)
	if withDefaultsEnabled(nil) {
		t.Error("默认关闭时 nil 请求不应补齐")
	}
}

// with_defaults 打开后，「读补齐 → 前端原样提交 → 写入库」这条闭环必须是无损的：
// 显式 null 不能被 toFloat64/toBool 落成真实的 0 / false，否则「没填」会变成业务值。
func TestNormalizeTreatsFilledNullAsUnfilled(t *testing.T) {
	fields := []any{
		map[string]any{"name": "port", "label": "端口", "type": "number"},
		map[string]any{"name": "enabled", "label": "启用", "type": "boolean"},
		map[string]any{"name": "status", "label": "数据状态", "type": "boolean"},
	}

	// 模拟 VC 管理页把接口返回的 data（补齐后带 null）原样 spread 提交
	result, errs := normalizeInstanceData(map[string]any{
		"port": nil, "enabled": nil, "status": nil,
	}, fields, "admin", false)
	if len(errs) != 0 {
		t.Fatalf("不应产生校验错误: %v", errs)
	}
	if _, ok := result["port"]; ok {
		t.Errorf("补齐出来的 null 不应落库为 %v", result["port"])
	}
	if _, ok := result["enabled"]; ok {
		t.Errorf("补齐出来的 null 不应落库为 %v", result["enabled"])
	}
	// status 走「未提交」分支 = true，与键完全不存在时的历史行为一致（不能翻成无效）
	if v, ok := result["status"]; !ok || v != true {
		t.Errorf("status 为 null 时应与缺键同样处理，got %#v", result["status"])
	}

	// 真实填了 0 / false 的必须原样保留（不能被当成未填丢掉）
	result, _ = normalizeInstanceData(map[string]any{
		"port": float64(0), "enabled": false, "status": false,
	}, fields, "admin", false)
	if v, ok := result["port"]; !ok || v != float64(0) {
		t.Errorf("显式 0 必须保留，got %#v (存在=%v)", result["port"], ok)
	}
	if v, ok := result["enabled"]; !ok || v != false {
		t.Errorf("显式 false 必须保留，got %#v (存在=%v)", result["enabled"], ok)
	}
	if v, ok := result["status"]; !ok || v != false {
		t.Errorf("显式 status=false 必须保留，got %#v", result["status"])
	}
}

// 必填字段被补齐成 null 后再提交，仍要报「必填」，不能因为键存在就放过。
func TestNormalizeRequiredStillFailsOnNull(t *testing.T) {
	fields := []any{
		map[string]any{"name": "count", "label": "数量", "type": "number", "required": true},
		map[string]any{"name": "title", "label": "名称", "type": "string", "required": true},
	}
	_, errs := normalizeInstanceData(map[string]any{"count": nil, "title": ""}, fields, "admin", true)
	if len(errs) != 2 {
		t.Fatalf("null 与空串都应判为未填, got %v", errs)
	}
}

func orderedKeys(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		t.Fatalf("不是 JSON 对象: %s", raw)
	}
	var keys []string
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			t.Fatalf("解析键失败: %v", err)
		}
		keys = append(keys, keyTok.(string))
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			t.Fatalf("解析值失败: %v", err)
		}
	}
	return keys
}
