package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rushikeshg25/cool-code/internal/session"
)

type messageSearch struct {
	query  string
	cancel context.CancelFunc
	rows   []thread
	note   string
}

func (s *screen) stopMessageSearch() {
	if m := s.bar.messages; m != nil && m.cancel != nil {
		m.cancel()
	}
	s.bar.messages = nil
}

func (s *screen) searchMessages() {
	s.stopMessageSearch()
	s.threadIndex = 0
	s.threads.ScrollTo(0)
	s.focus = &s.search
	m := &messageSearch{query: strings.TrimSpace(s.search.Text()), note: "Enter text to search this project"}
	s.bar.messages = m
	if m.query == "" {
		return
	}
	ctx, cancel := context.WithCancel(s.lifetime)
	m.cancel = cancel
	m.note = "Searching…"
	allowed := map[string]bool{}
	for _, t := range s.threadSource("") {
		allowed[t.id] = true
	}
	root := s.root
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(180 * time.Millisecond):
		}
		publish := func(h *session.MessageHit, note string) {
			select {
			case <-ctx.Done():
			case s.events <- event{kind: "matches", search: m, hit: h, text: note}:
				if s.invalidate != nil {
					s.invalidate()
				}
			}
		}
		partial, err := session.SearchMessages(ctx, root, m.query, allowed, func(h session.MessageHit) { publish(&h, "") })
		note := ""
		if partial {
			note = "Partial results · narrow your search"
		}
		if err != nil {
			note = err.Error()
		}
		publish(nil, note)
	}()
}

func (s *screen) receiveMatches(e event) {
	m := s.bar.messages
	if m == nil || m != e.search {
		return
	}
	if h := e.hit; h != nil {
		m.rows = append(m.rows, thread{id: h.ID, title: h.Title, updated: h.Updated, hit: h})
	} else {
		m.note = e.text
	}
}

func (s *screen) messageResult(t thread, index int) W {
	date := t.updated
	if at, err := time.Parse(time.RFC3339Nano, date); err == nil {
		date = at.Local().Format("Jan 2, 2006")
	}
	return wide(s.click(fmt.Sprintf("message-hit-%d", index), s.idle(func() { s.chooseThread(t) }), func(bg, fg ink) W {
		return surface(bg, ink{}, 7, pad(9, 8, col(
			rigid(row(flex(s.label(t.title, 13, s.fg, true)), gap(5), rigid(s.label(date, 11, s.muted, false)))),
			gap(4), rigid(s.caption(t.hit.Excerpt, fg)))))
	}, s.threadIndex == index))
}
