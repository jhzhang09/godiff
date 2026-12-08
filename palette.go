package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/godiff/internal/github"
	"github.com/egoist/godiff/internal/gitlab"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
)

func (w *window) palette() {
	items := ui.NewMemoFunc(func() []command.Item {
		st := w.settingsSig.Get()
		src := w.sourceSig.Get()
		files := w.filesSig.Get()
		cur := w.currentFile.Get()
		selected := ""
		if cur >= 0 && cur < len(files) {
			selected = files[cur].Path
		}
		layout := w.t("palette.switch_unified")
		if st.DiffStyle == "unified" {
			layout = w.t("palette.switch_split")
		}
		wrap := w.t("palette.enable_wrap")
		if st.WordWrap {
			wrap = w.t("palette.disable_wrap")
		}
		whitespace := w.t("palette.show_ws")
		if st.ShowWhitespace {
			whitespace = w.t("palette.hide_ws")
		}
		expandUnchanged := w.t("diff.expand_unchanged")
		if st.ExpandUnchanged {
			expandUnchanged = w.t("diff.collapse_unchanged")
		}
		splitLabel := w.t("settings.split_staged")
		if st.SplitStagedUnstaged {
			splitLabel = w.t("palette.combine_staged")
		}
		return []command.Item{
			{ID: "filter", Title: w.t("menu.filter_files"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyP}},
			{ID: "find", Title: w.t("menu.find_in_diffs"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyF}},
			{ID: "global-search", Title: w.t("menu.global_search"), Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyF}},
			{ID: "switch-repo", Title: w.t("palette.switch_repo")},
			{ID: "save", Title: w.t("menu.save_file"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyS}, Disabled: !w.hasDirtyFiles()},
			{ID: "def", Title: w.t("palette.go_def"), Detail: selected, Shortcut: command.Shortcut{Key: ui.KeyF12}},
			{ID: "open-commit", Title: w.t("palette.open_commit")},
			{ID: "open-branch", Title: w.t("palette.open_branch")},
			{ID: "open-range", Title: w.t("palette.open_range")},
			{ID: "open-pull", Title: w.t("palette.open_pull")},
			{ID: "open-mr", Title: w.t("palette.open_mr")},
			{ID: "open-plan", Title: w.t("palette.open_plan")},
			{ID: "open-folder", Title: w.t("menu.open_folder"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyO}},
			{ID: "tab-files", Title: w.t("menu.files"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.Key1}},
			{ID: "tab-git", Title: w.t("menu.git_workflow"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.Key2}},
			{ID: "tab-pulls", Title: w.t("menu.pull_requests"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.Key3}},
			{ID: "tab-ai", Title: w.t("menu.ai_studio"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.Key4}},
			{ID: "git-fetch", Title: "Git: " + w.t("toolbar.fetch"), Disabled: w.repo == nil},
			{ID: "git-pull", Title: "Git: " + w.t("toolbar.pull"), Disabled: w.repo == nil},
			{ID: "git-push", Title: "Git: " + w.t("toolbar.push"), Disabled: w.repo == nil},
			{ID: "git-new-branch", Title: "Git: " + w.t("git.new_branch"), Disabled: w.repo == nil},
			{ID: "git-stash", Title: "Git: " + w.t("git.stash_save"), Disabled: w.repo == nil},
			{ID: "ai-review", Title: w.t("menu.review_ai"), Detail: w.agentHint(), Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyI}},
			{ID: "ai-walkthrough", Title: w.t("menu.ai_walkthrough"), Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyW}},
			{ID: "export-html", Title: w.t("menu.export_html")},
			{ID: "install-skill", Title: w.t("palette.install_skill")},
			{ID: "group-kind", Title: w.t("palette.group_kind")},
			{ID: "group-ai", Title: w.t("palette.group_ai")},
			{ID: "group-none", Title: w.t("palette.ungroup")},
			{ID: "split-staged", Title: splitLabel, Disabled: src.kind != sourceWorkingTree},
			{ID: "worktree", Title: w.t("palette.worktree"), Disabled: w.repo == nil},
			{ID: "commit", Title: w.t("menu.commit"), Disabled: src.kind != sourceWorkingTree},
			{ID: "copy-comments", Title: w.t("menu.copy_comments"), Disabled: len(w.commentsSig.Get()) == 0},
			{ID: "submit-review", Title: w.t("pr.submit_review"), Disabled: src.kind != sourcePull && src.kind != sourceMergeRequest},
			{ID: "open-editor", Title: w.t("menu.open_in_editor"), Detail: selected, Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyO}},
			{ID: "toggle-sidebar", Title: w.t("menu.toggle_sidebar"), Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyB}},
			{ID: "collapse-all", Title: w.t("palette.collapse_all")},
			{ID: "expand-all", Title: w.t("palette.expand_all")},
			{ID: "toggle-layout", Title: w.t("palette.toggle_layout"), Detail: layout},
			{ID: "toggle-wrap", Title: w.t("palette.toggle_wrap"), Detail: wrap, Shortcut: command.Shortcut{Mods: ui.Alt, Key: ui.KeyZ}},
			{ID: "toggle-whitespace", Title: w.t("palette.toggle_ws"), Detail: whitespace},
			{ID: "toggle-ignore-ws", Title: w.t("diff.ignore_whitespace")},
			{ID: "toggle-expand-unchanged", Title: w.t("palette.toggle_expand_unchanged"), Detail: expandUnchanged},
			{ID: "font-up", Title: w.t("palette.font_up"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyEqual}},
			{ID: "font-down", Title: w.t("palette.font_down"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyMinus}},
			{ID: "font-reset", Title: w.t("palette.font_reset"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.Key0}},
			{ID: "ct-default", Title: w.t("settings.code_theme") + ": " + w.t("settings.code_theme.default")},
			{ID: "ct-github", Title: w.t("settings.code_theme") + ": GitHub"},
			{ID: "ct-catppuccin", Title: w.t("settings.code_theme") + ": Catppuccin"},
			{ID: "ct-tokyo", Title: w.t("settings.code_theme") + ": Tokyo Night"},
			{ID: "settings", Title: w.t("menu.settings")},
			{ID: "open-config", Title: w.t("menu.open_config")},
			{ID: "refresh", Title: w.t("menu.refresh"), Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyR}},
			{ID: "shortcuts", Title: w.t("menu.shortcuts")},
		}
	}, nil)

	command.Palette(w.cmdState, items, func(id string) {
		switch id {
		case "filter":
			w.switchToFiles()
		case "find":
			w.finding.Set(true)
		case "global-search":
			w.globalSearchOpen.Set(true)
		case "switch-repo":
			w.repoSwitcherOpen.Set(true)
		case "save":
			w.saveAll()
		case "def":
			cur := w.currentFile.Peek()
			if cur >= 0 && cur < len(w.files) {
				w.lookupDefinitionAtCursor(w.files[cur])
			}
		case "open-commit":
			w.openDialog(dialogCommit)
		case "open-branch":
			w.openDialog(dialogBranch)
		case "open-range":
			w.openDialog(dialogRange)
		case "open-pull":
			w.openDialog(dialogPull)
		case "open-mr":
			w.openDialog(dialogMerge)
		case "open-plan":
			w.openPlanDialog()
		case "open-folder":
			openFolder()
		case "tab-files":
			w.switchToFiles()
		case "tab-git":
			w.switchToGit()
		case "tab-pulls":
			w.switchToPulls()
		case "tab-ai":
			w.switchToAI()
		case "git-fetch":
			if w.repo == nil {
				return
			}
			w.runGitAction("Fetched remotes", func() (string, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				return w.repo.FetchAll(ctx)
			})
		case "git-pull":
			if w.repo == nil {
				return
			}
			rebase := w.settingsSnapshot().PullRebase
			w.runGitAction("Pulled", func() (string, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				return w.repo.Pull(ctx, rebase)
			})
		case "git-push":
			if w.repo == nil {
				return
			}
			w.runGitAction("Pushed", func() (string, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				return w.repo.Push(ctx, false)
			})
		case "git-new-branch":
			if w.repo == nil {
				return
			}
			w.newBranchName.Set("")
			w.newBranchBase.Set(w.branchSig.Peek())
			w.newBranchOpen.Set(true)
		case "git-stash":
			if w.repo == nil {
				return
			}
			w.stashMsg.Set("")
			w.stashSaveOpen.Set(true)
		case "ai-review":
			w.reviewWithAI()
		case "ai-walkthrough":
			w.toggleWalkthrough()
		case "export-html":
			w.exportShareDialog()
		case "install-skill":
			installAgentSkill()
		case "group-kind":
			w.chooseGrouping(groupKind)
		case "group-ai":
			w.chooseGrouping(groupAI)
		case "group-none":
			w.chooseGrouping(groupNone)
		case "split-staged":
			cfg.Update(func(s *Settings) { s.SplitStagedUnstaged = !s.SplitStagedUnstaged })
		case "worktree":
			if w.repo == nil {
				return
			}
			w.setSource(w.launchWorkTree())
		case "commit":
			if w.source.kind == sourceWorkingTree && !w.commitOpen.Peek() {
				w.toggleCommit()
			}
		case "copy-comments":
			w.copyComments()
		case "submit-review":
			w.openSubmit()
		case "open-editor":
			w.openCurrent()
		case "toggle-sidebar":
			w.toggleSidebar()
		case "collapse-all":
			w.setAllCollapsed(true)
		case "expand-all":
			w.setAllCollapsed(false)
		case "toggle-layout":
			toggleLayout()
		case "toggle-wrap":
			toggleWrap()
		case "toggle-whitespace":
			cfg.Update(func(s *Settings) { s.ShowWhitespace = !s.ShowWhitespace })
		case "toggle-ignore-ws":
			cfg.Update(func(s *Settings) { s.IgnoreWhitespace = !s.IgnoreWhitespace })
		case "toggle-expand-unchanged":
			cfg.Update(func(s *Settings) { s.ExpandUnchanged = !s.ExpandUnchanged })
		case "font-up":
			changeFontSize(1)
		case "font-down":
			changeFontSize(-1)
		case "font-reset":
			changeFontSize(0)
		case "ct-default":
			cfg.Update(func(s *Settings) { s.CodeTheme = CodeThemeSpec{} })
		case "ct-github":
			cfg.Update(func(s *Settings) { s.CodeTheme = CodeThemeSpec{Single: "github"} })
		case "ct-catppuccin":
			cfg.Update(func(s *Settings) { s.CodeTheme = CodeThemeSpec{Single: "catppuccin"} })
		case "ct-tokyo":
			cfg.Update(func(s *Settings) { s.CodeTheme = CodeThemeSpec{Single: "tokyo-night"} })
		case "settings":
			w.openSettings()
		case "open-config":
			openConfig()
		case "refresh":
			w.refresh()
		case "shortcuts":
			w.helpOpen.Set(true)
		}
	})
}

