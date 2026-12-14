#!/usr/bin/env bash
#
# build.sh —— CMDB 后端自动打包 / 启动脚本
#
# 根据操作系统与架构自动编译后端（CGO_ENABLED=0 静态二进制），并支持启动。
# 后端 main.go 使用相对路径读取 ./<APP_ENV>_config.yaml、logs/、uploads/、AGENT_DIR 等，
# 因此无论二进制产物放在哪里，运行时的当前工作目录都固定在项目根目录。
#
# 打包命名参考：
#   Mac:     CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o cmdb-darwin-amd64 .
#   Linux:   CGO_ENABLED=0 GOOS=linux  GOARCH=amd64 go build -o cmdb-linux-amd64  .
#   LinArm:  CGO_ENABLED=0 GOOS=linux  GOARCH=arm64 go build -o cmdb-linux-arm64  .
#   Windows: CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o cmdb-windows-amd64.exe .
#
# 运行时环境（强依赖）:
#   后端启动前必须 export APP_ENV=local|prd|test，代码按环境自动读取对应配置文件：
#     local -> local_config.yaml   prd -> prd_config.yaml   test -> test_config.yaml
#   本脚本会在 run/dev/start/restart 前自动解析并 export APP_ENV；
#   若绕过本脚本手动 go run .，必须先 export APP_ENV（不设置时代码默认 local）。
#     手动示例:  export APP_ENV=test && go run .
#
# 示例
#- run / start / restart 支持环境参数，命令行优先于外部 APP_ENV：
#./build.sh run local/test/prd          # 打包并前台启动，APP_ENV=local/test/prd
# APP_ENV=local/test/prd ./build.sh start
#./build.sh restart local/test/prd
#- 新增 dev 命令，等价于 APP_ENV=local/test/prd go run .（同样先 export、先校验配置文件）：
#./build.sh dev local/test/prd
#
# 用法:
#   ./build.sh                      # 探测本机 OS/架构 → 打包 → 前台启动（默认 local 环境）
#   ./build.sh build                # 打包本机平台（不启动）
#   ./build.sh build linux arm64    # 打包指定目标 linux/arm64（不启动）
#   ./build.sh run [env]            # 打包本机平台 → 前台启动（env=local|prd|test，Ctrl+C 退出）
#   ./build.sh dev  [env]           # 不打包，直接 go run .（同样先 export APP_ENV）
#   ./build.sh start [env]          # 打包本机平台 → 后台启动（写 pid + 日志）
#   ./build.sh stop                 # 停止后台进程
#   ./build.sh restart [env]        # 停止 → 重新打包 → 后台启动
#   ./build.sh status               # 查看后台进程状态
#   ./build.sh all                  # 交叉编译全部目标平台到 dist/（不启动）
#   ./build.sh all --with-agent     # 后端全平台 + agent(cmdb-agent) 全平台
#
# 可选环境变量:
#   APP_ENV=local              运行环境（local|prd|test，命令行位置参数优先于该变量）
#   BIN_NAME=cmdb            后端产物基础名（默认 cmdb）
#   AGENT_BIN_NAME=cmdb-agent agent 产物基础名（默认 cmdb-agent）
#   DIST_DIR=dist            产物输出目录（默认 dist）
#   CGO=0                    是否启用 CGO（默认 0，静态编译）
#   LDFLAGS=...              自定义 -ldflags
#   BUILD_TAGS=...           go build -tags
#
set -euo pipefail

# ---------- 定位项目根目录（脚本所在目录） ----------
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

# ---------- 可配置项 ----------
BIN_NAME="${BIN_NAME:-cmdb}"
AGENT_BIN_NAME="${AGENT_BIN_NAME:-cmdb-agent}"
DIST_DIR="${DIST_DIR:-dist}"
CGO="${CGO:-0}"
BACKEND_ENTRY="."                 # 后端 main.go 在根目录
AGENT_DIR_REL="agent"             # agent 模块目录（独立 module cmdb-agent）
PID_FILE="$DIST_DIR/${BIN_NAME}.pid"
RUN_LOG="$DIST_DIR/${BIN_NAME}.run.log"
# 后端监听的默认端口（仅作提示，真实以 <APP_ENV>_config.yaml 的 SERVER 段为准）
DEFAULT_PORT=5003

