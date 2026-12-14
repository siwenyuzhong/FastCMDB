package handlers

// ===== 对外访问地址自动获取 =====
//
// 部署时不再要求手写 CMDB_AGENT_SERVER_URL / MONITOR.report_base_url（这两个配置项已删除）：
// 后端从请求头里学出「用户浏览器访问 CMDB 前端的地址」和「Agent 访问 CMDB 后端的地址」，
// 分别供巡检/告警通知拼报告跳转链接、安装弹窗生成 curl 命令使用。
//
// 取值优先级始终是：显式覆盖（local_config.yaml / env.js / 环境变量）> 自动学习值 > 空值兜底。
// 依赖 Nginx 透传 X-Forwarded-Host($http_host) 与 X-Forwarded-Proto；未配置时回退 Host 头。

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// ConfigKeyFrontendOrigin config 表键：最近一次浏览器访问 CMDB 前端页面的地址。
	// 后台调度器发通知时没有请求上下文，靠它生成报告链接。
	ConfigKeyFrontendOrigin = "FRONTEND_ORIGIN"
	// ConfigKeyAgentOrigin config 表键：最近一次 Agent 访问 CMDB 后端的地址。
	// 该地址天然对目标主机可达，作为安装命令的服务地址候选。
	ConfigKeyAgentOrigin = "AGENT_SERVER_ORIGIN"
)

// 后端监听端口不写死：统一取 handlers.SelfAPIPort()（由 local_config.yaml SERVER.port 驱动）

var (
	learnedOriginMu     sync.Mutex
	learnedOriginCache  = map[string]string{}
	learnedOriginDBFail = map[string]time.Time{} // 查库失败（如 config 表未建）时短暂重试抑制
)

// forwardedFirst 取 X-Forwarded-* 系列的第一个值（多级代理时最左侧为客户端原始值）
func forwardedFirst(v string) string {
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

// NormalizeOrigin 规整成 scheme://host[:port]（无尾斜杠、去默认端口）；非法输入返回 ""
func NormalizeOrigin(s string) string {
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), `"`))
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	host := u.Host
	if host == "" {
		host = u.Hostname()
	}
	if host == "" || strings.EqualFold(host, "null") {
		return ""
	}
	// 去掉默认端口，生成的链接/配置更干净
	if p := u.Port(); p != "" {
		if (u.Scheme == "http" && p == "80") || (u.Scheme == "https" && p == "443") {
			host = u.Hostname()
		}
	}
	return u.Scheme + "://" + host
}

// APIOriginFromRequest 调用方实际用来访问 CMDB 后端 API 的 origin。
// 依次取 X-Forwarded-Proto / X-Forwarded-Host（需 Nginx 用 $http_host 透传以保留端口），否则回退 r.Host。
func APIOriginFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if v := forwardedFirst(r.Header.Get("X-Forwarded-Proto")); v == "https" || v == "http" {
		scheme = v
	}
	if host := forwardedFirst(r.Header.Get("X-Forwarded-Host")); host != "" {
		return NormalizeOrigin(scheme + "://" + host)
	}
	return NormalizeOrigin(scheme + "://" + r.Host)
}

// PageOriginFromRequest 用户浏览器地址栏里的前端页面 origin。
// Origin/Referer 由浏览器携带，比 Host 头更贴近「用户实际打开的地址」（尤其是前端与 API 分离部署时）。
func PageOriginFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	if o := strings.TrimSpace(r.Header.Get("Origin")); o != "" && o != "null" {
		if n := NormalizeOrigin(o); n != "" {
			return n
		}
	}
	if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
		if u, err := url.Parse(ref); err == nil && u.Host != "" {
			if n := NormalizeOrigin(u.Scheme + "://" + u.Host); n != "" {
				return n
			}
		}
	}
	return APIOriginFromRequest(r)
}

// hasBrowserProof 判断请求是否出自浏览器（只有浏览器会带 Referer/Origin，
// 后台 Go 自调、健康检查不会污染学习结果）
func hasBrowserProof(r *http.Request) bool {
	if r == nil {
		return false
	}
	if o := strings.TrimSpace(r.Header.Get("Origin")); o != "" && o != "null" {
		return true
	}
	return strings.TrimSpace(r.Header.Get("Referer")) != ""
}

func isLoopbackHost(h string) bool {
	h = strings.ToLower(strings.TrimSpace(h))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	return ip != nil && ip.IsLoopback()
}

// isLoopbackOrigin 地址指向本机（127.0.0.1/localhost/::1）
func isLoopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

