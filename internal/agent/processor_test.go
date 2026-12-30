package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/project"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// fakeProvider scripts a sequence of responses for the agent loop.
type fakeProvider struct {
	responses []llm.Message
	calls     int
	lastReq   llm.Request
}

func (f *fakeProvider) Name() string  { return "fake" }
func (f *fakeProvider) Model() string { return "fake-model" }
func (f *fakeProvider) Complete(_ context.Context, req llm.Request) (llm.Message, error) {
	f.lastReq = req
	i := f.calls
	f.calls++
	if i < len(f.responses) {
		return f.responses[i], nil
	}
	return llm.Message{Role: llm.RoleAssistant, Text: "done"}, nil
}

type captureReporter struct {
	mu            sync.Mutex
	tools         []string
	texts         []string
	deltas        []string
	discards      int
	compactions   []string
	tasks         *types.TaskList
	subagentLines []string
}

func (c *captureReporter) Status(string) {}
func (c *captureReporter) AssistantDelta(t string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deltas = append(c.deltas, t)
}
func (c *captureReporter) Compacted(note string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.compactions = append(c.compactions, note)
}
func (c *captureReporter) AssistantDiscard() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.discards++
}
func (c *captureReporter) Assistant(md string) { c.texts = append(c.texts, md) }
func (c *captureReporter) Tool(name, _ string, _ bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tools = append(c.tools, name)
}
func (c *captureReporter) Tasks(l *types.TaskList) { c.tasks = l }
func (c *captureReporter) Subagents(lines []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(lines) > 0 {
		c.subagentLines = append(c.subagentLines, lines...)
	}
}

func newTestProcessor(t *testing.T, root string, provider llm.Provider, mode types.AgentMode) *Processor {
	t.Helper()
	cfg := config.Default()
	checker := project.NewGitIgnoreChecker(root)
	cm := newContextManager(root, cfg, checker)
	cm.mode = mode
	p := &Processor{
		rootDir:        root,
		cfg:            cfg,
		provider:       provider,
		ctxMgr:         cm,
		toolCtx:        tools.Context{RootDir: root, Config: cfg, GitIgnore: checker},
		allowDangerous: true,
		mode:           mode.Workflow(),
		readOnly:       mode == types.ModeAsk,
	}
	p.buildToolDefs()
	return p
}

func toolCall(id, name string, args map[string]any) llm.ToolCall {
	raw, _ := json.Marshal(args)
	return llm.ToolCall{ID: id, Name: name, Arguments: raw}
}

func TestProcessQueryToolLoop(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "hello.txt")
	if err := os.WriteFile(file, []byte("secret contents"), 0o644); err != nil {
		t.Fatal(err)
	}

	provider := &fakeProvider{responses: []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("1", "read_file", map[string]any{"absolutePath": file})}},
		{Role: llm.RoleAssistant, Text: "The file says: secret contents"},
	}}
	p := newTestProcessor(t, root, provider, types.ModeAgent)
	rep := &captureReporter{}

	final, err := p.ProcessQuery(context.Background(), "what does hello.txt say?", rep)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(final, "secret contents") {
		t.Fatalf("final = %q", final)
	}
	if len(rep.tools) != 1 || rep.tools[0] != "read_file" {
		t.Fatalf("tool events = %v", rep.tools)
	}
	if provider.calls != 2 {
		t.Fatalf("expected 2 provider calls, got %d", provider.calls)
	}
	// The tool result must have been fed back into the message history.
	var sawResult bool
	for _, m := range p.ctxMgr.messages {
		if m.Role == llm.RoleTool && strings.Contains(m.Text, "secret contents") {
			sawResult = true
		}
	}
	if !sawResult {
		t.Fatal("tool result not fed back into context")
	}
}

