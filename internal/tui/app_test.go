package tui

import (
	"os"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/session"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/config"
)

// newTestModel builds a model backed by a real processor. A fake API key lets
// agent.New succeed without any network calls (slash commands never hit the LLM).
func newTestModel(t *testing.T) *model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GOOGLE_GENERATIVE_AI_API_KEY", "fake-key")
	root := t.TempDir()
	proc, err := agent.New(root, config.Default(), agent.Options{})
	if err != nil {
		t.Fatalf("agent.New: %v", err)
	}
	m := newModel(proc, root, "test", false, session.NewID())
	// Simulate an initial resize so the viewport is ready.
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return updated.(*model)
}

func typeLine(t *testing.T, m *model, line string) *model {
	t.Helper()
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(line)})
	m = updated.(*model)
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(*model)
	_ = cmd
	return m
}

func TestTypingUpdatesInput(t *testing.T) {
	m := newTestModel(t)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("hello")})
	m = updated.(*model)
	if m.ti.Value() != "hello" {
		t.Fatalf("input value = %q, want hello", m.ti.Value())
	}
}

func TestRetiredCommandsStayLocal(t *testing.T) {
	for _, command := range []string{"/mode", "/plan", "/ask", "/agent", "/impl", "/MODE plan", "/plan explain"} {
		t.Run(command, func(t *testing.T) {
			m := typeLine(t, newTestModel(t), "/permissions deny edit_file")
			for _, busy := range []bool{false, true} {
				m.processing = busy
				before := len(m.history)
				m = typeLine(t, m, command)
				if m.picker != nil || m.processing != busy || m.proc.PendingMessageCount() != 0 || m.proc.Rule("edit_file") != "deny" {
					t.Fatalf("%q affected the session (busy=%v, picker=%v)", command, busy, m.picker != nil)
				}
				if len(m.history) != before+1 || !strings.Contains(m.history[before].raw, "removed") {
					t.Fatalf("%q should explain the removal immediately (busy=%v)", command, busy)
				}
			}
			m.setInput(command)
			m.sendQueuedNow()
			if m.proc.PendingMessageCount() != 0 || len(m.sendNowMessages) != 0 || m.cancelling {
				t.Fatal("send now forwarded a retired command or interrupted the turn")
			}
		})
	}
}

func TestModelStillOpensFromComposer(t *testing.T) {
	for _, text := range []string{"/model", "/mod"} {
		m := typeLine(t, newTestModel(t), text)
		if m.picker == nil || m.picker.kind != "model" {
			t.Fatalf("%q should open the model picker", text)
		}
	}
}

func TestSlashHelpAppendsHistory(t *testing.T) {
	m := newTestModel(t)
	m = typeLine(t, m, "/help")
	var parts []string
	for _, e := range m.history {
		parts = append(parts, e.rendered)
	}
	joined := strings.Join(parts, "\n")
	if !strings.Contains(joined, "/context") || !strings.Contains(joined, "/install-skill") {
		t.Fatalf("help output missing commands:\n%s", joined)
	}
}

func TestSlashPin(t *testing.T) {
	m := newTestModel(t)
	file := m.rootDir + "/note.txt"
	if err := os.WriteFile(file, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	m = typeLine(t, m, "/pin note.txt")
	if len(m.proc.PinnedFiles()) != 1 {
		t.Fatalf("expected 1 pinned file, got %v", m.proc.PinnedFiles())
	}
}

func TestShiftTabDoesNotChangePermissions(t *testing.T) {
	m := typeLine(t, newTestModel(t), "/permissions deny edit_file")
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.proc.Rule("edit_file") != "deny" || m.processing {
		t.Fatal("Shift+Tab affected the session")
	}
}

func TestSlashEffortUpdatesProviderAndProjectConfig(t *testing.T) {
	m := newTestModel(t)
	m = typeLine(t, m, "/effort high")
	if got := m.proc.GetStatus().Effort; got != "high" {
		t.Fatalf("processor effort = %q", got)
	}
	cfg := config.Load(m.rootDir)
	if cfg.LLM.ReasoningEffort != "high" {
		t.Fatalf("saved effort = %q", cfg.LLM.ReasoningEffort)
	}
	if !strings.Contains(lastSystemEntry(m), "HIGH") {
		t.Fatalf("effort confirmation = %q", lastSystemEntry(m))
	}
}

func TestExitQuits(t *testing.T) {
	for _, input := range []string{"/exit", "/quit", "/QuIt"} {
		m := newTestModel(t)
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(input)})
		_, cmd := updated.(*model).Update(tea.KeyMsg{Type: tea.KeyEnter})
		if cmd == nil {
			t.Fatalf("%s did not return a command", input)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("expected tea.QuitMsg from %s", input)
		}
	}
}

func TestExitAliasIsHidden(t *testing.T) {
	m := newTestModel(t)
	if got := matchCommands("/ex"); len(got) != 1 || got[0].name != "/exit" {
		t.Fatalf("exit suggestions = %v", got)
	}
	for _, cmd := range matchCommands("/") {
		if cmd.name == "/quit" {
			t.Fatal("hidden alias suggested in the command list")
		}
	}
	help := m.helpText()
	if strings.Contains(help, "/quit") || strings.Count(help, "/exit") != 1 {
		t.Fatalf("expected a single visible exit command in help: %s", help)
	}
}

func TestExitAliasStaysLocalDuringTurn(t *testing.T) {
	for _, key := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyRunes, Runes: []rune{'s'}, Alt: true}} {
		m := newTestModel(t)
		m.processing = true
		m.ti.SetValue("/QuIt")
		_, cmd := m.Update(key)
		if cmd != nil || m.proc.PendingMessageCount() != 0 || len(m.sendNowMessages) != 0 || m.cancelling || !m.processing {
			t.Fatalf("%s sent or cancelled the turn for a local alias", key.String())
		}
	}
}

func TestCommandSuggestions(t *testing.T) {
	m := newTestModel(t)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/mo")})
	m = updated.(*model)
	if len(m.suggestions) == 0 {
		t.Fatal("expected suggestions for /mo")
	}
	found := false
	for _, s := range m.suggestions {
		if s.name == "/model" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected /model in suggestions, got %v", m.suggestions)
	}
}
