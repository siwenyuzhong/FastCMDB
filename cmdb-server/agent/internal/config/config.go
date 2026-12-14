package config

import (
	"crypto/sha1"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	agentassets "cmdb-agent"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

type AgentConfig struct {
	Agent     AgentSettings   `yaml:"agent"`
	CMDB      CMDBSettings    `yaml:"cmdb"`
	Collector CollectorConfig `yaml:"collector"`
	Executor  ExecutorConfig  `yaml:"executor"`
	Security  SecurityConfig  `yaml:"security"`
	Update    UpdateConfig    `yaml:"update"`
}

type AgentSettings struct {
	ID       string `yaml:"id"`
	DeviceID int    `yaml:"device_id"`
	Port     int    `yaml:"port"`
	LogLevel string `yaml:"log_level"`
	LogFile  string `yaml:"log_file"`
	DataDir  string `yaml:"data_dir"`
}

type CMDBSettings struct {
	ServerURL         string `yaml:"server_url"`
	Token             string `yaml:"token"`
	HeartbeatInterval int    `yaml:"heartbeat_interval"`
	ReportInterval    int    `yaml:"report_interval"`
	ConnectTimeout    int    `yaml:"connect_timeout"`
}

type CollectorConfig struct {
	Interval   int                     `yaml:"interval"`
	Enabled    []string                `yaml:"enabled"`
	Scripts    []ScriptCollectorConfig `yaml:"scripts"`
	FieldsPath string                  `yaml:"fields_path"`
	ModelsDir  string                  `yaml:"models_dir"`
}

type ScriptCollectorConfig struct {
	Name    string            `yaml:"name"`
	Path    string            `yaml:"path"`
	Type    string            `yaml:"type"`
	Args    []string          `yaml:"args,omitempty"`
	Env     map[string]string `yaml:"env,omitempty"`
	Timeout int               `yaml:"timeout,omitempty"`
}

type ExecutorConfig struct {
	ScriptDir     string `yaml:"script_dir"`
	PythonPath    string `yaml:"python_path"`
	Timeout       int    `yaml:"timeout"`
	MaxConcurrent int    `yaml:"max_concurrent"`
}

type SecurityConfig struct {
	AllowedTypes []string `yaml:"allowed_types"`
	AllowedDirs  []string `yaml:"allowed_dirs"`
	EnableFilter bool     `yaml:"enable_filter"`
}

type UpdateConfig struct {
	Enabled       bool `yaml:"enabled"`
	CheckInterval int  `yaml:"check_interval"`
}

var (
	config     *AgentConfig
	configOnce sync.Once
)

func Load(path string) (*AgentConfig, error) {
	configOnce.Do(func() {
		config = &AgentConfig{
			Agent: AgentSettings{
				Port:     5004,
				LogLevel: "info",
				LogFile:  "./logs/agent.log",
				DataDir:  "data",
			},
			CMDB: CMDBSettings{
				ServerURL:         "http://127.0.0.1:5003",
				HeartbeatInterval: 30,
				ReportInterval:    60,
				ConnectTimeout:    10,
			},
			Collector: CollectorConfig{
				Interval:  30,
				Enabled:   []string{"cpu", "memory", "disk", "network", "system"},
				ModelsDir: "models",
			},
			Executor: ExecutorConfig{
				ScriptDir:     "scripts",
				PythonPath:    "python3",
				Timeout:       300,
				MaxConcurrent: 10,
			},
			Security: SecurityConfig{
				AllowedTypes: []string{"python", "shell", "py", "sh", "bash", "powershell", "ps1", "bat", "cmd"},
				AllowedDirs:  []string{},
				EnableFilter: true,
			},
			Update: UpdateConfig{
				Enabled:       true,
				CheckInterval: 3600,
			},
		}
	})

	if path == "" {
		path = "configs/agent.yaml"
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read config: %w", err)
		}
		// configs/agent.yaml 不存在，尝试同级 agent.yaml
		data, err = os.ReadFile("agent.yaml")
		if err != nil {
			if os.IsNotExist(err) {
				return config, nil
			}
			return nil, fmt.Errorf("read config: %w", err)
		}
	}

	if err := yaml.Unmarshal(data, config); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	if config.Agent.ID == "" {
		config.Agent.ID = machineID()
		if err := config.Save(path); err != nil {
			return nil, fmt.Errorf("save config: %w", err)
		}
	}

	return config, nil
}

