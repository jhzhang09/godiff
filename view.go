package main

import (
	"fmt"
	"path/filepath"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const titleBarHeight = 44

var cardRadius float32 = 10

func (w *window) view() {
	c := ui.Current()
	w.ctx = c
	t := c.Theme()
	pal := paletteFor(t)

	c.Root().Style(s.Background(pal.appBg))

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		w.toolbar()
		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Show(w.sidebarShown, func() {
				ui.Dynamic(func() {
					right := w.settingsSig.Get().SidebarPosition == "right"
					if right {
						ui.Split(w.sidebarWidth, func() {
							w.mainArea()
						}, func() {
							w.sidebar()
						}).Second().Limits(ui.SplitLimits{SecondMin: sidebarMin, SecondMax: sidebarMax}).Reset(sidebarDefault).
							Style(s.Width(s.Fill), s.Height(s.Fill))
					} else {
						ui.Split(w.sidebarWidth, func() {
							w.sidebar()
						}, func() {
							w.mainArea()
						}).Limits(ui.SplitLimits{FirstMin: sidebarMin, FirstMax: sidebarMax}).Reset(sidebarDefault).
							Style(s.Width(s.Fill), s.Height(s.Fill))
					}
				})
			}, func() {
				w.mainArea()
			})
		})
	})

	w.shortcuts()
	w.palette()
	w.sourceDialog()
	w.shortcutsHelp()
	w.reviewDialog()
	w.definitionDialog()

	// Discard comment confirmation
	ui.AlertDialog(w.discardOpen, "Discard this review comment?", "Its text will be lost.",
		ui.AlertButton{Label: "Cancel", OnClick: func() { w.discardComment.Set(nil) }},
		ui.AlertButton{Label: "Discard", Destructive: true, OnClick: func() {
			if cm := w.discardComment.Peek(); cm != nil {
				w.deleteComment(cm)
				w.discardComment.Set(nil)
			}
		}},
	)

	// Unsaved edits confirmation
	ui.AlertDialog(w.unsavedDialog, "Discard unsaved edits?", "You have unsaved in-place edits.",
		ui.AlertButton{Label: "Cancel", OnClick: func() { w.unsavedAction = nil }},
		ui.AlertButton{Label: "Discard", Destructive: true, OnClick: func() {
			if fn := w.unsavedAction; fn != nil {
				w.unsavedAction = nil
				fn()
			}
		}},
	)
}

