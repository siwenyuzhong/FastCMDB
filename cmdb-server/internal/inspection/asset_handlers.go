package inspection

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"cmdb-server/handlers"
	"cmdb-server/internal/agentnet"
	"cmdb-server/internal/execfg"
)

var cmdbBase string

// SetCMDBBase 注入 CMDB 自调地址（编排/资产发现/脚本代理都用它）。
// 传空时回退 handlers.SelfAPIBase()：端口由 local_config.yaml SERVER.port 驱动，不再写死 127.0.0.1:5003。
func SetCMDBBase(base string) {
	if b := strings.TrimRight(base, "/"); b != "" {
		cmdbBase = b
		return
	}
	cmdbBase = handlers.SelfAPIBase()
}

func acquireCMDBToken() (string, error) {
	payload := map[string]string{"username": "system", "password": "system"}
	body, _ := json.Marshal(payload)
	resp, err := http.Post(strings.TrimRight(cmdbBase, "/")+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("login request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("login failed: status %d", resp.StatusCode)
	}
	var result struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("parse login response: %w", err)
	}
	if result.Token == "" {
		return "", fmt.Errorf("empty token in login response")
	}
	return "Bearer " + result.Token, nil
}

// @Summary      获取资产发现策略列表
// @Description  分页获取资产发现策略列表
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        page      query  int  false  "页码"
// @Param        per_page  query  int  false  "每页数量"
// @Param        q         query  string  false  "搜索关键词"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection/asset-finds [get]
func listAssetFinds(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if perPage < 1 {
		perPage = 20
	}
	// 单页上限 1000；确实要全量的调用方传 all=1 放行（前端看板与策略下拉使用）
	if perPage > 1000 {
		if v := r.URL.Query().Get("all"); v == "1" || v == "true" {
			if perPage > 100000 {
				perPage = 100000
			}
		} else {
			perPage = 1000
		}
	}

	var total int
	db.QueryRow(`SELECT COUNT(*) FROM asserts_find`).Scan(&total)
	totalPages := int(math.Ceil(float64(total) / float64(perPage)))
	if totalPages < 1 {
		totalPages = 1
	}
	offset := (page - 1) * perPage

	q := r.URL.Query().Get("q")
	var rows *sql.Rows
	var err error
	if q != "" {
		rows, err = db.Query(`SELECT id, name, COALESCE(tags,''), data_source_type, data_source_config, model_config_type, model_config, schedule, status, created_by, created_at, updated_at, enabled, COALESCE(next_run_at,''), COALESCE(shard_id,0) FROM asserts_find WHERE name ILIKE '%' || $1 || '%' ORDER BY created_at DESC LIMIT $2 OFFSET $3`, q, perPage, offset)
	} else {
		rows, err = db.Query(`SELECT id, name, COALESCE(tags,''), data_source_type, data_source_config, model_config_type, model_config, schedule, status, created_by, created_at, updated_at, enabled, COALESCE(next_run_at,''), COALESCE(shard_id,0) FROM asserts_find ORDER BY created_at DESC LIMIT $1 OFFSET $2`, perPage, offset)
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []AssetFind
	for rows.Next() {
		var a AssetFind
		var ca, ua time.Time
		if err := rows.Scan(&a.ID, &a.Name, &a.Tags, &a.DataSourceType, &a.DataSourceConfig, &a.ModelConfigType, &a.ModelConfig, &a.Schedule, &a.Status, &a.CreatedBy, &ca, &ua, &a.Enabled, &a.NextRunAt, &a.ShardID); err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		a.CreatedAt = ca.Format("2006-01-02 15:04:05")
		a.UpdatedAt = ua.Format("2006-01-02 15:04:05")
		items = append(items, a)
	}

	jsonResult(w, map[string]interface{}{
		"items": items,
		"total": total,
		"pages": totalPages,
		"page":  page,
	})
}

// @Summary      创建资产发现策略
// @Description  创建一条新的资产发现策略
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        body  body  AssetFind  true  "资产发现策略"
// @Success      200  {object}  AssetFind
// @Failure      500  {object}  map[string]string
// @Router       /inspection/asset-finds [post]
func createAssetFind(w http.ResponseWriter, r *http.Request) {
	var a AssetFind
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		jsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if a.Name == "" {
		jsonError(w, "name required", 400)
		return
	}
	if a.DataSourceType == "" {
		a.DataSourceType = "api"
	}
	if a.DataSourceConfig == "" {
		a.DataSourceConfig = "{}"
	}
	if a.ModelConfigType == "" {
		a.ModelConfigType = "json"
	}
	if a.ModelConfig == "" {
		a.ModelConfig = "{}"
	}

	a.ID = uuid.New().String()
	a.Status = "idle"
	a.ShardID = clampShard(a.ShardID)

	now := time.Now()
	if !a.Enabled {
		a.Enabled = true
	}
	nextRunAt := ""
	if a.Enabled && a.Schedule != "" {
		if nxt := ComputeNextRun(a.Schedule); nxt != nil {
			nextRunAt = nxt.Format("2006-01-02 15:04:05")
		}
	}
	_, err := db.Exec(
		`INSERT INTO asserts_find (id, name, tags, data_source_type, data_source_config, model_config_type, model_config, schedule, status, created_by, created_at, updated_at, enabled, next_run_at, shard_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		a.ID, a.Name, a.Tags, a.DataSourceType, a.DataSourceConfig, a.ModelConfigType, a.ModelConfig, a.Schedule, a.Status, a.CreatedBy, now, now, a.Enabled, nextRunAt, a.ShardID,
	)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// Create models at save time for json config type
	if a.ModelConfigType == "json" {
		var mc struct {
			Schema []map[string]any `json:"schema"`
		}
		if err := json.Unmarshal([]byte(a.ModelConfig), &mc); err == nil && len(mc.Schema) > 0 {
			for _, modelDef := range mc.Schema {
				if err := ensureModelFromSchema(modelDef, a.CreatedBy); err != nil {
					jsonError(w, fmt.Sprintf("模型创建失败: %v", err), 500)
					return
				}
			}
		}
	}

	a.CreatedAt = now.Format("2006-01-02 15:04:05")
	a.UpdatedAt = now.Format("2006-01-02 15:04:05")
	a.NextRunAt = nextRunAt
	jsonResult(w, a)

	if a.Enabled && a.Schedule != "" {
		if nxt := ComputeNextRun(a.Schedule); nxt != nil {
			safeGo("asset-discovery-redis-sync", func() { syncToCMDBRedis("asset-discovery", a.ID, nxt.Unix(), a.ShardID) })
		}
	}
}

// @Summary      获取资产发现策略详情
// @Description  根据ID获取资产发现策略详情
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "策略ID"
// @Success      200  {object}  AssetFind
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/asset-finds/{id} [get]
func getAssetFind(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var a AssetFind
	var ca, ua time.Time
	err := db.QueryRow(`SELECT id, name, COALESCE(tags,''), data_source_type, data_source_config, model_config_type, model_config, schedule, status, created_by, created_at, updated_at, enabled, COALESCE(shard_id,0) FROM asserts_find WHERE id = $1`, id).
		Scan(&a.ID, &a.Name, &a.Tags, &a.DataSourceType, &a.DataSourceConfig, &a.ModelConfigType, &a.ModelConfig, &a.Schedule, &a.Status, &a.CreatedBy, &ca, &ua, &a.Enabled, &a.ShardID)
	if err == sql.ErrNoRows {
		jsonError(w, "not found", 404)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	a.CreatedAt = ca.Format("2006-01-02 15:04:05")
	a.UpdatedAt = ua.Format("2006-01-02 15:04:05")
	jsonResult(w, a)
}

// @Summary      更新资产发现策略
// @Description  更新一条资产发现策略
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "策略ID"
// @Param        body  body  AssetFind  true  "资产发现策略"
// @Success      200  {object}  AssetFind
// @Failure      500  {object}  map[string]string
// @Router       /inspection/asset-finds/{id} [put]
func updateAssetFind(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var a AssetFind
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		jsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if a.Name == "" {
		jsonError(w, "name required", 400)
		return
	}
	if a.DataSourceType == "" {
		a.DataSourceType = "api"
	}
	if a.DataSourceConfig == "" {
		a.DataSourceConfig = "{}"
	}
	if a.ModelConfigType == "" {
		a.ModelConfigType = "json"
	}
	if a.ModelConfig == "" {
		a.ModelConfig = "{}"
	}

	a.ShardID = clampShard(a.ShardID)
	nextRunAt := ""
	if a.Enabled && a.Schedule != "" {
		if nxt := ComputeNextRun(a.Schedule); nxt != nil {
			nextRunAt = nxt.Format("2006-01-02 15:04:05")
		}
	}
	_, err := db.Exec(
		`UPDATE asserts_find SET name=$1, tags=$2, data_source_type=$3, data_source_config=$4, model_config_type=$5, model_config=$6, schedule=$7, enabled=$8, next_run_at=$9, shard_id=$10, updated_at=NOW() WHERE id=$11`,
		a.Name, a.Tags, a.DataSourceType, a.DataSourceConfig, a.ModelConfigType, a.ModelConfig, a.Schedule, a.Enabled, nextRunAt, a.ShardID, id,
	)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	// Create models at save time for json config type
	if a.ModelConfigType == "json" {
		var mc struct {
			Schema []map[string]any `json:"schema"`
		}
		if err := json.Unmarshal([]byte(a.ModelConfig), &mc); err == nil && len(mc.Schema) > 0 {
			for _, modelDef := range mc.Schema {
				if err := ensureModelFromSchema(modelDef, a.CreatedBy); err != nil {
					jsonError(w, fmt.Sprintf("模型创建失败: %v", err), 500)
					return
				}
			}
		}
	}

	var ca, ua time.Time
	err = db.QueryRow(`SELECT id, name, COALESCE(tags,''), data_source_type, data_source_config, model_config_type, model_config, schedule, status, created_by, created_at, updated_at, enabled, COALESCE(next_run_at,''), COALESCE(shard_id,0) FROM asserts_find WHERE id = $1`, id).
		Scan(&a.ID, &a.Name, &a.Tags, &a.DataSourceType, &a.DataSourceConfig, &a.ModelConfigType, &a.ModelConfig, &a.Schedule, &a.Status, &a.CreatedBy, &ca, &ua, &a.Enabled, &a.NextRunAt, &a.ShardID)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	a.CreatedAt = ca.Format("2006-01-02 15:04:05")
	a.UpdatedAt = ua.Format("2006-01-02 15:04:05")
	jsonResult(w, a)

	if a.Enabled && a.Schedule != "" {
		if nxt := ComputeNextRun(a.Schedule); nxt != nil {
			safeGo("asset-discovery-redis-sync", func() { syncToCMDBRedis("asset-discovery", id, nxt.Unix(), a.ShardID) })
		}
	} else {
		safeGo("asset-discovery-redis-sync", func() { removeFromCMDBRedis("asset-discovery", id, a.ShardID) })
	}
}

// @Summary      删除资产发现策略
// @Description  根据ID删除资产发现策略
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "策略ID"
// @Success      200  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/asset-finds/{id} [delete]
func deleteAssetFind(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var shardID int
	db.QueryRow(`SELECT COALESCE(shard_id,0) FROM asserts_find WHERE id = $1`, id).Scan(&shardID)
	_, err := db.Exec(`DELETE FROM asserts_find WHERE id = $1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]string{"message": "deleted"})
	safeGo("asset-discovery-redis-sync", func() { removeFromCMDBRedis("asset-discovery", id, shardID) })
}

