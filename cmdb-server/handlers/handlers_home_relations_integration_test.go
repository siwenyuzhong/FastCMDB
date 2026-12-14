//go:build homeint

package handlers

// 真实库集成测试：验证首页全局搜索的关联关系展开（只建临时表，不碰业务数据）
//
//	HOME_DB_DSN='postgres://user:pwd@127.0.0.1:5432/cmdb_home_test?sslmode=disable' \
//	go test -tags homeint ./handlers/ -run TestHomeRelation -v
//
// 覆盖四条口径：
//  1. 正向：命中实例自己的关系字段指向的实例要出现在关联项里；
//  2. 反向：别的实例通过关系字段指向命中实例时，既作为关联项列出，也算「通过关联命中」的搜索结果；
//  3. 去重：正向字段与它自动生成的反向字段是同一条关系，卡片里只出现一次；
//  4. 悬空引用（对端实例已被删除）不作为关联项展示，避免用户看到空白条目。

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"

	_ "github.com/lib/pq"
)

const (
	homeDCRow    = "11111111-0000-0000-0000-000000000001"
	homeRackRow  = "22222222-0000-0000-0000-000000000002"
	homeHostRow  = "33333333-0000-0000-0000-000000000003"
	homeGhostRow = "44444444-0000-0000-0000-000000000004"
	homeDCCode   = "HomeDC"
	homeRackCode = "HomeRack"
	homeHostCode = "HomeHost"
	homeGhostTbl = "HomeGhost"

	homeDCAssocRacks = "assoc_racks"
	homeRackBelongDC = "belong_dc"
	homeHostAssocRck = "assoc_rack"
)

// setupHomeDB 重建三个模型（机房 / 机柜 / 主机）与一张「有模型定义但没有实例表」的模型。
// 关系布局：机房.assoc_racks <-> 机柜.belong_dc（自动生成的反向字段）、主机.assoc_rack -> 机柜。
func setupHomeDB(t *testing.T, data map[string][]string) []homeModelDef {
	t.Helper()
	dsn := os.Getenv("HOME_DB_DSN")
	if dsn == "" {
		t.Skip("未设置 HOME_DB_DSN，跳过首页关联展开的真实库测试")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	if err := db.Ping(); err != nil {
		t.Fatalf("ping 失败: %v", err)
	}
	old := DB
	DB = db
	t.Cleanup(func() {
		DB = old
		db.Close()
	})

	// 自包含：全新临时库里还没有模型配置表时也要能跑（列与生产库保持一致）
	homeMustExec(t, `CREATE TABLE IF NOT EXISTS model_settings (
		id TEXT PRIMARY KEY, user_id TEXT NOT NULL, model_id TEXT NOT NULL, name TEXT NOT NULL,
		description TEXT DEFAULT '', category TEXT DEFAULT '', fields JSONB DEFAULT '[]'::jsonb,
		created_at TIMESTAMPTZ DEFAULT NOW(), updated_at TIMESTAMPTZ DEFAULT NOW(),
		category_l1 TEXT DEFAULT '', approval_enabled BOOLEAN DEFAULT FALSE,
		approver_ids JSONB DEFAULT '[]'::jsonb, category_l3 TEXT DEFAULT '',
		is_hidden BOOLEAN DEFAULT FALSE, null_alert BOOLEAN DEFAULT FALSE,
		null_alert_fields JSONB DEFAULT '[]'::jsonb, notify_config_ids JSONB DEFAULT '[]'::jsonb,
		null_alert_mode VARCHAR(20) DEFAULT 'repeat')`)

	fieldSets := map[string]string{
		homeDCRow: `[{"id":"f-dc-name","name":"name","label":"机房名称","type":"string","required":true},
			{"id":"f-dc-racks","name":"` + homeDCAssocRacks + `","label":"关联机柜","type":"relation",
			 "relation":{"model_id":"` + homeRackCode + `","relation_type":"manyToMany","auto_generated":false}}]`,
		homeRackRow: `[{"id":"f-rack-num","name":"num","label":"机柜编号","type":"string","required":true},
			{"id":"f-rack-dc","name":"` + homeRackBelongDC + `","label":"所属机房","type":"relation",
			 "relation":{"model_id":"` + homeDCCode + `","relation_type":"manyToOne","auto_generated":true,
			           "source_model_id":"` + homeDCRow + `","source_field_id":"f-dc-racks","source_field_name":"` + homeDCAssocRacks + `"}}]`,
		homeHostRow: `[{"id":"f-host-name","name":"hostname","label":"主机名","type":"string","required":true},
			{"id":"f-host-rack","name":"` + homeHostAssocRck + `","label":"所在机柜","type":"relation",
			 "relation":{"model_id":"` + homeRackRow + `","relation_type":"manyToOne","auto_generated":false}}]`,
		homeGhostRow: `[{"id":"f-ghost-name","name":"name","label":"名称","type":"string","required":true}]`,
	}
	codes := map[string]string{
		homeDCRow:    homeDCCode,
		homeRackRow:  homeRackCode,
		homeHostRow:  homeHostCode,
		homeGhostRow: homeGhostTbl,
	}
	names := map[string]string{
		homeDCRow:    "首页测试-机房",
		homeRackRow:  "首页测试-机柜",
		homeHostRow:  "首页测试-主机",
		homeGhostRow: "首页测试-无表模型",
	}

	var defs []homeModelDef
	for _, rowID := range []string{homeDCRow, homeRackRow, homeHostRow, homeGhostRow} {
		code := codes[rowID]
		fields := json.RawMessage(fieldSets[rowID])
		homeMustExec(t, `DELETE FROM model_settings WHERE id=$1`, rowID)
		homeMustExec(t, `INSERT INTO model_settings (id, user_id, model_id, name, fields) VALUES ($1,'tester',$2,$3,$4)`,
			rowID, code, names[rowID], fields)
		defs = append(defs, homeModelDef{ID: rowID, ModelID: code, Name: names[rowID], Fields: fields})
	}
	for _, rowID := range []string{homeDCRow, homeRackRow, homeHostRow} {
		tbl := `"` + codes[rowID] + `_instances"`
		homeMustExec(t, `DROP TABLE IF EXISTS `+tbl)
		homeMustExec(t, `CREATE TABLE `+tbl+` (
			id TEXT PRIMARY KEY, user_id TEXT, model_definition_id TEXT,
			data JSONB DEFAULT '{}'::jsonb, created_at TIMESTAMPTZ, updated_at TIMESTAMPTZ)`)
	}
	// 「无表模型」故意不建实例表：关系指向它时不能报错，也不能编造关联项
	homeMustExec(t, `DROP TABLE IF EXISTS "`+homeGhostTbl+`_instances"`)

	for rowID, rows := range data {
		code := codes[rowID]
		for i, raw := range rows {
			homeMustExec(t, `INSERT INTO "`+code+`_instances"(id,user_id,model_definition_id,data,created_at,updated_at)
				VALUES ($1,'tester',$2,$3::jsonb, NOW() - INTERVAL '1 hour', NOW())`,
				homeInstID(rowID, i), rowID, raw)
		}
	}
	return defs
}

func homeMustExec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := DB.Exec(query, args...); err != nil {
		t.Fatalf("执行失败: %v\nSQL: %s", err, query)
	}
}

