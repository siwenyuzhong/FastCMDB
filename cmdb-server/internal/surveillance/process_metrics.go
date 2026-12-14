package surveillance

import (
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v3/process"
)

type ProcessInfo struct {
	Name   string  `json:"name"`
	PID    int32   `json:"pid"`
	CPU    float64 `json:"cpu"`
	Memory float64 `json:"memory"`
	Status string  `json:"status"`
}

// RoundToTwoDecimals 保留两位小数
func RoundToTwoDecimals(f float64) float64 {
	return float64(int(f*100+0.5)) / 100
}

type ProcessTop5Response struct {
	Processes []ProcessInfo `json:"processes"`
	CollectAt string        `json:"collect_at"`
}

// GET /api/surveillance/process-top5
func GetProcessTop5(w http.ResponseWriter, r *http.Request) {
	result := getProcessTop5Data()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// getProcessTop5Data 获取进程CPU使用率Top5
func getProcessTop5Data() ProcessTop5Response {
	response := ProcessTop5Response{
		CollectAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	// 获取所有进程
	pids, err := process.Pids()
	if err != nil {
		return response
	}

	var mu sync.Mutex
	var processes []ProcessInfo

	// 并发获取进程信息
	var wg sync.WaitGroup
	sem := make(chan struct{}, 50) // 限制并发数

	for _, pid := range pids {
		wg.Add(1)
		sem <- struct{}{}

		go func(pid int32) {
			defer wg.Done()
			defer func() { <-sem }()

			p, err := process.NewProcess(pid)
			if err != nil {
				return
			}

			// 获取进程名称
			name, err := p.Name()
			if err != nil || name == "" {
				return
			}

			// 获取CPU使用率（四舍五入保留两位小数）
			cpuPercent, err := p.CPUPercent()
			if err != nil {
				return
			}

			// 获取内存使用率（四舍五入保留两位小数）
			memPercent, err := p.MemoryPercent()
			if err != nil {
				return
			}

			// 获取进程状态
			status, err := p.Status()
			statusStr := "unknown"
			if err == nil && len(status) > 0 {
				statusStr = status[0]
			}

			mu.Lock()
			processes = append(processes, ProcessInfo{
				Name:   name,
				PID:    pid,
				CPU:    RoundToTwoDecimals(cpuPercent),
				Memory: RoundToTwoDecimals(float64(memPercent)),
				Status: statusStr,
			})
			mu.Unlock()
		}(pid)
	}

	wg.Wait()

	// 按CPU使用率排序
	sort.Slice(processes, func(i, j int) bool {
		return processes[i].CPU > processes[j].CPU
	})

	// 取Top5
	if len(processes) > 5 {
		processes = processes[:5]
	}

	response.Processes = processes
	return response
}

// GetProcessTop5Data 供其他模块调用
func GetProcessTop5Data() []ProcessInfo {
	result := getProcessTop5Data()
	return result.Processes
}

// GET /api/surveillance/process-memory-top5
func GetProcessMemoryTop5(w http.ResponseWriter, r *http.Request) {
	result := getProcessMemoryTop5Data()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// getProcessMemoryTop5Data 获取进程内存使用率Top5
func getProcessMemoryTop5Data() ProcessTop5Response {
	response := ProcessTop5Response{
		CollectAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	// 获取所有进程
	pids, err := process.Pids()
	if err != nil {
		return response
	}

	var mu sync.Mutex
	var processes []ProcessInfo

	// 并发获取进程信息
	var wg sync.WaitGroup
	sem := make(chan struct{}, 50) // 限制并发数

	for _, pid := range pids {
		wg.Add(1)
		sem <- struct{}{}

		go func(pid int32) {
			defer wg.Done()
			defer func() { <-sem }()

			p, err := process.NewProcess(pid)
			if err != nil {
				return
			}

			// 获取进程名称
			name, err := p.Name()
			if err != nil || name == "" {
				return
			}

			// 获取CPU使用率
			cpuPercent, err := p.CPUPercent()
			if err != nil {
				return
			}

			// 获取内存使用率
			memPercent, err := p.MemoryPercent()
			if err != nil {
				return
			}

			// 获取进程状态
			status, err := p.Status()
			statusStr := "unknown"
			if err == nil && len(status) > 0 {
				statusStr = status[0]
			}

			mu.Lock()
			processes = append(processes, ProcessInfo{
				Name:   name,
				PID:    pid,
				CPU:    RoundToTwoDecimals(cpuPercent),
				Memory: RoundToTwoDecimals(float64(memPercent)),
				Status: statusStr,
			})
			mu.Unlock()
		}(pid)
	}

	wg.Wait()

	// 按内存使用率排序
	sort.Slice(processes, func(i, j int) bool {
		return processes[i].Memory > processes[j].Memory
	})

	// 取Top5
	if len(processes) > 5 {
		processes = processes[:5]
	}

	response.Processes = processes
	return response
}

// GetProcessMemoryTop5Data 供其他模块调用
func GetProcessMemoryTop5Data() []ProcessInfo {
	result := getProcessMemoryTop5Data()
	return result.Processes
}
