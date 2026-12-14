package handlers

// 跨模型重复数据复核（查询助手「复核工具」）。
//
// 背景：每个模型对应一张独立的 <modelID>_instances 物理表，唯一字段的校验范围被锁在
// 「单个模型内」（见 validateUniqueFields 的 WHERE model_definition_id=$1），因此同一台
// 物理主机同时登记在「主机OS」与「虚拟机」两个模型时，两张表各有一条记录、互不冲突。
// 助手此前把各模型数量简单相加，导致统计虚增。
//
// 判定口径（依据真实库的差异分布制定，见 handlers_dedup_review_test.go 的用例）：
//   - 身份：只有「唯一字段名集合相同 且 取值相同」才认为是同一个实体，否则不比对；
//   - 硬冲突：两边都有值、字段同名同类型、取值不同 -> 判为歧义，拒绝合并，逐项提示用户；
//   - 单边缺失：一边有值一边为空 -> 属于数据补全度差异，不阻止合并，但作为提示列出；
//   - 同名不同型：两个模型用同名但不同类型的字段（如 string「主机类型」与 enum「类型」），
//     语义不通用 -> 不纳入比对，并明确告知用户该字段未参与判定；
//   - 派生/采集字段：关联字段与 created_at/采集时间一类由平台或采集器各自维护的字段，
//     取值差异不代表业务数据不同 -> 不纳入比对；
//   - 若排除以上字段后没有任何可比对的业务字段，则合并依据只剩唯一键撞名，
//     判为低置信度：不自动合并，转入歧义提示交人工确认。
//
// 结果既可被 LLM 作为 dedup_review 工具主动调用，也会在 count_model_instances /
// global_search 命中跨模型重复时自动触发，经 ToolResult.Review 推到前端做提醒。

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// dedupMaxPerModel 单个模型参与逐字段复核的实例上限。明细复核要把候选行拉到内存逐字段比对，
// 必须有上界；超出时报告会被标记为 sampled，同时给出 SQL 精确算出的身份重叠数作为下限。
const dedupMaxPerModel = 2000

// dedupSystemFields 平台维护的记录级字段，任何情况下都不代表业务差异。
var dedupSystemFields = map[string]bool{
	"id":                    true,
	"user_id":               true,
	"model_definition_id":   true,
	"created_at":            true,
	"updated_at":            true,
	"create_time":           true,
	"update_time":           true,
	"createtime":            true,
	"updatetime":            true,
	"modify_time":           true,
	"modifytime":            true,
	"sync_time":             true,
	"synctime":              true,
	"collect_time":          true,
	"collecttime":           true,
	"last_seen":             true,
	"lastseen":              true,
	"discovered_at":         true,
	"_id":                   true,
	"timestamp":             true,
	"instance_id":           true,
	"model_id":              true,
	"deleted_at":            true,
	"associated_instances":  true,
	"association_instances": true,
}

// dedupSyncTimeLabels 采集/同步语义的中文标签：这类 datetime 字段记录的是「平台何时看到这条数据」，
// 不同模型各自同步，时间必然不同，不能当作业务差异。
var dedupSyncTimeLabels = map[string]bool{
	"创建时间": true,
	"修改时间": true,
	"更新时间": true,
	"采集时间": true,
	"同步时间": true,
	"扫描时间": true,
	"上报时间": true,
	"发现时间": true,
	"最近同步": true,
	"最近采集": true,
}

// dedupFieldDef 单个模型里一个字段的可比对性元信息。
type dedupFieldDef struct {
	name     string
	typ      string
	label    string
	isUniq   bool
	relation bool // 关联字段（含自动生成）：由平台按关系维护，不是实体自身属性
}

// dedupSchema 一个模型的字段索引。
type dedupSchema struct {
	uniq []string
	defs map[string]dedupFieldDef
}

// dedupFieldDiff 硬冲突字段及各模型下的取值。
type dedupFieldDiff struct {
	Field  string            `json:"field"`
	Label  string            `json:"label"`
	Values map[string]string `json:"values"`
}