func homeInstID(rowID string, i int) string {
	switch rowID {
	case homeDCRow:
		return "dc" + string(rune('0'+i))
	case homeRackRow:
		return "rack" + string(rune('0'+i))
	case homeHostRow:
		return "host" + string(rune('0'+i))
	}
	return "x" + string(rune('0'+i))
}

func homeHit(rowID, code, id, defID, display string, data map[string]any) HomeInstanceItem {
	return HomeInstanceItem{
		ID: id, ModelID: code, ModelDefinitionID: defID, DisplayName: display, Data: data,
	}
}

func homeFind(list []HomeRelationItem, instanceID string) []HomeRelationItem {
	var out []HomeRelationItem
	for _, it := range list {
		if it.InstanceID == instanceID {
			out = append(out, it)
		}
	}
	return out
}

func homeGroupOf(groups []HomeRelatedGroup, modelID string) *HomeRelatedGroup {
	for i := range groups {
		if groups[i].ModelID == modelID {
			return &groups[i]
		}
	}
	return nil
}

// 正向展开：命中机房时，它关联的机柜要显示出来；指向已删除实例的悬空引用不能显示成空白条目。
func TestHomeRelationForwardAndDangling(t *testing.T) {
	defs := setupHomeDB(t, map[string][]string{
		homeDCRow: {
			`{"name":"宝山机房","` + homeDCAssocRacks + `":["rack0","ghost-1"]}`,
		},
		homeRackRow: {
			`{"num":"M2-X01","` + homeRackBelongDC + `":[]}`,
		},
	})

	hits := []HomeInstanceItem{homeHit(homeDCRow, homeDCCode, "dc0", homeDCRow, "宝山机房",
		map[string]any{"name": "宝山机房", homeDCAssocRacks: []any{"rack0", "ghost-1"}})}
	exp := expandHomeInstanceRelations(context.Background(), hits, defs)

	related := exp.Relations["dc0"]
	if len(homeFind(related, "rack0")) != 1 {
		t.Fatalf("应列出关联机柜 rack0: %+v", related)
	}
	if got := homeFind(related, "rack0")[0]; got.DisplayName != "M2-X01" || got.ModelID != homeRackCode {
		t.Fatalf("关联项缺少展示名/模型: %+v", got)
	}
	if len(homeFind(related, "ghost-1")) != 0 {
		t.Fatalf("悬空引用不应作为关联项展示: %+v", related)
	}
	if exp.RelatedCount != 1 {
		t.Fatalf("关联资源应只剩 1 条, got %d", exp.RelatedCount)
	}
	g := homeGroupOf(exp.Groups, homeRackCode)
	if g == nil || g.Count != 1 || g.Items[0].InstanceID != "rack0" {
		t.Fatalf("关联资源分组不对: %+v", exp.Groups)
	}
	if g.ModelName != "首页测试-机柜" || g.ModelDefinitionID != homeRackRow {
		t.Fatalf("分组应带模型中文名与主键: %+v", g)
	}
}

