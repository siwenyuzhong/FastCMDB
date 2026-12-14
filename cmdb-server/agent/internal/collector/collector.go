package collector

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"cmdb-agent/internal/config"
)

type Collector struct {
	config     *config.AgentConfig
	client     *http.Client
	collectors []CollectorFunc
	fields     any
}

type CollectorFunc func() (map[string]any, error)

// alwaysKeepKeys 是不依赖 fields.json 注册、内置采集器产出后必须随数据上报的结构化/系统指标键。
// 同时兼容脚本上报的 script_ 前缀形式（如 script_disk_partitions）。
var alwaysKeepKeys = map[string]bool{
	"disk_partitions": true,
	"hostname":        true,
	"os":              true,
	"os_version":      true,
	"kernel_version":  true,
	"arch":            true,
	"cpu_vendor":      true,
	"mac_address":     true,
}

func isAlwaysKept(dkey string) bool {
	if alwaysKeepKeys[dkey] {
		return true
	}
	for k := range alwaysKeepKeys {
		if strings.HasSuffix(dkey, "_"+k) {
			return true
		}
	}
	return false
}

type CollectResult struct {
	AgentID   string         `json:"agent_id"`
	Hostname  string         `json:"hostname"`
	Timestamp time.Time      `json:"timestamp"`
	Data      map[string]any `json:"data"`
	Fields    any            `json:"fields,omitempty"`
	Models    []ModelData    `json:"models,omitempty"`
}

// ModelData 表示某个模型采集到的一批实例数据，字段与脚本输出格式一致。
type ModelData struct {
	Model string           `json:"model"`
	Datas []map[string]any `json:"datas"`
}

func New(cfg *config.AgentConfig) *Collector {
	c := &Collector{
		config: cfg,
		client: &http.Client{
			Timeout: time.Duration(cfg.CMDB.ConnectTimeout) * time.Second,
		},
	}

	// 读取字段定义 (fields.json)，提供给 CMDB 作为渲染配置
	if fields := c.loadFields(); fields != nil {
		c.fields = fields
		slog.Info("loaded fields config", "count", len(fields.([]any)))
	}

	for _, name := range cfg.Collector.Enabled {
		switch name {
		case "cpu":
			c.collectors = append(c.collectors, c.collectCPU)
		case "memory":
			c.collectors = append(c.collectors, c.collectMemory)
		case "disk":
			c.collectors = append(c.collectors, c.collectDisk)
		case "network":
			c.collectors = append(c.collectors, c.collectNetwork)
		case "system":
			c.collectors = append(c.collectors, c.collectSystem)
		}
	}

	for _, script := range cfg.Collector.Scripts {
		c.collectors = append(c.collectors, c.collectScript(script))
	}

	return c
}

