package handlers

// ─── 运维工单 × 模型数据「防火墙」联动 ──────────────────────────────────────────
//
// 防火墙设备以 CMDB 模型实例为准（默认自动发现 model_id=FIREWALL 或名称含「防火墙」的模型，
// 也可在配置管理中用 firewall_model_id 显式指定）。每台设备的连接信息解析规则：
//   - 管理地址：优先取实例上的「API地址/访问地址/base_url」类字段（可含端口与协议）；
//     否则用「管理IP」字段拼协议(默认https)+可选「管理端口」字段；
//   - API Token / 代理 / VDOM：实例上同名字段优先，缺省回落到配置管理 OPS_WORKORDER 的
//     全局兜底值（fortigate_token / fortigate_proxy）。Token 仅存服务端结构体的
//     非导出字段，绝不会随设备列表接口泄露给前端；
//   - 厂商（provider）非 FortiGate 的设备会列出但标记暂不支持操作，避免误下发。
// 模型整体不存在（如全新环境未导入防火墙数据）时，回退为配置中的默认设备，保证流程可用。

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// FirewallDevice 是模型实例解析出的防火墙设备视图。
type FirewallDevice struct {
	InstanceID  string `json:"instance_id"`
	Name        string `json:"name"`
	SN          string `json:"sn"`
	IP          string `json:"ip"`
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	Use         string `json:"use"`
	BelongNet   string `json:"belong_net"`
	BaseURL     string `json:"base_url"`
	Proxy       string `json:"proxy"`
	Vdom        string `json:"vdom"`
	HasToken    bool   `json:"has_token"`
	TokenSource string `json:"token_source"` // instance=模型实例 / fallback=全局兜底 / none
	Supported   bool   `json:"supported"`
	Ready       bool   `json:"ready"` // supported && base_url && has_token

	// token 为解析后的实际凭据（实例字段 > 配置兜底），不导出、不入 JSON。
	token string
}

// firewallFieldKeys 是实例字段推断词表（对字段的 name 与 label 同时做小写精确匹配）。
var (
	fwKeyAPIURL = []string{"api_base", "api_url", "base_url", "api_base_url", "接口地址", "api地址", "访问地址", "管理地址", "管理url"}
	fwKeyIP     = []string{"ip", "管理ip", "mgmt_ip", "management_ip", "设备地址"}
	fwKeyPort   = []string{"api_port", "restapi_port", "api端口", "管理端口"}
	fwKeyScheme = []string{"scheme", "api_scheme", "protocol", "协议"}
	fwKeyToken  = []string{"token", "认证token", "认证 token", "api_token", "令牌", "api密钥", "密钥"}
	fwKeyProxy  = []string{"api_proxy", "proxy", "代理", "http代理"}
	fwKeyVdom   = []string{"vdom", "虚拟域"}
	fwKeyName   = []string{"name", "设备名称"}
	fwKeySN     = []string{"sn", "序列号"}
	fwKeyProv   = []string{"provider", "厂商"}
	fwKeyModel  = []string{"model", "型号"}
	fwKeyUse    = []string{"use", "用途"}
	fwKeyNet    = []string{"belongnet", "belong_net", "所属网络"}
)

// findFirewallModel 定位防火墙模型定义。
func findFirewallModel(ctx context.Context) (*ModelSetting, error) {
	if id := strings.TrimSpace(GetOpsWorkorderConfig().FirewallModelID); id != "" {
		return getModelSettingByID(ctx, id)
	}
	var modelID string
	// 优先约定 model_id=FIREWALL，其次按名称模糊匹配。
	_ = DB.QueryRowContext(ctx, `SELECT model_id FROM model_settings WHERE upper(model_id)='FIREWALL' LIMIT 1`).Scan(&modelID)
	if modelID == "" {
		_ = DB.QueryRowContext(ctx, `SELECT model_id FROM model_settings WHERE name LIKE '%防火墙%' ORDER BY created_at LIMIT 1`).Scan(&modelID)
	}
	if modelID == "" {
		return nil, sql.ErrNoRows
	}
	return getModelSettingByID(ctx, modelID)
}

