//go:build sqlfixint

package handlers

// 真实库测试：字段重命名数据迁移与孤儿字段清理的参数化 SQL。
//
//	SQLFIX_DB_DSN='postgres://user:pwd@127.0.0.1:5432/cmdb_sqlfix_test?sslmode=disable' \
//	go test -tags sqlfixint ./handlers/ -run TestSQLFix -v
//
// 覆盖：
//  1. 普通字段重命名：数据原样搬到新键、旧键删除，其它字段不动；
//  2. 含引号/逗号/花括号的字段名：旧写法会拼坏 SQL 或报错，参数化后应正常完成；
//  3. 孤儿字段清理：多余键被去掉，保留键（name/updated_at/模型字段）原样保留。

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"

	_ "github.com/lib/pq"
)

func setupSQLFixDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("SQLFIX_DB_DSN")
	if dsn == "" {
		t.Skip("未设置 SQLFIX_DB_DSN，跳过参数化 SQL 的真实库测试")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	if err := db.Ping(); err != nil {
		t.Fatalf("ping 失败: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// prepareTable 建一张独立的实例表并在用例结束时删除，避免影响库中其它数据。
func prepareTable(t *testing.T, tx *sql.Tx, name string, rows map[string]string) {
	t.Helper()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS ` + quoteIdent(name)); err != nil {
		t.Fatalf("清理旧表失败: %v", err)
	}
	if _, err := tx.Exec(`
		CREATE TABLE ` + quoteIdent(name) + ` (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			model_definition_id TEXT NOT NULL,
			data JSONB DEFAULT '{}',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	for id, data := range rows {
		if _, err := tx.Exec(`INSERT INTO `+quoteIdent(name)+` (id, user_id, model_definition_id, data) VALUES ($1,$2,$3,$4)`, id, "u1", "m1", data); err != nil {
			t.Fatalf("插入测试数据失败: %v", err)
		}
	}
}

func TestSQLFixMigrateFieldRenameBasic(t *testing.T) {
	db := setupSQLFixDB(t)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	table := "SQLFixRename_instances"
	prepareTable(t, tx, table, map[string]string{
		"r1": `{"name":"host-1","old_field":"v1","keep":"untouched"}`,
	})
	oldFields := []any{map[string]any{"id": "f1", "name": "old_field", "type": "string"}}
	newFields := []any{
		map[string]any{"id": "f1", "name": "new_field", "type": "string"},
		map[string]any{"id": "f2", "name": "keep", "type": "string"},
	}
	oldRaw, _ := json.Marshal(oldFields)

	if err := migrateFieldDataOnRename(ctx, tx, "u1", oldRaw, newFields, quoteIdent(table)); err != nil {
		t.Fatalf("migrateFieldDataOnRename 失败: %v", err)
	}
	var raw []byte
	if err := tx.QueryRow(`SELECT data FROM ` + quoteIdent(table) + ` WHERE id='r1'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["new_field"] != "v1" {
		t.Errorf("新字段值应为 v1，实际 %#v", got["new_field"])
	}
	if _, exists := got["old_field"]; exists {
		t.Errorf("旧字段应被删除，实际仍存在: %#v", got)
	}
	if got["keep"] != "untouched" || got["name"] != "host-1" {
		t.Errorf("其它字段不应受影响: %#v", got)
	}
}

// 含引号/逗号/花括号的字段名：旧写法直接拼进 '{%s}' 和 '%s'，会语法报错或注入；
// 参数化后必须正常完成迁移。
func TestSQLFixMigrateFieldRenameSpecialChars(t *testing.T) {
	db := setupSQLFixDB(t)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	table := "SQLFixSpecial_instances"
	oldName := `old"x,y`
	newName := `new'z}w`
	data, _ := json.Marshal(map[string]any{"name": "n", oldName: "v"})
	prepareTable(t, tx, table, map[string]string{"r1": string(data)})
	oldFields := []any{map[string]any{"id": "f1", "name": oldName, "type": "string"}}
	newFields := []any{map[string]any{"id": "f1", "name": newName, "type": "string"}}
	oldRaw, _ := json.Marshal(oldFields)

	if err := migrateFieldDataOnRename(ctx, tx, "u1", oldRaw, newFields, quoteIdent(table)); err != nil {
		t.Fatalf("含特殊字符的字段名迁移失败: %v", err)
	}
	var raw []byte
	if err := tx.QueryRow(`SELECT data FROM ` + quoteIdent(table) + ` WHERE id='r1'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got[newName] != "v" {
		t.Errorf("特殊字段名的新键值应为 v，实际 %#v", got)
	}
	if _, exists := got[oldName]; exists {
		t.Errorf("旧特殊字段名应被删除: %#v", got)
	}
}

func TestSQLFixCleanupOrphanedFields(t *testing.T) {
	db := setupSQLFixDB(t)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	table := "SQLFixClean_instances"
	prepareTable(t, tx, table, map[string]string{
		"r1": `{"name":"n1","updated_at":"2026-01-01","keep_me":"yes","orphan_a":"x","orphan_b":"y"}`,
		"r2": `{"name":"n2","keep_me":"ok"}`,
	})
	fields := []any{map[string]any{"id": "f1", "name": "keep_me", "type": "string"}}
	if err := cleanupOrphanedDataFields(ctx, tx, "u1", quoteIdent(table), fields); err != nil {
		t.Fatalf("cleanupOrphanedDataFields 失败: %v", err)
	}
	rows, err := tx.Query(`SELECT id, data FROM ` + quoteIdent(table) + ` ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if _, ok := got["orphan_a"]; ok {
			t.Errorf("%s 的 orphan_a 应被清理", id)
		}
		if _, ok := got["orphan_b"]; ok {
			t.Errorf("%s 的 orphan_b 应被清理", id)
		}
		if got["keep_me"] == nil {
			t.Errorf("%s 的 keep_me 不应丢失: %#v", id, got)
		}
		if got["name"] == nil {
			t.Errorf("%s 的 name 不应丢失: %#v", id, got)
		}
	}
}

// 全流程走一次 UpdateModelSetting 的迁移顺序（重命名 + 清理），确认两步参数化 SQL 能衔接。
func TestSQLFixRenameThenCleanup(t *testing.T) {
	db := setupSQLFixDB(t)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	table := "SQLFixBoth_instances"
	prepareTable(t, tx, table, map[string]string{
		"r1": `{"name":"n1","old_f":"v1","orphan":"drop"}`,
	})
	oldFields := []any{map[string]any{"id": "f1", "name": "old_f", "type": "string"}}
	newFields := []any{map[string]any{"id": "f1", "name": "new_f", "type": "string"}}
	oldRaw, _ := json.Marshal(oldFields)

	if err := migrateFieldDataOnRename(ctx, tx, "u1", oldRaw, newFields, quoteIdent(table)); err != nil {
		t.Fatal(err)
	}
	if err := cleanupOrphanedDataFields(ctx, tx, "u1", quoteIdent(table), newFields); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := tx.QueryRow(`SELECT data FROM ` + quoteIdent(table) + ` WHERE id='r1'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["new_f"] != "v1" {
		t.Errorf("重命名后的值应保留: %#v", got)
	}
	if _, ok := got["orphan"]; ok {
		t.Errorf("孤儿字段应被清理: %#v", got)
	}
}
