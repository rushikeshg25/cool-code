package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"

	gioevent "gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

const bindingFile = "desktop-keybindings.json"
const (
	outside      = "Outside terminal"
	everywhere   = "Always"
	paneOnly     = "Right pane open"
	composerOnly = "Composer focused"
)

var contexts = []string{outside, everywhere, paneOnly, composerOnly}

type bindingSpec struct{ id, label, keys, when string }

var bindable = []bindingSpec{
	{"commands", "Command palette", "Shift+P", outside},
	{"editor", "Open in favorite editor", "Alt+O", outside},
	{"files", "File picker", "P", outside},
	{"back", "Go back", "[", outside},
	{"forward", "Go forward", "]", outside},
	{"search", "Search project", "Shift+F", outside},
	{"close", "Close right pane", "W", paneOnly},
	{"new-tool", "Choose another tool", "T", paneOnly},
	{"toggle", "Toggle right pane", "Alt+B", everywhere},
	{"sidebar", "Toggle sidebar", "B", outside},
	{"threads", "Search threads", "K", outside},
	{"project", "Open project", "O", outside},
	{"new", "New thread", "N", outside},
	{"focus", "Focus composer", "L", everywhere},
	{"find", "Find in view", "F", outside},
	{"terminal", "Terminal", "`", everywhere},
	{"browser", "Browser", "Shift+B", outside},
	{"changes", "Changes", "Shift+G", outside},
	{"activity", "Activity", "Shift+U", outside},
	{"agent", "Inspect agent", "Shift+J", outside},
	{"aside", "Side chat", "Alt+J", outside},
	{"voice", "Dictation", "Shift+Space", outside},
	{"model", "Model and reasoning", "M", outside},
	{"effort", "Reasoning effort", "Shift+E", outside},
	{"permissions", "Permissions", "Shift+A", outside},
	{"appearance", "Appearance", "Shift+T", outside},
	{"settings", "Settings", ",", outside},
}

type shortcut struct{ Key, Extra, When string }
type bindingPrefs struct {
	Scopes map[string]map[string]shortcut
	Editor string
}
type keyState struct {
	prefs              bindingPrefs
	project, add, json bool
	record             string
	active             map[chord]bindingSpec
	filters            []gioevent.Filter
}
type chord struct {
	name key.Name
	mods key.Modifiers
}

