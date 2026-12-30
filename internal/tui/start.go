package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
)

func (m *model) showStart() bool {
	return len(m.history) == 0 && !m.processing && !m.hasOverlay() && !m.hasSidebarContent() &&
		m.ti.Value() == "" && m.proc.GetStatus().MessageCount == 0
}

const starterPrompt = "Find the test command and run the smallest relevant suite."

// The start screen is transient. It never becomes part of the transcript.
func (m *model) renderStart(l layout) string {
	heading := "Ask a question or describe a change"
	detail := starterPrompt
	action := "Tab            Insert this prompt"
	if !m.proc.Connected() {
		heading = "Connect a provider"
		detail = "Use /connect to choose a provider and enter your API key."
		if missing, ok := m.proc.SetupError().(*llm.MissingKeyError); ok {
			detail = "Add an API key here or set " + security.SanitizeLine(missing.EnvKey) + "."
		} else if err := m.proc.SetupError(); err != nil {
			detail = security.SanitizeLine(security.Redact(err.Error()))
		}
		action = "Enter          Open /connect"
	}
	width := minInt(66, l.transcriptWidth)
	lines := []string{menuTitle.Render(heading)}
	if l.transcriptHeight >= 5 {
		lines = append(lines, "", menuNorm.Render(ansi.Wrap(detail, width, " ")))
	}
	lines = append(lines, promptGlyph.Render(action))
	if l.transcriptHeight >= 8 {
		lines = append(lines, "", subtleStyle.Render("/sessions      Resume a chat"))
	}
	if l.transcriptHeight >= 10 && m.proc.Connected() {
		lines = append(lines, subtleStyle.Render("/permissions   Check approvals"))
		if m.supportsEffort() {
			lines = append(lines, subtleStyle.Render("/effort        Adjust reasoning"))
		}
	}
	rows := strings.Split(strings.Join(lines, "\n"), "\n")
	for i, row := range rows {
		rows[i] = truncate(row, width)
	}
	content := lipgloss.JoinVertical(lipgloss.Left, rows[:minInt(len(rows), l.transcriptHeight)]...)
	return lipgloss.Place(l.transcriptWidth, l.transcriptHeight, lipgloss.Center, lipgloss.Center, content)
}
