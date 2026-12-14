package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/godiff/internal/github"
	"github.com/egoist/godiff/internal/gitlab"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) defaultBaseBranch() string {
	if w.repo != nil {
		if b, err := w.repo.Git("symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
			ref := strings.TrimPrefix(strings.TrimSpace(string(b)), "origin/")
			if ref != "" {
				return ref
			}
		}
		for _, cand := range []string{"main", "master"} {
			if _, err := w.repo.Resolve(cand); err == nil {
				return cand
			}
		}
	}
	return "main"
}

func (w *window) openCreatePRDialog() {
	if w.repo == nil || (!w.gh.ok() && !w.gl.ok()) {
		return
	}
	base := w.defaultBaseBranch()
	w.createPRBase.Set(base)
	w.createPRErr.Set("")
	w.createPRDraft.Set(false)
	// Seed title from HEAD commit subject if empty.
	if strings.TrimSpace(w.createPRTitle.Peek()) == "" {
		if cm, err := w.repo.CommitInfo("HEAD"); err == nil {
			w.createPRTitle.Set(cm.Subject)
			if strings.TrimSpace(w.createPRBody.Peek()) == "" && cm.Body != "" {
				w.createPRBody.Set(cm.Body)
			}
		}
	}
	w.createPROpen.Set(true)
}

func (w *window) generatePRDraftWithAI() {
	if w.repo == nil || w.createPRAIBusy.Peek() {
		return
	}
	a, ok := w.chosenAgent()
	if !ok {
		w.createPRErr.Set(w.tPeek("commit.no_agent"))
		return
	}
	base := strings.TrimSpace(w.createPRBase.Peek())
	if base == "" {
		base = w.defaultBaseBranch()
	}
	w.createPRAIBusy.Set(true)
	w.createPRErr.Set("")
	go func() {
		st := w.settingsSnapshot()
		dopts := git.Options{ShowWhitespace: st.ShowWhitespace, IgnoreWhitespace: st.IgnoreWhitespace}
		files, _, err := w.repo.Compare(base, dopts)
		if err != nil || len(files) == 0 {
			// Fall back to HEAD commit diff.
			if cm, cerr := w.repo.CommitInfo("HEAD"); cerr == nil {
				files, err = w.repo.CommitDiff(cm, dopts)
			}
		}
		if err != nil || len(files) == 0 {
			w.postWork(func() {
				w.createPRAIBusy.Set(false)
				w.createPRErr.Set(w.tPeek("pr.create_no_diff"))
			})
			return
		}
		var reqFiles []agent.File
		for _, f := range files {
			if f.Binary || f.Directory {
				continue
			}
			var b strings.Builder
			for _, h := range f.Hunks {
				fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@ %s\n", h.OldStart, h.OldLines, h.NewStart, h.NewLines, h.Section)
				for _, l := range h.Lines {
					switch l.Kind {
					case 1:
						b.WriteByte('+')
					case 2:
						b.WriteByte('-')
					default:
						b.WriteByte(' ')
					}
					b.WriteString(l.Text)
					b.WriteByte('\n')
				}
			}
			reqFiles = append(reqFiles, agent.File{Path: f.Path, Patch: b.String()})
		}
		inc, _ := agent.FilterFilesForAI(reqFiles, st.SkipNoiseFiles)
		if len(inc) > 0 {
			reqFiles = inc
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		msg, err := agent.GenerateCommitMessage(ctx, a, agent.Request{
			Dir:       w.repo.Root,
			Model:     w.effectiveModel(a),
			Reasoning: w.effectiveReasoning(a),
			Files:     reqFiles,
		}, nil)
		w.postWork(func() {
			w.createPRAIBusy.Set(false)
			if err != nil {
				w.createPRErr.Set(err.Error())
				return
			}
			w.createPRTitle.Set(msg.Subject)
			w.createPRBody.Set(msg.Body)
		})
	}()
}

func (w *window) submitCreatePR() {
	if w.repo == nil || w.createPRBusy.Peek() {
		return
	}
	title := strings.TrimSpace(w.createPRTitle.Peek())
	body := strings.TrimSpace(w.createPRBody.Peek())
	base := strings.TrimSpace(w.createPRBase.Peek())
	head := strings.TrimSpace(w.repo.Branch())
	draft := w.createPRDraft.Peek()
	if title == "" {
		w.createPRErr.Set(w.tPeek("pr.create_title_required"))
		return
	}
	if head == "" {
		w.createPRErr.Set(w.tPeek("pr.create_detached"))
		return
	}
	if base == "" {
		base = w.defaultBaseBranch()
	}
	w.createPRBusy.Set(true)
	w.createPRErr.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if w.gh.ok() {
			pr, err := ghClient().CreatePull(ctx, w.gh.repo, github.CreatePullRequest{
				Title: title,
				Body:  body,
				Head:  head,
				Base:  base,
				Draft: draft,
			})
			w.postWork(func() {
				w.createPRBusy.Set(false)
				if err != nil {
					w.createPRErr.Set(err.Error())
					return
				}
				w.createPROpen.Set(false)
				w.createPRTitle.Set("")
				w.createPRBody.Set("")
				w.pullsLoaded = false
				w.loadPulls()
				w.toast(w.tfPeek("pr.created", pr.Number))
				w.setSource(pullSource(w.gh.repo, pr.Number))
			})
			return
		}
		if w.gl.ok() {
			if draft && !strings.HasPrefix(strings.ToLower(title), "draft:") {
				title = "Draft: " + title
			}
			mr, err := glClient(w.gl.repo.Host).CreateMergeRequest(ctx, w.gl.repo, gitlab.CreateMRRequest{
				Title:        title,
				Description:  body,
				SourceBranch: head,
				TargetBranch: base,
			})
			w.postWork(func() {
				w.createPRBusy.Set(false)
				if err != nil {
					w.createPRErr.Set(err.Error())
					return
				}
				w.createPROpen.Set(false)
				w.createPRTitle.Set("")
				w.createPRBody.Set("")
				w.pullsLoaded = false
				w.loadPulls()
				w.toast(w.tfPeek("mr.created", mr.IID))
				w.setSource(mrSource(w.gl.repo, mr.IID))
			})
		}
	}()
}

