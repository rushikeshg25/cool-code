package main

import (
	"image"
	"os"
	"reflect"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/session"
)

func TestOrganizeThreadsDoesNotRewriteHistory(t *testing.T) {
	w, b := testWorkspace(t)
	w.active.proc.Restore(transcript(2), "", nil)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	parent := w.info().active
	original := session.Load(parent.id)
	if err := w.run(t.Context(), request{action: "fork"}, b); err != nil {
		t.Fatal(err)
	}
	child := w.info().active
	if child.parent != parent.id {
		t.Fatal("missing link to original chat")
	}
	update := func(item thread, next threadPrefs) error {
		return w.run(t.Context(), request{action: "organize", organize: &threadChange{before: item, next: next}}, b)
	}
	named := threadPrefs{Name: "Design notes", Pinned: true}
	if err := update(parent, named); err != nil {
		t.Fatal(err)
	}
	if err := update(parent, threadPrefs{Archived: true}); err == nil {
		t.Fatal("overwrote a changed thread")
	}
	// Re-read the preferences via a different workspace.
	fresh := &workspace{root: w.root}
	fresh.list()
	rows := fresh.info().chats
	if len(rows) != 2 || rows[0].id != parent.id || rows[0].title != named.Name || !rows[0].prefs.Pinned {
		t.Fatalf("unexpected sidebar after restart: %+v", rows)
	}
	if err := update(child, threadPrefs{Archived: true}); err != nil {
		t.Fatal(err)
	}
	state := w.info()
	if state.active.id == child.id || len(state.archived) != 1 || state.archived[0].id != child.id || len(state.chats) != 1 {
		t.Fatalf("wrong thread archived: %+v", state.chats)
	}
	if err := update(state.archived[0], threadPrefs{}); err != nil {
		t.Fatal(err)
	}
	if len(w.info().archived) != 0 || len(w.info().chats) != 2 || !reflect.DeepEqual(session.Load(parent.id), original) {
		t.Fatal("restore changed transcript or sidebar")
	}
	if err := update(rows[0], threadPrefs{}); err != nil {
		t.Fatal(err)
	}
	if w.info().chats[0].id != child.id || w.info().chats[1].title != parent.title {
		t.Fatal("could not revert custom title and pin")
	}
}

