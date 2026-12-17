package handlers

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ArkConfig 方舟(ARK)三方登录对接配置，来源 local_config.yaml 的 ARK 段（同步到 DB config 表 key='ARK'）
type ArkConfig struct {
	Enabled            bool   `json:"enabled"`
	BaseURL            string `json:"base_url"`
	LoginPath          string `json:"login_path"`
	TimeoutSec         int    `json:"timeout_sec"`
	AutoCreateUser     bool   `json:"auto_create_user"`
	DefaultEmailDomain string `json:"default_email_domain"`
}

// arkLoginResponse 方舟 login 接口的期望返回结构
//
//	{
//	  "code": 200,
//	  "data": {
//	    "token": "...",
//	    "userInfo": { "role": "...", "waterMark": "中文名 ..." }
//	  }
//	}
type arkLoginResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		Token    string `json:"token"`
		UserInfo struct {
			Role      string `json:"role"`
			WaterMark string `json:"waterMark"`
		} `json:"userInfo"`
	} `json:"data"`
}

// loadArkConfig 从数据库 config 表读取 ARK 配置（由 syncConfigToDB 从 local_config.yaml 同步而来）
func loadArkConfig() (*ArkConfig, error) {
	var value string
	err := DB.QueryRow(`SELECT value FROM config WHERE key='ARK'`).Scan(&value)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("未配置 ARK 登录信息")
	}
	if err != nil {
		return nil, err
	}
	var cfg ArkConfig
	if err := json.Unmarshal([]byte(value), &cfg); err != nil {
		return nil, fmt.Errorf("解析 ARK 配置失败: %w", err)
	}
	if cfg.TimeoutSec <= 0 {
		cfg.TimeoutSec = 10
	}
	return &cfg, nil
}

// arkAuthRequest 调用方舟 login 接口做账密认证。
// 该函数只发起一次"登录/校验"请求，属于只读认证，不向三方平台写入或修改任何数据。
func arkAuthRequest(ctxTimeout time.Duration, baseURL, loginPath, username, password string) (*arkLoginResponse, error) {
	endpoint := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(loginPath, "/")
	// 方舟 login 接口要求密码为 base64(UTF8(明文)) 形式（与烽火台前端 btoa(unescape(encodeURIComponent(pwd))) 保持一致）
	form := url.Values{}
	form.Set("username", username)
	form.Set("password", base64.StdEncoding.EncodeToString([]byte(password)))

	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: ctxTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var parsed arkLoginResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("解析三方登录响应失败: %w", err)
	}
	return &parsed, nil
}

// randomArkLocalPassword 为自动创建的本地用户生成一个随机密码哈希，
// 使该用户无法通过"普通登录"tab 猜测密码登录（只能通过方舟登录）。
func randomArkLocalPassword() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		// 退化方案：使用时间戳
		return hashPassword(fmt.Sprintf("ark-%d", time.Now().UnixNano()))
	}
	return hashPassword(hex.EncodeToString(buf))
}

// ─── 首次登录授权 ──────────────────────────────────────────────────────────────

var (
	arkFirstLoginTableMu sync.Mutex
	arkFirstLoginTableOK bool
)

// InitArkFirstLoginTable 创建"方舟登录用户首次授权记录"表。
// 该表用于标记某个方舟用户是否已经领取过首次登录的默认权限，
// 从而保证"只授权一次"，管理员后续对权限的调整不会被再次登录覆盖。
func InitArkFirstLoginTable() error {
	if _, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS ark_first_login_grants (
			user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			granted_at TIMESTAMPTZ DEFAULT NOW()
		)`); err != nil {
		return fmt.Errorf("create ark_first_login_grants: %w", err)
	}
	return nil
}

// ensureArkFirstLoginTable 兜底确保记录表存在（启动时已创建，这里做一次自愈）。
func ensureArkFirstLoginTable() error {
	arkFirstLoginTableMu.Lock()
	defer arkFirstLoginTableMu.Unlock()
	if arkFirstLoginTableOK {
		return nil
	}
	if err := InitArkFirstLoginTable(); err != nil {
		return err
	}
	arkFirstLoginTableOK = true
	return nil
}

// GrantArkFirstLoginPermissions 在方舟用户"首次登录成功"时授予其默认权限
// （首页、工作看板、查询助手、模型配置、模型数据 等查看/使用权限）。
//
// 通过 ark_first_login_grants 记录已授权的用户，因此：
//   - 首次登录成功 → 授予"方舟默认用户"角色并写入记录；
//   - 之后再次登录 → 不再重复授予，管理员对权限的调整始终有效。
//
// 返回值 granted 表示本次调用是否真的执行了授权。
func GrantArkFirstLoginPermissions(ctx context.Context, userID string) (granted bool, err error) {
	if userID == "" {
		return false, fmt.Errorf("用户ID为空")
	}
	if err := ensureArkFirstLoginTable(); err != nil {
		return false, err
	}

	roleID := ensureArkDefaultUserRole(time.Now().UTC().Format(time.RFC3339))
	if roleID == "" {
		return false, fmt.Errorf("方舟默认角色初始化失败")
	}

	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	// 已授权过则直接跳过（并发首次登录时由主键唯一约束兜底）。
	var exists bool
	if err := tx.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM ark_first_login_grants WHERE user_id=$1)`, userID).Scan(&exists); err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO user_roles (user_id, role_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, userID, roleID); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO ark_first_login_grants (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, userID)
	if err != nil {
		return false, err
	}
	affected, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return false, err
	}
	// affected == 0 表示并发首次登录时已被其它请求授权过。
	return affected > 0, nil
}

