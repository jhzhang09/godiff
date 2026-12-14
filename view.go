package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const titleBarHeight = 48

func (w *window) view() {
	c := ui.Current()
	if !w.themesApplied {
		w.themesApplied = true
		c.SetThemes(roostLightTheme(), roostDarkTheme())
	}
	w.ctx = c
	t := c.Theme()
	pal := paletteFor(t)

	c.Root().Style(s.Background(pal.appBg))

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		w.toolbar()
		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				isGit3Col := w.tab.Get() == 1 && !w.commitOpen.Get() && w.sourceSig.Get().kind != sourcePlan
				compactGit := isGit3Col && c.Size().Get().Width < 1120
				showRefs := compactGit && w.compactGitRefs.Get()
				rightArea := func() {
					if isGit3Col {
						logWidth := w.gitLogWidth
						limits := ui.SplitLimits{FirstMin: 260, FirstMax: 520, SecondMin: 420}
						if compactGit {
							logWidth = w.compactGitLogWidth
							limits = ui.SplitLimits{FirstMin: 200, FirstMax: 300, SecondMin: 420}
						}
						ui.Split(logWidth, func() {
							if showRefs {
								w.sidebar()
							} else {
								w.gitLogPane(pal)
							}
						}, func() {
							w.mainArea()
						}).Limits(limits).Reset(340).
							Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
						return
					}
					w.mainArea()
				}
				right := w.settingsSig.Get().SidebarPosition == "right"
				ui.Show(func() bool { return w.sidebarShown.Get() && !compactGit }, func() {
					if right && !isGit3Col {
						ui.Split(w.sidebarWidth, rightArea, func() {
							w.sidebar()
						}).Second().Limits(ui.SplitLimits{SecondMin: sidebarMin, SecondMax: sidebarMax}).Reset(sidebarDefault).
							Style(s.Width(s.Fill), s.Height(s.Fill))
					} else {
						ui.Split(w.sidebarWidth, func() {
							w.sidebar()
						}, rightArea).Limits(ui.SplitLimits{FirstMin: sidebarMin, FirstMax: sidebarMax}).Reset(sidebarDefault).
							Style(s.Width(s.Fill), s.Height(s.Fill))
					}
				}, rightArea)
			})
		})
	})

	w.shortcuts()
	w.palette()
	w.sourceDialog()
	w.shortcutsHelp()
	w.settingsDialog()
	w.globalSearchDialog()
	w.repoSwitcherDialog()
	w.askAIDialog()
	w.gitDialogs()
	w.commitPickerDialog()
	w.mergePRDialog()
	w.mergeMRDialog()
	w.createPRDialog()
	w.fileHistoryDialog()
	w.blameDialog()
	w.addWorktreeDialog()
	w.rewordDialog()
	w.squashDialog()
	w.reviewDialog()
	w.definitionDialog()

	ui.Dynamic(func() {
		// Discard comment confirmation
		ui.AlertDialog(w.discardOpen, w.t("alert.discard_comment_title"), w.t("alert.discard_comment_msg"),
			ui.AlertButton{Label: w.t("commit.cancel"), OnClick: func() { w.discardComment.Set(nil) }},
			ui.AlertButton{Label: w.t("diff.discard"), Destructive: true, OnClick: func() {
				if cm := w.discardComment.Peek(); cm != nil {
					w.deleteComment(cm)
					w.discardComment.Set(nil)
				}
			}},
		)

		// Unsaved edits confirmation
		ui.AlertDialog(w.unsavedDialog, w.t("alert.unsaved_title"), w.t("alert.unsaved_msg"),
			ui.AlertButton{Label: w.t("commit.cancel"), OnClick: func() { w.unsavedAction = nil }},
			ui.AlertButton{Label: w.t("diff.discard"), Destructive: true, OnClick: func() {
				if fn := w.unsavedAction; fn != nil {
					w.unsavedAction = nil
					fn()
				}
			}},
		)

		// AI Fix confirmation
		ui.AlertDialog(w.aiFixConfirmOpen, w.aiFixConfirmTitle, w.aiFixConfirmMsg,
			ui.AlertButton{Label: w.t("commit.cancel"), OnClick: func() { w.aiFixConfirmAction = nil }},
			ui.AlertButton{Label: w.t("ai.fix_confirm_btn"), OnClick: func() {
				if fn := w.aiFixConfirmAction; fn != nil {
					w.aiFixConfirmAction = nil
					fn()
				}
			}},
		)
	})
}

