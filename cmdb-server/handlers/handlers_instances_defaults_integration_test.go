//go:build withdefaultsint

package handlers

// 真实库集成测试（默认不参与 go test，需要显式开启）：
//
//	WITHDEFAULTS_DB_DSN='postgres://user:pwd@127.0.0.1:5432/jyjj?sslmode=disable' \
//	go test -tags withdefaultsint ./handlers/ -run TestWithDefaults -v
//
// 覆盖的是「接线」而不是纯函数：列表 / 详情 / 关系候选项接口是否真的读了 with_defaults 参数、
// 是否拿到了当前模型定义的字段集合去补齐。用例全程只读，不写任何业务数据。
//
// 断言不依赖具体条数与具体字段名（数据随同步变化），只锁三条：
//  1. 开了开关后，模型定义里的每个字段名都必须出现在返回的 data 键集合里；
//  2. 补齐真的生效——被选中的模型确实存在缺键记录，开启后至少新增了一个键；
//  3. 只增不改——原来就有值的字段，开与不开两次请求得到的值完全一致。

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/lib/pq"
)

func setupWithDefaultsDB(t *testing.T) {
	t.Helper()
	dsn := os.Getenv("WITHDEFAULTS_DB_DSN")
	if dsn == "" {
		t.Skip("未设置 WITHDEFAULTS_DB_DSN，跳过 with_defaults 的真实库测试")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping 失败: %v", err)
	}
	DB = db
	t.Cleanup(func() { db.Close() })
}

type sparseCandidate struct {
	defID     string
	tableName string // 已带标识符引号的实例物理表名
	fields    []string
	sparse    int // 抽样 20 行里「至少缺一个定义字段键」的行数
}

// pickModelWithSparseData 优先挑一个真的有稀疏记录的模型：
// 若随机挑到一个所有键都齐的模型，上面的断言会「空过」，测试就失去意义了。
func pickModelWithSparseData(t *testing.T) sparseCandidate {
	t.Helper()
	rows, err := DB.Query(`SELECT id, fields FROM model_settings ORDER BY updated_at DESC`)
	if err != nil {
		t.Fatalf("读取模型定义失败: %v", err)
	}
	var cands []sparseCandidate
	for rows.Next() {
		var id string
		var fieldsRaw []byte
		if err := rows.Scan(&id, &fieldsRaw); err != nil {
			continue
		}
		var names []string
		for _, raw := range parseFields(fieldsRaw) {
			f, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if name := toStr(f["name"]); name != "" {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			cands = append(cands, sparseCandidate{defID: id, fields: names})
		}
	}
	rows.Close()
	if len(cands) == 0 {
		t.Skip("库里没有可用的模型定义，跳过")
	}

	for i, c := range cands {
		ms, err := getModelSettingByID(context.Background(), c.defID)
		if err != nil {
			continue
		}
		// 模型可能还没有实例物理表（新建/刚导入）。GetPerInstanceTableName 已带标识符引号，
		// 直接喂给 to_regclass 才能保住大小写混合的表名。
		tableName := GetPerInstanceTableName(ms)
		var regname sql.NullString
		if err := DB.QueryRow(`SELECT to_regclass($1)`, tableName).Scan(&regname); err != nil || !regname.Valid {
			continue
		}
		// data ?& text[] = 是否包含全部给定键；取反即「至少缺一个键」
		var sparse int
		err = DB.QueryRow("SELECT count(*) FROM (SELECT data FROM "+tableName+" LIMIT 20) s WHERE NOT (s.data ?& $1::text[])",
			pq.Array(c.fields)).Scan(&sparse)
		if err != nil {
			continue
		}
		cands[i].sparse = sparse
		cands[i].tableName = tableName
		if sparse > 0 {
			return cands[i]
		}
	}
	// 没有任何缺键记录：返回第一个有实例的模型，让用例以「键集合恒定」这一条兜底断言
	for i, c := range cands {
		var n int
		ms, err := getModelSettingByID(context.Background(), c.defID)
		if err != nil {
			continue
		}
		tn := GetPerInstanceTableName(ms)
		if err := DB.QueryRow("SELECT count(*) FROM " + tn).Scan(&n); err == nil && n > 0 {
			cands[i].tableName = tn
			return cands[i]
		}
	}
	t.Skip("库里没有带实例的模型，跳过")
	return sparseCandidate{}
}

// pickSparseInstanceID 直接按物理表挑一条「确实缺键」的实例给详情用例，
// 不能靠列表接口的第一条——排序最新的那条往往刚好是键齐全的，那样断言会空过。
func pickSparseInstanceID(t *testing.T, c sparseCandidate) string {
	t.Helper()
	if c.tableName == "" {
		return ""
	}
	var id string
	err := DB.QueryRow("SELECT id FROM "+c.tableName+" WHERE NOT (data ?& $1::text[]) LIMIT 1",
		pq.Array(c.fields)).Scan(&id)
	if err != nil {
		return ""
	}
	return id
}

func listInstances(t *testing.T, query string) []map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/model-instances?"+query, nil)
	rr := httptest.NewRecorder()
	// 直接调 handler，绕开 WithPermission（与仓库里其它 handler 级用例一致）
	ListModelInstances(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("列表接口返回 %d: %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v (%s)", err, rr.Body.String())
	}
	if len(resp.Items) == 0 {
		t.Skip("没有查到实例，跳过")
	}
	return resp.Items
}

