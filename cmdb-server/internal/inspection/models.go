package inspection

import (
	"time"

	"cmdb-server/internal/execfg"
)

var PythonPath string

type InspectionTask struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	TargetType       string   `json:"target_type"`
	Targets          string   `json:"targets"`
	Config           string   `json:"config"`
	Schedule         string   `json:"schedule"`
	Status           string   `json:"status"`
	ReportTemplateID string   `json:"report_template_id"`
	NotifyChannels   []string `json:"notify_channels"`
	CreatedBy        string   `json:"created_by"`
	CreatedAt        string   `json:"created_at"`
	UpdatedAt        string   `json:"updated_at"`
	Enabled          *bool    `json:"enabled"`
	NextRunAt        string   `json:"next_run_at,omitempty"`
	ShardID          int      `json:"shard_id"`
}

type InspectionResult struct {
	ID           string `json:"id"`
	TaskID       string `json:"task_id"`
	RunID        string `json:"run_id"`
	Target       string `json:"target"`
	Status       string `json:"status"`
	Output       string `json:"output"`
	ErrorMsg     string `json:"error_msg"`
	ExecutedBy   string `json:"executed_by"`
	AiAnalysis   string `json:"ai_analysis"`
	AiSuggestion string `json:"ai_suggestion"`
	CreatedAt    string `json:"created_at"`
}

type InspectionTemplate struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Category    string      `json:"category"`
	Icon        string      `json:"icon"`
	Checks      []CheckItem `json:"checks"`
	CreatedBy   string      `json:"created_by"`
	CreatedAt   string      `json:"created_at"`
	UpdatedAt   string      `json:"updated_at"`
}

type ReportTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Content     string `json:"content"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type AIConfig struct {
	BaseURL     string  `yaml:"base_url"`
	APIKey      string  `yaml:"api_key"`
	Model       string  `yaml:"model"`
	Temperature float64 `yaml:"temperature"`
	MaxTokens   int     `yaml:"max_tokens"`
}

type TargetConfig struct {
	Host          string `json:"host"`
	Port          int    `json:"port"`
	User          string `json:"user"`
	Password      string `json:"password,omitempty"`
	KeyFile       string `json:"key_file,omitempty"`
	KeyPassphrase string `json:"key_passphrase,omitempty"`
	Kubeconfig    string `json:"kubeconfig,omitempty"`
	AuthType      string `json:"auth_type,omitempty"`
}

type CheckItem struct {
	Name   string `json:"name"`
	Command string `json:"command"`
}

type MySQLCredential struct {
	Host     string `json:"host"`
	Port     string `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
}

type TaskConfig struct {
	Checks           []CheckItem      `json:"checks"`
	Timeout          int              `json:"timeout"`
	ToolType         string           `json:"tool_type"`
	Modules          string           `json:"modules"`
	MySQLHost        string           `json:"mysql_host"`
	MySQLPort        string           `json:"mysql_port"`
	MySQLUser        string           `json:"mysql_user"`
	MySQLPass        string           `json:"mysql_password"`
	SQLQuery         string           `json:"sql_query"`
	MySQLCredentials []MySQLCredential `json:"mysql_credentials"`
}

type PeriodicRecord struct {
	ID           string `json:"id"`
	TaskID       string `json:"task_id"`
	TaskName     string `json:"task_name"`
	RunID        string `json:"run_id"`
	Status       string `json:"status"`
	Schedule     string `json:"schedule"`
	StartedAt    string `json:"started_at"`
	FinishedAt   string `json:"finished_at,omitempty"`
	DurationMs   int    `json:"duration_ms"`
	ErrorMsg     string `json:"error_msg,omitempty"`
	SourceType   string `json:"source_type"`
	CreatedAt    string `json:"created_at"`
}

type AssetFind struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Tags             string `json:"tags"`
	DataSourceType   string `json:"data_source_type"`
	DataSourceConfig string `json:"data_source_config"`
	ModelConfigType  string `json:"model_config_type"`
	ModelConfig      string `json:"model_config"`
	Schedule         string `json:"schedule"`
	Status           string `json:"status"`
	CreatedBy        string `json:"created_by"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
	Enabled          bool   `json:"enabled"`
	NextRunAt        string `json:"next_run_at,omitempty"`
	ShardID          int    `json:"shard_id"`
}

type StepResult struct {
	Step    int    `json:"step"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type AssetDiscoveryRecord struct {
	ID            string       `json:"id"`
	AssetFindID   string       `json:"asset_find_id"`
	AssetFindName string       `json:"asset_find_name"`
	RunID         string       `json:"run_id"`
	Status        string       `json:"status"`
	ModelConfig   string       `json:"model_config"`
	ScriptOutput  string       `json:"script_output"`
	ErrorMsg      string       `json:"error_msg"`
	StartedAt     string       `json:"started_at"`
	FinishedAt    string       `json:"finished_at,omitempty"`
	DurationMs    int          `json:"duration_ms"`
	SourceType    string       `json:"source_type"`
	CreatedAt     string       `json:"created_at"`
	StepsResult   []StepResult `json:"steps_result,omitempty"`
}

// getTimeout 单次巡检的执行超时：优先用任务配置里的 timeout，
// 没配置时回落到 EXEC_TIMEOUT.inspection_sec（配置文件可改）。
func (c *TaskConfig) getTimeout() time.Duration {
	if c.Timeout > 0 {
		return time.Duration(c.Timeout) * time.Second
	}
	return execfg.Inspection()
}

func nowStr() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

func SetPythonPath(path string) {
	PythonPath = path
}
