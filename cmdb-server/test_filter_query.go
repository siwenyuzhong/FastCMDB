// +build ignore

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	_ "github.com/lib/pq"
)

func main() {
	dsn := os.Getenv("CMDB_DSN")
	if dsn == "" {
		dsn = "host=127.0.0.1 port=5432 user=chenweiyong password=123456 dbname=lx_ai_cmdb sslmode=disable"
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		fmt.Printf("❌ 连接数据库失败: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		fmt.Printf("❌ 数据库 Ping 失败: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("✅ 数据库连接成功")

	// 1. 找一个 model_setting
	var modelDefID, modelID, fieldsStr string
	err = db.QueryRow(`SELECT id, model_id, COALESCE(fields::text, '[]') FROM model_settings LIMIT 1`).Scan(&modelDefID, &modelID, &fieldsStr)
	if err != nil {
		fmt.Printf("❌ 查询 model_setting 失败: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("📋 使用模型定义: id=%s model_id=%s\n", modelDefID, modelID)

	tableName := fmt.Sprintf(`"%s_instances"`, modelID)
	fmt.Printf("📋 实例表名: %s\n", tableName)

	// 2. 查看该表的实例数据
	rows, err := db.Query(fmt.Sprintf(`SELECT id, data::text FROM %s WHERE model_definition_id=$1 LIMIT 5`, tableName), modelDefID)
	if err != nil {
		fmt.Printf("❌ 查询实例失败: %v\n", err)
		os.Exit(1)
	}
	defer rows.Close()

	type instance struct {
		ID   string
		Data map[string]any
	}
	var instances []instance
	for rows.Next() {
		var id, dataStr string
		if err := rows.Scan(&id, &dataStr); err != nil {
			continue
		}
		var data map[string]any
		json.Unmarshal([]byte(dataStr), &data)
		instances = append(instances, instance{ID: id, Data: data})
	}

	if len(instances) == 0 {
		fmt.Println("⚠️ 该模型下无实例数据，请先创建一些实例")
		os.Exit(0)
	}

	fmt.Printf("\n📋 实例数据预览 (%d 条):\n", len(instances))
	for i, inst := range instances {
		dataJSON, _ := json.Marshal(inst.Data)
		fmt.Printf("  [%d] id=%s  data=%s\n", i+1, inst.ID, string(dataJSON))
	}

	// 3. 获取模型字段定义
	var fields []map[string]any
	json.Unmarshal([]byte(fieldsStr), &fields)

	fmt.Printf("\n📋 模型字段定义:\n")
	knownFields := make(map[string]string)
	for _, f := range fields {
		name := fmt.Sprint(f["name"])
		ftype := fmt.Sprint(f["type"])
		knownFields[strings.ToLower(name)] = ftype
		fmt.Printf("  - %s (%s)\n", name, ftype)
	}
	// 系统字段
	systemFields := map[string]string{"status": "boolean", "createtime": "datetime", "creator": "string"}
	for name, ftype := range systemFields {
		knownFields[name] = ftype
		fmt.Printf("  - %s (%s) [系统字段]\n", name, ftype)
	}

	// 4. 测试各种过滤条件
	fmt.Println("\n========== 过滤条件测试 ==========")

	testCases := []struct {
		name     string
		field    string
		operator string
		value    string
	}{
		{"按 id 精确查询", "id", "=", instances[0].ID},
		{"按 InstanceId 查询", "InstanceId", "=", instances[0].ID},
		{"按 instance_id 查询", "instance_id", "=", instances[0].ID},
	}

	// 从第一条实例数据中提取字段值作为测试用例
	if len(instances) > 0 {
		for fname, fval := range instances[0].Data {
			valStr := fmt.Sprint(fval)
			if valStr != "" && valStr != "<nil>" {
				testCases = append(testCases, struct {
					name     string
					field    string
					operator string
					value    string
				}{fmt.Sprintf("按字段 %s 查询", fname), fname, "=", valStr})
				testCases = append(testCases, struct {
					name     string
					field    string
					operator string
					value    string
				}{fmt.Sprintf("按字段 %s__like 模糊查询", fname), fname, "ILIKE", valStr[:min(len(valStr), 3)]})
				break // just one field
			}
		}
	}

	for _, tc := range testCases {
		fmt.Printf("\n--- %s ---\n", tc.name)
		fmt.Printf("  参数: %s%s%s\n", tc.field, mapOperatorSQL(tc.operator), tc.value)

		var conditions []string
		var args []any
		argIdx := 1
		args = append(args, modelDefID)
		conditions = append(conditions, fmt.Sprintf("t.model_definition_id=$%d", argIdx))
		argIdx++

		fieldLower := strings.ToLower(tc.field)
		if fieldLower == "id" || fieldLower == "instanceid" || fieldLower == "instance_id" {
			conditions = append(conditions, fmt.Sprintf("t.id=$%d", argIdx))
			args = append(args, tc.value)
			argIdx++
		} else if fi, ok := knownFields[fieldLower]; ok {
			actualFieldName := tc.field
			// Find the original field name
			for _, f := range fields {
				if strings.ToLower(fmt.Sprint(f["name"])) == fieldLower {
					actualFieldName = fmt.Sprint(f["name"])
					break
				}
			}
			if tc.operator == "ILIKE" {
				conditions = append(conditions, fmt.Sprintf("t.data->>'%s' ILIKE $%d", actualFieldName, argIdx))
				args = append(args, "%"+tc.value+"%")
			} else {
				if fi == "number" || fi == "float" {
					conditions = append(conditions, fmt.Sprintf("CAST(t.data->>'%s' AS NUMERIC)=$%d", actualFieldName, argIdx))
				} else if fi == "boolean" {
					conditions = append(conditions, fmt.Sprintf("(t.data->>'%s')::boolean=$%d", actualFieldName, argIdx))
				} else {
					conditions = append(conditions, fmt.Sprintf("t.data->>'%s'=$%d", actualFieldName, argIdx))
				}
				args = append(args, tc.value)
			}
			argIdx++
		} else {
			fmt.Printf("  ⚠️ 字段 %s 未在模型定义中找到，将被跳过\n", tc.field)
			continue
		}

		whereClause := strings.Join(conditions, " AND ")
		query := fmt.Sprintf(`SELECT COUNT(*) FROM %s t WHERE %s`, tableName, whereClause)
		fmt.Printf("  SQL: %s\n", query)
		fmt.Printf("  Args: %v\n", args)

		var count int
		err := db.QueryRow(query, args...).Scan(&count)
		if err != nil {
			fmt.Printf("  ❌ 查询失败: %v\n", err)
		} else {
			fmt.Printf("  ✅ 匹配 %d 条记录\n", count)
		}
	}
}

func mapOperatorSQL(op string) string {
	switch op {
	case "ILIKE":
		return " ILIKE "
	default:
		return "="
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
