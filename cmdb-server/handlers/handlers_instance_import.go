package handlers

// 模型数据（实例）批量导入的共享引擎。三个能力都在这里，供单模型导入与多文件导入复用：
//  1. 实例 ID 锚点：Excel 携带「实例ID」列时，新建数据沿用原实例 ID（已存在则更新同一行），
//     使别的模型里指向它的关联值在多文件、分批、跨环境导入后依然能对上。
//  2. 关联延迟解析：多文件一起导入时，关联值指向的目标实例可能还没落库（目标模型的数据在另一个
//     文件里，或两个模型互相引用形成循环）。此时先记下原始值，等本批/本次导入的数据齐备后统一回填。
//  3. 仍未匹配到的关联：数据正常入库、该关联留空，并在结果里给出警告，不再让整行导入失败。

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// multiImportBatchSize 多文件导入每批处理的条数。批内先准备全部数据（收集锚点与待回填关联）
// 再统一落库，批与批按关联依赖顺序提交，使后一批能直接命中前一批已提交的实例。
const multiImportBatchSize = 300

// relationUnmatchedWarn 关联值最终仍未匹配到目标实例时的提示后缀。
const relationUnmatchedWarn = "数据已导入，该关联字段留空；目标模型数据导入后重新导入本文件即可补全关联"

// instanceImportPlan 一次导入过程的共享上下文（单模型导入与多文件导入共用）。
type instanceImportPlan struct {
	// softRelations=true 时关联值匹配不到不判为整行失败，改为延迟回填（多文件导入使用）。
	softRelations bool
	anchors       *importAnchorIndex
	usedIDs       map[string]string // 物理表+"\x00"+实例ID -> 归属的本条数据描述，避免同一批内重复主键
	pendings      []*pendingRelation

	// 已提交批次的锚点快照：事务重试时回退到这里，
	// 避免把失败事务里生成的临时 ID 当成有效目标写进关联字段。
	snapAnchors   map[string]anchorRef
	snapByDisplay map[string]map[string]string
	snapUsedIDs   map[string]string
}

type anchorRef struct {
	table string
	id    string
}

// importAnchorIndex 本次导入内所有实例的可移植锚点：文件原始实例 ID、以及「物理表+主展示值」。
type importAnchorIndex struct {
	bySourceID map[string]anchorRef
	byDisplay  map[string]map[string]string
}

func newImportPlan(softRelations bool) *instanceImportPlan {
	return &instanceImportPlan{
		softRelations: softRelations,
		anchors: &importAnchorIndex{
			bySourceID: make(map[string]anchorRef),
			byDisplay:  make(map[string]map[string]string),
		},
		usedIDs: make(map[string]string),
	}
}

// checkpoint 记录当前锚点状态（每批成功提交后调用）。
func (plan *instanceImportPlan) checkpoint() {
	plan.snapAnchors = make(map[string]anchorRef, len(plan.anchors.bySourceID))
	for k, v := range plan.anchors.bySourceID {
		plan.snapAnchors[k] = v
	}
	plan.snapByDisplay = make(map[string]map[string]string, len(plan.anchors.byDisplay))
	for t, m := range plan.anchors.byDisplay {
		cm := make(map[string]string, len(m))
		for k, v := range m {
			cm[k] = v
		}
		plan.snapByDisplay[t] = cm
	}
	plan.snapUsedIDs = make(map[string]string, len(plan.usedIDs))
	for k, v := range plan.usedIDs {
		plan.snapUsedIDs[k] = v
	}
}

// restore 在事务重试前把上下文回退到最近一次已提交状态。
func (plan *instanceImportPlan) restore() {
	if plan == nil {
		return
	}
	plan.anchors = &importAnchorIndex{
		bySourceID: make(map[string]anchorRef, len(plan.snapAnchors)),
		byDisplay:  make(map[string]map[string]string, len(plan.snapByDisplay)),
	}
	for k, v := range plan.snapAnchors {
		plan.anchors.bySourceID[k] = v
	}
	for t, m := range plan.snapByDisplay {
		cm := make(map[string]string, len(m))
		for k, v := range m {
			cm[k] = v
		}
		plan.anchors.byDisplay[t] = cm
	}
	plan.usedIDs = make(map[string]string, len(plan.snapUsedIDs))
	for k, v := range plan.snapUsedIDs {
		plan.usedIDs[k] = v
	}
	plan.pendings = nil
}

