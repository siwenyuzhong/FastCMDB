package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"
)

func instanceSelectColumns(timezoneOffset string) string {
	return fmt.Sprintf(`
		id, user_id, model_definition_id, data,
		to_char(created_at AT TIME ZONE '%s', 'YYYY-MM-DD HH24:MI:SS') AS created_at,
		to_char(updated_at AT TIME ZONE '%s', 'YYYY-MM-DD HH24:MI:SS') AS updated_at
	`, timezoneOffset, timezoneOffset)
}

// @Summary      获取模型实例的模型列表
// @Description  分页获取所有用于创建实例的模型定义
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        page      query  int  false  "Page number (default 1)"
// @Param        per_page  query  int  false  "Items per page (default 20, max 200)"
// @Success      200  {object}  PaginatedResponse  "Paginated response with items ([]ModelSetting), total, page, per_page, pages"
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/meta/model-definitions [get]
func ListModelInstanceModels(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	page, perPage := ParsePagination(r)
	offset := (page - 1) * perPage

	var total int
	DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM model_settings`).Scan(&total)

	rows, err := DB.QueryContext(ctx, `
		SELECT ms.id, ms.user_id, COALESCE(u.username, ''), ms.model_id, ms.name, ms.description, ms.category, ms.category_l1, COALESCE(ms.category_l3, ''), ms.fields,
		       COALESCE(ms.approval_enabled, FALSE), COALESCE(ms.approver_ids, '[]'::jsonb), COALESCE(ms.is_hidden, FALSE),
		       COALESCE(ms.auto_match_enabled, FALSE), COALESCE(ms.auto_match_cron, ''), ms.auto_match_last_run_at::text,
		       COALESCE(ms.auto_match_last_status, ''), COALESCE(ms.auto_match_last_error, ''),
		       COALESCE(ms.null_alert, FALSE), COALESCE(ms.null_alert_fields, '[]'::jsonb), COALESCE(ms.notify_config_ids, '[]'::jsonb),
		       COALESCE(ms.inherited_from, '[]'::jsonb), ms.created_at, ms.updated_at
		FROM model_settings ms LEFT JOIN users u ON u.id = ms.user_id ORDER BY ms.created_at DESC, ms.id DESC LIMIT $1 OFFSET $2
	`, perPage, offset)
	if err != nil {
		JsonError(w, err.Error(), 500)
		log.Printf("[handlers_instances.ListModelInstanceModels.DB.QueryContext] msg=%s code=%d", err.Error(), 500)
		return
	}
	defer rows.Close()
	var result []ModelSetting
	for rows.Next() {
		var ms ModelSetting
		if err := rows.Scan(&ms.ID, &ms.UserID, &ms.Username, &ms.ModelID, &ms.Name, &ms.Description, &ms.Category, &ms.CategoryL1, &ms.CategoryL3, &ms.Fields,
			&ms.ApprovalEnabled, &ms.ApproverIDs, &ms.IsHidden, &ms.AutoMatchEnabled, &ms.AutoMatchCron, &ms.AutoMatchLastRunAt,
			&ms.AutoMatchLastStatus, &ms.AutoMatchLastError, &ms.NullAlert, &ms.NullAlertFields, &ms.NotifyConfigIDs, &ms.InheritedFrom, &ms.CreatedAt, &ms.UpdatedAt); err != nil {
			JsonError(w, err.Error(), 500)
			log.Printf("[handlers_instances.ListModelInstanceModels.rows.Scan] msg=%s code=%d", err.Error(), 500)
			return
		}
		ms.Fields = ensureFieldsWithSystem(ms.Fields)
		result = append(result, ms)
	}
	if err := rows.Err(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if result == nil {
		result = []ModelSetting{}
	}
	JsonPaginated(w, result, total, page, perPage)
}

// GetModelInstancesCounts returns instance counts mapped by model_id and model_definition_id
func GetModelInstancesCounts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	rows, err := DB.QueryContext(ctx, `SELECT id, model_id, name FROM model_settings`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	counts := make(map[string]int)
	total := 0
	for rows.Next() {
		var id, modelID, name string
		if err := rows.Scan(&id, &modelID, &name); err != nil {
			continue
		}
		tableName := fmt.Sprintf(`"%s_instances"`, modelID)
		var c int
		_ = DB.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", tableName)).Scan(&c)
		counts[id] = c
		counts[modelID] = c
		total += c
	}

	JsonOK(w, map[string]any{
		"total":  total,
		"counts": counts,
	})
}

// @Summary      获取关联选项
// @Description  获取指定模型定义的关联选项（实例列表）
// @Description  传 with_defaults=1 时每个候选项的 data 会按模型定义补齐缺失键（与列表/详情同一开关）
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        model_definition_id  query     string  true   "Model definition ID"
// @Param        display_field        query     string  false  "Field name to use as display label"
// @Param        with_defaults        query     bool    false  "1(fill data keys missing from the model definition), 0(raw sparse data); 不传则用配置 MODEL_DATA.instances_with_defaults"
// @Success      200                  {object}  RelationOptionsResponse
// @Failure      400                  {object}  map[string]string
// @Failure      404                  {object}  map[string]string
// @Failure      500                  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/meta/relation-options [get]
func isHostModelName(ms *ModelSetting) bool {
	modelID := strings.ToLower(ms.ModelID)
	return modelID == "host" || modelID == "hosts" || modelID == "server" || modelID == "servers"
}

func queryHostsAsRelationOptions(ctx context.Context) ([]OptionItem, error) {
	rows, err := DB.QueryContext(ctx, `
		SELECT id, name, ip_address, description, created_at, updated_at
		FROM hosts ORDER BY created_at DESC, id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var options []OptionItem
	for rows.Next() {
		var id, name, ip, desc, createdAt, updatedAt string
		if err := rows.Scan(&id, &name, &ip, &desc, &createdAt, &updatedAt); err != nil {
			continue
		}
		label := name
		if label == "" {
			label = ip
		}
		if label == "" {
			label = id
			if len(label) > 8 {
				label = label[:8]
			}
		}
		data, _ := json.Marshal(map[string]any{
			"name":        name,
			"ip_address":  ip,
			"description": desc,
		})
		options = append(options, OptionItem{
			Value:      id,
			Label:      label,
			InstanceID: id,
			Data:       data,
		})
	}
	if options == nil {
		options = []OptionItem{}
	}
	return options, nil
}

func RelationOptions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	modelDefID := strings.TrimSpace(r.URL.Query().Get("model_definition_id"))
	if modelDefID == "" {
		JsonError(w, "缺少模型定义 ID", 400)
		return
	}

	ms, err := getModelSettingByID(ctx, modelDefID)
	if err != nil {
		JsonError(w, "模型不存在", 404)
		return
	}

	parsedFields := parseFields(ms.Fields)
	// 与列表/详情共用同一个开关：候选项接口也是外部取模型数据的入口（工具库参数选择器等），
	// 键集合同样需要恒定。放在 hostFallback 之前解析，两条分支才能都用上。
	withDefaults := withDefaultsEnabled(r)

	hostFallback := func() {
		options, err := queryHostsAsRelationOptions(ctx)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
		for i := range options {
			options[i].Data = fillOptionData(options[i].Data, parsedFields, withDefaults)
		}
		JsonOK(w, RelationOptionsResponse{
			Model: &RelationModel{
				ID:          ms.ID,
				ModelID:     ms.ModelID,
				Name:        ms.Name,
				Description: ms.Description,
			},
			DisplayFieldName: "name",
			PrimaryFieldName: "name",
			Options:          options,
		})
	}

	// Try the per-instance table first
	tableName := GetPerInstanceTableName(ms)
	_ = ensurePerInstanceTable(ctx, tableName)
	rows, err := DB.QueryContext(ctx, fmt.Sprintf(`
		SELECT t.id, t.user_id, COALESCE(u.username, ''), t.model_definition_id, t.data, t.created_at, t.updated_at
		FROM %s t LEFT JOIN users u ON u.id = t.user_id WHERE t.model_definition_id=$1
		ORDER BY t.created_at DESC, t.id DESC
	`, tableName), ms.ID)
	if err != nil {
		// Fall back to hosts table if per-instance table doesn't exist and model matches host model_id
		if isHostModelName(ms) {
			hostFallback()
			return
		}
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var instances []ModelInstance
	for rows.Next() {
		var mi ModelInstance
		if err := rows.Scan(&mi.ID, &mi.UserID, &mi.Username, &mi.ModelDefinitionID, &mi.Data, &mi.CreatedAt, &mi.UpdatedAt); err != nil {
			continue
		}
		instances = append(instances, mi)
	}
	if err := rows.Err(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// If no instances and model matches host name, fall back to hosts table
	if len(instances) == 0 && isHostModelName(ms) {
		hostFallback()
		return
	}

	displayFieldName := strings.TrimSpace(r.URL.Query().Get("display_field"))
	var primaryField map[string]any
	if displayFieldName != "" {
		for _, f := range parsedFields {
			if fm, ok := f.(map[string]any); ok && toStr(fm["name"]) == displayFieldName {
				primaryField = fm
				break
			}
		}
	}
	if primaryField == nil {
		for _, f := range parsedFields {
			if fm, ok := f.(map[string]any); ok {
				if IsAutoGeneratedRel(fm) {
					continue
				}
				if toStr(fm["type"]) != "relation" {
					primaryField = fm
					break
				}
			}
		}
	}
	if primaryField == nil {
		for _, f := range parsedFields {
			if fm, ok := f.(map[string]any); ok {
				if !IsAutoGeneratedRel(fm) {
					primaryField = fm
					break
				}
			}
		}
	}

	boundTargets := map[string]bool{}
	boundOwners := map[string]string{} // targetID -> 当前占用该 target 的源实例 id（仅在占用方 ≠ 当前编辑实例时填）
	sourceModelID := strings.TrimSpace(r.URL.Query().Get("source_model_id"))
	sourceFieldName := strings.TrimSpace(r.URL.Query().Get("source_field_name"))
	excludeInstanceID := strings.TrimSpace(r.URL.Query().Get("exclude_instance_id"))
	if sourceModelID != "" && sourceFieldName != "" {
		sourceRelType := ""
		sourceMS, err := getModelSettingByID(ctx, sourceModelID)
		if err == nil {
			sourceParsedFields := parseFields(sourceMS.Fields)
			for _, f := range sourceParsedFields {
				if fm, ok := f.(map[string]any); ok && toStr(fm["name"]) == sourceFieldName {
					if rel, ok := fm["relation"].(map[string]any); ok {
						sourceRelType = toStr(rel["relation_type"])
					}
					break
				}
			}
			// 一对一 / 一对多：target 一旦被某 source 占用，就不能再被其他 source 占用
			// （"多"方只能属于"一"方一条）；多对一 / 多对多：target 可被多个 source 共享，无需标记 bound
			if isExclusiveRelation(sourceRelType) {
				sourceTable := GetPerInstanceTableName(sourceMS)
				boundRows, err := DB.QueryContext(ctx, fmt.Sprintf(`
					SELECT id, data->>$1 FROM %s WHERE model_definition_id=$2 AND data->>$1 IS NOT NULL AND data->>$1 != ''
				`, sourceTable), sourceFieldName, sourceModelID)
				if err == nil {
					for boundRows.Next() {
						var sourceID, rawVal string
						if err := boundRows.Scan(&sourceID, &rawVal); err != nil {
							continue
						}
						// 跳过当前编辑实例自己：自己持有自己不算"被占"
						if excludeInstanceID != "" && sourceID == excludeInstanceID {
							continue
						}
						// 一对多是数组、其余是单值，统一处理
						trimmed := strings.TrimSpace(rawVal)
						if strings.HasPrefix(trimmed, "[") {
							var arr []any
							if err := json.Unmarshal([]byte(trimmed), &arr); err == nil {
								for _, v := range arr {
									s := fmt.Sprint(v)
									if s != "" {
										boundTargets[s] = true
										if boundOwners[s] == "" {
											boundOwners[s] = sourceID
										}
									}
								}
							}
						} else {
							if trimmed != "" {
								boundTargets[trimmed] = true
								if boundOwners[trimmed] == "" {
									boundOwners[trimmed] = sourceID
								}
							}
						}
					}
					boundRows.Close()
				}
			}
		}
	}

	var options []OptionItem
	for _, inst := range instances {
		var dataMap map[string]any
		json.Unmarshal(inst.Data, &dataMap)

		var label string
		if primaryField != nil {
			pv := dataMap[toStr(primaryField["name"])]
			if pv != nil && pv != "" {
				if arr, ok := pv.([]any); ok {
					parts := make([]string, len(arr))
					for i, v := range arr {
						parts[i] = fmt.Sprint(v)
					}
					label = strings.Join(parts, "、")
				} else {
					label = fmt.Sprint(pv)
				}
			}
		}
		if label == "" {
			modelName := ms.Name
			shortID := inst.ID
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
			label = fmt.Sprintf("%s %s", modelName, shortID)
		}
		options = append(options, OptionItem{
			Value:        inst.ID,
			Label:        label,
			InstanceID:   inst.ID,
			Data:         fillOptionData(inst.Data, parsedFields, withDefaults),
			Bound:        boundTargets[inst.ID],
			BoundOwnerID: boundOwners[inst.ID],
		})
	}
	if options == nil {
		options = []OptionItem{}
	}

	primaryFieldName := ""
	if primaryField != nil {
		primaryFieldName = toStr(primaryField["name"])
	}

	JsonOK(w, RelationOptionsResponse{
		Model: &RelationModel{
			ID:          ms.ID,
			ModelID:     ms.ModelID,
			Name:        ms.Name,
			Description: ms.Description,
		},
		DisplayFieldName: primaryFieldName,
		PrimaryFieldName: primaryFieldName,
		Options:          options,
	})
}

func parseFields(raw json.RawMessage) []any {
	var fields []any
	json.Unmarshal(raw, &fields)
	return fields
}

func parseInstanceData(raw json.RawMessage) map[string]any {
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return map[string]any{}
	}
	return data
}

