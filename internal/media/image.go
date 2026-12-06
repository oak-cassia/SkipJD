// Package media downloads and caches job-posting images safely for 1-Pass
// multimodal evaluation.
package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"skipjd/internal/retry"
)

const (
	browserUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " +
		"AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36"
	defaultAllowedHost = "gamejob.co.kr"
	refererURL         = "https://www.gamejob.co.kr/"
	downloadTimeout    = 15 * time.Second
	httpRetryAttempts  = 3
	httpRetryBaseDelay = 500 * time.Millisecond
)

type imageMagic struct {
	prefix []byte
	ext    string
}

// imageMagics guards against Content-Type spoofing and detects the canonical
// file extension from the payload's leading bytes.
var imageMagics = []imageMagic{
	{prefix: []byte{0xff, 0xd8, 0xff}, ext: ".jpg"},
	{prefix: []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, ext: ".png"},
	{prefix: []byte("GIF87a"), ext: ".gif"},
	{prefix: []byte("GIF89a"), ext: ".gif"},
	{prefix: []byte("RIFF"), ext: ".webp"},
	{prefix: []byte("BM"), ext: ".bmp"},
}

var (
	errHostNotAllowed = errors.New("host not allowed")
	errNotImage       = errors.New("response is not an image")
)

type statusErr struct {
	status int
	msg    string
}

func (e statusErr) Error() string { return e.msg }

// Downloader fetches job-posting images from allowed hosts and caches them on disk.
type Downloader struct {
	client       *http.Client
	allowedHosts []string
	logf         func(string, ...any)
}

// NewDownloader returns a Downloader restricted to gamejob.co.kr hosts.
func NewDownloader() *Downloader {
	return &Downloader{
		client:       http.DefaultClient,
		allowedHosts: []string{defaultAllowedHost},
		logf:         log.Printf,
	}
}

// Download fetches raw image bytes and a detected file extension (e.g. ".png")
// from rawURL after validating the host, status code, and image signature.
func (d *Downloader) Download(ctx context.Context, rawURL string) ([]byte, string, error) {
	allowed, err := d.hostAllowed(rawURL)
	if err != nil {
		return nil, "", err
	}
	if !allowed {
		return nil, "", fmt.Errorf("%w: %s", errHostNotAllowed, rawURL)
	}

	var payload []byte
	var ext string

	retryErr := retry.Do(ctx, httpRetryAttempts, httpRetryBaseDelay,
		func(attemptCtx context.Context) error {
			reqCtx, cancel := context.WithTimeout(attemptCtx, downloadTimeout)
			defer cancel()

			req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
			if reqErr != nil {
				return fmt.Errorf("build request: %w", reqErr)
			}
			req.Header.Set("User-Agent", browserUserAgent)
			req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
			req.Header.Set("Referer", refererURL)

			resp, doErr := d.client.Do(req)
			if doErr != nil {
				return fmt.Errorf("http get: %w", doErr)
			}
			defer func() { _ = resp.Body.Close() }()

			if resp.StatusCode != http.StatusOK {
				return statusErr{status: resp.StatusCode, msg: "status " + strconv.Itoa(resp.StatusCode)}
			}

			bodyBytes, readErr := io.ReadAll(resp.Body)
			if readErr != nil {
				return fmt.Errorf("read body: %w", readErr)
			}

			detectedExt := detectImageExt(bodyBytes, resp.Header.Get("Content-Type"))
			if detectedExt == "" {
				return fmt.Errorf("%w: ct=%q bytes=%d", errNotImage, resp.Header.Get("Content-Type"), len(bodyBytes))
			}

			payload = bodyBytes
			ext = detectedExt
			return nil
		},
		isRetryableImageHTTP,
	)

	if retryErr != nil {
		return nil, "", retryErr
	}
	return payload, ext, nil
}

// CachePostingImages downloads images for postingID into cacheDir and returns
// the local file paths for every image that succeeded (or was already cached).
// Per-image failures are logged and skipped so a single broken image never
// stalls candidate listing.
func (d *Downloader) CachePostingImages(ctx context.Context, cacheDir string, postingID uint, urls []string) []string {
	if len(urls) == 0 {
		return nil
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		d.logf("create image cache dir %s failed: %v", cacheDir, err)
		return nil
	}

	paths := make([]string, 0, len(urls))
	for idx, rawURL := range urls {
		if cached := findCachedFile(cacheDir, postingID, idx); cached != "" {
			paths = append(paths, cached)
			continue
		}

		payload, ext, err := d.Download(ctx, rawURL)
		if err != nil {
			d.logf("image download skipped posting_id=%d url=%s err=%v", postingID, rawURL, err)
			continue
		}

		dst := filepath.Join(cacheDir, fmt.Sprintf("%d_%d%s", postingID, idx, ext))
		if err := os.WriteFile(dst, payload, 0o600); err != nil {
			d.logf("image write failed posting_id=%d path=%s err=%v", postingID, dst, err)
			continue
		}
		paths = append(paths, dst)
	}
	return paths
}

func (d *Downloader) hostAllowed(rawURL string) (bool, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return false, fmt.Errorf("parse url: %w", err)
	}
	host := strings.ToLower(parsed.Hostname())
	for _, suffix := range d.allowedHosts {
		s := strings.ToLower(suffix)
		if host == s || strings.HasSuffix(host, "."+s) {
			return true, nil
		}
	}
	return false, nil
}

func detectImageExt(payload []byte, contentTypeHeader string) string {
	for _, magic := range imageMagics {
		if bytes.HasPrefix(payload, magic.prefix) {
			return magic.ext
		}
	}

	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(contentTypeHeader, ";", 2)[0]))
	switch ct {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/bmp":
		return ".bmp"
	default:
		if strings.HasPrefix(ct, "image/") {
			return ".img"
		}
		return ""
	}
}

func findCachedFile(cacheDir string, postingID uint, idx int) string {
	pattern := filepath.Join(cacheDir, fmt.Sprintf("%d_%d.*", postingID, idx))
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return ""
	}
	for _, m := range matches {
		info, statErr := os.Stat(m)
		if statErr == nil && !info.IsDir() && info.Size() > 0 {
			return m
		}
	}
	return ""
}

func isRetryableImageHTTP(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errHostNotAllowed) || errors.Is(err, errNotImage) {
		return false
	}
	var s statusErr
	if errors.As(err, &s) {
		switch {
		case s.status == http.StatusRequestTimeout, s.status == http.StatusTooManyRequests:
			return true
		case s.status >= 500 && s.status <= 599:
			return true
		default:
			return false
		}
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}
