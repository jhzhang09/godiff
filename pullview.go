package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/godiff/internal/github"
	"github.com/egoist/godiff/internal/gitlab"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (w *window) showPulls() {
	w.commitOpen.Set(false)
	w.tab.Set(2)
	w.lastNonAITab = 2
	w.sidebarShown.Set(true)
	if (w.lastPullSource.kind == sourcePull || w.lastPullSource.kind == sourceMergeRequest) && w.source != w.lastPullSource {
		w.setSource(w.lastPullSource)
	}
	if !w.pullsLoaded && !w.pullsLoading {
		w.loadPulls()
	}
}

func (w *window) loadUser() {
	if w.gh.ok() {
		u, err := ghClient().Viewer(context.Background())
		if err == nil && u.Login != "" {
			w.postUI(func() { w.viewer = u })
		}
	} else if w.gl.ok() {
		u, err := glClient(w.gl.repo.Host).Viewer(context.Background())
		if err == nil && u != "" {
			w.postUI(func() { w.viewer = github.User{Login: u} })
		}
	}
}

func (w *window) loadPulls() {
	if w.pullsLoading {
		return
	}
	w.pullsLoading = true
	filterTab := 0
	if w.pullsFilterTab != nil {
		filterTab = w.pullsFilterTab.Peek()
	}
	w.pullTick.Update(func(n int) int { return n + 1 })
	go func() {
		ctx := context.Background()
		var ghList []github.Summary
		var glList []gitlab.Summary
		var err error
		if w.gh.ok() {
			state := "open"
			if filterTab == 3 {
				state = "closed"
			}
			ghList, err = ghClient().Pulls(ctx, w.gh.repo, state)
		} else if w.gl.ok() {
			state := "opened"
			if filterTab == 3 {
				state = "closed"
			}
			glList, err = glClient(w.gl.repo.Host).MergeRequests(ctx, w.gl.repo, state)
		}
		w.postWork(func() {
			w.pullsLoading = false
			w.pullsLoaded = true
			w.pullsErr = err
			if err == nil {
				w.pulls = ghList
				w.mrs = glList
			}
			w.pullTick.Update(func(n int) int { return n + 1 })
		})
	}()
}

