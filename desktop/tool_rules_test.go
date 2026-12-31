package main

import (
	"slices"
	"testing"

	"gioui.org/io/key"
)

func TestRulesIncludeAliasesAndSavedDenials(t *testing.T) {
	w, _ := testWorkspace(t)
	p := w.active.proc
	p.RestoreDenials([]string{"edit_file"})
	p.Permissions([]string{"ask", "open_file_at"})
	p.Permissions([]string{"deny", "read_file"})
	labels := map[string]string{}
	for _, r := range w.info().toolRules {
		labels[r.name] = r.label()
	}
	if labels["edit_file"] != "Denied · inherited" || labels["read_file"] != "Denied" || labels["open_file_at"] != "Denied" || labels["spawn_agent"] != "Default" {
		t.Fatal(labels)
	}
	p.Permissions([]string{"reset", "read_file"})
	for _, r := range w.info().toolRules {
		if (r.name == "read_file" || r.name == "open_file_at") && r.label() != "Ask first" {
			t.Fatal(r)
		}
	}
}

func TestFilterAndSelectToolBeforeChangingRule(t *testing.T) {
	w, _ := testWorkspace(t)
	s, press := keyboard(t)
	s.info = w.info()
	s.editor.SetText("still editing")
	press("A", key.ModShortcut|key.ModShift)
	s.pageSearch.SetText("shell")
	press(key.NameF10, 0)
	if len(s.toolRuleRows()) != 1 {
		t.Fatal("filter")
	}
	s.buttons["rule-deny"].Click()
	press(key.NameF10, 0)
	if s.pageError == "" || s.busy() {
		t.Fatal("partial name applied")
	}
	s.buttons["tool-rule-shell_command"].Click()
	press(key.NameF10, 0)
	if s.pageSearch.Text() != "shell_command" || s.pageError != "" || s.busy() {
		t.Fatal("selection changed a rule")
	}
	s.buttons["rule-ask"].Click()
	press(key.NameF10, 0)
	if !s.busy() || s.current.value != "ask shell_command" || s.editor.Text() != "still editing" {
		t.Fatal("wrong permission request")
	}
	if !slices.IsSorted(ruleNames) {
		t.Fatal("unsorted rules")
	}
}