// @Summary      获取模型实例列表
// @Description  获取指定模型定义下的所有实例，支持字段过滤和分页查询
// @Description  支持精确匹配：?field_name=value
// @Description  支持模糊匹配：?field_name__like=value
// @Description  支持范围查询：?field_name__gte=value&field_name__lte=value
// @Description  使用模型定义中定义的小写字段名作为查询参数
// @Description  data 为稀疏存储：字段没存值时键可能整个不存在；with_defaults=1 按模型定义补齐缺失键（"" / [] / {} / null）
// @Description  不传该参数时取配置 MODEL_DATA.instances_with_defaults 作为默认值
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        model_definition_id  query     string  true   "Model definition ID"
// @Param        keyword              query     string  false  "Full-text fuzzy search across all fields"
// @Param        relation_match       query     int     false  "1(include related model data in keyword search, default) or 0(only this model)"
// @Param        page                 query     int     false  "Page number (default 1)"
// @Param        per_page             query     int     false  "Items per page (default 20, max 200)"
// @Param        {field_name}         query     string  false  "Exact match on a model field, e.g. status=true"
// @Param        {field_name}__like   query     string  false  "Fuzzy match on a model field, e.g. name__like=test"
// @Param        {field_name}__gte    query     string  false  "Greater than or equal, e.g. age__gte=18"
// @Param        {field_name}__lte    query     string  false  "Less than or equal, e.g. age__lte=60"
// @Param        {field_name}__gt     query     string  false  "Greater than, e.g. age__gt=18"
// @Param        {field_name}__lt     query     string  false  "Less than, e.g. age__lt=60"
// @Param        filters              query     string  false  "JSON array of filter objects, e.g. [{\"InstanceId\":\"xxx\"},{\"status\":true}]"
// @Param        with_defaults        query     bool    false  "1(fill keys missing from the model definition with type-appropriate empty values: \"\" / [] / {} / null) or 0(raw sparse data); 不传则取配置 MODEL_DATA.instances_with_defaults"
// @Success      200  {object}  PaginatedResponse  "Paginated response with items ([]ModelInstance), total, page, per_page, pages"
// @Failure      400                  {object}  map[string]string
// @Failure      404                  {object}  map[string]string
// @Failure      500                  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances [get]
func ListModelInstances(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	modelDefID := strings.TrimSpace(r.URL.Query().Get("model_definition_id"))
	if modelDefID == "" {
		JsonError(w, "缺少模型定义 ID", 400)
		return
	}

	modelSetting, err := getModelSettingByID(ctx, modelDefID)
	if err != nil {
		JsonError(w, "模型不存在", 404)
		return
	}

	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
	page, perPage := ParsePagination(r)
	offset := (page - 1) * perPage

	tableName := GetPerInstanceTableName(modelSetting)
	_ = ensurePerInstanceTable(ctx, tableName)
	fields := parseFields(modelSetting.Fields)

	// Build dynamic WHERE conditions from query params
	var conditions []string
	var args []any
	argIdx := 1
	args = append(args, modelSetting.ID)
	conditions = append(conditions, fmt.Sprintf("t.model_definition_id=$%d", argIdx))
	argIdx++

	// Collect known field names from model definition (lowercase for case-insensitive matching)
	knownFields := make(map[string]modelFieldInfo)
	for _, raw := range fields {
		if f, ok := raw.(map[string]any); ok {
			fname := toStr(f["name"])
			ftype := toStr(f["type"])
			if fname != "" {
				relation, _ := f["relation"].(map[string]any)
				knownFields[strings.ToLower(fname)] = modelFieldInfo{Name: fname, Type: ftype, Relation: relation}
			}
		}
	}
	// System fields that always exist in JSONB data
	systemFields := map[string]modelFieldInfo{
		"status":     {Name: "status", Type: "boolean"},
		"createtime": {Name: "createTime", Type: "datetime"},
		"creator":    {Name: "creator", Type: "string"},
		"maintainer": {Name: "maintainer", Type: "string"},
		"updated_at": {Name: "updated_at", Type: "datetime"},
	}

	// Process filter_groups JSON param as additional AND conditions
	if fg := strings.TrimSpace(r.URL.Query().Get("filter_groups")); fg != "" {
		var groups []map[string]string
		if err := json.Unmarshal([]byte(fg), &groups); err == nil {
			for _, group := range groups {
				for fieldName, val := range group {
					fieldName = strings.TrimSpace(fieldName)
					val = strings.TrimSpace(val)
					if fieldName == "" || val == "" {
						continue
					}
					fieldLower := strings.ToLower(fieldName)
					if fi, ok := knownFields[fieldLower]; ok {
						buildKnownFieldCondition(ctx, &conditions, &args, &argIdx, fi, "eq", val)
					} else if fi, ok := systemFields[fieldLower]; ok {
						buildKnownFieldCondition(ctx, &conditions, &args, &argIdx, fi, "eq", val)
					} else if fieldLower == "id" || fieldLower == "instanceid" || fieldLower == "instance_id" {
						conditions = append(conditions, fmt.Sprintf("t.id=$%d", argIdx))
						args = append(args, val)
						argIdx++
					}
				}
			}
		}
	}

	// Process filters JSON param: [{"field": "status", "operator": "eq", "value": "active"}, {"InstanceId": "xxx"}]
	if filtersJSON := strings.TrimSpace(r.URL.Query().Get("filters")); filtersJSON != "" {
		var filterItems []map[string]any
		if err := json.Unmarshal([]byte(filtersJSON), &filterItems); err == nil {
			for _, item := range filterItems {
				// Format 1: Structured filter item with field, operator, value
				if rawField, ok := item["field"]; ok {
					fieldName := strings.TrimSpace(fmt.Sprintf("%v", rawField))
					if fieldName == "" {
						continue
					}
					op := strings.TrimSpace(strings.ToLower(fmt.Sprintf("%v", item["operator"])))
					if op == "" {
						op = "eq"
					}
					rawVal := item["value"]
					val := fmt.Sprintf("%v", rawVal)
					if boolVal, ok := rawVal.(bool); ok {
						if boolVal {
							val = "true"
						} else {
							val = "false"
						}
					}
					if rawVal == nil {
						val = ""
					}

					fieldLower := strings.ToLower(fieldName)
					if fi, ok := knownFields[fieldLower]; ok {
						buildKnownFieldCondition(ctx, &conditions, &args, &argIdx, fi, op, val)
					} else if fi, ok := systemFields[fieldLower]; ok {
						buildKnownFieldCondition(ctx, &conditions, &args, &argIdx, fi, op, val)
					} else if fieldLower == "id" || fieldLower == "instanceid" || fieldLower == "instance_id" {
						switch op {
						case "like":
							conditions = append(conditions, fmt.Sprintf("t.id::text ILIKE $%d", argIdx))
							args = append(args, "%"+val+"%")
							argIdx++
						case "not_like", "notlike":
							conditions = append(conditions, fmt.Sprintf("t.id::text NOT ILIKE $%d", argIdx))
							args = append(args, "%"+val+"%")
							argIdx++
						case "ne", "neq", "!=":
							conditions = append(conditions, fmt.Sprintf("t.id <> $%d", argIdx))
							args = append(args, val)
							argIdx++
						case "in":
							vals := parseValuesList(val)
							if len(vals) > 0 {
								conditions = append(conditions, fmt.Sprintf("t.id = ANY($%d)", argIdx))
								args = append(args, pq.Array(vals))
								argIdx++
							}
						case "not_in", "notin":
							vals := parseValuesList(val)
							if len(vals) > 0 {
								conditions = append(conditions, fmt.Sprintf("NOT (t.id = ANY($%d))", argIdx))
								args = append(args, pq.Array(vals))
								argIdx++
							}
						case "is_empty", "empty", "is_null", "null":
							conditions = append(conditions, "t.id IS NULL")
						case "not_empty", "notempty", "not_null", "notnull", "is_not_empty", "is_not_null":
							conditions = append(conditions, "t.id IS NOT NULL")
						default:
							conditions = append(conditions, fmt.Sprintf("t.id=$%d", argIdx))
							args = append(args, val)
							argIdx++
						}
					}
					continue
				}

				// Format 2: Simple key-value map: {"InstanceId": "xxx"} or {"fieldName": {"operator": "value"}}
				for fieldName, rawVal := range item {
					fieldName = strings.TrimSpace(fieldName)
					if fieldName == "" {
						continue
					}
					fieldLower := strings.ToLower(fieldName)

					// Check if rawVal is a map like {"is_empty": ""} or {"contains": "xxx"}
					if subMap, ok := rawVal.(map[string]any); ok {
						for subOp, subVal := range subMap {
							op := strings.TrimSpace(strings.ToLower(subOp))
							if op == "" {
								op = "eq"
							}
							val := fmt.Sprintf("%v", subVal)
							if boolVal, ok := subVal.(bool); ok {
								if boolVal {
									val = "true"
								} else {
									val = "false"
								}
							}
							if subVal == nil {
								val = ""
							}

							if fi, ok := knownFields[fieldLower]; ok {
								buildKnownFieldCondition(ctx, &conditions, &args, &argIdx, fi, op, val)
							} else if fi, ok := systemFields[fieldLower]; ok {
								buildKnownFieldCondition(ctx, &conditions, &args, &argIdx, fi, op, val)
							} else if fieldLower == "id" || fieldLower == "instanceid" || fieldLower == "instance_id" {
								switch op {
								case "like":
									conditions = append(conditions, fmt.Sprintf("t.id::text ILIKE $%d", argIdx))
									args = append(args, "%"+val+"%")
									argIdx++
								case "not_like", "notlike":
									conditions = append(conditions, fmt.Sprintf("t.id::text NOT ILIKE $%d", argIdx))
									args = append(args, "%"+val+"%")
									argIdx++
								case "ne", "neq", "!=":
									conditions = append(conditions, fmt.Sprintf("t.id <> $%d", argIdx))
									args = append(args, val)
									argIdx++
								case "in":
									vals := parseValuesList(val)
									if len(vals) > 0 {
										conditions = append(conditions, fmt.Sprintf("t.id = ANY($%d)", argIdx))
										args = append(args, pq.Array(vals))
										argIdx++
									}
								case "not_in", "notin":
									vals := parseValuesList(val)
									if len(vals) > 0 {
										conditions = append(conditions, fmt.Sprintf("NOT (t.id = ANY($%d))", argIdx))
										args = append(args, pq.Array(vals))
										argIdx++
									}
								case "is_empty", "empty", "is_null", "null":
									conditions = append(conditions, "t.id IS NULL")
								case "not_empty", "notempty", "not_null", "notnull", "is_not_empty", "is_not_null":
									conditions = append(conditions, "t.id IS NOT NULL")
								default:
									conditions = append(conditions, fmt.Sprintf("t.id=$%d", argIdx))
									args = append(args, val)
									argIdx++
								}
							}
						}
						continue
					}

					val := fmt.Sprintf("%v", rawVal)

					if boolVal, ok := rawVal.(bool); ok {
						if boolVal {
							val = "true"
						} else {
							val = "false"
						}
					}

					if fi, ok := knownFields[fieldLower]; ok {
						buildKnownFieldCondition(ctx, &conditions, &args, &argIdx, fi, "eq", val)
					} else if fi, ok := systemFields[fieldLower]; ok {
						buildKnownFieldCondition(ctx, &conditions, &args, &argIdx, fi, "eq", val)
					} else if fieldLower == "id" || fieldLower == "instanceid" || fieldLower == "instance_id" {
						conditions = append(conditions, fmt.Sprintf("t.id=$%d", argIdx))
						args = append(args, val)
						argIdx++
					}
				}
			}
		}
	}
	for param, values := range r.URL.Query() {
		param = strings.TrimSpace(param)
		if len(values) == 0 || values[0] == "" {
			continue
		}
		// Skip reserved params
		if param == "model_definition_id" || param == "keyword" || param == "page" || param == "per_page" || param == "filter_groups" || param == "filters" || param == "with_defaults" {
			continue
		}

		val := values[0]

		// Parse operator suffix
		operator := "eq"
		fieldName := param
		if strings.HasSuffix(param, "__like") {
			operator = "like"
			fieldName = strings.TrimSuffix(param, "__like")
		} else if strings.HasSuffix(param, "__gte") {
			operator = "gte"
			fieldName = strings.TrimSuffix(param, "__gte")
		} else if strings.HasSuffix(param, "__lte") {
			operator = "lte"
			fieldName = strings.TrimSuffix(param, "__lte")
		} else if strings.HasSuffix(param, "__gt") {
			operator = "gt"
			fieldName = strings.TrimSuffix(param, "__gt")
		} else if strings.HasSuffix(param, "__lt") {
			operator = "lt"
			fieldName = strings.TrimSuffix(param, "__lt")
		}

		// First, check if this matches a model-defined field (case-insensitive).
		// Model fields take priority over special column aliases.
		fieldLower := strings.ToLower(fieldName)
		if fi, ok := knownFields[fieldLower]; ok {
			buildKnownFieldCondition(ctx, &conditions, &args, &argIdx, fi, operator, val)
			continue
		}
		if fi, ok := systemFields[fieldLower]; ok {
			buildKnownFieldCondition(ctx, &conditions, &args, &argIdx, fi, operator, val)
			continue
		}

		// Not a model field → check for special column aliases
		if fieldLower == "id" || fieldLower == "instanceid" || fieldLower == "instance_id" {
			switch operator {
			case "like":
				conditions = append(conditions, fmt.Sprintf("t.id::text ILIKE $%d", argIdx))
				args = append(args, "%"+val+"%")
			default:
				conditions = append(conditions, fmt.Sprintf("t.id=$%d", argIdx))
				args = append(args, val)
			}
			argIdx++
			continue
		}
	}

	// Keyword search as additional filter.
	// 除了当前模型自身的字段外，还会把关联模型里命中的数据一起纳入匹配范围：
	// 例如搜索「机房A」时，即使当前记录只保存了机房 ID，也能通过关联关系命中机房名称。
	// relation_match=0 时跳过关联扩展（工具库调试的参数选择器等场景只需要本模型数据）。
	if keyword != "" {
		lowerKeyword := "%" + strings.ToLower(keyword) + "%"
		keywordCond := fmt.Sprintf("(LOWER(t.data::text) LIKE $%d OR LOWER(t.id) LIKE $%d", argIdx, argIdx+1)
		args = append(args, lowerKeyword, lowerKeyword)
		argIdx += 2

		if relationKeywordMatchEnabled(r) {
			relationCond, relationArgs := buildKeywordRelationConditions(ctx, fields, keyword, &argIdx)
			if relationCond != "" {
				keywordCond += " OR " + relationCond
				args = append(args, relationArgs...)
			}
		}
		keywordCond += ")"
		conditions = append(conditions, keywordCond)
	}

	// Apply Data Scope (Row-level permission) condition
	curUserID := GetUserID(r)
	// username 只用于数据范围里 creator/maintainer 字段的匹配（数据值比对），不参与身份放行
	curUsername := GetUsername(r)
	if dataScopeCond, dataScopeArgs, nextIdx := BuildDataScopeCondition(ctx, curUserID, curUsername, modelSetting.ID, argIdx); dataScopeCond != "" {
		conditions = append(conditions, dataScopeCond)
		args = append(args, dataScopeArgs...)
		argIdx = nextIdx
	}

	whereClause := strings.Join(conditions, " AND ")

	var total int
	DB.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT COUNT(*) FROM %s t
		WHERE %s
	`, tableName, whereClause), args...).Scan(&total)

	rows, err := DB.QueryContext(ctx, fmt.Sprintf(`
		SELECT t.id, t.user_id, COALESCE(NULLIF(u.username, ''), t.user_id), t.model_definition_id, t.data, t.created_at, t.updated_at,
		       COALESCE(fat_fields.field_names, ARRAY[]::text[]),
		       COALESCE(fat_fields.field_names, ARRAY[]::text[]) <> ARRAY[]::text[]
		FROM %s t LEFT JOIN users u ON u.id = t.user_id
		LEFT JOIN LATERAL (
			SELECT array_agg(DISTINCT fat.field_name) AS field_names
			FROM model_field_alert_tasks fat
			WHERE fat.instance_id = t.id::text
		) fat_fields ON TRUE
		WHERE %s
		ORDER BY t.created_at DESC, t.id DESC LIMIT $%d OFFSET $%d
	`, tableName, whereClause, argIdx, argIdx+1), append(args, perPage, offset)...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	writeInstancesResponse(w, rows, total, page, perPage, fields, withDefaultsEnabled(r), modelSetting.ModelID, modelSetting.Name)
}

func ParseValuesList(val string) []string {
	return parseValuesList(val)
}

func parseValuesList(val string) []string {
	var list []string
	val = strings.TrimSpace(val)
	if val == "" {
		return list
	}
	if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
		var arr []any
		if err := json.Unmarshal([]byte(val), &arr); err == nil {
			for _, item := range arr {
				str := strings.TrimSpace(fmt.Sprintf("%v", item))
				if str != "" {
					list = append(list, str)
				}
			}
			return list
		}
	}
	// Split by comma, newline or whitespace
	val = strings.ReplaceAll(val, "，", ",")
	val = strings.ReplaceAll(val, "\n", ",")
	for _, part := range strings.Split(val, ",") {
		str := strings.TrimSpace(part)
		if str != "" {
			list = append(list, str)
		}
	}
	return list
}

// normalizeBooleanFilterValue converts human-friendly boolean words
// (e.g. 有效/无效/是/否/1/0) into Postgres-parseable boolean literals.
func normalizeBooleanFilterValue(val string) string {
	s := strings.ToLower(strings.TrimSpace(val))
	switch s {
	case "有效", "是", "yes", "y", "1", "true", "t", "on":
		return "true"
	case "无效", "否", "no", "n", "0", "false", "f", "off":
		return "false"
	}
	return s
}

// modelFieldInfo 保存模型字段的查询所需信息；relation 为关系字段的配置（可能为空）。
type modelFieldInfo struct {
	Name     string
	Type     string
	Relation map[string]any
}

// joinWhereClauses 把若干 SQL 条件拼成 WHERE 子句，自动忽略空条件。
func joinWhereClauses(parts ...string) string {
	var kept []string
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			kept = append(kept, "("+part+")")
		}
	}
	if len(kept) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(kept, " AND ")
}

// inverseRelatedInstanceIDsSubquery 生成「被来源模型记录关联到的当前实例 ID」集合子查询。
// 关联字段可能存单值也可能存 JSON 数组，这里把两种形态 UNION 成一份 ID 集合，并剔除空值，
// 保证 NOT IN 的语义与「不存在关联记录」一致。
// idCond 用于把范围收窄到指定的来源记录（如 rel.id = ANY($3)），为空表示整个来源模型。
func inverseRelatedInstanceIDsSubquery(sourceTable, sourceFieldName, idCond string) string {
	dataText := fmt.Sprintf("rel.data->>'%s'", sourceFieldName)
	dataJSON := fmt.Sprintf("rel.data->'%s'", sourceFieldName)
	singleWhere := joinWhereClauses(idCond,
		fmt.Sprintf("jsonb_typeof(%s) = 'string'", dataJSON),
		fmt.Sprintf("COALESCE(%s, '') <> ''", dataText),
	)
	arrayWhere := joinWhereClauses(idCond, "rel_elem IS NOT NULL", "rel_elem <> ''")
	return fmt.Sprintf(
		"(SELECT %s FROM %s rel%s UNION SELECT rel_elem FROM %s rel, jsonb_array_elements_text(CASE WHEN jsonb_typeof(%s) = 'array' THEN %s ELSE '[]'::jsonb END) AS rel_elem%s)",
		dataText, sourceTable, singleWhere, sourceTable, dataJSON, dataJSON, arrayWhere,
	)
}

// inverseRelationMatchCond 生成「当前实例是否被反向关系指向」的条件。
// 子查询不引用外层的 t，Postgres 只会执行一次并转成哈希集合；
// 之前逐行执行的相关 EXISTS 会对外层每一行全表扫描来源模型并展开 JSON 数组，
// 万级数据时整条查询会退化到分钟级，所以统一改成集合判断。
func inverseRelationMatchCond(sourceTable, sourceFieldName, idCond string, negated bool) string {
	sub := inverseRelatedInstanceIDsSubquery(sourceTable, sourceFieldName, idCond)
	if negated {
		return fmt.Sprintf("t.id NOT IN %s", sub)
	}
	return fmt.Sprintf("t.id IN %s", sub)
}

// buildInverseRelationFieldCondition 处理自动生成的反向关系字段筛选。
// 这类字段不在当前实例的 data 中存值，需要到来源模型里反查。
func buildInverseRelationFieldCondition(ctx context.Context, conditions *[]string, args *[]any, argIdx *int, relation map[string]any, operator, val string) bool {
	sourceModelID := toStr(relation["source_model_id"])
	sourceFieldName := toStr(relation["source_field_name"])
	if sourceModelID == "" || sourceFieldName == "" {
		return false
	}
	sourceModel, err := getModelSettingByID(ctx, sourceModelID)
	if err != nil {
		return false
	}
	tableName := GetPerInstanceTableName(sourceModel)
	exists, err := perInstanceExists(ctx, tableName)
	if err != nil || !exists {
		return false
	}
	placeholder := fmt.Sprintf("$%d", *argIdx)

	switch operator {
	case "eq", "=", "":
		*conditions = append(*conditions, inverseRelationMatchCond(tableName, sourceFieldName, "rel.id = "+placeholder, false))
		*args = append(*args, val)
		*argIdx++
	case "ne", "neq", "!=":
		*conditions = append(*conditions, inverseRelationMatchCond(tableName, sourceFieldName, "rel.id = "+placeholder, true))
		*args = append(*args, val)
		*argIdx++
	case "in":
		vals := parseValuesList(val)
		if len(vals) > 0 {
			*conditions = append(*conditions, inverseRelationMatchCond(tableName, sourceFieldName, "rel.id = ANY("+placeholder+")", false))
			*args = append(*args, pq.Array(vals))
			*argIdx++
		}
	case "not_in", "notin":
		vals := parseValuesList(val)
		if len(vals) > 0 {
			*conditions = append(*conditions, inverseRelationMatchCond(tableName, sourceFieldName, "rel.id = ANY("+placeholder+")", true))
			*args = append(*args, pq.Array(vals))
			*argIdx++
		}
	case "is_empty", "empty", "is_null", "null":
		*conditions = append(*conditions, inverseRelationMatchCond(tableName, sourceFieldName, "", true))
	case "not_empty", "notempty", "not_null", "notnull", "is_not_empty", "is_not_null":
		*conditions = append(*conditions, inverseRelationMatchCond(tableName, sourceFieldName, "", false))
	default:
		*conditions = append(*conditions, inverseRelationMatchCond(tableName, sourceFieldName, "rel.id = "+placeholder, false))
		*args = append(*args, val)
		*argIdx++
	}
	return true
}

// buildKnownFieldCondition 在普通字段条件之上，额外处理自动生成的反向关系字段。
func buildKnownFieldCondition(ctx context.Context, conditions *[]string, args *[]any, argIdx *int, field modelFieldInfo, operator, val string) {
	if field.Type == "relation" && toBool(field.Relation["auto_generated"]) {
		if buildInverseRelationFieldCondition(ctx, conditions, args, argIdx, field.Relation, operator, val) {
			return
		}
	}
	buildFieldCondition(conditions, args, argIdx, field.Name, field.Type, operator, val)
}

// relationValueMatchExpr 生成「关联字段是否指向某个实例 ID」的 SQL。
// 关联字段既可能是单值字符串，也可能是 JSON 数组，这里统一兼容两种情况。
func relationValueMatchExpr(fieldName, placeholder string) string {
	dataText := fmt.Sprintf("t.data->>'%s'", fieldName)
	dataJSON := fmt.Sprintf("t.data->'%s'", fieldName)
	return fmt.Sprintf(
		"(%s = %s OR EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(%s) = 'array' THEN %s ELSE '[]'::jsonb END) AS rel_elem WHERE rel_elem = %s))",
		dataText, placeholder, dataJSON, dataJSON, placeholder,
	)
}

// relationValueAnyExpr 与 relationValueMatchExpr 类似，但匹配一组实例 ID。
func relationValueAnyExpr(fieldName, placeholder string) string {
	dataText := fmt.Sprintf("t.data->>'%s'", fieldName)
	dataJSON := fmt.Sprintf("t.data->'%s'", fieldName)
	return fmt.Sprintf(
		"(%s = ANY(%s) OR EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(%s) = 'array' THEN %s ELSE '[]'::jsonb END) AS rel_elem WHERE rel_elem = ANY(%s)))",
		dataText, placeholder, dataJSON, dataJSON, placeholder,
	)
}

// relationKeywordMatchEnabled 判断关键字搜索是否要把关联模型的数据也纳入匹配范围。
// 默认开启；传 relation_match=0（或 false/off/no）时只按本模型字段做模糊匹配，
// 用于工具库调试参数选择器这类「只需要本模型数据、要求即时响应」的场景。
func relationKeywordMatchEnabled(r *http.Request) bool {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("relation_match"))) {
	case "0", "false", "off", "no", "none":
		return false
	}
	return true
}

// buildKeywordRelationConditions 为关键字搜索构建「关联数据命中」条件。
// 先在各关联模型的目标表里按关键字查出实例 ID（一次性集合查询），再判断当前模型记录是否关联了这些 ID：
// 正向关联字段直接判断本行 data，自动生成的反向关联字段则用「当前实例 ID IN (来源表聚合集合)」，
// 这样既兼容关联字段存单值/数组，也避免在外层每一行反复扫描来源模型表（万级数据时会慢到分钟级）。
func buildKeywordRelationConditions(ctx context.Context, fields []any, keyword string, argIdx *int) (string, []any) {
	lowerKeyword := "%" + strings.ToLower(keyword) + "%"

	// 同一个目标模型可能被多个关联字段引用，合并后只查询一次目标表。
	type keywordRelationField struct {
		Name     string
		Relation map[string]any
	}
	relationFieldsByTarget := map[string][]keywordRelationField{}
	for _, raw := range fields {
		field, ok := raw.(map[string]any)
		if !ok || toStr(field["type"]) != "relation" {
			continue
		}
		fieldName := toStr(field["name"])
		if fieldName == "" {
			continue
		}
		relation, ok := field["relation"].(map[string]any)
		if !ok {
			continue
		}
		targetModelID := toStr(relation["model_id"])
		if targetModelID == "" {
			continue
		}
		relationFieldsByTarget[targetModelID] = append(relationFieldsByTarget[targetModelID], keywordRelationField{
			Name:     fieldName,
			Relation: relation,
		})
	}
	if len(relationFieldsByTarget) == 0 {
		return "", nil
	}

	var parts []string
	var args []any
	seenParts := map[string]bool{}
	addPart := func(part string) {
		if part == "" || seenParts[part] {
			return
		}
		seenParts[part] = true
		parts = append(parts, part)
	}
	tableCache := map[string]string{}
	existsCache := map[string]bool{}
	resolveTable := func(modelID string) string {
		if tableName, ok := tableCache[modelID]; ok {
			return tableName
		}
		model, err := getModelSettingByID(ctx, modelID)
		if err != nil {
			return ""
		}
		tableName := GetPerInstanceTableName(model)
		tableCache[modelID] = tableName
		return tableName
	}
	tableAvailable := func(tableName string) bool {
		if tableName == "" {
			return false
		}
		if exists, ok := existsCache[tableName]; ok {
			return exists
		}
		exists, err := perInstanceExists(ctx, tableName)
		if err != nil {
			exists = false
		}
		existsCache[tableName] = exists
		return exists
	}
	// 目标模型固定排序，保证同样的模型生成的 SQL 稳定，便于观察与复用执行计划。
	targetModelIDs := make([]string, 0, len(relationFieldsByTarget))
	for targetModelID := range relationFieldsByTarget {
		targetModelIDs = append(targetModelIDs, targetModelID)
	}
	sort.Strings(targetModelIDs)

	for _, targetModelID := range targetModelIDs {
		fieldRefs := relationFieldsByTarget[targetModelID]
		tableName := resolveTable(targetModelID)
		if !tableAvailable(tableName) {
			continue
		}

		rows, err := DB.QueryContext(ctx, fmt.Sprintf(`
			SELECT id FROM %s
			WHERE LOWER(COALESCE(data, '{}'::jsonb)::text) LIKE $1 OR LOWER(id) LIKE $1
			LIMIT 5000
		`, tableName), lowerKeyword)
		if err != nil {
			continue
		}
		var matchedIDs []string
		for rows.Next() {
			var id string
			if scanErr := rows.Scan(&id); scanErr == nil && id != "" {
				matchedIDs = append(matchedIDs, id)
			}
		}
		rows.Close()
		if len(matchedIDs) == 0 {
			continue
		}

		placeholder := fmt.Sprintf("$%d", *argIdx)
		*argIdx++
		args = append(args, pq.Array(matchedIDs))
		for _, fieldRef := range fieldRefs {
			// 自动生成的反向关系字段：当前实例 data 里并没有存值，
			// 需要在来源模型表里把「关联到关键字命中记录的当前实例 ID」聚合成集合再判断。
			if toBool(fieldRef.Relation["auto_generated"]) {
				sourceModelID := toStr(fieldRef.Relation["source_model_id"])
				sourceFieldName := toStr(fieldRef.Relation["source_field_name"])
				sourceTable := resolveTable(sourceModelID)
				if sourceFieldName != "" && tableAvailable(sourceTable) {
					addPart(inverseRelationMatchCond(sourceTable, sourceFieldName, "rel.id = ANY("+placeholder+")", false))
					continue
				}
			}
			addPart(relationValueAnyExpr(fieldRef.Name, placeholder))
		}
	}

	if len(parts) == 0 {
		return "", nil
	}
	return strings.Join(parts, " OR "), args
}

// buildRelationFieldCondition 处理关联字段的高级查询条件，统一支持单值/数组关联。
func buildRelationFieldCondition(conditions *[]string, args *[]any, argIdx *int, fieldName, operator, val string) {
	placeholder := fmt.Sprintf("$%d", *argIdx)
	switch operator {
	case "eq", "=", "":
		*conditions = append(*conditions, relationValueMatchExpr(fieldName, placeholder))
		*args = append(*args, val)
		*argIdx++
	case "ne", "neq", "!=":
		*conditions = append(*conditions, "NOT "+relationValueMatchExpr(fieldName, placeholder))
		*args = append(*args, val)
		*argIdx++
	case "in":
		vals := parseValuesList(val)
		if len(vals) > 0 {
			*conditions = append(*conditions, relationValueAnyExpr(fieldName, placeholder))
			*args = append(*args, pq.Array(vals))
			*argIdx++
		}
	case "not_in", "notin":
		vals := parseValuesList(val)
		if len(vals) > 0 {
			*conditions = append(*conditions, "NOT "+relationValueAnyExpr(fieldName, placeholder))
			*args = append(*args, pq.Array(vals))
			*argIdx++
		}
	case "like", "contains":
		*conditions = append(*conditions, fmt.Sprintf(
			"(t.data->>'%s' ILIKE $%d OR t.data->'%s'::text ILIKE $%d)",
			fieldName, *argIdx, fieldName, *argIdx,
		))
		*args = append(*args, "%"+val+"%")
		*argIdx++
	case "not_like", "notlike", "not_contains", "notcontains":
		*conditions = append(*conditions, fmt.Sprintf(
			"NOT (t.data->>'%s' ILIKE $%d OR t.data->'%s'::text ILIKE $%d)",
			fieldName, *argIdx, fieldName, *argIdx,
		))
		*args = append(*args, "%"+val+"%")
		*argIdx++
	case "is_empty", "empty", "is_null", "null":
		*conditions = append(*conditions, fmt.Sprintf(
			"(t.data->'%s' IS NULL OR t.data->'%s' = 'null'::jsonb OR t.data->'%s' = '[]'::jsonb OR COALESCE(t.data->>'%s', '') = '')",
			fieldName, fieldName, fieldName, fieldName,
		))
	case "not_empty", "notempty", "not_null", "notnull", "is_not_empty", "is_not_null":
		*conditions = append(*conditions, fmt.Sprintf(
			"(t.data->'%s' IS NOT NULL AND t.data->'%s' <> 'null'::jsonb AND t.data->'%s' <> '[]'::jsonb AND COALESCE(t.data->>'%s', '') <> '')",
			fieldName, fieldName, fieldName, fieldName,
		))
	default:
		*conditions = append(*conditions, relationValueMatchExpr(fieldName, placeholder))
		*args = append(*args, val)
		*argIdx++
	}
}

func buildFieldCondition(conditions *[]string, args *[]any, argIdx *int, fieldName, fieldType, operator, val string) {
	if fieldType == "relation" {
		buildRelationFieldCondition(conditions, args, argIdx, fieldName, operator, val)
		return
	}
	if fieldType == "boolean" {
		val = normalizeBooleanFilterValue(val)
	}
	switch operator {
	case "like", "contains":
		if fieldType == "boolean" {
			*conditions = append(*conditions, fmt.Sprintf("LOWER(t.data->>'%s') LIKE $%d", fieldName, *argIdx))
		} else {
			*conditions = append(*conditions, fmt.Sprintf("t.data->>'%s' ILIKE $%d", fieldName, *argIdx))
		}
		*args = append(*args, "%"+val+"%")
		*argIdx++
	case "not_like", "notlike", "not_contains", "notcontains":
		if fieldType == "boolean" {
			*conditions = append(*conditions, fmt.Sprintf("LOWER(t.data->>'%s') NOT LIKE $%d", fieldName, *argIdx))
		} else {
			*conditions = append(*conditions, fmt.Sprintf("t.data->>'%s' NOT ILIKE $%d", fieldName, *argIdx))
		}
		*args = append(*args, "%"+val+"%")
		*argIdx++
	case "is_empty", "empty", "is_null", "null":
		if fieldType == "array" || fieldType == "json" {
			*conditions = append(*conditions, fmt.Sprintf("(t.data->>'%s' IS NULL OR t.data->>'%s' = '' OR t.data->'%s' = 'null'::jsonb OR t.data->'%s' = '[]'::jsonb OR t.data->'%s' = '{}'::jsonb)", fieldName, fieldName, fieldName, fieldName, fieldName))
		} else {
			*conditions = append(*conditions, fmt.Sprintf("(t.data->>'%s' IS NULL OR TRIM(t.data->>'%s') = '')", fieldName, fieldName))
		}
	case "not_empty", "notempty", "not_null", "notnull", "is_not_empty", "is_not_null":
		if fieldType == "array" || fieldType == "json" {
			*conditions = append(*conditions, fmt.Sprintf("(t.data->>'%s' IS NOT NULL AND t.data->>'%s' <> '' AND t.data->'%s' <> 'null'::jsonb AND t.data->'%s' <> '[]'::jsonb AND t.data->'%s' <> '{}'::jsonb)", fieldName, fieldName, fieldName, fieldName, fieldName))
		} else {
			*conditions = append(*conditions, fmt.Sprintf("(t.data->>'%s' IS NOT NULL AND TRIM(t.data->>'%s') <> '')", fieldName, fieldName))
		}
	case "ne", "neq", "!=":
		if fieldType == "boolean" {
			*conditions = append(*conditions, fmt.Sprintf("(t.data->>'%s')::boolean <> $%d", fieldName, *argIdx))
		} else if fieldType == "date" {
			*conditions = append(*conditions, fmt.Sprintf("LEFT(t.data->>'%s', 10) <> $%d", fieldName, *argIdx))
		} else {
			*conditions = append(*conditions, fmt.Sprintf("t.data->>'%s' <> $%d", fieldName, *argIdx))
		}
		*args = append(*args, val)
		*argIdx++
	case "gte", ">=":
		*conditions = append(*conditions, buildFieldCompare(fieldName, fieldType, ">=", *argIdx))
		*args = append(*args, val)
		*argIdx++
	case "lte", "<=":
		*conditions = append(*conditions, buildFieldCompare(fieldName, fieldType, "<=", *argIdx))
		*args = append(*args, val)
		*argIdx++
	case "gt", ">":
		*conditions = append(*conditions, buildFieldCompare(fieldName, fieldType, ">", *argIdx))
		*args = append(*args, val)
		*argIdx++
	case "lt", "<":
		*conditions = append(*conditions, buildFieldCompare(fieldName, fieldType, "<", *argIdx))
		*args = append(*args, val)
		*argIdx++
	case "in":
		vals := parseValuesList(val)
		if fieldType == "boolean" {
			for i := range vals {
				vals[i] = normalizeBooleanFilterValue(vals[i])
			}
		}
		if len(vals) > 0 {
			*conditions = append(*conditions, fmt.Sprintf("t.data->>'%s' = ANY($%d)", fieldName, *argIdx))
			*args = append(*args, pq.Array(vals))
			*argIdx++
		}
	case "not_in", "notin":
		vals := parseValuesList(val)
		if fieldType == "boolean" {
			for i := range vals {
				vals[i] = normalizeBooleanFilterValue(vals[i])
			}
		}
		if len(vals) > 0 {
			*conditions = append(*conditions, fmt.Sprintf("NOT (t.data->>'%s' = ANY($%d))", fieldName, *argIdx))
			*args = append(*args, pq.Array(vals))
			*argIdx++
		}
	default: // exact match / eq / =
		if fieldType == "boolean" {
			*conditions = append(*conditions, fmt.Sprintf("(t.data->>'%s')::boolean = $%d", fieldName, *argIdx))
		} else if fieldType == "date" {
			*conditions = append(*conditions, fmt.Sprintf("LEFT(t.data->>'%s', 10) = $%d", fieldName, *argIdx))
		} else {
			*conditions = append(*conditions, fmt.Sprintf("t.data->>'%s'=$%d", fieldName, *argIdx))
		}
		*args = append(*args, val)
		*argIdx++
	}
}

func buildFieldCompare(fieldName, fieldType, op string, argIdx int) string {
	switch fieldType {
	case "number", "float":
		return fmt.Sprintf("CAST(t.data->>'%s' AS NUMERIC) %s $%d", fieldName, op, argIdx)
	case "boolean":
		return fmt.Sprintf("(t.data->>'%s')::boolean %s $%d", fieldName, op, argIdx)
	case "date":
		// date 类型只比较日期部分，兼容历史数据里带时分秒的情况
		return fmt.Sprintf("LEFT(t.data->>'%s', 10) %s $%d", fieldName, op, argIdx)
	case "datetime":
		return fmt.Sprintf("t.data->>'%s' %s $%d", fieldName, op, argIdx)
	default:
		return fmt.Sprintf("t.data->>'%s' %s $%d", fieldName, op, argIdx)
	}
}

func writeInstancesResponse(w http.ResponseWriter, rows *sql.Rows, total, page, perPage int, fields []any, withDefaults bool, modelID, modelName string) {
	var result []ModelInstance
	for rows.Next() {
		var mi ModelInstance
		if err := rows.Scan(&mi.ID, &mi.UserID, &mi.Username, &mi.ModelDefinitionID, &mi.Data, &mi.CreatedAt, &mi.UpdatedAt, pq.Array(&mi.FieldAlertFields), &mi.HasFieldAlerts); err != nil {
			continue
		}
		// 整个列表都限定在同一个模型下，模型信息在循环外取一次即可，无需再 JOIN model_settings
		mi.ModelID, mi.ModelName = modelID, modelName
		if withDefaults {
			mi.Data = fillInstanceDataDefaults(mi.Data, fields)
		}
		result = append(result, mi)
	}
	if err := rows.Err(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if result == nil {
		result = []ModelInstance{}
	}
	JsonPaginated(w, result, total, page, perPage)
}

// @Summary      获取模型实例详情
// @Description  根据ID获取单个模型实例
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Instance ID"
// @Param        with_defaults query bool false "1(fill data keys missing from the model definition) or 0(raw sparse data); 不传则取配置 MODEL_DATA.instances_with_defaults"
// @Success      200  {object}  ModelInstance
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/{id} [get]
func GetModelInstance(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var modelDefID, modelID, modelName string
	var fieldsRaw json.RawMessage
	err := DB.QueryRowContext(ctx, `
		SELECT i.model_definition_id, ms.model_id, ms.name, ms.fields
		FROM model_instance_index i
		JOIN model_settings ms ON ms.id = i.model_definition_id
		WHERE i.id=$1
	`, id).Scan(&modelDefID, &modelID, &modelName, &fieldsRaw)
	if err != nil {
		JsonError(w, "模型实例不存在", 404)
		return
	}

	tableName := GetPerInstanceTableNameByModelID(modelID)
	var mi ModelInstance
	row := DB.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT t.id, t.user_id, COALESCE(NULLIF(u.username, ''), t.user_id), t.model_definition_id, t.data, t.created_at, t.updated_at
		FROM %s t LEFT JOIN users u ON u.id = t.user_id WHERE t.id=$1
	`, tableName), id)
	err = row.Scan(&mi.ID, &mi.UserID, &mi.Username, &mi.ModelDefinitionID, &mi.Data, &mi.CreatedAt, &mi.UpdatedAt)
	if err != nil {
		JsonError(w, "模型实例不存在", 404)
		return
	}
	mi.ModelID, mi.ModelName = modelID, modelName
	// 详情与列表共用同一个 with_defaults 开关：同步脚本按 ID 回查单条时也要拿到恒定的键集合。
	if withDefaultsEnabled(r) {
		mi.Data = fillInstanceDataDefaults(mi.Data, parseFields(fieldsRaw))
	}
	JsonOK(w, mi)
}

