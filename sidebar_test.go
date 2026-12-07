package main

import (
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
