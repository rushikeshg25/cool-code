package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gioui.org/io/key"
	"gioui.org/widget"
	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

const projectsFile = "desktop-projects.json"

type projectAction struct {
	Name, Command string
	Shortcut      int
}

func (a projectAction) hint() string {
	if a.Shortcut == 0 {
		return "No shortcut"
	}
	return shortcutLabel("Alt+" + strconv.Itoa(a.Shortcut))
}

type projectPrefs struct {
	Name, Icon string
	Hidden     bool
	Checkouts  []string
	Actions    []projectAction
}

// The empty key holds defaults for this device. Other keys are resolved
// absolute project directories. A checkout keeps its own thread history.
type projectLibrary map[string]projectPrefs
type projectForm struct {
	view, root, remove                    string
	folder, name, icon, checkout, command widget.Editor
	slot, index                           int
}

func (p projectLibrary) owner(path string) string {
	for root, item := range p {
		if !item.Hidden && slices.Contains(item.Checkouts, path) {
			return root
		}
	}
	return path
}
func (p projectLibrary) label(path string) string {
	root := p.owner(path)
	v := p[root]
	name := v.Name
	if name == "" {
		name = filepath.Base(root)
	}
	if root != path {
		name += " / " + filepath.Base(path)
	}
	return clean(name)
}
func (s *screen) badge(path string) W {
	item := s.library[s.library.owner(path)]
	if item.Icon == "" {
		return s.projectIcon(s.library.label(path))
	}
	return surface(s.tint, ink{}, 5, pad(4, 3, s.label(clean(item.Icon), 11, s.accentText, true)))
}
func (s *screen) libraryPaths() []string {
	paths := []string{}
	seen := map[string]bool{}
	add := func(path string) {
		if path == "" || seen[path] || s.library[path].Hidden && path != s.root {
			return
		}
		seen[path] = true
		paths = append(paths, path)
	}
	add(s.root)
	for _, path := range slices.Sorted(maps.Keys(s.library)) {
		if s.library[path].Hidden {
			continue
		}
		add(path)
		for _, other := range s.library[path].Checkouts {
			add(other)
		}
	}
	for i := len(s.visited) - 1; i >= 0; i-- {
		add(s.visited[i].root)
	}
	for _, p := range s.projects {
		add(p)
	}
	return paths
}

