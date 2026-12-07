package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/godiff/internal/github"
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

func TestCleanWorktreeWalkthroughAndQuickActions(t *testing.T) {
	dir := testRepo(t)
	if out, err := exec.Command("git", "-C", dir, "add", "-A").CombinedOutput(); err != nil {
		t.Fatalf("git add -A: %v: %s", err, out)
	}
	if out, err := exec.Command("git", "-C", dir, "commit", "-m", "Commit all").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v: %s", err, out)
	}

	w, tt := newTestWindow(t, dir)
	w.loadHistory()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(w.historySig.Get()) == 0 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	w.walkthroughMode.Set(true)
	st := w.walkthroughFor(w.source)
	st.result = &agent.Walkthrough{
		Title: "Stale",
		Steps: []agent.WalkthroughStep{{ID: "s1", Title: "Should be hidden", Files: []string{"main.go"}}},
	}
	w.walkthroughTick.Update(func(n int) int { return n + 1 })
	tt.Frame()

	if tt.HasText("Should be hidden") {
		t.Fatalf("stale walkthrough step shown on clean worktree: %q", tt.Texts())
	}
	if !tt.HasText("Review Latest Commit") {
		t.Fatalf("expected Review Latest Commit quick action on clean worktree: %q", tt.Texts())
	}
}

func TestCuratedThemesAndImageDiffAndAgentFlag(t *testing.T) {
	// Curated themes
	stDefault := defaultSettings()
	stCat := defaultSettings()
	stCat.CodeTheme = CodeThemeSpec{Single: "catppuccin"}
	tDef := editorThemeForSettings(ui.DarkTheme(), stDefault)
	tCat := editorThemeForSettings(ui.DarkTheme(), stCat)
	if tDef.Background == tCat.Background {
		t.Fatalf("expected curated catppuccin theme to differ from default")
	}

	// --agent CLI flag
	req, err := parseArgs([]string{"--agent", "agy", "-w"}, t.TempDir())
	if err != nil || req.agent != "agy" || !req.walkthrough {
		t.Fatalf("unexpected parseArgs result: %+v err=%v", req, err)
	}

	// Image diff modes (2-Up, Swipe, Onion Skin)
	mkPNG := func(col color.RGBA) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 20, 20))
		for y := range 20 {
			for x := range 20 {
				img.Set(x, y, col)
			}
		}
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		return buf.Bytes()
	}
	b1, err := ui.DecodeBitmap(mkPNG(color.RGBA{R: 220, A: 255}))
	if err != nil {
		t.Fatal(err)
	}
	b2, err := ui.DecodeBitmap(mkPNG(color.RGBA{G: 200, A: 255}))
	if err != nil {
		t.Fatal(err)
	}
	fs := &fileState{
		File:     &diff.File{Path: "logo.png", Binary: true},
		oldImage: b1,
		newImage: b2,
		oldSize:  120,
		newSize:  180,
	}
	w := newWindow(nil, source{kind: sourceWorkingTree})
	tt := ui.NewTester(func() {
		w.imageDiffView(fs, paletteFor(ui.Current().Theme()))
	}, 700, 480)
	tt.Frame()
	if !tt.HasText("2-Up") || !tt.HasText("Swipe") || !tt.HasText("Onion Skin") {
		t.Fatalf("missing image diff modes: %q", tt.Texts())
	}
	if err := tt.Click("Swipe"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Onion Skin"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestSettingsUIAndI18nSwitching(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	st := w.settingsSig.Peek()
	st.Language = "en"
	w.settings = st
	w.settingsSig.Set(st)
	w.openSettings()
	tt.Frame()

	if !tt.HasText("Settings") || !tt.HasText("Appearance") || !tt.HasText("Syntax Preview") {
		t.Fatalf("expected English settings UI, got: %q", tt.Texts())
	}

	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)
	tt.Frame()

	if !tt.HasText("设置") || !tt.HasText("外观与语言") || !tt.HasText("语法配色预览") {
		t.Fatalf("expected Chinese settings UI after switch, got: %q", tt.Texts())
	}
}

