package main

import (
	"context"
	"fmt"
	"path/filepath"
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
		worktrees, _ := repo.Worktrees()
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
			if w.worktreesSig != nil {
				w.worktreesSig.Set(worktrees)
			}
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

type branchCheckoutKind uint8

const (
	checkoutNone branchCheckoutKind = iota
	checkoutLocal
	checkoutTrackCreate
	checkoutTrackSwitch
)

type branchCheckoutPlan struct {
	kind      branchCheckoutKind
	localName string
}

// resolveBranchCheckout mirrors internal/git/workflow.go's CheckoutBranch so
// menus, banners, and notices describe the exact operation that will run.
func resolveBranchCheckout(br git.BranchInfo, allBranches []git.BranchInfo) branchCheckoutPlan {
	if !br.Remote {
		if br.Current {
			return branchCheckoutPlan{kind: checkoutNone}
		}
		return branchCheckoutPlan{kind: checkoutLocal, localName: br.Name}
	}

	localByName := make(map[string]git.BranchInfo, len(allBranches))
	for _, b := range allBranches {
		if !b.Remote {
			localByName[b.Name] = b
		}
	}

	remoteName, shortBranch, ok := strings.Cut(br.Name, "/")
	local := br.Name
	if ok && shortBranch != "" {
		local = shortBranch
	}
	existing, exists := localByName[local]
	if !exists {
		return branchCheckoutPlan{kind: checkoutTrackCreate, localName: local}
	}
	if existing.Upstream == br.Name {
		if existing.Current {
			return branchCheckoutPlan{kind: checkoutNone, localName: local}
		}
		return branchCheckoutPlan{kind: checkoutTrackSwitch, localName: local}
	}
	if ok && remoteName != "" {
		alt := remoteName + "-" + local
		if altBr, altExists := localByName[alt]; altExists {
			if altBr.Current {
				return branchCheckoutPlan{kind: checkoutNone, localName: alt}
			}
			return branchCheckoutPlan{kind: checkoutTrackSwitch, localName: alt}
		}
		return branchCheckoutPlan{kind: checkoutTrackCreate, localName: alt}
	}
	if existing.Current {
		return branchCheckoutPlan{kind: checkoutNone, localName: local}
	}
	return branchCheckoutPlan{kind: checkoutTrackSwitch, localName: local}
}

func (w *window) checkoutActionLabel(plan branchCheckoutPlan, peek bool) string {
	t := w.t
	tf := w.tf
	if peek {
		t = w.tPeek
		tf = w.tfPeek
	}
	switch plan.kind {
	case checkoutLocal:
		return t("git.checkout")
	case checkoutTrackCreate:
		return tf("git.checkout_as_local", plan.localName)
	case checkoutTrackSwitch:
		return tf("git.switch_to_local", plan.localName)
	default:
		return ""
	}
}

func (w *window) checkoutCompactLabel(plan branchCheckoutPlan) string {
	switch plan.kind {
	case checkoutLocal:
		return w.t("git.checkout")
	case checkoutTrackCreate:
		return w.t("git.checkout_local_short")
	case checkoutTrackSwitch:
		return w.t("git.switch_local_short")
	default:
		return ""
	}
}

func (w *window) checkoutBranchSafe(name string, remote bool) {
	if w.repo == nil {
		return
	}
	plan := resolveBranchCheckout(git.BranchInfo{Name: name, Remote: remote}, w.gitBranchesSig.Peek())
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
				switch {
				case plan.kind == checkoutTrackCreate && plan.localName != "":
					w.gitNotice.Set(w.tfPeek("git.notice_checked_out_local", plan.localName))
				case plan.localName != "":
					w.gitNotice.Set(w.tfPeek("git.notice_checked_out", plan.localName))
				default:
					w.gitNotice.Set(w.tfPeek("git.notice_checked_out", name))
				}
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
	name         string
	key          string
	isRemoteHost bool
	hasCurrent   bool
	dirs         []*branchTreeNode
	branches     []branchLeaf
	count        int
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
				child = &branchTreeNode{
					name:         seg,
					key:          curKey,
					isRemoteHost: scope == "remote" && i == 0,
				}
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
		for !isRoot && !n.isRemoteHost && len(n.branches) == 0 && len(n.dirs) == 1 {
			only := n.dirs[0]
			n.name = n.name + "/" + only.name
			n.key = only.key
			n.dirs = only.dirs
			n.branches = only.branches
		}
		total := len(n.branches)
		for _, b := range n.branches {
			if b.info.Current {
				n.hasCurrent = true
				break
			}
		}
		if len(n.branches) > 1 {
			sort.SliceStable(n.branches, func(i, j int) bool {
				return n.branches[i].info.Current && !n.branches[j].info.Current
			})
		}
		for _, d := range n.dirs {
			total += finalize(d, false)
			if d.hasCurrent {
				n.hasCurrent = true
			}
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
			if n.dirs[i].hasCurrent != n.dirs[j].hasCurrent {
				return n.dirs[i].hasCurrent
			}
			return strings.ToLower(n.dirs[i].name) < strings.ToLower(n.dirs[j].name)
		})
		n.count = total
		return total
	}
	finalize(root, true)
	return root
}