// @Summary      执行资产发现策略
// @Description  立即触发执行一条资产发现策略
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "策略ID"
// @Success      200  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/asset-finds/{id}/run [post]
func runAssetFind(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	lockKey := "asset_find_" + id
	locked, err := tryLock(lockKey)
	if err != nil {
		jsonError(w, "获取锁失败: "+err.Error(), 500)
		return
	}
	if !locked {
		jsonError(w, "asset find is being executed by another instance", 409)
		return
	}
	defer unlock(lockKey)

	var a AssetFind
	var ca, ua time.Time
	err = db.QueryRow(`SELECT id, name, COALESCE(tags,''), data_source_type, data_source_config, model_config_type, model_config, schedule, status, created_by, created_at, updated_at, enabled, COALESCE(next_run_at,'') FROM asserts_find WHERE id = $1`, id).
		Scan(&a.ID, &a.Name, &a.Tags, &a.DataSourceType, &a.DataSourceConfig, &a.ModelConfigType, &a.ModelConfig, &a.Schedule, &a.Status, &a.CreatedBy, &ca, &ua, &a.Enabled, &a.NextRunAt)
	if err == sql.ErrNoRows {
		jsonError(w, "not found", 404)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	authToken := ""
	if token := r.Header.Get("Authorization"); token != "" {
		authToken = token
	}

	runID := uuid.New().String()
	startedAt := time.Now()
	recordID := uuid.New().String()

	db.Exec(`UPDATE asserts_find SET status='running', updated_at=NOW() WHERE id=$1`, id)
	db.Exec(`INSERT INTO asset_discovery_records (id, asset_find_id, asset_find_name, run_id, status, model_config, source_type, started_at) VALUES ($1,$2,$3,$4,'running',$5,'manual',$6)`,
		recordID, a.ID, a.Name, runID, a.ModelConfig, startedAt)

	jsonResult(w, map[string]string{"message": "started", "asset_find_id": id})

	safeGo("asset-discovery-manual-run", func() {
		var output, errorMsg string
		overallStatus := "success"
		var steps []StepResult
		var hostResults []remoteHostResult

		var dsConfig struct {
			ScriptID        string            `json:"script_id"`
			ParamVals       map[string]string `json:"param_values"`
			DiscoveryMethod string            `json:"discovery_method"`
			HostIDs         []string          `json:"host_ids"`
			AgentIDs        []string          `json:"agent_ids"`
		}
		json.Unmarshal([]byte(a.DataSourceConfig), &dsConfig)

		// 1. Model creation/confirmation
		modelStepStatus := "success"
		modelStepMsg := "模型已存在，无需创建"
		if a.ModelConfigType == "json" {
			var mc struct {
				Schema []map[string]any `json:"schema"`
			}
			created := 0
			if err := json.Unmarshal([]byte(a.ModelConfig), &mc); err == nil && len(mc.Schema) > 0 {
				for _, modelDef := range mc.Schema {
					if err := ensureModelFromSchema(modelDef, a.CreatedBy); err != nil {
						modelStepMsg = fmt.Sprintf("模型 [%s] 创建失败: %v", toStr(modelDef["model_id"]), err)
						modelStepStatus = "failed"
						overallStatus = "failed"
					} else {
						created++
					}
				}
			}
			if modelStepStatus == "success" {
				modelStepMsg = fmt.Sprintf("成功确认/创建 %d 个模型", created)
			}
		} else if a.ModelConfigType == "existing" {
			modelStepMsg = "使用已有模型，跳过模型创建"
		}
		steps = append(steps, StepResult{Step: 1, Name: "模型创建/确认", Status: modelStepStatus, Message: modelStepMsg})

		// 2. Execute bound script
		scriptStepStatus := "success"
		scriptStepMsg := ""
		if dsConfig.ScriptID != "" {
			var scriptType, scriptContent string
			err := db.QueryRow(`SELECT type, content FROM scripts WHERE id = $1`, dsConfig.ScriptID).Scan(&scriptType, &scriptContent)
			if err != nil {
				scriptStepMsg = fmt.Sprintf("获取脚本失败: %v", err)
				scriptStepStatus = "failed"
				overallStatus = "failed"
			} else if dsConfig.DiscoveryMethod == "agent" && len(dsConfig.AgentIDs) > 0 {
				paramVals := resolveAssetParams(context.Background(), dsConfig.ScriptID, dsConfig.ParamVals)
				scriptStepMsg, scriptStepStatus, hostResults, output = executeOnAgents(authToken, cmdbBase, scriptType, scriptContent, dsConfig.AgentIDs, paramVals)
				if scriptStepStatus == "failed" {
					overallStatus = "failed"
				}
			} else if dsConfig.DiscoveryMethod == "remote" && len(dsConfig.HostIDs) > 0 {
				flaskBase := getFlaskBase()
				paramVals := resolveAssetParams(context.Background(), dsConfig.ScriptID, dsConfig.ParamVals)
				result, err := executeScriptRemotely(flaskBase, authToken, scriptType, scriptContent, dsConfig.HostIDs, paramVals)
				if err != nil {
					scriptStepMsg = fmt.Sprintf("远程执行失败: %v", err)
					scriptStepStatus = "failed"
					overallStatus = "failed"
				} else if result == nil {
					scriptStepMsg = "远程执行返回空结果"
					scriptStepStatus = "failed"
					overallStatus = "failed"
				} else {
					hostResults = result.HostResults
					output = combineHostOutputs(hostResults)
					var completedCount int
					for _, hr := range hostResults {
						if hr.Status == "completed" {
							completedCount++
						}
					}
					if completedCount == len(hostResults) {
						scriptStepMsg = buildRemoteStepMsg("远程执行全部成功 (%d 台主机)", hostResults, len(hostResults))
					} else if completedCount > 0 {
						scriptStepMsg = buildRemoteStepMsg("远程执行部分成功: %d/%d 台主机成功", hostResults, completedCount, len(hostResults))
						overallStatus = "failed"
						if scriptStepStatus == "success" {
							scriptStepStatus = "failed"
						}
					} else {
						scriptStepMsg = buildRemoteStepMsg("远程执行全部失败 (%d 台主机)", hostResults, len(hostResults))
						scriptStepStatus = "failed"
						overallStatus = "failed"
					}
				}
			} else {
				paramVals := resolveAssetParams(context.Background(), dsConfig.ScriptID, dsConfig.ParamVals)
				stdout, stderr, returnCode := executeScriptContent(scriptType, scriptContent, execfg.AssetDiscovery(), paramVals)
				output = stdout
				if returnCode != 0 {
					msg := fmt.Sprintf("返回码: %d", returnCode)
					if stderr != "" {
						msg += " | " + stderr
					}
					scriptStepMsg = msg
					scriptStepStatus = "failed"
					overallStatus = "failed"
				} else {
					lines := strings.Count(stdout, "\n") + 1
					if stdout == "" {
						lines = 0
					}
					scriptStepMsg = fmt.Sprintf("执行成功，输出 %d 行", lines)
				}
			}
		} else {
			scriptStepMsg = "未绑定脚本，跳过"
		}
		if overallStatus == "failed" && scriptStepStatus == "success" {
			scriptStepMsg = "前置步骤失败，跳过脚本执行"
		}
		steps = append(steps, StepResult{Step: 2, Name: "脚本执行", Status: scriptStepStatus, Message: scriptStepMsg})

		// 3. Push data to model instances
		dataStepStatus := "skipped"
		dataStepMsg := ""
		if output != "" {
			if len(hostResults) > 0 {
				var details []string
				for _, hr := range hostResults {
					hostLabel := hr.HostName
					if hr.HostIP != "" {
						hostLabel += "(" + hr.HostIP + ")"
					}
					if hr.Status != "completed" || hr.Output == "" {
						details = append(details, hostLabel+": 跳过入库(脚本未成功)")
						continue
					}
					if err := pushScriptOutputToModels(a.ModelConfigType, a.ModelConfig, handlers.RedactPasswordPlaintexts(hr.Output), authToken); err != nil {
						details = append(details, fmt.Sprintf("%s: 入库失败-%v", hostLabel, err))
						dataStepStatus = "failed"
						overallStatus = "failed"
					} else {
						details = append(details, hostLabel+": 入库成功")
						if dataStepStatus == "skipped" {
							dataStepStatus = "success"
						}
					}
				}
				dataStepMsg = strings.Join(details, "; ")
			} else {
				if err := pushScriptOutputToModels(a.ModelConfigType, a.ModelConfig, handlers.RedactPasswordPlaintexts(output), authToken); err != nil {
					dataStepMsg = fmt.Sprintf("数据入库失败: %v", err)
					dataStepStatus = "failed"
					overallStatus = "failed"
				} else {
					dataStepMsg = "数据批量入库成功"
					dataStepStatus = "success"
				}
			}
		} else {
			dataStepMsg = "脚本无输出，跳过数据入库"
		}
		steps = append(steps, StepResult{Step: 3, Name: "数据入库", Status: dataStepStatus, Message: dataStepMsg})

		// Build errorMsg from failed steps for backward compat
		for _, s := range steps {
			if s.Status == "failed" {
				if errorMsg != "" {
					errorMsg += "; "
				}
				errorMsg += s.Name + ": " + s.Message
			}
		}

		stepsJSON, _ := json.Marshal(steps)

		finishedAt := time.Now()
		durationMs := int(finishedAt.Sub(startedAt).Milliseconds())

		db.Exec(`UPDATE asserts_find SET status=$1, updated_at=NOW() WHERE id=$2`, overallStatus, a.ID)
		db.Exec(`UPDATE asset_discovery_records SET status=$1, script_output=$2, error_msg=$3, finished_at=$4, duration_ms=$5, steps_result=$6 WHERE id=$7`,
			overallStatus, handlers.RedactPasswordPlaintexts(output), handlers.RedactPasswordPlaintexts(errorMsg), finishedAt, durationMs, handlers.RedactPasswordPlaintexts(string(stepsJSON)), recordID)
	})
}

// @Summary      获取脚本列表
// @Description  代理转发获取脚本服务列表
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection/scripts [get]
func listScriptsProxy(w http.ResponseWriter, r *http.Request) {
	flaskBase := getFlaskBase()
	token := r.Header.Get("Authorization")

	req, err := http.NewRequest("GET", flaskBase+"/scripts", nil)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		jsonError(w, "cannot reach script service: "+err.Error(), 502)
		return
	}
	defer resp.Body.Close()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

// @Summary      自动识别字段
// @Description  根据脚本调试输出自动识别模型字段
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        body  body  map[string]any  true  "识别请求"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection/asset-finds/auto-recognize [post]
func autoRecognizeFields(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ScriptID   string `json:"script_id"`
		ScriptName string `json:"script_name"`
		ScriptDesc string `json:"script_description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if req.ScriptID == "" {
		jsonError(w, "script_id required", 400)
		return
	}

	token := r.Header.Get("Authorization")

	// 1. Query CMDB for latest successful debug history
	cmdbURL := fmt.Sprintf("%s/api/debug-tasks/history?script_id=%s&page=1&page_size=20", strings.TrimRight(cmdbBase, "/"), req.ScriptID)
	cmdbReq, _ := http.NewRequest("GET", cmdbURL, nil)
	if token != "" {
		cmdbReq.Header.Set("Authorization", token)
	}
	cmdbResp, err := http.DefaultClient.Do(cmdbReq)
	if err != nil {
		jsonError(w, "cannot query debug history: "+err.Error(), 502)
		return
	}
	defer cmdbResp.Body.Close()

	var historyResp struct {
		Items []struct {
			Status     string `json:"status"`
			Output     string `json:"output"`
			Error      string `json:"error"`
			ReturnCode *int   `json:"return_code"`
		} `json:"items"`
	}
	if err := json.NewDecoder(cmdbResp.Body).Decode(&historyResp); err != nil {
		jsonError(w, "invalid debug history response: "+err.Error(), 502)
		return
	}

	// Find latest completed task with return_code 0
	var rawOutput string
	for _, item := range historyResp.Items {
		if item.Status == "completed" && item.ReturnCode != nil && *item.ReturnCode == 0 && item.Output != "" {
			rawOutput = item.Output
			break
		}
	}
	if rawOutput == "" {
		jsonError(w, "未找到该脚本的成功调试记录，请先执行一次调试", 400)
		return
	}

	// 2. Parse output as JSON array (handle both JSON and Python repr), take first dict
	records := tryParseJSONList(rawOutput)
	if len(records) == 0 {
		jsonError(w, "调试输出格式无法解析，请确认脚本输出为列表格式", 400)
		return
	}
	firstRecord := records[0]

	// Extract field keys with sample values
	type fieldItem struct {
		Index int    `json:"index"`
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	var fields []fieldItem
	i := 0
	for k, v := range firstRecord {
		sv := fmt.Sprintf("%v", v)
		if len(sv) > 200 {
			sv = sv[:200]
		}
		fields = append(fields, fieldItem{Index: i, Name: k, Value: sv})
		i++
	}

	fieldsJSON, _ := json.Marshal(fields)

	// 3. Call LLM to analyze each field's type. LLM returns only type info by index.
	systemPrompt := `你是一个数据建模专家。根据用户提供的字段列表，分析每个字段的类型信息。

类型映射规则:
- "字符型" → "string"
- "日期" → "date"
- "json" → "json"
- "select" → "enum"
- "数字型" → "number"
- "布尔型" → "boolean"
- "array" → "array"
- "table" → "struct"

分析每个字段后，返回一个JSON数组，每个元素对应一个字段，格式如下:
{
  "index": 字段序号,
  "type": "推断的类型",
  "label": "中文标签",
  "unique": False,
  "description": "字段说明",
  "enum_options": ["选项1", "选项2"]
}

注意:
- index必须与原数据中的index一致
- label用中文
- 只有明显是唯一标识的字段(如id, uuid, sn,uniqueId,InstanceId等)才设置unique为true
- enum类型才需要enum_options
- 返回纯JSON数组，不要添加任何说明文字或markdown标记`

	userContent := fmt.Sprintf(`脚本名称: %s
脚本描述: %s

字段列表:
%s

请分析每个字段的类型并返回JSON数组。`, req.ScriptName, req.ScriptDesc, string(fieldsJSON))

	llmResult, err := callLLM(systemPrompt, userContent)
	if err != nil {
		jsonError(w, "AI 分析失败: "+err.Error(), 500)
		return
	}

	// Clean up the result
	llmResult = strings.TrimSpace(llmResult)
	llmResult = strings.TrimPrefix(llmResult, "```json")
	llmResult = strings.TrimPrefix(llmResult, "```")
	llmResult = strings.TrimSuffix(llmResult, "```")
	llmResult = strings.TrimSpace(llmResult)

	// Parse LLM result as array of type info
	var typeInfos []struct {
		Index    int      `json:"index"`
		Type     string   `json:"type"`
		Label    string   `json:"label"`
		Unique   bool     `json:"unique"`
		Desc     string   `json:"description"`
		EnumOpts []string `json:"enum_options"`
	}
	if err := json.Unmarshal([]byte(llmResult), &typeInfos); err != nil {
		jsonError(w, "AI返回的JSON格式无效: "+err.Error(), 500)
		return
	}

	// Build a lookup map by index
	typeInfoByIndex := make(map[int]struct {
		Type     string
		Label    string
		Unique   bool
		Desc     string
		EnumOpts []string
	})
	for _, ti := range typeInfos {
		typeInfoByIndex[ti.Index] = struct {
			Type     string
			Label    string
			Unique   bool
			Desc     string
			EnumOpts []string
		}{Type: ti.Type, Label: ti.Label, Unique: ti.Unique, Desc: ti.Desc, EnumOpts: ti.EnumOpts}
	}

	// Build final schema using original field names
	type schemaField struct {
		Name        string   `json:"name"`
		Label       string   `json:"label"`
		Type        string   `json:"type"`
		Unique      bool     `json:"unique"`
		Description string   `json:"description"`
		EnumOptions []string `json:"enum_options,omitempty"`
	}
	var schemaFields []schemaField
	for _, f := range fields {
		ti, ok := typeInfoByIndex[f.Index]
		label := f.Name
		ftype := "string"
		unique := false
		desc := ""
		var enumOpts []string
		if ok {
			if ti.Label != "" {
				label = ti.Label
			}
			if ti.Type != "" {
				ftype = ti.Type
			}
			unique = ti.Unique
			desc = ti.Desc
			enumOpts = ti.EnumOpts
		}
		sf := schemaField{
			Name:        f.Name,
			Label:       label,
			Type:        ftype,
			Unique:      unique,
			Description: desc,
		}
		if ftype == "enum" && len(enumOpts) > 0 {
			sf.EnumOptions = enumOpts
		}
		schemaFields = append(schemaFields, sf)
	}

	// Generate model_id and name from script info
	modelID := strings.ToUpper(regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(req.ScriptName, ""))
	if len(modelID) > 20 {
		modelID = modelID[:20]
	}
	if modelID == "" {
		modelID = "ASSET"
	}

	output := []map[string]any{
		{
			"model_id":    modelID,
			"name":        req.ScriptName,
			"description": req.ScriptDesc,
			"category":    "资产发现",
			"fields":      schemaFields,
		},
	}
	pretty, _ := json.MarshalIndent(output, "", "  ")
	firstRecordJSON, _ := json.MarshalIndent(firstRecord, "", "  ")
	jsonResult(w, map[string]any{
		"schema":     string(pretty),
		"raw_output": string(firstRecordJSON),
	})
}

func toStr(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func ensureModelFromSchema(modelDef map[string]any, userID string) error {
	modelID := toStr(modelDef["model_id"])
	if modelID == "" {
		return fmt.Errorf("model_id is required")
	}

	var existingCount int
	err := db.QueryRow(`SELECT COUNT(*) FROM model_settings WHERE model_id = $1`, modelID).Scan(&existingCount)
	if err != nil {
		return fmt.Errorf("check model: %w", err)
	}
	if existingCount > 0 {
		return nil
	}

	id := uuid.New().String()
	name := toStr(modelDef["name"])
	if name == "" {
		name = modelID
	}
	description := toStr(modelDef["description"])
	category := toStr(modelDef["category"])
	if category == "" {
		category = "资产发现"
	}

	fields := modelDef["fields"]
	fieldsJSON, _ := json.Marshal(fields)
	if string(fieldsJSON) == "null" {
		fieldsJSON = []byte("[]")
	}

	now := time.Now()
	_, err = db.Exec(
		`INSERT INTO model_settings (id, user_id, model_id, name, description, category, fields, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		id, userID, modelID, name, description, category, fieldsJSON, now, now,
	)
	if err != nil {
		return fmt.Errorf("create model setting: %w", err)
	}

	tableName := fmt.Sprintf(`"%s_instances"`, modelID)
	_, err = db.Exec(fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			model_definition_id TEXT NOT NULL,
			data JSONB DEFAULT '{}',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`, tableName))
	if err != nil {
		return fmt.Errorf("create model instance table: %w", err)
	}

	return nil
}

// resolveAssetParams 在执行工具脚本前解析「密码管理」绑定，返回注入解密值后的参数表。
func resolveAssetParams(ctx context.Context, scriptID string, params map[string]string) map[string]string {
	anyMap := make(map[string]any, len(params))
	for k, v := range params {
		anyMap[k] = v
	}
	anyMap = handlers.ApplyPasswordBindings(ctx, scriptID, anyMap)
	out := make(map[string]string, len(anyMap))
	for k, v := range anyMap {
		out[k] = fmt.Sprintf("%v", v)
	}
	return out
}

func executeScriptContent(scriptType, content string, timeout time.Duration, envVars map[string]string) (string, string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// Expand ~ in PythonPath
	pythonBin := PythonPath
	if strings.HasPrefix(pythonBin, "~/") {
		home, _ := os.UserHomeDir()
		pythonBin = filepath.Join(home, pythonBin[2:])
	}

	tmpFile, err := os.CreateTemp("", "asset_discovery_*")
	if err != nil {
		return "", fmt.Sprintf("create temp file: %v", err), -1
	}
	defer os.Remove(tmpFile.Name())

	if _, err := tmpFile.WriteString(content); err != nil {
		tmpFile.Close()
		return "", fmt.Sprintf("write temp file: %v", err), -1
	}
	tmpFile.Close()

	if scriptType == "shell" {
		os.Chmod(tmpFile.Name(), 0755)
	}

	if pythonBin == "" {
		pythonBin = "python3"
	}
	log.Printf("[executeScriptContent] python interpreter=%s, script=%s, type=%s", pythonBin, tmpFile.Name(), scriptType)

	var cmd *exec.Cmd
	switch scriptType {
	case "python":
		cmd = exec.CommandContext(ctx, pythonBin, tmpFile.Name())
	case "shell":
		cmd = exec.CommandContext(ctx, "bash", tmpFile.Name())
	default:
		cmd = exec.CommandContext(ctx, pythonBin, tmpFile.Name())
	}

	if envVars != nil {
		cmd.Env = os.Environ()
		for k, v := range envVars {
			cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
		}
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	returnCode := 0
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			returnCode = exitErr.ExitCode()
		} else {
			returnCode = -1
		}
	}

	return stdout.String(), stderr.String(), returnCode
}

