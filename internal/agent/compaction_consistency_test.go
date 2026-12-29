package agent

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestCompactionRejectsContradictorySummary(t *testing.T) {
	const bad = "## User requirements and constraints\n- Use **npm**.\n- Create **five separate commits**.\n## Active and blocked work\n- Original requirements and the two pending requirements are unspecified, blocking a reliable continuation.\n## Verification\n- A shell command returned exit code 7."
	provider := &fakeProvider{responses: []llm.Message{{Text: bad}, {Text: bad}}}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	p.ctxMgr.addUser("Use npm. Create five separate commits. Both requirements remain pending.")
	p.ctxMgr.addAssistant(llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("test", "shell_command", map[string]any{"command": "exit 7"})}})
	p.ctxMgr.addToolResult(llm.ToolCall{ID: "test", Name: "shell_command"}, `{"success":false,"exit_code":7}`)
	for i := 0; i < 24; i++ {
		p.ctxMgr.addUser("Continue within the original requirements.")
	}
	p.ctxMgr.summary = "Still pending: npm and five commits."
	before := p.ctxMgr.snapshotMessages()
	note := p.Compact(context.Background())
	if provider.calls != 2 || !strings.Contains(note, "History unchanged") || p.ctxMgr.currentSummary() != "Still pending: npm and five commits." {
		t.Fatalf("attempts=%d note=%q prior=%q", provider.calls, note, p.ctxMgr.currentSummary())
	}
	if !reflect.DeepEqual(p.ctxMgr.snapshotMessages(), before) {
		t.Fatal("failed compaction discarded original evidence")
	}
}

func TestCompactionCorrection(t *testing.T) {
	const valid = "The feature to implement is unspecified. Use npm and create five separate commits. Both are pending."
	for _, claim := range []string{
		"The transcript does not identify those requirements.",
		"The original requirements are not provided here.",
		"The transcript does not identify what those two requirements are.",
		"The two pending requirements are not present in this transcript.",
		"Work cannot be meaningfully assessed without the missing original requirements.",
		"Recover the original requirements, including the two still-pending items.",
		"No user requirements were specified.",
		"The **pending requirements**   are\n**unknown**.",
		"The constraints aren't specified.",
	} {
		t.Run(claim, func(t *testing.T) {
			provider := &fakeProvider{responses: []llm.Message{
				{Text: "Use npm. Create five commits. " + claim, Usage: llm.Usage{Input: 11, Output: 3}},
				{Text: valid, Usage: llm.Usage{Input: 12, Output: 7}},
			}}
			p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
			p.ctxMgr.addUser("Use npm and make five commits.")
			for i := 0; i < 40; i++ {
				// Give the retained tail enough tokens to exercise automatic compaction.
				if i >= 20 {
					p.ctxMgr.addUser(strings.Repeat("Continue. ", 1250))
				} else {
					p.ctxMgr.addUser("Continue.")
				}
			}
			note := p.summarize(context.Background())
			if provider.calls != 2 || p.ctxMgr.currentSummary() != valid || len(p.ctxMgr.snapshotMessages()) != keepRecentMessages {
				t.Fatalf("summary correction failed: %s", note)
			}
			req := provider.lastReq
			if !strings.Contains(req.System, compactionCorrection) || !strings.Contains(req.Messages[0].Text, "Use npm and make five commits.") || strings.Contains(req.Messages[0].Text, claim) {
				t.Fatal("repair must use original evidence without the rejected claim")
			}
			if p.totalUsage.Input != 23 || p.totalUsage.Output != 10 || p.lastUsage.Input != 0 {
				t.Fatal("incorrect compaction usage")
			}
		})
	}
}

func TestCompactionAcceptsSpecificUnknowns(t *testing.T) {
	const good = "Use pnpm. Both constraints remain pending. The deployment requirements are unspecified. No constraints are missing. No commits were made."
	provider := &fakeProvider{responses: []llm.Message{{Text: good}}}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	for i := 0; i < 25; i++ {
		p.ctxMgr.addUser("Use pnpm. Keep separate commits.")
	}
	p.Compact(context.Background())
	if provider.calls != 1 || p.ctxMgr.currentSummary() != good {
		t.Fatal("valid summary should not require a retry")
	}
}

