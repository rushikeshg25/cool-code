package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestReflowOnSidebarAndOverlay(t *testing.T) {
	m := resizeModel(t, newTestModel(t), 108, 26)
	m.appendUser(strings.Repeat("look here ", 9) + "ENDMARKER")
	m.appendError(strings.Repeat("A", 115) + "LASTWORD")
	m.View()
	m.Update(tasksMsg{list: &types.TaskList{Items: []types.TaskItem{{Title: "Step", Status: types.TaskInProgress}}}})
	for _, overlay := range []string{"", "Approve?", ""} {
		m.confirmMsg = overlay
		frame := m.View()
		assertFitsTerminal(t, frame, m.width, m.height)
		for _, word := range []string{"ENDMARKER", "LASTWORD"} {
			if !strings.Contains(ansi.Strip(frame), word) {
				t.Fatalf("text lost when panel changed (%q): %s", word, ansi.Strip(frame))
			}
		}
	}
}

func TestStatusRetainsModeAndEffortOnLongProject(t *testing.T) {
	m := resizeModel(t, newTestModel(t), 72, 21)
	m.rootDir = strings.Repeat("long-name", 10)
	m.proc.SetYOLO(true)
	line := ansi.Strip(m.renderStatusBar(m.layout))
	if !strings.Contains(line, "agent") || !strings.Contains(line, "YOLO") {
		t.Fatal(line)
	}
}

func TestApprovalRejectsPasteAndShowsDecision(t *testing.T) {
	m := newTestModel(t)
	answer := make(chan bool, 1)
	m.Update(confirmReqMsg{message: "Confirm command", resp: answer})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true})
	if len(answer) != 0 {
		t.Fatal("paste approved action")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if <-answer || !strings.Contains(ansi.Strip(m.View()), "Declined") {
		t.Fatal("missing decline receipt")
	}
}

func TestModeAndEffortStayLocalDuringTurn(t *testing.T) {
	m := typeLine(t, newTestModel(t), "/plan")
	m.processing = true
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.proc.Mode() != types.ModePlan {
		t.Fatal("enabled edits during read-only turn")
	}
	for _, cmd := range []string{"/impl", "/agent", "/ask", "/permissions read-only off", "/effort high", "/model", "/connect"} {
		m = typeLine(t, m, cmd)
		if m.proc.PendingMessageCount() != 0 || m.proc.Mode() != types.ModePlan || !strings.Contains(m.history[len(m.history)-1].raw, "turn") {
			t.Fatalf("local setting mishandled: %s", cmd)
		}
	}
	m.setInput("/effort high")
	m.sendQueuedNow()
	if m.proc.PendingMessageCount() != 0 || len(m.sendNowMessages) != 0 {
		t.Fatal("Alt+S sent local setting")
	}
	m = typeLine(t, m, "continue")
	if m.proc.PendingMessageCount() != 1 {
		t.Fatal("ordinary follow-up not queued")
	}
}

func TestShiftTabPreservesReadOnlyAndSuppressesImplementation(t *testing.T) {
	m := typeLine(t, newTestModel(t), "/permissions read-only on")
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.mode != types.ModePlan || !m.proc.ReadOnly() {
		t.Fatal("Shift+Tab did not enter Plan with read-only permission")
	}
	m.handleDone(doneMsg{final: "Proposed steps"})
	if m.planMenu {
		t.Fatal("implementation offered while locked")
	}
	m.startImplementation()
	if m.processing || m.proc.Mode() != types.ModePlan {
		t.Fatal("started implementation despite permission")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	status := ansi.Strip(m.renderStatusBar(m.layout))
	if m.proc.Mode() != types.ModeAsk || !strings.Contains(status, "agent") || !strings.Contains(status, "Read only") {
		t.Fatalf("returning to Agent lost the lock or its label: %q", status)
	}
}

func TestPermissionsReflectGates(t *testing.T) {
	m := newTestModel(t)
	for _, tc := range []struct{ cmd, want string }{
		{"/impl", "Ask each time"}, {"/yolo on", "YOLO is on"}, {"/plan", "Read only"}, {"/ask", "Read only"}, {"/impl", "Read only"}, {"/permissions read-only off", "YOLO is on"}, {"/yolo off", "Ask each time"},
	} {
		m = typeLine(t, m, tc.cmd)
		m = typeLine(t, m, "/permissions")
		if got := lastSystemEntry(m); !strings.Contains(got, tc.want) {
			t.Fatalf("%s: %s", tc.cmd, got)
		}
	}
}

func TestCancelRejectsFurtherApprovalsInBatch(t *testing.T) {
	m := newTestModel(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.processing = true
	m.cancelTurn = cancel
	answer := make(chan bool, 1)
	m.Update(confirmReqMsg{message: "First action", resp: answer})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if ctx.Err() == nil || len(answer) != 1 || <-answer {
		t.Fatal("Ctrl+C failed to cancel")
	}
	m.Update(statusMsg("Finishing"))
	m.Update(confirmReqMsg{message: "Second action", resp: answer})
	if len(answer) != 1 || <-answer || m.confirmMsg != "" {
		t.Fatal("late approval after cancellation")
	}
}

func TestPermissionRulesStayFixedDuringTurn(t *testing.T) {
	m := newTestModel(t)
	m.processing = true
	m = typeLine(t, m, "/permissions deny read_file")
	if strings.Contains(m.proc.Permissions(nil), "read_file · deny") {
		t.Fatal("changed a session rule while tools could be running")
	}
	m.processing = false
	m = typeLine(t, m, "/permissions deny read_file")
	if !strings.Contains(m.proc.Permissions(nil), "read_file · deny") {
		t.Fatal("rule missing between turns")
	}
}
