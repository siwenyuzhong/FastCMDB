package handlers

// 模型实例表自动索引。
//
// 背景：每个模型有一张独立的 <模型编码>_instances 表（data 为 JSONB），列表查询模式固定为
//   WHERE model_definition_id=$1 [AND 字段条件] ORDER BY created_at DESC, id DESC LIMIT/OFFSET，
// 而建表 DDL 只有 id 主键，数据量上万后每次翻页都是全表扫描 + 排序。本文件补齐两类索引：
//   - 排序索引 (created_at DESC, id DESC)：随 ensurePerInstanceTableExecer 建表自动创建；
//   - 字段表达式索引：按模型定义的字段类型创建与查询 SQL 逐字一致的表达式索引
//     （等值/范围筛选可命中；ILIKE/关键字模糊搜索天然无法用 btree，不在本方案范围）。
// 全部走 CREATE INDEX IF NOT EXISTS + 幂等裁剪（删除模型已不存在的字段索引），任何失败只记日志，
// 绝不影响业务写入路径。

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	instanceIdxKindSort = "sort" // 排序索引
	instanceIdxKindFiel = "f"    // 字段表达式索引
)

// 同模型索引同步互斥：避免并发同步时一方裁剪掉另一方刚建的索引（串行后最后一次同步必然收敛到当前字段集）。
var (
	fieldIdxMu    sync.Mutex
	fieldIdxLocks = map[string]chan struct{}{}
)

func fieldIdxLock(modelID string) chan struct{} {
	fieldIdxMu.Lock()
	defer fieldIdxMu.Unlock()
	ch, ok := fieldIdxLocks[modelID]
	if !ok {
		ch = make(chan struct{}, 1)
		fieldIdxLocks[modelID] = ch
	}
	return ch
}

var idxIdentSanitizer = regexp.MustCompile(`[^a-z0-9_]+`)

// idxTableBase 计算实例表名在索引名中的安全基串（清洗 + 截断 40）。
// instanceIndexName 与旧索引裁剪前缀必须共用同一规则，否则裁剪会漏配。
func idxTableBase(rawTable string) string {
	base := idxIdentSanitizer.ReplaceAllString(strings.ToLower(rawTable), "_")
	base = strings.Trim(base, "_")
	if len(base) > 40 {
		base = base[:40]
	}
	if base == "" {
		base = "t"
	}
	return base
}

// instanceIndexName 生成确定、稳定的索引名：idx_<表名清洗(≤40)>_<类别>_<md5(表名|类别|字段名)前8位>。
// 模型编码与字段名可能包含中文或超长内容，哈希后缀保证唯一且始终是安全标识符。
func instanceIndexName(tableName, kind, field string) string {
	raw := strings.Trim(tableName, `"`)
	sum := md5.Sum([]byte(raw + "|" + kind + "|" + field))
	return fmt.Sprintf("idx_%s_%s_%s", idxTableBase(raw), kind, hex.EncodeToString(sum[:])[:8])
}

// fieldIndexExpr 按字段类型生成与 buildFieldCompare 逐字一致的索引表达式；
// 表达式不同则查询无法命中索引，因此这里必须与查询 SQL 的写法同步维护。
// array/json/relation 类型的查询走 JSONB 结构判断（EXISTS/ANY），btree 文本表达式无意义，跳过。
func fieldIndexExpr(fieldType, fieldName string) (string, bool) {
	switch fieldType {
	case "number", "float":
		return fmt.Sprintf("(CAST(data->>'%s' AS NUMERIC))", fieldName), true
	case "boolean":
		return fmt.Sprintf("((data->>'%s')::boolean)", fieldName), true
	case "date":
		return fmt.Sprintf("(LEFT(data->>'%s', 10))", fieldName), true
	case "string", "text", "select", "datetime":
		return fmt.Sprintf("(data->>'%s')", fieldName), true
	default:
		return "", false
	}
}

// fieldIndexDDL 组装表达式索引创建语句。CREATE INDEX 列清单的外层括号不算表达式括号，
// 表达式自身必须再包一层（ON tbl ((expr))），否则会被按列引用解析报
// “syntax error at or near "->>"”（首版回填全线失败的教训，勿再简化）。
func fieldIndexDDL(indexName, tableName, expr string) string {
	return fmt.Sprintf(`CREATE INDEX IF NOT EXISTS %s ON %s (%s)`, indexName, tableName, expr)
}

// ensureInstanceSortIndex 为实例表补排序索引（幂等）。
func ensureInstanceSortIndex(ctx context.Context, db execer, tableName string) error {
	_, err := db.ExecContext(ctx, fmt.Sprintf(`CREATE INDEX IF NOT EXISTS %s ON %s (created_at DESC, id DESC)`,
		instanceIndexName(tableName, instanceIdxKindSort, ""), tableName))
	return err
}

