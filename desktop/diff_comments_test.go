package main

import (
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"gioui.org/io/key"
)

const sampleReview = `diff --git a/old name.go b/new name.go
rename from old name.go
rename to new name.go
--- a/old name.go
+++ b/new name.go
@@ -5,2 +5,3 @@
-removed
+added
+more
 middle
@@ -52 +53 @@
-other
+next`

func TestDiffAnchorSidesAndRevalidation(t *testing.T) {
	parse := func(s string) diffIndex { return indexDiff(strings.Split(s, "\n"), "staged") }
	d := parse(sampleReview)
	for row, expect := range map[int]string{6: "old name.go · old 5", 7: "new name.go · new 5", 12: "new name.go · new 53"} {
		a, err := d.anchor(row, d.points[row].line)
		if err != nil || !strings.Contains(a.label(), expect) {
			t.Fatal(a.label(), err)
		}
		if i, err := d.locate(a); err != nil || i != row {
			t.Fatal(i, err)
		}
	}
	a, err := d.anchor(7, 6)
	if err != nil || a.excerpt != "+added\n+more" {
		t.Fatal(a, err)
	}
	if _, err = d.anchor(6, 6); err == nil {
		t.Fatal("crossed sides")
	}
	for _, bad := range []string{sampleReview + "\n[Partial diff, request individual paths.]", strings.ReplaceAll(sampleReview, "added", "new"), sampleReview + "\n" + sampleReview, strings.TrimSuffix(sampleReview, "\n+next")} {
		if _, err := parse(bad).locate(a); err == nil {
			t.Fatal("accepted stale, ambiguous or incomplete diff")
		}
	}
}

func TestDiffKeyboardDraftAndCancel(t *testing.T) {
	for _, size := range []image.Point{{X: 440, Y: 490}, {X: 1250, Y: 750}} {
		s, press := keyboardAtSize(t, size)
		s.active = thread{id: "a", updated: "saved"}
		s.editor.SetText("please check")
		s.receive(event{kind: "inspect", name: "git_diff", text: sampleReview})
		press(key.NameF10, 0)
		press("R", key.ModShortcut|key.ModShift)
		press(key.NameDownArrow, 0)
		press(key.NameDownArrow, key.ModShift)
		press(key.NameReturn, 0)
		if s.panel != notePanel || s.comments.row != 7 || s.comments.end != 6 {
			t.Fatalf("%v %s row %d end %d", size, s.panel, s.comments.row, s.comments.end)
		}
		press(key.NameEscape, 0)
		if s.panel != "Changes" || !s.extras.empty() || s.busy() {
			t.Fatal("cancel started work")
		}
		s.beginComment(7, 6)
		press(key.NameF10, 0)
		s.comments.note.SetText("test this")
		press(key.NameReturn, 0)
		if len(s.extras.comments) != 1 || s.editor.Text() != "please check" || s.busy() {
			t.Fatal("lost draft or started work", s.panel, s.pageError)
		}
		switchTo(s, thread{id: "b", updated: "saved"})
		if !s.extras.empty() {
			t.Fatal("leaked review")
		}
		switchTo(s, thread{id: "a", updated: "saved"})
		if len(s.extras.comments) != 1 {
			t.Fatal("missing review")
		}
		s.show(commentsPanel)
		press(key.NameF10, 0)
		s.buttons["review-0-remove"].Click()
		press(key.NameF10, 0)
		if !s.extras.empty() || s.editor.Text() != "please check" || len(s.jobs) != 0 {
			t.Fatal("removal changed draft or sent a request")
		}
	}
}

func TestDiffCommentsSingleFollowUp(t *testing.T) {
	w, b := testWorkspace(t)
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = w.root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	write := func(path, data string) {
		if err := os.WriteFile(w.path(path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	for _, path := range []string{"a.txt", "b.txt"} {
		write(path, "private context\nold\n")
	}
	git("add", "a.txt", "b.txt")
	git("-c", "user.name=Test", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture")
	write("a.txt", "private context\nnew a\n")
	git("add", "a.txt")
	write("b.txt", "private context\nnew b\n")
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		count.Add(1)
		data, _ := io.ReadAll(r.Body)
		for _, term := range []string{"new a", "new b", "note one", "note two", "typed draft"} {
			if !strings.Contains(string(data), term) {
				t.Errorf("missing %s", term)
			}
		}
		if strings.Contains(string(data), "private context") || strings.Contains(string(data), "hardcoded-secret-value") {
			t.Error("sent unselected text or secret")
		}
		out.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(out, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("COOLCODE_API_BASE_URL", srv.URL+"/v1")
	if err := w.run(t.Context(), request{action: "effort", value: "high"}, b); err != nil {
		t.Fatal(err)
	}
	var x promptExtras
	for target, note := range map[string]string{"staged": "note one apiKey: hardcoded-secret-value", "": "note two"} {
		text, err := w.inspect(t.Context(), "git_diff", target)
		if err != nil {
			t.Fatal(err)
		}
		d := indexDiff(strings.Split(strings.TrimRight(text, "\r\n"), "\n"), target)
		for i := range d.points {
			if !strings.HasPrefix(d.lines[i], "+new") {
				continue
			}
			a, err := d.anchor(i, 2)
			if err != nil {
				t.Fatal(err)
			}
			x.comments = append(x.comments, diffComment{a, note})
		}
	}
	if len(x.comments) != 2 {
		t.Fatal("missing comments", len(x.comments))
	}
	req := request{action: "query", value: "typed draft", extras: x, mailbox: &turnMailbox{}}
	write("b.txt", "private context\nchanged\n")
	if err := w.run(t.Context(), req, b); err == nil || count.Load() != 0 {
		t.Fatal("stale review was sent")
	}
	write("b.txt", "private context\nnew b\n")
	if err := w.run(t.Context(), req, b); err != nil || count.Load() != 1 {
		t.Fatal(err, count.Load())
	}
	w.active.proc.Permissions([]string{"deny", "git_diff"})
	if _, err := x.verify(t.Context(), w); err == nil {
		t.Fatal("review ignored permission change")
	}
}
