package voice

import (
	"golang.org/x/sys/windows"
	"path/filepath"
)

func library() string { return "transcribe.dll" }
func openNative(dir string) (uintptr, error) {
	lib, err := windows.LoadLibraryEx(filepath.Join(dir, library()), 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	return uintptr(lib), err
}
