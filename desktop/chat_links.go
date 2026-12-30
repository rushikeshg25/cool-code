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
		if m.role == "You" {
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
var pathRef = regexp.MustCompile("\\[[^]\\n]*\\]\\(([^)\\n]+)\\)|`([^`\\n]+)`")
var lineRef = regexp.MustCompile(`(?::|#L)([0-9]+)(?:-[L]?[0-9]+)?$`)

type fileRef struct {
	path string
	line int
}

func projectRefs(root, body string) []fileRef {
	if root == "" || !strings.ContainsAny(body, "[`") {
		return nil
	}
	var refs []fileRef
	seen := map[string]bool{}
	for i, part := range strings.Split(body, "```") {
		if i%2 != 0 {
			continue
		}
		for _, hit := range pathRef.FindAllStringSubmatch(part, 12) {
			path := hit[1] + hit[2]
			if strings.Contains(path, "://") || strings.ContainsAny(path, "\x00\r\t") {
				continue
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
				rel, err := filepath.Rel(root, path)
				if err != nil {
					continue
				}
				path = rel
			}
			path = filepath.Clean(path)
			if !filepath.IsLocal(path) || path == "." || strings.ContainsAny(path, "\x00\n\r\t:") || seen[path] || len(path) > 512 {
				continue
			}
			if hit[1] == "" && (strings.Contains(path, " ") || filepath.Ext(path) == "" || strings.HasPrefix(path, ".") && !strings.Contains(path, "/")) {
				continue
			}
			seen[path] = true
			refs = append(refs, fileRef{path, line})
			if len(refs) == 6 {
				return refs
			}
		}
	}
	return refs
}
func (s *screen) answerBody(key, body string) W {
	content := s.markdown(key, body)
	refs := projectRefs(s.root, body)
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
	path  string
	lines []string
	list  widget.List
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
func (s *screen) closeOverlay() { s.fileOverlay = nil; s.focus = &s.editor }
func (s *screen) overlayView(g C) D {
	f := s.fileOverlay
	head := row(flex(s.label(f.path, 14, s.fg, true)), rigid(s.toolButton("file-close", "Close preview", icons.NavigationClose, s.closeOverlay)))
	list := s.list(&f.list, len(f.lines), func(g C, i int) D { return s.codeLine(f.lines[i])(g) })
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
