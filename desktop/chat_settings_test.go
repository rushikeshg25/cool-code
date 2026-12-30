package main

import (
	"gioui.org/io/key"
	"slices"
	"testing"
)

func TestChatPreferencesAndSend(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, press := keyboard(t)
	s.connected = true
	s.show("Chat")
	press(key.NameF10, 0)
	s.buttons["send-key"].Click()
	press(key.NameF10, 0)
	opts, err := readLocal[chatOptions](chatFile)
	if err != nil || !opts.ModifiedEnter {
		t.Fatal("send preference was not persisted", err)
	}
	s.show("")
	press(key.NameF10, 0)
	s.editor.SetText("**hello**")
	s.editor.SetCaret(9, 9)
	press(key.NameReturn, 0)
	if s.busy() || s.editor.Text() != "**hello**\n" {
		t.Fatal("Enter must insert a newline")
	}
	press(key.NameReturn, key.ModShortcut)
	if s.current.value != "**hello**" || !s.busy() {
		t.Fatal("Markdown source changed or was not sent")
	}
	s.editor.SetText("later")
	press(key.NameEnter, key.ModShortcut)
	s.editor.SetText("now")
	press(key.NameReturn, key.ModShortcut|key.ModShift)
	if !slices.Equal(s.queue, []string{"later"}) || !slices.Equal(s.current.mailbox.take(), []string{"now"}) {
		t.Fatal("wrong follow-up routing")
	}
}
func TestSteeringBoundary(t *testing.T) {
	w, _ := testWorkspace(t)
	p := w.active.proc
	s, press := keyboard(t)
	s.connected = true
	s.editor.SetText("start")
	s.submit()
	s.editor.SetText("earlier")
	press(key.NameReturn, key.ModShortcut)
	finish := s.current.mailbox.bind(p)
	if !slices.Equal(p.TakeQueuedMessages(), []string{"earlier"}) {
		t.Fatal("pre-start steer did not reach processor")
	}
	s.editor.SetText("steer")
	press(key.NameReturn, key.ModShortcut)
	finish()
	s.editor.SetText("late")
	press(key.NameReturn, key.ModShortcut)
	s.receive(event{kind: "done", failed: true, state: &info{connected: true}})
	if !s.paused || !slices.Equal(s.queue, []string{"steer", "late"}) || p.PendingMessageCount() != 0 {
		t.Fatalf("lost or leaked steering %v", s.queue)
	}
}
func TestOpenAtLatestPrompt(t *testing.T) {
	s, _ := keyboard(t)
	s.chatOptions.LastPrompt = true
	s.current.action = "open"
	s.receive(event{kind: "history", messages: []entry{{role: "You"}, {role: "Cool-Code"}, {role: "You"}, {role: "Cool-Code"}}})
	if s.history.Position.First != 2 || s.follow {
		t.Fatal("missed the last prompt")
	}
}