// TestIntermediateAssistantTextIsKept covers prose the model writes before
// reaching for a tool. It used to be discarded, which meant that with streaming
// on the user watched a long answer arrive and then vanish.
func TestIntermediateAssistantTextIsKept(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "hello.txt")
	_ = os.WriteFile(file, []byte("hello"), 0o644)
	provider := &fakeProvider{responses: []llm.Message{
		{Role: llm.RoleAssistant, Text: "internal scratch narration", ToolCalls: []llm.ToolCall{toolCall("1", "read_file", map[string]any{"absolutePath": file})}},
		{Role: llm.RoleAssistant, Text: "Final answer."},
	}}
	p := newTestProcessor(t, root, provider, types.ModeAgent)
	reporter := &captureReporter{}
	if _, err := p.ProcessQuery(context.Background(), "read it", reporter); err != nil {
		t.Fatal(err)
	}
	want := []string{"internal scratch narration", "Final answer."}
	if len(reporter.texts) != len(want) {
		t.Fatalf("rendered assistant messages = %v, want %v", reporter.texts, want)
	}
	for i, w := range want {
		if reporter.texts[i] != w {
			t.Fatalf("rendered assistant messages = %v, want %v", reporter.texts, want)
		}
	}
	if reporter.discards != 0 {
		t.Errorf("text was discarded %d times despite being present", reporter.discards)
	}
}

// TestSilentToolTurnDiscardsStreamedText keeps the discard path for the case it
// still applies to: something streamed, but the response carried no text.
func TestSilentToolTurnDiscardsStreamedText(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "hello.txt")
	_ = os.WriteFile(file, []byte("hello"), 0o644)
	provider := &fakeProvider{responses: []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("1", "read_file", map[string]any{"absolutePath": file})}},
		{Role: llm.RoleAssistant, Text: "Done."},
	}}
	p := newTestProcessor(t, root, provider, types.ModeAgent)
	reporter := &captureReporter{}
	if _, err := p.ProcessQuery(context.Background(), "read it", reporter); err != nil {
		t.Fatal(err)
	}
	if len(reporter.texts) != 1 || reporter.texts[0] != "Done." {
		t.Fatalf("rendered assistant messages = %v", reporter.texts)
	}
}

func TestSecretsAreRedactedBeforeEgressAndPersistence(t *testing.T) {
	t.Setenv("COOLCODE_TEST_API_KEY", "environment-secret-value")
	root := t.TempDir()
	file := filepath.Join(root, "config.txt")
	_ = os.WriteFile(file, []byte("token=environment-secret-value"), 0o644)
	provider := &fakeProvider{responses: []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("1", "read_file", map[string]any{"absolutePath": file})}},
		{Role: llm.RoleAssistant, Text: "The token is environment-secret-value"},
	}}
	p := newTestProcessor(t, root, provider, types.ModeAgent)
	final, err := p.ProcessQuery(context.Background(), "inspect config", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(final, "environment-secret-value") {
		t.Fatalf("final response leaked secret: %s", final)
	}
	for _, message := range p.ctxMgr.messages {
		if strings.Contains(message.Text, "environment-secret-value") {
			t.Fatalf("persisted history leaked secret: %+v", message)
		}
	}
	for _, message := range provider.lastReq.Messages {
		if strings.Contains(message.Text, "environment-secret-value") {
			t.Fatalf("outbound request leaked secret: %+v", message)
		}
	}
}

func TestAskModeBlocksMutating(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "x.txt")
	_ = os.WriteFile(target, []byte("original"), 0o644)

	provider := &fakeProvider{responses: []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
			toolCall("1", "new_file", map[string]any{"filePath": target, "content": "overwritten"}),
		}},
		{Role: llm.RoleAssistant, Text: "I cannot edit in ask mode."},
	}}
	p := newTestProcessor(t, root, provider, types.ModeAsk)

	if _, err := p.ProcessQuery(context.Background(), "please overwrite x.txt", nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(target)
	if string(raw) != "original" {
		t.Fatalf("ask mode should have blocked the write, file = %q", raw)
	}
	var blocked bool
	for _, m := range p.ctxMgr.messages {
		if m.Role == llm.RoleTool && strings.Contains(m.Text, "READ-ONLY MODE") {
			blocked = true
		}
	}
	if !blocked {
		t.Fatal("expected an ASK MODE refusal in context")
	}
}

func TestPlanModeBlocksMutating(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "planned.txt")
	provider := &fakeProvider{responses: []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("1", "new_file", map[string]any{"filePath": target, "content": "should not exist"})}},
		{Role: llm.RoleAssistant, Text: "Plan only."},
	}}
	p := newTestProcessor(t, root, provider, types.ModePlan)
	if _, err := p.ProcessQuery(context.Background(), "plan a file", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("plan mode executed a mutating tool")
	}
}

