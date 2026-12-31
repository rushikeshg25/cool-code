package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/tools"
)

type diffPoint struct {
	path, side string
	line       int
	hunk       int
}

type diffIndex struct {
	target  string
	lines   []string
	points  map[int]diffPoint
	hashes  map[int][32]byte
	problem string
}

type diffAnchor struct {
	target, path, side string
	start, end         int
	excerpt            string
	hash               [32]byte
}

type diffComment struct {
	anchor diffAnchor
	note   string
}

func (a diffAnchor) label() string {
	target := "Working"
	if a.target == "staged" {
		target = "Staged"
	}
	return fmt.Sprintf("%s · %s · %s %d–%d", target, a.path, a.side, a.start, a.end)
}

var hunkHeader = regexp.MustCompile("^@@ -([0-9]+)(?:,([0-9]+))? [+]([0-9]+)(?:,([0-9]+))? @@")

func diffPath(raw string) string {
	raw, _, _ = strings.Cut(raw, "\t")
	if strings.HasPrefix(raw, "\"") {
		raw, _ = strconv.Unquote(raw)
	}
	if !strings.HasPrefix(raw, "a/") && !strings.HasPrefix(raw, "b/") {
		return ""
	}
	path := raw[2:]
	if strings.ContainsAny(path, "\n\r\t") {
		return ""
	}
	return path
}

// Index only complete unified hunks. The Git inspector deliberately disables
// rename detection to protect excluded paths. A rename can therefore appear
// as a deletion and an addition, each with its own permitted path.
func indexDiff(lines []string, target string) diffIndex {
	d := diffIndex{lines: lines, target: target, points: map[int]diffPoint{}, hashes: map[int][32]byte{}}
	oldPath, newPath := "", ""
	for i := 0; i < len(lines); {
		line := lines[i]
		i++
		if strings.HasPrefix(line, "[Partial diff") || strings.Contains(line, "[output truncated") {
			d.problem = "Diff is incomplete. Narrow the changes and refresh before commenting."
			break
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			oldPath, newPath = "", ""
		case strings.HasPrefix(line, "--- "):
			oldPath = diffPath(line[4:])
		case strings.HasPrefix(line, "+++ "):
			newPath = diffPath(line[4:])
		case strings.HasPrefix(line, "@@ "):
			match := hunkHeader.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			num := func(s string) int {
				if s == "" {
					return 1
				}
				n, _ := strconv.Atoi(s)
				return n
			}
			old, oldLeft, next, newLeft := num(match[1]), num(match[2]), num(match[3]), num(match[4])
			start := i
			for i < len(lines) && (oldLeft > 0 || newLeft > 0) {
				row := lines[i]
				if row == "" {
					break
				}
				pt := diffPoint{newPath, "new", next, start}
				switch row[0] {
				case '\\':
					i++
					continue
				case '-':
					pt = diffPoint{oldPath, "old", old, start}
					old++
					oldLeft--
				case '+':
					next++
					newLeft--
				case ' ':
					old++
					oldLeft--
					next++
					newLeft--
				default:
					d.problem = "Incomplete diff hunk. Refresh the diff."
					return d
				}
				if pt.path != "" && pt.line > 0 {
					d.points[i] = pt
				}
				i++
			}
			if oldLeft != 0 || newLeft != 0 {
				d.problem = "Incomplete diff hunk. Refresh the diff."
				return d
			}
			d.hashes[start] = sha256.Sum256([]byte(strings.Join(lines[start:i], "\n")))
		}
	}
	return d
}

func (d diffIndex) anchor(row, end int) (diffAnchor, error) {
	var a diffAnchor
	if d.problem != "" {
		return a, errors.New(d.problem)
	}
	p, ok := d.points[row]
	if !ok || end < p.line || end-p.line >= 20 {
		return a, errors.New("select up to 20 lines on one side of one hunk")
	}
	last := row + end - p.line
	for i := row; i <= last; i++ {
		pt := d.points[i]
		if pt.path != p.path || pt.side != p.side || pt.hunk != p.hunk || pt.line != p.line+i-row {
			return a, errors.New("range crosses a hunk or changes sides, select a shorter range")
		}
	}
	excerpt := clean(strings.Join(d.lines[row:last+1], "\n"))
	if len(excerpt) > 2048 {
		return a, errors.New("excerpt exceeds 2 KiB, select fewer lines")
	}
	return diffAnchor{d.target, p.path, p.side, p.line, end, excerpt, d.hashes[p.hunk]}, nil
}

func (d diffIndex) locate(a diffAnchor) (int, error) {
	if d.problem != "" {
		return 0, errors.New(d.problem)
	}
	row := -1
	for i, p := range d.points {
		if p.path == a.path && p.side == a.side && p.line == a.start {
			if row >= 0 {
				return 0, errors.New("ambiguous range, reselect or remove this comment")
			}
			row = i
		}
	}
	if actual, err := d.anchor(row, a.end); err != nil || actual != a {
		return 0, errors.New("diff changed, reselect or remove this comment")
	}
	return row, nil
}

func (w *workspace) commentContext(ctx context.Context, comments []diffComment) (string, error) {
	var out strings.Builder
	diffs := map[string]diffIndex{}
	for _, c := range comments {
		a := c.anchor
		d, ok := diffs[a.target]
		if !ok {
			body, err := w.inspect(ctx, "git_diff", a.target)
			if err != nil {
				return "", err
			}
			d = indexDiff(strings.Split(strings.TrimRight(body, "\r\n"), "\n"), a.target)
			diffs[a.target] = d
		}
		if _, err := d.locate(a); err != nil {
			return "", fmt.Errorf("%s · %w", a.label(), err)
		}
		fmt.Fprintf(&out, "\n\n[Diff comment · %s]\n%s\nNote: %s", clean(a.label()), a.excerpt, clean(c.note))
		if out.Len() > tools.MaxTurnBytes {
			return "", errors.New("comments exceed 24 KiB, shorten or remove a comment")
		}
	}
	return out.String(), nil
}
