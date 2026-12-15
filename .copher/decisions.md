# Decision log

Durable decisions and their rationale, recorded automatically when the conversation is compacted. Read on demand; settled decisions stay settled unless the user reopens them.

- 采用独立 Go module `mcp-server/`，不改 FastCMDB 源码，桥接进程用服务账号登录复用 CMDB 自带 RBAC，401 自动重登，凭据仅存环境变量。
- SDK 固定 `github.com/mark3labs/mcp-go v0.47.1`，兼容 Go 1.24，无需升级 toolchain。
- 传输默认 stdio（copher 管理进程），另支持 `-transport http -addr :8081`。
- 首版只读：`CMDB_ALLOW_WRITES=false`、`CMDB_ALLOW_DANGER=false`；写/高风险工具需显式开开关且用「预览→confirm=true」两段式。
- 工具签名用注解区分：只读工具 `readOnlyHint:true, destructiveHint:false`；写工具 `writeAnn`；高风险用 `dangerAnn`。
- 注册落到**项目级** `copher.jsonc`（copher deepMerge 叠加到全局配置，不覆盖其它设置），凭据只放 env，不入库不入 git——因该文件含明文密码，已加入 `.gitignore`。
- copher 配置格式是 `mcp.servers`（`type:"local"`），定义在 `~/ai_ideas/copher/internal/config/config.go:760`；配置路径由 `configPaths()`（`config.go:2026`）决定。
