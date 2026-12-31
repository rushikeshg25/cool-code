package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rushikeshg25/cool-code/internal/llm"
)

func TestSearchOpensSavedReply(t *testing.T) {
	m := newTestModel(t)
	msgs := []llm.Message{{Role: llm.RoleUser, Text: "title"}, {Role: llm.RoleAssistant, Text: "needle"}}
	for range 90 {
		msgs = append(msgs, llm.Message{Role: llm.RoleUser, Text: "later"})
	}
	id := saveTestChat(t, m.rootDir, 1, msgs...)
	_, cmd := m.dispatchCommand("/sessions --text NEEDLE")
	if cmd == nil {
		t.Fatal("no background search")
	}
	result := cmd()
	m.Update(result)
	if !strings.Contains(m.renderSessionPicker(), "needle") {
		t.Fatal("missing preview")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.sessionID != id || m.followOutput || !strings.Contains(m.vp.View(), "needle") {
		t.Fatalf("didn't reveal reply: %s", m.vp.View())
	}
	m.Update(result)
	if m.picker != nil {
		t.Fatal("stale search reopened")
	}
}