// blockingProvider blocks until the context is cancelled.
type blockingProvider struct{ started chan struct{} }

func (b *blockingProvider) Name() string  { return "blocking" }
func (b *blockingProvider) Model() string { return "blocking-model" }
func (b *blockingProvider) Complete(ctx context.Context, _ llm.Request) (llm.Message, error) {
	close(b.started)
	<-ctx.Done()
	return llm.Message{}, ctx.Err()
}

func TestProcessQueryCancellation(t *testing.T) {
	root := t.TempDir()
	provider := &blockingProvider{started: make(chan struct{})}
	p := newTestProcessor(t, root, provider, types.ModeAgent)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := p.ProcessQuery(ctx, "hang forever", nil)
		done <- err
	}()
	<-provider.started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ProcessQuery did not return after cancellation")
	}
}

func TestCloseOpenToolCalls(t *testing.T) {
	root := t.TempDir()
	p := newTestProcessor(t, root, &fakeProvider{}, types.ModeAgent)
	cm := p.ctxMgr
	cm.addUser("do things")
	cm.addAssistant(llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
		toolCall("a", "read_file", nil), toolCall("b", "grep", nil),
	}})
	cm.addToolResult(llm.ToolCall{ID: "a", Name: "read_file"}, "result a")
	// Tool call "b" has no result - as after a mid-turn cancellation.
	cm.closeOpenToolCalls("[interrupted]")

	last := cm.messages[len(cm.messages)-1]
	if last.Role != llm.RoleTool || last.ToolCallID != "b" || last.Text != "[interrupted]" {
		t.Fatalf("dangling call not closed, last = %+v", last)
	}
	// Idempotent: a second pass adds nothing.
	n := len(cm.messages)
	cm.closeOpenToolCalls("[interrupted]")
	if len(cm.messages) != n {
		t.Fatal("closeOpenToolCalls is not idempotent")
	}
}

func TestConfirmEditsIndependentOfAllowDangerous(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "x.txt")
	_ = os.WriteFile(target, []byte("original"), 0o644)

	provider := &fakeProvider{responses: []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
			toolCall("1", "edit_file", map[string]any{"filePath": target, "oldString": "original", "newString": "changed"}),
		}},
		{Role: llm.RoleAssistant, Text: "done"},
	}}
	p := newTestProcessor(t, root, provider, types.ModeAgent)
	p.confirmEdits = true // allowDangerous is already true in newTestProcessor
	confirmCalled := false
	p.confirmEdit = func(_, _ string) bool {
		confirmCalled = true
		return false // decline the edit
	}

	if _, err := p.ProcessQuery(context.Background(), "edit x.txt", nil); err != nil {
		t.Fatal(err)
	}
	if !confirmCalled {
		t.Fatal("confirmEdit was not called despite confirmEdits=true (allowDangerous must not skip it)")
	}
	raw, _ := os.ReadFile(target)
	if string(raw) != "original" {
		t.Fatalf("declined edit was applied anyway: %s", raw)
	}
}

func TestParallelToolResultsKeepCallOrder(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("content of "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(root, "new.txt")
	provider := &fakeProvider{responses: []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
			toolCall("1", "read_file", map[string]any{"absolutePath": filepath.Join(root, "a.txt")}),
			toolCall("2", "read_file", map[string]any{"absolutePath": filepath.Join(root, "b.txt")}),
			toolCall("3", "new_file", map[string]any{"filePath": target, "content": "made"}),
			toolCall("4", "read_file", map[string]any{"absolutePath": filepath.Join(root, "c.txt")}),
		}},
		{Role: llm.RoleAssistant, Text: "done"},
	}}
	p := newTestProcessor(t, root, provider, types.ModeAgent)
	rep := &captureReporter{}

	if _, err := p.ProcessQuery(context.Background(), "read and create", rep); err != nil {
		t.Fatal(err)
	}
	// Tool results must appear in original call order regardless of the
	// read-only calls running concurrently.
	var ids []string
	for _, m := range p.ctxMgr.messages {
		if m.Role == llm.RoleTool {
			ids = append(ids, m.ToolCallID)
		}
	}
	want := []string{"1", "2", "3", "4"}
	if len(ids) != len(want) {
		t.Fatalf("tool results = %v", ids)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("result order = %v, want %v", ids, want)
		}
	}
	if raw, _ := os.ReadFile(target); string(raw) != "made" {
		t.Fatalf("mutating tool did not run: %q", raw)
	}
}

