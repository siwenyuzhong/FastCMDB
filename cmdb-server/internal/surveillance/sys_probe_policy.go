package surveillance

import (
	"database/sql"
	"embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"gopkg.in/yaml.v3"
)

//go:embed config/sys_probe_presets.yaml
var embeddedPresetFS embed.FS

// 用户创建的模版
type SysProbePolicy struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	ProbeType   string    `json:"probe_type"` // ssh, snmp
	Script      string    `json:"script,omitempty"`
	OsType      string    `json:"os_type,omitempty"` // linux, windows
	Oids        []OidItem `json:"oids,omitempty"`
	IsPreset    bool      `json:"is_preset"` // 是否预置模版
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type OidItem struct {
	OID         string `json:"oid"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// 配置文件中的预置模版结构
type PresetConfig struct {
	Presets []struct {
		OsType      string    `yaml:"os_type"`
		Name        string    `yaml:"name"`
		Description string    `yaml:"description"`
		ProbeType   string    `yaml:"probe_type"`
		Oids        []OidItem `yaml:"oids"`
	} `yaml:"presets"`
}

func initSysProbePolicyTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS sys_probe_policies (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		description TEXT DEFAULT '',
		probe_type TEXT NOT NULL DEFAULT 'ssh',
		script TEXT DEFAULT '',
		os_type TEXT DEFAULT 'linux',
		oids JSONB DEFAULT '[]',
		is_preset BOOLEAN DEFAULT false,
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	db.Exec(`ALTER TABLE sys_probe_policies ADD COLUMN IF NOT EXISTS is_preset BOOLEAN DEFAULT false`)
}

// LoadAndSyncPresets 从配置文件加载预置模版并同步到数据库（优先本地 config 目录，不存在则使用内嵌配置）
func LoadAndSyncPresets() {
	configPath := filepath.Join("config", "sys_probe_presets.yaml")
	data, err := os.ReadFile(configPath)
	if err != nil {
		// 回退到 embed 内嵌配置
		embeddedData, embedErr := embeddedPresetFS.ReadFile("config/sys_probe_presets.yaml")
		if embedErr != nil {
			log.Printf("[sys-probe] 读取预置配置失败 (本地: %v, 内嵌: %v)", err, embedErr)
			return
		}
		data = embeddedData
		log.Printf("[sys-probe] 使用内嵌预置配置")
	} else {
		log.Printf("[sys-probe] 从本地文件加载预置配置: %s", configPath)
	}

	var cfg PresetConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		log.Printf("[sys-probe] 解析预置配置失败: %v", err)
		return
	}

	db, err := connectDB()
	if err != nil {
		log.Printf("[sys-probe] 数据库连接失败: %v", err)
		return
	}
	initSysProbePolicyTable(db)

	for _, preset := range cfg.Presets {
		oidsJSON := "[]"
		if preset.Oids != nil {
			b, _ := json.Marshal(preset.Oids)
			oidsJSON = string(b)
		}

		// 检查是否已存在（通过 name + is_preset 查找）
		var existsID string
		err := db.QueryRow(`SELECT id FROM sys_probe_policies WHERE name=$1 AND is_preset=true`, preset.Name).Scan(&existsID)
		if err == nil && existsID != "" {
			// 已存在，更新
			now := time.Now().UTC().Format(time.RFC3339)
			_, err = db.Exec(`UPDATE sys_probe_policies SET description=$1, os_type=$2, oids=$3, updated_at=$4 WHERE id=$5`,
				preset.Description, preset.OsType, oidsJSON, now, existsID)
			if err != nil {
				log.Printf("[sys-probe] 更新预置模版 [%s] 失败: %v", preset.Name, err)
			} else {
				log.Printf("[sys-probe] 更新预置模版: %s", preset.Name)
			}
		} else {
			// 不存在，新建
			id := uuid.New().String()
			now := time.Now().UTC().Format(time.RFC3339)
			probeType := preset.ProbeType
			if probeType == "" {
				probeType = "snmp"
			}
			_, err = db.Exec(`INSERT INTO sys_probe_policies (id, name, description, probe_type, os_type, oids, is_preset, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
				id, preset.Name, preset.Description, probeType, preset.OsType, oidsJSON, true, now, now)
			if err != nil {
				log.Printf("[sys-probe] 创建预置模版 [%s] 失败: %v", preset.Name, err)
			} else {
				log.Printf("[sys-probe] 创建预置模版: %s", preset.Name)
			}
		}
	}
	log.Printf("[sys-probe] 预置模版同步完成，共 %d 条", len(cfg.Presets))
}

