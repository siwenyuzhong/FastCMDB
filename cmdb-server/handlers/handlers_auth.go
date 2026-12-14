package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Password  string `json:"-"`
	CreatedAt string `json:"created_at"`
}

func validateCredentials(username, password string) string {
	if len(username) < 3 || len(username) > 32 {
		return "用户名长度3-32个字符"
	}
	if len(password) < 6 || len(password) > 64 {
		return "密码长度6-64个字符"
	}
	re := regexp.MustCompile(`^[a-zA-Z0-9\x{4e00}-\x{9fff}_-]+$`)
	if !re.MatchString(username) {
		return "用户名包含非法字符"
	}
	return ""
}

// bcryptCost 是新哈希的强度。10 是 x/crypto/bcrypt 的默认值，
// 单次校验约几十毫秒，登录场景足够，也留得住在服务低配机器上的余量。
const bcryptCost = 10

// hashPassword 生成密码哈希。新写入一律用 bcrypt。
// 历史数据里存在两种旧格式（无盐 SHA-256、salt:sha256），
// 它们只由 checkPassword 兼容读取，不再写入；登录成功后会就地升级。
func hashPassword(password string) string {
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		// bcrypt 只在密码超过 72 字节或 cost 非法时失败。
		// 回退到旧格式会让新密码又变回弱哈希，所以这里宁可直接拒绝写入：
		// 调用方都按「空哈希即失败」处理。
		log.Printf("[auth] bcrypt 生成哈希失败: %v", err)
		return ""
	}
	return string(h)
}

// DefaultSessionTTL 未配置或配置非法时的默认会话有效期
const DefaultSessionTTL = 7 * 24 * time.Hour

// getLoginMode 动态读取登录方式配置（local_config.yaml LOGIN_PAGE.login_mode，同步到 DB config 表）。
// 取值：common=仅普通登录 / ark=仅方舟登录 / all=两者都显示。缺省或非法按 all 处理。
func getLoginMode() string {
	var value string
	if err := DB.QueryRow(`SELECT value FROM config WHERE key='LOGIN_PAGE'`).Scan(&value); err != nil {
		return "all"
	}
	var pageConfig map[string]any
	if err := json.Unmarshal([]byte(value), &pageConfig); err != nil {
		return "all"
	}
	if mode, ok := pageConfig["login_mode"].(string); ok {
		switch strings.ToLower(strings.TrimSpace(mode)) {
		case "common", "ark", "all":
			return strings.ToLower(strings.TrimSpace(mode))
		}
	}
	return "all"
}

// getSessionTTL 动态读取登录会话有效期。
// 优先从数据库 config 表（key='SESSION'，由 local_config.yaml 同步而来）读取 ttl_hours，
// 缺失或非法时回退到默认 7 天。每次签发 Token 都会读取，改配置后即时生效。
func getSessionTTL() time.Duration {
	var value string
	if err := DB.QueryRow(`SELECT value FROM config WHERE key='SESSION'`).Scan(&value); err != nil {
		return DefaultSessionTTL
	}
	var cfg struct {
		TTLHours float64 `json:"ttl_hours"`
	}
	if err := json.Unmarshal([]byte(value), &cfg); err != nil || cfg.TTLHours <= 0 {
		return DefaultSessionTTL
	}
	return time.Duration(cfg.TTLHours * float64(time.Hour))
}

