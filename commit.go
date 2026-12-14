package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) toggleCommit() {
	next := !w.commitOpen.Peek()
	w.commitOpen.Set(next)
	if next {
		w.commitDone.Set("")
		w.commitErr.Set("")
		w.reconcileCommitPaths()
		w.commitTick.Update(func(n int) int { return n + 1 })
	}
}

func (w *window) reconcileCommitPaths() {
	if w.commitPaths == nil {
		w.commitPaths = map[string]bool{}
	}
	present := map[string]bool{}
	for _, f := range w.files {
		if f.Directory && strings.HasPrefix(f.Path, "Untracked files not shown") {
			continue
		}
		present[f.Path] = true
		if _, ok := w.commitPaths[f.Path]; !ok {
			if f.Section == diff.SectionStaged || !w.settingsSnapshot().SplitStagedUnstaged {
				w.commitPaths[f.Path] = true
			}
		}
	}
	for p := range w.commitPaths {
		if !present[p] {
			delete(w.commitPaths, p)
		}
	}
}

func (w *window) commitFiles() []*fileState {
	seen := map[string]bool{}
	var out []*fileState
	for _, f := range w.files {
		if f.Directory && strings.HasPrefix(f.Path, "Untracked files not shown") {
			continue
		}
		if seen[f.Path] {
			continue
		}
		seen[f.Path] = true
		out = append(out, f)
	}
	return out
}

func (w *window) commitView() {
	c := ui.Current()
	pal := paletteFor(c.Theme())
	w.reconcileCommitPaths()

	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(pal.appBg)).Children(func() {
		// Header
		ui.Row().Style(s.Padding(12, 20), s.Gap(12), s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.cardBorder)).Children(func() {
			ui.Text(w.t("commit.title")).Style(s.FontSize(fontTitle), s.FontWeight(s.Bold))
			if w.branch != "" {
				chip(pal, iconBranch, w.branch, pal.ref)
			}
			ui.Box().Style(s.Grow(1))
			ui.Button(w.t("commit.cancel")).OnClick(func() { w.commitOpen.Set(false) })
		})

		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.ScrollView().TrackScroll(w.commitScroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.MaxWidth(760), s.Width(s.Fill), s.Margin(0, s.AutoMargin), s.Padding(24, 24, 32)).Children(func() {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Padding(20, 22),
					s.Gap(12),
					s.Radius(radiusLg),
					s.Background(pal.codeBg),
					s.BorderWidth(1),
					s.BorderColor(pal.cardBorder),
					s.Shadow(shadowRaised(pal)),
				).Children(func() {
					ui.Show(func() bool { return w.commitDone.Get() != "" }, func() {
						ui.Row().Style(s.Gap(10), s.Padding(12, 14), s.Radius(radiusMd), s.Align(s.Center),
							s.Background(pal.viewed.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(pal.viewed.Alpha(0.25))).Children(func() {
							ui.Icon(iconCheckCircle).Style(s.Width(20), s.Height(20), s.TextColor(pal.viewed))
							ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
								ui.Text(w.tf("commit.committed_files", plural(w.committedFiles, "file"))).Style(s.FontWeight(s.Bold))
								ui.Textf("%s · onto %s", w.commitDone, w.branchSig).
									Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
							})
							ui.PrimaryButton(w.t("commit.done")).OnClick(func() {
								w.commitOpen.Set(false)
								w.refresh()
							})
						})
					}, nil)

					ui.Show(func() bool { return w.commitErr.Get() != "" }, func() {
						ui.Box().Style(s.Padding(10, 12), s.Radius(radiusMd), s.Background(pal.delBg)).Children(func() {
							ui.Text(w.commitErr).Style(s.FontSize(fontBody), s.TextColor(pal.delText))
						})
					}, nil)

					submit := func() {
						if w.commitBusy.Peek() || strings.TrimSpace(w.commitSubject.Peek()) == "" {
							return
						}
						w.makeCommit()
					}

					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(w.t("commit.subject_label")).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1))
						ui.Button(func() string {
							if w.commitAIBusy.Get() {
								return w.t("commit.generating")
							}
							return w.t("commit.ai_generate")
						}).Disabled(func() bool { return w.commitAIBusy.Get() }).OnClick(w.generateCommitMsg)
					})
					ui.TextInput(w.commitSubject).Placeholder(func() string { return w.t("commit.subject_placeholder") }).OnSubmit(submit).AutoFocus().Style(s.Width(s.Fill))

					ui.Text(w.t("commit.desc_label")).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
					ui.TextInput(w.commitBody).Placeholder(func() string { return w.t("commit.desc_placeholder") }).Multiline(true).Style(s.Width(s.Fill), s.MinHeight(96))

					ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
						ui.Checkbox(w.commitAmend, w.t("commit.amend")).OnChange(func() {
							if w.commitAmend.Peek() && strings.TrimSpace(w.commitSubject.Peek()) == "" && w.repo != nil {
								if cm, err := w.repo.CommitInfo("HEAD"); err == nil {
									w.commitSubject.Set(cm.Subject)
									w.commitBody.Set(cm.Body)
								}
							}
						})
						ui.Checkbox(w.commitSignoff, w.t("commit.signoff"))
						ui.Checkbox(w.commitNoVerify, w.t("commit.no_verify"))
					})

					ui.Dynamic(func() {
						_ = w.commitTick.Get()
						files := w.commitFiles()
						chosen := 0
						for _, f := range files {
							if w.commitPaths[f.Path] {
								chosen++
							}
						}
						ui.Row().Style(s.Align(s.Center), s.PaddingTop(6)).Children(func() {
							ui.Text(w.tf("commit.files_selected", chosen, len(files))).
								Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1))
							ui.Button(w.t("commit.select_all")).OnClick(func() {
								for _, f := range files {
									w.commitPaths[f.Path] = true
								}
								w.commitTick.Update(func(n int) int { return n + 1 })
							})
							ui.Button(w.t("commit.select_none")).OnClick(func() {
								for _, f := range files {
									w.commitPaths[f.Path] = false
								}
								w.commitTick.Update(func(n int) int { return n + 1 })
							})
						})
						ui.Column().Style(s.Radius(radiusMd), s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
							for _, f := range files {
								fs := f
								checked := ui.NewSignal(w.commitPaths[fs.Path])
								ui.Row().Style(s.Padding(8, 12), s.Gap(8), s.Align(s.Center),
									s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.cardBorder)).Children(func() {
									ui.Checkbox(checked, fs.Path).OnChange(func() {
										w.commitPaths[fs.Path] = checked.Peek()
										w.commitTick.Update(func(n int) int { return n + 1 })
									})
									ui.Box().Style(s.Grow(1))
									if fs.Additions > 0 {
										ui.Textf("+%d", fs.Additions).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.addText))
									}
									if fs.Deletions > 0 {
										ui.Textf("−%d", fs.Deletions).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.delText))
									}
								})
							}
						})
						ui.Show(func() bool { return w.commitOutput.Get() != "" }, func() {
							ui.Box().Style(s.Padding(10, 12), s.Radius(radiusMd), s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
								ui.Text(w.commitOutput).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
							})
						}, nil)

						ui.Row().Style(s.Justify(s.End), s.Gap(8), s.PaddingTop(8)).Children(func() {
							ui.Button(w.t("commit.cancel")).OnClick(func() { w.commitOpen.Set(false) })
							ui.Button(w.t("commit.submit_push")).Disabled(func() bool {
								return w.commitBusy.Get() || strings.TrimSpace(w.commitSubject.Get()) == "" || (chosen == 0 && !w.commitAmend.Get())
							}).OnClick(func() {
								w.commitPush.Set(true)
								w.makeCommit()
							})
							ui.PrimaryButton(func() string {
								if w.commitBusy.Get() {
									return w.t("commit.committing")
								}
								return w.t("commit.submit")
							}).Disabled(func() bool {
								return w.commitBusy.Get() || strings.TrimSpace(w.commitSubject.Get()) == "" || (chosen == 0 && !w.commitAmend.Get())
							}).OnClick(func() {
								w.commitPush.Set(false)
								submit()
							})
						})
					})
				})
			})
			})
			w.backToTopButton(pal, w.commitScroll, false)
		})
	})
}

