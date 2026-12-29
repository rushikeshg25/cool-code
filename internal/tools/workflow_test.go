package tools

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectToolWorkflow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := testCtx(t.TempDir())
	write := func(name, content string) string {
		t.Helper()
		path := filepath.Join(ctx.RootDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	file := write("main.go", "package main\nfunc main(){ }\n")
	write("package.json", "{}")
	write(".coolcode/skills/example/SKILL.md", "---\nname: example\ndescription: Demo\n---\nSample instructions\n")
	run := func(name string, params map[string]any) string {
		t.Helper()
		res := Run(ctx, name, args(t, params))
		if res.Failed {
			t.Fatalf("%s: %s", name, res.LLMResult)
		}
		return res.LLMResult
	}
	if got := run("list_recent_files", map[string]any{"include": "*.go"}); !strings.Contains(got, "main.go") || strings.Contains(got, "package.json") {
		t.Fatal(got)
	}
	if got := run("use_skill", map[string]any{"name": "example"}); !strings.Contains(got, "Sample instructions") {
		t.Fatal(got)
	}
	script := map[string]any{"name": "check", "command": "go test ./..."}
	run("add_script", script)
	if !Run(ctx, "add_script", args(t, script)).Failed {
		t.Fatal("unexpected script overwrite")
	}
	if got := run("project_summary", nil); !strings.Contains(got, "check") || !strings.Contains(got, "main.go") {
		t.Fatal(got)
	}
	run("format_file", map[string]any{"absolutePath": file})
	if got, err := os.ReadFile(file); err != nil || !strings.Contains(string(got), "func main() {}") {
		t.Fatalf("format_file: %s, %v", got, err)
	}
}

func TestCommitSelectedFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	ctx, root := gitRepo(t)
	res := Run(ctx, "git_commit", args(t, map[string]any{"message": "Update app", "files": []string{filepath.Join(root, "app.go")}}))
	if res.Failed {
		t.Fatal(res.LLMResult)
	}
	files := execArgv(ctx.Context(), root, 0, "git", "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD")
	if !files.success || strings.TrimSpace(files.stdout) != "app.go" {
		t.Fatalf("committed %q", files.stdout)
	}
}

func TestSearchDistinguishesProviderFailure(t *testing.T) {
	saved := safeWebClient
	defer func() { safeWebClient = saved }()
	status := http.StatusOK
	safeWebClient = &http.Client{Transport: webTransport(func(r *http.Request) (*http.Response, error) {
		html := `<a class="result__a" href="https://example.org/docs">Example</a>`
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(html)), Request: r}, nil
	})}
	query := args(t, map[string]any{"query": "docs"})
	got := Run(Context{}, "web_search", query)
	if got.Failed || !strings.Contains(got.LLMResult, beginUntrusted) || !strings.Contains(got.LLMResult, "example.org/docs") {
		t.Fatal(got)
	}
	status = http.StatusTooManyRequests
	got = Run(Context{}, "web_search", query)
	if !got.Failed || !strings.Contains(got.Display, "429") || strings.Contains(got.LLMResult, "example.org/docs") {
		t.Fatal(got)
	}
}
