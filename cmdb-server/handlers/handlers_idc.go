package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

const (
	tableDatacenters     = "idc_datacenters"
	tableRacks           = "idc_racks"
	tableMachines        = "idc_physical_machines"
	tableCustomFieldDefs = "idc_custom_field_defs"
	tableSettings        = "idc_settings"
	tableColumnLabels    = "idc_column_labels"
)

func InitIDCTables() error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}

	tables := []string{
		`CREATE TABLE IF NOT EXISTS ` + tableDatacenters + ` (
			id SERIAL PRIMARY KEY,
			name VARCHAR(255) NOT NULL UNIQUE,
			room_number VARCHAR(100) DEFAULT '',
			address TEXT DEFAULT '',
			remark TEXT DEFAULT '',
			duty_phone VARCHAR(100) DEFAULT '',
			region VARCHAR(100) DEFAULT '',
			building VARCHAR(100) DEFAULT '',
			custom_fields JSONB DEFAULT '{}'::jsonb,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS ` + tableRacks + ` (
			id SERIAL PRIMARY KEY,
			name VARCHAR(255) NOT NULL UNIQUE,
			status VARCHAR(50) DEFAULT '启用',
			rack_u_count INTEGER DEFAULT 42,
			remark TEXT DEFAULT '',
			rack_number VARCHAR(100) DEFAULT '',
			available_u INTEGER DEFAULT 42,
			rack_type VARCHAR(100) DEFAULT '普通柜',
			idc_name VARCHAR(255) NOT NULL DEFAULT '',
			custom_fields JSONB DEFAULT '{}'::jsonb,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS ` + tableMachines + ` (
			id SERIAL PRIMARY KEY,
			name VARCHAR(255) NOT NULL DEFAULT '',
			server_type VARCHAR(100) DEFAULT '',
			region VARCHAR(100) DEFAULT '',
			environment VARCHAR(100) DEFAULT '',
			status VARCHAR(50) DEFAULT '',
			management_ip VARCHAR(100) DEFAULT '',
			out_of_band_ip VARCHAR(100) DEFAULT '',
			brand VARCHAR(100) DEFAULT '',
			server_model VARCHAR(255) DEFAULT '',
			os_version VARCHAR(255) DEFAULT '',
			serial_number VARCHAR(255) DEFAULT '',
			asset_number VARCHAR(255) DEFAULT '',
			warranty_start VARCHAR(100) DEFAULT '',
			warranty_end VARCHAR(100) DEFAULT '',
			start_u_position VARCHAR(50) DEFAULT '',
			occupied_u_count VARCHAR(50) DEFAULT '',
			rack_name VARCHAR(255) DEFAULT '',
			cpu_name VARCHAR(255) DEFAULT '',
			cpu_model VARCHAR(255) DEFAULT '',
			cpu_frequency VARCHAR(100) DEFAULT '',
			physical_cores VARCHAR(50) DEFAULT '',
			logical_cores VARCHAR(50) DEFAULT '',
			memory_size_gb VARCHAR(50) DEFAULT '',
			agent_id TEXT DEFAULT '',
			device_category VARCHAR(100) DEFAULT '',
			specification VARCHAR(255) DEFAULT '',
			responsible_person VARCHAR(100) DEFAULT '',
			supplier VARCHAR(255) DEFAULT '',
			source VARCHAR(100) DEFAULT '',
			custom_fields JSONB DEFAULT '{}'::jsonb,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(serial_number, asset_number)
		)`,
		`CREATE TABLE IF NOT EXISTS ` + tableCustomFieldDefs + ` (
			id SERIAL PRIMARY KEY,
			entity_type VARCHAR(50) NOT NULL,
			field_key VARCHAR(100) NOT NULL,
			field_label VARCHAR(255) NOT NULL DEFAULT '',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(entity_type, field_key)
		)`,
		`CREATE TABLE IF NOT EXISTS ` + tableColumnLabels + ` (
			id SERIAL PRIMARY KEY,
			entity_type VARCHAR(50) NOT NULL,
			original_label VARCHAR(255) NOT NULL,
			custom_label VARCHAR(255) NOT NULL DEFAULT '',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(entity_type, original_label)
		)`,
		`CREATE TABLE IF NOT EXISTS ` + tableSettings + ` (
			key VARCHAR(100) PRIMARY KEY,
			value JSONB NOT NULL DEFAULT '{}'::jsonb,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
	}

	for _, ddl := range tables {
		if _, err := DB.Exec(ddl); err != nil {
			return fmt.Errorf("create table: %w", err)
		}
	}

	migrations := []string{
		fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS custom_fields JSONB DEFAULT '{}'::jsonb`, tableDatacenters),
		fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS custom_fields JSONB DEFAULT '{}'::jsonb`, tableRacks),
		fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS custom_fields JSONB DEFAULT '{}'::jsonb`, tableMachines),
		fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS agent_id TEXT DEFAULT ''`, tableMachines),
		fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS field_update_times JSONB DEFAULT '{}'::jsonb`, tableMachines),
		fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS device_category VARCHAR(100) DEFAULT ''`, tableMachines),
		fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS specification VARCHAR(255) DEFAULT ''`, tableMachines),
		fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS responsible_person VARCHAR(100) DEFAULT ''`, tableMachines),
		fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS supplier VARCHAR(255) DEFAULT ''`, tableMachines),
		fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS source VARCHAR(100) DEFAULT ''`, tableMachines),
		fmt.Sprintf(`DO $$ BEGIN IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'idc_physical_machines_name_key') THEN ALTER TABLE %s DROP CONSTRAINT idc_physical_machines_name_key; END IF; END $$`, tableMachines),
		fmt.Sprintf(`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'idc_physical_machines_serial_number_asset_number_key') THEN ALTER TABLE %s ADD CONSTRAINT idc_physical_machines_serial_number_asset_number_key UNIQUE (serial_number, asset_number); END IF; END $$`, tableMachines),
	}
	for _, m := range migrations {
		if _, err := DB.Exec(m); err != nil {
			return fmt.Errorf("migration: %w", err)
		}
	}

	log.Println("IDC tables initialized")
	return nil
}

func getSetting(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["key"]
	var value []byte
	err := DB.QueryRow(`SELECT value FROM `+tableSettings+` WHERE key=$1`, key).Scan(&value)
	if err == sql.ErrNoRows {
		JsonOK(w, map[string]any{"key": key, "value": nil})
		return
	}
	if err != nil {
		JsonError(w, fmt.Sprintf("query setting: %v", err), http.StatusInternalServerError)
		return
	}
	var parsed any
	_ = json.Unmarshal(value, &parsed)
	JsonOK(w, map[string]any{"key": key, "value": parsed})
}

func putSetting(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["key"]
	var body struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}
	if len(body.Value) == 0 {
		body.Value = json.RawMessage("null")
	}
	_, err := DB.Exec(
		fmt.Sprintf(`INSERT INTO %s (key, value, updated_at) VALUES ($1, $2, CURRENT_TIMESTAMP)
			ON CONFLICT (key) DO UPDATE SET value = $2, updated_at = CURRENT_TIMESTAMP`, tableSettings),
		key, []byte(body.Value),
	)
	if err != nil {
		JsonError(w, fmt.Sprintf("upsert setting: %v", err), http.StatusInternalServerError)
		return
	}
	JsonOK(w, map[string]string{"status": "ok"})
}

func RegisterIDCRoutes(r *mux.Router) {
	s := r.PathPrefix("/graph/idc").Subrouter()

	// Datacenters
	s.HandleFunc("/datacenters", WithPermission(listDatacenters, "idc:read")).Methods("GET", "OPTIONS")
	s.HandleFunc("/datacenters", WithPermission(createDatacenter, "idc:create")).Methods("POST", "OPTIONS")
	s.HandleFunc("/datacenters/{id}", WithPermission(updateDatacenter, "idc:update")).Methods("PUT", "OPTIONS")
	s.HandleFunc("/datacenters/{id}", WithPermission(deleteDatacenter, "idc:delete")).Methods("DELETE", "OPTIONS")

	// Racks
	s.HandleFunc("/racks", WithPermission(listRacks, "idc:read")).Methods("GET", "OPTIONS")
	s.HandleFunc("/racks", WithPermission(createRack, "idc:create")).Methods("POST", "OPTIONS")
	s.HandleFunc("/racks/{id}", WithPermission(updateRack, "idc:update")).Methods("PUT", "OPTIONS")
	s.HandleFunc("/racks/{id}", WithPermission(deleteRack, "idc:delete")).Methods("DELETE", "OPTIONS")

	// Physical machines
	s.HandleFunc("/machines", WithPermission(listMachines, "idc:read")).Methods("GET", "OPTIONS")
	s.HandleFunc("/machines", WithPermission(createMachine, "idc:create")).Methods("POST", "OPTIONS")
	s.HandleFunc("/machines/{id}", WithPermission(updateMachine, "idc:update")).Methods("PUT", "OPTIONS")
	s.HandleFunc("/machines/{id}", WithPermission(deleteMachine, "idc:delete")).Methods("DELETE", "OPTIONS")

	// Custom field definitions
	s.HandleFunc("/custom-field-defs", WithPermission(listCustomFieldDefs, "idc:read")).Methods("GET", "OPTIONS")
	s.HandleFunc("/custom-field-defs", WithPermission(createCustomFieldDef, "idc:update")).Methods("POST", "OPTIONS")
	s.HandleFunc("/custom-field-defs/{id}", WithPermission(updateCustomFieldDef, "idc:update")).Methods("PUT", "OPTIONS")
	s.HandleFunc("/custom-field-defs/{id}", WithPermission(deleteCustomFieldDef, "idc:update")).Methods("DELETE", "OPTIONS")

	// Column labels (header rename overrides)
	s.HandleFunc("/column-labels", WithPermission(listColumnLabels, "idc:read")).Methods("GET", "OPTIONS")
	s.HandleFunc("/column-labels", WithPermission(updateColumnLabel, "idc:update")).Methods("PUT", "OPTIONS")
	s.HandleFunc("/column-labels/batch", WithPermission(batchUpdateColumnLabels, "idc:update")).Methods("PUT", "OPTIONS")

	// Generic key-value settings (persisted across browsers/devices)
	s.HandleFunc("/settings/{key}", WithPermission(getSetting, "idc:read")).Methods("GET", "OPTIONS")
	s.HandleFunc("/settings/{key}", WithPermission(putSetting, "idc:update")).Methods("PUT", "OPTIONS")

	// Import
	s.HandleFunc("/import", WithPermission(handleImport, "idc:create")).Methods("POST", "OPTIONS")

	// Stats
	s.HandleFunc("/stats", WithPermission(getIDCStats, "idc:read")).Methods("GET", "OPTIONS")
}

func getIDCStats(w http.ResponseWriter, r *http.Request) {
	var dcCount, rackCount, machCount int

	if err := DB.QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM %s", tableDatacenters)).Scan(&dcCount); err != nil {
		JsonError(w, fmt.Sprintf("查询数据中心统计失败: %v", err), 500)
		return
	}
	if err := DB.QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM %s", tableRacks)).Scan(&rackCount); err != nil {
		JsonError(w, fmt.Sprintf("查询机架统计失败: %v", err), 500)
		return
	}
	if err := DB.QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM %s", tableMachines)).Scan(&machCount); err != nil {
		JsonError(w, fmt.Sprintf("查询机器统计失败: %v", err), 500)
		return
	}

	JsonOK(w, map[string]int{
		"datacenters": dcCount,
		"racks":       rackCount,
		"machines":    machCount,
	})
}

func scanRows(rows *sql.Rows) ([]map[string]any, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	var results []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range cols {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			switch v := vals[i].(type) {
			case []byte:
				s := string(v)
				trimmed := strings.TrimLeft(s, " \t\r\n")
				if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
					var parsed any
					if err := json.Unmarshal([]byte(s), &parsed); err == nil {
						row[col] = parsed
					} else {
						row[col] = s
					}
				} else {
					row[col] = s
				}
			case time.Time:
				row[col] = v.Format("2006-01-02 15:04:05")
			default:
				row[col] = v
			}
		}
		results = append(results, row)
	}
	return results, rows.Err()
}

func idcQueryRows(table string, w http.ResponseWriter, r *http.Request) {
	keyword := r.URL.Query().Get("keyword")
	var rows *sql.Rows
	var err error

	q := fmt.Sprintf("SELECT * FROM %s", table)
	if keyword != "" {
		q += fmt.Sprintf(" WHERE name ILIKE '%%%s%%'", strings.ReplaceAll(keyword, "'", "''"))
	}
	q += " ORDER BY id ASC"

	rows, err = DB.Query(q)
	if err != nil {
		JsonError(w, fmt.Sprintf("query %s: %v", table, err), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	items, err := scanRows(rows)
	if err != nil {
		JsonError(w, fmt.Sprintf("scan %s: %v", table, err), http.StatusInternalServerError)
		return
	}

	JsonOK(w, map[string]any{"items": items, "total": len(items)})
}

// ─── Datacenters ──────────────────────────────────────────────────────────────

func listDatacenters(w http.ResponseWriter, r *http.Request) {
	idcQueryRows(tableDatacenters, w, r)
}

func createDatacenter(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(toStr(body["name"]))
	if name == "" {
		JsonError(w, "name is required", http.StatusBadRequest)
		return
	}

	customFields := toJSONB(body["custom_fields"])

	_, err := DB.Exec(
		fmt.Sprintf(`INSERT INTO %s (name, room_number, address, remark, duty_phone, region, building, custom_fields) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, tableDatacenters),
		name, toStr(body["room_number"]), toStr(body["address"]), toStr(body["remark"]),
		toStr(body["duty_phone"]), toStr(body["region"]), toStr(body["building"]), customFields,
	)
	if err != nil {
		idcSaveFailed(w, "create datacenter", err,
			fmt.Sprintf("已存在同名的数据中心「%s」，请更换名称", name))
		return
	}

	JsonOK(w, map[string]string{"status": "ok"})
}

