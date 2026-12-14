package handlers

// ─── FortiGate (FortiOS v7.0.13) 策略路由 REST 客户端 ──────────────────────────
//
// 与 运维工单/fortigate_policy_route.py 能力对齐（服务端用 Go 原生实现，不依赖 Python）：
//   GET /api/v2/cmdb/router/policy          列表
//   GET /api/v2/cmdb/router/policy/<seq>    单条
//   PUT /api/v2/cmdb/router/policy/<seq>    修改（status: enable/disable）
// 认证方式为 API Token（Bearer）；测试环境需经 HTTP 代理访问时在配置中填写 proxy。

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const fortigatePolicyPath = "/api/v2/cmdb/router/policy"

// FortiGateClient 是策略路由操作客户端，凭据来自 OpsWorkorderConfig。
type FortiGateClient struct {
	baseURL string
	token   string
	proxy   string
	vdom    string
	timeout time.Duration
}

// NewFortiGateClient 已废弃入口：设备连接信息统一由 ops_workorder_devices.go
// 从「模型数据-防火墙」实例解析，经 NewFortiGateClientFor 构造客户端。

func (c *FortiGateClient) httpClient() (*http.Client, error) {
	transport := &http.Transport{
		// 测试环境为自签证书/HTTP，统一放宽校验（与 Python 脚本 verify_ssl=False 对齐）
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	if c.proxy != "" {
		pu, err := url.Parse(c.proxy)
		if err != nil {
			return nil, fmt.Errorf("代理地址无效: %w", err)
		}
		transport.Proxy = http.ProxyURL(pu)
	}
	return &http.Client{Transport: transport, Timeout: c.timeout}, nil
}

// FortiGatePolicy 是策略路由的规范化视图（同时保留原始字段，供前端留痕展示）。
type FortiGatePolicy struct {
	SeqNum       int            `json:"seq_num"`
	Status       string         `json:"status"`
	Action       string         `json:"action"`
	Protocol     interface{}    `json:"protocol"`
	Source       string         `json:"source"`
	Destination  string         `json:"destination"`
	Gateway      string         `json:"gateway"`
	OutputDevice string         `json:"output_device"`
	InputDevices string         `json:"input_devices"`
	Comments     string         `json:"comments"`
	Raw          map[string]any `json:"raw"`
}

func joinSubnets(v any) string {
	list, ok := v.([]any)
	if !ok {
		return ""
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if s, ok := m["name"].(string); ok && s != "" {
			out = append(out, s)
			continue
		}
		if s, ok := m["subnet"].(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, ", ")
}

func normalizePolicy(p map[string]any) FortiGatePolicy {
	seq := 0
	switch v := p["seq-num"].(type) {
	case float64:
		seq = int(v)
	case int:
		seq = v
	}
	str := func(k string) string {
		if s, ok := p[k].(string); ok {
			return s
		}
		return ""
	}
	inputDevices := ""
	if list, ok := p["input-device"].([]any); ok {
		names := make([]string, 0, len(list))
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if n, ok := m["name"].(string); ok && n != "" {
					names = append(names, n)
				}
			}
		}
		inputDevices = strings.Join(names, ", ")
	}
	return FortiGatePolicy{
		SeqNum:       seq,
		Status:       str("status"),
		Action:       str("action"),
		Protocol:     p["protocol"],
		Source:       joinSubnets(p["src"]),
		Destination:  joinSubnets(p["dst"]),
		Gateway:      str("gateway"),
		OutputDevice: str("output-device"),
		InputDevices: inputDevices,
		Comments:     str("comments"),
		Raw:          p,
	}
}

func (c *FortiGateClient) request(method, path string, body map[string]any) (map[string]any, error) {
	return c.requestWithSchemeRetry(method, path, body, true)
}

// isSchemeMismatchError 判断传输层错误是否为「协议猜错」类（HTTPS 客户端打到 HTTP 端口、
// TLS 握手收到明文等），此时换一个 scheme 重试往往就能成功。
func isSchemeMismatchError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, sig := range []string{
		"server gave HTTP response to HTTPS client",
		"first record does not look like a TLS handshake",
		"unsupported TLS version",
		"malformed HTTP response",
		"http: server gave HTTP response",
	} {
		if strings.Contains(msg, sig) {
			return true
		}
	}
	return false
}

func swapScheme(baseURL string) string {
	if strings.HasPrefix(baseURL, "https://") {
		return "http://" + strings.TrimPrefix(baseURL, "https://")
	}
	if strings.HasPrefix(baseURL, "http://") {
		return "https://" + strings.TrimPrefix(baseURL, "http://")
	}
	return baseURL
}

