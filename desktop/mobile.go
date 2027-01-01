package main

import (
	"errors"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/mobile"
)

func forwardPhone(h *mobile.Host, events chan<- event, wake func()) {
	for {
		select {
		case <-h.Done():
			return
		case r := <-h.Requests():
			select {
			case events <- event{phone: r}:
				wake()
			case <-h.Done():
				return
			}
		}
	}
}

func (s *screen) closePhone() {
	s.phone.Close()
	s.phone = nil
	s.phoneNext = ""
}

// The screen owns the session and pending prompt. Socket callbacks only
// enqueue requests, so local and remote decisions cannot both win.
func (s *screen) fromPhone(r *mobile.Request) error {
	h := s.phone
	if h == nil || s.stopping {
		return mobile.ErrStale
	}
	if err := h.Check(r); err != nil {
		return err
	}
	switch r.Op {
	case "approve", "deny", "answer":
		if s.pending == nil || s.pending.ctx != nil && s.pending.ctx.Err() != nil {
			return mobile.ErrStale
		}
		s.respond(decision{allow: r.Op != "deny", answer: r.Value})
	case "stop":
		s.stop()
	case "send", "interrupt":
		if !s.connected {
			return errors.New("connect a provider on the laptop first")
		}
		if s.busy() {
			if s.current.action != "query" {
				return mobile.ErrBusy
			}
			if r.Op == "interrupt" {
				s.stop()
				s.phoneNext = r.Value
			} else {
				s.queuePrompt(r.Value, promptExtras{})
			}
		} else {
			s.follow = true
			s.start(request{action: "query", value: r.Value})
		}
	default:
		if s.busy() || s.pending != nil || s.overlayOpen() || len(s.queue) > 0 {
			return mobile.ErrBusy
		}
		switch r.Op {
		case "new", "open":
			if s.editor.Len() != 0 || !s.extras.empty() {
				return mobile.ErrBusy
			}
			id := r.Value
			if r.Op == "new" {
				id = ""
			}
			if id != s.active.id {
				s.start(request{action: "open", value: id})
			}
		case "model", "effort", "fast":
			cfg, err := h.Selection(r.Action, s.connection)
			if err != nil {
				return err
			}
			s.start(request{action: "phone-model", phoneConfig: &cfg})
		}
	}
	return nil
}

func (s *screen) relayPhone(e event) {
	h := s.phone
	switch e.kind {
	case "You":
		h.Post("user", e.text)
	case "Cool-Code":
		h.Post("assistant", e.text)
	case "delta", "discard", "status":
		h.Post(e.kind, e.text)
	case "Error":
		h.Post("error", e.text)
	case "tool-start":
		h.Post("status", e.toolLabel)
	case "tool":
		role := "tool"
		if e.failed {
			role = "error"
		}
		h.Post(role, strings.TrimSpace(e.name+" "+e.toolLabel))
	case "child":
		h.Child(e.child)
	case "tasks":
		h.TaskLines(strings.Split(e.text, "\n"))
	case "prompt":
		p := e.prompt
		if s.stopping || p.ctx != nil && p.ctx.Err() != nil {
			return
		}
		kind := "approval"
		if p.question {
			kind = "question"
		}
		h.Ask(kind, p.title, p.detail, p.choices)
	case "done":
		if e.state.multiRoot {
			s.closePhone()
			return
		}
		if s.active.id != e.state.active.id {
			var rows []mobile.Row
			for _, m := range s.messages[max(0, len(s.messages)-80):] {
				if m.role == "You" {
					rows = append(rows, mobile.Row{Role: "user", Text: m.body})
				}
				if m.role == "Cool-Code" {
					rows = append(rows, mobile.Row{Role: "assistant", Text: m.body})
				}
			}
			h.Reset(e.state.active.id, rows)
		}
		h.Configure(e.state.connection, func(name string) string {
			for _, r := range e.state.toolRules {
				if r.name == name {
					return r.action
				}
			}
			return "deny"
		})
		if s.current.action == "query" || s.pending != nil {
			status := "Done"
			if s.stopping {
				status = "Stopped"
			} else if e.failed {
				status = "Failed"
			}
			h.End(status)
		}
	}
}
