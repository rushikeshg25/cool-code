package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrintPromptPrefersArguments(t *testing.T) {
	got, err := printPrompt([]string{"list", "the", "go", "files"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "list the go files" {
		t.Errorf("printPrompt = %q", got)
	}
}

// TestPrintPromptReadsPipedStdin covers the plumbing that did not exist at all
// before: the binary had no non-interactive flag and never read stdin, so
// nothing could script or CI the agent.
func TestPrintPromptReadsPipedStdin(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "prompt")
	if err := os.WriteFile(path, []byte("summarize the repo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	prev := os.Stdin
	os.Stdin = f
	t.Cleanup(func() { os.Stdin = prev })

	got, err := printPrompt(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "summarize the repo\n" {
		t.Errorf("printPrompt from stdin = %q", got)
	}
}

// TestPrintReporterKeepsStdoutClean checks that progress goes to stderr, so
// the result on stdout stays pipeable.
func TestPrintReporterKeepsStdoutClean(t *testing.T) {
	var buf writerRecorder
	r := &printReporter{verbose: true, out: &buf}
	r.Tool("read_file", "Reading main.go", false)
	r.Tool("shell_command", "Command failed", true)

	if len(r.tools) != 2 {
		t.Errorf("tools recorded = %v", r.tools)
	}
	if !strings.Contains(buf.String(), "read_file") || !strings.Contains(buf.String(), "✗") {
		t.Errorf("reporter output = %q", buf.String())
	}

	quiet := &printReporter{verbose: false, out: &writerRecorder{}}
	quiet.Tool("read_file", "Reading main.go", false)
	if len(quiet.tools) != 1 {
		t.Error("quiet reporter should still record tool names for --json")
	}
}

type writerRecorder struct{ b []byte }

func (w *writerRecorder) Write(p []byte) (int, error) {
	w.b = append(w.b, p...)
	return len(p), nil
}
func (w *writerRecorder) String() string { return string(w.b) }

func TestPrintRejectsRetiredModeCommandsBeforeProviderSetup(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GOOGLE_GENERATIVE_AI_API_KEY", "")
	t.Setenv("COOLCODE_API_KEY", "")
	for _, input := range []string{"/plan inspect", "  /ASK", "/agent", "/impl", "/mode plan"} {
		if err := runPrint(rootFlags{print: true}, []string{input}); err == nil || !strings.Contains(err.Error(), "removed") {
			t.Errorf("%q was not rejected locally: %v", input, err)
		}
	}
}