// subagentAwareProvider serves the main loop (scripted) and any number of
// concurrent subagent conversations (stateless: grep first, then report).
type subagentAwareProvider struct {
	mu        sync.Mutex
	mainCalls int
}

func (s *subagentAwareProvider) Name() string  { return "fake" }
func (s *subagentAwareProvider) Model() string { return "fake-model" }
func (s *subagentAwareProvider) Complete(_ context.Context, req llm.Request) (llm.Message, error) {
	if strings.Contains(req.System, "explore subagent") {
		last := req.Messages[len(req.Messages)-1]
		if last.Role == llm.RoleTool {
			return llm.Message{Role: llm.RoleAssistant, Text: "findings for: " + req.Messages[0].Text}, nil
		}
		return llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
			{ID: "s1", Name: "glob", Arguments: json.RawMessage(`{"pattern":"*.txt"}`)},
		}}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mainCalls++
	if s.mainCalls == 1 {
		return llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
			{ID: "1", Name: "spawn_agent", Arguments: json.RawMessage(`{"task":"explore area A"}`)},
			{ID: "2", Name: "spawn_agent", Arguments: json.RawMessage(`{"task":"explore area B"}`)},
		}}, nil
	}
	return llm.Message{Role: llm.RoleAssistant, Text: "combined report"}, nil
}

func TestSpawnAgentFanOut(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "x.txt"), []byte("hi"), 0o644)
	provider := &subagentAwareProvider{}
	p := newTestProcessor(t, root, provider, types.ModeAgent)
	rep := &captureReporter{}

	final, err := p.ProcessQuery(context.Background(), "explore everything", rep)
	if err != nil {
		t.Fatal(err)
	}
	if final != "combined report" {
		t.Fatalf("final = %q", final)
	}
	// Both subagent results must be present, in call order.
	var got []string
	for _, m := range p.ctxMgr.messages {
		if m.Role == llm.RoleTool && m.ToolName == "spawn_agent" {
			got = append(got, m.Text)
		}
	}
	if len(got) != 2 ||
		!strings.Contains(got[0], "explore area A") ||
		!strings.Contains(got[1], "explore area B") {
		t.Fatalf("subagent results = %v", got)
	}
	rep.mu.Lock()
	defer rep.mu.Unlock()
	if len(rep.subagentLines) == 0 {
		t.Fatal("no subagent status lines reported")
	}
}

func TestProcessQueryTaskList(t *testing.T) {
	root := t.TempDir()
	provider := &fakeProvider{responses: []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
			toolCall("1", "update_task_list", map[string]any{
				"goal":  "Ship it",
				"items": []map[string]any{{"id": "1", "title": "Do the thing", "status": "todo"}},
			}),
		}},
		{Role: llm.RoleAssistant, Text: "planned"},
	}}
	p := newTestProcessor(t, root, provider, types.ModeAgent)
	rep := &captureReporter{}
	if _, err := p.ProcessQuery(context.Background(), "plan it", rep); err != nil {
		t.Fatal(err)
	}
	list := p.TaskList()
	if list == nil || list.Goal != "Ship it" || len(list.Items) != 1 {
		t.Fatalf("task list = %+v", list)
	}
	if rep.tasks == nil {
		t.Fatal("reporter did not receive task update")
	}
}

func TestSilentCommandFailureReachesModel(t *testing.T) {
	provider := &fakeProvider{responses: []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("failure", "shell_command", map[string]any{"command": "exit 7"})}},
		{Role: llm.RoleAssistant, Text: "Command failed."},
	}}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	if _, err := p.ProcessQuery(context.Background(), "run the command", &captureReporter{}); err != nil {
		t.Fatal(err)
	}
	for _, m := range provider.lastReq.Messages {
		if m.ToolCallID == "failure" {
			if !strings.Contains(m.Text, `"exit_code":7`) || !strings.Contains(m.Text, `"success":false`) {
				t.Fatalf("lost command failure: %s", m.Text)
			}
			return
		}
	}
	t.Fatal("model did not receive the tool result")
}