func (w *window) toolbar() {
	c := ui.Current()
	t := c.Theme()
	pal := paletteFor(t)
	bar := c.TitleBar()

	modeTab := func(label func() string, ic *ui.SVG, active func() bool, onClick func(), shortcut string) {
		btn := ui.ButtonBase().Label(label).
			Tooltip(func() string {
				if shortcut == "" {
					return label()
				}
				return label() + " (" + shortcut + ")"
			}).
			Style(
				s.Padding(4, 10),
				s.Radius(radiusSm),
				s.Gap(5),
				s.Align(s.Center),
				s.NoShrink(true),
				s.Background(func() s.Color {
					if active() {
						return pal.surfaceElevated
					}
					return s.Transparent
				}),
				s.Hover(s.Background(pal.hover)),
			).OnClick(onClick)
		btn.Children(func() {
			ui.Icon(ic).Style(s.Width(13), s.Height(13), s.TextColor(func() s.Color {
				if active() {
					return pal.inkPrimary
				}
				return s.Palette.TextMuted
			}))
			ui.Text(label).Style(s.FontSize(fontBody), s.SingleLine(true),
				s.FontWeight(func() s.Weight {
					if active() {
						return s.Semibold
					}
					return s.Regular
				}),
				s.TextColor(func() s.Color {
					if active() {
						return pal.inkPrimary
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
		iconButton(iconSidebar, func() string {
			if w.compactGitLayout() {
				return w.t("git.toggle_refs")
			}
			return w.t("shortcuts.toggle_sidebar") + " (⌘⇧B)"
		}).OnClick(w.toggleSidebar)

		// Repo / plan path (capped width so it never crowds center mode tabs; clickable for repo switcher)
		ui.ButtonBase().Label(func() string { return w.t("toolbar.switch_repo") }).Tooltip(func() string { return w.repoPathLabel() + " · " + w.t("toolbar.switch_repo") }).
			Style(s.Padding(3, 6), s.Radius(radiusSm), s.MaxWidth(200), s.Shrink(1), s.MinWidth(0), s.Overflow(s.Clip), s.Hover(s.Background(pal.hover))).
			OnClick(func() { w.repoSwitcherOpen.Set(true) }).Children(func() {
			ui.Row().Style(s.Gap(0), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Text(func() string {
					if w.sourceSig.Get().kind == sourcePlan {
						return shortDirLabelFor(filepath.Dir(abbreviateHome(w.planPath.Get())))
					}
					if w.repo != nil {
						return shortDirLabelFor(filepath.Dir(abbreviateHome(w.repo.Root)))
					}
					return ""
				}).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				ui.Text(func() string {
					if w.sourceSig.Get().kind == sourcePlan {
						return filepath.Base(w.planPath.Get())
					}
					if w.repo != nil {
						return filepath.Base(w.repo.Root)
					}
					return "Godiff"
				}).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.NoWrap(true), s.NoShrink(true))
			})
		})

		ui.Show(w.loadingSig, func() {
			ui.Spinner().Style(s.Width(13), s.Height(13))
		}, nil)

		ui.Box().Style(s.Grow(1))

		// Center 4-workspace segmented pill (Changes | Git | PRs | ✦ AI)
		ui.Show(func() bool { return w.sourceSig.Get().kind != sourcePlan }, func() {
			ui.Row().Style(s.Padding(3), s.Radius(radiusMd), s.Background(pal.pill), s.Gap(2), s.NoShrink(true)).Children(func() {
				// Changes (Working Tree) with live uncommitted count badge
				chActive := func() bool { return w.tab.Get() == 0 }
				ui.ButtonBase().Label(func() string { return w.t("tab.tree") }).Tooltip(func() string { return w.t("tab.tree") + " (⌘1)" }).
					Style(
						s.Padding(4, 10),
						s.Radius(radiusSm),
						s.Gap(5),
						s.Align(s.Center),
						s.NoShrink(true),
						s.Background(func() s.Color {
							if chActive() {
								return pal.surfaceElevated
							}
							return s.Transparent
						}),
						s.Hover(s.Background(pal.hover)),
					).OnClick(w.switchToFiles).Children(func() {
					ui.Icon(iconTree).Style(s.Width(13), s.Height(13), s.TextColor(func() s.Color {
						if chActive() {
							return pal.inkPrimary
						}
						return s.Palette.TextMuted
					}))
					ui.Text(func() string { return w.t("tab.tree") }).Style(s.FontSize(fontBody), s.SingleLine(true),
						s.FontWeight(func() s.Weight {
							if chActive() {
								return s.Semibold
							}
							return s.Regular
						}),
						s.TextColor(func() s.Color {
							if chActive() {
								return pal.inkPrimary
							}
							return s.Palette.TextMuted
						}),
					)
					ui.Show(func() bool {
						return w.sourceSig.Get().kind == sourceWorkingTree && len(w.filesSig.Get()) > 0
					}, func() {
						ui.Text(func() string { return fmt.Sprintf("%d", len(w.filesSig.Get())) }).
							Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.FontWeight(s.Semibold),
								s.Padding(1, 5), s.Radius(radiusSm),
								s.Background(s.Palette.Accent.Alpha(0.14)), s.TextColor(s.Palette.Accent))
					}, nil)
					// Stale dot: external changes are pending reload.
					// Shown regardless of the banner's dismissed state.
					ui.Show(w.dirtyWorktreeSig, func() {
						ui.Box().Style(s.Width(7), s.Height(7), s.Radius(radiusPill), s.Background(s.Palette.Accent))
					}, nil)
				})

				modeTab(func() string { return w.t("tab.git") }, iconBranch, func() bool {
					return w.tab.Get() == 1
				}, w.switchToGit, "⌘2")

				modeTab(func() string { return w.t("tab.reviews") }, iconPull, func() bool {
					return w.tab.Get() == 2
				}, w.switchToPulls, "⌘3")

				// 4th equal workspace tab: ✦ AI Studio (with live running indicator)
				aiActive := func() bool { return w.tab.Get() == 3 }
				ui.ButtonBase().Label(func() string { return w.t("tab.ai") }).
					Tooltip(func() string { return w.t("tab.ai_tip") + " (⌘4)" }).
					Style(
						s.Padding(4, 10),
						s.Radius(radiusSm),
						s.Gap(5),
						s.Align(s.Center),
						s.NoShrink(true),
						s.Background(func() s.Color {
							if aiActive() {
								return pal.surfaceElevated
							}
							return s.Transparent
						}),
						s.Hover(s.Background(pal.hover)),
					).OnClick(w.switchToAI).Children(func() {
					ui.Dynamic(func() {
						_ = w.aiTick.Get()
						if w.runningAIJobCount() > 0 {
							ui.Spinner().Style(s.Width(12), s.Height(12))
						} else {
							ui.Icon(iconSparkle).Style(s.Width(13), s.Height(13), s.TextColor(func() s.Color {
								if aiActive() {
									return pal.violet
								}
								return s.Palette.TextMuted
							}))
						}
					})
					ui.Text(func() string { return w.t("tab.ai") }).Style(s.FontSize(fontBody), s.SingleLine(true),
						s.FontWeight(func() s.Weight {
							if aiActive() {
								return s.Semibold
							}
							return s.Regular
						}),
						s.TextColor(func() s.Color {
							if aiActive() {
								return pal.violet
							}
							return s.Palette.TextMuted
						}),
					)
				})
			})
		}, nil)

		ui.Box().Style(s.Grow(1))

		// Branch & source chips
		ui.Show(func() bool {
			src := w.sourceSig.Get()
			return w.branchSig.Get() != "" && src.kind != sourcePull && src.kind != sourceMergeRequest && src.kind != sourcePlan
		}, func() {
			ui.ButtonBase().Label(w.branchSig).Tooltip(func() string { return w.t("toolbar.branch_sync") }).
				Style(s.Padding(3, 8), s.Radius(radiusPill), s.Background(pal.pill), s.Hover(s.Background(pal.hover)), s.NoShrink(true)).
				OnClick(func() {
					w.refreshGitWorkflow()
					w.branchPopOpen.Set(true)
				}).Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Icon(iconBranch).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
					ui.Text(w.branchSig).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true), s.MaxWidth(130))
					ui.Dynamic(func() {
						st := w.branchStatusSig.Get()
						if st.Ahead > 0 {
							ui.Textf("↑%d", st.Ahead).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(pal.addText))
						}
						if st.Behind > 0 {
							ui.Textf("↓%d", st.Behind).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(pal.ref))
						}
					})
				})
			})
		}, nil)

		ui.Dynamic(func() {
			src := w.sourceSig.Get()
			_ = w.pullTick.Get()
			switch src.kind {
			case sourceCommit:
				chip(pal, iconCommit, shortHash(src.ref), pal.ref)
			case sourceCommits:
				chip(pal, iconCommit, w.tf("git.commits_chip", len(strings.Split(src.ref, ","))), pal.ref)
			case sourceBranch:
				chip(pal, iconBranch, "vs "+src.ref, pal.muted)
			case sourceRange:
				chip(pal, iconCommit, src.ref, pal.ref)
			case sourcePull:
				_, n := src.pull()
				chip(pal, iconPull, fmt.Sprintf("PR #%d", n), pal.ref)
			case sourceMergeRequest:
				_, n := src.mergeRequest()
				chip(pal, iconMerge, fmt.Sprintf("MR !%d", n), pal.ref)
			case sourcePlan:
				chip(pal, iconFile, "Plan", pal.muted)
			case sourceStash:
				chip(pal, iconStash, src.ref, pal.ref)
			}
		})

		ui.Show(func() bool {
			return w.repo != nil && w.sourceSig.Get().kind != sourceWorkingTree && w.tab.Get() == 0
		}, func() {
			ui.Button(func() string { return "← " + w.t("nav.working_tree") }).Tooltip(func() string { return w.t("toolbar.return_worktree") }).OnClick(func() {
				w.setSource(w.launchWorkTree())
			})
		}, nil)

		ui.Show(w.diffPaneVisible, func() {
			// Roost grouped capsule actions
			roostCapsule(pal, func() {
				ui.Show(func() bool { return w.sourceSig.Get().kind == sourceWorkingTree }, func() {
					ui.ButtonBase().Label(func() string { return w.t("toolbar.staging_label") }).Tooltip(func() string { return w.t("toolbar.split_staged") }).
						Style(s.Width(26), s.Height(24), s.Radius(radiusPill), s.Align(s.Center), s.Justify(s.Center),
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
						ui.Icon(iconLayers).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color {
							if w.settingsSig.Get().SplitStagedUnstaged {
								return s.Palette.Accent
							}
							return s.Palette.TextMuted
						}))
					})
					roostCapsuleDivider(pal)
				}, nil)

				ui.ButtonBase().Label(func() string {
					if w.settingsSig.Get().DiffStyle == "unified" {
						return w.t("toolbar.unified")
					}
					return w.t("toolbar.side_by_side")
				}).Tooltip(func() string { return w.t("toolbar.toggle_diff_style") }).
					Style(s.Width(26), s.Height(24), s.Radius(radiusPill), s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.Background(pal.hover))).
					OnClick(toggleLayout).
					Children(func() {
						ui.Icon(func() *ui.SVG {
							if w.settingsSig.Get().DiffStyle == "unified" {
								return iconUnified
							}
							return iconSplit
						}).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
					})
				roostCapsuleDivider(pal)

				ui.ButtonBase().Label(func() string { return w.t("toolbar.find") + " (⌘F)" }).Tooltip(func() string { return w.t("toolbar.find") + " (⌘F)" }).
					Style(s.Width(26), s.Height(24), s.Radius(radiusPill), s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.Background(pal.hover))).
					OnClick(func() {
						w.finding.Update(func(v bool) bool { return !v })
					}).Children(func() {
					ui.Icon(iconSearch).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
				})
			})
		}, nil)

		roostCapsule(pal, func() {
			ui.ButtonBase().Label(func() string { return w.t("toolbar.copy_comments") }).Tooltip(func() string {
				if len(w.commentsSig.Get()) == 0 {
					return w.t("toolbar.copy_comments_empty_tip")
				}
				return w.t("toolbar.copy_comments_tip")
			}).
				Disabled(func() bool { return len(w.commentsSig.Get()) == 0 }).
				Style(s.Height(24), s.Padding(0, 7), s.Radius(radiusPill), s.Gap(4), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(pal.hover))).
				OnClick(w.copyComments).
				Children(func() {
					ui.Icon(iconComment).Style(s.Width(13), s.Height(13), s.TextColor(func() s.Color {
						if len(w.commentsSig.Get()) > 0 {
							return s.Palette.Accent
						}
						return s.Palette.TextMuted
					}))
					ui.Show(func() bool { return len(w.commentsSig.Get()) > 0 }, func() {
						ui.Text(func() string { return fmt.Sprintf("%d", len(w.commentsSig.Get())) }).
							Style(s.FontSize(fontSmall), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
					}, nil)
				})
			ui.Show(func() bool {
				return len(w.commentsSig.Get()) > 0 && w.sourceSig.Get().kind == sourceWorkingTree && w.repo != nil
			}, func() {
				roostCapsuleDivider(pal)
				ui.ButtonBase().Label(func() string { return w.t("comment.fix_all") }).Tooltip(func() string { return w.t("comment.fix_all_tip") }).
					Style(s.Height(24), s.Padding(0, 7), s.Radius(radiusPill), s.Gap(4), s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.Background(pal.hover))).
					OnClick(func() {
						w.fixCommentsWithAI(w.comments, w.tfPeek("comment.fix_all_label", w.pendingComments()))
					}).
					Children(func() {
						ui.Icon(iconSparkle).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Accent))
					})
			}, nil)
			roostCapsuleDivider(pal)
			ui.ButtonBase().Label(func() string { return w.t("menu.export_html") }).Tooltip(func() string { return w.t("menu.export_html") }).
				Style(s.Width(26), s.Height(24), s.Radius(radiusPill), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(pal.hover))).
				OnClick(w.exportShareDialog).
				Children(func() {
					ui.Icon(iconShare).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
				})
			roostCapsuleDivider(pal)
			ui.ButtonBase().Label(func() string { return w.t("toolbar.command_bar") + " (⌘K)" }).Tooltip(func() string { return w.t("toolbar.command_bar") + " (⌘K)" }).
				Style(s.Width(26), s.Height(24), s.Radius(radiusPill), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(pal.hover))).
				OnClick(func() {
					if w.cmdState != nil && w.cmdState.Open != nil {
						w.cmdState.Open.Set(true)
					}
				}).
				Children(func() {
					ui.Icon(iconCommand).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
				})
			roostCapsuleDivider(pal)
			ui.ButtonBase().Label(func() string { return w.t("menu.shortcuts") + " (⇧/)" }).Tooltip(func() string { return w.t("menu.shortcuts") + " (⇧/)" }).
				Style(s.Width(26), s.Height(24), s.Radius(radiusPill), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(pal.hover))).
				OnClick(func() { w.helpOpen.Set(true) }).
				Children(func() {
					ui.Icon(iconHelp).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
				})
			roostCapsuleDivider(pal)
			ui.ButtonBase().Label(func() string { return w.t("toolbar.settings") + " (⌘,)" }).Tooltip(func() string { return w.t("toolbar.settings") + " (⌘,)" }).
				Style(s.Width(26), s.Height(24), s.Radius(radiusPill), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(pal.hover))).
				OnClick(w.openSettings).
				Children(func() {
					ui.Icon(iconSettings).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
				})
		})
	})
}

