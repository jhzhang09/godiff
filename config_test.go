package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

func TestConfigDirEnv(t *testing.T) {
	t.Setenv("GODIFF_CONFIG_DIR", "/tmp/custom-godiff")
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg")
	if got := configDir(); got != "/tmp/custom-godiff" {
		t.Fatalf("GODIFF_CONFIG_DIR: got %q", got)
	}

	t.Setenv("GODIFF_CONFIG_DIR", "")
	if got := configDir(); got != filepath.Join("/tmp/xdg", "godiff") {
		t.Fatalf("XDG_CONFIG_HOME: got %q", got)
	}
}

func TestSettingsNormalize(t *testing.T) {
	s := defaultSettings()
	s.GitlabToken = "  glpat-123  "
	s.DiffSplitPercent = 150
	s.normalize()
	if s.GitlabToken != "glpat-123" {
		t.Fatalf("GitlabToken = %q", s.GitlabToken)
	}
	if s.DiffSplitPercent != 0 {
		t.Fatalf("DiffSplitPercent = %v", s.DiffSplitPercent)
	}
}

func TestRecent(t *testing.T) {
	s := &store{}
	for i := range maxRecent + 2 {
		s.addRecent(fmt.Sprintf("/repo%d", i))
	}
	got := s.recent()
	if len(got) != maxRecent || got[0] != fmt.Sprintf("/repo%d", maxRecent+1) {
		t.Fatalf("got %v", got)
	}
	// Opening one again brings it first, once.
	if !s.addRecent("/repo5") {
		t.Error("moving a repository first changed nothing")
	}
	if s.addRecent("/repo5") {
		t.Error("the first repository changed the list")
	}
	got = s.recent()
	if got[0] != "/repo5" || len(got) != maxRecent || slices.Index(got[1:], "/repo5") >= 0 {
		t.Errorf("got %v", got)
	}
	s.clearRecent()
	if len(s.recent()) != 0 {
		t.Error("the list was not cleared")
	}
}
