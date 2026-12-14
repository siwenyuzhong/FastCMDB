package handlers

// 跨模型重复数据复核：取数与工具入口。判定口径见 handlers_dedup_review.go。

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// dedupLoadInstance 读取单个实例的完整详情。
func dedupLoadInstance(m ModelInfo, instanceID string) (dedupInstanceRef, bool) {
	var dataText string
	err := DB.QueryRow(fmt.Sprintf(`SELECT data::text FROM %s WHERE id=$1 AND model_definition_id=$2`,
		quoteIdent(m.TableName)), instanceID, m.ID).Scan(&dataText)
	if err != nil {
		return dedupInstanceRef{}, false
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(dataText), &data); err != nil {
		return dedupInstanceRef{}, false
	}
	return dedupInstanceRef{
		ModelName:  m.Name,
		ModelID:    m.ModelID,
		InstanceID: instanceID,
		Label:      dedupLabel(m, data),
		Data:       data,
	}, true
}

func dedupScanRefs(m ModelInfo, rows *sql.Rows) []dedupInstanceRef {
	var refs []dedupInstanceRef
	for rows.Next() {
		var id, dataText string
		if err := rows.Scan(&id, &dataText); err != nil {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(dataText), &data); err != nil {
			continue
		}
		refs = append(refs, dedupInstanceRef{
			ModelName:  m.Name,
			ModelID:    m.ModelID,
			InstanceID: id,
			Label:      dedupLabel(m, data),
			Data:       data,
		})
	}
	return refs
}

// dedupCollectFromModel 按 LIKE 模式从单个模型表捞实例详情（带条数上限）。
func dedupCollectFromModel(m ModelInfo, like string) []dedupInstanceRef {
	rows, err := DB.Query(fmt.Sprintf(
		`SELECT id, data::text FROM %s WHERE model_definition_id=$1 AND (data::text ILIKE $2 OR id::text ILIKE $2) LIMIT $3`,
		quoteIdent(m.TableName)), m.ID, like, dedupMaxPerModel)
	if err != nil {
		return nil
	}
	defer rows.Close()
	return dedupScanRefs(m, rows)
}

// dedupCollectFromModelFiltered 按已构建好的 WHERE 条件捞实例详情，
// 与 COUNT 查询共用同一套过滤条件，保证复核对象与统计口径完全一致。
func dedupCollectFromModelFiltered(m ModelInfo, conditions []string, args []any) []dedupInstanceRef {
	query := fmt.Sprintf("SELECT t.id, t.data::text FROM %s t WHERE %s LIMIT %d",
		quoteIdent(m.TableName), strings.Join(conditions, " AND "), dedupMaxPerModel)
	rows, err := DB.Query(query, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	return dedupScanRefs(m, rows)
}

// dedupSameUniqueSchema 判断两个模型的唯一字段名集合是否完全相同。
// 只有集合相同，同名的唯一字段才承载同一业务标识，跨模型比对才有意义。
func dedupSameUniqueSchema(a, b []string) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// dedupFindCounterpartModels 找出与目标模型唯一字段名集合相同的其它模型。
func dedupFindCounterpartModels(models []ModelInfo, target ModelInfo) []ModelInfo {
	tu := dedupSchemaOf(target).uniq
	if len(tu) == 0 {
		return nil
	}
	var out []ModelInfo
	for _, m := range models {
		if m.ModelID == target.ModelID {
			continue
		}
		if dedupSameUniqueSchema(tu, dedupSchemaOf(m).uniq) {
			out = append(out, m)
		}
	}
	return out
}

// dedupCollectByPeers 在 peer 模型中捞出与 base 候选唯一键相同的实例。
// 先用第一个唯一字段做 IN 粗筛，再按完整签名精确过滤，避免逐条查询。
func dedupCollectByPeers(peer ModelInfo, base []dedupInstanceRef) []dedupInstanceRef {
	ps := dedupSchemaOf(peer)
	if len(ps.uniq) == 0 || len(base) == 0 {
		return nil
	}
	first := ps.uniq[0]

	seen := map[string]bool{}
	var inVals []string
	for _, r := range base {
		raw := dedupRawText(r.Data[first])
		norm := dedupCanonicalValue(raw)
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		inVals = append(inVals, raw)
	}
	if len(inVals) == 0 {
		return nil
	}
	if len(inVals) > dedupMaxPerModel {
		inVals = inVals[:dedupMaxPerModel]
	}

	placeholders := make([]string, 0, len(inVals))
	args := []any{peer.ID}
	for i, v := range inVals {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+2))
		args = append(args, v)
	}
	query := fmt.Sprintf(`SELECT id, data::text FROM %s WHERE model_definition_id=$1 AND data->>%s IN (%s) LIMIT %d`,
		quoteIdent(peer.TableName), sqlStringLiteral(first), strings.Join(placeholders, ","), dedupMaxPerModel)

	rows, err := DB.Query(query, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	refs := dedupScanRefs(peer, rows)

	// 完整签名过滤：只保留与 base 中某条记录唯一键完全一致的 peer 记录。
	// peer 由 dedupFindCounterpartModels 选出，唯一字段名集合与 base 侧一致，可直接共用签名口径。
	baseSigs := map[string]bool{}
	for _, r := range base {
		if sig, ok := dedupSignature(ps.uniq, r.Data); ok {
			baseSigs[sig] = true
		}
	}
	var out []dedupInstanceRef
	for _, r := range refs {
		sig, ok := dedupSignature(ps.uniq, r.Data)
		if !ok || !baseSigs[sig] {
			continue
		}
		out = append(out, r)
	}
	return out
}

