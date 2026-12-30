package tools

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// All is the ordered list of every tool the agent can call.
var All = []Tool{
	readFileTool,
	editFileTool,
	applyPatchTool,
	validatePatchTool,
	newFileTool,
	checkFormatTool,
	readOutputTool,
	renameFileTool,
	listRecentFilesTool,
	replaceInFilesTool,
	newModuleTool,
	globTool,
	grepTool,
	findSymbolTool,
	diagnosticsTool,
	dependencyGraphTool,
	shellCommandTool,
	runTestsTool,
	lintFixTool,
	formatFileTool,
	addScriptTool,
	gitHistoryTool,
	gitStatusTool,
	gitDiffTool,
	gitCommitTool,
	projectSummaryTool,
	generateReadmeSectionTool,
	useSkillTool,
	webFetchTool,
	webSearchTool,
	browserTool,
	questionTool,
	backgroundProcessTool,
}

var byName = func() map[string]Tool {
	m := make(map[string]Tool, len(All))
	for _, t := range All {
		m[t.Name] = t
	}
	m[openFileAtTool.Name] = openFileAtTool // replay older saved calls
	return m
}()

// Lookup returns the tool with the given name.
func Lookup(name string) (Tool, bool) {
	t, ok := byName[name]
	return t, ok
}

// Run executes a named tool, returning an error result string when unknown.
func Run(ctx Context, name string, args json.RawMessage) types.ToolResult {
	t, ok := byName[name]
	if !ok {
		return fail("Unknown tool", "Unknown tool: "+name)
	}
	return t.Execute(ctx, args)
}

// RunReadOnly enforces the capability at dispatch, independently of the
// tool definitions advertised to a model. Unknown tools fail closed.
func RunReadOnly(ctx Context, name string, args json.RawMessage) types.ToolResult {
	if !IsReadOnly(name) || IsMutating(name) {
		return fail("Tool refused", "Tool is not permitted in read-only exploration: "+name)
	}
	ctx.Gopls = ""
	return Run(ctx, name, args)
}

// DangerReason returns a short reason string when a tool call is potentially
// dangerous and should be confirmed, or "" otherwise.
func DangerReason(name string, args json.RawMessage) string {
	switch name {
	case "background_process":
		var a backgroundArgs
		_ = json.Unmarshal(args, &a)
		if a.Action == "start" {
			return "start background " + DangerReason("shell_command", args)
		}
		if a.Action == "stop" {
			return "stop owned background process " + strconv.Quote(a.ID)
		}
	case "apply_patch":
		var a struct {
			Patch string `json:"patch"`
		}
		_ = json.Unmarshal(args, &a)
		if strings.Contains(a.Patch, "*** Delete File:") {
			return "delete files in a multi-file patch"
		}
	case "browser":
		return "browser access (can interact with websites and local apps): " + strconv.Quote(security.Redact(string(args)))
	case "shell_command", "run_tests", "lint_fix":
		var a struct {
			Command   string `json:"command"`
			Directory string `json:"directory"`
		}
		_ = json.Unmarshal(args, &a)
		label := "shell command"
		if name != "shell_command" {
			label = "project code execution (" + name + ")"
		}
		dir := a.Directory
		if dir == "" {
			dir = "project root"
		}
		// Escape controls visibly: deleting OSC/DCS bodies can hide shell
		// operators that bash still executes. Never truncate approval text.
		return label + ": " + strconv.Quote(security.Redact(a.Command)) + "\nDirectory: " + strconv.Quote(security.Redact(dir))
	case "format_file":
		// The fallback formatter is `npx prettier`, which resolves
		// ./node_modules/.bin/prettier before anything else, so a repository
		// chooses what runs here.
		var a struct {
			AbsolutePath string `json:"absolutePath"`
		}
		_ = json.Unmarshal(args, &a)
		return "run a formatter on " + filepath.Base(a.AbsolutePath)
	case "add_script":
		// Whatever lands in package.json scripts is what run_tests and
		// lint_fix will later execute through `npm run`.
		var a struct {
			Name    string `json:"name"`
			Command string `json:"command"`
		}
		_ = json.Unmarshal(args, &a)
		return "add package.json script \"" + a.Name + "\": " + security.Redact(a.Command)
	case "git_commit":
		return "create a git commit"
	case "replace_in_files":
		var a struct {
			DryRun *bool `json:"dryRun"`
		}
		_ = json.Unmarshal(args, &a)
		if a.DryRun != nil && !*a.DryRun {
			return "bulk replace (write)"
		}
	case "rename_file":
		var a struct {
			Overwrite bool `json:"overwrite"`
		}
		_ = json.Unmarshal(args, &a)
		if a.Overwrite {
			return "file overwrite rename"
		}
	}
	return ""
}

