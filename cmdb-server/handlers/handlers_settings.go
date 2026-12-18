package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"cmdb-server/scheduler"
)

func normalizeField(field map[string]any, index int) map[string]any {
	name, _ := field["name"].(string)
	typeVal, _ := field["type"].(string)
	id, _ := field["id"].(string)
	if id == "" {
		id = fmt.Sprintf("field-%d", index+1)
	}

	relation := field["relation"]
	if rel, ok := relation.(map[string]any); ok && len(rel) > 0 {
		normalizedRel := map[string]any{
			"model_id": strings.TrimSpace(toStr(rel["model_id"])),
			// 关系类型在落库前就归一化：校验函数里写回的是它自己的副本，
			// 而真正存入 model_settings.fields 的是另一次 normalizeField 的结果。
			// 只在校验副本里归一化，会让 one_to_one 这类历史写法原样留在库里，
			// 之后所有按字段自身 relation_type 判断的地方都得再兜一次底。
			"relation_type":       normalizeRelationType(toStr(rel["relation_type"])),
			"foreign_key":         strings.TrimSpace(toStr(rel["foreign_key"])),
			"display_field":       strings.TrimSpace(toStr(rel["display_field"])),
			"local_display_field": strings.TrimSpace(toStr(rel["local_display_field"])),
			"auto_generated":      toBool(rel["auto_generated"]),
			"source_model_id":     strings.TrimSpace(toStr(rel["source_model_id"])),
		}
		if v, ok := rel["source_model_name"]; ok {
			normalizedRel["source_model_name"] = strings.TrimSpace(toStr(v))
		}
		if v, ok := rel["source_field_id"]; ok {
			normalizedRel["source_field_id"] = strings.TrimSpace(toStr(v))
		}
		if v, ok := rel["source_field_name"]; ok {
			normalizedRel["source_field_name"] = strings.TrimSpace(toStr(v))
		}
		// 关系规则映射：自动匹配规则
		var matchRules []any
		if raw, ok := rel["match_rules"]; ok {
			if arr, ok := raw.([]any); ok {
				for _, item := range arr {
					if m, ok := item.(map[string]any); ok {
						sf := strings.TrimSpace(toStr(m["source_field"]))
						tf := strings.TrimSpace(toStr(m["target_field"]))
						if sf != "" && tf != "" {
							ruleMap := map[string]any{
								"source_field": sf,
								"target_field": tf,
							}
							if op := strings.TrimSpace(toStr(m["operator"])); op != "" {
								ruleMap["operator"] = op
							}
							matchRules = append(matchRules, ruleMap)
						}
					}
				}
			}
		}
		if matchRules == nil {
			matchRules = []any{}
		}
		normalizedRel["match_rules"] = matchRules
		// 匹配模式：and-全部满足 or-任一满足
		normalizedRel["match_mode"] = strings.TrimSpace(toStr(rel["match_mode"]))
		relation = normalizedRel
	} else {
		relation = nil
	}

	// 处理枚举选项
	var enumOptions []any
	if raw, ok := field["enum_options"]; ok {
		if arr, ok := raw.([]any); ok {
			enumOptions = arr
		}
	}
	if enumOptions == nil {
		enumOptions = []any{}
	}

	// 处理引用模型字段（ref_model）
	var refModel map[string]any
	if raw, ok := field["ref_model"]; ok && raw != nil {
		if rm, ok := raw.(map[string]any); ok {
			modelId := strings.TrimSpace(toStr(rm["model_id"]))
			fieldName := strings.TrimSpace(toStr(rm["field_name"]))
			if modelId != "" && fieldName != "" {
				refModel = map[string]any{
					"model_id":   modelId,
					"field_name": fieldName,
				}
			}
		}
	}

	// 处理字段告警配置（仅 date/datetime 字段支持）
	fieldAlert := NormalizeFieldAlertConfig(field["field_alert"], strings.TrimSpace(typeVal))

	// 处理 IP 子类型 (ipv4 / ipv6)
	ipVersion := strings.ToLower(strings.TrimSpace(toStr(field["ip_version"])))
	if strings.TrimSpace(typeVal) == "ip" {
		if ipVersion != "ipv6" {
			ipVersion = "ipv4"
		}
	} else {
		ipVersion = ""
	}

	result := map[string]any{
		"id":                strings.TrimSpace(id),
		"name":              strings.TrimSpace(name),
		"label":             strings.TrimSpace(toStr(field["label"])),
		"type":              strings.TrimSpace(typeVal),
		"ip_version":        ipVersion,
		"required":          toBool(field["required"]),
		"unique":            toBool(field["unique"]),
		"default_value":     field["default_value"],
		"description":       strings.TrimSpace(toStr(field["description"])),
		"enum_options":      enumOptions,
		"relation":          relation,
		"ref_model":         refModel,
		"display_transform": strings.TrimSpace(toStr(field["display_transform"])),
		"display_unit":      strings.TrimSpace(toStr(field["display_unit"])),
		"display_avatar":    toBool(field["display_avatar"]),
		"badge_style":       toBool(field["badge_style"]),
		"badge_color":       strings.TrimSpace(toStr(field["badge_color"])),
		"badge_text_color":  strings.TrimSpace(toStr(field["badge_text_color"])),
		"value_script":      strings.TrimSpace(toStr(field["value_script"])),
		"value_script_lang": strings.TrimSpace(strings.ToLower(toStr(field["value_script_lang"]))),
	}
	if fieldAlert != nil {
		result["field_alert"] = fieldAlert
	}

	return result
}

func toStr(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func toBool(v any) bool {
	if v == nil {
		return false
	}
	if b, ok := v.(bool); ok {
		return b
	}
	if s, ok := v.(string); ok {
		t := strings.ToLower(strings.TrimSpace(s))
		return t == "true" || t == "1" || t == "是" || t == "有效" || t == "yes" || t == "y"
	}
	return false
}

func ensureSystemFields(fields []any) []any {
	var result []any
	for _, f := range fields {
		fm, ok := f.(map[string]any)
		if !ok {
			continue
		}
		if !IsSystemField(toStr(fm["name"])) {
			result = append(result, f)
		}
	}
	for _, sf := range SYSTEM_FIELDS {
		result = append(result, map[string]any{
			"id":            sf.ID,
			"name":          sf.Name,
			"label":         sf.Label,
			"type":          sf.Type,
			"required":      sf.Required,
			"unique":        sf.Unique,
			"default_value": sf.DefaultValue,
			"description":   sf.Description,
			"relation":      sf.Relation,
		})
	}
	return result
}

func ensureFieldsWithSystem(raw json.RawMessage) json.RawMessage {
	var fields []any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return raw
	}
	result := ensureSystemFields(fields)
	bs, _ := json.Marshal(result)
	return bs
}

