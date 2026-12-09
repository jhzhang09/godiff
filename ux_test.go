package main

import (
	"testing"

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
