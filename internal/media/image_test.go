package media

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestDownloaderCachesImagesAndDetectsExtension(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01}
	var hits atomic.Int32

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			hits.Add(1)
			if r.URL.Path == "/bad" {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/html"}},
					Body:       io.NopCloser(bytes.NewBufferString("<html>not an image</html>")),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/octet-stream"}},
				Body:       io.NopCloser(bytes.NewReader(pngBytes)),
			}, nil
		}),
	}

	dl := &Downloader{
		client:       client,
		allowedHosts: []string{defaultAllowedHost},
		logf:         func(string, ...any) {},
	}

	cacheDir := t.TempDir()
	urls := []string{
		"https://imgs.gamejob.co.kr/ok",
		"https://imgs.gamejob.co.kr/bad",
	}

	paths := dl.CachePostingImages(context.Background(), cacheDir, 42, urls)
	require.Len(t, paths, 1)
	assert.Equal(t, filepath.Join(cacheDir, "42_0.png"), paths[0])

	gotBytes, err := os.ReadFile(paths[0])
	require.NoError(t, err)
	assert.Equal(t, pngBytes, gotBytes)
	assert.Equal(t, int32(2), hits.Load())

	// Second call reuses the cached file for index 0 without re-fetching it.
	paths2 := dl.CachePostingImages(context.Background(), cacheDir, 42, []string{"https://imgs.gamejob.co.kr/ok"})
	require.Len(t, paths2, 1)
	assert.Equal(t, paths[0], paths2[0])
	assert.Equal(t, int32(2), hits.Load(), "cached image must not trigger another HTTP request")
}

func TestDownloaderRejectsDisallowedHost(t *testing.T) {
	dl := NewDownloader()
	_, _, err := dl.Download(context.Background(), "https://evil.example.com/a.png")
	require.ErrorIs(t, err, errHostNotAllowed)
}