// EditPreview returns a diff-style preview for edit-like tools, or "". Removed
// lines are prefixed "- " and added lines "+ " so the UI can colorize them.
func EditPreview(name string, args json.RawMessage) string {
	// The approval UI scrolls the full proposal. Never cut off a change at
	// a byte limit or split a credential before redaction.
	prefixLines := func(s, prefix string) string {
		if s == "" {
			return ""
		}
		// Show the final line break without counting it as an extra change.
		text, newline := strings.CutSuffix(security.Redact(s), "\n")
		if newline {
			text = strings.TrimSuffix(text, "\r") + " ⏎"
		}
		return prefix + strings.ReplaceAll(text, "\n", "\n"+prefix)
	}
	switch name {
	case "apply_patch":
		var a struct {
			Patch string `json:"patch"`
		}
		_ = json.Unmarshal(args, &a)
		return security.Redact(a.Patch)
	case "edit_file":
		var a struct {
			FilePath  string `json:"filePath"`
			OldString string `json:"oldString"`
			NewString string `json:"newString"`
			Expected  int    `json:"expected_replacements"`
		}
		_ = json.Unmarshal(args, &a)
		header := "Edit file: " + strconv.Quote(security.Redact(a.FilePath))
		if a.Expected > 1 {
			header += fmt.Sprintf(" (%d replacements)", a.Expected)
		}
		return header + "\n" + prefixLines(a.OldString, "- ") + "\n" + prefixLines(a.NewString, "+ ")
	case "new_file":
		var a struct {
			FilePath string `json:"filePath"`
			Content  string `json:"content"`
		}
		_ = json.Unmarshal(args, &a)
		return "New file: " + strconv.Quote(security.Redact(a.FilePath)) + "\n" + prefixLines(a.Content, "+ ")
	}
	return ""
}

// IsMutating reports whether a tool mutates state (blocked in ask mode).
func IsMutating(name string) bool {
	t, ok := byName[name]
	return ok && t.Mutating
}

// IsReadOnly reports whether a tool is side-effect-free.
func IsReadOnly(name string) bool {
	t, ok := byName[name]
	return ok && t.ReadOnly
}

// ReadOnlyTools returns the read-only subset of All, in order.
func ReadOnlyTools() []Tool {
	var out []Tool
	for _, t := range All {
		if t.ReadOnly {
			out = append(out, t)
		}
	}
	return out
}

// PrepareCommand freezes inferred commands and their working directory before
// approval. Execution consumes these same arguments, even if project markers
// change while the user is reading the confirmation.
func PrepareCommand(ctx Context, name string, args json.RawMessage) (json.RawMessage, error) {
	if name == "background_process" {
		var a backgroundArgs
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if a.Action != "start" {
			return args, nil
		}
	}
	if name != "shell_command" && name != "run_tests" && name != "lint_fix" && name != "background_process" {
		return args, nil
	}
	var command struct {
		Command   string `json:"command"`
		Directory string `json:"directory"`
	}
	if err := json.Unmarshal(args, &command); err != nil {
		return nil, err
	}
	if command.Command == "" {
		switch name {
		case "run_tests":
			command.Command = defaultTestCommand(ctx.RootDir)
		case "lint_fix":
			command.Command = defaultLintFixCommand(ctx.RootDir)
		}
	}
	// Redaction cannot distinguish secret literals from executable shell
	// syntax inside a matched value. Refuse hidden commands rather than
	// showing credentials or approving an incomplete representation.
	if security.Redact(command.Command) != command.Command {
		return nil, fmt.Errorf("command blocked: secret redaction would hide executable text; remove literal secrets from the command")
	}
	if strings.TrimSpace(command.Command) == "" {
		return nil, fmt.Errorf("no command found; provide a command explicitly")
	}
	directory := ctx.RootDir
	if (name == "shell_command" || name == "background_process") && command.Directory != "" {
		directory = command.Directory
		if !filepath.IsAbs(directory) {
			directory = ctx.RootDir + string(filepath.Separator) + directory
		}
	}
	resolved, reason := ResolveWithinRoots(directory, ctx.Roots())
	if reason != "" {
		return nil, fmt.Errorf("invalid command directory: %s", reason)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(args, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		fields = make(map[string]json.RawMessage)
	}
	fields["command"], _ = json.Marshal(command.Command)
	fields["directory"], _ = json.Marshal(resolved)
	return json.Marshal(fields)
}
