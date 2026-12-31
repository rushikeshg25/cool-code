package main

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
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
	if s.panel == notePanel {
		s.leaveNote()
		return
	}
	if s.panel == "Projects" && s.projectForm.view != "" {
		if s.projectForm.view == "action" {
			s.returnProject(s.projectForm.root)
		} else {
			s.projectPage("", "")
		}
		return
	}
	if s.panel == "File preview" {
		if !s.busy() {
			s.action("glob", s.filePattern)()
		}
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

func (s *screen) selectProvider(name string) {
	if s.selectedProvider != name {
		s.selectedProvider = name
		s.pageError = ""
		s.secret = widget.Editor{Mask: '•', SingleLine: true}
	}
	s.focus = nil
	if name != s.provider || !s.customConnection {
		s.panelList.ScrollTo(s.credentialRow)
		s.focus = &s.secret
	}
}

func (s *screen) saveConnection() {
	r := request{action: "connect", provider: s.selectedProvider, key: strings.TrimSpace(s.secret.Text())}
	if s.connected && s.selectedProvider == s.provider {
		if r.key == "" {
			return
		}
		r.action, r.value = "model", s.model
	}
	s.startForm(r)
	s.secret = widget.Editor{Mask: '•', SingleLine: true}
}

func (s *screen) openProject() {
	path := strings.TrimSpace(s.path.Text())
	if path == "" {
		s.pageError = "Enter the path to a project folder."
		s.focus = &s.path
		return
	}
	if s.root == "" {
		if filepath.IsAbs(path) {
			if root, err := projectRoot(path); err == nil {
				s.root = root
				s.show("")
				return
			}
		}
		s.pageError = "Check the full path and your access to the folder."
		s.focus = &s.path
		return
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.root, path)
	}
	root, err := projectRoot(path)
	if err != nil {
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
	if root == s.root {
		s.back()
		return
	}
	r := request{action: "project", value: root}
	for _, v := range s.visited {
		if v.root == root {
			r.resume = v.resume
			break
		}
	}
	s.startForm(r)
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
	active := s.connected && s.selectedProvider == s.provider
	s.credentialRow = len(rows)
	if s.customConnection && s.selectedProvider == s.provider {
		rows = append(rows, s.section("Credentials"), pad(9, 3, s.caption("This connection uses your configured endpoint or environment. Manage its key there.", s.muted)))
	} else {
		rows = append(rows, s.section("API key"), s.formEdit(&s.secret, "Leave blank to use existing credentials"),
			pad(9, 3, s.caption("Entering a key replaces the saved key for "+providerLabel(s.selectedProvider)+" in the CLI credential store.", s.muted)))
	}
	label := "Choose model"
	if strings.TrimSpace(s.secret.Text()) != "" {
		label = "Save key and continue"
	}
	save := s.idle(s.saveConnection)
	if active {
		if s.customConnection {
			return rows, nil
		}
		label = "Save key"
		if strings.TrimSpace(s.secret.Text()) == "" {
			save = nil
		}
	}
	if s.formAction == "connect" || s.formAction == "model" {
		label = "Connecting…"
	}
	action := row(space(), rigid(s.primary("apply", label, nil, save)))
	if g.Constraints.Max.Y < g.Dp(360) {
		return rows, action
	}
	return append(rows, pad(0, 5, action)), nil
}

func (s *screen) permissionAction(action string) func() {
	return s.idle(func() {
		value := action
		if action == "ask" || action == "deny" || action == "reset" {
			tool := strings.ToLower(strings.TrimSpace(s.pageSearch.Text()))
			if len(strings.Fields(tool)) != 1 {
				s.pageError = "Enter one tool name, such as edit_file."
				s.focus = &s.pageSearch
				return
			}
			if !slices.Contains(ruleNames, tool) {
				s.pageError = "Select a matching tool before changing its rule."
				s.focus = &s.pageSearch
				return
			}
			value += " " + tool
		}
		s.startForm(request{action: "permissions", value: value})
	})
}
