package handler

import (
	"net/http"
	"time"

	"cmdb-agent/internal/agent"
)

type StatusHandler struct {
	*Handler
	agent *agent.Agent
}

func NewStatusHandler(h *Handler, a *agent.Agent) *StatusHandler {
	return &StatusHandler{
		Handler: h,
		agent:   a,
	}
}

func (h *StatusHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	status := map[string]any{
		"status":    "running",
		"timestamp": time.Now().Format(time.RFC3339),
		"agent":     h.agent.GetStatus(),
	}

	h.successResponse(w, status)
}
