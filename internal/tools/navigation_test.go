package tools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistoryAndReviewTargets(t *testing.T) {
	ctx, _ := gitRepo(t)
	for _, action := range []string{"log", "blame", "show"} {
		for _, path := range []string{"app.go", ".env", "../app.go"} {
			r := RunReadOnly(ctx, "git_history", args(t, map[string]any{"action": action, "filePath": path}))
			if (path == "app.go") == r.Failed || strings.Contains(r.LLMResult, "sentry.io") {
				t.Errorf("%s %s: %+v", action, path, r)
			}
		}
	}
	for ref, valid := range map[string]bool{"HEAD": true, "--help": false, "HEAD:.env": false, "absent": false} {
		r := RunReadOnly(ctx, "git_diff", args(t, map[string]any{"commit": ref}))
		if r.Failed == valid || valid && !strings.Contains(r.LLMResult, "package main") || strings.Contains(r.LLMResult, "sentry.io") {
			t.Errorf("%s %+v", ref, r)
		}
	}
	if r := RunReadOnly(ctx, "git_diff", args(t, map[string]any{"base": "HEAD"})); r.Failed || r.LLMResult != "No permitted changes." {
		t.Error(r)
	}
}
func navigationProject(t *testing.T) Context {
	ctx := testCtx(t.TempDir())
	for file, body := range map[string]string{
		"go.mod":      "module example.org/fixture\n\ngo 1.22\n",
		"a/a.go":      "package a\nfunc Same() {}\ntype Worker interface{ Do() }\ntype Job struct{}\nfunc (Job) Do() {}\n",
		"b/b.go":      "package b\nfunc Same() {}\n",
		"c/c.go":      "package c\nimport \"example.org/fixture/a\"\nfunc Run(){a.Same()}\n",
		"c/c_test.go": "package c\n",
		"b/b_test.go": "package b\n",
	} {
		name := filepath.Join(ctx.RootDir, file)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return ctx
}
func TestGoImpact(t *testing.T) {
	ctx := navigationProject(t)
	run := func() string {
		return RunReadOnly(ctx, "dependency_graph", args(t, map[string]any{"filePath": "a/a.go"})).LLMResult
	}
	if got := run(); !strings.Contains(got, "c/c.go") || !strings.Contains(got, "c/c_test.go") || strings.Contains(got, "b/b_test.go") {
		t.Fatal(got)
	}
	ctx.Config.Guardrails.BlockReadPatterns = []string{"c.go"}
	if got := run(); strings.Contains(got, "c/c.go") || !strings.Contains(got, `"partial":true`) {
		t.Fatal(got)
	}
}
func TestGoNavigationBoundaries(t *testing.T) {
	ctx := navigationProject(t)
	q := args(t, map[string]any{"filePath": "a/a.go", "action": "definition", "pattern": "Same", "line": 2, "column": 6})
	d := args(t, map[string]any{"filePath": "a/a.go"})
	if !Run(ctx, "diagnostics", d).Failed {
		t.Fatal("unapproved gopls")
	}
	ctx.Gopls = filepath.Join(t.TempDir(), "fake")
	if !Run(ctx, "diagnostics", d).Failed {
		t.Fatal("missing gopls")
	}
	if _, err := exec.LookPath("rg"); err == nil {
		if r := RunReadOnly(ctx, "find_symbol", q); !strings.Contains(r.LLMResult, "Lexical fallback") {
			t.Error(r)
		}
	}
	write := func(body string) {
		if err := os.WriteFile(ctx.Gopls, []byte("#!/bin/sh\n"+body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("echo 'a/a.go:2:6-10: error: diagnostic'; echo '../blocked.go:1:1: forbidden'")
	r := Run(ctx, "diagnostics", d)
	if r.Failed || !strings.Contains(r.LLMResult, `"severity":"error"`) || strings.Contains(r.LLMResult, "forbidden") {
		t.Fatal(r)
	}
	write("echo '// edited' >> a/a.go; echo 'a/a.go:2:6-10: stale'")
	if r := Run(ctx, "find_symbol", q); !r.Failed || !strings.Contains(r.Display, "Stale") {
		t.Fatal(r)
	}
	write("exec sleep 5")
	var cancel context.CancelFunc
	ctx.Ctx, cancel = context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if r := Run(ctx, "diagnostics", d); !r.Failed || !strings.Contains(r.LLMResult, "timed out") {
		t.Fatal(r)
	}
}
func TestRealGoNavigation(t *testing.T) {
	server := os.Getenv("COOLCODE_TEST_GOPLS")
	if server == "" {
		t.Skip("set COOLCODE_TEST_GOPLS to a trusted absolute executable")
	}
	ctx := navigationProject(t)
	ctx.Gopls = server
	for _, tc := range []struct {
		action, file, pattern, want string
		line, column                int
	}{
		{"definition", "c/c.go", "Same", "a/a.go", 3, 14},
		{"references", "a/a.go", "Same", "c/c.go", 2, 6},
		{"implementation", "a/a.go", "Worker", "a/a.go", 3, 6},
	} {
		r := Run(ctx, "find_symbol", args(t, map[string]any{"action": tc.action, "filePath": tc.file, "pattern": tc.pattern, "line": tc.line, "column": tc.column}))
		if r.Failed || !strings.Contains(r.LLMResult, tc.want) || strings.Contains(r.LLMResult, "b/b.go") {
			t.Errorf("%s: %+v", tc.action, r)
		}
	}
	if err := os.WriteFile(filepath.Join(ctx.RootDir, "b/b.go"), []byte("package b\nvar X = undefinedName\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if r := Run(ctx, "diagnostics", args(t, map[string]any{"filePath": "b/b.go"})); r.Failed || !strings.Contains(r.LLMResult, "undefinedName") || !strings.Contains(r.LLMResult, `"severity":"error"`) {
		t.Fatal(r)
	}
}

func TestGoReferencesPositionFallback(t *testing.T) {
	ctx := navigationProject(t)
	ctx.Gopls = filepath.Join(t.TempDir(), "gopls")
	query := args(t, map[string]any{"filePath": "a/a.go", "action": "references", "pattern": "Same", "line": 2, "column": 6})
	for _, tc := range []struct {
		message      string
		wantFallback bool
	}{
		{"flag provided but not defined: -pos", true},
		{"workspace load failed", false},
	} {
		// Accept the positional form only after a specific unsupported flag error.
		script := `#!/bin/sh
if [ "$2" = "-pos" ]; then
    echo "` + tc.message + `" >&2
    exit 2
fi
[ "$#" = 2 ] && [ "$1" = references ] || exit 1
case "$2" in *a/a.go:2:6) echo "c/c.go:3:14-18" ;; *) exit 1 ;; esac
`
		if err := os.WriteFile(ctx.Gopls, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		result := Run(ctx, "find_symbol", query)
		if result.Failed == tc.wantFallback || strings.Contains(result.LLMResult, "c/c.go") != tc.wantFallback {
			t.Errorf("%q: %+v", tc.message, result)
		}
	}
}