// shortDirLabelFor renders a directory for the toolbar's muted prefix:
// at most the last two segments, so the repo name beside it stays the
// readable part. The full path lives in the button tooltip.
func shortDirLabelFor(dir string) string {
	if dir == "" || dir == "." || dir == "/" {
		return ""
	}
	dir = strings.TrimSuffix(dir, "/")
	parts := strings.Split(dir, "/")
	if len(parts) > 4 || len(dir) > 22 {
		return "…/" + parts[len(parts)-1] + "/"
	}
	return dir + "/"
}

func (w *window) repoPathLabel() string {
	if w.sourceSig != nil && w.sourceSig.Peek().kind == sourcePlan {
		return abbreviateHome(w.planPath.Get())
	}
	if w.repo != nil {
		return abbreviateHome(w.repo.Root)
	}
	return "Godiff"
}

func (w *window) mainArea() {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		w.conflictBanner(pal)
		ui.Show(w.diffPaneVisible, w.findBar, nil)

		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				if w.commitOpen.Get() {
					w.commitView()
					return
				}
				src := w.sourceSig.Get()
				if src.kind == sourcePlan {
					w.planSurface()
					return
				}
				tab := w.tab.Get()
				if tab == 3 {
					w.aiStudioMain(pal)
					return
				}
				if tab == 2 && src.kind != sourcePull && src.kind != sourceMergeRequest {
					w.reviewsEmptySurface(pal)
					return
				}
				if tab == 1 && src.kind != sourceCommit && src.kind != sourceCommits && src.kind != sourceBranch && src.kind != sourceRange && src.kind != sourceStash {
					w.gitEmptySurface(pal)
					return
				}
				w.gitAnalysisBar(pal)
				w.worktreeChangedBanner(pal)
				if w.gitAnalysisPane.Get() > 0 {
					w.diffSurface()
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
				w.diffSurface()
			})
		})

		w.gitStatusBar(pal)
	})
}

