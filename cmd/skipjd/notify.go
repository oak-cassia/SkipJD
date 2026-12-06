package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"time"

	"skipjd/internal/cmdutil"
	"skipjd/internal/eval"
	"skipjd/internal/gamejob"
	"skipjd/internal/mailing"
	"skipjd/internal/media"
	"skipjd/internal/model"
	"skipjd/internal/profile"
	"skipjd/internal/repository"
)

func runNotify(args []string) error {
	fs := flag.NewFlagSet("notify", flag.ContinueOnError)
	profileFlag := fs.String("profile", "", "path to profile.yaml (default: ~/.skipjd/profile.yaml)")
	evalFile := fs.String("eval-file", "", "path to evaluation JSON file (or '-' for stdin, required)")
	minScoreFlag := fs.Int("min-score", -1, "override profile min_fit_score (0..100)")
	topNFlag := fs.Int("top-n", 0, "override profile top_n")
	dryRun := fs.Bool("dry-run", false, "print digest to stdout instead of sending email or recording logs")
	htmlOut := fs.String("html-out", "", "optional path to write rendered HTML digest preview")
	noMarkSkipped := fs.Bool("no-mark-skipped", false, "do not mark below-threshold evaluated postings as skipped")
	includeSent := fs.Bool("include-sent", false, "include postings already present in notification log (for debugging)")
	deadline := fs.Duration("deadline", 0, "max duration (0 = no deadline)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *evalFile == "" {
		return errors.New("--eval-file is required (pass a file path or '-' for stdin)")
	}

	ctx, cancel := cmdutil.SetupContext(*deadline)
	defer cancel()

	profilePath, err := resolveProfilePath(*profileFlag)
	if err != nil {
		return err
	}
	prof, err := profile.Load(profilePath)
	if err != nil {
		return err
	}

	resFile, err := eval.LoadResultFile(*evalFile)
	if err != nil {
		return err
	}
	if len(resFile.Items) == 0 {
		log.Println("eval file has 0 items; nothing to do")
		return nil
	}

	minScore := prof.EffectiveMinFitScore()
	if *minScoreFlag >= 0 {
		minScore = *minScoreFlag
	}
	topN := prof.EffectiveTopN()
	if *topNFlag > 0 {
		topN = *topNFlag
	}

	db, err := cmdutil.OpenAndMigrateDB()
	if err != nil {
		return err
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	crawlerRepo := repository.NewCrawlerRepository(db)
	notifyLogRepo := repository.NewUserNotificationLogRepository(db)

	evalIDs := make([]uint, 0, len(resFile.Items))
	for i := range resFile.Items {
		evalIDs = append(evalIDs, resFile.Items[i].PostingID)
	}

	postingsByID, err := crawlerRepo.GetPostingsByIDs(ctx, evalIDs)
	if err != nil {
		return err
	}

	var alreadySent map[uint]struct{}
	if !*includeSent {
		alreadySent, err = notifyLogRepo.GetSentPostingIDs(ctx, defaultLocalUserID)
		if err != nil {
			return err
		}
	}

	sections, sentIDs, skippedIDs := buildEvalSections(
		resFile.Items,
		postingsByID,
		alreadySent,
		prof.PreferredCompanies,
		minScore,
		topN,
	)

	now := time.Now()
	totalToSend := mailing.TotalEvalItems(sections)
	log.Printf("evaluated=%d send=%d skipped=%d dry_run=%v",
		len(resFile.Items), totalToSend, len(skippedIDs), *dryRun)

	if *htmlOut != "" && totalToSend > 0 {
		htmlBody, htmlErr := mailing.BuildEvalDigestHTML(now, sections)
		if htmlErr != nil {
			return fmt.Errorf("render html preview: %w", htmlErr)
		}
		if writeErr := os.WriteFile(*htmlOut, []byte(htmlBody), 0o600); writeErr != nil {
			return fmt.Errorf("write html preview %s: %w", *htmlOut, writeErr)
		}
		log.Printf("wrote html preview: %s", *htmlOut)
	}

	if *dryRun {
		if totalToSend == 0 {
			fmt.Println("(dry-run) no postings met criteria for email")
			return nil
		}
		fmt.Printf("\n--- dry-run: to=%s total=%d ---\n", prof.Email, totalToSend)
		fmt.Print(mailing.BuildEvalDigestText(sections))
		return nil
	}

	recipient := prof.Email
	if totalToSend > 0 {
		mailer, mailErr := mailing.NewSMTPMailerFromEnv(prof.Email)
		if mailErr != nil {
			return mailErr
		}
		if recipient == "" {
			recipient = mailer.DefaultTo()
		}
		if sendErr := mailer.SendEvalDigest(ctx, recipient, now, sections); sendErr != nil {
			return fmt.Errorf("send digest email: %w", sendErr)
		}
		log.Printf("sent email to=%s total=%d", recipient, totalToSend)
	}

	if ensureErr := notifyLogRepo.EnsureUser(ctx, defaultLocalUserID, recipient); ensureErr != nil {
		log.Printf("WARN ensure local user failed: %v", ensureErr)
	}
	processedIDs := make([]uint, 0, len(sentIDs)+len(skippedIDs))
	if len(sentIDs) > 0 {
		if recErr := notifyLogRepo.RecordWithStatus(ctx, defaultLocalUserID, sentIDs, model.NotificationStatusSent, now); recErr != nil {
			log.Printf("WARN record sent_log failed (mail was sent): %v", recErr)
		}
		processedIDs = append(processedIDs, sentIDs...)
	}
	if !*noMarkSkipped && len(skippedIDs) > 0 {
		if recErr := notifyLogRepo.RecordWithStatus(ctx, defaultLocalUserID, skippedIDs, model.NotificationStatusSkipped, now); recErr != nil {
			log.Printf("WARN record skipped_log failed: %v", recErr)
		}
		processedIDs = append(processedIDs, skippedIDs...)
	}
	cleanupImageCache(processedIDs, now)
	return nil
}

func cleanupImageCache(processedIDs []uint, now time.Time) {
	cacheDir, err := resolveImageCacheDir("")
	if err != nil {
		return
	}
	removed := media.RemovePostingCache(cacheDir, processedIDs)
	if stats, pruneErr := media.PruneCache(cacheDir, nil, 30*24*time.Hour, now, false); pruneErr == nil {
		removed += stats.Removed
	}
	if removed > 0 {
		log.Printf("cleaned up %d cached image(s)", removed)
	}
}

func buildEvalSections(
	evals []eval.Evaluation,
	postingsByID map[uint]model.JobPosting,
	alreadySent map[uint]struct{},
	preferredCompanies []string,
	minScore int,
	topN int,
) (sections []mailing.EvalSection, sentIDs []uint, skippedIDs []uint) {
	preferredSet := make(map[string]struct{}, len(preferredCompanies))
	for _, c := range preferredCompanies {
		if norm := gamejob.NormalizeCompanyName(c); norm != "" {
			preferredSet[norm] = struct{}{}
		}
	}

	mustShow := make([]mailing.EvalItem, 0)
	recommended := make([]mailing.EvalItem, 0)
	skippedIDs = make([]uint, 0)

	for i := range evals {
		ev := &evals[i]
		if _, sent := alreadySent[ev.PostingID]; sent {
			continue
		}
		posting, ok := postingsByID[ev.PostingID]
		if !ok {
			log.Printf("WARN eval references unknown posting_id=%d; skipping", ev.PostingID)
			continue
		}

		item := mailing.EvalItem{
			Posting:        posting,
			FitScore:       ev.FitScore,
			OneLineSummary: ev.OneLineSummary,
			MatchReasons:   ev.MatchReasons,
			Gaps:           ev.Gaps,
		}

		normCompany := gamejob.NormalizeCompanyName(posting.Company)
		if _, isPref := preferredSet[normCompany]; isPref {
			mustShow = append(mustShow, item)
			continue
		}
		if ev.FitScore >= minScore {
			recommended = append(recommended, item)
		} else {
			skippedIDs = append(skippedIDs, posting.ID)
		}
	}

	sortEvalItems(mustShow)
	sortEvalItems(recommended)

	if topN > 0 && len(recommended) > topN {
		for i := topN; i < len(recommended); i++ {
			skippedIDs = append(skippedIDs, recommended[i].Posting.ID)
		}
		recommended = recommended[:topN]
	}

	sections = []mailing.EvalSection{
		{Title: "필수 확인 (선호 회사)", Items: mustShow},
		{Title: "추천 공고 (적합도순)", Items: recommended},
	}

	sentIDs = make([]uint, 0, len(mustShow)+len(recommended))
	for i := range mustShow {
		sentIDs = append(sentIDs, mustShow[i].Posting.ID)
	}
	for i := range recommended {
		sentIDs = append(sentIDs, recommended[i].Posting.ID)
	}
	return sections, sentIDs, skippedIDs
}

func sortEvalItems(items []mailing.EvalItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].FitScore != items[j].FitScore {
			return items[i].FitScore > items[j].FitScore
		}
		return items[i].Posting.ID > items[j].Posting.ID
	})
}
