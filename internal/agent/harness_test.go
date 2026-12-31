package agent

import (
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestEditEvidenceAndQueue(t *testing.T) {
	for _, tool := range []string{"format_file", "rename_file", "replace_in_files", "add_script", "new_module", "lint_fix", "generate_readme_section", "shell_command"} {
		v := turnChecks{edited: true, tested: true, lastTest: "pass", failed: map[string]bool{"failed": true}}
		v.record(llm.ToolCall{Name: tool}, types.ToolResult{}, false)
		if v.tested || !v.edited || v.lastTest != "" || !v.failed["failed"] {
			t.Errorf("%s: %+v", tool, v)
		}
	}
	p, _ := editingFixture(t)
	p.Checks("verify true")
	v := turnChecks{edited: true, tested: true, lastTest: "pass"}
	c := toolCall("format", "check_format", map[string]any{"paths": []string{"file.go"}, "finishSummary": "Done."})
	check := func() string { return p.finishSummary(v, []llm.ToolCall{c}, []*types.ToolResult{{}}, []bool{true}) }
	v.record(c, types.ToolResult{Failed: true}, false)
	if got, _ := p.checkedAnswer(context.Background(), v, "Claim", nil); !strings.Contains(got, "Formatting incomplete") || strings.Contains(got, "Claim") || check() != "" {
		t.Fatal(got)
	}
	v.record(c, types.ToolResult{}, false)
	if check() == "" {
		t.Fatal("clean check lost tests")
	}
	p.EnqueueMessage("please also check the CLI")
	if check() != "" {
		t.Fatal("premature completion with a pending message")
	}
}
func TestAliasAndDiscovery(t *testing.T) {
	f := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("lookup", "tool_search", map[string]any{"query": "history"})}}}}
	p := newTestProcessor(t, t.TempDir(), f)
	all := p.ToolMenu("all")
	small := p.ToolMenu("compact")
	t.Log(strings.SplitN(all, "\n", 2)[0], strings.SplitN(small, "\n", 2)[0])
	if strings.Contains(all, "open_file_at") || strings.Contains(small, "git_history") || !strings.Contains(small, "tool_search") {
		t.Fatal(small)
	}
	reporter := &captureReporter{}
	if _, err := p.ProcessQuery(context.Background(), "lookup", reporter); err != nil {
		t.Fatal(err)
	}
	if len(reporter.tools) != 1 || reporter.tools[0] != "tool_search" {
		t.Fatalf("reported discovery as %v", reporter.tools)
	}
	if !strings.Contains(p.ToolMenu(""), "git_history") {
		t.Fatal("missing discovered tool")
	}
	p.Permissions([]string{"deny", "git_history"})
	if strings.Contains(p.ToolMenu(""), "git_history") {
		t.Fatal("kept revoked tool")
	}
	p.Permissions([]string{"ask", "read_file"})
	p.Permissions([]string{"deny", "open_file_at"})
	for _, name := range []string{"read_file", "open_file_at"} {
		if declined, _ := p.gate(toolCall("read", name, map[string]any{})); !declined || p.Rule(name) != "deny" {
			t.Fatal("weaker alias")
		}
	}
	if strings.Contains(p.ToolMenu(""), "read_file") {
		t.Fatal("advertised a denied alias")
	}
	p.ResetSessionControls()
	if p.discovered != nil || p.Rule("open_file_at") != "" {
		t.Fatal("session controls survived reset")
	}
}
func TestReviewIsReadOnly(t *testing.T) {
	root := t.TempDir()
	for _, argv := range [][]string{{"init", "-q"}, {"add", "file.go"}} {
		if err := os.WriteFile(filepath.Join(root, "file.go"), []byte("package test\n"), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("git", argv...)
		cmd.Dir = root
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	f := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("shell", "shell_command", map[string]any{"command": "touch unsafe"})}}, {Role: llm.RoleAssistant, Text: "file.go:1 verified"}}}
	p := newTestProcessor(t, root, f)
	if got, err := p.Review(context.Background(), "staged", nil); err != nil || !strings.Contains(got, "file.go:1") || f.calls != 2 {
		t.Fatal(got, err)
	}
	if _, err := os.Stat(filepath.Join(root, "unsafe")); !os.IsNotExist(err) {
		t.Fatal("review executed command")
	}
	for _, d := range f.lastReq.Tools {
		if !tools.IsReadOnly(d.Name) {
			t.Fatal(d.Name)
		}
	}
	if got, err := p.Review(context.Background(), "", nil); err != nil || got != "No permitted changes." || f.calls != 2 {
		t.Fatal(got, err)
	}
	p.Permissions([]string{"deny", "git_diff"})
	if _, err := p.Review(context.Background(), "staged", nil); err == nil {
		t.Fatal("ignored revocation")
	}
}

