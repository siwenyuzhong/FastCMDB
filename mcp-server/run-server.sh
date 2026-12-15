#!/bin/sh
# fastcmdb-mcp 独立常驻启动脚本。
# 服务自己持有一份额外运行环境（CMDB 凭据），copher 只作为 HTTP client 连接，
# 不负责 fork / 管理本进程。
#
# 用法: ./run-server.sh {start|stop|restart|status}
set -eu

DIR=$(cd "$(dirname "$0")" && pwd)
BIN="$DIR/fastcmdb-mcp"
PID_FILE="$DIR/.fastcmdb-mcp.pid"
LOG_FILE="$DIR/fastcmdb-mcp.log"
ADDR="${MCP_HTTP_ADDR:-127.0.0.1:8081}"

# ---- CMDB 连接配置（独立服务的环境，不来自 copher） ----
# 注意：正式部署推荐 launchd 托管（见 README「开机自启」），
# 那种模式下用 launchctl kickstart/kill 控制，不要用本脚本 start/stop。
export CMDB_BASE_URL="${CMDB_BASE_URL:-http://127.0.0.1:5003}"
export CMDB_USER="${CMDB_USER:-admin}"
export CMDB_PASSWORD="${CMDB_PASSWORD:-Jiyu1212}"
# 写工具默认注册：写/删/改一律「预览 → confirm=true」确认，删除需回传真实名称。
# 要完全只读请显式 export CMDB_ALLOW_WRITES=false。
export CMDB_ALLOW_WRITES="${CMDB_ALLOW_WRITES:-true}"
export CMDB_ALLOW_DANGER="${CMDB_ALLOW_DANGER:-false}"
export CMDB_MAX_RESULT_KB="${CMDB_MAX_RESULT_KB:-256}"

is_running() {
    [ -f "$PID_FILE" ] || return 1
    pid=$(cat "$PID_FILE" 2>/dev/null || echo "")
    [ -n "$pid" ] || return 1
    kill -0 "$pid" 2>/dev/null
}

launchd_loaded() {
    launchctl print "gui/$(id -u)/com.fastcmdb.mcp" >/dev/null 2>&1
}

port_open() {
    curl -s -o /dev/null --max-time 2 -X POST "http://$ADDR/mcp" \
        -H 'Content-Type: application/json' \
        -d '{"jsonrpc":"2.0","id":0,"method":"ping"}' 2>/dev/null
}

start() {
    if launchd_loaded; then
        echo "managed by launchd; use: launchctl kickstart -k gui/$(id -u)/com.fastcmdb.mcp"
        return 0
    fi
    if is_running; then
        echo "already running (pid $(cat "$PID_FILE")): http://$ADDR/mcp"
        return 0
    fi
    [ -x "$BIN" ] || { echo "binary not found: $BIN" >&2; exit 1; }
    nohup "$BIN" -transport http -addr "$ADDR" >>"$LOG_FILE" 2>&1 &
    echo $! >"$PID_FILE"
    sleep 1
    if is_running; then
        echo "started (pid $(cat "$PID_FILE")): http://$ADDR/mcp"
    else
        echo "start failed, check $LOG_FILE" >&2
        tail -20 "$LOG_FILE" >&2 || true
        exit 1
    fi
}

stop() {
    if launchd_loaded; then
        launchctl bootout "gui/$(id -u)/com.fastcmdb.mcp" 2>/dev/null || true
        sleep 1
        if launchd_loaded; then
            echo "bootout failed; try manually: launchctl bootout gui/$(id -u)/com.fastcmdb.mcp" >&2
            exit 1
        fi
        echo "stopped (launchd unloaded)"
        return 0
    fi
    if ! is_running; then
        echo "not running"
        rm -f "$PID_FILE"
        return 0
    fi
    pid=$(cat "$PID_FILE")
    kill "$pid" 2>/dev/null || true
    i=0
    while kill -0 "$pid" 2>/dev/null && [ $i -lt 20 ]; do
        i=$((i + 1)); sleep 0.2
    done
    if kill -0 "$pid" 2>/dev/null; then kill -9 "$pid" 2>/dev/null || true; fi
    rm -f "$PID_FILE"
    echo "stopped"
}

status() {
    if launchd_loaded; then
        launchctl print "gui/$(id -u)/com.fastcmdb.mcp" 2>/dev/null | grep -E "state|pid" | head -2
        echo "http://$ADDR/mcp (launchd)"
        return 0
    fi
    if is_running; then
        echo "running (pid $(cat "$PID_FILE")): http://$ADDR/mcp"
    else
        echo "stopped"
        exit 1
    fi
}

case "${1:-}" in
    start)   start ;;
    stop)    stop ;;
    restart) stop; start ;;
    status)  status ;;
    *) echo "usage: $0 {start|stop|restart|status}" >&2; exit 2 ;;
esac
