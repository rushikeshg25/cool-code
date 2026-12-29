package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGrepControls(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("A[B]\naXb\na[b]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := testCtx(root)
	r := grepTool.Execute(ctx, args(t, map[string]any{"pattern": "a[b]", "literal": true, "ignoreCase": true, "limit": 1}))
	if r.Failed || !strings.Contains(r.LLMResult, "A[B]") || !strings.Contains(r.LLMResult, "Results truncated") {
		t.Fatal(r)
	}
	r = grepTool.Execute(ctx, args(t, map[string]any{"pattern": "a[b]", "literal": true}))
	if r.Failed || !strings.Contains(r.LLMResult, ":3: a[b]") || strings.Contains(r.LLMResult, "A[B]") {
		t.Fatal(r)
	}
	for _, limit := range []int{0, 201} {
		if !grepTool.Execute(ctx, args(t, map[string]any{"pattern": "a", "limit": limit})).Failed {
			t.Fatal("invalid limit accepted")
		}
	}
	c, cancel := context.WithCancel(context.Background())
	cancel()
	ctx.Ctx = c
	if !grepTool.Execute(ctx, args(t, map[string]any{"pattern": "a"})).Failed {
		t.Fatal("cancelled search succeeded")
	}
}
func TestGrepBoundsLongLine(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("界", 10000)), 0600); err != nil {
		t.Fatal(err)
	}
	r := grepTool.Execute(testCtx(root), args(t, map[string]any{"pattern": "界"}))
	if r.Failed || len(r.LLMResult) > 1500 || !strings.Contains(r.LLMResult, "line truncated") {
		t.Fatal("unbounded output")
	}
}

func TestGrepLineBoundaries(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lines.txt")
	for _, tc := range []struct{ body, pattern, want string }{
		{"", "^$", "No matches found."},
		{"one\n", "^$", "No matches found."},
		{"first\r\n\r\nlast\r\n", "^$", path + ":2: "},
		{"one\r\nlast\r\n", "^last$", path + ":2: last"},
		{"one\nlast", "^last$", path + ":2: last"},
	} {
		if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		r := grepTool.Execute(testCtx(root), args(t, map[string]any{"pattern": tc.pattern}))
		if r.Failed || r.LLMResult != tc.want {
			t.Errorf("grep %q in %q: got %q, want %q", tc.pattern, tc.body, r.LLMResult, tc.want)
		}
	}
}

func BenchmarkGrepDenseLines(b *testing.B) {
	root := b.TempDir()
	data := []byte(strings.Repeat("hit\n", 1<<20))
	if err := os.WriteFile(filepath.Join(root, "dense.txt"), data, 0600); err != nil {
		b.Fatal(err)
	}
	ctx := testCtx(root)
	raw := []byte(`{"pattern":"hit","limit":1}`)
	b.ReportAllocs()
	for b.Loop() {
		r := grepTool.Execute(ctx, raw)
		if r.Failed || !strings.Contains(r.LLMResult, "Results truncated") {
			b.Fatal(r)
		}
	}
}

func TestGrepDirectoryAlias(t *testing.T) {
	ctx, root := guardCtx(t)
	dir, alias := filepath.Join(root, "src"), filepath.Join(root, "alias")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"visible.txt", "ignored.txt", "blocked.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("match"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx.GitIgnore = func(rel string) bool { return filepath.ToSlash(rel) == "src/ignored.txt" }
	ctx.Config.Guardrails.BlockReadPatterns = append(ctx.Config.Guardrails.BlockReadPatterns, "alias/blocked.txt")
	r := grepTool.Execute(ctx, args(t, map[string]any{"pattern": "match", "path": alias}))
	if r.Failed || r.LLMResult != filepath.Join(alias, "visible.txt")+":1: match" {
		t.Fatal(r)
	}
}

func BenchmarkGrepLimitedWalk(b *testing.B) {
	root := b.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hit\nhit\n"), 0600); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 128; i++ {
		dir := filepath.Join(root, "z"+itoa(i))
		if err := os.Mkdir(dir, 0700); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "extra.txt"), nil, 0600); err != nil {
			b.Fatal(err)
		}
	}
	ctx := testCtx(root)
	raw := []byte(`{"pattern":"hit","limit":1}`)
	b.ReportAllocs()
	for b.Loop() {
		r := grepTool.Execute(ctx, raw)
		if r.Failed || !strings.Contains(r.LLMResult, "Results truncated") {
			b.Fatal(r)
		}
	}
}
