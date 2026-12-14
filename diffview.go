package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/godiff/internal/github"
	"github.com/egoist/godiff/internal/gitlab"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

func (w *window) codeFont() string {
	st := w.settingsSnapshot()
	if st.CodeFontFamily != "" {
		return st.CodeFontFamily + ", monospace"
	}
	return "SF Mono, Menlo, monospace"
}

func (w *window) codeSize() float32 { return float32(w.settingsSnapshot().CodeFontSize) }

func (w *window) ensureFileBuffers(f *fileState) {
	if f.oldBuf != nil && f.newBuf != nil {
		return
	}
	sample := f.newText
	if sample == "" {
		sample = f.oldText
	}
	lang := editor.LanguageForText(f.Path, sample)
	f.oldBuf = editor.NewBuffer(f.oldText)
	f.newBuf = editor.NewBuffer(f.newText)
	f.oldBuf.SetLanguage(lang)
	f.newBuf.SetLanguage(lang)
}

func (w *window) buildDiffState(f *fileState) *editor.DiffState {
	if f.Binary || f.Directory || f.TooLarge {
		return nil
	}
	w.ensureFileBuffers(f)
	st := w.settingsSnapshot()
	layout := editor.DiffSplit
	if st.DiffStyle == "unified" || f.oneSided() {
		layout = editor.DiffUnified
	}
	curTheme := ui.LightTheme()
	if w.ctx != nil {
		curTheme = w.ctx.Theme()
	}
	return w.mountDiffState(f, layout, st, editorThemeForSettings(curTheme, st))
}

func (w *window) mountDiffState(f *fileState, layout editor.DiffLayout, st Settings, theme *editor.Theme) *editor.DiffState {
	w.ensureFileBuffers(f)
	editable := w.isFileEditable(f)
	workingHunks := w.source.kind == sourceWorkingTree && w.repo != nil &&
		f.Status != diff.Untracked && f.Status != diff.Deleted && !f.Binary && !f.Directory
	d := &editor.DiffState{
		Old:             f.oldBuf,
		New:             f.newBuf,
		Layout:          layout,
		SplitPercent:    st.DiffSplitPercent,
		ExpandUnchanged: st.ExpandUnchanged || f.expandedUnchanged,
		Editable:        editable,
		HunkActions:     editable || workingHunks,
		LineSelection:   true,
		Wrap:            st.WordWrap,
		FitContent:      true,
		NoScrollbars:    true,
		Font:            editor.Font{Family: w.codeFont(), Size: float32(st.CodeFontSize)},
		Theme:           theme,
		ContextLines:    3,
		ExpansionLines:  100,
		OnLineSelection: func(r editor.DiffLineRange) {
			if f.selectedRange != nil {
				if r.End < r.Start {
					f.selectedRange.Set(nil)
				} else {
					cp := r
					f.selectedRange.Set(&cp)
				}
			}
		},
		OnGutterButton: func(r editor.DiffLineRange) {
			sd := sideNew
			if r.Side == editor.DiffOld {
				sd = sideOld
			}
			w.addComment(f.Path, sd, r.Start+1, r.End+1)
		},
	}
	if workingHunks {
		d.RenderHunkActions = func(bar ui.Element, a *editor.DiffHunkActions) {
			bar.Style(s.Direction(s.Horizontal), s.Gap(4)).Children(func() {
				if f.Section == diff.SectionStaged {
					ui.Button(w.tPeek("diff.unstage_hunk")).OnClick(func() { w.unstageHunk(f, a.Hunk) })
				} else {
					ui.Button(w.tPeek("diff.stage_hunk")).OnClick(func() { w.stageHunk(f, a.Hunk) })
					ui.Button(w.tPeek("diff.discard_hunk")).OnClick(func() {
						hunk := a.Hunk
						w.askGitConfirm(w.tPeek("diff.discard_hunk"), w.tf("diff.confirm_discard_hunk", f.Path), func() {
							w.discardHunk(f, hunk)
						})
					})
				}
			})
		}
	}
	lastPct := st.DiffSplitPercent
	d.OnView = func() {
		if d.Layout == editor.DiffSplit && d.SplitPercent > 0 && math.Abs(float64(d.SplitPercent-lastPct)) >= 0.5 {
			lastPct = d.SplitPercent
			w.syncSplitPercent(f, d.SplitPercent)
		}
	}
	d.RenderAnnotation = func(a editor.DiffAnnotation) {
		switch v := a.Key.(type) {
		case *comment:
			w.commentCard(v, f)
		case *github.Thread:
			w.threadCard(f, v)
		case *gitlab.Discussion:
			w.mrDiscussionCard(f, v)
		case *aiNote:
			w.aiNoteCard(v)
		case *conflictBlockAnnotation:
			w.conflictBlockCard(v)
		}
	}
	w.populateAnnotations(f, d)
	return d
}

func (f *fileState) oneSided() bool {
	switch f.Status {
	case diff.Added, diff.Untracked, diff.Deleted:
		return true
	}
	return false
}

func (w *window) syncFileAnnotations(path string) {
	for _, f := range w.files {
		if f.Path == path && f.diffState != nil {
			w.populateAnnotations(f, f.diffState)
			f.diffState.Refresh()
		}
	}
}

func estimateAnnotationHeight(minH float32, texts ...string) float32 {
	lines := 0
	for _, t := range texts {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		for _, l := range strings.Split(t, "\n") {
			lines += max(1, (len(l)+68)/69)
		}
	}
	h := minH + float32(max(0, lines-2))*18
	if h < minH {
		h = minH
	}
	if h > 420 {
		h = 420
	}
	return h
}

func (w *window) syncSplitPercent(source *fileState, pct float32) {
	if pct <= 0 || pct >= 100 {
		return
	}
	for _, f := range w.files {
		if f == source || f.diffState == nil || f.diffState.Layout != editor.DiffSplit {
			continue
		}
		if math.Abs(float64(f.diffState.SplitPercent-pct)) >= 0.5 {
			f.diffState.SplitPercent = pct
			f.diffState.Refresh()
		}
	}
	if math.Abs(float64(w.settingsSnapshot().DiffSplitPercent-pct)) >= 0.5 {
		cfg.Update(func(s *Settings) { s.DiffSplitPercent = pct })
	}
}

func (w *window) populateAnnotations(f *fileState, d *editor.DiffState) {
	if d == nil {
		return
	}
	anns := d.Annotations[:0]
	for _, cm := range w.comments {
		if cm.path != f.Path {
			continue
		}
		sd := editor.DiffNew
		if cm.side == sideOld {
			sd = editor.DiffOld
		}
		anns = append(anns, editor.DiffAnnotation{
			Side:   sd,
			Line:   max(0, cm.line-1),
			Height: estimateAnnotationHeight(116, cm.currentText()),
			Key:    cm,
		})
	}
	if w.pr != nil && w.pr.reviews != nil {
		for _, th := range w.pr.reviews.Threads {
			if th.Path != f.Path || th.Line <= 0 {
				continue
			}
			sd := editor.DiffNew
			if th.Side == "LEFT" {
				sd = editor.DiffOld
			}
			var texts []string
			for _, cm := range th.Comments {
				texts = append(texts, cm.Body)
			}
			base := float32(84 + len(th.Comments)*24)
			anns = append(anns, editor.DiffAnnotation{
				Side:   sd,
				Line:   max(0, th.Line-1),
				Height: estimateAnnotationHeight(base, texts...),
				Key:    th,
			})
		}
	}
	if w.mr != nil {
		for i := range w.mr.discussions {
			ds := &w.mr.discussions[i]
			if len(ds.Notes) == 0 || ds.Notes[0].Position == nil {
				continue
			}
			pos := ds.Notes[0].Position
			if pos.NewPath != f.Path && pos.OldPath != f.Path {
				continue
			}
			sd := editor.DiffNew
			ln := pos.NewLine
			if ln <= 0 && pos.OldLine > 0 {
				sd = editor.DiffOld
				ln = pos.OldLine
			}
			if ln <= 0 {
				continue
			}
			var texts []string
			for _, n := range ds.Notes {
				texts = append(texts, n.Body)
			}
			base := float32(84 + len(ds.Notes)*24)
			anns = append(anns, editor.DiffAnnotation{
				Side:   sd,
				Line:   ln - 1,
				Height: estimateAnnotationHeight(base, texts...),
				Key:    ds,
			})
		}
	}
	for _, n := range w.notes {
		if n.path != f.Path || n.line <= 0 {
			continue
		}
		sd := editor.DiffNew
		if n.side == sideOld {
			sd = editor.DiffOld
		}
		anns = append(anns, editor.DiffAnnotation{
			Side:   sd,
			Line:   n.line - 1,
			Height: estimateAnnotationHeight(76, n.text),
			Key:    n,
		})
	}
	if f.Status == diff.Conflict && w.repo != nil {
		txt := f.newText
		if d.New != nil {
			txt = d.New.String()
		}
		for _, blk := range findConflictBlocks(f.Path, txt) {
			anns = append(anns, editor.DiffAnnotation{
				Side:   editor.DiffNew,
				Line:   blk.StartLine,
				Height: 42,
				Key:    blk,
			})
		}
	}
	d.Annotations = anns
}

