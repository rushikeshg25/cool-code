package tui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/session"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

func TestForkPreservesOriginalAndSwitchesChat(t *testing.T) {
	m := newTestModel(t)
	m.sessionID = session.NewID()
	parent := m.sessionID
	m.proc.Restore([]llm.Message{{Role: llm.RoleUser, Text: "Original"}}, "summary", nil)
	m.proc.RestoreDenials([]string{"browser"})
	m.forkSession()
	if m.proc.Rule("browser") != "deny" {
		t.Fatal("fork lost migrated browser denial")
	}
	child := m.sessionID
	if child == parent {
		t.Fatal("did not fork")
	}
	original, copy := session.Load(parent), session.Load(child)
	if original == nil || copy == nil || string(original.Messages) != string(copy.Messages) || copy.Summary != "summary" || copy.LegacyMode != "" {
		t.Fatal("fork lost state")
	}
	if original.ForkedFrom != "" || copy.ForkedFrom != parent || m.proc.ForkedFrom() != parent {
		t.Fatal("incorrect parent for the fork shown in the desktop sidebar")
	}
	m.proc.Restore([]llm.Message{{Role: llm.RoleUser, Text: "Child only"}}, "summary", nil)
	m.resumeSession(original.ID)
	if m.sessionID != parent {
		t.Fatal("could not return to original")
	}
	messages, _, _, _ := m.proc.Snapshot()
	if messages[0].Text != "Original" {
		t.Fatal(messages)
	}
	saved := session.Load(child)
	if saved == nil || string(saved.Messages) == string(original.Messages) {
		t.Fatal("child edits not saved")
	}
	if string(session.Load(parent).Messages) != string(original.Messages) {
		t.Fatal("parent overwritten")
	}
}
func TestForkFailureKeepsCurrentChat(t *testing.T) {
	m := newTestModel(t)
	m.sessionID = session.NewID()
	id := m.sessionID
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".coolcode"), []byte("blocking file"), 0600); err != nil {
		t.Fatal(err)
	}
	m.forkSession()
	if m.sessionID != id {
		t.Fatal("switched after failed save")
	}
	if session.Load(id) != nil {
		t.Fatal("unexpected saved state")
	}
}

func TestForkCannotBeQueuedAsAgentInstruction(t *testing.T) {
	m := newTestModel(t)
	m.sessionID = session.NewID()
	m.processing = true
	m.ti.SetValue("/fork")
	m.submit()
	for _, entry := range m.history {
		if entry.raw == "(queued) /fork" {
			t.Fatal("fork was queued as an agent instruction")
		}
	}
}
func TestReturningToEmptyParentClearsChildState(t *testing.T) {
	m := newTestModel(t)
	m.sessionID = session.NewID()
	parent := m.sessionID
	m.forkSession()
	original := session.Load(parent)
	extra := t.TempDir()
	m.proc.Restore([]llm.Message{{Role: llm.RoleUser, Text: "Child"}}, "", nil)
	if _, err := m.proc.AddDir(extra); err != nil {
		t.Fatal(err)
	}
	m.resumeSession(original.ID)
	messages, _, pins, _ := m.proc.Snapshot()
	if len(messages) != 0 || len(pins) != 0 || len(m.proc.ExtraDirs()) != 0 {
		t.Fatalf("child state leaked: messages=%d pins=%d roots=%d", len(messages), len(pins), len(m.proc.ExtraDirs()))
	}
}

// A terminal fork and a resume both reuse the same processor.
func TestBrowserDoesNotFollowChatLive(t *testing.T) {
	if os.Getenv("COOLCODE_BROWSER_TEST") != "1" {
		t.Skip("requires Playwright CLI and Chrome")
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<h1>Private page</h1>")
	}))
	defer page.Close()
	m := newTestModel(t)
	defer m.proc.Close()
	m.proc.SetConfirmHandlers(func(string) bool { return true }, nil)
	open := func() {
		t.Helper()
		if _, err := m.proc.Browse(t.Context(), tools.BrowserAction{Action: "navigate", URL: page.URL}); err != nil || !m.proc.BrowserActive() {
			t.Fatalf("open: %v", err)
		}
	}
	original := m.sessionID
	m.proc.Restore([]llm.Message{{Role: llm.RoleUser, Text: "Source"}}, "", nil)
	open()
	m.forkSession()
	if m.sessionID == original || m.proc.BrowserActive() {
		t.Fatal("fork inherited the page")
	}
	open()
	m.resumeSession(original)
	if m.sessionID != original || m.proc.BrowserActive() {
		t.Fatal("resume inherited the page")
	}
}
