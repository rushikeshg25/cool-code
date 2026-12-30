package tools

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

const (
	streamLimit  = 256 << 10
	previewLimit = 24000
	outputBudget = 4 << 20
)

// Capture head and rolling tail in fixed space, before the child exits.
// Internal enumeration commands still require complete NUL-delimited data.
type capture struct {
	head, tail []byte
	next       int
	total      int64
}

func (c *capture) Write(p []byte) (int, error) {
	n := len(p)
	c.total += int64(n)
	const half = streamLimit / 2
	take := min(half-len(c.head), n)
	c.head = append(c.head, p[:take]...)
	p = p[take:]
	if len(p) > 0 {
		if c.tail == nil {
			c.tail = make([]byte, half)
		}
		for len(p) > 0 {
			count := copy(c.tail[c.next:], p)
			p = p[count:]
			c.next = (c.next + count) % half
		}
	}
	return n, nil
}
func (c *capture) text() (string, bool) {
	if c.total <= streamLimit {
		return string(c.head) + string(c.tail[:c.total-int64(len(c.head))]), false
	}
	// Omit cut lines so secrets cannot be split from their labels.
	h := c.head[:bytes.LastIndexByte(c.head, '\n')+1]
	t := append(bytes.Clone(c.tail[c.next:]), c.tail[:c.next]...)
	_, t, _ = bytes.Cut(t, []byte{'\n'})
	// A private-key block can itself span the omitted region.
	if i := bytes.LastIndex(h, []byte("-----BEGIN ")); i >= 0 && bytes.Contains(h[i:], []byte("PRIVATE KEY-----")) && !bytes.Contains(h[i:], []byte("-----END ")) {
		h = h[:i]
	}
	if i := bytes.Index(t, []byte("-----END ")); i >= 0 && bytes.Contains(t[i:], []byte("PRIVATE KEY-----")) && !bytes.Contains(t[:i], []byte("-----BEGIN ")) {
		_, t, _ = bytes.Cut(t[i:], []byte{'\n'})
	}
	return string(h) + "[... output gap: capture limit ...]\n" + string(t), true
}

type retained struct {
	id, out, err string
	gap          bool
}
type OutputStore struct {
	mu      sync.Mutex
	entries []retained
	size    int
}

func (s *OutputStore) Clear() {
	if s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.entries = nil
		s.size = 0
	}
}
func (s *OutputStore) put(out, err string, gap bool) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := retained{uuid.NewString(), out, err, gap}
	s.entries = append(s.entries, entry)
	s.size += len(out) + len(err)
	for s.size > outputBudget || len(s.entries) > 64 {
		s.size -= len(s.entries[0].out) + len(s.entries[0].err)
		s.entries[0] = retained{}
		s.entries = s.entries[1:]
	}
	return entry.id
}
func (s *OutputStore) get(id string) (retained, bool) {
	if s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, v := range s.entries {
			if id == v.id {
				return v, true
			}
		}
	}
	return retained{}, false
}

func preview(s string) string {
	if len(s) <= previewLimit {
		return s
	}
	const part = previewLimit/2 - 32
	start := len(s) - part
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return truncateRunes(s, part) + "\n[... preview omitted ...]\n" + s[start:]
}

var readOutputTool = Tool{Name: "read_tool_output", ReadOnly: true,
	Description: "Page or search retained, redacted command output by session ID. Offsets are bytes in retained text. Gaps cannot be recovered.",
	Schema:      obj(map[string]any{"id": strProp("output_id from a command."), "stream": strProp("stdout (default) or stderr."), "offset": numProp("Byte offset, initially 0."), "search": strProp("Optional literal text."), "limit": numProp("Page bytes, 4096 default, 12000 maximum.")}, "id"),
	Execute: func(ctx Context, args json.RawMessage) types.ToolResult {
		var a struct {
			ID, Stream, Search string
			Offset, Limit      int
		}
		d := json.NewDecoder(bytes.NewReader(args))
		d.DisallowUnknownFields()
		if d.Decode(&a) != nil || a.Offset < 0 || a.Limit < 0 || a.Limit > 12000 || len(a.Search) > 512 || ctx.Context().Err() != nil {
			return fail("Output unavailable", "Invalid page or cancelled request.")
		}
		entry, ok := ctx.Outputs.get(a.ID)
		if !ok {
			return fail("Unknown output", "Output expired or unavailable in this session.")
		}
		data := entry.out
		switch a.Stream {
		case "", "stdout":
		case "stderr":
			data = entry.err
		default:
			return fail("Invalid stream", "Use stdout or stderr.")
		}
		if a.Offset > len(data) || a.Offset < len(data) && !utf8.RuneStart(data[a.Offset]) {
			return fail("Invalid offset", "Use a valid byte offset.")
		}
		if a.Limit == 0 {
			a.Limit = 4096
		}
		at := strings.Index(data[a.Offset:], a.Search)
		found := at >= 0
		if !found {
			at = len(data)
		} else {
			at += a.Offset
		}
		end := min(at+a.Limit, len(data))
		for end < len(data) && !utf8.RuneStart(data[end]) {
			end++
		}
		return jsonResult("Retained output", map[string]any{"found": found, "offset": at, "next_offset": end, "more": end < len(data), "capture_gap": entry.gap, "untrusted_output": security.Redact(data[at:end])}, false)
	}}
