package tui

import (
	"github.com/rushikeshg25/cool-code/internal/session"
	"strings"
	"testing"
)

func TestSessionPersistenceErrors(t *testing.T) {
	m := newTestModel(t)
	m.persist()
	if session.Load(m.sessionID) == nil {
		t.Fatal("session not saved")
	}
	m.sessionID = "bad-id"
	m.persist()
	if !strings.Contains(m.history[len(m.history)-1].raw, "Session was not saved") {
		t.Fatal("save error hidden")
	}
}

func TestContextAndControls(t *testing.T) {
	m := newTestModel(t)
	for command, want := range map[string]string{"/compact preview": "Nothing to compact", "/context": "output reserved", "/permissions deny git_commit": "git_commit · deny", "/checkpoint": "No structured edit", "/checks off": "checks off"} {
		m.dispatchCommand(command)
		if got := m.history[len(m.history)-1].raw; !strings.Contains(got, want) {
			t.Fatalf("%s got %q", command, got)
		}
	}
}
