package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func newViewport(width, height int) viewport.Model {
	return viewport.New(width, height)
}

func (m *model) View() string {
	if !m.ready {
		return "\n  Starting cool-code…\n"
	}
	// The footer is built once and measured, then the layout is derived from
	// it. Rendering must not mutate the model, so the confirmation overlay's
	// scroll offset is clamped before anything is drawn.
	m.clampConfirmOffset()
	footer := m.footer()
	l := computeLayout(m.width, m.height, lipgloss.Height(footer), m.hasOverlay() && m.confirmMsg == "", m.hasSidebarContent())
	columnChanged := l.transcriptWidth != m.layout.transcriptWidth
	m.layout = l

	m.vp.Height = l.transcriptHeight
	m.vp.Width = l.transcriptWidth
	// Tasks and approvals change the transcript width without resizing the terminal.
	if columnChanged {
		m.rerenderHistory()
		m.syncViewport()
	}
	if m.followOutput {
		m.vp.GotoBottom()
	}

	body := m.vp.View()
	if m.showStart() {
		body = m.renderStart(l)
	}
	if l.showSidebar {
		return m.joinSidebar(body, l) + "\n" + footer
	}

	sections := make([]string, 0, 2)
	if l.showHeader {
		sections = append(sections, m.renderHeader(l))
	}
	sections = append(sections, body)
	return strings.Join(sections, "\n") + "\n" + footer
}

// joinSidebar places the task and agent panel beside the transcript, with the
// rule running the full height including the header row. Drawing the header
// across both columns instead put the model and mode directly above the
// sidebar, where they read as its title.
func (m *model) joinSidebar(body string, l layout) string {
	left := strings.Split(body, "\n")
	right := strings.Split(m.renderSidebar(l), "\n")
	height := l.transcriptHeight
	if l.showHeader {
		// The header joins the columns as their first row.
		left = append([]string{m.renderHeader(l)}, left...)
		right = append([]string{sidebarTitle.Render(m.sidebarHeading())}, right...)
		height++
	}

	leftLines := padLines(left, height, l.transcriptWidth)
	rightLines := padLines(right, height, l.sidebarWidth)

	rule := sidebarRule.Render("│")
	out := make([]string, height)
	for i := range out {
		out[i] = leftLines[i] + " " + rule + " " + rightLines[i]
	}
	return strings.Join(out, "\n")
}

// sidebarHeading names the panel on the header row, so the two columns each
// have their own title.
func (m *model) sidebarHeading() string {
	if m.tasks != nil && len(m.tasks.Items) > 0 {
		done := 0
		for _, item := range m.tasks.Items {
			if item.Status == types.TaskDone {
				done++
			}
		}
		return fmt.Sprintf("Tasks  %d/%d", done, len(m.tasks.Items))
	}
	return "Agents"
}

// padLines trims or extends lines to exactly n entries, each padded to width so
// the two columns stay aligned.
func padLines(lines []string, n, width int) []string {
	out := make([]string, n)
	for i := range out {
		line := ""
		if i < len(lines) {
			line = ansi.Truncate(lines[i], maxInt(1, width), "…")
		}
		if pad := width - ansi.StringWidth(line); pad > 0 {
			line += strings.Repeat(" ", pad)
		}
		out[i] = line
	}
	return out
}

// renderHeader shows the application version and the current approval policy.
//
// Measured against the transcript column, which is the whole width when there
// is no sidebar, so the header never runs under the panel.
func (m *model) renderHeader(l layout) string {
	width := l.transcriptWidth
	left := headerName.Render("◆ cool-code") + headerStyle.Render(" v"+m.version)

	right := m.permissionBadge()
	gap := width - ansi.StringWidth(left) - ansi.StringWidth(right) - 2
	if gap < 2 {
		return ansi.Truncate(left, maxInt(1, width), "…")
	}
	return left + " " + headerRule.Render(strings.Repeat("─", gap)) + " " + right
}

