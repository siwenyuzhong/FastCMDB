package inspection

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

//go:embed tools/*.py
var embeddedToolsFS embed.FS

var ToolScriptMap = map[string]string{
	"linux_inspection": "linux_inspection.py",
	"ssh_perf_check":   "ssh_perf_check.py",
}

var builtinTools = []ToolDefinition{
	{
		Type:        "linux_inspection",
		Name:        "Linux 全功能巡检",
		Description: "基于 linux_inspection.py 的全方位 Linux 服务器巡检工具，支持系统基础、Java诊断、数据库深度巡检等 20+ 检查模块",
		Script:      "linux_inspection.py",
		Modules: []ToolModule{
			{Name: "system", Label: "系统信息", Description: "OS版本、内核、主机名、IP/网关/DNS、运行时间、时区"},
			{Name: "cpu", Label: "CPU", Description: "CPU型号/核心数、使用率、1/5/15分钟负载、TOP进程"},
			{Name: "memory", Label: "内存", Description: "物理内存/缓存/Buffer、Swap、OOM日志"},
			{Name: "disk", Label: "磁盘", Description: "磁盘使用率、inode、大文件、IO繁忙、只读挂载"},
			{Name: "network", Label: "网络", Description: "网卡流量、监听端口、TCP连接、防火墙、丢包"},
			{Name: "process", Label: "进程", Description: "进程数、僵尸进程、Cron任务、异常进程"},
			{Name: "log", Label: "日志", Description: "系统日志/安全日志/内核日志、Crash、OOM"},
			{Name: "security", Label: "安全", Description: "可疑账号、空密码、特权用户、sudo、SSH配置"},
			{Name: "hardware", Label: "硬件", Description: "CPU温度、磁盘健康、RAID、DMI信息"},
			{Name: "middleware", Label: "中间件", Description: "MySQL/Redis/Nginx/Tomcat/Docker状态、连接数、慢查询"},
			{Name: "backup", Label: "备份", Description: "备份任务、备份文件、业务端口、SSL证书"},
			{Name: "alert", Label: "告警", Description: "阈值告警(CPU>80%/MEM>85%/DISK>85%/SWAP>50%)"},
			{Name: "jvm_crash", Label: "Java诊断", Description: "Java进程检测、Crash日志、jstack死锁、jmap堆对象、jstat GC"},
			{Name: "mysql_deep", Label: "MySQL深度诊断", Description: "MySQL 23项深度诊断(连接数/BufferPool/DB大小/慢查询/索引分析/复制/InnoDB/参数调优)"},
			{Name: "db_health", Label: "MySQL数据库健康", Description: "数据库健康评分、容量预测、瓶颈分析(CPU/IO/锁/连接/慢查询)"},
			{Name: "db_security", Label: "MySQL数据库安全", Description: "SQL注入检测、敏感数据扫描、权限审计、密码策略"},
			{Name: "db_locks", Label: "MySQL数据库锁", Description: "锁统计、死锁检测、阻塞链追踪"},
			{Name: "db_backup", Label: "MySQL数据库备份", Description: "全量/增量备份(mysqldump/pg_dump/expdp)、Cron调度、备份校验"},
			{Name: "db_sql", Label: "MySQL-SQL审核", Description: "SQL规范审计(5维度)、DDL影响分析、重写优化、Schema查询"},
		},
	},
	{
		Type:        "ssh_perf_check",
		Name:        "SSH 性能快速检测",
		Description: "基于 ssh_perf_check.py 的轻量级 SSH 性能检查，快速获取 CPU/内存/磁盘/进程等基础指标",
		Script:      "ssh_perf_check.py",
		Modules: []ToolModule{
			{Name: "all", Label: "全量检查", Description: "执行所有基础性能检查项目"},
		},
	},
}