func updateDatacenter(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}

	customFields := toJSONB(body["custom_fields"])

	q := fmt.Sprintf(`UPDATE %s SET name=$1, room_number=$2, address=$3, remark=$4, duty_phone=$5, region=$6, building=$7, custom_fields=$8, updated_at=CURRENT_TIMESTAMP WHERE id=$9`, tableDatacenters)
	_, err := DB.Exec(q, toStr(body["name"]), toStr(body["room_number"]), toStr(body["address"]),
		toStr(body["remark"]), toStr(body["duty_phone"]), toStr(body["region"]), toStr(body["building"]),
		customFields, id)
	if err != nil {
		idcSaveFailed(w, "update datacenter", err,
			fmt.Sprintf("已存在同名的数据中心「%s」，请更换名称", strings.TrimSpace(toStr(body["name"]))))
		return
	}

	JsonOK(w, map[string]string{"status": "ok"})
}

func deleteDatacenter(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := DB.Exec(fmt.Sprintf("DELETE FROM %s WHERE id=$1", tableDatacenters), id)
	if err != nil {
		JsonError(w, fmt.Sprintf("delete: %v", err), http.StatusInternalServerError)
		return
	}
	JsonOK(w, map[string]string{"status": "ok"})
}

// ─── Racks ─────────────────────────────────────────────────────────────────────

