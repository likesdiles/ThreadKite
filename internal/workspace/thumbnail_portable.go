//go:build !darwin || !cgo

package workspace

func nativeThumbnail([]byte, int) (Image, bool) { return Image{}, false }
