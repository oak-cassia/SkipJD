package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"skipjd/internal/cmdutil"
	"skipjd/internal/crawler"
	"skipjd/internal/gamejob"
	"skipjd/internal/repository"
)

func runCrawl(args []string) error {
	fs := flag.NewFlagSet("crawl", flag.ContinueOnError)
	detailWorkers := fs.Int("detail-workers", 5, "number of concurrent detail worker routines")
	httpTimeout := fs.Duration("http-timeout", 15*time.Second, "per-attempt HTTP timeout")
	deadline := fs.Duration("deadline", 0, "max duration for the crawl batch (0 = no deadline)")
	printJSON := fs.Bool("print-json", false, "write crawled posting list JSON to stdout")
	noBackfill := fs.Bool("no-backfill", false, "skip backfilling recent postings with missing details")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, cancel := cmdutil.SetupContext(*deadline)
	defer cancel()

	db, err := cmdutil.OpenAndMigrateDB()
	if err != nil {
		return err
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	repo := repository.NewCrawlerRepository(db)

	scraper, err := gamejob.NewClientScraper(gamejob.WithAttemptTimeout(*httpTimeout))
	if err != nil {
		return fmt.Errorf("create client scraper: %w", err)
	}
	detailScraper, err := gamejob.NewDetailScraper(nil)
	if err != nil {
		return fmt.Errorf("create detail scraper: %w", err)
	}
	detailScraper.SetAttemptTimeout(*httpTimeout)

	out := io.Discard
	if *printJSON {
		out = os.Stdout
	}

	c, err := crawler.NewCrawler(repo,
		crawler.WithOutput(out),
		crawler.WithProgressOutput(os.Stderr),
		crawler.WithCollector(scraper.Scrape),
		crawler.WithDetailCollector(detailScraper.Scrape),
		crawler.WithDetailWorkers(*detailWorkers),
	)
	if err != nil {
		return fmt.Errorf("create crawler: %w", err)
	}

	start := time.Now()
	if err := c.Run(ctx); err != nil {
		return fmt.Errorf("run crawler: %w", err)
	}
	if !*noBackfill {
		backfilled, backfillErr := c.BackfillMissingDetails(ctx, time.Now().AddDate(0, 0, -14), 50)
		if backfillErr != nil {
			log.Printf("WARN backfill missing details failed: %v", backfillErr)
		} else if backfilled > 0 {
			log.Printf("backfilled missing details: %d posting(s)", backfilled)
		}
	}
	log.Printf("crawl completed in %s", time.Since(start).Round(time.Millisecond))
	return nil
}
