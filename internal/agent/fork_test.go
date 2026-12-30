package agent

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
)

func TestReplyRetainsItsOwnCompactionHistory(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), &fakeProvider{})
	c := p.ctxMgr
	for range keepRecentMessages + 2 {
		c.addUser("earlier instruction")
	}
	if !c.applySummary(c.summaryInput(), "earlier context") {
		t.Fatal("initial compaction failed")
	}
	c.addAssistant(llm.Message{Role: llm.RoleAssistant, Text: "selected"})
	point := p.ReplyPoint()
	want, summary, _, history, err := p.SavedConversation()
	if err != nil || point == nil {
		t.Fatal("missing initial snapshot", err)
	}
	for range keepRecentMessages + 2 {
		c.addUser("later instruction")
	}
	if !c.applySummary(c.summaryInput(), "later context") {
		t.Fatal("second compaction failed")
	}

	got, s, _, h, err := p.SavedConversationAt(point)
	if err != nil || s != summary || !bytes.Equal(history, h) || !reflect.DeepEqual(got, want) {
		t.Fatalf("fork changed after compaction: got %d messages, summary %q, error %v", len(got), s, err)
	}
	other := newTestProcessor(t, t.TempDir(), &fakeProvider{})
	if _, _, _, _, err := other.SavedConversationAt(point); err == nil {
		t.Fatal("accepted another thread's reply")
	}
}

func TestReviewPointDoesNotChangeSource(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), &fakeProvider{})
	point := p.ReviewPoint("staged", "review findings")
	p.ctxMgr.addUser("next question")
	got, _, _, _, err := p.SavedConversationAt(point)
	if err != nil || len(got) != 2 || got[0].Role != llm.RoleUser || got[0].Text != "/review staged" || got[1].Role != llm.RoleAssistant || got[1].Text != "review findings" {
		t.Fatalf("wrong review fork: %+v, %v", got, err)
	}
	src, _, _, _ := p.Snapshot()
	if len(src) != 1 || src[0].Text != "next question" || p.ReplyPoint() != nil {
		t.Fatal("review entered the source conversation")
	}
}

func TestEditBoundaryBeforeUserPrompt(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), &fakeProvider{})
	c := p.ctxMgr
	first := p.PromptPoint("hello")
	c.addUser("hello")
	c.addAssistant(llm.Message{Role: llm.RoleAssistant, Text: "hello back"})
	point := p.PromptPoint("again")
	c.addUser("again")
	c.addAssistant(llm.Message{Role: llm.RoleAssistant, Text: "later"})
	rows, _, _, _ := p.TranscriptPage(nil, 4, 2048)
	for _, tc := range []struct {
		p *ForkPoint
		n int
	}{{first, 0}, {rows[0].Fork, 0}, {point, 2}, {rows[2].Fork, 2}} {
		got, _, _, _, err := p.SavedConversationAt(tc.p)
		if err != nil || tc.p == nil || len(got) != tc.n || tc.n > 0 && got[tc.n-1].Text != "hello back" {
			t.Fatalf("bad edit point, got %d messages, want %d: %v", len(got), tc.n, err)
		}
	}
	for _, hidden := range []string{"[SYSTEM: private]", "[User-selected image, available on this request only]\nsee this", "/review staged", "   "} {
		if p.PromptPoint(hidden) != nil {
			t.Errorf("offered edit on %q", hidden)
		}
	}
}
