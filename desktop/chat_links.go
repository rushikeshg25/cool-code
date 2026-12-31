package main

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

const asidePanel = "Side chat"

type asideState struct {
	draft widget.Editor
	rows  []entry
	list  widget.List
}

func (s *screen) openAside() {
	if s.pending != nil {
		return
	}
	s.show(asidePanel)
	s.dock.full = s.alternateOpen || s.chatOptions.FullView
	s.focus = &s.aside.draft
}
func (s *screen) askAside() {
	a := &s.aside
	q := strings.TrimSpace(a.draft.Text())
	if s.busy() || s.pending != nil || q == "" {
		return
	}
	if !s.connected {
		s.show("Connection")
		return
	}
	// The aside processor has no tools and no persistent history. Supply
	// only a bounded tail of the side conversation for follow-up questions.
	prompt := q
	for i := len(a.rows) - 2; i >= 0; i -= 2 {
		if a.rows[i+1].failed {
			continue
		}
		pair := "Earlier question: " + a.rows[i].body + "\nEarlier answer: " + a.rows[i+1].body + "\n\n"
		if len(pair)+len(prompt) > 4000 {
			break
		}
		prompt = pair + prompt
	}
	a.rows = append(a.rows, entry{role: "You", body: q})
	a.draft.SetText("")
	s.start(request{action: "btw", value: prompt})
}
func (s *screen) asideView(g C) D {
	a := &s.aside
	a.list.Axis = layout.Vertical
	a.draft.Submit = true
	for {
		ev, ok := a.draft.Update(g)
		if !ok {
			break
		}
		if _, yes := ev.(widget.SubmitEvent); yes {
			s.after = s.askAside
		}
	}
	history := s.list(&a.list, len(a.rows), func(g C, i int) D {
		m := a.rows[i]
		c := s.fg
		if m.failed {
			c = s.warn
		}
		text := s.body(m.body, c, false)
		if m.role == "Cool-Code" && !m.failed {
			text = s.markdown("aside-"+strconv.Itoa(i), s.reply(&a.rows[i]))
		} else if m.role == "You" {
			text = surface(s.card, ink{}, 9, pad(11, 8, text))
		}
		return pad(0, 6, text)(g)
	})
	if len(a.rows) == 0 {
		history = center(s.caption("Ask about this thread. Side questions use no tools and stay out of the main conversation.", s.muted))
	}
	send := s.button("aside-send", "Send", icons.ContentSend, false, s.idle(s.askAside))
	if s.busy() && s.current.action == "btw" {
		send = s.button("aside-stop", "Stop", icons.AVStop, false, s.stop)
	}
	return pad(14, 10, col(flex(history), gap(8), rigid(s.edit(&a.draft, "Ask a side question…")), gap(6), rigid(row(
		rigid(s.button("aside-clear", "Clear chat", icons.ActionDelete, false, s.idle(func() { a.rows = nil; a.list.ScrollTo(0) }))), space(), rigid(send)))))(g)
}

// Recognize local Markdown destinations and inline paths, never URLs or
// executable links. Reading still goes through the workspace tool policy.
var lineRef = regexp.MustCompile(`(?::|#L)([0-9]+)(?:-[L]?[0-9]+)?$`)

type fileRef struct {
	path string
	line int
}

// Bare inline code is often a qualified symbol. Keep the heuristic local
// to avoid filesystem probes on the render thread. Directory components,
// line numbers and explicit Markdown destinations disambiguate custom types.
func likelyInlineFile(path string, line int) bool {
	ext := filepath.Ext(path)
	if ext == "" || strings.Contains(path, " ") {
		return false
	}
	if filepath.Dir(path) != "." {
		return true
	}
	if strings.HasPrefix(path, ".") {
		return false
	}
	if line > 0 {
		return true
	}
	switch strings.ToLower(ext) {
	case ".c", ".cc", ".cpp", ".cs", ".go", ".h", ".hpp", ".java", ".kt", ".kts", ".m", ".rs", ".swift", ".zig",
		".css", ".html", ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".vue", ".svelte", ".scss", ".php", ".py", ".rb", ".lua", ".dart", ".scala", ".sql",
		".sh", ".bash", ".zsh", ".ps1", ".bat", ".yaml", ".yml", ".json", ".jsonc", ".toml", ".ini", ".cfg", ".conf", ".xml", ".mod", ".sum", ".lock", ".gradle",
		".md", ".mdx", ".rst", ".txt", ".csv", ".log", ".svg", ".proto", ".tf", ".graphql", ".tmpl":
		return true
	}
	return false
}

