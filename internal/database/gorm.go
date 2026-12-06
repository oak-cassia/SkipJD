// Package database initializes GORM connections (SQLite default, MySQL optional)
// and manages schema migration.
package database

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"skipjd/internal/config"
	"skipjd/internal/model"

	"gorm.io/driver/mysql"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// NewGormDB opens a GORM database handle for the configured backend.
func NewGormDB(cfg config.DatabaseConfig) (*gorm.DB, error) {
	driver := cfg.Driver
	if driver == "" {
		driver = config.DBDriverSQLite
	}

	gormCfg := &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	}

	switch driver {
	case config.DBDriverSQLite:
		dsn, err := prepareSQLiteDSN(cfg.SQLitePath)
		if err != nil {
			return nil, err
		}
		return gorm.Open(sqlite.Open(dsn), gormCfg)
	case config.DBDriverMySQL:
		tlsMode := "false"
		if cfg.RequireDBTLS {
			tlsMode = "true"
		}
		dsn := fmt.Sprintf(
			"%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=UTC&tls=%s&timeout=5s&readTimeout=5s&writeTimeout=5s",
			cfg.DBUser,
			cfg.DBPass,
			cfg.DBHost,
			cfg.DBPort,
			cfg.DBName,
			tlsMode,
		)
		return gorm.Open(mysql.Open(dsn), gormCfg)
	default:
		return nil, fmt.Errorf("unsupported database driver: %q", driver)
	}
}

// AutoMigrate ensures all active skipjd tables exist.
func AutoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(
		&model.CrawlRun{},
		&model.JobPosting{},
		&model.JobPostingDuty{},
		&model.JobPostingBody{},
		&model.JobPostingImage{},
		&model.User{},
		&model.UserNotificationLog{},
	)
}

func prepareSQLiteDSN(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", errors.New("sqlite path is required")
	}
	if trimmed == ":memory:" || strings.HasPrefix(trimmed, "file:") {
		return trimmed, nil
	}

	dir := filepath.Dir(trimmed)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create sqlite dir %s: %w", dir, err)
	}
	return trimmed + "?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=ON", nil
}