func parseChord(raw string) (chord, error) {
	original := raw
	mod := key.ModShortcut
	if strings.HasPrefix(raw, "Alt+") {
		mod |= key.ModAlt
		raw = strings.TrimPrefix(raw, "Alt+")
	}
	if strings.HasPrefix(raw, "Shift+") {
		mod |= key.ModShift
		raw = strings.TrimPrefix(raw, "Shift+")
	}
	c := chord{key.Name(raw), mod}
	valid := (len(raw) == 1 && strings.Contains("ABCDEFGHIJKLMNOPQRSTUVWXYZ[],`", raw)) || raw == "Space"
	if !valid || (mod == key.ModShortcut && strings.Contains("ACVXSZY", raw)) || (mod == key.ModShortcut|key.ModShift && strings.Contains("CVZSM", raw)) {
		return chord{}, fmt.Errorf("Unavailable shortcut %s. Use a letter with Ctrl or Cmd and optional Shift or Alt.", original)
	}
	return c, nil
}
func chordName(k key.Event) string {
	text := ""
	if k.Modifiers.Contain(key.ModAlt) {
		text += "Alt+"
	}
	if k.Modifiers.Contain(key.ModShift) {
		text += "Shift+"
	}
	return text + string(k.Name)
}
func (p bindingPrefs) value(root string, b bindingSpec) shortcut {
	v := shortcut{Key: b.keys, When: b.when}
	for _, scope := range []string{"", root} {
		if saved, ok := p.Scopes[scope][b.id]; ok {
			v = saved
		}
	}
	return v
}
func (p bindingPrefs) resolve(root string) (map[chord]bindingSpec, error) {
	used := map[chord]bindingSpec{}
	for _, b := range bindable {
		v := p.value(root, b)
		if !slices.Contains(contexts, v.When) {
			return nil, errors.New("Invalid shortcut context")
		}
		b.when = v.When
		for _, raw := range []string{v.Key, v.Extra} {
			if raw == "" {
				continue
			}
			c, err := parseChord(raw)
			if err != nil {
				return nil, err
			}
			if old, ok := used[c]; ok {
				return nil, fmt.Errorf("%s is already assigned to %s", shortcutLabel(raw), old.label)
			}
			used[c] = b
		}
	}
	return used, nil
}
func (s *screen) installKeys(p bindingPrefs) error {
	active, err := p.resolve(s.root)
	if err != nil {
		return err
	}
	s.keys.prefs = p
	s.keys.active = active
	s.keys.filters = slices.Clone(shortcutFilters)
	for _, number := range "123456789" {
		s.keys.filters = append(s.keys.filters, key.Filter{Name: key.Name(string(number)), Required: key.ModShortcut | key.ModAlt})
	}
	for c := range active {
		s.keys.filters = append(s.keys.filters, key.Filter{Name: c.name, Required: c.mods})
	}
	return nil
}
func (s *screen) loadKeys() {
	p, err := readLocal[bindingPrefs](bindingFile)
	if err == nil {
		err = s.installKeys(p)
	}
	if err != nil {
		s.pageError = err.Error()
	}
}
func (s *screen) saveKeys(p bindingPrefs) {
	for scope := range p.Scopes {
		if _, err := p.resolve(scope); err != nil {
			s.pageError = err.Error()
			return
		}
	}
	if err := saveLocal(bindingFile, s.keys.prefs, p); err != nil {
		s.pageError = err.Error()
		return
	}
	s.pageError = ""
	_ = s.installKeys(p)
	s.keys.add = false
}
func (s *screen) keyScope() string {
	if s.keys.project {
		return s.root
	}
	return ""
}
func (s *screen) changeBinding(id string, next *shortcut) {
	p := s.keys.prefs
	scope := s.keyScope()
	p.Scopes = maps.Clone(p.Scopes)
	if p.Scopes == nil {
		p.Scopes = map[string]map[string]shortcut{}
	}
	m := maps.Clone(p.Scopes[scope])
	if m == nil {
		m = map[string]shortcut{}
	}
	if next == nil {
		delete(m, id)
	} else {
		m[id] = *next
	}
	p.Scopes[scope] = m
	s.saveKeys(p)
}
func (s *screen) captureKey(k key.Event) {
	// Gio sends a press for each modifier in a chord on some platforms.
	switch k.Name {
	case key.NameCtrl, key.NameShift, key.NameAlt, key.NameSuper, key.NameCommand:
		return
	}
	id := s.keys.record
	if k.Name == key.NameEscape {
		s.keys.record = ""
		s.pageError = ""
		return
	}
	if !k.Modifiers.Contain(key.ModShortcut) {
		s.pageError = "Hold Ctrl or Cmd with a letter. Escape cancels."
		return
	}
	for _, b := range bindable {
		if b.id == id {
			v := s.keys.prefs.value(s.keyScope(), b)
			if s.keys.add {
				v.Extra = chordName(k)
			} else {
				v.Key = chordName(k)
			}
			s.keys.record = ""
			s.changeBinding(id, &v)
			return
		}
	}
}
func (s *screen) bindingEvent(g C, k key.Event) bool {
	if s.keys.record != "" && s.panel == "Keyboard shortcuts" {
		s.captureKey(k)
		return true
	}
	c := chord{k.Name, k.Modifiers}
	b, ok := s.keys.active[c]
	if !ok {
		// A replaced shortcut must no longer reach its old switch case.
		for _, spec := range bindable {
			if orig, _ := parseChord(spec.keys); orig == c {
				return true
			}
		}
		return false
	}
	if s.pending != nil || s.menu != nil {
		return true
	}
	if b.when != everywhere && g.Focused(&s.terminal) {
		if t := s.terminal.session; s.modelMenu == nil && t != nil && t.running() {
			t.mu.Lock()
			s.terminal.key(g, k)
			t.mu.Unlock()
		}
		return true
	}
	if b.when == paneOnly && !dockPage(s.panel) || b.when == composerOnly && !g.Focused(&s.editor) {
		return true
	}
	if m := s.modelMenu; m != nil {
		if b.id == "model" && m.reasoning {
			s.menuPage(false)
		} else if b.id == "effort" && !m.reasoning && m.current != "" && supportsEffort(m.provider) {
			s.menuPage(true)
		}
		return true
	}
	switch b.id {
	case "back", "forward":
		step := -1
		if b.id == "forward" {
			step = 1
		}
		if fn := s.historyAction(step); fn != nil {
			fn()
		}
	case "toggle":
		if dockPage(s.panel) {
			s.show("")
		} else {
			s.toggleTool(launcher)
		}
	case "close":
		if dockPage(s.panel) {
			s.show("")
		}
	case "new-tool":
		if s.panel != launcher {
			s.toggleTool(launcher)
		}
	case "aside":
		s.openAside()
	case "search":
		if !s.busy() {
			s.show("Search project")
		}
	case "editor":
		if !s.busy() {
			s.launchEditor()
		}
	default:
		orig, _ := parseChord(b.keys)
		s.shortcut(g, key.Event{Name: orig.name, Modifiers: orig.mods, State: key.Press})
	}
	return true
}

var editors = []string{"Zed", "VS Code", "Cursor"}