# ---------- 颜色（仅在 TTY 下着色） ----------
if [[ -t 1 ]]; then
  C_INFO=$'\033[36m'; C_OK=$'\033[32m'; C_WARN=$'\033[33m'; C_ERR=$'\033[31m'; C_DIM=$'\033[2m'; C_END=$'\033[0m'
else
  C_INFO=""; C_OK=""; C_WARN=""; C_ERR=""; C_DIM=""; C_END=""
fi
log()  { printf '%s[build]%s %s\n' "$C_INFO" "$C_END" "$*"; }
ok()   { printf '%s[ ok  ]%s %s\n' "$C_OK"  "$C_END" "$*"; }
warn() { printf '%s[warn ]%s %s\n' "$C_WARN" "$C_END" "$*"; }
die()  { printf '%s[error]%s %s\n' "$C_ERR" "$C_END" "$*" >&2; exit 1; }

# ---------- 运行环境解析（强依赖：启动前必须 export APP_ENV） ----------
VALID_ENVS="local prd test"
APP_ENV="${APP_ENV:-local}"
CONFIG_FILE=""

# resolve_env: 校验环境名 → 校验配置文件存在 → export APP_ENV 供后端/go run 读取
# $1=命令行环境参数（可选，优先于外部传入的 APP_ENV）
resolve_env() {
  [[ -n "${1:-}" ]] && APP_ENV="$1"
  case " $VALID_ENVS " in
    *" $APP_ENV "*) ;;
    *) die "无效的 APP_ENV=${APP_ENV}（可选值: ${VALID_ENVS}），例如: $0 run prd" ;;
  esac
  CONFIG_FILE="${APP_ENV}_config.yaml"
  [[ -f "$CONFIG_FILE" ]] || die "环境 ${APP_ENV} 缺少配置文件: ${CONFIG_FILE}（项目根目录 ${SCRIPT_DIR}）"
  export APP_ENV
  log "运行环境 APP_ENV=${APP_ENV}，配置文件 ${CONFIG_FILE}"
}

# ---------- 探测本机 GOOS ----------
detect_goos() {
  local uname_s
  uname_s="$(uname -s)"
  case "$uname_s" in
    Darwin*)            echo "darwin"  ;;
    Linux*)             echo "linux"   ;;
    MINGW*|MSYS*|CYGWIN*) echo "windows" ;;
    *)                  die "不支持的操作系统: $uname_s" ;;
  esac
}

# ---------- 探测本机 GOARCH ----------
detect_goarch() {
  local uname_m
  uname_m="$(uname -m)"
  case "$uname_m" in
    x86_64|amd64)   echo "amd64" ;;
    arm64|aarch64)  echo "arm64" ;;
    *)              die "不支持的 CPU 架构: $uname_m" ;;
  esac
}

# ---------- 生成 -ldflags（注入版本信息） ----------
build_ldflags() {
  if [[ -n "${LDFLAGS:-}" ]]; then
    echo "$LDFLAGS"
    return
  fi
  local version commit buildtime
  version="$(date +%Y%m%d-%H%M%S)"
  if command -v git >/dev/null 2>&1 && git rev-parse --git-dir >/dev/null 2>&1; then
    commit="$(git rev-parse --short HEAD 2>/dev/null || echo none)"
  else
    commit="none"
  fi
  buildtime="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  # 主模块 cmdb-server 未声明版本变量，这里用 runtime 元数据（-X 不存在则忽略）
  echo "-s -w -X main.version=${version} -X main.commit=${commit} -X main.buildTime=${buildtime}"
}

# ---------- 确保 go 可用 ----------
require_go() {
  command -v go >/dev/null 2>&1 || die "未找到 go 命令，请先安装 Go 并加入 PATH"
}