// @Summary      获取系统探测策略列表
// @Description  获取所有系统探测策略，可按预置状态过滤
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        preset  query     string  false  "是否预置(true/false)"
// @Success      200     {object}  map[string]any
// @Failure      500     {object}  map[string]string
// @Router       /surveillance/sys-probe-policies [get]
func ListSysProbePolicies(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbePolicyTable(db)

	// 支持按 is_preset 过滤
	showPreset := r.URL.Query().Get("preset")

	query := `SELECT id, name, COALESCE(description,''), probe_type, COALESCE(script,''), COALESCE(os_type,'linux'), COALESCE(oids,'[]'), COALESCE(is_preset,false), created_at, updated_at FROM sys_probe_policies`
	args := []interface{}{}
	if showPreset == "true" {
		query += ` WHERE is_preset=true`
	} else if showPreset == "false" {
		query += ` WHERE is_preset=false`
	}
	query += ` ORDER BY is_preset DESC, created_at DESC`

	rows, err := db.Query(query, args...)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var policies []SysProbePolicy
	for rows.Next() {
		var p SysProbePolicy
		var oidsJSON string
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.ProbeType, &p.Script, &p.OsType, &oidsJSON, &p.IsPreset, &p.CreatedAt, &p.UpdatedAt); err != nil {
			log.Printf("[sys-probe] scan error: %v", err)
			continue
		}
		if oidsJSON != "" {
			json.Unmarshal([]byte(oidsJSON), &p.Oids)
		}
		policies = append(policies, p)
	}
	if policies == nil {
		policies = []SysProbePolicy{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"items": policies,
	})
}

// @Summary      获取预置策略列表
// @Description  获取所有预置系统探测策略
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/sys-probe-policies/presets [get]
func ListSysProbePresets(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbePolicyTable(db)

	rows, err := db.Query(`SELECT id, name, COALESCE(description,''), probe_type, COALESCE(script,''), COALESCE(os_type,'linux'), COALESCE(oids,'[]'), created_at, updated_at FROM sys_probe_policies WHERE is_preset=true ORDER BY os_type, name`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var presets []SysProbePolicy
	for rows.Next() {
		var p SysProbePolicy
		var oidsJSON string
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.ProbeType, &p.Script, &p.OsType, &oidsJSON, &p.CreatedAt, &p.UpdatedAt); err != nil {
			continue
		}
		if oidsJSON != "" {
			json.Unmarshal([]byte(oidsJSON), &p.Oids)
		}
		p.IsPreset = true
		presets = append(presets, p)
	}
	if presets == nil {
		presets = []SysProbePolicy{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"items": presets,
	})
}

