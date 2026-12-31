package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rushikeshg25/cool-code/internal/llm"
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
		p := newTestProcessor(t, t.TempDir(), &brokenExplorer{fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("one", spawnAgentTool, map[string]any{"task": task})}}}}})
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

func (r *stopFirstReporter) SubagentProgress(update SubagentProgress) {
	if update.Index == 0 && update.Stop != nil {
		update.Stop()
	}
}
func (r *stopFirstReporter) SubagentResult(_ int, _, _ string, failed bool) {
	r.reports = append(r.reports, failed)
}

func TestStopOneExplorer(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), &subagentAwareProvider{})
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
	p := newTestProcessor(t, t.TempDir(), provider)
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

func TestExplorerParallelReadsInOrder(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprint("cancel=", stop), func(t *testing.T) {
			root := t.TempDir()
			var calls []llm.ToolCall
			for i := range 6 {
				path := filepath.Join(root, fmt.Sprint(i))
				if err := os.WriteFile(path, []byte("match "+fmt.Sprint(i)), 0600); err != nil {
					t.Fatal(err)
				}
				calls = append(calls, toolCall(fmt.Sprint(i), "grep", map[string]any{"pattern": "match", "path": path}))
			}
			f := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: calls}}}
			p := newTestProcessor(t, root, f)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			// Hold two of the four process-wide slots as if a sibling was reading.
			p.readSlots <- struct{}{}
			p.readSlots <- struct{}{}
			entered := make(chan string, len(calls))
			release := make(chan struct{})
			p.toolCtx.OnGrepMatch = func(path string, _ int, _ string) {
				entered <- filepath.Base(path)
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
			done := make(chan error, 1)
			go func() { _, err := p.runSubagent(ctx, "find matches", func(string) {}); done <- err }()
			timer := time.NewTimer(3 * time.Second)
			defer timer.Stop()
			for range 2 {
				select {
				case id := <-entered:
					if id != "0" && id != "1" {
						t.Fatalf("unexpected read %s", id)
					}
				case <-timer.C:
					cancel()
					<-done
					t.Fatal("reads did not overlap")
				}
			}
			if len(p.readSlots) != cap(p.readSlots) {
				t.Fatal("ignored shared read limit")
			}
			if stop {
				cancel()
			} else {
				close(release)
			}
			if err := <-done; (stop && !errors.Is(err, context.Canceled)) || (!stop && err != nil) {
				t.Fatal(err)
			}
			if len(p.readSlots) != 2 {
				t.Fatal("worker still running or slot leaked")
			}
			if stop {
				if f.calls != 1 {
					t.Fatal("sent a follow-up after cancellation")
				}
				return
			}
			if len(f.lastReq.Messages) != 2+len(calls) {
				t.Fatal("missing result")
			}
			for i, m := range f.lastReq.Messages[2:] {
				if m.ToolCallID != calls[i].ID || m.Failed || !strings.Contains(m.Text, "match "+calls[i].ID) {
					t.Fatalf("result out of order at %d", i)
				}
			}
		})
	}
}