func (w *window) generateCommitMsg() {
	if w.repo == nil || w.commitAIBusy.Peek() {
		return
	}
	a, ok := w.chosenAgent()
	if !ok {
		w.commitErr.Set(w.tPeek("commit.no_agent"))
		return
	}
	var reqFiles []agent.File
	for _, f := range w.commitFiles() {
		if w.commitPaths[f.Path] {
			reqFiles = append(reqFiles, agent.File{
				Path:  f.Path,
				Patch: formatFilePatch(f),
			})
		}
	}
	if len(reqFiles) == 0 {
		return
	}
	w.commitAIBusy.Set(true)
	w.commitErr.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		msg, err := agent.GenerateCommitMessage(ctx, a, agent.Request{
			Dir:       w.repo.Root,
			Model:     w.effectiveModel(a),
			Reasoning: w.effectiveReasoning(a),
			Files:     reqFiles,
		}, nil)
		w.postWork(func() {
			w.commitAIBusy.Set(false)
			if err != nil {
				w.commitErr.Set(err.Error())
				return
			}
			w.commitSubject.Set(msg.Subject)
			w.commitBody.Set(msg.Body)
		})
	}()
}

func (w *window) makeCommit() {
	if w.repo == nil {
		return
	}
	var paths []string
	for _, f := range w.commitFiles() {
		if w.commitPaths[f.Path] {
			paths = append(paths, f.Path)
		}
	}
	amend := w.commitAmend.Peek()
	pushAfter := w.commitPush.Peek()
	copts := git.CommitOptions{
		Signoff:  w.commitSignoff.Peek(),
		NoVerify: w.commitNoVerify.Peek(),
	}
	if len(paths) == 0 && !amend {
		return
	}
	msg := strings.TrimSpace(w.commitSubject.Peek())
	if body := strings.TrimSpace(w.commitBody.Peek()); body != "" {
		msg += "\n\n" + body
	}
	w.commitBusy.Set(true)
	w.commitErr.Set("")
	w.commitOutput.Set("")
	go func() {
		var hash, out string
		var err, pushErr error
		if amend {
			hash, err = w.repo.CommitAmendWithOptions(msg, paths, copts)
		} else {
			hash, err = w.repo.CommitChangesWithOptions(msg, paths, copts)
		}
		if err == nil && pushAfter {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			out, pushErr = w.repo.Push(ctx, false)
		}
		w.postUI(func() {
			w.commitBusy.Set(false)
			if out != "" {
				w.commitOutput.Set(out)
			}
			if err != nil {
				w.commitErr.Set(err.Error())
				return
			}
			w.committedFiles = len(paths)
			w.commitDone.Set(hash)
			w.commitSubject.Set("")
			w.commitBody.Set("")
			w.commitAmend.Set(false)
			w.refresh()
			if pushErr != nil {
				w.commitErr.Set(w.tf("commit.push_failed", hash, pushErr.Error()))
			}
		})
	}()
}
