package tools

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"strings"
)

// SelectedImage only runs for an explicit operator attachment. Decode and
// encode pixels again so EXIF, comments and appended data never leave here.
func SelectedImage(ctx Context, path string) ([]byte, string, error) {
	const maxSize = 4 << 20
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg":
	default:
		return nil, "", errors.New("select a PNG or JPEG, or describe the screen in text")
	}
	raw, err := sourceBytes(ctx, path, maxSize)
	if err != nil {
		return nil, "", errors.New("select a permitted project image up to 4 MiB")
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (kind != "png" && kind != "jpeg") || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 12_000_000 {
		return nil, "", errors.New("invalid image or over 12 megapixels or 8192 pixels per side")
	}
	pixels, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", errors.New("image could not be decoded")
	}
	var b bytes.Buffer
	if kind == "png" {
		err = png.Encode(&b, pixels)
	} else {
		err = jpeg.Encode(&b, pixels, &jpeg.Options{Quality: 90})
	}
	if err != nil || b.Len() > maxSize {
		return nil, "", errors.New("crop the screenshot or describe it in text")
	}
	return b.Bytes(), "image/" + kind, ctx.Context().Err()
}
