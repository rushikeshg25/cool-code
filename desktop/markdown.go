package main

import (
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"gioui.org/x/styledtext"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	table "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var replyParser = goldmark.New(goldmark.WithExtensions(extension.Table)).Parser()

type replyMarkdown struct {
	source, root string
	palette
	accentText ink
	blocks     []replyBlock
	refs       []fileRef
	match      replyMatch
	width      int
}

type replyBlock struct {
	kind           ast.NodeKind
	indent         int
	marker         string
	spans          []styledtext.SpanStyle
	cells          [][]styledtext.SpanStyle
	language, code string

	// Last measured bounds within the reply.
	top, height, width, textInset int
}

// Parse only visible replies, once per changed source. A later line can close
// a span or turn a paragraph into a table. Keep the original for copy and find.
func (s *screen) reply(m *entry) *replyMarkdown {
	if r := m.rendered; r != nil && r.source == m.body && r.root == s.root && r.palette == s.palette {
		return r
	}
	r := &replyMarkdown{source: m.body, root: s.root, palette: s.palette, accentText: s.accentText}
	src := []byte(m.body)
	doc := replyParser.Parse(text.NewReader(src))
	r.readBlocks(doc, src, 0, styledtext.SpanStyle{Color: s.fg, Size: 15})
	m.rendered = r
	return r
}

func (r *replyMarkdown) readBlocks(parent ast.Node, src []byte, indent int, base styledtext.SpanStyle) {
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		block := replyBlock{kind: node.Kind(), indent: indent}
		style := base
		switch n := node.(type) {
		case *ast.List:
			index := n.Start
			for item := n.FirstChild(); item != nil; item = item.NextSibling() {
				start := len(r.blocks)
				r.readBlocks(item, src, indent+1, style)
				if start < len(r.blocks) {
					marker := "•"
					if n.IsOrdered() {
						marker = strconv.Itoa(index) + "."
					}
					r.blocks[start].marker = marker
				}
				index++
			}
			continue
		case *ast.Blockquote:
			style.Color = r.muted
			style.Font.Style = font.Italic
			r.readBlocks(n, src, indent+1, style)
			continue
		case *table.Table:
			r.readBlocks(n, src, indent, style)
			continue
		case *table.TableHeader, *table.TableRow:
			if node.Kind() == table.KindTableHeader {
				style.Font.Weight = font.Bold
			}
			for cell := node.FirstChild(); cell != nil; cell = cell.NextSibling() {
				block.cells = append(block.cells, r.inline(cell, src, style))
			}
		case *ast.CodeBlock, *ast.FencedCodeBlock:
			block.language = "Code"
			if fence, ok := node.(*ast.FencedCodeBlock); ok && len(fence.Language(src)) > 0 {
				block.language = short(string(fence.Language(src)), 28)
			}
			block.code = strings.TrimSuffix(string(node.Lines().Value(src)), "\n")
		case *ast.HTMLBlock:
			style.Content = strings.TrimSuffix(string(n.Text(src)), "\n")
			block.spans = []styledtext.SpanStyle{style}
		case *ast.ThematicBreak:
		default:
			if h, ok := node.(*ast.Heading); ok {
				style.Size = unit.Sp(max(16, 23-2*h.Level))
				style.Font.Weight = font.Bold
			}
			block.spans = r.inline(node, src, style)
		}
		r.blocks = append(r.blocks, block)
	}
}

// Render links and HTML as text. Only explicit project file buttons can open
// anything, and literal code blocks never contribute file actions.
func (r *replyMarkdown) inline(parent ast.Node, src []byte, base styledtext.SpanStyle) []styledtext.SpanStyle {
	var spans []styledtext.SpanStyle
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		span := base
		switch n := node.(type) {
		case *ast.Text:
			span.Content = string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(n.Value(src)))))
			if n.HardLineBreak() || n.SoftLineBreak() {
				span.Content += "\n"
			}
		case *ast.CodeSpan:
			span.Content = strings.ReplaceAll(string(n.Text(src)), "\n", " ")
			span.Font.Typeface = "monospace"
			span.Size -= 1
			span.Color = r.accentText
			r.addRef(span.Content, true)
		case *ast.Emphasis:
			if n.Level == 2 {
				span.Font.Weight = font.Bold
			} else {
				span.Font.Style = font.Italic
			}
			spans = append(spans, r.inline(n, src, span)...)
			continue
		case *ast.Link, *ast.Image:
			var dest string
			if link, ok := node.(*ast.Link); ok {
				dest = string(link.Destination)
				r.addRef(dest, false)
			} else {
				dest = string(node.(*ast.Image).Destination)
			}
			span.Color = r.accentText
			spans = append(spans, r.inline(node, src, span)...)
			label := string(node.Text(src))
			if dest != "" && dest != label {
				span.Content = " (" + dest + ")"
				// Show [file.go](file.go#L4) as file.go:4. Keep the full
				// destination for aliases, external links and images.
				if _, link := node.(*ast.Link); link && label != "" && !strings.Contains(dest, "://") {
					if suffix, ok := strings.CutPrefix(dest, label); ok && lineRef.FindString(suffix) == suffix {
						span.Content = strings.Replace(suffix, "#L", ":", 1)
					}
				}
			}
		case *ast.AutoLink:
			span.Content = string(n.Label(src))
			span.Color = r.accentText
		default:
			span.Content = string(node.Text(src))
		}
		if span.Content != "" {
			spans = append(spans, span)
		}
	}
	return spans
}