var defaultSuites = []InspectionSuite{
	{
		Name:        "巡检全部",
		Description: "执行所有可用的巡检模块，全面检查服务器状态",
		ToolType:    "linux_inspection",
		Modules:     "all",
		IsBuiltin:   true,
	},
	{
		Name:        "基础巡检",
		Description: "快速检查 CPU/内存/磁盘/告警等核心指标",
		ToolType:    "linux_inspection",
		Modules:     "cpu,memory,disk,alert",
		IsBuiltin:   true,
	},
	{
		Name:        "数据库深度巡检",
		Description: "对数据库进行全面健康检查、安全审计和性能诊断",
		ToolType:    "linux_inspection",
		Modules:     "db_health,db_security,db_locks,db_backup,db_sql",
		IsBuiltin:   true,
	},
	{
		Name:        "Java 诊断",
		Description: "检测 Java 进程、分析 Crash 日志、JVM 内存和 GC 状态",
		ToolType:    "linux_inspection",
		Modules:     "jvm_crash",
		IsBuiltin:   true,
	},
	{
		Name:        "SSH 性能快速检测",
		Description: "轻量级 SSH 连接性能检查，快速获取服务器基础运行状况",
		ToolType:    "ssh_perf_check",
		Modules:     "all",
		IsBuiltin:   true,
	},
}

type ToolDefinition struct {
	Type        string       `json:"type"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Script      string       `json:"script"`
	Modules     []ToolModule `json:"modules"`
}

type ToolModule struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type InspectionSuite struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ToolType    string `json:"tool_type"`
	Modules     string `json:"modules"`
	Targets     string `json:"targets"`
	IsBuiltin   bool   `json:"is_builtin"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func CreateSuitesTable() error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS inspection_suites (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			tool_type TEXT NOT NULL DEFAULT 'linux_inspection',
			modules TEXT NOT NULL DEFAULT 'all',
			targets TEXT DEFAULT '[]',
			is_builtin BOOLEAN DEFAULT false,
			created_by TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return err
	}
	db.Exec(`ALTER TABLE inspection_suites ADD COLUMN IF NOT EXISTS targets TEXT DEFAULT '[]'`)
	return nil
}

func SeedDefaultSuites() error {
	for _, s := range defaultSuites {
		var count int
		err := db.QueryRow(`SELECT COUNT(*) FROM inspection_suites WHERE is_builtin=true AND name=$1`, s.Name).Scan(&count)
		if err != nil || count > 0 {
			continue
		}
		id := uuid.New().String()
		now := time.Now().UTC().Format("2006-01-02 15:04:05")
		_, err = db.Exec(
			`INSERT INTO inspection_suites (id, name, description, tool_type, modules, targets, is_builtin, created_by, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			id, s.Name, s.Description, s.ToolType, s.Modules, "[]", true, "system", now, now)
		if err != nil {
			log.Printf("seed suite %s failed: %v", s.Name, err)
		}
	}
	return nil
}

func SeedInspectionScripts(toolsDir string) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS scripts (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL DEFAULT '',
		name TEXT NOT NULL,
		type TEXT DEFAULT 'python',
		content TEXT DEFAULT '',
		description TEXT DEFAULT '',
		category TEXT DEFAULT '工具',
		input_params TEXT DEFAULT '[]',
		output_params TEXT DEFAULT '[]',
		debug_status TEXT DEFAULT '未通过',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	if err != nil {
		return fmt.Errorf("create scripts table: %w", err)
	}

	var scriptFS fs.FS
	if info, err := os.Stat(toolsDir); err == nil && info.IsDir() {
		log.Printf("[inspection] 使用本地磁盘目录加载巡检脚本: %s", toolsDir)
		scriptFS = os.DirFS(toolsDir)
	} else {
		log.Printf("[inspection] 未检测到本地目录 %s，回退使用内嵌资源 (embed.FS) 加载巡检脚本", toolsDir)
		subFS, subErr := fs.Sub(embeddedToolsFS, "tools")
		if subErr != nil {
			return fmt.Errorf("load embedded tools fs: %w", subErr)
		}
		scriptFS = subFS
	}

	entries, err := fs.ReadDir(scriptFS, ".")
	if err != nil {
		return fmt.Errorf("read scripts fs: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".py") {
			continue
		}
		content, err := fs.ReadFile(scriptFS, entry.Name())
		if err != nil {
			log.Printf("read script file %s: %v", entry.Name(), err)
			continue
		}
		var existingID string
		err = db.QueryRow(`SELECT id FROM scripts WHERE name=$1 AND user_id='system'`, entry.Name()).Scan(&existingID)
		now := time.Now().UTC().Format("2006-01-02 15:04:05")
		if err == nil {
			_, err = db.Exec(
				`UPDATE scripts SET content=$1, updated_at=$2 WHERE id=$3`,
				string(content), now, existingID)
			if err != nil {
				log.Printf("update script %s failed: %v", entry.Name(), err)
			} else {
				log.Printf("updated script %s (id=%s)", entry.Name(), existingID)
			}
		} else {
			id := uuid.New().String()
			_, err = db.Exec(
				`INSERT INTO scripts (id, user_id, name, type, content, description, category, input_params, output_params, debug_status, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
				id, "system", entry.Name(), "python", string(content), "内置巡检脚本", "巡检工具", "[]", "[]", "已通过", now, now)
			if err != nil {
				log.Printf("seed script %s failed: %v", entry.Name(), err)
			} else {
				log.Printf("seeded script %s (id=%s)", entry.Name(), id)
			}
		}
	}
	return nil
}