// syncModelFieldIndexes 同步单个模型的实例表索引：建缺失的字段表达式索引，裁剪字段已删除的旧索引。
// 历史脏数据（如 number 字段存了非数字文本）会让表达式索引创建失败，仅记日志跳过，不重试轰炸。
func syncModelFieldIndexes(ctx context.Context, modelCode string, fields []any) {
	lock := fieldIdxLock(modelCode)
	select {
	case lock <- struct{}{}:
		defer func() { <-lock }()
	case <-ctx.Done():
		return
	}

	tableName := GetPerInstanceTableNameByModelID(modelCode)
	rawTable := strings.Trim(tableName, `"`)
	// to_regclass 传不带引号的混合大小写表名会按折叠名查找而落空，这里必须传原始带引号表名
	if exists, err := perInstanceTableExists(ctx, DB, tableName); err != nil || !exists {
		return
	}
	if err := ensureInstanceSortIndex(ctx, DB, tableName); err != nil {
		log.Printf("[instance-index] 排序索引创建失败 %s: %v", rawTable, err)
	}

	want := map[string]bool{}
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(toStr(f["name"]))
		if name == "" {
			continue
		}
		expr, ok := fieldIndexExpr(toStr(f["type"]), name)
		if !ok {
			continue
		}
		idx := instanceIndexName(tableName, instanceIdxKindFiel, name)
		want[idx] = true
		if _, err := DB.ExecContext(ctx, fieldIndexDDL(idx, tableName, expr)); err != nil {
			log.Printf("[instance-index] 字段索引创建失败 %s.%s: %v（历史脏数据或表达式不受支持，已跳过）", rawTable, name, err)
		}
	}

	// 裁剪：属于该表、带字段前缀、但当前字段集里已不存在的索引（字段删除/重命名后残留）。
	// LIKE 模式里的下划线需转义为字面量，避免误匹配其它命名。
	prefix := strings.ReplaceAll(fmt.Sprintf("idx_%s_%s_", idxTableBase(rawTable), instanceIdxKindFiel), "_", `\_`)
	rows, err := DB.QueryContext(ctx, `SELECT indexname FROM pg_indexes WHERE tablename=$1 AND indexname LIKE $2`, rawTable, prefix+"%")
	if err != nil {
		return
	}
	defer rows.Close()
	var stale []string
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil && !want[name] {
			stale = append(stale, name)
		}
	}
	for _, name := range stale {
		if _, err := DB.ExecContext(ctx, fmt.Sprintf(`DROP INDEX IF EXISTS %s`, quoteIdent(name))); err != nil {
			log.Printf("[instance-index] 清理过期字段索引失败 %s: %v", name, err)
		}
	}
}

// ScheduleModelFieldIndexSync 异步同步模型字段索引，供建模型/改模型/启动回填等路径统一调用。
// 不阻塞 HTTP 请求：大表建表达式索引可能耗时秒级。
func ScheduleModelFieldIndexSync(modelCode string) {
	if modelCode == "" || DB == nil {
		return
	}
	safeGo("model-field-index-sync", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		var fieldsRaw []byte
		if err := DB.QueryRowContext(ctx, `SELECT fields FROM model_settings WHERE model_id=$1 LIMIT 1`, modelCode).Scan(&fieldsRaw); err != nil {
			return
		}
		syncModelFieldIndexes(ctx, modelCode, parseFields(json.RawMessage(fieldsRaw)))
	})
}

// BackfillInstanceIndexes 启动后异步为全部存量模型补索引（排序 + 字段表达式）。
// 与 ensurePerInstanceTableExecer 的关系：建表路径只保证排序索引，字段索引必须读 model_settings，
// 因此统一由本函数在启动时全量回填一次，之后的增量由各模型配置保存路径触发。
func BackfillInstanceIndexes() {
	if DB == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	// 全局路由索引表按模型查询（删除全部/看板统计/批量删除反查）此前只有 user_id 索引
	if _, err := DB.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_model_instance_index_model ON model_instance_index(model_definition_id)`); err != nil {
		log.Printf("[instance-index] model_instance_index 索引创建失败: %v", err)
	}

	rows, err := DB.QueryContext(ctx, `SELECT model_id, fields FROM model_settings WHERE COALESCE(model_id,'') <> ''`)
	if err != nil {
		log.Printf("[instance-index] 读取模型定义失败: %v", err)
		return
	}
	type modelFields struct {
		code   string
		fields []any
	}
	var models []modelFields
	for rows.Next() {
		var code string
		var raw []byte
		if rows.Scan(&code, &raw) == nil {
			models = append(models, modelFields{code, parseFields(json.RawMessage(raw))})
		}
	}
	rows.Close()

	start := time.Now()
	for _, m := range models {
		if ctx.Err() != nil {
			break
		}
		syncModelFieldIndexes(ctx, m.code, m.fields)
	}
	log.Printf("[instance-index] 存量模型索引回填完成：%d 个模型，耗时 %v", len(models), time.Since(start).Round(time.Millisecond))
}
