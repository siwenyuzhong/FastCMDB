package handlers

import (
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestSetSelfAPI(t *testing.T) {
	defer SetSelfAPI("", DefaultSelfAPIPort)

	// 自调地址跟随配置的端口，不再有配置文件里的 CMDB_API_BASE
	SetSelfAPI("0.0.0.0", 8123)
	if got := SelfAPIBase(); got != "http://127.0.0.1:8123" {
		t.Fatalf("全接口监听应使用回环地址, got %q", got)
	}
	if got := SelfAPIPort(); got != 8123 {
		t.Fatalf("SelfAPIPort = %d, want 8123", got)
	}

	// 绑定到指定网卡 IP 时不能用 127.0.0.1（那个地址上没监听），必须跟随监听地址
	SetSelfAPI("192.0.2.10", 9000)
	if got := SelfAPIBase(); got != "http://192.0.2.10:9000" {
		t.Fatalf("指定监听地址应被采用, got %q", got)
	}

	// IPv6 通配 -> [::1]，IPv6 具体地址 -> 带方括号
	SetSelfAPI("::", 5003)
	if got := SelfAPIBase(); got != "http://[::1]:5003" {
		t.Fatalf("IPv6 通配 = %q", got)
	}
	SetSelfAPI("[2001:db8::1]", 5003)
	if got := SelfAPIBase(); got != "http://[2001:db8::1]:5003" {
		t.Fatalf("IPv6 具体地址 = %q", got)
	}

	// 监听地址写错（不是 IP）时退回回环，不会把自调指向外部主机
	SetSelfAPI("cmdb.internal", 5003)
	if got := SelfAPIBase(); got != "http://127.0.0.1:5003" {
		t.Fatalf("非法监听地址应退回回环, got %q", got)
	}

	// 非法端口不影响已生效的监听端口
	SetSelfAPI("0.0.0.0", 8123)
	before := SelfAPIPort()
	SetSelfAPI("0.0.0.0", 0)
	if SelfAPIPort() != before {
		t.Fatalf("非法端口应被忽略: %d -> %d", before, SelfAPIPort())
	}
	SetSelfAPI("0.0.0.0", 70000)
	if SelfAPIPort() != before {
		t.Fatalf("超范围端口应被忽略: %d -> %d", before, SelfAPIPort())
	}

	// 恢复默认端口：未配置 SERVER 段时回落到 5003
	SetSelfAPI("", DefaultSelfAPIPort)
	if got := SelfAPIBase(); got != "http://127.0.0.1:"+strconv.Itoa(DefaultSelfAPIPort) {
		t.Fatalf("默认自调地址 = %q", got)
	}
}

func TestAgentURLCandidatesFollowConfiguredPort(t *testing.T) {
	defer SetSelfAPI("", DefaultSelfAPIPort)
	SetSelfAPI("0.0.0.0", 9501)

	r := httptest.NewRequest("GET", "http://192.0.2.10/api/config/runtime", nil)
	cands := AgentURLCandidates(r)

	want := "http://192.0.2.10:" + strconv.Itoa(9501)
	found := false
	for _, c := range cands {
		if c.URL == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("直连候选应跟随 SERVER.port=9501，实际 %+v", cands)
	}
	for _, c := range cands {
		if c.URL == "http://192.0.2.10:5003" {
			t.Fatalf("不应再出现写死的 5003 候选: %+v", cands)
		}
	}
}
