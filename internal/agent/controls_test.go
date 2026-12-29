package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestBatchChecksAndRestore(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "sample.go")
	if err := os.WriteFile(file, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	f := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
		toolCall("e1", "edit_file", map[string]any{"filePath": file, "oldString": "a", "newString": "b"}),
		toolCall("e2", "edit_file", map[string]any{"filePath": file, "oldString": "b", "newString": "c"}),
	}}}}
	p := newTestProcessor(t, root, f, types.ModeAgent)
	p.Checks("test echo checked >> count; exit 7")
	if _, err := p.ProcessQuery(context.Background(), "edit", nil); err != nil {
		t.Fatal(err)
	}
	count, _ := os.ReadFile(filepath.Join(root, "count"))
	if string(count) != "checked\n" {
		t.Fatalf("expected one check per batch: %q", count)
	}
	msgs := f.lastReq.Messages
	if !strings.Contains(msgs[len(msgs)-1].Text, `"exit_code":7`) || !msgs[len(msgs)-1].Failed {
		t.Fatal("failed check hidden from model")
	}
	if !strings.Contains(p.EditCheckpoint(""), "+ c") {
		t.Fatal("preview missing")
	}
	if err := os.WriteFile(file, []byte("z"), 0600); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.EditCheckpoint("restore"), "refused") {
		t.Fatal("overwrote later edits")
	}
	if err := os.WriteFile(file, []byte("c"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Log(p.EditCheckpoint("restore"))
	if got, _ := os.ReadFile(file); string(got) != "a" {
		t.Fatal("original bytes were not restored")
	}
	p.SetMode(types.ModePlan)
	if p.checks.test != "" || !strings.Contains(p.Checks("test touch marker"), "Agent mode") {
		t.Fatal("retained automatic execution")
	}
}

func TestSessionRules(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), nil, types.ModeAgent)
	p.Permissions([]string{"deny", "shell_command"})
	p.SetYOLO(true)
	call := toolCall("a", "shell_command", map[string]any{"command": "echo hello"})
	if declined, _ := p.gate(call); !declined {
		t.Fatal("YOLO overrode denial")
	}
	for _, tool := range p.availableTools() {
		if tool.Name == "shell_command" {
			t.Fatal("advertised denied tool")
		}
	}
	p.Permissions([]string{"ask", "shell_command"})
	n := 0
	p.confirm = func(s string) bool { n++; return strings.Contains(s, p.rootDir) && strings.Contains(s, "echo hello") }
	if no, _ := p.gate(call); no {
		t.Fatal("one-shot approval failed")
	}
	if no, _ := p.gate(toolCall("b", "shell_command", map[string]any{"command": "echo different"})); !no || n != 2 {
		t.Fatal("reused old approval")
	}
	p.Restore(nil, "", nil, types.ModeAsk)
	if len(p.rules) != 0 {
		t.Fatal("rules leaked across sessions")
	}
}

func TestWorkerBounds(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), nil, types.ModeAgent)
	for ch, want := range map[chan struct{}]int{p.readSlots: 4, p.agentSlots: 2} {
		if cap(ch) != want {
			t.Fatal("wrong worker limit")
		}
		for i := 0; i < want; i++ {
			if !acquire(context.Background(), ch) {
				t.Fatal("could not acquire slot")
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if acquire(ctx, ch) {
			t.Fatal("cancelled work acquired a slot")
		}
	}
}

func TestCheckResultBelongsToApprovedEdit(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "sample.go")
	if err := os.WriteFile(file, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	f := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
		toolCall("e1", "edit_file", map[string]any{"filePath": file, "oldString": "a", "newString": "b"}),
		toolCall("e2", "edit_file", map[string]any{"filePath": file, "oldString": "b", "newString": "c"}),
	}}}}
	p := newTestProcessor(t, root, f, types.ModeAgent)
	p.confirmEdits = true
	approvals := 0
	p.confirmEdit = func(string, string) bool { approvals++; return approvals == 1 }
	p.Checks("test echo approved-only")
	if _, err := p.ProcessQuery(context.Background(), "edit", nil); err != nil {
		t.Fatal(err)
	}
	msgs := f.lastReq.Messages
	approved, declined := msgs[len(msgs)-2], msgs[len(msgs)-1]
	if !strings.Contains(approved.Text, "approved-only") || strings.Contains(declined.Text, "approved-only") || !declined.Failed || !strings.Contains(declined.Text, "declined") {
		t.Fatalf("incorrect attachment: %v %v", approved, declined)
	}
}

func TestAutomaticCheckDisplay(t *testing.T) {
	r := types.ToolResult{Failed: true, Display: "Tests failed · exit 7", LLMResult: `{"command":"go test .","cwd":"/fixture","stderr":"\u001b[31mfile.go:1: missingName\nline two\nline three\nomit this line"}`}
	got := checkDisplay(r)
	if !strings.Contains(got, "file.go:1: missingName") || !strings.Contains(got, "go test .") || !strings.Contains(got, "exit 7") || strings.Contains(got, "\x1b") || strings.Contains(got, "omit this line") {
		t.Fatal(got)
	}
	r.Failed = false
	if checkDisplay(r) != r.Display {
		t.Fatal("unexpected output for successful check")
	}
}
