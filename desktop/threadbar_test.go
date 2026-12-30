package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func TestThreadBarFixedHeight(t *testing.T) {
	s, _ := keyboard(t)
	var r input.Router
	var ops op.Ops
	for _, scale := range []float32{.7, 1, 1.25, 2} {
		g := C{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: scale, PxPerSp: scale}, Now: time.Now()}
		g.Constraints = layout.Constraints{Max: image.Pt(g.Dp(208), g.Dp(400))}
		for _, mode := range []string{"idle", "search", "filter"} {
			s.searching = mode != "idle"
			s.bar.open = mode == "filter"
			ops.Reset()
			d := s.threadBar(g)
			if want := image.Pt(g.Dp(208), g.Dp(32)); d.Size != want {
				t.Errorf("scale %f in %s: got %v want %v", scale, mode, d.Size, want)
			}
			r.Frame(&ops)
		}
	}
}

func TestThreadBarFiltersAndKeyboard(t *testing.T) {
	s, press := keyboard(t)
	s.chats = []thread{{id: "1", title: "Login screen", updated: time.Now().Format(time.RFC3339Nano)},
		{id: "2", title: "Login tests", updated: time.Now().AddDate(0, 0, -10).Format(time.RFC3339Nano)},
		{id: "3", title: "Other"}}
	s.active = s.chats[2]
	s.editor.SetText("unsent")
	s.drafts = map[string]draft{"2": {queue: []string{"run"}}}
	s.buttons["Search"].Click()
	press(key.NameF10, 0)
	if !s.searching {
		t.Fatal("search did not open")
	}
	s.search.SetText("LOGIN")
	s.buttons["thread-filter"].Click()
	press(key.NameF10, 0)
	if !s.bar.open || s.search.Text() != "LOGIN" {
		t.Fatal("filter lost search")
	}
	press(key.NameDownArrow, 0)
	press(key.NameReturn, 0)
	if rows := s.filteredThreads(); s.bar.open || len(rows) != 1 || rows[0].id != "1" || s.busy() {
		t.Fatalf("recent selection changed thread or list: %+v", rows)
	}
	s.buttons["thread-filter"].Click()
	press(key.NameF10, 0)
	s.buttons["filter-With drafts"].Click()
	press(key.NameF10, 0)
	if rows := s.filteredThreads(); len(rows) != 1 || rows[0].id != "2" {
		t.Fatalf("draft query: %+v", rows)
	}
	s.search.SetText("")
	if len(s.filteredThreads()) != 2 {
		t.Fatal("unsent active composer missing")
	}
	s.buttons["thread-filter"].Click()
	press(key.NameF10, 0)
	press(key.NameEscape, 0)
	if s.bar.open || !s.searching || s.bar.filter != draftThreads {
		t.Fatal("escape did not dismiss only the menu")
	}
	press(key.NameEscape, 0)
	if s.searching || len(s.filteredThreads()) != 3 || s.editor.Text() != "unsent" {
		t.Fatal("search left filters behind or lost text")
	}
}

func TestThreadBarNewAndResume(t *testing.T) {
	for _, label := range []string{"New thread", "Resume draft"} {
		s, press := keyboardAtSize(t, image.Pt(600, 320))
		if label == "Resume draft" {
			s.drafts = map[string]draft{"": {text: "saved"}}
		}
		press("K", key.ModShortcut)
		s.search.SetText("draft")
		s.buttons[label].Click()
		press(key.NameF10, 0)
		if s.current.action != "open" || s.current.value != "" || s.current.resumeDraft != (label == "Resume draft") || s.searching || s.drawer {
			t.Fatalf("wrong action for %q", label)
		}
	}
}