func (c *Collector) loadFields() any {
	paths := []string{
		c.config.Collector.FieldsPath,
		"configs/fields.json",
		"fields.json",
	}
	for _, p := range paths {
		if p == "" {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var parsed struct {
			Fields any `json:"fields"`
		}
		if json.Unmarshal(data, &parsed) == nil && parsed.Fields != nil {
			return parsed.Fields
		}
	}
	slog.Debug("fields.json not found, agent will report without field definitions")
	return nil
}

func (c *Collector) filterData(data map[string]any) map[string]any {
	if c.fields == nil || len(data) == 0 {
		return data
	}
	fields, ok := c.fields.([]any)
	if !ok || len(fields) == 0 {
		return data
	}

	fieldKeys := make(map[string]bool, len(fields))
	for _, f := range fields {
		fmap, ok := f.(map[string]any)
		if !ok {
			continue
		}
		key, _ := fmap["key"].(string)
		if key != "" {
			fieldKeys[key] = true
		}
	}

	if len(fieldKeys) == 0 {
		return data
	}

	result := make(map[string]any, len(data))
	for dkey, dval := range data {
		// 内置结构化指标(如磁盘分区列表)始终保留，避免因目标机 fields.json 未更新而被过滤掉
		if isAlwaysKept(dkey) || fieldKeys[dkey] {
			result[dkey] = dval
			continue
		}
		for fkey := range fieldKeys {
			if strings.HasSuffix(dkey, "_"+fkey) {
				result[dkey] = dval
				break
			}
		}
	}

	return result
}

func (c *Collector) Start(ctx context.Context) {
	slog.Info("collector started",
		"interval", c.config.Collector.Interval,
		"collectors", len(c.collectors),
	)

	c.collect(ctx)

	ticker := time.NewTicker(time.Duration(c.config.Collector.Interval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			slog.Info("collector stopped")
			return
		case <-ticker.C:
			c.collect(ctx)
		}
	}
}

func (c *Collector) collect(ctx context.Context) {
	data := make(map[string]any)

	for _, fn := range c.collectors {
		result, err := fn()
		if err != nil {
			slog.Warn("collect error", "error", err)
			continue
		}
		for k, v := range result {
			data[k] = v
		}
	}

	data = c.filterData(data)

	models := c.collectModels(ctx)

	if len(data) == 0 && len(models) == 0 {
		return
	}

	hostname, _ := os.Hostname()
	result := &CollectResult{
		AgentID:   c.config.Agent.ID,
		Hostname:  hostname,
		Timestamp: time.Now(),
		Data:      data,
		Fields:    c.fields,
		Models:    models,
	}

	c.send(ctx, result)
}

// collectModels 扫描 models 目录下的所有采集脚本，并发执行并解析 {model, datas} 输出。
// 并发度受 executor.max_concurrent 限制；单个脚本失败或超时只跳过自身，不影响其他模型采集。
func (c *Collector) collectModels(ctx context.Context) []ModelData {
	modelsDir := c.config.GetModelsDir()
	entries, err := os.ReadDir(modelsDir)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("read models dir failed", "dir", modelsDir, "error", err)
		} else {
			slog.Debug("models dir not found, skip model collection", "dir", modelsDir)
		}
		return nil
	}

	type pendingScript struct {
		name       string
		path       string
		scriptType string
	}
	var scripts []pendingScript
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		scriptType := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
		if !c.config.IsScriptTypeAllowed(scriptType) {
			slog.Debug("skip model script: type not allowed", "script", name, "type", scriptType)
			continue
		}
		scripts = append(scripts, pendingScript{name: name, path: filepath.Join(modelsDir, name), scriptType: scriptType})
	}
	if len(scripts) == 0 {
		return nil
	}

	maxWorkers := c.config.Executor.MaxConcurrent
	if maxWorkers <= 0 {
		maxWorkers = 10
	}
	if maxWorkers > len(scripts) {
		maxWorkers = len(scripts)
	}

	results := make([]*ModelData, len(scripts))
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	for i, s := range scripts {
		wg.Add(1)
		go func(idx int, s pendingScript) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			slog.Debug("executing model collection script", "script", s.name)
			md, err := c.executeModelScript(ctx, s.path, s.scriptType)
			if err != nil {
				slog.Warn("collect model script failed", "script", s.name, "error", err)
				return
			}
			if md == nil {
				slog.Info("model collection script produced no data", "script", s.name)
				return
			}
			slog.Info("model collection script executed",
				"script", s.name, "model", md.Model, "instances", len(md.Datas))
			results[idx] = md
		}(i, s)
	}
	wg.Wait()

	var models []ModelData
	for _, md := range results {
		if md != nil {
			models = append(models, *md)
		}
	}
	return models
}

