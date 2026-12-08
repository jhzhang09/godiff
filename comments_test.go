package main

import (
	"fmt"
	"os"
	"path/filepath"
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

func TestApplySuggestionToFileVerification(t *testing.T) {
	w, _ := newTestWindow(t, testRepo(t))
	target := filepath.Join(w.repo.Root, "sample.go")

	// 1. Matching single-line and multi-line suggestions apply cleanly.
	orig := "package main\n\nfunc f() int {\n\treturn 1\n}\n"
	if err := os.WriteFile(target, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	fs := &fileState{
		newLines: splitLines(orig),
	}
	if err := w.applySuggestionToFile(fs, "sample.go", 4, 4, "\treturn 2"); err != nil {
		t.Fatalf("single-line apply failed: %v", err)
	}
	got, _ := os.ReadFile(target)
	want := "package main\n\nfunc f() int {\n\treturn 2\n}\n"
	if string(got) != want {
		t.Fatalf("after single-line apply:\ngot:  %q\nwant: %q", string(got), want)
	}

	fs.newLines = splitLines(want)
	if err := w.applySuggestionToFile(fs, "sample.go", 3, 5, "func f() int {\n\treturn 3\n}"); err != nil {
		t.Fatalf("multi-line apply failed: %v", err)
	}
	got, _ = os.ReadFile(target)
	wantMulti := "package main\n\nfunc f() int {\n\treturn 3\n}\n"
	if string(got) != wantMulti {
		t.Fatalf("after multi-line apply:\ngot:  %q\nwant: %q", string(got), wantMulti)
	}

	// 2. Inserting lines above shifts target line -> refused, file unchanged.
	shifted := "// header 1\n// header 2\n" + wantMulti
	if err := os.WriteFile(target, []byte(shifted), 0o644); err != nil {
		t.Fatal(err)
	}
	fsShifted := &fileState{newLines: splitLines(wantMulti)}
	if err := w.applySuggestionToFile(fsShifted, "sample.go", 4, 4, "\treturn 99"); err == nil {
		t.Fatal("expected error when target line shifted")
	}
	got, _ = os.ReadFile(target)
	if string(got) != shifted {
		t.Fatalf("shifted file was modified despite mismatch: %q", string(got))
	}

	// 3. Duplicate line ("}") landing at original line number after shift -> refused via context check.
	prDup := "func a() {\n\tdoA()\n}\n\nfunc b() {\n"
	localDup := "// extra\nfunc other() {\n}\nfunc b() {\n\tdoB()\n"
	if err := os.WriteFile(target, []byte(localDup), 0o644); err != nil {
		t.Fatal(err)
	}
	fsDup := &fileState{newLines: splitLines(prDup)}
	if err := w.applySuggestionToFile(fsDup, "sample.go", 3, 3, "// replaced"); err == nil {
		t.Fatal("expected error when duplicate line shifted from another block")
	}
	got, _ = os.ReadFile(target)
	if string(got) != localDup {
		t.Fatalf("duplicate-line file was modified despite context mismatch: %q", string(got))
	}

	// 4. Missing expected context (f == nil) -> refused.
	if err := w.applySuggestionToFile(nil, "sample.go", 3, 3, "// replaced"); err == nil {
		t.Fatal("expected error when fileState context is nil")
	}

	// 5. Path traversal -> refused.
	if err := w.applySuggestionToFile(fsDup, "../escape.txt", 1, 1, "bad"); err == nil {
		t.Fatal("expected error for path traversal")
	}
}
