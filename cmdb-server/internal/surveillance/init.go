package surveillance

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/redis/go-redis/v9"

	"cmdb-server/handlers"
)

// Config 监控功能配置（来自 cmdb-server local_config.yaml 的 SURVEILLANCE 段）
type Config struct {
	Port                int    `yaml:"port"`
	ListenAddr          string `yaml:"listen_addr"`
	LogLevel            string `yaml:"log_level"`
	DataRefresh         int    `yaml:"data_refresh_sec"`
	MetricCheckerConcur int    `yaml:"metric_checker_concurrency"`
}

// InitRedisCfg 供外部传入 Redis 连接信息，替代基于文件路径的配置加载
type InitRedisCfg struct {
	Addr     string
	Password string
	DB       int
}

var surveyCfg Config

// redisClientConfig 保存 Init 注入的 Redis 配置
var redisClientConfig *InitRedisCfg

// Init 初始化监控功能包：注入数据库连接与 Redis 配置
func Init(database *sql.DB, cfg Config, redisCfg *InitRedisCfg) {
	DB = database
	surveyCfg = cfg
	if cfg.MetricCheckerConcur > 0 {
		MaxConcurrentChecks = cfg.MetricCheckerConcur
	}
	redisClientConfig = redisCfg
	if redisCfg != nil && redisCfg.Addr != "" {
		initRedisClient(redisCfg)
	}
}

