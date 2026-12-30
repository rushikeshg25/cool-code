package main

import "testing"

func TestLauncherDoesNotInheritAWorkspace(t *testing.T) {
	t.Chdir(t.TempDir())
	cwd, err := projectRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, resume string
		terminal     bool
		want         string
	}{
		{"", "", false, ""},
		{".", "", false, cwd},
		{"", "", true, cwd},
		{"", "saved", false, cwd},
	} {
		if got, err := startupRoot(tc.path, tc.resume, tc.terminal); err != nil || got != tc.want {
			t.Fatalf("launch %+v returned %q, %v", tc, got, err)
		}
	}
}