func (c *Collector) executeModelScript(parent context.Context, scriptPath, scriptType string) (*ModelData, error) {
	absPath, err := filepath.Abs(scriptPath)
	if err != nil {
		absPath = scriptPath
	}
	timeout := c.config.Executor.Timeout
	if timeout <= 0 {
		timeout = 30
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(timeout)*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch scriptType {
	case "python", "py":
		cmd = exec.CommandContext(ctx, c.config.GetPythonPath(), absPath)
	case "shell", "sh", "bash":
		cmd = exec.CommandContext(ctx, "bash", absPath)
	case "powershell", "ps1":
		cmd = exec.CommandContext(ctx, "powershell", "-ExecutionPolicy", "Bypass", "-File", absPath)
	case "bat", "cmd":
		cmd = exec.CommandContext(ctx, "cmd", "/c", absPath)
	default:
		return nil, fmt.Errorf("unsupported script type: %s", scriptType)
	}
	cmd.Dir = filepath.Dir(absPath)
	prepareProcGroup(cmd)
	cmd.WaitDelay = 5 * time.Second

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("execution failed: %w, stderr: %s", err, strings.TrimSpace(stderr.String()))
	}

	var md ModelData
	if err := json.Unmarshal(bytes.TrimSpace(output), &md); err != nil {
		return nil, fmt.Errorf("failed to parse output as JSON: %w", err)
	}
	if strings.TrimSpace(md.Model) == "" {
		return nil, fmt.Errorf("missing 'model' field in output")
	}
	if len(md.Datas) == 0 {
		return nil, nil
	}
	return &md, nil
}

func (c *Collector) send(ctx context.Context, result *CollectResult) {
	data, err := json.Marshal(result)
	if err != nil {
		slog.Error("collect marshal error", "error", err)
		return
	}

	url := fmt.Sprintf("%s/api/agents/report", c.config.CMDB.ServerURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		slog.Error("collect request error", "error", err)
		return
	}

	req.Header.Set("Content-Type", "application/json")
	if c.config.CMDB.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.config.CMDB.Token)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		slog.Warn("collect send failed", "error", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		slog.Warn("collect response error", "status", resp.StatusCode,
			"data_keys", len(result.Data), "models", len(result.Models), "body", string(body))
		return
	}

	slog.Info("collect data sent",
		"data_keys", len(result.Data),
		"models", len(result.Models),
	)
}

func (c *Collector) collectCPU() (map[string]any, error) {
	data := map[string]any{}

	switch runtime.GOOS {
	case "linux":
		return c.collectCPULinux(data)
	case "darwin":
		return c.collectCPUDarwin(data)
	case "windows":
		return c.collectCPUWindows(data)
	default:
		data["cpu_count"] = runtime.NumCPU()
		return data, nil
	}
}

func (c *Collector) collectCPULinux(data map[string]any) (map[string]any, error) {
	data["cpu_count"] = runtime.NumCPU()

	if loadAvg, err := readLoadAvg(); err == nil {
		data["load_avg_1"] = loadAvg[0]
		data["load_avg_5"] = loadAvg[1]
		data["load_avg_15"] = loadAvg[2]
	}

	return data, nil
}

func (c *Collector) collectCPUDarwin(data map[string]any) (map[string]any, error) {
	data["cpu_count"] = runtime.NumCPU()

	// macOS load average via sysctl
	if loadAvg, err := getDarwinLoadAvg(); err == nil {
		data["load_avg_1"] = loadAvg[0]
		data["load_avg_5"] = loadAvg[1]
		data["load_avg_15"] = loadAvg[2]
	}

	// CPU usage via top -l 1
	if cpuUsage, err := getDarwinCPUUsage(); err == nil {
		data["cpu_usage_percent"] = cpuUsage
	}

	return data, nil
}

func (c *Collector) collectCPUWindows(data map[string]any) (map[string]any, error) {
	data["cpu_count"] = runtime.NumCPU()
	return data, nil
}

func readLoadAvg() ([3]float64, error) {
	var loadAvg [3]float64
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return loadAvg, err
	}

	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return loadAvg, nil
	}

	for i := 0; i < 3; i++ {
		val, err := strconv.ParseFloat(fields[i], 64)
		if err == nil {
			loadAvg[i] = val
		}
	}

	return loadAvg, nil
}

func (c *Collector) collectMemory() (map[string]any, error) {
	data := make(map[string]any)

	switch runtime.GOOS {
	case "linux":
		return c.collectMemoryLinux(data)
	case "darwin":
		return c.collectMemoryDarwin(data)
	case "windows":
		return c.collectMemoryWindows(data)
	default:
		return data, nil
	}
}

