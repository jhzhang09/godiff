package main

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

func mustOpenRepo(t *testing.T, dir string) *git.Repo {
	t.Helper()
	repo, err := git.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestInPlaceEditAndSave(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	var mainFile *fileState
	for _, f := range w.files {
		if f.Path == "main.go" {
			mainFile = f
			break
		}
	}
	if mainFile == nil || mainFile.diffState == nil || !mainFile.diffState.Editable {
		t.Fatalf("main.go not editable: %+v", mainFile)
	}
	mainFile.diffState.New.Set(mainFile.newText + "\n// edited in place\n")
	tt.Frame()
	if !mainFile.dirty.Peek() {
		t.Fatal("expected dirty state after in-place edit")
	}
	w.saveFile(mainFile)
	tt.Frame()
	if mainFile.dirty.Peek() {
		t.Fatal("expected dirty state cleared after save")
	}
	disk, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil || !strings.Contains(string(disk), "// edited in place") {
		t.Fatalf("disk file not updated: %v\n%s", err, disk)
	}
}

func TestMarkdownPreviewToggle(t *testing.T) {
	dir := testRepo(t)
	writeFile(t, dir, "README.md", "# Hello Godiff\n\nSome **bold** text.\n")
	w, tt := newTestWindow(t, dir)
	var mdFile *fileState
	for _, f := range w.files {
		if f.Path == "README.md" {
			mdFile = f
			break
		}
	}
	if mdFile == nil {
		t.Fatal("README.md not found")
	}
	mdFile.previewMD.Set(true)
	tt.Frame()
	if !tt.HasText("Hello Godiff") {
		t.Fatalf("markdown preview did not render heading: %q", tt.Texts())
	}
}

func TestDefinitionLookupDialog(t *testing.T) {
	dir := testRepo(t)
	gitIn(t, dir, "add", ".")
	w, tt := newTestWindow(t, dir)
	w.lookupDefinition("main.go", "greet")
	tt.Frame()
	if !w.defOpen.Peek() || !tt.HasText("Definition: greet") || !tt.HasText("main.go:5") {
		t.Fatalf("definition dialog missing expected content: open=%v texts=%q", w.defOpen.Peek(), tt.Texts())
	}
}

func TestRangeAndStagedSplit(t *testing.T) {
	dir := testRepo(t)
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "second")

	repo, err := git.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := newWindow(repo, source{kind: sourceRange, ref: "HEAD~1..HEAD"})
	w.load()
	if w.loadErr != nil || len(w.files) == 0 {
		t.Fatalf("range load failed: %v files=%d", w.loadErr, len(w.files))
	}

	// Test Staged / Unstaged split view
	writeFile(t, dir, "main.go", mainGo+"\n// staged\n")
	if err := repo.StageFile("main.go"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "main.go", mainGo+"\n// staged\n// unstaged\n")

	w2 := newWindow(repo, source{kind: sourceWorkingTree})
	w2.settings.SplitStagedUnstaged = true
	w2.settingsSig.Set(w2.settings)
	w2.load()
	var hasStaged, hasUnstaged bool
	for _, f := range w2.files {
		if f.Section == diff.SectionStaged {
			hasStaged = true
		}
		if f.Section == diff.SectionUnstaged {
			hasUnstaged = true
		}
	}
	if !hasStaged || !hasUnstaged {
		t.Fatalf("expected both staged and unstaged sections, got staged=%v unstaged=%v", hasStaged, hasUnstaged)
	}
	tt := ui.NewTester(w2.view, 1280, 860)
	tt.Frame()
	if !tt.HasText("Staged Changes") || !tt.HasText("Unstaged Changes") {
		t.Fatalf("missing section headers in UI: %q", tt.Texts())
	}
}