// register 把一条已准备好的实例登记为锚点，并占用它本次落库使用的 ID。
func (plan *instanceImportPlan) register(p *preparedItem, sourceID string) {
	if plan == nil || p == nil || p.model == nil {
		return
	}
	finalID := preparedItemID(p)
	if finalID == "" {
		return
	}
	table := GetPerInstanceTableName(p.model)
	plan.usedIDs[table+"\x00"+finalID] = instanceIdentityLabel(p.fields, p.data)
	if sourceID != "" {
		plan.anchors.bySourceID[sourceID] = anchorRef{table: table, id: finalID}
	}
	if dn := getPrimaryDisplayFieldName(p.fields); dn != "" {
		if v := anchorValueString(p.data[dn]); v != "" {
			m := plan.anchors.byDisplay[table]
			if m == nil {
				m = make(map[string]string)
				plan.anchors.byDisplay[table] = m
			}
			if _, exists := m[v]; !exists {
				m[v] = finalID
			}
		}
	}
}

// lookupAnchor 在本次导入的锚点中查找关联原始值对应的目标实例 ID。
func (plan *instanceImportPlan) lookupAnchor(table, displayField, raw string) (string, bool) {
	if plan == nil || plan.anchors == nil {
		return "", false
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if isValidUUID(raw) {
		if ref, ok := plan.anchors.bySourceID[strings.ToLower(raw)]; ok && ref.table == table {
			return ref.id, true
		}
	}
	if displayField != "" {
		if id, ok := plan.anchors.byDisplay[table][raw]; ok {
			return id, true
		}
	}
	return "", false
}

// claimID 判断新建实例能否沿用文件里的实例 ID：必须是合法 UUID，且该表内、本次导入内都未被占用。
func (plan *instanceImportPlan) claimID(ctx context.Context, tx *sql.Tx, table, sourceID string) bool {
	if plan == nil || sourceID == "" || !isValidUUID(sourceID) {
		return false
	}
	key := table + "\x00" + sourceID
	if _, taken := plan.usedIDs[key]; taken {
		log.Printf("[batch-import] 「实例ID」%s 已被本次导入的另一条数据占用，本条改用新生成 ID", sourceID)
		return false
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE id=$1)`, table), sourceID).Scan(&exists); err == nil && exists {
		return false
	}
	plan.usedIDs[key] = ""
	return true
}

func anchorValueString(v any) string {
	if v == nil {
		return ""
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	if s == "<nil>" {
		return ""
	}
	return s
}

func preparedItemID(p *preparedItem) string {
	if p == nil {
		return ""
	}
	if p.existingID != "" {
		return p.existingID
	}
	return p.id
}

// extractSourceInstanceID 读取「实例ID」列携带的原始实例 ID。
// 兼容接口直传的字段名与导出文件的中文表头；非法值一律忽略。
func extractSourceInstanceID(dataMap map[string]any) string {
	for _, k := range []string{"__instance_id", "instance_id", "实例ID", "实例id"} {
		v, ok := dataMap[k]
		if !ok {
			continue
		}
		s := anchorValueString(v)
		if s == "" {
			continue
		}
		if isValidUUID(s) {
			return strings.ToLower(s)
		}
	}
	return ""
}

// existingIDBySourceID 命中文件里原有的实例（同一环境重复导入时视为更新同一行）。
func existingIDBySourceID(ctx context.Context, tx *sql.Tx, table, sourceID, modelDefID string) string {
	if sourceID == "" || !isValidUUID(sourceID) {
		return ""
	}
	var id string
	if err := tx.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT id FROM %s WHERE id=$1 AND model_definition_id=$2 LIMIT 1`, table), sourceID, modelDefID).Scan(&id); err != nil {
		return ""
	}
	return id
}

