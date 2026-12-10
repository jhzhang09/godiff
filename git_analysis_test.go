package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"image/png"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/godiff/internal/agent"
)

func TestGitAnalysisTabsOpenWithoutRunningAndRestoreVersion(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	w.tab.Set(1)
	tt.Frame()
	if err := tt.Click("First commit"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(3 * time.Second); w.loading && time.Now().Before(end); {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	tt.Frame()
	if err := tt.Click("AI Review"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.tab.Peek() != 1 || w.gitAnalysisPane.Peek() != 1 || w.runningAIJobCount() != 0 {
		t.Fatal("opening review must stay in Git without launching an agent")
	}
	src := w.source
	older := w.createAISession(src)
	older.session.Review = &agent.Analysis{OverallSummary: "old result"}
	later := w.createAISession(src)
	later.session.Review = &agent.Analysis{OverallSummary: "latest result"}
	w.openHistoryRecord(older, aiModeReview)
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), " "), "old result") {
		t.Fatal(tt.Texts())
	}
	if w.listAISessions()[0] != later {
		t.Fatal("reading changed version order")
	}
	if err := tt.Click("Diff"); err != nil {
		t.Fatal(err)
	}
	if w.activeReviewForSource(src) != older {
		t.Fatal("diff lost the chosen review")
	}
}

func TestDeleteOnlyOneArtifactOfCombinedRecord(t *testing.T) {
	w, _ := newTestWindow(t, testRepo(t))
	rt := w.createAISession(w.source)
	rt.session.Review = &agent.Analysis{}
	rt.session.Walkthrough = &agent.Walkthrough{Steps: []agent.WalkthroughStep{{Title: "one"}}}
	w.saveAISession(rt)
	w.deleteModeRecord(rt, aiModeWalkthrough)
	if rt.session.Walkthrough != nil || rt.session.Review == nil || w.aiSessions[rt.session.ID] != rt {
		t.Fatal("deleting walkthrough changed the review")
	}
}

func waitAnalysisUI(t *testing.T, tt *ui.Tester, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() && time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()
	if !done() {
		t.Fatal("analysis UI did not settle")
	}
}

func seedAnalysisReview(w *window, src source, text string) *aiSessionRuntime {
	rt := w.createAISession(src)
	rt.session.GeneratedAt = time.Now()
	rt.session.Review = &agent.Analysis{OverallSummary: text, Groups: []agent.Group{{Label: "Core", LineNotes: []agent.LineNote{{Path: "main.go", Line: 5, Side: "additions", Text: text}}}}}
	rt.session.Fingerprints = map[string]string{}
	for _, f := range w.files {
		if !f.Directory {
			rt.session.Fingerprints[f.Path] = f.Fingerprint
		}
	}
	w.saveAISession(rt)
	return rt
}

