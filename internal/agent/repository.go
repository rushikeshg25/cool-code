package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/project"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

// Keep the small repository tree unchanged. For larger projects, retain a
// private path index and send a bounded overview plus task-relevant paths.
type repoPath struct{ path, lower string }

func indexRepo(root string, check project.GitIgnoreChecker, depth int) (string, []repoPath) {
	var index []repoPath
	tree := project.FolderStructure(root, func(path string) bool {
		switch filepath.Base(path) {
		case ".git", ".coolcode", "node_modules", ".venv", "__pycache__":
			return true
		}
		if strings.HasPrefix(filepath.Base(path), "token-usage-dev-") || check(path) {
			return true
		}
		index = append(index, repoPath{path, strings.ToLower(path)})
		return false
	}, depth)
	if len(tree) <= 12000 {
		return tree, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s/ (%d entries, focused map. Use glob, grep and dependency_graph for Go importers.)\n", filepath.Base(root), len(index))
	for _, path := range index {
		if !strings.ContainsRune(path.path, filepath.Separator) && b.Len()+len(path.path) < 5600 {
			b.WriteString(path.path + "\n")
		}
	}
	return b.String(), index
}

var keywords = regexp.MustCompile(`[[:alnum:]]{3,}`)
var declarations = regexp.MustCompile(`(?m)^[\t ]*(?:export |pub |async |public |private |static |default )*(?:func(?: \([^)]*\))?|function|class|type|interface|def|struct|fn|enum)\s+([[:alpha:]_][[:alnum:]_]*)`)

func (c *contextManager) relevantPaths() string {
	if len(c.index) == 0 {
		return ""
	}
	var terms []string
	recent := make(map[string]bool)
	for i := len(c.messages) - 1; i >= 0 && i >= len(c.messages)-24; i-- {
		m := c.messages[i]
		if m.Role == llm.RoleUser && len(terms) == 0 {
			terms = keywords.FindAllString(strings.ToLower(m.Text), 16)
		}
		for _, call := range m.ToolCalls {
			var args struct{ AbsolutePath, FilePath string }
			if json.Unmarshal(call.Arguments, &args) == nil {
				for _, path := range []string{args.AbsolutePath, args.FilePath} {
					if rel, err := filepath.Rel(c.rootDir, path); err == nil {
						recent[rel] = true
					}
				}
			}
		}
	}
	type hit struct {
		path  string
		score int
	}
	var best []hit
	for _, file := range c.index {
		score := 0
		if recent[file.path] {
			score += 1000
		}
		for _, t := range terms {
			if strings.Contains(file.lower, t) {
				score += len(t)
			}
		}
		if score == 0 {
			continue
		}
		if len(best) == 16 && best[15].score >= score {
			continue
		}
		best = append(best, hit{file.path, score})
		sort.SliceStable(best, func(i, j int) bool { return best[i].score > best[j].score })
		if len(best) > 16 {
			best = best[:16]
		}
	}
	var b strings.Builder
	for _, file := range best {
		if b.Len() >= 5600 {
			break
		}
		b.WriteString(file.path)
		if symbols := c.symbols(file.path); len(symbols) > 0 {
			b.WriteString(" · " + strings.Join(symbols, ", "))
		}
		b.WriteByte('\n')
	}
	return shorten(b.String(), 6000)
}

func (c *contextManager) symbols(rel string) []string {
	switch filepath.Ext(rel) {
	case ".go", ".py", ".js", ".ts", ".tsx", ".jsx", ".java", ".rs", ".kt", ".cs", ".cpp", ".rb":
	default:
		return nil
	}
	full := filepath.Join(c.rootDir, rel)
	ctx := tools.Context{RootDir: c.rootDir, Config: c.cfg, GitIgnore: c.gitIgnore}
	path, why := tools.ResolveReadPath(full, ctx)
	if why != "" || path != full {
		return nil
	}
	raw, err := boundedRead(path, 16384)
	if err != nil {
		return nil
	}
	var names []string
	for _, match := range declarations.FindAllSubmatch(raw, 8) {
		names = append(names, security.Redact(shorten(string(match[1]), 64)))
	}
	return names
}

func boundedRead(path string, n int) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(n)))
}
