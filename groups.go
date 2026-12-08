package main

import (
	"slices"
	"strings"

	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type groupMode uint8

const (
	groupAuto groupMode = iota
	groupNone
	groupKind
	groupAI
)

type fileGroup struct {
	key, label string
	summary    string
	critical   bool
	ai         bool
}

type kind struct{ key, label, summary string }

var kinds = []kind{
	{"docs", "Docs", "Documentation updates."},
	{"code", "Code", "Source changes."},
	{"tests", "Tests", "Test coverage for the change."},
	{"config", "Config", "Configuration changes."},
	{"deps", "Dependencies", "Dependency version changes."},
	{"generated", "Generated", "Generated or build output changes."},
	{"other", "Other", "Other changes that don't fit an existing category."},
}

func kindOf(f *diff.File) int {
	index := func(key string) int {
		return slices.IndexFunc(kinds, func(k kind) bool { return k.key == key })
	}
	if f.Directory {
		return index("generated")
	}
	if f.Binary {
		return index("other")
	}
	p := strings.ToLower(f.Path)
	parts := strings.Split(p, "/")
	base, dirs := parts[len(parts)-1], parts[:len(parts)-1]
	inDir := func(names ...string) bool {
		for _, d := range dirs {
			if slices.Contains(names, d) {
				return true
			}
		}
		return false
	}
	ext := ""
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		ext = base[i:]
	}
	switch {
	case ext == ".md" || ext == ".mdx" || ext == ".mdc" || ext == ".rst" || ext == ".adoc",
		inDir("docs"), strings.HasPrefix(base, "readme"):
		return index("docs")
	case strings.Contains(base, ".test.") || strings.Contains(base, ".spec."),
		inDir("__tests__", "test", "tests", "testdata"),
		strings.HasSuffix(base, "_test.go"), strings.HasSuffix(base, "_test.py"), strings.HasPrefix(base, "test_") && ext == ".py",
		strings.HasSuffix(base, "_spec.rb"):
		return index("tests")
	case len(dirs) == 0 && (strings.Contains(base, ".config.") || strings.HasPrefix(base, ".git") ||
		strings.HasPrefix(base, ".") && (strings.Contains(base, "rc") || strings.Contains(base, "rc."))),
		len(dirs) > 0 && dirs[0] == ".github",
		strings.HasPrefix(base, "tsconfig") && ext == ".json",
		base == "dockerfile", base == ".dockerignore", base == "makefile",
		strings.HasPrefix(base, "docker-compose") && (ext == ".yml" || ext == ".yaml"):
		return index("config")
	case slices.Contains([]string{"package.json", "pnpm-workspace.yaml", "cargo.toml", "go.mod", "gemfile", "requirements.txt"}, base):
		return index("deps")
	case f.Generated, inDir("dist"), ext == ".lock", strings.Contains(base, ".generated."):
		return index("generated")
	}
	return index("code")
}

func (w *window) grouping() groupMode {
	an := w.analysisResult()
	mode := w.groupPrefSig.Peek()
	if mode == groupAI && an == nil {
		mode = groupAuto
	}
	if mode != groupAuto {
		return mode
	}
	switch {
	case an != nil:
		return groupAI
	case w.source.kind == sourcePull || w.source.kind == sourceMergeRequest:
		return groupKind
	}
	return groupNone
}

func (w *window) chooseGrouping(mode groupMode) {
	if mode == groupAI && w.analysisResult() == nil {
		w.openAIForSource(w.currentTargetSource(), aiModeReview, false)
		return
	}
	w.groupPrefSig.Set(mode)
	w.regroup()
	w.filesSig.Set(slices.Clone(w.files))
	w.treeTick.Update(func(n int) int { return n + 1 })
}

