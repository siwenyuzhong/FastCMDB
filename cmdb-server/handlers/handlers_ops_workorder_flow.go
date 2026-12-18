package handlers

// ─── 运维工单：申请 → 飞书通知 → CMDB 审批 → 自动执行 → 全程留痕 ────────────────
//
// 业务流程（以「禁用防火墙策略路由」为例）：
//  1. 用户在工单页面查询 FortiGate 策略路由列表，选中某条发起「禁用」申请；
//     后端生成工单（status=pending），抓取目标路由快照入库（留痕基线），
//     随后异步向配置管理中设置的飞书审批人发送交互式审批卡片，
//     卡片内按钮跳转 CMDB 平台工单详情页（?order=<id>）。
//  2. 审批人点击链接进入 CMDB，在工单详情里「通过」或「驳回」；
//     通过后工单进入 executing，服务端自动调用 FortiGate API 禁用该策略路由，
//     执行完成回读校验，最终状态落 success / failed。
//  3. 每一步（提交、飞书发送、审批、执行、重试、取消）都写入 ops_workorder_logs，
//     详情页以时间线展示，实现「一切操作皆留痕」。

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const opsFirewallCategoryKey = "firewall-policy-route"

// 工单状态机
const (
	OpsWOStatusPending   = "pending"   // 待审批
	OpsWOStatusApproved  = "approved"  // 已通过（待执行）
	OpsWOStatusExecuting = "executing" // 执行中
	OpsWOStatusSuccess   = "success"   // 执行成功
	OpsWOStatusFailed    = "failed"    // 执行失败（可重试）
	OpsWOStatusRejected  = "rejected"  // 已驳回
	OpsWOStatusCancelled = "cancelled" // 已取消
)

// 操作类型 → FortiGate status 值
var opsWOActionStatus = map[string]string{"disable": "disable", "enable": "enable"}

// OpsWorkorder 工单记录。
type OpsWorkorder struct {
	ID          string          `json:"id"`
	OrderNo     string          `json:"order_no"`
	CategoryKey string          `json:"category_key"`
	Title       string          `json:"title"`
	Action      string          `json:"action"`
	SeqNum      int             `json:"seq_num"`
	Priority    string          `json:"priority"`
	Purpose     string          `json:"purpose"`
	Remark      string          `json:"remark"`
	ApplicantID string          `json:"applicant_id"`
	Applicant   string          `json:"applicant"`
	DeviceID    string          `json:"device_instance_id"`
	DeviceName  string          `json:"device_name"`
	DeviceURL   string          `json:"device_url"`
	PolicySnap  json.RawMessage `json:"policy_snapshot" swaggerignore:"true"`
	Status      string          `json:"status"`
	ReviewBy    string          `json:"reviewed_by"`
	ReviewAt    *string         `json:"reviewed_at"`
	ReviewNote  string          `json:"review_note"`
	ExecResult  string          `json:"execute_result"`
	ExecutedAt  *string         `json:"executed_at"`
	CreatedAt   string          `json:"created_at"`
	UpdatedAt   string          `json:"updated_at"`
}

// OpsWorkorderLog 工单操作留痕记录。
type OpsWorkorderLog struct {
	ID         string `json:"id"`
	Action     string `json:"action"`
	Operator   string `json:"operator"`
	OperatorID string `json:"operator_id"`
	Detail     string `json:"detail"`
	CreatedAt  string `json:"created_at"`
}

const opsWorkorderDDL = `CREATE TABLE IF NOT EXISTS ops_workorders (
	id TEXT PRIMARY KEY,
	order_no TEXT NOT NULL UNIQUE,
	category_key TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	seq_num INTEGER NOT NULL DEFAULT 0,
	priority TEXT NOT NULL DEFAULT '普通',
	purpose TEXT NOT NULL DEFAULT '',
	remark TEXT NOT NULL DEFAULT '',
	applicant_id TEXT NOT NULL DEFAULT '',
	applicant TEXT NOT NULL DEFAULT '',
	device_instance_id TEXT NOT NULL DEFAULT '',
	device_name TEXT NOT NULL DEFAULT '',
	device_url TEXT NOT NULL DEFAULT '',
	policy_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
	status TEXT NOT NULL DEFAULT 'pending',
	reviewed_by TEXT NOT NULL DEFAULT '',
	reviewed_at TIMESTAMPTZ,
	review_note TEXT NOT NULL DEFAULT '',
	execute_result TEXT NOT NULL DEFAULT '',
	executed_at TIMESTAMPTZ,
	created_at TIMESTAMPTZ DEFAULT NOW(),
	updated_at TIMESTAMPTZ DEFAULT NOW()
)`

const opsWorkorderLogDDL = `CREATE TABLE IF NOT EXISTS ops_workorder_logs (
	id TEXT PRIMARY KEY,
	workorder_id TEXT NOT NULL REFERENCES ops_workorders(id) ON DELETE CASCADE,
	action TEXT NOT NULL,
	operator TEXT NOT NULL DEFAULT '',
	operator_id TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	created_at TIMESTAMPTZ DEFAULT NOW()
)`
const opsWorkorderLogIdxDDL = `CREATE INDEX IF NOT EXISTS idx_ops_workorder_logs_wo ON ops_workorder_logs (workorder_id, created_at)`

