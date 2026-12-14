package monitor

import (
	"database/sql"
	"strings"
)

// MonitorPreset is a quick-select preset for adding a monitor item.
type MonitorPreset struct {
	Name string `json:"name"`
	Host string `json:"host"`
	Port int    `json:"port"`
	Desc string `json:"desc"`
}

var DB *sql.DB
var MonitorPresetsList []MonitorPreset

// frontendOriginProvider 由 main 注入：读取后端自动学习到的「用户浏览器访问 CMDB 前端」地址
// （config 表 FRONTEND_ORIGIN，见 handlers.FrontendOriginProbe）。
var frontendOriginProvider func() string

// Init wires the monitor service to the shared database and runtime config.
func Init(database *sql.DB, presets []MonitorPreset) {
	DB = database
	MonitorPresetsList = presets
}

// SetFrontendOriginProvider injects the auto-learned frontend origin resolver.
func SetFrontendOriginProvider(f func() string) {
	frontendOriginProvider = f
}

// ResolveReportBaseURL 通知里报告跳转链接的前缀。
//
// 唯一来源是后端从请求头自动学习到的前端访问地址（不再有 MONITOR.report_base_url 配置项）：
// 还没被浏览器访问过、或本节点尚未学到时返回空串，此时通知不带「查看报告」链接，
// 而不是给出一个可能错误的兜底地址。
func ResolveReportBaseURL() string {
	if frontendOriginProvider == nil {
		return ""
	}
	return normalizeBase(frontendOriginProvider())
}

func normalizeBase(v string) string {
	return strings.TrimRight(strings.TrimSpace(v), "/")
}

// StartBackground starts the port checker and distributed-lock redis client.
func StartBackground() {
	initRedis()
	safeGo("monitor-start-checker", startChecker)
}
