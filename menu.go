package main

import (
	"runtime"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/mygo"
)

// focused returns the review window with the focus, nil for none.
func focused(win *mygo.Window) *window {
	windowsMu.Lock()
	defer windowsMu.Unlock()
	for _, w := range windows {
		if w.win == win {
			return w
		}
	}
	return nil
}

// inWindow returns a menu item's action on the focused review window.
func inWindow(fn func(w *window)) func(*mygo.MenuItem, *mygo.Window) {
	return func(_ *mygo.MenuItem, win *mygo.Window) {
		if w := focused(win); w != nil {
			w.win.Update(func() { fn(w) })
		}
	}
}

var appMenu *mygo.Menu

// buildMenu makes the menu bar.
func buildMenu() *mygo.Menu {
	s := cfg.Get()
	setTheme := func(theme string) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { cfg.Update(func(s *Settings) { s.Theme = theme }) }
	}
	appMenu = mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			mygo.Separator(),
			{Label: tr(s, "menu.settings"), Accelerator: "CmdOrCtrl+,", Click: inWindow(func(w *window) { w.openSettings() })},
			{Label: tr(s, "menu.open_config"), Click: func(*mygo.MenuItem, *mygo.Window) { openConfig() }},
			{Label: tr(s, "palette.install_cli"), Hidden: runtime.GOOS == "windows", Click: func(*mygo.MenuItem, *mygo.Window) { installCLI() }},
			{Label: tr(s, "palette.install_skill"), Click: func(*mygo.MenuItem, *mygo.Window) { installAgentSkill() }},
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: tr(s, "menu.file"), Submenu: []*mygo.MenuItem{
			{Label: tr(s, "menu.open_folder"), Accelerator: "CmdOrCtrl+O", Click: func(*mygo.MenuItem, *mygo.Window) { openFolder() }},
			{Label: tr(s, "menu.open_recent"), Submenu: recentMenuItems()},
			{Label: tr(s, "palette.open_commit"), Accelerator: "CmdOrCtrl+Shift+C", Click: inWindow(func(w *window) { w.openDialog(dialogCommit) })},
			{Label: tr(s, "palette.open_branch"), Click: inWindow(func(w *window) { w.openDialog(dialogBranch) })},
			{Label: tr(s, "palette.open_range"), Click: inWindow(func(w *window) { w.openDialog(dialogRange) })},
			{Label: tr(s, "palette.open_pull"), Click: inWindow(func(w *window) { w.openDialog(dialogPull) })},
			{Label: tr(s, "palette.open_mr"), Click: inWindow(func(w *window) { w.openDialog(dialogMerge) })},
			{Label: tr(s, "palette.open_plan"), Click: inWindow(func(w *window) { w.openPlanDialog() })},
			mygo.Separator(),
			{Label: tr(s, "menu.save_file"), Accelerator: "CmdOrCtrl+S", Click: inWindow(func(w *window) { w.saveAll() })},
			{Label: tr(s, "menu.export_html"), Click: inWindow(func(w *window) { w.exportShareDialog() })},
			mygo.Separator(),
			{Label: tr(s, "menu.commit"), Accelerator: "CmdOrCtrl+Shift+Enter", Click: inWindow(func(w *window) {
				if w.source.kind == sourceWorkingTree && !w.commitOpen.Peek() && len(w.files) > 0 {
					w.toggleCommit()
				}
			})},
			mygo.Separator(),
			{Label: tr(s, "menu.open_in_editor"), Accelerator: "CmdOrCtrl+Shift+O", Click: inWindow(func(w *window) { w.openCurrent() })},
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}},
		{Label: tr(s, "menu.edit"), Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleUndo},
			{Role: mygo.RoleRedo},
			mygo.Separator(),
			{Role: mygo.RoleCut},
			{Role: mygo.RoleCopy},
			{Role: mygo.RolePaste},
			{Role: mygo.RoleSelectAll},
			mygo.Separator(),
			{Label: tr(s, "menu.find_in_diffs"), Accelerator: "CmdOrCtrl+F", Click: inWindow(func(w *window) { w.finding.Set(true) })},
			{Label: tr(s, "menu.global_search"), Accelerator: "CmdOrCtrl+Shift+F", Click: inWindow(func(w *window) { w.globalSearchOpen.Set(true) })},
			{Label: tr(s, "menu.filter_files"), Accelerator: "CmdOrCtrl+P", Click: inWindow(func(w *window) {
				w.switchToFiles()
			})},
			mygo.Separator(),
			{Label: tr(s, "menu.copy_comments"), Accelerator: "CmdOrCtrl+Shift+M", Click: inWindow(func(w *window) { w.copyComments() })},
		}},
		{Label: tr(s, "menu.view"), Submenu: []*mygo.MenuItem{
			{Label: tr(s, "menu.command_bar"), Accelerator: "CmdOrCtrl+K", Click: inWindow(func(w *window) { w.cmdState.Open.Update(func(v bool) bool { return !v }) })},
			{Label: tr(s, "menu.toggle_sidebar"), Accelerator: "CmdOrCtrl+Shift+B", Click: inWindow(func(w *window) { w.toggleSidebar() })},
			{Label: tr(s, "menu.files"), Accelerator: "CmdOrCtrl+1", Click: inWindow(func(w *window) { w.switchToFiles() })},
			{Label: tr(s, "menu.git_workflow"), Accelerator: "CmdOrCtrl+2", Click: inWindow(func(w *window) { w.switchToGit() })},
			{Label: tr(s, "menu.pull_requests"), Accelerator: "CmdOrCtrl+3", Click: inWindow(func(w *window) { w.switchToPulls() })},
			{Label: tr(s, "menu.ai_studio"), Accelerator: "CmdOrCtrl+4", Click: inWindow(func(w *window) { w.switchToAI() })},
			mygo.Separator(),
			{Label: tr(s, "menu.review_ai"), Accelerator: "CmdOrCtrl+Shift+I", Click: inWindow(func(w *window) { w.reviewWithAI() })},
			{Label: tr(s, "menu.ai_walkthrough"), Accelerator: "CmdOrCtrl+Shift+W", Click: inWindow(func(w *window) { w.toggleWalkthrough() })},
			{Label: tr(s, "palette.group_files"), Submenu: []*mygo.MenuItem{
				{Label: tr(s, "palette.group_none"), Click: inWindow(func(w *window) { w.chooseGrouping(groupNone) })},
				{Label: tr(s, "palette.group_kind"), Click: inWindow(func(w *window) { w.chooseGrouping(groupKind) })},
				{Label: tr(s, "palette.group_ai"), Click: inWindow(func(w *window) { w.chooseGrouping(groupAI) })},
			}},
			{Label: tr(s, "wt.agent"), Submenu: agentMenuItems(s)},
			mygo.Separator(),
			{Label: tr(s, "menu.diff"), Submenu: []*mygo.MenuItem{
				{ID: "split", Label: tr(s, "diff.split"), Type: mygo.MenuItemRadio, Checked: s.DiffStyle == "split", Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.DiffStyle = "split" })
				}},
				{ID: "unified", Label: tr(s, "diff.unified"), Type: mygo.MenuItemRadio, Checked: s.DiffStyle == "unified", Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.DiffStyle = "unified" })
				}},
				mygo.Separator(),
				{ID: "wrap", Label: tr(s, "settings.word_wrap"), Type: mygo.MenuItemCheckbox, Checked: s.WordWrap, Click: func(*mygo.MenuItem, *mygo.Window) { toggleWrap() }},
				{ID: "whitespace", Label: tr(s, "settings.show_whitespace"), Type: mygo.MenuItemCheckbox, Checked: s.ShowWhitespace, Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.ShowWhitespace = !s.ShowWhitespace })
				}},
				{ID: "ignoreWS", Label: tr(s, "diff.ignore_whitespace"), Type: mygo.MenuItemCheckbox, Checked: s.IgnoreWhitespace, Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.IgnoreWhitespace = !s.IgnoreWhitespace })
				}},
				{ID: "expandUnchanged", Label: tr(s, "settings.expand_unchanged"), Type: mygo.MenuItemCheckbox, Checked: s.ExpandUnchanged, Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.ExpandUnchanged = !s.ExpandUnchanged })
				}},
				{ID: "splitStaged", Label: tr(s, "settings.split_staged"), Type: mygo.MenuItemCheckbox, Checked: s.SplitStagedUnstaged, Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.SplitStagedUnstaged = !s.SplitStagedUnstaged })
				}},
				mygo.Separator(),
				{Label: tr(s, "palette.collapse_all"), Click: inWindow(func(w *window) { w.setAllCollapsed(true) })},
				{Label: tr(s, "palette.expand_all"), Click: inWindow(func(w *window) { w.setAllCollapsed(false) })},
			}},
			{Label: tr(s, "palette.font_size"), Submenu: []*mygo.MenuItem{
				{Label: tr(s, "palette.font_up"), Accelerator: "CmdOrCtrl+=", Click: func(*mygo.MenuItem, *mygo.Window) { changeFontSize(1) }},
				{Label: tr(s, "palette.font_down"), Accelerator: "CmdOrCtrl+-", Click: func(*mygo.MenuItem, *mygo.Window) { changeFontSize(-1) }},
				{Label: tr(s, "palette.font_reset"), Accelerator: "CmdOrCtrl+0", Click: func(*mygo.MenuItem, *mygo.Window) { changeFontSize(0) }},
			}},
			{Label: tr(s, "palette.comments"), Submenu: []*mygo.MenuItem{
				{ID: "copyOnClose", Label: tr(s, "settings.copy_on_close"), Type: mygo.MenuItemCheckbox, Checked: s.CopyCommentsOnClose, Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.CopyCommentsOnClose = !s.CopyCommentsOnClose })
				}},
			}},
			{Label: tr(s, "palette.theme"), Submenu: []*mygo.MenuItem{
				{ID: "theme-system", Label: tr(s, "palette.match_system"), Type: mygo.MenuItemRadio, Checked: s.Theme == "system", Click: setTheme("system")},
				{ID: "theme-light", Label: tr(s, "settings.theme.light"), Type: mygo.MenuItemRadio, Checked: s.Theme == "light", Click: setTheme("light")},
				{ID: "theme-dark", Label: tr(s, "settings.theme.dark"), Type: mygo.MenuItemRadio, Checked: s.Theme == "dark", Click: setTheme("dark")},
			}},
			{Label: tr(s, "settings.code_theme"), Submenu: []*mygo.MenuItem{
				{ID: "ct-default", Label: tr(s, "settings.code_theme.default"), Type: mygo.MenuItemRadio, Checked: s.CodeTheme.Single == "" || s.CodeTheme.Single == "default", Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.CodeTheme = CodeThemeSpec{} })
				}},
				{ID: "ct-github", Label: "GitHub", Type: mygo.MenuItemRadio, Checked: s.CodeTheme.Single == "github", Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.CodeTheme = CodeThemeSpec{Single: "github"} })
				}},
				{ID: "ct-catppuccin", Label: "Catppuccin", Type: mygo.MenuItemRadio, Checked: s.CodeTheme.Single == "catppuccin", Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.CodeTheme = CodeThemeSpec{Single: "catppuccin"} })
				}},
				{ID: "ct-tokyo", Label: "Tokyo Night", Type: mygo.MenuItemRadio, Checked: s.CodeTheme.Single == "tokyo-night", Click: func(*mygo.MenuItem, *mygo.Window) {
					cfg.Update(func(s *Settings) { s.CodeTheme = CodeThemeSpec{Single: "tokyo-night"} })
				}},
			}},
			mygo.Separator(),
			{Label: tr(s, "menu.refresh"), Accelerator: "CmdOrCtrl+R", Click: inWindow(func(w *window) { w.refresh() })},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
		{Role: mygo.RoleHelp, Submenu: []*mygo.MenuItem{
			{Label: tr(s, "menu.shortcuts"), Click: inWindow(func(w *window) { w.helpOpen.Set(true) })},
		}},
	})
	return appMenu
}