func TestAnalysisRegenerationKeepsSelectedVersionAndIgnoresLateCancellation(t *testing.T) {
	for _, mode := range []int{aiModeReview, aiModeWalkthrough} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			w, tt := newTestWindow(t, testRepo(t))
			w.agentOverride = "codex"
			older := seedAnalysisReview(w, w.source, "selected result")
			if mode == aiModeWalkthrough {
				older.session.Review = nil
				older.session.Walkthrough = &agent.Walkthrough{Title: "Selected tour", Steps: []agent.WalkthroughStep{{ID: "one", Title: "One"}}}
				w.saveAISession(older)
			}
			w.showGitRecord(older, mode)
			tt.Frame()
			release := make(chan struct{})
			returned := make(chan struct{})
			prevReview, prevTour := runAgent, runWalkthroughAgent
			if mode == aiModeReview {
				runAgent = func(context.Context, agent.Agent, agent.Request, func(string)) (*agent.Analysis, error) {
					<-release
					defer close(returned)
					return &agent.Analysis{OverallSummary: "late result"}, nil
				}
			} else {
				runWalkthroughAgent = func(context.Context, agent.Agent, agent.Request, func(string)) (*agent.Walkthrough, error) {
					<-release
					defer close(returned)
					return &agent.Walkthrough{Title: "Late tour", Steps: []agent.WalkthroughStep{{ID: "one", Title: "One"}}}, nil
				}
			}
			t.Cleanup(func() { runAgent, runWalkthroughAgent = prevReview, prevTour })
			w.startRecord(older, mode)
			if w.activeAISession() != older || w.preferredRecord(w.source, mode) != older {
				t.Fatal("regeneration replaced the selected version")
			}
			running := w.runningForMode(w.source, mode)
			if running == nil || running == older {
				t.Fatal("regeneration did not create an independent run")
			}
			w.startRecord(older, mode)
			if w.activeAISession() != running {
				t.Fatal("repeated generation did not open existing task")
			}
			w.showGitRecord(older, mode)
			if len(w.recordsForSource(w.source, mode)) != 2 {
				t.Fatal("duplicate run was started")
			}
			if mode == aiModeReview {
				w.stopSessionReview(running)
			} else {
				w.stopSessionWalkthrough(running)
			}
			close(release)
			<-returned
			for i := 0; i < 5; i++ {
				tt.Frame()
				time.Sleep(5 * time.Millisecond)
			}
			if running.succeeded(mode) || running.session.Status[mode] != "cancelled" {
				t.Fatal("late completion overwrote cancellation")
			}
			if w.activeAISession() != older {
				t.Fatal("cancelled run changed selected version")
			}
			data, err := os.ReadFile(running.filePath)
			if err != nil {
				t.Fatal(err)
			}
			var saved AISession
			if err = json.Unmarshal(data, &saved); err != nil || saved.Status[mode] != "cancelled" {
				t.Fatalf("cancelled record was not persisted: %v", err)
			}
		})
	}
}

func TestAnalysisCompletionDoesNotNavigateAndRetryAddsRecord(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	w.agentOverride = "codex"
	old := seedAnalysisReview(w, w.source, "old report")
	w.showGitRecord(old, aiModeReview)
	prev := runAgent
	t.Cleanup(func() { runAgent = prev })
	release := make(chan struct{})
	runAgent = func(context.Context, agent.Agent, agent.Request, func(string)) (*agent.Analysis, error) {
		<-release
		return &agent.Analysis{OverallSummary: "new report"}, nil
	}
	w.runSessionReview(old)
	running := w.runningForMode(w.source, aiModeReview)
	if running == nil {
		t.Fatal("missing new run")
	}
	w.openSourceInWorkspace(source{kind: sourceCommit, ref: w.repo.HeadHash()})
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	other := w.source
	close(release)
	waitAnalysisUI(t, tt, func() bool { return !running.reviewJob.running })
	if w.source != other || w.gitAnalysisPane.Peek() != 0 {
		t.Fatal("background completion navigated away")
	}
	w.openHistoryRecord(old, aiModeReview)
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	if w.activeReviewForSource(w.source) != old || !tt.HasText("old report") {
		t.Fatal("old version was replaced")
	}
	if !tt.HasText("Open latest result") {
		t.Fatal("new result has no explicit entry")
	}
	runAgent = func(context.Context, agent.Agent, agent.Request, func(string)) (*agent.Analysis, error) {
		return nil, errors.New("test agent failed")
	}
	w.runSessionReview(old)
	failed := w.runningForMode(w.source, aiModeReview)
	waitAnalysisUI(t, tt, func() bool { return !failed.reviewJob.running })
	if failed.session.Status[0] != "failed" || old.session.Review == nil {
		t.Fatal("failure lost previous result")
	}
	runAgent = func(context.Context, agent.Agent, agent.Request, func(string)) (*agent.Analysis, error) {
		return &agent.Analysis{OverallSummary: "No problems"}, nil
	}
	w.openHistoryRecord(failed, aiModeReview)
	w.runSessionReview(failed)
	retry := w.runningForMode(w.source, aiModeReview)
	if retry == failed {
		t.Fatal("retry overwrote failed run")
	}
	waitAnalysisUI(t, tt, func() bool { return !retry.reviewJob.running })
	if retry.session.Review == nil || w.recordStatus(retry, 0) != "No findings" {
		t.Fatal("zero-finding success was not preserved")
	}
}

