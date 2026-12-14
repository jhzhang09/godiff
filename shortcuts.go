package main

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
)

// shortcutDef is the one place a keyboard shortcut is declared: the window
// registers it, the menu shows its accelerator, the command bar shows it,
// the shortcuts panel lists it, and a test keeps README.md in step.
//
// ID is the command bar item the shortcut belongs to, "" when it has none.
// Section and Help are i18n keys of the shortcuts panel. Menu is the i18n
// key of the menu item that carries the accelerator, "" when none does.
type shortcutDef struct {
	ID      string
	Mods    ui.Modifiers
	Key     ui.Key
	Section string
	Help    string
	Menu    string
	// TextGuard keeps the shortcut from firing while a text field has the
	// focus.
	TextGuard bool
	// Guard is an extra condition; nil means the shortcut always runs.
	Guard func(w *window) bool
	Run   func(w *window)
}

const (
	secNav  = "shortcuts.sec.nav"
	secDiff = "shortcuts.sec.diff"
	secAI   = "shortcuts.sec.ai"
	secGit  = "shortcuts.sec.git"
)

// shortcutDefs are the shortcuts of the review window, in the order the
// shortcuts panel lists them. It is a function, not a variable, because the
// actions reach the window's view, which registers these very shortcuts.
func shortcutDefs() []shortcutDef {
	return []shortcutDef{
		// Navigation
		{ID: "command-bar", Mods: ui.Cmd, Key: ui.KeyK, Section: secNav, Help: "shortcuts.cmd_bar", Menu: "menu.command_bar",
			Run: func(w *window) { w.cmdState.Open.Update(func(v bool) bool { return !v }) }},
		{ID: "filter", Mods: ui.Cmd, Key: ui.KeyP, Section: secNav, Help: "shortcuts.filter_files", Menu: "menu.filter_files",
			Run: func(w *window) { w.focusFileFilter() }},
		{ID: "tab-files", Mods: ui.Cmd, Key: ui.Key1, Section: secNav, Help: "tab.tree", Menu: "menu.files",
			Run: func(w *window) { w.switchToFiles() }},
		{ID: "tab-git", Mods: ui.Cmd, Key: ui.Key2, Section: secNav, Help: "tab.git", Menu: "menu.git_workflow",
			Run: func(w *window) { w.switchToGit() }},
		{ID: "tab-pulls", Mods: ui.Cmd, Key: ui.Key3, Section: secNav, Help: "tab.reviews", Menu: "menu.pull_requests",
			Run: func(w *window) { w.switchToPulls() }},
		{ID: "tab-ai", Mods: ui.Cmd, Key: ui.Key4, Section: secNav, Help: "tab.ai", Menu: "menu.ai_studio",
			Run: func(w *window) { w.switchToAI() }},
		{ID: "toggle-sidebar", Mods: ui.Cmd | ui.Shift, Key: ui.KeyB, Section: secNav, Help: "shortcuts.toggle_sidebar", Menu: "menu.toggle_sidebar",
			Run: func(w *window) { w.toggleSidebar() }},
		{ID: "settings", Mods: ui.Cmd, Key: ui.KeyComma, Section: secNav, Help: "shortcuts.open_settings", Menu: "menu.settings",
			Run: func(w *window) { w.openSettings() }},
		{ID: "open-folder", Mods: ui.Cmd, Key: ui.KeyO, Section: secNav, Help: "shortcuts.open_folder", Menu: "menu.open_folder",
			Run: func(w *window) { openFolder() }},
		{ID: "open-commit", Mods: ui.Cmd | ui.Shift, Key: ui.KeyC, Section: secNav, Help: "palette.open_commit", Menu: "palette.open_commit",
			Run: func(w *window) { w.openDialog(dialogCommit) }},
		{ID: "shortcuts", Mods: ui.Shift, Key: ui.KeySlash, Section: secNav, Help: "shortcuts.show_help", TextGuard: true,
			Run: func(w *window) { w.helpOpen.Update(func(v bool) bool { return !v }) }},

		// Diff & search
		{ID: "find", Mods: ui.Cmd, Key: ui.KeyF, Section: secDiff, Help: "shortcuts.find_diffs", Menu: "menu.find_in_diffs",
			Guard: (*window).reviewSurfaceVisible, Run: func(w *window) { w.finding.Set(true) }},
		{ID: "global-search", Mods: ui.Cmd | ui.Shift, Key: ui.KeyF, Section: secDiff, Help: "shortcuts.global_search", Menu: "menu.global_search",
			Run: func(w *window) { w.globalSearchOpen.Update(func(v bool) bool { return !v }) }},
		{ID: "save", Mods: ui.Cmd, Key: ui.KeyS, Section: secDiff, Help: "shortcuts.save_edits", Menu: "menu.save_file",
			Run: func(w *window) { w.saveAll() }},
		{ID: "def", Mods: 0, Key: ui.KeyF12, Section: secDiff, Help: "shortcuts.go_def",
			Run: func(w *window) {
				if cur := w.currentFile.Peek(); cur >= 0 && cur < len(w.files) {
					w.lookupDefinitionAtCursor(w.files[cur])
				}
			}},
		{ID: "next-hunk", Mods: 0, Key: ui.KeyJ, Section: secDiff, Help: "shortcuts.next_hunk", TextGuard: true,
			Guard: func(w *window) bool { return w.reviewSurfaceVisible() },
			Run:   func(w *window) { w.nextHunk(1) }},
		{ID: "prev-hunk", Mods: 0, Key: ui.KeyK, Section: secDiff, Help: "shortcuts.prev_hunk", TextGuard: true,
			Guard: func(w *window) bool { return w.reviewSurfaceVisible() },
			Run:   func(w *window) { w.nextHunk(-1) }},
		{ID: "add-comment", Mods: 0, Key: ui.KeyEnter, Section: secDiff, Help: "shortcuts.add_comment", TextGuard: true,
			Guard: func(w *window) bool { return w.reviewSurfaceVisible() },
			Run:   func(w *window) { w.commentAtCursor() }},
		{ID: "toggle-wrap", Mods: ui.Alt, Key: ui.KeyZ, Section: secDiff, Help: "shortcuts.word_wrap",
			Run: func(w *window) { toggleWrap() }},
		{ID: "open-editor", Mods: ui.Cmd | ui.Shift, Key: ui.KeyO, Section: secDiff, Help: "shortcuts.open_editor", Menu: "menu.open_in_editor",
			Run: func(w *window) { w.openCurrent() }},
		{ID: "refresh", Mods: ui.Cmd, Key: ui.KeyR, Section: secDiff, Help: "shortcuts.refresh", Menu: "menu.refresh",
			Run: func(w *window) { w.refresh() }},
		{ID: "font-up", Mods: ui.Cmd, Key: ui.KeyEqual, Section: secDiff, Help: "palette.font_up", Menu: "palette.font_up",
			Run: func(w *window) { changeFontSize(1) }},
		{ID: "font-down", Mods: ui.Cmd, Key: ui.KeyMinus, Section: secDiff, Help: "palette.font_down", Menu: "palette.font_down",
			Run: func(w *window) { changeFontSize(-1) }},
		{ID: "font-reset", Mods: ui.Cmd, Key: ui.Key0, Section: secDiff, Help: "palette.font_reset", Menu: "palette.font_reset",
			Run: func(w *window) { changeFontSize(0) }},

		// Review & AI
		{ID: "ai-review", Mods: ui.Cmd | ui.Shift, Key: ui.KeyI, Section: secAI, Help: "shortcuts.review_ai", Menu: "menu.review_ai",
			Run: func(w *window) { w.reviewWithAI() }},
		{ID: "ai-walkthrough", Mods: ui.Cmd | ui.Shift, Key: ui.KeyW, Section: secAI, Help: "shortcuts.toggle_wt", Menu: "menu.ai_walkthrough",
			Run: func(w *window) { w.toggleWalkthrough() }},
		{ID: "next-note", Mods: 0, Key: ui.KeyN, Section: secAI, Help: "shortcuts.next_note", TextGuard: true,
			Run: func(w *window) { w.nextNote(1) }},
		{ID: "prev-note", Mods: ui.Shift, Key: ui.KeyN, Section: secAI, Help: "shortcuts.prev_note", TextGuard: true,
			Run: func(w *window) { w.nextNote(-1) }},

		// Git
		{ID: "commit", Mods: ui.Cmd | ui.Shift, Key: ui.KeyEnter, Section: secGit, Help: "menu.commit", Menu: "menu.commit",
			Guard: func(w *window) bool {
				return w.source.kind == sourceWorkingTree && !w.commitOpen.Peek() && len(w.files) > 0
			},
			Run: func(w *window) { w.toggleCommit() }},
		{ID: "copy-comments", Mods: ui.Cmd | ui.Shift, Key: ui.KeyM, Section: secGit, Help: "menu.copy_comments", Menu: "menu.copy_comments",
			Run: func(w *window) { w.copyComments() }},
	}
}

