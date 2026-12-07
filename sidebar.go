package main

import (
	"fmt"
	"strings"

	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	sidebarDefault = 292
	sidebarMin     = 220
	sidebarMax     = 640
)

type treeRow struct {
	key      string
	name     string
	dir      bool
	dirCount int
	depth    int
	file     int
	group    int
	section  diff.Section
	addition int
	deletion int
	status   diff.Status
}

func fuzzyMatch(text, query string) bool {
	if query == "" {
		return true
	}
	text, query = strings.ToLower(text), strings.ToLower(query)
	i := 0
	for _, r := range text {
		if i < len(query) && r == rune(query[i]) {
			i++
		}
	}
	return i >= len(query)
}

func (w *window) fileVisible(i int) bool {
	files := w.files
	if i < 0 || i >= len(files) {
		return false
	}
	f := files[i]
	if !w.hasContent(f) {
		return false
	}
	q := strings.TrimSpace(w.filter.Peek())
	if !fuzzyMatch(f.Path, q) {
		return false
	}
	if w.finding != nil && w.finding.Peek() {
		mq := strings.ToLower(strings.TrimSpace(w.query.Peek()))
		if mq != "" {
			return w.fileMatchesQuery(f, mq)
		}
	}
	return true
}

func (w *window) fileMatchesQuery(f *fileState, q string) bool {
	if strings.Contains(strings.ToLower(f.Path), q) || strings.Contains(strings.ToLower(f.OldPath), q) {
		return true
	}
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if strings.Contains(strings.ToLower(l.Text), q) {
				return true
			}
		}
	}
	return strings.Contains(strings.ToLower(w.fileNote(f)), q)
}

func (w *window) buildTreeRows() []treeRow {
	type dirNode struct {
		dirs  map[string]*dirNode
		order []string
		files map[string]int
	}
	newDir := func() *dirNode { return &dirNode{dirs: map[string]*dirNode{}, files: map[string]int{}} }

	buildSub := func(indices []int, prefix string, baseDepth int) []treeRow {
		root := newDir()
		for _, i := range indices {
			f := w.files[i]
			parts := strings.Split(f.Path, "/")
			d := root
			for _, p := range parts[:len(parts)-1] {
				next := d.dirs[p]
				if next == nil {
					next = newDir()
					d.dirs[p] = next
					d.order = append(d.order, "d"+p)
				}
				d = next
			}
			name := parts[len(parts)-1]
			d.files[name] = i
			d.order = append(d.order, "f"+name)
		}
		var out []treeRow
		var countFiles func(d *dirNode) int
		countFiles = func(d *dirNode) int {
			n := len(d.files)
			for _, sub := range d.dirs {
				n += countFiles(sub)
			}
			return n
		}
		var walk func(d *dirNode, path string, depth int)
		walk = func(d *dirNode, path string, depth int) {
			for _, o := range d.order {
				name := o[1:]
				if o[0] == 'f' {
					fi := d.files[name]
					f := w.files[fi]
					out = append(out, treeRow{
						key:      "f:" + prefix + f.key(),
						name:     name,
						depth:    depth,
						file:     fi,
						group:    -1,
						section:  f.Section,
						addition: f.Additions,
						deletion: f.Deletions,
						status:   f.Status,
					})
					continue
				}
				sub := d.dirs[name]
				label := name
				dir := path + name
				for len(sub.order) == 1 && sub.order[0][0] == 'd' {
					child := sub.order[0][1:]
					label += "/" + child
					dir += "/" + child
					sub = sub.dirs[child]
				}
				dkey := "d:" + prefix + dir
				out = append(out, treeRow{
					key:      dkey,
					name:     label,
					dir:      true,
					dirCount: countFiles(sub),
					depth:    depth,
					file:     -1,
					group:    -1,
				})
				if !w.closedDirs[dkey] {
					walk(sub, dir+"/", depth+1)
				}
			}
		}
		walk(root, "", baseDepth)
		return out
	}

	var visible []int
	for i := range w.files {
		if w.fileVisible(i) {
			visible = append(visible, i)
		}
	}
	if len(visible) == 0 {
		return nil
	}
	if len(w.groups) > 0 {
		var rows []treeRow
		for gi, g := range w.groups {
			var members []int
			for _, fi := range visible {
				if w.files[fi].group == gi {
					members = append(members, fi)
				}
			}
			if len(members) == 0 {
				continue
			}
			gkey := "g:" + g.key
			rows = append(rows, treeRow{
				key:   gkey,
				name:  g.label,
				dir:   true,
				depth: 0,
				file:  -1,
				group: gi,
			})
			if !w.closedDirs[gkey] {
				rows = append(rows, buildSub(members, g.key+"/", 1)...)
			}
		}
		return rows
	}

	if w.settingsSnapshot().SplitStagedUnstaged && w.source.kind == sourceWorkingTree {
		var staged, unstaged []int
		for _, fi := range visible {
			if w.files[fi].Section == diff.SectionStaged {
				staged = append(staged, fi)
			} else {
				unstaged = append(unstaged, fi)
			}
		}
		var rows []treeRow
		if len(staged) > 0 {
			rows = append(rows, treeRow{key: "sec:staged", name: fmt.Sprintf("Staged (%d)", len(staged)), dir: true, file: -1, group: -1})
			if !w.closedDirs["sec:staged"] {
				rows = append(rows, buildSub(staged, "staged/", 1)...)
			}
		}
		if len(unstaged) > 0 {
			rows = append(rows, treeRow{key: "sec:unstaged", name: fmt.Sprintf("Unstaged (%d)", len(unstaged)), dir: true, file: -1, group: -1})
			if !w.closedDirs["sec:unstaged"] {
				rows = append(rows, buildSub(unstaged, "unstaged/", 1)...)
			}
		}
		return rows
	}

	return buildSub(visible, "", 0)
}