func TestAnalysisModeSelectionAndTourProgressSurviveReload(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	old := seedAnalysisReview(w, w.source, "old")
	newer := seedAnalysisReview(w, w.source, "new")
	tour := w.createAISession(w.source)
	tour.session.Walkthrough = &agent.Walkthrough{Title: "Reading tour", Steps: []agent.WalkthroughStep{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}}}
	w.saveAISession(tour)
	w.showGitRecord(old, 0)
	w.showGitRecord(tour, 1)
	w.stepWalkthrough(1)
	tt.Frame()
	if w.activeReviewForSource(w.source) != old {
		t.Fatal("tour selection changed review version")
	}
	rtTime := old.session.GeneratedAt
	w.showGitRecord(old, 0)
	if old.session.GeneratedAt != rtTime {
		t.Fatal("reading changed generation time")
	}
	w2, _ := newTestWindow(t, dir)
	if got := w2.preferredRecord(w2.source, 0); got == nil || got.session.ID != old.session.ID {
		t.Fatal("review selection did not survive restart")
	}
	got := w2.preferredRecord(w2.source, 1)
	if got == nil || got.session.ActiveStep != 1 {
		t.Fatal("tour progress did not survive restart")
	}
	w.deleteModeRecord(old, 0)
	if w.activeReviewForSource(w.source) != newer {
		t.Fatal("deleting current result did not select remaining success")
	}
	w.deleteModeRecord(newer, 0)
	tt.Frame()
	if w.gitAnalysisPane.Peek() != 1 || w.activeReviewForSource(w.source) != nil {
		t.Fatal("deleting last review did not keep review empty state")
	}
	if w.aiSessions[tour.session.ID] == nil {
		t.Fatal("deleting reviews removed tour")
	}
}

func TestAnalysisUnavailableSnapshotAndInterruptedRunRemainReadable(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	missing := source{kind: sourceCommit, ref: strings.Repeat("f", 40)}
	rt := seedAnalysisReview(w, missing, "saved inaccessible report")
	w.openHistoryRecord(rt, 0)
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	if w.loadErrSig.Peek() == nil || !tt.HasText("saved inaccessible report") {
		t.Fatal("unavailable commit hid the saved report")
	}
	if w.recordFiles(rt)["main.go"] != nil {
		t.Fatal("unavailable snapshot allowed navigation")
	}
	interrupted := w.createAISession(missing)
	interrupted.session.Status[1] = "running"
	interrupted.session.StartedAt[1] = time.Now()
	w.saveAISession(interrupted)
	w2, _ := newTestWindow(t, dir)
	w2.ensureAISessionsLoaded()
	restored := w2.aiSessions[interrupted.session.ID]
	if restored == nil || restored.session.Status[1] != "interrupted" || restored.tourJob.err == "" || restored.anyRunning() {
		t.Fatal("interrupted task was not recovered")
	}
}

func TestAnalysisHistoryGroupsAndRestoresCombination(t *testing.T) {
	dir := testRepo(t)
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "Second commit")
	w, tt := newTestWindow(t, dir)
	hashes := []string{w.historySig.Peek()[0].Hash, w.historySig.Peek()[1].Hash}
	original := source{kind: sourceCommit, ref: hashes[0]}
	w.openSourceInWorkspace(original)
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	set := normalizeSource(source{kind: sourceCommits, ref: hashes[1] + "," + hashes[0]})
	rt := seedAnalysisReview(w, set, "combination report")
	w.switchToAI()
	tt.Frame()
	if !tt.HasText("combination report") || w.source != original {
		t.Fatal("history did not list grouped result without navigating")
	}
	if err := tt.Click(w.recordLabel(rt, 0)); err != nil {
		t.Fatal(err)
	}
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	if w.source != set || len(w.gitCheckedCommits) != 2 || w.gitAnalysisPane.Peek() != 1 {
		t.Fatal("history did not restore combination and version")
	}
	w.switchToAI()
	w.returnFromHistory()
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	if w.source != original || len(w.gitCheckedCommits) != 0 {
		t.Fatal("history return lost browsing state")
	}
}

