package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gorilla/mux"

	"cmdb-agent/internal/agent"
	"cmdb-agent/internal/config"
	"cmdb-agent/internal/handler"
)

type Server struct {
	config *config.AgentConfig
	server *http.Server
}

func New(cfg *config.AgentConfig, a *agent.Agent) *Server {
	r := mux.NewRouter()

	h := handler.New(cfg)
	execHandler := handler.NewExecHandler(h, a.GetExecutor())
	statusHandler := handler.NewStatusHandler(h, a)
	updateHandler := handler.NewUpdateHandler(cfg, a.GetForceUpdateFunc())
	uninstallHandler := handler.NewUninstallHandler(cfg, a.GetUninstallFunc())

	api := r.PathPrefix("/api/v1").Subrouter()

	api.HandleFunc("/status", statusHandler.GetStatus).Methods("GET")
	api.HandleFunc("/exec", execHandler.Execute).Methods("POST")
	api.HandleFunc("/exec/task/{id}", execHandler.GetTask).Methods("GET")
	api.HandleFunc("/exec/task/{id}", execHandler.CancelTask).Methods("DELETE")
	api.HandleFunc("/update", updateHandler.TriggerUpdate).Methods("POST")
	api.HandleFunc("/uninstall", uninstallHandler.TriggerUninstall).Methods("POST")

	r.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	}).Methods("GET")

	// /api/v1/exec 是同步接口：响应要等脚本跑完才写出。
	// WriteTimeout 若小于脚本执行超时（默认 300s），长任务的响应会写回失败，
	// 这里按「脚本超时 + 排队余量」放宽。
	writeTimeout := time.Duration(cfg.Executor.Timeout) * time.Second
	if writeTimeout <= 0 {
		writeTimeout = 300 * time.Second
	}
	writeTimeout += 5 * time.Minute

	return &Server{
		config: cfg,
		server: &http.Server{
			Addr:         cfg.GetListenAddr(),
			Handler:      r,
			ReadTimeout:  30 * time.Second,
			WriteTimeout: writeTimeout,
			IdleTimeout:  60 * time.Second,
		},
	}
}

func (s *Server) Start(ctx context.Context) error {
	slog.Info("http server starting", "addr", s.config.GetListenAddr())

	go func() {
		<-ctx.Done()
		slog.Info("http server shutting down...")
		s.server.Shutdown(context.Background())
	}()

	if err := s.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}

	return nil
}

func (s *Server) Stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.server.Shutdown(ctx)
}