// sqlStringLiteral 把字段名安全地包成 SQL 字符串字面量（data->>'field'）。
func sqlStringLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func matchModelName(filter []string, m ModelInfo) bool {
	for _, f := range filter {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if strings.EqualFold(f, m.Name) || strings.EqualFold(f, m.ModelID) || strings.EqualFold(f, m.ID) {
			return true
		}
	}
	return false
}

// dedupCollectByKeyword 按关键词全库捞取候选实例详情。
func dedupCollectByKeyword(keyword string, modelFilter []string) ([]dedupInstanceRef, []ModelInfo, error) {
	models, err := getAssistantModelList()
	if err != nil {
		return nil, nil, err
	}
	like := "%" + keyword + "%"
	var refs []dedupInstanceRef
	for _, m := range models {
		if len(modelFilter) > 0 && !matchModelName(modelFilter, m) {
			continue
		}
		refs = append(refs, dedupCollectFromModel(m, like)...)
	}
	return refs, models, nil
}

// dedupKeySubquery 构造「某模型去重后的唯一标识集合」子查询，只取键、不取整行，代价可控。
// 归一化口径与内存侧 dedupSignature 一致：逐字段 lower(trim(...))，空值参与拼接。
func dedupKeySubquery(m ModelInfo, uniq []string, param string) string {
	exprs := make([]string, 0, len(uniq))
	nonEmpty := make([]string, 0, len(uniq))
	for _, f := range uniq {
		e := fmt.Sprintf("lower(trim(COALESCE(data->>%s,'')))", sqlStringLiteral(f))
		exprs = append(exprs, e)
		nonEmpty = append(nonEmpty, e+" <> ''")
	}
	return fmt.Sprintf("(SELECT DISTINCT %s AS k FROM %s WHERE model_definition_id=%s AND (%s))",
		strings.Join(exprs, " || chr(31) || "), quoteIdent(m.TableName), param, strings.Join(nonEmpty, " OR "))
}

