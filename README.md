<p align="center">
  <img src=".github/assets/logo.jpg" width="96" alt="FastCMDB">
</p>
<p align="center">用 Go + React 开发的 CMDB 与运维一体化平台。</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go&logoColor=white" />
  <img alt="React" src="https://img.shields.io/badge/React-18-61DAFB?style=flat-square&logo=react&logoColor=black" />
  <img alt="PostgreSQL" src="https://img.shields.io/badge/PostgreSQL-15-336791?style=flat-square&logo=postgresql&logoColor=white" />
  <img alt="Redis" src="https://img.shields.io/badge/Redis-optional-DC382D?style=flat-square&logo=redis&logoColor=white" />
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-MIT-green?style=flat-square" /></a>
</p>

<p align="center">
  <img src=".github/assets/modules.png" alt="FastCMDB 模块启动台" width="900" />
</p>

FastCMDB 是一套面向企业的资产管理平台：模型化的 CMDB、多源数据采集、分布式任务调度、监控告警、巡检与运维工单都在一个后端里。前端提供 Launchpad 式模块启动台、侧边栏 / 顶栏双导航，以及基于 three.js 的 **3D 机房可视化**——机柜门可开合、设备 U 位实体建模、交换机端口按真实 UP/DOWN 着色。数据落在你自己的 PostgreSQL）。

---

### 安装

从源码构建（需要 Go 1.24+、Node 18+）：

```bash
# 前端：产出 frontend/dist（Nginx 静态目录）
cd frontend && npm ci && npm run build

# 后端：CGO_ENABLED=0 静态二进制，支持交叉编译
cd ../cmdb-server && ./build.sh build            # 本机平台
./build.sh build linux amd64                     # 指定目标平台
```

也可以直接一键打包并前台启动（自动按 `APP_ENV` 读取对应配置文件）：

```bash
cd cmdb-server
./build.sh run local        # local / test / prd
```

### 快速开始

依赖：**PostgreSQL 15+**（必须）、**Redis**（可选，多机调度 / 分布式锁 / 限流才用到）、**Python 3.12+**（执行采集与工具脚本时用到，依赖见 `requirements.txt`）。

```bash
# 1. 建库（默认库名 cmdb，见配置）
createdb cmdb

# 2. 改配置：cmdb-server/local_config.yaml
#    PG_SERVER / SERVER.port / SCHEDULER / ARK 等段落

# 3. 启动后端（首次使用按页面引导初始化管理员账号）
cd cmdb-server && ./build.sh dev local

# 4. 启动前端开发服务器（vite 已把 /api 代理到后端 5003）
cd frontend && npm run dev
# 打开 http://127.0.0.1:5173/
```

配置按环境区分：`local_config.yaml` / `test_config.yaml` / `prd_config.yaml`，由 `APP_ENV` 选择；`LOGIN_PAGE`、`ARK`、`THINK_MODEL` 等 8 个热配置段已迁移到「配置管理」页面维护，保存即生效、以数据库为准。

```yaml
PG_SERVER:                        # PostgreSQL 连接
  pg_server_addr: "127.0.0.1"
  pg_database: "cmdb"
SERVER:
  port: 5003                      # 后端监听端口，前端 /api 与 Agent 回调都指向它
SCHEDULER:
  redis_addr: "127.0.0.1:6379"    # 留空 = 单机模式，不需要 Redis 也能跑
ARK:                              # 方舟(ARK)三方登录对接
  enabled: true
  base_url: "http://ark.example.com/ark/"
  auto_create_user: true          # 三方认证通过后自动创建本地用户
```

### 功能模块

| 分组 | 模块 |
| --- | --- |
| 资产建模 | 模型配置 · 模型数据 · 模型视图 · 模数管理 · 入库审批 · 变更记录 · 时效管理 |
| 采集发现 | 资产发现 · VC管理（vCenter） · Agent管理 · 主机管理 · 工具库（采集脚本） |
| 任务编排 | 工作看板 · 任务管理 · 任务历史 · 工具编排（DAG） · 策略管理 |
| 监控告警 | 监控管理 · 主机监控 · 告警管理 · 巡检中心 · 网页拨测 · 指标管理 · 通知配置 · 站内信 |
| 机房可视化 | 机房管理（3D 机柜：U 位实体设备、端口灯、设备铭牌、真实端口状态联动） |
| 平台治理 | 权限管理 · 模块管理 · 配置管理 · API文档（Swagger） · 文档管理 · 意见反馈 · 运维工单（飞书审批） |
| AI 助手 | 首页对话 · 查询助手（自然语言查资产） · 巡检 AI 分析 · AI 生成脚本 |

### 能做什么

- **模型化 CMDB**：自定义模型与字段、模型间关联关系、拓扑视图，数据支持 Excel 导入导出与模版校验
- **自动关联**：按匹配规则定时扫描实例自动建立关联（如交换机 ↔ 端口、VM ↔ 宿主机），任务后台跑、刷新不中断
- **3D 机房**：机柜门开合动画、设备按 U 位实体建模、前面板端口墙按真实 UP/DOWN 着色、点击设备查看完整端口详情
- **多源采集**：内置 Agent（Linux/Windows）、SSH 下发、SNMP、VMware vCenter、华为/华三交换机、飞塔/山石防火墙等 Python 采集脚本
- **分布式调度**：PostgreSQL 轮询 + Redis 分布式锁，分片部署、并发上限、超时与重试全部配置化（`EXEC_TIMEOUT` 统一收口）
- **工具编排**：可视化 DAG 编排脚本工具，支持定时 / 事件触发，执行历史与产物留存
- **监控告警**：主机监控、网页拨测、指标规则、字段告警，通知渠道支持邮件 / 企业微信 / 飞书 / 钉钉 / Webhook 白名单
- **审批与工单**：模型数据入库审批流，运维工单（防火墙策略）直通飞书审批卡片
- **AI 能力**：统一大模型配置（`THINK_MODEL`），首页对话、自然语言查询、巡检 AI 分析、AI 生成脚本共用
- **企业认证**：普通账号登录与方舟（ARK）三方登录可同开可单选（`login_mode`），三方用户首次登录自动建号授权
- **细粒度权限**：模块 / 资源 / 操作三级授权，角色可自定义，命令黑名单管控执行安全

### 部署

生产部署走 Nginx：静态托管 `frontend/dist` + 反向代理 `/api` 到后端（需透传 `X-Forwarded-Host/Proto`，Agent 下载地址与报告链接前缀由后端自动推导）。

- [单节点部署](Nginx部署/单节点.md)（含 PostgreSQL / Redis 的 docker 命令与 Nginx 配置）
- [多节点部署](Nginx部署/多节点.md)（多后端实例 + 分片调度）

### 文档

- 在线 API 文档：启动后端后访问 `/swagger/index.html`，或平台内「API文档」页面
- [FastCMDB-CMDB同步手册](FastCMDB-CMDB同步手册.docx)：与既有 CMDB 的模型与数据同步流程
- 平台内「文档管理 / 产品文档」：使用手册与运维文档在线查阅

### 许可

内部项目，未经许可请勿对外分发。
