package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type HostRecord struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	HostType         string `json:"host_type"`
	IPAddress        string `json:"ip_address"`
	Port             int    `json:"port"`
	Username         string `json:"username"`
	AuthType         string `json:"auth_type"`
	HasPassword      bool   `json:"has_password"`
	HasPrivateKey    bool   `json:"has_private_key"`
	HasKeyPassphrase bool   `json:"has_key_passphrase"`
	Tags             string `json:"tags"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

// @Summary      获取主机列表
// @Description  分页获取主机列表
// @Tags         主机管理
// @Produce      json
// @Param        page      query  int  false  "Page number (default 1)"
// @Param        per_page  query  int  false  "Items per page (default 5, max 500)"
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /hosts [get]
func ListHosts(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	// 上限 500：主机管理分页可选到「每页 100 条」，此前的 50 上限会把请求静默打回每页 5 条
	if perPage < 1 || perPage > 500 {
		perPage = 5
	}
	ipFilter := r.URL.Query().Get("ip")
	hostTypeFilter := r.URL.Query().Get("host_type")

	whereClause := ""
	var queryArgs []any
	argIdx := 0

	if ipFilter != "" {
		argIdx = 1
		whereClause = " WHERE ip_address = $1"
		queryArgs = append(queryArgs, ipFilter)
	}

	if hostTypeFilter != "" {
		types := strings.Split(hostTypeFilter, ",")
		placeholders := make([]string, len(types))
		for i, t := range types {
			placeholders[i] = "$" + strconv.Itoa(argIdx+i+1)
			queryArgs = append(queryArgs, strings.TrimSpace(t))
		}
		if whereClause == "" {
			whereClause = " WHERE host_type IN (" + strings.Join(placeholders, ",") + ")"
		} else {
			whereClause += " AND host_type IN (" + strings.Join(placeholders, ",") + ")"
		}
		argIdx += len(types)
	}

	var total int
	countQuery := "SELECT COUNT(*) FROM hosts" + whereClause
	DB.QueryRowContext(r.Context(), countQuery, queryArgs...).Scan(&total)

	offset := (page - 1) * perPage
	limitIdx := argIdx + 1
	offsetIdx := argIdx + 2
	dataQuery := fmt.Sprintf(
		`SELECT id, name, COALESCE(host_type,'linux'), ip_address, port, username, auth_type, password, private_key, COALESCE(key_passphrase,''), tags, created_at, updated_at
		FROM hosts%s ORDER BY created_at DESC LIMIT $%d OFFSET $%d`,
		whereClause, limitIdx, offsetIdx)
	queryArgs = append(queryArgs, perPage, offset)
	rows, err := DB.QueryContext(r.Context(), dataQuery, queryArgs...)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	type hostRow struct {
		ID            string
		Name          string
		HostType      string
		IPAddress     string
		Port          int
		Username      string
		AuthType      string
		Password      string
		PrivateKey    string
		KeyPassphrase string
		Tags          string
		CreatedAt     string
		UpdatedAt     string
	}

	var hosts []HostRecord
	for rows.Next() {
		var h hostRow
		if err := rows.Scan(&h.ID, &h.Name, &h.HostType, &h.IPAddress, &h.Port, &h.Username, &h.AuthType,
			&h.Password, &h.PrivateKey, &h.KeyPassphrase, &h.Tags, &h.CreatedAt, &h.UpdatedAt); err != nil {
			continue
		}
		hosts = append(hosts, HostRecord{
			ID:               h.ID,
			Name:             h.Name,
			HostType:         h.HostType,
			IPAddress:        h.IPAddress,
			Port:             h.Port,
			Username:         h.Username,
			AuthType:         h.AuthType,
			HasPassword:      h.Password != "",
			HasPrivateKey:    h.PrivateKey != "",
			HasKeyPassphrase: h.KeyPassphrase != "",
			Tags:             h.Tags,
			CreatedAt:        h.CreatedAt,
			UpdatedAt:        h.UpdatedAt,
		})
	}
	if hosts == nil {
		hosts = []HostRecord{}
	}

	pages := total / perPage
	if total%perPage > 0 {
		pages++
	}

	JsonOK(w, map[string]any{
		"hosts":    hosts,
		"total":    total,
		"page":     page,
		"per_page": perPage,
		"pages":    pages,
	})
}

// @Summary      获取主机详情
// @Description  根据ID获取主机信息
// @Tags         主机管理
// @Produce      json
// @Param        id   path  string  true  "Host ID"
// @Success      200  {object}  HostRecord
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /hosts/{id} [get]
func GetHost(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var h struct {
		ID, Name, HostType, IPAddress, Username, AuthType, Password, PrivateKey, KeyPassphrase, Tags, CreatedAt, UpdatedAt string
		Port                                                                                                               int
	}
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, name, COALESCE(host_type,'linux'), ip_address, port, username, auth_type, password, private_key, COALESCE(key_passphrase,''), tags, created_at, updated_at
		FROM hosts WHERE id=$1`, id).
		Scan(&h.ID, &h.Name, &h.HostType, &h.IPAddress, &h.Port, &h.Username, &h.AuthType,
			&h.Password, &h.PrivateKey, &h.KeyPassphrase, &h.Tags, &h.CreatedAt, &h.UpdatedAt)
	if err != nil {
		JsonError(w, "主机不存在", 404)
		return
	}
	JsonOK(w, HostRecord{
		ID:               h.ID,
		Name:             h.Name,
		HostType:         h.HostType,
		IPAddress:        h.IPAddress,
		Port:             h.Port,
		Username:         h.Username,
		AuthType:         h.AuthType,
		HasPassword:      h.Password != "",
		HasPrivateKey:    h.PrivateKey != "",
		HasKeyPassphrase: h.KeyPassphrase != "",
		Tags:             h.Tags,
		CreatedAt:        h.CreatedAt,
		UpdatedAt:        h.UpdatedAt,
	})
}

