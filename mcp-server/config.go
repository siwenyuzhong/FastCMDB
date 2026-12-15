package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config 是桥接服务的全部运行配置，全部来自环境变量，
// 不写入任何文件，便于 copher 通过 mcpServers.env 注入。
type Config struct {
	BaseURL     string        // CMDB 后端地址，如 http://127.0.0.1:5003
	APIPrefix   string        // API 前缀，默认 /api
	User        string        // 服务账号用户名
	Password    string        // 服务账号密码
	Timeout     time.Duration // 单次 HTTP 超时
	AllowWrites bool          // 是否注册写工具（默认 false，只读）
	AllowDanger bool          // 是否注册高风险工具（默认 false）
	LogFile     string        // 调用审计日志路径，空=不落盘（stderr 仍记）
	MaxResultKB int           // 单工具返回体截断阈值（KB），0=不截断
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string) bool {
	v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(key)))
	return err == nil && v
}

// envBoolDefault 与 envBool 的区别是未设置环境变量时返回 def，
// 用于「默认开启、显式可关」的开关（CMDB_ALLOW_WRITES）。
func envBoolDefault(key string, def bool) bool {
	v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(key)))
	if err != nil {
		return def
	}
	return v
}

func loadConfig() (Config, error) {
	base := strings.TrimRight(env("CMDB_BASE_URL", "http://127.0.0.1:5003"), "/")
	prefix := env("CMDB_API_PREFIX", "/api")
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	prefix = strings.TrimRight(prefix, "/")

	if strings.TrimSpace(os.Getenv("CMDB_USER")) == "" || strings.TrimSpace(os.Getenv("CMDB_PASSWORD")) == "" {
		return Config{}, fmt.Errorf("必须设置 CMDB_USER 和 CMDB_PASSWORD 环境变量")
	}

	timeoutSec, _ := strconv.Atoi(env("CMDB_TIMEOUT_SEC", "30"))
	maxKB, _ := strconv.Atoi(env("CMDB_MAX_RESULT_KB", "256"))

	return Config{
		BaseURL:   base,
		APIPrefix: prefix,
		User:      os.Getenv("CMDB_USER"),
		Password:  os.Getenv("CMDB_PASSWORD"),
		Timeout:   time.Duration(timeoutSec) * time.Second,
		// 写工具默认注册（写/删/改一律走「预览 → confirm=true」两段式确认，
		// 删除还要求回传真实名称）。要完全只读请显式 CMDB_ALLOW_WRITES=false。
		AllowWrites: envBoolDefault("CMDB_ALLOW_WRITES", true),
		AllowDanger: envBool("CMDB_ALLOW_DANGER"),
		LogFile:     strings.TrimSpace(os.Getenv("CMDB_LOG_FILE")),
		MaxResultKB: maxKB,
	}, nil
}

func (c Config) apiURL(path string) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return c.BaseURL + c.APIPrefix + path
}
