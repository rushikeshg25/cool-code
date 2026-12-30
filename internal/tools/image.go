package tools

import (
	"bytes"
	"errors"
	"fmt"
	"golang.org/x/image/draw"
	"image"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"strings"
)

// SelectedImage only runs for an explicit operator attachment. Decode and
// encode pixels again so EXIF, comments and appended data never leave here.
func SelectedImage(ctx Context, path string) ([]byte, string, error) {
	return selectedImage(ctx, path, 4<<20, false)
}

// SelectedAttachment keeps desktop uploads separate from the smaller CLI limit.
func SelectedAttachment(ctx Context, path string, resize bool) ([]byte, string, error) {
	return selectedImage(ctx, path, 10<<20, resize)
}
func selectedImage(ctx Context, path string, maxSize int64, resize bool) ([]byte, string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg":
	default:
		return nil, "", errors.New("select a PNG or JPEG, or describe the screen in text")
	}
	raw, err := sourceBytes(ctx, path, maxSize)
	if err != nil {
		return nil, "", fmt.Errorf("select a permitted project image up to %d MiB", maxSize>>20)
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (kind != "png" && kind != "jpeg") || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 12_000_000 {
		return nil, "", errors.New("invalid image or over 12 megapixels or 8192 pixels per side")
	}
	pixels, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", errors.New("image could not be decoded")
	}
	if longest := max(cfg.Width, cfg.Height); resize && longest > 2000 {
		bounds := image.Rect(0, 0, max(1, cfg.Width*2000/longest), max(1, cfg.Height*2000/longest))
		dst := image.NewRGBA(bounds)
		draw.ApproxBiLinear.Scale(dst, bounds, pixels, pixels.Bounds(), draw.Src, nil)
		pixels = dst
	}
	var b bytes.Buffer
	if kind == "png" {
		err = png.Encode(&b, pixels)
	} else {
		err = jpeg.Encode(&b, pixels, &jpeg.Options{Quality: 90})
	}
	if err != nil || int64(b.Len()) > maxSize {
		return nil, "", errors.New("crop the screenshot or describe it in text")
	}
	return b.Bytes(), "image/" + kind, ctx.Context().Err()
}
