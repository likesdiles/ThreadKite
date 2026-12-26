package buildinfo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type transportFunc func(*http.Request) *http.Response

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req), nil }

const repoName = "owner/repo"
const page = "https://github.com/owner/repo/releases/"
const rest = "https://api.github.com/repos/owner/repo/releases/latest"
const anchor = `<a href="/owner/repo/releases/download/v1.0.0/ThreadKite-android-0.4.2.apk">Android</a>`
const metadata = `{"tag_name":"v1.0.0","assets":[{"name":"ThreadKite-android-0.4.2.apk"}]}`

func mockGitHub(t *testing.T, f func(string) *http.Response) {
	t.Helper()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = transportFunc(func(req *http.Request) *http.Response {
		if req.Method != "GET" || req.Body != nil || len(req.Header) != 0 {
			t.Errorf("unexpected request data: %v", req.Header)
		}
		return f(req.URL.String())
	})
}

func response(status int, body string) *http.Response {
	r := &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
	if status == 302 {
		r.Header.Set("Location", body)
	}
	return r
}

func TestPublicReleaseSharedWithoutAPI(t *testing.T) {
	var calls atomic.Int32
	started, proceed := make(chan struct{}), make(chan struct{})
	mockGitHub(t, func(url string) *http.Response {
		if calls.Add(1) == 1 {
			close(started)
			<-proceed
		}
		switch url {
		case page + "latest":
			return response(302, page+"tag/v1.0.0")
		case page + "expanded_assets/v1.0.0":
			return response(200, anchor)
		default:
			t.Errorf("unexpected request to %s", url)
			return response(403, "")
		}
	})
	var c releaseCache
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cancelled := make(chan error, 1)
	go func() { _, err := c.latest(ctx, repoName, true); cancelled <- err }()
	<-started
	cancel()
	if err := <-cancelled; !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			android := i%2 == 0
			want := "1.0.0"
			if android {
				want = "0.4.2"
			}
			if got, err := c.latest(t.Context(), repoName, android); err != nil || got != want {
				t.Errorf("got %s, %v", got, err)
			}
		})
	}
	close(proceed)
	wg.Wait()
	if _, err := c.latest(t.Context(), "../invalid", false); err == nil || calls.Load() != 2 {
		t.Fatal(err, calls.Load())
	}
}

func TestQuotaDoesNotBlockPublicLookup(t *testing.T) {
	for _, status := range []int{403, 429} {
		var c releaseCache
		var web, api atomic.Int32
		mockGitHub(t, func(url string) *http.Response {
			switch url {
			case page + "latest":
				if web.Add(1) == 1 {
					return response(503, "")
				}
				return response(302, "/owner/repo/releases/tag/v1.0.0")
			case page + "expanded_assets/v1.0.0":
				if web.Load() == 2 {
					return response(503, "")
				}
				return response(200, anchor)
			case rest:
				api.Add(1)
				r := response(status, "")
				r.Header.Set("Retry-After", "300")
				return r
			default:
				t.Error(url)
				return response(500, "")
			}
		})
		if _, err := c.latest(t.Context(), repoName, false); err == nil {
			t.Fatal("reported success during total outage")
		}
		if time.Until(c.apiRetry) < 290*time.Second {
			t.Fatal("no cooldown")
		}
		c.until = time.Time{}
		if v, err := c.latest(t.Context(), repoName, false); err != nil || v != "1.0.0" {
			t.Fatal(v, err)
		}
		if _, err := c.latest(t.Context(), repoName, true); err == nil {
			t.Fatal("invented APK")
		}
		c.until = time.Time{}
		if v, err := c.latest(t.Context(), repoName, true); err != nil || v != "0.4.2" || api.Load() != 1 {
			t.Fatal(v, err, api.Load())
		}
	}
}

func TestReleaseFallbackAndPinnedTag(t *testing.T) {
	for _, dest := range []string{"https://example.org/owner/repo/releases/tag/v1.0.0", page + "tag/v1.0.0?x", page + "tag/v1.0.0-rc", "/other/repo/releases/tag/v1.0.0", page + "tag/v1.0.0", page + "tag/v2.0.0"} {
		mockGitHub(t, func(url string) *http.Response {
			switch url {
			case page + "latest":
				return response(302, dest)
			case rest:
				return response(200, metadata)
			case page + "expanded_assets/v1.0.0", page + "expanded_assets/v2.0.0":
				if !strings.HasPrefix(dest, page+"tag/") || !strings.HasSuffix(dest, ".0") {
					t.Error(dest)
				}
				return response(200, "markup changed")
			default:
				t.Errorf("followed untrusted redirect %s", url)
				return response(500, "")
			}
		})
		var c releaseCache
		got := c.lookup(t.Context(), repoName)
		want := releaseInfo{"1.0.0", "0.4.2"}
		if dest == page+"tag/v2.0.0" {
			want = releaseInfo{"2.0.0", ""}
		}
		if got != want {
			t.Errorf("%s: %v", dest, got)
		}
	}
}

func TestReleaseAssetBoundaries(t *testing.T) {
	const prefix = "/owner/repo/releases/download/v1.0.0/"
	for _, bad := range []string{anchor + anchor, "<script>" + anchor + "</script>", strings.Replace(anchor, "owner/", "other/", 1), strings.Replace(anchor, "v1.", "v2.", 1), strings.Replace(anchor, ".apk", ".apk.zip", 1), anchor + strings.Repeat(" ", maxMetadata)} {
		if v := readAssets(strings.NewReader(bad), prefix); v != "" {
			t.Fatal(v)
		}
	}
	if readRelease(strings.NewReader(metadata+strings.Repeat(" ", maxMetadata))).version != "" {
		t.Error("oversized API result")
	}
}
