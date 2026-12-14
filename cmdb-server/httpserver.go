package main

import (
	"net/http"
	"strings"
	"time"
)

// ServerTimeoutConfig 描述 HTTP Server 的各档超时。
//
// 这里刻意不设全局的 WriteTimeout / ReadTimeout：
// 批量导入（async_jobs 会转异步，但同步预览、拓扑、AI 分析、报告导出等接口是分钟级的），
// 一个全局硬超时会把它们拦腰掐断，表现成前端偶发「请求失败」。
// 防慢速攻击靠 ReadHeaderTimeout（只管请求头，与业务时长无关），
// 请求体读取按路径分档放在 readTimeoutFor 里。
type ServerTimeoutConfig struct {
	// 读取请求头的上限，防 slowloris。
	ReadHeaderTimeout time.Duration
	// 普通接口读取整个请求体的上限。
	ReadTimeout time.Duration
	// 上传/导入/拓扑/AI 等大请求体的接口上限。
	LongReadTimeout time.Duration
	// 空闲连接复用上限。
	IdleTimeout time.Duration
	// 单个响应头的最大字节数。
	MaxHeaderBytes int
}

// DefaultServerTimeouts 是生产默认值，可按需调整。
var DefaultServerTimeouts = ServerTimeoutConfig{
	ReadHeaderTimeout: 10 * time.Second,
	ReadTimeout:       60 * time.Second,
	LongReadTimeout:   10 * time.Minute,
	IdleTimeout:       120 * time.Second,
	MaxHeaderBytes:    1 << 20, // 1MB
}

// longRequestBodyPrefixes 命中这些前缀的请求使用 LongReadTimeout。
var longRequestBodyPrefixes = []string{
	"/api/scripts/",        // 脚本依赖分片上传
	"/api/model-instances", // 批量导入
	"/api/vc/",             // 虚拟化批量操作
	"/api/tasks",           // 任务批量执行
	"/api/orchestration/",  // 工作流编排保存
	"/api/ai/",             // AI 分析
	"/api/agents/",         // Agent 上报
	"/api/inspection/",     // 巡检策略与脚本
	"/api/model-topologies",
	"/api/async-jobs",
}

func readTimeoutFor(path string, cfg ServerTimeoutConfig) time.Duration {
	for _, p := range longRequestBodyPrefixes {
		if strings.HasPrefix(path, p) {
			return cfg.LongReadTimeout
		}
	}
	return cfg.ReadTimeout
}

// newHTTPServer 构造带超时的 *http.Server，并挂上与路径相关的读超时。
func newHTTPServer(addr string, h http.Handler) *http.Server {
	return newHTTPServerWithConfig(addr, h, DefaultServerTimeouts)
}

func newHTTPServerWithConfig(addr string, h http.Handler, cfg ServerTimeoutConfig) *http.Server {
	if cfg.ReadHeaderTimeout <= 0 {
		cfg.ReadHeaderTimeout = DefaultServerTimeouts.ReadHeaderTimeout
	}
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = DefaultServerTimeouts.ReadTimeout
	}
	if cfg.LongReadTimeout <= 0 {
		cfg.LongReadTimeout = DefaultServerTimeouts.LongReadTimeout
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = DefaultServerTimeouts.IdleTimeout
	}
	if cfg.MaxHeaderBytes <= 0 {
		cfg.MaxHeaderBytes = DefaultServerTimeouts.MaxHeaderBytes
	}

	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if i := strings.Index(path, "/api/"); i > 0 {
			path = path[i:]
		}
		if rc := http.NewResponseController(w); rc != nil {
			// 每个请求单独设定读超时；写超时保持无上限，避免长响应被截断。
			_ = rc.SetReadDeadline(time.Now().Add(readTimeoutFor(path, cfg)))
		}
		h.ServeHTTP(w, r)
	})

	return &http.Server{
		Addr:              addr,
		Handler:           wrapped,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		// WriteTimeout 显式不设：长响应（大分页、导出、SSE）靠请求上下文与客户端取消结束。
		WriteTimeout:   0,
		IdleTimeout:    cfg.IdleTimeout,
		MaxHeaderBytes: cfg.MaxHeaderBytes,
	}
}
