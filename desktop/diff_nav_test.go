package main

import (
	"image"
	"strings"
	"testing"

	"gioui.org/io/key"
)

func TestChangesNavigator(t *testing.T) {
	const deletion = "\ndiff --git a/old.go b/old.go\n--- \"a/gone file.go\"\n+++ /dev/null\n@@ -1 +0,0 @@\n--- removed"
	s, press := keyboardAtSize(t, image.Pt(445, 540))
	s.editor.SetText("review later")
	s.receive(event{kind: "inspect", name: "git_diff", text: sampleReview + deletion})
	c := &s.comments
	nav := &c.nav
	if len(nav.files) != 2 || len(nav.hunks) != 3 || nav.files[0] != (changedFile{"new name.go", 0, 3, 2}) || nav.files[1] != (changedFile{"gone file.go", 2, 0, 1}) {
		t.Fatalf("wrong text totals %+v", nav.files)
	}
	original := strings.Join(s.lines, "\n")
	press(key.NameF10, 0)
	click := func(id string) {
		t.Helper()
		if s.buttons[id] == nil {
			t.Fatalf("missing button %s", id)
		}
		s.buttons[id].Click()
		press(key.NameF10, 0)
	}
	click("change-next")
	if c.row != 11 {
		t.Fatal(c.row)
	}
	click("changes-files")
	click("change-file-1")
	if nav.choosing || c.row != len(s.lines)-1 || s.currentChange() != 2 {
		t.Fatal("wrong file", c.row, s.currentChange())
	}
	s.pickComment()
	if a, err := c.diff.anchor(c.row, c.end); err != nil || a.side != "old" || a.start != 1 || a.path != "gone file.go" {
		t.Fatal("comment moved", a, err)
	}
	press(key.NameEscape, 0)
	click("change-prev")
	if c.row != 11 || strings.Join(s.lines, "\n") != original || s.editor.Text() != "review later" || s.busy() {
		t.Fatal("navigation changed diff, lost draft or started a job")
	}
	s.current.value = "staged"
	s.receive(event{kind: "inspect", name: "git_diff", text: sampleReview})
	if s.currentChange() != 0 || len(c.nav.files) != 1 || c.diff.target != "staged" {
		t.Fatal("old navigation state")
	}
	s.receive(event{kind: "inspect", name: "git_diff", text: sampleReview + "\n[Partial diff]"})
	if len(c.nav.files) != 0 {
		t.Fatal("misleading totals for incomplete diff")
	}
}
