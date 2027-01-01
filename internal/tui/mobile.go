package tui

import (
	"context"
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/app"
	"github.com/rushikeshg25/cool-code/internal/mobile"
	"github.com/rushikeshg25/cool-code/internal/session"
)

type sharedReporter struct {
	*bridge
	host *mobile.Host
}

func (r sharedReporter) SubagentProgress(p agent.SubagentProgress) { r.host.Child(p) }
func (r sharedReporter) SubagentResult(_ int, task, _ string, failed bool) {
	r.Tool("spawn_agent", task, failed)
}

func (m *model) syncPhone() {
	if m.phoneID != m.sessionID {
		var rows []mobile.Row
		for _, e := range m.history[max(0, len(m.history)-80):] {
			switch e.kind {
			case entryUser:
				rows = append(rows, mobile.Row{Role: "user", Text: e.raw})
			case entryAssistant:
				rows = append(rows, mobile.Row{Role: "assistant", Text: e.raw})
			}
		}
		m.phone.Reset(m.sessionID, rows)
		m.phoneID = m.sessionID
	}
	if !m.processing {
		m.phone.Configure(m.proc.LLMConfig(), m.proc.Rule)
	}
}

func (m *model) relay(msg tea.Msg) {
	h := m.phone
	switch v := msg.(type) {
	case queueDeliveredMsg:
		h.Post("user", strings.Join(v, "\n"))
	case statusMsg:
		h.Post("status", string(v))
	case deltaMsg:
		h.Post("delta", string(v))
	case discardStreamMsg:
		h.Post("discard", "")
	case assistantMsg:
		h.Post("assistant", string(v))
	case toolStartMsg:
		h.Post("status", v.label)
	case toolMsg:
		role := "tool"
		if v.failed {
			role = "error"
		}
		h.Post(role, v.name+" · "+v.display)
	case tasksMsg:
		h.SetTasks(v.list)
	case questionReqMsg:
		if v.ctx.Err() == nil {
			h.Ask("question", v.question.Prompt, "", v.question.Options)
		}
	case confirmReqMsg:
		if !m.cancelling && len(m.sendNowMessages) == 0 {
			h.Ask("approval", v.message, v.preview, nil)
		}
	case doneMsg:
		status := "Done"
		if errors.Is(v.err, context.Canceled) {
			status = "Stopped"
		} else if v.err != nil {
			status = "Failed"
			h.Post("error", v.err.Error())
		}
		h.End(status)
	}
}

// Remote actions enter the same serialized loop as keyboard events. Never
// type into a local draft, approve future tests or dispatch a slash command.
func (m *model) fromPhone(r *mobile.Request) (tea.Model, tea.Cmd) {
	err := m.phone.Check(r)
	defer func() { r.Finish(err) }()
	if err != nil {
		return m, nil
	}
	switch r.Op {
	case "approve", "deny", "answer":
		switch {
		case m.confirmResp != nil:
			m.respondConfirm(r.Op == "approve")
		case m.question != nil:
			if r.Op == "deny" {
				m.answerQuestion("", errors.New("question dismissed"))
			} else {
				m.answerQuestion(r.Value, nil)
			}
		default:
			err = mobile.ErrStale
		}
	case "stop":
		m.interruptTurn()
		m.respondConfirm(false)
		m.answerQuestion("", context.Canceled)
	case "send", "interrupt":
		if !m.proc.Connected() {
			err = errors.New("connect a provider on the laptop first")
			break
		}
		if m.processing {
			if r.Op == "interrupt" {
				m.sendNowMessages = append(m.sendNowMessages, r.Value)
				m.interruptTurn()
				m.respondConfirm(false)
				m.answerQuestion("", context.Canceled)
			} else {
				m.proc.EnqueueMessage(r.Value)
				m.appendSystem("Follow-up queued from phone.")
			}
			break
		}
		if m.hasOverlay() {
			err = mobile.ErrBusy
			break
		}
		return m.runQuery(r.Value)
	default:
		if m.processing || m.hasOverlay() || m.ti.Value() != "" || len(m.selections) > 0 {
			err = mobile.ErrBusy
			break
		}
		switch r.Op {
		case "open":
			if r.Value != m.sessionID {
				m.resumeSession(r.Value)
				if m.sessionID != r.Value {
					err = errors.New("could not resume that chat")
				}
			}
		case "new":
			if err = m.saveSession(m.sessionID); err != nil {
				break
			}
			if err = app.Restore(m.proc, &session.Data{}); err != nil {
				break
			}
			m.sessionID = session.NewID()
			m.history = nil
			m.tasks = nil
			m.streamIdx = -1
			m.invalidatePrefix()
			m.syncViewport()
		case "model", "effort", "fast":
			cfg, e := m.phone.Selection(r.Action, m.proc.LLMConfig())
			if e != nil {
				err = e
				break
			}
			err = m.proc.ConfigureLLM(cfg)
		}
	}
	return m, nil
}
