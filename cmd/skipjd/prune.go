package main

import (
	"flag"
	"fmt"
	"time"

	"skipjd/internal/cmdutil"
	"skipjd/internal/media"
	"skipjd/internal/repository"
)

func runPrune(args []string) error {
	fs := flag.NewFlagSet("prune", flag.ContinueOnError)
	maxAgeDays := fs.Int("max-age-days", 30, "remove cached images older than N days (0 = disable age cutoff)")
	imageCacheDir := fs.String("image-cache-dir", "", "directory for cached posting images (default: ~/.skipjd/cache/images)")
	dryRun := fs.Bool("dry-run", false, "show what would be removed without deleting files")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, cancel := cmdutil.SetupContext(0)
	defer cancel()

	cacheDir, err := resolveImageCacheDir(*imageCacheDir)
	if err != nil {
		return err
	}

	db, err := cmdutil.OpenAndMigrateDB()
	if err != nil {
		return err
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	notifyLogRepo := repository.NewUserNotificationLogRepository(db)
	processedIDs, err := notifyLogRepo.GetSentPostingIDs(ctx, defaultLocalUserID)
	if err != nil {
		return err
	}

	var maxAge time.Duration
	if *maxAgeDays > 0 {
		maxAge = time.Duration(*maxAgeDays) * 24 * time.Hour
	}

	stats, err := media.PruneCache(cacheDir, processedIDs, maxAge, time.Now(), *dryRun)
	if err != nil {
		return err
	}

	action := "removed"
	if *dryRun {
		action = "would remove"
	}
	fmt.Printf("cache_dir=%s scanned=%d %s=%d reclaimed=%s\n",
		cacheDir, stats.Scanned, action, stats.Removed, formatBytes(stats.Bytes))
	return nil
}

func formatBytes(n int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case n >= mb:
		return fmt.Sprintf("%.2f MiB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
