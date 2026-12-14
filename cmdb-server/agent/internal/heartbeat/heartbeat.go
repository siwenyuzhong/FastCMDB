package heartbeat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime"
	"time"

	"cmdb-agent/internal/config"
)

type Heartbeat struct {
	config           *config.AgentConfig
	client           *http.Client
	onForceUpdate    func()
	onUninstall      func()
	lastUpdateResult string
	lastUpdateError  string
}

type HeartbeatPayload struct {
	AgentID      string    `json:"agent_id"`
	DeviceID     int       `json:"device_id"`
	Hostname     string    `json:"hostname"`
	IP           string    `json:"ip"`
	OS           string    `json:"os"`
	OSVersion    string    `json:"os_version"`
	Arch         string    `json:"arch"`
	AgentVersion string    `json:"agent_version"`
	Uptime       int64     `json:"uptime"`
	Timestamp    time.Time `json:"timestamp"`
	UpdateResult string    `json:"update_result,omitempty"`
	UpdateError  string    `json:"update_error,omitempty"`
	// ModelScriptsState 上报本地 models 目录已纳管脚本的状态，用于服务端标记同步情况。
	ModelScriptsState []ModelScriptState `json:"model_scripts_state,omitempty"`
}

type HeartbeatResponse struct {
	Status        string             `json:"status"`
	Message       string             `json:"message"`
	LatestVersion string             `json:"latest_version,omitempty"`
	ForceUpdate   bool               `json:"force_update,omitempty"`
	Uninstall     bool               `json:"uninstall,omitempty"`
	ModelScripts  []ModelScriptBrief `json:"model_scripts,omitempty"`
}

func New(cfg *config.AgentConfig) *Heartbeat {
	return &Heartbeat{
		config: cfg,
		client: &http.Client{
			Timeout: time.Duration(cfg.CMDB.ConnectTimeout) * time.Second,
		},
	}
}

func (h *Heartbeat) OnForceUpdate(fn func()) {
	h.onForceUpdate = fn
}

func (h *Heartbeat) OnUninstall(fn func()) {
	h.onUninstall = fn
}

func (h *Heartbeat) SetUpdateResult(result, errMsg string) {
	h.lastUpdateResult = result
	h.lastUpdateError = errMsg
}

func (h *Heartbeat) Start(ctx context.Context) {
	slog.Info("heartbeat started",
		"interval", h.config.CMDB.HeartbeatInterval,
	)

	h.send(ctx)

	ticker := time.NewTicker(time.Duration(h.config.CMDB.HeartbeatInterval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			slog.Info("heartbeat stopped")
			return
		case <-ticker.C:
			h.send(ctx)
		}
	}
}

func (h *Heartbeat) send(ctx context.Context) {
	payload := h.buildPayload()

	data, err := json.Marshal(payload)
	if err != nil {
		slog.Error("heartbeat marshal error", "error", err)
		return
	}

	url := fmt.Sprintf("%s/api/agents/heartbeat", h.config.CMDB.ServerURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		slog.Error("heartbeat request error", "error", err)
		return
	}

	req.Header.Set("Content-Type", "application/json")
	if h.config.CMDB.Token != "" {
		req.Header.Set("Authorization", "Bearer "+h.config.CMDB.Token)
	}

	resp, err := h.client.Do(req)
	if err != nil {
		slog.Warn("heartbeat send failed", "error", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		slog.Warn("heartbeat response error", "status", resp.StatusCode)
		return
	}

	var heartbeatResp HeartbeatResponse
	if err := json.NewDecoder(resp.Body).Decode(&heartbeatResp); err == nil {
		// 应用服务端下发的模型采集脚本到本地 models 目录
		if len(heartbeatResp.ModelScripts) > 0 {
			names := make([]string, 0, len(heartbeatResp.ModelScripts))
			for _, s := range heartbeatResp.ModelScripts {
				names = append(names, s.Name)
			}
			slog.Info("heartbeat received model scripts", "count", len(heartbeatResp.ModelScripts), "scripts", names)
		}
		h.applyModelScripts(heartbeatResp.ModelScripts)

		if heartbeatResp.LatestVersion != "" && heartbeatResp.LatestVersion != Version {
			slog.Info("new version available", "current", Version, "latest", heartbeatResp.LatestVersion)
		}
		if heartbeatResp.ForceUpdate {
			slog.Info("server requested force update")
			if h.onForceUpdate != nil {
				go h.onForceUpdate()
			}
		}
		if heartbeatResp.Uninstall {
			slog.Info("server requested uninstall, self-destructing...")
			if h.onUninstall != nil {
				go h.onUninstall()
			}
		}
	}

	slog.Debug("heartbeat sent successfully")
}

func (h *Heartbeat) buildPayload() *HeartbeatPayload {
	hostname, _ := os.Hostname()

	payload := &HeartbeatPayload{
		AgentID:      h.config.Agent.ID,
		DeviceID:     h.config.Agent.DeviceID,
		Hostname:     hostname,
		IP:           getLocalIP(),
		OS:           runtime.GOOS,
		OSVersion:    getOSVersion(),
		Arch:         runtime.GOARCH,
		AgentVersion: Version,
		Timestamp:    time.Now(),
	}

	payload.ModelScriptsState = h.localModelState()

	if h.lastUpdateResult != "" {
		payload.UpdateResult = h.lastUpdateResult
		payload.UpdateError = h.lastUpdateError
		h.lastUpdateResult = ""
		h.lastUpdateError = ""
	}

	return payload
}

func getLocalIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "127.0.0.1"
	}
	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() {
			if ipNet.IP.To4() != nil {
				return ipNet.IP.String()
			}
		}
	}
	return "127.0.0.1"
}

func getOSVersion() string {
	switch runtime.GOOS {
	case "linux":
		return readLinuxVersion()
	case "windows":
		return runtime.GOOS
	case "darwin":
		return "macOS"
	default:
		return runtime.GOOS
	}
}

func readLinuxVersion() string {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "unknown"
	}

	var name, version string
	for _, line := range splitLines(string(data)) {
		if len(line) > 11 && line[:11] == "PRETTY_NAME" {
			name = line[12:]
			if len(name) > 2 {
				name = name[1 : len(name)-1]
			}
		}
		if len(line) > 8 && line[:8] == "VERSION=" {
			version = line[9:]
			if len(version) > 2 {
				version = version[1 : len(version)-1]
			}
		}
	}

	if name != "" {
		return name
	}
	if version != "" {
		return version
	}
	return "Linux"
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

var Version = "1.0.0"
