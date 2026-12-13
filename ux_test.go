package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestShortDirLabelFor(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{".", ""},
		{"/", ""},
		{"/repo", "/repo/"},
		{"/Users/zhang/Workspaces/GolandProjects", "…/GolandProjects/"},
		{"/a/b/c", "/a/b/c/"},
		{"/a/b/c/", "/a/b/c/"},
		{"/a/b/c/d", "…/d/"},
		{"~/Workspaces/GolandProjects", "…/GolandProjects/"},
	}
	for _, c := range cases {
		if got := shortDirLabelFor(c.in); got != c.want {
			t.Errorf("shortDirLabelFor(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestStringValue(t *testing.T) {
	if got := stringValue("x"); got != "x" {
		t.Errorf("string = %q", got)
	}
	if got := stringValue(func() string { return "y" }); got != "y" {
		t.Errorf("func = %q", got)
	}
	sig := ui.NewSignal("z")
	if got := stringValue(sig); got != "z" {
		t.Errorf("signal = %q", got)
	}
	memo := ui.NewMemo(func() string { return "m" })
	if got := stringValue(memo); got != "m" {
		t.Errorf("memo = %q", got)
	}
}

func TestPinnedWorktreeBannerAndBackToTop(t *testing.T) {
	dir := testRepo(t)
	var b strings.Builder
	for i := 1; i <= 160; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	w, tt := newTestWindow(t, dir)
	if w.reviewScroll.MaxY() <= 400 {
		t.Fatalf("expected scrollable diff content (MaxY=%v > 400)", w.reviewScroll.MaxY())
	}

	topBeforeBanner := w.reviewEl.Bounds().Y
	w.dirtyWorktreeSig.Set(true)
	w.changedFilesSig.Set([]string{"main.go"})
	tt.Frame()

	if !tt.HasText(w.tPeek("diff.worktree_changed")) {
		t.Fatalf("expected worktree changed banner, got: %q", tt.Texts())
	}
	topWithBanner := w.reviewEl.Bounds().Y
	if topWithBanner <= topBeforeBanner {
		t.Fatalf("expected pinned banner above ScrollView: reviewEl.Y before=%v, withBanner=%v", topBeforeBanner, topWithBanner)
	}
	if tt.HasText(w.tPeek("scroll.back_to_top")) {
		t.Fatal("back-to-top button should be hidden at Y=0")
	}

	w.reviewScroll.ScrollTo(0, 400)
	tt.Frame()
	tt.Frame()
	if w.reviewScroll.Y() <= backToTopThreshold {
		t.Fatalf("expected Y > %v after scroll, got %v", backToTopThreshold, w.reviewScroll.Y())
	}
	if !tt.HasText(w.tPeek("diff.worktree_changed")) {
		t.Fatal("pinned worktree changed banner disappeared after scrolling")
	}
	if gotY := w.reviewEl.Bounds().Y; gotY != topWithBanner {
		t.Fatalf("expected ScrollView top Y to remain pinned at %v, got %v", topWithBanner, gotY)
	}
	if !tt.HasText(w.tPeek("scroll.back_to_top")) {
		t.Fatalf("expected back-to-top button after scrolling past threshold, got: %q", tt.Texts())
	}

	if err := tt.Click(w.tPeek("scroll.back_to_top")); err != nil {
		t.Fatal(err)
	}
	for tt.Animating() {
		tt.Advance(16 * time.Millisecond)
	}
	tt.Frame()
	if w.reviewScroll.Y() != 0 {
		t.Fatalf("expected Y=0 after clicking back-to-top, got %v", w.reviewScroll.Y())
	}
	if tt.HasText(w.tPeek("scroll.back_to_top")) {
		t.Fatal("back-to-top button should hide again at Y=0")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}