// dedupFieldGap 单边缺失的字段：不阻止合并，但要告诉用户哪边信息不全。
type dedupFieldGap struct {
	Field     string `json:"field"`
	Label     string `json:"label"`
	HasValue  string `json:"has_value"`  // 有值的一方模型
	MissingIn string `json:"missing_in"` // 缺值的一方模型
	Value     string `json:"value"`      // 有值一方的取值
}

// dedupSkippedField 未纳入比对的字段及原因。
type dedupSkippedField struct {
	Field  string `json:"field"`
	Label  string `json:"label"`
	Reason string `json:"reason"`
}

// dedupPairVerdict 两条实例的逐字段比对结论。
type dedupPairVerdict struct {
	conflicts []dedupFieldDiff
	gaps      []dedupFieldGap
	skipped   []dedupSkippedField
	compared  []string // 实际参与判定的业务字段名
}

// CanMerge 无硬冲突且至少比对过一个业务字段。
func (v *dedupPairVerdict) CanMerge() bool {
	return len(v.conflicts) == 0 && len(v.compared) > 0
}

// LowConfidence 唯一键相同但找不到任何可比对的业务字段。
func (v *dedupPairVerdict) LowConfidence() bool {
	return len(v.conflicts) == 0 && len(v.compared) == 0
}

// dedupMergedGroup 判定为「完全一致」、已合并掉的一组实例。
type dedupMergedGroup struct {
	Key      string              `json:"key"`
	Kept     dedupInstanceRef    `json:"kept"`
	Merged   []dedupInstanceRef  `json:"merged"`
	Models   []string            `json:"models"`
	Compared []string            `json:"compared_fields"`
	Gaps     []dedupFieldGap     `json:"gaps,omitempty"`
	Skipped  []dedupSkippedField `json:"skipped_fields,omitempty"`
}

// dedupAmbiguousGroup 拒绝合并、需要用户人工核对的一组实例。
type dedupAmbiguousGroup struct {
	Key           string              `json:"key"`
	Instances     []dedupInstanceRef  `json:"instances"`
	DiffFields    []dedupFieldDiff    `json:"diff_fields"`
	Models        []string            `json:"models"`
	Compared      []string            `json:"compared_fields"`
	Skipped       []dedupSkippedField `json:"skipped_fields,omitempty"`
	LowConfidence bool                `json:"low_confidence,omitempty"`
	Reason        string              `json:"reason"`
}

// DedupReviewReport 一次复核的完整结论，同时用于回喂 LLM 与推送前端。
type DedupReviewReport struct {
	Scanned        int                   `json:"scanned"`
	UniqueCount    int                   `json:"unique_count"`
	DuplicateCount int                   `json:"duplicate_count"`
	MergedGroups   []dedupMergedGroup    `json:"merged_groups"`
	Ambiguous      []dedupAmbiguousGroup `json:"ambiguous"`
	SkippedModels  []string              `json:"skipped_models"`
	Note           string                `json:"note"`

	// IdentityOverlap 唯一标识跨模型相同的记录数，由 SQL 精确统计，不受复核上限影响。
	// 它是「至少存在这么多条重复」的下限。
	IdentityOverlap int `json:"identity_overlap,omitempty"`
	// Sampled 为 true 表示候选量超过复核上限，逐字段明细只核对了前 dedupMaxPerModel 条。
	Sampled bool `json:"sampled,omitempty"`
}

// dedupInstanceRef 参与复核的单个实例（含完整详情）。
type dedupInstanceRef struct {
	ModelName  string         `json:"model_name"`
	ModelID    string         `json:"model_id"`
	InstanceID string         `json:"instance_id"`
	Label      string         `json:"label"`
	Data       map[string]any `json:"-"`
}

// parseFieldsMap 把 ModelInfo.Fields（JSON 字符串）解析为 []map[string]any。
func parseFieldsMap(raw string) []map[string]any {
	var arr []map[string]any
	_ = json.Unmarshal([]byte(raw), &arr)
	return arr
}

