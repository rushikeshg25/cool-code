package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
)

func TestFocusedMap(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 650; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("irrelevant_%04d_example.go", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{".gitignore": "*excluded*", "zz_checkout.go": "package store\nfunc CompleteCheckout() { secretBody() }", "checkout_excluded.go": "func ExcludedFunction() {}", "checkout.env": "DONTSEND"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := newTestProcessor(t, root, nil)
	p.ctxMgr.addUser("repair checkout")
	s := p.ctxMgr.buildSystem()
	if !strings.Contains(s, "CompleteCheckout") || strings.Contains(s, "secretBody") || strings.Contains(s, "ExcludedFunction") || strings.Contains(s, "checkout_excluded.go") || len(s) > 25000 {
		t.Fatal("map missed symbol, leaked contents or exceeded budget")
	}
}

func TestMapStaysStableThroughReadsButSeesFileChanges(t *testing.T) {
	root := t.TempDir()
	c := &contextManager{rootDir: root, fileTree: "src/\n", index: []repoPath{{"first.go", "first.go"}, {"second.go", "second.go"}}}
	first, second := filepath.Join(root, "first.go"), filepath.Join(root, "second.go")
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(first, "func BeforeEdit(){}")
	write(second, "func Other(){}")
	c.addUser("first")
	initial := c.buildSystem()
	if !strings.Contains(initial, "BeforeEdit") || strings.Contains(initial, "Other") {
		t.Fatal("unexpected map")
	}
	call := toolCall("read", "read_file", map[string]any{"path": "second.go"})
	if !strings.Contains(ToolActivityLabel(root, call), "second.go") {
		t.Fatal("relative target missing from activity")
	}
	for range 13 {
		c.addAssistant(llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}})
		c.addToolResult(call, "ok")
		if c.buildSystem() != initial {
			t.Fatal("tool changed the system prefix")
		}
	}
	old, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	write(first, "func LatestEdit(){}")
	if err := os.Chtimes(first, old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	if sys := c.buildSystem(); !strings.Contains(sys, "LatestEdit") || strings.Contains(sys, "BeforeEdit") {
		t.Fatal("missed same-size edit")
	}
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.buildSystem(), "LatestEdit") {
		t.Fatal("deleted symbol reused")
	}
	c.addUser("continue")
	if !strings.Contains(c.buildSystem(), "Other") {
		t.Fatal("recent path missing next turn")
	}
	c.restore([]llm.Message{{Role: llm.RoleUser, Text: "first"}}, "", nil)
	if strings.Contains(c.buildSystem(), "Other") {
		t.Fatal("restored conversation reused old map")
	}
	c.refreshTree()
	if strings.Contains(c.buildSystem(), "first.go") {
		t.Fatal("tree refresh kept old path")
	}
}