func listRacks(w http.ResponseWriter, r *http.Request) {
	idcQueryRows(tableRacks, w, r)
}

func createRack(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(toStr(body["name"]))
	if name == "" {
		JsonError(w, "name is required", http.StatusBadRequest)
		return
	}

	customFields := toJSONB(body["custom_fields"])

	_, err := DB.Exec(
		fmt.Sprintf(`INSERT INTO %s (name, status, rack_u_count, remark, rack_number, available_u, rack_type, idc_name, custom_fields) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, tableRacks),
		name, toStr(body["status"]), toInt(body["rack_u_count"], 42), toStr(body["remark"]),
		toStr(body["rack_number"]), toInt(body["available_u"], 42), toStr(body["rack_type"]), toStr(body["idc_name"]),
		customFields,
	)
	if err != nil {
		idcSaveFailed(w, "create rack", err,
			fmt.Sprintf("已存在同名的机柜「%s」，请更换名称（机柜名称全站唯一，不同机房之间也不能重名）", name))
		return
	}

	JsonOK(w, map[string]string{"status": "ok"})
}

func updateRack(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}

	customFields := toJSONB(body["custom_fields"])

	q := fmt.Sprintf(`UPDATE %s SET name=$1, status=$2, rack_u_count=$3, remark=$4, rack_number=$5, available_u=$6, rack_type=$7, idc_name=$8, custom_fields=$9, updated_at=CURRENT_TIMESTAMP WHERE id=$10`, tableRacks)
	_, err := DB.Exec(q, toStr(body["name"]), toStr(body["status"]), toInt(body["rack_u_count"], 42),
		toStr(body["remark"]), toStr(body["rack_number"]), toInt(body["available_u"], 42),
		toStr(body["rack_type"]), toStr(body["idc_name"]), customFields, id)
	if err != nil {
		idcSaveFailed(w, "update rack", err,
			fmt.Sprintf("已存在同名的机柜「%s」，请更换名称（机柜名称全站唯一，不同机房之间也不能重名）", strings.TrimSpace(toStr(body["name"]))))
		return
	}

	JsonOK(w, map[string]string{"status": "ok"})
}

func deleteRack(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := DB.Exec(fmt.Sprintf("DELETE FROM %s WHERE id=$1", tableRacks), id)
	if err != nil {
		JsonError(w, fmt.Sprintf("delete: %v", err), http.StatusInternalServerError)
		return
	}
	JsonOK(w, map[string]string{"status": "ok"})
}

// ─── Physical Machines ─────────────────────────────────────────────────────────

func listMachines(w http.ResponseWriter, r *http.Request) {
	idcQueryRows(tableMachines, w, r)
}

func createMachine(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(toStr(body["name"]))
	if name == "" {
		JsonError(w, "name is required", http.StatusBadRequest)
		return
	}

	customFields := toJSONB(body["custom_fields"])

	q := fmt.Sprintf(`INSERT INTO %s (
		name, server_type, region, environment, status, management_ip, out_of_band_ip,
		brand, server_model, os_version, serial_number, asset_number,
		warranty_start, warranty_end, start_u_position, occupied_u_count, rack_name,
		cpu_name, cpu_model, cpu_frequency, physical_cores, logical_cores, memory_size_gb,
		device_category, specification, responsible_person, supplier, source,
		custom_fields, agent_id
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30)
	ON CONFLICT (serial_number, asset_number) WHERE serial_number != '' AND asset_number != '' DO UPDATE SET
		name=EXCLUDED.name, server_type=EXCLUDED.server_type, region=EXCLUDED.region,
		environment=EXCLUDED.environment, status=EXCLUDED.status, management_ip=EXCLUDED.management_ip,
		out_of_band_ip=EXCLUDED.out_of_band_ip, brand=EXCLUDED.brand, server_model=EXCLUDED.server_model,
		os_version=EXCLUDED.os_version,
		warranty_start=EXCLUDED.warranty_start, warranty_end=EXCLUDED.warranty_end,
		start_u_position=EXCLUDED.start_u_position, occupied_u_count=EXCLUDED.occupied_u_count,
		rack_name=EXCLUDED.rack_name, cpu_name=EXCLUDED.cpu_name, cpu_model=EXCLUDED.cpu_model,
		cpu_frequency=EXCLUDED.cpu_frequency, physical_cores=EXCLUDED.physical_cores,
		logical_cores=EXCLUDED.logical_cores, memory_size_gb=EXCLUDED.memory_size_gb,
		device_category=EXCLUDED.device_category, specification=EXCLUDED.specification,
		responsible_person=EXCLUDED.responsible_person, supplier=EXCLUDED.supplier,
		source=EXCLUDED.source, custom_fields=EXCLUDED.custom_fields, agent_id=EXCLUDED.agent_id,
		updated_at=CURRENT_TIMESTAMP`, tableMachines)

	_, err := DB.Exec(q,
		name, toStr(body["server_type"]), toStr(body["region"]), toStr(body["environment"]),
		toStr(body["status"]), toStr(body["management_ip"]), toStr(body["out_of_band_ip"]),
		toStr(body["brand"]), toStr(body["server_model"]),
		toStr(body["os_version"]), toStr(body["serial_number"]), toStr(body["asset_number"]),
		toStr(body["warranty_start"]), toStr(body["warranty_end"]), toStr(body["start_u_position"]),
		toStr(body["occupied_u_count"]), toStr(body["rack_name"]),
		toStr(body["cpu_name"]), toStr(body["cpu_model"]), toStr(body["cpu_frequency"]),
		toStr(body["physical_cores"]), toStr(body["logical_cores"]), toStr(body["memory_size_gb"]),
		toStr(body["device_category"]), toStr(body["specification"]), toStr(body["responsible_person"]),
		toStr(body["supplier"]), toStr(body["source"]),
		customFields, toStr(body["agent_id"]),
	)
	if err != nil {
		idcSaveFailed(w, "create machine", err, machineDupMsg(body))
		return
	}

	JsonOK(w, map[string]string{"status": "ok"})
}

func updateMachine(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}

	customFields := toJSONB(body["custom_fields"])

	q := fmt.Sprintf(`UPDATE %s SET
		name=$1, server_type=$2, region=$3, environment=$4, status=$5, management_ip=$6,
		out_of_band_ip=$7, brand=$8, server_model=$9, os_version=$10,
		serial_number=$11, asset_number=$12, warranty_start=$13, warranty_end=$14,
		start_u_position=$15, occupied_u_count=$16, rack_name=$17,
		cpu_name=$18, cpu_model=$19, cpu_frequency=$20, physical_cores=$21, logical_cores=$22,
		memory_size_gb=$23, device_category=$24, specification=$25, responsible_person=$26,
		supplier=$27, source=$28,
		custom_fields=$29, agent_id=$30, updated_at=CURRENT_TIMESTAMP WHERE id=$31`, tableMachines)

	_, err := DB.Exec(q,
		toStr(body["name"]), toStr(body["server_type"]), toStr(body["region"]),
		toStr(body["environment"]), toStr(body["status"]), toStr(body["management_ip"]),
		toStr(body["out_of_band_ip"]), toStr(body["brand"]), toStr(body["server_model"]),
		toStr(body["os_version"]), toStr(body["serial_number"]),
		toStr(body["asset_number"]), toStr(body["warranty_start"]), toStr(body["warranty_end"]),
		toStr(body["start_u_position"]), toStr(body["occupied_u_count"]), toStr(body["rack_name"]),
		toStr(body["cpu_name"]), toStr(body["cpu_model"]), toStr(body["cpu_frequency"]),
		toStr(body["physical_cores"]), toStr(body["logical_cores"]), toStr(body["memory_size_gb"]),
		toStr(body["device_category"]), toStr(body["specification"]), toStr(body["responsible_person"]),
		toStr(body["supplier"]), toStr(body["source"]),
		customFields, toStr(body["agent_id"]), id,
	)
	if err != nil {
		idcSaveFailed(w, "update machine", err, machineDupMsg(body))
		return
	}

	// Update per-field timestamps
	fieldList := []string{"name", "server_type", "region", "environment", "status",
		"management_ip", "out_of_band_ip", "brand", "server_model",
		"os_version", "serial_number", "asset_number", "warranty_start", "warranty_end",
		"start_u_position", "occupied_u_count", "rack_name",
		"cpu_name", "cpu_model", "cpu_frequency", "physical_cores", "logical_cores",
		"memory_size_gb", "device_category", "specification", "responsible_person",
		"supplier", "source", "agent_id"}
	var pairs []string
	for _, f := range fieldList {
		if _, ok := body[f]; ok {
			pairs = append(pairs, fmt.Sprintf("'%s', CURRENT_TIMESTAMP", f))
		}
	}
	if cf, ok := body["custom_fields"].(map[string]any); ok {
		for k := range cf {
			pairs = append(pairs, fmt.Sprintf("'%s', CURRENT_TIMESTAMP", k))
		}
	}
	if len(pairs) > 0 {
		ftq := fmt.Sprintf("UPDATE %s SET field_update_times = COALESCE(field_update_times, '{}'::jsonb) || jsonb_build_object(%s) WHERE id=$1", tableMachines, strings.Join(pairs, ", "))
		DB.Exec(ftq, id)
	}

	JsonOK(w, map[string]string{"status": "ok"})
}

func deleteMachine(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := DB.Exec(fmt.Sprintf("DELETE FROM %s WHERE id=$1", tableMachines), id)
	if err != nil {
		JsonError(w, fmt.Sprintf("delete: %v", err), http.StatusInternalServerError)
		return
	}
	JsonOK(w, map[string]string{"status": "ok"})
}

// ─── Custom Field Definitions ─────────────────────────────────────────────────

func listCustomFieldDefs(w http.ResponseWriter, r *http.Request) {
	entityType := r.URL.Query().Get("type")
	if entityType == "" {
		JsonError(w, "type query param is required", http.StatusBadRequest)
		return
	}

	rows, err := DB.Query(
		fmt.Sprintf(`SELECT id, entity_type, field_key, field_label FROM %s WHERE entity_type=$1 ORDER BY id ASC`, tableCustomFieldDefs),
		entityType,
	)
	if err != nil {
		JsonError(w, fmt.Sprintf("query: %v", err), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var items []map[string]any
	for rows.Next() {
		var id int
		var entityType, fieldKey, fieldLabel string
		if err := rows.Scan(&id, &entityType, &fieldKey, &fieldLabel); err != nil {
			continue
		}
		items = append(items, map[string]any{
			"id":          id,
			"entity_type": entityType,
			"field_key":   fieldKey,
			"field_label": fieldLabel,
		})
	}

	JsonOK(w, map[string]any{"items": items})
}

func createCustomFieldDef(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}

	entityType := strings.TrimSpace(toStr(body["type"]))
	fieldLabel := strings.TrimSpace(toStr(body["field_label"]))
	if entityType == "" || fieldLabel == "" {
		JsonError(w, "type and field_label are required", http.StatusBadRequest)
		return
	}

	fieldKey := strings.TrimSpace(toStr(body["field_key"]))
	if fieldKey == "" {
		fieldKey = fmt.Sprintf("custom_%d", time.Now().UnixMilli())
	}

	_, err := DB.Exec(
		fmt.Sprintf(`INSERT INTO %s (entity_type, field_key, field_label) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, tableCustomFieldDefs),
		entityType, fieldKey, fieldLabel,
	)
	if err != nil {
		idcSaveFailed(w, "create custom field def", err,
			fmt.Sprintf("字段标识「%s」已存在，请更换", fieldKey))
		return
	}

	JsonOK(w, map[string]string{"status": "ok", "field_key": fieldKey})
}

