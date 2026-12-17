package handlers

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const passwordCipherPrefix = "pwd256gcm:"

// passwordCipherKey 返回密码管理专用的 32 字节 AES 密钥。
// 优先使用配置中的合法 32 字节 base64 密钥；若未配置或格式非法，
// 则对配置值（或固定应用标识）做 SHA-256 派生，保证密码始终以密文落库。
func passwordCipherKey() []byte {
	if decoded, err := base64.StdEncoding.DecodeString(EncryptionKey); err == nil && len(decoded) == 32 {
		return decoded
	}
	sum := sha256.Sum256([]byte("fastcmdb-password-store|" + EncryptionKey))
	return sum[:]
}

func passwordEncrypt(plaintext string) (string, error) {
	block, err := aes.NewCipher(passwordCipherKey())
	if err != nil {
		return "", err
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aesGCM.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := aesGCM.Seal(nonce, nonce, []byte(plaintext), nil)
	return passwordCipherPrefix + base64.StdEncoding.EncodeToString(ciphertext), nil
}

func passwordDecrypt(cipherB64 string) (string, error) {
	if !strings.HasPrefix(cipherB64, passwordCipherPrefix) {
		return "", errors.New("invalid password ciphertext")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(cipherB64, passwordCipherPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(passwordCipherKey())
	if err != nil {
		return "", err
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonceSize := aesGCM.NonceSize()
	if len(data) < nonceSize {
		return "", errors.New("ciphertext too short")
	}
	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	plaintext, err := aesGCM.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

// PasswordEntry 是密码管理中的一条密钥记录。
// Key（Name）为密码名称，Value（CipherValue）为加密后的密码明文，
// 接口永远不返回明文或密文，只在列表中回显掩码。
type PasswordEntry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ValueMasked string `json:"value_masked"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

const passwordMaskedValue = "••••••••"

// InitPasswordsTable 确保密码管理表存在（首次启动服务时自动初始化）。
func InitPasswordsTable() error {
	_, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS password_entries (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			cipher_value TEXT NOT NULL,
			description TEXT DEFAULT '',
			created_by TEXT DEFAULT 'system',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create password_entries: %w", err)
	}
	DB.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_password_entries_name ON password_entries(name)`)
	return nil
}

// ListPasswordEntries GET /api/password-entries
// 仅返回密码名称与掩码，绝不返回明文。
func ListPasswordEntries(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`
		SELECT id, name, COALESCE(description,''), COALESCE(created_by,'system'),
		       COALESCE(to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
		       COALESCE(to_char(updated_at, 'YYYY-MM-DD HH24:MI:SS'), '')
		FROM password_entries ORDER BY name ASC`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []PasswordEntry
	for rows.Next() {
		var p PasswordEntry
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt); err != nil {
			continue
		}
		p.ValueMasked = passwordMaskedValue
		items = append(items, p)
	}
	if items == nil {
		items = []PasswordEntry{}
	}
	JsonOK(w, map[string]any{"items": items})
}

// CreatePasswordEntry POST /api/password-entries
func CreatePasswordEntry(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Value       string `json:"value"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		JsonError(w, "密码名称必填", 400)
		return
	}
	if body.Value == "" {
		JsonError(w, "密码内容必填", 400)
		return
	}

	var exists int
	DB.QueryRow(`SELECT COUNT(*) FROM password_entries WHERE name=$1`, body.Name).Scan(&exists)
	if exists > 0 {
		JsonError(w, "密码名称已存在", 409)
		return
	}

	cipher, err := passwordEncrypt(body.Value)
	if err != nil {
		JsonError(w, "加密失败: "+err.Error(), 500)
		return
	}

	createdBy := GetUsername(r)
	if createdBy == "" {
		createdBy = "system"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	id := uuid.New().String()
	_, err = DB.Exec(
		`INSERT INTO password_entries (id, name, cipher_value, description, created_by, created_at, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		id, body.Name, cipher, body.Description, createdBy, now, now)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"id": id, "message": "创建成功"})
}

