package cmd

import (
	"encoding/json"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/app"
	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/session"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

func TestSavedChatPermissionMigration(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p, err := agent.New(t.TempDir(), config.Default(), agent.Options{AllowMissingKey: true, YOLO: true})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, raw := range []string{`{"mode":"plan"}`, `{"mode":"ask"}`, `{"mode":"agent","readOnly":true}`} {
		var d session.Data
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err)
		}
		if err := app.Restore(p, &d); err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools.All {
			if (p.Rule(tool.Name) == "deny") != tool.Mutating {
				t.Fatalf("%s: unexpected access to %s", raw, tool.Name)
			}
		}
		p.Permissions([]string{"reset", "browser"})
		id := session.NewID()
		if err := app.Save(p, id); err != nil {
			t.Fatal(err)
		}
		saved := session.Load(id)
		if saved == nil || saved.LegacyMode != "" || saved.LegacyReadOnly {
			t.Fatal("mode metadata still persisted")
		}
		if err := app.Restore(p, saved); err != nil || p.Rule("browser") != "" || p.Rule("edit_file") != "deny" {
			t.Fatalf("lost per-tool permissions: %v", err)
		}
	}
	if err := app.Restore(p, &session.Data{}); err != nil || p.Rule("edit_file") != "" {
		t.Fatal("migrated rules leaked to new conversation")
	}
}
