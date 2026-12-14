package handlers

import (
	"net/http/httptest"
	"testing"
)

func TestNormalizeOrigin(t *testing.T) {
	cases := map[string]string{
		"http://192.0.2.10:80":         "http://192.0.2.10",
		"https://cmdb.example.com:443": "https://cmdb.example.com",
		"http://192.0.2.10:5003/":      "http://192.0.2.10:5003",
		`"http://192.0.2.10"`:          "http://192.0.2.10", // 兼容 config 表里的 JSON 字符串值
		"192.0.2.10:5003":              "http://192.0.2.10:5003",
		"  http://192.0.2.10  ":        "http://192.0.2.10",
		"null":                         "",
		"ftp://cmdb.example.com":       "",
		"":                             "",
		"http://":                      "",
	}
	for in, want := range cases {
		if got := NormalizeOrigin(in); got != want {
			t.Errorf("NormalizeOrigin(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAPIOriginFromRequest(t *testing.T) {
	// 经 Nginx 反代：X-Forwarded-* 优先，多级代理取第一个值
	r := httptest.NewRequest("GET", "http://127.0.0.1:5003/api/config/runtime", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "cmdb.example.com:8443, internal-host")
	if got := APIOriginFromRequest(r); got != "https://cmdb.example.com:8443" {
		t.Fatalf("forwarded origin = %q", got)
	}

	// 无转发头：回退 Host（保留端口）
	r2 := httptest.NewRequest("GET", "http://192.0.2.10:5003/api/config/runtime", nil)
	if got := APIOriginFromRequest(r2); got != "http://192.0.2.10:5003" {
		t.Fatalf("host origin = %q", got)
	}

	// 80 端口默认值应被去掉
	r3 := httptest.NewRequest("GET", "http://192.0.2.10/api/config/runtime", nil)
	if got := APIOriginFromRequest(r3); got != "http://192.0.2.10" {
		t.Fatalf("default-port origin = %q", got)
	}
}

func TestPageOriginFromRequestAndBrowserProof(t *testing.T) {
	// 本地开发：API 打到 127.0.0.1:5003，但用户在 vite 5173 上打开页面
	r := httptest.NewRequest("GET", "http://127.0.0.1:5003/api/config/runtime", nil)
	r.Header.Set("Referer", "http://127.0.0.1:5173/inspection")
	if got := PageOriginFromRequest(r); got != "http://127.0.0.1:5173" {
		t.Fatalf("referer origin = %q", got)
	}
	if !hasBrowserProof(r) {
		t.Fatal("referer should count as browser proof")
	}
	// Origin 优先于 Referer
	r.Header.Set("Origin", "http://localhost:5173")
	if got := PageOriginFromRequest(r); got != "http://localhost:5173" {
		t.Fatalf("origin header should win, got %q", got)
	}

	// 后台 Go 自调：无 Referer/Origin → 不算浏览器证据，回退 API 地址
	r2 := httptest.NewRequest("GET", "http://127.0.0.1:5003/api/config/runtime", nil)
	if hasBrowserProof(r2) {
		t.Fatal("self-call without referer must not be treated as browser")
	}
	if got := PageOriginFromRequest(r2); got != "http://127.0.0.1:5003" {
		t.Fatalf("fallback page origin = %q", got)
	}
	// Origin: null（不透明请求）不应被学习
	r3 := httptest.NewRequest("GET", "http://192.0.2.10/api/config/runtime", nil)
	r3.Header.Set("Origin", "null")
	if hasBrowserProof(r3) {
		t.Fatal(`Origin "null" should not count as browser proof`)
	}
}

func TestRememberOriginIgnoresLoopbackAgentOrigin(t *testing.T) {
	// DB 未初始化时写库直接短路；这里校验过滤逻辑不会 panic 且不会缓存本机地址
	RememberAgentOrigin("http://127.0.0.1:5003", false)
	RememberAgentOrigin("http://192.0.2.10:5003", true)
	RememberAgentOrigin("", false)
	RememberFrontendOrigin("")
	if got := LearnedOrigin(ConfigKeyAgentOrigin); got != "" {
		t.Fatalf("loopback/self-call agent origin should not be learned, got %q", got)
	}
}

func TestAgentServerOriginRequiresTrustworthyPort(t *testing.T) {
	// 1) Agent 直连后端：Host 自带端口，地址可安全回填
	direct := httptest.NewRequest("GET", "http://192.0.2.10:5003/api/agents/config/content", nil)
	if got := AgentServerOrigin(direct); got != "http://192.0.2.10:5003" {
		t.Fatalf("direct access origin = %q", got)
	}

	// 2) 经旧版反代（只 set Host $host，非默认端口已丢失）：不改写，避免改坏在线 Agent
	lossy := httptest.NewRequest("GET", "http://192.0.2.10/api/agents/config/content", nil)
	if got := AgentServerOrigin(lossy); got != "" {
		t.Fatalf("proxy without forwarded host should not rewrite, got %q", got)
	}

	// 3) 反代正确透传 X-Forwarded-Host：端口完整，可以改写
	fwd := httptest.NewRequest("GET", "http://127.0.0.1:5003/api/agents/config/content", nil)
	fwd.Header.Set("X-Forwarded-Proto", "https")
	fwd.Header.Set("X-Forwarded-Host", "cmdb.example.com:8443")
	if got := AgentServerOrigin(fwd); got != "https://cmdb.example.com:8443" {
		t.Fatalf("forwarded origin = %q", got)
	}

	// 4) 本机地址不作为 Agent 地址
	loop := httptest.NewRequest("GET", "http://127.0.0.1:5003/api/agents/config/content", nil)
	if got := AgentServerOrigin(loop); got != "" {
		t.Fatalf("loopback should be rejected, got %q", got)
	}
}

func TestRewriteAgentServerURL(t *testing.T) {
	src := "agent:\n  id: abc\n\ncmdb:\n  server_url: http://127.0.0.1:5003\n  token: \"\"\n"

	got := RewriteAgentServerURL(src, "http://192.0.2.10")
	want := "agent:\n  id: abc\n\ncmdb:\n  server_url: http://192.0.2.10\n  token: \"\"\n"
	if got != want {
		t.Fatalf("rewrite mismatch:\n got=%q\nwant=%q", got, want)
	}
	// 地址为空（无法判定）时不改写
	if RewriteAgentServerURL(src, "") != src {
		t.Fatal("empty origin must not rewrite config")
	}
	// Agent 自更新请求带的就是自己在用的地址：等值改写后内容不变
	same := RewriteAgentServerURL(src, "http://127.0.0.1:5003")
	if same != src {
		t.Fatalf("same origin should keep content, got %q", same)
	}
	// server_url 留空的模板也能填上
	empty := "cmdb:\n  server_url:\n  token: \"\"\n"
	if got := RewriteAgentServerURL(empty, "https://cmdb.example.com"); got != "cmdb:\n  server_url: https://cmdb.example.com\n  token: \"\"\n" {
		t.Fatalf("fill empty server_url failed: %q", got)
	}
}

func TestAgentURLCandidates(t *testing.T) {
	r := httptest.NewRequest("GET", "http://192.0.2.10/api/config/runtime", nil)
	r.Header.Set("Referer", "http://192.0.2.10/inspection")

	cands := AgentURLCandidates(r)
	if len(cands) < 2 {
		t.Fatalf("expect current + direct-connect candidates, got %+v", cands)
	}
	if cands[0].URL != "http://192.0.2.10" || cands[0].Label != "当前访问地址" {
		t.Fatalf("first candidate = %+v", cands[0])
	}
	seen := map[string]bool{}
	for _, c := range cands {
		if c.URL == "" || seen[c.URL] {
			t.Fatalf("duplicate/empty candidate: %+v", cands)
		}
		seen[c.URL] = true
	}
	// Referer 与访问地址一致时不应重复出现“浏览器前端地址”
	if len(cands) != 2 {
		t.Fatalf("expect deduped 2 candidates (current + direct), got %+v", cands)
	}
}
