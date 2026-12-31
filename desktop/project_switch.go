package main

import (
	"context"
	"errors"
	"slices"

	"gioui.org/layout"
	"gioui.org/widget"
)

// Prepare the destination before retiring the active processors. Only a
// successful switch can change the window or its tool permissions.
func (w *workspace) switchProject(ctx context.Context, r request, b *bridge) error {
	root, err := projectRoot(r.value)
	if err != nil || root != r.value {
		return errors.New("Project folder changed or is no longer accessible. Select it again.")
	}
	next := workspace{root: root}
	next.list()
	// A saved thread may have been removed while this project was inactive.
	if r.resume != "" && !slices.ContainsFunc(next.chats, func(t thread) bool { return t.id == r.resume }) {
		r.resume = ""
	}
	if err := next.open(r.resume); err != nil {
		return err
	}
	for _, c := range []*chat{w.active, w.previous} {
		if c == nil || !c.proc.HasRunningJobs() {
			continue
		}
		if !b.ask(ctx, &prompt{
			title:  "Stop background jobs and switch projects?",
			detail: "The agent still has commands running in this folder. Your terminal stays open.",
		}).allow {
			next.close()
			return errors.New("Stayed in this project. Background jobs are still running.")
		}
		break
	}
	if err := ctx.Err(); err != nil {
		next.close()
		return err
	}
	w.close()
	*w = next
	w.history(b, false)
	return nil
}

// Retain unsent work and user-operated shells in this window. Never share
// a processor, permission grant or new-thread draft between folders.
type projectView struct {
	root, resume string
	drafts       map[string]draft
	shell        *terminalSession
}

func (s *screen) activateProject(root, threadID string) {
	s.saveDraft()
	old := projectView{root: s.root, resume: draftKey(s.active), drafts: s.drafts, shell: s.terminal.session}
	var next projectView
	for i, v := range s.visited {
		if v.root == root {
			next = v
			s.visited = slices.Delete(s.visited, i, i+1)
			break
		}
	}
	s.visited = append(s.visited, old)
	s.root, s.branch = root, ""
	s.info = info{}
	s.drafts = next.drafts
	if next.root == "" && s.recovery != nil {
		s.drafts = s.recovery.initial.restore(root)
	}
	if next.resume != threadID {
		next.resume = ""
	}
	s.restoreDraft(next.resume)
	s.terminal = terminalPanel{session: next.shell}
	s.chrome.trail, s.chrome.index = nil, 0
	s.bar, s.threadIndex = threadBarState{}, 0
	s.lines, s.inspectArg = nil, ""
	s.projectForm = projectForm{}
	s.answer = widget.Editor{SingleLine: true}
	s.search = widget.Editor{SingleLine: true}
	s.threads.Position = layout.Position{}
	s.keys = keyState{}
	s.loadKeys()
}

func (s *screen) closeTerminals() {
	s.terminal.close()
	for _, v := range s.visited {
		v.shell.close()
	}
}
