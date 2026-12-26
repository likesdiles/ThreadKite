// Package buildinfo holds public display metadata. Local builds have no
// implicit upstream and never contact a third-party service at startup.
package buildinfo

import (
	_ "embed"
	"errors"
	"regexp"
	"strings"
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
