package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitIgnoreChecker(t *testing.T) {
	root := t.TempDir()
	gitignore := "node_modules/\ndist/\n*.log\n/build\n"
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(gitignore), 0o644); err != nil {
		t.Fatal(err)
	}
	check := NewGitIgnoreChecker(root)

	ignored := []string{"node_modules", "node_modules/react/index.js", "dist/app.js", "error.log", "build"}
	for _, p := range ignored {
		if !check(p) {
			t.Errorf("expected %q to be ignored", p)
		}
	}
	kept := []string{"src/index.ts", "main.go", "README.md"}
	for _, p := range kept {
		if check(p) {
			t.Errorf("expected %q to be kept", p)
		}
	}
}

func TestGitIgnoreMissingFile(t *testing.T) {
	check := NewGitIgnoreChecker(t.TempDir())
	if check("anything") {
		t.Error("no .gitignore should match nothing")
	}
}

func TestGlobstarMatchesZeroDirectories(t *testing.T) {
	for _, pattern := range []string{"**/secrets.json", "src/**/generated.go"} {
		re := compileGitIgnorePattern(pattern)
		for _, path := range map[string][]string{"**/secrets.json": {"secrets.json", "a/secrets.json", "a/b/secrets.json"}, "src/**/generated.go": {"src/generated.go", "src/a/generated.go", "src/a/b/generated.go"}}[pattern] {
			if !re.MatchString(path) {
				t.Errorf("%q must match %q", pattern, path)
			}
		}
	}
}

func TestUnanchoredDirectoryPatternsMatchNestedFolders(t *testing.T) {
	if !compileGitIgnorePattern("dist/").MatchString("packages/app/dist/index.js") {
		t.Fatal("nested build output was included")
	}
	if compileGitIgnorePattern("/dist/").MatchString("packages/app/dist/index.js") {
		t.Fatal("root-only pattern matched a nested folder")
	}
}

func TestEmbeddedGlobstarKeepsDirectorySeparator(t *testing.T) {
	re := compileGitIgnorePattern("cache**/secret.txt")
	if re.MatchString("cachesecret.txt") {
		t.Fatal("embedded stars removed the required directory separator")
	}
	if !re.MatchString("cache-v2/secret.txt") {
		t.Fatal("matching directory was not excluded")
	}
}

func TestAdjacentGlobstarsCanBothMatchZeroDirectories(t *testing.T) {
	for _, pattern := range []string{"**/**/file.txt", "a/**/**/file.txt"} {
		path := "file.txt"
		if strings.HasPrefix(pattern, "a/") {
			path = "a/file.txt"
		}
		if !compileGitIgnorePattern(pattern).MatchString(path) {
			t.Fatalf("%s did not match %s", pattern, path)
		}
	}
}
