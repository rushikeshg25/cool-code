package main

import (
	"strings"
	"testing"

	"gioui.org/io/key"
)

func TestToolActivityLiveGroupAndDetails(t *testing.T) {
	s, press := keyboard(t)
	s.editor.SetText("draft")
	b := &bridge{emit: s.receive}
	frame := func() { press(key.NameF10, 0) }
	b.ToolStarted(1, 2, "Reading file  README.md")
	start := s.toolStarted
	b.ToolStarted(4, 2, "Reading file  main.go")
	if start.IsZero() || s.toolStarted != start {
		t.Fatal("a parallel start should not restart the shimmer")
	}
	frame()
	summary := summarizeTools(s.messages)
	if !summary.running || summary.title != "Running 2 tools" || s.buttons["tools-0"] == nil || s.buttons["expand0"] != nil || s.progress.heights[1] != 0 {
		t.Fatalf("expected a single active header, got %+v", summary)
	}
	b.ToolFinished(4, false)
	if got := summarizeTools(s.messages); !got.running || got.title != "Reading file · 1 done" {
		t.Fatalf("second call should finish independently: %+v", got)
	}
	s.buttons["tools-0"].Click()
	frame()
	if s.buttons["expand1"] == nil || s.buttons["copy1"] != nil || s.progress.heights[1] >= 30 {
		t.Fatal("expanded group should show compact rows without output")
	}
	b.ToolFinished(1, false)
	if s.toolsRunning() || summarizeTools(s.messages).running {
		t.Fatal("animation should stop before ordered transcript delivery")
	}
	b.ToolResult(1, "read_file", "Reading README.md", "first result", false)
	b.ToolResult(4, "read_file", "Reading main.go", "second result", false)
	b.ToolStarted(1, 1, "Running command")
	frame()
	if !s.messages[2].toolsOpen || s.buttons["expand2"] == nil || !s.toolsRunning() {
		t.Fatal("an open group should show each new call")
	}
	b.ToolFinished(1, false)
	b.ToolResult(1, "shell_command", "Command completed", `{"command":"go version","exit_code":0,"stdout":"test output"}`, false)
	frame()
	summary = summarizeTools(s.messages)
	if len(s.messages) != 3 || summary.running || summary.title != "Ran 1 command and read 2 files" ||
		s.messages[0].body != "first result" || s.messages[1].body != "second result" || s.messages[2].toolCaption() != "go version · exit 0" {
		t.Fatalf("calls duplicated or mismatched: %+v, %+v", summary, s.messages)
	}
	s.buttons["expand2"].Click()
	frame()
	if s.buttons["copy2"] == nil || s.buttons["copy0"] != nil || !s.expanded[2] || !strings.Contains(s.messages[2].body, "test output") {
		t.Fatal("individual output or copy control missing")
	}
	s.buttons["tools-0"].Click()
	frame()
	if s.messages[2].toolsOpen || s.expanded[2] || s.progress.heights[2] != 0 || s.editor.Text() != "draft" {
		t.Fatal("closing a group must fold its output without changing the draft")
	}
}

func TestToolActivityFindAndPagination(t *testing.T) {
	s, press := keyboard(t)
	row := entry{role: "Tool · read_file", toolLabel: "Reading file  first.go", body: "package sample"}
	rows := []entry{row, {role: "Tool · read_file", toolLabel: "Reading file  second.go", body: "matching result"}}
	s.receive(event{kind: "history", messages: rows, more: true})
	press("F", key.ModShortcut)
	s.find.input.SetText("matching result")
	press(key.NameReturn, 0)
	if !s.messages[0].toolsOpen || !s.expanded[1] || !s.find.selected(1) || s.buttons["copy1"] == nil {
		t.Fatal("find should reveal a matching output inside a group")
	}
	press(key.NameEscape, 0)
	s.receive(event{kind: "older", messages: []entry{{role: "You", body: "request"}, row}})
	press(key.NameF10, 0)
	if !s.messages[1].toolsOpen || !s.expanded[3] || s.buttons["tools-1"] == nil || s.progress.heights[3] == 0 {
		t.Fatal("loading an earlier page split the open group or lost the selected result")
	}
	s.setToolsOpen(1, false)
	press("F", key.ModShortcut)
	s.find.input.SetText("second.go")
	press(key.NameReturn, 0)
	if !s.expanded[3] || !s.find.selected(3) {
		t.Fatal("find should also match a saved file label")
	}
}