func (w *window) pullsTab(pal *palette) {
	ui.Dynamic(func() {
		_ = w.pullTick.Get()
		q := strings.ToLower(strings.TrimSpace(w.pullsFilter.Get()))
		filterTab := 0
		if w.pullsFilterTab != nil {
			filterTab = w.pullsFilterTab.Get()
		}
		if !w.pullsLoaded && !w.pullsLoading && (w.gh.ok() || w.gl.ok()) {
			w.loadPulls()
		}

		countStr := ""
		if w.gh.ok() {
			countStr = fmt.Sprintf("%d", len(w.pulls))
		} else if w.gl.ok() {
			countStr = fmt.Sprintf("%d", len(w.mrs))
		}
		roostSidebarHeader(pal, w.t("tab.reviews"), countStr, func() {
			if w.pullsLoading {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}
			if (w.gh.ok() || w.gl.ok()) && w.repo != nil {
				roostCircleIconButton(pal, iconPlus, w.t("pr.create")).OnClick(w.openCreatePRDialog)
			}
			roostCircleIconButton(pal, iconRefresh, "Refresh").OnClick(w.loadPulls)
		})

		ui.Column().Style(s.Padding(0, 10, 8), s.Gap(6)).Children(func() {
			ui.TextInput(w.pullsFilter).Placeholder(func() string { return w.t("sidebar.filter_pulls") }).Style(s.Width(s.Fill))
			if w.gh.ok() || w.gl.ok() {
				prevTab := filterTab
				ui.Segmented(w.pullsFilterTab,
					w.t("pr.filter_open"),
					w.t("pr.filter_mine"),
					w.t("pr.filter_draft"),
					w.t("pr.filter_closed"),
				).OnChange(func() {
					next := w.pullsFilterTab.Peek()
					if (prevTab == 3) != (next == 3) {
						w.pullsLoaded = false
						w.loadPulls()
					} else {
						w.pullTick.Update(func(n int) int { return n + 1 })
					}
				})
			}
		})

		if !w.gh.ok() && !w.gl.ok() {
			ui.Text(w.t("pr.no_remote")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Padding(4, 12))
			return
		}

		if w.pullsErr != nil {
			ui.Column().Style(s.Padding(16), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(w.pullsErr.Error()).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
				ui.Button(w.t("empty.try_again")).OnClick(w.loadPulls)
			})
			return
		}

		viewer := strings.ToLower(strings.TrimSpace(w.viewer.Login))

		// GitHub PRs
		if w.gh.ok() {
			var items []github.Summary
			for _, p := range w.pulls {
				if filterTab == 1 && viewer != "" && !strings.EqualFold(p.Author.Login, viewer) {
					continue
				}
				if filterTab == 2 && !p.Draft {
					continue
				}
				if q == "" || strings.Contains(strings.ToLower(p.Title), q) || strings.Contains(strings.ToLower(p.Author.Login), q) {
					items = append(items, p)
				}
			}
			sel := w.pullSelSig
			ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.List(items, func(p github.Summary) int { return p.Number }, func(p github.Summary, lr ui.ListRow) {
					barCol := pal.addBar
					if p.Merged {
						barCol = pal.merged
					} else if p.State == "closed" {
						barCol = pal.delBar
					} else if p.Draft {
						barCol = pal.muted
					}
					ui.Row().Style(s.Padding(7, 10, 7, 8), s.Gap(8), s.Radius(radiusMd), s.Align(s.Stretch),
						s.Background(func() s.Color {
							if lr.Selected() {
								return pal.rowSelected
							}
							return s.Transparent
						}),
						s.Hover(s.Background(pal.hover))).OnClick(func() {
						w.commitOpen.Set(false)
						w.setSource(pullSource(w.gh.repo, p.Number))
					}).Children(func() {
						roostAccentBar(barCol)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								ic, col := iconPull, barCol
								if p.Draft {
									ic = iconPullDraft
								}
								ui.Icon(ic).Style(s.Width(13), s.Height(13), s.TextColor(col), s.NoShrink(true))
								ui.Text(p.Title).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Grow(1))
							})
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Textf("#%d", p.Number).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.ref))
								ui.Text(p.Author.Login).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
								if !p.UpdatedAt.IsZero() {
									ui.Text(func() string { return w.formatRelativeTime(p.UpdatedAt) }).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
								}
								switch p.ReviewDecision {
								case "approved":
									ui.Text("✓").Style(s.FontSize(fontSmall), s.FontWeight(s.Bold), s.TextColor(pal.addBar))
								case "changes_requested":
									ui.Text("!").Style(s.FontSize(fontSmall), s.FontWeight(s.Bold), s.TextColor(pal.delBar))
								}
								if p.Checks != "" {
									dotCol := map[string]s.Color{"success": pal.addBar, "failure": pal.delBar, "pending": pal.ref}[p.Checks]
									ui.Box().Style(s.Width(7), s.Height(7), s.Radius(radiusXs), s.Background(dotCol)).Tooltip(func() string { return w.tf("pr.checks_tooltip", p.Checks) })
								}
							})
						})
					})
				}).Select(sel).Label(func() string { return w.t("pr.list_label") }).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 10, 0, 6)).TrackScroll(w.pullsListScroll)
				w.backToTopButton(pal, w.pullsListScroll, true)
			})
			return
		}

		// GitLab MRs
		if w.gl.ok() {
			var items []gitlab.Summary
			for _, m := range w.mrs {
				if filterTab == 1 && viewer != "" && !strings.EqualFold(m.Author.Username, viewer) {
					continue
				}
				if filterTab == 2 && !m.Draft {
					continue
				}
				if q == "" || strings.Contains(strings.ToLower(m.Title), q) || strings.Contains(strings.ToLower(m.Author.Username), q) {
					items = append(items, m)
				}
			}
			sel := w.mrSelSig
			ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.List(items, func(m gitlab.Summary) int { return m.IID }, func(m gitlab.Summary, lr ui.ListRow) {
					barCol := pal.addBar
					if m.State == "merged" {
						barCol = pal.merged
					} else if m.State == "closed" {
						barCol = pal.delBar
					} else if m.Draft {
						barCol = pal.muted
					}
					ui.Row().Style(s.Padding(7, 10, 7, 8), s.Gap(8), s.Radius(radiusMd), s.Align(s.Stretch),
						s.Background(func() s.Color {
							if lr.Selected() {
								return pal.rowSelected
							}
							return s.Transparent
						}),
						s.Hover(s.Background(pal.hover))).OnClick(func() {
						w.commitOpen.Set(false)
						w.setSource(mrSource(w.gl.repo, m.IID))
					}).Children(func() {
						roostAccentBar(barCol)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Icon(iconMerge).Style(s.Width(13), s.Height(13), s.TextColor(barCol), s.NoShrink(true))
								ui.Text(m.Title).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Grow(1))
							})
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Textf("!%d", m.IID).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.ref))
								ui.Text(m.Author.Username).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
							})
						})
					})
				}).Select(sel).Label(func() string { return w.t("mr.list_label") }).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 10, 0, 6)).TrackScroll(w.pullsListScroll)
				w.backToTopButton(pal, w.pullsListScroll, true)
			})
		}
	})
}