func (w *window) sidebar() {
	c := ui.Current()
	t := c.Theme()
	pal := paletteFor(t)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface), s.PaddingTop(8)).Children(func() {
		ui.Dynamic(func() {
			if w.walkthroughMode.Get() && w.sourceSig.Get().kind != sourcePlan {
				w.walkthroughSidebar(pal)
				return
			}
			switch w.tab.Get() {
			case 1:
				w.historyTab(pal)
			case 2:
				w.pullsTab(pal)
			default:
				w.fileTree(pal)
			}
		})
	})
}

func (w *window) fileTree(pal *palette) {
	c := ui.Current()
	filterEl := ui.TextInput(w.filter).Placeholder("Filter files (⌘P)").Label("Filter files")
	ui.Box().Style(s.Padding(0, 10, 6)).Children(func() {
		filterEl.Style(s.Width(s.Fill))
	})
	ui.Shortcut(ui.Cmd, ui.KeyP, func() { filterEl.Focus() })
	w.groupControl(pal)

	rows := ui.NewMemoFunc(func() []treeRow {
		_ = w.filesSig.Get()
		_ = w.filter.Get()
		_ = w.query.Get()
		_ = w.finding.Get()
		_ = w.treeTick.Get()
		_ = w.groupPrefSig.Get()
		_ = w.settingsSig.Get()
		_ = w.viewedTick.Get()
		_ = w.analysisTick.Get()
		return w.buildTreeRows()
	}, nil)

	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(16)).Children(func() {
			ui.Text("No files").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	}, func() {
		ui.List(rows, func(r treeRow) string { return r.key }, func(r treeRow, lr ui.ListRow) {
			indent := float32(8 + r.depth*14)
			ui.Row().Style(
				s.Padding(5, 8, 5, indent),
				s.Gap(6),
				s.Radius(6),
				s.Align(s.Center),
				s.BorderWidth(0, 0, 0, 2.5),
				s.BorderColor(func() s.Color {
					if lr.Selected() {
						return s.Palette.Accent
					}
					return s.Transparent
				}),
				s.Background(func() s.Color {
					if lr.Selected() {
						return s.Palette.Accent.Alpha(0.14)
					}
					return s.Transparent
				}),
				s.Hover(s.Background(pal.hover)),
			).OnClick(func() {
				if r.dir {
					w.closedDirs[r.key] = !w.closedDirs[r.key]
					w.treeTick.Update(func(n int) int { return n + 1 })
					return
				}
				if r.file >= 0 && r.file < len(w.files) {
					w.commitOpen.Set(false)
					w.walkthroughMode.Set(false)
					w.jumpToFileLine(w.files[r.file].Path, 0)
				}
			}).Children(func() {
				if r.dir {
					ic := iconChevronDown
					if w.closedDirs[r.key] {
						ic = iconChevronRight
					}
					ui.Icon(ic).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					ui.Text(r.name).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true), s.Grow(1), s.MinWidth(0), s.Shrink(1))
					if r.dirCount > 0 {
						ui.Textf("%d", r.dirCount).Style(s.FontSize(10), s.Padding(1, 5), s.Radius(6),
							s.Background(pal.pill), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					}
					return
				}
				f := w.files[r.file]
				fileIcon(f, 14)
				ui.Text(func() string {
					if f.dirty != nil && f.dirty.Get() {
						return r.name + " •"
					}
					return r.name
				}).Style(
					s.FontSize(12),
					s.NoWrap(true),
					s.Grow(1),
					s.MinWidth(0),
					s.Shrink(1),
					s.FontWeight(func() s.Weight {
						if lr.Selected() {
							return s.Semibold
						}
						return s.Regular
					}),
					s.TextColor(func() s.Color {
						if lr.Selected() {
							return s.Palette.Accent
						}
						return s.Palette.Text
					}),
				)
				if w.fileHasAINote(f.Path) {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Accent))
				}
				if w.isViewed(f.File) {
					ui.Text("✓").Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(pal.viewed))
				}
				if r.status != 0 {
					sc := pal.muted
					switch r.status {
					case diff.Added, diff.Untracked:
						sc = pal.addText
					case diff.Deleted:
						sc = pal.delText
					case diff.Renamed:
						sc = pal.ref
					}
					ui.Text(string(r.status)).Style(s.Font(w.codeFont()), s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(sc))
				}
				if r.addition > 0 {
					ui.Textf("+%d", r.addition).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.addText))
				}
				if r.deletion > 0 {
					ui.Textf("−%d", r.deletion).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.delText))
				}
			})
		}).Select(w.treeSel).Label("Changed files").Style(s.Grow(1), s.Padding(0, 6))
	})

	// Footer: category breakdown + viewed progress bar + Commit button
	w.sidebarFooter(pal)
	_ = c
}

