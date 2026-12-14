// Package uninstall 实现 Agent 的自我卸载：收到卸载指令后先向服务端上报卸载完成，
// 再删除 Agent 自身安装目录（二进制 + configs/logs/scripts/models），最后退出进程。
package uninstall

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"cmdb-agent/internal/config"
)

type Uninstaller struct {
	cfg    *config.AgentConfig
	client *http.Client
}

func New(cfg *config.AgentConfig) *Uninstaller {
	return &Uninstaller{
		cfg:    cfg,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// Run 执行完整卸载流程。该函数最终会强制退出进程。
func (u *Uninstaller) Run() {
	baseDir := installDir()
	result := cleanupDir(baseDir)

	// 上报卸载结果（best-effort），服务端据此完成卸载日志并删除该 Agent 记录
	u.report("completed", "Agent卸载: "+result)

	slog.Info("uninstall finished, exiting", "detail", result)
	time.Sleep(300 * time.Millisecond)
	os.Exit(0)
}

// report 向服务端 /api/agents/uninstall-report 上报卸载状态。
func (u *Uninstaller) report(status, message string) {
	url := fmt.Sprintf("%s/api/agents/uninstall-report", u.cfg.CMDB.ServerURL)
	body, _ := json.Marshal(map[string]string{
		"agent_id": u.cfg.Agent.ID,
		"status":   status,
		"message":  message,
	})
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		slog.Warn("build uninstall report request failed", "error", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if u.cfg.CMDB.Token != "" {
		req.Header.Set("Authorization", "Bearer "+u.cfg.CMDB.Token)
	}
	resp, err := u.client.Do(req)
	if err != nil {
		slog.Warn("report uninstall failed", "error", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		slog.Warn("uninstall report non-200", "status", resp.StatusCode)
	}
}

// installDir 返回 Agent 安装目录（运行中二进制文件的父目录，已解析软链接）。
func installDir() string {
	exe, err := os.Executable()
	if err != nil {
		slog.Warn("resolve executable path failed", "error", err)
		return ""
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	return filepath.Dir(exe)
}

// safeAgentDir 校验目录确实像 Agent 安装目录，避免误删系统/用户关键路径。
func safeAgentDir(dir string) bool {
	if dir == "" {
		return false
	}
	clean := filepath.Clean(dir)
	if !filepath.IsAbs(clean) || clean == string(filepath.Separator) || clean == "." {
		return false
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && clean == filepath.Clean(home) {
		return false
	}
	// 具备 Agent 安装目录特征才允许删除（仅限 cmdb-agent，绝不误删同名的 cmdb-server 目录）
	if filepath.Base(clean) == "cmdb-agent" {
		return true
	}
	if _, err := os.Stat(filepath.Join(clean, "cmdb-agent")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(clean, "cmdb-agent.exe")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(clean, "configs", "agent.yaml")); err == nil {
		return true
	}
	return false
}

// cleanupDir 删除安装目录。Unix 可直接删除（运行中的二进制以 inode 形式存续），
// Windows 需分离子进程等待当前进程退出后再删除。返回可读结果描述。
func cleanupDir(baseDir string) string {
	if !safeAgentDir(baseDir) {
		slog.Warn("skip uninstall dir removal: path failed safety check", "dir", baseDir)
		return "进程已停止（未删除目录：路径未通过安全校验）"
	}
	if inlineRemoveSupported() {
		if err := os.RemoveAll(baseDir); err != nil {
			slog.Warn("inline remove install dir failed", "error", err, "dir", baseDir)
			return "删除安装目录失败: " + err.Error()
		}
		return "已删除安装目录 " + baseDir
	}
	if err := spawnDetachCleanup(baseDir); err != nil {
		slog.Warn("spawn detached cleanup failed", "error", err)
		return "删除安装目录失败: " + err.Error()
	}
	return "安装目录已安排删除 " + baseDir
}
