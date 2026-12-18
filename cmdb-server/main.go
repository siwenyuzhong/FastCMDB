package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	httpSwagger "github.com/swaggo/http-swagger/v2"
	"gopkg.in/yaml.v3"

	"cmdb-server/docs"
	"cmdb-server/handlers"
	"cmdb-server/internal/agentnet"
	"cmdb-server/internal/chunkupload"
	"cmdb-server/internal/cmdb"
	"cmdb-server/internal/execfg"
	"cmdb-server/internal/inspection"
	minio "cmdb-server/internal/minio"
	"cmdb-server/internal/monitor"
	"cmdb-server/internal/openai"
	"cmdb-server/internal/orchestration"
	"cmdb-server/internal/scriptdeps"
	dbpkg "cmdb-server/internal/shared/db"
	"cmdb-server/internal/shared/logging"
	"cmdb-server/internal/surveillance"
	"cmdb-server/scheduler"
)

//	@title			CMDB API
//	@version		1.0
//	@description	CMDB (Configuration Management Database) - 模型配置与实例管理 API
//	@termsOfService	http://swagger.io/terms/

//	@contact.name	API Support
//	@contact.url	http://www.example.com/support
//	@contact.email	support@example.com

//	@license.name	Apache 2.0
//	@license.url	http://www.apache.org/licenses/LICENSE-2.0.html

//	@host		127.0.0.1:5003
//	@BasePath	/api

type AssetDiscoveryCategoryCfg struct {
	ID          string `yaml:"id"`
	Name        string `yaml:"name"`
	Logo        string `yaml:"logo"`
	Description string `yaml:"description"`
}

// ServerCfg 后端 HTTP 监听配置：全代码唯一的端口来源（自调地址、直连候选地址、启动日志都用它）
type ServerCfg struct {
	ListenAddr string `yaml:"listen_addr"` // 默认 0.0.0.0
	Port       int    `yaml:"port"`        // 默认 5003
}

type Config struct {
	ENV                      EnvConfig                   `yaml:"ENV"`
	Server                   ServerCfg                   `yaml:"SERVER"`
	PGServer                 PGConfig                    `yaml:"PG_SERVER"`
	AIModel                  handlers.AIModelConfig      `yaml:"AI_MODEL"`
	ThinkModel               handlers.AIModelConfig      `yaml:"THINK_MODEL"`
	SummarizeModel           handlers.AIModelConfig      `yaml:"SUMMARIZE_MODEL"`
	Scheduler                SchedConfig                 `yaml:"SCHEDULER"`
	ExecTimeout              execfg.Config               `yaml:"EXEC_TIMEOUT"`
	PythonPath               string                      `yaml:"PYTHON_PATH"`
	Python2Path              string                      `yaml:"PYTHON2_PATH"`
	FlaskAPI                 string                      `yaml:"FLASK_API_BASE"`
	EncryptionKey            string                      `yaml:"ENCRYPTION_KEY"`
	AssetDiscoveryCategories []AssetDiscoveryCategoryCfg `yaml:"ASSET_DISCOVERY_CATEGORIES"`
	Embedding                EmbeddingConfig             `yaml:"EMBEDDING"`
	MinIO                    MinIOConfig                 `yaml:"MINIO"`
	MonitorPresets           []MonitorPresetCfg          `yaml:"MONITOR_PRESETS"`
	InspectionTools          string                      `yaml:"INSPECTION_TOOLS"`
	Surveillance             SurveillanceCfg             `yaml:"SURVEILLANCE"`
	Notification             NotificationConfigCfg       `yaml:"NOTIFICATION"`
	ModelData                ModelDataCfg                `yaml:"MODEL_DATA"`
	Feishu                   FeishuConfigCfg             `yaml:"FEISHU"`
	AgentDir                 string                      `yaml:"AGENT_DIR"`
	Agent                    AgentConfig                 `yaml:"Agent"`

	// 内部状态（非配置项）：AI_MODEL / SUMMARIZE_MODEL 段是否在文件中显式配置。
	// loadConfig 会把缺省段回退为 THINK_MODEL 的副本，并在这里记下「回退」事实；
	// 「配置管理」页面热更新 THINK_MODEL 时按同样规则级联，保证与启动逻辑完全一致。
	aiModelDerivedFromThink   bool
	summarizeDerivedFromThink bool
}

// AgentConfig 对应 local_config.yaml 顶层 Agent 段，用于服务端反向访问 Agent（exec/update/uninstall/status）时的端口。
type AgentConfig struct {
	AgentPort  int   `yaml:"agent_port"`
	DataReport *bool `yaml:"data_report"` // 是否接收并入库 Agent 监控数据；缺省(nil)或 true=开启，false=关闭
}

// FeishuConfigCfg mirrors the FEISHU section of local_config.yaml for the OpenAPI
// application used by the feedback feature to deliver interactive cards.
type FeishuConfigCfg struct {
	AppID         string `yaml:"app_id"`
	AppSecret     string `yaml:"app_secret"`
	ReceiveIDType string `yaml:"receive_id_type"`
	ReceiveID     string `yaml:"receive_id"`
}

type NotificationConfigCfg struct {
	Ways []string `yaml:"ways"`
}

// ModelDataCfg 对应 local_config.yaml 顶层 MODEL_DATA 段。
type ModelDataCfg struct {
	// InstancesWithDefaults 部署级默认：true 时列表/详情/关系候选项接口返回的 data 会按模型字段定义
	// 补齐缺失的键，让同一模型每条记录的键集合恒定（外部同步脚本按 data[field] 取值不再撞 KeyError）。
	// 调用方仍可用 ?with_defaults=0 单点退回原始稀疏结构。配置文件里不写该段 = 关闭，保持既有行为。
	InstancesWithDefaults *bool `yaml:"instances_with_defaults"`
}

type MonitorPresetCfg struct {
	Name string `yaml:"name"`
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
	Desc string `yaml:"desc"`
}

type SurveillanceCfg struct {
	Port                int    `yaml:"port"`
	ListenAddr          string `yaml:"listen_addr"`
	LogLevel            string `yaml:"log_level"`
	DataRefresh         int    `yaml:"data_refresh_sec"`
	MetricCheckerConcur int    `yaml:"metric_checker_concurrency"`
}

type EmbeddingConfig struct {
	BaseURL string `yaml:"base_url"`
	APIKey  string `yaml:"api_key"`
	Model   string `yaml:"model"`
	Dim     int    `yaml:"dim"`
}

type MinIOConfig struct {
	Server   string `yaml:"minio_server"`
	Port     int    `yaml:"minio_port"`
	User     string `yaml:"minio_user"`
	Password string `yaml:"minio_password"`
	Bucket   string `yaml:"minio_bucket"`
	UseSSL   bool   `yaml:"minio_use_ssl"`
}

type EnvConfig struct {
	CmdbEnv string `yaml:"cmdb_env"`
}

type SchedConfig struct {
	ShardID            int `yaml:"shard_id"`
	MaxConcurrentTasks int `yaml:"max_concurrent_tasks"`
	// AsyncJobConcurrency 异步作业（模型数据批量导入/删除全部/数据校验等后台长任务）的并发上限，
	// 缺省 3；涉及同一模型的作业始终互斥排队，不受该值影响。
	AsyncJobConcurrency int `yaml:"async_job_concurrency"`
	PollIntervalSec     int `yaml:"poll_interval_sec"`
	LockTTLSec          int `yaml:"lock_ttl_sec"`
	TaskTimeoutMin      int `yaml:"task_timeout_min"` // 旧键（分钟）：仅当 EXEC_TIMEOUT.task_sec 未配置时生效
	MaxRetries          int `yaml:"max_retries"`
	RetryDelaySec       int `yaml:"retry_delay_sec"` // 失败任务重试延迟（秒），缺省 30s
	// Redis 全代码唯一配置来源：调度器队列、API 限流、字段告警/端口检查分布式锁、
	// 监控分布式探测都用这三项（原先重复的顶层 REDIS 段已删除）
	RedisAddr     string `yaml:"redis_addr"`
	RedisPassword string `yaml:"redis_password"`
	RedisDB       int    `yaml:"redis_db"`
}

type PGConfig struct {
	Addr            string `yaml:"pg_server_addr"`
	Port            int    `yaml:"pg_server_port"`
	Username        string `yaml:"pg_username"`
	Password        string `yaml:"pg_password"`
	Database        string `yaml:"pg_database"`
	MaxOpenConns    int    `yaml:"max_open_conns"`
	MaxIdleConns    int    `yaml:"max_idle_conns"`
	ConnMaxLifetime int    `yaml:"conn_max_lifetime_min"`
	ConnMaxIdleTime int    `yaml:"conn_max_idle_time_min"`
}

var sessionCleanerOnce sync.Once
var taskScheduler *scheduler.Scheduler
var currentShardID int
var appConfig *Config

// validDBNamePattern validates database names to prevent SQL injection
var validDBNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

// validateDBName checks if a database name contains only safe characters
func validateDBName(name string) error {
	if name == "" {
		return fmt.Errorf("database name cannot be empty")
	}
	if len(name) > 63 {
		return fmt.Errorf("database name too long (max 63 characters)")
	}
	if !validDBNamePattern.MatchString(name) {
		return fmt.Errorf("invalid database name: %s (only alphanumeric and underscore allowed)", name)
	}
	return nil
}

// configFileName 按环境变量 APP_ENV（local / prd / test）解析配置文件名：<env>_config.yaml。
// APP_ENV 未设置时默认 local。build.sh 每次启动（包括 go run .）前都会 export APP_ENV，属强依赖。
func configFileName() string {
	env := strings.TrimSpace(os.Getenv("APP_ENV"))
	if env == "" {
		env = "local"
	}
	return filepath.Join(".", env+"_config.yaml")
}

func loadConfig() (*Config, error) {
	configPath := configFileName()
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", configPath, err)
	}
	log.Printf("[config] APP_ENV=%q 使用配置文件: %s", strings.TrimSpace(os.Getenv("APP_ENV")), configPath)
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	// 统一以大模型 THINK_MODEL 为准：
	// 项目已不再单独配置 AI_MODEL / SUMMARIZE_MODEL，所有调用 AI 的地方
	// （openai、巡检引擎、图谱、助手、AI 脚本等）都回退使用 THINK_MODEL 的配置。
	if cfg.AIModel.Model == "" && cfg.AIModel.BaseURL == "" {
		cfg.AIModel = cfg.ThinkModel
		cfg.aiModelDerivedFromThink = true
	}
	if cfg.SummarizeModel.Model == "" && cfg.SummarizeModel.BaseURL == "" {
		cfg.SummarizeModel = cfg.ThinkModel
		cfg.summarizeDerivedFromThink = true
	}
	// SERVER 段是后端监听地址/端口的唯一来源（缺省 0.0.0.0:5003）。
	// 以前 5003 与 http://127.0.0.1:5003 散落在各处，改端口要翻多个文件，现在统一注入 handlers。
	if cfg.Server.Port <= 0 || cfg.Server.Port > 65535 {
		cfg.Server.Port = handlers.DefaultSelfAPIPort
	}
	if strings.TrimSpace(cfg.Server.ListenAddr) == "" {
		cfg.Server.ListenAddr = "0.0.0.0"
	}
	handlers.SetSelfAPI(cfg.Server.ListenAddr, cfg.Server.Port)
	// 实例 data 稀疏补齐的部署级默认值：外部同步脚本不想逐个请求带 with_defaults=1 时在这里统一打开
	handlers.SetInstancesWithDefaults(cfg.ModelData.InstancesWithDefaults != nil && *cfg.ModelData.InstancesWithDefaults)
	// Redis 只认 SCHEDULER.redis_*（原先重复的顶层 REDIS 段已删除）；只写 host 时补默认端口
	cfg.Scheduler.RedisAddr = normalizeRedisAddr(cfg.Scheduler.RedisAddr)
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err == nil {
		if _, ok := raw["REDIS"]; ok {
			log.Printf("[config] 顶层 REDIS 段已废弃，本次启动已忽略：Redis 统一由 SCHEDULER.redis_addr / redis_password / redis_db 配置，请从 %s 删除该段", configFileName())
		}
	}
	return &cfg, nil
}

// effectiveMaxOpenConns 返回实际生效的 PG 最大连接数。
// 配置里没写（<=0）时 db 包会退回自己的默认值，这里保持一致，
// 否则启动日志与「并发 vs 连接池」校验会拿 0 当真实值。
func effectiveMaxOpenConns(configured int) int {
	if configured > 0 {
		return configured
	}
	return dbpkg.DefaultMaxOpenConns
}

// normalizeRedisAddr 规整 SCHEDULER.redis_addr：去空格、缺端口时补 6379。
// 支持 "10.1.2.3"、"10.1.2.3:6379"、"redis.internal"、"::1"、"[::1]:6379"；
// 空值原样返回（表示不启用 Redis，调度器/限流/分布式锁自动降级为单机模式）。
func normalizeRedisAddr(addr string) string {
	addr = strings.TrimSuffix(strings.TrimSpace(addr), ":") // 容错 "host:" 这类笔误
	if addr == "" {
		return ""
	}
	// 多个冒号且没有方括号 => IPv6 字面量，必须包起来才能带端口
	if strings.Count(addr, ":") > 1 && !strings.Contains(addr, "]") {
		return "[" + addr + "]:6379"
	}
	if _, port, err := net.SplitHostPort(addr); err != nil || port == "" {
		return addr + ":6379"
	}
	return addr
}

// ensureAgentDir 在启动时确保 agent 产物目录存在（默认 ./agent，agent 源码已迁移至该目录，
// 支持镜像内在线编译），从已有源目录（旧布局 ../agent，可用 CMDB_AGENT_SOURCE_DIR 覆盖）按需引导(copy-if-absent)预编译产物，
// 生成 VERSION 占位（若缺失），把绝对路径写回 local_config.yaml 的顶层 AGENT_DIR 键，
// 并导出到环境变量 CMDB_AGENT_DIR 供 handlers 读取，从而解除对相对路径/CWD 的依赖。
func ensureAgentDir(cfg *Config) {
	dir := strings.TrimSpace(cfg.AgentDir)
	if dir == "" {
		dir = "agent" // 与 logs 目录一致：由 cmdb-server 在工作目录下初始化 ./agent
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	if err := os.MkdirAll(abs, 0755); err != nil {
		logging.Logf("CMDB", "创建 agent 目录失败: %v", err)
		return
	}
	cfg.AgentDir = abs
	os.Setenv("CMDB_AGENT_DIR", abs)

	// 若本目录还没有任何 agent 二进制，尝试从源目录引导已有产物
	// （agent 已迁移至 cmdb-server/agent：目标目录自带源码与 VERSION；旧布局 ../agent 仍兼容）
	bootstrapAgentArtifacts(abs)

	verPath := filepath.Join(abs, "VERSION")
	if _, err := os.Stat(verPath); os.IsNotExist(err) {
		if err := os.WriteFile(verPath, []byte("1.0.0\n"), 0644); err != nil {
			logging.Logf("CMDB", "写入 agent VERSION 失败: %v", err)
		}
	}

	if err := writeConfigAgentDir(configFileName(), abs); err != nil {
		logging.Logf("CMDB", "写入 AGENT_DIR 到 %s 失败: %v", configFileName(), err)
	} else {
		logging.Logf("CMDB", "agent 产物目录: %s", abs)
	}
}

// bootstrapAgentArtifacts 在目标目录尚无 cmdb-agent-* 二进制时，从源目录按需拷贝
// VERSION / configs/agent.yaml / cmdb-agent-* （含 .version）到目标目录，已存在的文件不覆盖。
func bootstrapAgentArtifacts(dstDir string) {
	if hasAgentBinary(dstDir) {
		return
	}
	cwd, _ := os.Getwd()
	srcDir := strings.TrimSpace(os.Getenv("CMDB_AGENT_SOURCE_DIR"))
	if srcDir == "" {
		srcDir = filepath.Join(cwd, "..", "agent")
	}
	srcAbs, _ := filepath.Abs(srcDir)
	if srcAbs == dstDir {
		return
	}
	if _, err := os.Stat(srcAbs); err != nil {
		return // 源目录不存在（如纯二进制生产部署），跳过
	}
	moved := 0
	if copyFileIfAbsent(filepath.Join(srcAbs, "VERSION"), filepath.Join(dstDir, "VERSION"), false) {
		moved++
	}
	copyFileIfAbsent(filepath.Join(srcAbs, "configs", "agent.yaml"), filepath.Join(dstDir, "configs", "agent.yaml"), false)
	if entries, err := os.ReadDir(srcAbs); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasPrefix(e.Name(), "cmdb-agent-") {
				continue
			}
			if copyFileIfAbsent(filepath.Join(srcAbs, e.Name()), filepath.Join(dstDir, e.Name()), true) {
				moved++
			}
			copyFileIfAbsent(filepath.Join(srcAbs, e.Name()+".version"), filepath.Join(dstDir, e.Name()+".version"), false)
		}
	}
	if moved > 0 {
		logging.Logf("CMDB", "已从源目录引导 %d 个 agent 产物: %s -> %s", moved, srcAbs, dstDir)
	}
}

// hasAgentBinary 判断目录内是否已存在 cmdb-agent-* 二进制。
func hasAgentBinary(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "cmdb-agent-") && !strings.HasSuffix(e.Name(), ".version") {
			return true
		}
	}
	return false
}

// copyFileIfAbsent 源存在且目标不存在时拷贝，返回是否实际写入；exec=true 时赋予可执行权限。
func copyFileIfAbsent(src, dst string, exec bool) bool {
	if _, err := os.Stat(dst); err == nil {
		return false
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return false
	}
	mode := os.FileMode(0644)
	if exec {
		mode = 0755
	}
	return os.WriteFile(dst, data, mode) == nil
}

// writeConfigAgentDir 就地更新 local_config.yaml 顶层 AGENT_DIR 键（保留其它内容与注释），值已相同时跳过写入。
func writeConfigAgentDir(configPath, abs string) error {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	content := string(data)
	newLine := `AGENT_DIR: "` + abs + `"`
	lines := strings.Split(content, "\n")
	for i, ln := range lines {
		if !strings.HasPrefix(ln, "AGENT_DIR:") {
			continue
		}
		cur := strings.TrimSpace(strings.SplitN(ln, ":", 2)[1])
		cur = strings.Trim(cur, `"`)
		if cur == abs {
			return nil // 已是目标值，无需改动
		}
		lines[i] = newLine
		return os.WriteFile(configPath, []byte(strings.Join(lines, "\n")), 0644)
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += "\n# Agent 产物目录（cmdb-agent 二进制 / VERSION / 配置模板存放路径），启动时自动维护\n" + newLine + "\n"
	return os.WriteFile(configPath, []byte(content), 0644)
}

type SessionUser struct {
	ID       string
	Username string
}

func lookupSessionPG(ctx context.Context, token string) (userID, username string, err error) {
	err = handlers.DB.QueryRowContext(ctx, `
		SELECT u.id, u.username FROM auth_sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token = $1 AND s.expires_at > NOW()
	`, token).Scan(&userID, &username)
	return
}

func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/swagger/") && !strings.HasSuffix(r.URL.Path, "doc.json") {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/api/auth/login" || r.URL.Path == "/api/auth/ark/login" || r.URL.Path == "/api/auth/register" || r.URL.Path == "/api/auth/check-first-use" || r.URL.Path == "/api/auth/login-config" || r.URL.Path == "/api/config/runtime" {
			next.ServeHTTP(w, r)
			return
		}
		// 品牌图片读取：登录页未登录时也要显示 Logo / 站点图标，故跳过会话认证（仅 GET 读取，上传仍走鉴权）。
		if strings.HasPrefix(r.URL.Path, "/api/brand-images/files/") {
			next.ServeHTTP(w, r)
			return
		}
		// Agent API: heartbeat和report不需要用户认证
		if r.URL.Path == "/api/agents/heartbeat" || r.URL.Path == "/api/agents/report" {
			next.ServeHTTP(w, r)
			return
		}
		// Agent 卸载上报：由 Agent 自我销毁前回调，复用与心跳一致的免用户认证策略
		if r.URL.Path == "/api/agents/uninstall-report" {
			next.ServeHTTP(w, r)
			return
		}
		// Agent download: 下载接口不需要用户认证
		if r.URL.Path == "/api/agents/download" || r.URL.Path == "/api/agents/config" || r.URL.Path == "/api/agents/version/latest" || r.URL.Path == "/api/agents/config/content" {
			next.ServeHTTP(w, r)
			return
		}
		// 调度器同步内部接口：跳过用户会话认证，但必须携带 X-Internal-Token
		// （由 internalOnly 中间件校验，见 redisSyncHandler/redisRemoveHandler 注册处）。
		if r.URL.Path == "/api/redis/sync-task" || r.URL.Path == "/api/redis/remove-task" {
			next.ServeHTTP(w, r)
			return
		}
		// Proxy routes: forward auth header to downstream services, skip CMDB session check
		// NOTE: Only include paths that are PURELY proxied (no explicit Go handler).
		// Paths like /api/hosts, /api/inspect-tasks have explicit Go route
		// handlers with WithPermission wrappers and MUST NOT be skipped here.
		// 历史教训：/api/redis/ 前缀曾在此列表中，导致其下注册的 Go 处理器被匿名放行。
		// 历史教训2：/api/graph/query、/api/graph/chain-query 曾在此列表中，但对应 Go 处理器
		// 从未注册路由；现已改为原生处理器 + WithPermission，必须走会话认证。
		proxyPrefixes := []string{
			"/socket.io",
		}
		for _, p := range proxyPrefixes {
			if strings.HasPrefix(r.URL.Path, p) {
				next.ServeHTTP(w, r)
				return
			}
		}

		//数据上报 内存 当前500MB
		r.Body = http.MaxBytesReader(w, r.Body, 500<<20)

		auth := r.Header.Get("Authorization")
		token := ""
		if strings.HasPrefix(auth, "Bearer ") {
			token = strings.TrimPrefix(auth, "Bearer ")
		}
		if token == "" {
			token = r.Header.Get("x-auth-token")
		}
		if token == "" {
			token = r.URL.Query().Get("access_token")
		}
		if token == "" {
			token = r.URL.Query().Get("token")
		}
		if token == "" {
			http.Error(w, `{"error":"未登录或登录已失效"}`, http.StatusUnauthorized)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		userID, username, err := lookupSessionPG(ctx, token)
		if err != nil {
			http.Error(w, `{"error":"未登录或登录已失效"}`, http.StatusUnauthorized)
			return
		}
		r.Header.Set("X-User-ID", userID)
		r.Header.Set("X-Username", username)
		next.ServeHTTP(w, r)
	})
}