// machineID generates a deterministic ID based on the primary MAC address,
// ensuring the same machine always gets the same agent ID.
func machineID() string {
	interfaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range interfaces {
			if iface.Flags&net.FlagLoopback == 0 && len(iface.HardwareAddr) > 0 {
				mac := iface.HardwareAddr.String()
				return uuid.NewHash(sha1.New(), uuid.NameSpaceOID, []byte(mac), 5).String()
			}
		}
	}
	return uuid.New().String()
}

func (c *AgentConfig) Save(path string) error {
	if path == "" {
		path = "configs/agent.yaml"
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create dir: %w", err)
	}

	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	return os.WriteFile(path, data, 0644)
}

func (c *AgentConfig) GetListenAddr() string {
	return fmt.Sprintf(":%d", c.Agent.Port)
}

func (c *AgentConfig) GetPythonPath() string {
	if c.Executor.PythonPath == "" {
		return "python3"
	}
	return c.Executor.PythonPath
}

func (c *AgentConfig) GetScriptDir() string {
	if c.Executor.ScriptDir == "" {
		return "scripts"
	}
	return c.Executor.ScriptDir
}

func (c *AgentConfig) GetModelsDir() string {
	if c.Collector.ModelsDir == "" {
		return "models"
	}
	return c.Collector.ModelsDir
}

// GetLogDir 返回日志目录：优先使用 log_file 所在目录，未配置时回退到 logs。
func (c *AgentConfig) GetLogDir() string {
	if c.Agent.LogFile != "" {
		return filepath.Dir(c.Agent.LogFile)
	}
	return "logs"
}

// EnsureDirs 确保 agent 运行所需的目录（configs、logs、scripts）存在，缺失则创建。
// configPath 为空时按默认路径处理。返回首个创建失败的错误。
func (c *AgentConfig) EnsureDirs(configPath string) error {
	if configPath == "" {
		configPath = "configs/agent.yaml"
	}
	dirs := []string{
		filepath.Dir(configPath),
		c.GetLogDir(),
		c.GetScriptDir(),
		c.GetModelsDir(),
	}
	seen := make(map[string]bool, len(dirs))
	for _, d := range dirs {
		d = filepath.Clean(d)
		if d == "" || d == "." || seen[d] {
			continue
		}
		seen[d] = true
		if err := os.MkdirAll(d, 0755); err != nil {
			return fmt.Errorf("create dir %q: %w", d, err)
		}
	}
	return nil
}

// RestoreDefaultFiles 将内置的默认配置模板与示例脚本写入磁盘，仅在目标文件不存在时创建，
// 绝不覆盖用户已有配置。返回本次新建的文件路径列表。
// 覆盖对象：configs/agent.yaml、configs/fields.json、scripts/examples/*。
func (c *AgentConfig) RestoreDefaultFiles(configPath string) ([]string, error) {
	if configPath == "" {
		configPath = "configs/agent.yaml"
	}
	var created []string

	// 1) agent.yaml：缺失时写入带注释的模板，并就地补上生成的实例 ID（保留注释）
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		tpl, rerr := agentassets.Templates.ReadFile("configs/agent.yaml")
		if rerr != nil {
			return created, fmt.Errorf("read embedded agent.yaml: %w", rerr)
		}
		if c.Agent.ID == "" {
			c.Agent.ID = machineID()
		}
		content := injectAgentID(string(tpl), c.Agent.ID)
		if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
			return created, err
		}
		if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
			return created, err
		}
		created = append(created, configPath)
	}

	// 2) fields.json（collector 读取 configs/fields.json，故默认落在 CWD 下的 configs 目录）
	fieldsDst := c.Collector.FieldsPath
	if fieldsDst == "" {
		fieldsDst = filepath.Join("configs", "fields.json")
	}
	ok, err := copyEmbedded(agentassets.Templates, "configs/fields.json", fieldsDst)
	if err != nil {
		return created, err
	}
	if ok {
		created = append(created, fieldsDst)
	}

	// 3) scripts/examples/*
	entries, err := agentassets.Templates.ReadDir("scripts/examples")
	if err != nil {
		return created, fmt.Errorf("read embedded examples: %w", err)
	}
	examplesDir := filepath.Join(c.GetScriptDir(), "examples")
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		dst := filepath.Join(examplesDir, e.Name())
		ok, cerr := copyEmbedded(agentassets.Templates, "scripts/examples/"+e.Name(), dst)
		if cerr != nil {
			return created, cerr
		}
		if ok {
			created = append(created, dst)
		}
	}

	// 4) models/ 下的模型采集示例脚本（保留子目录结构，如 models/example/collect_example.py）
	//    collector 只扫描 models 顶层脚本，example/ 子目录内的示例不会被自动执行，避免与真实模型采集脚本冲突。
	modelsDir := c.GetModelsDir()
	// 清理历史遗留的顶层示例脚本，避免被当作模型采集脚本执行造成冲突。
	if _, serr := os.Stat(filepath.Join(modelsDir, "collect_host.py")); serr == nil {
		if rerr := os.Remove(filepath.Join(modelsDir, "collect_host.py")); rerr == nil {
			slog.Info("removed legacy models/collect_host.py example")
		}
	}
	err = copyEmbeddedTree(agentassets.Templates, "scripts/models_examples", modelsDir, &created)
	if err != nil {
		return created, fmt.Errorf("restore models examples: %w", err)
	}

	return created, nil
}

