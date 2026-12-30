package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"slices"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/layout"
	"gioui.org/widget"
	"github.com/rushikeshg25/cool-code/internal/agent"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

const agentPanel = "Agent"

type agentRun struct {
	name, task, state, report string
	tools, lines              []string
	stop                      context.CancelFunc
	manual                    bool
}

type agentShelf struct {
	runs     []*agentRun
	batch    map[int]*agentRun
	selected *agentRun
	choosing bool
	list     widget.List
}

// The random session ID seeds the name. Reopening a saved conversation
// reproduces it without storing aliases or adding tokens to the model input.
func (c *agentShelf) name(thread, id string) string {
	names := [...]string{"Ada", "Amir", "Anya", "Arlo", "Ash", "Ava", "Bea", "Cleo", "Eli", "Enzo", "Finn", "Ira", "Ivy", "Jay", "Juno", "Kai", "Kiran", "Leo", "Lia", "Luis", "Mei", "Mila", "Mira", "Neel", "Nia", "Noor", "Omar", "Pia", "Ravi", "Remy", "Rina", "Rio", "Rory", "Sam", "Tara", "Theo", "Uma", "Yara", "Zara", "Zoe"}
	h := fnv.New32a()
	_, _ = io.WriteString(h, thread+"\x00"+id)
	used := make(map[string]bool, len(c.runs))
	for _, r := range c.runs {
		used[r.name] = true
	}
	for i := 0; ; i++ {
		name := names[(int(h.Sum32()%uint32(len(names)))+i)%len(names)]
		if i >= len(names) {
			name += fmt.Sprintf(" %d", i/len(names)+1)
		}
		if !used[name] {
			return name
		}
	}
}

func (c *agentShelf) add(thread string, u agent.SubagentProgress) *agentRun {
	r := &agentRun{name: c.name(thread, u.ID), task: u.Task, state: u.State, report: u.Report, manual: u.Index == -1}
	c.runs = append(c.runs, r)
	return r
}

func (c *agentShelf) restore(e event, older bool) {
	if !older {
		*c = agentShelf{}
	}
	n := len(c.runs)
	for _, u := range e.children {
		a := c.add(e.name, u)
		if u.Index >= 0 && u.Index < len(e.messages) {
			e.messages[u.Index].child = a
		}
	}
	if older && len(e.children) > 0 {
		// Names of already visible children must not change on pagination.
		c.runs = append(slices.Clone(c.runs[n:]), c.runs[:n]...)
	}
}

func (c *agentShelf) update(thread string, u agent.SubagentProgress) {
	if c.batch == nil {
		c.batch = make(map[int]*agentRun)
	}
	r := c.batch[u.Index]
	if r == nil {
		if u.Index == -1 {
			// Match the worker's limit on standalone reports.
			seen := 0
			for i := len(c.runs) - 1; i >= 0; i-- {
				if c.runs[i].manual {
					seen++
					if seen == manualReportLimit {
						c.runs = slices.Delete(c.runs, i, i+1)
						break
					}
				}
			}
		}
		r = c.add(thread, u)
		c.batch[u.Index] = r
	}
	if u.Stop != nil {
		r.stop = u.Stop
	}
	r.state = u.State
	if tool, ok := strings.CutPrefix(u.State, "checking "); ok {
		r.tools = append(r.tools, tool)
	}
	switch u.State {
	case "completed", "cancelled", "failed":
		r.stop = nil
		r.report = u.Report
		// Ordered chat results arrive after all siblings finish.
		if r.manual {
			delete(c.batch, u.Index)
		}
	}
}

// A cancelled turn can end before all queued children start.
func (c *agentShelf) finish() {
	for _, r := range c.batch {
		r.stop = nil
		if r.running() {
			r.state = "cancelled"
		}
	}
	c.batch = nil
}

func (c *agentShelf) current() *agentRun {
	if c.selected != nil {
		return c.selected
	}
	if len(c.batch) > 0 {
		for i := len(c.runs) - 1; i >= 0; i-- {
			if c.runs[i].running() {
				return c.runs[i]
			}
		}
	}
	if len(c.runs) > 0 {
		return c.runs[len(c.runs)-1]
	}
	return nil
}

func (a *agentRun) running() bool {
	return a.state != "completed" && a.state != "failed" && a.state != "cancelled"
}
func (a *agentRun) status() string {
	switch a.state {
	case "completed":
		return "Completed"
	case "failed":
		return "Failed"
	case "cancelled":
		return "Stopped"
	case "queued":
		return "Queued"
	case "starting":
		return "Starting"
	}
	return "Working"
}

