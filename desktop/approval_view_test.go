package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestApprovalPresentation(t *testing.T) {
	root := "/project with spaces"
	project := strconv.Quote(root)
	dir := "\nDirectory: " + project
	scope := "\nOne action · shell_command · " + project
	command := strconv.Quote("echo one\n" + strings.Repeat("x", 800) + "\x1b]0;hidden\x07 && echo two")
	title := "shell command: " + command
	warning := "\nTimeout · 60s requested\nSession approval repeats this exact command here, even if project files change."
	for _, tc := range []struct {
		name          string
		p             prompt
		heading, body string
	}{
		{"shell", prompt{title: title + dir + scope}, "Run shell command?", command},
		{"subdirectory", prompt{title: title + "\nDirectory: \"/project with spaces/sub\"" + scope}, "Run shell command?", command + "\nDirectory: \"/project with spaces/sub\""},
		{"test grant", prompt{title: "project code execution (run_tests): " + command + dir + warning, test: true}, "Run tests?", command + warning},
		{"different scope", prompt{title: title + dir + scope + "-other"}, "Approval required", title + dir + scope + "-other"},
		{"question", prompt{title: title + dir + scope, question: true}, "Question", title + dir + scope},
		{"edit", prompt{title: "Apply this edit once? " + project, detail: "- old\n+ new"}, "Apply this edit once?", "- old\n+ new"},
	} {
		h, location, body := tc.p.presentation(root)
		if h != tc.heading || location != project || body != tc.body {
			t.Errorf("%s: unexpected approval %q, %q, %q", tc.name, h, location, body)
		}
	}
}
