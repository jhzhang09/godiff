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
	rt := w.createAISession(w.source)
	rt.session.Walkthrough, _ = runWalkthroughAgent(context.Background(), agent.Agent{Name: "claude", Label: "Claude Code"}, agent.Request{}, nil)
	w.openHistoryRecord(rt, aiModeWalkthrough)
	w.bumpAITick()
	tt.Frame()

	if !tt.HasText("Update greet()") || !tt.HasText("CRITICAL") || !tt.HasText("Add New()") {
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

	// Switch Tree -> AI Walkthrough -> step 2 -> step 1
	rt := w.createAISession(w.source)
	rt.session.Walkthrough = &agent.Walkthrough{
		Title: "Greeting Update",
		Focus: "Update greeting",
		Steps: []agent.WalkthroughStep{
			{ID: "s1", Section: "Core", Title: "Update greet()", Narrative: "Changes greet.", Files: []string{"main.go"}},
			{ID: "s2", Section: "Tests", Title: "Add New()", Narrative: "Adds helper.", Files: []string{"src/new.go"}},
		},
	}
	w.openHistoryRecord(rt, aiModeWalkthrough)
	w.bumpAITick()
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
	outDir := os.Getenv("GODIFF_RENDER_PREVIEW_DIR")
	if outDir == "" {
		outDir = t.TempDir()
	}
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
		rt := w.createAISession(w.source)
		rt.session.Walkthrough = &agent.Walkthrough{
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
		rt.session.Reviewed["s1"] = true
		rt.session.ActiveStep = 1
		w.openHistoryRecord(rt, aiModeWalkthrough)
		w.bumpAITick()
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
	patch := buildSingleHunkPatch("main.go", "main.go", orig, newText, h)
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
	rt := w.createAISession(w.source)
	rt.tourJob.running = true
	rt.tourJob.agent = "Claude Code"
	rt.tourJob.progress = "Connected (MiniMax-M3)…"
	rt.tourJob.steps = []string{"Starting Claude Code…", "Connected (MiniMax-M3)…"}
	rt.tourJob.started = time.Now().Add(-5 * time.Second)
	w.openHistoryRecord(rt, aiModeWalkthrough)
	w.bumpAITick()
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
	rt := w.createAISession(w.source)
	rt.session.HeadHash = w.repo.HeadHash()
	rt.session.Review = &agent.Analysis{
		OverallSummary: "Summary",
		Groups: []agent.Group{{
			Key:       "g1",
			Label:     "Core",
			FilePaths: []string{f.Path},
			FileNotes: []agent.FileNote{{Path: f.Path, Text: "Important invariant check", Critical: true}},
		}},
	}
	if rt.session.Fingerprints == nil {
		rt.session.Fingerprints = map[string]string{}
		for _, f := range w.files {
			if !f.Directory {
				rt.session.Fingerprints[f.Path] = f.Fingerprint
			}
		}
	}
	w.rebuildAINotes()
	w.bumpAITick()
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
	w.openAIForSource(w.source, aiModeWalkthrough, false)
	tt.Frame()

	if !tt.HasText("History Commits…") {
		t.Fatalf("expected History Commits… scope button on clean worktree AI Studio: %q", tt.Texts())
	}
	w.switchToFiles()
	tt.Frame()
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
	if w.sourceSig.Peek().kind != sourceWorkingTree {
		t.Fatalf("expected switchToGit not to hijack working tree source, got %v", w.sourceSig.Peek().kind)
	}
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"All", "LOCAL", "TAGS", "STASHES", "Reflog", "Git History & Branches"} {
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

func TestChangedFilesPanelInCommitView(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	w.loadHistory()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(w.historySig.Get()) == 0 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	commits := w.historySig.Peek()
	if len(commits) == 0 {
		t.Fatalf("expected at least 1 commit")
	}
	w.switchToGit()
	w.setSource(source{kind: sourceCommit, ref: commits[0].Hash})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !w.loadingSig.Peek() && len(w.filesSig.Peek()) > 0 && w.commitSig.Peek() != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "Changed Files (") {
		t.Fatalf("expected Changed Files panel in commit view, got: %q", tt.Texts())
	}

	st := w.settingsSig.Peek()
	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "变更文件 (") {
		t.Fatalf("expected Chinese Changed Files panel, got: %q", tt.Texts())
	}
}

func TestCheckoutDirtyConflictDetection(t *testing.T) {
	if !isCheckoutDirtyConflict("error: Your local changes to the following files would be overwritten by checkout:") {
		t.Fatalf("expected dirty conflict detection for overwritten by checkout")
	}
	if !isCheckoutDirtyConflict("Please commit your changes or stash them before you switch branches.") {
		t.Fatalf("expected dirty conflict detection for commit or stash prompt")
	}
	if isCheckoutDirtyConflict("fatal: Unable to create '.git/index.lock': File exists.") {
		t.Fatalf("did not expect index.lock error to be treated as dirty worktree conflict")
	}
	if isCheckoutDirtyConflict("error: pathspec 'missing' did not match any file(s) known to git") {
		t.Fatalf("did not expect missing branch error to be treated as dirty worktree conflict")
	}
}

