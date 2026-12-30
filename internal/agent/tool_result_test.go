package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
)

type resultCapture struct {
	captureReporter
	results []string
}

func (r *resultCapture) ToolResult(i int, name, display, output string, failed bool) {
	if i != len(r.results) || name != "read_file" || display == "" || failed != (i == 1) {
		r.results = append(r.results, "unexpected result")
	}
	r.results = append(r.results, output)
}

func TestToolResultReporterReceivesOrderedRedactedDetails(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COOLCODE_TEST_API_KEY", "sensitive-fixture")
	file := filepath.Join(root, "settings.txt")
	if err := os.WriteFile(file, []byte("label=sensitive-fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	provider := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
		toolCall("a", "read_file", map[string]any{"absolutePath": file}),
		toolCall("b", "read_file", map[string]any{"absolutePath": filepath.Join(root, "absent")}),
	}}}}
	p := newTestProcessor(t, root, provider)
	r := new(resultCapture)
	if _, err := p.ProcessQuery(t.Context(), "read both", r); err != nil {
		t.Fatal(err)
	}
	if len(r.tools) != 0 || len(r.results) != 2 || !strings.Contains(r.results[0], "label=[REDACTED]") || strings.Contains(r.results[0], "sensitive-fixture") || r.results[1] == "" {
		t.Fatal("expected a redacted result per batch index and no duplicate compact event")
	}
}
