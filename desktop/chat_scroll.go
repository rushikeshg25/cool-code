package main

import (
	"image"
	"strings"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/x/styledtext"
)

const chatWidth = 796

func (s *screen) pageChat(g C) {
	if s.drawer || s.find.open || s.searching || s.bar.open || !g.Focused(&s.editor) || s.editor.Len() != 0 || len(s.messages) == 0 {
		return
	}
	for {
		ev, ok := g.Event(key.Filter{Focus: &s.editor, Name: key.NamePageUp}, key.Filter{Focus: &s.editor, Name: key.NamePageDown})
		if !ok {
			return
		}
		if k := ev.(key.Event); k.State == key.Press {
			// Leave a line of overlap so readers can track where the next page starts.
			step := max(1, (s.historyViewport.Y-28)*g.Dp(100)/100)
			if k.Name == key.NamePageUp {
				step = -step
			}
			s.follow = false
			s.history.Position.BeforeEnd = true
			s.history.Position.Offset += step
		}
	}
}

// Remember the visible Markdown block before a width or scale change. A
// fraction of the entire reply drifts when only some paragraphs rewrap.
type chatAnchor struct{ row, block, offset, height int }

func (s *screen) readingAnchor(g C) chatAnchor {
	p, r := s.history.Position, &s.progress
	reflow := r.width != min(g.Constraints.Max.X, g.Dp(chatWidth)) || r.scale != g.Dp(100)
	if !reflow || !p.BeforeEnd || p.Offset <= 0 || p.First >= len(r.heights) {
		return chatAnchor{}
	}
	a := chatAnchor{p.First, -1, p.Offset, r.heights[p.First]}
	i := s.messageIndex(p.First)
	if i >= 0 && i < len(s.messages) {
		if reply := s.messages[i].rendered; reply != nil {
			y := p.Offset - 12*r.scale/100
			for j, b := range reply.blocks {
				if b.top+b.height > y && b.height > 0 {
					a.block, a.offset, a.height = j, y-b.top, b.height
					break
				}
			}
		}
	}
	return a
}

// Resolve the offset after measuring the new row, before Gio decides how
// many adjacent rows fit. A Find jump applies once, so manual scrolling wins.
func (s *screen) positionChatRow(g C, row int, a chatAnchor) {
	i := s.messageIndex(row)
	if i < 0 {
		return
	}
	r := s.messages[i].rendered
	p := &s.history.Position
	if s.find.seek && s.find.chat && s.find.selected(i) {
		s.find.seek = false
		if r != nil {
			p.Offset = max(0, r.match.top-g.Dp(12))
		}
	} else if a.height > 0 && a.row == row {
		if a.block < 0 {
			p.Offset = int(int64(a.offset) * int64(s.progress.heights[row]) / int64(a.height))
		} else if r != nil && a.block < len(r.blocks) {
			b := r.blocks[a.block]
			p.Offset = max(0, g.Dp(12)+b.top+int(int64(a.offset)*int64(b.height)/int64(a.height)))
		}
	}
}

type replyMatch struct {
	query        string
	width, scale int
	top, height  int
}

// Paint only the matching block or line. The highlight must not change the
// text width or move a result when the search bar closes.
func (s *screen) highlightReply(g C, r *replyMarkdown) {
	if r == nil {
		return
	}
	m := &r.match
	if m.query != s.find.query || m.width != r.width || m.scale != g.Dp(100) {
		m.query, m.width, m.scale = s.find.query, r.width, g.Dp(100)
		m.top, m.height = s.matchBounds(g, r, m.query)
	}
	if m.height <= 0 || r.width <= 0 {
		return
	}
	x := g.Dp(26)
	tint := s.accentText
	tint.A = 30
	paint.FillShape(g.Ops, tint, clip.UniformRRect(image.Rect(x, m.top, x+r.width+g.Dp(8), m.top+m.height), g.Dp(3)).Op(g.Ops))
	paint.FillShape(g.Ops, s.accentText, clip.Rect(image.Rect(x, m.top, x+g.Dp(2), m.top+m.height)).Op())
}

// Find counts messages, so navigate to the first visible occurrence. Measure
// the prefix only for a jump into a long code fence or wrapped paragraph.
func (s *screen) matchBounds(g C, r *replyMarkdown, query string) (int, int) {
	for _, b := range r.blocks {
		var text strings.Builder
		text.WriteString(b.code)
		for _, span := range b.spans {
			text.WriteString(span.Content)
		}
		for _, cell := range b.cells {
			text.WriteByte('\n')
			for _, span := range cell {
				text.WriteString(span.Content)
			}
		}
		before, _, found := strings.Cut(strings.ToLower(text.String()), query)
		if !found {
			continue
		}
		top := g.Dp(12) + b.top
		if len(b.cells) > 0 || (b.code == "" && b.height < g.Dp(80)) {
			return top, b.height
		}
		// Case folding can change the number of bytes.
		n := utf8.RuneCountInString(before) + 1
		g.Constraints.Max.X = max(1, b.width)
		g.Constraints.Min.X = 0
		rec := op.Record(g.Ops)
		var d D
		lineHeight := g.Dp(21)
		if b.code != "" {
			g.Constraints.Max.X = max(1, b.width-g.Dp(24))
			d = s.body(string([]rune(b.code)[:n]), s.fg, true)(g)
			lineHeight = s.body("a", s.fg, true)(g).Size.Y
		} else {
			var prefix []styledtext.SpanStyle
			for _, span := range b.spans {
				length := utf8.RuneCountInString(span.Content)
				if n < length {
					span.Content = string([]rune(span.Content)[:n])
				}
				prefix = append(prefix, span)
				n -= length
				if n <= 0 {
					break
				}
			}
			d = s.richLine(prefix)(g)
		}
		rec.Stop()
		return top + b.textInset + max(0, d.Size.Y-lineHeight), lineHeight
	}
	return 0, 0
}