func deleteCustomFieldDef(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := DB.Exec(fmt.Sprintf("DELETE FROM %s WHERE id=$1", tableCustomFieldDefs), id)
	if err != nil {
		JsonError(w, fmt.Sprintf("delete: %v", err), http.StatusInternalServerError)
		return
	}
	JsonOK(w, map[string]string{"status": "ok"})
}

func updateCustomFieldDef(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		FieldLabel string `json:"field_label"`
		FieldKey   string `json:"field_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}
	if body.FieldLabel == "" && body.FieldKey == "" {
		JsonError(w, "field_label or field_key is required", http.StatusBadRequest)
		return
	}
	var setClauses []string
	var args []any
	idx := 1
	if body.FieldLabel != "" {
		setClauses = append(setClauses, fmt.Sprintf("field_label=$%d", idx))
		args = append(args, body.FieldLabel)
		idx++
	}
	if body.FieldKey != "" {
		setClauses = append(setClauses, fmt.Sprintf("field_key=$%d", idx))
		args = append(args, body.FieldKey)
		idx++
	}
	args = append(args, id)
	q := fmt.Sprintf("UPDATE %s SET %s WHERE id=$%d", tableCustomFieldDefs, strings.Join(setClauses, ", "), idx)
	_, err := DB.Exec(q, args...)
	if err != nil {
		idcSaveFailed(w, "update custom field def", err,
			fmt.Sprintf("字段标识「%s」已存在，请更换", body.FieldKey))
		return
	}
	JsonOK(w, map[string]string{"status": "ok"})
}

// ─── Column Labels ──────────────────────────────────────────────────────────────

func listColumnLabels(w http.ResponseWriter, r *http.Request) {
	entityType := r.URL.Query().Get("type")
	if entityType == "" {
		JsonError(w, "type query param is required", http.StatusBadRequest)
		return
	}

	rows, err := DB.Query(
		fmt.Sprintf(`SELECT id, entity_type, original_label, custom_label FROM %s WHERE entity_type=$1 ORDER BY id ASC`, tableColumnLabels),
		entityType,
	)
	if err != nil {
		JsonError(w, fmt.Sprintf("query: %v", err), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	items := []map[string]any{}
	for rows.Next() {
		var id int
		var et, originalLabel, customLabel string
		if err := rows.Scan(&id, &et, &originalLabel, &customLabel); err != nil {
			continue
		}
		items = append(items, map[string]any{
			"id":             id,
			"entity_type":    et,
			"original_label": originalLabel,
			"custom_label":   customLabel,
		})
	}

	JsonOK(w, map[string]any{"items": items})
}

func updateColumnLabel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		EntityType    string `json:"entity_type"`
		OriginalLabel string `json:"original_label"`
		CustomLabel   string `json:"custom_label"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}
	if body.EntityType == "" || body.OriginalLabel == "" {
		JsonError(w, "entity_type and original_label are required", http.StatusBadRequest)
		return
	}

	if body.CustomLabel == "" || body.CustomLabel == body.OriginalLabel {
		// Remove the override (restore original)
		_, _ = DB.Exec(
			fmt.Sprintf(`DELETE FROM %s WHERE entity_type=$1 AND original_label=$2`, tableColumnLabels),
			body.EntityType, body.OriginalLabel,
		)
	} else {
		// Upsert the override
		_, err := DB.Exec(
			fmt.Sprintf(`INSERT INTO %s (entity_type, original_label, custom_label)
				VALUES ($1, $2, $3)
				ON CONFLICT (entity_type, original_label)
				DO UPDATE SET custom_label=$3`, tableColumnLabels),
			body.EntityType, body.OriginalLabel, body.CustomLabel,
		)
		if err != nil {
			JsonError(w, fmt.Sprintf("upsert: %v", err), http.StatusInternalServerError)
			return
		}
	}
	JsonOK(w, map[string]string{"status": "ok"})
}