func GetScriptContent(toolType string) (string, error) {
	scriptName, ok := ToolScriptMap[toolType]
	if !ok {
		return "", fmt.Errorf("unknown tool type: %s", toolType)
	}
	var content string
	err := db.QueryRow(`SELECT content FROM scripts WHERE name=$1 AND user_id='system'`, scriptName).Scan(&content)
	if err != nil {
		return "", fmt.Errorf("script %s not found in DB: %w", scriptName, err)
	}
	return content, nil
}

// @Summary      获取工具列表
// @Description  获取所有内置检查工具
// @Tags         检查套件
// @Accept       json
// @Produce      json
// @Success      200  {array}  ToolDefinition
// @Failure      500  {object}  map[string]string
// @Router       /inspection/tools [get]
func listTools(w http.ResponseWriter, r *http.Request) {
	jsonResult(w, builtinTools)
}

// @Summary      获取检查工具脚本
// @Description  根据工具类型获取检查工具脚本内容
// @Tags         检查套件
// @Accept       json
// @Produce      json
// @Param        toolType  path  string  true  "工具类型"
// @Success      200  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/tools/{toolType}/script [get]
func getToolScript(w http.ResponseWriter, r *http.Request) {
	toolType := mux.Vars(r)["toolType"]
	log.Printf("[getToolScript] toolType=%q", toolType)
	var tool *ToolDefinition
	for i := range builtinTools {
		if builtinTools[i].Type == toolType {
			tool = &builtinTools[i]
			break
		}
	}
	if tool == nil {
		log.Printf("[getToolScript] tool not found for type=%q", toolType)
		jsonError(w, "tool not found", 404)
		return
	}
	log.Printf("[getToolScript] found tool script=%q", tool.Script)
	var name, content string
	err := db.QueryRow(`SELECT name, content FROM scripts WHERE name=$1 AND user_id='system'`, tool.Script).Scan(&name, &content)
	if err != nil {
		log.Printf("[getToolScript] db query error: %v", err)
		jsonError(w, "script not found", 404)
		return
	}
	log.Printf("[getToolScript] returning script name=%q len=%d", name, len(content))
	jsonResult(w, map[string]string{"name": name, "content": content, "tool_type": toolType})
}

// @Summary      更新检查工具脚本
// @Description  根据工具类型更新检查工具脚本内容
// @Tags         检查套件
// @Accept       json
// @Produce      json
// @Param        toolType  path  string  true  "工具类型"
// @Param        body  body  map[string]any  true  "脚本内容"
// @Success      200  {object}  map[string]bool
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/tools/{toolType}/script [put]
func updateToolScript(w http.ResponseWriter, r *http.Request) {
	toolType := mux.Vars(r)["toolType"]
	var tool *ToolDefinition
	for i := range builtinTools {
		if builtinTools[i].Type == toolType {
			tool = &builtinTools[i]
			break
		}
	}
	if tool == nil {
		jsonError(w, "tool not found", 404)
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	_, err := db.Exec(`UPDATE scripts SET content=$1, updated_at=NOW() WHERE name=$2 AND user_id='system'`, body.Content, tool.Script)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]bool{"success": true})
}