func TestRenderAllViewsAudit(t *testing.T) {
	if os.Getenv("GODIFF_RENDER_PREVIEW") == "" {
		t.Skip("set GODIFF_RENDER_PREVIEW=1 to render audit screenshots")
	}
	outDir := os.Getenv("GODIFF_RENDER_PREVIEW_DIR")
	if outDir == "" {
		outDir = t.TempDir()
	}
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
		if !w.loadingSig.Peek() && len(w.filesSig.Peek()) > 0 && w.commitSig.Peek() != nil {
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
	w.switchToAI()
	save("audit-walkthrough-zh.png", w.view, 1280, 820)
	rt1 := w.createAISession(source{kind: sourceWorkingTree})
	rt1.session.Review = &agent.Analysis{
		Agent:          "claude",
		OverallSummary: "工作区代码结构清晰，建议补充边界测试",
		Groups:         []agent.Group{{Label: "Core", LineNotes: []agent.LineNote{{Path: "main.go", Line: 1, Text: "note"}}}},
	}
	w.saveAISession(rt1)
	rt2 := w.createAISession(source{kind: sourceCommit, ref: repo.HeadHash()})
	rt2.session.Walkthrough = &agent.Walkthrough{
		Title: "新增 feat.go 核心逻辑导览",
		Agent: "codex",
		Steps: []agent.WalkthroughStep{{ID: "s1", Title: "概览"}},
	}
	w.saveAISession(rt2)
	save("audit-ai-history-zh.png", w.view, 1280, 820)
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
		if !w.loadingSig.Peek() && len(w.filesSig.Peek()) > 0 && w.commitSig.Peek() != nil {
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

	// 7. AI Studio Empty State (Chinese)
	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)
	ids, _ := w.clearableAISessions()
	w.clearAISessions(ids)
	w.openAIForSource(w.source, aiModeWalkthrough, false)
	save("audit-walkthrough-empty-zh.png", w.view, 1280, 820)

	// 8. AI Studio Walkthrough Active State (Chinese)
	wtRt := w.createAISession(w.source)
	wtRt.session.Walkthrough = &agent.Walkthrough{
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
	wtRt.session.ActiveStep = 0
	w.bumpAITick()
	save("audit-walkthrough-active-zh.png", w.view, 1280, 820)
}

func TestStaleWorktreeSessionReadableInStudioButIsolatedFromLiveDiff(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)

	rt := w.createAISession(w.source)
	rt.session.HeadHash = "0000000000000000000000000000000000000000"
	rt.session.Review = &agent.Analysis{
		Agent:          "claude",
		OverallSummary: "Old head review summary",
		Groups: []agent.Group{{
			Label:     "Core",
			LineNotes: []agent.LineNote{{Path: "main.go", Line: 1, Text: "Stale live note"}},
		}},
	}
	rt.session.Walkthrough = &agent.Walkthrough{
		Title: "Old Head Walkthrough",
		Steps: []agent.WalkthroughStep{{ID: "s1", Title: "Historical Step", Files: []string{"main.go"}}},
	}
	w.saveAISession(rt)

	// 1. Live Diff in Changes tab must NOT attach stale worktree AI notes.
	w.switchToFiles()
	if rt.session.Fingerprints == nil {
		rt.session.Fingerprints = map[string]string{}
		for _, f := range w.files {
			if !f.Directory {
				rt.session.Fingerprints[f.Path] = f.Fingerprint
			}
		}
	}
	w.rebuildAINotes()
	tt.Frame()
	if len(w.notes) != 0 {
		t.Fatalf("expected stale worktree review not to pollute live diff notes, got %d", len(w.notes))
	}

	// 2. Selecting the historical session in AI Studio must stay in tab=3 and remain readable with stale notice.
	w.openHistoryRecord(rt, aiModeWalkthrough)
	tt.Frame()
	if w.tab.Peek() != 0 || !tt.HasText("Historical Step") {
		t.Fatalf("expected historical session to remain readable in AI Studio, tab=%d texts=%q", w.tab.Peek(), tt.Texts())
	}
	if !tt.HasText("Repository HEAD moved since this snapshot. Showing saved history.") {
		t.Fatalf("expected stale head notice in AI Studio, got: %q", tt.Texts())
	}
}

func TestNavigationAndShortcutsConsistency(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)

	// Starting from AI Studio + Commit open, switching to any tab must reset commitOpen cleanly.
	w.switchToAI()
	w.commitOpen.Set(true)
	w.setSource(source{kind: sourceCommit, ref: "HEAD"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && w.loadingSig.Peek() {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	w.switchToFiles()
	if w.tab.Peek() != 0 || w.commitOpen.Peek() || !w.sidebarShown.Peek() || w.source.kind != sourceWorkingTree {
		t.Fatalf("switchToFiles did not reset modes cleanly: tab=%d commit=%v sb=%v src=%v",
			w.tab.Peek(), w.commitOpen.Peek(), w.sidebarShown.Peek(), w.source.kind)
	}

	w.switchToAI()
	w.commitOpen.Set(true)
	w.switchToHistory()
	if w.commitOpen.Peek() || w.tab.Peek() != 1 || w.gitSubTab.Peek() != 0 || !w.sidebarShown.Peek() {
		t.Fatalf("switchToHistory did not open Git -> Commits cleanly")
	}

	w.switchToAI()
	w.commitOpen.Set(true)
	w.switchToGitBranches()
	if w.commitOpen.Peek() || w.tab.Peek() != 1 || w.gitSubTab.Peek() != 1 || !w.sidebarShown.Peek() {
		t.Fatalf("switchToGitBranches did not open Git -> Branches cleanly")
	}

	w.switchToAI()
	w.commitOpen.Set(true)
	w.switchToPulls()
	if w.commitOpen.Peek() || w.tab.Peek() != 2 || !w.sidebarShown.Peek() {
		t.Fatalf("switchToPulls did not reset modes cleanly")
	}

	w.toggleWalkthrough()
	if w.tab.Peek() == 3 || w.gitAnalysisPane.Peek() != 2 || w.aiViewMode.Peek() != aiModeWalkthrough {
		t.Fatalf("toggleWalkthrough should open AI Studio in Walkthrough mode, got tab=%d mode=%d", w.tab.Peek(), w.aiViewMode.Peek())
	}
	w.toggleWalkthrough()
	if w.gitAnalysisPane.Peek() != 0 {
		t.Fatalf("second toggleWalkthrough should return to the diff, got pane=%d", w.gitAnalysisPane.Peek())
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

	for _, want := range []string{"变更", "Git", "评审", "AI", "提交…", "已阅"} {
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
	for _, want := range []string{"快捷键一览", "导航", "Diff 与搜索", "代码审查"} {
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

func TestReviewsTabIsolation(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	w.switchToPulls()
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "Pull & Merge Requests") {
		t.Fatalf("expected isolated Reviews empty surface, got: %q", texts)
	}
	if strings.Contains(texts, "greet") {
		t.Fatalf("Reviews tab must not leak working-tree diff content")
	}
}

func TestMultiCommitSelectionAndAIWalkthroughScope(t *testing.T) {
	dir := testRepo(t)
	repo := mustOpenRepo(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CommitChanges("Second commit", []string{"extra.txt"}); err != nil {
		t.Fatal(err)
	}

	w, tt := newTestWindow(t, dir)
	w.loadHistory()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(w.historySig.Get()) < 2 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	commits := w.historySig.Peek()
	if len(commits) < 2 {
		t.Fatalf("expected at least 2 commits, got %d", len(commits))
	}

	w.switchToGit()
	tt.Frame()
	for _, cm := range commits[:2] {
		if err := tt.Click(w.tfPeek("sidebar.select_commit", cm.Short)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if w.source.kind != sourceCommits || len(w.gitCheckedCommits) != 2 {
		t.Fatalf("checkboxes did not open combined diff: %+v", w.source)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !w.loadingSig.Peek() && w.sourceSig.Peek().kind == sourceCommits && len(w.filesSig.Peek()) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "2 Commits") || !strings.Contains(texts, "Changed Files (") {
		t.Fatalf("expected multiCommitBanner and changedFilesCard, got: %q", texts)
	}

	w.switchToAI()
	tt.Frame()
	aiTexts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(aiTexts, "AI Studio") || strings.Contains(aiTexts, "Change…") || strings.Contains(aiTexts, "Outline") {
		t.Fatalf("history must only provide record lookup and management, got: %q", aiTexts)
	}
	tt.Frame()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads in AI Studio outline tab: %v", u)
	}
}

func TestTabSwitchingPreservesGitAndWalkthroughSessions(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	w.loadHistory()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(w.historySig.Get()) == 0 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	c0 := w.historySig.Peek()[0]

	// 1. Select commit in Git -> switch to Changes -> switch back to Git -> must restore commit!
	w.switchToGit()
	w.setSource(source{kind: sourceCommit, ref: c0.Hash})
	tt.Frame()
	w.switchToFiles()
	tt.Frame()
	if w.sourceSig.Peek().kind != sourceWorkingTree {
		t.Fatalf("expected Changes tab to show working tree, got %v", w.sourceSig.Peek())
	}
	w.switchToGit()
	tt.Frame()
	if w.sourceSig.Peek().kind != sourceCommit || w.sourceSig.Peek().ref != c0.Hash {
		t.Fatalf("expected Git tab to restore commit %s, got %+v", c0.Hash, w.sourceSig.Peek())
	}

	// 分析历史不改变当前浏览范围，返回恢复进入历史时的视图。
	w.openAIForSource(source{kind: sourceCommit, ref: c0.Hash}, aiModeWalkthrough, false)
	tt.Frame()
	w.switchToFiles()
	tt.Frame()
	before := w.source
	w.switchToAI()
	tt.Frame()
	if w.source != before {
		t.Fatalf("history changed the browsing scope: %+v", w.source)
	}
	w.returnFromHistory()
	if w.tab.Peek() != 0 || w.source != before {
		t.Fatal("history did not restore the previous view")
	}

}

func TestAIHistorySaveListRestoreAndDelete(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := testRepo(t)
	repo := mustOpenRepo(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "h.txt"), []byte("hist\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c2, err := repo.CommitChanges("Hist commit", []string{"h.txt"})
	if err != nil {
		t.Fatal(err)
	}

	w, tt := newTestWindow(t, dir)
	w.loadHistory()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(w.historySig.Get()) < 2 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	c1 := w.historySig.Peek()[1].Hash

	revSrc := source{kind: sourceCommit, ref: c1}
	rt1 := w.createAISession(revSrc)
	rt1.session.Review = &agent.Analysis{
		Agent:          "claude",
		OverallSummary: "Review summary for c1",
		Groups: []agent.Group{{
			Label:     "Core",
			LineNotes: []agent.LineNote{{Path: "main.go", Line: 1, Text: "note"}},
		}},
	}
	w.saveAISession(rt1)

	wtHashes := []string{c1, c2}
	slices.Sort(wtHashes)
	wtSrc := source{kind: sourceCommits, ref: strings.Join(wtHashes, ",")}
	rt2 := w.createAISession(wtSrc)
	rt2.session.Walkthrough = &agent.Walkthrough{
		Title: "Two Commit Tour",
		Agent: "codex",
		Steps: []agent.WalkthroughStep{{ID: "s1", Title: "Step 1"}},
	}
	w.saveAISession(rt2)

	// Also verify multiple sessions for the same scope do not overwrite each other.
	rt3 := w.createAISession(revSrc)
	rt3.session.Review = &agent.Analysis{Agent: "codex", OverallSummary: "Second review for c1"}
	w.saveAISession(rt3)

	items := w.listAISessions()
	if len(items) != 3 {
		t.Fatalf("expected 3 AI sessions, got %d", len(items))
	}

	w.switchToAI()
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "Two Commit Tour") {
		t.Fatalf("expected AI Studio sidebar to list 'Two Commit Tour', got: %q", tt.Texts())
	}

	w.selectAISession(rt1.session.ID)
	tt.Frame()
	if w.tab.Peek() != 1 || w.aiViewMode.Peek() != aiModeReview || w.sourceSig.Peek() != revSrc {
		t.Fatalf("expected review session select to stay in tab=3, mode=review, src=%+v; got tab=%d mode=%d src=%+v",
			revSrc, w.tab.Peek(), w.aiViewMode.Peek(), w.sourceSig.Peek())
	}

	w.selectAISession(rt2.session.ID)
	tt.Frame()
	if w.tab.Peek() != 1 || w.aiViewMode.Peek() != aiModeWalkthrough || w.sourceSig.Peek() != wtSrc {
		t.Fatalf("expected walkthrough session select to stay in tab=3, mode=walkthrough, src=%+v; got tab=%d mode=%d src=%+v",
			wtSrc, w.tab.Peek(), w.aiViewMode.Peek(), w.sourceSig.Peek())
	}

	w.deleteAISession(rt1.session.ID)
	if got := w.listAISessions(); len(got) != 2 {
		t.Fatalf("expected 2 remaining sessions after delete, got %d", len(got))
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads in AI session test: %v", u)
	}
}

func TestOpenSourceInWorkspaceAndLegacyImport(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := testRepo(t)
	repo := mustOpenRepo(t, dir)

	// Seed legacy analyses & walkthroughs files before opening window.
	legacyDir := filepath.Join(configDir(), "analyses")
	_ = os.MkdirAll(legacyDir, 0o755)
	src := source{kind: sourceCommit, ref: "HEAD"}
	legacyAnalysis, _ := json.Marshal(savedAnalysis{
		RepoRoot:   repo.Root,
		SourceKind: sourceCommit,
		SourceRef:  "HEAD",
		ScopeLabel: "Commit HEAD",
		Title:      "Legacy Imported Review",
		SavedAt:    time.Now(),
		Analysis:   &agent.Analysis{Agent: "claude", OverallSummary: "Legacy Imported Review"},
	})
	_ = os.WriteFile(filepath.Join(legacyDir, analysisKey(repo.Root, src)+".json"), legacyAnalysis, 0o644)

	w, tt := newTestWindow(t, dir)
	sessions := w.listAISessions()
	if len(sessions) != 1 || sessions[0].session.Title != "Legacy Imported Review" {
		t.Fatalf("expected 1 imported legacy session, got %+v", sessions)
	}

	// Opening a commit from PRs tab must switch to Git tab (tab=1).
	w.switchToPulls()
	w.openSourceInWorkspace(source{kind: sourceCommit, ref: "HEAD"})
	tt.Frame()
	if w.tab.Peek() != 1 || w.sourceSig.Peek().kind != sourceCommit {
		t.Fatalf("expected openSourceInWorkspace to switch to tab=1, got tab=%d src=%+v", w.tab.Peek(), w.sourceSig.Peek())
	}
}

func TestAIReviewFormattingCopyAndGroupHeader(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)

	st := w.settingsSig.Peek()
	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)

	longNote := "This is a very long review note that previously overflowed the right edge of the AI Review card when rendered with NoWrap(true), and it must now wrap cleanly across multiple lines with `inlineCode`."
	rt := w.createAISession(w.source)
	rt.session.HeadHash = w.repo.HeadHash()
	rt.session.Review = &agent.Analysis{
		Agent:          "codex",
		Model:          "gpt-5",
		OverallSummary: "Overall review summary.",
		Groups: []agent.Group{{
			Key:       "g1",
			Label:     "AI 审查会话",
			Summary:   "AI Studio 将审查和导览关联到具体的比较范围，支持保存、恢复和删除会话。",
			Critical:  true,
			FilePaths: []string{"main.go"},
			LineNotes: []agent.LineNote{{
				Path:     "main.go",
				Side:     "additions",
				Line:     5,
				Text:     longNote,
				Critical: true,
			}},
		}},
	}
	w.saveAISession(rt)

	// Verify formatAnalysisForAI & formatSingleNoteForAI
	md := formatAnalysisForAI(rt.session.Review, rt.session.ScopeLabel, "# Fix these", "zh-CN", false)
	if !strings.Contains(md, "# Fix these") || !strings.Contains(md, "[CRITICAL]") || !strings.Contains(md, "`main.go:5`") || !strings.Contains(md, "inlineCode") || !strings.Contains(md, "必须修复") {
		t.Fatalf("unexpected formatAnalysisForAI output:\n%s", md)
	}
	single := formatSingleNoteForAI(&aiNote{path: "main.go", side: sideOld, line: 5, text: "Check nil", critical: true})
	if !strings.Contains(single, "[CRITICAL] `main.go:5` (deleted line): Check nil") {
		t.Fatalf("unexpected formatSingleNoteForAI output: %q", single)
	}

	// Verify Chinese relative time formatting
	if got := relativeTimeLang(time.Now().Add(-3*time.Minute), time.Now(), "zh-CN"); !strings.Contains(got, "分钟前") {
		t.Fatalf("expected Chinese relative time, got %q", got)
	}

	// Render AI Review in AI Studio and verify Copy for AI button + group header viewed count + full note text
	w.openHistoryRecord(rt, aiModeReview)
	w.regroup()
	w.bumpAITick()
	tt.Frame()

	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"报告选项", "AI 审查会话", "时间未知"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("expected %q in AI Review UI, got:\n%s", want, texts)
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads in AI Review UI: %v", u)
	}

	tt.SetSystemMenus(true)
	if err := tt.Click("报告选项"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("复制给 AI"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tt.Clipboard(), "main.go:5") {
		t.Fatal("复制操作未包含报告中的位置")
	}

	// Verify creating a second session on the same scope preserves the first (atomic save + no overwrite)
	rt2 := w.createAISession(w.source)
	rt2.session.Review = &agent.Analysis{Agent: "claude", OverallSummary: "Second review"}
	w.saveAISession(rt2)
	if got := len(w.listAISessions()); got != 2 {
		t.Fatalf("expected 2 preserved sessions, got %d", got)
	}
}

func TestPinnedDiffAIBarNoteNavigationAndFileStaleness(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)

	// 1. Before any review, Changes tab must show quick AI Review & AI Walkthrough bar
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "AI Review") || !strings.Contains(texts, "Walkthrough") {
		t.Fatalf("expected quick AI bar in Changes tab, got:\n%s", texts)
	}

	// 2. Add a session with 2 notes + stale fingerprint for main.go
	rt := w.createAISession(w.source)
	rt.session.HeadHash = w.repo.HeadHash()
	rt.session.Fingerprints = map[string]string{}
	for _, f := range w.files {
		if !f.Directory {
			rt.session.Fingerprints[f.Path] = f.Fingerprint
		}
	}
	rt.session.Review = &agent.Analysis{
		Agent:          "codex",
		OverallSummary: "Two notes summary",
		Groups: []agent.Group{{
			Key:       "g1",
			Label:     "Core",
			FilePaths: []string{"main.go", "src/new.go"},
			LineNotes: []agent.LineNote{
				{Path: "main.go", Side: "additions", Line: 5, Text: "First note"},
				{Path: "src/new.go", Side: "additions", Line: 3, Text: "Second note", Critical: true},
			},
		}},
	}
	w.saveAISession(rt)
	if rt.session.Fingerprints == nil {
		rt.session.Fingerprints = map[string]string{}
		for _, f := range w.files {
			if !f.Directory {
				rt.session.Fingerprints[f.Path] = f.Fingerprint
			}
		}
	}
	w.rebuildAINotes()
	w.regroup()
	for _, f := range w.files {
		if f.diffState != nil {
			w.populateAnnotations(f, f.diffState)
			f.diffState.Refresh()
		}
	}
	w.bumpAITick()
	tt.Frame()

	// 差异页与报告按同一顺序阅读，关键问题排在前面。
	for _, want := range []struct {
		dir, position int
		path          string
	}{{1, 1, "src/new.go"}, {1, 2, "main.go"}, {-1, 1, "src/new.go"}} {
		w.nextNote(want.dir)
		tt.Frame()
		if rt.session.SelectedFinding != want.position || w.files[w.currentFile.Peek()].Path != want.path {
			t.Fatalf("unexpected finding %d in %s", rt.session.SelectedFinding, w.files[w.currentFile.Peek()].Path)
		}
	}

	// 文件变化后保留报告，但不再把旧批注定位到新代码。
	rt.session.Fingerprints["main.go"] = "stale-fp"
	delete(rt.session.Fingerprints, "src/new.go")
	w.refreshRecordAnnotations()
	tt.Frame()
	if !w.fileChangedSinceReview("main.go") || !w.fileChangedSinceReview("src/new.go") {
		t.Fatal("stale file was not detected")
	}
	if len(w.notes) != 0 {
		t.Fatalf("stale notes remained navigable: %d", len(w.notes))
	}
	w.openHistoryRecord(rt, aiModeReview)
	tt.Frame()
	if !tt.HasText("Two notes summary") {
		t.Fatal("stale report is no longer readable")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads in pinned Diff AI bar / minimap: %v", u)
	}
}

func TestAIReviewConsistencyViewedAndFixUI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)

	st := w.settingsSig.Peek()
	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)

	rt := w.createAISession(w.source)
	rt.session.HeadHash = w.repo.HeadHash()
	rt.session.Review = &agent.Analysis{
		Agent:          "codex",
		Model:          "gpt-5",
		OverallSummary: "Summary of review.",
		Groups: []agent.Group{
			{
				Key:       "g1",
				Label:     "Git 工作区",
				Summary:   "Git workflow changes.",
				Critical:  true,
				FilePaths: []string{"main.go"},
				FileNotes: []agent.FileNote{
					{Path: "main.go", Text: "Critical file-level issue", Critical: true},
				},
				LineNotes: []agent.LineNote{
					{Path: "main.go", Side: "additions", Line: 5, Text: "Critical line issue 1", Critical: true},
					{Path: "main.go", Side: "additions", Line: 6, Text: "Critical line issue 2", Critical: true},
				},
			},
			{
				Key:       "g2",
				Label:     "桌面界面",
				Summary:   "UI polish.",
				Critical:  true,
				FilePaths: []string{"src/new.go"},
				FileNotes: []agent.FileNote{
					{Path: "src/new.go", Text: "Optional file note", Critical: false},
				},
			},
		},
	}
	w.saveAISession(rt)

	// 1. CriticalFindings must equal 3 (excluding group Critical flags), whereas Critical() includes groups.
	if got := rt.session.Review.CriticalFindings(); got != 3 {
		t.Fatalf("CriticalFindings() = %d, want 3", got)
	}

	// 2. formatAnalysisForAI splits critical vs optional and matches all 4 UI findings; criticalOnly omits optional.
	fullPrompt := formatAnalysisForAI(rt.session.Review, rt.session.ScopeLabel, "", "zh-CN", false)
	for _, want := range []string{"必须修复 — 关键问题 (3)", "参考说明与建议 (1)", "Critical file-level issue", "Optional file note"} {
		if !strings.Contains(fullPrompt, want) {
			t.Fatalf("expected %q in fullPrompt:\n%s", want, fullPrompt)
		}
	}
	critPrompt := formatAnalysisForAI(rt.session.Review, rt.session.ScopeLabel, "", "zh-CN", true)
	if strings.Contains(critPrompt, "Optional file note") || strings.Contains(critPrompt, "## 参考说明与建议") {
		t.Fatalf("expected criticalOnly=true to omit optional notes:\n%s", critPrompt)
	}

	singlePrompt := formatSingleFindingPrompt(collectReviewFindings(rt.session.Review)[0], rt.session.ScopeLabel, "zh-CN")
	if !strings.Contains(singlePrompt, "先读取对应文件及上下文确认问题是否真实存在") {
		t.Fatalf("unexpected single finding prompt:\n%s", singlePrompt)
	}

	// 3. Render AI Review tab and verify all findings (including FileNotes), filter pills, AI Fix button, and group viewed controls.
	w.openHistoryRecord(rt, aiModeReview)
	w.regroup()
	w.bumpAITick()
	tt.Frame()

	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"3 个关键问题",
		"1 条建议",
		"全部 (4)",
		"关键问题 (3)",
		"参考说明 (1)",
		"Critical file-level issue",
		"Optional file note",
		"AI 修复关键问题 (3)",
	} {
		if !strings.Contains(texts, want) {
			t.Fatalf("expected %q in AI Review UI, got:\n%s", want, texts)
		}
	}

	if tt.HasText("快速跳转到问题…") || tt.HasText("回到总览") {
		t.Fatal("报告页仍包含差异导航")
	}
	w.nextNote(1)
	tt.Frame()
	if w.gitAnalysisPane.Peek() != 1 || rt.session.SelectedFinding != 0 {
		t.Fatal("报告页的批注快捷键意外切换了视图")
	}

	// 分组已阅属于差异视图，报告页只展示结论与问题。
	w.gitAnalysisPane.Set(0)
	tt.Frame()
	// 4. Batch group viewed toggles all files in group 0 to viewed and back.
	var g0Members []int
	for i, f := range w.files {
		if f.group == 0 {
			g0Members = append(g0Members, i)
		}
	}
	w.setGroupViewed(g0Members, true)
	tt.Frame()
	textsViewed := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(textsViewed, "已阅 1/1") || !strings.Contains(textsViewed, "取消本组已阅") {
		t.Fatalf("expected group viewed state updated to 1/1, got:\n%s", textsViewed)
	}
	w.setGroupViewed(g0Members, false)
	tt.Frame()

	w.showGitRecord(rt, aiModeReview)
	// 5. Populating fixResult renders the AI Fix completion card cleanly.
	rt.fixResult = &agent.FixResult{
		Summary:      "已核实并修复 3 个关键问题。",
		ChangedFiles: []string{"main.go"},
		Verification: "go test ./... passed",
	}
	w.bumpAITick()
	tt.Frame()
	fixTexts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"AI 修复完成", "查看变更 Diff", "已核实并修复 3 个关键问题。", "go test ./... passed"} {
		if !strings.Contains(fixTexts, want) {
			t.Fatalf("expected %q in AI Fix result card, got:\n%s", want, fixTexts)
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads in TestAIReviewConsistencyViewedAndFixUI: %v", u)
	}
}