func (c *Collector) collectMemoryLinux(data map[string]any) (map[string]any, error) {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info := make(map[string]string)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(parts[1])
			value = strings.TrimSuffix(value, " kB")
			info[key] = value
		}
	}

	totalKB, _ := strconv.ParseUint(info["MemTotal"], 10, 64)
	freeKB, _ := strconv.ParseUint(info["MemFree"], 10, 64)
	availableKB, _ := strconv.ParseUint(info["MemAvailable"], 10, 64)

	totalBytes := totalKB * 1024
	usedBytes := (totalKB - availableKB) * 1024
	freeBytes := freeKB * 1024

	data["memory_total"] = totalBytes
	data["memory_used"] = usedBytes
	data["memory_free"] = freeBytes

	if totalKB > 0 {
		data["memory_usage_percent"] = float64(usedBytes) / float64(totalBytes) * 100
	}

	return data, nil
}

func (c *Collector) collectMemoryDarwin(data map[string]any) (map[string]any, error) {
	// Get memory info via sysctl
	totalMem, err := getSysctlUint64("hw.memsize")
	if err == nil {
		data["memory_total"] = totalMem
	}

	// Get page size
	pageSize, err := getSysctlUint64("hw.pagesize")
	if err != nil {
		pageSize = 4096
	}

	// Get memory stats via vm_stat
	vmStat, err := execCommand("vm_stat")
	if err == nil {
		var freePages, activePages, inactivePages, speculPages uint64
		lines := strings.Split(string(vmStat), "\n")
		for _, line := range lines {
			if strings.Contains(line, "Pages free") {
				freePages = parseVMStatValue(line)
			} else if strings.Contains(line, "Pages active") {
				activePages = parseVMStatValue(line)
			} else if strings.Contains(line, "Pages inactive") {
				inactivePages = parseVMStatValue(line)
			} else if strings.Contains(line, "Pages speculative") {
				speculPages = parseVMStatValue(line)
			}
		}

		freeBytes := freePages * pageSize
		usedBytes := (activePages + inactivePages + speculPages) * pageSize

		data["memory_free"] = freeBytes
		data["memory_used"] = usedBytes

		if totalMem > 0 {
			data["memory_usage_percent"] = float64(usedBytes) / float64(totalMem) * 100
		}
	}

	return data, nil
}

func parseVMStatValue(line string) uint64 {
	parts := strings.Fields(line)
	if len(parts) >= 1 {
		valStr := strings.TrimSuffix(parts[len(parts)-1], ".")
		val, err := strconv.ParseUint(valStr, 10, 64)
		if err == nil {
			return val
		}
	}
	return 0
}

func getSysctlUint64(name string) (uint64, error) {
	out, err := execCommand("sysctl", "-n", name)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
}

func (c *Collector) collectMemoryWindows(data map[string]any) (map[string]any, error) {
	data["memory_total"] = 0
	data["memory_used"] = 0
	data["memory_free"] = 0
	return data, nil
}

func (c *Collector) collectDisk() (map[string]any, error) {
	data := make(map[string]any)

	switch runtime.GOOS {
	case "linux":
		return c.collectDiskLinux(data)
	case "darwin":
		return c.collectDiskDarwin(data)
	case "windows":
		return c.collectDiskWindows(data)
	default:
		return data, nil
	}
}

func (c *Collector) collectDiskDarwin(data map[string]any) (map[string]any, error) {
	partitions, err := scanDiskPartitions()
	if err != nil {
		return data, err
	}
	data["disk_partitions"] = partitions
	applyDiskAggregates(data, partitions)
	return data, nil
}