// @Summary      用户注册
// @Description  注册新用户账号
// @Tags         认证
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Username and password"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      409   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /auth/register [post]
func RegisterHandler(w http.ResponseWriter, r *http.Request) {
	// 检查注册功能是否开启
	var configValue string
	err := DB.QueryRowContext(r.Context(), `SELECT value FROM config WHERE key='LOGIN_PAGE'`).Scan(&configValue)
	if err == nil {
		var pageConfig map[string]any
		if json.Unmarshal([]byte(configValue), &pageConfig) == nil {
			if enableReg, ok := pageConfig["enable_registration"].(bool); ok && !enableReg {
				JsonError(w, "注册功能已关闭", 403)
				log.Printf("[Register] msg=%s code=%d", "注册功能已关闭", 403)
				return
			}
		}
	}

	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求体", 400)
		log.Printf("[Register] msg=%s code=%d", "无效的请求体", 400)
		return
	}
	if msg := validateCredentials(body.Username, body.Password); msg != "" {
		JsonError(w, msg, 400)
		log.Printf("[Register] msg=%s code=%d", msg, 400)
		return
	}
	hashed := hashPassword(body.Password)
	id := uuid.New().String()
	_, err = DB.ExecContext(r.Context(),
		`INSERT INTO users (id, username, password) VALUES ($1, $2, $3)`,
		id, body.Username, hashed)
	if err != nil {
		if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") {
			JsonError(w, "用户名已存在", 409)
			log.Printf("[Register] msg=%s code=%d", "用户名已存在", 409)
			return
		}
		JsonError(w, err.Error(), 500)
		log.Printf("[Register] msg=%s code=%d", err.Error(), 500)
		return
	}
	AssignDefaultUserRole(id)
	token := uuid.New().String()
	expiresAt := time.Now().Add(getSessionTTL())
	_, err = DB.ExecContext(r.Context(),
		`INSERT INTO auth_sessions (token, user_id, expires_at) VALUES ($1, $2, $3)`,
		token, id, expiresAt)
	if err != nil {
		JsonError(w, err.Error(), 500)
		log.Printf("[Register] msg=%s code=%d", err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{
		"token":      token,
		"expires_at": expiresAt.Format(time.RFC3339),
		"user": map[string]any{
			"id":       id,
			"username": body.Username,
		},
	})
}

// checkPassword 校验密码，返回值 needsUpgrade 表示存量哈希仍是旧格式，
// 调用方应在认证成功后用 hashPassword 重写，完成渐进迁移。
func checkPassword(storedHash, password string) (ok bool, needsUpgrade bool) {
	if storedHash == "" {
		return false, false
	}

	// 当前格式：bcrypt（$2a$/$2b$/$2y$）。
	if strings.HasPrefix(storedHash, "$2") {
		return bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(password)) == nil, false
	}

	// 旧格式一：无盐 SHA-256。
	if storedHash == legacySHA256(password) {
		return true, true
	}

	// 旧格式二：salt:sha256(salt+password)。
	if strings.Contains(storedHash, ":") {
		parts := strings.SplitN(storedHash, ":", 2)
		if len(parts) == 2 {
			salt, expected := parts[0], parts[1]
			if fmt.Sprintf("%x", sha256.Sum256([]byte(salt+password))) == expected {
				return true, true
			}
		}
	}

	return false, false
}

// legacySHA256 复现历史上的无盐 SHA-256 哈希，仅用于兼容校验。
func legacySHA256(password string) string {
	h := sha256.Sum256([]byte(password))
	return fmt.Sprintf("%x", h)
}

// HashPassword 供包外（如 main 的用户种子）写入密码哈希。
// 对外只暴露这一个入口，保证任何新写入都是 bcrypt，不会退回去用 SHA-256。
func HashPassword(password string) string { return hashPassword(password) }

// DefaultAdminPassword 是历史上的内置管理员口令，仅保留用于识别「存量库仍是默认密码」。
// 新库不再使用它：seed 时随机生成口令并打印一次（见 GenerateInitialAdminPassword）。
const DefaultAdminPassword = "admin123456"

// initialPasswordAlphabet 去掉了 0/O/1/l/I 这类易混字符，方便从日志里抄写。
const initialPasswordAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// GenerateInitialAdminPassword 生成内置管理员的随机初始口令。
// 硬编码口令一旦被漏改，等于给所有人留了后门；首次启动随机生成并只打印一次，
// 强制管理员在拿到口令后自行修改。
func GenerateInitialAdminPassword() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		// 退化方案：crypto/rand 不可用时不要退回硬编码，退回时间戳派生的口令
		log.Printf("[auth] crypto/rand 不可用，初始口令退化为时间派生值: %v", err)
		return fmt.Sprintf("init-%d", time.Now().UnixNano())
	}
	out := make([]byte, len(buf))
	for i, b := range buf {
		out[i] = initialPasswordAlphabet[int(b)%len(initialPasswordAlphabet)]
	}
	return string(out)
}

