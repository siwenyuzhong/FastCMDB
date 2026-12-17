package handlers

// ─── 系统配置动态维护（顶栏「配置管理」页面） ─────────────────────────────────
//
// 设计目标：THINK_MODEL / NAVIGATIONBAR_STYLE / LOGIN_PAGE / NOTIFICATION /
// PYTHON_PATH / PYTHON2_PATH / FEISHU / OPS_WORKORDER 这 8 个键以 config 表为唯一运行时来源：
//   - 首次连接新库时表内没有这些行 → 页面显示「未配置」，功能回退内置默认值；
//   - 用户在页面保存后写入 config 表并立即热应用到运行进程，重启后依然生效；
//   - syncConfigToDB 不再把配置文件中的这 7 个段落同步/覆盖进表（旧库中历史上
//     已同步的行保留，标注为「配置文件」来源，可在页面直接编辑接管）。
// 其余配置键保持原有「文件 → 启动同步」逻辑不变。

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

// DynamicConfigMarker 写入 config.description，标识该行由「配置管理」页面保存（区别于历史文件同步行）。
const DynamicConfigMarker = "page-managed:配置管理"

// ManagedSystemConfig 描述一个可在页面上维护的配置文件顶层键。
type ManagedSystemConfig struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// managedSystemConfigs 是「配置管理」页面可维护的全部键（与 local_config.yaml 顶层键一一对应）。
var managedSystemConfigs = []ManagedSystemConfig{
	{Key: "THINK_MODEL", Name: "AI 大模型", Description: "首页对话、AI 助手、巡检 AI 分析、AI 生成脚本使用的统一大模型配置；保存后立即生效"},
	{Key: "NAVIGATIONBAR_STYLE", Name: "导航栏样式", Description: "全局默认导航样式：sidebar=左侧侧边栏导航 / launchpad=顶栏 Launchpad 宫格启动模块；用户可在顶栏个人菜单设置自己的导航样式，个人设置优先于本默认值"},
	{Key: "LOGIN_PAGE", Name: "登录页面品牌", Description: "登录页与顶栏展示的品牌信息（标题、Logo、注册开关、登录方式等）；刷新页面即生效"},
	{Key: "ARK", Name: "方舟登录", Description: "方舟三方登录对接配置（启用开关、认证服务地址、登录接口、超时、自动建号）；保存后立即生效，登录页刷新即可看到方舟登录入口（登录方式选择 ark 时会校验是否已启用）"},
	{Key: "NOTIFICATION", Name: "通知方式", Description: "允许使用的告警/通知渠道白名单（邮件通知、企业微信、飞书通知、钉钉通知、Webhook）；保存后立即生效"},
	{Key: "PYTHON_PATH", Name: "Python3 解释器路径", Description: "服务端执行脚本（工具执行/调试/编排/巡检/监控）使用的 python3 解释器；保存后立即生效"},
	{Key: "PYTHON2_PATH", Name: "Python2 解释器路径", Description: "字段展示脚本使用 python2 时调用的解释器；保存后立即生效"},
	{Key: "FEISHU", Name: "飞书配置（意见反馈）", Description: "意见反馈以图文卡片发送到飞书所用的自建应用凭证与接收方；保存后立即生效"},
	{Key: "OPS_WORKORDER", Name: "运维工单", Description: "运维工单（防火墙策略路由）的飞书审批通知接收方、CMDB 跳转地址与防火墙模型联动参数；设备清单取自「模型数据-防火墙」模型实例，fortigate_token/proxy 仅作实例缺字段时的全局兜底；飞书应用凭证复用 FEISHU 段，保存后立即生效"},
}

// ManagedSystemConfigKeys 返回页面可维护的全部配置键（供启动同步清理文件已删除的残留行）。
func ManagedSystemConfigKeys() []string {
	keys := make([]string, 0, len(managedSystemConfigs))
	for _, m := range managedSystemConfigs {
		keys = append(keys, m.Key)
	}
	return keys
}

