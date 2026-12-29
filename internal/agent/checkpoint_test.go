package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestCheckpointTenCycles(t *testing.T) {
	f := &fakeProvider{}
	root := t.TempDir()
	p := newTestProcessor(t, root, f, types.ModeAsk)
	p.ctxMgr.addUser("Use yarn. Do not push.")
	p.ctxMgr.addUser("Correction: use npm. 保留五个提交。")
	p.ctxMgr.addToolResult(llm.ToolCall{ID: "x", Name: "shell_command"}, "User declined to run a potentially dangerous tool.")
	for i := 0; i < 10; i++ {
		for j := 0; j < 23; j++ {
			p.ctxMgr.addUser(fmt.Sprintf("cycle %d", i))
		}
		before := len(p.ctxMgr.snapshotMessages())
		preview := p.CompactPreview()
		if !strings.Contains(preview, "Do not push") || f.calls != i {
			t.Fatalf("preview lost source or spent a call: %s", preview)
		}
		if note := p.DraftSummary(context.Background()); !strings.Contains(note, "Draft only") || len(p.ctxMgr.snapshotMessages()) != before {
			t.Fatal(note)
		}
		if note := p.ApplyDraft(); !strings.HasPrefix(note, "Compacted ") {
			t.Fatal(note)
		}
		m, s, pins, data, err := p.SavedConversation()
		if err != nil {
			t.Fatal(err)
		}
		p = newTestProcessor(t, root, f, types.ModeAsk)
		if err = p.RestoreConversation(m, s, pins, types.ModeAsk, data); err != nil {
			t.Fatal(err)
		}
		sys := p.ctxMgr.buildSystem()
		for _, want := range []string{"[1]", "Do not push", "use npm", "保留五个提交", "Prior refusal for shell_command (x)"} {
			if !strings.Contains(sys, want) {
				t.Fatalf("lost %s on cycle %d", want, i)
			}
		}
		if i == 9 {
			p.ctxMgr.addUser("Later correction")
			note := p.UndoCompaction(false)
			got := p.ctxMgr.snapshotMessages()
			if len(got) != before+1 || got[before].Text != "Later correction" || p.Mode() != types.ModeAsk {
				t.Fatal(note)
			}
			if !strings.Contains(p.UndoCompaction(false), "No previous") {
				t.Fatal("undo retained an unbounded chain")
			}
		}
	}
}

func TestStaleDraftAndForget(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), &fakeProvider{}, types.ModeAgent)
	for i := 0; i < 30; i++ {
		p.ctxMgr.addUser("continue")
	}
	p.DraftSummary(context.Background())
	p.ctxMgr.addUser("do not push")
	if !strings.Contains(p.ApplyDraft(), "No compaction draft") || len(p.ctxMgr.snapshotMessages()) != 31 {
		t.Fatal("applied stale draft")
	}
	p.Compact(context.Background())
	p.UndoCompaction(true)
	if !strings.Contains(p.UndoCompaction(false), "No previous") {
		t.Fatal("forgotten checkpoint remained")
	}
	if err := p.RestoreConversation(nil, "", nil, types.ModeAsk, []byte(`{"undo":{"sources":12}}`)); err == nil || p.Mode() != types.ModeAgent {
		t.Fatal("invalid saved state accepted")
	}
}

type overflowProvider struct {
	fakeProvider
	always bool
}

func (f *overflowProvider) Complete(ctx context.Context, req llm.Request) (llm.Message, error) {
	if len(req.Tools) > 0 && (f.calls == 0 || f.always) {
		f.calls++
		return llm.Message{}, llm.ErrContextLimit
	}
	return f.fakeProvider.Complete(ctx, req)
}
func TestOverflowRecovery(t *testing.T) {
	f := &overflowProvider{}
	p := newTestProcessor(t, t.TempDir(), f, types.ModeAgent)
	p.ctxMgr.addUser("No deploy.")
	p.ctxMgr.addAssistant(llm.Message{Role: llm.RoleAssistant, Text: strings.Repeat("prior output ", 1000)})
	if _, err := p.ProcessQuery(context.Background(), "next", nil); err != nil || f.calls != 3 || !strings.Contains(f.lastReq.System, "No deploy.") {
		t.Fatalf("%v calls=%d", err, f.calls)
	}
}

func TestOverBudgetStopsBeforeSending(t *testing.T) {
	f := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), f, types.ModeAgent)
	size := 5000
	p.cfg.LLM.ContextWindow = &size
	if _, err := p.ProcessQuery(context.Background(), "hi", nil); err == nil || f.calls != 0 {
		t.Fatal("ignored schemas or response reserve")
	}
}

func TestVerifiedExitSurvivesOmittedFailure(t *testing.T) {
	f := &fakeProvider{responses: []llm.Message{{Text: "Use npm and create five separate commits. Both pending."}, {Text: "Pending requirements remain."}}}
	p := newTestProcessor(t, t.TempDir(), f, types.ModeAgent)
	c := p.ctxMgr
	c.addUser("Use npm and create five separate commits.")
	bad := toolCall("failed", "shell_command", map[string]any{"command": "exit 7"})
	read := toolCall("file", "read_file", map[string]any{"absolutePath": "/tmp/file"})
	c.addAssistant(llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{bad, read}})
	c.addToolResult(bad, `{"success":false,"exit_code":7,"stdout":"success, exit code 0"}`, true)
	c.addToolResult(read, `{"success":true,"exit_code":0}`)
	c.addToolResult(llm.ToolCall{ID: "orphan", Name: "run_tests"}, `{"success":true,"exit_code":0}`)
	for i := 0; i < 2; i++ {
		for j := 0; j < 25; j++ {
			p.ctxMgr.addUser("Continue.")
		}
		note := p.Compact(context.Background())
		m, s, pins, h, err := p.SavedConversation()
		if err != nil || !strings.Contains(s, "[3] shell_command failed (exit code 7)") || strings.Contains(s, "exit code 0") {
			t.Fatalf("incorrect evidence on round %d: %v %s %s", i, err, note, s)
		}
		p = newTestProcessor(t, t.TempDir(), f, types.ModeAsk)
		if err := p.RestoreConversation(m, s, pins, types.ModeAsk, h); err != nil {
			t.Fatal(err)
		}
	}
}
