package handlers

import (
	"encoding/json"
	"testing"
)

func TestFirewallFieldParse(t *testing.T) {
	fields := json.RawMessage(`[
		{"name":"name","label":"设备名称"},
		{"name":"ip","label":"管理IP"},
		{"name":"api_base","label":"接口地址"},
		{"name":"token","label":"认证token"},
		{"name":"portNum","label":"端口数量"},
		{"name":"provider","label":"厂商"},
		{"name":"belongNet","label":"所属网络"}
	]`)

	// 真实场景：api_base 带 http:// 前缀（用户当前填写方式）
	data := map[string]any{
		"name": "测试", "ip": "10.105.16.209",
		"api_base": "http://10.105.16.209:8777/",
		"token":    "rmftj09bH15nyzGywy68m9ztx0nhgm",
		"portNum":  "28", "provider": "FortiGate", "belongNet": "测试网",
	}
	idx := buildInstanceFieldIndex(fields, data)
	if got := resolveDeviceBaseURL(idx); got != "http://10.105.16.209:8777/" {
		t.Fatalf("api_base 应优先且保留 http 协议, got %q", got)
	}
	if got := pickStr(idx, fwKeyToken); got != "rmftj09bH15nyzGywy68m9ztx0nhgm" {
		t.Fatalf("token 未读到, got %q", got)
	}
	// 端口数量字段不能被误判为管理端口
	if got := pickStr(idx, fwKeyPort); got != "" {
		t.Fatalf("端口数量不应被识别为管理端口, got %q", got)
	}

	// 兜底场景：只填了管理IP → 默认 https
	data2 := map[string]any{"name": "FW-A", "ip": "10.101.51.2", "provider": "FortiGate 121G"}
	idx2 := buildInstanceFieldIndex(fields, data2)
	if got := resolveDeviceBaseURL(idx2); got != "https://10.101.51.2" {
		t.Fatalf("仅管理IP时应拼 https, got %q", got)
	}

	// 协议字段显式指定 http
	fields3 := json.RawMessage(`[{"name":"ip","label":"管理IP"},{"name":"protocol","label":"协议"},{"name":"api_port","label":"api端口"}]`)
	data3 := map[string]any{"ip": "10.20.0.1", "protocol": "http", "api_port": "8443"}
	idx3 := buildInstanceFieldIndex(fields3, data3)
	if got := resolveDeviceBaseURL(idx3); got != "http://10.20.0.1:8443" {
		t.Fatalf("协议+端口拼接错误, got %q", got)
	}
}