// ArkLoginReady 表示方舟登录当前是否真正可用：已配置、已启用且填写了认证服务地址。
// login_mode=ark 但方舟不可用时，平台会失去所有登录入口，因此读取登录方式时要以此做兜底。
func ArkLoginReady() bool {
	cfg, err := loadArkConfig()
	return err == nil && cfg.Enabled && strings.TrimSpace(cfg.BaseURL) != ""
}

// ArkLoginHandler 方舟(ARK)三方登录
// @Summary      方舟三方登录
// @Description  使用方舟账号密码对接三方认证，成功后返回 CMDB 自身 Bearer Token
// @Tags         认证
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Username and password"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      401   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /auth/ark/login [post]
func ArkLoginHandler(w http.ResponseWriter, r *http.Request) {
	// login_mode 只约束登录页展示，接口侧仍允许方舟账号换取 Token（脚本/自动化可用）；
	// 是否真正可用由 ARK 配置（enabled + base_url）决定。
	cfg, err := loadArkConfig()
	if err != nil {
		JsonError(w, "方舟登录未启用或未配置", 403)
		log.Printf("[ArkLogin] msg=%s code=%d", err.Error(), 403)
		return
	}
	if !cfg.Enabled {
		JsonError(w, "方舟登录未启用", 403)
		log.Printf("[ArkLogin] msg=%s code=%d", "方舟登录未启用", 403)
		return
	}

	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求体", 400)
		log.Printf("[ArkLogin] msg=%s code=%d", "无效的请求体", 400)
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	if body.Username == "" || body.Password == "" {
		JsonError(w, "请输入用户名和密码", 400)
		log.Printf("[ArkLogin] msg=%s code=%d", "请输入用户名和密码", 400)
		return
	}

	// 调用三方认证（只读，不写回三方）
	result, err := arkAuthRequest(time.Duration(cfg.TimeoutSec)*time.Second, cfg.BaseURL, cfg.LoginPath, body.Username, body.Password)
	if err != nil {
		JsonError(w, "连接方舟认证服务失败: "+err.Error(), 502)
		log.Printf("[ArkLogin] msg=%s code=%d user=%s", err.Error(), 502, body.Username)
		return
	}
	if result.Code != 200 || result.Data.Token == "" {
		msg := result.Msg
		if msg == "" {
			msg = "方舟账号或密码错误"
		}
		JsonError(w, msg, 401)
		log.Printf("[ArkLogin] msg=%s code=%d user=%s", msg, 401, body.Username)
		return
	}

	// 认证成功，定位/创建本地用户
	var userID string
	err = DB.QueryRowContext(r.Context(), `SELECT id FROM users WHERE username=$1`, body.Username).Scan(&userID)
	if err == sql.ErrNoRows {
		if !cfg.AutoCreateUser {
			JsonError(w, "方舟认证通过，但您尚未在 CMDB 开通账号，请联系管理员", 403)
			log.Printf("[ArkLogin] msg=%s code=%d user=%s", "未自动创建用户", 403, body.Username)
			return
		}
		userID = uuid.New().String()
		if _, cErr := DB.ExecContext(r.Context(),
			`INSERT INTO users (id, username, password, is_disabled) VALUES ($1, $2, $3, FALSE)`,
			userID, body.Username, randomArkLocalPassword()); cErr != nil {
			JsonError(w, cErr.Error(), 500)
			log.Printf("[ArkLogin] msg=%s code=%d", cErr.Error(), 500)
			return
		}
		AssignDefaultUserRole(userID)
	} else if err != nil {
		JsonError(w, err.Error(), 500)
		log.Printf("[ArkLogin] msg=%s code=%d", err.Error(), 500)
		return
	}

	// 校验本地账号是否被禁用
	var isDisabled bool
	if qErr := DB.QueryRowContext(r.Context(),
		`SELECT COALESCE(is_disabled, FALSE) FROM users WHERE id=$1`, userID).Scan(&isDisabled); qErr == nil && isDisabled {
		JsonError(w, "账号已被禁用，请联系管理员", 403)
		log.Printf("[ArkLogin] msg=%s code=%d user=%s", "账号已被禁用", 403, body.Username)
		return
	}

	token := uuid.New().String()
	expiresAt := time.Now().Add(getSessionTTL())
	if _, sErr := DB.ExecContext(r.Context(),
		`INSERT INTO auth_sessions (token, user_id, expires_at) VALUES ($1, $2, $3)`,
		token, userID, expiresAt); sErr != nil {
		JsonError(w, sErr.Error(), 500)
		log.Printf("[ArkLogin] msg=%s code=%d", sErr.Error(), 500)
		return
	}

	log.Printf("[ArkLogin] 用户 %s 方舟登录成功 (role=%s)", body.Username, result.Data.UserInfo.Role)

	// 首次登录成功 → 授予默认权限（首页、工作看板、查询助手、模型配置、模型数据 等）。
	// 授权失败不阻断登录，下次登录会自动重试（只有授权成功才写入已授权记录）。
	if granted, gErr := GrantArkFirstLoginPermissions(r.Context(), userID); gErr != nil {
		log.Printf("[ArkLogin] msg=%s code=%d user=%s", "首次登录授权失败: "+gErr.Error(), 500, body.Username)
	} else if granted {
		log.Printf("[ArkLogin] 用户 %s 首次登录，已授予默认权限: %s", body.Username, strings.Join(arkDefaultUserRolePerms, ", "))
	}

	JsonOK(w, map[string]any{
		"token":      token,
		"expires_at": expiresAt.Format(time.RFC3339),
		"user": map[string]any{
			"id":         userID,
			"username":   body.Username,
			"real_name":  strings.TrimSpace(result.Data.UserInfo.WaterMark),
			"login_type": "ark",
		},
	})
}
