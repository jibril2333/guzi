package scrape

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"github.com/rei/guzi/internal/store"
)

const userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36"

// Fetcher is a polite HTTP client: one request per host at a time, spaced by
// Delay.
type Fetcher struct {
	HTTP  *http.Client
	Delay time.Duration

	mu   sync.Mutex
	next map[string]time.Time
}

func NewFetcher() *Fetcher {
	return &Fetcher{
		HTTP:  &http.Client{Timeout: 30 * time.Second},
		Delay: 700 * time.Millisecond,
		next:  map[string]time.Time{},
	}
}

func (f *Fetcher) wait(ctx context.Context, host string) error {
	f.mu.Lock()
	now := time.Now()
	at := f.next[host]
	if at.Before(now) {
		at = now
	}
	f.next[host] = at.Add(f.Delay)
	f.mu.Unlock()
	if d := time.Until(at); d > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
	return nil
}

// Get fetches a URL and returns the body, the final URL after redirects and
// the content type.
func (f *Fetcher) Get(ctx context.Context, rawURL string, referer string) ([]byte, *url.URL, string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil, "", err
	}
	if err := f.wait(ctx, u.Host); err != nil {
		return nil, nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Language", "ja,en;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := f.HTTP.Do(req)
	if err != nil {
		return nil, nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, "", fmt.Errorf("GET %s: HTTP %d", rawURL, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 30<<20))
	if err != nil {
		return nil, nil, "", err
	}
	return body, resp.Request.URL, resp.Header.Get("Content-Type"), nil
}

// HTML fetches and parses a page, decoding Shift_JIS / EUC-JP pages to UTF-8.
func (f *Fetcher) HTML(ctx context.Context, rawURL string) (*html.Node, *url.URL, error) {
	body, final, ct, err := f.Get(ctx, rawURL, "")
	if err != nil {
		return nil, nil, err
	}
	doc, err := html.Parse(decode(body, ct))
	if err != nil {
		return nil, nil, err
	}
	return doc, final, nil
}

var metaCharsetRe = regexp.MustCompile(`(?i)<meta[^>]+charset\s*=\s*["']?\s*([a-z0-9_-]+)`)

// decode converts a page to UTF-8. The declared charset wins; a page that
// declares none and is valid UTF-8 is taken as UTF-8. The standard sniffer
// only looks at the first 1024 bytes and falls back to windows-1252, which
// garbles pages whose <meta charset> sits behind a long <head>.
func decode(body []byte, ct string) io.Reader {
	label := ""
	if _, params, err := mime.ParseMediaType(ct); err == nil {
		label = params["charset"]
	}
	if label == "" {
		head := body
		if len(head) > 64<<10 {
			head = head[:64<<10]
		}
		if m := metaCharsetRe.FindSubmatch(head); m != nil {
			label = string(m[1])
		}
	}
	if label == "" && utf8.Valid(body) {
		label = "utf-8"
	}
	if label == "" {
		if r, err := charset.NewReader(bytes.NewReader(body), ct); err == nil {
			return r
		}
		return bytes.NewReader(body)
	}
	if strings.EqualFold(label, "utf-8") || strings.EqualFold(label, "utf8") {
		return bytes.NewReader(body)
	}
	r, err := charset.NewReaderLabel(label, bytes.NewReader(body))
	if err != nil {
		return bytes.NewReader(body)
	}
	return r
}

// Images downloads remote images into Dir and remembers which file each URL
// became, so a URL is only ever fetched once.
type Images struct {
	Dir   string
	Store *store.Store
	F     *Fetcher
}

// Local returns the local file name for a remote image, downloading it on
// first sight. It returns "" when the image cannot be fetched.
func (im *Images) Local(ctx context.Context, remote, referer string) string {
	if remote == "" {
		return ""
	}
	if f, ok := im.Store.ImageFile(ctx, remote); ok {
		if _, err := os.Stat(filepath.Join(im.Dir, f)); err == nil {
			return f
		}
	}
	body, _, ct, err := im.F.Get(ctx, remote, referer)
	if err != nil || len(body) < 512 {
		return ""
	}
	ext := imageExt(ct, body)
	if ext == "" {
		return ""
	}
	sum := sha1.Sum([]byte(remote))
	name := hex.EncodeToString(sum[:10]) + ext
	if err := os.WriteFile(filepath.Join(im.Dir, name), body, 0o644); err != nil {
		return ""
	}
	_ = im.Store.PutImage(ctx, remote, name)
	return name
}

func imageExt(ct string, body []byte) string {
	mt, _, _ := mime.ParseMediaType(ct)
	if !strings.HasPrefix(mt, "image/") || mt == "image/svg+xml" {
		mt = http.DetectContentType(body)
	}
	switch mt {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/avif":
		return ".avif"
	}
	return ""
}
