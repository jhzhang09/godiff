package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/godiff/internal/github"
	"github.com/egoist/godiff/internal/gitlab"
	"github.com/egoist/mygo/ui"
)

func TestKindOf(t *testing.T) {
	for path, want := range map[string]string{
		"README.md":                  "docs",
		"docs/guide/setup.ts":        "docs",
		".github/CONTRIBUTING.md":    "docs",
		"src/app.go":                 "code",
		"src/app_test.go":            "tests",
		"web/button.spec.tsx":        "tests",
		"tests/fixtures/a.json":      "tests",
		"vite.config.ts":             "config",
		".eslintrc.json":             "config",
		".github/workflows/ci.yml":   "config",
		"packages/a/tsconfig.json":   "config",
		"Dockerfile":                 "config",
		"go.mod":                     "deps",
		"packages/a/package.json":    "deps",
		"pnpm-lock.yaml":             "generated",
		"dist/app.js":                "generated",
		"api/types.generated.ts":     "generated",
		"packages/web/src/vite.ts":   "code",
		"packages/web/config.ts":     "code",
		"packages/web/src/.eslintrc": "code",
	} {
		f := &diff.File{Path: path, Generated: git.LooksGenerated(path)}
		if got := kinds[kindOf(f)].key; got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
	if got := kinds[kindOf(&diff.File{Path: "logo.png", Binary: true})].key; got != "other" {
		t.Errorf("binary: %s", got)
	}
}

func TestGitLabMergeRequestFlow(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "config", "user.name", "Ada")
	gitIn(t, dir, "config", "user.email", "ada@example.com")
	writeFile(t, dir, "main.go", mainGo)
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	base := stringsTrim(gitIn(t, dir, "rev-parse", "HEAD"))

	writeFile(t, dir, "main.go", mainGo+"\n// MR change\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "mr head")
	head := stringsTrim(gitIn(t, dir, "rev-parse", "HEAD"))
	gitIn(t, dir, "remote", "add", "origin", "https://gitlab.com/acme/app.git")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/acme%2Fapp/merge_requests":
			json.NewEncoder(w).Encode([]gitlab.Summary{{IID: 23, Title: "GitLab MR Test"}})
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/acme%2Fapp/merge_requests/23":
			json.NewEncoder(w).Encode(gitlab.MergeRequest{
				IID: 23, Title: "GitLab MR Test", Description: "MR body", State: "opened",
				SourceBranch: "feat", TargetBranch: "main",
				DiffRefs: gitlab.DiffRefs{BaseSHA: base, StartSHA: base, HeadSHA: head},
			})
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/acme%2Fapp/merge_requests/23/discussions":
			json.NewEncoder(w).Encode([]gitlab.Discussion{{
				ID:    "d1",
				Notes: []gitlab.Note{{ID: 1, Body: "Check this", Position: &gitlab.Position{NewPath: "main.go", NewLine: 11}}},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	prev := gitlab.BaseURL
	gitlab.BaseURL = srv.URL
	defer func() { gitlab.BaseURL = prev }()

	repo, err := git.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := resolveMergeRequest(repo, "!23")
	if err != nil || ref != "acme/app!23" {
		t.Fatalf("resolveMergeRequest = %q %v", ref, err)
	}
	w := newWindow(repo, source{kind: sourceMergeRequest, ref: ref})
	w.load()
	if w.loadErr != nil {
		t.Fatalf("load MR err: %v", w.loadErr)
	}
	if w.mr == nil || w.mr.meta.Title != "GitLab MR Test" || len(w.files) != 1 {
		t.Fatalf("unexpected MR state: %+v files=%d", w.mr, len(w.files))
	}
	tt := ui.NewTester(w.view, 1280, 860)
	tt.Frame()
	if !tt.HasText("GitLab MR Test") || !tt.HasText("MR !23") {
		t.Fatalf("missing MR UI text: %q", tt.Texts())
	}
}

func stringsTrim(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

var (
	_ = context.Background
	_ = fmt.Sprint
	_ = github.Repo{}
)
