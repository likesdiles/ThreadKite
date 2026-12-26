// Package buildinfo holds public display metadata. Local builds have no
// implicit upstream and never contact a third-party service at startup.
package buildinfo

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

//go:embed VERSION
var version string

var (
	Version       = strings.TrimSpace(version)
	Repository    string
	Android       string
	AndroidSigner string
	apkName       = regexp.MustCompile("^ThreadKite-android-([0-9]{1,5}[.][0-9]{1,5}[.][0-9]{1,5})[.]apk$")
	slug          = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9][a-zA-Z0-9_.-]{0,99}$`)
	tag           = regexp.MustCompile(`^v[0-9]{1,5}\.[0-9]{1,5}\.[0-9]{1,5}$`)
	unavailable   = errors.New("release unavailable")
)

func ReleasePage() string {
	if !slug.MatchString(Repository) {
		return ""
	}
	return "https://github.com/" + Repository + "/releases/latest"
}

// Invoked only by an owner's explicit check. No origin, access token,
// device information, local version or user-provided URL is sent.
func Latest(ctx context.Context) (string, error)        { return latest(ctx, false) }
func LatestAndroid(ctx context.Context) (string, error) { return latest(ctx, true) }
func latest(ctx context.Context, android bool) (string, error) {
	if ReleasePage() == "" {
		return "", unavailable
	}
	client := &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/"+Repository+"/releases/latest", nil)
	if err != nil {
		return "", unavailable
	}
	res, err := client.Do(req)
	if err != nil {
		return "", unavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", unavailable
	}
	return readRelease(res.Body, android)
}
func readVersion(body io.Reader) (string, error) {
	return readRelease(body, false)
}
func readRelease(body io.Reader, android bool) (string, error) {
	var release struct {
		Assets            []struct{ Name string }
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
	}
	if json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(&release) != nil || !tag.MatchString(release.Tag) || release.Draft || release.Prerelease {
		return "", unavailable
	}
	if android {
		var version string
		for _, asset := range release.Assets {
			if match := apkName.FindStringSubmatch(asset.Name); match != nil {
				if version != "" {
					return "", unavailable
				}
				version = match[1]
			}
		}
		if version == "" {
			return "", unavailable
		}
		return version, nil
	}
	return release.Tag[1:], nil
}
