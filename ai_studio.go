package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) aiStudioSidebar(pal *palette) {
	roostSidebarHeader(pal, func() string { return w.t("tab.ai") }, func() string { return "" }, nil)
	ui.Column().Style(s.Padding(10), s.Gap(10), s.Width(s.Fill)).Children(func() {
		ui.TextInput(w.aiSessionQuery).Placeholder(func() string { return w.t("ai.search_history") }).Style(s.Width(s.Fill))
		ui.Segmented(w.aiSessionFilter, w.t("ai.filter_all"), w.t("ai.filter_review"), w.t("ai.filter_tour"))
		ui.Checkbox(w.historyCombinations, w.t("ai.only_sets"))
		ui.Text(w.t("ai.only_sets_tip")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
		ui.Button(w.t("ai.return_workspace")).OnClick(w.returnFromHistory)
	})
}

func (w *window) aiStudioMain(pal *palette) {
	ui.Dynamic(func() {
		_ = w.aiTick.Get()
		q := strings.ToLower(strings.TrimSpace(w.aiSessionQuery.Get()))
		filter := w.aiSessionFilter.Get()
		setsOnly := w.historyCombinations.Get()
		type entry struct {
			rt   *aiSessionRuntime
			mode int
		}
		groups := map[source][]entry{}
		var order []source
		total := 0
		running := 0
		for _, rt := range w.listAISessions() {
			src := rt.session.Source()
			for mode := 0; mode < 2; mode++ {
				if !rt.hasMode(mode) {
					continue
				}
				total++
				if rt.job(mode).running {
					running++
				}
				if (filter > 0 && filter != mode+1) || (setsOnly && src.kind != sourceCommits) {
					continue
				}
				hay := strings.ToLower(w.scopeTitle(src) + " " + w.scopeSubject(src) + " " + src.ref + " " + w.recordSummary(rt, mode))
				if q != "" && !strings.Contains(hay, q) {
					continue
				}
				if len(groups[src]) == 0 {
					order = append(order, src)
				}
				groups[src] = append(groups[src], entry{rt, mode})
			}
		}
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Padding(14, 20), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(w.t("tab.ai")).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold))
				ui.Text(w.tf("ai.sessions_count", total)).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
				if running > 0 {
					ui.Text(w.tf("ai.tasks_running", running)).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.Accent))
				}
				ui.Box().Style(s.Grow(1))
				ui.Button(w.t("ai.manage")).Menu(func(m *ui.Menu) {
					_, clearable := w.clearableAISessions()
					m.Item(w.t("ai.clear_all_history")).Disabled(clearable == 0).OnClick(func() {
						ids, count := w.clearableAISessions()
						if count == 0 || w.repo == nil {
							return
						}
						w.askGitConfirm(w.tPeek("ai.clear_all_history"), w.tfPeek("ai.confirm_clear", w.repo.Root, count), func() { w.clearAISessions(ids) })
					})
				})
			})
			ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.ScrollView().TrackScroll(w.aiStudioScroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Padding(0, 20, 24), s.Gap(12), s.Width(s.Fill)).Children(func() {
					if len(order) == 0 {
						key := "ai.history_empty"
						if total > 0 {
							key = "ai.history_no_matches"
						}
						ui.Text(w.t(key)).Style(s.Padding(24), s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
					}
					for _, src := range order {
						entries := groups[src]
						counts := [2]int{}
						for _, e := range entries {
							counts[e.mode]++
						}
						ui.Column().Key(fmt.Sprintf("scope:%d:%s", src.kind, src.ref)).Style(s.Width(s.Fill), s.Radius(radiusMd), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
							ui.Row().Style(s.Padding(10, 12), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Background(pal.headerBg)).Children(func() {
								label := "▾ "
								if w.historyCollapsed[src] {
									label = "▸ "
								}
								ui.Button(label + w.scopeTitle(src)).OnClick(func() {
									if w.historyCollapsed == nil {
										w.historyCollapsed = map[source]bool{}
									}
									w.historyCollapsed[src] = !w.historyCollapsed[src]
									w.bumpAITick()
								})
								ui.Text(w.scopeSubject(src)).Style(s.Grow(1), s.MinWidth(0), s.FontSize(fontBody), s.SingleLine(true))
								ui.Text(w.tf("ai.record_counts", counts[0], counts[1])).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
								ui.Button(w.t("ai.open_in_diff")).OnClick(func() { w.openSourceInWorkspace(src); w.gitAnalysisPane.Set(0) })
							})
							if !w.historyCollapsed[src] {
								for _, e := range entries {
									w.renderHistoryRecord(pal, e.rt, e.mode)
								}
							}
						})
					}
				})
				})
				w.backToTopButton(pal, w.aiStudioScroll, false)
			})
		})
	})
}

func (w *window) renderHistoryRecord(pal *palette, rt *aiSessionRuntime, mode int) {
	key := "ai.badge_review"
	delKey := "ai.delete_review"
	if mode == aiModeWalkthrough {
		key = "ai.badge_walkthrough"
		delKey = "ai.delete_tour"
	}
	ui.Row().Key(rt.session.ID+":"+key).Style(s.Padding(10, 14), s.Gap(10), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
		ui.ButtonBase().Label(w.recordLabel(rt, mode)).Style(s.Grow(1), s.MinWidth(0), s.Padding(4), s.Radius(radiusSm), s.Hover(s.Background(pal.hover))).OnClick(func() { w.openHistoryRecord(rt, mode) }).Children(func() {
			ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.Text(w.t(key)+" · "+w.recordLabel(rt, mode)).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold))
				summary := w.recordSummary(rt, mode)
				if rt.job(mode).running {
					summary = rt.job(mode).progress
				}
				if summary != "" {
					ui.Text(summary).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
		})
		if rt.job(mode).running {
			ui.Button(w.t("wt.stop")).OnClick(func() {
				if mode == aiModeReview {
					w.stopSessionReview(rt)
				} else {
					w.stopSessionWalkthrough(rt)
				}
			})
		} else {
			roostMoreMenu(pal, w.t("ai.record_actions")+" · "+w.recordLabel(rt, mode), func(m *ui.Menu) {
				m.Item(w.t(delKey)).Disabled(rt.anyRunning()).OnClick(func() { w.deleteModeRecord(rt, mode) })
			})
		}
	})
}

func filepathBase(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}
