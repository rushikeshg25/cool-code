package tools

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/project"
	"github.com/rushikeshg25/cool-code/internal/security"
)

const MaxSelectionBytes = 8 << 10
const MaxTurnBytes = 24 << 10

// LineSelection is a preview, never authority to read the file again.
type LineSelection struct {
	Path       string
	Start, End int
	Text       string
	resolved   string
	digest     [32]byte
}

func (l LineSelection) Label() string {
	return fmt.Sprintf("%s#%d-%d · %d B", l.Path, l.Start, l.End, len(l.Text))
}
func (l LineSelection) Reference() string { return fmt.Sprintf("@%s#%d-%d", l.Path, l.Start, l.End) }

// Parse only explicit attachment actions, never scan ordinary user messages.
func SelectLines(tc Context, ref string) (LineSelection, error) {
	var zero LineSelection
	i := strings.LastIndexByte(ref, '#')
	if i < 2 || !strings.HasPrefix(ref, "@") {
		return zero, errors.New("use @path#start-end, for example @src/parser.go#20-45")
	}
	path := strings.Trim(ref[1:i], "\"")
	a, b, ok := strings.Cut(ref[i+1:], "-")
	if !ok {
		b = a
	}
	start, e1 := strconv.Atoi(a)
	end, e2 := strconv.Atoi(b)
	if e1 != nil || e2 != nil || start < 1 || end < start || end-start >= 500 {
		return zero, errors.New("select 1 to 500 consecutive lines, starting at line 1 or later")
	}
	if len(path) > 1024 || security.SanitizeTerminal(path) != path || strings.ContainsAny(path, "\t\n") || path == "" {
		return zero, errors.New("use a plain project file path")
	}
	full := path
	if !filepath.IsAbs(path) {
		full = filepath.Join(tc.RootDir, path)
	}
	resolved, reason := ResolveReadPath(full, tc)
	if reason != "" {
		return zero, errors.New(reason)
	}
	// A project can tighten read exclusions while the draft is queued.
	if _, reason = ResolveReadPath(full, Context{RootDir: tc.RootDir, ExtraDirs: tc.ExtraDirs, Config: config.Load(tc.RootDir)}); reason != "" {
		return zero, errors.New(reason)
	}
	var file *os.File
	for _, root := range tc.Roots() {
		base, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(base, resolved)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		alias, err := filepath.Rel(root, full)
		if err != nil || !filepath.IsLocal(alias) {
			continue
		}
		ignored := project.NewGitIgnoreChecker(root)
		for _, name := range []string{rel, alias} {
			if hasDotComponent(name) || matchesAny(name, defaultIgnores) || ignored(name) {
				return zero, errors.New("this file is excluded from project attachments")
			}
		}
		st, err := os.Lstat(resolved)
		if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0444 == 0 {
			return zero, errors.New("choose an existing, readable regular file")
		}
		file, err = os.OpenInRoot(base, rel)
		if err != nil {
			return zero, err
		}
		defer file.Close()
		actual, err := file.Stat()
		if err != nil || !os.SameFile(st, actual) {
			return zero, errors.New("file changed while opening, select it again")
		}
		break
	}
	if file == nil {
		return zero, errors.New("choose a file inside an allowed project folder")
	}
	const maxFile = 16 << 20
	reader := &io.LimitedReader{R: file, N: maxFile + 1}
	hash := sha256.New()
	scanner := bufio.NewScanner(io.TeeReader(reader, hash))
	scanner.Buffer(make([]byte, 64<<10), maxFile+1)
	var text strings.Builder
	n := 0
	for scanner.Scan() {
		n++
		if err := tc.Context().Err(); err != nil {
			return zero, err
		}
		line := scanner.Bytes()
		if !utf8.Valid(line) || bytes.IndexByte(line, 0) >= 0 {
			return zero, errors.New("choose a UTF-8 text file, not binary data")
		}
		if n < start || n > end {
			continue
		}
		if n != start {
			text.WriteByte('\n')
		}
		if text.Len()+len(line) > MaxSelectionBytes {
			return zero, errors.New("selection exceeds 8 KiB, choose fewer lines")
		}
		text.Write(line)
	}
	if reader.N == 0 {
		return zero, errors.New("choose a text file under 16 MiB")
	}
	if err := scanner.Err(); err != nil {
		return zero, err
	}
	if n < end {
		return zero, fmt.Errorf("file has %d lines, choose an end line within the file", n)
	}
	rel, err := filepath.Rel(tc.RootDir, full)
	if err != nil {
		rel = full
	}
	sel := LineSelection{Path: filepath.ToSlash(rel), Start: start, End: end, Text: security.SanitizeTerminal(security.Redact(text.String())), resolved: resolved}
	copy(sel.digest[:], hash.Sum(nil))
	return sel, nil
}
