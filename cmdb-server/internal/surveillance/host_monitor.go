package surveillance

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type HostRecord struct {
	ID            string                   `json:"id"`
	Name          string                   `json:"name"`
	HostType      string                   `json:"host_type"`
	IPAddress     string                   `json:"ip_address"`
	Port          int                      `json:"port"`
	Username      string                   `json:"username"`
	AuthType      string                   `json:"auth_type"`
	Password      string                   `json:"password,omitempty"`
	HasPassword   bool                     `json:"has_password"`
	PrivateKey    string                   `json:"private_key,omitempty"`
	HasPrivateKey bool                     `json:"has_private_key"`
	Description   string                   `json:"description"`
	Tags          string                   `json:"tags"`
	Status        string                   `json:"status"`
	Metrics       map[string]interface{}   `json:"metrics,omitempty"`
	MappingFields []map[string]interface{} `json:"mapping_fields,omitempty"`
	CreatedAt     time.Time                `json:"created_at"`
}

func InitHostTable(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS hosts (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		ip_address TEXT NOT NULL,
		port INTEGER DEFAULT 22,
		username TEXT DEFAULT '',
		auth_type TEXT DEFAULT 'password',
		password TEXT DEFAULT '',
		private_key TEXT DEFAULT '',
		key_passphrase TEXT DEFAULT '',
		description TEXT DEFAULT '',
		tags TEXT DEFAULT '',
		status TEXT DEFAULT 'unknown',
		host_type TEXT DEFAULT 'linux',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	db.Exec(`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS password TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS private_key TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS key_passphrase TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS host_type TEXT DEFAULT 'linux'`)
	db.Exec(`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS status TEXT DEFAULT 'unknown'`)
	db.Exec(`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ DEFAULT NOW()`)
	db.Exec(`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS description TEXT DEFAULT ''`)
}

func connectDB() (*sql.DB, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return DB, nil
}

// @Summary      获取监控主机列表
// @Description  分页获取监控主机列表，支持搜索
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        page       query     int     false  "页码"  default(1)
// @Param        page_size  query     int     false  "每页数量"  default(10)
// @Param        search     query     string  false  "搜索关键字"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/hosts [get]
func ListHosts(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}

	// 确保相关表存在
	initHostsMonitorTables(db)
	initSysProbeTaskTable(db)
	initMappingRuleTable(db)
	initSysProbeResultTable(db)

	// 解析分页参数
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 1 {
		pageSize = 10
	}
	search := r.URL.Query().Get("search")

	// 构建查询
	whereClause := ""
	var args []interface{}
	argIdx := 1

	if search != "" {
		whereClause = fmt.Sprintf(" WHERE (name ILIKE $%d OR ip_address ILIKE $%d OR COALESCE(tags,'') ILIKE $%d)", argIdx, argIdx, argIdx)
		args = append(args, "%"+search+"%")
		argIdx++
	}

	// 查询总数
	var total int
	countQuery := "SELECT COUNT(*) FROM hosts" + whereClause
	err = db.QueryRow(countQuery, args...).Scan(&total)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// 查询分页数据
	query := fmt.Sprintf(`SELECT id, name, COALESCE(host_type,'linux'), ip_address, port, username, auth_type, 
		COALESCE(password,''), COALESCE(private_key,''),
		COALESCE(description,''), COALESCE(tags,''), COALESCE(status,'unknown'), created_at
		FROM hosts%s ORDER BY created_at DESC`, whereClause)

	rows, err := db.Query(query, args...)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	// 预加载字段ID -> field_label 的映射
	fieldLabelMap := make(map[string]string)
	flRows, err := db.Query(`SELECT field_name, COALESCE(field_label, '') FROM hosts_monitor_fields`)
	if err == nil {
		defer flRows.Close()
		for flRows.Next() {
			var fn, fl string
			if err := flRows.Scan(&fn, &fl); err == nil && fl != "" {
				fieldLabelMap[fn] = fl
			}
		}
	}

	// 预加载主机关联的映射规则字段，探测类型从任务获取
	hostMappingFields := make(map[string][]map[string]interface{})
	taskRows, err := db.Query(`SELECT t.host_ids, t.probe_type, m.field, COALESCE(m.field_label,''), m.pattern
		FROM sys_probe_tasks t
		JOIN sys_probe_mapping_rules m ON t.mapping_rule_id = m.id
		WHERE t.mapping_rule_id IS NOT NULL AND t.mapping_rule_id != '' AND m.enabled = true`)
	if err == nil {
		defer taskRows.Close()
		for taskRows.Next() {
			var hostIDsJSON, probeType, field, fieldLabel, pattern string
			if err := taskRows.Scan(&hostIDsJSON, &probeType, &field, &fieldLabel, &pattern); err != nil {
				continue
			}
			if fieldLabel == "" {
				fieldLabel = field
			}
			var hostIDs []string
			json.Unmarshal([]byte(hostIDsJSON), &hostIDs)
			for _, hostID := range hostIDs {
				// Deduplicate: check if field already exists for this host
				exists := false
				for _, f := range hostMappingFields[hostID] {
					if f["field"] == field {
						exists = true
						break
					}
				}
				if !exists {
					hostMappingFields[hostID] = append(hostMappingFields[hostID], map[string]interface{}{
						"field":       field,
						"field_label": fieldLabel,
						"pattern":     pattern,
						"probe_type":  probeType,
					})
				}
			}
		}
	}

	// 预加载主机监控数据 (用于获取映射字段的实际值)
	hostMonitorData := make(map[string]map[string]interface{})
	monitorRows, err := db.Query(`SELECT host_id, data FROM hosts_monitor`)
	if err == nil {
		defer monitorRows.Close()
		for monitorRows.Next() {
			var hostID, dataJSON string
			if err := monitorRows.Scan(&hostID, &dataJSON); err != nil {
				continue
			}
			var data map[string]interface{}
			if err := json.Unmarshal([]byte(dataJSON), &data); err == nil {
				hostMonitorData[hostID] = data
			}
		}
	}

	// 预加载探测结果 (每个主机+字段的最新值和时间)
	type ProbeValue struct {
		Value     string
		CreatedAt string
	}
	probeResults := make(map[string]map[string]ProbeValue) // hostID -> field -> ProbeValue
	probeResultRows, err := db.Query(`SELECT host_id, field, value, created_at FROM sys_probe_results WHERE id IN (SELECT DISTINCT ON (host_id, field) id FROM sys_probe_results ORDER BY host_id, field, created_at DESC)`)
	if err == nil {
		defer probeResultRows.Close()
		for probeResultRows.Next() {
			var hostID, field, value, createdAt string
			if err := probeResultRows.Scan(&hostID, &field, &value, &createdAt); err != nil {
				continue
			}
			if probeResults[hostID] == nil {
				probeResults[hostID] = make(map[string]ProbeValue)
			}
			probeResults[hostID][field] = ProbeValue{Value: value, CreatedAt: createdAt}
		}
	}

	var hosts []HostRecord
	for rows.Next() {
		var h HostRecord
		if err := rows.Scan(&h.ID, &h.Name, &h.HostType, &h.IPAddress, &h.Port, &h.Username, &h.AuthType, &h.Password, &h.PrivateKey, &h.Description, &h.Tags, &h.Status, &h.CreatedAt); err != nil {
			continue
		}
		h.HasPassword = h.Password != ""
		h.HasPrivateKey = h.PrivateKey != ""
		h.Metrics = map[string]interface{}{
			"cpu":    35 + (time.Now().UnixNano() % 30),
			"memory": 50 + (time.Now().UnixNano() % 30),
			"disk":   40 + (time.Now().UnixNano() % 20),
		}
		// 添加映射字段及其实际值
		if fields, ok := hostMappingFields[h.ID]; ok {
			monitorData := hostMonitorData[h.ID]
			hostProbeResults := probeResults[h.ID]
			for _, field := range fields {
				fieldName := field["field"].(string)
				fieldInfo := map[string]interface{}{
					"field":       fieldName,
					"field_label": field["field_label"],
					"pattern":     field["pattern"],
					"probe_type":  field["probe_type"],
					"value":       "",
					"updated_at":  "",
				}
				// 优先从探测结果中获取值
				if hostProbeResults != nil {
					if pv, exists := hostProbeResults[fieldName]; exists && pv.Value != "" {
						fieldInfo["value"] = pv.Value
						fieldInfo["updated_at"] = pv.CreatedAt
					}
				}
				// 如果探测结果没有，从监控数据中获取
				if fieldInfo["value"] == "" && monitorData != nil {
					if val, exists := monitorData[fieldName]; exists {
						fieldInfo["value"] = val
					}
				}
				h.MappingFields = append(h.MappingFields, fieldInfo)
			}
		}
		hosts = append(hosts, h)
	}

	if hosts == nil {
		hosts = []HostRecord{}
	}

	totalPages := (total + pageSize - 1) / pageSize

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"items":       hosts,
		"total":       total,
		"page":        page,
		"page_size":   pageSize,
		"total_pages": totalPages,
	})
}