// syncMenu shows the settings in the menu's check marks.
func syncMenu(s Settings) {
	if appMenu == nil {
		return
	}
	set := func(id string, on bool) {
		if it := appMenu.ItemByID(id); it != nil {
			it.SetChecked(on)
		}
	}
	set("split", s.DiffStyle == "split")
	set("unified", s.DiffStyle == "unified")
	set("wrap", s.WordWrap)
	set("whitespace", s.ShowWhitespace)
	set("ignoreWS", s.IgnoreWhitespace)
	set("expandUnchanged", s.ExpandUnchanged)
	set("splitStaged", s.SplitStagedUnstaged)
	set("copyOnClose", s.CopyCommentsOnClose)
	set("theme-system", s.Theme == "system")
	set("theme-light", s.Theme == "light")
	set("theme-dark", s.Theme == "dark")
	set("ct-default", s.CodeTheme.Single == "" || s.CodeTheme.Single == "default")
	set("ct-github", s.CodeTheme.Single == "github")
	set("ct-catppuccin", s.CodeTheme.Single == "catppuccin")
	set("ct-tokyo", s.CodeTheme.Single == "tokyo-night")
	set("agent-", s.AIAgent == "")
	for _, a := range agent.All {
		set("agent-"+a.Name, s.AIAgent == a.Name)
	}
}