// dedupIdentityOverlap 用 SQL 精确统计「唯一标识跨模型相同」的条数，
// 不受明细复核的条数上限影响，作为重复量的可靠下限。返回总量与各对端模型的重叠数。
func dedupIdentityOverlap(base ModelInfo, peers []ModelInfo) (int, map[string]int) {
	bu := dedupSchemaOf(base).uniq
	per := map[string]int{}
	if len(bu) == 0 || len(peers) == 0 {
		return 0, per
	}
	total := 0
	for _, p := range peers {
		if !dedupSameUniqueSchema(bu, dedupSchemaOf(p).uniq) {
			continue
		}
		q := fmt.Sprintf("SELECT count(*) FROM %s x JOIN %s y ON x.k = y.k",
			dedupKeySubquery(base, bu, "$1"), dedupKeySubquery(p, bu, "$2"))
		var n int
		if err := DB.QueryRow(q, base.ID, p.ID).Scan(&n); err != nil {
			continue
		}
		if n > 0 {
			per[p.Name] = n
			total += n
		}
	}
	return total, per
}

// dedupRefsTruncated 判断候选是否撞上单模型条数上限（撞上即说明明细复核只覆盖了样本）。
func dedupRefsTruncated(refs []dedupInstanceRef) bool {
	per := map[string]int{}
	for _, r := range refs {
		per[r.ModelID]++
	}
	for _, n := range per {
		if n >= dedupMaxPerModel {
			return true
		}
	}
	return false
}

// dedupCountModel 统计对端模型的条数；有关键词时按同样的文本匹配口径统计，
// 保证「本模型 + 对端模型」两个数字可以相加。
func dedupCountModel(m ModelInfo, keyword string) int {
	var n int
	if strings.TrimSpace(keyword) == "" {
		_ = DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE model_definition_id=$1`,
			quoteIdent(m.TableName)), m.ID).Scan(&n)
		return n
	}
	like := "%" + keyword + "%"
	_ = DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE model_definition_id=$1 AND (data::text ILIKE $2 OR id::text ILIKE $2)`,
		quoteIdent(m.TableName)), m.ID, like).Scan(&n)
	return n
}

// dedupFrontendGroupLimit 推给前端（并落库到历史消息）的明细组数上限：
// 全量组数可能上百，逐组明细会把一条聊天消息撑到几百 KB；
// 聚合数字始终全量准确，超出部分只出现在卡片尾部的「另有 N 组未展示」里。
const dedupFrontendGroupLimit = 50

// dedupReportForFrontend 生成推给 dedup_review SSE 事件的载荷：聚合数字全量准确，
// 明细各组截断到上限并告知被截断的数量。
func dedupReportForFrontend(r *DedupReviewReport) map[string]any {
	if r == nil {
		return nil
	}
	merged, amb := r.MergedGroups, r.Ambiguous
	out := map[string]any{
		"scanned":               r.Scanned,
		"unique_count":          r.UniqueCount,
		"duplicate_count":       r.DuplicateCount,
		"identity_overlap":      r.IdentityOverlap,
		"sampled":               r.Sampled,
		"skipped_models":        r.SkippedModels,
		"note":                  r.Note,
		"merged_group_total":    len(r.MergedGroups),
		"ambiguous_group_total": len(r.Ambiguous),
	}
	if len(merged) > dedupFrontendGroupLimit {
		out["merged_groups_truncated"] = len(merged) - dedupFrontendGroupLimit
		merged = merged[:dedupFrontendGroupLimit]
	}
	if len(amb) > dedupFrontendGroupLimit {
		out["ambiguous_truncated"] = len(amb) - dedupFrontendGroupLimit
		amb = amb[:dedupFrontendGroupLimit]
	}
	out["merged_groups"] = merged
	out["ambiguous"] = amb
	return out
}