func findManagedSystemConfig(key string) (ManagedSystemConfig, bool) {
	for _, m := range managedSystemConfigs {
		if m.Key == key {
			return m, true
		}
	}
	return ManagedSystemConfig{}, false
}

// ─── 热应用钩子（由 main.go 注册，避免 handlers 反向依赖 openai/inspection 等包） ───

// dynamicApplyFunc 把 config 表中的 JSON 值注入运行进程；value 为 nil 表示
// 「清空该项配置」，应恢复为内置默认值（与配置文件无关，因为文件不再是这些键的来源）。
type dynamicApplyFunc func(key string, value json.RawMessage) error

var dynamicApplyHook dynamicApplyFunc

// SetDynamicConfigApplyHook 注册动态配置的热应用钩子。
func SetDynamicConfigApplyHook(apply dynamicApplyFunc) {
	dynamicApplyHook = apply
}

// ApplyDynamicConfigs 在所有启动注入完成后调用：以 config 表为准恢复这 7 个键的运行状态——
// 表中已有值（页面保存的、或历史文件同步保留的）就应用该值，表中没有行就清空为内置默认。
// 由此保证「新库默认为空、页面配置重启后依然在」，且内存状态与表内容始终一致。
func ApplyDynamicConfigs() {
	if dynamicApplyHook == nil {
		return
	}
	keys := ManagedSystemConfigKeys()
	quoted := make([]string, 0, len(keys))
	for _, k := range keys {
		quoted = append(quoted, "'"+k+"'")
	}
	stored := map[string]string{}
	rows, err := DB.Query(fmt.Sprintf(`SELECT key, value FROM config WHERE key IN (%s)`, strings.Join(quoted, ",")))
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err == nil {
				stored[k] = v
			}
		}
	}
	for _, k := range keys {
		v := strings.TrimSpace(stored[k])
		if v == "" || v == "null" {
			// 新库/被清空：恢复内置默认（THINK_MODEL 等未配置即功能关闭）
			if err := dynamicApplyHook(k, nil); err != nil {
				log.Printf("[system-config] %s 恢复默认值失败: %v", k, err)
			}
			continue
		}
		// 存量脏数据不应阻断启动：应用失败仅告警，该项按内置默认运行
		if err := dynamicApplyHook(k, json.RawMessage(v)); err != nil {
			log.Printf("[system-config] 启动应用页面配置 %s 失败: %v", k, err)
			if err2 := dynamicApplyHook(k, nil); err2 != nil {
				log.Printf("[system-config] %s 回退默认值失败: %v", k, err2)
			}
		}
	}
}

// ─── JSON 值解析（配置表中的存储格式 = 启动同步时 yaml→JSON 的格式） ───

