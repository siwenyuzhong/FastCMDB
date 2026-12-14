// Package execfg 是平台「执行超时」的唯一配置来源。
//
// 配置文件里的 EXEC_TIMEOUT 段（单位：秒）在启动时通过 Init 注入，之后所有执行路径
// ——工具库脚本调试/执行、定时任务、工具编排、字段值转换脚本，以及巡检中心、资产发现、
// 监控探测、字段告警等周期性任务——都只读本包的 getter，不再各自硬编码数值。
//
// 每个键都可以省略或填 0，此时回落到 defaults 中的默认值；默认值与统一配置之前各路径
// 的实际行为一一对应，因此不写 EXEC_TIMEOUT 段时平台行为不变。
package execfg

import (
	"fmt"
	"sync"
	"time"
)

// Config 对应配置文件里的 EXEC_TIMEOUT 段，数值单位统一为秒，<=0 表示使用默认值。
type Config struct {
	// ScriptDebugSec 工具库脚本执行/调试超时：本地执行、远程 SSH 执行、Agent 执行统一使用。
	ScriptDebugSec int `yaml:"script_debug_sec"`
	// TaskSec 定时任务与任务管理的超时：脚本单次执行、任务级 deadline、调度器任务超时。
	// 未配置时回落到旧键 SCHEDULER.task_timeout_min（分钟），两者都没配才用默认值。
	TaskSec int `yaml:"task_sec"`
	// WorkflowSec 工具编排：一次流程执行的超时，按「执行段」计算：定时器节点的等待时间不计入，
	// 等待结束后重新计时，避免「等到明天」被误判成执行超时。
	WorkflowSec int `yaml:"workflow_sec"`
	// WorkflowNodeSec 工具编排：单个脚本节点 / 条件判断节点的执行超时。
	WorkflowNodeSec int `yaml:"workflow_node_sec"`
	// DisplayScriptSec 字段值转换脚本（展示脚本/值脚本）的执行超时，测试按钮同样使用它。
	DisplayScriptSec int `yaml:"display_script_sec"`
	// SSHExecSec 远程 SSH 命令的执行超时（建连成功之后）。建连超时不在本段配置。
	SSHExecSec int `yaml:"ssh_exec_sec"`
	// AgentExecSec 服务端下发给 Agent 执行任务时：请求体里的 timeout 与等待结果的 HTTP 超时。
	AgentExecSec int `yaml:"agent_exec_sec"`
	// HostInspectSec 主机巡检/连通性检查中本地命令与远程会话的执行超时。
	HostInspectSec int `yaml:"host_inspect_sec"`
	// InspectionSec 巡检中心：任务配置里没有写 timeout 时的兜底执行超时。
	InspectionSec int `yaml:"inspection_sec"`
	// AssetDiscoverySec 资产发现 / 资产脚本执行 / 异步作业轮询的单次超时。
	AssetDiscoverySec int `yaml:"asset_discovery_sec"`
	// ProbeSec 监控探测：探测对象没有配置 timeout 时的兜底超时（SSH/SNMP/ICMP/TCP 等）。
	ProbeSec int `yaml:"probe_sec"`
	// MetricScriptSec 指标清洗规则脚本与探测结果映射脚本的执行超时。
	MetricScriptSec int `yaml:"metric_script_sec"`
	// FieldAlertSec 字段告警周期性检测单轮执行的超时。
	FieldAlertSec int `yaml:"field_alert_sec"`
	// AsyncJobSec 异步作业（后台长任务）的整体超时。
	AsyncJobSec int `yaml:"async_job_sec"`
	// ValiditySec 时效管理：时效规则脚本的执行超时。
	ValiditySec int `yaml:"validity_sec"`
	// AgentBuildSec Agent 二进制编译（服务端 go build）的执行超时。
	AgentBuildSec int `yaml:"agent_build_sec"`
}

// defaults 与各路径统一配置之前的硬编码值一致，保证零配置时行为不变。
// 编排和指标脚本原先完全没有超时（脚本挂死会永久占用协程），这里给一个兜底值。
var defaults = Config{
	ScriptDebugSec:    300,
	TaskSec:           600,
	WorkflowSec:       1800,
	WorkflowNodeSec:   300,
	DisplayScriptSec:  10,
	SSHExecSec:        300,
	AgentExecSec:      300,
	HostInspectSec:    120,
	InspectionSec:     300,
	AssetDiscoverySec: 300,
	ProbeSec:          5,
	MetricScriptSec:   60,
	FieldAlertSec:     25,
	AsyncJobSec:       1800,
	ValiditySec:       600,
	AgentBuildSec:     300,
}

var (
	mu  sync.RWMutex
	cur = withDefaults(Config{})
)

