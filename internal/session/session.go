// Package session persists conversation snapshots under ~/.coolcode/sessions.
package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// Data is a persisted session snapshot. Messages is the opaque, agent-owned
// serialized conversation.
type Data struct {
	History    json.RawMessage `json:"history,omitempty"`
	ID         string          `json:"id"`
	ForkedFrom string          `json:"forkedFrom,omitempty"`
	Cwd        string          `json:"cwd"`
	UpdatedAt  string          `json:"updatedAt"`
	// Legacy fields are read only to migrate saved restrictions into tool rules.
	LegacyMode     string          `json:"mode,omitempty"`
	LegacyReadOnly bool            `json:"readOnly,omitempty"`
	DeniedTools    []string        `json:"deniedTools,omitempty"`
	Messages       json.RawMessage `json:"messages"`
	Summary        string          `json:"summary"`
	PinnedFiles    []string        `json:"pinnedFiles"`
	ExtraDirs      []string        `json:"extraDirs,omitempty"`
	MessageCount   int             `json:"messageCount"`
}

func dir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".coolcode", "sessions")
}

func pathFor(id string) (string, bool) {
	if err := uuid.Validate(id); err != nil {
		return "", false
	}
	return filepath.Join(dir(), id+".json"), true
}

// NewID returns a fresh session id.
func NewID() string {
	return uuid.NewString()
}

// Save writes the session to disk.
func Save(data Data) error {
	path, ok := pathFor(data.ID)
	if !ok {
		return errors.New("invalid session id")
	}
	if info, err := os.Lstat(filepath.Dir(dir())); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("session parent directory must not be a symlink")
	}
	if info, err := os.Lstat(dir()); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("session directory must not be a symlink")
	}
	if err := os.MkdirAll(dir(), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir(), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("session file must not be a symlink")
	}
	tmp, err := os.CreateTemp(dir(), ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(raw); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Load reads a session by id, returning (nil) when missing/corrupt.
func Load(id string) *Data {
	path, ok := pathFor(id)
	if !ok {
		return nil
	}
	if !safeSessionDir() {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var data Data
	if err := json.Unmarshal(raw, &data); err != nil || data.ID != id {
		return nil
	}
	return &data
}

// Resolve accepts the full ID or the eight-character ID shown in the UI.
// A session can restore /add-dir grants, so scope both lookups to this project.
func Resolve(cwd, id string) (*Data, error) {
	if len(id) == 8 {
		matches := list(cwd, strings.ToLower(id), nil)
		switch len(matches) {
		case 0:
			return nil, errors.New("no matching session in this directory. Use /sessions to find a saved chat")
		case 1:
			return &matches[0], nil
		default:
			return nil, errors.New("multiple sessions match this ID. Use the full ID or select a chat in /sessions")
		}
	}
	data := Load(id)
	if data == nil {
		return nil, errors.New("cannot load session. Use a full ID or the 8-character ID shown in /sessions")
	}
	if !sameDir(data.Cwd, cwd) {
		return nil, errors.New("session belongs to a different directory. Resume it from its original directory")
	}
	return data, nil
}

// List returns sessions recorded for cwd, newest first.
func List(cwd string) []Data {
	return list(cwd, "", nil)
}

// ListWithProjects collects recent directory names during the normal list
// pass. Only messages for the requested directory leave this package.
func ListWithProjects(cwd string) ([]Data, []string) {
	recent := map[string]string{}
	sessions := list(cwd, "", recent)
	paths := make([]string, 0, len(recent)+1)
	if cwd != "" {
		paths = append(paths, cwd)
	}
	first := len(paths)
	for p := range recent {
		if p != cwd {
			paths = append(paths, p)
		}
	}
	others := paths[first:]
	sort.Slice(others, func(i, j int) bool {
		a, b := others[i], others[j]
		if recent[a] == recent[b] {
			return a < b
		}
		return recent[a] > recent[b]
	})
	return sessions, paths
}

func list(cwd, prefix string, recent map[string]string) []Data {
	if !safeSessionDir() {
		return nil
	}
	entries, err := os.ReadDir(dir())
	if err != nil {
		return nil
	}
	var out []Data
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !strings.HasPrefix(strings.ToLower(id), prefix) {
			continue
		}
		// Keep automatic --continue scoped to the recorded directory spelling.
		// Only an explicit resume can resolve a symlink alias.
		data := Load(id)
		if data == nil {
			continue
		}
		if recent != nil && filepath.IsAbs(data.Cwd) {
			p := filepath.Clean(data.Cwd)
			if stamp, ok := recent[p]; !ok || data.UpdatedAt > stamp {
				recent[p] = data.UpdatedAt
			}
		}
		if data.Cwd == cwd || (prefix != "" && sameDir(data.Cwd, cwd)) {
			out = append(out, *data)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

func safeSessionDir() bool {
	parent, err := os.Lstat(filepath.Dir(dir()))
	if err != nil || !parent.IsDir() {
		return false
	}
	info, err := os.Lstat(dir())
	return err == nil && info.IsDir()
}

// Latest returns the most recent session for cwd, or nil.
func Latest(cwd string) *Data {
	list := List(cwd)
	if len(list) == 0 {
		return nil
	}
	return &list[0]
}

// sameDir reports whether two directory paths refer to the same place, after
// resolving symlinks so /tmp and /private/tmp compare equal.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return false
	}
	return ra == rb
}