const opsWorkorderCols = `id, order_no, category_key, title, action, seq_num, priority, purpose, remark,
	applicant_id, applicant, device_instance_id, device_name, device_url, COALESCE(policy_snapshot::text, '{}'), status,
	COALESCE(reviewed_by, ''), COALESCE(to_char(reviewed_at, 'YYYY-MM-DD HH24:MI:SS'), ''), COALESCE(review_note, ''), COALESCE(execute_result, ''), COALESCE(to_char(executed_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
	to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'), to_char(updated_at, 'YYYY-MM-DD HH24:MI:SS')`

// migrateOpsWorkorderDeviceLink 为早期版本创建的 ops_workorders 表补充模型联动列（幂等）。
func migrateOpsWorkorderDeviceLink() {
	DB.Exec(`ALTER TABLE ops_workorders ADD COLUMN IF NOT EXISTS device_instance_id TEXT NOT NULL DEFAULT ''`)
}

func scanOpsWorkorder(scan func(dest ...any) error) (OpsWorkorder, error) {
	var o OpsWorkorder
	var snap string
	err := scan(&o.ID, &o.OrderNo, &o.CategoryKey, &o.Title, &o.Action, &o.SeqNum, &o.Priority,
		&o.Purpose, &o.Remark, &o.ApplicantID, &o.Applicant, &o.DeviceID, &o.DeviceName, &o.DeviceURL, &snap,
		&o.Status, &o.ReviewBy, &o.ReviewAt, &o.ReviewNote, &o.ExecResult, &o.ExecutedAt,
		&o.CreatedAt, &o.UpdatedAt)
	o.PolicySnap = json.RawMessage(snap)
	return o, err
}

// logOpsWorkorder 写一条操作留痕（尽力而为，失败只记服务端日志）。
func logOpsWorkorder(ctx context.Context, workorderID, action, operatorID, operator, detail string) {
	_, err := DB.ExecContext(ctx,
		`INSERT INTO ops_workorder_logs (id, workorder_id, action, operator, operator_id, detail)
		 VALUES ($1,$2,$3,$4,$5,$6)`,
		uuid.New().String(), workorderID, action, operator, operatorID, detail)
	if err != nil {
		log.Printf("[ops-workorder] 写入操作日志失败 workorder=%s action=%s err=%v", workorderID, action, err)
	}
}

func getOpsWorkorder(ctx context.Context, id string) (*OpsWorkorder, error) {
	row := DB.QueryRowContext(ctx,
		fmt.Sprintf("SELECT %s FROM ops_workorders WHERE id=$1", opsWorkorderCols), id)
	o, err := scanOpsWorkorder(row.Scan)
	if err != nil {
		return nil, err
	}
	return &o, nil
}

// isOpsWorkorderApprover 判断当前用户是否可审批：平台管理员（platform:admin 权限点）恒可；
// 配置了 cmdb_approver_usernames 白名单时须命中白名单（白名单为空 = 仅平台管理员）。
// 白名单是按用户名配置的运维口径，属于「显式配置的审批人名单」，与过去写死 username=="admin" 不是一回事。
func isOpsWorkorderApprover(ctx context.Context, userID, username string) bool {
	if IsPlatformAdmin(ctx, userID) {
		return true
	}
	list := GetOpsWorkorderConfig().CmdbApproverList()
	for _, name := range list {
		if strings.EqualFold(name, username) {
			return true
		}
	}
	return false
}

// ─── 工单 API ─────────────────────────────────────────────────────────────────

