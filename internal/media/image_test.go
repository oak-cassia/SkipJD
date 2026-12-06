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

func TestDownloaderCachesImagesFromExternalCDNsAndSetsRefererConditionally(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01}
	jpgBytes := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10}
	var hits atomic.Int32
	referers := make(map[string]string)

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			hits.Add(1)
			referers[r.URL.Host] = r.Header.Get("Referer")

			switch r.URL.Path {
			case "/bad":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/html"}},
					Body:       io.NopCloser(bytes.NewBufferString("<html>not an image</html>")),
				}, nil
			case "/poster":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/jpeg"}},
					Body:       io.NopCloser(bytes.NewReader(jpgBytes)),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/octet-stream"}},
					Body:       io.NopCloser(bytes.NewReader(pngBytes)),
				}, nil
			}
		}),
	}

	dl := &Downloader{
		client: client,
		logf:   func(string, ...any) {},
	}

	cacheDir := t.TempDir()
	urls := []string{
		"https://file1.jobkorea.co.kr/ok",
		"https://opening-attachments.greetinghr.com/poster",
		"https://imgs.gamejob.co.kr/bad",
	}

	paths := dl.CachePostingImages(context.Background(), cacheDir, 42, urls)
	require.Len(t, paths, 2)
	assert.Equal(t, filepath.Join(cacheDir, "42_0.png"), paths[0])
	assert.Equal(t, filepath.Join(cacheDir, "42_1.jpg"), paths[1])

	assert.Equal(t, gamejobReferer, referers["file1.jobkorea.co.kr"])
	assert.Empty(t, referers["opening-attachments.greetinghr.com"], "third-party CDN should not receive gamejob referer")

	gotBytes, err := os.ReadFile(paths[0])
	require.NoError(t, err)
	assert.Equal(t, pngBytes, gotBytes)
	assert.Equal(t, int32(3), hits.Load())

	// Second call reuses cached files without re-fetching.
	paths2 := dl.CachePostingImages(context.Background(), cacheDir, 42, urls[:2])
	require.Len(t, paths2, 2)
	assert.Equal(t, int32(3), hits.Load(), "cached images must not trigger HTTP requests")
}

func TestDownloaderBlocksSSRFTargets(t *testing.T) {
	dl := NewDownloader()
	blocked := []string{
		"http://localhost/secret.png",
		"http://127.0.0.1/secret.png",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal.png",
		"http://192.168.1.10/a.png",
		"http://[::1]/a.png",
		"http://metadata.internal/a.png",
		"file:///etc/passwd",
	}

	for _, rawURL := range blocked {
		t.Run(rawURL, func(t *testing.T) {
			_, _, err := dl.Download(context.Background(), rawURL)
			require.ErrorIs(t, err, errURLNotAllowed)
		})
	}
}

func TestDownloaderSkipsTinyIconsAndOversizedGIFs(t *testing.T) {
	tinyPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01}
	hugeGIF := append([]byte("GIF89a"), make([]byte, maxGIFBytes+10)...)

	dl := &Downloader{
		minImageBytes: defaultMinImageSize,
		logf:          func(string, ...any) {},
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/tiny.png" {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"image/png"}},
						Body:       io.NopCloser(bytes.NewReader(tinyPNG)),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/gif"}},
					Body:       io.NopCloser(bytes.NewReader(hugeGIF)),
				}, nil
			}),
		},
	}

	_, _, err := dl.Download(context.Background(), "https://cdn.example.com/tiny.png")
	require.ErrorIs(t, err, errImageTooSmall)

	_, _, err = dl.Download(context.Background(), "https://cdn.example.com/banner.gif")
	require.ErrorIs(t, err, errImageTooLarge)
}
