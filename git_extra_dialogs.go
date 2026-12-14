package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/godiff/internal/git"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) openFileHistory(path string) {
	if w.repo == nil || path == "" {
		return
	}
	w.fileHistoryPath.Set(path)
	w.fileHistoryCommits.Set(nil)
	w.fileHistoryErr.Set("")
	w.fileHistoryLoading.Set(true)
	w.fileHistoryOpen.Set(true)
	repo := w.repo
	go func() {
		commits, err := repo.FileLog(path, 80)
		w.postWork(func() {
			w.fileHistoryLoading.Set(false)
			if err != nil {
				w.fileHistoryErr.Set(err.Error())
				return
			}
			w.fileHistoryCommits.Set(commits)
		})
	}()
}

func (w *window) fileHistoryDialog() {
	ui.Dialog(w.fileHistoryOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(append(roostDialogPanelStyle(pal, 640), s.Height(500))...).Children(func() {
			roostDialogHeader(pal, iconCommit, func() string {
				return w.t("diff.file_history") + " · " + w.fileHistoryPath.Get()
			}, func() { w.fileHistoryOpen.Set(false) })

			ui.Show(w.fileHistoryLoading, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(12)).Children(func() {
					ui.Spinner().Style(s.Width(16), s.Height(16))
					ui.Text(w.t("empty.loading_commits")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
				})
			}, nil)

			ui.Show(func() bool { return w.fileHistoryErr.Get() != "" }, func() {
				ui.Box().Style(s.Padding(8, 10), s.Radius(radiusSm), s.Background(pal.delBg)).Children(func() {
					ui.Text(w.fileHistoryErr).Style(s.FontSize(fontSmall), s.TextColor(pal.delText))
				})
			}, nil)

			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.PaddingRight(8)).Children(func() {
					ui.Dynamic(func() {
						commits := w.fileHistoryCommits.Get()
						if len(commits) == 0 && !w.fileHistoryLoading.Get() && w.fileHistoryErr.Get() == "" {
							ui.Text(w.t("diff.file_history_empty")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Padding(12))
							return
						}
						for _, cm := range commits {
							cItem := cm
							ui.ButtonBase().Label(cItem.Subject).Style(
								s.Width(s.Fill), s.Padding(8, 10), s.Radius(radiusMd),
								s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder),
								s.Hover(s.Background(pal.hover)),
							).OnClick(func() {
								w.fileHistoryOpen.Set(false)
								w.commitOpen.Set(false)
								w.setSource(source{kind: sourceCommit, ref: cItem.Hash})
							}).Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
										ui.Text(cItem.Short).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.ref), s.NoShrink(true))
										ui.Text(cItem.Subject).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
									})
									ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
										ui.Text(cItem.Author).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
										if !cItem.Time.IsZero() {
											ui.Text(w.formatRelativeTime(cItem.Time)).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
										}
									})
								})
							})
						}
					})
				})
			})
		})
	})
}

func (w *window) openBlame(f *fileState) {
	if w.repo == nil || f == nil {
		return
	}
	w.blamePath.Set(f.Path)
	w.blameLines.Set(nil)
	w.blameErr.Set("")
	w.blameLoading.Set(true)
	w.blameOpen.Set(true)
	repo := w.repo
	path := f.Path
	rev := ""
	if w.source.kind == sourceCommit && w.source.ref != "" {
		rev = w.source.ref
	} else if w.pr != nil && w.pr.head != "" {
		rev = w.pr.head
	} else if w.mr != nil && w.mr.head != "" {
		rev = w.mr.head
	}
	go func() {
		lines, err := repo.Blame(rev, path)
		w.postWork(func() {
			w.blameLoading.Set(false)
			if err != nil {
				w.blameErr.Set(err.Error())
				return
			}
			w.blameLines.Set(lines)
		})
	}()
}

