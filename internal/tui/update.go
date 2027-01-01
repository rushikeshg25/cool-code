package tui

import (
	"context"
	"errors"
	"fmt"
	"github.com/rushikeshg25/cool-code/internal/mobile"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/app"
	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/creds"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/session"
)

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.phone != nil {
		if r, ok := msg.(*mobile.Request); ok {
			defer m.syncPhone()
			return m.fromPhone(r)
		}
		m.relay(msg)
		switch msg.(type) {
		case tea.KeyMsg, doneMsg, catalogMsg, compactDone:
			defer m.syncPhone()
		}
	}
	msg = enhancedKey(msg)
	switch msg := msg.(type) {
	case queueDeliveredMsg:
		m.markQueuedSent(msg)
		return m, nil
	case asideMsg:
		return m.receiveAside(msg)
	case questionReqMsg:
		return m.receiveQuestion(msg)
	case messageResults:
		return m.receiveMessages(msg)
	case catalogMsg:
		return m.receiveCatalog(msg)
	case effortTickMsg:
		if m.picker != nil && m.picker.kind == "effort" && msg.generation == m.pickerGeneration {
			m.picker.frame++
			return m, effortTick(m.pickerGeneration)
		}
		return m, nil

	case tea.WindowSizeMsg:
		widthChanged := m.width != msg.Width
		m.width = msg.Width
		m.height = msg.Height
		m.ti.SetWidth(maxInt(10, msg.Width-6))
		m.keyInput.Width = maxInt(10, msg.Width-6)
		// The real geometry is settled in View, which measures the footer once.
		// This only needs a viewport that exists and is roughly the right size.
		l := computeLayout(msg.Width, msg.Height, 0, m.hasOverlay() && m.confirmMsg == "", m.hasSidebarContent())
		m.layout = l
		if !m.ready {
			m.vp = newViewport(l.transcriptWidth, l.transcriptHeight)
			m.ready = true
		} else {
			m.vp.Width = l.transcriptWidth
			m.vp.Height = l.transcriptHeight
		}
		if widthChanged {
			if m.edit != nil {
				m.edit.wrap(m.width)
			}
			m.rerenderHistory()
		}
		m.syncViewport()
		return m, nil

	case compactDone:
		if m.cancelTurn != nil {
			m.cancelTurn()
		}
		m.appendSystem(string(msg))
		return m.handleDone(doneMsg{})
	case compactedMsg:
		m.appendSystem(msg.summary)
		m.persist()
		return m, nil

	case discardStreamMsg:
		m.discardStream()
		return m, nil

	case statusMsg:
		m.status = string(msg)
		return m, nil

	case deltaMsg:
		m.appendDelta(string(msg))
		return m, nil

	case assistantMsg:
		m.status = ""
		m.finishStream(string(msg))
		return m, nil

	case toolStartMsg:
		m.tools.total = msg.total
		m.tools.running = append(m.tools.running, msg)
		return m, nil

	case toolFinishMsg:
		m.tools.finish(msg)
		return m, nil

	case toolMsg:
		m.tools = toolProgress{}
		m.toolResult(msg.name, msg.display, msg.failed)
		return m, nil

	case tasksMsg:
		m.tasks = msg.list
		return m, nil

	case subagentsMsg:
		m.subagents = msg.lines
		return m, nil

	case confirmReqMsg:
		if len(m.sendNowMessages) > 0 || m.cancelling {
			msg.resp <- false
			return m, nil
		}
		m.status = ""
		m.confirmMsg = msg.message
		m.rememberTest = msg.remember
		m.confirmResp = msg.resp
		m.confirmOff = 0
		if msg.preview != "" {
			m.edit = newEditReview(msg.preview, m.width)
		}
		return m, nil

	case doneMsg:
		return m.handleDone(msg)

	case spinner.TickMsg:
		if m.processing {
			var cmd tea.Cmd
			m.sp, cmd = m.sp.Update(msg)
			return m, cmd
		}
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	// Forward everything else (mouse, etc.) to the viewport for scrolling.
	if m.ready {
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(msg)
		if mouse, ok := msg.(tea.MouseMsg); ok && (mouse.Button == tea.MouseButtonWheelUp || mouse.Button == tea.MouseButtonWheelDown) {
			m.followOutput = m.vp.AtBottom()
		}
		return m, cmd
	}
	return m, nil
}