// renderSidebar lists the task items and any running subagents. The old task
// panel was a single aggregated line; the individual items existed in the model
// but were never shown.
func (m *model) renderSidebar(l layout) string {
	var lines []string
	w := l.sidebarWidth

	hasTasks := m.tasks != nil && len(m.tasks.Items) > 0
	if hasTasks {
		for _, item := range m.tasks.Items {
			glyph, style := taskGlyph(item.Status)
			wrapped := strings.Split(ansi.Wrap(security.SanitizeLine(item.Title), maxInt(1, w-2), ""), "\n")
			for i, line := range wrapped {
				prefix := "  "
				if i == 0 {
					prefix = style.Render(glyph + " ")
				}
				lines = append(lines, prefix+sidebarTodo.Render(line))
			}
		}
	}

	if len(m.subagents) > 0 {
		// The header row already says "Agents" when there are no tasks, so
		// only label the section when it follows a task list.
		if hasTasks {
			lines = append(lines, "", sidebarTitle.Render("Agents"))
		}
		for _, sub := range m.subagents {
			lines = append(lines, ansi.Truncate(sidebarNow.Render("◆ ")+sidebarTodo.Render(security.SanitizeLine(sub)), maxInt(1, w), "…"))
		}
	}

	if hasTasks {
		limit := maxInt(1, l.transcriptHeight)
		if len(lines) >= limit {
			lines = lines[:limit-1]
		}
		lines = append(lines, ansi.Truncate(sidebarTitle.Render("/tasks: full details"), w, "…"))
	}
	return strings.Join(lines, "\n")
}

// footer is the bottom stack: activity, an optional task summary when there is
// no sidebar to hold it, session metadata, then the overlay or composer.
func (m *model) footer() string {
	l := computeLayout(m.width, m.height, 0, m.hasOverlay() && m.confirmMsg == "", m.hasSidebarContent())
	sections := make([]string, 0, 4)
	if !m.hasOverlay() && (m.processing || m.status != "") {
		sections = append(sections, m.renderActivity())
	}
	if !m.hasOverlay() && !l.showSidebar && m.tasks != nil && len(m.tasks.Items) > 0 {
		sections = append(sections, m.renderTasks())
	}
	sections = append(sections, m.renderStatusBar(l), m.renderInputRegion())
	return lipgloss.JoinVertical(lipgloss.Left, sections...)
}

func (m *model) hasOverlay() bool {
	return m.aside != nil || m.question != nil || m.picker != nil || m.confirmMsg != "" || m.connectFor >= 0 || m.connectMenu || m.planMenu
}

func (m *model) renderTasks() string {
	done := 0
	current := ""
	failed := false
	for _, item := range m.tasks.Items {
		switch item.Status {
		case types.TaskDone:
			done++
		case types.TaskInProgress:
			current = item.Title
		case types.TaskFailed:
			failed = true
			if current == "" {
				current = item.Title
			}
		}
	}
	glyph := "◇"
	if failed {
		glyph = "!"
	} else if done == len(m.tasks.Items) {
		glyph = "✓"
	}
	count := taskCount.Render(fmt.Sprintf("%d/%d", done, len(m.tasks.Items)))
	label := m.tasks.Goal
	if current != "" {
		label = current
	} else if done == len(m.tasks.Items) {
		label = "Complete · /tasks for details"
	}
	line := taskStyle.Render(glyph+" Plan ") + count + taskStyle.Render("  ·  "+security.SanitizeLine(label))
	return ansi.Truncate(line, maxInt(1, m.width), "…")
}

