package agent

import (
	"crypto/sha256"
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

// Rank once at the user turn boundary. Calls from this turn already
// appear in the messages. Moving their paths into the system prompt would
// invalidate the shared prefix on each new read.
type focusedMap struct {
	epoch uint64
	turn  int
	paths []focusedPath
}

type focusedPath struct {
	path    string
	digest  [sha256.Size]byte
	symbols string
}

func (c *contextManager) relevantPaths() string {
	if len(c.index) == 0 {
		return ""
	}
	turn := len(c.messages) - 1
	for turn >= 0 && c.messages[turn].Role != llm.RoleUser {
		turn--
	}
	if turn < 0 {
		return ""
	}
	if c.focus == nil || c.focus.epoch != c.historyEpoch || c.focus.turn != turn {
		c.focus = &focusedMap{epoch: c.historyEpoch, turn: turn, paths: c.rankPaths(turn)}
	}
	var b strings.Builder
	var buf [16384]byte
	for i := range c.focus.paths {
		if b.Len() >= 5600 {
			break
		}
		file := &c.focus.paths[i]
		b.WriteString(file.path)
		if symbols := c.symbols(file, buf[:]); symbols != "" {
			b.WriteString(" · " + symbols)
		}
		b.WriteByte('\n')
	}
	return shorten(b.String(), 6000)
}

func (c *contextManager) rankPaths(turn int) []focusedPath {
	var terms []string
	recent := make(map[string]bool)
	for i := turn; i >= 0 && i > turn-24; i-- {
		m := c.messages[i]
		if m.Role == llm.RoleUser && len(terms) == 0 {
			terms = keywords.FindAllString(strings.ToLower(m.Text), 16)
		}
		for _, call := range m.ToolCalls {
			var args struct{ AbsolutePath, FilePath, Path string }
			if json.Unmarshal(call.Arguments, &args) == nil {
				if call.Name == "read_file" && args.Path != "" {
					if filepath.IsLocal(args.Path) {
						recent[filepath.Clean(args.Path)] = true
					} else {
						args.AbsolutePath = args.Path
					}
				}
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
	paths := make([]focusedPath, len(best))
	for i, hit := range best {
		paths[i].path = hit.path
	}
	return paths
}

// Always resolve and read the allowed prefix, including after external
// edits. Reuse only declaration extraction, never file data or permissions.
func (c *contextManager) symbols(file *focusedPath, buf []byte) string {
	rel := file.path
	switch filepath.Ext(rel) {
	case ".go", ".py", ".js", ".ts", ".tsx", ".jsx", ".java", ".rs", ".kt", ".cs", ".cpp", ".rb":
	default:
		return ""
	}
	full := filepath.Join(c.rootDir, rel)
	ctx := tools.Context{RootDir: c.rootDir, Config: c.cfg, GitIgnore: c.gitIgnore}
	path, why := tools.ResolveReadPath(full, ctx)
	if why != "" || path != full {
		return ""
	}
	raw, err := boundedRead(path, buf)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	if digest != file.digest {
		var names []string
		for _, match := range declarations.FindAllSubmatch(raw, 8) {
			names = append(names, shorten(string(match[1]), 64))
		}
		file.digest = digest
		file.symbols = strings.Join(names, ", ")
	}
	return security.Redact(file.symbols)
}

func boundedRead(path string, buf []byte) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	n, err := io.ReadFull(f, buf)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		err = nil
	}
	return buf[:n], err
}