// dedupSchemaOf 建立模型的字段索引，并取出唯一字段名（排序）。
// 唯一字段的取法语义与 handlers_instances.go 的 collectUniquePairs 对齐。
func dedupSchemaOf(m ModelInfo) dedupSchema {
	s := dedupSchema{defs: map[string]dedupFieldDef{}}
	for _, f := range parseFieldsMap(m.Fields) {
		name := strings.TrimSpace(toStr(f["name"]))
		if name == "" {
			continue
		}
		isRelation := false
		rel, hasRel := f["relation"].(map[string]any)
		if hasRel {
			isRelation = true
		}
		if strings.EqualFold(toStr(f["type"]), "relation") {
			isRelation = true
		}
		uniq := toBool(f["unique"])
		if hasRel && toBool(rel["auto_generated"]) {
			uniq = false // 自动生成的关系字段不参与唯一性判定
		}
		label := strings.TrimSpace(toStr(f["label"]))
		if label == "" {
			label = name
		}
		d := dedupFieldDef{name: name, typ: strings.ToLower(strings.TrimSpace(toStr(f["type"]))), label: label, isUniq: uniq, relation: isRelation}
		s.defs[name] = d
		if uniq && !isRelation {
			s.uniq = append(s.uniq, name)
		}
	}
	sort.Strings(s.uniq)
	return s
}

// dedupIsSyncTime 判断是否为采集/同步时间一类的平台字段。
func dedupIsSyncTime(d dedupFieldDef) bool {
	if dedupSystemFields[strings.ToLower(d.name)] {
		return true
	}
	return dedupSyncTimeLabels[d.label]
}

// dedupEmptyPlaceholders 平台惯用的「空值占位符」：CMDB 里没填的字段常被存成 "—" 这类符号，
// 它们和空串同义，必须一起归一，否则两边一个有值一个占位符会被误判成数据冲突。
var dedupEmptyPlaceholders = map[string]bool{
	"—": true, "–": true, "-": true, "--": true, "—/—": true, "/": true,
	"无": true, "空": true, "(空)": true, "暂无": true, "未填写": true,
	"n/a": true, "na": true, "null": true, "none": true, "<nil>": true,
	"[]": true, "{}": true, `""`: true,
}

// dedupValueEmpty 归一化后判断取值是否为空。
func dedupValueEmpty(canonical string) bool {
	return canonical == ""
}

// dedupCanonicalValue 生成用于比对的规范化取值：
//   - 标量：去空白 + 小写，null/<nil>/空串统一为空；
//   - 数组：逐元素规范化后排序，消除顺序差异（真实库中关联字段仅元素顺序不同即被误判）；
//   - 对象：按 key 排序展开，消除序列化顺序差异。
func dedupCanonicalValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, dedupCanonicalValue(e))
		}
		sort.Strings(parts)
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+":"+dedupCanonicalValue(x[k]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		if dedupEmptyPlaceholders[s] {
			return ""
		}
		return s
	case bool:
		return strings.ToLower(fmt.Sprint(x))
	case float64:
		return strings.ToLower(fmt.Sprint(x))
	default:
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(x)))
		if dedupEmptyPlaceholders[s] {
			return ""
		}
		return s
	}
}

// dedupRawText 取原始取值用于展示（不做小写归一）。
func dedupRawText(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return strings.TrimSpace(fmt.Sprint(x))
		}
		return string(b)
	}
}

// dedupSignature 计算复合唯一键签名：唯一字段名集合 + 各字段取值。
// 字段名集合必须一致才可能判定为同一实体，避免不同语义字段（如 name 与 sn）取值偶然相同导致误合。
func dedupSignature(uniqFields []string, data map[string]any) (string, bool) {
	if len(uniqFields) == 0 {
		return "", false
	}
	parts := make([]string, 0, len(uniqFields))
	anyFilled := false
	for _, f := range uniqFields {
		v := dedupCanonicalValue(data[f])
		if v != "" {
			anyFilled = true
		}
		parts = append(parts, f+"="+v)
	}
	if !anyFilled {
		return "", false
	}
	return strings.Join(parts, "\x1f"), true
}