// renderStatusBar carries the session's state, next to the composer that acts
// on it: mode, model, effort, size and spend.
func (m *model) renderStatusBar(l layout) string {
	status := m.proc.GetStatus()
	project := filepath.Base(m.rootDir)
	if project == "." || project == string(filepath.Separator) || project == "" {
		project = m.rootDir
	}
	if n := len(m.proc.ExtraDirs()); n > 0 {
		project += fmt.Sprintf(" +%d", n)
	}

	sep := sepStyle.Render("  ·  ")
	// Ordered by what a narrow terminal should keep. Mode governs what the
	// agent may do, so it never sheds; the message count is the first to go.
	mode := m.mode.Workflow()
	parts := []string{modeStyle(mode).Render(string(mode))}
	if status.ReadOnly {
		parts = append(parts, subtleStyle.Render("Read only"))
	}
	if m.proc.YOLO() && m.mode == types.ModeAgent {
		parts = append(parts, confirmTitle.Render("YOLO"))
	}
	if count := m.proc.PendingMessageCount(); count > 0 {
		parts = append(parts, statusValue.Render(fmt.Sprintf("%d queued · Alt+S send", count)))
	}
	if m.width >= 40 {
		parts = append(parts, statusValue.Render(ansi.Truncate(security.SanitizeLine(status.Model), maxInt(12, m.width/4), "…")))
	}
	if status.Effort != "" {
		label := status.Effort
		if !m.supportsEffort() {
			label = "effort unsupported"
		} else if m.width >= 90 {
			label = effortMeter(status.Effort, 0) + " " + label + " effort"
		}
		parts = append(parts, statusBar.Render(label))
	}
	if m.width >= 110 {
		parts = append(parts, statusBar.Render(fmt.Sprintf("%d msgs", status.MessageCount)))
	}
	prefix := ""
	if status.Estimated {
		prefix = "~"
	}
	parts = append(parts, statusBar.Render(prefix+formatContext(status.TotalTokens, status.MaxTokens)))
	if status.CostKnown {
		parts = append(parts, statusValue.Render(formatCost(status.SessionCost)))
	}
	left := strings.Join(parts, sep)
	room := m.width - ansi.StringWidth(left) - 2
	if room >= 6 {
		project = ansi.Truncate(security.SanitizeLine(project), room, "…")
		return left + strings.Repeat(" ", m.width-ansi.StringWidth(left)-ansi.StringWidth(project)) + subtleStyle.Render(project)
	}
	return ansi.Truncate(left, maxInt(1, m.width), "…")
}

func (m *model) renderInputRegion() string {
	switch {
	case m.confirmMsg != "":
		return m.renderConfirmation()
	case m.question != nil:
		return m.renderQuestion()
	case m.aside != nil:
		return m.renderAside()
	case m.picker != nil:
		return m.renderPicker()
	case m.connectFor >= 0:
		return lipgloss.JoinVertical(lipgloss.Left,
			menuTitle.Render(truncate("Connect "+connectOptions[m.connectFor].provider, m.width)),
			keyFieldStyle.Width(maxInt(12, m.width-2)).Render(m.keyInput.View()),
			faintStyle.Render(truncate("Enter save  ·  Esc cancel  ·  ~/.coolcode/credentials-dev.json", m.width)),
		)
	case m.connectMenu:
		return m.renderConnectMenu()
	case m.planMenu:
		return m.renderPlanMenu()
	default:
		var sections []string
		if len(m.suggestions) > 0 {
			sections = append(sections, m.renderSuggestions())
		}
		sections = append(sections, m.renderComposer())
		return lipgloss.JoinVertical(lipgloss.Left, sections...)
	}
}

func (m *model) renderActivity() string {
	label := m.status
	if label == "" {
		label = "Working…"
	}
	// The spinner already redraws ten times a second while a turn is running,
	// so the elapsed figure costs nothing extra and is the one piece of
	// information a caller actually wants while waiting.
	if elapsed := m.elapsed(); elapsed != "" {
		label += " " + elapsed
	}
	// spinner.Dot's frames already end in a space, so do not add another.
	var lines []string
	if len(m.tools.running) > 0 && m.status != "Cancelling…" {
		lines = m.liveToolLines()
	} else {
		line := m.sp.View() + activityStyle.Render(label) + faintStyle.Render("  ·  Esc cancel")
		lines = []string{m.truncateToWidth(line)}
	}

	// The sidebar lists the running agents when it is showing, so repeating
	// them here would draw each one twice.
	if computeLayout(m.width, m.height, 0, m.hasOverlay() && m.confirmMsg == "", m.hasSidebarContent()).showSidebar {
		return strings.Join(lines, "\n")
	}
	for i, sub := range m.subagents {
		if sub == "" || len(lines) > 3 {
			continue
		}
		// Only the final entry is a last child.
		branch := "├─ "
		if i == len(m.subagents)-1 {
			branch = "└─ "
		}
		lines = append(lines, m.truncateToWidth(faintStyle.Render("  "+branch+security.SanitizeLine(sub))))
	}
	return strings.Join(lines, "\n")
}

