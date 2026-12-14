package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"cmdb-agent/internal/heartbeat"
)

type VersionResponse struct {
	Version string `json:"version"`
}

type ConfigResponse struct {
	Content string `json:"content"`
}

type Updater struct {
	serverURL string
	client    *http.Client
	configPath string
}

func New(serverURL string, configPath string) *Updater {
	if configPath == "" {
		configPath = "configs/agent.yaml"
	}
	return &Updater{
		serverURL: serverURL,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		configPath: configPath,
	}
}

func (u *Updater) CheckAndUpdate(ctx context.Context) (updated bool, err error) {
	slog.Info("checking for agent update...")

	remoteVersion, err := u.getRemoteVersion(ctx)
	if err != nil {
		return false, fmt.Errorf("get remote version: %w", err)
	}

	currentVersion := heartbeat.Version
	slog.Info("version check", "current", currentVersion, "remote", remoteVersion)

	// only upgrade when remote version > current version
	cmp := compareVersions(remoteVersion, currentVersion)
	if cmp <= 0 {
		slog.Info("agent is up to date", "current", currentVersion, "remote", remoteVersion)
		return false, nil
	}

	slog.Info("new version available, updating...", "from", currentVersion, "to", remoteVersion)

	if err := u.downloadAndUpdate(ctx); err != nil {
		return false, fmt.Errorf("download and update: %w", err)
	}

	if err := u.updateConfig(ctx); err != nil {
		slog.Warn("config update failed, using existing config", "error", err)
	}

	slog.Info("agent updated successfully, restarting...")
	return true, nil
}

func (u *Updater) ForceUpdate(ctx context.Context) (updated bool, err error) {
	slog.Info("force update: downloading latest agent binary...")

	if err := u.downloadAndUpdate(ctx); err != nil {
		return false, fmt.Errorf("download and update: %w", err)
	}

	if err := u.updateConfig(ctx); err != nil {
		slog.Warn("config update failed, using existing config", "error", err)
	}

	slog.Info("force update completed, restarting...")
	return true, nil
}

func (u *Updater) getRemoteVersion(ctx context.Context) (string, error) {
	url := fmt.Sprintf("%s/api/agents/version/latest", u.serverURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}

	resp, err := u.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	var versionResp VersionResponse
	if err := json.NewDecoder(resp.Body).Decode(&versionResp); err != nil {
		return "", err
	}

	return versionResp.Version, nil
}

func (u *Updater) downloadAndUpdate(ctx context.Context) error {
	url := fmt.Sprintf("%s/api/agents/download?os=%s&arch=%s", u.serverURL, runtime.GOOS, runtime.GOARCH)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}

	resp, err := u.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed with status: %d", resp.StatusCode)
	}

	currentPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("get executable path: %w", err)
	}

	tmpPath := currentPath + ".tmp"
	newFile, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() {
		newFile.Close()
		os.Remove(tmpPath)
	}()

	written, err := io.Copy(newFile, resp.Body)
	if err != nil {
		return fmt.Errorf("write binary: %w", err)
	}
	slog.Info("downloaded new binary", "bytes", written)

	newFile.Close()

	if err := os.Chmod(tmpPath, 0755); err != nil {
		return fmt.Errorf("chmod: %w", err)
	}

	if err := os.Rename(tmpPath, currentPath); err != nil {
		return fmt.Errorf("replace binary: %w", err)
	}

	return nil
}

func (u *Updater) RestartProcess() error {
	currentPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("get executable path: %w", err)
	}

	slog.Info("replacing current process with new binary", "path", currentPath)

	if runtime.GOOS == "windows" {
		cmd := exec.Command(currentPath, os.Args[1:]...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("start new process: %w", err)
		}
		slog.Info("new process started, exiting current process")
		os.Exit(0)
		return nil
	}

	err = syscall.Exec(currentPath, os.Args, os.Environ())
	if err != nil {
		return fmt.Errorf("exec new binary: %w", err)
	}

	return nil
}

func (u *Updater) updateConfig(ctx context.Context) error {
	remoteConfig, err := u.downloadConfig(ctx)
	if err != nil {
		return fmt.Errorf("download config: %w", err)
	}

	existingConfig, err := os.ReadFile(u.configPath)
	if err != nil {
		if os.IsNotExist(err) {
			slog.Info("config file not found, creating from server")
			return os.WriteFile(u.configPath, []byte(remoteConfig), 0644)
		}
		return fmt.Errorf("read existing config: %w", err)
	}

	mergedConfig := u.mergeConfig(string(existingConfig), remoteConfig)

	if mergedConfig == string(existingConfig) {
		slog.Debug("config unchanged, skipping write")
		return nil
	}

	if err := os.WriteFile(u.configPath, []byte(mergedConfig), 0644); err != nil {
		return fmt.Errorf("write config: %w", err)
	}

	slog.Info("config updated successfully")
	return nil
}

func (u *Updater) downloadConfig(ctx context.Context) (string, error) {
	url := fmt.Sprintf("%s/api/agents/config/content", u.serverURL)
	
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	
	resp, err := u.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}
	
	var configResp ConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&configResp); err != nil {
		return "", err
	}
	
	return configResp.Content, nil
}

func (u *Updater) mergeConfig(existing string, remote string) string {
	agentID := u.extractValue(existing, "id")
	token := u.extractValue(existing, "token")
	
	lines := strings.Split(remote, "\n")
	var merged []string
	
	for _, line := range lines {
		if strings.Contains(line, "id:") && agentID != "" {
			merged = append(merged, "  id: "+agentID)
		} else if strings.Contains(line, "token:") && token != "" {
			merged = append(merged, "  token: "+token)
		} else {
			merged = append(merged, line)
		}
	}
	
	return strings.Join(merged, "\n")
}

func (u *Updater) extractValue(config string, key string) string {
	lines := strings.Split(config, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, key+":") {
			value := strings.TrimPrefix(trimmed, key+":")
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (u *Updater) StartPeriodicCheck(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			updated, err := u.CheckAndUpdate(ctx)
			if err != nil {
				slog.Warn("update check failed", "error", err)
				continue
			}
			if updated {
				slog.Info("agent updated, restarting process...")
				if err := u.RestartProcess(); err != nil {
					slog.Error("restart failed, exiting", "error", err)
					os.Exit(0)
				}
			}
		}
	}
}

// compareVersions compares two semver strings (e.g. "1.0.6", "1.0.7").
// Returns -1 if a < b, 0 if a == b, 1 if a > b.
func compareVersions(a, b string) int {
	va := parseVersion(a)
	vb := parseVersion(b)
	for i := 0; i < 3; i++ {
		if va[i] < vb[i] {
			return -1
		}
		if va[i] > vb[i] {
			return 1
		}
	}
	return 0
}

func parseVersion(v string) [3]int {
	parts := strings.Split(v, ".")
	var result [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n := 0
		fmt.Sscanf(parts[i], "%d", &n)
		result[i] = n
	}
	return result
}
