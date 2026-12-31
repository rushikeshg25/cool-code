package main

import (
	"image"
	"strings"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

type threadMenu struct {
	item     thread
	y, index int
	rename   bool
	name     widget.Editor
}

func (s *screen) chooseThread(t thread) {
	if t.hit != nil && !s.busy() {
		s.show("")
		s.start(request{action: "open", value: t.id, hit: t.hit})
		return
	}
	if t.prefs.Archived {
		s.openThreadMenu(t, 0)
	} else if !s.busy() {
		s.action("open", t.id)()
	}
}

func (s *screen) openThreadMenu(t thread, y int) {
	if s.pending != nil || s.busy() || t.id == "" {
		return
	}
	s.collapsed = false
	s.drawer = s.compact
	s.bar.open = false
	s.menu = &threadMenu{item: t, y: y}
	// Arrow and Return keys now belong to the menu, never the composer.
	s.focus = nil
}

func (s *screen) closeThreadMenu() {
	s.menu = nil
	if s.searching {
		s.focus = &s.search
	} else if s.panel == "" {
		s.focus = &s.editor
	}
}

func (s *screen) renameThread() {
	m := s.menu
	m.rename = true
	m.name = widget.Editor{SingleLine: true, MaxLen: 90}
	m.name.SetText(m.item.title)
	m.name.SetCaret(m.name.Len(), 0)
	s.focus = &m.name
}

func (s *screen) changeThread(t thread, p threadPrefs) {
	s.closeThreadMenu()
	if t.prefs != p {
		s.start(request{action: "organize", organize: &threadChange{before: t, next: p}})
	}
}

func (s *screen) saveRename() {
	m := s.menu
	prefs := m.item.prefs
	name := strings.TrimSpace(m.name.Text())
	if name != m.item.title {
		prefs.Name = name
	}
	s.changeThread(m.item, prefs)
}

type threadAction struct {
	label string
	icon  []byte
	run   func()
}

func (s *screen) threadActions(t thread) []threadAction {
	pin, mark := "Pin", icons.ActionBookmarkBorder
	if t.prefs.Pinned {
		pin, mark = "Unpin", icons.ActionBookmark
	}
	actions := []threadAction{
		{pin, mark, func() { p := t.prefs; p.Pinned = !p.Pinned; s.changeThread(t, p) }},
		{"Rename", icons.EditorModeEdit, s.renameThread},
	}
	if t.id != s.active.id && t.updated != "" {
		actions = append(actions, threadAction{"Preview", icons.ActionVisibility, func() {
			s.closeThreadMenu()
			s.drawer = false
			s.start(request{action: "preview-thread", value: t.id, dialog: true})
		}})
	}
	// Fork copies the loaded conversation, so only offer it on its own row.
	if t.id == s.active.id && len(s.messages) > 0 {
		actions = append(actions, threadAction{"Fork thread", icons.EditorMergeType, s.action("fork", "")})
	}
	if t.parent != "" {
		for _, parent := range s.chats {
			if parent.id == t.parent {
				actions = append(actions, threadAction{"Open parent", icons.ContentReply, s.action("open", parent.id)})
				break
			}
		}
	}
	archive, icon := "Archive", icons.ContentArchive
	if t.prefs.Archived {
		archive, icon = "Restore", icons.ContentUnarchive
	}
	return append(actions, threadAction{archive, icon, func() { p := t.prefs; p.Archived = !p.Archived; s.changeThread(t, p) }})
}

func (s *screen) updateThreadMenu(g C) {
	m := s.menu
	if m.rename {
		_, ok := searchKeys(g, &m.name)
		if ok {
			s.saveRename()
		}
		return
	}
	g.Execute(key.FocusCmd{})
	choices := s.threadActions(m.item)
	for {
		ev, ok := g.Event(key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow}, key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter})
		if !ok {
			return
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press {
			switch k.Name {
			case key.NameUpArrow:
				m.index = (m.index + len(choices) - 1) % len(choices)
			case key.NameDownArrow:
				m.index = (m.index + 1) % len(choices)
			default:
				choices[m.index].run()
				return
			}
		}
	}
}

