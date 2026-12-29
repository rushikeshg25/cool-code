package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
)

func BenchmarkRequestContext(b *testing.B) {
	root := b.TempDir()
	pin := filepath.Join(root, "source.go")
	if err := os.WriteFile(pin, []byte(strings.Repeat("// pinned source file\n", 1024)), 0600); err != nil {
		b.Fatal(err)
	}
	c := &contextManager{rootDir: root, maxTokens: 64000}
	c.pin(pin)
	for i := 0; i < 40; i++ {
		c.addUser("Check the pinned source.")
	}
	if !strings.Contains(c.buildSystem(), "// pinned source file") {
		b.Fatal("pin not loaded")
	}
	b.ReportAllocs()
	for b.Loop() {
		c.requestContext()
	}
}

func BenchmarkSummaryTranscript(b *testing.B) {
	c := &contextManager{}
	c.addUser("Use npm.")
	for i := 0; i < 4; i++ {
		c.addToolResult(llm.ToolCall{ID: "large", Name: "shell_command"}, strings.Repeat("x", 200000))
	}
	for i := 0; i < keepRecentMessages; i++ {
		c.addUser("recent")
	}
	b.ReportAllocs()
	for b.Loop() {
		c.summaryInput().transcript(summaryInputBudget)
	}
}
