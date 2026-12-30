package tools

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/types"
)

// No pager, lazy fetch, repository-selected file monitor, external diff
// driver or text conversion in read-only Git operations.
func gitRead(args ...string) []string {
	return append([]string{"--no-pager", "--no-optional-locks", "-c", "protocol.allow=never", "-c", "core.fsmonitor=false", "-c", "log.showSignature=false"}, args...)
}

var revisionPattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_./~-]{0,200}$`)

func revision(ctx Context, ref string) (string, error) {
	if !revisionPattern.MatchString(ref) || strings.Contains(ref, "..") {
		return "", errors.New("expected a branch, commit or tag")
	}
	r := execArgv(ctx.Context(), ctx.RootDir, 0, "git", gitRead("rev-parse", "--verify", "--end-of-options", ref+"^{commit}")...)
	if !r.success {
		return "", errors.New("revision not found locally")
	}
	return strings.TrimSpace(r.stdout), nil
}

var gitHistoryTool = Tool{Name: "git_history", ReadOnly: true,
	Description: "Read path history, blame, or a file at a local revision. Does not follow renames.",
	Schema:      obj(map[string]any{"action": strProp("log, blame, or show"), "filePath": strProp("Project file path"), "ref": strProp("Local revision, default HEAD")}, "action", "filePath"),
	Execute: func(ctx Context, args json.RawMessage) types.ToolResult {
		var a struct{ Action, FilePath, Ref string }
		if json.Unmarshal(args, &a) != nil || a.FilePath == "" {
			return fail("Invalid history", "Specify action and filePath.")
		}
		if a.Ref == "" {
			a.Ref = "HEAD"
		}
		abs, err := sourcePath(ctx, a.FilePath)
		if err != nil {
			return fail("History blocked", "Choose a permitted project path.")
		}
		rel, _ := filepath.Rel(ctx.RootDir, abs)
		if !filepath.IsLocal(rel) || rel == "." {
			return fail("History blocked", "Choose a project file.")
		}
		rel = filepath.ToSlash(rel)
		ref, err := revision(ctx, a.Ref)
		if err != nil {
			return fail("Invalid revision", err.Error())
		}
		var argv []string
		switch a.Action {
		case "log":
			argv = gitRead("log", "-20", "--no-renames", "--no-textconv", "--no-ext-diff", "--format=%h %cs %s", ref, "--", ":(literal)"+rel)
		case "show":
			argv = gitRead("cat-file", "blob", ref+":"+rel)
		case "blame":
			// Blame normally follows whole-file renames even without -M. Suppress
			// that traversal, so paths excluded from today's checkout stay private.
			argv = gitRead("blame", "--no-textconv", "--no-progress", "--no-follow", ref, "--", rel)
		default:
			return fail("Invalid history action", "Use log, blame or show.")
		}
		r := execute(ctx.Context(), ctx.RootDir, 0, true, "git", argv...)
		if !r.success {
			return fail("History unavailable", "Check the path, Git version and local revision.")
		}
		if isBinary([]byte(r.stdout)) {
			return fail("Binary content", "Only text history is supported.")
		}
		return types.ToolResult{Display: "Git " + a.Action, LLMResult: Untrusted("Git history", preview(r.stdout))}
	}}
