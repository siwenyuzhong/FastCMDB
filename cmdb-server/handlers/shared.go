package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var DB *sql.DB
var PythonPath string
var Python2Path string

// ConfiguredPythonPath 返回配置文件 PYTHON_PATH 指定的 Python 解释器，
// 服务端本地所有执行 python 脚本的位置（工具执行、调试、编排、巡检、监控脚本）
// 都应统一走这里，保证调试与正式执行环境一致。
// 未配置时回退 python3；支持 ~/ 前缀展开为用户主目录（与巡检模块行为一致）。
func ConfiguredPythonPath() string {
	p := strings.TrimSpace(PythonPath)
	if p == "" {
		return "python3"
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	return p
}

// 执行超时统一由 internal/execfg（配置文件 EXEC_TIMEOUT 段）提供，
// 原先这里的 ScriptTimeout 全局变量已删除，避免两处来源不一致。

type AIModelConfig struct {
	BaseURL     string  `yaml:"base_url"`
	APIKey      string  `yaml:"api_key"`
	Model       string  `yaml:"model"`
	Temperature float64 `yaml:"temperature"`
	MaxTokens   int     `yaml:"max_tokens"`
}

var AIModel AIModelConfig
var TimezoneOffset = "Asia/Shanghai"
var shanghaiLoc = time.FixedZone("CST", 8*3600)

var SUPPORTED_FIELD_TYPES = []string{"string", "number", "boolean", "date", "datetime", "text", "json", "relation", "struct", "enum", "float", "array", "password", "ip", "file"}
var SUPPORTED_RELATION_TYPES = []string{"oneToOne", "oneToMany", "manyToOne", "manyToMany"}

// normalizeRelationType 把关系类型归一化为驼峰标准值，兼容历史数据里的下划线写法。
// 所有对外存储的关系类型都应先经过此函数，避免 oneToOne / one_to_one 两套命名混用。
func normalizeRelationType(relType string) string {
	switch strings.TrimSpace(relType) {
	case "oneToOne", "one_to_one":
		return "oneToOne"
	case "oneToMany", "one_to_many":
		return "oneToMany"
	case "manyToOne", "many_to_one":
		return "manyToOne"
	case "manyToMany", "many_to_many":
		return "manyToMany"
	}
	return strings.TrimSpace(relType)
}

// isExclusiveRelation 判断关系类型是否要求「目标独占」。
// oneToOne（一对一）与 oneToMany（一对多）的目标 B 都只能被一条源记录绑定：
//   - 一对一：A 单值，B 单值；
//   - 一对多：A 多值（一个 A 关联多个 B），但每个 B 只能归属一个 A。
//
// manyToOne（多对一）与 manyToMany（多对多）允许多个源共享同一目标。
func isExclusiveRelation(relType string) bool {
	nt := normalizeRelationType(relType)
	return nt == "oneToOne" || nt == "oneToMany"
}

// fkSideOwner 描述关系中外键字段应该放在哪一方：
//   - "single": 一对一（任一方均可，外键字段名可指向当前字段自身）
//   - "many":   一对多 - 当前是「一」方，外键要放在对端「多」方
//   - "one":    多对一 - 当前是「多」方，外键要放在当前自身
//   - "none":   多对多，不需要强制外键
func fkSideOwner(relType string) string {
	switch normalizeRelationType(relType) {
	case "oneToOne":
		return "single"
	case "oneToMany":
		return "many"
	case "manyToOne":
		return "one"
	case "manyToMany":
		return "none"
	default:
		return "single"
	}
}

// foreignKeyOwner 返回占用给定外键列的已有字段名（无占用时返回空串）。
//
// foreign_key 只是关系配置里的逻辑列名，并不会落成模型字段，运行时读写
// 关联值一律走 data[字段名]，所以不能要求它对应真实字段（未填写时后端与
// 前端都会自动补成「字段名_id」）。真正需要约束的是不得让同一侧的两个
// 关系字段占用同一列——否则两个关系会静默共享同一个外键语义。
//
// relType 决定外键是否受此约束：多对多不强制外键（"none"），直接跳过。
func foreignKeyOwner(relType, fk string, taken map[string]string) (string, bool) {
	fk = strings.TrimSpace(fk)
	if fk == "" || fkSideOwner(relType) == "none" {
		return "", false
	}
	prev, dup := taken[fk]
	return prev, dup
}

type SystemField struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Label        string `json:"label"`
	Type         string `json:"type"`
	Required     bool   `json:"required"`
	Unique       bool   `json:"unique"`
	DefaultValue any    `json:"default_value"`
	Description  string `json:"description"`
	Relation     any    `json:"relation"`
}

