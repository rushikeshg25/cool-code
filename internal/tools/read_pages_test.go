package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadPagesBounded(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("line\n", 3000)), 0600); err != nil {
		t.Fatal(err)
	}
	r := readFileTool.Execute(testCtx(root), args(t, map[string]any{"absolutePath": path}))
	if r.Failed || !strings.Contains(r.LLMResult, "startLine=2001") || len(r.LLMResult) > 11000 {
		t.Fatalf("read not paginated: length %d", len(r.LLMResult))
	}
	r = readFileTool.Execute(testCtx(root), args(t, map[string]any{"absolutePath": path, "startLine": 2001, "endLine": 3000}))
	if r.Failed || strings.Count(r.LLMResult, "line") != 1000 {
		t.Fatal("continuation failed")
	}
}
func TestReadStopsAtRequestedLine(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("ok\n"+strings.Repeat("x", 11*1024*1024)), 0600); err != nil {
		t.Fatal(err)
	}
	r := readFileTool.Execute(testCtx(root), args(t, map[string]any{"absolutePath": path, "startLine": 1, "endLine": 2}))
	if !r.Failed {
		t.Fatal("scanner failure returned successful partial read")
	}
}

func TestReadProjectPath(t *testing.T) {
	root := t.TempDir()
	ctx := testCtx(root)
	file := filepath.Join(root, "source.txt")
	if err := os.WriteFile(file, []byte("first\nsecond\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"source.txt", "./source.txt", file} {
		got := readFileTool.Execute(ctx, args(t, map[string]any{"path": name, "startLine": 2, "endLine": 2}))
		if got.Failed || got.LLMResult != "second" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for _, bad := range []map[string]any{
		{"path": "../source.txt"}, {"path": "sub/../source.txt"}, {"path": "source.txt", "absolutePath": file},
		{"absolutePath": "source.txt"}, {"path": filepath.Join(t.TempDir(), "source.txt")},
	} {
		if r := readFileTool.Execute(ctx, args(t, bad)); !r.Failed {
			t.Errorf("accepted %+v", bad)
		}
	}
	ctx.Config.Guardrails.BlockReadPatterns = append(ctx.Config.Guardrails.BlockReadPatterns, "source.txt")
	if r := readFileTool.Execute(ctx, args(t, map[string]any{"path": "source.txt"})); !r.Failed || !strings.Contains(r.LLMResult, "guardrails") {
		t.Error("bypassed guardrails")
	}
}

func TestReadProjectLinkCannotEscape(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "external.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "alias.txt")); err != nil {
		t.Skip(err)
	}
	if got := readFileTool.Execute(testCtx(root), args(t, map[string]any{"path": "alias.txt"})); !got.Failed || !strings.Contains(got.LLMResult, "within") {
		t.Fatal(got)
	}
}

func TestReadFileZeroPairRequestsDefaultPage(t *testing.T) {
	root := t.TempDir()
	name := filepath.Join(root, "source.txt")
	if err := os.WriteFile(name, []byte(strings.Repeat("entry\n", 2100)), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := testCtx(root)
	expected := readFileTool.Execute(ctx, args(t, map[string]any{"path": "source.txt"}))
	for _, params := range []map[string]any{
		{"path": "source.txt", "startLine": 0, "endLine": 0},
		{"absolutePath": name, "startLine": 0, "endLine": 0},
	} {
		got := readFileTool.Execute(ctx, args(t, params))
		if got.Failed || got.LLMResult != expected.LLMResult || !strings.Contains(got.LLMResult, "startLine=2001") {
			t.Fatalf("zero pair did not return the bounded default page: %s", got.Display)
		}
	}
	for _, bad := range []map[string]any{
		{"startLine": 0}, {"endLine": 0}, {"startLine": 1, "endLine": 0}, {"startLine": 0, "endLine": 1}, {"startLine": -1, "endLine": -1},
	} {
		bad["path"] = "source.txt"
		if r := readFileTool.Execute(ctx, args(t, bad)); !r.Failed {
			t.Errorf("accepted invalid range: %+v", bad)
		}
	}
}