func (s *screen) inspectAgent(a *agentRun) {
	if a == nil || s.pending != nil {
		return
	}
	if s.panel != agentPanel {
		s.toggleTool(agentPanel)
	}
	s.dock.full = s.alternateOpen || s.chatOptions.FullView
	s.crew.selected = a
	s.crew.choosing = false
	s.crew.list = widget.List{}
}

// Show the selected run and the newest sibling in the available space.
// Keep their order stable as individual jobs finish.
func (s *screen) agentTabs(id string, two bool) []layout.FlexChild {
	a := s.crew.current()
	if a == nil {
		return nil
	}
	runs := s.crew.runs
	n := len(runs) - 1
	button := func(r *agentRun, id string, extra int) layout.FlexChild {
		return rigid(s.agentTab(r, id, s.panel == agentPanel && s.crew.selected == r, max(0, extra)))
	}
	if n <= 0 || !two {
		return []layout.FlexChild{button(a, id, n)}
	}
	first, second := runs[n-1], runs[n]
	if a != first && a != second {
		first = a
	}
	return []layout.FlexChild{button(first, id+"-previous", 0), button(second, id, n-1)}
}

func (s *screen) agentTab(a *agentRun, id string, selected bool, extra int) W {
	label := a.name
	if extra > 0 && !selected {
		label += fmt.Sprintf(" +%d", extra)
	}
	icon := icons.SocialPersonOutline
	if a.running() {
		icon = icons.ImageTimeLapse
	} else if a.state == "failed" {
		icon = icons.AlertErrorOutline
	}
	return s.button(id, label, icon, selected, func() {
		if !selected || s.crew.choosing {
			s.inspectAgent(a)
		}
	})
}

func (s *screen) agentView(g C) D {
	c := &s.crew
	a := c.current()
	if a == nil {
		return D{}
	}
	c.list.Axis = layout.Vertical
	color := s.muted
	if a.running() {
		color = s.accentText
	} else if a.state == "failed" {
		color = s.warn
	}
	head := []layout.FlexChild{rigid(s.label(a.status(), 13, color, true)), space()}
	if n := len(c.runs); n > 1 {
		t := fmt.Sprintf("%d of %d", slices.Index(c.runs, a)+1, n)
		head = append(head, rigid(s.button("pick-agent", t, icons.NavigationExpandMore, c.choosing, func() {
			c.choosing = !c.choosing
			c.list = widget.List{}
		})))
	}
	if a.running() {
		stop := a.stop
		if a.manual {
			stop = s.stop
		}
		if stop != nil {
			head = append(head, rigid(s.button("stop-agent", "Stop", icons.AVStop, false, stop)))
		}
	} else if a.report != "" {
		head = append(head, rigid(s.button("copy-agent", "Copy", icons.ContentContentCopy, false, func() {
			g.Execute(clipboard.WriteCmd{Type: "text/plain", Data: io.NopCloser(strings.NewReader(a.report))})
		})))
	}
	var body W
	if c.choosing {
		body = s.list(&c.list, len(c.runs), func(g C, i int) D {
			r := c.runs[len(c.runs)-1-i]
			return s.option("agent-choice-"+r.name, r.name+" · "+r.status(), short(r.task, 120), icons.SocialPersonOutline, r == a, func() { s.inspectAgent(r) })(g)
		})
	} else {
		rows := []W{s.section("Task"), pad(9, 3, s.body(a.task, s.fg, false))}
		if len(a.tools) > 0 {
			rows = append(rows, layout.Spacer{Height: 10}.Layout, s.section("Activity"))
			for _, tool := range a.tools {
				rows = append(rows, pad(9, 3, s.caption(tool, s.muted)))
			}
		}
		if a.report != "" {
			rows = append(rows, layout.Spacer{Height: 10}.Layout, s.section("Report"))
			if a.lines == nil {
				a.lines = strings.Split(a.report, "\n")
			}
		} else if a.running() {
			rows = append(rows, pad(9, 10, s.caption("Investigating with read-only tools…", s.muted)))
		}
		body = s.list(&c.list, len(rows)+len(a.lines), func(g C, i int) D {
			if i < len(rows) {
				return rows[i](g)
			}
			return pad(9, 2, s.body(a.lines[i-len(rows)], s.fg, false))(g)
		})
	}
	return pad(12, 6, col(rigid(pad(9, 0, row(head...))), gap(8), flex(body)))(g)
}
