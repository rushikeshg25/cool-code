package mobile

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

type Row struct{ Role, Text string }
type Prompt struct {
	ID, Kind, Title, Detail string
	Options                 []string
}
type Child struct{ ID, Task, Status, Report string }
type State struct {
	Project, Kind, Session, Turn, Status, Model, Effort string
	Busy, Fast, Reset, AppendStream                     bool
	Prompt                                              *Prompt
	Rows                                                []Row
	Children                                            []Child
	Tasks                                               []string
	Stream                                              string
	Cursor                                              int64
}

func clean(s string) string {
	const limit = 16 << 10
	s = security.SanitizeTerminal(security.Redact(s))
	if len(s) > limit {
		i := limit
		for !utf8.RuneStart(s[i]) {
			i--
		}
		s = s[:i] + "\n… truncated"
	}
	return s
}
func (h *Host) notify() {
	close(h.changed)
	h.changed = make(chan struct{})
}
func (h *Host) snapshot(cursor int64) (State, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.state
	s.Cursor = h.next
	s.Reset = cursor == 0 || cursor < h.next-int64(len(s.Rows))
	if !s.Reset {
		s.Rows = s.Rows[len(s.Rows)-int(h.next-cursor):]
	}
	s.Rows = slices.Clone(s.Rows)
	s.Children = slices.Clone(s.Children)
	s.Stream = clean(h.stream.String())
	return s, h.changed
}
func (h *Host) add(role, text string) {
	if text == "" {
		return
	}
	h.next++
	rows := append(h.state.Rows, Row{role, clean(text)})
	h.state.Rows = rows[max(0, len(rows)-80):]
}

// Reset invalidates commands and cursors from the previously visible chat.
func (h *Host) Reset(id string, rows []Row) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state = State{Project: h.state.Project, Kind: h.state.Kind, Session: id, Turn: secret(), Status: "Ready"}
	h.next++
	h.stream.Reset()
	for _, r := range rows[max(0, len(rows)-80):] {
		h.add(r.Role, r.Text)
	}
	h.notify()
}

func (h *Host) Model(name, effort string, fast bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state.Model == name && h.state.Effort == effort && h.state.Fast == fast {
		return
	}
	h.state.Model, h.state.Effort, h.state.Fast = clean(name), clean(effort), fast
	h.notify()
}
func (h *Host) Begin() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state.Turn = secret()
	h.state.Busy = true
	h.state.Status = "Working"
	h.state.Children = nil
	h.state.Tasks = nil
	h.stream.Reset()
	h.notify()
}
func (h *Host) End(status string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state.Turn = secret()
	h.state.Status = status
	h.state.Busy = false
	h.state.Prompt = nil
	h.stream.Reset()
	h.notify()
}

func (h *Host) Post(kind, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch kind {
	case "status":
		h.state.Status = clean(text)
	case "delta":
		if h.stream.Len() < 16<<10 {
			h.stream.WriteString(text)
		}
	case "discard":
		h.stream.Reset()
	case "assistant":
		h.stream.Reset()
		h.add(kind, text)
	default:
		h.add(kind, text)
	}
	h.notify()
}

func (h *Host) SetTasks(list *types.TaskList) {
	var tasks []string
	if list != nil {
		for _, item := range list.Items[:min(40, len(list.Items))] {
			tasks = append(tasks, string(item.Status)+" · "+item.Title)
		}
	}
	h.TaskLines(tasks)
}
func (h *Host) TaskLines(lines []string) {
	tasks := make([]string, 0, min(len(lines), 40))
	for _, l := range lines[:cap(tasks)] {
		tasks = append(tasks, clean(l))
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state.Tasks = tasks
	h.notify()
}

func (h *Host) Child(p agent.SubagentProgress) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := Child{p.ID, clean(p.Task), clean(p.State), clean(p.Report)}
	for i, old := range h.state.Children {
		if old.ID == c.ID {
			h.state.Children[i] = c
			h.notify()
			return
		}
	}
	h.state.Children = append(h.state.Children, c)
	h.notify()
}

func (h *Host) Ask(kind, title, detail string, options []string) {
	p := &Prompt{ID: secret(), Kind: kind, Title: clean(title), Detail: clean(detail)}
	for _, opt := range options {
		p.Options = append(p.Options, clean(opt))
	}
	// Truncation or redaction may hide part of the requested operation.
	if strings.HasSuffix(p.Title, "… truncated") || strings.HasSuffix(p.Detail, "… truncated") || kind == "approval" && (p.Title != title || p.Detail != detail) {
		p.Kind = "local"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state.Prompt = p
	h.notify()
}
func (h *Host) Dismiss() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state.Prompt = nil
	h.notify()
}

type Action struct {
	Op, Session, Turn, Prompt, Value string
}
type Request struct {
	Action
	ctx   context.Context
	reply chan error
}

func (r *Request) Finish(err error) { r.reply <- err }

var ErrStale = errors.New("the chat or pending request changed. Refresh and try again")
var ErrBusy = errors.New("finish the current turn or dismiss the open dialog first")

// Check runs on the same event loop that consumes local input. The first
// answer dismisses the prompt before the next remote event can run.
func (h *Host) Check(r *Request) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.state
	if r.ctx.Err() != nil || h.ctx.Err() != nil || s.Session == "" || r.Session != s.Session || r.Turn != s.Turn {
		return ErrStale
	}
	switch r.Op {
	case "approve", "deny", "answer":
		p := s.Prompt
		if p == nil || p.ID != r.Prompt || p.Kind == "local" || r.Op == "approve" && p.Kind == "question" || r.Op == "answer" && (p.Kind != "question" || strings.TrimSpace(r.Value) == "" || len(r.Value) > 2000) {
			return ErrStale
		}
	case "stop":
		if !s.Busy {
			return ErrStale
		}
	case "send", "interrupt":
		if strings.TrimSpace(r.Value) == "" || strings.HasPrefix(strings.TrimSpace(r.Value), "/") || len(r.Value) > 16000 {
			return errors.New("send a plain text prompt of up to 16000 bytes")
		}
		if s.Prompt != nil && r.Op != "interrupt" {
			return ErrBusy
		}
	case "open", "new", "model", "effort", "fast":
		if s.Busy || s.Prompt != nil {
			return ErrBusy
		}
	default:
		return errors.New("unsupported action")
	}
	return nil
}
