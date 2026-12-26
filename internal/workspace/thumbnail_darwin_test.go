//go:build darwin && cgo

package workspace

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestImageIONative(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 2160, 3840))); err != nil {
		t.Fatal(err)
	}
	im, ok := nativeThumbnail(b.Bytes(), 840)
	if !ok || im.MIME != "image/png" {
		t.Fatal("missing native thumbnail")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(im.Data))
	if err != nil || cfg.Height != 840 || cfg.Width < 472 || cfg.Width > 473 {
		t.Fatal(cfg, err)
	}
}
