package buildinfo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

type releaseInfo struct{ version, android string }

// Only a manual owner check reaches GitHub. Coalesce concurrent checks, including
// Android and desktop, without tying their shared request to one caller's lifetime.
type releaseCache struct {
	mu       sync.Mutex
	repo     string
	until    time.Time
	value    releaseInfo
	pending  chan struct{}
	apiRetry time.Time // only touched by the single in-flight lookup
}

var releases releaseCache

func Latest(ctx context.Context) (string, error) { return releases.latest(ctx, Repository, false) }
func LatestAndroid(ctx context.Context) (string, error) {
	return releases.latest(ctx, Repository, true)
}

func (c *releaseCache) latest(ctx context.Context, repo string, android bool) (string, error) {
	if !slug.MatchString(repo) {
		return "", unavailable
	}
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		c.mu.Lock()
		if repo == c.repo && time.Now().Before(c.until) {
			version := c.value.version
			if android {
				version = c.value.android
			}
			c.mu.Unlock()
			if version == "" {
				return "", unavailable
			}
			return version, nil
		}
		if c.pending == nil {
			c.pending = make(chan struct{})
			go c.refresh(repo)
		}
		done := c.pending
		c.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

func (c *releaseCache) refresh(repo string) {
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	result := c.lookup(ctx, repo)
	ttl := 2 * time.Minute
	if result.android == "" {
		ttl = 15 * time.Second
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.value, c.repo, c.until = result, repo, time.Now().Add(ttl)
	close(c.pending)
	c.pending = nil
}

// Never follow a server-provided URL. Only extract a version from a redirect
// pinned to the configured repository, then construct the assets URL locally.
func (c *releaseCache) lookup(ctx context.Context, repo string) releaseInfo {
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(url string, handle func(*http.Response)) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return
		}
		res, err := client.Do(req)
		if err != nil {
			return
		}
		defer res.Body.Close()
		handle(res)
	}
	path := "/" + repo + "/releases/"
	base := "https://github.com" + path
	var result releaseInfo
	get(base+"latest", func(res *http.Response) {
		switch res.StatusCode {
		case 301, 302, 303, 307, 308:
			target := strings.TrimPrefix(res.Header.Get("Location"), "https://github.com")
			if v, ok := strings.CutPrefix(target, path+"tag/"); ok && tag.MatchString(v) {
				result.version = v[1:]
			}
		}
	})
	if result.version != "" {
		v := "v" + result.version
		get(base+"expanded_assets/"+v, func(res *http.Response) {
			if res.StatusCode == http.StatusOK {
				result.android = readAssets(res.Body, path+"download/"+v+"/")
			}
		})
	}
	// REST is a fallback if GitHub changes its web markup or the site is
	// unreachable. Never combine the tag and APK of two different releases.
	if result.android == "" && !time.Now().Before(c.apiRetry) {
		get("https://api.github.com/repos/"+repo+"/releases/latest", func(res *http.Response) {
			switch res.StatusCode {
			case http.StatusForbidden, http.StatusTooManyRequests:
				c.apiRetry = retryTime(res.Header, time.Now())
			case http.StatusOK:
				api := readRelease(res.Body)
				if result.version == "" || result.version == api.version {
					result = api
				}
			}
		})
	}
	return result
}

func retryTime(h http.Header, now time.Time) time.Time {
	delay := time.Minute
	if sec, err := strconv.ParseInt(h.Get("Retry-After"), 10, 32); err == nil {
		delay = max(delay, time.Duration(sec)*time.Second)
	}
	if epoch, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		delay = max(delay, time.Unix(epoch, 0).Sub(now))
	}
	return now.Add(min(delay, time.Hour))
}

const maxMetadata = 1 << 20

func readAssets(body io.Reader, prefix string) string {
	r := &io.LimitedReader{R: body, N: maxMetadata + 1}
	z := html.NewTokenizer(r)
	var version string
	for {
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() != io.EOF || r.N == 0 {
				return ""
			}
			return version
		case html.StartTagToken:
			token := z.Token()
			if token.Data != "a" {
				continue
			}
			for _, attr := range token.Attr {
				if attr.Key != "href" {
					continue
				}
				name, ok := strings.CutPrefix(strings.TrimPrefix(attr.Val, "https://github.com"), prefix)
				if !ok {
					continue
				}
				if match := apkName.FindStringSubmatch(name); match != nil {
					if version != "" {
						return ""
					}
					version = match[1]
				}
			}
		}
	}
}

func readRelease(body io.Reader) releaseInfo {
	var release struct {
		Assets            []struct{ Name string }
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
	}
	data, err := io.ReadAll(io.LimitReader(body, maxMetadata+1))
	if err != nil || len(data) > maxMetadata || json.Unmarshal(data, &release) != nil || !tag.MatchString(release.Tag) || release.Draft || release.Prerelease {
		return releaseInfo{}
	}
	result := releaseInfo{version: release.Tag[1:]}
	for _, asset := range release.Assets {
		if match := apkName.FindStringSubmatch(asset.Name); match != nil {
			if result.android != "" {
				return releaseInfo{version: result.version}
			}
			result.android = match[1]
		}
	}
	return result
}
