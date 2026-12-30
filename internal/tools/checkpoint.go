package tools

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// EditBatch is ephemeral. Only successful structured edits can register their
// exact before and after bytes. Shell commands never create rollback claims.
type EditBatch struct {
	changes     []patchChange
	paths       []string
	size        int
	unavailable bool
}

func (b *EditBatch) Changed() bool { return b != nil && len(b.paths) > 0 }

func (b *EditBatch) record(c patchChange) {
	if b == nil {
		return
	}
	b.paths = append(b.paths, c.path)
	b.size += len(c.before) + len(c.after)
	if b.unavailable || b.size > 4<<20 {
		b.unavailable = true
		b.changes = nil
		return
	}
	for i, old := range b.changes {
		if old.path != c.path {
			continue
		}
		if !bytes.Equal(old.after, c.before) || c.kind != "Update File" || old.kind == "Delete File" {
			b.unavailable = true
			b.changes = nil
			return
		}
		b.changes[i].after = c.after
		return
	}
	b.changes = append(b.changes, c)
}

func (b *EditBatch) Preview(ctx Context) string {
	if !b.Changed() {
		return "No structured edit checkpoint in this session."
	}
	if b.unavailable {
		return "This batch exceeded 4 MiB or changed the same path incompatibly. Restore unavailable."
	}
	var out strings.Builder
	out.WriteString("Latest structured edits · /checkpoint restore reverses this batch only. Shell changes are excluded.\n")
	for _, c := range b.changes {
		fmt.Fprintf(&out, "%s %s\n", c.kind, strconv.Quote(toRelative(c.path, ctx.RootDir)))
		if ValidateReadPath(c.path, ctx) != "" {
			out.WriteString("[content blocked]\n")
			continue
		}
		before, after := strings.Split(string(c.before), "\n"), strings.Split(string(c.after), "\n")
		for len(before) > 0 && len(after) > 0 && before[0] == after[0] {
			before = before[1:]
			after = after[1:]
		}
		for len(before) > 0 && len(after) > 0 && before[len(before)-1] == after[len(after)-1] {
			before = before[:len(before)-1]
			after = after[:len(after)-1]
		}
		for _, line := range before {
			out.WriteString("- " + line + "\n")
		}
		for _, line := range after {
			out.WriteString("+ " + line + "\n")
		}
	}
	return truncateRunes(security.Redact(out.String()), 16000)
}

func (b *EditBatch) Restore(ctx Context) error {
	if !b.Changed() || b.unavailable {
		return errors.New("no reversible edit batch")
	}
	var undo []patchChange
	for _, c := range b.changes {
		if path, why := ResolveWritePath(c.path, ctx); why != "" || path != c.path {
			return errors.New("file scope changed")
		}
		if c.kind != "Delete File" {
			info, err := os.Lstat(c.path)
			if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(c.after)) || (c.kind == "Update File" && info.Mode().Perm() != c.mode.Perm()) {
				return errors.New("file or permissions changed after the edit")
			}
		}
		kind := "Update File"
		switch c.kind {
		case "Add File":
			kind = "Delete File"
		case "Delete File":
			kind = "Add File"
		}
		undo = append(undo, patchChange{kind: kind, path: c.path, before: c.after, after: c.before, mode: c.mode})
	}
	// The patch writer validates every current path and byte before writing.
	return writePatch(ctx, undo)
}

// GoDiagnostics invokes the operator-selected gopls executable without a shell.
func (b *EditBatch) GoDiagnostics(ctx Context, exe string) (types.ToolResult, bool) {
	args := []string{"check"}
	seen := map[string]bool{}
	for _, path := range b.paths {
		if seen[path] || filepath.Ext(path) != ".go" || EnsureAbsoluteWithinRoot(path, ctx.RootDir) != "" {
			continue
		}
		resolved, why := ResolveReadPath(path, ctx)
		if why != "" || resolved != path {
			continue
		}
		if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
			continue
		}
		seen[path] = true
		args = append(args, path)
	}
	if len(args) == 1 {
		return types.ToolResult{}, false
	}
	res := execute(ctx.Context(), ctx.RootDir, 45*time.Second, true, exe, args...)
	issues := strings.TrimSpace(res.stdout) != ""
	label := res.summary("gopls")
	if issues && res.success {
		label = "gopls reported diagnostics"
	}
	return types.ToolResult{Display: label, LLMResult: res.record(exe+" "+strings.Join(args, " "), ctx.RootDir, ctx.Outputs, nil), Failed: !res.success || issues}, true
}
