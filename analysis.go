package main

import (
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/godiff/internal/agent"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type analysisState struct {
	result       *agent.Analysis
	fingerprints map[string]string
	running      bool
	progress     string
	steps        []string
	started      time.Time
	err          string
	cancel       context.CancelFunc
	agent        string
	folded       bool
	allNotes     bool
	offered      bool
	checked      bool
	skippedCount int
	rulesPath    string
}

type aiNote struct {
	path     string
	side     side
	line     int
	text     string
	critical bool
}

var runAgent = agent.Run

func (w *window) analysisFor(src source) *analysisState {
	if w.analyses == nil {
		w.analyses = map[source]*analysisState{}
	}
	st := w.analyses[src]
	if st == nil {
		st = &analysisState{}
		w.analyses[src] = st
	}
	return st
}

func (w *window) analysisResult() *agent.Analysis {
	if st := w.analyses[w.source]; st != nil {
		return st.result
	}
	return nil
}

func (w *window) showSummary() bool {
	st := w.analyses[w.source]
	return st != nil && (st.result != nil || st.running || st.err != "" || st.offered)
}

func analysisKey(root string, src source) string {
	kind := map[sourceKind]string{
		sourceWorkingTree:  "worktree",
		sourceCommit:       "commit",
		sourceBranch:       "branch",
		sourceRange:        "range",
		sourcePull:         "pull",
		sourceMergeRequest: "mr",
		sourcePlan:         "plan",
	}[src.kind]
	sum := sha1.Sum([]byte(root + "\x00" + kind + ":" + src.ref))
	return hex.EncodeToString(sum[:])
}

func analysisPath(root string, src source) string {
	return filepath.Join(configDir(), "analyses", analysisKey(root, src)+".json")
}

type savedAnalysis struct {
	Analysis     *agent.Analysis   `json:"analysis"`
	Fingerprints map[string]string `json:"fingerprints"`
}

func (w *window) loadAnalysis(src source) {
	if w.repo == nil {
		return
	}
	st := w.analysisFor(src)
	if st.checked {
		return
	}
	st.checked = true
	p := analysisPath(w.repo.Root, src)
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var sa savedAnalysis
	if json.Unmarshal(data, &sa) == nil && sa.Analysis != nil {
		st.result = sa.Analysis
		st.fingerprints = sa.Fingerprints
		w.regroup()
		w.filesSig.Set(slices.Clone(w.files))
		w.analysisTick.Update(func(n int) int { return n + 1 })
	}
}

func (w *window) saveAnalysis(src source, an *agent.Analysis, fps map[string]string) {
	if w.repo == nil {
		return
	}
	p := analysisPath(w.repo.Root, src)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	if data, err := json.MarshalIndent(savedAnalysis{Analysis: an, Fingerprints: fps}, "", "  "); err == nil {
		os.WriteFile(p, data, 0o644)
	}
}

func (w *window) reviewWithAI() {
	if w.source.kind == sourcePlan {
		return
	}
	st := w.analysisFor(w.source)
	if st.result != nil || st.running {
		st.folded = false
		w.analysisTick.Update(func(n int) int { return n + 1 })
		return
	}
	w.runAnalysis()
}

func recordStep(steps *[]string, msg string) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	if n := len(*steps); n > 0 && (*steps)[n-1] == msg {
		return
	}
	*steps = append(*steps, msg)
	if len(*steps) > 6 {
		*steps = (*steps)[len(*steps)-6:]
	}
}

func formatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func (w *window) runAnalysis() {
	src := w.source
	st := w.analysisFor(src)
	if st.running {
		return
	}
	ag, ok := w.chosenAgent()
	if !ok {
		st.err = "No coding agent installed (claude, codex, opencode, or pi)."
		w.analysisTick.Update(func(n int) int { return n + 1 })
		return
	}
	files := w.filesSig.Peek()
	if len(files) == 0 {
		return
	}
	fps := map[string]string{}
	for _, f := range files {
		fps[f.Path] = f.Fingerprint
	}
	req := w.agentRequest(files)
	inc, skipped := agent.FilterFilesForAI(req.Files, w.settingsSnapshot().SkipNoiseFiles)
	req.Files = inc
	st.skippedCount = len(skipped)
	if w.repo != nil {
		_, st.rulesPath = agent.LoadRepoRules(w.repo.Root)
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.running = true
	st.offered = false
	st.err = ""
	st.progress = "Starting " + ag.Label + "…"
	st.steps = []string{st.progress}
	st.started = time.Now()
	st.cancel = cancel
	st.agent = ag.Label
	w.analysisTick.Update(func(n int) int { return n + 1 })

	c := w.ctx
	if c != nil {
		go func() {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					c.Post(func() {
						if st.running {
							w.analysisTick.Update(func(n int) int { return n + 1 })
						}
					})
				}
			}
		}()
	}
	go func() {
		defer cancel()
		an, err := runAgent(ctx, ag, req, func(msg string) {
			if c != nil {
				c.Post(func() {
					st.progress = msg
					recordStep(&st.steps, msg)
					w.analysisTick.Update(func(n int) int { return n + 1 })
				})
			}
		})
		done := func() {
			st.running = false
			st.cancel = nil
			if err != nil {
				if ctx.Err() == nil {
					st.err = err.Error()
				}
			} else {
				st.result = an
				st.fingerprints = fps
				w.saveAnalysis(src, an, fps)
				w.regroup()
				w.filesSig.Set(slices.Clone(w.files))
				for _, f := range w.files {
					if f.diffState != nil {
						w.populateAnnotations(f, f.diffState)
						f.diffState.Refresh()
					}
				}
			}
			w.analysisTick.Update(func(n int) int { return n + 1 })
		}
		if c != nil {
			c.Post(done)
		} else {
			done()
		}
	}()
}

func (w *window) stopAnalysis() {
	st := w.analysisFor(w.source)
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.running = false
	w.analysisTick.Update(func(n int) int { return n + 1 })
}

func (w *window) agentRequest(files []*fileState) agent.Request {
	req := agent.Request{
		Dir:      w.repo.Root,
		Checkout: w.source.kind == sourceWorkingTree || w.source.kind == sourceBranch,
		Model:    w.settingsSnapshot().AIModel,
	}
	if rules, _ := agent.LoadRepoRules(w.repo.Root); rules != "" {
		req.CustomPrompt = rules
	}
	if w.commit != nil {
		req.Title = w.commit.Subject
		req.Description = w.commit.Body
		req.Rev = w.commit.Hash
	}
	if w.pr != nil && w.pr.meta != nil {
		req.Title = w.pr.meta.Title
		req.Description = w.pr.meta.Body
		req.URL = w.pr.meta.HTMLURL
		req.Rev = w.pr.head
	}
	if w.mr != nil && w.mr.meta != nil {
		req.Title = w.mr.meta.Title
		req.Description = w.mr.meta.Description
		req.URL = w.mr.meta.WebURL
		req.Rev = w.mr.head
	}
	for _, f := range files {
		if f.Directory {
			continue
		}
		af := agent.File{
			Path:      f.Path,
			OldPath:   f.OldPath,
			Status:    byte(f.Status),
			Additions: f.Additions,
			Deletions: f.Deletions,
			Binary:    f.Binary,
			Generated: f.Generated,
		}
		if !f.Binary && !f.Generated && !f.TooLarge {
			af.Patch = formatFilePatch(f)
		}
		req.Files = append(req.Files, af)
	}
	return req
}

