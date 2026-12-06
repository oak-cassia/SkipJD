package main

import (
	"flag"
	"fmt"
	"path/filepath"

	"skipjd/internal/cmdutil"
	"skipjd/internal/config"
	"skipjd/internal/profile"
)

func runInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	profileFlag := fs.String("profile", "", "path to write profile.yaml (default: ~/.skipjd/profile.yaml)")
	force := fs.Bool("force", false, "overwrite existing profile.yaml")
	if err := fs.Parse(args); err != nil {
		return err
	}

	_, cancel := cmdutil.SetupContext(0)
	defer cancel()

	profilePath, err := resolveProfilePath(*profileFlag)
	if err != nil {
		return err
	}

	created, err := profile.WriteTemplate(profilePath, *force)
	if err != nil {
		return err
	}
	if created {
		fmt.Printf("created profile: %s\n", profilePath)
	} else {
		fmt.Printf("profile already exists (kept): %s\n", profilePath)
	}

	db, err := cmdutil.OpenAndMigrateDB()
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	dbCfg, err := config.LoadDatabaseConfig()
	if err != nil {
		return err
	}
	if dbCfg.Driver == config.DBDriverSQLite {
		fmt.Printf("initialized sqlite db: %s\n", dbCfg.SQLitePath)
	} else {
		fmt.Printf("migrated mysql db: %s/%s\n", dbCfg.DBHost, dbCfg.DBName)
	}

	homeDir, err := config.DefaultHomeDir()
	if err == nil {
		fmt.Printf("\n다음 단계:\n")
		fmt.Printf("  1. %s 에서 이메일·직무·경력·선호회사·이력서 경로를 수정하세요.\n", profilePath)
		fmt.Printf("  2. (선택) 이력서를 %s 에 두고 resume_files에 경로를 적어두세요.\n", filepath.Join(homeDir, "resume.md"))
		fmt.Printf("  3. .env에 SMTP_* / MAIL_FROM 설정 후 `skipjd crawl`을 실행하세요.\n")
	}
	return nil
}

func resolveProfilePath(flagVal string) (string, error) {
	if flagVal != "" {
		return config.ExpandPath(flagVal)
	}
	return profile.DefaultPath()
}
