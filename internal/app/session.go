// Package app contains operations shared by the terminal and desktop clients.
package app

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/session"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// Save includes compaction checkpoints and extra roots, just like a CLI resume.
func Save(proc *agent.Processor, id string) error {
	messages, summary, pinned, history, err := proc.SavedConversation()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(messages)
	if err != nil {
		return err
	}
	return session.Save(session.Data{
		ID: id, History: history, Cwd: proc.RootDir(), UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Mode: string(proc.Mode()), ReadOnly: proc.ReadOnly(), Messages: raw, Summary: summary, PinnedFiles: pinned, ExtraDirs: proc.ExtraDirs(), MessageCount: len(messages),
	})
}

// Restore refuses invalid sessions before replacing the current conversation.
func Restore(proc *agent.Processor, saved *session.Data) error {
	var messages []llm.Message
	if len(saved.Messages) > 0 && json.Unmarshal(saved.Messages, &messages) != nil {
		return fmt.Errorf("saved chat is invalid. Choose another chat in /sessions")
	}
	if err := proc.RestoreConversation(messages, saved.Summary, saved.PinnedFiles, types.AgentMode(saved.Mode), saved.History); err != nil {
		return err
	}
	if saved.ReadOnly {
		proc.SetReadOnly(true)
	}
	return nil
}