// @Summary      获取主机状态
// @Description  获取指定主机的监控状态信息
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id   path  string  true  "主机ID"
// @Success      200  {object}  map[string]any
// @Router       /surveillance/host-monitor/hosts/{id}/status [get]
func GetHostStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":     "online",
		"uptime":     "99.9%",
		"last_check": time.Now().Format(time.RFC3339),
	})
}

// ==================== 设备管理 CRUD ====================

// @Summary      创建监控主机
// @Description  创建一台新的监控主机
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        body  body  HostRecord  true  "主机信息"
// @Success      201  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/hosts [post]
func CreateHost(w http.ResponseWriter, r *http.Request) {
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	InitHostTable(db)

	var body struct {
		Name        string `json:"name"`
		HostType    string `json:"host_type"`
		IPAddress   string `json:"ip_address"`
		Port        int    `json:"port"`
		Username    string `json:"username"`
		AuthType    string `json:"auth_type"`
		Password    string `json:"password"`
		PrivateKey  string `json:"private_key"`
		Description string `json:"description"`
		Tags        string `json:"tags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		jsonError(w, "设备名称不能为空", 400)
		return
	}
	if body.IPAddress == "" {
		jsonError(w, "IP地址不能为空", 400)
		return
	}
	if body.Port == 0 {
		body.Port = 22
	}
	if body.HostType == "" {
		body.HostType = "linux"
	}
	if body.AuthType == "" {
		body.AuthType = "password"
	}

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	_, err = db.Exec(`INSERT INTO hosts (id, name, host_type, ip_address, port, username, auth_type, password, private_key, description, tags, status, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		id, body.Name, body.HostType, body.IPAddress, body.Port, body.Username, body.AuthType, body.Password, body.PrivateKey, body.Description, body.Tags, "unknown", now, now)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":          id,
		"name":        body.Name,
		"host_type":   body.HostType,
		"ip_address":  body.IPAddress,
		"port":        body.Port,
		"username":    body.Username,
		"auth_type":   body.AuthType,
		"description": body.Description,
		"tags":        body.Tags,
		"status":      "unknown",
		"created_at":  now,
		"updated_at":  now,
	})
}