// @Summary      获取资产发现记录列表
// @Description  分页获取所有资产发现执行记录
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        page      query  int  false  "页码"
// @Param        per_page  query  int  false  "每页数量"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection/asset-discovery-records [get]
func listAssetDiscoveryRecords(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if perPage < 1 {
		perPage = 20
	}

	var total int
	db.QueryRow(`SELECT COUNT(*) FROM asset_discovery_records`).Scan(&total)
	totalPages := int(math.Ceil(float64(total) / float64(perPage)))
	if totalPages < 1 {
		totalPages = 1
	}
	offset := (page - 1) * perPage

	rows, err := db.Query(
		`SELECT id, asset_find_id, asset_find_name, run_id, status, model_config, script_output, COALESCE(error_msg,''), started_at, finished_at, COALESCE(duration_ms,0), source_type, created_at, COALESCE(steps_result,'[]') FROM asset_discovery_records ORDER BY created_at DESC LIMIT $1 OFFSET $2`,
		perPage, offset,
	)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []AssetDiscoveryRecord
	for rows.Next() {
		var r AssetDiscoveryRecord
		var startedAt, createdAt time.Time
		var finishedAt *time.Time
		var stepsJSON string
		if err := rows.Scan(&r.ID, &r.AssetFindID, &r.AssetFindName, &r.RunID, &r.Status, &r.ModelConfig, &r.ScriptOutput, &r.ErrorMsg, &startedAt, &finishedAt, &r.DurationMs, &r.SourceType, &createdAt, &stepsJSON); err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		json.Unmarshal([]byte(stepsJSON), &r.StepsResult)
		r.ScriptOutput = handlers.RedactPasswordPlaintexts(r.ScriptOutput)
		r.ErrorMsg = handlers.RedactPasswordPlaintexts(r.ErrorMsg)
		for i := range r.StepsResult {
			r.StepsResult[i].Message = handlers.RedactPasswordPlaintexts(r.StepsResult[i].Message)
		}
		r.StartedAt = startedAt.Format("2006-01-02 15:04:05")
		if finishedAt != nil {
			r.FinishedAt = finishedAt.Format("2006-01-02 15:04:05")
		}
		r.CreatedAt = createdAt.Format("2006-01-02 15:04:05")
		items = append(items, r)
	}

	jsonResult(w, map[string]interface{}{
		"items":       items,
		"total":       total,
		"total_pages": totalPages,
		"page":        page,
	})
}