func TestDeclinesAreNotExecutionFailures(t *testing.T) {
	for _, tc := range []struct{ tool, body, want string }{
		{"shell_command", "User declined to run a potentially dangerous tool.", "Action declined"},
		{"run_tests", "User declined to run tests.", "Tests declined"},
		{"edit_file", "User declined to apply edits.", "Edit declined"},
		{"shell_command", "User denied shell_command for this session.", "Tool blocked"},
	} {
		var s screen
		b := &bridge{emit: s.receive}
		b.ToolBlocked(tc.body)
		saved := entry{role: toolPrefix + tc.tool, failed: true, body: toolBody(tc.tool, tc.body)}
		for _, row := range []entry{s.messages[0], saved} {
			if got := summarizeTools([]entry{row}); got.title != tc.want || row.toolCaption() != tc.want {
				t.Fatalf("%s: %+v / %q", tc.tool, got, row.toolCaption())
			}
		}
		saved.failed = false
		if saved.declineLabel() != "" {
			t.Fatal("successful output mistaken for an approval decision")
		}
		b.Tool("shell_command", "nonzero exit", true)
		if got := summarizeTools(s.messages); got.failed != 2 || got.declined != 1 {
			t.Fatalf("mixed outcomes: %+v", got)
		}
	}
}

func TestToolActivityFailuresAndBoundaries(t *testing.T) {
	s, _ := keyboard(t)
	b := &bridge{emit: s.receive}
	b.ToolBlocked("blocked detail")
	b.ToolStarted(0, 1, "Running command")
	if got := summarizeTools(s.messages); !got.running || got.failed != 1 || strings.Contains(got.title, "detail") {
		t.Fatalf("running group lost failure or exposed output: %+v", got)
	}
	s.finishTools()
	if got := summarizeTools(s.messages); got.running || got.failed != 2 || s.messages[1].toolSlot != 0 {
		t.Fatalf("interrupted tool still active: %+v", got)
	}
	s.add(entry{role: "Tool · spawn_agent", child: &agentRun{}})
	b.Tool("read_file", "private contents", false)
	s.add(entry{role: "Cool-Code", body: "reply"})
	b.Tool("shell_command", "private command", true)
	s.setToolsOpen(0, true)
	if s.messages[2].toolsOpen || s.messages[3].toolsOpen || summarizeTools(s.messages[3:]).title != "Read 1 file" || summarizeTools(s.messages[5:]).title != "Command failed" {
		t.Fatal("group crossed a child or reply boundary")
	}
}

func TestToolActivityPanelOpensIndependently(t *testing.T) {
	s, press := keyboard(t)
	s.add(entry{role: toolPrefix + "read_file", toolLabel: "Read config.go", body: "package config"})
	press("U", key.ModShortcut|key.ModShift)
	if s.buttons["expandactivity-0"] == nil || s.buttons["copyactivity-0"] != nil {
		t.Fatal("expected a closed result in Activity")
	}
	s.buttons["expandactivity-0"].Click()
	press(key.NameF10, 0)
	if !s.messages[0].activityOpen || s.buttons["copyactivity-0"] == nil || s.expanded[0] || s.messages[0].toolsOpen {
		t.Fatal("activity details should leave chat folded")
	}
}

func TestFileActivityCaptionsFollowCompletion(t *testing.T) {
	var s screen
	b := &bridge{emit: s.receive}
	b.ToolStarted(0, 1, "Creating file  total_test.go")
	if got := s.messages[0].toolCaption(); got != "Creating file total_test.go" {
		t.Fatal(got)
	}
	b.ToolFinished(0, false)
	b.ToolResult(0, "new_file", "File written", "contents", false)
	if got := s.messages[0].toolCaption(); got != "Created total_test.go" {
		t.Fatal(got)
	}
	saved := entry{role: toolPrefix + "edit_file", toolLabel: "Editing file  total.go", failed: true}
	if got := saved.toolCaption(); got != "Couldn’t edit total.go" {
		t.Fatal(got)
	}
}

func TestToolActivityMultilineCommand(t *testing.T) {
	m := entry{role: toolPrefix + "shell_command", body: toolBody("shell_command",
		`{"command":"set -e\ngo test ./...","exit_code":0,"stdout":"hidden output"}`)}
	if got := m.toolCaption(); got != "set -e go test ./... · exit 0" {
		t.Fatalf("unexpected command caption %q", got)
	}
}
