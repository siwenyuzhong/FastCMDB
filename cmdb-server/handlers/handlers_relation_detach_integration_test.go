//go:build detachint

package handlers

// 真实库集成测试：默认不参与常规 go test，需要显式开启
//
//	DETACH_DB_DSN='postgres://user:pwd@127.0.0.1:5432/cmdb_detach_test?sslmode=disable' \
//	go test -tags detachint ./handlers/ -run TestDetachRelation -v
//
// 覆盖 B 侧删除关联关系的三条口径：
//  1. 源关系还在、关系下还有数据   -> 拦截，提示先清理数据，且不能改动任何东西；
//  2. 源关系还在、关系下已无数据   -> 需要二次确认，确认后两侧字段一起删除；
//  3. 源关系已不存在（历史脏数据） -> 允许删除，并把 B 侧残留的关联数据一起清掉。

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	_ "github.com/lib/pq"
)

const (
	detachSourceRowID = "aaaaaaaa-0000-0000-0000-000000000001"
	detachTargetRowID = "bbbbbbbb-0000-0000-0000-000000000002"
	detachSourceCode  = "DetachCluster"
	detachTargetCode  = "DetachHost"
	detachForwardName = "assoc_host"
	detachInverseName = "inverse_kljmnopq_assoc_host"
	detachUserID      = "tester"
)