func (w *window) refreshAllDiffViews() {
	st := w.settingsSnapshot()
	theme := editorThemeForSettings(nil, st)
	if w.ctx != nil {
		theme = editorThemeForSettings(w.ctx.Theme(), st)
	}
	for _, f := range w.files {
		if f.diffState == nil {
			continue
		}
		f.diffState.Wrap = st.WordWrap
		f.diffState.ExpandUnchanged = st.ExpandUnchanged
		f.diffState.Theme = theme
		f.diffState.Font = editor.Font{Family: w.codeFont(), Size: float32(st.CodeFontSize)}
		f.diffState.Refresh()
	}
}

func (w *window) diffSurface() {
	c := ui.Current()
	pal := paletteFor(c.Theme())

	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(pal.appBg)).Children(func() {
		ui.Show(func() bool { return w.gitAnalysisPane.Get() == 0 }, func() {
			ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				var sv ui.Element
				ui.Box().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill)).Children(func() {
					sv = ui.ScrollView().Ref(&w.reviewEl)
					if w.reviewScroll != nil {
						sv.TrackScroll(w.reviewScroll)
					}
					sv.Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						ui.Dynamic(func() {
							if exp := w.expandedMD.Get(); exp != nil {
								w.expandedMarkdownSurface(exp)
								return
							}
							ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16, 36), s.Gap(12)).Children(func() {
								// One-time hint: working-tree files edit in place.
							ui.Show(func() bool {
								if w.settingsSig.Get().HideEditHint {
									return false
								}
								if w.sourceSig.Get().kind != sourceWorkingTree {
									return false
								}
								for _, f := range w.filesSig.Get() {
									if w.isFileEditable(f) {
										return true
									}
								}
								return false
							}, func() {
								ui.Dynamic(func() {
									ui.Row().Style(s.Padding(8, 12), s.Radius(radiusMd), s.Gap(8), s.Align(s.Center),
										s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
										ui.Icon(iconPencil).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent))
										ui.Text(func() string { return w.t("diff.edit_hint") }).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Grow(1))
										ui.Button(w.t("shortcuts.close")).OnClick(func() {
											cfg.Update(func(st *Settings) { st.HideEditHint = true })
										})
									})
								})
							}, nil)

							// Commit message / PR / MR / AI summary banners
							ui.Dynamic(func() {
								src := w.sourceSig.Get()
								cm := w.commitSig.Get()
								_ = w.pullTick.Get()
								_ = w.analysisTick.Get()

								if src.kind == sourceCommit && cm != nil {
									w.commitBanner(cm)
								}
								if src.kind == sourceCommits {
									w.multiCommitBanner(pal, w.commitsSig.Get())
								}
								if src.kind == sourceBranch && src.ref != "" {
									w.branchCompareBanner(pal, src.ref)
								}
								if src.kind == sourceStash && src.ref != "" {
									w.stashBanner(pal, src.ref)
								}
								if src.kind == sourcePull && w.pr != nil && w.pr.meta != nil {
									w.pullHeaderCard()
								}
								if src.kind == sourceMergeRequest && w.mr != nil && w.mr.meta != nil {
									w.mrHeaderCard()
								}
							})

							// File cards (grouped or flat)
							ui.Dynamic(func() {
								files := w.filesSig.Get()
								_ = w.groupPrefSig.Get()
								_ = w.viewedTick.Get()
								_ = w.query.Get()
								_ = w.finding.Get()
								_ = w.filter.Get()

								if len(files) == 0 {
									return
								}

								src := w.sourceSig.Get()
								if src.kind == sourceCommit || src.kind == sourceCommits || src.kind == sourceBranch || src.kind == sourceStash {
									visible := make([]*fileState, 0, len(files))
									for i, f := range files {
										if w.fileVisible(i) {
											visible = append(visible, f)
										}
									}
									w.changedFilesCard(pal, files, visible)
								}

								if len(w.groups) > 0 {
									for gi, g := range w.groups {
										var members []int
										for fi, f := range files {
											if f.group == gi && w.fileVisible(fi) {
												members = append(members, fi)
											}
										}
										if len(members) == 0 {
											continue
										}
										w.groupHeaderCard(gi, g, members)
										for _, fi := range members {
											w.fileCard(fi, files[fi])
										}
									}
									return
								}

								// Staged / Unstaged section headers when split mode is enabled.
								if w.settingsSnapshot().SplitStagedUnstaged && w.sourceSig.Peek().kind == sourceWorkingTree {
									var staged, unstaged []int
									for fi, f := range files {
										if !w.fileVisible(fi) {
											continue
										}
										if f.Section == diff.SectionStaged {
											staged = append(staged, fi)
										} else {
											unstaged = append(unstaged, fi)
										}
									}
									if len(staged) > 0 {
										w.sectionHeader(w.t("diff.staged_changes"), len(staged), pal.viewed)
										for _, fi := range staged {
											w.fileCard(fi, files[fi])
										}
									}
									if len(unstaged) > 0 {
										w.sectionHeader(w.t("diff.unstaged_changes"), len(unstaged), pal.ref)
										for _, fi := range unstaged {
											w.fileCard(fi, files[fi])
										}
									}
									return
								}

								for fi, f := range files {
									if w.fileVisible(fi) {
										w.fileCard(fi, f)
									}
								}
							})
						})
					})
				})
					w.backToTopButton(pal, w.reviewScroll, false)
				})
				w.scrollToPendingLocation(sv)
				w.reviewMinimap(pal)
			})
		}, func() {
			ui.Dynamic(func() {
				_ = w.aiTick.Get()
				_ = w.activeAISessionID.Get()
				_ = w.filesSig.Get()
				_ = w.loadingSig.Get()
				_ = w.loadErrSig.Get()
				pane := w.gitAnalysisPane.Get()
				rt := w.activeAISession()
				if rt == nil || rt.session.Source() != w.sourceSig.Get() {
					return
				}
				w.analysisRecordHeader(pal, rt, pane-1)
				if w.loadingSig.Get() {
					ui.Text(w.t("empty.loading_changes")).Style(s.Padding(8, 16), s.FontSize(fontSmall))
				}
				if err := w.loadErrSig.Get(); err != nil {
					ui.Row().Style(s.Padding(8, 16), s.Gap(8), s.Wrap(true)).Children(func() {
						ui.Text(w.t("ai.snapshot_unavailable")+" · "+err.Error()).Style(s.Grow(1), s.FontSize(fontSmall))
						ui.Button(w.t("empty.try_again")).OnClick(w.refresh)
					})
				}
				if pane == 1 {
					w.renderAIReviewView(pal, rt)
				} else {
					w.renderAIWalkthroughView(pal, rt)
				}
			})
		})
	})
}