func (w *window) worktreeChangedBanner(pal *palette) {
	ui.Show(func() bool {
		return w.dirtyWorktreeSig.Get() && !w.bannerDismissedSig.Get()
	}, func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(8, 16),
			s.Gap(10),
			s.Align(s.Center),
			s.NoShrink(true),
			s.Background(pal.headerBg),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(pal.ref.Alpha(0.35)),
		).Children(func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(radiusPill), s.Background(pal.ref), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(func() string { return w.t("diff.worktree_changed") }).
					Style(s.FontSize(fontSubhead), s.FontWeight(s.Semibold), s.SingleLine(true))
				ui.Show(func() bool { return len(w.changedFilesSig.Get()) > 0 }, func() {
					ui.Text(func() string { return w.changedSummaryText() }).
						Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(0))
				}, nil)
			})
			ui.PrimaryButton(func() string { return w.t("diff.reload") }).OnClick(w.reloadChanges)
			ui.Button(func() string { return w.t("shortcuts.close") }).OnClick(w.dismissWorktreeNotice)
		})
	}, nil)
}

func (w *window) loadingSurface() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
		ui.Spinner().Style(s.Width(22), s.Height(22))
		ui.Text(func() string {
			if s := w.loadStatusSig.Get(); s != "" {
				return s
			}
			return w.t("empty.loading_changes")
		}).Style(s.FontSize(fontSubhead), s.TextColor(s.Palette.TextMuted))
	})
}