type keepAliveDialer struct {
	keepAlive time.Duration
}

func (d *keepAliveDialer) Dial(network, addr string) (net.Conn, error) {
	return d.DialTimeout(network, addr, 10*time.Second)
}

func (d *keepAliveDialer) DialTimeout(network, addr string, timeout time.Duration) (net.Conn, error) {
	conn, err := net.DialTimeout(network, addr, timeout)
	if err != nil {
		return nil, err
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		tcp.SetKeepAlive(true)
		tcp.SetKeepAlivePeriod(d.keepAlive)
	}
	return conn, nil
}

func initPostgres(cfg *PGConfig) error {
	dbName := cfg.Database
	if dbName == "" {
		dbName = "lx_ai_cmdb"
	}

	// Validate database name to prevent SQL injection
	if err := validateDBName(dbName); err != nil {
		return fmt.Errorf("invalid database name: %w", err)
	}

	dsn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=postgres sslmode=disable",
		cfg.Addr, cfg.Port, cfg.Username, cfg.Password)
	tmp, err := sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("connect pg: %w", err)
	}
	var exists int
	// 用 COUNT(*) 保证恒有一行返回：原写法 SELECT 1 ... 在库不存在时返回 ErrNoRows，
	// 导致 err != nil 跳过自动建库，首次连接全新库时启动失败
	err = tmp.QueryRow("SELECT COUNT(*) FROM pg_database WHERE datname = $1", dbName).Scan(&exists)
	if err == nil && exists == 0 {
		// Use identifier quoting for CREATE DATABASE
		escapedDBName := fmt.Sprintf("%q", dbName)
		_, err = tmp.Exec(fmt.Sprintf("CREATE DATABASE %s ENCODING 'UTF8'", escapedDBName))
		if err != nil {
			tmp.Close()
			return fmt.Errorf("create db %s: %w", dbName, err)
		}
	}
	tmp.Close()

	// 强制使用Asia/Shanghai时区 (UTC+8)
	handlers.TimezoneOffset = "Asia/Shanghai"

	handlers.DB, err = dbpkg.Connect(dbpkg.Config{
		Host:            cfg.Addr,
		Port:            cfg.Port,
		Username:        cfg.Username,
		Password:        cfg.Password,
		Database:        dbName,
		MaxOpenConns:    cfg.MaxOpenConns,
		MaxIdleConns:    cfg.MaxIdleConns,
		ConnMaxLifetime: cfg.ConnMaxLifetime,
		ConnMaxIdleTime: cfg.ConnMaxIdleTime,
		Timezone:        "Asia/Shanghai",
		ApplicationName: "cmdb",
	})
	if err != nil {
		return fmt.Errorf("connect %s: %w", dbName, err)
	}
	scriptdeps.DB = handlers.DB
	chunkupload.DB = handlers.DB

	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS model_settings (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			model_id TEXT NOT NULL,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			category TEXT DEFAULT '',
			fields JSONB DEFAULT '[]',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(user_id, model_id),
			UNIQUE(user_id, name)
		)
	`)
	if err != nil {
		return fmt.Errorf("create model_settings: %w", err)
	}
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS category TEXT DEFAULT ''`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS category_l1 TEXT DEFAULT ''`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS category_l3 TEXT DEFAULT ''`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS approval_enabled BOOLEAN DEFAULT FALSE`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS approver_ids JSONB DEFAULT '[]'`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS is_hidden BOOLEAN DEFAULT FALSE`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS auto_match_enabled BOOLEAN DEFAULT FALSE`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS auto_match_cron TEXT DEFAULT '0 */2 * * *'`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS auto_match_last_run_at TIMESTAMPTZ`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS auto_match_last_status TEXT DEFAULT ''`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS auto_match_last_error TEXT DEFAULT ''`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS null_alert BOOLEAN DEFAULT FALSE`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS null_alert_fields JSONB DEFAULT '[]'`)
	// 历史数据里 null_alert_fields 可能是 SQL NULL 或 JSONB 的 null，都不是数组。
	// 依赖它是数组的 SQL（按字段名摘空值告警配置）一旦读到就会报 22023 并把整个事务打成
	// aborted（后续全是 25P02）。这里启动时统一归一成数组，与写入侧保持一致。
	handlers.DB.Exec(`UPDATE model_settings SET null_alert_fields = '[]'::jsonb WHERE null_alert_fields IS NULL OR jsonb_typeof(null_alert_fields) <> 'array'`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS null_alert_mode VARCHAR(20) DEFAULT 'repeat'`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS null_alert_interval_hours INT DEFAULT 24`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS null_alert_last_sent_at TIMESTAMPTZ`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS notify_config_ids JSONB DEFAULT '[]'`)
	handlers.DB.Exec(`ALTER TABLE model_settings ADD COLUMN IF NOT EXISTS inherited_from JSONB DEFAULT '[]'`)
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS model_instances (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			model_definition_id TEXT NOT NULL,
			data JSONB DEFAULT '{}',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create model_instances: %w", err)
	}
	_, err = handlers.DB.Exec(`
		CREATE INDEX IF NOT EXISTS idx_model_instances_user_model
		ON model_instances(user_id, model_definition_id)
	`)
	if err != nil {
		return fmt.Errorf("create index model_instances: %w", err)
	}
	handlers.DB.Exec(`ALTER TABLE model_instances ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ DEFAULT NOW()`)
	handlers.DB.Exec(`ALTER TABLE model_instances ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ DEFAULT NOW()`)

	// Instance routing index (replaces model_instances for UUID lookups)
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS model_instance_index (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			model_definition_id TEXT NOT NULL
		)
	`)
	if err != nil {
		return fmt.Errorf("create model_instance_index: %w", err)
	}
	_, err = handlers.DB.Exec(`
		CREATE INDEX IF NOT EXISTS idx_model_instance_index_user
		ON model_instance_index(user_id)
	`)
	if err != nil {
		return fmt.Errorf("create index model_instance_index: %w", err)
	}
	// 高频路径都按模型取实例清单（删除全部、看板统计、批量删除反查），必须有自己的索引
	_, err = handlers.DB.Exec(`
		CREATE INDEX IF NOT EXISTS idx_model_instance_index_model
		ON model_instance_index(model_definition_id)
	`)
	if err != nil {
		return fmt.Errorf("create index model_instance_index model: %w", err)
	}

	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			password TEXT NOT NULL,
			created_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create users: %w", err)
	}
	handlers.DB.Exec(`ALTER TABLE users ADD COLUMN IF NOT EXISTS is_disabled BOOLEAN DEFAULT FALSE`)
	// 个人导航样式偏好：'' = 跟随全局默认（NAVIGATIONBAR_STYLE），sidebar / launchpad 为用户个人覆盖
	handlers.DB.Exec(`ALTER TABLE users ADD COLUMN IF NOT EXISTS nav_style TEXT DEFAULT ''`)
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS auth_sessions (
			token TEXT NOT NULL PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id),
			expires_at TIMESTAMPTZ NOT NULL,
			created_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create auth_sessions: %w", err)
	}
	_, err = handlers.DB.Exec(`
		CREATE INDEX IF NOT EXISTS idx_auth_sessions_expires
		ON auth_sessions(expires_at)
	`)
	if err != nil {
		return fmt.Errorf("create index auth_sessions: %w", err)
	}
	// ---- Express-server tables ----
	tables := []string{
		`CREATE TABLE IF NOT EXISTS workflows (
			id TEXT PRIMARY KEY, user_id TEXT REFERENCES users(id),
			name TEXT NOT NULL, description TEXT DEFAULT '',
			nodes JSONB DEFAULT '[]', connections JSONB DEFAULT '[]',
			created_at TIMESTAMPTZ DEFAULT NOW(), updated_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS executions (
			id TEXT PRIMARY KEY, workflow_id TEXT NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
			status TEXT DEFAULT 'pending', input JSONB DEFAULT '{}',
			output JSONB DEFAULT '{}', node_results JSONB DEFAULT '{}',
			error TEXT DEFAULT '', started_at TIMESTAMPTZ DEFAULT NOW(),
			finished_at TIMESTAMPTZ, duration_ms INTEGER DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS scheduled_tasks (
			id TEXT PRIMARY KEY, user_id TEXT REFERENCES users(id),
			workflow_id TEXT NOT NULL, name TEXT NOT NULL,
			cron_expr TEXT NOT NULL, type TEXT DEFAULT 'workflow',
			script_id TEXT, input JSONB DEFAULT '{}',
			enabled BOOLEAN DEFAULT TRUE,
			last_run_at TIMESTAMPTZ, next_run_at TIMESTAMPTZ,
			last_status TEXT DEFAULT '', last_error TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(), updated_at TIMESTAMPTZ DEFAULT NOW())`,
		`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS script_version_id TEXT DEFAULT ''`,
		`CREATE TABLE IF NOT EXISTS task_executions (
			id TEXT PRIMARY KEY, task_id TEXT NOT NULL REFERENCES scheduled_tasks(id) ON DELETE CASCADE,
			type TEXT DEFAULT 'workflow', ref_name TEXT DEFAULT '',
			resource_name TEXT DEFAULT '',
			status TEXT DEFAULT 'running', input JSONB DEFAULT '{}',
			output JSONB DEFAULT '{}', error TEXT DEFAULT '',
			started_at TIMESTAMPTZ DEFAULT NOW(), finished_at TIMESTAMPTZ,
			duration_ms INTEGER DEFAULT 0)`,
		`DROP TABLE IF EXISTS chat_histories CASCADE`,
		`CREATE TABLE IF NOT EXISTS scripts (
			id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id),
			name TEXT NOT NULL, type TEXT DEFAULT 'python',
			content TEXT DEFAULT '', description TEXT DEFAULT '',
			debug_status TEXT DEFAULT '未通过',
			created_at TIMESTAMPTZ DEFAULT NOW(), updated_at TIMESTAMPTZ DEFAULT NOW())`,
		`ALTER TABLE scripts ADD COLUMN IF NOT EXISTS category TEXT DEFAULT '工具'`,
		`ALTER TABLE scripts ADD COLUMN IF NOT EXISTS input_params TEXT DEFAULT '[]'`,
		`ALTER TABLE scripts ADD COLUMN IF NOT EXISTS output_params TEXT DEFAULT '[]'`,
		`ALTER TABLE scripts ADD COLUMN IF NOT EXISTS is_hidden BOOLEAN DEFAULT FALSE`,
		`ALTER TABLE scripts ADD COLUMN IF NOT EXISTS deps TEXT DEFAULT '[]'`,
		`CREATE TABLE IF NOT EXISTS script_dep_files (
			id TEXT PRIMARY KEY,
			script_id TEXT NOT NULL REFERENCES scripts(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			content BYTEA NOT NULL,
			size BIGINT DEFAULT 0,
			created_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE INDEX IF NOT EXISTS idx_script_dep_files_script ON script_dep_files(script_id)`,
		`CREATE TABLE IF NOT EXISTS script_versions (
			id TEXT PRIMARY KEY,
			script_id TEXT NOT NULL REFERENCES scripts(id) ON DELETE CASCADE,
			version TEXT NOT NULL, name TEXT NOT NULL, type TEXT DEFAULT 'python',
			content TEXT DEFAULT '', description TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE INDEX IF NOT EXISTS idx_script_versions_script_id ON script_versions(script_id, created_at)`,
		// 版本快照必须带上参数配置：scripts 表的 input_params/output_params 只存最新一份，
		// 不进版本表的话，「只改参数」生成的版本与原版本 content 完全相同、无从回溯，
		// 恢复旧版本时也会把当前参数留在改过的代码上。
		// 不给 DEFAULT '[]'：存量版本行保持 NULL，接口层返回空串，
		// 前端据此区分「这一版明确没有参数('[]')」与「这一版根本没记录参数（旧数据）」，
		// 恢复旧版本时后者会保留当前参数而不是把参数清空。
		`ALTER TABLE script_versions ADD COLUMN IF NOT EXISTS input_params TEXT`,
		`ALTER TABLE script_versions ADD COLUMN IF NOT EXISTS output_params TEXT`,
		`CREATE TABLE IF NOT EXISTS linxi_chat_sessions (
			id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id),
			title TEXT NOT NULL,
			created_at TIMESTAMPTZ DEFAULT NOW(), updated_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS linxi_chat_messages (
			id TEXT PRIMARY KEY, session_id TEXT NOT NULL REFERENCES linxi_chat_sessions(id) ON DELETE CASCADE,
			user_id TEXT NOT NULL REFERENCES users(id),
			role TEXT NOT NULL, content TEXT DEFAULT '', thought TEXT DEFAULT '',
			status TEXT DEFAULT 'done',
			created_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS model_usage (
			id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id),
			model TEXT NOT NULL,
			prompt_tokens INTEGER DEFAULT 0, completion_tokens INTEGER DEFAULT 0,
			total_tokens INTEGER DEFAULT 0, source TEXT DEFAULT 'chat',
			created_at TIMESTAMPTZ DEFAULT NOW())`,
		`DROP TABLE IF EXISTS skills CASCADE`,
		`DROP TABLE IF EXISTS skill_files CASCADE`,
		`DROP TABLE IF EXISTS skill_embeddings CASCADE`,
		`DROP TABLE IF EXISTS skill_dev_messages CASCADE`,
		`DROP TABLE IF EXISTS skill_dev_sessions CASCADE`,
		`CREATE TABLE IF NOT EXISTS inspection_history (
			id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id),
			host_id TEXT NOT NULL, host_name TEXT DEFAULT '', host_ip TEXT DEFAULT '',
			status TEXT DEFAULT 'completed', output JSONB DEFAULT '{}',
			error TEXT DEFAULT '', analysis TEXT DEFAULT '',
			started_at TIMESTAMPTZ DEFAULT NOW(), finished_at TIMESTAMPTZ DEFAULT NOW(),
			duration_ms INTEGER DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS ssh_execution_history (
			id TEXT PRIMARY KEY, user_id TEXT REFERENCES users(id),
			host_id TEXT DEFAULT '', host_name TEXT DEFAULT '', host_ip TEXT DEFAULT '',
			username TEXT DEFAULT '', platform_user TEXT DEFAULT '',
			command TEXT NOT NULL, executed_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS data_validity_rules (
			id TEXT PRIMARY KEY, user_id TEXT DEFAULT '',
			name TEXT NOT NULL, model_id TEXT NOT NULL, model_name TEXT DEFAULT '',
			check_field TEXT NOT NULL, validation_type TEXT DEFAULT 'not_null',
			validation_config JSONB DEFAULT '{}', cron_expr TEXT DEFAULT '',
			enabled BOOLEAN DEFAULT TRUE,
			last_run_at TIMESTAMPTZ, last_status TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(), updated_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS data_validity_check_results (
			id TEXT PRIMARY KEY, rule_id TEXT NOT NULL REFERENCES data_validity_rules(id) ON DELETE CASCADE,
			checked_at TIMESTAMPTZ DEFAULT NOW(),
			total_count INTEGER DEFAULT 0, valid_count INTEGER DEFAULT 0,
			invalid_count INTEGER DEFAULT 0,
			failed_instances JSONB DEFAULT '[]', duration_ms INTEGER DEFAULT 0)`,
		// 时效白名单：命中的实例不参与 data_validity_rules 的时效判定，
		// 巡检既不会把 status 置 false，也不会把它算进无效计数。
		`CREATE TABLE IF NOT EXISTS data_validity_whitelist (
			id TEXT PRIMARY KEY, user_id TEXT DEFAULT '',
			model_definition_id TEXT NOT NULL, instance_id TEXT NOT NULL,
			username TEXT DEFAULT '', reason TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE (model_definition_id, instance_id))`,
		`CREATE TABLE IF NOT EXISTS impact_relations (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			source_instance_id TEXT NOT NULL,
			source_model_definition_id TEXT NOT NULL,
			source_label TEXT NOT NULL DEFAULT '',
			relation_field_name TEXT NOT NULL,
			relation_field_label TEXT NOT NULL DEFAULT '',
			relation_type TEXT NOT NULL DEFAULT '',
			target_instance_id TEXT NOT NULL,
			target_model_definition_id TEXT NOT NULL,
			target_label TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS asset_discovery_categories (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			logo TEXT DEFAULT '🔍',
			description TEXT DEFAULT '',
			user_id TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW())`,
	}
	for _, ddl := range tables {
		if _, err := handlers.DB.Exec(ddl); err != nil {
			return fmt.Errorf("create table: %w", err)
		}
	}
	if err := scriptdeps.BackfillFromDisk(); err != nil {
		log.Printf("[warn] script deps backfill failed: %v", err)
	}
	handlers.DB.Exec(`ALTER TABLE ssh_execution_history ALTER COLUMN user_id DROP NOT NULL`)
	handlers.DB.Exec(`ALTER TABLE inspection_history ALTER COLUMN user_id DROP NOT NULL`)
	handlers.DB.Exec(`ALTER TABLE inspection_history DROP CONSTRAINT IF EXISTS inspection_history_user_id_fkey`)
	handlers.DB.Exec(`ALTER TABLE data_validity_rules DROP CONSTRAINT IF EXISTS data_validity_rules_user_id_fkey`)
	handlers.DB.Exec(`ALTER TABLE data_validity_rules ADD COLUMN IF NOT EXISTS shard_id INTEGER DEFAULT 0`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_data_validity_rules_shard_enabled ON data_validity_rules(shard_id, enabled)`)
	handlers.DB.Exec(`ALTER TABLE data_validity_check_results ADD COLUMN IF NOT EXISTS status TEXT DEFAULT ''`)

	// ---- Async Jobs (must be before compliance DDL) ----
	for _, ddl := range handlers.AsyncJobsTableDDL() {
		if _, err := handlers.DB.Exec(ddl); err != nil {
			return fmt.Errorf("create async_jobs: %w", err)
		}
	}
	handlers.MigrateAsyncJobs()

	for _, ddl := range handlers.ComplianceCheckDDL() {
		if _, err := handlers.DB.Exec(ddl); err != nil {
			log.Printf("compliance DDL: %v", err)
		}
	}

	// ---- 自动匹配执行历史表 ----
	for _, ddl := range handlers.AutoMatchRunDDL() {
		if _, err := handlers.DB.Exec(ddl); err != nil {
			log.Printf("auto-match run DDL: %v", err)
		}
	}

	// ---- CMDB instance change audit table ----
	for _, ddl := range handlers.InstanceChangeDDL() {
		if _, err := handlers.DB.Exec(ddl); err != nil {
			log.Printf("instance change DDL: %v", err)
		}
	}

	// ---- scheduled_tasks migration: add shard, lock, retry, priority fields ----
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS shard_id INTEGER DEFAULT 0`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS status TEXT DEFAULT 'pending'`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS locked_by TEXT DEFAULT ''`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS locked_at TIMESTAMPTZ`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS lock_expires_at TIMESTAMPTZ`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS retry_count INTEGER DEFAULT 0`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS max_retries INTEGER DEFAULT 3`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS concurrency_key TEXT DEFAULT ''`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS priority INTEGER DEFAULT 0`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS target_hosts JSONB DEFAULT '[]'`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS exec_mode TEXT DEFAULT 'local'`)
	handlers.DB.Exec(`ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS target_agents JSONB DEFAULT '[]'`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_scheduled_tasks_shard_status ON scheduled_tasks(shard_id, status, next_run_at)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_scheduled_tasks_lock_expires ON scheduled_tasks(lock_expires_at) WHERE status = 'running'`)
	// 到期任务轮扫的取数条件：分片 + 到期时间（enabled/status 作为部分索引谓词缩小体积，
	// 否则每台机器每 60 秒都要扫全表；任务数几十条时看不出差别，上千条后开始明显）
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_scheduled_tasks_due
		ON scheduled_tasks(shard_id, next_run_at)
		WHERE enabled = TRUE AND (status IS NULL OR status = 'pending' OR status = 'failed')`)
	// 执行历史的两类查询都按 task_id 过滤/关联：任务级结果记录、历史列表 JOIN、批量删除。
	// task_executions 会随任务数线性增长，没有这个索引时历史页最先变慢。
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_task_executions_task_started ON task_executions(task_id, started_at DESC)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_data_validity_rules_shard ON data_validity_rules(shard_id, enabled, cron_expr)`)

	// ---- agent binaries: 多实例共享存储（二进制入库，避免 nginx 负载均衡下上传/下载命中不同节点）----
	if _, err := handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_binaries (
			os TEXT NOT NULL,
			arch TEXT NOT NULL,
			version TEXT NOT NULL DEFAULT '',
			content BYTEA NOT NULL,
			size BIGINT NOT NULL DEFAULT 0,
			uploaded_by TEXT NOT NULL DEFAULT '',
			uploaded_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (os, arch)
		)`); err != nil {
		return fmt.Errorf("create table agent_binaries: %w", err)
	}
	if _, err := handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`); err != nil {
		return fmt.Errorf("create table agent_meta: %w", err)
	}

	// ---- agent 分片续传上传暂存（大文件分块入库，页面刷新/断线后可续传，命中任意节点均可恢复）----
	if _, err := handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_binary_upload_sessions (
			id TEXT PRIMARY KEY,
			os TEXT NOT NULL,
			arch TEXT NOT NULL,
			version TEXT NOT NULL DEFAULT '',
			version_provided BOOLEAN NOT NULL DEFAULT FALSE,
			size BIGINT NOT NULL DEFAULT 0,
			chunk_size INT NOT NULL DEFAULT 0,
			total_chunks INT NOT NULL DEFAULT 0,
			uploaded_by TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'uploading',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`); err != nil {
		return fmt.Errorf("create table agent_binary_upload_sessions: %w", err)
	}
	if _, err := handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_binary_upload_chunks (
			upload_id TEXT NOT NULL,
			seq INT NOT NULL,
			content BYTEA NOT NULL,
			size INT NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (upload_id, seq)
		)`); err != nil {
		return fmt.Errorf("create table agent_binary_upload_chunks: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_agent_upload_chunks_upload ON agent_binary_upload_chunks(upload_id)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_agent_upload_sessions_created ON agent_binary_upload_sessions(created_at)`)

	// ---- 通用大文件分片续传暂存（scope 区分用途，当前用于工具库三方依赖）----
	// 网关（Nginx client_max_body_size）会拦截超大单请求体，切成小分片后每个请求都远低于限制，
	// 且会话与分片都落在 Postgres，多节点负载均衡下任意节点都能续传。
	if _, err := handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS upload_sessions (
			id TEXT PRIMARY KEY,
			scope TEXT NOT NULL,
			target_id TEXT NOT NULL DEFAULT '',
			filename TEXT NOT NULL DEFAULT '',
			size BIGINT NOT NULL DEFAULT 0,
			chunk_size INT NOT NULL DEFAULT 0,
			total_chunks INT NOT NULL DEFAULT 0,
			uploaded_by TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'uploading',
			meta JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`); err != nil {
		return fmt.Errorf("create table upload_sessions: %w", err)
	}
	if _, err := handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS upload_chunks (
			upload_id TEXT NOT NULL,
			seq INT NOT NULL,
			content BYTEA NOT NULL,
			size INT NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (upload_id, seq)
		)`); err != nil {
		return fmt.Errorf("create table upload_chunks: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_upload_chunks_upload ON upload_chunks(upload_id)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_upload_sessions_scope_updated ON upload_sessions(scope, status, updated_at)`)

	// ---- Linxi Chat Indexes ----
	_, err = handlers.DB.Exec(`
		CREATE INDEX IF NOT EXISTS idx_linxi_sessions_user_updated
		ON linxi_chat_sessions(user_id, updated_at DESC)
	`)
	if err != nil {
		return fmt.Errorf("create index linxi_sessions: %w", err)
	}
	_, err = handlers.DB.Exec(`
		CREATE INDEX IF NOT EXISTS idx_linxi_messages_session_user_created
		ON linxi_chat_messages(session_id, user_id, created_at ASC)
	`)
	if err != nil {
		return fmt.Errorf("create index linxi_messages: %w", err)
	}
	_, err = handlers.DB.Exec(`
		CREATE INDEX IF NOT EXISTS idx_linxi_messages_user_id
		ON linxi_chat_messages(user_id)
	`)
	if err != nil {
		return fmt.Errorf("create index linxi_messages_user: %w", err)
	}

	// ---- Hosts ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS hosts (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			ip_address TEXT NOT NULL,
			port INTEGER DEFAULT 22,
			username TEXT NOT NULL,
			auth_type TEXT DEFAULT 'password',
			password TEXT DEFAULT '',
			private_key TEXT DEFAULT '',
			description TEXT DEFAULT '',
			tags TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create hosts: %w", err)
	}
	handlers.DB.Exec(`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS tags TEXT DEFAULT ''`)
	handlers.DB.Exec(`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS key_passphrase TEXT DEFAULT ''`)
	handlers.DB.Exec(`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS host_type TEXT DEFAULT 'linux'`)

	// ---- Agents (CMDB Agent管理) ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agents (
			id TEXT PRIMARY KEY,
			agent_id TEXT NOT NULL UNIQUE,
			hostname TEXT NOT NULL DEFAULT '',
			ip TEXT NOT NULL DEFAULT '',
			os TEXT NOT NULL DEFAULT '',
			os_version TEXT DEFAULT '',
			arch TEXT DEFAULT '',
			agent_version TEXT DEFAULT '',
			status TEXT DEFAULT 'offline',
			last_heartbeat TIMESTAMPTZ,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create agents: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_agents_agent_id ON agents(agent_id)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_agents_status ON agents(status)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_agents_last_heartbeat ON agents(last_heartbeat)`)
	handlers.DB.Exec(`ALTER TABLE agents ADD COLUMN IF NOT EXISTS pending_update BOOLEAN DEFAULT FALSE`)
	handlers.DB.Exec(`ALTER TABLE agents ADD COLUMN IF NOT EXISTS device_id INTEGER DEFAULT 0`)
	// pending_uninstall: 标记正在卸载中，前端据此显示“卸载中”样式，刷新页面不丢失
	handlers.DB.Exec(`ALTER TABLE agents ADD COLUMN IF NOT EXISTS pending_uninstall BOOLEAN DEFAULT FALSE`)

	// ---- Agent Update Logs (Agent更新日志) ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_update_logs (
			id TEXT PRIMARY KEY,
			agent_id TEXT NOT NULL,
			trigger_type TEXT NOT NULL DEFAULT 'manual',
			status TEXT NOT NULL DEFAULT 'pending',
			message TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			completed_at TIMESTAMPTZ
		)
	`)
	if err != nil {
		return fmt.Errorf("create agent_update_logs: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_update_logs_agent_id ON agent_update_logs(agent_id)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_update_logs_created_at ON agent_update_logs(created_at)`)

	// ---- Agent Uninstall Logs (Agent卸载日志) ----
	// 记录每次卸载的触发与结果；Agent 自我销毁后 agents 表记录会被删除，
	// 故此处冗余保存 hostname，保证卸载历史仍可查看。
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_uninstall_logs (
			id TEXT PRIMARY KEY,
			agent_id TEXT NOT NULL,
			hostname TEXT NOT NULL DEFAULT '',
			trigger_type TEXT NOT NULL DEFAULT 'manual',
			status TEXT NOT NULL DEFAULT 'pending',
			message TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			completed_at TIMESTAMPTZ
		)
	`)
	if err != nil {
		return fmt.Errorf("create agent_uninstall_logs: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_uninstall_logs_agent_id ON agent_uninstall_logs(agent_id)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_uninstall_logs_created_at ON agent_uninstall_logs(created_at)`)

	// ---- Agent Data Reports (Agent上报数据) ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_data_reports (
			id TEXT PRIMARY KEY,
			agent_id TEXT NOT NULL,
			hostname TEXT DEFAULT '',
			data JSONB DEFAULT '{}',
			created_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create agent_data_reports: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_agent_data_reports_agent ON agent_data_reports(agent_id, created_at DESC)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_agent_data_reports_created ON agent_data_reports(created_at)`)

	// ---- Agent Data Latest (每个 Agent 的最新一条上报快照) ----
	// 与 agent_data_reports 历史时序解耦：无论是否开启监控数据上传，都会 upsert 这一行，
	// 保证详情页的“系统信息/内存/磁盘/网络/用户注册字段”等当前值始终可显示。
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_data_latest (
			agent_id TEXT PRIMARY KEY,
			hostname TEXT DEFAULT '',
			data JSONB DEFAULT '{}',
			created_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create agent_data_latest: %w", err)
	}

	// ---- Agent Model Scripts (模型采集脚本：前端配置，心跳下发到 agent 的 models 目录) ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_model_scripts (
			id TEXT PRIMARY KEY,
			agent_id TEXT NOT NULL,
			model_definition_id TEXT NOT NULL,
			model_id TEXT NOT NULL DEFAULT '',
			model_name TEXT NOT NULL DEFAULT '',
			script_name TEXT NOT NULL,
			content TEXT NOT NULL DEFAULT '',
			enabled BOOLEAN NOT NULL DEFAULT TRUE,
			synced BOOLEAN NOT NULL DEFAULT FALSE,
			synced_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(agent_id, model_definition_id)
		)
	`)
	if err != nil {
		return fmt.Errorf("create agent_model_scripts: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_agent_model_scripts_agent ON agent_model_scripts(agent_id)`)

	// ---- Agent Fields (Agent上报的字段定义) ----
	handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_fields (
			agent_id TEXT PRIMARY KEY,
			fields JSONB DEFAULT '[]',
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)

	// ---- 定时清理旧数据（保留30天） ----
	go func() {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			_, _ = handlers.DB.Exec(`DELETE FROM agent_data_reports WHERE created_at < NOW() - INTERVAL '30 days'`)
		}
	}()

	// ---- Platform Configs ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS platform_configs (
			id TEXT PRIMARY KEY,
			config_key TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			value TEXT DEFAULT '',
			category TEXT DEFAULT 'general',
			description TEXT DEFAULT '',
			enabled BOOLEAN DEFAULT TRUE,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create platform_configs: %w", err)
	}

	// ---- Notification Configs ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS notification_configs (
			id TEXT PRIMARY KEY,
			config_type TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			enabled BOOLEAN DEFAULT FALSE,
			config JSONB DEFAULT '{}',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create notification_configs: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_notification_configs_type ON notification_configs(config_type)`)

	// ---- AI Graphs ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS ai_graphs (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			nodes JSONB DEFAULT '[]',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create ai_graphs: %w", err)
	}

	// ---- IDC Tables (migrated from graph-server) ----
	if err := handlers.InitIDCTables(); err != nil {
		log.Printf("warn: init idc tables: %v", err)
	}

	// ---- LLM Config (migrated from graph-server) ----
	if appConfig != nil {
		handlers.SetLLMConfig(appConfig.AIModel.BaseURL, appConfig.AIModel.APIKey, appConfig.AIModel.Model)
		handlers.SetSystemCmdbEnv(appConfig.ENV.CmdbEnv)
		handlers.SetFeishuConfig(handlers.FeishuConfig{
			AppID:         appConfig.Feishu.AppID,
			AppSecret:     appConfig.Feishu.AppSecret,
			ReceiveIDType: appConfig.Feishu.ReceiveIDType,
			ReceiveID:     appConfig.Feishu.ReceiveID,
		})
	}

	// ---- Nav & Module Management Tables ----
	for _, ddl := range handlers.NavModuleTablesDDL() {
		if _, err := handlers.DB.Exec(ddl); err != nil {
			log.Printf("warn: nav/module DDL: %v", err)
		}
	}
	if err := handlers.SeedDefaultNavModules(); err != nil {
		log.Printf("warn: seed nav modules: %v", err)
	}

	// ---- 运维工单（建表 + 工单分类种子；导航分类由管理员在「导航栏管理」自行添加）----
	if err := handlers.InitOpsWorkOrderTables(); err != nil {
		log.Printf("warn: init ops workorder tables: %v", err)
	}

	// ---- Internal Messages Tables ----
	if err := handlers.InitInternalMessagesTable(); err != nil {
		log.Printf("warn: init internal_messages table: %v", err)
	}

	// ---- Password Management Tables ----
	if err := handlers.InitPasswordsTable(); err != nil {
		log.Printf("warn: init password_entries table: %v", err)
	}

	// ---- Permission Tables ----
	permTables := []string{
		`CREATE TABLE IF NOT EXISTS permissions (
			id TEXT PRIMARY KEY,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			resource_type TEXT DEFAULT '',
			action TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS roles (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			description TEXT DEFAULT '',
			is_system BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS role_permissions (
			role_id TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
			permission_id TEXT NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
			PRIMARY KEY (role_id, permission_id))`,
		`CREATE TABLE IF NOT EXISTS user_roles (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			role_id TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
			PRIMARY KEY (user_id, role_id))`,
		`CREATE TABLE IF NOT EXISTS user_groups (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			description TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS user_group_members (
			group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			PRIMARY KEY (group_id, user_id))`,
		`CREATE TABLE IF NOT EXISTS user_group_roles (
			group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
			role_id TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
			PRIMARY KEY (group_id, role_id))`,
		// 用户直接授权的权限点（与角色权限点合并生效），独立建模避免与 resource_permissions 的 allow/deny 语义混用
		`CREATE TABLE IF NOT EXISTS user_direct_permissions (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			permission_id TEXT NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
			PRIMARY KEY (user_id, permission_id))`,
		`CREATE TABLE IF NOT EXISTS resource_permissions (
			id TEXT PRIMARY KEY,
			resource_type TEXT NOT NULL,
			resource_id TEXT NOT NULL,
			user_id TEXT DEFAULT '',
			group_id TEXT DEFAULT '',
			role_id TEXT DEFAULT '',
			permission_code TEXT NOT NULL,
			effect TEXT DEFAULT 'allow',
			created_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS data_scope_rules (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			model_id TEXT NOT NULL DEFAULT '*',
			target_type TEXT NOT NULL,
			target_id TEXT NOT NULL,
			scope_type TEXT NOT NULL,
			custom_conditions JSONB DEFAULT '[]',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW())`,
	}
	for _, ddl := range permTables {
		if _, err := handlers.DB.Exec(ddl); err != nil {
			return fmt.Errorf("create permission table: %w", err)
		}
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_resource_permissions_lookup ON resource_permissions(resource_type, resource_id, permission_code)`)
	handlers.DB.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS uq_resource_permissions_dedup ON resource_permissions(resource_type, resource_id, COALESCE(user_id,''), COALESCE(group_id,''), COALESCE(role_id,''), permission_code)`)
	_, err = handlers.DB.Exec(`
		CREATE INDEX IF NOT EXISTS idx_platform_configs_key ON platform_configs(config_key)
	`)
	if err != nil {
		return fmt.Errorf("create index platform_configs: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_data_validity_rules_enabled ON data_validity_rules(enabled)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_data_validity_check_results_rule ON data_validity_check_results(rule_id, checked_at)`)

	// ---- Remote Debug Tasks ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS remote_debug_tasks (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL DEFAULT '',
			script_id TEXT DEFAULT '',
			script_name TEXT DEFAULT '',
			script_type TEXT DEFAULT 'python',
			content TEXT DEFAULT '',
			host_ids JSONB DEFAULT '[]',
			host_results JSONB DEFAULT '[]',
			status TEXT DEFAULT 'running',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			finished_at TIMESTAMPTZ DEFAULT NULL
		)
	`)
	if err != nil {
		return fmt.Errorf("create remote_debug_tasks: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_remote_debug_tasks_status ON remote_debug_tasks(status)`)

	// ---- Agent Debug Tasks ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS agent_debug_tasks (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL DEFAULT '',
			script_id TEXT DEFAULT '',
			script_name TEXT DEFAULT '',
			script_type TEXT DEFAULT 'python',
			content TEXT DEFAULT '',
			agent_ids JSONB DEFAULT '[]',
			agent_results JSONB DEFAULT '[]',
			param_values JSONB DEFAULT '{}',
			status TEXT DEFAULT 'running',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			finished_at TIMESTAMPTZ DEFAULT NULL
		)
	`)
	if err != nil {
		return fmt.Errorf("create agent_debug_tasks: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_agent_debug_tasks_status ON agent_debug_tasks(status)`)

	// 添加 param_values 字段（如果不存在）
	var hasParamValues bool
	handlers.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_name='remote_debug_tasks' AND column_name='param_values')`).Scan(&hasParamValues)
	if !hasParamValues {
		handlers.DB.Exec(`ALTER TABLE remote_debug_tasks ADD COLUMN param_values JSONB DEFAULT '{}'`)
	}

	// ---- Debug Tasks ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS debug_tasks (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL DEFAULT '',
			script_id TEXT DEFAULT '',
			script_name TEXT DEFAULT '',
			script_type TEXT DEFAULT 'python',
			content TEXT DEFAULT '',
			input_params TEXT DEFAULT '{}',
			status TEXT DEFAULT 'running',
			output TEXT DEFAULT '',
			error TEXT DEFAULT '',
			return_code INTEGER DEFAULT NULL,
			started_at TIMESTAMPTZ DEFAULT NOW(),
			finished_at TIMESTAMPTZ DEFAULT NULL
		)
	`)
	if err != nil {
		return fmt.Errorf("create debug_tasks: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_debug_tasks_status ON debug_tasks(status)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_debug_tasks_script_id ON debug_tasks(script_id)`)
	handlers.DB.Exec(`ALTER TABLE debug_tasks ADD COLUMN IF NOT EXISTS input_params TEXT DEFAULT '{}'`)

	// ---- Inspect Tasks ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS inspect_tasks (
			id TEXT PRIMARY KEY,
			user_id TEXT DEFAULT '',
			host_id TEXT NOT NULL,
			host_name TEXT DEFAULT '',
			host_ip TEXT DEFAULT '',
			status TEXT DEFAULT 'running',
			error TEXT DEFAULT '',
			duration_ms INTEGER DEFAULT 0,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			finished_at TIMESTAMPTZ DEFAULT NULL
		)
	`)
	if err != nil {
		return fmt.Errorf("create inspect_tasks: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_inspect_tasks_host_id ON inspect_tasks(host_id)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_inspect_tasks_status ON inspect_tasks(status)`)

	// ---- Migration: add resource_name to task_executions ----
	handlers.DB.Exec(`ALTER TABLE task_executions ADD COLUMN IF NOT EXISTS resource_name TEXT DEFAULT ''`)

	// ---- Migration: add node_results to task_executions ----
	handlers.DB.Exec(`ALTER TABLE task_executions ADD COLUMN IF NOT EXISTS node_results JSONB DEFAULT '{}'`)

	// ---- System Config (local_config.yaml in DB) ----
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS config (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL DEFAULT '',
			description TEXT DEFAULT '',
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create config: %w", err)
	}

	// ---- 对话助手数据表（迁移自 assistant-server） ----
	if err := handlers.InitAssistantTables(); err != nil {
		return fmt.Errorf("init assistant tables: %w", err)
	}

	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS model_topologies (
			id TEXT PRIMARY KEY,
			instance_id TEXT NOT NULL,
			name TEXT NOT NULL,
			nodes JSONB NOT NULL DEFAULT '[]',
			edges JSONB NOT NULL DEFAULT '[]',
			canvas_offset JSONB DEFAULT '{"x":0,"y":0}',
			canvas_scale FLOAT DEFAULT 1.0,
			created_by TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create model_topologies: %w", err)
	}

	// 迁移：为已存在的 model_topologies 表添加 canvas_offset 和 canvas_scale 字段
	_, _ = handlers.DB.Exec(`ALTER TABLE model_topologies ADD COLUMN IF NOT EXISTS canvas_offset JSONB DEFAULT '{"x":0,"y":0}'`)
	_, _ = handlers.DB.Exec(`ALTER TABLE model_topologies ADD COLUMN IF NOT EXISTS canvas_scale FLOAT DEFAULT 1.0`)

	// 入库审批：待审批数据表
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS model_instance_approvals (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			username TEXT DEFAULT '',
			model_definition_id TEXT NOT NULL,
			model_id TEXT NOT NULL,
			model_name TEXT DEFAULT '',
			data JSONB DEFAULT '{}',
			status TEXT DEFAULT 'pending',
			reviewed_by TEXT DEFAULT '',
			reviewed_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create model_instance_approvals: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_approval_model_def ON model_instance_approvals(model_definition_id)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_approval_status ON model_instance_approvals(status)`)

	// 字段告警任务表（含 approvals.field_alerts 列迁移）
	for _, ddl := range handlers.FieldAlertTableDDL() {
		if _, err := handlers.DB.Exec(ddl); err != nil {
			return fmt.Errorf("create field alert tables: %w", err)
		}
	}

	// 用户通知表
	_, err = handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS user_notifications (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			type TEXT NOT NULL,
			title TEXT DEFAULT '',
			content TEXT DEFAULT '',
			reference_id TEXT DEFAULT '',
			reference_type TEXT DEFAULT '',
			reference_model_id TEXT DEFAULT '',
			is_read BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create user_notifications: %w", err)
	}
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_notif_user ON user_notifications(user_id)`)
	handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_notif_unread ON user_notifications(user_id, is_read)`)

	seedAdminUser()
	// 存量 SHA-256 密码不在这里批量重算：bcrypt(cost=10) 单次约几十毫秒，
	// 全量重算会拖慢启动且没有收益。改为登录校验成功后就地重写
	// （handlers.LoginHandler），用户用一次登录即完成升级。
	handlers.SeedDefaultPermissions()
	// Feedback table + its permission codes (seeded before admin role linking).
	if err := handlers.InitFeedbackTable(); err != nil {
		log.Printf("warn: init feedbacks table: %v", err)
	}
	// 方舟(ARK)登录用户"首次登录授权"记录表。
	if err := handlers.InitArkFirstLoginTable(); err != nil {
		log.Printf("warn: init ark_first_login_grants table: %v", err)
	}
	handlers.SeedAdminRole()
	normalizeModelOwners()
	handlers.EnsureAllModelInstanceTables()
	// 存量实例表索引回填（排序 + 字段表达式 + model_instance_index 按模型），大表建索引耗时不可控，异步跑
	handlers.SafeGo("backfill-instance-indexes", handlers.BackfillInstanceIndexes)
	migrateOldModelInstances()

	return nil
}

func migrateOldModelInstances() {
	var hasData int
	err := handlers.DB.QueryRow(`SELECT COUNT(*) FROM model_instances`).Scan(&hasData)
	if err != nil || hasData == 0 {
		return
	}

	rows, err := handlers.DB.Query(`SELECT DISTINCT model_definition_id FROM model_instances`)
	if err != nil {
		log.Printf("migrate: query distinct model defs: %v", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var modelDefID string
		rows.Scan(&modelDefID)

		var modelID string
		err := handlers.DB.QueryRow(`SELECT model_id FROM model_settings WHERE id=$1`, modelDefID).Scan(&modelID)
		if err != nil {
			continue
		}

		tableName := handlers.GetPerInstanceTableNameByModelID(modelID)
		//nolint:errcheck
		handlers.DB.Exec(fmt.Sprintf(`
			CREATE TABLE IF NOT EXISTS %s (
				id TEXT PRIMARY KEY,
				user_id TEXT NOT NULL,
				model_definition_id TEXT NOT NULL,
				data JSONB DEFAULT '{}',
				created_at TIMESTAMPTZ DEFAULT NOW(),
				updated_at TIMESTAMPTZ DEFAULT NOW()
			)
		`, tableName))

		//nolint:errcheck
		handlers.DB.Exec(fmt.Sprintf(`
			INSERT INTO %s (id, user_id, model_definition_id, data, created_at, updated_at)
			SELECT id, user_id, model_definition_id, data, created_at, updated_at
			FROM model_instances WHERE model_definition_id=$1
			ON CONFLICT (id) DO NOTHING
		`, tableName), modelDefID)

		//nolint:errcheck
		handlers.DB.Exec(`
			INSERT INTO model_instance_index (id, user_id, model_definition_id)
			SELECT id, user_id, model_definition_id
			FROM model_instances WHERE model_definition_id=$1
			ON CONFLICT (id) DO NOTHING
		`, modelDefID)
	}

	log.Printf("已迁移 %d 条旧实例数据到独立模型表", hasData)
}

// normalizeModelOwners 修复历史脏数据：早期迁移/导入把「用户名」写进了 model_settings.user_id
// （正常接口写入的都是 users.id）。这类模型在列表里所有人可见（列表不按 user_id 过滤），
// 但编辑/删除都带 user_id 条件，永远匹配不到，表现为「保存不生效」「删除成功但删不掉」。
// 这里把 user_id 等于某个用户名的行归一成该用户的 id；若归一会撞
// (user_id, model_id) / (user_id, name) 唯一约束，则保持原样并告警，由管理员决定合并还是改名。
func normalizeModelOwners() {
	rows, err := handlers.DB.Query(`
		UPDATE model_settings ms
		SET user_id = u.id
		FROM users u
		WHERE ms.user_id = u.username
		  AND ms.user_id <> u.id
		  AND NOT EXISTS (SELECT 1 FROM users x WHERE x.id = ms.user_id)
		  AND NOT EXISTS (
			SELECT 1 FROM model_settings o
			WHERE o.user_id = u.id AND (o.model_id = ms.model_id OR o.name = ms.name)
		  )
		RETURNING ms.model_id, u.username, u.id
	`)
	if err != nil {
		log.Printf("normalize model owners: %v", err)
		return
	}
	defer rows.Close()

	fixed := 0
	for rows.Next() {
		var modelID, username, userID string
		if err := rows.Scan(&modelID, &username, &userID); err == nil {
			fixed++
			log.Printf("[模型归属修复] %s: user_id %q -> %q", modelID, username, userID)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("normalize model owners scan: %v", err)
	}

	if fixed > 0 {
		log.Printf("已修复 %d 个模型的归属用户（原 user_id 存的是用户名）", fixed)
	}

	// 仍然找不到归属用户的模型：这些模型依然无法编辑/删除，需要显式告警
	var orphan []string
	orphanRows, err := handlers.DB.Query(`
		SELECT ms.model_id FROM model_settings ms
		WHERE NOT EXISTS (SELECT 1 FROM users u WHERE u.id = ms.user_id)
		ORDER BY ms.model_id
	`)
	if err != nil {
		log.Printf("check orphan model owners: %v", err)
		return
	}
	defer orphanRows.Close()
	for orphanRows.Next() {
		var modelID string
		if err := orphanRows.Scan(&modelID); err == nil {
			orphan = append(orphan, modelID)
		}
	}
	if len(orphan) > 0 {
		log.Printf("[模型归属异常] 以下模型的 user_id 在 users 表中不存在，非归属用户无法编辑/删除：%s",
			strings.Join(orphan, ", "))
	}
}

func seedAdminUser() {
	var count int
	handlers.DB.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count)
	if count == 0 {
		adminID := handlers.BuiltinAdminUserID
		// 不再使用硬编码口令：首次启动随机生成，只在这里打印一次，由管理员改掉。
		initialPassword := handlers.GenerateInitialAdminPassword()
		hashed := handlers.HashPassword(initialPassword)
		_, err := handlers.DB.Exec(`INSERT INTO users (id, username, password) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, adminID, "admin", hashed)
		if err != nil {
			log.Printf("seed admin user: %v", err)
		} else {
			log.Printf("[首次启动] 已创建内置管理员账号 admin，初始口令（仅显示一次，请登录后立即修改）: %s", initialPassword)
		}
	}

	// seed internal system user for unauthenticated API calls
	systemHashed := handlers.HashPassword("system")
	_, err := handlers.DB.Exec(`INSERT INTO users (id, username, password) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, "system", "system", systemHashed)
	if err != nil {
		log.Printf("seed system user: %v", err)
	} else {
		log.Println("seeded system user for internal API calls")
	}
	// fix existing system user's plaintext password (from earlier seed bug)
	result, _ := handlers.DB.Exec(`UPDATE users SET password=$1 WHERE username='system' AND password='system'`, systemHashed)
	if rows, _ := result.RowsAffected(); rows > 0 {
		log.Println("fixed system user password hash")
	}
}

func startSessionCleaner() {
	sessionCleanerOnce.Do(func() {
		go func() {
			for {
				time.Sleep(1 * time.Hour)
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				handlers.DB.ExecContext(ctx, `DELETE FROM auth_sessions WHERE expires_at <= NOW()`)
				cancel()
			}
		}()
	})
}

func executeTask(ctx context.Context, taskID, userID, taskType, workflowID, scriptID string, input map[string]any) scheduler.ExecutionResult {
	startTime := time.Now()
	if input == nil {
		input = map[string]any{}
	}
	// 工具入参中绑定「密码管理」的参数在执行前统一解密注入，
	// 覆盖客户端传入的值，确保任务执行链路始终使用加密存储的密码。
	input = handlers.ApplyPasswordBindings(ctx, scriptID, input)

	var execErr string

	// Fetch execution mode and targets from the task
	var targetHosts, targetAgents []string
	var execMode string
	var scriptVersionID string
	var thRaw, taRaw, emRaw, sviRaw sql.NullString
	err := handlers.DB.QueryRowContext(ctx, `SELECT target_hosts, exec_mode, target_agents, COALESCE(script_version_id,'') FROM scheduled_tasks WHERE id=$1`, taskID).Scan(&thRaw, &emRaw, &taRaw, &sviRaw)
	if err != nil {
		log.Printf("[executeTask] query task %s failed: %v", taskID, err)
	}
	if thRaw.Valid && thRaw.String != "" && thRaw.String != "[]" {
		json.Unmarshal([]byte(thRaw.String), &targetHosts)
	}
	if emRaw.Valid {
		execMode = emRaw.String
	}
	if taRaw.Valid && taRaw.String != "" && taRaw.String != "[]" {
		json.Unmarshal([]byte(taRaw.String), &targetAgents)
	}
	if sviRaw.Valid {
		scriptVersionID = sviRaw.String
	}
	if execMode == "" {
		execMode = "local"
	}

	log.Printf("[executeTask] task=%s exec_mode=%q target_agents=%v target_hosts=%v", taskID, execMode, targetAgents, targetHosts)

	// Agent execution
	if execMode == "agent" && len(targetAgents) > 0 {
		type agentResult struct {
			AgentID string `json:"agent_id"`
			Output  string `json:"output"`
			Error   string `json:"error"`
		}
		results := make([]agentResult, len(targetAgents))
		var mu sync.Mutex
		var wg sync.WaitGroup

		// Fetch script content for agent dispatch
		var scriptContent, scriptType string
		var depPayload []map[string]string
		if taskType == "script" && scriptID != "" {
			scriptContent, scriptType = handlers.LoadScriptContent(ctx, scriptID, scriptVersionID)
			if depFiles := handlers.ScriptDepFiles(ctx, scriptID); len(depFiles) > 0 {
				depPayload = scriptdeps.AgentFilePayload(depFiles)
			}
		}
		paramsMap := make(map[string]string)
		for k, v := range input {
			paramsMap[k] = fmt.Sprintf("%v", v)
		}

		log.Printf("[executeTask] dispatching to %d agents for task=%s", len(targetAgents), taskID)
		for i, agentID := range targetAgents {
			wg.Add(1)
			go func(idx int, aid string) {
				defer wg.Done()
				// 每个任务对 N 个目标各起一个 goroutine，没有上界时实际并发是
				// 「调度器并发 × 目标数」；这里统一走全局信号量，按目标粒度限流。
				if !handlers.AcquireTargetSlot(ctx) {
					mu.Lock()
					results[idx] = agentResult{AgentID: aid, Error: "execution cancelled before dispatch"}
					mu.Unlock()
					return
				}
				defer handlers.ReleaseTargetSlot()
				var agentIP string
				handlers.DB.QueryRowContext(ctx, `SELECT ip FROM agents WHERE agent_id=$1 OR id=$1`, aid).Scan(&agentIP)
				if agentIP == "" {
					mu.Lock()
					results[idx] = agentResult{AgentID: aid, Error: "agent not found"}
					mu.Unlock()
					return
				}
				agentURL := agentnet.ExecURL(agentIP)
				execReq := map[string]any{
					"task_id":     taskID + "_" + aid,
					"script_type": scriptType,
					"content":     scriptContent,
					"params":      paramsMap,
					"timeout":     execfg.AgentExecSec(),
				}
				if depPayload != nil {
					execReq["files"] = depPayload
				}
				reqBody, _ := json.Marshal(execReq)
				client := &http.Client{Timeout: execfg.AgentExec() + 30*time.Second}
				resp, err := client.Post(agentURL, "application/json", bytes.NewReader(reqBody))
				if err != nil {
					mu.Lock()
					results[idx] = agentResult{AgentID: aid, Error: fmt.Sprintf("agent connection failed: %v", err)}
					mu.Unlock()
					return
				}
				defer resp.Body.Close()

				var agentResp struct {
					Success bool            `json:"success"`
					Data    json.RawMessage `json:"data"`
					Stdout  string          `json:"stdout"`
					Stderr  string          `json:"stderr"`
					Error   string          `json:"error"`
				}
				json.NewDecoder(resp.Body).Decode(&agentResp)
				if agentResp.Data != nil {
					var inner struct {
						Stdout string `json:"stdout"`
						Stderr string `json:"stderr"`
						Error  string `json:"error"`
					}
					if err := json.Unmarshal(agentResp.Data, &inner); err == nil {
						agentResp.Stdout = inner.Stdout
						agentResp.Stderr = inner.Stderr
						agentResp.Error = inner.Error
					}
				}
				output := agentResp.Stdout
				if agentResp.Stderr != "" {
					if output != "" {
						output += "\n"
					}
					output += agentResp.Stderr
				}
				agentErr := agentResp.Error
				mu.Lock()
				results[idx] = agentResult{AgentID: aid, Output: output, Error: agentErr}
				mu.Unlock()
			}(i, agentID)
		}
		wg.Wait()

		var errMsgs []string
		for _, r := range results {
			if r.Error != "" {
				errMsgs = append(errMsgs, r.AgentID+": "+r.Error)
			}
		}
		if len(errMsgs) > 0 {
			execErr = strings.Join(errMsgs, "; ")
		}

		log.Printf("[executeTask] agent dispatch done for task=%s: err=%q results=%v", taskID, execErr, results)
		return scheduler.ExecutionResult{
			Output:     results,
			Error:      execErr,
			DurationMs: int(time.Since(startTime).Milliseconds()),
		}
	}

	log.Printf("[executeTask] task=%s exec_mode=%q falls through to non-agent path (local/SSH)", taskID, execMode)

	// If target hosts are set, execute remotely on each host (SSH)
	if len(targetHosts) > 0 {
		type hostResult struct {
			HostID string `json:"host_id"`
			Output string `json:"output"`
			Error  string `json:"error"`
		}
		results := make([]hostResult, len(targetHosts))
		var mu sync.Mutex
		var wg sync.WaitGroup

		for i, hostID := range targetHosts {
			wg.Add(1)
			go func(idx int, hid string) {
				defer wg.Done()
				// 与 Agent 分发同一套限流：SSH 建连同样会一次性打满目标主机与本地文件描述符
				if !handlers.AcquireTargetSlot(ctx) {
					mu.Lock()
					results[idx] = hostResult{HostID: hid, Error: "execution cancelled before dispatch"}
					mu.Unlock()
					return
				}
				defer handlers.ReleaseTargetSlot()
				out, errStr := handlers.ExecuteRemotely(ctx, hid, taskType, workflowID, scriptID, scriptVersionID, userID, input)
				mu.Lock()
				results[idx] = hostResult{HostID: hid, Output: out, Error: errStr}
				mu.Unlock()
			}(i, hostID)
		}
		wg.Wait()

		var errMsgs []string
		for _, r := range results {
			if r.Error != "" {
				errMsgs = append(errMsgs, r.HostID+": "+r.Error)
			}
		}
		if len(errMsgs) > 0 {
			execErr = strings.Join(errMsgs, "; ")
		}

		return scheduler.ExecutionResult{
			Output:     results,
			Error:      execErr,
			DurationMs: int(time.Since(startTime).Milliseconds()),
		}
	}

	// Local execution
	var output any
	var nodeResults map[string]any

	if taskType == "script" {
		scriptContent, scriptType := handlers.LoadScriptContent(ctx, scriptID, scriptVersionID)
		if scriptContent == "" {
			execErr = "script not found"
		} else {
			output, execErr = handlers.RunScriptByType(scriptType, scriptContent, input, handlers.ScriptDepFiles(ctx, scriptID))
		}
	} else if taskType == "orchestration" {
		output, execErr = handlers.ExecuteOrchWorkflowLocal(ctx, workflowID, input, userID)
	} else {
		execErr = "unknown task type: " + taskType
	}

	return scheduler.ExecutionResult{
		Output:      output,
		Error:       execErr,
		DurationMs:  int(time.Since(startTime).Milliseconds()),
		NodeResults: nodeResults,
	}
}

// @Summary      Scheduler info
// @Description  Get distributed task scheduler instance info and running tasks count
// @Tags         Scheduler
// @Produce      json
// @Success      200  {object}  scheduler.SchedulerInfo
// @Failure      500  {object}  map[string]string
// @Router       /scheduler/info [get]
func schedulerInfoHandler(w http.ResponseWriter, r *http.Request) {
	if taskScheduler == nil {
		handlers.JsonError(w, "scheduler not initialized", 500)
		return
	}
	handlers.JsonOK(w, taskScheduler.Info())
}

// @Summary      Trigger scheduler poll
// @Description  Manually trigger an immediate scheduler poll cycle to check for due tasks
// @Tags         Scheduler
// @Produce      json
// @Success      200  {object}  map[string]bool
// @Failure      500  {object}  map[string]string
// @Router       /scheduler/trigger [post]
func schedulerTriggerHandler(w http.ResponseWriter, r *http.Request) {
	if taskScheduler == nil {
		handlers.JsonError(w, "scheduler not initialized", 500)
		return
	}
	taskScheduler.TriggerNow()
	handlers.JsonOK(w, map[string]bool{"triggered": true})
}

type redisSyncRequest struct {
	Prefix   string `json:"prefix"`
	TaskID   string `json:"task_id"`
	NextRun  int64  `json:"next_run_at"`
	ShardID  int    `json:"shard_id"`
	Priority int    `json:"priority"`
}

// internalAPIToken 内部服务间调用凭证：
//   - 环境变量 CMDB_INTERNAL_TOKEN 配置后，外部服务携带 X-Internal-Token 头即可调用内部接口；
//   - 未配置时内部接口一律拒绝（403），进程内模块（如 inspection）已改为直接函数调用，不再经由 HTTP。
var internalAPIToken = os.Getenv("CMDB_INTERNAL_TOKEN")

// internalOnly 校验内部接口令牌，防止调度同步接口被匿名外部请求调用。
func internalOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if internalAPIToken == "" {
			handlers.JsonError(w, "内部接口未启用", http.StatusForbidden)
			return
		}
		got := r.Header.Get("X-Internal-Token")
		if subtle.ConstantTimeCompare([]byte(got), []byte(internalAPIToken)) != 1 {
			handlers.JsonError(w, "内部接口鉴权失败", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

// @Summary      同步任务到Redis
// @Description  将定时任务、巡检或资产发现任务同步到Redis调度器，用于立即生效
// @Tags         系统
// @Accept       json
// @Produce      json
// @Param        body  body      redisSyncRequest  true  "Redis同步请求（prefix, task_id, next_run_at, shard_id, priority）"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /redis/sync-task [post]
func redisSyncHandler(w http.ResponseWriter, r *http.Request) {
	var body redisSyncRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		handlers.JsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if body.TaskID == "" || body.Prefix == "" {
		handlers.JsonError(w, "task_id and prefix required", 400)
		return
	}
	nextRunAt := time.Unix(body.NextRun, 0)
	switch body.Prefix {
	case "inspection":
		scheduler.SyncInspectionToRedis(body.TaskID, nextRunAt, body.ShardID, body.Priority)
	case "asset-discovery":
		scheduler.SyncAssetToRedis(body.TaskID, nextRunAt, body.ShardID, body.Priority)
	default:
		scheduler.SyncTaskToRedis(body.TaskID, nextRunAt, body.ShardID, body.Priority)
	}
	handlers.JsonOK(w, map[string]bool{"synced": true})
}

// @Summary      从Redis移除任务
// @Description  将定时任务、巡检或资产发现任务从Redis调度器中移除
// @Tags         系统
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "移除请求（prefix, task_id, shard_id）"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /redis/remove-task [post]
func redisRemoveHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Prefix  string `json:"prefix"`
		TaskID  string `json:"task_id"`
		ShardID int    `json:"shard_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		handlers.JsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if body.TaskID == "" || body.Prefix == "" {
		handlers.JsonError(w, "task_id and prefix required", 400)
		return
	}
	switch body.Prefix {
	case "inspection":
		scheduler.RemoveInspectionFromRedis(body.TaskID, body.ShardID)
	case "asset-discovery":
		scheduler.RemoveAssetFromRedis(body.TaskID, body.ShardID)
	default:
		scheduler.RemoveTaskFromRedis(body.TaskID, body.ShardID)
	}
	handlers.JsonOK(w, map[string]bool{"removed": true})
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, PATCH, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, x-auth-token, X-User-ID, X-Username")
		w.Header().Set("Access-Control-Max-Age", "86400")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func rateLimitMiddleware(next http.Handler) http.Handler {
	limiter := newRateLimiter(100, 200)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/swagger/") {
			next.ServeHTTP(w, r)
			return
		}
		key := r.RemoteAddr
		if uid := handlers.GetUserID(r); uid != "" {
			key = uid
		}
		if !limiter.Allow(key) {
			w.Header().Set("Retry-After", "1")
			handlers.JsonError(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func startDataValidityChecker() {
	pollValidityRules := func() {
		ctx, cancel := context.WithTimeout(context.Background(), execfg.Validity())
		defer cancel()

		rows, err := handlers.DB.QueryContext(ctx, `
			SELECT id, model_id, model_name, check_field, validation_type, COALESCE(validation_config::text, '{}'), cron_expr, last_run_at
			FROM data_validity_rules
			WHERE enabled=TRUE AND cron_expr != '' AND COALESCE(shard_id, 0) = $1`, currentShardID)
		if err != nil {
			log.Printf("[data-validity] query: %v", err)
			return
		}

		type ruleInfo struct {
			id, modelID, modelName, checkField, validationType, valCfg, cronExpr string
			lastRunAt                                                            *string
		}
		var rules []ruleInfo
		for rows.Next() {
			var r ruleInfo
			var lastRun sql.NullString
			if err := rows.Scan(&r.id, &r.modelID, &r.modelName, &r.checkField,
				&r.validationType, &r.valCfg, &r.cronExpr, &lastRun); err != nil {
				continue
			}
			if lastRun.Valid {
				r.lastRunAt = &lastRun.String
			}
			rules = append(rules, r)
		}
		rows.Close()
		type dueRule struct {
			rule      handlers.DataValidityRule
			lastRunAt sql.NullString
		}
		var dueRules []dueRule

		for _, r := range rules {
			if !shouldRunByCron(r.cronExpr, r.lastRunAt) {
				continue
			}

			var lastRunAt sql.NullString
			if r.lastRunAt != nil {
				lastRunAt = sql.NullString{String: *r.lastRunAt, Valid: true}
			}

			dueRules = append(dueRules, dueRule{
				lastRunAt: lastRunAt,
				rule: handlers.DataValidityRule{
					ID:               r.id,
					ModelID:          r.modelID,
					ModelName:        r.modelName,
					CheckField:       r.checkField,
					ValidationType:   r.validationType,
					ValidationConfig: json.RawMessage(r.valCfg),
				},
			})
		}

		var wg sync.WaitGroup
		defer wg.Wait()
		sem := make(chan struct{}, 10)
		for _, d := range dueRules {
			// 槽位拿不到就不排：下一轮 60s 轮询会重新取到这条规则，
			// 阻塞等槽位只会把整轮轮询拖到超时。
			select {
			case sem <- struct{}{}:
			default:
				log.Printf("[data-validity] 并发已满 (%d/10)，余下规则留待下一轮", len(sem))
				return
			}
			wg.Add(1)
			go func(rl handlers.DataValidityRule, lastRunAt sql.NullString) {
				defer wg.Done()
				defer func() { <-sem }()

				// 原子认领：只在一分钟内把 last_run_at 从旧值推进到 NOW()。
				// 原先用 pg_try_advisory_xact_lock 防重，但那是事务级锁，
				// 自动提交的单条语句执行完即释放，下一轮 60s 轮询（而一轮检查最长 validity_sec，默认 600s）
				// 会在 last_run_at 尚未回写时把同一规则再跑一遍。
				// WHERE 里比对旧值，多实例与多轮轮询只有一个能认领成功，
				// 与 startAutoMatchScheduler 的做法保持一致。
				claimCtx, claimCancel := context.WithTimeout(context.Background(), 10*time.Second)
				res, err := handlers.DB.ExecContext(claimCtx, `
					UPDATE data_validity_rules
					SET last_run_at=NOW(), last_status='running'
					WHERE id=$1 AND enabled=TRUE AND last_run_at IS NOT DISTINCT FROM $2`, rl.ID, lastRunAt)
				claimCancel()
				if err != nil {
					log.Printf("[data-validity] 认领规则 %s 失败: %v", rl.ID, err)
					return
				}
				if n, _ := res.RowsAffected(); n == 0 {
					return
				}

				log.Printf("[data-validity] checking rule %s (%s) model=%s field=%s", rl.ID, rl.ValidationType, rl.ModelID, rl.CheckField)

				ruleCtx, ruleCancel := context.WithTimeout(context.Background(), execfg.Validity())
				defer ruleCancel()

				outcome := handlers.ExecuteDataValidityCheck(ruleCtx, rl)
				now := time.Now().UTC().Format(time.RFC3339)

				failedJSON := []byte("[]")
				if outcome.FailedInstances != nil {
					if b, err := json.Marshal(outcome.FailedInstances); err == nil {
						failedJSON = b
					}
				}

				resultID := uuid.New().String()
				handlers.DB.ExecContext(context.Background(), `
					INSERT INTO data_validity_check_results (id, rule_id, checked_at, total_count, valid_count, invalid_count, failed_instances, duration_ms)
					VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8)`,
					resultID, rl.ID, now, outcome.TotalCount, outcome.ValidCount, outcome.InvalidCount, string(failedJSON), outcome.DurationMs)

				status := "completed"
				if outcome.Error != "" {
					status = "failed"
				}
				handlers.DB.ExecContext(context.Background(),
					`UPDATE data_validity_rules SET last_run_at=$1, last_status=$2 WHERE id=$3`, now, status, rl.ID)

				log.Printf("[data-validity] rule %s done: total=%d valid=%d invalid=%d (%dms)", rl.ID, outcome.TotalCount, outcome.ValidCount, outcome.InvalidCount, outcome.DurationMs)
			}(d.rule, d.lastRunAt)
		}
	}
	pollValidityRules()

	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		pollValidityRules()
	}
}

// startAutoMatchScheduler 周期执行开启了「自动匹配关联」的模型。
// 每个模型按自身 Cron 独立判断，多个模型并发执行；认领步骤为原子 UPDATE，
// 保证多实例部署 / 多轮轮询下同一模型同一周期只执行一次。
func startAutoMatchScheduler() {
	const (
		pollInterval        = 60 * time.Second
		maxConcurrentModels = 5
	)
	sem := make(chan struct{}, maxConcurrentModels)

	type autoMatchJob struct {
		id, userID, username, modelID, modelName, cronExpr string
		lastRunAt                                          sql.NullTime
	}

	poll := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		rows, err := handlers.DB.QueryContext(ctx, `
			SELECT ms.id, ms.user_id, COALESCE(NULLIF(u.username, ''), '系统'), ms.model_id, ms.name,
			       COALESCE(ms.auto_match_cron, ''), ms.auto_match_last_run_at
			FROM model_settings ms LEFT JOIN users u ON u.id = ms.user_id
			WHERE COALESCE(ms.auto_match_enabled, FALSE) = TRUE
			  AND COALESCE(ms.auto_match_cron, '') <> ''
		`)
		if err != nil {
			log.Printf("[auto-match-scheduler] 查询待调度模型失败: %v", err)
			return
		}
		var jobs []autoMatchJob
		for rows.Next() {
			var j autoMatchJob
			if err := rows.Scan(&j.id, &j.userID, &j.username, &j.modelID, &j.modelName, &j.cronExpr, &j.lastRunAt); err != nil {
				log.Printf("[auto-match-scheduler] 扫描模型失败: %v", err)
				continue
			}
			jobs = append(jobs, j)
		}
		rows.Close()

		for _, j := range jobs {
			var lastRunAt *time.Time
			if j.lastRunAt.Valid {
				lastRunAt = &j.lastRunAt.Time
			}
			if !shouldRunAtByCron(j.cronExpr, lastRunAt, "auto-match-scheduler") {
				continue
			}

			go func(j autoMatchJob) {
				sem <- struct{}{}
				var once sync.Once
				release := func() { once.Do(func() { <-sem }) }
				defer release()

				claimCtx, claimCancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer claimCancel()
				res, err := handlers.DB.ExecContext(claimCtx, `
					UPDATE model_settings
					SET auto_match_last_run_at = NOW(), auto_match_last_status = 'running', auto_match_last_error = ''
					WHERE id = $1 AND COALESCE(auto_match_enabled, FALSE) = TRUE
					  AND COALESCE(auto_match_cron, '') = $2
					  AND auto_match_last_run_at IS NOT DISTINCT FROM $3
				`, j.id, j.cronExpr, j.lastRunAt)
				if err != nil {
					log.Printf("[auto-match-scheduler] 认领模型 %s 失败: %v", j.modelName, err)
					return
				}
				if n, _ := res.RowsAffected(); n == 0 {
					return
				}

				log.Printf("[auto-match-scheduler] 触发模型 %s (%s) cron=%s", j.modelName, j.id, j.cronExpr)
				started := handlers.StartAutoMatchTask(j.userID, j.username, j.id, "schedule", func(matched, alreadyMatched int, runErr error) {
					defer release()
					status, errText := "completed", ""
					if runErr != nil {
						status, errText = "failed", runErr.Error()
					}
					statusCtx, statusCancel := context.WithTimeout(context.Background(), 10*time.Second)
					if _, err := handlers.DB.ExecContext(statusCtx, `
						UPDATE model_settings SET auto_match_last_status=$1, auto_match_last_error=$2 WHERE id=$3
					`, status, errText, j.id); err != nil {
						log.Printf("[auto-match-scheduler] 更新模型 %s 执行状态失败: %v", j.modelName, err)
					}
					statusCancel()
					log.Printf("[auto-match-scheduler] 模型 %s 自动匹配结束 status=%s matched=%d already=%d", j.modelName, status, matched, alreadyMatched)
				})
				if !started {
					skipCtx, skipCancel := context.WithTimeout(context.Background(), 10*time.Second)
					handlers.DB.ExecContext(skipCtx, `
						UPDATE model_settings SET auto_match_last_status='skipped', auto_match_last_error='已有自动匹配任务正在运行' WHERE id=$1
					`, j.id)
					skipCancel()
				}
			}(j)
		}
	}

	poll()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for range ticker.C {
		poll()
	}
}