func TestAnalysisScopeChangeCancelKeepsSelectionAndDiscardRunsOnce(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	before := w.source
	for _, f := range w.files {
		if f.Path == "main.go" {
			f.dirty.Set(true)
		}
	}
	hash := w.repo.HeadHash()
	w.toggleCheckedCommit(hash)
	if !w.unsavedDialog.Peek() || w.source != before || len(w.gitCheckedCommits) != 0 {
		t.Fatal("pending selection changed scope before confirmation")
	}
	tt.Frame()
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.source != before || len(w.gitCheckedCommits) != 0 {
		t.Fatal("cancel changed scope")
	}
	w.toggleCheckedCommit(hash)
	tt.Frame()
	if err := tt.Click("Discard"); err != nil {
		t.Fatal(err)
	}
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	if w.unsavedDialog.Peek() || w.source.ref != hash || len(w.gitCheckedCommits) != 1 {
		t.Fatal("discard did not complete scope change once")
	}
}

func TestAnalysisClearHistoryKeepsRunningTasks(t *testing.T) {
	w, _ := newTestWindow(t, testRepo(t))
	old := seedAnalysisReview(w, w.source, "finished")
	busy := w.createAISession(w.source)
	busy.reviewJob.running = true
	busy.session.Status[0] = "running"
	ids, _ := w.clearableAISessions()
	w.clearAISessions(ids)
	if w.aiSessions[old.session.ID] != nil || w.aiSessions[busy.session.ID] != busy || !busy.reviewJob.running {
		t.Fatal("clear history changed running tasks")
	}
}