func (w *window) errorSurface(err error) {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
		ui.Icon(iconAlert).Style(s.Width(26), s.Height(26), s.TextColor(pal.delText))
		ui.Text(func() string { return w.t("empty.load_failed") }).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold))
		ui.Text(err.Error()).Style(s.FontSize(fontSubhead), s.TextColor(s.Palette.TextMuted))
		ui.PrimaryButton(func() string { return w.t("empty.try_again") }).OnClick(w.refresh)
	})
}

func (w *window) emptySurface() {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
		ui.Dynamic(func() {
			src := w.sourceSig.Get()
			cm := w.commitSig.Get()
			if src.kind == sourceCommit && cm != nil {
				w.commitBanner(cm)
			} else if src.kind == sourceCommits {
				w.multiCommitBanner(pal, w.commitsSig.Get())
			} else if src.kind == sourceBranch && src.ref != "" {
				w.branchCompareBanner(pal, src.ref)
			} else if src.kind == sourceStash && src.ref != "" {
				w.stashBanner(pal, src.ref)
			}
		})
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
			ui.Icon(iconCheckCircle).Style(s.Width(30), s.Height(30), s.TextColor(s.Palette.TextMuted))
			ui.Text(func() string {
				switch w.sourceSig.Get().kind {
				case sourceCommit, sourceCommits:
					return w.t("git.empty_commit")
				case sourceBranch:
					return w.t("git.empty_branch_diff")
				case sourceStash:
					return w.t("git.empty_stash")
				default:
					return w.t("empty.no_changes")
				}
			}).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold))
			ui.Show(func() bool {
				return w.sourceSig.Get().kind == sourceWorkingTree
			}, func() {
				ui.Text(func() string { return w.t("empty.clean_worktree") }).Style(s.FontSize(fontSubhead), s.TextColor(s.Palette.TextMuted))
			}, nil)
			ui.Show(func() bool {
				return w.repo != nil && w.sourceSig.Get().kind == sourceWorkingTree
			}, func() {
				ui.Dynamic(func() {
					commits := w.historySig.Get()
					curBranch := w.branchSig.Get()
					ui.Row().Style(s.Gap(8), s.PaddingTop(6), s.Wrap(true), s.Justify(s.Center)).Children(func() {
						if len(commits) > 0 {
							latest := commits[0]
							ui.PrimaryButton(fmt.Sprintf("%s (%s)", w.t("empty.review_latest"), latest.Short)).OnClick(func() {
								w.setSource(source{kind: sourceCommit, ref: latest.Hash})
							})
						}
						for _, base := range []string{"main", "master"} {
							if curBranch != "" && curBranch != base {
								if _, err := w.repo.Resolve(base); err == nil {
									b := base
									ui.Button(w.tf("empty.compare_branch", b)).OnClick(func() {
										w.setSource(source{kind: sourceBranch, ref: b})
									})
									break
								}
							}
						}
						ui.Button(w.t("empty.browse_history")).OnClick(w.switchToHistory)
					})
				})
			}, nil)
		})
	})
}

