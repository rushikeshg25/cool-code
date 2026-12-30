package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"charm.land/cvt"
	pty "github.com/aymanbagabas/go-pty"
)

// One user-operated shell per project in each window. This has no connection to the
// agent's tool dispatcher, conversation, saved sessions, or provider.
type terminalSession struct {
	name     string
	tty      pty.Pty
	cmd      *pty.Cmd
	done     chan struct{}
	exited   chan struct{}
	notify   func()
	dirty    atomic.Bool
	overflow atomic.Bool
	mu       sync.Mutex // protects emulator state, never held for PTY reads or writes
	vt       *cvt.Emulator
}

func localShell() (string, []string) {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), []string{"/D"}
	}
	if shell := os.Getenv("SHELL"); filepath.IsAbs(shell) {
		switch filepath.Base(shell) {
		case "zsh":
			return shell, []string{"-f", "-i"}
		case "bash":
			return shell, []string{"--noprofile", "--norc", "-i"}
		case "fish":
			return shell, []string{"--no-config", "-i"}
		}
	}
	return "/bin/sh", []string{"-i"}
}

func terminalEnv(root string) []string {
	// Don't forward provider credentials or shell startup hooks. Keep the
	// user's toolchain and a normal home directory for interactive programs.
	env := []string{"TERM=xterm-256color", "COLORTERM=truecolor", "HISTFILE=", "PWD=" + root}
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		switch strings.ToUpper(name) {
		case "HOME", "PATH", "USER", "LOGNAME", "LANG", "LC_ALL", "LC_CTYPE", "SHELL", "TMPDIR", "TMP", "TEMP", "GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "USERPROFILE", "SYSTEMROOT", "PATHEXT", "COMSPEC", "WINDIR", "APPDATA", "LOCALAPPDATA", "PROGRAMFILES", "PROGRAMFILES(X86)":
			env = append(env, item)
		}
	}
	return env
}

func startTerminal(root string, cols, rows int, notify func()) (*terminalSession, error) {
	if !filepath.IsAbs(root) {
		return nil, errors.New("open a project before starting a terminal")
	}
	path, args := localShell()
	if !filepath.IsAbs(path) {
		return nil, errors.New("cannot locate the system shell")
	}
	tty, err := pty.New()
	if err != nil {
		return nil, err
	}
	if err = tty.Resize(cols, rows); err != nil {
		tty.Close()
		return nil, err
	}
	cmd := tty.Command(path, args...)
	cmd.Dir, cmd.Env = root, terminalEnv(root)
	if err = cmd.Start(); err != nil {
		tty.Close()
		return nil, err
	}
	// Only the child should hold the slave. Otherwise its exit will not wake
	// an outstanding master read on Unix.
	if unix, ok := tty.(pty.UnixPty); ok {
		_ = unix.Slave().Close()
	}
	t := &terminalSession{name: filepath.Base(path), tty: tty, cmd: cmd, done: make(chan struct{}), exited: make(chan struct{}), notify: notify, vt: cvt.NewEmulator(cols, rows)}
	t.vt.SetScrollbackSize(2000)
	go t.run()
	return t, nil
}

func (t *terminalSession) invalidate() {
	if !t.dirty.Swap(true) && t.notify != nil {
		t.notify()
	}
}

func (t *terminalSession) run() {
	defer close(t.done)
	var wg sync.WaitGroup
	// The emulator emits keyboard input and automatic replies on a synchronous
	// pipe. Keep draining it even when a foreground process stops reading.
	input := make(chan []byte, 64)
	wg.Go(func() {
		defer close(input)
		buf := make([]byte, 4096)
		for {
			n, err := t.vt.Read(buf)
			if err != nil {
				return
			}
			select {
			case input <- append([]byte(nil), buf[:n]...):
			default:
				t.overflow.Store(true)
				t.invalidate()
			}
		}
	})
	wg.Go(func() {
		for data := range input {
			if _, err := t.tty.Write(data); err != nil {
				return
			}
		}
	})
	wg.Go(func() {
		buf := make([]byte, 16384)
		for {
			n, err := t.tty.Read(buf)
			if n > 0 {
				t.mu.Lock()
				_, _ = t.vt.Write(buf[:n])
				t.mu.Unlock()
				t.invalidate()
			}
			if err != nil {
				return
			}
		}
	})
	_ = t.cmd.Wait()
	close(t.exited)
	t.invalidate()
	_ = t.tty.Close()
	_ = t.vt.Close()
	wg.Wait()
}

func (t *terminalSession) running() bool {
	select {
	case <-t.exited:
		return false
	default:
		return true
	}
}

func (t *terminalSession) close() {
	if t == nil {
		return
	}
	// Descendants may still have the PTY open. Wait for our shell, and
	// let run finish draining the terminal off the UI thread.
	if t.running() {
		if err := t.cmd.Process.Kill(); err == nil {
			<-t.exited
		}
	}
}
