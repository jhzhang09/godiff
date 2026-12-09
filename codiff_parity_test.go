package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/mygo/ui"
)

func TestCompletionsScripts(t *testing.T) {
	for _, shell := range []string{"bash", "fish", "zsh"} {
		script, err := completionsScript(shell)
		if err != nil {
			t.Fatalf("%s: %v", shell, err)
		}
		for _, want := range []string{"walkthrough-file", "claude", "_godiff"} {
			if !strings.Contains(script, want) {
				t.Errorf("%s script lacks %q:\n%s", shell, want, script)
			}
		}
	}
	if _, err := completionsScript("tcsh"); err == nil {
		t.Error("unknown shell accepted")
	}
	req, err := parseArgs([]string{"--completions", "zsh"}, t.TempDir())
	if err != nil || req.completions != "zsh" {
		t.Errorf("parseArgs completions = %+v, %v", req, err)
	}
	req, err = parseArgs([]string{"--walkthrough-guide"}, t.TempDir())
	if err != nil || !req.guide {
		t.Errorf("parseArgs guide = %+v, %v", req, err)
	}
	req, err = parseArgs([]string{"--walkthrough-file", "wt.json", "--walkthrough-session", "s1"}, t.TempDir())
	if err != nil || req.walkthroughFile == "" || !strings.HasSuffix(req.walkthroughFile, "wt.json") || req.walkthroughSession != "s1" || !req.walkthrough {
		t.Errorf("parseArgs walkthrough-file = %+v, %v", req, err)
	}
}

func TestWalkthroughGuide(t *testing.T) {
	guide := agent.WalkthroughGuide()
	for _, want := range []string{"godiff --walkthrough-file", `"steps"`, "git diff HEAD"} {
		if !strings.Contains(guide, want) {
			t.Errorf("guide lacks %q", want)
		}
	}
}

func TestApplyAuthoredWalkthrough(t *testing.T) {
	dir := testRepo(t)
	w, tt := newTestWindow(t, dir)
	path := filepath.Join(t.TempDir(), "wt.json")
	body := `{"title":"T","focus":"F","overview":"O","steps":[{"id":"s1","section":"Core","title":"Step","critical":false,"narrative":"N","files":["main.go"],"highlights":[]}]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	w.applyAuthoredWalkthrough(path, "agent-session-1")
	rt := w.aiSessions[w.pendingAISessionID]
	if rt == nil || rt.session.Walkthrough == nil || len(rt.session.Walkthrough.Steps) != 1 {
		t.Fatalf("authored session = %+v", rt)
	}
	if rt.session.AgentSessionID != "agent-session-1" {
		t.Errorf("AgentSessionID = %q", rt.session.AgentSessionID)
	}
	// Fingerprints are filled from the next load's states.
	w.refresh()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		tt.Frame()
		if len(rt.session.Fingerprints) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(rt.session.Fingerprints) == 0 {
		t.Error("fingerprints not filled after reload")
	}
	// A malformed file reports instead of creating a session.
	before := len(w.aiSessions)
	w.applyAuthoredWalkthrough(path+"missing", "")
	if len(w.aiSessions) != before {
		t.Error("missing file created a session")
	}
}

func TestPRDraftsPerAction(t *testing.T) {
	var drafts [3]string
	got := switchDraft(&drafts, 0, 1, "comment body")
	if got != "" || drafts[0] != "comment body" {
		t.Fatalf("switch = %q, drafts %v", got, drafts)
	}
	got = switchDraft(&drafts, 1, 0, "approve body")
	if got != "comment body" || drafts[1] != "approve body" {
		t.Fatalf("switch back = %q, drafts %v", got, drafts)
	}
	if got := switchDraft(&drafts, 9, 0, "x"); got != "x" {
		t.Errorf("out of range switch = %q", got)
	}

	dir := testRepo(t)
	w, _ := newTestWindow(t, dir)
	w.source = source{kind: sourcePull, ref: "owner/repo#1"}
	w.sourceSig.Set(w.source)
	w.pr = &pullState{drafts: [3]string{"keep me", "approve draft", ""}}
	w.openSubmit()
	if w.submitBody.Peek() != "keep me" {
		t.Errorf("openSubmit body = %q, want the comment draft", w.submitBody.Peek())
	}
	if d := w.submitDrafts(); d == nil || d[1] != "approve draft" {
		t.Errorf("submitDrafts = %v", d)
	}
}

func TestParseBinding(t *testing.T) {
	valid := map[string]struct {
		mods int
		key  ui.Key
	}{
		"Mod+k":        {1, ui.KeyK},
		"Mod+Shift+p":  {0, ui.KeyP}, // mods checked separately below
		"F12":          {0, ui.KeyF12},
		"enter":        {0, ui.KeyEnter},
		"Alt+Z":        {0, ui.KeyZ},
		"Ctrl+ArrowUp": {0, ui.KeyUp},
	}
	for spec, want := range valid {
		mods, key, ok := parseBinding(spec)
		if !ok || key != want.key {
			t.Errorf("parseBinding(%q) = %v %v %v, want key %v", spec, mods, key, ok, want.key)
		}
	}
	if mods, _, _ := parseBinding("Mod+Shift+p"); mods&(ui.Cmd|ui.Shift) != (ui.Cmd | ui.Shift) {
		t.Errorf("Mod+Shift+p mods = %v", mods)
	}
	for _, spec := range []string{"", "Mod+", "+k", "Bogus+k", "Mod+Banana", "Shift"} {
		if _, _, ok := parseBinding(spec); ok {
			t.Errorf("parseBinding(%q) accepted", spec)
		}
	}
}

func TestResolveKeymap(t *testing.T) {
	defs := resolveKeymap(shortcutDefs(), map[string]string{
		"find":          "Mod+Shift+f",
		"save":          "Mod+Shift+f", // collides with find (earlier wins)
		"unknown thing": "Mod+x",
		"refresh":       "Banana",
	})
	byID := map[string]shortcutDef{}
	for _, d := range defs {
		byID[d.ID] = d
	}
	if byID["find"].Mods&(ui.Cmd|ui.Shift) == 0 {
		t.Error("find override not applied")
	}
	if byID["save"].Key != ui.KeyS {
		t.Errorf("save kept %v, want default S after collision", byID["save"].Key)
	}
	if byID["refresh"].Key != ui.KeyR {
		t.Errorf("refresh kept %v, want default R after invalid binding", byID["refresh"].Key)
	}
	// No overrides: defaults unchanged.
	for _, d := range resolveKeymap(shortcutDefs(), nil) {
		def, _ := shortcutByID(d.ID)
		if d.ID != "" && (d.Mods != def.Mods || d.Key != def.Key) {
			t.Errorf("default changed for %s", d.ID)
		}
	}
}

func TestKeymapSpecJSON(t *testing.T) {
	s := Settings{Keymap: KeymapSpec(` {"find" : "Mod+Shift+f", "save":"" }`)}
	s.normalize()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"keymap":{"find":"Mod+Shift+f"}`) {
		t.Errorf("marshal = %s", data)
	}
	var back Settings
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.KeymapMap()["find"] != "Mod+Shift+f" {
		t.Errorf("round trip = %v", back.KeymapMap())
	}
}