func dataOf(t *testing.T, item map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(item["data"])
	if err != nil {
		t.Fatalf("序列化 data 失败: %v", err)
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("data 不是对象: %s", raw)
	}
	return data
}

func TestWithDefaultsListFillsModelFields(t *testing.T) {
	setupWithDefaultsDB(t)
	cand := pickModelWithSparseData(t)
	t.Logf("使用模型 %s：%d 个定义字段，抽样 20 行中 %d 行存在缺键", cand.defID, len(cand.fields), cand.sparse)
	if cand.sparse == 0 {
		t.Skip("库中没有稀疏记录，with_defaults 的补齐效果无法在此数据上验证")
	}

	plain := listInstances(t, "model_definition_id="+cand.defID+"&per_page=5")
	filled := listInstances(t, "model_definition_id="+cand.defID+"&per_page=5&with_defaults=1")
	if len(plain) != len(filled) {
		// 库里可能正被采集/导入任务并发写入，两次请求拿到不同记录集；此时只比对交集
		t.Logf("两次请求条数不同(%d vs %d)，库中存在并发写入，按实例 ID 取交集比对", len(plain), len(filled))
	}

	plainByID := map[string]map[string]any{}
	for _, it := range plain {
		if id, _ := it["id"].(string); id != "" {
			plainByID[id] = dataOf(t, it)
		}
	}

	addedTotal, checked := 0, 0
	for _, it := range filled {
		id, _ := it["id"].(string)
		data := dataOf(t, it)

		for _, name := range cand.fields {
			if _, ok := data[name]; !ok {
				t.Errorf("实例 %s 的 data 缺少模型定义字段 %q（键=%v）", shortInstanceIDForTest(id), name, dataKeys(data))
			}
		}
		base, ok := plainByID[id]
		if !ok {
			// 并发写入新增的记录，两次请求不一致，跳过只增不改的比对
			continue
		}
		checked++
		// 只增不改
		for k, v := range base {
			got, exists := data[k]
			if !exists {
				t.Errorf("开启补齐后原本存在的键 %q 消失了", k)
				continue
			}
			if !jsonEqual(v, got) {
				t.Errorf("已有值被改写: %q %#v -> %#v", k, v, got)
			}
		}
		if len(data) < len(base) {
			t.Errorf("实例 %s 键数反而变少: %d -> %d", shortInstanceIDForTest(id), len(base), len(data))
		}
		addedTotal += len(data) - len(base)
	}
	if checked == 0 {
		t.Skip("两次请求没有对齐的任何记录（并发写入），跳过补齐效果断言")
	}
	if addedTotal == 0 {
		t.Errorf("抽样 20 行里有 %d 行缺键，但补齐后一个键都没新增，接线可能失效", cand.sparse)
	}
}

