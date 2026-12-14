package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/mygo/ui/editor"
)

func TestSwitchAgentPreventsModelLeakage(t *testing.T) {
	// 1. Switching from codex with legacy AIModel migrates codex's model and clears AIModel.
	s := Settings{AIAgent: "codex", AIModel: "gpt-5.4"}
	s.SwitchAgent("agy")
	if s.AIAgent != "agy" {
		t.Fatalf("AIAgent = %q, want agy", s.AIAgent)
	}
	if s.AIModel != "" {
		t.Fatalf("AIModel = %q, want cleared", s.AIModel)
	}
	if s.CodexModel != "gpt-5.4" {
		t.Fatalf("CodexModel = %q, want migrated gpt-5.4", s.CodexModel)
	}
	if got := s.ModelFor("agy"); got != "" {
		t.Fatalf("ModelFor(agy) = %q, want empty default", got)
	}

	// 2. Switching from auto ("") with legacy AIModel clears AIModel so agy never gets gpt-5.4.
	s2 := Settings{AIAgent: "", AIModel: "gpt-5.4"}
	s2.SwitchAgent("agy")
	if s2.AIModel != "" || s2.ModelFor("agy") != "" {
		t.Fatalf("auto->agy leaked model: AIModel=%q ModelFor(agy)=%q", s2.AIModel, s2.ModelFor("agy"))
	}

	// 3. Explicitly resetting a named agent to Default ("") also clears legacy AIModel.
	s3 := Settings{AIAgent: "agy", AIModel: "gpt-5.4"}
	s3.SetModelFor("agy", "")
	if s3.AIModel != "" || s3.ModelFor("agy") != "" {
		t.Fatalf("reset to default leaked model: AIModel=%q ModelFor(agy)=%q", s3.AIModel, s3.ModelFor("agy"))
	}
}