// UpdatePasswordEntry PUT /api/password-entries/{id}
// value 为空表示不修改原密码。
func UpdatePasswordEntry(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Name        *string `json:"name"`
		Value       *string `json:"value"`
		Description *string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}

	var sets []string
	var args []any
	n := 1
	if body.Name != nil {
		name := strings.TrimSpace(*body.Name)
		if name == "" {
			JsonError(w, "密码名称不能为空", 400)
			return
		}
		var exists int
		DB.QueryRow(`SELECT COUNT(*) FROM password_entries WHERE name=$1 AND id<>$2`, name, id).Scan(&exists)
		if exists > 0 {
			JsonError(w, "密码名称已存在", 409)
			return
		}
		sets = append(sets, fmt.Sprintf("name=$%d", n))
		args = append(args, name)
		n++
	}
	if body.Value != nil && *body.Value != "" {
		cipher, err := passwordEncrypt(*body.Value)
		if err != nil {
			JsonError(w, "加密失败: "+err.Error(), 500)
			return
		}
		sets = append(sets, fmt.Sprintf("cipher_value=$%d", n))
		args = append(args, cipher)
		n++
	}
	if body.Description != nil {
		sets = append(sets, fmt.Sprintf("description=$%d", n))
		args = append(args, *body.Description)
		n++
	}
	if len(sets) == 0 {
		JsonError(w, "没有需要更新的字段", 400)
		return
	}
	sets = append(sets, fmt.Sprintf("updated_at=$%d", n))
	args = append(args, time.Now().UTC().Format(time.RFC3339))
	n++
	args = append(args, id)
	q := `UPDATE password_entries SET ` + strings.Join(sets, ", ") + fmt.Sprintf(` WHERE id=$%d`, n)
	if _, err := DB.Exec(q, args...); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]string{"message": "更新成功"})
}

// DeletePasswordEntry DELETE /api/password-entries/{id}
func DeletePasswordEntry(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if _, err := DB.Exec(`DELETE FROM password_entries WHERE id=$1`, id); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]string{"message": "已删除"})
}

// passwordBindingParam 是工具入参定义中与密码绑定相关的字段。
// 入参定义仍以 JSON 数组形式存储于 scripts.input_params，
// 绑定密码时写入 password_id（以及便于展示的 password_name）。
type passwordBindingParam struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	PasswordID   string `json:"password_id"`
	PasswordName string `json:"password_name"`
}

// ApplyPasswordBindings 在工具执行前，把入参中绑定了密码管理记录的参数
// 解析为解密后的明文并注入 input。客户端传入的同名值会被覆盖，
// 从而保证工具执行链路中不会出现人工填写的明文密码。
func ApplyPasswordBindings(ctx context.Context, scriptID string, input map[string]any) map[string]any {
	if input == nil {
		input = map[string]any{}
	}
	scriptID = strings.TrimSpace(scriptID)
	if scriptID == "" {
		return input
	}
	var raw string
	if err := DB.QueryRowContext(ctx, `SELECT COALESCE(input_params,'[]') FROM scripts WHERE id=$1`, scriptID).Scan(&raw); err != nil {
		return input
	}
	var params []passwordBindingParam
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return input
	}
	for _, p := range params {
		if strings.TrimSpace(p.PasswordID) == "" {
			continue
		}
		key := p.ID
		if key == "" {
			key = p.Name
		}
		if key == "" {
			continue
		}
		var cipher string
		if err := DB.QueryRowContext(ctx, `SELECT cipher_value FROM password_entries WHERE id=$1`, p.PasswordID).Scan(&cipher); err != nil {
			input[key] = ""
			continue
		}
		plain, err := passwordDecrypt(cipher)
		if err != nil {
			input[key] = ""
			continue
		}
		input[key] = plain
	}
	return input
}

// RegisterPasswordRoutes 注册密码管理路由（均带权限点）。
func RegisterPasswordRoutes(r *mux.Router) {
	r.HandleFunc("/password-entries", WithPermission(ListPasswordEntries, "password:read")).Methods("GET", "OPTIONS")
	r.HandleFunc("/password-entries", WithPermission(CreatePasswordEntry, "password:create")).Methods("POST", "OPTIONS")
	r.HandleFunc("/password-entries/{id}", WithPermission(UpdatePasswordEntry, "password:update")).Methods("PUT", "OPTIONS")
	r.HandleFunc("/password-entries/{id}", WithPermission(DeletePasswordEntry, "password:delete")).Methods("DELETE", "OPTIONS")
}
