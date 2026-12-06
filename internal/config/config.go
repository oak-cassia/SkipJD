// Package config loads environment-driven database and SMTP configuration.
package config

import (
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// DBDriverSQLite selects the local SQLite database backend (default).
	DBDriverSQLite = "sqlite"
	// DBDriverMySQL selects the MySQL database backend.
	DBDriverMySQL = "mysql"

	requiredSMTPPort  = 587
	defaultHomeDir    = ".skipjd"
	defaultSQLiteFile = "skipjd.db"
)

// SMTPConfig holds the SMTP credentials and addresses used by the mailer.
type SMTPConfig struct {
	SMTPHost string
	SMTPPort int
	SMTPUser string
	SMTPPass string
	MailFrom string
	MailTo   string
}

// DatabaseConfig holds connection settings for either SQLite or MySQL.
type DatabaseConfig struct {
	Driver       string
	SQLitePath   string
	DBUser       string
	DBPass       string
	DBHost       string
	DBPort       string
	DBName       string
	RequireDBTLS bool
}

// DefaultHomeDir returns the skipjd data directory (~/.skipjd, or SKIPJD_HOME when set).
func DefaultHomeDir() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("SKIPJD_HOME")); custom != "" {
		return expandTilde(custom)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, defaultHomeDir), nil
}

// DefaultSQLitePath returns the default SQLite database file path (<home>/skipjd.db).
func DefaultSQLitePath() (string, error) {
	dir, err := DefaultHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, defaultSQLiteFile), nil
}

// ExpandPath expands a leading "~/" to the user's home directory.
func ExpandPath(raw string) (string, error) {
	return expandTilde(strings.TrimSpace(raw))
}

// LoadDatabaseConfig reads database configuration from environment variables.
// When DB_DRIVER is unset or "sqlite", it uses a local SQLite database at
// DB_PATH (defaulting to ~/.skipjd/skipjd.db). Set DB_DRIVER=mysql to use MySQL.
func LoadDatabaseConfig() (DatabaseConfig, error) {
	driver := strings.ToLower(strings.TrimSpace(os.Getenv("DB_DRIVER")))
	if driver == "" {
		driver = DBDriverSQLite
	}

	switch driver {
	case DBDriverSQLite:
		sqlitePath, err := resolveSQLitePath()
		if err != nil {
			return DatabaseConfig{}, err
		}
		return DatabaseConfig{
			Driver:     DBDriverSQLite,
			SQLitePath: sqlitePath,
		}, nil
	case DBDriverMySQL:
		return loadMySQLConfig()
	default:
		return DatabaseConfig{}, fmt.Errorf("invalid env DB_DRIVER=%q: supported values are %q, %q", driver, DBDriverSQLite, DBDriverMySQL)
	}
}

func resolveSQLitePath() (string, error) {
	sqlitePath := strings.TrimSpace(os.Getenv("DB_PATH"))
	if sqlitePath == "" {
		path, err := DefaultSQLitePath()
		if err != nil {
			return "", fmt.Errorf("resolve default sqlite path: %w", err)
		}
		return path, nil
	}
	expanded, err := expandTilde(sqlitePath)
	if err != nil {
		return "", fmt.Errorf("expand DB_PATH: %w", err)
	}
	return expanded, nil
}

func loadMySQLConfig() (DatabaseConfig, error) {
	dbUser, err := getEnv("DB_USER")
	if err != nil {
		return DatabaseConfig{}, err
	}
	dbPass, err := getEnv("DB_PASS")
	if err != nil {
		return DatabaseConfig{}, err
	}
	dbHost, err := getEnv("DB_HOST")
	if err != nil {
		return DatabaseConfig{}, err
	}
	dbPort, err := getEnv("DB_PORT")
	if err != nil {
		return DatabaseConfig{}, err
	}
	dbName, err := getEnv("DB_NAME")
	if err != nil {
		return DatabaseConfig{}, err
	}
	requireTLS, err := getParseEnvOrDefault("REQUIRE_DB_TLS", false, strconv.ParseBool)
	if err != nil {
		return DatabaseConfig{}, err
	}

	return DatabaseConfig{
		Driver:       DBDriverMySQL,
		DBUser:       dbUser,
		DBPass:       dbPass,
		DBHost:       dbHost,
		DBPort:       dbPort,
		DBName:       dbName,
		RequireDBTLS: requireTLS,
	}, nil
}

