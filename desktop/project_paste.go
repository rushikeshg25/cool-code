package main

import (
	"context"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/io/transfer"
	"gioui.org/op"
)

// A read belongs to one opening of the picker. Never deliver a late response
// to another dialog or the chat behind it.
type projectPaste struct {
	done     chan string
	deadline time.Time
	cancel   context.CancelFunc
}

func (s *screen) cancelProjectPaste() {
	if p := s.paste; p != nil && p.cancel != nil {
		p.cancel()
	}
	s.paste = nil
}

func (s *screen) requestProjectPaste(g C) {
	s.focus = &s.path
	if s.paste != nil {
		return
	}
	p := &projectPaste{deadline: g.Now.Add(2 * time.Second)}
	s.paste = p
	// Gio 0.10.3 can leave a Wayland read pending indefinitely after a
	// non-text selection. Read a fresh offer on each explicit paste instead.
	if runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != "" && os.Getenv("XDG_SESSION_TYPE") != "x11" {
		if path, err := exec.LookPath("wl-paste"); err == nil {
			ctx, cancel := context.WithTimeout(s.lifetime, 2*time.Second)
			p.cancel = cancel
			p.done = make(chan string, 1)
			notify := s.invalidate
			go func() {
				defer cancel()
				p.done <- waylandProjectText(ctx, path)
				if notify != nil {
					notify()
				}
			}()
			return
		}
	}
	g.Execute(clipboard.ReadCmd{Tag: p})
	g.Execute(op.InvalidateCmd{At: p.deadline})
}

func waylandProjectText(ctx context.Context, path string) string {
	cmd := exec.CommandContext(ctx, path, "--no-newline", "--type", "text")
	cmd.Env = []string{"WAYLAND_DISPLAY=" + os.Getenv("WAYLAND_DISPLAY"), "XDG_RUNTIME_DIR=" + os.Getenv("XDG_RUNTIME_DIR")}
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return ""
	}
	text := readProjectText(out)
	out.Close()
	if cmd.Wait() != nil {
		return ""
	}
	return text
}

func readProjectText(r io.Reader) string {
	const limit = 64 << 10
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(b) > limit || !utf8.Valid(b) {
		return ""
	}
	text := strings.TrimRight(string(b), "\r\n")
	// File managers may supply a local file URI with escaped spaces.
	if strings.HasPrefix(text, "file://") {
		u, err := url.Parse(text)
		if err != nil || u.User != nil || u.Host != "" && u.Host != "localhost" || u.RawQuery != "" || u.Fragment != "" {
			return ""
		}
		text = u.Path
		if runtime.GOOS == "windows" {
			text = strings.TrimPrefix(text, "/")
		}
		text = filepath.FromSlash(text)
		if !filepath.IsAbs(text) {
			return ""
		}
	}
	if strings.IndexFunc(text, unicode.IsControl) >= 0 {
		return ""
	}
	return text
}

func (s *screen) updateProjectPaste(g C) {
	for {
		ev, ok := g.Event(key.Filter{Name: "V", Required: key.ModShortcut, Optional: key.ModShift})
		if !ok {
			break
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press {
			s.requestProjectPaste(g)
		}
	}
	p := s.paste
	if p == nil {
		return
	}
	var text string
	if p.done != nil {
		select {
		case text = <-p.done:
		default:
			return
		}
	} else if ev, ok := g.Event(transfer.TargetFilter{Target: p, Type: "application/text"}); ok {
		data, ok := ev.(transfer.DataEvent)
		if !ok {
			return
		}
		r := data.Open()
		text = readProjectText(r)
		r.Close()
	} else if g.Now.Before(p.deadline) {
		return
	}
	s.cancelProjectPaste()
	if text == "" {
		s.pageError = "Copy one folder path as text, then paste again."
		return
	}
	s.path.Insert(text)
	s.pageError = ""
}
