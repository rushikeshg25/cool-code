package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/rushikeshg25/cool-code/internal/app"
	"github.com/rushikeshg25/cool-code/internal/session"
)

func (m *model) forkSession() (tea.Model, tea.Cmd) {
	if m.processing {
		m.appendError("Wait for the running turn to finish before forking.")
		return m, nil
	}
	parent := m.sessionID
	if err := m.saveSession(parent); err != nil {
		m.appendError("Could not save the original chat: " + err.Error())
		return m, nil
	}
	if err := m.proc.CloseBrowser(); err != nil {
		m.appendError("Cannot isolate the new browser session: " + err.Error())
		return m, nil
	}
	child := session.NewID()
	if err := app.SaveThrough(m.proc, child, parent, nil); err != nil {
		m.appendError("Could not create the fork: " + err.Error())
		return m, nil
	}
	m.proc.SetForkedFrom(parent)
	m.proc.ResetSessionControls()
	m.selections = nil
	m.sessionID = child
	m.appendSystem("Forked chat " + parent[:8] + " → " + child[:8] + ". You are now in the copy. Use /sessions to return to the original.")
	return m, nil
}
