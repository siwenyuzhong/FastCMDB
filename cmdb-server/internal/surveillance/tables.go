package surveillance

import "database/sql"

// InitTables 初始化监控功能涉及的所有数据库表。
// 用于首次连接全新数据库时，一次性创建全部表，避免按需建表导致的表缺失。
// 所有建表语句均使用 IF NOT EXISTS，重复调用安全（幂等）。
func InitTables(db *sql.DB) {
	if db == nil {
		return
	}

	InitHostTable(db)
	InitSnmpInstallTable(db)
	initTemplateTables(db)
	initSysProbePolicyTable(db)
	initSysProbeHistoryTable(db)
	initSysProbeTaskTable(db)
	initMappingRuleTable(db)
	initCustomOidTable(db)
	initSysProbeResultTable(db)
	initHostsMonitorTables(db)
	initMetricRuleTable(db)
	initMetricRuleHistoryTable(db)
	initHostGroupTables(db)
	initWebProbeTables(db)
	initNotificationConfigTable(db)
}

// initNotificationConfigTable 建通知配置表（metric_checker.go 内联创建，此处统一抽出）
func initNotificationConfigTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS notification_configs (
		id TEXT PRIMARY KEY,
		config_type TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		enabled BOOLEAN DEFAULT FALSE,
		config JSONB DEFAULT '{}',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
}
