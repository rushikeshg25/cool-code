package main

import (
	"image"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	gioevent "gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/op"
)

func TestDockWidths(t *testing.T) {
	d := toolDock{}
	if n := d.left(1000, 340); n != 520 {
		t.Fatal(n)
	}
	d.fraction = .8
	if n := d.left(900, 340); n != 560 {
		t.Fatal(n)
	}
	if n := d.left(2000, 340); n != 1600 {
		t.Fatal("resize forgot the chosen ratio")
	}
}

func TestDockKeepsChatAndDraft(t *testing.T) {
	s, press := keyboard(t)
	s.connected = true
	s.editor.SetText("test the form")
	press("B", key.ModShortcut|key.ModShift)
	if !s.split || s.panel != "Browser" {
		t.Fatal("browser did not dock")
	}
	s.buttons["dock-expand"].Click()
	press(key.NameF10, 0)
	if s.split || s.panel != "Browser" {
		t.Fatal("did not expand")
	}
	s.buttons["dock-expand"].Click()
	press(key.NameF10, 0)
	press("L", key.ModShortcut)
	if !s.split || s.editor.Text() != "test the form" {
		t.Fatal("lost panel or draft")
	}
	press(key.NameReturn, 0)
	if !s.busy() || s.current.action != "query" || !s.split || s.panel != "Browser" {
		t.Fatalf("send closed the browser: %q split %t", s.panel, s.split)
	}
	press("B", key.ModShortcut|key.ModShift)
	if s.panel != "" || !s.busy() || s.stopping {
		t.Fatal("hide cancelled the agent")
	}
}

func TestNarrowDock(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(600, 520))
	s.editor.SetText("draft")
	press("B", key.ModShortcut|key.ModShift)
	if s.split || s.panel != "Browser" || s.buttons["dock-expand"] != nil {
		t.Fatal("expected full width browser")
	}
	press(key.NameEscape, 0)
	if s.panel != "" || s.editor.Text() != "draft" {
		t.Fatal("lost draft")
	}
}

