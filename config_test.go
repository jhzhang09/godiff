package main

import (
	"encoding/json"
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

func TestCodeThemeSpecJSON(t *testing.T) {
	var single Settings
	if err := json.Unmarshal([]byte(`{"codeTheme":"catppuccin"}`), &single); err != nil {
		t.Fatal(err)
	}
	if single.CodeTheme.For(false) != "catppuccin" || single.CodeTheme.For(true) != "catppuccin" {
		t.Fatalf("unexpected single CodeTheme: %+v", single.CodeTheme)
	}

	var dual Settings
	if err := json.Unmarshal([]byte(`{"codeTheme":{"light":"github","dark":"tokyo-night"}}`), &dual); err != nil {
		t.Fatal(err)
	}
	if dual.CodeTheme.For(false) != "github" || dual.CodeTheme.For(true) != "tokyo-night" {
		t.Fatalf("unexpected dual CodeTheme: %+v", dual.CodeTheme)
	}
}

func TestSettingsLanguageAndFlags(t *testing.T) {
	s := defaultSettings()
	if s.Language != "auto" || !s.SkipNoiseFiles {
		t.Fatalf("unexpected defaults: %+v", s)
	}
	s.Language = "fr"
	s.normalize()
	if s.Language != "auto" {
		t.Fatalf("invalid language not reset to auto: %q", s.Language)
	}
	s.Language = "zh-CN"
	s.IgnoreWhitespace = true
	s.PullRebase = true
	s.normalize()
	if s.Language != "zh-CN" || !s.IgnoreWhitespace || !s.PullRebase {
		t.Fatalf("valid settings mutated: %+v", s)
	}
}

func TestSettingsGitlabTokensByHost(t *testing.T) {
	s := defaultSettings()
	if err := json.Unmarshal([]byte(`{"gitlabToken":"glpat-dotcom","gitlabTokens":{"https://GITLAB.CORP.EXAMPLE/":"  glpat-corp  ","empty.example":"   "}}`), &s); err != nil {
		t.Fatal(err)
	}
	s.normalize()

	if got := s.GitlabTokenForHost("gitlab.com"); got != "glpat-dotcom" {
		t.Fatalf("gitlab.com token = %q", got)
	}
	if got := s.GitlabTokenForHost("gitlab.corp.example"); got != "glpat-corp" {
		t.Fatalf("corp token = %q", got)
	}
	if got := s.GitlabTokenForHost("gitlab.other.example"); got != "" {
		t.Fatalf("unrelated host token = %q, want empty", got)
	}

	s.SetGitlabTokenForHost("gitlab.other.example", "glpat-other")
	if got := s.GitlabTokenForHost("gitlab.other.example"); got != "glpat-other" {
		t.Fatalf("after SetGitlabTokenForHost other = %q", got)
	}
	if got := s.GitlabTokenForHost("gitlab.com"); got != "glpat-dotcom" {
		t.Fatalf("gitlab.com token overwritten: %q", got)
	}
}
