package session

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveSessionIDInCurrentDirectory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root, other := t.TempDir(), t.TempDir()
	const first = "fa001122-1111-4222-8333-444444444444"
	const second = "fa001122-5555-4666-8777-888888888888"
	const third = "fa001122-9999-4000-8111-222222222222"
	for _, saved := range []Data{{ID: first, Cwd: root}, {ID: second, Cwd: other}} {
		if err := Save(saved); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{first, first[:8], strings.ToUpper(first[:8])} {
		if got, err := Resolve(root, id); err != nil || got.ID != first {
			t.Fatalf("resolve %s = %v, %v", id, got, err)
		}
	}
	for _, id := range []string{second, first[:7], "deadbeef", "../bogus", ""} {
		if got, err := Resolve(root, id); err == nil || got != nil {
			t.Fatalf("unexpected match for %q: %v", id, got)
		}
	}
	if err := Save(Data{ID: third, Cwd: root}); err != nil {
		t.Fatal(err)
	}
	if got, err := Resolve(root, first[:8]); err == nil || !strings.Contains(err.Error(), "multiple") || got != nil {
		t.Fatalf("ambiguous short ID = %v, %v", got, err)
	}
	if got, err := Resolve(root, first); err != nil || got.ID != first {
		t.Fatalf("full ID = %v, %v", got, err)
	}
}

func TestSessionFilesArePrivateAndIDsCannotTraverse(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	id := NewID()
	if err := Save(Data{ID: id, Cwd: "/workspace"}); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(dir())
		if err != nil {
			t.Fatal(err)
		}
		if got := dirInfo.Mode().Perm(); got != 0o700 {
			t.Fatalf("session directory mode = %o", got)
		}
		path, _ := pathFor(id)
		fileInfo, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fileInfo.Mode().Perm(); got != 0o600 {
			t.Fatalf("session file mode = %o", got)
		}
	}
	if Load("../../credentials") != nil {
		t.Fatal("path traversal session ID was accepted")
	}
	if err := Save(Data{ID: "../../credentials"}); err == nil {
		t.Fatal("invalid session ID was saved")
	}
}

// TestSameDirResolvesSymlinks guards the --resume check, which refuses a
// session recorded elsewhere because its /add-dir grants are replayed on
// restore. It must not reject a legitimate resume just because the path is
// spelled through a symlink.
func TestSameDirResolvesSymlinks(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if !sameDir(real, link) {
		t.Error("symlinked spelling of the same directory was rejected")
	}
	if !sameDir(real, real) {
		t.Error("identical paths compared unequal")
	}
	if sameDir(real, t.TempDir()) {
		t.Error("different directories compared equal")
	}
	if sameDir("", real) {
		t.Error("empty path compared equal")
	}
}

func TestRecentProjectsKeepMessagesInTheirOwnDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	current, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	for i, dir := range []string{current, first, second, first, "relative"} {
		if err := Save(Data{ID: NewID(), Cwd: dir, UpdatedAt: []string{"00", "01", "02", "03", "04"}[i]}); err != nil {
			t.Fatal(err)
		}
	}
	rows, paths := ListWithProjects(current)
	if len(rows) != 1 || rows[0].Cwd != current || len(paths) != 3 || paths[0] != current || paths[1] != first || paths[2] != second {
		t.Fatalf("wrong project scope or recency: %d sessions, %v", len(rows), paths)
	}
	rows, paths = ListWithProjects("")
	if len(rows) != 0 || len(paths) != 3 || paths[0] != first || paths[2] != current {
		t.Fatalf("launcher returned %d sessions, %v", len(rows), paths)
	}
}