func TestModelForPerAgent(t *testing.T) {
	var s Settings
	s.AIModel = "legacy"
	s.SetModelFor("codex", "gpt-x")
	s.SetReasoningFor("codex", "high")
	if s.ModelFor("codex") != "gpt-x" || s.ModelFor("claude") != "legacy" || s.ModelFor("") != "legacy" {
		t.Errorf("ModelFor = codex %q claude %q auto %q", s.ModelFor("codex"), s.ModelFor("claude"), s.ModelFor(""))
	}
	if s.ReasoningFor("codex") != "high" || s.ReasoningFor("claude") != "" {
		t.Errorf("ReasoningFor = codex %q claude %q", s.ReasoningFor("codex"), s.ReasoningFor("claude"))
	}
	s.SetModelFor("", "auto-model")
	if s.ModelFor("") != "auto-model" || s.ModelFor("codex") != "gpt-x" {
		t.Errorf("after auto set: %q %q", s.ModelFor(""), s.ModelFor("codex"))
	}
}

func TestEffectiveReasoningDropsUnsupportedCodexEffort(t *testing.T) {
	dir := testRepo(t)
	w, _ := newTestWindow(t, dir)
	codex, ok := agent.ByName("codex")
	if !ok {
		t.Fatal("no codex agent")
	}
	modelsFound.mu.Lock()
	if modelsFound.byAgent == nil {
		modelsFound.byAgent = map[string]*agentModels{}
	}
	modelsFound.byAgent["codex"] = &agentModels{
		models: []agent.Model{{ID: "gpt-x", Efforts: "low"}},
		done:   true,
	}
	modelsFound.mu.Unlock()
	t.Cleanup(func() {
		modelsFound.mu.Lock()
		delete(modelsFound.byAgent, "codex")
		modelsFound.mu.Unlock()
	})
	w.settingsSig.Set(Settings{CodexModel: "gpt-x", CodexReasoning: "ultra"})
	if got := w.effectiveReasoning(codex); got != "" {
		t.Errorf("unsupported effort = %q, want dropped", got)
	}
	w.settingsSig.Set(Settings{CodexModel: "gpt-x", CodexReasoning: "low"})
	if got := w.effectiveReasoning(codex); got != "low" {
		t.Errorf("supported effort = %q, want low", got)
	}
}

func TestNoteModelFallback(t *testing.T) {
	var s Settings
	s.SetModelFor("codex", "gpt-old")
	// Simulate the window helper's cfg update logic on a bare Settings.
	if s.ModelFor("codex") != "gpt-old" {
		t.Fatal("setup")
	}
	s2 := s
	s2.SetModelFor("codex", "")
	if s2.ModelFor("codex") != "" {
		t.Errorf("after fallback clear = %q", s2.ModelFor("codex"))
	}
}