// modelRefKeysOfModel 给出一个模型定义的两种合法引用形态：定义主键 uuid 与业务 model_id。
// 关系字段里的 model_id / source_model_id 两种都出现过（前端编辑字段写的是 uuid，
// 模型导入归一后写的是业务 model_id），任何一处解析都必须同时接受两者。
func modelRefKeysOfModel(ms *ModelSetting) []string {
	keys := make([]string, 0, 2)
	if ms == nil {
		return keys
	}
	for _, k := range []string{ms.ID, ms.ModelID} {
		if k != "" {
			keys = append(keys, k)
		}
	}
	return keys
}

// modelRefMatches 判断关系字段里记的模型引用是否指向给定模型定义（双键语义）。
func modelRefMatches(ms *ModelSetting, ref string) bool {
	if ref == "" || ms == nil {
		return false
	}
	return ref == ms.ID || (ms.ModelID != "" && ref == ms.ModelID)
}

func getModelSettingByID(ctx context.Context, id string) (*ModelSetting, error) {
	var ms ModelSetting
	err := DB.QueryRowContext(ctx, `
		SELECT ms.id, ms.user_id, COALESCE(u.username, ''), ms.model_id, ms.name, ms.description, ms.category, ms.category_l1, COALESCE(ms.category_l3, ''), ms.fields,
		       COALESCE(ms.approval_enabled, FALSE), COALESCE(ms.approver_ids, '[]'::jsonb), COALESCE(ms.is_hidden, FALSE),
		       COALESCE(ms.auto_match_enabled, FALSE), COALESCE(ms.auto_match_cron, ''), ms.auto_match_last_run_at::text,
		       COALESCE(ms.auto_match_last_status, ''), COALESCE(ms.auto_match_last_error, ''),
		       COALESCE(ms.null_alert, FALSE), COALESCE(ms.null_alert_fields, '[]'::jsonb),
		       COALESCE(ms.null_alert_mode, 'repeat'), COALESCE(ms.null_alert_interval_hours, 24), ms.null_alert_last_sent_at::text,
		       COALESCE(ms.notify_config_ids, '[]'::jsonb),
		       COALESCE(ms.inherited_from, '[]'::jsonb),
		       ms.created_at, ms.updated_at
		FROM model_settings ms LEFT JOIN users u ON u.id = ms.user_id WHERE (ms.id=$1 OR ms.model_id=$1)
	`, id).Scan(&ms.ID, &ms.UserID, &ms.Username, &ms.ModelID, &ms.Name, &ms.Description, &ms.Category, &ms.CategoryL1, &ms.CategoryL3, &ms.Fields,
		&ms.ApprovalEnabled, &ms.ApproverIDs, &ms.IsHidden, &ms.AutoMatchEnabled, &ms.AutoMatchCron, &ms.AutoMatchLastRunAt,
		&ms.AutoMatchLastStatus, &ms.AutoMatchLastError, &ms.NullAlert, &ms.NullAlertFields,
		&ms.NullAlertMode, &ms.NullAlertIntervalHours, &ms.NullAlertLastSentAt,
		&ms.NotifyConfigIDs, &ms.InheritedFrom, &ms.CreatedAt, &ms.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &ms, nil
}

func getModelSettingByIDTx(ctx context.Context, tx *sql.Tx, id string) (*ModelSetting, error) {
	var ms ModelSetting
	err := tx.QueryRowContext(ctx, `
		SELECT ms.id, ms.user_id, COALESCE(u.username, ''), ms.model_id, ms.name, ms.description, ms.category, ms.category_l1, COALESCE(ms.category_l3, ''), ms.fields,
		       COALESCE(ms.approval_enabled, FALSE), COALESCE(ms.approver_ids, '[]'::jsonb), COALESCE(ms.is_hidden, FALSE),
		       COALESCE(ms.auto_match_enabled, FALSE), COALESCE(ms.auto_match_cron, ''), ms.auto_match_last_run_at::text,
		       COALESCE(ms.auto_match_last_status, ''), COALESCE(ms.auto_match_last_error, ''),
		       COALESCE(ms.null_alert, FALSE), COALESCE(ms.null_alert_fields, '[]'::jsonb),
		       COALESCE(ms.null_alert_mode, 'repeat'), COALESCE(ms.null_alert_interval_hours, 24), ms.null_alert_last_sent_at::text,
		       COALESCE(ms.notify_config_ids, '[]'::jsonb),
		       COALESCE(ms.inherited_from, '[]'::jsonb),
		       ms.created_at, ms.updated_at
		FROM model_settings ms LEFT JOIN users u ON u.id = ms.user_id WHERE (ms.id=$1 OR ms.model_id=$1)
	`, id).Scan(&ms.ID, &ms.UserID, &ms.Username, &ms.ModelID, &ms.Name, &ms.Description, &ms.Category, &ms.CategoryL1, &ms.CategoryL3, &ms.Fields,
		&ms.ApprovalEnabled, &ms.ApproverIDs, &ms.IsHidden, &ms.AutoMatchEnabled, &ms.AutoMatchCron, &ms.AutoMatchLastRunAt,
		&ms.AutoMatchLastStatus, &ms.AutoMatchLastError, &ms.NullAlert, &ms.NullAlertFields,
		&ms.NullAlertMode, &ms.NullAlertIntervalHours, &ms.NullAlertLastSentAt,
		&ms.NotifyConfigIDs, &ms.InheritedFrom, &ms.CreatedAt, &ms.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &ms, nil
}

var ipv4Regex = regexp.MustCompile(`^((25[0-5]|2[0-4]\d|1\d{2}|[1-9]\d|[1-9]|0)\.){3}(25[0-5]|2[0-4]\d|1\d{2}|[1-9]\d|[1-9]|0)$`)

func normalizeInstanceData(data map[string]any, fields []any, username string, isCreate bool) (map[string]any, []string) {
	var errors []string
	result := make(map[string]any)

	// 维护人：始终记录当前操作用户（创建时=创建人，修改时=修改人）
	result["maintainer"] = username

	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		fname := toStr(f["name"])
		ftype := toStr(f["type"])
		existingVal, hasExisting := data[fname]
		// 显式 null 一律按「未填」处理。读侧 with_defaults 会把无值的 number/float/boolean 补成 null，
		// 而部分前端编辑框（如 VC 管理）是把接口返回的 data 原样 spread 进提交体的；
		// 若把 null 当成有值往下走，toFloat64(nil)=0 / toBool(nil)=false 会把「没填」落库成真实的 0 / 无效，
		// status 更会被误判为 false（数据状态翻成无效）。置为未填后走既有的缺省/必填校验/合并保留分支。
		if existingVal == nil {
			hasExisting = false
		}

		switch fname {
		case "status":
			if isCreate {
				result[fname] = true
			} else if hasExisting {
				result[fname] = toBool(existingVal)
			} else {
				result[fname] = true
			}
			continue
		case "createTime":
			if hasExisting && existingVal != "" {
				result[fname] = existingVal
			} else if isCreate {
				loc, err := time.LoadLocation("Asia/Shanghai")
				if err != nil {
					loc = time.FixedZone("CST", 8*3600)
				}
				result[fname] = time.Now().In(loc).Format("2006-01-02 15:04:05")
			}
			continue
		case "creator":
			// 创建人仅在「创建」且未提交时自动写当前用户；更新时若未提交则不写入结果，
			// 由合并逻辑保留库中原创建人（部分前端编辑表单不提交系统字段，此前会被误覆盖为操作人）
			if hasExisting && existingVal != "" {
				result[fname] = existingVal
			} else if isCreate {
				result[fname] = username
			}
			continue
		case "maintainer":
			result[fname] = username
			continue
		case "updated_at":
			loc, err := time.LoadLocation("Asia/Shanghai")
			if err != nil {
				loc = time.FixedZone("CST", 8*3600)
			}
			result[fname] = time.Now().In(loc).Format("2006-01-02 15:04:05")
			continue
		}

		if !hasExisting {
			if dv, ok := f["default_value"]; ok && dv != nil && dv != "" {
				switch ftype {
				case "number", "float":
					result[fname] = toFloat64(dv)
				case "boolean":
					result[fname] = toBool(dv)
				case "json", "struct", "array":
					if s, ok := dv.(string); ok {
						var parsed any
						if json.Unmarshal([]byte(s), &parsed) == nil {
							result[fname] = parsed
						} else {
							result[fname] = dv
						}
					} else {
						result[fname] = dv
					}
				default:
					result[fname] = dv
				}
				continue
			}
			if toBool(f["required"]) && fname != "status" {
				errors = append(errors, fmt.Sprintf("%s 是必填字段", toStr(f["label"])))
			}
			continue
		}

		switch ftype {
		case "number", "float":
			result[fname] = toFloat64(existingVal)
		case "boolean":
			result[fname] = toBool(existingVal)
		case "json", "struct", "array":
			if s, ok := existingVal.(string); ok {
				var parsed any
				if json.Unmarshal([]byte(s), &parsed) == nil {
					result[fname] = parsed
				} else {
					result[fname] = existingVal
				}
			} else {
				result[fname] = existingVal
			}
		case "enum":
			if existingVal != nil && existingVal != "" {
				enumOpts := f["enum_options"]
				if optsArr, ok := enumOpts.([]any); ok && len(optsArr) > 0 {
					valid := false
					valStr := fmt.Sprint(existingVal)
					for _, opt := range optsArr {
						if optMap, ok := opt.(map[string]any); ok {
							if toStr(optMap["value"]) == valStr {
								valid = true
								break
							}
						} else if fmt.Sprint(opt) == valStr {
							valid = true
							break
						}
					}
					if !valid {
						errors = append(errors, fmt.Sprintf("%s 的值 %q 不在枚举选项中", toStr(f["label"]), valStr))
					}
				}
			}
			result[fname] = existingVal
		case "relation":
			if rel, ok := f["relation"].(map[string]any); ok {
				relType := toStr(rel["relation_type"])
				if isMultiRelation(relType) {
					if arr, ok := existingVal.([]any); ok {
						result[fname] = arr
					} else if existingVal == "" || existingVal == nil {
						result[fname] = []any{}
					} else {
						result[fname] = []any{existingVal}
					}
				} else {
					result[fname] = existingVal
				}
			} else {
				result[fname] = existingVal
			}
		case "ip":
			ipVer := strings.ToLower(toStr(f["ip_version"]))
			if ipVer == "" || ipVer == "ipv4" {
				valStr := strings.TrimSpace(fmt.Sprint(existingVal))
				if valStr != "" && valStr != "<nil>" {
					if !ipv4Regex.MatchString(valStr) {
						errors = append(errors, fmt.Sprintf("%s 格式不正确，必须为合法的 IPv4 地址", toStr(f["label"])))
					}
				}
			}
			result[fname] = existingVal
		default:
			result[fname] = existingVal
		}

		if toBool(f["required"]) {
			if v, ok := result[fname]; !ok || isEmptyFieldValue(v) {
				if fname != "status" {
					errors = append(errors, fmt.Sprintf("%s 是必填字段", toStr(f["label"])))
				}
			}
		}
	}

	// 字段绑定了数据处理脚本时，在入库前转换字段值（如 "12U" → "12"）。
	if configs := buildValueScriptConfigs(fields); len(configs) > 0 {
		items := []map[string]any{result}
		applyValueScripts(configs, items)
	}

	return result, errors
}

// isEmptyFieldValue 判断必填校验下字段值是否视为「未填」：
// nil、空字符串以及空数组（一对多/多对多关系会被归一化为 []any{}）都算未填；
// 数字 0、布尔 false 等是有效取值，不在此列。
func isEmptyFieldValue(v any) bool {
	switch val := v.(type) {
	case nil:
		return true
	case string:
		return val == ""
	case []any:
		return len(val) == 0
	case []string:
		return len(val) == 0
	}
	return false
}

func isMultiRelation(relType string) bool {
	// 统一走归一化，避免下划线/驼峰两套写法或未来新增写法被静默判成「单选单值」。
	// manyToOne 为单选单值：一条 A 记录只能绑定一个 B（允许多条 A 共享同一 B）。
	nt := normalizeRelationType(relType)
	return nt == "oneToMany" || nt == "manyToMany"
}

func toFloat64(v any) float64 {
	switch val := v.(type) {
	case float64:
		return val
	case float32:
		return float64(val)
	case int64:
		return float64(val)
	case int:
		return float64(val)
	case string:
		f, _ := strconv.ParseFloat(val, 64)
		return f
	case json.Number:
		f, _ := val.Float64()
		return f
	}
	return 0
}

type uniquePair struct {
	name  string
	label string
	value string
}

func collectUniquePairs(fields []any, data map[string]any) []uniquePair {
	var pairs []uniquePair
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if !toBool(f["unique"]) {
			continue
		}
		if rel, ok := f["relation"].(map[string]any); ok && toBool(rel["auto_generated"]) {
			continue
		}
		fname := toStr(f["name"])
		val := data[fname]
		if val == nil || val == "" {
			continue
		}
		pairs = append(pairs, uniquePair{name: fname, label: toStr(f["label"]), value: fmt.Sprint(val)})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].name < pairs[j].name })
	return pairs
}

