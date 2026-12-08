package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) aiStudioSidebar(pal *palette) {
	roostSidebarHeader(pal, func() string { return w.t("tab.ai") }, func() string {
		_ = w.aiTick.Get()
		if n := len(w.listAISessions()); n > 0 {
			return fmt.Sprintf("%d", n)
		}
		return ""
	}, func() {
		roostCircleIconButton(pal, iconPlus, func() string { return w.t("ai.new_session") }).
			Menu(func(m *ui.Menu) {
				m.Item(w.tPeek("wt.scope_worktree")).OnClick(func() {
					w.newAISessionForSource(w.launchWorkTree(), w.aiViewMode.Peek(), false)
				})
				m.Item(w.tPeek("wt.scope_commits")).OnClick(func() {
					w.openCommitPicker()
				})
				if w.source.kind != sourceWorkingTree && w.source.kind != sourcePlan {
					m.Separator()
					curSrc := w.source
					m.Item(w.tfPeek("ai.new_for_current", w.sourceScopeLabel(curSrc))).OnClick(func() {
						w.newAISessionForSource(curSrc, w.aiViewMode.Peek(), false)
					})
				}
			})
	})

	// 2-tab segmented pill: Sessions | Outline
	ui.Box().Style(s.Padding(0, 10, 8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(3), s.Radius(10), s.Background(pal.pill), s.Gap(2)).Children(func() {
			tabKeys := []string{"ai.tab_sessions", "ai.tab_outline"}
			for idx, key := range tabKeys {
				i := idx
				k := key
				ui.ButtonBase().Label(func() string { return w.t(k) }).Style(
					s.Grow(1), s.MinWidth(0), s.Padding(4, 6), s.Radius(7),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(func() s.Color {
						if w.aiSidebarTab.Get() == i {
							return pal.surfaceElevated
						}
						return s.Transparent
					}),
					s.Hover(s.Background(pal.hover)),
				).OnClick(func() { w.aiSidebarTab.Set(i) }).Children(func() {
					ui.Text(func() string { return w.t(k) }).Style(
						s.FontSize(11), s.SingleLine(true),
						s.FontWeight(func() s.Weight {
							if w.aiSidebarTab.Get() == i {
								return s.Semibold
							}
							return s.Regular
						}),
						s.TextColor(func() s.Color {
							if w.aiSidebarTab.Get() == i {
								return pal.inkPrimary
							}
							return s.Palette.TextMuted
						}),
					)
				})
			}
		})
	})

	ui.Dynamic(func() {
		if w.aiSidebarTab.Get() == 0 {
			w.aiSessionsListSidebar(pal)
			return
		}
		w.aiOutlineSidebar(pal)
	})
}