// @Summary      创建系统探测策略
// @Description  创建一个新的系统探测策略
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "策略配置"
// @Success      201   {object}  SysProbePolicy
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-policies [post]
func CreateSysProbePolicy(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbePolicyTable(db)

	var body struct {
		Name        string    `json:"name"`
		Description string    `json:"description"`
		ProbeType   string    `json:"probe_type"`
		Script      string    `json:"script"`
		OsType      string    `json:"os_type"`
		Oids        []OidItem `json:"oids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		jsonError(w, "策略名称不能为空", 400)
		return
	}
	if body.ProbeType == "" {
		body.ProbeType = "ssh"
	}
	if body.OsType == "" {
		body.OsType = "linux"
	}

	oidsJSON := "[]"
	if body.Oids != nil {
		b, _ := json.Marshal(body.Oids)
		oidsJSON = string(b)
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	_, err = db.Exec(`INSERT INTO sys_probe_policies (id, name, description, probe_type, script, os_type, oids, is_preset, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		id, body.Name, body.Description, body.ProbeType, body.Script, body.OsType, oidsJSON, false, now, now)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(SysProbePolicy{
		ID:          id,
		Name:        body.Name,
		Description: body.Description,
		ProbeType:   body.ProbeType,
		Script:      body.Script,
		OsType:      body.OsType,
		Oids:        body.Oids,
		IsPreset:    false,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	})
}

// @Summary      更新系统探测策略
// @Description  更新指定的系统探测策略
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "策略 ID"
// @Param        body  body      object  true  "策略配置"
// @Success      200   {object}  SysProbePolicy
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-policies/{id} [put]
func UpdateSysProbePolicy(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbePolicyTable(db)

	var exists int
	db.QueryRow(`SELECT 1 FROM sys_probe_policies WHERE id=$1`, id).Scan(&exists)
	if exists == 0 {
		jsonError(w, "策略不存在", 404)
		return
	}

	var body struct {
		Name        string    `json:"name"`
		Description string    `json:"description"`
		ProbeType   string    `json:"probe_type"`
		Script      string    `json:"script"`
		OsType      string    `json:"os_type"`
		Oids        []OidItem `json:"oids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}

	var cur struct {
		Name, Description, ProbeType, Script, OsType, Oids string
	}
	db.QueryRow(`SELECT name, COALESCE(description,''), probe_type, COALESCE(script,''), COALESCE(os_type,'linux'), COALESCE(oids,'[]') FROM sys_probe_policies WHERE id=$1`, id).
		Scan(&cur.Name, &cur.Description, &cur.ProbeType, &cur.Script, &cur.OsType, &cur.Oids)

	if body.Name != "" {
		cur.Name = body.Name
	}
	if body.Description != "" {
		cur.Description = body.Description
	}
	if body.ProbeType != "" {
		cur.ProbeType = body.ProbeType
	}
	if body.Script != "" {
		cur.Script = body.Script
	}
	if body.OsType != "" {
		cur.OsType = body.OsType
	}
	if body.Oids != nil {
		b, _ := json.Marshal(body.Oids)
		cur.Oids = string(b)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err = db.Exec(`UPDATE sys_probe_policies SET name=$1, description=$2, probe_type=$3, script=$4, os_type=$5, oids=$6, updated_at=$7 WHERE id=$8`,
		cur.Name, cur.Description, cur.ProbeType, cur.Script, cur.OsType, cur.Oids, now, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	var p SysProbePolicy
	var oidsJSON string
	var isPreset bool
	db.QueryRow(`SELECT id, name, COALESCE(description,''), probe_type, COALESCE(script,''), COALESCE(os_type,'linux'), COALESCE(oids,'[]'), COALESCE(is_preset,false), created_at, updated_at FROM sys_probe_policies WHERE id=$1`, id).
		Scan(&p.ID, &p.Name, &p.Description, &p.ProbeType, &p.Script, &p.OsType, &oidsJSON, &p.IsPreset, &p.CreatedAt, &p.UpdatedAt)
	if oidsJSON != "" {
		json.Unmarshal([]byte(oidsJSON), &p.Oids)
	}
	_ = isPreset

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(p)
}

// @Summary      删除系统探测策略
// @Description  删除指定的系统探测策略
// @Tags         策略管理
// @Accept       json
// @Produce      json
// @Param        id    path      string  true  "策略 ID"
// @Success      200   {object}  map[string]any
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /surveillance/sys-probe-policies/{id} [delete]
func DeleteSysProbePolicy(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	initSysProbePolicyTable(db)

	result, err := db.Exec(`DELETE FROM sys_probe_policies WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		jsonError(w, "策略不存在", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}