func uniqueCompositeKey(pairs []uniquePair) string {
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, p.name+"="+p.value)
	}
	return strings.Join(parts, "\x1f")
}

func uniqueLockKey(userID, modelDefID string, pairs []uniquePair) string {
	return fmt.Sprintf("unique_%s_%s_%s", userID, modelDefID, strings.ReplaceAll(uniqueCompositeKey(pairs), "\x1f", "&"))
}

func findExistingByUniqueFields(ctx context.Context, tx *sql.Tx, userID, modelDefID string, fields []any, data map[string]any, tableName string) (string, error) {
	pairs := collectUniquePairs(fields, data)
	if len(pairs) == 0 {
		return "", nil
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, uniqueLockKey(userID, modelDefID, pairs)); err != nil {
		return "", fmt.Errorf("唯一校验加锁失败：%v", err)
	}
	query := fmt.Sprintf(`SELECT id FROM %s WHERE model_definition_id=$1`, tableName)
	args := []any{modelDefID}
	for _, p := range pairs {
		args = append(args, p.name, p.value)
		query += fmt.Sprintf(` AND data->>$%d=$%d`, len(args)-1, len(args))
	}
	query += ` LIMIT 1 FOR UPDATE`
	var existingID string
	err := tx.QueryRowContext(ctx, query, args...).Scan(&existingID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("联合唯一查询失败：%v", err)
	}
	return existingID, nil
}

func validateUniqueFields(ctx context.Context, tx *sql.Tx, userID, modelDefID string, fields []any, data map[string]any, excludeID string, tableName string) []string {
	var errors []string
	pairs := collectUniquePairs(fields, data)
	if len(pairs) == 0 {
		return errors
	}
	labels := make([]string, 0, len(pairs))
	for _, p := range pairs {
		labels = append(labels, p.label)
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, uniqueLockKey(userID, modelDefID, pairs)); err != nil {
		errors = append(errors, fmt.Sprintf("唯一校验加锁失败：%v", err))
		return errors
	}
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE model_definition_id=$1`, tableName)
	args := []any{modelDefID}
	for _, p := range pairs {
		args = append(args, p.name, p.value)
		query += fmt.Sprintf(` AND data->>$%d=$%d`, len(args)-1, len(args))
	}
	if excludeID != "" {
		query += fmt.Sprintf(` AND id!=$%d`, len(args)+1)
		args = append(args, excludeID)
	}
	var count int
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		errors = append(errors, fmt.Sprintf("联合唯一校验查询失败：%v", err))
		return errors
	}
	if count > 0 {
		errors = append(errors, fmt.Sprintf("联合唯一字段[%s]的组合值已存在", strings.Join(labels, "+")))
	}
	return errors
}

// uniqueConflictError 拼装「新建实例时唯一字段取值已存在」的中文提示：
// 点明冲突字段、取值以及被哪条实例占用，并引导用户去「编辑」而不是靠新建覆盖。
func uniqueConflictError(fields []any, data map[string]any, existingData map[string]any) error {
	pairs := collectUniquePairs(fields, data)
	labels := make([]string, 0, len(pairs))
	values := make([]string, 0, len(pairs))
	for _, p := range pairs {
		label := p.label
		if label == "" {
			label = p.name
		}
		labels = append(labels, label)
		values = append(values, p.value)
	}
	msg := fmt.Sprintf("唯一字段「%s」的值「%s」已存在", strings.Join(labels, "、"), strings.Join(values, "、"))
	if name := instanceDisplayName(fields, existingData); name != "" {
		msg += fmt.Sprintf("（已有一条实例：%s）", name)
	}
	msg += "，新建实例不会覆盖已有数据；需要修改这个值请到列表对该实例点「编辑」"
	return fmt.Errorf("%s", msg)
}

func validateOneToOneConstraints(ctx context.Context, tx *sql.Tx, userID string, fields []any, data map[string]any, excludeID string, modelDefID, modelID, modelName string) []string {
	var errors []string
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if toStr(f["type"]) != "relation" {
			continue
		}
		rel, ok := f["relation"].(map[string]any)
		if !ok {
			continue
		}
		relType := toStr(rel["relation_type"])
		fname := toStr(f["name"])

		// 独占约束：被引用目标只能归属当前模型中的一条记录。
		// oneToOne（一对一）与 oneToMany（一对多）目标独占，冲突时报错拒绝；
		// manyToOne（多对一）与 manyToMany（多对多）允许多源共享同一目标。
		// 反向字段（auto_generated）生成时类型已取反（如 A 的 oneToMany 在 B 侧是 manyToOne），
		// 自身类型即代表「当前这一侧写值时目标是否独占」：
		// manyToOne 反向字段允许多条记录共享同一目标，oneToMany 反向字段则要求目标独占。
		exclusive := isExclusiveRelation(relType)
		if !exclusive {
			continue
		}

		targetIDs := extractRelationTargetIDs(data[fname])
		if len(targetIDs) == 0 {
			continue
		}
		tableName := GetPerInstanceTableNameByModelID(modelID)
		for _, tid := range targetIDs {
			// FOR UPDATE 锁住可能的占用行，避免并发请求同时通过检查造成重复独占。
			// 同时匹配精确标量值与数组元素，避免目标以数组形式存储时漏检。
			// 注意：FOR UPDATE 必须位于 LIMIT 之后（语句末尾），不能在 WHERE 条件中间拼接。
			query := fmt.Sprintf(`SELECT id, data FROM %s WHERE model_definition_id=$1 AND ((data->$2) ? $3 OR data->>$2=$3)`, tableName)
			args := []any{modelDefID, fname, tid}
			if excludeID != "" {
				query += ` AND id!=$4`
				args = append(args, excludeID)
			}
			query += ` LIMIT 3 FOR UPDATE`
			rows, err := tx.QueryContext(ctx, query, args...)
			if err != nil {
				errors = append(errors, fmt.Sprintf("%s 关系约束校验失败：%v", toStr(f["label"]), err))
				continue
			}
			var occupants []string
			for rows.Next() {
				var oid string
				var odata json.RawMessage
				if err := rows.Scan(&oid, &odata); err != nil {
					continue
				}
				name := instanceDisplayName(fields, parseInstanceData(odata))
				if name == "" {
					name = "未命名数据"
				}
				occupants = append(occupants, fmt.Sprintf("%s(实例ID:%s)", name, shortInstanceID(oid)))
			}
			rows.Close()
			if len(occupants) > 0 {
				targetLabel := relationTargetDisplay(ctx, tx, toStr(rel["model_id"]), tid)
				modelPart := ""
				if modelName != "" {
					modelPart = fmt.Sprintf("模型「%s」中的", modelName)
				}
				errors = append(errors, fmt.Sprintf("%s 的关联目标「%s」已被%s数据「%s」绑定，请选择其他目标", toStr(f["label"]), targetLabel, modelPart, strings.Join(occupants, "、")))
				break
			}
		}
	}
	return errors
}

// shortInstanceID 截取实例 ID 前 8 位用于错误提示，便于定位又不至于过长
func shortInstanceID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// relationTargetDisplay 查询关联目标实例的展示名称（取目标模型的主展示字段），查不到时回退为原始 ID
func relationTargetDisplay(ctx context.Context, tx *sql.Tx, targetModelID, targetID string) string {
	if targetModelID == "" || targetID == "" {
		return targetID
	}
	var targetMS ModelSetting
	if err := tx.QueryRowContext(ctx, `
		SELECT id, model_id, fields FROM model_settings WHERE id=$1 OR model_id=$1 LIMIT 1
	`, targetModelID).Scan(&targetMS.ID, &targetMS.ModelID, &targetMS.Fields); err != nil {
		return targetID
	}
	displayFieldName := getPrimaryDisplayFieldName(parseFields(targetMS.Fields))
	if displayFieldName == "" {
		return targetID
	}
	targetTableName := GetPerInstanceTableName(&targetMS)
	var displayVal string
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT data->>$1 FROM %s WHERE id=$2`, targetTableName), displayFieldName, targetID).Scan(&displayVal); err == nil && displayVal != "" {
		return displayVal
	}
	return targetID
}

// extractRelationTargetIDs 从关系字段值中提取目标 ID 列表，
// 兼容标量值、字符串形式的单个 ID 或 JSON 数组、真正的数组。
// validateBatchExclusiveConflicts 检测同一批待插入记录之间的「独占目标」冲突。
// 单条路径在插入前校验会查询已有 DB，但批量插入时各批次记录尚未落库，
// 因此需在本批次内部交叉检查，避免两条同批记录绑定同一个独占目标。
func validateBatchExclusiveConflicts(ctx context.Context, tx *sql.Tx, items []*preparedItem) []string {
	var errs []string
	for _, item := range items {
		// 遍历每条记录的全部独占关系字段
		for _, raw := range item.fields {
			f, ok := raw.(map[string]any)
			if !ok || toStr(f["type"]) != "relation" {
				continue
			}
			rel, ok := f["relation"].(map[string]any)
			if !ok {
				continue
			}
			// 独占判定一律按字段自身的 relation_type：反向字段生成时类型已取反，
			// 自身类型就是该侧写值时的独占语义（manyToOne 允许共享，oneToMany 目标独占）。
			exclusive := isExclusiveRelation(toStr(rel["relation_type"]))
			if !exclusive {
				continue
			}
			fname := toStr(f["name"])
			// 该条记录绑定的目标
			targets := extractRelationTargetIDs(item.data[fname])
			if len(targets) == 0 {
				continue
			}
			// 与同模型其余待写入记录比对，检测是否有其它记录绑定了相同目标。
			// 更新既有记录之间也可能互冲（同一批里把同一目标改绑到两条不同记录），
			// 仅当指向同一条既有记录（existingID 相同）时才视为自身，跳过。
			for _, other := range items {
				if other == item {
					continue
				}
				if other.model.ID != item.model.ID {
					continue
				}
				if item.existingID != "" && other.existingID != "" && item.existingID == other.existingID {
					continue // 同一条既有记录，不构成冲突
				}
				otherTargets := extractRelationTargetIDs(other.data[fname])
				for _, ot := range otherTargets {
					for _, tgt := range targets {
						if ot == tgt {
							errs = append(errs, fmt.Sprintf("字段「%s」的目标 %s 在本次批量导入中被多条记录同时绑定", toStr(f["label"]), tgt))
						}
					}
				}
			}
		}
	}
	return errs
}

func extractRelationTargetIDs(val any) []string {
	var ids []string
	switch v := val.(type) {
	case []any:
		for _, item := range v {
			s := fmt.Sprint(item)
			if s != "" && s != "<nil>" {
				ids = append(ids, s)
			}
		}
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" || trimmed == "<nil>" {
			return nil
		}
		if strings.HasPrefix(trimmed, "[") {
			var arr []any
			if err := json.Unmarshal([]byte(trimmed), &arr); err == nil {
				for _, item := range arr {
					s := fmt.Sprint(item)
					if s != "" && s != "<nil>" {
						ids = append(ids, s)
					}
				}
				return ids
			}
		}
		if trimmed != "" && trimmed != "<nil>" {
			ids = append(ids, trimmed)
		}
	default:
		s := fmt.Sprint(v)
		if s != "" && s != "<nil>" {
			ids = append(ids, s)
		}
	}
	return ids
}

// @Summary      创建模型实例
// @Description  创建一个新的模型实例，支持动态数据字段
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Instance payload (model_definition_id, data)"
// @Success      200   {object}  ModelInstance
// @Failure      400   {object}  map[string]string
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances [post]

type modelSyncRecord struct {
	ModelID string
	Fields  []any
	ID      string
	Data    map[string]any
}

// uniqueConflictMode 决定「新建实例」命中唯一字段取值时的处理方式。
type uniqueConflictMode int

const (
	// uniqueConflictUpsert 命中唯一键则合并更新原记录：Agent 数据上报、资产发现脚本回写等
	// 程序化写入依赖这个语义保证重复上报的幂等，不能改成报错。
	uniqueConflictUpsert uniqueConflictMode = iota
	// uniqueConflictReject 直接报错：页面上的「新建实例」，避免填了重复的 uuid
	// 就把库里已有的数据静默改掉（用户以为新建了一条，实际更新了旧的）。
	uniqueConflictReject
)

