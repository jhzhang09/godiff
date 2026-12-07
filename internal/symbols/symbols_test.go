package symbols

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFindDefinitions(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("pkg/helper.go", "package pkg\n\ntype Config struct{}\n\nfunc BuildThing(c Config) {}\n")
	write("main.go", "package main\n\nfunc main() {\n\tBuildThing(Config{})\n}\n")
	write("web/app.ts", "export function renderDiff(id: string) {\n  return id;\n}\n")

	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", ".")

	locs := Find(dir, "main.go", "BuildThing")
	if len(locs) != 1 || locs[0].Path != "pkg/helper.go" || locs[0].Line != 5 || locs[0].Kind != "func" {
		t.Fatalf("BuildThing locs = %+v", locs)
	}

	locs = Find(dir, "main.go", "Config")
	if len(locs) != 1 || locs[0].Path != "pkg/helper.go" || locs[0].Kind != "type" {
		t.Fatalf("Config locs = %+v", locs)
	}

	tsLocs := Find(dir, "main.go", "renderDiff")
	if len(tsLocs) != 1 || tsLocs[0].Path != "web/app.ts" || tsLocs[0].Kind != "func" {
		t.Fatalf("renderDiff locs = %+v", tsLocs)
	}
}