func (s *screen) richLine(spans []styledtext.SpanStyle) W {
	return func(g C) D {
		if len(spans) == 0 || g.Constraints.Max.X <= 0 {
			return D{}
		}
		first := spans[0]
		height := max(20, first.Size+6)
		if len(spans) == 1 {
			label := material.Label(s.theme, first.Size, first.Content)
			label.Color, label.Font = first.Color, first.Font
			label.LineHeight, label.LineHeightScale = height, 1
			return label.Layout(g)
		}
		// In a tiny cell the styled shaper can fail to consume even one
		// grapheme. The regular label still makes progress at those widths.
		if g.Constraints.Max.X < g.Sp(3*height) {
			var plain strings.Builder
			for _, span := range spans {
				plain.WriteString(span.Content)
			}
			return s.body(plain.String(), s.fg, false)(g)
		}
		line := styledtext.Text(s.theme.Shaper, spans...)
		line.LineHeight, line.LineHeightScale = height, 1
		// Styled text only wraps at word boundaries by default. Allow breaks
		// inside long URLs and identifiers when a word may exceed the column.
		for _, span := range spans {
			for word := range strings.FieldsSeq(span.Content) {
				if len(word)*g.Sp(span.Size) > g.Constraints.Max.X {
					line.WrapPolicy = styledtext.WrapGraphemes
					return line.Layout(g, nil)
				}
			}
		}
		return line.Layout(g, nil)
	}
}

func (s *screen) markdown(key string, r *replyMarkdown) W {
	var rows []layout.FlexChild
	fence, y := 0, 0
	for i, block := range r.blocks {
		var space unit.Dp
		if i > 0 && block.kind != table.KindTableRow {
			space = 10
			if block.indent > 0 && r.blocks[i-1].indent > 0 {
				space = 4
			}
			rows = append(rows, gap(space))
		}
		var content W
		switch block.kind {
		case ast.KindFencedCodeBlock, ast.KindCodeBlock:
			fence++
			copyCode := s.copyAction("copy-code-"+key+"-"+strconv.Itoa(fence), "Copy code", block.code)
			head := row(flex(s.label(block.language, 12, s.muted, false)), rigid(copyCode))
			header := func(g C) D {
				d := head(g)
				r.blocks[i].textInset = g.Dp(8) + d.Size.Y + g.Dp(4)
				return d
			}
			content = wide(surface(s.rail, s.border, 9, pad(12, 8, col(rigid(header), gap(4), rigid(s.body(block.code, s.fg, true)), gap(5)))))
		case ast.KindThematicBreak:
			content = s.lineRule
		case table.KindTableHeader, table.KindTableRow:
			var cells []layout.FlexChild
			for _, spans := range block.cells {
				cells = append(cells, flex(pad(8, 5, s.richLine(spans))))
			}
			content = func(g C) D {
				if g.Constraints.Max.X < len(cells)*g.Dp(90) {
					var stacked []layout.FlexChild
					for _, spans := range block.cells {
						stacked = append(stacked, rigid(pad(8, 3, s.richLine(spans))))
					}
					return col(stacked...)(g)
				}
				return row(cells...)(g)
			}
			if block.kind == table.KindTableHeader {
				content = surface(s.rail, ink{}, 4, content)
			} else {
				content = col(rigid(s.lineRule), rigid(content))
			}
		default:
			content = s.richLine(block.spans)
		}
		if block.marker != "" {
			marker := width(max(22, unit.Dp(9*len([]rune(block.marker))+4)), s.label(block.marker, 14, s.accentText, true))
			parts := []layout.FlexChild{rigid(marker), flex(content)}
			content = func(g C) D { return (layout.Flex{}).Layout(g, parts...) }
			block.indent--
		}
		if block.indent > 0 {
			child := content
			inset := layout.Inset{Left: unit.Dp(22 * min(4, block.indent))}
			content = func(g C) D { return inset.Layout(g, child) }
		}
		rows = append(rows, rigid(func(g C) D {
			d := content(g)
			y += g.Dp(space)
			b := &r.blocks[i]
			b.top, b.height, b.width = y, d.Size.Y, g.Constraints.Max.X-g.Dp(unit.Dp(22*min(4, b.indent)))
			y += d.Size.Y
			return d
		}))
	}
	layoutRows := col(rows...)
	return func(g C) D {
		y = 0
		r.width = g.Constraints.Max.X
		return layoutRows(g)
	}
}