// CreateOpsWorkorder POST /api/ops-workorders 提交工单申请并触发飞书审批通知。
// @Summary      提交运维工单
// @Description  提交防火墙策略路由操作申请，生成工单并向飞书审批人发送审批卡片
// @Tags         运维工单
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "{category_key, action: disable|enable, seq_num, priority, purpose, remark}"
// @Success      200   {object}  OpsWorkorder
// @Router       /ops-workorders [post]
func CreateOpsWorkorder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CategoryKey string         `json:"category_key"`
		Action      string         `json:"action"`
		SeqNum      int            `json:"seq_num"`
		DeviceID    string         `json:"device_instance_id"`
		Priority    string         `json:"priority"`
		Purpose     string         `json:"purpose"`
		Remark      string         `json:"remark"`
		Policy      map[string]any `json:"policy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "请求数据格式错误", 400)
		return
	}
	categoryKey := strings.TrimSpace(body.CategoryKey)
	if categoryKey == "" {
		categoryKey = opsFirewallCategoryKey
	}
	var catCount int
	if err := DB.QueryRow(`SELECT COUNT(*) FROM ops_workorder_categories WHERE key=$1`, categoryKey).Scan(&catCount); err != nil || catCount == 0 {
		JsonError(w, "工单分类不存在", 404)
		return
	}
	if _, ok := opsWOActionStatus[body.Action]; !ok {
		JsonError(w, "操作类型仅支持 disable（禁用）/ enable（启用）", 400)
		return
	}
	if body.SeqNum <= 0 {
		JsonError(w, "请指定策略路由序号 seq_num", 400)
		return
	}
	if strings.TrimSpace(body.Purpose) == "" {
		JsonError(w, "请填写申请事由", 400)
		return
	}
	priority := "普通"
	if body.Priority == "紧急" {
		priority = "紧急"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	// 设备以模型数据「防火墙」实例为准；解析失败直接拒绝提交（留痕要求目标明确）。
	device, devErr := GetFirewallDevice(ctx, strings.TrimSpace(body.DeviceID))
	if devErr != nil {
		JsonError(w, devErr.Error(), http.StatusBadRequest)
		return
	}

	actionName := "禁用"
	if body.Action == "enable" {
		actionName = "启用"
	}
	deviceName := device.Name
	if deviceName == "" {
		deviceName = "FortiGate 防火墙"
	}

	// 抓取目标策略路由快照（留痕基线）；查询失败不阻塞提交，用前端上送信息兜底。
	snapshot := map[string]any{}
	if client, cerr := NewFortiGateClientFor(device); cerr == nil {
		if p, perr := client.GetPolicy(body.SeqNum); perr == nil && p != nil {
			snapshot = p.Raw
			snapshot["_seq_num"] = p.SeqNum
			snapshot["_status"] = p.Status
			snapshot["_source"] = p.Source
			snapshot["_destination"] = p.Destination
			snapshot["_gateway"] = p.Gateway
			snapshot["_output_device"] = p.OutputDevice
		} else if perr != nil {
			log.Printf("[ops-workorder] 提交时查询策略路由快照失败 seq=%d err=%v", body.SeqNum, perr)
		}
	}
	if len(snapshot) == 0 && body.Policy != nil {
		snapshot = map[string]any{"_source_snapshot": body.Policy, "_snapshot_from": "client"}
	}
	snapJSON, _ := json.Marshal(snapshot)

	// 生成唯一工单号（日期 + 随机尾号，冲突重试）。
	now := time.Now()
	var orderNo string
	for i := 0; i < 5; i++ {
		orderNo = fmt.Sprintf("WO%s-%04d", now.Format("20060102"), rand.Intn(10000))
		var exists int
		DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ops_workorders WHERE order_no=$1`, orderNo).Scan(&exists)
		if exists == 0 {
			break
		}
		orderNo = ""
	}
	if orderNo == "" {
		orderNo = fmt.Sprintf("WO%s-%06d", now.Format("20060102150405"), rand.Intn(1000000))
	}

	id := uuid.New().String()
	title := fmt.Sprintf("%s防火墙策略路由 seq=%d", actionName, body.SeqNum)
	_, err := DB.ExecContext(ctx, `
		INSERT INTO ops_workorders (id, order_no, category_key, title, action, seq_num, priority, purpose, remark,
			applicant_id, applicant, device_instance_id, device_name, device_url, policy_snapshot, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::jsonb,'pending')`,
		id, orderNo, categoryKey, title, body.Action, body.SeqNum, priority,
		strings.TrimSpace(body.Purpose), strings.TrimSpace(body.Remark),
		GetUserID(r), GetUsername(r), device.InstanceID, deviceName, device.BaseURL, string(snapJSON))
	if err != nil {
		JsonError(w, "创建工单失败: "+err.Error(), 500)
		return
	}

	logOpsWorkorder(ctx, id, "created", GetUserID(r), GetUsername(r),
		fmt.Sprintf("提交%s申请：目标策略路由 seq=%d，优先级=%s，事由=%s", actionName, body.SeqNum, priority, strings.TrimSpace(body.Purpose)))

	// 异步发送飞书审批卡片（不阻塞接口返回；发送结果另行留痕）。
	orderForNotify := OpsWorkorder{
		ID: id, OrderNo: orderNo, CategoryKey: categoryKey, Title: title,
		Action: body.Action, SeqNum: body.SeqNum, Priority: priority,
		Purpose: strings.TrimSpace(body.Purpose), Applicant: GetUsername(r),
		ApplicantID: GetUserID(r), DeviceID: device.InstanceID, DeviceName: deviceName, DeviceURL: device.BaseURL,
		PolicySnap: snapJSON, Status: OpsWOStatusPending,
		CreatedAt: now.Format("2006-01-02 15:04:05"),
	}
	go notifyWorkorderPending(context.Background(), orderForNotify)

	JsonOK(w, map[string]any{"success": true, "workorder": orderForNotify,
		"message": "工单已创建，飞书审批通知异步发送中（发送结果可在工单操作日志中查看）"})
}

