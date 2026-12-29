package cmd

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/rushikeshg25/cool-code/internal/project"
)

func TestScanCacheRequiresCurrentRootAndTimestamp(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	const stamp = "2025-01-01T00:00:00Z"
	for _, cached := range []project.Scan{
		{}, {RootDir: t.TempDir(), Timestamp: stamp}, {RootDir: root, Timestamp: "broken"}, {RootDir: root, Timestamp: stamp},
	} {
		data, err := json.Marshal(cached)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeScanCache(root, data); err != nil {
			t.Fatal(err)
		}
		cmd := scanCmd()
		cmd.SetArgs([]string{"--json"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		raw, err := readScanCache(root)
		if err != nil {
			t.Fatal(err)
		}
		var got project.Scan
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		valid := cached.RootDir == root && cached.Timestamp == stamp
		_, parseErr := time.Parse(time.RFC3339, got.Timestamp)
		if got.RootDir != root || parseErr != nil || (got.Timestamp == stamp) != valid {
			t.Errorf("cached %+v, got %+v", cached, got)
		}
	}
}