// findRelationTargetInDB 在目标模型实例表中按实例 ID 或主展示值查找实例。
func findRelationTargetInDB(ctx context.Context, tx *sql.Tx, table, displayField, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var id string
	if isValidUUID(raw) {
		if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT id FROM %s WHERE id=$1 LIMIT 1`, table), raw).Scan(&id); err == nil {
			return id
		}
		return ""
	}
	if displayField == "" {
		return ""
	}
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT id FROM %s WHERE data->>$1=$2 LIMIT 1`, table), displayField, raw).Scan(&id); err == nil {
		return id
	}
	return ""
}

// deferredOutcome 一轮关联回填的结果。
type deferredOutcome struct {
	// remaining 仍有未匹配槽位的关联项（与 msgs 一一对应）。
	remaining []*pendingRelation
	msgs      []string
	// changed 数据被改写过的实例。
	changed map[*preparedItem]bool
}

// applyDeferredRelations 回填延迟解析的关联值：先查本次导入的锚点索引，lookUpDB=true 时
// 再查一次数据库（目标数据可能已在其它批次或其它文件里落库）。
// 函数只改写内存中的 preparedItem.data，落库由调用方负责：
//   - 批内回填：随后的新增/更新流程会写入；
//   - 收尾回填：调用 writeBackfilledRelations 合并写回已提交的数据。
func applyDeferredRelations(ctx context.Context, tx *sql.Tx, userID string, pendings []*pendingRelation, plan *instanceImportPlan, lookUpDB bool) deferredOutcome {
	out := deferredOutcome{changed: make(map[*preparedItem]bool)}
	if len(pendings) == 0 {
		return out
	}

	for _, pr := range pendings {
		if pr == nil || pr.item == nil {
			continue
		}
		changed := false
		var unmatched []string
		for i := range pr.slots {
			s := &pr.slots[i]
			if s.id != "" {
				continue
			}
			if id, ok := plan.lookupAnchor(pr.targetTable, pr.displayField, s.raw); ok {
				s.id = id
			} else if lookUpDB && tx != nil {
				s.id = findRelationTargetInDB(ctx, tx, pr.targetTable, pr.displayField, s.raw)
			}
			if s.id == "" {
				unmatched = append(unmatched, s.raw)
				continue
			}
			// 一对一独占：目标已被别的数据绑定时不回填，避免制造重复的独占关系
			if pr.exclusive && pr.field != nil && pr.item.model != nil {
				conflict := validateOneToOneConstraints(ctx, tx, userID, []any{pr.field},
					map[string]any{pr.fname: s.id}, preparedItemID(pr.item),
					pr.item.model.ID, pr.item.model.ModelID, pr.item.model.Name)
				if len(conflict) > 0 {
					log.Printf("[batch-import-multi] 关联字段「%s」回填跳过：%s", pr.label, strings.Join(conflict, "；"))
					s.id = ""
					unmatched = append(unmatched, s.raw)
					continue
				}
			}
			changed = true
		}
		if changed {
			writeRelationSlots(pr)
			out.changed[pr.item] = true
		}
		if len(unmatched) > 0 {
			out.remaining = append(out.remaining, pr)
			out.msgs = append(out.msgs, relationUnmatchedWarnMsg(pr.label, unmatched))
		}
	}
	return out
}

func relationUnmatchedWarnMsg(label string, unmatched []string) string {
	// 一行可能带几十个值：只列前 3 个，其余以总数概括，避免提示刷屏
	shown := unmatched
	suffix := ""
	if len(shown) > 3 {
		suffix = fmt.Sprintf(" 等 %d 个值", len(unmatched))
		shown = shown[:3]
	}
	return fmt.Sprintf("关联字段「%s」的值「%s%s」在目标模型中没有匹配到实例：%s", label, strings.Join(shown, "、"), suffix, relationUnmatchedWarn)
}

// writeRelationSlots 按原始顺序把已匹配到的槽位写回实例数据。
func writeRelationSlots(pr *pendingRelation) {
	if pr.item == nil || pr.item.data == nil {
		return
	}
	if pr.isMulti {
		vals := make([]any, 0, len(pr.slots))
		seen := make(map[string]bool, len(pr.slots))
		for _, s := range pr.slots {
			if s.id == "" || seen[s.id] {
				continue
			}
			seen[s.id] = true
			vals = append(vals, s.id)
		}
		pr.item.data[pr.fname] = vals
		return
	}
	if len(pr.slots) > 0 {
		pr.item.data[pr.fname] = pr.slots[0].id
	}
}

