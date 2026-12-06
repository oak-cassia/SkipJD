package database

import (
	"path/filepath"
	"testing"

	"skipjd/internal/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewGormDBCreatesSQLiteFileAndMigrates(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nested", "skipjd.db")

	db, err := NewGormDB(config.DatabaseConfig{
		Driver:     config.DBDriverSQLite,
		SQLitePath: dbPath,
	})
	require.NoError(t, err)
	require.NoError(t, AutoMigrate(db))

	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Ping())
	require.NoError(t, sqlDB.Close())

	assert.FileExists(t, dbPath)
}

func TestNewGormDBRejectsUnsupportedDriver(t *testing.T) {
	_, err := NewGormDB(config.DatabaseConfig{Driver: "oracle"})
	require.Error(t, err)
}
