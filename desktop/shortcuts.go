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
		key.Filter{Name: key.NameEscape}, key.Filter{Name: key.NameF1},
		key.Filter{Name: key.NameTab, Required: key.ModCtrl, Optional: key.ModShift},
	}
	add := func(required, optional key.Modifiers, names ...key.Name) {
		for _, name := range names {
			filters = append(filters, key.Filter{Name: name, Required: required, Optional: optional})
		}
	}
	add(key.ModShortcut, key.ModShift, "+", "=", "-", "_", "M", "P")
	add(key.ModShortcut, 0, "0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
		"B", "K", "L", "N", "O", "F", ",", ".", "/", key.NameEnter, key.NameReturn)
	add(key.ModShortcut|key.ModShift, 0, "A", "B", "J", "D", "E", "G", "T", "U")
	return filters
}()

func (s *screen) shortcuts(g C) C {
	for {
		ev, ok := g.Event(shortcutFilters...)
		if !ok {
			break
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press {
			s.shortcut(g, k)
		}
	}
	// Apply the multiplier to the current monitor's metrics once per frame.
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
	switch k.Name {
	case "+", "=":
		s.zoom = min(100, s.zoom+10)
		return
	case "-", "_":
		s.zoom = max(-30, s.zoom-10)
		return
	case "0":
		s.zoom = 0
		return
	case key.NameEscape:
		switch {
		case s.pending != nil:
			s.respond(decision{})
		case s.find.open:
			s.closeFind()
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
	switch k.Name {
	case "B":
		if k.Modifiers.Contain(key.ModShift) {
			s.openPanel("Browser")
		} else {
			s.toggleSidebar()
		}
	case "J":
		s.openPanel("Subagents")
	case "L":
		s.show("")
	case "F":
		s.openFind()
	case key.NameEnter, key.NameReturn:
		if g.Focused(&s.editor) && (s.panel == "" || s.split) {
			s.submit()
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
	case "K":
		s.openSearch()
	case "N":
		s.action("open", "")()
	case "O":
		s.show("Open project")
	case ",":
		s.show("Settings")
	case "M":
		if s.panel != "Connection" {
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
	case "D":
		s.openPanel("Mode")
	case "E":
		s.openPanel("Effort")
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
			s.action("open", rows[i].id)()
		}
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if rows, i := s.filteredThreads(), int(k.Name[0]-'1'); i < len(rows) {
			s.action("open", rows[i].id)()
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
	s.searching = false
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
		s.threadIndex = 0
		s.threads.ScrollTo(0)
	}
	if step == 0 && !submit {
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
		s.action("open", rows[s.threadIndex].id)()
	}
}

func shortcutGuide() [][2]string {
	mod := shortcutLabel
	return [][2]string{
		{"Zoom in", mod("+") + "  /  " + mod("=")}, {"Zoom out", mod("−")}, {"Reset zoom", mod("0")},
		{"Toggle sidebar", mod("B")}, {"Focus composer", mod("L")}, {"Find in chat or file", mod("F")},
		{"Next / previous match", "Enter / Shift+Enter"},
		{"Search threads", mod("K")}, {"Pick thread, mode or effort", "↑  ↓  Enter"},
		{"New thread or resume draft", mod("N")}, {"Open project", mod("O")},
		{"Select thread", mod("1–9")}, {"Next / previous thread", "Ctrl+Tab / Ctrl+Shift+Tab"},
		{"Commands", mod("Shift+P")}, {"Mode", mod("Shift+D")}, {"Model", mod("M") + "  /  " + mod("Shift+M")},
		{"Themes", mod("Shift+T")}, {"Save in Themes", mod("S")}, {"Settings", mod(",")}, {"Effort", mod("Shift+E")}, {"Permissions", mod("Shift+A")},
		{"Browser", mod("Shift+B")}, {"Subagents", mod("Shift+J")}, {"Files", mod("P")}, {"Changes", mod("Shift+G")}, {"Activity", mod("Shift+U")},
		{"Send or queue", "Enter / " + mod("Enter")}, {"New line", "Shift+Enter"},
		{"Stop turn", mod(".")}, {"Decline, close or stop", "Esc"}, {"Keyboard shortcuts", "F1 / " + mod("/")},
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
