package tools

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

const maxGrepFileSize = 5 * 1024 * 1024

var globTool = Tool{
	Name: "glob",
	Description: "Finds files matching a glob pattern (e.g. src/**/*.go, **/*.md), returning absolute paths. " +
		"Respects .gitignore and skips node_modules. Returns sorted pages; use offset and limit to continue.",
	ReadOnly: true,
	Schema: obj(map[string]any{
		"offset":  numProp("Zero-based result offset (default 0)."),
		"limit":   numProp("Page size, 1-500 (default 200)."),
		"pattern": strProp("The glob pattern to match against (e.g. **/*.py, docs/*.md)."),
	}, "pattern"),
	Execute: func(ctx Context, args json.RawMessage) types.ToolResult {
		var a struct {
			Pattern string `json:"pattern"`
			Offset  int    `json:"offset"`
			Limit   *int   `json:"limit"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return fail("Invalid arguments", err.Error())
		}
		if a.Offset < 0 {
			return fail("Invalid offset", "offset must be nonnegative.")
		}
		limit := 200
		if a.Limit != nil {
			if *a.Limit < 1 || *a.Limit > 500 {
				return fail("Invalid limit", "limit must be between 1 and 500.")
			}
			limit = *a.Limit
		}
		root, err := os.OpenRoot(ctx.RootDir)
		if err != nil {
			return fail("Glob failed", err.Error())
		}
		defer root.Close()
		fsys := globFS{root.FS(), []string{"**/node_modules/**", "node_modules/**"}}
		matches, err := doublestar.Glob(fsys, a.Pattern, doublestar.WithNoFollow(), doublestar.WithNoHidden())
		if err != nil {
			return fail("Invalid pattern", err.Error())
		}
		base, err := canonicalPath(ctx.RootDir)
		if err != nil {
			return fail("Glob failed", err.Error())
		}
		excluded := func(rel string) bool {
			return hasDotComponent(rel) || matchesAny(rel, fsys.ignores) || (ctx.GitIgnore != nil && ctx.GitIgnore(rel))
		}
		var out []string
		for _, rel := range matches {
			if excluded(rel) {
				continue
			}
			info, err := root.Stat(filepath.FromSlash(rel))
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			// Literal glob prefixes and individual files can still be symlinks.
			// Apply the same exclusions to the alias and its target.
			abs := filepath.Join(ctx.RootDir, rel)
			target, reason := ResolveReadPath(abs, ctx)
			if reason != "" {
				continue
			}
			if target != abs || base != ctx.RootDir {
				actual, err := filepath.Rel(base, target)
				if err != nil || !filepath.IsLocal(actual) || excluded(filepath.ToSlash(actual)) {
					continue
				}
			}
			out = append(out, abs)
		}
		sort.Strings(out)
		if ctx.OnGlobFiles != nil {
			ctx.OnGlobFiles(out)
		}
		total := len(out)
		start := a.Offset
		if start > total {
			start = total
		}
		count := total - start
		if count > limit {
			count = limit
		}
		end := start + count
		text := strings.Join(out[start:end], "\n")
		if end < total {
			text += "\n[More files available; continue with offset=" + itoa(end) + ".]"
		}
		return types.ToolResult{
			Display:   "Showing " + itoa(count) + " of " + itoa(total) + " file(s)",
			LLMResult: text,
		}
	},
}

var grepTool = Tool{
	Name: "grep",
	Description: "Searches for a regular expression within file contents under a directory. " +
		"Optionally filter files by an include regex. Supports literal and case-insensitive matching. Returns bounded line previews with paths and line numbers.",
	ReadOnly: true,
	Schema: obj(map[string]any{
		"pattern":    strProp("The regular expression to search for within file contents."),
		"path":       strProp("Optional absolute path to a directory or file to search. Defaults to project root."),
		"literal":    boolProp("Treat pattern as literal text instead of a regular expression."),
		"ignoreCase": boolProp("Match without case sensitivity (default false)."),
		"filesOnly":  boolProp("Return matching paths once each, without lines."),
		"limit":      numProp("Max matching lines or files, 1-200 (default 100)."),
		"include":    strProp("Optional basename regular expression, e.g. [.]go$ for Go files. Do not use shell globs like *.go."),
	}, "pattern"),
	Execute: func(ctx Context, args json.RawMessage) types.ToolResult {
		var a struct {
			Pattern    string `json:"pattern"`
			Path       string `json:"path"`
			Include    string `json:"include"`
			Literal    bool   `json:"literal"`
			IgnoreCase bool   `json:"ignoreCase"`
			FilesOnly  bool   `json:"filesOnly"`
			Limit      *int   `json:"limit"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return fail("Invalid arguments", err.Error())
		}
		if a.Pattern == "" {
			return fail("Invalid pattern", "pattern must not be empty.")
		}
		limit := 100
		if a.Limit != nil {
			if *a.Limit < 1 || *a.Limit > 200 {
				return fail("Invalid limit", "limit must be between 1 and 200.")
			}
			limit = *a.Limit
		}
		pattern := a.Pattern
		if a.Literal {
			pattern = regexp.QuoteMeta(pattern)
		}
		if a.IgnoreCase {
			pattern = "(?i)" + pattern
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return fail("Invalid pattern", "Invalid search pattern: "+err.Error())
		}
		// Each matching line must contain this prefix. A malformed UTF-8
		// byte can match RuneError without its literal encoding.
		prefix, _ := re.LiteralPrefix()
		if strings.ContainsRune(prefix, utf8.RuneError) {
			prefix = ""
		}
		var includeRe *regexp.Regexp
		if a.Include != "" {
			includeRe, err = regexp.Compile(a.Include)
			if err != nil {
				return fail("Invalid include regex · use [.]go$ for Go files", "Invalid include pattern: "+err.Error()+". Use a basename regex such as [.]go$ instead of *.go.")
			}
		}
		searchPath := a.Path
		if searchPath == "" {
			searchPath = ctx.RootDir
		}
		resolved, reason := ResolveReadPath(searchPath, ctx)
		if reason != "" {
			return fail("Search blocked", reason)
		}
		root, err := canonicalPath(ctx.RootDir)
		if err != nil {
			return fail("Search blocked", err.Error())
		}
		ignored := func(base, path string) bool {
			if ctx.GitIgnore == nil {
				return false
			}
			rel, err := filepath.Rel(base, path)
			return err == nil && ctx.GitIgnore(rel)
		}
		var matches []string
		truncated := false
		search := func(file string) {
			if truncated || ctx.Context().Err() != nil {
				return
			}
			canonical, reason := ResolveReadPath(file, ctx)
			if reason != "" || ignored(ctx.RootDir, file) || ((file != canonical || root != ctx.RootDir) && ignored(root, canonical)) {
				return
			}
			info, err := os.Stat(canonical)
			if err != nil || !info.Mode().IsRegular() || info.Size() > maxGrepFileSize {
				return
			}
			raw, err := os.ReadFile(canonical)
			if err != nil || isBinary(raw) || (prefix != "" && !bytes.Contains(raw, []byte(prefix))) {
				return
			}
			lineNo := 0
			for data := range bytes.Lines(raw) {
				lineNo++
				if ctx.Context().Err() != nil {
					return
				}
				if len(data) > 0 && data[len(data)-1] == '\n' {
					data = bytes.TrimSuffix(data[:len(data)-1], []byte{'\r'})
				}
				if re.Match(data) {
					if len(matches) == limit {
						truncated = true
						return
					}
					if a.FilesOnly {
						matches = append(matches, file)
						return
					}
					line := security.Redact(string(data))
					preview := truncateRunes(line, 1000)
					if len(preview) < len(line) {
						preview += " [line truncated]"
					}
					if ctx.OnGrepMatch != nil {
						ctx.OnGrepMatch(file, lineNo, preview)
					}
					matches = append(matches, file+":"+itoa(lineNo)+": "+preview)
				}
			}
		}
		info, err := os.Stat(resolved)
		if err != nil {
			return fail("Error while searching", "Error reading path: "+err.Error())
		}
		if info.IsDir() {
			walkFiles(ctx.Context(), resolved, func(path string) bool {
				if includeRe == nil || includeRe.MatchString(filepath.Base(path)) {
					// Preserve the requested spelling for guardrails and displayed results.
					if searchPath != resolved {
						rel, err := filepath.Rel(resolved, path)
						if err != nil {
							return true
						}
						sep := string(filepath.Separator)
						path = strings.TrimSuffix(searchPath, sep) + sep + rel
					}
					search(path)
				}
				return !truncated
			})
		} else {
			if includeRe == nil || includeRe.MatchString(filepath.Base(searchPath)) {
				search(searchPath)
			}
		}
		if err := ctx.Context().Err(); err != nil {
			return fail("Search cancelled", err.Error())
		}
		if len(matches) == 0 {
			return types.ToolResult{Display: "No matches found", LLMResult: "No matches found."}
		}
		text := strings.Join(matches, "\n")
		if truncated {
			text += "\n[Results truncated; narrow path, include, or pattern.]"
		}
		unit := " match(es)"
		if a.FilesOnly {
			unit = " matching file(s)"
		}
		return types.ToolResult{
			Display:   "Found " + itoa(len(matches)) + unit,
			LLMResult: text,
		}
	},
}

