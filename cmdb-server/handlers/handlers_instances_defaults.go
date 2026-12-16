package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
)

// 实例 data 是稀疏存储：字段「没有值」时写入路径 normalizeInstanceData 会直接跳过这个键
// （default_value 为空即 continue 的分支），反向关系字段更是只在正向侧真的关联过时才被写进来。
// 结果是接口返回的 data 键集合 ≠ 模型定义的字段全集，同步脚本按 data[field] 取值会撞上缺键，
// 而且「没值」在库里同时存在两种形态：显式的 ""（键在）和整个键缺失。
//
// with_defaults=1 是读侧开关：按模型字段定义把缺失的键补成该类型的「空值形态」，
// 让同一模型每条记录的键集合恒定。部署级默认值见配置文件 MODEL_DATA.instances_with_defaults。

// instancesWithDefaultsDefault 是部署级默认（由 main.go 从配置注入）。
// 用 atomic 是因为它可能在运行期被热更新，而读请求并发。
var instancesWithDefaultsDefault atomic.Bool

// SetInstancesWithDefaults 注入部署级默认值：true 时调用方不必再逐个请求带 with_defaults=1。
func SetInstancesWithDefaults(on bool) {
	instancesWithDefaultsDefault.Store(on)
}

// InstancesWithDefaultsDefault 返回当前部署级默认值。
func InstancesWithDefaultsDefault() bool {
	return instancesWithDefaultsDefault.Load()
}

// withDefaultsEnabled 解析读侧开关，三态：
//   - 请求显式带 with_defaults=1/true/yes/on → 开
//   - 请求显式带 with_defaults=0/false/no/off/none → 关
//   - 请求没带（或值不认识）→ 用部署级默认
//
// 因此部署默认打开后，调用方仍可用 with_defaults=0 单点退回原始稀疏结构。
func withDefaultsEnabled(r *http.Request) bool {
	if r != nil {
		switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("with_defaults"))) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off", "none":
			return false
		}
	}
	return instancesWithDefaultsDefault.Load()
}

// emptyValueForFieldDef 给出某字段「无值」时的补齐形态。
// 原则是与真实落库形态对齐：关系字段多值存 []、单值存 ""，数组/结构体存 []，JSON 存 {}，文本族一律 ""。
// number/float/boolean 补 null 而不是 0/false —— 0 和 false 都是合法业务值，
// 补出来会让调用方分不清「没填」和「填了 0 / 选了否」。
func emptyValueForFieldDef(f map[string]any) any {
	switch toStr(f["type"]) {
	case "relation":
		if rel, ok := f["relation"].(map[string]any); ok && isMultiRelation(toStr(rel["relation_type"])) {
			return []any{}
		}
		return ""
	case "array", "struct":
		return []any{}
	case "json":
		return map[string]any{}
	case "number", "float", "boolean":
		return nil
	default:
		return ""
	}
}

// decodeOrderedData 按原始出现顺序拆出 JSON 对象顶层的键，值保留原始 JSON 字节。
// 不能用 map 解一遍再序列化：jsonb 有自己的键序，而前端有代码依赖「第一个匹配的键」来猜关联展示字段
// （IdcManagement.jsx 里 Object.keys(opt.data).find(k => /name|label|ip/i.test(k))），
// 重排键序会把标签解析到别的字段上；重新序列化数字还会把 33.0 之类写成 33。
func decodeOrderedData(raw []byte) ([]string, map[string]json.RawMessage, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, false
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, nil, false
	}
	keys := make([]string, 0, 8)
	vals := map[string]json.RawMessage{}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, nil, false
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, nil, false
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, nil, false
		}
		keys = append(keys, key)
		vals[key] = val
	}
	if _, err := dec.Token(); err != nil {
		return nil, nil, false
	}
	return keys, vals, true
}

// fillInstanceDataDefaults 按字段定义补齐 data 里缺失的键。
//
// 只补缺失键：已有值（包括显式存成 ""、[]、null 的）一律不动，模型定义之外的历史残留键也不删，
// 所以开这个开关不会丢任何数据。原始键与原始值字节按原顺序保留，补齐的键按模型定义顺序追加在末尾。
// 一个键都不缺时原样返回入参，输出字节完全不变。
func fillInstanceDataDefaults(raw json.RawMessage, fields []any) json.RawMessage {
	if len(fields) == 0 {
		return raw
	}
	trimmed := bytes.TrimSpace(raw)
	// 只认 JSON 对象；非对象（脏数据 / 数组 / 标量）原样返回，不在读侧偷偷改写结构。
	// 空串与 null 等价于「一个字段都没存」，可以按定义重新生成。
	if len(trimmed) == 0 || string(trimmed) == "null" {
		trimmed = []byte("{}")
	} else if trimmed[0] != '{' {
		return raw
	}

	keys, vals, ok := decodeOrderedData(trimmed)
	if !ok {
		return raw
	}

	var buf bytes.Buffer
	buf.WriteByte('{')
	writePair := func(key string, val json.RawMessage) bool {
		if buf.Len() > 1 {
			buf.WriteByte(',')
		}
		keyJSON, err := json.Marshal(key)
		if err != nil {
			return false
		}
		buf.Write(keyJSON)
		buf.WriteByte(':')
		buf.Write(val)
		return true
	}
	for _, k := range keys {
		if !writePair(k, vals[k]) {
			return raw
		}
	}

	added := 0
	for _, rawField := range fields {
		f, ok := rawField.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(toStr(f["name"]))
		if name == "" {
			continue
		}
		// 模型定义里重名字段只补一次
		if _, exists := vals[name]; exists {
			continue
		}
		emptyVal, err := json.Marshal(emptyValueForFieldDef(f))
		if err != nil {
			continue
		}
		if !writePair(name, emptyVal) {
			return raw
		}
		vals[name] = emptyVal
		added++
	}
	if added == 0 {
		return raw
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

// fillOptionData 给「调用点散落在循环里」的场景用的包装：把开关判断收进函数，
// 避免每个调用点都写一遍 if。关掉开关时零成本原样返回。
func fillOptionData(raw json.RawMessage, fields []any, withDefaults bool) json.RawMessage {
	if !withDefaults {
		return raw
	}
	return fillInstanceDataDefaults(raw, fields)
}
