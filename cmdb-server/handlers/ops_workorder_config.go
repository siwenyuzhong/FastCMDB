package handlers

// ─── 运维工单运行配置（OPS_WORKORDER，配置管理页面维护、保存即热生效） ──────────
//
// 设计说明：
//   - 飞书开放平台应用凭证（app_id/app_secret）复用 FEISHU 段（与意见反馈同一自建应用），
//     本配置只负责工单专属的「审批人接收方」「CMDB 访问地址」「FortiGate 连接信息」；
//   - 所有键都允许留空：留空时工单仍可正常提交与审批，仅跳过飞书发送并在操作日志中
//     记录「未配置」原因，方便分步接入、逐步填写测试；
//   - 与 FEISHU 等键一样以 config 表为唯一运行时来源，由 main.go 的 applyDynamicConfig 热注入。

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// OpsWorkorderConfig 是 OPS_WORKORDER 配置项的运行时结构。
type OpsWorkorderConfig struct {
	// FeishuReceiveIDType 审批人飞书接收方类型：open_id / user_id / chat_id，默认 open_id。
	FeishuReceiveIDType string
	// FeishuApproverIDs 审批通知接收方 ID，逗号分隔支持多个。
	FeishuApproverIDs string
	// CmdbApproverUsernames 允许在 CMDB 平台执行审批的用户名，逗号分隔；为空时仅管理员可审批。
	CmdbApproverUsernames string
	// CmdbBaseURL CMDB 平台对外访问地址（用于飞书卡片里的跳转链接），如 http://10.x.x.x:8080。
	CmdbBaseURL string
	// FirewallModelID 防火墙模型标识（model_id 或模型ID）；留空自动发现
	// model_id=FIREWALL 或名称含「防火墙」的模型，设备以该模型的实例数据为准。
	FirewallModelID string
	// FortiGateName 设备展示名，出现在工单与飞书卡片中。
	FortiGateName string
	// FortiGateBaseURL FortiGate 管理地址，如 http://10.105.16.209:8777。
	FortiGateBaseURL string
	// FortiGateToken FortiGate API Token（Bearer）。
	FortiGateToken string
	// FortiGateProxy 访问防火墙的 HTTP 代理，如 http://127.0.0.1:7897；留空直连。
	FortiGateProxy string
	// FortiGateTimeout 防火墙 API 超时（秒），<=0 时取默认 15。
	FortiGateTimeout int
}

var (
	opsWOConfigMu sync.RWMutex
	opsWOConfig   OpsWorkorderConfig
)

// SetOpsWorkorderConfig 注入/更新运维工单配置（配置管理页面保存时热调用）。
func SetOpsWorkorderConfig(c OpsWorkorderConfig) {
	opsWOConfigMu.Lock()
	opsWOConfig = c
	opsWOConfigMu.Unlock()
}

// GetOpsWorkorderConfig 读取当前运维工单配置快照。
func GetOpsWorkorderConfig() OpsWorkorderConfig {
	opsWOConfigMu.RLock()
	defer opsWOConfigMu.RUnlock()
	return opsWOConfig
}

// FeishuApproverList 返回去空白后的审批人接收方 ID 列表。
func (c OpsWorkorderConfig) FeishuApproverList() []string {
	return splitCSV(c.FeishuApproverIDs)
}

// CmdbApproverList 返回去空白后的审批人 CMDB 用户名列表。
func (c OpsWorkorderConfig) CmdbApproverList() []string {
	return splitCSV(c.CmdbApproverUsernames)
}

// FeishuReceiveTypeOrDefault 返回接收方类型，缺省 open_id。
func (c OpsWorkorderConfig) FeishuReceiveTypeOrDefault() string {
	if c.FeishuReceiveIDType == "" {
		return "open_id"
	}
	return c.FeishuReceiveIDType
}

// FortiGateReady 判断防火墙连接信息是否完整（至少要有地址与 Token）。
func (c OpsWorkorderConfig) FortiGateReady() bool {
	return c.FortiGateBaseURL != "" && c.FortiGateToken != ""
}

// FeishuReady 判断飞书通知链路是否可用（应用凭证 + 接收方都齐备）。
func (c OpsWorkorderConfig) FeishuReady() bool {
	cfg := getFeishuConfig()
	return cfg.AppID != "" && cfg.AppSecret != "" && len(c.FeishuApproverList()) > 0
}