func validateModelPayload(ctx context.Context, body map[string]any, userID string, currentID string) []string {
	var errors []string
	// 导入兜底模式：关联模型不存在时不报错，保留软引用（目标模型导入后自动生效）
	allowMissingRelation := toBool(body["allow_missing_relation"])

	if modelID, ok := body["model_id"]; ok {
		mid := strings.TrimSpace(toStr(modelID))
		if mid == "" {
			errors = append(errors, "模型 ID 不能为空")
		} else if !regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`).MatchString(mid) {
			errors = append(errors, "模型 ID 只能包含字母、数字和下划线，且不能以数字开头")
		} else {
			var count int
			DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM model_settings WHERE user_id=$1 AND model_id=$2 AND id!=$3`,
				userID, mid, currentID).Scan(&count)
			if count > 0 {
				errors = append(errors, "模型 ID 已存在")
			}
		}
	} else {
		errors = append(errors, "模型 ID 不能为空")
	}

	if name, ok := body["name"]; ok {
		n := strings.TrimSpace(toStr(name))
		if n == "" {
			errors = append(errors, "模型名称不能为空")
		} else {
			var count int
			DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM model_settings WHERE user_id=$1 AND name=$2 AND id!=$3`,
				userID, n, currentID).Scan(&count)
			if count > 0 {
				errors = append(errors, "模型名称已存在")
			}
		}
	} else {
		errors = append(errors, "模型名称不能为空")
	}

	if categoryL1Raw, ok := body["category_l1"]; ok {
		if strings.TrimSpace(toStr(categoryL1Raw)) == "" {
			errors = append(errors, "一级分类不能为空")
		}
	} else {
		errors = append(errors, "一级分类不能为空")
	}

	if fields, ok := body["fields"]; ok {
		fArr, ok2 := fields.([]any)
		if !ok2 {
			errors = append(errors, "字段列表必须是数组")
		} else if len(fArr) == 0 {
			errors = append(errors, "至少需要定义一个字段")
		} else {
			seen := map[string]bool{}
			// 记录「非反向」关联字段指向的目标模型，防止同一目标出现重复关联配置。
			relationTargets := map[string]string{}
			// 记录外键列名，防止同一模型内两个关系字段占用同一外键。
			foreignKeys := map[string]string{}
			for i, f := range fArr {
				fm, ok3 := f.(map[string]any)
				if !ok3 {
					continue
				}
				nf := normalizeField(fm, i)
				if IsSystemField(toStr(nf["name"])) {
					continue
				}
				fname := toStr(nf["name"])
				flabel := toStr(fm["label"])
				ftype := toStr(nf["type"])
				var prefix string
				if fname != "" {
					if flabel != "" && flabel != fname {
						prefix = fmt.Sprintf("字段「%s」（%s）", flabel, fname)
					} else {
						prefix = fmt.Sprintf("字段「%s」", fname)
					}
				} else if flabel != "" {
					prefix = fmt.Sprintf("字段「%s」", flabel)
				} else if ftype != "" {
					prefix = fmt.Sprintf("第 %d 个字段（%s类型）", i+1, ftype)
				} else {
					prefix = fmt.Sprintf("第 %d 个字段", i+1)
				}
				if fname == "" {
					errors = append(errors, prefix+" 的名称不能为空")
				} else if !regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`).MatchString(fname) {
					errors = append(errors, prefix+" 的名称只能包含字母、数字和下划线，且不能以数字开头")
				} else if seen[fname] {
					errors = append(errors, "字段名称 "+fname+" 重复")
				} else {
					seen[fname] = true
				}

				if !contains(SUPPORTED_FIELD_TYPES, ftype) {
					errors = append(errors, prefix+" 的类型不受支持")
				}

				// 字段告警配置校验：仅 date/datetime 支持，且必须选择至少一个启用的通知配置
				if faRaw, hasFA := fm["field_alert"]; hasFA && faRaw != nil {
					if fa, okFA := faRaw.(map[string]any); okFA && toBool(fa["enabled"]) {
						if ftype != "date" && ftype != "datetime" {
							errors = append(errors, prefix+" 的类型不支持字段告警（仅日期/日期时间）")
						} else {
							var ids []string
							if arr, okIDs := fa["notify_config_ids"].([]any); okIDs {
								for _, v := range arr {
									s := strings.TrimSpace(toStr(v))
									if s != "" {
										ids = append(ids, s)
									}
								}
							}
							if len(ids) == 0 {
								errors = append(errors, prefix+" 开启告警后需至少选择一个通知配置")
							} else {
								for _, cid := range ids {
									if cid == "internal_message" || cid == "internal-message" {
										continue
									}
									lookupID := cid
									itemID := ""
									if strings.Contains(cid, ":") {
										parts := strings.SplitN(cid, ":", 2)
										lookupID = parts[0]
										itemID = parts[1]
									}
									var cfgType string
									var enabled bool
									var configRaw string
									err := DB.QueryRowContext(ctx, `SELECT config_type, enabled, COALESCE(config::text, '{}') FROM notification_configs WHERE id=$1 OR config_type=$1`, lookupID).
										Scan(&cfgType, &enabled, &configRaw)
									if err != nil {
										errors = append(errors, prefix+" 选择的通知配置不存在: "+cid)
										break
									}
									if !enabled {
										errors = append(errors, prefix+" 选择的通知配置未启用")
										break
									}
									if itemID != "" {
										cfgObj := parseConfigValue(configRaw)
										foundItem := false
										if cfgMap, ok := cfgObj.(map[string]interface{}); ok {
											if itemsArr, okItems := cfgMap["items"].([]interface{}); okItems {
												for _, it := range itemsArr {
													if itMap, okIt := it.(map[string]interface{}); okIt {
														if toStr(itMap["id"]) == itemID {
															if itMap["enabled"] == nil || toBool(itMap["enabled"]) {
																foundItem = true
															}
															break
														}
													}
												}
											}
										}
										if !foundItem {
											errors = append(errors, prefix+" 选择的通知配置项不存在或未启用")
											break
										}
									}
								}
							}
							if tmpl := toStr(fa["template"]); len(tmpl) > 2000 {
								errors = append(errors, prefix+" 的告警模板过长（最多 2000 字符）")
							}
							if toBool(fa["repeat_enabled"]) {
								repeatInterval := int(toFloat64(fa["repeat_interval"]))
								repeatUnit := strings.ToLower(strings.TrimSpace(toStr(fa["repeat_unit"])))
								repeatTimes := int(toFloat64(fa["repeat_times"]))
								if repeatInterval < 1 {
									errors = append(errors, prefix+" 重复发送的间隔至少配置 1")
								}
								if repeatUnit != "hour" && repeatUnit != "day" {
									errors = append(errors, prefix+" 重复发送的单位仅支持时（hour）或天（day）")
								}
								if repeatTimes < 1 {
									errors = append(errors, prefix+" 重复发送的次数至少配置 1 次（加上首次至少共提醒 2 次）")
								}
								if repeatTimes > 100 {
									errors = append(errors, prefix+" 重复发送的次数最多 100 次")
								}
							}
						}
					}
				}

				if ftype == "relation" {
					if rel, ok4 := nf["relation"].(map[string]any); ok4 {
						relModelID := strings.TrimSpace(toStr(rel["model_id"]))
						if relModelID == "" {
							errors = append(errors, prefix+" 必须选择关联模型")
						} else {
							// 反向关系字段(auto_generated)允许指向自身之外的任意模型；
							// 普通关联字段禁止自关联，否则外键归属与反向回填会形成环。
							if !toBool(rel["auto_generated"]) && (currentID != "" && relModelID == currentID || relModelID == strings.TrimSpace(toStr(body["model_id"]))) {
								errors = append(errors, prefix+" 不能关联模型自身")
							}
							if _, err := getModelSettingByID(ctx, relModelID); err != nil {
								if !allowMissingRelation {
									errors = append(errors, prefix+" 关联的模型不存在")
								}
							}
						}
						// 关系类型归一化：兼容历史下划线写法并统一回写为驼峰标准值。
						relType := normalizeRelationType(toStr(rel["relation_type"]))
						if !contains(SUPPORTED_RELATION_TYPES, relType) {
							errors = append(errors, prefix+" 的关系类型不受支持")
						} else {
							rel["relation_type"] = relType
						}
						// 反向字段（auto_generated=true）的方向由系统托管，不能采信提交上来的值：
						// 前端回传的是「已取反」的类型（A 的 oneToMany 在 B 侧是 manyToOne），
						// 而独立存储的模型数据不可信、也允许直接调接口改。一旦被改成 manyToOne，
						// 单条校验与批内校验都会按「非独占」放过两条数据共享同一个目标，
						// 所以这里以来源模型的正向字段为准，重新推导方向并回写。
						if toBool(rel["auto_generated"]) {
							if srcMS, sf := resolveInverseSourceFieldDB(ctx, rel); sf != nil {
								if sfRel, ok := sf["relation"].(map[string]any); ok {
									rel["source_model_id"] = srcMS
									rel["source_field_id"] = toStr(sf["id"])
									rel["source_field_name"] = toStr(sf["name"])
									rel["relation_type"] = invertRelationType(toStr(sfRel["relation_type"]))
								}
							} else {
								errors = append(errors, prefix+" 的来源关系已不存在，无法确定反向字段类型")
							}
						}
						// 反向关系字段（auto_generated=true）由系统托管，不强制外键
						if !toBool(rel["auto_generated"]) {
							// 重复关联：同一目标模型 + 同一关系方向只允许配置一个正向字段。
							if relModelID != "" {
								key := relModelID + "|" + relType
								if prev, dup := relationTargets[key]; dup {
									errors = append(errors, prefix+" 与字段「"+prev+"」重复关联同一模型（"+relType+"）")
								} else {
									relationTargets[key] = toStr(nf["name"])
								}
							}
							fk := strings.TrimSpace(toStr(rel["foreign_key"]))
							if fk == "" {
								// 自动生成外键字段名：字段名_id
								srcName := strings.TrimSpace(toStr(nf["name"]))
								if srcName != "" {
									fk = srcName + "_id"
									rel["foreign_key"] = fk
								}
							}
							if fk != "" && !regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`).MatchString(fk) {
								errors = append(errors, prefix+" 的「外键字段」名只能包含字母、数字和下划线，且不能以数字开头")
							}
							// foreign_key 只是关系配置里的逻辑列名，不落成模型字段，
							// 运行时读写关联值一律走 data[字段名]，因此不能要求它必须是
							// 某个真实存在的字段（未填写时还会被自动补成「字段名_id」）。
							// 真正需要约束的是：同一模型内不允许两个关系字段占用同一外键，
							// 否则两个关系会静默共享同一列语义。多对多不强制外键，跳过。
							if prev, dup := foreignKeyOwner(relType, fk, foreignKeys); dup {
								errors = append(errors, prefix+" 的外键字段「"+fk+"」已被字段「"+prev+"」占用，同一模型内不能重复")
							} else if strings.TrimSpace(fk) != "" && fkSideOwner(relType) != "none" {
								foreignKeys[fk] = toStr(nf["name"])
							}
						}
					}
				}
			}
		}
	} else {
		errors = append(errors, "字段列表不能为空")
	}

	if toBool(body["null_alert"]) {
		mode := strings.TrimSpace(toStr(body["null_alert_mode"]))
		if mode != "" && mode != "single" && mode != "repeat" {
			errors = append(errors, "空值告警模式仅支持单次告警（single）或重复告警（repeat）")
		}
		if mode == "repeat" || mode == "" {
			if intVal, ok := body["null_alert_interval_hours"]; ok && intVal != nil {
				interval := int(toFloat64(intVal))
				if interval < 1 {
					errors = append(errors, "空值告警重复频率必须为大于等于1的整数（小时）")
				}
			}
		}

		var alertFields []string
		if rawAlertFields, ok := body["null_alert_fields"]; ok && rawAlertFields != nil {
			if arr, okArr := rawAlertFields.([]any); okArr {
				for _, it := range arr {
					s := strings.TrimSpace(toStr(it))
					if s != "" {
						alertFields = append(alertFields, s)
					}
				}
			} else if arrStr, okStr := rawAlertFields.([]string); okStr {
				for _, s := range arrStr {
					s = strings.TrimSpace(s)
					if s != "" {
						alertFields = append(alertFields, s)
					}
				}
			}
		}
		if len(alertFields) == 0 {
			errors = append(errors, "开启空值告警后必须至少选择一个告警字段")
		}

		var cfgIDs []string
		if rawCfg, ok := body["notify_config_ids"]; ok && rawCfg != nil {
			if arr, okArr := rawCfg.([]any); okArr {
				for _, it := range arr {
					s := strings.TrimSpace(toStr(it))
					if s != "" {
						cfgIDs = append(cfgIDs, s)
					}
				}
			} else if arrStr, okStr := rawCfg.([]string); okStr {
				for _, s := range arrStr {
					s = strings.TrimSpace(s)
					if s != "" {
						cfgIDs = append(cfgIDs, s)
					}
				}
			}
		}
		if len(cfgIDs) == 0 {
			errors = append(errors, "开启空值告警后必须配置通知方式")
		} else {
			for _, cid := range cfgIDs {
				if cid == "internal_message" || cid == "internal-message" {
					continue
				}
				lookupID := cid
				itemID := ""
				if strings.Contains(cid, ":") {
					parts := strings.SplitN(cid, ":", 2)
					lookupID = parts[0]
					itemID = parts[1]
				}
				var cfgType string
				var enabled bool
				var configRaw string
				err := DB.QueryRowContext(ctx, `SELECT config_type, enabled, COALESCE(config::text, '{}') FROM notification_configs WHERE id=$1 OR config_type=$1`, lookupID).
					Scan(&cfgType, &enabled, &configRaw)
				if err != nil {
					errors = append(errors, "空值告警选择的通知配置不存在: "+cid)
					break
				}
				if !enabled {
					errors = append(errors, "空值告警选择的通知配置未启用: "+cid)
					break
				}
				if itemID != "" {
					cfgObj := parseConfigValue(configRaw)
					foundItem := false
					if cfgMap, ok := cfgObj.(map[string]interface{}); ok {
						if itemsArr, okItems := cfgMap["items"].([]interface{}); okItems {
							for _, it := range itemsArr {
								if itMap, okIt := it.(map[string]interface{}); okIt {
									if toStr(itMap["id"]) == itemID {
										if itMap["enabled"] == nil || toBool(itMap["enabled"]) {
											foundItem = true
										}
										break
									}
								}
							}
						}
					}
					if !foundItem {
						errors = append(errors, "空值告警选择的通知配置项不存在或未启用: "+cid)
						break
					}
				}
			}
		}
	}

	return errors
}

func contains(slice []string, s string) bool {
	for _, item := range slice {
		if item == s {
			return true
		}
	}
	return false
}

// uniqueNonEmpty 去重并丢掉空串，保持首次出现的顺序：
// 同一个模型可能有多条关系字段指向它，提示里不该重复报同一个模型名。
func uniqueNonEmpty(items []string) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		it = strings.TrimSpace(it)
		if it == "" || contains(out, it) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// stepNo 把步骤序号格式化成 ①②③……，删除模型提示按步骤顺序展示。
func stepNo(n int) string {
	circles := []rune("①②③④⑤⑥⑦⑧⑨⑩")
	if n >= 0 && n < len(circles) {
		return string(circles[n])
	}
	return fmt.Sprintf("%d", n+1)
}

// @Summary      列出模型配置
// @Description  分页获取当前用户的全部模型定义
// @Tags         模型配置
// @Accept       json
// @Produce      json
// @Param        page      query  int  false  "Page number (default 1)"
// @Param        per_page  query  int  false  "Items per page (default 20, max 200)"
// @Success      200  {object}  PaginatedResponse  "Paginated response with items ([]ModelSetting), total, page, per_page, pages"
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /models [get]
func ListModelSettings(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	page, perPage := ParsePaginationUnlimited(r)
	offset := (page - 1) * perPage

	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
	if keyword == "" {
		keyword = strings.TrimSpace(r.URL.Query().Get("search"))
	}

	whereClause := ""
	var countArgs []interface{}
	var queryArgs []interface{}

	if keyword != "" {
		whereClause = " WHERE (ms.name ILIKE $1 OR ms.model_id ILIKE $1 OR ms.description ILIKE $1 OR ms.category ILIKE $1)"
		pattern := "%" + keyword + "%"
		countArgs = append(countArgs, pattern)
		queryArgs = append(queryArgs, pattern, perPage, offset)
	} else {
		queryArgs = append(queryArgs, perPage, offset)
	}

	var total int
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM model_settings ms%s", whereClause)
	if len(countArgs) > 0 {
		DB.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total)
	} else {
		DB.QueryRowContext(ctx, countQuery).Scan(&total)
	}

	limitOffsetClause := "$1 OFFSET $2"
	if keyword != "" {
		limitOffsetClause = "$2 OFFSET $3"
	}

	query := fmt.Sprintf(`
		SELECT ms.id, ms.user_id, COALESCE(u.username, ''), ms.model_id, ms.name, ms.description, ms.category, ms.category_l1, COALESCE(ms.category_l3, ''), ms.fields,
		       COALESCE(ms.approval_enabled, FALSE), COALESCE(ms.approver_ids, '[]'::jsonb), COALESCE(ms.is_hidden, FALSE),
		       COALESCE(ms.auto_match_enabled, FALSE), COALESCE(ms.auto_match_cron, '0 */2 * * *'), ms.auto_match_last_run_at::text,
		       COALESCE(ms.auto_match_last_status, ''), COALESCE(ms.auto_match_last_error, ''),
		       COALESCE(ms.null_alert, FALSE), COALESCE(ms.null_alert_fields, '[]'::jsonb),
		       COALESCE(ms.null_alert_mode, 'repeat'), COALESCE(ms.null_alert_interval_hours, 24), ms.null_alert_last_sent_at::text,
		       COALESCE(ms.notify_config_ids, '[]'::jsonb),
		       COALESCE(ms.inherited_from, '[]'::jsonb),
		       ms.created_at, ms.updated_at
		FROM model_settings ms LEFT JOIN users u ON u.id = ms.user_id%s ORDER BY ms.created_at DESC, ms.id DESC LIMIT %s
	`, whereClause, limitOffsetClause)

	rows, err := DB.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var result []ModelSetting
	for rows.Next() {
		var ms ModelSetting
		if err := rows.Scan(&ms.ID, &ms.UserID, &ms.Username, &ms.ModelID, &ms.Name, &ms.Description, &ms.Category, &ms.CategoryL1, &ms.CategoryL3, &ms.Fields,
			&ms.ApprovalEnabled, &ms.ApproverIDs, &ms.IsHidden, &ms.AutoMatchEnabled, &ms.AutoMatchCron, &ms.AutoMatchLastRunAt,
			&ms.AutoMatchLastStatus, &ms.AutoMatchLastError, &ms.NullAlert, &ms.NullAlertFields,
			&ms.NullAlertMode, &ms.NullAlertIntervalHours, &ms.NullAlertLastSentAt,
			&ms.NotifyConfigIDs, &ms.InheritedFrom, &ms.CreatedAt, &ms.UpdatedAt); err != nil {
			JsonError(w, err.Error(), 500)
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

// @Summary      获取模型配置
// @Description  根据ID获取单个模型定义
// @Tags         模型配置
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Model Setting ID or Model ID"
// @Success      200  {object}  ModelSetting
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /models/{id} [get]
func GetModelSetting(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	ms, err := getModelSettingByID(ctx, id)
	if err != nil {
		JsonError(w, "模型不存在", 404)
		return
	}
	ms.Fields = ensureFieldsWithSystem(ms.Fields)
	JsonOK(w, ms)
}

// @Summary      创建模型配置
// @Description  创建新的模型定义
// @Tags         模型配置
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Model definition payload (model_id, name, description, category, fields)"
// @Success      200   {object}  ModelSetting
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /models [post]
// normalizeAutoMatchConfig 规范化「自动匹配关联」配置。
// Cron 留空表示不自动调度；前端默认填入「0 */2 * * *」（每 2 小时一次）。
func normalizeAutoMatchConfig(body map[string]any) (bool, string, error) {
	enabled := toBool(body["auto_match_enabled"])
	cronExpr := strings.TrimSpace(toStr(body["auto_match_cron"]))
	if cronExpr == "" {
		return enabled, "", nil
	}
	if _, err := scheduler.ComputeNextCronRun(cronExpr, time.Now()); err != nil {
		return false, "", fmt.Errorf("自动匹配 Cron 表达式无效：%v", err)
	}
	return enabled, cronExpr, nil
}

func createSingleModelSetting(ctx context.Context, tx *sql.Tx, userID string, body map[string]any) (string, error) {
	errors := validateModelPayload(ctx, body, userID, "")
	if len(errors) > 0 {
		return "", fmt.Errorf("%s", strings.Join(errors, "；"))
	}
	id := uuid.New().String()
	modelID := strings.TrimSpace(toStr(body["model_id"]))
	name := strings.TrimSpace(toStr(body["name"]))
	description := strings.TrimSpace(toStr(body["description"]))
	category := strings.TrimSpace(toStr(body["category"]))
	categoryL1 := strings.TrimSpace(toStr(body["category_l1"]))
	categoryL3 := strings.TrimSpace(toStr(body["category_l3"]))
	approvalEnabled := toBool(body["approval_enabled"])
	isHidden := toBool(body["is_hidden"])
	autoMatchEnabled, autoMatchCron, err := normalizeAutoMatchConfig(body)
	if err != nil {
		return "", err
	}
	nullAlert := toBool(body["null_alert"])
	nullAlertMode := strings.TrimSpace(toStr(body["null_alert_mode"]))
	if nullAlertMode == "" {
		nullAlertMode = "repeat"
	}
	nullAlertIntervalHours := 24
	if intVal, ok := body["null_alert_interval_hours"]; ok && intVal != nil {
		if v := int(toFloat64(intVal)); v > 0 {
			nullAlertIntervalHours = v
		}
	}
	approverIDsRaw, _ := json.Marshal(body["approver_ids"])
	if approverIDsRaw == nil {
		approverIDsRaw = []byte("[]")
	}
	nullAlertFieldsRaw, _ := json.Marshal(body["null_alert_fields"])
	if nullAlertFieldsRaw == nil {
		nullAlertFieldsRaw = []byte("[]")
	}
	notifyConfigIDsRaw, _ := json.Marshal(body["notify_config_ids"])
	if notifyConfigIDsRaw == nil {
		notifyConfigIDsRaw = []byte("[]")
	}

	rawFields := body["fields"]
	var fieldsArr []any
	if f, ok := rawFields.([]any); ok {
		normalized := make([]any, len(f))
		for i, fi := range f {
			if fm, ok := fi.(map[string]any); ok {
				normalized[i] = normalizeField(fm, i)
			} else {
				normalized[i] = fi
			}
		}
		fieldsArr = ensureSystemFields(normalized)
	} else {
		fieldsArr = []any{}
	}
	fieldsJSON, _ := json.Marshal(fieldsArr)

	inheritedFromRaw, _ := json.Marshal(body["inherited_from"])
	if inheritedFromRaw == nil || string(inheritedFromRaw) == "null" {
		inheritedFromRaw = []byte("[]")
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO model_settings (id, user_id, model_id, name, description, category, category_l1, category_l3, fields, approval_enabled, approver_ids, is_hidden, auto_match_enabled, auto_match_cron, null_alert, null_alert_fields, null_alert_mode, null_alert_interval_hours, notify_config_ids, inherited_from)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
	`, id, userID, modelID, name, description, category, categoryL1, categoryL3, fieldsJSON, approvalEnabled, approverIDsRaw, isHidden, autoMatchEnabled, autoMatchCron, nullAlert, nullAlertFieldsRaw, nullAlertMode, nullAlertIntervalHours, notifyConfigIDsRaw, inheritedFromRaw)
	if err != nil {
		return "", err
	}

	syncInverseRelations(ctx, tx, userID, id, fieldsArr)

	return modelID, nil
}

func ensurePerInstanceTableForModel(modelID string) {
	tableName := GetPerInstanceTableNameByModelID(modelID)
	if err := ensurePerInstanceTable(context.Background(), tableName); err != nil {
		log.Printf("[模型配置] 确保实例物理表 %s 失败：%v", tableName, err)
	}
}

func EnsureAllModelInstanceTables() {
	if DB == nil {
		return
	}
	rows, err := DB.Query(`SELECT DISTINCT model_id FROM model_settings WHERE model_id IS NOT NULL AND model_id != ''`)
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var modelID string
		if err := rows.Scan(&modelID); err == nil && modelID != "" {
			ensurePerInstanceTableForModel(modelID)
		}
	}
}

func CreateModelSetting(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		JsonError(w, fmt.Sprintf("读取请求体失败：%v", err), 400)
		return
	}

	trimmed := bytes.TrimSpace(bodyBytes)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var bodies []map[string]any
		if err := json.Unmarshal(bodyBytes, &bodies); err != nil {
			JsonError(w, fmt.Sprintf("JSON 解析失败：%v", err), 400)
			return
		}
		if len(bodies) == 0 {
			JsonError(w, "批量创建数据不能为空", 400)
			return
		}

		tx, err := DB.BeginTx(ctx, nil)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
		defer tx.Rollback()

		var successCount int
		var failErrors []map[string]any
		var createdModelIDs []string
		for i, b := range bodies {
			spName := fmt.Sprintf("sp_%d", i)
			tx.ExecContext(ctx, "SAVEPOINT "+spName)
			modelID, err := createSingleModelSetting(ctx, tx, userID, b)
			if err != nil {
				tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+spName)
				failErrors = append(failErrors, map[string]any{"index": i + 1, "message": err.Error()})
				continue
			}
			tx.ExecContext(ctx, "RELEASE SAVEPOINT "+spName)
			createdModelIDs = append(createdModelIDs, modelID)
			successCount++
		}
		if err := tx.Commit(); err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
		for _, mid := range createdModelIDs {
			ensurePerInstanceTableForModel(mid)
			ScheduleModelFieldIndexSync(mid)
		}
		failCount := len(failErrors)
		msg := fmt.Sprintf("批量创建完成，成功 %d 条", successCount)
		if failCount > 0 {
			msg += fmt.Sprintf("，失败 %d 条", failCount)
		}
		resp := map[string]any{"code": 200, "message": msg, "success_count": successCount, "fail_count": failCount}
		if failCount > 0 {
			resp["error"] = failErrors[0]["message"]
		}
		JsonOK(w, resp)
		return
	}

	var body map[string]any
	if err := json.Unmarshal(bodyBytes, &body); err != nil {
		JsonError(w, fmt.Sprintf("JSON 解析失败：%v", err), 400)
		return
	}

	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	modelID, err := createSingleModelSetting(ctx, tx, userID, body)
	if err != nil {
		JsonError(w, err.Error(), 400)
		return
	}

	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	ensurePerInstanceTableForModel(modelID)
	ScheduleModelFieldIndexSync(modelID)
	JsonOK(w, map[string]any{"success": true, "message": "创建成功"})
}

