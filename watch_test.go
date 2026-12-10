package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/mygo/ui"
)

func testFileState(path, fingerprint string, collapsed, dirty bool) *fileState {
	return &fileState{
		File: &diff.File{
			Path:        path,
			Fingerprint: fingerprint,
		},
		collapsed: ui.NewSignal(collapsed),
		previewMD: ui.NewSignal(false),
		dirty:     ui.NewMemo(func() bool { return dirty }),
	}
}

func TestWatchInterval(t *testing.T) {
	cases := []struct {
		focused, banner bool
		want            time.Duration
	}{
		{true, false, 2 * time.Second},
		{true, true, 10 * time.Second},
		{false, false, 30 * time.Second},
		{false, true, 30 * time.Second},
	}
	for _, c := range cases {
		if got := watchInterval(c.focused, c.banner); got != c.want {
			t.Errorf("watchInterval(%v, %v) = %v, want %v", c.focused, c.banner, got, c.want)
		}
	}
}

func TestJoinChangedNames(t *testing.T) {
	if got := joinChangedNames(nil); got != "" {
		t.Errorf("empty = %q, want \"\"", got)
	}
	if got := joinChangedNames([]string{"a.go", "b.go"}); got != "a.go、b.go" {
		t.Errorf("two = %q", got)
	}
	if got := joinChangedNames([]string{"a.go", "b.go", "c.go", "d.go"}); got != "a.go、b.go、c.go" {
		t.Errorf("four truncated = %q", got)
	}
}

func TestMergeFileStates(t *testing.T) {
	unchanged := testFileState("same.go", "fp1", true, false)
	changed := testFileState("chg.go", "fp-old", true, false)
	dirtyOld := testFileState("dirty.go", "fp-old", false, true)
	w := &window{files: []*fileState{unchanged, changed, dirtyOld}}

	freshSame := testFileState("same.go", "fp1", false, false)
	freshChg := testFileState("chg.go", "fp-new", false, false)
	freshDirty := testFileState("dirty.go", "fp-new", true, false)
	freshNew := testFileState("new.go", "fp-new", false, false)

	out, reused, stale := w.mergeFileStates([]*fileState{freshSame, freshChg, freshDirty, freshNew})

	if out[0] != unchanged || !reused[unchanged] {
		t.Error("unchanged file not reused")
	}
	if out[1] != freshChg || !freshChg.collapsed.Peek() {
		t.Error("changed file should be rebuilt but keep expansion state")
	}
	if out[2] != dirtyOld || !reused[dirtyOld] {
		t.Error("dirty file must be kept verbatim")
	}
	if !slices.Equal(stale, []string{"dirty.go"}) {
		t.Errorf("stale = %v, want [dirty.go]", stale)
	}
	if out[3] != freshNew {
		t.Error("new file should pass through")
	}
}

func noticeWindow() *window {
	return &window{
		dirtyWorktreeSig:   ui.NewSignal(false),
		changedFilesSig:    ui.NewSignalFunc([]string(nil), nil),
		bannerDismissedSig: ui.NewSignal(false),
	}
}

func TestNoteExternalChangeAndDismissal(t *testing.T) {
	w := noticeWindow()
	w.setBaseline("sig0", map[string]string{"a.go": "1", "b.go": "2"})
	fp := git.Fingerprint{Signature: "sig1", Records: map[string]string{"a.go": "1", "b.go": "3", "c.go": "4"}}

	w.noteExternalChange(fp)
	if !w.dirtyWorktreeSig.Peek() {
		t.Fatal("banner not raised")
	}
	if got := w.changedFilesSig.Peek(); !slices.Equal(got, []string{"b.go", "c.go"}) {
		t.Fatalf("changed = %v, want [b.go c.go]", got)
	}

	w.dismissWorktreeNotice()
	w.noteExternalChange(fp) // same pending set: stays dismissed
	if !w.bannerDismissedSig.Peek() {
		t.Error("same pending set should keep the banner dismissed")
	}

	fp.Records["d.go"] = "5"
	w.noteExternalChange(fp) // pending set grew: un-dismiss
	if w.bannerDismissedSig.Peek() {
		t.Error("new pending paths should un-dismiss the banner")
	}
}

