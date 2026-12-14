package handler

import (
	"encoding/json"
	"net/http"

	"cmdb-agent/internal/config"
)

type Handler struct {
	config *config.AgentConfig
}

func New(cfg *config.AgentConfig) *Handler {
	return &Handler{
		config: cfg,
	}
}

func (h *Handler) jsonResponse(w http.ResponseWriter, data any, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(data)
}

func (h *Handler) errorResponse(w http.ResponseWriter, message string, statusCode int) {
	h.jsonResponse(w, map[string]string{
		"error": message,
	}, statusCode)
}

func (h *Handler) successResponse(w http.ResponseWriter, data any) {
	h.jsonResponse(w, map[string]any{
		"success": true,
		"data":    data,
	}, http.StatusOK)
}