func (w *window) pullHeaderCard() {
	p := w.pr
	if p == nil || p.meta == nil {
		return
	}
	m := p.meta
	pal := paletteFor(ui.Current().Theme())
	status := m.Status()
	badgeBg, badgeText := pal.viewed.Alpha(0.14), pal.viewed
	switch status {
	case "Draft":
		badgeBg, badgeText = pal.pill, pal.muted
	case "Merged":
		badgeBg, badgeText = pal.merged.Alpha(0.16), pal.merged
	case "Closed":
		badgeBg, badgeText = pal.delBg, pal.delText
	}
	showOutdated := ui.NewSignal(false)
	ui.Column().Style(s.Padding(14, 16), s.Radius(radiusLg), s.Gap(8),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(status).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.Padding(2, 8), s.Radius(radiusMd),
				s.Background(badgeBg), s.TextColor(badgeText))
			ui.Text(fmt.Sprintf("%s  #%d", m.Title, m.Number)).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold), s.Grow(1))
			iconButton(iconCopy, "Copy PR link").OnClick(func() {
				if c := ui.Current(); c != nil {
					c.WriteClipboard(m.HTMLURL)
					c.Toast(w.tf("pr.copied_link", m.Number))
				}
			})
			if w.repo != nil {
				ui.Button(w.t("pr.checkout")).OnClick(w.checkoutPRBranch)
			}
			ui.Button(w.t("pr.submit_review")).OnClick(w.openSubmit)
			if m.State == "open" && !m.Merged {
				ui.Button(w.t("pr.merge")).OnClick(func() { w.mergePROpen.Set(true) })
			}
			ui.Button("GitHub").OnClick(w.openPullOnGitHub)
		})
		if p.reviews != nil && p.reviews.Pending != nil {
			ui.Row().Style(s.Padding(7, 10), s.Radius(radiusMd), s.Gap(8), s.Align(s.Center),
				s.Background(pal.ref.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(pal.ref.Alpha(0.35))).Children(func() {
				ui.Textf("Pending review · %s", plural(p.reviews.PendingComments(), "draft")).
					Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.TextColor(pal.ref), s.Grow(1))
				ui.PrimaryButton(w.t("pr.submit_review")).OnClick(w.openSubmit)
				ui.Button(w.t("pr.discard_pending")).OnClick(func() {
					pend := p.reviews.Pending
					go func() {
						err := ghClient().DiscardReview(context.Background(), w.pr.repo, w.pr.number, pend)
						w.postUI(func() {
							if err != nil {
								w.toastErr("pr.discard_pending_failed", err)
								return
							}
							if rev, err := ghClient().Reviews(context.Background(), w.pr.repo, w.pr.number); err == nil {
								w.pr.reviews = rev
							}
							for _, f := range w.files {
								w.syncFileAnnotations(f.Path)
							}
							w.pullTick.Update(func(n int) int { return n + 1 })
						})
					}()
				})
			})
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Textf("%s wants to merge %s into %s", m.User.Login, m.Head.Ref, m.Base.Ref).
				Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Textf("+%d −%d · %s", m.Additions, m.Deletions, plural(m.ChangedFiles, "file")).
				Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
			if p.reviews != nil && len(p.reviews.Threads) > 0 {
				open := 0
				for _, th := range p.reviews.Threads {
					if !th.Resolved && !th.Outdated {
						open++
					}
				}
				ui.Textf("· %s (%d unresolved)", plural(len(p.reviews.Threads), "thread"), open).
					Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
			}
			if m.Mergeable != nil {
				if *m.Mergeable {
					ui.Text(w.t("pr.mergeable")).Style(s.FontSize(fontMicro), s.Padding(2, 6), s.Radius(radiusSm), s.Background(pal.addBg), s.TextColor(pal.addText))
				} else {
					ui.Text(w.t("pr.conflicts")).Style(s.FontSize(fontMicro), s.Padding(2, 6), s.Radius(radiusSm), s.Background(pal.delBg), s.TextColor(pal.delText))
				}
			}
		})
		if p.checks != nil && p.checks.Total > 0 {
			chkCol := pal.addText
			chkBg := pal.addBg
			if p.checks.Failed > 0 {
				chkCol = pal.delText
				chkBg = pal.delBg
			} else if p.checks.Pending > 0 {
				chkCol = pal.ref
				chkBg = pal.pill
			}
			checksOpen := ui.NewSignal(p.checksOpen)
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.ButtonBase().Label(func() string { return w.t("pr.ci_checks") }).Style(s.Padding(3, 8), s.Radius(radiusSm), s.Background(chkBg)).OnClick(func() {
						next := !checksOpen.Peek()
						checksOpen.Set(next)
						p.checksOpen = next
					}).Children(func() {
						ui.Textf("CI Checks: %d/%d passed · %d failed · %d pending",
							p.checks.Passed, p.checks.Total, p.checks.Failed, p.checks.Pending).
							Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(chkCol))
					})
				})
				ui.Show(checksOpen, func() {
					ui.Column().Style(s.Gap(3), s.Padding(6, 8), s.Radius(radiusSm), s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
						for _, run := range p.checks.Runs {
							r := run
							rCol := pal.addText
							if r.Status != "completed" {
								rCol = pal.ref
							} else if r.Conclusion != "success" && r.Conclusion != "neutral" && r.Conclusion != "skipped" {
								rCol = pal.delText
							}
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text("●").Style(s.FontSize(fontMicro), s.TextColor(rCol))
								ui.Text(r.Name).Style(s.FontSize(fontSmall), s.Grow(1), s.SingleLine(true))
								statusStr := r.Conclusion
								if statusStr == "" {
									statusStr = r.Status
								}
								ui.Text(statusStr).Style(s.FontSize(fontMicro), s.TextColor(rCol))
								if r.HTMLURL != "" {
									ui.Button(func() string { return w.t("pr.details") }).OnClick(func() { mygo.Shell.OpenExternal(r.HTMLURL) })
								}
							})
						}
					})
				}, nil)
			})
		}
		if len(p.commits) > 1 && w.repo != nil {
			opts := []string{w.tf("pr.all_commits", len(p.commits))}
			shaByLabel := map[string]string{opts[0]: ""}
			curLabel := opts[0]
			curSHA := w.prCommitSHA.Peek()
			for _, cm := range p.commits {
				subj, _, _ := strings.Cut(strings.TrimSpace(cm.Commit.Message), "\n")
				lbl := fmt.Sprintf("%s %s", shortHash(cm.SHA), subj)
				if len(lbl) > 56 {
					lbl = lbl[:55] + "…"
				}
				opts = append(opts, lbl)
				shaByLabel[lbl] = cm.SHA
				if cm.SHA == curSHA {
					curLabel = lbl
				}
			}
			selSig := ui.NewSignal(curLabel)
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return w.t("pr.commit_label") }).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
				ui.Select(selSig, opts).OnChange(func() {
					sha := shaByLabel[selSig.Peek()]
					w.prCommitSHA.Set(sha)
					if sha == "" {
						w.refresh()
						return
					}
					go func() {
						st := w.settingsSnapshot()
						dopts := git.Options{ShowWhitespace: st.ShowWhitespace, IgnoreWhitespace: st.IgnoreWhitespace}
						cm, err := w.repo.CommitInfo(sha)
						if err != nil {
							return
						}
						files, err := w.repo.CommitDiff(cm, dopts)
						if err != nil {
							return
						}
						oldRev := ""
						if len(cm.Parents) > 0 {
							oldRev = cm.Parents[0]
						}
						w.postUI(func() {
							states := w.buildFileStates(files, w.source, oldRev, cm.Hash)
							w.files = states
							w.filesSig.Set(states)
							w.treeTick.Update(func(n int) int { return n + 1 })
						})
					}()
				})
			})
		}
		if strings.TrimSpace(m.Body) != "" {
			markdown.View(m.Body, w.markdownOptions())
		}
		if p.reviews != nil {
			var outdated []*github.Thread
			for _, th := range p.reviews.Threads {
				if th.Outdated || th.Line <= 0 {
					outdated = append(outdated, th)
				}
			}
			if len(outdated) > 0 {
				ui.Column().Style(s.Gap(6), s.PaddingTop(4)).Children(func() {
					ui.Button(func() string {
						if showOutdated.Get() {
							return w.tf("pr.hide_outdated", len(outdated))
						}
						return w.tf("pr.show_outdated", len(outdated))
					}).OnClick(func() { showOutdated.Update(func(v bool) bool { return !v }) })
					ui.Show(showOutdated, func() {
						ui.Column().Style(s.Gap(6)).Children(func() {
							for _, th := range outdated {
								ui.Column().Style(s.Padding(8, 10), s.Radius(radiusMd), s.Gap(4),
									s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
									ui.Text(fmt.Sprintf("%s:%d (outdated)", th.Path, th.Line)).
										Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
									for _, cm := range th.Comments {
										ui.Text(cm.Author.Login + ": " + firstNoteLine(cm.Body)).Style(s.FontSize(fontBody))
									}
								})
							}
						})
					}, nil)
				})
			}
		}
	})
}