func (p projectLibrary) actions(root string) []projectAction {
	out := slices.Clone(p[""].Actions)
	if root == "" {
		return out
	}
	for _, a := range p[p.owner(root)].Actions {
		i := slices.IndexFunc(out, func(v projectAction) bool { return strings.EqualFold(a.Name, v.Name) })
		if i < 0 {
			out = append(out, a)
		} else {
			out[i] = a
		}
	}
	return out
}
func (p projectLibrary) validate() error {
	linked := map[string]bool{}
	for root, item := range p {
		if root != "" && !filepath.IsAbs(root) {
			return errors.New("Use an absolute project folder.")
		}
		for _, path := range item.Checkouts {
			if !filepath.IsAbs(path) || path == root || linked[path] || root == "" {
				return errors.New("A checkout can only be linked to one project.")
			}
			if _, exists := p[path]; exists {
				return errors.New("Remove the independent project entry before linking its checkout.")
			}
			linked[path] = true
		}
		for i, a := range item.Actions {
			if strings.TrimSpace(a.Name) == "" || strings.TrimSpace(a.Command) == "" || strings.ContainsAny(a.Command, "\r\n\x00") || a.Shortcut < 0 || a.Shortcut > 9 {
				return errors.New("Supply an action name and a single-line command.")
			}
			if slices.ContainsFunc(item.Actions[:i], func(v projectAction) bool { return strings.EqualFold(v.Name, a.Name) }) {
				return errors.New("Choose a unique action name.")
			}
		}
		used := map[int]string{}
		for _, a := range p.actions(root) {
			if a.Shortcut == 0 {
				continue
			}
			if label := used[a.Shortcut]; label != "" {
				return fmt.Errorf("%s already uses %s", label, a.hint())
			}
			used[a.Shortcut] = a.Name
		}
	}
	return nil
}
func (s *screen) loadLibrary() {
	p, err := readLocal[projectLibrary](projectsFile)
	if err == nil {
		err = p.validate()
	}
	if err != nil {
		s.pageError = err.Error()
		return
	}
	s.library = p
}
func (s *screen) saveLibrary(path string, v projectPrefs) bool {
	p := maps.Clone(s.library)
	if p == nil {
		p = projectLibrary{}
	}
	// Re-linking a forgotten history folder replaces its hidden marker.
	for _, checkout := range v.Checkouts {
		if p[checkout].Hidden {
			delete(p, checkout)
		}
	}
	if v.Hidden && !slices.Contains(s.projects, path) {
		delete(p, path)
	} else {
		p[path] = v
	}
	err := p.validate()
	if err == nil {
		err = saveLocal(projectsFile, s.library, p)
	}
	if err != nil {
		s.pageError = err.Error()
		return false
	}
	s.library = p
	s.pageError = ""
	return true
}
func (s *screen) projectPage(view, path string) {
	s.projectForm = projectForm{view: view, root: path, index: -1}
	f := &s.projectForm
	s.panelList.ScrollTo(0)
	s.pageError = ""
	for _, e := range []*widget.Editor{&f.folder, &f.icon, &f.name, &f.checkout, &f.command} {
		e.SingleLine = true
	}
	f.icon.MaxLen = 3
	f.name.MaxLen = 56
	f.command.MaxLen = 2048
	if view == "edit" {
		f.name.SetText(s.library[path].Name)
		f.icon.SetText(s.library[path].Icon)
	}
}
func (s *screen) actionPage(root string, i int) {
	s.projectPage("action", root)
	f := &s.projectForm
	f.index = i
	if i >= 0 {
		a := s.library[root].Actions[i]
		f.name.SetText(a.Name)
		f.command.SetText(a.Command)
		f.slot = a.Shortcut
	}
	s.focus = &f.name
}
func (s *screen) saveAction() {
	f := &s.projectForm
	v := s.library[f.root]
	a := projectAction{strings.TrimSpace(f.name.Text()), strings.TrimSpace(f.command.Text()), f.slot}
	v.Actions = slices.Clone(v.Actions)
	if f.index < 0 {
		v.Actions = append(v.Actions, a)
	} else {
		v.Actions[f.index] = a
	}
	if s.saveLibrary(f.root, v) {
		s.returnProject(f.root)
	}
}
func (s *screen) returnProject(root string) {
	if root == "" {
		s.projectPage("", "")
	} else {
		s.projectPage("edit", root)
	}
}
func (s *screen) addFolder(raw string, checkout bool) {
	path := strings.TrimSpace(raw)
	if !filepath.IsAbs(path) {
		s.pageError = "Enter the full path to a folder you trust."
		return
	}
	path, err := projectRoot(path)
	if err != nil {
		s.pageError = "Could not access this folder."
		return
	}
	root := s.projectForm.root
	if checkout {
		v := s.library[root]
		v.Checkouts = append(slices.Clone(v.Checkouts), path)
		if s.saveLibrary(root, v) {
			s.projectForm.checkout.SetText("")
		}
		return
	}
	if owner := s.library.owner(path); owner != path {
		s.projectPage("edit", owner)
		return
	}
	v := s.library[path]
	v.Hidden = false
	if s.saveLibrary(path, v) {
		s.projectPage("edit", path)
	}
}
func (s *screen) runAction(a projectAction) {
	if s.busy() || s.pending != nil || s.root == "" {
		return
	}
	s.show("")
	s.start(request{action: "project-action", script: a})
}
func (s *screen) actionShortcut(k key.Event) bool {
	if k.Modifiers != key.ModShortcut|key.ModAlt || len(k.Name) != 1 || k.Name[0] < '1' || k.Name[0] > '9' {
		return false
	}
	if !s.dialogOpen() && s.pending == nil && s.menu == nil && !s.searching {
		for _, a := range s.library.actions(s.root) {
			if a.Shortcut == int(k.Name[0]-'0') {
				s.runAction(a)
				break
			}
		}
	}
	return true
}

// Only desktop preferences supply actions. Always show the exact checkout
// and command for a fresh decision. No model is involved in this path.
func (w *workspace) runAction(ctx context.Context, a projectAction, b *bridge) error {
	if w.active.proc.Rule("shell_command") == "deny" {
		return errors.New("shell commands are disabled in this thread")
	}
	if strings.ContainsAny(a.Command, "\r\n\x00") || clean(a.Command) != a.Command || strings.TrimSpace(a.Command) == "" {
		return errors.New("use a printable command without embedded credentials")
	}
	root, err := projectRoot(w.root)
	if err != nil || root != w.root {
		return errors.New("the checkout moved. Reopen the project before running an action")
	}
	if !b.ask(ctx, &prompt{title: "Run " + clean(a.Name) + "?", detail: root + "\n\n" + a.Command}).allow {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if current, err := projectRoot(root); err != nil || current != root {
		return errors.New("the checkout moved during approval. Reopen the project")
	}
	args, _ := json.Marshal(map[string]any{"command": a.Command, "timeout": 300})
	result := tools.Run(tools.Context{RootDir: root, Config: config.Load(root), Ctx: ctx}, "shell_command", args)
	b.emit(event{kind: "action-output", name: clean(a.Name), text: clean(commandResult(result.LLMResult)), failed: result.Failed})
	return nil
}
