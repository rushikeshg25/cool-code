package tools

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
)

// BrowserPreview is for local display only. Never put the image in a tool
// result, session file or provider request.
type BrowserPreview struct {
	Image              image.Image
	Location, Snapshot string
	Pointer            image.Point
	Positioned         bool
}

func (b *Browser) Active() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.started
}

func (b *Browser) Preview(ctx context.Context) (BrowserPreview, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.started {
		return BrowserPreview{}, errors.New("navigate to a page first")
	}
	frame := BrowserPreview{Location: b.location, Snapshot: b.latest, Pointer: b.pointer, Positioned: b.positioned}
	path := filepath.Join(b.directory, "viewport.png")
	_ = os.Remove(path)
	defer os.Remove(path)
	if _, err := b.command(ctx, "screenshot", "--filename="+path); err != nil {
		if ctx.Err() != nil {
			err = errors.Join(err, b.closeLocked())
		}
		return frame, err
	}
	file, err := os.Open(path)
	if err != nil {
		return frame, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 8<<20))
	if err != nil {
		return frame, err
	}
	size, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width > 4096 || size.Height > 4096 || size.Width*size.Height > 4<<20 {
		return frame, errors.New("invalid or oversized browser preview")
	}
	frame.Image, err = png.Decode(bytes.NewReader(data))
	return frame, err
}