func (r *replyMarkdown) addRef(path string, inline bool) {
	if r.root == "" || len(r.refs) == 6 || strings.Contains(path, "://") || strings.ContainsAny(path, "\x00\r\n\t") {
		return
	}
	line := 0
	if m := lineRef.FindStringSubmatch(path); m != nil {
		line, _ = strconv.Atoi(m[1])
		path = strings.TrimSuffix(path, m[0])
	}
	if decoded, err := url.PathUnescape(path); err == nil {
		path = decoded
	}
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(r.root, path)
		if err != nil {
			return
		}
		path = rel
	}
	path = filepath.Clean(path)
	if !filepath.IsLocal(path) || path == "." || strings.ContainsAny(path, "\x00\n\r\t:") || len(path) > 512 {
		return
	}
	if inline && !likelyInlineFile(path, line) {
		return
	}
	for _, ref := range r.refs {
		if ref.path == path {
			return
		}
	}
	r.refs = append(r.refs, fileRef{path, line})
}

func (s *screen) answerBody(key string, m *entry) W {
	reply := s.reply(m)
	content := s.markdown(key, reply)
	refs := reply.refs
	if len(refs) == 0 {
		return content
	}
	parts := []layout.FlexChild{rigid(content), gap(3)}
	for i, ref := range refs {
		label := ref.path
		if ref.line > 0 {
			label += fmt.Sprintf(":%d", ref.line)
		}
		parts = append(parts, rigid(s.button("ref-"+key+"-"+strconv.Itoa(i), label, icons.ActionDescription, false, s.idle(func() {
			s.start(request{action: "read_file", value: ref.path, dialog: !s.chatOptions.DockFiles, line: ref.line})
		}))))
	}
	return col(parts...)
}

type fileOverlay struct {
	excerpts  []entry
	canAttach bool
	output    *outputView
	offset    int
	path      string
	lines     []string
	list      widget.List
}

func (s *screen) showFileOverlay(path, body string, line int) {
	s.speech.stopDictation()
	f := &fileOverlay{path: path, lines: strings.Split(body, "\n")}
	f.list.Axis = layout.Vertical
	if line > 0 {
		f.list.ScrollTo(min(line-1, len(f.lines)-1))
	}
	s.fileOverlay = f
}
func (s *screen) overlayOpen() bool {
	return s.fileOverlay != nil || s.queueList != nil || s.chooser != nil
}
func (s *screen) closeOverlay() {
	if c := s.chooser; c != nil {
		if s.fileOverlay != nil && !s.busy() {
			s.fileOverlay = nil
			c.focus = true
		} else {
			s.finishChooser()
		}
		return
	}
	restoreShell := s.fileOverlay != nil && s.fileOverlay.output != nil && s.panel == "Terminal"
	s.fileOverlay = nil
	s.queueList = nil
	s.focus = &s.editor
	if s.searching {
		s.focus = &s.search
	}
	if restoreShell {
		s.terminal.focus = true
		s.focus = nil
	}
	if s.panel == "Search project" {
		s.focus = &s.pageSearch
	}
}
func (s *screen) overlayView(g C) D {
	f := s.fileOverlay
	head := row(flex(s.label(f.path, 14, s.fg, true)), rigid(s.toolButton("file-close", "Close preview", icons.NavigationClose, s.closeOverlay)))
	if f.excerpts != nil {
		rows := s.list(&f.list, len(f.excerpts), func(g C, i int) D {
			r := f.excerpts[i]
			return pad(0, 7, col(rigid(s.label(r.role, 12, s.muted, true)), gap(4), rigid(s.body(r.body, s.fg, false))))(g)
		})
		return pad(18, 12, col(rigid(head), gap(8), rigid(s.lineRule), flex(rows)))(g)
	}
	list := s.list(&f.list, len(f.lines), func(g C, i int) D {
		if f.output != nil && f.output.find.selected(i) {
			return surface(s.hover, s.accentText, 4, func(g C) D { return s.sourceRow(g, i+1, f.lines[i]) })(g)
		}
		if f.canAttach || f.output != nil {
			return s.sourceRow(g, i+1+f.offset, f.lines[i])
		}
		return s.codeLine(f.lines[i])(g)
	})
	if f.output != nil {
		return s.outputDialog(g, f, head, list)
	}
	if f.canAttach {
		return pad(16, 10, col(rigid(head), gap(8), flex(list), gap(6), rigid(s.attachLines(f.path))))(g)
	}
	return pad(16, 10, col(rigid(head), gap(8), rigid(s.lineRule), gap(8), flex(list)))(g)
}

// Alternate activation is scoped to a single click. Other controls retain
// their normal keyboard, clipboard and approval behavior.
func (s *screen) activate(g C, btn *widget.Clickable, fn func(), alternate bool) {
	if alternate && fn != nil {
		if e, ok := g.Event(pointer.Filter{Target: btn, Kinds: pointer.Press}); ok && e.(pointer.Event).Buttons.Contain(pointer.ButtonTertiary) {
			s.after = func() { s.alternateOpen = true; defer func() { s.alternateOpen = false }(); fn() }
			return
		}
	}
	if click, ok := btn.Update(g); ok && fn != nil {
		s.after = fn
		if alternate && click.Modifiers&(key.ModCtrl|key.ModCommand) != 0 {
			s.after = func() { s.alternateOpen = true; defer func() { s.alternateOpen = false }(); fn() }
		}
	}
}
