package main

import (
	"fmt"
	"strings"
	"time"

	"gioui.org/op"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

type jobView struct {
	owner   tools.JobMonitor
	rows    []tools.JobSummary
	refresh time.Time
	confirm string
}

func (s *screen) jobRows(g C) []W {
	v := &s.jobView
	if v.owner != s.monitor || !g.Now.Before(v.refresh) {
		if v.owner != s.monitor {
			*v = jobView{owner: s.monitor}
		}
		v.rows = v.owner.Snapshot()
		v.refresh = g.Now.Add(time.Second)
	}
	if s.busy() {
		g.Execute(op.InvalidateCmd{At: v.refresh})
	}
	if len(v.rows) == 0 {
		return nil
	}
	rows := []W{s.section("Background jobs")}
	for _, j := range v.rows {
		state := strings.ReplaceAll(j.State, "_", " ")
		var stop W
		if j.State == "running" {
			g.Execute(op.InvalidateCmd{At: v.refresh})
			if v.confirm == j.ID {
				stop = row(rigid(s.button("cancel-stop-job", "Cancel", nil, false, func() { v.confirm = "" })),
					rigid(s.button("confirm-stop-"+j.ID, "Confirm stop", nil, false, func() {
						v.confirm = ""
						if err := v.owner.Stop(j.ID); err != nil {
							s.pageError = err.Error()
						}
						v.refresh = time.Time{}
					})))
			} else {
				stop = s.button("stop-job-"+j.ID, "Stop", nil, false, func() { v.confirm = j.ID })
			}
		} else {
			if j.ExitCode >= 0 {
				state += fmt.Sprintf(" · exit %d", j.ExitCode)
			}
			stop = func(C) D { return D{} }
		}
		logs := s.button("job-log-"+j.ID, "Output", nil, false, func() {
			output, err := v.owner.Output(j.ID)
			if err != nil {
				s.pageError = err.Error()
				return
			}
			if strings.TrimSpace(output) == "" {
				output = "No completed output lines yet."
			}
			s.showFileOverlay("Job output · "+short(j.Command, 48), output, 0)
		})
		state += " · " + j.ID[:min(8, len(j.ID))]
		rows = append(rows, pad(9, 5, col(rigid(s.label(short(j.Command, 90), 13, s.fg, false)),
			rigid(row(flex(s.caption(state, s.muted)), rigid(logs), rigid(stop))))))
	}
	return rows
}