func (w *window) reviewMinimap(pal *palette) {
	ui.Show(func() bool {
		return len(w.filesSig.Get()) > 0 && w.expandedMD.Get() == nil && w.reviewScroll != nil
	}, func() {
		var mini ui.Element
		mini = ui.Box().Style(
			s.Width(18),
			s.Height(s.Fill),
			s.NoShrink(true),
			s.Overflow(s.Clip),
			s.Background(pal.headerBg),
			s.BorderWidth(0, 0, 0, 1),
			s.BorderColor(pal.cardBorder),
		).Draw(func(p *ui.Painter, r ui.Rect) {
			pp := paintPaletteFor(p.Theme())
			files := w.filesSig.Peek()
			if len(files) == 0 || r.H <= 8 {
				return
			}
			type miniSeg struct {
				f      *fileState
				weight float32
			}
			var segs []miniSeg
			var totalWeight float32
			for i, f := range files {
				if !w.fileVisible(i) {
					continue
				}
				wt := float32(2)
				if f.collapsed == nil || !f.collapsed.Peek() {
					wt = float32(max(6, f.Additions+f.Deletions))
				}
				segs = append(segs, miniSeg{f: f, weight: wt})
				totalWeight += wt
			}
			if len(segs) == 0 || totalWeight <= 0 {
				return
			}

			y := r.Y + 4
			availH := r.H - 8
			gap := float32(1)
			if availH < float32(len(segs))*2 {
				gap = 0
			}
			usableH := max(1, availH-gap*float32(max(0, len(segs)-1)))

			for idx, sg := range segs {
				segH := usableH * sg.weight / totalWeight
				if segH < 1 {
					segH = 1
				}
				f := sg.f
				barX := r.X + 4
				barW := max(2, r.W-8)
				if f.Additions > 0 && f.Deletions > 0 {
					addH := segH * float32(f.Additions) / float32(f.Additions+f.Deletions)
					p.Fill(ui.Rect{X: barX, Y: y, W: barW, H: addH}, pp.addBar.Alpha(0.72), 1)
					p.Fill(ui.Rect{X: barX, Y: y + addH, W: barW, H: max(0.5, segH-addH)}, pp.delBar.Alpha(0.72), 1)
				} else if f.Additions > 0 {
					p.Fill(ui.Rect{X: barX, Y: y, W: barW, H: segH}, pp.addBar.Alpha(0.72), 1)
				} else if f.Deletions > 0 {
					p.Fill(ui.Rect{X: barX, Y: y, W: barW, H: segH}, pp.delBar.Alpha(0.72), 1)
				} else {
					p.Fill(ui.Rect{X: barX, Y: y, W: barW, H: segH}, pp.muted.Alpha(0.28), 1)
				}

				// Draw precise 3px marker ticks for AI notes within this file segment
				totalLines := max(1, len(f.newLines))
				for _, n := range w.notes {
					if n.path != f.Path {
						continue
					}
					ratio := float32(max(0, min(totalLines, n.line))) / float32(totalLines)
					ny := y + ratio*max(0, segH-3)
					col := pal.blue
					if n.critical {
						col = pp.delBar
					}
					p.Fill(ui.Rect{X: r.X + 2, Y: ny, W: r.W - 4, H: 3}, col, 1.5)
				}

				y += segH
				if idx < len(segs)-1 {
					y += gap
				}
			}

			if w.reviewScroll != nil {
				maxY := w.reviewScroll.MaxY()
				curY := w.reviewScroll.Y()
				if maxY > 0 {
					thumbH := max(22, min(r.H*0.6, r.H*r.H/(r.H+maxY)))
					thumbY := r.Y + (curY/maxY)*(r.H-thumbH)
					p.Fill(ui.Rect{X: r.X + 1, Y: thumbY, W: r.W - 2, H: thumbH}, pp.muted.Alpha(0.28), 3)
				}
			}
		}).OnPointer(func(ev ui.PointerEvent) {
			if (ev.Kind == ui.PointerPress || (ev.Kind == ui.PointerMove && ev.Button == 0)) && w.reviewScroll != nil {
				b := mini.Bounds()
				maxY := w.reviewScroll.MaxY()
				if b.H > 0 && maxY > 0 {
					thumbH := max(22, min(b.H*0.6, b.H*b.H/(b.H+maxY)))
					ratio := max(float32(0), min(float32(1), (ev.Y-thumbH/2)/max(1, b.H-thumbH)))
					w.reviewScroll.ScrollTo(0, ratio*maxY)
				}
			}
		})
		ui.Effect(func() {
			if w.reviewScroll != nil {
				_ = w.reviewScroll.Y()
				_ = w.reviewScroll.MaxY()
			}
			_ = w.filesSig.Get()
			_ = w.viewedTick.Get()
			_ = w.aiTick.Get()
			_ = w.filter.Get()
			_ = w.query.Get()
			_ = w.finding.Get()
			if mini.Valid() {
				mini.Repaint()
			}
		})
	}, nil)
}

func (w *window) expandedMarkdownSurface(f *fileState) {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.MaxWidth(960), s.Width(s.Fill), s.Margin(0, s.AutoMargin), s.Padding(18, 24, 40), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Padding(10, 14), s.Radius(radiusMd), s.Gap(8), s.Align(s.Center),
			s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
			ui.Button(w.t("diff.back_to_diff")).OnClick(func() { w.expandedMD.Set(nil) })
			fileIcon(f, 15)
			ui.Text(f.Path).Style(s.Font(w.codeFont()), s.FontSize(fontSubhead), s.FontWeight(s.Semibold), s.Grow(1), s.NoWrap(true))
			ui.Show(f.dirty, func() {
				ui.PrimaryButton(w.t("diff.save")).OnClick(func() { w.saveFile(f) })
			}, nil)
			ui.Button(w.t("diff.show_diff")).OnClick(func() {
				f.previewMD.Set(false)
				w.expandedMD.Set(nil)
			})
		})
		ui.Box().Style(s.Padding(22, 26), s.Radius(radiusMd),
			s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
			markdown.View(func() string {
				if f.diffState != nil && f.diffState.New != nil {
					f.diffState.New.Version()
					return f.diffState.New.String()
				}
				return f.newText
			}, w.markdownOptions())
		})
	})
}

func (w *window) sectionHeader(title string, count int, col s.Color) {
	ui.Row().Style(s.Padding(6, 4), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(radiusXs), s.Background(col))
		ui.Text(fmt.Sprintf("%s (%d)", title, count)).
			Style(s.FontSize(fontBody), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
	})
}

func (w *window) commitBanner(cm *git.Commit) {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Padding(14, 16), s.Radius(radiusLg), s.Gap(6),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(cm.Subject).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold), s.Grow(1))
			ui.Text(cm.Short).Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.Padding(2, 7), s.Radius(radiusSm),
				s.Background(pal.pill), s.TextColor(pal.ref))
			if w.repo != nil {
				w.commitActionsMenu(pal, *cm)
			}
		})
		ui.Text(func() string { return fmt.Sprintf("%s · %s", cm.Author, w.formatRelativeTime(cm.Time)) }).
			Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
		if cm.Body != "" {
			markdown.View(cm.Body, w.markdownOptions())
		}
	})
}