// applyTheme follows the theme of the settings.
func applyTheme(s Settings) {
	switch s.Theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

// openFolder asks for a repository and opens it.
func openFolder() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: tr(cfg.Get(), "menu.open_repo_title"), Directory: true})
		if err != nil || len(paths) == 0 {
			return
		}
		if err := openWindow(paths[0], source{kind: sourceWorkingTree}); err != nil {
			mygo.Dialog.Error("Could not open the folder", errorText(err))
			return
		}
		closeWelcome()
	}()
}

// recentMenuItems open the repositories opened lately, as File → Open
// Recent.
func recentMenuItems() []*mygo.MenuItem {
	var items []*mygo.MenuItem
	for _, root := range state.recent() {
		items = append(items, &mygo.MenuItem{Label: abbreviateHome(root), ToolTip: root, Click: func(*mygo.MenuItem, *mygo.Window) {
			go openRecent(root)
		}})
	}
	if len(items) > 0 {
		items = append(items, mygo.Separator())
	}
	return append(items, &mygo.MenuItem{Label: tr(cfg.Get(), "menu.clear_menu"), Disabled: len(items) == 0, Click: func(*mygo.MenuItem, *mygo.Window) {
		state.clearRecent()
		mygo.App.SetMenu(buildMenu())
	}})
}

