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

// fileFiltersActive reports whether a file filter or a find query hides
// files, so that empty states can offer a way out.
func (w *window) fileFiltersActive() bool {
	if strings.TrimSpace(w.filter.Get()) != "" {
		return true
	}
	return w.finding != nil && w.finding.Get() && strings.TrimSpace(w.query.Get()) != ""
}

// clearFileFilters drops the file filter and the find query.
func (w *window) clearFileFilters() {
	w.filter.Set("")
	w.query.Set("")
	if w.finding != nil {
		w.finding.Set(false)
	}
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
			rows = append(rows, treeRow{key: "sec:staged", name: w.tf("sidebar.staged", len(staged)), dir: true, file: -1, group: -1})
			if !w.closedDirs["sec:staged"] {
				rows = append(rows, buildSub(staged, "staged/", 1)...)
			}
		}
		if len(unstaged) > 0 {
			rows = append(rows, treeRow{key: "sec:unstaged", name: w.tf("sidebar.unstaged", len(unstaged)), dir: true, file: -1, group: -1})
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

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(pal.sidebarBg), s.PaddingTop(8)).Children(func() {
		ui.Dynamic(func() {
			if w.sourceSig.Get().kind == sourcePlan {
				w.fileTree(pal)
				return
			}
			switch w.tab.Get() {
			case 1:
				w.gitRefsTree(pal)
			case 2:
				w.pullsTab(pal)
			case 3:
				w.aiStudioSidebar(pal)
			default:
				w.fileTree(pal)
			}
		})
	})
}