func (w *window) toolbar() {
	c := ui.Current()
	t := c.Theme()
	pal := paletteFor(t)
	bar := c.TitleBar()

	modeTab := func(label string, ic *ui.SVG, active func() bool, onClick func()) {
		btn := ui.ButtonBase().Label(label).
			Style(
				s.Padding(4, 10),
				s.Radius(6),
				s.Gap(5),
				s.Align(s.Center),
				s.NoShrink(true),
				s.Background(func() s.Color {
					if active() {
						return pal.headerBg
					}
					return s.Transparent
				}),
				s.Hover(s.Background(pal.hover)),
			).OnClick(onClick)
		btn.Children(func() {
			ui.Icon(ic).Style(s.Width(13), s.Height(13), s.TextColor(func() s.Color {
				if active() {
					return s.Palette.Text
				}
				return s.Palette.TextMuted
			}))
			ui.Text(label).Style(s.FontSize(12),
				s.FontWeight(func() s.Weight {
					if active() {
						return s.Semibold
					}
					return s.Regular
				}),
				s.TextColor(func() s.Color {
					if active() {
						return s.Palette.Text
					}
					return s.Palette.TextMuted
				}),
			)
		})
	}

	ui.Row().Style(
		s.Height(titleBarHeight),
		s.PaddingTop(0),
		s.PaddingRight(func() float32 { return 12 + bar.Get().Right }),
		s.PaddingBottom(0),
		s.PaddingLeft(func() float32 { return bar.Get().Left + 8 }),
		s.Gap(8),
		s.NoShrink(true),
		s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(pal.cardBorder),
		s.Background(pal.headerBg),
	).DragWindow().Children(func() {
		iconButton(iconSidebar, "Toggle sidebar (⌘⇧B)").OnClick(w.toggleSidebar)

		// Repo / plan path (capped width so it never crowds center mode tabs)
		ui.Row().Style(s.Gap(0), s.Align(s.Center), s.MaxWidth(280), s.Shrink(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
			ui.Text(func() string {
				if w.sourceSig.Get().kind == sourcePlan {
					return filepath.Dir(abbreviateHome(w.planPath.Get())) + "/"
				}
				if w.repo != nil {
					return filepath.Dir(abbreviateHome(w.repo.Root)) + "/"
				}
				return ""
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.Shrink(1), s.MinWidth(0))
			ui.Text(func() string {
				if w.sourceSig.Get().kind == sourcePlan {
					return filepath.Base(w.planPath.Get())
				}
				if w.repo != nil {
					return filepath.Base(w.repo.Root)
				}
				return "Godiff"
			}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true), s.NoShrink(true))
		})

		ui.Show(w.loadingSig, func() {
			ui.Spinner().Style(s.Width(13), s.Height(13))
		}, nil)

		ui.Box().Style(s.Grow(1))

		// Center mode pill: Walkthrough | Tree | History | Reviews
		ui.Show(func() bool { return w.sourceSig.Get().kind != sourcePlan }, func() {
			ui.Row().Style(s.Padding(2), s.Radius(8), s.Background(pal.pill), s.Gap(2), s.NoShrink(true)).Children(func() {
				modeTab("Walkthrough", iconSparkle, func() bool {
					return w.walkthroughMode.Get()
				}, func() {
					w.commitOpen.Set(false)
					w.walkthroughMode.Set(true)
				})
				modeTab("Tree", iconTree, func() bool {
					return !w.walkthroughMode.Get() && w.tab.Get() == 0
				}, func() {
					w.commitOpen.Set(false)
					w.walkthroughMode.Set(false)
					w.tab.Set(0)
				})
				modeTab("History", iconHistory, func() bool {
					return !w.walkthroughMode.Get() && w.tab.Get() == 1
				}, func() {
					w.commitOpen.Set(false)
					w.walkthroughMode.Set(false)
					w.tab.Set(1)
					w.sidebarShown.Set(true)
				})
				modeTab("Reviews", iconPull, func() bool {
					return !w.walkthroughMode.Get() && w.tab.Get() == 2
				}, func() {
					w.commitOpen.Set(false)
					w.walkthroughMode.Set(false)
					w.showPulls()
				})
			})
		}, nil)

		ui.Box().Style(s.Grow(1))

		// Branch & source chips
		ui.Show(func() bool {
			src := w.sourceSig.Get()
			return w.branchSig.Get() != "" && src.kind != sourcePull && src.kind != sourceMergeRequest && src.kind != sourcePlan
		}, func() {
			chip(pal, iconBranch, w.branchSig, s.Palette.TextMuted)
		}, nil)

		ui.Dynamic(func() {
			src := w.sourceSig.Get()
			_ = w.pullTick.Get()
			switch src.kind {
			case sourceCommit:
				chip(pal, iconCommit, shortHash(src.ref), pal.ref)
			case sourceBranch:
				chip(pal, iconBranch, "vs "+src.ref, pal.ref)
			case sourceRange:
				chip(pal, iconCommit, src.ref, pal.ref)
			case sourcePull:
				_, n := src.pull()
				chip(pal, iconPull, fmt.Sprintf("PR #%d", n), pal.ref)
			case sourceMergeRequest:
				_, n := src.mergeRequest()
				chip(pal, iconMerge, fmt.Sprintf("MR !%d", n), pal.ref)
			case sourcePlan:
				chip(pal, iconFile, "Plan", pal.ref)
			}
		})

		ui.Show(func() bool {
			return w.repo != nil && w.sourceSig.Get().kind != sourceWorkingTree
		}, func() {
			ui.Button("← Working Tree").Tooltip("Return to uncommitted changes").OnClick(func() {
				w.setSource(w.launchWorkTree())
			})
		}, nil)

		// Calm right-side ghost actions
		ui.Show(func() bool { return w.sourceSig.Get().kind == sourceWorkingTree }, func() {
			ui.ButtonBase().Label("Staging").Tooltip("Split staged and unstaged changes").
				Style(s.Width(28), s.Height(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
					s.Background(func() s.Color {
						if w.settingsSig.Get().SplitStagedUnstaged {
							return s.Palette.Accent.Alpha(0.14)
						}
						return s.Transparent
					}),
					s.Hover(s.Background(pal.hover))).
				OnClick(func() {
					cfg.Update(func(st *Settings) { st.SplitStagedUnstaged = !st.SplitStagedUnstaged })
				}).Children(func() {
				ui.Icon(iconLayers).Style(s.Width(15), s.Height(15), s.TextColor(func() s.Color {
					if w.settingsSig.Get().SplitStagedUnstaged {
						return s.Palette.Accent
					}
					return s.Palette.TextMuted
				}))
			})
		}, nil)

		ui.ButtonBase().Label(func() string {
			if w.settingsSig.Get().DiffStyle == "unified" {
				return "Unified"
			}
			return "Side-by-Side"
		}).Tooltip("Toggle Side-by-Side / Unified diff").
			Style(s.Width(28), s.Height(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(pal.hover))).
			OnClick(toggleLayout).
			Children(func() {
				ui.Icon(func() *ui.SVG {
					if w.settingsSig.Get().DiffStyle == "unified" {
						return iconUnified
					}
					return iconSplit
				}).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
			})

		iconButton(iconSearch, "Find in diffs (⌘F)").OnClick(func() {
			w.finding.Update(func(v bool) bool { return !v })
		})

		ui.ButtonBase().Label("Copy Comments").Tooltip("Copy review comments as Markdown").
			Disabled(func() bool { return len(w.commentsSig.Get()) == 0 }).
			Style(s.Height(28), s.Padding(0, 7), s.Radius(7), s.Gap(4), s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(pal.hover))).
			OnClick(w.copyComments).
			Children(func() {
				ui.Icon(iconComment).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color {
					if len(w.commentsSig.Get()) > 0 {
						return s.Palette.Accent
					}
					return s.Palette.TextMuted
				}))
				ui.Show(func() bool { return len(w.commentsSig.Get()) > 0 }, func() {
					ui.Text(func() string { return fmt.Sprintf("%d", len(w.commentsSig.Get())) }).
						Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
				}, nil)
			})

		iconButton(iconShare, "Export Shareable HTML…").OnClick(w.exportShareDialog)
	})
}