func TestBranchTreeCompressionAndRemoteHosts(t *testing.T) {
	remotes := []git.BranchInfo{
		{Name: "upstream/main", Remote: true, Hash: "aaaa111"},
		{Name: "origin/dependabot/maven/guava", Remote: true, Hash: "bbbb222"},
		{Name: "origin/dependabot/maven/json", Remote: true, Hash: "cccc333"},
		{Name: "origin/master", Remote: true, Hash: "dddd444"},
	}
	remoteTree := buildBranchTree(remotes, "remote")
	if len(remoteTree.dirs) != 2 {
		t.Fatalf("expected 2 remote hosts, got %+v", remoteTree.dirs)
	}
	origin := remoteTree.dirs[0]
	upstream := remoteTree.dirs[1]
	if origin.name != "origin" || !origin.isRemoteHost {
		t.Fatalf("expected origin to be marked isRemoteHost, got %+v", origin)
	}
	if upstream.name != "upstream" || !upstream.isRemoteHost {
		t.Fatalf("expected upstream to be marked isRemoteHost, got %+v", upstream)
	}
	if len(origin.branches) != 1 || origin.branches[0].display != "master" {
		t.Fatalf("expected direct leaf 'master' under origin, got %+v", origin.branches)
	}
	if len(origin.dirs) != 1 || origin.dirs[0].name != "dependabot/maven" || origin.dirs[0].count != 2 || origin.dirs[0].isRemoteHost {
		t.Fatalf("expected compressed folder 'dependabot/maven' (count=2, isRemoteHost=false), got %+v", origin.dirs)
	}

	locals := []git.BranchInfo{
		{Name: "alpha/dev", Hash: "1111111"},
		{Name: "zebra/sub/cur", Hash: "2222222", Current: true},
		{Name: "feat/auth/oauth/google", Hash: "3333333"},
	}
	localTree := buildBranchTree(locals, "local")
	if len(localTree.dirs) != 3 {
		t.Fatalf("expected 3 top-level local dirs, got %+v", localTree.dirs)
	}
	if localTree.dirs[0].name != "zebra/sub" || !localTree.dirs[0].hasCurrent {
		t.Fatalf("expected folder containing current branch sorted first and compressed to 'zebra/sub', got %+v", localTree.dirs[0])
	}
	if localTree.dirs[2].name != "feat/auth/oauth" || localTree.dirs[2].hasCurrent {
		t.Fatalf("expected single-child chain compressed to 'feat/auth/oauth', got %+v", localTree.dirs[2])
	}

	tip := formatBranchTooltip(git.BranchInfo{
		Name:     "master-springboot3",
		Upstream: "origin/master-springboot3",
		Ahead:    2,
		Behind:   1,
		Hash:     "f59bf864a",
		Subject:  "feat(codec): add redis support",
	})
	for _, want := range []string{"master-springboot3 → origin/master-springboot3", "(↑2 ↓1)", "f59bf864a · feat(codec): add redis support"} {
		if !strings.Contains(tip, want) {
			t.Fatalf("expected branch tooltip to contain %q, got %q", want, tip)
		}
	}

	tagTip := formatTagTooltip(git.TagInfo{
		Name:    "v1.2.0",
		Hash:    "abc1234",
		Subject: "Release v1.2.0",
	})
	if tagTip != "v1.2.0\nabc1234 · Release v1.2.0" {
		t.Fatalf("unexpected tag tooltip: %q", tagTip)
	}
}