// diskPartition 表示一个已挂载的文件系统（磁盘分区），字段与 df -Pk 输出一一对应。
// 以数组形式聚合到 data["disk_partitions"]，前端渲染为 df -h 风格的磁盘列表。
type diskPartition struct {
	Filesystem   string  `json:"filesystem"`
	MountPoint   string  `json:"mountpoint"`
	Size         uint64  `json:"size"`
	Used         uint64  `json:"used"`
	Free         uint64  `json:"free"`
	UsagePercent float64 `json:"usage_percent"`
}

// scanDiskPartitions 通过 `df -Pk` 遍历服务器上所有已挂载的文件系统，
// POSIX(-P) 保证每个文件系统单行输出，-k 统一以 1024 字节块计数，跨 Linux/macOS 稳定解析。
func scanDiskPartitions() ([]diskPartition, error) {
	out, err := execCommand("df", "-Pk")
	if err != nil {
		return nil, err
	}
	return parseDfPosix(out), nil
}

// parseDfPosix 解析 df -Pk 的输出。表头: Filesystem 1024-blocks Used Available Capacity Mounted on
// 挂载点可能含空格，取第 6 列起的所有字段拼接；使用率直接取 df 计算的 Capacity。
func parseDfPosix(out []byte) []diskPartition {
	var result []diskPartition
	lines := strings.Split(string(out), "\n")
	for i, line := range lines {
		if i == 0 {
			continue // skip header
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		// 至少: Filesystem total used avail capacity mountpoint
		if len(fields) < 6 {
			continue
		}
		usagePercent, _ := strconv.ParseFloat(strings.TrimSuffix(fields[4], "%"), 64)
		result = append(result, diskPartition{
			Filesystem:   fields[0],
			MountPoint:   strings.Join(fields[5:], " "),
			Size:         parseUint(fields[1]) * 1024,
			Used:         parseUint(fields[2]) * 1024,
			Free:         parseUint(fields[3]) * 1024,
			UsagePercent: usagePercent,
		})
	}
	return result
}

// applyDiskAggregates 以根分区(/)作为汇总值写入 disk_total/used/free/usage_percent，
// 供监控图表(disk 分组)使用；无根分区时退化为容量最大的分区。
func applyDiskAggregates(data map[string]any, partitions []diskPartition) {
	if len(partitions) == 0 {
		return
	}
	chosen := partitions[0]
	for _, p := range partitions {
		if p.MountPoint == "/" {
			chosen = p
			break
		}
		if p.Size > chosen.Size {
			chosen = p
		}
	}
	data["disk_total"] = chosen.Size
	data["disk_used"] = chosen.Used
	data["disk_free"] = chosen.Free
	data["disk_usage_percent"] = chosen.UsagePercent
}

func parseUint(s string) uint64 {
	v, _ := strconv.ParseUint(s, 10, 64)
	return v
}

func (c *Collector) collectDiskWindows(data map[string]any) (map[string]any, error) {
	data["disk_total"] = 0
	data["disk_used"] = 0
	data["disk_free"] = 0
	return data, nil
}

func (c *Collector) collectNetwork() (map[string]any, error) {
	data := make(map[string]any)

	switch runtime.GOOS {
	case "linux":
		return c.collectNetworkLinux(data)
	case "darwin":
		return c.collectNetworkDarwin(data)
	case "windows":
		return c.collectNetworkWindows(data)
	default:
		data["network_interfaces"] = 0
		return data, nil
	}
}

func (c *Collector) collectNetworkLinux(data map[string]any) (map[string]any, error) {
	data["network_rx_bytes"] = 0
	data["network_tx_bytes"] = 0
	data["network_interfaces"] = 0
	return data, nil
}

func (c *Collector) collectNetworkDarwin(data map[string]any) (map[string]any, error) {
	// Get network stats via netstat
	out, err := execCommand("netstat", "-ib")
	if err != nil {
		data["network_rx_bytes"] = 0
		data["network_tx_bytes"] = 0
		data["network_interfaces"] = 0
		return data, nil
	}

	totalRx := uint64(0)
	totalTx := uint64(0)
	interfaces := make(map[string]bool)

	lines := strings.Split(string(out), "\n")
	for i, line := range lines {
		if i == 0 {
			continue // skip header
		}
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}

		name := fields[0]
		if name == "lo0" || name == "" || strings.HasPrefix(name, "gif") || strings.HasPrefix(name, "fwd") {
			continue
		}

		interfaces[name] = true

		// ibyte index depends on netstat version, typically field 6
		// obyte index typically field 9
		if idx := findNetstatColumn(lines[0], "Ibytes"); idx > 0 && idx < len(fields) {
			val, _ := strconv.ParseUint(fields[idx], 10, 64)
			totalRx += val
		}
		if idx := findNetstatColumn(lines[0], "Obytes"); idx > 0 && idx < len(fields) {
			val, _ := strconv.ParseUint(fields[idx], 10, 64)
			totalTx += val
		}
	}

	data["network_rx_bytes"] = totalRx
	data["network_tx_bytes"] = totalTx
	data["network_interfaces"] = len(interfaces)

	return data, nil
}