func TestGitWorkflowTabAndDialogs(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	w.refreshGitWorkflow()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(w.gitBranchesSig.Get()) == 0 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	w.switchToGit()
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"All", "LOCAL", "TAGS", "STASHES", "Reflog"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("expected IDEA 3-column Git workspace to contain %q, got: %q", want, texts)
		}
	}
	w.setGitLogFilter("main")
	tt.Frame()
	if w.gitLogFilterRef.Peek() != "main" || !tt.HasText("Show All") {
		t.Fatalf("expected branch filter 'main' with Show All reset button, got: %q", tt.Texts())
	}
	w.setGitLogFilter("")
	w.gitShowReflog.Set(true)
	tt.Frame()
	if !tt.HasText("← Commits") {
		t.Fatalf("expected inline Reflog view inside Git -> Commits")
	}
	w.gitShowReflog.Set(false)
	w.branchPopOpen.Set(true)
	tt.Frame()
	if !tt.HasText("Fetch") || !tt.HasText("Open Git Panel") {
		t.Fatalf("expected Branch & Sync dialog actions, got: %q", tt.Texts())
	}
}

func TestGlobalSearchAndRepoSwitcher(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	w.globalSearchQuery.Set("greet")
	w.globalSearchOpen.Set(true)
	tt.Frame()
	if !tt.HasText("main.go") {
		t.Fatalf("expected global search match in main.go, got: %q", tt.Texts())
	}
	w.globalSearchOpen.Set(false)
	w.repoSwitcherOpen.Set(true)
	tt.Frame()
	if !tt.HasText("Switch Repository") {
		t.Fatalf("expected Switch Repository dialog, got: %q", tt.Texts())
	}
}

func TestPullHeaderChecksAndCommits(t *testing.T) {
	dir := testRepo(t)
	w, _ := newTestWindow(t, dir)
	mergeable := true
	w.pr = &pullState{
		number: 7,
		meta: &github.PullRequest{
			Number:    7,
			Title:     "Add checks UI",
			State:     "open",
			Mergeable: &mergeable,
		},
		checks: &github.ChecksSummary{
			State:  "success",
			Total:  2,
			Passed: 2,
		},
	}
	tt := ui.NewTester(func() {
		w.pullHeaderCard()
	}, 760, 320)
	tt.Frame()
	if !tt.HasText("Mergeable") || !tt.HasText("CI Checks: 2/2 passed") || !tt.HasText("Merge PR…") {
		t.Fatalf("expected PR checks and merge UI, got: %q", tt.Texts())
	}
}

func TestAskAIDialog(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	if len(w.files) == 0 {
		t.Fatal("expected files")
	}
	w.openAskAI(w.files[0])
	tt.Frame()
	if !tt.HasText("Explain this change") || !tt.HasText("Find edge cases or bugs") {
		t.Fatalf("expected Ask AI presets, got: %q", tt.Texts())
	}
}

func TestStashDiffPreviewPopulatesFileText(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	if err := w.repo.StashSave("audit stash", true); err != nil {
		t.Fatal(err)
	}
	w.setSource(source{kind: sourceStash, ref: "stash@{0}"})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if len(w.files) > 0 && !w.loadingSig.Peek() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(w.files) == 0 {
		t.Fatal("expected stash diff files, got 0")
	}
	foundContent := false
	for _, f := range w.files {
		if f.oldText != "" || f.newText != "" {
			foundContent = true
			break
		}
	}
	if !foundContent {
		t.Fatalf("stash diff file oldText/newText all empty (blank screen bug)")
	}
}

func TestFormatFilePatchNoControlBytes(t *testing.T) {
	f := &fileState{
		File: &diff.File{
			Path: "a.go",
			Hunks: []diff.Hunk{
				{
					OldStart: 1, OldLines: 2, NewStart: 1, NewLines: 2,
					Lines: []diff.Line{
						{Kind: diff.Context, Text: "package a"},
						{Kind: diff.Del, Text: "old()"},
						{Kind: diff.Add, Text: "new()"},
					},
				},
			},
		},
	}
	patch := formatFilePatch(f)
	if strings.ContainsAny(patch, "\x00\x01\x02") {
		t.Fatalf("formatFilePatch emitted raw control bytes: %q", patch)
	}
	if !strings.Contains(patch, " package a\n") || !strings.Contains(patch, "-old()\n") || !strings.Contains(patch, "+new()\n") {
		t.Fatalf("unexpected patch output: %q", patch)
	}
}

