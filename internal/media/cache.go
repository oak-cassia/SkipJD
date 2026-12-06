package media

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PruneStats summarizes files removed (or slated for removal on dry-run) from
// the local image cache.
type PruneStats struct {
	Scanned int
	Removed int
	Bytes   int64
}

// ListCachedPaths returns existing local cached image file paths for postingID
// ordered by image index ascending.
func ListCachedPaths(cacheDir string, postingID uint) []string {
	pattern := filepath.Join(cacheDir, strconv.FormatUint(uint64(postingID), 10)+"_*")
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return nil
	}
	sort.Strings(matches)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		info, statErr := os.Stat(m)
		if statErr == nil && !info.IsDir() && info.Size() > 0 {
			out = append(out, m)
		}
	}
	return out
}

// RemovePostingCache removes cached image files for the given posting IDs.
// Missing directories or files are ignored. Returns the number of deleted files.
func RemovePostingCache(cacheDir string, postingIDs []uint) int {
	if cacheDir == "" || len(postingIDs) == 0 {
		return 0
	}
	removed := 0
	for _, id := range postingIDs {
		for _, p := range ListCachedPaths(cacheDir, id) {
			if err := os.Remove(p); err == nil {
				removed++
			}
		}
	}
	return removed
}

// PruneCache deletes cached image files whose posting ID is present in
// processedIDs or whose modification time is older than maxAge relative to now.
// When dryRun is true, no files are removed but PruneStats still reports what
// would be reclaimed.
func PruneCache(
	cacheDir string,
	processedIDs map[uint]struct{},
	maxAge time.Duration,
	now time.Time,
	dryRun bool,
) (PruneStats, error) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return PruneStats{}, nil
		}
		return PruneStats{}, fmt.Errorf("read cache dir %s: %w", cacheDir, err)
	}

	if now.IsZero() {
		now = time.Now()
	}

	var stats PruneStats
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		stats.Scanned++

		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}

		if !shouldPruneFile(entry.Name(), info.ModTime(), processedIDs, maxAge, now) {
			continue
		}

		if !dryRun {
			fullPath := filepath.Join(cacheDir, entry.Name())
			if remErr := os.Remove(fullPath); remErr != nil && !errors.Is(remErr, os.ErrNotExist) {
				return stats, fmt.Errorf("remove cached image %s: %w", fullPath, remErr)
			}
		}
		stats.Removed++
		stats.Bytes += info.Size()
	}

	return stats, nil
}

func shouldPruneFile(name string, modTime time.Time, processedIDs map[uint]struct{}, maxAge time.Duration, now time.Time) bool {
	if pid, ok := parsePostingIDFromCacheName(name); ok {
		if _, processed := processedIDs[pid]; processed {
			return true
		}
	}
	return maxAge > 0 && now.Sub(modTime) > maxAge
}

func parsePostingIDFromCacheName(name string) (uint, bool) {
	prefix, _, ok := strings.Cut(name, "_")
	if !ok || prefix == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(prefix, 10, 64)
	if err != nil || v == 0 {
		return 0, false
	}
	return uint(v), true
}