// @Summary      获取检查套件列表
// @Description  获取所有检查套件
// @Tags         检查套件
// @Accept       json
// @Produce      json
// @Success      200  {array}  InspectionSuite
// @Failure      500  {object}  map[string]string
// @Router       /inspection/suites [get]
func listSuites(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(`SELECT id, name, description, tool_type, modules, targets, is_builtin, created_by, created_at, updated_at FROM inspection_suites ORDER BY is_builtin DESC, created_at ASC`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	result := make([]InspectionSuite, 0)
	for rows.Next() {
		var s InspectionSuite
		if err := rows.Scan(&s.ID, &s.Name, &s.Description, &s.ToolType, &s.Modules, &s.Targets, &s.IsBuiltin, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt); err != nil {
			continue
		}
		result = append(result, s)
	}
	jsonResult(w, result)
}

// @Summary      创建检查套件
// @Description  创建一条新的检查套件
// @Tags         检查套件
// @Accept       json
// @Produce      json
// @Param        body  body  map[string]any  true  "检查套件"
// @Success      200  {object}  InspectionSuite
// @Failure      500  {object}  map[string]string
// @Router       /inspection/suites [post]
func createSuite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		ToolType    string `json:"tool_type"`
		Modules     string `json:"modules"`
		Targets     string `json:"targets"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		jsonError(w, "name required", 400)
		return
	}
	if body.ToolType == "" {
		body.ToolType = "linux_inspection"
	}
	if body.Modules == "" {
		body.Modules = "all"
	}
	if body.Targets == "" {
		body.Targets = "[]"
	}
	id := uuid.New().String()
	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	createdBy := ""
	if u := r.Header.Get("X-User-Id"); u != "" {
		createdBy = u
	}
	_, err := db.Exec(
		`INSERT INTO inspection_suites (id, name, description, tool_type, modules, targets, is_builtin, created_by, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		id, body.Name, body.Description, body.ToolType, body.Modules, body.Targets, false, createdBy, now, now)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, InspectionSuite{
		ID: id, Name: body.Name, Description: body.Description,
		ToolType: body.ToolType, Modules: body.Modules, Targets: body.Targets,
		IsBuiltin: false, CreatedBy: createdBy,
		CreatedAt: now, UpdatedAt: now,
	})
}

// @Summary      更新检查套件
// @Description  更新一条检查套件
// @Tags         检查套件
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "套件ID"
// @Param        body  body  map[string]any  true  "检查套件"
// @Success      200  {object}  map[string]bool
// @Failure      403  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/suites/{id} [put]
func updateSuite(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var existing struct {
		IsBuiltin bool
	}
	err := db.QueryRow(`SELECT is_builtin FROM inspection_suites WHERE id=$1`, id).Scan(&existing.IsBuiltin)
	if err != nil {
		jsonError(w, "not found", 404)
		return
	}
	if existing.IsBuiltin {
		jsonError(w, "cannot edit built-in suite", 403)
		return
	}

	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		ToolType    string `json:"tool_type"`
		Modules     string `json:"modules"`
		Targets     string `json:"targets"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	_, err = db.Exec(
		`UPDATE inspection_suites SET name=$1, description=$2, tool_type=$3, modules=$4, targets=$5, updated_at=$6 WHERE id=$7`,
		body.Name, body.Description, body.ToolType, body.Modules, body.Targets, now, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]bool{"success": true})
}

// @Summary      删除检查套件
// @Description  根据ID删除一条检查套件
// @Tags         检查套件
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "套件ID"
// @Success      200  {object}  map[string]bool
// @Failure      403  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/suites/{id} [delete]
func deleteSuite(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var existing struct {
		IsBuiltin bool
	}
	err := db.QueryRow(`SELECT is_builtin FROM inspection_suites WHERE id=$1`, id).Scan(&existing.IsBuiltin)
	if err != nil {
		jsonError(w, "not found", 404)
		return
	}
	if existing.IsBuiltin {
		jsonError(w, "cannot delete built-in suite", 403)
		return
	}

	_, err = db.Exec(`DELETE FROM inspection_suites WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]bool{"success": true})
}