func (w *window) createPRDialog() {
	ui.Dialog(w.createPROpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 540)...).Children(func() {
			head := ""
			if w.repo != nil {
				head = w.repo.Branch()
			}
			dialogTitle := w.t("pr.create_title")
			if w.gl.ok() && !w.gh.ok() {
				dialogTitle = w.t("mr.create_title")
			}
			roostDialogHeader(pal, iconPull, dialogTitle, func() { w.createPROpen.Set(false) })

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(w.t("pr.create_head")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
				chip(pal, iconBranch, head, pal.ref)
				ui.Text("→").Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
				ui.Text(w.t("pr.create_base")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(w.createPRBase).Placeholder("main").Style(s.Width(130))
				ui.Box().Style(s.Grow(1))
				ui.Button(func() string {
					if w.createPRAIBusy.Get() {
						return w.t("commit.generating")
					}
					return w.t("commit.ai_generate")
				}).Disabled(w.createPRAIBusy).OnClick(w.generatePRDraftWithAI)
			})

			ui.Text(w.t("pr.create_title_label")).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(w.createPRTitle).Placeholder(func() string { return w.t("pr.create_title_ph") }).AutoFocus().Style(s.Width(s.Fill))

			ui.Text(w.t("pr.create_body_label")).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			ui.TextArea(w.createPRBody).Placeholder(func() string { return w.t("pr.create_body_ph") }).Style(s.Width(s.Fill), s.Height(130))

			ui.Checkbox(w.createPRDraft, w.t("pr.create_draft"))

			ui.Show(func() bool { return w.createPRErr.Get() != "" }, func() {
				ui.Box().Style(s.Padding(8, 10), s.Radius(radiusSm), s.Background(pal.delBg)).Children(func() {
					ui.Text(w.createPRErr).Style(s.FontSize(fontSmall), s.TextColor(pal.delText))
				})
			}, nil)

			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.createPROpen.Set(false) })
				ui.PrimaryButton(func() string {
					if w.createPRBusy.Get() {
						return w.t("pr.creating")
					}
					return w.t("pr.create")
				}).Disabled(w.createPRBusy).OnClick(w.submitCreatePR)
			})
		})
	})
}

func (w *window) mergeMRDialog() {
	ui.Dialog(w.mergeMROpen, func(panel ui.Element) {
		m := w.mr
		if m == nil || m.meta == nil {
			return
		}
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 400)...).Children(func() {
			roostDialogHeader(pal, iconMerge, w.tf("mr.merge_title", m.iid), func() { w.mergeMROpen.Set(false) })
			ui.Checkbox(w.mergeMRSquash, w.t("mr.merge_squash"))
			ui.Checkbox(w.mergeMRRemoveBranch, w.t("mr.merge_remove_branch"))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.mergeMROpen.Set(false) })
				ui.PrimaryButton(w.t("pr.confirm_merge")).OnClick(func() {
					squash := w.mergeMRSquash.Peek()
					removeBranch := w.mergeMRRemoveBranch.Peek()
					w.mergeMROpen.Set(false)
					go func() {
						err := glClient(m.repo.Host).MergeMergeRequest(context.Background(), m.repo, m.iid, squash, removeBranch)
						w.postUI(func() {
							if err != nil {
								w.toastErr("mr.merge_failed", err)
							} else {
								w.toast(w.tf("mr.merged", m.iid))
								w.refresh()
							}
						})
					}()
				})
			})
		})
	})
}

func (w *window) checkoutPRBranch() {
	if w.repo == nil || w.pr == nil || w.pr.meta == nil {
		return
	}
	p := w.pr
	remote := w.gh.remote
	if remote == "" {
		remote = p.repo.URL() + ".git"
	}
	localBranch := p.meta.Head.Ref
	if localBranch == "" {
		localBranch = fmt.Sprintf("pr-%d", p.number)
	}
	refspec := fmt.Sprintf("refs/pull/%d/head", p.number)
	w.runGitAction(w.tfPeek("pr.checked_out", localBranch), func() (string, error) {
		return w.repo.CheckoutRef(context.Background(), remote, refspec, localBranch)
	})
}

func (w *window) checkoutMRBranch() {
	if w.repo == nil || w.mr == nil || w.mr.meta == nil {
		return
	}
	m := w.mr
	remote := w.gl.remote
	if remote == "" {
		remote = m.repo.URL() + ".git"
	}
	localBranch := m.meta.SourceBranch
	if localBranch == "" {
		localBranch = fmt.Sprintf("mr-%d", m.iid)
	}
	refspec := fmt.Sprintf("refs/merge-requests/%d/head", m.iid)
	w.runGitAction(w.tfPeek("pr.checked_out", localBranch), func() (string, error) {
		return w.repo.CheckoutRef(context.Background(), remote, refspec, localBranch)
	})
}