// ParseThinkModelValue 解析 THINK_MODEL 的 JSON 值为 AIModelConfig。
func ParseThinkModelValue(raw []byte) (AIModelConfig, error) {
	var in struct {
		BaseURL     string   `json:"base_url"`
		APIKey      string   `json:"api_key"`
		Model       string   `json:"model"`
		Temperature *float64 `json:"temperature"`
		MaxTokens   *int     `json:"max_tokens"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return AIModelConfig{}, fmt.Errorf("THINK_MODEL 应为 JSON 对象: %w", err)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	model := strings.TrimSpace(in.Model)
	if baseURL == "" || model == "" {
		return AIModelConfig{}, fmt.Errorf("THINK_MODEL 的 base_url 与 model 不能为空")
	}
	cfg := AIModelConfig{BaseURL: baseURL, APIKey: strings.TrimSpace(in.APIKey), Model: model, Temperature: 0.5, MaxTokens: 4096}
	if in.Temperature != nil {
		if *in.Temperature < 0 || *in.Temperature > 2 {
			return AIModelConfig{}, fmt.Errorf("THINK_MODEL.temperature 需在 0~2 之间")
		}
		cfg.Temperature = *in.Temperature
	}
	if in.MaxTokens != nil {
		if *in.MaxTokens < 1 {
			return AIModelConfig{}, fmt.Errorf("THINK_MODEL.max_tokens 需为正整数")
		}
		cfg.MaxTokens = *in.MaxTokens
	}
	return cfg, nil
}

// ParseFeishuValue 解析 FEISHU 的 JSON 值。
func ParseFeishuValue(raw []byte) (FeishuConfig, error) {
	var in struct {
		AppID         string `json:"app_id"`
		AppSecret     string `json:"app_secret"`
		ReceiveIDType string `json:"receive_id_type"`
		ReceiveID     string `json:"receive_id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return FeishuConfig{}, fmt.Errorf("FEISHU 应为 JSON 对象: %w", err)
	}
	idType := strings.TrimSpace(in.ReceiveIDType)
	switch idType {
	case "", "chat_id", "open_id", "user_id":
	default:
		return FeishuConfig{}, fmt.Errorf("FEISHU.receive_id_type 仅支持 chat_id / open_id / user_id")
	}
	return FeishuConfig{
		AppID:         strings.TrimSpace(in.AppID),
		AppSecret:     strings.TrimSpace(in.AppSecret),
		ReceiveIDType: idType,
		ReceiveID:     strings.TrimSpace(in.ReceiveID),
	}, nil
}

// ParseArkValue 解析 ARK（方舟三方登录）的 JSON 值。
// 与 loadArkConfig 的读取口径保持一致，页面保存的就是登录时真正消费的结构。
func ParseArkValue(raw []byte) (ArkConfig, error) {
	var in ArkConfig
	if err := json.Unmarshal(raw, &in); err != nil {
		return ArkConfig{}, fmt.Errorf("ARK 应为 JSON 对象: %w", err)
	}
	cfg := ArkConfig{
		Enabled:            in.Enabled,
		BaseURL:            strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"),
		LoginPath:          strings.TrimSpace(in.LoginPath),
		TimeoutSec:         in.TimeoutSec,
		AutoCreateUser:     in.AutoCreateUser,
		DefaultEmailDomain: strings.TrimSpace(in.DefaultEmailDomain),
	}
	if cfg.LoginPath == "" {
		cfg.LoginPath = "login"
	}
	if cfg.TimeoutSec <= 0 {
		cfg.TimeoutSec = 10
	}
	return cfg, nil
}