// writeBackfilledRelations 把收尾回填的关联值合并写回已提交的实例数据。
// 只覆盖本次回填涉及的关联字段，其余字段以库里的当前值为准，
// 避免用批次里的旧快照覆盖后续批次对同一行的更新。
func writeBackfilledRelations(ctx context.Context, tx *sql.Tx, userID string, changed map[*preparedItem]bool, pendings []*pendingRelation) ([]*modelSyncRecord, error) {
	if len(changed) == 0 {
		return nil, nil
	}
	// 每条数据涉及的回填字段
	fieldsOf := make(map[*preparedItem]map[string]bool, len(changed))
	for _, pr := range pendings {
		if pr == nil || pr.item == nil || !changed[pr.item] {
			continue
		}
		m := fieldsOf[pr.item]
		if m == nil {
			m = make(map[string]bool)
			fieldsOf[pr.item] = m
		}
		m[pr.fname] = true
	}

	items := make([]*preparedItem, 0, len(changed))
	for p := range changed {
		items = append(items, p)
	}
	sort.Slice(items, func(i, j int) bool { return preparedItemID(items[i]) < preparedItemID(items[j]) })

	nowTime := time.Now().Format("2006-01-02 15:04:05")
	records := make([]*modelSyncRecord, 0, len(items))
	for _, p := range items {
		id := preparedItemID(p)
		table := GetPerInstanceTableName(p.model)
		if id == "" || p.model == nil {
			continue
		}
		var currentRaw json.RawMessage
		if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT data FROM %s WHERE id=$1`, table), id).Scan(&currentRaw); err != nil {
			// 数据在导入后被删除等情况：跳过该条回填
			continue
		}
		current := parseInstanceData(currentRaw)
		merged := make(map[string]any, len(current)+len(fieldsOf[p]))
		for k, v := range current {
			merged[k] = v
		}
		for fname := range fieldsOf[p] {
			if v, ok := p.data[fname]; ok {
				merged[fname] = v
			} else {
				delete(merged, fname)
			}
		}
		mergedJSON, err := json.Marshal(merged)
		if err != nil {
			continue
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET data=$1, updated_at=$2 WHERE id=$3`, table), mergedJSON, nowTime, id); err != nil {
			return nil, err
		}
		p.data = merged
		p.dataJSON = mergedJSON
		records = append(records, &modelSyncRecord{ModelID: p.model.ID, Fields: p.fields, ID: id, Data: merged})
	}
	return records, nil
}

// relationDependencyOrder 按「被关联的模型先导入」排序，返回排序后的下标。
// 循环依赖无法排序的部分保持原有相对顺序，由关联延迟回填兜底。
func relationDependencyOrder(models []*ModelSetting) []int {
	n := len(models)
	keyToIdx := make(map[string]int, n*2)
	for i, m := range models {
		if m == nil {
			continue
		}
		if _, ok := keyToIdx[m.ID]; !ok {
			keyToIdx[m.ID] = i
		}
		if m.ModelID != "" {
			if _, ok := keyToIdx[m.ModelID]; !ok {
				keyToIdx[m.ModelID] = i
			}
		}
	}

	// deps[i] = i 关联指向（必须先导入）的模型下标集合
	deps := make(map[int]map[int]bool, n)
	for i, m := range models {
		if m == nil {
			continue
		}
		for _, raw := range parseFields(m.Fields) {
			f, ok := raw.(map[string]any)
			if !ok || toStr(f["type"]) != "relation" {
				continue
			}
			rel, ok := f["relation"].(map[string]any)
			if !ok || toBool(rel["auto_generated"]) {
				continue
			}
			t, ok := keyToIdx[strings.TrimSpace(toStr(rel["model_id"]))]
			if !ok || t == i {
				continue
			}
			if deps[i] == nil {
				deps[i] = make(map[int]bool)
			}
			deps[i][t] = true
		}
	}

	done := make(map[int]bool, n)
	result := make([]int, 0, n)
	for len(result) < n {
		progressed := false
		for i := 0; i < n; i++ {
			if done[i] {
				continue
			}
			ready := true
			for d := range deps[i] {
				if !done[d] {
					ready = false
					break
				}
			}
			if ready {
				done[i] = true
				result = append(result, i)
				progressed = true
			}
		}
		if !progressed {
			break // 剩下的是循环依赖
		}
	}
	for i := 0; i < n; i++ {
		if !done[i] {
			result = append(result, i)
		}
	}
	return result
}