func (w *window) mainArea() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		w.findBar()

		ui.Dynamic(func() {
			if w.commitOpen.Get() {
				w.commitView()
				return
			}
			if w.sourceSig.Get().kind == sourcePlan {
				w.planSurface()
				return
			}
			if err := w.loadErrSig.Get(); err != nil {
				w.errorSurface(err)
				return
			}
			files := w.filesSig.Get()
			if w.loadingSig.Get() && len(files) == 0 {
				w.loadingSurface()
				return
			}
			if len(files) == 0 {
				w.emptySurface()
				return
			}
			if w.walkthroughMode.Get() {
				w.walkthroughSurface()
				return
			}
			w.diffSurface()
		})
	})
}

func (w *window) loadingSurface() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
		ui.Spinner().Style(s.Width(22), s.Height(22))
		ui.Text(func() string {
			if s := w.loadStatusSig.Get(); s != "" {
				return s
			}
			return "Loading changes…"
		}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func (w *window) errorSurface(err error) {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
		ui.Icon(iconAlert).Style(s.Width(26), s.Height(26), s.TextColor(pal.delText))
		ui.Text("Could not load changes").Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text(err.Error()).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.PrimaryButton("Try Again").OnClick(w.refresh)
	})
}

func (w *window) emptySurface() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(24)).Children(func() {
		ui.Icon(iconCheckCircle).Style(s.Width(28), s.Height(28), s.TextColor(s.Palette.TextMuted))
		ui.Text("No changes").Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text("Working tree is clean.").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func (w *window) shortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { w.cmdState.Open.Update(func(v bool) bool { return !v }) })
	ui.Shortcut(ui.Cmd, ui.KeyF, func() { w.finding.Set(true) })
	ui.Shortcut(ui.Cmd, ui.KeyS, w.saveAll)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyB, w.toggleSidebar)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyI, w.reviewWithAI)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyW, func() { w.walkthroughMode.Update(func(v bool) bool { return !v }) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyO, w.openCurrent)
	ui.Shortcut(ui.Cmd, ui.KeyR, w.refresh)
	ui.Shortcut(ui.Cmd, ui.Key1, func() { w.tab.Set(0); w.sidebarShown.Set(true) })
	ui.Shortcut(ui.Cmd, ui.Key2, func() { w.tab.Set(1); w.sidebarShown.Set(true) })
	ui.Shortcut(ui.Cmd, ui.Key3, func() { w.showPulls() })
	ui.Shortcut(ui.Alt, ui.KeyZ, toggleWrap)
	ui.Shortcut(ui.Cmd, ui.KeyEqual, func() { changeFontSize(1) })
	ui.Shortcut(ui.Cmd, ui.KeyMinus, func() { changeFontSize(-1) })
	ui.Shortcut(ui.Cmd, ui.Key0, func() { changeFontSize(0) })

	c := ui.Current()
	ui.Shortcut(0, ui.KeyJ, func() {
		if !c.FocusTakesText() {
			w.nextHunk(1)
		}
	})
	ui.Shortcut(0, ui.KeyK, func() {
		if !c.FocusTakesText() {
			w.nextHunk(-1)
		}
	})
	ui.Shortcut(0, ui.KeyN, func() {
		if !c.FocusTakesText() {
			w.nextNote(1)
		}
	})
	ui.Shortcut(ui.Shift, ui.KeyN, func() {
		if !c.FocusTakesText() {
			w.nextNote(-1)
		}
	})
	ui.Shortcut(ui.Shift, ui.KeySlash, func() {
		if !c.FocusTakesText() {
			w.helpOpen.Update(func(v bool) bool { return !v })
		}
	})
	ui.Shortcut(0, ui.KeyEnter, func() {
		if c.FocusTakesText() || len(w.files) == 0 {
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
		} else if len(f.Hunks) > 0 {
			line = max(1, f.Hunks[0].NewStart)
		}
		w.addComment(f.Path, sideNew, line, line)
	})
}

