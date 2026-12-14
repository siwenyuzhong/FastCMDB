package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

func SetupLogger(serviceName string) *slog.Logger {
	const logDir = "logs"

	if err := os.MkdirAll(logDir, 0755); err != nil {
		slog.Warn("cannot create log directory, falling back to stderr",
			"dir", logDir, "error", err)
		return newStderrLogger()
	}

	rf := &rotatingFile{
		baseDir:     logDir,
		serviceName: serviceName,
	}
	if err := rf.rotate(); err != nil {
		slog.Warn("cannot open log file, falling back to stderr",
			"error", err)
		return newStderrLogger()
	}

	handler := slog.NewJSONHandler(rf, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})

	slog.Info("logger initialized", "service", serviceName, "log_file", rf.currentPath())
	return slog.New(handler)
}

func NewWriter(serviceName string) (io.Writer, error) {
	const logDir = "logs"
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, err
	}
	rf := &rotatingFile{
		baseDir:     logDir,
		serviceName: serviceName,
	}
	if err := rf.rotate(); err != nil {
		return nil, err
	}
	return rf, nil
}

func Logf(serviceName string, format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	fmt.Printf("[%s] %s %s\n", serviceName, time.Now().Format("2006-01-02 15:04:05"), msg)
}

func newStderrLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
}

type rotatingFile struct {
	mu          sync.Mutex
	baseDir     string
	serviceName string
	currentDate string
	file        *os.File
}

func (r *rotatingFile) currentPath() string {
	return filepath.Join(r.baseDir, fmt.Sprintf("%s-%s.log", r.serviceName, r.currentDate))
}

func (r *rotatingFile) rotate() error {
	today := time.Now().Format("2006-01-02")
	if today == r.currentDate && r.file != nil {
		return nil
	}

	if r.file != nil {
		r.file.Close()
	}

	logPath := filepath.Join(r.baseDir, fmt.Sprintf("%s-%s.log", r.serviceName, today))
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}

	r.file = f
	r.currentDate = today
	return nil
}

func (r *rotatingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.rotate(); err != nil {
		return 0, err
	}
	return r.file.Write(p)
}
