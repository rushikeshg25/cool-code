package agent

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/types"
)

type progressReporter struct {
	captureReporter
	labels map[int]string
	failed map[int]bool
	totals []int
}

func (r *progressReporter) ToolStarted(index, total int, label string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.labels[index] = label
	r.totals = append(r.totals, total)
}

func (r *progressReporter) ToolFinished(index int, failed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failed[index] = failed
}

func TestLiveToolsReportOnlyApprovedCallsAndKeepResultOrder(t *testing.T) {
	root := t.TempDir()
	provider := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
		toolCall("a", "new_file", map[string]any{"filePath": filepath.Join(root, "created"), "content": "private body"}),
		toolCall("b", "read_file", map[string]any{"absolutePath": filepath.Join(root, "missing")}),
		toolCall("c", "shell_command", map[string]any{"command": "echo private"}),
		toolCall("d", "glob", map[string]any{"pattern": "*.go"}),
	}}}}
	p := newTestProcessor(t, root, provider, types.ModeAgent)
	p.allowDangerous = false
	p.confirm = func(string) bool { return false }
	rep := &progressReporter{labels: map[int]string{}, failed: map[int]bool{}}
	if _, err := p.ProcessQuery(context.Background(), "work", rep); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rep.totals, []int{3, 3, 3}) || len(rep.failed) != 3 || !rep.failed[1] || rep.failed[0] {
		t.Fatalf("totals %v, failures %v", rep.totals, rep.failed)
	}
	if rep.labels[2] != "" || rep.labels[0] != "Creating file  created" || !strings.Contains(rep.labels[1], "missing") {
		t.Fatalf("unexpected labels %v", rep.labels)
	}
	if !slices.Equal(rep.tools, []string{"new_file", "read_file", "glob"}) {
		t.Fatalf("result order changed: %v", rep.tools)
	}
	// Live progress must not skip or double-count dev's per-call usage records.
	statuses := map[string]string{}
	for _, event := range usageEvents(t, p) {
		if event.Type != "tool" {
			continue
		}
		if _, seen := statuses[event.Tool]; seen {
			t.Fatalf("duplicate usage record for %s", event.Tool)
		}
		statuses[event.Tool] = event.Status
	}
	if len(statuses) != 4 || statuses["new_file"] != "completed" || statuses["read_file"] != "failed" ||
		statuses["shell_command"] != "blocked" || statuses["glob"] != "completed" {
		t.Fatalf("usage outcomes disagree with live progress: %v", statuses)
	}
}
