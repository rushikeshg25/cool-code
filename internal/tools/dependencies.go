package tools

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

var dependencyGraphTool = Tool{Name: "dependency_graph", ReadOnly: true,
	Description: "Go source map of direct importers and likely tests. Advisory only, never narrow a requested suite.",
	Schema:      obj(map[string]any{"filePath": strProp("Go file or package directory in the nearest module.")}, "filePath"),
	Execute: func(ctx Context, raw json.RawMessage) types.ToolResult {
		var a struct{ FilePath string }
		if json.Unmarshal(raw, &a) != nil || a.FilePath == "" {
			return fail("Missing target", "Specify a Go file or directory.")
		}
		path, err := sourcePath(ctx, a.FilePath)
		if err != nil {
			return fail("Invalid target", "Choose a permitted Go path.")
		}
		info, err := os.Stat(path)
		if err != nil || (!info.IsDir() && filepath.Ext(path) != ".go") {
			return fail("Invalid target", "Choose a Go file or package directory.")
		}
		if !info.IsDir() {
			path = filepath.Dir(path)
		}
		module := ctx.RootDir
		for d := path; ; d = filepath.Dir(d) {
			if _, err := os.Lstat(filepath.Join(d, "go.mod")); err == nil {
				module = d
				break
			}
			if d == ctx.RootDir || filepath.Dir(d) == d {
				break
			}
		}
		rawMod, err := sourceBytes(ctx, filepath.Join(module, "go.mod"), 1<<20)
		var mod string
		if err == nil {
			for _, line := range strings.Split(string(rawMod), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 2 && fields[0] == "module" {
					mod = strings.Trim(fields[1], "\"")
					break
				}
			}
		}
		if mod == "" {
			return fail("Missing Go module", "Cannot read a module declaration for this path.")
		}
		rel, _ := filepath.Rel(module, path)
		target := mod
		if rel != "." {
			target += "/" + filepath.ToSlash(rel)
		}
		impacted := map[string]bool{path: true}
		var importers, tests []string
		partial := false
		count, remaining := 0, 32<<20
		err = filepath.WalkDir(module, func(name string, d fs.DirEntry, err error) error {
			if ctx.Context().Err() != nil {
				return ctx.Context().Err()
			}
			if err != nil {
				partial = true
				return nil
			}
			count++
			if count > 30000 || remaining <= 0 {
				partial = true
				return filepath.SkipAll
			}
			if d.IsDir() {
				if name == module {
					return nil
				}
				if strings.HasPrefix(d.Name(), ".") || d.Name() == "vendor" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				if _, err := sourcePath(ctx, name); err != nil {
					partial = true
					return filepath.SkipDir
				}
				if _, err := os.Lstat(filepath.Join(name, "go.mod")); err == nil {
					partial = true
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(name) != ".go" || !d.Type().IsRegular() {
				return nil
			}
			src, err := sourceBytes(ctx, name, 1<<20)
			if err != nil {
				partial = true
				return nil
			}
			remaining -= len(src)
			relative, _ := filepath.Rel(ctx.RootDir, name)
			if strings.HasSuffix(name, "_test.go") {
				tests = append(tests, name)
			}
			file, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
			if err != nil {
				partial = true
				return nil
			}
			for _, imp := range file.Imports {
				if s, _ := strconv.Unquote(imp.Path.Value); s == target {
					impacted[filepath.Dir(name)] = true
					if len(importers) < 100 {
						importers = append(importers, security.Redact(relative))
					} else {
						partial = true
					}
					break
				}
			}
			return nil
		})
		if err != nil {
			return fail("Dependency scan interrupted", err.Error())
		}
		var affected []string
		for _, test := range tests {
			if impacted[filepath.Dir(test)] {
				rel, _ := filepath.Rel(ctx.RootDir, test)
				affected = append(affected, security.Redact(rel))
				if len(affected) == 100 {
					partial = true
					break
				}
			}
		}
		sort.Strings(affected)
		return jsonResult("Go dependencies · "+itoa(len(importers))+" direct importers", map[string]any{"package": security.Redact(target), "direct_importers": importers, "likely_tests": affected, "partial": partial, "reason": "Exact Go imports in this module. Tests in the target and directly importing packages may be affected. Build tags, generated code and transitive edges are not resolved. Keep the requested suite."}, false)
	}}
