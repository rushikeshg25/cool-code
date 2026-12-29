package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestEditReviewNavigatesWholePatchBeforeOneDecision(t *testing.T) {
	m := resizeModel(t, newTestModel(t), 80, 18)
	patch := "*** Begin Patch\n*** Update File: one.go\n@@\n-old\n+" + strings.Repeat("界", 900) +
		"TAIL\n*** Add File: two.go\n+second\n*** Delete File: gone.go\n*** End Patch"
	reply := make(chan bool, 1)
	m.Update(confirmReqMsg{message: "Apply this edit?", preview: patch, resp: reply})
	check := func(parts ...string) {
		t.Helper()
		view := ansi.Strip(m.View())
		assertFitsTerminal(t, view, m.width, m.height)
		for _, part := range parts {
			if !strings.Contains(view, part) {
				t.Fatalf("missing %q:\n%s", part, view)
			}
		}
	}
	check("File 1/3", "one.go", "+1 -1", "-old", "apply all")
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.confirmOff != m.confirmLimit() {
		t.Fatalf("page offset = %d, page size = %d, rows = %d", m.confirmOff, m.confirmLimit(), len(m.confirmLines()))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	check("TAIL")
	m = resizeModel(t, m, 32, 12)
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	check("TAIL", "+1 -1")
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	check("one.go", "Tab file")
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	check("File 2/3", "+second", "+1 -0")
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	check("File 3/3", "Delete File: gone.go")
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	check("File 2/3", "+second")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true})
	if len(reply) != 0 {
		t.Fatal("navigation or paste approved a patch")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(reply) != 1 || !<-reply || m.edit != nil || m.hasOverlay() {
		t.Fatal("failed to approve and close the whole patch")
	}
}

func TestEditReviewDeclineAndEscapeSafety(t *testing.T) {
	m := newTestModel(t)
	reply := make(chan bool, 1)
	m.Update(confirmReqMsg{message: "Apply this edit?", preview: "New file: x\n+ first\x1b]52;c;unclosed\n+ last", resp: reply})
	if view := m.View(); strings.Contains(view, "\x1b]52") || !strings.Contains(view, "+ last") {
		t.Fatalf("unsafe or incomplete review:\n%s", view)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if len(reply) != 1 || <-reply || m.edit != nil {
		t.Fatal("Escape did not decline the edit")
	}
	m.Update(confirmReqMsg{message: "Run command?", resp: reply})
	if view := m.View(); !strings.Contains(view, "Run command?") || strings.Contains(view, "+ last") {
		t.Fatal("edit state leaked into command confirmation")
	}
}