func TestRenderAnalysisDesign(t *testing.T) {
	out := os.Getenv("GODIFF_ANALYSIS_PREVIEW_DIR")
	if out == "" {
		t.Skip("set GODIFF_ANALYSIS_PREVIEW_DIR to render analysis screens")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := testRepo(t)
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "完善分析范围与历史管理")
	w, tt := newTestWindow(t, dir)
	st := w.settingsSnapshot()
	st.Language = "zh-CN"
	w.settingsSig.Set(st)
	hash := w.historySig.Peek()[0].Hash
	other := w.historySig.Peek()[1].Hash
	w.openSourceInWorkspace(source{kind: sourceCommit, ref: hash})
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	older := seedAnalysisReview(w, w.source, "审查发现一处边界：切换范围时需要保持报告、批注和代码位置一致。")
	g := &older.session.Review.Groups[0]
	g.FilePaths = []string{"main.go", "src/new.go", "old.txt"}
	g.Label = "问候逻辑"
	g.LineNotes[0].Text = "核对问候语发生变更时，调用方收到的文本是否符合预期。"
	g.LineNotes[0].Critical = true
	g.FileNotes = []agent.FileNote{{Path: "src/new.go", Text: "这个文件新增了公开函数，可在差异中查看完整实现。"}, {Path: "old.txt", Text: "核对旧文件的删除是否影响已有调用。"}}
	w.saveAISession(older)
	newer := seedAnalysisReview(w, w.source, "本次审查未发现问题。")
	newer.session.Review = &agent.Analysis{OverallSummary: "本次审查未发现问题。"}
	w.saveAISession(newer)
	w.showGitRecord(older, 0)
	save := func(name string) {
		t.Helper()
		tt.Frame()
		f, err := os.Create(filepath.Join(out, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	save("single-review")
	if err := tt.Click(w.tPeek("ai.open_in_diff") + " · main.go:5"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	save("single-diff")
	w.openCommitsSource([]string{hash, other})
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	setReview := seedAnalysisReview(w, w.source, "组合审查：这份报告仅属于所选的两条提交。")
	tour := w.createAISession(w.source)
	tour.session.GeneratedAt = time.Now()
	tour.session.Walkthrough = &agent.Walkthrough{Title: "从范围选择到历史恢复", Overview: "按以下步骤阅读本次组合变更。", Steps: []agent.WalkthroughStep{
		{ID: "a", Section: "范围", Title: "确认当前分析范围", Narrative: "勾选集合决定右侧 Diff，审查与导览始终绑定同一个范围。", Files: []string{"main.go"}},
		{ID: "b", Section: "历史", Title: "恢复历史记录与阅读位置", Narrative: "每次生成保留独立记录。阅读不会改变生成时间；切换回来继续原来的步骤。", Files: []string{"src/new.go"}},
		{ID: "c", Section: "任务", Title: "理解后台任务的完成状态", Narrative: "后台生成完成后，当前页面和正在阅读的版本保持不变。"},
	}}
	tour.session.Fingerprints = maps.Clone(setReview.session.Fingerprints)
	tour.session.Reviewed = map[string]bool{"a": true}
	tour.session.ActiveStep = 1
	w.saveAISession(tour)
	w.showGitRecord(tour, 1)
	save("combination-tour")
	w.switchToAI()
	save("analysis-history")
	tt.Resize(760, 720)
	tt.Frame()
	save("history-narrow")
	w.openHistoryRecord(tour, 1)
	tt.Frame()
	save("tour-narrow")
	w.openHistoryRecord(older, 0)
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	save("review-narrow")
	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}

func TestAnalysisLegacyRecordsArePreservedAndDeletionDoesNotReimport(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := testRepo(t)
	w, _ := newTestWindow(t, dir)
	src := w.source
	current := seedAnalysisReview(w, src, "new-format report")
	path := filepath.Join(configDir(), "analyses", analysisKey(w.repo.Root, src)+".json")
	data, err := json.Marshal(savedAnalysis{RepoRoot: w.repo.Root, SourceKind: src.kind, SourceRef: src.ref, Analysis: &agent.Analysis{OverallSummary: "legacy report"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	restored, _ := newTestWindow(t, dir)
	records := restored.listAISessions()
	if len(records) != 2 {
		t.Fatalf("new-format scope hid legacy report: %d", len(records))
	}
	var legacy *aiSessionRuntime
	for _, rt := range records {
		if strings.HasPrefix(rt.session.ID, "legacy-") {
			legacy = rt
		}
	}
	if legacy == nil || !legacy.session.GeneratedAt.IsZero() {
		t.Fatal("legacy record lost or assigned an invented generation time")
	}
	restored.saveAISession(legacy)
	reopened, _ := newTestWindow(t, dir)
	reopened.ensureAISessionsLoaded()
	reopened.deleteModeRecord(reopened.aiSessions[legacy.session.ID], 0)
	final, _ := newTestWindow(t, dir)
	remaining := final.listAISessions()
	if len(remaining) != 1 || remaining[0].session.ID != current.session.ID {
		t.Fatal("deleted legacy record was reimported")
	}
}

func TestReviewFindingRoundTrip(t *testing.T) {
	dir := testRepo(t)
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "Change greeting")
	w, tt := newTestWindow(t, dir)
	tt.Resize(760, 560)
	w.openSourceInWorkspace(source{kind: sourceCommit, ref: w.historySig.Peek()[0].Hash})
	waitAnalysisUI(t, tt, func() bool { return !w.loadingSig.Peek() })
	rt := seedAnalysisReview(w, w.source, "Changes to the greeting")
	g := &rt.session.Review.Groups[0]
	g.LineNotes = []agent.LineNote{
		{Path: "main.go", Side: "deletions", Line: 6, Text: "Check the old greeting", Critical: true},
		{Path: "missing.go", Line: 5, Text: "Unlocatable note", Critical: true},
	}
	g.FileNotes = []agent.FileNote{{Path: "src/new.go", Text: "Read the whole new file", Critical: true}, {Path: "old.txt", Text: "Optional note"}}
	rt.session.Review.OverallSummary = strings.Repeat("A summary paragraph.\n\n", 25)
	w.showGitRecord(rt, aiModeReview)
	tt.Frame()
	w.aiReviewScroll.ScrollTo(0, w.aiReviewScroll.MaxY())
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(w.tfPeek("ai.filter_critical_count", 3))
	w.aiReviewScroll.ScrollTo(0, w.aiReviewScroll.MaxY())
	tt.Frame()
	y := w.aiReviewScroll.Y()
	if y <= 0 {
		t.Fatal("fixture must scroll")
	}
	w.filter.Set("unrelated")
	tt.Frame()
	click(w.tPeek("ai.open_in_diff") + " · main.go:6")
	tt.Frame()
	f := w.files[w.currentFile.Peek()]
	r, ok := f.diffState.SelectedLines()
	if w.gitAnalysisPane.Peek() != 0 || f.Path != "main.go" || !ok || r.Side != editor.DiffOld || r.Start != 5 || w.filter.Peek() != "" || w.pendingReveal.Peek() != nil {
		t.Fatalf("incorrect diff target %s %+v pending=%v", f.Path, r, w.pendingReveal.Peek() != nil)
	}
	lineY := f.diffEl.Bounds().Y + float32(f.diffState.LineTop(editor.DiffOld, 5))
	if view := w.reviewEl.Bounds(); lineY < view.Y || lineY >= view.Y+view.H {
		t.Fatalf("line outside diff viewport: %.1f in %+v", lineY, view)
	}
	click(w.tPeek("ai.next_note_short") + " (N)")
	if w.files[w.currentFile.Peek()].Path != "src/new.go" || rt.session.SelectedFinding != 3 {
		t.Fatal("next did not skip the unavailable finding")
	}
	tt.Key(ui.Shift, ui.KeyN)
	tt.Frame()
	if rt.session.SelectedFinding != 1 {
		t.Fatal("keyboard did not use the same order")
	}
	click(w.tPeek("ai.back_to_review"))
	if w.activeAISession() != rt || w.gitAnalysisPane.Peek() != 1 || rt.findingFilter != 1 || math.Abs(float64(w.aiReviewScroll.Y()-y)) > 1 {
		t.Fatalf("return position %.1f, want %.1f", w.aiReviewScroll.Y(), y)
	}
	tt.Key(0, ui.KeyN)
	tt.Frame()
	if w.gitAnalysisPane.Peek() != 1 {
		t.Fatal("report shortcut left the report")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestTourHighlightReturnsToStep(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	rt := seedAnalysisReview(w, w.source, "Review")
	rt.session.Walkthrough = &agent.Walkthrough{Steps: []agent.WalkthroughStep{
		{ID: "a", Title: "First"}, {ID: "b", Title: "Second", Files: []string{"main.go"}, Highlights: []agent.WalkthroughHighlight{{Path: "main.go", Side: "deletions", StartLine: 6}}},
	}}
	rt.session.ActiveStep = 1
	w.showGitRecord(rt, aiModeWalkthrough)
	tt.Frame()
	if err := tt.Click(w.tPeek("ai.open_in_diff") + " · main.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	f := w.files[w.currentFile.Peek()]
	r, ok := f.diffState.SelectedLines()
	if w.gitAnalysisPane.Peek() != 0 || !ok || r.Side != editor.DiffOld || r.Start != 5 {
		t.Fatalf("wrong highlight %+v", r)
	}
	if err := tt.Click(w.tPeek("ai.back_to_tour")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.gitAnalysisPane.Peek() != 2 || w.activeAISession() != rt || rt.session.ActiveStep != 1 || rt.session.Reviewed["b"] {
		t.Fatal("return changed the walkthrough step or marked it read")
	}
}

func TestCompactGitSwitchesBetweenBranchesAndCommits(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	w.tab.Set(1)
	tt.Resize(760, 620)
	tt.Frame()
	if !tt.HasText("First commit") {
		t.Fatal("窄窗口默认应显示提交列表")
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(w.tPeek("git.toggle_refs"))
	if !tt.HasText(w.tPeek("git.all_commits")) {
		t.Fatal("分支栏未显示")
	}
	click(w.tPeek("git.all_commits"))
	if !tt.HasText("First commit") {
		t.Fatal("选择范围后没有返回提交列表")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestSearchCanOpenDeletedSideFromHistory(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	w.switchToAI()
	w.globalSearchQuery.Set("return")
	w.globalSearchOpen.Set(true)
	tt.Frame()
	if err := tt.Click(`return "Hello, " + name`); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	file := w.files[w.currentFile.Peek()]
	r, ok := file.diffState.SelectedLines()
	if !w.reviewSurfaceVisible() || file.Path != "main.go" || !ok || r.Side != editor.DiffOld || r.Start != 5 {
		t.Fatalf("错误的搜索落点 %s %+v", file.Path, r)
	}
}

func TestClosingStaleWindowPreservesAnalysisHistory(t *testing.T) {
	dir := testRepo(t)
	owner, _ := newTestWindow(t, dir)
	removed := seedAnalysisReview(owner, owner.source, "removed")
	updated := seedAnalysisReview(owner, owner.source, strings.Repeat("Report paragraph.\n\n", 80))
	reader, tt := newTestWindow(t, dir)
	reader.showGitRecord(reader.aiSessions[updated.session.ID], aiModeReview)
	tt.Frame()
	reader.aiReviewScroll.ScrollTo(0, 100)
	tt.Frame()
	if reader.aiReviewScroll.Y() <= 0 {
		t.Fatal("报告必须可滚动")
	}
	updated.session.ReviewScrollY = 300
	owner.saveAISession(updated)
	before, err := os.ReadFile(updated.filePath)
	if err != nil {
		t.Fatal(err)
	}
	owner.deleteAISession(removed.session.ID)
	reader.cancelAllAIJobs()
	after, err := os.ReadFile(updated.filePath)
	if err != nil || string(after) != string(before) {
		t.Errorf("后关闭的窗口覆盖了已更新的记录: %v", err)
	}
	if _, err := os.Stat(removed.filePath); !os.IsNotExist(err) {
		t.Errorf("已删除的记录被重建: %v", err)
	}
}

func TestClearHistoryUsesConfirmedSet(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	old := seedAnalysisReview(w, w.source, "old")
	busy := w.createAISession(w.source)
	busy.tourJob.running = true
	busy.session.Status[1] = "running"
	w.saveAISession(busy)
	w.switchToAI()
	tt.Frame()
	tt.SetSystemMenus(true)
	if err := tt.Click(w.tPeek("ai.manage")); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(w.tPeek("ai.clear_all_history")); err != nil {
		t.Fatal(err)
	}
	if w.gitConfirmAction == nil || w.gitConfirmMsg.Peek() != w.tfPeek("ai.confirm_clear", w.repo.Root, 1) {
		t.Fatal("清理范围或确认数量错误")
	}
	busy.tourJob.running = false
	busy.session.Status[1] = "succeeded"
	w.saveAISession(busy)
	added := seedAnalysisReview(w, w.source, "new")
	w.gitConfirmAction()
	if w.aiSessions[old.session.ID] != nil || w.aiSessions[busy.session.ID] != busy || w.aiSessions[added.session.ID] != added {
		t.Fatal("确认后删除了范围外的记录")
	}
}

func TestSplitAnalysisFingerprintsAndLocations(t *testing.T) {
	dir := testRepo(t)
	gitIn(t, dir, "add", "main.go")
	writeFile(t, dir, "main.go", strings.ReplaceAll(mainGo, "Hello", "Good morning"))
	w, tt := newTestWindow(t, dir)
	st := w.settingsSnapshot()
	st.SplitStagedUnstaged = true
	w.settingsSig.Set(st)
	w.settings = st
	w.load()
	tt.Frame()
	rt := w.prepareRecord(w.createAISession(w.source), aiModeReview)
	rt.reviewJob.running = true
	if !w.recordMatchesInput(rt) || w.runningForMode(w.source, aiModeReview) != rt {
		t.Error("未识别相同的拆分输入")
	}
	if _, n := w.sessionStaleStatus(rt); n != 0 {
		t.Errorf("原始输入误报 %d 个变化文件", n)
	}
	if w.recordFiles(rt)["main.go"] != nil {
		t.Error("仅有路径的批注定位到了不确定的分区")
	}
	var matches []*fileState
	for _, f := range w.files {
		if f.Path == "main.go" {
			matches = append(matches, f)
		}
	}
	if len(matches) != 2 {
		t.Fatalf("期望两个分区，得到 %d", len(matches))
	}
	slices.Reverse(w.files)
	if !w.recordMatchesInput(rt) {
		t.Fatal("文件显示顺序影响了指纹")
	}
	for _, f := range matches {
		old := f.Fingerprint
		f.Fingerprint += "changed"
		if w.recordMatchesInput(rt) || w.runningForMode(w.source, aiModeReview) != nil {
			t.Error("未检测到分区变化")
		}
		if _, n := w.sessionStaleStatus(rt); n != 1 {
			t.Errorf("只变更一个路径，得到 %d", n)
		}
		f.Fingerprint = old
	}
}

func TestClosePersistsOwnScrollAndCancellation(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	report := seedAnalysisReview(w, w.source, strings.Repeat("Summary.\n\n", 80))
	running := w.createAISession(w.source)
	running.session.StartedAt[aiModeWalkthrough] = time.Now()
	running.session.Status[aiModeWalkthrough] = "running"
	ctx, cancel := context.WithCancel(context.Background())
	running.tourJob = aiJobState{running: true, cancel: cancel}
	w.saveAISession(running)
	w.showGitRecord(report, aiModeReview)
	tt.Frame()
	w.aiReviewScroll.ScrollTo(0, 100)
	tt.Frame()
	y := w.aiReviewScroll.Y()
	w.cancelAllAIJobs()
	read := func(path string) AISession {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved AISession
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	if y <= 0 || read(report.filePath).ReviewScrollY != y {
		t.Fatal("本窗口的阅读进度未保存")
	}
	task := read(running.filePath)
	if ctx.Err() != context.Canceled || task.Status[aiModeWalkthrough] != "cancelled" || task.TourError == "" {
		t.Fatal("任务未取消或取消状态未保存")
	}
}

// The review and walkthrough empty cards share one centered layout:
// switching modes must not move the card.
func TestAIEmptyCardsShareLayout(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	w.tab.Set(1)
	tt.Frame()
	if err := tt.Click("First commit"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(3 * time.Second); w.loading && time.Now().Before(end); {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	tt.Frame()
	titleY := func(name string) float32 {
		t.Helper()
		var best float32
		found := false
		for _, info := range tt.AccessAll() {
			if info.Name == name && info.Bounds.H > 0 {
				if y := info.Bounds.Y + info.Bounds.H/2; !found || y > best {
					best, found = y, true
				}
			}
		}
		if !found {
			t.Fatalf("no bounds for %q: %q", name, tt.Texts())
		}
		return best
	}

	if err := tt.Click(w.tPeek("ai.mode_review")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.gitAnalysisPane.Peek() != 1 {
		t.Fatalf("pane = %d, want review", w.gitAnalysisPane.Peek())
	}
	reviewY := titleY(w.tPeek("ai.review_title"))

	if err := tt.Click(w.tPeek("ai.mode_walkthrough")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.gitAnalysisPane.Peek() != 2 {
		t.Fatalf("pane = %d, want walkthrough", w.gitAnalysisPane.Peek())
	}
	walkY := titleY(w.tPeek("wt.empty_title"))
	if diff := reviewY - walkY; diff > 24 || diff < -24 {
		t.Fatalf("empty card titles misaligned: review=%v walkthrough=%v", reviewY, walkY)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}
