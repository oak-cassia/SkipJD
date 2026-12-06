package main

import (
	"flag"
	"fmt"
	"time"

	"skipjd/internal/cmdutil"
	"skipjd/internal/config"
	"skipjd/internal/filter"
	"skipjd/internal/gamejob"
	"skipjd/internal/profile"
	"skipjd/internal/repository"
)

func runStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	profileFlag := fs.String("profile", "", "path to profile.yaml (default: ~/.skipjd/profile.yaml)")
	source := fs.String("source", gamejob.SourceName, "JD source key")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, cancel := cmdutil.SetupContext(0)
	defer cancel()

	dbCfg := config.LoadDatabaseConfig()
	db, err := cmdutil.OpenAndMigrateDB()
	if err != nil {
		return err
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	crawlerRepo := repository.NewCrawlerRepository(db)
	notifyLogRepo := repository.NewUserNotificationLogRepository(db)

	totalPostings, err := crawlerRepo.CountJobPostingsBySource(ctx, *source)
	if err != nil {
		return err
	}
	lastCrawl, err := crawlerRepo.GetLatestFinishedAtBySource(ctx, *source)
	if err != nil {
		return err
	}
	sentCount, skippedCount, err := notifyLogRepo.CountByStatus(ctx, defaultLocalUserID)
	if err != nil {
		return err
	}

	if dbCfg.Driver == config.DBDriverSQLite {
		fmt.Printf("db         : sqlite (%s)\n", dbCfg.SQLitePath)
	} else {
		fmt.Printf("db         : mysql (%s/%s)\n", dbCfg.DBHost, dbCfg.DBName)
	}
	if lastCrawl != nil {
		fmt.Printf("last_crawl : %s\n", lastCrawl.Local().Format("2006-01-02 15:04:05"))
	} else {
		fmt.Printf("last_crawl : (never)\n")
	}
	fmt.Printf("postings   : %d total (sent=%d, skipped=%d)\n", totalPostings, sentCount, skippedCount)

	profilePath, err := resolveProfilePath(*profileFlag)
	if err != nil {
		return nil
	}
	prof, err := profile.Load(profilePath)
	if err != nil {
		fmt.Printf("profile    : not loaded (%s)\n", profilePath)
		return nil
	}

	candidates, err := crawlerRepo.ListCandidateJobPostings(ctx, *source, prof.DutyCodes)
	if err != nil {
		return err
	}
	unsent, err := notifyLogRepo.FilterUnsentPostings(ctx, defaultLocalUserID, candidates)
	if err != nil {
		return err
	}
	filtered := filter.Apply(unsent, filter.Options{
		PreferredCompanies:      prof.PreferredCompanies,
		ExcludedCompanies:       prof.ExcludedCompanies,
		ExcludedKeywords:        prof.ExcludedKeywords,
		AllowedLocations:        prof.AllowedLocations,
		ExcludedEmploymentTypes: prof.ExcludedEmploymentTypes,
		ExcludeEntryOnly:        prof.ExcludeEntryOnly,
		ExperienceYears:         prof.ExperienceYears,
		CareerSlack:             prof.EffectiveCareerSlack(),
		MaxStaleDays:            prof.EffectiveMaxStaleDays(),
		Now:                     time.Now(),
	})

	preferredCount := 0
	for i := range filtered {
		if filtered[i].IsPreferredCompany {
			preferredCount++
		}
	}
	fmt.Printf("profile    : %s (duties=%v)\n", profilePath, prof.DutyCodes)
	fmt.Printf("pending    : %d candidate(s) (preferred=%d)\n", len(filtered), preferredCount)
	return nil
}
