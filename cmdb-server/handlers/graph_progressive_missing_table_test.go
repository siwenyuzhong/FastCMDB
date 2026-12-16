//go:build graphint

package handlers

// 真实库集成测试：图谱逐层查询遇到「模型实例表不存在」时应按空结果降级，而不是整条链路 500。
//
//	HOME_DB_DSN='postgres://user:pwd@127.0.0.1:5432/cmdb_home_test?sslmode=disable' \
//	go test -tags graphint ./handlers/ -run TestProgressiveMissingTable -v
//
// 对应线上问题：graph/expand 报 pq: relation "xxx_instances" does not exist (42P01)。

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"
)

func TestProgressiveMissingTableFallsBackToEmpty(t *testing.T) {
	dsn := os.Getenv("HOME_DB_DSN")
	if dsn == "" {
		t.Skip("未设置 HOME_DB_DSN，跳过图谱缺表的真实库测试")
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

	// 两个节点：首层模型的实例表不存在（模拟模型已删除但图谱仍引用）
	nodes := []NodeDef{
		{ModelID: "GraphNoSuchModelZZZ", ModelName: "缺表模型", RelationField: "name"},
		{ModelID: "GraphNoSuchModelZZ2", ModelName: "后续模型", RelationField: "name"},
	}

	result, err := ProgressiveChainQuery(nodes, "", "", false)
	if err != nil {
		t.Fatalf("缺表应降级为空结果而不是报错: %v", err)
	}
	if len(result.Layers) != 2 {
		t.Fatalf("应保留全部层的结构, got %d", len(result.Layers))
	}
	for _, layer := range result.Layers {
		if len(layer.Results) != 0 {
			t.Fatalf("层 %d 应为空结果, got %d 条", layer.NodeIndex, len(layer.Results))
		}
	}
	if result.Total != 0 {
		t.Fatalf("Total 应为 0, got %d", result.Total)
	}
}