func (w *window) aiSessionsListSidebar(pal *palette) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Box().Style(s.Padding(0, 10, 6)).Children(func() {
			ui.TextInput(w.aiSessionQuery).Placeholder(func() string { return w.t("ai.search_history") }).Style(s.Width(s.Fill))
		})
		// Full-width Roost 3-segment filter pill (All | Review | Tour)
		ui.Box().Style(s.Padding(0, 10, 6)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(3), s.Radius(9), s.Background(pal.pill), s.Gap(2)).Children(func() {
				filterKeys := []string{"ai.filter_all", "ai.filter_review", "ai.filter_tour"}
				for idx, key := range filterKeys {
					i := idx
					k := key
					ui.ButtonBase().Label(func() string { return w.t(k) }).Style(
						s.Grow(1), s.MinWidth(0), s.Padding(3, 6), s.Radius(6),
						s.Align(s.Center), s.Justify(s.Center),
						s.Background(func() s.Color {
							if w.aiSessionFilter.Get() == i {
								return pal.surfaceElevated
							}
							return s.Transparent
						}),
						s.Hover(s.Background(pal.hover)),
					).OnClick(func() { w.aiSessionFilter.Set(i) }).Children(func() {
						ui.Text(func() string { return w.t(k) }).Style(
							s.FontSize(11), s.SingleLine(true),
							s.FontWeight(func() s.Weight {
								if w.aiSessionFilter.Get() == i {
									return s.Semibold
								}
								return s.Regular
							}),
							s.TextColor(func() s.Color {
								if w.aiSessionFilter.Get() == i {
									return pal.inkPrimary
								}
								return s.Palette.TextMuted
							}),
						)
					})
				}
			})
		})

		// Count + Clear All row on its own line so nothing clips at 292px sidebar width
		ui.Dynamic(func() {
			_ = w.aiTick.Get()
			total := len(w.listAISessions())
			if total == 0 {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 12, 6), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(w.tf("ai.sessions_count", total)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				ui.ButtonBase().Label(w.t("ai.clear_all_history")).Tooltip(w.t("ai.clear_all_history")).
					Style(s.Padding(2, 6), s.Radius(5), s.Hover(s.Background(pal.hover))).
					OnClick(w.clearAllAISessions).
					Children(func() {
						ui.Text(w.t("ai.clear_all_history")).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					})
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 10, 12, 8), s.Gap(3)).Children(func() {
				ui.Dynamic(func() {
					_ = w.aiTick.Get()
					filter := w.aiSessionFilter.Get()
					q := strings.ToLower(strings.TrimSpace(w.aiSessionQuery.Get()))
					activeID := w.activeAISessionID.Get()
					sessions := w.listAISessions()

					var shown []*aiSessionRuntime
					for _, rt := range sessions {
						sess := rt.session
						hasRev := sess.Review != nil || rt.reviewJob.running
						hasTour := (sess.Walkthrough != nil && len(sess.Walkthrough.Steps) > 0) || rt.tourJob.running
						if filter == 1 && !hasRev {
							continue
						}
						if filter == 2 && !hasTour {
							continue
						}
						if q != "" {
							hay := strings.ToLower(sess.Title + " " + sess.ScopeLabel)
							if sess.Review != nil {
								hay += " " + strings.ToLower(sess.Review.Agent+" "+sess.Review.OverallSummary)
							}
							if sess.Walkthrough != nil {
								hay += " " + strings.ToLower(sess.Walkthrough.Agent+" "+sess.Walkthrough.Title)
							}
							if !strings.Contains(hay, q) {
								continue
							}
						}
						shown = append(shown, rt)
					}

					if len(shown) == 0 {
						ui.Text(w.t("ai.history_empty")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(16, 8))
						return
					}

					for _, rt := range shown {
						item := rt
						sess := item.session
						active := sess.ID == activeID
						w.renderAISessionCard(pal, item, active, filter)
					}
				})
			})
		})
	})
}