func (w *window) gitEmptySurface(pal *palette) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(24)).Children(func() {
		ui.Icon(iconBranch).Style(s.Width(32), s.Height(32), s.TextColor(s.Palette.TextMuted))
		ui.Text(w.t("git.empty_workspace_title")).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold))
		ui.Text(w.t("git.empty_workspace_desc")).Style(s.FontSize(fontSubhead), s.TextColor(s.Palette.TextMuted))
		ui.Dynamic(func() {
			commits := w.historySig.Get()
			if len(commits) > 0 {
				latest := commits[0]
				ui.PrimaryButton(fmt.Sprintf("%s (%s)", w.t("git.inspect_latest"), latest.Short)).OnClick(func() {
					w.setSource(source{kind: sourceCommit, ref: latest.Hash})
				})
			}
		})
	})
}

func (w *window) reviewsEmptySurface(pal *palette) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(24)).Children(func() {
		ui.Icon(iconPull).Style(s.Width(32), s.Height(32), s.TextColor(s.Palette.TextMuted))
		ui.Text(w.t("pr.empty_workspace_title")).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold))
		ui.Text(w.t("pr.empty_workspace_desc")).Style(s.FontSize(fontSubhead), s.TextColor(s.Palette.TextMuted))
		ui.PrimaryButton(w.t("pr.open_by_number")).OnClick(func() {
			if w.gl.ok() {
				w.openDialog(dialogMerge)
			} else {
				w.openDialog(dialogPull)
			}
		})
	})
}

