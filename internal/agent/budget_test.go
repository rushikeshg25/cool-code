package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
)

func TestTinyHistoryDoesNotSpendSummaryCall(t *testing.T) {
	f := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), f)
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
		p := newTestProcessor(t, t.TempDir(), f)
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

func TestRequestBudgetMatchesSerializedMenu(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), nil)
	check := func(defs []llm.ToolDef) {
		t.Helper()
		raw, err := json.Marshal(defs)
		if err != nil {
			t.Fatal(err)
		}
		want := estimateTokens(string(raw)) + 16 + len(defs)*8
		if got := requestSize(llm.Request{Tools: defs}); got != want {
			t.Fatalf("budget %d, want %d", got, want)
		}
	}
	check(nil)
	check([]llm.ToolDef{})
	check(p.availableTools())
	check(subagentToolDefs)
	check([]llm.ToolDef{openBrowserDef, discoveryDef})
	p.ToolMenu("compact")
	check(p.availableTools())
	p.discover(json.RawMessage(`{"query":"history"}`))
	check(p.availableTools())
	p.Permissions([]string{"deny", "read_file"})
	check(p.availableTools())
}

func TestRepeatedReadOnlyChangesRequest(t *testing.T) {
	text := strings.Repeat("line\n", 512)
	c := &contextManager{}
	c.addUser("inspect")
	add := func(id, name, content string, failed bool) {
		call := toolCall(id, name, map[string]any{"absolutePath": "/project/source.go"})
		c.addAssistant(llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}})
		c.addToolResult(call, content, failed)
	}
	add("a", "read_file", text, false)
	add("b", "read_file", text, false)
	add("c", "read_file", text+"changed", false)
	add("d", "read_file", text, true)
	add("e", "run_tests", text, false)
	add("f", "shell_command", text, false)
	add("g", "grep", text, false)
	req := llm.Request{Messages: c.snapshotMessages()}
	size := trimReads(&req, 64000)
	if size != requestSize(req) || len(req.Messages) != len(c.messages) {
		t.Fatal("lost result or incorrect budget")
	}
	for i, m := range req.Messages {
		if i == 4 {
			if !strings.Contains(m.Text, "identical") || m.ToolCallID != "b" || c.messages[i].Text != text {
				t.Fatal("lost duplicate reference or changed history")
			}
		} else if m.Text != c.messages[i].Text {
			t.Fatalf("changed message %d", i)
		}
	}
}

func TestRepeatedReadFitsWithoutDanglingReference(t *testing.T) {
	text := strings.Repeat("一", 2400)
	req := llm.Request{}
	for i := range 5 {
		req.Messages = append(req.Messages, llm.Message{Role: llm.RoleTool, ToolName: "read_file", ToolCallID: fmt.Sprint(i), Text: text})
	}
	size := trimReads(&req, 2100)
	if size != requestSize(req) || size > 2100 {
		t.Fatalf("wrong request size %d", size)
	}
	full := 0
	for _, m := range req.Messages {
		if m.Text == text {
			full++
		}
	}
	if full != 1 {
		t.Fatal("no complete copy for identical results")
	}
}

func TestRepeatReadsAvoidAutomaticSummary(t *testing.T) {
	f := &fakeProvider{}
	p := newTestProcessor(t, t.TempDir(), f)
	for i := range 20 {
		p.ctxMgr.addUser("verify again")
		call := toolCall(fmt.Sprint(i), "read_file", map[string]any{"path": "source.go"})
		p.ctxMgr.addAssistant(llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}})
		p.ctxMgr.addToolResult(call, strings.Repeat("line\n", 3000))
	}
	if note := p.summarize(t.Context()); note != "" || f.calls != 0 {
		t.Fatalf("unnecessary summary of repeated reads: %s", note)
	}
}
