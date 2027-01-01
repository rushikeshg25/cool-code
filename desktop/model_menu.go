package main

import (
	"image"
	"slices"
	"strconv"
	"strings"

	"gioui.org/font"
	gioevent "gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// The empty preference follows the CLI/project. "default" explicitly leaves
// reasoning to the provider, even if the project configured an effort.

func modelEfforts(provider, id string) []string {
	return append([]string{"", "default"}, llm.Efforts(provider, id)...)
}

func defaultLabel(level string) string {
	switch level {
	case "":
		return "Configured"
	case "default":
		return "Provider Default"
	}
	return effortLabel(level)
}

func effortLabel(level string) string {
	switch level {
	case "", "default":
		return "Default"
	case "xhigh":
		return "Extra High"
	}
	return upperFirst(level)
}

type modelMenu struct {
	provider   string
	models     []llm.ModelInfo
	current    string
	search     widget.Editor
	list       widget.List
	index      int
	reasoning  bool
	viewport   image.Point
	listSize   image.Point
	listHeight int
	centered   bool
}

func (s *screen) openModelMenu(reasoning bool) {
	if s.busy() || s.pending != nil {
		return
	}
	if !s.connected {
		s.openPanel("Connection")
		return
	}
	s.providerMenu(s.provider, reasoning)
}

func (s *screen) providerMenu(provider string, reasoning bool) {
	if !s.split || !dockPage(s.panel) {
		s.show("")
	}
	s.drawer = false
	s.pageError = ""
	m := &modelMenu{provider: provider}
	if s.connected && provider == s.provider {
		m.current, m.models = s.model, s.models
	}
	m.list.Axis = layout.Vertical
	m.search.SingleLine = true
	s.modelMenu = m
	s.menuPage(reasoning && supportsEffort(s.provider))
}

func (s *screen) menuPage(reasoning bool) {
	m := s.modelMenu
	m.reasoning = reasoning
	m.index = 0
	m.list.Position = layout.Position{}
	if reasoning {
		if s.formAction == "catalog" {
			s.stop()
			s.formAction = ""
		}
		s.pageError = ""
		m.index = max(0, slices.Index(s.modelOptions(), s.effort))
		s.focus = nil
	} else {
		s.focus = &m.search
		if len(m.models) == 0 && !s.busy() {
			s.refreshModels()
		}
	}
}

func (s *screen) refreshModels() {
	s.startForm(request{action: "catalog", provider: s.modelMenu.provider})
}

func (s *screen) closeModelMenu() {
	if s.formAction == "catalog" {
		s.stop()
		s.formAction = ""
	}
	s.modelMenu = nil
	s.pageError = ""
	s.focus = &s.editor
}

func (s *screen) selectChatOption(action, value string) {
	if s.busy() {
		return
	}
	s.startForm(request{action: action, value: value, provider: s.modelMenu.provider})
	s.formAction = "picker"
}

// Keep the active model first unless the search picks out an exact match.
// A private ID still works even when catalog discovery fails.
func (s *screen) modelOptions() []string {
	m := s.modelMenu
	if m.reasoning {
		return modelEfforts(m.provider, m.current)[1:]
	}
	query := strings.TrimSpace(m.search.Text())
	q := strings.ToLower(query)
	// The visible label replaces hyphens with spaces. Normalize the
	// query once instead of formatting every model on every frame.
	qID := strings.ReplaceAll(q, " ", "-")
	claudeID := strings.ReplaceAll(qID, ".", "-")
	matches := func(id, name string) bool {
		if q == "" {
			return true
		}
		id = strings.ToLower(id)
		return strings.Contains(id, qID) || strings.Contains(strings.ToLower(name), q) ||
			(claudeID != qID && strings.Contains(id, "claude-") && strings.Contains(id, claudeID))
	}
	var ids []string
	if q == "" {
		ids = make([]string, 0, len(m.models)+1)
	}
	current := m.current != "" && matches(m.current, "")
	if current {
		ids = append(ids, m.current)
	}
	for _, model := range m.models {
		if model.ID == m.current {
			if !current && matches(model.ID, model.Name) {
				ids = slices.Insert(ids, 0, m.current)
			}
		} else if matches(model.ID, model.Name) {
			ids = append(ids, model.ID)
		}
	}
	if query == "" {
		return ids
	}
	exact := slices.Index(ids, query)
	if exact < 0 {
		exact = slices.IndexFunc(ids, func(id string) bool {
			return strings.EqualFold(id, qID) || (claudeID != qID && strings.EqualFold(id, claudeID) && strings.EqualFold(modelLabel(id), query))
		})
		if !strings.ContainsAny(query, " \t") {
			ids = append(ids, query)
		}
	}
	if exact > 0 {
		id := ids[exact]
		copy(ids[1:], ids[:exact])
		ids[0] = id
	}
	return ids
}

func (s *screen) chooseModelOption(value string) {
	if s.modelMenu.reasoning {
		s.selectChatOption("effort", value)
	} else if value == s.modelMenu.current {
		s.closeModelMenu()
	} else {
		s.selectChatOption("model", value)
	}
}

func (s *screen) updateModelMenu(g C) {
	m := s.modelMenu
	if _, ok := g.Event(pointer.Filter{Target: m, Kinds: pointer.Press}); ok {
		s.closeModelMenu()
		return
	}
	var step int
	var enter bool
	if m.reasoning {
		if g.Focused(&s.editor) || g.Focused(&m.search) {
			g.Execute(key.FocusCmd{})
		}
		for {
			ev, ok := g.Event(key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow}, key.Filter{Name: key.NameEnter}, key.Filter{Name: key.NameReturn})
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
					enter = true
				}
			}
		}
	} else {
		before := m.search.Text()
		step, enter = searchKeys(g, &m.search)
		if m.search.Text() != before {
			m.index = 0
			m.list.ScrollTo(0)
		}
	}
	if step == 0 && !enter {
		return
	}
	options := s.modelOptions()
	if len(options) == 0 {
		return
	}
	m.index = min(len(options)-1, max(0, m.index+step))
	pos := m.list.Position
	if m.index <= pos.First || m.index >= pos.First+pos.Count-1 {
		// A short list may fit just one wrapped model ID. Don't leave
		// the keyboard selection clipped behind its previous row.
		first := m.index
		if pos.Count > 3 && m.index > pos.First {
			first--
		}
		m.list.ScrollTo(first)
	}
	if enter {
		s.chooseModelOption(options[m.index])
	}
}