func (w *window) commitActionsMenu(pal *palette, cm git.Commit) {
	roostMoreMenu(pal, func() string { return w.t("sidebar.commit_actions") + " · " + cm.Short }, func(m *ui.Menu) {
		m.Item(w.tPeek("git.cherry_pick") + "…").OnClick(func() {
			w.askGitConfirm(w.tPeek("git.cherry_pick"), w.tf("git.confirm_cherry_pick", cm.Short), func() {
				w.runGitAction(w.tf("git.notice_cherry_picked", cm.Short), func() (string, error) {
					return w.repo.CherryPick(cm.Hash)
				})
			})
		})
		m.Item(w.tPeek("git.revert") + "…").OnClick(func() {
			w.askGitConfirm(w.tPeek("git.revert"), w.tf("git.confirm_revert", cm.Short), func() {
				w.runGitAction(w.tf("git.notice_reverted", cm.Short), func() (string, error) {
					return w.repo.RevertCommit(cm.Hash)
				})
			})
		})
		m.Separator()
		if cm.Hash == w.repo.HeadHash() {
			m.Item(w.tPeek("git.reword_commit") + "…").OnClick(func() {
				w.openRewordHeadDialog(cm)
			})
		}
		m.Item(w.tPeek("git.new_branch_from")).OnClick(func() {
			w.newBranchName.Set("")
			w.newBranchBase.Set(cm.Hash)
			w.newBranchOpen.Set(true)
		})
		m.Item(w.tPeek("git.new_tag_from")).OnClick(func() {
			w.newTagName.Set("")
			w.newTagRev.Set(cm.Hash)
			w.newTagMsg.Set("")
			w.newTagOpen.Set(true)
		})
		m.Separator()
		m.Item(w.tPeek("git.reset")).Danger().OnClick(func() {
			w.resetTargetRev.Set(cm.Hash)
			w.resetMode.Set(1)
			w.resetDialogOpen.Set(true)
		})
		m.Separator()
		m.Item(w.tPeek("sidebar.copy_sha")).OnClick(func() {
			if c := ui.Current(); c != nil {
				c.WriteClipboard(cm.Hash)
				c.Toast(w.tf("git.notice_copied", cm.Short))
			}
		})
	})
}

func (w *window) multiCommitBanner(pal *palette, commits []git.Commit) {
	ui.Column().Style(s.Padding(14, 16), s.Radius(radiusLg), s.Gap(8),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(iconCommit).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent), s.NoShrink(true))
			ui.Text(w.tf("git.multi_commits_title", len(commits))).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold), s.Grow(1))
			if canSquashCommitsFromHead(w.repo, commits) {
				cms := commits
				ui.Button(w.tf("git.squash_btn", len(cms))).OnClick(func() {
					w.openSquashDialog(cms)
				})
			}
		})
		if w.rangeNewSig.Peek() != "" {
			ui.Text(w.t("git.combined"))
		} else {
			ui.Text(w.t("git.selected_patches"))
		}
		if len(commits) > 0 {
			ui.Column().Style(s.Gap(3)).Children(func() {
				maxShow := min(5, len(commits))
				for _, cm := range commits[:maxShow] {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Text(cm.Short).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.ref), s.NoShrink(true))
						ui.Text(cm.Subject).Style(s.FontSize(fontBody), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						ui.Text(cm.Author).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					})
				}
				if len(commits) > maxShow {
					ui.Button(fmt.Sprintf("+%d", len(commits)-maxShow)).Menu(func(m *ui.Menu) {
						for _, cm := range commits[maxShow:] {
							m.Item(cm.Short + " · " + cm.Subject).Disabled(true)
						}
					})
				}
			})
		}
	})
}

func fileStatusLetter(st diff.Status, pal *palette) (string, s.Color) {
	switch st {
	case diff.Added, diff.Untracked:
		return statusLetter(st), pal.addText
	case diff.Deleted:
		return statusLetter(st), pal.delText
	default:
		return statusLetter(st), pal.ref
	}
}

func (w *window) changedFilesCard(pal *palette, files, visible []*fileState) {
	totalAdd, totalDel := 0, 0
	for _, f := range visible {
		totalAdd += f.Additions
		totalDel += f.Deletions
	}
	open := w.gitChangedFilesOpen.Get()
	treeMode := false
	if w.gitChangedFilesTree != nil {
		treeMode = w.gitChangedFilesTree.Get()
	}
	if w.treeTick != nil {
		_ = w.treeTick.Get() // directory rows expand/collapse through the shared tree tick
	}
	label := w.tf("diff.changed_files", len(visible))
	if len(visible) != len(files) {
		label = w.tf("diff.changed_files_filtered", len(visible), len(files))
	}
	ui.Column().Style(
		s.Width(s.Fill),
		s.Radius(radiusLg),
		s.Background(pal.codeBg),
		s.BorderWidth(1),
		s.BorderColor(pal.cardBorder),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center),
			s.Background(pal.headerBg)).Children(func() {
			ui.ButtonBase().Label(label).
				Style(s.Grow(1), s.MinWidth(0), s.Padding(2, 4), s.Radius(radiusSm), s.Hover(s.Background(pal.hover))).
				OnClick(func() { w.gitChangedFilesOpen.Update(func(v bool) bool { return !v }) }).
				Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start), s.Align(s.Center), s.Gap(6)).Children(func() {
						chev := iconChevronRight
						if open {
							chev = iconChevronDown
						}
						ui.Icon(chev).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						ui.Icon(iconTree).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Accent), s.NoShrink(true))
						ui.Text(label).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.SingleLine(true))
						if totalAdd > 0 || totalDel > 0 {
							ui.Row().Style(s.Gap(4), s.Padding(1, 6), s.Radius(radiusSm), s.Background(pal.pill)).Children(func() {
								if totalAdd > 0 {
									ui.Textf("+%d", totalAdd).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.FontWeight(s.Bold), s.TextColor(pal.addText))
								}
								if totalDel > 0 {
									ui.Textf("−%d", totalDel).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.FontWeight(s.Bold), s.TextColor(pal.delText))
								}
							})
						}
					})
				})
			// View toggle, styled like the sidebar grouping segmented
			// control: flat list or directory tree over the same files.
			ui.Row().Style(s.Padding(2), s.Radius(radiusSm), s.Background(pal.pill), s.Gap(2), s.NoShrink(true)).Children(func() {
				viewBtn := func(ic *ui.SVG, tree bool, btnLabel string) {
					active := treeMode == tree
					btn := ui.ButtonBase().Label(btnLabel).Tooltip(btnLabel).
						Style(s.Width(26), s.Height(22), s.Radius(radiusXs), s.Align(s.Center), s.Justify(s.Center)).
						OnClick(func() {
							if w.gitChangedFilesTree != nil {
								w.gitChangedFilesTree.Set(tree)
							}
						})
					if active {
						btn.Style(s.Background(pal.headerBg), s.Shadow(shadowThumb(pal)))
					} else {
						btn.Style(s.Hover(s.Background(pal.hover)))
					}
					btn.Children(func() {
						col := s.Palette.TextMuted
						if active {
							col = s.Palette.Text
						}
						ui.Icon(ic).Style(s.Width(13), s.Height(13), s.TextColor(col))
					})
				}
				viewBtn(iconList, false, w.t("diff.files_flat"))
				viewBtn(iconTree, true, w.t("diff.files_tree"))
			})
			// One toggle for both directions: it folds when anything is
			// expanded and unfolds when everything is folded. Its own
			// Dynamic subscribes to the files' collapsed signals so the
			// icon follows manual per-file toggles too.
			ui.Dynamic(func() {
				allCollapsed := len(visible) > 0
				for _, f := range visible {
					if f.collapsed == nil || !f.collapsed.Get() {
						allCollapsed = false
						break
					}
				}
				ic := iconFoldAll
				tip := w.t("diff.collapse_all")
				if allCollapsed {
					ic = iconExpand
					tip = w.t("diff.expand_all")
				}
				ui.ButtonBase().Label(tip).Tooltip(tip).Disabled(len(visible) == 0).
					Style(s.Width(26), s.Height(24), s.Radius(radiusSm), s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.Background(pal.hover))).
					OnClick(func() { w.setAllCollapsed(!allCollapsed) }).
					Children(func() {
						ui.Icon(ic).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
					})
			})
		})
		if open && len(visible) == 0 {
			ui.Row().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(w.t("sidebar.no_matches")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				ui.Button(w.t("sidebar.clear_filters")).OnClick(w.clearFileFilters)
			})
		} else if open {
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(220)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(4, 8, 8), s.Gap(1)).Children(func() {
					if treeMode {
						// Same rows as the sidebar file tree: compressed
						// directory chains, group headers, filters applied.
						for _, r := range w.buildTreeRows() {
							w.changedFileTreeRow(pal, r)
						}
					} else {
						for _, f := range visible {
							w.changedFileListRow(pal, f)
						}
					}
				})
			})
		}
	})
}

