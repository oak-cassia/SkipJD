// Package media downloads and caches job-posting images safely for 1-Pass
// multimodal evaluation, with SSRF protection, size limits, and signature checks.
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
	"net/netip"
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
	gamejobReferer     = "https://www.gamejob.co.kr/"
	downloadTimeout     = 15 * time.Second
	httpRetryAttempts   = 3
	httpRetryBaseDelay  = 500 * time.Millisecond
	defaultMinImageSize = 12 * 1024 // 12 KiB: skips tiny UI icons/buttons
	maxGIFBytes         = 1 << 20   // 1 MiB: skips multi-MB animated promo GIFs
	maxImageBytes       = 15 << 20  // 15 MiB
	maxRedirects        = 5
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
	errURLNotAllowed = errors.New("image url not allowed")
	errNotImage      = errors.New("response is not an image")
	errImageTooLarge = errors.New("image exceeds size limit")
	errImageTooSmall = errors.New("image below minimum useful size")
)

type statusErr struct {
	status int
	msg    string
}

func (e statusErr) Error() string { return e.msg }

// Downloader fetches job-posting images from public HTTP(S) hosts and caches
// them on disk while blocking private/loopback SSRF targets.
type Downloader struct {
	client        *http.Client
	minImageBytes int
	logf          func(string, ...any)
}

// NewDownloader returns a Downloader configured with SSRF-safe dialing and
// redirect validation.
func NewDownloader() *Downloader {
	baseTransport, ok := http.DefaultTransport.(*http.Transport)
	var transport *http.Transport
	if ok {
		transport = baseTransport.Clone()
	} else {
		transport = &http.Transport{}
	}
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport.DialContext = safeDialContext(dialer)

	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("stopped after too many redirects")
			}
			return validateImageURL(req.URL)
		},
	}

	return &Downloader{
		client:        client,
		minImageBytes: defaultMinImageSize,
		logf:          log.Printf,
	}
}

// Download fetches raw image bytes and a detected file extension (e.g. ".png")
// from rawURL after validating the URL, status code, size cap, and signature.
func (d *Downloader) Download(ctx context.Context, rawURL string) ([]byte, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, "", fmt.Errorf("parse url: %w", err)
	}
	if err = validateImageURL(parsed); err != nil {
		return nil, "", err
	}

	var payload []byte
	var ext string

	retryErr := retry.Do(ctx, httpRetryAttempts, httpRetryBaseDelay,
		func(attemptCtx context.Context) error {
			reqCtx, cancel := context.WithTimeout(attemptCtx, downloadTimeout)
			defer cancel()

			req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodGet, parsed.String(), nil)
			if reqErr != nil {
				return fmt.Errorf("build request: %w", reqErr)
			}
			req.Header.Set("User-Agent", browserUserAgent)
			req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
			if needsGamejobReferer(parsed.Hostname()) {
				req.Header.Set("Referer", gamejobReferer)
			}

			resp, doErr := d.client.Do(req)
			if doErr != nil {
				return fmt.Errorf("http get: %w", doErr)
			}
			defer func() { _ = resp.Body.Close() }()

			if resp.StatusCode != http.StatusOK {
				return statusErr{status: resp.StatusCode, msg: "status " + strconv.Itoa(resp.StatusCode)}
			}

			bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
			if readErr != nil {
				return fmt.Errorf("read body: %w", readErr)
			}
			if len(bodyBytes) > maxImageBytes {
				return fmt.Errorf("%w: >%d bytes", errImageTooLarge, maxImageBytes)
			}

			detectedExt := detectImageExt(bodyBytes, resp.Header.Get("Content-Type"))
			if detectedExt == "" {
				return fmt.Errorf("%w: ct=%q bytes=%d", errNotImage, resp.Header.Get("Content-Type"), len(bodyBytes))
			}
			if d.minImageBytes > 0 && len(bodyBytes) < d.minImageBytes {
				return fmt.Errorf("%w: %d bytes (<%d)", errImageTooSmall, len(bodyBytes), d.minImageBytes)
			}
			if detectedExt == ".gif" && len(bodyBytes) > maxGIFBytes {
				return fmt.Errorf("%w: animated gif %d bytes (>%d)", errImageTooLarge, len(bodyBytes), maxGIFBytes)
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

func validateImageURL(u *url.URL) error {
	if u == nil {
		return fmt.Errorf("%w: nil url", errURLNotAllowed)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: scheme %q", errURLNotAllowed, u.Scheme)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return fmt.Errorf("%w: host %q", errURLNotAllowed, host)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !isPublicIP(ip) {
			return fmt.Errorf("%w: non-public ip %s", errURLNotAllowed, host)
		}
	}
	return nil
}

func safeDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("split host port: %w", err)
		}

		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, fmt.Errorf("resolve host %s: %w", host, err)
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("%w: no ips resolved for %s", errURLNotAllowed, host)
		}

		for _, ip := range ips {
			if !isPublicIP(ip) {
				return nil, fmt.Errorf("%w: host %s resolved to non-public ip %s", errURLNotAllowed, host, ip)
			}
		}

		var lastErr error
		for _, ip := range ips {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		return nil, lastErr
	}
}

func isPublicIP(ip netip.Addr) bool {
	u := ip.Unmap()
	if !u.IsValid() {
		return false
	}
	if u.IsLoopback() || u.IsPrivate() || u.IsLinkLocalUnicast() ||
		u.IsLinkLocalMulticast() || u.IsMulticast() || u.IsUnspecified() {
		return false
	}
	// Carrier-grade NAT (100.64.0.0/10) is also non-public.
	if u.Is4() {
		b := u.As4()
		if b[0] == 100 && b[1] >= 64 && b[1] <= 127 {
			return false
		}
	}
	return true
}

func needsGamejobReferer(host string) bool {
	h := strings.ToLower(host)
	return h == "gamejob.co.kr" || strings.HasSuffix(h, ".gamejob.co.kr") ||
		h == "jobkorea.co.kr" || strings.HasSuffix(h, ".jobkorea.co.kr")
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
	if errors.Is(err, errURLNotAllowed) || errors.Is(err, errNotImage) ||
		errors.Is(err, errImageTooLarge) || errors.Is(err, errImageTooSmall) {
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