// ListOpsWorkorders GET /api/ops-workorders 工单列表（管理员/审批人可见全部，普通用户仅自己提交的）。
// @Summary      工单列表
// @Description  分页查询运维工单，支持 category_key / status / search 过滤
// @Tags         运维工单
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /ops-workorders [get]
func ListOpsWorkorders(w http.ResponseWriter, r *http.Request) {
	userID, username := GetUserID(r), GetUsername(r)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	page, perPage := ParsePagination(r)
	offset := (page - 1) * perPage

	where := []string{"1=1"}
	args := []any{}
	idx := 1

	if q := r.URL.Query().Get("category_key"); q != "" {
		where = append(where, fmt.Sprintf("category_key=$%d", idx))
		args = append(args, q)
		idx++
	}
	if q := r.URL.Query().Get("status"); q != "" {
		where = append(where, fmt.Sprintf("status=$%d", idx))
		args = append(args, q)
		idx++
	}
	if q := r.URL.Query().Get("search"); q != "" {
		where = append(where, fmt.Sprintf("(order_no ILIKE $%d OR title ILIKE $%d OR purpose ILIKE $%d)", idx, idx, idx))
		args = append(args, "%"+q+"%")
		idx++
	}
	if !isOpsWorkorderApprover(r.Context(), userID, username) {
		where = append(where, fmt.Sprintf("applicant_id=$%d", idx))
		args = append(args, userID)
		idx++
	}
	whereClause := strings.Join(where, " AND ")

	var total int
	DB.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM ops_workorders WHERE %s", whereClause), args...).Scan(&total)

	listArgs := append(append([]any{}, args...), perPage, offset)
	rows, err := DB.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM ops_workorders WHERE %s
		ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d`, opsWorkorderCols, whereClause, idx, idx+1), listArgs...)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	items := []OpsWorkorder{}
	for rows.Next() {
		o, err := scanOpsWorkorder(rows.Scan)
		if err != nil {
			continue
		}
		items = append(items, o)
	}
	JsonPaginated(w, items, total, page, perPage)
}

// GetOpsWorkorder GET /api/ops-workorders/{id} 工单详情（含操作日志与当前用户可执行动作）。
// @Summary      工单详情
// @Description  返回工单本体、留痕时间线与 can_approve/can_cancel 权限标记
// @Tags         运维工单
// @Produce      json
// @Param        id  path  string  true  "工单ID"
// @Success      200  {object}  map[string]any
// @Router       /ops-workorders/{id} [get]
func GetOpsWorkorder(w http.ResponseWriter, r *http.Request) {
	userID, username := GetUserID(r), GetUsername(r)
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	o, err := getOpsWorkorder(ctx, id)
	if err != nil {
		JsonError(w, "工单不存在", http.StatusNotFound)
		return
	}
	// 普通用户只能查看自己提交的工单（审批人/管理员不受限）。
	if !isOpsWorkorderApprover(r.Context(), userID, username) && o.ApplicantID != userID {
		JsonError(w, "无权查看该工单", http.StatusForbidden)
		return
	}

	logs := []OpsWorkorderLog{}
	rows, err := DB.QueryContext(ctx, `
		SELECT id, action, operator, operator_id, detail,
			to_char(created_at, 'YYYY-MM-DD HH24:MI:SS') AS created_at
		FROM ops_workorder_logs WHERE workorder_id=$1 ORDER BY created_at, id`, id)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var l OpsWorkorderLog
			if err := rows.Scan(&l.ID, &l.Action, &l.Operator, &l.OperatorID, &l.Detail, &l.CreatedAt); err == nil {
				logs = append(logs, l)
			}
		}
	}

	JsonOK(w, map[string]any{
		"workorder":   o,
		"logs":        logs,
		"can_approve": o.Status == OpsWOStatusPending && isOpsWorkorderApprover(r.Context(), userID, username),
		"can_cancel":  o.Status == OpsWOStatusPending && o.ApplicantID == userID,
		"can_retry":   (o.Status == OpsWOStatusFailed || o.Status == OpsWOStatusApproved) && isOpsWorkorderApprover(r.Context(), userID, username),
	})
}

// ReviewOpsWorkorder POST /api/ops-workorders/{id}/review 审批通过 / 驳回。
// @Summary      审批工单
// @Description  body {"decision":"approve"|"reject","comment":"..."}；通过后自动执行防火墙操作
// @Tags         运维工单
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "工单ID"
// @Success      200  {object}  map[string]any
// @Router       /ops-workorders/{id}/review [post]
func ReviewOpsWorkorder(w http.ResponseWriter, r *http.Request) {
	userID, username := GetUserID(r), GetUsername(r)
	if !isOpsWorkorderApprover(r.Context(), userID, username) {
		JsonError(w, "您没有运维工单审批权限（可在配置管理的 OPS_WORKORDER 中设置 cmdb_approver_usernames）", http.StatusForbidden)
		return
	}
	id := mux.Vars(r)["id"]
	var body struct {
		Decision string `json:"decision"`
		Comment  string `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "请求数据格式错误", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	o, err := getOpsWorkorder(ctx, id)
	if err != nil {
		JsonError(w, "工单不存在", http.StatusNotFound)
		return
	}
	if o.Status != OpsWOStatusPending {
		JsonError(w, "该工单已处理，当前状态: "+o.Status, http.StatusBadRequest)
		return
	}

	switch body.Decision {
	case "approve":
		res, err := DB.ExecContext(ctx, `
			UPDATE ops_workorders SET status='approved', reviewed_by=$1, reviewed_at=NOW(), review_note=$2, updated_at=NOW()
			WHERE id=$3 AND status='pending'`, username, strings.TrimSpace(body.Comment), id)
		if err != nil {
			JsonError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			JsonError(w, "工单已被其他人处理", http.StatusBadRequest)
			return
		}
		logOpsWorkorder(ctx, id, "approved", userID, username, "审批通过，等待自动执行防火墙操作。审批意见: "+orDefault(body.Comment, "无"))
		go executeOpsWorkorder(context.Background(), id)
		JsonOK(w, map[string]any{"success": true, "message": "已通过审批，系统正在自动执行防火墙操作，进度请查看工单操作日志"})
	case "reject":
		if strings.TrimSpace(body.Comment) == "" {
			JsonError(w, "驳回时必须填写审批意见", http.StatusBadRequest)
			return
		}
		res, err := DB.ExecContext(ctx, `
			UPDATE ops_workorders SET status='rejected', reviewed_by=$1, reviewed_at=NOW(), review_note=$2, updated_at=NOW()
			WHERE id=$3 AND status='pending'`, username, strings.TrimSpace(body.Comment), id)
		if err != nil {
			JsonError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			JsonError(w, "工单已被其他人处理", http.StatusBadRequest)
			return
		}
		logOpsWorkorder(ctx, id, "rejected", userID, username, "驳回工单。审批意见: "+strings.TrimSpace(body.Comment))
		JsonOK(w, map[string]any{"success": true, "message": "已驳回"})
	default:
		JsonError(w, "decision 仅支持 approve / reject", http.StatusBadRequest)
	}
}