func createSingleModelInstance(ctx context.Context, tx *sql.Tx, userID, username string, body map[string]any, conflict uniqueConflictMode) (*modelSyncRecord, error) {
	modelDefID := strings.TrimSpace(toStr(body["model_definition_id"]))
	if modelDefID == "" {
		return nil, fmt.Errorf("模型定义不能为空")
	}

	model, err := getModelSettingByIDTx(ctx, tx, modelDefID)
	if err != nil {
		return nil, fmt.Errorf("模型不存在")
	}
	fields := parseFields(model.Fields)

	rawData, ok := body["data"]
	if !ok {
		return nil, fmt.Errorf("数据不能为空")
	}
	dataMap, ok := rawData.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("数据格式错误")
	}

	normalized, errs := normalizeInstanceData(dataMap, fields, username, true)
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(errs, "；"))
	}

	if relErrs := resolveRelationValues(ctx, tx, userID, fields, normalized); len(relErrs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(relErrs, "；"))
	}

	if consErrs := validateOneToOneConstraints(ctx, tx, userID, fields, normalized, "", model.ID, model.ModelID, model.Name); len(consErrs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(consErrs, "；"))
	}

	// 一对多/多对一的「换主」场景由 collectPhase1Updates 直接覆盖式赋值，
	// 并在 syncInverseRelationsForInstance 内同步清理旧主 b_ids，无需此处前置拦截。

	tableName := GetPerInstanceTableName(model)
	if err := ensurePerInstanceTableTx(ctx, tx, tableName); err != nil {
		return nil, err
	}

	existingID, findErr := findExistingByUniqueFields(ctx, tx, userID, model.ID, fields, normalized, tableName)
	if findErr != nil {
		return nil, findErr
	}
	if existingID != "" {
		var existingDataRaw json.RawMessage
		err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT data FROM %s WHERE id=$1`, tableName), existingID).Scan(&existingDataRaw)
		if err != nil {
			return nil, fmt.Errorf("查询已有数据失败：%v", err)
		}
		existingData := parseInstanceData(existingDataRaw)

		// 页面「新建实例」：唯一字段取值撞车时直接报错，不允许借新建覆盖已有数据。
		// 唯一值的修正走编辑接口（updateModelInstanceCore 里有 validateUniqueFields 校验）。
		if conflict == uniqueConflictReject {
			return nil, uniqueConflictError(fields, normalized, existingData)
		}

		normalized, errs = normalizeInstanceData(dataMap, fields, username, false)
		if len(errs) > 0 {
			return nil, fmt.Errorf("%s", strings.Join(errs, "；"))
		}
		if relErrs := resolveRelationValues(ctx, tx, userID, fields, normalized); len(relErrs) > 0 {
			return nil, fmt.Errorf("%s", strings.Join(relErrs, "；"))
		}

		merged := make(map[string]any)
		for k, v := range existingData {
			merged[k] = v
		}
		for k, v := range normalized {
			if _, sent := dataMap[k]; sent || IsSystemField(k) {
				merged[k] = v
			}
		}
		// 数据状态为系统字段：新建时命中唯一键转为更新（upsert）同样视为人工保存，重新标记为“有效”。
		merged["status"] = true

		mergedJSON, _ := json.Marshal(merged)
		existingJSON, _ := json.Marshal(existingData)
		nowTime := time.Now().Format("2006-01-02 15:04:05")

		if string(mergedJSON) == string(existingJSON) {
			_, err = tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET updated_at=$1 WHERE id=$2`, tableName), nowTime, existingID)
		} else {
			_, err = tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET data=$1, updated_at=$2 WHERE id=$3`, tableName), mergedJSON, nowTime, existingID)
		}
		if err != nil {
			return nil, fmt.Errorf("更新已有数据失败：%v", err)
		}

		if string(mergedJSON) != string(existingJSON) {
			if err := recordInstanceChange(ctx, tx, instanceChangeParams{
				UserID:       userID,
				Username:     username,
				InstanceID:   existingID,
				ModelDefID:   model.ID,
				ModelID:      model.ModelID,
				ModelName:    model.Name,
				InstanceName: instanceDisplayName(fields, merged),
				Action:       "update",
				Fields:       fields,
				OldData:      existingData,
				NewData:      merged,
				Source:       "manual",
			}); err != nil {
				return nil, fmt.Errorf("写入变更记录失败：%v", err)
			}
		}

		// 字段告警：请求中携带 field_alerts 时同步告警任务
		if specsRaw, hasSpecs := body["field_alerts"]; hasSpecs {
			if specsMap, ok := specsRaw.(map[string]any); ok {
				if err := syncFieldAlertTasksTx(ctx, tx, syncFieldAlertParams{
					UserID:            userID,
					ModelDefinitionID: model.ID,
					ModelID:           model.ModelID,
					ModelName:         model.Name,
					InstanceID:        existingID,
					InstanceName:      instanceDisplayName(fields, merged),
					Data:              merged,
					Fields:            fields,
					Specs:             normalizeFieldAlertSpecs(specsMap),
				}); err != nil {
					return nil, err
				}
			}
		}

		return &modelSyncRecord{ModelID: model.ID, Fields: fields, ID: existingID, Data: merged}, nil
	}

	id := uuid.New().String()
	dataJSON, _ := json.Marshal(normalized)

	_, err = tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO %s (id, user_id, model_definition_id, data)
		VALUES ($1, $2, $3, $4)
	`, tableName), id, userID, model.ID, dataJSON)
	if err != nil {
		return nil, err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO model_instance_index (id, user_id, model_definition_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (id) DO NOTHING
	`, id, userID, model.ID)
	if err != nil {
		return nil, err
	}

	if err := recordInstanceChange(ctx, tx, instanceChangeParams{
		UserID:       userID,
		Username:     username,
		InstanceID:   id,
		ModelDefID:   model.ID,
		ModelID:      model.ModelID,
		ModelName:    model.Name,
		InstanceName: instanceDisplayName(fields, normalized),
		Action:       "create",
		Fields:       fields,
		NewData:      normalized,
		Source:       "manual",
	}); err != nil {
		return nil, fmt.Errorf("写入变更记录失败：%v", err)
	}

	// 字段告警：请求中携带 field_alerts 时创建告警任务
	if specsRaw, hasSpecs := body["field_alerts"]; hasSpecs {
		if specsMap, ok := specsRaw.(map[string]any); ok {
			if err := syncFieldAlertTasksTx(ctx, tx, syncFieldAlertParams{
				UserID:            userID,
				ModelDefinitionID: model.ID,
				ModelID:           model.ModelID,
				ModelName:         model.Name,
				InstanceID:        id,
				InstanceName:      instanceDisplayName(fields, normalized),
				Data:              normalized,
				Fields:            fields,
				Specs:             normalizeFieldAlertSpecs(specsMap),
			}); err != nil {
				return nil, err
			}
		}
	}

	checkAndSendNullAlertForInstance(ctx, model.ModelID, model.Name, model.NullAlert, model.NullAlertFields, model.NotifyConfigIDs, fields, id, normalized)

	return &modelSyncRecord{ModelID: model.ID, Fields: fields, ID: id, Data: normalized}, nil
}

// instanceDisplayName picks the first meaningful field value as the instance display name.
func instanceDisplayName(fields []any, data map[string]any) string {
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		fname := toStr(f["name"])
		if fname == "" || IsSystemField(fname) || toStr(f["type"]) == "relation" {
			continue
		}
		if v, ok := data[fname]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprintf("%v", v))
			if s != "" {
				return s
			}
		}
	}
	return ""
}

// instanceIdentityLabel 用唯一字段（其次必填字段）的“字段名=值”生成单条数据的身份标识，
// 用于批量导入报错时指出“这一行到底是哪条数据”。
func instanceIdentityLabel(fields []any, data map[string]any) string {
	var parts []string
	for _, p := range collectUniquePairs(fields, data) {
		label := p.label
		if label == "" {
			label = p.name
		}
		parts = append(parts, fmt.Sprintf("%s=%s", label, p.value))
	}
	if len(parts) == 0 {
		for _, raw := range fields {
			f, ok := raw.(map[string]any)
			if !ok || !toBool(f["required"]) {
				continue
			}
			fname := toStr(f["name"])
			if fname == "" || IsSystemField(fname) {
				continue
			}
			if rel, ok := f["relation"].(map[string]any); ok && toBool(rel["auto_generated"]) {
				continue
			}
			val := data[fname]
			if val == nil || fmt.Sprint(val) == "" {
				continue
			}
			label := toStr(f["label"])
			if label == "" {
				label = fname
			}
			parts = append(parts, fmt.Sprintf("%s=%s", label, val))
			if len(parts) >= 3 {
				break
			}
		}
	}
	if len(parts) == 0 {
		return instanceDisplayName(fields, data)
	}
	if len(parts) > 4 {
		parts = append(parts[:4], "…")
	}
	return strings.Join(parts, "、")
}

func CreateModelInstance(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	username := GetUsername(r)
	ctx, cancel := context.WithTimeout(r.Context(), 1*time.Minute)
	defer cancel()
	ctx = withCascadeAudit(ctx, cascadeAuditInfo{UserID: userID, Username: username, Source: "relation_cascade"})

	dec := json.NewDecoder(r.Body)
	defer r.Body.Close()

	token, err := dec.Token()
	if err != nil {
		JsonError(w, fmt.Sprintf("JSON 解析失败：%v", err), 400)
		return
	}
	delim, ok := token.(json.Delim)
	if !ok {
		JsonError(w, "JSON 格式错误：期望数组或对象", 400)
		return
	}

	switch delim {
	case '[':
		var items []map[string]any
		for dec.More() {
			var b map[string]any
			if err := dec.Decode(&b); err != nil {
				JsonError(w, fmt.Sprintf("JSON 解析失败：%v", err), 400)
				return
			}
			items = append(items, b)
		}
		dec.Token()
		if len(items) == 0 {
			JsonError(w, "批量创建数据不能为空", 400)
			return
		}

		payload := map[string]any{"items": items}
		payloadJSON, _ := json.Marshal(payload)
		jobID := uuid.New().String()
		_, err = DB.ExecContext(ctx, `
			INSERT INTO async_jobs (id, user_id, username, type, model_id, payload, total_count, status)
			VALUES ($1, $2, $3, 'batch_create_instances', '', $4, $5, 'pending')
		`, jobID, userID, username, payloadJSON, len(items))
		if err != nil {
			JsonError(w, fmt.Sprintf("创建异步任务失败：%v", err), 500)
			return
		}

		JsonOK(w, map[string]any{
			"job_id":      jobID,
			"status":      "pending",
			"total_count": len(items),
			"message":     fmt.Sprintf("批量创建任务已提交，共 %d 条数据", len(items)),
		})

	case '{':
		var modelDefID string
		var singleDataMap map[string]any
		var fieldAlertsRaw map[string]any
		var modeBBatch bool

		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				JsonError(w, fmt.Sprintf("JSON 解析失败：%v", err), 400)
				return
			}
			key, ok := keyToken.(string)
			if !ok {
				JsonError(w, "JSON 格式错误：期望字符串键", 400)
				return
			}
			switch key {
			case "model_definition_id":
				if err := dec.Decode(&modelDefID); err != nil {
					JsonError(w, fmt.Sprintf("解析 model_definition_id 失败：%v", err), 400)
					return
				}
				modelDefID = strings.TrimSpace(modelDefID)

			case "field_alerts":
				if err := dec.Decode(&fieldAlertsRaw); err != nil {
					JsonError(w, fmt.Sprintf("解析 field_alerts 失败：%v", err), 400)
					return
				}

			case "data":
				var rawData json.RawMessage
				if err := dec.Decode(&rawData); err != nil {
					JsonError(w, fmt.Sprintf("解析 data 失败：%v", err), 400)
					return
				}
				dataStr := strings.TrimSpace(string(rawData))
				if len(dataStr) > 0 && dataStr[0] == '[' {
					if modelDefID == "" {
						JsonError(w, "模型定义不能为空", 400)
						return
					}
					modeBBatch = true

					var items []json.RawMessage
					if err := json.Unmarshal(rawData, &items); err != nil {
						JsonError(w, fmt.Sprintf("解析 data 数组失败：%v", err), 400)
						return
					}
					if len(items) == 0 {
						JsonError(w, "批量创建数据不能为空", 400)
						return
					}

					payload := map[string]any{
						"model_definition_id": modelDefID,
						"data":                items,
					}
					payloadJSON, _ := json.Marshal(payload)
					jobID := uuid.New().String()
					_, err = DB.ExecContext(ctx, `
						INSERT INTO async_jobs (id, user_id, username, type, model_id, payload, total_count, status)
						VALUES ($1, $2, $3, 'batch_create_instances_by_model', $4, $5, $6, 'pending')
					`, jobID, userID, username, modelDefID, payloadJSON, len(items))
					if err != nil {
						JsonError(w, fmt.Sprintf("创建异步任务失败：%v", err), 500)
						return
					}

					JsonOK(w, map[string]any{
						"job_id":      jobID,
						"status":      "pending",
						"total_count": len(items),
						"message":     fmt.Sprintf("批量创建任务已提交，共 %d 条数据", len(items)),
					})
					return

				} else {
					if err := json.Unmarshal(rawData, &singleDataMap); err != nil {
						JsonError(w, fmt.Sprintf("解析 data 对象失败：%v", err), 400)
						return
					}
				}

			default:
				var v any
				dec.Decode(&v)
			}
		}
		dec.Token()

		if modeBBatch {
			return
		}

		if modelDefID == "" {
			JsonError(w, "模型定义不能为空", 400)
			return
		}
		if singleDataMap == nil {
			JsonError(w, "数据不能为空", 400)
			return
		}

		// Check if model has approval enabled
		checkModel, checkErr := getModelSettingByID(ctx, modelDefID)
		if checkErr == nil && checkModel.ApprovalEnabled {
			dataJSON, _ := json.Marshal(singleDataMap)
			fieldAlertsJSON, _ := json.Marshal(fieldAlertsRaw)
			if fieldAlertsRaw == nil {
				fieldAlertsJSON = []byte("{}")
			}
			approvalID := uuid.New().String()
			var approverIDs []string
			json.Unmarshal(checkModel.ApproverIDs, &approverIDs)

			_, insertErr := DB.ExecContext(ctx, `
				INSERT INTO model_instance_approvals (id, user_id, username, model_definition_id, model_id, model_name, data, field_alerts, status)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, 'pending')
			`, approvalID, userID, username, checkModel.ID, checkModel.ModelID, checkModel.Name, dataJSON, string(fieldAlertsJSON))
			if insertErr != nil {
				JsonError(w, fmt.Sprintf("提交审批失败：%v", insertErr), 500)
				return
			}

			CreateApprovalNotification(ctx, approvalID, checkModel.ID, checkModel.Name, approverIDs)
			JsonOK(w, map[string]any{"success": true, "message": "数据已提交审批，等待审批人处理", "pending_approval": true, "approval_id": approvalID})
			return
		}

		body := map[string]any{
			"model_definition_id": modelDefID,
			"data":                singleDataMap,
		}
		if fieldAlertsRaw != nil {
			body["field_alerts"] = fieldAlertsRaw
		}

		err = withRetry(3, ctx, func(ctx context.Context) error {
			tx, err := DB.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()

			sr, err := createSingleModelInstance(ctx, tx, userID, username, body, uniqueConflictReject)
			if err != nil {
				return err
			}
			if sr != nil {
				if err := syncInverseRelationsForInstance(ctx, tx, userID, sr.ModelID, sr.Fields, sr.ID, sr.Data); err != nil {
					return err
				}
			}
			return tx.Commit()
		})
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
		JsonOK(w, map[string]any{"success": true, "message": "创建成功"})
	}
}

// updateInstanceCoreParams 更新实例核心流程参数
type updateInstanceCoreParams struct {
	UserID      string
	Username    string
	InstanceID  string
	BodyData    map[string]any
	FieldAlerts *map[string]any
	// Model 可选：批量场景预先加载好模型配置，避免每实例重复查询
	Model *ModelSetting
	// PatchMode 批量补丁模式：BodyData 仅含被编辑的字段，校验/归一化前用实例现有数据补全，
	// 避免补丁未包含的必填字段被误判为缺失；最终仍只覆盖补丁中提交的字段。
	PatchMode bool
}

// updateModelInstanceCore 执行单实例的完整更新逻辑（校验、事务、审计、反向关系、告警）。
// 由单条更新 handler 与批量更新任务共用，行为与单条编辑保持一致。
func updateModelInstanceCore(ctx context.Context, p updateInstanceCoreParams) error {
	userID := p.UserID
	username := p.Username
	id := p.InstanceID

	var modelDefID, modelID string
	err := DB.QueryRowContext(ctx, `
		SELECT i.model_definition_id, ms.model_id
		FROM model_instance_index i
		JOIN model_settings ms ON ms.id = i.model_definition_id
		WHERE i.id=$1
	`, id).Scan(&modelDefID, &modelID)
	if err != nil {
		return fmt.Errorf("模型实例不存在")
	}

	var model *ModelSetting
	if p.Model != nil && p.Model.ID == modelDefID {
		model = p.Model
	} else {
		model, err = getModelSettingByID(ctx, modelDefID)
		if err != nil {
			return fmt.Errorf("所属模型不存在")
		}
	}
	fields := parseFields(model.Fields)
	tableName := GetPerInstanceTableName(model)

	var existingDataRaw json.RawMessage
	err = DB.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT data FROM %s WHERE id=$1
	`, tableName), id).Scan(&existingDataRaw)
	if err != nil {
		return fmt.Errorf("模型实例不存在")
	}
	existingData := parseInstanceData(existingDataRaw)

	bodyData := p.BodyData
	// 是否在 body.Data 兜底前就显式携带了 status 字段（批量编辑「数据状态」时会提交；
	// nil map 读取安全，返回 false）。单条编辑从不提交 status，行为保持兼容。
	_, statusSent := bodyData["status"]

	if bodyData == nil {
		bodyData = existingData
	}

	// 补丁模式下用现有数据补全参与校验：normalizeInstanceData 会遍历全部模型字段，
	// 必填字段若不在提交数据中会被误判为「是必填字段」。补全只影响校验与归一化输入，
	// 下方合并仍以补丁（bodyData）中显式提交的字段为准。
	normalizeInput := bodyData
	if p.PatchMode {
		full := make(map[string]any, len(existingData)+len(bodyData))
		for k, v := range existingData {
			full[k] = v
		}
		for k, v := range bodyData {
			full[k] = v
		}
		normalizeInput = full
	}

	normalized, errs := normalizeInstanceData(normalizeInput, fields, username, false)

	var capturedIP string

	err = withRetry(3, ctx, func(ctx context.Context) error {
		tx, err := DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		uniqueErrs := validateUniqueFields(ctx, tx, userID, model.ID, fields, normalized, id, tableName)
		errs = append(errs, uniqueErrs...)
		if len(errs) > 0 {
			return fmt.Errorf("%s", strings.Join(errs, "；"))
		}

		merged := make(map[string]any)
		for k, v := range existingData {
			merged[k] = v
		}
		for k, v := range normalized {
			if _, sent := bodyData[k]; sent || IsSystemField(k) {
				merged[k] = v
			}
		}

		// 数据状态为系统字段：人工编辑保存即视为数据已人工确认，重新标记为“有效”。
		// （status=false 通常仅由「数据有效性」巡检任务通过裸 SQL 写入；批量编辑「数据状态」
		// 会显式提交 status，此时以提交值为准，允许人工批量置为“无效”。）
		if !statusSent {
			merged["status"] = true
		}

		if relErrs2 := resolveRelationValues(ctx, tx, userID, fields, merged); len(relErrs2) > 0 {
			return fmt.Errorf("%s", strings.Join(relErrs2, "；"))
		}

		if modelID == "IP" {
			capturedIP, _ = merged["ip"].(string)
		}
		if consErrs := validateOneToOneConstraints(ctx, tx, userID, fields, merged, id, model.ID, model.ModelID, model.Name); len(consErrs) > 0 {
			return fmt.Errorf("%s", strings.Join(consErrs, "；"))
		}

		mergedJSON, _ := json.Marshal(merged)
		existingJSON, _ := json.Marshal(existingData)

		now_time := time.Now().Format("2006-01-02 15:04:05")

		if string(mergedJSON) == string(existingJSON) {
			_, err = tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET updated_at=$1 WHERE id=$2`, tableName), now_time, id)
		} else {
			_, err = tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET data=$1, updated_at=$2 WHERE id=$3`, tableName), mergedJSON, now_time, id)
		}
		if err != nil {
			return err
		}

		if string(mergedJSON) != string(existingJSON) {
			if err := recordInstanceChange(ctx, tx, instanceChangeParams{
				UserID:       userID,
				Username:     username,
				InstanceID:   id,
				ModelDefID:   model.ID,
				ModelID:      model.ModelID,
				ModelName:    model.Name,
				InstanceName: instanceDisplayName(fields, merged),
				Action:       "update",
				Fields:       fields,
				OldData:      existingData,
				NewData:      merged,
				Source:       "manual",
			}); err != nil {
				return err
			}
		}

		if err := syncInverseRelationsForInstance(ctx, tx, userID, model.ID, fields, id, merged); err != nil {
			return err
		}

		// 字段告警：请求中携带 field_alerts 时同步告警任务
		if p.FieldAlerts != nil {
			if err := syncFieldAlertTasksTx(ctx, tx, syncFieldAlertParams{
				UserID:            userID,
				ModelDefinitionID: model.ID,
				ModelID:           model.ModelID,
				ModelName:         model.Name,
				InstanceID:        id,
				InstanceName:      instanceDisplayName(fields, merged),
				Data:              merged,
				Fields:            fields,
				Specs:             normalizeFieldAlertSpecs(*p.FieldAlerts),
			}); err != nil {
				return err
			}
		}

		checkAndSendNullAlertForInstance(ctx, model.ModelID, model.Name, model.NullAlert, model.NullAlertFields, model.NotifyConfigIDs, fields, id, merged)

		return tx.Commit()
	})
	if err != nil {
		return err
	}

	if modelID == "IP" {
		oldIP, _ := existingData["ip"].(string)
		newIP := capturedIP
		syncIdcMachinesOnIPUpdate(context.Background(), oldIP, newIP)
	}
	return nil
}

