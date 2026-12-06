package repository

import (
	"context"
	"testing"
	"time"

	"skipjd/internal/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestBatchPostingDetailLookups(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.JobPosting{},
		&model.JobPostingDuty{},
		&model.JobPostingBody{},
		&model.JobPostingImage{},
	))

	repo := NewCrawlerRepository(db)
	ctx := context.Background()
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

	require.NoError(t, repo.UpsertJobPostings(ctx, []model.JobPosting{
		{
			Source:      "browser_agent",
			SourceKey:   "k1",
			Title:       "Client Dev",
			Company:     "Krafton",
			URL:         "https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=1",
			ClosingDate: "채용시",
			FirstSeenAt: now,
			LastSeenAt:  now,
		},
		{
			Source:      "browser_agent",
			SourceKey:   "k2",
			Title:       "Server Dev",
			Company:     "Nexon",
			URL:         "https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=2",
			ClosingDate: "상시",
			FirstSeenAt: now,
			LastSeenAt:  now,
		},
	}, map[string][]int{
		"k1": {1, 16},
		"k2": {3},
	}))

	idsByKey, err := repo.GetJobPostingIDsBySourceKeys(ctx, "browser_agent", []string{"k1", "k2"})
	require.NoError(t, err)
	id1, id2 := idsByKey["k1"], idsByKey["k2"]

	require.NoError(t, repo.UpsertJobPostingBodyHTML(ctx, id1, "본문 1", true))
	require.NoError(t, repo.ReplaceJobPostingImages(ctx, id1, []string{"https://img.gamejob.co.kr/1.png", "https://img.gamejob.co.kr/2.png"}))
	require.NoError(t, repo.ReplaceJobPostingImages(ctx, id2, []string{"https://img.gamejob.co.kr/3.png"}))

	postings, err := repo.GetPostingsByIDs(ctx, []uint{id1, id2})
	require.NoError(t, err)
	require.Len(t, postings, 2)
	assert.Equal(t, "Client Dev", postings[id1].Title)

	bodies, err := repo.GetBodiesByPostingIDs(ctx, []uint{id1, id2})
	require.NoError(t, err)
	require.Len(t, bodies, 1)
	assert.Equal(t, "본문 1", bodies[id1].Text)

	images, err := repo.GetImagesByPostingIDs(ctx, []uint{id1, id2})
	require.NoError(t, err)
	require.Len(t, images[id1], 2)
	assert.Equal(t, "https://img.gamejob.co.kr/1.png", images[id1][0].ImageURL)
	assert.Equal(t, "https://img.gamejob.co.kr/2.png", images[id1][1].ImageURL)
	require.Len(t, images[id2], 1)

	duties, err := repo.GetDutyCodesByPostingIDs(ctx, []uint{id1, id2})
	require.NoError(t, err)
	assert.Equal(t, []int{1, 16}, duties[id1])
	assert.Equal(t, []int{3}, duties[id2])

	// Add a third posting with neither body nor images; verify backfill query finds only it.
	require.NoError(t, repo.UpsertJobPostings(ctx, []model.JobPosting{
		{
			Source:      "browser_agent",
			SourceKey:   "k3",
			Title:       "Missing Detail Posting",
			Company:     "Indie",
			URL:         "https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=3",
			ClosingDate: "채용시",
			FirstSeenAt: now,
			LastSeenAt:  now,
		},
	}, map[string][]int{"k3": {1}}))

	missing, err := repo.ListRecentPostingsMissingDetail(ctx, "browser_agent", now.AddDate(0, 0, -7), 10)
	require.NoError(t, err)
	require.Len(t, missing, 1)
	assert.Equal(t, "k3", missing[0].SourceKey)
}
