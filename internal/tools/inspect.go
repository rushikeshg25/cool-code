package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"

	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// Resolve both names before reading. Limit the actual read even if the file
// grows after Stat. Never open devices, pipes or sockets as source files.
func sourcePath(ctx Context, path string) (string, error) {
	if err := ctx.Context().Err(); err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) {
		path = ctx.RootDir + string(filepath.Separator) + path
	}
	p, why := ResolveReadPath(path, ctx)
	if why != "" {
		return "", errors.New(why)
	}
	for _, name := range []string{path, p} {
		rel, err := filepath.Rel(ctx.RootDir, name)
		if err != nil || !filepath.IsLocal(rel) || (ctx.GitIgnore != nil && ctx.GitIgnore(rel)) || protectedWrite(name, []string{ctx.RootDir}) != "" {
			return "", errors.New("path excluded or outside the project")
		}
	}
	return p, nil
}
func sourceBytes(ctx Context, path string, limit int64) ([]byte, error) {
	p, err := sourcePath(ctx, path)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return nil, errors.New("expected a readable regular file within size limit")
	}
	root, err := os.OpenRoot(ctx.RootDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	rel, err := filepath.Rel(ctx.RootDir, p)
	if err != nil {
		return nil, err
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("file exceeds limit")
	}
	return b, err
}
func jsonResult(display string, data any, failed bool) types.ToolResult {
	b, err := json.Marshal(data)
	if err != nil {
		return fail("Encoding error", err.Error())
	}
	return types.ToolResult{Display: display, LLMResult: string(b), Failed: failed}
}

var checkFormatTool = Tool{Name: "check_format", ReadOnly: true,
	Description: "Check Go formatting and syntax without executing commands or writing. Preserves earlier test evidence.",
	Schema:      obj(map[string]any{"paths": arrProp("1–32 Go files in the project."), "finishSummary": strProp("Optional final answer conditional on a clean check, prior tests and independent verification.")}, "paths"),
	Execute: func(ctx Context, args json.RawMessage) types.ToolResult {
		var a struct{ Paths []string }
		if json.Unmarshal(args, &a) != nil || len(a.Paths) == 0 || len(a.Paths) > 32 {
			return fail("Invalid paths", "Specify 1–32 Go files.")
		}
		dirty := []string{}
		syntax := map[string]string{}
		for _, path := range a.Paths {
			if filepath.Ext(path) != ".go" {
				return fail("Unsupported format", "Only Go files are supported.")
			}
			b, err := sourceBytes(ctx, path, 2<<20)
			if err != nil {
				return fail("Cannot check format", security.Redact(err.Error()))
			}
			name := security.Redact(path)
			if _, err := parser.ParseFile(token.NewFileSet(), "", b, parser.SkipObjectResolution); err != nil {
				syntax[name] = security.Redact(err.Error())
				continue
			}
			clean, err := format.Source(b)
			if err != nil {
				syntax[name] = security.Redact(err.Error())
			} else if !bytes.Equal(clean, b) {
				dirty = append(dirty, name)
			}
		}
		return jsonResult(fmt.Sprintf("Go format · %d unformatted · %d syntax errors", len(dirty), len(syntax)), map[string]any{"needs_format": dirty, "syntax_errors": syntax}, len(dirty)+len(syntax) > 0)
	}}