func (m *model) handleDone(msg doneMsg) (tea.Model, tea.Cmd) {
	m.answerQuestion("", context.Canceled)
	m.processing = false
	m.cancelling = false
	m.status = ""
	m.turnStart = time.Time{}
	m.tools = toolProgress{}
	m.ti.Placeholder = "Describe a task or ask a question…"
	m.cancelTurn = nil
	m.subagents = nil
	m.streamIdx = -1
	if failed, ok := msg.err.(rejectedSelection); ok {
		m.restoreAttached(failed.turn)
	}
	if m.pendingAttachment != nil && msg.err != nil {
		m.restoreAttached(*m.pendingAttachment)
		m.pendingAttachment = nil
	}
	if len(m.sendNowMessages) > 0 {
		messages := append(m.sendNowMessages, m.proc.TakeQueuedMessages()...)
		m.sendNowMessages = nil
		m.markQueuedSent(messages)
		return m.runQuery(strings.Join(messages, "\n"))
	}
	if msg.err == nil {
		if messages := m.proc.TakeQueuedMessages(); len(messages) > 0 {
			m.markQueuedSent(messages)
			return m.runQuery(strings.Join(messages, "\n"))
		}
	}
	if errors.Is(msg.err, context.Canceled) {
		m.appendSystem("Cancelled.")
		m.persist()
		return m, nil
	}
	if msg.err != nil {
		m.appendError(msg.err.Error())
		return m, nil
	}
	m.tasks = m.proc.TaskList()
	m.persist()
	if m.pendingAttachment != nil {
		t := *m.pendingAttachment
		m.pendingAttachment = nil
		return m.runAttached(t)
	}
	if m.copy && msg.final != "" {
		if err := clipboard.WriteAll(msg.final); err != nil {
			m.appendSystem("Copy failed: " + err.Error())
		} else {
			m.appendSystem("Copied to clipboard.")
		}
	}
	return m, nil
}

