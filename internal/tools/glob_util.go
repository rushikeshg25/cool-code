package tools

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

var defaultIgnores = []string{
	"**/node_modules/**", "**/.git/**", "**/dist/**", "**/build/**",
}

// globFS skips excluded subtrees before doublestar reads their entries.
// Literal patterns can bypass ReadDir, so callers still filter final matches.
type globFS struct {
	fs.FS
	ignores []string
}

func (g globFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if hasDotComponent(name) || matchesAny(name, g.ignores) {
		return nil, nil
	}
	return fs.ReadDir(g.FS, name)
}

func (g globFS) Stat(name string) (fs.FileInfo, error) {
	return fs.Stat(g.FS, name)
}

// globFiles returns absolute file paths (no directories) under rootDir matching
// the include pattern, skipping dotfiles and any of the ignore globs.
func globFiles(rootDir, include string, extraIgnore ...string) []string {
	if include == "" {
		include = "**/*"
	}
	ignores := append([]string{}, defaultIgnores...)
	ignores = append(ignores, extraIgnore...)

	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil
	}
	defer root.Close()
	fsys := globFS{root.FS(), defaultIgnores}
	matches, err := doublestar.Glob(fsys, include, doublestar.WithNoFollow(), doublestar.WithNoHidden())
	if err != nil {
		return nil
	}
	var out []string
	for _, rel := range matches {
		if hasDotComponent(rel) {
			continue
		}
		if matchesAny(rel, ignores) {
			continue
		}
		info, err := root.Stat(filepath.FromSlash(rel))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, filepath.Join(rootDir, rel))
	}
	return out
}

// ProjectFiles returns project-relative (slash-separated) file paths under
// rootDir, skipping dotfiles and the standard ignore directories. Used for
// @-mention file completion in the TUI.
func ProjectFiles(rootDir string) []string {
	abs := globFiles(rootDir, "**/*")
	out := make([]string, 0, len(abs))
	for _, p := range abs {
		if rel, err := filepath.Rel(rootDir, p); err == nil {
			out = append(out, filepath.ToSlash(rel))
		}
	}
	return out
}

// ProjectFilesAbs is like ProjectFiles but returns absolute paths. Used for
// @-mention completion of files in additional (/add-dir) directories, where a
// project-relative path would be ambiguous.
func ProjectFilesAbs(rootDir string) []string {
	return globFiles(rootDir, "**/*")
}

func hasDotComponent(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.HasPrefix(part, ".") && part != "." && part != ".." {
			return true
		}
	}
	return false
}

func matchesAny(rel string, patterns []string) bool {
	rel = filepath.ToSlash(rel)
	for _, p := range patterns {
		if ok, _ := doublestar.Match(p, rel); ok {
			return true
		}
	}
	return false
}

// walkFiles stops on cancellation or when visit returns false.
func walkFiles(ctx context.Context, rootDir string, visit func(path string) bool) {
	_ = filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git", "dist", "build":
				return filepath.SkipDir
			}
			return nil
		}
		if !visit(path) {
			return filepath.SkipAll
		}
		return nil
	})
}
