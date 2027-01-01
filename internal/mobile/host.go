// Package mobile exposes one explicitly shared Cool-Code workspace. The UI
// remains the sole owner of the processor, its queue and approval callbacks.
package mobile

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/skip2/go-qrcode"
)

type Host struct {
	mu             sync.Mutex
	root           string
	ticket, device string
	until          time.Time
	http           *http.Server
	ctx            context.Context
	stop           context.CancelFunc
	input          chan *Request
	state          State
	next           int64
	stream         strings.Builder
	changed        chan struct{}
	inspect        chan struct{}
	cfg            config.LLM
	blocked        map[string]bool
	models         []llm.ModelInfo
}

func secret() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// Listen only on a specific local address. Each launch gets its own identity,
// pairing capability and device token. No credential goes in a URL or log.
func Listen(root, address, kind string) (*Host, string, error) {
	a, err := netip.ParseAddrPort(address)
	if err != nil || a.Addr().Zone() != "" || (!a.Addr().IsPrivate() && !a.Addr().IsLoopback() && !netip.MustParsePrefix("100.64.0.0/10").Contains(a.Addr())) {
		return nil, "", errors.New("use a loopback, private LAN or Tailscale IP and port")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-24 * time.Hour), NotAfter: now.AddDate(1, 0, 0), IPAddresses: []net.IP{a.Addr().AsSlice()}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, "", err
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, "", err
	}
	h := newHost(root, kind)
	h.http = &http.Server{Handler: http.HandlerFunc(h.serve), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 50 * time.Second, MaxHeaderBytes: 8192, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}}
	pin := sha256.Sum256(der)
	code := "cc1|" + listener.Addr().String() + "|" + base64.RawURLEncoding.EncodeToString(pin[:]) + "|" + h.ticket
	go func() { _ = h.http.ServeTLS(listener, "", ""); h.stop() }()
	return h, code, nil
}

func newHost(root, kind string) *Host {
	ctx, stop := context.WithCancel(context.Background())
	return &Host{root: root, ctx: ctx, stop: stop, ticket: secret(), until: time.Now().Add(5 * time.Minute), input: make(chan *Request), changed: make(chan struct{}), inspect: make(chan struct{}, 2), state: State{Project: clean(filepath.Base(root)), Kind: kind, Status: "Ready"}}
}

func PrintPairing(w io.Writer, code string) {
	fmt.Fprintln(w, "Cool-Code Mobile · Private invitation · one use · expires in 5 minutes")
	if qr, err := qrcode.New(code, qrcode.Medium); err == nil {
		fmt.Fprintln(w, qr.ToSmallString(false))
	}
	fmt.Fprintln(w, code)
	fmt.Fprintln(w, "Keep this code private. Stop this process to revoke access.")
}
func (h *Host) Close() {
	h.stop()
	if h.http != nil {
		_ = h.http.Close()
	}
}
func (h *Host) Requests() <-chan *Request { return h.input }
func (h *Host) Done() <-chan struct{}     { return h.ctx.Done() }

func (h *Host) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if r.TLS == nil || r.Header.Get("Origin") != "" || h.ctx.Err() != nil {
		w.WriteHeader(403)
		return
	}
	auth := r.Header.Get("Authorization")
	h.mu.Lock()
	if r.Method == "POST" && r.URL.Path == "/pair" {
		defer h.mu.Unlock()
		if h.ticket == "" || time.Now().After(h.until) || !matches(auth, h.ticket) {
			w.WriteHeader(403)
			return
		}
		h.ticket = ""
		h.device = secret()
		_ = json.NewEncoder(w).Encode(map[string]string{"token": h.device, "project": h.state.Project, "kind": h.state.Kind})
		return
	}
	ok := h.device != "" && matches(auth, h.device)
	h.mu.Unlock()
	if !ok {
		w.WriteHeader(401)
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/live":
		h.live(w, r)
	case r.Method == "POST" && r.URL.Path == "/revoke":
		h.mu.Lock()
		h.device = ""
		h.mu.Unlock()
		w.WriteHeader(204)
		h.stop()
	case r.Method == "POST" && r.URL.Path == "/action":
		var a Action
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&a) != nil || dec.Decode(new(any)) != io.EOF {
			w.WriteHeader(400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		result, err := h.execute(ctx, a)
		if err != nil {
			w.WriteHeader(409)
			result = map[string]string{"error": clean(err.Error())}
		}
		_ = json.NewEncoder(w).Encode(result)
	default:
		w.WriteHeader(404)
	}
}

func matches(auth, token string) bool {
	return subtle.ConstantTimeCompare([]byte(auth), []byte("Bearer "+token)) == 1
}

// Only send rows added since the last successful write. Reconnects receive
// a bounded, authoritative snapshot including any still-pending approval.
func (h *Host) live(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := c.CloseRead(h.ctx)
	var cursor int64
	var previous string
	for {
		state, changed := h.snapshot(cursor)
		// Append only when the sanitized prefix is unchanged. Redaction, retries
		// and reconnects may rewrite the stream and must replace it in full.
		full := state.Stream
		if !state.Reset && previous != "" && strings.HasPrefix(full, previous) {
			state.AppendStream = true
			state.Stream = full[len(previous):]
		}
		previous = full
		send, cancel := context.WithTimeout(ctx, 6*time.Second)
		err = wsjson.Write(send, c, state)
		cancel()
		if err != nil {
			return
		}
		cursor = state.Cursor
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(90 * time.Millisecond):
		}
	}
}
