package handler

import (
	"encoding/json"
	"net/http"

	"cmdb-agent/internal/config"
)

type UninstallHandler struct {
	config      *config.AgentConfig
	onUninstall func()
}

func NewUninstallHandler(cfg *config.AgentConfig, onUninstall func()) *UninstallHandler {
	return &UninstallHandler{
		config:      cfg,
		onUninstall: onUninstall,
	}
}

// TriggerUninstall 接收服务端下发的卸载指令，异步执行自我卸载（停止进程 + 删除安装目录）。
func (h *UninstallHandler) TriggerUninstall(w http.ResponseWriter, r *http.Request) {
	if h.onUninstall == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]string{"error": "uninstall not configured"})
		return
	}

	go h.onUninstall()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]any{
		"success": true,
		"message": "uninstall triggered",
	})
}
