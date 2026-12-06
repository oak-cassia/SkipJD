// Package cmdutil collapses the env-load, context-deadline, and DB-connect
// preamble shared by CLI subcommands.
package cmdutil

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"skipjd/internal/config"
	"skipjd/internal/database"
)

// SetupContext loads environment variables from ./.env and then falls back to
// ~/.skipjd/.env (without overriding already-set variables), and builds a
// context with an optional deadline. Callers must always defer the returned
// cancel; for deadline == 0 it is a no-op.
func SetupContext(deadline time.Duration) (context.Context, context.CancelFunc) {
	LoadEnvFiles()
	if deadline > 0 {
		return context.WithTimeout(context.Background(), deadline)
	}
	return context.Background(), func() {}
}

// LoadEnvFiles loads ./.env first and then <SKIPJD_HOME>/.env (default
// ~/.skipjd/.env) as a fallback so skipjd works reliably from any working
// directory (e.g. launchd or scheduled runs). Existing process environment
// variables always take precedence.
func LoadEnvFiles() {
	_ = godotenv.Load(".env")
	if homeDir, err := config.DefaultHomeDir(); err == nil && homeDir != "" {
		_ = godotenv.Load(filepath.Join(homeDir, ".env"))
	}
}

// OpenAndMigrateDB opens the configured GORM DB (SQLite default, MySQL optional)
// and ensures all active tables are migrated.
func OpenAndMigrateDB() (*gorm.DB, error) {
	cfg, err := config.LoadDatabaseConfig()
	if err != nil {
		return nil, fmt.Errorf("load db config: %w", err)
	}
	db, err := database.NewGormDB(cfg)
	if err != nil {
		return nil, fmt.Errorf("connect db: %w", err)
	}
	if err := database.AutoMigrate(db); err != nil {
		return nil, fmt.Errorf("migrate db: %w", err)
	}
	return db, nil
}
