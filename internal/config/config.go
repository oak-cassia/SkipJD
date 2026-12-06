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
func LoadDatabaseConfig() DatabaseConfig {
	driver := strings.ToLower(strings.TrimSpace(os.Getenv("DB_DRIVER")))
	if driver == "" {
		driver = DBDriverSQLite
	}

	switch driver {
	case DBDriverSQLite:
		sqlitePath := strings.TrimSpace(os.Getenv("DB_PATH"))
		if sqlitePath == "" {
			var err error
			sqlitePath, err = DefaultSQLitePath()
			if err != nil {
				panic("resolve default sqlite path: " + err.Error())
			}
		} else {
			expanded, err := expandTilde(sqlitePath)
			if err != nil {
				panic("expand DB_PATH: " + err.Error())
			}
			sqlitePath = expanded
		}
		return DatabaseConfig{
			Driver:     DBDriverSQLite,
			SQLitePath: sqlitePath,
		}
	case DBDriverMySQL:
		return DatabaseConfig{
			Driver:       DBDriverMySQL,
			DBUser:       getEnv("DB_USER"),
			DBPass:       getEnv("DB_PASS"),
			DBHost:       getEnv("DB_HOST"),
			DBPort:       getEnv("DB_PORT"),
			DBName:       getEnv("DB_NAME"),
			RequireDBTLS: getParseEnvOrDefault("REQUIRE_DB_TLS", false, strconv.ParseBool),
		}
	default:
		panic(fmt.Sprintf("invalid env DB_DRIVER=%q: supported values are %q, %q", driver, DBDriverSQLite, DBDriverMySQL))
	}
}

// LoadSMTPConfig reads SMTP settings from environment variables, requiring MAIL_TO.
func LoadSMTPConfig() SMTPConfig {
	return LoadSMTPConfigWithFallbackTo("")
}

// LoadSMTPConfigWithFallbackTo reads SMTP settings from environment variables.
// When MAIL_TO is unset and fallbackTo is non-empty, fallbackTo is validated and used.
func LoadSMTPConfigWithFallbackTo(fallbackTo string) SMTPConfig {
	mailTo := strings.TrimSpace(os.Getenv("MAIL_TO"))
	if mailTo == "" && strings.TrimSpace(fallbackTo) != "" {
		mailTo = validateSingleAddress("profile.email", fallbackTo)
	} else {
		mailTo = getSingleAddressEnv("MAIL_TO")
	}

	return SMTPConfig{
		SMTPHost: getEnv("SMTP_HOST"),
		SMTPPort: getSMTPPort(),
		SMTPUser: getEnv("SMTP_USER"),
		SMTPPass: getEnv("SMTP_PASS"),
		MailFrom: getSingleAddressEnv("MAIL_FROM"),
		MailTo:   mailTo,
	}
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

func getSMTPPort() int {
	port := getParseEnv("SMTP_PORT", strconv.Atoi)
	if port != requiredSMTPPort {
		panic(fmt.Sprintf("invalid env SMTP_PORT=%q: only %d is supported", strconv.Itoa(port), requiredSMTPPort))
	}
	return port
}

func getEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		panic("missing required env: " + key)
	}
	return v
}

func getParseEnv[T any](key string, parse func(string) (T, error)) T {
	v := getEnv(key)

	parsed, err := parse(v)
	if err != nil {
		panic(fmt.Sprintf("invalid env %s=%q: %v", key, v, err))
	}

	return parsed
}

func getParseEnvOrDefault[T any](key string, defaultValue T, parse func(string) (T, error)) T {
	v := os.Getenv(key)
	if v == "" {
		return defaultValue
	}

	parsed, err := parse(v)
	if err != nil {
		panic(fmt.Sprintf("invalid env %s=%q: %v", key, v, err))
	}

	return parsed
}

func getSingleAddressEnv(key string) string {
	return validateSingleAddress("env "+key, getEnv(key))
}

func validateSingleAddress(source, raw string) string {
	v := strings.TrimSpace(raw)
	if strings.Contains(v, ",") {
		panic(fmt.Sprintf("invalid %s=%q: only one email address is allowed", source, v))
	}

	addr, err := mail.ParseAddress(v)
	if err != nil {
		panic(fmt.Sprintf("invalid %s=%q: %v", source, v, err))
	}
	if addr.Address != v {
		panic(fmt.Sprintf("invalid %s=%q: plain email address required", source, v))
	}

	return v
}
