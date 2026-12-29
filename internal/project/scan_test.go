package project

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestScanFrameworks(t *testing.T) {
	root := t.TempDir()
	manifest := `{"devDependencies":{"astro":"5","react":"19"}}`
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	scan := ScanProject(root)
	if !scan.IsAstro || !slices.Equal(scan.Frameworks, []string{"Astro", "React"}) {
		t.Errorf("unexpected frameworks: %+v", scan)
	}
	for _, name := range []string{"next.config.ts", "astro.config.js", "astro.config.ts"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
		scan := ScanProject(dir)
		if scan.IsNextJS != (name == "next.config.ts") || scan.IsAstro != (name != "next.config.ts") {
			t.Errorf("%s: %+v", name, scan)
		}
	}
}

func TestScanOnlyUsesRegularProjectFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"main.go", "README.md", "tsconfig.json", "next.config.ts", "astro.config.js"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "package.json")
	if err := os.WriteFile(outside, []byte(`{"scripts":{"outside":"test"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "package.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.js"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	s := ScanProject(root)
	if !slices.Equal(s.Entrypoints, []string{"index.js"}) || s.HasReadme || s.HasTsConfig || s.IsAstro || s.IsNextJS || len(s.Scripts) != 0 {
		t.Fatalf("invalid project markers: %+v", s)
	}
}

func TestLanguageScanIgnoresItsOwnCache(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"main.go", ".coolcode.scan.json"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got := ScanProject(root).Languages; !slices.Equal(got, []string{"Go"}) {
		t.Errorf("languages after refresh: %v", got)
	}
	if err := os.WriteFile(filepath.Join(root, "data.json"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got := ScanProject(root).Languages; !slices.Equal(got, []string{"Go", "JSON"}) {
		t.Errorf("languages with real JSON: %v", got)
	}
}
