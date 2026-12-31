package main

import (
	"os"
	"testing"
)

func TestQueuedSelectionRechecked(t *testing.T) {
	w, b := testWorkspace(t)
	s, _ := keyboard(t)
	b.emit = s.receive
	s.info = w.info()
	if err := os.WriteFile(w.path("src.txt"), []byte("one\ntwo"), 0600); err != nil {
		t.Fatal(err)
	}
	s.editor.SetText("explain")
	if err := w.run(t.Context(), request{action: "attach", value: "@src.txt#2"}, b); err != nil {
		t.Fatal(err)
	}
	if len(s.extras.lines) != 1 || s.extras.lines[0].Text != "two" || s.editor.Text() != "explain" {
		t.Fatal("preview")
	}
	s.current = request{action: "query", mailbox: &turnMailbox{}}
	s.cancel = func() {}
	s.chatOptions.Steer = true
	s.submit()
	s.cancel = nil
	if len(s.queue) != 1 || s.firstExtras().empty() || !s.extras.empty() {
		t.Fatal("queued context lost")
	}
	w.active.proc.Permissions([]string{"deny", "read_file"})
	s.connected = true
	s.sendNext()
	if err := w.run(t.Context(), s.current, b); err == nil || s.editor.Text() != "explain" || s.extras.empty() {
		t.Fatal("stale selection sent or draft lost", err)
	}
}
