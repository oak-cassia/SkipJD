// Package cmdutil collapses the env-load, context-deadline, and DB-connect
// preamble shared by CLI subcommands.
package cmdutil

import (
	"context"
	"fmt"
	"time"

	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"skipjd/internal/config"
	"skipjd/internal/database"
)

// SetupContext loads .env (best-effort, errors ignored) and builds a
// context with an optional deadline. Callers must always defer the
// returned cancel; for deadline == 0 it is a no-op.
func SetupContext(deadline time.Duration) (context.Context, context.CancelFunc) {
	_ = godotenv.Load()
	if deadline > 0 {
		return context.WithTimeout(context.Background(), deadline)
	}
	return context.Background(), func() {}
}

// OpenAndMigrateDB opens the configured GORM DB (SQLite default, MySQL optional)
// and ensures all active tables are migrated.
func OpenAndMigrateDB() (*gorm.DB, error) {
	db, err := database.NewGormDB(config.LoadDatabaseConfig())
	if err != nil {
		return nil, fmt.Errorf("connect db: %w", err)
	}
	if err := database.AutoMigrate(db); err != nil {
		return nil, fmt.Errorf("migrate db: %w", err)
	}
	return db, nil
}