func formatRefMeta(hash, subject string) string {
	switch {
	case hash != "" && subject != "":
		return hash + " · " + subject
	case hash != "":
		return hash
	default:
		return subject
	}
}

func formatBranchTooltip(br git.BranchInfo) string {
	var b strings.Builder
	b.WriteString(br.Name)
	if br.Upstream != "" {
		b.WriteString(" → ")
		b.WriteString(br.Upstream)
	}
	if br.Ahead > 0 || br.Behind > 0 {
		var parts []string
		if br.Ahead > 0 {
			parts = append(parts, fmt.Sprintf("↑%d", br.Ahead))
		}
		if br.Behind > 0 {
			parts = append(parts, fmt.Sprintf("↓%d", br.Behind))
		}
		b.WriteString(" (")
		b.WriteString(strings.Join(parts, " "))
		b.WriteString(")")
	}
	if meta := formatRefMeta(br.Hash, br.Subject); meta != "" {
		b.WriteByte('\n')
		b.WriteString(meta)
	}
	return b.String()
}

func formatTagTooltip(tg git.TagInfo) string {
	if meta := formatRefMeta(tg.Hash, tg.Subject); meta != "" {
		return tg.Name + "\n" + meta
	}
	return tg.Name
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

	// Pinned Commit-Log Scope Segmented Strip (All / HEAD)
	ui.Dynamic(func() {
		filterRef := w.gitLogFilterRef.Get()
		inReflog := w.gitShowReflog.Get()
		curBranch := w.branchSig.Get()
		allLabel := w.t("git.all_commits")
		headTip := w.t("git.head_branch")
		if curBranch != "" && curBranch != "HEAD" {
			headTip = "HEAD (" + curBranch + ")"
		}
		renderScopeSeg := func(label, tip string, ic *ui.SVG, activeCol s.Color, active bool, targetRef string) {
			bg := s.Transparent
			txtCol := s.Palette.TextMuted
			icCol := s.Palette.TextMuted
			wt := s.Medium
			attrs := []s.Attr{
				s.Grow(1),
				s.MinWidth(0),
				s.Height(24),
				s.Padding(0, 6),
				s.Radius(radiusSm),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(5),
			}
			if active {
				bg = pal.surfaceElevated
				txtCol = pal.inkPrimary
				icCol = activeCol
				wt = s.Semibold
				attrs = append(attrs, s.Background(bg), s.Shadow(shadowThumb(pal)))
			} else {
				attrs = append(attrs, s.Background(bg), s.Hover(s.Background(pal.hover)))
			}
			ui.ButtonBase().Label(label).Tooltip(tip).Style(attrs...).OnClick(func() {
				w.gitSelectedBranch.Set("")
				w.setGitLogFilter(targetRef)
			}).Children(func() {
				ui.Icon(ic).Style(s.Width(11), s.Height(11), s.TextColor(icCol), s.NoShrink(true))
				ui.Text(label).Style(s.FontSize(fontSmall), s.FontWeight(wt), s.TextColor(txtCol), s.SingleLine(true))
			})
		}

		ui.Row().Style(
			s.Margin(0, 10, 6),
			s.Padding(3),
			s.Radius(radiusMd),
			s.Background(pal.pill),
			s.Gap(2),
			s.NoShrink(true),
		).Children(func() {
			renderScopeSeg(allLabel, allLabel, iconLayers, s.Palette.Accent, filterRef == "" && !inReflog, "")
			renderScopeSeg("HEAD", headTip, iconCommit, pal.addText, filterRef == "HEAD" && !inReflog, "HEAD")
		})
	})

	type refSectionTheme struct {
		icon      *ui.SVG
		accent    s.Color
		bar       s.Color
		tintBg    s.Color
		pillBg    s.Color
		railColor s.Color
		selBg     s.Color
	}

	localTheme := refSectionTheme{
		icon:      iconLaptop,
		accent:    pal.addText,
		bar:       pal.addBar,
		tintBg:    pal.addBar.Alpha(0.09),
		pillBg:    pal.addBar.Alpha(0.14),
		railColor: pal.addBar.Alpha(0.30),
		selBg:     pal.addBg,
	}
	remoteTheme := refSectionTheme{
		icon:      iconCloud,
		accent:    pal.violet,
		bar:       pal.violet,
		tintBg:    pal.violet.Alpha(0.09),
		pillBg:    pal.violet.Alpha(0.14),
		railColor: pal.violet.Alpha(0.34),
		selBg:     pal.violet.Alpha(0.14),
	}
	tagTheme := refSectionTheme{
		icon:      iconTag,
		accent:    pal.ref,
		bar:       pal.ref,
		tintBg:    pal.ref.Alpha(0.09),
		pillBg:    pal.ref.Alpha(0.14),
		railColor: pal.ref.Alpha(0.30),
		selBg:     pal.ref.Alpha(0.14),
	}
	stashTheme := refSectionTheme{
		icon:      iconStash,
		accent:    pal.ref,
		bar:       pal.ref,
		tintBg:    pal.ref.Alpha(0.09),
		pillBg:    pal.ref.Alpha(0.14),
		railColor: pal.ref.Alpha(0.30),
		selBg:     pal.ref.Alpha(0.14),
	}

	// Unified IDEA Refs Tree (Local + Remote + Tags + Stashes)
	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.ScrollView().TrackScroll(w.gitRefsScroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(2, 10, 18, 8), s.Gap(2)).Children(func() {
				ui.Dynamic(func() {
					_ = w.gitRefDirsTick.Get()
					filterRef := w.gitLogFilterRef.Get()
					branches := w.gitBranchesSig.Get()
					tags := w.gitTagsSig.Get()
					stashes := w.gitStashesSig.Get()
					q := strings.ToLower(strings.TrimSpace(w.gitBranchFilter.Get()))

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

					var filteredTags []git.TagInfo
					for _, tg := range tags {
						if q != "" && !strings.Contains(strings.ToLower(tg.Name), q) {
							continue
						}
						filteredTags = append(filteredTags, tg)
					}

					var filteredStashes []git.StashEntry
					for _, st := range stashes {
						if q != "" && !strings.Contains(strings.ToLower(st.Ref+" "+st.Message), q) {
							continue
						}
						filteredStashes = append(filteredStashes, st)
					}

					if q != "" && len(local) == 0 && len(remote) == 0 && len(filteredTags) == 0 && len(filteredStashes) == 0 {
						ui.Column().Style(s.Width(s.Fill), s.Padding(20, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(w.t("sidebar.no_matches")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
							ui.Button(w.t("sidebar.clear_filters")).OnClick(func() {
								w.gitBranchFilter.Set("")
							})
						})
						return
					}

					renderSectionHeader := func(title string, count int, theme refSectionTheme, openSig *ui.Signal[bool], showDivider bool, onAdd func(), addTip string) {
						if showDivider {
							ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(8, 2, 6), s.Background(pal.lineSubtle))
						}
						ui.Row().Style(
							s.Width(s.Fill),
							s.Padding(3, 4),
							s.Radius(radiusSm),
							s.Align(s.Center),
							s.Gap(4),
							s.Background(theme.tintBg),
						).Children(func() {
							ui.ButtonBase().Label(title).Style(
								s.Grow(1), s.MinWidth(0), s.Padding(2, 4), s.Radius(radiusXs), s.Hover(s.Background(pal.hover)),
							).OnClick(func() {
								openSig.Update(func(v bool) bool { return !v })
							}).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start), s.Align(s.Center), s.Gap(5)).Children(func() {
									ui.Icon(func() *ui.SVG {
										if openSig.Get() {
											return iconChevronDown
										}
										return iconChevronRight
									}).Style(s.Width(10), s.Height(10), s.TextColor(theme.accent.Alpha(0.8)), s.NoShrink(true))
									ui.Icon(theme.icon).Style(s.Width(12), s.Height(12), s.TextColor(theme.accent), s.NoShrink(true))
									ui.Text(title).Style(s.FontSize(fontSmall), s.FontWeight(s.Bold), s.TextColor(theme.accent), s.SingleLine(true))
									ui.Box().Style(s.Grow(1))
									ui.Text(fmt.Sprintf("%d", count)).Style(
										s.Font(w.codeFont()), s.FontSize(fontMicro), s.FontWeight(s.Semibold),
										s.TextColor(theme.accent), s.Padding(1, 6), s.Radius(radiusPill),
										s.Background(theme.pillBg), s.NoShrink(true),
									)
								})
							})
							if onAdd != nil {
								ui.ButtonBase().Label(addTip).Tooltip(addTip).
									Style(s.Width(20), s.Height(20), s.Radius(radiusSm), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Hover(s.Background(pal.hover))).
									OnClick(onAdd).
									Children(func() {
										ui.Icon(iconPlus).Style(s.Width(11), s.Height(11), s.TextColor(theme.accent))
									})
							}
						})
					}

					renderSectionBody := func(theme refSectionTheme, children func()) {
						ui.Column().Style(
							s.Width(s.Fill),
							s.Margin(3, 0, 2, 7),
							s.Padding(1, 0, 1, 6),
							s.BorderWidth(0, 0, 0, 2),
							s.BorderColor(theme.railColor),
							s.Gap(1),
						).Children(children)
					}

					selectableRowAttrs := func(indent float32, active bool, bg s.Color) []s.Attr {
						attrs := []s.Attr{
							s.Width(s.Fill),
							s.Padding(4, 4, 4, 3+indent),
							s.Radius(radiusSm),
							s.Align(s.Center),
							s.Gap(4),
							s.Background(bg),
						}
						if !active {
							attrs = append(attrs, s.Hover(s.Background(pal.hover)))
						}
						return attrs
					}

					renderSelectionBar := func(active bool, barCol s.Color) {
						col := s.Transparent
						if active {
							col = barCol
						}
						ui.Box().Style(s.Width(3), s.Height(14), s.Radius(radiusPill), s.NoShrink(true), s.Background(col))
					}

					renderMoreBtn := func(tip string, active bool, buildMenu func(*ui.Menu)) {
						op := float32(0)
						if active {
							op = 0.7
						}
						ui.ButtonBase().Label(tip).Tooltip(tip).
							Style(
								s.Width(20), s.Height(20), s.Radius(radiusSm),
								s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
								s.Opacity(op),
								s.GroupHover(s.Opacity(1)),
								s.GroupFocusWithin(s.Opacity(1)),
								s.Hover(s.Background(pal.hover)),
							).
							Children(func() {
								ui.Icon(iconMore).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
							}).
							Menu(buildMenu)
					}

					renderBranchLeaf := func(leaf branchLeaf, depth int, theme refSectionTheme) {
						br := leaf.info
						isFiltered := filterRef == br.Name
						indent := float32(depth) * 10
						bg := s.Transparent
						if isFiltered {
							bg = theme.selBg
						} else if br.Current {
							bg = pal.addBar.Alpha(0.05)
						}
						checkoutPlan := resolveBranchCheckout(br, branches)
						buildMenu := func(m *ui.Menu) {
							if checkoutPlan.kind != checkoutNone {
								m.Item(w.checkoutActionLabel(checkoutPlan, true)).OnClick(func() {
									w.checkoutBranchSafe(br.Name, br.Remote)
								})
							}
							if !br.Current {
								m.Item(w.tPeek("git.compare_diff")).OnClick(func() {
									w.setSource(source{kind: sourceBranch, ref: br.Name})
								})
							}
							m.Item(w.tPeek("git.new_branch_from")).OnClick(func() {
								w.newBranchName.Set("")
								w.newBranchBase.Set(br.Name)
								w.newBranchOpen.Set(true)
							})
							m.Separator()
							m.Item(w.tPeek("git.copy_name")).OnClick(func() {
								if c := ui.Current(); c != nil {
									c.WriteClipboard(br.Name)
									c.Toast(w.tf("git.notice_copied", br.Name))
								}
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
									m.Item(w.tPeek("git.delete") + "…").Danger().OnClick(func() {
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
									m.Item(w.tPeek("git.force_delete") + "…").Danger().OnClick(func() {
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
								m.Item(w.tPeek("git.delete_remote") + "…").Danger().OnClick(func() {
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
						}

						ui.Row().Group().ContextMenu(buildMenu).Style(selectableRowAttrs(indent, isFiltered, bg)...).Children(func() {
							renderSelectionBar(isFiltered, theme.bar)
							ui.ButtonBase().Label(br.Name).Tooltip(formatBranchTooltip(br)).Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
								w.setGitLogFilter(br.Name)
							}).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
									ui.Box().Style(s.Width(14), s.Height(14), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
										if br.Current {
											ui.Box().Style(s.Width(7), s.Height(7), s.Radius(radiusPill), s.Background(pal.addBar))
										} else {
											icCol := theme.accent.Alpha(0.75)
											if isFiltered {
												icCol = theme.accent
											}
											ui.Icon(iconBranch).Style(s.Width(12), s.Height(12), s.TextColor(icCol))
										}
									})
									wt := s.Regular
									txtCol := s.Palette.Text
									if br.Current || isFiltered {
										wt = s.Semibold
									}
									if isFiltered {
										txtCol = theme.accent
									} else if br.Current {
										txtCol = pal.inkPrimary
									}
									ui.Text(leaf.display).Style(
										s.FontSize(fontBody), s.SingleLine(true), s.Grow(1), s.MinWidth(0),
										s.FontWeight(wt), s.TextColor(txtCol),
									)
									if br.Current {
										ui.Text(w.t("git.current_badge")).Style(
											s.FontSize(fontMicro), s.FontWeight(s.Semibold), s.TextColor(pal.addText),
											s.Background(pal.addBg), s.BorderWidth(1), s.BorderColor(pal.addBar.Alpha(0.3)),
											s.Padding(0, 5), s.Radius(radiusPill), s.NoShrink(true),
										)
									}
									if br.Ahead > 0 {
										ui.Text(fmt.Sprintf("↑%d", br.Ahead)).Style(
											s.Font(w.codeFont()), s.FontSize(fontMicro), s.FontWeight(s.Semibold),
											s.TextColor(pal.addText), s.Background(pal.addBg),
											s.Padding(0, 4), s.Radius(radiusPill), s.NoShrink(true),
										)
									}
									if br.Behind > 0 {
										ui.Text(fmt.Sprintf("↓%d", br.Behind)).Style(
											s.Font(w.codeFont()), s.FontSize(fontMicro), s.FontWeight(s.Semibold),
											s.TextColor(pal.ref), s.Background(pal.ref.Alpha(0.14)),
											s.Padding(0, 4), s.Radius(radiusPill), s.NoShrink(true),
										)
									}
								})
							})
							renderMoreBtn(w.t("git.branch_actions"), isFiltered, buildMenu)
						})
					}

					var renderBranchNode func(node *branchTreeNode, depth int, theme refSectionTheme)
					renderBranchNode = func(node *branchTreeNode, depth int, theme refSectionTheme) {
						for _, leaf := range node.branches {
							renderBranchLeaf(leaf, depth, theme)
						}
						for _, dir := range node.dirs {
							d := dir
							expanded := q != "" || !w.gitClosedRefDirs[d.key]
							indent := float32(depth) * 10
							if d.isRemoteHost {
								ui.ButtonBase().Label(d.name).Style(
									s.Width(s.Fill),
									s.Margin(2, 0, 1, 0),
									s.Padding(4, 6, 4, 4+indent),
									s.Radius(radiusSm),
									s.Background(pal.violet.Alpha(0.06)),
									s.Hover(s.Background(pal.violet.Alpha(0.12))),
								).OnClick(func() {
									w.gitClosedRefDirs[d.key] = !w.gitClosedRefDirs[d.key]
									w.gitRefDirsTick.Update(func(n int) int { return n + 1 })
								}).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start), s.Align(s.Center), s.Gap(5)).Children(func() {
										chev := iconChevronRight
										if expanded {
											chev = iconChevronDown
										}
										ui.Icon(chev).Style(s.Width(10), s.Height(10), s.TextColor(pal.violet.Alpha(0.75)), s.NoShrink(true))
										ui.Icon(iconGlobe).Style(s.Width(12), s.Height(12), s.TextColor(pal.violet), s.NoShrink(true))
										ui.Text(d.name).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.TextColor(pal.inkPrimary), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
										ui.Text(fmt.Sprintf("%d", d.count)).Style(
											s.Font(w.codeFont()), s.FontSize(fontMicro), s.FontWeight(s.Semibold),
											s.TextColor(pal.violet), s.Padding(0, 5), s.Radius(radiusPill),
											s.Background(pal.violet.Alpha(0.12)), s.NoShrink(true),
										)
									})
								})
							} else {
								ui.ButtonBase().Label(d.name).Style(
									s.Width(s.Fill),
									s.Padding(3, 6, 3, 4+indent),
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
										ui.Icon(fld).Style(s.Width(12), s.Height(12), s.TextColor(theme.accent.Alpha(0.6)), s.NoShrink(true))
										ui.Text(d.name).Style(s.FontSize(fontBody), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
										ui.Text(fmt.Sprintf("%d", d.count)).Style(
											s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted),
											s.Padding(0, 4), s.Radius(radiusPill), s.Background(pal.pill), s.NoShrink(true),
										)
									})
								})
							}
							if expanded {
								renderBranchNode(d, depth+1, theme)
							}
						}
					}

					hasPrevSection := false

					// LOCAL
					if q == "" || len(local) > 0 {
						renderSectionHeader(w.t("git.section_local"), len(local), localTheme, w.gitLocalOpen, hasPrevSection, func() {
							w.newBranchName.Set("")
							w.newBranchBase.Set(w.branchSig.Peek())
							w.newBranchOpen.Set(true)
						}, w.t("git.new_branch"))
						hasPrevSection = true
						if w.gitLocalOpen.Get() && len(local) > 0 {
							renderSectionBody(localTheme, func() {
								renderBranchNode(buildBranchTree(local, "local"), 0, localTheme)
							})
						}
					}

					// REMOTE
					if len(remote) > 0 {
						renderSectionHeader(w.t("git.section_remote"), len(remote), remoteTheme, w.gitRemoteOpen, hasPrevSection, nil, "")
						hasPrevSection = true
						if w.gitRemoteOpen.Get() {
							renderSectionBody(remoteTheme, func() {
								renderBranchNode(buildBranchTree(remote, "remote"), 0, remoteTheme)
							})
						}
					}

					// TAGS
					if q == "" || len(filteredTags) > 0 {
						renderSectionHeader(w.t("git.section_tags"), len(filteredTags), tagTheme, w.gitTagsOpen, hasPrevSection, func() {
							w.newTagName.Set("")
							w.newTagRev.Set("HEAD")
							w.newTagMsg.Set("")
							w.newTagOpen.Set(true)
						}, w.t("git.new_tag"))
						hasPrevSection = true
						if w.gitTagsOpen.Get() {
							renderSectionBody(tagTheme, func() {
								if len(filteredTags) == 0 {
									ui.Text(w.t("git.no_tags")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Padding(2, 6))
								} else {
									for _, tg := range filteredTags {
										tItem := tg
										isTagFiltered := filterRef == tItem.Name
										bg := s.Transparent
										if isTagFiltered {
											bg = tagTheme.selBg
										}
										buildTagMenu := func(m *ui.Menu) {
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
											m.Item(w.tPeek("git.delete_local_tag") + "…").Danger().OnClick(func() {
												w.askGitConfirm(
													w.tPeek("git.delete_local_tag"),
													w.tf("git.confirm_delete_tag", tItem.Name),
													func() {
														w.runGitAction(w.tf("git.notice_deleted_tag", tItem.Name), func() (string, error) {
															return "", w.repo.DeleteTag(tItem.Name)
														})
													},
												)
											})
										}
										ui.Row().Group().ContextMenu(buildTagMenu).Style(selectableRowAttrs(0, isTagFiltered, bg)...).Children(func() {
											renderSelectionBar(isTagFiltered, tagTheme.bar)
											ui.ButtonBase().Label(tItem.Name).Tooltip(formatTagTooltip(tItem)).Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
												w.setGitLogFilter(tItem.Name)
												w.setSource(source{kind: sourceCommit, ref: tItem.Name})
											}).Children(func() {
												ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center)).Children(func() {
													ui.Icon(iconTag).Style(s.Width(12), s.Height(12), s.TextColor(tagTheme.accent), s.NoShrink(true))
													txtCol := s.Palette.Text
													wt := s.Medium
													if isTagFiltered {
														txtCol = tagTheme.accent
														wt = s.Semibold
													}
													ui.Text(tItem.Name).Style(s.FontSize(fontBody), s.FontWeight(wt), s.TextColor(txtCol), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
												})
											})
											renderMoreBtn(w.t("git.tag_actions"), isTagFiltered, buildTagMenu)
										})
									}
								}
							})
						}
					}

					// STASHES
					if q == "" || len(filteredStashes) > 0 {
						renderSectionHeader(w.t("git.section_stashes"), len(filteredStashes), stashTheme, w.gitStashesOpen, hasPrevSection, func() {
							w.stashMsg.Set("")
							w.stashSaveOpen.Set(true)
						}, w.t("git.stash_save"))
						if w.gitStashesOpen.Get() {
							renderSectionBody(stashTheme, func() {
								if len(filteredStashes) == 0 {
									ui.Text(w.t("git.no_stashes")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Padding(2, 6))
								} else {
									src := w.sourceSig.Get()
									for _, st := range filteredStashes {
										entry := st
										isStashSel := src.kind == sourceStash && src.ref == entry.Ref
										bg := s.Transparent
										if isStashSel {
											bg = stashTheme.selBg
										}
										buildStashMenu := func(m *ui.Menu) {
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
											m.Item(w.tPeek("git.drop") + "…").Danger().OnClick(func() {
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
										}
										ui.Row().Group().ContextMenu(buildStashMenu).Style(selectableRowAttrs(0, isStashSel, bg)...).Children(func() {
											renderSelectionBar(isStashSel, stashTheme.bar)
											ui.ButtonBase().Label(entry.Message).Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
												w.setSource(source{kind: sourceStash, ref: entry.Ref})
											}).Children(func() {
												ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
													ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center)).Children(func() {
														ui.Icon(iconStash).Style(s.Width(12), s.Height(12), s.TextColor(stashTheme.accent), s.NoShrink(true))
														ui.Text(entry.Ref).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(stashTheme.accent), s.NoShrink(true))
														if entry.Branch != "" {
															ui.Text(entry.Branch).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
														}
													})
													ui.Text(entry.Message).Style(s.FontSize(fontSmall), s.SingleLine(true))
												})
											})
											renderMoreBtn(w.t("git.stashes"), isStashSel, buildStashMenu)
										})
									}
								}
							})
						}
					}

					// Worktrees section
					if w.worktreesSig != nil {
						wts := w.worktreesSig.Get()
						var filteredWTs []git.WorktreeInfo
						for _, wt := range wts {
							if q == "" || strings.Contains(strings.ToLower(wt.Path), q) || strings.Contains(strings.ToLower(wt.Branch), q) {
								filteredWTs = append(filteredWTs, wt)
							}
						}
						if len(filteredWTs) > 0 || q == "" {
							wtTheme := refSectionTheme{
								bar:    pal.blue,
								accent: pal.blue,
								tintBg: pal.blue.Alpha(0.10),
							}
							worktreesLabel := w.t("git.worktrees")
							ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Padding(6, 4, 3), s.Gap(6), s.Align(s.Center)).Children(func() {
									ui.ButtonBase().Label(worktreesLabel).Style(s.Grow(1), s.MinWidth(0), s.Padding(2, 4), s.Radius(radiusSm), s.Hover(s.Background(pal.hover))).OnClick(func() {
										w.gitWorktreesOpen.Update(func(v bool) bool { return !v })
									}).Children(func() {
										ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
											ui.Icon(func() *ui.SVG {
												if !w.gitWorktreesOpen.Get() {
													return iconChevronRight
												}
												return iconChevronDown
											}).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
											ui.Text(worktreesLabel).Style(s.FontSize(fontMicro), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
											ui.Textf("%d", len(filteredWTs)).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
										})
									})
									roostCircleIconButton(pal, iconPlus, w.t("git.add_worktree")).OnClick(w.openAddWorktreeDialog)
								})
								ui.Show(w.gitWorktreesOpen, func() {
									for _, wt := range filteredWTs {
										wtItem := wt
										label := wtItem.Branch
										if label == "" {
											label = wtItem.Head
										}
										if label == "" {
											label = filepath.Base(wtItem.Path)
										}
										buildWTMenu := func(m *ui.Menu) {
											if !wtItem.Current {
												m.Item(w.tPeek("git.open_worktree")).OnClick(func() {
													openRecent(wtItem.Path)
												})
											}
											m.Item(w.tPeek("diff.copy_path")).OnClick(func() {
												if c := ui.Current(); c != nil {
													c.WriteClipboard(wtItem.Path)
													c.Toast(w.tf("git.notice_copied", wtItem.Path))
												}
											})
											if !wtItem.Current {
												m.Separator()
												m.Item(w.tPeek("git.remove_worktree") + "…").Danger().OnClick(func() {
													w.askGitConfirm(
														w.tPeek("git.remove_worktree"),
														w.tf("git.confirm_remove_worktree", wtItem.Path),
														func() {
															w.runGitAction(w.tf("git.notice_worktree_removed", filepath.Base(wtItem.Path)), func() (string, error) {
																return w.repo.RemoveWorktree(wtItem.Path, false)
															})
														},
													)
												})
											}
										}
										bg := s.Transparent
										if wtItem.Current {
											bg = wtTheme.tintBg
										}
										ui.Row().Group().ContextMenu(buildWTMenu).Style(selectableRowAttrs(0, wtItem.Current, bg)...).Children(func() {
											renderSelectionBar(wtItem.Current, wtTheme.bar)
											ui.ButtonBase().Label(wtItem.Path).Tooltip(wtItem.Path).Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
												if !wtItem.Current {
													openRecent(wtItem.Path)
												}
											}).Children(func() {
												ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
													ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center)).Children(func() {
														ui.Icon(iconFolder).Style(s.Width(12), s.Height(12), s.TextColor(wtTheme.accent), s.NoShrink(true))
														ui.Text(label).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
														if wtItem.Current {
															ui.Text("●").Style(s.FontSize(fontMicro), s.TextColor(wtTheme.accent))
														}
													})
													ui.Text(abbreviateHome(wtItem.Path)).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
												})
											})
											renderMoreBtn(worktreesLabel, wtItem.Current, buildWTMenu)
										})
									}
								}, nil)
							})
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
				meta += " · " + found.Branch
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
	branches := w.gitBranchesSig.Get()
	matched := git.BranchInfo{Name: ref}
	for _, b := range branches {
		if b.Name == ref {
			matched = b
			break
		}
	}
	cur := w.branchSig.Get()
	if cur == "" {
		cur = "HEAD"
	}
	bannerIc := iconBranch
	bannerCol := pal.addText
	if matched.Remote {
		bannerIc = iconCloud
		bannerCol = pal.violet
	}
	checkoutPlan := resolveBranchCheckout(matched, branches)
	ui.Row().Style(s.Padding(12, 16), s.Radius(radiusLg), s.Gap(10), s.Align(s.Center),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Icon(bannerIc).Style(s.Width(18), s.Height(18), s.TextColor(bannerCol), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(w.tf("git.comparing_branch", cur, ref)).Style(s.FontSize(fontSubhead), s.FontWeight(s.Bold), s.SingleLine(true))
			ui.Text(ref).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		if checkoutPlan.kind != checkoutNone {
			ui.PrimaryButton(w.checkoutActionLabel(checkoutPlan, false)).OnClick(func() {
				w.checkoutBranchSafe(matched.Name, matched.Remote)
			})
		}
		if ref != cur {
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
				ui.Text(w.tf("git.state_in_progress", strings.ToUpper(st.State))).Style(s.FontSize(fontBody), s.FontWeight(s.Bold), s.TextColor(pal.delText))
				ui.Text(w.t("git.conflict_hint")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
				ui.PrimaryButton(w.t("git.continue")).OnClick(func() {
					w.runGitAction(w.tfPeek("git.notice_continued", st.State), func() (string, error) {
						return w.repo.ContinueOperation()
					})
				})
				ui.Button(w.t("git.abort")).OnClick(func() {
					w.runGitAction(w.tfPeek("git.notice_aborted", st.State), func() (string, error) {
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
							w.runGitAction(w.tPeek("git.notice_force_pushed"), func() (string, error) {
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
						w.runGitAction(w.tfPeek("git.notice_renamed", oldN, newN), func() (string, error) {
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
					w.runGitAction(w.tPeek("git.notice_stashed"), func() (string, error) {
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