var SYSTEM_FIELDS = []SystemField{{ID: "system-status", Name: "status", Label: "数据状态", Type: "boolean", Required: true, Unique: false, DefaultValue: true, Description: "系统字段，默认有效", Relation: nil},
	{ID: "system-createTime", Name: "createTime", Label: "创建时间", Type: "datetime", Required: false, Unique: false, DefaultValue: "", Description: "系统字段，创建时自动写入", Relation: nil},
	{ID: "system-creator", Name: "creator", Label: "创建人", Type: "string", Required: false, Unique: false, DefaultValue: "", Description: "系统字段，创建时自动写入当前登录用户", Relation: nil},
	{ID: "system-maintainer", Name: "maintainer", Label: "维护人", Type: "string", Required: false, Unique: false, DefaultValue: "", Description: "系统字段，创建时记录创建人，修改数据时自动更新为当前用户", Relation: nil},
	{ID: "system-updated_at", Name: "updated_at", Label: "更新时间", Type: "datetime", Required: false, Unique: false, DefaultValue: "", Description: "系统字段，数据变更时自动更新", Relation: nil},
}

func IsSystemField(name string) bool {
	for _, f := range SYSTEM_FIELDS {
		if f.Name == strings.TrimSpace(name) {
			return true
		}
	}
	return false
}

type ModelSetting struct {
	ID                     string          `json:"id"`
	UserID                 string          `json:"user_id"`
	Username               string          `json:"username"`
	ModelID                string          `json:"model_id"`
	Name                   string          `json:"name"`
	Description            string          `json:"description"`
	Category               string          `json:"category"`
	CategoryL1             string          `json:"category_l1"`
	CategoryL3             string          `json:"category_l3"`
	Fields                 json.RawMessage `json:"fields" swaggerignore:"true"`
	ApprovalEnabled        bool            `json:"approval_enabled"`
	ApproverIDs            json.RawMessage `json:"approver_ids" swaggerignore:"true"`
	IsHidden               bool            `json:"is_hidden"`
	AutoMatchEnabled       bool            `json:"auto_match_enabled"`
	AutoMatchCron          string          `json:"auto_match_cron"`
	AutoMatchLastRunAt     *string         `json:"auto_match_last_run_at"`
	AutoMatchLastStatus    string          `json:"auto_match_last_status"`
	AutoMatchLastError     string          `json:"auto_match_last_error"`
	NullAlert              bool            `json:"null_alert"`
	NullAlertFields        json.RawMessage `json:"null_alert_fields" swaggerignore:"true"`
	NullAlertMode          string          `json:"null_alert_mode"`
	NullAlertIntervalHours int             `json:"null_alert_interval_hours"`
	NullAlertLastSentAt    *string         `json:"null_alert_last_sent_at"`
	NotifyConfigIDs        json.RawMessage `json:"notify_config_ids" swaggerignore:"true"`
	InheritedFrom          json.RawMessage `json:"inherited_from,omitempty" swaggerignore:"true"`
	CreatedAt              string          `json:"created_at"`
	UpdatedAt              string          `json:"updated_at"`
}

type ModelInstance struct {
	ID                string `json:"id"`
	UserID            string `json:"user_id"`
	Username          string `json:"username"`
	ModelDefinitionID string `json:"model_definition_id"`
	// 可读性伴生字段：外部脚本/报表拿到 uuid 无法直接使用，这里一并给出模型的英文标识与显示名。
	// uuid 字段本身保持不变——前端的筛选、编辑、批量操作都依赖 model_definition_id。
	ModelID          string          `json:"model_id"`   // 模型英文标识（实例物理表名前缀），如 IPAddress
	ModelName        string          `json:"model_name"` // 模型显示名，如 IP地址
	Data             json.RawMessage `json:"data" swaggerignore:"true"`
	CreatedAt        string          `json:"created_at"`
	UpdatedAt        string          `json:"updated_at"`
	HasFieldAlerts   bool            `json:"has_field_alerts"`
	FieldAlertFields []string        `json:"field_alert_fields"`
}

type RelationOptionsResponse struct {
	Model            *RelationModel `json:"model"`
	DisplayFieldName string         `json:"display_field_name"`
	PrimaryFieldName string         `json:"primary_field_name"`
	Options          []OptionItem   `json:"options"`
}

type RelationModel struct {
	ID          string `json:"id"`
	ModelID     string `json:"model_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type OptionItem struct {
	Value        string          `json:"value"`
	Label        string          `json:"label"`
	InstanceID   string          `json:"instance_id"`
	Data         json.RawMessage `json:"data" swaggerignore:"true"`
	Bound        bool            `json:"bound"`
	BoundOwnerID string          `json:"bound_owner_id"`
}

type PaginatedResponse struct {
	Items   any `json:"items"`
	Total   int `json:"total"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
	Pages   int `json:"pages"`
}

func GetUserID(r *http.Request) string {
	return r.Header.Get("X-User-ID")
}

func GetUsername(r *http.Request) string {
	return r.Header.Get("X-Username")
}

// 分页上限：默认页面 20 条，单页最多 1000 条。
// 需要一次取全量的接口（下拉选项、看板统计等）显式传 UnlimitedPerPage，
// 由调用方自行承担大结果集的开销，避免任意请求都能拉走十万级数据。
const (
	DefaultPerPage   = 20
	MaxPerPage       = 1000
	UnlimitedPerPage = 100000
)