func shouldRunByCron(cronExpr string, lastRunAt *string) bool {
	if lastRunAt == nil {
		log.Printf("[cron] shouldRunByCron: expr=%q lastRunAt=nil → due=true (first run)", cronExpr)
		return true
	}
	lastTime, err := time.Parse(time.RFC3339, *lastRunAt)
	if err != nil {
		log.Printf("[cron] shouldRunByCron: parse lastRunAt %q failed: %v", *lastRunAt, err)
		return true
	}
	return shouldRunAtByCron(cronExpr, &lastTime, "cron")
}

// shouldRunAtByCron 判断距离上次执行时间是否已到下一个 Cron 触发点
func shouldRunAtByCron(cronExpr string, lastRunAt *time.Time, prefix string) bool {
	if lastRunAt == nil {
		return true
	}
	next, err := scheduler.ComputeNextCronRun(cronExpr, *lastRunAt)
	if err != nil {
		log.Printf("[%s] ComputeNextCronRun(%q, %v) failed: %v", prefix, cronExpr, *lastRunAt, err)
		return false
	}
	due := !next.After(time.Now())
	if due {
		log.Printf("[%s] expr=%q last=%v next=%v now=%v → due=true", prefix, cronExpr, *lastRunAt, next, time.Now())
	}
	return due
}

