package inspection

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// @Summary      获取检查模板列表
// @Description  获取所有检查模板
// @Tags         检查模板
// @Accept       json
// @Produce      json
// @Param        category  query  string  false  "分类"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection/templates [get]
func listTemplates(w http.ResponseWriter, r *http.Request) {
	category := r.URL.Query().Get("category")

	q := `SELECT id, name, description, category, icon, checks, created_by, created_at, updated_at FROM inspection_templates WHERE 1=1`
	var args []any
	n := 1
	if category != "" {
		q += ` AND category=$` + itoa(n)
		args = append(args, category)
		n++
	}
	q += ` ORDER BY created_at DESC`

	rows, err := db.Query(q, args...)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []InspectionTemplate
	for rows.Next() {
		var t InspectionTemplate
		var checksJSON []byte
		var createdAt, updatedAt time.Time
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Category, &t.Icon, &checksJSON, &t.CreatedBy, &createdAt, &updatedAt); err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		json.Unmarshal(checksJSON, &t.Checks)
		if t.Checks == nil {
			t.Checks = []CheckItem{}
		}
		t.CreatedAt = createdAt.Format("2006-01-02 15:04:05")
		t.UpdatedAt = updatedAt.Format("2006-01-02 15:04:05")
		items = append(items, t)
	}
	if items == nil {
		items = []InspectionTemplate{}
	}
	jsonResult(w, map[string]any{"templates": items})
}

// @Summary      创建检查模板
// @Description  创建一条新的检查模板
// @Tags         检查模板
// @Accept       json
// @Produce      json
// @Param        body  body  InspectionTemplate  true  "检查模板"
// @Success      200  {object}  InspectionTemplate
// @Failure      500  {object}  map[string]string
// @Router       /inspection/templates [post]
func createTemplate(w http.ResponseWriter, r *http.Request) {
	var t InspectionTemplate
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		jsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if t.Name == "" {
		jsonError(w, "name is required", 400)
		return
	}
	if t.Checks == nil {
		t.Checks = []CheckItem{}
	}
	if t.Category == "" {
		t.Category = "custom"
	}
	if t.Icon == "" {
		t.Icon = "bi bi-file-code"
	}
	t.ID = uuid.New().String()

	checksJSON, _ := json.Marshal(t.Checks)
	_, err := db.Exec(
		`INSERT INTO inspection_templates (id, name, description, category, icon, checks, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		t.ID, t.Name, t.Description, t.Category, t.Icon, checksJSON, t.CreatedBy,
	)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	t.CreatedAt = nowStr()
	t.UpdatedAt = nowStr()
	jsonResult(w, t)
}

// @Summary      更新检查模板
// @Description  更新一条检查模板
// @Tags         检查模板
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "模板ID"
// @Param        body  body  InspectionTemplate  true  "检查模板"
// @Success      200  {object}  InspectionTemplate
// @Failure      500  {object}  map[string]string
// @Router       /inspection/templates/{id} [put]
func updateTemplate(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var t InspectionTemplate
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		jsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if t.Name == "" {
		jsonError(w, "name is required", 400)
		return
	}
	if t.Checks == nil {
		t.Checks = []CheckItem{}
	}

	checksJSON, _ := json.Marshal(t.Checks)
	_, err := db.Exec(
		`UPDATE inspection_templates SET name=$1, description=$2, icon=$3, checks=$4, updated_at=NOW() WHERE id=$5`,
		t.Name, t.Description, t.Icon, checksJSON, id,
	)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	var createdAt, updatedAt time.Time
	err = db.QueryRow(
		`SELECT id, name, description, category, icon, checks, created_by, created_at, updated_at FROM inspection_templates WHERE id=$1`, id,
	).Scan(&t.ID, &t.Name, &t.Description, &t.Category, &t.Icon, &checksJSON, &t.CreatedBy, &createdAt, &updatedAt)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	json.Unmarshal(checksJSON, &t.Checks)
	t.CreatedAt = createdAt.Format("2006-01-02 15:04:05")
	t.UpdatedAt = updatedAt.Format("2006-01-02 15:04:05")
	jsonResult(w, t)
}

// @Summary      删除检查模板
// @Description  根据模板ID删除检查模板
// @Tags         检查模板
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "模板ID"
// @Success      200  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/templates/{id} [delete]
func deleteTemplate(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := db.Exec(`DELETE FROM inspection_templates WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]string{"message": "deleted"})
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