func (w *window) fileTree(pal *palette) {
	c := ui.Current()
	roostSidebarHeader(pal, func() string { return w.t("tab.tree") }, func() string {
		n := len(w.filesSig.Get())
		if n == 0 {
			return ""
		}
		return fmt.Sprintf("%d", n)
	}, nil)
	filterEl := ui.TextInput(w.filter).Placeholder(func() string { return w.t("sidebar.filter_files") }).Label(func() string { return w.t("sidebar.filter_files") })
	// 切换页面后，等筛选框挂载并进入布局再聚焦。
	ui.Watch(w.filterFocusRequested.Get, func(requested, _ bool) {
		if requested {
			filterEl.AutoFocus()
			w.filterFocusRequested.Set(false)
		}
	})
	ui.Box().Style(s.Padding(0, 10, 6)).Children(func() {
		filterEl.Style(s.Width(s.Fill))
	})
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
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(16), s.Gap(8)).Children(func() {
			ui.Text(func() string {
				if w.fileFiltersActive() {
					return w.t("sidebar.no_matches")
				}
				return w.t("sidebar.no_files")
			}).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
			ui.Show(w.fileFiltersActive, func() {
				ui.Button(w.t("sidebar.clear_filters")).OnClick(w.clearFileFilters)
			}, nil)
		})
	}, func() {
		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.List(rows, func(r treeRow) string { return r.key }, func(r treeRow, lr ui.ListRow) {
			rowKey := r.key
			currentRow := func() treeRow {
				for _, item := range rows.Get() {
					if item.key == rowKey {
						return item
					}
				}
				return r
			}
			indent := float32(8 + r.depth*14)
			baseBar := s.Transparent
			if !r.dir {
				switch r.status {
				case diff.Added, diff.Untracked:
					baseBar = pal.addBar
				case diff.Deleted:
					baseBar = pal.delBar
				case diff.Renamed:
					baseBar = pal.violet
				case diff.Modified:
					baseBar = pal.ref.Alpha(0.75)
				}
			}
			rowEl := ui.Row().Style(
				s.Padding(5, 8, 5, indent),
				s.Gap(6),
				s.Radius(radiusMd),
				s.Align(s.Stretch),
				s.Background(func() s.Color {
					if lr.Selected() {
						return pal.rowSelected
					}
					return s.Transparent
				}),
				s.Hover(s.Background(pal.hover)),
			)
			if r.dir {
				rowEl = rowEl.Expanded(func() bool {
					_ = w.treeTick.Get()
					return !w.closedDirs[rowKey]
				})
			}
			filePath := ""
			if !r.dir && r.file >= 0 && r.file < len(w.files) {
				filePath = w.files[r.file].Path
			}
			rowEl.OnClick(func() {
				if r.dir {
					w.closedDirs[rowKey] = !w.closedDirs[rowKey]
					w.treeTick.Update(func(n int) int { return n + 1 })
					return
				}
				if filePath != "" {
					w.commitOpen.Set(false)
					w.jumpToFileLine(filePath, 0)
				}
			}).Children(func() {
				if r.dir {
					ui.Icon(func() *ui.SVG {
						_ = w.treeTick.Get()
						if w.closedDirs[rowKey] {
							return iconChevronRight
						}
						return iconChevronDown
					}).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.AlignSelf(s.Center))
					ui.Text(func() string { return currentRow().name }).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.AlignSelf(s.Center))
					ui.Show(func() bool { return currentRow().dirCount > 0 }, func() {
						ui.Text(func() string { return fmt.Sprintf("%d", currentRow().dirCount) }).Style(s.FontSize(fontMicro), s.Padding(1, 5), s.Radius(radiusSm),
							s.Background(pal.pill), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.AlignSelf(s.Center))
					}, nil)
					return
				}
				roostAccentBar(func() s.Color {
					if lr.Selected() {
						return s.Palette.Accent
					}
					return baseBar
				})
				f := w.files[r.file]
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center)).Children(func() {
					fileIcon(f, 14)
					ui.Text(func() string {
						if f.dirty != nil && f.dirty.Get() {
							return r.name + " •"
						}
						return r.name
					}).Style(
						s.FontSize(fontBody),
						s.SingleLine(true),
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
								return pal.inkPrimary
							}
							return s.Palette.Text
						}),
					)
					ui.Show(func() bool {
						_ = w.analysisTick.Get()
						return w.fileHasAINote(filePath)
					}, func() {
						ui.Box().Style(s.Width(6), s.Height(6), s.Radius(radiusXs), s.Background(s.Palette.Accent))
					}, nil)
					ui.Show(func() bool {
						_ = w.viewedTick.Get()
						return w.isViewed(f.File)
					}, func() {
						ui.Text("✓").Style(s.FontSize(fontSmall), s.FontWeight(s.Bold), s.TextColor(pal.viewed))
					}, nil)
					if r.status != 0 {
						sc := pal.muted
						switch r.status {
						case diff.Added, diff.Untracked:
							sc = pal.addText
						case diff.Deleted:
							sc = pal.delText
						case diff.Modified:
							sc = pal.ref
						case diff.Renamed:
							sc = pal.ref
						}
						ui.Text(statusLetter(r.status)).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.FontWeight(s.Semibold), s.TextColor(sc))
					}
					if r.addition > 0 {
						ui.Textf("+%d", r.addition).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.addText))
					}
					if r.deletion > 0 {
						ui.Textf("−%d", r.deletion).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.delText))
					}
				})
			})
		}).Select(w.treeSel).Label(func() string { return w.t("sidebar.changed_files_label") }).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 10, 0, 6)).TrackScroll(w.filesTreeScroll)
			w.backToTopButton(pal, w.filesTreeScroll, true)
		})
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
							ui.Text(label).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Grow(1))
							if a > 0 {
								ui.Textf("+%d", a).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.addText))
							}
							if d > 0 {
								ui.Textf("−%d", d).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.delText))
							}
						})
					}
					catRow(w.t("sidebar.prod"), prodA, prodD)
					catRow(w.t("sidebar.tests"), testA, testD)
					catRow(w.t("sidebar.other"), otherA, otherD)
				})
			}
			ui.Column().Style(s.Padding(8, 12, 12), s.Gap(8)).Children(func() {
				summary := w.tf("sidebar.total_files", w.fileCountLabel(len(files)), adds, dels)
				if viewed > 0 {
					summary = w.tf("sidebar.viewed_summary", viewed, len(files), adds, dels)
				}
				ui.Text(summary).
					Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				if src.kind == sourceWorkingTree && len(files) > 0 {
					ui.PrimaryButton(func() string {
						if w.commitOpen.Get() {
							return w.t("sidebar.back_to_diff")
						}
						return w.t("toolbar.commit")
					}).Style(s.Width(s.Fill)).OnClick(w.toggleCommit)
				}
			})
		})
	})
}

