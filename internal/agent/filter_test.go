package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFilterFilesForAI(t *testing.T) {
	files := []File{
		{Path: "main.go"},
		{Path: "go.sum"},
		{Path: "web/package-lock.json"},
		{Path: "vendor/lib/a.go"},
		{Path: "api/service.pb.go"},
		{Path: "static/app.min.js"},
	}
	inc, skip := FilterFilesForAI(files, true)
	if len(inc) != 1 || inc[0].Path != "main.go" {
		t.Fatalf("included = %+v", inc)
	}
	if len(skip) != 5 {
		t.Fatalf("skipped = %v, want 5", skip)
	}
	inc2, skip2 := FilterFilesForAI(files, false)
	if len(inc2) != len(files) || len(skip2) != 0 {
		t.Fatalf("skipNoise=false failed: inc=%d skip=%d", len(inc2), len(skip2))
	}
}

func TestLoadRepoRules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".godiff"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".godiff", "rules.md"), []byte("Check error handling."), 0o644); err != nil {
		t.Fatal(err)
	}
	txt, rel := LoadRepoRules(dir)
	if rel != ".godiff/rules.md" || txt != "Check error handling." {
		t.Fatalf("got (%q, %q)", rel, txt)
	}
}
