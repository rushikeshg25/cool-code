package main

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/io/key"
)

func TestVoicePickerPersistsLocalPreferences(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, press := keyboard(t)
	s.editor.SetText("unfinished")
	press(key.NameSpace, key.ModShortcut|key.ModShift)
	if s.panel != "Voice" || s.speech.task != nil || s.busy() {
		t.Fatal("first use must open setup without listening or downloading")
	}
	path := filepath.Join(home, "test.gguf")
	if err := os.WriteFile(path, []byte("GGUF"), 0600); err != nil {
		t.Fatal(err)
	}
	s.speech.choose(path)
	s.buttons["voice-hardware"].Click()
	press(key.NameF10, 0)
	if s.speech.config.Model != path || !s.speech.config.CPU {
		t.Fatal("voice controls did not apply")
	}
	var fresh speechState
	fresh.load()
	if fresh.config != s.speech.config {
		t.Fatal("voice preferences were lost between windows")
	}
	press(key.NameEscape, 0)
	if s.panel != "" || s.editor.Text() != "unfinished" {
		t.Fatal("voice setup consumed the draft")
	}
}

func TestVoiceResultRemainsEditableAndScoped(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(605, 530))
	s.editor.SetText("my draft")
	s.editor.SetCaret(2, 0)
	s.active = thread{id: "first"}
	v := &s.speech
	v.config.Dictionary = "cool code=Cool-Code, Go, C++"
	begin := func(preview bool) *speechTask {
		_, cancel := context.WithCancel(t.Context())
		v.task = &speechTask{dictation: true, preview: preview, thread: s.active.id, cancel: cancel, finish: make(chan struct{})}
		return v.task
	}
	deliver := func(task *speechTask) {
		s.receive(event{kind: "speech", speech: &speechResult{task: task, text: "test cool code with go and C++"}})
	}
	t1 := begin(false)
	press(key.NameReturn, 0)
	if s.busy() || s.editor.Text() != "my draft" {
		t.Fatal("submitted during dictation")
	}
	press(key.NameSpace, key.ModShortcut|key.ModShift)
	if t1.finish != nil || v.task == nil {
		t.Fatal("second shortcut should finish the recording")
	}
	deliver(t1)
	want := "my draft test Cool-Code with Go and C++"
	if s.editor.Text() != want || s.busy() || len(s.messages) > 0 || len(s.jobs) > 0 {
		t.Fatalf("unexpected dictation result %q", s.editor.Text())
	}
	cancelled := begin(false)
	press(key.NameEscape, 0)
	deliver(cancelled)
	stale := begin(false)
	s.active.id = "next"
	deliver(stale)
	deliver(begin(true))
	if s.editor.Text() != want || v.message == "" || v.task != nil {
		t.Fatal("test, cancelled or stale result changed the draft")
	}
}

func TestDictionaryUsesWholeWordsOnce(t *testing.T) {
	got := applyDictionary("go going Cool code and Gio!", "go=Go, cool code=Gio, Gio=GIO, C++")
	if got != "Go going Gio and GIO!" {
		t.Fatalf("unexpected dictionary output %q", got)
	}
}

func TestVoiceCannotAnswerAnApproval(t *testing.T) {
	s, press := keyboard(t)
	s.pending = &prompt{ctx: t.Context(), reply: make(chan decision, 1)}
	press(key.NameSpace, key.ModShortcut|key.ModShift)
	if s.speech.task != nil || s.panel != "" || len(s.pending.reply) > 0 {
		t.Fatal("dictation interfered with approval")
	}
}

func TestHidingComposerCancelsRecording(t *testing.T) {
	for _, test := range []struct {
		name  string
		width int
		hide  func(*screen)
	}{
		{"sidebar", 605, func(s *screen) { s.toggleSidebar() }},
		{"expanded tool", 1140, func(s *screen) { s.dock.full = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, press := keyboardAtSize(t, image.Pt(test.width, 690))
			if test.width > 605 {
				s.show(launcher)
				press(key.NameF10, 0)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			task := &speechTask{dictation: true, cancel: cancel, finish: make(chan struct{})}
			s.speech.task = task
			press(key.NameF10, 0)
			if ctx.Err() != nil {
				t.Fatal("visible recording was interrupted")
			}
			test.hide(s)
			press(key.NameF10, 0)
			if ctx.Err() == nil || s.speech.task != nil {
				t.Fatal("microphone remained active with its controls hidden")
			}
			s.receiveSpeech(speechResult{task: task, text: "late transcript"})
			if s.editor.Len() > 0 {
				t.Fatal("hidden recording changed the draft")
			}
		})
	}
}