// 反向展开 + 关联命中：命中机柜时，把自己「所在机柜」指向它的主机、以及关联了它的机房，
// 既要列为关联项，也要作为「通过关联对象命中」的搜索结果返回，并说明命中来源。
func TestHomeRelationBackwardCreatesRelationHits(t *testing.T) {
	defs := setupHomeDB(t, map[string][]string{
		homeDCRow: {
			`{"name":"宝山机房","` + homeDCAssocRacks + `":["rack0"]}`,
			`{"name":"万国机房","` + homeDCAssocRacks + `":[]}`,
		},
		homeRackRow: {
			`{"num":"M2-X01","` + homeRackBelongDC + `":"dc1"}`,
		},
		homeHostRow: {
			`{"hostname":"web-01","` + homeHostAssocRck + `":"rack0"}`,
			`{"hostname":"web-02","` + homeHostAssocRck + `":"rack9"}`,
		},
	})

	hits := []HomeInstanceItem{homeHit(homeRackRow, homeRackCode, "rack0", homeRackRow, "M2-X01",
		map[string]any{"num": "M2-X01", homeRackBelongDC: "dc1"})}
	exp := expandHomeInstanceRelations(context.Background(), hits, defs)

	related := exp.Relations["rack0"]
	if got := homeFind(related, "host0"); len(got) != 1 {
		t.Fatalf("关联到本机柜的主机应出现在关联项里: %+v", related)
	} else if got[0].ModelName != "首页测试-主机" || got[0].DisplayName != "web-01" {
		t.Fatalf("关联主机信息不全: %+v", got[0])
	}
	if len(homeFind(related, "host1")) != 0 {
		t.Fatalf("指向别的机柜的主机不应被牵出来: %+v", related)
	}
	// 本机柜自己的关系字段指向 dc1，属于正向关联
	if got := homeFind(related, "dc1"); len(got) != 1 {
		t.Fatalf("正向关联的机房也应列出: %+v", related)
	} else if got[0].DisplayName != "万国机房" || got[0].Direction != homeRelationOutgoing {
		t.Fatalf("正向关联项不对: %+v", got[0])
	}

	// dc0 与 host0 都有关联字段指向命中的 rack0，都应算作「通过关联命中」
	extraIDs := map[string]HomeInstanceItem{}
	for _, e := range exp.ExtraInstances {
		extraIDs[e.ID] = e
	}
	if len(extraIDs) != 2 {
		t.Fatalf("应补充 2 条通过关联命中的结果: %+v", exp.ExtraInstances)
	}
	for _, id := range []string{"host0", "dc0"} {
		extra, ok := extraIDs[id]
		if !ok {
			t.Fatalf("缺少关联命中结果 %s: %v", id, exp.ExtraInstances)
		}
		if !extra.MatchedVia {
			t.Fatalf("%s 应打上关联命中标记，前端才能区分它不是直接命中", id)
		}
		if len(extra.RelationVia) != 1 || extra.RelationVia[0].InstanceID != "rack0" {
			t.Fatalf("%s 的命中来源不对: %+v", id, extra.RelationVia)
		}
	}
	if v := extraIDs["host0"].RelationVia[0]; v.DisplayName != "M2-X01" || v.FieldLabel != "所在机柜" {
		t.Fatalf("命中来源说明不全: %+v", v)
	}
	if v := extraIDs["dc0"].RelationVia[0]; v.FieldLabel != "关联机柜" {
		t.Fatalf("命中来源字段名不对: %+v", v)
	}
	// 关联命中的卡片也要能看到它是跟谁连上的
	if len(homeFind(exp.Relations["host0"], "rack0")) != 1 {
		t.Fatalf("host0 应反向列出命中来源: %+v", exp.Relations["host0"])
	}
	if len(homeFind(exp.Relations["dc0"], "rack0")) != 1 {
		t.Fatalf("dc0 应反向列出命中来源: %+v", exp.Relations["dc0"])
	}

	// dc0、host0 已作为结果卡片出现，不应再重复出现在「关联资源」汇总里；
	// dc1 只是关联出来的资源，应该汇总出来。
	if g := homeGroupOf(exp.Groups, homeHostCode); g != nil {
		t.Fatalf("已是搜索结果的实例不应重复出现在关联资源区: %+v", g)
	}
	g := homeGroupOf(exp.Groups, homeDCCode)
	if g == nil || g.Count != 1 || g.Items[0].InstanceID != "dc1" {
		t.Fatalf("关联资源汇总不对: %+v", exp.Groups)
	}
	if g.ModelName != "首页测试-机房" || g.ModelDefinitionID != homeDCRow {
		t.Fatalf("汇总分组的模型信息不对: %+v", g)
	}
}