// @Summary      复制模型配置
// @Description  复制现有模型定义以创建新模型
// @Tags         模型配置
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "Source Model Setting ID"
// @Param        body  body      object  true  "New model basic info (model_id, name, description, category, category_l1, approval_enabled, approver_ids)"
// @Success      200   {object}  map[string]string
// @Failure      404   {object}  map[string]string
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /models/{id}/copy [post]
func CopyModelSetting(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	sourceID := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	source, err := getModelSettingByID(ctx, sourceID)
	if err != nil {
		JsonError(w, "源模型不存在", 404)
		return
	}

	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "请求数据格式错误", 400)
		return
	}

	newModelID := strings.TrimSpace(toStr(body["model_id"]))
	newName := strings.TrimSpace(toStr(body["name"]))
	newDescription := strings.TrimSpace(toStr(body["description"]))
	newCategory := strings.TrimSpace(toStr(body["category"]))
	newCategoryL1 := strings.TrimSpace(toStr(body["category_l1"]))
	newCategoryL3 := strings.TrimSpace(toStr(body["category_l3"]))
	newApprovalEnabled := toBool(body["approval_enabled"])
	newIsHidden := toBool(body["is_hidden"])
	// 复制时默认沿用源模型的自动匹配配置，请求体可覆盖
	autoMatchBody := map[string]any{
		"auto_match_enabled": source.AutoMatchEnabled,
		"auto_match_cron":    source.AutoMatchCron,
	}
	if v, ok := body["auto_match_enabled"]; ok {
		autoMatchBody["auto_match_enabled"] = v
	}
	if v, ok := body["auto_match_cron"]; ok {
		autoMatchBody["auto_match_cron"] = v
	}
	newAutoMatchEnabled, newAutoMatchCron, err := normalizeAutoMatchConfig(autoMatchBody)
	if err != nil {
		JsonError(w, err.Error(), 400)
		return
	}
	newNullAlert := toBool(body["null_alert"])
	newNullAlertMode := strings.TrimSpace(toStr(body["null_alert_mode"]))
	if newNullAlertMode == "" {
		newNullAlertMode = "repeat"
	}
	newNullAlertIntervalHours := 24
	if intVal, ok := body["null_alert_interval_hours"]; ok && intVal != nil {
		if v := int(toFloat64(intVal)); v > 0 {
			newNullAlertIntervalHours = v
		}
	}
	newApproverIDsRaw, _ := json.Marshal(body["approver_ids"])
	if newApproverIDsRaw == nil {
		newApproverIDsRaw = []byte("[]")
	}
	newNullAlertFieldsRaw, _ := json.Marshal(body["null_alert_fields"])
	if newNullAlertFieldsRaw == nil {
		newNullAlertFieldsRaw = []byte("[]")
	}
	newNotifyConfigIDsRaw, _ := json.Marshal(body["notify_config_ids"])
	if newNotifyConfigIDsRaw == nil {
		newNotifyConfigIDsRaw = []byte("[]")
	}

	if newModelID == "" {
		JsonError(w, "模型 ID 不能为空", 400)
		return
	}
	if !regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`).MatchString(newModelID) {
		JsonError(w, "模型 ID 只能包含字母、数字和下划线，且不能以数字开头", 400)
		return
	}
	if newName == "" {
		JsonError(w, "模型名称不能为空", 400)
		return
	}
	if newCategoryL1 == "" {
		JsonError(w, "一级分类不能为空", 400)
		return
	}

	var count int
	DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM model_settings WHERE user_id=$1 AND model_id=$2`, userID, newModelID).Scan(&count)
	if count > 0 {
		JsonError(w, "模型 ID 已存在", 400)
		return
	}

	var nameCount int
	DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM model_settings WHERE user_id=$1 AND name=$2`, userID, newName).Scan(&nameCount)
	if nameCount > 0 {
		JsonError(w, "模型名称已存在", 400)
		return
	}

	newID := uuid.New().String()

	var sourceFields []any
	if err := json.Unmarshal(source.Fields, &sourceFields); err != nil {
		sourceFields = []any{}
	}

	fieldsJSON, _ := json.Marshal(sourceFields)

	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO model_settings (id, user_id, model_id, name, description, category, category_l1, category_l3, fields, approval_enabled, approver_ids, is_hidden, auto_match_enabled, auto_match_cron, null_alert, null_alert_fields, null_alert_mode, null_alert_interval_hours, notify_config_ids)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
	`, newID, userID, newModelID, newName, newDescription, newCategory, newCategoryL1, newCategoryL3, fieldsJSON, newApprovalEnabled, newApproverIDsRaw, newIsHidden, newAutoMatchEnabled, newAutoMatchCron, newNullAlert, newNullAlertFieldsRaw, newNullAlertMode, newNullAlertIntervalHours, newNotifyConfigIDsRaw)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	syncInverseRelations(ctx, tx, userID, newID, sourceFields)

	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	ensurePerInstanceTableForModel(newModelID)
	ScheduleModelFieldIndexSync(newModelID)

	JsonOK(w, map[string]any{"success": true, "message": "复制成功", "id": newID})
}

