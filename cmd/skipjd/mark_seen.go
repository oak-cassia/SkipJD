package main

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
	"time"

	"skipjd/internal/cmdutil"
	"skipjd/internal/model"
	"skipjd/internal/profile"
	"skipjd/internal/repository"
)

func runMarkSeen(args []string) error {
	fs := flag.NewFlagSet("mark-seen", flag.ContinueOnError)
	profileFlag := fs.String("profile", "", "path to profile.yaml (default: ~/.skipjd/profile.yaml)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	rawIDs := fs.Args()
	if len(rawIDs) == 0 {
		return errors.New("provide at least one posting ID (e.g. `skipjd mark-seen 101 102`)")
	}

	ids := make([]uint, 0, len(rawIDs))
	for _, s := range rawIDs {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil || v == 0 {
			return fmt.Errorf("invalid posting id %q", s)
		}
		ids = append(ids, uint(v))
	}

	ctx, cancel := cmdutil.SetupContext(0)
	defer cancel()

	var email string
	if path, pathErr := resolveProfilePath(*profileFlag); pathErr == nil {
		if prof, loadErr := profile.Load(path); loadErr == nil {
			email = prof.Email
		}
	}

	db, err := cmdutil.OpenAndMigrateDB()
	if err != nil {
		return err
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	notifyLogRepo := repository.NewUserNotificationLogRepository(db)
	if err := notifyLogRepo.EnsureUser(ctx, defaultLocalUserID, email); err != nil {
		return fmt.Errorf("ensure local user: %w", err)
	}
	if err := notifyLogRepo.RecordWithStatus(ctx, defaultLocalUserID, ids, model.NotificationStatusSkipped, time.Now()); err != nil {
		return fmt.Errorf("mark seen: %w", err)
	}
	cleanupImageCache(ids, time.Now())

	fmt.Printf("marked %d posting(s) as seen\n", len(ids))
	return nil
}