// changedFileBadges renders the right-hand +/- counts and viewed mark
// shared by both changed-files views.
func (w *window) changedFileBadges(pal *palette, f *fileState) {
	if f.Additions > 0 {
		ui.Textf("+%d", f.Additions).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(pal.addText), s.NoShrink(true))
	}
	if f.Deletions > 0 {
		ui.Textf("−%d", f.Deletions).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(pal.delText), s.NoShrink(true))
	}
	if w.isViewed(f.File) {
		ui.Icon(iconCheckCircle).Style(s.Width(12), s.Height(12), s.TextColor(pal.viewed), s.NoShrink(true))
	}
}

// changedFileListRow is one flat-list entry: status, muted dir prefix,
// bold file name, then the stats.
func (w *window) changedFileListRow(pal *palette, fileItem *fileState) {
	dir, base := splitDirBase(fileItem.Path)
	stCh, stCol := fileStatusLetter(fileItem.Status, pal)
	ui.ButtonBase().Label(fileItem.Path).Style(
		s.Width(s.Fill), s.Padding(4, 8), s.Radius(radiusSm),
		s.Hover(s.Background(pal.hover)),
	).OnClick(func() {
		w.jumpToFileLine(fileItem.Path, 0)
	}).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(stCh).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.FontWeight(s.Bold),
				s.Width(14), s.TextColor(stCol), s.NoShrink(true))
			fileIcon(fileItem, 13)
			if dir != "" {
				ui.Text(dir).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted),
					s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			}
			ui.Text(base).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.FontWeight(s.Semibold),
				s.SingleLine(true), s.NoShrink(true))
			ui.Box().Style(s.Grow(1))
			w.changedFileBadges(pal, fileItem)
		})
	})
}

// changedFileTreeRow renders one sidebar-tree row inside the card:
// directories toggle like the sidebar tree, files jump to their card.
func (w *window) changedFileTreeRow(pal *palette, r treeRow) {
	indent := float32(8 + r.depth*14)
	if r.dir {
		ui.ButtonBase().Label(r.name).Style(
			s.Width(s.Fill), s.Padding(4, 8, 4, indent), s.Radius(radiusSm),
			s.Hover(s.Background(pal.hover)),
		).OnClick(func() {
			if w.closedDirs == nil {
				w.closedDirs = map[string]bool{}
			}
			w.closedDirs[r.key] = !w.closedDirs[r.key]
			if w.treeTick != nil {
				w.treeTick.Update(func(n int) int { return n + 1 })
			}
		}).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				chev := iconChevronDown
				folder := iconFolderOpen
				if w.closedDirs[r.key] {
					chev = iconChevronRight
					folder = iconFolder
				}
				ui.Icon(chev).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Icon(folder).Style(s.Width(13), s.Height(13), s.TextColor(pal.muted), s.NoShrink(true))
				ui.Text(r.name).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text),
					s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.Shrink(1))
				if r.dirCount > 0 {
					ui.Textf("%d", r.dirCount).Style(s.FontSize(fontMicro), s.Padding(1, 5), s.Radius(radiusSm),
						s.Background(pal.pill), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				}
			})
		})
		return
	}
	if r.file < 0 || r.file >= len(w.files) {
		return
	}
	fileItem := w.files[r.file]
	_, base := splitDirBase(fileItem.Path)
	stCh, stCol := fileStatusLetter(fileItem.Status, pal)
	ui.ButtonBase().Label(fileItem.Path).Style(
		s.Width(s.Fill), s.Padding(4, 8, 4, indent), s.Radius(radiusSm),
		s.Hover(s.Background(pal.hover)),
	).OnClick(func() {
		w.jumpToFileLine(fileItem.Path, 0)
	}).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Box().Style(s.Width(12), s.NoShrink(true)) // chevron slot, aligns with directory rows
			fileIcon(fileItem, 13)
			ui.Text(base).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.FontWeight(s.Semibold),
				s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.Shrink(1))
			ui.Text(stCh).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.FontWeight(s.Bold),
				s.Width(14), s.TextColor(stCol), s.NoShrink(true))
			w.changedFileBadges(pal, fileItem)
		})
	})
}

func (w *window) fileCard(idx int, f *fileState) {
	pal := paletteFor(ui.Current().Theme())

	ui.Column().Ref(&f.cardEl).Style(
		s.Radius(radiusLg),
		s.Overflow(s.Clip),
		s.Background(pal.codeBg),
		s.BorderWidth(1),
		s.BorderColor(pal.cardBorder),
		s.Shadow(shadowCard(pal)),
	).Children(func() {
		w.fileHeader(idx, f)
		w.fileNotesBanner(f)
		if f.Status == diff.Conflict && w.repo != nil {
			blocks := findConflictBlocks(f.Path, f.newText)
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(8, 14),
				s.Gap(8),
				s.Align(s.Center),
				s.Background(pal.delBg),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(pal.delText.Alpha(0.25)),
			).Children(func() {
				ui.Icon(iconAlert).Style(s.Width(14), s.Height(14), s.TextColor(pal.delText))
				title := w.t("diff.merge_conflict")
				if len(blocks) > 0 {
					title = w.tf("diff.merge_conflict_blocks", len(blocks))
				}
				ui.Text(title).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.TextColor(pal.delText), s.Grow(1))
				ui.Button(w.t("git.accept_ours")).OnClick(func() {
					w.runGitAction("Accepted ours for "+f.Path, func() (string, error) {
						return "", w.repo.ResolveConflictFile(f.Path, "ours")
					})
				})
				ui.Button(w.t("git.accept_theirs")).OnClick(func() {
					w.runGitAction("Accepted theirs for "+f.Path, func() (string, error) {
						return "", w.repo.ResolveConflictFile(f.Path, "theirs")
					})
				})
				ui.Button(w.t("git.accept_both")).OnClick(func() {
					w.runGitAction("Accepted both for "+f.Path, func() (string, error) {
						return "", w.repo.ResolveConflictFile(f.Path, "both")
					})
				})
			})
		}
		ui.Show(func() bool { return !f.collapsed.Get() }, func() {
			w.fileBody(f)
		}, nil)
	})
}

func (w *window) fileNotesBanner(f *fileState) {
	ui.Dynamic(func() {
		_ = w.analysisTick.Get()
		notes := w.fileNotes[f.Path]
		if len(notes) == 0 {
			return
		}
		pal := paletteFor(ui.Current().Theme())
		ui.Column().Style(s.Padding(8, 12), s.Gap(6), s.Background(s.Palette.Accent.Alpha(0.06)),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.cardBorder)).Children(func() {
			for _, fn := range notes {
				ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
					ui.Icon(iconSparkle).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Accent), s.MarginTop(2), s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
						if fn.Critical {
							ui.Text(w.t("diff.critical")).Style(s.FontSize(fontMicro), s.FontWeight(s.Semibold), s.Padding(1, 5), s.Radius(radiusXs),
								s.Background(pal.delBg), s.TextColor(pal.delText))
						}
						markdown.View(fn.Text, w.markdownOptions())
					})
				})
			}
		})
	})
}

func splitDirBase(p string) (dir, base string) {
	i := strings.LastIndexByte(p, '/')
	if i < 0 {
		return "", p
	}
	return p[:i+1], p[i+1:]
}

