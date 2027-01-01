package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
)

// Exercise the same completion boundary the window sees after a thread switch.
func switchTo(s *screen, target thread) {
	s.cancel = func() {}
	s.current = request{action: "open", value: target.id}
	s.receive(event{kind: "history"})
	s.receive(event{kind: "done", state: &info{active: target, connected: true}})
}

func TestDraftSwitch(t *testing.T) {
	s := &screen{}
	s.editor.SetText("typed during startup")
	switchTo(s, thread{id: "fresh"})
	if got := s.editor.Text(); got != "typed during startup" {
		t.Errorf("startup discarded %q", got)
	}
	s.editor.SetText("pending α")
	s.editor.SetCaret(9, 4)
	switchTo(s, thread{id: "old", updated: "saved"})
	if s.editor.Len() != 0 {
		t.Fatal("draft crossed into a saved thread")
	}
	s.editor.SetText("older draft")
	s.editor.SetCaret(6, 6)
	switchTo(s, thread{id: "new"})
	if a, b := s.editor.Selection(); s.editor.Text() != "pending α" || a != 9 || b != 4 {
		t.Errorf("new thread draft %q, selection %d %d", s.editor.Text(), a, b)
	}
	switchTo(s, thread{id: "old", updated: "saved"})
	if a, b := s.editor.Selection(); s.editor.Text() != "older draft" || a != 6 || b != 6 {
		t.Errorf("saved thread draft %q, selection %d %d", s.editor.Text(), a, b)
	}
}

func TestQueueStopAndFailure(t *testing.T) {
	for _, lateSuccess := range []bool{true, false} {
		t.Run(fmt.Sprintf("stopBeforeSuccess=%t", lateSuccess), func(t *testing.T) {
			s := &screen{lifetime: t.Context(), jobs: make(chan job, 2)}
			original := thread{id: "a", updated: "saved"}
			switchTo(s, original)
			s.start(request{action: "query", value: "one"})
			<-s.jobs
			for _, v := range []string{"two", "three"} {
				s.editor.SetText(v)
				s.submit()
			}
			s.editor.SetText("still writing")
			if lateSuccess {
				s.stop()
			}
			s.receive(event{kind: "done", state: &s.info, failed: !lateSuccess})
			if len(s.jobs) != 0 || s.busy() {
				t.Fatal("a stopped turn dispatched another prompt")
			}
			if !slices.Equal(s.queue, []string{"two", "three"}) {
				t.Fatalf("follow-ups lost: %v", s.queue)
			}
			switchTo(s, thread{id: "b", updated: "saved"})
			if len(s.queue) != 0 || len(s.jobs) != 0 {
				t.Fatal("paused prompts followed the user to another thread")
			}
			switchTo(s, original)
			if len(s.jobs) != 0 || len(s.queue) != 2 || s.editor.Text() != "still writing" {
				t.Fatal("queue or draft lost on switch")
			}
		})
	}
}

func transcript(n int) []llm.Message {
	messages := make([]llm.Message, n)
	for i := range messages {
		messages[i] = llm.Message{Role: llm.RoleAssistant, Text: fmt.Sprintf("reply %d", i)}
	}
	messages[0] = llm.Message{Role: llm.RoleUser, Text: "first question"}
	return messages
}

func TestOnlyLatestUnansweredPromptIsMarked(t *testing.T) {
	w, b := testWorkspace(t)
	var s screen
	b.emit = s.receive
	w.active.proc.Restore(transcript(1), "", nil)
	w.history(b, false)
	if len(s.messages) != 1 || !s.messages[0].unanswered || s.messages[0].fork == nil {
		t.Fatalf("expected an editable unanswered prompt: %+v", s.messages)
	}
	// The older page ends with a prompt whose reply is on the latest page.
	w.active.proc.Restore(transcript(76), "", nil)
	w.history(b, false)
	w.history(b, true)
	if len(s.messages) != 76 || s.messages[0].unanswered || s.messages[75].unanswered {
		t.Fatal("a page boundary was mistaken for a missing reply")
	}
}