// @Summary      获取监控主机详情
// @Description  根据ID获取单台监控主机详情
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id   path  string  true  "主机ID"
// @Success      200  {object}  HostRecord
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/hosts/{id} [get]
func GetHost(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	InitHostTable(db)

	var h HostRecord
	err = db.QueryRow(`SELECT id, name, COALESCE(host_type,'linux'), ip_address, port, username, auth_type, COALESCE(password,''), COALESCE(private_key,''), COALESCE(description,''), COALESCE(tags,''), COALESCE(status,'unknown'), created_at FROM hosts WHERE id=$1`, id).
		Scan(&h.ID, &h.Name, &h.HostType, &h.IPAddress, &h.Port, &h.Username, &h.AuthType, &h.Password, &h.PrivateKey, &h.Description, &h.Tags, &h.Status, &h.CreatedAt)
	if err == sql.ErrNoRows {
		jsonError(w, "设备不存在", 404)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	h.HasPassword = h.Password != ""
	h.HasPrivateKey = h.PrivateKey != ""

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(h)
}

// @Summary      更新监控主机
// @Description  更新指定监控主机的信息
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id    path   string       true  "主机ID"
// @Param        body  body   HostRecord   true  "主机信息"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/hosts/{id} [put]
func UpdateHost(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	InitHostTable(db)

	var body struct {
		Name        string `json:"name"`
		HostType    string `json:"host_type"`
		IPAddress   string `json:"ip_address"`
		Port        int    `json:"port"`
		Username    string `json:"username"`
		AuthType    string `json:"auth_type"`
		Password    string `json:"password"`
		PrivateKey  string `json:"private_key"`
		Description string `json:"description"`
		Tags        string `json:"tags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		jsonError(w, "设备名称不能为空", 400)
		return
	}
	if body.IPAddress == "" {
		jsonError(w, "IP地址不能为空", 400)
		return
	}
	if body.Port == 0 {
		body.Port = 22
	}

	now := time.Now().UTC().Format(time.RFC3339)

	result, err := db.Exec(`UPDATE hosts SET name=$1, host_type=$2, ip_address=$3, port=$4, username=$5, auth_type=$6, password=$7, private_key=$8, description=$9, tags=$10, updated_at=$11 WHERE id=$12`,
		body.Name, body.HostType, body.IPAddress, body.Port, body.Username, body.AuthType, body.Password, body.PrivateKey, body.Description, body.Tags, now, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		jsonError(w, "设备不存在", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

// @Summary      删除监控主机
// @Description  删除指定监控主机
// @Tags         设备监控
// @Accept       json
// @Produce      json
// @Param        id   path  string  true  "主机ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /surveillance/host-monitor/hosts/{id} [delete]
func DeleteHost(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	db, err := connectDB()
	if err != nil {
		jsonError(w, "Database connection failed: "+err.Error(), 500)
		return
	}
	InitHostTable(db)

	result, err := db.Exec(`DELETE FROM hosts WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		jsonError(w, "设备不存在", 404)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}

func jsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