// CancelOpsWorkorder POST /api/ops-workorders/{id}/cancel 申请人撤回待审批工单。
func CancelOpsWorkorder(w http.ResponseWriter, r *http.Request) {
	userID, username := GetUserID(r), GetUsername(r)
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	o, err := getOpsWorkorder(ctx, id)
	if err != nil {
		JsonError(w, "工单不存在", http.StatusNotFound)
		return
	}
	if o.ApplicantID != userID && !IsPlatformAdmin(ctx, userID) {
		JsonError(w, "只有申请人或平台管理员可以撤回工单", http.StatusForbidden)
		return
	}
	res, err := DB.ExecContext(ctx, `
		UPDATE ops_workorders SET status='cancelled', updated_at=NOW() WHERE id=$1 AND status='pending'`, id)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		JsonError(w, "仅待审批工单可撤回", http.StatusBadRequest)
		return
	}
	logOpsWorkorder(ctx, id, "cancelled", userID, username, "申请人撤回工单")
	JsonOK(w, map[string]any{"success": true, "message": "工单已撤回"})
}

// RetryOpsWorkorder POST /api/ops-workorders/{id}/retry 对执行失败/待执行的已审批工单重试。
func RetryOpsWorkorder(w http.ResponseWriter, r *http.Request) {
	userID, username := GetUserID(r), GetUsername(r)
	if !isOpsWorkorderApprover(r.Context(), userID, username) {
		JsonError(w, "您没有运维工单审批权限", http.StatusForbidden)
		return
	}
	id := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	o, err := getOpsWorkorder(ctx, id)
	if err != nil {
		JsonError(w, "工单不存在", http.StatusNotFound)
		return
	}
	if o.Status != OpsWOStatusFailed && o.Status != OpsWOStatusApproved {
		JsonError(w, "仅执行失败或待执行的工单可重试", http.StatusBadRequest)
		return
	}
	res, err := DB.ExecContext(ctx, `
		UPDATE ops_workorders SET status='approved', updated_at=NOW() WHERE id=$1 AND status IN ('failed','approved')`, id)
	if err != nil {
		JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		JsonError(w, "工单状态已变化，请刷新后重试", http.StatusBadRequest)
		return
	}
	logOpsWorkorder(ctx, id, "retried", userID, username, "审批人发起重新执行")
	go executeOpsWorkorder(context.Background(), id)
	JsonOK(w, map[string]any{"success": true, "message": "已重新进入执行队列"})
}

// ─── 自动执行 ─────────────────────────────────────────────────────────────────