func waitTerminalText(t *testing.T, session *terminalSession, want string) {
	t.Helper()
	until := time.Now().Add(4 * time.Second)
	for {
		session.mu.Lock()
		body := terminalLines(session.vt)
		session.mu.Unlock()
		if strings.Contains(body, want) {
			return
		}
		if time.Now().After(until) {
			t.Fatalf("missing %q in %q", want, body)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestLocalShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("COOLCODE_API_KEY", "must-stay-private")
	root := t.TempDir()
	session, err := startTerminal(root, 100, 7, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.close()
	send := func(text string) { session.mu.Lock(); defer session.mu.Unlock(); session.vt.SendText(text + "\r") }
	send("pwd; echo KEY=$COOLCODE_API_KEY:")
	waitTerminalText(t, session, root)
	waitTerminalText(t, session, "KEY=:")
	send("cd ..; pwd; stty size")
	waitTerminalText(t, session, "7 100")
	send("seq 1 30; echo END-$((1+1))")
	waitTerminalText(t, session, "END-2")
	session.mu.Lock()
	session.vt.SetScrollOffset(8)
	view := terminalLines(session.vt)
	session.mu.Unlock()
	if !strings.Contains(view, "20") {
		t.Fatalf("could not scroll: %q", view)
	}
	send("exit")
	select {
	case <-session.done:
	case <-time.After(3 * time.Second):
		t.Fatal("terminal didn't exit")
	}
}

func TestTerminalEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	t.Setenv("SHELL", "/bin/sh")
	session, err := startTerminal(t.TempDir(), 50, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	session.mu.Lock()
	session.vt.SendText("sleep 10\r")
	session.mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	go session.close()
	select {
	case <-session.done:
	case <-time.After(2 * time.Second):
		t.Fatal("End shell hung with a foreground process")
	}
}

func TestDockDrag(t *testing.T) {
	var router input.Router
	var ops op.Ops
	var d toolDock
	frame := func() {
		ops.Reset()
		d.update(C{Ops: &ops, Source: router.Source()}, 1000, 340)
		gioevent.Op(&ops, &d)
		router.Frame(&ops)
	}
	frame()
	drag := func(kind pointer.Kind, x float32, buttons pointer.Buttons) {
		router.Queue(pointer.Event{Kind: kind, Position: f32.Pt(x, 40), Buttons: buttons})
		frame()
	}
	drag(pointer.Press, 526, pointer.ButtonPrimary)
	drag(pointer.Move, 400, pointer.ButtonPrimary)
	if !d.dragging || d.left(1000, 340) != 394 {
		t.Fatalf("lost pointer offset: %+v", d)
	}
	drag(pointer.Move, 900, pointer.ButtonPrimary)
	drag(pointer.Release, 900, 0)
	if d.dragging || d.left(1000, 340) != 660 {
		t.Fatalf("expected minimum width on release: %+v", d)
	}
}

func TestTerminalClipboard(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Setenv("SHELL", "/bin/sh")
	}
	var router input.Router
	s, press := keyboardRouter(t, image.Pt(1200, 800), 1, &router)
	s.connected, s.root = true, t.TempDir()
	t.Cleanup(s.terminal.close)
	s.editor.SetText("keep draft")
	press("`", key.ModShortcut)
	paste := func(text string) {
		t.Helper()
		press("V", key.ModShortcut|key.ModShift)
		if !router.ClipboardRequested() {
			t.Fatal("terminal did not request clipboard text")
		}
		router.WakeupTime() // Ignore any wakeup from the shortcut itself.
		router.Queue(transfer.DataEvent{Type: "application/text", Open: func() io.ReadCloser {
			return io.NopCloser(strings.NewReader(text))
		}})
		press(key.NameF10, 0)
	}
	paste("echo one\necho two")
	if !strings.Contains(s.terminal.problem, "single line") {
		t.Fatalf("missing multiline paste warning: %q", s.terminal.problem)
	}
	if _, ok := router.WakeupTime(); !ok {
		t.Fatal("paste warning needs a frame without additional input")
	}
	paste("echo clipboard-test")
	waitTerminalText(t, s.terminal.session, "clipboard-test")
	if s.terminal.problem != "" || s.editor.Text() != "keep draft" {
		t.Fatalf("valid paste failed or changed chat: %q %q", s.terminal.problem, s.editor.Text())
	}
}

func TestDockTerminalFocusAndLifetime(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Setenv("SHELL", "/bin/sh")
	}
	s, press := keyboard(t)
	s.connected, s.root = true, t.TempDir()
	t.Cleanup(s.terminal.close)
	s.editor.SetText("my draft")
	press("`", key.ModShortcut)
	shell := s.terminal.session
	if s.panel != "Terminal" || shell == nil || !shell.running() {
		t.Fatalf("terminal did not start: %s", s.terminal.problem)
	}
	press(key.NameReturn, 0)
	if s.editor.Text() != "my draft" || s.busy() {
		t.Fatal("terminal enter submitted the draft")
	}
	s.buttons["dock-browser"].Click()
	press(key.NameF10, 0)
	if s.panel != "Browser" || !shell.running() {
		t.Fatal("browser tab stopped the shell")
	}
	s.buttons["dock-terminal"].Click()
	press(key.NameF10, 0)
	press("L", key.ModShortcut)
	press(key.NameReturn, 0)
	if !s.busy() || s.current.action != "query" || !s.split || s.panel != "Terminal" {
		t.Fatalf("send while docked failed: %s %s", s.panel, s.current.action)
	}
	s.buttons["dock-hide"].Click()
	press(key.NameF10, 0)
	if s.panel != "" || s.stopping || !shell.running() {
		t.Fatal("hide should leave both the turn and shell running")
	}
	press("`", key.ModShortcut)
	if s.panel != "Terminal" || s.terminal.session != shell {
		t.Fatal("reopening replaced the shell")
	}
}

func TestHideDockDoesNotCancelNavigation(t *testing.T) {
	s, _ := keyboard(t)
	s.show("Browser")
	s.startForm(request{action: "browser"})
	s.show("")
	if !s.busy() || s.stopping || s.panel != "" {
		t.Fatal("hiding the browser interrupted a page action")
	}
}
