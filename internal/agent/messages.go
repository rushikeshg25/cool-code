package agent

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
)

// waitingLabel is what the activity line says while a request is in flight.
//
// This used to pick at random from a list of flavour text: "Consulting the
// oracle…", "Scanning the matrix…", "Distilling digital wisdom…". None of it
// described anything, it changed every turn for no reason, and in a tool that
// works on code, "oracle" reads as the database. A status line should say what
// is happening; the caller adds elapsed time to it.
func waitingLabel() string { return "Thinking…" }

var toolLabels = map[string]string{
	"read_tool_output":        "Reading command output",
	"check_format":            "Checking Go formatting",
	"git_history":             "Reading Git history",
	"dependency_graph":        "Mapping imports",
	"diagnostics":             "Checking Go diagnostics",
	"read_file":               "Reading file",
	"open_file_at":            "Reading file",
	"edit_file":               "Editing file",
	"apply_patch":             "Applying patch",
	"validate_patch":          "Checking patch",
	"background_process":      "Managing background process",
	"browser":                 "Using browser",
	"question":                "Waiting for input",
	"new_file":                "Creating file",
	"rename_file":             "Renaming file",
	"list_recent_files":       "Listing recent files",
	"replace_in_files":        "Replacing across files",
	"new_module":              "Scaffolding module",
	"glob":                    "Finding files",
	"grep":                    "Searching contents",
	"find_symbol":             "Searching symbols",
	"shell_command":           "Running command",
	"run_tests":               "Running tests",
	"lint_fix":                "Running lint/format",
	"format_file":             "Formatting file",
	"add_script":              "Updating package.json",
	"git_status":              "Checking git status",
	"git_diff":                "Reading git diff",
	"git_commit":              "Creating commit",
	"project_summary":         "Summarizing project",
	"generate_readme_section": "Updating README",
	"use_skill":               "Loading skill",
	"web_fetch":               "Fetching page",
	"web_search":              "Searching the web",
}

// ToolActivityLabel exposes only file targets. Commands and search strings
// may contain secrets. Live and resumed activity use the same safe label.
func ToolActivityLabel(root string, call llm.ToolCall) string {
	label := strings.TrimSuffix(toolStatus(call.Name), "…")
	var path string
	switch call.Name {
	case "read_file", "open_file_at", "format_file":
		var a struct{ AbsolutePath, Path string }
		_ = json.Unmarshal(call.Arguments, &a)
		path = a.AbsolutePath
		if path == "" && call.Name != "format_file" {
			path = a.Path
		}
	case "edit_file", "new_file", "git_diff":
		var a struct{ FilePath string }
		_ = json.Unmarshal(call.Arguments, &a)
		path = a.FilePath
	}
	if path == "" {
		return label
	}
	if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
		path = rel
	}
	return label + "  " + security.SanitizeLine(security.Redact(path))
}

func toolStatus(name string) string {
	if label, ok := toolLabels[name]; ok {
		return label + "…"
	}
	return "Working…"
}
