package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/godiff/internal/github"
	"github.com/egoist/godiff/internal/gitlab"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (w *window) showPulls() {
	w.tab.Set(2)
	w.sidebarShown.Set(true)
	if !w.pullsLoaded && !w.pullsLoading {
		w.loadPulls()
	}
}

func (w *window) loadUser() {
	if w.gh.ok() {
		_, _ = ghClient().Viewer(context.Background())
	}
}

func (w *window) loadPulls() {
	if w.pullsLoading {
		return
	}
	w.pullsLoading = true
	w.pullTick.Update(func(n int) int { return n + 1 })
	go func() {
		ctx := context.Background()
		var ghList []github.Summary
		var glList []gitlab.Summary
		var err error
		if w.gh.ok() {
			ghList, err = ghClient().OpenPulls(ctx, w.gh.repo)
		} else if w.gl.ok() {
			glList, err = glClient(w.gl.repo.Host).OpenMergeRequests(ctx, w.gl.repo)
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
	ui.Box().Style(s.Padding(0, 10, 8)).Children(func() {
		ui.TextInput(w.pullsFilter).Placeholder("Filter PRs / MRs…").Style(s.Width(s.Fill))
	})

	ui.Dynamic(func() {
		_ = w.pullTick.Get()
		q := strings.ToLower(strings.TrimSpace(w.pullsFilter.Get()))
		if !w.pullsLoaded && !w.pullsLoading && (w.gh.ok() || w.gl.ok()) {
			w.loadPulls()
		}

		ui.Row().Style(s.Padding(0, 12, 6), s.Align(s.Center), s.Gap(6)).Children(func() {
			lbl := "No GitHub/GitLab remote"
			if w.gh.ok() {
				lbl = fmt.Sprintf("%d open on %s", len(w.pulls), w.gh.repo)
			} else if w.gl.ok() {
				lbl = fmt.Sprintf("%d open on %s", len(w.mrs), w.gl.repo)
			}
			ui.Text(lbl).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.NoWrap(true))
			if w.pullsLoading {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}
			iconButton(iconRefresh, "Refresh").OnClick(w.loadPulls)
		})

		if w.pullsErr != nil {
			ui.Column().Style(s.Padding(16), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(w.pullsErr.Error()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Button("Try Again").OnClick(w.loadPulls)
			})
			return
		}

		// GitHub PRs
		if w.gh.ok() {
			var items []github.Summary
			for _, p := range w.pulls {
				if q == "" || strings.Contains(strings.ToLower(p.Title), q) || strings.Contains(strings.ToLower(p.Author.Login), q) {
					items = append(items, p)
				}
			}
			sel := ui.NewSignal(0)
			ui.List(items, func(p github.Summary) int { return p.Number }, func(p github.Summary, lr ui.ListRow) {
				ui.Column().Style(s.Padding(6, 10), s.Gap(2), s.Radius(6),
					s.Background(func() s.Color {
						if lr.Selected() {
							return s.Palette.Accent
						}
						return s.Transparent
					}),
					s.Hover(s.Background(pal.hover))).OnClick(func() {
					w.commitOpen.Set(false)
					w.setSource(pullSource(w.gh.repo, p.Number))
				}).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ic, col := iconPull, pal.addBar
						if p.Draft {
							ic, col = iconPullDraft, pal.muted
						}
						ui.Icon(ic).Style(s.Width(13), s.Height(13), s.TextColor(col), s.NoShrink(true))
						ui.Text(p.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true), s.Grow(1))
					})
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Textf("#%d", p.Number).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.ref))
						ui.Text(p.Author.Login).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.NoWrap(true))
						if !p.UpdatedAt.IsZero() {
							ui.Text(relativeTime(p.UpdatedAt, timeNow())).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
						}
						switch p.ReviewDecision {
						case "approved":
							ui.Text("✓").Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(pal.addBar))
						case "changes_requested":
							ui.Text("!").Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(pal.delBar))
						}
						if p.Checks != "" {
							dotCol := map[string]s.Color{"success": pal.addBar, "failure": pal.delBar, "pending": s.Hex("#d4a72c")}[p.Checks]
							ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(dotCol)).Tooltip("Checks: " + p.Checks)
						}
					})
				})
			}).Select(sel).Label("Pull Requests").Style(s.Grow(1), s.Padding(0, 6))
			return
		}

		// GitLab MRs
		if w.gl.ok() {
			var items []gitlab.Summary
			for _, m := range w.mrs {
				if q == "" || strings.Contains(strings.ToLower(m.Title), q) || strings.Contains(strings.ToLower(m.Author.Username), q) {
					items = append(items, m)
				}
			}
			sel := ui.NewSignal(0)
			ui.List(items, func(m gitlab.Summary) int { return m.IID }, func(m gitlab.Summary, lr ui.ListRow) {
				ui.Column().Style(s.Padding(6, 10), s.Gap(2), s.Radius(6),
					s.Background(func() s.Color {
						if lr.Selected() {
							return s.Palette.Accent
						}
						return s.Transparent
					}),
					s.Hover(s.Background(pal.hover))).OnClick(func() {
					w.commitOpen.Set(false)
					w.setSource(mrSource(w.gl.repo, m.IID))
				}).Children(func() {
					ui.Text(m.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true))
					ui.Row().Style(s.Gap(6)).Children(func() {
						ui.Textf("!%d", m.IID).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.ref))
						ui.Text(m.Author.Username).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
					})
				})
			}).Select(sel).Label("Merge Requests").Style(s.Grow(1), s.Padding(0, 6))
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
		badgeBg, badgeText = s.Hex("#8250df").Alpha(0.16), s.Hex("#8250df")
	case "Closed":
		badgeBg, badgeText = pal.delBg, pal.delText
	}
	showOutdated := ui.NewSignal(false)
	ui.Column().Style(s.Padding(14, 16), s.Radius(cardRadius), s.Gap(8),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(status).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.Padding(2, 8), s.Radius(10),
				s.Background(badgeBg), s.TextColor(badgeText))
			ui.Text(fmt.Sprintf("%s  #%d", m.Title, m.Number)).Style(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1))
			iconButton(iconCopy, "Copy PR link").OnClick(func() {
				if c := ui.Current(); c != nil {
					c.WriteClipboard(m.HTMLURL)
					c.Toast(fmt.Sprintf("Copied link for #%d", m.Number))
				}
			})
			ui.Button("Submit Review").OnClick(w.openSubmit)
			ui.Button("GitHub").OnClick(w.openPullOnGitHub)
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Textf("%s wants to merge %s into %s", m.User.Login, m.Head.Ref, m.Base.Ref).
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Textf("+%d −%d · %s", m.Additions, m.Deletions, plural(m.ChangedFiles, "file")).
				Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			if p.reviews != nil && len(p.reviews.Threads) > 0 {
				open := 0
				for _, th := range p.reviews.Threads {
					if !th.Resolved && !th.Outdated {
						open++
					}
				}
				ui.Textf("· %s (%d unresolved)", plural(len(p.reviews.Threads), "thread"), open).
					Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
		})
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
							return fmt.Sprintf("Hide %s", plural(len(outdated), "outdated thread"))
						}
						return fmt.Sprintf("Show %s", plural(len(outdated), "outdated thread"))
					}).OnClick(func() { showOutdated.Update(func(v bool) bool { return !v }) })
					ui.Show(showOutdated, func() {
						ui.Column().Style(s.Gap(6)).Children(func() {
							for _, th := range outdated {
								ui.Column().Style(s.Padding(8, 10), s.Radius(8), s.Gap(4),
									s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
									ui.Text(fmt.Sprintf("%s:%d (outdated)", th.Path, th.Line)).
										Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
									for _, cm := range th.Comments {
										ui.Text(cm.Author.Login+": "+firstNoteLine(cm.Body)).Style(s.FontSize(12))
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

func (w *window) mrHeaderCard() {
	m := w.mr
	if m == nil || m.meta == nil {
		return
	}
	pal := paletteFor(ui.Current().Theme())
	ui.Column().Style(s.Padding(14, 16), s.Radius(cardRadius), s.Gap(8),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(m.meta.Status()).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.Padding(2, 7), s.Radius(6),
				s.Background(pal.viewed.Alpha(0.14)), s.TextColor(pal.viewed))
			ui.Text(m.meta.Title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1))
			ui.PrimaryButton("Approve").OnClick(func() {
				go func() {
					err := glClient(m.repo.Host).Approve(context.Background(), m.repo, m.iid)
					w.postUI(func() {
						if c := ui.Current(); c != nil {
							if err != nil {
								c.Toast("Approve failed: " + err.Error())
							} else {
								c.Toast(fmt.Sprintf("Approved MR !%d", m.iid))
							}
						}
					})
				}()
			})
			ui.Button("Comment").OnClick(w.openSubmit)
			ui.Button("GitLab").OnClick(func() {
				if m.meta.WebURL != "" {
					mygo.Shell.OpenExternal(m.meta.WebURL)
				}
			})
		})
		ui.Textf("%s wants to merge %s into %s", m.meta.Author.Username, m.meta.SourceBranch, m.meta.TargetBranch).
			Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		if strings.TrimSpace(m.meta.Description) != "" {
			markdown.View(m.meta.Description, w.markdownOptions())
		}
	})
}

func (w *window) threadCard(f *fileState, th *github.Thread) {
	pal := paletteFor(ui.Current().Theme())
	reply := ui.NewSignal("")
	ui.Column().Style(s.Padding(10, 12), s.Gap(6), s.Radius(8),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			status := "Review Thread"
			if th.Resolved {
				status = "Resolved"
			}
			ui.Text(status).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			lbl := "Resolve"
			if th.Resolved {
				lbl = "Unresolve"
			}
			ui.Button(lbl).OnClick(func() {
				if w.pr == nil {
					return
				}
				next := !th.Resolved
				go func() {
					_ = ghClient().Resolve(context.Background(), th.NodeID, next)
					w.postUI(func() {
						th.Resolved = next
						w.syncFileAnnotations(f.Path)
					})
				}()
			})
		})
		for _, c := range th.Comments {
			ui.Column().Style(s.Gap(2), s.Padding(4, 0)).Children(func() {
				ui.Text(c.Author.Login).Style(s.FontSize(11), s.FontWeight(s.Semibold))
				markdown.View(c.Body, w.markdownOptions())
			})
		}
		ui.Row().Style(s.Gap(6)).Children(func() {
			ui.TextInput(reply).Placeholder("Reply…").Style(s.Grow(1))
			ui.Button("Reply").OnClick(func() {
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
	ui.Column().Style(s.Padding(10, 12), s.Gap(6), s.Radius(8),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			lbl := "Discussion"
			if resolved {
				lbl = "Resolved"
			}
			ui.Text(lbl).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			if len(ds.Notes) > 0 && ds.Notes[0].Resolvable {
				btn := "Resolve"
				if resolved {
					btn = "Unresolve"
				}
				ui.Button(btn).OnClick(func() {
					if w.mr == nil {
						return
					}
					next := !resolved
					go func() {
						_ = glClient(w.mr.repo.Host).ResolveDiscussion(context.Background(), w.mr.repo, w.mr.iid, ds.ID, next)
						w.postUI(func() {
							for i := range ds.Notes {
								ds.Notes[i].Resolved = next
							}
							w.syncFileAnnotations(f.Path)
						})
					}()
				})
			}
		})
		for _, n := range ds.Notes {
			ui.Column().Style(s.Gap(2), s.Padding(4, 0)).Children(func() {
				ui.Text(n.Author.Username).Style(s.FontSize(11), s.FontWeight(s.Semibold))
				markdown.View(n.Body, w.markdownOptions())
			})
		}
		ui.Row().Style(s.Gap(6)).Children(func() {
			ui.TextInput(reply).Placeholder("Reply…").Style(s.Grow(1))
			ui.Button("Reply").OnClick(func() {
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

func (w *window) openSubmit() {
	if w.source.kind != sourcePull && w.source.kind != sourceMergeRequest {
		return
	}
	w.submitEvent.Set(0)
	w.submitBody.Set("")
	w.submitErr.Set("")
	w.submitOpen.Set(true)
}

func (w *window) reviewDialog() {
	ui.Dialog(w.submitOpen, func(panel ui.Element) {
		panel.Style(s.Width(480), s.Padding(18), s.Gap(12), s.Radius(12),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text("Submit Review").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Show(func() bool { return w.sourceSig.Get().kind == sourcePull }, func() {
				ui.Segmented(w.submitEvent, "Comment", "Approve", "Request Changes").Style(s.Width(s.Fill))
			}, nil)
			ui.TextInput(w.submitBody).Placeholder("Leave a review summary…").Multiline(true).Style(s.Width(s.Fill), s.MinHeight(90))
			ui.Show(func() bool { return w.submitErr.Get() != "" }, func() {
				ui.Text(w.submitErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			}, nil)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() { w.submitOpen.Set(false) })
				ui.PrimaryButton("Submit").Disabled(w.submitBusy).OnClick(func() {
					body := strings.TrimSpace(w.submitBody.Peek())
					w.submitBusy.Set(true)
					w.submitErr.Set("")
					if w.source.kind == sourcePull && w.pr != nil {
						ev := []string{"COMMENT", "APPROVE", "REQUEST_CHANGES"}[w.submitEvent.Peek()]
						go func() {
							err := ghClient().SubmitReview(context.Background(), w.pr.repo, w.pr.number, nil, ev, body)
							w.postUI(func() {
								w.submitBusy.Set(false)
								if err != nil {
									w.submitErr.Set(err.Error())
									return
								}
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