func (w *window) gitLogPane(pal *palette) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(pal.codeBg),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(pal.cardBorder),
	).Children(func() {
		ui.Column().Style(
			s.Padding(10, 12, 8),
			s.Gap(6),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(pal.cardBorder),
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.TextInput(w.historyFilter).Placeholder(func() string { return w.t("sidebar.filter_history") }).Label(func() string { return w.t("sidebar.filter_history") }).Style(s.Grow(1))
				ui.ButtonBase().Label(func() string { return w.t("git.reflog_btn") }).
					Style(
						s.Height(26),
						s.Padding(0, 9),
						s.Radius(radiusSm),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.NoShrink(true),
						s.BorderWidth(1),
						s.BorderColor(func() s.Color {
							if w.gitShowReflog.Get() {
								return s.Palette.Accent.Alpha(0.45)
							}
							return pal.cardBorder
						}),
						s.Background(func() s.Color {
							if w.gitShowReflog.Get() {
								return pal.rowSelected
							}
							return pal.headerBg
						}),
						s.Hover(s.Background(pal.hover)),
					).OnClick(func() {
					w.gitShowReflog.Update(func(v bool) bool { return !v })
				}).Children(func() {
					ui.Text(func() string { return w.t("git.reflog_btn") }).Style(
						s.FontSize(fontSmall),
						s.FontWeight(s.Semibold),
						s.TextColor(func() s.Color {
							if w.gitShowReflog.Get() {
								return s.Palette.Accent
							}
							return s.Palette.TextMuted
						}),
					)
				})
			})
			ui.Show(func() bool {
				return w.gitLogFilterRef.Get() != "" && !w.gitShowReflog.Get()
			}, func() {
				ui.Dynamic(func() {
					ref := w.gitLogFilterRef.Get()
					labelRef := ref
					if labelRef == "HEAD" {
						labelRef = w.t("git.head_branch")
					}
					branches := w.gitBranchesSig.Get()
					var matched *git.BranchInfo
					for _, b := range branches {
						if b.Name == ref {
							cp := b
							matched = &cp
							break
						}
					}
					miniBtn := func(lbl, tip string, primary bool, onClick func()) {
						bg := pal.headerBg
						bd := pal.cardBorder
						tc := s.Palette.Text
						hoverBg := pal.hover
						if primary {
							bg = s.Palette.Accent
							bd = s.Palette.Accent
							tc = s.Palette.AccentText
							hoverBg = s.Palette.Accent.Alpha(0.88)
						}
						btn := ui.ButtonBase().Label(lbl).Style(
							s.Height(22), s.Padding(0, 8), s.Radius(radiusSm),
							s.BorderWidth(1), s.BorderColor(bd), s.Background(bg),
							s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
							s.Hover(s.Background(hoverBg)),
						).OnClick(onClick)
						if tip != "" {
							btn = btn.Tooltip(tip)
						}
						btn.Children(func() {
							ui.Text(lbl).Style(s.FontSize(fontSmall), s.FontWeight(s.Medium), s.TextColor(tc), s.SingleLine(true))
						})
					}
					chipIcon := iconBranch
					chipCol := s.Palette.Accent
					chipBg := s.Palette.Accent.Alpha(0.12)
					switch {
					case matched != nil && matched.Remote:
						chipIcon = iconCloud
						chipCol = pal.violet
						chipBg = pal.violet.Alpha(0.13)
					case matched != nil || ref == "HEAD":
						chipIcon = iconBranch
						chipCol = pal.addText
						chipBg = pal.addBg
					default:
						for _, tg := range w.gitTagsSig.Get() {
							if tg.Name == ref {
								chipIcon = iconTag
								chipCol = pal.ref
								chipBg = pal.ref.Alpha(0.14)
								break
							}
						}
					}
					ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Padding(2, 7), s.Radius(radiusSm),
							s.Background(chipBg), s.Shrink(1), s.MinWidth(0)).Children(func() {
							ui.Icon(chipIcon).Style(s.Width(11), s.Height(11), s.TextColor(chipCol), s.NoShrink(true))
							ui.Text(labelRef).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(chipCol), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
						})
						ui.Box().Style(s.Grow(1))
						if matched != nil && !matched.Current {
							br := *matched
							checkoutPlan := resolveBranchCheckout(br, branches)
							if checkoutPlan.kind != checkoutNone {
								miniBtn(w.checkoutCompactLabel(checkoutPlan), w.checkoutActionLabel(checkoutPlan, false), true, func() {
									w.checkoutBranchSafe(br.Name, br.Remote)
								})
							}
							miniBtn(w.t("git.diff_short"), w.t("git.compare_diff"), false, func() {
								w.setSource(source{kind: sourceBranch, ref: br.Name})
							})
						}
						miniBtn(w.t("git.clear_filter"), "", false, func() {
							w.setGitLogFilter("")
						})
					})
				})
			}, nil)

			ui.Show(func() bool {
				_ = w.gitCheckedTick.Get()
				return len(w.gitCheckedCommits) > 0 && !w.gitShowReflog.Get()
			}, func() {
				ui.Dynamic(func() {
					_ = w.gitCheckedTick.Get()
					hashes := w.selectedGitCommitHashes()
					if len(hashes) == 0 {
						return
					}
					ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(w.tf("git.selected_commits", len(hashes))).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold),
							s.TextColor(s.Palette.Accent), s.Padding(2, 7), s.Radius(radiusSm), s.Background(s.Palette.Accent.Alpha(0.12)))
						ui.Box().Style(s.Grow(1))
						ui.Button(w.t("git.clear_selection")).OnClick(func() {
							w.setCheckedCommits(map[string]bool{})
						})
					})
				})
			}, nil)
		})

		ui.Show(w.gitShowReflog, func() {
			ui.Row().Style(s.Padding(8, 12, 4), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Button(func() string { return w.t("git.back_commits") }).OnClick(func() {
					w.gitShowReflog.Set(false)
				})
			})
			w.gitReflogList(pal)
		}, func() {
			w.gitCommitGraphList(pal)
		})
	})
}