func TestWithDefaultsDetailFillsModelFields(t *testing.T) {
	setupWithDefaultsDB(t)
	cand := pickModelWithSparseData(t)
	// 专门挑一条「确实缺键」的实例：用列表第一条的话可能刚好是齐全的，补齐效果测不出来
	id := pickSparseInstanceID(t, cand)
	sparsePick := id != ""
	if id == "" {
		items := listInstances(t, "model_definition_id="+cand.defID+"&per_page=1")
		id, _ = items[0]["id"].(string)
	}
	if id == "" {
		t.Skip("拿不到实例 ID，跳过")
	}

	// 详情接口的路径参数走 mux.Vars，必须经过 router 分发；直接调 handler 取不到 id
	router := mux.NewRouter()
	router.HandleFunc("/api/model-instances/{id}", GetModelInstance)

	getDetail := func(query string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/model-instances/"+id+"?"+query, nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("详情接口返回 %d: %s", rr.Code, rr.Body.String())
		}
		var body struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatalf("解析详情失败: %v (%s)", err, rr.Body.String())
		}
		if body.Data == nil {
			t.Fatal("详情响应里没有 data 对象")
		}
		return body.Data
	}

	plain := getDetail("")
	filled := getDetail("with_defaults=1")
	for _, name := range cand.fields {
		if _, ok := filled[name]; !ok {
			t.Errorf("详情 data 缺少模型定义字段 %q（键=%v）", name, dataKeys(filled))
		}
	}
	for k, v := range plain {
		got, ok := filled[k]
		if !ok {
			t.Errorf("开启补齐后原本存在的键 %q 消失了", k)
			continue
		}
		if !jsonEqual(v, got) {
			t.Errorf("已有值被改写: %q %#v -> %#v", k, v, got)
		}
	}
	if len(filled) < len(plain) {
		t.Errorf("补齐后键数不应减少: %d -> %d", len(plain), len(filled))
	}
	if sparsePick && len(filled) == len(plain) {
		t.Errorf("选中的是缺键实例，但详情补齐后键数没变（plain=%d filled=%d），接线可能失效", len(plain), len(filled))
	}
}

func TestWithDefaultsRelationOptionsFillModelFields(t *testing.T) {
	setupWithDefaultsDB(t)
	cand := pickModelWithSparseData(t)

	// 候选项接口不分页、一次返回该模型全部实例，比对时按 instance_id 对齐，只抽前 20 条
	fetch := func(query string) map[string]map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/model-instances/meta/relation-options?"+query, nil)
		rr := httptest.NewRecorder()
		RelationOptions(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("候选项接口返回 %d: %s", rr.Code, rr.Body.String())
		}
		var resp struct {
			Options []struct {
				InstanceID string          `json:"instance_id"`
				Data       json.RawMessage `json:"data"`
			} `json:"options"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("解析候选项失败: %v", err)
		}
		if len(resp.Options) == 0 {
			t.Skip("该模型没有候选实例，跳过")
		}
		byID := map[string]map[string]any{}
		for _, o := range resp.Options {
			var data map[string]any
			if err := json.Unmarshal(o.Data, &data); err != nil {
				t.Fatalf("候选项 data 不是对象: %v", err)
			}
			byID[o.InstanceID] = data
		}
		return byID
	}

	plain := fetch("model_definition_id=" + cand.defID)
	filled := fetch("model_definition_id=" + cand.defID + "&with_defaults=1")
	if len(plain) != len(filled) {
		t.Logf("两次请求候选项数量不同(%d vs %d)，库中存在并发写入，按 instance_id 取交集比对", len(plain), len(filled))
	}

	added, checked := 0, 0
	for id, data := range filled {
		if checked >= 20 {
			break
		}
		for _, name := range cand.fields {
			if _, ok := data[name]; !ok {
				t.Errorf("候选项 %s 的 data 缺少模型定义字段 %q（键=%v）", shortInstanceIDForTest(id), name, dataKeys(data))
			}
		}
		base, ok := plain[id]
		if !ok {
			// 并发写入导致两次候选项集不一致，跳过该条
			continue
		}
		checked++
		for k, v := range base {
			got, exists := data[k]
			if !exists {
				t.Errorf("开启补齐后原本存在的键 %q 消失了", k)
				continue
			}
			if !jsonEqual(v, got) {
				t.Errorf("已有值被改写: %q %#v -> %#v", k, v, got)
			}
		}
		added += len(data) - len(base)
	}
	if checked == 0 {
		t.Skip("两次请求没有对齐的任何候选项（并发写入），跳过补齐效果断言")
	}
	if added == 0 {
		t.Errorf("该模型存在缺键记录，但候选项补齐后一个键都没新增，接线可能失效")
	}
}

// 候选项接口的标签来自关系字段的展示字段：补齐只会新增缺失键，
// 因此开启前后同一批候选项的 label 必须完全一致（不能让补齐把显示名改成空值）。
func TestWithDefaultsRelationOptionsKeepsLabels(t *testing.T) {
	setupWithDefaultsDB(t)
	cand := pickModelWithSparseData(t)

	labels := func(query string) map[string]string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/model-instances/meta/relation-options?"+query, nil)
		rr := httptest.NewRecorder()
		RelationOptions(rr, req)
		var resp struct {
			Options []struct {
				InstanceID string `json:"instance_id"`
				Label      string `json:"label"`
			} `json:"options"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("解析候选项失败: %v", err)
		}
		out := map[string]string{}
		for _, o := range resp.Options {
			out[o.InstanceID] = o.Label
		}
		return out
	}

	base := labels("model_definition_id=" + cand.defID)
	got := labels("model_definition_id=" + cand.defID + "&with_defaults=1")
	if len(base) == 0 {
		t.Skip("该模型没有候选实例，跳过")
	}
	if len(base) != len(got) {
		t.Logf("两次请求候选项数量不同(%d vs %d)，库中存在并发写入，只比对交集", len(base), len(got))
	}
	for id, label := range base {
		v, ok := got[id]
		if !ok {
			continue
		}
		if v != label {
			t.Errorf("候选项 %s 的 label 被改动: %q -> %q", shortInstanceIDForTest(id), label, v)
		}
	}
}