var presetTemplates = []InspectionTemplate{
	{
		ID: "preset-web", Name: "Web 服务器", Description: "适用于 Nginx/Apache/Tomcat 等 Web 服务器的巡检模板",
		Category: "preset", Icon: "bi bi-globe",
		Checks: []CheckItem{
			{Name: "Nginx 进程", Command: "ps aux | grep nginx | grep -v grep | wc -l"},
			{Name: "HTTP 响应", Command: `curl -s -o /dev/null -w "%{http_code}" http://localhost:80`},
			{Name: "TCP 连接数", Command: `ss -tna | grep -c ":80\|:443"`},
			{Name: "访问日志", Command: `tail -100 /var/log/nginx/access.log | awk '{print $9}' | sort | uniq -c | sort -rn`},
			{Name: "错误日志", Command: `tail -50 /var/log/nginx/error.log 2>/dev/null || echo "无错误日志"`},
		},
	},
	{
		ID: "preset-db", Name: "数据库服务器", Description: "适用于 MySQL/PostgreSQL/Redis 等数据库的巡检模板",
		Category: "preset", Icon: "bi bi-database",
		Checks: []CheckItem{
			{Name: "MySQL 进程", Command: "ps aux | grep mysqld | grep -v grep | wc -l"},
			{Name: "连接数", Command: `mysql -e "SHOW STATUS LIKE 'Threads_connected'" 2>/dev/null | awk 'NR==2{print $2}'`},
			{Name: "慢查询", Command: `mysql -e "SHOW GLOBAL STATUS LIKE 'Slow_queries'" 2>/dev/null | awk 'NR==2{print $2}'`},
			{Name: "主从状态", Command: `mysql -e "SHOW SLAVE STATUS\G" 2>/dev/null | grep -E "Slave_IO_Running|Slave_SQL_Running"`},
			{Name: "Redis 内存", Command: "redis-cli INFO memory 2>/dev/null | grep used_memory_human || echo \"redis 未运行\""},
		},
	},
	{
		ID: "preset-net", Name: "网络设备", Description: "适用于交换机/路由器等网络设备的巡检模板",
		Category: "preset", Icon: "bi bi-diagram-3",
		Checks: []CheckItem{
			{Name: "延迟测试", Command: `ping -c 4 8.8.8.8 | tail -1 | awk '{print $4}' | cut -d/ -f2`},
			{Name: "丢包率", Command: `ping -c 10 -q 8.8.8.8 | grep -oP "\d+%" || echo "0%"`},
			{Name: "端口状态", Command: `ss -tln | grep -E ":(22|80|443|3306|6379)" | awk '{print $4}'`},
			{Name: "路由表", Command: "ip route | head -20"},
			{Name: "接口流量", Command: `cat /proc/net/dev | awk 'NR>2{print $1, $2/1024/1024 "MB", $10/1024/1024 "MB"}'`},
		},
	},
	{
		ID: "preset-mw", Name: "中间件", Description: "适用于 RabbitMQ/Kafka/Zookeeper 等中间件的巡检模板",
		Category: "preset", Icon: "bi bi-boxes",
		Checks: []CheckItem{
			{Name: "RabbitMQ 队列", Command: "rabbitmqctl list_queues 2>/dev/null | head -20 || echo \"rabbitmq 未运行\""},
			{Name: "Kafka 分区", Command: "kafka-topics.sh --describe --topic test --bootstrap-server localhost:9092 2>/dev/null | head -10 || echo \"kafka 未运行\""},
			{Name: "Zookeeper 状态", Command: "echo stat | nc localhost 2181 2>/dev/null | head -10 || echo \"zookeeper 未运行\""},
			{Name: "磁盘 I/O", Command: "iostat -x 1 3 | tail -20"},
			{Name: "Java 进程", Command: "ps aux | grep java | grep -v grep | awk '{print $2, $11}'"},
		},
	},
}

func SeedPresetTemplates() error {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM inspection_templates WHERE category='preset'`).Scan(&count)
	if err != nil {
		return fmt.Errorf("count preset templates: %w", err)
	}
	if count > 0 {
		return nil
	}

	for _, t := range presetTemplates {
		checksJSON, _ := json.Marshal(t.Checks)
		_, err := db.Exec(
			`INSERT INTO inspection_templates (id, name, description, category, icon, checks) VALUES ($1, $2, $3, $4, $5, $6)`,
			t.ID, t.Name, t.Description, t.Category, t.Icon, checksJSON,
		)
		if err != nil {
			return fmt.Errorf("seed template %s: %w", t.ID, err)
		}
	}
	return nil
}