func (m *model) renderComposer() string {
	box := composerStyle.Width(maxInt(12, m.width-2)).Render(m.ti.View())
	hint := "Enter send  ·  Ctrl+Enter newline  ·  / commands  ·  @ files"
	if m.processing {
		hint = "Enter queue follow-up  ·  Ctrl+Enter newline  ·  Esc cancel"
	} else if !m.proc.Connected() && !strings.HasPrefix(m.ti.Value(), "/") {
		hint = "Enter connect  ·  / commands  ·  Ctrl+J newline"
	}
	return box + "\n" + ansi.Truncate(faintStyle.Render(hint), maxInt(1, m.width), "…")
}

func (m *model) renderSuggestions() string {
	n := len(m.suggestions)
	selected := m.suggestIdx % n
	start, end := visibleWindow(n, selected, m.menuLimit())
	lines := make([]string, 0, end-start+1)
	for i := start; i < end; i++ {
		suggestion := m.suggestions[i]
		marker := "  "
		nameStyle := suggestNorm
		if i == selected {
			marker = "› "
			nameStyle = suggestSel
		}
		line := marker + nameStyle.Render(suggestion.name)
		if suggestion.desc != "" {
			line += "  " + suggestDesc.Render(suggestion.desc)
		}
		lines = append(lines, ansi.Truncate(line, maxInt(1, m.width), "…"))
	}
	action := "Enter run  ·  Tab complete"
	if m.suggestMode == suggestFile {
		action = "Tab/Enter insert path"
	}
	if n > end-start {
		action = fmt.Sprintf("%d/%d  ·  %s", selected+1, n, action)
	}
	lines = append(lines, m.truncateToWidth(faintStyle.Render("  ↑/↓ navigate  ·  "+action)))
	return strings.Join(lines, "\n")
}

// confirmLines is the wrapped, sanitized body of the confirmation overlay.
// The text quotes a model-supplied command, so escapes are stripped before it
// can redraw over what the user is being asked to approve.
func (m *model) confirmLines() []string {
	if m.edit != nil {
		return m.edit.rows
	}
	wrapped := ansi.Wrap(security.SanitizeTerminal(m.confirmMsg), maxInt(20, m.width-4), " /")
	return strings.Split(wrapped, "\n")
}

// confirmLimit is how many body lines the overlay may show. It has to account
// for its own chrome (title, two border rows, hint) plus the header, status bar
// and the separator row, or a short terminal overflows.
func (m *model) confirmLimit() int {
	const chrome = 8
	return maxInt(1, minInt(10, minInt(m.height/2, m.height-chrome)))
}

// clampConfirmOffset keeps the scroll offset in range. This used to happen
// inside renderConfirmation, which meant drawing a frame mutated the model.
func (m *model) clampConfirmOffset() {
	if m.confirmMsg == "" {
		return
	}
	maxOffset := maxInt(0, len(m.confirmLines())-m.confirmLimit())
	if m.confirmOff > maxOffset {
		m.confirmOff = maxOffset
	}
	if m.confirmOff < 0 {
		m.confirmOff = 0
	}
}

func (m *model) renderConfirmation() string {
	lines := m.confirmLines()
	limit := m.confirmLimit()
	offset := minInt(m.confirmOff, maxInt(0, len(lines)-limit))
	end := minInt(len(lines), offset+limit)
	title := confirmTitle.Render("Approve this action?")
	preview := strings.Join(lines[offset:end], "\n")
	hint := "Y/Enter allow once  ·  N/Esc decline  ·  Ctrl+C cancel turn"
	if m.width < 60 {
		hint = "Y allow once · N/Esc decline"
	}
	if m.rememberTest != nil {
		hint = "Y once · S session · N decline"
		if m.width >= 64 {
			hint = "Y/Enter once · S exact test for session · N/Esc decline"
		}
	}
	if m.edit != nil {
		title, hint = m.edit.controls(m.width, offset, end)
		preview = colorizeDiff(preview)
	} else if len(lines) > limit {
		title += subtleStyle.Render(fmt.Sprintf("  %d–%d/%d", offset+1, end, len(lines)))
		hint += " · ↑/↓ scroll"
	}
	return lipgloss.JoinVertical(lipgloss.Left,
		m.truncateToWidth(title),
		confirmBox.Width(maxInt(12, m.width-2)).Render(preview),
		faintStyle.Render(truncate(hint, m.width)),
	)
}

