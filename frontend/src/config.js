// 运行时配置：每个配置项只允许一个来源，避免 local_config.yaml 与 dist/env.js 两边重复填写、互相打架。
//
// 唯一来源约定
//   1. 后端 local_config.yaml → 启动时同步进 config 表 → /api/config/runtime（window.__RUNTIME_CONFIG__）
//      登录页品牌/注册开关/登录方式/通知方式白名单/方舟开关等，一律以服务端为准；
//      Agent 服务地址与巡检报告链接不再有任何配置项，由后端从请求头自动获取后下发。
//   2. dist/env.js（window.__ENV__）只保留一个真正属于浏览器侧、且必须在调用后端之前确定的键：
//      CMDB_API_BASE —— 留空=相对当前域名走 /api（同域/Nginx 反代，推荐且为默认）；
//      前后端分离/跨域部署才填 API 完整入口。其余键不要再写在这里。
//   3. env.js 里的兜底值只在后端不可达时生效（作为 fallback，不作为常规配置入口）。

const env = (() => {
    try { return window.__ENV__ || {}; } catch { return {}; }
})();

let runtimeConfig = null;
let runtimeConfigPromise = null;

// 启动时从后端获取运行时配置
export function initRuntimeConfig() {
    if (runtimeConfigPromise) return runtimeConfigPromise;
    const base = getCmdbApiBase();
    runtimeConfigPromise = fetch(`${base}/api/config/runtime`)
        .then(res => res.ok ? res.json() : null)
        .then(data => {
            if (data) {
                runtimeConfig = data;
                window.__RUNTIME_CONFIG__ = data;
            }
            return data;
        })
        .catch(() => null);
    return runtimeConfigPromise;
}

export function getRuntimeConfig() {
    return runtimeConfig;
}

function sanitizeApiBase(url) {
    if (!url || typeof url !== 'string') return '';
    const trimmed = url.trim();
    // 浏览器环境拦截 0.0.0.0 非法请求主机，自动转为 localhost
    return trimmed.replace(/^https?:\/\/0\.0\.0\.0(?::(\d+))?/, (match, port) => {
        const protocol = match.startsWith('https') ? 'https:' : 'http:';
        return port ? `${protocol}//localhost:${port}` : `${protocol}//localhost`;
    });
}

function trimSlash(url) {
    return (url || '').replace(/\/$/, '');
}

function currentRuntime() {
    return runtimeConfig || (typeof window !== 'undefined' ? window.__RUNTIME_CONFIG__ : null) || null;
}

// CMDB API 入口：浏览器侧唯一来源是 env.js。后端已没有 CMDB_API_BASE 这个配置项
// （后端自调地址由 SERVER.port 推导，与浏览器无关），runtime 也不再下发它。
//
// 同域部署（env.js 留空）时返回当前页面 origin 而不是空串：
// 全站有 30 多处 `if (!cmdbBase) return;` 的写法，把空串当作「配置还没就绪」，
// 返回空串会让页面永远停在加载中（表现为页面打不开）。origin 拼出来的 URL 与
// 相对路径 /api/xxx 是同一个请求（同源、无跨域），行为完全一致且不会触发那些守卫。
export function getCmdbApiBase() {
    const fromEnv = sanitizeApiBase(env.CMDB_API_BASE || '');
    if (fromEnv) return trimSlash(fromEnv);
    try {
        const origin = trimSlash(window.location.origin);
        // 极端场景（origin 为 null/file:// 等）退回相对路径，保持原语义
        return origin.startsWith('http') ? origin : '';
    } catch {
        return '';
    }
}