func (s *screen) modelBackdrop(g C) {
	m := s.modelMenu
	m.viewport = g.Constraints.Max
	m.centered = m.viewport.Y < g.Dp(540) || m.viewport.X < g.Dp(465) || s.panel != "" && m.viewport.X < g.Dp(930)
	rec := op.Record(g.Ops)
	area := clip.Rect{Max: m.viewport}.Push(g.Ops)
	gioevent.Op(g.Ops, m)
	area.Pop()
	op.Defer(g.Ops, rec.Stop())
	if m.centered {
		rec = op.Record(g.Ops)
		center(pad(8, 8, s.modelPopup))(g)
		op.Defer(g.Ops, rec.Stop())
	}
}

func (s *screen) modelPicker(bg, fg ink) W {
	return func(g C) D {
		// At high zoom, keep both labels legible in the same toolbar height.
		if s.connected && supportsEffort(s.provider) && g.Constraints.Max.X < g.Dp(196) {
			effort := s.label(effortLabel(s.effort), 11, fg, false)
			if s.fast {
				effort = row(rigid(s.icon(icons.ImageFlashOn, s.accentText, 12)), gap(3), flex(effort))
			}
			labels := col(rigid(s.label(modelLabel(s.model), 12, fg, true)), rigid(effort))
			return surface(bg, ink{}, 6, pad(3, 1, row(
				rigid(s.icon(modelLogo(s.model), fg, 16)), gap(5), flex(labels), gap(3),
				rigid(s.icon(icons.NavigationExpandMore, fg, 14)),
			)))(g)
		}
		return s.inlineModelPicker(bg, fg)(g)
	}
}

func (s *screen) inlineModelPicker(bg, fg ink) W {
	name := "Connect provider"
	var parts []layout.FlexChild
	if s.connected {
		name = modelLabel(s.model)
		if s.fast {
			parts = append(parts, rigid(s.label("Fast", 12, s.accentText, true)), gap(6))
		}
		parts = append(parts, rigid(s.icon(modelLogo(s.model), fg, 16)), gap(6))
	}
	// Ellipsize only the name. Keep the effort and menu arrow beside it
	// without expanding the hit target over unused composer space.
	parts = append(parts, flex(func(g C) D {
		g.Constraints.Min.X = 0
		return s.label(name, 13, fg, false)(g)
	}))
	if s.connected && supportsEffort(s.provider) {
		parts = append(parts, gap(6), rigid(s.label("·", 13, fg, false)), gap(6), rigid(s.label(effortLabel(s.effort), 13, fg, false)))
	}
	parts = append(parts, gap(5), rigid(s.icon(icons.NavigationExpandMore, fg, 14)))
	return surface(bg, ink{}, 6, pad(8, 7, row(parts...)))
}

func (s *screen) modelButton(g C) D {
	d := s.click("model", s.idle(func() { s.openModelMenu(false) }), s.modelPicker, false)(g)
	if m := s.modelMenu; m != nil && !m.centered {
		rec := op.Record(g.Ops)
		g.Constraints = layout.Constraints{Max: image.Pt(min(g.Dp(364), g.Constraints.Max.X+g.Dp(55)), m.viewport.Y/2)}
		size := s.modelPopup(g).Size
		draw := rec.Stop()
		rec = op.Record(g.Ops)
		at := op.Offset(image.Pt(d.Size.X-size.X, -size.Y-g.Dp(6))).Push(g.Ops)
		draw.Add(g.Ops)
		at.Pop()
		op.Defer(g.Ops, rec.Stop())
	}
	return d
}