// shortcutSections are the shortcuts panel's sections, in order.
var shortcutSections = []string{secNav, secDiff, secAI, secGit}

// parseBinding parses a keymap binding like "Mod+Shift+p" or "F12":
// every token but the last is a modifier (Mod/Cmd, Ctrl, Alt, Shift),
// the last is the key. It reports false for anything else.
func parseBinding(spec string) (ui.Modifiers, ui.Key, bool) {
	parts := strings.Split(spec, "+")
	if len(parts) == 0 {
		return 0, 0, false
	}
	var mods ui.Modifiers
	for _, p := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "mod", "cmd", "command", "meta", "super":
			mods |= ui.Cmd
		case "ctrl", "control":
			mods |= ui.Ctrl
		case "alt", "option", "opt":
			mods |= ui.Alt
		case "shift":
			mods |= ui.Shift
		default:
			return 0, 0, false
		}
	}
	key, ok := parseKeyName(parts[len(parts)-1])
	return mods, key, ok
}

func parseKeyName(s string) (ui.Key, bool) {
	t := strings.TrimSpace(s)
	if len(t) == 1 {
		c := t[0]
		switch {
		case c >= 'a' && c <= 'z':
			return ui.KeyA + ui.Key(c-'a'), true
		case c >= 'A' && c <= 'Z':
			return ui.KeyA + ui.Key(c-'A'), true
		case c >= '0' && c <= '9':
			return ui.Key0 + ui.Key(c-'0'), true
		}
	}
	switch t {
	case ",":
		return ui.KeyComma, true
	case ".":
		return ui.KeyPeriod, true
	case "/":
		return ui.KeySlash, true
	case ";":
		return ui.KeySemicolon, true
	case "'":
		return ui.KeyQuote, true
	case "[":
		return ui.KeyBracketLeft, true
	case "]":
		return ui.KeyBracketRight, true
	case "\\":
		return ui.KeyBackslash, true
	case "-":
		return ui.KeyMinus, true
	case "=":
		return ui.KeyEqual, true
	case "`":
		return ui.KeyBackquote, true
	}
	switch strings.ToLower(t) {
	case "enter", "return":
		return ui.KeyEnter, true
	case "escape", "esc":
		return ui.KeyEscape, true
	case "space":
		return ui.KeySpace, true
	case "tab":
		return ui.KeyTab, true
	case "backspace":
		return ui.KeyBackspace, true
	case "delete", "del":
		return ui.KeyDelete, true
	case "insert":
		return ui.KeyInsert, true
	case "home":
		return ui.KeyHome, true
	case "end":
		return ui.KeyEnd, true
	case "pageup", "pgup":
		return ui.KeyPageUp, true
	case "pagedown", "pgdn":
		return ui.KeyPageDown, true
	case "up", "arrowup":
		return ui.KeyUp, true
	case "down", "arrowdown":
		return ui.KeyDown, true
	case "left", "arrowleft":
		return ui.KeyLeft, true
	case "right", "arrowright":
		return ui.KeyRight, true
	}
	if lower := strings.ToLower(t); strings.HasPrefix(lower, "f") {
		if n, err := strconv.Atoi(lower[1:]); err == nil && n >= 1 && n <= 12 {
			return ui.KeyF1 + ui.Key(n-1), true
		}
	}
	return 0, false
}

