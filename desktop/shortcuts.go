package main

import (
	"slices"

	gioevent "gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
)

func shortcutLabel(keys string) string {
	if key.ModShortcut == key.ModCommand {
		return "Cmd+" + keys
	}
	return "Ctrl+" + keys
}

// Register only the combinations we own. Ordinary text, AltGr, navigation
// and the editor's clipboard/undo shortcuts must reach the focused widget.
var shortcutFilters = func() []gioevent.Filter {
	filters := []gioevent.Filter{
		key.Filter{Name: key.NameEscape}, key.Filter{Name: key.NameF1}, key.Filter{Name: key.NameF2},
		key.Filter{Name: key.NameTab, Required: key.ModCtrl, Optional: key.ModShift},
	}
	add := func(required, optional key.Modifiers, names ...key.Name) {
		for _, name := range names {
			filters = append(filters, key.Filter{Name: name, Required: required, Optional: optional})
		}
	}
	add(key.ModShortcut, key.ModShift, "+", "=", "-", "_", "M", "P")
	add(key.ModShortcut, 0, "0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
		"`", "B", "K", "L", "N", "O", "F", ",", ".", "/", key.NameEnter, key.NameReturn)
	add(key.ModShortcut|key.ModShift, 0, key.NameEnter, key.NameReturn, key.NameSpace, "A", "B", "J", "E", "G", "T", "U")
	return filters
}()

