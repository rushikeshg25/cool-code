package main

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
	"unicode/utf8"
)

const draftFile = "desktop-drafts.json"

// Only plain composer text is eligible. Never serialize an editor, request,
// thread, pending approval or attachment.
type savedDraft struct {
	Text       string
	Start, End int
	Queue      []string
	Revision   string
}

type recoveryFile struct {
	Epoch    string
	Projects map[string]map[string]savedDraft
}

func (f *recoveryFile) put(root, id string, d savedDraft) {
	if f.Projects == nil {
		f.Projects = make(map[string]map[string]savedDraft)
	}
	if f.Projects[root] == nil {
		f.Projects[root] = make(map[string]savedDraft)
	}
	f.Projects[root][id] = d
}

func (f recoveryFile) restore(root string) map[string]draft {
	out := make(map[string]draft)
	for id, d := range f.Projects[root] {
		n := utf8.RuneCountInString(d.Text)
		if d.Revision == "" || min(d.Start, d.End) < 0 || max(d.Start, d.End) > n || (n == 0 && len(d.Queue) == 0) {
			continue
		}
		out[id] = draft{text: d.Text, start: d.Start, end: d.End, queue: slices.Clone(d.Queue)}
	}
	return out
}

func withDraftLock(fn func(string) error) error {
	path, err := desktopPath(draftFile)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = lockDrafts(f); err != nil {
		return err
	}
	return fn(path)
}

// Windows agree on an epoch and on the revision read for each slot. Keep a
// revision even for empty slots so a late writer cannot revive discarded text.
func (base *recoveryFile) merge(pending recoveryFile) error {
	return withDraftLock(func(path string) error {
		current, err := readLocal[recoveryFile](draftFile)
		if err != nil {
			return err
		}
		if current.Epoch != base.Epoch {
			return errors.New("Saved drafts cleared in another window. Reopen to resume recovery.")
		}
		var conflict error
		for root, rows := range pending.Projects {
			for id, d := range rows {
				if current.Projects[root][id].Revision != base.Projects[root][id].Revision {
					conflict = errors.New("Draft changed in another window. The local copy is in memory only.")
					continue
				}
				d.Revision = rand.Text()
				current.put(root, id, d)
				rows[id] = d
			}
		}
		if err = writePreferences(path, current); err != nil {
			return err
		}
		for root, rows := range pending.Projects {
			for id, d := range rows {
				if current.Projects[root][id].Revision == d.Revision {
					base.put(root, id, d)
				}
			}
		}
		return conflict
	})
}

type recovery struct {
	initial recoveryFile
	last    recoveryFile // UI thread only
	mu      sync.Mutex
	pending recoveryFile
	urgent  bool
	wake    chan struct{}
	done    chan struct{}
}

func newRecovery(report func(error)) (*recovery, error) {
	f, err := readLocal[recoveryFile](draftFile)
	if err != nil {
		return nil, err
	}
	r := &recovery{initial: f, wake: make(chan struct{}, 1), done: make(chan struct{})}
	base := recoveryFile{Epoch: f.Epoch}
	for root, rows := range f.Projects {
		for id, d := range rows {
			base.put(root, id, d)
			r.last.put(root, id, d)
		}
	}
	go func() {
		defer close(r.done)
		timer := time.NewTimer(time.Hour)
		timer.Stop()
		defer timer.Stop()
		for {
			select {
			case _, ok := <-r.wake:
				if ok {
					r.mu.Lock()
					urgent := r.urgent
					r.mu.Unlock()
					if urgent {
						timer.Stop()
						r.flush(&base, report)
					} else {
						timer.Reset(350 * time.Millisecond)
					}
					continue
				}
			case <-timer.C:
				r.flush(&base, report)
				continue
			}
			r.flush(&base, report)
			return
		}
	}()
	return r, nil
}

func (r *recovery) flush(base *recoveryFile, report func(error)) {
	r.mu.Lock()
	p := r.pending
	r.pending = recoveryFile{}
	r.urgent = false
	r.mu.Unlock()
	if len(p.Projects) > 0 {
		if err := base.merge(p); err != nil {
			report(err)
		}
	}
}

func (r *recovery) observe(root, id string, d savedDraft) {
	prev := r.last.Projects[root][id]
	if d.Text == prev.Text && d.Start == prev.Start && d.End == prev.End && slices.Equal(d.Queue, prev.Queue) {
		return
	}
	d.Queue = slices.Clone(d.Queue)
	r.last.put(root, id, d)
	r.mu.Lock()
	// A send or discard must not sit behind later keystrokes.
	r.urgent = r.urgent || (d.Text == "" && prev.Text != "") || len(d.Queue) < len(prev.Queue)
	r.pending.put(root, id, d)
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (s *screen) captureDraft() {
	if s.recovery == nil || s.active.id == "" {
		return
	}
	a, b := s.editor.Selection()
	s.recovery.observe(s.root, draftKey(s.active), savedDraft{Text: s.editor.Text(), Start: a, End: b, Queue: s.queue})
}

func (s *screen) beginRecovery(restore bool) {
	if !s.chatOptions.Recover || s.recovery != nil {
		return
	}
	r, err := newRecovery(func(err error) {
		select {
		case s.events <- event{kind: "draft-error", text: err.Error()}:
			if s.invalidate != nil {
				s.invalidate()
			}
		default:
		}
	})
	if err != nil {
		s.pageError = err.Error()
		s.status = "Cannot read saved drafts. Check Settings → Chat."
		return
	}
	s.recovery = r
	if restore {
		s.drafts = r.initial.restore(s.root)
	}
}

func (s *screen) endRecovery() {
	if s.recovery == nil {
		return
	}
	s.captureDraft()
	close(s.recovery.wake)
	<-s.recovery.done
	s.recovery = nil
}

func (s *screen) clearRecovery() {
	s.endRecovery()
	err := withDraftLock(func(path string) error { return writePreferences(path, recoveryFile{Epoch: rand.Text()}) })
	if err != nil {
		s.pageError = err.Error()
		return
	}
	s.pageError = ""
	s.beginRecovery(false)
	if r := s.recovery; r != nil {
		// Existing in-memory drafts are eligible again only after a change.
		remember := func(root string, m map[string]draft) {
			for id, d := range m {
				r.last.put(root, id, savedDraft{Text: d.text, Start: d.start, End: d.end, Queue: slices.Clone(d.queue)})
			}
		}
		remember(s.root, s.drafts)
		for _, v := range s.visited {
			remember(v.root, v.drafts)
		}
		a, b := s.editor.Selection()
		r.last.put(s.root, draftKey(s.active), savedDraft{Text: s.editor.Text(), Start: a, End: b, Queue: slices.Clone(s.queue)})
	}
}
