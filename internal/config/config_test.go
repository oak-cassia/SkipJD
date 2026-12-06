package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadReadsMailConfig(t *testing.T) {
	setSMTPEnv(t)

	cfg, err := LoadSMTPConfig()
	require.NoError(t, err)

	assert.Equal(t, "smtp.example.com", cfg.SMTPHost)
	assert.Equal(t, 587, cfg.SMTPPort)
	assert.Equal(t, "smtp-user", cfg.SMTPUser)
	assert.Equal(t, "smtp-pass", cfg.SMTPPass)
	assert.Equal(t, "from@example.com", cfg.MailFrom)
	assert.Equal(t, "to@example.com", cfg.MailTo)
}

func TestLoadSMTPConfigWithFallbackToUsesProfileEmailWhenMailToUnset(t *testing.T) {
	setSMTPEnv(t)
	t.Setenv("MAIL_TO", "")

	cfg, err := LoadSMTPConfigWithFallbackTo("profile@example.com")
	require.NoError(t, err)

	assert.Equal(t, "profile@example.com", cfg.MailTo)
}

func TestLoadDatabaseConfigDefaultsToSQLite(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("DB_DRIVER", "")
	t.Setenv("DB_PATH", "")
	t.Setenv("SKIPJD_HOME", tmpHome)

	cfg, err := LoadDatabaseConfig()
	require.NoError(t, err)

	assert.Equal(t, DBDriverSQLite, cfg.Driver)
	assert.Equal(t, filepath.Join(tmpHome, defaultSQLiteFile), cfg.SQLitePath)
}

func TestLoadDatabaseConfigUsesExplicitSQLitePath(t *testing.T) {
	t.Setenv("DB_DRIVER", "sqlite")
	t.Setenv("DB_PATH", "/tmp/custom-skipjd.db")

	cfg, err := LoadDatabaseConfig()
	require.NoError(t, err)

	assert.Equal(t, DBDriverSQLite, cfg.Driver)
	assert.Equal(t, "/tmp/custom-skipjd.db", cfg.SQLitePath)
}

func TestLoadDatabaseConfigSupportsMySQL(t *testing.T) {
	setMySQLEnv(t)

	cfg, err := LoadDatabaseConfig()
	require.NoError(t, err)

	assert.Equal(t, DBDriverMySQL, cfg.Driver)
	assert.Equal(t, "root", cfg.DBUser)
	assert.Equal(t, "password", cfg.DBPass)
	assert.Equal(t, "127.0.0.1", cfg.DBHost)
	assert.Equal(t, "3306", cfg.DBPort)
	assert.Equal(t, "skipjd", cfg.DBName)
	assert.False(t, cfg.RequireDBTLS)
}

func TestLoadDatabaseConfigRejectsUnknownDriver(t *testing.T) {
	t.Setenv("DB_DRIVER", "postgres")

	_, err := LoadDatabaseConfig()
	require.Error(t, err)
}

func TestLoadRejectsInvalidSMTPPort(t *testing.T) {
	setSMTPEnv(t)
	t.Setenv("SMTP_PORT", "not-a-number")

	_, err := LoadSMTPConfig()
	require.Error(t, err)
}

func TestLoadRejectsNon587SMTPPort(t *testing.T) {
	setSMTPEnv(t)
	t.Setenv("SMTP_PORT", "465")

	_, err := LoadSMTPConfig()
	require.EqualError(t, err, `invalid env SMTP_PORT="465": only 587 is supported`)
}

func TestLoadRejectsMultipleMailToAddresses(t *testing.T) {
	setSMTPEnv(t)
	t.Setenv("MAIL_TO", "first@example.com,second@example.com")

	_, err := LoadSMTPConfig()
	require.Error(t, err)
}

func TestLoadRejectsMissingSMTPHost(t *testing.T) {
	setSMTPEnv(t)
	t.Setenv("SMTP_HOST", "")

	_, err := LoadSMTPConfig()
	require.EqualError(t, err, "missing required env: SMTP_HOST")
}

func setMySQLEnv(t *testing.T) {
	t.Helper()

	t.Setenv("DB_DRIVER", "mysql")
	t.Setenv("DB_USER", "root")
	t.Setenv("DB_PASS", "password")
	t.Setenv("DB_HOST", "127.0.0.1")
	t.Setenv("DB_PORT", "3306")
	t.Setenv("DB_NAME", "skipjd")
	t.Setenv("REQUIRE_DB_TLS", "false")
}

func setSMTPEnv(t *testing.T) {
	t.Helper()

	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_PORT", "587")
	t.Setenv("SMTP_USER", "smtp-user")
	t.Setenv("SMTP_PASS", "smtp-pass")
	t.Setenv("MAIL_FROM", "from@example.com")
	t.Setenv("MAIL_TO", "to@example.com")
}
