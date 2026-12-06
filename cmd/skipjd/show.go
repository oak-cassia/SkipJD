package main

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"skipjd/internal/cmdutil"
	"skipjd/internal/media"
	"skipjd/internal/repository"
)

func runShow(args []string) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	imageCacheDir := fs.String("image-cache-dir", "", "directory for cached posting images (default: ~/.skipjd/cache/images)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if fs.NArg() != 1 {
		return errors.New("provide exactly one posting ID (e.g. `skipjd show 42`)")
	}
	rawID, err := strconv.ParseUint(fs.Arg(0), 10, 64)
	if err != nil || rawID == 0 {
		return fmt.Errorf("invalid posting id %q", fs.Arg(0))
	}
	id := uint(rawID)

	ctx, cancel := cmdutil.SetupContext(0)
	defer cancel()

	db, err := cmdutil.OpenAndMigrateDB()
	if err != nil {
		return err
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	crawlerRepo := repository.NewCrawlerRepository(db)
	notifyLogRepo := repository.NewUserNotificationLogRepository(db)

	postings, err := crawlerRepo.GetPostingsByIDs(ctx, []uint{id})
	if err != nil {
		return err
	}
	posting, ok := postings[id]
	if !ok {
		return fmt.Errorf("posting id=%d not found", id)
	}

	bodies, err := crawlerRepo.GetBodiesByPostingIDs(ctx, []uint{id})
	if err != nil {
		return err
	}
	images, err := crawlerRepo.GetImagesByPostingIDs(ctx, []uint{id})
	if err != nil {
		return err
	}
	duties, err := crawlerRepo.GetDutyCodesByPostingIDs(ctx, []uint{id})
	if err != nil {
		return err
	}
	status, err := notifyLogRepo.GetStatus(ctx, defaultLocalUserID, id)
	if err != nil {
		return err
	}
	if status == "" {
		status = "unseen"
	}

	expStr := "무관/미기재"
	if posting.MinExperienceYears != nil {
		expStr = strconv.Itoa(*posting.MinExperienceYears) + "년+"
	}

	fmt.Printf("ID       : %d (%s)\n", posting.ID, status)
	fmt.Printf("회사     : %s\n", posting.Company)
	fmt.Printf("제목     : %s\n", posting.Title)
	fmt.Printf("직무코드 : %v\n", duties[id])
	fmt.Printf("경력구분 : %s (최소 %s)\n", fallbackDash(posting.CareerType), expStr)
	fmt.Printf("근무지   : %s\n", fallbackDash(posting.Location))
	fmt.Printf("고용형태 : %s\n", fallbackDash(posting.EmploymentType))
	fmt.Printf("마감일   : %s\n", posting.ClosingDate)
	fmt.Printf("링크     : %s\n", posting.URL)
	fmt.Printf("관측일   : first=%s  last=%s\n",
		posting.FirstSeenAt.Local().Format("2006-01-02 15:04"),
		posting.LastSeenAt.Local().Format("2006-01-02 15:04"),
	)

	if imgRows := images[id]; len(imgRows) > 0 {
		fmt.Printf("\n이미지 (%d건):\n", len(imgRows))
		for i := range imgRows {
			fmt.Printf("  [%d] %s\n", i+1, imgRows[i].ImageURL)
		}
	}

	if cacheDir, cacheErr := resolveImageCacheDir(*imageCacheDir); cacheErr == nil {
		if cached := media.ListCachedPaths(cacheDir, id); len(cached) > 0 {
			fmt.Printf("\n로컬 캐시 이미지:\n")
			for _, p := range cached {
				fmt.Printf("  - %s\n", p)
			}
		}
	}

	bodyText := strings.TrimSpace(bodies[id].Text)
	fmt.Printf("\n── 본문 ──\n")
	if bodyText == "" {
		fmt.Println("(본문 텍스트 없음 — 이미지 공고이거나 상세 수집 대기 중)")
	} else {
		fmt.Println(bodyText)
	}
	return nil
}

func fallbackDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
