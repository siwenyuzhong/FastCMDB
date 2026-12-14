package agent

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"cmdb-agent/internal/collector"
	"cmdb-agent/internal/config"
	"cmdb-agent/internal/executor"
	"cmdb-agent/internal/heartbeat"
)

type Agent struct {
	config         *config.AgentConfig
	heartbeat      *heartbeat.Heartbeat
	collector      *collector.Collector
	executor       *executor.Executor
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	forceUpdateFunc func()
	uninstallFunc  func()
}

func New(cfg *config.AgentConfig) *Agent {
	return &Agent{
		config:    cfg,
		heartbeat: heartbeat.New(cfg),
		collector: collector.New(cfg),
		executor:  executor.New(cfg),
	}
}

func (a *Agent) Start(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	a.cancel = cancel

	slog.Info("agent starting",
		"id", a.config.Agent.ID,
		"port", a.config.Agent.Port,
		"cmdb_server", a.config.CMDB.ServerURL,
	)

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.heartbeat.Start(ctx)
	}()

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.collector.Start(ctx)
	}()

	slog.Info("agent started successfully")
}

func (a *Agent) Stop() {
	slog.Info("agent stopping...")
	if a.cancel != nil {
		a.cancel()
	}
	a.wg.Wait()
	slog.Info("agent stopped")
}

func (a *Agent) GetStatus() map[string]any {
	return map[string]any{
		"agent_id":    a.config.Agent.ID,
		"port":        a.config.Agent.Port,
		"cmdb_server": a.config.CMDB.ServerURL,
		"uptime":      time.Since(startTime).String(),
		"version":     Version,
	}
}

func (a *Agent) GetExecutor() *executor.Executor {
	return a.executor
}

func (a *Agent) OnForceUpdate(fn func()) {
	a.forceUpdateFunc = fn
	a.heartbeat.OnForceUpdate(fn)
}

func (a *Agent) OnUninstall(fn func()) {
	a.uninstallFunc = fn
	a.heartbeat.OnUninstall(fn)
}

func (a *Agent) GetUninstallFunc() func() {
	return a.uninstallFunc
}

func (a *Agent) SetUpdateResult(result, errMsg string) {
	a.heartbeat.SetUpdateResult(result, errMsg)
}

func (a *Agent) GetForceUpdateFunc() func() {
	return a.forceUpdateFunc
}

var startTime = time.Now()

const Version = "1.0.0"