// shortcuts binds the shortcuts of the registry; see shortcuts.go.
func (w *window) shortcuts() {
	w.registerShortcuts()
}

func (w *window) diffPaneVisible() bool {
	src := w.sourceSig.Get()
	tab := w.tab.Get()
	return src.kind != sourcePlan && !w.commitOpen.Get() && w.gitAnalysisPane.Get() == 0 && (tab == 0 || tab == w.workspaceTabForSource(src))
}

// reviewSurfaceVisible reports whether the main area shows a diff, so that
// the hunk and comment shortcuts only act on what the user sees.
func (w *window) reviewSurfaceVisible() bool {
	if w.commitOpen.Peek() || w.anyDialogOpen() || w.gitAnalysisPane.Peek() != 0 {
		return false
	}
	src := w.sourceSig.Peek()
	if src.kind == sourcePlan {
		return false
	}
	switch w.tab.Peek() {
	case 3:
		return false
	case 2:
		if src.kind != sourcePull && src.kind != sourceMergeRequest {
			return false
		}
	case 1:
		switch src.kind {
		case sourceCommit, sourceCommits, sourceBranch, sourceRange, sourceStash:
		default:
			return false
		}
	}
	if w.loadErrSig.Peek() != nil {
		return false
	}
	return len(w.filesSig.Peek()) > 0
}

func (w *window) compactGitLayout() bool {
	return w.ctx != nil && w.tab.Get() == 1 && !w.commitOpen.Get() && w.sourceSig.Get().kind != sourcePlan && w.ctx.Size().Get().Width < 1120
}

func (w *window) toggleSidebar() {
	if w.compactGitLayout() {
		w.compactGitRefs.Update(func(v bool) bool { return !v })
		return
	}
	next := !w.sidebarShown.Peek()
	w.sidebarShown.Set(next)
	state.setLayout(w.sidebarWidth.Peek(), next)
}

func (w *window) repoSwitcherDialog() {
	ui.Dialog(w.repoSwitcherOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 460)...).Children(func() {
			roostDialogHeader(pal, iconFolderOpen, func() string { return w.t("repo.switch_title") }, func() { w.repoSwitcherOpen.Set(false) })
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(260)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					recents := state.recent()
					if len(recents) == 0 {
						ui.Text(w.t("repo.no_recent")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Padding(8))
					}
					for _, root := range recents {
						r := root
						isCur := w.repo != nil && w.repo.Root == r
						ui.ButtonBase().Label(r).Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(radiusMd),
							s.Background(func() s.Color {
								if isCur {
									return pal.rowSelected
								}
								return s.Transparent
							}),
							s.Hover(s.Background(pal.hover))).OnClick(func() {
							w.repoSwitcherOpen.Set(false)
							if !isCur {
								go openRecent(r)
							}
						}).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch), s.Gap(8)).Children(func() {
								if isCur {
									roostAccentBar(s.Palette.Accent)
								}
								ui.Icon(iconFolder).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.AlignSelf(s.Center))
								ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
									ui.Text(filepath.Base(r)).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.SingleLine(true))
									ui.Text(abbreviateHome(r)).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
								})
							})
						})
					}
				})
			})
			ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button(w.t("shortcuts.close")).OnClick(func() { w.repoSwitcherOpen.Set(false) })
				ui.PrimaryButton(w.t("menu.open_folder")).OnClick(func() {
					w.repoSwitcherOpen.Set(false)
					openFolder()
				})
			})
		})
	})
}