func TestThreadPreferencesRejectInvalidOrForeignData(t *testing.T) {
	w, b := testWorkspace(t)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	original := w.active.thread
	path, err := desktopPath("desktop-threads.json")
	if err != nil {
		t.Fatal(err)
	}
	attempt := func(item thread) error {
		return w.organizeThread(&threadChange{before: item, next: threadPrefs{Pinned: true}}, b)
	}
	foreign := session.Load(original.id)
	foreign.ID = session.NewID()
	foreign.Cwd = t.TempDir()
	if err := session.Save(*foreign); err != nil {
		t.Fatal(err)
	}
	if err := attempt(savedThread(foreign)); err == nil {
		t.Fatal("updated another project's thread")
	}
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	w.list()
	if w.info().prefsError == "" || len(w.info().chats) != 1 || attempt(original) == nil {
		t.Fatal("expected recoverable sidebar warning")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{broken" {
		t.Fatal("changed invalid preferences")
	}
}

func TestForkThreadMenuOnlyTargetsActiveChat(t *testing.T) {
	s, press := keyboard(t)
	s.active = thread{id: "current", title: "Active chat", updated: "today"}
	s.chats = []thread{s.active, {id: "other", title: "Another chat"}}
	s.messages = []entry{{role: "Cool-Code", body: "A reply"}}
	press(key.NameF10, 0)
	s.buttons["more-other"].Click()
	press(key.NameF10, 0)
	if s.menu == nil || s.buttons["thread-Fork thread"] != nil {
		t.Fatal("another thread's menu must not fork the active chat")
	}
	press(key.NameEscape, 0)
	s.buttons["more-current"].Click()
	press(key.NameF10, 0)
	fork := s.buttons["thread-Fork thread"]
	if fork == nil {
		t.Fatal("active thread menu is missing Fork thread")
	}
	fork.Click()
	press(key.NameF10, 0)
	if s.menu != nil || s.current.action != "fork" || s.current.fork != nil {
		t.Fatal("menu should close and fork the entire active thread")
	}
}

func TestEditPromptKeepsDraftAndOpenParent(t *testing.T) {
	w, b := testWorkspace(t)
	w.active.proc.Restore([]llm.Message{{Role: llm.RoleUser, Text: "first"}, {Role: llm.RoleAssistant, Text: "first reply"}, {Role: llm.RoleUser, Text: "later"}, {Role: llm.RoleAssistant, Text: "later reply"}}, "", nil)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	s, press := keyboard(t)
	b.emit = s.receive
	w.history(b, false)
	s.info = w.info()
	src := s.active
	s.editor.SetText("unsent")
	s.queue = []string{"pending"}
	s.paused = true
	press(key.NameF10, 0)
	run := func(action string) {
		t.Helper()
		if len(s.jobs) != 1 {
			t.Fatalf("missing %s", action)
		}
		j := <-s.jobs
		if j.req.action != action {
			t.Fatalf("got %s, want %s", j.req.action, action)
		}
		if err := w.run(j.ctx, j.req, b); err != nil {
			t.Fatal(err)
		}
		state := w.info()
		s.receive(event{kind: "done", state: &state})
		press(key.NameF10, 0)
	}
	s.buttons["edit-prompt-2"].Click()
	press(key.NameF10, 0)
	run("edit-prompt")
	if s.active.id == src.id || len(s.messages) != 2 || s.editor.Text() != "later" || len(s.jobs) != 0 || len(s.queue) != 0 || s.active.parent != src.id {
		t.Fatal("unexpected prompt branch")
	}
	s.editor.SetText("alternate")
	s.buttons["more-"+s.active.id].Click()
	press(key.NameF10, 0)
	s.buttons["thread-Open parent"].Click()
	press(key.NameF10, 0)
	run("open")
	if s.editor.Text() != "unsent" || len(s.queue) != 1 || !s.paused || s.active.id != src.id || len(s.messages) != 4 {
		t.Fatal("return lost source state")
	}
	press(key.NameF2, 0)
	if s.menu == nil || !s.menu.rename {
		t.Fatal("no rename editor")
	}
	s.menu.name.SetText("Roadmap")
	press(key.NameReturn, 0)
	run("organize")
	if s.active.title != "Roadmap" || s.editor.Text() != "unsent" || len(s.jobs) > 0 {
		t.Fatal("renaming consumed draft")
	}
}

func TestChatScrollsWithoutScrollbar(t *testing.T) {
	var router input.Router
	size := image.Pt(720, 640)
	s, press := keyboardRouter(t, size, 2, &router)
	s.collapsed = true
	for range 40 {
		s.add(entry{role: "Cool-Code", body: "A reply"})
	}
	press(key.NameF10, 0)
	// The former scrollbar strip should scroll just like the rest of the chat.
	edge := f32.Pt(float32(size.X-5), 130)
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: edge})
	press(key.NameF10, 0)
	if s.history.TrackHovered() || s.history.IndicatorHovered() {
		t.Fatal("chat scrollbar still captures pointer events")
	}
	router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: edge, Scroll: f32.Pt(0, -190)})
	press(key.NameF10, 0)
	if !s.history.Position.BeforeEnd || s.buttons["jump-latest"] == nil {
		t.Fatal("scrolling up at the right edge did not reveal older messages and Latest")
	}
}

func TestLatestAndCopyCode(t *testing.T) {
	s, press := keyboard(t)
	for i := 0; i < 40; i++ {
		s.messages = append(s.messages, entry{role: "Cool-Code", body: strings.Repeat("sample ", 12)})
	}
	s.messages[0].body = "Example\n```go\nfmt.Println(42)\n```"
	s.history.ScrollTo(0)
	press(key.NameF10, 0)
	if s.buttons["copy-code-0-1"] == nil || s.buttons["jump-latest"] == nil {
		t.Fatal("missing chat actions")
	}
	s.buttons["copy-code-0-1"].Click()
	press(key.NameF10, 0)
	if s.copied != "copy-code-0-1" {
		t.Fatal("missing copy feedback")
	}
	s.buttons["jump-latest"].Click()
	press(key.NameF10, 0)
	if s.history.Position.BeforeEnd || s.history.Position.First == 0 {
		t.Fatal("didn't reach newest message")
	}
}