func formatFilePatch(f *fileState) string {
	var b strings.Builder
	for _, h := range f.Hunks {
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@ %s\n", h.OldStart, h.OldLines, h.NewStart, h.NewLines, h.Section)
		for _, l := range h.Lines {
			switch l.Kind {
			case 1: // Add
				b.WriteByte('+')
			case 2: // Del
				b.WriteByte('-')
			default:
				b.WriteByte(' ')
			}
			b.WriteString(l.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (w *window) rebuildAINotes() {
	w.notes = nil
	w.fileNotes = map[string][]agent.FileNote{}
	an := w.analysisResult()
	if an == nil {
		return
	}
	for _, g := range an.Groups {
		for _, fn := range g.FileNotes {
			w.fileNotes[fn.Path] = append(w.fileNotes[fn.Path], fn)
		}
		for _, n := range g.LineNotes {
			sd := sideNew
			if n.Side == "deletions" {
				sd = sideOld
			}
			w.notes = append(w.notes, &aiNote{
				path:     n.Path,
				side:     sd,
				line:     n.Line,
				text:     n.Text,
				critical: n.Critical,
			})
		}
	}
}

func (w *window) fileHasAINote(path string) bool {
	for _, n := range w.notes {
		if n.path == path {
			return true
		}
	}
	return false
}

func (w *window) nextNote(dir int) {
	if len(w.notes) == 0 {
		return
	}
	w.noteSel = (w.noteSel + dir + len(w.notes)) % len(w.notes)
	n := w.notes[w.noteSel]
	w.jumpToFileLine(n.path, n.line)
}

func (w *window) changedSince(st *analysisState) int {
	if st == nil || st.result == nil || len(st.fingerprints) == 0 {
		return 0
	}
	n := 0
	seen := map[string]bool{}
	for _, f := range w.files {
		if f.Directory {
			continue
		}
		seen[f.Path] = true
		if fp, ok := st.fingerprints[f.Path]; !ok || fp != f.Fingerprint {
			n++
		}
	}
	for p := range st.fingerprints {
		if !seen[p] {
			n++
		}
	}
	return n
}

func (w *window) summaryCard() {
	pal := paletteFor(ui.Current().Theme())
	st := w.analysisFor(w.source)

	ui.Column().Style(s.Padding(14, 16), s.Radius(cardRadius), s.Gap(8),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.3))).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Icon(iconSparkle).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent))
			ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
				ui.Text(w.t("ai.review_title")).Style(s.FontSize(14), s.FontWeight(s.Bold))
				if st.result != nil && st.result.Agent != "" {
					meta := st.result.Agent
					if st.result.Model != "" {
						meta += " · " + st.result.Model
					}
					if crit := st.result.Critical(); crit > 0 {
						meta += fmt.Sprintf(" · %d critical", crit)
					}
					if st.skippedCount > 0 {
						meta += fmt.Sprintf(" · skipped %d lock/gen", st.skippedCount)
					}
					if st.rulesPath != "" {
						meta += " · " + st.rulesPath
					}
					ui.Text(meta).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
			if st.running {
				ui.Spinner().Style(s.Width(14), s.Height(14))
				ui.Text(fmt.Sprintf("%s · %s", st.agent, st.progress)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Text(formatElapsed(timeNow().Sub(st.started))).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Button(w.t("wt.stop")).OnClick(w.stopAnalysis)
			} else {
				w.agentMenu()
				w.modelMenu()
				if st.result == nil {
					ui.PrimaryButton(w.t("toolbar.review_ai")).OnClick(w.runAnalysis)
				} else {
					ui.Button(w.t("ai.rerun")).OnClick(w.runAnalysis)
					if len(w.notes) > 0 {
						ui.Button(w.tf("ai.next_note", len(w.notes))).OnClick(func() { w.nextNote(1) })
					}
					ui.Button(func() string {
						if st.folded {
							return w.t("ai.expand")
						}
						return w.t("ai.fold")
					}).OnClick(func() {
						st.folded = !st.folded
						w.analysisTick.Update(func(n int) int { return n + 1 })
					})
				}
			}
		})
		if st.running && len(st.steps) > 1 {
			ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
				for _, step := range st.steps {
					ui.Text(step).Style(s.FontSize(11), s.Padding(2, 7), s.Radius(6),
						s.Background(pal.pill), s.TextColor(s.Palette.TextMuted))
				}
			})
		}
		if st.err != "" {
			ui.Text(st.err).Style(s.FontSize(12), s.TextColor(pal.delText))
		}
		if changed := w.changedSince(st); changed > 0 && !st.running {
			ui.Row().Style(s.Padding(6, 10), s.Radius(8), s.Gap(8), s.Align(s.Center), s.Background(pal.pill)).Children(func() {
				ui.Text(w.tf("ai.changed_since", plural(changed, "file"))).
					Style(s.FontSize(11), s.TextColor(pal.ref), s.Grow(1))
				ui.Button(w.t("ai.rerun")).OnClick(w.runAnalysis)
			})
		}
		if st.result != nil && !st.folded {
			markdown.View(st.result.OverallSummary, w.markdownOptions())
			if len(w.notes) > 0 {
				const previewCount = 4
				limit := len(w.notes)
				if !st.allNotes && limit > previewCount {
					limit = previewCount
				}
				ui.Column().Style(s.Gap(4), s.PaddingTop(4)).Children(func() {
					for i := 0; i < limit; i++ {
						n := w.notes[i]
						ui.Row().Style(s.Padding(5, 8), s.Radius(6), s.Gap(6), s.Align(s.Center),
							s.Background(pal.pill), s.Hover(s.Background(pal.hover))).OnClick(func() {
							w.jumpToFileLine(n.path, n.line)
						}).Children(func() {
							if n.critical {
								ui.Text(w.t("diff.critical")).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.Padding(1, 5), s.Radius(4),
									s.Background(pal.delBg), s.TextColor(pal.delText))
							}
							ui.Text(fmt.Sprintf("%s:%d", n.path, n.line)).
								Style(s.Font(w.codeFont()), s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
							ui.Text(firstNoteLine(n.text)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.NoWrap(true))
						})
					}
					if len(w.notes) > previewCount {
						lbl := fmt.Sprintf("Show %d more notes", len(w.notes)-previewCount)
						if st.allNotes {
							lbl = "Show fewer notes"
						}
						ui.Button(lbl).OnClick(func() {
							st.allNotes = !st.allNotes
							w.analysisTick.Update(func(n int) int { return n + 1 })
						})
					}
				})
			}
		}
	})
}

func firstNoteLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return s
}

func (w *window) aiNoteCard(n *aiNote) {
	pal := paletteFor(ui.Current().Theme())
	border := s.Palette.Accent.Alpha(0.35)
	if n.critical {
		border = pal.delBar.Alpha(0.45)
	}
	ui.Column().Style(s.Padding(8, 12), s.Radius(8), s.Gap(4),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(border)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(iconSparkle).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Accent))
			ui.Text(w.t("ai.note")).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
			if n.critical {
				ui.Text(w.t("diff.critical")).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(pal.delText))
			}
		})
		markdown.View(n.text, w.markdownOptions())
	})
}

var detectAgents bool

var agentsFound struct {
	mu            sync.Mutex
	list          []agent.Agent
	started, done bool
}

func installedAgents() ([]agent.Agent, bool) {
	agentsFound.mu.Lock()
	defer agentsFound.mu.Unlock()
	if !agentsFound.started && detectAgents {
		agentsFound.started = true
		go func() {
			list := agent.Installed()
			agentsFound.mu.Lock()
			agentsFound.list, agentsFound.done = list, true
			agentsFound.mu.Unlock()
			invalidateWindows()
		}()
	}
	return agentsFound.list, agentsFound.done
}

type agentModels struct {
	models    []agent.Model
	def       string
	err       error
	done      bool
	fetching  bool
	fetchedAt time.Time
}

var modelsFound struct {
	mu      sync.Mutex
	byAgent map[string]*agentModels
}

func modelsOf(a agent.Agent, dir string) agentModels {
	modelsFound.mu.Lock()
	defer modelsFound.mu.Unlock()
	if modelsFound.byAgent == nil {
		modelsFound.byAgent = map[string]*agentModels{}
	}
	list := modelsFound.byAgent[a.Name]
	if list == nil {
		list = &agentModels{}
		modelsFound.byAgent[a.Name] = list
	}
	if detectAgents && !list.fetching && (!list.done || time.Since(list.fetchedAt) > 5*time.Minute) {
		list.fetching = true
		go func() {
			models, def, err := agent.Models(context.Background(), a, dir)
			modelsFound.mu.Lock()
			list.models, list.def, list.err = models, def, err
			list.done, list.fetching, list.fetchedAt = true, false, time.Now()
			modelsFound.mu.Unlock()
			invalidateWindows()
		}()
	}
	return *list
}

func invalidateWindows() {
	windowsMu.Lock()
	ws := slices.Clone(windows)
	windowsMu.Unlock()
	for _, w := range ws {
		w.postUI(func() {
			w.analysisTick.Update(func(n int) int { return n + 1 })
			w.walkthroughTick.Update(func(n int) int { return n + 1 })
		})
	}
}