func (w *window) renderAISessionCard(pal *palette, rt *aiSessionRuntime, active bool, filter int) {
	sess := rt.session
	title := sess.Title
	if filter == 1 && sess.Review != nil {
		if t := firstNoteLine(sess.Review.OverallSummary); t != "" {
			title = t
		}
	} else if filter == 2 && sess.Walkthrough != nil && strings.TrimSpace(sess.Walkthrough.Title) != "" {
		title = strings.TrimSpace(sess.Walkthrough.Title)
	}
	if title == "" {
		title = sess.ScopeLabel
	}
	hasRev := sess.Review != nil
	hasTour := sess.Walkthrough != nil && len(sess.Walkthrough.Steps) > 0
	running := rt.anyRunning()

	noteCount := 0
	if sess.Review != nil {
		for _, g := range sess.Review.Groups {
			noteCount += len(g.FileNotes) + len(g.LineNotes)
		}
	}
	stepCount := 0
	if sess.Walkthrough != nil {
		stepCount = len(sess.Walkthrough.Steps)
	}

	barCol := s.Palette.Accent
	if filter == 2 || rt.tourJob.running || (!hasRev && hasTour) {
		barCol = pal.violet
	}

	ui.Row().Style(
		s.Width(s.Fill), s.Padding(7, 8), s.Radius(8), s.Align(s.Center), s.Gap(6),
		s.Overflow(s.Clip),
		s.Background(func() s.Color {
			if active {
				return pal.rowSelected
			}
			return s.Transparent
		}),
		s.Hover(s.Background(pal.hover)),
	).OnClick(func() {
		if filter == 1 {
			w.selectAISessionInMode(sess.ID, aiModeReview)
		} else if filter == 2 {
			w.selectAISessionInMode(sess.ID, aiModeWalkthrough)
		} else {
			w.selectAISession(sess.ID)
		}
	}).Children(func() {
		ui.Box().Style(s.Width(3), s.Height(22), s.Radius(2), s.NoShrink(true),
			s.Background(func() s.Color {
				if active {
					return barCol
				}
				return s.Transparent
			}))

		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center)).Children(func() {
				if running {
					ui.Spinner().Style(s.Width(11), s.Height(11))
				}
				ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(sess.ScopeLabel).Style(s.Font(w.codeFont()), s.FontSize(10), s.TextColor(pal.ref), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				if hasRev || rt.reviewJob.running {
					lbl := w.t("ai.badge_review")
					if rt.reviewJob.running {
						lbl = w.t("ai.running_badge")
					} else if noteCount > 0 {
						lbl = fmt.Sprintf("%s·%d", lbl, noteCount)
					}
					ui.Text(lbl).Style(s.FontSize(9), s.FontWeight(s.Semibold), s.Padding(1, 5), s.Radius(4),
						s.Background(s.Palette.Accent.Alpha(0.14)), s.TextColor(s.Palette.Accent), s.NoShrink(true))
				}
				if hasTour || rt.tourJob.running {
					lbl := w.t("ai.badge_walkthrough")
					if rt.tourJob.running {
						lbl = w.t("ai.running_badge")
					} else if stepCount > 0 {
						lbl = fmt.Sprintf("%s·%d", lbl, stepCount)
					}
					ui.Text(lbl).Style(s.FontSize(9), s.FontWeight(s.Semibold), s.Padding(1, 5), s.Radius(4),
						s.Background(pal.violet.Alpha(0.14)), s.TextColor(pal.violet), s.NoShrink(true))
				}
				ui.Box().Style(s.Grow(1))
				if !sess.UpdatedAt.IsZero() {
					ui.Text(w.formatRelativeTime(sess.UpdatedAt)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				}
			})
		})

		ui.ButtonBase().Label(w.t("ai.delete_history")).Tooltip(w.t("ai.delete_history")).
			Style(s.Padding(4), s.Radius(5), s.NoShrink(true), s.Hover(s.Background(pal.hover))).
			OnClick(func() { w.deleteAISession(sess.ID) }).
			Children(func() {
				ui.Icon(iconClose).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
			})
	})
}