// dedupOverlapForRefs 对候选涉及的模型两两求「唯一标识跨模型相同」的条数，取最大值。
// 用 SQL DISTINCT 键统计，不受明细取样上限影响；三个及以上模型共享同一标识时，
// 取最大值比累加更保守，作为重复量下限。
func dedupOverlapForRefs(refs []dedupInstanceRef, models []ModelInfo) int {
	present := map[string]bool{}
	for _, r := range refs {
		present[r.ModelID] = true
	}
	var involved []ModelInfo
	for _, m := range models {
		if present[m.ModelID] && len(dedupSchemaOf(m).uniq) > 0 {
			involved = append(involved, m)
		}
	}
	best := 0
	for _, base := range involved {
		peers := make([]ModelInfo, 0, len(involved)-1)
		for _, p := range involved {
			if p.ModelID != base.ModelID {
				peers = append(peers, p)
			}
		}
		if n, _ := dedupIdentityOverlap(base, peers); n > best {
			best = n
		}
	}
	return best
}

// maybeAutoReviewDuplicates 供 count_model_instances / global_search 调用：
// 候选实例横跨多个模型时自动复核，返回结论（无重复返回 nil）。
func maybeAutoReviewDuplicates(refs []dedupInstanceRef, models []ModelInfo) *DedupReviewReport {
	if len(refs) < 2 {
		return nil
	}
	distinct := map[string]bool{}
	for _, r := range refs {
		distinct[r.ModelID] = true
	}
	if len(distinct) < 2 {
		return nil
	}
	report := reviewInstances(refs, models)
	report.Sampled = dedupRefsTruncated(refs)
	report.IdentityOverlap = dedupOverlapForRefs(refs, models)
	report.finalize()
	if report.DuplicateCount == 0 && len(report.Ambiguous) == 0 {
		return nil
	}
	return report
}

// dedupGlobalOverlapOverview 全库跨模型重复概览：仅取各模型 DISTINCT 唯一键比对，
// 不拉整行数据，用于 count_model_instances 的无关键词分支。
func dedupGlobalOverlapOverview(models []ModelInfo) string {
	keyOwners := map[string]map[string]bool{} // 签名 -> 模型名集合
	for _, m := range models {
		s := dedupSchemaOf(m)
		if len(s.uniq) == 0 {
			continue
		}
		exprs := make([]string, 0, len(s.uniq))
		for _, f := range s.uniq {
			exprs = append(exprs, fmt.Sprintf("COALESCE(data->>%s,'')", sqlStringLiteral(f)))
		}
		rows, err := DB.Query(fmt.Sprintf(`SELECT DISTINCT %s FROM %s WHERE model_definition_id=$1 LIMIT %d`,
			strings.Join(exprs, " || chr(31) || "), quoteIdent(m.TableName), dedupMaxPerModel*4), m.ID)
		if err != nil {
			continue
		}
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				continue
			}
			if strings.ReplaceAll(key, string(rune(31)), "") == "" {
				continue
			}
			sig := strings.Join(s.uniq, ",") + "\x1e" + strings.ToLower(key)
			if keyOwners[sig] == nil {
				keyOwners[sig] = map[string]bool{}
			}
			keyOwners[sig][m.Name] = true
		}
		rows.Close()
	}

	pairs := map[string]int{}
	for _, owners := range keyOwners {
		if len(owners) < 2 {
			continue
		}
		var names []string
		for n := range owners {
			names = append(names, n)
		}
		sort.Strings(names)
		pairs[strings.Join(names, " ↔ ")]++
	}
	if len(pairs) == 0 {
		return ""
	}
	type kv struct {
		k string
		v int
	}
	var lst []kv
	for k, v := range pairs {
		lst = append(lst, kv{k, v})
	}
	sort.Slice(lst, func(i, j int) bool { return lst[i].v > lst[j].v })

	var sb strings.Builder
	sb.WriteString("【跨模型重复概览】以下模型存在唯一标识完全相同的实例，直接把各模型条数相加会重复计数：\n")
	for _, it := range lst {
		sb.WriteString(fmt.Sprintf("- %s: %d 条重复标识\n", it.k, it.v))
	}
	sb.WriteString("需要精确的去重数量时，请调用 dedup_review 工具（传 model_names 限定范围）复核。")
	return sb.String()
}

