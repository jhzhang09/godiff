package agent

import (
	"slices"
	"strings"
	"testing"
)

func TestParseWalkthrough(t *testing.T) {
	raw := "```json\n" + `{
  "title": "Add range diff support",
  "overview": "Adds git range parsing and UI wiring.",
  "steps": [
    {
      "id": "git-range",
      "title": "Parse commit ranges",
      "narrative": "See ` + "`internal/git/git.go:10`" + `.",
      "files": ["internal/git/git.go", "nonexistent.go"],
      "highlights": [
        {"path": "internal/git/git.go", "side": "additions", "startLine": 10, "endLine": 20, "note": "Range parser"}
      ]
    }
  ]
}` + "\n```"

	files := []File{{Path: "internal/git/git.go", Status: 'M'}}
	wt, err := parseWalkthrough(raw, files)
	if err != nil {
		t.Fatal(err)
	}
	if wt.Title != "Add range diff support" || len(wt.Steps) != 1 {
		t.Fatalf("unexpected walkthrough: %+v", wt)
	}
	if len(wt.Steps[0].Files) != 1 || wt.Steps[0].Files[0] != "internal/git/git.go" {
		t.Fatalf("expected invalid file filtered out, got %v", wt.Steps[0].Files)
	}
	if len(wt.Steps[0].Highlights) != 1 || wt.Steps[0].Highlights[0].StartLine != 10 {
		t.Fatalf("unexpected highlights: %+v", wt.Steps[0].Highlights)
	}
}

func TestRunnerClaudeStreamAndErrors(t *testing.T) {
	var steps []string
	r := &runner{
		agent:    Agent{Name: "claude", Label: "Claude Code"},
		progress: func(s string) { steps = append(steps, s) },
	}
	lines := []string{
		`{"type":"system","subtype":"hook_started","hook_name":"SessionStart:startup"}`,
		`{"type":"system","subtype":"init","model":"ccs-claude-minimax--MiniMax-M3[1m]"}`,
		`{"type":"stream_event","event":{"type":"message_start"}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"thinking"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"tool_use","name":"Read"}}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"API Error: 400 Direct IP access is not allowed"}]}}`,
		`{"type":"result","is_error":true,"result":"API Error: 400 Direct IP access is not allowed"}`,
	}
	for _, l := range lines {
		r.line([]byte(l))
	}
	if r.model != "ccs-claude-minimax--MiniMax-M3[1m]" {
		t.Fatalf("model = %q", r.model)
	}
	if r.err != "API Error: 400 Direct IP access is not allowed" {
		t.Fatalf("err = %q", r.err)
	}
	for _, want := range []string{"Running hook SessionStart:startup…", "Connected (MiniMax-M3)…", "Waiting for model…", "Thinking…", "Using Read"} {
		if !slices.Contains(steps, want) {
			t.Fatalf("missing progress step %q in %v", want, steps)
		}
	}
}

func TestRunnerCodexEarlyEvents(t *testing.T) {
	var steps []string
	r := &runner{
		agent:    Agent{Name: "codex", Label: "Codex"},
		progress: func(s string) { steps = append(steps, s) },
	}
	r.line([]byte(`{"type":"thread.started"}`))
	r.line([]byte(`{"type":"turn.started"}`))
	if !slices.Contains(steps, "Connected…") || !slices.Contains(steps, "Thinking…") {
		t.Fatalf("unexpected codex steps: %v", steps)
	}
}

func TestWalkthroughCustomPrompt(t *testing.T) {
	req := &Request{CustomPrompt: "Focus on concurrency and security invariants."}
	got := walkthroughSystemPrompt(req, "", false)
	if !strings.Contains(got, "<custom_instructions>") || !strings.Contains(got, "Focus on concurrency and security invariants.") {
		t.Fatalf("expected custom instructions in prompt, got:\n%s", got)
	}
}

func TestCompactWalkthroughFilesAndFocusSection(t *testing.T) {
	bigPatch := strings.Repeat("+line of code\n", 10000) // ~140 KB
	files := []File{
		{Path: "a.go", Status: 'M', Patch: bigPatch},
		{Path: "b.go", Status: 'M', Patch: "@@ -1 +1 @@\n-old\n+new\n"},
	}
	compacted := compactWalkthroughFiles(files, 130_000)
	if len(compacted) != 2 {
		t.Fatalf("expected 2 files, got %d", len(compacted))
	}
	if len(diffs(compacted)) > inlineLimit {
		t.Fatalf("compacted diffs still exceed inlineLimit: %d", len(diffs(compacted)))
	}
	if !strings.Contains(compacted[0].Patch, "truncated for walkthrough speed") {
		t.Fatalf("expected truncation marker on oversized patch")
	}

	raw := `{"title":"T","focus":"Safer state sync","overview":"O","steps":[{"id":"s1","section":"Core","title":"Step 1","critical":true,"narrative":"N","files":["a.go"],"highlights":[]}]}`
	wt, err := parseWalkthrough(raw, files)
	if err != nil {
		t.Fatal(err)
	}
	if wt.Focus != "Safer state sync" || wt.Steps[0].Section != "Core" || !wt.Steps[0].Critical {
		t.Fatalf("unexpected focus/section/critical: %+v", wt)
	}
}
