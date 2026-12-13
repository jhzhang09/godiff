package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) refreshGitWorkflow() {
	if w.repo == nil {
		return
	}
	repo := w.repo
	go func() {
		st := repo.BranchStatus()
		branches, _ := repo.Branches()
		stashes, _ := repo.Stashes()
		tags, _ := repo.Tags()
		reflog, _ := repo.Reflog(25)
		cmdLog := repo.CommandLog()
		w.postWork(func() {
			w.branchStatusSig.Set(st)
			if st.Branch != "" {
				w.branch = st.Branch
				w.branchSig.Set(st.Branch)
			}
			w.gitBranchesSig.Set(branches)
			w.gitStashesSig.Set(stashes)
			w.gitTagsSig.Set(tags)
			w.gitReflogSig.Set(reflog)
			w.gitCmdLogSig.Set(cmdLog)
		})
	}()
}

func (w *window) askGitConfirm(title, msg string, fn func()) {
	w.gitConfirmTitle.Set(title)
	w.gitConfirmMsg.Set(msg)
	w.gitConfirmAction = fn
	w.gitConfirmOpen.Set(true)
}

func (w *window) runGitAction(noticePrefix string, fn func() (string, error)) {
	if w.repo == nil {
		return
	}
	w.gitBusy.Set(true)
	w.gitErr.Set("")
	w.gitNotice.Set("")
	w.gitCheckoutFailedBranch.Set("")
	w.gitCheckoutFailedRemote.Set(false)
	w.gitStatusDismissed.Set(false)
	go func() {
		out, err := fn()
		w.postWork(func() {
			w.gitBusy.Set(false)
			if err != nil {
				w.gitErr.Set(err.Error())
			} else {
				msg := noticePrefix
				if out != "" {
					firstLine, _, _ := strings.Cut(out, "\n")
					if firstLine != "" {
						msg = noticePrefix + ": " + firstLine
					}
				}
				w.gitNotice.Set(msg)
			}
			w.refresh()
		})
	}()
}

func isCheckoutDirtyConflict(errMsg string) bool {
	low := strings.ToLower(errMsg)
	return strings.Contains(low, "would be overwritten by checkout") ||
		strings.Contains(low, "local changes to the following files") ||
		strings.Contains(low, "untracked working tree files") ||
		strings.Contains(low, "please commit your changes or stash them")
}

func (w *window) checkoutBranchSafe(name string, remote bool) {
	if w.repo == nil {
		return
	}
	w.gitBusy.Set(true)
	w.gitErr.Set("")
	w.gitNotice.Set("")
	w.gitCheckoutFailedBranch.Set("")
	w.gitCheckoutFailedRemote.Set(false)
	w.gitStatusDismissed.Set(false)
	go func() {
		err := w.repo.CheckoutBranch(name, remote)
		w.postWork(func() {
			w.gitBusy.Set(false)
			if err != nil {
				w.gitErr.Set(err.Error())
				if isCheckoutDirtyConflict(err.Error()) {
					w.gitCheckoutFailedBranch.Set(name)
					w.gitCheckoutFailedRemote.Set(remote)
				}
			} else {
				w.gitNotice.Set(w.tf("git.notice_checked_out", name))
				w.gitSelectedBranch.Set("")
				if w.source.kind != sourceWorkingTree {
					w.setSource(source{kind: sourceWorkingTree})
				} else {
					w.refresh()
				}
			}
			w.refreshGitWorkflow()
			go w.loadHistory()
		})
	}()
}

func (w *window) gitTab(pal *palette) {
	w.gitRefsTree(pal)
}

type branchLeaf struct {
	display string
	info    git.BranchInfo
}

type branchTreeNode struct {
	name     string
	key      string
	dirs     []*branchTreeNode
	branches []branchLeaf
	count    int
}

func buildBranchTree(branches []git.BranchInfo, scope string) *branchTreeNode {
	root := &branchTreeNode{key: scope}
	dirMap := map[*branchTreeNode]map[string]*branchTreeNode{}

	for _, b := range branches {
		parts := strings.Split(b.Name, "/")
		cur := root
		curKey := scope
		for i := 0; i < len(parts)-1; i++ {
			seg := parts[i]
			if curKey == "" {
				curKey = seg
			} else {
				curKey = curKey + ":" + seg
			}
			if dirMap[cur] == nil {
				dirMap[cur] = map[string]*branchTreeNode{}
			}
			child := dirMap[cur][seg]
			if child == nil {
				child = &branchTreeNode{name: seg, key: curKey}
				dirMap[cur][seg] = child
				cur.dirs = append(cur.dirs, child)
			}
			cur = child
		}
		cur.branches = append(cur.branches, branchLeaf{
			display: parts[len(parts)-1],
			info:    b,
		})
	}

	var finalize func(n *branchTreeNode, isRoot bool) int
	finalize = func(n *branchTreeNode, isRoot bool) int {
		total := len(n.branches)
		if len(n.branches) > 1 {
			sort.SliceStable(n.branches, func(i, j int) bool {
				return n.branches[i].info.Current && !n.branches[j].info.Current
			})
		}
		sort.SliceStable(n.dirs, func(i, j int) bool {
			if isRoot && scope == "remote" {
				if n.dirs[i].name == "origin" && n.dirs[j].name != "origin" {
					return true
				}
				if n.dirs[j].name == "origin" && n.dirs[i].name != "origin" {
					return false
				}
			}
			return strings.ToLower(n.dirs[i].name) < strings.ToLower(n.dirs[j].name)
		})
		for _, d := range n.dirs {
			total += finalize(d, false)
		}
		n.count = total
		return total
	}
	finalize(root, true)
	return root
}

