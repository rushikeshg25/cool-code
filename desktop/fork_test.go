package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"gioui.org/io/key"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/session"
)

func TestClickForkOnStreamedReply(t *testing.T) {
	w, b := testWorkspace(t)
	s, press := keyboard(t)
	b.emit = func(e event) {
		s.receive(e)
		if e.kind == "delta" && s.messages[s.streamRow-1].fork != nil {
			t.Fatal("incomplete reply was forkable")
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var text []string
		for _, m := range req.Messages {
			if m.Role == "user" || m.Role == "assistant" {
				text = append(text, m.Content)
			}
		}
		if len(text) > 0 && text[len(text)-1] == "new direction" && strings.Join(text, "|") != "first|same answer|new direction" {
			t.Errorf("wrong context sent after fork: %q", text)
		}
		out.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(out, "data: {\"choices\":[{\"delta\":{\"content\":\"same answer\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	t.Setenv("COOLCODE_API_BASE_URL", server.URL+"/v1")
	run := func(r request) {
		t.Helper()
		if err := w.run(t.Context(), r, b); err != nil {
			t.Fatal(err)
		}
	}
	run(request{action: "effort", value: "high"})
	run(request{action: "query", value: "first"})
	run(request{action: "query", value: "second"})
	s.info = w.info()
	original := session.Load(w.active.id)
	s.editor.SetText("source draft")
	press(key.NameF10, 0)
	if s.buttons["fork-response-0"] != nil || s.buttons["fork-response-1"] == nil || s.buttons["fork-response-3"] == nil {
		t.Fatal("expected Fork on both assistant replies only")
	}
	s.buttons["fork-response-1"].Click()
	press(key.NameF10, 0)
	if len(s.jobs) != 1 {
		t.Fatal("click did not dispatch one request")
	}
	job := <-s.jobs
	if job.req.action != "fork" || job.req.fork == nil {
		t.Fatal("missing fork boundary")
	}
	run(job.req)
	state := w.info()
	s.receive(event{kind: "done", state: &state})
	id := s.active.id
	if id == original.ID || !strings.HasPrefix(s.active.title, "Fork · ") || s.editor.Len() != 0 || len(s.messages) != 2 || s.messages[1].fork == nil || s.effort != "high" {
		t.Fatalf("unexpected fork %q, %d rows, effort %q", s.active.title, len(s.messages), s.effort)
	}
	run(request{action: "query", value: "new direction"})
	saved := session.Load(id)
	if saved == nil || saved.MessageCount != 4 || saved.ForkedFrom != original.ID || !strings.HasPrefix(w.active.title, "Fork · ") {
		t.Fatal("continued fork lost its parent or conversation")
	}
	if !reflect.DeepEqual(session.Load(original.ID), original) {
		t.Fatal("fork changed the saved original")
	}
	run(request{action: "open", value: original.ID})
	s.switchDraft(w.active.thread)
	if len(s.messages) != 4 || s.messages[2].body != "second" || s.editor.Text() != "source draft" {
		t.Fatal("source draft or conversation lost")
	}
}

func TestForkEarlierPageThroughToolIntroduction(t *testing.T) {
	w, b := testWorkspace(t)
	var s screen
	b.emit = s.receive
	messages := transcript(900)
	messages[795] = llm.Message{Role: llm.RoleUser, Text: "[SYSTEM: hidden]"}
	messages[796] = llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "one", Name: "glob", Arguments: json.RawMessage(`{}`)}}}
	messages[797] = llm.Message{Role: llm.RoleTool, ToolCallID: "one", ToolName: "glob", Text: "earlier result"}
	messages[798] = llm.Message{Role: llm.RoleAssistant, Text: "checking"}
	messages[799] = llm.Message{Role: llm.RoleUser, Text: "check again"}
	messages[800] = llm.Message{Role: llm.RoleAssistant, Text: "checking", ToolCalls: []llm.ToolCall{{ID: "two", Name: "glob", Arguments: json.RawMessage(`{}`)}}}
	messages[801] = llm.Message{Role: llm.RoleTool, ToolCallID: "two", ToolName: "glob", Text: "later result"}
	original := w.active
	original.proc.Restore(messages, "earlier summary", nil)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	w.history(b, false)
	w.history(b, true)
	var chosen entry
	for i, m := range s.messages {
		if m.body == "check again" {
			chosen = s.messages[i+1]
			break
		}
	}
	if chosen.body != "checking" || chosen.fork == nil || !s.more {
		t.Fatal("missing historical reply")
	}
	if err := w.run(t.Context(), request{action: "fork", fork: chosen.fork}, b); err != nil {
		t.Fatal(err)
	}
	got, summary, _, _ := w.active.proc.Snapshot()
	if len(got) != 801 || summary != "earlier summary" || got[0].Text != "first question" || got[795].Text != "[SYSTEM: hidden]" || len(got[796].ToolCalls) != 1 || got[797].Text != "earlier result" || got[800].Text != "checking" || len(got[800].ToolCalls) != 0 {
		t.Fatalf("wrong conversation at tool boundary, %d messages", len(got))
	}
	src, _, _, _ := original.proc.Snapshot()
	if len(src) != 900 || len(src[800].ToolCalls) != 1 || src[801].Text != "later result" {
		t.Fatal("original lost its tools")
	}
}
