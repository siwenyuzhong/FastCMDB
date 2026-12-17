package main

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

// 三份环境配置文件里的 EXEC_TIMEOUT 段必须能解析进 Config。
// 这里用非严格模式：配置文件里存在结构体没声明的键是正常的（其他子系统在用），
// 但 EXEC_TIMEOUT 的每一个键都必须有对应字段，否则「配了不生效」很难发现。
func TestExecTimeoutSectionParses(t *testing.T) {
	files := []string{"local_config.yaml", "test_config.yaml", "prd_config.yaml"}
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Skipf("配置文件不存在: %v", err)
		}

		// 先按原始结构确认 EXEC_TIMEOUT 段里的键都能对上 Config 的 yaml tag
		var raw struct {
			ExecTimeout map[string]any `yaml:"EXEC_TIMEOUT"`
		}
		if err := yaml.Unmarshal(data, &raw); err != nil {
			t.Fatalf("%s 解析失败: %v", name, err)
		}
		if len(raw.ExecTimeout) == 0 {
			t.Fatalf("%s 缺少 EXEC_TIMEOUT 段", name)
		}
		for k := range raw.ExecTimeout {
			if !execTimeoutKeys[k] {
				t.Errorf("%s EXEC_TIMEOUT 存在代码里没有的键 %q（拼写错误会导致配置不生效）", name, k)
			}
		}

		// 再用结构体解析，确认每个键都能落到 Config 字段上
		// （配置文件里还有 SESSION/SURVEILLANCE 等由其他子系统读取的段，所以不能用严格模式；
		//  THINK_MODEL/LOGIN_PAGE/ARK/NAVIGATIONBAR_STYLE/NOTIFICATION/PYTHON*_PATH/FEISHU/OPS_WORKORDER
		//  已改由「配置管理」页面维护（config 表为唯一来源），不再出现在配置文件中）
		var cfg Config
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			t.Fatalf("%s 解析失败: %v", name, err)
		}
		et := cfg.ExecTimeout

		// 配置文件里显式写出的值必须等于「EXEC_TIMEOUT 统一」后的基线值（三份环境文件保持一致）。
		// 注意：internal/execfg 的代码默认值仍是统一前的旧行为（保证零配置时行为不变），
		// 本测试锁定的是文件里显式配置的超时基线；改动这些值必须三份文件与本基线同步修改。
		want := map[string][2]int{
			"script_debug_sec":    {et.ScriptDebugSec, 1800},
			"task_sec":            {et.TaskSec, 1800},
			"workflow_sec":        {et.WorkflowSec, 1800},
			"workflow_node_sec":   {et.WorkflowNodeSec, 300},
			"display_script_sec":  {et.DisplayScriptSec, 300},
			"ssh_exec_sec":        {et.SSHExecSec, 1800},
			"agent_exec_sec":      {et.AgentExecSec, 1800},
			"host_inspect_sec":    {et.HostInspectSec, 1800},
			"inspection_sec":      {et.InspectionSec, 1800},
			"asset_discovery_sec": {et.AssetDiscoverySec, 1800},
			"probe_sec":           {et.ProbeSec, 5},
			"metric_script_sec":   {et.MetricScriptSec, 300},
			"field_alert_sec":     {et.FieldAlertSec, 300},
			"async_job_sec":       {et.AsyncJobSec, 1800},
			"validity_sec":        {et.ValiditySec, 1800},
			"agent_build_sec":     {et.AgentBuildSec, 300},
		}
		for key, pair := range want {
			if pair[0] <= 0 {
				t.Errorf("%s EXEC_TIMEOUT.%s 未解析到有效值（得到 %d）", name, key, pair[0])
				continue
			}
			if pair[0] != pair[1] {
				t.Errorf("%s EXEC_TIMEOUT.%s = %d，与统一超时基线 %d 不一致（改动配置文件默认值请三份文件与本测试同步说明）",
					name, key, pair[0], pair[1])
			}
		}

		// 旧键与新键同时写在配置里时，两者必须一致：实际生效的是 EXEC_TIMEOUT.task_sec，
		// 只改 SCHEDULER.task_timeout_min 会让人以为任务超时变了、其实没有。
		if cfg.Scheduler.TaskTimeoutMin > 0 && et.TaskSec != cfg.Scheduler.TaskTimeoutMin*60 {
			t.Errorf("%s SCHEDULER.task_timeout_min=%d 与 EXEC_TIMEOUT.task_sec=%d 不一致，实际生效的是后者",
				name, cfg.Scheduler.TaskTimeoutMin, et.TaskSec)
		}
	}
}

// execTimeoutKeys 是 Config（internal/execfg.Config）支持的键名集合。
var execTimeoutKeys = map[string]bool{
	"script_debug_sec": true, "task_sec": true, "workflow_sec": true,
	"workflow_node_sec": true, "display_script_sec": true, "ssh_exec_sec": true,
	"agent_exec_sec": true, "host_inspect_sec": true, "inspection_sec": true,
	"asset_discovery_sec": true, "probe_sec": true, "metric_script_sec": true,
	"field_alert_sec": true, "async_job_sec": true, "validity_sec": true,
	"agent_build_sec": true,
}

// Redis 配置现在只有 SCHEDULER.redis_* 一个来源（顶层 REDIS 段已删除），
// 这里覆盖地址规整：缺端口补 6379、IPv6 加方括号、空值表示不启用。
func TestNormalizeRedisAddr(t *testing.T) {
	cases := map[string]string{
		"":                    "",
		"   ":                 "",
		"10.105.100.92":       "10.105.100.92:6379",
		"10.105.100.92:6379":  "10.105.100.92:6379",
		"redis.internal:6380": "redis.internal:6380",
		"10.1.2.3:":           "10.1.2.3:6379", // 容错：结尾多一个冒号
		" 10.1.2.3 ":          "10.1.2.3:6379",
		"::1":                 "[::1]:6379",
		"[::1]:6379":          "[::1]:6379",
		"2001:db8::1":         "[2001:db8::1]:6379",
	}
	for in, want := range cases {
		if got := normalizeRedisAddr(in); got != want {
			t.Errorf("normalizeRedisAddr(%q) = %q, want %q", in, got, want)
		}
	}
}
