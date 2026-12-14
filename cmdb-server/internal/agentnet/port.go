// Package agentnet 统一维护服务端反向访问 Agent（exec/status/update）时的地址与端口。
// Agent 侧监听端口默认为 5004（见 agent/configs/agent.yaml），
// 这里以单一来源提供，避免各处硬编码端口导致 connection refused。
package agentnet

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// DefaultAgentExecPort 与 agent 端 configs/agent.yaml 的 agent.port 默认值保持一致。
const DefaultAgentExecPort = 5004

// configuredPort 由服务端启动时从 local_config.yaml 的 Agent.agent_port 注入（见 SetExecPort）。
// 0 表示未配置，回退到环境变量 / 默认值。
var configuredPort int

// SetExecPort 设置服务端反向访问 Agent 时使用的端口（来源：local_config.yaml Agent.agent_port）。
// 仅接受合法的端口值；非正数或越界忽略，保持默认行为。
func SetExecPort(port int) {
	if port > 0 && port < 65536 {
		configuredPort = port
	}
}

// ExecPort 返回 Agent 可执行接口端口。优先级：
// 环境变量 CMDB_AGENT_EXEC_PORT > local_config.yaml(Agent.agent_port，经 SetExecPort 注入) > DefaultAgentExecPort。
func ExecPort() int {
	if v := strings.TrimSpace(os.Getenv("CMDB_AGENT_EXEC_PORT")); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 && p < 65536 {
			return p
		}
	}
	if configuredPort > 0 {
		return configuredPort
	}
	return DefaultAgentExecPort
}

// BaseURL 返回形如 http://<ip>:<port> 的 Agent 基础地址。
func BaseURL(ip string) string {
	return fmt.Sprintf("http://%s:%d", ip, ExecPort())
}

// ExecURL 返回 Agent 执行接口地址 http://<ip>:<port>/api/v1/exec。
func ExecURL(ip string) string {
	return BaseURL(ip) + "/api/v1/exec"
}

// ExecTaskURL 返回 Agent 单个执行任务的接口地址
// http://<ip>:<port>/api/v1/exec/task/<taskID>（GET 查询 / DELETE 取消）。
func ExecTaskURL(ip, taskID string) string {
	return ExecURL(ip) + "/task/" + taskID
}

// UpdateURL 返回 Agent 更新接口地址 http://<ip>:<port>/api/v1/update。
func UpdateURL(ip string) string {
	return BaseURL(ip) + "/api/v1/update"
}

// UninstallURL 返回 Agent 卸载接口地址 http://<ip>:<port>/api/v1/uninstall。
func UninstallURL(ip string) string {
	return BaseURL(ip) + "/api/v1/uninstall"
}

// Addr 返回 <ip>:<port> 形式的地址。
func Addr(ip string) string {
	return fmt.Sprintf("%s:%d", ip, ExecPort())
}
