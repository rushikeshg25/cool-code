package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

type goQuery struct {
	Action, FilePath, Pattern string
	Line, Column              int
}
type finding struct {
	File     string `json:"file"`
	Range    [4]int `json:"range"`
	Source   string `json:"source"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

var diagnosticsTool = Tool{Name: "diagnostics", Mutating: true,
	Description: "Go diagnostics via operator-enabled gopls. Requires Agent and /checks gopls.",
	Schema:      obj(map[string]any{"filePath": strProp("Go file in the project.")}, "filePath"),
	Execute: func(ctx Context, args json.RawMessage) types.ToolResult {
		var q goQuery
		if json.Unmarshal(args, &q) != nil {
			return fail("Invalid file", "Specify a Go file.")
		}
		q.Action = "check"
		return goLocations(ctx, q)
	}}

var locationRE = regexp.MustCompile(`^(.+?\.go):(\d+):(\d+)(?:-(?:(\d+):)?(\d+))?(?::\s*(.*))?$`)

func parseLocation(ctx Context, line string, action string) (finding, bool) {
	m := locationRE.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return finding{}, false
	}
	path, err := sourcePath(ctx, m[1])
	if err != nil {
		return finding{}, false
	}
	var pos [4]int
	for i := range pos {
		pos[i], _ = strconv.Atoi(m[2+i])
	}
	if pos[2] == 0 {
		pos[2] = pos[0]
	}
	if pos[3] == 0 {
		pos[3] = pos[1]
	}
	severity := "info"
	if action == "check" {
		severity = "unknown"
	} // CLI normally omits per-result severity.
	msg := security.Redact(m[6])
	for _, label := range []string{"warning", "error", "hint", "info"} {
		if strings.HasPrefix(msg, label+": ") {
			severity = label
			msg = strings.TrimPrefix(msg, label+": ")
		}
	}
	return finding{security.Redact(path), pos, "gopls", severity, truncateRunes(msg, 2048)}, true
}

func goLocations(ctx Context, q goQuery) types.ToolResult {
	if ctx.Gopls == "" {
		return fail("Semantic search unavailable", "Enable a trusted gopls with /checks gopls ABSOLUTE_PATH.")
	}
	path, err := sourcePath(ctx, q.FilePath)
	if err != nil || filepath.Ext(path) != ".go" {
		return fail("Invalid file", "Choose a permitted project Go file.")
	}
	before, err := sourceBytes(ctx, path, 2<<20)
	if err != nil {
		return fail("Unreadable source", err.Error())
	}
	var pos string
	argv := []string{q.Action, path}
	if q.Action != "check" {
		switch q.Action {
		case "definition", "references", "implementation":
		default:
			return fail("Invalid action", "Use definition, references or implementation.")
		}
		if !token.IsIdentifier(q.Pattern) || q.Line < 1 || q.Column < 1 {
			return fail("Invalid position", "Supply identifier and one-based line and byte column.")
		}
		lines := bytes.Split(before, []byte{'\n'})
		if q.Line > len(lines) || q.Column > len(lines[q.Line-1]) || !bytes.HasPrefix(lines[q.Line-1][q.Column-1:], []byte(q.Pattern)) {
			return fail("Stale position", "Read the file again and select the start of the identifier.")
		}
		pos = fmt.Sprintf("%s:%d:%d", path, q.Line, q.Column)
		argv = []string{q.Action, pos}
		if q.Action == "references" {
			argv = []string{"references", "-pos", pos, q.Pattern}
		}
	}
	deadline, cancel := context.WithTimeout(ctx.Context(), 45*time.Second)
	defer cancel()
	res := execute(deadline, ctx.RootDir, 45*time.Second, true, ctx.Gopls, argv...)
	// Older gopls versions accept only a positional file:line:column.
	// Never retry workspace failures or extend the original deadline.
	if q.Action == "references" && res.exitCode == 2 && strings.HasPrefix(res.stderr, "flag provided but not defined: -pos") {
		res = execute(deadline, ctx.RootDir, 45*time.Second, true, ctx.Gopls, "references", pos)
	}
	if !res.success {
		return fail("gopls unavailable", res.summary("gopls")+" · check the configured executable, version and workspace.")
	}
	// gopls check defaults to warning and above. Its text format may
	// omit severity, so classify only when the error-only query succeeds.
	var errorsOnly map[string]bool
	if q.Action == "check" && strings.TrimSpace(res.stdout) != "" {
		filtered := execute(deadline, ctx.RootDir, 45*time.Second, true, ctx.Gopls, "check", "-severity=error", path)
		if filtered.success && !filtered.gap {
			errorsOnly = map[string]bool{}
			for _, line := range strings.Split(filtered.stdout, "\n") {
				errorsOnly[strings.TrimSpace(line)] = true
			}
		}
	}
	if deadline.Err() != nil {
		return fail("gopls interrupted", deadline.Err().Error())
	}
	after, err := sourceBytes(ctx, path, 2<<20)
	if err != nil || !bytes.Equal(before, after) {
		return fail("Stale results", "Source changed during gopls query. Refresh the file and retry.")
	}
	hits := []finding{}
	partial := res.gap || res.stderr != ""
	for _, line := range strings.Split(strings.TrimSpace(res.stdout), "\n") {
		if line == "" {
			continue
		}
		f, ok := parseLocation(ctx, line, q.Action)
		if !ok || len(hits) >= 100 {
			partial = true
			continue
		}
		if errorsOnly != nil && f.Severity == "unknown" {
			f.Severity = "warning"
			if errorsOnly[strings.TrimSpace(line)] {
				f.Severity = "error"
			}
		}
		hits = append(hits, f)
	}
	return jsonResult("gopls · "+itoa(len(hits))+" locations", map[string]any{"source": "gopls", "action": q.Action, "partial": partial, "locations": hits}, false)
}
