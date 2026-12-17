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
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const passwordCipherPrefix = "pwd256gcm:"

// passwordCategoryMaxLen 限制分类名称的最大字符数（按字符计，非字节）。
const passwordCategoryMaxLen = 32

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
	Category    string `json:"category"`
	Description string `json:"description"`
	ValueMasked string `json:"value_masked"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

const passwordMaskedValue = "••••••••"

const passwordRedactedMark = "******"

// passwordMinRedactLen 低于该长度的密码不参与输出脱敏，避免误伤普通日志文本。
const passwordMinRedactLen = 4

// passwordTokenPrefix/Suffix 是巡检中心等「内联脚本」场景使用的密码占位符：
// 前端只写入 __FASTCMDB_PWD_<password_id>__，服务端在执行前替换为解密明文，
// 保证页面与落库配置里永远不出现明文。
const (
	passwordTokenPrefix = "__FASTCMDB_PWD_"
	passwordTokenSuffix = "__"
)

// PasswordTokenFor 返回某个密码记录对应的占位符（供前端生成配置时使用）。
func PasswordTokenFor(passwordID string) string {
	return passwordTokenPrefix + strings.TrimSpace(passwordID) + passwordTokenSuffix
}

// ResolvePasswordTokens 把文本中的密码占位符替换为解密后的明文。
// 查不到记录时替换为空串并记录日志，避免占位符被当成真实参数执行。
func ResolvePasswordTokens(text string) string {
	if !strings.Contains(text, passwordTokenPrefix) || DB == nil {
		return text
	}
	for {
		start := strings.Index(text, passwordTokenPrefix)
		if start < 0 {
			return text
		}
		rest := text[start+len(passwordTokenPrefix):]
		end := strings.Index(rest, passwordTokenSuffix)
		if end < 0 {
			return text
		}
		id := rest[:end]
		var cipher string
		plain := ""
		if err := DB.QueryRow(`SELECT cipher_value FROM password_entries WHERE id=$1`, id).Scan(&cipher); err == nil {
			if v, derr := passwordDecrypt(cipher); derr == nil {
				plain = v
			} else {
				log.Printf("[password-token] 解密失败 id=%s: %v", id, derr)
			}
		} else {
			log.Printf("[password-token] 密码记录不存在 id=%s", id)
		}
		text = text[:start] + plain + rest[end+len(passwordTokenSuffix):]
	}
}

// allPasswordPlaintexts 解密全部密码记录，返回用于输出脱敏的明文列表。
// 返回值只用于内存中的字符串替换，不会写入任何响应或日志。
func allPasswordPlaintexts(ctx context.Context) []string {
	if DB == nil {
		return nil
	}
	rows, err := DB.QueryContext(ctx, `SELECT cipher_value FROM password_entries`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	seen := map[string]bool{}
	var out []string
	for rows.Next() {
		var cipher string
		if rows.Scan(&cipher) != nil {
			continue
		}
		plain, err := passwordDecrypt(cipher)
		if err != nil || utf8.RuneCountInString(plain) < passwordMinRedactLen || seen[plain] {
			continue
		}
		seen[plain] = true
		out = append(out, plain)
	}
	return out
}

// RedactPasswordPlaintexts 把文本中出现的密码明文替换为掩码。
// 脚本通过 print/echo 等方式回显绑定密码时，页面与数据库都不会再出现明文；
// 同时覆盖 JSON 转义后的形式，避免结构化输出中漏网。
func RedactPasswordPlaintexts(text string) string {
	if text == "" {
		return text
	}
	for _, secret := range allPasswordPlaintexts(context.Background()) {
		text = strings.ReplaceAll(text, secret, passwordRedactedMark)
		if escaped := strings.Trim(strconv.Quote(secret), `"`); escaped != secret {
			text = strings.ReplaceAll(text, escaped, passwordRedactedMark)
		}
	}
	return text
}

// InitPasswordsTable 确保密码管理表存在（首次启动服务时自动初始化）。
func InitPasswordsTable() error {
	_, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS password_entries (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			category TEXT DEFAULT '',
			cipher_value TEXT NOT NULL,
			description TEXT DEFAULT '',
			created_by TEXT DEFAULT 'system',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create password_entries: %w", err)
	}
	DB.Exec(`ALTER TABLE password_entries ADD COLUMN IF NOT EXISTS category TEXT DEFAULT ''`)
	DB.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_password_entries_name ON password_entries(name)`)
	return nil
}

// ListPasswordEntries GET /api/password-entries
// 仅返回密码名称与掩码，绝不返回明文。
func ListPasswordEntries(w http.ResponseWriter, r *http.Request) {
	rows, err := DB.Query(`
		SELECT id, name, COALESCE(category,''), COALESCE(description,''), COALESCE(created_by,'system'),
		       COALESCE(to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
		       COALESCE(to_char(updated_at, 'YYYY-MM-DD HH24:MI:SS'), '')
		FROM password_entries ORDER BY category ASC, name ASC`)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []PasswordEntry
	for rows.Next() {
		var p PasswordEntry
		if err := rows.Scan(&p.ID, &p.Name, &p.Category, &p.Description, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt); err != nil {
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
		Category    string `json:"category"`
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
	body.Category = strings.TrimSpace(body.Category)
	if utf8.RuneCountInString(body.Category) > passwordCategoryMaxLen {
		JsonError(w, fmt.Sprintf("分类名称不能超过 %d 个字符", passwordCategoryMaxLen), 400)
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
		`INSERT INTO password_entries (id, name, category, cipher_value, description, created_by, created_at, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, body.Name, strings.TrimSpace(body.Category), cipher, body.Description, createdBy, now, now)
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
		Category    *string `json:"category"`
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
	if body.Category != nil {
		category := strings.TrimSpace(*body.Category)
		if utf8.RuneCountInString(category) > passwordCategoryMaxLen {
			JsonError(w, fmt.Sprintf("分类名称不能超过 %d 个字符", passwordCategoryMaxLen), 400)
			return
		}
		sets = append(sets, fmt.Sprintf("category=$%d", n))
		args = append(args, category)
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
		err := DB.QueryRowContext(ctx, `SELECT cipher_value FROM password_entries WHERE id=$1`, p.PasswordID).Scan(&cipher)
		if err != nil {
			// 密码记录被删除后重新创建时 id 会变化，按名称回退匹配一次，
			// 避免工具参数里的旧 password_id 让脚本拿到空值。
			if name := strings.TrimSpace(p.PasswordName); name != "" {
				err = DB.QueryRowContext(ctx, `SELECT cipher_value FROM password_entries WHERE name=$1`, name).Scan(&cipher)
			}
			if err != nil {
				log.Printf("[password-binding] script=%s param=%s 绑定的密码已不存在(id=%s name=%q)，本次注入为空",
					scriptID, key, p.PasswordID, p.PasswordName)
				input[key] = ""
				continue
			}
		}
		plain, err := passwordDecrypt(cipher)
		if err != nil {
			log.Printf("[password-binding] script=%s param=%s 密码解密失败(密码记录 id=%s): %v",
				scriptID, key, p.PasswordID, err)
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