func toggleLayout() {
	cfg.Update(func(s *Settings) {
		if s.DiffStyle == "split" {
			s.DiffStyle = "unified"
		} else {
			s.DiffStyle = "split"
		}
	})
}

func toggleWrap() { cfg.Update(func(s *Settings) { s.WordWrap = !s.WordWrap }) }

func changeFontSize(delta int) {
	cfg.Update(func(s *Settings) {
		if delta == 0 {
			s.CodeFontSize = defaultSettings().CodeFontSize
		} else {
			s.CodeFontSize += delta
		}
	})
}

func (w *window) agentHint() string {
	if ag, ok := w.chosenAgent(); ok {
		return ag.Label
	}
	return "No agent installed"
}

func (w *window) chosenAgent() (agent.Agent, bool) {
	if w.agentOverride != "" {
		if a, ok := agent.ByName(w.agentOverride); ok {
			return a, true
		}
	}
	if name := w.settingsSnapshot().AIAgent; name != "" {
		if a, ok := agent.ByName(name); ok {
			return a, true
		}
	}
	if installed, done := installedAgents(); len(installed) > 0 {
		return installed[0], true
	} else if !done && !detectAgents {
		installed = agent.Installed()
		if len(installed) > 0 {
			return installed[0], true
		}
	}
	return agent.Agent{}, false
}