func TestBranchTreeGrouping(t *testing.T) {
	branches := []git.BranchInfo{
		{Name: "feat/ui", Hash: "1111111"},
		{Name: "feat/auth", Hash: "2222222"},
		{Name: "main", Hash: "3333333", Current: true},
	}
	localTree := buildBranchTree(branches, "local")
	if localTree.count != 3 {
		t.Fatalf("expected 3 local branches, got %d", localTree.count)
	}
	if len(localTree.branches) != 1 || localTree.branches[0].display != "main" {
		t.Fatalf("expected root leaf 'main', got %+v", localTree.branches)
	}
	if len(localTree.dirs) != 1 || localTree.dirs[0].name != "feat" || localTree.dirs[0].count != 2 {
		t.Fatalf("expected 'feat' folder with 2 leaves, got %+v", localTree.dirs)
	}

	remotes := []git.BranchInfo{
		{Name: "upstream/main", Remote: true},
		{Name: "origin/main", Remote: true},
		{Name: "origin/feat/ui", Remote: true},
		{Name: "upstream/release/v1", Remote: true},
	}
	remoteTree := buildBranchTree(remotes, "remote")
	if remoteTree.count != 4 || len(remoteTree.dirs) != 2 {
		t.Fatalf("expected 2 remotes with 4 branches, got %+v", remoteTree)
	}
	if remoteTree.dirs[0].name != "origin" || remoteTree.dirs[1].name != "upstream" {
		t.Fatalf("expected origin pinned before upstream, got %q, %q", remoteTree.dirs[0].name, remoteTree.dirs[1].name)
	}
	if remoteTree.dirs[0].dirs[0].name != "feat" || remoteTree.dirs[1].dirs[0].name != "release" {
		t.Fatalf("expected nested remote folders feat and release")
	}
}