// importGroupResult 多文件导入中单个文件（单个模型）的处理结果。
type importGroupResult struct {
	ModelDefinitionID string `json:"model_definition_id"`
	ModelID           string `json:"model_id"`
	ModelName         string `json:"model_name"`
	Total             int    `json:"total"`
	SuccessCount      int    `json:"successCount"`
	UpdateCount       int    `json:"updateCount"`
	FailCount         int    `json:"failCount"`
	WarnCount         int    `json:"warnCount"`
	PendingApproval   bool   `json:"pending_approval,omitempty"`
}

// importIssue 单条数据的失败原因或关联警告。
// group_index 为文件在本次导入中的序号（从 0 开始），index 为该文件内的数据序号（从 1 开始）。
type importIssue struct {
	GroupIndex int    `json:"group_index"`
	RowIndex   int    `json:"index"`
	GroupName  string `json:"group_name,omitempty"`
	Message    string `json:"message"`
}

type multiImportGroup struct {
	defID  string
	items  []map[string]any
	model  *ModelSetting
	result importGroupResult
}

type multiImportRow struct {
	item     map[string]any
	groupIdx int
	rowIdx   int
	// prepared 本行实际落库的数据（多轮重试/失败时置空），供关联回填结果反查所属文件与行号
	prepared *preparedItem
}

