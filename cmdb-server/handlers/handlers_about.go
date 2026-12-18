package handlers

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ─── 关于平台（后端版本与更新日志） ─────────────────────────────────────────

// 版本信息的载体文件随代码一起发布：VERSION 保存当前后端版本号，
// CHANGELOG.md 记录每个版本的更新内容，供顶栏「关于平台」弹窗展示。
// 发版时同步修改两处（约定见 CHANGELOG.md 头部说明）。
const (
	aboutVersionFile   = "VERSION"
	aboutChangelogFile = "CHANGELOG.md"
)

// AboutVersionEntry 是 CHANGELOG.md 中一个版本的更新内容。
type AboutVersionEntry struct {
	Version string   `json:"version"`
	Date    string   `json:"date"`
	Notes   []string `json:"notes"`
}

var (
	aboutDateRe   = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	aboutBulletRe = regexp.MustCompile(`^[-*]\s+(.*)$`)
)

// readAboutFile 读取版本相关文件：优先相对进程工作目录（与 *_config.yaml 相同的定位约定，
// 部署脚本均以 cmdb-server 目录为工作目录启动），找不到再退回可执行文件所在目录，
// 兼容从别处直接运行二进制的场景；都读不到时返回空串（页面表现为「未知版本/暂无更新内容」）。
func readAboutFile(name string) string {
	paths := []string{name}
	if exe, err := os.Executable(); err == nil {
		paths = append(paths, filepath.Join(filepath.Dir(exe), name))
	}
	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil {
			return string(data)
		}
	}
	return ""
}

// parseAboutChangelog 解析 CHANGELOG.md：仅识别「## <版本> (<日期>)」小节标题；
// 小节内「- / *」开头的行解析为一条更新说明，其余非空普通行也保留为说明，
// 「# 」大标题与首个小节之前的引导文字会被跳过。
func parseAboutChangelog(md string) []AboutVersionEntry {
	var entries []AboutVersionEntry
	var cur *AboutVersionEntry
	for _, raw := range strings.Split(md, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "## ") {
			heading := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			version := heading
			if idx := strings.IndexAny(heading, " \t("); idx >= 0 {
				version = heading[:idx]
			}
			version = strings.TrimSpace(strings.TrimPrefix(version, "v"))
			date := aboutDateRe.FindString(heading)
			entries = append(entries, AboutVersionEntry{Version: version, Date: date, Notes: []string{}})
			cur = &entries[len(entries)-1]
			continue
		}
		if cur == nil || line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := aboutBulletRe.FindStringSubmatch(line); m != nil {
			cur.Notes = append(cur.Notes, strings.TrimSpace(m[1]))
		} else {
			cur.Notes = append(cur.Notes, line)
		}
	}
	return entries
}

// GetSystemAbout GET /api/system/about
// 返回后端当前版本号与 CHANGELOG.md 解析出的各版本更新内容（需登录，不挂额外权限点：
// 「关于平台」面向所有登录用户展示，入口在顶栏用户菜单）。
// @Summary      关于平台-后端版本信息
// @Description  返回后端 VERSION 与 CHANGELOG.md 各版本更新内容
// @Tags         系统信息
// @Produce      json
// @Success      200  {object}  map[string]any
// @Router       /system/about [get]
func GetSystemAbout(w http.ResponseWriter, r *http.Request) {
	version := strings.TrimSpace(readAboutFile(aboutVersionFile))
	if version == "" {
		version = "未知"
	}
	changes := parseAboutChangelog(readAboutFile(aboutChangelogFile))
	if changes == nil {
		changes = []AboutVersionEntry{}
	}
	JsonOK(w, map[string]any{
		"version": version,
		"changes": changes,
	})
}
