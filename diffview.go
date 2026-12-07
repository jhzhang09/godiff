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
	return w.mountDiffState(f, layout, st, editorThemeFor(curTheme))
}

func (w *window) mountDiffState(f *fileState, layout editor.DiffLayout, st Settings, theme *editor.Theme) *editor.DiffState {
	w.ensureFileBuffers(f)
	editable := w.isFileEditable(f)
	splitWorking := w.source.kind == sourceWorkingTree && st.SplitStagedUnstaged &&
		(f.Section == diff.SectionStaged || f.Section == diff.SectionUnstaged)
	d := &editor.DiffState{
		Old:             f.oldBuf,
		New:             f.newBuf,
		Layout:          layout,
		SplitPercent:    st.DiffSplitPercent,
		ExpandUnchanged: st.ExpandUnchanged || f.expandedUnchanged,
		Editable:        editable,
		HunkActions:     editable || splitWorking,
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
	if splitWorking {
		d.RenderHunkActions = func(bar ui.Element, a *editor.DiffHunkActions) {
			bar.Style(s.Direction(s.Horizontal), s.Gap(4)).Children(func() {
				if f.Section == diff.SectionUnstaged {
					ui.Button("Stage Hunk").OnClick(func() { w.stageHunk(f, a.Hunk) })
					if editable {
						ui.Button("Revert").OnClick(a.Revert)
					}
				} else if f.Section == diff.SectionStaged {
					ui.Button("Unstage Hunk").OnClick(func() { w.unstageHunk(f, a.Hunk) })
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
	d.Annotations = anns
}

func (w *window) refreshAllDiffViews() {
	st := w.settingsSnapshot()
	theme := lightEditorTheme
	if c := ui.Current(); c != nil {
		theme = editorThemeFor(c.Theme())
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

	sv := ui.ScrollView().Ref(&w.reviewEl)
	if w.reviewScroll != nil {
		sv.TrackScroll(w.reviewScroll)
	}
	sv.Style(s.Grow(1), s.Width(s.Fill), s.Background(pal.appBg)).Children(func() {
		ui.Dynamic(func() {
			if exp := w.expandedMD.Get(); exp != nil {
				w.expandedMarkdownSurface(exp)
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16, 36), s.Gap(12)).Children(func() {
			// Worktree changed banner
			ui.Show(w.dirtyWorktreeSig, func() {
				ui.Row().Style(s.Padding(10, 14), s.Radius(10), s.Gap(10), s.Align(s.Center),
					s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.ref.Alpha(0.35))).Children(func() {
					ui.Text("Working tree changed on disk.").Style(s.FontSize(13), s.Grow(1))
					ui.PrimaryButton("Reload Changes").OnClick(w.refresh)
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
				if src.kind == sourcePull && w.pr != nil && w.pr.meta != nil {
					w.pullHeaderCard()
				}
				if src.kind == sourceMergeRequest && w.mr != nil && w.mr.meta != nil {
					w.mrHeaderCard()
				}
				if w.showSummary() {
					w.summaryCard()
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
						w.sectionHeader("Staged Changes", len(staged), pal.viewed)
						for _, fi := range staged {
							w.fileCard(fi, files[fi])
						}
					}
					if len(unstaged) > 0 {
						w.sectionHeader("Unstaged Changes", len(unstaged), pal.ref)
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
}

func (w *window) expandedMarkdownSurface(f *fileState) {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.MaxWidth(960), s.Width(s.Fill), s.Margin(0, s.AutoMargin), s.Padding(18, 24, 40), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Padding(10, 14), s.Radius(10), s.Gap(8), s.Align(s.Center),
			s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
			ui.Button("← Back to Diff").OnClick(func() { w.expandedMD.Set(nil) })
			fileIcon(f, 15)
			ui.Text(f.Path).Style(s.Font(w.codeFont()), s.FontSize(13), s.FontWeight(s.Semibold), s.Grow(1), s.NoWrap(true))
			ui.Show(f.dirty, func() {
				ui.PrimaryButton("Save").OnClick(func() { w.saveFile(f) })
			}, nil)
			ui.Button("Show Diff").OnClick(func() {
				f.previewMD.Set(false)
				w.expandedMD.Set(nil)
			})
		})
		ui.Box().Style(s.Padding(22, 26), s.Radius(10),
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
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(col))
		ui.Text(fmt.Sprintf("%s (%d)", title, count)).
			Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
	})
}

func (w *window) commitBanner(cm *git.Commit) {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Padding(14, 16), s.Radius(cardRadius), s.Gap(6),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(cm.Subject).Style(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1))
			ui.Text(cm.Short).Style(s.Font(w.codeFont()), s.FontSize(12), s.Padding(2, 7), s.Radius(6),
				s.Background(pal.pill), s.TextColor(pal.ref))
		})
		ui.Textf("%s · %s", cm.Author, relativeTime(cm.Time, timeNow())).
			Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		if cm.Body != "" {
			markdown.View(cm.Body, w.markdownOptions())
		}
	})
}

func (w *window) fileCard(idx int, f *fileState) {
	pal := paletteFor(ui.Current().Theme())

	borderColor := pal.cardBorder
	if f.Section == diff.SectionStaged {
		borderColor = pal.viewed.Alpha(0.35)
	} else if f.Section == diff.SectionUnstaged {
		borderColor = pal.ref.Alpha(0.35)
	}

	ui.Column().Ref(&f.cardEl).Style(
		s.Radius(cardRadius),
		s.Overflow(s.Clip),
		s.Background(pal.codeBg),
		s.BorderWidth(1),
		s.BorderColor(borderColor),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 4, Color: s.RGBA(0, 0, 0, 0.06)}),
	).Children(func() {
		w.fileHeader(idx, f)
		w.fileNotesBanner(f)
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
							ui.Text("Critical").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.Padding(1, 5), s.Radius(4),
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
		// Collapse toggle
		ui.ButtonBase().Label("Toggle file").Style(s.Padding(2, 4), s.Radius(5), s.Hover(s.Background(pal.hover))).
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
				ui.Text(dir).Style(s.Font(w.codeFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.Shrink(1), s.MinWidth(0))
			}
			ui.Text(func() string {
				if f.dirty.Get() {
					return base + " •"
				}
				return base
			}).Style(s.Font(w.codeFont()), s.FontSize(12), s.FontWeight(s.Bold), s.NoWrap(true), s.NoShrink(true))
			if f.OldPath != "" && f.OldPath != f.Path {
				ui.Text("from " + f.OldPath).Style(s.Font(w.codeFont()), s.FontSize(10), s.Padding(1, 6), s.Radius(5),
					s.Background(pal.pill), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.Shrink(1), s.MinWidth(0))
			}
		})

		// Staged / Unstaged badge & Stage/Unstage button
		if f.Section == diff.SectionStaged {
			ui.Text("Staged").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.Padding(2, 6), s.Radius(5),
				s.Background(pal.viewed.Alpha(0.14)), s.TextColor(pal.viewed))
			ui.Button("Unstage").OnClick(func() { w.unstageFile(f) })
		} else if f.Section == diff.SectionUnstaged {
			ui.Text("Unstaged").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.Padding(2, 6), s.Radius(5),
				s.Background(pal.ref.Alpha(0.14)), s.TextColor(pal.ref))
			ui.Button("Stage").OnClick(func() { w.stageFile(f) })
		}

		// Save button when edited in-place
		ui.Show(f.dirty, func() {
			ui.PrimaryButton("Save").OnClick(func() { w.saveFile(f) })
		}, nil)

		// Multi-line selection comment action
		if f.selectedRange != nil {
			ui.Show(func() bool { return f.selectedRange.Get() != nil }, func() {
				ui.Button(func() string {
					r := f.selectedRange.Get()
					if r == nil {
						return ""
					}
					if r.Start == r.End {
						return fmt.Sprintf("Comment L%d", r.Start+1)
					}
					return fmt.Sprintf("Comment L%d–%d", r.Start+1, r.End+1)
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
					f.selectedRange.Set(nil)
					if f.diffState != nil {
						f.diffState.SetSelectedLines(editor.DiffLineRange{}, false)
					}
				})
			}, nil)
		}

		// Markdown Preview toggle & Expand button
		if isMarkdownPath(f.Path) && !f.Binary && !f.TooLarge && f.Status != diff.Deleted {
			ui.Show(f.previewMD, func() {
				ui.Button("Expand").OnClick(func() { w.expandedMD.Set(f) })
			}, nil)
			ui.Button(func() string {
				if f.previewMD.Get() {
					return "Show Diff"
				}
				return "Preview"
			}).OnClick(func() {
				f.previewMD.Update(func(v bool) bool { return !v })
			})
		}

		// Line counts
		if f.Additions > 0 || f.Deletions > 0 {
			ui.Row().Style(s.Gap(5), s.Padding(2, 7), s.Radius(6), s.Background(pal.pill)).Children(func() {
				if f.Additions > 0 {
					ui.Textf("+%d", f.Additions).Style(s.Font(w.codeFont()), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(pal.addText))
				}
				if f.Deletions > 0 {
					ui.Textf("−%d", f.Deletions).Style(s.Font(w.codeFont()), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(pal.delText))
				}
			})
		}

		// Viewed checkbox
		viewedSig := ui.NewSignal(w.isViewed(f.File))
		ui.Checkbox(viewedSig, "Viewed").OnChange(func() {
			w.setViewed(f, viewedSig.Peek())
		})

		// More file actions menu (Copy Path, Expand/Collapse Unchanged, Open in Editor)
		ui.ButtonBase().Label("File actions").Tooltip("File actions").
			Style(s.Padding(4), s.Radius(5), s.Hover(s.Background(pal.hover))).
			Children(func() {
				ui.Icon(iconMore).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			}).
			Menu(func(m *ui.Menu) {
				m.Item("Copy Path").OnClick(func() {
					if c := ui.Current(); c != nil {
						c.WriteClipboard(f.Path)
						c.Toast("Copied " + f.Path)
					}
				})
				if f.diffState != nil {
					if f.diffState.ExpandUnchanged {
						m.Item("Collapse Unchanged Lines").OnClick(func() {
							f.expandedUnchanged = false
							f.diffState.CollapseAll()
						})
					} else {
						m.Item("Expand Unchanged Lines").OnClick(func() {
							f.expandedUnchanged = true
							f.diffState.ExpandAll()
						})
					}
				}
				if w.repo != nil {
					m.Separator()
					m.Item("Open in Editor").OnClick(func() {
						abs := filepath.Join(w.repo.Root, filepath.FromSlash(f.Path))
						go openEditor(w.settingsSnapshot().EditorCommand, w.repo.Root, abs, 1)
					})
				}
			})
		_ = idx
	})
}

func (w *window) fileBody(f *fileState) {
	pal := paletteFor(ui.Current().Theme())

	if f.oldImage != nil || f.newImage != nil {
		ui.Row().Style(s.Padding(16), s.Gap(16), s.Align(s.Start)).Children(func() {
			if f.oldImage != nil {
				ui.Column().Style(s.Gap(6), s.Grow(1)).Children(func() {
					ui.Textf("Before (%d bytes)", f.oldSize).Style(s.FontSize(11), s.TextColor(pal.delText))
					ui.Image(f.oldImage).Style(s.MaxWidth(460), s.MaxHeight(360))
				})
			}
			if f.newImage != nil {
				ui.Column().Style(s.Gap(6), s.Grow(1)).Children(func() {
					ui.Textf("After (%d bytes)", f.newSize).Style(s.FontSize(11), s.TextColor(pal.addText))
					ui.Image(f.newImage).Style(s.MaxWidth(460), s.MaxHeight(360))
				})
			}
		})
		return
	}

	if note := w.fileNote(f); note != "" {
		ui.Row().Style(s.Padding(12, 16), s.Gap(10), s.Align(s.Center), s.Background(pal.gapBg)).Children(func() {
			ui.Text(note).Style(s.FontSize(12), s.TextColor(pal.gapText), s.Grow(1))
			if f.TooLarge && !f.Binary && !f.Directory && w.repo != nil {
				ui.Button("Load Diff Anyway").OnClick(func() { w.forceLoadFile(f) })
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
				ds = w.mountDiffState(f, layout, st, editorThemeFor(t))
				if hasSel {
					ds.SetSelectedLines(prevSel, true)
				}
				f.diffState = ds
				return struct{}{}
			})
			dv := editor.DiffView(ds).Style(s.Width(s.Fill))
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

func buildSingleHunkPatch(path, oldText, newText string, h editor.DiffHunk) string {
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
		path, path, oldHdr, oldCount, newHdr, newCount)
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

func (w *window) stageHunk(f *fileState, h editor.DiffHunk) {
	if w.repo == nil || f == nil {
		return
	}
	oldText := f.oldText
	newText := f.newText
	if f.diffState != nil {
		if f.diffState.Old != nil {
			oldText = f.diffState.Old.String()
		}
		if f.diffState.New != nil {
			newText = f.diffState.New.String()
		}
	}
	patch := buildSingleHunkPatch(f.Path, oldText, newText, h)
	go func() {
		err := w.repo.StagePatch(patch)
		w.postUI(func() {
			if err != nil {
				w.toast("Stage hunk failed: " + err.Error())
				return
			}
			w.toast("Staged hunk in " + f.Path)
			w.refresh()
		})
	}()
}

func (w *window) unstageHunk(f *fileState, h editor.DiffHunk) {
	if w.repo == nil || f == nil {
		return
	}
	oldText := f.oldText
	newText := f.newText
	if f.diffState != nil {
		if f.diffState.Old != nil {
			oldText = f.diffState.Old.String()
		}
		if f.diffState.New != nil {
			newText = f.diffState.New.String()
		}
	}
	patch := buildSingleHunkPatch(f.Path, oldText, newText, h)
	go func() {
		err := w.repo.UnstagePatch(patch)
		w.postUI(func() {
			if err != nil {
				w.toast("Unstage hunk failed: " + err.Error())
				return
			}
			w.toast("Unstaged hunk in " + f.Path)
			w.refresh()
		})
	}()
}

var _ = strings.TrimSpace
