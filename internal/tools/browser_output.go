package tools

import (
	"fmt"
	"regexp"
	"strings"
)

const browserPageBytes = 4096

var controlRole = regexp.MustCompile(`^- (button|link|textbox|searchbox|combobox|checkbox|radio|switch|slider|spinbutton|tab|menuitem|option|treeitem|listbox|scrollbar)\b`)

func filterPage(snapshot string, a BrowserAction) string {
	query := strings.ToLower(a.Text)
	var lines []string
	for line := range strings.SplitSeq(snapshot, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch a.Action {
		case "find":
			if !strings.Contains(strings.ToLower(line), query) {
				continue
			}
		case "controls":
			if !controlRole.MatchString(line) && !strings.Contains(line, "[cursor=pointer]") {
				continue
			}
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "No matching accessible text in the snapshot."
	}
	return strings.Join(lines, "\n")
}

// Bound model input independently of the desktop text view. Keep complete
// lines together so an element's label and ref travel together.
func browserPage(text string, offset int) string {
	var result strings.Builder
	i := 0
	for line := range strings.SplitSeq(text, "\n") {
		if i >= offset {
			if result.Len() > 0 && result.Len()+len(line)+1 > browserPageBytes {
				fmt.Fprintf(&result, "\n[More lines. Use offset %d]", i)
				break
			}
			if result.Len() > 0 {
				result.WriteByte('\n')
			}
			if len(line) > browserPageBytes {
				line = truncateRunes(line, browserPageBytes-32) + "… [line clipped]"
			}
			result.WriteString(line)
		}
		i++
	}
	if result.Len() == 0 {
		return "No more lines."
	}
	return result.String()
}

// Compare whole lines, including references. A removed element must not look
// like an unchanged page. Explicit snapshots always rebuild the current view.
func browserChanges(previous, current string) string {
	if previous == current {
		return "No accessible text changed. Use snapshot for current refs."
	}
	counts := map[string]int{}
	for line := range strings.SplitSeq(previous, "\n") {
		counts[line]++
	}
	var additions []string
	for line := range strings.SplitSeq(current, "\n") {
		if counts[line] > 0 {
			counts[line]--
			continue
		}
		additions = append(additions, line)
	}
	removed := 0
	for _, n := range counts {
		removed += n
	}
	if removed == 0 && len(additions) == 0 {
		return "Page order changed. Use snapshot for current refs."
	}
	delta := fmt.Sprintf("Changes (removed lines: %d). Use snapshot for full page.\n%s", removed, strings.Join(additions, "\n"))
	if len(delta) >= len(current) {
		return browserPage(current, 0)
	}
	if len(delta) > browserPageBytes {
		return truncateRunes(delta, browserPageBytes) + "\n[Changes clipped. Use find or snapshot.]"
	}
	return strings.TrimSpace(delta)
}