func (p bindingPrefs) editorName() string {
	if slices.Contains(editors, p.Editor) {
		return p.Editor
	}
	return editors[0]
}
func (s *screen) launchEditor() {
	name := s.keys.prefs.editorName()
	program := map[string]string{"Zed": "zed", "VS Code": "code", "Cursor": "cursor"}[name]
	cmd := exec.Command(program, s.root)
	cmd.Env = terminalEnv(s.root)
	if err := cmd.Start(); err != nil {
		s.show("Keyboard shortcuts")
		s.pageError = "Could not start " + name + ". Check its launcher in PATH or choose another editor."
		return
	}
	go func() { _ = cmd.Wait() }()
}
func (s *screen) bindingRows() ([]W, W) {
	k := &s.keys
	scope := "All projects"
	if k.project {
		scope = "This project"
	}
	scopeButton := s.choice("key-scope", scope, func() { k.project = !k.project; s.panelList.ScrollTo(0); k.record = "" })
	top := func(g C) D {
		hint, action := "Search keybindings", "Add shortcut"
		if g.Constraints.Max.X < g.Dp(360) {
			hint, action = "Search", "Add"
		}
		add := s.button("key-add", action, icons.ContentAdd, k.add, func() { k.add = !k.add; k.record = ""; k.json = false })
		showJSON := s.button("key-json", "JSON", nil, k.json, func() { k.json = !k.json; k.record = "" })
		return row(flex(s.edit(&s.pageSearch, hint)), gap(6), rigid(add), gap(4), rigid(showJSON))(g)
	}
	if k.record != "" {
		for _, spec := range bindable {
			if spec.id == k.record {
				top = s.caption("Press a new shortcut for “"+spec.label+"” or Escape to cancel.", s.accentText)
				break
			}
		}
	}
	if k.json {
		raw, _ := json.MarshalIndent(k.prefs, "", "  ")
		return []W{s.caption("Saved overrides · ~/.coolcode/"+bindingFile, s.muted), s.body(string(raw), s.fg, true)}, top
	}
	editor := k.prefs.editorName()
	rows := []W{row(rigid(scopeButton), space(), rigid(s.choice("key-editor", editor, func() {
		p := k.prefs
		p.Editor = editors[(slices.Index(editors, editor)+1)%len(editors)]
		s.saveKeys(p)
	})))}
	if k.add {
		rows = append(rows, s.caption("Choose a command to add a second shortcut. Press Escape to cancel recording.", s.accentText))
	}
	q := strings.ToLower(strings.TrimSpace(s.pageSearch.Text()))
	first := len(rows)
	for _, b := range bindable {
		v := k.prefs.value(s.keyScope(), b)
		text := shortcutLabel(v.Key)
		if v.Extra != "" {
			text += " / " + shortcutLabel(v.Extra)
		}
		if !strings.Contains(strings.ToLower(b.label+" "+text+" "+v.When), q) {
			continue
		}
		rows = append(rows, func(g C) D {
			button := wide(s.click("bind-"+b.id, func() { k.record = b.id; s.pageError = ""; s.focus = nil; g.Execute(key.FocusCmd{}) }, func(bg, fg ink) W {
				return surface(bg, ink{}, 7, pad(10, 9, row(flex(s.label(b.label, 14, s.fg, false)), gap(6), rigid(s.keycap(text)))))
			}, k.record == b.id))
			when := s.button("when-"+b.id, v.When, icons.NavigationExpandMore, false, func() { v.When = contexts[(slices.Index(contexts, v.When)+1)%len(contexts)]; s.changeBinding(b.id, &v) })
			reset := (layout.Spacer{Width: 56}).Layout
			if _, changed := k.prefs.Scopes[s.keyScope()][b.id]; changed {
				reset = s.button("reset-"+b.id, "Reset", nil, false, func() { s.changeBinding(b.id, nil) })
			}
			if g.Constraints.Max.X < g.Dp(570) {
				return col(rigid(button), rigid(row(rigid(when), space(), rigid(reset))), rigid(s.lineRule))(g)
			}
			return col(rigid(row(flex(button), gap(5), rigid(when), gap(4), rigid(reset))), rigid(s.lineRule))(g)
		})
	}
	if q == "" {
		rows = append(rows, s.section("Fixed shortcuts"))
	}
	for _, pair := range shortcutGuide() {
		if strings.Contains(strings.ToLower(pair[0]+" "+pair[1]), q) {
			rows = append(rows, pad(10, 5, row(flex(s.label(pair[0], 13, s.muted, false)), rigid(s.keycap(pair[1])))))
		}
	}
	if len(rows) == first {
		rows = append(rows, pad(10, 12, s.caption("No matching shortcuts. Search by action, shortcut or focus condition.", s.muted)))
	}
	return rows, top
}

func (s *screen) searchProject() {
	q := strings.TrimSpace(s.pageSearch.Text())
	if q != "" && !s.busy() && s.pending == nil {
		s.pageError = ""
		s.results, s.lines = nil, nil
		s.start(request{action: "grep", value: q})
	}
}