// Use a deferred overlay, so an action never shifts the surrounding rows.
func (s *screen) drawThreadMenu(g C) {
	m := s.menu
	if m == nil {
		return
	}
	var content W
	if m.rename {
		content = pad(6, 4, col(rigid(s.label("Rename thread", 13, s.fg, true)), gap(8),
			rigid(s.edit(&m.name, "Automatic title")), gap(8),
			rigid(row(rigid(s.button("cancel-rename", "Cancel", nil, false, s.closeThreadMenu)), space(),
				rigid(s.primary("save-rename", "Save", nil, s.saveRename))))))
	} else {
		var items []layout.FlexChild
		for i, a := range s.threadActions(m.item) {
			items = append(items, rigid(wide(s.button("thread-"+a.label, a.label, a.icon, m.index == i, a.run))))
		}
		content = col(items...)
	}
	size := g.Constraints.Max
	g.Constraints.Min = image.Point{}
	w := min(g.Dp(212), size.X-g.Dp(16))
	g.Constraints.Min.X, g.Constraints.Max.X = w, w
	rec := op.Record(g.Ops)
	d := surface(s.card, s.border, 10, pad(5, 5, content))(g)
	call := rec.Stop()
	y := min(m.y, size.Y-d.Size.Y-g.Dp(8))
	if m.y == 0 {
		y = (size.Y - d.Size.Y) / 2
	}
	rec = op.Record(g.Ops)
	at := op.Offset(image.Pt(size.X-w-g.Dp(8), max(y, g.Dp(8)))).Push(g.Ops)
	call.Add(g.Ops)
	at.Pop()
	op.Defer(g.Ops, rec.Stop())
}

const threadHeight, threadInset = 34, 2

func (s *screen) threadRow(g C, t thread, index int, shortWindow bool) D {
	id, more := "thread"+t.id, "more-"+t.id
	selected := t.id == s.active.id
	if s.searching {
		selected = index == s.threadIndex
	}
	if s.menu != nil {
		selected = s.menu.item.id == t.id
	}
	openMenu := s.idle(func() {
		top := g.Dp(127)
		if shortWindow {
			top = g.Dp(45)
		}
		y := top + (1+index-s.threads.Position.First)*(g.Dp(threadHeight)+2*g.Dp(threadInset)) - s.threads.Position.Offset
		s.openThreadMenu(t, y)
	})
	over := false
	for _, k := range []string{id, more} {
		if b := s.buttons[k]; b != nil {
			over = over || b.Hovered() || g.Focused(b)
			if e, ok := g.Event(pointer.Filter{Target: b, Kinds: pointer.Press}); ok && e.(pointer.Event).Buttons.Contain(pointer.ButtonSecondary) {
				s.after = openMenu
			}
		}
	}
	bg, fg := ink{}, s.muted
	if selected {
		bg, fg = s.tint, s.fg
	} else if over {
		bg, fg = s.hover, s.fg
	}
	main := s.action("open", t.id)
	if t.prefs.Archived {
		main = openMenu
	}
	if selected || over {
		fg = s.fg
	}
	name := wide(s.click(id, main, func(_, _ ink) W {
		return pad(10, 0, center(s.threadDetails(t, fg)))
	}, selected))
	dots := s.click(more, openMenu, func(b, c ink) W {
		return func(g C) D {
			semantic.LabelOp("Thread actions for " + t.title).Add(g.Ops)
			label := s.label(age(t.updated), 11, s.muted, false)
			if over || selected || s.buttons[more].Hovered() {
				label = s.icon(icons.NavigationMoreHoriz, c, 17)
			}
			return surface(b, ink{}, 6, center(label))(g)
		}
	}, false)
	return pad(0, threadInset, wide(surface(bg, ink{}, 7, func(g C) D {
		g.Constraints.Min.Y, g.Constraints.Max.Y = g.Dp(threadHeight), g.Dp(threadHeight)
		return row(flex(name), rigid(width(44, dots)))(g)
	})))(g)
}
