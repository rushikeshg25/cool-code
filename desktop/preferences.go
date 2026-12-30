package main

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

type preferenceState struct {
	chooseDefault bool
	search        widget.Editor
	list          widget.List
	query         string
	index         int
}

type preferencePage struct {
	panel, title, keywords string
	icon                   []byte
}

var preferencePages = []preferencePage{
	{"Settings", "General", "zoom usage tokens", icons.ImageTune},
	{"Themes", "Appearance", "theme colors dark light custom", icons.ImagePalette},
	{"Chat", "Chat", "default reasoning effort thinking composer send follow-ups rich text images steer file links", icons.CommunicationChatBubbleOutline},
	{"Keyboard shortcuts", "Keybindings", "keys hotkeys bindings", icons.HardwareKeyboard},
	{"Voice", "Voice", "microphone dictation audio parakeet speech", icons.AVMic},
	{"Projects", "Projects", "actions folders checkout import history", icons.FileFolderOpen},
	{"Connection", "Providers", "connection model api key", icons.ActionSettingsEthernet},
	{"Permissions", "Permissions", "commands tools approvals rules", icons.ActionVerifiedUser},
}

func (s *screen) inSettings() bool {
	for _, p := range preferencePages {
		if p.panel == s.panel {
			return true
		}
	}
	return false
}

// Switch sections without building a back stack of sibling preferences.
func (s *screen) selectPreferences(panel string) {
	if s.busy() || s.panel == panel {
		return
	}
	if s.panel != "Settings" {
		parents := s.parents
		if s.parentPanel() == "Settings" {
			parents = parents[:len(parents)-1]
		}
		s.show("Settings")
		s.parents = parents
	}
	if panel != "Settings" {
		s.openPanel(panel)
	}
}

func (s *screen) settingsRail(g C) D {
	state := &s.preferences
	state.list.Axis = layout.Vertical
	state.search.SingleLine = true
	step, enter := searchKeys(g, &state.search)
	q := strings.ToLower(strings.TrimSpace(state.search.Text()))
	if q != state.query {
		state.query, state.index = q, 0
		state.list.ScrollTo(0)
	}
	// Navigate pages only. Group headings count for scrolling but cannot
	// be selected with the keyboard.
	var pages []preferencePage
	for _, p := range preferencePages {
		if q == "" || strings.Contains(strings.ToLower(p.title+" "+p.keywords), q) {
			pages = append(pages, p)
		}
	}
	state.index = max(0, min(len(pages)-1, state.index+step))
	var rows []W
	for i, p := range pages {
		if p.panel == "Connection" && q == "" {
			rows = append(rows, pad(9, 9, s.label("Agent", 12, s.muted, false)))
		}
		selected := p.panel == s.panel
		if g.Focused(&state.search) {
			selected = i == state.index
		}
		if i == state.index {
			if enter {
				s.after = func() { s.selectPreferences(p.panel) }
			}
			pos := state.list.Position
			if step != 0 && (len(rows) <= pos.First || len(rows) >= pos.First+pos.Count-1) {
				state.list.ScrollTo(max(0, len(rows)-1))
			}
		}
		rows = append(rows, wide(s.click("prefs-"+p.panel, s.idle(func() { s.selectPreferences(p.panel) }), func(bg, fg ink) W {
			return surface(bg, ink{}, 7, pad(10, 9, row(rigid(s.icon(p.icon, fg, 16)), gap(10), flex(s.label(p.title, 14, fg, p.panel == s.panel)))))
		}, selected)))
	}
	if len(rows) == 0 {
		rows = append(rows, s.section("No matching settings"))
	}
	clear := layout.Spacer{Height: 31}.Layout
	if state.search.Len() > 0 {
		clear = s.toolButton("clear-settings-search", "Clear settings search", icons.NavigationClose, func() {
			state.search.SetText("")
			s.focus = &state.search
		})
	}
	field := row(rigid(s.icon(icons.ActionSearch, s.muted, 17)), gap(8), flex(s.searchInput(&state.search, "Search settings")), rigid(clear))
	return surface(s.card, ink{}, 0, pad(8, 6, col(rigid(pad(10, 4, field)), gap(6), flex(s.list(&state.list, len(rows), func(g C, i int) D { return pad(0, 1, rows[i])(g) })))))(g)
}

func (s *screen) settingsDialog(g C) D {
	var parts []layout.FlexChild
	if g.Constraints.Max.X >= g.Dp(785) {
		railWidth := unit.Dp(210)
		if g.Constraints.Max.X > g.Dp(1100) {
			railWidth = 244
		}
		parts = append(parts, rigid(width(railWidth, s.settingsRail)), rigid(s.divider))
	}
	title := ""
	for _, p := range preferencePages {
		if s.panel == p.panel {
			title = p.title
		}
	}
	back := s.idle(func() { s.selectPreferences("Settings") })
	if s.panel == "Settings" {
		back = nil
	}
	crumb := s.button("settings-home", "Settings", nil, false, back)
	if back == nil {
		crumb = pad(8, 7, s.label("Settings", 14, s.muted, false))
	}
	head := row(rigid(crumb), gap(5), rigid(s.label("/", 14, s.muted, false)), gap(12), flex(s.label(title, 14, s.fg, true)),
		rigid(s.toolButton("settings-close", "Close settings", icons.NavigationClose, func() { s.show("") })))
	body := s.panelView
	if s.panel == "Voice" {
		body = s.voiceView
	}
	if s.panel == "Themes" {
		body = layoutTop(width(878, s.themeView))
	}
	inset := unit.Dp(9)
	if g.Constraints.Max.Y < g.Dp(400) {
		inset = 1
	}
	parts = append(parts, flex(col(rigid(pad(12, inset, head)), rigid(s.lineRule), flex(body))))
	return row(parts...)(g)
}