func (w *window) regroup() {
	w.groups = nil
	for _, f := range w.files {
		f.group = -1
	}
	switch w.grouping() {
	case groupKind:
		used := make([]int, len(kinds))
		for i := range used {
			used[i] = -1
		}
		ranks := make([]int, len(w.files))
		for i, f := range w.files {
			ranks[i] = kindOf(f.File)
		}
		for k := range kinds {
			if slices.Contains(ranks, k) {
				used[k] = len(w.groups)
				w.groups = append(w.groups, fileGroup{key: kinds[k].key, label: kinds[k].label, summary: kinds[k].summary})
			}
		}
		for i, f := range w.files {
			f.group = used[ranks[i]]
		}
	case groupAI:
		an := w.analysisResult()
		if an == nil {
			return
		}
		byPath := map[string]int{}
		for gi, g := range an.Groups {
			w.groups = append(w.groups, fileGroup{key: g.Key, label: g.Label, summary: g.Summary, critical: g.Critical, ai: true})
			for _, p := range g.FilePaths {
				if _, ok := byPath[p]; !ok {
					byPath[p] = gi
				}
			}
		}
		rest := -1
		for _, f := range w.files {
			gi, ok := byPath[f.Path]
			if !ok && f.OldPath != f.Path {
				gi, ok = byPath[f.OldPath]
			}
			if !ok {
				if rest < 0 {
					rest = len(w.groups)
					w.groups = append(w.groups, fileGroup{key: "unreviewed", label: "Not in the review", summary: "Files that changed since the agent's review.", ai: true})
				}
				gi = rest
			}
			f.group = gi
		}
		count := make([]int, len(w.groups))
		for _, f := range w.files {
			count[f.group]++
		}
		remap := make([]int, len(w.groups))
		var kept []fileGroup
		for gi, g := range w.groups {
			remap[gi] = -1
			if count[gi] > 0 {
				remap[gi] = len(kept)
				kept = append(kept, g)
			}
		}
		w.groups = kept
		for _, f := range w.files {
			f.group = remap[f.group]
		}
	}
	slices.SortStableFunc(w.files, func(a, b *fileState) int {
		if a.group != b.group {
			return a.group - b.group
		}
		return git.ComparePaths(a.Path, b.Path)
	})
	w.rebuildAINotes()
}

func (w *window) groupControl(pal *palette) {
	ui.Dynamic(func() {
		_ = w.groupPrefSig.Get()
		_ = w.analysisTick.Get()
		cur := w.grouping()
		items := []struct {
			mode  groupMode
			label string
		}{
			{groupNone, w.t("sidebar.group.flat")},
			{groupKind, w.t("sidebar.group.kind")},
			{groupAI, w.t("sidebar.group.ai")},
		}
		ui.Row().Style(s.Padding(0, 10, 6), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Padding(2), s.Radius(8), s.Background(pal.pill), s.Gap(2), s.Grow(1)).Children(func() {
				for _, it := range items {
					m := it.mode
					active := cur == m
					seg := ui.ButtonBase().Label(it.label).
						Style(s.Grow(1), s.Padding(4, 8), s.Radius(6), s.Align(s.Center), s.Justify(s.Center)).
						OnClick(func() { w.chooseGrouping(m) })
					if active {
						seg.Style(
							s.Background(pal.headerBg),
							s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.12)}),
						)
					} else {
						seg.Style(s.Hover(s.Background(pal.hover)))
					}
					seg.Children(func() {
						col := s.Palette.TextMuted
						wt := s.Regular
						if active {
							col = s.Palette.Text
							wt = s.Semibold
						}
						ui.Text(it.label).Style(s.FontSize(11), s.FontWeight(wt), s.TextColor(col))
					})
				}
			})
		})
	})
}

func (w *window) groupHeaderCard(gi int, g fileGroup, members []int) {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 14), s.Radius(8), s.Gap(4),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(g.label).Style(s.FontSize(13), s.FontWeight(s.Bold), s.NoShrink(true))
			if g.critical {
				ui.Text(w.t("diff.critical")).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.Padding(1, 6), s.Radius(5),
					s.Background(pal.delBg), s.TextColor(pal.delText), s.NoShrink(true))
			}
			ui.Box().Style(s.Grow(1))
			ui.Dynamic(func() {
				_ = w.viewedTick.Get()
				viewed := 0
				for _, fi := range members {
					if fi >= 0 && fi < len(w.files) && w.isViewed(w.files[fi].File) {
						viewed++
					}
				}
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(w.tf("diff.group_viewed", viewed, len(members))).
						Tooltip(w.t("diff.viewed_tooltip")).
						Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					if len(members) > 0 {
						if viewed < len(members) {
							ui.Button(w.t("diff.mark_group_viewed")).OnClick(func() {
								w.setGroupViewed(members, true)
							})
						} else {
							ui.Button(w.t("diff.unmark_group_viewed")).OnClick(func() {
								w.setGroupViewed(members, false)
							})
						}
					}
				})
			})
		})
		if strings.TrimSpace(g.summary) != "" {
			ui.Text(g.summary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(s.Fill))
		}
	})
	_ = gi
}
