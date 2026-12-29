package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/rushikeshg25/cool-code/internal/security"
)

// File tabs change only the viewport. One decision covers the entire tool call.
type editReview struct {
	files          []string
	file           int
	rows           []string
	added, removed int
}

func newEditReview(preview string, width int) *editReview {
	preview = strings.ReplaceAll(preview, "\r\n", "\n")
	// Show escape bytes literally so an unterminated terminal command cannot
	// hide the rest of a proposed file.
	preview = security.SanitizeTerminal(strings.ReplaceAll(preview, "\x1b", "␛"))
	r := &editReview{files: []string{preview}}
	if patch, ok := strings.CutPrefix(preview, "*** Begin Patch\n*** "); ok {
		patch = strings.TrimSuffix(strings.TrimSuffix(patch, "\n"), "\n*** End Patch")
		r.files = strings.Split(patch, "\n*** ")
	}
	r.wrap(width)
	return r
}

// Reflow only on resize or file selection. Count logical lines before wrapping
// and distinguish continuation lines from real additions and removals.
func (r *editReview) wrap(width int) {
	r.rows = nil
	r.added, r.removed = 0, 0
	for line := range strings.SplitSeq(r.files[r.file], "\n") {
		switch {
		case strings.HasPrefix(line, "+"):
			r.added++
		case strings.HasPrefix(line, "-"):
			r.removed++
		}
		line = strings.ReplaceAll(line, "\t", "    ")
		parts := strings.Split(ansi.Hardwrap(line, maxInt(1, width-6), true), "\n")
		r.rows = append(r.rows, parts[0])
		for _, part := range parts[1:] {
			r.rows = append(r.rows, "↳ "+part)
		}
	}
}

func (r *editReview) controls(width, offset, end int) (string, string) {
	title := "Review edit"
	hint := "Y/Enter apply · N/Esc decline · ↑/↓ scroll"
	if len(r.files) > 1 {
		title = fmt.Sprintf("File %d/%d", r.file+1, len(r.files))
		hint = "Y/Enter apply all · N/Esc decline · Tab next file · ↑/↓ scroll"
		if width < 50 {
			hint = "Y apply all · N skip · Tab file"
		}
	}
	title = menuTitle.Render(title)
	if strings.HasPrefix(r.files[r.file], "Delete File: ") {
		title += errorStyle.Render("  Delete file")
	} else {
		title += sidebarDone.Render(fmt.Sprintf("  +%d", r.added)) + errorStyle.Render(fmt.Sprintf(" -%d", r.removed))
	}
	if len(r.rows) > end-offset {
		title += subtleStyle.Render(fmt.Sprintf("  %d–%d/%d", offset+1, end, len(r.rows)))
	}
	return title, hint
}