func (s *screen) shortcuts(g C) C {
	for {
		if s.keys.filters == nil {
			_ = s.installKeys(bindingPrefs{})
		}
		filters := s.keys.filters
		if s.keys.record != "" {
			filters = []gioevent.Filter{key.Filter{Optional: key.ModCtrl | key.ModCommand | key.ModAlt | key.ModShift}}
		}
		ev, ok := g.Event(filters...)
		if !ok {
			break
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press {
			if s.keys.record == "" && s.zoomShortcut(k) {
				continue
			}
			if s.modelMenu != nil {
				if k.Name == key.NameEscape {
					s.closeModelMenu()
				} else {
					s.bindingEvent(g, k)
				}
				continue
			}
			if s.overlayOpen() && s.pending == nil {
				if k.Name == "." {
					s.stop()
				}
				if k.Name == key.NameEscape {
					s.closeOverlay()
				}
				continue
			}
			if s.keys.record == "" && s.actionShortcut(k) {
				continue
			}
			if s.bindingEvent(g, k) {
				continue
			}
			// While the terminal owns the keyboard, leave Escape and common
			// readline shortcuts to the shell. Keep app zoom and pane controls.
			if s.panel == "Terminal" && s.pending == nil && g.Focused(&s.terminal) {
				t := s.terminal.session
				if t != nil && t.running() && (k.Name == key.NameEscape || k.Modifiers == key.ModCtrl && slices.Contains([]key.Name{"B", "K", "N", "O", "P", "F"}, k.Name)) {
					t.mu.Lock()
					s.terminal.key(g, k)
					t.mu.Unlock()
					continue
				}
			}
			s.shortcut(g, k)
		}
	}
	return s.zoomContext(g)
}

// Zoom belongs to the window, including the startup picker and modal dialogs.
func (s *screen) zoomShortcut(k key.Event) bool {
	if k.Modifiers&^key.ModShift != key.ModShortcut {
		return false
	}
	switch k.Name {
	case "+", "=":
		s.zoom = min(100, s.zoom+10)
	case "-", "_":
		s.zoom = max(-30, s.zoom-10)
	case "0":
		s.zoom = 0
	default:
		return false
	}
	return true
}

// Apply the multiplier to the current monitor's metrics once per frame.
func (s *screen) zoomContext(g C) C {
	if s.zoom != 0 {
		scale := float32(100+s.zoom) / 100
		if g.Metric.PxPerDp == 0 {
			g.Metric.PxPerDp = 1
		}
		if g.Metric.PxPerSp == 0 {
			g.Metric.PxPerSp = 1
		}
		g.Metric.PxPerDp *= scale
		g.Metric.PxPerSp *= scale
	}
	return g
}

func (s *screen) shortcut(g C, k key.Event) {
	if s.menu != nil {
		if k.Name == key.NameEscape {
			s.closeThreadMenu()
		}
		return
	}
	switch k.Name {
	case key.NameEscape:
		switch {
		case s.speech.task != nil && s.speech.task.dictation:
			s.speech.abort()
		case s.pending != nil:
			s.respond(decision{})
		case s.panel == "Changes" && s.comments.nav.choosing:
			s.comments.nav.choosing = false
		case s.panel == "Changes" && s.comments.selecting:
			s.comments.selecting = false
			s.comments.replace = 0
			s.focus = &s.editor
		case s.panel == "Browser" && s.web.menu:
			s.web.menu = false
		case s.find.open:
			s.closeFind()
		case s.panel == "Browser" && s.web.keyboard:
			s.web.keyboard = false
		case s.panel == "Browser" && s.web.tab != "":
			s.web.tab = ""
		case s.bar.open:
			s.bar.open = false
			s.focus = &s.search
		case s.searching:
			s.closeSearch()
		case s.drawer:
			s.toggleSidebar()
		case s.themes != nil && s.themes.edit:
			s.closeThemeEditor()
		case s.panel != "":
			s.back()
		case s.busy():
			s.stop()
		default:
			s.focus = &s.editor
		}
		return
	case ".":
		s.stop()
		return
	}
	if s.pending != nil {
		return
	}
	if s.panel == "Open project" && len(k.Name) == 1 && k.Name[0] >= '1' && k.Name[0] <= '9' {
		s.pickProject(int(k.Name[0] - '1'))
		return
	}
	switch k.Name {
	case "`":
		s.toggleTool("Terminal")
	case "B":
		if k.Modifiers.Contain(key.ModShift) {
			s.toggleTool("Browser")
		} else {
			s.toggleSidebar()
		}
	case key.NameSpace:
		if !g.Focused(&s.terminal) && !s.drawer && !s.searching && !s.find.open {
			s.toggleSpeech()
		}
	case "J":
		s.inspectAgent(s.crew.current())
	case "L":
		s.focusChat()
	case "F":
		s.openFind()
	case key.NameEnter, key.NameReturn:
		if g.Focused(&s.editor) && (s.panel == "" || s.split) {
			s.submitWith(s.chatOptions.ModifiedEnter == k.Modifiers.Contain(key.ModShift))
		}
	case "U":
		s.show("Activity")
	case "/", key.NameF1:
		s.openPanel("Keyboard shortcuts")
	default:
		if !s.busy() {
			s.idleShortcut(k)
		}
	}
}

func (s *screen) idleShortcut(k key.Event) {
	switch k.Name {
	case key.NameF2:
		if s.panel == "" && !s.find.open {
			t := s.active
			if s.searching {
				rows := s.filteredThreads()
				if s.threadIndex >= len(rows) {
					return
				}
				t = rows[s.threadIndex]
			}
			if t.updated != "" {
				s.openThreadMenu(t, 0)
				s.renameThread()
			}
		}
	case "K":
		s.openSearch()
	case "N":
		s.action("open", "")()
	case "O":
		s.show("Open project")
	case ",":
		s.show("Settings")
	case "M":
		if !k.Modifiers.Contain(key.ModShift) && s.connected {
			s.openModelMenu(false)
		} else if s.panel != "Connection" {
			s.openPanel("Connection")
		}
	case "P":
		if k.Modifiers.Contain(key.ModShift) {
			s.show("Commands")
		} else {
			s.action("glob", "")()
		}
	case "T":
		if s.panel != "Themes" {
			s.openPanel("Themes")
		}
	case "E":
		s.openModelMenu(true)
	case "A":
		s.openPanel("Permissions")
	case "G":
		s.action("git_diff", "")()
	case key.NameTab:
		rows := s.filteredThreads()
		if n := len(rows); n > 0 {
			i := slices.IndexFunc(rows, func(t thread) bool { return t.id == s.active.id })
			if k.Modifiers.Contain(key.ModShift) {
				i = (max(0, i) + n - 1) % n
			} else {
				i = (i + 1) % n
			}
			s.chooseThread(rows[i])
		}
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if rows, i := s.filteredThreads(), int(k.Name[0]-'1'); i < len(rows) {
			s.chooseThread(rows[i])
		}
	}
}

func (s *screen) toggleSidebar() {
	if s.compact {
		s.drawer = !s.drawer
		if !s.drawer && s.panel == "" {
			s.focus = &s.editor
		}
	} else {
		s.collapsed = !s.collapsed
	}
	if s.menu != nil {
		s.closeThreadMenu()
	}
	if s.searching {
		s.closeSearch()
	}
}

func (s *screen) openSearch() {
	s.show("")
	s.searching = true
	s.collapsed = false
	s.drawer = s.compact
	s.focus = &s.search
}

func (s *screen) closeSearch() {
	s.stopMessageSearch()
	s.searching = false
	s.bar = threadBarState{}
	s.drawer = false
	s.search.SetText("")
	s.threadIndex = 0
	s.threads.Position = layout.Position{}
	s.focus = &s.editor
}

// Intercept navigation only in a search field. The composer and other
// editors retain their normal arrow, selection and newline behavior.
func searchKeys(g C, field *widget.Editor) (step int, submit bool) {
	for {
		ev, ok := g.Event(key.Filter{Focus: field, Name: key.NameUpArrow},
			key.Filter{Focus: field, Name: key.NameDownArrow},
			key.Filter{Focus: field, Name: key.NameEnter, Optional: key.ModShift},
			key.Filter{Focus: field, Name: key.NameReturn, Optional: key.ModShift})
		if !ok {
			break
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press {
			switch k.Name {
			case key.NameUpArrow:
				step--
			case key.NameDownArrow:
				step++
			default:
				submit = true
				if k.Modifiers.Contain(key.ModShift) {
					step--
				}
			}
		}
	}
	for {
		if _, ok := field.Update(g); !ok {
			break
		}
	}
	return step, submit
}

func (s *screen) updateSearch(g C) {
	before := s.search.Text()
	step, submit := searchKeys(g, &s.search)
	if before != s.search.Text() {
		if s.bar.messages != nil {
			s.searchMessages()
		}
		s.bar.open = false
		s.threadIndex = 0
		s.threads.ScrollTo(0)
	}
	if step == 0 && !submit {
		return
	}
	if s.bar.open {
		s.bar.choice = min(len(threadFilters)-1, max(0, s.bar.choice+step))
		if submit {
			s.setThreadFilter(s.bar.choice)
		}
		return
	}
	rows := s.filteredThreads()
	if len(rows) == 0 {
		return
	}
	s.threadIndex = min(len(rows)-1, max(0, s.threadIndex+step))
	pos := s.threads.Position
	if s.threadIndex < pos.First || s.threadIndex >= pos.First+pos.Count-1 {
		s.threads.ScrollTo(max(0, s.threadIndex-1))
	}
	if submit && !s.busy() {
		s.chooseThread(rows[s.threadIndex])
	}
}

func shortcutGuide() [][2]string {
	mod := shortcutLabel
	return [][2]string{
		{"Zoom in", mod("+") + " / " + mod("=")}, {"Zoom out", mod("-")}, {"Reset zoom", mod("0")},
		{"Next or previous match", "Enter / Shift+Enter"}, {"Rename thread", "F2"},
		{"Run project action", mod("Alt+1–9")}, {"Select thread or project", mod("1–9")}, {"Next or previous thread", "Ctrl+Tab / Ctrl+Shift+Tab"},
		{"Save in Themes", mod("S")}, {"Providers", mod("Shift+M")}, {"New line", "Shift+Enter"},
		{"Stop turn", mod(".")}, {"Decline, close or stop", "Esc"}, {"Keybindings", "F1 / " + mod("/")},
	}
}

// Give the current choice real Gio focus, so Tab, Enter and Space keep
// using the same Clickable and action as a pointer click.
func (s *screen) focusPicker(g C, choices []string, active, first int) {
	focus := s.focusChoice
	s.focusChoice = false
	for i, id := range choices {
		if b := s.buttons[id]; !focus && b != nil && g.Focused(b) {
			active = i
		}
	}
	for {
		ev, ok := g.Event(key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow})
		if !ok {
			break
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press {
			if k.Name == key.NameUpArrow {
				active = max(0, active-1)
			} else {
				active = min(len(choices)-1, active+1)
			}
			focus = true
		}
	}
	if !focus {
		return
	}
	id := choices[active]
	if s.buttons[id] == nil {
		s.buttons[id] = &widget.Clickable{}
	}
	g.Execute(key.FocusCmd{Tag: s.buttons[id]})
	pos := s.panelList.Position
	if first+active < pos.First || first+active >= pos.First+pos.Count-1 {
		s.panelList.ScrollTo(max(0, first+active-1))
	}
}
