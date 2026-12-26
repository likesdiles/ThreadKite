package buildinfo

import (
	"strings"
	"testing"
)

func TestReleaseMetadata(t *testing.T) {
	if !tag.MatchString("v" + Version) {
		t.Fatal(Version)
	}
	if v, e := readVersion(strings.NewReader(`{"tag_name":"v1.12.0","body":"private"}`)); e != nil || v != "1.12.0" {
		t.Fatal(v, e)
	}
	for _, raw := range []string{`{"tag_name":"v1.0.0","draft":true}`, `{"tag_name":"v0.2.2","prerelease":true}`, `{"tag_name":"v1.0.0\n"}`, `{"tag_name":"https://example.test"}`} {
		if _, e := readVersion(strings.NewReader(raw)); e == nil {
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
		v, err := readRelease(strings.NewReader(`{"tag_name":"v0.7.1","assets":[`+test.assets+`]}`), true)
		if v != test.want || (err != nil) != (test.want == "") {
			t.Fatal(test, v, err)
		}
	}
}