func (w *window) gitCommitGraphList(pal *palette) {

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

	histSel := w.histSelSig
	graphMemo := ui.NewMemoFunc(func() map[string]git.GraphRow {
		commits := filtered.Get()
		rows := git.ComputeGraph(commits)
		m := make(map[string]git.GraphRow, len(commits))
		for i, cm := range commits {
			if i < len(rows) {
				m[cm.Hash] = rows[i]
			}
		}
		return m
	}, nil)

	records := ui.NewMemoFunc(func() map[string][2]*aiSessionRuntime {
		_ = w.aiTick.Get()
		index := make(map[string][2]*aiSessionRuntime)
		for _, rt := range w.listAISessions() {
			if rt.session.SourceKind != sourceCommit {
				continue
			}
			versions := index[rt.session.SourceRef]
			for mode := 0; mode < 2; mode++ {
				if rt.hasMode(mode) && versions[mode] == nil {
					versions[mode] = rt
				}
			}
			index[rt.session.SourceRef] = versions
		}
		return index
	}, nil)
	laneColors := pal.laneColors()

	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.List(filtered, func(cm git.Commit) string { return cm.Hash }, func(cm git.Commit, lr ui.ListRow) {
		isCurrent := func() bool {
			src := w.sourceSig.Get()
			if src.kind == sourceCommit {
				return src.ref == cm.Hash
			}
			if src.kind == sourceCommits {
				return strings.Contains(src.ref, cm.Hash)
			}
			return false
		}
		grow := graphMemo.Peek()[cm.Hash]
		laneW := float32(max(1, grow.NumLanes))*12 + 4
		if laneW > 52 {
			laneW = 52
		}
		commitItem := cm
		ui.Row().Style(
			s.Padding(0, 8, 0, 6),
			s.Gap(6),
			s.Radius(radiusMd),
			s.Align(s.Stretch),
			s.Background(func() s.Color {
				if isCurrent() || lr.Selected() {
					return pal.rowSelected
				}
				return s.Transparent
			}),
			s.Hover(s.Background(pal.hover)),
		).Children(func() {
			roostAccentBar(func() s.Color {
				if isCurrent() || lr.Selected() {
					return s.Palette.Accent
				}
				return s.Transparent
			})
			// Multi-select checkbox
			ui.Box().Style(s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				checked := func() bool {
					_ = w.gitCheckedTick.Get()
					return w.gitCheckedCommits[commitItem.Hash]
				}
				ui.ButtonBase().Label(func() string { return w.tf("sidebar.select_commit", commitItem.Short) }).
					Style(
						s.Width(14), s.Height(14), s.Radius(radiusXs),
						s.BorderWidth(1),
						s.BorderColor(func() s.Color {
							if checked() {
								return s.Palette.Accent
							}
							return pal.cardBorder
						}),
						s.Background(func() s.Color {
							if checked() {
								return s.Palette.Accent
							}
							return pal.headerBg
						}),
						s.Align(s.Center), s.Justify(s.Center),
					).
					OnClick(func() {
						w.toggleCheckedCommit(commitItem.Hash)
					}).
					Children(func() {
						ui.Show(checked, func() {
							ui.Icon(iconCheck).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.AccentText))
						}, nil)
					})
			})
			// Seamless IDEA-style Commit Graph column
			ui.Box().Style(s.Width(laneW), s.Height(s.Fill), s.MinHeight(42), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
				cy := r.Y + r.H/2
				for _, ed := range grow.Edges {
					col := laneColors[ed.Color%len(laneColors)]
					x1 := r.X + 6 + float32(ed.FromCol)*12
					x2 := r.X + 6 + float32(ed.ToCol)*12
					if x1 > r.X+r.W-2 || x2 > r.X+r.W-2 {
						continue
					}
					if ed.FromCol != grow.Column {
						p.Line(x1, r.Y, x1, cy, 1.5, col.Alpha(0.65))
					}
					p.Line(x1, cy, x2, r.Y+r.H, 1.5, col.Alpha(0.65))
				}
				nodeCol := laneColors[grow.Color%len(laneColors)]
				cx := r.X + 6 + float32(grow.Column)*12
				if cx <= r.X+r.W-2 {
					if grow.HasIncoming {
						p.Line(cx, r.Y, cx, cy, 1.5, nodeCol.Alpha(0.65))
					}
					p.Fill(ui.Rect{X: cx - 3.5, Y: cy - 3.5, W: 7, H: 7}, nodeCol, 3.5)
				}
			})

			ui.ButtonBase().Label(commitItem.Subject).Style(s.Grow(1), s.MinWidth(0), s.Padding(6, 0)).OnClick(func() {
				w.openSourceInWorkspace(source{kind: sourceCommit, ref: commitItem.Hash})
				w.gitAnalysisPane.Set(0)
			}).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Text(commitItem.Subject).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0),
							s.TextColor(func() s.Color {
								if isCurrent() || lr.Selected() {
									return s.Palette.Accent
								}
								return s.Palette.Text
							}))
						ui.Text(func() string { return formatShortDate(commitItem.Time) }).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					})
					ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center)).Children(func() {
						ui.Text(commitItem.Short).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(pal.ref), s.NoShrink(true))
						ui.Text(commitItem.Author).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
						ui.Dynamic(func() {
							for mode, rt := range records.Get()[commitItem.Hash] {
								if rt == nil {
									continue
								}
								label := w.t("ai.badge_review")
								if mode == aiModeWalkthrough {
									label = w.t("ai.badge_walkthrough")
								}
								label += " · " + w.recordStatus(rt, mode)
								ui.ButtonBase().Label(label).OnClick(func() { w.openHistoryRecord(rt, mode) }).Children(func() {
									ui.Text(label).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.Accent))
								})
							}
						})
						if commitItem.Refs != "" {
							var cleaned []string
							for _, rawRef := range strings.Split(commitItem.Refs, ",") {
								r := strings.TrimSpace(rawRef)
								if r == "" || r == "HEAD" {
									continue
								}
								cleaned = append(cleaned, r)
							}
							shown := 0
							for _, r := range cleaned {
								col := s.Palette.Accent
								bg := s.Palette.Accent.Alpha(0.12)
								if strings.HasPrefix(r, "HEAD -> ") {
									r = strings.TrimPrefix(r, "HEAD -> ")
									col = pal.addText
									bg = pal.addBg
								} else if strings.HasPrefix(r, "tag: ") {
									r = strings.TrimPrefix(r, "tag: ")
									col = pal.ref
									bg = pal.ref.Alpha(0.14)
								} else if strings.Contains(r, "/") {
									col = pal.purple
									bg = pal.purple.Alpha(0.14)
								}
								ui.Text(r).Style(s.FontSize(fontMicro), s.FontWeight(s.Semibold), s.Padding(1, 5), s.Radius(radiusXs),
									s.Background(bg), s.TextColor(col), s.SingleLine(true), s.MaxWidth(100))
								shown++
								if shown >= 2 {
									break
								}
							}
							if len(cleaned) > 2 {
								ui.Text(fmt.Sprintf("+%d", len(cleaned)-2)).Style(s.FontSize(fontMicro), s.FontWeight(s.Semibold),
									s.Padding(1, 4), s.Radius(radiusXs), s.Background(pal.pill), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							}
						}
					})
				})
			})

			ui.Box().Style(s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				w.commitActionsMenu(pal, commitItem)
			})
		})
	}).Select(histSel).Label(func() string { return w.t("sidebar.history_label") }).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12, 0, 6)).TrackScroll(w.gitHistoryScroll)
		w.backToTopButton(pal, w.gitHistoryScroll, true)
	})

	if w.historyMore {
		ui.Box().Style(s.Padding(8, 10)).Children(func() {
			ui.Button(func() string { return w.t("sidebar.load_more_commits") }).Style(s.Width(s.Fill)).OnClick(func() {
				w.historyLimit.Add(historyPage)
				go w.loadHistory()
			})
		})
	}
}
