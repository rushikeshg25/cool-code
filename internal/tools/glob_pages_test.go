package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGlobPages(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"c.txt", "a.txt", "b.txt", ".env"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := testCtx(root)
	r := globTool.Execute(ctx, args(t, map[string]any{"pattern": "*", "limit": 2}))
	if r.Failed || !strings.Contains(r.LLMResult, "offset=2") || strings.Contains(r.LLMResult, "c.txt") || strings.Contains(r.LLMResult, ".env") {
		t.Fatal(r)
	}
	r = globTool.Execute(ctx, args(t, map[string]any{"pattern": "*", "limit": 2, "offset": 2}))
	if r.Failed || strings.TrimSpace(r.LLMResult) != filepath.Join(root, "c.txt") {
		t.Fatal(r)
	}
	for _, offset := range []int{3, int(^uint(0) >> 1)} {
		r = globTool.Execute(ctx, args(t, map[string]any{"pattern": "*", "offset": offset}))
		if r.Failed || r.LLMResult != "" {
			t.Fatal("out of range offset failed")
		}
	}
	for _, params := range []map[string]any{{"pattern": "*", "offset": -1}, {"pattern": "*", "limit": 0}, {"pattern": "*", "limit": 501}} {
		if !globTool.Execute(ctx, args(t, params)).Failed {
			t.Fatal("invalid pagination accepted")
		}
	}
}

func TestGlobsStayWithinProject(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	for _, path := range []string{filepath.Join(root, "ok.txt"), filepath.Join(outside, "external.txt")} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{"linked": outside, "link.txt": filepath.Join(outside, "external.txt")} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, pattern := range []string{"**/*.txt", "linked/*.txt", "link.txt"} {
		r := globTool.Execute(testCtx(root), args(t, map[string]any{"pattern": pattern}))
		want := ""
		if pattern == "**/*.txt" {
			want = filepath.Join(root, "ok.txt")
		}
		if r.Failed || r.LLMResult != want {
			t.Errorf("glob %q: %+v", pattern, r)
		}
		if got := strings.Join(globFiles(root, pattern), "\n"); got != want {
			t.Errorf("globFiles %q: %q", pattern, got)
		}
	}
	if got := ProjectFiles(root); len(got) != 1 || got[0] != "ok.txt" {
		t.Errorf("completion: %v", got)
	}
}

func BenchmarkProjectFilesIgnoredTree(b *testing.B) {
	root := b.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), nil, 0600); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 64; i++ {
		dir := filepath.Join(root, "src", "node_modules", "pkg"+itoa(i))
		if err := os.MkdirAll(dir, 0700); err != nil {
			b.Fatal(err)
		}
		for j := 0; j < 8; j++ {
			if err := os.WriteFile(filepath.Join(dir, itoa(j)+".js"), nil, 0600); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if got := ProjectFiles(root); len(got) != 1 || got[0] != "main.go" {
			b.Fatal(got)
		}
	}
}

func TestGlobAndCompletionExclusions(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"src/node_modules/pkg/a.go", "src/.hidden/a.go", "build/a.go", "src/main.go"} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got := ProjectFiles(root); len(got) != 1 || got[0] != "src/main.go" {
		t.Fatalf("completion: %v", got)
	}
	for pattern, want := range map[string]string{
		"**/*.go":                   filepath.Join(root, "build/a.go") + "\n" + filepath.Join(root, "src/main.go"),
		"src/node_modules/pkg/a.go": "",
		"src/.hidden/*.go":          "",
	} {
		r := globTool.Execute(testCtx(root), args(t, map[string]any{"pattern": pattern}))
		if r.Failed || r.LLMResult != want {
			t.Errorf("glob %q: %+v", pattern, r)
		}
	}
}

func TestGlobFiltersAliasTargets(t *testing.T) {
	ctx, root := guardCtx(t)
	if err := os.Mkdir(filepath.Join(root, "real"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ignored.txt", "blocked.txt", "ok.txt"} {
		if err := os.WriteFile(filepath.Join(root, "real", name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("real", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("real", "blocked.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	ctx.GitIgnore = func(rel string) bool { return filepath.ToSlash(rel) == "real/ignored.txt" }
	ctx.Config.Guardrails.BlockReadPatterns = append(ctx.Config.Guardrails.BlockReadPatterns, "real/blocked.txt")
	for pattern, want := range map[string]string{"alias/*.txt": filepath.Join(root, "alias", "ok.txt"), "link.txt": "", "alias/ignored.txt": ""} {
		r := globTool.Execute(ctx, args(t, map[string]any{"pattern": pattern}))
		if r.Failed || r.LLMResult != want {
			t.Errorf("glob %q: %+v", pattern, r)
		}
	}
}
