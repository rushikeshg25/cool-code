package tui

import (
	"strings"
	"testing"
)

func TestHarnessCommandsStayLocal(t *testing.T) {
	m := newTestModel(t)
	m = typeLine(t, m, "/tools compact")
	if !strings.Contains(lastSystemEntry(m), "tool_search") {
		t.Fatal("compact menu missing")
	}
	m = typeLine(t, m, "/tools all")
	if !strings.Contains(lastSystemEntry(m), "git_history") {
		t.Fatal("full menu missing")
	}
	m.processing = true
	for _, cmd := range []string{"/tools compact", "/image private.png describe", "/review staged"} {
		m = typeLine(t, m, cmd)
		if m.proc.PendingMessageCount() != 0 {
			t.Fatalf("queued local command %s", cmd)
		}
	}
}