// executeOpsWorkorder 审批通过后的异步执行：置 executing → 调 FortiGate 修改状态 →
// 回读校验 → 落 success/failed，全程留痕并推送飞书结果通知。
func executeOpsWorkorder(ctx context.Context, id string) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[ops-workorder] execute panic workorder=%s: %v", id, rec)
			logOpsWorkorder(ctx, id, "execute_failed", "system", "系统", fmt.Sprintf("执行异常: %v", rec))
			DB.ExecContext(ctx, `UPDATE ops_workorders SET status='failed', execute_result=$2, updated_at=NOW() WHERE id=$1 AND status='executing'`, id, fmt.Sprintf("执行异常: %v", rec))
		}
	}()

	res, err := DB.ExecContext(ctx, `
		UPDATE ops_workorders SET status='executing', updated_at=NOW() WHERE id=$1 AND status='approved'`, id)
	if err != nil {
		log.Printf("[ops-workorder] mark executing failed id=%s err=%v", id, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return // 已被处理
	}
	o, err := getOpsWorkorder(ctx, id)
	if err != nil {
		return
	}
	targetStatus := opsWOActionStatus[o.Action]
	logOpsWorkorder(ctx, id, "executing", "system", "系统",
		fmt.Sprintf("开始执行：调用 FortiGate API 将策略路由 seq=%d 置为 %s", o.SeqNum, targetStatus))

	fail := func(reason string) {
		DB.ExecContext(ctx, `
			UPDATE ops_workorders SET status='failed', execute_result=$2, updated_at=NOW() WHERE id=$1`, id, reason)
		logOpsWorkorder(ctx, id, "execute_failed", "system", "系统", "执行失败: "+reason)
		sendWorkorderResultCard(ctx, o, "failed", reason)
	}

	device := resolveWorkorderDevice(ctx, o)
	if device == nil {
		fail(fmt.Sprintf("无法解析目标防火墙设备（实例ID=%s 已不在模型数据中，且未配置兜底 fortigate_token）", o.DeviceID))
		return
	}
	client, err := NewFortiGateClientFor(device)
	if err != nil {
		fail(err.Error())
		return
	}
	if err := client.SetPolicyStatus(o.SeqNum, targetStatus); err != nil {
		fail(fmt.Sprintf("PUT /router/policy/%d 失败: %v", o.SeqNum, err))
		return
	}
	// 回读校验，确保设备状态真正变更。
	p, err := client.GetPolicy(o.SeqNum)
	if err != nil {
		fail("修改指令已下发，但回读校验失败: " + err.Error())
		return
	}
	if p == nil {
		fail(fmt.Sprintf("回读校验失败：策略路由 seq=%d 不存在", o.SeqNum))
		return
	}
	if p.Status != targetStatus {
		fail(fmt.Sprintf("回读校验失败：设备当前状态为 %s，期望 %s", p.Status, targetStatus))
		return
	}

	result := fmt.Sprintf("策略路由 seq=%d 状态已变更为 %s，回读校验通过", o.SeqNum, p.Status)
	DB.ExecContext(ctx, `
		UPDATE ops_workorders SET status='success', execute_result=$2, executed_at=NOW(), updated_at=NOW() WHERE id=$1`, id, result)
	logOpsWorkorder(ctx, id, "execute_success", "system", "系统", result)
	sendWorkorderResultCard(ctx, o, "success", result)
}

// resolveWorkorderDevice 执行时解析工单目标设备：优先按实例 ID 联动最新模型数据
// （Token 轮换即时生效），实例已删除时回退到工单快照地址 + 配置兜底凭据。
func resolveWorkorderDevice(ctx context.Context, o *OpsWorkorder) *FirewallDevice {
	if d, err := GetFirewallDevice(ctx, o.DeviceID); err == nil {
		return d
	}
	cfg := GetOpsWorkorderConfig()
	if o.DeviceURL != "" && cfg.FortiGateToken != "" {
		return &FirewallDevice{
			Name: o.DeviceName, BaseURL: o.DeviceURL, Proxy: cfg.FortiGateProxy,
			token: cfg.FortiGateToken, HasToken: true, Supported: true,
		}
	}
	return nil
}

// ─── 飞书通知 ─────────────────────────────────────────────────────────────────

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return strings.TrimSpace(s)
}

func policyFieldFromSnap(o OpsWorkorder, key, fallback string) string {
	var snap map[string]any
	if json.Unmarshal(o.PolicySnap, &snap) == nil {
		if v, ok := snap[key].(string); ok && v != "" {
			return v
		}
	}
	return fallback
}

func buildWorkorderCard(o OpsWorkorder, url string, isResult bool, resultText string) (string, error) {
	actionName := "禁用"
	if o.Action == "enable" {
		actionName = "启用"
	}
	template, headTitle := "orange", fmt.Sprintf("🧾 运维工单待审批 · %s防火墙策略路由", actionName)
	if isResult {
		if strings.HasPrefix(resultText, "OK") {
			template, headTitle = "green", fmt.Sprintf("✅ 运维工单执行成功 · %s防火墙策略路由", actionName)
		} else {
			template, headTitle = "red", fmt.Sprintf("❌ 运维工单执行失败 · %s防火墙策略路由", actionName)
		}
	}

	elements := []map[string]any{
		{"tag": "div", "fields": []map[string]any{
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**工单号**\n" + o.OrderNo}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**申请人**\n" + o.Applicant}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**优先级**\n" + o.Priority}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**防火墙**\n" + orDefault(o.DeviceName, "-")}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**设备地址**\n" + orDefault(o.DeviceURL, "-")}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**策略路由序号**\n" + strconv.Itoa(o.SeqNum)}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**操作**\n" + actionName}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**源地址**\n" + orDefault(policyFieldFromSnap(o, "_source", ""), "-")}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**目的地址**\n" + orDefault(policyFieldFromSnap(o, "_destination", ""), "-")}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**下一跳网关**\n" + orDefault(policyFieldFromSnap(o, "_gateway", ""), "-")}},
			{"is_short": true, "text": map[string]string{"tag": "lark_md", "content": "**提交时间**\n" + o.CreatedAt}},
		}},
		{"tag": "hr"},
		{"tag": "div", "text": map[string]string{"tag": "lark_md", "content": "**申请事由**\n" + o.Purpose}},
	}
	if isResult {
		elements = append(elements,
			map[string]any{"tag": "hr"},
			map[string]any{"tag": "div", "text": map[string]string{"tag": "lark_md", "content": "**执行结果**\n" + strings.TrimPrefix(resultText, "OK ")}},
		)
	}
	if url != "" {
		elements = append(elements, map[string]any{
			"tag": "action",
			"actions": []map[string]any{{
				"tag":  "button",
				"text": map[string]string{"tag": "plain_text", "content": isResultText(isResult)},
				"url":  url,
				"type": "primary",
			}},
		})
	}
	card := map[string]any{
		"config": map[string]any{"wide_screen_mode": true},
		"header": map[string]any{
			"template": template,
			"title":    map[string]string{"tag": "plain_text", "content": headTitle},
		},
		"elements": elements,
	}
	b, err := json.Marshal(card)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func isResultText(isResult bool) string {
	if isResult {
		return "查看工单详情"
	}
	return "前往 CMDB 审批"
}