// 机房.assoc_racks 与机柜.belong_dc 是同一条关系的两侧，两侧都有值时卡片里只能出现一次。
func TestHomeRelationMirrorDedup(t *testing.T) {
	defs := setupHomeDB(t, map[string][]string{
		homeDCRow: {
			`{"name":"宝山机房","` + homeDCAssocRacks + `":["rack0"]}`,
		},
		homeRackRow: {
			`{"num":"M2-X01","` + homeRackBelongDC + `":"dc0"}`,
		},
	})

	hits := []HomeInstanceItem{homeHit(homeDCRow, homeDCCode, "dc0", homeDCRow, "宝山机房",
		map[string]any{"name": "宝山机房", homeDCAssocRacks: []any{"rack0"}})}
	exp := expandHomeInstanceRelations(context.Background(), hits, defs)

	if got := homeFind(exp.Relations["dc0"], "rack0"); len(got) != 1 {
		t.Fatalf("同一条关系的正反向镜像必须去重: %+v", exp.Relations["dc0"])
	} else if got[0].DisplayName != "M2-X01" {
		t.Fatalf("关联项展示名不对: %+v", got[0])
	}
}

// 关系指向的模型没有实例表（模型定义残留 / 迁移半途）时不应报错，也不能编造关联项。
func TestHomeRelationMissingInstanceTable(t *testing.T) {
	defs := setupHomeDB(t, map[string][]string{
		homeHostRow: {`{"hostname":"web-01","` + homeHostAssocRck + `":"rack0"}`},
	})
	// 让主机指向一个不存在实例表的模型
	hostDef := defs[2]
	hostDef.Fields = json.RawMessage(`[{"id":"f-host-name","name":"hostname","label":"主机名","type":"string","required":true},
		{"id":"f-host-rack","name":"` + homeHostAssocRck + `","label":"所在机柜","type":"relation",
		 "relation":{"model_id":"` + homeGhostTbl + `","relation_type":"manyToOne","auto_generated":false}}]`)
	defs[2] = hostDef

	hits := []HomeInstanceItem{homeHit(homeHostRow, homeHostCode, "host0", homeHostRow, "web-01",
		map[string]any{"hostname": "web-01", homeHostAssocRck: "rack0"})}
	exp := expandHomeInstanceRelations(context.Background(), hits, defs)
	if len(exp.Relations["host0"]) != 0 {
		t.Fatalf("对端实例表不存在时不应产出关联项: %+v", exp.Relations["host0"])
	}
	if exp.RelatedCount != 0 || len(exp.Groups) != 0 {
		t.Fatalf("不应汇总出不存在的资源: %+v", exp.Groups)
	}
}

// 没有任何关系字段的模型集合，展开后应保持原样，不能影响搜索结果。
func TestHomeRelationWithoutRelations(t *testing.T) {
	defs := setupHomeDB(t, map[string][]string{
		homeDCRow: {`{"name":"宝山机房"}`},
	})
	for i := range defs {
		defs[i].Fields = json.RawMessage(`[{"id":"f-x","name":"name","label":"名称","type":"string","required":true}]`)
	}
	hits := []HomeInstanceItem{homeHit(homeDCRow, homeDCCode, "dc0", homeDCRow, "宝山机房",
		map[string]any{"name": "宝山机房"})}
	exp := expandHomeInstanceRelations(context.Background(), hits, defs)
	if len(exp.Relations) != 0 || len(exp.ExtraInstances) != 0 || exp.RelatedCount != 0 {
		t.Fatalf("无关系字段时不应产出关联数据: %+v", exp)
	}
}

