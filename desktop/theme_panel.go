package main

import (
	"slices"
	"strconv"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

type themePanel struct {
	saved         themeFile
	options       []themeSpec
	index         int
	preview       palette
	edit, confirm bool
	fields        [6]widget.Editor
	draft         themeSpec
	loadErr       error
	problem       string
}

func openThemes() *themePanel {
	f, err := readThemes()
	p := &themePanel{saved: f, options: f.all(), loadErr: err}
	p.selectTheme(slices.IndexFunc(p.options, func(t themeSpec) bool { return t.Name == f.Active }))
	return p
}

// Keep the applied name and colors together. A preview is temporary.
func (s *screen) loadThemes() *themePanel {
	p := openThemes()
	s.applied, s.themeName = p.preview, p.saved.Active
	return p
}

func (p *themePanel) selectTheme(i int) {
	p.index = i
	p.preview, _ = p.options[i].palette()
	p.edit, p.confirm = false, false
	p.problem = ""
}

func (s *screen) editTheme() {
	p := s.themes
	t := p.options[p.index]
	if p.index < len(presets) {
		t.Name = ""
	}
	p.draft = t
	p.edit = true
	p.problem = ""
	set := func(e *widget.Editor, value string) {
		*e = widget.Editor{SingleLine: true}
		e.SetText(value)
		e.SetCaret(e.Len(), 0)
	}
	set(&p.fields[0], t.Name)
	for i, color := range t.colors() {
		set(&p.fields[i+1], color)
	}
	s.panelList.ScrollTo(0)
	s.focus = &p.fields[0]
}

func (p *themePanel) update(g C) {
	for i := range p.fields {
		for {
			if _, ok := p.fields[i].Update(g); !ok {
				break
			}
		}
	}
	f := &p.fields
	t := themeSpec{strings.TrimSpace(f[0].Text()), f[1].Text(), f[2].Text(), f[3].Text(), f[4].Text(), f[5].Text()}
	if t == p.draft {
		return
	}
	p.draft = t
	p.confirm = false
	p.problem = ""
	colors, err := t.palette()
	if err != nil {
		p.problem = err.Error()
		return
	}
	p.preview = colors
}

func (s *screen) updateThemes(g C) {
	p := s.themes
	if p.edit {
		p.update(g)
	}
	for {
		ev, ok := g.Event(key.Filter{Name: "S", Required: key.ModShortcut})
		if !ok {
			return
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press && !p.confirm && p.loadErr == nil {
			s.saveTheme(false)
			return
		}
	}
}

func (s *screen) saveTheme(remove bool) {
	p := s.themes
	if p.loadErr != nil || remove && (!p.confirm || p.index < len(presets)) {
		return
	}
	next := p.saved
	next.Active = p.options[p.index].Name
	if remove {
		i := p.index - len(presets)
		next.Custom = slices.Delete(slices.Clone(next.Custom), i, i+1)
		next.Active = p.saved.Active
		if next.Active == p.options[p.index].Name {
			next.Active = presets[0].Name
		}
	} else if p.edit {
		next.Active = p.draft.Name
		next.Custom = slices.Clone(next.Custom)
		if p.index >= len(presets) && strings.EqualFold(p.options[p.index].Name, p.draft.Name) {
			next.Custom[p.index-len(presets)] = p.draft
		} else {
			next.Custom = append(next.Custom, p.draft)
		}
	}
	if err := next.save(p.saved); err != nil {
		p.problem = err.Error()
		return
	}
	for _, t := range next.all() {
		if t.Name == next.Active {
			s.applied, _ = t.palette()
			s.themeName = t.Name
			break
		}
	}
	s.back()
}

func (s *screen) closeThemeEditor() {
	p := s.themes
	p.selectTheme(p.index)
	s.panelList.ScrollTo(p.index)
	s.focusChoice = true
}

// The Settings shortcut applies a preset immediately. The picker still
// previews changes until the user chooses Apply.
func (s *screen) usePreset(t themeSpec) {
	file, err := readThemes()
	if err == nil {
		next := file
		next.Active = t.Name
		err = next.save(file)
	}
	if err != nil {
		s.pageError = err.Error()
		return
	}
	s.pageError = ""
	s.applied, _ = t.palette()
	s.themeName = t.Name
}

func swatch(c, edge ink) W {
	return surface(c, edge, 5, layout.Spacer{Width: 20, Height: 20}.Layout)
}

func (s *screen) themeRow(id string, i int) W {
	p := s.themes
	t := p.options[i]
	selected := p.index == i
	return wide(s.click(id, func() { p.selectTheme(i); s.focusChoice = true }, func(bg, fg ink) W {
		children := []layout.FlexChild{flex(s.label(t.Name, 14, s.fg, selected)), gap(8)}
		for _, v := range t.colors() {
			c, _ := parseColor(v)
			children = append(children, rigid(swatch(c, s.border)), gap(3))
		}
		children = append(children, gap(5))
		if selected {
			children = append(children, rigid(s.icon(icons.ActionDone, s.fg, 16)))
		} else {
			children = append(children, gap(16))
		}
		return surface(bg, ink{}, 7, pad(10, 10, row(children...)))
	}, selected))
}

func (s *screen) accents(g C) D {
	p := s.themes
	var colors []layout.FlexChild
	swatches := []string{"#8CB7FF", "#77D5D9", "#8CDAB2", "#EDC478", "#FF957C", "#E79CC1", "#C6A2FF", "#E6E5E2"}
	if s.light {
		swatches = []string{"#225FBE", "#116B73", "#267344", "#946012", "#B33B25", "#AC3267", "#7241B6", "#27272A"}
	}
	for i, value := range swatches {
		c, _ := parseColor(value)
		choose := func() {
			e := &p.fields[5]
			e.SetText(value)
			e.SetCaret(e.Len(), 0)
			s.focus = e
		}
		colors = append(colors, flex(s.click("accent-"+strconv.Itoa(i), choose, func(bg, fg ink) W {
			edge := s.border
			if bg.A != 0 || c == p.preview.accent {
				edge = s.fg
			}
			return center(pad(2, 3, swatch(c, edge)))
		}, false)))
	}
	return row(colors...)(g)
}

func (s *screen) themeView(g C) D {
	p := s.themes
	title := "Themes"
	var rows []W
	var footer []layout.FlexChild
	save := func() { s.saveTheme(false) }
	if p.loadErr != nil {
		save = nil
	}
	if !p.edit {
		ids := make([]string, len(p.options))
		for i := range p.options {
			ids[i] = "theme-choice-" + strconv.Itoa(i)
			rows = append(rows, s.themeRow(ids[i], i))
		}
		s.focusPicker(g, ids, p.index, 0)
		customize := "Customize"
		if p.index >= len(presets) {
			customize = "Edit theme"
		}
		footer = []layout.FlexChild{space(), rigid(s.button("customize", customize, icons.ContentCreate, false, s.editTheme)), gap(10), rigid(s.primary("apply-theme", "Apply", nil, save))}
	} else {
		title = "Custom theme"
		rows = append(rows, s.edit(&p.fields[0], "Theme name"))
		for i, label := range colorLabels {
			c, _ := parseColor(p.fields[i+1].Text())
			rows = append(rows, row(rigid(swatch(c, s.border)), gap(9), flex(s.label(label, 13, s.fg, false)), rigid(width(122, s.edit(&p.fields[i+1], "#RRGGBB")))))
		}
		rows = append(rows, s.accents, s.label("Pick an accent or enter a hex color.", 12, s.muted, false))
		caption := "Save theme"
		if p.index >= len(presets) {
			if !strings.EqualFold(p.draft.Name, p.options[p.index].Name) {
				caption = "Save as new"
			}
			if p.confirm {
				footer = []layout.FlexChild{rigid(s.button("keep-theme", "Cancel", nil, false, func() { p.confirm = false })), space(), rigid(s.primary("remove-theme", "Confirm delete", nil, func() { s.saveTheme(true) }))}
			} else {
				footer = append(footer, rigid(s.button("delete-theme", "Delete", icons.ActionDelete, false, func() { p.confirm = true })))
			}
		}
		if !p.confirm {
			footer = append(footer, space(), rigid(s.primary("save-theme", caption, nil, save)))
		}
	}
	heading := []layout.FlexChild{gap(9)}
	if p.edit {
		heading = []layout.FlexChild{rigid(s.button("theme-back", "", icons.NavigationArrowBack, false, s.closeThemeEditor)), gap(5)}
	}
	top := row(append(heading, flex(s.label(title, 16, s.fg, true)),
		rigid(s.button("theme-cancel", "Cancel", nil, false, func() { s.back() })))...)
	list := s.list(&s.panelList, len(rows), func(g C, i int) D { return pad(0, 4, rows[i])(g) })
	var parts []layout.FlexChild
	if p.edit {
		parts = append(parts, rigid(top), gap(10))
	}
	// Size to the choices when they fit, reserving access to the actions
	// even when the list or the custom editor needs to scroll.
	parts = append(parts, flex(func(g C) D {
		g.Constraints.Min.Y = 0
		return list(g)
	}), gap(8), rigid(s.lineRule), gap(12))
	problem := p.problem
	if p.confirm && problem == "" {
		problem = "Delete “" + p.options[p.index].Name + "”?"
	}
	if p.loadErr != nil {
		problem = p.loadErr.Error()
	}
	if problem != "" {
		parts = append(parts, rigid(s.body(problem, s.warn, false)), gap(8))
	}
	parts = append(parts, rigid(row(footer...)))
	return pad(16, 12, col(parts...))(g)
}
