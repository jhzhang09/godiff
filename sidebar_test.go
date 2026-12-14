package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestFileTreeSelectAndDirectoryToggle(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	if !tt.HasText("main.go") || !tt.HasText("docs") {
		t.Fatalf("missing expected tree entries: %q", tt.Texts())
	}
	if err := tt.Click("docs"); err != nil {
		t.Fatal(err)
	}
	if !w.closedDirs["d:docs"] {
		t.Fatal("click did not close directory docs")
	}
	if err := tt.Click("docs"); err != nil {
		t.Fatal(err)
	}
	if w.closedDirs["d:docs"] {
		t.Fatal("second click did not reopen directory docs")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}

// openCommitCardWindow opens the first commit in the Git workspace
// and expands its changed-files card.
func openCommitCardWindow(t *testing.T) (*window, *ui.Tester) {
	t.Helper()
	w, tt := newTestWindow(t, testRepo(t))
	w.loadHistory()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(w.historySig.Get()) == 0 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	commits := w.historySig.Peek()
	if len(commits) == 0 {
		t.Fatal("expected at least 1 commit")
	}
	w.switchToGit()
	w.setSource(source{kind: sourceCommit, ref: commits[0].Hash})
	for time.Now().Before(deadline) {
		tt.Frame()
		if !w.loadingSig.Peek() && len(w.filesSig.Peek()) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	w.gitChangedFilesOpen.Set(true)
	tt.Frame()
	return w, tt
}

func TestChangedFilesCardTreeView(t *testing.T) {
	w, tt := openCommitCardWindow(t)
	if !tt.HasText("docs/") {
		t.Fatalf("flat list should prefix files with their directory: %q", tt.Texts())
	}

	countText := func(s string) int {
		n := 0
		for _, tx := range tt.Texts() {
			if tx == s {
				n++
			}
		}
		return n
	}
	if err := tt.Click(w.tPeek("diff.files_tree")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// long.txt appears in the card row (flat or tree) and in its file
	// card header below; the exact "docs" directory row only exists in
	// tree mode.
	if !w.gitChangedFilesTree.Peek() || !tt.HasText("docs") || countText("long.txt") != 2 {
		t.Fatalf("tree view should group long.txt under the docs directory: %q", tt.Texts())
	}
	if err := tt.Click("docs"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !w.closedDirs["d:docs"] {
		t.Fatal("click did not close directory docs in the card tree")
	}
	if countText("long.txt") != 1 {
		t.Fatalf("collapsed directory should hide its card row, leaving only the file card: %q", tt.Texts())
	}

	if err := tt.Click(w.tPeek("diff.files_flat")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.gitChangedFilesTree.Peek() || !tt.HasText("docs/") || countText("long.txt") != 2 {
		t.Fatalf("flat list should ignore directory collapse state: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}

func TestChangedFilesCardCollapseToggle(t *testing.T) {
	w, tt := openCommitCardWindow(t)
	allCollapsed := func() bool {
		for _, f := range w.files {
			if !f.collapsed.Peek() {
				return false
			}
		}
		return len(w.files) > 0
	}
	if allCollapsed() {
		t.Fatal("files should start expanded")
	}
	if err := tt.Click(w.tPeek("diff.collapse_all")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !allCollapsed() {
		t.Fatal("toggle should collapse every file")
	}
	// The same button flips its tooltip and action back to expand.
	if err := tt.Click(w.tPeek("diff.expand_all")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if allCollapsed() {
		t.Fatal("toggle should expand every file again")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}

func TestHistoryTabSelectsCommit(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	w.tab.Set(1)
	tt.Frame()
	if err := tt.Click("First commit"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); w.loading && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		tt.Frame()
	}
	tt.Frame()
	if w.source.kind != sourceCommit || w.commit == nil || w.commit.Subject != "First commit" {
		t.Fatalf("click did not select commit: %+v", w.source)
	}
	_ = ui.Point{}
}

func TestArchiveFileIconRendersWithoutPanic(t *testing.T) {
	dir := testRepo(t)
	jarPath := filepath.Join(dir, "libs", "demo.jar")
	if err := os.MkdirAll(filepath.Dir(jarPath), 0o755); err != nil {
		t.Fatal(err)
	}
	// Minimal binary payload so git classifies demo.jar as binary.
	if err := os.WriteFile(jarPath, []byte("PK\x03\x04\x00\x00demo"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "libs/demo.jar")
	gitIn(t, dir, "commit", "-q", "-m", "Add archive")

	w, tt := newTestWindow(t, dir)
	w.loadHistory()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(w.historySig.Get()) == 0 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	commits := w.historySig.Peek()
	if len(commits) == 0 {
		t.Fatal("expected at least 1 commit")
	}
	w.switchToGit()
	w.setSource(source{kind: sourceCommit, ref: commits[0].Hash})
	for time.Now().Before(deadline) {
		tt.Frame()
		if !w.loadingSig.Peek() && len(w.filesSig.Peek()) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	if !tt.HasText("demo.jar") {
		t.Fatalf("expected demo.jar in rendered UI, got: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}

func TestFileTreeReactiveRowState(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	st := w.settingsSig.Peek()
	st.Language = "en"
	st.SplitStagedUnstaged = true
	w.settings = st
	w.settingsSig.Set(st)
	tt.Frame()

	countText := func(s string) int {
		n := 0
		for _, tx := range tt.Texts() {
			if tx == s {
				n++
			}
		}
		return n
	}

	// 1. Directory collapse/expand updates live state without untracked reads.
	if countText("long.txt") != 2 {
		t.Fatalf("expected long.txt in both sidebar and diff card when expanded, got: %q", tt.Texts())
	}
	if err := tt.Click("docs"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !w.closedDirs["d:unstaged/docs"] || countText("long.txt") != 1 {
		t.Fatalf("expected docs dir collapsed and long.txt hidden from sidebar, got: %q", tt.Texts())
	}
	if err := tt.Click("docs"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.closedDirs["d:unstaged/docs"] || countText("long.txt") != 2 {
		t.Fatalf("expected docs dir reopened and long.txt visible again, got: %q", tt.Texts())
	}

	// 2. Marking a file viewed updates the reused ui.List row immediately.
	if len(w.files) == 0 {
		t.Fatal("expected working tree files")
	}
	target := w.files[0]
	w.setViewed(target, true)
	tt.Frame()
	if !tt.HasText("✓") {
		t.Fatalf("expected viewed checkmark ✓ in reused file row, got: %q", tt.Texts())
	}
	w.setViewed(target, false)
	tt.Frame()
	if tt.HasText("✓") {
		t.Fatalf("expected viewed checkmark ✓ removed after unmarking, got: %q", tt.Texts())
	}

	// 3. Language switch updates reused section header row ("Unstaged (...)" -> "未暂存 (...)").
	if !tt.HasText("Unstaged (") {
		t.Fatalf("expected English Unstaged section header, got: %q", tt.Texts())
	}
	st.Language = "zh-CN"
	w.settings = st
	w.settingsSig.Set(st)
	tt.Frame()
	if !tt.HasText("未暂存 (") {
		t.Fatalf("expected Chinese 未暂存 section header in reused row, got: %q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}
