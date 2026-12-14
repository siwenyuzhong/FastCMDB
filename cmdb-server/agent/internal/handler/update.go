package handler

import (
	"encoding/json"
	"net/http"

	"cmdb-agent/internal/config"
)

type UpdateHandler struct {
	config   *config.AgentConfig
	onUpdate func()
}

func NewUpdateHandler(cfg *config.AgentConfig, onUpdate func()) *UpdateHandler {
	return &UpdateHandler{
		config:  cfg,
		onUpdate: onUpdate,
	}
}

func (h *UpdateHandler) TriggerUpdate(w http.ResponseWriter, r *http.Request) {
	if h.onUpdate == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]string{"error": "update not configured"})
		return
	}

	go h.onUpdate()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]any{
		"success": true,
		"message": "update triggered",
	})
}
