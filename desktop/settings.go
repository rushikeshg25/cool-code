package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// Settings, Activity and Commands push child pages. Preserve their scroll and
// search position without retaining the contents of credential fields.
type panelLocation struct {
	name, query string
	index       int
	position    layout.Position
}

func (s *screen) openPanel(name string) {
	if s.panel == name {
		return
	}
	var parents []panelLocation
	if s.panel == "Settings" || s.panel == "Commands" || s.panel == "Activity" || (s.panel == "Browser" && name == "Permissions") {
		parents = append(s.parents, panelLocation{s.panel, s.pageSearch.Text(), s.pageIndex, s.panelList.Position})
	}
	s.show(name)
	s.parents = parents
}

func (s *screen) parentPanel() string {
	if n := len(s.parents); n > 0 {
		return s.parents[n-1].name
	}
	return ""
}

func (s *screen) back() {
	if s.panel == "File preview" {
		if !s.busy() {
			s.action("glob", s.filePattern)()
		}
		return
	}
	if s.panel == "Connection" && len(s.catalog.Models) > 0 {
		s.catalog = llm.ModelCatalog{}
		s.pageSearch.SetText("")
		s.pageIndex = 0
		s.focusModel()
		return
	}
	if s.formAction == "catalog" {
		s.stop()
		return
	}
	parents := s.parents
	s.show(s.parentPanel())
	if n := len(parents); n > 0 {
		last := parents[n-1]
		s.parents = parents[:n-1]
		s.panelList.Position = last.position
		s.pageIndex = last.index
		s.pageSearch.SetText(last.query)
		s.pageSearch.SetCaret(s.pageSearch.Len(), s.pageSearch.Len())
	}
}

// A form stays open until the worker confirms its change. Leaving the page
// clears formAction so a late completion cannot navigate a different page.
func (s *screen) startForm(r request) {
	if s.busy() || s.pending != nil {
		return
	}
	s.pageError = ""
	s.formAction = r.action
	s.start(r)
}

// The provider grid can occupy the whole viewport at high zoom. Reveal
// the model field before giving it keyboard focus.
func (s *screen) focusModel() {
	s.panelList.ScrollTo(s.modelRow)
	s.focus = &s.modelID
}

func (s *screen) selectProvider(name string) {
	s.focusModel()
	if s.selectedProvider == name {
		return
	}
	s.selectedProvider = name
	s.pageError = ""
	s.modelID.SetText("")
	if name == s.provider {
		s.modelID.SetText(s.model)
	}
	s.secret = widget.Editor{Mask: '•', SingleLine: true}
}

func (s *screen) applyModel() {
	model := strings.TrimSpace(s.modelID.Text())
	if model == "" {
		s.pageError = "Enter a model ID or choose Find models."
		s.focusModel()
		return
	}
	s.startForm(request{action: "model", value: model, provider: s.selectedProvider, key: strings.TrimSpace(s.secret.Text())})
	s.secret = widget.Editor{Mask: '•', SingleLine: true}
}

func (s *screen) openProject() {
	path := strings.TrimSpace(s.path.Text())
	if path == "" {
		s.pageError = "Enter the path to a project folder."
		s.focus = &s.path
		return
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.root, path)
	}
	if err := openWindow(path); err != nil {
		var pathErr *fs.PathError
		switch {
		case errors.Is(err, fs.ErrNotExist):
			s.pageError = "Folder not found. Check the path."
		case errors.Is(err, fs.ErrPermission):
			s.pageError = "Permission denied. Choose a folder you can open."
		case errors.As(err, &pathErr):
			s.pageError = "Could not open the folder (" + clean(pathErr.Err.Error()) + ")."
		default:
			s.pageError = clean(err.Error())
		}
		s.panelList.ScrollTo(0)
		s.focus = &s.path
		return
	}
	s.back()
}

