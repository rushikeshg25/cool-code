//go:build linux || darwin

package main

import (
	"testing"
	"time"

	"gioui.org/io/key"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

func TestStopAgentJobRequiresExplicitConfirmation(t *testing.T) {
	m := &tools.BackgroundProcesses{}
	defer m.Close()
	ctx := tools.Context{Processes: m, RootDir: t.TempDir(), Ctx: t.Context()}
	for _, tool := range tools.All {
		if tool.Name == "background_process" {
			result := tool.Execute(ctx, []byte(`{"action":"start","directory":".","command":"sleep 15"}`))
			if result.Failed {
				t.Fatal(result.LLMResult)
			}
			break
		}
	}
	s, press := keyboard(t)
	s.monitor = m.Monitor()
	rows := s.monitor.Snapshot()
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	id := rows[0].ID
	s.show("Activity")
	s.editor.SetText("draft")
	click := func(id string) {
		t.Helper()
		press(key.NameF10, 0)
		if s.buttons[id] == nil {
			t.Fatal("no button", id)
		}
		s.buttons[id].Click()
		press(key.NameF10, 0)
	}
	click("job-log-" + id)
	if s.fileOverlay == nil || s.fileOverlay.output != nil {
		t.Fatal("missing read-only output")
	}
	press(key.NameEscape, 0)
	click("stop-job-" + id)
	click("cancel-stop-job")
	if s.jobView.confirm != "" || !m.Running() {
		t.Fatal("cancel stopped the process")
	}
	click("stop-job-" + id)
	click("confirm-stop-" + id)
	deadline := time.Now().Add(4 * time.Second)
	for m.Running() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.Running() || s.editor.Text() != "draft" || s.busy() || len(s.messages) != 0 || s.monitor.Snapshot()[0].State != "stopped" {
		t.Fatal("incorrect job cancellation")
	}
}