func (w *window) fileHeader(idx int, f *fileState) {
	pal := paletteFor(ui.Current().Theme())
	dir, base := splitDirBase(f.Path)
	ui.Row().Style(s.Padding(8, 12), s.Gap(8), s.Align(s.Center),
		s.Background(pal.headerBg), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.cardBorder)).Children(func() {
		if f.Section == diff.SectionStaged {
			ui.Box().Style(s.Width(3), s.Height(16), s.Radius(radiusXs), s.Background(pal.viewed), s.NoShrink(true))
		} else if f.Section == diff.SectionUnstaged {
			ui.Box().Style(s.Width(3), s.Height(16), s.Radius(radiusXs), s.Background(pal.ref), s.NoShrink(true))
		}
		// Collapse toggle
		ui.ButtonBase().Label(func() string { return w.t("diff.toggle_file") }).Style(s.Padding(2, 4), s.Radius(radiusSm), s.Hover(s.Background(pal.hover))).
			OnClick(func() { f.collapsed.Update(func(v bool) bool { return !v }) }).Children(func() {
			ui.Icon(func() *ui.SVG {
				if f.collapsed.Get() {
					return iconChevronRight
				}
				return iconChevronDown
			}).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
		})

		fileIcon(f, 15)

		// File path (muted dir + bold filename + rename pill) + dirty indicator
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Shrink(1), s.Align(s.Center), s.Gap(6)).Children(func() {
			if dir != "" {
				ui.Text(dir).Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			}
			ui.Text(func() string {
				if f.dirty.Get() {
					return base + " •"
				}
				return base
			}).Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.FontWeight(s.Bold), s.NoWrap(true), s.NoShrink(true))
			if f.OldPath != "" && f.OldPath != f.Path {
				ui.Text(w.tf("diff.from_old", f.OldPath)).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.Padding(1, 6), s.Radius(radiusSm),
					s.Background(pal.pill), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			}
		})

		// Staged / Unstaged badge & Stage/Unstage button
		if f.Section == diff.SectionStaged {
			ui.Text(w.t("diff.staged_badge")).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.Padding(2, 6), s.Radius(radiusSm),
				s.Background(pal.viewed.Alpha(0.14)), s.TextColor(pal.viewed))
			ui.Button(w.t("diff.unstage")).OnClick(func() { w.unstageFile(f) })
		} else if f.Section == diff.SectionUnstaged {
			ui.Text(w.t("diff.unstaged_badge")).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.Padding(2, 6), s.Radius(radiusSm),
				s.Background(pal.ref.Alpha(0.14)), s.TextColor(pal.ref))
			ui.Button(w.t("diff.stage")).OnClick(func() { w.stageFile(f) })
		}

		// Save button when edited in-place
		ui.Show(f.dirty, func() {
			ui.PrimaryButton(w.t("diff.save")).OnClick(func() { w.saveFile(f) })
		}, nil)

		// Multi-line selection actions (Comment, Ask AI, Stage/Unstage/Discard lines)
		if f.selectedRange != nil {
			clearSel := func() {
				f.selectedRange.Set(nil)
				if f.diffState != nil {
					f.diffState.SetSelectedLines(editor.DiffLineRange{}, false)
				}
			}
			canLinePatch := w.source.kind == sourceWorkingTree && w.repo != nil &&
				f.Status != diff.Untracked && f.Status != diff.Deleted && !f.Binary && !f.Directory
			ui.Show(func() bool { return f.selectedRange.Get() != nil }, func() {
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Button(func() string {
						r := f.selectedRange.Get()
						if r == nil {
							return ""
						}
						if r.Start == r.End {
							return w.tf("diff.comment_line", r.Start+1)
						}
						return w.tf("diff.comment_lines", r.Start+1, r.End+1)
					}).OnClick(func() {
						r := f.selectedRange.Peek()
						if r == nil {
							return
						}
						sd := sideNew
						if r.Side == editor.DiffOld {
							sd = sideOld
						}
						w.addComment(f.Path, sd, r.Start+1, r.End+1)
						clearSel()
					})
					ui.Button(func() string { return w.t("diff.ask_ai") }).OnClick(func() {
						r := f.selectedRange.Peek()
						if r == nil {
							return
						}
						sd := sideNew
						if r.Side == editor.DiffOld {
							sd = sideOld
						}
						w.openAskAISelection(f, sd, r.Start+1, r.End+1)
					})
					if canLinePatch {
						if f.Section == diff.SectionStaged {
							ui.Button(func() string { return w.t("diff.unstage_lines") }).OnClick(func() {
								if r := f.selectedRange.Peek(); r != nil {
									w.unstageSelectedLines(f, *r)
									clearSel()
								}
							})
						} else {
							ui.Button(func() string { return w.t("diff.stage_lines") }).OnClick(func() {
								if r := f.selectedRange.Peek(); r != nil {
									w.stageSelectedLines(f, *r)
									clearSel()
								}
							})
							ui.Button(func() string { return w.t("diff.discard_lines") }).OnClick(func() {
								if r := f.selectedRange.Peek(); r != nil {
									sel := *r
									w.askGitConfirm(w.tPeek("diff.discard_lines"), w.tfPeek("diff.confirm_discard_lines", f.Path, sel.Start+1, sel.End+1), func() {
										w.discardSelectedLines(f, sel)
										clearSel()
									})
								}
							})
						}
					}
				})
			}, nil)
		}

		// Markdown Preview toggle & Expand button
		if isMarkdownPath(f.Path) && !f.Binary && !f.TooLarge && f.Status != diff.Deleted {
			ui.Show(f.previewMD, func() {
				ui.Button(w.t("diff.expand")).OnClick(func() { w.expandedMD.Set(f) })
			}, nil)
			ui.Button(func() string {
				if f.previewMD.Get() {
					return w.t("diff.show_diff")
				}
				return w.t("diff.preview")
			}).OnClick(func() {
				f.previewMD.Update(func(v bool) bool { return !v })
			})
		}

		// Line counts
		if f.Additions > 0 || f.Deletions > 0 {
			ui.Row().Style(s.Gap(5), s.Padding(2, 7), s.Radius(radiusSm), s.Background(pal.pill)).Children(func() {
				if f.Additions > 0 {
					ui.Textf("+%d", f.Additions).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.FontWeight(s.Bold), s.TextColor(pal.addText))
				}
				if f.Deletions > 0 {
					ui.Textf("−%d", f.Deletions).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.FontWeight(s.Bold), s.TextColor(pal.delText))
				}
			})
		}

		// Viewed toggle pill (reactive to viewedTick). A pill reads as a
		// state you switch, unlike the old empty checkbox square.
		ui.Dynamic(func() {
			_ = w.viewedTick.Get()
			viewedSig := ui.NewSignal(w.isViewed(f.File))
			ui.ButtonBase().Label(func() string { return w.t("diff.viewed") }).
				Style(s.Padding(3, 10), s.Radius(radiusPill), s.BorderWidth(1),
					s.BorderColor(func() s.Color {
						if viewedSig.Peek() {
							return pal.viewed
						}
						return pal.cardBorder
					}),
					s.Background(func() s.Color {
						if viewedSig.Peek() {
							return pal.viewed.Alpha(0.14)
						}
						return s.Transparent
					}),
					s.Hover(s.Background(pal.hover))).
				OnClick(func() {
					w.setViewed(f, !viewedSig.Peek())
				}).
				Children(func() {
					ui.Text(func() string {
						if viewedSig.Get() {
							return "✓ " + w.t("diff.viewed")
						}
						return w.t("diff.viewed")
					}).Style(s.FontSize(fontSmall),
						s.FontWeight(func() s.Weight {
							if viewedSig.Get() {
								return s.Semibold
							}
							return s.Regular
						}),
						s.TextColor(func() s.Color {
							if viewedSig.Get() {
								return pal.viewed
							}
							return s.Palette.TextMuted
						}))
				})
		})

		iconButton(iconSparkle, w.t("diff.ask_ai")).Tooltip(w.t("diff.ask_ai_tip")).OnClick(func() {
			w.openAskAI(f)
		})

		// More file actions menu (Copy Path, Expand/Collapse Unchanged, Open in Editor)
		ui.ButtonBase().Label(w.t("diff.file_actions")).Tooltip(w.t("diff.file_actions")).
			Style(s.Padding(4), s.Radius(radiusSm), s.Hover(s.Background(pal.hover))).
			Children(func() {
				ui.Icon(iconMore).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			}).
			Menu(func(m *ui.Menu) {
				m.Item(w.t("diff.copy_path")).OnClick(func() {
					if c := ui.Current(); c != nil {
						c.WriteClipboard(f.Path)
						c.Toast(w.tf("git.notice_copied", f.Path))
					}
				})
				if f.diffState != nil {
					if f.diffState.ExpandUnchanged {
						m.Item(w.t("diff.collapse_unchanged")).OnClick(func() {
							f.expandedUnchanged = false
							f.diffState.CollapseAll()
						})
					} else {
						m.Item(w.t("diff.expand_unchanged")).OnClick(func() {
							f.expandedUnchanged = true
							f.diffState.ExpandAll()
						})
					}
				}
				if w.repo != nil {
					m.Separator()
					m.Item(w.t("diff.file_history") + "…").OnClick(func() {
						w.openFileHistory(f.Path)
					})
					if !f.Binary && !f.Directory && f.Status != diff.Untracked && f.Status != diff.Deleted {
						m.Item(w.t("diff.git_blame") + "…").OnClick(func() {
							w.openBlame(f)
						})
					}
					m.Separator()
					m.Item(w.t("diff.open_in_editor")).OnClick(func() {
						abs := filepath.Join(w.repo.Root, filepath.FromSlash(f.Path))
						go openEditor(w.settingsSnapshot().EditorCommand, w.repo.Root, abs, 1)
					})
					if w.source.kind == sourceWorkingTree && f.Section != diff.SectionStaged {
						m.Separator()
						m.Item(w.t("diff.discard") + "…").OnClick(func() {
							w.discardFileTarget.Set(f)
							w.discardFileOpen.Set(true)
						})
					}
				}
			})
		_ = idx
	})
}