// @Summary      更新模型实例
// @Description  更新已有的模型实例数据
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        id    path      string              true  "Instance ID"
// @Param        body  body      object  true  "Updated data fields"
// @Success      200   {object}  ModelInstance
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/{id} [put]
func UpdateModelInstance(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	username := GetUsername(r)
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	ctx = withCascadeAudit(ctx, cascadeAuditInfo{UserID: userID, Username: username, Source: "relation_cascade"})

	var body struct {
		Data        map[string]any  `json:"data"`
		FieldAlerts *map[string]any `json:"field_alerts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, fmt.Sprintf("JSON 解析失败：%v", err), 400)
		return
	}

	if err := updateModelInstanceCore(ctx, updateInstanceCoreParams{
		UserID:      userID,
		Username:    username,
		InstanceID:  id,
		BodyData:    body.Data,
		FieldAlerts: body.FieldAlerts,
	}); err != nil {
		status := 500
		if strings.Contains(err.Error(), "不存在") {
			status = 404
		}
		JsonError(w, err.Error(), status)
		return
	}
	JsonOK(w, map[string]any{"success": true, "message": "更新成功"})
}

// InverseRelationItem describes a source instance that has a forward relation pointing to the target.
type InverseRelationItem struct {
	SourceModelID       string `json:"source_model_id"`
	SourceModelName     string `json:"source_model_name"`
	SourceFieldName     string `json:"source_field_name"`
	SourceFieldLabel    string `json:"source_field_label"`
	SourceInstanceID    string `json:"source_instance_id"`
	SourceInstanceLabel string `json:"source_instance_label"`
}

// GetInverseRelations returns all instances that have a forward relation pointing to the given instance.
// This replaces the old inverse-storage approach with on-the-fly computation.
// GET /api/model-instances/{id}/inverse-relations
// @Summary      获取反向关联关系
// @Description  获取所有引用指定实例的正向关系（即哪些实例的关联字段指向该实例）
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "目标实例 ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/{id}/inverse-relations [get]
func GetInverseRelations(w http.ResponseWriter, r *http.Request) {
	targetInstanceID := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	var targetModelDefID, targetModelID string
	err := DB.QueryRowContext(ctx, `
		SELECT i.model_definition_id, ms.model_id
		FROM model_instance_index i
		JOIN model_settings ms ON ms.id = i.model_definition_id
		WHERE i.id=$1
	`, targetInstanceID).Scan(&targetModelDefID, &targetModelID)
	if err != nil {
		JsonError(w, "模型实例不存在", 404)
		return
	}

	rows, err := DB.QueryContext(ctx, `
		SELECT id, model_id, name, fields FROM model_settings
	`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var result []InverseRelationItem

	for rows.Next() {
		var msID, msModelID, msName string
		var fieldsRaw json.RawMessage
		if err := rows.Scan(&msID, &msModelID, &msName, &fieldsRaw); err != nil {
			continue
		}
		fields := parseFields(fieldsRaw)
		displayField := getPrimaryDisplayFieldName(fields)

		tableName := GetPerInstanceTableNameByModelID(msModelID)

		for _, rawf := range fields {
			f, ok := rawf.(map[string]any)
			if !ok || toStr(f["type"]) != "relation" {
				continue
			}
			rel, ok := f["relation"].(map[string]any)
			if !ok || toBool(rel["auto_generated"]) {
				continue
			}
			if toStr(rel["model_id"]) != targetModelDefID && toStr(rel["model_id"]) != targetModelID {
				continue
			}

			fieldName := toStr(f["name"])
			// 优先使用该关系字段配置的「本端展示字段」，用于在前端展示来源实例标签
			refDisplayField := strings.TrimSpace(toStr(rel["local_display_field"]))
			if refDisplayField == "" {
				refDisplayField = displayField
			}
			instRows, err := DB.QueryContext(ctx, fmt.Sprintf(`
				SELECT id, data FROM %s WHERE data->$1 ? $2 OR data->>$1 = $2
			`, tableName), fieldName, targetInstanceID)
			if err != nil {
				continue
			}
			for instRows.Next() {
				var instID string
				var dataRaw json.RawMessage
				if err := instRows.Scan(&instID, &dataRaw); err != nil {
					continue
				}
				var dataMap map[string]any
				json.Unmarshal(dataRaw, &dataMap)

				label := ""
				if refDisplayField != "" {
					if v := dataMap[refDisplayField]; v != nil {
						label = fmt.Sprint(v)
					}
				}
				if label == "" {
					label = msName + " " + instID
				}

				result = append(result, InverseRelationItem{
					SourceModelID:       msID,
					SourceModelName:     msName,
					SourceFieldName:     fieldName,
					SourceFieldLabel:    toStr(f["label"]),
					SourceInstanceID:    instID,
					SourceInstanceLabel: label,
				})
			}
			instRows.Close()
		}
	}

	if result == nil {
		result = []InverseRelationItem{}
	}

	JsonOK(w, map[string]any{"relations": result})
}

// GetRelatedPorts 返回与指定设备实例关联的端口实例（自动识别端口模型与关联方向）。
// 端口模型识别：模型名含「端口」或 model_id 含 port。
// 关联方向：①设备实例的关系字段正向指向端口模型（如交换机 assoc_ports）；
//
//	②端口实例的关系字段正向指向设备模型（如防火墙端口 ass → 防火墙）。
//
// GET /api/model-instances/{id}/related-ports
func GetRelatedPorts(w http.ResponseWriter, r *http.Request) {
	instanceID := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// 1. 目标实例所属模型
	var targetDefID, targetModelID string
	err := DB.QueryRowContext(ctx, `
		SELECT i.model_definition_id, ms.model_id
		FROM model_instance_index i
		JOIN model_settings ms ON ms.id = i.model_definition_id
		WHERE i.id=$1
	`, instanceID).Scan(&targetDefID, &targetModelID)
	if err != nil {
		JsonError(w, "模型实例不存在", 404)
		return
	}
	// 目标实例 data（正向关联时从中读取端口 ID 列表）
	tableName := GetPerInstanceTableNameByModelID(targetModelID)
	var targetDataRaw json.RawMessage
	if err := DB.QueryRowContext(ctx, fmt.Sprintf(`SELECT data FROM %s WHERE id=$1`, tableName), instanceID).Scan(&targetDataRaw); err != nil {
		targetDataRaw = json.RawMessage(`{}`)
	}
	var targetData map[string]any
	_ = json.Unmarshal(targetDataRaw, &targetData)

	isPortModel := func(name, modelID string) bool {
		return strings.Contains(name, "端口") || strings.Contains(strings.ToLower(modelID), "port")
	}
	sameModel := func(relModelID, defID, modelID string) bool {
		return relModelID != "" && (relModelID == defID || relModelID == modelID)
	}

	// 2. 读取全部模型定义
	rows, err := DB.QueryContext(ctx, `SELECT id, model_id, name, fields FROM model_settings`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	type modelMeta struct {
		defID, modelID, name string
		fields               []any
	}
	var models []modelMeta
	for rows.Next() {
		var m modelMeta
		var fieldsRaw json.RawMessage
		if err := rows.Scan(&m.defID, &m.modelID, &m.name, &fieldsRaw); err != nil {
			continue
		}
		m.fields = parseFields(fieldsRaw)
		models = append(models, m)
	}
	rows.Close()

	type portOut struct {
		ID        string         `json:"id"`
		ModelID   string         `json:"model_id"`
		ModelName string         `json:"model_name"`
		Data      map[string]any `json:"data"`
	}
	portsByID := map[string]portOut{}
	modelsMeta := map[string]any{}

	addPortModelMeta := func(m modelMeta) {
		if _, ok := modelsMeta[m.modelID]; ok {
			return
		}
		fields := make([]map[string]any, 0, len(m.fields))
		for _, rawf := range m.fields {
			f, ok := rawf.(map[string]any)
			if !ok || toStr(f["type"]) == "relation" {
				continue
			}
			fields = append(fields, map[string]any{
				"name": f["name"], "label": f["label"], "type": f["type"],
				"enum_options": f["enum_options"], "default_value": f["default_value"],
			})
		}
		modelsMeta[m.modelID] = map[string]any{"name": m.name, "fields": fields}
	}

	// 从端口模型表按 ID 批量取实例
	fetchPortsByIDs := func(m modelMeta, ids []string) {
		if len(ids) == 0 {
			return
		}
		t := GetPerInstanceTableNameByModelID(m.modelID)
		qrows, err := DB.QueryContext(ctx, fmt.Sprintf(`SELECT id, data FROM %s WHERE id = ANY($1)`, t), pq.Array(ids))
		if err != nil {
			return
		}
		defer qrows.Close()
		for qrows.Next() {
			var pid string
			var dataRaw json.RawMessage
			if err := qrows.Scan(&pid, &dataRaw); err != nil {
				continue
			}
			var data map[string]any
			_ = json.Unmarshal(dataRaw, &data)
			portsByID[pid] = portOut{ID: pid, ModelID: m.modelID, ModelName: m.name, Data: data}
			addPortModelMeta(m)
		}
	}

	// 方向①：目标模型的关系字段正向指向端口模型
	for _, m := range models {
		if m.defID != targetDefID {
			continue
		}
		for _, rawf := range m.fields {
			f, ok := rawf.(map[string]any)
			if !ok || toStr(f["type"]) != "relation" {
				continue
			}
			rel, _ := f["relation"].(map[string]any)
			if rel == nil || toBool(rel["auto_generated"]) {
				continue
			}
			relModelID := toStr(rel["model_id"])
			var portModel *modelMeta
			for i := range models {
				pm := &models[i]
				if sameModel(relModelID, pm.defID, pm.modelID) && isPortModel(pm.name, pm.modelID) {
					portModel = pm
					break
				}
			}
			if portModel == nil {
				continue
			}
			v := targetData[toStr(f["name"])]
			var ids []string
			switch x := v.(type) {
			case string:
				if x != "" {
					ids = append(ids, x)
				}
			case []any:
				for _, it := range x {
					if s := toStr(it); s != "" {
						ids = append(ids, s)
					}
				}
			}
			fetchPortsByIDs(*portModel, ids)
		}
	}

	// 方向②：端口模型的关系字段正向指向目标模型
	for _, m := range models {
		if !isPortModel(m.name, m.modelID) {
			continue
		}
		pt := GetPerInstanceTableNameByModelID(m.modelID)
		for _, rawf := range m.fields {
			f, ok := rawf.(map[string]any)
			if !ok || toStr(f["type"]) != "relation" {
				continue
			}
			rel, _ := f["relation"].(map[string]any)
			if rel == nil || toBool(rel["auto_generated"]) {
				continue
			}
			if !sameModel(toStr(rel["model_id"]), targetDefID, targetModelID) {
				continue
			}
			fieldName := toStr(f["name"])
			qrows, err := DB.QueryContext(ctx, fmt.Sprintf(`
				SELECT id, data FROM %s WHERE data->$1 ? $2 OR data->>$1 = $2
			`, pt), fieldName, instanceID)
			if err != nil {
				continue
			}
			for qrows.Next() {
				var pid string
				var dataRaw json.RawMessage
				if err := qrows.Scan(&pid, &dataRaw); err != nil {
					continue
				}
				var data map[string]any
				_ = json.Unmarshal(dataRaw, &data)
				portsByID[pid] = portOut{ID: pid, ModelID: m.modelID, ModelName: m.name, Data: data}
				addPortModelMeta(m)
			}
			qrows.Close()
		}
	}

	ports := make([]portOut, 0, len(portsByID))
	for _, p := range portsByID {
		ports = append(ports, p)
	}
	JsonOK(w, map[string]any{"ports": ports, "models": modelsMeta})
}

// @Summary      删除模型实例
// @Description  根据ID删除单个模型实例
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Instance ID"
// @Success      200  {object}  map[string]bool
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/{id} [delete]
func DeleteModelInstance(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	username := GetUsername(r)
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	ctx = withCascadeAudit(ctx, cascadeAuditInfo{UserID: userID, Username: username, Source: "reference_cleanup"})

	var modelDefID, modelID string
	err := DB.QueryRowContext(ctx, `
		SELECT i.model_definition_id, ms.model_id
		FROM model_instance_index i
		JOIN model_settings ms ON ms.id = i.model_definition_id
		WHERE i.id=$1
	`, id).Scan(&modelDefID, &modelID)
	if err != nil {
		JsonError(w, "模型实例不存在", 404)
		return
	}

	var deletedIP string
	if modelID == "IP" {
		var ipVal sql.NullString
		tableName := GetPerInstanceTableNameByModelID(modelID)
		DB.QueryRowContext(ctx, fmt.Sprintf(`SELECT data->>'ip' FROM %s WHERE id=$1`, tableName), id).Scan(&ipVal)
		if ipVal.Valid {
			deletedIP = ipVal.String
		}
	}

	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	var auditFields []any
	var auditOldData map[string]any
	var auditInstanceName, auditModelName string
	model, err := getModelSettingByIDTx(ctx, tx, modelDefID)
	if err == nil {
		fields := parseFields(model.Fields)
		// 先把"被删实例作为 source"的反向字段清掉（一对多 / 多对一 / 多对多 全部覆盖）
		if err := syncInverseRelationsForInstance(ctx, tx, userID, model.ID, fields, id, map[string]any{}); err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
		auditFields = fields
		auditModelName = model.Name
		var oldRaw json.RawMessage
		if qerr := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT data FROM %s WHERE id=$1`, GetPerInstanceTableName(model)), id).Scan(&oldRaw); qerr == nil {
			auditOldData = parseInstanceData(oldRaw)
			auditInstanceName = instanceDisplayName(fields, auditOldData)
		}
	}
	// 再把"被删实例作为 target"的外侧引用剔除，避免幽灵引用。
	// 该清理只依赖 modelDefID，不依赖模型定义能否读出，因此必须放在上面的分支之外：
	// 否则模型定义缺失时会被静默跳过，留下指向已删实例的悬空关联。
	if err := cleanupReferencesToInstance(ctx, tx, userID, modelDefID, id); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	tableName := GetPerInstanceTableNameByModelID(modelID)
	tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE id=$1`, tableName), id)
	tx.ExecContext(ctx, `DELETE FROM model_instance_index WHERE id=$1`, id)
	tx.ExecContext(ctx, `DELETE FROM data_validity_whitelist WHERE instance_id=$1`, id)
	deleteFieldAlertTasksTx(tx, id)

	if model != nil {
		if err := recordInstanceChange(ctx, tx, instanceChangeParams{
			UserID:       userID,
			Username:     username,
			InstanceID:   id,
			ModelDefID:   model.ID,
			ModelID:      model.ModelID,
			ModelName:    auditModelName,
			InstanceName: auditInstanceName,
			Action:       "delete",
			Fields:       auditFields,
			OldData:      auditOldData,
			Source:       "manual",
		}); err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if deletedIP != "" {
		syncIdcMachinesOnIPDelete(context.Background(), []string{deletedIP})
	}
	JsonOK(w, map[string]bool{"success": true})
}

// ---- 批量更新后台任务 ----
// 批量编辑改为服务端一次请求 + 后台并发处理：
// 避免 N 次 HTTP 往返与逐条限流，前端通过任务状态轮询展示进度；页面刷新不中断任务。
type batchUpdateTask struct {
	Key        string
	UserID     string
	Username   string
	ModelDefID string
	Status     string // running / done / error
	Total      int
	Processed  int
	Succeeded  int
	Failed     int
	Failures   []map[string]any
	StartedAt  time.Time
	FinishedAt time.Time
	mu         sync.Mutex
}

// batchUpdateFailureLimit 失败明细最多保留条数（计数不受限）
const batchUpdateFailureLimit = 200

var (
	batchUpdateTasksMu sync.Mutex
	batchUpdateTasks   = map[string]*batchUpdateTask{} // key: userID:modelDefID
)

// @Summary      批量更新模型实例
// @Description  对多个实例应用同一字段补丁，服务端后台并发执行；返回任务状态，前端轮询进度接口获取处理情况
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "{model_definition_id, instance_ids: [], data: {field: value}}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/batch-update [post]
func BatchUpdateModelInstancesHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	if userID == "" {
		JsonError(w, "未登录", http.StatusUnauthorized)
		return
	}
	username := GetUsername(r)

	var body struct {
		ModelDefinitionID string         `json:"model_definition_id"`
		InstanceIDs       []string       `json:"instance_ids"`
		Data              map[string]any `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, fmt.Sprintf("JSON 解析失败：%v", err), 400)
		return
	}
	modelDefID := strings.TrimSpace(body.ModelDefinitionID)
	if modelDefID == "" || len(body.InstanceIDs) == 0 || len(body.Data) == 0 {
		JsonError(w, "model_definition_id / instance_ids / data 不能为空", 400)
		return
	}

	// 去重实例 ID
	seen := map[string]bool{}
	ids := make([]string, 0, len(body.InstanceIDs))
	for _, id := range body.InstanceIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	model, err := getModelSettingByID(ctx, modelDefID)
	cancel()
	if err != nil {
		JsonError(w, "模型不存在", 404)
		return
	}
	fields := parseFields(model.Fields)
	tableName := GetPerInstanceTableName(model)

	key := userID + ":" + modelDefID
	batchUpdateTasksMu.Lock()
	if t, ok := batchUpdateTasks[key]; ok && t.Status == "running" {
		// 已有任务在跑：返回其进度（前端刷新后重复提交时恢复跟踪）
		t.mu.Lock()
		out := map[string]any{"status": t.Status, "total": t.Total, "processed": t.Processed, "succeeded": t.Succeeded}
		t.mu.Unlock()
		batchUpdateTasksMu.Unlock()
		JsonOK(w, out)
		return
	}
	task := &batchUpdateTask{
		Key:        key,
		UserID:     userID,
		Username:   username,
		ModelDefID: modelDefID,
		Status:     "running",
		Total:      len(ids),
		StartedAt:  time.Now(),
	}
	batchUpdateTasks[key] = task
	// 清理 1 小时前的已结束任务，避免任务表无限增长
	for k, old := range batchUpdateTasks {
		if k != key && old.Status != "running" && time.Since(old.FinishedAt) > time.Hour {
			delete(batchUpdateTasks, k)
		}
	}
	batchUpdateTasksMu.Unlock()

	// 判断并发度：补丁字段含 unique 字段或 relation 字段时，独占/唯一校验在并发事务间互不可见，
	// 必须串行执行；其余场景 8 并发
	workers := 8
	for _, f := range fields {
		fm, ok := f.(map[string]any)
		if !ok {
			continue
		}
		name := toStr(fm["name"])
		if _, sent := body.Data[name]; !sent {
			continue
		}
		if toBool(fm["unique"]) || toStr(fm["type"]) == "relation" {
			workers = 1
			break
		}
	}

	go func() {
		jobCtx, jobCancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer jobCancel()
		jobCtx = withCascadeAudit(jobCtx, cascadeAuditInfo{UserID: userID, Username: username, Source: "relation_cascade"})

		// 预过滤：只处理该模型表内真实存在的实例
		var found []string
		rows, err := DB.QueryContext(jobCtx, fmt.Sprintf(
			`SELECT id FROM %s WHERE id = ANY($1)`, tableName), pq.StringArray(ids))
		if err != nil {
			task.mu.Lock()
			task.Status = "error"
			task.Failures = append(task.Failures, map[string]any{"id": "*", "error": "查询实例失败: " + err.Error()})
			task.FinishedAt = time.Now()
			task.mu.Unlock()
			return
		}
		for rows.Next() {
			var fid string
			if rows.Scan(&fid) == nil {
				found = append(found, fid)
			}
		}
		rows.Close()
		foundSet := make(map[string]bool, len(found))
		for _, fid := range found {
			foundSet[fid] = true
		}
		for _, id := range ids {
			if !foundSet[id] {
				task.mu.Lock()
				task.Processed++
				task.Failed++
				if len(task.Failures) < batchUpdateFailureLimit {
					task.Failures = append(task.Failures, map[string]any{"id": id, "error": "模型实例不存在"})
				}
				task.mu.Unlock()
			}
		}

		sem := make(chan struct{}, workers)
		var wg sync.WaitGroup
		for _, id := range found {
			if jobCtx.Err() != nil {
				break
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(instanceID string) {
				defer wg.Done()
				defer func() { <-sem }()
				itemCtx, itemCancel := context.WithTimeout(jobCtx, 30*time.Second)
				defer itemCancel()
				err := updateModelInstanceCore(itemCtx, updateInstanceCoreParams{
					UserID:     userID,
					Username:   username,
					InstanceID: instanceID,
					BodyData:   body.Data,
					Model:      model,
					PatchMode:  true,
				})
				task.mu.Lock()
				task.Processed++
				if err == nil {
					task.Succeeded++
				} else {
					task.Failed++
					if len(task.Failures) < batchUpdateFailureLimit {
						task.Failures = append(task.Failures, map[string]any{"id": instanceID, "error": err.Error()})
					}
				}
				task.mu.Unlock()
			}(id)
		}
		wg.Wait()

		task.mu.Lock()
		if jobCtx.Err() != nil {
			task.Status = "error"
		} else {
			task.Status = "done"
		}
		task.FinishedAt = time.Now()
		task.mu.Unlock()
	}()

	JsonOK(w, map[string]any{"status": "running", "total": len(ids)})
}

// BatchUpdateModelStatusHandler 查询批量更新任务进度
// @Summary      批量更新任务进度
// @Description  按模型定义 ID 查询当前用户批量更新任务的执行进度与结果
// @Tags         模型数据
// @Produce      json
// @Param        model_definition_id  query  string  true  "模型定义 ID"
// @Success      200  {object}  map[string]any
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/batch-update/status [get]
func BatchUpdateModelStatusHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	if userID == "" {
		JsonError(w, "未登录", http.StatusUnauthorized)
		return
	}
	modelDefID := strings.TrimSpace(r.URL.Query().Get("model_definition_id"))
	key := userID + ":" + modelDefID

	batchUpdateTasksMu.Lock()
	t, ok := batchUpdateTasks[key]
	batchUpdateTasksMu.Unlock()
	if !ok {
		JsonOK(w, map[string]any{"status": "idle"})
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	JsonOK(w, map[string]any{
		"status":    t.Status,
		"total":     t.Total,
		"processed": t.Processed,
		"succeeded": t.Succeeded,
		"failed":    t.Failed,
		"failures":  t.Failures,
	})
}

// @Summary      批量删除模型实例
// @Description  提交批量删除异步任务；后台逐条清理关联并删除，失败的项目跳过，其余项目继续处理
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"id1\", \"id2\", ...]}"
// @Success      200  {object}  map[string]any  "{\"code\":200,\"job_id\":\"...\",\"status\":\"pending\",\"total_count\":N,\"message\":\"批量删除任务已提交，共 N 条数据\"}"
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/batch-delete [delete]
func BatchDeleteModelInstances(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	username := GetUsername(r)
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "请求体解析失败", 400)
		return
	}

	rawIDs, ok := body["ids"].([]any)
	if !ok || len(rawIDs) == 0 {
		JsonError(w, "请提供要删除的实例 ID 列表", 400)
		return
	}

	ids := make([]string, 0, len(rawIDs))
	var preFailErrors []map[string]any
	for i, rawID := range rawIDs {
		id, ok := rawID.(string)
		if !ok || id == "" {
			preFailErrors = append(preFailErrors, map[string]any{"index": i + 1, "message": "无效的 ID"})
			continue
		}
		ids = append(ids, id)
	}

	payload := batchDeletePayload{IDs: ids, PreFailErrors: preFailErrors}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		JsonError(w, fmt.Sprintf("序列化任务数据失败：%v", err), 500)
		return
	}
	jobID := uuid.New().String()
	_, err = DB.ExecContext(r.Context(), `
		INSERT INTO async_jobs (id, user_id, username, type, model_id, payload, total_count, status)
		VALUES ($1, $2, $3, 'batch_delete_instances', '', $4, $5, 'pending')
	`, jobID, userID, username, payloadJSON, len(rawIDs))
	if err != nil {
		JsonError(w, fmt.Sprintf("创建异步任务失败：%v", err), 500)
		return
	}

	JsonOK(w, map[string]any{
		"job_id":      jobID,
		"status":      "pending",
		"total_count": len(rawIDs),
		"message":     fmt.Sprintf("批量删除任务已提交，共 %d 条数据", len(rawIDs)),
	})
}

type batchDeletePayload struct {
	IDs           []string         `json:"ids"`
	PreFailErrors []map[string]any `json:"pre_fail_errors,omitempty"`
}

