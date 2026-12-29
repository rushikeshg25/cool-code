package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestLiveToolsTrackOutOfOrderCompletionAndCancellation(t *testing.T) {
	m := resizeModel(t, newTestModel(t), 80, 18)
	m.processing = true
	for i := 0; i < 6; i++ {
		m.Update(toolStartMsg{i, 6, fmt.Sprintf("Reading file  %d.go", i), time.Now().Add(-3 * time.Second)})
	}
	m.Update(toolFinishMsg{index: 1, failed: true})
	view := ansi.Strip(m.View())
	assertFitsTerminal(t, view, 80, 18)
	for _, want := range []string{"1/6 tools finished", "1 failed", "0.go", "2.go", "2 more running", "Esc cancel"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "1.go") {
		t.Fatal("completed read still shown as running")
	}
	m.Update(doneMsg{err: context.Canceled})
	if len(m.tools.running) != 0 || strings.Contains(m.View(), "0.go") {
		t.Fatal("cancelled turn left live progress behind")
	}
}