func (w *window) openDialog(k dialogKind) {
	w.dialogKindSig.Set(k)
	w.dialogQuery.Set("")
	w.dialogErr.Set("")
	w.dialogOpen.Set(true)
}

func (w *window) openPlanDialog() {
	if w.win == nil {
		w.openDialog(dialogPlan)
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: w.win,
			Title:  "Open Markdown Plan",
		})
		if err != nil || len(paths) == 0 {
			return
		}
		w.postUI(func() {
			w.setSource(source{kind: sourcePlan, ref: paths[0]})
		})
	}()
}

func (w *window) sourceDialog() {
	ui.Dialog(w.dialogOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 460)...).Children(func() {
			roostDialogHeader(pal, iconBranch, func() string {
				switch w.dialogKindSig.Get() {
				case dialogCommit:
					return w.t("palette.open_commit")
				case dialogBranch:
					return w.t("palette.open_branch")
				case dialogRange:
					return w.t("palette.open_range")
				case dialogPull:
					return w.t("palette.open_pull")
				case dialogMerge:
					return w.t("palette.open_mr")
				case dialogPlan:
					return w.t("palette.open_plan")
				}
				return ""
			}, func() { w.dialogOpen.Set(false) })

			submit := func() {
				q := strings.TrimSpace(w.dialogQuery.Peek())
				if q == "" {
					return
				}
				switch w.dialogKindSig.Peek() {
				case dialogCommit:
					if w.repo == nil {
						return
					}
					hash, err := w.repo.Resolve(q)
					if err != nil {
						w.dialogErr.Set(err.Error())
						return
					}
					w.dialogOpen.Set(false)
					w.openSourceInWorkspace(source{kind: sourceCommit, ref: hash})
				case dialogBranch:
					if w.repo == nil {
						return
					}
					if _, err := w.repo.Resolve(q); err != nil {
						w.dialogErr.Set(err.Error())
						return
					}
					w.dialogOpen.Set(false)
					w.openSourceInWorkspace(source{kind: sourceBranch, ref: q})
				case dialogRange:
					if _, _, _, ok := git.ParseRange(q); !ok {
						w.dialogErr.Set("Use a..b or a...b format, e.g. main..HEAD")
						return
					}
					w.dialogOpen.Set(false)
					w.openSourceInWorkspace(source{kind: sourceRange, ref: q})
				case dialogPull:
					if w.repo == nil {
						return
					}
					ref, err := resolvePull(w.repo, q)
					if err != nil {
						w.dialogErr.Set(err.Error())
						return
					}
					w.dialogOpen.Set(false)
					w.openSourceInWorkspace(source{kind: sourcePull, ref: ref})
				case dialogMerge:
					if w.repo == nil {
						return
					}
					ref, err := resolveMergeRequest(w.repo, q)
					if err != nil {
						w.dialogErr.Set(err.Error())
						return
					}
					w.dialogOpen.Set(false)
					w.openSourceInWorkspace(source{kind: sourceMergeRequest, ref: ref})
				case dialogPlan:
					p := q
					if !filepath.IsAbs(p) && w.repo != nil {
						p = filepath.Join(w.repo.Root, p)
					}
					w.dialogOpen.Set(false)
					w.setSource(source{kind: sourcePlan, ref: p})
				}
			}

			ui.TextInput(w.dialogQuery).
				Placeholder(func() string {
					switch w.dialogKindSig.Get() {
					case dialogCommit:
						return "HEAD~1 or commit hash"
					case dialogBranch:
						return "main"
					case dialogRange:
						return "main..HEAD or v1.0...HEAD"
					case dialogPull:
						return "123, owner/repo#123, or PR URL"
					case dialogMerge:
						return "!23, group/repo!23, or MR URL"
					case dialogPlan:
						return "path/to/plan.md"
					}
					return ""
				}).
				OnSubmit(submit).
				AutoFocus().
				Style(s.Width(s.Fill))

			ui.Show(func() bool {
				k := w.dialogKindSig.Get()
				return w.repo != nil && (k == dialogBranch || k == dialogRange)
			}, func() {
				defBase := "main"
				if bs := w.gitBranchesSig.Peek(); len(bs) > 0 {
					defBase = bs[0].Name
					for _, cand := range []string{"main", "master"} {
						for _, b := range bs {
							if b.Name == cand {
								defBase = cand
								break
							}
						}
					}
				}
				baseSig := ui.NewSignal(defBase)
				headSig := ui.NewSignal("HEAD")
				threeDot := ui.NewSignal(true)
				updateRangeQuery := func() {
					b := strings.TrimSpace(baseSig.Peek())
					h := strings.TrimSpace(headSig.Peek())
					if b == "" || h == "" {
						return
					}
					sep := ".."
					if threeDot.Peek() {
						sep = "..."
					}
					w.dialogQuery.Set(b + sep + h)
				}
				ui.Dynamic(func() {
					var refs []string
					for _, b := range w.gitBranchesSig.Get() {
						refs = append(refs, b.Name)
					}
					for _, tg := range w.gitTagsSig.Get() {
						refs = append(refs, tg.Name)
					}
					if len(refs) == 0 {
						return
					}
					if w.dialogKindSig.Get() == dialogBranch {
						ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
							for i, r := range refs {
								if i >= 6 {
									break
								}
								ref := r
								ui.Button(ref).OnClick(func() { w.dialogQuery.Set(ref) })
							}
						})
						return
					}
					ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text(w.t("palette.base")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(42))
							ui.Select(baseSig, refs).Style(s.Grow(1)).OnChange(updateRangeQuery)
						})
						headOpts := append([]string{"HEAD"}, refs...)
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text(w.t("palette.head")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(42))
							ui.Select(headSig, headOpts).Style(s.Grow(1)).OnChange(updateRangeQuery)
						})
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Checkbox(threeDot, w.t("palette.three_dot")).OnChange(updateRangeQuery)
						})
					})
				})
			}, nil)

			ui.Show(func() bool { return w.dialogErr.Get() != "" }, func() {
				ui.Text(w.dialogErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			}, nil)

			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(w.t("commit.cancel")).OnClick(func() { w.dialogOpen.Set(false) })
				ui.PrimaryButton(w.t("palette.open")).OnClick(submit)
			})
		})
	})
}

var (
	_ = fmt.Sprint
	_ = github.Repo{}
	_ = gitlab.Repo{}
)
