package tools

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

var gitStatusTool = Tool{
	Name:        "git_status",
	Description: "Shows a git status summary.",
	ReadOnly:    true,
	Schema:      obj(map[string]any{}),
	Execute: func(ctx Context, _ json.RawMessage) types.ToolResult {
		res := execArgv(ctx.Context(), ctx.RootDir, 0, "git", gitRead("status", "--short", "-b")...)
		display := "Git status"
		if !res.success {
			display = "Git status failed"
			if strings.Contains(res.stderr, "not a git repository") {
				display = "No Git repository here · open a checkout to use Git status"
			}
		}
		return types.ToolResult{Display: display, LLMResult: res.combined(), Failed: !res.success}
	},
}

var gitDiffTool = Tool{
	Name:        "git_diff",
	Description: "Shows a git diff. Optionally specify a file path and/or the staged diff.",
	ReadOnly:    true,
	Schema: obj(map[string]any{
		"filePath": strProp("Absolute path to a file to diff (optional)."),
		"base":     strProp("Diff HEAD from its merge base with this local revision."), "commit": strProp("Single local commit compared to its first parent."),
		"staged": boolProp("If true, show the staged diff."),
	}),
	Execute: func(ctx Context, args json.RawMessage) types.ToolResult {
		var a struct {
			FilePath     string `json:"filePath"`
			Base, Commit string
			Staged       bool `json:"staged"`
		}
		if json.Unmarshal(args, &a) != nil || a.Commit != "" && a.Base != "" || a.Staged && (a.Commit != "" || a.Base != "") {
			return fail("Invalid diff", "Select one target.")
		}
		gitArgs := gitRead("diff", "--no-renames", "--no-ext-diff", "--no-textconv", "--no-color", "--ignore-submodules=all")
		if a.Commit != "" || a.Base != "" {
			ref, err := revision(ctx, a.Commit+a.Base)
			if err != nil {
				return fail("Invalid revision", err.Error())
			}
			if a.Base != "" {
				gitArgs = append(gitArgs, ref+"...HEAD")
			} else {
				parents := execArgv(ctx.Context(), ctx.RootDir, 0, "git", gitRead("rev-list", "--parents", "-1", ref)...)
				fields := strings.Fields(parents.stdout)
				if !parents.success || len(fields) == 0 {
					return fail("Invalid commit", "Cannot read commit parents.")
				}
				if len(fields) == 1 {
					gitArgs = gitRead("diff-tree", "--root", "-r", "-p", "--no-commit-id", "--no-renames", "--no-ext-diff", "--no-textconv", ref)
				} else {
					gitArgs = append(gitArgs, fields[1], ref)
				}
			}
		}
		if a.Staged {
			gitArgs = append(gitArgs, "--staged")
		}
		selection := "."
		if a.FilePath != "" {
			resolved, reason := ResolveReadPath(a.FilePath, ctx)
			if reason != "" {
				return fail("Invalid path", reason)
			}
			selection = ":(literal)" + filepath.ToSlash(toRelative(resolved, ctx.RootDir))
		}
		// Git wildmatch and our doublestar policy have different grammars
		// (notably braces). Enumerate names only, then apply the actual policy
		// before requesting any content. Disable renames so excluded source
		// content cannot be included via a permitted destination's rename diff.
		listArgs := append(append([]string{}, gitArgs...), "--name-only", "-z", "--", selection)
		listed := runCommandRaw(ctx.Context(), ctx.RootDir, 0, "git", listArgs...)
		if !listed.success {
			return fail("Git diff failed", security.Redact(listed.combined()))
		}
		var permitted []string
		for _, name := range strings.Split(listed.stdout, "\x00") {
			if name == "" {
				continue
			}
			if _, err := sourcePath(ctx, name); err == nil {
				permitted = append(permitted, ":(literal)"+name)
			}
		}
		if len(permitted) == 0 {
			return types.ToolResult{Display: "Git diff", LLMResult: "No permitted changes."}
		}
		// Bound argv size while preserving all permitted file changes.
		var output strings.Builder
		for start := 0; start < len(permitted); start += 128 {
			end := min(start+128, len(permitted))
			argv := append(append([]string{}, gitArgs...), "--")
			argv = append(argv, permitted[start:end]...)
			result := execute(ctx.Context(), ctx.RootDir, 0, true, "git", argv...)
			if !result.success {
				return fail("Git diff failed", result.combined())
			}
			output.WriteString(result.combined())
			if result.gap || output.Len() > 256<<10 {
				output.WriteString("\n[Partial diff, request individual paths.]")
				break
			}
		}
		return types.ToolResult{Display: "Git diff", LLMResult: output.String()}
	},
}

var gitCommitTool = Tool{
	Name:        "git_commit",
	Description: "Stages files and creates a git commit.",
	Mutating:    true,
	Schema: obj(map[string]any{
		"message": strProp("Commit message."),
		"all":     boolProp("If true, stage all changes."),
		"files":   arrProp("Array of absolute file paths to stage."),
	}, "message"),
	Execute: func(ctx Context, args json.RawMessage) types.ToolResult {
		var a struct {
			Message string   `json:"message"`
			All     bool     `json:"all"`
			Files   []string `json:"files"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return fail("Invalid arguments", err.Error())
		}
		if strings.TrimSpace(a.Message) == "" {
			return fail("Invalid arguments", "Commit message is required.")
		}
		if a.All {
			if res := execArgv(ctx.Context(), ctx.RootDir, 0, "git", "add", "-A"); !res.success {
				return types.ToolResult{Display: "Git add failed", LLMResult: res.combined(), Failed: true}
			}
		} else if len(a.Files) > 0 {
			addArgs := []string{"add", "--"}
			for _, f := range a.Files {
				if v := EnsureAbsoluteWithinRoots(f, ctx.Roots()); v != "" {
					return fail("Invalid path", v)
				}
				addArgs = append(addArgs, pathArg(toRelative(f, ctx.RootDir)))
			}
			if res := execArgv(ctx.Context(), ctx.RootDir, 0, "git", addArgs...); !res.success {
				return types.ToolResult{Display: "Git add failed", LLMResult: res.combined(), Failed: true}
			}
		}
		res := execArgv(ctx.Context(), ctx.RootDir, 0, "git", "commit", "-m", a.Message)
		display := "Commit created"
		if !res.success {
			display = "Commit failed"
		}
		return types.ToolResult{Display: display, LLMResult: res.combined(), Failed: !res.success}
	},
}
