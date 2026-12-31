package main

import (
	"os"
	"strings"
	"testing"

	"gioui.org/io/key"
	"github.com/rushikeshg25/cool-code/internal/session"
)

func TestBudgetPanelUnpinsAndRefreshesLocally(t *testing.T) {
	w, b := testWorkspace(t)
	path := w.path("notes.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("project details ", 100)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := w.active.proc.PinFile(path); err != nil {
		t.Fatal(err)
	}
	s, press := keyboard(t)
	s.info = w.info()
	s.editor.SetText("preserved")
	s.show("Activity")
	b.emit = s.receive
	click := func(id string) {
		t.Helper()
		press(key.NameF10, 0)
		s.buttons[id].Click()
		press(key.NameF10, 0)
		if len(s.jobs) != 1 {
			t.Fatal("request missing", id)
		}
		if err := w.run(t.Context(), (<-s.jobs).req, b); err != nil {
			t.Fatal(err)
		}
		state := w.info()
		s.receive(event{kind: "done", state: &state})
	}
	click("activity-context")
	before := s.budget
	if before == nil || len(before.pins) != 1 || before.Input < before.System+before.Tools || before.OutputReserve == 0 || before.AfterTrim > before.Input {
		t.Fatal(before)
	}
	click("unpin-0")
	if s.budget == nil || s.budget.Input >= before.Input || len(s.budget.pins) > 0 || s.panel != "Activity" || s.editor.Text() != "preserved" || len(s.messages) != 0 {
		t.Fatal("unpin did not update in place", s.budget)
	}
	if data := session.Load(s.active.id); data == nil || len(data.PinnedFiles) > 0 {
		t.Fatal("unpin did not persist")
	}
	if err := w.run(t.Context(), request{action: "budget", value: path}, b); err == nil {
		t.Fatal("accepted stale pin")
	}
}
