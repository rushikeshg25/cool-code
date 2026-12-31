package voice

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRuntimeExtractionBudget(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, path := range []string{"runtime/a", "runtime/lib/b"} {
		if err := tw.WriteHeader(&tar.Header{Name: path, Mode: 0600, Size: 4}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("data")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int64{3, 7, 8} {
		dir := t.TempDir()
		err := extractRuntime(bytes.NewReader(buf.Bytes()), dir, limit)
		if (err == nil) != (limit == 8) {
			t.Fatalf("limit %d: %v", limit, err)
		}
		for i, path := range []string{"a", "lib/b"} {
			data, err := os.ReadFile(filepath.Join(dir, path))
			if int64(i+1)*4 > limit {
				if !os.IsNotExist(err) {
					t.Fatalf("created %s past budget %d", path, limit)
				}
			} else if err != nil || string(data) != "data" {
				t.Fatal(path, err)
			}
		}
	}
	if err := extractRuntime(bytes.NewReader(buf.Bytes()[:513]), t.TempDir(), 8); err == nil {
		t.Fatal("accepted a truncated library")
	}
}

func TestSignedPCMConversion(t *testing.T) {
	pcm := []byte{0, 128, 255, 255, 0, 0, 1, 0, 255, 127}
	want := []float32{-1, -1.0 / 32768, 0, 1.0 / 32768, 32767.0 / 32768}
	if got := pcmSamples(pcm); !slices.Equal(got, want) {
		t.Fatalf("decoded %v, want %v", got, want)
	}
}