func (w *window) mergePRDialog() {
	ui.Dialog(w.mergePROpen, func(panel ui.Element) {
		p := w.pr
		if p == nil || p.meta == nil {
			return
		}
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 400)...).Children(func() {
			roostDialogHeader(pal, iconPull, w.tf("pr.merge_title", p.meta.Number), func() { w.mergePROpen.Set(false) })
			ui.Segmented(w.mergePRMethod, w.t("pr.merge_method_merge"), w.t("pr.merge_method_squash"), w.t("pr.merge_method_rebase"))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.mergePROpen.Set(false) })
				ui.PrimaryButton(w.t("pr.confirm_merge")).OnClick(func() {
					method := []string{"merge", "squash", "rebase"}[w.mergePRMethod.Peek()]
					w.mergePROpen.Set(false)
					go func() {
						err := ghClient().MergePull(context.Background(), p.repo, p.number, method, "")
						w.postUI(func() {
							if err != nil {
								w.toastErr("pr.merge_failed", err)
							} else {
								w.toast(w.tf("pr.merged", p.number, method))
								w.refresh()
							}
						})
					}()
				})
			})
		})
	})
}

func (w *window) mrHeaderCard() {
	m := w.mr
	if m == nil || m.meta == nil {
		return
	}
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Padding(14, 16), s.Radius(radiusLg), s.Gap(8),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(m.meta.Status()).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.Padding(2, 7), s.Radius(radiusSm),
				s.Background(pal.viewed.Alpha(0.14)), s.TextColor(pal.viewed))
			ui.Text(fmt.Sprintf("%s  !%d", m.meta.Title, m.iid)).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold), s.Grow(1))
			if m.meta.WebURL != "" {
				iconButton(iconCopy, "Copy MR link").OnClick(func() {
					if c := ui.Current(); c != nil {
						c.WriteClipboard(m.meta.WebURL)
						c.Toast(w.tf("mr.copied_link", m.iid))
					}
				})
			}
			if w.repo != nil {
				ui.Button(w.t("pr.checkout")).OnClick(w.checkoutMRBranch)
			}
			ui.PrimaryButton(w.t("pr.approve")).OnClick(func() {
				go func() {
					err := glClient(m.repo.Host).Approve(context.Background(), m.repo, m.iid)
					w.postUI(func() {
						if c := ui.Current(); c != nil {
							if err != nil {
								c.Toast(w.tf("pr.approve_failed", err.Error()))
							} else {
								c.Toast(w.tf("pr.approved_mr", m.iid))
							}
						}
					})
				}()
			})
			ui.Button(w.t("pr.unapprove")).OnClick(func() {
				go func() {
					err := glClient(m.repo.Host).Unapprove(context.Background(), m.repo, m.iid)
					w.postUI(func() {
						if c := ui.Current(); c != nil {
							if err != nil {
								c.Toast(w.tf("pr.unapprove_failed", err.Error()))
							} else {
								c.Toast(w.tf("pr.unapproved_mr", m.iid))
							}
						}
					})
				}()
			})
			if m.meta.State == "opened" {
				ui.Button(w.t("pr.merge")).OnClick(func() { w.mergeMROpen.Set(true) })
			}
			ui.Button(w.t("pr.comment")).OnClick(w.openSubmit)
			ui.Button("GitLab").OnClick(func() {
				if m.meta.WebURL != "" {
					mygo.Shell.OpenExternal(m.meta.WebURL)
				}
			})
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Textf("%s wants to merge %s into %s", m.meta.Author.Username, m.meta.SourceBranch, m.meta.TargetBranch).
				Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			if m.meta.HeadPipeline != nil {
				pCol := pal.ref
				if m.meta.HeadPipeline.Status == "success" {
					pCol = pal.addText
				} else if m.meta.HeadPipeline.Status == "failed" {
					pCol = pal.delText
				}
				ui.Button(func() string { return w.tf("pr.pipeline", m.meta.HeadPipeline.Status) }).OnClick(func() {
					if m.meta.HeadPipeline.WebURL != "" {
						mygo.Shell.OpenExternal(m.meta.HeadPipeline.WebURL)
					}
				}).Style(s.TextColor(pCol))
			}
		})
		if len(m.jobs) > 0 {
			jobsOpen := ui.NewSignal(m.jobsOpen)
			passed, failed, pending := 0, 0, 0
			for _, j := range m.jobs {
				switch j.Status {
				case "success":
					passed++
				case "failed", "canceled":
					failed++
				default:
					pending++
				}
			}
			jCol, jBg := pal.addText, pal.addBg
			if failed > 0 {
				jCol, jBg = pal.delText, pal.delBg
			} else if pending > 0 {
				jCol, jBg = pal.ref, pal.pill
			}
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.ButtonBase().Label(func() string { return w.t("mr.pipeline_jobs") }).Style(s.Padding(3, 8), s.Radius(radiusSm), s.Background(jBg)).OnClick(func() {
						next := !jobsOpen.Peek()
						jobsOpen.Set(next)
						m.jobsOpen = next
					}).Children(func() {
						ui.Textf("%s: %d/%d passed · %d failed · %d pending", w.t("mr.pipeline_jobs"), passed, len(m.jobs), failed, pending).
							Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(jCol))
					})
				})
				ui.Show(jobsOpen, func() {
					ui.Column().Style(s.Gap(3), s.Padding(6, 8), s.Radius(radiusSm), s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
						for _, job := range m.jobs {
							jb := job
							col := pal.addText
							if jb.Status == "failed" || jb.Status == "canceled" {
								col = pal.delText
							} else if jb.Status != "success" && jb.Status != "skipped" {
								col = pal.ref
							}
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text("●").Style(s.FontSize(fontMicro), s.TextColor(col))
								ui.Text(jb.Stage + " / " + jb.Name).Style(s.FontSize(fontSmall), s.Grow(1), s.SingleLine(true))
								ui.Text(jb.Status).Style(s.FontSize(fontMicro), s.TextColor(col))
								if jb.WebURL != "" {
									ui.Button(func() string { return w.t("pr.details") }).OnClick(func() { mygo.Shell.OpenExternal(jb.WebURL) })
								}
							})
						}
					})
				}, nil)
			})
		}
		if len(m.commits) > 1 && w.repo != nil {
			opts := []string{w.tf("pr.all_commits", len(m.commits))}
			shaByLabel := map[string]string{opts[0]: ""}
			curLabel := opts[0]
			curSHA := w.mrCommitSHA.Peek()
			for _, cm := range m.commits {
				lbl := fmt.Sprintf("%s %s", shortHash(cm.ID), cm.Title)
				if len(lbl) > 56 {
					lbl = lbl[:55] + "…"
				}
				opts = append(opts, lbl)
				shaByLabel[lbl] = cm.ID
				if cm.ID == curSHA {
					curLabel = lbl
				}
			}
			selSig := ui.NewSignal(curLabel)
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return w.t("pr.commit_label") }).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
				ui.Select(selSig, opts).OnChange(func() {
					sha := shaByLabel[selSig.Peek()]
					w.mrCommitSHA.Set(sha)
					if sha == "" {
						w.refresh()
						return
					}
					go func() {
						st := w.settingsSnapshot()
						dopts := git.Options{ShowWhitespace: st.ShowWhitespace, IgnoreWhitespace: st.IgnoreWhitespace}
						cm, err := w.repo.CommitInfo(sha)
						if err != nil {
							return
						}
						files, err := w.repo.CommitDiff(cm, dopts)
						if err != nil {
							return
						}
						oldRev := ""
						if len(cm.Parents) > 0 {
							oldRev = cm.Parents[0]
						}
						w.postUI(func() {
							states := w.buildFileStates(files, w.source, oldRev, cm.Hash)
							w.files = states
							w.filesSig.Set(states)
							w.treeTick.Update(func(n int) int { return n + 1 })
						})
					}()
				})
			})
		}
		if strings.TrimSpace(m.meta.Description) != "" {
			markdown.View(m.meta.Description, w.markdownOptions())
		}
	})
}