// friendlyTransportError 把传输层错误翻译成可操作的中文提示（不透传原始 Go 错误串）。
func (c *FortiGateClient) friendlyTransportError(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "Client.Timeout exceeded") || strings.Contains(msg, "context deadline exceeded"):
		return fmt.Errorf("连接防火墙 %s 超时：CMDB 服务器无法访问该地址。请核对「接口地址」的 IP/端口是否正确、网络是否可达；如需经代理访问，请在「配置管理 → 运维工单」配置兜底代理（或在模型实例上配代理字段）", c.baseURL)
	case strings.Contains(msg, "connection refused"):
		return fmt.Errorf("无法连接防火墙 %s：端口未监听。请确认「接口地址」的协议与端口填写正确（FortiGate 管理 API 通常为 443 或专用端口，如 http://IP:8777）", c.baseURL)
	case strings.Contains(msg, "no such host"):
		return fmt.Errorf("防火墙地址无法解析：%s。「接口地址」请填写 IP 或可解析的域名", c.baseURL)
	case strings.Contains(msg, "proxy"):
		return fmt.Errorf("通过代理 %s 访问防火墙失败：请确认代理地址可用（代理未启动/端口不对/需要认证）", c.proxy)
	case isSchemeMismatchError(err):
		return fmt.Errorf("接口地址 %s 的 http/https 协议与设备不匹配，请检查「接口地址」字段是否带对了协议前缀", c.baseURL)
	}
	return fmt.Errorf("请求防火墙 %s 失败: %s", c.baseURL, truncateForLog(msg, 160))
}

// friendlyHTTPStatus 把非 2xx 响应翻译成用户可理解的排查建议。
func (c *FortiGateClient) friendlyHTTPStatus(status int, raw []byte) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("防火墙认证失败（HTTP %d）：API Token 无效、已过期或权限不足。请在「模型数据 → 防火墙」该设备的「认证token」字段核对 Token（或在配置管理检查兜底 Token），并确认该 Token 在防火墙上拥有 API 读取/写入权限", status)
	case status == http.StatusNotFound:
		return fmt.Errorf("防火墙接口不存在（HTTP 404）：%s 可能不是 FortiGate 管理 API 地址，请检查「接口地址」（协议+IP+端口）", c.baseURL)
	case status >= 500:
		return fmt.Errorf("防火墙服务异常（HTTP %d）：设备 Web/REST API 服务可能过载或重启中，请稍后重试", status)
	}
	return fmt.Errorf("防火墙返回异常（HTTP %d）：%s", status, truncateForLog(string(raw), 160))
}

func (c *FortiGateClient) requestWithSchemeRetry(method, path string, body map[string]any, allowSwap bool) (map[string]any, error) {
	client, err := c.httpClient()
	if err != nil {
		return nil, err
	}
	target := c.baseURL + path
	if c.vdom != "" {
		if strings.Contains(target, "?") {
			target += "&vdom=" + c.vdom
		} else {
			target += "?vdom=" + c.vdom
		}
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = strings.NewReader(string(b))
	}
	req, err := http.NewRequest(method, target, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		// 协议不匹配（模型里管理地址的 http/https 填反了）：换协议重试一次，成功则沿用。
		if allowSwap && isSchemeMismatchError(err) {
			original := c.baseURL
			if swapped := swapScheme(original); swapped != original {
				c.baseURL = swapped
				if data, err2 := c.requestWithSchemeRetry(method, path, body, false); err2 == nil {
					return data, nil
				}
				c.baseURL = original
			}
		}
		return nil, c.friendlyTransportError(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	// 先按状态码给出友好提示（401 等场景 FortiGate/网关常返回 HTML 而非 JSON）。
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, c.friendlyHTTPStatus(resp.StatusCode, raw)
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("防火墙返回了非 JSON 内容（HTTP %d）：%s 可能不是 FortiGate API 端口，请检查「接口地址」", resp.StatusCode, c.baseURL)
	}
	if s, ok := data["status"].(string); ok && s == "error" {
		return nil, fmt.Errorf("FortiGate API 错误: %v", data["cli_error"])
	}
	return data, nil
}

// ListPolicies 获取策略路由列表；seqNum>0 时只返回该条。
func (c *FortiGateClient) ListPolicies(seqNum int) ([]FortiGatePolicy, error) {
	path := fortigatePolicyPath
	if seqNum > 0 {
		path = fmt.Sprintf("%s/%d", fortigatePolicyPath, seqNum)
	}
	data, err := c.request(http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	results, _ := data["results"].([]any)
	out := make([]FortiGatePolicy, 0, len(results))
	for _, item := range results {
		if m, ok := item.(map[string]any); ok {
			out = append(out, normalizePolicy(m))
		}
	}
	return out, nil
}

// GetPolicy 获取单条策略路由，不存在返回 nil。
func (c *FortiGateClient) GetPolicy(seqNum int) (*FortiGatePolicy, error) {
	list, err := c.ListPolicies(seqNum)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return &list[0], nil
}

// SetPolicyStatus 修改策略路由启用状态（enable/disable）。
func (c *FortiGateClient) SetPolicyStatus(seqNum int, status string) error {
	if status != "enable" && status != "disable" {
		return fmt.Errorf("status 必须是 enable 或 disable")
	}
	path := fmt.Sprintf("%s/%d", fortigatePolicyPath, seqNum)
	_, err := c.request(http.MethodPut, path, map[string]any{"status": status})
	return err
}

func truncateForLog(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
