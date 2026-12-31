package main

import (
	"fmt"
	"strconv"

	"gioui.org/layout"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// Hold dispatch while the user reviews the list. Closing it must never
// implicitly resume recovered messages or start a turn.
func (s *screen) reviewQueue() {
	if len(s.queue) == 0 || s.pending != nil {
		return
	}
	s.speech.stopDictation()
	s.paused = true
	s.alignQueue()
	s.queueList = &widget.List{}
	s.queueList.Axis = layout.Vertical
}

func (s *screen) resumeQueue() {
	if s.stopping || s.pending != nil || len(s.queue) == 0 {
		return
	}
	if s.busy() {
		if s.current.action != "query" {
			return
		}
		s.paused = false
	} else {
		s.sendNext()
	}
}

func (s *screen) moveQueued(i, j int) {
	if min(i, j) < 0 || max(i, j) >= len(s.queue) {
		return
	}
	s.alignQueue()
	s.queue[i], s.queue[j] = s.queue[j], s.queue[i]
	s.queueExtras[i], s.queueExtras[j] = s.queueExtras[j], s.queueExtras[i]
}

func (s *screen) queueBar(g C) D {
	state := "queued"
	if s.paused || s.stopping {
		state = "paused"
	}
	controls := []layout.FlexChild{
		rigid(s.button("review-queue", fmt.Sprintf("%d %s", len(s.queue), state), icons.NavigationExpandLess, false, s.reviewQueue)),
		gap(4), flex(s.label(clean(short(s.queue[0], 80)), 12, s.muted, false)),
	}
	if s.paused && !s.stopping && (!s.busy() || s.current.action == "query") {
		controls = append(controls, rigid(s.button("resume-queue", "Resume", nil, true, s.resumeQueue)))
	}
	if g.Constraints.Max.X >= g.Dp(395) {
		if s.editor.Len() == 0 && s.extras.empty() {
			controls = append(controls, rigid(s.toolButton("edit-queue", "Edit next message", icons.EditorModeEdit, s.editNext)))
		}
		controls = append(controls, rigid(s.toolButton("remove-queue", "Remove next message", icons.NavigationClose, s.removeNext)))
	}
	return pad(2, 3, row(controls...))(g)
}

func (s *screen) queueView(g C) D {
	head := row(flex(s.label("Queued follow-ups", 16, s.fg, true)), rigid(s.toolButton("close-queue", "Close", icons.NavigationClose, s.closeOverlay)))
	canEdit := s.editor.Len() == 0 && s.extras.empty()
	note := "Paused until you choose Resume."
	if !canEdit {
		note = "Paused. Clear the composer to edit a message."
	}
	rows := s.list(s.queueList, len(s.queue), func(g C, i int) D {
		id := "queued-" + strconv.Itoa(i)
		var up, down, edit func()
		if i > 0 {
			up = func() { s.moveQueued(i, i-1) }
		}
		if i+1 < len(s.queue) {
			down = func() { s.moveQueued(i, i+1) }
		}
		if canEdit {
			edit = func() { s.editQueued(i) }
		}
		label := fmt.Sprintf("Message %d", i+1)
		if i < len(s.queueExtras) && !s.queueExtras[i].empty() {
			label += " · Has attachments"
		}
		actions := row(flex(s.label(label, 12, s.accentText, true)),
			rigid(s.toolButton(id+"-up", "Move up", icons.NavigationArrowUpward, up)),
			rigid(s.toolButton(id+"-down", "Move down", icons.NavigationArrowDownward, down)),
			rigid(s.toolButton(id+"-edit", "Edit in composer", icons.EditorModeEdit, edit)),
			rigid(s.toolButton(id+"-remove", "Remove message", icons.NavigationClose, func() { s.removeQueued(i) })))
		return col(rigid(s.lineRule), gap(4), rigid(actions), rigid(s.body(clean(s.queue[i]), s.fg, false)), gap(12))(g)
	})
	return pad(16, 12, col(rigid(head), gap(6), flex(rows), gap(8), rigid(s.caption(note, s.muted))))(g)
}
