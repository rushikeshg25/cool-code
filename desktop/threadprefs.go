package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/session"
)

// Sidebar organization is local to the desktop. Never edit a saved model
// transcript or change its revision just to pin or rename it.
type threadPrefs struct {
	Name     string `json:"name,omitempty"`
	Pinned   bool   `json:"pinned,omitempty"`
	Archived bool   `json:"archived,omitempty"`
}

type threadChange struct {
	before thread
	next   threadPrefs
}

func readThreadPrefs(path string) (map[string]threadPrefs, error) {
	prefs := make(map[string]threadPrefs)
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return prefs, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil, errors.New("Expected a regular desktop-threads.json under 1 MB.")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(data, &prefs) != nil || prefs == nil {
		return nil, errors.New("Invalid JSON in desktop-threads.json.")
	}
	return prefs, nil
}

func (w *workspace) loadPrefs() {
	path, err := desktopPath("desktop-threads.json")
	if err == nil {
		var prefs map[string]threadPrefs
		prefs, err = readThreadPrefs(path)
		if err == nil {
			w.prefs, w.prefsError = prefs, ""
			return
		}
	}
	w.prefsError = clean(err.Error())
}

func (w *workspace) decorate(t thread) thread {
	t.prefs = w.prefs[t.id]
	if t.prefs.Name == "" {
		return t
	}
	if name := strings.TrimSpace(security.SanitizeLine(clean(t.prefs.Name))); name != "" {
		t.title = short(name, 90)
	}
	return t
}

func (w *workspace) organizeThread(change *threadChange, b *bridge) error {
	if change == nil {
		return errors.New("Choose a saved thread.")
	}
	id, next := change.before.id, change.next
	d, err := session.Resolve(w.root, id)
	if err != nil || d.ID != id {
		return errors.New("Thread unavailable. Refresh the project list.")
	}
	next.Name = strings.TrimSpace(security.SanitizeLine(clean(next.Name)))
	if utf8.RuneCountInString(next.Name) > 90 {
		return errors.New("Use a thread name of at most 90 characters.")
	}
	path, err := desktopPath("desktop-threads.json")
	if err != nil {
		return err
	}
	// Merge independent changes made by other project windows. Require a
	// refresh if the same thread was changed since the menu opened.
	prefs, err := readThreadPrefs(path)
	if err != nil {
		return err
	}
	if prefs[id] != change.before.prefs {
		return errors.New("Thread changed in another window. Refresh the project list.")
	}
	if next == (threadPrefs{}) {
		delete(prefs, id)
	} else {
		prefs[id] = next
	}
	if err := writePreferences(path, prefs); err != nil {
		return err
	}
	w.prefs = prefs
	w.prefsError = ""
	if next.Archived && !change.before.prefs.Archived && w.active.id == id {
		if err := w.open(""); err != nil {
			return err
		}
		w.history(b, false)
	}
	return nil
}