func TestCompactionStaleInput(t *testing.T) {
	c := &contextManager{}
	for i := 0; i < 25; i++ {
		c.addUser("first session")
	}
	first := c.summaryInput()
	c.addUser("a new instruction")
	if c.applySummary(first, "stale") {
		t.Fatal("discarded a newer turn")
	}
	second := c.summaryInput()
	c.restore(c.snapshotMessages(), "another session", nil)
	if c.applySummary(second, "stale") || c.currentSummary() != "another session" {
		t.Fatal("overwrote a restored session of the same length")
	}
}

func TestCompactionBudgetKeepsWholeTurns(t *testing.T) {
	c := &contextManager{}
	c.addUser("Use npm.")
	c.addUser("Do not deploy.")
	c.addToolResult(llm.ToolCall{ID: "id", Name: "shell_command"}, strings.Repeat("a", 2000))
	for i := 0; i < keepRecentMessages; i++ {
		c.addUser("recent")
	}
	in := c.summaryInput()
	transcript := in.transcript(100)
	if !strings.Contains(transcript, "Use npm.") || strings.Contains(transcript, "deploy") || !c.applySummary(in, "Use npm.") || c.messages[0].Text != "Do not deploy." || c.messages[1].ToolCallID != "id" {
		t.Fatal("compacted a partial turn")
	}
}

func TestCompactionTruncatesValidJSON(t *testing.T) {
	m := llm.Message{Role: llm.RoleTool, Text: "start " + strings.Repeat("界", 8000) + " exit 7", ToolCallID: "call-2"}
	line := summaryLine(m)
	var got llm.Message
	if !utf8.ValidString(line) || json.Unmarshal([]byte(line), &got) != nil || strings.Contains(got.Text, "�") || !strings.HasPrefix(got.Text, "start") || !strings.HasSuffix(got.Text, "exit 7") || got.ToolCallID != m.ToolCallID {
		t.Fatal("truncation damaged evidence")
	}
}

func TestCompactionNoCompleteTurn(t *testing.T) {
	provider := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	p.ctxMgr.addUser("one long turn")
	for i := 0; i < 40; i++ {
		p.ctxMgr.addAssistant(llm.Message{Role: llm.RoleAssistant, Text: "working"})
	}
	p.Compact(context.Background())
	if provider.calls != 0 || len(p.ctxMgr.snapshotMessages()) != 41 {
		t.Fatal("called the provider without a safe trim point")
	}
}

func TestCompactionInvalidResponse(t *testing.T) {
	for _, reply := range []llm.Message{{Text: "   "}, {Text: "run this", ToolCalls: []llm.ToolCall{{Name: "shell_command"}}}} {
		provider := &fakeProvider{responses: []llm.Message{reply}}
		p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
		for i := 0; i < 25; i++ {
			p.ctxMgr.addUser("Keep these instructions.")
		}
		note := p.Compact(context.Background())
		if provider.calls != 1 || !strings.Contains(note, "History unchanged") || p.ctxMgr.currentSummary() != "" || len(p.ctxMgr.snapshotMessages()) != 25 {
			t.Fatal("unexpected response discarded history")
		}
	}
}

func TestCompactionOversizeFirstTurn(t *testing.T) {
	provider := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	p.ctxMgr.addUser(strings.Repeat("a", summaryInputBudget*4+1))
	for i := 0; i < keepRecentMessages; i++ {
		p.ctxMgr.addUser("Continue.")
	}
	note := p.Compact(context.Background())
	if provider.calls != 0 || !strings.Contains(note, "exceeds") || len(p.ctxMgr.snapshotMessages()) != keepRecentMessages+1 {
		t.Fatal("oversize user turn was discarded")
	}
}

func TestCompactionCancelled(t *testing.T) {
	provider := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), provider, types.ModeAgent)
	for i := 0; i < 25; i++ {
		p.ctxMgr.addUser("Use npm.")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	note := p.Compact(ctx)
	if provider.calls != 0 || !strings.Contains(note, "cancelled") || len(p.ctxMgr.snapshotMessages()) != 25 {
		t.Fatal("cancelled request changed history")
	}
}