func (s *screen) modelPopup(g C) D {
	m := s.modelMenu
	options := s.modelOptions()
	short := g.Constraints.Max.Y < g.Dp(280)
	inset := unit.Dp(8)
	if short || m.reasoning {
		inset = 5
	}
	var rows []layout.FlexChild
	if m.reasoning {
		rows = append(rows, rigid(row(rigid(s.button("models-back", "", icons.NavigationArrowBack, false, func() { s.menuPage(false) })), gap(6), flex(s.label("Reasoning", 14, s.fg, true)))))
	} else {
		title := providerLabel(m.provider)
		if s.formAction == "catalog" {
			title += "  ·  Loading…"
		}
		refresh := s.toolButton("refresh-models", "Refresh models", icons.NavigationRefresh, s.idle(s.refreshModels))
		// Reserve room for two wrapped IDs even with both chat options visible.
		if short {
			hint := "Search " + title + " or enter ID"
			if s.formAction == "catalog" {
				hint = title
			}
			rows = append(rows, rigid(row(flex(s.edit(&m.search, hint)), gap(4), rigid(refresh))))
		} else {
			rows = append(rows, rigid(row(flex(pad(9, 0, s.label(title, 13, s.muted, true))), rigid(refresh))),
				gap(4), rigid(s.edit(&m.search, "Search or enter a model ID")))
		}
	}
	list := s.list(&m.list, len(options), func(g C, i int) D {
		value := options[i]
		label, selected := value, value == m.current
		if m.reasoning {
			label, selected = effortLabel(value), effortLabel(value) == effortLabel(s.effort)
		} else if !selected && value == strings.TrimSpace(m.search.Text()) && !slices.ContainsFunc(m.models, func(model llm.ModelInfo) bool { return model.ID == value }) {
			label = "Use ID  ·  " + value
		} else {
			label = modelLabel(value)
		}
		return wide(s.click("chat-option-"+strconv.Itoa(i), s.idle(func() { s.chooseModelOption(value) }), func(bg, fg ink) W {
			mark := layout.Spacer{Width: 16, Height: 16}.Layout
			if selected {
				mark = s.icon(icons.ActionDone, s.accentText, 16)
			}
			text := material.Label(s.theme, 14, label)
			text.Color, text.MaxLines = s.fg, 2
			if selected {
				text.Font.Weight = font.SemiBold
			}
			var parts []layout.FlexChild
			if !m.reasoning {
				parts = append(parts, rigid(s.icon(modelLogo(value), s.fg, 16)), gap(9))
			}
			parts = append(parts, flex(text.Layout), gap(6), rigid(mark))
			return surface(bg, ink{}, 6, pad(10, inset, row(parts...)))
		}, i == m.index))(g)
	})
	rows = append(rows, gap(6), flex(func(g C) D {
		g.Constraints.Min.Y = 0
		g.Constraints.Max.Y = min(g.Constraints.Max.Y, g.Dp(216))
		if m.listSize != g.Constraints.Max {
			m.listSize = g.Constraints.Max
			m.listHeight = 0
			m.list.ScrollTo(m.index)
		}
		// The popup is anchored above the composer. Keep the search field
		// under the pointer as filtering removes rows.
		if !m.reasoning && m.search.Len() > 0 {
			g.Constraints.Min.Y = m.listHeight
			if len(options) == 0 && s.pageError == "" && s.formAction != "catalog" {
				return center(s.label("No matching models", 13, s.muted, false))(g)
			}
		}
		d := list(g)
		if !m.reasoning {
			m.listHeight = d.Size.Y
		}
		return d
	}))
	if s.pageError != "" {
		problem := material.Label(s.theme, 12, s.pageError)
		problem.Color, problem.MaxLines = s.warn, 2
		rows = append(rows, gap(4), rigid(pad(8, 0, problem.Layout)))
	}
	if !m.reasoning && m.current != "" {
		if supportsEffort(m.provider) {
			rows = append(rows, gap(3), rigid(s.lineRule), gap(3), rigid(wide(s.click("chat-reasoning", func() { s.menuPage(true) }, func(bg, fg ink) W {
				return surface(bg, ink{}, 7, pad(16, 8, row(flex(s.label("Reasoning", 13, s.fg, true)), rigid(s.label(effortLabel(s.effort), 13, fg, false)), gap(6), rigid(s.icon(icons.NavigationChevronRight, fg, 15)))))
			}, false))))
		}
		if s.canFast {
			rows = append(rows, rigid(s.toggleRow("chat-fast", "Fast mode · may cost more", "", s.fast, s.idle(func() { s.selectChatOption("fast", "") }))))
		}
	}
	// Wrap long model IDs and errors, then limit the popup's hit area to
	// the measured content so clicks just outside it still dismiss it.
	g.Constraints.Min.Y = 0
	rec := op.Record(g.Ops)
	d := width(364, surface(s.rail, s.border, 12, pad(8, 8, col(rows...))))(g)
	draw := rec.Stop()
	area := clip.Rect{Max: d.Size}.Push(g.Ops)
	defer area.Pop()
	gioevent.Op(g.Ops, &m.list)
	draw.Add(g.Ops)
	return d
}