// 品牌图片地址解析：上传接口返回的是 /api/brand-images/files/xxx，
// 跨域部署时相对路径会指向前端域名，需要补上后端入口；本地路径 ./config/imgs 转绝对路径。
export function resolveBrandImageUrl(raw) {
    const v = String(raw || '').trim();
    if (!v) return '';
    if (/^(https?:)?\/\//i.test(v) || v.startsWith('data:') || v.startsWith('blob:')) return v;
    if (v.startsWith('/api/')) return trimSlash(getCmdbApiBase()) + v;
    return v.replace(/^\.\//, '/');
}

// 以下服务已统一并入 cmdb-server，全部复用同一个入口，不再各自保留配置项
export function getFlaskApiBase() {
    return getCmdbApiBase();
}

export function getAiGraphApiBase() {
    return getCmdbApiBase();
}

export function getMonitorApiBase() {
    return getCmdbApiBase();
}

export function getAssistantApiBase() {
    const base = getCmdbApiBase();
    return base.endsWith('/api/assistant') ? base : trimSlash(base) + '/api/assistant';
}

// Agent 下载/回调使用的 CMDB 对外地址：完全由后端自动获取（/api/config/runtime 下发
// AGENT_SERVER_URL / AGENT_URL_CANDIDATES），local_config.yaml 与 dist/env.js 都没有这个配置项了。
// 优先级：安装弹窗手选(只影响本机 localStorage) > 后端学习到的访问地址 > 浏览器当前地址。
const AGENT_URL_STORAGE_KEY = 'cmdb.agentServerUrl';

export function getAgentServerUrl() {
    const rc = currentRuntime();
    try {
        const picked = localStorage.getItem(AGENT_URL_STORAGE_KEY);
        if (picked) return trimSlash(sanitizeApiBase(picked));
    } catch { /* 隐私模式等场景忽略 */ }
    const fromRequest = sanitizeApiBase(rc?.AGENT_SERVER_URL || '');
    if (fromRequest) return trimSlash(fromRequest);
    try {
        return trimSlash(window.location.origin);
    } catch {
        return '';
    }
}

// 安装弹窗可切换的服务地址候选：后端下发（当前访问地址 / 浏览器前端地址 /
// Agent 现网在用地址 / 后端直连），外加浏览器地址，保证任何部署形态下都有可用选项。
export function getAgentUrlCandidates() {
    const rc = currentRuntime();
    const out = [];
    const seen = new Set();
    const push = (url, label) => {
        const u = trimSlash(sanitizeApiBase(url || ''));
        if (!u || seen.has(u)) return;
        seen.add(u);
        out.push({url: u, label: label || u});
    };
    (rc?.AGENT_URL_CANDIDATES || []).forEach(c => push(c?.url, c?.label));
    try {
        push(window.location.origin, '当前浏览器地址');
    } catch { /* SSR/异常环境忽略 */ }
    return out;
}

export function setAgentServerUrlOverride(url) {
    const u = trimSlash(sanitizeApiBase(url || ''));
    try {
        if (!u) localStorage.removeItem(AGENT_URL_STORAGE_KEY);
        else localStorage.setItem(AGENT_URL_STORAGE_KEY, u);
    } catch { /* ignore */ }
    return u;
}

export function clearAgentServerUrlOverride() {
    try { localStorage.removeItem(AGENT_URL_STORAGE_KEY); } catch { /* ignore */ }
}

// 登录页品牌：后端 local_config.yaml 的 LOGIN_PAGE 为唯一来源，env.js 仅作后端不可达时的兜底
export function getLoginPageBranding() {
    return currentRuntime()?.LOGIN_PAGE || env.LOGIN_PAGE || null;
}

// 品牌 Logo：唯一来源 LOGIN_PAGE.brand_badge（后端未配置时就是「没有 Logo」）。
// 不要再回落到 '/config/imgs/logo.png'——那个文件随前端一起打包进 dist，会让全新部署
// （config 表里还没有 LOGIN_PAGE）显示出一个根本没配置过的公司 Logo。
// 兼容历史用法：brand_badge 也可以填 emoji/纯文字（如 "🦏"），此时返回 type='text'。
export function getBrandLogo() {
    const raw = String(getLoginPageBranding()?.brand_badge || '').trim();
    if (!raw) return null;
    if (/\.(png|jpe?g|gif|svg|ico|webp|bmp)$/i.test(raw)) {
        return {type: 'image', value: resolveBrandImageUrl(raw)};
    }
    return {type: 'text', value: raw};
}

// 品牌标题：唯一来源 LOGIN_PAGE.index_title / brand_title；未配置就返回空串（调用方不渲染），
// 不要再写死公司名做默认值，否则全新部署会凭空显示一个根本没配置过的品牌。
export function getBrandTitle() {
    const b = getLoginPageBranding();
    return String(b?.index_title || b?.brand_title || '').trim();
}

export function isArkLoginEnabled() {
    // 方舟(ARK)三方登录是否启用，由后端 /api/config/runtime 下发的 ARK.enabled 决定
    return currentRuntime()?.ARK?.enabled === true;
}

export function getLoginMode() {
    // 登录方式显示模式：common=仅普通登录 / ark=仅方舟登录 / all=两者都显示
    const rc = currentRuntime();
    const mode = (rc?.LOGIN_PAGE?.login_mode || env.LOGIN_PAGE?.login_mode || 'all')
        .toString().trim().toLowerCase();
    return ['common', 'ark', 'all'].includes(mode) ? mode : 'all';
}

export function isRegistrationEnabled() {
    // 唯一来源：后端 local_config.yaml LOGIN_PAGE.enable_registration；
    // 仅当后端不可达（拿不到 runtime）时才用 env.js 的 ENABLE_REGISTRATION 兜底
    const rc = currentRuntime();
    const loginPage = rc?.LOGIN_PAGE;
    if (loginPage && loginPage.enable_registration !== undefined) {
        return loginPage.enable_registration === true;
    }
    if (env.ENABLE_REGISTRATION !== undefined) {
        return env.ENABLE_REGISTRATION === true;
    }
    // 后端与 env.js 都没给出时默认开启
    return true;
}

// 导航栏样式：个人设置优先，其次是全局默认（「配置管理」页 NAVIGATIONBAR_STYLE，经 /api/config/runtime 下发）。
// 个人设置存服务端（users.nav_style），并用 localStorage 缓存当前用户的值，保证刷新后首屏即为正确布局。
// sidebar=左侧侧边栏导航（默认）；launchpad=隐藏侧边栏，顶栏标题右侧的 Launchpad 图标启动模块宫格。
const USER_NAV_STYLE_CACHE_KEY = 'cmdb-nav-style';

export function getUserNavStyleCache() {
    const v = (localStorage.getItem(USER_NAV_STYLE_CACHE_KEY) || '').trim().toLowerCase();
    return ['sidebar', 'launchpad'].includes(v) ? v : '';
}

// persistUserNavStyle 写入服务端下发的个人偏好到本地缓存；'' 表示跟随全局默认（清除缓存）。
export function persistUserNavStyle(style) {
    const v = String(style || '').trim().toLowerCase();
    if (v === 'sidebar' || v === 'launchpad') localStorage.setItem(USER_NAV_STYLE_CACHE_KEY, v);
    else localStorage.removeItem(USER_NAV_STYLE_CACHE_KEY);
}

export function clearUserNavStyleCache() {
    localStorage.removeItem(USER_NAV_STYLE_CACHE_KEY);
}

export function getNavigationbarStyle() {
    const mine = getUserNavStyleCache();
    if (mine) return mine;
    const rc = currentRuntime();
    const style = String(rc?.NAVIGATIONBAR_STYLE || env.NAVIGATIONBAR_STYLE || 'sidebar')
        .trim().toLowerCase();
    return ['sidebar', 'launchpad'].includes(style) ? style : 'sidebar';
}

export function getNotificationWays() {
    // 唯一来源：后端 local_config.yaml NOTIFICATION.ways（经 /api/config/runtime 下发）；
    // 其次 env.js 兜底，最后用默认全量列表
    const DEFAULT_WAYS = ["邮件通知", "企业微信", "飞书通知", "钉钉通知", "Webhook"];
    const fromApi = currentRuntime()?.NOTIFICATION_WAYS;
    if (Array.isArray(fromApi) && fromApi.length) return fromApi;
    const fromEnv = env.NOTIFICATION_WAYS;
    if (Array.isArray(fromEnv) && fromEnv.length) return fromEnv;
    return DEFAULT_WAYS;
}

export function loadConfig() {
    return runtimeConfigPromise || Promise.resolve(runtimeConfig);
}