func processBatchDelete(ctx context.Context, job *AsyncJob) {
	ctx = withCascadeAudit(ctx, cascadeAuditInfo{UserID: job.UserID, Username: job.Username, Source: "reference_cleanup"})

	var payload batchDeletePayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		markJobFailed(job.ID, fmt.Sprintf("解析请求失败: %v", err))
		return
	}

	allErrors := append([]map[string]any{}, payload.PreFailErrors...)
	successCount := 0
	var deletedIPs []string

	for _, id := range payload.IDs {
		deleteOneErr := withRetry(3, ctx, func(attemptCtx context.Context) error {
			var modelDefID, modelID string
			err := DB.QueryRowContext(attemptCtx, `
				SELECT i.model_definition_id, ms.model_id
				FROM model_instance_index i
				JOIN model_settings ms ON ms.id = i.model_definition_id
				WHERE i.id=$1
			`, id).Scan(&modelDefID, &modelID)
			if err != nil {
				if isRetryable(err) {
					return err
				}
				return &batchDeleteSkipError{message: "实例不存在"}
			}

			deletedIP, err := deleteOneInstanceTx(attemptCtx, job, modelDefID, modelID, id, "manual")
			if err != nil {
				return err
			}
			if deletedIP != "" {
				deletedIPs = append(deletedIPs, deletedIP)
			}
			successCount++
			return nil
		})
		if deleteOneErr != nil {
			var skipErr *batchDeleteSkipError
			if errors.As(deleteOneErr, &skipErr) {
				allErrors = append(allErrors, map[string]any{"id": id, "message": skipErr.message})
			} else {
				allErrors = append(allErrors, map[string]any{"id": id, "message": deleteOneErr.Error()})
			}
		}
	}

	syncIdcMachinesOnIPDelete(context.Background(), deletedIPs)

	errsJSON, _ := json.Marshal(allErrors)
	DB.ExecContext(context.Background(),
		`UPDATE async_jobs SET status='completed', payload=NULL, success_count=$1, fail_count=$2, errors=$3, completed_at=NOW() WHERE id=$4`,
		successCount, len(allErrors), errsJSON, job.ID)
}

type batchDeleteSkipError struct {
	message string
}

func (e *batchDeleteSkipError) Error() string { return e.message }

// deleteOneInstanceTx 删除单条实例：清理对端反向关联、剔除其它模型指向它的引用，删掉实例行、
// 索引行与时效白名单，清掉字段告警任务并留下变更审计。整条操作在一个事务里完成。
// 批量删除与「全部删除」共用这套步骤，避免两条删除路径的清理口径不一致。
func deleteOneInstanceTx(ctx context.Context, job *AsyncJob, modelDefID, modelID, id, source string) (string, error) {
	var deletedIP string
	if modelID == "IP" {
		var ipVal sql.NullString
		tableName := GetPerInstanceTableNameByModelID(modelID)
		DB.QueryRowContext(ctx, fmt.Sprintf(`SELECT data->>'ip' FROM %s WHERE id=$1`, tableName), id).Scan(&ipVal)
		if ipVal.Valid {
			deletedIP = ipVal.String
		}
	}

	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	ms, msErr := getModelSettingByIDTx(ctx, tx, modelDefID)
	var auditFields []any
	var auditOldData map[string]any
	var auditInstanceName string
	if msErr == nil {
		fields := parseFields(ms.Fields)
		if err := syncInverseRelationsForInstance(ctx, tx, job.UserID, ms.ID, fields, id, map[string]any{}); err != nil {
			return "", err
		}
		auditFields = fields
		var oldRaw json.RawMessage
		if qerr := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT data FROM %s WHERE id=$1`, GetPerInstanceTableName(ms)), id).Scan(&oldRaw); qerr == nil {
			auditOldData = parseInstanceData(oldRaw)
			auditInstanceName = instanceDisplayName(fields, auditOldData)
		}
	}
	// 与单条删除一致：只依赖 modelDefID，放在分支外，避免模型定义缺失时跳过清理。
	if err := cleanupReferencesToInstance(ctx, tx, job.UserID, modelDefID, id); err != nil {
		return "", err
	}

	tableName := GetPerInstanceTableNameByModelID(modelID)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE id=$1`, tableName), id); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM model_instance_index WHERE id=$1`, id); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM data_validity_whitelist WHERE instance_id=$1`, id); err != nil {
		return "", err
	}
	deleteFieldAlertTasksTx(tx, id)

	if ms != nil {
		if err := recordInstanceChange(ctx, tx, instanceChangeParams{
			UserID:       job.UserID,
			Username:     job.Username,
			InstanceID:   id,
			ModelDefID:   ms.ID,
			ModelID:      ms.ModelID,
			ModelName:    ms.Name,
			InstanceName: auditInstanceName,
			Action:       "delete",
			Fields:       auditFields,
			OldData:      auditOldData,
			Source:       source,
		}); err != nil {
			return "", err
		}
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}
	return deletedIP, nil
}

// processDeleteByModel 按模型定义删除全部实例。
// 逐条删除而不是一条大事务整表清空：页面刷新或客户端断开不会中断任务，
// 已删除的数据保持已删除，进度也能按条回写。
func processDeleteByModel(ctx context.Context, job *AsyncJob) {
	ctx = withCascadeAudit(ctx, cascadeAuditInfo{UserID: job.UserID, Username: job.Username, Source: "delete_all"})

	var payload deleteByModelPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		markJobFailed(job.ID, fmt.Sprintf("解析请求失败: %v", err))
		return
	}
	if payload.ModelDefinitionID == "" {
		markJobFailed(job.ID, "缺少模型定义 ID")
		return
	}

	var modelID string
	if err := DB.QueryRowContext(ctx, `SELECT model_id FROM model_settings WHERE id=$1`, payload.ModelDefinitionID).Scan(&modelID); err != nil {
		markJobFailed(job.ID, "模型不存在")
		return
	}

	rows, err := DB.QueryContext(ctx, `SELECT id FROM model_instance_index WHERE model_definition_id=$1`, payload.ModelDefinitionID)
	if err != nil {
		markJobFailed(job.ID, fmt.Sprintf("读取实例列表失败: %v", err))
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil && id != "" {
			ids = append(ids, id)
		}
	}
	rows.Close()

	DB.ExecContext(context.Background(), `UPDATE async_jobs SET total_count=$1 WHERE id=$2`, len(ids), job.ID)

	allErrors := []map[string]any{}
	successCount := 0
	var deletedIPs []string
	for _, id := range ids {
		err := withRetry(3, ctx, func(attemptCtx context.Context) error {
			deletedIP, delErr := deleteOneInstanceTx(attemptCtx, job, payload.ModelDefinitionID, modelID, id, "delete_all")
			if delErr != nil {
				return delErr
			}
			if deletedIP != "" {
				deletedIPs = append(deletedIPs, deletedIP)
			}
			successCount++
			return nil
		})
		if err != nil {
			allErrors = append(allErrors, map[string]any{"id": id, "message": err.Error()})
		}
		// 每 50 条回写一次进度，让刷新后的页面看到真实进展；失败不阻断删除。
		if (successCount+len(allErrors))%50 == 0 {
			DB.ExecContext(context.Background(), `UPDATE async_jobs SET success_count=$1, fail_count=$2 WHERE id=$3`, successCount, len(allErrors), job.ID)
		}
		if ctx.Err() != nil {
			// 作业 deadline 用完：把已删除的进度和原因落库，剩余实例留给用户重新提交。
			allErrors = append(allErrors, map[string]any{"message": fmt.Sprintf("任务超时中断：%v", ctx.Err())})
			break
		}
	}

	syncIdcMachinesOnIPDelete(context.Background(), deletedIPs)

	errsJSON, _ := json.Marshal(allErrors)
	DB.ExecContext(context.Background(),
		`UPDATE async_jobs SET status='completed', payload=NULL, total_count=$1, success_count=$2, fail_count=$3, errors=$4, completed_at=NOW() WHERE id=$5`,
		len(ids), successCount, len(allErrors), errsJSON, job.ID)
}

type ModelAlert struct {
	ID           string `json:"id"`
	ModelID      string `json:"model_id"`
	Name         string `json:"name"`
	Total        int    `json:"total"`
	InvalidCount int    `json:"invalid_count"`
}

// alertCache holds cached alert results from background scanning.
var alertCache struct {
	sync.RWMutex
	alerts    []ModelAlert
	updatedAt time.Time
}

// @Summary      检查模型实例告警
// @Description  检查每个模型是否存在过多无效数据（超过总实例数的1/3）
// @Tags         模型数据
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]any
// @Router       /model-instances/alerts [get]
func CheckModelAlerts(w http.ResponseWriter, r *http.Request) {
	go RunAlertScan()

	alertCache.RLock()
	alerts := alertCache.alerts
	alertCache.RUnlock()

	if alerts == nil {
		alerts = []ModelAlert{}
	}
	JsonOK(w, map[string]any{"alerts": alerts})
}

// RunAlertScan performs a full scan of all models for invalid data and updates the alert cache.
func RunAlertScan() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	alertMap := make(map[string]*ModelAlert)

	// 1) Alerts from data_validity_rules (existing logic)
	rulesRows, err := DB.QueryContext(ctx, `
		SELECT dr.id, COALESCE(ms.model_id, dr.model_id) AS real_model_id, dr.model_name,
		       COALESCE(drcr.invalid_count, 0) AS invalid_count,
		       COALESCE(drcr.total_count, 0) AS total_count
		FROM data_validity_rules dr
		INNER JOIN model_settings ms ON ms.id = dr.model_id
		LEFT JOIN LATERAL (
			SELECT invalid_count, total_count
			FROM data_validity_check_results
			WHERE rule_id = dr.id
			ORDER BY checked_at DESC
			LIMIT 1
		) drcr ON true
		WHERE EXISTS (
			SELECT 1 FROM model_instance_index WHERE model_definition_id = ms.id
		)
		ORDER BY dr.model_name`)
	if err == nil {
		for rulesRows.Next() {
			var a ModelAlert
			if err := rulesRows.Scan(&a.ID, &a.ModelID, &a.Name, &a.InvalidCount, &a.Total); err != nil {
				continue
			}
			if a.Total > 0 && a.InvalidCount > a.Total/3 {
				a.Name = a.Name + "(数据有效性规则)"
				alertMap[a.ModelID] = &a
			}
		}
		rulesRows.Close()
	}

	// 2) Direct scan: for every model with instances, count invalid entries
	msRows, err := DB.QueryContext(ctx, `
		SELECT ms.id, ms.model_id, ms.name, ms.fields,
		       COALESCE(dr.check_field, 'status') AS check_field
		FROM model_settings ms
		LEFT JOIN LATERAL (
			SELECT check_field FROM data_validity_rules
			WHERE model_id = ms.id AND enabled = true
			LIMIT 1
		) dr ON true
		WHERE EXISTS (SELECT 1 FROM model_instance_index mii WHERE mii.model_definition_id = ms.id)
		ORDER BY ms.name`)
	if err == nil {
		type modelInfo struct {
			id         string
			modelID    string
			name       string
			checkField string
		}
		var models []modelInfo
		for msRows.Next() {
			var mi modelInfo
			var fieldsRaw []byte
			if err := msRows.Scan(&mi.id, &mi.modelID, &mi.name, &fieldsRaw, &mi.checkField); err != nil {
				continue
			}
			models = append(models, mi)
		}
		msRows.Close()

		for _, mi := range models {
			tableName := GetPerInstanceTableNameByModelID(mi.modelID)
			var total, invalidCount int
			// 时效白名单里的实例不参与无效统计（即便历史数据里仍残留 status=false）
			err := DB.QueryRowContext(ctx, fmt.Sprintf(`
				SELECT COUNT(*), COALESCE(SUM(CASE WHEN (data->>'%s')::boolean = false THEN 1 ELSE 0 END), 0)
				FROM %s t WHERE t.model_definition_id=$1
				  AND NOT EXISTS (
					SELECT 1 FROM data_validity_whitelist w
					WHERE w.model_definition_id = t.model_definition_id AND w.instance_id = t.id
				  )`, mi.checkField, tableName), mi.id).Scan(&total, &invalidCount)
			if err != nil || total == 0 {
				continue
			}
			// Direct scan is the ground truth; override any stale check-result entry
			if invalidCount > 0 {
				if _, exists := alertMap[mi.modelID]; !exists {
					alertMap[mi.modelID] = &ModelAlert{
						ID:           mi.id,
						ModelID:      mi.modelID,
						Name:         mi.name,
						Total:        total,
						InvalidCount: invalidCount,
					}
				} else {
					alertMap[mi.modelID].InvalidCount = invalidCount
					alertMap[mi.modelID].Total = total
				}
			} else {
				// Actual data is valid; remove stale alert from check-result cache
				delete(alertMap, mi.modelID)
			}
		}
	}

	// 3) 并发检测所有开启了空值告警的模型（支持多个模型并发执行）
	if !CheckAllModelNullAlertsConcurrently() {
		log.Printf("[alert-scan] 空值告警扫描已在执行，本次跳过")
	}

	alerts := make([]ModelAlert, 0, len(alertMap))
	for _, a := range alertMap {
		alerts = append(alerts, *a)
	}
	sort.Slice(alerts, func(i, j int) bool { return alerts[i].Name < alerts[j].Name })

	alertCache.Lock()
	alertCache.alerts = alerts
	alertCache.updatedAt = time.Now()
	alertCache.Unlock()
}

// checkAndSendNullAlertForInstance 检查单条实例数据是否存在配置的空值字段，若有则异步发送告警通知
func checkAndSendNullAlertForInstance(ctx context.Context, modelID, modelName string, nullAlert bool, nullAlertFieldsRaw, notifyConfigIDsRaw json.RawMessage, fields []any, instanceID string, data map[string]any) {
	if !nullAlert {
		return
	}
	var alertFields []string
	if err := json.Unmarshal(nullAlertFieldsRaw, &alertFields); err != nil || len(alertFields) == 0 {
		return
	}
	var notifyConfigIDs []string
	if err := json.Unmarshal(notifyConfigIDsRaw, &notifyConfigIDs); err != nil || len(notifyConfigIDs) == 0 {
		return
	}

	// 查找告警字段中哪些字段未填写
	fieldLabelMap := make(map[string]string)
	for _, f := range fields {
		if fm, ok := f.(map[string]any); ok {
			fname := toStr(fm["name"])
			flabel := toStr(fm["label"])
			if flabel == "" {
				flabel = fname
			}
			fieldLabelMap[fname] = flabel
		}
	}

	var missingLabels []string
	for _, fname := range alertFields {
		val, exists := data[fname]
		if !exists || val == nil || strings.TrimSpace(toStr(val)) == "" {
			label := fieldLabelMap[fname]
			if label == "" {
				label = fname
			}
			missingLabels = append(missingLabels, label)
		}
	}

	if len(missingLabels) == 0 {
		return
	}

	instName := instanceDisplayName(fields, data)
	if instName == "" {
		instName = instanceID
	}

	go func(mID string, nids []string, mName, iName string, missing []string) {
		notifyCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		alertMsg := fmt.Sprintf("【CMDB 空值告警】模型「%s」的实例「%s」存在未填写的字段：%s，请及时完善数据。",
			mName, iName, strings.Join(missing, "、"))
		_ = SendNotificationByConfigIDs(notifyCtx, nids, "CMDB 空值告警", alertMsg)
		_, _ = DB.ExecContext(context.Background(), `UPDATE model_settings SET null_alert_last_sent_at=NOW() WHERE (id=$1 OR model_id=$1)`, mID)
	}(modelID, notifyConfigIDs, modelName, instName, missingLabels)
}

// nullAlertScanRunning 空值告警扫的单飞锁。
// 该扫描有两个入口（定时 5 分钟 ticker 与 RunAlertScan 里的手工触发），
// 没有它时两条路径会各跑一遍：重复发通知、并把自己那一份并发额度叠加到连接池上。
var nullAlertScanRunning atomic.Bool

// CheckAllModelNullAlertsConcurrently 扫描所有开启空值告警的模型。
// 返回 false 表示已有一轮在跑，本次直接跳过（不排队：下一轮 ticker 会重来）。
func CheckAllModelNullAlertsConcurrently() bool {
	if !nullAlertScanRunning.CompareAndSwap(false, true) {
		return false
	}
	defer nullAlertScanRunning.Store(false)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	rows, err := DB.QueryContext(ctx, `
		SELECT id, model_id, name, null_alert_fields, COALESCE(null_alert_mode, 'repeat'), COALESCE(null_alert_interval_hours, 24), null_alert_last_sent_at, notify_config_ids
		FROM model_settings
		WHERE null_alert = true
	`)
	if err != nil {
		return true
	}
	defer rows.Close()

	type modelAlertTask struct {
		id                string
		modelID           string
		name              string
		nullAlertFields   json.RawMessage
		nullAlertMode     string
		nullAlertInterval int
		nullAlertLastSent *time.Time
		notifyConfigIDs   json.RawMessage
	}

	var tasks []modelAlertTask
	now := time.Now()
	for rows.Next() {
		var t modelAlertTask
		if err := rows.Scan(&t.id, &t.modelID, &t.name, &t.nullAlertFields, &t.nullAlertMode, &t.nullAlertInterval, &t.nullAlertLastSent, &t.notifyConfigIDs); err == nil {
			// 如果是单次告警 (single)，且已经发送过告警 (nullAlertLastSent != nil)，则跳过巡检通知
			if t.nullAlertMode == "single" && t.nullAlertLastSent != nil {
				continue
			}
			// 如果是重复告警 (repeat)，且设置了告警频率 (小时)，未达到间隔时间则跳过
			if t.nullAlertMode == "repeat" && t.nullAlertLastSent != nil {
				intervalHours := t.nullAlertInterval
				if intervalHours <= 0 {
					intervalHours = 24
				}
				if now.Sub(*t.nullAlertLastSent) < time.Duration(intervalHours)*time.Hour {
					continue
				}
			}
			tasks = append(tasks, t)
		}
	}

	if len(tasks) == 0 {
		return true
	}

	// 使用并发池（Worker Pool）并发扫描并发送各个模型的告警
	const maxConcurrency = 5
	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup
	defer wg.Wait()

	for _, t := range tasks {
		var alertFields []string
		_ = json.Unmarshal(t.nullAlertFields, &alertFields)
		var notifyConfigIDs []string
		_ = json.Unmarshal(t.notifyConfigIDs, &notifyConfigIDs)

		if len(alertFields) == 0 || len(notifyConfigIDs) == 0 {
			continue
		}

		// 槽位拿不到就不排：这些模型下一轮 ticker 还会再扫到，
		// 阻塞排在信号量上只会把本轮拖到下个周期都跑不完。
		select {
		case sem <- struct{}{}:
		default:
			log.Printf("[null-alert] 并发已满 (%d/%d)，余下模型留待下一轮",
				len(sem), maxConcurrency)
			return true
		}
		wg.Add(1)
		go func(task modelAlertTask, af []string, nids []string) {
			defer wg.Done()
			defer func() { <-sem }()

			checkContext, checkCancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer checkCancel()

			tableName := GetPerInstanceTableNameByModelID(task.modelID)
			queryRows, qErr := DB.QueryContext(checkContext, fmt.Sprintf(`SELECT id, data FROM %s WHERE model_definition_id=$1 LIMIT 200`, tableName), task.id)
			if qErr != nil {
				return
			}
			defer queryRows.Close()

			var emptyInstanceCount int
			for queryRows.Next() {
				var instID string
				var instDataRaw []byte
				if err := queryRows.Scan(&instID, &instDataRaw); err != nil {
					continue
				}
				var dataMap map[string]any
				if err := json.Unmarshal(instDataRaw, &dataMap); err != nil {
					continue
				}

				for _, fname := range af {
					val, exists := dataMap[fname]
					if !exists || val == nil || strings.TrimSpace(toStr(val)) == "" {
						emptyInstanceCount++
						break
					}
				}
			}

			if emptyInstanceCount > 0 {
				alertMsg := fmt.Sprintf("【CMDB 空值告警】模型「%s」(%s) 巡检查出 %d 条实例存在告警字段未填写，监控字段: %s",
					task.name, task.modelID, emptyInstanceCount, strings.Join(af, ", "))
				_ = SendNotificationByConfigIDs(checkContext, nids, "CMDB 空值告警", alertMsg)
				// 更新模型最近一次告警发送时间
				_, _ = DB.ExecContext(context.Background(), `UPDATE model_settings SET null_alert_last_sent_at=NOW() WHERE id=$1`, task.id)
			}
		}(t, alertFields, notifyConfigIDs)
	}

	return true
}