func TestWalkthroughUI(t *testing.T) {
	prev := runWalkthroughAgent
	runWalkthroughAgent = func(ctx context.Context, a agent.Agent, req agent.Request, progress func(string)) (*agent.Walkthrough, error) {
		return &agent.Walkthrough{
			Title:    "Greeting Update",
			Focus:    "Update greeting flow and add New()",
			Overview: "Updates the greeting message.",
			Agent:    "Claude Code",
			Steps: []agent.WalkthroughStep{
				{ID: "s1", Section: "Core", Title: "Update greet()", Critical: true, Narrative: "Changes `main.go:5`.", Files: []string{"main.go"}},
				{ID: "s2", Section: "API", Title: "Add New()", Narrative: "Adds `src/new.go:1`.", Files: []string{"src/new.go"}},
			},
		}, nil
	}
	defer func() { runWalkthroughAgent = prev }()

	w, tt := newTestWindow(t, testRepo(t))
	w.walkthroughMode.Set(true)
	st := w.walkthroughFor(w.source)
	st.result, _ = runWalkthroughAgent(context.Background(), agent.Agent{Name: "claude", Label: "Claude Code"}, agent.Request{}, nil)
	w.walkthroughTick.Update(func(n int) int { return n + 1 })
	tt.Frame()

	if !tt.HasText("REVIEW FOCUS") || !tt.HasText("Update greet()") || !tt.HasText("CRITICAL") || !tt.HasText("Add New()") {
		t.Fatalf("walkthrough UI missing step 1 elements: %q", tt.Texts())
	}
	w.stepWalkthrough(1)
	tt.Frame()
	if !tt.HasText("Finish Walkthrough") {
		t.Fatalf("walkthrough UI did not advance to step 2: %q", tt.Texts())
	}
}

func TestDiffViewNotBlankAfterViewSwitch(t *testing.T) {
	prev := cfg.Get().DiffStyle
	cfg.Update(func(s *Settings) { s.DiffStyle = "split" })
	t.Cleanup(func() { cfg.Update(func(s *Settings) { s.DiffStyle = prev }) })

	w, tt := newTestWindow(t, testRepo(t))
	tt.Frame()

	// Switch Tree -> Walkthrough -> step 2 -> step 1
	w.walkthroughMode.Set(true)
	st := w.walkthroughFor(w.source)
	st.result = &agent.Walkthrough{
		Title: "Greeting Update",
		Focus: "Update greeting",
		Steps: []agent.WalkthroughStep{
			{ID: "s1", Section: "Core", Title: "Update greet()", Narrative: "Changes greet.", Files: []string{"main.go"}},
			{ID: "s2", Section: "Tests", Title: "Add New()", Narrative: "Adds helper.", Files: []string{"src/new.go"}},
		},
	}
	w.walkthroughTick.Update(func(n int) int { return n + 1 })
	tt.Frame()
	w.stepWalkthrough(1)
	tt.Frame()
	w.stepWalkthrough(-1)
	tt.Frame()

	if slices.Contains(tt.Texts(), "Find") {
		t.Fatalf("unexpected stray inner Find bar in diff view: %q", tt.Texts())
	}
	// Verify rendered image has non-flat code pixels on both left and right halves of the split view.
	img := tt.Image()
	b := img.Bounds()
	countColors := func(x0, x1, y0, y1 int) int {
		seen := map[uint32]bool{}
		for y := y0; y < y1; y += 2 {
			for x := x0; x < x1; x += 2 {
				r, g, bl, _ := img.At(x, y).RGBA()
				seen[(r>>8)<<16|(g>>8)<<8|(bl>>8)] = true
			}
		}
		return len(seen)
	}
	leftColors := countColors(b.Min.X+350, b.Min.X+750, b.Min.Y+280, b.Min.Y+520)
	rightColors := countColors(b.Min.X+800, b.Min.X+1200, b.Min.Y+280, b.Min.Y+520)
	if leftColors < 4 || rightColors < 4 {
		t.Fatalf("split diff view rendered blank after view switch: leftColors=%d rightColors=%d", leftColors, rightColors)
	}
}