// ApprovalURL 生成工单审批页跳转链接；未配置 CmdbBaseURL 时返回空串。
// 兼容两种填法：站点根地址（自动拼接页面路径）或已含 /ops-workorder/... 的完整页面地址。
func (c OpsWorkorderConfig) ApprovalURL(workorderID string) string {
	base := strings.TrimSpace(c.CmdbBaseURL)
	if base == "" {
		return ""
	}
	if !strings.Contains(base, "/ops-workorder") {
		base = fmt.Sprintf("%s/ops-workorder/%s", strings.TrimRight(base, "/"), opsFirewallCategoryKey)
	}
	if i := strings.IndexAny(base, "?#"); i >= 0 { // 去掉用户可能带上的一次性 query
		base = base[:i]
	}
	return strings.TrimRight(base, "/") + "?order=" + workorderID
}

func splitCSV(s string) []string {
	out := []string{}
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ParseOpsWorkorderValue 解析并校验配置管理页面提交的 OPS_WORKORDER JSON 值。
func ParseOpsWorkorderValue(raw []byte) (OpsWorkorderConfig, error) {
	var in struct {
		FeishuReceiveIDType   string `json:"feishu_receive_id_type"`
		FeishuApproverIDs     string `json:"feishu_approver_ids"`
		CmdbApproverUsernames string `json:"cmdb_approver_usernames"`
		CmdbBaseURL           string `json:"cmdb_base_url"`
		FirewallModelID       string `json:"firewall_model_id"`
		FortiGateName         string `json:"fortigate_name"`
		FortiGateBaseURL      string `json:"fortigate_base_url"`
		FortiGateToken        string `json:"fortigate_token"`
		FortiGateProxy        string `json:"fortigate_proxy"`
		FortiGateTimeout      int    `json:"fortigate_timeout"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return OpsWorkorderConfig{}, fmt.Errorf("OPS_WORKORDER 应为 JSON 对象: %w", err)
	}
	idType := strings.TrimSpace(in.FeishuReceiveIDType)
	switch idType {
	case "", "chat_id", "open_id", "user_id":
	default:
		return OpsWorkorderConfig{}, fmt.Errorf("OPS_WORKORDER.feishu_receive_id_type 仅支持 chat_id / open_id / user_id")
	}
	base := strings.TrimSpace(in.FortiGateBaseURL)
	if base != "" && !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return OpsWorkorderConfig{}, fmt.Errorf("OPS_WORKORDER.fortigate_base_url 必须以 http:// 或 https:// 开头")
	}
	cmdbBase := strings.TrimSpace(in.CmdbBaseURL)
	if cmdbBase != "" && !strings.HasPrefix(cmdbBase, "http://") && !strings.HasPrefix(cmdbBase, "https://") {
		return OpsWorkorderConfig{}, fmt.Errorf("OPS_WORKORDER.cmdb_base_url 必须以 http:// 或 https:// 开头")
	}
	if in.FortiGateTimeout < 0 || in.FortiGateTimeout > 300 {
		return OpsWorkorderConfig{}, fmt.Errorf("OPS_WORKORDER.fortigate_timeout 取值范围 0~300 秒")
	}
	return OpsWorkorderConfig{
		FeishuReceiveIDType:   idType,
		FeishuApproverIDs:     strings.TrimSpace(in.FeishuApproverIDs),
		CmdbApproverUsernames: strings.TrimSpace(in.CmdbApproverUsernames),
		CmdbBaseURL:           cmdbBase,
		FirewallModelID:       strings.TrimSpace(in.FirewallModelID),
		FortiGateName:         strings.TrimSpace(in.FortiGateName),
		FortiGateBaseURL:      base,
		FortiGateToken:        strings.TrimSpace(in.FortiGateToken),
		FortiGateProxy:        strings.TrimSpace(in.FortiGateProxy),
		FortiGateTimeout:      in.FortiGateTimeout,
	}, nil
}

// NormalizeOpsWorkorderValue 校验后回写成库中的规范 JSON（保留空字符串字段便于表单回显）。
func NormalizeOpsWorkorderValue(raw []byte) (json.RawMessage, error) {
	c, err := ParseOpsWorkorderValue(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"feishu_receive_id_type":  c.FeishuReceiveIDType,
		"feishu_approver_ids":     c.FeishuApproverIDs,
		"cmdb_approver_usernames": c.CmdbApproverUsernames,
		"cmdb_base_url":           c.CmdbBaseURL,
		"firewall_model_id":       c.FirewallModelID,
		"fortigate_name":          c.FortiGateName,
		"fortigate_base_url":      c.FortiGateBaseURL,
		"fortigate_token":         c.FortiGateToken,
		"fortigate_proxy":         c.FortiGateProxy,
		"fortigate_timeout":       c.FortiGateTimeout,
	})
}