func setupDetachDB(t *testing.T) {
	t.Helper()
	dsn := os.Getenv("DETACH_DB_DSN")
	if dsn == "" {
		t.Skip("未设置 DETACH_DB_DSN，跳过解除关联关系的真实库测试")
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

	// 自包含：全新临时库里还没有模型配置表时也要能跑（列与生产库保持一致，否则用例插入会失败）
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS model_settings (
		id TEXT PRIMARY KEY, user_id TEXT NOT NULL, model_id TEXT NOT NULL, name TEXT NOT NULL,
		description TEXT DEFAULT '', category TEXT DEFAULT '', fields JSONB DEFAULT '[]'::jsonb,
		created_at TIMESTAMPTZ DEFAULT NOW(), updated_at TIMESTAMPTZ DEFAULT NOW(),
		category_l1 TEXT DEFAULT '', approval_enabled BOOLEAN DEFAULT FALSE,
		approver_ids JSONB DEFAULT '[]'::jsonb, category_l3 TEXT DEFAULT '',
		is_hidden BOOLEAN DEFAULT FALSE, null_alert BOOLEAN DEFAULT FALSE,
		null_alert_fields JSONB DEFAULT '[]'::jsonb, notify_config_ids JSONB DEFAULT '[]'::jsonb,
		null_alert_mode VARCHAR(20) DEFAULT 'repeat')`); err != nil {
		t.Fatalf("准备 model_settings 失败: %v", err)
	}
}

// seedDetachModels 每次重建两个模型与它们的实例表，保证用例之间互不污染。
// hasForward=false 时，源模型里已经没有正向关系字段（对应「A 已删除、B 还留着」的历史脏数据）。
func seedDetachModels(t *testing.T, hasForward bool, sourceData, targetData []string) {
	t.Helper()

	forwardField := map[string]any{"id": "", "name": "status", "type": "string"}
	if hasForward {
		forwardField = map[string]any{
			"id":   "field-detach-1",
			"name": detachForwardName,
			"type": "relation",
			"relation": map[string]any{
				"model_id":       detachTargetRowID,
				"relation_type":  "oneToMany",
				"auto_generated": false,
			},
		}
	}
	sourceFields, err := json.Marshal([]any{
		forwardField,
		map[string]any{"id": "field-status", "name": "status", "type": "string"},
	})
	if err != nil {
		t.Fatal(err)
	}
	targetFields, err := json.Marshal([]any{
		map[string]any{"id": "field-status", "name": "status", "type": "string"},
		map[string]any{
			"id":   "inverse-field-detach-1",
			"name": detachInverseName,
			"type": "relation",
			"relation": map[string]any{
				"model_id":          detachSourceRowID,
				"relation_type":     "manyToOne",
				"auto_generated":    true,
				"source_model_id":   detachSourceRowID,
				"source_field_id":   "field-detach-1",
				"source_field_name": detachForwardName,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	mustExec(t, `DELETE FROM model_settings WHERE id IN ($1,$2)`, detachSourceRowID, detachTargetRowID)
	mustExec(t, `
		INSERT INTO model_settings (id, user_id, model_id, name, fields, null_alert_fields)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		detachSourceRowID, detachUserID, detachSourceCode, "解除关系测试-集群", sourceFields, `["`+detachForwardName+`"]`)
	mustExec(t, `
		INSERT INTO model_settings (id, user_id, model_id, name, fields, null_alert_fields)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		detachTargetRowID, detachUserID, detachTargetCode, "解除关系测试-宿主机", targetFields, `["`+detachInverseName+`","status"]`)

	mustExec(t, `DROP TABLE IF EXISTS "`+detachSourceCode+`_instances"`)
	mustExec(t, `DROP TABLE IF EXISTS "`+detachTargetCode+`_instances"`)
	mustExec(t, `CREATE TABLE "`+detachSourceCode+`_instances" (id TEXT PRIMARY KEY, user_id TEXT, model_definition_id TEXT, data JSONB DEFAULT '{}')`)
	mustExec(t, `CREATE TABLE "`+detachTargetCode+`_instances" (id TEXT PRIMARY KEY, user_id TEXT, model_definition_id TEXT, data JSONB DEFAULT '{}')`)

	for i, raw := range sourceData {
		mustExec(t, `INSERT INTO "`+detachSourceCode+`_instances"(id,user_id,model_definition_id,data) VALUES ($1,$2,$3,$4::jsonb)`,
			detachInstanceID("s", i), detachSourceRowID, detachSourceRowID, raw)
	}
	for i, raw := range targetData {
		mustExec(t, `INSERT INTO "`+detachTargetCode+`_instances"(id,user_id,model_definition_id,data) VALUES ($1,$2,$3,$4::jsonb)`,
			detachInstanceID("t", i), detachTargetRowID, detachTargetRowID, raw)
	}
}

func detachInstanceID(prefix string, i int) string {
	return fmt.Sprintf("%s%d", prefix, i)
}

func mustExec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := DB.Exec(query, args...); err != nil {
		t.Fatalf("执行失败: %v\nSQL: %s", err, query)
	}
}

func callDetachRaw(t *testing.T, modelID string, body map[string]any) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "/api/models/"+modelID+"/relation-fields/detach", strings.NewReader(string(raw)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-User-ID", detachUserID)
	r = mux.SetURLVars(r, map[string]string{"id": modelID})
	w := httptest.NewRecorder()

	DetachModelRelationField(w, r)

	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func callDetach(t *testing.T, modelID string, body map[string]any) map[string]any {
	t.Helper()
	code, out := callDetachRaw(t, modelID, body)
	if code != http.StatusOK {
		t.Fatalf("HTTP %d: %v", code, out)
	}
	return out
}

func fieldNamesOf(t *testing.T, rowID string) []string {
	t.Helper()
	var raw []byte
	if err := DB.QueryRow(`SELECT fields FROM model_settings WHERE id=$1`, rowID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var fields []map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range fields {
		if name, _ := f["name"].(string); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func alertFieldsOf(t *testing.T, rowID string) string {
	t.Helper()
	var raw []byte
	if err := DB.QueryRow(`SELECT null_alert_fields FROM model_settings WHERE id=$1`, rowID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

func countRowsWithKey(t *testing.T, table, field string) int {
	t.Helper()
	var n int
	q := `SELECT COUNT(*) FROM "` + table + `_instances" WHERE data -> $1 IS NOT NULL AND CASE
			WHEN jsonb_typeof(data -> $1) = 'array' THEN jsonb_array_length(data -> $1) > 0
			WHEN jsonb_typeof(data -> $1) = 'string' THEN btrim(data ->> $1) <> ''
			ELSE FALSE END`
	if err := DB.QueryRow(q, field).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func keyPresent(t *testing.T, table, field string) bool {
	t.Helper()
	var n int
	if err := DB.QueryRow(`SELECT COUNT(*) FROM "`+table+`_instances" WHERE data ? $1`, field).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func has(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// 场景 1：关系仍然有效（源模型正向字段还在），但关系下仍有数据 -> 必须拦截，且不能改动任何定义与数据。
func TestDetachBlockedWhenRelationHasData(t *testing.T) {
	setupDetachDB(t)
	seedDetachModels(t, true,
		[]string{`{"assoc_host":["t0"],"status":"on"}`, `{"status":"off"}`},
		[]string{`{"` + detachInverseName + `":"s0","status":"on"}`, `{"` + detachInverseName + `":[],"status":"off"}`})

	preview := callDetach(t, detachTargetRowID, map[string]any{"field_id": "inverse-field-detach-1"})
	if preview["blocked"] != true {
		t.Fatalf("关系下有数据时应拦截, got %v", preview)
	}
	if preview["status"] != detachStatusBlocked {
		t.Fatalf("status = %v", preview["status"])
	}
	msg, _ := preview["message"].(string)
	if !strings.Contains(msg, "请先在模型实例中清空这些关联值") {
		t.Fatalf("拦截文案应要求先清理数据: %s", msg)
	}
	if !strings.Contains(msg, "解除关系测试-集群") {
		t.Fatalf("拦截文案应指出数据在哪个模型: %s", msg)
	}

	// 即使带着 confirmed=true 也不能删
	again := callDetach(t, detachTargetRowID, map[string]any{"field_id": "inverse-field-detach-1", "confirmed": true})
	if again["status"] != detachStatusBlocked {
		t.Fatalf("已确认也不能绕过数据拦截, got %v", again["status"])
	}

	if !has(fieldNamesOf(t, detachTargetRowID), detachInverseName) {
		t.Fatal("拦截后不应删除 B 侧字段")
	}
	if !has(fieldNamesOf(t, detachSourceRowID), detachForwardName) {
		t.Fatal("拦截后不应删除 A 侧字段")
	}
	if !keyPresent(t, detachTargetCode, detachInverseName) {
		t.Fatal("拦截后不应清理 B 侧数据")
	}
}

// 场景 2：关系有效且已无数据 -> 预览要求二次确认；确认后两侧字段一起删除，并摘掉空值告警里的字段名。
func TestDetachLiveRelationWithoutData(t *testing.T) {
	setupDetachDB(t)
	seedDetachModels(t, true,
		[]string{`{"status":"on"}`, `{"assoc_host":[],"status":"off"}`},
		[]string{`{"` + detachInverseName + `":null,"status":"on"}`})

	preview := callDetach(t, detachTargetRowID, map[string]any{"field_id": "inverse-field-detach-1"})
	if preview["blocked"] == true || preview["status"] != detachStatusNeedConfirm {
		t.Fatalf("无数据时应进入二次确认, got %v", preview)
	}
	if preview["orphan"] != false {
		t.Fatalf("源关系还在，不应判为孤儿: %v", preview)
	}
	if v := preview["total_data"]; v != float64(0) {
		t.Fatalf("空数组/JSON null 不应算作数据, total_data=%v", v)
	}
	msg, _ := preview["message"].(string)
	if !strings.Contains(msg, "正向关系字段") {
		t.Fatalf("确认文案应说明会删除 A 侧正向字段: %s", msg)
	}

	// 未确认时不能有任何改动
	if !has(fieldNamesOf(t, detachSourceRowID), detachForwardName) {
		t.Fatal("未确认就删除了 A 侧字段")
	}

	done := callDetach(t, detachTargetRowID, map[string]any{"field_id": "inverse-field-detach-1", "confirmed": true})
	if done["status"] != detachStatusDeleted {
		t.Fatalf("确认后应删除成功, got %v", done)
	}
	if has(fieldNamesOf(t, detachTargetRowID), detachInverseName) {
		t.Fatal("B 侧反向字段未删除")
	}
	if has(fieldNamesOf(t, detachSourceRowID), detachForwardName) {
		t.Fatal("A 侧正向字段未同步删除")
	}
	if !has(fieldNamesOf(t, detachTargetRowID), "status") {
		t.Fatal("无关字段不应被误删")
	}
	if alerts := alertFieldsOf(t, detachTargetRowID); strings.Contains(alerts, detachInverseName) {
		t.Fatalf("空值告警字段未摘除: %s", alerts)
	}
	if alerts := alertFieldsOf(t, detachSourceRowID); strings.Contains(alerts, detachForwardName) {
		t.Fatalf("源模型空值告警字段未摘除: %s", alerts)
	}
}

// 场景 3：A 侧关系已不存在（历史脏数据），B 侧还留着反向字段和一堆关联数据 ->
// 不允许被「先清理数据」卡住，必须能直接双向解除并清掉残留数据。
func TestDetachOrphanInverseField(t *testing.T) {
	setupDetachDB(t)
	seedDetachModels(t, false,
		[]string{`{"status":"on"}`},
		[]string{`{"` + detachInverseName + `":"s0","status":"on"}`, `{"` + detachInverseName + `":["s0"],"status":"off"}`})

	if n := countRowsWithKey(t, detachTargetCode, detachInverseName); n != 2 {
		t.Fatalf("造数异常，期望 2 条残留数据, got %d", n)
	}

	preview := callDetach(t, detachTargetRowID, map[string]any{"field_id": "inverse-field-detach-1"})
	if preview["blocked"] == true {
		t.Fatalf("孤儿反向字段不应被数据拦截, got %v", preview["message"])
	}
	if preview["orphan"] != true {
		t.Fatalf("应识别为历史遗留关系: %v", preview)
	}
	msg, _ := preview["message"].(string)
	if !strings.Contains(msg, "历史遗留") || !strings.Contains(msg, "2 条") {
		t.Fatalf("文案应说明历史遗留并给出待清理条数: %s", msg)
	}

	done := callDetach(t, detachTargetRowID, map[string]any{"field_id": "inverse-field-detach-1", "confirmed": true})
	if done["status"] != detachStatusDeleted {
		t.Fatalf("应删除成功, got %v", done)
	}
	if has(fieldNamesOf(t, detachTargetRowID), detachInverseName) {
		t.Fatal("孤儿反向字段未删除")
	}
	if keyPresent(t, detachTargetCode, detachInverseName) {
		t.Fatal("残留的关联数据未清理")
	}
	if !has(fieldNamesOf(t, detachTargetRowID), "status") || !keyPresent(t, detachTargetCode, "status") {
		t.Fatal("无关字段/数据不应被误删")
	}
}

// 场景：关系定义还在，但 B 侧残留的关联值指向的实例早已被删除（真实库里 PhysicalAssets.belong_jigui 就是这样）。
// 这类悬空引用在实例列表里显示为空、反向字段在表单里只读，用户既看不到也清不掉，
// 因此不能拿它拦截删除，必须在确认时讲清楚并随关系一起清掉。
func TestDetachDanglingValuesDoNotBlock(t *testing.T) {
	setupDetachDB(t)
	// A 侧（集群）已经没有关联值，B 侧（宿主机）还留着指向不存在实例的值
	seedDetachModels(t, true,
		[]string{`{"status":"on"}`, `{"assoc_host":[],"status":"off"}`},
		[]string{`{"` + detachInverseName + `":"ghost-cluster","status":"on"}`,
			`{"` + detachInverseName + `":["ghost-a","ghost-b"],"status":"off"}`})

	preview := callDetach(t, detachTargetRowID, map[string]any{"field_id": "inverse-field-detach-1"})
	if preview["blocked"] == true {
		t.Fatalf("悬空引用不应拦截删除: %v", preview["message"])
	}
	if preview["status"] != detachStatusNeedConfirm {
		t.Fatalf("应进入二次确认, got %v", preview["status"])
	}
	if v := preview["alive_data"]; v != float64(0) {
		t.Fatalf("有效关联数据应为 0, got %v", v)
	}
	if v := preview["dangling_data"]; v != float64(2) {
		t.Fatalf("悬空引用应为 2 条, got %v", v)
	}
	msg, _ := preview["message"].(string)
	if !strings.Contains(msg, "另外发现 2 条") || !strings.Contains(msg, "实例已被删除") {
		t.Fatalf("确认文案应说明存在界面看不到的悬空数据: %s", msg)
	}

	done := callDetach(t, detachTargetRowID, map[string]any{"field_id": "inverse-field-detach-1", "confirmed": true})
	if done["status"] != detachStatusDeleted {
		t.Fatalf("应删除成功, got %v", done)
	}
	if has(fieldNamesOf(t, detachTargetRowID), detachInverseName) {
		t.Fatal("B 侧反向字段未删除")
	}
	if has(fieldNamesOf(t, detachSourceRowID), detachForwardName) {
		t.Fatal("A 侧正向字段未同步删除")
	}
	if keyPresent(t, detachTargetCode, detachInverseName) {
		t.Fatal("悬空的关联值未清理")
	}
	if !has(fieldNamesOf(t, detachTargetRowID), "status") {
		t.Fatal("无关字段不应被误删")
	}
}

// 混合场景：既有有效数据又有悬空引用时，仍要拦截，但文案要给出可定位的样例，
// 并说明剩下的脏引用会随删除自动清理。
func TestDetachMixedDataBlocksAndShowsSamples(t *testing.T) {
	setupDetachDB(t)
	seedDetachModels(t, true,
		[]string{`{"status":"on"}`, `{"assoc_host":[],"status":"off"}`},
		[]string{`{"` + detachInverseName + `":"s0","status":"on"}`,
			`{"` + detachInverseName + `":["ghost"],"status":"off"}`})

	preview := callDetach(t, detachTargetRowID, map[string]any{"field_id": "inverse-field-detach-1"})
	if preview["blocked"] != true {
		t.Fatalf("仍有指向存在实例的数据时必须拦截, got %v", preview)
	}
	if v := preview["alive_data"]; v != float64(1) {
		t.Fatalf("有效数据应为 1 条, got %v", v)
	}
	if v := preview["dangling_data"]; v != float64(1) {
		t.Fatalf("悬空引用应为 1 条, got %v", v)
	}
	text, _ := preview["message"].(string)
	if !strings.Contains(text, "1 条有效数据") {
		t.Fatalf("拦截文案应只按有效数据计数: %s", text)
	}
	if !strings.Contains(text, "s0") && !strings.Contains(text, "t0") {
		t.Fatalf("拦截文案应给出可定位的样例标识: %s", text)
	}
	if !strings.Contains(text, "另有 1 条") {
		t.Fatalf("拦截文案应说明还有一并清理的悬空引用: %s", text)
	}
}

// 反方向入口：从 A 侧删除正向关系字段时，同样要把 B 侧的反向字段与数据一并带走。
func TestDetachFromSourceSideCleansTargetData(t *testing.T) {
	setupDetachDB(t)
	seedDetachModels(t, true,
		[]string{`{"status":"on"}`},
		[]string{`{"` + detachInverseName + `":"s0","status":"on"}`})

	// 正向字段下没有数据（B 侧的反向数据是镜像），但 B 侧字段有数据 -> 关系有效，按口径先拦截
	preview := callDetach(t, detachSourceRowID, map[string]any{"field_id": "field-detach-1"})
	if preview["blocked"] != true {
		t.Fatalf("对端仍有数据时应拦截, got %v", preview)
	}

	// 清掉对端数据后即可双向解除
	mustExec(t, `UPDATE "`+detachTargetCode+`_instances" SET data = data - $1`, detachInverseName)
	done := callDetach(t, detachSourceRowID, map[string]any{"field_id": "field-detach-1", "confirmed": true})
	if done["status"] != detachStatusDeleted {
		t.Fatalf("应删除成功, got %v", done)
	}
	if has(fieldNamesOf(t, detachSourceRowID), detachForwardName) {
		t.Fatal("A 侧正向字段未删除")
	}
	if has(fieldNamesOf(t, detachTargetRowID), detachInverseName) {
		t.Fatal("B 侧反向字段未联动删除")
	}
}

// 兜底：非法入参不能碰到任何模型数据。
func TestDetachRejectsInvalidRequests(t *testing.T) {
	setupDetachDB(t)
	seedDetachModels(t, true, []string{`{"status":"on"}`}, []string{`{"status":"on"}`})

	raw, _ := json.Marshal(map[string]any{})
	r := httptest.NewRequest("POST", "/api/models/"+detachTargetRowID+"/relation-fields/detach", strings.NewReader(string(raw)))
	r.Header.Set("X-User-ID", detachUserID)
	r = mux.SetURLVars(r, map[string]string{"id": detachTargetRowID})
	w := httptest.NewRecorder()
	DetachModelRelationField(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("缺少字段参数应 400, got %d %s", w.Code, w.Body.String())
	}

	// 传一个非关系字段：应 400
	code, _ := callDetachRaw(t, detachTargetRowID, map[string]any{"field_id": "field-status"})
	if code != http.StatusBadRequest {
		t.Fatalf("非关系字段应 400, got %d", code)
	}
	if !has(fieldNamesOf(t, detachTargetRowID), detachInverseName) {
		t.Fatal("非关系字段报错不应影响其它字段")
	}
	if !has(fieldNamesOf(t, detachTargetRowID), "status") {
		t.Fatal("非关系字段报错不应删除该字段")
	}

	// 模型不存在
	code, _ = callDetachRaw(t, "no-such-model", map[string]any{"field_id": "field-detach-1"})
	if code != http.StatusNotFound {
		t.Fatalf("模型不存在应 404, got %d", code)
	}
}

// 未登录时必须拒绝，不能只靠前端隐藏按钮。
func TestDetachRequiresLogin(t *testing.T) {
	setupDetachDB(t)
	seedDetachModels(t, true, []string{`{"status":"on"}`}, []string{`{"status":"on"}`})

	r := httptest.NewRequest("POST", "/api/models/x/relation-fields/detach", nil)
	w := httptest.NewRecorder()
	DetachModelRelationField(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("未登录应 401, got %d %s", w.Code, w.Body.String())
	}
}

// A 侧删掉正向关系字段后保存，会走 syncInverseRelations。
// 这里验证两件事：反向字段里记的 source_model_id 是业务 model_id（历史迁移数据的形态）也能被识别；
// 以及删掉反向字段定义的同时，B 侧实例里残留的关联值与空值告警配置一起被清掉。
func TestSyncInverseRelationsCleansOrphanByBusinessModelID(t *testing.T) {
	setupDetachDB(t)
	seedDetachModels(t, true, []string{`{"status":"on"}`}, []string{`{"` + detachInverseName + `":"s0","status":"on"}`})

	// 把反向字段的 source_model_id 改成业务 model_id，模拟历史迁移导入后的取值
	mustExec(t, `
		UPDATE model_settings
		SET fields = (
			SELECT jsonb_agg(CASE WHEN f->>'id' = 'inverse-field-detach-1'
				THEN jsonb_set(f, '{relation,source_model_id}', to_jsonb($2::text), true)
				ELSE f END)
			FROM jsonb_array_elements(fields) f
		)
		WHERE id = $1`, detachTargetRowID, detachSourceCode)

	// 源模型保存时已经没有这个正向关系字段了
	sourceFields, err := json.Marshal([]any{
		map[string]any{"id": "field-status", "name": "status", "type": "string"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var fieldsArr []any
	if err := json.Unmarshal(sourceFields, &fieldsArr); err != nil {
		t.Fatal(err)
	}

	tx, err := DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	syncInverseRelations(context.Background(), tx, detachUserID, detachSourceRowID, fieldsArr)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if has(fieldNamesOf(t, detachTargetRowID), detachInverseName) {
		t.Fatal("按业务 model_id 记录的孤儿反向字段应被清理")
	}
	if keyPresent(t, detachTargetCode, detachInverseName) {
		t.Fatal("孤儿反向字段的残留关联数据应被清理")
	}
	if alerts := alertFieldsOf(t, detachTargetRowID); strings.Contains(alerts, detachInverseName) {
		t.Fatalf("空值告警配置应摘掉已删除的字段: %s", alerts)
	}
	if !has(fieldNamesOf(t, detachTargetRowID), "status") {
		t.Fatal("无关字段不应被误删")
	}
}

// 反向字段仍然有效时（源正向字段还在），同步不能把它删掉。
func TestSyncInverseRelationsKeepsLiveInverseField(t *testing.T) {
	setupDetachDB(t)
	seedDetachModels(t, true, []string{`{"status":"on"}`}, []string{`{"` + detachInverseName + `":"s0","status":"on"}`})

	fieldsArr := []any{map[string]any{
		"id":   "field-detach-1",
		"name": detachForwardName,
		"type": "relation",
		"relation": map[string]any{
			"model_id":       detachTargetCode,
			"relation_type":  "oneToMany",
			"auto_generated": false,
		},
	}}

	tx, err := DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	syncInverseRelations(context.Background(), tx, detachUserID, detachSourceRowID, fieldsArr)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	if !has(fieldNamesOf(t, detachTargetRowID), detachInverseName) {
		t.Fatal("关系仍然有效，不应删除 B 侧反向字段")
	}
	if !keyPresent(t, detachTargetCode, detachInverseName) {
		t.Fatal("关系仍然有效，不应清理关联数据")
	}
}

// null_alert_fields 在历史数据里可能是 JSONB 的 null 而非数组。
// 旧 SQL 的 COALESCE 处理不到 JSONB null，jsonb_array_elements_text 报 22023，
// 把整个事务打成 aborted，后续每条语句都变成 25P02（删模型时报出这一串）。
func TestSyncInverseRelationsToleratesJSONBNullAlertFields(t *testing.T) {
	setupDetachDB(t)
	seedDetachModels(t, true, []string{`{"status":"on"}`}, []string{`{"` + detachInverseName + `":"s0","status":"on"}`})
	mustExec(t, `UPDATE model_settings SET null_alert_fields = 'null'::jsonb WHERE id = $1`, detachTargetRowID)

	fieldsArr := []any{map[string]any{"id": "field-status", "name": "status", "type": "string"}}

	tx, err := DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	syncInverseRelations(context.Background(), tx, detachUserID, detachSourceRowID, fieldsArr)
	// 事务没被打成 aborted，后续语句仍能执行
	if err := removeFieldsFromModelRow(context.Background(), tx, detachTargetRowID, json.RawMessage(`[]`), []string{detachInverseName}); err != nil {
		_ = tx.Rollback()
		t.Fatalf("null_alert_fields 为 JSONB null 时不应报错: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("事务不应进入 aborted 状态: %v", err)
	}

	if alerts := alertFieldsOf(t, detachTargetRowID); alerts != "[]" {
		t.Fatalf("非数组形态的 null_alert_fields 应归一为空数组，实际: %s", alerts)
	}
}