// notifyWorkorderPending 向配置的飞书审批人发送「待审批」卡片并逐条留痕。
func notifyWorkorderPending(ctx context.Context, o OpsWorkorder) {
	cfg := GetOpsWorkorderConfig()
	appCfg := getFeishuConfig()
	if appCfg.AppID == "" || appCfg.AppSecret == "" {
		logOpsWorkorder(ctx, o.ID, "feishu_skipped", "system", "系统",
			"未配置飞书应用凭证（FEISHU app_id/app_secret），已跳过审批通知发送")
		return
	}
	receivers := cfg.FeishuApproverList()
	if len(receivers) == 0 {
		logOpsWorkorder(ctx, o.ID, "feishu_skipped", "system", "系统",
			"未配置审批人飞书 ID（OPS_WORKORDER.feishu_approver_ids），已跳过审批通知发送")
		return
	}
	url := cfg.ApprovalURL(o.ID)
	if url == "" {
		logOpsWorkorder(ctx, o.ID, "feishu_warn", "system", "系统",
			"未配置 OPS_WORKORDER.cmdb_base_url，审批卡片将不含跳转链接")
	}

	card, err := buildWorkorderCard(o, url, false, "")
	if err != nil {
		logOpsWorkorder(ctx, o.ID, "feishu_failed", "system", "系统", "构造飞书审批卡片失败: "+err.Error())
		return
	}
	receiveType := cfg.FeishuReceiveTypeOrDefault()
	for _, rid := range receivers {
		if err := sendFeishuCard(receiveType, rid, card); err != nil {
			logOpsWorkorder(ctx, o.ID, "feishu_failed", "system", "系统",
				fmt.Sprintf("发送飞书审批通知失败 receive=%s err=%v", rid, err))
			continue
		}
		logOpsWorkorder(ctx, o.ID, "feishu_sent", "system", "系统",
			fmt.Sprintf("飞书审批通知已发送 receive=%s（%s）", rid, receiveType))
	}
}

// sendWorkorderResultCard 执行完成后向审批人推送结果卡片（尽力而为）。
func sendWorkorderResultCard(ctx context.Context, o *OpsWorkorder, outcome, resultText string) {
	cfg := GetOpsWorkorderConfig()
	appCfg := getFeishuConfig()
	if appCfg.AppID == "" || appCfg.AppSecret == "" || !cfg.FeishuReady() {
		return
	}
	url := cfg.ApprovalURL(o.ID)
	card, err := buildWorkorderCard(*o, url, true, "OK "+resultText)
	if err != nil {
		return
	}
	receiveType := cfg.FeishuReceiveTypeOrDefault()
	for _, rid := range cfg.FeishuApproverList() {
		if err := sendFeishuCard(receiveType, rid, card); err != nil {
			logOpsWorkorder(ctx, o.ID, "feishu_failed", "system", "系统",
				fmt.Sprintf("发送飞书执行结果通知失败 receive=%s err=%v", rid, err))
			continue
		}
		logOpsWorkorder(ctx, o.ID, "feishu_sent", "system", "系统",
			fmt.Sprintf("飞书%s结果通知已发送 receive=%s", map[string]string{"success": "成功", "failed": "失败"}[outcome], rid))
	}
}

// ─── FortiGate 查询 & 通知测试 API ────────────────────────────────────────────