func (w *window) toggleSidebar() {
	next := !w.sidebarShown.Peek()
	w.sidebarShown.Set(next)
	state.setLayout(w.sidebarWidth.Peek(), next)
}

func (w *window) shortcutsHelp() {
	ui.Dialog(w.helpOpen, func(panel ui.Element) {
		panel.Style(s.Width(480), s.Padding(18), s.Gap(12), s.Radius(12),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text("Keyboard Shortcuts").Style(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1))
				ui.Button("Close").OnClick(func() { w.helpOpen.Set(false) })
			})
			rows := [][2]string{
				{"⌘K", "Command bar"},
				{"⌘P", "Filter files"},
				{"⌘F", "Find in diffs"},
				{"⌘S", "Save in-place edits"},
				{"F12 / ⌘Click", "Go to definition"},
				{"J / K", "Next / previous hunk"},
				{"N / ⇧N", "Next / previous AI note"},
				{"⌘⇧I", "Review with AI"},
				{"⌘⇧W", "Toggle AI Walkthrough"},
				{"⌘⇧B", "Toggle sidebar"},
				{"⌘1 / ⌘2 / ⌘3", "Files / History / PRs & MRs"},
				{"⌥Z", "Toggle word wrap"},
				{"⌘⇧O", "Open file in editor"},
				{"⌘R", "Refresh changes"},
			}
			ui.Column().Style(s.Gap(6)).Children(func() {
				for _, r := range rows {
					ui.Row().Style(s.Align(s.Center), s.Padding(3, 0)).Children(func() {
						ui.Text(r[0]).Style(s.Font(w.codeFont()), s.FontSize(12), s.FontWeight(s.Semibold), s.Width(130), s.TextColor(s.Palette.Accent))
						ui.Text(r[1]).Style(s.FontSize(12), s.Grow(1))
					})
				}
			})
		})
	})
}

func iconButton(ic *ui.SVG, label string) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).
		Style(s.Width(28), s.Height(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
			s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() {
			ui.Icon(ic).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
		})
}

func chip[T ui.StringValue](pal *palette, ic *ui.SVG, text T, col s.Color) {
	ui.Row().Style(s.Gap(5), s.Padding(3, 8), s.Radius(12), s.Align(s.Center),
		s.Background(pal.pill), s.NoShrink(true)).Children(func() {
		ui.Icon(ic).Style(s.Width(12), s.Height(12), s.TextColor(col))
		ui.Text(text).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(col))
	})
}

func timeNow() time.Time {
	if c := ui.Current(); c != nil {
		return c.Now()
	}
	return time.Now()
}
