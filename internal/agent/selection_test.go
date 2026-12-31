package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/tools"
)

func TestLineSelectionOneRequest(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	file := filepath.Join(root, "hello  world.go")
	original := "omitAbove\r\n世界\r\nβeta\r\nomitBelow\r\n"
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	fake := &fakeProvider{}
	p := newTestProcessor(t, root, fake)
	line, err := p.SelectLines(t.Context(), "@hello  world.go#2-3")
	if err != nil || line.Text != "世界\nβeta" {
		t.Fatal(line, err)
	}
	selections := []tools.LineSelection{line}
	extra, err := p.VerifySelections(t.Context(), selections)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.ProcessWithContext(t.Context(), "explain", nil, extra); err != nil {
		t.Fatal(err)
	}
	text := fmt.Sprint(fake.lastReq.Messages)
	if fake.calls != 1 || !strings.Contains(text, line.Text) || strings.Contains(text, "omitAbove") || strings.Contains(text, "omitBelow") || len(p.PinnedFiles()) != 0 {
		t.Fatal(fake.calls, text)
	}
	if _, err = p.ProcessQuery(t.Context(), "again", nil); err != nil || strings.Contains(fmt.Sprint(fake.lastReq.Messages), "世界") {
		t.Fatal("selection persisted", err)
	}
	p.Permissions([]string{"deny", "open_file_at"})
	if _, err = p.VerifySelections(t.Context(), selections); err == nil {
		t.Fatal("new permission ignored")
	}
	p.Permissions([]string{"reset", "read_file"})
	p.Permissions([]string{"reset", "open_file_at"})
	if err = os.WriteFile(file, []byte(original+"changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = p.VerifySelections(t.Context(), selections); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.go\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = p.SelectLines(t.Context(), line.Reference()); err == nil {
		t.Fatal("ignored file selected")
	}
}

func TestLineSelectionRejected(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	p := newTestProcessor(t, root, &fakeProvider{})
	for path, data := range map[string]string{"text": "ok\n", "binary": "ok\n\x00", ".env": "secret", "large": strings.Repeat("a", 8193)} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, ".env"), filepath.Join(root, "alias")); err != nil {
		t.Log(err)
	}
	for _, ref := range []string{"text", "@text#0-1", "@text#2-1", "@text#1-2", "@missing#1", "@binary#1", "@.env#1", "@alias#1", "@large#1", "@../text#1"} {
		if _, err := p.SelectLines(t.Context(), ref); err == nil {
			t.Errorf("accepted %s", ref)
		}
	}
}