// ParseNotificationWays 解析 NOTIFICATION 的 JSON 值（{"ways": [...]}）。
func ParseNotificationWays(raw []byte) ([]string, error) {
	var in struct {
		Ways []string `json:"ways"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf(`NOTIFICATION 应为 {"ways": [...]} 结构: %w`, err)
	}
	var ways []string
	for _, w := range in.Ways {
		if s := strings.TrimSpace(w); s != "" {
			ways = append(ways, s)
		}
	}
	return ways, nil
}

// ParseConfigString 解析以 JSON 字符串存储的配置值（NAVIGATIONBAR_STYLE / PYTHON_PATH / PYTHON2_PATH）。
func ParseConfigString(raw []byte) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("应为 JSON 字符串: %w", err)
	}
	return strings.TrimSpace(s), nil
}

// validateSystemConfigValue 按键校验并规范化页面提交的值，返回可入库的 JSON。
// 校验规则与各消费方的读取逻辑严格对齐，防止写入非法值破坏原有读取路径。
func validateSystemConfigValue(key string, raw json.RawMessage) (json.RawMessage, error) {
	switch key {
	case "THINK_MODEL":
		m, err := ParseThinkModelValue(raw)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{
			"base_url":    m.BaseURL,
			"api_key":     m.APIKey,
			"model":       m.Model,
			"temperature": m.Temperature,
			"max_tokens":  m.MaxTokens,
		})
	case "NAVIGATIONBAR_STYLE":
		s, err := ParseConfigString(raw)
		if err != nil {
			return nil, err
		}
		s = strings.ToLower(s)
		if s != "sidebar" && s != "launchpad" {
			return nil, fmt.Errorf("NAVIGATIONBAR_STYLE 仅支持 sidebar / launchpad")
		}
		return json.Marshal(s)
	case "LOGIN_PAGE":
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
			return nil, fmt.Errorf("LOGIN_PAGE 应为 JSON 对象")
		}
		if mode, ok := obj["login_mode"].(string); ok && mode != "" {
			switch mode {
			case "common", "ark", "all":
			default:
				return nil, fmt.Errorf("LOGIN_PAGE.login_mode 仅支持 common / ark / all")
			}
			// 仅方舟登录会把普通登录彻底关掉；方舟未启用时保存会让平台无法登录，这里直接拦下。
			if mode == "ark" && !ArkLoginReady() {
				return nil, fmt.Errorf("选择「仅方舟登录」前，请先在「方舟登录」配置中启用并填写认证服务地址")
			}
		}
		return json.Marshal(obj)
	case "ARK":
		a, err := ParseArkValue(raw)
		if err != nil {
			return nil, err
		}
		if a.Enabled && a.BaseURL == "" {
			return nil, fmt.Errorf("启用方舟登录时 ARK.base_url 不能为空")
		}
		if a.Enabled && a.LoginPath == "" {
			return nil, fmt.Errorf("启用方舟登录时 ARK.login_path 不能为空")
		}
		return json.Marshal(map[string]any{
			"enabled":              a.Enabled,
			"base_url":             a.BaseURL,
			"login_path":           a.LoginPath,
			"timeout_sec":          a.TimeoutSec,
			"auto_create_user":     a.AutoCreateUser,
			"default_email_domain": a.DefaultEmailDomain,
		})
	case "NOTIFICATION":
		ways, err := ParseNotificationWays(raw)
		if err != nil {
			return nil, err
		}
		if ways == nil {
			ways = []string{}
		}
		return json.Marshal(map[string]any{"ways": ways})
	case "PYTHON_PATH", "PYTHON2_PATH":
		s, err := ParseConfigString(raw)
		if err != nil {
			return nil, fmt.Errorf("%s 应为非空字符串: %w", key, err)
		}
		if s == "" {
			return nil, fmt.Errorf("%s 不能为空", key)
		}
		return json.Marshal(s)
	case "FEISHU":
		f, err := ParseFeishuValue(raw)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{
			"app_id":          f.AppID,
			"app_secret":      f.AppSecret,
			"receive_id_type": f.ReceiveIDType,
			"receive_id":      f.ReceiveID,
		})
	case "OPS_WORKORDER":
		return NormalizeOpsWorkorderValue(raw)
	default:
		return nil, fmt.Errorf("未知配置项: %s", key)
	}
}

// ─── HTTP Handlers ────────────────────────────────────────────────────────────

type systemConfigItem struct {
	Key         string          `json:"key"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Value       json.RawMessage `json:"value"`
	Source      string          `json:"source"` // page=页面维护 / synced=历史文件同步行 / empty=未配置
	UpdatedAt   string          `json:"updated_at"`
}

// ListSystemConfigs 返回「配置管理」页面可维护的全部配置项及当前值。
// @Summary      获取动态维护的系统配置
// @Description  返回配置管理页面维护的全部系统配置（来自 config 表），并标注来源：页面维护/存量文件同步/未配置
// @Tags         系统配置
// @Produce      json
// @Success      200  {object}  map[string]any  "items: []systemConfigItem"
// @Router       /system-configs [get]
func ListSystemConfigs(w http.ResponseWriter, r *http.Request) {
	keys := make([]string, 0, len(managedSystemConfigs))
	for _, m := range managedSystemConfigs {
		keys = append(keys, "'"+m.Key+"'")
	}
	rows, err := DB.Query(fmt.Sprintf(`SELECT key, value, description, updated_at FROM config WHERE key IN (%s)`, strings.Join(keys, ",")))
	stored := map[string]systemConfigItem{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var it systemConfigItem
			var value, desc string
			var updatedAt time.Time
			if err := rows.Scan(&it.Key, &value, &desc, &updatedAt); err != nil {
				continue
			}
			it.Value = json.RawMessage(value)
			if desc == DynamicConfigMarker {
				it.Source = "page" // 由「配置管理」页面保存维护
			} else {
				it.Source = "synced" // 历史版本从配置文件自动同步进来的存量值
			}
			it.UpdatedAt = updatedAt.Format(time.RFC3339)
			stored[it.Key] = it
		}
	}

	items := make([]systemConfigItem, 0, len(managedSystemConfigs))
	for _, m := range managedSystemConfigs {
		it := systemConfigItem{Key: m.Key, Name: m.Name, Description: m.Description}
		if s, ok := stored[m.Key]; ok && len(s.Value) > 0 {
			it.Value = s.Value
			it.Source = s.Source
			it.UpdatedAt = s.UpdatedAt
		} else {
			it.Source = "empty"
			it.Value = json.RawMessage("null")
		}
		items = append(items, it)
	}
	JsonOK(w, map[string]any{"items": items})
}

