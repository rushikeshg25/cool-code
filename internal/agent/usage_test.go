package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func usageEvents(t *testing.T, p *Processor) []usageEvent {
	t.Helper()
	path := filepath.Join(p.rootDir, "logs", p.meter.filename)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if stat.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%v", stat.Mode())
	}
	var events []usageEvent
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var e usageEvent
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		if e.Type == "request" || e.Type == "tool" {
			events = append(events, e)
		}
	}
	return events
}

func TestUsageLedgerToolAttribution(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "input.txt")
	if err := os.WriteFile(path, []byte("PRIVATE_CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}
	provider := &fakeProvider{responses: []llm.Message{
		{Usage: llm.Usage{Input: 100, Output: 10, Reported: true}, ToolCalls: []llm.ToolCall{toolCall("PRIVATE_CONTENT", "read_file", map[string]any{"absolutePath": path})}},
		{Text: "PRIVATE_CONTENT", Usage: llm.Usage{Input: 120, Output: 5, Reported: true}},
	}}
	p := newTestProcessor(t, root, provider, types.ModeAgent)
	if _, err := p.ProcessQuery(context.Background(), "PRIVATE_CONTENT", nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "logs", p.meter.filename))
	if err != nil || strings.Contains(string(raw), "PRIVATE_CONTENT") || strings.Contains(string(raw), "payload") {
		t.Fatal("default logs exposed payloads")
	}
	events := usageEvents(t, p)
	if len(events) != 3 || events[0].Type != "request" || events[1].Type != "tool" || events[2].Type != "request" {
		t.Fatalf("events=%+v", events)
	}
	if events[1].RequestID != events[0].ID || events[1].Tool != "read_file" || events[1].Status != "completed" || events[1].Finished.Before(events[1].Started) {
		t.Fatalf("tool=%+v", events[1])
	}
	if len(events[2].InputTools) != 1 || events[2].InputTools[0] != "read_file" {
		t.Fatal("tool-result attribution missing")
	}
	if !strings.Contains(p.UsageReport(), "220 input · 15 output") {
		t.Fatal(p.UsageReport())
	}
}

func TestUsageToolSearch(t *testing.T) {
	for _, tc := range []struct{ query, status string }{
		{"dependency_graph", "completed"},
		{"", "failed"},
		{"dependency_graph", "blocked"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			call := toolCall("lookup", "tool_search", map[string]any{"query": tc.query})
			provider := &fakeProvider{responses: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}}}}
			p := newTestProcessor(t, t.TempDir(), provider, types.ModeAsk)
			p.ToolMenu("compact")
			if tc.status == "blocked" {
				p.Permissions([]string{"deny", "tool_search"})
			}
			if _, err := p.ProcessQuery(context.Background(), "lookup", nil); err != nil {
				t.Fatal(err)
			}
			events := usageEvents(t, p)
			if len(events) != 3 || events[1].Type != "tool" || events[1].RequestID != events[0].ID ||
				events[1].Tool != "tool_search" || events[1].Status != tc.status {
				t.Errorf("expected one %s tool_search event: %+v", tc.status, events)
			}
			if len(events) < 2 || !slices.Equal(events[0].Tools, []string{"tool_search"}) ||
				!slices.Equal(events[len(events)-1].InputTools, []string{"tool_search"}) {
				t.Error("lost tool_search attribution between requests")
			}
			if report := p.UsageReport(); strings.Contains(report, "unknown_tool") || !strings.Contains(report, "tools: tool_search") {
				t.Error("incorrect name in /usage")
			}
		})
	}
	if meterToolName("untrusted-tool-name") != "unknown_tool" {
		t.Error("unrecognized tool names must stay out of metadata")
	}
}

type usageFailureProvider struct{}

func (usageFailureProvider) Name() string  { return "fake" }
func (usageFailureProvider) Model() string { return "model" }
func (usageFailureProvider) Complete(context.Context, llm.Request) (llm.Message, error) {
	return llm.Message{}, errors.New("PRIVATE_CONTENT")
}

func TestUsageMissingAndFailure(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), usageFailureProvider{}, types.ModeAgent)
	_, _, err := p.completeMetered(context.Background(), "main", p.provider, llm.Request{}, nil)
	if err == nil {
		t.Fatal("lost provider error")
	}
	events := usageEvents(t, p)
	if events[0].Error != "" {
		t.Fatal("raw provider error in metadata")
	}
	if events[0].UsageKnown || events[0].Usage != nil || events[0].Status != "failed" {
		t.Fatalf("event=%+v", events[0])
	}
	if !strings.Contains(p.UsageReport(), "1 usage unavailable") {
		t.Fatal(p.UsageReport())
	}
}

func TestUsageConcurrentLedger(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), nil, types.ModeAgent)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.recordUsage(usageEvent{Type: "request", Kind: "btw", Started: time.Now(), UsageKnown: true, Usage: &llm.Usage{Input: 1, Output: 2}})
			_ = p.UsageReport()
		}()
	}
	wg.Wait()
	events := usageEvents(t, p)
	if len(events) != 40 || len(p.meter.recent) != 20 || p.meter.totals["btw"].input != 40 {
		t.Fatal("lost concurrent usage")
	}
}

func TestUsageLogFailureDoesNotFailRequest(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "logs")); err != nil {
		t.Skip(err)
	}
	p := newTestProcessor(t, root, &fakeProvider{}, types.ModeAgent)
	if _, err := p.ProcessQuery(context.Background(), "hello", nil); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 || !strings.Contains(p.UsageReport(), "Log write failed") {
		t.Fatal(p.UsageReport())
	}
}