// readableDedupKey 把内部签名转成给用户看的标识（如 uuid=4230764b-…）。
func readableDedupKey(sig string) string {
	var out []string
	for _, p := range strings.Split(sig, "\x1f") {
		kv := strings.SplitN(p, "=", 2)
		if len(kv) != 2 || kv[1] == "" {
			continue
		}
		v := kv[1]
		if len([]rune(v)) > 48 {
			v = string([]rune(v)[:48]) + "…"
		}
		out = append(out, kv[0]+"="+v)
	}
	if len(out) == 0 {
		return sig
	}
	return strings.Join(out, ", ")
}

// dedupLabel 生成实例展示名：优先人类可读的名称字段，其次按字段定义顺序取值。
func dedupLabel(m ModelInfo, data map[string]any) string {
	for _, k := range []string{"name", "Name", "label", "title", "osName", "hostname", "hostName"} {
		if v, ok := data[k]; ok {
			if s := strings.TrimSpace(dedupRawText(v)); s != "" {
				return s
			}
		}
	}
	if name := instanceDisplayName(parseFields(json.RawMessage(m.Fields)), data); name != "" {
		return name
	}
	return m.Name
}

// dedupMaxGapsPerGroup 每组最多展示的「单边缺失」字段数，避免长尾字段刷屏。
const dedupMaxGapsPerGroup = 10

// dedupComparePair 逐字段比对同签名、来自不同模型的两条实例。
// 遍历两个模型字段定义的交集（而非数据键的交集）：字段已定义但某侧没填，属于信息缺失，应当提示。
func dedupComparePair(a, b dedupInstanceRef, sa, sb dedupSchema) dedupPairVerdict {
	var v dedupPairVerdict

	var names []string
	for k := range sa.defs {
		if _, ok := sb.defs[k]; ok {
			names = append(names, k)
		}
	}
	sort.Strings(names)

	for _, k := range names {
		da, db := sa.defs[k], sb.defs[k]
		label := da.label
		if db.label != "" && label == k {
			label = db.label
		}
		if label == "" {
			label = k
		}

		// 唯一标识字段：签名已保证相同，作为身份列出，不参与业务比对
		if da.isUniq || db.isUniq {
			continue
		}
		// 记录级/平台维护字段
		if dedupIsSyncTime(da) || dedupIsSyncTime(db) {
			v.skipped = append(v.skipped, dedupSkippedField{Field: k, Label: label, Reason: "平台/采集维护字段，各模型独立记录"})
			continue
		}
		// 关联字段：由平台按模型关系各自生成
		if da.relation || db.relation {
			v.skipped = append(v.skipped, dedupSkippedField{Field: k, Label: label, Reason: "关联字段，按模型关系各自维护"})
			continue
		}
		// 同名但类型不同 -> 语义不通用
		if da.typ != db.typ {
			v.skipped = append(v.skipped, dedupSkippedField{Field: k, Label: label,
				Reason: fmt.Sprintf("两模型字段类型不同（%s / %s），语义不通用", orNone(da.typ), orNone(db.typ))})
			continue
		}

		va, vb := dedupCanonicalValue(a.Data[k]), dedupCanonicalValue(b.Data[k])
		if va == vb {
			// 两边都没值：没有核对到任何信息，不计入「已比对字段」，
			// 否则两个模型只靠一堆空字段就能伪装成「已逐字段确认一致」。
			if !dedupValueEmpty(va) {
				v.compared = append(v.compared, label)
			}
			continue
		}
		// 一边为空：信息补全度差异，不是数据冲突
		if dedupValueEmpty(va) || dedupValueEmpty(vb) {
			has, missing, val := a.ModelName, b.ModelName, dedupRawText(a.Data[k])
			if dedupValueEmpty(va) {
				has, missing, val = b.ModelName, a.ModelName, dedupRawText(b.Data[k])
			}
			if len(v.gaps) < dedupMaxGapsPerGroup {
				v.gaps = append(v.gaps, dedupFieldGap{Field: k, Label: label, HasValue: has, MissingIn: missing, Value: truncateDedup(val, 80)})
			}
			v.compared = append(v.compared, label)
			continue
		}
		v.conflicts = append(v.conflicts, dedupFieldDiff{
			Field:  k,
			Label:  label,
			Values: map[string]string{a.ModelName: truncateDedup(dedupRawText(a.Data[k]), 80), b.ModelName: truncateDedup(dedupRawText(b.Data[k]), 80)},
		})
		v.compared = append(v.compared, label)
	}
	return v
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "未声明"
	}
	return s
}