// toolDedupReview 实现 LLM 可调用的 dedup_review 工具。两种入口：
//  1. items：显式给出 [{"model_name":"主机OS","instance_id":"xxx"}] 候选清单；
//  2. keyword：给关键词，由本工具自行全库捞候选（model_names 可限定范围）。
func toolDedupReview(itemsJSON, keyword string, modelNames []string) (string, *DedupReviewReport) {
	var (
		models []ModelInfo
		refs   []dedupInstanceRef
	)
	keyword = strings.TrimSpace(keyword)

	if strings.TrimSpace(itemsJSON) != "" {
		var items []map[string]any
		if err := json.Unmarshal([]byte(itemsJSON), &items); err != nil {
			return `{"error":"items 不是合法的 JSON 数组"}`, nil
		}
		all, err := getAssistantModelList()
		if err != nil {
			return `{"error":"获取模型列表失败"}`, nil
		}
		models = all
		for _, it := range items {
			iid := strings.TrimSpace(fmt.Sprint(it["instance_id"]))
			if iid == "" || iid == "<nil>" {
				continue
			}
			mn := strings.TrimSpace(fmt.Sprint(it["model_name"]))
			m, ok := resolveModelInfo(mn)
			if !ok {
				continue
			}
			if r, ok := dedupLoadInstance(m, iid); ok {
				refs = append(refs, r)
			}
		}
	} else if keyword != "" || len(modelNames) > 0 {
		var err error
		refs, models, err = dedupCollectByKeyword(keyword, modelNames)
		if err != nil {
			return `{"error":"获取模型列表失败"}`, nil
		}
	}

	if len(refs) == 0 {
		return `{"scanned":0,"unique_count":0,"duplicate_count":0,"note":"没有可用于复核的实例：请提供 items（模型名+实例ID）或 keyword/model_names。"}`, nil
	}

	report := reviewInstances(refs, models)
	report.Sampled = dedupRefsTruncated(refs)
	report.IdentityOverlap = dedupOverlapForRefs(refs, models)
	report.finalize()
	return dedupTextForLLM(report, dedupLLMSampleLimit), report
}

// dedupLLMSampleLimit 回喂 LLM 的明细条数上限：LLM 需要足够样例来向用户交代歧义，
// 但工具结果会被 truncAgentResult 截断，必须控制在几千字节内。
const dedupLLMSampleLimit = 6

// dedupAggregates 只含聚合数字的结论，供嵌入其它工具的返回体使用。
func dedupAggregates(r *DedupReviewReport) map[string]any {
	if r == nil {
		return nil
	}
	return map[string]any{
		"scanned":          r.Scanned,
		"unique_count":     r.UniqueCount,
		"duplicate_count":  r.DuplicateCount,
		"identity_overlap": r.IdentityOverlap,
		"sampled":          r.Sampled,
		"merged_group_cnt": len(r.MergedGroups),
		"ambiguous_group":  len(r.Ambiguous),
		"skipped_models":   r.SkippedModels,
		"note":             r.Note,
	}
}