// 命中实例为空时直接返回，避免无意义的查询。
func TestHomeRelationNoHits(t *testing.T) {
	defs := setupHomeDB(t, nil)
	exp := expandHomeInstanceRelations(context.Background(), nil, defs)
	if len(exp.Relations) != 0 || exp.RelatedCount != 0 {
		t.Fatalf("无命中实例时应返回空结果: %+v", exp)
	}
}

// 关联项的标签必须用关系字段配置的展示字段（与模型数据页的关系列一致），
// 否则同一条数据在首页显示成主展示字段、在列表里显示成另一个字段。
func TestHomeRelationUsesConfiguredDisplayField(t *testing.T) {
	defs := setupHomeDB(t, map[string][]string{
		homeDCRow: {
			// name 是主展示字段，alias 才是关系里配置的展示字段
			`{"name":"内部编号A","alias":"宝山科技网"}`,
		},
		homeRackRow: {
			`{"num":"M2-X01","` + homeRackBelongDC + `":"dc0"}`,
		},
	})
	// 给反向字段补上展示字段配置：对端（机房）用 alias，本端（机柜）用 num
	homeMustExec(t, `UPDATE model_settings SET fields=$2::jsonb WHERE id=$1`, homeRackRow,
		`[{"id":"f-rack-num","name":"num","label":"机柜编号","type":"string","required":true},
		  {"id":"f-rack-dc","name":"`+homeRackBelongDC+`","label":"所属机房","type":"relation",
		   "relation":{"model_id":"`+homeDCCode+`","relation_type":"manyToOne","auto_generated":true,
		     "source_model_id":"`+homeDCRow+`","source_field_name":"`+homeDCAssocRacks+`",
		     "display_field":"alias","local_display_field":"num"}}]`)
	for i := range defs {
		if defs[i].ID == homeRackRow {
			defs[i].Fields = json.RawMessage(`[{"id":"f-rack-num","name":"num","label":"机柜编号","type":"string","required":true},
				{"id":"f-rack-dc","name":"` + homeRackBelongDC + `","label":"所属机房","type":"relation",
				 "relation":{"model_id":"` + homeDCCode + `","relation_type":"manyToOne","auto_generated":true,
				 "source_model_id":"` + homeDCRow + `","source_field_name":"` + homeDCAssocRacks + `",
				 "display_field":"alias","local_display_field":"num"}}]`)
		}
	}

	// 命中机柜：关联出来的机房应显示 alias，而不是主展示字段 name
	hits := []HomeInstanceItem{homeHit(homeRackRow, homeRackCode, "rack0", homeRackRow, "M2-X01",
		map[string]any{"num": "M2-X01", homeRackBelongDC: "dc0"})}
	exp := expandHomeInstanceRelations(context.Background(), hits, defs)
	got := homeFind(exp.Relations["rack0"], "dc0")
	if len(got) != 1 {
		t.Fatalf("应列出关联机房: %+v", exp.Relations["rack0"])
	}
	if got[0].DisplayName != "宝山科技网" {
		t.Fatalf("关联项应使用关系配置的展示字段 alias, got %s", got[0].DisplayName)
	}

	// 命中机房：反向关联出来的机柜应显示 local_display_field = num
	hits2 := []HomeInstanceItem{homeHit(homeDCRow, homeDCCode, "dc0", homeDCRow, "内部编号A",
		map[string]any{"name": "内部编号A", "alias": "宝山科技网"})}
	exp2 := expandHomeInstanceRelations(context.Background(), hits2, defs)
	got2 := homeFind(exp2.Relations["dc0"], "rack0")
	if len(got2) != 1 {
		t.Fatalf("反向关联应列出机柜: %+v", exp2.Relations["dc0"])
	}
	if got2[0].DisplayName != "M2-X01" {
		t.Fatalf("反向关联项应使用本模型展示字段 num, got %s", got2[0].DisplayName)
	}
	// 机柜是通过「所属机房」指向命中机房的，属于关联命中；来源说明里机房也要显示 alias
	var extra *HomeInstanceItem
	for i := range exp2.ExtraInstances {
		if exp2.ExtraInstances[i].ID == "rack0" {
			extra = &exp2.ExtraInstances[i]
		}
	}
	if extra == nil {
		t.Fatalf("机柜应作为关联命中结果出现: %+v", exp2.ExtraInstances)
	}
	if len(extra.RelationVia) != 1 || extra.RelationVia[0].DisplayName != "宝山科技网" {
		t.Fatalf("命中来源应使用配置的展示字段: %+v", extra.RelationVia)
	}
}
