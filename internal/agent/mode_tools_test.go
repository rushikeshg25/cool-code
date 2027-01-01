package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

func TestToolRulesChangeCatalogWithoutSwitchingWorkflows(t *testing.T) {
	f := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), f)
	for _, rule := range []string{"ask", "deny", "reset"} {
		p.Permissions([]string{rule, "shell_command"})
		if _, err := p.ProcessQuery(t.Context(), "hello", nil); err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, d := range f.lastReq.Tools {
			got[d.Name] = true
		}
		if !got["read_file"] || !got[updateTaskListTool] || !got["edit_file"] || got["shell_command"] != (rule != "deny") || strings.Contains(f.lastReq.System, " MODE]") {
			t.Fatalf("unexpected tool catalog or prompt for %s", rule)
		}
	}
}

func TestDenyBlocksUnadvertisedActionsEvenWithYOLO(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "forbidden")
	f := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
		toolCall("write", "new_file", map[string]any{"filePath": target, "content": "blocked"}),
		toolCall("command", "shell_command", map[string]any{"command": "touch command-ran"}),
		toolCall("test", "run_tests", map[string]any{"command": "touch test-ran"}),
		toolCall("browser", "browser", map[string]any{"action": "snapshot"}),
	}}}}
	p := newTestProcessor(t, root, f)
	p.SetYOLO(true)
	p.Checks("verify touch verify-ran")
	p.ToolMenu("compact")
	for _, name := range []string{"new_file", "shell_command", "run_tests", "browser"} {
		p.Permissions([]string{"deny", name})
	}
	if p.checks != (checkOptions{}) {
		t.Fatal("permission change retained automatic checks")
	}
	if got := p.Permissions([]string{"read-only", "on"}); !strings.Contains(got, "Unknown tool") || p.Rule("new_file") != "deny" {
		t.Fatal("obsolete control changed permissions")
	}
	rep := &blockCapture{}
	if _, err := p.ProcessQuery(t.Context(), "Please change this project", rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.tools) != 0 || !strings.Contains(rep.reason, "User denied") {
		t.Fatalf("unexpected executions or reason: %v, %q", rep.tools, rep.reason)
	}
	blocked := 0
	for _, m := range f.lastReq.Messages {
		if m.Role == llm.RoleTool && m.Failed && strings.Contains(m.Text, "User denied") {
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
		p := newTestProcessor(t, t.TempDir(), f)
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

func TestToolGuidance(t *testing.T) {
	provider := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), provider)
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
			t.Fatalf("unexpected catalog for %s: %v", catalog, offered)
		}
		if !strings.Contains(req.System, "tool_search") || strings.Contains(req.System, "(read_file, grep, glob)") {
			t.Errorf("%s: instructions omit discovery or restrict the advertised tools", catalog)
		}
	}
}

func TestDeclineIsReturnedToModel(t *testing.T) {
	provider := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("test-1", "shell_command", map[string]any{"command": "echo hello"})}}}}
	p := newTestProcessor(t, t.TempDir(), provider)
	p.allowDangerous = false
	p.confirm = func(string) bool { return false }
	rep := new(blockCapture)
	if _, err := p.ProcessQuery(context.Background(), "test", rep); err != nil {
		t.Fatal(err)
	}
	msgs := provider.lastReq.Messages
	last := msgs[len(msgs)-1]
	if last.Role != llm.RoleTool || last.ToolCallID != "test-1" || last.ToolName != "shell_command" || last.Text != "User declined to run a potentially dangerous tool." {
		t.Fatalf("missing decline feedback: %+v", last)
	}
	if rep.reason != last.Text || len(rep.tools) != 0 {
		t.Fatalf("decline should be visible without recording execution: %q, %v", rep.reason, rep.tools)
	}
}

type blockCapture struct {
	captureReporter
	reason string
}

func (r *blockCapture) ToolBlocked(reason string) { r.reason = reason }

func TestBlockedCommandsExplainWhyWithoutCountingAsExecuted(t *testing.T) {
	provider := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("1", "shell_command", map[string]any{})}}}}
	p := newTestProcessor(t, t.TempDir(), provider)
	rep := &blockCapture{}
	if _, err := p.ProcessQuery(context.Background(), "test", rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.tools) != 0 || !strings.Contains(rep.reason, "provide a command") {
		t.Fatalf("executed %v, reason %q", rep.tools, rep.reason)
	}
}

func TestBrowserCatalogWhileClosed(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), nil)
	full, _ := tools.Lookup("browser")
	complete, _ := json.Marshal(llm.ToolDef{Name: full.Name, Description: full.Description, Parameters: full.Schema})
	for _, d := range p.availableTools() {
		if d.Name != "browser" {
			continue
		}
		start, _ := json.Marshal(d)
		if !strings.Contains(string(start), "navigate") || strings.Contains(string(start), "swipe") || len(start)*2 >= len(complete) {
			t.Errorf("unexpected idle schema: %s", start)
		}
		t.Logf("Browser definition: %d bytes before navigation, %d when active", len(start), len(complete))
		return
	}
	t.Fatal("browser navigation missing")
}