func batchUpdateColumnLabels(w http.ResponseWriter, r *http.Request) {
	var body struct {
		EntityType string            `json:"entity_type"`
		Labels     map[string]string `json:"labels"` // original_label -> custom_label
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid json", http.StatusBadRequest)
		return
	}
	if body.EntityType == "" {
		JsonError(w, "entity_type is required", http.StatusBadRequest)
		return
	}

	tx, err := DB.Begin()
	if err != nil {
		JsonError(w, "begin tx: "+err.Error(), 500)
		return
	}
	defer tx.Rollback()

	for original, custom := range body.Labels {
		if custom == "" || custom == original {
			_, _ = tx.Exec(
				fmt.Sprintf(`DELETE FROM %s WHERE entity_type=$1 AND original_label=$2`, tableColumnLabels),
				body.EntityType, original,
			)
		} else {
			_, err := tx.Exec(
				fmt.Sprintf(`INSERT INTO %s (entity_type, original_label, custom_label)
					VALUES ($1, $2, $3)
					ON CONFLICT (entity_type, original_label)
					DO UPDATE SET custom_label=$3`, tableColumnLabels),
				body.EntityType, original, custom,
			)
			if err != nil {
				JsonError(w, fmt.Sprintf("upsert: %v", err), http.StatusInternalServerError)
				return
			}
		}
	}

	if err := tx.Commit(); err != nil {
		JsonError(w, "commit: "+err.Error(), 500)
		return
	}
	JsonOK(w, map[string]string{"status": "ok"})
}

