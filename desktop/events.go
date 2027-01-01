package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rushikeshg25/cool-code/internal/mobile"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/session"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

type entry struct {
	savedIndex                       int
	rendered                         *replyMarkdown
	role, body                       string
	toolLabel                        string
	toolSlot                         int // One-based batch index until the ordered result arrives.
	running, toolsOpen, activityOpen bool
	child                            *agentRun
	fork                             *agent.ForkPoint
	failed, unanswered               bool
}
type event struct {
	phone            *mobile.Request
	paths            []string
	budget           *budgetView
	selection        tools.LineSelection
	matches          []projectMatch
	lineOffset       int
	search           *messageSearch
	hit              *session.MessageHit
	speech           *speechResult
	toolSlot         int
	toolLabel        string
	kind, name, text string
	failed           bool
	prompt           *prompt
	messages         []entry
	fork             *agent.ForkPoint
	more             bool
	catalog          *llm.ModelCatalog
	state            *info
	preview          *tools.BrowserPreview
	child            agent.SubagentProgress
	children         []agent.SubagentProgress
}
type prompt struct {
	title, detail  string
	test, question bool
	choices        []string
	reply          chan decision
	ctx            context.Context
}
type decision struct {
	allow, remember bool
	answer          string
}

type bridge struct {
	ctx      context.Context
	emit     func(event)
	prompts  sync.Mutex
	manualID string
	proc     *agent.Processor
}

var _ agent.Reporter = (*bridge)(nil)

func clean(s string) string               { return security.SanitizeTerminal(security.Redact(s)) }
func (b *bridge) line(kind, text string)  { b.emit(event{kind: kind, text: clean(text)}) }
func (b *bridge) user(s string)           { b.line("You", s) }
func (b *bridge) note(s string)           { b.line("Workspace", s) }
func (b *bridge) Status(s string)         { b.line("status", s) }
func (b *bridge) AssistantDelta(s string) { b.line("delta", s) }
func (b *bridge) Assistant(s string) {
	var point *agent.ForkPoint
	if b.proc != nil {
		point = b.proc.ReplyPoint()
	}
	b.emit(event{kind: "Cool-Code", text: clean(s), fork: point})
}
func (b *bridge) AssistantDiscard()  { b.line("discard", "") }
func (b *bridge) Compacted(s string) { b.note(s) }
func (b *bridge) Tool(name, s string, failed bool) {
	b.emit(event{kind: "tool", name: clean(name), text: clean(s), failed: failed})
}
func (b *bridge) BrowserUpdated(p *agent.Processor) {
	if !p.BrowserActive() {
		b.emit(event{kind: "browser"})
		return
	}
	_ = b.refreshBrowser(p)
}
func (b *bridge) refreshBrowser(p *agent.Processor) error {
	preview, err := p.BrowserPreview(b.ctx)
	if err != nil {
		b.emit(event{kind: "browser", text: clean(err.Error())})
		return err
	}
	b.emit(event{kind: "browser", preview: &preview})
	return nil
}
func (b *bridge) SubagentProgress(u agent.SubagentProgress) {
	if u.Index == -1 {
		if b.manualID == "" {
			b.manualID = session.NewID()
		}
		u.ID = b.manualID
	}
	u.Task, u.State, u.Report = clean(u.Task), clean(u.State), clean(u.Report)
	b.emit(event{kind: "child", child: u})
}
func (b *bridge) SubagentResult(index int, task, report string, failed bool) {
	if task == "" {
		task = "Invalid subagent task"
	}
	b.emit(event{kind: "childResult", child: agent.SubagentProgress{Index: index}, text: clean(task + "\n" + report), failed: failed})
}
func (b *bridge) ToolStarted(i, _ int, label string) {
	b.emit(event{kind: "tool-start", toolSlot: i + 1, toolLabel: clean(label)})
}
func (b *bridge) ToolFinished(i int, failed bool) {
	b.emit(event{kind: "tool-finish", toolSlot: i + 1, failed: failed})
}
func (b *bridge) ToolResult(i int, name, display, output string, failed bool) {
	if output == "" {
		output = display
	}
	b.emit(event{kind: "tool", toolSlot: i + 1, name: clean(name), text: toolBody(name, output), toolLabel: short(clean(display), 160), failed: failed})
}
func (b *bridge) ToolBlocked(s string) { b.Tool("Blocked", s, true) }