func TestUsageSubagentAndCompaction(t *testing.T) {
	provider := &fakeProvider{responses: []llm.Message{{Text: "explored", Usage: llm.Usage{Input: 7, Output: 3}}, {Text: "summary", Usage: llm.Usage{Input: 8, Output: 4}}}}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	p.runSubagent(context.Background(), "explore", func(string) {})
	for i := 0; i < 40; i++ {
		p.ctxMgr.addUser("message")
	}
	p.Compact(context.Background())
	events := usageEvents(t, p)
	if len(events) != 2 || events[0].Kind != "subagent" || events[1].Kind != "compaction" || p.totalUsage.Input != 15 || p.lastUsage.Input != 0 {
		t.Fatalf("events=%+v total=%+v", events, p.totalUsage)
	}
}

func TestTraceCapturesInputsOutputsAndRedactsSecrets(t *testing.T) {
	t.Setenv("TEST_API_KEY", "trace-secret-value")
	p := newTestProcessor(t, t.TempDir(), &fakeProvider{responses: []llm.Message{{Text: "answer trace-secret-value", Reasoning: "provider reasoning password=hiddenvalue", Usage: llm.Usage{Input: 2, Output: 1}}}}, types.ModeAgent)
	p.SetTraceMode("full")
	_, _, err := p.completeMetered(context.Background(), "main", p.provider, llm.Request{System: "system instructions", Messages: []llm.Message{{Role: llm.RoleUser, Text: "user message trace-secret-value"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := toolCall("call-1", "read_file", map[string]any{"absolutePath": "/test.txt", "api_key": "unusual-secret-format"})
	p.traceToolStart("main", "request-1", 0, call)
	p.recordTool("main", "request-1", 0, call, &types.ToolResult{LLMResult: "file output trace-secret-value", Failed: true}, time.Now(), "failed")
	raw, err := os.ReadFile(filepath.Join(p.rootDir, "logs", p.meter.filename))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"system instructions", "user message", "answer", "provider reasoning", "file output", "absolutePath", "request_start", "tool_start", "[REDACTED]"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("missing trace field %q", want)
		}
	}
	for _, secret := range []string{"trace-secret-value", "hiddenvalue", "unusual-secret-format"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("secret leaked: %q", secret)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if !json.Valid([]byte(line)) {
			t.Fatal("invalid JSONL")
		}
	}
	for _, e := range p.meter.recent {
		if e.Payload != nil {
			t.Fatal("unbounded trace payload retained in memory")
		}
	}
}

func TestTraceRecordsPendingAndSideInput(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), &fakeProvider{}, types.ModeAgent)
	p.SetTraceMode("full")
	p.EnqueueMessage("queued message")
	if _, err := p.PrepareAside()(context.Background(), "side question"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(p.rootDir, "logs", p.meter.filename))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "queued message") || !strings.Contains(string(raw), "side question") || !strings.Contains(string(raw), `"kind":"btw"`) {
		t.Fatal("missing queued or side input")
	}
}

func TestTraceIncompleteToolArguments(t *testing.T) {
	data := traceJSON(llm.Message{Text: "partial answer", ToolCalls: []llm.ToolCall{{Name: "read_file", Arguments: json.RawMessage(`{"absolutePath":"unfinished`)}}})
	if !json.Valid(data) || !strings.Contains(string(data), "partial answer") || !strings.Contains(string(data), "unfinished") {
		t.Fatal("lost partial response")
	}
}

func TestTraceBoundaries(t *testing.T) {
	root := t.TempDir()
	p := newTestProcessor(t, root, &fakeProvider{}, types.ModeAgent)
	p.SetTraceMode("off")
	p.TraceInput("main", "off-private")
	if _, err := os.Stat(filepath.Join(root, "logs")); !os.IsNotExist(err) {
		t.Fatal("wrote logs with tracing off")
	}
	p.SetTraceMode("full")
	for i := 0; i < 100; i++ {
		p.TraceInput("main", "allowed")
	}
	p.TraceInput("main", "after-cap-private")
	raw, err := os.ReadFile(filepath.Join(root, "logs", p.meter.filename))
	if err != nil || !strings.Contains(string(raw), "allowed") || strings.Contains(string(raw), "after-cap-private") {
		t.Fatal("detailed tracing did not expire")
	}
	p.meter.bytes = 4 << 20
	p.TraceInput("main", "limit")
	if p.meter.writeErr == nil {
		t.Fatal("trace was not bounded")
	}
}

func BenchmarkDevTraceModes(b *testing.B) {
	for _, mode := range []string{"metadata", "full", "off"} {
		b.Run(mode, func(b *testing.B) {
			p := &Processor{mode: types.ModeAgent}
			p.buildToolDefs()
			p.SetTraceMode(mode)
			req := llm.Request{System: basePrompt, Tools: p.availableTools()}
			for i := 0; i < 8; i++ {
				req.Messages = append(req.Messages, llm.Message{Role: llm.RoleTool, ToolName: "read_file", Text: strings.Repeat("a", 16384)})
			}
			b.ReportAllocs()
			for b.Loop() {
				p.payload(req)
			}
		})
	}
}

func TestDetailedTraceStopsAtSessionBoundary(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), &fakeProvider{}, types.ModeAgent)
	for _, boundary := range []func(){p.ResetSessionControls, func() { p.Restore(nil, "", nil, types.ModeAgent) }} {
		p.SetTraceMode("full")
		boundary()
		if p.payload("private input") != nil || p.meter.mode != "metadata" {
			t.Fatal("detailed trace carried into a new session")
		}
		p.SetTraceMode("off")
		boundary()
		if p.meter.mode != "off" {
			t.Fatal("trace re-enabled on session change")
		}
	}
}
