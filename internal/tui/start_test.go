package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestStartOffersEditablePromptForCurrentMode(t *testing.T) {
	for _, mode := range []types.AgentMode{types.ModeAsk, types.ModePlan, types.ModeAgent} {
		m := newTestModel(t)
		m.proc.SetMode(mode)
		m.mode = mode
		if !strings.Contains(ansi.Strip(m.View()), starterPrompt(mode)) {
			t.Fatalf("missing example for %s:\n%s", mode, m.View())
		}
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" more")})
		if m.ti.Value() != starterPrompt(mode)+" more" || m.processing || len(m.history) != 0 {
			t.Fatal("Tab should insert an editable draft without starting a turn")
		}
		if strings.Contains(m.View(), "Insert this prompt") {
			t.Fatal("start screen remained over the draft")
		}
	}
}

func TestDisconnectedStartKeepsDraftThroughSetup(t *testing.T) {
	m := newTestModel(t)
	t.Setenv("GOOGLE_GENERATIVE_AI_API_KEY", "")
	t.Setenv("COOLCODE_API_KEY", "")
	proc, err := agent.New(m.rootDir, config.Default(), agent.Options{AllowMissingKey: true})
	if err != nil {
		t.Fatal(err)
	}
	defer proc.Close()
	m.proc = proc
	if view := m.View(); !strings.Contains(view, "/connect") || !strings.Contains(view, "GOOGLE_GENERATIVE_AI_API_KEY") {
		t.Fatalf("missing setup hints:\n%s", view)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.connectMenu {
		t.Fatal("Enter did not open provider selection")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = typeLine(t, m, "Explain this repo")
	if !m.connectMenu || m.ti.Value() != "Explain this repo" || m.processing {
		t.Fatal("disconnected prompt was lost")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	m = typeLine(t, m, "fake-key-for-local-test")
	if !proc.Connected() || m.processing || m.ti.Value() != "Explain this repo" || proc.GetStatus().MessageCount != 0 {
		t.Fatal("setup did not leave the draft ready for review")
	}
	if strings.Contains(m.View(), "fake-key-for-local-test") {
		t.Fatal("provider key visible in the transcript")
	}
}