func syncConfigToDB() {
	configPath := configFileName()
	data, err := os.ReadFile(configPath)
	if err != nil {
		log.Printf("[config-sync] cannot read %s: %v", configPath, err)
		return
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		log.Printf("[config-sync] parse error: %v", err)
		return
	}
	now := time.Now().UTC()
	// 「配置管理」页面维护的 7 个键以 config 表为唯一来源：启动同步不再把文件值写入/覆盖，
	// 旧库中历史同步的存量行保留（页面上标注为「配置文件」来源，可直接编辑接管）。
	pageOwned := map[string]bool{}
	for _, k := range handlers.ManagedSystemConfigKeys() {
		pageOwned[k] = true
		if _, in := raw[k]; in {
			log.Printf("[config-sync] 文件中的顶层段 %q 已不再同步：该配置由「配置管理」页面维护（以 config 表为准），文件内容仅作历史参考", k)
		}
	}
	// 已废弃的顶层键：不再同步进 config 表，并清掉历史残留行，避免旧值继续生效或误导运维
	deprecatedKeys := map[string]string{
		"CMDB_API_BASE":         "后端自调地址由 SERVER.port 推导",
		"CMDB_AGENT_SERVER_URL": "对外地址由后端自动获取（handlers/handlers_public_origin.go）",
		"MONITOR":               "报告链接前缀由后端自动获取",
		"REDIS":                 "Redis 配置统一在 SCHEDULER.redis_*",
	}
	for k := range raw {
		if reason, ok := deprecatedKeys[k]; ok {
			log.Printf("[config-sync] 已忽略顶层键 %q：%s", k, reason)
		}
	}
	for k, v := range raw {
		if _, deprecated := deprecatedKeys[k]; deprecated {
			continue
		}
		// 「配置管理」页面维护的键以 config 表为唯一来源，跳过文件覆盖（存量行保持不动）
		if pageOwned[k] {
			continue
		}
		b, _ := json.Marshal(v)
		_, err := handlers.DB.Exec(`INSERT INTO config (key, value, updated_at) VALUES ($1,$2,$3)
			ON CONFLICT (key) DO UPDATE SET value=$2, updated_at=$3`, k, string(b), now)
		if err != nil {
			log.Printf("[config-sync] upsert %q: %v", k, err)
		}
	}
	for k := range deprecatedKeys {
		if res, err := handlers.DB.Exec(`DELETE FROM config WHERE key=$1`, k); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				log.Printf("[config-sync] 已清理 %q 历史配置行", k)
			}
		}
	}
	// 注意：这 7 个页面维护键的存量 config 行即使已从文件中删除也保留——
	// config 表就是它们的唯一来源，清空只能走「配置管理」页面的清空操作。
	log.Printf("[config-sync] synced %d config entries from %s", len(raw), configPath)
}

