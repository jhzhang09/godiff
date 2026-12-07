package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestCommentOnExpandedLine(t *testing.T) {
	w, _ := newTestWindow(t, testRepo(t))
	var long *fileState
	for _, f := range w.files {
		if f.Path == "docs/long.txt" {
			long = f
		}
	}
	if long == nil {
		t.Fatal("docs/long.txt not found")
	}
	// Line 30 is in the gap after the hunk, on both sides.
	w.addComment("docs/long.txt", sideOld, 30, 30)
	w.comments[0].textSig.Set("Why?")
	md := w.commentsMarkdown()
	if !strings.Contains(md, "(Old line 30)") || !strings.Contains(md, "   @@ -27,7 +27,7 @@") || !strings.Contains(md, "    30/30 | "+long.oldLines[29]) {
		t.Errorf("markdown:\n%s", md)
	}
}

func TestSwitchSourceOnFilesTab(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	w.tab.Set(0)
	tt.Frame()
	hash, err := w.repo.Resolve("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	w.holdMu.Lock()
	w.hold = true
	w.holdMu.Unlock()
	w.setSource(source{kind: sourceCommit, ref: hash})
	tt.Frame()
	if w.source.kind != sourceCommit || tt.HasText("new.go") {
		t.Errorf("source %+v, texts %q", w.source, tt.Texts())
	}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		w.holdMu.Lock()
		n := len(w.held)
		w.holdMu.Unlock()
		if n > 0 {
			break
		}
	}
	w.holdMu.Lock()
	w.hold = false
	held := append([]func(){}, w.held...)
	w.held = nil
	w.holdMu.Unlock()
	for _, fn := range held {
		fn()
	}
	tt.Frame()
	if len(w.files) != 3 || !tt.HasText("main.go") || tt.HasText("new.go") {
		t.Errorf("files %d", len(w.files))
	}
	for _, f := range w.files {
		if !f.loaded {
			t.Errorf("%s not loaded", f.Path)
		}
	}
	_ = fmt.Sprint
}

func TestParseSuggestionBlocks(t *testing.T) {
	body := "Please simplify this:\n```suggestion\nreturn ok\n```\nThanks!"
	segs := parseSuggestionBlocks(body)
	if len(segs) != 3 {
		t.Fatalf("got %d segments: %+v", len(segs), segs)
	}
	if segs[0].IsSuggestion || !segs[1].IsSuggestion || segs[1].Text != "return ok" || segs[2].IsSuggestion {
		t.Fatalf("unexpected segments: %+v", segs)
	}
}
