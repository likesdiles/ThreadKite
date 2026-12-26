package workspace

import (
	"bytes"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Thumbnail never changes the original returned by the full-screen viewer.
// Decode one frame at most. Refuse oversized pixel buffers before allocation.
func (im Image) Thumbnail() (Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(im.Data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return Image{}, ErrImageType
	}
	if cfg.Width > 24_000_000/cfg.Height {
		return Image{}, ErrImageSize
	}
	const edge = 840
	long := max(cfg.Width, cfg.Height)
	if len(im.Data) <= 160<<10 && long <= 1536 {
		return im, nil
	}
	if preview, ok := nativeThumbnail(im.Data, min(long, edge)); ok {
		return preview, nil
	}
	return im.portableThumbnail(long, edge)
}

func (im Image) portableThumbnail(long, edge int) (Image, error) {
	src, _, err := image.Decode(bytes.NewReader(im.Data))
	if err != nil {
		return Image{}, ErrImageType
	}
	r := src.Bounds()
	den := max(edge, long)
	w, h := max(1, r.Dx()*edge/den), max(1, r.Dy()*edge/den)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, r, draw.Src, nil)
	var out bytes.Buffer
	mime := "image/jpeg"
	if !dst.Opaque() {
		mime = "image/png"
		err = png.Encode(&out, dst)
	} else {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85})
	}
	if err != nil {
		return Image{}, ErrImageType
	}
	return Image{MIME: mime, Data: out.Bytes()}, nil
}