// @Summary      更新模型配置
// @Description  更新现有模型定义
// @Tags         模型配置
// @Accept       json
// @Produce      json
// @Param        id    path      string                 true  "Model Setting ID"
// @Param        body  body      object  true  "Updated model fields (model_id, name, description, category, fields)"
// @Success      200   {object}  ModelSetting
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /models/{id} [put]
func UpdateModelSetting(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	existing, err := getModelSettingByID(ctx, id)
	if err != nil {
		JsonError(w, "模型不存在", 404)
		return
	}
	id = existing.ID

	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "请求数据格式错误", 400)
		return
	}

	nextPayload := map[string]any{
		"model_id":                  existing.ModelID,
		"name":                      existing.Name,
		"description":               existing.Description,
		"category":                  existing.Category,
		"category_l1":               existing.CategoryL1,
		"category_l3":               existing.CategoryL3,
		"approval_enabled":          existing.ApprovalEnabled,
		"approver_ids":              existing.ApproverIDs,
		"is_hidden":                 existing.IsHidden,
		"auto_match_enabled":        existing.AutoMatchEnabled,
		"auto_match_cron":           existing.AutoMatchCron,
		"null_alert":                existing.NullAlert,
		"null_alert_fields":         existing.NullAlertFields,
		"null_alert_mode":           existing.NullAlertMode,
		"null_alert_interval_hours": existing.NullAlertIntervalHours,
		"notify_config_ids":         existing.NotifyConfigIDs,
	}
	if v, ok := body["name"]; ok {
		nextPayload["name"] = v
	}
	if v, ok := body["description"]; ok {
		nextPayload["description"] = v
	}
	if v, ok := body["category"]; ok {
		nextPayload["category"] = v
	}
	if v, ok := body["category_l1"]; ok {
		nextPayload["category_l1"] = v
	}
	if v, ok := body["category_l3"]; ok {
		nextPayload["category_l3"] = v
	}
	if v, ok := body["approval_enabled"]; ok {
		nextPayload["approval_enabled"] = v
	}
	if v, ok := body["approver_ids"]; ok {
		nextPayload["approver_ids"] = v
	}
	if v, ok := body["is_hidden"]; ok {
		nextPayload["is_hidden"] = v
	}
	if v, ok := body["auto_match_enabled"]; ok {
		nextPayload["auto_match_enabled"] = v
	}
	if v, ok := body["auto_match_cron"]; ok {
		nextPayload["auto_match_cron"] = v
	}
	if v, ok := body["null_alert"]; ok {
		nextPayload["null_alert"] = v
	}
	if v, ok := body["null_alert_fields"]; ok {
		nextPayload["null_alert_fields"] = v
	}
	if v, ok := body["null_alert_mode"]; ok {
		nextPayload["null_alert_mode"] = v
	}
	if v, ok := body["null_alert_interval_hours"]; ok {
		nextPayload["null_alert_interval_hours"] = v
	}
	if v, ok := body["notify_config_ids"]; ok {
		nextPayload["notify_config_ids"] = v
	}
	if v, ok := body["allow_missing_relation"]; ok {
		nextPayload["allow_missing_relation"] = v
	}
	if v, ok := body["inherited_from"]; ok {
		nextPayload["inherited_from"] = v
	} else {
		var existingInherited []any
		json.Unmarshal(existing.InheritedFrom, &existingInherited)
		nextPayload["inherited_from"] = existingInherited
	}
	if v, ok := body["fields"]; ok {
		nextPayload["fields"] = v
	} else {
		var existingFields []any
		json.Unmarshal(existing.Fields, &existingFields)
		nextPayload["fields"] = existingFields
	}

	errors := validateModelPayload(ctx, nextPayload, userID, id)
	if len(errors) > 0 {
		JsonError(w, strings.Join(errors, "；"), 400)
		return
	}

	modelID := strings.TrimSpace(toStr(nextPayload["model_id"]))
	name := strings.TrimSpace(toStr(nextPayload["name"]))
	description := strings.TrimSpace(toStr(nextPayload["description"]))
	category := strings.TrimSpace(toStr(nextPayload["category"]))
	categoryL1 := strings.TrimSpace(toStr(nextPayload["category_l1"]))
	categoryL3 := strings.TrimSpace(toStr(nextPayload["category_l3"]))
	approvalEnabled := toBool(nextPayload["approval_enabled"])
	isHidden := toBool(nextPayload["is_hidden"])
	autoMatchEnabled, autoMatchCron, err := normalizeAutoMatchConfig(nextPayload)
	if err != nil {
		JsonError(w, err.Error(), 400)
		return
	}
	nullAlert := toBool(nextPayload["null_alert"])
	nullAlertMode := strings.TrimSpace(toStr(nextPayload["null_alert_mode"]))
	if nullAlertMode == "" {
		nullAlertMode = "repeat"
	}
	nullAlertIntervalHours := 24
	if intVal, ok := nextPayload["null_alert_interval_hours"]; ok && intVal != nil {
		if v := int(toFloat64(intVal)); v > 0 {
			nullAlertIntervalHours = v
		}
	}
	approverIDsRaw, _ := json.Marshal(nextPayload["approver_ids"])
	if approverIDsRaw == nil {
		approverIDsRaw = []byte("[]")
	}
	nullAlertFieldsRaw, _ := json.Marshal(nextPayload["null_alert_fields"])
	if nullAlertFieldsRaw == nil {
		nullAlertFieldsRaw = []byte("[]")
	}
	notifyConfigIDsRaw, _ := json.Marshal(nextPayload["notify_config_ids"])
	if notifyConfigIDsRaw == nil {
		notifyConfigIDsRaw = []byte("[]")
	}
	inheritedFromRaw, _ := json.Marshal(nextPayload["inherited_from"])
	if inheritedFromRaw == nil || string(inheritedFromRaw) == "null" {
		inheritedFromRaw = []byte("[]")
	}

	var fieldsArr []any
	if f, ok := nextPayload["fields"].([]any); ok {
		normalized := make([]any, len(f))
		for i, fi := range f {
			if fm, ok := fi.(map[string]any); ok {
				normalized[i] = normalizeField(fm, i)
			} else {
				normalized[i] = fi
			}
		}
		fieldsArr = ensureSystemFields(normalized)
	} else {
		fieldsArr = []any{}
	}
	fieldsJSON, _ := json.Marshal(fieldsArr)

	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	// 与删除一致：归属校验放应用层，owner 或有跨归属权限的人可以保存。
	// 把 user_id 写进 WHERE 会让管理员改不动别人建的模型，表面上是「归属异常」。
	// 跨归属放行只看权限点（model:update-all，或「资源权限」里对该模型的显式授权），
	// 不再看用户名 username=="admin" 或角色名「管理员」：admin 只是恰好第一个建号的管理员，
	// 用户名不是权限；其它授满 model:* 权限点的角色此前永远改不动 admin 建的模型。
	if existing.UserID != userID && !CanManageOthersResource(ctx, userID, "model", "model:update", PermModelUpdateAll, id, existing.ModelID, modelID) {
		log.Printf("[模型配置] 无权跨归属保存：模型 id=%s 的 user_id=%q，当前登录用户 %q，缺少权限点 %s", id, existing.UserID, userID, PermModelUpdateAll)
		JsonError(w, "只能编辑自己创建的模型：如需编辑他人创建的模型，请在「权限管理」为所属角色勾选「跨归属编辑模型」（model:update-all），或单独授权该模型", 403)
		return
	}

	updated, err := tx.ExecContext(ctx, `
		UPDATE model_settings SET model_id=$1, name=$2, description=$3, category=$4, category_l1=$5, category_l3=$6, fields=$7, approval_enabled=$8, approver_ids=$9, is_hidden=$10, auto_match_enabled=$11, auto_match_cron=$12, null_alert=$13, null_alert_fields=$14, null_alert_mode=$15, null_alert_interval_hours=$16, notify_config_ids=$17, inherited_from=$18, updated_at=NOW()
		WHERE id=$19
	`, modelID, name, description, category, categoryL1, categoryL3, fieldsJSON, approvalEnabled, approverIDsRaw, isHidden, autoMatchEnabled, autoMatchCron, nullAlert, nullAlertFieldsRaw, nullAlertMode, nullAlertIntervalHours, notifyConfigIDsRaw, inheritedFromRaw, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	// id 是主键，不会「命中 0 行」之外的原因；没更新到说明模型已在本次事务里被删。
	if n, _ := updated.RowsAffected(); n == 0 {
		log.Printf("[模型配置] 保存未生效：模型 id=%s 已不存在", id)
		JsonError(w, "模型不存在或已被删除，请刷新后重试", 404)
		return
	}

	// 迁移字段重命名后的历史数据：将实例数据中的旧字段名改为新字段名
	tableName := GetPerInstanceTableNameByModelID(modelID)
	// 实例物理表可能尚未建立（历史模型、迁移导入的模型，或上次建表失败），
	// 先在同一事务内补齐，后续字段迁移/清理才有表可操作
	if err := ensurePerInstanceTableTx(ctx, tx, tableName); err != nil {
		JsonError(w, fmt.Sprintf("创建模型实例表失败：%v", err), 500)
		return
	}
	if err := migrateFieldDataOnRename(ctx, tx, userID, existing.Fields, fieldsArr, tableName); err != nil {
		JsonError(w, fmt.Sprintf("字段重命名数据迁移失败：%v", err), 500)
		return
	}
	// 清理实例数据中不存在的字段（如之前重命名残留的旧键）
	if err := cleanupOrphanedDataFields(ctx, tx, userID, tableName, fieldsArr); err != nil {
		JsonError(w, fmt.Sprintf("清理过期字段数据失败：%v", err), 500)
		return
	}

	// 先提交主更新。反向关系同步/回填只动实例数据和其它模型的反向字段，
	// 属于联动增强：即使超时/锁冲突/数据异常失败，也不能把模型配置本身拖进
	// aborted 事务（否则 Commit 报 pq: could not complete operation in a failed transaction，
	// 批量覆盖导入时表现为“覆盖更新失败”而实际配置未保存）。
	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// 联动逻辑用独立事务，失败仅记录日志，不影响主更新结果。
	linkCtx, linkCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer linkCancel()
	linkTx, err := DB.BeginTx(linkCtx, nil)
	if err != nil {
		log.Printf("[模型配置] 反向关系联动事务开启失败：%v", err)
	} else {
		syncInverseRelations(linkCtx, linkTx, userID, id, fieldsArr)
		if err := backfillInverseDataForModel(linkCtx, linkTx, userID, id, fieldsArr); err != nil {
			log.Printf("[模型配置] 关系字段反向数据回填失败：%v", err)
			_ = linkTx.Rollback()
		} else if err := linkTx.Commit(); err != nil {
			log.Printf("[模型配置] 反向关系联动提交失败：%v", err)
		}
	}

	ensurePerInstanceTableForModel(modelID)
	// 字段增删/重命名后同步表达式索引（含清理已删字段的旧索引），异步执行不阻塞保存响应
	ScheduleModelFieldIndexSync(modelID)

	// 回读用主键 id，不再带 user_id 条件：管理员能改别人的模型，带上 owner 条件会读不到行，
	// 而 Scan 的错误被忽略，于是返回一个全空结构体（前端拿到的是「保存成功但字段全空」）。
	// 复用 getModelSettingByID，避免这里再维护一份列集——此前缺 inherited_from / null_alert_mode
	// 等字段，与列表、详情接口返回的结构对不上。
	ms, err := getModelSettingByID(ctx, id)
	if err != nil {
		log.Printf("[模型配置] 保存后回读失败（id=%s）：%v", id, err)
		JsonOK(w, map[string]any{"success": true, "id": id, "model_id": modelID})
		return
	}
	ms.Fields = ensureFieldsWithSystem(ms.Fields)
	JsonOK(w, ms)
}

