package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestExplicitSelectionKeepsDraft(t *testing.T) {
	m := newTestModel(t)
	if err := os.WriteFile(filepath.Join(m.rootDir, "a b"), []byte("top\nsecond"), 0600); err != nil {
		t.Fatal(err)
	}
	m.setInput("explain\n@a b#2-2")
	if len(m.selections) != 0 {
		t.Fatal("implicit selection")
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlG})
	if m.ti.Value() != "explain" || !strings.Contains(m.renderInputRegion(), "second") {
		t.Fatal(m.renderInputRegion())
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlG})
	if m.ti.Value() != "explain" || len(m.selections) != 0 {
		t.Fatal("lost draft")
	}
	m.dispatchCommand("/attach @a b#2-2")
	m.processing = true
	m.submit()
	if m.pendingAttachment == nil || m.proc.PendingMessageCount() != 0 {
		t.Fatal("selection delivered as plain text")
	}
	m.proc.Permissions([]string{"deny", "read_file"})
	if _, err := m.proc.VerifySelections(t.Context(), m.pendingAttachment.lines); err == nil {
		t.Fatal("permissions ignored")
	}
}