func TestRenderAllViewsAudit(t *testing.T) {
	if os.Getenv("GODIFF_RENDER_PREVIEW") == "" {
		t.Skip("set GODIFF_RENDER_PREVIEW=1 to render audit screenshots")
	}
	outDir := "/Users/zhangjinhu/.gemini/antigravity/brain/707a547a-a65c-493e-b4c7-43a2a024a7dd/scratch"
	_ = os.MkdirAll(outDir, 0o755)
	save := func(name string, view func(), width, height int) {
		t.Helper()
		img := ui.Render(view, width, height, 2)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(outDir, name), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	dir := testRepo(t)
	repo := mustOpenRepo(t, dir)
	if err := repo.CreateBranch("feat/ui", "", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "feat.go"), []byte("package main\nfunc feat() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CommitChanges("Add feat.go", []string{"feat.go"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateTag("v0.2.0", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckoutBranch("main", false); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateBranch("feat/auth", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	headHash := repo.HeadHash()
	_, _ = repo.Git("update-ref", "refs/remotes/origin/main", headHash)
	_, _ = repo.Git("update-ref", "refs/remotes/origin/feat/ui", "feat/ui")
	_, _ = repo.Git("update-ref", "refs/remotes/upstream/main", headHash)
	_, _ = repo.Git("update-ref", "refs/remotes/upstream/release/v1", "feat/ui")
	// Create a stash on a temporary change, then re-apply/keep stash for preview
	if err := repo.StashSave("wip: greeting polish", true); err != nil {
		t.Fatal(err)
	}
	_ = repo.StashApply("stash@{0}")

	w, tt := newTestWindow(t, dir)
	w.historyAllBranches.Set(true)
	w.refreshGitWorkflow()
	w.loadHistory()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && (len(w.gitBranchesSig.Get()) < 2 || len(w.historySig.Get()) < 2 || len(w.gitStashesSig.Get()) == 0) {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}

	// 1. Settings dialog in Chinese
	st := w.settingsSig.Peek()
	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)
	w.settingsOpen.Set(true)
	save("audit-settings-zh.png", w.view, 1280, 820)
	w.settingsOpen.Set(false)

	// 1b. Changes, IDEA 3-column Git & Commit views in Chinese
	w.switchToFiles()
	save("audit-changes-zh.png", w.view, 1280, 820)
	w.switchToGit()
	if commits := w.historySig.Peek(); len(commits) > 0 {
		w.setSource(source{kind: sourceCommit, ref: commits[0].Hash})
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !w.loadingSig.Peek() && w.commitSig.Peek() != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	save("audit-git-idea-zh.png", w.view, 1280, 820)
	w.setGitLogFilter("feat/ui")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && w.historyBusy.Load() {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	save("audit-git-filter-zh.png", w.view, 1280, 820)
	w.setGitLogFilter("")
	w.switchToFiles()
	w.commitOpen.Set(true)
	w.reconcileCommitPaths()
	save("audit-commit-zh.png", w.view, 1280, 820)
	w.commitOpen.Set(false)

	// Switch back to English for remaining screenshots
	st.Language = "en"
	w.settings = st
	w.settingsSig.Set(st)

	// 2. Changes Tree view (Roost Day)
	w.switchToFiles()
	save("audit-changes-tree.png", w.view, 1280, 820)

	// 2a. IDEA 3-column Git workspace (English)
	w.switchToGit()
	if commits := w.historySig.Peek(); len(commits) > 0 {
		w.setSource(source{kind: sourceCommit, ref: commits[0].Hash})
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !w.loadingSig.Peek() && w.commitSig.Peek() != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	save("audit-git-idea-en.png", w.view, 1280, 820)

	// 2b. Git Stash Banner + Stash Diff
	w.setSource(source{kind: sourceStash, ref: "stash@{0}"})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if len(w.files) > 0 && !w.loadingSig.Peek() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	save("audit-git-stash-diff.png", w.view, 1280, 820)
	w.setSource(source{kind: sourceWorkingTree})

	// 3. Git -> Commits Multi-Branch Graph
	w.switchToHistory()
	save("audit-history-graph.png", w.view, 1280, 820)

	// 4. Branch & Sync dialog
	w.tab.Set(0)
	w.branchPopOpen.Set(true)
	save("audit-branch-sync.png", w.view, 1280, 820)
	w.branchPopOpen.Set(false)

	// 5. Commit view
	w.commitOpen.Set(true)
	w.reconcileCommitPaths()
	save("audit-commit.png", w.view, 1280, 820)
	w.commitOpen.Set(false)

	// 6. Global Search dialog
	w.globalSearchQuery.Set("greet")
	w.globalSearchOpen.Set(true)
	save("audit-global-search.png", w.view, 1280, 820)
	w.globalSearchOpen.Set(false)

	// 7. Walkthrough Empty State (Chinese)
	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)
	w.clearWalkthroughFor(w.source)
	w.walkthroughMode.Set(true)
	save("audit-walkthrough-empty-zh.png", w.view, 1280, 820)

	// 8. Walkthrough Active State (Chinese)
	wtSt := w.walkthroughFor(w.source)
	wtSt.result = &agent.Walkthrough{
		Title: "优化问候逻辑与边界处理",
		Focus: "更新 greet() 返回值并新增 src/new.go 辅助函数",
		Steps: []agent.WalkthroughStep{
			{
				ID:        "s1",
				Section:   "核心逻辑",
				Title:     "更新 greet 输出格式",
				Critical:  true,
				Narrative: "将 `greet` 的问候语由 `Hello` 调整为 `Hi` 并补充感叹号，提升交互语气。",
				Files:     []string{"main.go"},
				Highlights: []agent.WalkthroughHighlight{
					{Path: "main.go", Side: "additions", StartLine: 6, EndLine: 6, Note: "核心输出变更"},
				},
			},
			{
				ID:        "s2",
				Section:   "扩展模块",
				Title:     "新增 src.New 入口",
				Narrative: "在 `src/new.go` 中补充新的模块初始化函数。",
				Files:     []string{"src/new.go"},
			},
		},
	}
	wtSt.step = 0
	w.walkthroughTick.Update(func(n int) int { return n + 1 })
	save("audit-walkthrough-active-zh.png", w.view, 1280, 820)
}

func TestWalkthroughRejectsLegacyAndStaleHeadCache(t *testing.T) {
	dir := testRepo(t)
	w, _ := newTestWindow(t, dir)
	p := walkthroughPath(w.repo.Root, w.source)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Legacy raw Walkthrough JSON without HeadHash/Fingerprints must be rejected on working tree.
	legacy, _ := json.Marshal(agent.Walkthrough{
		Title: "Old Legacy Walkthrough",
		Steps: []agent.WalkthroughStep{{ID: "old", Title: "Stale step", Files: []string{"main.go"}}},
	})
	if err := os.WriteFile(p, legacy, 0o644); err != nil {
		t.Fatal(err)
	}
	st := w.walkthroughFor(w.source)
	st.checked = false
	st.result = nil
	w.loadSavedWalkthrough(w.source)
	if st.result != nil {
		t.Fatalf("expected legacy walkthrough cache to be rejected, got %+v", st.result)
	}

	// 2. SavedWalkthrough with an old HeadHash must be rejected even if file paths match.
	fps := map[string]string{}
	for _, f := range w.files {
		if !f.Directory {
			fps[f.Path] = f.Fingerprint
		}
	}
	stale, _ := json.Marshal(savedWalkthrough{
		HeadHash:     "0000000000000000000000000000000000000000",
		Fingerprints: fps,
		Walkthrough: &agent.Walkthrough{
			Title: "Old Commit Walkthrough",
			Steps: []agent.WalkthroughStep{{ID: "old2", Title: "Stale head step", Files: []string{"main.go"}}},
		},
	})
	if err := os.WriteFile(p, stale, 0o644); err != nil {
		t.Fatal(err)
	}
	st.checked = false
	st.result = nil
	w.loadSavedWalkthrough(w.source)
	if st.result != nil {
		t.Fatalf("expected stale HeadHash walkthrough to be rejected, got %+v", st.result)
	}
}

func TestNavigationAndShortcutsConsistency(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)

	// Starting from Walkthrough + Commit open, switching to any tab must reset both.
	w.switchToWalkthrough()
	w.commitOpen.Set(true)
	w.setSource(source{kind: sourceCommit, ref: "HEAD"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && w.loadingSig.Peek() {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	w.switchToFiles()
	if w.walkthroughMode.Peek() || w.commitOpen.Peek() || w.tab.Peek() != 0 || !w.sidebarShown.Peek() || w.source.kind != sourceWorkingTree {
		t.Fatalf("switchToFiles did not reset modes cleanly: wt=%v commit=%v tab=%d sb=%v src=%v",
			w.walkthroughMode.Peek(), w.commitOpen.Peek(), w.tab.Peek(), w.sidebarShown.Peek(), w.source.kind)
	}

	w.switchToWalkthrough()
	w.commitOpen.Set(true)
	w.switchToHistory()
	if w.walkthroughMode.Peek() || w.commitOpen.Peek() || w.tab.Peek() != 1 || w.gitSubTab.Peek() != 0 || !w.sidebarShown.Peek() {
		t.Fatalf("switchToHistory did not open Git -> Commits cleanly")
	}

	w.switchToWalkthrough()
	w.commitOpen.Set(true)
	w.switchToGitBranches()
	if w.walkthroughMode.Peek() || w.commitOpen.Peek() || w.tab.Peek() != 1 || w.gitSubTab.Peek() != 1 || !w.sidebarShown.Peek() {
		t.Fatalf("switchToGitBranches did not open Git -> Branches cleanly")
	}

	w.switchToWalkthrough()
	w.commitOpen.Set(true)
	w.switchToPulls()
	if w.walkthroughMode.Peek() || w.commitOpen.Peek() || w.tab.Peek() != 2 || !w.sidebarShown.Peek() {
		t.Fatalf("switchToPulls did not reset modes cleanly")
	}

	w.toggleWalkthrough()
	if !w.walkthroughMode.Peek() || w.tab.Peek() != 2 {
		t.Fatalf("toggleWalkthrough should enable walkthrough without mutating active workspace tab")
	}
	w.toggleWalkthrough()
	if w.walkthroughMode.Peek() {
		t.Fatalf("second toggleWalkthrough should disable walkthrough")
	}

	// '?' shortcut should open helpOpen cleanly (previously broken by duplicate registration), and Escape closes it.
	tt.Frame()
	tt.Key(ui.Shift, ui.KeySlash)
	tt.Frame()
	if !w.helpOpen.Peek() {
		t.Fatalf("expected '?' shortcut to open shortcuts help dialog")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if w.helpOpen.Peek() {
		t.Fatalf("expected Escape to close shortcuts help dialog")
	}
}

func TestChineseI18nCoverage(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	st := w.settingsSig.Peek()
	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)
	tt.Frame()

	for _, want := range []string{"变更", "Git", "评审", "AI 导览", "提交…", "已阅"} {
		if !tt.HasText(want) {
			t.Errorf("expected Chinese UI text %q in main view", want)
		}
	}

	w.switchToGit()
	tt.Frame()
	gitTexts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"全部提交", "本地分支", "标签", "贮藏", "操作日志"} {
		if !strings.Contains(gitTexts, want) {
			t.Errorf("expected Chinese Git workspace text %q, got: %q", want, gitTexts)
		}
	}
	w.switchToFiles()

	w.commitOpen.Set(true)
	w.reconcileCommitPaths()
	tt.Frame()
	for _, want := range []string{"提交变更", "提交标题", "详细描述", "全选", "全不选"} {
		if !tt.HasText(want) {
			t.Errorf("expected Chinese UI text %q in commit view", want)
		}
	}
	w.commitOpen.Set(false)

	w.helpOpen.Set(true)
	tt.Frame()
	for _, want := range []string{"快捷键一览", "导航", "Diff 与搜索", "AI 与设置"} {
		if !tt.HasText(want) {
			t.Errorf("expected Chinese UI text %q in shortcuts dialog", want)
		}
	}
	w.helpOpen.Set(false)

	w.globalSearchOpen.Set(true)
	tt.Frame()
	if !tt.HasText("跨文件全局搜索") || !tt.HasText("输入关键词搜索全部变更文件。") {
		t.Errorf("expected Chinese UI text in global search dialog")
	}
	w.globalSearchOpen.Set(false)

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in Chinese UI test: %v", u)
	}
}