// @Summary      删除模型配置
// @Description  删除模型定义及其所有实例数据
// @Tags         模型配置
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Model Setting ID"
// @Success      200  {object}  map[string]bool
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /models/{id} [delete]
func DeleteModelSetting(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	modelSetting, err := getModelSettingByID(ctx, id)
	if err != nil {
		JsonError(w, "模型不存在", 404)
		return
	}
	id = modelSetting.ID

	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	// 引用检查不能按 user_id 过滤：关系字段指向的是模型定义 ID，与归属用户无关。
	// 加了用户过滤就会出现「别人的模型还引用着它，检查却认为无人引用」，
	// 模型被删除后留下指向不存在模型的悬空关系字段。
	rows, err := tx.QueryContext(ctx, `SELECT id, name, fields FROM model_settings WHERE id!=$1 FOR UPDATE`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	// 引用分两种，提示要给不同的解除办法：
	//   - forwardRefs：该模型自己配置的关系字段（在它自己的模型里删字段即可解除）；
	//   - inverseRefs：自动生成的反向字段（只读、由对端托管，要在被删模型里删掉对应正向字段）。
	// 反向字段此前被「!auto_generated」跳过，导致反向一侧只有反向字段时
	// 引用检查认为无人引用：实例删光后模型可以整个删掉，对端那条字段被 cleanupInverseRelations
	// 静默清理。用户看到的就是「C 和 D 明明有关系，C 却删掉了，关系也没了」。
	var forwardRefs, inverseRefs []string
	for rows.Next() {
		var refID, refName string
		var refFields json.RawMessage
		rows.Scan(&refID, &refName, &refFields)
		var fieldsArr []any
		json.Unmarshal(refFields, &fieldsArr)
		for _, f := range fieldsArr {
			fm, ok := f.(map[string]any)
			if !ok || toStr(fm["type"]) != "relation" {
				continue
			}
			rel, ok := fm["relation"].(map[string]any)
			if !ok {
				continue
			}
			// 双键：关系的 model_id 可能存模型定义 uuid，也可能是业务 model_id
			if toStr(rel["model_id"]) != id && toStr(rel["model_id"]) != modelSetting.ModelID {
				continue
			}
			if toBool(rel["auto_generated"]) {
				inverseRefs = append(inverseRefs, refName)
			} else {
				forwardRefs = append(forwardRefs, refName)
			}
			break
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	var instanceCount int
	tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM model_instance_index WHERE user_id=$1 AND model_definition_id=$2`, userID, id).Scan(&instanceCount)

	// 两处拦截都要报出具体对象名，并且按「先清数据、再解关系、最后删模型」的顺序讲清楚，
	// 只说「仍被引用」用户不知道要去解哪个关系字段，只说「请先删除数据」也不知道删完还差一步。
	forwardModels := uniqueNonEmpty(forwardRefs)
	inverseModels := uniqueNonEmpty(inverseRefs)
	if len(forwardModels) > 0 || len(inverseModels) > 0 {
		var parts []string
		if instanceCount > 0 {
			parts = append(parts, fmt.Sprintf("模型「%s」下还有 %d 条模型数据", modelSetting.Name, instanceCount))
		}
		if len(forwardModels) > 0 {
			parts = append(parts, fmt.Sprintf("仍被 %d 个模型通过关系字段引用：%s", len(forwardModels), strings.Join(forwardModels, "、")))
		}
		if len(inverseModels) > 0 {
			parts = append(parts, fmt.Sprintf("仍是 %d 个模型关系字段的关联目标（对方模型里是自动生成的反向字段）：%s", len(inverseModels), strings.Join(inverseModels, "、")))
		}
		msg := strings.Join(parts, "，且") + "。"

		var steps []string
		if instanceCount > 0 {
			steps = append(steps, "删除该模型的全部数据（模型数据管理里可批量删除）")
		}
		if len(forwardModels) > 0 {
			steps = append(steps, fmt.Sprintf("到 %s 里删除指向「%s」的关系字段", strings.Join(forwardModels, "、"), modelSetting.Name))
		}
		if len(inverseModels) > 0 {
			steps = append(steps, fmt.Sprintf("在「%s」的字段里删除与 %s 关联的关系字段（对方的反向字段随之消失）", modelSetting.Name, strings.Join(inverseModels, "、")))
		}
		steps = append(steps, "再删除模型")
		for i := range steps {
			steps[i] = stepNo(i) + " " + steps[i]
		}
		JsonError(w, msg+"请按顺序处理："+strings.Join(steps, "；")+"。", 400)
		return
	}

	if instanceCount > 0 {
		JsonError(w, fmt.Sprintf("模型「%s」下还有 %d 条模型数据，不能直接删除。请先删除该模型的全部数据（模型数据管理里可批量删除），再删除模型。", modelSetting.Name, instanceCount), 400)
		return
	}

	// 归属校验放在应用层，而不是把 user_id 焊进 WHERE：有 model:delete 权限的管理员却删不掉别人建的模型，
	// 报「归属用户与当前登录用户不一致」对管理员毫无意义——他本来就没有「自己的模型」这个概念。
	// 跨归属放行只看权限点（model:delete-all，或对该模型的显式授权），不再看用户名/角色名，
	// 与脚本模块 checkScriptWriteAccess 的口径保持一致：owner 或有跨归属权限的人可以操作。
	// 必须排在所有写操作之前，否则会先改动其它模型的反向字段再被拒。
	if modelSetting.UserID != userID && !CanManageOthersResource(ctx, userID, "model", "model:delete", PermModelDeleteAll, id, modelSetting.ModelID) {
		log.Printf("[模型删除] 无权跨归属删除：模型 id=%s 的 user_id=%q，当前登录用户 %q，缺少权限点 %s", id, modelSetting.UserID, userID, PermModelDeleteAll)
		JsonError(w, "只能删除自己创建的模型：如需删除他人创建的模型，请在「权限管理」为所属角色勾选「跨归属删除模型」（model:delete-all），或单独授权该模型", 403)
		return
	}

	cleanupInverseRelations(ctx, tx, userID, id, modelSetting.ModelID)

	if _, err := tx.ExecContext(ctx, `DELETE FROM model_instance_index WHERE model_definition_id=$1 AND user_id=$2`, id, modelSetting.UserID); err != nil {
		log.Printf("[模型删除] 清理实例索引失败（model=%s）：%v", modelSetting.ModelID, err)
	}

	tableName := GetPerInstanceTableNameByModelID(modelSetting.ModelID)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DROP TABLE IF EXISTS %s`, tableName)); err != nil {
		log.Printf("[模型删除] 删除实例表 %s 失败：%v", tableName, err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM data_validity_rules WHERE model_id=$1 AND user_id=$2`, id, modelSetting.UserID); err != nil {
		log.Printf("[模型删除] 清理校验规则失败（model=%s）：%v", modelSetting.ModelID, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM data_validity_whitelist WHERE model_definition_id=$1`, id); err != nil {
		log.Printf("[模型删除] 清理时效白名单失败（model=%s）：%v", modelSetting.ModelID, err)
	}

	deleted, err := tx.ExecContext(ctx, `DELETE FROM model_settings WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	// 删除语句只按 id 定位，没删到说明这条模型在本次事务里已经不存在。
	// 不能用「提示删除成功、刷新后模型还在」的假成功糊弄用户。
	if n, _ := deleted.RowsAffected(); n == 0 {
		log.Printf("[模型删除] 删除未生效：模型 id=%s 已不存在", id)
		JsonError(w, "模型不存在或已被删除，请刷新后重试", 404)
		return
	}

	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	JsonOK(w, map[string]bool{"success": true})
}
