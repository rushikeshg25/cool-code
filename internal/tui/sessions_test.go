package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/session"
)

func saveTestChat(t *testing.T, root string, day int, messages ...llm.Message) string {
	t.Helper()
	raw, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	id := session.NewID()
	if err := session.Save(session.Data{
		ID: id, Cwd: root, UpdatedAt: fmt.Sprintf("2026-12-%02dT12:00:00Z", day),
		LegacyMode: "ask", Messages: raw, MessageCount: len(messages),
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSessionsReachOlderChats(t *testing.T) {
	m := newTestModel(t)
	m.sessionID = session.NewID()
	oldest := saveTestChat(t, m.rootDir, 1, llm.Message{Role: llm.RoleUser, Text: "Trace the parser"})
	for day := 2; day <= 11; day++ {
		saveTestChat(t, m.rootDir, day, llm.Message{Role: llm.RoleUser, Text: "Other work"})
	}
	m = typeLine(t, m, "/sessions")
	m.Update(tea.KeyMsg{Type: tea.KeyUp}) // Wrap to the oldest chat.
	if view := m.renderInputRegion(); !strings.Contains(view, oldest[:8]) {
		t.Fatalf("oldest chat missing from the session picker:\n%s", view)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.sessionID != oldest || m.proc.Rule("edit_file") != "deny" {
		t.Fatalf("resumed %s (%s), want %s (deny)", m.sessionID, m.proc.Rule("edit_file"), oldest)
	}
}

func TestSessionPickerFiltersRedactedPreviewsAndResumesMatch(t *testing.T) {
	m := newTestModel(t)
	m.sessionID = session.NewID()
	target := saveTestChat(t, m.rootDir, 1,
		llm.Message{Role: llm.RoleUser, Text: "[SYSTEM: hidden note]"},
		llm.Message{Role: llm.RoleAssistant, Text: "private reply"},
		llm.Message{Role: llm.RoleUser, Text: "Fix Parser 42\x1b]52;c;BAD\x07\npassword=legacy-secret"},
	)
	saveTestChat(t, m.rootDir, 2, llm.Message{Role: llm.RoleUser, Text: "Other work"})
	saveTestChat(t, t.TempDir(), 3, llm.Message{Role: llm.RoleUser, Text: "Fix parser 42 elsewhere"})
	m = typeLine(t, m, "/sessions fix PARSER")
	view := ansi.Strip(m.renderInputRegion())
	for _, want := range []string{"Fix Parser 42", "[REDACTED]", "3 messages", target[:8]} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q:\n%s", want, view)
		}
	}
	for _, bad := range []string{"agent · read only", "hidden note", "private reply", "BAD", "legacy-secret", "Other work", "elsewhere"} {
		if strings.Contains(view, bad) {
			t.Fatalf("unexpected %q:\n%s", bad, view)
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("4")})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("界")})
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.renderInputRegion(), "No matching chats") || m.sessionID == target {
		t.Fatal("empty result selected a chat")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.picker != nil || m.sessionID != target || !strings.Contains(m.View(), "Fix Parser 42") {
		t.Fatal("filtered selection did not restore the matching transcript")
	}
}

func TestSessionPickerShortcutsAndLayout(t *testing.T) {
	m := newTestModel(t)
	m.sessionID = session.NewID()
	target := saveTestChat(t, m.rootDir, 1)
	for i := 2; i <= 6; i++ {
		saveTestChat(t, m.rootDir, i, llm.Message{Role: llm.RoleUser, Text: strings.Repeat("宽🌎", 60)})
	}
	m = typeLine(t, m, "/sessions")
	for _, width := range []int{32, 80, 120} {
		m = resizeModel(t, m, width, 12)
		m.Update(tea.KeyMsg{Type: tea.KeyEnd})
		assertFitsTerminal(t, m.View(), width, 12)
		if view := m.renderInputRegion(); !strings.Contains(view, target[:8]) || !strings.Contains(view, "Untitled chat") {
			t.Fatalf("missing empty session at width %d:\n%s", width, view)
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	for _, r := range target[:8] {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if m.picker == nil || len(m.picker.filtered) != 1 || !strings.Contains(m.renderInputRegion(), target[:8]) {
		t.Fatal("could not search by short ID")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if len(m.picker.filtered) != 6 {
		t.Fatal("clearing the filter did not restore all sessions")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.picker != nil || m.sessionID == target {
		t.Fatal("Escape did not cancel the search")
	}
	m = typeLine(t, m, "/sessions")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("6")})
	if m.sessionID != target {
		t.Fatal("numeric quick selection failed")
	}
}

func TestSessionPickerRechecksDirectoryOnSelection(t *testing.T) {
	m := newTestModel(t)
	m.sessionID = session.NewID()
	id := saveTestChat(t, m.rootDir, 1)
	m = typeLine(t, m, "/sessions")
	if err := session.Save(session.Data{ID: id, Cwd: t.TempDir(), ExtraDirs: []string{t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.sessionID == id || len(m.proc.ExtraDirs()) != 0 || !strings.Contains(m.View(), "different directory") {
		t.Fatal("session changed after listing was not rejected")
	}
}

func TestSessionsSearchStaysLocalDuringTurn(t *testing.T) {
	m := newTestModel(t)
	m.processing = true
	m = typeLine(t, m, "/sessions private query")
	if m.picker != nil || m.proc.PendingMessageCount() != 0 || !strings.Contains(m.View(), "Wait for") {
		t.Fatal("search should be rejected locally during a running turn")
	}
}