// LoadSMTPConfig reads SMTP settings from environment variables, requiring MAIL_TO.
func LoadSMTPConfig() (SMTPConfig, error) {
	return LoadSMTPConfigWithFallbackTo("")
}

// LoadSMTPConfigWithFallbackTo reads SMTP settings from environment variables.
// When MAIL_TO is unset and fallbackTo is non-empty, fallbackTo is validated and used.
func LoadSMTPConfigWithFallbackTo(fallbackTo string) (SMTPConfig, error) {
	host, err := getEnv("SMTP_HOST")
	if err != nil {
		return SMTPConfig{}, err
	}
	port, err := getSMTPPort()
	if err != nil {
		return SMTPConfig{}, err
	}
	user, err := getEnv("SMTP_USER")
	if err != nil {
		return SMTPConfig{}, err
	}
	pass, err := getEnv("SMTP_PASS")
	if err != nil {
		return SMTPConfig{}, err
	}
	mailFrom, err := getSingleAddressEnv("MAIL_FROM")
	if err != nil {
		return SMTPConfig{}, err
	}

	var mailTo string
	if strings.TrimSpace(os.Getenv("MAIL_TO")) == "" && strings.TrimSpace(fallbackTo) != "" {
		mailTo, err = validateSingleAddress("profile.email", fallbackTo)
	} else {
		mailTo, err = getSingleAddressEnv("MAIL_TO")
	}
	if err != nil {
		return SMTPConfig{}, err
	}

	return SMTPConfig{
		SMTPHost: host,
		SMTPPort: port,
		SMTPUser: user,
		SMTPPass: pass,
		MailFrom: mailFrom,
		MailTo:   mailTo,
	}, nil
}

func expandTilde(raw string) (string, error) {
	if raw == "" || raw == ":memory:" {
		return raw, nil
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve user home dir: %w", err)
		}
		if raw == "~" {
			return home, nil
		}
		return filepath.Join(home, raw[2:]), nil
	}
	return raw, nil
}

func getSMTPPort() (int, error) {
	port, err := getParseEnv("SMTP_PORT", strconv.Atoi)
	if err != nil {
		return 0, err
	}
	if port != requiredSMTPPort {
		return 0, fmt.Errorf("invalid env SMTP_PORT=%q: only %d is supported", strconv.Itoa(port), requiredSMTPPort)
	}
	return port, nil
}

func getEnv(key string) (string, error) {
	v := os.Getenv(key)
	if v == "" {
		return "", fmt.Errorf("missing required env: %s", key)
	}
	return v, nil
}

func getParseEnv[T any](key string, parse func(string) (T, error)) (T, error) {
	var zero T
	v, err := getEnv(key)
	if err != nil {
		return zero, err
	}
	parsed, err := parse(v)
	if err != nil {
		return zero, fmt.Errorf("invalid env %s=%q: %w", key, v, err)
	}
	return parsed, nil
}

func getParseEnvOrDefault[T any](key string, defaultValue T, parse func(string) (T, error)) (T, error) {
	v := os.Getenv(key)
	if v == "" {
		return defaultValue, nil
	}
	parsed, err := parse(v)
	if err != nil {
		var zero T
		return zero, fmt.Errorf("invalid env %s=%q: %w", key, v, err)
	}
	return parsed, nil
}

func getSingleAddressEnv(key string) (string, error) {
	raw, err := getEnv(key)
	if err != nil {
		return "", err
	}
	return validateSingleAddress("env "+key, raw)
}

func validateSingleAddress(source, raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if strings.Contains(v, ",") {
		return "", fmt.Errorf("invalid %s=%q: only one email address is allowed", source, v)
	}

	addr, err := mail.ParseAddress(v)
	if err != nil {
		return "", fmt.Errorf("invalid %s=%q: %w", source, v, err)
	}
	if addr.Address != v {
		return "", fmt.Errorf("invalid %s=%q: plain email address required", source, v)
	}

	return v, nil
}