// ─── 配置管理页面：动态配置热应用 ──────────────────────────────────────────────
//
// 这 7 个键以 config 表为唯一运行时来源：main.go 启动时仍会按老逻辑从
// local_config.yaml 注入一遍基准值（保持代码路径不变），随后 ApplyDynamicConfigs
// 用表中的值（有则应用、无则清空为内置默认）覆盖，页面每次保存也会即时回调
// applyDynamicConfig，让助手/巡检/AI脚本/脚本执行/飞书卡片/通知白名单/前端运行时
// 配置等所有消费方无需重启即读到最新值。

// applyThinkModel 按 loadConfig 的回退规则级联 THINK_MODEL 变更：
// AI_MODEL / SUMMARIZE_MODEL 未在文件里显式配置时（启动时是 THINK_MODEL 的副本），
// 页面改 THINK_MODEL 同步更新它们及依赖它们的 openai / 巡检 / 图谱调用。
func applyThinkModel(m handlers.AIModelConfig) {
	handlers.ThinkModel = m
	if appConfig == nil || appConfig.aiModelDerivedFromThink {
		handlers.AIModel = m
		handlers.SetLLMConfig(m.BaseURL, m.APIKey, m.Model)
		openai.SetConfig(&openai.Config{
			BaseURL:     m.BaseURL,
			APIKey:      m.APIKey,
			Model:       m.Model,
			Temperature: m.Temperature,
			MaxTokens:   m.MaxTokens,
		})
		inspection.SetAIConfig(&inspection.AIConfig{
			BaseURL:     m.BaseURL,
			APIKey:      m.APIKey,
			Model:       m.Model,
			Temperature: m.Temperature,
			MaxTokens:   m.MaxTokens,
		})
	}
	if appConfig == nil || appConfig.summarizeDerivedFromThink {
		handlers.SummarizeModel = m
	}
	logging.Logf("CMDB", "THINK_MODEL 已热更新: base_url=%s model=%s", m.BaseURL, m.Model)
}

// applyPythonPath 同时更新 handlers 与 inspection 两个包的 python3 路径（与启动注入一致）。
func applyPythonPath(p string) {
	if p = strings.TrimSpace(p); p == "" {
		p = "python3"
	}
	handlers.PythonPath = p
	inspection.SetPythonPath(p)
	logging.Logf("CMDB", "PYTHON_PATH 已热更新: %s", p)
}

// applyDynamicConfig 把 config 表中的值注入内存；value 为 nil 表示清空该键、恢复内置默认值。
func applyDynamicConfig(key string, value json.RawMessage) error {
	// 清空：与配置文件无关（文件已不再是这些键的来源），直接落回代码内置默认
	if len(value) == 0 {
		switch key {
		case "THINK_MODEL":
			applyThinkModel(handlers.AIModelConfig{})
		case "PYTHON_PATH":
			applyPythonPath("")
		case "PYTHON2_PATH":
			handlers.Python2Path = "python2"
		case "FEISHU":
			handlers.SetFeishuConfig(handlers.FeishuConfig{})
		case "OPS_WORKORDER":
			handlers.SetOpsWorkorderConfig(handlers.OpsWorkorderConfig{})
		case "NOTIFICATION":
			handlers.InitNotificationConfigWays(nil)
		}
		return nil
	}
	switch key {
	case "THINK_MODEL":
		m, err := handlers.ParseThinkModelValue(value)
		if err != nil {
			return err
		}
		applyThinkModel(m)
	case "PYTHON_PATH":
		s, err := handlers.ParseConfigString(value)
		if err != nil {
			return err
		}
		applyPythonPath(s)
	case "PYTHON2_PATH":
		s, err := handlers.ParseConfigString(value)
		if err != nil {
			return err
		}
		if s == "" {
			s = "python2"
		}
		handlers.Python2Path = s
		logging.Logf("CMDB", "PYTHON2_PATH 已热更新: %s", s)
	case "FEISHU":
		f, err := handlers.ParseFeishuValue(value)
		if err != nil {
			return err
		}
		handlers.SetFeishuConfig(f)
		logging.Logf("CMDB", "FEISHU 配置已热更新: app_id=%s", f.AppID)
	case "OPS_WORKORDER":
		c, err := handlers.ParseOpsWorkorderValue(value)
		if err != nil {
			return err
		}
		handlers.SetOpsWorkorderConfig(c)
		logging.Logf("CMDB", "OPS_WORKORDER 配置已热更新: fortigate=%s approvers=%d cmdb_base_url=%s",
			c.FortiGateBaseURL, len(c.FeishuApproverList()), c.CmdbBaseURL)
	case "NOTIFICATION":
		ways, err := handlers.ParseNotificationWays(value)
		if err != nil {
			return err
		}
		handlers.InitNotificationConfigWays(ways)
		logging.Logf("CMDB", "NOTIFICATION 已热更新: %v", ways)
	case "ARK":
		// ARK 每次登录请求都由 loadArkConfig 实时读 config 表，无需内存注入；
		// 这里只做一次结构校验，避免把无法解析的值写进库。
		if _, err := handlers.ParseArkValue(value); err != nil {
			return err
		}
		return nil
	case "NAVIGATIONBAR_STYLE", "LOGIN_PAGE":
		// 这两项本就按请求实时从 config 表读取（RuntimeConfig），无需内存注入
		return nil
	default:
		return fmt.Errorf("未知配置项: %s", key)
	}
	return nil
}

