package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCriticalFindingsExcludesGroupFlags(t *testing.T) {
	an := &Analysis{
		Groups: []Group{
			{
				Key:      "g1",
				Label:    "Git Workspace",
				Critical: true,
				FileNotes: []FileNote{
					{Path: "a.go", Text: "Info note", Critical: false},
					{Path: "b.go", Text: "Critical file note", Critical: true},
				},
				LineNotes: []LineNote{
					{Path: "c.go", Line: 10, Text: "Bug", Critical: true},
					{Path: "d.go", Line: 20, Text: "Nit", Critical: false},
				},
			},
			{
				Key:      "g2",
				Label:    "Other",
				Critical: true,
			},
		},
	}
	if got := an.Critical(); got != 4 {
		t.Fatalf("Critical() = %d, want 4 (2 groups + 2 notes)", got)
	}
	if got := an.CriticalFindings(); got != 2 {
		t.Fatalf("CriticalFindings() = %d, want 2 (1 file note + 1 line note)", got)
	}
}

func TestFixPromptsAndParseResult(t *testing.T) {
	req := &FixRequest{
		Scope:    "3 historical commits",
		Summary:  "Fix critical boundaries",
		Language: "zh-CN",
		Items: []FixItem{
			{Group: "Git", Path: "internal/git/workflow.go", Line: 634, Text: "Preserve staged changes", Critical: true},
		},
	}
	sys := fixSystemPrompt(req, true)
	for _, want := range []string{"NEVER run git commit", "Simplified Chinese", "```json"} {
		if !strings.Contains(sys, want) {
			t.Errorf("fixSystemPrompt missing %q", want)
		}
	}
	usr := buildFixUserPrompt(req)
	for _, want := range []string{"3 historical commits", "[CRITICAL]", "[Git]", "`internal/git/workflow.go:634`"} {
		if !strings.Contains(usr, want) {
			t.Errorf("buildFixUserPrompt missing %q in:\n%s", want, usr)
		}
	}

	raw := json.RawMessage(`{"summary":"Fixed 1 issue","fixed":["workflow.go:634"],"skipped":[],"changedFiles":["internal/git/workflow.go"],"verification":"go test ./internal/git passed"}`)
	res, err := parseFixResult(raw, "")
	if err != nil {
		t.Fatalf("parseFixResult structured: %v", err)
	}
	if res.Summary != "Fixed 1 issue" || len(res.ChangedFiles) != 1 || res.Verification != "go test ./internal/git passed" {
		t.Fatalf("unexpected FixResult: %+v", res)
	}

	fenced := "Done:\n```json\n{\"summary\":\"All good\",\"fixed\":[],\"skipped\":[\"False positive\"],\"changedFiles\":[],\"verification\":\"none\"}\n```"
	res2, err := parseFixResult(nil, fenced)
	if err != nil || res2.Summary != "All good" || len(res2.Skipped) != 1 {
		t.Fatalf("parseFixResult fenced = %+v, err = %v", res2, err)
	}

	res3, err := parseFixResult(nil, "Fixed manually.")
	if err != nil || res3.Summary != "Fixed manually." {
		t.Fatalf("parseFixResult fallback = %+v, err = %v", res3, err)
	}
}
