package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoReport(t *testing.T) {
	for _, tc := range []struct {
		cmd, out, want, scope string
		exit                  int
	}{
		{"go test -run Foo .", "ok x/y 0s [no tests to run]", "no_tests", "focused", 0},
		{"go test ./...", "? x/y [no test files]", "no_tests", "packages", 0},
		{"go test ./...", "ok x/y 0s", "passed", "packages", 0},
		{"go test -run=Foo .", "ok x/y 0s", "passed", "focused", 0},
		{"go test -v", "--- SKIP: TestSlow (0s)\nok x/y 0s", "skipped", "packages", 0},
		{"go test .", "FAIL x/y [build failed]", "build_failed", "packages", 1},
		{"something else", "--- FAIL: TestGhost", "command_passed", "unknown", 0},
	} {
		r := summarizeTests(tc.cmd, shellResult{exitCode: tc.exit, success: tc.exit == 0, stdout: tc.out})
		if r.Outcome != tc.want || r.Scope != tc.scope {
			t.Errorf("%q -> %+v", tc.cmd, r)
		}
	}
	for _, out := range []string{
		"--- FAIL: TestFoo (0.00s)\n    --- FAIL: TestFoo/bar (0.00s)\n        x_test.go:11: bad\nFAIL x/y 0.01s\n",
		`{"Action":"output","Package":"x/y","Test":"TestFoo/bar","Output":"   x_test.go:11: bad\n"}
{"Action":"fail","Package":"x/y","Test":"TestFoo/bar"}
{"Action":"fail","Package":"x/y"}`,
	} {
		r := summarizeTests("go test ./...", shellResult{exitCode: 1, stdout: out})
		if len(r.Failed) == 0 {
			t.Fatal("missing failures")
		}
		last := r.Failed[len(r.Failed)-1]
		if last.ID != "TestFoo/bar" || last.Package != "x/y" || last.File != "x_test.go" || last.Line != 11 || strings.Join(last.Rerun, " ") != "go test -count=1 -run ^TestFoo$/^bar$ x/y" {
			t.Fatalf("%+v", r)
		}
	}
	for want, res := range map[string]shellResult{"cancelled": {cancelled: true}, "timed_out": {timedOut: true}, "could_not_start": {exitCode: -1}} {
		if got := summarizeTests("go test", res); got.Outcome != want {
			t.Fatal(got)
		}
	}
}
func TestRetainedFailure(t *testing.T) {
	ctx := testCtx(t.TempDir())
	ctx.Outputs = &OutputStore{}
	cmd := `echo once >> count; echo first; for i in {1..24000}; do echo 'ordinary long line'; done; echo 'password=never-print-this'; echo 'important failure'; for i in {1..2000}; do echo 'ordinary long line'; done; echo last; exit 7`
	res := Run(ctx, "shell_command", args(t, map[string]any{"command": cmd}))
	var e struct {
		ID     string `json:"output_id"`
		Gap    bool   `json:"capture_gap"`
		Stdout string
	}
	if !res.Failed || json.Unmarshal([]byte(res.LLMResult), &e) != nil || !e.Gap || e.ID == "" || !strings.HasPrefix(e.Stdout, "first") || !strings.HasSuffix(e.Stdout, "last\n") || strings.Contains(e.Stdout, "important failure") {
		t.Fatalf("unexpected preview %d %s", len(e.Stdout), e.ID)
	}
	req := args(t, map[string]any{"id": e.ID, "search": "important failure", "limit": 17})
	page := RunReadOnly(ctx, "read_tool_output", req)
	if page.Failed || !strings.Contains(page.LLMResult, "important failure") {
		t.Fatal(page)
	}
	data, _ := ctx.Outputs.get(e.ID)
	if strings.Contains(data.out, "never-print-this") || len(data.out) > streamLimit+100 {
		t.Fatal("retained raw or oversized data")
	}
	if b, _ := os.ReadFile(filepath.Join(ctx.RootDir, "count")); string(b) != "once\n" {
		t.Fatal("repeated execution")
	}
	if !Run(ctx, "read_tool_output", json.RawMessage(`{"path":"/etc/passwd"}`)).Failed {
		t.Fatal("accepted path")
	}
	other := ctx
	other.Outputs = &OutputStore{}
	if !Run(other, "read_tool_output", req).Failed {
		t.Fatal("cross-session access")
	}
	for range 20 {
		ctx.Outputs.put(strings.Repeat("x", streamLimit), "", false)
	}
	if !Run(ctx, "read_tool_output", req).Failed || ctx.Outputs.size > outputBudget {
		t.Fatal("eviction failed")
	}
	id := ctx.Outputs.put("x", "", false)
	ctx.Outputs.Clear()
	if _, ok := ctx.Outputs.get(id); ok {
		t.Fatal("output survived reset")
	}
}
func TestFormatIsReadOnly(t *testing.T) {
	ctx, root := guardCtx(t)
	for f, s := range map[string]string{"dirty.go": "package p\nvar x=1", "clean.go": "package p\n", "bad.go": "package x {"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(paths ...string) (bool, string) {
		r := RunReadOnly(ctx, "check_format", args(t, map[string]any{"paths": paths}))
		return r.Failed, r.LLMResult
	}
	if failed, out := run("dirty.go", "clean.go", "bad.go"); !failed || !strings.Contains(out, `"needs_format":["dirty.go"]`) || !strings.Contains(out, `"syntax_errors":{"bad.go"`) {
		t.Fatal(out)
	}
	if failed, _ := run("clean.go"); failed {
		t.Fatal("clean rejected")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "dirty.go")); string(b) != "package p\nvar x=1" {
		t.Fatal("changed file")
	}
	for _, s := range []string{"../outside.go", ".env", "file.txt"} {
		if failed, _ := run(s); !failed {
			t.Fatalf("accepted %q", s)
		}
	}
}
func TestOwnedWait(t *testing.T) {
	m := &BackgroundProcesses{}
	defer m.Close()
	s, err := m.start(context.Background(), backgroundArgs{Command: "echo listening; sleep 10", Directory: t.TempDir()})
	if err != nil {
		t.Skip(err)
	}
	a := backgroundArgs{ID: s.ID, Timeout: 2, Signal: "listening"}
	if r, err := m.wait(context.Background(), a); err != nil || r.Wait != "ready" {
		t.Fatal(r, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r, _ := m.wait(ctx, a); r.Wait != "cancelled" {
		t.Fatal(r)
	}
	a.Timeout = 1
	a.Signal = "absent"
	if r, _ := m.wait(context.Background(), a); r.Wait != "timed_out" || r.State != "running" {
		t.Fatal(r)
	}
	if _, err := m.wait(ctx, backgroundArgs{ID: "1"}); err == nil {
		t.Fatal("accepted host PID")
	}
	a.Action = "stop"
	m.inspect(a)
	if r, _ := m.wait(context.Background(), a); r.Wait != "exited" || r.ExitCode == nil {
		t.Fatal(r)
	}
}