func main() {
	logger := logging.SetupLogger("cmdb")
	slog.SetDefault(logger)

	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	appConfig = cfg
	logging.Logf("CMDB", "配置加载成功")
	// 品牌图片持久化目录锚定到配置文件所在目录：从不同工作目录启动时
	// 上传目录不再漂移，已上传的 Logo/图标/头像重启后仍可访问。
	handlers.SetBrandImageDir(filepath.Join(filepath.Dir(configFileName()), "uploads", "brand-images"))
	// 执行超时统一入口：EXEC_TIMEOUT 段 + 旧键 SCHEDULER.task_timeout_min（仅在前者缺省时生效）
	execfg.Init(cfg.ExecTimeout, cfg.Scheduler.TaskTimeoutMin)
	logging.Logf("CMDB", "执行超时配置(%s): %s", configFileName(), execfg.Summary())
	ensureAgentDir(cfg)
	// 反向访问 Agent（exec/update/uninstall/status）端口：从 local_config.yaml 的 Agent.agent_port 动态读取，
	// 不再依赖代码内写死值（agentnet 内部：CMDB_AGENT_EXEC_PORT > 此配置 > 默认5004）。
	agentnet.SetExecPort(cfg.Agent.AgentPort)
	logging.Logf("CMDB", "Agent 反向访问端口: %d (%s Agent.agent_port=%d)", agentnet.ExecPort(), configFileName(), cfg.Agent.AgentPort)
	// 监控数据上传开关：local_config.yaml Agent.data_report，缺省视为开启（保持原有行为）。
	dataReportEnabled := true
	if cfg.Agent.DataReport != nil {
		dataReportEnabled = *cfg.Agent.DataReport
	}
	handlers.SetAgentDataUpload(dataReportEnabled)
	logging.Logf("CMDB", "Agent 监控数据上传(data_report): %v", dataReportEnabled)
	if err := initPostgres(&cfg.PGServer); err != nil {
		log.Fatalf("postgres: %v", err)
	}
	logging.Logf("CMDB", "PostgreSQL 连接成功")
	handlers.SeedAgentBinaries()
	syncConfigToDB()
	startSessionCleaner()

	var seedCategories []handlers.AssetDiscoveryCategorySeed
	for _, c := range cfg.AssetDiscoveryCategories {
		seedCategories = append(seedCategories, handlers.AssetDiscoveryCategorySeed{
			ID: c.ID, Name: c.Name, Logo: c.Logo, Description: c.Description,
		})
	}
	handlers.SeedDefaultAssetDiscoveryCategories(seedCategories)

	handlers.EncryptionKey = cfg.EncryptionKey
	handlers.PythonPath = cfg.PythonPath
	if handlers.PythonPath == "" {
		handlers.PythonPath = "python3"
	}
	handlers.Python2Path = cfg.Python2Path
	if handlers.Python2Path == "" {
		handlers.Python2Path = "python2"
	}
	if cfg.Scheduler.TaskTimeoutMin > 0 || cfg.ExecTimeout.TaskSec > 0 {
		logging.Logf("CMDB", "任务/脚本执行超时: %v（EXEC_TIMEOUT.task_sec=%ds, SCHEDULER.task_timeout_min=%dmin）",
			execfg.Task(), cfg.ExecTimeout.TaskSec, cfg.Scheduler.TaskTimeoutMin)
	}

	taskScheduler = scheduler.NewScheduler(&scheduler.SchedulerConfig{
		DB:                 handlers.DB,
		InstanceID:         uuid.New().String(),
		ShardID:            cfg.Scheduler.ShardID,
		MaxConcurrentTasks: cfg.Scheduler.MaxConcurrentTasks,
		DBMaxOpenConns:     effectiveMaxOpenConns(cfg.PGServer.MaxOpenConns),
		PollInterval:       time.Duration(cfg.Scheduler.PollIntervalSec) * time.Second,
		TaskTimeout:        execfg.Task(),
		// 编排类任务的耗时上限由 EXEC_TIMEOUT.workflow_sec 决定，任务层不提前掐断；
		// 脚本类任务仍用 EXEC_TIMEOUT.task_sec。
		TaskTimeoutFor: func(taskType string) time.Duration {
			if taskType == "orchestration" && execfg.Workflow() > execfg.Task() {
				return execfg.Workflow()
			}
			return execfg.Task()
		},
		LockTTL:        time.Duration(cfg.Scheduler.LockTTLSec) * time.Second,
		MaxRetries:     cfg.Scheduler.MaxRetries,
		RetryDelay:     time.Duration(cfg.Scheduler.RetryDelaySec) * time.Second,
		RedisAddr:      cfg.Scheduler.RedisAddr,
		RedisPassword:  cfg.Scheduler.RedisPassword,
		RedisDB:        cfg.Scheduler.RedisDB,
		ComputeNextRun: scheduler.ComputeNextCronRun,
		ExecuteTask:    executeTask,
		RedactOutput:   handlers.RedactPasswordPlaintexts,
	})
	currentShardID = cfg.Scheduler.ShardID
	go taskScheduler.Start(context.Background())
	logging.Logf("CMDB", "任务调度器已启动 (shard_id=%d, 并发上限=%d, PG 连接池=%d)",
		cfg.Scheduler.ShardID, taskScheduler.Info().MaxConcurrentTasks,
		effectiveMaxOpenConns(cfg.PGServer.MaxOpenConns))

	// 字段告警轮询器（复用 scheduler.GlobalRDB 做多机互斥）
	handlers.StartFieldAlertWorker()
	logging.Logf("CMDB", "字段告警执行器已启动")

	go startDataValidityChecker()
	go startAutoMatchScheduler()
	// 必须在 worker 启动前注入：令牌池按此上限一次性创建
	handlers.SetAsyncJobConcurrency(cfg.Scheduler.AsyncJobConcurrency)
	handlers.StartAsyncJobWorker()
	logging.Logf("CMDB", "数据校验、自动匹配与异步任务执行器已启动")

	handlers.AIModel = cfg.AIModel
	handlers.ThinkModel = cfg.ThinkModel
	handlers.SummarizeModel = cfg.SummarizeModel
	// 自调地址不再单独注入变量：统一由 handlers.SelfAPIBase() 提供（loadConfig 已按 SERVER.port 设置）
	handlers.Embedding = handlers.AIModelConfig{
		BaseURL: cfg.Embedding.BaseURL,
		APIKey:  cfg.Embedding.APIKey,
		Model:   cfg.Embedding.Model,
	}

	// ===== Skill-server integration (migrated) =====
	openai.SetConfig(&openai.Config{
		BaseURL:     cfg.AIModel.BaseURL,
		APIKey:      cfg.AIModel.APIKey,
		Model:       cfg.AIModel.Model,
		Temperature: cfg.AIModel.Temperature,
		MaxTokens:   cfg.AIModel.MaxTokens,
	})
	cmdb.Init(handlers.DB)

	// ===== Inspection Center, Orchestration & Monitor =====
	inspection.Init(handlers.DB)
	inspection.SetShard(cfg.Scheduler.ShardID)
	if err := inspection.CreateTables(); err != nil {
		logging.Logf("CMDB", "巡检中心建表失败: %v", err)
	}
	inspection.SetAIConfig(&inspection.AIConfig{
		BaseURL:     cfg.AIModel.BaseURL,
		APIKey:      cfg.AIModel.APIKey,
		Model:       cfg.AIModel.Model,
		Temperature: cfg.AIModel.Temperature,
		MaxTokens:   cfg.AIModel.MaxTokens,
	})
	// 自调地址由 SERVER.port 推导（http://127.0.0.1:<port>），不再作为配置项暴露
	inspection.SetCMDBBase(handlers.SelfAPIBase())
	pyPath := cfg.PythonPath
	if pyPath == "" {
		pyPath = "python3"
	}
	inspection.SetPythonPath(pyPath)

	orchestration.Init(handlers.DB)
	if err := orchestration.CreateTables(); err != nil {
		logging.Logf("CMDB", "工具编排建表失败: %v", err)
	}

	handlers.InitNotificationConfigWays(cfg.Notification.Ways)

	// 配置管理页面：这 7 个键以 config 表为唯一运行时来源。注册热应用钩子，
	// 并用表内容覆盖启动时从文件注入的基准值（无行 → 内置默认，即「新库默认为空」）。
	handlers.SetDynamicConfigApplyHook(applyDynamicConfig)
	handlers.ApplyDynamicConfigs()

	// ---- Monitor Items & Alert Events ----
	if _, err := handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS monitor_items (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			target_host TEXT NOT NULL,
			target_port INTEGER NOT NULL,
			check_interval INTEGER NOT NULL DEFAULT 10,
			enabled BOOLEAN DEFAULT TRUE,
			notify_channels JSONB DEFAULT '[]',
			alert_message TEXT DEFAULT '',
			repeat_notify BOOLEAN DEFAULT FALSE,
			created_by TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`); err != nil {
		logging.Logf("CMDB", "monitor_items 建表失败: %v", err)
	}
	if _, err := handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_monitor_items_enabled ON monitor_items(enabled)`); err != nil {
		logging.Logf("CMDB", "monitor_items 索引创建失败: %v", err)
	}

	if _, err := handlers.DB.Exec(`
		CREATE TABLE IF NOT EXISTS alert_events (
			id TEXT PRIMARY KEY,
			monitor_item_id TEXT NOT NULL,
			item_name TEXT NOT NULL,
			target_host TEXT NOT NULL,
			target_port INTEGER NOT NULL,
			alert_type TEXT NOT NULL,
			message TEXT DEFAULT '',
			status TEXT DEFAULT 'pending',
			notified_channels TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			resolved_at TIMESTAMPTZ
		)
	`); err != nil {
		logging.Logf("CMDB", "alert_events 建表失败: %v", err)
	}
	if _, err := handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_alert_events_status ON alert_events(status)`); err != nil {
		logging.Logf("CMDB", "alert_events 索引创建失败: %v", err)
	}
	if _, err := handlers.DB.Exec(`CREATE INDEX IF NOT EXISTS idx_alert_events_monitor_item ON alert_events(monitor_item_id)`); err != nil {
		logging.Logf("CMDB", "alert_events 索引创建失败: %v", err)
	}

	var mPresets []monitor.MonitorPreset
	for _, p := range cfg.MonitorPresets {
		mPresets = append(mPresets, monitor.MonitorPreset{Name: p.Name, Host: p.Host, Port: p.Port, Desc: p.Desc})
	}
	monitor.Init(handlers.DB, mPresets)
	// 端口检查的分布式锁复用 SCHEDULER.redis_*（monitor 原来会自己再解析一遍 local_config.yaml 的 REDIS 段，已去掉）
	monitor.SetRedis(cfg.Scheduler.RedisAddr, cfg.Scheduler.RedisPassword, cfg.Scheduler.RedisDB)
	// 通知里的报告链接前缀不再有配置项：完全使用后端自动学习到的前端访问地址（config 表 FRONTEND_ORIGIN）
	monitor.SetFrontendOriginProvider(func() string {
		return handlers.LearnedOrigin(handlers.ConfigKeyFrontendOrigin)
	})

	inspection.SendReportNotification = monitor.SendInspectionReport

	if err := inspection.SeedPresetTemplates(); err != nil {
		logging.Logf("CMDB", "巡检种子模板插入失败: %v", err)
	}
	if err := inspection.SeedDefaultReportTemplate(); err != nil {
		logging.Logf("CMDB", "默认报告模板插入失败: %v", err)
	}
	if err := inspection.SeedDefaultSuites(); err != nil {
		logging.Logf("CMDB", "默认巡检套件插入失败: %v", err)
	}
	toolsDir := cfg.InspectionTools
	if toolsDir == "" {
		toolsDir = "inspection_tools"
	}
	if err := inspection.SeedInspectionScripts(toolsDir); err != nil {
		logging.Logf("CMDB", "巡检脚本初始化失败: %v", err)
	}

	monitor.StartBackground()
	go inspection.StartScheduler(60 * time.Second)
	go inspection.StartAssetDiscoveryScheduler(60 * time.Second)
	go func() {
		// 定时空值告警巡检（每 5 分钟轮询一次，根据模型配置的告警模式与小时间隔执行）
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if !handlers.CheckAllModelNullAlertsConcurrently() {
				log.Printf("[null-alert] 上一轮扫描尚未结束，本轮跳过")
			}
		}
	}()

	// ===== Surveillance Center (native) =====
	var survLogLevel string
	if cfg.Surveillance.LogLevel != "" {
		survLogLevel = cfg.Surveillance.LogLevel
	} else {
		survLogLevel = "info"
	}
	log.Printf("[surveillance] init with log_level=%s metric_checker_concurrency=%d", survLogLevel, cfg.Surveillance.MetricCheckerConcur)
	var survRedis *surveillance.InitRedisCfg
	if cfg.Scheduler.RedisAddr != "" {
		// Redis 配置唯一来源：SCHEDULER.redis_*（原顶层 REDIS 段已删除）
		survRedis = &surveillance.InitRedisCfg{
			Addr:     cfg.Scheduler.RedisAddr,
			Password: cfg.Scheduler.RedisPassword,
			DB:       cfg.Scheduler.RedisDB,
		}
	}
	surveillance.Init(handlers.DB, surveillance.Config{
		Port:                cfg.Surveillance.Port,
		ListenAddr:          cfg.Surveillance.ListenAddr,
		LogLevel:            survLogLevel,
		DataRefresh:         cfg.Surveillance.DataRefresh,
		MetricCheckerConcur: cfg.Surveillance.MetricCheckerConcur,
	}, survRedis)
	surveillance.StartBackground()

	if cfg.MinIO.Server != "" && cfg.MinIO.User != "" {
		ep := fmt.Sprintf("%s:%d", cfg.MinIO.Server, cfg.MinIO.Port)
		if err := minio.Init(ep, cfg.MinIO.User, cfg.MinIO.Password, cfg.MinIO.Bucket, cfg.MinIO.UseSSL); err != nil {
			logging.Logf("CMDB", "MinIO 初始化失败，仅使用本地存储: %v", err)
			log.Printf("[minio] init failed (will use local storage only): %v", err)
		}
	}

	slog.Info("cmdb server starting", "port", cfg.Server.Port)

	r := mux.NewRouter()
	r.Use(corsMiddleware)
	r.Use(authMiddleware)
	r.Use(rateLimitMiddleware)

	api := r.PathPrefix("/api").Subrouter()

	// Model Settings
	api.HandleFunc("/models", handlers.WithPermission(handlers.ListModelSettings, "model:read")).Methods("GET")
	api.HandleFunc("/models", handlers.WithPermission(handlers.CreateModelSetting, "model:create")).Methods("POST")
	api.HandleFunc("/models/test-field-alert", handlers.WithPermission(handlers.TestFieldAlertNotification, "model:update")).Methods("POST")
	api.HandleFunc("/models/{id}", handlers.WithPermission(handlers.GetModelSetting, "model:read")).Methods("GET")
	api.HandleFunc("/models/{id}", handlers.WithPermission(handlers.UpdateModelSetting, "model:update")).Methods("PUT")
	api.HandleFunc("/models/{id}", handlers.WithPermission(handlers.DeleteModelSetting, "model:delete")).Methods("DELETE")
	api.HandleFunc("/models/{id}/copy", handlers.WithPermission(handlers.CopyModelSetting, "model:create")).Methods("POST")
	// 双向解除关联关系：支持在关系的目标模型（B 侧）删除由源模型自动生成的反向关系字段
	api.HandleFunc("/models/{id}/relation-fields/detach", handlers.WithPermission(handlers.DetachModelRelationField, "model:update")).Methods("POST")

	// Model Instances
	api.HandleFunc("/model-instances/meta/model-definitions", handlers.WithPermission(handlers.ListModelInstanceModels, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/meta/relation-options", handlers.WithPermission(handlers.RelationOptions, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/meta/auto-match", handlers.WithPermission(handlers.AutoMatchRelationsHandler, "model-instance:update")).Methods("POST")
	api.HandleFunc("/model-instances/meta/auto-match/status", handlers.WithPermission(handlers.AutoMatchRelationsStatusHandler, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/meta/auto-match/runs", handlers.WithPermission(handlers.ListAutoMatchRunsHandler, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/display-script/test", handlers.WithPermission(handlers.TestDisplayScript, "model:update")).Methods("POST")
	api.HandleFunc("/model-instances/alerts", handlers.WithPermission(handlers.CheckModelAlerts, "model-instance:read")).Methods("GET")
	api.HandleFunc("/models/alerts", handlers.WithPermission(handlers.CheckModelAlerts, "model-instance:read")).Methods("GET")
	api.HandleFunc("/network-segments/circles", func(w http.ResponseWriter, r *http.Request) {
		handlers.JsonOK(w, []any{})
	}).Methods("GET")
	// 模型「文件」类型字段的上传/下载
	api.HandleFunc("/model-files/upload", handlers.WithAnyPermission(handlers.UploadModelFieldFile, "model-instance:create", "model-instance:update")).Methods("POST")
	api.HandleFunc("/model-files/{id}", handlers.WithPermission(handlers.DownloadModelFieldFile, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances", handlers.WithPermission(handlers.ListModelInstances, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances", handlers.WithPermission(handlers.CreateModelInstance, "model-instance:create")).Methods("POST")
	api.HandleFunc("/model-instances/batch-delete", handlers.WithPermission(handlers.BatchDeleteModelInstances, "model-instance:delete")).Methods("DELETE")
	api.HandleFunc("/model-instances/batch-update", handlers.WithPermission(handlers.BatchUpdateModelInstancesHandler, "model-instance:update")).Methods("POST")
	api.HandleFunc("/model-instances/batch-update/status", handlers.WithPermission(handlers.BatchUpdateModelStatusHandler, "model-instance:update")).Methods("GET")
	api.HandleFunc("/model-instances/delete-by-model", handlers.WithPermission(handlers.DeleteAllModelInstances, "model-instance:delete")).Methods("DELETE")
	api.HandleFunc("/model-instances/batch-import", handlers.WithPermission(handlers.BatchImportModelInstances, "model-instance:create")).Methods("POST")
	api.HandleFunc("/model-instances/batch-import-multi", handlers.WithPermission(handlers.BatchImportModelInstancesMulti, "model-instance:create")).Methods("POST")
	api.HandleFunc("/model-instances/compliance/start", handlers.WithPermission(handlers.StartDataComplianceCheck, "model-instance:read")).Methods("POST")
	api.HandleFunc("/model-instances/compliance/jobs", handlers.WithPermission(handlers.ListComplianceJobs, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/compliance/latest", handlers.WithPermission(handlers.GetLatestComplianceJob, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/compliance/results/{job_id}", handlers.WithPermission(handlers.GetDataComplianceResults, "model-instance:read")).Methods("GET")
	// 以下两个接口仅被工作看板（Dashboard 页面）消费，按 dashboard:read 收口
	api.HandleFunc("/model-instances/count", handlers.WithPermission(handlers.GetModelInstancesCounts, "dashboard:read")).Methods("GET")
	api.HandleFunc("/model-instance-changes", handlers.WithPermission(handlers.ListModelInstanceChanges, "instance-changes:read")).Methods("GET")
	api.HandleFunc("/model-instance-changes/batch-delete", handlers.WithPermission(handlers.BatchDeleteModelInstanceChanges, "instance-changes:delete")).Methods("POST")
	api.HandleFunc("/model-definitions", handlers.WithPermission(handlers.ListModelInstanceModels, "dashboard:read")).Methods("GET")
	api.HandleFunc("/model-instances/{id}/inverse-relations", handlers.WithPermission(handlers.GetInverseRelations, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/{id}/related-ports", handlers.WithPermission(handlers.GetRelatedPorts, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/{id}/field-alerts", handlers.WithPermission(handlers.ListInstanceFieldAlerts, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/{id}/link-impact", handlers.WithPermission(handlers.GetLinkImpact, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/{id}/changes", handlers.WithPermission(handlers.ListInstanceChanges, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/{id}", handlers.WithPermission(handlers.GetModelInstance, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-instances/{id}", handlers.WithPermission(handlers.UpdateModelInstance, "model-instance:update")).Methods("PUT")
	api.HandleFunc("/model-instances/{id}", handlers.WithPermission(handlers.DeleteModelInstance, "model-instance:delete")).Methods("DELETE")

	// VC管理专用路由（独立 vc:* 权限点，与通用模型实例隔离）
	api.HandleFunc("/vc/model-definitions", handlers.WithPermission(handlers.ListModelInstanceModels, "vc:read")).Methods("GET")
	api.HandleFunc("/vc/relation-options", handlers.WithPermission(handlers.RelationOptions, "vc:read")).Methods("GET")
	api.HandleFunc("/vc/model-instances", handlers.WithPermission(handlers.ListModelInstances, "vc:read")).Methods("GET")
	api.HandleFunc("/vc/model-instances", handlers.WithPermission(handlers.CreateModelInstance, "vc:create")).Methods("POST")
	api.HandleFunc("/vc/model-instances/batch-delete", handlers.WithPermission(handlers.BatchDeleteModelInstances, "vc:delete")).Methods("DELETE")
	api.HandleFunc("/vc/model-instances/{id}/inverse-relations", handlers.WithPermission(handlers.GetInverseRelations, "vc:relation")).Methods("GET")
	api.HandleFunc("/vc/model-instances/{id}/field-alerts", handlers.WithPermission(handlers.ListInstanceFieldAlerts, "vc:alert")).Methods("GET")
	api.HandleFunc("/vc/model-instances/{id}/link-impact", handlers.WithPermission(handlers.GetLinkImpact, "vc:alert")).Methods("GET")
	api.HandleFunc("/vc/model-instances/{id}", handlers.WithPermission(handlers.GetModelInstance, "vc:read")).Methods("GET")
	api.HandleFunc("/vc/model-instances/{id}", handlers.WithPermission(handlers.UpdateModelInstance, "vc:update")).Methods("PUT")
	api.HandleFunc("/vc/model-instances/{id}", handlers.WithPermission(handlers.DeleteModelInstance, "vc:delete")).Methods("DELETE")

	// 入库审批
	api.HandleFunc("/model-approvals", handlers.WithPermission(handlers.ListApprovals, "approval:read")).Methods("GET")
	api.HandleFunc("/model-approvals/batch-delete", handlers.WithPermission(handlers.BatchDeleteApprovals, "approval:delete")).Methods("POST")
	api.HandleFunc("/model-approvals/{id}", handlers.WithPermission(handlers.GetApproval, "approval:read")).Methods("GET")
	api.HandleFunc("/model-approvals/{id}", handlers.WithPermission(handlers.UpdateApproval, "approval:update")).Methods("PUT")
	api.HandleFunc("/model-approvals/{id}/approve", handlers.WithPermission(handlers.ApproveInstance, "approval:approve")).Methods("POST")
	api.HandleFunc("/model-approvals/{id}", handlers.WithPermission(handlers.DeleteApproval, "approval:delete")).Methods("DELETE")

	// 用户通知
	api.HandleFunc("/user-notifications", handlers.WithPermission(handlers.ListUserNotifications, "notification:read")).Methods("GET")
	api.HandleFunc("/user-notifications/unread-count", handlers.WithPermission(handlers.GetUnreadNotificationCount, "notification:read")).Methods("GET")
	api.HandleFunc("/user-notifications/{id}/read", handlers.WithPermission(handlers.MarkNotificationRead, "notification:mark-read")).Methods("PUT")

	// 模型关系拓扑
	api.HandleFunc("/model-topologies", handlers.WithPermission(handlers.ListTopologies, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-topologies", handlers.WithPermission(handlers.CreateTopology, "model-instance:create")).Methods("POST")
	api.HandleFunc("/model-topologies/{id}", handlers.WithPermission(handlers.GetTopology, "model-instance:read")).Methods("GET")
	api.HandleFunc("/model-topologies/{id}", handlers.WithPermission(handlers.UpdateTopology, "model-instance:update")).Methods("PUT")
	api.HandleFunc("/model-topologies/{id}", handlers.WithPermission(handlers.DeleteTopology, "model-instance:delete")).Methods("DELETE")

	// Auth
	auth := api.PathPrefix("/auth").Subrouter()
	auth.HandleFunc("/register", handlers.RegisterHandler).Methods("POST")
	auth.HandleFunc("/login", handlers.LoginHandler).Methods("POST")
	auth.HandleFunc("/ark/login", handlers.ArkLoginHandler).Methods("POST")
	auth.HandleFunc("/me", handlers.MeHandler).Methods("GET")
	auth.HandleFunc("/me/nav-style", handlers.UpdateMyNavStyleHandler).Methods("PUT")
	auth.HandleFunc("/logout", handlers.LogoutHandler).Methods("POST")
	auth.HandleFunc("/check-default-password", handlers.CheckDefaultPassword).Methods("GET")
	auth.HandleFunc("/check-first-use", handlers.CheckFirstUse).Methods("GET")
	auth.HandleFunc("/login-config", handlers.LoginConfigHandler).Methods("GET")

	// Chat
	api.HandleFunc("/chat", handlers.WithPermission(handlers.ChatHandler, "chat:use")).Methods("POST")

	// Scripts
	api.HandleFunc("/scripts", handlers.WithPermission(handlers.ListScripts, "script:read")).Methods("GET")
	api.HandleFunc("/scripts", handlers.WithPermission(handlers.CreateScript, "script:create")).Methods("POST")
	api.HandleFunc("/scripts/ai-generate", handlers.WithPermission(handlers.AIScriptGenerateHandler, "script:ai-generate")).Methods("POST")
	api.HandleFunc("/scripts/export", handlers.WithPermission(handlers.ExportScripts, "script:read")).Methods("POST")
	api.HandleFunc("/scripts/import", handlers.WithPermission(handlers.ImportScripts, "script:create")).Methods("POST")
	api.HandleFunc("/scripts/{id}", handlers.WithPermission(handlers.GetScript, "script:read")).Methods("GET")
	api.HandleFunc("/scripts/{id}", handlers.WithPermission(handlers.UpdateScript, "script:update")).Methods("PUT")
	api.HandleFunc("/scripts/{id}", handlers.WithPermission(handlers.DeleteScript, "script:delete")).Methods("DELETE")
	api.HandleFunc("/scripts/{id}/debug-status", handlers.WithPermission(handlers.UpdateScriptDebugStatus, "script:update")).Methods("PATCH")
	api.HandleFunc("/scripts/{id}/deps", handlers.WithPermission(handlers.UploadScriptDep, "script:update")).Methods("POST")
	// 大依赖包分片续传（避开网关单请求体限制，见 handlers_script_deps.go）
	api.HandleFunc("/scripts/{id}/deps/upload/init", handlers.WithPermission(handlers.InitScriptDepUpload, "script:update")).Methods("POST")
	api.HandleFunc("/scripts/{id}/deps/upload/chunk", handlers.WithPermission(handlers.UploadScriptDepChunk, "script:update")).Methods("POST")
	api.HandleFunc("/scripts/{id}/deps/upload/status", handlers.WithPermission(handlers.GetScriptDepUploadStatus, "script:update")).Methods("GET")
	api.HandleFunc("/scripts/{id}/deps/upload/complete", handlers.WithPermission(handlers.CompleteScriptDepUpload, "script:update")).Methods("POST")
	api.HandleFunc("/scripts/{id}/deps/upload/abort", handlers.WithPermission(handlers.AbortScriptDepUpload, "script:update")).Methods("POST")
	api.HandleFunc("/scripts/{id}/deps/{depId}", handlers.WithPermission(handlers.DeleteScriptDep, "script:update")).Methods("DELETE")

	// Linxi Chat
	api.HandleFunc("/linxi-chat/sessions", handlers.WithPermission(handlers.ListLinxiSessions, "linxi-chat:use")).Methods("GET")
	api.HandleFunc("/linxi-chat/sessions", handlers.WithPermission(handlers.CreateLinxiSession, "linxi-chat:use")).Methods("POST")
	api.HandleFunc("/linxi-chat/sessions/{id}", handlers.WithPermission(handlers.UpdateLinxiSession, "linxi-chat:use")).Methods("PUT")
	api.HandleFunc("/linxi-chat/sessions/{id}", handlers.WithPermission(handlers.DeleteLinxiSession, "linxi-chat:use")).Methods("DELETE")
	api.HandleFunc("/linxi-chat/sessions/{id}/messages", handlers.WithPermission(handlers.ListLinxiMessages, "linxi-chat:use")).Methods("GET")
	api.HandleFunc("/linxi-chat/sessions/{id}/messages", handlers.WithPermission(handlers.CreateLinxiMessage, "linxi-chat:use")).Methods("POST")
	api.HandleFunc("/linxi-chat/sessions/{id}/messages/{msgId}", handlers.WithPermission(handlers.UpdateLinxiMessage, "linxi-chat:use")).Methods("PUT")

	// Model Usage
	api.HandleFunc("/model-usage/record", handlers.RecordModelUsage).Methods("POST")
	api.HandleFunc("/model-usage/stats", handlers.ModelUsageStats).Methods("GET")
	api.HandleFunc("/model-usage/daily", handlers.ModelUsageDaily).Methods("GET")

	// Inspection History
	api.HandleFunc("/inspection-history", handlers.WithPermission(handlers.ListInspectionHistory, "inspection:use")).Methods("GET")
	api.HandleFunc("/inspection-history", handlers.WithPermission(handlers.CreateInspectionHistory, "inspection:use")).Methods("POST")
	api.HandleFunc("/inspection-history/batch-delete", handlers.WithPermission(handlers.BatchDeleteInspectionHistory, "task-history:delete")).Methods("POST")

	// Inspect Tasks
	api.HandleFunc("/inspect-tasks", handlers.WithPermission(handlers.CreateInspectTask, "inspection:use")).Methods("POST")
	api.HandleFunc("/inspect-tasks", handlers.WithPermission(handlers.ListInspectTasks, "inspection:use")).Methods("GET")
	api.HandleFunc("/inspect-tasks/{id}", handlers.WithPermission(handlers.GetInspectTask, "inspection:use")).Methods("GET")
	api.HandleFunc("/inspect-tasks/{id}", handlers.WithPermission(handlers.UpdateInspectTask, "inspection:use")).Methods("PATCH")

	// SSH History
	api.HandleFunc("/ssh-history", handlers.WithPermission(handlers.ListSshHistory, "ssh-history:read")).Methods("GET")
	api.HandleFunc("/ssh-history", handlers.WithPermission(handlers.CreateSshHistory, "ssh-history:create")).Methods("POST")
	api.HandleFunc("/ssh-history/batch-delete", handlers.WithPermission(handlers.BatchDeleteSshHistory, "task-history:delete")).Methods("POST")

	// Hosts
	api.HandleFunc("/hosts", handlers.WithPermission(handlers.ListHosts, "host:read")).Methods("GET")
	api.HandleFunc("/hosts/tags", handlers.WithPermission(handlers.ListHostTags, "host:read")).Methods("GET")
	api.HandleFunc("/hosts", handlers.WithPermission(handlers.CreateHost, "host:create")).Methods("POST")
	api.HandleFunc("/hosts/{id}", handlers.WithPermission(handlers.GetHost, "host:read")).Methods("GET")
	api.HandleFunc("/hosts/{id}", handlers.WithPermission(handlers.UpdateHost, "host:update")).Methods("PUT")
	api.HandleFunc("/hosts/{id}", handlers.WithPermission(handlers.DeleteHost, "host:delete")).Methods("DELETE")
	api.HandleFunc("/hosts/{id}/credentials", handlers.WithPermission(handlers.GetHostCredentials, "host:ssh")).Methods("GET")

	// Agents (CMDB Agent管理)
	api.HandleFunc("/agents", handlers.WithPermission(handlers.ListAgents, "agent:read")).Methods("GET")
	api.HandleFunc("/agents/download", handlers.DownloadAgent).Methods("GET")
	api.HandleFunc("/agents/config", handlers.DownloadAgentConfig).Methods("GET")
	api.HandleFunc("/agents/config/content", handlers.GetAgentConfigContent).Methods("GET")
	api.HandleFunc("/agents/version/latest", handlers.GetLatestAgentVersion).Methods("GET")
	api.HandleFunc("/agents/binary", handlers.WithPermission(handlers.UploadAgentBinary, "agent:update")).Methods("POST")
	// 删除已入库安装包：必须在 /agents/{id} 之前注册，避免 DELETE /agents/{id} 误匹配
	api.HandleFunc("/agents/binary", handlers.WithPermission(handlers.DeleteAgentBinary, "agent:update")).Methods("DELETE")
	// 分片续传上传通道（大文件刷新/断线可续传）：必须在 /agents/{id} 之前注册
	api.HandleFunc("/agents/binary/upload/init", handlers.WithPermission(handlers.InitAgentUpload, "agent:update")).Methods("POST")
	api.HandleFunc("/agents/binary/upload/chunk", handlers.WithPermission(handlers.UploadAgentChunk, "agent:update")).Methods("POST")
	api.HandleFunc("/agents/binary/upload/status", handlers.WithPermission(handlers.GetAgentUploadStatus, "agent:update")).Methods("GET")
	api.HandleFunc("/agents/binary/upload/complete", handlers.WithPermission(handlers.CompleteAgentUpload, "agent:update")).Methods("POST")
	api.HandleFunc("/agents/binary/upload/abort", handlers.WithPermission(handlers.AbortAgentUpload, "agent:update")).Methods("POST")
	api.HandleFunc("/agents/distribution", handlers.WithPermission(handlers.GetAgentDistribution, "agent:read")).Methods("GET")
	api.HandleFunc("/agents/batch-update", handlers.WithPermission(handlers.BatchUpdateAgents, "agent:update")).Methods("POST")
	api.HandleFunc("/agents/batch-uninstall", handlers.WithPermission(handlers.BatchUninstallAgents, "agent:update")).Methods("POST")
	// 全局卸载日志（顶部“卸载日志”入口）：必须在 /agents/{id} 之前注册，避免被匹配成 id
	api.HandleFunc("/agents/uninstall-logs", handlers.WithPermission(handlers.ListUninstallLogs, "agent:read")).Methods("GET")
	api.HandleFunc("/agents/{id}", handlers.WithPermission(handlers.GetAgent, "agent:read")).Methods("GET")
	api.HandleFunc("/agents/{id}", handlers.WithPermission(handlers.DeleteAgent, "agent:delete")).Methods("DELETE")
	api.HandleFunc("/agents/{id}/update", handlers.WithPermission(handlers.UpdateAgent, "agent:update")).Methods("POST")
	api.HandleFunc("/agents/{id}/uninstall", handlers.WithPermission(handlers.UninstallAgent, "agent:update")).Methods("POST")
	api.HandleFunc("/agents/{id}/uninstall/cancel", handlers.WithPermission(handlers.CancelUninstall, "agent:update")).Methods("POST")
	api.HandleFunc("/agents/{id}/exec", handlers.WithPermission(handlers.AgentExecute, "agent:exec")).Methods("POST")
	api.HandleFunc("/agents/{id}/data", handlers.WithPermission(handlers.GetAgentDataReports, "agent:read")).Methods("GET")
	api.HandleFunc("/agents/{id}/data/latest", handlers.WithPermission(handlers.GetAgentLatestData, "agent:read")).Methods("GET")
	api.HandleFunc("/agents/{id}/data/cleanup", handlers.WithPermission(handlers.CleanupAgentOldData, "agent:delete")).Methods("DELETE")
	api.HandleFunc("/agents/{id}/update-logs", handlers.WithPermission(handlers.GetAgentUpdateLogs, "agent:read")).Methods("GET")
	api.HandleFunc("/agents/{id}/fields", handlers.WithPermission(handlers.GetAgentFields, "agent:read")).Methods("GET")

	// Agent 模型采集脚本配置（前端配置 -> 心跳下发到 agent 的 models 目录）
	api.HandleFunc("/agents/{id}/collectible-models", handlers.WithPermission(handlers.ListCollectibleModels, "agent:read")).Methods("GET")
	api.HandleFunc("/agents/{id}/model-scripts", handlers.WithPermission(handlers.ListAgentModelScripts, "agent:read")).Methods("GET")
	api.HandleFunc("/agents/{id}/model-scripts/template", handlers.WithPermission(handlers.GetAgentModelScriptTemplate, "agent:read")).Methods("GET")
	api.HandleFunc("/agents/{id}/model-scripts", handlers.WithPermission(handlers.UpsertAgentModelScript, "agent:update")).Methods("POST")
	api.HandleFunc("/agents/{id}/model-scripts/{script}", handlers.WithPermission(handlers.DeleteAgentModelScript, "agent:update")).Methods("DELETE")

	// Agent API (不需要用户认证，由agent直接调用)
	api.HandleFunc("/agents/heartbeat", handlers.AgentHeartbeat).Methods("POST")
	api.HandleFunc("/agents/report", handlers.AgentDataReport).Methods("POST")
	// Agent 卸载完成回调（自我销毁前上报，免用户认证）
	api.HandleFunc("/agents/uninstall-report", handlers.AgentUninstallReport).Methods("POST")
	api.HandleFunc("/agents/bind-device", handlers.WithPermission(handlers.BindDevice, "agent:update")).Methods("POST")

	// Platform Feature Configs (feature toggles etc.)
	api.HandleFunc("/platform-configs/by-key/{key}", handlers.WithPermission(handlers.GetPlatformConfigByKey, "platform-feature:read")).Methods("GET")
	api.HandleFunc("/platform-configs", handlers.WithPermission(handlers.ListPlatformConfigs, "platform-feature:read")).Methods("GET")
	api.HandleFunc("/platform-configs", handlers.WithPermission(handlers.CreatePlatformConfig, "platform-feature:update")).Methods("POST")
	api.HandleFunc("/platform-configs/{id}", handlers.WithPermission(handlers.GetPlatformConfig, "platform-feature:read")).Methods("GET")
	api.HandleFunc("/platform-configs/{id}", handlers.WithPermission(handlers.UpdatePlatformConfig, "platform-feature:update")).Methods("PUT")
	api.HandleFunc("/platform-configs/{id}", handlers.WithPermission(handlers.DeletePlatformConfig, "platform-feature:update")).Methods("DELETE")

	// System Config (local_config.yaml in DB)
	api.HandleFunc("/config/runtime", handlers.RuntimeConfig).Methods("GET")

	// 关于平台：后端版本与更新日志（面向所有登录用户，仅需会话认证）
	api.HandleFunc("/system/about", handlers.GetSystemAbout).Methods("GET")

	// 配置管理页面：维护原配置文件中已支持动态化的配置键（THINK_MODEL 等，保存即生效）
	api.HandleFunc("/system-configs", handlers.WithPermission(handlers.ListSystemConfigs, "system-config:read")).Methods("GET")
	api.HandleFunc("/system-configs/{key}", handlers.WithPermission(handlers.UpdateSystemConfig, "system-config:update")).Methods("PUT")
	api.HandleFunc("/system-configs/{key}/reset", handlers.WithPermission(handlers.ResetSystemConfig, "system-config:update")).Methods("POST")

	// 登录页品牌图片：上传需配置管理权限；读取免鉴权（登录页未登录也要显示 Logo / 站点图标）
	api.HandleFunc("/brand-images/upload", handlers.WithPermission(handlers.UploadBrandImage, "system-config:update")).Methods("POST", "OPTIONS")
	api.HandleFunc("/brand-images/files/{filename}", handlers.ServeBrandImage).Methods("GET")

	api.HandleFunc("/command-blacklist", handlers.WithPermission(handlers.GetCommandBlacklist, "command-blacklist:read")).Methods("GET")

	// Notification Configs
	api.HandleFunc("/notification-configs", handlers.WithPermission(handlers.ListNotificationConfigs, "notification-config:read")).Methods("GET")
	api.HandleFunc("/notification-configs", handlers.WithPermission(handlers.CreateNotificationConfig, "notification-config:update")).Methods("POST")
	api.HandleFunc("/notification-configs/test", handlers.WithPermission(handlers.TestNotificationConfig, "notification-config:update")).Methods("POST")
	api.HandleFunc("/notification-configs/{id}", handlers.WithPermission(handlers.GetNotificationConfig, "notification-config:read")).Methods("GET")
	api.HandleFunc("/notification-configs/{id}", handlers.WithPermission(handlers.UpdateNotificationConfig, "notification-config:update")).Methods("PUT")
	api.HandleFunc("/notification-configs/{id}", handlers.WithPermission(handlers.DeleteNotificationConfig, "notification-config:update")).Methods("DELETE")

	// Graphs (图谱)
	api.HandleFunc("/graphs", handlers.WithPermission(handlers.ListAIGraphs, "ai-graph:read")).Methods("GET")
	api.HandleFunc("/graphs", handlers.WithPermission(handlers.CreateAIGraph, "ai-graph:update")).Methods("POST")
	api.HandleFunc("/graphs/{id}", handlers.WithPermission(handlers.GetAIGraph, "ai-graph:read")).Methods("GET")
	api.HandleFunc("/graphs/{id}", handlers.WithPermission(handlers.UpdateAIGraph, "ai-graph:update")).Methods("PUT")
	api.HandleFunc("/graphs/{id}", handlers.WithPermission(handlers.DeleteAIGraph, "ai-graph:update")).Methods("DELETE")

	// 图谱链路查询：查看/预览（chain-query）、AI 问答（query）、拓扑扩展（expand）
	// 历史上这三个端点由外部 graph-server 提供，迁入 Go 后遗漏了路由注册，
	// 曾通过 proxyPrefixes 匿名放行，现统一走会话认证 + ai-graph:read 权限。
	api.HandleFunc("/graph/chain-query", handlers.WithPermission(handlers.HandleChainQuery, "ai-graph:read")).Methods("POST")
	api.HandleFunc("/graph/query", handlers.WithPermission(handlers.QueryGraph, "ai-graph:read")).Methods("POST")
	api.HandleFunc("/graph/expand", handlers.WithPermission(handlers.HandleExpandGraph, "ai-graph:read")).Methods("GET")

	// Data Validity (数据有效性维护)
	api.HandleFunc("/data-validity/rules", handlers.WithPermission(handlers.ListDataValidityRules, "data-validity:read")).Methods("GET")
	api.HandleFunc("/data-validity/rules", handlers.WithPermission(handlers.CreateDataValidityRule, "data-validity:update")).Methods("POST")
	api.HandleFunc("/data-validity/rules/{id}", handlers.WithPermission(handlers.GetDataValidityRule, "data-validity:read")).Methods("GET")
	api.HandleFunc("/data-validity/rules/{id}", handlers.WithPermission(handlers.UpdateDataValidityRule, "data-validity:update")).Methods("PUT")
	api.HandleFunc("/data-validity/rules/{id}", handlers.WithPermission(handlers.DeleteDataValidityRule, "data-validity:update")).Methods("DELETE")
	api.HandleFunc("/data-validity/rules/{id}/toggle", handlers.WithPermission(handlers.ToggleDataValidityRule, "data-validity:update")).Methods("PATCH")
	api.HandleFunc("/data-validity/rules/{id}/trigger", handlers.WithPermission(handlers.TriggerDataValidityCheck, "data-validity:update")).Methods("POST")
	api.HandleFunc("/data-validity/result/{id}", handlers.WithPermission(handlers.GetDataValidityResult, "data-validity:read")).Methods("GET")
	api.HandleFunc("/data-validity/results", handlers.WithPermission(handlers.ListDataValidityResults, "data-validity:read")).Methods("GET")
	// 时效白名单：白名单内的实例不受模型「时效配置」规则约束
	api.HandleFunc("/data-validity/whitelist", handlers.WithPermission(handlers.ListDataValidityWhitelist, "data-validity:read")).Methods("GET")
	api.HandleFunc("/data-validity/whitelist", handlers.WithPermission(handlers.AddDataValidityWhitelist, "data-validity:update")).Methods("POST")
	api.HandleFunc("/data-validity/whitelist", handlers.WithPermission(handlers.RemoveDataValidityWhitelist, "data-validity:update")).Methods("DELETE")

	// Permissions
	api.HandleFunc("/permissions", handlers.WithPermission(handlers.ListPermissions, "permission:manage")).Methods("GET")
	api.HandleFunc("/permissions", handlers.WithPermission(handlers.CreatePermission, "permission:manage")).Methods("POST")
	api.HandleFunc("/permissions/{id}", handlers.WithPermission(handlers.DeletePermission, "permission:manage")).Methods("DELETE")

	// Roles
	api.HandleFunc("/roles", handlers.WithPermission(handlers.ListRoles, "permission:manage")).Methods("GET")
	api.HandleFunc("/roles", handlers.WithPermission(handlers.CreateRole, "permission:manage")).Methods("POST")
	api.HandleFunc("/roles/{id}", handlers.WithPermission(handlers.UpdateRole, "permission:manage")).Methods("PUT")
	api.HandleFunc("/roles/{id}", handlers.WithPermission(handlers.DeleteRole, "permission:manage")).Methods("DELETE")
	api.HandleFunc("/roles/{id}/permissions", handlers.WithPermission(handlers.GetRolePermissions, "permission:manage")).Methods("GET")
	api.HandleFunc("/roles/{id}/permissions", handlers.WithPermission(handlers.AssignRolePermissions, "permission:manage")).Methods("POST")

	// Users (admin)
	api.HandleFunc("/users", handlers.WithPermission(handlers.ListUsers, "user:manage")).Methods("GET")
	api.HandleFunc("/users", handlers.WithPermission(handlers.CreateUser, "user:manage")).Methods("POST")
	api.HandleFunc("/users/{id}", handlers.WithPermission(handlers.DeleteUser, "user:manage")).Methods("DELETE")
	api.HandleFunc("/users/{id}/disable", handlers.WithPermission(handlers.ToggleUserDisabled, "user:manage")).Methods("PATCH")
	api.HandleFunc("/users/{id}/password", handlers.WithPermission(handlers.ChangePassword, "user:manage")).Methods("PUT")
	api.HandleFunc("/users/{id}/roles", handlers.WithPermission(handlers.GetUserRoles, "permission:manage")).Methods("GET")
	api.HandleFunc("/users/{id}/roles", handlers.WithPermission(handlers.AssignUserRoles, "permission:manage")).Methods("POST")
	api.HandleFunc("/users/{id}/permissions", handlers.WithPermission(handlers.GetUserPermissions, "permission:manage")).Methods("GET")
	api.HandleFunc("/users/{id}/direct-permissions", handlers.WithPermission(handlers.GetUserDirectPermissions, "permission:manage")).Methods("GET")
	api.HandleFunc("/users/{id}/direct-permissions", handlers.WithPermission(handlers.AssignUserDirectPermissions, "permission:manage")).Methods("POST")

	// User Groups
	api.HandleFunc("/user-groups", handlers.WithPermission(handlers.ListUserGroups, "permission:manage")).Methods("GET")
	api.HandleFunc("/user-groups", handlers.WithPermission(handlers.CreateUserGroup, "permission:manage")).Methods("POST")
	api.HandleFunc("/user-groups/{id}", handlers.WithPermission(handlers.UpdateUserGroup, "permission:manage")).Methods("PUT")
	api.HandleFunc("/user-groups/{id}", handlers.WithPermission(handlers.DeleteUserGroup, "permission:manage")).Methods("DELETE")
	api.HandleFunc("/user-groups/{id}/members", handlers.WithPermission(handlers.GetGroupMembers, "permission:manage")).Methods("GET")
	api.HandleFunc("/user-groups/{id}/members", handlers.WithPermission(handlers.AddGroupMembers, "permission:manage")).Methods("POST")
	api.HandleFunc("/user-groups/{groupId}/members/{userId}", handlers.WithPermission(handlers.RemoveGroupMember, "permission:manage")).Methods("DELETE")
	api.HandleFunc("/user-groups/{id}/roles", handlers.WithPermission(handlers.GetGroupRoles, "permission:manage")).Methods("GET")
	api.HandleFunc("/user-groups/{id}/roles", handlers.WithPermission(handlers.AssignGroupRoles, "permission:manage")).Methods("POST")
	api.HandleFunc("/user-groups/{id}/permissions", handlers.WithPermission(handlers.GetGroupPermissions, "permission:manage")).Methods("GET")

	// Resource Permissions
	api.HandleFunc("/resource-permissions", handlers.WithPermission(handlers.ListResourcePermissions, "permission:manage")).Methods("GET")
	api.HandleFunc("/resource-permissions", handlers.WithPermission(handlers.CreateResourcePermission, "permission:manage")).Methods("POST")
	api.HandleFunc("/resource-permissions/batch", handlers.WithPermission(handlers.BatchCreateResourcePermissions, "permission:manage")).Methods("POST")
	api.HandleFunc("/resource-permissions/{id}", handlers.WithPermission(handlers.DeleteResourcePermission, "permission:manage")).Methods("DELETE")

	// Data Scope Rules
	api.HandleFunc("/data-scopes", handlers.WithPermission(handlers.ListDataScopeRules, "permission:manage")).Methods("GET")
	api.HandleFunc("/data-scopes", handlers.WithPermission(handlers.CreateDataScopeRule, "permission:manage")).Methods("POST")
	api.HandleFunc("/data-scopes/{id}", handlers.WithPermission(handlers.UpdateDataScopeRule, "permission:manage")).Methods("PUT")
	api.HandleFunc("/data-scopes/{id}", handlers.WithPermission(handlers.DeleteDataScopeRule, "permission:manage")).Methods("DELETE")
	api.HandleFunc("/model-instances/batch-grant-permissions", handlers.WithPermission(handlers.BatchGrantResourcePermissions, "model-instance:update")).Methods("POST")

	// Home Search API
	api.HandleFunc("/home", handlers.WithPermission(handlers.HomeHandler, "home:read")).Methods("GET")
	api.HandleFunc("/global-search", handlers.WithPermission(handlers.GlobalSearch, "home:read")).Methods("GET")
	api.HandleFunc("/dashboard/system-overview", handlers.WithPermission(handlers.GetSystemOverview, "dashboard:read")).Methods("GET")
	api.HandleFunc("/dashboard/model-data-validity", handlers.WithPermission(handlers.GetModelDataValidity, "dashboard:read")).Methods("GET")

	// Permission Check
	api.HandleFunc("/check-permission", handlers.CheckPermission).Methods("GET")

	// Hosts inspect & AI SSH (host CRUD registered above)
	api.HandleFunc("/hosts/{host_id}/inspect", handlers.WithPermission(handlers.StartHostInspect, "inspection:use")).Methods("POST")
	api.HandleFunc("/hosts/{host_id}/inspect", handlers.WithPermission(handlers.GetHostInspect, "inspection:use")).Methods("GET")
	api.HandleFunc("/hosts/{host_id}/inspect/cancel", handlers.WithPermission(handlers.CancelInspectTask, "inspection:use")).Methods("POST")
	api.HandleFunc("/hosts/{host_id}/ai-ssh", handlers.WithPermission(handlers.AIHostSSH, "host:ssh")).Methods("POST")

	// Debug script
	api.HandleFunc("/debug-script", handlers.WithPermission(handlers.DebugScript, "script-debug:execute")).Methods("POST")
	// 调试执行超时（供前端换算轮询兜底窗口，超时值改到配置文件里后不能再由前端写死）
	api.HandleFunc("/debug-timeout", handlers.WithPermission(handlers.GetDebugTimeout, "script-debug:read")).Methods("GET")
	api.HandleFunc("/debug-script/running", handlers.WithPermission(handlers.ListRunningDebugScripts, "script-debug:read")).Methods("GET")
	api.HandleFunc("/debug-script/history", handlers.WithPermission(handlers.DebugScriptHistory, "script-debug:read")).Methods("GET")
	api.HandleFunc("/debug-script/history/batch-delete", handlers.WithPermission(handlers.BatchDeleteDebugTasks, "script-debug:delete")).Methods("POST")
	api.HandleFunc("/debug-script/{task_id}", handlers.WithPermission(handlers.GetDebugScriptResult, "script-debug:read")).Methods("GET")
	api.HandleFunc("/debug-script/{task_id}", handlers.WithPermission(handlers.CancelDebugScript, "script-debug:execute")).Methods("DELETE")

	// Script versions (scripts CRUD registered above)
	api.HandleFunc("/scripts/{script_id}/versions", handlers.WithPermission(handlers.ListScriptVersions, "script:read")).Methods("GET")
	api.HandleFunc("/scripts/{script_id}/versions", handlers.WithPermission(handlers.CreateScriptVersion, "script:update")).Methods("POST")
	api.HandleFunc("/scripts/{script_id}/versions/{version_id}", handlers.WithPermission(handlers.GetScriptVersion, "script:read")).Methods("GET")
	api.HandleFunc("/scripts/{script_id}/versions/{version_id}", handlers.WithPermission(handlers.DeleteScriptVersion, "script:delete")).Methods("DELETE")

	// Product docs
	api.HandleFunc("/product-docs", handlers.WithPermission(handlers.ListProductDocs, "product-docs:read")).Methods("GET")
	api.HandleFunc("/product-docs", handlers.WithPermission(handlers.CreateProductDoc, "product-docs:create")).Methods("POST")
	api.HandleFunc("/product-docs/upload", handlers.WithPermission(handlers.UploadDocImage, "product-docs:create")).Methods("POST")
	api.HandleFunc("/product-docs/uploads/{filename}", handlers.WithPermission(handlers.ServeDocUpload, "product-docs:read")).Methods("GET")
	api.HandleFunc("/product-docs/{doc_id}", handlers.WithPermission(handlers.GetProductDoc, "product-docs:read")).Methods("GET")
	api.HandleFunc("/product-docs/{doc_id}", handlers.WithPermission(handlers.UpdateProductDoc, "product-docs:update")).Methods("PUT")
	api.HandleFunc("/product-docs/{doc_id}", handlers.WithPermission(handlers.DeleteProductDoc, "product-docs:delete")).Methods("DELETE")

	// Remote debug (execute native; read endpoints reuse native remote-debug-tasks handlers)
	api.HandleFunc("/remote-debug/execute", handlers.WithPermission(handlers.StartRemoteDebug, "script-debug:execute")).Methods("POST")
	api.HandleFunc("/remote-debug/running", handlers.WithPermission(handlers.ListRunningRemoteDebugTasks, "script-debug:read")).Methods("GET")
	api.HandleFunc("/remote-debug/history", handlers.WithPermission(handlers.ListRemoteDebugHistory, "script-debug:read")).Methods("GET")
	api.HandleFunc("/remote-debug/{id}", handlers.WithPermission(handlers.GetRemoteDebugTask, "script-debug:read")).Methods("GET")
	// 取消远程调试：终止 SSH 会话与远端进程
	api.HandleFunc("/remote-debug/{id}", handlers.WithPermission(handlers.CancelRemoteDebugTask, "script-debug:execute")).Methods("DELETE")

	// Scheduled Tasks
	api.HandleFunc("/tasks", handlers.WithPermission(handlers.ListTasks, "task:read")).Methods("GET")
	api.HandleFunc("/tasks", handlers.WithPermission(handlers.CreateTask, "task:create")).Methods("POST")
	api.HandleFunc("/tasks/running-executions", handlers.WithPermission(handlers.ListRunningExecutions, "task:read")).Methods("GET")
	api.HandleFunc("/tasks/all-executions", handlers.WithPermission(handlers.ListAllTaskExecutions, "task:read")).Methods("GET")
	api.HandleFunc("/tasks/{id}", handlers.WithPermission(handlers.GetTask, "task:read")).Methods("GET")
	api.HandleFunc("/tasks/{id}", handlers.WithPermission(handlers.UpdateTask, "task:update")).Methods("PUT")
	api.HandleFunc("/tasks/{id}", handlers.WithPermission(handlers.DeleteTask, "task:delete")).Methods("DELETE")
	api.HandleFunc("/tasks/{id}/executions", handlers.WithPermission(handlers.RunTaskNow, "task:execute")).Methods("POST")
	api.HandleFunc("/tasks/{id}/executions", handlers.WithPermission(handlers.ListTaskExecutions, "task:read")).Methods("GET")
	api.HandleFunc("/task-executions/{execId}", handlers.WithPermission(handlers.GetTaskExecution, "task:read")).Methods("GET")
	api.HandleFunc("/task-executions/batch-delete", handlers.WithPermission(handlers.BatchDeleteTaskExecutions, "task-history:delete")).Methods("POST")
	// 任务历史中的巡检中心周期执行记录、资产发现执行记录（数据同在 CMDB 库，删除权限同上）
	api.HandleFunc("/inspection/periodic-records/batch-delete", handlers.WithPermission(handlers.BatchDeleteInspectionPeriodicRecords, "task-history:delete")).Methods("POST")
	api.HandleFunc("/inspection/asset-discovery-records/batch-delete", handlers.WithPermission(handlers.BatchDeleteAssetDiscoveryRecords, "task-history:delete")).Methods("POST")

	// Scheduler info & manual trigger
	api.HandleFunc("/scheduler/info", handlers.WithPermission(schedulerInfoHandler, "scheduler:read")).Methods("GET")
	api.HandleFunc("/scheduler/trigger", handlers.WithPermission(schedulerTriggerHandler, "scheduler:execute")).Methods("POST")

	// Redis sync API (internal, guarded by X-Internal-Token; in-process callers
	// such as internal/inspection now call scheduler directly instead of HTTP)
	api.HandleFunc("/redis/sync-task", internalOnly(redisSyncHandler)).Methods("POST")
	api.HandleFunc("/redis/remove-task", internalOnly(redisRemoveHandler)).Methods("POST")

	// Async Jobs
	api.HandleFunc("/async-jobs/{id}", handlers.WithPermission(handlers.GetAsyncJobStatus, "model-instance:read")).Methods("GET")
	api.HandleFunc("/async-jobs", handlers.WithPermission(handlers.ListAsyncJobs, "model-instance:read")).Methods("GET")
	api.HandleFunc("/async-jobs/batch-delete", handlers.WithPermission(handlers.BatchDeleteAsyncJobs, "task-history:delete")).Methods("POST")

	// Remote Debug Tasks
	api.HandleFunc("/remote-debug-tasks", handlers.WithPermission(handlers.CreateRemoteDebugTask, "script-debug:execute")).Methods("POST")
	api.HandleFunc("/remote-debug-tasks/running", handlers.WithPermission(handlers.ListRunningRemoteDebugTasks, "script-debug:read")).Methods("GET")
	api.HandleFunc("/remote-debug-tasks/history", handlers.WithPermission(handlers.ListRemoteDebugHistory, "script-debug:read")).Methods("GET")
	api.HandleFunc("/remote-debug-tasks/history/batch-delete", handlers.WithPermission(handlers.BatchDeleteRemoteDebugTasks, "script-debug:delete")).Methods("POST")
	api.HandleFunc("/remote-debug-tasks/{id}", handlers.WithPermission(handlers.GetRemoteDebugTask, "script-debug:read")).Methods("GET")
	api.HandleFunc("/remote-debug-tasks/{id}", handlers.WithPermission(handlers.UpdateRemoteDebugTask, "script-debug:execute")).Methods("PATCH")
	// 取消远程调试（与 /remote-debug/{id} 等价，供 remote-debug-tasks 前缀调用）
	api.HandleFunc("/remote-debug-tasks/{id}", handlers.WithPermission(handlers.CancelRemoteDebugTask, "script-debug:execute")).Methods("DELETE")

	// Agent Debug Tasks
	api.HandleFunc("/agent-debug-tasks", handlers.WithPermission(handlers.CreateAgentDebugTask, "script-debug:execute")).Methods("POST")
	api.HandleFunc("/agent-debug-tasks/history", handlers.WithPermission(handlers.ListAgentDebugHistory, "script-debug:read")).Methods("GET")
	api.HandleFunc("/agent-debug-tasks/history/batch-delete", handlers.WithPermission(handlers.BatchDeleteAgentDebugTasks, "script-debug:delete")).Methods("POST")
	api.HandleFunc("/agent-debug-tasks/{id}", handlers.WithPermission(handlers.GetAgentDebugTask, "script-debug:read")).Methods("GET")
	api.HandleFunc("/agent-debug-tasks/{id}", handlers.WithPermission(handlers.UpdateAgentDebugTask, "script-debug:execute")).Methods("PATCH")
	// 取消 Agent 调试：断开下发并通知各 Agent 终止正在执行的脚本
	api.HandleFunc("/agent-debug-tasks/{id}", handlers.WithPermission(handlers.CancelAgentDebugTask, "script-debug:execute")).Methods("DELETE")

	// Asset Discovery Categories
	api.HandleFunc("/asset-discovery-categories", handlers.WithPermission(handlers.ListAssetDiscoveryCategories, "asset-discovery:read")).Methods("GET")
	api.HandleFunc("/asset-discovery-categories", handlers.WithPermission(handlers.CreateAssetDiscoveryCategory, "asset-discovery:create")).Methods("POST")
	api.HandleFunc("/asset-discovery-categories/{id}", handlers.WithPermission(handlers.UpdateAssetDiscoveryCategory, "asset-discovery:update")).Methods("PUT")
	api.HandleFunc("/asset-discovery-categories/{id}", handlers.WithPermission(handlers.DeleteAssetDiscoveryCategory, "asset-discovery:delete")).Methods("DELETE")

	// Debug Tasks
	api.HandleFunc("/debug-tasks", handlers.WithPermission(handlers.CreateDebugTask, "script-debug:execute")).Methods("POST")
	api.HandleFunc("/debug-tasks/running", handlers.WithPermission(handlers.ListRunningDebugTasks, "script-debug:read")).Methods("GET")
	api.HandleFunc("/debug-tasks/history", handlers.WithPermission(handlers.ListDebugTaskHistory, "script-debug:read")).Methods("GET")
	api.HandleFunc("/debug-tasks/{id}", handlers.WithPermission(handlers.GetDebugTask, "script-debug:read")).Methods("GET")
	api.HandleFunc("/debug-tasks/{id}", handlers.WithPermission(handlers.UpdateDebugTask, "script-debug:execute")).Methods("PATCH")
	api.HandleFunc("/debug-tasks/{id}", handlers.WithPermission(handlers.DeleteDebugTask, "script-debug:read")).Methods("DELETE")

	// ========== Inspection Center, Orchestration & Monitor (native) ==========
	inspection.RegisterRoutes(api)
	orchestration.RegisterRoutes(api)
	monitor.RegisterRoutes(api)
	surveillance.RegisterRoutes(api)

	// ========== Assistant API (migrated from assistant-server, native handlers) ==========
	assistant := api.PathPrefix("/assistant").Subrouter()
	assistant.HandleFunc("/sessions", handlers.WithPermission(handlers.ListAssistantSessions, "assistant-chat:use")).Methods("GET")
	assistant.HandleFunc("/sessions", handlers.WithPermission(handlers.CreateAssistantSession, "assistant-chat:use")).Methods("POST")
	assistant.HandleFunc("/sessions", handlers.WithPermission(handlers.DeleteAllAssistantSessions, "assistant-chat:use")).Methods("DELETE")
	assistant.HandleFunc("/sessions/{id}", handlers.WithPermission(handlers.DeleteAssistantSession, "assistant-chat:use")).Methods("DELETE")
	assistant.HandleFunc("/sessions/{id}/messages", handlers.WithPermission(handlers.GetAssistantSessionMessages, "assistant-chat:use")).Methods("GET")
	// 后台任务（run）：查询任务与 HTTP 连接解耦，支持刷新后恢复与断点续传
	assistant.HandleFunc("/runs/active", handlers.WithPermission(handlers.ListActiveAssistantRuns, "assistant-chat:use")).Methods("GET")
	assistant.HandleFunc("/runs/{run_id}/stream", handlers.WithPermission(handlers.StreamAssistantRun, "assistant-chat:use")).Methods("GET")
	assistant.HandleFunc("/runs/{run_id}/cancel", handlers.WithPermission(handlers.CancelAssistantRun, "assistant-chat:use")).Methods("POST")
	assistant.HandleFunc("/query", handlers.WithPermission(handlers.AssistantQueryHandler, "assistant-chat:use")).Methods("POST")
	assistant.HandleFunc("/impact-query", handlers.WithPermission(handlers.AssistantImpactQueryHandler, "assistant-chat:use")).Methods("POST")
	assistant.HandleFunc("/execute-operation", handlers.WithPermission(handlers.AssistantExecutePendingOperation, "assistant-chat:use")).Methods("POST")
	assistant.HandleFunc("/cancel-operation", handlers.WithPermission(handlers.AssistantCancelPendingOperation, "assistant-chat:use")).Methods("POST")
	// 系统配置 API（复用 config 表的已有处理器）
	assistant.HandleFunc("/config", handlers.WithPermission(handlers.ListConfigs, "assistant-chat:use")).Methods("GET")
	assistant.HandleFunc("/config", handlers.WithPermission(handlers.CreateConfig, "assistant-chat:use")).Methods("POST")
	assistant.HandleFunc("/config/{key}", handlers.WithPermission(handlers.GetConfig, "assistant-chat:use")).Methods("GET")
	assistant.HandleFunc("/config/{key}", handlers.WithPermission(handlers.UpdateConfig, "assistant-chat:use")).Methods("PUT")
	assistant.HandleFunc("/config/{key}", handlers.WithPermission(handlers.DeleteConfig, "assistant-chat:use")).Methods("DELETE")

	// ========== Native IDC routes (migrated from graph-server) ==========
	handlers.RegisterIDCRoutes(api)

	// ========== Native Nav & Module Management routes ==========
	handlers.RegisterNavModuleRoutes(api)

	// ========== Native 运维工单 routes ==========
	handlers.RegisterOpsWorkOrderRoutes(api)

	// ========== Native Internal Message routes ==========
	handlers.RegisterInternalMessageRoutes(api)

	// ========== Native Password Management routes ==========
	handlers.RegisterPasswordRoutes(api)

	// ========== Native Feedback (意见反馈) routes ==========
	handlers.RegisterFeedbackRoutes(api)

	// ========== WebSSH interactive terminal (WebSocket) ==========
	// 鉴权由 authMiddleware 通过 ?token= 完成；权限在此处校验 host:ssh，
	// 未授权用户直接拒绝 WebSocket 升级（与 /hosts/{id}/credentials 保持一致）。
	r.HandleFunc("/ws/ssh", handlers.WithPermission(handlers.WebSSHHandler, "host:ssh")).Methods("GET")

	// Swagger JSON spec
	r.HandleFunc("/swagger/doc.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(docs.SwaggerInfo.ReadDoc()))
	}).Methods("GET")

	// Swagger UI
	r.PathPrefix("/swagger/").Handler(httpSwagger.Handler(
		httpSwagger.URL("/swagger/doc.json"),
		httpSwagger.DeepLinking(true),
		httpSwagger.DocExpansion("list"),
		httpSwagger.DomID("swagger-ui"),
	)).Methods("GET")

	addr := net.JoinHostPort(cfg.Server.ListenAddr, fmt.Sprint(cfg.Server.Port))
	logging.Logf("CMDB", "HTTP服务启动于 %s (SERVER.listen_addr=%s, SERVER.port=%d)", addr, cfg.Server.ListenAddr, cfg.Server.Port)
	logging.Logf("CMDB", "后端自调地址: %s", handlers.SelfAPIBase())

	// 超时要按接口分档：批量导入、拓扑、AI 分析等接口本身就是分钟级长请求，
	// 用一个全局 WriteTimeout 会把它们掐断。因此这里不设 WriteTimeout/ReadTimeout 的硬上限，
	// 只设 ReadHeaderTimeout（防慢速请求头攻击，与业务时长无关）和按路径放宽的 ReadTimeout。
	srv := newHTTPServer(addr, handlers.FrontendOriginProbe(corsMiddleware(r)))
	srvErr := make(chan error, 1)
	go func() {
		// FrontendOriginProbe：从请求头自动学习「用户访问前端的地址」「Agent 访问后端的地址」，
		// 替代原先 local_config.yaml 的 CMDB_AGENT_SERVER_URL / MONITOR.report_base_url（已删除）
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			srvErr <- err
			return
		}
		srvErr <- nil
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	var sig os.Signal
	select {
	case sig = <-quit:
		log.Printf("received signal %v, shutting down...", sig)
		logging.Logf("CMDB", "收到退出信号 (%v)，正在关闭...", sig)
	case err := <-srvErr:
		if err != nil {
			log.Fatalf("http server: %v", err)
		}
		return
	}

	// 先停 HTTP：等待在途请求收尾（最长 30s），不再接收新请求。
	// 之前是直接 Close 数据库连接，在途请求会读到 "database is closed"。
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("http server shutdown: %v", err)
		logging.Logf("CMDB", "HTTP 服务关闭超时: %v", err)
	}
	shutdownCancel()
	logging.Logf("CMDB", "HTTP 服务已停止接收请求")

	taskScheduler.Stop()
	handlers.StopAsyncJobWorker()

	if handlers.DB != nil {
		handlers.DB.Close()
	}
	logging.Logf("CMDB", "服务关闭")
	log.Println("server stopped")
}

var defaultProxyClient = &http.Client{
	Timeout: 0,
	Transport: &http.Transport{
		DisableCompression: true,
	},
}

func proxyTo(flaskBase string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		target := flaskBase + r.URL.Path
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		log.Printf("method=%s path=%s target=%s", r.Method, r.URL.Path, target)
		req, err := http.NewRequestWithContext(r.Context(), r.Method, target, r.Body)
		if err != nil {
			http.Error(w, `{"error":"proxy error"}`, 500)
			return
		}
		for k, v := range r.Header {
			if k == "Host" || k == "Content-Length" {
				continue
			}
			req.Header[k] = v
		}
		resp, err := defaultProxyClient.Do(req)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"forward failed: %s"}`, err), 502)
			return
		}
		defer resp.Body.Close()
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)

		isSSE := strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream")
		if isSSE {
			flusher, ok := w.(http.Flusher)
			if !ok {
				io.Copy(w, resp.Body)
				return
			}
			buf := make([]byte, 256)
			for {
				n, readErr := resp.Body.Read(buf)
				if n > 0 {
					w.Write(buf[:n])
					flusher.Flush()
				}
				if readErr != nil {
					break
				}
			}
		} else {
			io.Copy(w, resp.Body)
		}
	}
}

func getConfigFromDB(key string) string {
	if handlers.DB == nil {
		return ""
	}
	var value string
	err := handlers.DB.QueryRow(`SELECT value FROM config WHERE key=$1`, key).Scan(&value)
	if err != nil {
		return ""
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(value), &raw); err != nil {
		var s string
		if err := json.Unmarshal([]byte(value), &s); err == nil {
			return s
		}
		return value
	}
	if s, ok := raw["base_url"].(string); ok {
		return s
	}
	return ""
}