// resolveKeymap applies configured overrides to the default bindings:
// an override that does not parse, names an unknown shortcut, or
// collides with an earlier binding keeps the default. Earlier
// shortcuts in registry order win collisions.
func resolveKeymap(defs []shortcutDef, overrides map[string]string) []shortcutDef {
	if len(overrides) == 0 {
		return defs
	}
	type binding struct {
		mods ui.Modifiers
		key  ui.Key
	}
	used := map[binding]bool{}
	out := make([]shortcutDef, len(defs))
	copy(out, defs)
	for i := range out {
		d := &out[i]
		if d.ID != "" {
			if spec, ok := overrides[d.ID]; ok {
				if mods, key, valid := parseBinding(spec); valid {
					if b := (binding{mods, key}); !used[b] {
						d.Mods, d.Key = mods, key
						used[b] = true
						continue
					}
				}
			}
		}
		used[binding{d.Mods, d.Key}] = true
	}
	return out
}

// effectiveShortcutDefs is the registry with the configured keymap
// applied. Bindings take effect at launch: windows register theirs
// once, at creation.
func effectiveShortcutDefs(s Settings) []shortcutDef {
	return resolveKeymap(shortcutDefs(), s.KeymapMap())
}

// registerShortcuts binds every shortcut of the registry to the window,
// updating dynamically when the user edits keymap settings.
func (w *window) registerShortcuts() {
	ui.Dynamic(func() {
		st := w.settingsSig.Get()
		c := ui.Current()
		for _, def := range effectiveShortcutDefs(st) {
			d := def
			ui.Shortcut(d.Mods, d.Key, func() {
				if d.TextGuard && c.FocusTakesText() {
					return
				}
				if d.Guard != nil && !d.Guard(w) {
					return
				}
				d.Run(w)
			})
		}
	})
}

// shortcutClick is the menu action of a shortcut, so that a menu item and
// its key do the same thing.
func shortcutClick(id string) func(*mygo.MenuItem, *mygo.Window) {
	return inWindow(func(w *window) {
		d, ok := shortcutByID(id)
		if !ok {
			return
		}
		if d.Guard != nil && !d.Guard(w) {
			return
		}
		d.Run(w)
	})
}

