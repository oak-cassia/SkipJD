package main

import (
	"context"
	"fmt"
	"time"

	"skipjd/internal/filter"
	"skipjd/internal/profile"
	"skipjd/internal/repository"
)

// loadFilteredCandidates runs the shared Stage-1 pipeline used by both
// `skipjd pending` and `skipjd status`: duty-code lookup -> unsent filter ->
// deterministic profile rule filter.
func loadFilteredCandidates(
	ctx context.Context,
	crawlerRepo *repository.CrawlerRepository,
	notifyLogRepo *repository.UserNotificationLogRepository,
	source string,
	prof *profile.Profile,
	now time.Time,
) ([]filter.Candidate, error) {
	candidates, err := crawlerRepo.ListCandidateJobPostings(ctx, source, prof.DutyCodes)
	if err != nil {
		return nil, fmt.Errorf("list candidates: %w", err)
	}

	unsent, err := notifyLogRepo.FilterUnsentPostings(ctx, defaultLocalUserID, candidates)
	if err != nil {
		return nil, fmt.Errorf("filter unsent: %w", err)
	}

	return filter.Apply(unsent, filter.Options{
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
	}), nil
}