// buildInstanceFieldIndex 把一条实例 data 按「字段name + 字段label」双键建小写索引，
// 使字段推断同时兼容英文 name 与中文 label。
func buildInstanceFieldIndex(fieldsJSON json.RawMessage, data map[string]any) map[string]any {
	idx := make(map[string]any, len(data)*2)
	for k, v := range data {
		idx[strings.ToLower(strings.TrimSpace(k))] = v
	}
	var fields []struct {
		Name  string `json:"name"`
		Label string `json:"label"`
	}
	if json.Unmarshal(fieldsJSON, &fields) == nil {
		for _, f := range fields {
			if f.Label == "" {
				continue
			}
			if v, ok := data[f.Name]; ok {
				idx[strings.ToLower(strings.TrimSpace(f.Label))] = v
			}
		}
	}
	return idx
}

func pickStr(idx map[string]any, keys []string) string {
	for _, k := range keys {
		v, ok := idx[k]
		if !ok {
			continue
		}
		switch t := v.(type) {
		case string:
			if s := strings.TrimSpace(t); s != "" {
				return s
			}
		case float64:
			if s := strings.TrimSuffix(fmt.Sprintf("%g", t), ".0"); s != "0" {
				return s
			}
		}
	}
	return ""
}

// resolveDeviceBaseURL 生成 FortiGate 管理地址：显式 API 地址字段 > 管理IP+端口拼接。
func resolveDeviceBaseURL(idx map[string]any) string {
	if u := pickStr(idx, fwKeyAPIURL); u != "" {
		return ensureScheme(u)
	}
	ip := pickStr(idx, fwKeyIP)
	if ip == "" {
		return ""
	}
	if strings.Contains(ip, "://") {
		return ensureScheme(ip)
	}
	scheme := "https"
	if s := strings.ToLower(pickStr(idx, fwKeyScheme)); s == "http" || s == "https" {
		scheme = s
	}
	port := pickStr(idx, fwKeyPort)
	if port != "" && port != "443" {
		return fmt.Sprintf("%s://%s:%s", scheme, ip, port)
	}
	return fmt.Sprintf("%s://%s", scheme, ip)
}

func ensureScheme(u string) string {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "https://" + u
	}
	return u
}

