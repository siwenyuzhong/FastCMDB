package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type ApprovalRecord struct {
	ID                string          `json:"id"`
	UserID            string          `json:"user_id"`
	Username          string          `json:"username"`
	ModelDefinitionID string          `json:"model_definition_id"`
	ModelID           string          `json:"model_id"`
	ModelName         string          `json:"model_name"`
	Data              json.RawMessage `json:"data" swaggerignore:"true"`
	FieldAlerts       json.RawMessage `json:"field_alerts" swaggerignore:"true"`
	Status            string          `json:"status"`
	ReviewedBy        string          `json:"reviewed_by"`
	ReviewedAt        *string         `json:"reviewed_at"`
	CreatedAt         string          `json:"created_at"`
	UpdatedAt         string          `json:"updated_at"`
}

type UserNotification struct {
	ID               string `json:"id"`
	UserID           string `json:"user_id"`
	Type             string `json:"type"`
	Title            string `json:"title"`
	Content          string `json:"content"`
	ReferenceID      string `json:"reference_id"`
	ReferenceType    string `json:"reference_type"`
	ReferenceModelID string `json:"reference_model_id"`
	IsRead           bool   `json:"is_read"`
	CreatedAt        string `json:"created_at"`
}

// @Summary      获取审批列表
// @Description  分页获取当前用户的模型审批记录
// @Tags         审批管理
// @Produce      json
// @Param        model_definition_id  query  string  false  "模型定义ID过滤"
// @Param        status               query  string  false  "审批状态过滤 (pending/approved/rejected)"
// @Success      200                  {object}  PaginatedResponse
// @Failure      500                  {object}  map[string]string
// @Router       /model-approvals [get]
func ListApprovals(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	page, perPage := ParsePagination(r)
	offset := (page - 1) * perPage

	modelDefID := r.URL.Query().Get("model_definition_id")
	status := r.URL.Query().Get("status")

	where := []string{"1=1"}
	args := []any{}
	argIdx := 1

	// Non-admin users can only see approvals they submitted or are assigned to approve
	isAdmin := IsAdmin(userID)
	if !isAdmin {
		where = append(where, fmt.Sprintf("(ma.user_id=$%d OR ma.id IN (SELECT reference_id FROM user_notifications WHERE user_id=$%d AND type='approval_request'))", argIdx, argIdx+1))
		args = append(args, userID, userID)
		argIdx += 2
	}

	if modelDefID != "" {
		where = append(where, fmt.Sprintf("ma.model_definition_id=$%d", argIdx))
		args = append(args, modelDefID)
		argIdx++
	}
	if status != "" {
		where = append(where, fmt.Sprintf("ma.status=$%d", argIdx))
		args = append(args, status)
		argIdx++
	}
	search := r.URL.Query().Get("search")
	if search != "" {
		where = append(where, fmt.Sprintf("ma.model_name ILIKE $%d", argIdx))
		args = append(args, "%"+search+"%")
		argIdx++
	}

	whereClause := strings.Join(where, " AND ")

	var total int
	countArgs := make([]any, len(args))
	copy(countArgs, args)
	DB.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM model_instance_approvals ma WHERE %s", whereClause), countArgs...).Scan(&total)

	args = append(args, perPage, offset)
	rows, err := DB.QueryContext(ctx, fmt.Sprintf(`
		SELECT ma.id, ma.user_id, COALESCE(u.username, ''), ma.model_definition_id, ma.model_id, ma.model_name, ma.data, ma.status,
		       ma.reviewed_by, ma.reviewed_at, ma.created_at, ma.updated_at
		FROM model_instance_approvals ma LEFT JOIN users u ON u.id = ma.user_id
		WHERE %s
		ORDER BY ma.created_at DESC, ma.id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIdx, argIdx+1), args...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var result []ApprovalRecord
	for rows.Next() {
		var a ApprovalRecord
		if err := rows.Scan(&a.ID, &a.UserID, &a.Username, &a.ModelDefinitionID, &a.ModelID, &a.ModelName, &a.Data, &a.Status,
			&a.ReviewedBy, &a.ReviewedAt, &a.CreatedAt, &a.UpdatedAt); err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
		result = append(result, a)
	}
	if err := rows.Err(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if result == nil {
		result = []ApprovalRecord{}
	}
	JsonPaginated(w, result, total, page, perPage)
}

// @Summary      获取审批详情
// @Description  根据ID获取审批记录详情
// @Tags         审批管理
// @Produce      json
// @Param        id  path  string  true  "审批记录ID"
// @Success      200  {object}  ApprovalRecord
// @Failure      404  {object}  map[string]string
// @Router       /model-approvals/{id} [get]
func GetApproval(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var a ApprovalRecord
	err := DB.QueryRowContext(ctx, `
		SELECT ma.id, ma.user_id, COALESCE(u.username, ''), ma.model_definition_id, ma.model_id, ma.model_name, ma.data, ma.status,
		       ma.reviewed_by, ma.reviewed_at, ma.created_at, ma.updated_at
		FROM model_instance_approvals ma LEFT JOIN users u ON u.id = ma.user_id WHERE ma.id=$1
	`, id).Scan(&a.ID, &a.UserID, &a.Username, &a.ModelDefinitionID, &a.ModelID, &a.ModelName, &a.Data, &a.Status,
		&a.ReviewedBy, &a.ReviewedAt, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		JsonError(w, "审批记录不存在", 404)
		return
	}
	JsonOK(w, a)
}

// @Summary      更新审批记录
// @Description  编辑待审批的数据，或拒绝（status=rejected）审批记录
// @Tags         审批管理
// @Accept       json
// @Produce      json
// @Param        id    path  string       true  "审批记录ID"
// @Param        body  body  object       true  "data 数据内容，status 可选 rejected"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      404   {object}  map[string]string
// @Failure      403   {object}  map[string]string
// @Router       /model-approvals/{id} [put]
func UpdateApproval(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "请求数据格式错误", 400)
		return
	}

	dataRaw, ok := body["data"]
	if !ok {
		JsonError(w, "数据不能为空", 400)
		return
	}
	dataJSON, _ := json.Marshal(dataRaw)

	status, _ := body["status"].(string)
	reviewedBy := GetUsername(r)

	if status == "rejected" {
		// Load approval record and check approver permission
		var a ApprovalRecord
		err := DB.QueryRowContext(ctx, `SELECT id, model_definition_id, status FROM model_instance_approvals WHERE id=$1`, id).
			Scan(&a.ID, &a.ModelDefinitionID, &a.Status)
		if err != nil {
			JsonError(w, "审批记录不存在", 404)
			return
		}
		if a.Status != "pending" {
			JsonError(w, "该记录已处理", 400)
			return
		}
		model, mErr := getModelSettingByID(ctx, a.ModelDefinitionID)
		if mErr == nil {
			usrID := GetUserID(r)
			if !IsAdmin(usrID) {
				var approverIDs []string
				json.Unmarshal(model.ApproverIDs, &approverIDs)
				allowed := false
				for _, aid := range approverIDs {
					if strings.TrimSpace(aid) == usrID {
						allowed = true
						break
					}
				}
				if !allowed {
					JsonError(w, "您没有审批权限", 403)
					return
				}
			}
		}

		result, err := DB.ExecContext(ctx, `
			UPDATE model_instance_approvals SET status='rejected', reviewed_by=$1, reviewed_at=NOW(), updated_at=NOW() WHERE id=$2 AND status='pending'
		`, reviewedBy, id)
		if err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
		rows, _ := result.RowsAffected()
		if rows == 0 {
			JsonError(w, "审批记录不存在或已处理", 404)
			return
		}
		JsonOK(w, map[string]any{"success": true, "message": "已拒绝"})
		return
	}

	result, err := DB.ExecContext(ctx, `
		UPDATE model_instance_approvals SET data=$1, updated_at=NOW() WHERE id=$2 AND status='pending'
	`, dataJSON, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		JsonError(w, "审批记录不存在或已处理", 404)
		return
	}
	JsonOK(w, map[string]any{"success": true, "message": "更新成功"})
}

// @Summary      审批通过
// @Description  审批通过指定的待审批记录并将数据入库
// @Tags         审批管理
// @Produce      json
// @Param        id  path  string  true  "审批记录ID"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      403  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /model-approvals/{id}/approve [post]
func ApproveInstance(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	username := GetUsername(r)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	// Load approval record
	var a ApprovalRecord
	err := DB.QueryRowContext(ctx, `
		SELECT id, user_id, model_definition_id, model_id, model_name, data, COALESCE(field_alerts, '{}'::jsonb), status
		FROM model_instance_approvals WHERE id=$1
	`, id).Scan(&a.ID, &a.UserID, &a.ModelDefinitionID, &a.ModelID, &a.ModelName, &a.Data, &a.FieldAlerts, &a.Status)
	if err != nil {
		JsonError(w, "审批记录不存在", 404)
		return
	}
	if a.Status != "pending" {
		JsonError(w, "该记录已处理", 400)
		return
	}

	// Load model definition
	model, err := getModelSettingByID(ctx, a.ModelDefinitionID)
	if err != nil {
		JsonError(w, "模型定义不存在", 404)
		return
	}

	// Check approver permission
	userID := GetUserID(r)
	ctx = withCascadeAudit(ctx, cascadeAuditInfo{UserID: userID, Username: username, Source: "relation_cascade"})
	if !IsAdmin(userID) {
		var approverIDs []string
		json.Unmarshal(model.ApproverIDs, &approverIDs)
		allowed := false
		for _, aid := range approverIDs {
			if strings.TrimSpace(aid) == userID {
				allowed = true
				break
			}
		}
		if !allowed {
			JsonError(w, "您没有审批权限", 403)
			return
		}
	}

	fields := parseFields(model.Fields)

	// Parse data
	var dataMap map[string]any
	if err := json.Unmarshal(a.Data, &dataMap); err != nil {
		JsonError(w, "数据格式错误", 400)
		return
	}

	// Normalize data
	normalized, errs := normalizeInstanceData(dataMap, fields, a.Username, true)
	if len(errs) > 0 {
		JsonError(w, fmt.Sprintf("数据校验失败：%s", strings.Join(errs, "；")), 400)
		return
	}

	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer tx.Rollback()

	// 与普通新建/修改一致：校验关联目标存在性与独占约束（一对一/一对多目标独占）
	// 避免审批通过的记录绕过此二重校验直接入库
	if relErrs := resolveRelationValues(ctx, tx, a.UserID, fields, normalized); len(relErrs) > 0 {
		JsonError(w, fmt.Sprintf("数据校验失败：%s", strings.Join(relErrs, "；")), 400)
		return
	}
	if consErrs := validateOneToOneConstraints(ctx, tx, a.UserID, fields, normalized, "", model.ID, model.ModelID, model.Name); len(consErrs) > 0 {
		JsonError(w, fmt.Sprintf("数据校验失败：%s", strings.Join(consErrs, "；")), 400)
		return
	}

	// Ensure per-instance table
	tableName := GetPerInstanceTableName(model)
	if err := ensurePerInstanceTableTx(ctx, tx, tableName); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// Insert instance
	instanceID := uuid.New().String()
	dataJSON, _ := json.Marshal(normalized)

	_, err = tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO %s (id, user_id, model_definition_id, data)
		VALUES ($1, $2, $3, $4)
	`, tableName), instanceID, a.UserID, model.ID, dataJSON)
	if err != nil {
		JsonError(w, fmt.Sprintf("入库失败：%v", err), 500)
		return
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO model_instance_index (id, user_id, model_definition_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (id) DO NOTHING
	`, instanceID, a.UserID, model.ID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// Update approval status
	_, err = tx.ExecContext(ctx, `
		UPDATE model_instance_approvals SET status='approved', reviewed_by=$1, reviewed_at=NOW(), updated_at=NOW() WHERE id=$2
	`, username, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// 字段告警：审批通过入库时创建告警任务
	var fieldAlertsRaw map[string]any
	json.Unmarshal(a.FieldAlerts, &fieldAlertsRaw)
	if len(fieldAlertsRaw) > 0 {
		if err := syncFieldAlertTasksTx(ctx, tx, syncFieldAlertParams{
			UserID:            a.UserID,
			ModelDefinitionID: model.ID,
			ModelID:           model.ModelID,
			ModelName:         model.Name,
			InstanceID:        instanceID,
			InstanceName:      instanceDisplayName(fields, normalized),
			Data:              normalized,
			Fields:            fields,
			Specs:             normalizeFieldAlertSpecs(fieldAlertsRaw),
		}); err != nil {
			JsonError(w, fmt.Sprintf("创建字段告警任务失败：%v", err), 500)
			return
		}
	}

	if err := recordInstanceChange(ctx, tx, instanceChangeParams{
		UserID:       userID,
		Username:     username,
		InstanceID:   instanceID,
		ModelDefID:   model.ID,
		ModelID:      model.ModelID,
		ModelName:    model.Name,
		InstanceName: instanceDisplayName(fields, normalized),
		Action:       "create",
		Fields:       fields,
		NewData:      normalized,
		Source:       "approval",
	}); err != nil {
		JsonError(w, fmt.Sprintf("写入变更记录失败：%v", err), 500)
		return
	}

	if err := tx.Commit(); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	// Create notification for the submitter
	createUserNotification(ctx, a.UserID, "approval_approved", "审批通过",
		fmt.Sprintf("您提交的「%s」数据已通过审批并入库", a.ModelName), id, "approval", a.ModelDefinitionID)

	// Sync inverse relations (best effort)
	syncErr := withRetry(2, ctx, func(ctx2 context.Context) error {
		tx2, err2 := DB.BeginTx(ctx2, nil)
		if err2 != nil {
			return err2
		}
		defer tx2.Rollback()
		sr := &modelSyncRecord{ModelID: model.ID, Fields: fields, ID: instanceID, Data: normalized}
		if err2 := syncInverseRelationsForInstance(ctx2, tx2, a.UserID, sr.ModelID, sr.Fields, sr.ID, sr.Data); err2 != nil {
			return err2
		}
		return tx2.Commit()
	})
	if syncErr != nil {
		// Log but don't fail the approval
		fmt.Printf("WARN: sync inverse relations after approval failed: %v\n", syncErr)
	}

	JsonOK(w, map[string]any{"success": true, "message": "审批通过，数据已入库"})
}

// @Summary      删除审批记录
// @Description  删除待处理的审批记录
// @Tags         审批管理
// @Produce      json
// @Param        id  path  string  true  "审批记录ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Router       /model-approvals/{id} [delete]
func DeleteApproval(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	result, err := DB.ExecContext(ctx, `
		DELETE FROM model_instance_approvals WHERE id=$1 AND status='pending'
	`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		JsonError(w, "审批记录不存在或已处理", 404)
		return
	}

	// Notify the submitter
	var userID string
	DB.QueryRowContext(ctx, `SELECT user_id FROM model_instance_approvals WHERE id=$1`, id).Scan(&userID)
	if userID != "" {
		createUserNotification(ctx, userID, "approval_rejected", "审批拒绝",
			fmt.Sprintf("您提交的数据已被拒绝"), id, "approval", "")
	}

	JsonOK(w, map[string]any{"success": true, "message": "已拒绝"})
}

// @Summary      批量删除审批记录
// @Description  按记录 ID 列表批量删除入库审批记录（不限状态），删除后不可恢复
// @Tags         审批管理
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{\"ids\": [\"...\", \"...\"]}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Security     BearerAuth
// @Router       /model-approvals/batch-delete [post]
func BatchDeleteApprovals(w http.ResponseWriter, r *http.Request) {
	batchDeleteHistoryRecords(w, r, "model_instance_approvals", "请选择要删除的审批记录")
}

// --- User Notifications ---

func createUserNotification(ctx context.Context, userID, notifType, title, content, referenceID, referenceType, referenceModelID string) {
	id := uuid.New().String()
	DB.ExecContext(ctx, `
		INSERT INTO user_notifications (id, user_id, type, title, content, reference_id, reference_type, reference_model_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (id) DO NOTHING
	`, id, userID, notifType, title, content, referenceID, referenceType, referenceModelID)
}

// @Summary      获取用户通知列表
// @Description  获取当前用户待处理的审批通知列表
// @Tags         通知管理
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /user-notifications [get]
func ListUserNotifications(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	rows, err := DB.QueryContext(ctx, `
		SELECT DISTINCT ON (n.reference_id) n.id, n.user_id, n.type, n.title, n.content, n.reference_id, n.reference_type, n.reference_model_id, n.is_read, n.created_at
		FROM user_notifications n
		INNER JOIN model_instance_approvals a ON n.reference_id = a.id AND n.reference_type = 'approval' AND a.status = 'pending'
		WHERE n.user_id=$1
		ORDER BY n.reference_id, n.created_at DESC
		LIMIT 50
	`, userID)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var result []UserNotification
	for rows.Next() {
		var n UserNotification
		if err := rows.Scan(&n.ID, &n.UserID, &n.Type, &n.Title, &n.Content, &n.ReferenceID, &n.ReferenceType, &n.ReferenceModelID, &n.IsRead, &n.CreatedAt); err != nil {
			continue
		}
		result = append(result, n)
	}
	if result == nil {
		result = []UserNotification{}
	}
	JsonOK(w, map[string]any{"items": result})
}

// @Summary      标记通知已读
// @Description  将指定通知标记为已读
// @Tags         通知管理
// @Produce      json
// @Param        id  path  string  true  "通知ID"
// @Success      200  {object}  map[string]any
// @Router       /user-notifications/{id}/read [put]
func MarkNotificationRead(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	userID := GetUserID(r)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	DB.ExecContext(ctx, `UPDATE user_notifications SET is_read=TRUE WHERE id=$1 AND user_id=$2`, id, userID)
	JsonOK(w, map[string]any{"success": true})
}

// @Summary      获取未读通知数量
// @Description  获取当前用户未读通知的数量
// @Tags         通知管理
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /user-notifications/unread-count [get]
func GetUnreadNotificationCount(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var count int
	DB.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM (
			SELECT DISTINCT ON (n.reference_id) n.id
			FROM user_notifications n
			INNER JOIN model_instance_approvals a ON n.reference_id = a.id AND n.reference_type = 'approval' AND a.status = 'pending'
			WHERE n.user_id=$1 AND n.is_read=FALSE
		) sub
	`, userID).Scan(&count)
	JsonOK(w, map[string]any{"count": count})
}

// CreateApprovalNotification is called by handlers_instances.go when creating a pending approval
func CreateApprovalNotification(ctx context.Context, approvalID, modelDefID, modelName string, approverIDs []string) {
	for _, approverID := range approverIDs {
		approverID = strings.TrimSpace(approverID)
		if approverID == "" {
			continue
		}
		createUserNotification(ctx, approverID, "approval_request", "审批请求",
			fmt.Sprintf("有新的「%s」数据等待您审批", modelName), approvalID, "approval", modelDefID)
	}
}
