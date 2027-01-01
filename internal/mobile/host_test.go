package mobile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/rushikeshg25/cool-code/internal/config"
)

func TestPrivateListener(t *testing.T) {
	for _, addr := range []string{":0", "0.0.0.0:0", "[::]:0", "example.org:443", "8.8.8.8:80"} {
		if h, _, err := Listen(t.TempDir(), addr, "CLI"); err == nil {
			h.Close()
			t.Fatalf("accepted %s", addr)
		}
	}
}

func TestPairStreamReconnectRevoke(t *testing.T) {
	h, code, err := Listen(t.TempDir(), "127.0.0.1:0", "Desktop")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	parts := strings.Split(code, "|")
	cert, err := x509.ParseCertificate(h.http.TLSConfig.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pin := sha256.Sum256(cert.Raw)
	if parts[0] != "cc1" || parts[2] != base64.RawURLEncoding.EncodeToString(pin[:]) {
		t.Fatal("incorrect pin")
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13}}}
	defer client.CloseIdleConnections()
	post := func(path, token, origin string, want int, a Action) string {
		t.Helper()
		data, _ := json.Marshal(a)
		req, _ := http.NewRequest("POST", "https://"+parts[1]+path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+token)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s got %d, wanted %d", path, resp.StatusCode, want)
		}
		var result struct{ Token string }
		if want == 200 && path == "/pair" {
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || result.Token == "" {
				t.Fatal("no token")
			}
		}
		return result.Token
	}
	post("/action", "", "", 401, Action{})
	post("/pair", parts[3], "https://example.com", 403, Action{})
	post("/pair", "wrong", "", 403, Action{})
	token := post("/pair", parts[3], "", 200, Action{})
	post("/pair", parts[3], "", 403, Action{})
	h.Reset("abc", nil)
	h.Begin()
	h.Post("user", "Fix the bug")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dial := func() *websocket.Conn {
		c, _, err := websocket.Dial(ctx, "wss://"+parts[1]+"/live", &websocket.DialOptions{HTTPClient: client, HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	read := func(c *websocket.Conn) State {
		var s State
		if err := wsjson.Read(ctx, c, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	c := dial()
	if s := read(c); !s.Reset || !s.Busy || len(s.Rows) != 1 {
		t.Fatal("initial snapshot")
	}
	h.Post("delta", "working")
	if s := read(c); s.Reset || s.Stream != "working" || len(s.Rows) != 0 {
		t.Fatal("resent history")
	}
	h.Post("delta", " on it")
	if s := read(c); !s.AppendStream || s.Stream != " on it" {
		t.Fatal("resent partial reply")
	}
	c.CloseNow()
	h.Ask("approval", "run tests", "go test ./...", nil)
	c = dial()
	defer c.CloseNow()
	s := read(c)
	if !s.Reset || s.Prompt == nil || !s.Busy || s.AppendStream || s.Stream != "working on it" {
		t.Fatal("disconnect lost approval")
	}
	a := Action{Op: "approve", Session: s.Session, Turn: s.Turn, Prompt: s.Prompt.ID}
	go func() {
		for range 2 {
			select {
			case req := <-h.Requests():
				err := h.Check(req)
				if err == nil {
					h.Dismiss()
					h.Ask("approval", "other command", "", nil)
				}
				req.Finish(err)
			case <-ctx.Done():
				return
			}
		}
	}()
	post("/action", token, "", 200, a)
	post("/action", token, "", 409, a)
	post("/revoke", token, "", 204, Action{})
	post("/action", token, "", 403, a)
}

func TestProjectScope(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	for name, text := range map[string]string{"ok.go": "hello", ".gitignore": "ignored.txt\n", "ignored.txt": "private", ".hidden": "private"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHost(root, "CLI")
	defer h.Close()
	h.Reset("id", nil)
	h.Configure(config.LLM{}, func(string) string { return "" })
	s, _ := h.snapshot(0)
	call := func(op, arg string) (any, error) {
		return h.execute(t.Context(), Action{Session: s.Session, Turn: s.Turn, Op: op, Value: arg})
	}
	for _, path := range []string{"../outside", "ignored.txt", ".hidden", "/etc/passwd"} {
		if _, err := call("read", path); err == nil {
			t.Fatalf("allowed %q", path)
		}
	}
	for _, op := range []string{"read", "files"} {
		v, err := call(op, "ok.go")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(v)
		if !bytes.Contains(b, []byte(map[string]string{"files": "ok.go", "read": "hello"}[op])) {
			t.Fatalf("unexpected %s: %s", op, b)
		}
	}
	h.Configure(config.LLM{}, func(string) string { return "ask" })
	if _, err := call("read", "ok.go"); err == nil {
		t.Fatal("bypassed tool rule")
	}
	h.Begin()
	if _, err := call("send", "too late"); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
}
func TestSessionBoundaries(t *testing.T) {
	h := newHost(t.TempDir(), "Service")
	defer h.Close()
	h.Reset("old", nil)
	for range 100 {
		h.Post("user", "old")
	}
	old, _ := h.snapshot(0)
	if len(old.Rows) != 80 {
		t.Fatal("history limit")
	}
	h.Reset("new", []Row{{"assistant", "new"}})
	s, _ := h.snapshot(old.Cursor)
	if !s.Reset || len(s.Rows) != 1 || s.Rows[0].Text != "new" {
		t.Fatal("leaked prior transcript")
	}
	h.Begin()
	h.Ask("approval", "run", strings.Repeat("a", 17000), nil)
	s, _ = h.snapshot(0)
	req := &Request{ctx: t.Context(), Action: Action{Op: "approve", Session: "new", Turn: s.Turn, Prompt: s.Prompt.ID}}
	if h.Check(req) == nil {
		t.Fatal("accepted truncated approval")
	}
	req.Op = "send"
	req.Value = "/yolo"
	if h.Check(req) == nil {
		t.Fatal("accepted local command")
	}
	h.End("Done")
	req.Value = "late message"
	if h.Check(req) == nil {
		t.Fatal("accepted stale action")
	}
}
func BenchmarkMobileIncremental(b *testing.B) {
	h := newHost(".", "Service")
	defer h.Close()
	h.Reset("chat", nil)
	for range 80 {
		h.Post("assistant", strings.Repeat("x", 1024))
	}
	h.Begin()
	h.Post("delta", strings.Repeat("a", 512))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		s, _ := h.snapshot(h.next)
		data, _ := json.Marshal(s)
		b.ReportMetric(float64(len(data)), "bytes/frame")
	}
}