// isDefaultAdminPassword 校验给定哈希是否对应内置默认密码。
// 不能拿 hashPassword(默认密码) 去比字符串：bcrypt 每次生成随机盐，
// 同一密码两次哈希的结果必然不同，相等比较会永远为 false。
func isDefaultAdminPassword(storedHash string) bool {
	ok, _ := checkPassword(storedHash, DefaultAdminPassword)
	return ok
}

// @Summary      用户登录
// @Description  使用用户名和密码进行认证，返回Bearer Token
// @Tags         认证
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "Username and password"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      401   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Router       /auth/login [post]
func LoginHandler(w http.ResponseWriter, r *http.Request) {
	if getLoginMode() == "ark" {
		JsonError(w, "当前平台仅开启方舟登录，普通登录不可用", 403)
		log.Printf("[Login] msg=%s code=%d", "普通登录已被 login_mode=ark 关闭", 403)
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求体", 400)
		log.Printf("[Login] msg=%s code=%d", "无效的请求体", 400)
		return
	}
	var user User
	var isDisabled bool
	err := DB.QueryRowContext(r.Context(),
		`SELECT id, username, password, COALESCE(is_disabled, FALSE) FROM users WHERE username=$1`,
		body.Username).Scan(&user.ID, &user.Username, &user.Password, &isDisabled)
	if err == sql.ErrNoRows {
		JsonError(w, "用户名或密码错误", 401)
		log.Printf("[Login] msg=%s code=%d", "用户名或密码错误", 401)
		return
	}
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	if isDisabled {
		JsonError(w, "账号已被禁用，请联系管理员", 403)
		log.Printf("[Login] msg=%s code=%d", "账号已被禁用，请联系管理员", 403)
		return
	}
	if matched, needsUpgrade := checkPassword(user.Password, body.Password); !matched {
		JsonError(w, "用户名或密码错误", 401)
		log.Printf("[Login] msg=%s code=%d", "用户名或密码错误", 401)
		return
	} else if needsUpgrade {
		// 存量密码仍是 SHA-256：借这次已经验过的明文就地升级为 bcrypt，
		// 不必强制所有人改密码。失败不影响本次登录。
		upgradeCtx, upgradeCancel := context.WithTimeout(r.Context(), 5*time.Second)
		if newHash := hashPassword(body.Password); newHash != "" {
			if _, err := DB.ExecContext(upgradeCtx, `UPDATE users SET password=$1 WHERE id=$2 AND password=$3`, newHash, user.ID, user.Password); err != nil {
				log.Printf("[Login] 密码哈希升级失败 user=%s: %v", user.Username, err)
			}
		}
		upgradeCancel()
	}
	token := uuid.New().String()
	expiresAt := time.Now().Add(getSessionTTL())
	_, err = DB.ExecContext(r.Context(),
		`INSERT INTO auth_sessions (token, user_id, expires_at) VALUES ($1, $2, $3)`,
		token, user.ID, expiresAt)
	if err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{
		"token":      token,
		"expires_at": expiresAt.Format(time.RFC3339),
		"user": map[string]any{
			"id":       user.ID,
			"username": user.Username,
		},
	})
}

// @Summary      获取当前用户信息
// @Description  返回已认证用户的信息（含个人导航样式偏好 nav_style：”=跟随全局默认）
// @Tags         认证
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /auth/me [get]
func MeHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	username := GetUsername(r)
	navStyle := ""
	// 查询失败不阻断 /me：按未设置个人偏好返回
	_ = DB.QueryRowContext(r.Context(), `SELECT COALESCE(nav_style,'') FROM users WHERE id=$1`, userID).Scan(&navStyle)
	JsonOK(w, map[string]any{
		"user": map[string]any{
			"id":        userID,
			"username":  username,
			"nav_style": navStyle,
		},
	})
}

