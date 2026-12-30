package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestModeChangesNextToolCatalog(t *testing.T) {
	provider := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	for _, mode := range []types.AgentMode{types.ModeAgent, types.ModeAsk, types.ModePlan, types.ModeAgent} {
		p.SetMode(mode)
		if _, err := p.ProcessQuery(context.Background(), "hello", nil); err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, d := range provider.lastReq.Tools {
			got[d.Name] = true
			if mode != types.ModeAgent && tools.IsMutating(d.Name) {
				t.Fatalf("%s advertised %s", mode, d.Name)
			}
		}
		if !got["read_file"] || !got[updateTaskListTool] || got["shell_command"] != (mode == types.ModeAgent) {
			t.Fatalf("unexpected tools for %s", mode)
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