var findSymbolTool = Tool{
	Name:        "find_symbol",
	Description: "Lexical search by default. For Go definition, references or implementation provide action, identifier pattern, filePath, line and column. Requires operator-enabled gopls.",
	ReadOnly:    true,
	Schema: obj(map[string]any{
		"action": strProp("lexical, definition, references or implementation"), "filePath": strProp("Project Go file"), "line": numProp("One-based line"), "column": numProp("One-based byte column at identifier start"),
		"pattern": strProp("Regex for lexical search or exact Go identifier."),
		"include": strProp("Optional glob filter for files."),
		"path":    strProp("Optional absolute path to search."),
	}, "pattern"),
	Execute: func(ctx Context, args json.RawMessage) types.ToolResult {
		var a struct {
			Pattern string `json:"pattern"`
			Include string `json:"include"`
			Path    string `json:"path"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return fail("Invalid arguments", err.Error())
		}
		if strings.TrimSpace(a.Pattern) == "" {
			return fail("Invalid arguments", "pattern is required.")
		}
		var q goQuery
		if err := json.Unmarshal(args, &q); err != nil {
			return fail("Invalid symbol query", err.Error())
		}
		label := "Lexical matches (ripgrep)"
		if q.Action != "" && q.Action != "lexical" {
			if ctx.Gopls != "" {
				return goLocations(ctx, q)
			}
			label = "Lexical fallback only (no authorized gopls)"
		}
		searchPath := a.Path
		if searchPath == "" {
			searchPath = ctx.RootDir
		}
		resolved, reason := ResolveReadPath(searchPath, ctx)
		if reason != "" {
			return fail("Search blocked", reason)
		}
		info, err := os.Stat(resolved)
		if err != nil {
			return fail("Search failed", err.Error())
		}
		// Enumerate filenames without reading content. External glob syntax
		// and directory aliases cannot replace the application's read policy.
		listArgs := []string{"--files", "--null", "--hidden", "--no-follow"}
		if a.Include != "" {
			listArgs = append(listArgs, "-g", a.Include)
		}
		listArgs = append(listArgs, "-g", "!**/.git/**", "-g", "!**/node_modules/**", "--", resolved)
		listed := runCommandRaw(ctx.Context(), ctx.RootDir, 0, "rg", listArgs...)
		if !listed.success && listed.exitCode != 1 {
			return fail("Search failed", security.Redact(listed.combined()))
		}
		var permitted []string
		for _, file := range strings.Split(listed.stdout, "\x00") {
			if file == "" {
				continue
			}
			original := searchPath
			if info.IsDir() {
				rel, err := filepath.Rel(resolved, file)
				if err != nil {
					return fail("Search failed", err.Error())
				}
				original += string(filepath.Separator) + rel
			}
			if _, reason := ResolveReadPath(original, ctx); reason != "" {
				continue
			}
			canonical, reason := ResolveReadPath(file, ctx)
			if reason != "" {
				continue
			}
			permitted = append(permitted, canonical)
		}
		var output strings.Builder
		for start := 0; start < len(permitted); start += 128 {
			end := min(start+128, len(permitted))
			argv := []string{"-n", "--with-filename", "--no-heading", "--color", "never", "--", a.Pattern}
			argv = append(argv, permitted[start:end]...)
			res := execArgv(ctx.Context(), ctx.RootDir, 0, "rg", argv...)
			if !res.success && res.exitCode != 1 {
				return fail("Symbol search failed", res.combined())
			}
			output.WriteString(res.combined())
		}
		if output.Len() == 0 {
			return types.ToolResult{Display: label, LLMResult: label + " · No matches found."}
		}
		return types.ToolResult{Display: label, LLMResult: label + "\n" + output.String()}
	},
}

func isBinary(buf []byte) bool {
	n := len(buf)
	if n > 8000 {
		n = 8000
	}
	return bytes.IndexByte(buf[:n], 0) != -1
}
