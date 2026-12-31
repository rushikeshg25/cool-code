package session

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/rushikeshg25/cool-code/internal/security"
)

// Index addresses the saved array, including hidden messages and tool calls.
// Never keep a transcript or an attachment in a search result.
type MessageHit struct {
	ID, Title, Updated, Excerpt, Role string
	Index                             int
}

func excerpt(s, query string) string {
	lower := strings.ToLower(s)
	i := strings.Index(lower, query)
	if i < 0 {
		return ""
	}
	left := utf8.RuneCountInString(lower[:i])
	start := max(0, left-20)
	runes := []rune(s)
	text := string(runes[start:min(len(runes), start+108)])
	if start > 0 {
		text = "…" + text
	}
	if start+108 < len(runes) {
		text += "…"
	}
	return text
}

type textSnapshot struct {
	ID, Cwd, UpdatedAt string
	Messages           []textMessage
}

type textMessage struct{ Role, Text string }

func (m textMessage) visible() bool {
	return (m.Role == "user" || m.Role == "assistant") && !strings.HasPrefix(m.Text, "[SYSTEM:") && !strings.HasPrefix(m.Text, "[User-selected image,")
}

// Decode just searchable text. Opening a preview must never restore a
// session's filesystem grants, tool history, images or provider state.
func readTextSnapshot(path, root, id string) (*textSnapshot, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8<<20+1))
	var record textSnapshot
	if err != nil || len(data) > 8<<20 || json.Unmarshal(data, &record) != nil || record.Cwd != root || record.ID != id {
		return nil, errors.New("cannot preview this saved thread")
	}
	return &record, nil
}

// PreviewMessages returns the most recent visible excerpts in reading order.
func PreviewMessages(root, id string) ([]MessageHit, error) {
	path, valid := pathFor(id)
	if !valid || !safeSessionDir() {
		return nil, errors.New("invalid saved thread")
	}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("saved thread unavailable")
	}
	if st.Size() > 8<<20 {
		return nil, errors.New("thread exceeds the 8 MiB preview limit")
	}
	record, err := readTextSnapshot(path, root, id)
	if err != nil {
		return nil, err
	}
	var rows []MessageHit
	for i := len(record.Messages) - 1; i >= 0 && len(rows) < 6; i-- {
		m := record.Messages[i]
		if !m.visible() || strings.TrimSpace(m.Text) == "" {
			continue
		}
		text := security.SanitizeLine(security.Redact(m.Text))
		if text != "" {
			rows = append(rows, MessageHit{ID: id, Index: i, Role: m.Role, Excerpt: excerpt(text, "")})
		}
	}
	slices.Reverse(rows)
	return rows, nil
}

// Match only visible text. Decode one bounded snapshot at a time instead of
// List, which retains the message history for every chat in the project.
func SearchMessages(ctx context.Context, root, query string, allowed map[string]bool, emit func(MessageHit)) (partial bool, err error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" || len(q) > 512 {
		return false, errors.New("enter a search term up to 512 bytes")
	}
	if !safeSessionDir() {
		return false, nil
	}
	folder, err := os.Open(dir())
	if err != nil {
		return false, err
	}
	defer folder.Close()
	budget, hits := 256<<20, 0
	names := map[string]struct {
		Name     string
		Archived bool
	}{}
	path := filepath.Join(filepath.Dir(dir()), "desktop-threads.json")
	if st, e := os.Lstat(path); e == nil {
		if !st.Mode().IsRegular() || st.Size() > 1<<20 {
			return false, errors.New("invalid thread preferences")
		}
		data, e := os.ReadFile(path)
		if e != nil || json.Unmarshal(data, &names) != nil {
			return false, errors.New("cannot read thread preferences")
		}
	} else if !os.IsNotExist(e) {
		return false, e
	}
	for {
		entries, e := folder.ReadDir(64)
		if e == io.EOF {
			return partial, nil
		}
		if e != nil {
			return partial, e
		}
		for _, entry := range entries {
			if ctx.Err() != nil {
				return partial, ctx.Err()
			}
			id, ok := strings.CutSuffix(entry.Name(), ".json")
			path, valid := pathFor(id)
			if !ok || !valid || (allowed != nil && !allowed[id]) || (allowed == nil && names[id].Archived) {
				continue
			}
			st, e := entry.Info()
			if e != nil || !st.Mode().IsRegular() {
				continue
			}
			if st.Size() > 8<<20 {
				partial = true
				continue
			}
			if budget < int(st.Size()) {
				return true, nil
			}
			budget -= int(st.Size())
			record, err := readTextSnapshot(path, root, id)
			if err != nil {
				continue
			}
			title := security.SanitizeLine(security.Redact(names[id].Name))
			for i, m := range record.Messages {
				if ctx.Err() != nil {
					return partial, ctx.Err()
				}
				if !m.visible() {
					continue
				}
				if (title != "" || m.Role != "user") && !strings.Contains(strings.ToLower(m.Text), q) {
					continue
				}
				text := security.SanitizeLine(security.Redact(m.Text))
				if title == "" && m.Role == "user" {
					title = excerpt(text, "")
				}
				if part := excerpt(text, q); part != "" {
					name := title
					if name == "" {
						name = "Untitled chat"
					}
					emit(MessageHit{ID: id, Title: excerpt(name, ""), Updated: security.SanitizeLine(record.UpdatedAt), Index: i, Excerpt: part})
					hits++
					if hits >= 100 {
						return true, nil
					}
				}
			}
		}
	}
}