// The desktop gets structured progress instead of the CLI’s formatted lines.
func (b *bridge) Subagents([]string) {}
func (b *bridge) Tasks(list *types.TaskList) {
	var rows []string
	if list != nil {
		rows = append(rows, list.Goal)
		for _, t := range list.Items {
			rows = append(rows, string(t.Status)+"   "+t.Title+"  "+t.Detail)
		}
	}
	b.line("tasks", strings.Join(rows, "\n"))
}
func (w *workspace) history(b *bridge, older bool) {
	p := w.active.proc
	if !older {
		w.cursor = nil
	}
	messages, summary, next, reset := p.TranscriptPage(w.cursor, 75, 1<<20)
	w.cursor = next
	rows := make([]entry, 0, len(messages))
	if summary != "" {
		rows = append(rows, entry{role: "Summary", body: security.SanitizeTerminal(summary)})
	}
	var children []agent.SubagentProgress
	tasks := map[string]string{}
	labels := map[string]string{}
	for _, m := range messages {
		var role string
		switch m.Role {
		case llm.RoleUser:
			if question, ok := strings.CutPrefix(m.Text, "[SYSTEM: USER INTERRUPTED WITH NEW MESSAGE]\n"); ok {
				m.Text = question
			} else if question, ok := strings.CutPrefix(m.Text, agent.ImagePromptPrefix); ok {
				m.Text = "[Image] " + question
			} else if strings.HasPrefix(m.Text, "[SYSTEM:") {
				continue
			}
			role = "You"
		case llm.RoleAssistant:
			for _, call := range m.ToolCalls {
				labels[call.ID] = agent.ToolActivityLabel(w.root, call)
				if call.Name == "spawn_agent" {
					var args struct{ Task string }
					if json.Unmarshal(call.Arguments, &args) == nil {
						tasks[call.ID] = clean(args.Task)
					}
				}
			}
			role = "Cool-Code"
		case llm.RoleTool:
			role = "Tool · " + clean(m.ToolName)
		default:
			continue
		}
		if m.Text != "" {
			body := m.Text
			if m.Role == llm.RoleTool && m.ToolName == "spawn_agent" {
				task := tasks[m.ToolCallID]
				if task == "" {
					task = "Saved investigation"
				} // The call may be on the preceding history page.
				// Denied or malformed calls never started a child.
				if !m.Failed || strings.HasPrefix(body, "[subagent ") {
					state := "completed"
					if m.Failed {
						state = "failed"
						if strings.HasPrefix(body, "[subagent cancelled]") {
							state = "cancelled"
						}
					}
					children = append(children, agent.SubagentProgress{Index: len(rows), ID: m.ToolCallID, Task: task, State: state, Report: clean(body)})
				}
				body = task + "\n" + body
			}
			row := entry{savedIndex: m.Index + 1, role: role, failed: m.Failed, fork: m.Fork}
			if m.Role == llm.RoleTool {
				row.toolLabel = labels[m.ToolCallID]
				row.body = toolBody(m.ToolName, body)
			} else {
				row.body = security.SanitizeTerminal(body)
			}
			rows = append(rows, row)
		}
	}
	kind := "older"
	if reset {
		kind = "history"
		// Transport errors aren't saved in model history. Keep an unanswered
		// prompt visible without inventing a reply or changing row indexes.
		if last := len(rows) - 1; last >= 0 && rows[last].role == "You" {
			rows[last].unanswered = true
		}
		children = append(children, w.active.reports...)
	}
	b.emit(event{kind: kind, name: w.active.id, messages: rows, more: next != nil, children: children})
	if reset {
		b.Tasks(p.TaskList())
	}
}