// gitRefsTree renders the left column of the IDEA-style 3-column Git workspace:
// Quick Sync card + Scope Pins (All / HEAD) + collapsible Local / Remote / Tags / Stashes tree.
func (w *window) gitRefsTree(pal *palette) {
	roostSidebarHeader(pal, func() string { return w.t("tab.git") }, func() string {
		n := len(w.gitBranchesSig.Get())
		if n == 0 {
			return ""
		}
		return fmt.Sprintf("%d", n)
	}, func() {
		roostCircleIconButton(pal, iconPlus, func() string { return w.t("git.new_branch") }).
			Menu(func(m *ui.Menu) {
				m.Item(w.tPeek("git.new_branch") + "…").OnClick(func() {
					w.newBranchName.Set("")
					w.newBranchBase.Set(w.branchSig.Peek())
					w.newBranchOpen.Set(true)
				})
				m.Item(w.tPeek("git.stash_save") + "…").OnClick(func() {
					w.stashMsg.Set("")
					w.stashSaveOpen.Set(true)
				})
				m.Item(w.tPeek("git.new_tag") + "…").OnClick(func() {
					w.newTagName.Set("")
					w.newTagRev.Set("HEAD")
					w.newTagMsg.Set("")
					w.newTagOpen.Set(true)
				})
			})
	})

	// Top Quick Sync Card (Branch status + Fetch / Pull / Push)
	ui.Column().Style(s.Margin(0, 10, 8), s.Padding(8, 10), s.Radius(radiusMd), s.Gap(6),
		s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder),
		s.Shadow(shadowHairline(pal))).Children(func() {
		ui.Dynamic(func() {
			st := w.branchStatusSig.Get()
			lbl := st.Branch
			if lbl == "" {
				lbl = w.branchSig.Get()
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Show(w.gitBusy, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(radiusXs), s.Background(pal.addBar), s.NoShrink(true))
					ui.Icon(iconBranch).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Accent))
				})
				ui.Text(lbl).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				if st.Behind > 0 || st.Ahead > 0 {
					ui.Text(fmt.Sprintf("↓%d ↑%d", st.Behind, st.Ahead)).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
				}
			})
			ui.Row().Style(s.Gap(4)).Children(func() {
				syncBtn := func(lbl string, onClick func()) {
					ui.ButtonBase().Label(lbl).Style(
						s.Grow(1), s.MinWidth(0), s.Height(26), s.Padding(0, 6), s.Radius(radiusSm),
						s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder),
						s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.Background(pal.hover)),
					).Disabled(w.gitBusy).OnClick(onClick).Children(func() {
						ui.Text(lbl).Style(s.FontSize(fontSmall), s.FontWeight(s.Medium), s.SingleLine(true),
							s.TextColor(func() s.Color {
								if w.gitBusy.Get() {
									return s.Palette.TextMuted
								}
								return s.Palette.Text
							}))
					})
				}
				syncBtn(w.t("toolbar.fetch"), func() {
					w.runGitAction(w.tPeek("git.notice_fetched"), func() (string, error) {
						ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
						defer cancel()
						return w.repo.FetchAll(ctx)
					})
				})
				pullLbl := w.t("toolbar.pull")
				if st.Behind > 0 {
					pullLbl = fmt.Sprintf("%s ↓%d", pullLbl, st.Behind)
				}
				syncBtn(pullLbl, func() {
					rebase := w.settingsSnapshot().PullRebase
					w.runGitAction(w.tPeek("git.notice_pulled"), func() (string, error) {
						ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
						defer cancel()
						return w.repo.Pull(ctx, rebase)
					})
				})
				pushLbl := w.t("toolbar.push")
				if st.Ahead > 0 {
					pushLbl = fmt.Sprintf("%s ↑%d", pushLbl, st.Ahead)
				}
				syncBtn(pushLbl, func() {
					w.runGitAction(w.tPeek("git.notice_pushed"), func() (string, error) {
						ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
						defer cancel()
						return w.repo.Push(ctx, false)
					})
				})
			})
		})
	})

	// Notice / Error banner inside sidebar (with dismiss × and Stash & Switch on checkout conflict)
	ui.Show(func() bool { return w.gitErr.Get() != "" }, func() {
		ui.Column().Style(s.Margin(0, 10, 6), s.Padding(8, 10), s.Radius(radiusSm), s.Gap(6), s.Background(pal.delBg)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
				ui.Text(w.gitErr).Style(s.FontSize(fontSmall), s.TextColor(pal.delText), s.Grow(1))
				ui.Button("×").Tooltip(w.t("git.dismiss")).OnClick(func() {
					w.gitErr.Set("")
					w.gitCheckoutFailedBranch.Set("")
				})
			})
			ui.Show(func() bool { return w.gitCheckoutFailedBranch.Get() != "" }, func() {
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.PrimaryButton(func() string { return w.t("git.stash_and_switch") }).OnClick(func() {
						target := w.gitCheckoutFailedBranch.Peek()
						remote := w.gitCheckoutFailedRemote.Peek()
						w.gitCheckoutFailedBranch.Set("")
						w.runGitAction(w.tf("git.notice_stashed_switched", target), func() (string, error) {
							if err := w.repo.StashSave("auto-stash before switching to "+target, true); err != nil {
								return "", err
							}
							if err := w.repo.CheckoutBranch(target, remote); err != nil {
								return "", err
							}
							return target, nil
						})
					})
				})
			}, nil)
		})
	}, nil)
	ui.Show(func() bool { return w.gitNotice.Get() != "" && w.gitErr.Get() == "" }, func() {
		ui.Row().Style(s.Margin(0, 10, 6), s.Padding(6, 10), s.Radius(radiusSm), s.Gap(6), s.Align(s.Center), s.Background(pal.addBg)).Children(func() {
			ui.Text(w.gitNotice).Style(s.FontSize(fontSmall), s.TextColor(pal.addText), s.Grow(1))
			ui.Button("×").Tooltip(w.t("git.dismiss")).OnClick(func() { w.gitNotice.Set("") })
		})
	}, nil)

	// Filter refs input
	ui.Row().Style(s.Padding(0, 10, 6), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.TextInput(w.gitBranchFilter).Placeholder(func() string { return w.t("git.filter_refs") }).Style(s.Grow(1))
	})

	// Unified IDEA Refs Tree (Scope Pins + Local + Remote + Tags + Stashes)
	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.ScrollView().TrackScroll(w.gitRefsScroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 14, 16, 8), s.Gap(3)).Children(func() {
			ui.Dynamic(func() {
				_ = w.gitRefDirsTick.Get()
				filterRef := w.gitLogFilterRef.Get()
				branches := w.gitBranchesSig.Get()
				tags := w.gitTagsSig.Get()
				stashes := w.gitStashesSig.Get()
				q := strings.ToLower(strings.TrimSpace(w.gitBranchFilter.Get()))
				curBranch := w.branchSig.Get()

				// Scope Pins: All / HEAD
				renderPin := func(label, targetRef string, active bool) {
					ui.ButtonBase().Label(label).Style(
						s.Width(s.Fill), s.Padding(5, 8, 5, 4), s.Radius(radiusMd),
						s.Background(func() s.Color {
							if active {
								return pal.rowSelected
							}
							return s.Transparent
						}),
						s.Hover(s.Background(pal.hover)),
					).OnClick(func() {
						w.gitSelectedBranch.Set("")
						w.setGitLogFilter(targetRef)
					}).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Box().Style(s.Width(3), s.Height(14), s.Radius(radiusXs), s.NoShrink(true),
								s.Background(func() s.Color {
									if active {
										return s.Palette.Accent
									}
									return s.Transparent
								}))
							ui.Icon(iconBranch).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(func() s.Color {
								if active {
									return s.Palette.Accent
								}
								return s.Palette.TextMuted
							}))
							ui.Text(label).Style(s.FontSize(fontBody), s.SingleLine(true), s.Grow(1), s.MinWidth(0),
								s.FontWeight(func() s.Weight {
									if active {
										return s.Semibold
									}
									return s.Regular
								}),
								s.TextColor(func() s.Color {
									if active {
										return s.Palette.Accent
									}
									return s.Palette.Text
								}))
						})
					})
				}

				renderPin(w.t("git.all_commits"), "", filterRef == "" && !w.gitShowReflog.Get())
				headLabel := w.t("git.head_branch")
				if curBranch != "" && curBranch != "HEAD" {
					headLabel = "HEAD (" + curBranch + ")"
				}
				renderPin(headLabel, "HEAD", filterRef == "HEAD" && !w.gitShowReflog.Get())

				var local, remote []git.BranchInfo
				for _, b := range branches {
					if q != "" && !strings.Contains(strings.ToLower(b.Name), q) {
						continue
					}
					if b.Remote {
						remote = append(remote, b)
					} else {
						local = append(local, b)
					}
				}

				renderSectionHeader := func(title string, openSig *ui.Signal[bool], onAdd func(), addTip string) {
					ui.Row().Style(s.Width(s.Fill), s.Padding(8, 4, 2), s.Align(s.Center), s.Gap(4)).Children(func() {
						ui.ButtonBase().Label(title).Style(s.Grow(1), s.MinWidth(0), s.Padding(3, 4), s.Radius(radiusSm), s.Hover(s.Background(pal.hover))).OnClick(func() {
							openSig.Update(func(v bool) bool { return !v })
						}).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start), s.Align(s.Center), s.Gap(4)).Children(func() {
								ui.Icon(func() *ui.SVG {
									if openSig.Get() {
										return iconChevronDown
									}
									return iconChevronRight
								}).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								ui.Text(title).Style(s.FontSize(fontMicro), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
							})
						})
						if onAdd != nil {
							ui.ButtonBase().Label(addTip).Tooltip(addTip).
								Style(s.Padding(2, 4), s.Radius(radiusSm), s.NoShrink(true), s.Hover(s.Background(pal.hover))).
								OnClick(onAdd).
								Children(func() {
									ui.Icon(iconPlus).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
								})
						}
					})
				}

				renderBranchLeaf := func(leaf branchLeaf, depth int) {
					br := leaf.info
					isFiltered := filterRef == br.Name
					indent := float32(depth) * 14
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(4, 6, 4, 4+indent),
						s.Radius(radiusMd),
						s.Align(s.Center),
						s.Gap(6),
						s.Background(func() s.Color {
							if isFiltered {
								return pal.rowSelected
							}
							return s.Transparent
						}),
						s.Hover(s.Background(pal.hover)),
					).Children(func() {
						ui.Box().Style(s.Width(3), s.Height(14), s.Radius(radiusXs), s.NoShrink(true),
							s.Background(func() s.Color {
								if isFiltered {
									return s.Palette.Accent
								}
								return s.Transparent
							}))
						ui.ButtonBase().Label(br.Name).Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
							w.setGitLogFilter(br.Name)
						}).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
								if br.Current {
									ui.Box().Style(s.Width(6), s.Height(6), s.Radius(radiusXs), s.Background(pal.addBar), s.NoShrink(true))
								} else {
									ui.Icon(iconBranch).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(func() s.Color {
										if isFiltered {
											return s.Palette.Accent
										}
										return s.Palette.TextMuted
									}))
								}
								ui.Text(leaf.display).Style(s.FontSize(fontBody), s.SingleLine(true), s.Grow(1), s.MinWidth(0),
									s.FontWeight(func() s.Weight {
										if br.Current || isFiltered {
											return s.Semibold
										}
										return s.Regular
									}),
									s.TextColor(func() s.Color {
										if isFiltered {
											return s.Palette.Accent
										}
										return s.Palette.Text
									}))
								if br.Ahead > 0 || br.Behind > 0 {
									ab := ""
									if br.Ahead > 0 {
										ab += fmt.Sprintf("↑%d ", br.Ahead)
									}
									if br.Behind > 0 {
										ab += fmt.Sprintf("↓%d", br.Behind)
									}
									ui.Text(strings.TrimSpace(ab)).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(pal.ref), s.NoShrink(true))
								}
								ui.Text(br.Hash).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							})
						})

						ui.ButtonBase().Label(w.t("git.branch_actions")).Tooltip(w.t("git.branch_actions")).
							Style(s.Padding(2, 4), s.Radius(radiusSm), s.NoShrink(true), s.Hover(s.Background(pal.hover))).
							Children(func() {
								ui.Icon(iconMore).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
							}).
							Menu(func(m *ui.Menu) {
								if !br.Current {
									m.Item(w.tPeek("git.checkout")).OnClick(func() {
										w.checkoutBranchSafe(br.Name, br.Remote)
									})
									m.Item(w.tPeek("git.compare_diff")).OnClick(func() {
										w.setSource(source{kind: sourceBranch, ref: br.Name})
									})
								}
								m.Item(w.tPeek("git.new_branch_from")).OnClick(func() {
									w.newBranchName.Set("")
									w.newBranchBase.Set(br.Name)
									w.newBranchOpen.Set(true)
								})
								if !br.Current {
									m.Separator()
									m.Item(w.tPeek("git.merge") + "…").OnClick(func() {
										w.askGitConfirm(
											w.tPeek("git.merge"),
											w.tf("git.confirm_merge", br.Name, w.branchSig.Peek()),
											func() {
												w.runGitAction(w.tf("git.notice_merged", br.Name), func() (string, error) {
													return w.repo.MergeBranch(br.Name)
												})
											},
										)
									})
									m.Item(w.tPeek("git.rebase") + "…").OnClick(func() {
										w.askGitConfirm(
											w.tPeek("git.rebase"),
											w.tf("git.confirm_rebase", w.branchSig.Peek(), br.Name),
											func() {
												w.runGitAction(w.tf("git.notice_rebased", br.Name), func() (string, error) {
													return w.repo.RebaseBranch(br.Name)
												})
											},
										)
									})
								}
								if !br.Remote {
									m.Separator()
									m.Item(w.tPeek("git.rename") + "…").OnClick(func() {
										w.renameBranchOld.Set(br.Name)
										w.renameBranchNew.Set(br.Name)
										w.renameBranchOpen.Set(true)
									})
									if !br.Current {
										m.Item(w.tPeek("git.delete") + "…").OnClick(func() {
											w.askGitConfirm(
												w.tPeek("git.delete"),
												w.tf("git.confirm_delete_branch", br.Name),
												func() {
													w.runGitAction(w.tf("git.notice_deleted", br.Name), func() (string, error) {
														return "", w.repo.DeleteBranch(br.Name, false)
													})
												},
											)
										})
										m.Item(w.tPeek("git.force_delete") + "…").OnClick(func() {
											w.askGitConfirm(
												w.tPeek("git.force_delete"),
												w.tf("git.confirm_force_delete_branch", br.Name),
												func() {
													w.runGitAction(w.tf("git.notice_force_deleted", br.Name), func() (string, error) {
														return "", w.repo.DeleteBranch(br.Name, true)
													})
												},
											)
										})
									}
								} else {
									m.Separator()
									m.Item(w.tPeek("git.delete_remote") + "…").OnClick(func() {
										w.askGitConfirm(
											w.tPeek("git.delete_remote"),
											w.tf("git.confirm_delete_remote", br.Name),
											func() {
												w.runGitAction(w.tf("git.notice_deleted_remote", br.Name), func() (string, error) {
													return w.repo.DeleteRemoteBranch(br.Name)
												})
											},
										)
									})
								}
							})
					})
				}

				var renderBranchNode func(node *branchTreeNode, depth int)
				renderBranchNode = func(node *branchTreeNode, depth int) {
					for _, dir := range node.dirs {
						d := dir
						expanded := q != "" || !w.gitClosedRefDirs[d.key]
						indent := float32(depth) * 14
						ui.ButtonBase().Label(d.name).Style(
							s.Width(s.Fill),
							s.Padding(4, 8, 4, 10+indent),
							s.Radius(radiusSm),
							s.Hover(s.Background(pal.hover)),
						).OnClick(func() {
							w.gitClosedRefDirs[d.key] = !w.gitClosedRefDirs[d.key]
							w.gitRefDirsTick.Update(func(n int) int { return n + 1 })
						}).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start), s.Align(s.Center), s.Gap(5)).Children(func() {
								chev := iconChevronRight
								fld := iconFolder
								if expanded {
									chev = iconChevronDown
									fld = iconFolderOpen
								}
								ui.Icon(chev).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								ui.Icon(fld).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								ui.Text(d.name).Style(s.FontSize(fontBody), s.FontWeight(s.Medium), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
								ui.Text(fmt.Sprintf("%d", d.count)).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							})
						})
						if expanded {
							renderBranchNode(d, depth+1)
						}
					}
					for _, leaf := range node.branches {
						renderBranchLeaf(leaf, depth)
					}
				}

				// LOCAL (N)
				renderSectionHeader(w.tf("git.local", len(local)), w.gitLocalOpen, func() {
					w.newBranchName.Set("")
					w.newBranchBase.Set(w.branchSig.Peek())
					w.newBranchOpen.Set(true)
				}, w.t("git.new_branch"))
				if w.gitLocalOpen.Get() {
					renderBranchNode(buildBranchTree(local, "local"), 0)
				}

				// REMOTE (N)
				if len(remote) > 0 {
					renderSectionHeader(w.tf("git.remote", len(remote)), w.gitRemoteOpen, nil, "")
					if w.gitRemoteOpen.Get() {
						renderBranchNode(buildBranchTree(remote, "remote"), 0)
					}
				}

				// TAGS (N)
				var filteredTags []git.TagInfo
				for _, tg := range tags {
					if q != "" && !strings.Contains(strings.ToLower(tg.Name), q) {
						continue
					}
					filteredTags = append(filteredTags, tg)
				}
				renderSectionHeader(w.tf("git.tags_count", len(filteredTags)), w.gitTagsOpen, func() {
					w.newTagName.Set("")
					w.newTagRev.Set("HEAD")
					w.newTagMsg.Set("")
					w.newTagOpen.Set(true)
				}, w.t("git.new_tag"))
				if w.gitTagsOpen.Get() {
					if len(filteredTags) == 0 {
						ui.Text(w.t("git.no_tags")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Padding(2, 12))
					} else {
						for _, tg := range filteredTags {
							tItem := tg
							isTagFiltered := filterRef == tItem.Name
							ui.Row().Style(s.Width(s.Fill), s.Padding(4, 6, 4, 4), s.Radius(radiusMd), s.Align(s.Center), s.Gap(6),
								s.Background(func() s.Color {
									if isTagFiltered {
										return pal.rowSelected
									}
									return s.Transparent
								}),
								s.Hover(s.Background(pal.hover))).Children(func() {
								ui.Box().Style(s.Width(3), s.Height(14), s.Radius(radiusXs), s.NoShrink(true),
									s.Background(func() s.Color {
										if isTagFiltered {
											return s.Palette.Accent
										}
										return s.Transparent
									}))
								ui.ButtonBase().Label(tItem.Name).Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
									w.setGitLogFilter(tItem.Name)
									w.setSource(source{kind: sourceCommit, ref: tItem.Name})
								}).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
										ui.Icon(iconTag).Style(s.Width(12), s.Height(12), s.TextColor(pal.ref), s.NoShrink(true))
										ui.Text(tItem.Name).Style(s.FontSize(fontBody), s.FontWeight(s.Medium), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
										ui.Text(tItem.Hash).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
									})
								})
								ui.ButtonBase().Label(w.t("git.tag_actions")).Tooltip(w.t("git.tag_actions")).
									Style(s.Padding(2, 4), s.Radius(radiusSm), s.NoShrink(true), s.Hover(s.Background(pal.hover))).
									Children(func() {
										ui.Icon(iconMore).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
									}).
									Menu(func(m *ui.Menu) {
										m.Item(w.tPeek("git.push_tag")).OnClick(func() {
											w.runGitAction(w.tf("git.notice_pushed_tag", tItem.Name), func() (string, error) {
												return w.repo.PushTag(tItem.Name)
											})
										})
										m.Item(w.tPeek("git.copy_name")).OnClick(func() {
											if c := ui.Current(); c != nil {
												c.WriteClipboard(tItem.Name)
												c.Toast(w.tf("git.notice_copied", tItem.Name))
											}
										})
										m.Separator()
										m.Item(w.tPeek("git.delete") + "…").OnClick(func() {
											w.askGitConfirm(
												w.tPeek("git.delete"),
												w.tf("git.confirm_delete_tag", tItem.Name),
												func() {
													w.runGitAction(w.tf("git.notice_deleted_tag", tItem.Name), func() (string, error) {
														return "", w.repo.DeleteTag(tItem.Name)
													})
												},
											)
										})
									})
							})
						}
					}
				}

				// STASHES (N)
				var filteredStashes []git.StashEntry
				for _, st := range stashes {
					if q != "" && !strings.Contains(strings.ToLower(st.Ref+" "+st.Message), q) {
						continue
					}
					filteredStashes = append(filteredStashes, st)
				}
				renderSectionHeader(w.tf("git.stashes_count", len(filteredStashes)), w.gitStashesOpen, func() {
					w.stashMsg.Set("")
					w.stashSaveOpen.Set(true)
				}, w.t("git.stash_save"))
				if w.gitStashesOpen.Get() {
					if len(filteredStashes) == 0 {
						ui.Text(w.t("git.no_stashes")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Padding(2, 12))
					} else {
						src := w.sourceSig.Get()
						for _, st := range filteredStashes {
							entry := st
							isStashSel := src.kind == sourceStash && src.ref == entry.Ref
							ui.Row().Style(s.Width(s.Fill), s.Padding(4, 6, 4, 4), s.Radius(radiusMd), s.Align(s.Center), s.Gap(6),
								s.Background(func() s.Color {
									if isStashSel {
										return pal.rowSelected
									}
									return s.Transparent
								}),
								s.Hover(s.Background(pal.hover))).Children(func() {
								ui.Box().Style(s.Width(3), s.Height(14), s.Radius(radiusXs), s.NoShrink(true),
									s.Background(func() s.Color {
										if isStashSel {
											return s.Palette.Accent
										}
										return s.Transparent
									}))
								ui.ButtonBase().Label(entry.Message).Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
									w.setSource(source{kind: sourceStash, ref: entry.Ref})
								}).Children(func() {
									ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
										ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center)).Children(func() {
											ui.Icon(iconStash).Style(s.Width(12), s.Height(12), s.TextColor(pal.ref), s.NoShrink(true))
											ui.Text(entry.Ref).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(pal.ref), s.NoShrink(true))
											if entry.Branch != "" {
												ui.Text(entry.Branch).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
											}
										})
										ui.Text(entry.Message).Style(s.FontSize(fontSmall), s.SingleLine(true))
									})
								})
								ui.ButtonBase().Label(w.t("git.stashes")).Tooltip(w.t("git.stashes")).
									Style(s.Padding(2, 4), s.Radius(radiusSm), s.NoShrink(true), s.Hover(s.Background(pal.hover))).
									Children(func() {
										ui.Icon(iconMore).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
									}).
									Menu(func(m *ui.Menu) {
										m.Item(w.tPeek("git.apply")).OnClick(func() {
											w.runGitAction(w.tf("git.notice_applied", entry.Ref), func() (string, error) {
												return "", w.repo.StashApply(entry.Ref)
											})
										})
										m.Item(w.tPeek("git.pop")).OnClick(func() {
											if w.source.kind == sourceStash {
												w.setSource(source{kind: sourceWorkingTree})
											}
											w.runGitAction(w.tf("git.notice_popped", entry.Ref), func() (string, error) {
												return "", w.repo.StashPop(entry.Ref)
											})
										})
										m.Separator()
										m.Item(w.tPeek("git.drop") + "…").OnClick(func() {
											w.askGitConfirm(
												w.tPeek("git.drop"),
												w.tf("git.confirm_drop_stash", entry.Ref),
												func() {
													if w.source.kind == sourceStash {
														w.setSource(source{kind: sourceWorkingTree})
													}
													w.runGitAction(w.tf("git.notice_dropped", entry.Ref), func() (string, error) {
														return "", w.repo.StashDrop(entry.Ref)
													})
												},
											)
										})
									})
							})
						}
					}
				}
			})
		})
		})
		w.backToTopButton(pal, w.gitRefsScroll, true)
	})
}

