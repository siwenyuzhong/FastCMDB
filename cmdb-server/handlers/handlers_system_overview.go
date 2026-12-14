package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"runtime"
	"time"

	"cmdb-server/scheduler"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/mem"
)

var (
	systemCmdbEnv string = "Test"
)

// SetSystemCmdbEnv 设置系统部署环境
func SetSystemCmdbEnv(env string) {
	if env != "" {
		systemCmdbEnv = env
	}
}

// SystemStatusOverviewResponse 系统运行概览数据结构
type SystemStatusOverviewResponse struct {
	CmdbEnv     string            `json:"cmdb_env"`
	OS          string            `json:"os"`
	Platform    string            `json:"platform"`
	KernelArch  string            `json:"kernel_arch"`
	CPUModel    string            `json:"cpu_model"`
	CPUCores    int               `json:"cpu_cores"`
	CPUUsage    float64           `json:"cpu_usage"`
	TotalMemGB  float64           `json:"total_mem_gb"`
	MemTotalMB  uint64            `json:"mem_total_mb"`
	MemUsedMB   uint64            `json:"mem_used_mb"`
	MemUsage    float64           `json:"mem_usage"`
	PgStatus    string            `json:"pg_status"`    // "healthy", "unhealthy"
	RedisStatus string            `json:"redis_status"` // "healthy", "unhealthy", "unconfigured"
	Redis       ServiceStatusItem `json:"redis"`
	Postgres    ServiceStatusItem `json:"postgres"`
}

type ServiceStatusItem struct {
	Status    string `json:"status"` // "healthy", "unhealthy", "not_configured"
	Message   string `json:"message"`
	LatencyMs int64  `json:"latency_ms"`
}

// GetSystemOverview handles GET /api/dashboard/system-overview
func GetSystemOverview(w http.ResponseWriter, r *http.Request) {
	resp := SystemStatusOverviewResponse{
		CmdbEnv:    systemCmdbEnv,
		OS:         runtime.GOOS,
		KernelArch: runtime.GOARCH,
	}

	// 1. 获取 Host / 操作系统信息
	if hInfo, err := host.Info(); err == nil {
		if hInfo.Platform != "" {
			resp.Platform = fmt.Sprintf("%s %s", hInfo.Platform, hInfo.PlatformVersion)
			resp.OS = fmt.Sprintf("%s %s", hInfo.Platform, hInfo.PlatformVersion)
		} else {
			resp.Platform = hInfo.OS
			resp.OS = hInfo.OS
		}
	} else {
		resp.Platform = runtime.GOOS
		resp.OS = runtime.GOOS
	}

	// 2. 获取 CPU 信息
	if cInfo, err := cpu.Info(); err == nil && len(cInfo) > 0 {
		resp.CPUModel = cInfo[0].ModelName
		resp.CPUCores = len(cInfo)
	}
	if numCpu := runtime.NumCPU(); numCpu > resp.CPUCores {
		resp.CPUCores = numCpu
	}
	if cpuPercent, err := cpu.Percent(200*time.Millisecond, false); err == nil && len(cpuPercent) > 0 {
		resp.CPUUsage = math.Round(cpuPercent[0]*10) / 10
	}

	// 3. 获取内存信息
	if vMem, err := mem.VirtualMemory(); err == nil {
		resp.MemTotalMB = vMem.Total / 1024 / 1024
		resp.MemUsedMB = vMem.Used / 1024 / 1024
		resp.MemUsage = math.Round(vMem.UsedPercent*10) / 10
		resp.TotalMemGB = math.Round(float64(vMem.Total)/(1024*1024*1024)*10) / 10
	}

	// 4. 检测 Redis 运行状态
	ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
	defer cancel()

	redisStart := time.Now()
	if scheduler.GlobalRDB != nil {
		if err := scheduler.GlobalRDB.Ping(ctx).Err(); err != nil {
			resp.RedisStatus = "unhealthy"
			resp.Redis = ServiceStatusItem{
				Status:    "unhealthy",
				Message:   err.Error(),
				LatencyMs: time.Since(redisStart).Milliseconds(),
			}
		} else {
			resp.RedisStatus = "healthy"
			resp.Redis = ServiceStatusItem{
				Status:    "healthy",
				Message:   "Connected",
				LatencyMs: time.Since(redisStart).Milliseconds(),
			}
		}
	} else {
		resp.RedisStatus = "unconfigured"
		resp.Redis = ServiceStatusItem{
			Status:  "unconfigured",
			Message: "Redis not configured",
		}
	}

	// 5. 检测 Postgres 运行状态
	pgStart := time.Now()
	if DB != nil {
		if err := DB.PingContext(ctx); err != nil {
			resp.PgStatus = "unhealthy"
			resp.Postgres = ServiceStatusItem{
				Status:    "unhealthy",
				Message:   err.Error(),
				LatencyMs: time.Since(pgStart).Milliseconds(),
			}
		} else {
			resp.PgStatus = "healthy"
			resp.Postgres = ServiceStatusItem{
				Status:    "healthy",
				Message:   "Connected",
				LatencyMs: time.Since(pgStart).Milliseconds(),
			}
		}
	} else {
		resp.PgStatus = "unhealthy"
		resp.Postgres = ServiceStatusItem{
			Status:  "unhealthy",
			Message: "Postgres not initialized",
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}