func (w *window) shortcutsHelp() {
	ui.Dialog(w.helpOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 860)...).Children(func() {
			ui.Dynamic(func() {
				roostDialogHeader(pal, nil, w.t("shortcuts.title"), func() { w.helpOpen.Set(false) })
				ui.TextInput(w.shortcutsQuery).Placeholder(func() string { return w.t("shortcuts.filter") }).Label(func() string { return w.t("shortcuts.filter") }).Style(s.Width(s.Fill))
				// The rows come from the shortcut registry, so the panel cannot
				// drift from the keys the window binds. Two columns keep every
				// section on screen at once; the scroll view is only a safety
				// net for short windows.
				defs := effectiveShortcutDefs(w.settingsSnapshot())
				query := strings.ToLower(strings.TrimSpace(w.shortcutsQuery.Get()))
				match := func(d shortcutDef) bool {
					if query == "" {
						return true
					}
					hay := strings.ToLower(w.t(d.Help) + " " + shortcutKeycap(d) + " " + d.ID)
					return strings.Contains(hay, query)
				}
				anyVisible := false
				for _, d := range defs {
					if match(d) {
						anyVisible = true
						break
					}
				}
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(640)).Children(func() {
					if !anyVisible {
						ui.Text(w.t("shortcuts.no_matches")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Padding(12))
						return
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(28), s.Align(s.Start)).Children(func() {
						for _, col := range [][]string{{secNav, secGit}, {secDiff, secAI}} {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4), s.PaddingRight(8)).Children(func() {
								for _, sec := range col {
									var visible []shortcutDef
									for _, def := range defs {
										if def.Section == sec && match(def) {
											visible = append(visible, def)
										}
									}
									if len(visible) == 0 {
										continue
									}
									ui.Text(w.t(sec)).Style(s.FontSize(fontSmall), s.FontWeight(s.Bold),
										s.TextColor(s.Palette.TextMuted), s.PaddingTop(6))
									for _, def := range visible {
										d := def
										ui.Row().Style(s.Align(s.Center), s.Padding(2, 0), s.Gap(8)).Children(func() {
											ui.Row().Style(s.Width(100), s.NoShrink(true)).Children(func() {
												roostKeycap(pal, shortcutKeycap(d))
											})
											ui.Text(w.t(d.Help)).Style(s.FontSize(fontBody), s.Grow(1))
										})
									}
								}
							})
						}
					})
				})
				ui.Row().Style(s.Justify(s.End)).Children(func() {
					ui.Button(w.t("shortcuts.close")).OnClick(func() { w.helpOpen.Set(false) })
				})
			})
		})
	})
}

func iconButton[T ui.StringValue](ic *ui.SVG, label T) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).
		Style(s.Width(28), s.Height(28), s.Radius(radiusSm), s.Align(s.Center), s.Justify(s.Center),
			s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() {
			ui.Icon(ic).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
		})
}

func chip[T ui.StringValue](pal *palette, ic *ui.SVG, text T, col s.Color) {
	ui.Row().Style(s.Gap(5), s.Padding(3, 8), s.Radius(radiusPill), s.Align(s.Center),
		s.Background(pal.pill), s.NoShrink(true)).Children(func() {
		ui.Icon(ic).Style(s.Width(12), s.Height(12), s.TextColor(col))
		ui.Text(text).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(col))
	})
}

func (w *window) anyDialogOpen() bool {
	sigs := []*ui.Signal[bool]{
		w.settingsOpen, w.helpOpen, w.dialogOpen, w.globalSearchOpen,
		w.repoSwitcherOpen, w.askAIOpen, w.commitPickerOpen, w.branchPopOpen,
		w.submitOpen, w.mergePROpen, w.mergeMROpen, w.createPROpen,
		w.fileHistoryOpen, w.blameOpen, w.addWorktreeOpen, w.rewordOpen, w.squashOpen,
		w.defOpen, w.discardOpen, w.unsavedDialog,
		w.newBranchOpen, w.renameBranchOpen, w.stashSaveOpen, w.newTagOpen,
		w.resetDialogOpen, w.discardFileOpen, w.gitConfirmOpen, w.aiFixConfirmOpen,
	}
	for _, sig := range sigs {
		if sig != nil && sig.Peek() {
			return true
		}
	}
	return w.cmdState != nil && w.cmdState.Open != nil && w.cmdState.Open.Peek()
}

// formatShortDate is a commit's date as the history list shows it: one
// shape for every commit, so the column lines up.
func formatShortDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

func timeNow() time.Time {
	if c := ui.Current(); c != nil {
		return c.Now()
	}
	return time.Now()
}