func (w *window) stashBanner(pal *palette, ref string) {
	var found *git.StashEntry
	for _, st := range w.gitStashesSig.Get() {
		if st.Ref == ref {
			cp := st
			found = &cp
			break
		}
	}
	ui.Row().Style(s.Padding(12, 16), s.Radius(radiusLg), s.Gap(10), s.Align(s.Center),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Icon(iconStash).Style(s.Width(18), s.Height(18), s.TextColor(pal.ref))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			title := ref
			if found != nil && found.Message != "" {
				title = found.Message
			}
			ui.Text(title).Style(s.FontSize(fontSubhead), s.FontWeight(s.Bold), s.SingleLine(true))
			meta := ref
			if found != nil && found.Branch != "" {
				meta += " · on " + found.Branch
			}
			ui.Text(meta).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
		})
		ui.Button(w.t("git.ai_review")).OnClick(func() {
			w.openAIForSource(source{kind: sourceStash, ref: ref}, aiModeReview, true)
		})
		ui.Button(w.t("git.apply")).OnClick(func() {
			w.runGitAction(w.tf("git.notice_applied", ref), func() (string, error) {
				return "", w.repo.StashApply(ref)
			})
		})
		ui.PrimaryButton(w.t("git.pop")).OnClick(func() {
			w.setSource(source{kind: sourceWorkingTree})
			w.runGitAction(w.tf("git.notice_popped", ref), func() (string, error) {
				return "", w.repo.StashPop(ref)
			})
		})
		ui.Button(w.t("git.drop")).OnClick(func() {
			w.askGitConfirm(
				w.t("git.drop"),
				w.tf("git.confirm_drop_stash", ref),
				func() {
					w.setSource(source{kind: sourceWorkingTree})
					w.runGitAction(w.tf("git.notice_dropped", ref), func() (string, error) {
						return "", w.repo.StashDrop(ref)
					})
				},
			)
		})
	})
}