func runAssetFindScheduled(a AssetFind) {
	// 原子锁：仅当 status != 'running' 时才抢到执行权，多实例安全
	res, err := db.Exec(`UPDATE asserts_find SET status='running', updated_at=NOW() WHERE id=$1 AND status != 'running'`, a.ID)
	if err != nil {
		log.Printf("[AssetDiscoveryScheduler] lock task %s: %v", a.ID, err)
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return
	}

	runID := uuid.New().String()
	startedAt := time.Now()
	recordID := uuid.New().String()

	db.Exec(`INSERT INTO asset_discovery_records (id, asset_find_id, asset_find_name, run_id, status, model_config, source_type, started_at) VALUES ($1,$2,$3,$4,'running',$5,'scheduler',$6)`,
		recordID, a.ID, a.Name, runID, a.ModelConfig, startedAt)

	var output, errorMsg string
	overallStatus := "success"
	var steps []StepResult
	var hostResults []remoteHostResult

	var dsConfig struct {
		ScriptID        string            `json:"script_id"`
		ParamVals       map[string]string `json:"param_values"`
		DiscoveryMethod string            `json:"discovery_method"`
		HostIDs         []string          `json:"host_ids"`
	}
	json.Unmarshal([]byte(a.DataSourceConfig), &dsConfig)

	// 1. Model creation/confirmation
	modelStepStatus := "success"
	modelStepMsg := "模型已存在，无需创建"
	if a.ModelConfigType == "json" {
		var mc struct {
			Schema []map[string]any `json:"schema"`
		}
		created := 0
		if err := json.Unmarshal([]byte(a.ModelConfig), &mc); err == nil && len(mc.Schema) > 0 {
			for _, modelDef := range mc.Schema {
				if err := ensureModelFromSchema(modelDef, a.CreatedBy); err != nil {
					modelStepMsg = fmt.Sprintf("模型 [%s] 创建失败: %v", toStr(modelDef["model_id"]), err)
					modelStepStatus = "failed"
					overallStatus = "failed"
				} else {
					created++
				}
			}
		}
		if modelStepStatus == "success" {
			modelStepMsg = fmt.Sprintf("成功确认/创建 %d 个模型", created)
		}
	} else if a.ModelConfigType == "existing" {
		modelStepMsg = "使用已有模型，跳过模型创建"
	}
	steps = append(steps, StepResult{Step: 1, Name: "模型创建/确认", Status: modelStepStatus, Message: modelStepMsg})

	// 2. Execute bound script
	scriptStepStatus := "success"
	scriptStepMsg := ""
	if dsConfig.ScriptID != "" {
		var scriptType, scriptContent string
		err := db.QueryRow(`SELECT type, content FROM scripts WHERE id = $1`, dsConfig.ScriptID).Scan(&scriptType, &scriptContent)
		if err != nil {
			scriptStepMsg = fmt.Sprintf("获取脚本失败: %v", err)
			scriptStepStatus = "failed"
			overallStatus = "failed"
		} else if dsConfig.DiscoveryMethod == "remote" && len(dsConfig.HostIDs) > 0 {
			flaskBase := getFlaskBase()
			token, tokenErr := acquireCMDBToken()
			if tokenErr != nil {
				scriptStepMsg = fmt.Sprintf("获取CMDB认证失败: %v", tokenErr)
				scriptStepStatus = "failed"
				overallStatus = "failed"
			} else {
				paramVals := resolveAssetParams(context.Background(), dsConfig.ScriptID, dsConfig.ParamVals)
				result, execErr := executeScriptRemotely(flaskBase, token, scriptType, scriptContent, dsConfig.HostIDs, paramVals)
				if execErr != nil {
					scriptStepMsg = fmt.Sprintf("远程执行失败: %v", execErr)
					scriptStepStatus = "failed"
					overallStatus = "failed"
				} else if result == nil {
					scriptStepMsg = "远程执行返回空结果"
					scriptStepStatus = "failed"
					overallStatus = "failed"
				} else {
					hostResults = result.HostResults
					output = combineHostOutputs(hostResults)
					var completedCount int
					for _, hr := range hostResults {
						if hr.Status == "completed" {
							completedCount++
						}
					}
					if completedCount == len(hostResults) {
						scriptStepMsg = buildRemoteStepMsg("远程执行全部成功 (%d 台主机)", hostResults, len(hostResults))
					} else if completedCount > 0 {
						scriptStepMsg = buildRemoteStepMsg("远程执行部分成功: %d/%d 台主机成功", hostResults, completedCount, len(hostResults))
						overallStatus = "failed"
						if scriptStepStatus == "success" {
							scriptStepStatus = "failed"
						}
					} else {
						scriptStepMsg = buildRemoteStepMsg("远程执行全部失败 (%d 台主机)", hostResults, len(hostResults))
						scriptStepStatus = "failed"
						overallStatus = "failed"
					}
				}
			}
		} else {
			paramVals := resolveAssetParams(context.Background(), dsConfig.ScriptID, dsConfig.ParamVals)
			stdout, stderr, returnCode := executeScriptContent(scriptType, scriptContent, execfg.AssetDiscovery(), paramVals)
			output = stdout
			if returnCode != 0 {
				msg := fmt.Sprintf("返回码: %d", returnCode)
				if stderr != "" {
					msg += " | " + stderr
				}
				scriptStepMsg = msg
				scriptStepStatus = "failed"
				overallStatus = "failed"
			} else {
				lines := strings.Count(stdout, "\n") + 1
				if stdout == "" {
					lines = 0
				}
				scriptStepMsg = fmt.Sprintf("执行成功，输出 %d 行", lines)
			}
		}
	} else {
		scriptStepMsg = "未绑定脚本，跳过"
	}
	if overallStatus == "failed" && scriptStepStatus == "success" {
		scriptStepMsg = "前置步骤失败，跳过脚本执行"
	}
	steps = append(steps, StepResult{Step: 2, Name: "脚本执行", Status: scriptStepStatus, Message: scriptStepMsg})

	// 3. Push data to model instances
	dataStepStatus := "skipped"
	dataStepMsg := ""
	if output != "" {
		token, err := acquireCMDBToken()
		if err != nil {
			dataStepMsg = fmt.Sprintf("获取CMDB认证失败: %v", err)
			dataStepStatus = "failed"
			overallStatus = "failed"
		} else if len(hostResults) > 0 {
			var details []string
			for _, hr := range hostResults {
				hostLabel := hr.HostName
				if hr.HostIP != "" {
					hostLabel += "(" + hr.HostIP + ")"
				}
				if hr.Status != "completed" || hr.Output == "" {
					details = append(details, hostLabel+": 跳过入库(脚本未成功)")
					continue
				}
				if err := pushScriptOutputToModels(a.ModelConfigType, a.ModelConfig, handlers.RedactPasswordPlaintexts(hr.Output), token); err != nil {
					details = append(details, fmt.Sprintf("%s: 入库失败-%v", hostLabel, err))
					dataStepStatus = "failed"
					overallStatus = "failed"
				} else {
					details = append(details, hostLabel+": 入库成功")
					if dataStepStatus == "skipped" {
						dataStepStatus = "success"
					}
				}
			}
			dataStepMsg = strings.Join(details, "; ")
		} else {
			if err := pushScriptOutputToModels(a.ModelConfigType, a.ModelConfig, handlers.RedactPasswordPlaintexts(output), token); err != nil {
				dataStepMsg = fmt.Sprintf("数据入库失败: %v", err)
				dataStepStatus = "failed"
				overallStatus = "failed"
			} else {
				dataStepMsg = "数据批量入库成功"
				dataStepStatus = "success"
			}
		}
	} else {
		dataStepMsg = "脚本无输出，跳过数据入库"
	}
	steps = append(steps, StepResult{Step: 3, Name: "数据入库", Status: dataStepStatus, Message: dataStepMsg})

	for _, s := range steps {
		if s.Status == "failed" {
			if errorMsg != "" {
				errorMsg += "; "
			}
			errorMsg += s.Name + ": " + s.Message
		}
	}

	stepsJSON, _ := json.Marshal(steps)

	finishedAt := time.Now()
	durationMs := int(finishedAt.Sub(startedAt).Milliseconds())

	nextRunAt := ""
	nxt := ComputeNextRun(a.Schedule)
	if nxt != nil {
		nextRunAt = nxt.Format("2006-01-02 15:04:05")
	}
	db.Exec(`UPDATE asserts_find SET status=$1, next_run_at=$2, updated_at=NOW() WHERE id=$3`, overallStatus, nextRunAt, a.ID)
	db.Exec(`UPDATE asset_discovery_records SET status=$1, script_output=$2, error_msg=$3, finished_at=$4, duration_ms=$5, steps_result=$6 WHERE id=$7`,
		overallStatus, handlers.RedactPasswordPlaintexts(output), handlers.RedactPasswordPlaintexts(errorMsg), finishedAt, durationMs, handlers.RedactPasswordPlaintexts(string(stepsJSON)), recordID)
}

