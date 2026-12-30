package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/types"
)

type brokenExplorer struct{ fakeProvider }

func (f *brokenExplorer) Complete(ctx context.Context, req llm.Request) (llm.Message, error) {
	if strings.Contains(req.System, "explore subagent") {
		return llm.Message{}, errors.New("fixture offline")
	}
	return f.fakeProvider.Complete(ctx, req)
}
func TestFailedExploration(t *testing.T) {
	for _, task := range []string{"locate tests", "   "} {
		p := newTestProcessor(t, t.TempDir(), &brokenExplorer{fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("one", spawnAgentTool, map[string]any{"task": task})}}}}}, types.ModeAgent)
		rep := &captureReporter{}
		if _, err := p.ProcessQuery(t.Context(), "inspect", rep); err != nil {
			t.Fatal(err)
		}
		m := p.ctxMgr.messages[2]
		if m.ToolName != spawnAgentTool || !m.Failed {
			t.Errorf("reported a failed task as successful: %q", m.Text)
		}
		if strings.Contains(strings.Join(rep.subagentLines, "\n"), " - done") {
			t.Error("reported done for a failed child")
		}
	}
}
func TestExplorerStatusLabel(t *testing.T) {
	if _, ok := parseSpawnTask([]byte(`{"task":"   "}`)); ok {
		t.Error("accepted a blank task")
	}
	if label := truncateTask(strings.Repeat("界", 50)); !utf8.ValidString(label) {
		t.Errorf("split a character: %q", label)
	}
}

type stopFirstReporter struct {
	captureReporter
	reports []bool
}

func (r *stopFirstReporter) SubagentControl(index int, stop context.CancelFunc) {
	if index == 0 && stop != nil {
		stop()
	}
}
func (r *stopFirstReporter) SubagentResult(_, _ string, failed bool) {
	r.reports = append(r.reports, failed)
}

func TestStopOneExplorer(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), &subagentAwareProvider{}, types.ModeAgent)
	rep := &stopFirstReporter{}
	answer, err := p.ProcessQuery(t.Context(), "explore", rep)
	if err != nil || answer != "combined report" || len(rep.reports) != 2 || !rep.reports[0] || rep.reports[1] {
		t.Fatalf("parent or sibling affected: %q %v %v", answer, rep.reports, err)
	}
	if len(p.agentSlots) != 0 || len(p.readSlots) != 0 {
		t.Fatal("leaked worker slots")
	}
}

func TestManualExplorerPermissions(t *testing.T) {
	provider := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAsk)
	for _, rule := range []string{"deny", "ask"} {
		p.Permissions([]string{rule, "spawn_agent"})
		if _, err := p.Explore(t.Context(), "inspect", nil); err == nil || provider.calls != 0 {
			t.Fatalf("ignored %s permission", rule)
		}
	}
	p.confirm = func(s string) bool { return strings.Contains(s, "inspect") }
	if text, err := p.Explore(t.Context(), "inspect", nil); err != nil || text != "done" || provider.calls != 1 {
		t.Fatalf("approved exploration failed %q %v", text, err)
	}
	if len(p.ctxMgr.messages) != 0 {
		t.Fatal("standalone investigation changed parent transcript")
	}
}
