package main

import (
	"slices"
	"strings"

	"gioui.org/layout"
	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// Include denied and deferred tools, even when the model cannot see them.
// The legacy read alias is still a valid target for resetting a rule.
var ruleNames = func() []string {
	names := []string{"view_image", "tool_search", "spawn_agent", "open_file_at"}
	for _, t := range tools.All {
		names = append(names, t.Name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}()

type toolRule struct {
	name, action string
	inherited    bool
}

func snapshotRules(p *agent.Processor) []toolRule {
	inherited := p.InheritedDenials()
	rules := make([]toolRule, 0, len(ruleNames))
	for _, name := range ruleNames {
		rules = append(rules, toolRule{name, p.Rule(name), slices.Contains(inherited, name)})
	}
	return rules
}

func (r toolRule) label() string {
	switch r.action {
	case "ask":
		return "Ask first"
	case "deny":
		if r.inherited {
			return "Denied · inherited"
		}
		return "Denied"
	default:
		return "Default"
	}
}

func (s *screen) toolRuleRows() []W {
	q := strings.ToLower(strings.TrimSpace(s.pageSearch.Text()))
	var rows []W
	for _, rule := range s.toolRules {
		if !strings.Contains(rule.name, q) {
			continue
		}
		selected := rule.name == q
		rows = append(rows, wide(s.click("tool-rule-"+rule.name, s.idle(func() {
			s.pageSearch.SetText(rule.name)
			s.pageSearch.SetCaret(s.pageSearch.Len(), 0)
			s.focus = &s.pageSearch
			s.pageError = ""
			s.panelList.ScrollTo(0)
		}), func(bg, fg ink) W {
			if rule.action == "deny" {
				fg = s.warn
			} else if rule.action == "ask" {
				fg = s.accentText
			}
			return surface(bg, ink{}, 6, pad(10, 8, row(flex(s.label(rule.name, 13, s.fg, selected)), gap(6), rigid(s.label(rule.label(), 12, fg, false)))))
		}, selected)))
	}
	if len(rows) == 0 {
		return []W{pad(9, 6, s.caption("No tools match this name.", s.muted))}
	}
	return rows
}

func (s *screen) ruleEditor(g C) D {
	rule := func(action, label string) layout.FlexChild {
		return rigid(s.click("rule-"+action, s.permissionAction(action), func(bg, fg ink) W {
			return surface(bg, s.border, 7, pad(10, 8, s.label(label, 13, fg, false)))
		}, false))
	}
	clear := s.toolButton("clear-rule-filter", "Clear filter", icons.NavigationClose, func() {
		s.pageSearch.SetText("")
		s.pageError = ""
		s.focus = &s.pageSearch
		s.panelList.ScrollTo(0)
	})
	input := row(flex(s.formEdit(&s.pageSearch, "Search tools or enter a name")), rigid(clear))
	controls := row(rule("ask", "Ask first"), gap(6), rule("deny", "Deny"), gap(6), rule("reset", "Reset"))
	if g.Constraints.Max.X < g.Dp(590) {
		return col(rigid(input), gap(6), rigid(controls))(g)
	}
	return row(flex(input), gap(6), rigid(controls))(g)
}