// @Summary      获取资产发现执行记录
// @Description  分页获取资产发现策略的执行记录
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        id        path  int  true  "策略ID"
// @Param        page      query  int  false  "页码"
// @Param        per_page  query  int  false  "每页数量"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection/asset-finds/{id}/records [get]
func listAssetFindRecords(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if perPage < 1 {
		perPage = 10
	}

	var total int
	db.QueryRow(`SELECT COUNT(*) FROM asset_discovery_records WHERE asset_find_id = $1`, id).Scan(&total)
	totalPages := int(math.Ceil(float64(total) / float64(perPage)))
	if totalPages < 1 {
		totalPages = 1
	}
	offset := (page - 1) * perPage

	rows, err := db.Query(
		`SELECT id, asset_find_id, asset_find_name, run_id, status, model_config, script_output, COALESCE(error_msg,''), started_at, finished_at, COALESCE(duration_ms,0), source_type, created_at, COALESCE(steps_result,'[]') FROM asset_discovery_records WHERE asset_find_id = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3`,
		id, perPage, offset,
	)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []AssetDiscoveryRecord
	for rows.Next() {
		var r AssetDiscoveryRecord
		var startedAt, createdAt time.Time
		var finishedAt *time.Time
		var stepsJSON string
		if err := rows.Scan(&r.ID, &r.AssetFindID, &r.AssetFindName, &r.RunID, &r.Status, &r.ModelConfig, &r.ScriptOutput, &r.ErrorMsg, &startedAt, &finishedAt, &r.DurationMs, &r.SourceType, &createdAt, &stepsJSON); err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		json.Unmarshal([]byte(stepsJSON), &r.StepsResult)
		r.ScriptOutput = handlers.RedactPasswordPlaintexts(r.ScriptOutput)
		r.ErrorMsg = handlers.RedactPasswordPlaintexts(r.ErrorMsg)
		for i := range r.StepsResult {
			r.StepsResult[i].Message = handlers.RedactPasswordPlaintexts(r.StepsResult[i].Message)
		}
		r.StartedAt = startedAt.Format("2006-01-02 15:04:05")
		if finishedAt != nil {
			r.FinishedAt = finishedAt.Format("2006-01-02 15:04:05")
		}
		r.CreatedAt = createdAt.Format("2006-01-02 15:04:05")
		items = append(items, r)
	}

	jsonResult(w, map[string]interface{}{
		"items":       items,
		"total":       total,
		"total_pages": totalPages,
		"page":        page,
	})
}