func findNetstatColumn(header, colName string) int {
	fields := strings.Fields(header)
	for i, f := range fields {
		if f == colName {
			return i
		}
	}
	return -1
}

func (c *Collector) collectNetworkWindows(data map[string]any) (map[string]any, error) {
	data["network_rx_bytes"] = 0
	data["network_tx_bytes"] = 0
	data["network_interfaces"] = 0
	return data, nil
}

func (c *Collector) collectSystem() (map[string]any, error) {
	data := make(map[string]any)

	hostname, _ := os.Hostname()
	data["hostname"] = hostname
	data["go_version"] = runtime.Version()
	data["collect_time"] = time.Now().Format(time.RFC3339)
	data["os"] = osDisplayName(runtime.GOOS)
	data["arch"] = runtime.GOARCH
	data["kernel_version"] = collectKernelVersion()
	data["os_version"] = collectOSVersion()
	data["cpu_vendor"] = collectCPUVendor()
	data["mac_address"] = primaryMACAddress()

	return data, nil
}

// osDisplayName 将 runtime.GOOS 归一化为面向用户的操作系统名称。
func osDisplayName(goos string) string {
	switch goos {
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	default:
		return goos
	}
}

// collectKernelVersion 返回内核版本(uname -r)，Windows 下 best-effort 留空。
func collectKernelVersion() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	if out, err := execCommand("uname", "-r"); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// collectOSVersion 返回发行版/系统版本：
// Linux 读取 /etc/os-release 的 PRETTY_NAME，macOS 使用 sw_vers，Windows 留空。
func collectOSVersion() string {
	switch runtime.GOOS {
	case "linux":
		if v := readOSReleasePrettyName(); v != "" {
			return v
		}
	case "darwin":
		if out, err := execCommand("sw_vers", "-productVersion"); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

// readOSReleasePrettyName 从 /etc/os-release 解析 PRETTY_NAME(去掉引号)，回退 NAME。
func readOSReleasePrettyName() string {
	file, err := os.Open("/etc/os-release")
	if err != nil {
		return ""
	}
	defer file.Close()

	var name string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
		if v, ok := strings.CutPrefix(line, "NAME="); ok {
			name = strings.Trim(v, `"`)
		}
	}
	return name
}

// collectCPUVendor 返回 CPU 型号/厂商标识：
// Linux 取 /proc/cpuinfo 的 model name(回退 vendor_id)，macOS 取 machdep.cpu.brand_string。
func collectCPUVendor() string {
	switch runtime.GOOS {
	case "linux":
		return readLinuxCPUModel()
	case "darwin":
		if out, err := execCommand("sysctl", "-n", "machdep.cpu.brand_string"); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

// readLinuxCPUModel 解析 /proc/cpuinfo，优先 model name，回退 vendor_id。
func readLinuxCPUModel() string {
	file, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	defer file.Close()

	var vendor string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if key == "model name" && val != "" {
			return val
		}
		if key == "vendor_id" && vendor == "" {
			vendor = val
		}
	}
	return vendor
}

// primaryMACAddress 选取第一个处于 up 状态、非回环、含有效硬件地址的网卡 MAC。
func primaryMACAddress() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}
		hw := iface.HardwareAddr.String()
		if hw == "" {
			continue
		}
		return hw
	}
	return ""
}