func (w *window) threadCard(f *fileState, th *github.Thread) {
	pal := paletteFor(ui.Current().Theme())
	reply := ui.NewSignal("")
	ui.Column().Style(s.Padding(10, 12), s.Gap(6), s.Radius(radiusMd),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			status := w.t("pr.thread_status")
			if th.Pending {
				status = w.t("pr.thread_pending")
			} else if th.Resolved {
				status = w.t("pr.thread_resolved")
			}
			ui.Text(status).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(func() s.Color {
				if th.Pending {
					return pal.ref
				}
				return s.Palette.TextMuted
			}), s.Grow(1))
			lbl := w.t("pr.resolve")
			if th.Resolved {
				lbl = w.t("pr.unresolve")
			}
			ui.Button(lbl).OnClick(func() {
				if w.pr == nil {
					return
				}
				next := !th.Resolved
				node := th.NodeID
				go func() {
					err := ghClient().Resolve(context.Background(), node, next)
					w.postUI(func() {
						if err != nil {
							w.toastErr("pr.resolve_failed", err)
							return
						}
						th.Resolved = next
						w.syncFileAnnotations(f.Path)
					})
				}()
			})
		})
		for _, c := range th.Comments {
			cm := c
			editing := ui.NewSignal(false)
			editBody := ui.NewSignal(cm.Body)
			canEdit := cm.Pending || (w.viewer.Login != "" && strings.EqualFold(w.viewer.Login, cm.Author.Login))
			ui.Column().Style(s.Gap(4), s.Padding(4, 0)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(cm.Author.Login).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold))
					if !cm.CreatedAt.IsZero() {
						ui.Text(func() string { return w.formatRelativeTime(cm.CreatedAt) }).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
					}
					ui.Box().Style(s.Grow(1))
					if canEdit {
						ui.Button(w.t("pr.edit")).OnClick(func() {
							editBody.Set(cm.Body)
							editing.Set(true)
						})
						ui.Button(w.t("pr.delete")).OnClick(func() {
							if w.pr == nil {
								return
							}
							go func() {
								err := ghClient().DeleteComment(context.Background(), w.pr.repo, cm.ID)
								w.postUI(func() {
									if err != nil {
										w.toastErr("pr.delete_failed", err)
										return
									}
									if rev, err := ghClient().Reviews(context.Background(), w.pr.repo, w.pr.number); err == nil {
										w.pr.reviews = rev
									}
									w.syncFileAnnotations(f.Path)
									w.pullTick.Update(func(n int) int { return n + 1 })
								})
							}()
						})
					}
				})
				ui.Show(editing, func() {
					ui.Column().Style(s.Gap(6)).Children(func() {
						ui.TextInput(editBody).Multiline(true).Style(s.Width(s.Fill), s.MinHeight(54))
						ui.Row().Style(s.Gap(6), s.Justify(s.End)).Children(func() {
							ui.Button(w.t("commit.cancel")).OnClick(func() { editing.Set(false) })
							ui.PrimaryButton(w.t("diff.save")).OnClick(func() {
								body := strings.TrimSpace(editBody.Peek())
								if body == "" || w.pr == nil {
									return
								}
								go func() {
									err := ghClient().EditComment(context.Background(), w.pr.repo, cm.ID, body)
									w.postUI(func() {
										if err != nil {
											w.toastErr("pr.edit_failed", err)
											return
										}
										cm.Body = body
										editing.Set(false)
										w.syncFileAnnotations(f.Path)
									})
								}()
							})
						})
					})
				}, func() {
					if strings.Contains(cm.Body, "```suggestion") {
						var applyFn func(string)
						if w.repo != nil && th.Line > 0 && !th.Outdated && th.Side != github.Left {
							firstLine := th.Line
							if th.StartLine > 0 && th.StartLine <= th.Line {
								firstLine = th.StartLine
							}
							applyFn = func(rep string) {
								_ = w.applySuggestionToFile(f, th.Path, firstLine, th.Line, rep)
							}
						}
						w.renderCommentBody(pal, cm.Body, applyFn)
					} else {
						markdown.View(cm.Body, w.markdownOptions())
					}
				})
			})
		}
		ui.Row().Style(s.Gap(6)).Children(func() {
			ui.TextInput(reply).Placeholder(func() string { return w.t("pr.reply_ph") }).Style(s.Grow(1))
			ui.Button(w.t("pr.reply")).OnClick(func() {
				body := strings.TrimSpace(reply.Peek())
				if body == "" || w.pr == nil || th.RootID == 0 {
					return
				}
				rootID := th.RootID
				go func() {
					err := ghClient().Reply(context.Background(), w.pr.repo, w.pr.number, rootID, body)
					w.postUI(func() {
						if err == nil {
							reply.Set("")
							if rev, err := ghClient().Reviews(context.Background(), w.pr.repo, w.pr.number); err == nil {
								w.pr.reviews = rev
							}
							w.syncFileAnnotations(f.Path)
						}
					})
				}()
			})
		})
	})
}