func (w *window) agentMenu() {
	installed, known := installedAgents()
	chosen := w.settingsSnapshot().AIAgent
	label := w.t("settings.ai_agent.auto")
	if a, ok := agent.ByName(chosen); ok {
		label = a.Label
	} else if len(installed) > 0 {
		label = installed[0].Label
	}
	ui.MenuButton(label, func(m *ui.Menu) {
		autoLabel := w.t("settings.ai_agent.auto")
		if len(installed) > 0 {
			autoLabel = w.t("settings.ai_agent.auto") + " (" + installed[0].Label + ")"
		}
		m.Item(autoLabel).Checked(w.settingsSnapshot().AIAgent == "").OnClick(func() {
			cfg.Update(func(s *Settings) { s.AIAgent, s.AIModel = "", "" })
		})
		m.Separator()
		for _, a := range agent.All {
			ag := a
			missing := known && !slices.Contains(installed, ag)
			item := ag.Label
			if missing {
				item += " (not installed)"
			}
			m.Item(item).Checked(w.settingsSnapshot().AIAgent == ag.Name).Disabled(missing).OnClick(func() {
				cfg.Update(func(s *Settings) { s.AIAgent, s.AIModel = ag.Name, "" })
			})
		}
	}).Tooltip(w.t("ai.choose_agent"))
}

func (w *window) modelMenu() {
	a, ok := w.chosenAgent()
	if !ok {
		return
	}
	dir := ""
	if w.repo != nil {
		dir = w.repo.Root
	}
	list := modelsOf(a, dir)
	chosen := w.settingsSnapshot().AIModel
	label := "Default Model"
	if chosen != "" {
		label = modelName(chosen, list.models)
	}
	setModel := func(id string) { cfg.Update(func(s *Settings) { s.AIModel = id }) }
	ui.MenuButton(label, func(m *ui.Menu) {
		def := "Default"
		if list.def != "" {
			def += " (" + list.def + ")"
		}
		m.Item(def).Checked(chosen == "").OnClick(func() { setModel("") })
		m.Separator()
		if chosen != "" && !slices.ContainsFunc(list.models, func(md agent.Model) bool { return md.ID == chosen }) {
			m.Item(chosen).Checked(true)
		}
		switch {
		case !list.done:
			m.Item(w.t("ai.loading_models")).Disabled(true)
			return
		case list.err != nil:
			msg := firstNoteLine(list.err.Error())
			if len(msg) > 80 {
				msg = msg[:80] + "…"
			}
			m.Item(msg).Disabled(true)
			return
		}
		modelItems(m, list.models, func(m *ui.Menu, lbl, id string) {
			modelID := id
			m.Item(lbl).Checked(chosen == modelID).OnClick(func() { setModel(modelID) })
		})
	}).Tooltip("Model: " + cmp.Or(chosen, cmp.Or(list.def, a.Label+"'s default")))
}

func modelName(id string, models []agent.Model) string {
	name := id
	if i := slices.IndexFunc(models, func(md agent.Model) bool { return md.ID == id }); i >= 0 {
		name = models[i].Label
	}
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	return name
}

func modelItems(m *ui.Menu, models []agent.Model, item func(m *ui.Menu, label, id string)) {
	vendor := func(md agent.Model) string {
		if v, _, ok := strings.Cut(md.Label, "/"); ok {
			return v
		}
		return ""
	}
	for _, p := range groupModels(models, func(md agent.Model) string { return md.Provider }) {
		if p.key == "" {
			for _, md := range p.models {
				item(m, md.Label, md.ID)
			}
			continue
		}
		m.Submenu(p.key, func(m *ui.Menu) {
			for _, v := range groupModels(p.models, vendor) {
				if v.key == "" {
					for _, md := range v.models {
						item(m, md.Label, md.ID)
					}
					continue
				}
				m.Submenu(v.key, func(m *ui.Menu) {
					for _, md := range v.models {
						item(m, strings.TrimPrefix(md.Label, v.key+"/"), md.ID)
					}
				})
			}
		})
	}
}

type modelGroup struct {
	key    string
	models []agent.Model
}

func groupModels(models []agent.Model, key func(agent.Model) string) []modelGroup {
	var groups []modelGroup
	at := map[string]int{}
	for _, md := range models {
		k := key(md)
		i, ok := at[k]
		if !ok {
			i = len(groups)
			at[k] = i
			groups = append(groups, modelGroup{key: k})
		}
		groups[i].models = append(groups[i].models, md)
	}
	return groups
}
