package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type AssetDiscoveryCategory struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Logo        string `json:"logo"`
	Description string `json:"description"`
	UserID      string `json:"user_id"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// @Summary      获取资产发现分类列表
// @Description  获取所有资产发现分类
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any  "items: []map[string]any"
// @Router       /asset-discovery-categories [get]
func ListAssetDiscoveryCategories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	rows, err := DB.QueryContext(ctx,
		`SELECT id, name, COALESCE(logo,'🔍'), COALESCE(description,''), user_id, created_at, updated_at
		 FROM asset_discovery_categories ORDER BY created_at DESC`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	var items []AssetDiscoveryCategory
	for rows.Next() {
		var c AssetDiscoveryCategory
		if err := rows.Scan(&c.ID, &c.Name, &c.Logo, &c.Description, &c.UserID, &c.CreatedAt, &c.UpdatedAt); err != nil {
			JsonError(w, err.Error(), 500)
			return
		}
		items = append(items, c)
	}
	JsonOK(w, items)
}

// @Summary      创建资产发现分类
// @Description  创建新的资产发现分类
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Router       /asset-discovery-categories [post]
func CreateAssetDiscoveryCategory(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		Name        string `json:"name"`
		Logo        string `json:"logo"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		JsonError(w, "name is required", 400)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	id := uuid.New().String()
	_, err := DB.ExecContext(r.Context(),
		`INSERT INTO asset_discovery_categories (id, name, logo, description, user_id, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		id, body.Name, body.Logo, body.Description, userID, now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, AssetDiscoveryCategory{
		ID: id, Name: body.Name, Logo: body.Logo, Description: body.Description,
		UserID: userID, CreatedAt: now, UpdatedAt: now,
	})
}

// @Summary      更新资产发现分类
// @Description  更新已有的资产发现分类
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Category ID"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Router       /asset-discovery-categories/{id} [put]
func UpdateAssetDiscoveryCategory(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Name        string `json:"name"`
		Logo        string `json:"logo"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if body.Name == "" {
		JsonError(w, "name is required", 400)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	result, err := DB.ExecContext(r.Context(),
		`UPDATE asset_discovery_categories SET name=$1, logo=$2, description=$3, updated_at=$4 WHERE id=$5`,
		body.Name, body.Logo, body.Description, now, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "not found", 404)
		return
	}
	JsonOK(w, map[string]string{"status": "ok"})
}

// @Summary      删除资产发现分类
// @Description  根据ID删除资产发现分类
// @Tags         资产发现
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Category ID"
// @Success      200  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /asset-discovery-categories/{id} [delete]
func DeleteAssetDiscoveryCategory(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var refCount int
	if err := DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) FROM asserts_find WHERE data_source_config LIKE '%"category_id":"' || $1 || '"%'`, id).Scan(&refCount); err != nil {
		JsonError(w, fmt.Sprintf("查询引用计数失败: %v", err), 500)
		return
	}
	if refCount > 0 {
		JsonError(w, "该分类下存在发现配置，无法删除", 400)
		return
	}

	result, err := DB.ExecContext(r.Context(), `DELETE FROM asset_discovery_categories WHERE id=$1`, id)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		JsonError(w, "not found", 404)
		return
	}
	JsonOK(w, map[string]string{"status": "ok"})
}

type AssetDiscoveryCategorySeed struct {
	ID          string
	Name        string
	Logo        string
	Description string
}

func SeedDefaultAssetDiscoveryCategories(categories []AssetDiscoveryCategorySeed) {
	if len(categories) == 0 {
		return
	}
	var count int
	err := DB.QueryRow(`SELECT COUNT(*) FROM asset_discovery_categories`).Scan(&count)
	if err != nil || count > 0 {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, d := range categories {
		logo := resolveLogo(d.Logo)
		_, err := DB.Exec(
			`INSERT INTO asset_discovery_categories (id, name, logo, description, user_id, created_at, updated_at) VALUES ($1,$2,$3,$4,'system',$5,$5)`,
			d.ID, d.Name, logo, d.Description, now)
		if err != nil {
			log.Printf("seed category %s: %v", d.Name, err)
		}
	}
	log.Printf("已从配置文件初始化 %d 个资产发现分类", len(categories))
}

func resolveLogo(logo string) string {
	if logo == "" || strings.HasPrefix(logo, "data:image/") {
		return logo
	}
	paths := []string{logo}
	if strings.HasPrefix(logo, "./") {
		paths = append(paths, filepath.Join("..", logo))
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		ext := filepath.Ext(p)
		mimeType := mime.TypeByExtension(ext)
		if mimeType == "" {
			mimeType = "image/png"
		}
		return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
	}
	return logo
}
