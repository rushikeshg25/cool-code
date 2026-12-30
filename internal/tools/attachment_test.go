package tools

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopImageBoundAndMetadata(t *testing.T) {
	root := t.TempDir()
	ctx := Context{RootDir: root, Ctx: t.Context()}
	var src bytes.Buffer
	if err := png.Encode(&src, image.NewRGBA(image.Rect(0, 0, 2400, 120))); err != nil {
		t.Fatal(err)
	}
	marker := []byte("extra metadata")
	if err := os.WriteFile(filepath.Join(root, "test.png"), append(src.Bytes(), marker...), 0600); err != nil {
		t.Fatal(err)
	}
	for _, resize := range []bool{true, false} {
		raw, mime, err := SelectedAttachment(ctx, "test.png", resize)
		if err != nil || mime != "image/png" || bytes.Contains(raw, marker) {
			t.Fatal("failed to sanitize attachment", err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		width := 2400
		if resize {
			width = 2000
		}
		if err != nil || cfg.Width != width || cfg.Height != width/20 {
			t.Fatal("incorrect dimensions", cfg)
		}
	}
	if _, _, err := SelectedAttachment(ctx, "../test.png", true); err == nil {
		t.Fatal("accepted external image")
	}
}
