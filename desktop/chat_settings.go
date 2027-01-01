package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"

	"gioui.org/layout"
	"github.com/rushikeshg25/cool-code/internal/agent"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// Desktop choices live outside the checkout. Do not overwrite an unreadable
// file or a configuration that another window edited.
func readLocal[T any](name string) (v T, err error) {
	path, err := desktopPath(name)
	if err != nil {
		return v, err
	}
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return v, fmt.Errorf("Expected a regular %s file under 1 MB", name)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal(raw, &v); err != nil {
		var zero T
		return zero, fmt.Errorf("Cannot read %s: %w", name, err)
	}
	return v, nil
}

func saveLocal[T any](name string, current, next T) error {
	prev, err := readLocal[T](name)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(prev, current) {
		return errors.New("Settings changed in another window. Reopen this page before saving.")
	}
	path, err := desktopPath(name)
	if err != nil {
		return err
	}
	return writePreferences(path, next)
}

const chatFile = "desktop-chat.json"

type chatOptions struct {
	DefaultEffort                                         string
	FullView, DockFiles                                   bool
	Plain, ModifiedEnter, OriginalSize, Steer, LastPrompt bool
	ExpandedPreview, Recover                              bool
}

func (s *screen) setChat(next chatOptions) {
	if err := saveLocal(chatFile, s.chatOptions, next); err != nil {
		s.pageError = err.Error()
		return
	}
	s.pageError = ""
	changed := s.chatOptions.Recover != next.Recover
	s.chatOptions = next
	if changed {
		if next.Recover {
			s.beginRecovery(false)
		} else {
			s.clearRecovery()
		}
	}
}
func (s *screen) choice(id, text string, fn func()) W {
	return s.click(id, fn, func(bg, fg ink) W {
		if bg.A == 0 {
			bg = s.card
		}
		return surface(bg, s.border, 7, pad(10, 6, row(rigid(s.label(text, 13, s.fg, false)), gap(10), rigid(s.icon(icons.ActionSwapVert, fg, 15)))))
	}, false)
}
func (s *screen) chatRows() []W {
	opts := s.chatOptions
	toggle := func(id, label, help string, v *bool, invert bool) W {
		return s.toggleRow(id, label, help, *v != invert, func() { *v = !*v; s.setChat(opts) })
	}
	send, follow := "Enter", "Queue"
	opposite := shortcutLabel("Enter")
	if opts.ModifiedEnter {
		send = opposite
		opposite = shortcutLabel("Shift+Enter")
	}
	if opts.Steer {
		follow = "Steer"
	}
	where, files := "Side panel", "Dialog"
	if opts.FullView {
		where = "Main view"
	}
	if opts.DockFiles {
		files = "Side panel"
	}
	controls := []W{
		s.setting("Default reasoning", "Applies to new chats. Configured follows project or CLI settings.", s.button("default-effort", defaultLabel(opts.DefaultEffort), icons.NavigationExpandMore, s.preferences.chooseDefault, func() {
			s.preferences.chooseDefault = !s.preferences.chooseDefault
		})),
	}
	if s.preferences.chooseDefault {
		for _, level := range modelEfforts(s.provider, s.model) {
			controls = append(controls, s.option("default-"+level, defaultLabel(level), "", nil, opts.DefaultEffort == level, func() {
				opts.DefaultEffort = level
				s.setChat(opts)
				s.preferences.chooseDefault = false
			}))
		}
	}
	controls = append(controls, toggle("rich", "Preview Markdown as you type", "", &opts.Plain, true))
	if !opts.Plain {
		controls = append(controls, toggle("preview-size", "Preview up to eight lines", "", &opts.ExpandedPreview, false))
	}
	controls = append(controls,
		s.setting("Send shortcut", "", s.choice("send-key", send, func() { opts.ModifiedEnter = !opts.ModifiedEnter; s.setChat(opts) })),
		toggle("resize", "Resize image attachments", "Limit the longest edge to 2,000 px. File limit 10 MiB.", &opts.OriginalSize, true),
	)
	conversation := []W{
		s.setting("Follow-ups", "Queue or steer. "+opposite+" switches once.", s.choice("follow-mode", follow, func() { opts.Steer = !opts.Steer; s.setChat(opts) })),
		toggle("last-prompt", "Reopen at my last message", "", &opts.LastPrompt, false),
		toggle("recover-drafts", "Recover drafts on this device", "Text and paused follow-ups · ~/.coolcode/desktop-drafts.json", &opts.Recover, false),
	}
	if opts.Recover {
		conversation = append(conversation, s.setting("Clear saved drafts", "Turning recovery off also clears saved copies.", s.button("clear-drafts", "Clear", nil, false, s.clearRecovery)))
	}
	return []W{
		s.group("Composer", controls...),
		s.group("Conversation", append(conversation,
			s.setting("Subagents and side chats", "Ctrl-click or middle-click to open in the main view.", s.choice("chat-placement", where, func() { opts.FullView = !opts.FullView; s.setChat(opts) })),
			s.setting("File links", "", s.choice("file-placement", files, func() { opts.DockFiles = !opts.DockFiles; s.setChat(opts) })))...),
	}
}

// Each query owns its mailbox. A late steer, including one submitted between
// the final provider response and the next frame, goes back to the UI queue.
type turnMailbox struct {
	mu        sync.Mutex
	processor *agent.Processor
	pending   []string
}

func (m *turnMailbox) send(text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.processor != nil {
		m.processor.EnqueueMessage(text)
	} else {
		m.pending = append(m.pending, text)
	}
}
func (m *turnMailbox) bind(p *agent.Processor) func() {
	if m == nil {
		return func() {}
	}
	m.mu.Lock()
	m.processor = p
	for _, t := range m.pending {
		p.EnqueueMessage(t)
	}
	m.pending = nil
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.pending = p.TakeQueuedMessages()
		m.processor = nil
	}
}
func (m *turnMailbox) take() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.pending
	m.pending = nil
	return list
}
func (b *bridge) QueueDelivered(messages []string) { b.user(strings.Join(messages, "\n")) }

func (s *screen) previewMarkdown(g C) D {
	lines := 3
	if s.chatOptions.ExpandedPreview {
		lines = 8
	}
	if s.chatOptions.Plain || s.editor.Len() == 0 || s.editor.Len() > 16384 || g.Constraints.Max.Y < g.Dp(380) {
		return D{}
	}
	source := s.editor.Text()
	if !strings.Contains(source, "# ") && !strings.ContainsAny(source, "`*") && !strings.Contains(source, "- ") {
		return D{}
	}
	rows := strings.Split(source, "\n")
	// Preserve the source and caret in the actual editor. Render a bounded
	// preview, including code fences that start above the visible excerpt.
	start := max(0, len(rows)-lines)
	inCode := false
	var parts []layout.FlexChild
	for i, line := range rows {
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		if i < start {
			continue
		}
		text := s.label(line, 13, s.muted, false)
		if inCode || strings.HasPrefix(line, "`") && strings.HasSuffix(line, "`") {
			text = s.label(strings.Trim(line, "`"), 13, s.accentText, false)
		} else if strings.HasPrefix(line, "#") {
			text = s.label(strings.TrimLeft(line, "# "), 15, s.accentText, true)
		} else if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			text = s.label("•  "+line[2:], 13, s.fg, false)
		} else if strings.Count(line, "**") >= 2 {
			text = s.label(strings.ReplaceAll(line, "**", ""), 14, s.fg, true)
		}
		parts = append(parts, rigid(text))
	}
	if len(parts) == 0 {
		return D{}
	}
	return pad(8, 7, col(parts...))(g)
}