func (w *window) branchCompareBanner(pal *palette, ref string) {
	var isRemote bool
	for _, b := range w.gitBranchesSig.Get() {
		if b.Name == ref {
			isRemote = b.Remote
			break
		}
	}
	cur := w.branchSig.Get()
	if cur == "" {
		cur = "HEAD"
	}
	ui.Row().Style(s.Padding(12, 16), s.Radius(radiusLg), s.Gap(10), s.Align(s.Center),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Icon(iconBranch).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.Accent), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(w.tf("git.comparing_branch", cur, ref)).Style(s.FontSize(fontSubhead), s.FontWeight(s.Bold), s.SingleLine(true))
			ui.Text(ref).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		if ref != cur {
			ui.PrimaryButton(w.t("git.checkout")).OnClick(func() {
				w.checkoutBranchSafe(ref, isRemote)
			})
			ui.Button(w.t("git.merge") + "…").OnClick(func() {
				w.askGitConfirm(
					w.t("git.merge"),
					w.tf("git.confirm_merge", ref, w.branchSig.Peek()),
					func() {
						w.runGitAction(w.tf("git.notice_merged", ref), func() (string, error) {
							return w.repo.MergeBranch(ref)
						})
					},
				)
			})
		}
		ui.Button(w.t("git.ai_review")).OnClick(func() {
			w.openAIForSource(source{kind: sourceBranch, ref: ref}, aiModeReview, true)
		})
		ui.Button(w.t("toolbar.return_worktree")).OnClick(func() {
			w.setSource(w.launchWorkTree())
		})
	})
}

