package workspace

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopImagePathPermissions(t *testing.T) {
	data, err := os.ReadFile("../../web/public/icon-192.png")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	tools := Tools{Root: root}
	for _, folder := range []string{"截图", ".local"} {
		dir := filepath.Join(root, folder)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "screen 1.png")
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{file, filepath.ToSlash(file)} {
			if _, err := tools.Image(path); (err == nil) != (folder != ".local") {
				t.Fatalf("ordinary image %q: %v", path, err)
			}
			if _, err := tools.ViewedImage(path, info.ModTime().UnixMilli()); err != nil {
				t.Fatalf("verified view %q: %v", path, err)
			}
		}
	}
	for _, path := range []string{"x/../截图/screen 1.png", `x\..\截图\screen 1.png`} {
		if _, err := tools.Image(path); err != ErrRestricted {
			t.Fatalf("traversal %q: %v", path, err)
		}
	}
}

func TestRasterImageAccess(t *testing.T) {
	data, err := os.ReadFile("../../web/public/icon-192.png")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	tools := Tools{Root: root}
	outside := filepath.Join(t.TempDir(), "external.png")
	inside := filepath.Join(root, "demo.png")
	for _, path := range []string{inside, outside, filepath.Join(root, ".hidden.png"), filepath.Join(root, "text.txt")} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "fake.png"), []byte("<svg><script/></svg>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "large.png"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(root, "large.png"), maxImage+1); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"demo.png", "./demo.png", inside} {
		got, err := tools.Image(path)
		if err != nil || got.MIME != "image/png" || !bytes.Equal(got.Data, data) {
			t.Fatal("missing raster", err)
		}
	}
	for _, path := range []string{outside, ".hidden.png", "x/../demo.png", "link.png", "fake.png", "large.png", "text.txt", "https://example.org/demo.png"} {
		if _, err := tools.Image(path); err == nil {
			t.Fatal("unsafe image", path)
		}
	}
	info, err := os.Stat(inside)
	if err != nil {
		t.Fatal(err)
	}
	at := info.ModTime().UnixMilli()
	if image, err := tools.LinkedImagePart("demo.png", at, nil); err != nil || !bytes.Equal(image.Data, data) {
		t.Fatal("dated image link", err)
	}
	if _, err := tools.LinkedImagePart("demo.png", at-1, &ImageRange{}); err != ErrImageChanged {
		t.Fatal("accepted a changed linked image", err)
	}
	if _, err := tools.LinkedImagePart("demo.png", 0, nil); err != ErrRestricted {
		t.Fatal("undated link", err)
	}
	enc := base64.StdEncoding.EncodeToString(data)
	for _, v := range []string{enc, "data:image/png;base64," + enc} {
		got, err := GeneratedImage(v)
		if err != nil || got.MIME != "image/png" || !bytes.Equal(got.Data, data) {
			t.Fatal("invalid generated result", err)
		}
	}
	for _, v := range []string{"", "data:image/png;base64,PHN2Zz4=", "https://example.org/image.png", strings.Repeat("A", base64.StdEncoding.EncodedLen(maxImage)+1)} {
		if _, err := GeneratedImage(v); err == nil {
			t.Fatal("unsafe result")
		}
	}
}

func TestViewedImageScope(t *testing.T) {
	data, err := os.ReadFile("../../web/public/icon-192.png")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	tools := Tools{Root: root}
	write := func(path string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	dir := filepath.Join(root, "app", ".local", "screens")
	path := write(filepath.Join(dir, "capture.png"))
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	at := info.ModTime().UnixMilli()
	if got, err := tools.ViewedImage(path, at); err != nil || !bytes.Equal(got.Data, data) {
		t.Fatal("exact image", err)
	}
	if _, err := tools.LinkedImagePart(path, at, nil); err != ErrRestricted {
		t.Fatal("linked image accessed hidden file", err)
	}
	if _, err := tools.Image(path); err != ErrRestricted {
		t.Fatal("unverified link", err)
	}
	if _, err := tools.Files("app/.local/screens"); err == nil {
		t.Fatal("directory listing")
	}
	if _, err := tools.ViewedImage(path, at-1); err != ErrImageChanged {
		t.Fatal("file newer than the original view", err)
	}
	if _, err := tools.ViewedImage(path, 0); err != ErrRestricted {
		t.Fatal("missing timestamp", err)
	}
	link := filepath.Join(dir, "link.png")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, denied := range []string{
		link, "app/.local/screens/capture.png", dir + "/../screens/capture.png",
		write(filepath.Join(dir, ".private.png")), write(filepath.Join(dir, ".local", "capture.png")),
		write(filepath.Join(dir, "node_modules", "capture.png")), write(filepath.Join(root, ".git", "capture.png")),
		write(filepath.Join(t.TempDir(), ".local", "capture.png")),
	} {
		if _, err := tools.ViewedImage(denied, at+10000); err != ErrRestricted {
			t.Fatalf("unexpected access %s: %v", denied, err)
		}
	}
}

func TestInputImageRequiresPrivateUpload(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(key, home)
	}
	cache, err := os.UserCacheDir()
	if err != nil || !strings.HasPrefix(cache, home) {
		t.Fatal("expected isolated cache")
	}
	base := filepath.Join(cache, "ThreadlineAttachments")
	dir := filepath.Join(base, "file-example")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "upload.png")
	raw, err := os.ReadFile("../../web/public/icon-192.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	tools := Tools{Root: t.TempDir()}
	when := fi.ModTime().UnixMilli()
	if im, err := tools.InputImage(file, when); err != nil || !bytes.Equal(im.Data, raw) {
		t.Fatal("missing original", err)
	}
	for _, bad := range []int64{0, when - 1} {
		if _, err := tools.InputImage(file, bad); err == nil {
			t.Fatal("unchecked upload")
		}
	}
	if _, err := tools.Image(file); err == nil {
		t.Fatal("unverified path")
	}
	if err := os.Chmod(base, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := tools.InputImage(file, when); err == nil {
		t.Fatal("non-private cache")
	}
}

func TestThumbnailSafelyScalesRaster(t *testing.T) {
	for _, transparent := range []bool{true, false} {
		src := image.NewRGBA(image.Rect(0, 0, 1800, 900))
		if !transparent {
			draw.Draw(src, src.Bounds(), image.White, image.Point{}, draw.Src)
		}
		var b bytes.Buffer
		if err := png.Encode(&b, src); err != nil {
			t.Fatal(err)
		}
		im := Image{MIME: "image/png", Data: b.Bytes()}
		original := bytes.Clone(im.Data)
		got, err := im.Thumbnail()
		if err != nil || !bytes.Equal(im.Data, original) {
			t.Fatal("thumbnail", err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(got.Data))
		if err != nil || cfg.Width != 840 || cfg.Height != 420 || (got.MIME == "image/png") != transparent {
			t.Fatal(cfg, got.MIME, err)
		}
	}
	// A large GIF logical screen with no frame must be refused before decode.
	data := []byte("GIF89a\xff\xff\xff\xff\x00\x00\x00")
	if _, err := (Image{MIME: "image/gif", Data: data}).Thumbnail(); err != ErrImageSize {
		t.Fatal("pixel limit", err)
	}
}