// ListFirewallDevices 从模型数据解析防火墙设备列表；模型缺失时回退配置中的默认设备。
func ListFirewallDevices(ctx context.Context) (devices []FirewallDevice, modelName string, modelFound bool) {
	cfg := GetOpsWorkorderConfig()
	model, err := findFirewallModel(ctx)
	if err != nil || model == nil {
		// 回退：以配置管理的 fortigate_* 作为唯一「默认设备」，保证旧流程可用。
		if cfg.FortiGateBaseURL != "" {
			name := cfg.FortiGateName
			if name == "" {
				name = "默认设备（配置管理）"
			}
			devices = append(devices, FirewallDevice{
				Name: name, BaseURL: cfg.FortiGateBaseURL,
				Provider: "FortiGate", Proxy: cfg.FortiGateProxy,
				token: cfg.FortiGateToken, HasToken: cfg.FortiGateToken != "",
				TokenSource: map[bool]string{true: "fallback", false: "none"}[cfg.FortiGateToken != ""],
				Supported:   true, Ready: cfg.FortiGateToken != "",
			})
		}
		return devices, "", false
	}

	var exists bool
	if err := DB.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM information_schema.tables
			WHERE table_name=$1 AND table_schema='public')`, model.ModelID+"_instances").Scan(&exists); err != nil || !exists {
		return devices, model.Name, true
	}

	rows, err := DB.QueryContext(ctx, fmt.Sprintf(
		`SELECT id, COALESCE(data::text, '{}') FROM %s ORDER BY created_at`, GetPerInstanceTableName(model)))
	if err != nil {
		return devices, model.Name, true
	}
	defer rows.Close()

	for rows.Next() {
		var id, dataText string
		if rows.Scan(&id, &dataText) != nil {
			continue
		}
		var data map[string]any
		if json.Unmarshal([]byte(dataText), &data) != nil {
			continue
		}
		idx := buildInstanceFieldIndex(model.Fields, data)

		provider := pickStr(idx, fwKeyProv)
		supported := provider == "" || strings.Contains(strings.ToLower(provider), "forti")
		baseURL := resolveDeviceBaseURL(idx)
		token := pickStr(idx, fwKeyToken)
		tokenSource := "none"
		if token != "" {
			tokenSource = "instance"
		} else if cfg.FortiGateToken != "" {
			token = cfg.FortiGateToken
			tokenSource = "fallback"
		}
		proxy := pickStr(idx, fwKeyProxy)
		if proxy == "" {
			proxy = cfg.FortiGateProxy
		}
		name := pickStr(idx, fwKeyName)
		if name == "" {
			name = orDefault(baseURL, id)
		}
		devices = append(devices, FirewallDevice{
			InstanceID:  id,
			Name:        name,
			SN:          pickStr(idx, fwKeySN),
			IP:          pickStr(idx, fwKeyIP),
			Provider:    provider,
			Model:       pickStr(idx, fwKeyModel),
			Use:         pickStr(idx, fwKeyUse),
			BelongNet:   pickStr(idx, fwKeyNet),
			BaseURL:     baseURL,
			Proxy:       proxy,
			Vdom:        pickStr(idx, fwKeyVdom),
			token:       token,
			HasToken:    token != "",
			TokenSource: tokenSource,
			Supported:   supported,
			Ready:       supported && baseURL != "" && token != "",
		})
	}
	return devices, model.Name, true
}

// GetFirewallDevice 按模型实例 ID 定位设备；instanceID 为空时返回第一台 Ready 设备
// （兼容单设备/配置兜底场景）。
func GetFirewallDevice(ctx context.Context, instanceID string) (*FirewallDevice, error) {
	devices, modelName, modelFound := ListFirewallDevices(ctx)
	if len(devices) == 0 {
		if !modelFound {
			return nil, fmt.Errorf("未找到防火墙模型（请在模型数据中维护「防火墙」模型，或在配置管理指定 firewall_model_id / 兜底 fortigate_base_url）")
		}
		return nil, fmt.Errorf("防火墙模型「%s」下暂无设备实例", modelName)
	}
	if instanceID == "" {
		for i := range devices {
			if devices[i].Ready {
				return &devices[i], nil
			}
		}
		return nil, fmt.Errorf("已发现 %d 台防火墙设备，但没有可用（缺少地址或 Token）的设备", len(devices))
	}
	for i := range devices {
		if devices[i].InstanceID == instanceID {
			return &devices[i], nil
		}
	}
	return nil, fmt.Errorf("防火墙设备不存在（可能已从模型数据中删除），instance_id=%s", instanceID)
}

// NewFortiGateClientFor 基于设备视图构造 FortiGate 客户端（凭据来自服务端解析结果）。
func NewFortiGateClientFor(d *FirewallDevice) (*FortiGateClient, error) {
	cfg := GetOpsWorkorderConfig()
	if d == nil {
		return nil, fmt.Errorf("防火墙设备为空")
	}
	if !d.Supported {
		return nil, fmt.Errorf("设备 %s（厂商 %s）暂不支持自动操作，当前仅支持 FortiGate", d.Name, d.Provider)
	}
	if !d.HasToken {
		return nil, fmt.Errorf("设备 %s 缺少 API Token（可在模型实例上补充 token 字段，或在配置管理填写兜底 Token）", d.Name)
	}
	if d.BaseURL == "" {
		return nil, fmt.Errorf("设备 %s 缺少管理地址（模型实例请填写 管理IP 或 API地址 字段）", d.Name)
	}
	timeout := cfg.FortiGateTimeout
	if timeout <= 0 {
		timeout = 15
	}
	return &FortiGateClient{
		baseURL: strings.TrimRight(d.BaseURL, "/"),
		token:   d.token,
		proxy:   d.Proxy,
		vdom:    d.Vdom,
		timeout: time.Duration(timeout) * time.Second,
	}, nil
}
