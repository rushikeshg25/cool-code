package main

import (
	"path/filepath"
	"strings"

	"gioui.org/app"
	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/widget"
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
	field := widget.Editor{SingleLine: true, Submit: true}
	s.applyPalette()
	message := ""
	focus := true
	for {
		switch ev := w.Event().(type) {
		case app.DestroyEvent:
			return "", ev.Err
		case app.FrameEvent:
			g := app.NewContext(&ops, ev)
			paint.Fill(g.Ops, s.bg)
			if focus {
				g.Execute(key.FocusCmd{Tag: &field})
				focus = false
			}
			open := false
			for {
				change, ok := field.Update(g)
				if !ok {
					break
				}
				switch change.(type) {
				case widget.ChangeEvent:
					message = ""
				case widget.SubmitEvent:
					open = true
				}
			}
			center(width(480, col(
				rigid(s.label("Open a project", 22, s.fg, true)), gap(8),
				rigid(s.caption("Enter the full path to a folder you trust.", s.muted)), gap(18),
				rigid(s.edit(&field, "Project folder")), gap(12),
				rigid(row(flex(s.caption(message, s.warn)), gap(8), rigid(s.primary("launch-project", "Open project", nil, func() { open = true })))),
			)))(g)
			if s.after != nil {
				s.after()
				s.after = nil
			}
			ev.Frame(g.Ops)
			if open {
				path := strings.TrimSpace(field.Text())
				if filepath.IsAbs(path) {
					if root, err := projectRoot(path); err == nil {
						return root, nil
					}
				}
				message = "Check the full path and your access to the folder."
				focus = true
				w.Invalidate()
			}
		}
	}
}