func (s *screen) formEdit(field *widget.Editor, hint string) W {
	return func(g C) D {
		for s.pageError != "" {
			ev, ok := field.Update(g)
			if !ok {
				break
			}
			if _, changed := ev.(widget.ChangeEvent); changed {
				s.pageError = ""
			}
		}
		return s.edit(field, hint)(g)
	}
}

func (s *screen) caption(text string, c ink) W {
	return func(g C) D {
		l := material.Label(s.theme, 13, text)
		l.Color = c
		l.LineHeight = 18
		return l.Layout(g)
	}
}

func (s *screen) section(title string) W {
	return pad(9, 6, s.label(title, 12, s.muted, true))
}

// Rows wrap descriptions on narrow screens. Keep icons and checkmarks
// outside the flexible text column so the current choice always stays visible.
func (s *screen) option(id, title, detail string, icon []byte, selected bool, fn func()) W {
	return wide(s.click(id, fn, func(bg, fg ink) W {
		color := s.fg
		if fn == nil {
			color = fg
		}
		var items []layout.FlexChild
		if icon != nil {
			items = append(items, rigid(s.icon(icon, fg, 17)), gap(12))
		}
		text := []layout.FlexChild{rigid(s.label(title, 14, color, selected))}
		if detail != "" {
			text = append(text, gap(3), rigid(s.caption(detail, fg)))
		}
		items = append(items, flex(col(text...)), gap(8))
		if selected {
			items = append(items, rigid(s.icon(icons.ActionDone, s.accentText, 17)))
		} else if icon != nil && fn != nil {
			items = append(items, rigid(s.icon(icons.NavigationChevronRight, fg, 16)))
		}
		return surface(bg, ink{}, 7, pad(10, 9, row(items...)))
	}, selected))
}

func (s *screen) settingsRows() []W {
	status := "Set up a provider to start chatting"
	if s.connected {
		status = providerLabel(s.provider) + "  ·  " + s.model
	}
	effort := s.effort
	if effort == "" {
		effort = "Provider default"
	}
	if !supportsEffort(s.provider) {
		effort = "Managed by " + providerLabel(s.provider)
	}
	nav := func(name, title, detail string, icon []byte) W {
		return s.option("settings-"+name, title, detail, icon, false, s.idle(func() { s.openPanel(name) }))
	}
	next, icon := presets[1], icons.ImageWBSunny
	if s.light {
		next, icon = presets[0], icons.ImageBrightness3
	}
	quick := s.button("settings-toggle-theme", "Use "+next.Name, icon, false, s.idle(func() { s.usePreset(next) }))
	name := s.themeName
	if name == "" {
		name = presets[0].Name
	}
	return []W{
		s.section("This thread"),
		nav("Connection", "Provider and model", status, icons.ActionSettingsEthernet),
		nav("Effort", "Reasoning effort", effort, icons.ImageTune),
		nav("Permissions", "Permissions", s.policy(), icons.ActionVerifiedUser),
		row(flex(s.section("Appearance")), rigid(quick)),
		nav("Themes", "Themes", name, icons.ImagePalette),
		row(gap(10), rigid(s.icon(icons.ActionSearch, s.muted, 17)), gap(12), flex(s.label("Zoom", 14, s.fg, false)),
			rigid(s.button("zoom-out", "", icons.ContentRemove, false, func() { s.zoom = max(-30, s.zoom-10) })),
			rigid(s.button("zoom-reset", fmt.Sprintf("%d%%", 100+s.zoom), nil, false, func() { s.zoom = 0 })),
			rigid(s.button("zoom-in", "", icons.ContentAdd, false, func() { s.zoom = min(100, s.zoom+10) }))),
		s.section("Desktop"),
		nav("Keyboard shortcuts", "Keyboard shortcuts", "Navigation, tools and editing", icons.HardwareKeyboard),
	}
}