func (m *model) renderConnectMenu() string {
	lines := []string{m.truncateToWidth(menuTitle.Render("Connect a provider"))}
	for i, option := range connectOptions {
		line := fmt.Sprintf("  %d. %s", i+1, option.label)
		if i == m.connectIdx {
			line = menuSel.Render(fmt.Sprintf("› %d. %s", i+1, option.label))
		} else {
			line = menuNorm.Render(line)
		}
		lines = append(lines, ansi.Truncate(line, maxInt(1, m.width), "…"))
	}
	lines = append(lines, m.truncateToWidth(faintStyle.Render("↑/↓ navigate  ·  Enter select  ·  Esc cancel")))
	return strings.Join(lines, "\n")
}

func (m *model) renderPlanMenu() string {
	lines := []string{m.truncateToWidth(menuTitle.Render("Plan ready. What next?"))}
	for i, label := range planOptions {
		line := fmt.Sprintf("  %d. %s", i+1, label)
		if i == m.planIdx {
			line = menuSel.Render(fmt.Sprintf("› %d. %s", i+1, label))
		} else {
			line = menuNorm.Render(line)
		}
		lines = append(lines, ansi.Truncate(line, maxInt(1, m.width), "…"))
	}
	lines = append(lines, m.truncateToWidth(faintStyle.Render("↑/↓ navigate  ·  Enter select  ·  Esc keep planning")))
	return strings.Join(lines, "\n")
}

func (m *model) menuLimit() int {
	if m.height <= 20 {
		return 4
	}
	return 6
}

func visibleWindow(total, selected, limit int) (start, end int) {
	if total <= limit {
		return 0, total
	}
	start = selected - limit/2
	if start < 0 {
		start = 0
	}
	if start+limit > total {
		start = total - limit
	}
	return start, start + limit
}

// colorizeDiff styles edit previews without relying on color alone: the +/-
// prefixes remain visible in monochrome terminals.
func colorizeDiff(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "-"):
			lines[i] = lipgloss.NewStyle().Foreground(danger).Render(line)
		case strings.HasPrefix(line, "+"):
			lines[i] = lipgloss.NewStyle().Foreground(success).Render(line)
		case strings.HasPrefix(line, "@@"):
			lines[i] = suggestSel.Render(line)
		}
	}
	return strings.Join(lines, "\n")
}

func shortPath(path string) string {
	parts := strings.Split(filepath.Clean(path), string(filepath.Separator))
	if len(parts) <= 3 {
		return path
	}
	return "…" + string(filepath.Separator) + filepath.Join(parts[len(parts)-2:]...)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// truncate fits a line to the terminal width. Several hint and title lines
// skipped this and wrapped on narrow terminals, which broke the height budget.
func (m *model) truncateToWidth(s string) string { return truncate(s, m.width) }

func truncate(s string, width int) string {
	return ansi.Truncate(s, maxInt(1, width), "…")
}

// formatCost renders a running spend. Sub-cent figures keep more precision so
// the number is not stuck at $0.00 for the first several turns.
func formatCost(dollars float64) string {
	if dollars > 0 && dollars < 0.01 {
		return fmt.Sprintf("$%.4f", dollars)
	}
	return fmt.Sprintf("$%.2f", dollars)
}

// hasSidebarContent reports whether the sidebar has anything to show. Without
// this the sidebar claimed a full-height column on an idle session in order to
// print "No active tasks".
func (m *model) hasSidebarContent() bool {
	if len(m.subagents) > 0 {
		return true
	}
	if m.tasks != nil {
		for _, item := range m.tasks.Items {
			if item.Status != types.TaskDone {
				return true
			}
		}
	}
	return false
}

// formatContext reports how full the context window is. A raw token count says
// little without knowing the window it sits in.
//
// The value is deliberately not clamped at 100%: the window governs which
// messages are selected, but the system prompt and pinned files sit outside it,
// so a real request can exceed it. Hiding that would mask exactly the condition
// that triggers compaction.
func formatContext(used, max int) string {
	if max <= 0 {
		return fmt.Sprintf("%.1fk ctx", float64(used)/1000)
	}
	return fmt.Sprintf("%d%% ctx", int(float64(used)/float64(max)*100+0.5))
}

// elapsed renders how long the current turn has been running, or "" before it
// is worth showing.
func (m *model) elapsed() string {
	if m.turnStart.IsZero() {
		return ""
	}
	d := time.Since(m.turnStart)
	if d < time.Second {
		return ""
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}