// macOS specific functions
func getDarwinLoadAvg() ([3]float64, error) {
	var loadAvg [3]float64
	out, err := execCommand("sysctl", "-n", "vm.loadavg")
	if err != nil {
		return loadAvg, err
	}

	// Output format: { 3.80 4.01 3.60 }
	cleaned := strings.TrimLeft(strings.TrimSpace(string(out)), "{")
	cleaned = strings.TrimRight(cleaned, "}")
	fields := strings.Fields(cleaned)
	if len(fields) < 3 {
		return loadAvg, nil
	}

	for i := 0; i < 3; i++ {
		val, err := strconv.ParseFloat(fields[i], 64)
		if err == nil {
			loadAvg[i] = val
		}
	}

	return loadAvg, nil
}

func getDarwinCPUUsage() (float64, error) {
	out, err := execCommand("top", "-l", "1", "-n", "0")
	if err != nil {
		return 0, err
	}

	output := string(out)
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "CPU usage") {
			// Parse "CPU usage: 45.23% user, 12.34% sys, 42.43% idle"
			parts := strings.Split(line, ":")
			if len(parts) < 2 {
				continue
			}
			// Find user percentage
			for _, part := range strings.Split(parts[1], ",") {
				part = strings.TrimSpace(part)
				if strings.Contains(part, "user") {
					valStr := strings.TrimSuffix(strings.TrimSpace(part), "% user")
					val, err := strconv.ParseFloat(valStr, 64)
					if err == nil {
						return val, nil
					}
				}
			}
		}
	}

	return 0, nil
}

func execCommand(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	return cmd.Output()
}

func (c *Collector) collectScript(scriptConfig config.ScriptCollectorConfig) CollectorFunc {
	return func() (map[string]any, error) {
		return c.executeScriptCollector(scriptConfig)
	}
}

func (c *Collector) executeScriptCollector(scriptConfig config.ScriptCollectorConfig) (map[string]any, error) {
	scriptPath := scriptConfig.Path
	if !filepath.IsAbs(scriptPath) {
		scriptPath = filepath.Join(c.config.GetScriptDir(), scriptPath)
	}

	if _, err := os.Stat(scriptPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("script not found: %s", scriptPath)
	}

	timeout := scriptConfig.Timeout
	if timeout == 0 {
		timeout = c.config.Executor.Timeout
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch scriptConfig.Type {
	case "python", "py":
		cmd = exec.CommandContext(ctx, c.config.GetPythonPath(), scriptConfig.Path)
	case "shell", "sh", "bash":
		cmd = exec.CommandContext(ctx, "bash", scriptConfig.Path)
	case "powershell", "ps1":
		cmd = exec.CommandContext(ctx, "powershell", "-ExecutionPolicy", "Bypass", "-File", scriptConfig.Path)
	case "bat", "cmd":
		cmd = exec.CommandContext(ctx, "cmd", "/c", scriptConfig.Path)
	default:
		return nil, fmt.Errorf("unsupported script type: %s", scriptConfig.Type)
	}

	cmd.Dir = c.config.GetScriptDir()

	for key, value := range scriptConfig.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", key, value))
	}

	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("script execution failed: %s, error: %w, output: %s", scriptPath, err, string(output))
	}

	return c.parseScriptOutput(output, scriptConfig.Name)
}

func (c *Collector) parseScriptOutput(output []byte, scriptName string) (map[string]any, error) {
	output = bytes.TrimSpace(output)

	var scriptData map[string]any
	if err := json.Unmarshal(output, &scriptData); err != nil {
		return nil, fmt.Errorf("failed to parse script output as JSON: %w", err)
	}

	result := make(map[string]any)
	for key, value := range scriptData {
		result["script_"+key] = value
	}

	return result, nil
}