func TestBoundedHistory(t *testing.T) {
	w, b := testWorkspace(t)
	messages := transcript(900)
	w.active.proc.Restore(messages, "", nil)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	var s screen
	b.emit = s.receive
	if err := w.run(t.Context(), request{action: "open", value: w.active.id}, b); err != nil {
		t.Fatal(err)
	}
	if n := len(s.messages); n > 75 || n == 0 || s.messages[n-1].body != "reply 899" {
		t.Fatalf("opening a long turn rendered %d rows, want at most 75 ending with newest reply", n)
	}
	if err := w.run(t.Context(), request{action: "fork"}, b); err != nil {
		t.Fatal(err)
	}
	all, _, _, _ := w.active.proc.Snapshot()
	if len(all) != 900 || all[0].Text != "first question" {
		t.Fatal("fork dropped unloaded conversation")
	}
}

func TestHistoryBytes(t *testing.T) {
	w, b := testWorkspace(t)
	messages := transcript(50)
	for i := 1; i < len(messages); i++ {
		messages[i].Text = strings.Repeat("x", 32<<10)
	}
	w.active.proc.Restore(messages, "", nil)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	var s screen
	b.emit = s.receive
	if err := w.run(t.Context(), request{action: "open", value: w.active.id}, b); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range s.messages {
		n += len(r.body)
	}
	if n > 1<<20 || n == 0 {
		t.Fatalf("rendered %d bytes in first history page", n)
	}
}

func BenchmarkHistoryOpen(b *testing.B) {
	w, bridge := testWorkspace(b)
	w.active.proc.Restore(transcript(10000), "", nil)
	if err := w.save(); err != nil {
		b.Fatal(err)
	}
	bridge.emit = func(e event) {
		if e.kind == "history" {
			b.ReportMetric(float64(len(e.messages)), "rows/open")
		}
	}
	req := request{action: "open", value: w.active.id}
	b.ReportAllocs()
	for b.Loop() {
		if err := w.run(b.Context(), req, bridge); err != nil {
			b.Fatal(err)
		}
	}
}

func TestResumeQueueInOrder(t *testing.T) {
	s := &screen{lifetime: t.Context(), jobs: make(chan job, 2)}
	switchTo(s, thread{id: "a", updated: "saved"})
	s.paused = true
	s.queue = []string{"first", "second"}
	s.editor.SetText("unsent draft")
	s.editNext()
	if s.editor.Text() != "unsent draft" || len(s.queue) != 2 {
		t.Fatal("edit replaced a draft")
	}
	s.start(request{action: "refresh"})
	<-s.jobs
	s.receive(event{kind: "done", state: &s.info})
	if len(s.jobs) != 0 {
		t.Fatal("refresh sent a held prompt")
	}
	s.sendNext()
	for _, want := range []string{"first", "second"} {
		select {
		case j := <-s.jobs:
			if j.req.action != "query" || j.req.value != want {
				t.Fatalf("wrong dispatch: %+v", j.req)
			}
		default:
			t.Fatalf("missing %q", want)
		}
		s.receive(event{kind: "done", state: &s.info})
	}
	if s.busy() || len(s.queue) > 0 || s.editor.Text() != "unsent draft" {
		t.Fatal("unexpected state after resume")
	}
}

func TestEditQueueHoldsRemainingPrompts(t *testing.T) {
	s := &screen{lifetime: t.Context(), jobs: make(chan job, 2)}
	switchTo(s, thread{id: "a", updated: "saved"})
	s.start(request{action: "query", value: "busy"})
	<-s.jobs
	s.queue = []string{"edit this", "later"}
	s.editNext()
	s.receive(event{kind: "done", state: &s.info})
	if len(s.jobs) > 0 || !s.paused || s.editor.Text() != "edit this" || !slices.Equal(s.queue, []string{"later"}) {
		t.Fatal("later prompt ran while predecessor was being edited")
	}
	s.removeNext()
	if s.paused || len(s.queue) > 0 {
		t.Fatal("empty queue remained paused")
	}
}

