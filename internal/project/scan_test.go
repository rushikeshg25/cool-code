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
