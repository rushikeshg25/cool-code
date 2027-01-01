package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"charm.land/cvt"
	"gioui.org/io/key"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

func TestTerminalOutputScrollbackAndConceal(t *testing.T) {
	v := cvt.NewEmulator(36, 3)
	defer v.Close()
	v.SetScrollbackSize(8)
	_, _ = v.Write([]byte("first\r\nsecond\r\n\x1b[8mhidden\x1b[28mvisible\r\nthird\r\n"))
	text := terminalRows(v, -v.ScrollbackLen(), v.Height())
	if !strings.HasPrefix(text, "first\nsecond") || !strings.Contains(text, "visible") || strings.Contains(text, "hidden") || strings.Contains(terminalLines(v), "first") {
		t.Fatal(text)
	}
}

func TestSelectOutputOnce(t *testing.T) {
	w, b := testWorkspace(t)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		want := requests.Add(1) == 1
		if strings.Contains(string(data), "chosen failure") != want || strings.Contains(string(data), "untouched row") || strings.Contains(string(data), "hidden-value") {
			t.Error("wrong output in provider request")
		}
		out.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(out, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("COOLCODE_API_BASE_URL", srv.URL+"/v1")
	if err := w.run(t.Context(), request{action: "effort", value: "high"}, b); err != nil {
		t.Fatal(err)
	}
	s, press := keyboard(t)
	s.info = w.info()
	s.editor.SetText("Why?")
	s.receive(event{kind: "action-output", name: "Tests", failed: true, text: "untouched row\nchosen failure\npassword=hidden-value\nother FAILURE"})
	f := s.fileOverlay
	if !strings.Contains(f.path, "Failed") || strings.Contains(f.lines[2], "hidden-value") {
		t.Fatal("failure or redaction")
	}
	press(key.NameF10, 0)
	f.output.find.input.SetText("failure")
	press(key.NameF10, 0)
	press(key.NameReturn, 0)
	if !f.output.find.selected(3) {
		t.Fatal("find did not advance", f.output.find.matches)
	}
	press(key.NameReturn, key.ModShift)
	if !f.output.find.selected(1) {
		t.Fatal("find did not reverse")
	}
	s.selectLine(2, false)
	s.selectLine(3, true)
	press(key.NameF10, 0)
	s.buttons["attach-output"].Click()
	press(key.NameF10, 0)
	if s.overlayOpen() || s.extras.output == nil || s.busy() || requests.Load() != 0 || s.editor.Text() != "Why?" {
		t.Fatal("selection should only update the draft")
	}
	s.submit()
	if !s.extras.empty() {
		t.Fatal("attachment retained")
	}
	if err := w.run(t.Context(), s.current, b); err != nil {
		t.Fatal(err)
	}
	if err := w.run(t.Context(), request{action: "query", value: "next question", mailbox: &turnMailbox{}}, b); err != nil || requests.Load() != 2 {
		t.Fatal(err, requests.Load())
	}
}

func TestOutputLimitsAndDismissal(t *testing.T) {
	s, press := keyboard(t)
	s.showOutput("Terminal", strings.Repeat("x", tools.MaxSelectionBytes+1)+"\n"+strings.Repeat("z\n", 502), 0)
	for _, span := range []string{"", "1", "2-502", "2-9999"} {
		s.lineRange.SetText(span)
		if o, _ := s.outputSelection(s.fileOverlay); o != nil {
			t.Fatal("accepted invalid selection", span)
		}
	}
	press(key.NameF10, 0)
	press(key.NameEscape, 0)
	if s.overlayOpen() || !s.extras.empty() || s.busy() {
		t.Fatal("cancel did not discard snapshot")
	}
}

func TestConsoleSnapshotIsLocal(t *testing.T) {
	s, press := keyboard(t)
	s.browserActive = true
	s.show("Browser")
	s.receive(event{kind: "browserLog", name: "network", text: "unselected network"})
	press(key.NameF10, 0)
	if s.buttons["select-console"] != nil {
		t.Fatal("network logs became selectable")
	}
	s.receive(event{kind: "browserLog", name: "console", text: "console error"})
	press(key.NameF10, 0)
	if s.buttons["select-console"] == nil {
		t.Fatal("missing console selection")
	}
	s.buttons["select-console"].Click()
	press(key.NameF10, 0)
	s.web.log[0] = "changed"
	if f := s.fileOverlay; f == nil || len(f.lines) != 1 || f.lines[0] != "console error" || s.busy() {
		t.Fatal("unexpected refresh")
	}
}

func TestTerminalResizeKeepsTopLine(t *testing.T) {
	for _, limit := range []int{2000, 50} {
		v := cvt.NewEmulator(64, 28)
		defer v.Close()
		v.SetScrollbackSize(limit)
		for i := 1; i <= 300; i++ {
			fmt.Fprintf(v, "line %03d\r\n", i)
		}
		v.SetScrollOffset(27)
		top := func() string { return terminalRows(v, -v.ScrollOffset(), 1-v.ScrollOffset()) }
		original := top()
		for _, grid := range [][2]int{{64, 17}, {64, 28}, {47, 17}, {70, 30}, {64, 28}} {
			resizeTerminal(v, grid[0], grid[1])
			if got := top(); got != original {
				t.Fatalf("history %d, grid %v: viewport moved from %q to %q", limit, grid, original, got)
			}
		}
		v.SetScrollOffset(0)
		resizeTerminal(v, 40, 10)
		if v.ScrollOffset() != 0 {
			t.Fatal("resizing at bottom scrolled away from live output")
		}
	}
}

func TestTerminalResizeRewrapBelowReader(t *testing.T) {
	v := cvt.NewEmulator(70, 6)
	defer v.Close()
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(v, "entry %02d about a long build step with a lot of text\r\n", i)
	}
	v.SetScrollOffset(18)
	top := func() string { return terminalRows(v, -v.ScrollOffset(), 1-v.ScrollOffset()) }
	original := top()
	resizeTerminal(v, 30, 6)
	if !strings.HasPrefix(original, top()) || !strings.HasPrefix(top(), "entry ") {
		t.Fatalf("rewrap moved from %q to %q", original, top())
	}
	resizeTerminal(v, 70, 6)
	if got := top(); got != original {
		t.Fatalf("restoring width moved from %q to %q", original, got)
	}
}