func (w *window) blameDialog() {
	ui.Dialog(w.blameOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(append(roostDialogPanelStyle(pal, 860), s.Height(560))...).Children(func() {
			roostDialogHeader(pal, iconCommit, func() string {
				return w.t("diff.git_blame") + " · " + w.blamePath.Get()
			}, func() { w.blameOpen.Set(false) })

			ui.Show(w.blameLoading, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(12)).Children(func() {
					ui.Spinner().Style(s.Width(16), s.Height(16))
					ui.Text(w.t("diff.blame_loading")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
				})
			}, nil)

			ui.Show(func() bool { return w.blameErr.Get() != "" }, func() {
				ui.Box().Style(s.Padding(8, 10), s.Radius(radiusSm), s.Background(pal.delBg)).Children(func() {
					ui.Text(w.blameErr).Style(s.FontSize(fontSmall), s.TextColor(pal.delText))
				})
			}, nil)

			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(1), s.PaddingRight(8)).Children(func() {
					ui.Dynamic(func() {
						lines := w.blameLines.Get()
						if len(lines) == 0 {
							return
						}
						prevHash := ""
						maxShow := min(len(lines), 800)
						for _, bl := range lines[:maxShow] {
							item := bl
							sameGroup := item.Hash == prevHash
							prevHash = item.Hash
							isUncommitted := strings.Trim(item.Hash, "0") == ""
							ui.Row().Style(s.Width(s.Fill), s.Padding(2, 6), s.Gap(8), s.Align(s.Center), s.Hover(s.Background(pal.hover))).Children(func() {
								ui.Textf("%4d", item.Line).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Width(38), s.NoShrink(true))
								if !sameGroup {
									if isUncommitted {
										ui.Text("local").Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(pal.muted), s.Width(60), s.NoShrink(true))
									} else {
										ui.ButtonBase().Label(item.Short).Tooltip(item.Summary).Style(s.Width(60), s.NoShrink(true), s.Padding(1, 3), s.Radius(radiusXs), s.Hover(s.Background(pal.pill))).OnClick(func() {
											w.blameOpen.Set(false)
											w.setSource(source{kind: sourceCommit, ref: item.Hash})
										}).Children(func() {
											ui.Text(item.Short).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(pal.ref))
										})
									}
									meta := item.Author
									if !item.Time.IsZero() && !isUncommitted {
										meta += " · " + w.formatRelativeTime(item.Time)
									}
									ui.Text(meta).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.Width(170), s.SingleLine(true), s.NoShrink(true))
								} else {
									ui.Box().Style(s.Width(60), s.NoShrink(true))
									ui.Box().Style(s.Width(170), s.NoShrink(true))
								}
								ui.Text(item.Text).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							})
						}
						if len(lines) > maxShow {
							ui.Text(w.tf("diff.blame_truncated", maxShow, len(lines))).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Padding(8))
						}
					})
				})
			})
		})
	})
}

func (w *window) openAddWorktreeDialog() {
	if w.repo == nil {
		return
	}
	parent := filepath.Dir(w.repo.Root)
	base := filepath.Base(w.repo.Root)
	w.addWorktreePath.Set(filepath.Join(parent, base+"-wt"))
	w.addWorktreeBranch.Set("")
	w.addWorktreeNewBranch.Set(true)
	w.addWorktreeOpen.Set(true)
}

func (w *window) addWorktreeDialog() {
	ui.Dialog(w.addWorktreeOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 460)...).Children(func() {
			roostDialogHeader(pal, iconFolder, w.t("git.add_worktree"), func() { w.addWorktreeOpen.Set(false) })
			ui.Text(w.t("git.worktree_path")).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(w.addWorktreePath).Placeholder("/path/to/worktree").AutoFocus().Style(s.Width(s.Fill))
			ui.Text(w.t("git.worktree_branch")).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(w.addWorktreeBranch).Placeholder("feature/my-task").Style(s.Width(s.Fill))
			ui.Checkbox(w.addWorktreeNewBranch, w.t("git.worktree_new_branch"))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.addWorktreeOpen.Set(false) })
				ui.PrimaryButton(w.t("git.create")).OnClick(func() {
					wtPath := strings.TrimSpace(w.addWorktreePath.Peek())
					wtBranch := strings.TrimSpace(w.addWorktreeBranch.Peek())
					newBr := w.addWorktreeNewBranch.Peek()
					if wtPath == "" {
						return
					}
					w.addWorktreeOpen.Set(false)
					w.runGitAction(w.tfPeek("git.notice_worktree_added", filepath.Base(wtPath)), func() (string, error) {
						return w.repo.AddWorktree(wtPath, wtBranch, newBr)
					})
				})
			})
		})
	})
}

