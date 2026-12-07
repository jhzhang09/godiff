package share

import (
	"strings"
	"testing"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/diff"
)

func TestRenderHTML(t *testing.T) {
	out, err := RenderHTML(ExportOptions{
		Title:    "PR #1 <script>alert(1)</script>",
		Branch:   "feat/test",
		Comments: []Comment{{Path: "main.go", Label: "New line 2", Text: "Use <b>care</b>"}},
		Walkthrough: &agent.Walkthrough{
			Title:    "Tour",
			Overview: "Overview text",
			Steps: []agent.WalkthroughStep{
				{ID: "s1", Title: "Step One", Narrative: "Details", Files: []string{"main.go"}},
			},
		},
		Files: []*diff.File{
			{
				Path:      "main.go",
				Status:    diff.Modified,
				Additions: 1,
				Deletions: 1,
				Hunks: []diff.Hunk{{
					OldStart: 1, OldLines: 2, NewStart: 1, NewLines: 2,
					Lines: []diff.Line{
						{Kind: diff.Context, Old: 1, New: 1, Text: "package main"},
						{Kind: diff.Del, Old: 2, Text: "var x = \"<old>\""},
						{Kind: diff.Add, New: 2, Text: "var x = \"<new>\""},
					},
				}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if strings.Contains(s, "<script>alert(1)</script>") {
		t.Fatal("unescaped script tag in title")
	}
	if !strings.Contains(s, "Walkthrough: Tour") || !strings.Contains(s, "main.go") || !strings.Contains(s, "Use &lt;b&gt;care&lt;/b&gt;") {
		t.Fatalf("missing expected content in HTML")
	}
}
