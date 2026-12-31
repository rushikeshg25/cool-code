package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

func BenchmarkFocusedMap(b *testing.B) {
	root := b.TempDir()
	c := &contextManager{rootDir: root, cfg: config.Default(), fileTree: "src/\n"}
	for i := 0; i < 20000; i++ {
		name := fmt.Sprintf("item_%05d.go", i)
		if i < 16 {
			name = "checkout_" + name
			if err := os.WriteFile(filepath.Join(root, name), []byte(strings.Repeat("// order state\n", 1000)+"func CompleteCheckout() {}\n"), 0600); err != nil {
				b.Fatal(err)
			}
		}
		c.index = append(c.index, repoPath{name, name})
	}
	c.addUser("Inspect checkout order state and report the result")
	b.ReportAllocs()
	for b.Loop() {
		sys, _ := c.requestContext()
		if strings.Count(sys, "CompleteCheckout") != 16 {
			b.Fatal("map lost symbols")
		}
	}
}

func BenchmarkToolBudget(b *testing.B) {
	p := &Processor{cfg: config.Default(), ctxMgr: &contextManager{maxTokens: 64000}}
	p.buildToolDefs()
	p.ctxMgr.addUser("explain the code")
	b.ReportAllocs()
	for b.Loop() {
		if p.RequestBudget().ToolCount == 0 {
			b.Fatal("no tools")
		}
	}
}

func BenchmarkRepeatReads(b *testing.B) {
	c := &contextManager{}
	c.addUser("check again")
	for i := 0; i < 8; i++ {
		call := toolCall(fmt.Sprint(i), "read_file", map[string]any{"absolutePath": "/project/source.go"})
		c.addAssistant(llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}})
		c.addToolResult(call, strings.Repeat("line of code\n", 1024))
	}
	var size int
	b.ReportAllocs()
	for b.Loop() {
		req := llm.Request{Messages: c.snapshotMessages()}
		size = trimReads(&req, 64000)
	}
	b.ReportMetric(float64(size), "estimated-tokens/op")
}

func BenchmarkExplorerBatch(b *testing.B) {
	root := b.TempDir()
	f := &fakeProvider{}
	p := &Processor{cfg: config.Default(), provider: f, ctxMgr: &contextManager{maxTokens: 64000}, rootDir: root, toolCtx: tools.Context{RootDir: root}}
	p.buildToolDefs()
	// Simulate fixed per-result latency without a network or model.
	p.toolCtx.OnGrepMatch = func(string, int, string) { time.Sleep(5 * time.Millisecond) }
	var calls []llm.ToolCall
	for i := 0; i < 8; i++ {
		path := filepath.Join(root, fmt.Sprint(i))
		if err := os.WriteFile(path, []byte("hit"), 0600); err != nil {
			b.Fatal(err)
		}
		calls = append(calls, toolCall(fmt.Sprint(i), "grep", map[string]any{"pattern": "hit", "path": path}))
	}
	f.responses = []llm.Message{{Role: llm.RoleAssistant, ToolCalls: calls}}
	b.ReportAllocs()
	for b.Loop() {
		f.calls = 0
		if _, err := p.runSubagent(b.Context(), "search", func(string) {}); err != nil {
			b.Fatal(err)
		}
		if len(f.lastReq.Messages) != 10 || f.lastReq.Messages[9].Failed {
			b.Fatal("batch lost results")
		}
	}
}
