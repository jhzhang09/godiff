package main

import (
	"fmt"
	"path/filepath"
	"strings"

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
		layout := "Switch to Unified"
		if st.DiffStyle == "unified" {
			layout = "Switch to Split"
		}
		wrap := "Enable Word Wrap"
		if st.WordWrap {
			wrap = "Disable Word Wrap"
		}
		whitespace := "Show Whitespace Changes"
		if st.ShowWhitespace {
			whitespace = "Hide Whitespace Changes"
		}
		expandUnchanged := "Expand Unchanged Lines"
		if st.ExpandUnchanged {
			expandUnchanged = "Collapse Unchanged Lines"
		}
		splitLabel := "Split Staged & Unstaged"
		if st.SplitStagedUnstaged {
			splitLabel = "Combine Staged & Unstaged"
		}
		return []command.Item{
			{ID: "filter", Title: "Focus File Filter", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyP}},
			{ID: "find", Title: "Find in Diffs", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyF}},
			{ID: "save", Title: "Save Edited Files", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyS}, Disabled: !w.hasDirtyFiles()},
			{ID: "def", Title: "Go to Definition", Detail: selected, Shortcut: command.Shortcut{Key: ui.KeyF12}},
			{ID: "open-commit", Title: "Open Commit…", Detail: "Review a commit"},
			{ID: "open-branch", Title: "Open Branch…", Detail: "Compare with a branch"},
			{ID: "open-range", Title: "Open Range…", Detail: "Compare a..b or a...b commits"},
			{ID: "open-pull", Title: "Open Pull Request…", Detail: "Review a GitHub Pull Request"},
			{ID: "open-mr", Title: "Open Merge Request…", Detail: "Review a GitLab Merge Request"},
			{ID: "open-plan", Title: "Open Plan…", Detail: "Review a Markdown plan file"},
			{ID: "open-folder", Title: "Open Folder…", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyO}},
			{ID: "tab-files", Title: "Show File Tree", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.Key1}},
			{ID: "tab-history", Title: "Show History", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.Key2}},
			{ID: "tab-pulls", Title: "Show Pull / Merge Requests", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.Key3}},
			{ID: "ai-review", Title: "Review with AI", Detail: w.agentHint(), Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyI}},
			{ID: "ai-walkthrough", Title: "Toggle AI Walkthrough", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyW}},
			{ID: "export-html", Title: "Export Shareable HTML…"},
			{ID: "install-skill", Title: "Install Agent Skill…"},
			{ID: "group-kind", Title: "Group Files by Kind"},
			{ID: "group-ai", Title: "Group Files by AI Review"},
			{ID: "group-none", Title: "Ungroup Files"},
			{ID: "split-staged", Title: splitLabel, Disabled: src.kind != sourceWorkingTree},
			{ID: "worktree", Title: "Show Uncommitted Changes"},
			{ID: "commit", Title: "Commit…", Disabled: src.kind != sourceWorkingTree},
			{ID: "copy-comments", Title: "Copy Review Comments", Disabled: len(w.commentsSig.Get()) == 0},
			{ID: "submit-review", Title: "Submit Review", Detail: "Approve, comment, or request changes", Disabled: src.kind != sourcePull && src.kind != sourceMergeRequest},
			{ID: "open-editor", Title: "Open File in Editor", Detail: selected, Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyO}},
			{ID: "toggle-sidebar", Title: "Toggle Sidebar", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyB}},
			{ID: "collapse-all", Title: "Collapse All Files"},
			{ID: "expand-all", Title: "Expand All Files"},
			{ID: "toggle-layout", Title: "Toggle Diff Layout", Detail: layout},
			{ID: "toggle-wrap", Title: "Toggle Word Wrap", Detail: wrap, Shortcut: command.Shortcut{Mods: ui.Alt, Key: ui.KeyZ}},
			{ID: "toggle-whitespace", Title: "Toggle Whitespace", Detail: whitespace},
			{ID: "toggle-expand-unchanged", Title: "Toggle Expand Unchanged", Detail: expandUnchanged},
			{ID: "font-up", Title: "Increase Code Font Size", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyEqual}},
			{ID: "font-down", Title: "Decrease Code Font Size", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyMinus}},
			{ID: "font-reset", Title: "Reset Code Font Size", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.Key0}},
			{ID: "open-config", Title: "Open Config File…"},
			{ID: "refresh", Title: "Refresh Changes", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyR}},
			{ID: "shortcuts", Title: "Keyboard Shortcuts"},
		}
	}, nil)

	command.Palette(w.cmdState, items, func(id string) {
		switch id {
		case "filter":
			w.sidebarShown.Set(true)
			w.tab.Set(0)
		case "find":
			w.finding.Set(true)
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
			w.tab.Set(0)
			w.sidebarShown.Set(true)
		case "tab-history":
			w.tab.Set(1)
			w.sidebarShown.Set(true)
		case "tab-pulls":
			w.showPulls()
		case "ai-review":
			w.reviewWithAI()
		case "ai-walkthrough":
			w.walkthroughMode.Update(func(v bool) bool { return !v })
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
		case "toggle-expand-unchanged":
			cfg.Update(func(s *Settings) { s.ExpandUnchanged = !s.ExpandUnchanged })
		case "font-up":
			changeFontSize(1)
		case "font-down":
			changeFontSize(-1)
		case "font-reset":
			changeFontSize(0)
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
		panel.Style(s.Width(460), s.Padding(18), s.Gap(12), s.Radius(12),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text(func() string {
				switch w.dialogKindSig.Get() {
				case dialogCommit:
					return "Open Commit"
				case dialogBranch:
					return "Compare with Branch"
				case dialogRange:
					return "Open Commit Range"
				case dialogPull:
					return "Open Pull Request"
				case dialogMerge:
					return "Open Merge Request"
				case dialogPlan:
					return "Open Plan File"
				}
				return ""
			}).Style(s.FontSize(15), s.FontWeight(s.Bold))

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
					w.setSource(source{kind: sourceCommit, ref: hash})
				case dialogBranch:
					if w.repo == nil {
						return
					}
					if _, err := w.repo.Resolve(q); err != nil {
						w.dialogErr.Set(err.Error())
						return
					}
					w.dialogOpen.Set(false)
					w.setSource(source{kind: sourceBranch, ref: q})
				case dialogRange:
					if _, _, _, ok := git.ParseRange(q); !ok {
						w.dialogErr.Set("Use a..b or a...b format, e.g. main..HEAD")
						return
					}
					w.dialogOpen.Set(false)
					w.setSource(source{kind: sourceRange, ref: q})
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
					w.setSource(source{kind: sourcePull, ref: ref})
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
					w.setSource(source{kind: sourceMergeRequest, ref: ref})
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

			ui.Show(func() bool { return w.dialogErr.Get() != "" }, func() {
				ui.Text(w.dialogErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			}, nil)

			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() { w.dialogOpen.Set(false) })
				ui.PrimaryButton("Open").OnClick(submit)
			})
		})
	})
}

var (
	_ = fmt.Sprint
	_ = github.Repo{}
	_ = gitlab.Repo{}
)