func (w *window) gitReflogList(pal *palette) {
	ui.Row().Style(s.Padding(0, 10, 6), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Button(w.t("git.undo") + " (HEAD@{1})").OnClick(func() {
			w.askGitConfirm(
				w.t("git.undo"),
				w.tPeek("git.confirm_undo_reflog"),
				func() {
					w.runGitAction(w.tPeek("git.notice_undid"), func() (string, error) {
						return w.repo.UndoLastReflog()
					})
				},
			)
		})
	})

	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.ScrollView().TrackScroll(w.gitReflogScroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 14, 16, 8), s.Gap(4)).Children(func() {
			ui.Dynamic(func() {
				entries := w.gitReflogSig.Get()
				for _, re := range entries {
					item := re
					ui.Row().Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(radiusSm), s.Align(s.Center), s.Gap(6),
						s.Hover(s.Background(pal.hover))).Children(func() {
						ui.ButtonBase().Label(item.Ref).Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
							w.setSource(source{kind: sourceCommit, ref: item.Hash})
						}).Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
								ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									ui.Text(item.Ref).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(pal.ref))
									ui.Text(item.Hash).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
									ui.Text(item.Action).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.SingleLine(true))
								})
								ui.Text(item.Subject).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
							})
						})
						ui.Button(w.t("git.reset_short")).OnClick(func() {
							w.resetTargetRev.Set(item.Ref)
							w.resetMode.Set(1)
							w.resetDialogOpen.Set(true)
						})
					})
				}
			})
		})
		})
		w.backToTopButton(pal, w.gitReflogScroll, true)
	})
}

