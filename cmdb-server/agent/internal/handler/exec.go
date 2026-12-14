package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"cmdb-agent/internal/executor"
)

type ExecHandler struct {
	*Handler
	executor *executor.Executor
}

func NewExecHandler(h *Handler, exec *executor.Executor) *ExecHandler {
	return &ExecHandler{
		Handler:  h,
		executor: exec,
	}
}

func (h *ExecHandler) Execute(w http.ResponseWriter, r *http.Request) {
	var req executor.ExecRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.errorResponse(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.ScriptType == "" {
		h.errorResponse(w, "script_type is required", http.StatusBadRequest)
		return
	}

	if req.Content == "" {
		h.errorResponse(w, "content is required", http.StatusBadRequest)
		return
	}

	if req.TaskID == "" {
		req.TaskID = uuid.New().String()
	}

	if req.Params == nil {
		req.Params = make(map[string]string)
	}

	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(h.config.Executor.Timeout)*time.Second)
	defer cancel()

	resp, err := h.executor.Execute(ctx, &req)
	if err != nil {
		slog.Error("execute error", "error", err)
		h.errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}

	h.successResponse(w, resp)
}

func (h *ExecHandler) GetTask(w http.ResponseWriter, r *http.Request) {
	taskID := mux.Vars(r)["id"]
	if taskID == "" {
		h.errorResponse(w, "task id is required", http.StatusBadRequest)
		return
	}

	task := h.executor.GetTask(taskID)
	if task == nil {
		h.errorResponse(w, "task not found", http.StatusNotFound)
		return
	}

	h.successResponse(w, task)
}

// CancelTask 终止正在执行的脚本任务（下发方点击「取消」时调用）。
// 任务已结束时返回 cancelled=false，仍为 200，便于调用方幂等重试。
func (h *ExecHandler) CancelTask(w http.ResponseWriter, r *http.Request) {
	taskID := mux.Vars(r)["id"]
	if taskID == "" {
		h.errorResponse(w, "task id is required", http.StatusBadRequest)
		return
	}

	cancelled := h.executor.Cancel(taskID)
	h.successResponse(w, map[string]any{
		"task_id":   taskID,
		"cancelled": cancelled,
	})
}