// writeJSON 输出 JSON 响应
func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func initRedisClient(cfg *InitRedisCfg) {
	redisClient = redis.NewClient(&redis.Options{
		Addr:     cfg.Addr,
		Password: cfg.Password,
		DB:       cfg.DB,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := redisClient.Ping(ctx).Err(); err != nil {
		log.Printf("[redis-lock] Redis connect failed: %v, distributed lock disabled", err)
		redisClient = nil
		return
	}
	log.Printf("[redis-lock] Redis connected: %s", cfg.Addr)
}

// RedisClient 返回当前 Redis 客户端（供后台任务使用）
func RedisClient() *redis.Client {
	return redisClient
}

// RegisterRoutes 注册 /api/surveillance/* 原生路由，使用 cmdb-server 统一权限中间件
func RegisterRoutes(api *mux.Router) {
	// 仪表盘路由
	api.HandleFunc("/surveillance/scenes", handlers.WithPermission(getScenes, "surveillance:read")).Methods("GET")
	api.HandleFunc("/surveillance/overview", handlers.WithPermission(getOverview, "surveillance:read")).Methods("GET")
	api.HandleFunc("/surveillance/alerts", handlers.WithPermission(getAlerts, "surveillance:read")).Methods("GET")
	api.HandleFunc("/surveillance/targets/{sceneId}", handlers.WithPermission(getTargets, "surveillance:read")).Methods("GET")
	api.HandleFunc("/surveillance/trend", handlers.WithPermission(getTrendData, "surveillance:read")).Methods("GET")
	api.HandleFunc("/surveillance/resources", handlers.WithPermission(getResourceRings, "surveillance:read")).Methods("GET")
	api.HandleFunc("/surveillance/middleware", handlers.WithPermission(getMiddlewareHealth, "surveillance:read")).Methods("GET")
	api.HandleFunc("/surveillance/probes", handlers.WithPermission(getProbeData, "surveillance:read")).Methods("GET")
	api.HandleFunc("/surveillance/processes", handlers.WithPermission(getProcessTop5, "surveillance:read")).Methods("GET")

	// 主机监控路由
	api.HandleFunc("/surveillance/host-monitor/hosts", handlers.WithPermission(ListHosts, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/host-monitor/hosts", handlers.WithPermission(CreateHost, "host-monitor:create")).Methods("POST")
	api.HandleFunc("/surveillance/host-monitor/hosts/{id}", handlers.WithPermission(GetHost, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/host-monitor/hosts/{id}", handlers.WithPermission(UpdateHost, "host-monitor:update")).Methods("PUT")
	api.HandleFunc("/surveillance/host-monitor/hosts/{id}", handlers.WithPermission(DeleteHost, "host-monitor:delete")).Methods("DELETE")
	api.HandleFunc("/surveillance/host-monitor/hosts/{id}/status", handlers.WithPermission(GetHostStatus, "host-monitor:read")).Methods("GET")

	// 探测模版路由
	api.HandleFunc("/surveillance/host-monitor/probe-templates", handlers.WithPermission(ListProbeTemplates, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/host-monitor/probe-templates", handlers.WithPermission(CreateProbeTemplate, "host-monitor:create")).Methods("POST")
	api.HandleFunc("/surveillance/host-monitor/probe-templates/{id}", handlers.WithPermission(UpdateProbeTemplate, "host-monitor:update")).Methods("PUT")
	api.HandleFunc("/surveillance/host-monitor/probe-templates/{id}", handlers.WithPermission(DeleteProbeTemplate, "host-monitor:delete")).Methods("DELETE")

	// 探测执行路由
	api.HandleFunc("/surveillance/host-monitor/probe", handlers.WithPermission(ProbeHosts, "host-monitor:create")).Methods("POST")
	api.HandleFunc("/surveillance/host-monitor/probe-status", handlers.WithPermission(GetProbeStatus, "host-monitor:read")).Methods("GET")

	// SNMP测试路由
	api.HandleFunc("/surveillance/host-monitor/test-snmp", handlers.WithPermission(TestSNMP, "host-monitor:create")).Methods("POST")

	// 探测任务状态路由
	api.HandleFunc("/surveillance/host-monitor/probe-task/running", handlers.WithPermission(GetRunningProbeTask, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/host-monitor/probe-task/{id}", handlers.WithPermission(GetProbeTask, "host-monitor:read")).Methods("GET")

	// 探测历史路由
	api.HandleFunc("/surveillance/host-monitor/probe-history", handlers.WithPermission(ListProbeHistory, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/host-monitor/probe-history/{id}", handlers.WithPermission(DeleteProbeHistory, "host-monitor:delete")).Methods("DELETE")

	// 主机探测历史路由
	api.HandleFunc("/surveillance/host-monitor/host/{id}/probe-history", handlers.WithPermission(GetHostProbeHistory, "host-monitor:read")).Methods("GET")

	// 系统信息探测策略路由
	api.HandleFunc("/surveillance/sys-probe-policies", handlers.WithPermission(ListSysProbePolicies, "probe-policy:read")).Methods("GET")
	api.HandleFunc("/surveillance/sys-probe-policies/presets", handlers.WithPermission(ListSysProbePresets, "probe-policy:read")).Methods("GET")
	api.HandleFunc("/surveillance/sys-probe-policies", handlers.WithPermission(CreateSysProbePolicy, "probe-policy:create")).Methods("POST")
	api.HandleFunc("/surveillance/sys-probe-policies/{id}", handlers.WithPermission(UpdateSysProbePolicy, "probe-policy:update")).Methods("PUT")
	api.HandleFunc("/surveillance/sys-probe-policies/{id}", handlers.WithPermission(DeleteSysProbePolicy, "probe-policy:delete")).Methods("DELETE")

	// 系统信息探测历史路由
	api.HandleFunc("/surveillance/sys-probe-history", handlers.WithPermission(ListSysProbeHistory, "probe-policy:read")).Methods("GET")
	api.HandleFunc("/surveillance/sys-probe-history", handlers.WithPermission(CreateSysProbeHistory, "probe-policy:create")).Methods("POST")
	api.HandleFunc("/surveillance/sys-probe-history/{id}", handlers.WithPermission(DeleteSysProbeHistory, "probe-policy:delete")).Methods("DELETE")

	// 系统信息探测任务路由
	api.HandleFunc("/surveillance/sys-probe-tasks", handlers.WithPermission(ListSysProbeTasks, "probe-policy:read")).Methods("GET")
	api.HandleFunc("/surveillance/sys-probe-tasks", handlers.WithPermission(CreateSysProbeTask, "probe-policy:create")).Methods("POST")
	api.HandleFunc("/surveillance/sys-probe-tasks/{id}", handlers.WithPermission(UpdateSysProbeTask, "probe-policy:update")).Methods("PUT")
	api.HandleFunc("/surveillance/sys-probe-tasks/{id}/run", handlers.WithPermission(RunSysProbeTask, "probe-policy:execute")).Methods("POST")
	api.HandleFunc("/surveillance/sys-probe-tasks/{id}", handlers.WithPermission(DeleteSysProbeTask, "probe-policy:delete")).Methods("DELETE")

	// 探测映射规则路由
	api.HandleFunc("/surveillance/sys-probe-mapping-rules", handlers.WithPermission(ListMappingRules, "probe-policy:read")).Methods("GET")
	api.HandleFunc("/surveillance/sys-probe-mapping-rules", handlers.WithPermission(CreateMappingRule, "probe-policy:create")).Methods("POST")
	api.HandleFunc("/surveillance/sys-probe-mapping-rules/{id}", handlers.WithPermission(UpdateMappingRule, "probe-policy:update")).Methods("PUT")
	api.HandleFunc("/surveillance/sys-probe-mapping-rules/{id}", handlers.WithPermission(DeleteMappingRule, "probe-policy:delete")).Methods("DELETE")

	// 自定义OID路由
	api.HandleFunc("/surveillance/sys-probe-custom-oids", handlers.WithPermission(ListCustomOids, "probe-policy:read")).Methods("GET")
	api.HandleFunc("/surveillance/sys-probe-custom-oids", handlers.WithPermission(CreateCustomOid, "probe-policy:create")).Methods("POST")
	api.HandleFunc("/surveillance/sys-probe-custom-oids/{id}", handlers.WithPermission(UpdateCustomOid, "probe-policy:update")).Methods("PUT")
	api.HandleFunc("/surveillance/sys-probe-custom-oids/{id}", handlers.WithPermission(DeleteCustomOid, "probe-policy:delete")).Methods("DELETE")

	// 主机监控数据路由
	api.HandleFunc("/surveillance/hosts-monitor", handlers.WithPermission(ListHostsMonitor, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/hosts-monitor", handlers.WithPermission(CreateHostsMonitor, "host-monitor:create")).Methods("POST")
	api.HandleFunc("/surveillance/hosts-monitor/{id}", handlers.WithPermission(UpdateHostsMonitor, "host-monitor:update")).Methods("PUT")
	api.HandleFunc("/surveillance/hosts-monitor/{id}", handlers.WithPermission(DeleteHostsMonitor, "host-monitor:delete")).Methods("DELETE")
	api.HandleFunc("/surveillance/hosts-monitor/batch", handlers.WithPermission(BatchUpdateHostsMonitor, "host-monitor:update")).Methods("POST")

	// 主机监控字段管理路由
	api.HandleFunc("/surveillance/hosts-monitor/fields", handlers.WithPermission(ListHostsMonitorFields, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/hosts-monitor/fields", handlers.WithPermission(CreateHostsMonitorField, "host-monitor:create")).Methods("POST")
	api.HandleFunc("/surveillance/hosts-monitor/fields/{id}", handlers.WithPermission(UpdateHostsMonitorField, "host-monitor:update")).Methods("PUT")
	api.HandleFunc("/surveillance/hosts-monitor/fields/{id}", handlers.WithPermission(DeleteHostsMonitorField, "host-monitor:delete")).Methods("DELETE")

	// 探测结果
	api.HandleFunc("/surveillance/sys-probe-results", handlers.WithPermission(ListSysProbeResults, "probe-policy:read")).Methods("GET")

	// 指标规则路由
	api.HandleFunc("/surveillance/metric-rules", handlers.WithPermission(ListMetricRules, "metric-rules:read")).Methods("GET")
	api.HandleFunc("/surveillance/metric-rules", handlers.WithPermission(CreateMetricRule, "metric-rules:create")).Methods("POST")
	api.HandleFunc("/surveillance/metric-rules/preview-field", handlers.WithPermission(PreviewFieldLatestValue, "metric-rules:read")).Methods("GET")
	api.HandleFunc("/surveillance/metric-rules/test-clean-rule", handlers.WithPermission(TestCleanRule, "metric-rules:execute")).Methods("POST")
	api.HandleFunc("/surveillance/metric-rules/{id}", handlers.WithPermission(UpdateMetricRule, "metric-rules:update")).Methods("PUT")
	api.HandleFunc("/surveillance/metric-rules/{id}", handlers.WithPermission(DeleteMetricRule, "metric-rules:delete")).Methods("DELETE")
	api.HandleFunc("/surveillance/metric-rules/{id}/test", handlers.WithPermission(TestMetricRule, "metric-rules:execute")).Methods("POST")
	api.HandleFunc("/surveillance/metric-rules/{id}/histories", handlers.WithPermission(ListMetricRuleHistories, "metric-rules:read")).Methods("GET")

	// 设备组路由
	api.HandleFunc("/surveillance/host-groups", handlers.WithPermission(ListHostGroups, "metric-rules:read")).Methods("GET")
	api.HandleFunc("/surveillance/host-groups", handlers.WithPermission(CreateHostGroup, "metric-rules:create")).Methods("POST")
	api.HandleFunc("/surveillance/host-groups/{id}", handlers.WithPermission(UpdateHostGroup, "metric-rules:update")).Methods("PUT")
	api.HandleFunc("/surveillance/host-groups/{id}", handlers.WithPermission(DeleteHostGroup, "metric-rules:delete")).Methods("DELETE")

	// 网页拨测路由
	api.HandleFunc("/surveillance/web-probes", handlers.WithPermission(ListWebProbes, "web-probe:read")).Methods("GET")
	api.HandleFunc("/surveillance/web-probes", handlers.WithPermission(CreateWebProbe, "web-probe:create")).Methods("POST")
	api.HandleFunc("/surveillance/web-probes/{id}", handlers.WithPermission(UpdateWebProbe, "web-probe:update")).Methods("PUT")
	api.HandleFunc("/surveillance/web-probes/{id}", handlers.WithPermission(DeleteWebProbe, "web-probe:delete")).Methods("DELETE")
	api.HandleFunc("/surveillance/web-probes/{id}/run", handlers.WithPermission(RunWebProbe, "web-probe:execute")).Methods("POST")
	api.HandleFunc("/surveillance/web-probes/{id}/records", handlers.WithPermission(ListWebProbeRecords, "web-probe:read")).Methods("GET")

	// SNMP安装路由
	api.HandleFunc("/surveillance/snmp-yum-sources", handlers.WithPermission(ListSnmpYumSources, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/snmp-yum-sources", handlers.WithPermission(CreateSnmpYumSource, "host-monitor:create")).Methods("POST")
	api.HandleFunc("/surveillance/snmp-yum-sources/{id}", handlers.WithPermission(UpdateSnmpYumSource, "host-monitor:update")).Methods("PUT")
	api.HandleFunc("/surveillance/snmp-yum-sources/{id}", handlers.WithPermission(DeleteSnmpYumSource, "host-monitor:delete")).Methods("DELETE")
	api.HandleFunc("/surveillance/snmp-installs", handlers.WithPermission(ListSnmpInstalls, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/snmp-installs/{id}", handlers.WithPermission(GetSnmpInstall, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/snmp-installs/{id}/logs", handlers.WithPermission(GetSnmpInstallHostLogs, "host-monitor:read")).Methods("GET")
	api.HandleFunc("/surveillance/snmp-installs", handlers.WithPermission(StartSnmpInstall, "host-monitor:create")).Methods("POST")

	// 通知配置路由
	api.HandleFunc("/surveillance/notification-configs", handlers.WithPermission(ListNotificationConfigs, "notification-config:read")).Methods("GET")

	// 设备类型路由
	api.HandleFunc("/surveillance/host-types", handlers.WithPermission(getHostTypes, "host-monitor:read")).Methods("GET")

	// 服务器指标路由
	api.HandleFunc("/surveillance/server-metrics", handlers.WithPermission(GetServerMetrics, "host-monitor:read")).Methods("GET")

	// 分布式探测状态路由
	api.HandleFunc("/surveillance/distributed/status", handlers.WithPermission(GetDistributedProbeStatusHandler, "host-monitor:read")).Methods("GET")
}

// GetDistributedProbeStatusHandler 获取分布式探测运行状态
// @Summary      获取分布式探测状态
// @Description  返回当前分布式探测的运行状态信息
// @Tags         监控概览
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /surveillance/distributed/status [get]
func GetDistributedProbeStatusHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, GetDistributedProbeStatus())
}

// StartBackground 启动所有后台任务（metric-checker、分布式探测、预置模板同步、周期/网页探测、历史清理）
func StartBackground() {
	if DB == nil {
		log.Printf("[surveillance] database not initialized, skip background start")
		return
	}

	// 首次连接（新库）时自动初始化全部监控表
	InitTables(DB)

	// 启动时同步预置模版（数据库初始化后执行）
	go LoadAndSyncPresets()

	// 启动探测历史清理定时任务（每天凌晨3点清理7天前的数据）
	safeGo("probe-history-cleanup", func() {
		for {
			now := time.Now()
			next := time.Date(now.Year(), now.Month(), now.Day()+1, 3, 0, 0, 0, now.Location())
			time.Sleep(next.Sub(now))
			// 单轮 panic 不能带走清理循环（退出后探测历史就永不清理）
			guardRound("probe-history-cleanup-round", func() { CleanupProbeHistory(7) })
		}
	})

	// 启动时同步所有周期探测任务
	go SyncPeriodicTasks()

	// 启动时同步所有网页拨测定时任务
	go SyncWebProbeTasks()

	// 启动指标检查定时器
	go StartMetricChecker()

	// 初始化分布式探测器
	addr := redisAddr()
	if addr != "" {
		distributedCfg := &DistributedProbeConfig{
			RedisAddr:     addr,
			RedisPassword: redisPassword(),
			RedisDB:       redisDB(),
			MaxConcurrent: 20,
			HeartbeatTTL:  30 * time.Second,
		}
		dp := InitDistributedProbe(distributedCfg)
		if dp != nil {
			dp.Start()
			log.Printf("[surveillance] Distributed probe mode enabled")
		} else {
			log.Printf("[surveillance] Distributed probe init failed, running in standalone mode")
		}
	} else {
		log.Printf("[surveillance] No Redis config found, running in standalone mode")
	}
}

func redisAddr() string {
	if redisClientConfig != nil {
		return redisClientConfig.Addr
	}
	return ""
}

func redisPassword() string {
	if redisClientConfig != nil {
		return redisClientConfig.Password
	}
	return ""
}

func redisDB() int {
	if redisClientConfig != nil {
		return redisClientConfig.DB
	}
	return 0
}
