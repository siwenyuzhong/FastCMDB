// Package agentassets 提供内置的默认配置模板与示例脚本。
// 这些文件随二进制一起分发，agent 首次启动时会在缺失处自动生成，
// 避免用户拿到裸二进制后不知道该放哪些配置/示例。
package agentassets

import "embed"

// Templates 内嵌 configs 模板与 scripts/examples 示例脚本。
//
//go:embed configs/agent.yaml
//go:embed configs/fields.json
//go:embed all:scripts/examples
//go:embed all:scripts/models_examples
var Templates embed.FS