func (w *window) conflictBanner(pal *palette) {
	ui.Show(func() bool {
		return w.repo != nil && w.branchStatusSig.Get().State != ""
	}, func() {
		ui.Dynamic(func() {
			st := w.branchStatusSig.Get()
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(8, 16),
				s.Gap(10),
				s.Align(s.Center),
				s.Background(pal.delBg),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(pal.delText.Alpha(0.35)),
			).Children(func() {
				ui.Icon(iconAlert).Style(s.Width(15), s.Height(15), s.TextColor(pal.delText))
				ui.Text(strings.ToUpper(st.State) + " IN PROGRESS").Style(s.FontSize(fontBody), s.FontWeight(s.Bold), s.TextColor(pal.delText))
				ui.Text(w.t("git.conflict_hint")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
				ui.PrimaryButton(w.t("git.continue")).OnClick(func() {
					w.runGitAction("Continued "+st.State, func() (string, error) {
						return w.repo.ContinueOperation()
					})
				})
				ui.Button(w.t("git.abort")).OnClick(func() {
					w.runGitAction("Aborted "+st.State, func() (string, error) {
						return "", w.repo.AbortOperation()
					})
				})
			})
		})
	}, nil)
}

func (w *window) gitStatusBar(pal *palette) {
	ui.Show(func() bool {
		return w.repo != nil && len(w.gitCmdLogSig.Get()) > 0 && !w.gitStatusDismissed.Get()
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.cardBorder), s.Background(pal.headerBg)).Children(func() {
			ui.Show(w.gitLogOpen, func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(130)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(6, 14), s.Gap(3)).Children(func() {
						ui.Dynamic(func() {
							logs := w.gitCmdLogSig.Get()
							start := max(0, len(logs)-15)
							for i := len(logs) - 1; i >= start; i-- {
								entry := logs[i]
								col := pal.addText
								if entry.Err != "" {
									col = pal.delText
								}
								ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
									ui.Text(entry.Time.Format("15:04:05")).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
									ui.Text("git " + strings.Join(entry.Args, " ")).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(col), s.SingleLine(true), s.Grow(1))
									if entry.Err != "" {
										ui.Text(entry.Err).Style(s.FontSize(fontMicro), s.TextColor(pal.delText), s.SingleLine(true))
									}
								})
							}
						})
					})
				})
			}, nil)

			ui.Dynamic(func() {
				logs := w.gitCmdLogSig.Get()
				if len(logs) == 0 {
					return
				}
				last := logs[len(logs)-1]
				col := s.Palette.TextMuted
				if last.Err != "" {
					col = pal.delText
				}
				ui.Row().Style(s.Width(s.Fill), s.Padding(3, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("git " + strings.Join(last.Args, " ")).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(col), s.SingleLine(true), s.Grow(1))
					ui.Button(func() string {
						if w.gitLogOpen.Get() {
							return w.t("git.hide_log")
						}
						return w.tf("git.log_count", len(logs))
					}).OnClick(func() {
						w.gitLogOpen.Update(func(v bool) bool { return !v })
					})
					ui.Button("×").Tooltip(w.t("git.dismiss")).OnClick(func() {
						w.gitLogOpen.Set(false)
						w.gitStatusDismissed.Set(true)
					})
				})
			})
		})
	}, nil)
}

