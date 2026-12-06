package crawler

import (
	"context"
	"fmt"
	"time"

	"skipjd/internal/model"
)

func (c *Crawler) countNewAndUpdated(ctx context.Context, postings []model.JobPosting) (newCount, updatedCount int, err error) {
	if len(postings) == 0 {
		return 0, 0, nil
	}
	keys := make([]string, 0, len(postings))
	for i := range postings {
		keys = append(keys, postings[i].SourceKey)
	}
	existing, err := c.crawlerRepository.GetExistingSourceKeys(ctx, appName, keys)
	if err != nil {
		return 0, 0, fmt.Errorf("lookup existing source keys: %w", err)
	}
	for i := range postings {
		if _, ok := existing[postings[i].SourceKey]; ok {
			updatedCount++
		} else {
			newCount++
		}
	}
	return newCount, updatedCount, nil
}

// BackfillMissingDetails retries detail scraping for recent postings (seen on
// or after since) that currently have neither body text nor images in storage.
// Returns the number of postings successfully enriched.
func (c *Crawler) BackfillMissingDetails(ctx context.Context, since time.Time, limit int) (int, error) {
	if c.collectDetail == nil {
		return 0, nil
	}

	missing, err := c.crawlerRepository.ListRecentPostingsMissingDetail(ctx, appName, since, limit)
	if err != nil {
		return 0, fmt.Errorf("list postings missing detail: %w", err)
	}
	if len(missing) == 0 {
		return 0, nil
	}

	details := c.enrichWithDetail(ctx, missing)
	if len(details) == 0 {
		return 0, nil
	}

	if err := c.persistPostingDetails(ctx, missing, details); err != nil {
		return 0, err
	}
	_, _ = fmt.Fprintf(c.progressWriter(), "backfill_missing_details candidates=%d enriched=%d\n", len(missing), len(details))
	return len(details), nil
}
