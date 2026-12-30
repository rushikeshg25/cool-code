package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gioui.org/io/key"
)

func TestProjectLibraryEditorAndPicker(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, press := keyboard(t)
	root, old, other, linked := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	s.root = root
	s.projects = []string{root, old, other}
	s.editor.SetText("unfinished")
	s.show("Projects")
	frame := func() { press(key.NameF10, 0) }
	click := func(id string) {
		t.Helper()
		if s.buttons[id] == nil {
			t.Fatalf("no %s in %s", id, s.projectForm.view)
		}
		s.buttons[id].Click()
		frame()
		if s.pageError != "" {
			t.Fatal(s.pageError)
		}
	}
	frame()
	click("import-projects")
	click("import-2")
	if s.projectForm.root != other {
		t.Fatal("wrong import")
	}
	s.projectForm.name.SetText("Special project")
	s.projectForm.icon.SetText("SP")
	click("save-project")
	s.projectForm.checkout.SetText(linked)
	click("link-checkout")
	click("add-action")
	s.projectForm.name.SetText("Test")
	s.projectForm.command.SetText("go test ./...")
	click("action-key")
	click("save-action")
	if s.library.owner(linked) != other || s.library[other].Icon != "SP" || s.library.actions(linked)[0].Shortcut != 1 {
		t.Fatal("checkout settings missing", s.library)
	}
	press(key.NameEscape, 0)
	if s.projectForm.view != "" || s.panel != "Projects" {
		t.Fatal("expected projects")
	}
	s.show("Open project")
	s.path.SetText("sPeCIaL")
	if !slices.Equal(s.projectResults(), []string{other, linked}) {
		t.Fatal(s.projectResults())
	}
	s.show("Projects")
	frame()
	click("forget-1")
	if s.library[other].Hidden {
		t.Fatal("removed without confirmation")
	}
	click("forget-1")
	if !slices.Equal(s.libraryPaths(), []string{root, old}) {
		t.Fatal(s.libraryPaths())
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
	s.projectForm.folder.SetText(other)
	click("add-project")
	if s.projectForm.root != other || s.library[other].Hidden || s.editor.Text() != "unfinished" {
		t.Fatal("could not restore project without losing draft")
	}
}

func TestProjectActionInheritanceAndConflicts(t *testing.T) {
	root, linked, other := t.TempDir(), t.TempDir(), t.TempDir()
	p := projectLibrary{
		"":   {Actions: []projectAction{{"Test", "go test", 1}, {"Build", "go build", 2}}},
		root: {Checkouts: []string{linked}, Actions: []projectAction{{"test", "go test ./...", 1}}},
	}
	if err := p.validate(); err != nil {
		t.Fatal(err)
	}
	if p.actions(other)[0].Command != "go test" || p.actions(linked)[0].Command != "go test ./..." || len(p.actions(linked)) != 2 {
		t.Fatal("wrong command inheritance")
	}
	s, press := keyboard(t)
	s.root = linked
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := saveLocal(projectsFile, nil, p); err != nil {
		t.Fatal(err)
	}
	s.show("Projects")
	if !slices.Equal(s.library.actions(linked), p.actions(linked)) {
		t.Fatal("actions changed when reloading project settings", s.pageError)
	}
	press("1", key.ModShortcut|key.ModAlt)
	if s.busy() {
		t.Fatal("action ran behind a dialog")
	}
	s.show("")
	press("1", key.ModShortcut|key.ModAlt)
	if s.current.action != "project-action" || s.current.script.Command != "go test ./..." {
		t.Fatal("shortcut did not use override", s.current)
	}
	for _, v := range []projectPrefs{
		{Checkouts: []string{linked}},
		{Checkouts: []string{other}},
		{Actions: []projectAction{{"Lint", "go vet", 2}}},
		{Actions: []projectAction{{"Test", "go test\ntrue", 0}}},
		{Actions: []projectAction{{"Test", "go test", 0}, {"TEST", "go test", 0}}},
	} {
		p[other] = v
		if p.validate() == nil {
			t.Errorf("accepted invalid project %+v", v)
		}
	}
}

func TestActionNeedsFreshApprovalInCheckout(t *testing.T) {
	w, b := testWorkspace(t)
	a := projectAction{Name: "Verify", Command: "printf done > checked && printf success"}
	r := request{action: "project-action", script: a}
	allow := false
	asked := 0
	var output string
	b.emit = func(e event) {
		switch e.kind {
		case "prompt":
			asked++
			if e.prompt.detail != w.root+"\n\n"+a.Command || e.prompt.test {
				t.Error("approval details incomplete")
			}
			e.prompt.reply <- decision{allow: allow}
		case "action-output":
			output = e.text
		}
	}
	run := func() {
		t.Helper()
		if err := w.run(t.Context(), r, b); err != nil {
			t.Fatal(err)
		}
	}
	run()
	marker := filepath.Join(w.root, "checked")
	if _, err := os.Stat(marker); !os.IsNotExist(err) || output != "" || asked != 1 {
		t.Fatal("denial failed")
	}
	allow = true
	run()
	if v, err := os.ReadFile(marker); err != nil || string(v) != "done" || !strings.Contains(output, "exit 0") || asked != 2 {
		t.Fatalf("missing approved result %v %s", err, output)
	}
	w.active.proc.Permissions([]string{"deny", "shell_command"})
	if err := w.run(t.Context(), r, b); err == nil || asked != 2 {
		t.Fatal("ignored shell denial")
	}
}