func (s *screen) group(title string, items ...W) W {
	var parts []layout.FlexChild
	for i, w := range items {
		if i > 0 {
			parts = append(parts, rigid(s.lineRule))
		}
		parts = append(parts, rigid(w))
	}
	return col(rigid(pad(16, 9, s.label(title, 17, s.fg, true))), rigid(wide(surface(mix(s.bg, s.card, 55), s.border, 12, pad(1, 1, col(parts...))))), gap(5))
}

func (s *screen) setting(title, desc string, end W) W {
	return func(g C) D {
		label := s.label(title, 14, s.fg, true)
		if desc != "" {
			label = col(rigid(label), gap(4), rigid(s.caption(desc, s.muted)))
		}
		// Model names, download sizes and paths must survive zooming in.
		if g.Constraints.Max.X < g.Dp(380) && desc != "" {
			return pad(12, 10, col(rigid(label), gap(6), rigid(end)))(g)
		}
		return pad(16, 10, row(flex(label), gap(10), rigid(end)))(g)
	}
}

func (s *screen) usageSetting(g C) D {
	return s.toggleRow("settings-usage", "Show token usage", "", !s.chrome.hideUsage, func() { s.chrome.hideUsage = !s.chrome.hideUsage })(g)
}
func (s *screen) toggleRow(id, title, desc string, on bool, fn func()) W {
	return wide(s.click(id, fn, func(bg, fg ink) W {
		return surface(bg, ink{}, 9, s.setting(title, desc, func(g C) D {
			track, thumb, x := s.border, s.muted, 2
			if on {
				track, thumb, x = s.accent, s.onAccent, 14
			}
			size := image.Pt(g.Dp(32), g.Dp(20))
			paint.FillShape(g.Ops, track, clip.UniformRRect(image.Rectangle{Max: size}, g.Dp(10)).Op(g.Ops))
			paint.FillShape(g.Ops, thumb, clip.Ellipse(image.Rect(g.Dp(unit.Dp(x)), g.Dp(2), g.Dp(unit.Dp(x+16)), g.Dp(18))).Op(g.Ops))
			return D{Size: size}
		}))
	}, false))
}

func (s *screen) settingsRows() []W {
	status := "Connect"
	if s.connected {
		status = providerLabel(s.provider)
	}
	nav := func(name, title, value string) W {
		return wide(s.click("settings-"+name, s.idle(func() { s.openPanel(name) }), func(bg, fg ink) W {
			arrow := s.icon(icons.NavigationChevronRight, fg, 16)
			trailing := func(g C) D {
				g.Constraints.Max.X = g.Constraints.Max.X * 3 / 5
				return row(rigid(s.label(value, 13, fg, false)), gap(8), rigid(arrow))(g)
			}
			return surface(bg, ink{}, 9, func(g C) D {
				if value != "" && g.Constraints.Max.X < g.Dp(380) {
					text := col(rigid(s.label(title, 14, s.fg, true)), gap(3), rigid(s.caption(value, fg)))
					return pad(12, 9, row(flex(text), gap(8), rigid(arrow)))(g)
				}
				return s.setting(title, "", trailing)(g)
			})
		}, false))
	}
	next, icon := presets[1], icons.ImageWBSunny
	if s.light {
		next, icon = presets[0], icons.ImageBrightness3
	}
	name := s.themeName
	if name == "" {
		name = presets[0].Name
	}
	quick := s.button("settings-toggle-theme", "Use "+next.Name, icon, false, s.idle(func() { s.usePreset(next) }))
	zoom := surface(s.card, s.border, 7, row(
		rigid(s.button("zoom-out", "", icons.ContentRemove, false, func() { s.zoom = max(-30, s.zoom-10) })),
		rigid(s.button("zoom-reset", fmt.Sprintf("%d%%", 100+s.zoom), nil, false, func() { s.zoom = 0 })),
		rigid(s.button("zoom-in", "", icons.ContentAdd, false, func() { s.zoom = min(100, s.zoom+10) }))))
	return []W{
		s.group("Workspace",
			nav("Chat", "Chat", ""),
			nav("Connection", "Providers", status),
			nav("Permissions", "Permissions", s.policy())),
		s.group("Display",
			nav("Themes", "Appearance", name),
			s.setting("Quick switch", "", quick),
			s.setting("Zoom", "", zoom),
			s.usageSetting),
		s.group("Tools",
			nav("Keyboard shortcuts", "Keybindings", shortcutLabel("/")),
			nav("Projects", "Projects", ""),
			nav("Voice", "Voice", "")),
	}
}