// extractModelIDs extracts model_id values from the asset find model_config.
func extractModelIDs(modelConfigType, modelConfig string) []string {
	if modelConfigType == "json" {
		var cfg struct {
			Schema []map[string]any `json:"schema"`
		}
		if err := json.Unmarshal([]byte(modelConfig), &cfg); err == nil {
			var ids []string
			for _, m := range cfg.Schema {
				if id := toStr(m["model_id"]); id != "" {
					ids = append(ids, id)
				}
			}
			return ids
		}
	} else {
		var obj struct {
			ModelID string `json:"model_id"`
		}
		if err := json.Unmarshal([]byte(modelConfig), &obj); err == nil && obj.ModelID != "" {
			return []string{obj.ModelID}
		}
		if id := strings.TrimSpace(modelConfig); id != "" && id != "{}" && id != "\"\"" {
			id = strings.Trim(id, "\"")
			return []string{id}
		}
	}
	return nil
}

// pushScriptOutputToModels parses script output as a JSON array and pushes each
// record as a model instance to the CMDB for every model_id found in the config.
func pushScriptOutputToModels(cfgType, cfgContent, output, authToken string) error {
	modelIDs := extractModelIDs(cfgType, cfgContent)
	if len(modelIDs) == 0 {
		return fmt.Errorf("no model_id found in config")
	}
	if output == "" {
		return nil
	}

	records := tryParseJSONList(output)
	if len(records) == 0 {
		truncated := output
		if len(truncated) > 200 {
			truncated = truncated[:200]
		}
		return fmt.Errorf("script output is not a valid JSON array: %s", truncated)
	}

	httpClient := &http.Client{Timeout: 10 * time.Second}

	var lastErr error
	for _, mid := range modelIDs {
		payload := struct {
			ModelDefinitionID string           `json:"model_definition_id"`
			Data              []map[string]any `json:"data"`
		}{ModelDefinitionID: mid, Data: records}
		body, _ := json.Marshal(payload)
		req, err := http.NewRequest("POST", strings.TrimRight(cmdbBase, "/")+"/api/model-instances", bytes.NewReader(body))
		if err != nil {
			lastErr = fmt.Errorf("create request for model %s: %w", mid, err)
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		if authToken != "" {
			req.Header.Set("Authorization", authToken)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("call model-instances for %s: %w", mid, err)
			continue
		}
		var createResp struct {
			JobID  string `json:"job_id"`
			Status string `json:"status"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&createResp); err != nil {
			resp.Body.Close()
			lastErr = fmt.Errorf("parse response for model %s: %w", mid, err)
			continue
		}
		resp.Body.Close()

		if createResp.JobID == "" {
			// Not an async job response; just check status code
			if resp.StatusCode >= 400 {
				lastErr = fmt.Errorf("model-instances %s returned status %d", mid, resp.StatusCode)
			}
			continue
		}

		// Poll async job until completion
		jobErr := pollAsyncJob(httpClient, createResp.JobID, authToken, execfg.AssetDiscovery())
		if jobErr != nil {
			lastErr = fmt.Errorf("model %s async job %s: %w", mid, createResp.JobID, jobErr)
		}
	}
	return lastErr
}

func pollAsyncJob(httpClient *http.Client, jobID, authToken string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	base := strings.TrimRight(cmdbBase, "/")
	for time.Now().Before(deadline) {
		req, err := http.NewRequest("GET", base+"/api/async-jobs/"+jobID, nil)
		if err != nil {
			return fmt.Errorf("create poll request: %w", err)
		}
		if authToken != "" {
			req.Header.Set("Authorization", authToken)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("poll request failed: %w", err)
		}
		var job AsyncJobStatus
		if err := json.NewDecoder(resp.Body).Decode(&job); err != nil {
			resp.Body.Close()
			return fmt.Errorf("parse poll response: %w", err)
		}
		resp.Body.Close()

		switch job.Status {
		case "completed":
			if job.FailCount > 0 && len(job.Errors) > 0 {
				errMsg, _ := json.Marshal(job.Errors)
				return fmt.Errorf("completed with %d failures: %s", job.FailCount, string(errMsg))
			}
			return nil
		case "failed":
			errMsg, _ := json.Marshal(job.Errors)
			return fmt.Errorf("job failed: %s", string(errMsg))
		case "pending", "processing":
			time.Sleep(1 * time.Second)
			continue
		default:
			return fmt.Errorf("unknown job status: %s", job.Status)
		}
	}
	return fmt.Errorf("timed out after %v", timeout)
}

type AsyncJobStatus struct {
	ID           string          `json:"id"`
	Status       string          `json:"status"`
	SuccessCount int             `json:"success_count"`
	FailCount    int             `json:"fail_count"`
	Errors       json.RawMessage `json:"errors"`
}

// tryParseJSONList attempts to parse a string as a JSON array of objects.
// If standard JSON parsing fails, it tries to convert Python repr format to JSON.
func tryParseJSONList(input string) []map[string]any {
	// Try standard JSON first
	var records []map[string]any
	if err := json.Unmarshal([]byte(input), &records); err == nil {
		if len(records) > 0 {
			return records
		}
	}

	// Try Python repr to JSON conversion
	converted := pyReprToJSON(input)
	if err := json.Unmarshal([]byte(converted), &records); err == nil {
		if len(records) > 0 {
			return records
		}
	}

	return nil
}

// pyReprToJSON converts Python repr-style output to valid JSON.
func pyReprToJSON(input string) string {
	s := input
	// Replace Python None/True/False with JSON null/true/false
	s = strings.ReplaceAll(s, ": None", ": null")
	s = strings.ReplaceAll(s, ", None", ", null")
	s = strings.ReplaceAll(s, "[None", "[null")
	s = strings.ReplaceAll(s, " None,", " null,")
	s = strings.ReplaceAll(s, ": None,", ": null,")
	s = strings.ReplaceAll(s, ": True", ": true")
	s = strings.ReplaceAll(s, ", True", ", true")
	s = strings.ReplaceAll(s, "[True", "[true")
	s = strings.ReplaceAll(s, " True,", " true,")
	s = strings.ReplaceAll(s, ": True,", ": true,")
	s = strings.ReplaceAll(s, ": False", ": false")
	s = strings.ReplaceAll(s, ", False", ", false")
	s = strings.ReplaceAll(s, "[False", "[false")
	s = strings.ReplaceAll(s, " False,", " false,")
	s = strings.ReplaceAll(s, ": False,", ": false,")

	// Replace single quotes with double quotes (Python dict/string format)
	s = strings.ReplaceAll(s, "'", "\"")

	return s
}

type remoteHostResult struct {
	HostID     string `json:"host_id"`
	HostName   string `json:"host_name,omitempty"`
	HostIP     string `json:"host_ip,omitempty"`
	Status     string `json:"status"`
	Output     string `json:"output,omitempty"`
	Error      string `json:"error,omitempty"`
	ReturnCode int    `json:"return_code"`
}

type remoteTaskResult struct {
	ID          string             `json:"id"`
	Status      string             `json:"status"`
	HostResults []remoteHostResult `json:"host_results"`
}

func getFlaskBase() string {
	// 脚本服务已并入 cmdb-server：代理地址就是自调地址，不另外写死端口
	if cmdbBase != "" {
		return strings.TrimRight(cmdbBase, "/")
	}
	return handlers.SelfAPIBase()
}

func executeOnAgents(authToken, cmdbBase, scriptType, scriptContent string, agentIDs []string, paramVals map[string]string) (string, string, []remoteHostResult, string) {
	paramsMap := make(map[string]string)
	for k, v := range paramVals {
		paramsMap[k] = v
	}

	type agentResult struct {
		AgentID string
		Output  string
		Error   string
	}
	results := make([]agentResult, len(agentIDs))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for i, agentID := range agentIDs {
		wg.Add(1)
		safeGo("asset-discovery-agent-info", func() {
			defer wg.Done()
			idx, aid := i, agentID

			// Look up agent IP from cmdb API
			req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/agents/%s", strings.TrimRight(cmdbBase, "/"), aid), nil)
			if authToken != "" {
				req.Header.Set("Authorization", authToken)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				mu.Lock()
				results[idx] = agentResult{AgentID: aid, Error: fmt.Sprintf("query agent info failed: %v", err)}
				mu.Unlock()
				return
			}
			defer resp.Body.Close()

			var agentInfo struct {
				IP       string `json:"ip"`
				AgentID  string `json:"agent_id"`
				Hostname string `json:"hostname"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&agentInfo); err != nil || agentInfo.IP == "" {
				mu.Lock()
				results[idx] = agentResult{AgentID: aid, Error: "agent not found or no IP"}
				mu.Unlock()
				return
			}

			agentURL := agentnet.ExecURL(agentInfo.IP)
			execReq := map[string]any{
				"task_id":     "asset_discovery_" + aid,
				"script_type": scriptType,
				"content":     scriptContent,
				"params":      paramsMap,
				"timeout":     execfg.AgentExecSec(),
			}
			reqBody, _ := json.Marshal(execReq)
			client := &http.Client{Timeout: execfg.AgentExec() + 30*time.Second}
			resp2, err := client.Post(agentURL, "application/json", bytes.NewReader(reqBody))
			if err != nil {
				mu.Lock()
				results[idx] = agentResult{AgentID: aid, Error: fmt.Sprintf("agent connection failed: %v", err)}
				mu.Unlock()
				return
			}
			defer resp2.Body.Close()

			var agentResp struct {
				Success bool            `json:"success"`
				Data    json.RawMessage `json:"data"`
				Stdout  string          `json:"stdout"`
				Stderr  string          `json:"stderr"`
				Error   string          `json:"error"`
			}
			json.NewDecoder(resp2.Body).Decode(&agentResp)
			if agentResp.Data != nil {
				var inner struct {
					Stdout string `json:"stdout"`
					Stderr string `json:"stderr"`
					Error  string `json:"error"`
				}
				if err := json.Unmarshal(agentResp.Data, &inner); err == nil {
					agentResp.Stdout = inner.Stdout
					agentResp.Stderr = inner.Stderr
					agentResp.Error = inner.Error
				}
			}
			output := agentResp.Stdout
			if agentResp.Stderr != "" {
				if output != "" {
					output += "\n"
				}
				output += agentResp.Stderr
			}
			agentErr := agentResp.Error
			mu.Lock()
			results[idx] = agentResult{AgentID: aid, Output: output, Error: agentErr}
			mu.Unlock()
		})
	}
	wg.Wait()

	var hostResults []remoteHostResult
	var combinedOutput string
	var firstErr string
	for _, r := range results {
		hr := remoteHostResult{
			HostID: r.AgentID,
			Status: "completed",
			Output: r.Output,
		}
		if r.Error != "" {
			hr.Status = "failed"
			hr.Error = r.Error
			if firstErr == "" {
				firstErr = r.Error
			}
		}
		hostResults = append(hostResults, hr)
		if r.Output != "" {
			if combinedOutput != "" {
				combinedOutput += "\n"
			}
			combinedOutput += r.Output
		}
	}

	msg := fmt.Sprintf("Agent执行完成: %d/%d 成功", len(hostResults)-countFailed(hostResults), len(hostResults))
	if firstErr != "" {
		return msg, "failed", hostResults, combinedOutput
	}
	return msg, "success", hostResults, combinedOutput
}