// UpdateMyNavStyleHandler 保存当前登录用户的个人导航样式（sidebar / launchpad / 空=跟随全局默认）。
// 个人偏好只影响自己；未设置的用户仍使用「配置管理」里的全局 NAVIGATIONBAR_STYLE。
// @Summary      设置个人导航样式
// @Description  为当前登录用户保存导航栏样式偏好（sidebar/launchpad/空串恢复跟随全局默认），即时生效
// @Tags         认证
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "{\"style\": \"sidebar|launchpad|\"}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Router       /auth/me/nav-style [put]
func UpdateMyNavStyleHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var body struct {
		Style string `json:"style"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		JsonError(w, "无效的请求体", 400)
		return
	}
	switch body.Style {
	case "", "sidebar", "launchpad":
	default:
		JsonError(w, "导航样式仅支持 sidebar / launchpad / 空（跟随全局默认）", 400)
		return
	}
	if _, err := DB.ExecContext(r.Context(), `UPDATE users SET nav_style=$1 WHERE id=$2`, body.Style, userID); err != nil {
		JsonError(w, err.Error(), 500)
		return
	}
	JsonOK(w, map[string]any{"ok": true, "style": body.Style})
}

// @Summary      用户登出
// @Description  注销当前Bearer Token
// @Tags         认证
// @Produce      json
// @Success      200  {object}  map[string]bool
// @Router       /auth/logout [post]
func LogoutHandler(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	token := ""
	if strings.HasPrefix(auth, "Bearer ") {
		token = strings.TrimPrefix(auth, "Bearer ")
	}
	if token == "" {
		token = r.Header.Get("x-auth-token")
	}
	if token != "" {
		DB.ExecContext(r.Context(), `DELETE FROM auth_sessions WHERE token=$1`, token)
	}
	JsonOK(w, map[string]bool{"success": true})
}

// @Summary      检查默认密码
// @Description  检查当前用户是否仍在使用默认密码
// @Tags         认证
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /auth/check-default-password [get]
func CheckDefaultPassword(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var storedPassword string
	err := DB.QueryRowContext(r.Context(), `SELECT password FROM users WHERE id=$1`, userID).Scan(&storedPassword)
	if err != nil {
		JsonError(w, "用户不存在", 404)
		log.Printf("[Logout] msg=%s code=%d", "用户不存在", 404)
		return
	}
	// 不能拿 hashPassword(默认密码) 做字符串比较：bcrypt 每次生成随机盐，结果必然不同，
	// 那样这个接口会永远返回 false，前端「仍在用默认密码」的提醒也就永远不出现。
	isDefault := isDefaultAdminPassword(storedPassword)
	JsonOK(w, map[string]any{
		"is_default_password": isDefault,
	})
}

// @Summary      检查首次使用
// @Description  检查平台是否为首次使用（admin仍为默认密码）
// @Tags         认证
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /auth/check-first-use [get]
func CheckFirstUse(w http.ResponseWriter, r *http.Request) {
	var storedPassword string
	err := DB.QueryRowContext(r.Context(), `SELECT password FROM users WHERE username='admin'`).Scan(&storedPassword)
	if err != nil {
		JsonOK(w, map[string]any{"is_first_use": false})
		return
	}
	isFirst := isDefaultAdminPassword(storedPassword)
	JsonOK(w, map[string]any{"is_first_use": isFirst})
}

// @Summary      获取登录页配置
// @Description  获取登录页的配置信息（无需认证）
// @Tags         认证
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /auth/login-config [get]
func LoginConfigHandler(w http.ResponseWriter, r *http.Request) {
	var value string
	err := DB.QueryRowContext(r.Context(), `SELECT value FROM config WHERE key='LOGIN_PAGE'`).Scan(&value)
	if err != nil {
		JsonOK(w, map[string]any{
			"redirect_after_login": "/chat",
		})
		return
	}
	var config map[string]any
	if err := json.Unmarshal([]byte(value), &config); err != nil {
		JsonOK(w, map[string]any{
			"redirect_after_login": "/chat",
		})
		return
	}
	JsonOK(w, config)
}