func (w *window) fileBody(f *fileState) {
	pal := paletteFor(ui.Current().Theme())

	if f.oldImage != nil || f.newImage != nil {
		w.imageDiffView(f, pal)
		return
	}

	if note := w.fileNote(f); note != "" {
		ui.Row().Style(s.Padding(12, 16), s.Gap(10), s.Align(s.Center), s.Background(pal.gapBg)).Children(func() {
			ui.Text(note).Style(s.FontSize(fontBody), s.TextColor(pal.gapText), s.Grow(1))
			if f.TooLarge && !f.Binary && !f.Directory && w.repo != nil {
				ui.Button(w.t("diff.load_anyway")).OnClick(func() { w.forceLoadFile(f) })
			}
		})
		return
	}

	ui.Show(f.previewMD, func() {
		ui.Box().Style(s.Padding(16, 20), s.Background(pal.codeBg)).Children(func() {
			markdown.View(func() string {
				if f.diffState != nil && f.diffState.New != nil {
					f.diffState.New.Version()
					return f.diffState.New.String()
				}
				return f.newText
			}, w.markdownOptions())
		})
	}, func() {
		if f.diffState == nil {
			return
		}
		// Remount DiffView with a fresh DiffState so old ui.Dynamic cleanup never wipes the new mount.
		ui.Dynamic(func() {
			st := w.settingsSig.Get()
			_ = w.themeTick.Get()
			layout := editor.DiffSplit
			if st.DiffStyle == "unified" || f.oneSided() {
				layout = editor.DiffUnified
			}
			t := ui.Current().Theme()
			var ds *editor.DiffState
			ui.Untrack(func() struct{} {
				var prevSel editor.DiffLineRange
				var hasSel bool
				if f.diffState != nil {
					prevSel, hasSel = f.diffState.SelectedLines()
				}
				ds = w.mountDiffState(f, layout, st, editorThemeForSettings(t, st))
				if hasSel {
					ds.SetSelectedLines(prevSel, true)
				}
				f.diffState = ds
				return struct{}{}
			})
			dv := editor.DiffView(ds).Ref(&f.diffEl).Style(s.Width(s.Fill))
			dv.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Button == 0 && (ev.Mods&ui.Cmd != 0) {
					w.lookupDefinitionAtCursor(f)
				}
			})
		})
	})
}

func (w *window) nextHunk(dir int) {
	if len(w.files) == 0 {
		return
	}
	cur := w.currentFile.Peek()
	if cur < 0 || cur >= len(w.files) {
		cur = 0
	}
	f := w.files[cur]
	if f.diffState != nil {
		hi, _ := f.diffState.CurrentHunk()
		hunks := f.diffState.Hunks()
		next := hi + dir
		if next >= 0 && next < len(hunks) {
			f.diffState.GoToHunk(next)
			return
		}
	}
	// Move to next/prev file with hunks.
	n := len(w.files)
	for step := 1; step <= n; step++ {
		i := (cur + dir*step + n) % n
		nf := w.files[i]
		if nf.diffState != nil && len(nf.diffState.Hunks()) > 0 {
			w.jumpToFileLine(nf.Path, 1)
			if dir > 0 {
				nf.diffState.GoToHunk(0)
			} else {
				hs := nf.diffState.Hunks()
				nf.diffState.GoToHunk(len(hs) - 1)
			}
			return
		}
	}
}

func (w *window) openCurrent() {
	if w.repo == nil || len(w.files) == 0 {
		return
	}
	cur := w.currentFile.Peek()
	if cur < 0 || cur >= len(w.files) {
		cur = 0
	}
	f := w.files[cur]
	line := 1
	if f.diffState != nil {
		line = f.diffState.CursorPos().Line + 1
	}
	abs := filepath.Join(w.repo.Root, filepath.FromSlash(f.Path))
	go openEditor(w.settingsSnapshot().EditorCommand, w.repo.Root, abs, line)
}

func buildSingleHunkPatch(oldPath, newPath, oldText, newText string, h editor.DiffHunk) string {
	if oldPath == "" {
		oldPath = newPath
	}
	oldLines := splitLines(oldText)
	newLines := splitLines(newText)
	oStart := max(0, min(h.OldStart, len(oldLines)))
	oEnd := max(oStart, min(h.OldEnd, len(oldLines)))
	nStart := max(0, min(h.NewStart, len(newLines)))
	nEnd := max(nStart, min(h.NewEnd, len(newLines)))
	ctxBefore := min(3, min(oStart, nStart))
	ctxAfter := min(3, min(len(oldLines)-oEnd, len(newLines)-nEnd))
	hOldStart := oStart - ctxBefore
	hOldEnd := oEnd + ctxAfter
	hNewStart := nStart - ctxBefore
	hNewEnd := nEnd + ctxAfter
	oldCount := hOldEnd - hOldStart
	newCount := hNewEnd - hNewStart
	oldHdr := hOldStart + 1
	if oldCount == 0 {
		oldHdr = hOldStart
	}
	newHdr := hNewStart + 1
	if newCount == 0 {
		newHdr = hNewStart
	}
	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n@@ -%d,%d +%d,%d @@\n",
		oldPath, newPath, oldHdr, oldCount, newHdr, newCount)
	for i := hOldStart; i < oStart; i++ {
		b.WriteByte(' ')
		b.WriteString(oldLines[i])
		b.WriteByte('\n')
	}
	for i := oStart; i < oEnd; i++ {
		b.WriteByte('-')
		b.WriteString(oldLines[i])
		b.WriteByte('\n')
	}
	for i := nStart; i < nEnd; i++ {
		b.WriteByte('+')
		b.WriteString(newLines[i])
		b.WriteByte('\n')
	}
	for i := oEnd; i < hOldEnd; i++ {
		b.WriteByte(' ')
		b.WriteString(oldLines[i])
		b.WriteByte('\n')
	}
	return b.String()
}

