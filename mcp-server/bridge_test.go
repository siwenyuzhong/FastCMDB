package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// mockCMDB 模拟 FastCMDB 的登录/鉴权/几个只读与写接口，用于离线验证桥接逻辑。
type mockCMDB struct {
	mu          sync.Mutex
	tokenHits   map[string]int
	issued      int
	forced401   bool // 首次携带旧 token 时返回 401，触发重登
	writeCalls  map[string]int
	lastHeaders http.Header
}

func newMockCMDB() *mockCMDB {
	return &mockCMDB{
		tokenHits:  map[string]int{},
		writeCalls: map[string]int{},
	}
}

func (m *mockCMDB) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Username, Password string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Username != "svc" || body.Password != "pwd" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":"bad creds"}`))
			return
		}
		m.mu.Lock()
		m.issued++
		tok := "tok-" + string(rune('a'+m.issued))
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":      tok,
			"expires_at": time.Now().Add(time.Hour).Format(time.RFC3339),
		})
	})

	authed := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			m.mu.Lock()
			m.lastHeaders = r.Header.Clone()
			tok := r.Header.Get("Authorization")
			m.tokenHits[tok]++
			hits := m.tokenHits[tok]
			forced := m.forced401
			m.mu.Unlock()
			if forced && tok == "Bearer tok-b" && hits == 1 {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"error":"expired"}`))
				return
			}
			if !strings.HasPrefix(tok, "Bearer tok-") {
				w.WriteHeader(401)
				return
			}
			next(w, r)
		}
	}

	mux.HandleFunc("/api/auth/me", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"user":{"username":"svc"}}`))
	}))
	mux.HandleFunc("/api/models", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"m1","name":"交换机"},{"id":"m2","name":"防火墙"}]`))
	}))
	mux.HandleFunc("/api/models/m1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"m1","name":"交换机"}`))
	}))
	mux.HandleFunc("/api/model-instances", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_instance"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"new1"}`))
			return
		}
		q := r.URL.Query()
		_ = q.Get("model_definition_id")
		_, _ = w.Write([]byte(`{"items":[{"id":"i1","data":{"名称":"SW-1"}}],"total":1,"page":1,"per_page":20}`))
	}))
	mux.HandleFunc("/api/model-instances/i1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"i1","data":{"名称":"SW-1"}}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_instance"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["delete_instance"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/model-instances/i1/related-ports", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ports":[{"name":"GE0/1","state":"UP"}]}`))
	}))
	mux.HandleFunc("/api/global-search", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	mux.HandleFunc("/api/graph/idc/datacenters", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"dc1","name":"机房A"}]`))
	}))
	mux.HandleFunc("/api/graph/query", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[],"summary":"ok"}`))
	}))
	mux.HandleFunc("/api/scripts", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_script"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"s2","name":"新脚本"}`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"s1","name":"采集脚本"}]`))
	}))
	mux.HandleFunc("/api/scripts/s1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"s1","name":"采集脚本","type":"python"}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_script"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"s1","name":"采集脚本"}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["delete_script"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/scripts/run", authed(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		m.writeCalls["run_script"]++
		m.mu.Unlock()
		_, _ = w.Write([]byte(`{"job_id":"j1"}`))
	}))
	// ---- 新工具的 mock 端点 ----
	mux.HandleFunc("/api/models/m1/copy", authed(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		m.writeCalls["copy_model"]++
		m.mu.Unlock()
		_, _ = w.Write([]byte(`{"success":true,"id":"m3"}`))
	}))
	mux.HandleFunc("/api/tasks", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_task"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"t1","name":"采集任务","cron_expr":"0 2 * * *"}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"id":"t1","name":"采集任务","cron_expr":"0 2 * * *","enabled":true}],"total":1,"page":1,"per_page":20}`))
	}))
	mux.HandleFunc("/api/tasks/t1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"t1","name":"采集任务","cron_expr":"0 2 * * *","type":"workflow","enabled":true}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_task"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"t1","name":"采集任务","enabled":false}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["delete_task"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/tasks/t1/executions", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["run_task"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"execution_ids":["e1"],"status":"running","total_agents":0}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"id":"e1","task_id":"t1","status":"success"}],"total":1}`))
	}))
	mux.HandleFunc("/api/task-executions/e1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"e1","task_id":"t1","status":"success","duration_ms":120}`))
	}))
	mux.HandleFunc("/api/tasks/all-executions", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"id":"e1","task_id":"t1","status":"success"}],"total":1}`))
	}))
	mux.HandleFunc("/api/tasks/running-executions", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[],"total":0}`))
	}))
	mux.HandleFunc("/api/graph/idc/racks", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"r1","name":"机柜A"}]`))
	}))
	mux.HandleFunc("/api/graph/idc/machines", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"mc1","name":"服务器A"}]`))
	}))
	mux.HandleFunc("/api/hosts", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_host"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"h1","name":"主机A"}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"id":"h1","name":"主机A"}],"total":1}`))
	}))
	mux.HandleFunc("/api/hosts/h1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"h1","name":"主机A","ip_address":"1.2.3.4","username":"root"}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_host"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"h1","name":"主机A"}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["delete_host"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/graphs", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_graph"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"g2","name":"图谱B"}`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"g1","name":"图谱A"}]`))
	}))
	mux.HandleFunc("/api/graphs/g1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"g1","name":"图谱A","description":"d"}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_graph"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"g1","name":"图谱A"}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["delete_graph"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/model-topologies", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_topology"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"tp1","name":"拓扑A"}`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"tp1","instance_id":"i1","name":"拓扑A"}]`))
	}))
	mux.HandleFunc("/api/model-topologies/tp1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"tp1","instance_id":"i1","name":"拓扑A"}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_topology"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"tp1","name":"拓扑A"}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["delete_topology"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/notification-configs", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_notification_config"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"n1","name":"通知A"}`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"n1","name":"通知A","config_type":"sms"}]`))
	}))
	mux.HandleFunc("/api/notification-configs/n1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"n1","name":"通知A","config_type":"sms","enabled":true}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_notification_config"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"n1","name":"通知A"}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["delete_notification_config"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/data-validity/results", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"id":"v1","rule_id":"r1","valid":false,"message":"ip 格式错误"}],"total":1}`))
	}))
	mux.HandleFunc("/api/model-instances/meta/model-definitions", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"m1","name":"交换机","instance_count":42},{"id":"m2","name":"防火墙","instance_count":7}]`))
	}))
	mux.HandleFunc("/api/scheduler/info", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"running":true,"tasks":[{"id":"t1","name":"采集任务","running":true}],"running_executions":1}`))
	}))
	mux.HandleFunc("/api/data-validity/rules", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_data_validity_rule"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"r1","name":"校验A"}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"id":"r1","name":"校验A"}],"total":1}`))
	}))
	mux.HandleFunc("/api/data-validity/rules/r1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"r1","name":"校验A","model_id":"m1","check_field":"ip"}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_data_validity_rule"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"r1","name":"校验A"}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["delete_data_validity_rule"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))

	// ---------- RBAC（用户/角色/权限/用户组/数据范围） ----------
	mux.HandleFunc("/api/users", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_user"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"u1","username":"alice"}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"id":"u1","username":"alice"}],"total":1}`))
	}))
	mux.HandleFunc("/api/users/u1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"u1","username":"alice","is_disabled":false}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_user"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"u1","username":"alice"}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["disable_user"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/users/u1/roles", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"r1","name":"运维"}]`))
	}))
	mux.HandleFunc("/api/users/u1/permissions", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"code":"host:read","name":"查看主机","sources":["role"]}]`))
	}))
	mux.HandleFunc("/api/users/u1/password", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			m.mu.Lock()
			m.writeCalls["reset_user_password"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	mux.HandleFunc("/api/roles", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"r1","name":"运维"}]`))
	}))
	mux.HandleFunc("/api/roles/r1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"r1","name":"运维"}`))
	}))
	mux.HandleFunc("/api/roles/r1/permissions", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"code":"host:read","name":"查看主机"}]`))
	}))
	mux.HandleFunc("/api/resource-permissions", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"rp1","code":"host:read","name":"查看主机"}]`))
	}))
	mux.HandleFunc("/api/resource-permissions/rp1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"rp1","code":"host:read","name":"查看主机"}`))
	}))
	mux.HandleFunc("/api/user-groups", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"g1","name":"运维组"}]`))
	}))
	mux.HandleFunc("/api/user-groups/g1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"g1","name":"运维组"}`))
	}))
	mux.HandleFunc("/api/user-groups/g1/members", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"u1","username":"alice"}]`))
	}))
	mux.HandleFunc("/api/user-groups/g1/roles", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"r1","name":"运维"}]`))
	}))
	mux.HandleFunc("/api/data-scopes", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"ds1","scope":"datacenter:idc-a"}]`))
	}))
	mux.HandleFunc("/api/data-scopes/ds1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"ds1","scope":"datacenter:idc-a"}`))
	}))
	mux.HandleFunc("/api/permissions", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"p1","code":"host:read","name":"查看主机"}]`))
	}))
	mux.HandleFunc("/api/permissions/p1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"p1","code":"host:read","name":"查看主机"}`))
	}))

	// ---------- 巡检 / 资产发现 / 异步 / SSH / 远程调试 ----------
	mux.HandleFunc("/api/inspect-tasks", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"id":"it1","host_id":"h1","status":"success"}],"total":1}`))
	}))
	mux.HandleFunc("/api/inspect-tasks/it1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"it1","host_id":"h1","status":"success"}`))
	}))
	mux.HandleFunc("/api/hosts/h1/inspect", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["start_host_inspect"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"it1","status":"running"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"it1","status":"success"}`))
	}))
	mux.HandleFunc("/api/hosts/h1/inspect/cancel", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["cancel_host_inspect"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	mux.HandleFunc("/api/inspection-history", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"id":"ih1","host_id":"h1"}],"total":1}`))
	}))
	mux.HandleFunc("/api/asset-discovery-categories", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`[{"id":"ad1","name":"分类A"}]`))
		case http.MethodPost:
			m.mu.Lock()
			m.writeCalls["create_asset_discovery_category"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"ad1","name":"分类A"}`))
		}
	}))
	mux.HandleFunc("/api/asset-discovery-categories/ad1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"ad1","name":"分类A"}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_asset_discovery_category"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"ad1","name":"分类A"}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["delete_asset_discovery_category"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/async-jobs", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"id":"j1","type":"import","status":"done"}],"total":1}`))
	}))
	mux.HandleFunc("/api/async-jobs/j1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"j1","type":"import","status":"done"}`))
	}))
	mux.HandleFunc("/api/ssh-history", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"id":"sh1","host_id":"h1"}],"total":1}`))
	}))
	mux.HandleFunc("/api/remote-debug-tasks", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["start_remote_debug"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"rd1","status":"running"}`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"rd1","status":"done"}]`))
	}))
	mux.HandleFunc("/api/remote-debug-tasks/rd1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"rd1","status":"done"}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["cancel_remote_debug_task"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/remote-debug-tasks/running", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"rd1","status":"running"}]`))
	}))
	mux.HandleFunc("/api/remote-debug-tasks/history", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"id":"rdh1"}],"total":1}`))
	}))

	// ---------- 平台配置 / 系统配置 / 品牌图片 ----------
	mux.HandleFunc("/api/platform-configs", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_platform_config"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"pc1","key":"k1","value":"v1"}`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"pc1","key":"k1","value":"v1"}]`))
	}))
	mux.HandleFunc("/api/platform-configs/pc1", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"pc1","key":"k1","value":"v1"}`))
		case http.MethodDelete:
			m.mu.Lock()
			m.writeCalls["delete_platform_config"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	mux.HandleFunc("/api/platform-configs/by-key/k1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"pc1","key":"k1","value":"v1"}`))
	}))
	mux.HandleFunc("/api/system-configs", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"key":"brand","value":"FastCMDB"}]`))
	}))
	mux.HandleFunc("/api/system-configs/brand", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"key":"brand","value":"FastCMDB"}`))
		case http.MethodPut:
			m.mu.Lock()
			m.writeCalls["update_system_config"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"key":"brand","value":"FastCMDB"}`))
		case http.MethodPost:
			m.mu.Lock()
			m.writeCalls["reset_system_config"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"key":"brand","value":"FastCMDB"}`))
		}
	}))
	mux.HandleFunc("/api/system-configs/brand/reset", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["reset_system_config"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"key":"brand","value":"FastCMDB"}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	mux.HandleFunc("/api/brand-images", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"bi1","name":"logo"}]`))
	}))

	// ---------- 审批流 ----------
	mux.HandleFunc("/api/model-approvals", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["create_model_approval"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"a1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"id":"a1","status":"pending"}],"total":1}`))
	}))
	mux.HandleFunc("/api/model-approvals/a1", authed(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"a1","status":"pending"}`))
	}))
	mux.HandleFunc("/api/model-approvals/a1/approve", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			m.mu.Lock()
			m.writeCalls["approve_model_approval"]++
			m.mu.Unlock()
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	return mux
}

func testConfig(base string) Config {
	cfg, _ := loadConfigFrom(map[string]string{
		"CMDB_BASE_URL": base,
		"CMDB_USER":     "svc",
		"CMDB_PASSWORD": "pwd",
	})
	return cfg
}

// loadConfigFrom 用给定环境变量构造 Config，避免测试污染全局环境。
func loadConfigFrom(kv map[string]string) (Config, error) {
	base := strings.TrimRight(kv["CMDB_BASE_URL"], "/")
	return Config{
		BaseURL:     base,
		APIPrefix:   "/api",
		User:        kv["CMDB_USER"],
		Password:    kv["CMDB_PASSWORD"],
		Timeout:     5 * time.Second,
		AllowWrites: true,
		AllowDanger: true,
		MaxResultKB: 256,
	}, nil
}

func newTestServer(t *testing.T, cfg Config, mock *mockCMDB) (*server.MCPServer, *cmdbClient) {
	t.Helper()
	c, err := newCMDBClient(cfg)
	if err != nil {
		t.Fatalf("newCMDBClient: %v", err)
	}
	s := server.NewMCPServer("fastcmdb-mcp-test", "1.0.0", server.WithToolCapabilities(true))
	registerTools(s, c, cfg)
	return s, c
}

func callTool(t *testing.T, s *server.MCPServer, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	req := mcp.CallToolRequest{}
	req.Params.Name = name
	req.Params.Arguments = args
	_ = req
	res := s.HandleMessage(context.Background(), mustJSON(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+mustArgs(args)+`}}`))
	if je, ok := res.(mcp.JSONRPCError); ok {
		t.Fatalf("HandleMessage(%s) JSON-RPC error: %+v", name, je.Error)
	}
	resp, ok := res.(mcp.JSONRPCResponse)
	if !ok {
		t.Fatalf("unexpected response type %T", res)
	}
	ct, ok := resp.Result.(*mcp.CallToolResult)
	if !ok {
		t.Fatalf("unexpected result type %T: %+v", resp.Result, resp.Result)
	}
	return ct
}

func mustArgs(args map[string]any) string {
	b, _ := json.Marshal(args)
	return string(b)
}

func mustJSON(s string) []byte { return []byte(s) }

func textOf(r *mcp.CallToolResult) string {
	if len(r.Content) == 0 {
		return ""
	}
	if tc, ok := r.Content[0].(mcp.TextContent); ok {
		return tc.Text
	}
	b, _ := json.Marshal(r.Content[0])
	return string(b)
}

func TestReadOnlyToolsAndAuth(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()

	cfg := testConfig(ts.URL)
	s, _ := newTestServer(t, cfg, mock)

	for _, name := range []string{"cmdb_health", "list_models", "get_model", "list_instances", "get_instance", "get_related_ports", "global_search", "list_datacenters", "query_graph", "list_scripts"} {
		args := map[string]any{}
		switch name {
		case "get_model":
			args["id"] = "m1"
		case "list_instances":
			args["model_definition_id"] = "m1"
		case "get_instance", "get_related_ports":
			args["instance_id"] = "i1"
			if name == "get_instance" {
				args = map[string]any{"id": "i1"}
			}
		case "global_search":
			args["q"] = "SW"
		case "query_graph":
			args["graph_id"] = "g1"
		}
		r := callTool(t, s, name, args)
		if r.IsError {
			t.Fatalf("tool %s returned error: %s", name, textOf(r))
		}
		if textOf(r) == "" {
			t.Fatalf("tool %s returned empty result", name)
		}
	}

	mock.mu.Lock()
	defer mock.mu.Unlock()
	if mock.issued == 0 {
		t.Fatal("expected at least one login")
	}
	if got := mock.lastHeaders.Get("Authorization"); !strings.HasPrefix(got, "Bearer tok-") {
		t.Fatalf("Bearer token not forwarded, got %q", got)
	}
	if got := mock.lastHeaders.Get("x-auth-token"); !strings.HasPrefix(got, "tok-") {
		t.Fatalf("x-auth-token not forwarded, got %q", got)
	}
}

func TestListModelsKeywordFilter(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	r := callTool(t, s, "list_models", map[string]any{"keyword": "防火墙"})
	if r.IsError {
		t.Fatalf("list_models error: %s", textOf(r))
	}
	txt := textOf(r)
	if strings.Contains(txt, "交换机") || !strings.Contains(txt, "防火墙") {
		t.Fatalf("keyword filter failed: %s", txt)
	}
}

func Test401TriggersRelogin(t *testing.T) {
	mock := newMockCMDB()
	mock.forced401 = true
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	r := callTool(t, s, "list_models", map[string]any{})
	if r.IsError {
		t.Fatalf("list_models should recover after 401: %s", textOf(r))
	}
	if mock.issued < 2 {
		t.Fatalf("expected re-login after 401, issued=%d", mock.issued)
	}
}

func TestWritePreviewThenConfirm(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	// 预览调用不应触达写接口
	r := callTool(t, s, "create_instance", map[string]any{
		"model_definition_id": "m1",
		"data":                map[string]any{"model_definition_id": "m1", "data": map[string]any{"名称": "SW-2"}},
	})
	if r.IsError {
		t.Fatalf("preview error: %s", textOf(r))
	}
	if !strings.Contains(textOf(r), "preview") {
		t.Fatalf("expected preview result, got %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_instance"] != 0 {
		t.Fatalf("preview must not call CMDB write API, got %d", mock.writeCalls["create_instance"])
	}
	mock.mu.Unlock()

	// confirm=true 才真正执行
	r = callTool(t, s, "create_instance", map[string]any{
		"model_definition_id": "m1",
		"data":                map[string]any{"model_definition_id": "m1", "data": map[string]any{"名称": "SW-2"}},
		"confirm":             true,
	})
	if r.IsError {
		t.Fatalf("confirmed write error: %s", textOf(r))
	}
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if mock.writeCalls["create_instance"] != 1 {
		t.Fatalf("confirmed write should call CMDB once, got %d", mock.writeCalls["create_instance"])
	}
}

func TestScriptWritePreviewThenConfirmAndNameGuardedDelete(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	// create_script：预览不写，confirm=true 才写；input_params 数组应序列化为 JSON 字符串
	r := callTool(t, s, "create_script", map[string]any{
		"name":         "端口检测",
		"input_params": []any{map[string]any{"id": "port", "name": "端口"}},
	})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("create preview failed: %s", textOf(r))
	}
	if !strings.Contains(textOf(r), `\"id\":\"port\"`) {
		t.Fatalf("input_params should be serialized to JSON string, got %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_script"] != 0 {
		t.Fatalf("preview must not create, got %d", mock.writeCalls["create_script"])
	}
	mock.mu.Unlock()
	r = callTool(t, s, "create_script", map[string]any{"name": "端口检测", "confirm": true})
	if r.IsError {
		t.Fatalf("create confirm error: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_script"] != 1 {
		t.Fatalf("create confirm should call CMDB once, got %d", mock.writeCalls["create_script"])
	}
	mock.mu.Unlock()

	// update_script：预览应显示脚本当前名称，且不触达写接口
	r = callTool(t, s, "update_script", map[string]any{"id": "s1", "description": "d"})
	if r.IsError || !strings.Contains(textOf(r), "采集脚本") {
		t.Fatalf("update preview should show script name: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["update_script"] != 0 {
		t.Fatalf("update preview must not write, got %d", mock.writeCalls["update_script"])
	}
	mock.mu.Unlock()
	r = callTool(t, s, "update_script", map[string]any{"id": "s1", "description": "d", "confirm": true})
	if r.IsError {
		t.Fatalf("update confirm error: %s", textOf(r))
	}

	// delete_script：预览展示真实名称且不删
	r = callTool(t, s, "delete_script", map[string]any{"id": "s1"})
	if r.IsError || !strings.Contains(textOf(r), "采集脚本") || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("delete preview should show script name and preview: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["delete_script"] != 0 {
		t.Fatalf("delete preview must not delete, got %d", mock.writeCalls["delete_script"])
	}
	mock.mu.Unlock()

	// 名称不匹配：拒绝且不删
	r = callTool(t, s, "delete_script", map[string]any{"id": "s1", "name": "甲", "confirm": true})
	if !r.IsError {
		t.Fatalf("delete with wrong name must be rejected: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["delete_script"] != 0 {
		t.Fatalf("rejected delete must not call CMDB, got %d", mock.writeCalls["delete_script"])
	}
	mock.mu.Unlock()

	// 名称匹配：执行删除
	r = callTool(t, s, "delete_script", map[string]any{"id": "s1", "name": "采集脚本", "confirm": true})
	if r.IsError {
		t.Fatalf("confirmed delete error: %s", textOf(r))
	}
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if mock.writeCalls["delete_script"] != 1 {
		t.Fatalf("confirmed delete should call CMDB once, got %d", mock.writeCalls["delete_script"])
	}
}

func TestDangerToolGatedByConfig(t *testing.T) {
	// 关闭 danger 时 run_script 不应注册
	cfg := testConfig("http://127.0.0.1:1")
	cfg.AllowDanger = false
	c, _ := newCMDBClient(cfg)
	s := server.NewMCPServer("t", "1", server.WithToolCapabilities(true))
	names := registerTools(s, c, cfg)
	for _, n := range names {
		if n == "run_script" {
			t.Fatal("run_script must not be registered when AllowDanger=false")
		}
	}
	for _, n := range []string{"list_models", "create_instance"} {
		found := false
		for _, reg := range names {
			if reg == n {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected tool %s registered", n)
		}
	}
}

func TestReadOnlyModeHidesWriteTools(t *testing.T) {
	cfg := testConfig("http://127.0.0.1:1")
	cfg.AllowWrites = false
	cfg.AllowDanger = false
	c, _ := newCMDBClient(cfg)
	s := server.NewMCPServer("t", "1", server.WithToolCapabilities(true))
	names := registerTools(s, c, cfg)
	for _, n := range names {
		if n == "create_instance" || n == "update_instance" || "delete_instance" == n || n == "run_script" ||
			n == "create_script" || n == "update_script" || n == "delete_script" {
			t.Fatalf("write tool %s registered in read-only mode", n)
		}
	}
}

func TestNewReadTools(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	readTools := map[string]map[string]any{
		"list_tasks":                 {},
		"get_task":                   {"id": "t1"},
		"list_task_executions":       {"id": "t1"},
		"get_task_execution":         {"exec_id": "e1"},
		"list_all_task_executions":   {},
		"list_running_executions":    {},
		"list_hosts":                 {},
		"get_host":                   {"id": "h1"},
		"list_graphs":                {},
		"get_graph":                  {"id": "g1"},
		"list_topologies":            {"instance_id": "i1"},
		"get_topology":               {"id": "tp1"},
		"list_notification_configs":  {},
		"get_notification_config":    {"id": "n1"},
		"list_data_validity_rules":   {},
		"get_data_validity_rule":     {"id": "r1"},
		"list_data_validity_results": {},
		"get_scheduler_info":         {},
		"list_datacenters":           {},
		"list_racks":                 {},
		"list_machines":              {},
		"list_model_instances_meta":  {},
	}
	for name, args := range readTools {
		r := callTool(t, s, name, args)
		if r.IsError {
			t.Fatalf("tool %s error: %s", name, textOf(r))
		}
		if textOf(r) == "" {
			t.Fatalf("tool %s returned empty", name)
		}
	}
}

func TestTaskWritePreviewConfirmAndDelete(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	// create_task：预览不写，confirm 才写
	r := callTool(t, s, "create_task", map[string]any{
		"name": "采集任务", "cron_expr": "0 2 * * *", "type": "workflow", "workflow_id": "w1",
	})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("create_task preview failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_task"] != 0 {
		t.Fatal("preview must not create task")
	}
	mock.mu.Unlock()

	r = callTool(t, s, "create_task", map[string]any{
		"name": "采集任务", "cron_expr": "0 2 * * *", "confirm": true,
	})
	if r.IsError {
		t.Fatalf("create_task confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_task"] != 1 {
		t.Fatalf("create_task confirm should call once, got %d", mock.writeCalls["create_task"])
	}
	mock.mu.Unlock()

	// update_task：预览不写
	r = callTool(t, s, "update_task", map[string]any{"id": "t1", "enabled": false})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("update_task preview failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["update_task"] != 0 {
		t.Fatal("update_task preview must not write")
	}
	mock.mu.Unlock()

	r = callTool(t, s, "update_task", map[string]any{"id": "t1", "enabled": false, "confirm": true})
	if r.IsError {
		t.Fatalf("update_task confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["update_task"] != 1 {
		t.Fatalf("update_task confirm should call once, got %d", mock.writeCalls["update_task"])
	}
	mock.mu.Unlock()

	// delete_task：名称不匹配拒绝，匹配才删
	r = callTool(t, s, "delete_task", map[string]any{"id": "t1", "name": "错误名", "confirm": true})
	if !r.IsError {
		t.Fatalf("delete_task wrong name must reject: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["delete_task"] != 0 {
		t.Fatal("rejected delete_task must not call CMDB")
	}
	mock.mu.Unlock()

	r = callTool(t, s, "delete_task", map[string]any{"id": "t1", "name": "采集任务", "confirm": true})
	if r.IsError {
		t.Fatalf("delete_task confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if mock.writeCalls["delete_task"] != 1 {
		t.Fatalf("delete_task confirm should call once, got %d", mock.writeCalls["delete_task"])
	}
}

func TestModelWriteTools(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	// create_model：预览不写
	r := callTool(t, s, "create_model", map[string]any{"name": "新模型", "description": "d"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("create_model preview failed: %s", textOf(r))
	}

	// copy_model：预览不写，confirm 才写
	r = callTool(t, s, "copy_model", map[string]any{"id": "m1", "name": "复制模型"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("copy_model preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "copy_model", map[string]any{"id": "m1", "name": "复制模型", "confirm": true})
	if r.IsError {
		t.Fatalf("copy_model confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["copy_model"] != 1 {
		t.Fatalf("copy_model confirm should call once, got %d", mock.writeCalls["copy_model"])
	}
	mock.mu.Unlock()

	// delete_model：名称不匹配拒绝
	r = callTool(t, s, "delete_model", map[string]any{"id": "m1", "name": "错", "confirm": true})
	if !r.IsError {
		t.Fatalf("delete_model wrong name must reject: %s", textOf(r))
	}
}

func TestAssetWriteTools(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	// 主机预览中密码应被遮蔽
	r := callTool(t, s, "create_host", map[string]any{
		"name": "主机A", "ip_address": "1.2.3.4", "username": "root", "password": "secret123",
	})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("create_host preview failed: %s", textOf(r))
	}
	if strings.Contains(textOf(r), "secret123") {
		t.Fatalf("create_host preview must mask password: %s", textOf(r))
	}
	if !strings.Contains(textOf(r), `***`) {
		t.Fatalf("create_host preview should contain mask marker: %s", textOf(r))
	}

	// 图谱预览不写
	r = callTool(t, s, "create_graph", map[string]any{"name": "图谱B", "description": "d"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("create_graph preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "create_graph", map[string]any{"name": "图谱B", "confirm": true})
	if r.IsError {
		t.Fatalf("create_graph confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_graph"] != 1 {
		t.Fatalf("create_graph confirm should call once, got %d", mock.writeCalls["create_graph"])
	}
	mock.mu.Unlock()

	// 通知配置
	r = callTool(t, s, "create_notification_config", map[string]any{"config_type": "sms", "confirm": true})
	if r.IsError {
		t.Fatalf("create_notification_config confirm failed: %s", textOf(r))
	}

	// 数据校验规则：缺必填字段应报错
	r = callTool(t, s, "create_data_validity_rule", map[string]any{"name": "校验A"})
	if !r.IsError {
		t.Fatalf("create_data_validity_rule missing model_id/check_field must error: %s", textOf(r))
	}
	r = callTool(t, s, "create_data_validity_rule", map[string]any{
		"name": "校验A", "model_id": "m1", "check_field": "ip", "confirm": true,
	})
	if r.IsError {
		t.Fatalf("create_data_validity_rule confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_data_validity_rule"] != 1 {
		t.Fatalf("create_data_validity_rule confirm should call once, got %d", mock.writeCalls["create_data_validity_rule"])
	}
	mock.mu.Unlock()

	// IDC 删除：机房名称不匹配拒绝
	r = callTool(t, s, "delete_datacenter", map[string]any{"id": "dc1", "name": "错", "confirm": true})
	if !r.IsError {
		t.Fatalf("delete_datacenter wrong name must reject: %s", textOf(r))
	}
}

func TestRunTaskDangerTool(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	r := callTool(t, s, "run_task", map[string]any{"id": "t1"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("run_task preview failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["run_task"] != 0 {
		t.Fatal("run_task preview must not trigger execution")
	}
	mock.mu.Unlock()

	r = callTool(t, s, "run_task", map[string]any{"id": "t1", "confirm": true})
	if r.IsError {
		t.Fatalf("run_task confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if mock.writeCalls["run_task"] != 1 {
		t.Fatalf("run_task confirm should trigger once, got %d", mock.writeCalls["run_task"])
	}
}

func TestNewWriteToolsGatedByConfig(t *testing.T) {
	cfg := testConfig("http://127.0.0.1:1")
	cfg.AllowWrites = false
	cfg.AllowDanger = false
	c, _ := newCMDBClient(cfg)
	s := server.NewMCPServer("t", "1", server.WithToolCapabilities(true))
	names := registerTools(s, c, cfg)
	writeTools := []string{
		"create_model", "update_model", "delete_model", "copy_model",
		"create_task", "update_task", "delete_task",
		"create_datacenter", "update_datacenter", "delete_datacenter",
		"create_rack", "update_rack", "delete_rack",
		"create_machine", "update_machine", "delete_machine",
		"create_host", "update_host", "delete_host",
		"create_graph", "update_graph", "delete_graph",
		"create_topology", "update_topology", "delete_topology",
		"create_notification_config", "update_notification_config", "delete_notification_config",
		"create_data_validity_rule", "update_data_validity_rule", "delete_data_validity_rule",
		"run_task",
	}
	for _, n := range writeTools {
		for _, reg := range names {
			if reg == n {
				t.Fatalf("write tool %s registered in read-only mode", n)
			}
		}
	}
}

// TestNewModuleReadTools 覆盖四个新模块（用户/角色/权限、巡检/资产发现/异步/SSH/远程调试、
// 平台/系统配置、审批流）的只读工具，走真实 MCP 分发链路。
func TestNewModuleReadTools(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	readTools := map[string]map[string]any{
		// RBAC
		"list_users":                {},
		"get_user":                  {"id": "u1"},
		"get_user_roles":            {"id": "u1"},
		"get_user_permissions":      {"id": "u1"},
		"list_roles":                {},
		"get_role":                  {"id": "r1"},
		"get_role_permissions":      {"id": "r1"},
		"list_resource_permissions": {},
		"get_resource_permission":   {"id": "rp1"},
		"list_user_groups":          {},
		"get_user_group":            {"id": "g1"},
		"get_user_group_members":    {"id": "g1"},
		"get_user_group_roles":      {"id": "g1"},
		"list_data_scopes":          {},
		"get_data_scope":            {"id": "ds1"},
		"list_permissions":          {},
		"get_permission":            {"id": "p1"},
		// 巡检 / 资产发现 / 异步 / SSH / 远程调试
		"list_inspect_tasks":              {},
		"get_inspect_task":                {"id": "it1"},
		"get_host_inspect":                {"host_id": "h1"},
		"list_inspection_history":         {},
		"list_asset_discovery_categories": {},
		"list_async_jobs":                 {},
		"get_async_job":                   {"id": "j1"},
		"list_ssh_history":                {},
		"list_remote_debug_tasks":         {},
		"get_remote_debug_task":           {"id": "rd1"},
		"list_running_remote_debug_tasks": {},
		"list_remote_debug_history":       {},
		// 平台配置 / 系统配置 / 品牌图片
		"list_platform_configs":      {},
		"get_platform_config":        {"id": "pc1"},
		"get_platform_config_by_key": {"key": "k1"},
		"list_system_configs":        {},
		"get_system_config":          {"key": "brand"},
		"list_brand_images":          {},
		// 审批流
		"list_model_approvals": {},
		"get_model_approval":   {"id": "a1"},
	}
	for name, args := range readTools {
		r := callTool(t, s, name, args)
		if r.IsError {
			t.Fatalf("tool %s error: %s", name, textOf(r))
		}
		if textOf(r) == "" {
			t.Fatalf("tool %s returned empty", name)
		}
	}
}

// TestNewModuleWriteTools 验证四模块写工具的「预览 → confirm」两段式与删除名称拒绝。
func TestNewModuleWriteTools(t *testing.T) {
	mock := newMockCMDB()
	ts := httptest.NewServer(mock.handler(t))
	defer ts.Close()
	s, _ := newTestServer(t, testConfig(ts.URL), mock)

	// create_user：预览不写、密码遮蔽、confirm 才提交
	r := callTool(t, s, "create_user", map[string]any{
		"username": "alice", "password": "secret123",
	})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("create_user preview failed: %s", textOf(r))
	}
	if strings.Contains(textOf(r), "secret123") {
		t.Fatalf("create_user preview must mask password: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_user"] != 0 {
		t.Fatal("create_user preview must not write")
	}
	mock.mu.Unlock()
	r = callTool(t, s, "create_user", map[string]any{
		"username": "alice", "password": "secret123", "confirm": true,
	})
	if r.IsError {
		t.Fatalf("create_user confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_user"] != 1 {
		t.Fatalf("create_user confirm should call once, got %d", mock.writeCalls["create_user"])
	}
	mock.mu.Unlock()

	// update_user：预览不写，confirm 才写
	r = callTool(t, s, "update_user", map[string]any{"id": "u1", "fields": map[string]any{"email": "a@b"}})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("update_user preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "update_user", map[string]any{"id": "u1", "fields": map[string]any{"email": "a@b"}, "confirm": true})
	if r.IsError {
		t.Fatalf("update_user confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["update_user"] != 1 {
		t.Fatalf("update_user confirm should call once, got %d", mock.writeCalls["update_user"])
	}
	mock.mu.Unlock()

	// disable_user / reset_user_password：预览不写，confirm 才写
	r = callTool(t, s, "disable_user", map[string]any{"id": "u1"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("disable_user preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "disable_user", map[string]any{"id": "u1", "confirm": true})
	if r.IsError {
		t.Fatalf("disable_user confirm failed: %s", textOf(r))
	}
	r = callTool(t, s, "reset_user_password", map[string]any{
		"id": "u1", "new_password": "newpwd1", "confirm_password": "newpwd1",
	})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("reset_user_password preview failed: %s", textOf(r))
	}
	if strings.Contains(textOf(r), "newpwd1") {
		t.Fatalf("reset_user_password preview must mask password: %s", textOf(r))
	}
	r = callTool(t, s, "reset_user_password", map[string]any{
		"id": "u1", "new_password": "newpwd1", "confirm_password": "newpwd1", "confirm": true,
	})
	if r.IsError {
		t.Fatalf("reset_user_password confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["reset_user_password"] != 1 {
		t.Fatalf("reset_user_password confirm should call once, got %d", mock.writeCalls["reset_user_password"])
	}
	mock.mu.Unlock()

	// start_host_inspect：预览不写，confirm 才写
	r = callTool(t, s, "start_host_inspect", map[string]any{"host_id": "h1"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("start_host_inspect preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "start_host_inspect", map[string]any{"host_id": "h1", "confirm": true})
	if r.IsError {
		t.Fatalf("start_host_inspect confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["start_host_inspect"] != 1 {
		t.Fatalf("start_host_inspect confirm should call once, got %d", mock.writeCalls["start_host_inspect"])
	}
	mock.mu.Unlock()

	// cancel_host_inspect
	r = callTool(t, s, "cancel_host_inspect", map[string]any{"host_id": "h1", "confirm": true})
	if r.IsError {
		t.Fatalf("cancel_host_inspect failed: %s", textOf(r))
	}

	// create/update/delete_asset_discovery_category：删除名称不匹配拒绝
	r = callTool(t, s, "create_asset_discovery_category", map[string]any{"name": "分类B"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("create_asset_discovery_category preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "update_asset_discovery_category", map[string]any{"id": "ad1", "fields": map[string]any{"name": "分类A2"}})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("update_asset_discovery_category preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "delete_asset_discovery_category", map[string]any{"id": "ad1", "name": "错", "confirm": true})
	if !r.IsError {
		t.Fatalf("delete_asset_discovery_category wrong name must reject: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["delete_asset_discovery_category"] != 0 {
		t.Fatal("rejected delete must not call CMDB")
	}
	mock.mu.Unlock()
	r = callTool(t, s, "delete_asset_discovery_category", map[string]any{"id": "ad1", "name": "分类A", "confirm": true})
	if r.IsError {
		t.Fatalf("delete_asset_discovery_category confirm failed: %s", textOf(r))
	}

	// start_remote_debug / cancel_remote_debug_task
	r = callTool(t, s, "start_remote_debug", map[string]any{"host_ids": []string{"h1"}, "script_id": "s1"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("start_remote_debug preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "start_remote_debug", map[string]any{"host_ids": []string{"h1"}, "script_id": "s1", "confirm": true})
	if r.IsError {
		t.Fatalf("start_remote_debug confirm failed: %s", textOf(r))
	}
	r = callTool(t, s, "cancel_remote_debug_task", map[string]any{"id": "rd1", "confirm": true})
	if r.IsError {
		t.Fatalf("cancel_remote_debug_task failed: %s", textOf(r))
	}

	// create_platform_config：预览不写，confirm 才写
	r = callTool(t, s, "create_platform_config", map[string]any{"key": "k2", "value": "v2"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("create_platform_config preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "create_platform_config", map[string]any{"key": "k2", "value": "v2", "confirm": true})
	if r.IsError {
		t.Fatalf("create_platform_config confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_platform_config"] != 1 {
		t.Fatalf("create_platform_config confirm should call once, got %d", mock.writeCalls["create_platform_config"])
	}
	mock.mu.Unlock()

	// delete_platform_config：确认回传 key，不匹配拒绝
	r = callTool(t, s, "delete_platform_config", map[string]any{"id": "pc1", "key": "wrong", "confirm": true})
	if !r.IsError {
		t.Fatalf("delete_platform_config wrong key must reject: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["delete_platform_config"] != 0 {
		t.Fatal("rejected delete_platform_config must not call CMDB")
	}
	mock.mu.Unlock()
	r = callTool(t, s, "delete_platform_config", map[string]any{"id": "pc1", "key": "k1", "confirm": true})
	if r.IsError {
		t.Fatalf("delete_platform_config confirm failed: %s", textOf(r))
	}

	// update_system_config / reset_system_config
	r = callTool(t, s, "update_system_config", map[string]any{"key": "brand", "value": "NewCMDB"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("update_system_config preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "update_system_config", map[string]any{"key": "brand", "value": "NewCMDB", "confirm": true})
	if r.IsError {
		t.Fatalf("update_system_config confirm failed: %s", textOf(r))
	}
	r = callTool(t, s, "reset_system_config", map[string]any{"key": "brand"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("reset_system_config preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "reset_system_config", map[string]any{"key": "brand", "confirm": true})
	if r.IsError {
		t.Fatalf("reset_system_config confirm failed: %s", textOf(r))
	}

	// create_model_approval：预览不写，confirm 才写
	r = callTool(t, s, "create_model_approval", map[string]any{
		"instance_id": "i1", "change_type": "update",
	})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("create_model_approval preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "create_model_approval", map[string]any{
		"instance_id": "i1", "change_type": "update", "confirm": true,
	})
	if r.IsError {
		t.Fatalf("create_model_approval confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["create_model_approval"] != 1 {
		t.Fatalf("create_model_approval confirm should call once, got %d", mock.writeCalls["create_model_approval"])
	}
	mock.mu.Unlock()

	// approve_model_approval：预览不写，confirm 才写
	r = callTool(t, s, "approve_model_approval", map[string]any{"id": "a1", "approved": true, "comment": "ok"})
	if r.IsError || !strings.Contains(textOf(r), "preview") {
		t.Fatalf("approve_model_approval preview failed: %s", textOf(r))
	}
	r = callTool(t, s, "approve_model_approval", map[string]any{"id": "a1", "approved": true, "comment": "ok", "confirm": true})
	if r.IsError {
		t.Fatalf("approve_model_approval confirm failed: %s", textOf(r))
	}
	mock.mu.Lock()
	if mock.writeCalls["approve_model_approval"] != 1 {
		t.Fatalf("approve_model_approval confirm should call once, got %d", mock.writeCalls["approve_model_approval"])
	}
	mock.mu.Unlock()
}