// Init 注入配置。legacyTaskMin 是旧键 SCHEDULER.task_timeout_min（分钟），
// 仅在 EXEC_TIMEOUT.task_sec 未配置时生效，保证老配置文件无缝兼容。
func Init(cfg Config, legacyTaskMin int) {
	if cfg.TaskSec <= 0 && legacyTaskMin > 0 {
		cfg.TaskSec = legacyTaskMin * 60
	}
	mu.Lock()
	cur = withDefaults(cfg)
	mu.Unlock()
}

// Get 返回当前生效的配置（缺省项已回填为默认值），可用于接口展示与启动日志。
func Get() Config {
	mu.RLock()
	defer mu.RUnlock()
	return cur
}

// withDefaults 把未配置（<=0）的项回填为默认值。
func withDefaults(c Config) Config {
	c.ScriptDebugSec = orDefault(c.ScriptDebugSec, defaults.ScriptDebugSec)
	c.TaskSec = orDefault(c.TaskSec, defaults.TaskSec)
	c.WorkflowSec = orDefault(c.WorkflowSec, defaults.WorkflowSec)
	c.WorkflowNodeSec = orDefault(c.WorkflowNodeSec, defaults.WorkflowNodeSec)
	c.DisplayScriptSec = orDefault(c.DisplayScriptSec, defaults.DisplayScriptSec)
	c.SSHExecSec = orDefault(c.SSHExecSec, defaults.SSHExecSec)
	c.AgentExecSec = orDefault(c.AgentExecSec, defaults.AgentExecSec)
	c.HostInspectSec = orDefault(c.HostInspectSec, defaults.HostInspectSec)
	c.InspectionSec = orDefault(c.InspectionSec, defaults.InspectionSec)
	c.AssetDiscoverySec = orDefault(c.AssetDiscoverySec, defaults.AssetDiscoverySec)
	c.ProbeSec = orDefault(c.ProbeSec, defaults.ProbeSec)
	c.MetricScriptSec = orDefault(c.MetricScriptSec, defaults.MetricScriptSec)
	c.FieldAlertSec = orDefault(c.FieldAlertSec, defaults.FieldAlertSec)
	c.AsyncJobSec = orDefault(c.AsyncJobSec, defaults.AsyncJobSec)
	c.ValiditySec = orDefault(c.ValiditySec, defaults.ValiditySec)
	c.AgentBuildSec = orDefault(c.AgentBuildSec, defaults.AgentBuildSec)
	return c
}

func orDefault(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

func dur(sec int) time.Duration { return time.Duration(sec) * time.Second }

// 各执行路径的超时读取入口。调用方无需再关心默认值与配置是否缺失。

func ScriptDebug() time.Duration    { return dur(Get().ScriptDebugSec) }
func Task() time.Duration           { return dur(Get().TaskSec) }
func Workflow() time.Duration       { return dur(Get().WorkflowSec) }
func WorkflowNode() time.Duration   { return dur(Get().WorkflowNodeSec) }
func DisplayScript() time.Duration  { return dur(Get().DisplayScriptSec) }
func SSHExec() time.Duration        { return dur(Get().SSHExecSec) }
func AgentExec() time.Duration      { return dur(Get().AgentExecSec) }
func HostInspect() time.Duration    { return dur(Get().HostInspectSec) }
func Inspection() time.Duration     { return dur(Get().InspectionSec) }
func AssetDiscovery() time.Duration { return dur(Get().AssetDiscoverySec) }
func Probe() time.Duration          { return dur(Get().ProbeSec) }
func MetricScript() time.Duration   { return dur(Get().MetricScriptSec) }
func FieldAlert() time.Duration     { return dur(Get().FieldAlertSec) }
func AsyncJob() time.Duration       { return dur(Get().AsyncJobSec) }
func Validity() time.Duration       { return dur(Get().ValiditySec) }
func AgentBuild() time.Duration     { return dur(Get().AgentBuildSec) }

// AgentExecSec 返回下发给 Agent 的执行超时整数秒：写入请求体的 timeout 字段。
// 其余路径需要「秒」这种文案时，直接用对应 getter 的 .Seconds()。
func AgentExecSec() int { return Get().AgentExecSec }

// Summary 汇总当前生效的超时配置，供启动日志打印，便于排查「某条路径到底用了多少秒」。
func Summary() string {
	c := Get()
	return fmt.Sprintf(
		"脚本调试=%ds 任务=%ds 编排(流程/节点)=%ds/%ds 值转换=%ds SSH执行=%ds Agent执行=%ds "+
			"主机巡检=%ds 巡检=%ds 资产发现=%ds 探测=%ds 指标脚本=%ds 字段告警=%ds 异步作业=%ds 时效=%ds Agent编译=%ds",
		c.ScriptDebugSec, c.TaskSec, c.WorkflowSec, c.WorkflowNodeSec, c.DisplayScriptSec,
		c.SSHExecSec, c.AgentExecSec, c.HostInspectSec, c.InspectionSec, c.AssetDiscoverySec,
		c.ProbeSec, c.MetricScriptSec, c.FieldAlertSec, c.AsyncJobSec, c.ValiditySec, c.AgentBuildSec)
}
