package db

import (
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	_ "github.com/lib/pq"
)

const (
	DefaultMaxOpenConns    = 15
	DefaultMaxIdleConns    = 5
	DefaultConnMaxLifetime = 30
	DefaultConnMaxIdleTime = 10
)

type Config struct {
	Host     string
	Port     int
	Username string
	Password string
	Database string

	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime int
	ConnMaxIdleTime int

	Timezone        string
	ApplicationName string
}

func Connect(cfg Config) (*sql.DB, error) {
	if cfg.Database == "" {
		cfg.Database = "lx_ai_cmdb"
	}
	if cfg.MaxOpenConns <= 0 {
		cfg.MaxOpenConns = DefaultMaxOpenConns
	}
	if cfg.MaxIdleConns <= 0 {
		cfg.MaxIdleConns = DefaultMaxIdleConns
	}
	if cfg.ConnMaxLifetime <= 0 {
		cfg.ConnMaxLifetime = DefaultConnMaxLifetime
	}
	if cfg.ConnMaxIdleTime <= 0 {
		cfg.ConnMaxIdleTime = DefaultConnMaxIdleTime
	}
	if cfg.Timezone == "" {
		cfg.Timezone = "Asia/Shanghai"
	}
	if cfg.ApplicationName == "" {
		cfg.ApplicationName = "app"
	}

	dsn := fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=disable timezone=%s connect_timeout=10 application_name=%s",
		cfg.Host, cfg.Port, cfg.Username, cfg.Password, cfg.Database, cfg.Timezone, cfg.ApplicationName,
	)

	sqlDB, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(time.Duration(cfg.ConnMaxLifetime) * time.Minute)
	sqlDB.SetConnMaxIdleTime(time.Duration(cfg.ConnMaxIdleTime) * time.Minute)

	if err := sqlDB.Ping(); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}

	slog.Info("database connected",
		"host", cfg.Host,
		"port", cfg.Port,
		"database", cfg.Database,
		"max_open", cfg.MaxOpenConns,
		"max_idle", cfg.MaxIdleConns,
		"max_lifetime_min", cfg.ConnMaxLifetime,
		"max_idle_time_min", cfg.ConnMaxIdleTime,
	)

	return sqlDB, nil
}

func ConnectFromYAML(host string, port int, user, password, dbname string,
	maxOpen, maxIdle, maxLifetime, maxIdleTime int) (*sql.DB, error) {

	return Connect(Config{
		Host:            host,
		Port:            port,
		Username:        user,
		Password:        password,
		Database:        dbname,
		MaxOpenConns:    maxOpen,
		MaxIdleConns:    maxIdle,
		ConnMaxLifetime: maxLifetime,
		ConnMaxIdleTime: maxIdleTime,
	})
}