func ParsePagination(r *http.Request) (page, perPage int) {
	page = 1
	perPage = DefaultPerPage
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	// 超过上限时钳到 MaxPerPage，而不是退回默认值：
	// 调用方传 per_page=5000 是想一次取全量，退回 20 会让"分页取全量"的循环只拿到首页数据。
	if pp, err := strconv.Atoi(r.URL.Query().Get("per_page")); err == nil && pp > 0 {
		if pp > MaxPerPage {
			pp = MaxPerPage
		}
		perPage = pp
	}
	return
}

// ParsePaginationUnlimited 供确实需要全量返回的接口使用，上限为 UnlimitedPerPage。
func ParsePaginationUnlimited(r *http.Request) (page, perPage int) {
	page, perPage = ParsePagination(r)
	if pp, err := strconv.Atoi(r.URL.Query().Get("per_page")); err == nil && pp > MaxPerPage && pp <= UnlimitedPerPage {
		perPage = pp
	}
	return
}

func JsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func JsonOK(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	json.NewEncoder(w).Encode(data)
}

func JsonPaginated(w http.ResponseWriter, items any, total, page, perPage int) {
	pages := total / perPage
	if total%perPage > 0 {
		pages++
	}
	JsonOK(w, PaginatedResponse{
		Items:   items,
		Total:   total,
		Page:    page,
		PerPage: perPage,
		Pages:   pages,
	})
}

func isRetryable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "bad connection") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "deadlock detected") ||
		strings.Contains(msg, "could not serialize access") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "out of shared memory") ||
		strings.Contains(msg, "53200") ||
		strings.Contains(msg, "transaction has already been committed or rolled back") ||
		strings.Contains(msg, "ErrTxDone")
}

func withRetry(maxAttempts int, ctx context.Context, fn func(context.Context) error) error {
	var lastErr error
	for i := 0; i < maxAttempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}

			backoff := time.Duration(200*i) * time.Millisecond
			if backoff > 3*time.Second {
				backoff = 3 * time.Second
			}
			time.Sleep(backoff)

			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}

			pingCtx, pingCancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := DB.PingContext(pingCtx)
			pingCancel()
			if err != nil {
				lastErr = fmt.Errorf("connection health check failed before retry: %w", err)
				continue
			}
		}
		lastErr = fn(ctx)
		if lastErr == nil {
			return nil
		}
		if !isRetryable(lastErr) {
			return lastErr
		}
	}
	return lastErr
}

func IsAutoGeneratedRel(fm map[string]any) bool {
	rel, ok := fm["relation"].(map[string]any)
	if !ok {
		return false
	}
	return toBool(rel["auto_generated"])
}

func GetPerInstanceTableName(ms *ModelSetting) string {
	return quoteIdent(ms.ModelID + "_instances")
}

func GetPerInstanceTableNameByModelID(modelID string) string {
	return quoteIdent(modelID + "_instances")
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func perInstanceExists(ctx context.Context, tableName string) (bool, error) {
	var exists bool
	err := DB.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_name = $1 AND table_schema = 'public'
		)
	`, strings.Trim(tableName, `"`)).Scan(&exists)
	return exists, err
}

// perInstanceTableExists 在调用方给出的执行器（DB 或事务）上检查实例物理表是否存在，
// 与事务内的建表/回滚状态一致，可避免 information_schema 的快照延迟。
func perInstanceTableExists(ctx context.Context, db queryExecer, tableName string) (bool, error) {
	var regclass sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT to_regclass($1)::text`, tableName).Scan(&regclass); err != nil {
		return false, err
	}
	return regclass.Valid, nil
}

func ensurePerInstanceTable(ctx context.Context, tableName string) error {
	return ensurePerInstanceTableExecer(ctx, DB, tableName)
}

func ensurePerInstanceTableTx(ctx context.Context, tx *sql.Tx, tableName string) error {
	return ensurePerInstanceTableExecer(ctx, tx, tableName)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type queryExecer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func ensurePerInstanceTableExecer(ctx context.Context, db execer, tableName string) error {
	_, err := db.ExecContext(ctx, fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			model_definition_id TEXT NOT NULL,
			data JSONB DEFAULT '{}',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`, tableName))
	if err != nil {
		return fmt.Errorf("创建实例表失败：%w", err)
	}
	// 列表页固定按 (created_at DESC, id DESC) 倒序翻页，旧表只有 id 主键，大表每次翻页都是
	// Seq Scan + Sort。随建表补排序索引（IF NOT EXISTS 幂等，存量表在启动回填时同样补齐）。
	if err := ensureInstanceSortIndex(ctx, db, tableName); err != nil {
		log.Printf("[instance-index] 补排序索引失败 %s: %v", tableName, err)
	}
	return nil
}
