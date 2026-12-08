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

var cardRadius float32 = 12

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
				rightArea := func() {
					if isGit3Col {
						ui.Split(w.gitLogWidth, func() {
							w.gitLogPane(pal)
						}, func() {
							w.mainArea()
						}).Limits(ui.SplitLimits{FirstMin: 260, FirstMax: 520}).Reset(340).
							Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
						return
					}
					w.mainArea()
				}
				right := w.settingsSig.Get().SidebarPosition == "right"
				ui.Show(w.sidebarShown, func() {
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

	modeTab := func(label func() string, ic *ui.SVG, active func() bool, onClick func()) {
		btn := ui.ButtonBase().Label(label).
			Style(
				s.Padding(4, 10),
				s.Radius(7),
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
			ui.Text(label).Style(s.FontSize(12), s.SingleLine(true),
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
		iconButton(iconSidebar, "Toggle sidebar (⌘⇧B)").OnClick(w.toggleSidebar)

		// Repo / plan path (capped width so it never crowds center mode tabs; clickable for repo switcher)
		ui.ButtonBase().Label(func() string { return w.t("toolbar.switch_repo") }).Tooltip(func() string { return w.t("toolbar.switch_repo") }).
			Style(s.Padding(3, 6), s.Radius(6), s.MaxWidth(200), s.Shrink(1), s.MinWidth(0), s.Overflow(s.Clip), s.Hover(s.Background(pal.hover))).
			OnClick(func() { w.repoSwitcherOpen.Set(true) }).Children(func() {
			ui.Row().Style(s.Gap(0), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Text(func() string {
					if w.sourceSig.Get().kind == sourcePlan {
						return filepath.Dir(abbreviateHome(w.planPath.Get())) + "/"
					}
					if w.repo != nil {
						return filepath.Dir(abbreviateHome(w.repo.Root)) + "/"
					}
					return ""
				}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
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
		})

		ui.Show(w.loadingSig, func() {
			ui.Spinner().Style(s.Width(13), s.Height(13))
		}, nil)

		ui.Box().Style(s.Grow(1))

		// Center 4-workspace segmented pill (Changes | Git | PRs | ✦ AI)
		ui.Show(func() bool { return w.sourceSig.Get().kind != sourcePlan }, func() {
			ui.Row().Style(s.Padding(3), s.Radius(10), s.Background(pal.pill), s.Gap(2), s.NoShrink(true)).Children(func() {
				// Changes (Working Tree) with live uncommitted count badge
				chActive := func() bool { return w.tab.Get() == 0 }
				ui.ButtonBase().Label(func() string { return w.t("tab.tree") }).
					Style(
						s.Padding(4, 10),
						s.Radius(7),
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
					ui.Text(func() string { return w.t("tab.tree") }).Style(s.FontSize(12), s.SingleLine(true),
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
							Style(s.Font(w.codeFont()), s.FontSize(10), s.FontWeight(s.Semibold),
								s.Padding(1, 5), s.Radius(6),
								s.Background(s.Palette.Accent.Alpha(0.14)), s.TextColor(s.Palette.Accent))
					}, nil)
				})

				modeTab(func() string { return w.t("tab.git") }, iconBranch, func() bool {
					return w.tab.Get() == 1
				}, w.switchToGit)

				modeTab(func() string { return w.t("tab.reviews") }, iconPull, func() bool {
					return w.tab.Get() == 2
				}, w.switchToPulls)

				// 4th equal workspace tab: ✦ AI Studio (with live running indicator)
				aiActive := func() bool { return w.tab.Get() == 3 }
				ui.ButtonBase().Label(func() string { return w.t("tab.ai") }).
					Tooltip(func() string { return w.t("tab.ai_tip") }).
					Style(
						s.Padding(4, 10),
						s.Radius(7),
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
					ui.Text(func() string { return w.t("tab.ai") }).Style(s.FontSize(12), s.SingleLine(true),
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
				Style(s.Padding(3, 8), s.Radius(12), s.Background(pal.pill), s.Hover(s.Background(pal.hover)), s.NoShrink(true)).
				OnClick(func() {
					w.refreshGitWorkflow()
					w.branchPopOpen.Set(true)
				}).Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Icon(iconBranch).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
					ui.Text(w.branchSig).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true), s.MaxWidth(130))
					ui.Dynamic(func() {
						st := w.branchStatusSig.Get()
						if st.Ahead > 0 {
							ui.Textf("↑%d", st.Ahead).Style(s.Font(w.codeFont()), s.FontSize(10), s.TextColor(pal.addText))
						}
						if st.Behind > 0 {
							ui.Textf("↓%d", st.Behind).Style(s.Font(w.codeFont()), s.FontSize(10), s.TextColor(pal.ref))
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

		// Roost grouped capsule actions
		roostCapsule(pal, func() {
			ui.Show(func() bool { return w.sourceSig.Get().kind == sourceWorkingTree }, func() {
				ui.ButtonBase().Label("Staging").Tooltip(func() string { return w.t("toolbar.split_staged") }).
					Style(s.Width(26), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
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
				Style(s.Width(26), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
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
				Style(s.Width(26), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(pal.hover))).
				OnClick(func() {
					w.finding.Update(func(v bool) bool { return !v })
				}).Children(func() {
				ui.Icon(iconSearch).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			})
		})

		roostCapsule(pal, func() {
			ui.ButtonBase().Label(func() string { return w.t("toolbar.copy_comments") }).Tooltip(func() string { return w.t("toolbar.copy_comments_tip") }).
				Disabled(func() bool { return len(w.commentsSig.Get()) == 0 }).
				Style(s.Height(24), s.Padding(0, 7), s.Radius(12), s.Gap(4), s.Align(s.Center), s.Justify(s.Center),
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
							Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
					}, nil)
				})
			roostCapsuleDivider(pal)
			ui.ButtonBase().Label(func() string { return w.t("menu.export_html") }).Tooltip(func() string { return w.t("menu.export_html") }).
				Style(s.Width(26), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(pal.hover))).
				OnClick(w.exportShareDialog).
				Children(func() {
					ui.Icon(iconShare).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
				})
			roostCapsuleDivider(pal)
			ui.ButtonBase().Label(func() string { return w.t("toolbar.settings") + " (⌘,)" }).Tooltip(func() string { return w.t("toolbar.settings") + " (⌘,)" }).
				Style(s.Width(26), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(pal.hover))).
				OnClick(w.openSettings).
				Children(func() {
					ui.Icon(iconSettings).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
				})
		})
	})
}

func (w *window) mainArea() {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		w.conflictBanner(pal)
		w.findBar()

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

func (w *window) loadingSurface() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
		ui.Spinner().Style(s.Width(22), s.Height(22))
		ui.Text(func() string {
			if s := w.loadStatusSig.Get(); s != "" {
				return s
			}
			return w.t("empty.loading_changes")
		}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func (w *window) errorSurface(err error) {
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
		ui.Icon(iconAlert).Style(s.Width(26), s.Height(26), s.TextColor(pal.delText))
		ui.Text(func() string { return w.t("empty.load_failed") }).Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text(err.Error()).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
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
			}).Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Show(func() bool {
				return w.sourceSig.Get().kind == sourceWorkingTree
			}, func() {
				ui.Text(func() string { return w.t("empty.clean_worktree") }).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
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
		ui.Text(w.t("git.empty_workspace_title")).Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text(w.t("git.empty_workspace_desc")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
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
		ui.Text(w.t("pr.empty_workspace_title")).Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text(w.t("pr.empty_workspace_desc")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Button(w.t("pr.open_by_number")).OnClick(func() {
			if w.gl.ok() {
				w.openDialog(dialogMerge)
			} else {
				w.openDialog(dialogPull)
			}
		})
	})
}

func (w *window) shortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { w.cmdState.Open.Update(func(v bool) bool { return !v }) })
	ui.Shortcut(ui.Cmd, ui.KeyF, func() { w.finding.Set(true) })
	ui.Shortcut(ui.Cmd, ui.KeyS, w.saveAll)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyB, w.toggleSidebar)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyI, w.reviewWithAI)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyW, w.toggleWalkthrough)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyO, w.openCurrent)
	ui.Shortcut(ui.Cmd, ui.KeyR, w.refresh)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyF, func() { w.globalSearchOpen.Update(func(v bool) bool { return !v }) })
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { w.openSettings() })
	ui.Shortcut(ui.Cmd, ui.Key1, w.switchToFiles)
	ui.Shortcut(ui.Cmd, ui.Key2, w.switchToGit)
	ui.Shortcut(ui.Cmd, ui.Key3, w.switchToPulls)
	ui.Shortcut(ui.Cmd, ui.Key4, w.switchToAI)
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
	ui.Shortcut(ui.Shift, ui.KeySlash, func() {
		if !c.FocusTakesText() {
			w.helpOpen.Update(func(v bool) bool { return !v })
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
	ui.Shortcut(0, ui.KeyEnter, func() {
		if c.FocusTakesText() || len(w.files) == 0 || w.tab.Peek() == 3 || w.commitOpen.Peek() || w.anyDialogOpen() {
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

func (w *window) repoSwitcherDialog() {
	ui.Dialog(w.repoSwitcherOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 460)...).Children(func() {
			roostDialogHeader(pal, iconFolderOpen, func() string { return w.t("repo.switch_title") }, func() { w.repoSwitcherOpen.Set(false) })
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(260)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					recents := state.recent()
					if len(recents) == 0 {
						ui.Text(w.t("repo.no_recent")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8))
					}
					for _, root := range recents {
						r := root
						isCur := w.repo != nil && w.repo.Root == r
						ui.ButtonBase().Label(r).Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(9),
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
									ui.Text(filepath.Base(r)).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.SingleLine(true))
									ui.Text(abbreviateHome(r)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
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
		panel.Style(roostDialogPanelStyle(pal, 520)...).Children(func() {
			ui.Dynamic(func() {
				roostDialogHeader(pal, nil, w.t("shortcuts.title"), func() { w.helpOpen.Set(false) })
				sections := []struct {
				title string
				rows  [][2]string
			}{
				{
					title: w.t("shortcuts.sec.nav"),
					rows: [][2]string{
						{"⌘K", w.t("shortcuts.cmd_bar")},
						{"⌘P", w.t("shortcuts.filter_files")},
						{"⌘1 / ⌘2 / ⌘3 / ⌘4", w.t("shortcuts.switch_tabs")},
						{"⌘⇧B", w.t("shortcuts.toggle_sidebar")},
						{"?", w.t("shortcuts.show_help")},
					},
				},
				{
					title: w.t("shortcuts.sec.diff"),
					rows: [][2]string{
						{"⌘F / ⌘⇧F", w.t("shortcuts.find_global")},
						{"J / K", w.t("shortcuts.next_hunk")},
						{"F12 / ⌘Click", w.t("shortcuts.go_def")},
						{"⌘S", w.t("shortcuts.save_edits")},
						{"⌥Z", w.t("shortcuts.word_wrap")},
						{"⌘⇧O", w.t("shortcuts.open_editor")},
						{"⌘R", w.t("shortcuts.refresh")},
					},
				},
				{
					title: w.t("shortcuts.sec.ai"),
					rows: [][2]string{
						{"⌘⇧I", w.t("shortcuts.review_ai")},
						{"⌘⇧W", w.t("shortcuts.toggle_wt")},
						{"N / ⇧N", w.t("shortcuts.next_note")},
						{"⌘,", w.t("shortcuts.open_settings")},
					},
				},
			}
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(400)).Children(func() {
				ui.Column().Style(s.Gap(10), s.PaddingRight(8)).Children(func() {
					for _, sec := range sections {
						ui.Text(sec.title).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.PaddingTop(2))
						for _, r := range sec.rows {
							ui.Row().Style(s.Align(s.Center), s.Padding(3, 0), s.Gap(10)).Children(func() {
								ui.Row().Style(s.Width(160), s.NoShrink(true)).Children(func() {
									roostKeycap(pal, r[0])
								})
								ui.Text(r[1]).Style(s.FontSize(12), s.Grow(1))
							})
						}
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

func (w *window) anyDialogOpen() bool {
	sigs := []*ui.Signal[bool]{
		w.settingsOpen, w.helpOpen, w.dialogOpen, w.globalSearchOpen,
		w.repoSwitcherOpen, w.askAIOpen, w.commitPickerOpen, w.branchPopOpen,
		w.submitOpen, w.mergePROpen, w.defOpen, w.discardOpen, w.unsavedDialog,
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

func timeNow() time.Time {
	if c := ui.Current(); c != nil {
		return c.Now()
	}
	return time.Now()
}