func TestGitRefsTreeLocalRemoteDistinction(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	w.switchToGit()

	st := w.settingsSig.Peek()
	st.Language = "en"
	w.settings = st
	w.settingsSig.Set(st)

	w.branchSig.Set("master-springboot3")
	w.gitBranchesSig.Set([]git.BranchInfo{
		{Name: "upgrade/spring-boot-4", Hash: "4d7bdef6b"},
		{Name: "master-springboot3", Hash: "f59bf864a", Current: true, Upstream: "origin/master-springboot3", Ahead: 2, Behind: 1},
		{Name: "master", Hash: "7b7277dc7", Ahead: 155},
		{Name: "origin/master", Remote: true, Hash: "7b7277dc7"},
		{Name: "origin/dependabot/maven/com.google.guava", Remote: true, Hash: "4d9614c75"},
		{Name: "origin/dependabot/maven/org.json-json", Remote: true, Hash: "b2cf253a3"},
		{Name: "upstream/main", Remote: true, Hash: "9999aaaa"},
	})
	w.gitTagsSig.Set([]git.TagInfo{
		{Name: "v2.0.0", Hash: "ee112233", Subject: "Release 2.0"},
	})
	w.gitStashesSig.Set([]git.StashEntry{
		{Ref: "stash@{0}", Branch: "master-springboot3", Message: "wip: polish"},
	})
	tt.Frame()

	enTexts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"All", "HEAD", "LOCAL", "REMOTE", "TAGS", "STASHES",
		"master-springboot3", "current", "↑2", "↓1", "↑155",
		"origin", "upstream", "dependabot/maven", "com.google.guava",
		"v2.0.0", "stash@{0}",
	} {
		if !strings.Contains(enTexts, want) {
			t.Fatalf("expected %q in redesigned English refs sidebar, got:\n%s", want, enTexts)
		}
	}
	for _, unwantedHash := range []string{"4d7bdef6b", "f59bf864a", "4d9614c75", "ee112233"} {
		if strings.Contains(enTexts, unwantedHash) {
			t.Fatalf("expected inline commit hash %q to stay hidden in tooltip, got:\n%s", unwantedHash, enTexts)
		}
	}

	// Switch to Chinese and verify localization + section headers.
	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)
	tt.Frame()

	zhTexts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"全部提交", "HEAD", "本地分支", "远程分支", "标签", "贮藏", "当前", "dependabot/maven"} {
		if !strings.Contains(zhTexts, want) {
			t.Fatalf("expected %q in redesigned Chinese refs sidebar, got:\n%s", want, zhTexts)
		}
	}

	// Filter to a non-matching query and verify empty-state + clear button.
	w.gitBranchFilter.Set("no-such-branch-xyz")
	tt.Frame()
	if !tt.HasText(w.tPeek("sidebar.no_matches")) || !tt.HasText(w.tPeek("sidebar.clear_filters")) {
		t.Fatalf("expected filter empty state in refs sidebar, got: %q", tt.Texts())
	}
	w.gitBranchFilter.Set("")
	tt.Frame()

	// Select a remote branch and verify filter chip renders in middle pane.
	w.setGitLogFilter("origin/dependabot/maven/com.google.guava")
	tt.Frame()
	if !tt.HasText("origin/dependabot/maven/com.google.guava") {
		t.Fatalf("expected selected remote branch filter chip in middle pane")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads in TestGitRefsTreeLocalRemoteDistinction: %v", u)
	}
}

