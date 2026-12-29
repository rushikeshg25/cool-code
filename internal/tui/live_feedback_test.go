package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestRulesAndStableTranscript(t *testing.T) {
	m := resizeModel(t, newTestModel(t), 108, 40)
	m = typeLine(t, m, "/impl")
	for _, name := range []string{"edit_file", "new_file", "apply_patch"} {
		m = typeLine(t, m, "/permissions ask "+name)
	}
	if strings.Contains(ansi.Strip(m.permissionBadge()), "auto edits") || strings.Contains(m.permissionDetails(), "Automatic") {
		t.Errorf("misleading policy: %s", m.permissionDetails())
	}
	m.tasks = &types.TaskList{Items: []types.TaskItem{{Title: "Test", Status: types.TaskInProgress}}}
	m.View()
	before := m.layout.transcriptWidth
	m.confirmMsg = "approve?"
	m.View()
	if before != m.layout.transcriptWidth {
		t.Errorf("approval changed transcript width: %d -> %d", before, m.layout.transcriptWidth)
	}
}

func TestQueuedStreamKeepsLatestRendering(t *testing.T) {
	m := resizeModel(t, newTestModel(t), 102, 32)
	m.appendDelta("stale-stream")
	m.appendSystem("(queued) extra")
	m.finishStream("final-reply")
	if v := ansi.Strip(m.View()); strings.Contains(v, "stale-stream") || strings.Count(v, "final-reply") != 1 {
		t.Fatalf("stale display: %s", v)
	}
}

func TestRememberTestRequiresExplicitChoice(t *testing.T) {
	for _, key := range []string{"s", "y", "n", "paste"} {
		m := resizeModel(t, newTestModel(t), 100, 28)
		remember := false
		resp := make(chan bool, 1)
		m.Update(confirmReqMsg{message: "go test .", remember: &remember, resp: resp})
		if !strings.Contains(ansi.Strip(m.View()), "S exact test") {
			t.Fatal("missing scoped choice")
		}
		if key == "paste" {
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}, Paste: true})
			if len(resp) != 0 || remember {
				t.Fatal("paste approved test")
			}
			continue
		}
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		if len(resp) != 1 || <-resp != (key != "n") || remember != (key == "s") || m.rememberTest != nil {
			t.Fatalf("wrong scope for %s", key)
		}
	}
}

func TestCollapseOnlyMatchingToolLines(t *testing.T) {
	m := resizeModel(t, newTestModel(t), 100, 30)
	for range 3 {
		m.toolResult("read_file", "reading doc", false)
	}
	m.toolResult("other", "reading doc", false)
	for range 2 {
		m.toolResult("other", "reading doc", true)
	}
	if len(m.history) != 4 || !strings.Contains(ansi.Strip(m.View()), "×3") {
		t.Fatal("duplicate or missing evidence")
	}
}