func (w *window) aiOutlineSidebar(pal *palette) {
	ui.Box().Style(s.Padding(0, 10, 8)).Children(func() {
		ui.TextInput(w.filter).Placeholder(func() string { return w.t("sidebar.filter_files") }).Style(s.Width(s.Fill))
	})

	ui.Dynamic(func() {
		_ = w.aiTick.Get()
		_ = w.filesSig.Get()
		mode := w.aiViewMode.Get()
		activeID := w.activeAISessionID.Get()
		rt := w.aiSessions[activeID]
		q := strings.ToLower(strings.TrimSpace(w.filter.Get()))
		files := w.filesSig.Peek()

		if rt == nil || rt.session == nil {
			ui.Column().Style(s.Grow(1), s.Padding(16, 14), s.Gap(6)).Children(func() {
				ui.Text(w.t("ai.outline_empty")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			return
		}

		if mode == aiModeWalkthrough {
			if rt.session.Walkthrough == nil || len(rt.session.Walkthrough.Steps) == 0 {
				ui.Column().Style(s.Grow(1), s.Padding(16, 14), s.Gap(6)).Children(func() {
					ui.Text(w.t("wt.empty_sidebar_hint")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			w.walkthroughOutlineSidebar(pal, rt, files, q)
			return
		}

		// Review outline: Groups & Line notes
		an := rt.session.Review
		if an == nil {
			ui.Column().Style(s.Grow(1), s.Padding(16, 14), s.Gap(6)).Children(func() {
				ui.Text(w.t("ai.outline_review_hint")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			return
		}
		sameSource := w.sourceSig.Get() == rt.session.Source()
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Padding(4, 10, 16), s.Gap(10)).Children(func() {
				for _, g := range an.Groups {
					grp := g
					ui.Column().Style(s.Gap(3)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(2, 4)).Children(func() {
							ui.Text(grp.Label).Style(s.FontSize(11), s.FontWeight(s.Bold), s.Grow(1), s.SingleLine(true))
							if grp.Critical {
								ui.Text(w.t("diff.critical")).Style(s.FontSize(9), s.FontWeight(s.Semibold),
									s.Padding(1, 5), s.Radius(4), s.Background(pal.delBg), s.TextColor(pal.delText))
							}
						})
						for _, p := range grp.FilePaths {
							path := p
							if q != "" && !strings.Contains(strings.ToLower(path), q) {
								continue
							}
							ui.Row().Style(s.Padding(4, 8), s.Radius(6), s.Gap(6), s.Align(s.Center),
								s.Hover(s.Background(pal.hover))).OnClick(func() {
								if sameSource {
									w.jumpToFileLine(path, 0)
								}
							}).Children(func() {
								ui.Icon(iconFile).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								ui.Text(filepathBase(path)).Style(s.FontSize(11), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							})
						}
						for _, fn := range grp.FileNotes {
							fnote := fn
							if q != "" && !strings.Contains(strings.ToLower(fnote.Path+" "+fnote.Text), q) {
								continue
							}
							ui.Row().Style(s.Padding(4, 8), s.Radius(6), s.Gap(6), s.Align(s.Center),
								s.Background(pal.pill), s.Hover(s.Background(pal.hover))).OnClick(func() {
								if sameSource {
									w.jumpToFileLine(fnote.Path, 0)
								}
							}).Children(func() {
								ui.Text(w.t("ai.file_note_badge")).Style(s.FontSize(9), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent), s.NoShrink(true))
								ui.Text(firstNoteLine(fnote.Text)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							})
						}
						for _, ln := range grp.LineNotes {
							note := ln
							if q != "" && !strings.Contains(strings.ToLower(note.Path+" "+note.Text), q) {
								continue
							}
							ui.Row().Style(s.Padding(4, 8), s.Radius(6), s.Gap(6), s.Align(s.Center),
								s.Background(pal.pill), s.Hover(s.Background(pal.hover))).OnClick(func() {
								if sameSource {
									w.jumpToFileLine(note.Path, note.Line)
								}
							}).Children(func() {
								ui.Text(fmt.Sprintf("L%d", note.Line)).Style(s.Font(w.codeFont()), s.FontSize(10), s.TextColor(s.Palette.Accent), s.NoShrink(true))
								ui.Text(firstNoteLine(note.Text)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							})
						}
					})
				}
			})
		})
	})
}

func filepathBase(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

func (w *window) aiStudioMain(pal *palette) {
	ui.Dynamic(func() {
		_ = w.aiTick.Get()
		_ = w.filesSig.Get()
		_ = w.sourceSig.Get()
		activeID := w.activeAISessionID.Get()
		rt := w.aiSessions[activeID]

		if rt == nil || rt.session == nil {
			w.aiStudioLauncher(pal)
			return
		}

		mode := w.aiViewMode.Get()
		src := rt.session.Source()

		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(pal.appBg)).Children(func() {
			// Unified Context Header Bar
			ui.Row().Style(s.Padding(8, 16), s.Gap(10), s.Align(s.Center), s.NoShrink(true),
				s.Background(pal.headerBg), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.cardBorder)).Children(func() {
				// Target Scope Pill + Change Scope
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(rt.session.ScopeLabel).Style(s.Font(w.codeFont()), s.FontSize(11), s.FontWeight(s.Semibold),
						s.Padding(3, 8), s.Radius(6), s.Background(s.Palette.Accent.Alpha(0.12)), s.TextColor(s.Palette.Accent))
					ui.Button(w.t("wt.switch_scope")).Menu(func(m *ui.Menu) {
						m.Item(w.tPeek("wt.scope_worktree")).OnClick(func() {
							w.newAISessionForSource(w.launchWorkTree(), w.aiViewMode.Peek(), false)
						})
						m.Item(w.tPeek("wt.scope_commits")).OnClick(func() {
							w.openCommitPicker()
						})
					})
				})

				ui.Box().Style(s.Grow(1))

				// Centered Mode Switcher: [ AI Review | AI Walkthrough ]
				ui.Row().Style(s.Padding(3), s.Radius(10), s.Background(pal.pill), s.Gap(2), s.NoShrink(true)).Children(func() {
					modes := []struct {
						id      int
						key     string
						hasData bool
						running bool
					}{
						{aiModeReview, "ai.mode_review", rt.session.Review != nil, rt.reviewJob.running},
						{aiModeWalkthrough, "ai.mode_walkthrough", rt.session.Walkthrough != nil && len(rt.session.Walkthrough.Steps) > 0, rt.tourJob.running},
					}
					for _, md := range modes {
						mItem := md
						active := mode == mItem.id
						ui.ButtonBase().Label(w.t(mItem.key)).Style(
							s.Padding(4, 12), s.Radius(7), s.Gap(5), s.Align(s.Center), s.NoShrink(true),
							s.Background(func() s.Color {
								if active {
									return pal.surfaceElevated
								}
								return s.Transparent
							}),
							s.Hover(s.Background(pal.hover)),
						).OnClick(func() {
							w.aiViewMode.Set(mItem.id)
						}).Children(func() {
							if mItem.running {
								ui.Spinner().Style(s.Width(11), s.Height(11))
							} else if mItem.hasData {
								col := s.Palette.Accent
								if mItem.id == aiModeWalkthrough {
									col = pal.violet
								}
								ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(col))
							}
							ui.Text(w.t(mItem.key)).Style(
								s.FontSize(12), s.SingleLine(true),
								s.FontWeight(func() s.Weight {
									if active {
										return s.Semibold
									}
									return s.Regular
								}),
								s.TextColor(func() s.Color {
									if active {
										return pal.inkPrimary
									}
									return s.Palette.TextMuted
								}),
							)
						})
					}
				})

				ui.Box().Style(s.Grow(1))

				// Open in Diff Workspace
				ui.Button(w.t("ai.open_in_diff")).OnClick(func() {
					w.openSourceInWorkspace(src)
				})

				// Overflow menu
				ui.ButtonBase().Label(w.t("wt.options")).Tooltip(w.t("wt.options")).
					Style(s.Width(28), s.Height(28), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.Background(pal.hover))).
					Children(func() {
						ui.Icon(iconMore).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
					}).
					Menu(func(m *ui.Menu) {
						if mode == aiModeWalkthrough {
							m.Item(w.t("wt.show_overview")).Checked(rt.session.ShowOverview).OnClick(func() {
								rt.session.ShowOverview = !rt.session.ShowOverview
								w.saveAISession(rt)
							})
							if rt.session.Walkthrough != nil {
								m.Item(w.t("ai.copy_for_ai")).OnClick(func() {
									if c := ui.Current(); c != nil {
										c.WriteClipboard(formatWalkthroughForAI(rt.session.Walkthrough, rt.session.ScopeLabel))
										c.Toast(w.tPeek("ai.copied_walkthrough"))
									}
								})
							}
							m.Item(w.t("wt.regenerate")).Disabled(rt.tourJob.running).OnClick(func() {
								if rt.session.Walkthrough != nil {
									w.newAISessionForSource(src, aiModeWalkthrough, true)
								} else {
									w.runSessionWalkthrough(rt)
								}
							})
						} else {
							if rt.session.Review != nil {
								m.Item(w.t("ai.copy_for_ai")).OnClick(func() {
									if c := ui.Current(); c != nil {
										st := w.settingsSnapshot()
										c.WriteClipboard(formatAnalysisForAI(rt.session.Review, rt.session.ScopeLabel, st.ReviewCommentsPrefix, activeLang(st), false))
										c.Toast(w.tPeek("ai.copied_review"))
									}
								})
								if rt.session.Review.CriticalFindings() > 0 {
									m.Item(w.t("ai.copy_critical_for_ai")).OnClick(func() {
										if c := ui.Current(); c != nil {
											st := w.settingsSnapshot()
											c.WriteClipboard(formatAnalysisForAI(rt.session.Review, rt.session.ScopeLabel, st.ReviewCommentsPrefix, activeLang(st), true))
											c.Toast(w.tPeek("ai.copied_critical"))
										}
									})
								}
							}
							m.Item(w.t("ai.rerun")).Disabled(rt.reviewJob.running).OnClick(func() {
								if rt.session.Review != nil {
									w.newAISessionForSource(src, aiModeReview, true)
								} else {
									w.runSessionReview(rt)
								}
							})
						}
						m.Item(w.t("menu.export_html")).OnClick(w.exportShareDialog)
						m.Separator()
						m.Item(w.t("ai.delete_session")).OnClick(func() {
							w.deleteAISession(rt.session.ID)
						})
					})
			})

			// Body
			if mode == aiModeWalkthrough {
				w.renderAIWalkthroughView(pal, rt)
			} else {
				w.renderAIReviewView(pal, rt)
			}
		})
	})
}

func (w *window) aiStudioLauncher(pal *palette) {
	files := w.filesSig.Peek()
	src := w.currentTargetSource()
	var fileCount, adds, dels int
	for _, f := range files {
		if !f.Directory {
			fileCount++
			adds += f.Additions
			dels += f.Deletions
		}
	}

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.appBg), s.Padding(24)).Children(func() {
		ui.Column().Style(s.MaxWidth(600), s.Width(s.Fill), s.Padding(32, 36), s.Radius(14), s.Gap(18),
			s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder),
			s.Shadow(s.BoxShadow{Y: 3, Blur: 14, Color: s.RGBA(0, 0, 0, 0.06)})).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(40), s.Height(40), s.Radius(10), s.Align(s.Center), s.Justify(s.Center),
					s.Background(s.Palette.Accent.Alpha(0.12)), s.NoShrink(true)).Children(func() {
					ui.Icon(iconSparkle).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.Accent))
				})
				ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
					ui.Text(w.t("ai.studio_title")).Style(s.FontSize(18), s.FontWeight(s.Bold))
					ui.Text(w.t("ai.studio_desc")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(w.t("wt.target_label")).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				ui.Text(w.sourceScopeLabel(src)).Style(s.FontSize(11), s.FontWeight(s.Semibold),
					s.Padding(3, 8), s.Radius(6), s.Background(s.Palette.Accent.Alpha(0.12)), s.TextColor(s.Palette.Accent))
				ui.Box().Style(s.Grow(1))
				ui.Button(w.t("wt.switch_scope")).Menu(func(m *ui.Menu) {
					m.Item(w.tPeek("wt.scope_worktree")).OnClick(func() {
						w.setSource(w.launchWorkTree())
					})
					m.Item(w.tPeek("wt.scope_commits")).OnClick(func() {
						w.openCommitPicker()
					})
				})
			})

			if fileCount > 0 {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(8, 12), s.Radius(8), s.Background(pal.headerBg),
					s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
					ui.Text(plural(fileCount, "file")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
					ui.Textf("+%d", adds).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.addText))
					ui.Textf("−%d", dels).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.delText))
					ui.Box().Style(s.Grow(1))
					if w.settingsSnapshot().SkipNoiseFiles {
						ui.Text(w.t("wt.smart_noise")).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					}
				})
			} else {
				ui.Row().Style(s.Padding(10, 12), s.Radius(8), s.Gap(10), s.Align(s.Center), s.Background(pal.headerBg),
					s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
					ui.Text(w.t("wt.no_uncommitted_hint")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1))
					ui.Button(w.t("wt.scope_commits")).OnClick(w.openCommitPicker)
				})
			}

			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				w.agentMenu()
				w.modelMenu()
				ui.Box().Style(s.Grow(1))
				ui.Button(w.t("wt.generate")).Disabled(fileCount == 0).OnClick(func() {
					w.openAIForSource(src, aiModeWalkthrough, true)
				})
				ui.PrimaryButton(w.t("toolbar.review_ai")).Disabled(fileCount == 0).OnClick(func() {
					w.openAIForSource(src, aiModeReview, true)
				})
			})
		})
	})
}
