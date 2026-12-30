package main

import (
	"image"
	"slices"
	"strconv"
	"strings"

	gioevent "gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// The empty preference follows the CLI/project. "default" explicitly leaves
// reasoning to the provider, even if the project configured an effort.
var effortLevels = []string{"", "default", "minimal", "low", "medium", "high", "xhigh"}

func defaultLabel(level string) string {
	switch level {
	case "":
		return "Configured"
	case "default":
		return "Provider default"
	}
	return effortLabel(level)
}

func effortLabel(level string) string {
	switch level {
	case "", "default":
		return "Default"
	case "xhigh":
		return "Extra high"
	}
	return strings.ToUpper(level[:1]) + level[1:]
}

type modelMenu struct {
	provider  string
	models    []llm.ModelInfo
	current   string
	search    widget.Editor
	list      widget.List
	index     int
	reasoning bool
	viewport  image.Point
	centered  bool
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
		m.index = max(0, slices.Index(effortLevels, s.effort)-1)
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

// Pin the active model first. A custom ID still works with private or
// incomplete catalogs, and never requires a discovery call on startup.
func (s *screen) modelOptions() []string {
	m := s.modelMenu
	if m.reasoning {
		return effortLevels[1:]
	}
	query := strings.TrimSpace(m.search.Text())
	q := strings.ToLower(query)
	var ids []string
	if m.current != "" && strings.Contains(strings.ToLower(m.current), q) {
		ids = append(ids, m.current)
	}
	for _, model := range m.models {
		if model.ID != m.current && (q == "" || strings.Contains(strings.ToLower(model.ID+" "+model.Name), q)) {
			ids = append(ids, model.ID)
		}
	}
	if query != "" && !slices.Contains(ids, query) && !strings.ContainsAny(query, " \t") {
		ids = append(ids, query)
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
	if m.index < pos.First || m.index >= pos.First+pos.Count-1 {
		m.list.ScrollTo(max(0, m.index-1))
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

func (s *screen) modelButton(g C) D {
	label := "Connect provider"
	if s.connected {
		label = s.model
		if supportsEffort(s.provider) {
			label += "  ·  " + effortLabel(s.effort)
		}
		if s.fast {
			label = "Fast  ·  " + label
		}
	}
	d := s.picker("model", label, s.idle(func() { s.openModelMenu(false) }))(g)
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
	var rows []layout.FlexChild
	if m.reasoning {
		rows = append(rows, rigid(row(rigid(s.button("models-back", "", icons.NavigationArrowBack, false, func() { s.menuPage(false) })), gap(6), flex(s.label("Reasoning", 14, s.fg, true)))))
	} else {
		title := providerLabel(m.provider)
		if s.formAction == "catalog" {
			title += "  ·  Loading…"
		}
		rows = append(rows, rigid(row(flex(pad(9, 0, s.label(title, 13, s.muted, true))), rigid(s.toolButton("refresh-models", "Refresh models", icons.NavigationRefresh, s.idle(s.refreshModels))))),
			gap(4), rigid(s.edit(&m.search, "Search or enter a model ID")))
	}
	list := s.list(&m.list, len(options), func(g C, i int) D {
		value := options[i]
		label, selected := value, value == m.current
		if !m.reasoning && !selected && value == strings.TrimSpace(m.search.Text()) && !slices.ContainsFunc(m.models, func(model llm.ModelInfo) bool { return model.ID == value }) {
			label = "Use ID  ·  " + value
		}
		if m.reasoning {
			label, selected = effortLabel(value), effortLabel(value) == effortLabel(s.effort)
		}
		return wide(s.click("chat-option-"+strconv.Itoa(i), s.idle(func() { s.chooseModelOption(value) }), func(bg, fg ink) W {
			mark := layout.Spacer{Width: 16, Height: 16}.Layout
			if selected {
				mark = s.icon(icons.ActionDone, s.accentText, 16)
			}
			return surface(bg, ink{}, 6, pad(10, 8, row(flex(s.label(label, 14, s.fg, selected)), gap(6), rigid(mark))))
		}, i == m.index))(g)
	})
	rows = append(rows, gap(6), flex(list))
	if s.pageError != "" {
		rows = append(rows, gap(4), rigid(pad(8, 0, s.label(s.pageError, 12, s.warn, false))))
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
	height := min(g.Constraints.Max.Y, g.Dp(102)+min(6, max(1, len(options)))*g.Dp(36))
	if m.current != "" && supportsEffort(m.provider) {
		height = min(g.Constraints.Max.Y, height+g.Dp(40))
	}
	if s.pageError != "" {
		height = min(g.Constraints.Max.Y, height+g.Dp(24))
	}
	if m.reasoning {
		height = min(g.Constraints.Max.Y, g.Dp(268))
	}
	if m.current != "" && s.canFast && !m.reasoning {
		height = min(g.Constraints.Max.Y, height+g.Dp(42))
	}
	g.Constraints = layout.Exact(image.Pt(min(g.Constraints.Max.X, g.Dp(364)), height))
	area := clip.Rect{Max: g.Constraints.Max}.Push(g.Ops)
	defer area.Pop()
	gioevent.Op(g.Ops, &m.list)
	return surface(s.rail, s.border, 12, pad(8, 8, col(rows...)))(g)
}
