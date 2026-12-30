// Package app contains operations shared by the terminal and desktop clients.
package app

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/session"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

// Save includes compaction checkpoints and extra roots, just like a CLI resume.
func Save(proc *agent.Processor, id string) error {
	return SaveThrough(proc, id, proc.ForkedFrom(), nil)
}

// SaveThrough writes an independent session through the selected assistant reply.
// A nil point preserves the entire conversation.
func SaveThrough(proc *agent.Processor, id, parent string, point *agent.ForkPoint) error {
	messages, summary, pinned, history, err := proc.SavedConversationAt(point)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(messages)
	if err != nil {
		return err
	}
	return session.Save(session.Data{
		ID: id, ForkedFrom: parent, History: history, Cwd: proc.RootDir(), UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		DeniedTools: proc.InheritedDenials(), Messages: raw, Summary: summary, PinnedFiles: pinned, ExtraDirs: proc.ExtraDirs(), MessageCount: len(messages),
	})
}

// Restore refuses invalid sessions before replacing the current conversation.
func Restore(proc *agent.Processor, saved *session.Data) error {
	var messages []llm.Message
	if len(saved.Messages) > 0 && json.Unmarshal(saved.Messages, &messages) != nil {
		return fmt.Errorf("saved chat is invalid. Choose another chat in /sessions")
	}
	if err := proc.RestoreConversation(messages, saved.Summary, saved.PinnedFiles, saved.History); err != nil {
		return err
	}
	// Never silently grant writes when opening a restricted chat from v2.11.
	denied := saved.DeniedTools
	if saved.LegacyReadOnly || saved.LegacyMode == "plan" || saved.LegacyMode == "ask" {
		denied = nil
		for _, t := range tools.All {
			if t.Mutating {
				denied = append(denied, t.Name)
			}
		}
	}
	proc.RestoreDenials(denied)
	proc.SetForkedFrom(saved.ForkedFrom)
	return nil
}
