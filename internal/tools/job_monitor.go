package tools

import (
	"errors"

	"github.com/rushikeshg25/cool-code/internal/security"
)

// JobMonitor gives a local UI access to one processor's jobs. It cannot
// start commands, address OS processes or forget another thread's work.
type JobMonitor struct{ owner *BackgroundProcesses }

type JobSummary struct {
	ID, Command, State string
	ExitCode           int
}

func (m *BackgroundProcesses) Monitor() JobMonitor { return JobMonitor{m} }

func (m JobMonitor) Snapshot() []JobSummary {
	if m.owner == nil {
		return nil
	}
	var rows []JobSummary
	for _, j := range m.owner.list() {
		row := JobSummary{ID: j.ID, Command: security.SanitizeLine(security.Redact(j.Command)), State: j.State}
		if j.ExitCode != nil {
			row.ExitCode = *j.ExitCode
		}
		rows = append(rows, row)
	}
	return rows
}

func (m JobMonitor) lookup(id string) (*backgroundJob, error) {
	if m.owner != nil {
		m.owner.mu.Lock()
		defer m.owner.mu.Unlock()
		if j := m.owner.jobs[id]; !m.owner.closed && j != nil {
			return j, nil
		}
	}
	return nil, errors.New("this job is no longer available")
}

func (m JobMonitor) Output(id string) (string, error) {
	j, err := m.lookup(id)
	if err != nil {
		return "", err
	}
	return security.SanitizeTerminal(j.log.read(100)), nil
}

// Cancellation is asynchronous. Never wait for a process on the UI thread.
func (m JobMonitor) Stop(id string) error {
	j, err := m.lookup(id)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state != "running" {
		return errors.New("this job has already finished")
	}
	j.cancel()
	return nil
}