func (m *model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Ctrl+Space is NUL in legacy terminals; keep word deletion consistent
	// in the composer, side questions, and custom answer fields.
	if msg.Type == tea.KeyCtrlAt && !msg.Alt {
		msg.Type = tea.KeyCtrlW
	}
	// Some terminals answer foreground/background color capability probes with
	// OSC 10/11 sequences. They are terminal metadata, never user input.
	if isTerminalColorReply(msg) {
		return m, nil
	}
	if msg.String() == "alt+s" {
		return m.sendQueuedNow()
	}
	// Confirmation overlay takes priority.
	if m.confirmMsg != "" {
		if msg.Paste {
			return m, nil
		}
		switch strings.ToLower(msg.String()) {
		case "s":
			if m.rememberTest != nil {
				*m.rememberTest = true
				m.respondConfirm(true)
				m.appendSystem("Approved this test command for this session. /permissions clear-tests to revoke.")
			}
		case "y":
			m.respondConfirm(true)
		case "enter":
			if msg.Type == tea.KeyEnter {
				m.respondConfirm(true)
			}
		case "n", "esc":
			if m.edit != nil {
				m.appendSystem("Declined · edit skipped")
			} else {
				m.appendSystem("Declined · action skipped")
			}
			m.respondConfirm(false)
		case "ctrl+c":
			m.interruptTurn()
			m.respondConfirm(false)
		case "tab", "shift+tab":
			if m.edit != nil && len(m.edit.files) > 1 {
				step := 1
				if msg.Type == tea.KeyShiftTab {
					step = -1
				}
				n := len(m.edit.files)
				m.edit.file = (m.edit.file + n + step) % n
				m.edit.wrap(m.width)
				m.confirmOff = 0
			}
		case "home":
			m.confirmOff = 0
		case "end":
			m.confirmOff = len(m.confirmLines())
		case "up":
			m.confirmOff = maxInt(0, m.confirmOff-1)
		case "down":
			m.confirmOff++
		case "pgup":
			m.confirmOff -= m.confirmLimit()
		case "pgdown":
			m.confirmOff += m.confirmLimit()
		}
		m.clampConfirmOffset()
		return m, nil
	}

	if m.question != nil {
		return m.handleQuestionKey(msg)
	}
	if m.aside != nil {
		return m.handleAsideKey(msg)
	}
	if m.picker != nil {
		return m.handlePickerKey(msg)
	}

	// /connect key entry, then provider menu.
	if m.connectFor >= 0 {
		return m.handleConnectKey(msg)
	}
	if m.connectMenu {
		return m.handleConnectMenu(msg)
	}

	switch msg.Type {
	case tea.KeyCtrlG:
		m.toggleSelection()
		return m, nil
	case tea.KeyCtrlC:
		if m.processing {
			m.interruptTurn()
			return m, nil
		}
		return m.quit()
	case tea.KeyEsc:
		if m.processing {
			m.interruptTurn()
		}
		return m, nil
	case tea.KeyTab:
		if m.showStart() && m.proc.Connected() {
			m.setInput(starterPrompt)
			m.ti.CursorEnd()
		} else if len(m.suggestions) > 0 {
			if m.suggestMode == suggestFile {
				m.applyFileSuggestion()
			} else {
				m.ti.SetValue(m.suggestions[m.suggestIdx%len(m.suggestions)].name + " ")
				m.ti.CursorEnd()
				m.suggestIdx = 0
				m.refreshSuggestions()
			}
		}
		return m, nil
	case tea.KeyUp:
		if len(m.suggestions) > 0 {
			m.suggestIdx = (m.suggestIdx - 1 + len(m.suggestions)) % len(m.suggestions)
			return m, nil
		}
		// Recall older input when the cursor is on the first line.
		if m.ti.Line() == 0 && m.histIdx > 0 {
			m.histIdx--
			m.setInput(m.inputHist[m.histIdx])
			return m, nil
		}
	case tea.KeyDown:
		if len(m.suggestions) > 0 {
			m.suggestIdx = (m.suggestIdx + 1) % len(m.suggestions)
			return m, nil
		}
		// Recall newer input when the cursor is on the last line.
		if m.ti.Line() == m.ti.LineCount()-1 && m.histIdx < len(m.inputHist) {
			m.histIdx++
			if m.histIdx == len(m.inputHist) {
				m.setInput("")
			} else {
				m.setInput(m.inputHist[m.histIdx])
			}
			return m, nil
		}
	case tea.KeyEnd:
		if msg.Alt {
			m.followOutput = true
			m.vp.GotoBottom()
			return m, nil
		}
	case tea.KeyPgUp, tea.KeyPgDown:
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(msg)
		m.followOutput = m.vp.AtBottom()
		return m, cmd
	case tea.KeyEnter:
		if !msg.Alt {
			// When the slash-command dropdown is open and no arguments have
			// been typed, Enter accepts the highlighted command and runs it.
			// Typed arguments (e.g. "/pin foo.go") are preserved as-is.
			if len(m.suggestions) > 0 {
				if m.suggestMode == suggestFile {
					m.applyFileSuggestion()
					return m, nil
				}
				if fields := strings.Fields(m.ti.Value()); len(fields) <= 1 {
					m.ti.SetValue(m.suggestions[m.suggestIdx%len(m.suggestions)].name)
				}
			}
			return m.submit()
		}
		// Alt+Enter falls through to the textarea's newline binding.
	}

	var cmd tea.Cmd
	m.ti, cmd = m.ti.Update(msg)
	m.fitInputHeight()
	m.refreshSuggestions()
	return m, cmd
}

func isTerminalColorReply(msg tea.KeyMsg) bool {
	raw := string(msg.Runes)
	return strings.Contains(raw, "]10;rgb:") || strings.Contains(raw, "]11;rgb:")
}

// setInput replaces the input contents (history recall).
func (m *model) setInput(value string) {
	m.ti.SetValue(value)
	m.fitInputHeight()
	m.refreshSuggestions()
}

// fitInputHeight grows the input with its content, up to 5 lines.
func (m *model) fitInputHeight() {
	h := m.ti.LineCount()
	if h > 5 {
		h = 5
	}
	if h < 1 {
		h = 1
	}
	m.ti.SetHeight(h)
}

func (m *model) handleConnectMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up":
		m.connectIdx = (m.connectIdx + len(connectOptions) - 1) % len(connectOptions)
	case "down":
		m.connectIdx = (m.connectIdx + 1) % len(connectOptions)
	case "esc":
		m.connectMenu = false
	case "1", "2", "3", "4", "5":
		m.connectIdx = int(msg.String()[0] - '1')
		return m.selectConnectOption()
	case "enter":
		return m.selectConnectOption()
	}
	return m, nil
}