func TestRenderWalkthroughScreenshots(t *testing.T) {
	if os.Getenv("GODIFF_RENDER_PREVIEW") == "" {
		return
	}
	prev := cfg.Get().DiffStyle
	cfg.Update(func(s *Settings) { s.DiffStyle = "split" })
	t.Cleanup(func() { cfg.Update(func(s *Settings) { s.DiffStyle = prev }) })
	outDir := "/Users/zhangjinhu/.gemini/antigravity/brain/707a547a-a65c-493e-b4c7-43a2a024a7dd/scratch"
	os.MkdirAll(outDir, 0o755)

	render := func(name string, dark bool) {
		w := newWindow(mustOpenRepo(t, testRepo(t)), source{kind: sourceWorkingTree})
		w.load()
		tt := ui.NewTesterWith(w.view, 1280, 860, ui.TesterOptions{Dark: dark})
		t.Cleanup(func() {
			if w.unwatchCfg != nil {
				w.unwatchCfg()
			}
			if w.watchStop != nil {
				close(w.watchStop)
			}
		})
		// Exercise Tree -> Walkthrough transition to ensure no blank diff regression.
		tt.Frame()
		w.walkthroughMode.Set(true)
		st := w.walkthroughFor(w.source)
		st.result = &agent.Walkthrough{
			Title:    "Greeting & Architecture Update",
			Focus:    "Scoped optimistic greeting & helper refactor",
			Overview: "Refactors main greeting flow and adds helper package.",
			Agent:    "Claude Code",
			Steps: []agent.WalkthroughStep{
				{ID: "s1", Section: "Core", Title: "Model greeting state", Narrative: "Introduces structured state.", Files: []string{"main.go"}},
				{ID: "s2", Section: "Durability", Title: "Persist removal commands", Critical: true, Narrative: "Persistence retains the removed node and list owners in its dependency set, while command decoding validates persisted removal data cleanly.", Files: []string{"main.go"}, Highlights: []agent.WalkthroughHighlight{{Path: "main.go", Side: "additions", StartLine: 1, EndLine: 2, Note: "Key change"}}},
				{ID: "s3", Section: "Tests", Title: "Cover greeting semantics", Narrative: "Adds unit tests for the new behavior.", Files: []string{"src/new.go"}},
			},
		}
		st.reviewed["s1"] = true
		st.step = 1
		w.walkthroughTick.Update(func(n int) int { return n + 1 })
		tt.Frame()

		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	render("walkthrough-split-light.png", false)
	render("walkthrough-split-dark.png", true)
}

func TestPlanReviewMode(t *testing.T) {
	dir := t.TempDir()
	planPath := filepath.Join(dir, "PLAN.md")
	if err := os.WriteFile(planPath, []byte("# Implementation Plan\n\n- Step 1\n- Step 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := newWindow(nil, source{kind: sourcePlan, ref: planPath})
	w.loadPlanFile(planPath)
	tt := ui.NewTester(w.view, 1280, 860)
	tt.Frame()
	if !tt.HasText("Implementation Plan") {
		t.Fatalf("plan review did not render Markdown: %q", tt.Texts())
	}
}

func TestInstallAgentSkillIn(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	paths, err := installAgentSkillIn(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("expected 2 skill paths, got %v", paths)
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(data), "godiff --plan") {
			t.Fatalf("invalid skill at %s: %v", p, err)
		}
	}
}

func TestRunShareCLI(t *testing.T) {
	dir := testRepo(t)
	out := filepath.Join(t.TempDir(), "share.html")
	req := request{dir: dir, src: source{kind: sourceWorkingTree}, share: true, shareOut: out}
	if err := runShareCLI(req); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(data), "<!doctype html>") || !strings.Contains(string(data), "main.go") {
		t.Fatalf("invalid exported HTML: %v", err)
	}
}

func TestSingleHunkPatchStageUnstage(t *testing.T) {
	dir := testRepo(t)
	repo, err := git.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	oldB := repo.ReadWorkTree("main.go")
	orig := string(oldB)
	lines := strings.Split(orig, "\n")
	if len(lines) < 3 {
		t.Fatalf("unexpected main.go: %q", orig)
	}
	// Stage via buildSingleHunkPatch on a two-hunk edit
	newText := strings.Replace(orig, lines[1], lines[1]+"\n// hunk1", 1)
	h := editor.DiffHunk{OldStart: 1, OldEnd: 2, NewStart: 1, NewEnd: 3}
	patch := buildSingleHunkPatch("main.go", orig, newText, h)
	if !strings.Contains(patch, "--- a/main.go") || !strings.Contains(patch, "+// hunk1") {
		t.Fatalf("unexpected patch:\n%s", patch)
	}
	if err := repo.StagePatch(patch); err != nil {
		t.Fatalf("StagePatch failed: %v\npatch:\n%s", err, patch)
	}
	if err := repo.UnstagePatch(patch); err != nil {
		t.Fatalf("UnstagePatch failed: %v", err)
	}
}

func TestMermaidMarkdownViewAndToggle(t *testing.T) {
	src := "# Arch\n\n```mermaid\nflowchart TD\n  A[Client] --> B[Server]\n```\n"
	w := newWindow(nil, source{kind: sourcePlan, ref: "arch.md"})
	tt := ui.NewTester(func() {
		markdown.View(src, w.markdownOptions())
	}, 900, 600)
	tt.Frame()
	if !tt.HasText("Mermaid · Flowchart") {
		t.Fatalf("expected Mermaid diagram header, got: %q", tt.Texts())
	}
	if err := tt.Click("Source"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Diagram") {
		t.Fatalf("expected toggle back to Diagram button, got: %q", tt.Texts())
	}
}

func TestFullscreenMarkdownPreviewAndGroupControl(t *testing.T) {
	dir := testRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "NOTES.md"), []byte("# Notes\n\nHello **world**.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, tt := newTestWindow(t, dir)
	var mdFile *fileState
	for _, f := range w.files {
		if f.Path == "NOTES.md" {
			mdFile = f
			break
		}
	}
	if mdFile == nil {
		t.Fatal("NOTES.md not found in files")
	}
	mdFile.previewMD.Set(true)
	w.expandedMD.Set(mdFile)
	tt.Frame()
	if !tt.HasText("← Back to Diff") || !tt.HasText("Hello world.") {
		t.Fatalf("expanded markdown preview missing: %q", tt.Texts())
	}
	w.expandedMD.Set(nil)
	tt.Frame()

	// Group control in sidebar
	if err := tt.Click("Kind"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.grouping() != groupKind {
		t.Fatalf("expected groupKind, got %v", w.grouping())
	}
}

func TestWalkthroughRunningProgressAndTimer(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	w.walkthroughMode.Set(true)
	st := w.walkthroughFor(w.source)
	st.running = true
	st.agent = "Claude Code"
	st.progress = "Connected (MiniMax-M3)…"
	st.steps = []string{"Starting Claude Code…", "Connected (MiniMax-M3)…"}
	st.started = time.Now().Add(-5 * time.Second)
	w.walkthroughTick.Update(func(n int) int { return n + 1 })
	tt.Frame()
	if !tt.HasText("Connected (MiniMax-M3)…") {
		t.Fatalf("expected live progress text in walkthrough: %q", tt.Texts())
	}
}

func TestJumpToFileLineAndEstimateAnnotationHeight(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	f := w.files[0]
	f.collapsed.Set(true)
	tt.Frame()

	w.jumpToFileLine(f.Path, 2)
	tt.Frame()
	if f.collapsed.Peek() {
		t.Fatalf("expected %s to uncollapse on jumpToFileLine", f.Path)
	}
	if f.diffState != nil {
		rng, ok := f.diffState.SelectedLines()
		if !ok || rng.Start != 1 || rng.End != 1 {
			t.Fatalf("expected line 2 selected (idx 1), got ok=%v rng=%+v", ok, rng)
		}
	}

	short := estimateAnnotationHeight(80, "one line")
	tall := estimateAnnotationHeight(80, "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7")
	if tall <= short {
		t.Fatalf("expected multiline annotation height (%v) > short (%v)", tall, short)
	}
}

func TestFileNotesForceLoadAndWorkingTreeButton(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	f := w.files[0]

	// AI FileNotes banner
	st := w.analysisFor(w.source)
	st.result = &agent.Analysis{
		OverallSummary: "Summary",
		Groups: []agent.Group{{
			Key:       "g1",
			Label:     "Core",
			FilePaths: []string{f.Path},
			FileNotes: []agent.FileNote{{Path: f.Path, Text: "Important invariant check", Critical: true}},
		}},
	}
	w.rebuildAINotes()
	w.analysisTick.Update(func(n int) int { return n + 1 })
	tt.Frame()
	if !tt.HasText("Important invariant check") {
		t.Fatalf("expected FileNote banner in UI: %q", tt.Texts())
	}

	// forceLoadFile on TooLarge file
	f.TooLarge = true
	f.diffState = nil
	w.filesSig.Set(append([]*fileState(nil), w.files...))
	tt.Frame()
	if !tt.HasText("Load Diff Anyway") {
		t.Fatalf("expected Load Diff Anyway button: %q", tt.Texts())
	}
	w.forceLoadFile(f)
	tt.Frame()
	if f.TooLarge || f.diffState == nil {
		t.Fatalf("expected forceLoadFile to load diffState")
	}

	// Working Tree return button when viewing a commit
	w.setSource(source{kind: sourceCommit, ref: "HEAD"})
	tt.Frame()
	if !tt.HasText("← Working Tree") {
		t.Fatalf("expected ← Working Tree button when viewing commit: %q", tt.Texts())
	}
}
