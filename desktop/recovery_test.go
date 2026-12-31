package main

import (
	"os"
	"slices"
	"testing"
	"time"
)

func TestDraftRecoveryRestart(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := &screen{root: "one"}
	s.active = thread{id: "unsaved"}
	s.editor.SetText("a世\nthird")
	s.editor.SetCaret(5, 1)
	s.queue = []string{"first", "next"}
	s.secret.SetText("never save this")
	s.beginRecovery(true)
	if s.recovery != nil {
		t.Fatal("recovery must be opt-in")
	}
	s.chatOptions.Recover = true
	s.beginRecovery(false)
	s.captureDraft()
	// Restart from a completed debounce without relying on a shutdown flush.
	deadline := time.Now().Add(3 * time.Second)
	for {
		f, _ := readLocal[recoveryFile](draftFile)
		if len(f.restore("one")) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no background save")
		}
		time.Sleep(20 * time.Millisecond)
	}
	path, _ := desktopPath(draftFile)
	if st, err := os.Stat(path); err != nil || st.Mode().Perm()&0077 != 0 {
		t.Fatal("draft permissions", err)
	}
	reopened := &screen{root: "one", chatOptions: s.chatOptions}
	reopened.beginRecovery(true)
	reopened.switchDraft(s.active)
	reopened.active = s.active
	a, b := reopened.editor.Selection()
	if a != 5 || b != 1 || reopened.editor.Text() != s.editor.Text() || !reopened.paused || !slices.Equal(s.queue, reopened.queue) || reopened.busy() {
		t.Fatal("restore lost selection or resumed a prompt")
	}
	reopened.editor.SetText("")
	reopened.removeNext()
	reopened.removeNext()
	reopened.endRecovery()
	s.editor.SetText("late edit")
	s.endRecovery()
	f, err := readLocal[recoveryFile](draftFile)
	if err != nil || len(f.restore("one")) != 0 {
		t.Fatal("discarded draft returned", err)
	}
}

func TestDraftRecoveryIsolationAndClear(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	one, two := recoveryFile{}, recoveryFile{}
	save := func(base *recoveryFile, root, id, text string) error {
		var p recoveryFile
		p.put(root, id, savedDraft{Text: text})
		return base.merge(p)
	}
	ch := make(chan error, 2)
	go func() { ch <- save(&one, "one", "", "a") }()
	go func() { ch <- save(&two, "two", "", "b") }()
	for range 2 {
		if err := <-ch; err != nil {
			t.Fatal(err)
		}
	}
	if err := save(&one, "one", "id", "saved"); err != nil {
		t.Fatal(err)
	}
	f, _ := readLocal[recoveryFile](draftFile)
	if f.restore("one")[""].text != "a" || f.restore("one")["id"].text != "saved" || f.restore("two")[""].text != "b" {
		t.Fatal("slots mixed")
	}
	s := &screen{}
	s.clearRecovery()
	if err := save(&two, "two", "", "stale"); err == nil {
		t.Fatal("stale window undid clear")
	}
	path, _ := desktopPath(draftFile)
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := newRecovery(func(error) {}); err == nil {
		t.Fatal("corrupt file ignored")
	}
	s.clearRecovery()
	if f, err := readLocal[recoveryFile](draftFile); err != nil || len(f.Projects) != 0 {
		t.Fatal("clear failed", err)
	}
}

func TestSentDraftStaysGoneAfterRestart(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s, _ := keyboard(t)
	s.root = "project"
	s.active = thread{id: "thread", updated: "saved"}
	s.connected = true
	s.chatOptions.Recover = true
	s.beginRecovery(true)
	s.editor.SetText("unsent")
	s.endRecovery()
	s.editor.SetText("")
	s.beginRecovery(true)
	s.restoreDraft("thread")
	if s.editor.Text() != "unsent" {
		t.Fatal("missing saved draft after clean close")
	}
	s.submit()
	if s.current.action != "query" {
		t.Fatal("nothing submitted")
	}
	s.captureDraft()
	s.endRecovery()
	file, err := readLocal[recoveryFile](draftFile)
	if err != nil || len(file.restore(s.root)) != 0 {
		t.Fatal("submitted draft recovered", err)
	}
}