func countFailed(results []remoteHostResult) int {
	n := 0
	for _, r := range results {
		if r.Status == "failed" {
			n++
		}
	}
	return n
}

func executeScriptRemotely(flaskBase, authToken, scriptType, scriptContent string, hostIDs []string, paramVals map[string]string) (*remoteTaskResult, error) {
	payload := map[string]any{
		"type":         scriptType,
		"content":      scriptContent,
		"host_ids":     hostIDs,
		"param_values": paramVals,
	}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequest("POST", flaskBase+"/api/remote-debug/execute", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create remote-debug request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if authToken != "" {
		req.Header.Set("Authorization", authToken)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call remote-debug execute: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("remote-debug execute returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var createResult struct {
		TaskID string `json:"task_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&createResult); err != nil {
		return nil, fmt.Errorf("parse remote-debug response: %w", err)
	}

	taskID := createResult.TaskID
	timeout := time.After(execfg.AssetDiscovery())
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-timeout:
			return nil, fmt.Errorf("remote execution timeout for task %s", taskID)
		case <-ticker.C:
			req, err := http.NewRequest("GET", flaskBase+"/api/remote-debug/"+taskID, nil)
			if err != nil {
				return nil, fmt.Errorf("create poll request: %w", err)
			}
			if authToken != "" {
				req.Header.Set("Authorization", authToken)
			}

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return nil, fmt.Errorf("poll remote-debug task: %w", err)
			}

			var result remoteTaskResult
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				resp.Body.Close()
				return nil, fmt.Errorf("parse poll response: %w", err)
			}
			resp.Body.Close()

			if result.Status != "running" {
				return &result, nil
			}
		}
	}
}

func buildRemoteStepMsg(summary string, hostResults []remoteHostResult, args ...any) string {
	s := fmt.Sprintf(summary, args...)
	detail := map[string]any{
		"summary":      s,
		"host_results": hostResults,
	}
	b, _ := json.Marshal(detail)
	return string(b)
}

func combineHostOutputs(hostResults []remoteHostResult) string {
	var allRecords []map[string]any
	for _, hr := range hostResults {
		if hr.Status != "completed" || hr.Output == "" {
			continue
		}
		records := tryParseJSONList(hr.Output)
		if len(records) > 0 {
			allRecords = append(allRecords, records...)
		} else {
			allRecords = append(allRecords, map[string]any{
				"host_id": hr.HostID,
				"host":    hr.HostName,
				"output":  hr.Output,
			})
		}
	}
	if len(allRecords) > 0 {
		b, _ := json.Marshal(allRecords)
		return string(b)
	}
	return ""
}