# ---------- 打包单个目标 ----------
# $1=goos $2=goarch $3=entry(默认 .) $4=输出基础名(默认 BIN_NAME) $5=模块目录(可选，需 cd 进去)
build_target() {
  local goos="$1" goarch="$2"
  local entry="${3:-$BACKEND_ENTRY}"
  local name="${4:-$BIN_NAME}"
  local moddir="${5:-}"

  local suffix="" out
  [[ "$goos" == "windows" ]] && suffix=".exe"
  out="${name}-${goos}-${goarch}${suffix}"

  mkdir -p "$DIST_DIR"

  local ldflags
  ldflags="$(build_ldflags)"
  local build_args=()
  [[ -n "${BUILD_TAGS:-}" ]] && build_args=(-tags "$BUILD_TAGS")

  local srcdir="$SCRIPT_DIR"
  [[ -n "$moddir" ]] && srcdir="$SCRIPT_DIR/$moddir"

  log "编译 ${goos}/${goarch} ${C_DIM}(${name}, 入口 ${entry})${C_END} -> ${DIST_DIR}/${out}"
  (
    cd "$srcdir"
    CGO_ENABLED="$CGO" GOOS="$goos" GOARCH="$goarch" \
      go build ${build_args[@]+"${build_args[@]}"} -ldflags "$ldflags" -o "$SCRIPT_DIR/$DIST_DIR/$out" "$entry"
  )
  ok "完成: ${DIST_DIR}/${out}  $(ls -lh "$DIST_DIR/$out" | awk '{print $5}')"
}

# ---------- 本机平台二进制路径 ----------
native_binary() {
  local goos goarch suffix=""
  goos="$(detect_goos)"
  goarch="$(detect_goarch)"
  [[ "$goos" == "windows" ]] && suffix=".exe"
  echo "$DIST_DIR/${BIN_NAME}-${goos}-${goarch}${suffix}"
}

# ---------- 停止已运行的后台进程 ----------
stop_backend() {
  if [[ ! -f "$PID_FILE" ]]; then
    warn "没有 pid 文件（${PID_FILE}），后端可能未通过本脚本后台启动"
    return 0
  fi
  local pid
  pid="$(cat "$PID_FILE" 2>/dev/null || true)"
  if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
    log "停止后端 pid=$pid ..."
    kill "$pid" 2>/dev/null || true
    for _ in $(seq 1 10); do
      kill -0 "$pid" 2>/dev/null || break
      sleep 0.5
    done
    if kill -0 "$pid" 2>/dev/null; then
      warn "进程未响应 SIGTERM，发送 SIGKILL"
      kill -9 "$pid" 2>/dev/null || true
    fi
    ok "已停止"
  else
    warn "pid=$pid 不在运行，清理残留 pid 文件"
  fi
  rm -f "$PID_FILE"
}

# ---------- 启动（前台） ----------
run_foreground() {
  local bin
  bin="$(native_binary)"
  [[ -f "$bin" ]] || die "二进制不存在: ${bin}（请先 build）"
  [[ -n "$CONFIG_FILE" && -f "$CONFIG_FILE" ]] || die "未解析运行环境（内部错误：CONFIG_FILE=${CONFIG_FILE:-空}）"
  log "前台启动 ${bin}（工作目录=${PWD}，APP_ENV=${APP_ENV}，配置=${CONFIG_FILE}，Ctrl+C 退出）"
  ok "默认监听 0.0.0.0:${DEFAULT_PORT}，实际端口以 ${CONFIG_FILE} 的 SERVER 段为准"
  exec "$bin"
}

# ---------- 启动（后台） ----------
start_background() {
  local bin
  bin="$(native_binary)"
  [[ -f "$bin" ]] || die "二进制不存在: ${bin}（请先 build）"
  [[ -n "$CONFIG_FILE" && -f "$CONFIG_FILE" ]] || die "未解析运行环境（内部错误：CONFIG_FILE=${CONFIG_FILE:-空}）"

  # 若已有运行实例，先停
  if [[ -f "$PID_FILE" ]]; then
    local old
    old="$(cat "$PID_FILE" 2>/dev/null || true)"
    if [[ -n "$old" ]] && kill -0 "$old" 2>/dev/null; then
      warn "检测到已在运行的后端 pid=${old}，先停止再重启"
      stop_backend
    else
      rm -f "$PID_FILE"
    fi
  fi

  mkdir -p "$DIST_DIR"
  log "后台启动 $bin ..."
  # 用 nohup + setsid(可用时) 脱离终端；日志与 pid 写入 dist/
  if command -v setsid >/dev/null 2>&1; then
    setsid "$bin" >"$RUN_LOG" 2>&1 &
  else
    nohup "$bin" >"$RUN_LOG" 2>&1 &
  fi
  local pid=$!
  echo "$pid" >"$PID_FILE"
  sleep 1
  if kill -0 "$pid" 2>/dev/null; then
    ok "后端已启动 pid=$pid"
    ok "运行日志: $RUN_LOG"
    ok "停止命令: $0 stop"
  else
    tail -n 20 "$RUN_LOG" >&2 || true
    die "后端启动失败，见日志: $RUN_LOG"
  fi
}