func TestPreviewDoesNotSwitchThreads(t *testing.T) {
	w, b := testWorkspace(t)
	w.active.proc.Restore(transcript(10), "", nil)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	saved := w.active.thread
	if err := w.open(""); err != nil {
		t.Fatal(err)
	}
	active := w.active
	s, press := keyboard(t)
	s.info = w.info()
	s.editor.SetText("draft")
	s.queue = []string{"later"}
	s.paused = true
	s.openThreadMenu(saved, 0)
	press(key.NameF10, 0)
	s.buttons["thread-Preview"].Click()
	press(key.NameF10, 0)
	if len(s.jobs) != 1 || s.menu != nil {
		t.Fatal("missing preview request")
	}
	b.emit = s.receive
	if err := w.run(t.Context(), (<-s.jobs).req, b); err != nil {
		t.Fatal(err)
	}
	info := w.info()
	s.receive(event{kind: "done", state: &info})
	press(key.NameF10, 0)
	if s.fileOverlay == nil || len(s.fileOverlay.excerpts) == 0 || len(s.fileOverlay.excerpts) > 6 {
		t.Fatal("missing preview")
	}
	press(key.NameEscape, 0)
	if s.overlayOpen() || w.active != active || s.active.id != active.id || s.editor.Text() != "draft" || len(s.queue) != 1 || s.queue[0] != "later" || !s.paused || len(s.chrome.trail) != 0 || len(s.messages) > 0 {
		t.Fatal("preview disturbed working thread")
	}
}

func TestRestoreArchivedByKeyboard(t *testing.T) {
	// A key may arrive before another animation or blink triggers a frame.
	s, press := keyboardFrames(t, image.Pt(1140, 760), 1)
	s.archived = []thread{{id: "archived", title: "Notes", updated: "saved", prefs: threadPrefs{Archived: true}}}
	s.editor.SetText("keep draft")
	s.buttons["thread-filter"].Click()
	press(key.NameF10, 0)
	press(key.NameF10, 0)
	for range archivedThreads {
		press(key.NameDownArrow, 0)
	}
	press(key.NameReturn, 0)
	if s.bar.filter != archivedThreads || s.bar.open {
		t.Fatalf("selected %v", s.bar)
	}
	press(key.NameReturn, 0)
	if s.menu == nil {
		t.Fatal("no menu")
	}
	press(key.NameUpArrow, 0)
	if s.menu == nil || s.menu.index != 3 || s.threadActions(s.menu.item)[s.menu.index].label != "Restore" {
		t.Fatal("first arrow key did not select Restore")
	}
	press(key.NameReturn, 0)
	if s.menu != nil || len(s.jobs) != 1 || s.editor.Text() != "keep draft" {
		t.Fatalf("no restore: menu=%v jobs=%d text=%s", s.menu != nil, len(s.jobs), s.editor.Text())
	}
	job := <-s.jobs
	if job.req.action != "organize" || job.req.organize.next.Archived {
		t.Fatal("incorrect action")
	}
}

func TestZoomPreservesFollowAndReadingPosition(t *testing.T) {
	s, press := keyboard(t)
	for i := 0; i < 45; i++ {
		s.add(entry{role: "Cool-Code", body: strings.Repeat("long reply ", 9)})
	}
	press(key.NameF10, 0)
	if s.history.Position.BeforeEnd {
		t.Fatal("did not open at newest reply")
	}
	for range 3 {
		press("=", key.ModShortcut)
		if s.history.Position.BeforeEnd {
			t.Fatalf("zoom left the newest reply at %d%%", 100+s.zoom)
		}
	}
	s.history.ScrollTo(5)
	press("-", key.ModShortcut)
	if !s.history.Position.BeforeEnd || s.history.Position.First != 5 {
		t.Fatalf("zoom jumped away from older message: %+v", s.history.Position)
	}
}

func TestImagePromptPresentation(t *testing.T) {
	w, b := testWorkspace(t)
	messages := transcript(2)
	messages[0].Text = "[User-selected image, available on this request only]\nRead the card"
	w.active.proc.Restore(messages, "", nil)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	var s screen
	b.emit = s.receive
	w.history(b, false)
	if w.info().active.title != "Read the card" || len(s.messages) != 2 || s.messages[0].body != "[Image] Read the card" {
		t.Fatalf("unexpected image title or transcript: %q, %+v", w.info().active.title, s.messages)
	}
	saved, _, _, _ := w.active.proc.Snapshot()
	if saved[0].Text != messages[0].Text || s.messages[0].fork != nil {
		t.Fatal("image history changed or marked as editable")
	}
}