func shortInstanceIDForTest(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func dataKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func jsonEqual(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// 实例接口返回的可读性伴生字段：外部脚本只拿 uuid 无法直接使用，
// 列表 / 详情都必须同时给出模型的英文标识与显示名，且 username 不能为空。
func TestInstanceReadableFields(t *testing.T) {
	setupWithDefaultsDB(t)
	cand := pickModelWithSparseData(t)

	var wantModelID, wantModelName string
	if err := DB.QueryRow(`SELECT model_id, name FROM model_settings WHERE id=$1`, cand.defID).
		Scan(&wantModelID, &wantModelName); err != nil {
		t.Fatalf("读取模型定义失败: %v", err)
	}

	assertFields := func(where string, item map[string]any) {
		t.Helper()
		gotID, _ := item["model_id"].(string)
		gotName, _ := item["model_name"].(string)
		if gotID != wantModelID {
			t.Errorf("%s model_id = %q, 期望 %q", where, gotID, wantModelID)
		}
		if gotName != wantModelName {
			t.Errorf("%s model_name = %q, 期望 %q", where, gotName, wantModelName)
		}
		// uuid 必须原样保留：前端筛选/编辑/批量操作都依赖它
		if got, _ := item["model_definition_id"].(string); got != cand.defID {
			t.Errorf("%s model_definition_id 被改动了: %q", where, got)
		}
		if uname, _ := item["username"].(string); strings.TrimSpace(uname) == "" {
			t.Errorf("%s username 为空，用户可读名没解析出来（user_id=%v）", where, item["user_id"])
		}
	}

	for _, item := range listInstances(t, "model_definition_id="+cand.defID+"&per_page=3") {
		assertFields("列表", item)
	}

	id, _ := listInstances(t, "model_definition_id="+cand.defID+"&per_page=1")[0]["id"].(string)
	if id == "" {
		t.Skip("拿不到实例 ID，跳过详情断言")
	}
	router := mux.NewRouter()
	router.HandleFunc("/api/model-instances/{id}", GetModelInstance)
	req := httptest.NewRequest(http.MethodGet, "/api/model-instances/"+id, nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("详情接口返回 %d: %s", rr.Code, rr.Body.String())
	}
	var detail map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &detail); err != nil {
		t.Fatalf("解析详情失败: %v", err)
	}
	assertFields("详情", detail)
}

// users 表里查不到的 user_id（历史导入/校验残留）不应返回空用户名：
// SQL 用 COALESCE(NULLIF(u.username,”), t.user_id) 兜底成 id 本身。
func TestInstanceUsernameFallsBackToID(t *testing.T) {
	setupWithDefaultsDB(t)

	var userID, defID string
	err := DB.QueryRow(`
		SELECT i.user_id, i.model_definition_id
		FROM model_instance_index i
		LEFT JOIN users u ON u.id = i.user_id
		WHERE u.id IS NULL AND i.user_id <> ''
		LIMIT 1`).Scan(&userID, &defID)
	if err != nil {
		t.Skip("库里没有 user_id 查不到用户的实例，跳过兜底断言")
	}
	// 该模型可能已被删除，接口只认仍然存在的模型定义
	var exists bool
	if err := DB.QueryRow(`SELECT count(*) > 0 FROM model_settings WHERE id=$1`, defID).Scan(&exists); err != nil || !exists {
		t.Skip("孤儿实例所属模型已不存在，接口取不到，跳过")
	}
	for _, item := range listInstances(t, "model_definition_id="+defID+"&per_page=50") {
		if item["user_id"] != userID {
			continue
		}
		if uname, _ := item["username"].(string); uname != userID {
			t.Errorf("查不到用户时 username 应兜底为 user_id，got %q", uname)
		}
		return
	}
	t.Skipf("抽样里没有命中孤儿 user_id %s 的记录", userID)
}