func TestPageOrderAfterAppendAndReset(t *testing.T) {
	w, b := testWorkspace(t)
	var s screen
	b.emit = s.receive
	messages := transcript(196)
	messages[170].Text = "[SYSTEM: private reminder]"
	messages[170].Role = llm.RoleUser
	w.active.proc.Restore(messages, "summary", nil)
	w.history(b, false)
	s.editor.SetText("draft")
	s.expanded[0] = true
	s.receive(event{kind: "Cool-Code", text: "more recent"})
	for i := 0; i < 4 && s.more; i++ {
		if err := w.run(t.Context(), request{action: "older"}, b); err != nil {
			t.Fatal(err)
		}
	}
	if s.more || len(s.messages) != 197 || s.messages[0].body != "summary" || s.messages[1].body != "first question" || s.messages[196].body != "more recent" || s.editor.Text() != "draft" || !s.expanded[122] {
		t.Fatalf("page boundary lost state: %d rows, expanded %v", len(s.messages), s.expanded)
	}
	i := 1
	for _, msg := range messages {
		if strings.HasPrefix(msg.Text, "[SYSTEM:") {
			continue
		}
		if s.messages[i].body != msg.Text {
			t.Fatalf("unexpected row %d: %q", i, s.messages[i].body)
		}
		i++
	}
	w.history(b, false)
	w.active.proc.Restore(transcript(2), "replacement", nil)
	if err := w.run(t.Context(), request{action: "older"}, b); err != nil {
		t.Fatal(err)
	}
	if len(s.messages) != 3 || s.messages[0].body != "replacement" || s.more {
		t.Fatal("stale page was spliced into a new transcript")
	}
}

func TestOversizeRowRemainsAccessible(t *testing.T) {
	w, b := testWorkspace(t)
	var s screen
	b.emit = s.receive
	m := transcript(3)
	m[1].Text = strings.Repeat("β", 550000)
	w.active.proc.Restore(m, "", nil)
	w.history(b, false)
	for i := 0; i < 3 && s.more; i++ {
		w.history(b, true)
	}
	if len(s.messages) != 3 || s.more || s.messages[1].body != m[1].Text {
		t.Fatal("large row skipped or page did not advance")
	}
	if got := short(m[1].Text, 5); got != "ββββ…" {
		t.Fatal("invalid preview", got)
	}
}

func TestSelectionAfterEviction(t *testing.T) {
	w, b := testWorkspace(t)
	original := w.active
	for _, r := range []request{{action: "model", provider: fixtureProvider, value: "gpt-5-mini"}, {action: "effort", value: "high"}} {
		if err := w.run(t.Context(), r, b); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := w.run(t.Context(), request{action: "open"}, b); err != nil {
			t.Fatal(err)
		}
		if state := w.info(); state.model != "gpt-5" || state.effort != "" {
			t.Fatalf("new thread inherited choices: %s %s", state.model, state.effort)
		}
		if err := w.save(); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.run(t.Context(), request{action: "open", value: original.id[:8]}, b); err != nil {
		t.Fatal(err)
	}
	state := w.info()
	if w.active == original || state.model != "gpt-5-mini" || state.effort != "high" || state.provider != fixtureProvider {
		t.Fatalf("lost a thread's selection after eviction: %s %s %s", state.provider, state.model, state.effort)
	}
	fresh := &workspace{root: w.root}
	defer fresh.close()
	if err := fresh.open(original.id); err != nil {
		t.Fatal(err)
	}
	if next := fresh.info(); next.model != "gpt-5" || next.effort != "" {
		t.Fatal("transient choices leaked into another window")
	}
}

func TestResumeDraftKeepsExplicitChoice(t *testing.T) {
	w, b := testWorkspace(t)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	saved := w.active.id
	s := &screen{lifetime: t.Context(), jobs: make(chan job, 1), info: w.info()}
	b.emit = s.receive
	run := func(r request) {
		t.Helper()
		s.start(r)
		j := <-s.jobs
		if err := w.run(j.ctx, j.req, b); err != nil {
			t.Fatal(err)
		}
		state := w.info()
		s.receive(event{kind: "done", state: &state})
	}
	run(request{action: "open"})
	run(request{action: "effort", value: "high"})
	s.editor.SetText("use my chosen model")
	run(request{action: "open", value: saved})
	if s.effort != "" || s.editor.Len() != 0 {
		t.Fatal("choices escaped the draft")
	}
	run(request{action: "open"})
	if s.effort != "high" || s.editor.Text() != "use my chosen model" {
		t.Fatal("draft lost its explicit choice")
	}
	s.editor.SetText("")
	run(request{action: "open"})
	if s.effort != "" {
		t.Fatal("empty new thread inherited a discarded choice")
	}
}