// copyEmbeddedTree 递归复制内嵌 FS 的 src 目录到本地 dstDir，保留相对目录结构，
// 仅写入不存在的文件。返回错误为首次复制失败的原因。
func copyEmbeddedTree(efs embed.FS, src, dstDir string, created *[]string) error {
	return fs.WalkDir(efs, src, func(rel string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			return nil
		}
		relPath := strings.TrimPrefix(rel, src+"/")
		dst := filepath.Join(dstDir, relPath)
		ok, cerr := copyEmbedded(efs, rel, dst)
		if cerr != nil {
			return cerr
		}
		if ok {
			*created = append(*created, dst)
		}
		return nil
	})
}

// copyEmbedded 从内嵌 FS 复制单个文件到 dst，仅当 dst 不存在时写入。返回是否已写入。
func copyEmbedded(fs embed.FS, src, dst string) (bool, error) {
	if dst == "" {
		return false, nil
	}
	if _, err := os.Stat(dst); err == nil {
		return false, nil
	}
	data, err := fs.ReadFile(src)
	if err != nil {
		return false, fmt.Errorf("read embedded %q: %w", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return false, err
	}
	mode := os.FileMode(0644)
	switch strings.ToLower(filepath.Ext(dst)) {
	case ".sh", ".bash", ".py", ".ps1", ".bat", ".cmd":
		mode = 0755
	}
	if err := os.WriteFile(dst, data, mode); err != nil {
		return false, err
	}
	return true, nil
}

// injectAgentID 把模板里空的 `id:` 行替换为给定 ID，保留原有缩进与注释。
func injectAgentID(content, id string) string {
	lines := strings.Split(content, "\n")
	for i, ln := range lines {
		if strings.TrimSpace(ln) != "id:" {
			continue
		}
		indent := ln[:len(ln)-len(strings.TrimLeft(ln, " \t"))]
		lines[i] = indent + "id: " + id
		break
	}
	return strings.Join(lines, "\n")
}

func (c *AgentConfig) IsScriptTypeAllowed(scriptType string) bool {
	if !c.Security.EnableFilter {
		return true
	}
	for _, allowed := range c.Security.AllowedTypes {
		if allowed == scriptType {
			return true
		}
	}
	return false
}

func (c *AgentConfig) IsScriptDirAllowed(scriptPath string) bool {
	if len(c.Security.AllowedDirs) == 0 {
		return true
	}
	absPath, err := filepath.Abs(scriptPath)
	if err != nil {
		return false
	}
	for _, dir := range c.Security.AllowedDirs {
		absDir, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		if filepath.HasPrefix(absPath, absDir) {
			return true
		}
	}
	return false
}

func Get() *AgentConfig {
	if config == nil {
		config = &AgentConfig{}
	}
	return config
}