// ─── Import ────────────────────────────────────────────────────────────────────

type importPayload struct {
	Datacenters []map[string]any `json:"datacenters"`
	Racks       []map[string]any `json:"racks"`
	Machines    []map[string]any `json:"machines"`
}

func handleImport(w http.ResponseWriter, r *http.Request) {
	var payload importPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		JsonError(w, "invalid json: "+err.Error(), http.StatusBadRequest)
		return
	}

	tx, err := DB.Begin()
	if err != nil {
		JsonError(w, "begin tx: "+err.Error(), 500)
		return
	}
	defer tx.Rollback()

	results := map[string]int{"datacenters": 0, "racks": 0, "machines": 0}
	var failCount int

	dcStmt := fmt.Sprintf(`INSERT INTO %s (name, room_number, address, remark, duty_phone, region, building, custom_fields)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (name) DO UPDATE SET
		room_number=EXCLUDED.room_number, address=EXCLUDED.address, remark=EXCLUDED.remark,
		duty_phone=EXCLUDED.duty_phone, region=EXCLUDED.region, building=EXCLUDED.building,
		custom_fields=EXCLUDED.custom_fields, updated_at=CURRENT_TIMESTAMP`, tableDatacenters)
	for i, dc := range payload.Datacenters {
		name := strings.TrimSpace(toStr(dc["name"]))
		if name == "" {
			failCount++
			continue
		}
		sp := fmt.Sprintf("dc_%d", i)
		tx.Exec("SAVEPOINT " + sp)
		if _, err := tx.Exec(dcStmt, name, toStr(dc["room_number"]), toStr(dc["address"]),
			toStr(dc["remark"]), toStr(dc["duty_phone"]), toStr(dc["region"]),
			toStr(dc["building"]), toJSONB(dc["custom_fields"])); err != nil {
			tx.Exec("ROLLBACK TO SAVEPOINT " + sp)
			log.Printf("import datacenter %s: %v", name, err)
			failCount++
			continue
		}
		tx.Exec("RELEASE SAVEPOINT " + sp)
		results["datacenters"]++
	}

	rackStmt := fmt.Sprintf(`INSERT INTO %s (name, status, rack_u_count, remark, rack_number, available_u, rack_type, idc_name, custom_fields)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (name) DO UPDATE SET
		status=EXCLUDED.status, rack_u_count=EXCLUDED.rack_u_count, remark=EXCLUDED.remark,
		rack_number=EXCLUDED.rack_number, available_u=EXCLUDED.available_u,
		rack_type=EXCLUDED.rack_type, idc_name=EXCLUDED.idc_name,
		custom_fields=EXCLUDED.custom_fields, updated_at=CURRENT_TIMESTAMP`, tableRacks)
	defaultIdcName := ""
	if len(payload.Datacenters) > 0 {
		defaultIdcName = strings.TrimSpace(toStr(payload.Datacenters[0]["room_number"]))
	}
	for i, rack := range payload.Racks {
		name := strings.TrimSpace(toStr(rack["name"]))
		if name == "" {
			failCount++
			continue
		}
		rackIdc := strings.TrimSpace(toStr(rack["idc_name"]))
		if rackIdc == "" {
			rackIdc = defaultIdcName
		}
		sp := fmt.Sprintf("rack_%d", i)
		tx.Exec("SAVEPOINT " + sp)
		if _, err := tx.Exec(rackStmt, name, toStr(rack["status"]), toInt(rack["rack_u_count"], 42),
			toStr(rack["remark"]), toStr(rack["rack_number"]), toInt(rack["available_u"], 42),
			toStr(rack["rack_type"]), rackIdc, toJSONB(rack["custom_fields"])); err != nil {
			tx.Exec("ROLLBACK TO SAVEPOINT " + sp)
			log.Printf("import rack %s: %v", name, err)
			failCount++
			continue
		}
		tx.Exec("RELEASE SAVEPOINT " + sp)
		results["racks"]++
	}

	machStmt := fmt.Sprintf(`INSERT INTO %s (
		name, server_type, region, environment, status, management_ip, out_of_band_ip,
		brand, server_model, os_version, serial_number, asset_number,
		warranty_start, warranty_end, start_u_position, occupied_u_count, rack_name,
		cpu_name, cpu_model, cpu_frequency, physical_cores, logical_cores, memory_size_gb,
		device_category, specification, responsible_person, supplier, source,
		custom_fields
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29)
	ON CONFLICT (serial_number, asset_number) WHERE serial_number != '' AND asset_number != '' DO UPDATE SET
		name=EXCLUDED.name,
		server_type=EXCLUDED.server_type, region=EXCLUDED.region, environment=EXCLUDED.environment,
		status=EXCLUDED.status, management_ip=EXCLUDED.management_ip, out_of_band_ip=EXCLUDED.out_of_band_ip,
		brand=EXCLUDED.brand, server_model=EXCLUDED.server_model,
		os_version=EXCLUDED.os_version, rack_name=EXCLUDED.rack_name, cpu_name=EXCLUDED.cpu_name,
		cpu_model=EXCLUDED.cpu_model, cpu_frequency=EXCLUDED.cpu_frequency,
		physical_cores=EXCLUDED.physical_cores, logical_cores=EXCLUDED.logical_cores,
		memory_size_gb=EXCLUDED.memory_size_gb, device_category=EXCLUDED.device_category,
		specification=EXCLUDED.specification, responsible_person=EXCLUDED.responsible_person,
		supplier=EXCLUDED.supplier, source=EXCLUDED.source,
		warranty_start=EXCLUDED.warranty_start, warranty_end=EXCLUDED.warranty_end,
		start_u_position=EXCLUDED.start_u_position, occupied_u_count=EXCLUDED.occupied_u_count,
		custom_fields=EXCLUDED.custom_fields,
		updated_at=CURRENT_TIMESTAMP`, tableMachines)
	for i, m := range payload.Machines {
		name := strings.TrimSpace(toStr(m["name"]))
		if name == "" {
			failCount++
			continue
		}
		sp := fmt.Sprintf("mach_%d", i)
		tx.Exec("SAVEPOINT " + sp)
		if _, err := tx.Exec(machStmt,
			name, toStr(m["server_type"]), toStr(m["region"]), toStr(m["environment"]),
			toStr(m["status"]), toStr(m["management_ip"]), toStr(m["out_of_band_ip"]),
			toStr(m["brand"]), toStr(m["server_model"]),
			toStr(m["os_version"]), toStr(m["serial_number"]), toStr(m["asset_number"]),
			toStr(m["warranty_start"]), toStr(m["warranty_end"]), toStr(m["start_u_position"]),
			toStr(m["occupied_u_count"]), toStr(m["rack_name"]),
			toStr(m["cpu_name"]), toStr(m["cpu_model"]), toStr(m["cpu_frequency"]),
			toStr(m["physical_cores"]), toStr(m["logical_cores"]), toStr(m["memory_size_gb"]),
			toStr(m["device_category"]), toStr(m["specification"]), toStr(m["responsible_person"]),
			toStr(m["supplier"]), toStr(m["source"]),
			toJSONB(m["custom_fields"])); err != nil {
			tx.Exec("ROLLBACK TO SAVEPOINT " + sp)
			log.Printf("import machine %s: %v", name, err)
			failCount++
			continue
		}
		tx.Exec("RELEASE SAVEPOINT " + sp)
		results["machines"]++
	}

	if err := tx.Commit(); err != nil {
		JsonError(w, "commit tx: "+err.Error(), 500)
		return
	}
	log.Printf("import done: datacenters=%d racks=%d machines=%d fails=%d",
		results["datacenters"], results["racks"], results["machines"], failCount)
	JsonOK(w, results)
}