func (w *window) openRewordHeadDialog(cm git.Commit) {
	msg := cm.Subject
	if strings.TrimSpace(cm.Body) != "" {
		msg += "\n\n" + strings.TrimSpace(cm.Body)
	}
	w.rewordMsg.Set(msg)
	w.rewordOpen.Set(true)
}

func (w *window) rewordDialog() {
	ui.Dialog(w.rewordOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 480)...).Children(func() {
			roostDialogHeader(pal, iconCommit, w.t("git.reword_commit"), func() { w.rewordOpen.Set(false) })
			ui.TextArea(w.rewordMsg).Placeholder(func() string { return w.t("commit.subject_placeholder") }).Style(s.Width(s.Fill), s.Height(130))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.rewordOpen.Set(false) })
				ui.PrimaryButton(w.t("settings.save")).OnClick(func() {
					msg := strings.TrimSpace(w.rewordMsg.Peek())
					if msg == "" || w.repo == nil {
						return
					}
					w.rewordOpen.Set(false)
					w.runGitAction(w.tPeek("git.notice_reworded"), func() (string, error) {
						return w.repo.RewordHead(msg)
					})
				})
			})
		})
	})
}

// canSquashCommitsFromHead reports whether commits is a contiguous run of at
// least 2 commits starting at HEAD (newest-first or oldest-first).
func canSquashCommitsFromHead(repo *git.Repo, commits []git.Commit) bool {
	if repo == nil || len(commits) < 2 {
		return false
	}
	head := repo.HeadHash()
	if head == "" {
		return false
	}
	top, err := repo.Log(0, len(commits))
	if err != nil || len(top) < len(commits) {
		return false
	}
	want := make(map[string]bool, len(commits))
	for _, c := range commits {
		want[c.Hash] = true
	}
	for i := 0; i < len(commits); i++ {
		if !want[top[i].Hash] {
			return false
		}
	}
	return top[0].Hash == head
}

func (w *window) openSquashDialog(commits []git.Commit) {
	if len(commits) < 2 {
		return
	}
	var b strings.Builder
	for i, cm := range commits {
		if i == 0 {
			b.WriteString(cm.Subject)
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "- %s\n", cm.Subject)
	}
	w.squashCount.Set(len(commits))
	w.squashMsg.Set(strings.TrimSpace(b.String()))
	w.squashOpen.Set(true)
}

func (w *window) squashDialog() {
	ui.Dialog(w.squashOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 500)...).Children(func() {
			roostDialogHeader(pal, iconCommit, func() string { return w.tf("git.squash_title", w.squashCount.Get()) }, func() { w.squashOpen.Set(false) })
			ui.Text(func() string { return w.tf("git.squash_hint", w.squashCount.Get()) }).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
			ui.TextArea(w.squashMsg).Style(s.Width(s.Fill), s.Height(150))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.squashOpen.Set(false) })
				ui.PrimaryButton(w.t("git.squash_confirm")).OnClick(func() {
					msg := strings.TrimSpace(w.squashMsg.Peek())
					cnt := w.squashCount.Peek()
					if msg == "" || cnt < 2 || w.repo == nil {
						return
					}
					w.squashOpen.Set(false)
					w.runGitAction(w.tfPeek("git.notice_squashed", cnt), func() (string, error) {
						return w.repo.SquashLastCommits(cnt, msg)
					})
				})
			})
		})
	})
}
