package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The shortcut registry is the single source of truth for the keys, the
// menu accelerators, the command bar and the shortcuts panel. These tests
// keep it honest: no two shortcuts may share a key, every label it names
// must exist in both dictionaries, and README.md must list exactly the
// keys it declares.

func TestShortcutsHaveUniqueKeys(t *testing.T) {
	seen := map[string]string{}
	for _, d := range shortcutDefs() {
		key := shortcutKeycap(d)
		if prev, ok := seen[key]; ok {
			t.Errorf("shortcut %q and %q both use %s", prev, d.ID, key)
		}
		seen[key] = d.ID
	}
}

func TestShortcutsHaveUniqueIDs(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range shortcutDefs() {
		if d.ID == "" {
			t.Errorf("shortcut %s has no ID", shortcutKeycap(d))
			continue
		}
		if seen[d.ID] {
			t.Errorf("duplicate shortcut ID %q", d.ID)
		}
		seen[d.ID] = true
	}
}

func TestShortcutKeysExistInDictionaries(t *testing.T) {
	for _, d := range shortcutDefs() {
		for _, key := range []string{d.Section, d.Help, d.Menu} {
			if key == "" {
				continue
			}
			if _, ok := enDict[key]; !ok {
				t.Errorf("shortcut %q: %q missing from enDict", d.ID, key)
			}
			if _, ok := zhCNDict[key]; !ok {
				t.Errorf("shortcut %q: %q missing from zhCNDict", d.ID, key)
			}
		}
	}
	for _, sec := range shortcutSections {
		if _, ok := enDict[sec]; !ok {
			t.Errorf("section %q missing from enDict", sec)
		}
		if _, ok := zhCNDict[sec]; !ok {
			t.Errorf("section %q missing from zhCNDict", sec)
		}
	}
}

func TestShortcutSectionsCoverEveryShortcut(t *testing.T) {
	for _, d := range shortcutDefs() {
		found := false
		for _, sec := range shortcutSections {
			if d.Section == sec {
				found = true
			}
		}
		if !found {
			t.Errorf("shortcut %q is in unknown section %q", d.ID, d.Section)
		}
	}
}

var readmeKeyRe = regexp.MustCompile("<kbd>([^<]+)</kbd>")

// TestReadmeShortcutsMatchRegistry keeps the README's keyboard table in
// step with the registry.
func TestReadmeShortcutsMatchRegistry(t *testing.T) {
	data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := map[string]bool{}
	for _, m := range readmeKeyRe.FindAllStringSubmatch(string(data), -1) {
		for _, key := range strings.Split(m[1], " / ") {
			readme[strings.TrimSpace(key)] = true
		}
	}
	want := map[string]bool{}
	for _, d := range shortcutDefs() {
		// README 的快捷键表使用 macOS 按键符号。
		want[shortcutKeycapForPlatform(d, "darwin")] = true
	}
	for key := range want {
		if !readme[key] {
			t.Errorf("README does not document %s", key)
		}
	}
	for key := range readme {
		if !want[key] {
			t.Errorf("README documents %s, which no shortcut binds", key)
		}
	}
}

func TestFileFilterShortcutFocus(t *testing.T) {
	for _, state := range []string{"changes", "git", "hidden sidebar"} {
		t.Run(state, func(t *testing.T) {
			w, tt := newTestWindow(t, testRepo(t))
			switch state {
			case "git":
				w.tab.Set(1)
			case "hidden sidebar":
				w.sidebarShown.Set(false)
			}
			tt.Frame()

			tt.Key(ui.Cmd, ui.KeyP)
			tt.Frame()
			tt.Type("main")
			if w.tab.Peek() != 0 || !w.sidebarShown.Peek() || w.filter.Peek() != "main" {
				t.Fatalf("file filter shortcut: tab=%d sidebar=%t filter=%q",
					w.tab.Peek(), w.sidebarShown.Peek(), w.filter.Peek())
			}
		})
	}
}

func TestPaletteFileFilterFocus(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	tt.Frame()
	if err := tt.Focus(w.tPeek("diff.viewed")); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type(w.tPeek("menu.filter_files"))
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.Focused(w.tPeek("sidebar.filter_files")) {
		t.Fatal("命令面板关闭后焦点未移到筛选框")
	}
	tt.Type("main")
	if w.cmdState.Open.Peek() || w.tab.Peek() != 0 || w.filter.Peek() != "main" {
		t.Fatalf("筛选命令未聚焦输入框: %q", w.filter.Peek())
	}
}