// requestFromLoopback 请求是否来自本机（用于排除后端自调学出 127.0.0.1 的情况）
func requestFromLoopback(r *http.Request) bool {
	if r == nil {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.IsLoopback()
}

// rememberOrigin 学到的地址写入 config 表（仅在值变化时写，避免每次页面加载打 DB）
func rememberOrigin(key, origin string) {
	if origin == "" || DB == nil {
		return
	}
	learnedOriginMu.Lock()
	if learnedOriginCache[key] == origin {
		learnedOriginMu.Unlock()
		return
	}
	learnedOriginMu.Unlock()

	if _, err := DB.Exec(`INSERT INTO config (key, value, description, updated_at) VALUES ($1,$2,$3,$4)
		ON CONFLICT (key) DO UPDATE SET value=$2, updated_at=$4`,
		key, origin, "自动学习：由请求头写入，无需在 local_config.yaml 配置", time.Now().UTC()); err != nil {
		return
	}
	learnedOriginMu.Lock()
	learnedOriginCache[key] = origin
	learnedOriginMu.Unlock()
}

// LearnedOrigin 读取自动学习到的地址（内存优先，回退查库）
func LearnedOrigin(key string) string {
	learnedOriginMu.Lock()
	v := learnedOriginCache[key]
	failAt := learnedOriginDBFail[key]
	learnedOriginMu.Unlock()
	if v != "" {
		return v
	}
	if DB == nil || time.Since(failAt) < time.Minute {
		return ""
	}
	var raw string
	if err := DB.QueryRow(`SELECT value FROM config WHERE key=$1`, key).Scan(&raw); err != nil {
		learnedOriginMu.Lock()
		learnedOriginDBFail[key] = time.Now()
		learnedOriginMu.Unlock()
		return ""
	}
	origin := NormalizeOrigin(raw)
	if origin != "" {
		learnedOriginMu.Lock()
		learnedOriginCache[key] = origin
		learnedOriginMu.Unlock()
	}
	return origin
}

// RememberFrontendOrigin 学习「浏览器访问前端的地址」。允许本机地址（本地开发 vite 5173 也正确）。
func RememberFrontendOrigin(origin string) { rememberOrigin(ConfigKeyFrontendOrigin, origin) }

// RememberAgentOrigin 学习「Agent 访问后端的地址」。本机地址与自调请求不记录，避免生成目标机打不开的链接。
func RememberAgentOrigin(origin string, fromLoopback bool) {
	if origin == "" || fromLoopback || isLoopbackOrigin(origin) {
		return
	}
	rememberOrigin(ConfigKeyAgentOrigin, origin)
}

// AgentURLCandidate 安装弹窗里可切换的 CMDB 服务地址
type AgentURLCandidate struct {
	URL   string `json:"url"`
	Label string `json:"label"`
}

// withPort 替换 origin 的端口（无端口时追加），用于给出后端直连地址
func withPort(origin, port string) string {
	if origin == "" {
		return ""
	}
	u, err := url.Parse(origin)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	if host == "" {
		return ""
	}
	return u.Scheme + "://" + host + ":" + port
}

// AgentURLCandidates 组装 Agent 下载/回调可用的服务地址候选（去重、保序）：
//  1. 当前访问 CMDB 的地址（同域反代部署下直接可用）
//  2. Agent 现网在用地址（已装 Agent 正在心跳的地址，说明对目标主机可达）
//  3. 后端直连地址（绕过 Nginx，适用于只放通后端端口的网段）
func AgentURLCandidates(r *http.Request) []AgentURLCandidate {
	apiOrigin := APIOriginFromRequest(r)
	pageOrigin := PageOriginFromRequest(r)
	learned := LearnedOrigin(ConfigKeyAgentOrigin)
	selfPort := strconv.Itoa(SelfAPIPort())

	out := make([]AgentURLCandidate, 0, 3)
	seen := map[string]bool{}
	add := func(u, label string) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, AgentURLCandidate{URL: u, Label: label})
	}
	add(apiOrigin, "当前访问地址")
	add(pageOrigin, "浏览器前端地址")
	add(learned, "Agent 现网在用地址")
	if apiOrigin != "" && !strings.Contains(apiOrigin, ":"+selfPort) {
		add(withPort(apiOrigin, selfPort), "后端直连(:"+selfPort+")")
	}
	return out
}

// FrontendOriginProbe 中间件：从请求头学习并缓存对外访问地址。
// 挂在最外层，保证未鉴权的 Agent/前端接口也能参与学习。
func FrontendOriginProbe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/config/runtime":
			// 前端启动必调：据此学习用户实际访问 CMDB 前端的地址
			if hasBrowserProof(r) {
				RememberFrontendOrigin(PageOriginFromRequest(r))
			}
		case "/api/agents/download", "/api/agents/config", "/api/agents/config/content",
			"/api/agents/version/latest", "/api/agents/heartbeat", "/api/agents/report",
			"/api/agents/uninstall-report":
			// Agent 侧请求：它用的地址一定可达（端口信息不可信时不做学习，避免生成错链接）
			RememberAgentOrigin(AgentServerOrigin(r), requestFromLoopback(r))
		}
		next.ServeHTTP(w, r)
	})
}

// AgentServerOrigin 返回可安全回填给 Agent 的地址，要求端口信息可信：
//   - 反向代理已透传 X-Forwarded-Host（新模板用 $http_host 保留端口）；或
//   - Agent 直连后端（Host 自带端口）。
//
// 旧版 Nginx 只 set Host $host 时会丢非默认端口，此时返回 ""：
// 宁可不改写，也不能把已上线 Agent 正常在用的地址改坏。
func AgentServerOrigin(r *http.Request) string {
	if r == nil {
		return ""
	}
	if forwardedFirst(r.Header.Get("X-Forwarded-Host")) != "" {
		return APIOriginFromRequest(r)
	}
	if !strings.Contains(r.Host, ":") {
		return ""
	}
	origin := APIOriginFromRequest(r)
	if origin == "" || isLoopbackOrigin(origin) {
		return ""
	}
	return origin
}

// RewriteAgentServerURL 把 agent.yaml 模板里的 cmdb.server_url 改写为请求方实际访问的地址，
// 使「下载即用」：浏览器下载安装包时得到当前访问地址，Agent 自更新时保留自己已在用的地址。
func RewriteAgentServerURL(content, origin string) string {
	if origin == "" {
		return content
	}
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "server_url:") {
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		value := strings.TrimSpace(strings.TrimPrefix(trimmed, "server_url:"))
		if value == origin {
			return content
		}
		lines[i] = indent + "server_url: " + origin
	}
	return strings.Join(lines, "\n")
}