func (w *window) mrDiscussionCard(f *fileState, ds *gitlab.Discussion) {
	pal := paletteFor(ui.Current().Theme())
	reply := ui.NewSignal("")
	resolved := len(ds.Notes) > 0 && ds.Notes[0].Resolved
	ui.Column().Style(s.Padding(10, 12), s.Gap(6), s.Radius(radiusMd),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			lbl := w.t("pr.discussion")
			if resolved {
				lbl = w.t("pr.discussion_resolved")
			}
			ui.Text(lbl).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			if len(ds.Notes) > 0 && ds.Notes[0].Resolvable {
				btn := w.t("pr.resolve")
				if resolved {
					btn = w.t("pr.unresolve")
				}
				ui.Button(btn).OnClick(func() {
					if w.mr == nil {
						return
					}
					next := !resolved
					host, repo, iid, id := w.mr.repo.Host, w.mr.repo, w.mr.iid, ds.ID
					go func() {
						err := glClient(host).ResolveDiscussion(context.Background(), repo, iid, id, next)
						w.postUI(func() {
							if err != nil {
								w.toastErr("pr.resolve_failed", err)
								return
							}
							for i := range ds.Notes {
								ds.Notes[i].Resolved = next
							}
							w.syncFileAnnotations(f.Path)
						})
					}()
				})
			}
		})
		for _, note := range ds.Notes {
			n := note
			editingNote := ui.NewSignal(false)
			editNoteBody := ui.NewSignal(n.Body)
			canEditNote := w.mr != nil && w.mr.viewer != "" && strings.EqualFold(w.mr.viewer, n.Author.Username) && !n.System
			ui.Column().Style(s.Gap(3), s.Padding(4, 0)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(n.Author.Username).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.Grow(1))
					if canEditNote {
						ui.Button(w.t("pr.edit")).OnClick(func() {
							editNoteBody.Set(n.Body)
							editingNote.Set(true)
						})
						ui.Button(w.t("pr.delete")).OnClick(func() {
							go func() {
								if err := glClient(w.mr.repo.Host).DeleteNote(context.Background(), w.mr.repo, w.mr.iid, ds.ID, n.ID); err == nil {
									w.postUI(func() {
										filtered := ds.Notes[:0]
										for _, ex := range ds.Notes {
											if ex.ID != n.ID {
												filtered = append(filtered, ex)
											}
										}
										ds.Notes = filtered
										w.syncFileAnnotations(f.Path)
									})
								}
							}()
						})
					}
				})
				ui.Show(editingNote, func() {
					ui.Column().Style(s.Gap(4)).Children(func() {
						ui.TextInput(editNoteBody).Multiline(true).Style(s.Width(s.Fill), s.MinHeight(50))
						ui.Row().Style(s.Gap(6), s.Justify(s.End)).Children(func() {
							ui.Button(w.t("commit.cancel")).OnClick(func() { editingNote.Set(false) })
							ui.PrimaryButton(w.t("diff.save")).OnClick(func() {
								body := strings.TrimSpace(editNoteBody.Peek())
								if body == "" || w.mr == nil {
									return
								}
								go func() {
									if updated, err := glClient(w.mr.repo.Host).UpdateNote(context.Background(), w.mr.repo, w.mr.iid, ds.ID, n.ID, body); err == nil && updated != nil {
										w.postUI(func() {
											for i := range ds.Notes {
												if ds.Notes[i].ID == n.ID {
													ds.Notes[i].Body = updated.Body
												}
											}
											editingNote.Set(false)
											w.syncFileAnnotations(f.Path)
										})
									}
								}()
							})
						})
					})
				}, func() {
					if strings.Contains(n.Body, "```suggestion") {
						w.renderCommentBody(pal, n.Body, nil)
					} else {
						markdown.View(n.Body, w.markdownOptions())
					}
				})
			})
		}
		ui.Row().Style(s.Gap(6)).Children(func() {
			ui.TextInput(reply).Placeholder(func() string { return w.t("pr.reply_ph") }).Style(s.Grow(1))
			ui.Button(w.t("pr.reply")).OnClick(func() {
				body := strings.TrimSpace(reply.Peek())
				if body == "" || w.mr == nil {
					return
				}
				go func() {
					nn, err := glClient(w.mr.repo.Host).ReplyDiscussion(context.Background(), w.mr.repo, w.mr.iid, ds.ID, body)
					w.postUI(func() {
						if err == nil && nn != nil {
							ds.Notes = append(ds.Notes, *nn)
							reply.Set("")
							w.syncFileAnnotations(f.Path)
						}
					})
				}()
			})
		})
	})
}

