package main

import (
	"flag"
	"log"
	"os"

	"github.com/mark3labs/mcp-go/server"
)

func main() {
	transport := flag.String("transport", "stdio", "传输方式：stdio（默认）或 http")
	httpAddr := flag.String("addr", ":8081", "http 传输时的监听地址")
	flag.Parse()

	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("配置错误: %v", err)
	}

	client, err := newCMDBClient(cfg)
	if err != nil {
		log.Fatalf("初始化客户端失败: %v", err)
	}
	defer func() {
		if client.logf != nil {
			_ = client.logf.Close()
		}
	}()

	// 日志走 stderr，绝不污染 stdout（stdio 协议的 stdout 只承载 JSON-RPC）
	log.SetOutput(os.Stderr)
	log.Printf("fastcmdb-mcp 启动 transport=%s base=%s writes=%v danger=%v",
		*transport, cfg.BaseURL, cfg.AllowWrites, cfg.AllowDanger)

	mcpServer := server.NewMCPServer(
		"fastcmdb-mcp",
		"1.0.0",
		server.WithToolCapabilities(true),
	)
	names := registerTools(mcpServer, client, cfg)
	log.Printf("已注册 %d 个工具: %v", len(names), names)

	switch *transport {
	case "stdio":
		if err := server.ServeStdio(mcpServer); err != nil {
			log.Fatalf("stdio 服务退出: %v", err)
		}
	case "http":
		httpServer := server.NewStreamableHTTPServer(mcpServer)
		log.Printf("HTTP 传输监听 %s", *httpAddr)
		if err := httpServer.Start(*httpAddr); err != nil {
			log.Fatalf("http 服务退出: %v", err)
		}
	default:
		log.Fatalf("未知传输方式: %s", *transport)
	}
}