// openRecent opens a repository of File → Open Recent.
func openRecent(root string) {
	if err := openWindow(root, source{kind: sourceWorkingTree}); err != nil {
		mygo.Dialog.Error("Could not open "+abbreviateHome(root), errorText(err))
		return
	}
	closeWelcome()
}

// noteRecent puts a repository first in File → Open Recent.
func noteRecent(root string) {
	if state.addRecent(root) {
		mygo.RunOnMain(func() { mygo.App.SetMenu(buildMenu()) })
	}
}

// agentMenuItems choose the agent that reviews with AI.
func agentMenuItems(s Settings) []*mygo.MenuItem {
	choose := func(name string) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) {
			cfg.Update(func(s *Settings) {
				if s.AIAgent != name {
					s.AIAgent, s.AIModel = name, ""
				}
			})
		}
	}
	items := []*mygo.MenuItem{
		{ID: "agent-", Label: tr(s, "menu.automatic"), Type: mygo.MenuItemRadio, Checked: s.AIAgent == "", Click: choose("")},
		mygo.Separator(),
	}
	for _, a := range agent.All {
		items = append(items, &mygo.MenuItem{ID: "agent-" + a.Name, Label: a.Label, Type: mygo.MenuItemRadio, Checked: s.AIAgent == a.Name, Click: choose(a.Name)})
	}
	return items
}