// sc is the command bar shortcut of an item, or the zero shortcut when the
// item has none.
func sc(id string) command.Shortcut {
	s, _ := shortcutOf(id)
	return s
}

// shortcutByID returns the shortcut of a command bar item.
func shortcutByID(id string) (shortcutDef, bool) {
	for _, d := range shortcutDefs() {
		if d.ID == id {
			return d, true
		}
	}
	return shortcutDef{}, false
}

// shortcutOf returns the command bar shortcut of an item, and whether the
// item has one. It reflects the configured keymap.
func shortcutOf(id string) (command.Shortcut, bool) {
	for _, d := range effectiveShortcutDefs(cfg.Get()) {
		if d.ID == id {
			return command.Shortcut{Mods: d.Mods, Key: d.Key}, true
		}
	}
	return command.Shortcut{}, false
}

// keyLabel is the key of a shortcut as the shortcuts panel shows it.
func keyLabel(k ui.Key) string {
	switch k {
	case ui.KeyComma:
		return ","
	case ui.KeySlash:
		return "/"
	case ui.KeyEqual:
		return "="
	case ui.KeyMinus:
		return "-"
	case ui.KeyEnter:
		return "Enter"
	}
	if k >= ui.Key0 && k <= ui.Key9 {
		return string(rune('0' + (k - ui.Key0)))
	}
	if k >= ui.KeyA && k <= ui.KeyZ {
		return string(rune('A' + (k - ui.KeyA)))
	}
	if k >= ui.KeyF1 && k <= ui.KeyF12 {
		return "F" + strconv.Itoa(1+int(k-ui.KeyF1))
	}
	return "?"
}

// modLabel is the modifier of a shortcut as the shortcuts panel shows it.
func modLabel(m ui.Modifiers, goos string) string {
	var b strings.Builder
	if m&ui.Cmd != 0 {
		if goos == "darwin" {
			b.WriteString("⌘")
		} else {
			b.WriteString("Ctrl+")
		}
		// MyGo 在非 macOS 平台用 Ctrl 表示主修饰键。
		m &^= ui.Cmd
	}
	if m&ui.Shift != 0 {
		b.WriteString("⇧")
	}
	if m&ui.Alt != 0 {
		b.WriteString("⌥")
	}
	if m&ui.Ctrl != 0 {
		b.WriteString("⌃")
	}
	return b.String()
}

// shortcutKeycap 返回当前平台快捷键面板使用的按键文字。
func shortcutKeycap(d shortcutDef) string {
	return shortcutKeycapForPlatform(d, runtime.GOOS)
}

func shortcutKeycapForPlatform(d shortcutDef, goos string) string {
	return modLabel(d.Mods, goos) + keyLabel(d.Key)
}

// acceleratorKey is a key as a menu accelerator names it.
func acceleratorKey(k ui.Key) string {
	switch k {
	case ui.KeyComma:
		return ","
	case ui.KeySlash:
		return "/"
	case ui.KeyEqual:
		return "="
	case ui.KeyMinus:
		return "-"
	case ui.KeyEnter:
		return "Enter"
	}
	return keyLabel(k)
}

// menuAccelerator is the menu accelerator of a shortcut, "" when the
// shortcut is not in a menu.
func menuAccelerator(id string) string {
	for _, d := range effectiveShortcutDefs(cfg.Get()) {
		if d.ID != id || d.Menu == "" {
			continue
		}
		var parts []string
		if d.Mods&ui.Cmd != 0 {
			parts = append(parts, "CmdOrCtrl")
		}
		if d.Mods&ui.Ctrl != 0 {
			parts = append(parts, "Ctrl")
		}
		if d.Mods&ui.Alt != 0 {
			parts = append(parts, "Alt")
		}
		if d.Mods&ui.Shift != 0 {
			parts = append(parts, "Shift")
		}
		return strings.Join(append(parts, acceleratorKey(d.Key)), "+")
	}
	return ""
}

// focusFileFilter shows the Changes tab and puts the caret in its filter.
func (w *window) focusFileFilter() {
	w.switchToFiles()
	w.filterFocusRequested.Set(true)
}

// commentAtCursor starts a review comment on the line under the cursor.
func (w *window) commentAtCursor() {
	if len(w.files) == 0 {
		return
	}
	cur := w.currentFile.Peek()
	if cur < 0 || cur >= len(w.files) {
		cur = 0
	}
	f := w.files[cur]
	line := 1
	if f.diffState != nil {
		line = f.diffState.CursorPos().Line + 1
	} else if len(f.Hunks) > 0 {
		line = max(1, f.Hunks[0].NewStart)
	}
	w.addComment(f.Path, sideNew, line, line)
}