// dedupTextForLLM 生成回喂 LLM 的结论文本：结论与数字在最前面，明细样例在后，
// 这样即使被 truncAgentResult 截断，丢失的也只是样例而不是作答口径。
func dedupTextForLLM(r *DedupReviewReport, sampleLimit int) string {
	if r == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("【跨模型重复数据复核结论】\n")
	sb.WriteString(fmt.Sprintf("- 参与复核实例数：%d；合并掉的跨模型重复：%d；复核后数量：%d\n",
		r.Scanned, r.DuplicateCount, r.UniqueCount))
	if r.IdentityOverlap > 0 {
		sb.WriteString(fmt.Sprintf("- 唯一标识跨模型相同的记录（SQL 精确统计）：%d\n", r.IdentityOverlap))
	}
	if len(r.SkippedModels) > 0 {
		sb.WriteString(fmt.Sprintf("- 无唯一字段、无法参与去重的模型：%s（这些模型的数量只能各自单独统计）\n",
			strings.Join(r.SkippedModels, "、")))
	}
	sb.WriteString("- 结论：" + r.Note + "\n")

	if len(r.MergedGroups) > 0 {
		perPair := map[string]int{}
		for _, g := range r.MergedGroups {
			perPair[strings.Join(g.Models, " ↔ ")] += 1 + len(g.Merged)
		}
		type kv struct {
			k string
			v int
		}
		var lst []kv
		for k, v := range perPair {
			lst = append(lst, kv{k, v})
		}
		sort.Slice(lst, func(i, j int) bool { return lst[i].v > lst[j].v })
		sb.WriteString("- 已合并的重复数据分布（同一条实体在不同模型的重复登记）：\n")
		for _, it := range lst {
			sb.WriteString(fmt.Sprintf("    · %s：%d 条\n", it.k, it.v))
		}
		n := len(r.MergedGroups)
		if n > sampleLimit {
			n = sampleLimit
		}
		sb.WriteString(fmt.Sprintf("  合并样例（共 %d 组，以下为前 %d 组）：\n", len(r.MergedGroups), n))
		for _, g := range r.MergedGroups[:n] {
			var from []string
			for _, m := range g.Merged {
				from = append(from, fmt.Sprintf("%s(%s)", m.ModelName, m.Label))
			}
			sb.WriteString(fmt.Sprintf("    · %s：保留 %s(%s)，合并 %s；比对字段[%s]\n",
				g.Key, g.Kept.ModelName, g.Kept.Label, strings.Join(from, "、"), strings.Join(g.Compared, "、")))
			if len(g.Gaps) > 0 {
				var gs []string
				for _, gp := range g.Gaps {
					gs = append(gs, fmt.Sprintf("%s 在「%s」中为空", gp.Label, gp.MissingIn))
				}
				sb.WriteString("      提示：两边记录完整度不同 —— " + strings.Join(gs, "；") + "\n")
			}
		}
	}

	if len(r.Ambiguous) > 0 {
		n := len(r.Ambiguous)
		if n > sampleLimit {
			n = sampleLimit
		}
		sb.WriteString(fmt.Sprintf("- 【歧义·未合并】共 %d 组唯一标识相同但不能确认为同一条数据，以下为前 %d 组，必须在回答中向用户说明：\n",
			len(r.Ambiguous), n))
		for _, g := range r.Ambiguous[:n] {
			var who []string
			for _, ins := range g.Instances {
				who = append(who, fmt.Sprintf("%s(%s)", ins.ModelName, ins.Label))
			}
			sb.WriteString(fmt.Sprintf("    · %s：%s —— %s\n", g.Key, strings.Join(who, " 与 "), g.Reason))
			for _, d := range g.DiffFields {
				var names []string
				for k := range d.Values {
					names = append(names, k)
				}
				// 按模型名排序，保证同样的输入得到同样的提示文本
				sort.Strings(names)
				var pairs []string
				for _, k := range names {
					pairs = append(pairs, fmt.Sprintf("%s=%q", k, d.Values[k]))
				}
				sb.WriteString(fmt.Sprintf("        字段「%s」取值不一致：%s\n", d.Label, strings.Join(pairs, " vs ")))
			}
			if len(g.Skipped) > 0 {
				var ss []string
				for _, s := range g.Skipped {
					ss = append(ss, fmt.Sprintf("%s(%s)", s.Label, s.Reason))
				}
				sb.WriteString("        未纳入比对的字段：" + strings.Join(ss, "、") + "\n")
			}
		}
		if len(r.Ambiguous) > n {
			sb.WriteString(fmt.Sprintf("    （另有 %d 组歧义未展开，完整清单已推送前端展示）\n", len(r.Ambiguous)-n))
		}
	}
	return sb.String()
}
