package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"skipjd/internal/batch"
	"skipjd/internal/cmdutil"
	"skipjd/internal/config"
	"skipjd/internal/eval"
	"skipjd/internal/filter"
	"skipjd/internal/gamejob"
	"skipjd/internal/media"
	"skipjd/internal/profile"
	"skipjd/internal/repository"
)

func runPending(args []string) error {
	fs := flag.NewFlagSet("pending", flag.ContinueOnError)
	profileFlag := fs.String("profile", "", "path to profile.yaml (default: ~/.skipjd/profile.yaml)")
	source := fs.String("source", gamejob.SourceName, "JD source key")
	limit := fs.Int("limit", 30, "max pending postings to output (0 = unlimited)")
	maxBodyChars := fs.Int("max-body-chars", 3500, "truncate body_text in output after N characters to save tokens (0 = unlimited)")
	downloadImages := fs.Bool("download-images", false, "download images for postings needing image review (short body)")
	allImages := fs.Bool("all-images", false, "with --download-images, also download images for full-text postings")
	imageCacheDir := fs.String("image-cache-dir", "", "directory for cached posting images (default: ~/.skipjd/cache/images)")
	imageWorkers := fs.Int("image-workers", 4, "concurrent image download workers")
	format := fs.String("format", "json", "output format: json or text")
	deadline := fs.Duration("deadline", 0, "max duration (0 = no deadline)")
	if err := fs.Parse(args); err != nil {
		return err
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

	db, err := cmdutil.OpenAndMigrateDB()
	if err != nil {
		return err
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	crawlerRepo := repository.NewCrawlerRepository(db)
	notifyLogRepo := repository.NewUserNotificationLogRepository(db)

	candidates, err := crawlerRepo.ListCandidateJobPostings(ctx, *source, prof.DutyCodes)
	if err != nil {
		return fmt.Errorf("list candidates: %w", err)
	}

	unsent, err := notifyLogRepo.FilterUnsentPostings(ctx, defaultLocalUserID, candidates)
	if err != nil {
		return fmt.Errorf("filter unsent: %w", err)
	}

	now := time.Now()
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
		Now:                     now,
	})

	if *limit > 0 && len(filtered) > *limit {
		filtered = filtered[:*limit]
	}

	ids := make([]uint, 0, len(filtered))
	for i := range filtered {
		ids = append(ids, filtered[i].Posting.ID)
	}

	bodies, err := crawlerRepo.GetBodiesByPostingIDs(ctx, ids)
	if err != nil {
		return err
	}
	imagesByID, err := crawlerRepo.GetImagesByPostingIDs(ctx, ids)
	if err != nil {
		return err
	}
	dutiesByID, err := crawlerRepo.GetDutyCodesByPostingIDs(ctx, ids)
	if err != nil {
		return err
	}

	items := make([]eval.PendingPosting, len(filtered))
	for i := range filtered {
		c := &filtered[i]
		p := c.Posting
		imgRows := imagesByID[p.ID]
		imgURLs := make([]string, 0, len(imgRows))
		for j := range imgRows {
			imgURLs = append(imgURLs, imgRows[j].ImageURL)
		}
		rawBody := bodies[p.ID].Text
		needsImageReview := len(imgURLs) > 0 && utf8.RuneCountInString(rawBody) < shortBodyRuneThreshold
		bodyText := truncateRunes(rawBody, *maxBodyChars)
		items[i] = eval.PendingPosting{
			ID:                 p.ID,
			Title:              p.Title,
			Company:            p.Company,
			URL:                p.URL,
			ClosingDate:        p.ClosingDate,
			MinExperienceYears: p.MinExperienceYears,
			CareerType:         p.CareerType,
			Location:           p.Location,
			EmploymentType:     p.EmploymentType,
			DutyCodes:          dutiesByID[p.ID],
			IsPreferredCompany: c.IsPreferredCompany,
			NeedsImageReview:   needsImageReview,
			BodyText:           bodyText,
			ImageURLs:          imgURLs,
		}
	}

	if *downloadImages && len(items) > 0 {
		cacheDir, cacheErr := resolveImageCacheDir(*imageCacheDir)
		if cacheErr != nil {
			return cacheErr
		}
		dl := media.NewDownloader()
		indices := make([]int, len(items))
		for i := range indices {
			indices[i] = i
		}
		batch.Run(ctx, indices, *imageWorkers, func(egCtx context.Context, idx int) {
			if len(items[idx].ImageURLs) == 0 {
				return
			}
			if !items[idx].NeedsImageReview && !*allImages {
				return
			}
			items[idx].ImagePaths = dl.CachePostingImages(egCtx, cacheDir, items[idx].ID, items[idx].ImageURLs)
		})
	}

	out := eval.PendingOutput{
		GeneratedAt: now,
		Profile: eval.PendingProfile{
			Email:              prof.Email,
			DutyCodes:          prof.DutyCodes,
			ExperienceYears:    prof.ExperienceYears,
			PreferredCompanies: prof.PreferredCompanies,
			ResumeFiles:        prof.ResumeFiles,
			MinFitScore:        prof.EffectiveMinFitScore(),
		},
		Total:    len(items),
		Postings: items,
	}

	switch strings.ToLower(strings.TrimSpace(*format)) {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	case "text":
		renderPendingText(out)
		return nil
	default:
		return fmt.Errorf("unsupported --format %q (use json or text)", *format)
	}
}

const shortBodyRuneThreshold = 400

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string(runes[:maxRunes])) + "\n...[truncated]"
}

func resolveImageCacheDir(flagVal string) (string, error) {
	if strings.TrimSpace(flagVal) != "" {
		return config.ExpandPath(flagVal)
	}
	home, err := config.DefaultHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "cache", "images"), nil
}

func renderPendingText(out eval.PendingOutput) {
	fmt.Printf("pending postings: %d\n", out.Total)
	for i := range out.Postings {
		p := &out.Postings[i]
		pref := ""
		if p.IsPreferredCompany {
			pref = " [선호회사]"
		}
		fmt.Printf("\n[%d] id=%d | %s%s | %s (%s)\n", i+1, p.ID, p.Company, pref, p.Title, p.ClosingDate)
		if p.Location != "" || p.EmploymentType != "" || p.CareerType != "" {
			fmt.Printf("    meta: career=%s | loc=%s | emp=%s\n", p.CareerType, p.Location, p.EmploymentType)
		}
		fmt.Printf("    URL: %s\n", p.URL)
		fmt.Printf("    body=%d chars, images=%d (cached=%d, image_review=%v)\n",
			utf8.RuneCountInString(p.BodyText), len(p.ImageURLs), len(p.ImagePaths), p.NeedsImageReview)
	}
}
