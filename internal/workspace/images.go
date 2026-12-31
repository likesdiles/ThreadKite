package workspace

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"threadline/internal/platform"
)

const maxImage = 12 << 20

var (
	ErrRestricted   = errors.New("restricted path")
	ErrImageSize    = errors.New("image too large")
	ErrImageType    = errors.New("unsupported image")
	ErrImageChanged = errors.New("image changed since view")
)

// Only serve recognized raster data to an image element. Neither a supplied
// MIME type nor a filename extension alone establishes an image's type.
type Image struct {
	MIME string `json:"mime"`
	Data []byte `json:"data"`
	// Present only on the chunked transport. Old tabs still receive a complete image.
	Size   int64  `json:"size,omitempty"`
	Offset int64  `json:"offset,omitempty"`
	Stamp  string `json:"stamp,omitempty"`
}

func raster(data []byte) (Image, error) {
	if len(data) > maxImage {
		return Image{}, ErrImageSize
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return Image{MIME: mime, Data: data}, nil
	}
	return Image{}, ErrImageType
}

func GeneratedImage(result string) (Image, error) {
	if strings.HasPrefix(result, "data:image/") {
		header, encoded, ok := strings.Cut(result, ",")
		if !ok || !strings.HasSuffix(header, ";base64") {
			return Image{}, ErrImageType
		}
		result = encoded
	}
	if len(result) > base64.StdEncoding.EncodedLen(maxImage) {
		return Image{}, ErrImageSize
	}
	b, err := base64.StdEncoding.DecodeString(result)
	if err != nil {
		return Image{}, ErrImageType
	}
	return raster(b)
}

// A nil range requests the complete file for thumbnailing or a legacy tab.
// A non-nil range never authorizes a path or a timestamp.
type ImageRange struct {
	Offset int64
	Stamp  string
}

func (t *Tools) Image(path string) (Image, error) {
	return t.ImagePart(path, nil)
}
func (t *Tools) ImagePart(path string, part *ImageRange) (Image, error) {
	return t.readImage(path, 0, false, part)
}

// LinkedImagePart verifies the date on every read and never grants the
// hidden-directory exception reserved for native imageView records.
func (t *Tools) LinkedImagePart(path string, at int64, part *ImageRange) (Image, error) {
	if at <= 0 {
		return Image{}, ErrRestricted
	}
	return t.readImage(path, at, false, part)
}

// ViewedImage requires the timestamp and exact path verified against a
// native Codex record by the bridge, never a timestamp from the device.
func (t *Tools) ViewedImage(path string, at int64) (Image, error) {
	return t.ViewedImagePart(path, at, nil)
}
func (t *Tools) ViewedImagePart(path string, at int64, part *ImageRange) (Image, error) {
	path = filepath.FromSlash(path)
	if at <= 0 || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return Image{}, ErrRestricted
	}
	return t.readImage(path, at, true, part)
}

func (t *Tools) readImage(path string, viewedAt int64, allowLocal bool, part *ImageRange) (Image, error) {
	// Codex records use native separators, while mobile clients send slashes.
	// Reject traversal before cleaning either representation.
	path = filepath.ToSlash(path)
	if t.Root == "" || path == "" || strings.Contains(path, "\\") {
		return Image{}, ErrRestricted
	}
	for _, p := range strings.Split(path, "/") {
		if p == ".." {
			return Image{}, ErrRestricted
		}
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
	default:
		return Image{}, ErrImageType
	}
	if filepath.IsAbs(path) {
		relative, err := filepath.Rel(t.Root, path)
		if err != nil {
			return Image{}, ErrRestricted
		}
		path = relative
	}
	f, err := t.openFile(filepath.Clean(path), allowLocal)
	if err != nil {
		return Image{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return Image{}, invalid
	}
	if viewedAt > 0 && info.ModTime().UnixMilli() > viewedAt {
		return Image{}, ErrImageChanged
	}
	if info.Size() > maxImage {
		return Image{}, ErrImageSize
	}
	var result Image
	n := info.Size()
	if part != nil {
		id := platform.FileID(f, info)
		if id == "" || part.Offset < 0 || part.Offset%ChunkSize != 0 || part.Offset > 0 && part.Offset >= n {
			return Image{}, ErrImageChanged
		}
		result.Size = n
		result.Offset = part.Offset
		result.Stamp = fmt.Sprintf("f-%s-%x-%x", id, info.ModTime().UnixNano(), n)
		if (part.Offset > 0 || part.Stamp != "") && part.Stamp != result.Stamp {
			return Image{}, ErrImageChanged
		}
		n = min(ChunkSize, n-part.Offset)
	}
	// Use the actual file signature even on later chunks. Checks on both sides
	// of the read ensure a change cannot splice a new file into a transfer.
	result.Data = make([]byte, n)
	if _, err := f.ReadAt(result.Data, result.Offset); err != nil {
		return Image{}, ErrImageChanged
	}
	header := result.Data
	if result.Offset != 0 {
		header = make([]byte, 512)
		if _, err := f.ReadAt(header, 0); err != nil {
			return Image{}, ErrImageChanged
		}
	}
	after, err := f.Stat()
	if err != nil || !after.ModTime().Equal(info.ModTime()) || after.Size() != info.Size() {
		return Image{}, ErrImageChanged
	}
	first, err := raster(header)
	if err != nil {
		return Image{}, err
	}
	result.MIME = first.MIME
	return result, nil
}

// InputImage is called only for localImage blocks of verified user messages.
// A local upload outside the project must be in this user's private upload
// cache. Never let a missing timestamp authorize a cache read.
func (t *Tools) InputImage(path string, at int64) (Image, error) {
	return t.InputImagePart(path, at, nil)
}
func (t *Tools) InputImagePart(path string, at int64, part *ImageRange) (Image, error) {
	path = filepath.FromSlash(path)
	if t.Root == "" || path == "" || filepath.Clean(path) != path {
		return Image{}, ErrRestricted
	}
	cache, err := os.UserCacheDir()
	if err == nil && filepath.IsAbs(cache) && filepath.IsAbs(path) {
		base := filepath.Join(cache, "ThreadlineAttachments")
		dir := filepath.Dir(path)
		if filepath.Dir(dir) == base && strings.HasPrefix(filepath.Base(dir), "file-") {
			fi, err := os.Lstat(base)
			if at <= 0 || err != nil || !fi.IsDir() || !platform.Private(base, fi) {
				return Image{}, ErrRestricted
			}
			return (&Tools{Root: base}).readImage(filepath.ToSlash(filepath.Join(filepath.Base(dir), filepath.Base(path))), at, false, part)
		}
	}
	return t.ImagePart(filepath.ToSlash(path), part)
}
