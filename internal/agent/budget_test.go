package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestTinyHistoryDoesNotSpendSummaryCall(t *testing.T) {
	f := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), f, types.ModeAgent)
	for i := 0; i < 38; i++ {
		p.ctxMgr.addUser("go")
	}
	if _, err := p.ProcessQuery(context.Background(), "finish", nil); err != nil {
		t.Fatal(err)
	}
	if f.calls != 1 {
		t.Fatalf("40 tiny messages caused %d requests", f.calls)
	}
}

func TestLargeReadsPreserveFirstInstruction(t *testing.T) {
	for _, single := range []bool{false, true} {
		f := &fakeProvider{}
		p := newTestProcessor(t, t.TempDir(), f, types.ModeAgent)
		c := p.ctxMgr
		c.addUser("Use npm. Do not push.")
		for i := 0; i < 12; i++ {
			if i > 0 && !single {
				c.addUser("read next")
			}
			call := toolCall(string(rune('a'+i)), "read_file", map[string]any{"absolutePath": "/tmp/demo.go"})
			c.addAssistant(llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}})
			c.addToolResult(call, strings.Repeat("a", 49152))
		}
		if _, err := p.ProcessQuery(context.Background(), "finish", nil); err != nil {
			t.Fatal(err)
		}
		req := f.lastReq
		if len(req.Messages) == 0 || !strings.Contains(req.Messages[0].Text, "Do not push.") {
			t.Errorf("single turn %t: first instruction omitted", single)
		}
		n := estimateTokens(req.System)
		for _, m := range req.Messages {
			n += messageTokens(m)
		}
		if n > c.maxTokens || len(req.Messages) < 25 {
			t.Errorf("window omitted calls or exceeded limit: %d messages %d tokens", len(req.Messages), n)
		}
		if len(c.snapshotMessages()[2].Text) != 49152 {
			t.Fatal("request mask changed stored result")
		}
	}
}