func (w *window) sidebarFooter(pal *palette) {
	ui.Dynamic(func() {
		files := w.filesSig.Get()
		src := w.sourceSig.Get()
		_ = w.viewedTick.Get()
		var prodA, prodD, testA, testD, otherA, otherD, adds, dels, viewed int
		for _, f := range files {
			adds += f.Additions
			dels += f.Deletions
			if w.isViewed(f.File) {
				viewed++
			}
			k := kinds[kindOf(f.File)].key
			switch k {
			case "code":
				prodA += f.Additions
				prodD += f.Deletions
			case "tests":
				testA += f.Additions
				testD += f.Deletions
			default:
				otherA += f.Additions
				otherD += f.Deletions
			}
		}
		ui.Column().Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.cardBorder)).Children(func() {
			if len(files) > 0 && viewed > 0 {
				filled := max(1, int(float32(viewed)*100/float32(len(files))))
				rest := max(0, 100-filled)
				ui.Row().Style(s.Width(s.Fill), s.Height(3), s.Background(pal.pill)).Children(func() {
					ui.Box().Style(s.Grow(float32(filled)), s.Height(3), s.Background(pal.viewed))
					if rest > 0 {
						ui.Box().Style(s.Grow(float32(rest)), s.Height(3))
					}
				})
			}
			if len(files) > 0 {
				ui.Column().Style(s.Padding(8, 12, 4), s.Gap(3)).Children(func() {
					catRow := func(label string, a, d int) {
						if a == 0 && d == 0 {
							return
						}
						ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
							if a > 0 {
								ui.Textf("+%d", a).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.addText))
							}
							if d > 0 {
								ui.Textf("−%d", d).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.delText))
							}
						})
					}
					catRow("Prod", prodA, prodD)
					catRow("Tests", testA, testD)
					catRow("Other", otherA, otherD)
				})
			}
			ui.Row().Style(s.Padding(6, 12, 10), s.Gap(8), s.Align(s.Center)).Children(func() {
				summary := fmt.Sprintf("Total: %s · +%d −%d", plural(len(files), "file"), adds, dels)
				if viewed > 0 {
					summary = fmt.Sprintf("%d/%d viewed · +%d −%d", viewed, len(files), adds, dels)
				}
				ui.Text(summary).
					Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.NoWrap(true))
				if src.kind == sourceWorkingTree && len(files) > 0 {
					ui.PrimaryButton(func() string {
						if w.commitOpen.Get() {
							return "Back to Diff"
						}
						return "Commit…"
					}).OnClick(w.toggleCommit)
				}
			})
		})
	})
}

func (w *window) historyTab(pal *palette) {
	ui.Box().Style(s.Padding(0, 10, 8)).Children(func() {
		ui.TextInput(w.historyFilter).Placeholder("Filter history…").Label("Filter history").Style(s.Width(s.Fill))
	})

	filtered := ui.NewMemoFunc(func() []git.Commit {
		commits := w.historySig.Get()
		q := strings.ToLower(strings.TrimSpace(w.historyFilter.Get()))
		if q == "" {
			return commits
		}
		var out []git.Commit
		for _, cm := range commits {
			if strings.Contains(strings.ToLower(cm.Subject), q) ||
				strings.Contains(strings.ToLower(cm.Author), q) ||
				strings.Contains(strings.ToLower(cm.Short), q) {
				out = append(out, cm)
			}
		}
		return out
	}, nil)

	histSel := ui.NewSignal("")

	ui.List(filtered, func(cm git.Commit) string { return cm.Hash }, func(cm git.Commit, lr ui.ListRow) {
		ui.Column().Style(
			s.Padding(6, 10),
			s.Gap(2),
			s.Radius(6),
			s.Background(func() s.Color {
				if lr.Selected() {
					return s.Palette.Accent
				}
				return s.Transparent
			}),
			s.Hover(s.Background(pal.hover)),
		).OnClick(func() {
			w.commitOpen.Set(false)
			w.setSource(source{kind: sourceCommit, ref: cm.Hash})
		}).Children(func() {
			ui.Text(cm.Subject).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true),
				s.TextColor(func() s.Color {
					if lr.Selected() {
						return s.Palette.AccentText
					}
					return s.Palette.Text
				}))
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Text(cm.Short).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.ref))
				ui.Text(cm.Author).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.NoWrap(true))
				ui.Text(relativeTime(cm.Time, timeNow())).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
	}).Select(histSel).Label("History").Style(s.Grow(1), s.Padding(0, 6))

	if w.historyMore {
		ui.Box().Style(s.Padding(8, 10)).Children(func() {
			ui.Button("Load More Commits").Style(s.Width(s.Fill)).OnClick(func() {
				w.historyLimit += historyPage
				go w.loadHistory()
			})
		})
	}
}
