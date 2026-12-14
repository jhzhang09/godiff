package main

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/gitlab"
	"github.com/egoist/mygo"
)

// CodeThemeSpec accepts either a single string (built-in name or Zed theme path)
// or separate light/dark paths: {"light": "...", "dark": "..."}.
type CodeThemeSpec struct {
	Single string
	Light  string
	Dark   string
}

func (c *CodeThemeSpec) UnmarshalJSON(data []byte) error {
	var s string
	if json.Unmarshal(data, &s) == nil {
		c.Single = strings.TrimSpace(s)
		c.Light, c.Dark = "", ""
		return nil
	}
	var obj struct {
		Light string `json:"light"`
		Dark  string `json:"dark"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	c.Single = ""
	c.Light = strings.TrimSpace(obj.Light)
	c.Dark = strings.TrimSpace(obj.Dark)
	return nil
}

func (c CodeThemeSpec) MarshalJSON() ([]byte, error) {
	if c.Light != "" || c.Dark != "" {
		return json.Marshal(struct {
			Light string `json:"light,omitempty"`
			Dark  string `json:"dark,omitempty"`
		}{Light: c.Light, Dark: c.Dark})
	}
	return json.Marshal(c.Single)
}

func (c CodeThemeSpec) For(dark bool) string {
	if dark && c.Dark != "" {
		return c.Dark
	}
	if !dark && c.Light != "" {
		return c.Light
	}
	return c.Single
}

// HostTokens stores per-host tokens as canonical JSON so Settings remains comparable.
type HostTokens string

// Map returns a copy of the host-to-token map.
func (h HostTokens) Map() map[string]string {
	if h == "" {
		return nil
	}
	var m map[string]string
	if json.Unmarshal([]byte(h), &m) != nil || len(m) == 0 {
		return nil
	}
	return m
}

func makeHostTokens(m map[string]string) HostTokens {
	if len(m) == 0 {
		return ""
	}
	clean := make(map[string]string, len(m))
	for k, v := range m {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		clean[gitlab.NormalizeHost(k)] = v
	}
	if len(clean) == 0 {
		return ""
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return ""
	}
	return HostTokens(b)
}

func (h HostTokens) MarshalJSON() ([]byte, error) {
	m := h.Map()
	if len(m) == 0 {
		return []byte("null"), nil
	}
	return json.Marshal(m)
}

func (h *HostTokens) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		*h = ""
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	*h = makeHostTokens(m)
	return nil
}

// Settings are the user's preferences, in ~/.godiff/godiff.jsonc as
// codiff keeps its own in ~/.codiff/codiff.jsonc.
// KeymapSpec stores shortcut overrides as a canonical JSON object
// (shortcut id to binding like "Mod+k"), so Settings remains
// comparable for signals, as HostTokens does for tokens.
type KeymapSpec string

// Map returns the overrides as a map, nil when there are none.
func (k KeymapSpec) Map() map[string]string {
	if k == "" {
		return nil
	}
	var m map[string]string
	if json.Unmarshal([]byte(k), &m) != nil || len(m) == 0 {
		return nil
	}
	return m
}

func (k KeymapSpec) MarshalJSON() ([]byte, error) {
	if k == "" {
		return []byte("null"), nil
	}
	return []byte(k), nil
}

func (k *KeymapSpec) UnmarshalJSON(data []byte) error {
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	*k = canonicalKeymapJSON(m)
	return nil
}

func canonicalKeymapJSON(m map[string]string) KeymapSpec {
	out := make(map[string]string, len(m))
	for id, binding := range m {
		if id = strings.TrimSpace(id); id != "" {
			if binding = strings.TrimSpace(binding); binding != "" {
				out[id] = binding
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	data, err := json.Marshal(out)
	if err != nil {
		return ""
	}
	return KeymapSpec(data)
}

type Settings struct {
	CodeFontFamily      string `json:"codeFontFamily"`
	CodeFontSize        int    `json:"codeFontSize"`
	CopyCommentsOnClose bool   `json:"copyCommentsOnClose"`
	DiffStyle           string `json:"diffStyle"` // split or unified
	EditorCommand       string `json:"editorCommand"`
	// GithubToken reads and reviews pull requests; empty, the token of
	// the GitHub CLI is used.
	GithubToken string `json:"githubToken"`
	// GitlabToken reads and reviews merge requests on gitlab.com; empty,
	// $GITLAB_TOKEN / $GL_TOKEN or the glab CLI token is used.
	// GitlabTokens stores per-host GitLab tokens keyed by normalized hostname.
	GitlabToken  string     `json:"gitlabToken"`
	GitlabTokens HostTokens `json:"gitlabTokens,omitempty"`
	// AIAgent reviews changes: claude, codex, opencode or pi, or empty for
	// the first installed. AIModel is the model it uses, of any of its
	// providers, as the AI Review card chooses it; empty for its own
	// default, which for OpenCode is the one its own interface starts
	// with.
	AIAgent string `json:"aiAgent"`
	// AIModel is the model for the automatically chosen agent (and the
	// legacy fallback for every agent without its own choice).
	AIModel string `json:"aiModel"`
	// Per-agent model choices; empty falls back to AIModel. Scalars,
	// not a map, so Settings stays comparable for signals.
	ClaudeModel          string        `json:"claudeModel,omitempty"`
	CodexModel           string        `json:"codexModel,omitempty"`
	OpenCodeModel        string        `json:"openCodeModel,omitempty"`
	PiModel              string        `json:"piModel,omitempty"`
	AgyModel             string        `json:"agyModel,omitempty"`
	CodexReasoning       string        `json:"codexReasoningEffort,omitempty"`
	ClaudeReasoning      string        `json:"claudeReasoningEffort,omitempty"`
	AgyReasoning         string        `json:"agyReasoningEffort,omitempty"`
	WalkthroughPrompt    string        `json:"walkthroughPrompt"`
	ReviewCommentsPrefix string        `json:"reviewCommentsPrefix"`
	SidebarPosition      string        `json:"sidebarPosition"` // left or right
	ShowWhitespace       bool          `json:"showWhitespace"`
	ExpandUnchanged      bool          `json:"expandUnchanged"`
	SplitStagedUnstaged  bool          `json:"splitStagedUnstaged"`
	MarkdownPreview      bool          `json:"markdownPreview"`
	MarkdownOpenAsDiff   bool          `json:"markdownOpenAsDiff"`
	DiffSplitPercent     float32       `json:"diffSplitPercent"`
	Theme                string        `json:"theme"` // system, light or dark
	CodeTheme            CodeThemeSpec `json:"codeTheme,omitempty"`
	WordWrap             bool          `json:"wordWrap"`
	Language             string        `json:"language,omitempty"` // auto, en, zh-CN
	IgnoreWhitespace     bool          `json:"ignoreWhitespace,omitempty"`
	SkipNoiseFiles       bool          `json:"skipNoiseFiles,omitempty"`
	HideEditHint         bool          `json:"hideEditHint,omitempty"`
	// Keymap overrides shortcut bindings by shortcut id, e.g.
	// {"command-bar": "Mod+Shift+p"}. Applied at launch.
	Keymap     KeymapSpec `json:"keymap,omitempty"`
	PullRebase bool       `json:"pullRebase,omitempty"`
}

func defaultSettings() Settings {
	return Settings{
		CodeFontSize:         13,
		DiffStyle:            "split",
		ReviewCommentsPrefix: "# Address these Review Comments",
		SidebarPosition:      "left",
		Theme:                "system",
		Language:             "auto",
		SkipNoiseFiles:       true,
	}
}

// normalize keeps the settings within what they may be.
func (s *Settings) normalize() {
	d := defaultSettings()
	s.CodeFontFamily = strings.TrimSpace(s.CodeFontFamily)
	if s.CodeFontSize == 0 {
		s.CodeFontSize = d.CodeFontSize
	}
	s.CodeFontSize = min(max(s.CodeFontSize, 10), 32)
	if s.DiffStyle != "split" && s.DiffStyle != "unified" {
		s.DiffStyle = d.DiffStyle
	}
	if s.SidebarPosition != "left" && s.SidebarPosition != "right" {
		s.SidebarPosition = d.SidebarPosition
	}
	if s.Theme != "system" && s.Theme != "light" && s.Theme != "dark" {
		s.Theme = d.Theme
	}
	switch s.Language {
	case "", "auto", "en", "zh-CN":
	default:
		s.Language = d.Language
	}
	if s.Language == "" {
		s.Language = d.Language
	}
	if s.ReviewCommentsPrefix == "" {
		s.ReviewCommentsPrefix = d.ReviewCommentsPrefix
	}
	s.GithubToken = strings.TrimSpace(s.GithubToken)
	s.GitlabToken = strings.TrimSpace(s.GitlabToken)
	s.GitlabTokens = makeHostTokens(s.GitlabTokens.Map())
	s.AIModel = strings.TrimSpace(s.AIModel)
	s.Keymap = canonicalKeymapJSON(s.Keymap.Map())
	s.ClaudeModel = strings.TrimSpace(s.ClaudeModel)
	s.CodexModel = strings.TrimSpace(s.CodexModel)
	s.OpenCodeModel = strings.TrimSpace(s.OpenCodeModel)
	s.PiModel = strings.TrimSpace(s.PiModel)
	s.AgyModel = strings.TrimSpace(s.AgyModel)
	s.CodexReasoning = strings.TrimSpace(s.CodexReasoning)
	s.ClaudeReasoning = strings.TrimSpace(s.ClaudeReasoning)
	s.AgyReasoning = strings.TrimSpace(s.AgyReasoning)
	if s.DiffSplitPercent < 0 || s.DiffSplitPercent > 100 {
		s.DiffSplitPercent = 0
	}
	if _, ok := agent.ByName(s.AIAgent); !ok {
		s.AIAgent = ""
	}
}

// GitlabTokenForHost returns the configured token for host, falling back to
// the legacy GitlabToken only for gitlab.com.
// OwnModelFor returns the model explicitly configured for the named agent
// without falling back to the shared legacy AIModel.
func (s Settings) OwnModelFor(agent string) string {
	switch agent {
	case "claude":
		return s.ClaudeModel
	case "codex":
		return s.CodexModel
	case "opencode":
		return s.OpenCodeModel
	case "pi":
		return s.PiModel
	case "agy":
		return s.AgyModel
	default:
		return s.AIModel
	}
}

// ModelFor is the model chosen for the named agent: its own choice
// when it has one, else the shared AIModel (the automatically chosen
// agent's model, and the legacy fallback).
func (s Settings) ModelFor(agent string) string {
	if own := s.OwnModelFor(agent); own != "" {
		return own
	}
	return s.AIModel
}

// SwitchAgent changes the selected AI agent and ensures any legacy shared
// AIModel does not bleed into the newly chosen agent.
func (s *Settings) SwitchAgent(name string) {
	if s.AIAgent == name {
		return
	}
	if s.AIModel != "" {
		if s.AIAgent != "" && s.OwnModelFor(s.AIAgent) == "" {
			s.SetModelFor(s.AIAgent, s.AIModel)
		}
		s.AIModel = ""
	}
	s.AIAgent = name
}

// SetModelFor records the model chosen for the named agent. The empty
// agent name is the automatically chosen one, stored in AIModel.
// Explicitly resetting a named agent to "" also clears legacy AIModel so
// the agent genuinely returns to its default model.
func (s *Settings) SetModelFor(agent, id string) {
	id = strings.TrimSpace(id)
	switch agent {
	case "claude":
		s.ClaudeModel = id
	case "codex":
		s.CodexModel = id
	case "opencode":
		s.OpenCodeModel = id
	case "pi":
		s.PiModel = id
	case "agy":
		s.AgyModel = id
	default:
		s.AIModel = id
		return
	}
	if id == "" {
		s.AIModel = ""
	}
}

// ReasoningFor is the reasoning effort chosen for the named agent, ""
// for the agent's own default. Only codex, claude and agy pass one.
func (s Settings) ReasoningFor(agent string) string {
	switch agent {
	case "codex":
		return s.CodexReasoning
	case "claude":
		return s.ClaudeReasoning
	case "agy":
		return s.AgyReasoning
	}
	return ""
}

// SetReasoningFor records the reasoning effort chosen for the named
// agent; "" clears it back to the agent default.
func (s *Settings) SetReasoningFor(agent, effort string) {
	effort = strings.TrimSpace(effort)
	switch agent {
	case "codex":
		s.CodexReasoning = effort
	case "claude":
		s.ClaudeReasoning = effort
	case "agy":
		s.AgyReasoning = effort
	}
}

// KeymapMap returns the configured shortcut overrides, nil when none.
func (s Settings) KeymapMap() map[string]string {
	return s.Keymap.Map()
}

func (s Settings) GitlabTokenForHost(host string) string {
	h := gitlab.NormalizeHost(host)
	if t := strings.TrimSpace(s.GitlabTokens.Map()[h]); t != "" {
		return t
	}
	if h == "gitlab.com" {
		return strings.TrimSpace(s.GitlabToken)
	}
	return ""
}

// SetGitlabTokenForHost stores the token for host without overwriting tokens
// belonging to other GitLab hosts.
func (s *Settings) SetGitlabTokenForHost(host, token string) {
	h := gitlab.NormalizeHost(host)
	tok := strings.TrimSpace(token)
	m := s.GitlabTokens.Map()
	if h == "gitlab.com" {
		s.GitlabToken = tok
		if m != nil {
			delete(m, "gitlab.com")
			s.GitlabTokens = makeHostTokens(m)
		}
		return
	}
	if tok == "" {
		if m != nil {
			delete(m, h)
			s.GitlabTokens = makeHostTokens(m)
		}
		return
	}
	if m == nil {
		m = map[string]string{}
	}
	m[h] = tok
	s.GitlabTokens = makeHostTokens(m)
}

// configDir returns the directory for godiff configuration and caches:
// $GODIFF_CONFIG_DIR, else $XDG_CONFIG_HOME/godiff, else ~/.godiff.
func configDir() string {
	if d := strings.TrimSpace(os.Getenv("GODIFF_CONFIG_DIR")); d != "" {
		return d
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "godiff")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".godiff")
}

// config holds the settings, shared by the windows, and keeps them in
// step with the file.
type config struct {
	mu       sync.Mutex
	path     string
	settings Settings
	modTime  time.Time
	onChange map[int]func(Settings)
	nextID   int
}

var cfg = newConfig()

func newConfig() *config {
	c := &config{path: filepath.Join(configDir(), "godiff.jsonc"), settings: defaultSettings()}
	c.load()
	return c
}

func (c *config) Get() Settings {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.settings
}

// Update changes the settings and writes them.
func (c *config) Update(fn func(s *Settings)) {
	c.mu.Lock()
	fn(&c.settings)
	c.settings.normalize()
	s := c.settings
	c.mu.Unlock()
	c.write(s)
	c.notify(s)
}

// OnChange calls fn whenever the settings change, from any goroutine, and
// returns a function that stops it.
func (c *config) OnChange(fn func(Settings)) (off func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.onChange == nil {
		c.onChange = map[int]func(Settings){}
	}
	c.nextID++
	id := c.nextID
	c.onChange[id] = fn
	return func() {
		c.mu.Lock()
		delete(c.onChange, id)
		c.mu.Unlock()
	}
}

func (c *config) notify(s Settings) {
	c.mu.Lock()
	fns := make([]func(Settings), 0, len(c.onChange))
	for _, fn := range c.onChange {
		fns = append(fns, fn)
	}
	c.mu.Unlock()
	for _, fn := range fns {
		fn(s)
	}
}

func (c *config) load() bool {
	fi, err := os.Stat(c.path)
	if err != nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if fi.ModTime().Equal(c.modTime) {
		return false
	}
	c.modTime = fi.ModTime()
	data, err := os.ReadFile(c.path)
	if err != nil {
		return false
	}
	var file struct {
		Settings json.RawMessage `json:"settings"`
	}
	if err := json.Unmarshal(stripJSONC(data), &file); err != nil {
		log.Printf("godiff: %s: %v", c.path, err)
		return false
	}
	s := defaultSettings()
	if len(file.Settings) > 0 {
		// Fields of the wrong type keep their defaults.
		var fields map[string]json.RawMessage
		json.Unmarshal(file.Settings, &fields)
		for k, v := range fields {
			one, _ := json.Marshal(map[string]json.RawMessage{k: v})
			json.Unmarshal(one, &s)
		}
	}
	s.normalize()
	c.settings = s
	return true
}

func (c *config) write(s Settings) {
	data, err := json.MarshalIndent(map[string]any{"settings": s}, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return
	}
	if err := os.WriteFile(c.path, append(data, '\n'), 0o644); err != nil {
		log.Printf("godiff: %v", err)
		return
	}
	if fi, err := os.Stat(c.path); err == nil {
		c.mu.Lock()
		c.modTime = fi.ModTime()
		c.mu.Unlock()
	}
}

// ensure writes the file with the defaults when there is none, for the
// user to edit.
func (c *config) ensure() string {
	if _, err := os.Stat(c.path); err != nil {
		c.write(c.Get())
	}
	return c.path
}

// watch reads the file again when it changes.
func (c *config) watch() {
	go func() {
		for range time.Tick(time.Second) {
			if c.load() {
				c.notify(c.Get())
			}
		}
	}()
}

// stripJSONC removes the comments and trailing commas of JSONC.
func stripJSONC(data []byte) []byte {
	var out bytes.Buffer
	inString := false
	for i := 0; i < len(data); i++ {
		ch := data[i]
		if inString {
			out.WriteByte(ch)
			if ch == '\\' && i+1 < len(data) {
				i++
				out.WriteByte(data[i])
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		switch {
		case ch == '"':
			inString = true
			out.WriteByte(ch)
		case ch == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				i++
			}
			out.WriteByte('\n')
		case ch == '/' && i+1 < len(data) && data[i+1] == '*':
			i += 2
			for i+1 < len(data) && !(data[i] == '*' && data[i+1] == '/') {
				i++
			}
			i++
		case ch == ',':
			// A comma before a closing bracket goes.
			j := i + 1
			for j < len(data) && (data[j] == ' ' || data[j] == '\t' || data[j] == '\n' || data[j] == '\r') {
				j++
			}
			if j < len(data) && (data[j] == '}' || data[j] == ']') {
				continue
			}
			out.WriteByte(ch)
		default:
			out.WriteByte(ch)
		}
	}
	return out.Bytes()
}

// store keeps what the app remembers apart from the settings: the files
// viewed in each repository, and the layout of the window.
type store struct {
	mu   sync.Mutex
	path string
	data storeData
}

type storeData struct {
	// Viewed maps repository roots to the fingerprints of the files
	// viewed, by path.
	Viewed       map[string]map[string]string `json:"viewed"`
	SidebarWidth float32                      `json:"sidebarWidth"`
	SidebarShown *bool                        `json:"sidebarShown"`
	// Recent are the repositories opened, the last first: File → Open
	// Recent lists them, and the app opens the first when started without
	// one, from the Dock.
	Recent []string `json:"recent"`
	// LastRepository is the repository opened last, as kept before Recent.
	LastRepository string `json:"lastRepository,omitempty"`
}

// maxRecent is how many repositories File → Open Recent lists.
const maxRecent = 10

var state = &store{}

func (s *store) open() {
	var dir string
	if os.Getenv("GODIFF_CONFIG_DIR") != "" || os.Getenv("XDG_CONFIG_HOME") != "" {
		dir = configDir()
	} else {
		var err error
		dir, err = mygo.App.Path(mygo.PathUserData)
		if err != nil {
			dir = configDir()
		}
	}
	os.MkdirAll(dir, 0o755)
	s.path = filepath.Join(dir, "state.json")
	if data, err := os.ReadFile(s.path); err == nil {
		json.Unmarshal(data, &s.data)
	}
	if s.data.Viewed == nil {
		s.data.Viewed = map[string]map[string]string{}
	}
	if len(s.data.Recent) == 0 && s.data.LastRepository != "" {
		s.data.Recent = []string{s.data.LastRepository}
	}
	s.data.LastRepository = ""
}

func (s *store) viewed(root string) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for k, v := range s.data.Viewed[root] {
		out[k] = v
	}
	return out
}

func (s *store) setViewed(root, path, fingerprint string) {
	s.mu.Lock()
	if s.data.Viewed == nil {
		s.data.Viewed = map[string]map[string]string{}
	}
	m := s.data.Viewed[root]
	if m == nil {
		m = map[string]string{}
		s.data.Viewed[root] = m
	}
	if fingerprint == "" {
		delete(m, path)
	} else {
		m[path] = fingerprint
	}
	s.mu.Unlock()
	s.save()
}

func (s *store) layout() (width float32, shown bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	width, shown = s.data.SidebarWidth, true
	if width == 0 {
		width = 280
	}
	if s.data.SidebarShown != nil {
		shown = *s.data.SidebarShown
	}
	return
}

func (s *store) setLayout(width float32, shown bool) {
	s.mu.Lock()
	s.data.SidebarWidth, s.data.SidebarShown = width, &shown
	s.mu.Unlock()
	s.save()
}

// recent returns the repositories opened, the last first.
func (s *store) recent() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.data.Recent)
}

// addRecent puts a repository first among the recent ones, and reports
// whether that changed them.
func (s *store) addRecent(root string) bool {
	s.mu.Lock()
	if len(s.data.Recent) > 0 && s.data.Recent[0] == root {
		s.mu.Unlock()
		return false
	}
	recent := slices.DeleteFunc(slices.Clone(s.data.Recent), func(r string) bool { return r == root })
	recent = slices.Insert(recent, 0, root)
	s.data.Recent = recent[:min(len(recent), maxRecent)]
	s.mu.Unlock()
	s.save()
	return true
}

func (s *store) clearRecent() {
	s.mu.Lock()
	s.data.Recent = nil
	s.mu.Unlock()
	s.save()
}

func (s *store) save() {
	if s.path == "" {
		return
	}
	s.mu.Lock()
	data, err := json.Marshal(s.data)
	s.mu.Unlock()
	if err == nil {
		os.WriteFile(s.path, data, 0o644)
	}
}