func hunkTexts(f *fileState) (oldText, newText string) {
	oldText = f.oldText
	newText = f.newText
	if f.diffState != nil {
		if f.diffState.Old != nil {
			oldText = f.diffState.Old.String()
		}
		if f.diffState.New != nil {
			newText = f.diffState.New.String()
		}
	}
	return oldText, newText
}

func (w *window) stageHunk(f *fileState, h editor.DiffHunk) {
	if w.repo == nil || f == nil {
		return
	}
	repo := w.repo
	p := f.Path
	oldText, newText := hunkTexts(f)
	patch := buildSingleHunkPatch(f.OldPath, f.Path, oldText, newText, h)
	go func() {
		err := repo.StagePatch(patch)
		w.postUI(func() {
			if err != nil {
				w.toastErr("diff.stage_hunk_failed", err)
				return
			}
			if c := ui.Current(); c != nil {
				c.ToastAction(w.tf("diff.staged_hunk", p), w.tPeek("diff.undo"), func() {
					go func() {
						_ = repo.UnstagePatch(patch)
						w.postUI(func() { w.refresh() })
					}()
				})
			}
			w.refresh()
		})
	}()
}

func (w *window) unstageHunk(f *fileState, h editor.DiffHunk) {
	if w.repo == nil || f == nil {
		return
	}
	repo := w.repo
	p := f.Path
	oldText, newText := hunkTexts(f)
	patch := buildSingleHunkPatch(f.OldPath, f.Path, oldText, newText, h)
	go func() {
		err := repo.UnstagePatch(patch)
		w.postUI(func() {
			if err != nil {
				w.toastErr("diff.unstage_hunk_failed", err)
				return
			}
			if c := ui.Current(); c != nil {
				c.ToastAction(w.tf("diff.unstaged_hunk", p), w.tPeek("diff.undo"), func() {
					go func() {
						_ = repo.StagePatch(patch)
						w.postUI(func() { w.refresh() })
					}()
				})
			}
			w.refresh()
		})
	}()
}

func (w *window) discardHunk(f *fileState, h editor.DiffHunk) {
	if w.repo == nil || f == nil {
		return
	}
	repo := w.repo
	p := f.Path
	oldText, newText := hunkTexts(f)
	patch := buildSingleHunkPatch(f.OldPath, f.Path, oldText, newText, h)
	go func() {
		err := repo.DiscardPatch(patch)
		w.postUI(func() {
			if err != nil {
				w.toastErr("diff.discard_hunk_failed", err)
				return
			}
			w.toast(w.tf("diff.discarded_hunk", p))
			w.refresh()
		})
	}()
}

func imageMetaLabel(bmp *ui.Bitmap, bytes int) string {
	kb := float64(bytes) / 1024
	sizeStr := fmt.Sprintf("%d B", bytes)
	if kb >= 1 {
		sizeStr = fmt.Sprintf("%.1f KB", kb)
	}
	if bmp != nil {
		w, h := bmp.Size()
		if w > 0 && h > 0 {
			return fmt.Sprintf("%d×%d · %s", w, h, sizeStr)
		}
	}
	return sizeStr
}

func (w *window) imageDiffView(f *fileState, pal *palette) {
	mode := ui.NewSignal(0) // 0: 2-Up, 1: Swipe, 2: Onion Skin
	pos := ui.NewSignal(0.5)
	alpha := ui.NewSignal(0.5)
	both := f.oldImage != nil && f.newImage != nil

	ui.Column().Style(s.Padding(16), s.Gap(12), s.Background(pal.codeBg)).Children(func() {
		if both {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Segmented(mode, w.t("diff.2up"), w.t("diff.swipe"), w.t("diff.onion"))
				ui.Box().Style(s.Grow(1))
				if f.oldSize > 0 {
					delta := (f.newSize - f.oldSize) * 100 / f.oldSize
					sign := "+"
					col := pal.delText
					if delta <= 0 {
						sign = ""
						col = pal.addText
					}
					ui.Textf("%s%d%% size", sign, delta).Style(s.Font(w.codeFont()), s.FontSize(fontSmall),
						s.Padding(2, 7), s.Radius(radiusSm), s.Background(pal.pill), s.TextColor(col))
				}
			})
		}

		ui.Dynamic(func() {
			m := mode.Get()
			if !both || m == 0 {
				ui.Row().Style(s.Gap(16), s.Align(s.Start)).Children(func() {
					if f.oldImage != nil {
						ui.Column().Style(s.Gap(6), s.Grow(1), s.Padding(10), s.Radius(radiusMd),
							s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
							ui.Text(w.t("diff.before")+" · "+imageMetaLabel(f.oldImage, f.oldSize)).
								Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(pal.delText))
							ui.Image(f.oldImage).Style(s.MaxWidth(460), s.MaxHeight(360))
						})
					}
					if f.newImage != nil {
						ui.Column().Style(s.Gap(6), s.Grow(1), s.Padding(10), s.Radius(radiusMd),
							s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
							ui.Text(w.t("diff.after")+" · "+imageMetaLabel(f.newImage, f.newSize)).
								Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(pal.addText))
							ui.Image(f.newImage).Style(s.MaxWidth(460), s.MaxHeight(360))
						})
					}
				})
				return
			}

			if m == 1 {
				var box ui.Element
				ui.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
					box = ui.Box().Style(s.Width(s.Fill), s.Height(360), s.Radius(radiusMd), s.Overflow(s.Clip),
						s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).
						Draw(func(p *ui.Painter, r ui.Rect) {
							splitX := r.X + r.W*float32(pos.Peek())
							p.Clip(ui.Rect{X: r.X, Y: r.Y, W: max(0, splitX-r.X), H: r.H}, 0, func() {
								p.Image(f.oldImage, r, ui.Contain)
							})
							p.Clip(ui.Rect{X: splitX, Y: r.Y, W: max(0, r.X+r.W-splitX), H: r.H}, 0, func() {
								p.Image(f.newImage, r, ui.Contain)
							})
							p.Line(splitX, r.Y, splitX, r.Y+r.H, 2, pal.blue)
						}).
						OnPointer(func(ev ui.PointerEvent) {
							if ev.Kind == ui.PointerPress || (ev.Kind == ui.PointerMove && ev.Button == 0) {
								b := box.Bounds()
								if b.W > 0 {
									pos.Set(max(0.0, min(1.0, float64(ev.X/b.W))))
								}
							}
						})
					ui.Effect(func() {
						_ = pos.Get()
						box.Repaint()
					})
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Text(w.t("diff.before")).Style(s.FontSize(fontSmall), s.TextColor(pal.delText))
						ui.Slider(pos, 0, 1).Style(s.Grow(1))
						ui.Text(w.t("diff.after")).Style(s.FontSize(fontSmall), s.TextColor(pal.addText))
					})
				})
				return
			}

			// Onion Skin
			ui.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(360), s.Radius(radiusMd), s.Overflow(s.Clip),
					s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).
					Draw(func(p *ui.Painter, r ui.Rect) {
						p.Image(f.oldImage, r, ui.Contain)
					}).
					Children(func() {
						ui.Image(f.newImage).Style(s.Width(s.Fill), s.Height(s.Fill),
							s.Opacity(func() float32 { return float32(alpha.Get()) }))
					})
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text(w.t("diff.before")).Style(s.FontSize(fontSmall), s.TextColor(pal.delText))
					ui.Slider(alpha, 0, 1).Style(s.Grow(1))
					ui.Text(w.t("diff.after")).Style(s.FontSize(fontSmall), s.TextColor(pal.addText))
				})
			})
		})
	})
}

var _ = strings.TrimSpace