// @Summary      按模型删除全部实例
// @Description  删除指定模型定义下的所有实例数据
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        body  body  map[string]string  true  "请求体: {\"model_definition_id\": \"xxx\"}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/delete-by-model [delete]
func DeleteAllModelInstances(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	username := GetUsername(r)
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "请求体解析失败", 400)
		return
	}

	modelDefID, ok := body["model_definition_id"].(string)
	if !ok || modelDefID == "" {
		JsonError(w, "请提供模型定义 ID", 400)
		return
	}

	var modelID, modelName string
	if err := DB.QueryRowContext(r.Context(), `SELECT model_id, name FROM model_settings WHERE id=$1`, modelDefID).Scan(&modelID, &modelName); err != nil {
		JsonError(w, "模型不存在", 404)
		return
	}

	// 实例数只用于进度展示，统计失败不阻断任务提交（后台会以实际删除数回写）。
	var total int
	DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM model_instance_index WHERE model_definition_id=$1`, modelDefID).Scan(&total)

	payloadJSON, err := json.Marshal(deleteByModelPayload{ModelDefinitionID: modelDefID})
	if err != nil {
		JsonError(w, fmt.Sprintf("序列化任务数据失败：%v", err), 500)
		return
	}
	jobID := uuid.New().String()
	_, err = DB.ExecContext(r.Context(), `
		INSERT INTO async_jobs (id, user_id, username, type, model_id, payload, total_count, status)
		VALUES ($1, $2, $3, 'delete_by_model', $4, $5, $6, 'pending')
	`, jobID, userID, username, modelDefID, payloadJSON, total)
	if err != nil {
		JsonError(w, fmt.Sprintf("创建异步任务失败：%v", err), 500)
		return
	}

	JsonOK(w, map[string]any{
		"job_id":      jobID,
		"status":      "pending",
		"total_count": total,
		"model_name":  modelName,
		"message":     fmt.Sprintf("「%s」删除任务已提交，共 %d 条数据", modelName, total),
	})
}

type deleteByModelPayload struct {
	ModelDefinitionID string `json:"model_definition_id"`
}

// @Summary      批量导入模型实例（同步）
// @Description  批量导入多条实例数据，支持基于唯一字段的更新
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "Request body: { model_definition_id, items: [{...}, ...], update_by_unique: bool }"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/batch-import [post]
func BatchImportModelInstances(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	username := GetUsername(r)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()

	var body struct {
		ModelDefinitionID string           `json:"model_definition_id"`
		Items             []map[string]any `json:"items"`
		UpdateByUnique    bool             `json:"update_by_unique"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, fmt.Sprintf("JSON 解析失败：%v", err), 400)
		return
	}
	if body.ModelDefinitionID == "" {
		JsonError(w, "模型定义不能为空", 400)
		return
	}
	if len(body.Items) == 0 {
		JsonError(w, "导入数据不能为空", 400)
		return
	}

	// Check if model has approval enabled - redirect all items to approval
	checkModel, checkErr := getModelSettingByID(ctx, body.ModelDefinitionID)
	// 日志用模型标识：优先显示人类可读的 model_id（如 IPSegment），附带定义 ID 便于排查
	modelLabel := body.ModelDefinitionID
	if checkErr == nil && checkModel.ModelID != "" {
		modelLabel = fmt.Sprintf("%s(%s)", checkModel.ModelID, body.ModelDefinitionID)
	}
	if checkErr == nil && checkModel.ApprovalEnabled {
		var approverIDs []string
		json.Unmarshal(checkModel.ApproverIDs, &approverIDs)

		var approvalCount int
		for _, data := range body.Items {
			dataJSON, _ := json.Marshal(data)
			approvalID := uuid.New().String()
			_, insertErr := DB.ExecContext(ctx, `
				INSERT INTO model_instance_approvals (id, user_id, username, model_definition_id, model_id, model_name, data, status)
				VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending')
			`, approvalID, userID, username, checkModel.ID, checkModel.ModelID, checkModel.Name, dataJSON)
			if insertErr != nil {
				log.Printf("[batch-import] model=%s 提交审批失败: %v (data=%v)", modelLabel, insertErr, data)
				continue
			}
			CreateApprovalNotification(ctx, approvalID, checkModel.ID, checkModel.Name, approverIDs)
			approvalCount++
		}
		JsonOK(w, map[string]any{
			"success":          true,
			"message":          fmt.Sprintf("共 %d 条数据已提交审批，等待审批人处理", approvalCount),
			"pending_approval": true,
			"approval_count":   approvalCount,
		})
		return
	}

	items := make([]map[string]any, 0, len(body.Items))
	for _, data := range body.Items {
		items = append(items, map[string]any{
			"model_definition_id": body.ModelDefinitionID,
			"data":                data,
		})
	}

	const batchSize = 500
	totalSuccess := 0
	totalUpdate := 0
	totalFail := 0
	allErrors := make([]map[string]any, 0)
	allWarns := make([]map[string]any, 0)

	// 关联匹配不到时不再整行失败：其余字段正常入库，关联字段只写已匹配到的部分，
	// 未匹配的原始值记入待回填队列，等本批/全部批次落库后统一回填（目标实例可能在后面的数据里），
	// 仍未匹配到的留空并在结果里给出关联警告。
	plan := newImportPlan(true)
	var carry []*pendingRelation

	for batchStart := 0; batchStart < len(items); batchStart += batchSize {
		batchEnd := batchStart + batchSize
		if batchEnd > len(items) {
			batchEnd = len(items)
		}
		batch := items[batchStart:batchEnd]

		var batchSuccess, batchUpdate, batchFail int
		var batchErrors []map[string]any
		var batchPendings []*pendingRelation

		retryErr := withRetry(3, ctx, func(ctx context.Context) error {
			plan.restore()
			batchSuccess = 0
			batchUpdate = 0
			batchFail = 0
			batchErrors = nil
			batchPendings = nil

			tx, err := DB.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()

			cache := &batchCache{
				models:   make(map[string]*ModelSetting),
				tables:   make(map[string]bool),
				existing: make(map[string]map[string]string),
				exData:   make(map[string]json.RawMessage),
			}

			if err := cachePrefillModels(ctx, tx, userID, batch, cache); err != nil {
				return fmt.Errorf("预加载模型失败: %v", err)
			}
			if body.UpdateByUnique {
				cachePrefillExisting(ctx, tx, userID, batch, cache)
			}

			var toInsert []*preparedItem
			var toUpdate []*preparedItem

			for idx, item := range batch {
				globalIdx := batchStart + idx + 1
				sr, err := prepareInstanceWithCache(ctx, tx, userID, username, item, cache, plan)
				if err != nil {
					log.Printf("[batch-import] model=%s 第%d条数据处理失败: %v", modelLabel, globalIdx, err)
					batchErrors = append(batchErrors, map[string]any{"index": globalIdx, "message": err.Error()})
					batchFail++
					continue
				}
				sr.itemIndex = globalIdx
				if sr.existingID != "" {
					toUpdate = append(toUpdate, sr)
				} else {
					toInsert = append(toInsert, sr)
				}
			}

			// 本批数据的锚点已齐备：先回填批内可解析的关联（如自关联、后续行的实例ID）
			outcome := applyDeferredRelations(ctx, tx, userID, plan.pendings, plan, false)
			batchPendings = outcome.remaining
			for _, p := range toInsert {
				if outcome.changed[p] {
					p.dataJSON, _ = json.Marshal(p.data)
				}
			}
			for _, p := range toUpdate {
				if outcome.changed[p] {
					p.dataJSON, _ = json.Marshal(p.data)
				}
			}

			if len(toInsert) > 0 {
				if batchErrs := validateBatchExclusiveConflicts(ctx, tx, append(append([]*preparedItem{}, toInsert...), toUpdate...)); len(batchErrs) > 0 {
					return fmt.Errorf("批量创建存在独占冲突：%s", strings.Join(batchErrs, "；"))
				}
				if err := batchInsertInstances(ctx, tx, toInsert); err != nil {
					return fmt.Errorf("批量插入实例失败: %v", err)
				}
				if err := batchInsertIndex(ctx, tx, toInsert); err != nil {
					return fmt.Errorf("批量插入索引失败: %v", err)
				}
				for _, p := range toInsert {
					if err := recordPreparedItemChange(ctx, tx, p, "create", "import"); err != nil {
						return fmt.Errorf("写入变更记录失败: %v", err)
					}
				}
				batchSuccess += len(toInsert)
			}

			for _, p := range toUpdate {
				nowTime := time.Now().Format("2006-01-02 15:04:05")
				var err error
				if bytes.Equal(p.dataJSON, p.existingJSON) {
					_, err = tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET updated_at=$1 WHERE id=$2`, GetPerInstanceTableName(p.model)), nowTime, p.existingID)
				} else {
					_, err = tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET data=$1, updated_at=$2 WHERE id=$3`, GetPerInstanceTableName(p.model)), p.dataJSON, nowTime, p.existingID)
				}
				if err != nil {
					log.Printf("[batch-import] model=%s 第%d条记录更新失败(instance=%s): %v", modelLabel, p.itemIndex, p.existingID, err)
					batchErrors = append(batchErrors, map[string]any{"index": p.itemIndex, "message": fmt.Sprintf("更新失败(实例 %s): %v", p.existingID, err)})
					batchFail++
					continue
				}
				if !bytes.Equal(p.dataJSON, p.existingJSON) {
					if err := recordPreparedItemChange(ctx, tx, p, "update", "import"); err != nil {
						return fmt.Errorf("写入变更记录失败: %v", err)
					}
				}
				batchUpdate++
			}

			if err := tx.Commit(); err != nil {
				return err
			}
			plan.checkpoint()
			return nil
		})
		if retryErr != nil {
			log.Printf("[batch-import] model=%s 第%d-%d条整批处理失败: %v", modelLabel, batchStart+1, batchEnd, retryErr)
			batchSuccess = 0
			batchUpdate = 0
			batchFail = len(batch)
			batchErrors = nil
			batchPendings = nil
			for idx := range batch {
				globalIdx := batchStart + idx + 1
				batchErrors = append(batchErrors, map[string]any{"index": globalIdx, "message": fmt.Sprintf("处理失败: %v", retryErr)})
			}
		}

		totalSuccess += batchSuccess
		totalUpdate += batchUpdate
		totalFail += batchFail
		allErrors = append(allErrors, batchErrors...)
		carry = append(carry, batchPendings...)
	}

	// 收尾：全部批次已落库，带着全库数据再回填一次仍未匹配的关联；最终没匹配的留空并出警告
	if len(carry) > 0 {
		finalPendings := carry
		if err := withRetry(3, ctx, func(ctx context.Context) error {
			tx, err := DB.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()

			outcome := applyDeferredRelations(ctx, tx, userID, finalPendings, plan, true)
			if _, err := writeBackfilledRelations(ctx, tx, userID, outcome.changed, finalPendings); err != nil {
				return err
			}
			if err := tx.Commit(); err != nil {
				return err
			}
			for i, pr := range outcome.remaining {
				rowIndex := 0
				if pr != nil && pr.item != nil {
					rowIndex = pr.item.itemIndex
				}
				allWarns = append(allWarns, map[string]any{"index": rowIndex, "message": outcome.msgs[i]})
			}
			return nil
		}); err != nil {
			log.Printf("[batch-import] model=%s 关联回填收尾失败: %v", modelLabel, err)
		}
	}

	errsJSON, _ := json.Marshal(allErrors)
	warnsJSON, _ := json.Marshal(allWarns)
	if totalFail > 0 || len(allWarns) > 0 {
		errDetail := string(errsJSON)
		if len(errDetail) > 2000 {
			errDetail = errDetail[:2000] + "...(截断)"
		}
		log.Printf("[batch-import] model=%s 用户=%s 导入完成: 总数=%d 成功=%d 更新=%d 失败=%d 关联警告=%d 错误详情=%s",
			modelLabel, username, len(items), totalSuccess, totalUpdate, totalFail, len(allWarns), errDetail)
	} else {
		log.Printf("[batch-import] model=%s 用户=%s 导入完成: 总数=%d 成功=%d 更新=%d 失败=0",
			modelLabel, username, len(items), totalSuccess, totalUpdate)
	}
	JsonOK(w, map[string]any{
		"success":      totalFail == 0,
		"total":        len(items),
		"successCount": totalSuccess,
		"updateCount":  totalUpdate,
		"failCount":    totalFail,
		"warnCount":    len(allWarns),
		"errors":       json.RawMessage(errsJSON),
		"warnings":     json.RawMessage(warnsJSON),
	})
}

func invertRelationType(t string) string {
	// 统一输出驼峰标准值，彻底消除 oneToOne / one_to_one 两套命名混用。
	switch normalizeRelationType(t) {
	case "oneToOne":
		return "oneToOne"
	case "oneToMany":
		return "manyToOne"
	case "manyToOne":
		return "oneToMany"
	case "manyToMany":
		return "manyToMany"
	}
	return normalizeRelationType(t)
}

// @Summary      获取关联影响（正向关系链）
// @Description  获取从指定实例出发的所有正向关系链
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Instance ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/{id}/link-impact [get]
func GetLinkImpact(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	instanceID := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	var targetModelDefID, targetModelID string
	err := DB.QueryRowContext(ctx, `
		SELECT i.model_definition_id, ms.model_id
		FROM model_instance_index i
		JOIN model_settings ms ON ms.id = i.model_definition_id
		WHERE i.id=$1
	`, instanceID).Scan(&targetModelDefID, &targetModelID)
	if err != nil {
		JsonError(w, "模型实例不存在", 404)
		return
	}

	var modelName string
	var fieldsRaw json.RawMessage
	err = DB.QueryRowContext(ctx,
		`SELECT name, fields FROM model_settings WHERE id=$1`,
		targetModelDefID).Scan(&modelName, &fieldsRaw)
	if err != nil {
		JsonError(w, "模型定义不存在", 404)
		return
	}

	tableName := GetPerInstanceTableNameByModelID(targetModelID)
	var dataRaw json.RawMessage
	err = DB.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT data FROM %s WHERE id=$1`, tableName),
		instanceID).Scan(&dataRaw)
	if err != nil {
		JsonError(w, "实例数据不存在", 404)
		return
	}

	var dataMap map[string]any
	json.Unmarshal(dataRaw, &dataMap)
	fields := parseFields(fieldsRaw)

	displayField := ""
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok || toStr(f["type"]) == "relation" || IsAutoGeneratedRel(f) {
			continue
		}
		displayField = toStr(f["name"])
		break
	}

	instanceLabel := modelName + " " + instanceID
	if displayField != "" {
		if v := dataMap[displayField]; v != nil {
			instanceLabel = fmt.Sprint(v)
		}
	}

	sourceNode := map[string]any{
		"instance_id": instanceID,
		"model_name":  modelName,
		"label":       instanceLabel,
	}

	type linkEdge struct {
		FieldName       string           `json:"field_name"`
		FieldLabel      string           `json:"field_label"`
		RelationType    string           `json:"relation_type"`
		TargetModelID   string           `json:"target_model_id"`
		TargetModelName string           `json:"target_model_name"`
		TargetInstances []map[string]any `json:"target_instances"`
	}
	var edges []linkEdge
	now := time.Now()

	for _, rawf := range fields {
		f, ok := rawf.(map[string]any)
		if !ok || toStr(f["type"]) != "relation" {
			continue
		}
		rel, ok := f["relation"].(map[string]any)
		if !ok || toBool(rel["auto_generated"]) {
			continue
		}

		fieldName := toStr(f["name"])
		fieldLabel := toStr(f["label"])
		relationType := toStr(rel["relation_type"])
		targetModelDefID := toStr(rel["model_id"])

		// rel["model_id"] 在历史数据/导入数据里既可能是模型定义 uuid（前端编辑字段下拉框写回的
		// 是 uuid），也可能是业务 model_id（模型导入 normalizeImportedRelationRefs 归一后写的是
		// 业务 model_id）。只按 id 精确匹配会让后者在这一步被静默跳过，表现就是
		// 「数据里明明有值，拓扑双击却说没有关联关系」；去模型配置里编辑字段保存一次，
		// 前端 resolveRefToUuid 把引用换成 uuid 后症状才消失。
		// 两键都查，并把解析出的定义 ID 回写进 targetModelDefID，供后续落 impact_relations 使用。
		targetMS, err := getModelSettingByID(ctx, targetModelDefID)
		if err != nil {
			continue
		}
		targetMID, targetMName, targetFieldsRaw := targetMS.ModelID, targetMS.Name, targetMS.Fields
		targetModelDefID = targetMS.ID

		targetFields := parseFields(targetFieldsRaw)
		targetDisplayField := ""
		for _, raw := range targetFields {
			tf, ok := raw.(map[string]any)
			if !ok || toStr(tf["type"]) == "relation" || IsAutoGeneratedRel(tf) {
				continue
			}
			targetDisplayField = toStr(tf["name"])
			break
		}

		fieldValue := dataMap[fieldName]
		var targetIDs []string
		switch v := fieldValue.(type) {
		case string:
			if v != "" {
				targetIDs = append(targetIDs, v)
			}
		case []any:
			for _, item := range v {
				if s, ok := item.(string); ok && s != "" {
					targetIDs = append(targetIDs, s)
				}
			}
		}

		if len(targetIDs) == 0 {
			continue
		}

		targetTableName := GetPerInstanceTableNameByModelID(targetMID)
		var targets []map[string]any

		for _, tid := range targetIDs {
			var tDataRaw json.RawMessage
			targetLabel := targetMName + " " + tid
			err := DB.QueryRowContext(ctx,
				fmt.Sprintf(`SELECT data FROM %s WHERE id=$1`, targetTableName),
				tid).Scan(&tDataRaw)
			if err == nil {
				var tDataMap map[string]any
				json.Unmarshal(tDataRaw, &tDataMap)
				if targetDisplayField != "" {
					if v := tDataMap[targetDisplayField]; v != nil {
						targetLabel = fmt.Sprint(v)
					}
				}
			}

			targets = append(targets, map[string]any{
				"instance_id": tid,
				"label":       targetLabel,
			})

			// Persist to impact_relations table
			relID := instanceID + "_" + fieldName + "_" + tid
			DB.ExecContext(ctx, `
				INSERT INTO impact_relations (id, user_id, source_instance_id, source_model_definition_id, source_label,
					relation_field_name, relation_field_label, relation_type, target_instance_id, target_model_definition_id, target_label, created_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
				ON CONFLICT (id) DO UPDATE SET
					source_label=EXCLUDED.source_label, target_label=EXCLUDED.target_label
			`, relID, userID, instanceID, targetModelDefID, instanceLabel,
				fieldName, fieldLabel, relationType, tid, targetModelDefID, targetLabel, now)
		}

		edges = append(edges, linkEdge{
			FieldName:       fieldName,
			FieldLabel:      fieldLabel,
			RelationType:    relationType,
			TargetModelID:   targetModelDefID,
			TargetModelName: targetMName,
			TargetInstances: targets,
		})
	}

	if edges == nil {
		edges = []linkEdge{}
	}

	// --- Inverse relations: what instances point to the current instance ---
	type inverseItem struct {
		SourceInstanceID    string `json:"source_instance_id"`
		SourceInstanceLabel string `json:"source_instance_label"`
		SourceModelName     string `json:"source_model_name"`
		SourceModelID       string `json:"source_model_id"`
		FieldLabel          string `json:"field_label"`
		FieldName           string `json:"field_name"`
		RelationType        string `json:"relation_type"`
	}
	var inverseEdges []inverseItem

	invRows, err := DB.QueryContext(ctx, `
		SELECT id, model_id, name, fields FROM model_settings
	`)
	if err == nil {
		defer invRows.Close()
		for invRows.Next() {
			var msID, msModelID, msName string
			var invFieldsRaw json.RawMessage
			if err := invRows.Scan(&msID, &msModelID, &msName, &invFieldsRaw); err != nil {
				continue
			}
			invFields := parseFields(invFieldsRaw)

			invDisplayField := ""
			for _, raw := range invFields {
				f, ok := raw.(map[string]any)
				if !ok || toStr(f["type"]) == "relation" || IsAutoGeneratedRel(f) {
					continue
				}
				invDisplayField = toStr(f["name"])
				break
			}

			invTableName := GetPerInstanceTableNameByModelID(msModelID)

			for _, rawf := range invFields {
				f, ok := rawf.(map[string]any)
				if !ok || toStr(f["type"]) != "relation" {
					continue
				}
				rel, ok := f["relation"].(map[string]any)
				if !ok || toBool(rel["auto_generated"]) {
					continue
				}
				if toStr(rel["model_id"]) != targetModelDefID && toStr(rel["model_id"]) != targetModelID {
					continue
				}

				invFieldName := toStr(f["name"])
				instRows, err := DB.QueryContext(ctx, fmt.Sprintf(
					`SELECT id, data FROM %s WHERE data->$1 ? $2 OR data->>$1 = $2`, invTableName),
					invFieldName, instanceID)
				if err != nil {
					continue
				}
				for instRows.Next() {
					var instID string
					var instDataRaw json.RawMessage
					if err := instRows.Scan(&instID, &instDataRaw); err != nil {
						continue
					}
					var instDataMap map[string]any
					json.Unmarshal(instDataRaw, &instDataMap)
					instLabel := msName + " " + instID
					if invDisplayField != "" {
						if v := instDataMap[invDisplayField]; v != nil {
							instLabel = fmt.Sprint(v)
						}
					}
					inverseEdges = append(inverseEdges, inverseItem{
						SourceInstanceID:    instID,
						SourceInstanceLabel: instLabel,
						SourceModelName:     msName,
						SourceModelID:       msID,
						FieldLabel:          toStr(f["label"]),
						FieldName:           invFieldName,
						RelationType:        invertRelationType(toStr(rel["relation_type"])),
					})
				}
				instRows.Close()
			}
		}
	}

	if inverseEdges == nil {
		inverseEdges = []inverseItem{}
	}

	JsonOK(w, map[string]any{
		"source":       sourceNode,
		"edges":        edges,
		"inverseEdges": inverseEdges,
	})
}