// resumeSession reloads the selected file and checks its project again before
// restoring the conversation and any extra directory grants.
func (m *model) resumeSession(id string) (tea.Model, tea.Cmd) {
	data, err := session.Resolve(m.rootDir, id)
	if err != nil {
		m.appendError(err.Error())
		return m, nil
	}
	if m.phone != nil && len(data.ExtraDirs) > 0 {
		m.appendError("Stop mobile sharing before opening a multi-directory chat.")
		return m, nil
	}
	if data.ID == m.sessionID {
		return m, nil
	}
	if err := m.saveSession(m.sessionID); err != nil {
		m.appendError("Cannot switch chats: " + err.Error())
		return m, nil
	}
	if err := app.Restore(m.proc, data); err != nil {
		m.appendError(err.Error())
		return m, nil
	}
	for _, d := range data.ExtraDirs {
		_, _ = m.proc.AddDir(d) // dir may have been removed since; ignore
	}
	m.fileCache = nil
	m.selections = nil
	m.sessionID = data.ID
	m.tasks = m.proc.TaskList()
	m.history = nil
	m.invalidatePrefix()
	m.streamIdx = -1
	m.followOutput = true
	m.repopulateTranscript()
	short := data.ID
	if len(short) > 8 {
		short = short[:8]
	}
	m.appendSystem(fmt.Sprintf("Resumed session %s (%d messages).", short, data.MessageCount))
	m.syncViewport()
	return m, nil
}

func (m *model) selectConnectOption() (tea.Model, tea.Cmd) {
	opt := connectOptions[m.connectIdx]
	m.connectMenu = false
	if opt.provider == "" {
		m.appendSystem("Subscription sign-in isn't supported yet - pick an API key option.")
		return m, nil
	}
	m.connectFor = m.connectIdx
	m.keyInput.Placeholder = "paste API key"
	if opt.provider == "cliproxy" {
		m.keyInput.Placeholder = "paste existing CLI proxy client key"
	}
	m.keyInput.Reset()
	return m, m.keyInput.Focus()
}

func (m *model) handleConnectKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.connectFor = -1
		m.keyInput.Blur()
		m.keyInput.Reset()
		m.appendSystem("Connect cancelled.")
		return m, nil
	case tea.KeyEnter:
		opt := connectOptions[m.connectFor]
		key := strings.TrimSpace(m.keyInput.Value())
		m.connectFor = -1
		m.keyInput.Blur()
		m.keyInput.Reset()
		if key == "" {
			m.appendSystem("Connect cancelled (empty key).")
			return m, nil
		}
		if err := creds.SetAPIKey(opt.provider, key); err != nil {
			m.appendSystem("Failed to store key: " + err.Error())
			return m, nil
		}
		if err := config.SetGlobalLLM(config.LLM{Model: opt.model, Provider: opt.provider}); err != nil {
			m.appendSystem("Key stored, but saving global settings failed: " + err.Error())
		}
		cfg := config.Load(m.rootDir)
		if err := m.proc.ConfigureLLM(cfg.LLM); err != nil {
			m.appendSystem("Key stored, but provider setup failed: " + err.Error())
			return m, nil
		}
		if !m.showStart() {
			m.appendSystem("Connected " + opt.provider + " - model " + cfg.LLM.Model + ". Key stored in " + creds.Path() + ".")
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.keyInput, cmd = m.keyInput.Update(msg)
	return m, cmd
}

func (m *model) respondConfirm(v bool) {
	if m.confirmResp != nil {
		if m.phone != nil {
			m.phone.Dismiss()
		}
		m.confirmResp <- v
		m.confirmResp = nil
	}
	m.confirmMsg = ""
	m.rememberTest = nil
	m.edit = nil
}

func (m *model) refreshSuggestions() {
	if m.processing || m.ti.LineCount() > 1 {
		m.suggestions = nil
		m.suggestMode = suggestNone
		return
	}
	val := m.ti.Value()
	switch {
	case strings.HasPrefix(val, "/"):
		m.suggestMode = suggestCommand
		m.suggestions = matchCommands(val)
	case hasAtToken(val):
		token, _, _ := atToken(val)
		m.suggestMode = suggestFile
		m.suggestions = matchFiles(m.projectFiles(), token)
	default:
		m.suggestMode = suggestNone
		m.suggestions = nil
	}
	if m.suggestIdx >= len(m.suggestions) {
		m.suggestIdx = 0
	}
}

// hasAtToken reports whether the input ends in a completable "@" mention.
func hasAtToken(val string) bool {
	_, _, ok := atToken(val)
	return ok
}