// UpdateSystemConfig 保存页面对某个配置键的修改：校验 → 热应用到内存 → 落库并打接管标记。
// 落库失败时回滚内存值为原值，保证「内存与 config 表、文件同步」三者状态一致。
// @Summary      更新系统配置（动态维护）
// @Tags         系统配置
// @Accept       json
// @Produce      json
// @Param        key   path      string  true   "Config key"
// @Param        body  body      object  true   "{"value": <json>}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Router       /system-configs/{key} [put]
func UpdateSystemConfig(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["key"]
	if _, ok := findManagedSystemConfig(key); !ok {
		JsonError(w, "该配置项不支持在页面维护", http.StatusBadRequest)
		return
	}
	var req struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Value) == 0 {
		JsonError(w, "请求体应包含 value", http.StatusBadRequest)
		return
	}
	normalized, err := validateSystemConfigValue(key, req.Value)
	if err != nil {
		JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	// 记录原值用于失败回滚
	var oldValue sql.NullString
	DB.QueryRow(`SELECT value FROM config WHERE key=$1`, key).Scan(&oldValue)

	if dynamicApplyHook != nil {
		if err := dynamicApplyHook(key, normalized); err != nil {
			JsonError(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	now := time.Now().UTC()
	if _, err := DB.Exec(`INSERT INTO config (key, value, description, updated_at) VALUES ($1,$2,$3,$4)
		ON CONFLICT (key) DO UPDATE SET value=$2, description=$3, updated_at=$4`,
		key, string(normalized), DynamicConfigMarker, now); err != nil {
		// 落库失败：把内存恢复为原值
		if dynamicApplyHook != nil && oldValue.Valid {
			dynamicApplyHook(key, json.RawMessage(oldValue.String))
		}
		JsonError(w, "保存失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	JsonOK(w, map[string]any{"ok": true, "key": key, "applied": "immediate"})
}

// ResetSystemConfig 清空该配置项：删除 config 表中的行并把运行状态恢复为内置默认值。
// @Summary      清空系统配置（恢复内置默认）
// @Tags         系统配置
// @Produce      json
// @Param        key   path      string  true  "Config key"
// @Success      200   {object}  map[string]any
// @Router       /system-configs/{key}/reset [post]
func ResetSystemConfig(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["key"]
	if _, ok := findManagedSystemConfig(key); !ok {
		JsonError(w, "该配置项不支持在页面维护", http.StatusBadRequest)
		return
	}
	if _, err := DB.Exec(`DELETE FROM config WHERE key=$1`, key); err != nil {
		JsonError(w, "清空失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if dynamicApplyHook != nil {
		if err := dynamicApplyHook(key, nil); err != nil {
			JsonError(w, "恢复默认失败: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	JsonOK(w, map[string]any{"ok": true, "key": key})
}