// @Summary      批量导入模型实例（多模型/多文件）
// @Description  一次提交多个模型的数据：按关联依赖排序导入，跨模型与循环依赖的关联字段延迟统一回填，仍未匹配到的关联留空并返回警告
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "Request body: { groups: [{ model_definition_id, items: [{...}, ...] }], update_by_unique: bool }"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/batch-import-multi [post]
func BatchImportModelInstancesMulti(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	username := GetUsername(r)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()

	var body struct {
		Groups []struct {
			ModelDefinitionID string           `json:"model_definition_id"`
			Items             []map[string]any `json:"items"`
		} `json:"groups"`
		UpdateByUnique bool `json:"update_by_unique"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, fmt.Sprintf("JSON 解析失败：%v", err), 400)
		return
	}
	if len(body.Groups) == 0 {
		JsonError(w, "导入数据不能为空", 400)
		return
	}

	groups := make([]*multiImportGroup, 0, len(body.Groups))
	for gi, g := range body.Groups {
		defID := strings.TrimSpace(g.ModelDefinitionID)
		if defID == "" {
			JsonError(w, fmt.Sprintf("第 %d 个文件缺少模型定义", gi+1), 400)
			return
		}
		model, err := getModelSettingByID(ctx, defID)
		if err != nil || model == nil {
			JsonError(w, fmt.Sprintf("第 %d 个文件对应的模型不存在（%s）", gi+1, defID), 400)
			return
		}
		groups = append(groups, &multiImportGroup{
			defID: defID,
			items: g.Items,
			model: model,
			result: importGroupResult{
				ModelDefinitionID: model.ID,
				ModelID:           model.ModelID,
				ModelName:         model.Name,
				Total:             len(g.Items),
			},
		})
	}

	// 开启审批的模型：数据整体转审批，不参与本次同步导入
	approvalCount := 0
	var importGroups []*multiImportGroup
	for _, g := range groups {
		if !g.model.ApprovalEnabled {
			importGroups = append(importGroups, g)
			continue
		}
		g.result.PendingApproval = true
		var approverIDs []string
		json.Unmarshal(g.model.ApproverIDs, &approverIDs)
		for _, data := range g.items {
			dataJSON, _ := json.Marshal(data)
			approvalID := uuid.New().String()
			if _, insertErr := DB.ExecContext(ctx, `
				INSERT INTO model_instance_approvals (id, user_id, username, model_definition_id, model_id, model_name, data, status)
				VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending')
			`, approvalID, userID, username, g.model.ID, g.model.ModelID, g.model.Name, dataJSON); insertErr != nil {
				g.result.FailCount++
				log.Printf("[batch-import-multi] model=%s 提交审批失败: %v", g.model.ModelID, insertErr)
				continue
			}
			CreateApprovalNotification(ctx, approvalID, g.model.ID, g.model.Name, approverIDs)
			approvalCount++
		}
	}

	totalItems := 0
	for _, g := range groups {
		totalItems += len(g.items)
	}

	if len(importGroups) == 0 {
		JsonOK(w, map[string]any{
			"success":          totalFailOf(groups) == 0,
			"total":            totalItems,
			"pending_approval": approvalCount > 0,
			"approval_count":   approvalCount,
			"groups":           groupResults(groups),
			"message":          fmt.Sprintf("共 %d 条数据已提交审批，等待审批人处理", approvalCount),
		})
		return
	}

	// 按关联依赖排序：被关联的模型先导入，后一批可以直接命中前一批已提交的实例
	modelList := make([]*ModelSetting, 0, len(importGroups))
	for _, g := range importGroups {
		modelList = append(modelList, g.model)
	}
	var rows []*multiImportRow
	for _, oi := range relationDependencyOrder(modelList) {
		g := importGroups[oi]
		gi := indexOfGroup(groups, g)
		for ri, it := range g.items {
			rows = append(rows, &multiImportRow{
				item: map[string]any{
					"model_definition_id": g.defID,
					"data":                it,
				},
				groupIdx: gi,
				rowIdx:   ri + 1,
			})
		}
	}

	plan := newImportPlan(true)
	var carry []*pendingRelation // 跨批次仍未匹配的关联，等所有文件落库后统一回填
	var allErrors []importIssue
	var allWarns []importIssue
	totalSuccess, totalUpdate, totalFail := 0, 0, 0

	for batchStart := 0; batchStart < len(rows); batchStart += multiImportBatchSize {
		batchEnd := batchStart + multiImportBatchSize
		if batchEnd > len(rows) {
			batchEnd = len(rows)
		}
		batch := rows[batchStart:batchEnd]

		var (
			batchSuccess, batchUpdate, batchFail int
			batchErrors                          []importIssue
			batchPendings                        []*pendingRelation
		)

		retryErr := withRetry(3, ctx, func(ctx context.Context) error {
			plan.restore()
			batchSuccess, batchUpdate, batchFail = 0, 0, 0
			batchErrors, batchPendings = nil, nil
			for _, rw := range batch {
				rw.prepared = nil
			}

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
			rawItems := make([]map[string]any, 0, len(batch))
			for _, rw := range batch {
				rawItems = append(rawItems, rw.item)
			}
			if err := cachePrefillModels(ctx, tx, userID, rawItems, cache); err != nil {
				return fmt.Errorf("预加载模型失败: %v", err)
			}
			if body.UpdateByUnique {
				cachePrefillExisting(ctx, tx, userID, rawItems, cache)
			}

			var toInsert, toUpdate []*preparedItem
			for _, rw := range batch {
				p, err := prepareInstanceWithCache(ctx, tx, userID, username, rw.item, cache, plan)
				if err != nil {
					log.Printf("[batch-import-multi] model=%s 第%d条数据处理失败: %v", groups[rw.groupIdx].model.ModelID, rw.rowIdx, err)
					batchErrors = append(batchErrors, importIssue{
						GroupIndex: rw.groupIdx, RowIndex: rw.rowIdx,
						GroupName: groups[rw.groupIdx].result.ModelName, Message: err.Error(),
					})
					batchFail++
					continue
				}
				p.itemIndex = rw.rowIdx
				rw.prepared = p
				if p.existingID != "" {
					toUpdate = append(toUpdate, p)
				} else {
					toInsert = append(toInsert, p)
				}
			}

			// 本批全部数据的锚点已齐备：先回填批内关联（含互相引用的循环依赖）
			outcome := applyDeferredRelations(ctx, tx, userID, plan.pendings, plan, false)
			batchPendings = outcome.remaining

			if len(toInsert) > 0 {
				if conflictErrs := validateBatchExclusiveConflicts(ctx, tx, append(append([]*preparedItem{}, toInsert...), toUpdate...)); len(conflictErrs) > 0 {
					return fmt.Errorf("批量创建存在独占冲突：%s", strings.Join(conflictErrs, "；"))
				}
				// 回填改写过的待插入数据需要重新序列化
				for _, p := range toInsert {
					if outcome.changed[p] {
						p.dataJSON, _ = json.Marshal(p.data)
					}
				}
				if err := batchInsertInstances(ctx, tx, toInsert); err != nil {
					return fmt.Errorf("批量插入实例失败: %v", err)
				}
				if err := batchInsertIndex(ctx, tx, toInsert); err != nil {
					return fmt.Errorf("批量插入索引失败: %v", err)
				}
				syncRecords := make([]*modelSyncRecord, 0, len(toInsert))
				for _, p := range toInsert {
					if err := recordPreparedItemChange(ctx, tx, p, "create", "import"); err != nil {
						return fmt.Errorf("写入变更记录失败: %v", err)
					}
					syncRecords = append(syncRecords, &modelSyncRecord{ModelID: p.model.ID, Fields: p.fields, ID: p.id, Data: p.data})
					if rw := rowOfPrepared(p, batch); rw != nil {
						groups[rw.groupIdx].result.SuccessCount++
					}
				}
				batchSyncInverseRelations(ctx, tx, userID, syncRecords, false)
				batchSuccess += len(toInsert)
			}

			updateRecords := make([]*modelSyncRecord, 0, len(toUpdate))
			for _, p := range toUpdate {
				nowTime := time.Now().Format("2006-01-02 15:04:05")
				if outcome.changed[p] {
					p.dataJSON, _ = json.Marshal(p.data)
				}
				var err error
				if bytes.Equal(p.dataJSON, p.existingJSON) {
					_, err = tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET updated_at=$1 WHERE id=$2`, GetPerInstanceTableName(p.model)), nowTime, p.existingID)
				} else {
					_, err = tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET data=$1, updated_at=$2 WHERE id=$3`, GetPerInstanceTableName(p.model)), p.dataJSON, nowTime, p.existingID)
				}
				if err != nil {
					rw := rowOfPrepared(p, batch)
					log.Printf("[batch-import-multi] model=%s 第%d条记录更新失败(instance=%s): %v", p.model.ModelID, p.itemIndex, p.existingID, err)
					groupName := ""
					groupIndex := -1
					if rw != nil {
						groupName = groups[rw.groupIdx].result.ModelName
						groupIndex = rw.groupIdx
					}
					batchErrors = append(batchErrors, importIssue{
						GroupIndex: groupIndex, RowIndex: p.itemIndex,
						GroupName: groupName, Message: fmt.Sprintf("更新失败(实例 %s): %v", p.existingID, err),
					})
					batchFail++
					continue
				}
				if !bytes.Equal(p.dataJSON, p.existingJSON) {
					if err := recordPreparedItemChange(ctx, tx, p, "update", "import"); err != nil {
						return fmt.Errorf("写入变更记录失败: %v", err)
					}
				}
				updateRecords = append(updateRecords, &modelSyncRecord{ModelID: p.model.ID, Fields: p.fields, ID: p.existingID, Data: p.data})
				if rw := rowOfPrepared(p, batch); rw != nil {
					groups[rw.groupIdx].result.UpdateCount++
				}
				batchUpdate++
			}
			batchSyncInverseRelations(ctx, tx, userID, updateRecords, false)

			if err := tx.Commit(); err != nil {
				return err
			}
			plan.checkpoint()
			return nil
		})

		if retryErr != nil {
			log.Printf("[batch-import-multi] 第%d-%d条整批处理失败: %v", batchStart+1, batchEnd, retryErr)
			batchSuccess, batchUpdate, batchFail = 0, 0, len(batch)
			batchErrors, batchPendings = nil, nil
			for _, rw := range batch {
				rw.prepared = nil
				batchErrors = append(batchErrors, importIssue{
					GroupIndex: rw.groupIdx, RowIndex: rw.rowIdx,
					GroupName: groups[rw.groupIdx].result.ModelName, Message: fmt.Sprintf("处理失败: %v", retryErr),
				})
			}
		}

		allErrors = append(allErrors, batchErrors...)
		carry = append(carry, batchPendings...)
		totalSuccess += batchSuccess
		totalUpdate += batchUpdate
		totalFail += batchFail
	}

	// 收尾：所有文件都已落库，用全量数据再回填一次仍未匹配的关联（跨文件引用与循环依赖在这里补齐）
	if len(carry) > 0 {
		finalPendings := carry
		if err := withRetry(3, ctx, func(ctx context.Context) error {
			tx, err := DB.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()

			outcome := applyDeferredRelations(ctx, tx, userID, finalPendings, plan, true)
			records, err := writeBackfilledRelations(ctx, tx, userID, outcome.changed, finalPendings)
			if err != nil {
				return err
			}
			batchSyncInverseRelations(ctx, tx, userID, records, false)
			if err := tx.Commit(); err != nil {
				return err
			}
			for i, pr := range outcome.remaining {
				rw := rowOfPrepared(pr.item, rows)
				if rw == nil {
					continue
				}
				allWarns = append(allWarns, importIssue{
					GroupIndex: rw.groupIdx, RowIndex: rw.rowIdx,
					GroupName: groups[rw.groupIdx].result.ModelName,
					Message:   outcome.msgs[i],
				})
			}
			return nil
		}); err != nil {
			log.Printf("[batch-import-multi] 关联回填收尾失败: %v", err)
		}
	}

	// 汇总每个模型的结果
	for gi, gr := range groups {
		for _, e := range allErrors {
			if e.GroupIndex == gi {
				gr.result.FailCount++
			}
		}
		for _, wn := range allWarns {
			if wn.GroupIndex == gi {
				gr.result.WarnCount++
			}
		}
	}

	resp := map[string]any{
		"success":      totalFail == 0,
		"total":        totalItems,
		"successCount": totalSuccess,
		"updateCount":  totalUpdate,
		"failCount":    totalFail,
		"warnCount":    len(allWarns),
		"errors":       allErrors,
		"warnings":     allWarns,
		"groups":       groupResults(groups),
	}
	if approvalCount > 0 {
		resp["pending_approval"] = true
		resp["approval_count"] = approvalCount
	}

	errsJSON, _ := json.Marshal(allErrors)
	if totalFail > 0 || len(allWarns) > 0 {
		detail := string(errsJSON)
		if len(detail) > 2000 {
			detail = detail[:2000] + "...(截断)"
		}
		log.Printf("[batch-import-multi] 用户=%s 导入完成: 文件数=%d 总数=%d 成功=%d 更新=%d 失败=%d 关联警告=%d 错误详情=%s",
			username, len(groups), len(rows), totalSuccess, totalUpdate, totalFail, len(allWarns), detail)
	} else {
		log.Printf("[batch-import-multi] 用户=%s 导入完成: 文件数=%d 总数=%d 成功=%d 更新=%d 失败=0",
			username, len(groups), len(rows), totalSuccess, totalUpdate)
	}
	JsonOK(w, resp)
}

// groupIndexOfPrepared 在批次（或全部行）里找到某条已准备数据对应的行。
func rowOfPrepared(p *preparedItem, rows []*multiImportRow) *multiImportRow {
	if p == nil {
		return nil
	}
	for _, rw := range rows {
		if rw.prepared == p {
			return rw
		}
	}
	return nil
}

func indexOfGroup(groups []*multiImportGroup, g *multiImportGroup) int {
	for i, item := range groups {
		if item == g {
			return i
		}
	}
	return 0
}

func groupResults(groups []*multiImportGroup) []importGroupResult {
	result := make([]importGroupResult, 0, len(groups))
	for _, g := range groups {
		result = append(result, g.result)
	}
	return result
}

func totalFailOf(groups []*multiImportGroup) int {
	var n int
	for _, g := range groups {
		n += g.result.FailCount
	}
	return n
}