// applyFileSuggestion replaces the trailing "@token" with the highlighted path.
func (m *model) applyFileSuggestion() {
	val := m.ti.Value()
	_, at, ok := atToken(val)
	if !ok || len(m.suggestions) == 0 {
		return
	}
	sel := m.suggestions[m.suggestIdx%len(m.suggestions)].name
	m.ti.SetValue(val[:at] + sel + " ")
	m.ti.CursorEnd()
	m.suggestIdx = 0
	m.refreshSuggestions()
}

func (m *model) submit() (tea.Model, tea.Cmd) {
	value := strings.TrimSpace(m.ti.Value())
	// Keep the draft in the composer through setup. Connecting must never
	// submit it to a newly chosen provider without a second Enter.
	if !m.processing && !m.proc.Connected() && !strings.HasPrefix(value, "/") {
		return m.dispatchCommand("/connect")
	}
	if m.pendingAttachment != nil && len(m.selections) > 0 && !strings.HasPrefix(value, "/") {
		m.appendError("Wait for the attached follow-up to finish before queuing another.")
		return m, nil
	}
	m.ti.Reset()
	m.ti.SetHeight(1)
	m.suggestions = nil
	m.suggestIdx = 0
	if value == "" {
		return m, nil
	}
	if strings.HasPrefix(value, "/") && localCommand(value) != "/image" {
		m.proc.TraceInput("command", value)
	}
	if IsRetiredModeCommand(value) {
		m.appendError("Mode commands were removed. Describe the task directly or check /permissions.")
		return m, nil
	}
	m.inputHist = append(m.inputHist, value)
	m.histIdx = len(m.inputHist)
	if len(m.selections) > 0 && !strings.HasPrefix(value, "/") {
		t := attachedTurn{text: value, lines: m.selections}
		m.selections = nil
		if m.processing {
			m.pendingAttachment = &t
			m.appendSystem("Queued with selected lines · " + security.Redact(value))
			return m, nil
		}
		return m.runAttached(t)
	}
	if m.processing {
		// Never send a local setting (or its arguments) as a prompt.
		switch name := localCommand(value); name {
		case "/help", "/permissions", "/fork", "/btw", "/yolo", "/tasks", "/send", "/sessions", "/usage", "/attach":
			return m.dispatchCommand(value)
		case "":
			// Queue ordinary follow-ups.
		default:
			m.appendError("Use " + name + " after this turn finishes, or press Esc to cancel it.")
			return m, nil
		}
		m.proc.EnqueueMessage(value)
		m.appendSystem("(queued) " + security.Redact(value))
		return m, nil
	}
	if strings.HasPrefix(value, "/") {
		return m.dispatchCommand(value)
	}
	if queued := m.proc.TakeQueuedMessages(); len(queued) > 0 {
		m.markQueuedSent(queued)
		value = strings.Join(append(queued, value), "\n")
	}
	return m.runQuery(value)
}

func (m *model) runQuery(text string) (tea.Model, tea.Cmd) {
	proc, br := m.proc, m.bridge
	var rep agent.Reporter = br
	if m.phone != nil {
		rep = sharedReporter{br, m.phone}
	}
	return m.runTurn(text, func(ctx context.Context) (string, error) { return proc.ProcessQuery(ctx, text, rep) })
}

func (m *model) runTurn(text string, execute func(context.Context) (string, error)) (tea.Model, tea.Cmd) {
	m.followOutput = true
	m.processing = true
	m.turnStart = time.Now()
	m.ti.Placeholder = "Queue a follow-up…"
	if m.phone != nil {
		m.phone.Begin()
		m.phone.Post("user", text)
	}
	m.appendUser(text)
	m.status = "Thinking…"
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelTurn = cancel
	run := func() tea.Msg {
		final, err := execute(ctx)
		return doneMsg{final: final, err: err}
	}
	return m, tea.Batch(run, m.sp.Tick)
}

// interruptTurn cancels the in-flight turn; handleDone reports the outcome.
func (m *model) interruptTurn() {
	if m.cancelTurn != nil {
		m.cancelling = true
		m.status = "Cancelling…"
		m.cancelTurn()
	}
}

// quit persists the session before exiting so nothing is lost on Ctrl+C.
func (m *model) quit() (tea.Model, tea.Cmd) {
	m.closeAside()
	m.closePicker()
	m.persist()
	return m, tea.Quit
}