func (w *window) addPendingReviewComment(cm *comment) {
	if w.pr == nil || w.pr.meta == nil {
		return
	}
	cm.posting.Set(true)
	cm.postErr.Set("")
	sd := github.Side("RIGHT")
	if cm.side == sideOld {
		sd = github.Side("LEFT")
	}
	var pend *github.PendingReview
	if w.pr.reviews != nil {
		pend = w.pr.reviews.Pending
	}
	go func() {
		err := ghClient().AddToReview(context.Background(), w.pr.repo, w.pr.number, pend, github.NewComment{
			CommitID: w.pr.head,
			Path:     cm.path,
			Line:     cm.line,
			Side:     sd,
			Body:     cm.text,
		})
		w.postUI(func() {
			cm.posting.Set(false)
			if err != nil {
				cm.postErr.Set(err.Error())
				return
			}
			if rev, err := ghClient().Reviews(context.Background(), w.pr.repo, w.pr.number); err == nil {
				w.pr.reviews = rev
			}
			w.deleteComment(cm)
			w.pullTick.Update(func(n int) int { return n + 1 })
		})
	}()
}

func (w *window) postReviewComment(cm *comment) {
	if w.pr == nil || w.pr.meta == nil {
		return
	}
	cm.posting.Set(true)
	cm.postErr.Set("")
	sd := github.Side("RIGHT")
	if cm.side == sideOld {
		sd = github.Side("LEFT")
	}
	go func() {
		err := ghClient().Comment(context.Background(), w.pr.repo, w.pr.number, github.NewComment{
			CommitID: w.pr.head,
			Path:     cm.path,
			Line:     cm.line,
			Side:     sd,
			Body:     cm.text,
		})
		w.postUI(func() {
			cm.posting.Set(false)
			if err != nil {
				cm.postErr.Set(err.Error())
				return
			}
			if rev, err := ghClient().Reviews(context.Background(), w.pr.repo, w.pr.number); err == nil {
				w.pr.reviews = rev
			}
			w.deleteComment(cm)
		})
	}()
}

