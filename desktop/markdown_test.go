package main

import (
	"image"
	"slices"
	"strings"
	"testing"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/yuin/goldmark/ast"
)

func TestMarkdownWhileStreaming(t *testing.T) {
	s, press := keyboard(t)
	s.root = t.TempDir()
	first := "## Status\n\n- **Added** `main.go`\n  - *Nested*\n\n```go\n// **literal** `skip.go`\n"
	s.receive(event{kind: "delta", text: first})
	press(key.NameF10, 0)
	live := s.messages[0].rendered
	if s.streamRow != 1 || live == nil || len(live.blocks) != 4 || s.messages[0].body != first {
		t.Fatal("expected formatted, in-progress reply with its original Markdown")
	}
	title, item, nested, code := live.blocks[0], live.blocks[1], live.blocks[2], live.blocks[3]
	if title.spans[0].Content != "Status" || title.spans[0].Size <= 15 || item.marker != "•" || nested.indent != 2 ||
		item.spans[0].Font.Weight != font.Bold || item.spans[2].Font.Typeface != "monospace" || nested.spans[0].Font.Style != font.Italic {
		t.Fatalf("missing live formatting: %+v", live.blocks)
	}
	if code.code != "// **literal** `skip.go`" || code.language != "go" || s.buttons["copy-code-0-1"] == nil || !slices.Equal(live.refs, []fileRef{{"main.go", 0}}) {
		t.Fatalf("open fence was not literal or copyable: %+v, %+v", code, live.refs)
	}
	press(key.NameF10, 0)
	if s.messages[0].rendered != live {
		t.Fatal("unchanged reply reparsed on the next frame")
	}
	s.receive(event{kind: "tool", name: "test", text: "unchanged"})
	s.receive(event{kind: "delta", text: "return nil\n```\n\n3. Done\n"})
	press(key.NameF10, 0)
	updated := s.messages[0].rendered
	if updated == live || len(updated.blocks) != 5 || updated.blocks[3].code != code.code+"\nreturn nil" || updated.blocks[4].marker != "3." || s.messages[1].rendered != nil {
		t.Fatal("closing the fence failed to update the original reply")
	}
	s.receive(event{kind: "Cool-Code", text: "**Revised**", fork: &agent.ForkPoint{}})
	press(key.NameF10, 0)
	final := s.messages[0].rendered
	if s.streamRow != 0 || len(final.blocks) != 1 || len(final.refs) != 0 || final.blocks[0].spans[0].Content != "Revised" || s.messages[0].body != "**Revised**" {
		t.Fatal("final replacement retained stale content")
	}
	s.applied = light
	press(key.NameF10, 0)
	if s.messages[0].rendered.blocks[0].spans[0].Color != light.fg {
		t.Fatal("reply kept old theme")
	}
}

func TestStreamingMarkdownTableAndDiscard(t *testing.T) {
	s, press := keyboard(t)
	s.receive(event{kind: "delta", text: "| Item | Result |\n"})
	press(key.NameF10, 0)
	if s.messages[0].rendered.blocks[0].kind != ast.KindParagraph {
		t.Fatal("partial table should still be readable")
	}
	s.receive(event{kind: "delta", text: "| --- | --- |\n| **One** | `ok` |\n"})
	press(key.NameF10, 0)
	blocks := s.messages[0].rendered.blocks
	if len(blocks) != 2 || len(blocks[1].cells) != 2 || blocks[1].cells[1][0].Content != "ok" || blocks[1].cells[0][0].Font.Weight != font.Bold {
		t.Fatalf("missing table before completion: %+v", blocks)
	}
	s.receive(event{kind: "discard"})
	s.receive(event{kind: "delta", text: "> Fresh reply\n"})
	press(key.NameF10, 0)
	fresh := s.messages[0].rendered
	if len(fresh.blocks) != 1 || fresh.blocks[0].spans[0].Color != s.muted || fresh.blocks[0].spans[0].Content != "Fresh reply" {
		t.Fatal("discarded reply survived into the next stream")
	}
}

func TestMarkdownMatchingFileLinkShowsLineOnce(t *testing.T) {
	s := &screen{root: t.TempDir()}
	m := &entry{body: "[total.go](total.go#L4) [alias](other.go#L5) [https://example.org](https://example.org#L2)"}
	r := s.reply(m)
	var text strings.Builder
	for _, span := range r.blocks[0].spans {
		text.WriteString(span.Content)
	}
	if got := text.String(); got != "total.go:4 alias (other.go#L5) https://example.org (https://example.org#L2)" {
		t.Fatalf("unexpected link text: %s", got)
	}
	if !slices.Equal(r.refs, []fileRef{{"total.go", 4}, {"other.go", 5}}) {
		t.Fatalf("lost file actions: %+v", r.refs)
	}
}

func TestMarkdownLiteralFencesAndLinks(t *testing.T) {
	s := &screen{root: t.TempDir()}
	body := "~~~~txt\n[file](skip.go)\n```\n~~~~\n\n    `also-skip.go`\n\n[ok](file.go#L12) [outside](../deny.go) ![img](img.png) <https://example.org>\n\n<div>**plain**</div>"
	r := s.reply(&entry{body: body})
	if !slices.Equal(r.refs, []fileRef{{"file.go", 12}}) || len(r.blocks) != 4 || r.blocks[0].code != "[file](skip.go)\n```" || r.blocks[1].code != "`also-skip.go`" ||
		r.blocks[3].spans[0].Content != "<div>**plain**</div>" {
		t.Fatalf("unexpected Markdown interpretation: %+v", r)
	}
}

func TestMarkdownWrapAndStableCompletion(t *testing.T) {
	s, _ := keyboard(t)
	var ops op.Ops
	g := C{Ops: &ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	g.Constraints.Max = image.Pt(200, 2000)
	r := s.reply(&entry{body: "**Read** [the link](https://example.org/" + strings.Repeat("a", 160) + ") now"})
	if d := s.richLine(r.blocks[0].spans)(g); d.Size.Y < 5*20 {
		t.Fatalf("long link clipped instead of wrapping: %v", d.Size)
	}
	g.Constraints.Max.X = 14
	tiny := s.reply(&entry{body: "**Testing** `中文`"})
	if d := s.richLine(tiny.blocks[0].spans)(g); d.Size.Y == 0 {
		t.Fatal("no text in narrow cell")
	}
	g.Constraints.Max.X = 560
	s.receive(event{kind: "delta", text: strings.Repeat("A short phrase. ", 24)})
	before := s.message(g, 0)
	s.receive(event{kind: "Cool-Code", text: s.messages[0].body, fork: &agent.ForkPoint{}})
	if after := s.message(g, 0); before.Size != after.Size {
		t.Fatalf("enabling Fork reflowed reply from %v to %v", before.Size, after.Size)
	}
}