func truncateDedup(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// dedupMergeVerdict 把多条两两比对结论并入组级聚合结果。
func dedupMergeVerdict(dst *dedupPairVerdict, src dedupPairVerdict) {
	byField := map[string]int{}
	for i, c := range dst.conflicts {
		byField["c:"+c.Field] = i
	}
	for _, c := range src.conflicts {
		if i, ok := byField["c:"+c.Field]; ok {
			for k, v := range c.Values {
				if _, exists := dst.conflicts[i].Values[k]; !exists {
					dst.conflicts[i].Values[k] = v
				}
			}
			continue
		}
		byField["c:"+c.Field] = len(dst.conflicts)
		dst.conflicts = append(dst.conflicts, c)
	}

	seenGap := map[string]bool{}
	for _, g := range dst.gaps {
		seenGap[g.Field+"|"+g.MissingIn] = true
	}
	for _, g := range src.gaps {
		if seenGap[g.Field+"|"+g.MissingIn] {
			continue
		}
		seenGap[g.Field+"|"+g.MissingIn] = true
		dst.gaps = append(dst.gaps, g)
	}

	seenSkip := map[string]bool{}
	for _, s := range dst.skipped {
		seenSkip[s.Field+"|"+s.Reason] = true
	}
	for _, s := range src.skipped {
		if seenSkip[s.Field+"|"+s.Reason] {
			continue
		}
		seenSkip[s.Field+"|"+s.Reason] = true
		dst.skipped = append(dst.skipped, s)
	}

	seenCmp := map[string]bool{}
	for _, c := range dst.compared {
		seenCmp[c] = true
	}
	for _, c := range src.compared {
		if seenCmp[c] {
			continue
		}
		seenCmp[c] = true
		dst.compared = append(dst.compared, c)
	}
}

// reviewInstances 对一组实例执行跨模型复核归并。
func reviewInstances(refs []dedupInstanceRef, models []ModelInfo) *DedupReviewReport {
	schemas := map[string]dedupSchema{}
	known := map[string]bool{}
	for _, m := range models {
		s := dedupSchemaOf(m)
		schemas[m.ModelID] = s
		known[m.ModelID] = true
	}

	type bucket struct {
		uniqKey string
		refs    []dedupInstanceRef
	}
	groups := map[string]*bucket{}
	var order []string
	skippedModels := map[string]bool{}

	for _, r := range refs {
		s, ok := schemas[r.ModelID]
		if !ok {
			continue
		}
		sig, ok := dedupSignature(s.uniq, r.Data)
		if !ok {
			skippedModels[r.ModelName] = true
			continue
		}
		g := groups[sig]
		if g == nil {
			g = &bucket{uniqKey: sig}
			groups[sig] = g
			order = append(order, sig)
		}
		g.refs = append(g.refs, r)
	}

	report := &DedupReviewReport{Scanned: len(refs)}

	for _, sig := range order {
		g := groups[sig]
		if len(g.refs) <= 1 {
			continue
		}
		// 全部来自同一模型：不是跨模型重复（同模型内唯一键相同只可能是数据异常），交模型自身处理
		crossModel := false
		for _, r := range g.refs[1:] {
			if r.ModelID != g.refs[0].ModelID {
				crossModel = true
				break
			}
		}
		if !crossModel {
			continue
		}

		base := g.refs[0]
		baseSchema := schemas[base.ModelID]
		var merged []dedupInstanceRef
		var ambRefs []dedupInstanceRef
		var verdict dedupPairVerdict
		var ambVerdicts []dedupPairVerdict
		var lowConfidence bool

		for _, other := range g.refs[1:] {
			v := dedupComparePair(base, other, baseSchema, schemas[other.ModelID])
			switch {
			case v.LowConfidence():
				lowConfidence = true
				ambRefs = append(ambRefs, other)
				ambVerdicts = append(ambVerdicts, v)
			case len(v.conflicts) > 0:
				ambRefs = append(ambRefs, other)
				ambVerdicts = append(ambVerdicts, v)
			default:
				merged = append(merged, other)
				dedupMergeVerdict(&verdict, v)
			}
		}

		modelSet := map[string]bool{}
		for _, r := range g.refs {
			modelSet[r.ModelName] = true
		}
		var modelList []string
		for n := range modelSet {
			modelList = append(modelList, n)
		}
		sort.Strings(modelList)
		sort.Strings(verdict.compared)

		if len(merged) > 0 {
			report.MergedGroups = append(report.MergedGroups, dedupMergedGroup{
				Key:      readableDedupKey(g.uniqKey),
				Kept:     base,
				Merged:   merged,
				Models:   modelList,
				Compared: verdict.compared,
				Gaps:     verdict.gaps,
				Skipped:  verdict.skipped,
			})
			report.DuplicateCount += len(merged)
		}
		if len(ambRefs) > 0 {
			var ambV dedupPairVerdict
			for _, v := range ambVerdicts {
				dedupMergeVerdict(&ambV, v)
			}
			sort.Strings(ambV.compared)
			reason := "唯一标识相同，但下列字段取值不一致"
			if lowConfidence && len(ambV.conflicts) == 0 {
				reason = "唯一标识相同，但两个模型没有任何同名同类型的业务字段可供核对，无法确认是同一条数据"
			}
			report.Ambiguous = append(report.Ambiguous, dedupAmbiguousGroup{
				Key:           readableDedupKey(g.uniqKey),
				Instances:     append([]dedupInstanceRef{base}, ambRefs...),
				DiffFields:    ambV.conflicts,
				Models:        modelList,
				Compared:      ambV.compared,
				Skipped:       ambV.skipped,
				LowConfidence: lowConfidence && len(ambV.conflicts) == 0,
				Reason:        reason,
			})
		}
	}

	report.UniqueCount = report.Scanned - report.DuplicateCount
	for n := range skippedModels {
		report.SkippedModels = append(report.SkippedModels, n)
	}
	sort.Strings(report.SkippedModels)
	report.Note = buildDedupNote(report)
	return report
}

// buildDedupNote 给 LLM 的结论摘要，明确告知作答口径。
func buildDedupNote(r *DedupReviewReport) string {
	var sb strings.Builder
	if r.DuplicateCount > 0 {
		sb.WriteString(fmt.Sprintf("发现 %d 条跨模型重复数据（唯一标识相同且可比对字段逐项一致），已合并；真实数量为 %d（各模型直接相加为 %d）。",
			r.DuplicateCount, r.UniqueCount, r.Scanned))
	}
	if len(r.Ambiguous) > 0 {
		if sb.Len() > 0 {
			sb.WriteString(" ")
		}
		sb.WriteString(fmt.Sprintf("另有 %d 组数据唯一标识相同但无法确认一致（字段取值冲突或缺少可比对字段），未合并，必须在回答中逐组向用户说明歧义内容。",
			len(r.Ambiguous)))
	}
	if sb.Len() == 0 {
		sb.WriteString(fmt.Sprintf("已逐字段复核 %d 条实例，未发现跨模型重复，%d 即为真实数量。", r.Scanned, r.UniqueCount))
	}
	if r.Sampled {
		sb.WriteString(fmt.Sprintf(" 注意：候选量超过单次复核上限，明细比对只覆盖了前 %d 条；已确认的唯一标识跨模型重复至少有 %d 条，实际可能更多。",
			dedupMaxPerModel, r.IdentityOverlap))
	}
	return sb.String()
}

// finalize 在补充完 IdentityOverlap / Sampled 等外部信息后重算结论摘要。
func (r *DedupReviewReport) finalize() *DedupReviewReport {
	r.Note = buildDedupNote(r)
	return r
}
