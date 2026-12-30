package main

import (
	"gioui.org/app"
	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/op/paint"
	"github.com/rushikeshg25/cool-code/internal/session"
)

// An application launcher can start in the user's home or the filesystem
// root. Do not open a workspace there just because the process inherited it.
func startupRoot(path, resume string, terminal bool) (string, error) {
	if path == "" && resume == "" && !terminal {
		return "", nil
	}
	return projectRoot(path)
}

// Choose a folder before starting the worker or reading project settings.
func (s *screen) chooseProject(w *app.Window) (string, error) {
	var ops op.Ops
	s.applyPalette()
	_, s.projects = session.ListWithProjects("")
	s.show("Open project")
	for {
		switch ev := w.Event().(type) {
		case app.DestroyEvent:
			return "", ev.Err
		case app.FrameEvent:
			g := app.NewContext(&ops, ev)
			paint.Fill(g.Ops, s.bg)
			// Before choosing a project only the picker owns the keyboard.
			for {
				ev, ok := g.Event(shortcutFilters...)
				if !ok {
					break
				}
				if k, ok := ev.(key.Event); ok && k.State == key.Press {
					if s.zoomShortcut(k) {
						continue
					}
					if k.Name == key.NameEscape {
						return "", nil
					}
					if len(k.Name) == 1 && k.Name[0] >= '1' && k.Name[0] <= '9' {
						s.pickProject(int(k.Name[0] - '1'))
					}
				}
			}
			g = s.zoomContext(g)
			if s.root == "" {
				s.updateProjects(g)
			}
			if s.root == "" {
				if s.focus != nil {
					g.Execute(key.FocusCmd{Tag: s.focus})
					s.focus = nil
				}
				s.dialog(g)
				if s.after != nil {
					fn := s.after
					s.after = nil
					fn()
					w.Invalidate()
				}
			}
			ev.Frame(g.Ops)
			if s.root != "" {
				return s.root, nil
			}
		}
	}
}
