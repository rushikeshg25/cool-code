package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestModeChangesNextToolCatalog(t *testing.T) {
	provider := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	for _, tc := range []struct {
		mode           types.AgentMode
		lock, writable bool
	}{
		{types.ModeAgent, false, true},
		{types.ModeAsk, true, false},
		{types.ModePlan, true, false},
		{types.ModeAgent, true, false},
		{types.ModeAgent, false, true},
		{types.ModePlan, false, false},
	} {
		mode := tc.mode
		p.SetMode(mode)
		if !tc.lock {
			p.SetReadOnly(false)
		}
		if status := p.GetStatus(); status.Mode != mode.Workflow() || status.ReadOnly != tc.lock {
			t.Fatalf("wrong status after %+v: %+v", tc, status)
		}
		if _, err := p.ProcessQuery(context.Background(), "hello", nil); err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, d := range provider.lastReq.Tools {
			got[d.Name] = true
			if !tc.writable && tools.IsMutating(d.Name) {
				t.Fatalf("%s advertised %s", mode, d.Name)
			}
		}
		if !got["read_file"] || !got[updateTaskListTool] || got["shell_command"] != tc.writable {
			t.Fatalf("unexpected tools for %s", mode)
		}
	}
}

func TestReadOnlyBlocksUnadvertisedActionsEvenWithYOLO(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "forbidden")
	f := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
		toolCall("write", "new_file", map[string]any{"filePath": target, "content": "blocked"}),
		toolCall("command", "shell_command", map[string]any{"command": "touch command-ran"}),
		toolCall("test", "run_tests", map[string]any{"command": "touch test-ran"}),
		toolCall("browser", "browser", map[string]any{"action": "snapshot"}),
	}}}}
	p := newTestProcessor(t, root, f, types.ModeAgent)
	p.SetYOLO(true)
	p.Checks("verify touch verify-ran")
	p.ToolMenu("compact")
	p.Permissions([]string{"read-only", "on"})
	if p.checks != (checkOptions{}) || !strings.Contains(p.EditCheckpoint("restore"), "Read only") {
		t.Fatal("read-only setting retained checks or allowed file restoration")
	}
	if got := p.Permissions([]string{"read-only", "typo"}); !strings.Contains(got, "Usage") || !p.ReadOnly() {
		t.Fatal("malformed permission changed the lock")
	}
	p.SetMode(types.ModePlan)
	p.SetMode(types.ModeAgent)
	rep := &blockCapture{}
	if _, err := p.ProcessQuery(t.Context(), "Please change this project", rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.tools) != 0 || !strings.Contains(rep.reason, "Permissions") {
		t.Fatalf("unexpected executions or reason: %v, %q", rep.tools, rep.reason)
	}
	blocked := 0
	for _, m := range f.lastReq.Messages {
		if m.Role == llm.RoleTool && m.Failed && strings.Contains(m.Text, "[READ-ONLY MODE]") {
			blocked++
		}
	}
	if blocked != 4 {
		t.Fatalf("expected a refusal for each call, got %d", blocked)
	}
	for _, name := range []string{"forbidden", "command-ran", "test-ran", "verify-ran"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected side effect %s: %v", name, err)
		}
	}
}

func TestAgentUsesOneRequestToExplainOrPlan(t *testing.T) {
	for _, question := range []string{"How does the test work?", "Just plan the bug fix"} {
		f := &fakeProvider{}
		p := newTestProcessor(t, t.TempDir(), f, types.ModeAgent)
		if _, err := p.ProcessQuery(t.Context(), question, nil); err != nil {
			t.Fatal(err)
		}
		if f.calls != 1 || !strings.Contains(f.lastReq.System, "Answer questions directly") ||
			!strings.Contains(f.lastReq.System, "Wait for approval to implement") ||
			!strings.Contains(f.lastReq.System, "implement the requested work and verify it") {
			t.Fatal("missing intent guidance or unexpected routing request")
		}
	}
}

func TestAskToolGuidance(t *testing.T) {
	provider := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	p.SetMode(types.ModeAsk)
	for _, catalog := range []string{"compact", "all"} {
		p.ToolMenu(catalog)
		if _, err := p.ProcessQuery(context.Background(), "Which tests cover this package?", nil); err != nil {
			t.Fatal(err)
		}
		req := provider.lastReq
		offered := map[string]bool{}
		for _, d := range req.Tools {
			offered[d.Name] = true
		}
		if offered["tool_search"] != (catalog == "compact") || offered["dependency_graph"] != (catalog == "all") {
			t.Fatalf("unexpected Ask catalog for %s: %v", catalog, offered)
		}
		if !strings.Contains(req.System, "tool_search") || strings.Contains(req.System, "(read_file, grep, glob)") {
			t.Errorf("%s: Ask instructions omit discovery or restrict the advertised read-only tools", catalog)
		}
	}
}

func TestDeclineIsReturnedToModel(t *testing.T) {
	provider := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("test-1", "shell_command", map[string]any{"command": "echo hello"})}}}}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	p.allowDangerous = false
	p.confirm = func(string) bool { return false }
	if _, err := p.ProcessQuery(context.Background(), "test", nil); err != nil {
		t.Fatal(err)
	}
	msgs := provider.lastReq.Messages
	last := msgs[len(msgs)-1]
	if last.Role != llm.RoleTool || last.ToolCallID != "test-1" || last.ToolName != "shell_command" || last.Text != "User declined to run a potentially dangerous tool." {
		t.Fatalf("missing decline feedback: %+v", last)
	}
}

type blockCapture struct {
	captureReporter
	reason string
}

func (r *blockCapture) ToolBlocked(reason string) { r.reason = reason }

func TestBlockedCommandsExplainWhyWithoutCountingAsExecuted(t *testing.T) {
	for _, tc := range []struct {
		mode   types.AgentMode
		reason string
	}{
		{types.ModeAsk, "Read-only mode"}, {types.ModeAgent, "provide a command"},
	} {
		provider := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("1", "shell_command", map[string]any{})}}}}
		p := newTestProcessor(t, t.TempDir(), provider, tc.mode)
		rep := &blockCapture{}
		if _, err := p.ProcessQuery(context.Background(), "test", rep); err != nil {
			t.Fatal(err)
		}
		if len(rep.tools) != 0 || !strings.Contains(rep.reason, tc.reason) {
			t.Fatalf("executed %v, reason %q", rep.tools, rep.reason)
		}
	}
}
