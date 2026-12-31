package main

import (
	"image"
	"slices"
	"testing"

	"gioui.org/io/key"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

func TestReviewQueueDuringTurn(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(620, 490))
	s.connected = true
	s.start(request{action: "query", value: "now"})
	<-s.jobs
	s.queue = []string{"recovered"}
	s.queuePrompt("source", promptExtras{lines: []tools.LineSelection{{Text: "lines"}}})
	s.queuePrompt("review", promptExtras{comments: []diffComment{{note: "note"}}})
	s.editor.SetText("unrelated draft")
	click := func(id string) {
		t.Helper()
		if s.buttons[id] == nil {
			t.Fatalf("missing %s", id)
		}
		s.buttons[id].Click()
		press(key.NameF10, 0)
	}
	press(key.NameF10, 0)
	click("review-queue")
	click("queued-2-up")
	click("queued-1-up")
	click("queued-0-edit")
	if s.editor.Text() != "unrelated draft" || !s.paused || !s.overlayOpen() {
		t.Fatal("overwrote draft or resumed")
	}
	s.receive(event{kind: "done", state: &s.info})
	if s.busy() || len(s.jobs) > 0 {
		t.Fatal("sent during review")
	}
	click("queued-1-remove")
	if !slices.Equal(s.queue, []string{"review", "source"}) || s.queueExtras[0].comments[0].note != "note" || s.queueExtras[1].lines[0].Text != "lines" {
		t.Fatal("attachments or order changed")
	}
	press(key.NameEscape, 0)
	if s.overlayOpen() || !s.paused || s.busy() {
		t.Fatal("dismissal should keep paused")
	}
	s.editor.SetText("")
	click("review-queue")
	click("queued-1-edit")
	if s.overlayOpen() || s.editor.Text() != "source" || s.extras.lines[0].Text != "lines" || !s.paused {
		t.Fatal("edit")
	}
	click("resume-queue")
	if len(s.jobs) != 1 || s.current.value != "review" || s.current.extras.comments[0].note != "note" || s.editor.Text() != "source" {
		t.Fatal("resume lost the draft or sent the wrong item")
	}
}

func TestResumeWhileBusyWaitsForSuccess(t *testing.T) {
	for _, failed := range []bool{false, true} {
		s, _ := keyboard(t)
		s.connected = true
		s.start(request{action: "query"})
		<-s.jobs
		s.queuePrompt("next", promptExtras{})
		s.paused = true
		s.resumeQueue()
		if len(s.jobs) != 0 || s.paused {
			t.Fatal("resuming interrupted the active turn")
		}
		s.receive(event{kind: "done", failed: failed, state: &s.info})
		if failed != s.paused || failed == s.busy() {
			t.Fatal("incorrect follow-up dispatch")
		}
	}
}
