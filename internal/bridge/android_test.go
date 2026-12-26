package bridge

import (
	"context"
	"testing"
	"threadline/internal/link"
)

func TestAndroidPackageOnlyForOwner(t *testing.T) {
	app := &App{APK: []byte("release")}
	for _, role := range []string{"reader", "operator", "owner"} {
		data, err := app.Process(context.Background(), link.Device{Role: role}, "android.download", []byte("{}"))
		if role == "owner" {
			if err != nil || string(data.([]byte)) != "release" {
				t.Fatal("owner download")
			}
		} else if data != nil || err != link.Denied {
			t.Fatal("non-owner download")
		}
	}
}