// Live and resumed tools get the same text for inspection, search and copy.
func toolBody(name, body string) string {
	if name == "shell_command" || name == "run_tests" {
		return clean(commandResult(body))
	}
	return security.SanitizeTerminal(body)
}

// Lead with the command and exit status instead of rendering a JSON object.
func commandResult(text string) string {
	var result struct {
		Command, Stdout, Stderr string
		ExitCode                *int `json:"exit_code"`
		Truncated               bool `json:"output_truncated"`
		TimedOut                bool `json:"timed_out"`
		Cancelled               bool
	}
	if json.Unmarshal([]byte(text), &result) != nil || result.Command == "" || result.ExitCode == nil {
		return text
	}
	status := fmt.Sprintf("exit %d", *result.ExitCode)
	if result.Cancelled {
		status = "stopped"
	} else if result.TimedOut {
		status = "timed out"
	}
	if result.Truncated {
		status += ", output truncated"
	}
	return strings.TrimSpace(result.Command + "  ·  " + status + "\n" + result.Stdout + "\n" + result.Stderr)
}

// Each request owns one buffered reply. A late click can never approve the
// next call. Cancellation works even when the window has already closed.
func (b *bridge) ask(ctx context.Context, p *prompt) decision {
	b.prompts.Lock()
	defer b.prompts.Unlock()
	if ctx.Err() != nil || b.ctx.Err() != nil {
		return decision{}
	}
	p.reply = make(chan decision, 1)
	p.ctx = ctx
	b.emit(event{kind: "prompt", prompt: p})
	select {
	case <-ctx.Done():
		return decision{}
	case <-b.ctx.Done():
		return decision{}
	case d := <-p.reply:
		if ctx.Err() != nil || b.ctx.Err() != nil {
			return decision{}
		}
		return d
	}
}
func (b *bridge) bind(p *agent.Processor) {
	b.proc = p
	confirm := func(message, preview string) bool {
		return b.ask(b.ctx, &prompt{title: clean(message), detail: clean(preview)}).allow
	}
	p.SetConfirmHandlers(func(s string) bool { return confirm(s, "") }, confirm)
	p.SetTestConfirmHandler(func(s string) (bool, bool) {
		d := b.ask(b.ctx, &prompt{title: clean(s), test: true})
		return d.allow, d.allow && d.remember
	})
	p.SetQuestionHandler(func(ctx context.Context, q tools.Question) (string, error) {
		d := b.ask(ctx, &prompt{title: clean(q.Prompt), question: true, choices: sanitizedChoices(q.Options)})
		if !d.allow {
			return "", errors.New("question dismissed")
		}
		return d.answer, nil
	})
}

type job struct {
	ctx context.Context
	req request
}

func runWorker(ctx context.Context, root string, jobs <-chan job, emit func(event)) {
	w := workspace{root: root}
	defer w.close()
	go readBranch(ctx, root, emit)
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-jobs:
			b := &bridge{ctx: j.ctx, emit: emit}
			err := w.run(j.ctx, j.req, b)
			if j.req.action == "project" && err == nil {
				go readBranch(ctx, w.root, emit)
			}
			if err != nil {
				message := clean(err.Error())
				if errors.Is(err, context.Canceled) {
					message = "Turn stopped. Check the working tree for any changes already made."
				}
				emit(event{kind: "Error", text: message, failed: true})
			}
			state := w.info()
			emit(event{kind: "done", state: &state, failed: err != nil || j.ctx.Err() != nil})
		}
	}
}

// Keep slow Git probes off the worker and tag results with their project.
func readBranch(ctx context.Context, root string, emit func(event)) {
	ctx, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	out, err := exec.CommandContext(ctx, "git", "-C", root, "symbolic-ref", "--quiet", "--short", "HEAD").Output()
	if err == nil {
		emit(event{kind: "branch", name: root, text: short(security.SanitizeLine(clean(strings.TrimSpace(string(out)))), 28)})
	}
}

func sanitizedChoices(options []string) []string {
	result := make([]string, len(options))
	for i, v := range options {
		result[i] = clean(v)
	}
	return result
}
