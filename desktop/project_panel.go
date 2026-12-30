package main

import (
	"fmt"
	"slices"
	"strings"

	"gioui.org/layout"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func (s *screen) projectRows() []W {
	f := &s.projectForm
	item := s.library[f.root]
	back := func() { s.projectPage("", "") }
	cancel := s.button("project-back", "All projects", icons.NavigationArrowBack, false, back)
	switch f.view {
	case "import":
		rows := []W{cancel, s.caption("Import folders from local Cool-Code history. Their existing threads open in place, without copying conversations.", s.muted)}
		for i, path := range s.projects {
			if v, ok := s.library[path]; (ok && !v.Hidden) || s.library.owner(path) != path {
				continue
			}
			rows = append(rows, s.setting(s.library.label(path), clean(path), s.button(fmt.Sprint("import-", i), "Import", icons.ContentAdd, false, func() { s.addFolder(path, false) })))
		}
		if len(rows) == 2 {
			rows = append(rows, s.section("No other folders in local history"))
		}
		return rows
	case "action":
		return []W{
			s.button("cancel-action", "Back", icons.NavigationArrowBack, false, func() { s.returnProject(f.root) }),
			s.section("Project action"),
			s.edit(&f.name, "Name, e.g. Run tests"),
			s.edit(&f.command, "Shell command, e.g. go test ./..."),
			s.setting("Shortcut", "Choose an optional number from 1 to 9. Every run requires confirmation.", s.choice("action-key", (projectAction{Shortcut: f.slot}).hint(), func() { f.slot = (f.slot + 1) % 10 })),
			s.caption("Commands are stored on this device. Keep credentials out of the command text.", s.muted),
			s.primary("save-action", "Save action", nil, s.saveAction),
		}
	case "edit":
		rows := []W{cancel, s.section(s.library.label(f.root)), s.caption(clean(f.root), s.muted),
			row(flex(s.edit(&f.name, "Display name")), gap(6), rigid(width(86, s.edit(&f.icon, "Icon"))), gap(6), rigid(s.button("save-project", "Save", icons.ContentSave, false, func() {
				item.Name = strings.TrimSpace(f.name.Text())
				item.Icon = strings.TrimSpace(f.icon.Text())
				item.Hidden = false
				s.saveLibrary(f.root, item)
			}))),
			s.caption("The icon can be a monogram of up to three characters. These choices only change the desktop.", s.muted),
			s.section("Local checkouts"),
		}
		for i, path := range item.Checkouts {
			rows = append(rows, row(flex(s.button(fmt.Sprint("checkout-", i), clean(path), icons.FileFolderOpen, false, func() { s.path.SetText(path); s.openProject() })), rigid(s.button(fmt.Sprint("unlink-", i), "Unlink", nil, false, func() {
				item.Checkouts = slices.Delete(slices.Clone(item.Checkouts), i, i+1)
				s.saveLibrary(f.root, item)
			}))))
		}
		rows = append(rows, row(flex(s.edit(&f.checkout, "Path to an existing checkout")), gap(6), rigid(s.button("link-checkout", "Link", icons.ContentAdd, false, func() { s.addFolder(f.checkout.Text(), true) }))))
		return append(rows, s.actionRows(f.root)...)
	}
	add := func() { s.addFolder(f.folder.Text(), false) }
	rows := []W{
		s.group("Local folders",
			pad(14, 11, row(flex(s.edit(&f.folder, "Absolute path to a project folder")), gap(6), rigid(s.button("add-project", "Add", icons.ContentAdd, false, add)))),
			s.setting("Import projects and threads", "Pin a folder from local Cool-Code history.", s.button("import-projects", "Open", icons.NavigationChevronRight, false, func() { s.projectPage("import", "") }))),
		pad(10, 9, s.label("Your projects", 17, s.fg, true)),
	}
	seen := map[string]bool{}
	for i, path := range s.libraryPaths() {
		root := s.library.owner(path)
		if seen[root] {
			continue
		}
		seen[root] = true
		detail := clean(root)
		if _, saved := s.library[root]; !saved {
			detail = "Recent  ·  " + detail
		}
		edit := wide(s.click(fmt.Sprint("manage-", i), func() { s.projectPage("edit", root) }, func(bg, fg ink) W {
			return surface(bg, ink{}, 8, pad(8, 7, row(rigid(s.badge(root)), gap(10), flex(col(rigid(s.label(s.library.label(root), 14, s.fg, true)), gap(3), rigid(s.label(detail, 12, s.muted, false)))), rigid(s.icon(icons.NavigationChevronRight, fg, 16)))))
		}, false))
		open := s.button(fmt.Sprint("open-folder-", i), "Open", nil, false, func() { s.path.SetText(root); s.openProject() })
		if root == s.root {
			open = pad(8, 7, s.label("Current", 12, s.accentText, false))
		}
		controls := []layout.FlexChild{flex(edit), rigid(open)}
		if root != s.library.owner(s.root) {
			name := ""
			if f.remove == root {
				name = "Confirm"
			}
			controls = append(controls, rigid(s.button(fmt.Sprint("forget-", i), name, icons.ActionDelete, false, func() {
				if f.remove != root {
					f.remove = root
					return
				}
				s.saveLibrary(root, projectPrefs{Hidden: true})
				f.remove = ""
			})))
		}
		rows = append(rows, row(controls...))
	}
	rows = append(rows, s.lineRule, pad(10, 4, s.caption("Removing a project clears its customizations. Files and saved threads stay on disk.", s.muted)))
	return append(rows, s.actionRows("")...)
}
func (s *screen) actionRows(root string) []W {
	label := "Project actions"
	hint := "An action with the same name overrides its default in this folder and linked checkouts."
	if root == "" {
		label = "Default actions"
		hint = "Available in each project. Run in the active checkout from Project tools."
	}
	rows := []W{pad(10, 9, s.label(label, 17, s.fg, true)), pad(10, 0, s.caption(hint, s.muted))}
	for i, a := range s.library[root].Actions {
		rows = append(rows, row(flex(s.option(fmt.Sprint("edit-action-", i), a.Name+"   "+a.hint(), clean(a.Command), icons.ImageTune, false, func() { s.actionPage(root, i) })),
			rigid(s.button(fmt.Sprint("delete-action-", i), "Remove", nil, false, func() {
				v := s.library[root]
				v.Actions = slices.Delete(slices.Clone(v.Actions), i, i+1)
				s.saveLibrary(root, v)
			}))))
	}
	return append(rows, s.button("add-action", "Add action", icons.ContentAdd, false, func() { s.actionPage(root, -1) }))
}