// ListFortiGatePolicies GET /api/fortigate/policies?device=<实例ID> 查询指定防火墙的策略路由。
// @Summary      查询防火墙策略路由
// @Description  按「模型数据-防火墙」实例解析设备连接信息，代理查询 FortiGate 策略路由列表
// @Tags         运维工单
// @Produce      json
// @Param        device  query  string  false  "防火墙模型实例ID（留空取第一台可用设备）"
// @Success      200  {object}  map[string]any
// @Router       /fortigate/policies [get]
func ListFortiGatePolicies(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	device, err := GetFirewallDevice(ctx, r.URL.Query().Get("device"))
	if err != nil {
		JsonError(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	client, err := NewFortiGateClientFor(device)
	if err != nil {
		JsonError(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	seq := 0
	if s := r.URL.Query().Get("seq_num"); s != "" {
		seq, _ = strconv.Atoi(s)
	}
	policies, err := client.ListPolicies(seq)
	if err != nil {
		JsonError(w, "查询防火墙策略路由失败: "+err.Error(), http.StatusBadGateway)
		return
	}
	JsonOK(w, map[string]any{
		"items":       policies,
		"device":      device,
		"device_name": device.Name,
		"device_url":  device.BaseURL,
	})
}

// ListOpsWorkorderDevices GET /api/ops-workorders/devices 防火墙模型设备列表（Token 不外发）。
func ListOpsWorkorderDevices(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	devices, modelName, modelFound := ListFirewallDevices(ctx)
	if devices == nil {
		devices = []FirewallDevice{}
	}
	JsonOK(w, map[string]any{
		"items":            devices,
		"model_name":       modelName,
		"model_found":      modelFound,
		"fallback_devices": !modelFound,
	})
}

// OpsWorkorderConfigStatus GET /api/ops-workorders/config-status 配置自检（哪些环节已就绪）。
func OpsWorkorderConfigStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	cfg := GetOpsWorkorderConfig()
	appCfg := getFeishuConfig()
	devices, modelName, modelFound := ListFirewallDevices(ctx)
	readyCount := 0
	for _, d := range devices {
		if d.Ready {
			readyCount++
		}
	}
	JsonOK(w, map[string]any{
		"fortigate_configured":  readyCount > 0,
		"firewall_model_found":  modelFound,
		"firewall_model_name":   modelName,
		"firewall_devices":      devices,
		"firewall_ready_count":  readyCount,
		"fallback_config_token": cfg.FortiGateToken != "",
		"feishu_app_configured": appCfg.AppID != "" && appCfg.AppSecret != "",
		"feishu_approvers":      cfg.FeishuApproverList(),
		"cmdb_base_url":         cfg.CmdbBaseURL,
		"cmdb_approvers":        cfg.CmdbApproverList(),
		"admin_only_approve":    len(cfg.CmdbApproverList()) == 0,
	})
}

// TestOpsWorkorderFeishu POST /api/ops-workorders/test-feishu 按当前配置发送测试卡片，返回逐接收方结果。
// 便于「预留配置 → 填写 → 立即验证」的测试闭环。
func TestOpsWorkorderFeishu(w http.ResponseWriter, r *http.Request) {
	cfg := GetOpsWorkorderConfig()
	appCfg := getFeishuConfig()
	if appCfg.AppID == "" || appCfg.AppSecret == "" {
		JsonError(w, "请先在「配置管理 → 飞书配置」填写 app_id / app_secret", http.StatusBadRequest)
		return
	}
	receivers := cfg.FeishuApproverList()
	if len(receivers) == 0 {
		JsonError(w, "请先在「配置管理 → 运维工单」填写审批人飞书 ID（feishu_approver_ids）", http.StatusBadRequest)
		return
	}
	demo := OpsWorkorder{
		ID: "test", OrderNo: "WO-TEST-0000", Title: "测试工单", Action: "disable", SeqNum: 999,
		Priority: "普通", Purpose: "这是一条飞书通知链路测试消息，收到即代表工单审批通知配置成功。",
		Applicant: GetUsername(r), DeviceName: "测试设备", DeviceURL: "-",
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	if devices, _, _ := ListFirewallDevices(context.Background()); len(devices) > 0 {
		demo.DeviceName = devices[0].Name
		demo.DeviceURL = devices[0].BaseURL
	}
	url := cfg.ApprovalURL(demo.ID)
	card, err := buildWorkorderCard(demo, url, false, "")
	if err != nil {
		JsonError(w, "构造测试卡片失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	receiveType := cfg.FeishuReceiveTypeOrDefault()
	results := []map[string]any{}
	for _, rid := range receivers {
		results = append(results, feishuSendCardDebug(receiveType, rid, card))
	}
	JsonOK(w, map[string]any{"receive_id_type": receiveType, "results": results})
}

// ─── 路由注册（在 handlers_ops_workorder.go 的 RegisterOpsWorkOrderRoutes 中调用）──

func registerOpsWorkorderFlowRoutes(r *mux.Router) {
	r.HandleFunc("/ops-workorders", WithPermission(ListOpsWorkorders, "ops-workorder:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/ops-workorders", WithPermission(CreateOpsWorkorder, "ops-workorder:create")).Methods("POST", "OPTIONS")
	r.HandleFunc("/ops-workorders/config-status", WithPermission(OpsWorkorderConfigStatus, "ops-workorder:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/ops-workorders/devices", WithPermission(ListOpsWorkorderDevices, "ops-workorder:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/ops-workorders/test-feishu", WithPermission(TestOpsWorkorderFeishu, "ops-workorder:approve")).Methods("POST", "OPTIONS")
	r.HandleFunc("/ops-workorders/{id}", WithPermission(GetOpsWorkorder, "ops-workorder:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/ops-workorders/{id}/review", WithPermission(ReviewOpsWorkorder, "ops-workorder:approve")).Methods("POST", "OPTIONS")
	r.HandleFunc("/ops-workorders/{id}/cancel", WithPermission(CancelOpsWorkorder, "ops-workorder:create")).Methods("POST", "OPTIONS")
	r.HandleFunc("/ops-workorders/{id}/retry", WithPermission(RetryOpsWorkorder, "ops-workorder:approve")).Methods("POST", "OPTIONS")
	r.HandleFunc("/fortigate/policies", WithPermission(ListFortiGatePolicies, "ops-workorder:read")).Methods("GET", "OPTIONS")
}
