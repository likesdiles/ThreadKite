package buildinfo

import (
	"strings"
	"testing"
)

func TestReleaseMetadata(t *testing.T) {
	if !tag.MatchString("v" + Version) {
		t.Fatal(Version)
	}
	if v := readRelease(strings.NewReader(`{"tag_name":"v1.12.0","body":"private"}`)).version; v != "1.12.0" {
		t.Fatal(v)
	}
	for _, raw := range []string{`{"tag_name":"v1.0.0","draft":true}`, `{"tag_name":"v0.2.2","prerelease":true}`, `{"tag_name":"v1.0.0\n"}`, `{"tag_name":"https://example.test"}`} {
		if readRelease(strings.NewReader(raw)).version != "" {
			t.Fatal(raw)
		}
	}
	for _, name := range []string{"../test", "foo/bar?q", "example.org/foo/path", "foo/%2e%2e"} {
		if slug.MatchString(name) {
			t.Fatal(name)
		}
	}
}

func TestAndroidAssets(t *testing.T) {
	const asset = `{"name":"ThreadKite-android-0.4.1.apk"}`
	for _, test := range []struct{ assets, want string }{
		{asset, "0.4.1"}, {asset + "," + asset, ""}, {`{"name":"ThreadKite-android-0.4.1.apk.zip"}`, ""}, {"", ""},
	} {
		v := readRelease(strings.NewReader(`{"tag_name":"v0.7.1","assets":[` + test.assets + `]}`)).android
		if v != test.want {
			t.Fatal(test, v)
		}
	}
}
