//go:build dedupint

package handlers

// 真实库集成测试：默认不参与常规 go test，需要显式开启
//
//	DEDUP_DB_DSN='postgres://user:pwd@127.0.0.1:5432/jyjj?sslmode=disable' \
//	go test -tags dedupint ./handlers/ -run TestDedupRealData -v
//
// 断言的是「规则在真实数据上的行为」，而不是具体条数：条数会随同步变化，
// 但「采集时间/同名不同型/关联字段不得阻止合并、真实字段冲突必须提示」这条口径不能退让。

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	_ "github.com/lib/pq"
)

func setupRealDB(t *testing.T) {
	t.Helper()
	dsn := os.Getenv("DEDUP_DB_DSN")
	if dsn == "" {
		t.Skip("未设置 DEDUP_DB_DSN，跳过真实库复核测试")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	if err := db.Ping(); err != nil {
		t.Fatalf("ping 失败: %v", err)
	}
	DB = db
	t.Cleanup(func() { db.Close() })
}

func modelByName(t *testing.T, models []ModelInfo, name string) (ModelInfo, bool) {
	t.Helper()
	for _, m := range models {
		if m.Name == name {
			return m, true
		}
	}
	return ModelInfo{}, false
}

// reviewPair 把 base 模型与其对端模型的候选拉到一起复核，返回结论与精确的身份重叠数。
func reviewPair(t *testing.T, models []ModelInfo, baseName, peerName string) (*DedupReviewReport, int) {
	t.Helper()
	base, ok := modelByName(t, models, baseName)
	if !ok {
		t.Skipf("库中不存在模型 %s", baseName)
	}
	peer, ok := modelByName(t, models, peerName)
	if !ok {
		t.Skipf("库中不存在模型 %s", peerName)
	}
	bu := dedupSchemaOf(base).uniq
	pu := dedupSchemaOf(peer).uniq
	if !dedupSameUniqueSchema(bu, pu) {
		t.Skipf("%s 与 %s 唯一字段集合不同（%v vs %v），按设计不比对", baseName, peerName, bu, pu)
	}
	overlap, _ := dedupIdentityOverlap(base, []ModelInfo{peer})
	baseRefs := dedupCollectFromModel(base, "%")
	peerRefs := dedupCollectByPeers(peer, baseRefs)
	t.Logf("%s=%d 条(取样上限%d) / %s 命中 %d 条 / SQL 精确身份重叠 %d 条",
		baseName, len(baseRefs), dedupMaxPerModel, peerName, len(peerRefs), overlap)
	if len(peerRefs) == 0 {
		t.Fatalf("%s 与 %s 应存在同标识数据，但按唯一键没捞到对端记录", baseName, peerName)
	}
	refs := append(append([]dedupInstanceRef{}, baseRefs...), peerRefs...)
	report := reviewInstances(refs, models)
	report.IdentityOverlap = overlap
	report.Sampled = dedupRefsTruncated(refs)
	report.finalize()
	return report, overlap
}

// firstAmbiguitySummary 打印首个歧义组的关键信息，避免把整份报告（几十 KB）灌进测试日志。
func firstAmbiguitySummary(r *DedupReviewReport) string {
	if len(r.Ambiguous) == 0 {
		return "（无）"
	}
	g := r.Ambiguous[0]
	var ds []string
	for _, d := range g.DiffFields {
		var vs []string
		for k, v := range d.Values {
			vs = append(vs, fmt.Sprintf("%s=%q", k, truncateDedup(v, 40)))
		}
		sort.Strings(vs)
		ds = append(ds, d.Label+"("+strings.Join(vs, " vs ")+")")
	}
	return fmt.Sprintf("key=%s 冲突字段=%s", g.Key, strings.Join(ds, "; "))
}

func TestDedupRealDataHostVsVM(t *testing.T) {
	setupRealDB(t)
	models, err := getAssistantModelList()
	if err != nil {
		t.Fatalf("读取模型列表失败: %v", err)
	}
	report, overlap := reviewPair(t, models, "主机OS", "虚拟机")

	t.Logf("结论: scanned=%d merged=%d unique=%d 合并组=%d 歧义组=%d sampled=%v",
		report.Scanned, report.DuplicateCount, report.UniqueCount, len(report.MergedGroups), len(report.Ambiguous), report.Sampled)

	// 核心回归点： createTime 各模型不同、type 同名不同型，这两类差异过去让 684 条重复一条都合不掉
	if report.DuplicateCount == 0 {
		t.Fatalf("已知存在同 uuid 的重复主机，复核必须能合并；实际歧义组 %d 个，首个歧义明细：%s",
			len(report.Ambiguous), firstAmbiguitySummary(report))
	}
	if report.DuplicateCount > overlap {
		t.Fatalf("合并数(%d)不应超过唯一标识重叠数(%d)，说明比对把不同实体合到了一起", report.DuplicateCount, overlap)
	}
	if report.UniqueCount >= report.Scanned {
		t.Fatalf("去重后数量应小于原始相加: scanned=%d unique=%d", report.Scanned, report.UniqueCount)
	}
	// 采集时间这类被排除的字段必须对用户可见
	seenSkipReason := false
	for _, g := range report.MergedGroups {
		for _, s := range g.Skipped {
			if strings.Contains(s.Reason, "采集") || strings.Contains(s.Reason, "类型不同") {
				seenSkipReason = true
			}
		}
		if len(g.Compared) == 0 {
			t.Fatal("合并组必须记录实际比对了哪些字段")
		}
	}
	if !seenSkipReason && !report.Sampled {
		t.Fatal("被排除的比对字段应向用户说明原因")
	}
	t.Logf("给 LLM 的结论文本:\n%s", dedupTextForLLM(report, 2))
}

func TestDedupRealDataESXiVsHostBase(t *testing.T) {
	setupRealDB(t)
	models, err := getAssistantModelList()
	if err != nil {
		t.Fatalf("读取模型列表失败: %v", err)
	}
	report, overlap := reviewPair(t, models, "ESXi主机", "宿主机")
	t.Logf("结论: scanned=%d merged=%d unique=%d 合并组=%d 歧义组=%d",
		report.Scanned, report.DuplicateCount, report.UniqueCount, len(report.MergedGroups), len(report.Ambiguous))

	// ESXi/宿主机 的差异只有：采集时间、单边为空的 name/datacenter_id、顺序不同的关联字段
	// 这三类都不该阻止合并，所以这一对模型应当全量合掉。
	if report.DuplicateCount == 0 {
		t.Fatalf("ESXi主机 与 宿主机 应当可以合并，实际未能合并；首个歧义：%s", firstAmbiguitySummary(report))
	}
	if len(report.Ambiguous) != 0 {
		t.Fatalf("ESXi主机 与 宿主机 不存在真实字段冲突，不应报歧义；首个歧义：%s", firstAmbiguitySummary(report))
	}
	if report.DuplicateCount != overlap && !report.Sampled {
		t.Logf("提示: 合并 %d 条与身份重叠 %d 条不一致，请复核取数范围", report.DuplicateCount, overlap)
	}
}

// 全库概览必须把跨模型重复点名出来，且不能把无关模型误判为重复。
func TestDedupRealDataGlobalOverview(t *testing.T) {
	setupRealDB(t)
	models, err := getAssistantModelList()
	if err != nil {
		t.Fatalf("读取模型列表失败: %v", err)
	}
	overview := dedupGlobalOverlapOverview(models)
	t.Logf("概览输出:\n%s", overview)
	if overview == "" {
		t.Fatal("已知存在跨模型重复，概览不应为空")
	}
	for _, want := range []string{"主机OS", "虚拟机"} {
		if !strings.Contains(overview, want) {
			t.Fatalf("概览应点名 %s, got:\n%s", want, overview)
		}
	}
}

// TestDedupRealDataToolEntryPoint 走 LLM 实际调用的入口（dedup_review 工具），
// 校验回喂文本不会被 truncAgentResult 截掉结论、前端载荷字段齐全。
func TestDedupRealDataToolEntryPoint(t *testing.T) {
	setupRealDB(t)

	text, report := toolDedupReview("", "", []string{"主机OS", "虚拟机"})
	if report == nil {
		t.Fatalf("工具应给出复核结论, got text=%s", text)
	}
	t.Logf("scanned=%d merged=%d unique=%d overlap=%d 歧义组=%d",
		report.Scanned, report.DuplicateCount, report.UniqueCount, report.IdentityOverlap, len(report.Ambiguous))

	// 回喂 LLM 的文本必须完整留在 truncAgentResult 的预算内，且结论在最前面
	if len(text) >= agentToolResultLimit {
		t.Fatalf("回喂文本 %d 字节会被截断，需收紧样例上限", len(text))
	}
	if !strings.HasPrefix(text, "【跨模型重复数据复核结论】") {
		t.Fatalf("结论应开头即出现, got: %.80s", text)
	}
	for _, want := range []string{"真实数量", "主机OS", "虚拟机"} {
		if !strings.Contains(text, want) {
			t.Fatalf("回喂文本缺少 %q:\n%s", want, text)
		}
	}

	// 前端载荷：聚合数字 + 明细组，且组数不超过上限
	payload := dedupReportForFrontend(report)
	for _, k := range []string{"scanned", "unique_count", "duplicate_count", "identity_overlap",
		"merged_group_total", "ambiguous_group_total", "merged_groups", "ambiguous", "note"} {
		if _, ok := payload[k]; !ok {
			t.Fatalf("前端载荷缺少字段 %q", k)
		}
	}
	mergedShown := payload["merged_groups"].([]dedupMergedGroup)
	if len(mergedShown) > dedupFrontendGroupLimit {
		t.Fatalf("合并组超出前端上限: %d", len(mergedShown))
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("前端载荷序列化失败: %v", err)
	}
	t.Logf("前端载荷 %d 字节（明细组 %d/%d）", len(raw), len(mergedShown), report.DuplicateCount)

	// 嵌入其它工具返回体的聚合数字
	agg := dedupAggregates(report)
	if agg["unique_count"] != report.UniqueCount || agg["duplicate_count"] != report.DuplicateCount {
		t.Fatalf("聚合数字与结论不一致: %+v", agg)
	}
}