func (s *screen) connectionRows(g C) ([]W, W) {
	providers := llm.ProviderNames()
	rows := []W{s.section("Provider")}
	cols := min(len(providers), max(1, (g.Constraints.Max.X-g.Dp(48))/g.Dp(121)))
	for i := 0; i < len(providers); i += cols {
		var group []layout.FlexChild
		for j := 0; j < cols; j++ {
			if j > 0 {
				group = append(group, gap(5))
			}
			if i+j >= len(providers) {
				group = append(group, space())
				continue
			}
			name := providers[i+j]
			selected := s.selectedProvider == name
			group = append(group, flex(s.click("provider-"+name, s.idle(func() { s.selectProvider(name) }), func(bg, fg ink) W {
				edge := s.border
				if selected {
					edge = s.accentText
					fg = s.fg
				}
				return surface(bg, edge, 7, pad(6, 9, center(s.label(providerLabel(name), 13, fg, selected))))
			}, selected)))
		}
		rows = append(rows, row(group...))
	}
	s.modelRow = len(rows)
	find := func() {
		if s.secret.Len() > 0 {
			s.pageError = "Find models uses existing credentials. Apply a model to save the new key first."
			return
		}
		s.startForm(request{action: "catalog", provider: s.selectedProvider})
	}
	rows = append(rows,
		row(flex(s.section("Model ID")), rigid(s.button("models", "Find models", icons.ActionSearch, false, s.idle(find)))),
		s.formEdit(&s.modelID, "Enter the provider’s model ID"))
	if s.customConnection && s.selectedProvider == s.provider {
		rows = append(rows, s.section("Credentials"), pad(9, 3, s.caption("This connection uses your configured endpoint or environment. Manage its key there.", s.muted)))
	} else {
		rows = append(rows, s.section("API key"), s.formEdit(&s.secret, "Leave blank to use existing credentials"),
			pad(9, 3, s.caption("Entering a key replaces the saved key for "+providerLabel(s.selectedProvider)+" in the CLI credential store.", s.muted)))
	}
	label := "Apply model"
	if s.secret.Len() > 0 {
		label = "Save key and apply"
	}
	if s.formAction == "catalog" {
		label = "Finding models…"
	} else if s.formAction == "model" {
		label = "Applying…"
	}
	status := "No provider configured"
	if s.connected {
		status = "Current   ·   " + providerLabel(s.provider) + "   /   " + s.model
	}
	if g.Constraints.Max.X < g.Dp(470) {
		status = ""
	}
	return rows, row(flex(s.label(status, 12, s.muted, false)), gap(8), rigid(s.primary("apply", label, nil, s.idle(s.applyModel))))
}

func (s *screen) modelResults() []llm.ModelInfo {
	q := strings.ToLower(strings.TrimSpace(s.pageSearch.Text()))
	if q == "" {
		return s.catalog.Models
	}
	var matches []llm.ModelInfo
	for _, m := range s.catalog.Models {
		if strings.Contains(strings.ToLower(m.ID+" "+m.Name), q) {
			matches = append(matches, m)
		}
	}
	return matches
}

func (s *screen) pickModel(m llm.ModelInfo) {
	s.modelID.SetText(m.ID)
	s.modelID.SetCaret(s.modelID.Len(), s.modelID.Len())
	s.back()
}

func (s *screen) modelList() W {
	models := s.modelResults()
	if len(models) == 0 {
		return pad(8, 8, s.caption("No matching models.", s.muted))
	}
	return s.list(&s.panelList, len(models), func(g C, i int) D {
		m := models[i]
		label := m.Name
		if label == m.ID {
			label = ""
		}
		return s.option("result-"+strconv.Itoa(i), m.ID, label, nil, i == s.pageIndex, func() { s.pickModel(m) })(g)
	})
}

func (s *screen) permissionAction(action string) func() {
	return s.idle(func() {
		value := action
		if action == "ask" || action == "deny" || action == "reset" {
			tool := strings.TrimSpace(s.pageSearch.Text())
			if len(strings.Fields(tool)) != 1 {
				s.pageError = "Enter one tool name, such as edit_file."
				s.focus = &s.pageSearch
				return
			}
			value += " " + tool
		}
		s.startForm(request{action: "permissions", value: value})
	})
}