// ─── Helpers ───────────────────────────────────────────────────────────────────

// idcSaveFailed 统一处理新增/更新的落库失败：
//   - 唯一键冲突（名称重复等）→ 409 + dupMsg，前端只看到中文提示
//   - 其他错误 → 500 + 通用提示
//
// 原始的 pq 报错（duplicate key value violates unique constraint "xxx" (23505)）
// 只写日志，不再透传到界面上。
func idcSaveFailed(w http.ResponseWriter, action string, err error, dupMsg string) {
	if err == nil {
		return
	}
	log.Printf("idc %s failed: %v", action, err)
	if strings.Contains(err.Error(), "duplicate key value violates unique constraint") {
		JsonError(w, dupMsg, http.StatusConflict)
		return
	}
	JsonError(w, "保存失败，请稍后重试", http.StatusInternalServerError)
}

// machineDupMsg 组装设备唯一键（序列号 + 资产编号）冲突的提示文案
func machineDupMsg(body map[string]any) string {
	sn := strings.TrimSpace(toStr(body["serial_number"]))
	an := strings.TrimSpace(toStr(body["asset_number"]))
	if sn == "" && an == "" {
		return "已存在序列号与资产编号都为空的设备记录，请补充后再保存"
	}
	return fmt.Sprintf("已存在序列号「%s」+ 资产编号「%s」相同的设备，请核对后再保存", sn, an)
}

func toInt(v any, def int) int {
	if v == nil {
		return def
	}
	switch val := v.(type) {
	case float64:
		return int(val)
	case int:
		return val
	case string:
		n, err := strconv.Atoi(val)
		if err != nil {
			return def
		}
		return n
	default:
		return def
	}
}

func toJSONB(v any) any {
	if v == nil {
		return "{}"
	}
	switch val := v.(type) {
	case map[string]any:
		b, err := json.Marshal(val)
		if err != nil {
			return "{}"
		}
		return string(b)
	default:
		return "{}"
	}
}