// @Summary      获取所有主机标签
// @Description  获取所有主机中的去重标签列表
// @Tags         主机管理
// @Produce      json
// @Success      200  {object}  map[string][]string
// @Failure      500  {object}  map[string]string
// @Router       /hosts/tags [get]
func ListHostTags(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.QueryContext(r.Context(), `SELECT DISTINCT tags FROM hosts WHERE tags != '' AND tags IS NOT NULL`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	tagSet := make(map[string]struct{})
	for rows.Next() {
		var tags string
		if err := rows.Scan(&tags); err != nil {
			continue
		}
		for _, t := range strings.Split(tags, ",") {
			t = strings.TrimSpace(t)
			if t != "" {
				tagSet[t] = struct{}{}
			}
		}
	}

	var allTags []string
	for t := range tagSet {
		allTags = append(allTags, t)
	}
	sort.Strings(allTags)

	JsonOK(w, map[string]interface{}{
		"tags": allTags,
	})
}

// @Summary      获取主机凭证
// @Description  获取主机的实际密码和私钥（仅限内部使用）
// @Tags         主机管理
// @Produce      json
// @Param        id   path  string  true  "Host ID"
// @Success      200  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /hosts/{id}/credentials [get]
func GetHostCredentials(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var h struct {
		ID, Name, IPAddress, Username, AuthType, Password, PrivateKey, KeyPassphrase string
		Port                                                                         int
	}
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, name, ip_address, port, username, auth_type, password, private_key, COALESCE(key_passphrase,'')
		FROM hosts WHERE id=$1`, id).
		Scan(&h.ID, &h.Name, &h.IPAddress, &h.Port, &h.Username, &h.AuthType,
			&h.Password, &h.PrivateKey, &h.KeyPassphrase)
	if err != nil {
		JsonError(w, "主机不存在", 404)
		return
	}
	decryptedKey, _ := decryptPrivateKey(h.PrivateKey)
	JsonOK(w, map[string]any{
		"id":             h.ID,
		"name":           h.Name,
		"ip_address":     h.IPAddress,
		"port":           h.Port,
		"username":       h.Username,
		"auth_type":      h.AuthType,
		"password":       h.Password,
		"private_key":    decryptedKey,
		"key_passphrase": h.KeyPassphrase,
	})
}

// @Summary      创建主机
// @Description  创建一个新的主机记录
// @Tags         主机管理
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Host data"
// @Success      201   {object}  HostRecord
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /hosts [post]
func CreateHost(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name          string `json:"name"`
		HostType      string `json:"host_type"`
		IPAddress     string `json:"ip_address"`
		Port          int    `json:"port"`
		Username      string `json:"username"`
		AuthType      string `json:"auth_type"`
		Password      string `json:"password"`
		PrivateKey    string `json:"private_key"`
		KeyPassphrase string `json:"key_passphrase"`
		Tags          string `json:"tags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	if body.Name == "" {
		JsonError(w, "主机名称不能为空", 400)
		return
	}
	if body.IPAddress == "" {
		JsonError(w, "IP地址不能为空", 400)
		return
	}
	if body.Username == "" {
		JsonError(w, "用户名不能为空", 400)
		return
	}
	if body.Port == 0 {
		body.Port = 22
	}
	if body.AuthType == "" {
		body.AuthType = "password"
	}
	if body.HostType == "" {
		body.HostType = "linux"
	}

	encKey, _ := encryptPrivateKey(body.PrivateKey)

	id := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO hosts (id, name, host_type, ip_address, port, username, auth_type, password, private_key, key_passphrase, tags, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		id, body.Name, body.HostType, body.IPAddress, body.Port, body.Username, body.AuthType,
		body.Password, encKey, body.KeyPassphrase, body.Tags, now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	w.WriteHeader(201)
	json.NewEncoder(w).Encode(HostRecord{
		ID:               id,
		Name:             body.Name,
		HostType:         body.HostType,
		IPAddress:        body.IPAddress,
		Port:             body.Port,
		Username:         body.Username,
		AuthType:         body.AuthType,
		HasPassword:      body.Password != "",
		HasPrivateKey:    body.PrivateKey != "",
		HasKeyPassphrase: body.KeyPassphrase != "",
		Tags:             body.Tags,
		CreatedAt:        now,
		UpdatedAt:        now,
	})
}

// @Summary      更新主机
// @Description  更新主机信息
// @Tags         主机管理
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Host ID"
// @Param        body  body  object  true  "Updated host data"
// @Success      200   {object}  HostRecord
// @Failure      404   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /hosts/{id} [put]
func UpdateHost(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	// Check existence
	var exists int
	DB.QueryRowContext(r.Context(), `SELECT 1 FROM hosts WHERE id=$1`, id).Scan(&exists)
	if exists == 0 {
		JsonError(w, "主机不存在", 404)
		return
	}

	var body struct {
		Name          string `json:"name"`
		HostType      string `json:"host_type"`
		IPAddress     string `json:"ip_address"`
		Port          int    `json:"port"`
		Username      string `json:"username"`
		AuthType      string `json:"auth_type"`
		Password      string `json:"password"`
		PrivateKey    string `json:"private_key"`
		KeyPassphrase string `json:"key_passphrase"`
		Tags          string `json:"tags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	// Fetch current values
	var cur struct {
		Name, HostType, IPAddress, Username, AuthType, Password, PrivateKey, KeyPassphrase, Tags, CreatedAt string
		Port                                                                                                int
	}
	DB.QueryRowContext(r.Context(),
		`SELECT name, COALESCE(host_type,'linux'), ip_address, port, username, auth_type, password, private_key, COALESCE(key_passphrase,''), tags, created_at FROM hosts WHERE id=$1`, id).
		Scan(&cur.Name, &cur.HostType, &cur.IPAddress, &cur.Port, &cur.Username, &cur.AuthType, &cur.Password, &cur.PrivateKey, &cur.KeyPassphrase, &cur.Tags, &cur.CreatedAt)

	if body.Name != "" {
		cur.Name = body.Name
	}
	if body.HostType != "" {
		cur.HostType = body.HostType
	}
	if body.IPAddress != "" {
		cur.IPAddress = body.IPAddress
	}
	if body.Port != 0 {
		cur.Port = body.Port
	}
	if body.Username != "" {
		cur.Username = body.Username
	}
	if body.AuthType != "" {
		cur.AuthType = body.AuthType
	}
	if body.Password != "" {
		cur.Password = body.Password
	}
	if body.PrivateKey != "" {
		encKey, _ := encryptPrivateKey(body.PrivateKey)
		cur.PrivateKey = encKey
	}
	if body.KeyPassphrase != "" {
		cur.KeyPassphrase = body.KeyPassphrase
	} else if body.KeyPassphrase == "" && body.PrivateKey == "" {
		// passphrase can only be cleared explicitly
	} else if body.PrivateKey != "" {
		cur.KeyPassphrase = body.KeyPassphrase // update along with new key
	}
	if body.Tags != "" {
		cur.Tags = body.Tags
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err := DB.ExecContext(r.Context(),
		`UPDATE hosts SET name=$1, host_type=$2, ip_address=$3, port=$4, username=$5, auth_type=$6, password=$7, private_key=$8, key_passphrase=$9, tags=$10, updated_at=$11 WHERE id=$12`,
		cur.Name, cur.HostType, cur.IPAddress, cur.Port, cur.Username, cur.AuthType, cur.Password, cur.PrivateKey, cur.KeyPassphrase, cur.Tags, now, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}

	JsonOK(w, HostRecord{
		ID:               id,
		Name:             cur.Name,
		HostType:         cur.HostType,
		IPAddress:        cur.IPAddress,
		Port:             cur.Port,
		Username:         cur.Username,
		AuthType:         cur.AuthType,
		HasPassword:      cur.Password != "",
		HasPrivateKey:    cur.PrivateKey != "",
		HasKeyPassphrase: cur.KeyPassphrase != "",
		Tags:             cur.Tags,
		CreatedAt:        cur.CreatedAt,
		UpdatedAt:        now,
	})
}

// @Summary      删除主机
// @Description  根据ID删除主机
// @Tags         主机管理
// @Produce      json
// @Param        id   path  string  true  "Host ID"
// @Success      200  {object}  map[string]any
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /hosts/{id} [delete]
func DeleteHost(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	result, err := DB.ExecContext(r.Context(), `DELETE FROM hosts WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "主机不存在", 404)
		return
	}
	JsonOK(w, map[string]any{"success": true})
}
