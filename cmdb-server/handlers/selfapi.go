package handlers

// ===== CMDB 后端自身监听地址（全代码唯一来源）=====
//
// 以前 5003 端口和 http://127.0.0.1:5003 这个自调地址散落在 main.go、handlers、inspection 各处，
// 改端口要翻好几个文件、还容易漏。现在统一由 local_config.yaml 的 SERVER 段驱动：
//
//	SERVER:
//	  listen_addr: "0.0.0.0"
//	  port: 5003
//
// main.go 启动时调用 SetSelfAPI 写入，其余地方一律用 SelfAPIBase()/SelfAPIPort()，不要再写死。
//
// 后端自调就是调用自己，不提供 CMDB_API_BASE 这类覆盖配置（该键已从配置文件删除）：
// 让自调绕道反向代理既没必要，又容易因代理丢头/端口不对而失败。
// 地址按「监听地址」推导：全接口监听时用回环，绑定到指定网卡 IP 时用那个 IP，两种都能连通。

import (
	"net"
	"strconv"
	"strings"
	"sync/atomic"
)

// DefaultSelfAPIPort 未配置 SERVER 段时使用的默认端口
const DefaultSelfAPIPort = 5003

var (
	selfAPIBase atomic.Value // string
	selfAPIPort atomic.Int64
)

func init() {
	selfAPIPort.Store(DefaultSelfAPIPort)
	selfAPIBase.Store(loopbackBase4(DefaultSelfAPIPort))
}

func loopbackBase4(port int) string {
	return "http://127.0.0.1:" + strconv.Itoa(port)
}

// SetSelfAPI 记录后端监听地址与端口，并推导自调用要用的 base。
// listenAddr 为空或通配（0.0.0.0 / ::）时回退到回环地址；端口非法则保留上一次有效值。
func SetSelfAPI(listenAddr string, port int) {
	if port > 0 && port <= 65535 {
		selfAPIPort.Store(int64(port))
	}
	selfAPIBase.Store(selfAPIBaseFor(listenAddr, int(selfAPIPort.Load())))
}

func selfAPIBaseFor(listenAddr string, port int) string {
	host := strings.TrimSpace(listenAddr)
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	switch host {
	case "", "0.0.0.0", "*":
		// 全接口（IPv4+IPv6）监听：回环一定可达
		return loopbackBase4(port)
	case "::":
		// IPv6 通配：双栈时 v4 也通，但 [::1] 在两种情况下都可达
		return "http://" + net.JoinHostPort("::1", strconv.Itoa(port))
	}
	if ip := net.ParseIP(host); ip == nil {
		// 不是合法 IP（配置写错）：退回回环，保证自调不会指向外部
		return loopbackBase4(port)
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}

// SelfAPIBase 后端自调（编排工作流执行、助手动作代理、脚本服务代理等）使用的地址，
// 形如 http://127.0.0.1:5003：不带尾斜杠、不含 /api 前缀。
func SelfAPIBase() string {
	v, _ := selfAPIBase.Load().(string)
	if v == "" {
		return loopbackBase4(SelfAPIPort())
	}
	return v
}

// SelfAPIPort 后端 HTTP 监听端口，用于给出“直连后端”这类候选地址。
func SelfAPIPort() int {
	p := int(selfAPIPort.Load())
	if p <= 0 {
		return DefaultSelfAPIPort
	}
	return p
}