func (w *window) gitDialogs() {
	// Branch & Sync Quick Drawer
	ui.Dialog(w.branchPopOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 440)...).Children(func() {
			ui.Dynamic(func() {
				st := w.branchStatusSig.Get()
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Icon(iconBranch).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent))
					ui.Text(st.Branch).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold), s.Grow(1), s.SingleLine(true))
					if st.Upstream != "" {
						ui.Text(st.Upstream).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
					}
					roostDialogClose(pal, func() { w.branchPopOpen.Set(false) })
				})

				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					ui.Button(w.t("toolbar.fetch")).OnClick(func() {
						w.branchPopOpen.Set(false)
						w.runGitAction(w.tPeek("git.notice_fetched"), func() (string, error) {
							ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
							defer cancel()
							return w.repo.FetchAll(ctx)
						})
					})
					ui.Button(fmt.Sprintf("%s (↓%d)", w.t("toolbar.pull"), st.Behind)).OnClick(func() {
						w.branchPopOpen.Set(false)
						rebase := w.settingsSnapshot().PullRebase
						w.runGitAction(w.tPeek("git.notice_pulled"), func() (string, error) {
							ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
							defer cancel()
							return w.repo.Pull(ctx, rebase)
						})
					})
					ui.PrimaryButton(fmt.Sprintf("%s (↑%d)", w.t("toolbar.push"), st.Ahead)).OnClick(func() {
						w.branchPopOpen.Set(false)
						w.runGitAction(w.tPeek("git.notice_pushed"), func() (string, error) {
							ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
							defer cancel()
							return w.repo.Push(ctx, false)
						})
					})
					ui.Button(w.t("git.force_with_lease")).OnClick(func() {
						w.branchPopOpen.Set(false)
						w.askGitConfirm(w.tPeek("git.force_push_title"), w.tPeek("git.force_push_msg"), func() {
							w.runGitAction("Force pushed", func() (string, error) {
								ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
								defer cancel()
								return w.repo.Push(ctx, true)
							})
						})
					})
				})

				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Button("+ " + w.t("git.new_branch")).OnClick(func() {
						w.branchPopOpen.Set(false)
						w.newBranchName.Set("")
						w.newBranchBase.Set(st.Branch)
						w.newBranchOpen.Set(true)
					})
					ui.Button(w.t("git.open_panel")).OnClick(func() {
						w.branchPopOpen.Set(false)
						w.switchToGitBranches()
					})
				})
			})

			ui.Text(w.t("git.recent_branches")).Style(s.FontSize(fontSmall), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(180)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
					ui.Dynamic(func() {
						for _, b := range w.gitBranchesSig.Get() {
							if b.Remote {
								continue
							}
							br := b
							ui.ButtonBase().Label(br.Name).Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(radiusSm),
								s.Hover(s.Background(pal.hover))).OnClick(func() {
								w.branchPopOpen.Set(false)
								if !br.Current {
									w.checkoutBranchSafe(br.Name, false)
								}
							}).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
									ui.Text(br.Name).Style(s.FontSize(fontBody), s.Grow(1), s.SingleLine(true))
									if br.Current {
										ui.Text(w.t("git.current_badge")).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.Accent))
									}
								})
							})
						}
					})
				})
			})
		})
	})

	// New Branch Dialog
	ui.Dialog(w.newBranchOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 400)...).Children(func() {
			roostDialogHeader(pal, iconBranch, func() string { return w.t("git.new_branch") }, func() { w.newBranchOpen.Set(false) })
			ui.TextInput(w.newBranchName).Placeholder(func() string { return w.t("git.new_branch_ph") }).Style(s.Width(s.Fill))
			ui.TextInput(w.newBranchBase).Placeholder(func() string { return w.t("git.base_ph") }).Style(s.Width(s.Fill))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Box().Style(s.Grow(1))
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.newBranchOpen.Set(false) })
				ui.PrimaryButton(w.t("git.create_checkout")).OnClick(func() {
					name := strings.TrimSpace(w.newBranchName.Peek())
					base := strings.TrimSpace(w.newBranchBase.Peek())
					w.newBranchOpen.Set(false)
					if name != "" {
						w.runGitAction(w.tf("git.notice_created", name), func() (string, error) {
							return name, w.repo.CreateBranch(name, base, true)
						})
					}
				})
			})
		})
	})

	// Rename Branch Dialog
	ui.Dialog(w.renameBranchOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 400)...).Children(func() {
			roostDialogHeader(pal, iconBranch, func() string {
				return w.t("git.rename") + " " + w.renameBranchOld.Get()
			}, func() { w.renameBranchOpen.Set(false) })
			ui.TextInput(w.renameBranchNew).Placeholder(func() string { return w.t("git.rename_ph") }).Style(s.Width(s.Fill))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Box().Style(s.Grow(1))
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.renameBranchOpen.Set(false) })
				ui.PrimaryButton(w.t("git.rename")).OnClick(func() {
					oldN := w.renameBranchOld.Peek()
					newN := strings.TrimSpace(w.renameBranchNew.Peek())
					w.renameBranchOpen.Set(false)
					if newN != "" && newN != oldN {
						w.runGitAction("Renamed "+oldN+" → "+newN, func() (string, error) {
							return "", w.repo.RenameBranch(oldN, newN)
						})
					}
				})
			})
		})
	})

	// Stash Save Dialog
	ui.Dialog(w.stashSaveOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 400)...).Children(func() {
			roostDialogHeader(pal, iconStash, func() string { return w.t("git.stash_save") }, func() { w.stashSaveOpen.Set(false) })
			ui.TextInput(w.stashMsg).Placeholder(func() string { return w.t("git.stash_msg_ph") }).Style(s.Width(s.Fill))
			ui.Checkbox(w.stashUntracked, w.t("git.stash_untracked"))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Box().Style(s.Grow(1))
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.stashSaveOpen.Set(false) })
				ui.PrimaryButton(w.t("git.stash_save")).OnClick(func() {
					msg := w.stashMsg.Peek()
					inc := w.stashUntracked.Peek()
					w.stashSaveOpen.Set(false)
					w.runGitAction("Saved stash", func() (string, error) {
						return "", w.repo.StashSave(msg, inc)
					})
				})
			})
		})
	})

	// New Tag Dialog
	ui.Dialog(w.newTagOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 400)...).Children(func() {
			roostDialogHeader(pal, iconTag, func() string { return w.t("git.new_tag") }, func() { w.newTagOpen.Set(false) })
			ui.TextInput(w.newTagName).Placeholder(func() string { return w.t("git.tag_name_ph") }).Style(s.Width(s.Fill))
			ui.TextInput(w.newTagRev).Placeholder(func() string { return w.t("git.tag_rev_ph") }).Style(s.Width(s.Fill))
			ui.TextInput(w.newTagMsg).Placeholder(func() string { return w.t("git.tag_msg_ph") }).Style(s.Width(s.Fill))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Box().Style(s.Grow(1))
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.newTagOpen.Set(false) })
				ui.PrimaryButton(w.t("git.create_tag")).OnClick(func() {
					name := strings.TrimSpace(w.newTagName.Peek())
					rev := strings.TrimSpace(w.newTagRev.Peek())
					msg := strings.TrimSpace(w.newTagMsg.Peek())
					w.newTagOpen.Set(false)
					if name != "" {
						w.runGitAction(w.tf("git.notice_created_tag", name), func() (string, error) {
							return name, w.repo.CreateTag(name, rev, msg)
						})
					}
				})
			})
		})
	})

	// Reset Dialog
	ui.Dialog(w.resetDialogOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 420)...).Children(func() {
			roostDialogHeader(pal, iconHistory, func() string {
				return w.tf("git.reset_title", shortHash(w.resetTargetRev.Get()))
			}, func() { w.resetDialogOpen.Set(false) })
			ui.Segmented(w.resetMode, w.t("git.reset_soft"), w.t("git.reset_mixed"), w.t("git.reset_hard"))
			ui.Show(func() bool { return w.resetMode.Get() == 2 }, func() {
				ui.Text(w.t("git.reset_hard_warn")).
					Style(s.FontSize(fontSmall), s.TextColor(paletteFor(ui.Current().Theme()).delText))
			}, nil)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Box().Style(s.Grow(1))
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.resetDialogOpen.Set(false) })
				ui.PrimaryButton(w.t("git.reset_short")).OnClick(func() {
					mode := []string{"soft", "mixed", "hard"}[w.resetMode.Peek()]
					rev := w.resetTargetRev.Peek()
					w.resetDialogOpen.Set(false)
					w.runGitAction(w.tf("git.notice_reset", mode), func() (string, error) {
						return w.repo.Reset(rev, mode)
					})
				})
			})
		})
	})

	ui.Dynamic(func() {
		// Unified Git Confirmation Dialog
		ui.AlertDialog(w.gitConfirmOpen, w.gitConfirmTitle, w.gitConfirmMsg,
			ui.AlertButton{Label: w.t("commit.cancel"), OnClick: func() { w.gitConfirmAction = nil }},
			ui.AlertButton{Label: w.t("git.confirm"), Destructive: true, OnClick: func() {
				if fn := w.gitConfirmAction; fn != nil {
					w.gitConfirmAction = nil
					fn()
				}
			}},
		)

		// Discard File Confirmation
		ui.AlertDialog(w.discardFileOpen, w.t("git.discard_file_title"), w.t("git.discard_file_msg"),
			ui.AlertButton{Label: w.t("commit.cancel"), OnClick: func() { w.discardFileTarget.Set(nil) }},
			ui.AlertButton{Label: w.t("diff.discard"), Destructive: true, OnClick: func() {
				if f := w.discardFileTarget.Peek(); f != nil {
					w.discardFileTarget.Set(nil)
					untracked := f.Status == diff.Untracked
					w.runGitAction(w.tf("git.notice_discarded", f.Path), func() (string, error) {
						return "", w.repo.DiscardFile(f.Path, untracked)
					})
				}
			}},
		)
	})
}