# ---------- 状态 ----------
show_status() {
  if [[ ! -f "$PID_FILE" ]]; then
    log "未运行（无 pid 文件）"
    return 0
  fi
  local pid
  pid="$(cat "$PID_FILE" 2>/dev/null || true)"
  if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
    ok "运行中 pid=$pid"
    ps -p "$pid" -o pid,ppid,etime,rss,command 2>/dev/null || true
  else
    warn "pid=$pid 已不在运行，建议清理: rm -f $PID_FILE"
  fi
}

# ---------- 全平台打包 ----------
build_all() {
  local with_agent="${1:-}"
  # 目标平台矩阵（GOOS/GOARCH）
  local targets=(
    "darwin amd64"
    "darwin arm64"
    "linux  amd64"
    "linux  arm64"
    "windows amd64"
  )
  log "全平台打包后端 ${BIN_NAME} ..."
  local t
  for t in "${targets[@]}"; do
    # shellcheck disable=SC2086
    build_target $t
  done

  if [[ "$with_agent" == "--with-agent" ]]; then
    if [[ -f "$SCRIPT_DIR/$AGENT_DIR_REL/go.mod" ]]; then
      log "全平台打包 agent（模块 cmdb-agent，入口 cmd/agent）..."
      for t in "${targets[@]}"; do
        # shellcheck disable=SC2086
        local arr=($t)
        build_target "${arr[0]}" "${arr[1]}" "./cmd/agent" "$AGENT_BIN_NAME" "$AGENT_DIR_REL"
      done
    else
      warn "未找到 agent 模块（$AGENT_DIR_REL/go.mod），跳过"
    fi
  fi

  ok "全部产物已输出到 $DIST_DIR/："
  ls -lh "$DIST_DIR" | awk 'NR>1{printf "  %8s  %s\n", $5, $9}'
}

# ---------- 主流程 ----------
main() {
  local cmd="${1:-run}"
  case "$cmd" in
    build)
      require_go
      if [[ $# -ge 3 ]]; then
        build_target "$2" "$3"
      else
        build_target "$(detect_goos)" "$(detect_goarch)"
      fi
      ;;
    run)
      require_go
      resolve_env "${2:-}"
      build_target "$(detect_goos)" "$(detect_goarch)"
      run_foreground
      ;;
    dev)
      require_go
      resolve_env "${2:-}"
      log "源码模式启动：${C_DIM}APP_ENV=${APP_ENV} go run .${C_END}（Ctrl+C 退出）"
      exec go run .
      ;;
    start)
      require_go
      resolve_env "${2:-}"
      build_target "$(detect_goos)" "$(detect_goarch)"
      start_background
      ;;
    stop)
      stop_backend
      ;;
    restart)
      require_go
      stop_backend
      resolve_env "${2:-}"
      build_target "$(detect_goos)" "$(detect_goarch)"
      start_background
      ;;
    status)
      show_status
      ;;
    all)
      require_go
      build_all "${2:-}"
      ;;
    clean)
      log "清理 $DIST_DIR/ ..."
      rm -rf "$DIST_DIR"
      ok "已清理"
      ;;
    -h|--help|help)
      # 打印顶部 # 注释块（遇到第一个非注释行即停止）
      awk 'NR==1{next} /^#/{sub(/^# ?/,""); print; next} {exit}' "$0"
      ;;
    *)
      die "未知命令: ${cmd}（试试: build | run | dev | start | stop | restart | status | all | clean）"
      ;;
  esac
}

main "$@"
