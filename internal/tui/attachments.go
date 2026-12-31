package tui

import (
	"context"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

type attachedTurn struct {
	text  string
	lines []tools.LineSelection
}

type rejectedSelection struct {
	error
	turn attachedTurn
}

func (m *model) selectLines(ref string) bool {
	if len(m.selections) >= 3 {
		m.appendError("Remove a range first. The limit is three per prompt.")
		return false
	}
	line, err := m.proc.SelectLines(context.Background(), ref)
	if err != nil {
		m.appendError(err.Error())
		return false
	}
	m.selections = append(m.selections, line)
	return true
}

// Ctrl+G acts only on an explicit final-line reference. Normal Enter, paste
// and path completion never resolve a range implicitly.
func (m *model) toggleSelection() {
	value := m.ti.Value()
	start := strings.LastIndexByte(value, '\n') + 1
	ref := strings.TrimSpace(value[start:])
	if strings.HasPrefix(ref, "@") && strings.Contains(ref, "#") {
		if m.selectLines(ref) {
			m.setInput(strings.TrimSuffix(value[:start], "\n"))
			m.ti.CursorEnd()
		}
	} else if n := len(m.selections); n > 0 {
		m.selections = m.selections[:n-1]
	} else {
		m.appendSystem("Put @path#20-45 on the last line and press Ctrl+G to preview it.")
	}
}

func (m *model) selectionPreview() string {
	var rows []string
	for _, line := range m.selections {
		rows = append(rows, m.truncateToWidth(line.Label()), m.truncateToWidth(security.SanitizeLine(line.Text)))
	}
	rows = append(rows, "Ctrl+G removes the last range")
	return subtleStyle.Render(strings.Join(rows, "\n"))
}

func (m *model) runAttached(t attachedTurn) (tea.Model, tea.Cmd) {
	proc, br := m.proc, m.bridge
	return m.runTurn(t.text, func(ctx context.Context) (string, error) {
		extra, err := proc.VerifySelections(ctx, t.lines)
		if err != nil {
			return "", rejectedSelection{err, t}
		}
		return proc.ProcessWithContext(ctx, t.text, br, extra)
	})
}

func (m *model) restoreAttached(t attachedTurn) {
	if m.ti.Value() == "" && len(m.selections) == 0 {
		m.setInput(t.text)
		m.selections = t.lines
		return
	}
	// Keep the new draft intact. Never deliver this old turn automatically.
	m.appendSystem("Unsent follow-up · " + security.Redact(t.text) + " · recall with Up and reselect the lines.")
}
