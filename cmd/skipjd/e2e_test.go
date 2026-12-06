package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"skipjd/internal/cmdutil"
	"skipjd/internal/eval"
	"skipjd/internal/gamejob"
	"skipjd/internal/model"
	"skipjd/internal/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLIInitPendingNotifyDryRunAndMarkSeenFlow(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("SKIPJD_HOME", homeDir)
	t.Setenv("DB_DRIVER", "sqlite")
	t.Setenv("DB_PATH", filepath.Join(homeDir, "skipjd.db"))

	// 1. init creates profile.yaml and migrates SQLite DB.
	require.NoError(t, dispatch([]string{"init"}))
	profilePath := filepath.Join(homeDir, "profile.yaml")
	assert.FileExists(t, profilePath)
	assert.FileExists(t, filepath.Join(homeDir, "skipjd.db"))

	// 2. Seed two postings into SQLite (one preferred company with image, one regular).
	db, err := cmdutil.OpenAndMigrateDB()
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	repo := repository.NewCrawlerRepository(db)
	ctx := context.Background()
	now := time.Now()
	exp3 := 3
	exp12 := 12

	require.NoError(t, repo.UpsertJobPostings(ctx, []model.JobPosting{
		{
			Source:             gamejob.SourceName,
			SourceKey:          "gi/1",
			Title:              "Unity Client Developer",
			Company:            "㈜크래프톤",
			URL:                "https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=1",
			ClosingDate:        "채용시",
			MinExperienceYears: &exp3,
			FirstSeenAt:        now,
			LastSeenAt:         now,
		},
		{
			Source:             gamejob.SourceName,
			SourceKey:          "gi/2",
			Title:              "Too Senior Server Dev",
			Company:            "시니어스튜디오",
			URL:                "https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=2",
			ClosingDate:        "채용시",
			MinExperienceYears: &exp12,
			FirstSeenAt:        now,
			LastSeenAt:         now,
		},
	}, map[string][]int{
		"gi/1": {gamejob.DutyClient},
		"gi/2": {gamejob.DutyServer},
	}))

	idsByKey, err := repo.GetJobPostingIDsBySourceKeys(ctx, gamejob.SourceName, []string{"gi/1", "gi/2"})
	require.NoError(t, err)
	id1 := idsByKey["gi/1"]
	require.NoError(t, repo.UpsertJobPostingBodyHTML(ctx, id1, "Unity C# 클라이언트 개발자 모집", true))
	require.NoError(t, repo.ReplaceJobPostingImages(ctx, id1, []string{"https://imgs.gamejob.co.kr/poster.png"}))

	// 3. pending filters out gi/2 (12y > 3+3) and emits gi/1 with body + image URL.
	outBytes := captureStdout(t, func() {
		require.NoError(t, dispatch([]string{"pending", "--format", "json"}))
	})
	var pendingOut eval.PendingOutput
	require.NoError(t, json.Unmarshal(outBytes, &pendingOut))
	require.Equal(t, 1, pendingOut.Total)
	assert.Equal(t, id1, pendingOut.Postings[0].ID)
	assert.True(t, pendingOut.Postings[0].IsPreferredCompany)
	assert.True(t, pendingOut.Postings[0].NeedsImageReview)
	assert.Equal(t, "Unity C# 클라이언트 개발자 모집", pendingOut.Postings[0].BodyText)
	assert.Equal(t, []string{"https://imgs.gamejob.co.kr/poster.png"}, pendingOut.Postings[0].ImageURLs)

	// status reports current DB and pending counts.
	statusOut := captureStdout(t, func() {
		require.NoError(t, dispatch([]string{"status"}))
	})
	assert.Contains(t, string(statusOut), "postings   : 2 total")
	assert.Contains(t, string(statusOut), "pending    : 1 candidate(s) (preferred=1)")

	// show prints posting metadata and body text.
	showOut := captureStdout(t, func() {
		require.NoError(t, dispatch([]string{"show", strconv.FormatUint(uint64(id1), 10)}))
	})
	assert.Contains(t, string(showOut), "Unity Client Developer")
	assert.Contains(t, string(showOut), "Unity C# 클라이언트 개발자 모집")

	// schedule renders valid launchd plist with configured hour/minute.
	plistPath := filepath.Join(homeDir, "com.skipjd.crawl.plist")
	require.NoError(t, dispatch([]string{"schedule", "--hour", "9", "--minute", "15", "--binary", "/usr/local/bin/skipjd", "--out", plistPath}))
	plistBytes, err := os.ReadFile(plistPath)
	require.NoError(t, err)
	assert.Contains(t, string(plistBytes), "<string>/usr/local/bin/skipjd</string>")
	assert.Contains(t, string(plistBytes), "<integer>9</integer>")
	assert.Contains(t, string(plistBytes), "<integer>15</integer>")

	// 4. notify --dry-run --html-out renders HTML preview without mutating notification log.
	evalPath := filepath.Join(homeDir, "eval.json")
	evalPayload, err := json.Marshal(eval.ResultFile{
		Items: []eval.Evaluation{
			{
				PostingID:      id1,
				FitScore:       88,
				OneLineSummary: "Unity 클라이언트 경력직",
				MatchReasons:   []string{"Unity/C# 경력 부합"},
				Gaps:           []string{"Shader 경험 확인 필요"},
			},
		},
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(evalPath, evalPayload, 0o600))

	htmlPreview := filepath.Join(homeDir, "preview.html")
	dryOut := captureStdout(t, func() {
		require.NoError(t, dispatch([]string{"notify", "--eval-file", evalPath, "--dry-run", "--html-out", htmlPreview}))
	})
	assert.Contains(t, string(dryOut), "적합도 88점")
	assert.FileExists(t, htmlPreview)
	htmlBytes, err := os.ReadFile(htmlPreview)
	require.NoError(t, err)
	assert.Contains(t, string(htmlBytes), "Unity Client Developer")

	// 5. mark-seen removes id1 from future pending output, and prune cleans its cached image.
	cacheDir := filepath.Join(homeDir, "cache", "images")
	require.NoError(t, os.MkdirAll(cacheDir, 0o755))
	cachedImg := filepath.Join(cacheDir, strconv.FormatUint(uint64(id1), 10)+"_0.png")
	require.NoError(t, os.WriteFile(cachedImg, []byte("png"), 0o600))

	require.NoError(t, dispatch([]string{"mark-seen", strconv.FormatUint(uint64(id1), 10)}))

	outBytes2 := captureStdout(t, func() {
		require.NoError(t, dispatch([]string{"pending", "--format", "json"}))
	})
	var pendingOut2 eval.PendingOutput
	require.NoError(t, json.Unmarshal(outBytes2, &pendingOut2))
	assert.Equal(t, 0, pendingOut2.Total)

	pruneOut := captureStdout(t, func() {
		require.NoError(t, dispatch([]string{"prune"}))
	})
	assert.Contains(t, string(pruneOut), "removed=1")
	assert.NoFileExists(t, cachedImg)
}

func captureStdout(t *testing.T, fn func()) []byte {
	t.Helper()

	orig := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	fn()

	require.NoError(t, w.Close())
	buf, err := io.ReadAll(r)
	require.NoError(t, err)
	require.NoError(t, r.Close())
	return buf
}
