//go:build !windows

package voice

import (
	"github.com/ebitengine/purego"
	"path/filepath"
	"runtime"
)

func library() string {
	if runtime.GOOS == "darwin" {
		return "libtranscribe.dylib"
	}
	return "libtranscribe.so"
}
func openNative(dir string) (uintptr, error) {
	return purego.Dlopen(filepath.Join(dir, library()), purego.RTLD_NOW|purego.RTLD_LOCAL)
}