func (w *window) postMRComment(cm *comment) {
	if w.mr == nil || w.mr.meta == nil {
		return
	}
	cm.posting.Set(true)
	cm.postErr.Set("")
	pos := gitlab.Position{
		BaseSHA:  w.mr.meta.DiffRefs.BaseSHA,
		StartSHA: w.mr.meta.DiffRefs.StartSHA,
		HeadSHA:  w.mr.meta.DiffRefs.HeadSHA,
		OldPath:  cm.path,
		NewPath:  cm.path,
	}
	if cm.side == sideOld {
		pos.OldLine = cm.line
	} else {
		pos.NewLine = cm.line
	}
	go func() {
		ds, err := glClient(w.mr.repo.Host).CreateDiscussion(context.Background(), w.mr.repo, w.mr.iid, pos, cm.text)
		w.postUI(func() {
			cm.posting.Set(false)
			if err != nil {
				cm.postErr.Set(err.Error())
				return
			}
			if ds != nil {
				w.mr.discussions = append(w.mr.discussions, *ds)
			}
			w.deleteComment(cm)
		})
	}()
}

// switchDraft stores the summary being left and returns the summary
// of the action being entered, so each action keeps its own draft.
func switchDraft(drafts *[3]string, from, to int, body string) string {
	if drafts == nil || from < 0 || from > 2 || to < 0 || to > 2 {
		return body
	}
	drafts[from] = body
	return drafts[to]
}

func (w *window) submitDrafts() *[3]string {
	if w.source.kind == sourceMergeRequest && w.mr != nil {
		return &w.mr.drafts
	}
	if w.pr != nil {
		return &w.pr.drafts
	}
	return nil
}

func (w *window) openSubmit() {
	if w.source.kind != sourcePull && w.source.kind != sourceMergeRequest {
		return
	}
	w.submitEvent.Set(0)
	if d := w.submitDrafts(); d != nil {
		w.submitBody.Set(d[0])
	} else {
		w.submitBody.Set("")
	}
	w.submitErr.Set("")
	w.submitOpen.Set(true)
}

func (w *window) reviewDialog() {
	ui.Dialog(w.submitOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 480)...).Children(func() {
			roostDialogHeader(pal, iconPull, w.t("pr.submit_review"), func() { w.submitOpen.Set(false) })
			// Each action (comment / approve / request changes) keeps
			// its own local draft summary until it is submitted.
			lastEvent := w.submitEvent.Peek()
			ui.Watch(w.submitEvent.Get, func(ev int, _ int) {
				if d := w.submitDrafts(); d != nil {
					w.submitBody.Set(switchDraft(d, lastEvent, ev, w.submitBody.Peek()))
				}
				lastEvent = ev
			})
			ui.Watch(w.submitBody.Get, func(body string, _ string) {
				if d := w.submitDrafts(); d != nil {
					if ev := w.submitEvent.Peek(); ev >= 0 && ev < 3 {
						d[ev] = body
					}
				}
			})
			ui.Show(func() bool { return w.sourceSig.Get().kind == sourcePull }, func() {
				ui.Segmented(w.submitEvent, w.t("pr.comment"), w.t("pr.approve"), w.t("pr.request_changes")).Style(s.Width(s.Fill))
			}, nil)
			ui.TextInput(w.submitBody).Placeholder(func() string { return w.t("pr.review_summary_ph") }).Multiline(true).Style(s.Width(s.Fill), s.MinHeight(90))
			ui.Show(func() bool { return w.submitErr.Get() != "" }, func() {
				ui.Text(w.submitErr).Style(s.FontSize(fontBody), s.TextColor(s.Palette.Danger))
			}, nil)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.submitOpen.Set(false) })
				ui.PrimaryButton(w.t("pr.submit")).Disabled(w.submitBusy).OnClick(func() {
					body := strings.TrimSpace(w.submitBody.Peek())
					w.submitBusy.Set(true)
					w.submitErr.Set("")
					if w.source.kind == sourcePull && w.pr != nil {
						evIdx := w.submitEvent.Peek()
						ev := []string{"COMMENT", "APPROVE", "REQUEST_CHANGES"}[evIdx]
						var pend *github.PendingReview
						if w.pr.reviews != nil {
							pend = w.pr.reviews.Pending
						}
						go func() {
							err := ghClient().SubmitReview(context.Background(), w.pr.repo, w.pr.number, pend, ev, body)
							w.postUI(func() {
								w.submitBusy.Set(false)
								if err != nil {
									w.submitErr.Set(err.Error())
									return
								}
								if rev, err := ghClient().Reviews(context.Background(), w.pr.repo, w.pr.number); err == nil {
									w.pr.reviews = rev
								}
								for _, f := range w.files {
									w.syncFileAnnotations(f.Path)
								}
								w.pullTick.Update(func(n int) int { return n + 1 })
								if d := w.submitDrafts(); d != nil && evIdx >= 0 && evIdx < 3 {
									d[evIdx] = ""
								}
								w.submitBody.Set("")
								w.submitOpen.Set(false)
								if c := ui.Current(); c != nil {
									c.Toast("Review submitted")
								}
							})
						}()
					} else if w.source.kind == sourceMergeRequest && w.mr != nil {
						go func() {
							err := glClient(w.mr.repo.Host).CreateNote(context.Background(), w.mr.repo, w.mr.iid, body)
							w.postUI(func() {
								w.submitBusy.Set(false)
								if err != nil {
									w.submitErr.Set(err.Error())
									return
								}
								if d := w.submitDrafts(); d != nil {
									d[0] = ""
								}
								w.submitBody.Set("")
								w.submitOpen.Set(false)
								if c := ui.Current(); c != nil {
									c.Toast("Comment posted")
								}
							})
						}()
					}
				})
			})
		})
	})
}

func (w *window) openPullOnGitHub() {
	if w.pr != nil && w.pr.meta != nil && w.pr.meta.HTMLURL != "" {
		mygo.Shell.OpenExternal(w.pr.meta.HTMLURL)
	}
}

var _ = slices.Clone[[]*fileState]