func TestApplySavedFingerprint(t *testing.T) {
	w := noticeWindow()
	w.setBaseline("sig0", map[string]string{"a.go": "1", "b.go": "2"})

	// Saving a.go against a snapshot where b.go also changed
	// externally: b.go stays pending, a.go folds into the baseline.
	fp := git.Fingerprint{Signature: "sig1", Records: map[string]string{"a.go": "1x", "b.go": "2x"}}
	pending := w.applySavedFingerprint(fp, "a.go")
	if !slices.Equal(pending, []string{"b.go"}) {
		t.Fatalf("pending = %v, want [b.go]", pending)
	}
	if w.getSig() != "" {
		t.Error("baseline signature must stay empty while changes are pending")
	}

	// Saving the last pending file clears everything.
	pending = w.applySavedFingerprint(
		git.Fingerprint{Signature: "sig2", Records: map[string]string{"a.go": "1x", "b.go": "2x"}},
		"b.go",
	)
	if len(pending) != 0 || w.getSig() != "sig2" {
		t.Errorf("pending = %v, sig = %q; want none and sig2", pending, w.getSig())
	}
}

func TestWatchCheckCommitSourceSeesExternalCheckout(t *testing.T) {
	dir := testRepo(t)
	repo := mustOpenRepo(t, dir)
	head := repo.HeadHash()
	w := newWindow(repo, source{kind: sourceCommit, ref: head})
	w.load()
	if w.commit == nil || w.commit.Hash != head {
		t.Fatalf("commit = %+v, want HEAD %s", w.commit, head)
	}
	filesBefore := w.files

	waitCurrent := func(name string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			for _, b := range w.gitBranchesSig.Peek() {
				if b.Name == name && b.Current {
					return
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("branches never marked %s current: %+v", name, w.gitBranchesSig.Peek())
	}
	w.refreshGitWorkflow()
	waitCurrent("main")

	// An external checkout to a branch at a new commit moves HEAD.
	gitIn(t, dir, "checkout", "-q", "-b", "feature/worker")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "Feature work")
	w.watchCheck()
	if got := w.branchSig.Peek(); got != "feature/worker" {
		t.Fatalf("branch = %q, want feature/worker after external checkout", got)
	}
	if w.getHeadHash() == head || w.getHeadHash() == "" {
		t.Fatalf("headHash = %q, want the new HEAD", w.getHeadHash())
	}
	if w.source.kind != sourceCommit || w.commit == nil || w.commit.Hash != head {
		t.Fatalf("reviewed commit changed to %+v, want immutable %s", w.commit, head)
	}
	if len(w.files) != len(filesBefore) {
		t.Fatalf("files changed length %d -> %d; snapshot must not reload", len(filesBefore), len(w.files))
	}
	for i := range filesBefore {
		if w.files[i] != filesBefore[i] {
			t.Fatalf("file %d reloaded; snapshot must not reload", i)
		}
	}
	waitCurrent("feature/worker")

	deadline := time.Now().Add(3 * time.Second)
	found := false
	for time.Now().Before(deadline) && !found {
		for _, c := range w.historySig.Peek() {
			if c.Subject == "Feature work" {
				found = true
			}
		}
		if !found {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !found {
		t.Error("history never picked up the externally checked-out commit")
	}

	// A branch pointing at the same commit changes only the name.
	gitIn(t, dir, "branch", "samepoint", "main")
	gitIn(t, dir, "checkout", "-q", "samepoint")
	w.watchCheck()
	if got := w.branchSig.Peek(); got != "samepoint" {
		t.Fatalf("branch = %q, want samepoint after same-commit checkout", got)
	}
	if w.getHeadHash() != head {
		t.Fatalf("headHash = %q, want unchanged %s", w.getHeadHash(), head)
	}
	waitCurrent("samepoint")
}