type imageProvider struct{ fakeProvider }

func (*imageProvider) Name() string  { return "openai" }
func (*imageProvider) Model() string { return "gpt-4o" }
func TestImageIsEphemeral(t *testing.T) {
	f := &imageProvider{}
	p := newTestProcessor(t, t.TempDir(), f)
	path := filepath.Join(p.rootDir, "fixture.png")
	fd, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(fd, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	_, _ = fd.WriteString("metadata")
	_ = fd.Close()
	if _, err := p.ProcessImage(context.Background(), path, "describe", nil); err != nil {
		t.Fatal(err)
	}
	im := f.lastReq.Messages[len(f.lastReq.Messages)-1].Image
	if im == nil || im.Data == "" {
		t.Fatal("attachment missing")
	}
	saved, _, _, _ := p.Snapshot()
	for _, m := range saved {
		if m.Image != nil {
			t.Fatal("persisted image")
		}
	}
	b, _ := json.Marshal(f.lastReq)
	if strings.Contains(string(b), im.Data) || strings.Contains(string(b), path) {
		t.Fatal("trace contains image or path")
	}
	if _, err := p.ProcessQuery(context.Background(), "follow-up", nil); err != nil {
		t.Fatal(err)
	}
	for _, m := range f.lastReq.Messages {
		if m.Image != nil {
			t.Fatal("replayed attachment")
		}
	}
	p.Permissions([]string{"deny", "view_image"})
	if _, err := p.ProcessImage(context.Background(), path, "describe", nil); err == nil || f.calls != 2 {
		t.Fatal("image sent despite denial")
	}
	p.provider = &fakeProvider{}
	if _, err := p.ProcessImage(context.Background(), path, "describe", nil); err == nil || !strings.Contains(err.Error(), "Nothing sent") {
		t.Fatal("unsupported provider")
	}
}

func TestGoplsRevocation(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), &fakeProvider{})
	create := func(dir string) string {
		path := filepath.Join(dir, "server")
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	p.Checks("gopls " + create(p.rootDir))
	if p.trustedGopls() != "" {
		t.Fatal("approved project code")
	}
	exe := create(t.TempDir())
	p.Checks("gopls " + exe)
	if p.trustedGopls() != exe {
		t.Fatal("explicit trust missing")
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho changed\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if p.trustedGopls() != "" {
		t.Fatal("changed executable retained approval")
	}
	p.Checks("gopls " + exe)
	p.Permissions([]string{"ask", "shell_command"})
	if p.trustedGopls() != "" {
		t.Fatal("retained after permission change")
	}
	p.Permissions([]string{"reset", "shell_command"})
	p.Checks("gopls " + exe)
	p.Permissions([]string{"deny", "diagnostics"})
	if p.trustedGopls() != "" {
		t.Fatal("ignored denial")
	}
}

func TestDiscoveryOnlyAppendsPermittedTools(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), nil)
	p.ToolMenu("compact")
	p.Permissions([]string{"deny", "git_commit"})
	menu := func() []string {
		var names []string
		for _, d := range p.availableTools() {
			names = append(names, d.Name)
		}
		return names
	}
	original := menu()
	p.discover(json.RawMessage(`{"query":"git_history, new_file, git_commit"}`))
	first := append(original, "git_history", "new_file")
	if !slices.Equal(menu(), first) {
		t.Fatalf("discovery changed prefix or included denied tool: %v", menu())
	}
	p.discover(json.RawMessage(`{"query":"new_file, validate_patch, git_history"}`))
	if !slices.Equal(menu(), append(first, "validate_patch")) {
		t.Fatalf("rediscovery shuffled tools: %v", menu())
	}
	p.Permissions([]string{"deny", "new_file"})
	if slices.Contains(menu(), "new_file") {
		t.Fatal("revoked tool still advertised")
	}
	p.ToolMenu("compact")
	if !slices.Equal(menu(), original) {
		t.Fatal("reset did not remove discovered tools")
	}
	p.discover(json.RawMessage(`{"query":"file, web_search"}`))
	if !slices.Contains(menu(), "web_search") || len(menu()) > len(original)+6 {
		t.Fatal("broad first term consumed the entire discovery budget")
	}
}
