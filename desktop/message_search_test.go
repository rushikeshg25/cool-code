package main

import (
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/session"
	"testing"
)

func TestSearchBeforeFirstHistoryPage(t *testing.T) {
	w, b := testWorkspace(t)
	var msgs []llm.Message
	for range 80 {
		msgs = append(msgs, llm.Message{Role: llm.RoleUser, Text: "title"}, llm.Message{Role: llm.RoleAssistant, Text: "reply"})
	}
	msgs[5].Text = "older answer"
	w.active.proc.Restore(msgs, "", nil)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	s, _ := keyboard(t)
	b.emit = s.receive
	s.root = w.root
	s.info = w.info()
	s.bar.messages = &messageSearch{}
	s.receive(event{kind: "matches", search: &messageSearch{}, hit: &session.MessageHit{}})
	if len(s.filteredThreads()) != 0 {
		t.Fatal("obsolete results visible")
	}
	_, err := session.SearchMessages(t.Context(), w.root, "older answer", nil, func(h session.MessageHit) {
		s.receive(event{kind: "matches", search: s.bar.messages, hit: &h})
	})
	if err != nil || len(s.filteredThreads()) != 1 {
		t.Fatal(err)
	}
	s.searching = true
	s.chooseThread(s.filteredThreads()[0])
	if err := w.run(t.Context(), s.current, b); err != nil {
		t.Fatal(err)
	}
	state := w.info()
	s.receive(event{kind: "done", state: &state})
	if s.follow || s.history.Position.First != 5 || s.messages[5].body != "older answer" {
		t.Fatal(s.history.Position, len(s.messages))
	}
}
