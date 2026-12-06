package media

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPruneCacheRemovesProcessedAndExpiredFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	processedFile := filepath.Join(dir, "10_0.png")
	expiredFile := filepath.Join(dir, "20_0.jpg")
	keepFile := filepath.Join(dir, "30_0.png")

	require.NoError(t, os.WriteFile(processedFile, []byte("12345"), 0o600))
	require.NoError(t, os.WriteFile(expiredFile, []byte("1234567890"), 0o600))
	require.NoError(t, os.WriteFile(keepFile, []byte("keep"), 0o600))

	oldTime := now.AddDate(0, 0, -40)
	require.NoError(t, os.Chtimes(expiredFile, oldTime, oldTime))
	require.NoError(t, os.Chtimes(keepFile, now.Add(-time.Hour), now.Add(-time.Hour)))

	processed := map[uint]struct{}{10: {}}

	// Dry-run reports removals without deleting files.
	dryStats, err := PruneCache(dir, processed, 30*24*time.Hour, now, true)
	require.NoError(t, err)
	assert.Equal(t, 3, dryStats.Scanned)
	assert.Equal(t, 2, dryStats.Removed)
	assert.Equal(t, int64(15), dryStats.Bytes)
	assert.FileExists(t, processedFile)
	assert.FileExists(t, expiredFile)

	// Real prune deletes processed and expired, keeping active posting image.
	stats, err := PruneCache(dir, processed, 30*24*time.Hour, now, false)
	require.NoError(t, err)
	assert.Equal(t, 2, stats.Removed)
	assert.NoFileExists(t, processedFile)
	assert.NoFileExists(t, expiredFile)
	assert.FileExists(t, keepFile)

	assert.Equal(t, []string{keepFile}, ListCachedPaths(dir, 30))

	assert.Equal(t, 1, RemovePostingCache(dir, []uint{30, 999}))
	assert.NoFileExists(t, keepFile)
}