func TestResolveBranchCheckoutPrecision(t *testing.T) {
	dir := testRepo(t)
	w, _ := newTestWindow(t, dir)

	branches := []git.BranchInfo{
		{Name: "master-springboot3", Current: true, Upstream: "origin/master-springboot3"},
		{Name: "2.12", Upstream: "origin/2.12"},
		{Name: "main", Upstream: "origin/main"},
		{Name: "origin/master-springboot3", Remote: true},
		{Name: "origin/2.12", Remote: true},
		{Name: "origin/2.10", Remote: true},
		{Name: "origin/main", Remote: true},
		{Name: "upstream/main", Remote: true},
	}

	// 1. Local current branch -> no checkout action
	if got := resolveBranchCheckout(branches[0], branches); got.kind != checkoutNone {
		t.Fatalf("expected checkoutNone for current local branch, got %+v", got)
	}

	// 2. Local non-current branch -> checkoutLocal
	pLocal := resolveBranchCheckout(branches[1], branches)
	if pLocal.kind != checkoutLocal || pLocal.localName != "2.12" {
		t.Fatalf("expected checkoutLocal for 2.12, got %+v", pLocal)
	}

	// 3. Remote branch without local counterpart -> checkoutTrackCreate ("2.10")
	pCreate := resolveBranchCheckout(branches[5], branches)
	if pCreate.kind != checkoutTrackCreate || pCreate.localName != "2.10" {
		t.Fatalf("expected checkoutTrackCreate('2.10'), got %+v", pCreate)
	}

	// 4. Remote branch tracked by non-current local branch -> checkoutTrackSwitch ("2.12")
	pSwitch := resolveBranchCheckout(branches[4], branches)
	if pSwitch.kind != checkoutTrackSwitch || pSwitch.localName != "2.12" {
		t.Fatalf("expected checkoutTrackSwitch('2.12'), got %+v", pSwitch)
	}

	// 5. Remote branch tracked by current local branch -> checkoutNone
	if got := resolveBranchCheckout(branches[3], branches); got.kind != checkoutNone {
		t.Fatalf("expected checkoutNone when tracking local branch is already current, got %+v", got)
	}

	// 6. Second remote sharing short name -> disambiguates as upstream-main
	pAltCreate := resolveBranchCheckout(branches[7], branches)
	if pAltCreate.kind != checkoutTrackCreate || pAltCreate.localName != "upstream-main" {
		t.Fatalf("expected checkoutTrackCreate('upstream-main'), got %+v", pAltCreate)
	}
	withAlt := append(slices.Clone(branches), git.BranchInfo{Name: "upstream-main", Upstream: "upstream/main"})
	pAltSwitch := resolveBranchCheckout(branches[7], withAlt)
	if pAltSwitch.kind != checkoutTrackSwitch || pAltSwitch.localName != "upstream-main" {
		t.Fatalf("expected checkoutTrackSwitch('upstream-main'), got %+v", pAltSwitch)
	}

	// Verify English and Chinese labels
	st := w.settingsSig.Peek()
	st.Language = "en"
	w.settings = st
	w.settingsSig.Set(st)
	if got := w.checkoutActionLabel(pLocal, true); got != "Checkout" {
		t.Fatalf("en local label = %q", got)
	}
	if got := w.checkoutActionLabel(pCreate, true); got != "Checkout as '2.10'" {
		t.Fatalf("en remote create label = %q", got)
	}
	if got := w.checkoutActionLabel(pSwitch, true); got != "Switch to local '2.12'" {
		t.Fatalf("en remote switch label = %q", got)
	}

	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)
	if got := w.checkoutActionLabel(pLocal, true); got != "切换" {
		t.Fatalf("zh local label = %q", got)
	}
	if got := w.checkoutActionLabel(pCreate, true); got != "检出为本地分支 2.10" {
		t.Fatalf("zh remote create label = %q", got)
	}
	if got := w.checkoutActionLabel(pSwitch, true); got != "切换到本地 2.12" {
		t.Fatalf("zh remote switch label = %q", got)
	}
}
