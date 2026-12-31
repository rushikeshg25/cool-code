package main

import (
	"slices"

	"gioui.org/widget"
)

// The new-thread composer has one slot per project
// because it has no saved session ID to reopen from the sidebar.
type draft struct {
	extras     promptExtras
	queued     []promptExtras
	text       string
	start, end int
	queue      []string
}

func draftKey(c thread) string {
	if c.updated == "" {
		return ""
	}
	return c.id
}

func (s *screen) switchDraft(next thread) {
	// Keystrokes during the initial session scan belong to the first composer.
	if s.active.id == "" && s.editor.Len() == 0 && len(s.queue) == 0 {
		if _, ok := s.drafts[draftKey(next)]; ok {
			s.restoreDraft(draftKey(next))
		}
		return
	}
	if s.active.id == "" || s.active.id == next.id {
		return
	}
	s.saveDraft()
	s.restoreDraft(draftKey(next))
}

func (s *screen) saveDraft() {
	s.captureDraft()
	if s.drafts == nil {
		s.drafts = make(map[string]draft)
	}
	if s.editor.Len() != 0 || len(s.queue) != 0 || !s.extras.empty() {
		start, end := s.editor.Selection()
		s.drafts[draftKey(s.active)] = draft{text: s.editor.Text(), start: start, end: end, queue: s.queue, extras: s.extras, queued: s.queueExtras}
	}
}

func (s *screen) restoreDraft(key string) {
	d := s.drafts[key]
	delete(s.drafts, key)
	// SetText alone also stores the old text in Gio's undo history.
	s.editor = widget.Editor{Submit: true}
	s.editor.SetText(d.text)
	s.editor.SetCaret(d.start, d.end)
	s.queue = d.queue
	s.extras, s.queueExtras = d.extras, d.queued
	s.queueList = nil
	s.paused = len(d.queue) > 0
	s.drawer = false
}

// Only successful query completions and an explicit Resume can drain the
// queue. A Stop click wins even when the worker already posted success.
func (s *screen) sendNext() {
	if s.busy() || len(s.queue) == 0 || s.pending != nil {
		return
	}
	if !s.connected {
		s.paused = true
		s.show("Connection")
		return
	}
	x := s.firstExtras()
	next := s.queue[0]
	s.removeNext()
	s.paused = false
	s.follow = true
	s.start(request{action: "query", value: next, extras: x})
}

func (s *screen) removeNext() { s.removeQueued(0) }

func (s *screen) removeQueued(i int) {
	if i < 0 || i >= len(s.queue) {
		return
	}
	if i < len(s.queueExtras) {
		s.queueExtras = slices.Delete(s.queueExtras, i, i+1)
	}
	s.queue = slices.Delete(s.queue, i, i+1)
	if len(s.queue) == 0 {
		s.paused = false
		if s.queueList != nil {
			s.closeOverlay()
		}
	}
}

func (s *screen) editNext() { s.editQueued(0) }

func (s *screen) editQueued(i int) {
	if s.editor.Len() != 0 || !s.extras.empty() || i < 0 || i >= len(s.queue) {
		return
	}
	if i < len(s.queueExtras) {
		s.extras = s.queueExtras[i]
	}
	s.editor.SetText(s.queue[i])
	s.editor.SetCaret(s.editor.Len(), s.editor.Len())
	s.removeQueued(i)
	s.paused = len(s.queue) > 0
	s.closeOverlay()
}