func TestEffectiveModelForIgnoresForeignLegacyModel(t *testing.T) {
	dir := testRepo(t)
	w, _ := newTestWindow(t, dir)
	agy, ok := agent.ByName("agy")
	if !ok {
		t.Fatal("missing agy agent")
	}

	// Existing config already has aiAgent="agy" and legacy aiModel="gpt-5.4".
	w.settingsSig.Set(Settings{AIAgent: "agy", AIModel: "gpt-5.4"})

	// Before catalog loads: foreign GPT model must not be applied to agy.
	if got := w.effectiveModelFor(agy, agentModels{done: false}); got != "" {
		t.Fatalf("effectiveModelFor(agy, loading) = %q, want empty", got)
	}

	// After catalog loads with Antigravity models: foreign legacy model must not be applied.
	loaded := agentModels{
		done: true,
		models: []agent.Model{
			{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
			{ID: "claude-sonnet-4", Label: "Claude Sonnet 4"},
		},
	}
	if got := w.effectiveModelFor(agy, loaded); got != "" {
		t.Fatalf("effectiveModelFor(agy, loaded) = %q, want empty", got)
	}

	// Explicit AgyModel is always respected.
	w.settingsSig.Set(Settings{AIAgent: "agy", AIModel: "gpt-5.4", AgyModel: "gemini-2.5-pro"})
	if got := w.effectiveModelFor(agy, loaded); got != "gemini-2.5-pro" {
		t.Fatalf("effectiveModelFor(agy, explicit) = %q, want gemini-2.5-pro", got)
	}
}

func TestFixItemsFromComments(t *testing.T) {
	comments := []*comment{
		{path: "a.go", side: sideNew, start: 10, line: 12, text: "Check nil before deref"},
		{path: "b.go", side: sideOld, start: 5, line: 5, text: "Keep this fallback"},
		{path: "c.go", side: sideNew, start: 1, line: 1, text: "   "}, // empty draft skipped
	}
	items := fixItemsFromComments(comments)
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if items[0].Path != "a.go" || items[0].Side != "additions" || items[0].Line != 12 || !strings.Contains(items[0].Text, "lines 10-12") {
		t.Fatalf("items[0] = %+v", items[0])
	}
	if items[1].Path != "b.go" || items[1].Side != "deletions" || items[1].Line != 5 || items[1].Text != "Keep this fallback" {
		t.Fatalf("items[1] = %+v", items[1])
	}
}

func TestFindConflictBlocks(t *testing.T) {
	txt := "top\n<<<<<<< HEAD\nours1\n=======\ntheirs1\n>>>>>>> feat\nmid\n<<<<<<< HEAD\nours2\n=======\ntheirs2\n>>>>>>> feat\nend\n"
	blocks := findConflictBlocks("x.go", txt)
	if len(blocks) != 2 {
		t.Fatalf("len(blocks) = %d, want 2", len(blocks))
	}
	if blocks[0].Index != 0 || blocks[0].StartLine != 1 || blocks[0].EndLine != 5 {
		t.Fatalf("blocks[0] = %+v", blocks[0])
	}
	if blocks[1].Index != 1 || blocks[1].StartLine != 7 || blocks[1].EndLine != 11 {
		t.Fatalf("blocks[1] = %+v", blocks[1])
	}
}

func TestLineLevelStageUnstageAndDiscardPatch(t *testing.T) {
	dir := testRepo(t)
	repo, err := git.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(p, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CommitChanges("add sample", []string{"sample.txt"}); err != nil {
		t.Fatal(err)
	}

	// Add two new lines: "alpha" (line 2) and "beta" (line 3).
	if err := os.WriteFile(p, []byte("one\nalpha\nbeta\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	findSample := func(list []*diff.File) *diff.File {
		for _, f := range list {
			if f.Path == "sample.txt" {
				return f
			}
		}
		return nil
	}

	files, err := repo.WorkingTree(git.Options{})
	if err != nil {
		t.Fatalf("WorkingTree: %v", err)
	}
	sampleFile := findSample(files)
	if sampleFile == nil {
		t.Fatalf("sample.txt not found in WorkingTree (%d files)", len(files))
	}

	// Stage ONLY line 2 ("alpha", 0-based index 1).
	stagePatch := buildSelectedLinesPatch(sampleFile, editor.DiffLineRange{Side: editor.DiffNew, Start: 1, End: 1}, false)
	if stagePatch == "" {
		t.Fatal("expected non-empty stagePatch")
	}
	if err := repo.StagePatch(stagePatch); err != nil {
		t.Fatalf("StagePatch failed: %v\npatch:\n%s", err, stagePatch)
	}
	staged, err := repo.Git("show", ":sample.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(staged) != "one\nalpha\ntwo\nthree\n" {
		t.Fatalf("staged index content = %q, want only alpha staged", string(staged))
	}

	// Unstage ONLY line 2 ("alpha") from the staged split section.
	splitFiles, err := repo.WorkingTreeSplit(git.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var foundStaged *diff.File
	for _, sf := range splitFiles {
		if sf.Path == "sample.txt" && sf.Section == diff.SectionStaged {
			foundStaged = sf
			break
		}
	}
	if foundStaged == nil {
		t.Fatalf("expected staged entry for sample.txt")
	}
	unstagePatch := buildSelectedLinesPatch(foundStaged, editor.DiffLineRange{Side: editor.DiffNew, Start: 1, End: 1}, true)
	if err := repo.UnstagePatch(unstagePatch); err != nil {
		t.Fatalf("UnstagePatch failed: %v\npatch:\n%s", err, unstagePatch)
	}
	stagedAfter, _ := repo.Git("show", ":sample.txt")
	if string(stagedAfter) != "one\ntwo\nthree\n" {
		t.Fatalf("index after unstage = %q", string(stagedAfter))
	}

	// Discard ONLY line 3 ("beta", 0-based index 2) from worktree, keeping "alpha".
	files2, err := repo.WorkingTree(git.Options{})
	if err != nil {
		t.Fatalf("WorkingTree: %v", err)
	}
	sampleFile2 := findSample(files2)
	if sampleFile2 == nil {
		t.Fatalf("sample.txt not found in WorkingTree2")
	}
	discardPatch := buildSelectedLinesPatch(sampleFile2, editor.DiffLineRange{Side: editor.DiffNew, Start: 2, End: 2}, true)
	if err := repo.DiscardPatch(discardPatch); err != nil {
		t.Fatalf("DiscardPatch failed: %v\npatch:\n%s", err, discardPatch)
	}
	wtData, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(wtData) != "one\nalpha\ntwo\nthree\n" {
		t.Fatalf("worktree after discarding beta = %q", string(wtData))
	}
}

func TestSearchMatcherAndReplace(t *testing.T) {
	// Case-insensitive literal
	m, err := compileSearchMatcher("foo", false, false)
	if err != nil || !m.Match("hello FOO world") {
		t.Fatalf("case-insensitive match failed: err=%v", err)
	}
	out, cnt := m.ReplaceAll("Foo and FOO", "bar")
	if cnt != 2 || out != "bar and bar" {
		t.Fatalf("replace = %q (%d), want bar and bar (2)", out, cnt)
	}

	// Case-sensitive literal
	m2, err := compileSearchMatcher("Foo", true, false)
	if err != nil || !m2.Match("Foo") || m2.Match("foo") {
		t.Fatalf("case-sensitive match failed: err=%v", err)
	}

	// Regex
	m3, err := compileSearchMatcher(`err\d+`, false, true)
	if err != nil || !m3.Match("ERR42 happened") {
		t.Fatalf("regex match failed: err=%v", err)
	}
	out3, cnt3 := m3.ReplaceAll("err1 and ERR2", "ok")
	if cnt3 != 2 || out3 != "ok and ok" {
		t.Fatalf("regex replace = %q (%d)", out3, cnt3)
	}

	// Invalid regex
	if _, err := compileSearchMatcher(`[unclosed`, false, true); err == nil {
		t.Fatal("expected error for invalid regex")
	}
}

func TestAskAIHistoryPersistence(t *testing.T) {
	t.Setenv("GODIFF_CONFIG_DIR", t.TempDir())
	dir := testRepo(t)
	w, _ := newTestWindow(t, dir)
	w.askAIHistory["main.go"] = []askAITurn{
		{Question: "What changed?", Answer: "Refactored loop.", Agent: "Antigravity", Model: "gemini-2.5-pro"},
	}
	w.saveAskAIHistory()

	w2, _ := newTestWindow(t, dir)
	w2.ensureAskAIHistoryLoaded()
	got := w2.askAIHistory["main.go"]
	if len(got) != 1 || got[0].Question != "What changed?" || got[0].Model != "gemini-2.5-pro" {
		t.Fatalf("reloaded askAIHistory = %+v", got)
	}
}
