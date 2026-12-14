package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"cmdb-agent/internal/agent"
	"cmdb-agent/internal/config"
	"cmdb-agent/internal/executor"
	"cmdb-agent/internal/heartbeat"
	"cmdb-agent/internal/server"
	"cmdb-agent/internal/uninstall"
	"cmdb-agent/internal/updater"
)

var version = "1.0.0"

func main() {
	configPath := flag.String("config", "configs/agent.yaml", "path to config file")
	showVersion := flag.Bool("version", false, "show version")
	flag.Parse()

	if *showVersion {
		fmt.Printf("cmdb-agent %s\n", version)
		os.Exit(0)
	}

	// 设置版本号
	heartbeat.Version = version

	if err := run(*configPath); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(configPath string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// 启动前确保运行所需目录存在（configs / logs / scripts）
	if err := cfg.EnsureDirs(configPath); err != nil {
		return fmt.Errorf("ensure directories: %w", err)
	}

	// 自动生成缺失的默认配置与示例文件（agent.yaml / fields.json / scripts/examples），
	// 已存在的用户文件不会被覆盖。
	createdFiles, err := cfg.RestoreDefaultFiles(configPath)
	if err != nil {
		return fmt.Errorf("restore default files: %w", err)
	}

	initLogger(cfg.Agent.LogLevel, cfg.Agent.LogFile)

	if len(createdFiles) > 0 {
		slog.Info("provisioned default files", "files", createdFiles)
	}

	slog.Info("agent starting",
		"id", cfg.Agent.ID,
		"port", cfg.Agent.Port,
		"cmdb_server", cfg.CMDB.ServerURL,
	)

	// 清扫上一次异常退出（被 kill / 机器重启）残留的任务临时目录与历史版本遗留脚本
	executor.CleanupStaleTaskDirs()

	// 检查更新
	if cfg.Update.Enabled {
		u := updater.New(cfg.CMDB.ServerURL, configPath)
		updated, err := u.CheckAndUpdate(context.Background())
		if err != nil {
			slog.Warn("update check failed", "error", err)
		} else if updated {
			slog.Info("agent updated, restarting process...")
			if err := u.RestartProcess(); err != nil {
				slog.Error("restart failed, exiting", "error", err)
				os.Exit(0)
			}
		}
	}

	a := agent.New(cfg)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if cfg.Update.Enabled {
		u := updater.New(cfg.CMDB.ServerURL, configPath)
		a.OnForceUpdate(func() {
			slog.Info("force update triggered by server")
			updated, err := u.ForceUpdate(ctx)
			if err != nil {
				slog.Warn("force update failed", "error", err)
				a.SetUpdateResult("failed", err.Error())
				return
			}
			if updated {
				slog.Info("force update successful, reporting and restarting...")
				a.SetUpdateResult("success", "Agent updated successfully")
				time.Sleep(2 * time.Second)
				if err := u.RestartProcess(); err != nil {
					slog.Error("restart failed", "error", err)
					os.Exit(1)
				}
			} else {
				a.SetUpdateResult("success", "Agent is already up to date")
			}
		})
	}

	// 卸载：自我销毁（停止进程 + 删除安装目录），供服务端直接下发与心跳下发共用
	uninstaller := uninstall.New(cfg)
	a.OnUninstall(uninstaller.Run)

	srv := server.New(cfg, a)
	a.Start(ctx)

	// 启动定时更新检查
	if cfg.Update.Enabled && cfg.Update.CheckInterval > 0 {
		u := updater.New(cfg.CMDB.ServerURL, configPath)
		go u.StartPeriodicCheck(ctx, time.Duration(cfg.Update.CheckInterval)*time.Second)
	}

	go func() {
		if err := srv.Start(ctx); err != nil {
			slog.Error("http server error", "error", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down agent...")
	a.Stop()
	srv.Stop()
	slog.Info("agent stopped")

	return nil
}

func initLogger(level string, logFile string) {
	var logLevel slog.Level
	switch level {
	case "debug":
		logLevel = slog.LevelDebug
	case "info":
		logLevel = slog.LevelInfo
	case "warn":
		logLevel = slog.LevelWarn
	case "error":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}

	var handler slog.Handler
	opts := &slog.HandlerOptions{Level: logLevel}

	if logFile != "" {
		dir := filepath.Dir(logFile)
		if err := os.MkdirAll(dir, 0755); err != nil {
			fmt.Fprintf(os.Stderr, "create log dir: %v\n", err)
		}
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			fmt.Fprintf(os.Stderr, "open log file: %v, fallback to stdout\n", err)
			handler = slog.NewJSONHandler(os.Stdout, opts)
		} else {
			// 同时写入文件和控制台
			multiWriter := io.MultiWriter(os.Stdout, f)
			handler = slog.NewJSONHandler(multiWriter, opts)
		}
	} else {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}

	logger := slog.New(handler)
	slog.SetDefault(logger)
}
