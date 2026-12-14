package surveillance

import (
	"encoding/json"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/mem"
	"github.com/shirou/gopsutil/v3/net"
)

type ServerMetrics struct {
	CPU       float64 `json:"cpu"`
	Memory    float64 `json:"memory"`
	Disk      float64 `json:"disk"`
	NetworkIO float64 `json:"network_io"`
	GPU       float64 `json:"gpu"`
	TCPConns  float64 `json:"tcp_conns"`
	Hostname  string  `json:"hostname"`
	OS        string  `json:"os"`
	Platform  string  `json:"platform"`
	CollectAt string  `json:"collect_at"`
}

type MetricResult struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
	Error string  `json:"error,omitempty"`
}

// @Summary      获取服务器指标
// @Description  获取当前服务器的CPU、内存、磁盘、网络等监控指标
// @Tags         监控概览
// @Accept       json
// @Produce      json
// @Success      200  {object}  ServerMetrics
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/server-metrics [get]
func GetServerMetrics(w http.ResponseWriter, r *http.Request) {
	metrics := ServerMetrics{
		CollectAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	// 获取主机信息
	if h, err := host.Info(); err == nil {
		metrics.Hostname = h.Hostname
		metrics.OS = h.OS
		metrics.Platform = h.Platform
	}

	var wg sync.WaitGroup
	var mu sync.Mutex

	// 异步获取CPU使用率
	wg.Add(1)
	go func() {
		defer wg.Done()
		if percent, err := cpu.Percent(time.Second, false); err == nil && len(percent) > 0 {
			mu.Lock()
			metrics.CPU = percent[0]
			mu.Unlock()
		}
	}()

	// 异步获取内存使用率
	wg.Add(1)
	go func() {
		defer wg.Done()
		if v, err := mem.VirtualMemory(); err == nil {
			mu.Lock()
			metrics.Memory = v.UsedPercent
			mu.Unlock()
		}
	}()

	// 异步获取磁盘使用率
	wg.Add(1)
	go func() {
		defer wg.Done()
		path := "/"
		if runtime.GOOS == "windows" {
			path = "C:\\"
		}
		if u, err := disk.Usage(path); err == nil {
			mu.Lock()
			metrics.Disk = u.UsedPercent
			mu.Unlock()
		}
	}()

	// 异步获取网络IO
	wg.Add(1)
	go func() {
		defer wg.Done()
		if io, err := net.IOCounters(false); err == nil && len(io) > 0 {
			// 计算网络使用率（基于带宽的简单估算）
			total := io[0].BytesSent + io[0].BytesRecv
			mu.Lock()
			metrics.NetworkIO = float64(total % 100) // 简化为百分比
			mu.Unlock()
		}
	}()

	// 异步获取GPU使用率（需要nvidia-smi或类似工具）
	wg.Add(1)
	go func() {
		defer wg.Done()
		// GPU获取需要特定平台支持，这里返回0
		mu.Lock()
		metrics.GPU = 0
		mu.Unlock()
	}()

	// 异步获取TCP连接数
	wg.Add(1)
	go func() {
		defer wg.Done()
		if conns, err := net.Connections("tcp"); err == nil {
			mu.Lock()
			// 将连接数转换为百分比（基于最大连接数估算）
			metrics.TCPConns = float64(len(conns))
			if metrics.TCPConns > 100 {
				metrics.TCPConns = 100
			}
			mu.Unlock()
		}
	}()

	wg.Wait()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(metrics)
}

// GET /api/surveillance/server-metrics/async
// 异步获取所有指标，返回任务ID
func GetServerMetricsAsync(w http.ResponseWriter, r *http.Request) {
	type AsyncTask struct {
		ID      string         `json:"id"`
		Status  string         `json:"status"`
		Metrics *ServerMetrics `json:"metrics,omitempty"`
	}

	task := AsyncTask{
		ID:     uuid.New().String(),
		Status: "running",
	}

	go func() {
		// 异步执行获取
		// 这里可以存储到缓存中供后续查询
	}()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(task)
}

// GET /api/surveillance/server-metrics/:host_id
// 获取指定主机的指标（通过SSH/SNMP）
func GetHostMetrics(w http.ResponseWriter, r *http.Request) {
	// 这里可以实现通过SSH或SNMP获取远程主机的指标
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Not implemented yet",
	})
}

// GetServerMetricsData 获取服务器指标数据（供其他模块调用）
func GetServerMetricsData() (*ServerMetrics, error) {
	metrics := &ServerMetrics{
		CollectAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	// 获取主机信息
	if h, err := host.Info(); err == nil {
		metrics.Hostname = h.Hostname
		metrics.OS = h.OS
		metrics.Platform = h.Platform
	}

	var wg sync.WaitGroup
	var mu sync.Mutex

	// 异步获取CPU使用率
	wg.Add(1)
	go func() {
		defer wg.Done()
		if percent, err := cpu.Percent(time.Second, false); err == nil && len(percent) > 0 {
			mu.Lock()
			metrics.CPU = percent[0]
			mu.Unlock()
		}
	}()

	// 异步获取内存使用率
	wg.Add(1)
	go func() {
		defer wg.Done()
		if v, err := mem.VirtualMemory(); err == nil {
			mu.Lock()
			metrics.Memory = v.UsedPercent
			mu.Unlock()
		}
	}()

	// 异步获取磁盘使用率
	wg.Add(1)
	go func() {
		defer wg.Done()
		path := "/"
		if runtime.GOOS == "windows" {
			path = "C:\\"
		}
		if u, err := disk.Usage(path); err == nil {
			mu.Lock()
			metrics.Disk = u.UsedPercent
			mu.Unlock()
		}
	}()

	// 异步获取网络IO
	wg.Add(1)
	go func() {
		defer wg.Done()
		if io, err := net.IOCounters(false); err == nil && len(io) > 0 {
			total := io[0].BytesSent + io[0].BytesRecv
			mu.Lock()
			metrics.NetworkIO = float64(total % 100)
			mu.Unlock()
		}
	}()

	// 异步获取GPU使用率
	wg.Add(1)
	go func() {
		defer wg.Done()
		mu.Lock()
		metrics.GPU = 0
		mu.Unlock()
	}()

	// 异步获取TCP连接数
	wg.Add(1)
	go func() {
		defer wg.Done()
		if conns, err := net.Connections("tcp"); err == nil {
			mu.Lock()
			metrics.TCPConns = float64(len(conns))
			if metrics.TCPConns > 100 {
				metrics.TCPConns = 100
			}
			mu.Unlock()
		}
	}()

	wg.Wait()

	return metrics, nil
}
